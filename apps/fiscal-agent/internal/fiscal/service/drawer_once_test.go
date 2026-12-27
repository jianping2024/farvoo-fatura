package service_test

import (
	"bytes"
	"context"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/billsync"
	"farvoo-fiscal-agent/internal/fiscal/catalog"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	fiscalprint "farvoo-fiscal-agent/internal/fiscal/print"
	"farvoo-fiscal-agent/internal/fiscal/worker"
)

// Farvoo opens the drawer when it collects, so its invoices print without a kick. A cash invoice
// issued on this PC has no other opener and still kicks. Checked on the bytes sent to the printer.
func TestDrawerOpensOncePerCollection(t *testing.T) {
	db, svc := seedService(t)
	var sent [][]byte
	w := &worker.Worker{
		DB: db, StoreID: "store-demo-001",
		StationPrintersFn: func() map[string]string { return map[string]string{"st-uat": "tcp:test"} },
		PrintBytesFn: func(_ string, data []byte) error {
			sent = append(sent, data)
			return nil
		},
	}
	kicks := func(label string) int {
		t.Helper()
		sent = nil
		if ran, err := w.RunOnce(context.Background()); err != nil || !ran || len(sent) != 1 {
			t.Fatalf("%s: ran=%v err=%v tickets=%d", label, ran, err, len(sent))
		}
		return bytes.Count(sent[0], fiscalprint.CashDrawerKickBytes(2))
	}

	const line = "P1|Café|23.00|2|1.25|2.50|0.00|2.50"
	cash := issueTicket(t, svc, ticketOf(t, "t-cash", "FS", line))
	if n := kicks("farvoo cash"); n != 0 {
		t.Fatalf("farvoo cash invoice kicked %d times", n)
	}
	mixed := ticketOf(t, "t-mixed", "FT", line)
	mixed.PaymentMethod = domain.PaymentMixed
	mixed.PaymentLines = []billsync.PaymentLine{{Method: "MULTIBANCO", Amount: "1.50"}, {Method: "CASH", Amount: "1.00"}}
	issueTicket(t, svc, mixed)
	if n := kicks("farvoo mixed"); n != 0 {
		t.Fatalf("farvoo mixed invoice kicked %d times", n)
	}
	if _, err := svc.ReprintDocument(context.Background(), cash.DocumentID, "op-demo-cashier", "st-uat"); err != nil {
		t.Fatal(err)
	}
	if n := kicks("farvoo reprint"); n != 0 {
		t.Fatalf("reprint kicked %d times", n)
	}

	for method, want := range map[string]int{"CASH": 1, "MIXED": 1, "MULTIBANCO": 0} {
		if _, err := svc.IssueManualFT(context.Background(), catalog.ManualIssueInput{
			RequestID: "manual-" + method, DocumentType: "FT", PaymentMethod: method,
			Lines: []catalog.ManualLineInput{{DisplayName: "Item", SaftName: "Item", Quantity: "1", UnitPriceGross: "2.50", VATRatePercent: "23"}},
		}, "op-demo-cashier", "st-uat", domain.LoopbackFiscalTerminalID, "127.0.0.1"); err != nil {
			t.Fatal(err)
		}
		if n := kicks("local " + method); n != want {
			t.Fatalf("local %s invoice kicked %d times, want %d", method, n, want)
		}
	}
}
