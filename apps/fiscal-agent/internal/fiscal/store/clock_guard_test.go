package store_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/signer"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

func TestClockRollbackGuard_StoreWide(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "fiscal-clock.db")
	keyPath := filepath.Join("..", "testdata", "dev_signing_key.pem")
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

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

	makeSale := func(reqID string, docType domain.DocumentType, at time.Time) store.IssueParams {
		return store.IssueParams{
			StoreID: "store-demo-001", RequestID: reqID, DocType: docType,
			OperatorID: "op-demo-cashier",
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

	ctx := context.Background()
	t0 := time.Date(2026, 12, 21, 11, 0, 0, 0, time.UTC)

	// 1. First invoice on empty store succeeds.
	if _, err := db.IssueFT(ctx, sig, makeSale("r1", domain.DocumentFT, t0)); err != nil {
		t.Fatalf("first FT should succeed: %v", err)
	}

	// 2. Same-series rollback by 1 second is rejected and does not advance sequence.
	if _, err := db.IssueFT(ctx, sig, makeSale("r2-back-1s", domain.DocumentFT, t0.Add(-1*time.Second))); !errors.Is(err, store.ErrClockRollback) {
		t.Fatalf("expected ErrClockRollback for -1s FT, got %v", err)
	}

	// 3. Same-series rollback by 1 day is rejected.
	if _, err := db.IssueFT(ctx, sig, makeSale("r3-back-1d", domain.DocumentFT, t0.Add(-24*time.Hour))); !errors.Is(err, store.ErrClockRollback) {
		t.Fatalf("expected ErrClockRollback for -1d FT, got %v", err)
	}

	// 4. Cross-series rollback (Option B: FT at t0, then FS at t0-1s) is rejected.
	if _, err := db.IssueFT(ctx, sig, makeSale("r4-fs-back", domain.DocumentFS, t0.Add(-1*time.Second))); !errors.Is(err, store.ErrClockRollback) {
		t.Fatalf("expected ErrClockRollback for cross-series FS -1s, got %v", err)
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
}
