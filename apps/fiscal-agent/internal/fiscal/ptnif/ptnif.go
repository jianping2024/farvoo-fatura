// Package ptnif is the ONLY Portuguese buyer NIF validator for Fiscal Agent (Mod-11).
package ptnif

import (
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"strings"
	"unicode"
)

// FinalConsumer is the AT Consumidor Final tax id (always accepted).
const FinalConsumer = "999999990"

// FinalConsumerName is the walk-in buyer name paired with FinalConsumer on sales invoices.
const FinalConsumerName = "Consumidor Final"

// Clean takes out the separators people type or paste (spaces, dots, hyphens) and nothing else: a letter
// or an extra digit means another number, often a foreign one, and must be refused, not cut off.
func Clean(raw string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '.' || r == '-' {
			return -1
		}
		return r
	}, raw)
}

func nineDigits(nif string) bool {
	return len(nif) == 9 && strings.Trim(nif, "0123456789") == ""
}

// Valid reports whether nif is 9 digits that pass Portuguese Mod-11 (or FinalConsumer).
// Empty is invalid here — callers treat empty as “use final consumer” separately.
func Valid(nif string) bool {
	if nif == FinalConsumer {
		return true
	}
	if !nineDigits(nif) || nif[0] == '0' {
		return false
	}
	sum := 0
	for i := 0; i < 8; i++ {
		sum += int(nif[i]-'0') * (9 - i)
	}
	expected := 11 - (sum % 11)
	if expected >= 10 {
		expected = 0
	}
	return int(nif[8]-'0') == expected
}

// NormalizeBuyer validates a non-empty buyer NIF.
// Returns canonical 9 digits or a clear error (Chinese).
func NormalizeBuyer(raw string) (string, error) {
	nif := Clean(raw)
	if nif == "" {
		return "", refusal.New(refusal.CustomerNIFInvalid, "购方 NIF 无效")
	}
	if !nineDigits(nif) {
		return "", refusal.New(refusal.CustomerNIFInvalid, "购方 NIF「%s」须为 9 位数字", strings.TrimSpace(raw))
	}
	if !Valid(nif) {
		return "", refusal.New(refusal.CustomerNIFInvalid, "购方 NIF「%s」校验位不正确；请核对号码", nif)
	}
	return nif, nil
}

// IsPerson reports a natural person's NIF (first digit 1 to 4); all others belong to entities.
func IsPerson(nif string) bool {
	return nif != "" && nif[0] >= '1' && nif[0] <= '4'
}

// IsNonResident reports the ranges given to buyers living or established abroad.
func IsNonResident(nif string) bool {
	for _, p := range []string{"45", "71", "78", "98"} {
		if strings.HasPrefix(nif, p) {
			return true
		}
	}
	return false
}
