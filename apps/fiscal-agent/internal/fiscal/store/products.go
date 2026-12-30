package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/vatpercent"

	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"github.com/google/uuid"
)

// ProductUpsertInput is a thin catalog row from bill sync lines (ONLY upsert path for REMOTE_SYNC from sync).
type ProductUpsertInput struct {
	ProductCode    string
	DisplayName    string
	SaftName       string
	UnitPriceGross string
	VATRate        string // percent "13.00"
	TaxCode        string
	RemoteItemID   string
}

// FiscalProductRow is a catalog row for API/list.
type FiscalProductRow struct {
	ID             string `json:"id"`
	ProductCode    string `json:"product_code"`
	DisplayName    string `json:"display_name"`
	SaftName       string `json:"saft_name"`
	UnitPriceGross string `json:"unit_price_gross"`
	VATRate        string `json:"vat_rate"`
	TaxCode        string `json:"tax_code"`
	// Official exemption code; only meaningful, and then required to invoice, at 0%.
	TaxExemptionCode string `json:"tax_exemption_code"`
	ProductType      string `json:"product_type"` // SAF-T: P goods, S service
	Source           string `json:"source"`
	Active           int    `json:"active"`

	// On a document already: saft_name and product_type can no longer change.
	NameLocked bool `json:"name_locked"`

	Barcodes []ProductBarcode `json:"barcodes"`
}

// productColumns and columns are the ONLY read of a catalogue row; the two lists go together.
const productColumns = `id, product_code, IFNULL(display_name,''), saft_name, unit_price_gross, vat_rate, tax_code,
	IFNULL(tax_exemption_code,''), product_type, source, active,
	EXISTS (SELECT 1 FROM invoice_lines l WHERE l.product_code = fiscal_products.product_code)`

func (r *FiscalProductRow) columns() []any {
	return []any{&r.ID, &r.ProductCode, &r.DisplayName, &r.SaftName, &r.UnitPriceGross, &r.VATRate, &r.TaxCode,
		&r.TaxExemptionCode, &r.ProductType, &r.Source, &r.Active, &r.NameLocked}
}

// LocalProductInput is input for UpsertLocalFiscalProduct (ONLY LOCAL product write).
type LocalProductInput struct {
	ProductCode      string
	DisplayName      string
	SaftName         string
	UnitPriceGross   string
	VATRate          string // percent "23.00"
	TaxCode          string
	TaxExemptionCode string // required at 0%
	ProductType      string // P goods (empty too) or S service

	Create   bool            // a new product: refuse a code that already exists
	Barcodes *[]BarcodeInput // full list, saved with the product; nil leaves them as they are
}

// ErrProductExists: a new product was given the code of an existing one.
var ErrProductExists = errors.New("store: product_code already exists")

// CleanProductText is the ONLY product SAF-T text rule (both product writes and bill sync
// ingest): saft_name falls back to display_name, then product_code (1..60) and saft_name
// (2..200) must be Windows-1252 SAF-T text. Returns the cleaned code and saft_name.
func CleanProductText(code, displayName, saftName string) (string, string, error) {
	if strings.TrimSpace(saftName) == "" {
		saftName = displayName
	}
	code, err := domain.ValidateSAFTText("product.product_code", code, 1, domain.SAFTMaxProductCode)
	if err != nil {
		return "", "", err
	}
	saftName, err = domain.ValidateSAFTText("product.saft_name", saftName, domain.SAFTMinProductDesc, domain.SAFTMaxProductDesc)
	if err != nil {
		return "", "", err
	}
	return code, saftName, nil
}

