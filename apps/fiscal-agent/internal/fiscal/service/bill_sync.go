package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"farvoo-fiscal-agent/internal/fiscal/billsync"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// AutoIssueContext is Agent-local issuer identity for restaurant tickets (no Admin session).
type AutoIssueContext struct {
	OperatorID          string
	StationID           string
	FiscalTerminalID    string
	FiscalTerminalLabel string
}

// ResolveAutoIssueContext is the ONLY resolver for restaurant ticket operator/station/terminal.
// Station = local_default_station_id; operator = first active login operator (role order).
func (s *FiscalService) ResolveAutoIssueContext() (AutoIssueContext, error) {
	if s == nil || s.db == nil {
		return AutoIssueContext{}, fmt.Errorf("fiscal: service not configured")
	}
	station, err := s.db.GetLocalDefaultStation(s.storeID)
	if err != nil {
		return AutoIssueContext{}, err
	}
	station = strings.TrimSpace(station)
	if station == "" {
		return AutoIssueContext{}, coded("station_required", "set a default print station first")
	}
	ops, err := s.db.ListOperatorsForLogin(s.storeID)
	if err != nil {
		return AutoIssueContext{}, err
	}
	if len(ops) == 0 {
		return AutoIssueContext{}, coded("operator_required", "no active operator to issue restaurant tickets")
	}
	return AutoIssueContext{
		OperatorID:          ops[0].ID,
		StationID:           station,
		FiscalTerminalID:    domain.LoopbackFiscalTerminalID,
		FiscalTerminalLabel: "127.0.0.1",
	}, nil
}

// ProcessBillSyncJob is the ONLY service entry for a cloud job (billsync.Puller.ProcessJob): reprint an
// existing document, turn one checkout ticket into one signed invoice, or sign and print the bill a
// table asked for (CM).
// A ticket that was already issued returns its original document before anything else is checked, so
// a resend with another NIF or after a credit note never signs twice. A refused ticket leaves no
// document behind; every retry starts from the payload it brings.
func (s *FiscalService) ProcessBillSyncJob(ctx context.Context, job billsync.CloudJob) (*domain.IssueResult, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("fiscal: service not configured")
	}
	in, err := billsync.ParseJob(job.Payload)
	if err != nil {
		return nil, err
	}
	if in.ReprintDocumentID != "" {
		return s.reprintForBillSync(ctx, in.ReprintDocumentID)
	}

	if in.Ticket.IsConsulta() {
		return s.consultaForBillSync(ctx, in.Ticket)
	}

	prior, err := s.db.GetTicketSale(s.storeID, domain.SourceFarvoo, in.Ticket.TicketID)
	if err == nil {
		return issueResult(prior), nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return nil, mapBillSyncErr(err)
	}
	sale, err := in.Ticket.Sale()
	if err != nil {
		return nil, err
	}
	if err := s.applyTicketExemptions(&sale); err != nil {
		return nil, err
	}
	aic, err := s.ResolveAutoIssueContext()
	if err != nil {
		return nil, mapBillSyncErr(err)
	}
	res, err := s.IssueDocument(ctx, domain.IssueRequest{
		StoreID: s.storeID, RequestID: "ticket:" + in.Ticket.TicketID, OperatorID: aic.OperatorID, StationID: aic.StationID,
		FiscalTerminalID: aic.FiscalTerminalID, FiscalTerminalLabel: aic.FiscalTerminalLabel,
		Snapshot: sale.Snapshot, TableSessionIDs: in.Ticket.TableSessionIDs,
	}, sale.DocumentType)
	if err != nil {
		return nil, mapBillSyncErr(err)
	}
	s.saveTicketProducts(in.Ticket.TicketID, res.InvoiceNo, sale.Products)
	return res, nil
}

// consultaForBillSync signs and prints the bill a table asked for. ticket_id is one request to print:
// sent again it prints nothing more. A new request for a bill that did not change prints the same
// document again (store.IssueCM).
func (s *FiscalService) consultaForBillSync(ctx context.Context, t billsync.Ticket) (*domain.IssueResult, error) {
	requestID := "consulta:" + t.TicketID
	prior, err := s.db.GetByRequestID(s.storeID, requestID)
	if err == nil {
		prior.IdempotentHit = true
		return issueResult(prior), nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return nil, mapBillSyncErr(err)
	}
	bill, err := t.Sale()
	if err != nil {
		return nil, err
	}
	if err := s.applyTicketExemptions(&bill); err != nil {
		return nil, err
	}
	aic, err := s.ResolveAutoIssueContext()
	if err != nil {
		return nil, mapBillSyncErr(err)
	}
	res, err := s.IssueConsultaMesa(ctx, domain.ConsultaRequest{
		StoreID: s.storeID, RequestID: requestID, OperatorID: aic.OperatorID, StationID: aic.StationID,
		FiscalTerminalID: aic.FiscalTerminalID, FiscalTerminalLabel: aic.FiscalTerminalLabel,
		Snapshot: bill.Snapshot,
	})
	if err != nil {
		return nil, mapBillSyncErr(err)
	}
	s.saveTicketProducts(t.TicketID, res.InvoiceNo, bill.Products)
	return res, nil
}

