package main

import (
	"bytes"
	"strings"
	"testing"

	"farvoo-fiscal-agent/internal/escposenc"
)

// assertAccentsInFirmwareFont — pt accents ride WPC1252 Font A: no GS v 0, no UTF-8 on the wire.
func assertAccentsInFirmwareFont(t *testing.T, raw []byte, words ...string) {
	t.Helper()
	if bytes.Contains(raw, []byte{0x1D, 0x76, 0x30}) {
		t.Fatal("pt accents must not raster (GS v 0)")
	}
	for _, w := range words {
		if !bytes.Contains(raw, escposenc.Windows1252(w)) {
			t.Fatalf("missing Windows-1252 %q", w)
		}
		if bytes.Contains(raw, []byte(w)) {
			t.Fatalf("raw UTF-8 %q on wire", w)
		}
	}
}

func TestEncodeWindows1252Portuguese(t *testing.T) {
	raw := encodeWindows1252("ção")
	if len(raw) != 3 || raw[0] != 0xe7 || raw[1] != 0xe3 || raw[2] != 0x6f {
		t.Fatalf("Windows-1252 encoding: got % x", raw)
	}
}

func TestPureLatinTicketsStayFontA(t *testing.T) {
	withThermalConfig(t, "")

	// Station slip: PT accents + Chinese restaurant_name (not printed) → zero GS v 0.
	station := buildStationTicket(jobPayload{
		Locale:               "pt",
		RestaurantName:       "川味",
		TableDisplayName:     "16A",
		StationDisplayNamePt: "Bar",
		Lines: []jobLine{
			{ItemCode: "101", ItemName: "Água 500ml", Note: "Observação", Qty: 1},
		},
	})
	assertAccentsInFirmwareFont(t, station, "Água 500ml", "Observação")
	if !bytes.Contains(station, []byte("Mesa 16A")) {
		t.Fatal("missing Mesa 16A in station slip")
	}

	// Receipt: PT accents + split placeholder payer + Chinese restaurant_name → zero GS v 0.
	receipt := buildOrderReceipt(jobPayload{
		Locale:           "pt",
		RestaurantName:   "川味餐厅",
		TableDisplayName: "05",
		PayerName:        "客人 2",
		Lines: []jobLine{
			{DisplayName: "Ice Tea de Limão", Qty: 1, UnitPrice: 2.5},
		},
	}, printTicketLabels("pt"), true, "split_payment")
	assertAccentsInFirmwareFont(t, receipt, "Ice Tea de Limão")
	if !bytes.Contains(receipt, []byte("Mesa 05")) || !bytes.Contains(receipt, []byte("Conv.:2")) {
		t.Fatal("missing Mesa 05 or Conv.:2 in receipt")
	}

	// Connection test: PT IMPRESSÃO fits WPC1252 → zero GS v 0.
	conn := buildConnectionTest(jobPayload{Locale: "pt", RestaurantName: "Mesa Lisboa"}, printTicketLabels("pt"))
	assertAccentsInFirmwareFont(t, conn, "TESTE IMPRESSÃO")
	if !bytes.Contains(conn, []byte("Mesa Lisboa")) {
		t.Fatal("missing Mesa Lisboa in connection test")
	}
}

func TestHanTableNameRendersOnLatinOnlyTickets(t *testing.T) {
	withThermalConfig(t, "")

	// Regression: Bar station slip with PT locale + Latin-only drinks + Chinese table name.
	// Previously stationTicketNeedsBitmap ignored TableDisplayName, flipping the whole ticket to
	// Latin mode and silently dropping the Chinese table name via Windows1252.
	station := buildStationTicket(jobPayload{
		Locale:               "pt",
		TableDisplayName:     "外卖1",
		StationDisplayNamePt: "Bar",
		OrderTime:            "2026-12-12 20:00",
		Lines: []jobLine{
			{ItemCode: "101", ItemName: "Coca-Cola 330ml", Qty: 1},
			{ItemCode: "103", ItemName: "Ice Tea de Limão 330ml", Qty: 1},
		},
	})
	if got := bytes.Count(station, gsV0); got != 1 {
		t.Fatalf("bar slip with Han table name must rasterize only the table row: got %d GS v 0, want 1", got)
	}
	if !bytes.Contains(station, escposenc.Windows1252("Ice Tea de Limão 330ml")) {
		t.Fatal("Latin drink line must stay on WPC1252 Font A")
	}

	// Open-table slip (no dish lines) with Chinese table name.
	openSlip := buildOpenTableSlip(jobPayload{
		Locale:           "pt",
		TableDisplayName: "包厢1",
		AdultCount:       2,
		ChildCount:       1,
		OrderTime:        "2026-12-12 20:00",
	})
	if got := bytes.Count(openSlip, gsV0); got != 1 {
		t.Fatalf("open_table slip with Han table name: got %d GS v 0, want 1", got)
	}

	// Pre-bill / receipt with Latin-only dishes + Chinese table name.
	receipt := buildOrderReceipt(jobPayload{
		Locale:           "pt",
		TableDisplayName: "Takeaway外卖1",
		Lines: []jobLine{
			{DisplayName: "Coca-Cola 330ml", Qty: 1, UnitPrice: 2.0},
		},
	}, printTicketLabels("pt"), false, "pre_bill")
	if got := bytes.Count(receipt, gsV0); got != 1 {
		t.Fatalf("pre_bill with Han table name must rasterize only the table row: got %d GS v 0, want 1", got)
	}
	if !bytes.Contains(receipt, escposenc.Windows1252("Coca-Cola 330ml")) {
		t.Fatal("receipt Latin dish must stay on WPC1252 Font A")
	}
}

func TestHanTableNameUsesHanFirmwareWhenConfigured(t *testing.T) {
	withThermalConfig(t, "han_firmware")
	station := buildStationTicket(jobPayload{
		Locale:               "pt",
		TableDisplayName:     "外卖1",
		StationDisplayNamePt: "Bar",
		OrderTime:            "2026-12-12 20:00",
		Lines: []jobLine{
			{ItemCode: "101", ItemName: "Coca-Cola 330ml", Qty: 1},
		},
	})
	if bytes.Contains(station, gsV0) {
		t.Fatal("han_firmware must not rasterize Han table name")
	}
	if !bytes.Contains(station, []byte{0x1C, 0x26}) {
		t.Fatal("han_firmware must emit FS & for Han table name even on Latin-only dishes")
	}
}

func TestFormatSplitPayerForReceipt(t *testing.T) {
	if got := formatSplitPayerForReceipt("客人 2"); got != "2" {
		t.Fatalf("客人 2: got %q", got)
	}
	if got := formatSplitPayerForReceipt("Guest 3"); got != "3" {
		t.Fatalf("Guest 3: got %q", got)
	}
	if got := formatSplitPayerForReceipt("Maria"); got != "Maria" {
		t.Fatalf("custom name: got %q", got)
	}
}

func TestEncodeWindows1252OmitsUnmappable(t *testing.T) {
	raw := encodeWindows1252("客人")
	if strings.Contains(string(raw), "?") {
		t.Fatalf("must not emit question marks, got %q", raw)
	}
}
