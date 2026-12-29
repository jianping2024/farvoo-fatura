package service_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

func receiptMixed(svc *service.FiscalService, reqID, docID, amount, cash string) (*domain.IssueResult, error) {
	return svc.IssueReceipt(context.Background(), domain.ReceiptRequest{
		RequestID: reqID, OriginalInvoiceID: docID, OperatorID: "op-demo-cashier", StationID: "st-uat",
		FiscalTerminalID: domain.LoopbackFiscalTerminalID, FiscalTerminalLabel: "127.0.0.1",
		Amount: amount, ReceiveFull: amount == "", PaymentMethod: domain.PaymentMixed, CashPart: cash,
	})
}

func refusedCashPart(err error) bool {
	e := refusal.As(err)
	return e != nil && e.Code == refusal.CashPartInvalid
}

func receivedText(rs []store.SAFTReceived) string {
	var out []string
	for _, r := range rs {
		out = append(out, r.Method+" "+r.Amount+" "+r.Date)
	}
	return strings.Join(out, "; ")
}

// received is what SAF-T says was paid for a document, invoice or receipt.
func received(t *testing.T, db *store.DB, docID string) string {
	t.Helper()
	invoices, err := db.LoadSAFTInvoicesForPeriod("store-demo-001", "2000-01-01", "2999-12-31")
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range invoices {
		if i.ID == docID {
			return receivedText(i.Received)
		}
	}
	receipts, err := db.LoadSAFTPaymentsForPeriod("store-demo-001", "2000-01-01", "2999-12-31")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range receipts {
		if p.ID == docID {
			return receivedText(p.Received)
		}
	}
	t.Fatalf("%s is not in SAF-T", docID)
	return ""
}

func setDay(t *testing.T, db *store.DB, docID, day string) {
	t.Helper()
	if _, err := db.SQL.Exec(`UPDATE invoices SET invoice_date = ? WHERE id = ?`, day, docID); err != nil {
		t.Fatal(err)
	}
}

func TestSAFTSaysWhatWasPaidAtTheSale(t *testing.T) {
	db, svc := seedService(t)
	for _, c := range []struct{ name, method, tendered, cash, want string }{
		{"cash", "CASH", "", "", "CASH 20.00 2026-01-10"},
		{"cash with change", "CASH", "50", "", "CASH 20.00 2026-01-10"},
		{"card", "CARD", "", "", "CARD 20.00 2026-01-10"},
		{"mb way", "MBWAY", "", "", "MBWAY 20.00 2026-01-10"},
		{"mixed", "MIXED", "", "5,50", "CASH 5.50 2026-01-10; MULTIBANCO 14.50 2026-01-10"},
		{"mixed, amounts not typed", "MIXED", "", "", "MIXED 20.00 2026-01-10"},
		{"mixed, all cash", "MIXED", "", "20", "CASH 20.00 2026-01-10"},
		{"mixed, no cash", "MIXED", "", "0", "MULTIBANCO 20.00 2026-01-10"},
		{"on account", "ACCOUNT", "", "", ""},
	} {
		in := manualOrder("s-"+c.name, "FT")
		in.PaymentMethod, in.Tendered, in.CashPart = c.method, c.tendered, strings.ReplaceAll(c.cash, ",", ".")
		inv, err := issueOrder(svc, in)
		if err != nil {
			t.Fatal(c.name, err)
		}
		setDay(t, db, inv.DocumentID, "2026-01-10")
		mustEqual(t, c.name, received(t, db, inv.DocumentID), c.want)
	}
	for _, cash := range []string{"-1", "20.01", "abc"} {
		in := manualOrder("bad "+cash, "FT")
		in.PaymentMethod, in.CashPart = "MIXED", cash
		if _, err := issueOrder(svc, in); !refusedCashPart(err) {
			t.Fatalf("%s: %v", cash, err)
		}
	}
}

