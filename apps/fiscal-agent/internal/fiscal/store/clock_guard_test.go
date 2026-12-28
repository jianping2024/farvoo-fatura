package store_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/signer"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

func openDemo(t *testing.T) (*store.DB, store.Signer) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "fiscal-clock.db")
	keyPath := filepath.Join("..", "testdata", "dev_signing_key.pem")
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	sig, err := signer.LoadPEMFile(keyPath, 1)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := sig.PublicKeyPEM()
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SeedDemoFromKeyFile(store.SeedDemoParams{
		StoreID: "store-demo-001", TaxpayerNIF: "517535009", LegalName: "Demo Lda",
		Address: "Rua 1", City: "Lisboa", PostalCode: "1000-001", Timezone: "Europe/Lisbon",
		SeriesCode: "FT2026CLK01", ValidationCode: "CLKVAL01",
		FiscalYear: 2026, OperatorID: "op-demo-cashier", OperatorName: "Cashier",
		SigningKeyVersion: 1, InstallationID: "inst-1", DeviceID: "dev-1", DevicePublicKey: "x",
	}, keyPath, pub); err != nil {
		t.Fatal(err)
	}
	return db, sig
}

func makeSale(reqID string, docType domain.DocumentType, at time.Time) store.IssueParams {
	return store.IssueParams{
		StoreID: "store-demo-001", RequestID: reqID, DocType: docType,
		OperatorID:       "op-demo-cashier",
		FiscalTerminalID: domain.LoopbackFiscalTerminalID, FiscalTerminalLabel: "127.0.0.1",
		NowUTC: at,
		Snapshot: domain.SaleSnapshot{
			SourceSystem: "manual", SourceSaleID: "sale-" + reqID,
			ScopeType: "manual", ScopeID: "sale-" + reqID,
			FiscalPurpose: "manual_sale",
			Lines: []domain.SaleLine{{
				ProductCode: "P1", DisplayName: "Cafe", SaftName: "Cafe", Quantity: "1",
				UnitPriceGross: "1.00", VATRate: "0.23", ProductType: "P", UnitOfMeasure: "UN",
			}},
			Payments: []domain.PaymentInput{{Method: "CASH", Amount: "1.00"}},
		},
	}
}

func TestClockRollbackGuard_StoreWide(t *testing.T) {
	db, sig := openDemo(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 21, 11, 0, 0, 0, time.UTC)

	// 1. First invoice on empty store succeeds.
	if _, err := db.IssueFT(ctx, sig, makeSale("r1", domain.DocumentFT, t0)); err != nil {
		t.Fatalf("first FT should succeed: %v", err)
	}

	unverified := func(err error) bool { return refusal.As(err) != nil && refusal.As(err).Code == refusal.ClockUnverified }
	at := func(req string, docType domain.DocumentType, when time.Time) error {
		_, err := db.IssueFT(ctx, sig, makeSale(req, docType, when))
		return err
	}

	// 2. Earlier than the last document of any series, same day: ask first (3.4.3); no number is taken.
	if err := at("r2-back-1s", domain.DocumentFT, t0.Add(-time.Second)); !unverified(err) {
		t.Fatalf("-1s FT: %v", err)
	}
	if err := at("r4-fs-back", domain.DocumentFS, t0.Add(-time.Second)); !unverified(err) {
		t.Fatalf("-1s FS: %v", err)
	}

	// 3. An earlier day in the same series is refused, confirmed or not (3.4.2).
	db.ConfirmClock(t0.Add(-24 * time.Hour))
	if err := at("r3-back-1d", domain.DocumentFT, t0.Add(-24*time.Hour)); !errors.Is(err, store.ErrClockRollback) {
		t.Fatalf("-1d FT: %v", err)
	}
	// The confirmation was for another time: it does not cover this one.
	if err := at("r4-again", domain.DocumentFT, t0.Add(-time.Second)); !unverified(err) {
		t.Fatalf("confirmation of another time: %v", err)
	}

	// 5. Same second is allowed.
	recSame, err := db.IssueFT(ctx, sig, makeSale("r5-same", domain.DocumentFT, t0))
	if err != nil {
		t.Fatalf("same-second FT should succeed: %v", err)
	}
	if recSame.InvoiceNo != "FT FT2026CLK01/2" {
		t.Fatalf("expected sequence 2 (no gap from rejected attempts), got %s", recSame.InvoiceNo)
	}

	// 6. Forward time on another series (FS) succeeds.
	if _, err := db.IssueFT(ctx, sig, makeSale("r6-fs-fwd", domain.DocumentFS, t0.Add(5*time.Second))); err != nil {
		t.Fatalf("forward FS should succeed: %v", err)
	}

	// 7. Confirmed, an earlier hour of the same day may be used.
	back := t0.Add(-2 * time.Hour)
	db.ConfirmClock(back)
	if err := at("r7-confirmed", domain.DocumentFT, back.Add(time.Second)); err != nil {
		t.Fatalf("confirmed: %v", err)
	}

	// 8. Days without documents and no network time: ask. With network time that agrees: no question.
	later := t0.Add(30 * 24 * time.Hour)
	if err := at("r8-gap", domain.DocumentFT, later); !unverified(err) {
		t.Fatalf("30 days later: %v", err)
	}
	network := later.Add(5 * time.Minute)
	db.SetNetworkTime(func() (time.Time, bool) { return network, true })
	if err := at("r8-gap", domain.DocumentFT, later); err != nil {
		t.Fatalf("network time agrees: %v", err)
	}

	// 9. Another day than the network, or hours apart: ask. An hour apart on the same day is not worth
	// stopping a restaurant for.
	for _, c := range []struct {
		name string
		when time.Time
		ask  bool
	}{
		{"a month ahead", later.Add(31 * 24 * time.Hour), true},
		{"three hours ahead", later.Add(3 * time.Hour), true},
		{"one hour ahead", later.Add(time.Hour), false},
	} {
		network = later.Add(time.Minute)
		if err := at("r9 "+c.name, domain.DocumentFT, c.when); unverified(err) != c.ask || !c.ask && err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
	}
	network = time.Date(2027, 2, 1, 23, 50, 0, 0, time.UTC)
	if err := at("r9 midnight", domain.DocumentFT, network.Add(8*time.Minute)); err != nil {
		t.Fatalf("minutes around midnight: %v", err)
	}
	if err := at("r9 next day", domain.DocumentFT, network.Add(20*time.Minute)); !unverified(err) {
		t.Fatalf("already the next day here: %v", err)
	}
}

// The hour from 01:00 to 02:00 comes twice when summer time ends: nobody set the clock back.
func TestClockAtTheEndOfSummerTime(t *testing.T) {
	db, sig := openDemo(t)
	first := time.Date(2026, 10, 25, 0, 50, 0, 0, time.UTC) // 01:50 in Lisbon
	if _, err := db.IssueFT(context.Background(), sig, makeSale("dst-1", domain.DocumentFT, first)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.IssueFT(context.Background(), sig, makeSale("dst-2", domain.DocumentFT, first.Add(20*time.Minute))); err != nil { // 01:10
		t.Fatalf("20 minutes later: %v", err)
	}
	var second string
	if err := db.SQL.QueryRow(`SELECT system_entry_date FROM invoices ORDER BY sequence_number DESC LIMIT 1`).Scan(&second); err != nil || second != "2026-10-25T01:10:00" {
		t.Fatalf("%q %v", second, err)
	}
}
