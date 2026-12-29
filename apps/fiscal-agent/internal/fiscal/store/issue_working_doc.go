package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/compliance"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	fiscalprint "farvoo-fiscal-agent/internal/fiscal/print"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/software"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// Documents shown to a customer that are not invoices: pró-forma (PF) and consulta de mesa (CM).
// SAF-T WorkingDocuments. PF rules live in issue_pf.go, CM rules in issue_cm.go.

// IssueWorkingDocParams is input for IssuePF and IssueCM (validated by service).
type IssueWorkingDocParams struct {
	StoreID             string
	RequestID           string
	Snapshot            domain.SaleSnapshot
	OperatorID          string
	StationID           string
	FiscalTerminalID    string
	FiscalTerminalLabel string
	InvoiceLocale       string
	ValidUntil          string           // PF only, optional YYYY-MM-DD
	Recovery            *domain.Recovery // set: the document was first issued elsewhere
	NowUTC              time.Time
}

// workingDoc is what differs between a PF and a CM when it is issued.
type workingDoc struct {
	docType                  domain.DocumentType
	purpose                  string // invoices.fiscal_purpose
	payloadHash, businessKey string
	previousID, previousNo   string // CM only: the CM this one came from
}

// issueWorkingDocInTx numbers, signs, stores and queues for printing one PF or CM.
func (d *DB) issueWorkingDocInTx(tx *sql.Tx, signer Signer, p IssueWorkingDocParams, w workingDoc) (*IssueRecord, error) {
	docType := string(w.docType)
	h, err := d.openDocument(tx, p.StoreID, docType, p.NowUTC, p.Recovery)
	if err != nil {
		return nil, err
	}

	lines, total, err := buildLines(p.Snapshot.Lines)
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

	cust := normalizeCustomer(p.Snapshot.Customer)
	custID, err := d.ensureCustomerIDTx(tx, cust)
	if err != nil {
		return nil, err
	}
	qr, err := compliance.BuildQR(compliance.QRInput{
		IssuerNIF:              h.issuer.nif,
		CustomerTaxID:          cust.TaxID,
		CustomerCountry:        cust.Country,
		DocumentType:           docType,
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
	nowRFC := p.NowUTC.Format(time.RFC3339)

	tableName := ""
	if p.Snapshot.DisplayMeta != nil {
		tableName = p.Snapshot.DisplayMeta["table_display_name"]
	}
	printPayload, payloadHashPrint, err := fiscalprint.BuildPayload(fiscalprint.BuildInput{
		DocumentID:                docID,
		DocumentType:              docType,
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
		Lines:                     toPrintLines(lines),
		Buckets:                   total.Buckets,
		NetTotal:                  netStr,
		TaxPayable:                taxStr,
		GrossTotal:                grossStr,
		Payments:                  nil,
		ATCUD:                     h.atcud,
		QRContent:                 qr,
		Hash:                      hashB64,
		HashControl:               hashControl,
		InvoiceLocale:             p.InvoiceLocale,
		OriginalInvoiceNo:         w.previousNo,
	})
	if err != nil {
		return nil, err
	}

	termID, termLabel, err := requireFiscalTerminalFreeze(p.FiscalTerminalID, p.FiscalTerminalLabel)
	if err != nil {
		return nil, err
	}
	sourceSystem := p.Snapshot.SourceSystem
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
		fiscal_terminal_id, fiscal_terminal_label, status_reason, status_changed_at, valid_until, previous_consulta_id
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'N', 'PENDING',
		?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, '0.00', '0.00', ?, ?, ?, NULL, ?, ?, ?)`,
		docID, p.StoreID, docType, h.series.ID, h.series.Code, h.seq, h.invoiceNo,
		h.atcud, hashB64, hashControl, keyVersion, h.series.lastHash, qr,
		h.invoiceDate, h.systemEntry,
		grossStr, netStr, taxStr, custID, p.OperatorID,
		software.CertificateNumber, nullStr(sourceSystem), nullStr(p.Snapshot.SourceSaleID),
		nullStr(p.Snapshot.ScopeType), nullStr(p.Snapshot.ScopeID),
		w.purpose, displayMetaJSON(p.Snapshot.DisplayMeta), nowRFC, termID, termLabel,
		h.systemEntry, nullStr(p.ValidUntil), nullStr(w.previousID))
	if err != nil {
		return nil, fmt.Errorf("store: insert %s: %w", docType, err)
	}
	if err := h.commit(tx, docID, hashB64, nowRFC); err != nil {
		return nil, err
	}

	if err := insertSaleLines(tx, docID, h.issuer.taxRegion, lines); err != nil {
		return nil, err
	}

	_, err = tx.Exec(`INSERT INTO invoice_customer_snapshots (
		invoice_id, customer_tax_id, company_name, address_detail, city, postal_code, country, account_id, self_billing_indicator
	) VALUES (?, ?, ?, ?, ?, ?, ?, 'Desconhecido', 0)`,
		docID, cust.TaxID, cust.CompanyName, cust.AddressDetail, cust.City, cust.PostalCode, cust.Country)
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
		printJobID, docID, docType, string(payloadJSON), payloadHashPrint, nowRFC, nowRFC, p.OperatorID, nullStr(p.StationID))
	if err != nil {
		return nil, fmt.Errorf("store: insert print job: %w", err)
	}

	if err := recordRequest(tx, p.StoreID, p.RequestID, w.payloadHash, w.businessKey, docID, nowRFC); err != nil {
		return nil, err
	}

	return &IssueRecord{
		DocumentID:     docID,
		InvoiceNo:      h.invoiceNo,
		ATCUD:          h.atcud,
		DocumentType:   w.docType,
		DocumentStatus: domain.WorkStatusNormal,
		PrintJobID:     printJobID,
		PrintStatus:    domain.PrintPending,
		IssuedAt:       p.NowUTC,
		Hash:           hashB64,
		QRContent:      qr,
		IdempotentHit:  false,
	}, nil
}

// recordRequest remembers which document answered a request (see lookupIdempotency).
func recordRequest(tx *sql.Tx, storeID, requestID, payloadHash, businessKey, documentID, nowRFC string) error {
	if _, err := tx.Exec(`INSERT INTO idempotency_keys (
		id, store_id, request_id, request_payload_hash, business_key, invoice_id, created_at
	) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		uuid.NewString(), storeID, requestID, payloadHash, businessKey, documentID, nowRFC); err != nil {
		return fmt.Errorf("store: idempotency: %w", err)
	}
	return nil
}

