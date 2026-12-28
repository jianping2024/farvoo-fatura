package service_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/catalog"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/signer"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

func receipt(svc *service.FiscalService, reqID, docID, amount string) (*domain.IssueResult, error) {
	return svc.IssueReceipt(context.Background(), domain.ReceiptRequest{
		RequestID: reqID, OriginalInvoiceID: docID, OperatorID: "op-demo-cashier", StationID: "st-uat",
		FiscalTerminalID: domain.LoopbackFiscalTerminalID, FiscalTerminalLabel: "127.0.0.1",
		Amount: amount, ReceiveFull: amount == "", PaymentMethod: domain.PaymentCash,
	})
}

func manualOrder(reqID, docType string) catalog.ManualIssueInput {
	vatPayer := true
	return catalog.ManualIssueInput{
		RequestID: reqID, DocumentType: docType, CustomerNIF: "509442013", CustomerName: "Cliente Lda",
		CustomerAddress: "Rua 2", CustomerCity: "Porto", CustomerPostalCode: "4000-001",
		PaymentMethod: "CASH", RecipientIsVATPayer: &vatPayer,
		MovementStartAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
		Lines:           []catalog.ManualLineInput{{DisplayName: "Menu", SaftName: "Menu", UnitPriceGross: "10.00", VATRatePercent: "13", Quantity: "2"}},
	}
}

func issueOrder(svc *service.FiscalService, in catalog.ManualIssueInput) (*domain.IssueResult, error) {
	return svc.IssueManualFT(context.Background(), in, "op-demo-cashier", "st-uat", domain.LoopbackFiscalTerminalID, "127.0.0.1")
}

func isConflict(err error) bool {
	var ce *service.CodedError
	return errors.Is(err, store.ErrConflict) || errors.As(err, &ce) && ce.Code == service.ErrCodeIdempotencyConflict
}

// Two equal part payments are two receipts; only the same request_id is a retry.
func TestReceiptsAreToldApartByRequest(t *testing.T) {
	db, svc := seedService(t)
	order := manualOrder("ft-1", "FT")
	order.PaymentMethod = "ACCOUNT"
	ft, err := issueOrder(svc, order)
	if err != nil {
		t.Fatal(err)
	}
	first, err := receipt(svc, "rg-1", ft.DocumentID, "5.00")
	if err != nil {
		t.Fatal(err)
	}
	second, err := receipt(svc, "rg-2", ft.DocumentID, "5.00")
	if err != nil || second.IdempotentHit || second.DocumentID == first.DocumentID {
		t.Fatalf("second equal payment: %+v %v", second, err)
	}
	again, err := receipt(svc, "rg-2", ft.DocumentID, "5.00")
	if err != nil || !again.IdempotentHit || again.DocumentID != second.DocumentID {
		t.Fatalf("retry: %+v %v", again, err)
	}
	_, err = receipt(svc, "rg-2", ft.DocumentID, "6.00")
	wantCode(t, err, service.ErrCodeIdempotencyConflict)
	if got := queryText(t, db, `SELECT received_gross_total FROM invoices WHERE id = ?`, ft.DocumentID); got != "10.00" {
		t.Fatalf("received %s", got)
	}

	if _, err := receipt(svc, "rg-3", ft.DocumentID, ""); err != nil {
		t.Fatal(err)
	}
	_, err = receipt(svc, "rg-4", ft.DocumentID, "")
	wantCode(t, err, service.ErrCodeReceiptAmountExceeded)
	if got := queryText(t, db, `SELECT received_gross_total FROM invoices WHERE id = ?`, ft.DocumentID); got != "20.00" {
		t.Fatalf("received %s", got)
	}
}

