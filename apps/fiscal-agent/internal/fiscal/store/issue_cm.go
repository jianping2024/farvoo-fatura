package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/domain"
)

// ErrCMSeriesMissing indicates no ACTIVE CM series with validation_code.
var ErrCMSeriesMissing = errors.New("store: CM series missing")

// ErrConsultaNotAllowed indicates a CM cannot be linked or annulled in this state.
var ErrConsultaNotAllowed = errors.New("store: consulta de mesa not allowed")

// IssueCM is the ONLY SQLite write path for CM (consulta de mesa) documents. Asking again for a
// restaurant bill that did not change prints the same document once more; a bill that changed gets a
// new number and names the one before it, which stays as issued.
func (d *DB) IssueCM(_ context.Context, signer Signer, p IssueWorkingDocParams) (*IssueRecord, error) {
	if p.NowUTC.IsZero() {
		p.NowUTC = time.Now().UTC()
	}
	w := workingDoc{
		docType: domain.DocumentCM, seriesMissing: ErrCMSeriesMissing, purpose: "consulta",
		payloadHash: cmContentHash(p.Snapshot), businessKey: "cm:" + p.RequestID,
	}
	tx, err := d.SQL.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if rec, hit, err := d.lookupIdempotency(tx, p.StoreID, p.RequestID, w.businessKey, w.payloadHash); err != nil || hit {
		return rec, err
	}
	previousID, previousNo, unchanged, err := lastConsultaOfBill(tx, p.StoreID, p.Snapshot, w.payloadHash)
	if err != nil {
		return nil, err
	}
	if unchanged {
		jobID, err := reprintInTx(tx, previousID, p.OperatorID, p.StationID)
		if err != nil {
			return nil, err
		}
		if err := recordRequest(tx, p.StoreID, p.RequestID, w.payloadHash, w.businessKey, previousID, p.NowUTC.Format(time.RFC3339)); err != nil {
			return nil, err
		}
		rec, err := loadIssueRecord(tx, previousID)
		if err != nil {
			return nil, err
		}
		rec.PrintJobID, rec.IdempotentHit = jobID, true
		return rec, tx.Commit()
	}
	w.previousID, w.previousNo = previousID, previousNo
	rec, err := d.issueWorkingDocInTx(tx, signer, p, w)
	if err != nil {
		return nil, err
	}
	return rec, tx.Commit()
}

// lastConsultaOfBill finds the newest valid CM of the same restaurant bill (source_sale_id) in the
// same meal, and whether it shows exactly this content.
func lastConsultaOfBill(tx *sql.Tx, storeID string, snap domain.SaleSnapshot, contentHash string) (id, invoiceNo string, unchanged bool, err error) {
	if snap.ScopeType != domain.ScopeTableSession {
		return "", "", false, nil
	}
	err = tx.QueryRow(`SELECT i.id, i.invoice_no, EXISTS (SELECT 1 FROM idempotency_keys k WHERE k.invoice_id = i.id AND k.request_payload_hash = ?)
		FROM invoices i
		WHERE i.store_id = ? AND i.document_type = 'CM' AND i.source_system = ? AND i.scope_type = ? AND i.scope_id = ? AND i.source_sale_id = ?
		AND i.document_status <> 'A'
		ORDER BY i.system_entry_date DESC, i.sequence_number DESC LIMIT 1`,
		contentHash, storeID, snap.SourceSystem, snap.ScopeType, snap.ScopeID, snap.SourceSaleID).Scan(&id, &invoiceNo, &unchanged)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	return id, invoiceNo, unchanged, err
}

// cmContentHash covers what the customer is asked to check. The table name is left out: moving to
// another table does not change the bill.
func cmContentHash(s domain.SaleSnapshot) string {
	return hashJSON(struct {
		DocumentType domain.DocumentType  `json:"document_type"`
		Source       [4]string            `json:"source"`
		Customer     domain.CustomerInput `json:"customer"`
		Lines        []domain.SaleLine    `json:"lines"`
	}{domain.DocumentCM, [4]string{s.SourceSystem, s.SourceSaleID, s.ScopeType, s.ScopeID}, s.Customer, s.Lines})
}

