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

// Unknown is what SAF-T wants where a buyer's address part is not known.
const Unknown = "Desconhecido"

// Buyer is the customer as typed on a sale.
type Buyer struct {
	NIF, Name string
	Address   Address
	Business  bool // a personal NIF used for business
}

// ApplyBuyer is the ONLY writer of the sale customer. Empty NIF becomes the final-consumer tax id;
// the name follows BuyerName.
func ApplyBuyer(sale *SaleSnapshot, b Buyer) error {
	if sale == nil {
		return fmt.Errorf("sale required")
	}
	taxID := ptnif.FinalConsumer
	if nif := strings.TrimSpace(b.NIF); nif != "" {
		norm, err := ptnif.NormalizeBuyer(nif)
		if err != nil {
			return err
		}
		taxID = norm
	}
	a := b.Address.Normalize()
	sale.Customer = CustomerInput{TaxID: taxID, CompanyName: BuyerName(taxID, b.Name), Country: a.Country,
		AddressDetail: a.Detail, City: a.City, PostalCode: a.PostalCode}
	sale.SetBuyerBusiness(b.Business)
	return nil
}

// Address is the buyer's address; parts that are not known are empty.
func (c CustomerInput) Address() Address {
	known := func(v string) string {
		if v == Unknown {
			return ""
		}
		return v
	}
	return Address{Detail: known(c.AddressDetail), City: known(c.City), PostalCode: known(c.PostalCode), Country: c.Country}.Normalize()
}

// metaBuyerBusiness marks, in SaleSnapshot.DisplayMeta, a personal NIF used for business.
const metaBuyerBusiness = "buyer_business"

// SetBuyerBusiness records whether the buyer said the purchase is for business.
func (s *SaleSnapshot) SetBuyerBusiness(on bool) {
	if !on {
		delete(s.DisplayMeta, metaBuyerBusiness)
		return
	}
	if s.DisplayMeta == nil {
		s.DisplayMeta = map[string]string{}
	}
	s.DisplayMeta[metaBuyerBusiness] = "yes"
}

// BuyerIsBusiness reads what SetBuyerBusiness recorded.
func BuyerIsBusiness(displayMeta map[string]string) bool { return displayMeta[metaBuyerBusiness] != "" }

// BuyerDetailsMissing is the ONLY test for an FT or FR to a taxable person without the full name or address
// (CIVA art. 36 n.5 a); it names what is missing: name, detail, city, postal_code. A company NIF says so
// itself; with a personal NIF only the buyer can say it, hence business. A simplified invoice needs the NIF
// alone (art. 40 n.2 d). It is a reminder and never stops a sale: customers often give nothing but the NIF.
func BuyerDetailsMissing(docType DocumentType, c CustomerInput, business bool) []string {
	if docType != DocumentFT && docType != DocumentFR || !HasBuyerNIF(c) || !business && ptnif.IsPerson(c.TaxID) {
		return nil
	}
	var missing []string
	if BuyerName(c.TaxID, c.CompanyName) == c.TaxID {
		missing = append(missing, "name")
	}
	return append(missing, c.AddressMissing()...)
}

// AddressMissing names the parts a full address lacks: detail, city, postal_code.
func (c CustomerInput) AddressMissing() []string {
	var missing []string
	a := c.Address()
	if a.Detail == "" {
		missing = append(missing, "detail")
	}
	if a.City == "" {
		missing = append(missing, "city")
	}
	// A foreign address has no Portuguese postal code.
	if a.PostalCode == "" || !ptnif.IsNonResident(c.TaxID) && !ptPostalCode.MatchString(a.PostalCode) {
		missing = append(missing, "postal_code")
	}
	return missing
}
