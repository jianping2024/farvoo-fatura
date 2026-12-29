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

// ErrCodeAnnulHasReceipt: a receipt settles the debit note.
const ErrCodeAnnulHasReceipt = "annul_has_receipt"

// ErrCodeAnnulReinvoiced: the credited sale was invoiced again since.
const ErrCodeAnnulReinvoiced = "annul_reinvoiced"

// AnnulIssued is the ONLY orchestration entry to annul an invoice, a credit or debit note or a receipt
// issued by mistake. The customer must not keep the original (AT, SAF-T FAQ 2764), so whoever annuls
// it states that it was recovered.
func (s *FiscalService) AnnulIssued(ctx context.Context, req domain.AnnulRequest) (*domain.IssueResult, error) {
	p, err := s.annulParams(req)
	if err != nil {
		return nil, err
	}
	if !req.OriginalRecovered {
		return nil, refusal.New(refusal.OriginalNotRecovered, "the original must be back from the customer")
	}
	rec, err := s.db.AnnulIssued(ctx, p)
	if err != nil {
		return nil, annulErr(err)
	}
	if !rec.IdempotentHit {
		action := "DOCUMENT_ANNUL"
		if domain.IsSaleDocumentType(rec.DocumentType) {
			action = "SALE_ANNUL"
		}
		s.auditDocument(action, req.OperatorID, req.DocumentID, map[string]string{"invoice_no": rec.InvoiceNo, "reason": p.Reason, "original_recovered": "true"})
	}
	return issueResult(rec), nil
}

// CorrectSale is the ONLY orchestration entry to fix a wrong NIF, name or address on an issued FT, FS or FR:
// the document is annulled and the same sale is issued again to the right buyer, or nothing changes.
func (s *FiscalService) CorrectSale(ctx context.Context, req domain.CorrectSaleRequest) (*domain.IssueResult, error) {
	p, err := s.annulParams(req.AnnulRequest)
	if err != nil {
		return nil, err
	}
	var sale domain.SaleSnapshot
	if err := domain.ApplyBuyer(&sale, req.Buyer); err != nil {
		return nil, err
	}
	if sale.Customer, err = sale.Customer.ValidateSAFTText("customer"); err != nil {
		return nil, err
	}
	sig, err := s.ensureSigner()
	if err != nil {
		return nil, err
	}
	rec, err := s.db.CorrectSale(ctx, sig, store.CorrectSaleParams{
		AnnulParams: p, Buyer: sale.Customer, BuyerIsBusiness: req.Buyer.Business, StationID: req.StationID,
		FiscalTerminalID: req.FiscalTerminalID, FiscalTerminalLabel: req.FiscalTerminalLabel, InvoiceLocale: s.invoiceLocale(),
	})
	if err != nil {
		return nil, annulErr(err)
	}
	if !rec.IdempotentHit {
		s.auditDocument("SALE_CORRECT", req.OperatorID, req.DocumentID, map[string]string{"replaced_by": rec.InvoiceNo, "reason": p.Reason})
	}
	return issueResult(rec), nil
}

// annulParams checks what both entries need. Whoever may issue credit notes may annul.
func (s *FiscalService) annulParams(req domain.AnnulRequest) (store.AnnulParams, error) {
	var none store.AnnulParams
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
	return store.AnnulParams{StoreID: req.StoreID, RequestID: req.RequestID, DocumentID: req.DocumentID,
		OperatorID: req.OperatorID, Reason: reason}, nil
}

func annulErr(err error) error {
	switch {
	case errors.Is(err, store.ErrConflict):
		return coded(ErrCodeIdempotencyConflict, err.Error())
	case errors.Is(err, store.ErrNotFound):
		return coded(ErrCodeNotFound, "invoice not found")
	case errors.Is(err, store.ErrAnnulNotAllowed):
		return coded(ErrCodeAnnulNotAllowed, err.Error())
	case errors.Is(err, store.ErrSaleHasNotes):
		return coded(ErrCodeAnnulHasNotes, err.Error())
	case errors.Is(err, store.ErrNoteReceived):
		return coded(ErrCodeAnnulHasReceipt, err.Error())
	case errors.Is(err, store.ErrCreditReinvoiced):
		return coded(ErrCodeAnnulReinvoiced, err.Error())
	case errors.Is(err, store.ErrSeriesMissing):
		return coded(ErrCodeSeriesMissing, err.Error())
	case errors.Is(err, store.ErrClockRollback):
		return coded(ErrCodeClockRollback, "system clock is earlier than last issued document")
	}
	return failedAs("annul_failed", err)
}

// auditDocument is the ONLY audit entry for annulling or correcting an issued document.
func (s *FiscalService) auditDocument(action, operatorID, documentID string, detail map[string]string) {
	b, _ := json.Marshal(detail)
	_ = s.db.InsertAuditLog(operatorID, action, "invoice", documentID, string(b))
}

// auditDocumentAnnul records an annulled PF, CM, GR or GT once; a repeated request adds nothing.
func (s *FiscalService) auditDocumentAnnul(rec *store.IssueRecord, operatorID, reason string) {
	if !rec.IdempotentHit {
		s.auditDocument("DOCUMENT_ANNUL", operatorID, rec.DocumentID, map[string]string{"invoice_no": rec.InvoiceNo, "reason": reason})
	}
}
