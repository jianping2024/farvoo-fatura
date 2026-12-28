package service_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/saft"
	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

func debit(svc *service.FiscalService, reqID, docID, amount string) (*domain.IssueResult, error) {
	return svc.IssueDebitNote(context.Background(), domain.DebitNoteRequest{
		RequestID: reqID, OriginalInvoiceID: docID, OperatorID: "op-demo-cashier", StationID: "st-uat",
		FiscalTerminalID: domain.LoopbackFiscalTerminalID, FiscalTerminalLabel: "127.0.0.1", Reason: "Acerto",
		Lines: []domain.CreditLineRequest{byAmount(amount)},
	})
}

const balance = `SELECT document_status, credited_gross_total, debited_gross_total, received_gross_total FROM invoices WHERE id = ?`

// Despacho 8632/2014, 3.3.8: the note is annulled first, then the invoice can be.
func TestAnnulNoteFreesTheInvoice(t *testing.T) {
	notes := map[string]func(*service.FiscalService, string, string) (*domain.IssueResult, error){
		"NC partial": func(s *service.FiscalService, req, id string) (*domain.IssueResult, error) {
			return credit(s, req, id, byAmount("5.00"))
		},
		"NC full": func(s *service.FiscalService, req, id string) (*domain.IssueResult, error) { return credit(s, req, id) },
		"ND": func(s *service.FiscalService, req, id string) (*domain.IssueResult, error) {
			return debit(s, req, id, "5.00")
		},
	}
	for name, issue := range notes {
		t.Run(name, func(t *testing.T) {
			db, svc := seedService(t)
			inv, err := issueOrder(svc, manualOrder("s-1", "FT")) // 20.00
			if err != nil {
				t.Fatal(err)
			}
			clean := queryText(t, db, balance, inv.DocumentID)
			note, err := issue(svc, "note-1", inv.DocumentID)
			if err != nil {
				t.Fatal(err)
			}
			withNote := queryText(t, db, balance, inv.DocumentID)
			signed := queryText(t, db, signedRow, note.DocumentID)
			_, err = annul(svc, "a-inv", inv.DocumentID)
			wantCode(t, err, service.ErrCodeAnnulHasNotes)

			unticked := annulReq("a-note", note.DocumentID)
			unticked.OriginalRecovered = false
			_, err = svc.AnnulIssued(context.Background(), unticked)
			wantCode(t, err, refusal.OriginalNotRecovered)

			res, err := annul(svc, "a-note", note.DocumentID)
			if err != nil || res.DocumentStatus != domain.WorkStatusAnnulled {
				t.Fatalf("%+v %v", res, err)
			}
			mustEqual(t, "invoice as before the note", queryText(t, db, balance, inv.DocumentID), clean)
			mustEqual(t, "signed content", queryText(t, db, signedRow, note.DocumentID), signed)
			if again, err := annul(svc, "a-note", note.DocumentID); err != nil || !again.IdempotentHit {
				t.Fatalf("double click: %+v %v", again, err)
			}
			mustEqual(t, "audit once", queryText(t, db, `SELECT COUNT(*) FROM audit_log WHERE action = 'DOCUMENT_ANNUL'`), "1")
			if again, err := issue(svc, "note-1", inv.DocumentID); err != nil || again.DocumentID != note.DocumentID {
				t.Fatalf("the old request must not issue again: %+v %v", again, err)
			}
			sum, err := svc.InvoiceRevenueSummary(store.InvoiceRevenueSummaryQuery{})
			if err != nil || sum.GrossNetSum != "20.00" || sum.InvoiceCount != 1 {
				t.Fatalf("revenue: %+v %v", sum, err)
			}

			second, err := issue(svc, "note-2", inv.DocumentID)
			if err != nil || second.DocumentID == note.DocumentID {
				t.Fatalf("the right note after the wrong one: %+v %v", second, err)
			}
			mustEqual(t, "balance counts the valid note only", queryText(t, db, balance, inv.DocumentID), withNote)
			if _, err := annul(svc, "a-note-2", second.DocumentID); err != nil {
				t.Fatal(err)
			}
			if _, err := annul(svc, "a-inv", inv.DocumentID); err != nil {
				t.Fatalf("invoice after its notes: %v", err)
			}
			_, err = annul(svc, "a-again", second.DocumentID)
			if err != nil {
				t.Fatalf("a second dialog returns the first result: %v", err)
			}
		})
	}
}

