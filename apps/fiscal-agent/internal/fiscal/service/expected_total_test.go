package service_test

import (
	"errors"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/catalog"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

func saveProduct(t *testing.T, db *store.DB, code, price string) {
	t.Helper()
	if _, err := db.UpsertLocalFiscalProduct(store.LocalProductInput{
		ProductCode: code, DisplayName: "Bolachas", SaftName: "Bolachas", UnitPriceGross: price, VATRate: "23.00",
	}); err != nil {
		t.Fatal(err)
	}
}

func catalogOrder(reqID, docType, qty, expected string) catalog.ManualIssueInput {
	in := manualOrder(reqID, docType)
	in.Lines = []catalog.ManualLineInput{{ProductCode: "P1", Quantity: qty}}
	in.ExpectedTotal = expected
	if docType == "GT" {
		in.MovementPurpose = "customer"
	}
	return in
}

// The total on screen is what the customer pays: a catalogue price edited meanwhile must stop every
// manual document, before a number is used, and hand back the current prices.
func TestManualIssueRefusesAnotherTotalThanShown(t *testing.T) {
	for _, docType := range []string{"FS", "FT", "FR", "PF", "GR", "GT"} {
		t.Run(docType, func(t *testing.T) {
			db, svc := seedService(t)
			saveProduct(t, db, "P1", "2.60")
			in := catalogOrder("r-1", docType, "2", "4.80")
			in.Tendered = "4.80" // enough for the shown total only: the price is still what is reported
			_, err := issueOrder(svc, in)
			wantCode(t, err, service.ErrCodePriceChanged)
			var ce *service.CodedError
			errors.As(err, &ce)
			if len(ce.Prices) != 1 || ce.Prices[0] != (catalog.CurrentPrice{ProductCode: "P1", UnitPriceGross: "2.60", VATRatePercent: "23.00"}) {
				t.Fatalf("prices %+v", ce.Prices)
			}
			if n := queryText(t, db, `SELECT COUNT(*) FROM invoices`); n != "0" {
				t.Fatalf("%s documents issued", n)
			}
			in.ExpectedTotal, in.Tendered = "5.20", "5.20"
			if _, err := issueOrder(svc, in); err != nil {
				t.Fatalf("confirmed new total: %v", err)
			}
		})
	}
}

// Half cents round up as on the invoice; an omitted total is not checked.
func TestManualIssueExpectedTotalRounding(t *testing.T) {
	db, svc := seedService(t)
	saveProduct(t, db, "P1", "2.35")
	if _, err := issueOrder(svc, catalogOrder("r-1", "FS", "0.5", "1.18")); err != nil {
		t.Fatal(err)
	}
	if _, err := issueOrder(svc, catalogOrder("r-2", "FS", "0.5", "")); err != nil {
		t.Fatal(err)
	}
	_, err := issueOrder(svc, catalogOrder("r-3", "FS", "0.5", "abc"))
	wantCode(t, err, refusal.LineAmountInvalid)
}

// The reply was lost and the price changed before the retry: the document exists, so the cashier
// must hear that, not "price changed".
func TestRetryAfterPriceChangeReportsTheIssuedDocument(t *testing.T) {
	db, svc := seedService(t)
	saveProduct(t, db, "P1", "2.40")
	in := catalogOrder("r-1", "FS", "1", "2.40")
	if _, err := issueOrder(svc, in); err != nil {
		t.Fatal(err)
	}
	saveProduct(t, db, "P1", "2.60")
	if _, err := issueOrder(svc, in); !isConflict(err) {
		t.Fatalf("got %v, want conflict", err)
	}
	if n := queryText(t, db, `SELECT COUNT(*) FROM invoices`); n != "1" {
		t.Fatalf("%s documents", n)
	}
}
