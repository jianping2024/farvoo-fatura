package saft_test

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/saft"
	"farvoo-fiscal-agent/internal/fiscal/signer"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// The EAN is frozen on the line when the document is issued; the SAF-T product takes the one of its
// latest sale, whatever the catalog says now and whatever a later credit note repeats.
func TestProductNumberCodeIsTheEANOfTheLatestSale(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "fiscal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	sig, err := signer.LoadPEMFile(filepath.Join("..", "testdata", "dev_signing_key.pem"), 1)
	if err != nil {
		t.Fatal(err)
	}
	setBarcode := func(barcodes ...string) {
		in := []store.BarcodeInput{}
		for _, b := range barcodes {
			in = append(in, store.BarcodeInput{Barcode: b})
		}
		if _, err := db.UpsertLocalFiscalProduct(store.LocalProductInput{
			ProductCode: "P1", DisplayName: "Prato", SaftName: "Prato", UnitPriceGross: "12.50", VATRate: "23.00", Barcodes: &in,
		}); err != nil {
			t.Fatal(err)
		}
	}
	number := func() string {
		t.Helper()
		taxpayer, err := db.GetTaxpayerSettings("store-demo-001")
		if err != nil {
			t.Fatal(err)
		}
		invoices, err := db.LoadSAFTInvoicesForPeriod("store-demo-001", "2026-08-01", "2026-08-31")
		if err != nil {
			t.Fatal(err)
		}
		built, err := saft.Build(saft.BuildInput{Taxpayer: taxpayer, CreatedDate: "2026-09-02",
			StartDate: "2026-08-01", EndDate: "2026-08-31", Invoices: invoices})
		if err != nil {
			t.Fatal(err)
		}
		_, rest, _ := strings.Cut(string(built.XMLBytes), "<ProductNumberCode>")
		got, _, _ := strings.Cut(rest, "<")
		return got
	}
	n := 0
	sell := func(day int) {
		t.Helper()
		n++
		if _, err := db.IssueFT(context.Background(), sig, store.IssueParams{
			StoreID: "store-demo-001", RequestID: fmt.Sprint("ean-", n), DocType: domain.DocumentFT, OperatorID: "op-demo-cashier",
			FiscalTerminalID: domain.LoopbackFiscalTerminalID, FiscalTerminalLabel: "127.0.0.1",
			NowUTC: time.Date(2026, 8, day, 14, 0, 0, 0, time.UTC),
			Snapshot: domain.SaleSnapshot{
				SourceSystem: "LOCAL", SourceSaleID: fmt.Sprint("ean-", n), ScopeType: "session", ScopeID: fmt.Sprint("ean-", n), FiscalPurpose: "sale",
				Lines: []domain.SaleLine{{ProductCode: "P1", DisplayName: "Prato", SaftName: "Prato", Quantity: "1",
					UnitPriceGross: "12.50", VATRate: "0.23", ProductType: "P", UnitOfMeasure: "UN"}},
				Customer: domain.CustomerInput{TaxID: "999999990", CompanyName: "Consumidor Final", Country: "PT"},
				Payments: []domain.PaymentInput{{Method: "CASH", Amount: "12.50"}},
			},
		}); err != nil {
			t.Fatal(err)
		}
	}

	first := seedSAFTDemo(t, db, sig) // 20 August, before the product had a barcode
	if got := number(); got != "P1" {
		t.Fatalf("no EAN: %s, want the product code", got)
	}
	setBarcode("LOJA-1")
	sell(21)
	if got := number(); got != "P1" {
		t.Fatalf("the shop's own code must not be reported: %s", got)
	}
	setBarcode("5601234567892", "LOJA-1")
	if got := number(); got != "P1" {
		t.Fatalf("a barcode added later must not change issued documents: %s", got)
	}
	sell(22)
	setBarcode("96385074")
	if got := number(); got != "5601234567892" {
		t.Fatalf("latest sale's EAN: %s", got)
	}
	sell(23)
	if got := number(); got != "96385074" {
		t.Fatalf("after the change: %s", got)
	}

	if err := db.UpsertActiveSeries("store-demo-001", "NC", "NC2026DEMO01", "NCVAL1234", 2026); err != nil {
		t.Fatal(err)
	}
	var second string
	if err := db.SQL.QueryRow(`SELECT invoice_id FROM invoice_lines WHERE product_ean = '5601234567892'`).Scan(&second); err != nil {
		t.Fatal(err)
	}
	for i, original := range []string{second, first} {
		if _, err := db.IssueNC(context.Background(), sig, store.IssueNCParams{
			StoreID: "store-demo-001", RequestID: fmt.Sprint("ean-nc-", i), OriginalInvoiceID: original, OperatorID: "op-demo-cashier",
			FiscalTerminalID: domain.LoopbackFiscalTerminalID, FiscalTerminalLabel: "127.0.0.1", Reason: "Devolucao", CreditFull: true,
			NowUTC: time.Date(2026, 8, 24+i, 14, 0, 0, 0, time.UTC),
		}); err != nil {
			t.Fatal(err)
		}
	}
	var frozen int
	if err := db.SQL.QueryRow(`SELECT COUNT(*) FROM invoice_lines WHERE product_ean = '5601234567892'`).Scan(&frozen); err != nil || frozen != 2 {
		t.Fatalf("credit note must repeat the original EAN: %d %v", frozen, err)
	}
	if got := number(); got != "96385074" {
		t.Fatalf("a later credit note must not bring the old EAN back: %s", got)
	}
}
