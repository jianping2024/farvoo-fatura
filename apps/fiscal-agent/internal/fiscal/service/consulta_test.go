package service_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/billsync"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

const (
	dishA = "M|Menu|13.00|2|11.00|22.00|0.00|22.00"
	dishB = "V|Vinho|23.00|1|12.30|12.30|0.00|12.30"
)

// billOf is the bill one meal (table session) asks for; id is one press of the print button.
func billOf(t *testing.T, id, session string, lines ...string) billsync.Ticket {
	t.Helper()
	tk := ticketOf(t, id, "CM", lines...)
	tk.SourceSaleID, tk.TableSessionIDs = "bill-"+session, []string{session}
	tk.PaymentMethod, tk.PaymentLines = "", nil
	return tk
}

func paidOf(t *testing.T, id string, sessions []string, lines ...string) billsync.Ticket {
	t.Helper()
	tk := ticketOf(t, id, "FS", lines...)
	tk.TableSessionIDs = sessions
	return tk
}

func seedConsulta(t *testing.T) (*store.DB, *service.FiscalService) {
	t.Helper()
	db, svc := seedService(t)
	if err := db.UpsertActiveSeries("store-demo-001", "CM", "CM2026DEMO01", "CMVAL1234", 2026); err != nil {
		t.Fatal(err)
	}
	return db, svc
}

func jobsOf(t *testing.T, db *store.DB, docID string) string {
	t.Helper()
	return queryText(t, db, `SELECT print_purpose FROM local_print_jobs WHERE invoice_id = ? ORDER BY rowid`, docID)
}

func consultasOf(t *testing.T, svc *service.FiscalService, docID string) string {
	t.Helper()
	d, err := svc.GetInvoiceDetail(docID)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(d.LinkedConsultaNos, ",")
}

func annulCM(svc *service.FiscalService, reqID, docID string) error {
	_, err := svc.AnnulConsultaMesa(context.Background(), domain.AnnulWorkingDocRequest{
		RequestID: reqID, DocumentID: docID, OperatorID: "op-demo-cashier", Reason: "Mesa errada",
	})
	return err
}

func TestRestaurantBillReprintsUntilItChanges(t *testing.T) {
	db, svc := seedConsulta(t)
	first := issueTicket(t, svc, billOf(t, "c-1", "s-1", dishA))
	if first.DocumentType != domain.DocumentCM || first.InvoiceNo != "CM CM2026DEMO01/1" || first.DocumentStatus != "N" || first.IdempotentHit {
		t.Fatalf("%+v", first)
	}
	mustEqual(t, "amounts", queryText(t, db, invoiceMoney, first.DocumentID), "22.00|19.47|2.53")
	mustEqual(t, "payments", queryText(t, db, `SELECT COUNT(*) FROM invoice_payments`), "0")

	// The network drops and the same press arrives again: nothing more is printed.
	if again := issueTicket(t, svc, billOf(t, "c-1", "s-1", dishA)); again.DocumentID != first.DocumentID {
		t.Fatalf("resent: %+v", again)
	}
	mustEqual(t, "after resend", jobsOf(t, db, first.DocumentID), "ORIGINAL")

	// Pressed again, at another table by now: a second copy, no new number, and only one per press.
	moved := billOf(t, "c-2", "s-1", dishA)
	moved.TableDisplayName = "B-09"
	for i := 0; i < 2; i++ {
		if again := issueTicket(t, svc, moved); again.DocumentID != first.DocumentID {
			t.Fatalf("unchanged bill got %+v", again)
		}
	}
	mustEqual(t, "after a second press", jobsOf(t, db, first.DocumentID), "ORIGINAL\nREPRINT")

	second := issueTicket(t, svc, billOf(t, "c-3", "s-1", dishA, dishB))
	mustEqual(t, "after adding a dish", second.InvoiceNo, "CM CM2026DEMO01/2")
	mustEqual(t, "old one", queryText(t, db, `SELECT document_status FROM invoices WHERE id = ?`, first.DocumentID), "N")
	d, err := svc.GetInvoiceDetail(second.DocumentID)
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "previous", d.PreviousConsultaNo, first.InvoiceNo)
	if !strings.Contains(queryText(t, db, `SELECT payload_json FROM local_print_jobs WHERE invoice_id = ?`, second.DocumentID), first.InvoiceNo) {
		t.Fatal("the paper does not name the previous bill")
	}

	// The dish is taken off again: what was /1 is not the current bill any more.
	third := issueTicket(t, svc, billOf(t, "c-4", "s-1", dishA))
	mustEqual(t, "after removing the dish", third.InvoiceNo, "CM CM2026DEMO01/3")

	// Another table with the same food is another bill.
	other := issueTicket(t, svc, billOf(t, "c-5", "s-2", dishA))
	mustEqual(t, "other table", other.InvoiceNo, "CM CM2026DEMO01/4")

	inv := issueTicket(t, svc, paidOf(t, "t-1", []string{"s-1"}, dishA))
	mustEqual(t, "invoice names", consultasOf(t, svc, inv.DocumentID), "CM CM2026DEMO01/1,CM CM2026DEMO01/2,CM CM2026DEMO01/3")
	mustEqual(t, "statuses", queryText(t, db, `SELECT group_concat(document_status, '') FROM (SELECT document_status FROM invoices WHERE document_type = 'CM' ORDER BY sequence_number)`), "FFFN")
}

