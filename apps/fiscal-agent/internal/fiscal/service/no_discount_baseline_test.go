package service_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/at"
	"farvoo-fiscal-agent/internal/fiscal/billsync"
	"farvoo-fiscal-agent/internal/fiscal/catalog"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	fiscalprint "farvoo-fiscal-agent/internal/fiscal/print"
	"farvoo-fiscal-agent/internal/fiscal/saft"
	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/signer"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// The golden file was recorded from main f0e4452, before tickets carried a discount:
// an undiscounted sale must keep the same amounts, receipt bytes, QR totals and SAF-T.
// Rewritten once on 2026-12-28 for the receipt wording and QR rules (I1, level M, n.º, ISO date); the
// amounts and SAF-T did not change.
const noDiscountGolden = "testdata/no_discount_baseline.txt"

type baselineLine struct{ code, name, qty, price, gross, vat string }

type baselineSale struct {
	id, table, docType, nif, name, method string
	payments                              []billsync.PaymentLine
	gross                                 string
	lines                                 []baselineLine
}

var baselineSales = []baselineSale{
	{id: "one", table: "A-01", docType: "FS", method: "CASH", gross: "12.50",
		payments: []billsync.PaymentLine{{Method: "CASH", Amount: "12.50"}},
		lines:    []baselineLine{{"P1", "Prato do dia", "1", "12.50", "12.50", "23.00"}}},
	{id: "vat3", table: "A-02", docType: "FT", nif: "509442013", name: "Cliente Lda", method: "MIXED", gross: "36.15",
		payments: []billsync.PaymentLine{{Method: "MULTIBANCO", Amount: "30.00"}, {Method: "CASH", Amount: "6.15"}},
		lines: []baselineLine{
			{"C1", "Café", "3", "0.85", "2.55", "13.00"},
			{"B1", "Coca-Cola", "7", "2.20", "15.40", "23.00"},
			{"P2", "Pão", "2", "1.15", "2.30", "6.00"},
			{"P3", "Bacalhau à Brás com um nome bastante comprido", "1", "15.90", "15.90", "13.00"},
		}},
	{id: "buffet", table: "B-07", docType: "FS", method: "CASH", gross: "159.60",
		payments: []billsync.PaymentLine{{Method: "CASH", Amount: "159.60"}},
		lines: []baselineLine{
			{"BF6B5606FCA", "Buffet livre", "8", "19.95", "159.60", "13.00"},
		}},
	{id: "exact100", table: "", docType: "FS", method: "MULTIBANCO", gross: "100.00",
		payments: []billsync.PaymentLine{{Method: "MULTIBANCO", Amount: "100.00"}},
		lines: []baselineLine{
			{"X1", "Vinho", "4", "20.00", "80.00", "23.00"},
			{"X2", "Sopa", "10", "2.00", "20.00", "13.00"},
		}},
}