// AnnulCM is the ONLY SQLite write path for CM annulment (N→A).
func (d *DB) AnnulCM(_ context.Context, p AnnulWorkingDocParams) (*IssueRecord, error) {
	return d.annulWorkingDoc(domain.DocumentCM, ErrConsultaNotAllowed, p)
}

// linkConsultasInTx is the ONLY writer for invoice_consulta_references (inside the sale's tx): the
// CM picked by hand (one, within what it has left to invoice), plus every valid CM of the meals the restaurant ticket pays for.
func linkConsultasInTx(tx *sql.Tx, p IssueParams, saleID, statusAt string) error {
	ids := append([]string(nil), p.ConsultaIDs...)
	for _, id := range ids {
		var docType, status, source string
		err := tx.QueryRow(`SELECT document_type, document_status, COALESCE(source_system,'') FROM invoices WHERE id = ? AND store_id = ?`, id, p.StoreID).
			Scan(&docType, &status, &source)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if docType != string(domain.DocumentCM) || status == string(domain.WorkStatusAnnulled) {
			return ErrConsultaNotAllowed
		}
		// The restaurant collects its own bills and sends the ticket itself.
		if p.correction != nil { // a corrected sale only takes the place of the one it replaces
			continue
		}
		if len(ids) > 1 || !domain.CanInvoiceConsulta(source, status) {
			return ErrConsultaNotAllowed
		}
		if err := refuseOverInvoicing(tx, domain.DocumentCM, id, saleID); err != nil {
			return err
		}
	}
	for _, session := range p.TableSessionIDs {
		found, err := queryStrings(tx, `SELECT id FROM invoices WHERE store_id = ? AND document_type = 'CM' AND source_system = ?
			AND scope_type = ? AND scope_id = ? AND document_status <> 'A' ORDER BY system_entry_date, sequence_number`,
			p.StoreID, p.Snapshot.SourceSystem, domain.ScopeTableSession, session)
		if err != nil {
			return err
		}
		ids = append(ids, found...)
	}
	for _, id := range ids {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO invoice_consulta_references (sale_invoice_id, consulta_invoice_id, created_at) VALUES (?, ?, ?)`,
			saleID, id, time.Now().UTC().Format(time.RFC3339)); err != nil {
			return fmt.Errorf("store: insert consulta reference: %w", err)
		}
		if _, err := tx.Exec(`UPDATE invoices SET document_status = 'F', status_changed_at = ?, status_source_id = COALESCE(NULLIF(?, ''), status_source_id)
			WHERE id = ? AND document_status = 'N'`, statusAt, strings.TrimSpace(p.OperatorID), id); err != nil {
			return fmt.Errorf("store: mark CM invoiced: %w", err)
		}
	}
	return nil
}

// ConsultaRef is one CM a sale names.
type ConsultaRef struct{ InvoiceNo, Date string }

// ConsultasForSale is the ONLY reader for the CMs of a sale, oldest first.
func (d *DB) ConsultasForSale(saleID string) ([]ConsultaRef, error) {
	rows, err := d.SQL.Query(`SELECT c.invoice_no, c.invoice_date FROM invoice_consulta_references r
		JOIN invoices c ON c.id = r.consulta_invoice_id
		WHERE r.sale_invoice_id = ? ORDER BY c.system_entry_date, c.sequence_number`, saleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ConsultaRef
	for rows.Next() {
		var ref ConsultaRef
		if err := rows.Scan(&ref.InvoiceNo, &ref.Date); err != nil {
			return nil, err
		}
		out = append(out, ref)
	}
	return out, rows.Err()
}
