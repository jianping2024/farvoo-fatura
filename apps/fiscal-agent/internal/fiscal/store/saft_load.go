package store

import "farvoo-fiscal-agent/internal/fiscal/domain"

// SAFTLine is one invoice line for SAF-T export.
type SAFTLine struct {
	LineNumber               int
	ProductCode              string
	ProductEAN               string // empty: none
	ProductDescription       string
	Quantity                 string
	UnitOfMeasure            string
	UnitPriceNet             string
	LineNet                  string
	LineTax                  string
	LineGross                string
	DiscountAmount           string // VAT included
	VATRate                  string
	TaxType                  string
	TaxCountryRegion         string
	TaxCode                  string
	TaxExemptionCode         string
	TaxExemptionReason       string
	ProductType              string
	ReferenceOriginalInvoice string
	ReferenceReason          string
}

// SAFTCustomer is customer snapshot for SAF-T.
type SAFTCustomer struct {
	CustomerTaxID        string
	CompanyName          string
	AddressDetail        string
	City                 string
	PostalCode           string
	Country              string
	AccountID            string
	SelfBillingIndicator int
}

// SAFTOrderReference is a document this one comes from.
type SAFTOrderReference struct {
	OriginatingON string
	OrderDate     string
}

// saftSaleStatusSelect gives status, date, reason and user of an invoice or receipt (alias i, status
// user so). Only an annulment changes the SAF-T status: a credited or debited invoice stays N.
const saftSaleStatusSelect = `CASE WHEN i.document_status = 'A' THEN 'A' ELSE 'N' END,
		CASE WHEN i.document_status = 'A' THEN i.status_changed_at ELSE i.system_entry_date END,
		COALESCE(i.status_reason,''), so.saft_user_code`

// SAFTInvoice is one signed document for SAF-T export. SourceID on every SAF-T document is the
// operator's short saft_user_code (migration 018), not the operators.id UUID.
type SAFTInvoice struct {
	ID                        string
	DocumentType              string
	InvoiceNo                 string
	ATCUD                     string
	InvoiceDate               string
	SystemEntryDate           string
	Hash                      string
	PreviousHash              string
	HashControl               int
	GrossTotal                string
	NetTotal                  string
	TaxPayable                string
	SourceID                  string
	SoftwareCertificateNumber string
	Customer                  SAFTCustomer
	Lines                     []SAFTLine
	Status                    string // N | A
	StatusDate                string
	StatusReason              string
	StatusSourceID            string
	SupplyDate                string               // TaxPointDate
	OrderReferences           []SAFTOrderReference // PF, CM and GR; the annulled or credited document this one replaces
	Recovered                 RecoveredFrom
	Received                  []SAFTReceived // FT, FS, FR and ND; a refund is not on record
}