func TestSplitAndMergedMealsNameEveryBill(t *testing.T) {
	db, svc := seedConsulta(t)
	a := issueTicket(t, svc, billOf(t, "c-1", "s-1", dishA, dishB))
	voided := issueTicket(t, svc, billOf(t, "c-2", "s-2", dishB))
	b := issueTicket(t, svc, billOf(t, "c-3", "s-2", dishA))
	if err := annulCM(svc, "a-1", voided.DocumentID); err != nil {
		t.Fatal(err)
	}
	want := a.InvoiceNo + "," + b.InvoiceNo
	one := issueTicket(t, svc, paidOf(t, "t-1", []string{"s-1", "s-2"}, dishA))
	two := issueTicket(t, svc, paidOf(t, "t-2", []string{"s-1", "s-2"}, dishB))
	mustEqual(t, "first guest", consultasOf(t, svc, one.DocumentID), want)
	mustEqual(t, "second guest", consultasOf(t, svc, two.DocumentID), want)

	// The bill stays invoiced while one of the two invoices is valid.
	status := func() string {
		return queryText(t, db, `SELECT document_status FROM invoices WHERE id = ?`, a.DocumentID)
	}
	if _, err := annul(svc, "a-2", one.DocumentID); err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "one invoice annulled", status(), "F")
	fixed, err := correct(svc, "k-1", two.DocumentID, "503504564", "Certa Lda")
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "corrected invoice", consultasOf(t, svc, fixed.DocumentID), want)
	mustEqual(t, "after correcting", status(), "F")
	wantCode(t, annulCM(svc, "a-3", a.DocumentID), service.ErrCodeAnnulNotAllowed)
	if _, err := annul(svc, "a-4", fixed.DocumentID); err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "both annulled", status(), "N")
}

// Tickets of a restaurant that does not send the meal yet, and of a shop without a CM series.
func TestTicketsWithoutMealsAndShopsWithoutSeries(t *testing.T) {
	_, svc := seedService(t)
	_, err := svc.ProcessBillSyncJob(context.Background(), jobOf(t, billOf(t, "c-1", "s-1", dishA)))
	if ie := billsync.AsIngestError(err); ie == nil || ie.Code != service.ErrCodeSeriesMissing {
		t.Fatalf("no CM series: %v", err)
	}
	_, err = issueOrder(svc, manualOrder("m-1", "CM"))
	wantCode(t, err, service.ErrCodeSeriesMissing)
	for _, sessions := range [][]string{nil, {"s-1"}} {
		inv := issueTicket(t, svc, paidOf(t, "t-"+strings.Join(sessions, ""), sessions, dishA))
		mustEqual(t, "links", consultasOf(t, svc, inv.DocumentID), "")
	}
}

