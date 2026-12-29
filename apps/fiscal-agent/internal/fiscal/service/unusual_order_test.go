package service_test

import (
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/catalog"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
)

func TestUnusualQuantityAndZeroTotalAreAskedOnce(t *testing.T) {
	db, svc := seedService(t)
	asks := func(in catalog.ManualIssueInput, code string, line int) {
		t.Helper()
		_, err := issueOrder(svc, in)
		if r := refusal.As(err); r == nil || r.Code != code || r.Line != line {
			t.Fatalf("got %v, want %s at %d", err, code, line)
		}
	}
	issues := func(in catalog.ManualIssueInput) string {
		t.Helper()
		res, err := issueOrder(svc, in)
		if err != nil {
			t.Fatal(err)
		}
		return res.DocumentID
	}
	order := func(id, dt, price string, qty ...string) catalog.ManualIssueInput {
		in := manualOrder(id, dt)
		line := in.Lines[0]
		in.Lines = nil
		for _, q := range qty {
			line.Quantity, line.UnitPriceGross = q, price
			in.Lines = append(in.Lines, line)
		}
		return in
	}
	issues(order("q0", "FT", "0.01", "999", "999.9999"))
	big := order("q1", "FT", "0.01", "2", "1000", "5601234567890")
	asks(big, refusal.QuantityUnusual, 2)
	big.ConfirmQuantityLines = []int{2}
	asks(big, refusal.QuantityUnusual, 3)
	big = order("q2", "FT", "0.01", "2", "1000")
	big.ConfirmQuantityLines = []int{2}
	first := issues(big)
	mustEqual(t, "repeat", issues(big), first)
	asks(order("q3", "GR", "0.01", "1000"), refusal.QuantityUnusual, 1)

	for _, dt := range []string{"FT", "FS", "FR"} {
		free := order("z-"+dt, dt, "0.00", "1")
		asks(free, refusal.TotalZero, 0)
		free.ConfirmZeroTotal = true
		id := issues(free)
		mustEqual(t, dt, queryText(t, db, `SELECT gross_total FROM invoices WHERE id = ?`, id), "0.00")
	}
	issues(order("z-GR", "GR", "0.00", "1")) // a delivery note without prices is normal
}