// UpsertFiscalProductByCode is the ONLY product write used by bill sync ingest (REMOTE_SYNC).
// Returns the code the dish has here (productCodeFor): another one than the restaurant's when that is
// already on documents under another name. Never overwrites LOCAL rows.
func (d *DB) UpsertFiscalProductByCode(in ProductUpsertInput) (string, error) {
	in.ProductCode = strings.TrimSpace(in.ProductCode)
	if in.ProductCode == "" {
		return "", refusal.New(refusal.ProductFieldsRequired, "store: product_code required")
	}
	var err error
	in.ProductCode, in.SaftName, err = CleanProductText(in.ProductCode, in.DisplayName, in.SaftName)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(in.UnitPriceGross) == "" || strings.TrimSpace(in.VATRate) == "" {
		return "", refusal.New(refusal.ProductFieldsRequired, "store: unit_price_gross and vat_rate required")
	}
	normVAT, err := vatpercent.Normalize(in.VATRate)
	if err != nil {
		return "", err
	}
	in.VATRate = normVAT
	if in.TaxCode == "" {
		in.TaxCode = TaxCodeFromVATPercent(in.VATRate)
	}
	itemCode := in.ProductCode
	if in.ProductCode, err = productCodeFor(d.SQL, itemCode, in.SaftName, domain.ProductGoods); err != nil {
		return "", err
	}
	now := time.Now().UTC().Format(time.RFC3339)

	var id, display, saft, price, vat, tax, source string
	err = d.SQL.QueryRow(`
		SELECT id, IFNULL(display_name,''), saft_name, unit_price_gross, vat_rate, tax_code, source
		FROM fiscal_products WHERE product_code = ?`, in.ProductCode).
		Scan(&id, &display, &saft, &price, &vat, &tax, &source)
	if errors.Is(err, sql.ErrNoRows) {
		id = uuid.NewString()
		var exemption string // a renamed 0% dish keeps the reason the owner chose
		if in.VATRate == "0.00" && in.ProductCode != itemCode {
			err = d.SQL.QueryRow(`SELECT IFNULL(tax_exemption_code,'') FROM fiscal_products WHERE product_code = ?`, itemCode).Scan(&exemption)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return "", err
			}
		}
		_, err = d.SQL.Exec(`
			INSERT INTO fiscal_products(
				id, product_code, category_id, display_name, name_pt, name_en, saft_name,
				product_type, unit_of_measure, unit_price_gross, vat_rate, tax_code,
				tax_exemption_code, source, remote_item_id, active, created_at, updated_at
			) VALUES (?, ?, NULL, ?, ?, NULL, ?, ?, 'UN', ?, ?, ?, ?, 'REMOTE_SYNC', ?, 1, ?, ?)`,
			id, in.ProductCode, nullStr(in.DisplayName), nullStr(in.SaftName), in.SaftName,
			domain.ProductGoods, in.UnitPriceGross, in.VATRate, in.TaxCode, nullStr(exemption), nullStr(in.RemoteItemID), now, now)
		if err != nil {
			return "", err
		}
		return in.ProductCode, nil
	}
	if err != nil {
		return "", err
	}
	if source == "LOCAL" {
		return in.ProductCode, nil
	}

	same := display == strings.TrimSpace(in.DisplayName) &&
		saft == strings.TrimSpace(in.SaftName) &&
		price == strings.TrimSpace(in.UnitPriceGross) &&
		vat == strings.TrimSpace(in.VATRate)
	if same {
		return in.ProductCode, nil
	}
	_, err = d.SQL.Exec(`
		UPDATE fiscal_products SET display_name = ?, name_pt = ?, saft_name = ?,
			unit_price_gross = ?, vat_rate = ?, tax_code = ?, updated_at = ?
		WHERE product_code = ?`,
		nullStr(in.DisplayName), nullStr(in.SaftName), in.SaftName,
		in.UnitPriceGross, in.VATRate, in.TaxCode, now, in.ProductCode)
	if err != nil {
		return "", err
	}
	return in.ProductCode, nil
}