func TestRestaurantBillIsRefusedWhole(t *testing.T) {
	db, svc := seedConsulta(t)
	for name, c := range map[string]struct {
		code string
		edit func(*billsync.Ticket)
	}{
		"payment":        {billsync.CodeValidationFailed, func(k *billsync.Ticket) { k.PaymentMethod = "CASH" }},
		"no meal":        {billsync.CodeValidationFailed, func(k *billsync.Ticket) { k.TableSessionIDs = nil }},
		"blank meal":     {billsync.CodeValidationFailed, func(k *billsync.Ticket) { k.TableSessionIDs = []string{" "} }},
		"wrong total":    {billsync.CodeValidationFailed, func(k *billsync.Ticket) { k.GrossTotal = "21.00" }},
		"no item code":   {billsync.CodeEmptyItemCode, func(k *billsync.Ticket) { k.Lines[0].ItemCode = "" }},
		"no rate":        {billsync.CodeInvalidVATRate, func(k *billsync.Ticket) { k.Lines[0].VATRate = "" }},
		"0% no reason":   {billsync.CodeInvalidVATRate, func(k *billsync.Ticket) { k.Lines[0].VATRate = "0.00" }},
		"old contract":   {billsync.CodeUnsupportedContract, func(k *billsync.Ticket) { k.ContractVersion = 1 }},
		"too many meals": {billsync.CodeValidationFailed, func(k *billsync.Ticket) { k.TableSessionIDs = strings.Split(strings.Repeat("s,", 101)+"s", ",") }},
	} {
		tk := billOf(t, "bad-"+name, "s-1", dishA)
		c.edit(&tk)
		_, err := svc.ProcessBillSyncJob(context.Background(), jobOf(t, tk))
		if ie := billsync.AsIngestError(err); ie == nil || ie.Code != c.code {
			t.Errorf("%s: %v, want %s", name, err, c.code)
		}
	}
	mustEqual(t, "documents", queryText(t, db, `SELECT COUNT(*) FROM invoices`), "0")
	mustEqual(t, "series", queryText(t, db, `SELECT last_number FROM series WHERE document_type = 'CM'`), "0")
}

