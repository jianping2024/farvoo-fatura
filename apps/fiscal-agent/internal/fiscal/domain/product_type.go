package domain

import (
	"strings"

	"farvoo-fiscal-agent/internal/fiscal/refusal"
)

// SAF-T ProductType values this program issues.
const (
	ProductGoods   = "P"
	ProductService = "S"
)

// ParseProductType is the ONLY check of a chosen product type; empty means goods.
func ParseProductType(v string) (string, error) {
	switch v = strings.TrimSpace(v); v {
	case "", ProductGoods:
		return ProductGoods, nil
	case ProductService:
		return ProductService, nil
	}
	return "", refusal.New(refusal.ProductTypeInvalid, "product_type must be P or S, got %q", v)
}
