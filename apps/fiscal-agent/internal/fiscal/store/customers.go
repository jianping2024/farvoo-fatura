package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/ptnif"

	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"github.com/google/uuid"
)

const consumidorFinalID = "cust-final"

// LocalCustomerInput is input for UpsertLocalCustomer (ONLY LOCAL customer write).
type LocalCustomerInput struct {
	CustomerTaxID string
	CompanyName   string
	AddressDetail string
	City          string
	PostalCode    string
	Country       *string // nil leaves it as it is; PT for a new customer
	Email         *string // nil leaves it as it is

	Create bool // a new customer: refuse a NIF that is saved already
}

// CustomerRow is a thin customer master row.
type CustomerRow struct {
	ID            string `json:"id"`
	CustomerTaxID string `json:"customer_tax_id"`
	CompanyName   string `json:"company_name"`
	AddressDetail string `json:"address_detail"`
	City          string `json:"city"`
	PostalCode    string `json:"postal_code"`
	Country       string `json:"country"`
	Email         string `json:"email,omitempty"`
	Completeness  string `json:"completeness_status"`
}

// UpsertLocalCustomer is the ONLY write path for operator-maintained customers.
// Refuses to mutate consumidor final (999999990).
func (d *DB) UpsertLocalCustomer(in LocalCustomerInput) (*CustomerRow, error) {
	tax := strings.TrimSpace(in.CustomerTaxID)
	if tax == "" {
		return nil, refusal.New(refusal.CustomerNIFInvalid, "store: customer_tax_id required")
	}
	if tax == ptnif.FinalConsumer {
		return nil, refusal.New(refusal.FinalConsumerReadonly, "store: cannot upsert consumidor final via LOCAL API")
	}
	norm, err := ptnif.NormalizeBuyer(tax)
	if err != nil {
		return nil, err
	}
	tax = norm
	text, err := domain.CustomerInput{
		CompanyName: in.CompanyName, AddressDetail: in.AddressDetail, City: in.City, PostalCode: in.PostalCode,
	}.ValidateSAFTText("customer")
	if err != nil {
		return nil, err
	}
	in.CompanyName, in.AddressDetail, in.City, in.PostalCode = text.CompanyName, text.AddressDetail, text.City, text.PostalCode
	name := domain.BuyerName(tax, in.CompanyName)
	addr := strings.TrimSpace(in.AddressDetail)
	if addr == "" {
		addr = domain.Unknown
	}
	city := strings.TrimSpace(in.City)
	if city == "" {
		city = domain.Unknown
	}
	postal := strings.TrimSpace(in.PostalCode)
	if postal == "" {
		postal = domain.Unknown
	}
	now := time.Now().UTC().Format(time.RFC3339)

	var id, country, email string
	err = d.SQL.QueryRow(`SELECT id, country, COALESCE(email,'') FROM customers WHERE customer_tax_id = ?`, tax).Scan(&id, &country, &email)
	isNew := errors.Is(err, sql.ErrNoRows)
	if err != nil && !isNew {
		return nil, err
	}
	if !isNew && in.Create {
		return nil, refusal.New(refusal.CustomerExists, "store: customer %s is saved already", tax)
	}
	if in.Country != nil {
		country = strings.TrimSpace(*in.Country)
	}
	if country == "" {
		country = "PT"
	}
	if in.Email != nil {
		email = strings.ToLower(strings.TrimSpace(*in.Email))
	}
	if isNew {
		id = uuid.NewString()
		_, err = d.SQL.Exec(`INSERT INTO customers (
			id, customer_tax_id, company_name, address_detail, city, postal_code, country, email,
			account_id, self_billing_indicator, completeness_status, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'Desconhecido', 0, 'LOCAL', ?, ?)`,
			id, tax, name, addr, city, postal, country, nullStr(email), now, now)
	} else {
		_, err = d.SQL.Exec(`UPDATE customers SET company_name = ?, address_detail = ?, city = ?,
			postal_code = ?, country = ?, email = ?, completeness_status = 'LOCAL', updated_at = ? WHERE id = ?`,
			name, addr, city, postal, country, nullStr(email), now, id)
	}
	if err != nil {
		return nil, err
	}
	return &CustomerRow{
		ID: id, CustomerTaxID: tax, CompanyName: name,
		AddressDetail: addr, City: city, PostalCode: postal, Country: country,
		Email: email, Completeness: "LOCAL",
	}, nil
}

