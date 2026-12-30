package store

import (
	"database/sql"
	"errors"
	"math"
	"strings"

	"farvoo-fiscal-agent/internal/fiscal/compliance"
	"farvoo-fiscal-agent/internal/fiscal/domain"

	"github.com/shopspring/decimal"
)

// InvoiceListItem is a row for GET /local/v1/fiscal-documents.
// List columns (Admin): clerk fields; technical fields in detail drawer only.
type InvoiceListItem struct {
	DocumentID       string `json:"document_id"`
	InvoiceNo        string `json:"invoice_no"`
	ATCUD            string `json:"atcud"`
	DocumentType     string `json:"document_type"`
	DocumentStatus   string `json:"document_status"`
	PrintStatus      string `json:"print_status"`
	GrossTotal       string `json:"gross_total"`
	SystemEntryDate  string `json:"system_entry_date"`
	IssuedAt         string `json:"issued_at"` // see shownDate
	RecoveredFrom    string `json:"recovered_from,omitempty"` // see domain.RecoveredMark
	Hash             string `json:"hash"`
	PreviousHash     string `json:"previous_hash"`
	CustomerTaxID    string `json:"customer_tax_id,omitempty"`
	CustomerName     string `json:"customer_name,omitempty"`
	SourceSaleID     string `json:"source_sale_id,omitempty"`
	TableDisplayName string `json:"table_display_name,omitempty"`
	PaymentMethod    string `json:"payment_method,omitempty"` // see primaryPaymentMethodSubquery
	ATStatus         string `json:"at_status,omitempty"` // GR/GT, see domain.MovementATStatus
	EmailSentCount   int    `json:"email_sent_count,omitempty"`
	LastEmailStatus  string `json:"last_email_status,omitempty"`
	LastEmailTo      string `json:"last_email_to,omitempty"`
	LastEmailAt      string `json:"last_email_at,omitempty"`
}

// InvoiceListQuery filters GET /local/v1/fiscal-documents (invoice_date + search + pagination).
type InvoiceListQuery struct {
	StoreID      string
	Page         int
	PageSize     int
	From         string // invoice_date YYYY-MM-DD inclusive
	To           string // invoice_date YYYY-MM-DD inclusive
	Q            string // invoice_no, customer, source
	DocumentType string // FT / FS / NC / ND (empty = all types)
}

// InvoiceListResult is the ONLY paginated invoice list payload from store.
type InvoiceListResult struct {
	Items         []InvoiceListItem
	Total         int
	Page          int
	PageSize      int
	GrossTotalSum string
}

