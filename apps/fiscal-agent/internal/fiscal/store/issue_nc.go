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
	fiscalprint "farvoo-fiscal-agent/internal/fiscal/print"
	"farvoo-fiscal-agent/internal/fiscal/software"

	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"github.com/google/uuid"
)

// ErrCreditNotAllowed indicates the original invoice cannot be credited.
var ErrCreditNotAllowed = errors.New("store: credit not allowed")

// ErrCreditAmountExceeded indicates cumulative credit would exceed original gross.
var ErrCreditAmountExceeded = errors.New("store: credit amount exceeded")

// CreditLineInput is one partial credit line (validated by service).
type CreditLineInput struct {
	OriginalLineNumber int
	Quantity           string
	LineGross          string
}

// IssueNCParams is input for IssueNC (validated by service.IssueCreditNote).
type IssueNCParams struct {
	StoreID             string
	RequestID           string
	OriginalInvoiceID   string
	OperatorID          string
	StationID           string
	FiscalTerminalID    string
	FiscalTerminalLabel string
	Reason              string
	CreditFull          bool
	Lines               []CreditLineInput
	InvoiceLocale       string
	Recovery            *domain.Recovery // set: the document was first issued elsewhere
	NowUTC              time.Time
}

type origInvoiceRow struct {
	ID, InvoiceNo                                                 string // InvoiceNo: see quotedNo
	DocType, DocStatus, GrossTotal, CreditedGross, DebitedGross   string
	InvoiceDate                                                   string
	SourceSystem, SourceSaleID, ScopeType, ScopeID, FiscalPurpose string
	DisplayMetaJSON                                               string
}

type origLineRow struct {
	ID, ProductCode, ProductEAN, ProductDescription, DisplayName                                   string
	LineNumber                                                                                     int
	Quantity, UnitOfMeasure, UnitPriceGross                                                        string
	LineGross, DiscountAmount, VATRate, TaxCode, TaxExemptionCode, TaxExemptionReason, ProductType string
}

type origCustomerRow struct {
	TaxID, CompanyName, AddressDetail, City, PostalCode, Country string
}

