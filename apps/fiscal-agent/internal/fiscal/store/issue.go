package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/compliance"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	fiscalprint "farvoo-fiscal-agent/internal/fiscal/print"
	"farvoo-fiscal-agent/internal/fiscal/software"

	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// ErrConflict indicates idempotency payload mismatch.
var ErrConflict = errors.New("store: idempotency conflict")

// ErrNotFound is returned when a lookup misses.
var ErrNotFound = errors.New("store: not found")

// Signer signs the Hash payload (injected; PEMSigner in P0).
type Signer interface {
	Sign(payload string) (hashBase64 string, hashControl int, keyVersion int, err error)
}

// IssueParams is input already validated by service.
type IssueParams struct {
	StoreID             string
	RequestID           string
	DocType             domain.DocumentType
	Snapshot            domain.SaleSnapshot
	OperatorID          string
	StationID           string           // Agent station_printers key for ORIGINAL print job
	FiscalTerminalID    string           // issuing PC (fiscal_terminals.id or domain.LoopbackFiscalTerminalID)
	FiscalTerminalLabel string           // frozen display name at issue time
	InvoiceLocale       string           // en | pt — frozen into print payload (scheme A)
	ProformaID          string           // optional; sale → one PF soft link
	DeliveryNoteIDs     []string         // optional; FT → 1..N GR soft links
	ConfirmReinvoice    bool             // a linked GR may already be invoiced
	ConfirmInvoiceAgain bool             // the credited invoice may already be issued again
	SupplyDate          string           // optional; see saleSupplyDate
	CorrectsInvoiceID   string           // optional; the invoice credited in full that this sale corrects
	ConsultaIDs         []string         // optional; sale → CMs picked by hand
	TableSessionIDs     []string         // optional; restaurant meals paid for: the sale names all their CMs
	Recovery            *domain.Recovery // set: the document was first issued elsewhere
	NowUTC              time.Time        // injectable for tests

	correction *saleCorrection // set only by CorrectSale
}

// IssueRecord is the committed fiscal document + ORIGINAL print job.
type IssueRecord struct {
	DocumentID     string
	InvoiceNo      string
	ATCUD          string
	DocumentType   domain.DocumentType
	DocumentStatus domain.DocumentStatus
	PrintJobID     string
	PrintStatus    domain.PrintStatus
	IssuedAt       time.Time
	Hash           string
	QRContent      string
	IdempotentHit  bool
}

// IssueFT is the ONLY SQLite write path for signed sale documents (FT / FS / FR).
// NC and ND use IssueNC / IssueND.
func (d *DB) IssueFT(ctx context.Context, signer Signer, p IssueParams) (*IssueRecord, error) {
	_ = ctx
	switch p.DocType {
	case domain.DocumentFT, domain.DocumentFS, domain.DocumentFR:
	default:
		return nil, fmt.Errorf("store: unsupported sale document type %s (use IssueNC/IssueND)", p.DocType)
	}
	if p.NowUTC.IsZero() {
		p.NowUTC = time.Now().UTC()
	}
	payloadHash := salePayloadHash(p)
	businessKey := businessIdempotencyKey(p.StoreID, p.Snapshot)

	tx, err := d.SQL.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// BEGIN IMMEDIATE equivalent: first write locks
	if _, err := tx.Exec(`UPDATE schema_migrations SET version = version WHERE 0`); err != nil {
		// ignore — ensure write lock via series update below
		_ = err
	}

	if rec, hit, err := d.lookupIdempotency(tx, p.StoreID, p.RequestID, businessKey, payloadHash); err != nil {
		return nil, err
	} else if hit {
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return rec, nil
	}

	rec, err := d.issueSaleInTx(tx, signer, p, payloadHash, businessKey)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return rec, nil
}

