package print

import (
	"strings"
	"testing"
)

// The discount label follows the receipt language; a line without a discount prints as one row.
func TestRenderDiscountLineByLocale(t *testing.T) {
	for locale, label := range map[string]string{"pt-PT": "Desconto", "en": "Discount"} {
		p := &Payload{Locale: locale, DocumentType: "FT", Lines: []LineBlock{
			{DisplayName: "Menu", Quantity: "1", UnitPriceGross: "50.00", VATRate: "0.13", LineBeforeDiscount: "50.00", DiscountAmount: "5.00", LineGross: "45.00"},
			{DisplayName: "Agua", Quantity: "1", UnitPriceGross: "2.00", VATRate: "0.23", LineGross: "2.00"},
		}}
		got := string(RenderESCPOS(p))
		if strings.Count(got, label) != 1 || !strings.Contains(got, "-5.00") {
			t.Errorf("%s: %q", locale, got)
		}
	}
}
