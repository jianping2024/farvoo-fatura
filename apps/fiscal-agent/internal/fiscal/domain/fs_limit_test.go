package domain

import "testing"

func TestApplyFSLimit(t *testing.T) {
	line := func(gross, rate string) SaleLine {
		return SaleLine{Quantity: "1", UnitPriceGross: gross, VATRate: rate, ProductType: "P"}
	}
	service := line("150.00", "0.23")
	service.ProductType = "S"
	discounted := line("1300.00", "0.23")
	discounted.LineBeforeDiscount, discounted.DiscountAmount = "1300.00", "70.00"
	const nif = "517535009"
	for _, tc := range []struct {
		name   string
		dt     DocumentType
		retail bool
		nif    string
		lines  []SaleLine
		want   DocumentType
	}{
		{"restaurant at 100 net", DocumentFS, false, "", []SaleLine{line("113.00", "0.13")}, DocumentFS},
		{"restaurant a cent over", DocumentFS, false, "", []SaleLine{line("113.01", "0.13")}, DocumentFT},
		{"mixed rates at 100 net", DocumentFS, false, "", []SaleLine{line("61.50", "0.23"), line("53.00", "0.06")}, DocumentFS},
		{"mixed rates over", DocumentFS, false, "", []SaleLine{line("61.50", "0.23"), line("53.02", "0.06")}, DocumentFT},
		{"retail at 1000 net", DocumentFS, true, "", []SaleLine{line("1230.00", "0.23")}, DocumentFS},
		{"retail a cent over", DocumentFS, true, "", []SaleLine{line("1230.01", "0.23")}, DocumentFT},
		{"retail discount counts", DocumentFS, true, "", []SaleLine{discounted}, DocumentFS},
		{"retail final consumer number", DocumentFS, true, "999999990", []SaleLine{line("500.00", "0.23")}, DocumentFS},
		{"retail buyer NIF at 100 net", DocumentFS, true, nif, []SaleLine{line("123.00", "0.23")}, DocumentFS},
		{"retail buyer NIF over", DocumentFS, true, nif, []SaleLine{line("123.01", "0.23")}, DocumentFT},
		{"retail with a service", DocumentFS, true, "", []SaleLine{line("10.00", "0.23"), service}, DocumentFT},
		{"ft stays", DocumentFT, true, "", []SaleLine{line("10.00", "0.23")}, DocumentFT},
		{"fr stays", DocumentFR, false, "", []SaleLine{line("2500.00", "0.23")}, DocumentFR},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ApplyFSLimit(tc.dt, SaleSnapshot{Lines: tc.lines, Customer: CustomerInput{TaxID: tc.nif}}, tc.retail)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("got %s want %s", got, tc.want)
			}
		})
	}
	if _, err := ApplyFSLimit(DocumentFS, SaleSnapshot{Lines: []SaleLine{line("x", "0.23")}}, false); err == nil {
		t.Fatal("a line without a price must be refused")
	}
}