func TestManualBillBecomesInvoiceButRestaurantBillDoesNot(t *testing.T) {
	db, svc := seedConsulta(t)
	cm, err := issueOrder(svc, manualOrder("m-1", "CM"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := svc.GetInvoiceDetail(cm.DocumentID)
	if err != nil || !d.CanIssueSaleFrom || len(d.ItemLines) != 1 {
		t.Fatalf("manual bill: %+v %v", d, err)
	}
	restaurant := issueTicket(t, svc, billOf(t, "c-1", "s-1", dishA))
	if d, err := svc.GetInvoiceDetail(restaurant.DocumentID); err != nil || d.CanIssueSaleFrom {
		t.Fatalf("restaurant bill can be invoiced here: %v", err)
	}
	sale := manualOrder("s-1", "FT")
	sale.ConsultaIDs = []string{restaurant.DocumentID}
	_, err = issueOrder(svc, sale)
	wantCode(t, err, service.ErrCodeConsultaNotAllowed)
	sale.ConsultaIDs = []string{"nope"}
	_, err = issueOrder(svc, sale)
	wantCode(t, err, service.ErrCodeNotFound)
	pf, err := issueOrder(svc, manualOrder("pf-1", "PF"))
	if err != nil {
		t.Fatal(err)
	}
	sale.ConsultaIDs = []string{pf.DocumentID}
	_, err = issueOrder(svc, sale)
	wantCode(t, err, service.ErrCodeConsultaNotAllowed)
	mustEqual(t, "refused sales left nothing", queryText(t, db, `SELECT COUNT(*) FROM invoices WHERE document_type = 'FT'`), "0")

	sale.ConsultaIDs = []string{cm.DocumentID}
	inv, err := issueOrder(svc, sale)
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "invoice names", consultasOf(t, svc, inv.DocumentID), cm.InvoiceNo)
	if d, _ := svc.GetInvoiceDetail(cm.DocumentID); strings.Join(d.LinkedSaleInvoiceNos, ",") != inv.InvoiceNo || d.DocumentStatus != "F" {
		t.Fatalf("%+v", d)
	}
	var ce *service.CodedError
	if err := annulCM(svc, "a-1", cm.DocumentID); !errors.As(err, &ce) || ce.Code != service.ErrCodeAnnulNotAllowed {
		t.Fatalf("invoiced bill annulled: %v", err)
	}
}

func TestAnnulBillNeedsPermissionAndReason(t *testing.T) {
	db, svc := seedConsulta(t)
	cm := issueTicket(t, svc, billOf(t, "c-1", "s-1", dishA))
	signed := `SELECT invoice_no, hash, qr_content, gross_total FROM invoices WHERE id = ?`
	before := queryText(t, db, signed, cm.DocumentID)
	if _, err := db.SQL.Exec(`UPDATE operators SET can_issue_nc = 0`); err != nil {
		t.Fatal(err)
	}
	wantCode(t, annulCM(svc, "a-1", cm.DocumentID), service.ErrCodeNotePermission)
	if _, err := db.SQL.Exec(`UPDATE operators SET can_issue_nc = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AnnulConsultaMesa(context.Background(), domain.AnnulWorkingDocRequest{RequestID: "a-2", DocumentID: cm.DocumentID, OperatorID: "op-demo-cashier"}); err == nil {
		t.Fatal("annulled without a reason")
	}
	for i := 0; i < 2; i++ { // the second time is a retry
		if err := annulCM(svc, "a-3", cm.DocumentID); err != nil {
			t.Fatal(err)
		}
	}
	mustEqual(t, "signed data", queryText(t, db, signed, cm.DocumentID), before)
	mustEqual(t, "waiting copy", queryText(t, db, `SELECT job_status FROM local_print_jobs WHERE invoice_id = ?`, cm.DocumentID), "FAILED")
	if _, err := svc.ReprintDocument(context.Background(), cm.DocumentID, "op-demo-cashier", "st-uat"); err == nil {
		t.Fatal("annulled bill reprinted")
	}
	// The table asks again: the annulled one is neither reprinted nor named.
	next := issueTicket(t, svc, billOf(t, "c-2", "s-1", dishA))
	mustEqual(t, "next", next.InvoiceNo, "CM CM2026DEMO01/2")
	if d, _ := svc.GetInvoiceDetail(next.DocumentID); d.PreviousConsultaNo != "" {
		t.Fatalf("names the annulled %s", d.PreviousConsultaNo)
	}
}

func TestBillsInSAFTAndOutOfTakings(t *testing.T) {
	db, svc := seedConsulta(t)
	a := issueTicket(t, svc, billOf(t, "c-1", "s-1", dishA))
	b := issueTicket(t, svc, billOf(t, "c-2", "s-1", dishA, dishB))
	inv := issueTicket(t, svc, paidOf(t, "t-1", []string{"s-1"}, dishA, dishB))
	sum, err := svc.InvoiceRevenueSummary(store.InvoiceRevenueSummaryQuery{})
	if err != nil || sum.InvoiceCount != 1 || sum.GrossNetSum != "34.30" {
		t.Fatalf("takings %+v %v", sum, err)
	}
	day := queryText(t, db, `SELECT invoice_date FROM invoices WHERE id = ?`, a.DocumentID)
	docs, err := db.LoadSAFTWorkingDocumentsForPeriod("store-demo-001", day, day)
	if err != nil || len(docs) != 2 {
		t.Fatalf("%d working documents, %v", len(docs), err)
	}
	if docs[0].WorkType != "CM" || docs[0].WorkStatus != "F" || len(docs[0].OrderReferences) != 0 {
		t.Fatalf("%+v", docs[0])
	}
	mustEqual(t, "second bill comes from", docs[1].OrderReferences[0].OriginatingON, a.InvoiceNo)
	sales, err := db.LoadSAFTInvoicesForPeriod("store-demo-001", day, day)
	if err != nil || len(sales) != 1 || sales[0].InvoiceNo != inv.InvoiceNo {
		t.Fatalf("%+v %v", sales, err)
	}
	var refs bytes.Buffer
	if err := json.NewEncoder(&refs).Encode(sales[0].OrderReferences); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{a.InvoiceNo, b.InvoiceNo, day} {
		if !strings.Contains(refs.String(), want) {
			t.Errorf("sale does not name %s: %s", want, refs.String())
		}
	}
}
