package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"farvoo-fiscal-agent/internal/fiscal/catalog"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// ErrCodeConsultaNotAllowed: the CM is annulled, or belongs to a restaurant bill, which the
// restaurant invoices itself when it is paid.
const ErrCodeConsultaNotAllowed = "consulta_not_allowed"

// IssueConsultaMesa is the ONLY orchestration entry for CM (consulta de mesa) issuance: the bills the
// restaurant asks for and those made by hand here.
func (s *FiscalService) IssueConsultaMesa(ctx context.Context, req domain.ConsultaRequest) (*domain.IssueResult, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("fiscal: service not configured")
	}
	if req.RequestID == "" || req.OperatorID == "" {
		return nil, refusal.New(refusal.RequestIncomplete, "request_id and operator_id required")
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
	sig, err := s.ensureSigner()
	if err != nil {
		return nil, err
	}
	if req.Recovery, err = s.checkRecovery(req.StoreID, req.OperatorID, req.Recovery); err != nil {
		return nil, err
	}
	rec, err := s.db.IssueCM(ctx, sig, store.IssueWorkingDocParams{
		StoreID: req.StoreID, RequestID: req.RequestID, Snapshot: req.Snapshot, OperatorID: req.OperatorID, StationID: req.StationID,
		FiscalTerminalID: req.FiscalTerminalID, FiscalTerminalLabel: req.FiscalTerminalLabel, InvoiceLocale: s.invoiceLocale(), Recovery: req.Recovery,
	})
	switch {
	case err == nil:
		s.auditRecovery(rec, req.OperatorID, req.Recovery)
		return issueResult(rec), nil
	case errors.Is(err, store.ErrConflict):
		return nil, coded(ErrCodeIdempotencyConflict, err.Error())
	case errors.Is(err, store.ErrSeriesMissing):
		return nil, coded(ErrCodeSeriesMissing, err.Error())
	case errors.Is(err, store.ErrClockRollback):
		return nil, coded(ErrCodeClockRollback, "system clock is earlier than last issued document")
	}
	return nil, failedAs("issue_failed", err)
}

// IssueManualConsulta builds a manual snapshot then IssueConsultaMesa — ONLY manual CM entry.
func (s *FiscalService) IssueManualConsulta(ctx context.Context, in catalog.ManualIssueInput, operatorID, stationID, fiscalTerminalID, fiscalTerminalLabel string) (*domain.IssueResult, error) {
	if strings.TrimSpace(in.PaymentMethod) == "" {
		in.PaymentMethod = domain.PaymentCash // nothing is paid; the snapshot builder needs a known method
	}
	snap, err := s.manualSnapshot(in)
	if err != nil {
		return nil, err
	}
	return s.IssueConsultaMesa(ctx, domain.ConsultaRequest{
		StoreID: s.storeID, RequestID: in.RequestID, OperatorID: operatorID, StationID: stationID,
		FiscalTerminalID: fiscalTerminalID, FiscalTerminalLabel: fiscalTerminalLabel, Snapshot: snap, Recovery: in.Recovery,
	})
}

// AnnulConsultaMesa is the ONLY orchestration entry for CM annulment. A bill that disappears is how
// takings are hidden, so it needs the same permission as annulling an invoice.
func (s *FiscalService) AnnulConsultaMesa(ctx context.Context, req domain.AnnulWorkingDocRequest) (*domain.IssueResult, error) {
	p, err := s.annulWorkingDocParams(req)
	if err != nil {
		return nil, err
	}
	allowed, err := s.db.OperatorCanIssueNC(p.StoreID, p.OperatorID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if !allowed {
		return nil, coded(ErrCodeNotePermission, "operator cannot annul documents")
	}
	rec, err := s.db.AnnulCM(ctx, p)
	return s.annulWorkingDocResult(p, rec, err)
}
