package domain

import (
	"fmt"
	"strings"

	"farvoo-fiscal-agent/internal/fiscal/ptnif"
)

// ApplyBuyer is the ONLY writer of the sale customer from a typed NIF + name.
// Empty nif stays the final-consumer tax id; a supplied name is kept (so an FT issued from a
// non-VAT GR still matches that recipient); an empty name becomes Consumidor Final.
func ApplyBuyer(sale *SaleSnapshot, nif, name string) error {
	if sale == nil {
		return fmt.Errorf("sale required")
	}
	nif, name = strings.TrimSpace(nif), strings.TrimSpace(name)
	if nif == "" {
		if name == "" {
			name = ptnif.FinalConsumerName
		}
		sale.Customer = CustomerInput{TaxID: ptnif.FinalConsumer, CompanyName: name, Country: "PT"}
		return nil
	}
	norm, err := ptnif.NormalizeBuyer(nif)
	if err != nil {
		return err
	}
	if name == "" {
		name = norm
	}
	sale.Customer = CustomerInput{TaxID: norm, CompanyName: name, Country: "PT"}
	return nil
}
