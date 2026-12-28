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
	"github.com/shopspring/decimal"
)

// ErrReceiptNotAllowed indicates the original invoice cannot receive an RG.
var ErrReceiptNotAllowed = errors.New("store: receipt not allowed")

// ErrReceiptAmountExceeded indicates RG amount exceeds remaining receivable.
var ErrReceiptAmountExceeded = errors.New("store: receipt amount exceeded")

// ErrRGSeriesMissing indicates no ACTIVE RG series with validation_code.
var ErrRGSeriesMissing = errors.New("store: RG series missing")

// IssueRGParams is input for IssueRG (validated by service.IssueReceipt).
type IssueRGParams struct {
	StoreID             string
	RequestID           string
	OriginalInvoiceID   string
	OperatorID          string
	StationID           string
	FiscalTerminalID    string
	FiscalTerminalLabel string
	Amount              string // empty when ReceiveFull
	ReceiveFull         bool
	PaymentMethod       string
	Reason              string
	InvoiceLocale       string
	NowUTC              time.Time

	replaces replacedDocument // set only by CorrectSale
}

// IssueRG is the ONLY SQLite write path for RG receipts.
func (d *DB) IssueRG(ctx context.Context, signer Signer, p IssueRGParams) (*IssueRecord, error) {
	_ = ctx
	if p.NowUTC.IsZero() {
		p.NowUTC = time.Now().UTC()
	}
	payMethod := domain.NormalizePaymentMethod(p.PaymentMethod)
	if payMethod == domain.PaymentAccount {
		return nil, refusal.New(refusal.PaymentMethodInvalid, "store: receipt payment_method cannot be ACCOUNT")
	}
	if !domain.IsKnownPaymentMethod(payMethod) {
		return nil, refusal.New(refusal.PaymentMethodInvalid, "store: unknown payment_method %q", p.PaymentMethod)
	}
	reason := strings.TrimSpace(p.Reason)
	if reason == "" {
		reason = "Recibo"
	}

	payloadHash := receiptPayloadHash(p, payMethod, reason)
	businessKey := receiptBusinessKey(p.StoreID, p.OriginalInvoiceID, p.RequestID)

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

	rec, err := d.issueReceiptInTx(tx, signer, p, payMethod, reason, payloadHash, businessKey)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return rec, nil
}