// InvoiceDetail extends IssueRecord with totals for GET /local/v1/fiscal-documents/{id}.
type InvoiceDetail struct {
	IssueRecord
	GrossTotal          string                `json:"gross_total"`
	NetTotal            string                `json:"net_total"`
	TaxPayable          string                `json:"tax_payable"`
	SourceSaleID        string                `json:"source_sale_id,omitempty"`
	TableDisplayName    string                `json:"table_display_name,omitempty"`
	PaymentMethod       string                `json:"payment_method,omitempty"` // see primaryPaymentMethodSubquery
	SystemEntryDate     string                `json:"system_entry_date"`
	PreviousHash        string                `json:"previous_hash"`
	CustomerTaxID       string                `json:"customer_tax_id"`
	CustomerName        string                `json:"customer_name"`
	CreditedGrossTotal  string                `json:"credited_gross_total,omitempty"`
	RemainingGrossTotal string                `json:"remaining_gross_total,omitempty"`
	Lines               []CreditLineRemaining `json:"lines,omitempty"`
	DebitedGrossTotal        string                `json:"debited_gross_total,omitempty"`
	DebitLines               []CreditLineRemaining `json:"debit_lines,omitempty"`
	OriginalInvoiceID        string                `json:"original_invoice_id,omitempty"`
	OriginalInvoiceNo        string                `json:"original_invoice_no,omitempty"`
	CreditReason             string                `json:"credit_reason,omitempty"` // NC/ND reason
	ReceivedGrossTotal       string                `json:"received_gross_total,omitempty"`
	SettledAtIssueTotal      string                `json:"settled_at_issue_total,omitempty"`
	RemainingReceivableTotal string                `json:"remaining_receivable_total,omitempty"`
	ReceivableDocuments      []ReceivableDocument  `json:"receivable_documents,omitempty"` // sale: what the remaining total is for
	PaidDocuments            []ReceivableDocument  `json:"paid_documents,omitempty"`       // RG: what it settles
	SourceInvoiceNos         []string              `json:"source_invoice_nos,omitempty"` // PF, CM and GR of a sale
	SourceSystem             string                `json:"source_system,omitempty"`
	PreviousConsultaNo       string                `json:"previous_consulta_invoice_no,omitempty"`
	ValidUntil               string                `json:"valid_until,omitempty"`
	StatusReason             string                `json:"status_reason,omitempty"`
	StatusChangedAt          string                `json:"status_changed_at,omitempty"`
	LinkedSaleInvoiceNos     []string              `json:"linked_sale_invoice_nos,omitempty"`
	InvoicedGrossTotal       string                `json:"invoiced_gross_total,omitempty"` // PF / CM: by valid sales
	RemainingToInvoice       string                `json:"remaining_to_invoice,omitempty"`
	ShipFrom                 *domain.Address       `json:"ship_from,omitempty"`
	ShipTo                   *domain.Address       `json:"ship_to,omitempty"`
	MovementStartAt          string                `json:"movement_start_at,omitempty"`
	ATDocCodeID              string                `json:"at_doc_code_id,omitempty"`
	ATStatus                 string                `json:"at_status,omitempty"` // GR/GT, see domain.MovementATStatus
	ATMessage                string                `json:"at_message,omitempty"`
	RecipientIsVATPayer      *bool                 `json:"recipient_is_vat_payer,omitempty"`
	MovementPurpose          string                `json:"movement_purpose,omitempty"`
	Customer                 *domain.CustomerInput `json:"customer,omitempty"`
	BuyerIsBusiness          bool                  `json:"buyer_is_business,omitempty"`
	BuyerDetailsMissing      []string              `json:"buyer_details_missing,omitempty"` // see domain.BuyerDetailsMissing
	ItemLines                []InvoiceItemLine     `json:"item_lines,omitempty"` // PF / CM / GR: source of "issue FT from"
	CanIssueSaleFrom         bool                  `json:"can_issue_sale_from,omitempty"`
	// Sale documents and receipts (see SaleCorrectionState).
	CanAnnul           bool   `json:"can_annul,omitempty"`
	AnnulBlockedByNote bool   `json:"annul_blocked_by_note,omitempty"`
	AnnulBlockedByReceipts []string `json:"annul_blocked_by_receipts,omitempty"` // ND
	ReplacesInvoiceNo  string `json:"replaces_invoice_no,omitempty"`
	ReplacedByNo       string `json:"replaced_by_invoice_no,omitempty"`
	SupplyDate         string `json:"supply_date,omitempty"`
	CorrectsInvoiceNo  string `json:"corrects_invoice_no,omitempty"` // credited in full; this sale takes its place
	SourceDeliveryNotes []LinkedDeliveryNote `json:"source_delivery_notes,omitempty"`
	SAFTExported       bool   `json:"saft_exported,omitempty"`
	InvoiceDate        string `json:"invoice_date"`
	RecoveredFrom      string `json:"recovered_from,omitempty"` // see domain.RecoveredMark
}

// LinkedDeliveryNote is a GR of a sale as the order page keeps its links.
type LinkedDeliveryNote struct {
	DocumentID    string `json:"document_id"`
	InvoiceNo     string `json:"invoice_no"`
	InvoiceDate   string `json:"invoice_date"`
	CustomerTaxID string `json:"customer_tax_id"`
}

var allowedInvoicePageSizes = map[int]bool{10: true, 20: true}

func normalizeInvoiceListQuery(q InvoiceListQuery) (InvoiceListQuery, int, int) {
	storeID := q.StoreID
	if storeID == "" {
		storeID = "store-demo-001"
	}
	page := q.Page
	if page < 1 {
		page = 1
	}
	pageSize := q.PageSize
	if !allowedInvoicePageSizes[pageSize] {
		pageSize = 10
	}
	return InvoiceListQuery{
		StoreID:      storeID,
		Page:         page,
		PageSize:     pageSize,
		From:         strings.TrimSpace(q.From),
		To:           strings.TrimSpace(q.To),
		Q:            strings.TrimSpace(q.Q),
		DocumentType: strings.TrimSpace(q.DocumentType),
	}, page, pageSize
}

