package domain

import (
	"fmt"
	"strings"
)

// Barcode kinds. STANDARD is a GTIN (EAN-8, UPC-A, EAN-13, GTIN-14) and is what SAF-T
// ProductNumberCode reports; INTERNAL is the shop's own code and never leaves the shop.
const (
	BarcodeStandard = "STANDARD"
	BarcodeInternal = "INTERNAL"
)

// Reasons a barcode is refused.
const (
	BarcodeReasonInvalid    = "barcode_invalid"
	BarcodeReasonCheckDigit = "barcode_check_digit"
	BarcodeReasonInUse      = "barcode_in_use"
)

// BarcodeError names the refused barcode; for BarcodeReasonInUse also the product that holds it.
type BarcodeError struct {
	Reason      string
	Barcode     string
	ProductCode string
	ProductName string
}

func (e *BarcodeError) Error() string {
	if e.Reason == BarcodeReasonInUse {
		return fmt.Sprintf("%s: %s belongs to %s", e.Reason, e.Barcode, e.ProductCode)
	}
	return fmt.Sprintf("%s: %s", e.Reason, e.Barcode)
}

// Barcode is one validated product barcode.
type Barcode struct {
	Text      string // as printed
	LookupKey string
	Kind      string
}

// ParseBarcode is the ONLY barcode rule. A GTIN-length number must have a valid check digit, so a
// mistyped EAN is refused; internal=true says it is the shop's own number instead. GS1 ranges
// reserved for in-store use are always INTERNAL.
func ParseBarcode(raw string, internal bool) (Barcode, error) {
	text := strings.TrimSpace(raw)
	if text == "" || len(text) > SAFTMaxProductCode {
		return Barcode{}, &BarcodeError{Reason: BarcodeReasonInvalid, Barcode: text}
	}
	for i := 0; i < len(text); i++ {
		if text[i] < 0x20 || text[i] > 0x7e {
			return Barcode{}, &BarcodeError{Reason: BarcodeReasonInvalid, Barcode: text}
		}
	}
	b := Barcode{Text: text, LookupKey: BarcodeLookupKey(text), Kind: BarcodeInternal}
	if internal || !gtinLength(text) {
		return b, nil
	}
	if !gtinCheckDigitOK(text) {
		return Barcode{}, &BarcodeError{Reason: BarcodeReasonCheckDigit, Barcode: text}
	}
	if !gtinInStore(text) {
		b.Kind = BarcodeStandard
	}
	return b, nil
}

// BarcodeLookupKey is the ONLY key barcodes are compared by: a GTIN is padded to 14 digits, so a
// UPC-A and the EAN-13 a scanner reports for it are the same code. Anything else is compared as is.
func BarcodeLookupKey(text string) string {
	text = strings.TrimSpace(text)
	if gtinLength(text) && gtinCheckDigitOK(text) {
		return strings.Repeat("0", 14-len(text)) + text
	}
	return text
}

func gtinLength(s string) bool {
	switch len(s) {
	case 8, 12, 13, 14:
	default:
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func gtinCheckDigitOK(s string) bool {
	sum := 0
	for i := 0; i < len(s); i++ {
		d := int(s[i] - '0')
		if (len(s)-i)%2 == 0 { // every second digit from the right
			d *= 3
		}
		sum += d
	}
	return sum%10 == 0
}

// gtinInStore reports the GS1 restricted-circulation ranges: EAN-8 starting 0 or 2, and
// GS1 prefixes 020-029, 040-049 and 200-299 (scale labels included).
func gtinInStore(s string) bool {
	if len(s) == 8 {
		return s[0] == '0' || s[0] == '2'
	}
	p := (strings.Repeat("0", 14-len(s)) + s)[1:4]
	return p[0] == '2' || strings.HasPrefix(p, "02") || strings.HasPrefix(p, "04")
}
