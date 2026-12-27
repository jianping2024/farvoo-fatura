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
		if err := ApplyBuyer(&s, c.nif, c.name); err != nil {
			t.Fatal(err)
		}
		if s.Customer.TaxID != c.wantNIF || s.Customer.CompanyName != c.wantName {
			t.Errorf("ApplyBuyer(%q, %q) = %+v", c.nif, c.name, s.Customer)
		}
	}
	if err := ApplyBuyer(&SaleSnapshot{}, "517535008", ""); err == nil {
		t.Error("bad check digit must be refused")
	}
}