// AnnulWorkingDocParams is input for AnnulPF and AnnulCM.
type AnnulWorkingDocParams struct {
	StoreID    string
	RequestID  string
	DocumentID string
	OperatorID string
	Reason     string
	NowUTC     time.Time
}

// annulWorkingDoc takes a PF or CM that no valid sale names out of use (N→A).
func (d *DB) annulWorkingDoc(docType domain.DocumentType, notAllowed error, p AnnulWorkingDocParams) (*IssueRecord, error) {
	if p.NowUTC.IsZero() {
		p.NowUTC = time.Now().UTC()
	}
	reason := strings.TrimSpace(p.Reason)
	if reason == "" {
		return nil, fmt.Errorf("store: annul reason required")
	}
	if len([]rune(reason)) > 50 {
		reason = string([]rune(reason)[:50])
	}
	payloadHash := hashJSON(struct {
		DocumentID string `json:"document_id"`
		Reason     string `json:"reason"`
	}{DocumentID: p.DocumentID, Reason: reason})
	sum := sha256.Sum256([]byte(p.StoreID + "|ANNUL-" + string(docType) + "|" + p.DocumentID))
	businessKey := strings.ToLower(string(docType)) + "-annul:" + hex.EncodeToString(sum[:16])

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

	if rec, hit, err := d.lookupIdempotency(tx, p.StoreID, p.RequestID, businessKey, payloadHash); err != nil {
		return nil, err
	} else if hit {
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return rec, nil
	}
	if err := assertIntegrity(tx); err != nil {
		return nil, err
	}

	var gotType, docStatus, invoiceNo, atcud, hash, qr, createdAt string
	err = tx.QueryRow(`SELECT document_type, document_status, invoice_no, atcud, hash, qr_content, created_at
		FROM invoices WHERE id = ? AND store_id = ?`, p.DocumentID, p.StoreID).
		Scan(&gotType, &docStatus, &invoiceNo, &atcud, &hash, &qr, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if gotType != string(docType) || docStatus != string(domain.WorkStatusNormal) {
		return nil, notAllowed
	}

	var tz string
	_ = tx.QueryRow(`SELECT timezone FROM taxpayer_settings WHERE store_id = ?`, p.StoreID).Scan(&tz)
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.FixedZone("Europe/Lisbon", 0)
	}
	statusAt := p.NowUTC.In(loc).Format("2006-01-02T15:04:05")
	nowRFC := p.NowUTC.Format(time.RFC3339)

	_, err = tx.Exec(`UPDATE invoices SET document_status = 'A', status_reason = ?, status_changed_at = ?, status_source_id = ?
		WHERE id = ? AND document_status = 'N'`, reason, statusAt, p.OperatorID, p.DocumentID)
	if err != nil {
		return nil, err
	}

	if err := dropWaitingCopies(tx, p.DocumentID, nowRFC); err != nil {
		return nil, err
	}
	if err := recordRequest(tx, p.StoreID, p.RequestID, payloadHash, businessKey, p.DocumentID, nowRFC); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	issuedAt := p.NowUTC
	if t, err := time.Parse(time.RFC3339, createdAt); err == nil {
		issuedAt = t
	}

	return &IssueRecord{
		DocumentID:     p.DocumentID,
		InvoiceNo:      invoiceNo,
		ATCUD:          atcud,
		DocumentType:   docType,
		DocumentStatus: domain.WorkStatusAnnulled,
		IssuedAt:       issuedAt,
		Hash:           hash,
		QRContent:      qr,
		IdempotentHit:  false,
	}, nil
}