func TestAnnulOneOfTwoNotes(t *testing.T) {
	db, svc := seedService(t)
	inv, err := issueOrder(svc, manualOrder("s-1", "FT"))
	if err != nil {
		t.Fatal(err)
	}
	first, err := credit(svc, "nc-1", inv.DocumentID, byAmount("5.00"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := credit(svc, "nc-2", inv.DocumentID, byAmount("15.00")); err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "both", queryText(t, db, balance, inv.DocumentID), "CREDITED_FULL|20.00|0.00|0.00")
	if _, err := annul(svc, "a-1", first.DocumentID); err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "one", queryText(t, db, balance, inv.DocumentID), "CREDITED_PARTIAL|15.00|0.00|0.00")
	_, err = credit(svc, "nc-3", inv.DocumentID, byAmount("5.01"))
	wantCode(t, err, service.ErrCodeCreditAmountExceeded)
	if _, err := credit(svc, "nc-4", inv.DocumentID, byAmount("5.00")); err != nil {
		t.Fatalf("the freed amount can be credited again: %v", err)
	}
}

func TestAnnulReceipt(t *testing.T) {
	db, svc := seedService(t)
	order := manualOrder("s-1", "FT")
	order.PaymentMethod = "ACCOUNT"
	inv, err := issueOrder(svc, order)
	if err != nil {
		t.Fatal(err)
	}
	r1, err := receipt(svc, "rg-1", inv.DocumentID, "5.00")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := receipt(svc, "rg-2", inv.DocumentID, "15.00"); err != nil {
		t.Fatal(err)
	}
	if _, err := receipt(svc, "rg-3", inv.DocumentID, "1.00"); err == nil {
		t.Fatal("nothing is due")
	}
	if _, err := annul(svc, "a-1", r1.DocumentID); err != nil {
		t.Fatal(err)
	}
	d, err := svc.GetInvoiceDetail(inv.DocumentID)
	if err != nil || d.ReceivedGrossTotal != "15.00" || d.RemainingReceivableTotal != "5.00" || !d.CanAnnul {
		t.Fatalf("%+v %v", d, err)
	}
	if _, err := receipt(svc, "rg-4", inv.DocumentID, "5.00"); err != nil {
		t.Fatalf("the right receipt after the wrong one: %v", err)
	}
	// Annulling the invoice leaves the reason of the receipt annulled before it.
	why := queryText(t, db, docState, r1.DocumentID)
	last := annulReq("a-2", inv.DocumentID)
	last.Reason = "Outro motivo"
	if _, err := svc.AnnulIssued(context.Background(), last); err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "first receipt", queryText(t, db, docState, r1.DocumentID), why)
	mustEqual(t, "valid receipts", queryText(t, db, `SELECT COUNT(*) FROM invoices WHERE document_type = 'RG' AND document_status <> 'A'`), "0")
}

