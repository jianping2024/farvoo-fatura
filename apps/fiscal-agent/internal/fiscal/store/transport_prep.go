package store

import (
	"database/sql"
	"errors"

	"farvoo-fiscal-agent/internal/fiscal/domain"
)

// TransportPrepLine is one AT Line (UnitPrice is net of VAT, as in SAF-T).
type TransportPrepLine struct {
	Description   string
	Quantity      string
	UnitOfMeasure string
	UnitPriceNet  string
}

// IssuedByRequestID returns the document this store+request_id already acted on (GR/GT annulment
// retry before AT). It does not compare content: issuing asks IssuedGR / IssuedGT.
func (d *DB) IssuedByRequestID(storeID, requestID string) (*IssueRecord, bool, error) {
	tx, err := d.SQL.Begin()
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()
	var invID string
	err = tx.QueryRow(`SELECT invoice_id FROM idempotency_keys WHERE store_id = ? AND request_id = ?`,
		storeID, requestID).Scan(&invID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	rec, err := loadIssueRecord(tx, invID)
	if err != nil {
		return nil, false, err
	}
	rec.IdempotentHit = true
	return rec, true, nil
}

// CommunicatedMovement is an issued GR/GT as envioDocumentoTransporte needs it, for the report
// (MovementStatus=N) and the annulment (A). Issuer name and address are the current store profile;
// the document number, ATCUD, parties, points, lines and start time come from the row.
type CommunicatedMovement struct {
	DocumentID     string
	DocumentType   string
	DocumentStatus string
	InvoiceNo      string
	ATCUD          string
	IssueDate      string // YYYY-MM-DD, as signed
	MovementStart  string
	Recovered      bool // AT knows the original, not this document
	ATState        string
	ATDocCodeID    string        // empty until AT confirms the document
	Annul          *AnnulRequest // asked for and not taken by AT yet
	Customer       domain.CustomerInput
	ShipFrom       domain.Address
	ShipTo         domain.Address
	IssuerNIF      string
	IssuerName     string
	IssuerAddr     string
	IssuerCity     string
	IssuerPost     string
	Lines          []TransportPrepLine
}

// LoadCommunicatedMovement is the ONLY pre-AT read of a GR/GT.
func (d *DB) LoadCommunicatedMovement(storeID, documentID string) (*CommunicatedMovement, error) {
	var m CommunicatedMovement
	var from, to shipAddressCols
	var moveAt sql.NullString
	var annulling bool
	var annul AnnulRequest
	dest := []any{&m.DocumentType, &m.DocumentStatus, &m.InvoiceNo, &m.ATCUD, &m.IssueDate, &moveAt, &m.Recovered,
		&m.ATState, &m.ATDocCodeID, &annulling, &annul.RequestID, &annul.OperatorID, &annul.Reason}
	dest = append(dest, from.dest()...)
	dest = append(dest, to.dest()...)
	dest = append(dest,
		&m.Customer.TaxID, &m.Customer.CompanyName, &m.Customer.AddressDetail,
		&m.Customer.City, &m.Customer.PostalCode, &m.Customer.Country,
		&m.IssuerNIF, &m.IssuerName, &m.IssuerAddr, &m.IssuerCity, &m.IssuerPost,
	)
	err := d.SQL.QueryRow(`SELECT i.document_type, i.document_status, i.invoice_no, i.atcud, i.invoice_date, i.movement_start_at, i.recovered_source IS NOT NULL,
		IFNULL(i.at_state,''), IFNULL(i.at_transport_doc_code,''), i.annul_requested_at IS NOT NULL, IFNULL(i.annul_request_id,''), IFNULL(i.annul_requested_by,''), IFNULL(i.annul_request_reason,''), `+
		shipAddressSelect("i.ship_from")+`, `+shipAddressSelect("i.ship_to")+`,
		COALESCE(cs.customer_tax_id,''), COALESCE(cs.company_name,''), COALESCE(cs.address_detail,''),
		COALESCE(cs.city,''), COALESCE(cs.postal_code,''), COALESCE(cs.country,''),
		COALESCE(t.tax_registration_number,''), COALESCE(t.legal_name,''), COALESCE(t.address_detail,''),
		COALESCE(t.city,''), COALESCE(t.postal_code,'')
		FROM invoices i
		LEFT JOIN invoice_customer_snapshots cs ON cs.invoice_id = i.id
		LEFT JOIN taxpayer_settings t ON t.store_id = i.store_id
		WHERE i.id = ? AND i.store_id = ?`, documentID, storeID).Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	m.DocumentID = documentID
	if annulling {
		m.Annul = &annul
	}
	m.MovementStart = moveAt.String
	m.ShipFrom = from.address()
	m.ShipTo = to.address()
	rows, err := d.SQL.Query(`SELECT product_description, quantity, unit_of_measure, unit_price_net
		FROM invoice_lines WHERE invoice_id = ? ORDER BY line_number`, documentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ln TransportPrepLine
		if err := rows.Scan(&ln.Description, &ln.Quantity, &ln.UnitOfMeasure, &ln.UnitPriceNet); err != nil {
			return nil, err
		}
		m.Lines = append(m.Lines, ln)
	}
	return &m, rows.Err()
}
