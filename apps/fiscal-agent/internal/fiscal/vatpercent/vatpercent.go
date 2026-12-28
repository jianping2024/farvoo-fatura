// Package vatpercent is the ONLY percent IVA normalizer for Fiscal Agent.
package vatpercent

import (
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"fmt"
	"strconv"
	"strings"
)

// MainlandRates are the IVA rates of mainland Portugal (CIVA art. 18.º) plus 0% (exempt), the only
// ones issued: the QR has no field for another rate, and the islands would need another tax region.
var MainlandRates = []float64{0, 6, 13, 23}

// Normalize accepts percent IVA as humans type it and returns canonical "23.00".
// Examples: "23", "23.0", "23.00" → "23.00".
// Rejects any other rate, decimal rates like "0.23" and empty/non-numeric input.
func Normalize(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", refusal.New(refusal.VATRateInvalid, "IVA 税率不能为空；请填百分数，例如 23 或 23.00")
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return "", refusal.New(refusal.VATRateInvalid, "IVA 税率无效：「%s」；请填百分数，例如 23 或 23.00", raw)
	}
	for _, rate := range MainlandRates {
		if f == rate {
			return strconv.FormatFloat(f, 'f', 2, 64), nil
		}
	}
	return "", refusal.New(refusal.VATRateInvalid, "IVA rate %q is not a mainland rate (0, 6, 13 or 23)", raw)
}

// ToDecimal is the ONLY percent → stored decimal rate step ("23.00" → "0.23").
func ToDecimal(percent string) (string, error) {
	norm, err := Normalize(percent)
	if err != nil {
		return "", err
	}
	f, err := strconv.ParseFloat(norm, 64)
	if err != nil {
		return "", err
	}
	return strconv.FormatFloat(f/100, 'f', 2, 64), nil
}

// FromDecimal is the ONLY converter from a stored decimal rate ("0.23", invoice_lines.vat_rate)
// to canonical percent ("23.00"), the inverse of the percent → decimal step on issue.
func FromDecimal(rate string) (string, error) {
	f, err := strconv.ParseFloat(strings.TrimSpace(rate), 64)
	if err != nil || f < 0 || f > 1 {
		return "", fmt.Errorf("vatpercent: invalid decimal rate %q", rate)
	}
	return strconv.FormatFloat(f*100, 'f', 2, 64), nil
}