// The order keeps its request_id: unchanged it returns the first document, changed in any way
// (type, links, content) it is refused, never answered with the earlier document.
func TestManualOrderRetry(t *testing.T) {
	db, svc := seedService(t)
	ct := &captureTransport{}
	svc.SetTransportClient(ct)
	if err := svc.UpsertATCredentials("store-demo-001", "517535009/1", "pw"); err != nil {
		t.Fatal(err)
	}
	count := func() string { return queryText(t, db, `SELECT COUNT(*) || '' FROM invoices WHERE ? = ''`, "") }
	if err := db.UpsertActiveSeries("store-demo-001", "CM", "CM2026DEMO01", "CMVAL1234", 2026); err != nil {
		t.Fatal(err)
	}
	source, err := issueOrder(svc, manualOrder("source-pf", "PF"))
	if err != nil {
		t.Fatal(err)
	}
	for _, docType := range []string{"FT", "FS", "PF", "CM", "GR", "GT"} {
		t.Run(docType, func(t *testing.T) {
			in := manualOrder("order-"+docType, docType)
			if docType == "GT" {
				in.MovementPurpose = domain.MovementPurposeCustomer
			}
			first, err := issueOrder(svc, in)
			if err != nil {
				t.Fatal(err)
			}
			issued, sent := count(), len(ct.docs)
			again, err := issueOrder(svc, in)
			if err != nil || !again.IdempotentHit || again.DocumentID != first.DocumentID {
				t.Fatalf("retry %+v %v", again, err)
			}
			changes := map[string]func(*catalog.ManualIssueInput){
				"quantity": func(c *catalog.ManualIssueInput) {
					c.Lines = append([]catalog.ManualLineInput(nil), c.Lines...)
					c.Lines[0].Quantity = "3"
				},
				"customer": func(c *catalog.ManualIssueInput) { c.CustomerName = "Outro Lda" },
			}
			for _, other := range []string{"FT", "FS", "PF", "CM", "GR"} {
				if other != docType {
					other := other
					changes["type "+other] = func(c *catalog.ManualIssueInput) { c.DocumentType = other }
				}
			}
			if docType == "FT" {
				changes["proforma"] = func(c *catalog.ManualIssueInput) { c.ProformaID = source.DocumentID }
			}
			for name, change := range changes {
				edited := in
				change(&edited)
				if res, err := issueOrder(svc, edited); err == nil {
					t.Errorf("changed %s: answered with %s", name, res.InvoiceNo)
				} else if !isConflict(err) {
					t.Errorf("changed %s: %v", name, err)
				}
			}
			if count() != issued || len(ct.docs) != sent {
				t.Fatalf("documents %s want %s, sent to AT %d want %d", count(), issued, len(ct.docs), sent)
			}
		})
	}
}

// A lost reply can be retried after the goods have left: the start time only blocks a new document.
func TestDeliveryNoteRetryAfterStart(t *testing.T) {
	db, svc := seedService(t)
	snap := domain.SaleSnapshot{
		SourceSystem: "manual", SourceSaleID: "gr-late", ScopeType: "manual", ScopeID: "gr-late", FiscalPurpose: "sale",
		Lines: []domain.SaleLine{{ProductCode: "P1", DisplayName: "Menu", SaftName: "Menu", Quantity: "1",
			UnitPriceGross: "10.00", VATRate: "0.13", ProductType: "P", UnitOfMeasure: "UN"}},
		Customer: domain.CustomerInput{TaxID: "509442013", CompanyName: "Cliente Lda", Country: "PT",
			AddressDetail: "Rua 2", City: "Porto", PostalCode: "4000-001"},
	}
	from := domain.Address{Detail: "Rua 1", City: "Lisboa", PostalCode: "1000-001", Country: "PT"}
	to := domain.Address{Detail: "Rua 2", City: "Porto", PostalCode: "4000-001", Country: "PT"}
	sig, err := signer.LoadPEMFile(filepath.Join("..", "testdata", "dev_signing_key.pem"), 1)
	if err != nil {
		t.Fatal(err)
	}
	const start = "2026-01-02T10:00:00" // long past
	first, err := db.IssueGR(context.Background(), sig, store.IssueGRParams{
		StoreID: "store-demo-001", RequestID: "gr-late", Snapshot: snap, OperatorID: "op-demo-cashier", StationID: "st-uat",
		FiscalTerminalID: domain.LoopbackFiscalTerminalID, FiscalTerminalLabel: "127.0.0.1",
		ShipFrom: from, ShipTo: to, MovementStartAt: start, RecipientIsVATPayer: true, ATDocCodeID: "AT-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	req := domain.DeliveryNoteRequest{
		RequestID: "gr-late", Snapshot: snap, OperatorID: "op-demo-cashier", StationID: "st-uat",
		FiscalTerminalID: domain.LoopbackFiscalTerminalID, FiscalTerminalLabel: "127.0.0.1",
		ShipFrom: from, ShipTo: to, MovementStartAt: start, RecipientIsVATPayer: true,
	}
	again, err := svc.IssueDeliveryNote(context.Background(), req)
	if err != nil || !again.IdempotentHit || again.DocumentID != first.DocumentID {
		t.Fatalf("retry %+v %v", again, err)
	}
	req.RequestID, req.Snapshot.SourceSaleID, req.Snapshot.ScopeID = "gr-new", "gr-new", "gr-new"
	_, err = svc.IssueDeliveryNote(context.Background(), req)
	wantCode(t, err, service.ErrCodeMovementStartPast)
}
