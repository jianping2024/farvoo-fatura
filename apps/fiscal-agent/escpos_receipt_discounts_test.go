package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"farvoo-fiscal-agent/internal/escposenc"
)

func couponBill(t *testing.T, jobType, locale string, discounts []receiptDiscount, extra map[string]any) []byte {
	t.Helper()
	p := map[string]any{
		"locale": locale, "display_name": "A-02",
		"subtotal": 79.80, "discounts": discounts, "amount_due": 57.85,
		"lines": []map[string]any{{"item_index": 1, "display_name": "Buffet", "qty": 4, "unit_price": 19.95}},
	}
	for k, v := range extra {
		p[k] = v
	}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return escposFromJob(printJob{Type: jobType, Payload: raw})
}

// assertInOrder: every row is on the ticket, one after the other.
func assertInOrder(t *testing.T, raw []byte, rows ...[]byte) {
	t.Helper()
	rest := raw
	for _, row := range rows {
		i := bytes.Index(rest, row)
		if i < 0 {
			t.Fatalf("missing or out of order: %q\nticket: %q", row, raw)
		}
		rest = rest[i+len(row):]
	}
}

func TestReceiptPrintsOriginalPriceDiscountsAndAmountDue(t *testing.T) {
	cases := []struct {
		locale, cash, buffet string
		original, subtotal   string
		due                  string
	}{
		{"zh", "€2.00 现金券", "免 1 位成人自助餐", "原价合计", "小计", "应付:57.85"},
		{"pt", "Cupão de €2.00", "Oferta de 1 buffet adulto", "Preço original", "Subtotal", "A pagar:57.85"},
		{"en", "€2.00 coupon", "1 adult buffet free", "Original price", "Subtotal", "Amount Due:57.85"},
	}
	for _, c := range cases {
		discounts := []receiptDiscount{{c.cash, 2}, {c.buffet, 19.95}}
		amounts := [][2]string{{c.original, "79.80"}, {c.subtotal, "79.80"}, {c.cash, "-2.00"}, {c.buffet, "-19.95"}}
		t.Run(c.locale+" printer text", func(t *testing.T) {
			withThermalConfig(t, "han_firmware")
			var rows [][]byte
			for _, a := range amounts {
				line := escposPadLine(a[0], a[1], escposWidth)
				if displayWidth(line) != escposWidth {
					t.Fatalf("row is %d columns, want %d: %q", displayWidth(line), escposWidth, line)
				}
				rows = append(rows, printerText(line, false, false))
			}
			rows = append(rows, printerText(c.due, false, true))
			for _, job := range []string{"pre_bill", "order_receipt"} {
				extra := map[string]any{}
				if job == "order_receipt" {
					extra["receipt_variant"] = "checkout_bill"
				}
				assertInOrder(t, couponBill(t, job, c.locale, discounts, extra), rows...)
			}
		})
		t.Run(c.locale+" bitmap", func(t *testing.T) {
			withThermalConfig(t, "bitmap")
			var rows [][]byte
			for _, a := range amounts {
				if escposenc.NeedsRaster(a[0]) {
					rows = append(rows, escposHanPadRow(a[0], a[1], bitmapTextDefaultFontPx, hanFontSmall, bitmapTextStyle{}))
				} else {
					rows = append(rows, escposenc.Windows1252(escposPadLine(a[0], a[1], escposWidth)))
				}
			}
			assertInOrder(t, couponBill(t, "pre_bill", c.locale, discounts, nil), rows...)
		})
	}
}

// printerText — the bytes of one line on the han_firmware path.
func printerText(s string, doubleW, doubleH bool) []byte {
	if escposenc.LinePathFor(s) == escposenc.PathHanFirmware {
		return escposenc.HanFirmwareLine(s, escposenc.FontASize(doubleW, doubleH))
	}
	return escposenc.Windows1252(s)
}

func TestReceiptAfterPaymentKeepsDiscounts(t *testing.T) {
	withThermalConfig(t, "")
	raw := couponBill(t, "order_receipt", "en", []receiptDiscount{{"€2.00 coupon", 2}, {"1 adult buffet free", 19.95}},
		map[string]any{"receipt_variant": "final", "amount_paid": 57.85, "payment_method": "CARD"})
	assertInOrder(t, raw,
		[]byte(escposPadLine("Original price", "79.80", escposWidth)),
		[]byte(escposPadLine("1 adult buffet free", "-19.95", escposWidth)),
		[]byte("Amount Due:57.85"), []byte("Amount Paid:57.85"), []byte("-CARD Payment:57.85"))
}

func TestReceiptLongDiscountLabelKeepsAmountOnItsRow(t *testing.T) {
	withThermalConfig(t, "")
	label := "Cupão de €20.00 (consumo mínimo €100.00)"
	raw := couponBill(t, "pre_bill", "pt", []receiptDiscount{{label + " válido ao jantar", 20}}, nil)
	assertInOrder(t, raw,
		escposenc.Windows1252(escposPadLine(label, "-20.00", escposWidth)+"\n"),
		escposenc.Windows1252("válido ao jantar\n"))
}

// A store may set Han far wider than two Font A columns; no part of the label may be cut.
func TestReceiptLongHanDiscountLabelIsNeverCut(t *testing.T) {
	const label, amount = "免费 招牌北京烤鸭配荷叶饼黄瓜条甜面酱家庭分享装 × 1", "-19.95"
	for _, fontPx := range []int{16, bitmapTextDefaultFontPx, 40} {
		w := newEscpos()
		w.textMode, w.hanFontPx = escposTextBitmap, fontPx
		rows := w.receiptLabelRows(label, amount)
		if len(rows) < 2 {
			t.Fatalf("%dpx: fixture too short to wrap: %q", fontPx, rows)
		}
		noSpaces := func(s string) string { return strings.ReplaceAll(s, " ", "") }
		if got := noSpaces(strings.Join(rows, "")); got != noSpaces(label) {
			t.Fatalf("%dpx: label lost text: %q", fontPx, got)
		}
		for _, row := range rows {
			if px := measureHanTextWidth(row, fontPx, false) + escposDisplayColToPx(1) + measureHanTextWidth(amount, fontPx, false); px > bitmapTextMaxWidthPx {
				t.Fatalf("%dpx: %q with the amount is %d dots wide, paper has %d", fontPx, row, px, bitmapTextMaxWidthPx)
			}
			if cols := displayWidth(row + " " + amount); cols > escposWidth {
				t.Fatalf("%dpx: %q with the amount is %d columns wide", fontPx, row, cols)
			}
		}
		w.writeReceiptDiscountLine(receiptDiscount{label, 19.95})
		if got := bytes.Count(w.content.Bytes(), []byte{0x1D, 0x76, 0x30, 0x00}); got > len(rows) {
			t.Fatalf("%dpx: %d images for %d rows", fontPx, got, len(rows))
		}
	}
}
