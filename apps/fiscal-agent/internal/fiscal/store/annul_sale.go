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

// ErrAnnulNotAllowed: not an invoice, credit or debit note or receipt, or already annulled.
var ErrAnnulNotAllowed = errors.New("store: annulment not allowed")

// ErrSaleHasNotes: a valid credit or debit note corrects the document and must be annulled first
// (Despacho 8632/2014, 3.3.8).
var ErrSaleHasNotes = errors.New("store: sale has credit or debit notes")

// ErrNoteReceived: a valid receipt settles the debit note and must be annulled first.
var ErrNoteReceived = errors.New("store: a receipt settles the debit note")

// ErrCreditReinvoiced: what the credit note gave back was invoiced again, so it must stay valid.
var ErrCreditReinvoiced = errors.New("store: the credited sale was invoiced again")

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

// AnnulParams is input for AnnulIssued (validated by service.AnnulIssued).
type AnnulParams struct {
	StoreID    string
	RequestID  string
	DocumentID string
	OperatorID string
	Reason     string
	NowUTC     time.Time
}

// AnnulIssued is the ONLY write path that annuls an invoice (FT/FS/FR), a credit or debit note or a
// receipt issued by mistake, without replacing it. The receipts of an invoice go with it and its PF, CMs
// and GRs may be invoiced again; after a note or receipt the invoice is as if it was never issued.
// Nothing signed changes: number, hash, QR and amounts stay as issued.
func (d *DB) AnnulIssued(_ context.Context, p AnnulParams) (*IssueRecord, error) {
	if p.NowUTC.IsZero() {
		p.NowUTC = time.Now().UTC()
	}
	payloadHash := hashJSON(struct {
		DocumentID string `json:"document_id"`
		Reason     string `json:"reason"`
	}{p.DocumentID, p.Reason})
	businessKey := p.StoreID + "|annul|" + p.DocumentID

	settled, err := d.announceAnnulment(p.DocumentID)
	if err != nil {
		return nil, err
	}
	defer settled()
	tx, err := d.SQL.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if rec, hit, err := d.lookupIdempotency(tx, p.StoreID, p.RequestID, businessKey, payloadHash); err != nil || hit {
		return rec, err
	}
	statusAt, err := d.annulInTx(tx, p)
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

// annulInTx is the ONLY status write to A for an invoice with its receipts, a note or a receipt. It
// returns the local time of the change.
func (d *DB) annulInTx(tx *sql.Tx, p AnnulParams) (string, error) {
	if err := assertIntegrity(tx); err != nil {
		return "", err
	}
	orig, err := loadOriginalInvoice(tx, p.StoreID, p.DocumentID)
	if err != nil {
		return "", err
	}
	docType := domain.DocumentType(orig.DocType)
	if !domain.IsAnnullableIssuedType(docType) || orig.DocStatus == string(domain.WorkStatusAnnulled) {
		return "", ErrAnnulNotAllowed
	}
	if orig.DocStatus != string(domain.DocumentSigned) {
		return "", ErrSaleHasNotes
	}
	invoiceID := p.DocumentID // whose balance changes
	if !domain.IsSaleDocumentType(docType) {
		if invoiceID, err = correctedInvoice(tx, p.DocumentID); err != nil {
			return "", err
		}
	}
	if docType == domain.DocumentND {
		if receipts, err := receiptsPaying(tx, p.DocumentID); err != nil {
			return "", err
		} else if len(receipts) > 0 {
			return "", ErrNoteReceived
		}
	}
	if docType == domain.DocumentNC {
		if err := refuseIfReinvoiced(tx, orig, invoiceID); err != nil {
			return "", err
		}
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
	if err := d.assertClock(tx, p.StoreID, "", p.NowUTC.In(loc)); err != nil {
		return "", err
	}

	if _, err := tx.Exec(`UPDATE invoices SET document_status = 'A', status_reason = ?2, status_changed_at = ?3, status_source_id = ?4
		WHERE document_status = 'SIGNED' AND id`+documentAndReceipts, p.DocumentID, p.Reason, statusAt, p.OperatorID); err != nil {
		return "", fmt.Errorf("store: annul %s: %w", docType, err)
	}
	if err := refreshInvoiceBalance(tx, invoiceID); err != nil {
		return "", err
	}
	// "One full note per invoice" counts valid notes only (correctiveBusinessKey).
	if _, err := tx.Exec(`UPDATE idempotency_keys SET business_key = business_key || '|annulled|' || invoice_id
		WHERE invoice_id = ? AND business_key LIKE '%|full'`, p.DocumentID); err != nil {
		return "", err
	}
	return statusAt, dropWaitingCopies(tx, p.DocumentID, p.NowUTC.Format(time.RFC3339))
}

// correctedInvoice returns the invoice a note corrects or a receipt settles.
func correctedInvoice(tx *sql.Tx, documentID string) (string, error) {
	var id string
	err := tx.QueryRow(`SELECT original_invoice_id FROM invoice_receipt_references WHERE receipt_invoice_id = ?1
		UNION SELECT r.original_invoice_id FROM invoice_line_references r
			JOIN invoice_lines il ON il.id = r.credit_line_id WHERE il.invoice_id = ?1`, documentID).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("store: invoice of note or receipt %s: %w", documentID, err)
	}
	return id, nil
}

// refreshInvoiceBalance is the ONLY writer of what notes and receipts did to an invoice: the credited,
// debited and received totals, and the status that follows from them. Annulled documents do not count.
func refreshInvoiceBalance(tx *sql.Tx, invoiceID string) error {
	rows, err := tx.Query(`SELECT document_type, gross_total FROM invoices WHERE document_status <> 'A' AND id IN (
		SELECT receipt_invoice_id FROM invoice_receipt_references WHERE original_invoice_id = ?1
		UNION SELECT il.invoice_id FROM invoice_line_references r
			JOIN invoice_lines il ON il.id = r.credit_line_id WHERE r.original_invoice_id = ?1)`, invoiceID)
	if err != nil {
		return err
	}
	defer rows.Close()
	sums := map[domain.DocumentType]decimal.Decimal{}
	for rows.Next() {
		var docType domain.DocumentType
		var gross decimal.Decimal
		if err := rows.Scan(&docType, &gross); err != nil {
			return err
		}
		sums[docType] = sums[docType].Add(gross)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()

	var gross decimal.Decimal
	if err := tx.QueryRow(`SELECT gross_total FROM invoices WHERE id = ?`, invoiceID).Scan(&gross); err != nil {
		return err
	}
	status := domain.DocumentSigned
	switch credited := sums[domain.DocumentNC]; {
	case credited.IsPositive() && credited.Equal(gross):
		status = domain.DocumentCreditedFull
	case credited.IsPositive():
		status = domain.DocumentCreditedPartial
	case sums[domain.DocumentND].IsPositive(): // no "full": a debit note has no ceiling
		status = domain.DocumentDebitedPartial
	}
	if _, err := tx.Exec(`UPDATE invoices SET credited_gross_total = ?, debited_gross_total = ?, received_gross_total = ?,
		document_status = CASE document_status WHEN 'A' THEN 'A' ELSE ? END WHERE id = ?`,
		compliance.Money2(sums[domain.DocumentNC]), compliance.Money2(sums[domain.DocumentND]), compliance.Money2(sums[domain.DocumentRG]),
		string(status), invoiceID); err != nil {
		return fmt.Errorf("store: update invoice balance: %w", err)
	}
	return nil
}

// refuseIfReinvoiced keeps a credit note valid when a later sale from the same PF, CM or GR invoices
// what the note gave back: without the note the customer would be charged twice.
func refuseIfReinvoiced(tx *sql.Tx, note *origInvoiceRow, saleID string) error {
	credited, err := compliance.ParseDecimal(note.GrossTotal)
	if err != nil {
		return err
	}
	if again, err := correctingSales(tx, saleID); err != nil {
		return err
	} else if len(again) > 0 {
		return ErrCreditReinvoiced
	}
	for docType, src := range saleSources {
		ids, err := queryStrings(tx, `SELECT r.`+src.column+` FROM `+src.table+` r WHERE r.sale_invoice_id = ?1
			AND EXISTS (SELECT 1 FROM `+src.table+` o JOIN invoices s ON s.id = o.sale_invoice_id
				WHERE o.`+src.column+` = r.`+src.column+` AND s.id <> ?1 AND s.document_status <> 'A'
				AND s.rowid > (SELECT rowid FROM invoices WHERE id = ?2))`, saleID, note.ID)
		if err != nil {
			return err
		}
		for _, id := range ids {
			share, err := loadInvoicedShare(tx, docType, id)
			if err != nil {
				return err
			}
			if share.Invoiced.Add(credited).GreaterThan(share.Total) {
				return ErrCreditReinvoiced
			}
		}
	}
	return nil
}

// documentAndReceipts selects a document (?1) and, for a sale, its receipts.
const documentAndReceipts = ` IN (SELECT ?1 UNION SELECT receipt_invoice_id FROM invoice_receipt_references WHERE original_invoice_id = ?1)`

// dropWaitingCopies keeps a copy still waiting for the printer from coming out as a valid document.
func dropWaitingCopies(tx *sql.Tx, documentID, nowRFC string) error {
	if _, err := tx.Exec(`UPDATE local_print_jobs SET job_status = 'FAILED', last_error = 'document annulled', updated_at = ?2
		WHERE job_status IN ('PENDING', '` + jobHeld + `') AND invoice_id`+documentAndReceipts, documentID, nowRFC); err != nil {
		return err
	}
	_, err := tx.Exec(`UPDATE invoices SET print_status = 'NOT_PRINTED' WHERE print_status IN ('PENDING', 'HELD') AND id`+documentAndReceipts, documentID)
	return err
}

// releaseSaleSources returns the PF, CMs and GRs of an annulled sale to "not invoiced", unless another
// valid document still invoices them. The links stay as history.
func releaseSaleSources(tx *sql.Tx, saleID, statusAt, operatorID string) error {
	for _, link := range saleSources {
		if _, err := tx.Exec(`UPDATE invoices SET document_status = 'N', status_changed_at = ?2, status_source_id = ?3
			WHERE document_status = 'F'
			AND id IN (SELECT `+link.column+` FROM `+link.table+` WHERE sale_invoice_id = ?1)
			AND NOT EXISTS (SELECT 1 FROM `+link.table+` r JOIN invoices s ON s.id = r.sale_invoice_id
				WHERE r.`+link.column+` = invoices.id AND s.document_status <> 'A')`, saleID, statusAt, operatorID); err != nil {
			return fmt.Errorf("store: release %s: %w", link.table, err)
		}
	}
	return nil
}

// CorrectSaleParams is input for CorrectSale (validated by service.CorrectSale).
type CorrectSaleParams struct {
	AnnulParams
	Buyer               domain.CustomerInput // from domain.ApplyBuyer
	BuyerIsBusiness     bool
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
		Address    string `json:"address,omitempty"`
	}{p.DocumentID, p.Reason, p.Buyer.TaxID, p.Buyer.CompanyName, p.Buyer.Address().String()})
	businessKey := p.StoreID + "|correct-sale|" + p.DocumentID + "|" + p.RequestID

	settled, err := d.announceAnnulment(p.DocumentID)
	if err != nil {
		return nil, err
	}
	defer settled()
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
	if _, err := d.annulInTx(tx, p.AnnulParams); err != nil {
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
		return IssueParams{}, ErrAnnulNotAllowed
	}
	old, err := loadOriginalCustomer(tx, p.DocumentID)
	if err != nil {
		return IssueParams{}, err
	}
	buyer := p.Buyer
	if buyer.TaxID == old.TaxID {
		was := domain.CustomerInput{AddressDetail: old.AddressDetail, City: old.City, PostalCode: old.PostalCode, Country: old.Country}
		if buyer.Address().IsZero() {
			buyer.AddressDetail, buyer.City, buyer.PostalCode, buyer.Country = old.AddressDetail, old.City, old.PostalCode, old.Country
		}
		if buyer.CompanyName == old.CompanyName && buyer.Address() == was.Address() {
			return IssueParams{}, refusal.New(refusal.CorrectionNoChange, "store: buyer is unchanged")
		}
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
	snap.SetBuyerBusiness(p.BuyerIsBusiness)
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
	consultas, err := queryStrings(tx, `SELECT consulta_invoice_id FROM invoice_consulta_references WHERE sale_invoice_id = ? ORDER BY rowid`, orig.ID)
	if err != nil {
		return IssueParams{}, err
	}
	credited, err := queryStrings(tx, `SELECT credited_invoice_id FROM invoice_correction_references WHERE sale_invoice_id = ?`, orig.ID)
	if err != nil {
		return IssueParams{}, err
	}
	return IssueParams{
		StoreID: p.StoreID, RequestID: p.RequestID, DocType: docType, Snapshot: snap, OperatorID: p.OperatorID,
		StationID: p.StationID, FiscalTerminalID: p.FiscalTerminalID, FiscalTerminalLabel: p.FiscalTerminalLabel,
		InvoiceLocale: p.InvoiceLocale, ProformaID: strings.Join(proformas, ""), DeliveryNoteIDs: deliveries, ConsultaIDs: consultas,
		CorrectsInvoiceID: strings.Join(credited, ""), NowUTC: p.NowUTC, correction: fix,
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
		`+primaryPaymentMethodSubquery+`,
		COALESCE((SELECT p.amount FROM invoice_payments p WHERE p.invoice_id = i.id AND p.method = 'CASH' LIMIT 1), ''),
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
		if err := rows.Scan(&r.replaces.ID, &r.replaces.InvoiceNo, &r.replaces.Date, &r.Amount, &r.PaymentMethod, &r.CashPart, &r.Reason); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func queryStrings(q creditLineQuerier, query string, args ...any) ([]string, error) {
	rows, err := q.Query(query, args...)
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

// LoadSaleCorrectionState fills what the detail page says about annulment, for invoices, notes and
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
	if domain.IsAnnullableIssuedType(det.DocumentType) {
		det.CanAnnul = det.DocumentStatus == domain.DocumentSigned
		det.AnnulBlockedByNote = !det.CanAnnul && det.DocumentStatus != domain.WorkStatusAnnulled
	}
	if det.CanAnnul && det.DocumentType == domain.DocumentND {
		if det.AnnulBlockedByReceipts, err = receiptsPaying(d.SQL, det.DocumentID); err != nil {
			return err
		}
		det.CanAnnul = len(det.AnnulBlockedByReceipts) == 0
	}
	return d.SQL.QueryRow(`SELECT EXISTS (SELECT 1 FROM saft_exports e JOIN invoices i ON i.store_id = e.store_id
		WHERE i.id = ? AND ? BETWEEN e.start_date AND e.end_date)`, det.DocumentID, date).Scan(&det.SAFTExported)
}
