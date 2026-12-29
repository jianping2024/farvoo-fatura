package service_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/catalog"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

const (
	printedCompliance = `SELECT COALESCE(json_extract(payload_json,'$.compliance.supply_date'),'') || '|' ||
		COALESCE(json_extract(payload_json,'$.compliance.corrected_invoice_no'),'') FROM local_print_jobs WHERE invoice_id = ? AND print_purpose = 'ORIGINAL'`
	storedSupply = `SELECT COALESCE(supply_date,'') FROM invoices WHERE id = ?`
)

// saftInvoice returns the SAF-T element of one invoice.
func saftInvoice(t *testing.T, svc *service.FiscalService, no string) string {
	t.Helper()
	year := time.Now().Format("2006")
	out, err := svc.ExportSAFT(context.Background(), service.ExportSAFTInput{StartDate: year + "-01-01", EndDate: year + "-12-31", OperatorID: "op-demo-cashier"})
	if err != nil || out.ValidationStatus != "VALID" {
		t.Fatalf("%+v %v", out, err)
	}
	raw, err := os.ReadFile(out.FilePath)
	must(t, "read", err)
	for _, part := range strings.Split(string(raw), "<Invoice>")[1:] {
		if strings.HasPrefix(part, "<InvoiceNo>"+no+"</InvoiceNo>") {
			return strings.SplitN(part, "</Invoice>", 2)[0]
		}
	}
	t.Fatal("not in SAF-T: " + no)
	return ""
}

func saftValues(xml, name string) string {
	var out []string
	for _, m := range regexp.MustCompile(`<`+name+`>([^<]*)<`).FindAllStringSubmatch(xml, -1) {
		out = append(out, m[1])
	}
	return strings.Join(out, ",")
}

func TestSupplyDate(t *testing.T) {
	db, svc, _, _ := seriesFixture(t)
	now := time.Now()
	day := func(back int) string { return now.AddDate(0, 0, -back).Format(time.DateOnly) }
	gr := func(req, no string, back int) string {
		in := recovered(req, "GR", manual("abc", no, day(back)))
		in.MovementStartAt = day(back) + "T10:00:00Z"
		res, err := issueOrder(svc, in)
		must(t, req, err)
		return res.DocumentID
	}
	old, older := gr("gr-1", "1", 3), gr("gr-2", "2", 9)

	for _, c := range []struct {
		name, docType, given string
		notes                []string
		want                 string // "" = the day of the invoice
	}{
		{"nothing given", "FS", "", nil, ""},
		{"today given", "FS", day(0), nil, ""},
		{"earlier day", "FS", day(5), nil, day(5)},
		{"long ago is only a reminder", "FR", day(400), nil, day(400)},
		{"oldest of two delivery notes", "FT", "", []string{old, older}, day(9)},
		{"given day beats the delivery note", "FT", day(1), []string{old}, day(1)},
		{"today beats the delivery note", "FT", day(0), []string{old}, ""},
	} {
		in := manualOrder("s-"+c.name, c.docType)
		in.SupplyDate, in.DeliveryNoteIDs, in.ConfirmReinvoice = c.given, c.notes, true
		res, err := issueOrder(svc, in)
		must(t, c.name, err)
		mustEqual(t, c.name+" stored", queryText(t, db, storedSupply, res.DocumentID), c.want)
		mustEqual(t, c.name+" on paper", queryText(t, db, printedCompliance, res.DocumentID), c.want+"|")
		inSAFT := c.want
		if inSAFT == "" {
			inSAFT = day(0)
		}
		mustEqual(t, c.name+" in SAF-T", saftValues(saftInvoice(t, svc, res.InvoiceNo), "TaxPointDate"), inSAFT)
		snap, err := db.GetInvoiceEmailSnapshot(res.DocumentID)
		must(t, c.name, err)
		inEmail := ""
		if c.want != "" {
			inEmail = "Data dos bens/serviços: " + c.want
		}
		mustEqual(t, c.name+" in the e-mail", snap.CreditReason, inEmail)
	}

	numbers := queryText(t, db, `SELECT group_concat(last_number) FROM series`)
	for _, bad := range []string{day(-1), "2026-02-30", "ontem"} {
		in := manualOrder("bad-"+bad, "FS")
		in.SupplyDate = bad
		_, err := issueOrder(svc, in)
		wantCode(t, err, refusal.SupplyDateInvalid)
	}
	late := recovered("late", "FT", manual("xyz", "1", day(4)))
	late.SupplyDate = day(3)
	_, err := issueOrder(svc, late)
	wantCode(t, err, refusal.SupplyDateInvalid)
	mustEqual(t, "no number used", queryText(t, db, `SELECT group_concat(last_number) FROM series`), numbers)
	late.RequestID, late.SupplyDate = "late-2", day(6)
	res, err := issueOrder(svc, late)
	must(t, "recovered", err)
	mustEqual(t, "recovered", queryText(t, db, storedSupply, res.DocumentID), day(6))

	retry := manualOrder("retry", "FS")
	retry.SupplyDate = day(2)
	_, err = issueOrder(svc, retry)
	must(t, "retry", err)
	retry.SupplyDate = day(3)
	if _, err = issueOrder(svc, retry); !isConflict(err) {
		t.Fatal("same request, another day:", err)
	}
	mustEqual(t, "chain", chainErrors(t, db), "0")
}

