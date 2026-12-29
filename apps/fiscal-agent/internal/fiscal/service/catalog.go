package service

import (
	"context"
	"errors"
	"strings"

	"farvoo-fiscal-agent/internal/fiscal/catalog"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// IssueManualFT builds snapshot via catalog.BuildManualSaleSnapshot then IssueDocument — manual FT/FS/FR entry.
func (s *FiscalService) IssueManualFT(ctx context.Context, in catalog.ManualIssueInput, operatorID, stationID, fiscalTerminalID, fiscalTerminalLabel string) (*domain.IssueResult, error) {
	if strings.TrimSpace(in.RequestID) == "" {
		return nil, refusal.New(refusal.RequestIncomplete, "request_id required")
	}
	if strings.TrimSpace(operatorID) == "" {
		return nil, refusal.New(refusal.RequestIncomplete, "operator_id required")
	}
	if strings.EqualFold(strings.TrimSpace(in.DocumentType), string(domain.DocumentPF)) {
		return s.IssueManualProforma(ctx, in, operatorID, stationID, fiscalTerminalID, fiscalTerminalLabel)
	}
	if strings.EqualFold(strings.TrimSpace(in.DocumentType), string(domain.DocumentCM)) {
		return s.IssueManualConsulta(ctx, in, operatorID, stationID, fiscalTerminalID, fiscalTerminalLabel)
	}
	if strings.EqualFold(strings.TrimSpace(in.DocumentType), string(domain.DocumentGR)) {
		return s.IssueManualDeliveryNote(ctx, in, operatorID, stationID, fiscalTerminalID, fiscalTerminalLabel)
	}
	if strings.EqualFold(strings.TrimSpace(in.DocumentType), string(domain.DocumentGT)) {
		return s.IssueManualTransportNote(ctx, in, operatorID, stationID, fiscalTerminalID, fiscalTerminalLabel)
	}
	snap, err := s.manualSnapshot(in)
	if err != nil {
		return nil, err
	}
	docType, err := ResolveSaleDocumentType(in.DocumentType)
	if err != nil {
		return nil, err
	}
	return s.IssueDocument(ctx, domain.IssueRequest{
		StoreID:             s.storeID,
		RequestID:           in.RequestID,
		OperatorID:          operatorID,
		StationID:           stationID,
		FiscalTerminalID:    fiscalTerminalID,
		FiscalTerminalLabel: fiscalTerminalLabel,
		Snapshot:            snap,
		ProformaID:          strings.TrimSpace(in.ProformaID),
		DeliveryNoteIDs:     in.DeliveryNoteIDs,
		ConfirmReinvoice:    in.ConfirmReinvoice,
		ConfirmInvoiceAgain: in.ConfirmInvoiceAgain,
		SupplyDate:          in.SupplyDate,
		CorrectsInvoiceID:   in.CorrectsInvoiceID,
		ConsultaIDs:         in.ConsultaIDs,
		Recovery:            in.Recovery,
	}, docType)
}

// manualSnapshot is the ONLY caller of catalog.BuildManualSaleSnapshot (sale, PF, CM, GR, GT). It returns
// coded errors, or store.ErrConflict when the price moved after this request was already issued.
func (s *FiscalService) manualSnapshot(in catalog.ManualIssueInput) (domain.SaleSnapshot, error) {
	snap, err := catalog.BuildManualSaleSnapshot(s.db, in)
	if err == nil {
		return snap, nil
	}
	var pc *catalog.PriceChangedError
	if !errors.As(err, &pc) {
		return snap, err
	}
	_, prior := s.db.GetByRequestID(s.storeID, in.RequestID)
	if prior == nil {
		return snap, store.ErrConflict
	}
	if !errors.Is(prior, store.ErrNotFound) {
		return snap, prior
	}
	return snap, &CodedError{Code: ErrCodePriceChanged, Msg: pc.Error(), Prices: pc.Prices}
}

// ListFiscalProducts proxies store (legacy full list; prefer ListFiscalProductsPaged).
func (s *FiscalService) ListFiscalProducts(limit int) ([]store.FiscalProductRow, error) {
	return s.db.ListFiscalProducts(limit)
}

// ListFiscalProductsPaged proxies store.
func (s *FiscalService) ListFiscalProductsPaged(q store.CatalogListQuery) (*store.ProductListResult, error) {
	return s.db.ListFiscalProductsPaged(q)
}

// LookupFiscalProduct proxies store.
func (s *FiscalService) LookupFiscalProduct(code string) (*store.FiscalProductRow, error) {
	return s.db.LookupFiscalProduct(code)
}

// UpsertLocalProduct proxies store.
func (s *FiscalService) UpsertLocalProduct(in store.LocalProductInput) (*store.FiscalProductRow, error) {
	return s.db.UpsertLocalFiscalProduct(in)
}

// ListCustomers proxies store (legacy full list; prefer ListCustomersPaged).
func (s *FiscalService) ListCustomers(limit int) ([]store.CustomerRow, error) {
	return s.db.ListCustomers(limit)
}

// ListCustomersPaged proxies store.
func (s *FiscalService) ListCustomersPaged(q store.CatalogListQuery) (*store.CustomerListResult, error) {
	return s.db.ListCustomersPaged(q)
}

// UpsertLocalCustomer proxies store.
func (s *FiscalService) UpsertLocalCustomer(in store.LocalCustomerInput) (*store.CustomerRow, error) {
	return s.db.UpsertLocalCustomer(in)
}
