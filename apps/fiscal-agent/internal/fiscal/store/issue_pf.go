package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"

	"github.com/google/uuid"
)

// ErrPFSeriesMissing indicates no ACTIVE PF series with validation_code.
var ErrPFSeriesMissing = errors.New("store: PF series missing")

// ErrProformaNotAllowed indicates PF cannot be linked or annulled in this state.
var ErrProformaNotAllowed = errors.New("store: proforma not allowed")

// IssuePF is the ONLY SQLite write path for PF (pró-forma) documents.
// Must not be called via IssueFT.
func (d *DB) IssuePF(_ context.Context, signer Signer, p IssueWorkingDocParams) (*IssueRecord, error) {
	if p.NowUTC.IsZero() {
		p.NowUTC = time.Now().UTC()
	}
	p.ValidUntil = strings.TrimSpace(p.ValidUntil)
	if p.ValidUntil != "" {
		if _, err := time.Parse("2006-01-02", p.ValidUntil); err != nil {
			return nil, refusal.New(refusal.ValidUntilInvalid, "store: valid_until must be YYYY-MM-DD")
		}
	}
	w := workingDoc{
		docType: domain.DocumentPF, seriesMissing: ErrPFSeriesMissing, purpose: "proforma",
		payloadHash: pfPayloadHash(p.Snapshot, p.ValidUntil), businessKey: pfBusinessKey(p.StoreID, p.Snapshot),
	}
	tx, err := d.SQL.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if rec, hit, err := d.lookupIdempotency(tx, p.StoreID, p.RequestID, w.businessKey, w.payloadHash); err != nil || hit {
		return rec, err
	}
	rec, err := d.issueWorkingDocInTx(tx, signer, p, w)
	if err != nil {
		return nil, err
	}
	return rec, tx.Commit()
}

func pfPayloadHash(snap domain.SaleSnapshot, validUntil string) string {
	body := struct {
		Snapshot   domain.SaleSnapshot `json:"snapshot"`
		ValidUntil string              `json:"valid_until,omitempty"`
	}{Snapshot: snap, ValidUntil: validUntil}
	return hashJSON(body)
}

func pfBusinessKey(storeID string, snap domain.SaleSnapshot) string {
	sum := sha256.Sum256([]byte(storeID + "|PF|" + snap.SourceSystem + "|" + snap.SourceSaleID + "|" + snap.ScopeType + "|" + snap.ScopeID))
	return "pf:" + hex.EncodeToString(sum[:16])
}

// linkProformaInTx is the ONLY writer for invoice_proforma_references (inside IssueFT tx).
func linkProformaInTx(tx *sql.Tx, p IssueParams, saleInvoiceID, statusChangedAt string) error {
	pfID := strings.TrimSpace(p.ProformaID)
	if pfID == "" {
		return nil
	}
	var docType, docStatus string
	err := tx.QueryRow(`SELECT document_type, document_status FROM invoices WHERE id = ? AND store_id = ?`,
		pfID, p.StoreID).Scan(&docType, &docStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if docType != string(domain.DocumentPF) {
		return ErrProformaNotAllowed
	}
	if !domain.IsLinkableProformaWorkStatus(docStatus) {
		return ErrProformaNotAllowed
	}
	if p.correction == nil { // a corrected sale only takes the place of the one it replaces
		if err := refuseOverInvoicing(tx, domain.DocumentPF, pfID, saleInvoiceID); err != nil {
			return err
		}
	}
	_, err = tx.Exec(`INSERT INTO invoice_proforma_references (id, sale_invoice_id, proforma_invoice_id, created_at)
		VALUES (?, ?, ?, ?)`, uuid.NewString(), saleInvoiceID, pfID, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return ErrProformaNotAllowed
		}
		return fmt.Errorf("store: insert proforma reference: %w", err)
	}
	if docStatus == string(domain.WorkStatusNormal) {
		_, err = tx.Exec(`UPDATE invoices SET document_status = 'F', status_changed_at = ?, status_source_id = COALESCE(NULLIF(?, ''), status_source_id)
			WHERE id = ? AND document_status = 'N'`, statusChangedAt, strings.TrimSpace(p.OperatorID), pfID)
		if err != nil {
			return fmt.Errorf("store: mark PF invoiced: %w", err)
		}
	}
	return nil
}

// AnnulPF is the ONLY SQLite write path for PF annulment (N→A).
func (d *DB) AnnulPF(_ context.Context, p AnnulWorkingDocParams) (*IssueRecord, error) {
	return d.annulWorkingDoc(domain.DocumentPF, ErrProformaNotAllowed, p)
}

// ProformaRef is a sale→PF link for detail/SAF-T readers.
type ProformaRef struct {
	SaleInvoiceID       string
	SaleInvoiceNo       string
	ProformaInvoiceID   string
	ProformaInvoiceNo   string
	ProformaInvoiceDate string
}

// ProformaRefForSale is the ONLY reader for a sale invoice's linked PF (at most one).
func (d *DB) ProformaRefForSale(saleInvoiceID string) (*ProformaRef, error) {
	var ref ProformaRef
	err := d.SQL.QueryRow(`SELECT r.sale_invoice_id, s.invoice_no, r.proforma_invoice_id, p.invoice_no, p.invoice_date
		FROM invoice_proforma_references r
		JOIN invoices s ON s.id = r.sale_invoice_id
		JOIN invoices p ON p.id = r.proforma_invoice_id
		WHERE r.sale_invoice_id = ?`, saleInvoiceID).
		Scan(&ref.SaleInvoiceID, &ref.SaleInvoiceNo, &ref.ProformaInvoiceID, &ref.ProformaInvoiceNo, &ref.ProformaInvoiceDate)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ref, nil
}
