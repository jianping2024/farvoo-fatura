package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/at"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/protect"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// ErrCodeTransportAddressIncomplete: GR/GT customer, load or unload address is not a
// complete Portuguese address (AT rule, enforced in every env so mock matches live).
const ErrCodeTransportAddressIncomplete = "transport_address_incomplete"

const (
	// ErrCodeATAnnulUnclear: AT refused to annul a document it never confirmed. The user has to look whether
	// AT has it.
	ErrCodeATAnnulUnclear = "at_annul_unclear"
	// ErrCodeAnnulAfterStart: a document AT confirmed cannot be annulled once its transport has started.
	ErrCodeAnnulAfterStart = "annul_after_start"
	// ErrCodeATDocCodeInvalid: what was typed is no AT code.
	ErrCodeATDocCodeInvalid = "at_doc_code_invalid"
	// ErrCodeMovementNotOpen: the document already has its code, or was annulled.
	ErrCodeMovementNotOpen = "movement_not_open"
)

// customerAddress is the customer snapshot's address as a structured value.
func customerAddress(c domain.CustomerInput) domain.Address {
	return domain.Address{Detail: c.AddressDetail, City: c.City, PostalCode: c.PostalCode, Country: c.Country}
}

// resolveShipPoints is the ONLY GR/GT address rule: an omitted load point is the store
// address, an omitted unload point is the customer address; customer + both points must
// then be complete PT addresses.
func (s *FiscalService) resolveShipPoints(storeID string, cust domain.CustomerInput, from, to domain.Address) (domain.Address, domain.Address, error) {
	if from.IsZero() {
		t, err := s.db.GetTaxpayerSettings(storeID)
		if errors.Is(err, store.ErrNotFound) {
			return from, to, coded(ErrCodeTaxpayerMissing, "configure taxpayer first")
		}
		if err != nil {
			return from, to, err
		}
		from = domain.Address{Detail: t.AddressDetail, City: t.City, PostalCode: t.PostalCode, Country: t.Country}
	}
	if to.IsZero() {
		to = customerAddress(cust)
	}
	for _, p := range []struct {
		field string
		addr  domain.Address
	}{{"customer", customerAddress(cust)}, {"ship_from", from}, {"ship_to", to}} {
		if err := p.addr.ValidatePT(p.field); err != nil {
			var ia *domain.IncompleteAddressError
			if errors.As(err, &ia) {
				return from, to, codedField(ErrCodeTransportAddressIncomplete, err.Error(), ia.Field, ia.Part)
			}
			return from, to, coded(ErrCodeTransportAddressIncomplete, err.Error())
		}
	}
	// Customer text was checked with the snapshot (validateSaleText); the two points here.
	from, err := from.Normalize().ValidateSAFTText("ship_from")
	if err != nil {
		return from, to, err
	}
	to, err = to.Normalize().ValidateSAFTText("ship_to")
	if err != nil {
		return from, to, err
	}
	return from, to, nil
}

func toATAddress(a domain.Address) at.TransportAddress {
	n := a.Normalize()
	return at.TransportAddress{Detail: n.Detail, City: n.City, PostalCode: n.PostalCode}
}

// normalizeMovementStart yields Lisbon wall time "YYYY-MM-DDTHH:MM:SS" (AT xsd:dateTime):
// pads "YYYY-MM-DDTHH:MM" and converts RFC3339 (DeliveryNoteRequest allows both).
func normalizeMovementStart(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 16 {
		return s + ":00"
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		loc, err := time.LoadLocation("Europe/Lisbon")
		if err != nil {
			loc = time.UTC
		}
		return t.In(loc).Format("2006-01-02T15:04:05")
	}
	return s
}

func lisbonLocation() *time.Location {
	loc, err := time.LoadLocation("Europe/Lisbon")
	if err != nil {
		return time.UTC
	}
	return loc
}

// assertMovementStartNotPast is the ONLY GR/GT rule that movement_start_at must not be
// earlier than the current Lisbon minute (AT ReturnCode -100). Call after normalizeMovementStart.
func assertMovementStartNotPast(moveAt string) error {
	past, err := domain.MovementStartPast(moveAt, time.Now())
	if err != nil {
		return refusal.New(refusal.MovementStartInvalid, "movement_start_at must be YYYY-MM-DDTHH:MM:SS")
	}
	if past {
		return coded(ErrCodeMovementStartPast, "movement start is before current Lisbon time")
	}
	return nil
}

