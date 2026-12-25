package catalog_test

import (
	"path/filepath"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/catalog"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

func TestBuildManualSaleSnapshotMatchesPerLineRounding(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "fiscal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Each line: 1 * 1.005 rounds to 1.01 -> total must be 2.02 (not float64 sum-then-round 2.01).
	sale, err := catalog.BuildManualSaleSnapshot(db, catalog.ManualIssueInput{
		RequestID:     "req-round-1",
		DocumentType:  "FT",
		PaymentMethod: "CASH",
		Lines: []catalog.ManualLineInput{
			{DisplayName: "A", SaftName: "A", UnitPriceGross: "1.005", VATRatePercent: "23", Quantity: "1"},
			{DisplayName: "B", SaftName: "B", UnitPriceGross: "1.005", VATRatePercent: "23", Quantity: "1"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(sale.Payments) != 1 || sale.Payments[0].Amount != "2.02" {
		t.Fatalf("expected payment total 2.02, got %+v", sale.Payments)
	}
}