// The credit note gave the bill back and it was invoiced again: without the note it counts twice.
func TestCreditNoteOfReinvoicedBillStays(t *testing.T) {
	db, svc := seedConsulta(t)
	cm, err := issueOrder(svc, manualOrder("src", "CM"))
	if err != nil {
		t.Fatal(err)
	}
	invoice := func(req string) *domain.IssueResult {
		t.Helper()
		in := manualOrder(req, "FT")
		in.ConsultaIDs = []string{cm.DocumentID}
		res, err := issueOrder(svc, in)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	first := invoice("s-1")
	nc, err := credit(svc, "nc-1", first.DocumentID)
	if err != nil {
		t.Fatal(err)
	}
	second := invoice("s-2")
	_, err = annul(svc, "a-1", nc.DocumentID)
	wantCode(t, err, service.ErrCodeAnnulReinvoiced)
	mustEqual(t, "nothing changed", queryText(t, db, balance, first.DocumentID), "CREDITED_FULL|20.00|0.00|0.00")
	if _, err := annul(svc, "a-2", second.DocumentID); err != nil {
		t.Fatal(err)
	}
	if _, err := annul(svc, "a-3", nc.DocumentID); err != nil {
		t.Fatalf("after the later invoice is annulled: %v", err)
	}
	in := manualOrder("s-3", "FT")
	in.ConsultaIDs = []string{cm.DocumentID}
	_, err = issueOrder(svc, in)
	wantCode(t, err, refusal.SourceFullyInvoiced)
}

func TestAnnulNoteNeedsPermission(t *testing.T) {
	db, svc := seedService(t)
	inv, err := issueOrder(svc, manualOrder("s-1", "FT"))
	if err != nil {
		t.Fatal(err)
	}
	nd, err := debit(svc, "nd-1", inv.DocumentID, "5.00")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL.Exec(`UPDATE operators SET can_issue_nc = 0`); err != nil {
		t.Fatal(err)
	}
	_, err = annul(svc, "a-1", nd.DocumentID)
	wantCode(t, err, service.ErrCodeNotePermission)
}

// SAF-T lists annulled notes and receipts with status A and leaves them out of the totals.
// SAFT_XSD_FIXTURE_OUT writes the file for the official schema check.
func TestSAFTWithAnnulledNotesAndReceipt(t *testing.T) {
	db, svc := seedService(t)
	order := manualOrder("s-1", "FT")
	order.PaymentMethod = "ACCOUNT"
	inv, err := issueOrder(svc, order)
	if err != nil {
		t.Fatal(err)
	}
	for i, issue := range []func() (*domain.IssueResult, error){
		func() (*domain.IssueResult, error) { return credit(svc, "nc", inv.DocumentID, byAmount("5.00")) },
		func() (*domain.IssueResult, error) { return debit(svc, "nd", inv.DocumentID, "7.00") },
		func() (*domain.IssueResult, error) { return receipt(svc, "rg", inv.DocumentID, "3.00") },
	} {
		doc, err := issue()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := annul(svc, fmt.Sprintf("a-%d", i), doc.DocumentID); err != nil {
			t.Fatal(err)
		}
	}
	taxpayer, err := db.GetTaxpayerSettings("store-demo-001")
	if err != nil {
		t.Fatal(err)
	}
	invoices, err := db.LoadSAFTInvoicesForPeriod("store-demo-001", "2000-01-01", "2999-12-31")
	if err != nil {
		t.Fatal(err)
	}
	payments, err := db.LoadSAFTPaymentsForPeriod("store-demo-001", "2000-01-01", "2999-12-31")
	if err != nil {
		t.Fatal(err)
	}
	year := time.Now().Format("2006")
	built, err := saft.Build(saft.BuildInput{Taxpayer: taxpayer, StartDate: year + "-01-01", EndDate: year + "-12-31",
		CreatedDate: time.Now().Format("2006-01-02"), Invoices: invoices, Payments: payments})
	if err != nil || built.ValidationStatus != "VALID" {
		t.Fatalf("%+v %v", built, err)
	}
	if out := os.Getenv("SAFT_XSD_FIXTURE_OUT"); out != "" {
		if err := os.WriteFile(out, built.XMLBytes, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustEqual(t, "total", built.TotalGross, "20.00")
	mustEqual(t, "debit", built.TotalDebit, "0.00")
	x := string(built.XMLBytes)
	for part, n := range map[string]int{
		"<InvoiceStatus>A</InvoiceStatus>": 2, "<InvoiceStatus>N</InvoiceStatus>": 1,
		"<PaymentStatus>A</PaymentStatus>": 1, "<TotalCredit>0.00</TotalCredit>": 1, "<Reason>Venda não realizada</Reason>": 3,
	} {
		if got := strings.Count(x, latin1(part)); got != n {
			t.Errorf("%s: %d, want %d", part, got, n)
		}
	}
}

// latin1 encodes s the way SAF-T is written (Windows-1252 equals Latin-1 for these letters).
func latin1(s string) string {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		b = append(b, byte(r))
	}
	return string(b)
}