// UpsertLocalFiscalProduct is the ONLY write path for operator-maintained products.
func (d *DB) UpsertLocalFiscalProduct(in LocalProductInput) (*FiscalProductRow, error) {
	in.ProductCode = strings.TrimSpace(in.ProductCode)
	if in.ProductCode == "" {
		return nil, refusal.New(refusal.ProductFieldsRequired, "store: product_code required")
	}
	var err error
	in.ProductCode, in.SaftName, err = CleanProductText(in.ProductCode, in.DisplayName, in.SaftName)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.UnitPriceGross) == "" || strings.TrimSpace(in.VATRate) == "" {
		return nil, refusal.New(refusal.ProductFieldsRequired, "store: unit_price_gross and vat_rate required")
	}
	normVAT, err := vatpercent.Normalize(in.VATRate)
	if err != nil {
		return nil, err
	}
	in.VATRate = normVAT
	if in.ProductType, err = domain.ParseProductType(in.ProductType); err != nil {
		return nil, err
	}
	if in.TaxExemptionCode, _, err = exemptionFor(in.VATRate, in.TaxExemptionCode); err != nil {
		return nil, err
	}
	if in.TaxCode == "" {
		in.TaxCode = TaxCodeFromVATPercent(in.VATRate)
	}
	now := time.Now().UTC().Format(time.RFC3339)

	tx, err := d.SQL.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var id, source, name, kind string
	err = tx.QueryRow(`SELECT id, source, saft_name, product_type FROM fiscal_products WHERE product_code = ?`, in.ProductCode).
		Scan(&id, &source, &name, &kind)
	if err == nil && source == "REMOTE_SYNC" {
		return nil, refusal.New(refusal.ProductFromCloud, "store: product_code %q owned by REMOTE_SYNC", in.ProductCode)
	}
	if err == nil && in.Create {
		return nil, ErrProductExists
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	isNew := err != nil
	if in.SaftName != name || in.ProductType != kind {
		issued, issuedType, err := issuedProduct(tx, in.ProductCode)
		if err != nil {
			return nil, err
		}
		if issued != "" && issued != in.SaftName {
			return nil, refusal.New(refusal.ProductNameLocked, "store: product_code %q is on documents as %q", in.ProductCode, issued)
		}
		if issued != "" && issuedType != in.ProductType {
			return nil, refusal.New(refusal.ProductTypeLocked, "store: product_code %q is on documents as type %s", in.ProductCode, issuedType)
		}
	}
	if isNew {
		id = uuid.NewString()
		_, err = tx.Exec(`
			INSERT INTO fiscal_products(
				id, product_code, category_id, display_name, name_pt, name_en, saft_name,
				product_type, unit_of_measure, unit_price_gross, vat_rate, tax_code,
				tax_exemption_code, source, remote_item_id, active, created_at, updated_at
			) VALUES (?, ?, NULL, ?, ?, NULL, ?, ?, 'UN', ?, ?, ?, ?, 'LOCAL', NULL, 1, ?, ?)`,
			id, in.ProductCode, nullStr(in.DisplayName), nullStr(in.SaftName), in.SaftName,
			in.ProductType, in.UnitPriceGross, in.VATRate, in.TaxCode, nullStr(in.TaxExemptionCode), now, now)
		if err != nil {
			return nil, err
		}
	} else {
		_, err = tx.Exec(`
			UPDATE fiscal_products SET display_name = ?, name_pt = ?, saft_name = ?, product_type = ?,
				unit_price_gross = ?, vat_rate = ?, tax_code = ?, tax_exemption_code = ?, source = 'LOCAL', updated_at = ?
			WHERE product_code = ? AND source = 'LOCAL'`,
			nullStr(in.DisplayName), nullStr(in.SaftName), in.SaftName, in.ProductType,
			in.UnitPriceGross, in.VATRate, in.TaxCode, nullStr(in.TaxExemptionCode), now, in.ProductCode)
		if err != nil {
			return nil, err
		}
	}
	if in.Barcodes != nil {
		if err := setProductBarcodes(tx, id, *in.Barcodes, now); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return d.GetFiscalProductByCode(in.ProductCode)
}

// SetProductTaxExemption is the ONLY exemption write for a dish from the restaurant (REMOTE_SYNC), the
// one thing about it that is decided here: the restaurant sends the 0% rate but no legal reason.
func (d *DB) SetProductTaxExemption(productCode, exemptionCode string) (*FiscalProductRow, error) {
	row, err := d.GetFiscalProductByCode(productCode)
	if err != nil {
		return nil, err
	}
	code, _, err := exemptionFor(row.VATRate, exemptionCode)
	if err != nil {
		return nil, err
	}
	if _, err := d.SQL.Exec(`UPDATE fiscal_products SET tax_exemption_code = ?, updated_at = ? WHERE id = ?`,
		nullStr(code), time.Now().UTC().Format(time.RFC3339), row.ID); err != nil {
		return nil, err
	}
	return d.GetFiscalProductByCode(productCode)
}

// ListFiscalProducts lists active catalog rows.
func (d *DB) ListFiscalProducts(limit int) ([]FiscalProductRow, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := d.SQL.Query(`SELECT `+productColumns+` FROM fiscal_products WHERE active = 1 ORDER BY product_code LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FiscalProductRow
	for rows.Next() {
		var r FiscalProductRow
		if err := rows.Scan(r.columns()...); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	return out, d.loadBarcodes(out)
}

// GetFiscalProductByCode loads one product by code.
func (d *DB) GetFiscalProductByCode(code string) (*FiscalProductRow, error) {
	code = strings.TrimSpace(code)
	var r FiscalProductRow
	err := d.SQL.QueryRow(`SELECT `+productColumns+` FROM fiscal_products WHERE product_code = ?`, code).
		Scan(r.columns()...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	one := []FiscalProductRow{r}
	if err := d.loadBarcodes(one); err != nil {
		return nil, err
	}
	return &one[0], nil
}

// TaxCodeFromVATPercent maps percent strings to SAF-T tax codes.
func TaxCodeFromVATPercent(vatPercent string) string {
	v := strings.TrimSpace(vatPercent)
	switch {
	case v == "0.00" || v == "0":
		return "ISE"
	case strings.HasPrefix(v, "6"):
		return "RED"
	case strings.HasPrefix(v, "13"):
		return "INT"
	default:
		return "NOR"
	}
}