// mapSeriesRegisterError maps AT series failures to stable service codes.
func mapSeriesRegisterError(err error) error {
	if refusal.As(err) != nil {
		return err
	}
	var rejected *at.SeriesRejectedError
	if errors.As(err, &rejected) {
		return coded(ErrCodeATSeriesRejected, rejected.Msg)
	}
	return coded(ErrCodeATSOAPFailed, err.Error())
}

// mapTransportRegisterError maps AT's refusal of an annulment to stable service codes.
func mapTransportRegisterError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, at.ErrTransportInvalid):
		return refusal.New(refusal.TransportDataInvalid, "%s", err)
	case errors.Is(err, at.ErrTransportUnavailable):
		return coded(ErrCodeATTransportUnavailable, err.Error())
	default:
		var te *at.TransportError
		if !errors.As(err, &te) {
			return coded(ErrCodeATTransportRejected, err.Error())
		}
		switch te.Hint {
		case at.HintMovementStartPast, at.HintStartedAtAT:
			return coded(ErrCodeAnnulAfterStart, te.Message)
		case at.HintNumberTaken:
			return coded(ErrCodeATNumberTaken, te.Message)
		}
		// AT's own ReturnMessage (e.g. -1 "O NIF do destinatário … não é válido"); Admin prefixes it.
		return coded(ErrCodeATTransportRejected, te.Message)
	}
}

// transportCredentials reads the AT sub-user for storeID. Missing credentials yield empty
// user and password (mock ignores them). ONLY reader of at_credentials for transport SOAP.
func (s *FiscalService) transportCredentials(storeID string) (string, string, error) {
	cred, err := s.db.GetATCredentials(storeID)
	if errors.Is(err, store.ErrNotFound) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	p, err := protect.Open(s.dataDir, cred.PasswordCiphertext, cred.WrapMeta)
	if err != nil {
		return "", "", err
	}
	return cred.Username, string(p), nil
}

// lockMovement keeps two reports of the same document apart; others go on meanwhile. PrepareMachineSwap
// waits for all of them.
func (s *FiscalService) lockMovement(documentID string) (unlock func()) {
	s.transportMu.RLock()
	v, _ := s.movements.LoadOrStore(documentID, &sync.Mutex{})
	one := v.(*sync.Mutex)
	one.Lock()
	return func() {
		one.Unlock()
		s.transportMu.RUnlock()
	}
}

// tellAT is the ONLY envioDocumentoTransporte call: status N reports the document, A its annulment.
// Caller holds lockMovement.
func (s *FiscalService) tellAT(ctx context.Context, storeID, status string, m *store.CommunicatedMovement) (*at.TransportResult, error) {
	user, pass, err := s.transportCredentials(storeID)
	if err != nil {
		return nil, &at.TransportError{Kind: at.ErrTransportUnavailable, Message: err.Error()}
	}
	doc := at.TransportDocument{
		Username: user, Password: pass,
		TaxRegistrationNumber: m.IssuerNIF,
		CompanyName:           m.IssuerName,
		CompanyAddress:        at.TransportAddress{Detail: m.IssuerAddr, City: m.IssuerCity, PostalCode: m.IssuerPost},
		DocumentNumber:        m.InvoiceNo,
		ATCUD:                 m.ATCUD,
		ATDocCodeID:           m.ATDocCodeID,
		MovementType:          m.DocumentType,
		MovementStatus:        status,
		MovementDate:          m.IssueDate,
		MovementStartTime:     normalizeMovementStart(m.MovementStart),
		CustomerTaxID:         strings.TrimSpace(m.Customer.TaxID),
		CustomerName:          strings.TrimSpace(m.Customer.CompanyName),
		CustomerAddress:       toATAddress(customerAddress(m.Customer)),
		ShipFrom:              toATAddress(m.ShipFrom),
		ShipTo:                toATAddress(m.ShipTo),
	}
	for _, ln := range m.Lines {
		doc.Lines = append(doc.Lines, at.TransportLine{
			Description: ln.Description, Quantity: ln.Quantity, UnitOfMeasure: ln.UnitOfMeasure, UnitPrice: ln.UnitPriceNet,
		})
	}
	tc := s.transport
	if tc == nil {
		tc = at.NewTransportFromEnv()
	}
	return tc.RegisterDocument(ctx, doc)
}

func transportHint(err error) string {
	var te *at.TransportError
	if errors.As(err, &te) {
		return te.Hint
	}
	return ""
}