// LoadSAFTInvoicesForPeriod is the ONLY reader for SAF-T source documents in a month.
func (d *DB) LoadSAFTInvoicesForPeriod(storeID, startDate, endDate string) ([]SAFTInvoice, error) {
	rows, err := d.SQL.Query(`SELECT i.id, i.document_type, i.invoice_no, i.atcud, i.invoice_date, i.system_entry_date,
		i.hash, IFNULL(i.previous_hash,''), i.hash_control, i.gross_total, i.net_total, i.tax_payable,
		o.saft_user_code, i.software_certificate_number,
		`+saftSaleStatusSelect+`, COALESCE(i.supply_date, i.invoice_date),
		COALESCE(`+quotedNo("old")+`,''), COALESCE(old.invoice_date,''),
		cs.customer_tax_id, cs.company_name, cs.address_detail, cs.city, cs.postal_code, cs.country,
		cs.account_id, cs.self_billing_indicator, `+recoveredFromSelect+`
		FROM invoices i
		JOIN invoice_customer_snapshots cs ON cs.invoice_id = i.id
		JOIN operators o ON o.id = i.source_id
		JOIN operators so ON so.id = i.status_source_id
		LEFT JOIN invoices old ON old.id = i.replaces_invoice_id
		WHERE i.store_id = ? AND i.invoice_date >= ? AND i.invoice_date <= ?
		AND i.document_type IN ('FT','NC','ND','FS','FR')
		ORDER BY i.invoice_date, i.created_at`, storeID, startDate, endDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []SAFTInvoice
	var ids []string
	for rows.Next() {
		var inv SAFTInvoice
		var replaced SAFTOrderReference
		if err := rows.Scan(
			&inv.ID, &inv.DocumentType, &inv.InvoiceNo, &inv.ATCUD, &inv.InvoiceDate, &inv.SystemEntryDate,
			&inv.Hash, &inv.PreviousHash, &inv.HashControl, &inv.GrossTotal, &inv.NetTotal, &inv.TaxPayable,
			&inv.SourceID, &inv.SoftwareCertificateNumber,
			&inv.Status, &inv.StatusDate, &inv.StatusReason, &inv.StatusSourceID, &inv.SupplyDate,
			&replaced.OriginatingON, &replaced.OrderDate,
			&inv.Customer.CustomerTaxID, &inv.Customer.CompanyName, &inv.Customer.AddressDetail,
			&inv.Customer.City, &inv.Customer.PostalCode, &inv.Customer.Country,
			&inv.Customer.AccountID, &inv.Customer.SelfBillingIndicator,
			&inv.Recovered.Source, &inv.Recovered.No,
		); err != nil {
			return nil, err
		}
		if replaced.OriginatingON != "" {
			inv.OrderReferences = append(inv.OrderReferences, replaced)
		}
		out = append(out, inv)
		ids = append(ids, inv.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()

	for i, invoiceID := range ids {
		lines, err := d.loadSAFTLines(invoiceID)
		if err != nil {
			return nil, err
		}
		if out[i].DocumentType == "NC" || out[i].DocumentType == "ND" {
			refs, err := d.loadNCReferences(invoiceID)
			if err != nil {
				return nil, err
			}
			for j := range lines {
				if ref, ok := refs[lines[j].LineNumber]; ok {
					lines[j].ReferenceOriginalInvoice = ref.OrigNo
					lines[j].ReferenceReason = ref.Reason
				}
			}
		}
		out[i].Lines = lines
		if out[i].DocumentType != "NC" {
			if out[i].Received, err = d.loadSAFTReceived(invoiceID); err != nil {
				return nil, err
			}
		}
		sources, err := d.SourceDocumentsForSale(invoiceID)
		if err != nil {
			return nil, err
		}
		for _, src := range sources {
			out[i].OrderReferences = append(out[i].OrderReferences, SAFTOrderReference{src.InvoiceNo, src.Date})
		}
	}
	return out, nil
}

func (d *DB) loadSAFTLines(invoiceID string) ([]SAFTLine, error) {
	rows, err := d.SQL.Query(`SELECT il.line_number, il.product_code, COALESCE(il.product_ean,''), il.product_description, il.quantity,
		il.unit_of_measure, il.unit_price_net, il.line_net, il.line_tax, il.line_gross, il.discount_amount,
		il.vat_rate, il.tax_type, il.tax_country_region, il.tax_code,
		COALESCE(il.tax_exemption_code,''), COALESCE(il.tax_exemption_reason,''), il.product_type
		FROM invoice_lines il WHERE il.invoice_id = ? ORDER BY il.line_number`, invoiceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var lines []SAFTLine
	for rows.Next() {
		var ln SAFTLine
		if err := rows.Scan(
			&ln.LineNumber, &ln.ProductCode, &ln.ProductEAN, &ln.ProductDescription, &ln.Quantity,
			&ln.UnitOfMeasure, &ln.UnitPriceNet, &ln.LineNet, &ln.LineTax, &ln.LineGross, &ln.DiscountAmount,
			&ln.VATRate, &ln.TaxType, &ln.TaxCountryRegion, &ln.TaxCode,
			&ln.TaxExemptionCode, &ln.TaxExemptionReason, &ln.ProductType,
		); err != nil {
			return nil, err
		}
		lines = append(lines, ln)
	}
	return lines, rows.Err()
}

type ncLineRef struct {
	OrigNo string
	Reason string
}

func (d *DB) loadNCReferences(invoiceID string) (map[int]ncLineRef, error) {
	rows, err := d.SQL.Query(`SELECT il.line_number, r.original_invoice_no, r.reason
		FROM invoice_line_references r
		JOIN invoice_lines il ON il.id = r.credit_line_id
		WHERE il.invoice_id = ?`, invoiceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]ncLineRef{}
	for rows.Next() {
		var ln int
		var ref ncLineRef
		if err := rows.Scan(&ln, &ref.OrigNo, &ref.Reason); err != nil {
			return nil, err
		}
		out[ln] = ref
	}
	return out, rows.Err()
}

// SAFTPayment is one RG receipt for SAF-T Payments table.
type SAFTPayment struct {
	ID                  string
	PaymentRefNo        string
	ATCUD               string
	TransactionDate     string
	SystemEntryDate     string
	SourceID            string
	GrossTotal          string
	Customer            SAFTCustomer
	Lines               []SAFTPaymentLine
	Status              string // N | A
	StatusDate          string
	StatusReason        string
	StatusSourceID      string
	Received            []SAFTReceived
	Recovered           RecoveredFrom
}

// SAFTPaymentLine is an invoice or debit note a receipt settles, and how much of it.
type SAFTPaymentLine struct{ InvoiceNo, InvoiceDate, Amount string }

// SAFTWorkingDocument is one PF or CM for SAF-T WorkingDocuments.
type SAFTWorkingDocument struct {
	ID              string
	DocumentNumber  string
	ATCUD           string
	WorkType        string // PF | CM
	WorkDate        string
	SystemEntryDate string
	WorkStatus      string
	WorkStatusDate  string
	StatusReason    string
	StatusSourceID  string // DocumentStatus/SourceID: user who set the current status
	Hash            string
	HashControl     int
	SourceID        string
	GrossTotal      string
	NetTotal        string
	TaxPayable      string
	Customer        SAFTCustomer
	Lines           []SAFTLine
	OrderReferences []SAFTOrderReference // CM: the CM it came from
	Recovered       RecoveredFrom
}

// SAFTStockMovement is one GR/GT for SAF-T MovementOfGoods.
type SAFTStockMovement struct {
	ID                 string
	DocumentNumber     string
	ATCUD              string
	MovementType       string // GR | GT
	MovementDate       string
	SystemEntryDate    string
	MovementStatus     string
	MovementStatusDate string
	StatusReason       string
	StatusSourceID     string // DocumentStatus/SourceID: user who set the current status
	Hash               string
	HashControl        int
	SourceID           string
	GrossTotal         string
	NetTotal           string
	TaxPayable         string
	ShipFrom           domain.Address
	ShipTo             domain.Address
	MovementStartAt    string
	ATDocCodeID        string
	Customer           SAFTCustomer
	Lines              []SAFTLine
	Recovered          RecoveredFrom
}

// LoadSAFTWorkingDocumentsForPeriod is the ONLY reader for SAF-T WorkingDocuments (PF, CM) in a month.
func (d *DB) LoadSAFTWorkingDocumentsForPeriod(storeID, startDate, endDate string) ([]SAFTWorkingDocument, error) {
	rows, err := d.SQL.Query(`SELECT i.id, i.invoice_no, i.atcud, i.document_type, i.invoice_date, i.system_entry_date,
		i.document_status, COALESCE(NULLIF(i.status_changed_at,''), i.system_entry_date),
		COALESCE(i.status_reason,''), so.saft_user_code, i.hash, i.hash_control, o.saft_user_code,
		i.gross_total, i.net_total, i.tax_payable, COALESCE(`+quotedNo("prev")+`,''), COALESCE(prev.invoice_date,''),
		cs.customer_tax_id, cs.company_name, cs.address_detail, cs.city, cs.postal_code, cs.country,
		cs.account_id, cs.self_billing_indicator, `+recoveredFromSelect+`
		FROM invoices i
		JOIN invoice_customer_snapshots cs ON cs.invoice_id = i.id
		JOIN operators o ON o.id = i.source_id
		JOIN operators so ON so.id = i.status_source_id
		LEFT JOIN invoices prev ON prev.id = i.previous_consulta_id
		WHERE i.store_id = ? AND i.invoice_date >= ? AND i.invoice_date <= ?
		AND i.document_type IN ('PF','CM')
		ORDER BY i.invoice_date, i.created_at`, storeID, startDate, endDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SAFTWorkingDocument
	var ids []string
	for rows.Next() {
		var w SAFTWorkingDocument
		var prev SAFTOrderReference
		if err := rows.Scan(
			&w.ID, &w.DocumentNumber, &w.ATCUD, &w.WorkType, &w.WorkDate, &w.SystemEntryDate,
			&w.WorkStatus, &w.WorkStatusDate, &w.StatusReason, &w.StatusSourceID, &w.Hash, &w.HashControl, &w.SourceID,
			&w.GrossTotal, &w.NetTotal, &w.TaxPayable, &prev.OriginatingON, &prev.OrderDate,
			&w.Customer.CustomerTaxID, &w.Customer.CompanyName, &w.Customer.AddressDetail,
			&w.Customer.City, &w.Customer.PostalCode, &w.Customer.Country,
			&w.Customer.AccountID, &w.Customer.SelfBillingIndicator,
			&w.Recovered.Source, &w.Recovered.No,
		); err != nil {
			return nil, err
		}
		if prev.OriginatingON != "" {
			w.OrderReferences = append(w.OrderReferences, prev)
		}
		out = append(out, w)
		ids = append(ids, w.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, id := range ids {
		lines, err := d.loadSAFTLines(id)
		if err != nil {
			return nil, err
		}
		out[i].Lines = lines
	}
	return out, nil
}

// LoadSAFTStockMovementsForPeriod is the ONLY reader for SAF-T MovementOfGoods (GR/GT) in a month.
func (d *DB) LoadSAFTStockMovementsForPeriod(storeID, startDate, endDate string) ([]SAFTStockMovement, error) {
	rows, err := d.SQL.Query(`SELECT i.id, i.invoice_no, i.atcud, i.document_type, i.invoice_date, i.system_entry_date,
		i.document_status, COALESCE(NULLIF(i.status_changed_at,''), i.system_entry_date),
		COALESCE(i.status_reason,''), so.saft_user_code, i.hash, i.hash_control, o.saft_user_code,
		i.gross_total, i.net_total, i.tax_payable,
		`+shipAddressSelect("ship_from")+`, `+shipAddressSelect("ship_to")+`,
		COALESCE(i.movement_start_at,''), COALESCE(i.at_transport_doc_code,''),
		cs.customer_tax_id, cs.company_name, cs.address_detail, cs.city, cs.postal_code, cs.country,
		cs.account_id, cs.self_billing_indicator, `+recoveredFromSelect+`
		FROM invoices i
		JOIN invoice_customer_snapshots cs ON cs.invoice_id = i.id
		JOIN operators o ON o.id = i.source_id
		JOIN operators so ON so.id = i.status_source_id
		WHERE i.store_id = ? AND i.invoice_date >= ? AND i.invoice_date <= ?
		AND i.document_type IN ('GR','GT')
		ORDER BY i.invoice_date, i.created_at`, storeID, startDate, endDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SAFTStockMovement
	var ids []string
	for rows.Next() {
		var m SAFTStockMovement
		var from, to shipAddressCols
		dest := []any{
			&m.ID, &m.DocumentNumber, &m.ATCUD, &m.MovementType, &m.MovementDate, &m.SystemEntryDate,
			&m.MovementStatus, &m.MovementStatusDate, &m.StatusReason, &m.StatusSourceID, &m.Hash, &m.HashControl, &m.SourceID,
			&m.GrossTotal, &m.NetTotal, &m.TaxPayable,
		}
		dest = append(dest, from.dest()...)
		dest = append(dest, to.dest()...)
		dest = append(dest,
			&m.MovementStartAt, &m.ATDocCodeID,
			&m.Customer.CustomerTaxID, &m.Customer.CompanyName, &m.Customer.AddressDetail,
			&m.Customer.City, &m.Customer.PostalCode, &m.Customer.Country,
			&m.Customer.AccountID, &m.Customer.SelfBillingIndicator, &m.Recovered.Source, &m.Recovered.No,
		)
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		m.ShipFrom, m.ShipTo = from.address(), to.address()
		out = append(out, m)
		ids = append(ids, m.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, id := range ids {
		lines, err := d.loadSAFTLines(id)
		if err != nil {
			return nil, err
		}
		out[i].Lines = lines
	}
	return out, nil
}

func (d *DB) LoadSAFTPaymentsForPeriod(storeID, startDate, endDate string) ([]SAFTPayment, error) {
	rows, err := d.SQL.Query(`SELECT i.id, i.invoice_no, i.atcud, i.invoice_date, i.system_entry_date,
		o.saft_user_code, i.gross_total,
		cs.customer_tax_id, cs.company_name, cs.address_detail, cs.city, cs.postal_code, cs.country,
		cs.account_id, cs.self_billing_indicator,
		`+saftSaleStatusSelect+`, `+recoveredFromSelect+`
		FROM invoices i
		JOIN invoice_customer_snapshots cs ON cs.invoice_id = i.id
		JOIN operators o ON o.id = i.source_id
		JOIN operators so ON so.id = i.status_source_id
		WHERE i.store_id = ? AND i.invoice_date >= ? AND i.invoice_date <= ?
		AND i.document_type = 'RG'
		ORDER BY i.invoice_date, i.created_at`, storeID, startDate, endDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SAFTPayment
	for rows.Next() {
		var p SAFTPayment
		if err := rows.Scan(
			&p.ID, &p.PaymentRefNo, &p.ATCUD, &p.TransactionDate, &p.SystemEntryDate,
			&p.SourceID, &p.GrossTotal,
			&p.Customer.CustomerTaxID, &p.Customer.CompanyName, &p.Customer.AddressDetail,
			&p.Customer.City, &p.Customer.PostalCode, &p.Customer.Country,
			&p.Customer.AccountID, &p.Customer.SelfBillingIndicator,
			&p.Status, &p.StatusDate, &p.StatusReason, &p.StatusSourceID,
			&p.Recovered.Source, &p.Recovered.No,
		); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for i := range out {
		if out[i].Received, err = d.loadSAFTReceived(out[i].ID); err != nil {
			return nil, err
		}
		if out[i].Lines, err = d.loadSAFTPaymentLines(out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (d *DB) loadSAFTPaymentLines(receiptID string) ([]SAFTPaymentLine, error) {
	rows, err := d.SQL.Query(`SELECT r.paid_invoice_no, i.invoice_date, r.amount FROM invoice_receipt_references r
		JOIN invoices i ON i.id = r.paid_invoice_id WHERE r.receipt_invoice_id = ? ORDER BY r.line_number`, receiptID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SAFTPaymentLine
	for rows.Next() {
		var ln SAFTPaymentLine
		if err := rows.Scan(&ln.InvoiceNo, &ln.InvoiceDate, &ln.Amount); err != nil {
			return nil, err
		}
		out = append(out, ln)
	}
	return out, rows.Err()
}

// SAFTExportRow is one saft_exports record.
type SAFTExportRow struct {
	ID               string `json:"id"`
	StoreID          string `json:"store_id"`
	TaxpayerNIF      string `json:"taxpayer_nif"`
	PeriodYear       int    `json:"period_year"`
	PeriodMonth      int    `json:"period_month"`
	StartDate        string `json:"start_date"`
	EndDate          string `json:"end_date"`
	FileName         string `json:"file_name"`
	FilePath         string `json:"file_path,omitempty"`
	FileSHA256       string `json:"file_sha256,omitempty"`
	InvoiceCount     int    `json:"invoice_count"`
	TotalNet         string `json:"total_net,omitempty"`
	TotalTax         string `json:"total_tax,omitempty"`
	TotalGross       string `json:"total_gross,omitempty"`
	ValidationStatus string `json:"validation_status"`
	ValidationErrors string `json:"validation_errors,omitempty"`
	CreatedBy        string `json:"created_by,omitempty"`
	CreatedAt        string `json:"created_at"`
}
