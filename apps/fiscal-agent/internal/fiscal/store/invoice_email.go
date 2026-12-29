package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/ptnif"

	"github.com/google/uuid"
)

// InvoiceEmailLogRow is one row in invoice_email_logs.
type InvoiceEmailLogRow struct {
	ID                string `json:"id"`
	InvoiceID         string `json:"invoice_id"`
	StoreID           string `json:"store_id"`
	RecipientEmail    string `json:"recipient_email"`
	Locale            string `json:"locale"`
	Status            string `json:"status"`
	CopyLabel         string `json:"copy_label"`
	Provider          string `json:"provider,omitempty"`
	ProviderMessageID string `json:"provider_message_id,omitempty"`
	ErrorCode         string `json:"error_code,omitempty"`
	ErrorMessage      string `json:"error_message,omitempty"`
	OperatorID        string `json:"operator_id"`
	CreatedAt         string `json:"created_at"`
}

// InsertInvoiceEmailLogInput is the input for InsertInvoiceEmailLog.
type InsertInvoiceEmailLogInput struct {
	InvoiceID         string
	StoreID           string
	RecipientEmail    string
	Locale            string
	Status            string
	CopyLabel         string
	Provider          string
	ProviderMessageID string
	ErrorCode         string
	ErrorMessage      string
	OperatorID        string
}

