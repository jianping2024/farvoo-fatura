package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"farvoo-fiscal-agent/internal/fiscal/catalog"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/ptnif"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

const (
	ErrCodeDeliveryNotAllowed     = "delivery_not_allowed"
	ErrCodeATTransportUnavailable = "at_transport_unavailable"
	ErrCodeATTransportRejected    = "at_transport_rejected"
	// ErrCodeATNumberTaken: AT already holds a transport document with this number (ReturnCode -3);
	// the local series is behind AT and must be reconciled before issuing again.
	ErrCodeATNumberTaken = "at_number_taken"
	// ErrCodeMovementStartPast: GR/GT movement_start_at is before Lisbon "now" (AT -100).
	ErrCodeMovementStartPast = "movement_start_past"
	// ErrCodeRecipientNameRequired: GR/GT recipient name empty or the walk-in placeholder.
	ErrCodeRecipientNameRequired = "recipient_name_required"
	// ErrCodeTransferNIFNotStore: GT transfer recipient NIF is not the store's own NIF.
	ErrCodeTransferNIFNotStore = "transfer_nif_not_store"
	// ErrCodeCustomerNIFIsStore: GT customer delivery uses the store's own NIF.
	ErrCodeCustomerNIFIsStore = "customer_nif_is_store"
)

// IssueDeliveryNote is the ONLY orchestration entry for GR issuance.
// Order: validate → TransportClient.RegisterDocument → store.IssueGR.
func (s *FiscalService) IssueDeliveryNote(ctx context.Context, req domain.DeliveryNoteRequest) (*domain.IssueResult, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("fiscal: service not configured")
	}
	if req.RequestID == "" {
		return nil, coded(ErrCodeValidationFailed, "request_id required")
	}
	if req.OperatorID == "" {
		return nil, coded(ErrCodeValidationFailed, "operator_id required")
	}
	if len(req.Snapshot.Lines) == 0 {
		return nil, coded(ErrCodeValidationFailed, "lines required")
	}
	if err := validateSaleText(&req.Snapshot); err != nil {
		return nil, err
	}
	if req.StoreID == "" {
		req.StoreID = s.storeID
	}
	moveAt := strings.TrimSpace(req.MovementStartAt)
	if moveAt == "" {
		return nil, coded(ErrCodeValidationFailed, "movement_start_at required")
	}
	if err := validateGRCustomer(req.Snapshot.Customer, req.RecipientIsVATPayer); err != nil {
		var ce *CodedError
		if errors.As(err, &ce) {
			return nil, err
		}
		return nil, coded(ErrCodeValidationFailed, err.Error())
	}
	shipFrom, shipTo, err := s.resolveShipPoints(req.StoreID, req.Snapshot.Customer, req.ShipFrom, req.ShipTo)
	if err != nil {
		return nil, err
	}

	sig, err := s.ensureSigner()
	if err != nil {
		return nil, err
	}
	moveAt = normalizeMovementStart(moveAt)

	s.transportMu.Lock()
	defer s.transportMu.Unlock()
	params := store.IssueGRParams{
		StoreID:             req.StoreID,
		RequestID:           req.RequestID,
		Snapshot:            req.Snapshot,
		OperatorID:          req.OperatorID,
		StationID:           req.StationID,
		FiscalTerminalID:    req.FiscalTerminalID,
		FiscalTerminalLabel: req.FiscalTerminalLabel,
		InvoiceLocale:       s.invoiceLocale(),
		ShipFrom:            shipFrom,
		ShipTo:              shipTo,
		MovementStartAt:     moveAt,
		RecipientIsVATPayer: req.RecipientIsVATPayer,
	}
	// Retry of an issued request: return it, even after its start time, and never tell AT twice.
	if rec, hit, err := s.db.IssuedGR(params); errors.Is(err, store.ErrConflict) {
		return nil, coded(ErrCodeIdempotencyConflict, err.Error())
	} else if err != nil {
		return nil, err
	} else if hit {
		return issueResultFromRecord(rec), nil
	}
	if err := assertMovementStartNotPast(moveAt); err != nil {
		return nil, err
	}
	comm, err := s.communicateTransport(ctx, req.StoreID, "GR", req.Snapshot, shipFrom, shipTo, moveAt)
	if err != nil {
		return nil, err
	}

	params.ATDocCodeID, params.ExpectedSeq = comm.atRes.ATDocCodeID, comm.prep.Seq
	rec, err := s.db.IssueGR(ctx, sig, params)
	if errors.Is(err, store.ErrConflict) {
		return nil, coded(ErrCodeIdempotencyConflict, err.Error())
	}
	if errors.Is(err, store.ErrGRSeriesMissing) {
		return nil, coded(ErrCodeSeriesMissing, "no ACTIVE GR series with validation_code")
	}
	if errors.Is(err, store.ErrClockRollback) {
		return nil, coded(ErrCodeClockRollback, "system clock is earlier than last issued document")
	}
	if err != nil {
		if strings.Contains(err.Error(), "required") || strings.Contains(err.Error(), "NIF") || strings.Contains(err.Error(), "address") {
			return nil, coded(ErrCodeValidationFailed, err.Error())
		}
		return nil, s.transportCommitFailed(req.OperatorID, comm, err)
	}
	return &domain.IssueResult{
		DocumentID: rec.DocumentID, InvoiceNo: rec.InvoiceNo, ATCUD: rec.ATCUD,
		DocumentType: rec.DocumentType, DocumentStatus: rec.DocumentStatus,
		PrintJobID: rec.PrintJobID, PrintStatus: rec.PrintStatus,
		IssuedAt: rec.IssuedAt, IdempotentHit: rec.IdempotentHit,
	}, nil
}