// atAnswer is AT's own text without our prefix, for the user.
func atAnswer(err error) string {
	var te *at.TransportError
	if errors.As(err, &te) && te.Message != "" {
		return te.Message
	}
	return err.Error()
}

// reportMovement tells AT about a document that waits for it and records the answer (also in m).
// Caller holds lockMovement.
func (s *FiscalService) reportMovement(ctx context.Context, storeID string, m *store.CommunicatedMovement) error {
	if err := assertMovementStartNotPast(normalizeMovementStart(m.MovementStart)); err != nil {
		return err
	}
	res, err := s.tellAT(ctx, storeID, "N", m)
	if err == nil && strings.TrimSpace(res.ATDocCodeID) == "" {
		err = &at.TransportError{Kind: at.ErrTransportRejected, Message: "empty ATDocCodeID"}
	}
	if err == nil {
		if err = s.db.ConfirmMovement(m.DocumentID, res.ATDocCodeID); err != nil {
			// The next report gets "number taken": the code must be found somewhere.
			detail, _ := json.Marshal(map[string]string{"invoice_no": m.InvoiceNo, "at_doc_code_id": res.ATDocCodeID, "error": err.Error()})
			_ = s.db.InsertAuditLog("", "at_transport_unsaved", "invoice", m.InvoiceNo, string(detail))
			return failedAs("issue_failed", fmt.Errorf("AT registered %s (ATDocCodeID %s) but it was not saved: %w", m.InvoiceNo, res.ATDocCodeID, err))
		}
		m.ATState, m.ATDocCodeID = domain.ATConfirmed, res.ATDocCodeID
		return nil
	}
	state := domain.ATRejected
	switch {
	case errors.Is(err, at.ErrTransportUnavailable):
		state = domain.ATPending
	case transportHint(err) == at.HintNumberTaken, transportHint(err) == at.HintAlreadyAnnulled:
		state = domain.ATNumberTaken
	}
	if e := s.db.SetMovementState(m.DocumentID, state, atAnswer(err)); e != nil {
		return e
	}
	m.ATState = state
	return nil
}

func isATUnavailable(err error) bool {
	var ce *CodedError
	return errors.As(err, &ce) && ce.Code == ErrCodeATTransportUnavailable
}

// settleAnnul carries out the annulment recorded in m.Annul: AT first, then here, so that both always say
// the same. Without an answer the request stays for the next try; refused, it is dropped and the document
// stands. notAtAT: the user looked it up and AT does not have the document. Caller holds lockMovement.
func (s *FiscalService) settleAnnul(ctx context.Context, storeID string, m *store.CommunicatedMovement, notAtAT bool) (*store.IssueRecord, error) {
	past := assertMovementStartNotPast(normalizeMovementStart(m.MovementStart))
	if m.ATState == domain.ATPending && past == nil {
		// Whether AT has it is open: report it again first, the answer tells.
		if err := s.reportMovement(ctx, storeID, m); err != nil {
			return nil, err
		}
		if m.ATState == domain.ATPending {
			return nil, coded(ErrCodeATTransportUnavailable, "AT did not answer the report of "+m.InvoiceNo)
		}
	}
	confirmed := m.ATState == domain.ATConfirmed || m.ATState == ""
	drop := func(why string, err error) (*store.IssueRecord, error) {
		if e := s.db.DropMovementAnnul(m.DocumentID, why); e != nil {
			return nil, e
		}
		return nil, err
	}
	if confirmed && past != nil {
		return drop(ErrCodeAnnulAfterStart, coded(ErrCodeAnnulAfterStart, "the transport of "+m.InvoiceNo+" has started"))
	}
	if m.ATState != domain.ATRejected {
		_, err := s.tellAT(ctx, storeID, "A", m)
		switch {
		case err == nil, transportHint(err) == at.HintAlreadyAnnulled:
		case errors.Is(err, at.ErrTransportUnavailable):
			return nil, mapTransportRegisterError(err)
		case confirmed:
			return drop(atAnswer(err), mapTransportRegisterError(err))
		case transportHint(err) == at.HintNumberTaken, transportHint(err) == at.HintStartedAtAT: // AT has it
			if e := s.db.SetMovementState(m.DocumentID, domain.ATNumberTaken, atAnswer(err)); e != nil {
				return nil, e
			}
			return drop(atAnswer(err), coded(ErrCodeATNumberTaken, atAnswer(err)))
		case !notAtAT:
			return drop(atAnswer(err), coded(ErrCodeATAnnulUnclear, atAnswer(err)))
		}
	}
	return s.annulMovementLocal(ctx, m.DocumentType, storeID, m.Annul.RequestID, m.Annul.OperatorID, m.DocumentID, m.Annul.Reason)
}

