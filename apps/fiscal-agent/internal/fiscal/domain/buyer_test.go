package domain

import "testing"

func TestBuyerName(t *testing.T) {
	for _, c := range []struct{ nif, name, want string }{
		{"", "", "Consumidor Final"},
		{"999999990", " ", "Consumidor Final"},
		{"", "Maria Costa", "Maria Costa"},
		{"517535009", "", "517535009"},
		{"517535009", "Consumidor Final", "517535009"},
		{"517535009", " consumidor final ", "517535009"},
		{"517535009", " Farvoo Lda ", "Farvoo Lda"},
	} {
		if got := BuyerName(c.nif, c.name); got != c.want {
			t.Errorf("BuyerName(%q, %q) = %q, want %q", c.nif, c.name, got, c.want)
		}
	}
}

func TestApplyBuyer(t *testing.T) {
	for _, c := range []struct{ nif, name, wantNIF, wantName string }{
		{"", "", "999999990", "Consumidor Final"},
		{"999999990", "", "999999990", "Consumidor Final"},
		{"517 535 009", "Consumidor Final", "517535009", "517535009"},
	} {
		var s SaleSnapshot
		if err := ApplyBuyer(&s, Buyer{NIF: c.nif, Name: c.name}); err != nil {
			t.Fatal(err)
		}
		if s.Customer.TaxID != c.wantNIF || s.Customer.CompanyName != c.wantName {
			t.Errorf("ApplyBuyer(%q, %q) = %+v", c.nif, c.name, s.Customer)
		}
	}
	if err := ApplyBuyer(&SaleSnapshot{}, Buyer{NIF: "517535008"}); err == nil {
		t.Error("bad check digit must be refused")
	}
}

func TestForeignCompanyAddress(t *testing.T) {
	c := CustomerInput{TaxID: "980000009", CompanyName: "Cliente SL", AddressDetail: "Calle 1", City: "Madrid", PostalCode: "28001"}
	if BuyerDetailsMissing(DocumentFT, c, false) != nil {
		t.Error("a non-resident has no Portuguese postal code")
	}
	c.TaxID = "509442013"
	if BuyerDetailsMissing(DocumentFT, c, false) == nil {
		t.Error("a Portuguese company needs a Portuguese postal code")
	}
}
