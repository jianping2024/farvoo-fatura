package service

import (
	"errors"

	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// completeBuyer takes a name or address nobody gave from the customer list.
func (s *FiscalService) completeBuyer(docType domain.DocumentType, snap *domain.SaleSnapshot) error {
	c := &snap.Customer
	if len(domain.BuyerDetailsMissing(docType, *c, domain.BuyerIsBusiness(snap.DisplayMeta))) == 0 {
		return nil
	}
	known, err := s.db.GetCustomerByTaxID(c.TaxID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if domain.BuyerName(c.TaxID, c.CompanyName) == c.TaxID {
		c.CompanyName = known.CompanyName
	}
	if c.Address().IsZero() {
		c.AddressDetail, c.City, c.PostalCode, c.Country = known.AddressDetail, known.City, known.PostalCode, known.Country
	}
	return nil
}