func invoiceListWhere(q InvoiceListQuery) (string, []any) {
	query := `
		FROM invoices i
		LEFT JOIN invoice_customer_snapshots cs ON cs.invoice_id = i.id
		WHERE i.store_id = ?`
	args := []any{q.StoreID}
	if q.From != "" {
		query += ` AND i.invoice_date >= ?`
		args = append(args, q.From)
	}
	if q.To != "" {
		query += ` AND i.invoice_date <= ?`
		args = append(args, q.To)
	}
	if q.Q != "" {
		like := "%" + escapeLike(q.Q) + "%"
		query += ` AND (i.invoice_no LIKE ? ESCAPE '\' OR ` + quotedNo("i") + ` LIKE ? ESCAPE '\'
			OR cs.customer_tax_id LIKE ? ESCAPE '\'
			OR cs.company_name LIKE ? ESCAPE '\'
			OR IFNULL(i.display_meta_json,'') LIKE ? ESCAPE '\'
			OR IFNULL(i.source_sale_id,'') LIKE ? ESCAPE '\')`
		args = append(args, like, like, like, like, like, like)
	}
	if q.DocumentType != "" {
		query += ` AND i.document_type = ?`
		args = append(args, q.DocumentType)
	}
	return query, args
}

// ListInvoices returns invoices newest first with server-side pagination.
// ONLY list reader for Admin invoice table (joins customer snapshot once here).
func (d *DB) ListInvoices(q InvoiceListQuery) (*InvoiceListResult, error) {
	q, page, pageSize := normalizeInvoiceListQuery(q)
	where, args := invoiceListWhere(q)

	var total int
	var grossSum decimal.Decimal
	rows, err := d.SQL.Query(`SELECT i.gross_total, i.document_status`+where, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var gStr, status string
		if err := rows.Scan(&gStr, &status); err != nil {
			_ = rows.Close()
			return nil, err
		}
		total++
		if status == string(domain.WorkStatusAnnulled) {
			continue // listed, but it is no money
		}
		g, err := compliance.ParseDecimal(gStr)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		grossSum = grossSum.Add(g)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	totalPages := int(math.Max(1, math.Ceil(float64(total)/float64(pageSize))))
	if page > totalPages {
		page = totalPages
	}
	offset := (page - 1) * pageSize

	selectArgs := append(append([]any{}, args...), pageSize, offset)
	items, err := d.queryInvoiceListItems(invoiceListSelect+where+` ORDER BY i.created_at DESC LIMIT ? OFFSET ?`, selectArgs...)
	if err != nil {
		return nil, err
	}

	return &InvoiceListResult{
		Items:         items,
		Total:         total,
		Page:          page,
		PageSize:      pageSize,
		GrossTotalSum: compliance.Money2(grossSum),
	}, nil
}

// primaryPaymentMethodSubquery is the ONLY SQL rule for Admin payment_method
// (MIXED when the document was paid in several ways). Expects invoices aliased as `i`.
const primaryPaymentMethodSubquery = `(SELECT CASE WHEN COUNT(DISTINCT p.method) > 1 THEN 'MIXED' ELSE MIN(p.method) END
	FROM invoice_payments p WHERE p.invoice_id = i.id)`

// primaryPaymentMethod is the ONLY Go reader for a single invoice's Admin payment_method.
func primaryPaymentMethod(q rowQuerier, invoiceID string) (string, error) {
	var method string
	err := q.QueryRow(`SELECT IFNULL(`+primaryPaymentMethodSubquery+`, '') FROM invoices i WHERE i.id = ?`, invoiceID).Scan(&method)
	if err != nil {
		return "", err
	}
	return method, nil
}

// GetInvoiceDetail loads one invoice by id.
func (d *DB) GetInvoiceDetail(invoiceID string) (*InvoiceDetail, error) {
	rec, err := d.GetIssueRecordByID(invoiceID)
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var gross, net, tax, sourceID, sourceSystem, displayMeta, day, entered, previousHash, buyerNIF, buyerName string
	var from RecoveredFrom
	err = d.SQL.QueryRow(`SELECT gross_total, net_total, tax_payable, IFNULL(source_sale_id,''), IFNULL(source_system,''), IFNULL(display_meta_json,''),
		i.system_entry_date, IFNULL(i.previous_hash,''), IFNULL(cs.customer_tax_id,''), IFNULL(cs.company_name,''),
		i.invoice_date, `+recoveredFromSelect+` FROM invoices i LEFT JOIN invoice_customer_snapshots cs ON cs.invoice_id = i.id WHERE i.id = ?`, invoiceID).
		Scan(&gross, &net, &tax, &sourceID, &sourceSystem, &displayMeta,
			&entered, &previousHash, &buyerNIF, &buyerName, &day, &from.Source, &from.No)
	if err != nil {
		return nil, err
	}
	pay, err := primaryPaymentMethod(d.SQL, invoiceID)
	if err != nil {
		return nil, err
	}
	table := tableNameFromMeta(displayMeta)
	return &InvoiceDetail{
		IssueRecord:      *rec,
		GrossTotal:       gross,
		NetTotal:         net,
		TaxPayable:       tax,
		SourceSaleID:     sourceID,
		SourceSystem:     sourceSystem,
		TableDisplayName: table,
		BuyerIsBusiness:  buyerIsBusiness(displayMeta),
		PaymentMethod:    pay,
		SystemEntryDate:  entered,
		PreviousHash:     previousHash,
		CustomerTaxID:    buyerNIF,
		CustomerName:     buyerName,
		InvoiceDate:      day,
		RecoveredFrom:    from.Mark(string(rec.DocumentType)),
	}, nil
}

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

// invoiceListSelect is the ONLY column list for InvoiceListItem rows (pair with invoiceListWhere's FROM).
const invoiceListSelect = `
		SELECT i.id, i.invoice_no, i.atcud, i.document_type, i.document_status, i.print_status,
			i.gross_total, i.system_entry_date, i.hash, IFNULL(i.previous_hash,''),
			IFNULL(cs.customer_tax_id,''), IFNULL(cs.company_name,''),
			IFNULL(i.source_sale_id,''), IFNULL(i.display_meta_json,''),
			IFNULL(` + primaryPaymentMethodSubquery + `, ''),
			(SELECT COUNT(1) FROM invoice_email_logs el WHERE el.invoice_id = i.id AND el.status = 'sent'),
			IFNULL((SELECT el.status FROM invoice_email_logs el WHERE el.invoice_id = i.id ORDER BY el.created_at DESC, el.rowid DESC LIMIT 1), ''),
			IFNULL((SELECT el.recipient_email FROM invoice_email_logs el WHERE el.invoice_id = i.id ORDER BY el.created_at DESC, el.rowid DESC LIMIT 1), ''),
			IFNULL((SELECT el.created_at FROM invoice_email_logs el WHERE el.invoice_id = i.id ORDER BY el.created_at DESC, el.rowid DESC LIMIT 1), ''),
			i.invoice_date, ` + recoveredFromSelect + `, ` + movementATColumns

// queryInvoiceListItems is the ONLY scanner for invoiceListSelect rows.
func (d *DB) queryInvoiceListItems(query string, args ...any) ([]InvoiceListItem, error) {
	rows, err := d.SQL.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanInvoiceListItems(rows)
}

func scanInvoiceListItems(rows *sql.Rows) ([]InvoiceListItem, error) {
	items := []InvoiceListItem{}
	for rows.Next() {
		var it InvoiceListItem
		var displayMeta, day string
		var from RecoveredFrom
		var move movementATCols
		if err := rows.Scan(append([]any{
			&it.DocumentID, &it.InvoiceNo, &it.ATCUD, &it.DocumentType, &it.DocumentStatus, &it.PrintStatus,
			&it.GrossTotal, &it.SystemEntryDate, &it.Hash, &it.PreviousHash,
			&it.CustomerTaxID, &it.CustomerName,
			&it.SourceSaleID, &displayMeta, &it.PaymentMethod,
			&it.EmailSentCount, &it.LastEmailStatus, &it.LastEmailTo, &it.LastEmailAt,
			&day, &from.Source, &from.No,
		}, move.dest()...)...); err != nil {
			return nil, err
		}
		it.ATStatus = move.status(it.DocumentStatus)
		it.RecoveredFrom = from.Mark(it.DocumentType)
		it.IssuedAt = shownDate(day, it.SystemEntryDate, it.RecoveredFrom != "")
		it.TableDisplayName = tableNameFromMeta(displayMeta)
		items = append(items, it)
	}
	return items, rows.Err()
}

// ListLinkableDeliveryNotes returns the GRs of one buyer (customer_tax_id) that an FT may reference
// (domain.LinkableDeliveryNoteStatuses), newest first, unpaginated. ONLY reader for the Admin
// FT → GR picker; an empty NIF returns none (walk-in GRs are linked only via "issue FT from GR").
func (d *DB) ListLinkableDeliveryNotes(storeID, customerTaxID string) ([]InvoiceListItem, error) {
	if customerTaxID == "" {
		return []InvoiceListItem{}, nil
	}
	where, args := invoiceListWhere(InvoiceListQuery{StoreID: storeID, DocumentType: string(domain.DocumentGR)})
	where += ` AND cs.customer_tax_id = ?`
	args = append(args, customerTaxID)
	marks := make([]string, len(domain.LinkableDeliveryNoteStatuses))
	for i, st := range domain.LinkableDeliveryNoteStatuses {
		marks[i] = "?"
		args = append(args, string(st))
	}
	where += ` AND ` + movementSettled + ` AND i.document_status IN (` + strings.Join(marks, ",") + `)`
	return d.queryInvoiceListItems(invoiceListSelect+where+` ORDER BY i.created_at DESC`, args...)
}