// annulMovement is the ONLY GR/GT annulment orchestration. Order: idempotent retry, status gates, the
// request is recorded, then settleAnnul. Without an answer from AT it stays recorded (annul_pending).
func (s *FiscalService) annulMovement(ctx context.Context, docType, storeID, requestID, operatorID, documentID, reason string, notAtAT bool) (*domain.IssueResult, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("fiscal: service not configured")
	}
	if requestID == "" {
		return nil, refusal.New(refusal.RequestIncomplete, "request_id required")
	}
	if operatorID == "" {
		return nil, refusal.New(refusal.RequestIncomplete, "operator_id required")
	}
	if documentID == "" {
		return nil, refusal.New(refusal.RequestIncomplete, "document id required")
	}
	reason, err := domain.ValidateStatusReason(reason)
	if err != nil {
		return nil, err
	}
	if storeID == "" {
		storeID = s.storeID
	}

	defer s.lockMovement(documentID)()
	if rec, hit, err := s.db.IssuedByRequestID(storeID, requestID); err != nil {
		return nil, err
	} else if hit && rec.DocumentID == documentID && rec.DocumentStatus == domain.WorkStatusAnnulled {
		return issueResult(rec), nil
	}

	m, err := s.loadMovement(storeID, documentID)
	if err != nil {
		return nil, err
	}
	if m.DocumentType != docType {
		return nil, coded(ErrCodeAnnulNotAllowed, docType+" cannot be annulled")
	}
	annulled := m.DocumentStatus == string(domain.WorkStatusAnnulled)
	if !annulled && m.DocumentStatus != string(domain.WorkStatusNormal) {
		return nil, coded(ErrCodeAnnulNotAllowed, docType+" cannot be annulled")
	}
	// Already annulled: the store business key returns the first result. AT never heard of a recovered
	// document's number.
	if annulled || m.Recovered {
		rec, err := s.annulMovementLocal(ctx, docType, storeID, requestID, operatorID, documentID, reason)
		if err != nil {
			return nil, err
		}
		return issueResult(rec), nil
	}
	m.Annul = &store.AnnulRequest{RequestID: requestID, OperatorID: operatorID, Reason: reason}
	if err := s.db.RequestMovementAnnul(documentID, *m.Annul); err != nil {
		return nil, err
	}
	rec, err := s.settleAnnul(ctx, storeID, m, notAtAT)
	if isATUnavailable(err) {
		return s.movementResult(documentID, false)
	}
	if err != nil {
		return nil, err
	}
	return issueResult(rec), nil
}

func (s *FiscalService) loadMovement(storeID, documentID string) (*store.CommunicatedMovement, error) {
	m, err := s.db.LoadCommunicatedMovement(storeID, documentID)
	if errors.Is(err, store.ErrNotFound) || err == nil && m.DocumentType != "GR" && m.DocumentType != "GT" {
		return nil, coded(ErrCodeNotFound, "document not found")
	}
	return m, err
}

// movementResult is a GR/GT as it stands now, with what is open at AT.
func (s *FiscalService) movementResult(documentID string, idempotentHit bool) (*domain.IssueResult, error) {
	rec, err := s.db.GetIssueRecordByID(documentID)
	if err != nil {
		return nil, err
	}
	rec.IdempotentHit = idempotentHit
	res := issueResult(rec)
	m, err := s.db.GetMovementAT(documentID)
	if err != nil {
		return nil, err
	}
	res.ATStatus, res.ATMessage = m.Status, m.Message
	return res, nil
}

// reportIssued reports a document that was just saved. It is issued whatever happens here.
func (s *FiscalService) reportIssued(ctx context.Context, storeID string, rec *store.IssueRecord) (*domain.IssueResult, error) {
	if _, err := s.RetryMovement(ctx, storeID, rec.DocumentID); err != nil {
		log.Printf("fiscal: report %s to AT: %v", rec.InvoiceNo, err)
	}
	return s.movementResult(rec.DocumentID, rec.IdempotentHit)
}

