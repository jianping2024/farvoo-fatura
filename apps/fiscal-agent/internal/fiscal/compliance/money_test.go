package compliance_test

import (
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/compliance"

	"github.com/shopspring/decimal"
)

func TestPriceLine(t *testing.T) {
	cases := []struct {
		name                                          string
		in                                            compliance.LineInput
		before, discount, gross, net, tax, unitNetStr string
	}{
		{"unit price only", compliance.LineInput{Quantity: "3", UnitPriceGross: "0.85", VATRate: "0.13"},
			"2.55", "0.00", "2.55", "2.26", "0.29", "0.752212"},
		{"third of a dish keeps the collected cents", compliance.LineInput{Quantity: "0.3333", UnitPriceGross: "10.00", LineBeforeDiscount: "3.34", DiscountAmount: "0.00", VATRate: "0.23"},
			"3.34", "0.00", "3.34", "2.72", "0.62", "8.147156"},
		{"10% off", compliance.LineInput{Quantity: "1", UnitPriceGross: "50.00", LineBeforeDiscount: "50.00", DiscountAmount: "5.00", VATRate: "0.13"},
			"50.00", "5.00", "45.00", "39.82", "5.18", "39.823009"},
		{"discount on a unit price line", compliance.LineInput{Quantity: "2", UnitPriceGross: "10.00", DiscountAmount: "2.00", VATRate: "0.06"},
			"20.00", "2.00", "18.00", "16.98", "1.02", "8.490566"},
		{"zero rate", compliance.LineInput{Quantity: "1", UnitPriceGross: "10.00", VATRate: "0"},
			"10.00", "0.00", "10.00", "10.00", "0.00", "10.000000"},
	}
	for _, c := range cases {
		m, err := compliance.PriceLine(c.in)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got := []string{compliance.Money2(m.BeforeDiscount), compliance.Money2(m.Discount), compliance.Money2(m.Gross),
			compliance.Money2(m.Net), compliance.Money2(m.Tax), m.UnitNet}
		want := []string{c.before, c.discount, c.gross, c.net, c.tax, c.unitNetStr}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s: got %v want %v", c.name, got, want)
			}
		}
	}
}

func TestPriceLineRejectsBadInput(t *testing.T) {
	ok := compliance.LineInput{Quantity: "1", UnitPriceGross: "10.00", LineBeforeDiscount: "10.00", DiscountAmount: "1.00", VATRate: "0.23"}
	for name, change := range map[string]func(*compliance.LineInput){
		"zero quantity":           func(l *compliance.LineInput) { l.Quantity = "0" },
		"negative quantity":       func(l *compliance.LineInput) { l.Quantity = "-1" },
		"negative price":          func(l *compliance.LineInput) { l.UnitPriceGross = "-1" },
		"negative before":         func(l *compliance.LineInput) { l.LineBeforeDiscount = "-1" },
		"negative discount":       func(l *compliance.LineInput) { l.DiscountAmount = "-0.01" },
		"discount above the line": func(l *compliance.LineInput) { l.DiscountAmount = "10.01" },
		"sub-cent discount":       func(l *compliance.LineInput) { l.DiscountAmount = "0.005" },
		"sub-cent before":         func(l *compliance.LineInput) { l.LineBeforeDiscount = "9.995" },
		"rate as percent":         func(l *compliance.LineInput) { l.VATRate = "23" },
		"not a number":            func(l *compliance.LineInput) { l.Quantity = "x" },
	} {
		in := ok
		change(&in)
		if m, err := compliance.PriceLine(in); err == nil {
			t.Fatalf("%s accepted: %+v", name, m)
		}
	}
}

func TestSumLinesBucketsByRateAscending(t *testing.T) {
	var lines []compliance.LineMoney
	for _, in := range []compliance.LineInput{
		{Quantity: "1", UnitPriceGross: "12.30", VATRate: "0.23"},
		{Quantity: "1", UnitPriceGross: "10.60", VATRate: "0.06"},
		{Quantity: "1", UnitPriceGross: "11.30", DiscountAmount: "1.13", VATRate: "0.13"},
		{Quantity: "2", UnitPriceGross: "0.85", VATRate: "0.23"},
	} {
		m, err := compliance.PriceLine(in)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, m)
	}
	tot := compliance.SumLines(lines)
	if g, n, x := compliance.Money2(tot.Gross), compliance.Money2(tot.Net), compliance.Money2(tot.Tax); g != "34.77" || n != "30.38" || x != "4.39" {
		t.Fatalf("totals %s %s %s", g, n, x)
	}
	want := []compliance.TaxBucket{
		{Rate: "0.06", TaxBase: "10.00", TaxAmount: "0.60"},
		{Rate: "0.13", TaxBase: "9.00", TaxAmount: "1.17"},
		{Rate: "0.23", TaxBase: "11.38", TaxAmount: "2.62"},
	}
	if len(tot.Buckets) != len(want) {
		t.Fatalf("buckets %+v", tot.Buckets)
	}
	for i := range want {
		if tot.Buckets[i] != want[i] {
			t.Fatalf("bucket %d = %+v want %+v", i, tot.Buckets[i], want[i])
		}
	}
}

func TestFormatQuantity(t *testing.T) {
	for in, want := range map[string]string{"1": "1.00", "2.5": "2.50", "0.3333": "0.3333", "0.3330": "0.333", "10": "10.00", "1.0000": "1.00"} {
		if got := compliance.FormatQuantity(decimal.RequireFromString(in)); got != want {
			t.Fatalf("%s → %s want %s", in, got, want)
		}
	}
}
