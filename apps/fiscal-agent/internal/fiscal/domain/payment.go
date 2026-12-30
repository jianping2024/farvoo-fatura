package domain

import "strings"

const (
	PaymentCash       = "CASH"
	PaymentCard       = "CARD"
	PaymentMBWay      = "MBWAY"
	PaymentMultibanco = "MULTIBANCO"
	PaymentMixed      = "MIXED"
	PaymentOther      = "OTHER"
	PaymentAccount    = "ACCOUNT" // FT credit sale; does NOT settle at issue (RG later)
)

// knownPaymentMethods is the ONLY ordered schema list for payment_method codes.
// ACCOUNT sits immediately above OTHER (hang-account before catch-all).
var knownPaymentMethods = []string{
	PaymentCash,
	PaymentCard,
	PaymentMBWay,
	PaymentMultibanco,
	PaymentMixed,
	PaymentAccount,
	PaymentOther,
}

// IsSettlingPaymentMethod reports whether a payment counts toward settled-at-issue.
// ACCOUNT is hang-account only; real settlement is via later RG (or non-ACCOUNT at issue).
func IsSettlingPaymentMethod(m string) bool {
	return NormalizePaymentMethod(m) != PaymentAccount
}

// CanBeOnAccount is the ONLY rule for which sale may be left unpaid: an FT. An FS is paid at once and an
// FR is itself the receipt.
func CanBeOnAccount(dt DocumentType) bool { return dt == DocumentFT }

// KnownPaymentMethods returns schema-allowed payment_method codes (copy).
func KnownPaymentMethods() []string {
	out := make([]string, len(knownPaymentMethods))
	copy(out, knownPaymentMethods)
	return out
}

// NormalizePaymentMethod uppercases and defaults empty to CASH.
func NormalizePaymentMethod(m string) string {
	m = strings.ToUpper(strings.TrimSpace(m))
	if m == "" {
		return PaymentCash
	}
	return m
}

// IsKnownPaymentMethod reports schema-allowed payment_method values.
func IsKnownPaymentMethod(m string) bool {
	m = NormalizePaymentMethod(m)
	for _, k := range knownPaymentMethods {
		if m == k {
			return true
		}
	}
	return false
}
