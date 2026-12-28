package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/compliance"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// ErrSaleAnnulNotAllowed: not a sale document (FT/FS/FR), or already annulled.
var ErrSaleAnnulNotAllowed = errors.New("store: sale annulment not allowed")

// ErrSaleHasNotes: a credit or debit note already corrects the document, so it must stay valid.
var ErrSaleHasNotes = errors.New("store: sale has credit or debit notes")

// replacedDocument is the annulled document a new one replaces. Date is the original day of the
// goods or services (for a receipt: of the payment), which a correction does not move.
type replacedDocument struct {
	ID, InvoiceNo, Date string
}

// saleCorrection is what a corrected sale takes unchanged from the one it replaces.
type saleCorrection struct {
	replaces replacedDocument
	lines    []preparedLine
	total    compliance.DocumentMoney
}

// AnnulSaleParams is input for AnnulSale (validated by service.AnnulSale).
type AnnulSaleParams struct {
	StoreID    string
	RequestID  string
	DocumentID string
	OperatorID string
	Reason     string
	NowUTC     time.Time
}

// AnnulSale is the ONLY write path that annuls a sale document (FT/FS/FR) without replacing it: the
// sale did not happen. Its receipts go with it, and its PF and GRs may be invoiced again. Nothing
// signed changes: number, hash, QR and amounts stay as issued.
func (d *DB) AnnulSale(_ context.Context, p AnnulSaleParams) (*IssueRecord, error) {
	if p.NowUTC.IsZero() {
		p.NowUTC = time.Now().UTC()
	}
	payloadHash := hashJSON(struct {
		DocumentID string `json:"document_id"`
		Reason     string `json:"reason"`
	}{p.DocumentID, p.Reason})
	businessKey := p.StoreID + "|annul-sale|" + p.DocumentID

	tx, err := d.SQL.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if rec, hit, err := d.lookupIdempotency(tx, p.StoreID, p.RequestID, businessKey, payloadHash); err != nil || hit {
		return rec, err
	}
	statusAt, err := annulSaleInTx(tx, p)
	if err != nil {
		return nil, err
	}
	if err := releaseSaleSources(tx, p.DocumentID, statusAt, p.OperatorID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`INSERT INTO idempotency_keys (
		id, store_id, request_id, request_payload_hash, business_key, invoice_id, created_at
	) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		uuid.NewString(), p.StoreID, p.RequestID, payloadHash, businessKey, p.DocumentID, p.NowUTC.Format(time.RFC3339)); err != nil {
		return nil, fmt.Errorf("store: idempotency: %w", err)
	}
	rec, err := loadIssueRecord(tx, p.DocumentID)
	if err != nil {
		return nil, err
	}
	return rec, tx.Commit()
}

// annulSaleInTx is the ONLY status write to A for a sale document and its receipts. It returns the
// local time of the change.
func annulSaleInTx(tx *sql.Tx, p AnnulSaleParams) (string, error) {
	orig, err := loadOriginalInvoice(tx, p.StoreID, p.DocumentID)
	if err != nil {
		return "", err
	}
	if !domain.IsSaleDocumentType(domain.DocumentType(orig.DocType)) || orig.DocStatus == string(domain.WorkStatusAnnulled) {
		return "", ErrSaleAnnulNotAllowed
	}
	if orig.DocStatus != string(domain.DocumentSigned) {
		return "", ErrSaleHasNotes
	}
	var tz string
	if err := tx.QueryRow(`SELECT timezone FROM taxpayer_settings WHERE store_id = ?`, p.StoreID).Scan(&tz); err != nil {
		return "", fmt.Errorf("store: taxpayer_settings: %w", err)
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.FixedZone("Europe/Lisbon", 0)
	}
	statusAt := p.NowUTC.In(loc).Format("2006-01-02T15:04:05")
	if err := assertClockNotBeforeStoreLast(tx, p.StoreID, statusAt); err != nil {
		return "", err
	}

	const saleAndReceipts = ` IN (SELECT ?1 UNION SELECT receipt_invoice_id FROM invoice_receipt_references WHERE original_invoice_id = ?1)`
	if _, err := tx.Exec(`UPDATE invoices SET document_status = 'A', status_reason = ?2, status_changed_at = ?3, status_source_id = ?4
		WHERE document_status = 'SIGNED' AND id`+saleAndReceipts, p.DocumentID, p.Reason, statusAt, p.OperatorID); err != nil {
		return "", fmt.Errorf("store: annul sale: %w", err)
	}
	if _, err := tx.Exec(`UPDATE invoices SET received_gross_total = '0.00' WHERE id = ?`, p.DocumentID); err != nil {
		return "", err
	}
	// A copy still waiting for the printer must not come out as a valid document.
	if _, err := tx.Exec(`UPDATE local_print_jobs SET job_status = 'FAILED', last_error = 'document annulled', updated_at = ?2
		WHERE job_status = 'PENDING' AND invoice_id`+saleAndReceipts, p.DocumentID, p.NowUTC.Format(time.RFC3339)); err != nil {
		return "", err
	}
	if _, err := tx.Exec(`UPDATE invoices SET print_status = 'NOT_PRINTED' WHERE print_status = 'PENDING' AND id`+saleAndReceipts, p.DocumentID); err != nil {
		return "", err
	}
	return statusAt, nil
}

// releaseSaleSources returns the PF and GRs of an annulled sale to "not invoiced", unless another
// valid document still invoices them. The links stay as history.
func releaseSaleSources(tx *sql.Tx, saleID, statusAt, operatorID string) error {
	for _, link := range []struct{ table, source string }{
		{"invoice_proforma_references", "proforma_invoice_id"},
		{"invoice_delivery_references", "delivery_invoice_id"},
	} {
		if _, err := tx.Exec(`UPDATE invoices SET document_status = 'N', status_changed_at = ?2, status_source_id = ?3
			WHERE document_status = 'F'
			AND id IN (SELECT `+link.source+` FROM `+link.table+` WHERE sale_invoice_id = ?1)
			AND NOT EXISTS (SELECT 1 FROM `+link.table+` r JOIN invoices s ON s.id = r.sale_invoice_id
				WHERE r.`+link.source+` = invoices.id AND s.document_status <> 'A')`, saleID, statusAt, operatorID); err != nil {
			return fmt.Errorf("store: release %s: %w", link.table, err)
		}
	}
	return nil
}

// CorrectSaleParams is input for CorrectSale (validated by service.CorrectSale).
type CorrectSaleParams struct {
	AnnulSaleParams
	Buyer               domain.CustomerInput // from domain.ApplyBuyer
	StationID           string
	FiscalTerminalID    string
	FiscalTerminalLabel string
	InvoiceLocale       string
}

// CorrectSale is the ONLY write path for a wrong buyer on an issued sale: in one transaction it
// annuls the document and issues the same sale again (same type, lines, payments, sources) to the
// right buyer, naming the old number and date; its receipts are issued again too. Either all of it
// happens or none of it.
func (d *DB) CorrectSale(_ context.Context, signer Signer, p CorrectSaleParams) (*IssueRecord, error) {
	if p.NowUTC.IsZero() {
		p.NowUTC = time.Now().UTC()
	}
	payloadHash := hashJSON(struct {
		DocumentID string `json:"document_id"`
		Reason     string `json:"reason"`
		TaxID      string `json:"tax_id"`
		Name       string `json:"name"`
	}{p.DocumentID, p.Reason, p.Buyer.TaxID, p.Buyer.CompanyName})
	businessKey := p.StoreID + "|correct-sale|" + p.DocumentID + "|" + p.RequestID

	tx, err := d.SQL.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if rec, hit, err := d.lookupIdempotency(tx, p.StoreID, p.RequestID, businessKey, payloadHash); err != nil || hit {
		return rec, err
	}

	sale, err := loadSaleToCorrect(tx, p)
	if err != nil {
		return nil, err
	}
	receipts, err := receiptsToReissue(tx, p)
	if err != nil {
		return nil, err
	}
	if _, err := annulSaleInTx(tx, p.AnnulSaleParams); err != nil {
		return nil, err
	}
	rec, err := d.issueSaleInTx(tx, signer, sale, payloadHash, businessKey)
	if err != nil {
		return nil, err
	}
	for i, r := range receipts {
		r.OriginalInvoiceID, r.RequestID = rec.DocumentID, fmt.Sprintf("%s:rg:%d", p.RequestID, i+1)
		if _, err := d.issueReceiptInTx(tx, signer, r, r.PaymentMethod, r.Reason, payloadHash,
			receiptBusinessKey(p.StoreID, rec.DocumentID, r.RequestID)); err != nil {
			return nil, err
		}
	}
	return rec, tx.Commit()
}

// loadSaleToCorrect reads the issued sale back as a new one to the right buyer. Amounts are copied,
// never priced again.
func loadSaleToCorrect(tx *sql.Tx, p CorrectSaleParams) (IssueParams, error) {
	orig, err := loadOriginalInvoice(tx, p.StoreID, p.DocumentID)
	if err != nil {
		return IssueParams{}, err
	}
	docType := domain.DocumentType(orig.DocType)
	if !domain.IsSaleDocumentType(docType) {
		return IssueParams{}, ErrSaleAnnulNotAllowed
	}
	old, err := loadOriginalCustomer(tx, p.DocumentID)
	if err != nil {
		return IssueParams{}, err
	}
	buyer := p.Buyer
	if buyer.TaxID == old.TaxID {
		if buyer.CompanyName == old.CompanyName {
			return IssueParams{}, refusal.New(refusal.CorrectionNoChange, "store: buyer is unchanged")
		}
		buyer.AddressDetail, buyer.City, buyer.PostalCode, buyer.Country = old.AddressDetail, old.City, old.PostalCode, old.Country
	}

	fix := &saleCorrection{replaces: replacedDocument{ID: orig.ID, InvoiceNo: orig.InvoiceNo}}
	var externalBill string
	if err := tx.QueryRow(`SELECT COALESCE(supply_date, invoice_date), COALESCE(external_bill_id, '') FROM invoices WHERE id = ?`, orig.ID).
		Scan(&fix.replaces.Date, &externalBill); err != nil {
		return IssueParams{}, err
	}
	if fix.lines, fix.total, err = copyLines(tx, orig.ID); err != nil {
		return IssueParams{}, err
	}
	if got := compliance.Money2(fix.total.Gross); got != orig.GrossTotal {
		return IssueParams{}, fmt.Errorf("store: lines of %s add up to %s, not %s", orig.InvoiceNo, got, orig.GrossTotal)
	}
	snap := domain.SaleSnapshot{
		SourceSystem: orig.SourceSystem, SourceSaleID: orig.SourceSaleID, ScopeType: orig.ScopeType, ScopeID: orig.ScopeID,
		FiscalPurpose: orig.FiscalPurpose, ExternalBillID: externalBill, Customer: buyer,
	}
	if orig.DisplayMetaJSON != "" {
		if err := json.Unmarshal([]byte(orig.DisplayMetaJSON), &snap.DisplayMeta); err != nil {
			return IssueParams{}, fmt.Errorf("store: display_meta of %s: %w", orig.InvoiceNo, err)
		}
	}
	if snap.Payments, err = copyPayments(tx, orig.ID); err != nil {
		return IssueParams{}, err
	}
	proformas, err := queryStrings(tx, `SELECT proforma_invoice_id FROM invoice_proforma_references WHERE sale_invoice_id = ?`, orig.ID)
	if err != nil {
		return IssueParams{}, err
	}
	deliveries, err := queryStrings(tx, `SELECT delivery_invoice_id FROM invoice_delivery_references WHERE sale_invoice_id = ? ORDER BY rowid`, orig.ID)
	if err != nil {
		return IssueParams{}, err
	}
	return IssueParams{
		StoreID: p.StoreID, RequestID: p.RequestID, DocType: docType, Snapshot: snap, OperatorID: p.OperatorID,
		StationID: p.StationID, FiscalTerminalID: p.FiscalTerminalID, FiscalTerminalLabel: p.FiscalTerminalLabel,
		InvoiceLocale: p.InvoiceLocale, ProformaID: strings.Join(proformas, ""), DeliveryNoteIDs: deliveries,
		NowUTC: p.NowUTC, correction: fix,
	}, nil
}

// copyLines reads issued lines back with their stored amounts. The tax gate of a new line still
// applies: an old 0% line without a legal reason cannot be issued again.
func copyLines(tx *sql.Tx, invoiceID string) ([]preparedLine, compliance.DocumentMoney, error) {
	rows, err := tx.Query(`SELECT line_number, product_code, COALESCE(product_ean,''), product_description, COALESCE(display_name,''),
		quantity, unit_of_measure, unit_price_gross, line_before_discount, discount_amount, unit_price_net,
		line_gross, line_net, line_tax, vat_rate, tax_code, COALESCE(tax_exemption_code,''), product_type
		FROM invoice_lines WHERE invoice_id = ? ORDER BY line_number`, invoiceID)
	if err != nil {
		return nil, compliance.DocumentMoney{}, err
	}
	defer rows.Close()
	var lines []preparedLine
	var money []compliance.LineMoney
	for rows.Next() {
		var l preparedLine
		if err := rows.Scan(&l.LineNumber, &l.ProductCode, &l.ProductEAN, &l.ProductDescription, &l.DisplayName,
			&l.Quantity, &l.UnitOfMeasure, &l.UnitPriceGross, &l.LineBeforeDiscount, &l.DiscountAmount, &l.UnitPriceNet,
			&l.LineGross, &l.LineNet, &l.LineTax, &l.VATRate, &l.TaxCode, &l.TaxExemptionCode, &l.ProductType); err != nil {
			return nil, compliance.DocumentMoney{}, err
		}
		if l.TaxExemptionCode, l.TaxExemptionReason, err = lineTax(domain.SaleLine{VATRate: l.VATRate, TaxExemptionCode: l.TaxExemptionCode}); err != nil {
			return nil, compliance.DocumentMoney{}, refusal.AtLine(l.LineNumber, err)
		}
		m := compliance.LineMoney{VATRate: l.VATRate}
		for _, f := range []struct {
			text string
			to   *decimal.Decimal
		}{{l.LineGross, &m.Gross}, {l.LineNet, &m.Net}, {l.LineTax, &m.Tax}} {
			if *f.to, err = compliance.ParseDecimal(f.text); err != nil {
				return nil, compliance.DocumentMoney{}, err
			}
		}
		lines, money = append(lines, l), append(money, m)
	}
	return lines, compliance.SumLines(money), rows.Err()
}

func copyPayments(tx *sql.Tx, invoiceID string) ([]domain.PaymentInput, error) {
	rows, err := tx.Query(`SELECT method, amount, COALESCE(tendered,''), COALESCE(change_due,'')
		FROM invoice_payments WHERE invoice_id = ? ORDER BY rowid`, invoiceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.PaymentInput
	for rows.Next() {
		var pay domain.PaymentInput
		if err := rows.Scan(&pay.Method, &pay.Amount, &pay.Tendered, &pay.ChangeDue); err != nil {
			return nil, err
		}
		out = append(out, pay)
	}
	return out, rows.Err()
}

// receiptsToReissue reads the valid receipts of the sale as new ones, oldest first. The caller fills
// in the corrected invoice.
func receiptsToReissue(tx *sql.Tx, p CorrectSaleParams) ([]IssueRGParams, error) {
	rows, err := tx.Query(`SELECT i.id, i.invoice_no, COALESCE(i.supply_date, i.invoice_date), r.amount,
		(SELECT method FROM invoice_payments WHERE invoice_id = i.id ORDER BY rowid LIMIT 1),
		COALESCE((SELECT json_extract(payload_json, '$.compliance.credit_reason') FROM local_print_jobs
			WHERE invoice_id = i.id AND print_purpose = 'ORIGINAL' ORDER BY created_at LIMIT 1), 'Recibo')
		FROM invoice_receipt_references r JOIN invoices i ON i.id = r.receipt_invoice_id
		WHERE r.original_invoice_id = ? AND i.document_status <> 'A' ORDER BY i.sequence_number`, p.DocumentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IssueRGParams
	for rows.Next() {
		r := IssueRGParams{StoreID: p.StoreID, OperatorID: p.OperatorID, StationID: p.StationID, FiscalTerminalID: p.FiscalTerminalID,
			FiscalTerminalLabel: p.FiscalTerminalLabel, InvoiceLocale: p.InvoiceLocale, NowUTC: p.NowUTC}
		if err := rows.Scan(&r.replaces.ID, &r.replaces.InvoiceNo, &r.replaces.Date, &r.Amount, &r.PaymentMethod, &r.Reason); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func queryStrings(tx *sql.Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// LoadSaleCorrectionState fills what the detail page says about annulment, for sale documents and
// receipts: whether it is possible, why and when it happened, and the numbers on either side.
func (d *DB) LoadSaleCorrectionState(det *InvoiceDetail) error {
	var date string
	err := d.SQL.QueryRow(`SELECT i.invoice_date, COALESCE(i.status_reason,''), COALESCE(i.status_changed_at,''), COALESCE(i.supply_date,''),
		COALESCE((SELECT invoice_no FROM invoices WHERE id = i.replaces_invoice_id), ''),
		COALESCE((SELECT invoice_no FROM invoices WHERE replaces_invoice_id = i.id), '')
		FROM invoices i WHERE i.id = ?`, det.DocumentID).
		Scan(&date, &det.StatusReason, &det.StatusChangedAt, &det.SupplyDate, &det.ReplacesInvoiceNo, &det.ReplacedByNo)
	if err != nil {
		return err
	}
	if domain.IsSaleDocumentType(det.DocumentType) {
		det.CanAnnul = det.DocumentStatus == domain.DocumentSigned
		det.AnnulBlockedByNote = !det.CanAnnul && det.DocumentStatus != domain.WorkStatusAnnulled
	}
	return d.SQL.QueryRow(`SELECT EXISTS (SELECT 1 FROM saft_exports e JOIN invoices i ON i.store_id = e.store_id
		WHERE i.id = ? AND ? BETWEEN e.start_date AND e.end_date)`, det.DocumentID, date).Scan(&det.SAFTExported)
}
