package service_test

import (
	"context"
	"strings"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/billsync"
	"farvoo-fiscal-agent/internal/fiscal/catalog"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/store"
	"farvoo-fiscal-agent/internal/fiscal/vatexemption"
)

func TestZeroRateNeedsAnOfficialReason(t *testing.T) {
	db, svc := seedService(t)
	for _, docType := range []string{"FT", "FS", "FR", "PF"} {
		for _, code := range []string{"", "M03", "isento"} {
			o := manualOrder(docType+"-"+code, docType)
			o.Lines[0].VATRatePercent, o.Lines[0].TaxExemptionCode = "0", code
			_, err := issueOrder(svc, o)
			wantCode(t, err, refusal.VATExemptionRequired)
			if refusal.As(err).Line != 1 {
				t.Fatalf("%s: line not named: %v", docType, err)
			}
		}
	}
	for _, rate := range []string{"5", "22", "9"} { // island and unknown rates
		o := manualOrder("r-"+rate, "FT")
		o.Lines[0].VATRatePercent = rate
		_, err := issueOrder(svc, o)
		wantCode(t, err, refusal.VATRateInvalid)
	}
	mustEqual(t, "documents", queryText(t, db, `SELECT COUNT(*) FROM invoices`), "0")

	o := manualOrder("ok", "FT")
	o.Lines[0].VATRatePercent, o.Lines[0].TaxExemptionCode = "0", "M07"
	inv, err := issueOrder(svc, o)
	if err != nil {
		t.Fatal(err)
	}
	const line = `SELECT tax_code, tax_exemption_code, tax_exemption_reason FROM invoice_lines WHERE invoice_id = ?`
	mustEqual(t, "line", queryText(t, db, line, inv.DocumentID), "ISE|M07|Isento artigo 9.º do CIVA")
	if qr := queryText(t, db, `SELECT qr_content FROM invoices WHERE id = ?`, inv.DocumentID); !strings.Contains(qr, "*I1:PT*I2:20.00*N:0.00*O:20.00*") {
		t.Fatalf("qr %s", qr)
	}
	nc, err := credit(svc, "nc", inv.DocumentID)
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "credit note", queryText(t, db, line, nc.DocumentID), "ISE|M07|Isento artigo 9.º do CIVA")
	taxed := manualOrder("taxed", "FT")
	taxed.Lines[0].TaxExemptionCode = "M07"
	if inv, err = issueOrder(svc, taxed); err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "13% line", queryText(t, db, `SELECT IFNULL(tax_exemption_code,'-') FROM invoice_lines WHERE invoice_id = ?`, inv.DocumentID), "-")
}

func TestProductExemption(t *testing.T) {
	db, svc := seedService(t)
	p := store.LocalProductInput{ProductCode: "F1", DisplayName: "Formação", SaftName: "Formação", UnitPriceGross: "30.00", VATRate: "0"}
	_, err := db.UpsertLocalFiscalProduct(p)
	wantCode(t, err, refusal.VATExemptionRequired)
	p.TaxExemptionCode = "M07"
	if _, err := db.UpsertLocalFiscalProduct(p); err != nil {
		t.Fatal(err)
	}
	o := manualOrder("s-1", "PF")
	o.Lines = []catalog.ManualLineInput{{ProductCode: "F1", Quantity: "1"}}
	pf, err := issueOrder(svc, o)
	if err != nil {
		t.Fatal(err)
	}
	det, err := svc.GetInvoiceDetail(pf.DocumentID)
	if err != nil || det.ItemLines[0].TaxExemptionCode != "M07" {
		t.Fatalf("reason lost between PF and invoice: %+v %v", det, err)
	}
	p.VATRate = "23"
	row, err := db.UpsertLocalFiscalProduct(p)
	if err != nil || row.TaxExemptionCode != "" {
		t.Fatalf("taxed product keeps a reason: %+v %v", row, err)
	}
}