func TestSAFTFollowsLaterReceipts(t *testing.T) {
	db, svc := seedService(t)
	in := manualOrder("s-1", "FT")
	in.PaymentMethod = "ACCOUNT"
	inv, err := issueOrder(svc, in)
	if err != nil {
		t.Fatal(err)
	}
	setDay(t, db, inv.DocumentID, "2026-01-10")
	r1, err := receipt(svc, "rg-1", inv.DocumentID, "5.00")
	if err != nil {
		t.Fatal(err)
	}
	setDay(t, db, r1.DocumentID, "2026-02-01")
	if _, err := receiptMixed(svc, "rg-bad", inv.DocumentID, "", "15.01"); !refusedCashPart(err) {
		t.Fatalf("cash part above the receipt: %v", err)
	}
	r2, err := receiptMixed(svc, "rg-2", inv.DocumentID, "", "4")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := receiptMixed(svc, "rg-2", inv.DocumentID, "", "4"); err != nil || again.DocumentID != r2.DocumentID {
		t.Fatalf("retry: %+v %v", again, err)
	}
	if _, err := receiptMixed(svc, "rg-2", inv.DocumentID, "", "3"); !isConflict(err) {
		t.Fatalf("same request, other cash part: %v", err)
	}
	setDay(t, db, r2.DocumentID, "2026-03-01")
	const split = "CASH 4.00 2026-03-01; MULTIBANCO 11.00 2026-03-01"
	mustEqual(t, "receipt", received(t, db, r2.DocumentID), split)
	mustEqual(t, "invoice", received(t, db, inv.DocumentID), "CASH 5.00 2026-02-01; "+split)

	if _, err := annul(svc, "a-1", r1.DocumentID); err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "one receipt annulled", received(t, db, inv.DocumentID), split)

	fixed, err := correct(svc, "c-1", inv.DocumentID, "503504564", "Certa Lda")
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "corrected invoice", received(t, db, fixed.DocumentID), split)
	again, err := correct(svc, "c-2", fixed.DocumentID, "509442013", "Outra Lda")
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "corrected twice", received(t, db, again.DocumentID), split)
}

func TestCorrectedSaleKeepsThePaymentDay(t *testing.T) {
	db, svc := seedService(t)
	in := manualOrder("s-1", "FS")
	in.PaymentMethod, in.CashPart = "MIXED", "5"
	inv, err := issueOrder(svc, in)
	if err != nil {
		t.Fatal(err)
	}
	setDay(t, db, inv.DocumentID, "2026-01-10")
	fixed, err := correct(svc, "c-1", inv.DocumentID, "503504564", "Certa Lda")
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "payment", received(t, db, fixed.DocumentID), "CASH 5.00 2026-01-10; MULTIBANCO 15.00 2026-01-10")
}

func TestNotesAndFreeSalesHaveNoPayment(t *testing.T) {
	db, svc := seedService(t)
	in := manualOrder("s-1", "FT")
	in.PaymentMethod, in.CashPart = "MIXED", "5"
	inv, err := issueOrder(svc, in)
	if err != nil {
		t.Fatal(err)
	}
	nc, err := svc.IssueCreditNote(context.Background(), domain.CreditNoteRequest{
		RequestID: "nc-1", OriginalInvoiceID: inv.DocumentID, OperatorID: "op-demo-cashier", StationID: "st-uat",
		FiscalTerminalID: domain.LoopbackFiscalTerminalID, FiscalTerminalLabel: "127.0.0.1", Reason: "Devolução", CreditFull: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "credit note", received(t, db, nc.DocumentID), "")
	mustEqual(t, "its payment row", queryText(t, db, paidRows, nc.DocumentID), "MIXED20.00")
	if _, err := db.SQL.Exec(`UPDATE invoice_payments SET amount = '0.00' WHERE invoice_id = ?`, inv.DocumentID); err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "nothing to pay", received(t, db, inv.DocumentID), "")
}

func TestRecoveredSaleIsPaidOnItsOwnDay(t *testing.T) {
	db, svc, _, _ := seriesFixture(t)
	in := recovered("m-1", "FT", manual("A", "7", "2026-02-20"))
	in.PaymentMethod, in.CashPart = "MIXED", "5"
	inv, err := issueOrder(svc, in)
	if err != nil {
		t.Fatal(err)
	}
	day := queryText(t, db, `SELECT invoice_date FROM invoices WHERE id = ?`, inv.DocumentID)
	mustEqual(t, "day", day, "2026-02-20")
	mustEqual(t, "payment", received(t, db, inv.DocumentID), "CASH 5.00 "+day+"; MULTIBANCO 15.00 "+day)
}

func TestMixedSaleInListsAndRevenue(t *testing.T) {
	db, svc := seedService(t)
	in := manualOrder("s-1", "FS")
	in.PaymentMethod, in.CashPart = "MIXED", "5"
	if _, err := issueOrder(svc, in); err != nil {
		t.Fatal(err)
	}
	sum, err := db.InvoiceRevenueSummary(store.InvoiceRevenueSummaryQuery{StoreID: "store-demo-001"})
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "revenue", sum.GrossNetSum+" "+sum.CashGrossSum+" "+sum.NonCashGrossSum, "20.00 5.00 15.00")
	xml := buildSAFT(t, db)
	got := regexp.MustCompile(`(?s)<GrossTotal>.*?</DocumentTotals>`).FindString(xml)
	pay := func(code, amount string) string {
		return "<Payment>\n<PaymentMechanism>" + code + "</PaymentMechanism>\n<PaymentAmount>" + amount + "</PaymentAmount>\n"
	}
	if !strings.Contains(got, pay("NU", "5.00")) || !strings.Contains(got, pay("MB", "15.00")) {
		t.Fatal(got)
	}
}
