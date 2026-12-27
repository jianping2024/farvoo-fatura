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

// ErrNCSeriesMissing indicates no ACTIVE NC series with validation_code.
var ErrNCSeriesMissing = errors.New("store: NC series missing")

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
	NowUTC              time.Time
}

type origInvoiceRow struct {
	ID, InvoiceNo, DocType, DocStatus, GrossTotal, CreditedGross, DebitedGross string
	InvoiceDate                                                                string
	SourceSystem, SourceSaleID, ScopeType, ScopeID, FiscalPurpose              string
	DisplayMetaJSON                                                            string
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

	var tz, nif, legalName, businessName, addr, city, postal, taxRegion string
	cert := software.CertificateNumber
	err = tx.QueryRow(`SELECT timezone, tax_registration_number, legal_name, COALESCE(business_name,''),
		address_detail, city, postal_code, tax_country_region
		FROM taxpayer_settings WHERE store_id = ?`, p.StoreID).
		Scan(&tz, &nif, &legalName, &businessName, &addr, &city, &postal, &taxRegion)
	if err != nil {
		return nil, fmt.Errorf("store: taxpayer_settings: %w", err)
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.FixedZone("Europe/Lisbon", 0)
	}
	localNow := p.NowUTC.In(loc)
	invoiceDate := localNow.Format("2006-01-02")
	systemEntry := localNow.Format("2006-01-02T15:04:05")
	if err := assertClockNotBeforeStoreLast(tx, p.StoreID, systemEntry); err != nil {
		return nil, err
	}

	var seriesID, seriesCode, validationCode, lastHash string
	var lastNumber int64
	err = tx.QueryRow(`SELECT id, series_code, validation_code, last_number, last_hash
		FROM series WHERE store_id = ? AND document_type = 'NC' AND status = 'ACTIVE'
		ORDER BY fiscal_year DESC LIMIT 1`, p.StoreID).
		Scan(&seriesID, &seriesCode, &validationCode, &lastNumber, &lastHash)
	if err != nil {
		return nil, ErrNCSeriesMissing
	}
	if validationCode == "" {
		return nil, ErrNCSeriesMissing
	}

	seq := lastNumber + 1
	invoiceNo := compliance.FormatInvoiceNo("NC", seriesCode, seq)
	atcud := compliance.FormatATCUD(validationCode, seq)
	grossStr := compliance.Money2(total.Gross)
	netStr := compliance.Money2(total.Net)
	taxStr := compliance.Money2(total.Tax)

	signPayload := compliance.BuildSignPayload(invoiceDate, systemEntry, invoiceNo, grossStr, lastHash)
	hashB64, hashControl, keyVersion, err := signer.Sign(signPayload)
	if err != nil {
		return nil, fmt.Errorf("store: sign: %w", err)
	}

	cust, err := loadOriginalCustomer(tx, p.OriginalInvoiceID)
	if err != nil {
		return nil, err
	}

	qr, err := compliance.BuildQR(compliance.QRInput{
		IssuerNIF:              nif,
		CustomerTaxID:          cust.TaxID,
		CustomerCountry:        cust.Country,
		DocumentType:           "NC",
		DocumentStatus:         "N",
		InvoiceDate:            localNow,
		InvoiceNo:              invoiceNo,
		ATCUD:                  atcud,
		Buckets:                total.Buckets,
		TaxPayable:             taxStr,
		GrossTotal:             grossStr,
		HashBase64:             hashB64,
		SoftwareCertificateNum: cert,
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
		InvoiceNo:                 invoiceNo,
		IssuedAt:                  systemEntry,
		TableDisplayName:          tableName,
		LegalName:                 legalName,
		BusinessName:              businessName,
		TaxRegistrationNumber:     nif,
		Address:                   fmt.Sprintf("%s, %s %s", addr, postal, city),
		SoftwareCertificateNumber: cert,
		CustomerTaxID:             cust.TaxID,
		CustomerName:              cust.CompanyName,
		CustomerCountry:           cust.Country,
		Lines:                     toPrintLines(correctivePrintLines(ncLines)),
		Buckets:                   total.Buckets,
		NetTotal:                  netStr,
		TaxPayable:                taxStr,
		GrossTotal:                grossStr,
		Payments:                  []domain.PaymentInput{{Method: payMethod, Amount: grossStr}},
		ATCUD:                     atcud,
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

	if _, err := tx.Exec(`UPDATE series SET last_number = ?, last_hash = ?, updated_at = ? WHERE id = ?`,
		seq, hashB64, nowRFC, seriesID); err != nil {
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
		docID, p.StoreID, seriesID, seriesCode, seq, invoiceNo,
		atcud, hashB64, hashControl, keyVersion, lastHash, qr,
		invoiceDate, systemEntry,
		grossStr, netStr, taxStr, p.OperatorID,
		cert, nullStr(sourceSystem), nullStr(orig.SourceSaleID),
		nullStr(orig.ScopeType), nullStr(orig.ScopeID),
		fiscalPurpose, nullStr(orig.DisplayMetaJSON), nowRFC, termID, termLabel)
	if err != nil {
		return nil, fmt.Errorf("store: insert NC invoice: %w", err)
	}

	for _, ln := range ncLines {
		lineID, err := insertInvoiceLine(tx, docID, taxRegion, ln.preparedLine)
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

	newCreditedStr := compliance.Money2(newCredited)
	newStatus := string(domain.DocumentCreditedPartial)
	if newCredited.Equal(origGross) {
		newStatus = string(domain.DocumentCreditedFull)
	}
	_, err = tx.Exec(`UPDATE invoices SET credited_gross_total = ?, document_status = ? WHERE id = ?`,
		newCreditedStr, newStatus, p.OriginalInvoiceID)
	if err != nil {
		return nil, fmt.Errorf("store: update original: %w", err)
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
		InvoiceNo:      invoiceNo,
		ATCUD:          atcud,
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
	err := tx.QueryRow(`SELECT id, invoice_no, document_type, document_status, gross_total,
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
	return hashJSON(body)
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
