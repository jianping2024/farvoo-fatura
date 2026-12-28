package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/catalog"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

const (
	ErrCodeProformaNotAllowed = "proforma_not_allowed"
	ErrCodeAnnulNotAllowed    = "annul_not_allowed"
)

// IssueProforma is the ONLY orchestration entry for PF issuance.
func (s *FiscalService) IssueProforma(ctx context.Context, req domain.ProformaRequest) (*domain.IssueResult, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("fiscal: service not configured")
	}
	if req.RequestID == "" {
		return nil, refusal.New(refusal.RequestIncomplete, "request_id required")
	}
	if req.OperatorID == "" {
		return nil, refusal.New(refusal.RequestIncomplete, "operator_id required")
	}
	if len(req.Snapshot.Lines) == 0 {
		return nil, refusal.New(refusal.LinesRequired, "lines required")
	}
	if err := validateSaleText(&req.Snapshot); err != nil {
		return nil, err
	}
	if req.StoreID == "" {
		req.StoreID = s.storeID
	}
	validUntil := strings.TrimSpace(req.ValidUntil)
	if validUntil != "" {
		if _, err := time.Parse("2006-01-02", validUntil); err != nil {
			return nil, refusal.New(refusal.ValidUntilInvalid, "valid_until must be YYYY-MM-DD")
		}
	}
	sig, err := s.ensureSigner()
	if err != nil {
		return nil, err
	}
	if req.Recovery, err = s.checkRecovery(req.StoreID, req.OperatorID, req.Recovery); err != nil {
		return nil, err
	}
	rec, err := s.db.IssuePF(ctx, sig, store.IssueWorkingDocParams{
		StoreID:             req.StoreID,
		RequestID:           req.RequestID,
		Snapshot:            req.Snapshot,
		OperatorID:          req.OperatorID,
		StationID:           req.StationID,
		FiscalTerminalID:    req.FiscalTerminalID,
		FiscalTerminalLabel: req.FiscalTerminalLabel,
		InvoiceLocale:       s.invoiceLocale(),
		ValidUntil:          validUntil,
		Recovery:            req.Recovery,
	})
	if errors.Is(err, store.ErrConflict) {
		return nil, coded(ErrCodeIdempotencyConflict, err.Error())
	}
	if errors.Is(err, store.ErrSeriesMissing) {
		return nil, coded(ErrCodeSeriesMissing, err.Error())
	}
	if errors.Is(err, store.ErrClockRollback) {
		return nil, coded(ErrCodeClockRollback, "system clock is earlier than last issued document")
	}
	if err != nil {
		return nil, failedAs("issue_failed", err)
	}
	s.auditRecovery(rec, req.OperatorID, req.Recovery)
	return issueResult(rec), nil
}

// IssueManualProforma builds a manual snapshot then IssueProforma — ONLY manual PF entry.
func (s *FiscalService) IssueManualProforma(ctx context.Context, in catalog.ManualIssueInput, operatorID, stationID, fiscalTerminalID, fiscalTerminalLabel string) (*domain.IssueResult, error) {
	if strings.TrimSpace(in.RequestID) == "" {
		return nil, refusal.New(refusal.RequestIncomplete, "request_id required")
	}
	if strings.TrimSpace(operatorID) == "" {
		return nil, refusal.New(refusal.RequestIncomplete, "operator_id required")
	}
	if strings.TrimSpace(in.PaymentMethod) == "" {
		in.PaymentMethod = "CASH" // PF ignores payments; snapshot builder still needs a known method
	}
	snap, err := s.manualSnapshot(in)
	if err != nil {
		return nil, err
	}
	return s.IssueProforma(ctx, domain.ProformaRequest{
		StoreID:             s.storeID,
		RequestID:           in.RequestID,
		OperatorID:          operatorID,
		StationID:           stationID,
		FiscalTerminalID:    fiscalTerminalID,
		FiscalTerminalLabel: fiscalTerminalLabel,
		Snapshot:            snap,
		ValidUntil:          in.ValidUntil,
		Recovery:            in.Recovery,
	})
}

// AnnulProforma is the ONLY orchestration entry for PF annulment.
func (s *FiscalService) AnnulProforma(ctx context.Context, req domain.AnnulWorkingDocRequest) (*domain.IssueResult, error) {
	p, err := s.annulWorkingDocParams(req)
	if err != nil {
		return nil, err
	}
	rec, err := s.db.AnnulPF(ctx, p)
	return s.annulWorkingDocResult(p, rec, err)
}

func (s *FiscalService) annulWorkingDocParams(req domain.AnnulWorkingDocRequest) (store.AnnulWorkingDocParams, error) {
	var none store.AnnulWorkingDocParams
	if s == nil || s.db == nil {
		return none, fmt.Errorf("fiscal: service not configured")
	}
	if req.RequestID == "" || req.OperatorID == "" || req.DocumentID == "" {
		return none, refusal.New(refusal.RequestIncomplete, "request_id, operator_id and document id required")
	}
	reason, err := domain.ValidateStatusReason(req.Reason)
	if err != nil {
		return none, err
	}
	if req.StoreID == "" {
		req.StoreID = s.storeID
	}
	return store.AnnulWorkingDocParams{
		StoreID: req.StoreID, RequestID: req.RequestID, DocumentID: req.DocumentID, OperatorID: req.OperatorID, Reason: reason,
	}, nil
}

func (s *FiscalService) annulWorkingDocResult(p store.AnnulWorkingDocParams, rec *store.IssueRecord, err error) (*domain.IssueResult, error) {
	switch {
	case err == nil:
		s.auditDocumentAnnul(rec, p.OperatorID, p.Reason)
		return issueResult(rec), nil
	case errors.Is(err, store.ErrConflict):
		return nil, coded(ErrCodeIdempotencyConflict, err.Error())
	case errors.Is(err, store.ErrNotFound):
		return nil, coded(ErrCodeNotFound, "document not found")
	case errors.Is(err, store.ErrProformaNotAllowed), errors.Is(err, store.ErrConsultaNotAllowed):
		return nil, coded(ErrCodeAnnulNotAllowed, "document cannot be annulled")
	}
	return nil, failedAs("annul_failed", err)
}