func TestInvoiceAgainAfterFullCredit(t *testing.T) {
	db, svc, _, _ := seriesFixture(t)
	yesterday := time.Now().AddDate(0, 0, -1).Format(time.DateOnly)
	first := manualOrder("s-1", "FT")
	first.SupplyDate = yesterday
	orig, err := issueOrder(svc, first)
	must(t, "sale", err)
	again := func(req string, change func(*catalog.ManualIssueInput)) (*domain.IssueResult, error) {
		in := manualOrder(req, "FT")
		in.CorrectsInvoiceID = orig.DocumentID
		if change != nil {
			change(&in)
		}
		return issueOrder(svc, in)
	}
	canIssue := func() string {
		det, err := svc.GetInvoiceDetail(orig.DocumentID)
		must(t, "detail", err)
		return fmt.Sprint(det.CanIssueSaleFrom, len(det.ItemLines))
	}

	_, err = again("early", nil)
	wantCode(t, err, refusal.InvoiceAgainNotAllowed)
	_, err = credit(svc, "nc-1", orig.DocumentID, byAmount("5.00"))
	must(t, "part", err)
	_, err = again("part", nil)
	wantCode(t, err, refusal.InvoiceAgainNotAllowed)
	mustEqual(t, "button before", canIssue(), "false 0")
	nc, err := credit(svc, "nc-2", orig.DocumentID, byAmount("15.00"))
	must(t, "rest", err)
	mustEqual(t, "button after", canIssue(), "true 1")

	fixed, err := again("again", nil)
	must(t, "again", err)
	mustEqual(t, "paper", queryText(t, db, printedCompliance, fixed.DocumentID), yesterday+"|"+orig.InvoiceNo)
	xml := saftInvoice(t, svc, fixed.InvoiceNo)
	mustEqual(t, "SAF-T source", saftValues(xml, "OriginatingON"), orig.InvoiceNo)
	mustEqual(t, "SAF-T day", saftValues(xml, "TaxPointDate"), yesterday)
	snap, err := db.GetInvoiceEmailSnapshot(fixed.DocumentID)
	must(t, "email", err)
	mustEqual(t, "e-mail", snap.OriginalInvoiceNo+"|"+snap.CreditReason,
		orig.InvoiceNo+"|Corrige fatura creditada "+orig.InvoiceNo+". Data dos bens/serviços: "+yesterday)
	det, err := svc.GetInvoiceDetail(fixed.DocumentID)
	must(t, "detail", err)
	mustEqual(t, "detail", det.CorrectsInvoiceNo+"|"+strings.Join(det.SourceInvoiceNos, ","), orig.InvoiceNo+"|")

	// A second one is asked about, not forbidden: the sale may be split.
	_, err = again("second", nil)
	wantCode(t, err, refusal.InvoicedAgain)
	second, err := again("second", func(in *catalog.ManualIssueInput) { in.ConfirmInvoiceAgain = true })
	must(t, "second", err)
	det, err = svc.GetInvoiceDetail(orig.DocumentID)
	must(t, "detail", err)
	mustEqual(t, "issued again as", strings.Join(det.LinkedSaleInvoiceNos, ","), fixed.InvoiceNo+","+second.InvoiceNo)

	// Without the credit note the customer would be charged twice.
	if _, err = annul(svc, "annul-nc", nc.DocumentID); err == nil {
		t.Fatal("credit note annulled although the sale was issued again")
	}
	// The wrong buyer on the new invoice: the link and the day go along.
	corrected, err := correct(svc, "fix", fixed.DocumentID, "503504564", "Certa Lda")
	must(t, "correct", err)
	mustEqual(t, "corrected paper", queryText(t, db, printedCompliance, corrected.DocumentID), yesterday+"|"+orig.InvoiceNo)
	mustEqual(t, "corrected SAF-T", saftValues(saftInvoice(t, svc, corrected.InvoiceNo), "OriginatingON"), fixed.InvoiceNo+","+orig.InvoiceNo)

	for _, id := range []string{corrected.DocumentID, second.DocumentID} {
		_, err = annul(svc, "annul-"+id, id)
		must(t, "annul", err)
	}
	_, err = again("free again", nil)
	must(t, "nothing valid left, no question", err)

	gone := manualOrder("gone", "FT")
	gone.CorrectsInvoiceID = "no-such-invoice"
	_, err = issueOrder(svc, gone)
	wantCode(t, err, service.ErrCodeNotFound)
	mustEqual(t, "chain", chainErrors(t, db), "0")

	rep, err := db.VerifySeriesIntegrity(store.VerifySeriesIntegrityOptions{})
	if err != nil || !rep.OK {
		t.Fatalf("%+v %v", rep, err)
	}
}
