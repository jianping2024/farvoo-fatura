package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestParseBarcode(t *testing.T) {
	for _, c := range []struct {
		name, raw    string
		internal     bool
		kind, reason string
		key          string
	}{
		{"EAN-13", " 5601234567892 ", false, BarcodeStandard, "", "05601234567892"},
		{"UPC-A", "036000291452", false, BarcodeStandard, "", "00036000291452"},
		{"the same UPC-A as EAN-13", "0036000291452", false, BarcodeStandard, "", "00036000291452"},
		{"EAN-8", "96385074", false, BarcodeStandard, "", "00000096385074"},
		{"GTIN-14 case", "15601234567899", false, BarcodeStandard, "", "15601234567899"},
		{"scale label", "2012345000001", false, BarcodeInternal, "", "02012345000001"},
		{"in-store EAN-8", "20000004", false, BarcodeInternal, "", "00000020000004"},
		{"mistyped EAN", "5601234567893", false, "", BarcodeReasonCheckDigit, ""},
		{"own 13 digits", "5601234567893", true, BarcodeInternal, "", "5601234567893"},
		{"own code", "CHA-01", false, BarcodeInternal, "", "CHA-01"},
		{"own short number", "0042", false, BarcodeInternal, "", "0042"},
		{"empty", "  ", false, "", BarcodeReasonInvalid, ""},
		{"Chinese", "茶01", false, "", BarcodeReasonInvalid, ""},
		{"scanner control character", "ab\tcd", false, "", BarcodeReasonInvalid, ""},
		{"too long", strings.Repeat("A", 61), false, "", BarcodeReasonInvalid, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			b, err := ParseBarcode(c.raw, c.internal)
			var be *BarcodeError
			if c.reason != "" {
				if !errors.As(err, &be) || be.Reason != c.reason {
					t.Fatalf("err %v, want %s", err, c.reason)
				}
				return
			}
			if err != nil || b.Kind != c.kind || b.LookupKey != c.key || b.Text != strings.TrimSpace(c.raw) {
				t.Fatalf("got %+v err %v", b, err)
			}
		})
	}
}