// The restaurant sends 0% without a reason: refused once, naming the dish and saving it so that the
// owner can choose the reason; after that the same ticket goes through.
func TestRestaurantDishAtZeroRate(t *testing.T) {
	db, svc := seedService(t)
	tk := ticketOf(t, "t-1", "FS", "Z1|Gorjeta|0.00|1|2.00|2.00|0.00|2.00", "M|Menu|13.00|1|10.00|10.00|0.00|10.00")
	_, err := svc.ProcessBillSyncJob(context.Background(), jobOf(t, tk))
	ie := billsync.AsIngestError(err)
	if ie == nil || ie.Code != billsync.CodeInvalidVATRate || !strings.Contains(ie.Error(), "Gorjeta (Z1)") {
		t.Fatalf("got %v", err)
	}
	mustEqual(t, "documents", queryText(t, db, `SELECT COUNT(*) FROM invoices`), "0")
	if _, err := db.SetProductTaxExemption("Z1", "M99"); err != nil {
		t.Fatal(err)
	}
	inv := issueTicket(t, svc, tk)
	mustEqual(t, "reason", queryText(t, db, `SELECT group_concat(IFNULL(tax_exemption_code,'-')) FROM invoice_lines WHERE invoice_id = ?`, inv.DocumentID), "M99,-")
	issueTicket(t, svc, ticketOf(t, "t-2", "FS", "Z1|Gorjeta nova|0.00|1|3.00|3.00|0.00|3.00"))
	mustEqual(t, "renamed dish keeps the reason", queryText(t, db, `SELECT product_code, display_name, tax_exemption_code FROM fiscal_products WHERE product_code LIKE 'Z1%' ORDER BY 1`),
		"Z1|Gorjeta|M99\nZ1-2|Gorjeta nova|M99")
}

// "IVA - autoliquidação": the buyer owes the tax, so an invoice without the buyer's NIF is refused
// whoever sends it, and a correction cannot remove the NIF. Other reasons do not need one.
func TestReverseChargeNeedsBuyerNIF(t *testing.T) {
	db, svc := seedService(t)
	order := func(id, docType, code, nif string) catalog.ManualIssueInput {
		o := manualOrder(id, docType)
		o.Lines[0].VATRatePercent, o.Lines[0].TaxExemptionCode = "0", code
		if o.CustomerNIF = nif; nif == "" {
			o.CustomerName = ""
		}
		return o
	}
	reverse := 0
	for _, c := range vatexemption.All() {
		_, err := issueOrder(svc, order("w-"+c.Code, "FS", c.Code, ""))
		if (c.Code >= "M30" && c.Code <= "M35") || (c.Code >= "M40" && c.Code <= "M43") {
			reverse++
			wantCode(t, err, refusal.ExemptionNeedsBuyerNIF)
		} else if err != nil {
			t.Fatalf("%s without a NIF: %v", c.Code, err)
		}
	}
	if reverse != 10 {
		t.Fatalf("%d reverse-charge codes, want 10", reverse)
	}
	for _, docType := range []string{"FT", "FR"} {
		_, err := issueOrder(svc, order("f-"+docType, docType, "M31", "999999990"))
		wantCode(t, err, refusal.ExemptionNeedsBuyerNIF)
		if refusal.As(err).Line != 1 {
			t.Fatalf("line not named: %v", err)
		}
	}
	mustEqual(t, "refused documents", queryText(t, db, `SELECT COUNT(*) FROM invoice_lines WHERE tax_exemption_code BETWEEN 'M30' AND 'M43'`), "0")

	inv, err := issueOrder(svc, order("w-M31", "FS", "M31", "509442013")) // same order again, now with the NIF
	if err != nil {
		t.Fatal(err)
	}
	_, err = correct(svc, "c-1", inv.DocumentID, "", "")
	wantCode(t, err, refusal.ExemptionNeedsBuyerNIF)
	mustEqual(t, "original stays valid", queryText(t, db, `SELECT document_status FROM invoices WHERE id = ?`, inv.DocumentID), "SIGNED")
	if _, err = correct(svc, "c-2", inv.DocumentID, "503504564", ""); err != nil {
		t.Fatal(err)
	}

	tk := ticketOf(t, "t-r", "FS", "R1|Obra|0.00|1|2.00|2.00|0.00|2.00")
	if _, err := svc.ProcessBillSyncJob(context.Background(), jobOf(t, tk)); err == nil {
		t.Fatal("0% dish without a reason was issued")
	}
	if _, err := db.SetProductTaxExemption("R1", "M34"); err != nil {
		t.Fatal(err)
	}
	_, err = svc.ProcessBillSyncJob(context.Background(), jobOf(t, tk))
	if ie := billsync.AsIngestError(err); ie == nil || ie.Code != billsync.CodeValidationFailed || !strings.Contains(ie.Error(), "NIF") {
		t.Fatalf("restaurant ticket: %v", err)
	}
}