// IssueNC is the ONLY SQLite write path for NC credit notes.
func (d *DB) IssueNC(ctx context.Context, signer Signer, p IssueNCParams) (*IssueRecord, error) {
	_ = ctx
	if p.NowUTC.IsZero() {
		p.NowUTC = time.Now().UTC()
	}
	payloadHash := creditPayloadHash(p)
	businessKey := correctiveBusinessKey(p.StoreID, "credit", p.OriginalInvoiceID, p.RequestID, p.CreditFull)

	tx, err := d.SQL.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if rec, hit, err := d.lookupIdempotency(tx, p.StoreID, p.RequestID, businessKey, payloadHash); err != nil {
		return nil, err
	} else if hit {
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return rec, nil
	}

	orig, err := loadOriginalInvoice(tx, p.StoreID, p.OriginalInvoiceID)
	if err != nil {
		return nil, err
	}
	if err := validateCreditOriginal(orig); err != nil {
		return nil, err
	}

	origLines, err := loadOriginalLines(tx, p.OriginalInvoiceID)
	if err != nil {
		return nil, err
	}
	creditedByLine, err := loadCreditedByLine(tx, p.OriginalInvoiceID)
	if err != nil {
		return nil, err
	}

	ncLines, total, err := buildCorrectiveLines(origLines, creditedByLine, p.CreditFull, p.Lines)
	if err != nil {
		return nil, err
	}
	if len(ncLines) == 0 {
		return nil, refusal.New(refusal.LinesRequired, "store: no credit lines")
	}

	origGross, _ := compliance.ParseDecimal(orig.GrossTotal)
	creditedTot, _ := compliance.ParseDecimal(orig.CreditedGross)
	newCredited := creditedTot.Add(total.Gross)
	if newCredited.GreaterThan(origGross) {
		return nil, ErrCreditAmountExceeded
	}

	h, err := d.openDocument(tx, p.StoreID, "NC", p.NowUTC, p.Recovery)
	if err != nil {
		return nil, err
	}
	grossStr := compliance.Money2(total.Gross)
	netStr := compliance.Money2(total.Net)
	taxStr := compliance.Money2(total.Tax)

	hashB64, hashControl, keyVersion, err := signer.Sign(h.signPayload(grossStr))
	if err != nil {
		return nil, fmt.Errorf("store: sign: %w", err)
	}

	cust, err := loadOriginalCustomer(tx, p.OriginalInvoiceID)
	if err != nil {
		return nil, err
	}

	qr, err := compliance.BuildQR(compliance.QRInput{
		IssuerNIF:              h.issuer.nif,
		CustomerTaxID:          cust.TaxID,
		CustomerCountry:        cust.Country,
		DocumentType:           "NC",
		DocumentStatus:         "N",
		InvoiceDate:            h.day,
		InvoiceNo:              h.invoiceNo,
		ATCUD:                  h.atcud,
		Buckets:                total.Buckets,
		TaxPayable:             taxStr,
		GrossTotal:             grossStr,
		HashBase64:             hashB64,
		SoftwareCertificateNum: software.CertificateNumber,
	})
	if err != nil {
		return nil, err
	}

	payMethod := "CASH"
	var payMethodScan sql.NullString
	_ = tx.QueryRow(`SELECT method FROM invoice_payments WHERE invoice_id = ? ORDER BY rowid LIMIT 1`, p.OriginalInvoiceID).
		Scan(&payMethodScan)
	if payMethodScan.Valid && payMethodScan.String != "" {
		payMethod = payMethodScan.String
	}

	docID := uuid.NewString()
	printJobID := uuid.NewString()
	idemID := uuid.NewString()
	nowRFC := p.NowUTC.Format(time.RFC3339)

	tableName := tableNameFromMeta(orig.DisplayMetaJSON)
	printPayload, payloadHashPrint, err := fiscalprint.BuildPayload(fiscalprint.BuildInput{
		DocumentID:                docID,
		DocumentType:              "NC",
		PrintPurpose:              string(domain.PrintOriginal),
		InvoiceNo:                 h.invoiceNo,
		IssuedAt:                  h.printedAt(),
		RecoveredFrom:             h.recoveredFrom(),
		TableDisplayName:          tableName,
		LegalName:                 h.issuer.legalName,
		BusinessName:              h.issuer.businessName,
		TaxRegistrationNumber:     h.issuer.nif,
		Address:                   h.issuer.address(),
		SoftwareCertificateNumber: software.CertificateNumber,
		CustomerTaxID:             cust.TaxID,
		CustomerName:              cust.CompanyName,
		CustomerCountry:           cust.Country,
		CustomerAddress:           cust.address(),
		Lines:                     toPrintLines(correctivePrintLines(ncLines)),
		Buckets:                   total.Buckets,
		NetTotal:                  netStr,
		TaxPayable:                taxStr,
		GrossTotal:                grossStr,
		Payments:                  []domain.PaymentInput{{Method: payMethod, Amount: grossStr}},
		ATCUD:                     h.atcud,
		QRContent:                 qr,
		Hash:                      hashB64,
		HashControl:               hashControl,
		OriginalInvoiceNo:         orig.InvoiceNo,
		CreditReason:              p.Reason,
		InvoiceLocale:             p.InvoiceLocale,
	})
	if err != nil {
		return nil, err
	}

	sourceSystem := orig.SourceSystem
	if sourceSystem == "" {
		sourceSystem = "LOCAL"
	}
	fiscalPurpose := "credit"

	termID, termLabel, err := requireFiscalTerminalFreeze(p.FiscalTerminalID, p.FiscalTerminalLabel)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(`INSERT INTO invoices (
		id, store_id, document_type, series_id, series_code, sequence_number, invoice_no,
		atcud, hash, hash_control, signing_key_version, previous_hash, qr_content,
		invoice_date, system_entry_date, document_status, print_status,
		gross_total, net_total, tax_payable, customer_id, source_id,
		software_certificate_number, source_system, source_sale_id, scope_type, scope_id,
		fiscal_purpose, external_bill_id, display_meta_json, credited_gross_total, created_at,
		fiscal_terminal_id, fiscal_terminal_label
	) VALUES (?, ?, 'NC', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'SIGNED', 'PENDING',
		?, ?, ?, NULL, ?, ?, ?, ?, ?, ?, ?, NULL, ?, '0.00', ?, ?, ?)`,
		docID, p.StoreID, h.series.ID, h.series.Code, h.seq, h.invoiceNo,
		h.atcud, hashB64, hashControl, keyVersion, h.series.lastHash, qr,
		h.invoiceDate, h.systemEntry,
		grossStr, netStr, taxStr, p.OperatorID,
		software.CertificateNumber, nullStr(sourceSystem), nullStr(orig.SourceSaleID),
		nullStr(orig.ScopeType), nullStr(orig.ScopeID),
		fiscalPurpose, nullStr(orig.DisplayMetaJSON), nowRFC, termID, termLabel)
	if err != nil {
		return nil, fmt.Errorf("store: insert NC invoice: %w", err)
	}
	if err := h.commit(tx, docID, hashB64, nowRFC); err != nil {
		return nil, err
	}

	for _, ln := range ncLines {
		lineID, err := insertInvoiceLine(tx, docID, h.issuer.taxRegion, ln.preparedLine)
		if err != nil {
			return nil, err
		}
		_, err = tx.Exec(`INSERT INTO invoice_line_references (
			id, credit_line_id, original_invoice_id, original_invoice_no, original_line_id, original_line_number, reason
		) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			uuid.NewString(), lineID, p.OriginalInvoiceID, orig.InvoiceNo, ln.Orig.ID, ln.Orig.LineNumber, p.Reason)
		if err != nil {
			return nil, fmt.Errorf("store: insert line reference: %w", err)
		}
	}

	_, err = tx.Exec(`INSERT INTO invoice_customer_snapshots (
		invoice_id, customer_tax_id, company_name, address_detail, city, postal_code, country, account_id, self_billing_indicator
	) VALUES (?, ?, ?, ?, ?, ?, ?, 'Desconhecido', 0)`,
		docID, cust.TaxID, cust.CompanyName, cust.AddressDetail, cust.City, cust.PostalCode, cust.Country)
	if err != nil {
		return nil, err
	}

	if err = insertInvoicePayment(tx, docID, nowRFC, p.OperatorID, domain.PaymentInput{
		Method: payMethod, Amount: grossStr,
	}); err != nil {
		return nil, err
	}

	if err := refreshInvoiceBalance(tx, p.OriginalInvoiceID); err != nil {
		return nil, err
	}

	payloadJSON, err := json.Marshal(printPayload)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(`INSERT INTO local_print_jobs (
		id, invoice_id, document_type, print_purpose, job_status, logical_role,
		payload_json, payload_hash, attempts, last_error, created_at, updated_at, printed_at, created_by, station_id
	) VALUES (?, ?, 'NC', 'ORIGINAL', 'PENDING', 'fiscal_receipt_printer', ?, ?, 0, NULL, ?, ?, NULL, ?, ?)`,
		printJobID, docID, string(payloadJSON), payloadHashPrint, nowRFC, nowRFC, p.OperatorID, nullStr(p.StationID))
	if err != nil {
		return nil, fmt.Errorf("store: insert print job: %w", err)
	}

	_, err = tx.Exec(`INSERT INTO idempotency_keys (
		id, store_id, request_id, request_payload_hash, business_key, invoice_id, created_at
	) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		idemID, p.StoreID, p.RequestID, payloadHash, businessKey, docID, nowRFC)
	if err != nil {
		return nil, fmt.Errorf("store: idempotency: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return &IssueRecord{
		DocumentID:     docID,
		InvoiceNo:      h.invoiceNo,
		ATCUD:          h.atcud,
		DocumentType:   domain.DocumentNC,
		DocumentStatus: domain.DocumentSigned,
		PrintJobID:     printJobID,
		PrintStatus:    domain.PrintPending,
		IssuedAt:       p.NowUTC,
		Hash:           hashB64,
		QRContent:      qr,
		IdempotentHit:  false,
	}, nil
}

func validateCreditOriginal(orig *origInvoiceRow) error {
	switch orig.DocType {
	case string(domain.DocumentFT), string(domain.DocumentFS), string(domain.DocumentFR):
	default:
		return ErrCreditNotAllowed
	}
	switch orig.DocStatus {
	case string(domain.DocumentSigned), string(domain.DocumentCreditedPartial):
	default:
		return ErrCreditNotAllowed
	}
	return nil
}

func loadOriginalInvoice(tx *sql.Tx, storeID, invoiceID string) (*origInvoiceRow, error) {
	var o origInvoiceRow
	var displayMeta sql.NullString
	err := tx.QueryRow(`SELECT id, `+quotedNo("invoices")+`, document_type, document_status, gross_total,
		COALESCE(credited_gross_total,'0.00'), COALESCE(debited_gross_total,'0.00'), invoice_date,
		COALESCE(source_system,''), COALESCE(source_sale_id,''), COALESCE(scope_type,''), COALESCE(scope_id,''),
		COALESCE(fiscal_purpose,''), display_meta_json
		FROM invoices WHERE id = ? AND store_id = ?`, invoiceID, storeID).
		Scan(&o.ID, &o.InvoiceNo, &o.DocType, &o.DocStatus, &o.GrossTotal, &o.CreditedGross, &o.DebitedGross,
			&o.InvoiceDate,
			&o.SourceSystem, &o.SourceSaleID, &o.ScopeType, &o.ScopeID, &o.FiscalPurpose, &displayMeta)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if displayMeta.Valid {
		o.DisplayMetaJSON = displayMeta.String
	}
	return &o, nil
}

func loadOriginalLines(tx *sql.Tx, invoiceID string) ([]origLineRow, error) {
	rows, err := tx.Query(`SELECT id, line_number, product_code, COALESCE(product_ean,''), product_description, COALESCE(display_name,''),
		quantity, unit_of_measure, unit_price_gross, line_gross, discount_amount,
		vat_rate, tax_code, COALESCE(tax_exemption_code,''), COALESCE(tax_exemption_reason,''), product_type
		FROM invoice_lines WHERE invoice_id = ? ORDER BY line_number`, invoiceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []origLineRow
	for rows.Next() {
		var l origLineRow
		if err := rows.Scan(&l.ID, &l.LineNumber, &l.ProductCode, &l.ProductEAN, &l.ProductDescription, &l.DisplayName,
			&l.Quantity, &l.UnitOfMeasure, &l.UnitPriceGross, &l.LineGross, &l.DiscountAmount,
			&l.VATRate, &l.TaxCode, &l.TaxExemptionCode, &l.TaxExemptionReason, &l.ProductType); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func loadOriginalCustomer(tx *sql.Tx, invoiceID string) (*origCustomerRow, error) {
	var c origCustomerRow
	err := tx.QueryRow(`SELECT customer_tax_id, company_name,
		COALESCE(address_detail,''), COALESCE(city,''), COALESCE(postal_code,''), country
		FROM invoice_customer_snapshots WHERE invoice_id = ?`, invoiceID).
		Scan(&c.TaxID, &c.CompanyName, &c.AddressDetail, &c.City, &c.PostalCode, &c.Country)
	if errors.Is(err, sql.ErrNoRows) {
		return &origCustomerRow{TaxID: "999999990", CompanyName: "Consumidor Final", Country: "PT"}, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func creditPayloadHash(p IssueNCParams) string {
	type lineHash struct {
		OriginalLineNumber int    `json:"original_line_number"`
		Quantity           string `json:"quantity,omitempty"`
		LineGross          string `json:"line_gross,omitempty"`
	}
	body := struct {
		OriginalInvoiceID string     `json:"original_invoice_id"`
		Reason            string     `json:"reason"`
		CreditFull        bool       `json:"credit_full"`
		Lines             []lineHash `json:"lines,omitempty"`
	}{
		OriginalInvoiceID: p.OriginalInvoiceID,
		Reason:            p.Reason,
		CreditFull:        p.CreditFull,
	}
	if !p.CreditFull {
		for _, ln := range p.Lines {
			body.Lines = append(body.Lines, lineHash{
				OriginalLineNumber: ln.OriginalLineNumber,
				Quantity:           strings.TrimSpace(ln.Quantity),
				LineGross:          strings.TrimSpace(ln.LineGross),
			})
		}
	}
	return recoveryHash(hashJSON(body), p.Recovery)
}

// tableNameFromMeta is the ONLY reader of the table name frozen on a document.
func tableNameFromMeta(displayMetaJSON string) string {
	if displayMetaJSON == "" {
		return ""
	}
	var meta struct {
		TableDisplayName string `json:"table_display_name"`
	}
	if json.Unmarshal([]byte(displayMetaJSON), &meta) == nil {
		return meta.TableDisplayName
	}
	return ""
}

func buyerIsBusiness(displayMetaJSON string) bool {
	var meta map[string]string
	return json.Unmarshal([]byte(displayMetaJSON), &meta) == nil && domain.BuyerIsBusiness(meta)
}

// address is the buyer's address as printed; "" when it is not known.
func (c origCustomerRow) address() string {
	return domain.CustomerInput{AddressDetail: c.AddressDetail, City: c.City, PostalCode: c.PostalCode, Country: c.Country}.Address().String()
}
