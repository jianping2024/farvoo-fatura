package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/billsync"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
)

// Every way to issue stops at a doubtful clock, takes no number, and goes on after one confirmation.
func TestDoubtfulClockStopsEveryDocument(t *testing.T) {
	db, svc := seedConsulta(t)
	transport := &captureTransport{}
	svc.SetTransportClient(transport)
	if err := svc.UpsertATCredentials("store-demo-001", "517535009/1", "pw"); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"PF", "GR", "GT", "NC", "ND", "RG"} {
		if err := db.UpsertActiveSeries("store-demo-001", s, s+"2026CLK1", s+"VAL1234", 2026); err != nil {
			t.Fatal(err)
		}
	}
	order := manualOrder("s-0", "FT")
	order.PaymentMethod = "ACCOUNT"
	var bills []string
	for _, req := range []string{"s-0", "s-00", "s-000"} {
		order.RequestID = req
		inv, err := issueOrder(svc, order)
		if err != nil {
			t.Fatal(err)
		}
		bills = append(bills, inv.DocumentID)
	}
	manual := func(docType string) func() error {
		return func() error {
			in := manualOrder("s-"+docType, docType)
			if docType == "GT" {
				in.MovementPurpose = domain.MovementPurposeCustomer
			}
			_, err := issueOrder(svc, in)
			return err
		}
	}
	ways := map[string]func() error{
		"FT": manual("FT"), "FS": manual("FS"), "FR": manual("FR"), "PF": manual("PF"), "CM": manual("CM"), "GR": manual("GR"), "GT": manual("GT"),
		"NC":    func() error { _, err := credit(svc, "nc", bills[0], byAmount("1.00")); return err },
		"ND":    func() error { _, err := debit(svc, "nd", bills[1], "1.00"); return err },
		"RG":    func() error { _, err := receipt(svc, "rg", bills[1], "1.00"); return err },
		"annul": func() error { _, err := annul(svc, "a", bills[2]); return err },
		"correct": func() error {
			_, err := correct(svc, "c", bills[0], "503504564", "Outra Lda")
			return err
		},
	}
	db.SetNetworkTime(func() (time.Time, bool) { return time.Now().AddDate(0, -2, 0), true })
	const numbers = `SELECT group_concat(last_number) FROM (SELECT last_number FROM series ORDER BY id)`
	before := queryText(t, db, numbers)
	for name, issue := range ways {
		if err := issue(); refusal.As(err) == nil || refusal.As(err).Code != refusal.ClockUnverified {
			t.Errorf("%s: %v", name, err)
		}
	}
	mustEqual(t, "numbers", queryText(t, db, numbers), before)
	if len(transport.docs) != 0 {
		t.Fatalf("AT was told about a document that was not issued")
	}
	if err := svc.ConfirmClock("op-demo-cashier"); err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "audit", queryText(t, db, `SELECT COUNT(*) FROM audit_log WHERE action = 'CLOCK_CONFIRM' AND detail_json LIKE '%network_mismatch%'`), "1")
	delete(ways, "correct") // bills[0] gets its credit note now
	for name, issue := range ways {
		if err := issue(); err != nil {
			t.Errorf("%s after confirming: %v", name, err)
		}
	}
}

// A restaurant bill cannot answer a question: it fails with the reason, and goes through when sent again.
func TestRestaurantBillWaitsForTheClock(t *testing.T) {
	db, svc := seedService(t)
	db.SetNetworkTime(func() (time.Time, bool) { return time.Now().AddDate(0, -2, 0), true })
	job := jobOf(t, ticketOf(t, "t-1", "FS", "M|Menu|13.00|2|11.00|22.00|2.00|20.00"))
	_, err := svc.ProcessBillSyncJob(context.Background(), job)
	if err == nil || !strings.Contains(err.Error(), "confirm it in the invoicing program") {
		t.Fatalf("got %v", err)
	}
	if ie := billsync.AsIngestError(err); ie == nil || ie.Code != refusal.ClockUnverified {
		t.Fatalf("the restaurant must be told it is the clock: %v", err)
	}
	if err := svc.ConfirmClock("op-demo-cashier"); err != nil {
		t.Fatal(err)
	}
	res, err := svc.ProcessBillSyncJob(context.Background(), job)
	if err != nil || !strings.HasSuffix(res.InvoiceNo, "/1") {
		t.Fatalf("%+v %v", res, err)
	}
}

// A delivery note may be invoiced in parts; the second invoice asks, and annulled ones do not count.
func TestDeliveryNoteInvoicedAgainAsks(t *testing.T) {
	db, svc := seedService(t)
	svc.SetTransportClient(&captureTransport{})
	if err := svc.UpsertATCredentials("store-demo-001", "517535009/1", "pw"); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertActiveSeries("store-demo-001", "GR", "GR2026ASK1", "GRVAL1234", 2026); err != nil {
		t.Fatal(err)
	}
	gr, err := issueOrder(svc, manualOrder("gr", "GR"))
	if err != nil {
		t.Fatal(err)
	}
	invoice := func(req string, confirmed bool) (*domain.IssueResult, error) {
		in := manualOrder(req, "FT")
		in.DeliveryNoteIDs, in.ConfirmReinvoice = []string{gr.DocumentID}, confirmed
		return issueOrder(svc, in)
	}
	first, err := invoice("s-1", false)
	if err != nil {
		t.Fatal(err)
	}
	_, err = invoice("s-2", false)
	wantCode(t, err, refusal.DeliveryInvoiced)
	mustEqual(t, "no number taken", queryText(t, db, `SELECT last_number FROM series WHERE document_type = 'FT'`), "1")
	d, err := svc.GetInvoiceDetail(gr.DocumentID)
	if err != nil || d.InvoicedGrossTotal != "20.00" || d.RemainingToInvoice != "0.00" || !d.CanIssueSaleFrom {
		t.Fatalf("%+v %v", d, err)
	}
	second, err := invoice("s-2", true)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := invoice("s-2", false); err != nil || again.DocumentID != second.DocumentID {
		t.Fatalf("a retry returns the same invoice: %+v %v", again, err)
	}
	if _, err := correct(svc, "fix", second.DocumentID, "503504564", "Outra Lda"); err != nil {
		t.Fatalf("a wrong buyer can be corrected without a question: %v", err)
	}
	last := queryText(t, db, `SELECT id FROM invoices WHERE document_type = 'FT' AND document_status = 'SIGNED' AND id <> ?`, first.DocumentID)
	for i, id := range []string{first.DocumentID, last} {
		if _, err := annul(svc, []string{"a-1", "a-2"}[i], id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := invoice("s-3", false); err != nil {
		t.Fatalf("nothing valid invoices it any more: %v", err)
	}
}
