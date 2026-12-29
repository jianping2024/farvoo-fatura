package domain

import (
	"strings"

	"farvoo-fiscal-agent/internal/fiscal/compliance"
	"farvoo-fiscal-agent/internal/fiscal/refusal"

	"github.com/shopspring/decimal"
)

// TypedPayments is the ONLY step from what the cashier chose to payment rows. MIXED with the cash part
// typed becomes one row per method, as SAF-T wants it (Portaria 302/2016 4.1.4.20.6): the rest is
// Multibanco, like the restaurant's mixed payments. Without the cash part it stays one MIXED row.
func TypedPayments(method, total, cashPart string) ([]PaymentInput, error) {
	method = NormalizePaymentMethod(method)
	cashPart = strings.TrimSpace(cashPart)
	if method != PaymentMixed || cashPart == "" {
		return []PaymentInput{{Method: method, Amount: total}}, nil
	}
	cash, err := compliance.ParseDecimal(cashPart)
	if err != nil {
		return nil, refusal.New(refusal.CashPartInvalid, "cash_part: %v", err)
	}
	due, err := compliance.ParseDecimal(total)
	if err != nil {
		return nil, err
	}
	cash = cash.Round(2)
	if cash.IsNegative() || cash.GreaterThan(due) {
		return nil, refusal.New(refusal.CashPartInvalid, "cash_part %s is not within the total %s", cashPart, total)
	}
	var out []PaymentInput
	for _, p := range []struct {
		method string
		amount decimal.Decimal
	}{{PaymentCash, cash}, {PaymentMultibanco, due.Sub(cash)}} {
		if p.amount.IsPositive() {
			out = append(out, PaymentInput{Method: p.method, Amount: compliance.Money2(p.amount)})
		}
	}
	if len(out) == 0 {
		return []PaymentInput{{Method: method, Amount: total}}, nil
	}
	return out, nil
}
