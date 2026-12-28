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

// IssueTransportNote is the ONLY orchestration entry for GT issuance.
// Order: validate purpose/recipient → TransportClient.RegisterDocument(MovementType=GT) → store.IssueGT.
func (s *FiscalService) IssueTransportNote(ctx context.Context, req domain.TransportNoteRequest) (*domain.IssueResult, error) {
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
	purpose := strings.TrimSpace(req.MovementPurpose)
	if purpose != domain.MovementPurposeTransfer && purpose != domain.MovementPurposeCustomer {
		return nil, refusal.New(refusal.RequestIncomplete, "movement_purpose must be transfer or customer")
	}
	moveAt := strings.TrimSpace(req.MovementStartAt)
	if moveAt == "" {
		return nil, refusal.New(refusal.MovementStartInvalid, "movement_start_at required")
	}

	storeNIF, err := s.storeTaxpayerNIF(req.StoreID)
	if err != nil {
		return nil, err
	}
	vat := req.RecipientIsVATPayer
	if purpose == domain.MovementPurposeTransfer {
		vat = true
		nif := strings.TrimSpace(req.Snapshot.Customer.TaxID)
		if nif != storeNIF {
			return nil, coded(ErrCodeTransferNIFNotStore, "transfer requires customer NIF equal to store tax_registration_number")
		}
	} else {
		custNIF := strings.TrimSpace(req.Snapshot.Customer.TaxID)
		if custNIF == storeNIF {
			return nil, coded(ErrCodeCustomerNIFIsStore, "customer purpose must not use store NIF")
		}
	}
	if err := validateGRCustomer(req.Snapshot.Customer, vat); err != nil {
		return nil, err
	}
	shipFrom, shipTo, err := s.resolveShipPoints(req.StoreID, req.Snapshot.Customer, req.ShipFrom, req.ShipTo)
	if err != nil {
		return nil, err
	}

	sig, err := s.ensureSigner()
	if err != nil {
		return nil, err
	}
	if req.Recovery, err = s.checkRecovery(req.StoreID, req.OperatorID, req.Recovery); err != nil {
		return nil, err
	}
	moveAt = normalizeMovementStart(moveAt)

	s.transportMu.Lock()
	defer s.transportMu.Unlock()
	params := store.IssueGTParams{
		StoreID:             req.StoreID,
		RequestID:           req.RequestID,
		Snapshot:            req.Snapshot,
		OperatorID:          req.OperatorID,
		StationID:           req.StationID,
		FiscalTerminalID:    req.FiscalTerminalID,
		FiscalTerminalLabel: req.FiscalTerminalLabel,
		InvoiceLocale:       s.invoiceLocale(),
		MovementPurpose:     purpose,
		ShipFrom:            shipFrom,
		ShipTo:              shipTo,
		MovementStartAt:     moveAt,
		RecipientIsVATPayer: vat,
		Recovery:            req.Recovery,
	}
	// Retry of an issued request: return it, even after its start time, and never tell AT twice.
	if rec, hit, err := s.db.IssuedGT(params); errors.Is(err, store.ErrConflict) {
		return nil, coded(ErrCodeIdempotencyConflict, err.Error())
	} else if err != nil {
		return nil, err
	} else if hit {
		return issueResult(rec), nil
	}
	var comm *transportComm // nil: AT is not told
	if req.Recovery != nil {
		params.ATDocCodeID = req.Recovery.ATDocCode
	} else {
		if err := assertMovementStartNotPast(moveAt); err != nil {
			return nil, err
		}
		if comm, err = s.communicateTransport(ctx, req.StoreID, "GT", req.Snapshot, shipFrom, shipTo, moveAt); err != nil {
			return nil, err
		}
		params.ATDocCodeID, params.ExpectedSeq = comm.atRes.ATDocCodeID, comm.prep.Seq
	}
	rec, err := s.db.IssueGT(ctx, sig, params)
	if errors.Is(err, store.ErrConflict) {
		return nil, coded(ErrCodeIdempotencyConflict, err.Error())
	}
	if errors.Is(err, store.ErrSeriesMissing) {
		return nil, coded(ErrCodeSeriesMissing, err.Error())
	}
	if errors.Is(err, store.ErrClockRollback) {
		return nil, coded(ErrCodeClockRollback, "system clock is earlier than last issued document")
	}
	if err != nil && comm != nil {
		return nil, s.transportCommitFailed(req.OperatorID, comm, err)
	}
	if err != nil {
		return nil, failedAs("issue_failed", err)
	}
	s.auditRecovery(rec, req.OperatorID, req.Recovery)
	return issueResult(rec), nil
}

func (s *FiscalService) storeTaxpayerNIF(storeID string) (string, error) {
	var nif string
	err := s.db.SQL.QueryRow(`SELECT tax_registration_number FROM taxpayer_settings WHERE store_id=?`, storeID).Scan(&nif)
	if err != nil {
		return "", coded(ErrCodeTaxpayerMissing, "taxpayer settings required")
	}
	nif = strings.TrimSpace(nif)
	if nif == "" {
		return "", coded(ErrCodeTaxpayerMissing, "taxpayer NIF required")
	}
	return nif, nil
}

// IssueManualTransportNote builds a manual snapshot then IssueTransportNote — ONLY manual GT entry.
func (s *FiscalService) IssueManualTransportNote(ctx context.Context, in catalog.ManualIssueInput, operatorID, stationID, fiscalTerminalID, fiscalTerminalLabel string) (*domain.IssueResult, error) {
	if strings.TrimSpace(in.RequestID) == "" {
		return nil, refusal.New(refusal.RequestIncomplete, "request_id required")
	}
	if strings.TrimSpace(operatorID) == "" {
		return nil, refusal.New(refusal.RequestIncomplete, "operator_id required")
	}
	purpose := strings.TrimSpace(in.MovementPurpose)
	if purpose != domain.MovementPurposeTransfer && purpose != domain.MovementPurposeCustomer {
		return nil, refusal.New(refusal.RequestIncomplete, "movement_purpose must be transfer or customer")
	}
	if strings.TrimSpace(in.PaymentMethod) == "" {
		in.PaymentMethod = "CASH"
	}
	vat := true
	if purpose == domain.MovementPurposeCustomer {
		if in.RecipientIsVATPayer != nil {
			vat = *in.RecipientIsVATPayer
		}
	}
	snap, err := s.manualSnapshot(in)
	if err != nil {
		return nil, err
	}
	applyManualRecipient(&snap, in, vat)
	return s.IssueTransportNote(ctx, domain.TransportNoteRequest{
		StoreID:             s.storeID,
		RequestID:           in.RequestID,
		OperatorID:          operatorID,
		StationID:           stationID,
		FiscalTerminalID:    fiscalTerminalID,
		FiscalTerminalLabel: fiscalTerminalLabel,
		Snapshot:            snap,
		MovementPurpose:     purpose,
		ShipFrom:            in.ShipFrom,
		ShipTo:              in.ShipTo,
		MovementStartAt:     in.MovementStartAt,
		RecipientIsVATPayer: vat,
		Recovery:            in.Recovery,
	})
}

// AnnulTransportNote is the GT entry into annulMovement.
func (s *FiscalService) AnnulTransportNote(ctx context.Context, req domain.AnnulTransportNoteRequest) (*domain.IssueResult, error) {
	return s.annulMovement(ctx, "GT", req.StoreID, req.RequestID, req.OperatorID, req.DocumentID, req.Reason)
}
