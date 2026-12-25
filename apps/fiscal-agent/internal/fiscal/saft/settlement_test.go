package saft

import (
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/store"
)

// Expected values worked out by hand: round(list ÷ (1+rate)) − round(paid ÷ (1+rate)).
func TestSettlementAmountWithoutVAT(t *testing.T) {
	cases := []struct{ name, discount, paid, paidNet, rate, want string }{
		{"6%", "0.50", "4.50", "4.25", "0.06", "0.47"},    // 4.72 − 4.25
		{"13%", "2.00", "20.00", "17.70", "0.13", "1.77"}, // 19.47 − 17.70
		{"23%", "1.23", "11.07", "9.00", "0.23", "1.00"},  // 10.00 − 9.00
		{"exempt", "2.00", "8.00", "8.00", "0", "2.00"},
		{"dish free of charge", "10.00", "0.00", "0.00", "0.23", "8.13"},
		{"no discount", "0.00", "20.00", "17.70", "0.13", ""},
		{"below a cent without VAT", "0.01", "0.08", "0.07", "0.23", ""}, // 0.09 ÷ 1.23 = 0.07
	}
	for _, c := range cases {
		got := settlementAmount(store.SAFTLine{DiscountAmount: c.discount, LineGross: c.paid, LineNet: c.paidNet, VATRate: c.rate})
		if got != c.want {
			t.Errorf("%s: %q want %q", c.name, got, c.want)
		}
	}
}