func TestNoDiscountSalesMatchBaseline(t *testing.T) {
	db, svc := seedService(t)
	var out strings.Builder
	for _, loc := range []string{"zh", "en"} {
		svc.UILocaleFn = func() string { return loc }
		for _, sale := range baselineSales {
			sale.id += "-" + loc
			res, err := svc.ProcessBillSyncJob(context.Background(), ticketJob(t, sale))
			if err != nil {
				t.Fatalf("%s: %v", sale.id, err)
			}
			dumpDocument(t, &out, db, "ticket "+sale.id, res.DocumentID)
		}
		res, err := svc.IssueManualFT(context.Background(), catalog.ManualIssueInput{
			RequestID: "manual-" + loc, DocumentType: "FR", PaymentMethod: "CASH", Tendered: "50",
			Lines: []catalog.ManualLineInput{
				{DisplayName: "Menu", SaftName: "Menu", UnitPriceGross: "9.99", VATRatePercent: "13", Quantity: "3"},
				{DisplayName: "Água", SaftName: "Água", UnitPriceGross: "1.35", VATRatePercent: "23", Quantity: "2"},
			},
		}, "op-demo-cashier", "st-uat", domain.LoopbackFiscalTerminalID, "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		dumpDocument(t, &out, db, "manual "+loc, res.DocumentID)
	}
	out.WriteString("== SAF-T\n" + buildSAFT(t, db))

	got := out.String()
	if os.Getenv("UPDATE_NO_DISCOUNT_BASELINE") == "1" {
		if err := os.WriteFile(noDiscountGolden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(noDiscountGolden)
	if err != nil {
		t.Fatal(err)
	}
	wantLines, gotLines := strings.Split(string(raw), "\n"), strings.Split(got, "\n")
	for i := 0; i < len(wantLines) || i < len(gotLines); i++ {
		w, g := "<end>", "<end>"
		if i < len(wantLines) {
			w = wantLines[i]
		}
		if i < len(gotLines) {
			g = gotLines[i]
		}
		if w != g {
			t.Fatalf("differs from baseline at line %d:\nwant %s\ngot  %s", i+1, w, g)
		}
	}
}

func ticketJob(t *testing.T, s baselineSale) billsync.CloudJob {
	t.Helper()
	tk := billsync.Ticket{
		ContractVersion: 2, RequestID: "req-" + s.id, TicketID: "ticket-" + s.id,
		SourceSystem: "farvoo", SourceSaleID: "sale-" + s.id, TableDisplayName: s.table, DocumentType: s.docType,
		CustomerNIF: s.nif, CustomerName: s.name, PaymentMethod: s.method, PaymentLines: s.payments,
		GrossBeforeDiscount: s.gross, DiscountTotal: "0.00", GrossTotal: s.gross,
	}
	for _, l := range s.lines {
		tk.Lines = append(tk.Lines, billsync.TicketLine{
			ItemCode: l.code, Name: l.name, VATRate: l.vat, Qty: l.qty, UnitPriceGross: l.price,
			LineBeforeDiscount: l.gross, DiscountAmount: "0.00", LineGross: l.gross,
		})
	}
	return jobOf(t, tk)
}

func jobOf(t *testing.T, tk billsync.Ticket) billsync.CloudJob {
	t.Helper()
	raw, err := json.Marshal(tk)
	if err != nil {
		t.Fatal(err)
	}
	return billsync.CloudJob{ID: "job-" + tk.RequestID, Payload: raw}
}

// seedService opens a demo store with ACTIVE FT/FS/FR/NC/ND series.
func seedService(t *testing.T) (*store.DB, *service.FiscalService) {
	t.Helper()
	return seedServiceAT(t, nil)
}

func seedServiceAT(t *testing.T, series at.Client) (*store.DB, *service.FiscalService) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "fiscal.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	keyPath := filepath.Join("..", "testdata", "dev_signing_key.pem")
	sig, err := signer.LoadPEMFile(keyPath, 1)
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := sig.PublicKeyPEM()
	if err := db.SeedDemoFromKeyFile(store.SeedDemoParams{
		StoreID: "store-demo-001", TaxpayerNIF: "517535009", LegalName: "Demo Lda",
		Address: "Rua 1", City: "Lisboa", PostalCode: "1000-001", Timezone: "Europe/Lisbon",
		SeriesCode: "FT2026DEMO01", ValidationCode: "CSDF7T5H",
		FiscalYear: 2026, OperatorID: "op-demo-cashier", OperatorName: "Cashier",
		SigningKeyVersion: 1, InstallationID: "inst-1", DeviceID: "dev-1", DevicePublicKey: "x",
	}, keyPath, pub); err != nil {
		t.Fatal(err)
	}
	for _, dt := range []string{"FS", "FR", "NC", "ND", "PF", "GR", "GT", "RG"} {
		if err := db.UpsertActiveSeries("store-demo-001", dt, dt+"2026DEMO01", dt+"VAL1234", 2026); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetLocalDefaultStation("store-demo-001", "st-uat"); err != nil {
		t.Fatal(err)
	}
	return db, service.New(db, sig, series, dir, "store-demo-001")
}

var qrVolatile = regexp.MustCompile(`\*(F|Q):[^*]*`)

// dumpDocument writes amounts, stored lines and the rendered receipt, minus ids, clock and hash.
func dumpDocument(t *testing.T, out *strings.Builder, db *store.DB, label, docID string) {
	t.Helper()
	var no, gross, net, tax, raw string
	if err := db.SQL.QueryRow(`SELECT i.invoice_no, i.gross_total, i.net_total, i.tax_payable, j.payload_json
		FROM invoices i JOIN local_print_jobs j ON j.invoice_id = i.id AND j.print_purpose = 'ORIGINAL'
		WHERE i.id = ?`, docID).Scan(&no, &gross, &net, &tax, &raw); err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(out, "== %s\n%s gross=%s net=%s tax=%s\n", label, no, gross, net, tax)
	rows, err := db.SQL.Query(`SELECT line_number, product_code, product_description, display_name, quantity, unit_of_measure,
		unit_price_gross, unit_price_net, line_gross, line_net, line_tax, vat_rate, tax_code, product_type
		FROM invoice_lines WHERE invoice_id = ? ORDER BY line_number`, docID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		cols := make([]string, 14)
		ptrs := make([]any, len(cols))
		for i := range cols {
			ptrs[i] = &cols[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		out.WriteString(strings.Join(cols, "|") + "\n")
	}
	var p fiscalprint.Payload
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	p.PayloadHash, p.DocumentID, p.IssuedAt, p.Compliance.HashControlChars = "", "", "2026-08-20T14:00:00", "XXXX"
	p.Compliance.QR.Content = qrVolatile.ReplaceAllString(p.Compliance.QR.Content, "*$1:")
	// f0e4452 stored the VAT rows in random map order; compare them sorted.
	sort.Slice(p.TaxSummary, func(i, j int) bool { return p.TaxSummary[i].VATRate < p.TaxSummary[j].VATRate })
	js, _ := json.Marshal(p)
	fmt.Fprintf(out, "%s\n%q\n", js, fiscalprint.RenderESCPOS(&p))
}

var saftVolatile = regexp.MustCompile(`<(Hash|InvoiceDate|InvoiceStatusDate|SystemEntryDate|TaxPointDate|PaymentDate|Period|DateCreated|StartDate|EndDate|ProductVersion|FiscalYear)>[^<]*<`)

func buildSAFT(t *testing.T, db *store.DB) string {
	t.Helper()
	taxpayer, err := db.GetTaxpayerSettings("store-demo-001")
	if err != nil {
		t.Fatal(err)
	}
	invoices, err := db.LoadSAFTInvoicesForPeriod("store-demo-001", "2000-01-01", "2999-12-31")
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(invoices, func(i, j int) bool { return invoices[i].InvoiceNo < invoices[j].InvoiceNo })
	built, err := saft.Build(saft.BuildInput{
		Taxpayer: taxpayer, StartDate: "2026-08-01", EndDate: "2026-08-31", CreatedDate: "2026-09-02", Invoices: invoices,
	})
	if err != nil {
		t.Fatal(err)
	}
	if built.ValidationStatus != "VALID" {
		t.Fatalf("SAF-T %s: %v", built.ValidationStatus, built.ValidationErrors)
	}
	x := saftVolatile.ReplaceAllString(string(built.XMLBytes), "<$1><")
	return strings.ReplaceAll(strings.ReplaceAll(x, "><", ">\n<"), "\r", "")
}
