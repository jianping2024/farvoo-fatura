package service_test

import (
	"strings"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/catalog"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// soldAs is code|name|EAN of each line of a document.
const soldAs = `SELECT product_code, product_description, IFNULL(product_ean,'-') FROM invoice_lines WHERE invoice_id = ? ORDER BY line_number`

// codesWithTwoNames must always be empty (Despacho 8632/2014, 3.3.5).
const codesWithTwoNames = `SELECT product_code FROM invoice_lines GROUP BY 1 HAVING COUNT(DISTINCT product_description) > 1`

const fishCatalogue = `SELECT product_code, saft_name, unit_price_gross FROM fiscal_products WHERE product_code LIKE '006%' ORDER BY 1`

func dish(code, name, price string) string {
	return strings.Join([]string{code, name, "13.00", "1", price, price, "0.00", price}, "|")
}

// A dish renamed by the restaurant is still invoiced, under another code: a code on a document keeps
// its name for good, and a name used before gets its own code back.
func TestRenamedDishGetsItsOwnCode(t *testing.T) {
	db, svc := seedService(t)
	for _, s := range []struct{ id, name, price, want string }{
		{"t1", "Bacalhau", "10.00", "006"},
		{"t2", "Bacalhau", "11.00", "006"}, // only the price
		{"t3", "Polvo", "12.00", "006-2"},
		{"t4", "Arroz", "9.00", "006-3"},
		{"t5", "Polvo", "13.00", "006-2"},
		{"t6", "Bacalhau", "14.00", "006"},
	} {
		tk := ticketOf(t, s.id, "FS", dish("006", s.name, s.price))
		res := issueTicket(t, svc, tk)
		mustEqual(t, s.id, queryText(t, db, soldAs, res.DocumentID), s.want+"|"+s.name+"|-")
		if again := issueTicket(t, svc, tk); again.DocumentID != res.DocumentID {
			t.Fatalf("%s sent twice: %s and %s", s.id, res.InvoiceNo, again.InvoiceNo)
		}
	}
	mustEqual(t, "catalogue", queryText(t, db, fishCatalogue), "006|Bacalhau|14.00\n006-2|Polvo|13.00\n006-3|Arroz|9.00")
	mustEqual(t, "codes with two names", queryText(t, db, codesWithTwoNames), "")
}

// The next code may be taken by another product of the shop, sold or not: neither is touched.
func TestRenamedDishSkipsCodesInUse(t *testing.T) {
	db, svc := seedService(t)
	saveProduct(t, db, "006-2", "2.00")
	issueTicket(t, svc, ticketOf(t, "t1", "FS", dish("006", "Bacalhau", "10.00"), dish("006-3", "Sopa", "3.00")))
	res := issueTicket(t, svc, ticketOf(t, "t2", "FS", dish("006", "Polvo", "12.00")))
	mustEqual(t, "line", queryText(t, db, soldAs, res.DocumentID), "006-4|Polvo|-")
	mustEqual(t, "catalogue", queryText(t, db, fishCatalogue), "006|Bacalhau|10.00\n006-2|Bolachas|2.00\n006-3|Sopa|3.00\n006-4|Polvo|12.00")

	long := strings.Repeat("X", 60)
	issueTicket(t, svc, ticketOf(t, "t3", "FS", dish(long, "Bacalhau", "10.00")))
	res = issueTicket(t, svc, ticketOf(t, "t4", "FS", dish(long, "Polvo", "10.00")))
	mustEqual(t, "longest code", queryText(t, db, soldAs, res.DocumentID), long[:58]+"-2|Polvo|-")
}

func TestTableBillAndItsInvoiceNameADishTheSame(t *testing.T) {
	db, svc := seedConsulta(t)
	issueTicket(t, svc, ticketOf(t, "t1", "FS", dish("006", "Bacalhau", "10.00")))
	cm := issueTicket(t, svc, billOf(t, "c1", "s1", dish("006", "Polvo", "12.00")))
	again := issueTicket(t, svc, billOf(t, "c2", "s1", dish("006", "Polvo", "12.00")))
	if again.DocumentID != cm.DocumentID {
		t.Fatalf("an unchanged bill was signed twice: %s and %s", cm.InvoiceNo, again.InvoiceNo)
	}
	fs := issueTicket(t, svc, paidOf(t, "t2", []string{"s1"}, dish("006", "Polvo", "12.00")))
	for _, id := range []string{cm.DocumentID, fs.DocumentID} {
		mustEqual(t, id, queryText(t, db, soldAs, id), "006-2|Polvo|-")
	}
}

// A product of the shop keeps its Portuguese name once it is on any document; everything else about it
// can still change, and before that so can the name.
func TestSoldProductKeepsItsName(t *testing.T) {
	db, svc := seedService(t)
	save := func(code, display, saft, price string, create bool) (*store.FiscalProductRow, error) {
		return db.UpsertLocalFiscalProduct(store.LocalProductInput{ProductCode: code, DisplayName: display, SaftName: saft,
			UnitPriceGross: price, VATRate: "23.00", Create: create, Barcodes: &[]store.BarcodeInput{{Barcode: "5601234567892"}}})
	}
	must := func(row *store.FiscalProductRow, err error) *store.FiscalProductRow {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	must(save("P1", "Cha", "Cha", "1.00", true))
	if row := must(save("P1", "Cha verde", "Cha verde", "1.00", false)); row.NameLocked {
		t.Fatal("locked before any document")
	}
	pf, err := issueOrder(svc, catalogOrder("pf", "PF", "1", ""))
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "line", queryText(t, db, soldAs, pf.DocumentID), "P1|Cha verde|5601234567892")

	_, err = save("P1", "Cafe", "Cafe", "1.00", false)
	if re := refusal.As(err); re == nil || re.Code != refusal.ProductNameLocked {
		t.Fatalf("renamed after a document: %v", err)
	}
	row := must(save("P1", "绿茶", "Cha verde", "1.50", false))
	if !row.NameLocked || row.DisplayName != "绿茶" || row.UnitPriceGross != "1.50" {
		t.Fatalf("%+v", row)
	}
	list, err := db.ListFiscalProductsPaged(store.CatalogListQuery{Q: "P1"})
	if err != nil || len(list.Items) != 1 || !list.Items[0].NameLocked {
		t.Fatalf("list %+v %v", list, err)
	}

	// A code known only from documents cannot come back as another product either.
	issueTicket(t, svc, ticketOf(t, "t1", "FS", dish("X9", "Bacalhau", "10.00")))
	if _, err := db.SQL.Exec(`DELETE FROM fiscal_products WHERE product_code = 'X9'`); err != nil {
		t.Fatal(err)
	}
	in := store.LocalProductInput{ProductCode: "X9", DisplayName: "Polvo", SaftName: "Polvo", UnitPriceGross: "1.00", VATRate: "13.00", Create: true}
	if re := refusal.As(func() error { _, err := db.UpsertLocalFiscalProduct(in); return err }()); re == nil || re.Code != refusal.ProductNameLocked {
		t.Fatal("a sold code was given to another product")
	}
}

// Lines typed by hand and lines taken over from a PF, CM or GR.
func TestTypedAndTakenOverLinesKeepOneNamePerCode(t *testing.T) {
	db, svc := seedService(t)
	line := func(source, name string) catalog.ManualLineInput {
		return catalog.ManualLineInput{SourceProductCode: source, DisplayName: name, SaftName: name, UnitPriceGross: "5.00", VATRatePercent: "23", Quantity: "1"}
	}
	issue := func(id string, lines ...catalog.ManualLineInput) string {
		t.Helper()
		in := manualOrder(id, "FT")
		in.Lines = lines
		res, err := issueOrder(svc, in)
		if err != nil {
			t.Fatal(err)
		}
		return queryText(t, db, soldAs, res.DocumentID)
	}
	mustEqual(t, "typed", issue("a", line("", "Menu"), line("", "Formacao"), line("", "Menu")), "TEMP|Menu|-\nTEMP-2|Formacao|-\nTEMP|Menu|-")
	mustEqual(t, "typed again", issue("b", line("", "Formacao")), "TEMP-2|Formacao|-")

	if _, err := db.UpsertLocalFiscalProduct(store.LocalProductInput{ProductCode: "P1", DisplayName: "Bolachas", SaftName: "Bolachas",
		UnitPriceGross: "5.00", VATRate: "23.00", Barcodes: &[]store.BarcodeInput{{Barcode: "5601234567892"}}}); err != nil {
		t.Fatal(err)
	}
	for _, docType := range []string{"PF", "GR"} {
		src, err := issueOrder(svc, catalogOrder(docType, docType, "1", ""))
		if err != nil {
			t.Fatal(err)
		}
		d, err := svc.GetInvoiceDetail(src.DocumentID)
		if err != nil {
			t.Fatal(err)
		}
		mustEqual(t, "from "+docType, issue("ft-"+docType, line(d.ItemLines[0].ProductCode, d.ItemLines[0].SaftName)), "P1|Bolachas|5601234567892")
	}
	mustEqual(t, "taken over with another name", issue("c", line("P1", "Outro")), "P1-2|Outro|-")
	mustEqual(t, "codes with two names", queryText(t, db, codesWithTwoNames), "")
}

// Before this rule one code could be on documents under several names: the latest is the one it keeps.
func TestOldDatabaseKeepsTheLatestName(t *testing.T) {
	db, svc := seedService(t)
	first := issueTicket(t, svc, ticketOf(t, "t1", "FS", dish("006", "Bacalhau", "10.00")))
	issueTicket(t, svc, ticketOf(t, "t2", "FS", dish("007", "Polvo", "10.00")))
	if _, err := db.SQL.Exec(`UPDATE invoice_lines SET product_code = '006' WHERE product_code = '007'`); err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "latest", queryText(t, db, soldAs, issueTicket(t, svc, ticketOf(t, "t3", "FS", dish("006", "Polvo", "10.00"))).DocumentID), "006|Polvo|-")
	mustEqual(t, "earlier", queryText(t, db, soldAs, issueTicket(t, svc, ticketOf(t, "t4", "FS", dish("006", "Bacalhau", "10.00"))).DocumentID), "006-2|Bacalhau|-")
	mustEqual(t, "issued line untouched", queryText(t, db, soldAs, first.DocumentID), "006|Bacalhau|-")
}