// ListCustomers returns customers ordered by company name (excludes none).
func (d *DB) ListCustomers(limit int) ([]CustomerRow, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := d.SQL.Query(`
		SELECT id, customer_tax_id, company_name, address_detail, city, postal_code, country, COALESCE(email,''), completeness_status
		FROM customers ORDER BY company_name LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CustomerRow
	for rows.Next() {
		var r CustomerRow
		if err := rows.Scan(&r.ID, &r.CustomerTaxID, &r.CompanyName, &r.AddressDetail, &r.City, &r.PostalCode, &r.Country, &r.Email, &r.Completeness); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetCustomerByTaxID loads one customer by NIF.
func (d *DB) GetCustomerByTaxID(taxID string) (*CustomerRow, error) {
	taxID = strings.TrimSpace(taxID)
	var r CustomerRow
	err := d.SQL.QueryRow(`
		SELECT id, customer_tax_id, company_name, address_detail, city, postal_code, country, COALESCE(email,''), completeness_status
		FROM customers WHERE customer_tax_id = ?`, taxID).
		Scan(&r.ID, &r.CustomerTaxID, &r.CompanyName, &r.AddressDetail, &r.City, &r.PostalCode, &r.Country, &r.Email, &r.Completeness)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// ensureCustomerIDTx resolves invoices.customer_id for a normalized buyer snapshot.
func (d *DB) ensureCustomerIDTx(tx *sql.Tx, c domain.CustomerInput) (string, error) {
	tax := strings.TrimSpace(c.TaxID)
	if tax == "" || tax == "999999990" {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO customers (
			id, customer_tax_id, company_name, address_detail, city, postal_code, country,
			account_id, self_billing_indicator, completeness_status, created_at, updated_at
		) VALUES ('cust-final', '999999990', 'Consumidor Final', 'Desconhecido', 'Desconhecido', 'Desconhecido', 'PT',
			'Desconhecido', 0, 'SYSTEM_DEFAULT', datetime('now'), datetime('now'))`); err != nil {
			return "", err
		}
		return consumidorFinalID, nil
	}
	var id string
	err := tx.QueryRow(`SELECT id FROM customers WHERE customer_tax_id = ?`, tax).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	id = uuid.NewString()
	now := time.Now().UTC().Format(time.RFC3339)
	name := domain.BuyerName(tax, c.CompanyName)
	_, err = tx.Exec(`INSERT INTO customers (
		id, customer_tax_id, company_name, address_detail, city, postal_code, country,
		account_id, self_billing_indicator, completeness_status, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, 'Desconhecido', 0, 'LOCAL', ?, ?)`,
		id, tax, name, c.AddressDetail, c.City, c.PostalCode, c.Country, now, now)
	if err != nil {
		return "", err
	}
	return id, nil
}

// completeCustomerTx keeps the name and address of a sale for the next one. It only fills in what the
// customer list lacks: changing a customer is done on the customers page.
func completeCustomerTx(tx *sql.Tx, id string, c domain.CustomerInput) error {
	if id == consumidorFinalID {
		return nil
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if c.CompanyName != c.TaxID {
		if _, err := tx.Exec(`UPDATE customers SET company_name = ?, updated_at = ? WHERE id = ? AND company_name = customer_tax_id`,
			c.CompanyName, now, id); err != nil {
			return err
		}
	}
	if c.AddressMissing() != nil {
		return nil
	}
	saved := domain.CustomerInput{TaxID: c.TaxID}
	if err := tx.QueryRow(`SELECT address_detail, city, postal_code FROM customers WHERE id = ?`, id).
		Scan(&saved.AddressDetail, &saved.City, &saved.PostalCode); err != nil {
		return err
	}
	if saved.AddressMissing() == nil {
		return nil
	}
	_, err := tx.Exec(`UPDATE customers SET address_detail = ?, city = ?, postal_code = ?, country = ?, updated_at = ? WHERE id = ?`,
		c.AddressDetail, c.City, c.PostalCode, c.Country, now, id)
	return err
}
