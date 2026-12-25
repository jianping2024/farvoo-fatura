package store_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/signer"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

func TestIssueFT_RejectsPaymentTotalMismatch(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "fiscal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	keyPath := filepath.Join("..", "testdata", "dev_signing_key.pem")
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
		SeriesCode: "FT2026DEMO01", ValidationCode: "CSDF7T5H",
		FiscalYear: 2026, OperatorID: "op-demo-cashier", OperatorName: "Cashier",
		SigningKeyVersion: 1, InstallationID: "inst-1", DeviceID: "dev-1", DevicePublicKey: "x",
	}, keyPath, pub); err != nil {
		t.Fatal(err)
	}

	_, err = db.IssueFT(context.Background(), sig, store.IssueParams{
		StoreID:             "store-demo-001",
		RequestID:           "req-pay-mismatch",
		DocType:             domain.DocumentFT,
		OperatorID:          "op-demo-cashier",
		StationID:           "st",
		FiscalTerminalID:    domain.LoopbackFiscalTerminalID,
		FiscalTerminalLabel: "127.0.0.1",
		NowUTC:              time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC),
		Snapshot: domain.SaleSnapshot{
			SourceSystem:  "manual",
			SourceSaleID:  "req-pay-mismatch",
			ScopeType:     "manual",
			ScopeID:       "req-pay-mismatch",
			FiscalPurpose: "sale",
			Lines: []domain.SaleLine{
				{ProductCode: "A", DisplayName: "A", SaftName: "A", Quantity: "1", UnitPriceGross: "1.005", VATRate: "0.23"},
				{ProductCode: "B", DisplayName: "B", SaftName: "B", Quantity: "1", UnitPriceGross: "1.005", VATRate: "0.23"},
			},
			Customer: domain.CustomerInput{TaxID: "999999990", CompanyName: "Consumidor Final", Country: "PT"},
			Payments: []domain.PaymentInput{{Method: "CASH", Amount: "2.01"}},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "does not match gross_total") {
		t.Fatalf("expected payment mismatch error, got: %v", err)
	}
}