// RetryMovement continues what is open at AT for one document: the report or the annulment. What AT
// answers to a report is in the result's ATStatus; an error means that it could not be reported.
func (s *FiscalService) RetryMovement(ctx context.Context, storeID, documentID string) (*domain.IssueResult, error) {
	if storeID == "" {
		storeID = s.storeID
	}
	defer s.lockMovement(documentID)()
	m, err := s.loadMovement(storeID, documentID)
	if err != nil {
		return nil, err
	}
	switch {
	case m.DocumentStatus == string(domain.WorkStatusAnnulled):
	case m.Annul != nil:
		if _, err = s.settleAnnul(ctx, storeID, m, false); isATUnavailable(err) {
			err = nil // still annul_pending
		}
	case m.ATState == domain.ATPending:
		err = s.reportMovement(ctx, storeID, m)
	}
	if err != nil {
		return nil, err
	}
	return s.movementResult(documentID, true)
}

// EnterMovementCode completes a document with the code the user found on AT's site: AT has it, but its
// answer never arrived.
func (s *FiscalService) EnterMovementCode(storeID, documentID, operatorID, code string) (*domain.IssueResult, error) {
	if operatorID == "" {
		return nil, refusal.New(refusal.RequestIncomplete, "operator_id required")
	}
	if storeID == "" {
		storeID = s.storeID
	}
	code = strings.TrimSpace(code)
	if !domain.ValidATDocCode(code) {
		return nil, coded(ErrCodeATDocCodeInvalid, "AT code must be letters and digits")
	}
	defer s.lockMovement(documentID)()
	m, err := s.loadMovement(storeID, documentID)
	if err != nil {
		return nil, err
	}
	err = s.db.ConfirmMovement(documentID, code)
	if errors.Is(err, store.ErrMovementNotOpen) {
		return nil, coded(ErrCodeMovementNotOpen, m.InvoiceNo+" is not waiting for an AT code")
	}
	if err != nil {
		return nil, err
	}
	detail, _ := json.Marshal(map[string]string{"invoice_no": m.InvoiceNo, "at_doc_code_id": code})
	_ = s.db.InsertAuditLog(operatorID, "AT_CODE_ENTERED", "invoice", documentID, string(detail))
	return s.movementResult(documentID, false)
}

const movementRetryEvery = time.Minute

// RunMovementReports reports what is open at AT, at once and then every minute, until ctx ends.
func (s *FiscalService) RunMovementReports(ctx context.Context) {
	t := time.NewTicker(movementRetryEvery)
	defer t.Stop()
	for {
		s.ReportOpenMovements(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// ReportOpenMovements is one round of RunMovementReports. A PC that gave up its key leaves them to the
// new one.
func (s *FiscalService) ReportOpenMovements(ctx context.Context) {
	if _, err := s.ensureSigner(); err != nil {
		return
	}
	ids, err := s.db.OpenMovements(s.storeID)
	if err != nil {
		log.Printf("fiscal: open transport documents: %v", err)
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if _, err := s.RetryMovement(ctx, s.storeID, id); err != nil {
			log.Printf("fiscal: report transport document %s to AT: %v", id, err)
		}
	}
}

func (s *FiscalService) annulMovementLocal(ctx context.Context, docType, storeID, requestID, operatorID, documentID, reason string) (*store.IssueRecord, error) {
	var rec *store.IssueRecord
	var err error
	switch docType {
	case "GR":
		rec, err = s.db.AnnulGR(ctx, store.AnnulGRParams{
			StoreID: storeID, RequestID: requestID, DocumentID: documentID, OperatorID: operatorID, Reason: reason,
		})
	case "GT":
		rec, err = s.db.AnnulGT(ctx, store.AnnulGTParams{
			StoreID: storeID, RequestID: requestID, DocumentID: documentID, OperatorID: operatorID, Reason: reason,
		})
	default:
		return nil, coded(ErrCodeAnnulNotAllowed, "document cannot be annulled")
	}
	if errors.Is(err, store.ErrConflict) {
		return nil, coded(ErrCodeIdempotencyConflict, err.Error())
	}
	if errors.Is(err, store.ErrNotFound) {
		return nil, coded(ErrCodeNotFound, "document not found")
	}
	if errors.Is(err, store.ErrDeliveryNotAllowed) || errors.Is(err, store.ErrTransportNotAllowed) {
		return nil, coded(ErrCodeAnnulNotAllowed, docType+" cannot be annulled")
	}
	if err != nil {
		return nil, failedAs("annul_failed", err)
	}
	s.auditDocumentAnnul(rec, operatorID, reason)
	return rec, nil
}
