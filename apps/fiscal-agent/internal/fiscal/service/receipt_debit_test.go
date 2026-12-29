package service_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

const settledBy = `SELECT group_concat(r.line_number||':'||i.document_type||':'||r.amount||':'||l.line_gross)
	FROM invoice_receipt_references r JOIN invoices i ON i.id = r.paid_invoice_id
	JOIN invoice_lines l ON l.invoice_id = r.receipt_invoice_id AND l.line_number = r.line_number
	WHERE r.receipt_invoice_id = ? ORDER BY r.line_number`

func detail(t *testing.T, svc *service.FiscalService, id string) *store.InvoiceDetail {
	t.Helper()
	det, err := svc.GetInvoiceDetail(id)
	must(t, "detail", err)
	return det
}

// One payment settles the invoice first and then its debit notes, oldest first.
func TestReceiptSettlesInvoiceAndDebitNotes(t *testing.T) {
	db, svc := seedService(t)
	in := manualOrder("s-1", "FT")
	in.PaymentMethod = "ACCOUNT"
	inv, err := issueOrder(svc, in)
	must(t, "sale", err)
	id := inv.DocumentID
	nd1, err := debit(svc, "nd-1", id, "5.00")
	must(t, "debit", err)
	nd2, err := debit(svc, "nd-2", id, "3.00")
	must(t, "second debit", err)
	mustEqual(t, "owed", owed(t, db, id), "28.00")

	if _, err := receipt(svc, "over", id, "28.01"); err == nil {
		t.Fatal("received more than is owed")
	}
	rg1, err := svc.IssueReceipt(t.Context(), domain.ReceiptRequest{StoreID: "store-demo-001", RequestID: "rg-1", OriginalInvoiceID: id,
		OperatorID: "op-demo-cashier", FiscalTerminalID: domain.LoopbackFiscalTerminalID, FiscalTerminalLabel: "127.0.0.1", Amount: "22.00", PaymentMethod: "MIXED", CashPart: "21.00"})
	must(t, "22 of 28", err)
	mustEqual(t, "invoice, then the first note", queryText(t, db, settledBy, rg1.DocumentID), "1:FT:20.00:20.00,2:ND:2.00:2.00")
	mustEqual(t, "owed after 22", owed(t, db, id), "6.00")
	rg2, err := svc.IssueReceipt(t.Context(), domain.ReceiptRequest{StoreID: "store-demo-001", RequestID: "rg-2", OriginalInvoiceID: id,
		OperatorID: "op-demo-cashier", FiscalTerminalID: domain.LoopbackFiscalTerminalID, FiscalTerminalLabel: "127.0.0.1", ReceiveFull: true, PaymentMethod: "CARD"})
	must(t, "the rest", err)
	mustEqual(t, "both notes", queryText(t, db, settledBy, rg2.DocumentID), "1:ND:3.00:3.00,2:ND:3.00:3.00")
	mustEqual(t, "nothing owed", owed(t, db, id), "0.00")

	// Each document counts only its own part: 21 cash + 1 card is 20 cash for the invoice, 1 + 1 for the note.
	today := " " + time.Now().Format(time.DateOnly)
	mustEqual(t, "invoice paid", received(t, db, id), "CASH 20.00"+today)
	mustEqual(t, "first note paid", received(t, db, nd1.DocumentID), "CASH 1.00"+today+"; MULTIBANCO 1.00"+today+"; CARD 3.00"+today)
	mustEqual(t, "second note paid", received(t, db, nd2.DocumentID), "CARD 3.00"+today)

	out, err := svc.ExportSAFT(t.Context(), service.ExportSAFTInput{StartDate: time.Now().Format("2006") + "-01-01", EndDate: time.Now().Format("2006") + "-12-31", OperatorID: "op-demo-cashier"})
	must(t, "export", err)
	raw, err := os.ReadFile(out.FilePath)
	must(t, "read", err)
	if path := os.Getenv("SAFT_XSD_FIXTURE_OUT"); path != "" {
		must(t, "fixture", os.WriteFile(path, raw, 0o600))
	}
	payments := strings.SplitN(string(raw), "<Payments>", 2)[1]
	mustEqual(t, "SAF-T lines", saftValues(payments, "OriginatingON"), strings.Join([]string{inv.InvoiceNo, nd1.InvoiceNo, nd1.InvoiceNo, nd2.InvoiceNo}, ","))
	mustEqual(t, "SAF-T amounts", saftValues(payments, "CreditAmount"), "20.00,2.00,3.00,3.00")

	// A note paid by a receipt cannot be annulled before that receipt.
	det := detail(t, svc, nd2.DocumentID)
	if det.CanAnnul || len(det.AnnulBlockedByReceipts) != 1 || det.AnnulBlockedByReceipts[0] != rg2.InvoiceNo {
		t.Fatalf("note: can annul %v, receipts %v", det.CanAnnul, det.AnnulBlockedByReceipts)
	}
	_, err = annul(svc, "a-1", nd2.DocumentID)
	wantCode(t, err, service.ErrCodeAnnulHasReceipt)
	_, err = annul(svc, "a-2", rg2.DocumentID)
	must(t, "annul the receipt", err)
	mustEqual(t, "owed again", owed(t, db, id), "6.00")
	_, err = annul(svc, "a-3", nd2.DocumentID)
	must(t, "annul the note", err)
	mustEqual(t, "without the note", owed(t, db, id), "3.00")
	mustEqual(t, "chain", chainErrors(t, db), "0")
}

