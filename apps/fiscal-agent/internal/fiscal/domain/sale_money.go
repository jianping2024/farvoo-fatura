package domain

import (
	"farvoo-fiscal-agent/internal/fiscal/compliance"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
)

// SaleMoney is the ONLY pricing of sale lines: the FS €100 limit, manual entry and issuing share it.
func SaleMoney(lines []SaleLine) ([]compliance.LineMoney, compliance.DocumentMoney, error) {
	out := make([]compliance.LineMoney, 0, len(lines))
	for i, sl := range lines {
		m, err := compliance.PriceLine(compliance.LineInput{
			Quantity: sl.Quantity, UnitPriceGross: sl.UnitPriceGross,
			LineBeforeDiscount: sl.LineBeforeDiscount, DiscountAmount: sl.DiscountAmount, VATRate: sl.VATRate,
		})
		if err != nil {
			return nil, compliance.DocumentMoney{}, refusal.AtLine(i+1, err)
		}
		out = append(out, m)
	}
	return out, compliance.SumLines(out), nil
}
