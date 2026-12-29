package service_test

import (
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

func owed(t *testing.T, db *store.DB, docID string) string {
	t.Helper()
	rem, err := db.ReceiptRemainingForInvoice(docID)
	if err != nil {
		t.Fatal(err)
	}
	return rem.RemainingReceivableTotal
}

func must(t *testing.T, step string, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(step, err)
	}
}

// A wrong debit note the customer keeps is taken back with a credit note of the same amount.
func TestCreditTakesBackADebit(t *testing.T) {
	db, svc := seedService(t)
	in := manualOrder("s-1", "FT")
	in.PaymentMethod = "ACCOUNT"
	inv, err := issueOrder(svc, in)
	must(t, "sale", err)
	id := inv.DocumentID

	_, err = debit(svc, "nd-1", id, "5.00")
	must(t, "debit", err)
	mustEqual(t, "owed after the debit", owed(t, db, id), "25.00")
	_, err = credit(svc, "nc-1", id, byAmount("5.00"))
	must(t, "credit after debit", err)
	mustEqual(t, "balance", queryText(t, db, balance, id), "CREDITED_PARTIAL|5.00|5.00|0.00")
	mustEqual(t, "owed", owed(t, db, id), "20.00")

	_, err = debit(svc, "nd-2", id, "3.00")
	must(t, "debit after credit", err)
	_, err = credit(svc, "nc-2", id, byAmount("4.00"))
	must(t, "goods returned", err)
	mustEqual(t, "owed, 20 + 8 - 9", owed(t, db, id), "19.00")

	if _, err = credit(svc, "nc-3", id, byAmount("11.01")); err == nil {
		t.Fatal("credited more than the invoice")
	}
	_, err = credit(svc, "nc-4", id, byAmount("11.00"))
	must(t, "the rest", err)
	mustEqual(t, "all credited", queryText(t, db, balance, id), "CREDITED_FULL|20.00|8.00|0.00")
	if _, err = credit(svc, "nc-5", id, byAmount("1.00")); err == nil {
		t.Fatal("credit on a fully credited invoice")
	}
	if _, err = debit(svc, "nd-3", id, "1.00"); err == nil {
		t.Fatal("debit on a fully credited invoice")
	}
	mustEqual(t, "chain", chainErrors(t, db), "0")
}

func TestNoNotesOnAnnulledOrOtherDocuments(t *testing.T) {
	for _, c := range []struct {
		docType, status string
		want            bool
	}{
		{"FT", "SIGNED", true}, {"FS", "CREDITED_PARTIAL", true}, {"FR", "DEBITED_PARTIAL", true}, {"FT", "DEBITED_FULL", true},
		{"FT", "CREDITED_FULL", false}, {"FT", "A", false}, {"NC", "SIGNED", false}, {"ND", "SIGNED", false}, {"RG", "SIGNED", false}, {"PF", "N", false},
	} {
		if got := domain.CanCorrect(c.docType, c.status); got != c.want {
			t.Errorf("%s %s: %v", c.docType, c.status, got)
		}
	}
}
