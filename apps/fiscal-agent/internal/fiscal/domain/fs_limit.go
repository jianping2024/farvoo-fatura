package domain

import (
	"farvoo-fiscal-agent/internal/fiscal/ptnif"

	"github.com/shopspring/decimal"
)

// Ceilings of a fatura simplificada, CIVA art. 40 n.º 1. They are measured without IVA
// (Ofício-Circulado 30141/2013). Fixed by law, so not a store setting.
var (
	fsLimitRetailGoods = decimal.NewFromInt(1000) // a) goods sold by a retailer to a non-taxable person
	fsLimitOther       = decimal.NewFromInt(100)  // b) everything else
)

// ApplyFSLimit is the ONLY FS limit rule: an FS whose net total after discount is above its ceiling
// becomes FT. Other types are unchanged. A buyer who gave a NIF may be a taxable person, which a
// number does not tell, so the lower ceiling applies.
func ApplyFSLimit(docType DocumentType, sale SaleSnapshot, retail bool) (DocumentType, error) {
	if docType != DocumentFS {
		return docType, nil
	}
	_, total, err := SaleMoney(sale.Lines)
	if err != nil {
		return "", err
	}
	limit := fsLimitOther
	if retail && onlyGoods(sale.Lines) && !HasBuyerNIF(sale.Customer) {
		limit = fsLimitRetailGoods
	}
	if total.Net.GreaterThan(limit) {
		return DocumentFT, nil
	}
	return DocumentFS, nil
}

func onlyGoods(lines []SaleLine) bool {
	for _, l := range lines {
		if l.ProductType != "" && l.ProductType != ProductGoods { // empty is stored as P
			return false
		}
	}
	return true
}

// HasBuyerNIF is the ONLY test for an identified buyer: a NIF other than Consumidor Final.
func HasBuyerNIF(c CustomerInput) bool {
	return c.TaxID != "" && c.TaxID != ptnif.FinalConsumer
}