// saveTicketProducts adds the dishes to the catalogue. The document is signed by now: a failure here
// must not report the ticket as refused.
func (s *FiscalService) saveTicketProducts(ticketID, invoiceNo string, products []store.ProductUpsertInput) {
	for _, p := range products {
		if _, err := s.db.UpsertFiscalProductByCode(p); err != nil {
			log.Printf("fiscal: ticket %s issued as %s, product %s not saved: %v", ticketID, invoiceNo, p.ProductCode, err)
		}
	}
}

// applyTicketExemptions gives every 0% dish the exemption reason the owner chose on the Products page:
// the restaurant sends the rate but no reason. Dishes without one are saved, so the owner finds them
// there, and the ticket is refused naming all of them; a retry after that goes through.
func (s *FiscalService) applyTicketExemptions(sale *billsync.TicketSale) error {
	reasons := map[string]string{}
	var missing []string
	for _, p := range sale.Products {
		if p.VATRate != "0.00" {
			continue
		}
		code, err := s.db.UpsertFiscalProductByCode(p)
		if err != nil {
			return mapBillSyncErr(err)
		}
		row, err := s.db.GetFiscalProductByCode(code)
		if err != nil {
			return mapBillSyncErr(err)
		}
		if reasons[p.ProductCode] = row.TaxExemptionCode; row.TaxExemptionCode == "" {
			missing = append(missing, fmt.Sprintf("%s (%s)", p.DisplayName, code))
		}
	}
	if len(missing) > 0 {
		return billsync.NewIngestError(billsync.CodeInvalidVATRate,
			"0% IVA needs an exemption reason, set it in the invoicing program under Products: "+strings.Join(missing, "; "))
	}
	for i := range sale.Snapshot.Lines {
		ln := &sale.Snapshot.Lines[i]
		ln.TaxExemptionCode = reasons[ln.ProductCode]
	}
	return nil
}

// reprintForBillSync prints the ticket's valid document: the cloud may still hold the number of one
// that was corrected here since.
func (s *FiscalService) reprintForBillSync(ctx context.Context, documentID string) (*domain.IssueResult, error) {
	documentID, err := s.db.CurrentDocumentID(documentID)
	if err != nil {
		return nil, mapBillSyncErr(err)
	}
	aic, err := s.ResolveAutoIssueContext()
	if err != nil {
		return nil, mapBillSyncErr(err)
	}
	if _, err := s.ReprintDocument(ctx, documentID, aic.OperatorID, aic.StationID); err != nil {
		return nil, mapBillSyncErr(err)
	}
	rec, err := s.db.GetIssueRecordByID(documentID)
	if err != nil {
		return nil, mapBillSyncErr(err)
	}
	return issueResult(rec), nil
}

func mapBillSyncErr(err error) error {
	if err == nil {
		return nil
	}
	if ie := billsync.AsIngestError(err); ie != nil || errors.Is(err, billsync.ErrWait) {
		return err
	}
	var ce *CodedError
	if errors.As(err, &ce) {
		return billsync.NewIngestError(billSyncCode(ce.Code), ce.Msg)
	}
	if re := refusal.As(err); re != nil {
		if re.Code == refusal.ClockUnverified { // staff can fix this one: the restaurant names it
			return billsync.NewIngestError(re.Code, re.Error())
		}
		if re.Code == refusal.StorageFull || re.Code == refusal.IntegrityStop { // it goes on by itself once that is solved
			return fmt.Errorf("%w: %w", billsync.ErrWait, err)
		}
		return billsync.NewIngestError(billsync.CodeValidationFailed, re.Error())
	}
	var te *domain.SAFTTextError
	if errors.As(err, &te) {
		return billsync.NewIngestError(ErrCodeSAFTTextInvalid, te.Error())
	}
	if errors.Is(err, store.ErrNotFound) {
		return billsync.NewIngestError(billsync.CodeNotFound, err.Error())
	}
	return billsync.NewIngestError(billsync.CodePersistFailed, err.Error())
}

// billSyncCode keeps the ack codes the cloud already knows; the Admin codes are finer.
func billSyncCode(code string) string {
	if code == ErrCodeNotFound {
		return billsync.CodeNotFound
	}
	return code
}