func validateGRCustomer(c domain.CustomerInput, vatPayer bool) error {
	name := strings.TrimSpace(c.CompanyName)
	nif := strings.TrimSpace(c.TaxID)
	// NIF first: with an empty NIF the sales override already replaced the name with the placeholder.
	if vatPayer && (nif == "" || nif == ptnif.FinalConsumer) {
		return fmt.Errorf("VAT payer requires real NIF")
	}
	// GR/GT recipient must be named; "Consumidor Final" is a sales-invoice placeholder, not a name.
	if name == "" || strings.EqualFold(name, ptnif.FinalConsumerName) {
		return coded(ErrCodeRecipientNameRequired, "recipient name required")
	}
	// Address shape: ONLY domain.Address.ValidatePT (same role/part as resolveShipPoints).
	if err := customerAddress(c).ValidatePT("customer"); err != nil {
		var ia *domain.IncompleteAddressError
		if errors.As(err, &ia) {
			return codedField(ErrCodeTransportAddressIncomplete, err.Error(), ia.Field, ia.Part)
		}
		return coded(ErrCodeTransportAddressIncomplete, err.Error())
	}
	return nil
}

// applyManualRecipient is the ONLY manual GR/GT recipient step after BuildManualSaleSnapshot:
// form address onto the snapshot; a non-VAT recipient keeps the typed name with an empty TaxID.
// BuildManualSaleSnapshot (via domain.ApplyBuyer) stores tax id 999999990 when NIF is empty
// and keeps a supplied name. GR/GT must not inherit that tax id.
func applyManualRecipient(snap *domain.SaleSnapshot, in catalog.ManualIssueInput, vatPayer bool) {
	if a := strings.TrimSpace(in.CustomerAddress); a != "" {
		snap.Customer.AddressDetail = a
	}
	if c := strings.TrimSpace(in.CustomerCity); c != "" {
		snap.Customer.City = c
	}
	if p := strings.TrimSpace(in.CustomerPostalCode); p != "" {
		snap.Customer.PostalCode = p
	}
	// The typed name, not the sales default: validateGRCustomer must see a missing name.
	snap.Customer.CompanyName = strings.TrimSpace(in.CustomerName)
	if !vatPayer {
		snap.Customer.TaxID = ""
	}
}

// IssueManualDeliveryNote builds a manual snapshot then IssueDeliveryNote — ONLY manual GR entry.
func (s *FiscalService) IssueManualDeliveryNote(ctx context.Context, in catalog.ManualIssueInput, operatorID, stationID, fiscalTerminalID, fiscalTerminalLabel string) (*domain.IssueResult, error) {
	if strings.TrimSpace(in.RequestID) == "" {
		return nil, coded(ErrCodeValidationFailed, "request_id required")
	}
	if strings.TrimSpace(operatorID) == "" {
		return nil, coded(ErrCodeValidationFailed, "operator_id required")
	}
	if strings.TrimSpace(in.PaymentMethod) == "" {
		in.PaymentMethod = "CASH"
	}
	vat := true
	if in.RecipientIsVATPayer != nil {
		vat = *in.RecipientIsVATPayer
	}
	snap, err := s.manualSnapshot(in)
	if err != nil {
		return nil, err
	}
	applyManualRecipient(&snap, in, vat)
	return s.IssueDeliveryNote(ctx, domain.DeliveryNoteRequest{
		StoreID:             s.storeID,
		RequestID:           in.RequestID,
		OperatorID:          operatorID,
		StationID:           stationID,
		FiscalTerminalID:    fiscalTerminalID,
		FiscalTerminalLabel: fiscalTerminalLabel,
		Snapshot:            snap,
		ShipFrom:            in.ShipFrom,
		ShipTo:              in.ShipTo,
		MovementStartAt:     in.MovementStartAt,
		RecipientIsVATPayer: vat,
	})
}

// AnnulDeliveryNote is the GR entry into annulMovement.
func (s *FiscalService) AnnulDeliveryNote(ctx context.Context, req domain.AnnulDeliveryNoteRequest) (*domain.IssueResult, error) {
	return s.annulMovement(ctx, "GR", req.StoreID, req.RequestID, req.OperatorID, req.DocumentID, req.Reason)
}
