package store

import (
	"database/sql"
	"errors"
	"fmt"

	"farvoo-fiscal-agent/internal/fiscal/domain"
)

// productCodeFor is the ONLY rule for the code a name and product type are invoiced under. Despacho 8632/2014 3.3.5: once
// a code is on a document its Portuguese name never changes. The restaurant may rename a dish at any
// time, so a new name does not stop the sale: it goes under the next free code (006, 006-2, 006-3…), and
// a name used before gets its own code back. The type is part of it: the SAF-T product table has one per code.
func productCodeFor(q rowQuerier, code, saftName, productType string) (string, error) {
	for n := 1; ; n++ {
		candidate := numberedProductCode(code, n)
		issued, issuedType, err := issuedProduct(q, candidate)
		if err != nil {
			return "", err
		}
		if issued != "" {
			if issued == saftName && issuedType == productType {
				return candidate, nil
			}
			continue
		}
		var name, kind, source string
		err = q.QueryRow(`SELECT saft_name, product_type, source FROM fiscal_products WHERE product_code = ?`, candidate).Scan(&name, &kind, &source)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
		// Not on a document yet: free, unless it is another product of this shop. The restaurant's own
		// code simply takes the new name.
		if err != nil || kind == productType && (name == saftName || n == 1 && source == "REMOTE_SYNC") {
			return candidate, nil
		}
	}
}

func numberedProductCode(code string, n int) string {
	if n == 1 {
		return code
	}
	suffix := fmt.Sprintf("-%d", n)
	if r := []rune(code); len(r) > domain.SAFTMaxProductCode-len(suffix) {
		code = string(r[:domain.SAFTMaxProductCode-len(suffix)])
	}
	return code + suffix
}

// issuedProduct is the name and type a code has on documents, "" when it is on none. Databases from before
// productCodeFor may hold several: the latest counts, as in the SAF-T product table. NC and ND repeat
// the original's line, so they say nothing new.
func issuedProduct(q rowQuerier, code string) (name, productType string, err error) {
	err = q.QueryRow(`SELECT l.product_description, l.product_type FROM invoice_lines l JOIN invoices i ON i.id = l.invoice_id
		WHERE l.product_code = ? AND i.document_type NOT IN ('NC', 'ND') ORDER BY l.rowid DESC LIMIT 1`, code).Scan(&name, &productType)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	return name, productType, err
}
