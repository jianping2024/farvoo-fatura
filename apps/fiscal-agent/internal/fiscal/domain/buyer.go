package domain

import (
	"fmt"
	"strings"

	"farvoo-fiscal-agent/internal/fiscal/ptnif"
)

// BuyerName is the ONLY default for a buyer name. "Consumidor Final" names the walk-in buyer
// only: next to a real NIF it counts as no name, and a buyer without a name is shown by the NIF.
// A name given without a NIF is kept (so an FT issued from a non-VAT GR still matches it).
func BuyerName(taxID, name string) string {
	taxID, name = strings.TrimSpace(taxID), strings.TrimSpace(name)
	if taxID == "" || taxID == ptnif.FinalConsumer {
		if name == "" {
			return ptnif.FinalConsumerName
		}
		return name
	}
	if name == "" || strings.EqualFold(name, ptnif.FinalConsumerName) {
		return taxID
	}
	return name
}

// ApplyBuyer is the ONLY writer of the sale customer from a typed NIF + name.
// Empty nif becomes the final-consumer tax id; the name follows BuyerName.
func ApplyBuyer(sale *SaleSnapshot, nif, name string) error {
	if sale == nil {
		return fmt.Errorf("sale required")
	}
	taxID := ptnif.FinalConsumer
	if nif = strings.TrimSpace(nif); nif != "" {
		norm, err := ptnif.NormalizeBuyer(nif)
		if err != nil {
			return err
		}
		taxID = norm
	}
	sale.Customer = CustomerInput{TaxID: taxID, CompanyName: BuyerName(taxID, name), Country: "PT"}
	return nil
}