// InsertInvoiceEmailLog appends one email delivery attempt for an invoice.
func (d *DB) InsertInvoiceEmailLog(in InsertInvoiceEmailLogInput) (*InvoiceEmailLogRow, error) {
	id := uuid.NewString()
	now := time.Now().UTC().Format(time.RFC3339)
	locale := strings.TrimSpace(in.Locale)
	if locale == "" {
		locale = "pt-PT"
	}
	errMsg := strings.TrimSpace(in.ErrorMessage)
	if len(errMsg) > 200 {
		errMsg = errMsg[:200]
	}
	_, err := d.SQL.Exec(`INSERT INTO invoice_email_logs (
		id, invoice_id, store_id, recipient_email, locale, status, copy_label,
		provider, provider_message_id, error_code, error_message, operator_id, created_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, in.InvoiceID, in.StoreID, strings.ToLower(strings.TrimSpace(in.RecipientEmail)),
		locale, in.Status, in.CopyLabel,
		nullStr(in.Provider), nullStr(in.ProviderMessageID),
		nullStr(in.ErrorCode), nullStr(errMsg),
		in.OperatorID, now)
	if err != nil {
		return nil, err
	}
	return &InvoiceEmailLogRow{
		ID:                id,
		InvoiceID:         in.InvoiceID,
		StoreID:           in.StoreID,
		RecipientEmail:    strings.ToLower(strings.TrimSpace(in.RecipientEmail)),
		Locale:            locale,
		Status:            in.Status,
		CopyLabel:         in.CopyLabel,
		Provider:          in.Provider,
		ProviderMessageID: in.ProviderMessageID,
		ErrorCode:         in.ErrorCode,
		ErrorMessage:      errMsg,
		OperatorID:        in.OperatorID,
		CreatedAt:         now,
	}, nil
}

// ListInvoiceEmailLogs returns email attempts for one invoice newest first.
func (d *DB) ListInvoiceEmailLogs(invoiceID string, limit int) ([]InvoiceEmailLogRow, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := d.SQL.Query(`SELECT
		id, invoice_id, store_id, recipient_email, locale, status, copy_label,
		COALESCE(provider,''), COALESCE(provider_message_id,''),
		COALESCE(error_code,''), COALESCE(error_message,''),
		operator_id, created_at
		FROM invoice_email_logs
		WHERE invoice_id = ?
		ORDER BY created_at DESC, rowid DESC
		LIMIT ?`, invoiceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []InvoiceEmailLogRow{}
	for rows.Next() {
		var r InvoiceEmailLogRow
		if err := rows.Scan(
			&r.ID, &r.InvoiceID, &r.StoreID, &r.RecipientEmail, &r.Locale, &r.Status, &r.CopyLabel,
			&r.Provider, &r.ProviderMessageID, &r.ErrorCode, &r.ErrorMessage,
			&r.OperatorID, &r.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// HasSentInvoiceEmail reports whether the invoice has at least one status='sent' log row.
func (d *DB) HasSentInvoiceEmail(invoiceID string) (bool, error) {
	var n int
	err := d.SQL.QueryRow(`SELECT COUNT(1) FROM invoice_email_logs WHERE invoice_id = ? AND status = 'sent'`, invoiceID).Scan(&n)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// UpdateCustomerEmail saves a normalized email for a non-consumidor-final customer.
func (d *DB) UpdateCustomerEmail(customerTaxID, email string) error {
	tax := strings.TrimSpace(customerTaxID)
	if tax == "" || tax == ptnif.FinalConsumer {
		return fmt.Errorf("store: cannot persist email for consumidor final")
	}
	em := strings.ToLower(strings.TrimSpace(email))
	if em == "" {
		return nil
	}
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := d.SQL.Exec(`UPDATE customers SET email = ?, updated_at = ? WHERE customer_tax_id = ?`, em, now, tax)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// InvoiceEmailSnapshotLine is one frozen line read from invoice_lines.
type InvoiceEmailSnapshotLine struct {
	LineNumber         int    `json:"line_number"`
	ProductCode        string `json:"product_code"`
	Description        string `json:"description"`
	Quantity           string `json:"quantity"`
	UnitOfMeasure      string `json:"unit_of_measure"`
	UnitPriceNet       string `json:"unit_price_net"`
	UnitPriceGross     string `json:"unit_price_gross"`
	LineBeforeDiscount string `json:"line_before_discount"`
	DiscountAmount     string `json:"discount_amount"`
	LineNet            string `json:"line_net"`
	LineTax            string `json:"line_tax"`
	LineGross          string `json:"line_gross"`
	VATRate            string `json:"vat_rate"`
	TaxCode            string `json:"tax_code"`
	TaxExemptionCode   string `json:"tax_exemption_code,omitempty"`
	TaxExemptionReason string `json:"tax_exemption_reason,omitempty"`
}

// InvoiceEmailSnapshotPayment is one frozen payment row from invoice_payments.
type InvoiceEmailSnapshotPayment struct {
	Method string `json:"method"`
	Amount string `json:"amount"`
}

// InvoiceEmailSnapshot holds all frozen SQLite fields required to render an invoice PDF in the cloud.
type InvoiceEmailSnapshot struct {
	DocumentID                string
	StoreID                   string
	DocumentType              string
	InvoiceNo                 string
	ATCUD                     string
	InvoiceDate               string
	SystemEntryDate           string
	DocumentStatus            string
	StatusReason              string
	Hash                      string
	HashControl               int
	QRContent                 string
	SoftwareCertificateNumber string
	NetTotal                  string
	TaxPayable                string
	GrossTotal                string
	CustomerTaxID             string
	CustomerName              string
	CustomerAddress           string
	CustomerCity              string
	CustomerPostalCode        string
	CustomerCountry           string
	OriginalInvoiceNo         string
	CreditReason              string
	Lines                     []InvoiceEmailSnapshotLine
	Payments                  []InvoiceEmailSnapshotPayment
}

// GetInvoiceEmailSnapshot loads the immutable snapshot for one invoice.
func (d *DB) GetInvoiceEmailSnapshot(invoiceID string) (*InvoiceEmailSnapshot, error) {
	var s InvoiceEmailSnapshot
	var recovered RecoveredFrom
	err := d.SQL.QueryRow(`SELECT
		i.id, i.store_id, i.document_type, i.invoice_no, i.atcud,
		i.invoice_date, i.system_entry_date, i.document_status, COALESCE(i.status_reason,''),
		i.hash, i.hash_control, i.qr_content, i.software_certificate_number,
		`+recoveredFromSelect+`, i.net_total, i.tax_payable, i.gross_total,
		COALESCE(cs.customer_tax_id,'999999990'), COALESCE(cs.company_name,'Consumidor Final'),
		COALESCE(cs.address_detail,'Desconhecido'), COALESCE(cs.city,'Desconhecido'),
		COALESCE(cs.postal_code,'Desconhecido'), COALESCE(cs.country,'PT')
		FROM invoices i
		LEFT JOIN invoice_customer_snapshots cs ON cs.invoice_id = i.id
		WHERE i.id = ?`, invoiceID).Scan(
		&s.DocumentID, &s.StoreID, &s.DocumentType, &s.InvoiceNo, &s.ATCUD,
		&s.InvoiceDate, &s.SystemEntryDate, &s.DocumentStatus, &s.StatusReason,
		&s.Hash, &s.HashControl, &s.QRContent, &s.SoftwareCertificateNumber,
		&recovered.Source, &recovered.No,
		&s.NetTotal, &s.TaxPayable, &s.GrossTotal,
		&s.CustomerTaxID, &s.CustomerName, &s.CustomerAddress,
		&s.CustomerCity, &s.CustomerPostalCode, &s.CustomerCountry,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	lineRows, err := d.SQL.Query(`SELECT
		line_number, product_code, COALESCE(display_name, product_description),
		quantity, unit_of_measure, unit_price_net, unit_price_gross,
		line_before_discount, discount_amount, line_net, line_tax, line_gross, vat_rate, tax_code,
		COALESCE(tax_exemption_code,''), COALESCE(tax_exemption_reason,'')
		FROM invoice_lines
		WHERE invoice_id = ?
		ORDER BY line_number ASC`, invoiceID)
	if err != nil {
		return nil, err
	}
	defer lineRows.Close()
	for lineRows.Next() {
		var l InvoiceEmailSnapshotLine
		if err := lineRows.Scan(
			&l.LineNumber, &l.ProductCode, &l.Description,
			&l.Quantity, &l.UnitOfMeasure, &l.UnitPriceNet, &l.UnitPriceGross,
			&l.LineBeforeDiscount, &l.DiscountAmount, &l.LineNet, &l.LineTax, &l.LineGross, &l.VATRate, &l.TaxCode,
			&l.TaxExemptionCode, &l.TaxExemptionReason,
		); err != nil {
			return nil, err
		}
		s.Lines = append(s.Lines, l)
	}
	if err := lineRows.Err(); err != nil {
		return nil, err
	}

	payRows, err := d.SQL.Query(`SELECT method, amount FROM invoice_payments WHERE invoice_id = ? ORDER BY rowid ASC`, invoiceID)
	if err != nil {
		return nil, err
	}
	defer payRows.Close()
	for payRows.Next() {
		var p InvoiceEmailSnapshotPayment
		if err := payRows.Scan(&p.Method, &p.Amount); err != nil {
			return nil, err
		}
		s.Payments = append(s.Payments, p)
	}
	if err := payRows.Err(); err != nil {
		return nil, err
	}

	// Best-effort NC/ND reference lookup (first linked original invoice).
	var origNo, reason string
	refErr := d.SQL.QueryRow(`SELECT r.original_invoice_no, r.reason
		FROM invoice_line_references r
		JOIN invoice_lines l ON l.id = r.credit_line_id
		WHERE l.invoice_id = ?
		ORDER BY l.line_number ASC LIMIT 1`, invoiceID).Scan(&origNo, &reason)
	if refErr == nil {
		s.OriginalInvoiceNo = origNo
		s.CreditReason = reason
	}
	// A corrected invoice names the annulled or credited one; any sale names another day of the supply (Ofício-Circulado 25131/2026).
	var annulledNo, creditedNo, supplyDate string
	if err := d.SQL.QueryRow(`SELECT COALESCE(`+quotedNo("old")+`,''), COALESCE(`+quotedNo("cr")+`,''), COALESCE(i.supply_date,'')
		FROM invoices i LEFT JOIN invoices old ON old.id = i.replaces_invoice_id
		LEFT JOIN invoice_correction_references r ON r.sale_invoice_id = i.id LEFT JOIN invoices cr ON cr.id = r.credited_invoice_id
		WHERE i.id = ?`, invoiceID).Scan(&annulledNo, &creditedNo, &supplyDate); err != nil {
		return nil, err
	}
	if domain.IsSaleDocumentType(domain.DocumentType(s.DocumentType)) {
		var notes []string
		if creditedNo != "" {
			s.OriginalInvoiceNo = creditedNo
			notes = append(notes, "Corrige fatura creditada "+creditedNo)
		}
		if annulledNo != "" {
			s.OriginalInvoiceNo = annulledNo
			notes = append(notes, "Substitui documento anulado")
		}
		if supplyDate != "" {
			notes = append(notes, "Data dos bens/serviços: "+supplyDate)
		}
		if len(notes) > 0 {
			s.CreditReason = strings.Join(notes, ". ")
		}
	}
	// The PDF prints this text where paper has its own line (Despacho 8632/2014 2.2.9, 2.2.11).
	if recovered.Source != "" {
		text := domain.RecoveredCopyText(recovered.Mark(s.DocumentType))
		s.CreditReason = strings.Trim(text+". "+s.CreditReason, ". ")
	}

	return &s, nil
}
