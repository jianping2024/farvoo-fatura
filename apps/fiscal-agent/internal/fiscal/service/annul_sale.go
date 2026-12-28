package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// ErrCodeAnnulHasNotes: the invoice already has a credit or debit note.
const ErrCodeAnnulHasNotes = "annul_has_notes"

// AnnulSale is the ONLY orchestration entry to annul an FT, FS or FR whose sale did not happen.
func (s *FiscalService) AnnulSale(ctx context.Context, req domain.AnnulSaleRequest) (*domain.IssueResult, error) {
	p, err := s.annulSaleParams(req)
	if err != nil {
		return nil, err
	}
	rec, err := s.db.AnnulSale(ctx, p)
	if err != nil {
		return nil, annulSaleErr(err)
	}
	if !rec.IdempotentHit {
		s.auditSale("SALE_ANNUL", req, map[string]string{"invoice_no": rec.InvoiceNo, "reason": p.Reason})
	}
	return issueResult(rec), nil
}

// CorrectSale is the ONLY orchestration entry to fix a wrong NIF or name on an issued FT, FS or FR:
// the document is annulled and the same sale is issued again to the right buyer, or nothing changes.
func (s *FiscalService) CorrectSale(ctx context.Context, req domain.CorrectSaleRequest) (*domain.IssueResult, error) {
	p, err := s.annulSaleParams(req.AnnulSaleRequest)
	if err != nil {
		return nil, err
	}
	var sale domain.SaleSnapshot
	if err := domain.ApplyBuyer(&sale, req.CustomerNIF, req.CustomerName); err != nil {
		return nil, err
	}
	if sale.Customer.CompanyName, err = domain.ValidateSAFTText("customer.company_name", sale.Customer.CompanyName, 1, domain.SAFTMaxCompanyName); err != nil {
		return nil, err
	}
	sig, err := s.ensureSigner()
	if err != nil {
		return nil, err
	}
	rec, err := s.db.CorrectSale(ctx, sig, store.CorrectSaleParams{
		AnnulSaleParams: p, Buyer: sale.Customer, StationID: req.StationID,
		FiscalTerminalID: req.FiscalTerminalID, FiscalTerminalLabel: req.FiscalTerminalLabel, InvoiceLocale: s.invoiceLocale(),
	})
	if err != nil {
		return nil, annulSaleErr(err)
	}
	if !rec.IdempotentHit {
		s.auditSale("SALE_CORRECT", req.AnnulSaleRequest, map[string]string{"replaced_by": rec.InvoiceNo, "reason": p.Reason})
	}
	return issueResult(rec), nil
}

// annulSaleParams checks what both entries need. Whoever may issue credit notes may annul.
func (s *FiscalService) annulSaleParams(req domain.AnnulSaleRequest) (store.AnnulSaleParams, error) {
	var none store.AnnulSaleParams
	if s == nil || s.db == nil {
		return none, fmt.Errorf("fiscal: service not configured")
	}
	if req.RequestID == "" || req.OperatorID == "" || req.DocumentID == "" {
		return none, refusal.New(refusal.RequestIncomplete, "request_id, operator_id and document id required")
	}
	if req.StoreID == "" {
		req.StoreID = s.storeID
	}
	allowed, err := s.db.OperatorCanIssueNC(req.StoreID, req.OperatorID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return none, err
	}
	if !allowed {
		return none, coded(ErrCodeNotePermission, "operator cannot annul invoices")
	}
	reason, err := domain.ValidateStatusReason(req.Reason)
	if err != nil {
		return none, err
	}
	return store.AnnulSaleParams{StoreID: req.StoreID, RequestID: req.RequestID, DocumentID: req.DocumentID,
		OperatorID: req.OperatorID, Reason: reason}, nil
}

func annulSaleErr(err error) error {
	switch {
	case errors.Is(err, store.ErrConflict):
		return coded(ErrCodeIdempotencyConflict, err.Error())
	case errors.Is(err, store.ErrNotFound):
		return coded(ErrCodeNotFound, "invoice not found")
	case errors.Is(err, store.ErrSaleAnnulNotAllowed):
		return coded(ErrCodeAnnulNotAllowed, err.Error())
	case errors.Is(err, store.ErrSaleHasNotes):
		return coded(ErrCodeAnnulHasNotes, err.Error())
	case errors.Is(err, store.ErrRGSeriesMissing):
		return coded(ErrCodeSeriesMissing, "no ACTIVE RG series with validation_code")
	case errors.Is(err, store.ErrClockRollback):
		return coded(ErrCodeClockRollback, "system clock is earlier than last issued document")
	}
	return failedAs("annul_failed", err)
}

func (s *FiscalService) auditSale(action string, req domain.AnnulSaleRequest, detail map[string]string) {
	b, _ := json.Marshal(detail)
	_ = s.db.InsertAuditLog(req.OperatorID, action, "invoice", req.DocumentID, string(b))
}
