// Package vatpercent is the ONLY percent IVA normalizer for Fiscal Agent.
package vatpercent

import (
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"fmt"
	"strconv"
	"strings"
)

// Normalize accepts percent IVA as humans type it and returns canonical "23.00".
// Examples: "23", "23.0", "23.00" → "23.00".
// Rejects decimal rates like "0.23" and empty/non-numeric input.
func Normalize(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", refusal.New(refusal.VATRateInvalid, "IVA 税率不能为空；请填百分数，例如 23 或 23.00")
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return "", refusal.New(refusal.VATRateInvalid, "IVA 税率无效：「%s」；请填百分数，例如 23 或 23.00", raw)
	}
	if f < 0 || f > 100 {
		return "", refusal.New(refusal.VATRateInvalid, "IVA 税率无效：「%s」；须在 0～100 之间", raw)
	}
	// Decimal rate mistaken for percent (e.g. 0.23 meaning 23%).
	if f > 0 && f < 1 {
		return "", refusal.New(refusal.VATRateInvalid, "IVA 税率「%s」像是小数税率；请填百分数，例如 23 或 23.00（不要填 0.23）", raw)
	}
	return strconv.FormatFloat(f, 'f', 2, 64), nil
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
	// A fractional percent (6.50) has no two-decimal rate; rounding it would change the tax.
	rate := strconv.FormatFloat(f/100, 'f', 2, 64)
	if back, err := FromDecimal(rate); err != nil || back != norm {
		return "", refusal.New(refusal.VATRateInvalid, "IVA 税率「%s」必须是整数百分数，例如 13 或 23.00", percent)
	}
	return rate, nil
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
