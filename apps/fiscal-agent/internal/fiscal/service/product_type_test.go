package service_test

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/catalog"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

const typedAs = `SELECT product_code, product_type FROM invoice_lines WHERE invoice_id = ? ORDER BY line_number`

// A shop sells goods and services: the product says which, and that decides the FS ceiling (CIVA art. 40
// n.º 1: €1000 net for goods, €100 as soon as there is a service) and the SAF-T product table.
func TestServicesOfAShop(t *testing.T) {
	db, svc := seedService(t)
	must(t, "retail", db.SaveOpsFiscalProfile("store-demo-001", "retail"))
	save := func(code, name, price, kind string, create bool) error {
		_, err := db.UpsertLocalFiscalProduct(store.LocalProductInput{ProductCode: code, DisplayName: name, SaftName: name,
			UnitPriceGross: price, VATRate: "23.00", ProductType: kind, Create: create})
		return err
	}
	must(t, "goods", save("G1", "Candeeiro", "123.01", "", true))
	must(t, "service", save("S1", "Montagem", "123.00", "P", true))
	must(t, "changed before any document", save("S1", "Montagem", "123.00", "S", false))
	must(t, "free service", save("S2", "Entrega", "0.10", "S", true))
	refused(t, save("X", "Outro", "1.00", "O", true), refusal.ProductTypeInvalid)

	issue := func(id, docType string, lines ...catalog.ManualLineInput) *domain.IssueResult {
		t.Helper()
		in := manualOrder(id, docType)
		in.CustomerNIF, in.CustomerName = "", ""
		in.Lines = lines
		res, err := issueOrder(svc, in)
		must(t, id, err)
		return res
	}
	of := func(code, qty string) catalog.ManualLineInput {
		return catalog.ManualLineInput{ProductCode: code, Quantity: qty}
	}
	kinds := func(id string) string { return queryText(t, db, typedAs, id) }

	for _, c := range []struct {
		name  string
		lines []catalog.ManualLineInput
		want  domain.DocumentType
		kinds string
	}{
		{"goods over 100", []catalog.ManualLineInput{of("G1", "8")}, "FS", "G1|P"}, // 984.08 / 1.23 = 800.07
		{"goods over 1000", []catalog.ManualLineInput{of("G1", "10")}, "FT", "G1|P"},
		{"service of 100", []catalog.ManualLineInput{of("S1", "1")}, "FS", "S1|S"},
		{"service over 100", []catalog.ManualLineInput{of("S1", "2")}, "FT", "S1|S"},
		{"goods with a service", []catalog.ManualLineInput{of("G1", "1"), of("S2", "1")}, "FT", "G1|P\nS2|S"},
	} {
		res := issue(c.name, "FS", c.lines...)
		mustEqual(t, c.name, string(res.DocumentType), string(c.want))
		mustEqual(t, c.name, kinds(res.DocumentID), c.kinds)
	}

	// On a document: the type stays, everything else can change.
	refused(t, save("S1", "Montagem", "123.00", "P", false), refusal.ProductTypeLocked)
	refused(t, save("G1", "Candeeiro", "123.01", "S", false), refusal.ProductTypeLocked)
	must(t, "another price", save("S1", "Montagem", "124.00", "S", false))

	// An invoice from a pro-forma takes the type with the line; the same words typed as goods are another product.
	pf := issue("pf", "PF", of("S1", "1"))
	taken, err := db.LoadInvoiceItemLines(pf.DocumentID)
	must(t, "lines of the pro-forma", err)
	line := catalog.ManualLineInput{SourceProductCode: taken[0].ProductCode, ProductType: taken[0].ProductType, DisplayName: taken[0].DisplayName,
		SaftName: taken[0].SaftName, UnitPriceGross: taken[0].UnitPriceGross, VATRatePercent: taken[0].VATRatePercent, Quantity: taken[0].Quantity}
	fromPF := issue("from pf", "FS", line) // 124.00 / 1.23 = 100.81
	mustEqual(t, "from pro-forma", string(fromPF.DocumentType)+" "+kinds(fromPF.DocumentID), "FT S1|S")
	line.ProductType = ""
	mustEqual(t, "same name, goods", kinds(issue("as goods", "FS", line).DocumentID), "S1-2|P")
	line.ProductType = "E"
	bad := manualOrder("bad", "FT")
	bad.Lines = []catalog.ManualLineInput{line}
	_, err = issueOrder(svc, bad)
	refused(t, err, refusal.ProductTypeInvalid)

	// A credit note repeats the original.
	nc, err := svc.IssueCreditNote(t.Context(), domain.CreditNoteRequest{StoreID: "store-demo-001", RequestID: "nc", OriginalInvoiceID: fromPF.DocumentID,
		OperatorID: "op-demo-cashier", FiscalTerminalID: domain.LoopbackFiscalTerminalID, FiscalTerminalLabel: "127.0.0.1", Reason: "Devolucao", CreditFull: true})
	must(t, "credit note", err)
	mustEqual(t, "credit note", kinds(nc.DocumentID), "S1|S")

	mustEqual(t, "codes with two types", queryText(t, db, `SELECT product_code FROM invoice_lines GROUP BY 1 HAVING COUNT(DISTINCT product_type) > 1`), "")
	year := time.Now().Format("2006")
	out, err := svc.ExportSAFT(t.Context(), service.ExportSAFTInput{StartDate: year + "-01-01", EndDate: year + "-12-31", OperatorID: "op-demo-cashier"})
	must(t, "export", err)
	raw, err := os.ReadFile(out.FilePath)
	must(t, "read", err)
	if path := os.Getenv("SAFT_XSD_FIXTURE_OUT"); path != "" {
		must(t, "fixture", os.WriteFile(path, raw, 0o600))
	}
	var got []string
	for _, m := range regexp.MustCompile(`<ProductType>(.)</ProductType><ProductCode>([^<]*)`).FindAllStringSubmatch(string(raw), -1) {
		got = append(got, m[2]+"="+m[1])
	}
	slices.Sort(got)
	mustEqual(t, "SAF-T products", strings.Join(got, ","), "G1=P,S1-2=P,S1=S,S2=S")
}

func refused(t *testing.T, err error, code string) {
	t.Helper()
	if re := refusal.As(err); re == nil || re.Code != code {
		t.Fatalf("got %v, want %s", err, code)
	}
}