// issueReceiptInTx numbers, signs and stores one receipt inside the caller's transaction
// (IssueRG; CorrectSale, which re-issues the receipts of the replaced invoice).
func (d *DB) issueReceiptInTx(tx *sql.Tx, signer Signer, p IssueRGParams, payMethod, reason, payloadHash, businessKey string) (*IssueRecord, error) {
	orig, err := loadOriginalInvoice(tx, p.StoreID, p.OriginalInvoiceID)
	if err != nil {
		return nil, err
	}
	if err := validateReceiptOriginal(orig); err != nil {
		return nil, err
	}

	rem, err := receiptRemaining(tx, p.OriginalInvoiceID)
	if err != nil {
		return nil, err
	}
	remainingDec, _ := compliance.ParseDecimal(rem.RemainingReceivableTotal)
	if remainingDec.IsZero() {
		return nil, ErrReceiptAmountExceeded
	}

	var rgGross decimal.Decimal
	if p.ReceiveFull {
		rgGross = remainingDec
	} else {
		rgGross, err = compliance.ParseDecimal(strings.TrimSpace(p.Amount))
		if err != nil || !rgGross.IsPositive() {
			return nil, refusal.New(refusal.AmountInvalid, "store: receipt amount must be positive")
		}
		if rgGross.GreaterThan(remainingDec) {
			return nil, ErrReceiptAmountExceeded
		}
	}
	grossStr := compliance.Money2(rgGross)
	netStr := grossStr // receipt: no VAT re-charge; tax already on FT
	taxStr := "0.00"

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
		FROM series WHERE store_id = ? AND document_type = 'RG' AND status = 'ACTIVE'
		ORDER BY fiscal_year DESC LIMIT 1`, p.StoreID).
		Scan(&seriesID, &seriesCode, &validationCode, &lastNumber, &lastHash)
	if err != nil {
		return nil, ErrRGSeriesMissing
	}
	if validationCode == "" {
		return nil, ErrRGSeriesMissing
	}

	seq := lastNumber + 1
	invoiceNo := compliance.FormatInvoiceNo("RG", seriesCode, seq)
	atcud := compliance.FormatATCUD(validationCode, seq)

	signPayload := compliance.BuildSignPayload(invoiceDate, systemEntry, invoiceNo, grossStr, lastHash)
	hashB64, hashControl, keyVersion, err := signer.Sign(signPayload)
	if err != nil {
		return nil, fmt.Errorf("store: sign: %w", err)
	}

	cust, err := loadOriginalCustomer(tx, p.OriginalInvoiceID)
	if err != nil {
		return nil, err
	}

	buckets := []compliance.TaxBucket{{
		Rate: "0.00", TaxBase: netStr, TaxAmount: taxStr,
	}}
	qr, err := compliance.BuildQR(compliance.QRInput{
		IssuerNIF:              nif,
		CustomerTaxID:          cust.TaxID,
		CustomerCountry:        cust.Country,
		DocumentType:           "RG",
		DocumentStatus:         "N",
		InvoiceDate:            localNow,
		InvoiceNo:              invoiceNo,
		ATCUD:                  atcud,
		Buckets:                buckets,
		TaxPayable:             taxStr,
		GrossTotal:             grossStr,
		HashBase64:             hashB64,
		SoftwareCertificateNum: cert,
	})
	if err != nil {
		return nil, err
	}

	docID := uuid.NewString()
	printJobID := uuid.NewString()
	idemID := uuid.NewString()
	nowRFC := p.NowUTC.Format(time.RFC3339)

	line := preparedLine{
		LineNumber: 1, ProductCode: "RG-PAY", ProductDescription: "Recibo", DisplayName: "Recibo",
		Quantity: "1", UnitOfMeasure: "UN", UnitPriceGross: grossStr, LineBeforeDiscount: grossStr, DiscountAmount: "0.00",
		UnitPriceNet: netStr, LineGross: grossStr, LineNet: netStr, LineTax: taxStr, VATRate: "0.00",
		TaxCode: "NS", TaxExemptionCode: "M99", TaxExemptionReason: "Não sujeito — recibo", ProductType: "S",
	}
	tableName := tableNameFromMeta(orig.DisplayMetaJSON)
	printPayload, payloadHashPrint, err := fiscalprint.BuildPayload(fiscalprint.BuildInput{
		DocumentID:                docID,
		DocumentType:              "RG",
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
		Lines:                     toPrintLines([]preparedLine{line}),
		Buckets:                   buckets,
		NetTotal:                  netStr,
		TaxPayable:                taxStr,
		GrossTotal:                grossStr,
		Payments:                  []domain.PaymentInput{{Method: payMethod, Amount: grossStr}},
		ATCUD:                     atcud,
		QRContent:                 qr,
		Hash:                      hashB64,
		HashControl:               hashControl,
		OriginalInvoiceNo:         orig.InvoiceNo,
		CreditReason:              reason,
		InvoiceLocale:             p.InvoiceLocale,
		ReplacedInvoiceNo:         p.replaces.InvoiceNo,
	})
	if err != nil {
		return nil, err
	}

	if _, err := tx.Exec(`UPDATE series SET last_number = ?, last_hash = ?, updated_at = ? WHERE id = ?`,
		seq, hashB64, nowRFC, seriesID); err != nil {
		return nil, err
	}

	termID, termLabel, err := requireFiscalTerminalFreeze(p.FiscalTerminalID, p.FiscalTerminalLabel)
	if err != nil {
		return nil, err
	}
	sourceSystem := orig.SourceSystem
	if sourceSystem == "" {
		sourceSystem = "LOCAL"
	}

	_, err = tx.Exec(`INSERT INTO invoices (
		id, store_id, document_type, series_id, series_code, sequence_number, invoice_no,
		atcud, hash, hash_control, signing_key_version, previous_hash, qr_content,
		invoice_date, system_entry_date, document_status, print_status,
		gross_total, net_total, tax_payable, customer_id, source_id,
		software_certificate_number, source_system, source_sale_id, scope_type, scope_id,
		fiscal_purpose, external_bill_id, display_meta_json, credited_gross_total, received_gross_total, created_at,
		fiscal_terminal_id, fiscal_terminal_label, replaces_invoice_id, supply_date
	) VALUES (?, ?, 'RG', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'SIGNED', 'PENDING',
		?, ?, ?, NULL, ?, ?, ?, ?, ?, ?, ?, NULL, ?, '0.00', '0.00', ?, ?, ?, ?, ?)`,
		docID, p.StoreID, seriesID, seriesCode, seq, invoiceNo,
		atcud, hashB64, hashControl, keyVersion, lastHash, qr,
		invoiceDate, systemEntry,
		grossStr, netStr, taxStr, p.OperatorID,
		cert, nullStr(sourceSystem), nullStr(orig.SourceSaleID),
		nullStr(orig.ScopeType), nullStr(orig.ScopeID),
		"receipt", nullStr(orig.DisplayMetaJSON), nowRFC, termID, termLabel, nullStr(p.replaces.ID), nullStr(p.replaces.Date))
	if err != nil {
		return nil, fmt.Errorf("store: insert RG invoice: %w", err)
	}

	if _, err := insertInvoiceLine(tx, docID, taxRegion, line); err != nil {
		return nil, err
	}

	_, err = tx.Exec(`INSERT INTO invoice_receipt_references (
		id, receipt_invoice_id, original_invoice_id, original_invoice_no, amount
	) VALUES (?, ?, ?, ?, ?)`,
		uuid.NewString(), docID, p.OriginalInvoiceID, orig.InvoiceNo, grossStr)
	if err != nil {
		return nil, fmt.Errorf("store: insert receipt reference: %w", err)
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

	receivedDec, _ := compliance.ParseDecimal(rem.ReceivedGrossTotal)
	newReceived := compliance.Money2(receivedDec.Add(rgGross))
	_, err = tx.Exec(`UPDATE invoices SET received_gross_total = ? WHERE id = ?`,
		newReceived, p.OriginalInvoiceID)
	if err != nil {
		return nil, fmt.Errorf("store: update original received: %w", err)
	}

	payloadJSON, err := json.Marshal(printPayload)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(`INSERT INTO local_print_jobs (
		id, invoice_id, document_type, print_purpose, job_status, logical_role,
		payload_json, payload_hash, attempts, last_error, created_at, updated_at, printed_at, created_by, station_id
	) VALUES (?, ?, 'RG', 'ORIGINAL', 'PENDING', 'fiscal_receipt_printer', ?, ?, 0, NULL, ?, ?, NULL, ?, ?)`,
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

	return &IssueRecord{
		DocumentID:     docID,
		InvoiceNo:      invoiceNo,
		ATCUD:          atcud,
		DocumentType:   domain.DocumentRG,
		DocumentStatus: domain.DocumentSigned,
		PrintJobID:     printJobID,
		PrintStatus:    domain.PrintPending,
		IssuedAt:       p.NowUTC,
		Hash:           hashB64,
		QRContent:      qr,
		IdempotentHit:  false,
	}, nil
}

func validateReceiptOriginal(orig *origInvoiceRow) error {
	if orig.DocType != string(domain.DocumentFT) {
		return ErrReceiptNotAllowed
	}
	switch orig.DocStatus {
	case string(domain.DocumentSigned),
		string(domain.DocumentCreditedPartial),
		string(domain.DocumentDebitedPartial),
		string(domain.DocumentDebitedFull):
		return nil
	default:
		// CREDITED_FULL may still have receivable if somehow settled inconsistently;
		// still allow only when remaining > 0 (checked by caller). Reject obvious cancelled-like.
		if orig.DocStatus == string(domain.DocumentCreditedFull) {
			return nil
		}
		return ErrReceiptNotAllowed
	}
}

func receiptPayloadHash(p IssueRGParams, payMethod, reason string) string {
	body := struct {
		OriginalInvoiceID string `json:"original_invoice_id"`
		Amount            string `json:"amount,omitempty"`
		ReceiveFull       bool   `json:"receive_full"`
		PaymentMethod     string `json:"payment_method"`
		Reason            string `json:"reason"`
	}{
		OriginalInvoiceID: p.OriginalInvoiceID,
		Amount:            strings.TrimSpace(p.Amount),
		ReceiveFull:       p.ReceiveFull,
		PaymentMethod:     payMethod,
		Reason:            reason,
	}
	return hashJSON(body)
}

// receiptBusinessKey: receipts are told apart by request_id only, because receiving the same amount
// by the same method twice is legitimate. The remaining receivable is what stops over-collection.
func receiptBusinessKey(storeID, originalID, requestID string) string {
	return fmt.Sprintf("%s|receipt|%s|%s", storeID, originalID, requestID)
}

// Ensure tx implements receiptQuerier (*sql.Tx has Query/QueryRow).
var _ receiptQuerier = (*sql.Tx)(nil)