// A sale paid at once can still owe what a debit note added.
func TestReceiptForDebitOnPaidSale(t *testing.T) {
	for _, docType := range []string{"FS", "FR", "FT"} {
		t.Run(docType, func(t *testing.T) {
			db, svc := seedService(t)
			inv, err := issueOrder(svc, manualOrder("s-1", docType))
			must(t, "sale", err)
			if _, err := receipt(svc, "rg-0", inv.DocumentID, "1.00"); err == nil {
				t.Fatal("receipt on a paid sale")
			}
			nd, err := debit(svc, "nd-1", inv.DocumentID, "5.00")
			must(t, "debit", err)
			mustEqual(t, "the note is not paid by itself", received(t, db, nd.DocumentID), "")
			mustEqual(t, "owed", detail(t, svc, inv.DocumentID).RemainingReceivableTotal, "5.00")
			rg, err := receipt(svc, "rg-1", inv.DocumentID, "5.00")
			must(t, "receipt", err)
			mustEqual(t, "names the note", queryText(t, db, settledBy, rg.DocumentID), "1:ND:5.00:5.00")
			mustEqual(t, "invoice paid at issue only", received(t, db, inv.DocumentID), "CASH 20.00 "+time.Now().Format(time.DateOnly))
		})
	}
}

// Credit notes: a debit taken back leaves the invoice owed; a returned sale leaves the note owed.
func TestReceiptAfterCreditAndDebit(t *testing.T) {
	for _, c := range []struct{ credited, owes, settles string }{
		{"5.00", "20.00", "1:FT:20.00:20.00"},
		{"12.00", "13.00", "1:FT:8.00:8.00,2:ND:5.00:5.00"},
		{"20.00", "5.00", "1:ND:5.00:5.00"},
	} {
		t.Run(c.credited, func(t *testing.T) {
			db, svc := seedService(t)
			in := manualOrder("s-1", "FT")
			in.PaymentMethod = "ACCOUNT"
			inv, err := issueOrder(svc, in)
			must(t, "sale", err)
			_, err = debit(svc, "nd-1", inv.DocumentID, "5.00")
			must(t, "debit", err)
			_, err = credit(svc, "nc-1", inv.DocumentID, byAmount(c.credited))
			must(t, "credit", err)
			mustEqual(t, "owed", owed(t, db, inv.DocumentID), c.owes)
			rg, err := receipt(svc, "rg-1", inv.DocumentID, c.owes)
			must(t, "receipt", err)
			mustEqual(t, "settles", queryText(t, db, settledBy, rg.DocumentID), c.settles)
		})
	}
}