// saleSource is where a sale keeps the documents it invoices.
type saleSource struct{ table, column string }

var saleSources = map[domain.DocumentType]saleSource{
	domain.DocumentPF: {"invoice_proforma_references", "proforma_invoice_id"},
	domain.DocumentCM: {"invoice_consulta_references", "consulta_invoice_id"},
	domain.DocumentGR: {"invoice_delivery_references", "delivery_invoice_id"},
}

// SourceDocument is a PF, CM or GR a sale was made from, or the credited invoice it corrects. A recovered
// one goes by its original's number.
type SourceDocument struct {
	ID         string
	Type       domain.DocumentType
	InvoiceNo  string
	Date       string
	BuyerTaxID string
}

// sourceDocumentsForSale is the ONLY reader of the documents a sale was made from, oldest first: SAF-T,
// the printed copy and the detail page name them from here.
func sourceDocumentsForSale(q creditLineQuerier, saleID string) ([]SourceDocument, error) {
	links := []string{`SELECT credited_invoice_id FROM invoice_correction_references WHERE sale_invoice_id = ?1`}
	for _, src := range saleSources {
		links = append(links, `SELECT `+src.column+` FROM `+src.table+` WHERE sale_invoice_id = ?1`)
	}
	rows, err := q.Query(`SELECT s.id, s.document_type, `+quotedNo("s")+`, s.invoice_date, cs.customer_tax_id FROM invoices s
		JOIN invoice_customer_snapshots cs ON cs.invoice_id = s.id
		WHERE s.id IN (`+strings.Join(links, " UNION ")+`) ORDER BY s.system_entry_date, s.document_type, s.sequence_number`, saleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SourceDocument
	for rows.Next() {
		var src SourceDocument
		if err := rows.Scan(&src.ID, &src.Type, &src.InvoiceNo, &src.Date, &src.BuyerTaxID); err != nil {
			return nil, err
		}
		out = append(out, src)
	}
	return out, rows.Err()
}

// SourceDocumentsForSale is sourceDocumentsForSale outside a transaction.
func (d *DB) SourceDocumentsForSale(saleID string) ([]SourceDocument, error) {
	return sourceDocumentsForSale(d.SQL, saleID)
}

// printedSources are the numbers the paper names as sources: a corrected invoice has its own line. The table bills of a restaurant are left out: a meal
// can have many, and SAF-T names them.
func printedSources(sources []SourceDocument) []string {
	var nos []string
	for _, src := range sources {
		if src.Type != domain.DocumentCM && !domain.IsSaleDocumentType(src.Type) {
			nos = append(nos, src.InvoiceNo)
		}
	}
	return nos
}

// InvoicedShare is how much of a PF, CM or GR its valid sales already invoice. Credit notes give their part
// back: what was credited may be invoiced again.
type InvoicedShare struct{ Total, Invoiced decimal.Decimal }

func (s InvoicedShare) Remaining() decimal.Decimal {
	return decimal.Max(s.Total.Sub(s.Invoiced), decimal.Zero)
}

// Full means nothing is left to invoice.
func (s InvoicedShare) Full() bool {
	return s.Invoiced.IsPositive() && s.Remaining().IsZero()
}

type invoicedShareQuerier interface {
	creditLineQuerier
	QueryRow(query string, args ...any) *sql.Row
}

// loadInvoicedShare is the ONLY calculation of what a PF, CM or GR was already invoiced.
func loadInvoicedShare(q invoicedShareQuerier, docType domain.DocumentType, documentID string) (InvoicedShare, error) {
	var share InvoicedShare
	if err := q.QueryRow(`SELECT gross_total FROM invoices WHERE id = ?`, documentID).Scan(&share.Total); err != nil {
		return share, err
	}
	src := saleSources[docType]
	rows, err := q.Query(`SELECT s.gross_total, COALESCE(s.credited_gross_total, '0.00') FROM `+src.table+` r
		JOIN invoices s ON s.id = r.sale_invoice_id WHERE r.`+src.column+` = ? AND s.document_status <> 'A'`, documentID)
	if err != nil {
		return share, err
	}
	defer rows.Close()
	for rows.Next() {
		var gross, credited decimal.Decimal
		if err := rows.Scan(&gross, &credited); err != nil {
			return share, err
		}
		share.Invoiced = share.Invoiced.Add(gross.Sub(credited))
	}
	return share, rows.Err()
}

// refuseOverInvoicing stops a sale that asks for more than its PF or CM still has. Call it before the
// link is written.
func refuseOverInvoicing(tx *sql.Tx, docType domain.DocumentType, documentID, saleID string) error {
	share, err := loadInvoicedShare(tx, docType, documentID)
	if err != nil {
		return err
	}
	if share.Full() {
		return refusal.New(refusal.SourceFullyInvoiced, "store: %s is fully invoiced", docType)
	}
	var sale decimal.Decimal
	if err := tx.QueryRow(`SELECT gross_total FROM invoices WHERE id = ?`, saleID).Scan(&sale); err != nil {
		return err
	}
	if sale.GreaterThan(share.Remaining()) {
		return refusal.New(refusal.SourceOverRemaining, "store: %s has %s left, sale is %s", docType, share.Remaining().StringFixed(2), sale.StringFixed(2))
	}
	return nil
}

// WorkingDocExtra holds the detail fields only a PF or CM has.
type WorkingDocExtra struct {
	ValidUntil         string // PF
	PreviousConsultaNo string // CM
	StatusReason       string
	StatusChangedAt    string
	LinkedSaleNumbers  []string
	Share              InvoicedShare
}

// LoadWorkingDocExtra is the ONLY reader for PF and CM detail extras.
func (d *DB) LoadWorkingDocExtra(docType domain.DocumentType, documentID string) (*WorkingDocExtra, error) {
	var x WorkingDocExtra
	if err := d.SQL.QueryRow(`SELECT COALESCE(i.valid_until,''), COALESCE(prev.invoice_no,''), COALESCE(i.status_reason,''), COALESCE(i.status_changed_at,'')
		FROM invoices i LEFT JOIN invoices prev ON prev.id = i.previous_consulta_id
		WHERE i.id = ? AND i.document_type = ?`, documentID, string(docType)).
		Scan(&x.ValidUntil, &x.PreviousConsultaNo, &x.StatusReason, &x.StatusChangedAt); err != nil {
		return nil, err
	}
	var err error
	if x.Share, err = loadInvoicedShare(d.SQL, docType, documentID); err != nil {
		return nil, err
	}
	src := saleSources[docType]
	rows, err := d.SQL.Query(`SELECT s.invoice_no FROM `+src.table+` r JOIN invoices s ON s.id = r.sale_invoice_id
		WHERE r.`+src.column+` = ? AND s.document_status <> 'A' ORDER BY s.created_at`, documentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var no string
		if err := rows.Scan(&no); err != nil {
			return nil, err
		}
		x.LinkedSaleNumbers = append(x.LinkedSaleNumbers, no)
	}
	return &x, rows.Err()
}

// LoadInvoiceLinesAsCreditRemaining loads lines for PF (and similar) detail display.
func (d *DB) LoadInvoiceLinesAsCreditRemaining(invoiceID string) ([]CreditLineRemaining, error) {
	rows, err := d.SQL.Query(`SELECT id, line_number, product_description, line_gross
		FROM invoice_lines WHERE invoice_id = ? ORDER BY line_number`, invoiceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CreditLineRemaining
	for rows.Next() {
		var ln CreditLineRemaining
		if err := rows.Scan(&ln.LineID, &ln.LineNumber, &ln.Description, &ln.LineGross); err != nil {
			return nil, err
		}
		ln.RemainingLineGross = ln.LineGross
		out = append(out, ln)
	}
	return out, rows.Err()
}
