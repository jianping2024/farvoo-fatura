package compliance

import (
	"fmt"

	"github.com/shopspring/decimal"
)

// MustDecimal parses a decimal string; panics only in tests — production uses ParseDecimal.
func ParseDecimal(s string) (decimal.Decimal, error) {
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero, fmt.Errorf("compliance: invalid decimal %q: %w", s, err)
	}
	return d, nil
}

// Money2 formats with exactly two decimal places (GrossTotal / Hash / QR).
func Money2(d decimal.Decimal) string {
	return d.StringFixed(2)
}

// UnitPriceDecimals is the precision of the net unit price (SAF-T UnitPrice). Line and document
// amounts stay 2dp; a finer unit price keeps Quantity × UnitPrice within rounding of the line net.
const UnitPriceDecimals = 6

// SplitGross splits a tax-inclusive gross amount into 2dp net + tax (tax = gross - net).
// Single source of truth for FT/FS/FR/NC/ND so lineNet + lineTax always equals lineGross.
func SplitGross(gross, vatRate string) (lineGross, lineNet, lineTax string, err error) {
	g, err := ParseDecimal(gross)
	if err != nil {
		return "", "", "", err
	}
	rate, err := ParseDecimal(vatRate)
	if err != nil {
		return "", "", "", err
	}
	lg, ln, lt := splitGrossDec(g, rate)
	return Money2(lg), Money2(ln), Money2(lt), nil
}

func splitGrossDec(gross, vatRate decimal.Decimal) (lineGross, lineNet, lineTax decimal.Decimal) {
	g := gross.Round(2)
	onePlus := decimal.NewFromInt(1).Add(vatRate)
	net := g.Div(onePlus).Round(2)
	tax := g.Sub(net).Round(2)
	return g, net, tax
}

// LineFromGross splits a gross line amount into net + tax given VAT rate (e.g. "0.23").
func LineFromGross(qty, unitGross, vatRate string) (lineGross, lineNet, lineTax, unitNet string, err error) {
	q, err := ParseDecimal(qty)
	if err != nil {
		return "", "", "", "", err
	}
	ug, err := ParseDecimal(unitGross)
	if err != nil {
		return "", "", "", "", err
	}
	rate, err := ParseDecimal(vatRate)
	if err != nil {
		return "", "", "", "", err
	}
	gross, net, tax := splitGrossDec(q.Mul(ug), rate)
	onePlus := decimal.NewFromInt(1).Add(rate)
	un := ug.Div(onePlus)
	return Money2(gross), Money2(net), Money2(tax), un.StringFixed(UnitPriceDecimals), nil
}

// TaxCodeForRate maps mainland PT VAT rate to SAF-T tax code.
func TaxCodeForRate(vatRate string) string {
	switch vatRate {
	case "0.06":
		return "RED"
	case "0.13":
		return "INT"
	case "0.23":
		return "NOR"
	case "0", "0.00":
		return "ISE"
	default:
		return "NOR"
	}
}
