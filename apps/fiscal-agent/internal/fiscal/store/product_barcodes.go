package store

import (
	"database/sql"
	"errors"
	"strings"

	"farvoo-fiscal-agent/internal/fiscal/domain"

	"github.com/google/uuid"
)

// ProductBarcode is one barcode in use on a product.
type ProductBarcode struct {
	Barcode   string `json:"barcode"`
	LookupKey string `json:"lookup_key"`
	Kind      string `json:"kind"`
	IsPrimary bool   `json:"is_primary"`
}

// BarcodeInput is one barcode as entered. Internal: the shop's own number, not an EAN.
type BarcodeInput struct {
	Barcode  string `json:"barcode"`
	Internal bool   `json:"internal"`
}

// setProductBarcodes is the ONLY writer of product_barcodes. in is the product's full list in
// order: codes left out go out of use, and the first standard one becomes the primary (the EAN).
func setProductBarcodes(tx *sql.Tx, productID string, in []BarcodeInput, now string) error {
	codes := make([]domain.Barcode, 0, len(in))
	seen := map[string]bool{}
	for _, b := range in {
		code, err := domain.ParseBarcode(b.Barcode, b.Internal)
		if err != nil {
			return err
		}
		if !seen[code.LookupKey] {
			seen[code.LookupKey] = true
			codes = append(codes, code)
		}
	}
	for _, code := range codes {
		used := domain.BarcodeError{Reason: domain.BarcodeReasonInUse, Barcode: code.Text}
		err := tx.QueryRow(`SELECT p.product_code, COALESCE(NULLIF(p.display_name,''), p.saft_name)
			FROM product_barcodes b JOIN fiscal_products p ON p.id = b.product_id
			WHERE b.lookup_key = ? AND b.active = 1 AND b.product_id <> ?`, code.LookupKey, productID).
			Scan(&used.ProductCode, &used.ProductName)
		if err == nil {
			return &used
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE product_barcodes SET active = 0, is_primary = 0, updated_at = ?
		WHERE product_id = ? AND active = 1`, now, productID); err != nil {
		return err
	}
	hasPrimary := false
	for _, code := range codes {
		primary := !hasPrimary && code.Kind == domain.BarcodeStandard
		hasPrimary = hasPrimary || primary
		if _, err := tx.Exec(`INSERT INTO product_barcodes(
				id, product_id, barcode, lookup_key, kind, is_primary, active, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?)
			ON CONFLICT(product_id, lookup_key) DO UPDATE SET
				barcode = excluded.barcode, kind = excluded.kind, is_primary = excluded.is_primary,
				active = 1, updated_at = excluded.updated_at`,
			uuid.NewString(), productID, code.Text, code.LookupKey, code.Kind, primary, now, now); err != nil {
			return err
		}
	}
	return nil
}

// loadBarcodes is the ONLY reader that fills FiscalProductRow.Barcodes: primary first.
func (d *DB) loadBarcodes(items []FiscalProductRow) error {
	if len(items) == 0 {
		return nil
	}
	at := make(map[string]int, len(items))
	args := make([]any, len(items))
	for i := range items {
		items[i].Barcodes = []ProductBarcode{}
		at[items[i].ID] = i
		args[i] = items[i].ID
	}
	rows, err := d.SQL.Query(`SELECT product_id, barcode, lookup_key, kind, is_primary FROM product_barcodes
		WHERE active = 1 AND product_id IN (?`+strings.Repeat(",?", len(items)-1)+`)
		ORDER BY is_primary DESC, created_at, rowid`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var b ProductBarcode
		if err := rows.Scan(&id, &b.Barcode, &b.LookupKey, &b.Kind, &b.IsPrimary); err != nil {
			return err
		}
		items[at[id]].Barcodes = append(items[at[id]].Barcodes, b)
	}
	return rows.Err()
}

// LookupFiscalProduct is the ONLY exact match for a scanned or typed code: a barcode in use wins over
// a product code. ErrNotFound when neither matches an active product.
func (d *DB) LookupFiscalProduct(code string) (*FiscalProductRow, error) {
	code = strings.TrimSpace(code)
	var productCode string
	err := d.SQL.QueryRow(`SELECT product_code FROM (
			SELECT p.product_code, 0 AS rank FROM product_barcodes b JOIN fiscal_products p ON p.id = b.product_id
				WHERE b.lookup_key = ? AND b.active = 1 AND p.active = 1
			UNION ALL
			SELECT product_code, 1 FROM fiscal_products WHERE product_code = ? AND active = 1
		) ORDER BY rank LIMIT 1`, domain.BarcodeLookupKey(code), code).Scan(&productCode)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return d.GetFiscalProductByCode(productCode)
}

// productEAN is the ONLY source of a new sale line's frozen EAN; empty when the product has none
// or the code belongs to a product of another name.
func productEAN(tx *sql.Tx, productCode, saftName string) (string, error) {
	var ean string
	err := tx.QueryRow(`SELECT b.barcode FROM product_barcodes b JOIN fiscal_products p ON p.id = b.product_id
		WHERE p.product_code = ? AND p.saft_name = ? AND b.is_primary = 1`, productCode, saftName).Scan(&ean)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return ean, err
}
