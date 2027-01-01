package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var updateReceiptGolden = flag.Bool("update-receipt-golden", false, "rewrite testdata/receipts from the current output")

// Bills without `discounts` are what every store prints today: their bytes are pinned.
func TestReceiptWithoutDiscountsKeepsItsBytes(t *testing.T) {
	type payload = map[string]any
	lines := func(names ...string) []payload {
		prices := []float64{19.95, 39.90}
		out := make([]payload, len(names))
		for i, name := range names {
			out[i] = payload{"item_index": i + 1, "display_name": name, "qty": 2 - i, "unit_price": prices[i], "vat_rate": "13.00"}
		}
		return out
	}
	locales := []struct {
		locale, encoding string
		lines            []payload
	}{
		// zh on the firmware path: no raster, so the bytes are the same on every OS.
		{"zh", "han_firmware", lines("自助餐", "北京烤鸭")},
		{"pt", "", lines("Buffet adulto", "Pato à Pequim")},
		{"en", "", lines("Adult buffet", "Peking duck")},
	}
	variants := []struct {
		name, jobType string
		fields        payload
	}{
		{"pre_bill", "pre_bill", payload{"subtotal": 79.80, "amount_due": 79.80}},
		{"checkout_bill_staff_discount", "order_receipt", payload{"receipt_variant": "checkout_bill", "subtotal": 79.80, "amount_due": 71.82}},
		{"final", "order_receipt", payload{"receipt_variant": "final", "subtotal": 79.80, "amount_due": 79.80, "amount_paid": 71.82, "payment_method": "CARD"}},
		{"split_payment", "order_receipt", payload{"receipt_variant": "split_payment", "subtotal": 39.90, "amount_due": 39.90, "payer_name": "2", "amount_paid": 39.90}},
		{"lines_only", "order_receipt", payload{"receipt_variant": "checkout_bill"}},
		{"amount_only", "order_receipt", payload{"receipt_variant": "split_payment", "subtotal": 26.60, "amount_due": 26.60, "lines": nil}},
	}
	for _, loc := range locales {
		for _, v := range variants {
			name := v.name + "_" + loc.locale
			t.Run(name, func(t *testing.T) {
				withThermalConfig(t, loc.encoding)
				p := payload{
					"locale": loc.locale, "display_name": "A-02", "guest_count": 2, "lines": loc.lines,
					"order_time": "2026-12-31 20:05", "print_time": "2026-12-31 21:01",
				}
				for k, val := range v.fields {
					p[k] = val
				}
				raw, err := json.Marshal(p)
				if err != nil {
					t.Fatal(err)
				}
				got := escposFromJob(printJob{Type: v.jobType, Payload: raw})
				path := filepath.Join("testdata", "receipts", name+".bin")
				if *updateReceiptGolden {
					if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, got, 0o644); err != nil {
						t.Fatal(err)
					}
				}
				want, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(got, want) {
					t.Fatalf("receipt bytes changed\n got: %q\nwant: %q", got, want)
				}
			})
		}
	}
}