// issueSaleInTx numbers, signs and stores one sale document inside the caller's transaction
// (IssueFT; CorrectSale, which also annuls the document it replaces).
func (d *DB) issueSaleInTx(tx *sql.Tx, signer Signer, p IssueParams, payloadHash, businessKey string) (*IssueRecord, error) {
	h, err := d.openDocument(tx, p.StoreID, string(p.DocType), p.NowUTC, p.Recovery)
	if err != nil {
		return nil, err
	}

	var lines []preparedLine
	var total compliance.DocumentMoney
	replaces := replacedDocument{}
	if p.correction != nil {
		lines, total, replaces = p.correction.lines, p.correction.total, p.correction.replaces
	} else if lines, total, err = buildLines(p.Snapshot.Lines); err != nil {
		return nil, err
	}
	if err := assertReverseChargeBuyer(p.Snapshot.Customer, lines); err != nil {
		return nil, err
	}
	credited, err := creditedSale(tx, p)
	if err != nil {
		return nil, err
	}
	supplyDate, err := saleSupplyDate(tx, p, credited, h.invoiceDate)
	if err != nil {
		return nil, err
	}
	grossStr := compliance.Money2(total.Gross)
	netStr := compliance.Money2(total.Net)
	taxStr := compliance.Money2(total.Tax)

	payments := p.Snapshot.Payments
	if len(payments) == 0 {
		payments = []domain.PaymentInput{{Method: "CASH", Amount: grossStr}}
	} else {
		var paySum decimal.Decimal
		for _, pay := range payments {
			amt, err := compliance.ParseDecimal(pay.Amount)
			if err != nil {
				return nil, fmt.Errorf("store: invalid payment amount %q: %w", pay.Amount, err)
			}
			paySum = paySum.Add(amt)
		}
		if !paySum.Round(2).Equal(total.Gross) {
			return nil, fmt.Errorf("store: payment total %s does not match gross_total %s", compliance.Money2(paySum), grossStr)
		}
	}

	for _, pay := range payments {
		if !domain.IsSettlingPaymentMethod(pay.Method) && !domain.CanBeOnAccount(p.DocType) {
			return nil, refusal.New(refusal.PaymentMethodInvalid, "store: %s is paid at once, it cannot be on account", p.DocType)
		}
	}

	hashB64, hashControl, keyVersion, err := signer.Sign(h.signPayload(grossStr))
	if err != nil {
		return nil, fmt.Errorf("store: sign: %w", err)
	}

	cust := normalizeCustomer(p.Snapshot.Customer)
	custID, err := d.ensureCustomerIDTx(tx, cust)
	if err != nil {
		return nil, err
	}
	if err := completeCustomerTx(tx, custID, cust); err != nil {
		return nil, err
	}
	qr, err := compliance.BuildQR(compliance.QRInput{
		IssuerNIF:              h.issuer.nif,
		CustomerTaxID:          cust.TaxID,
		CustomerCountry:        cust.Country,
		DocumentType:           string(p.DocType),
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

	docID := uuid.NewString()
	printJobID := uuid.NewString()
	idemID := uuid.NewString()
	nowRFC := p.NowUTC.Format(time.RFC3339)

	opID := p.OperatorID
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
		fiscal_terminal_id, fiscal_terminal_label, replaces_invoice_id, supply_date
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'SIGNED', 'PENDING',
		?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '0.00', ?, ?, ?, ?, ?)`,
		docID, p.StoreID, string(p.DocType), h.series.ID, h.series.Code, h.seq, h.invoiceNo,
		h.atcud, hashB64, hashControl, keyVersion, h.series.lastHash, qr,
		h.invoiceDate, h.systemEntry,
		grossStr, netStr, taxStr, custID, opID,
		software.CertificateNumber, nullStr(p.Snapshot.SourceSystem), nullStr(p.Snapshot.SourceSaleID),
		nullStr(p.Snapshot.ScopeType), nullStr(p.Snapshot.ScopeID),
		nullStr(p.Snapshot.FiscalPurpose), nullStr(p.Snapshot.ExternalBillID),
		displayMetaJSON(p.Snapshot.DisplayMeta), nowRFC, termID, termLabel, nullStr(replaces.ID), nullStr(supplyDate))
	if err != nil {
		return nil, fmt.Errorf("store: insert invoice: %w", err)
	}
	if err := h.commit(tx, docID, hashB64, nowRFC); err != nil {
		return nil, err
	}

	if p.correction != nil {
		for _, ln := range lines { // copied with the EAN the replaced document had
			if _, err := insertInvoiceLine(tx, docID, h.issuer.taxRegion, ln); err != nil {
				return nil, err
			}
		}
	} else if err := insertSaleLines(tx, docID, h.issuer.taxRegion, lines); err != nil {
		return nil, err
	}

	_, err = tx.Exec(`INSERT INTO invoice_customer_snapshots (
		invoice_id, customer_tax_id, company_name, address_detail, city, postal_code, country, account_id, self_billing_indicator
	) VALUES (?, ?, ?, ?, ?, ?, ?, 'Desconhecido', 0)`,
		docID, cust.TaxID, cust.CompanyName, cust.AddressDetail, cust.City, cust.PostalCode, cust.Country)
	if err != nil {
		return nil, err
	}

	for _, pay := range payments {
		if err = insertInvoicePayment(tx, docID, nowRFC, opID, pay); err != nil {
			return nil, err
		}
	}

	if err = linkProformaInTx(tx, p, docID, h.systemEntry); err != nil {
		return nil, err
	}
	if err = linkConsultasInTx(tx, p, docID, h.systemEntry); err != nil {
		return nil, err
	}
	if p.DocType == domain.DocumentFT {
		if err = linkDeliveryNotesInTx(tx, p, docID, h.systemEntry); err != nil {
			return nil, err
		}
	} else if len(p.DeliveryNoteIDs) > 0 {
		return nil, refusal.New(refusal.DeliveryLinkNeedsFT, "store: delivery_note_ids only allowed on FT")
	}

	if err = linkCreditedSaleInTx(tx, credited, docID, nowRFC); err != nil {
		return nil, err
	}

	sources, err := sourceDocumentsForSale(tx, docID)
	if err != nil {
		return nil, err
	}
	tableName := ""
	if p.Snapshot.DisplayMeta != nil {
		tableName = p.Snapshot.DisplayMeta["table_display_name"]
	}
	printPayload, payloadHashPrint, err := fiscalprint.BuildPayload(fiscalprint.BuildInput{
		DocumentID:                docID,
		DocumentType:              string(p.DocType),
		PrintPurpose:              string(domain.PrintOriginal),
		InvoiceNo:                 h.invoiceNo,
		IssuedAt:                  h.printedAt(),
		RecoveredFrom:             h.recoveredFrom(),
		TableDisplayName:          tableName,
		SourceSystem:              p.Snapshot.SourceSystem,
		LegalName:                 h.issuer.legalName,
		BusinessName:              h.issuer.businessName,
		TaxRegistrationNumber:     h.issuer.nif,
		Address:                   h.issuer.address(),
		SoftwareCertificateNumber: software.CertificateNumber,
		CustomerTaxID:             cust.TaxID,
		CustomerName:              cust.CompanyName,
		CustomerCountry:           cust.Country,
		CustomerAddress:           cust.Address().String(),
		Lines:                     toPrintLines(lines),
		Buckets:                   total.Buckets,
		NetTotal:                  netStr,
		TaxPayable:                taxStr,
		GrossTotal:                grossStr,
		Payments:                  p.Snapshot.Payments,
		ATCUD:                     h.atcud,
		QRContent:                 qr,
		Hash:                      hashB64,
		HashControl:               hashControl,
		InvoiceLocale:             p.InvoiceLocale,
		ReplacedInvoiceNo:         replaces.InvoiceNo,
		CorrectedInvoiceNo:        credited.InvoiceNo,
		SupplyDate:                supplyDate,
		SourceDocumentNos:         printedSources(sources),
	})
	if err != nil {
		return nil, err
	}

	payloadJSON, err := json.Marshal(printPayload)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(`INSERT INTO local_print_jobs (
		id, invoice_id, document_type, print_purpose, job_status, logical_role,
		payload_json, payload_hash, attempts, last_error, created_at, updated_at, printed_at, created_by, station_id
	) VALUES (?, ?, ?, 'ORIGINAL', 'PENDING', 'fiscal_receipt_printer', ?, ?, 0, NULL, ?, ?, NULL, ?, ?)`,
		printJobID, docID, string(p.DocType), string(payloadJSON), payloadHashPrint, nowRFC, nowRFC, opID, nullStr(p.StationID))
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
		InvoiceNo:      h.invoiceNo,
		ATCUD:          h.atcud,
		DocumentType:   p.DocType,
		DocumentStatus: domain.DocumentSigned,
		PrintJobID:     printJobID,
		PrintStatus:    domain.PrintPending,
		IssuedAt:       p.NowUTC,
		Hash:           hashB64,
		QRContent:      qr,
		IdempotentHit:  false,
	}, nil
}

func normalizeCustomer(c domain.CustomerInput) domain.CustomerInput {
	if c.TaxID == "" {
		c.TaxID = "999999990"
	}
	c.CompanyName = domain.BuyerName(c.TaxID, c.CompanyName)
	if c.Country == "" {
		c.Country = "PT"
	}
	if c.AddressDetail == "" {
		c.AddressDetail = domain.Unknown
	}
	if c.City == "" {
		c.City = domain.Unknown
	}
	if c.PostalCode == "" {
		c.PostalCode = domain.Unknown
	}
	return c
}

// salePayloadHash covers everything the caller asked for, so a request_id reused for another
// document type or other links is a conflict, not a retry.
func salePayloadHash(p IssueParams) string {
	return recoveryHash(hashJSON(struct {
		DocumentType    domain.DocumentType `json:"document_type"`
		Snapshot        domain.SaleSnapshot `json:"snapshot"`
		ProformaID      string              `json:"proforma_id,omitempty"`
		DeliveryNoteIDs []string            `json:"delivery_note_ids,omitempty"`
		ConsultaIDs     []string            `json:"consulta_ids,omitempty"`
		TableSessionIDs []string            `json:"table_session_ids,omitempty"`
		SupplyDate      string              `json:"supply_date,omitempty"`
		CorrectsID      string              `json:"corrects_invoice_id,omitempty"`
	}{p.DocType, p.Snapshot, p.ProformaID, p.DeliveryNoteIDs, p.ConsultaIDs, p.TableSessionIDs, p.SupplyDate, p.CorrectsInvoiceID}), p.Recovery)
}

func businessIdempotencyKey(storeID string, s domain.SaleSnapshot) string {
	return fmt.Sprintf("%s|%s|%s|%s|%s|%s", storeID, s.SourceSystem, s.SourceSaleID, s.ScopeType, s.ScopeID, s.FiscalPurpose)
}

func hashJSON(v any) string {
	b, _ := json.Marshal(v)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func displayMetaJSON(m map[string]string) any {
	if len(m) == 0 {
		return nil
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func (d *DB) lookupIdempotency(tx *sql.Tx, storeID, requestID, businessKey, payloadHash string) (*IssueRecord, bool, error) {
	var invID, reqHash, biz string
	err := tx.QueryRow(`SELECT invoice_id, request_payload_hash, business_key FROM idempotency_keys
		WHERE store_id = ? AND request_id = ?`, storeID, requestID).Scan(&invID, &reqHash, &biz)
	if err == nil {
		if reqHash != payloadHash {
			return nil, false, ErrConflict
		}
		rec, err := loadIssueRecord(tx, invID)
		if err != nil {
			return nil, false, err
		}
		rec.IdempotentHit = true
		return rec, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}

	err = tx.QueryRow(`SELECT invoice_id FROM idempotency_keys WHERE store_id = ? AND business_key = ?`,
		storeID, businessKey).Scan(&invID)
	if err == nil {
		rec, err := loadIssueRecord(tx, invID)
		if err != nil {
			return nil, false, err
		}
		rec.IdempotentHit = true
		return rec, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}
	return nil, false, nil
}

// issuedRequest runs lookupIdempotency on its own, for callers that must know before they talk to AT.
func (d *DB) issuedRequest(storeID, requestID, businessKey, payloadHash string) (*IssueRecord, bool, error) {
	tx, err := d.SQL.Begin()
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()
	return d.lookupIdempotency(tx, storeID, requestID, businessKey, payloadHash)
}

func loadIssueRecord(tx *sql.Tx, invoiceID string) (*IssueRecord, error) {
	var rec IssueRecord
	var docType, docStatus, printStatus string
	var created string
	err := tx.QueryRow(`SELECT id, invoice_no, atcud, document_type, document_status, print_status, hash, qr_content, created_at
		FROM invoices WHERE id = ?`, invoiceID).
		Scan(&rec.DocumentID, &rec.InvoiceNo, &rec.ATCUD, &docType, &docStatus, &printStatus, &rec.Hash, &rec.QRContent, &created)
	if err != nil {
		return nil, err
	}
	rec.DocumentType = domain.DocumentType(docType)
	rec.DocumentStatus = domain.DocumentStatus(docStatus)
	rec.PrintStatus = domain.PrintStatus(printStatus)
	rec.IssuedAt, _ = time.Parse(time.RFC3339, created)
	err = tx.QueryRow(`SELECT id FROM local_print_jobs WHERE invoice_id = ? AND print_purpose = 'ORIGINAL' ORDER BY created_at LIMIT 1`,
		invoiceID).Scan(&rec.PrintJobID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	return &rec, nil
}
