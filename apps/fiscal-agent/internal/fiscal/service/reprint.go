package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"farvoo-fiscal-agent/internal/fiscal/compliance"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/ptnif"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// ReprintDocument enqueues a REPRINT job — ONLY reprint orchestration entry (no re-sign).
func (s *FiscalService) ReprintDocument(_ context.Context, documentID, operatorID, stationID string) (*store.ReprintResult, error) {
	if documentID == "" {
		return nil, refusal.New(refusal.RequestIncomplete, "document id required")
	}
	if operatorID == "" {
		operatorID = "op-demo-cashier"
	}
	res, err := s.db.CreateReprintPrintJob(documentID, operatorID, stationID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, coded(ErrCodeNotFound, "invoice not found")
	}
	if errors.Is(err, store.ErrReprintNotAllowed) {
		return nil, coded(ErrCodeReprintNotAllowed, "document cannot be reprinted")
	}
	if errors.Is(err, store.ErrReprintOriginalMissing) {
		return nil, coded(ErrCodeReprintNotAllowed, "original print job not found")
	}
	if err != nil {
		return nil, err
	}
	return res, nil
}

// ListInvoices returns paginated invoices for Admin with optional date/search filters.
func (s *FiscalService) ListInvoices(q store.InvoiceListQuery) (*store.InvoiceListResult, error) {
	if q.StoreID == "" {
		q.StoreID = s.storeID
	}
	return s.db.ListInvoices(q)
}

// ListLinkableDeliveryNotes returns the GRs of buyer customerNIF that an FT may reference.
// Empty NIF → none; an invalid NIF is a validation error.
func (s *FiscalService) ListLinkableDeliveryNotes(customerNIF string) ([]store.InvoiceListItem, error) {
	nif := ""
	if strings.TrimSpace(customerNIF) != "" {
		var err error
		if nif, err = ptnif.NormalizeBuyer(customerNIF); err != nil {
			return nil, err
		}
	}
	return s.db.ListLinkableDeliveryNotes(s.storeID, nif)
}

// GetInvoiceDetail returns one invoice with credit/debit remaining (FT/FS/FR),
// receivable (FT), or NC/ND/RG original ref.
func (s *FiscalService) GetInvoiceDetail(documentID string) (*store.InvoiceDetail, error) {
	d, err := s.db.GetInvoiceDetail(documentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, coded(ErrCodeNotFound, "invoice not found")
	}
	if err != nil {
		return nil, err
	}
	if d.DocumentType == domain.DocumentGR || d.DocumentType == domain.DocumentGT {
		m, err := s.db.GetMovementAT(documentID)
		if err != nil {
			return d, err
		}
		d.ATStatus, d.ATMessage = m.Status, m.Message
	}
	if d.Customer, err = s.db.LoadInvoiceCustomer(documentID); err != nil {
		return d, err
	}
	if d.Customer != nil && d.DocumentStatus != domain.WorkStatusAnnulled {
		d.BuyerDetailsMissing = domain.BuyerDetailsMissing(d.DocumentType, *d.Customer, d.BuyerIsBusiness)
	}
	// PF / CM / GR and a sale credited in full can seed a sale invoice (domain link rules); ItemLines are its prefill.
	switch d.DocumentType {
	case domain.DocumentPF:
		d.CanIssueSaleFrom = domain.IsLinkableProformaWorkStatus(string(d.DocumentStatus))
	case domain.DocumentCM:
		d.CanIssueSaleFrom = domain.CanInvoiceConsulta(d.SourceSystem, string(d.DocumentStatus))
	case domain.DocumentGR:
		d.CanIssueSaleFrom = d.ATStatus == "" && domain.IsLinkableDeliveryNoteStatus(string(d.DocumentStatus))
	default:
		d.CanIssueSaleFrom = domain.CanInvoiceAgain(d.DocumentType, d.DocumentStatus)
	}
	if d.CanIssueSaleFrom || d.DocumentType == domain.DocumentPF || d.DocumentType == domain.DocumentCM || d.DocumentType == domain.DocumentGR {
		if d.ItemLines, err = s.db.LoadInvoiceItemLines(documentID); err != nil {
			return d, err
		}
	}
	switch {
	case domain.IsSaleDocumentType(d.DocumentType) && d.DocumentStatus == domain.WorkStatusAnnulled:
		// Nothing left to credit, debit or receive.
	case store.IsCreditableOriginalDocumentType(d.DocumentType):
		rem, err := s.db.CreditRemainingForInvoice(documentID)
		if err != nil {
			return d, err
		}
		if rem != nil {
			d.CreditedGrossTotal = rem.CreditedGrossTotal
			d.RemainingGrossTotal = rem.RemainingGrossTotal
			d.Lines = rem.Lines
		}
		drem, err := s.db.DebitLinesForInvoice(documentID)
		if err != nil {
			return d, err
		}
		if drem != nil {
			d.DebitedGrossTotal = drem.DebitedGrossTotal
			d.DebitLines = drem.Lines
		}
		if domain.CanReceive(d.DocumentType, d.DebitedGrossTotal) {
			rrem, err := s.db.ReceiptRemainingForInvoice(documentID)
			if err != nil {
				return d, err
			}
			if rrem != nil {
				d.ReceivedGrossTotal = rrem.ReceivedGrossTotal
				d.SettledAtIssueTotal = rrem.SettledAtIssueTotal
				d.RemainingReceivableTotal = rrem.RemainingReceivableTotal
				d.ReceivableDocuments = rrem.Documents
			}
		}
	case d.DocumentType == domain.DocumentNC, d.DocumentType == domain.DocumentND:
		orig, err := s.db.CorrectiveOriginalForDocument(documentID)
		if err != nil {
			return d, err
		}
		if orig != nil {
			d.OriginalInvoiceID = orig.OriginalInvoiceID
			d.OriginalInvoiceNo = orig.OriginalInvoiceNo
			d.CreditReason = orig.CreditReason
		}
	case d.DocumentType == domain.DocumentRG:
		orig, err := s.db.ReceiptOriginalForDocument(documentID)
		if err != nil {
			return d, err
		}
		if orig != nil {
			d.OriginalInvoiceID = orig.OriginalInvoiceID
			d.OriginalInvoiceNo = orig.OriginalInvoiceNo
			d.PaidDocuments = orig.Paid
		}
	case d.DocumentType == domain.DocumentPF, d.DocumentType == domain.DocumentCM:
		extra, err := s.db.LoadWorkingDocExtra(d.DocumentType, documentID)
		if err != nil {
			return d, err
		}
		d.ValidUntil = extra.ValidUntil
		d.PreviousConsultaNo = extra.PreviousConsultaNo
		d.StatusReason = extra.StatusReason
		d.StatusChangedAt = extra.StatusChangedAt
		d.LinkedSaleInvoiceNos = extra.LinkedSaleNumbers
		d.CanIssueSaleFrom = d.CanIssueSaleFrom && !extra.Share.Full()
		if extra.Share.Invoiced.IsPositive() {
			d.InvoicedGrossTotal = compliance.Money2(extra.Share.Invoiced)
			d.RemainingToInvoice = compliance.Money2(extra.Share.Remaining())
		}
		lines, err := s.db.LoadInvoiceLinesAsCreditRemaining(documentID)
		if err != nil {
			return d, err
		}
		d.Lines = lines
	case d.DocumentType == domain.DocumentGR:
		extra, err := s.db.LoadDeliveryExtra(documentID)
		if err != nil {
			return d, err
		}
		if extra != nil {
			d.ShipFrom, d.ShipTo = &extra.ShipFrom, &extra.ShipTo
			d.MovementStartAt = extra.MovementStartAt
			d.ATDocCodeID = extra.ATDocCodeID
			vat := extra.RecipientIsVATPayer
			d.RecipientIsVATPayer = &vat
			d.StatusReason = extra.StatusReason
			d.StatusChangedAt = extra.StatusChangedAt
			d.LinkedSaleInvoiceNos = extra.LinkedSaleNumbers
			if extra.Share.Invoiced.IsPositive() {
				d.InvoicedGrossTotal = compliance.Money2(extra.Share.Invoiced)
				d.RemainingToInvoice = compliance.Money2(extra.Share.Remaining())
			}
		}
		lines, err := s.db.LoadInvoiceLinesAsCreditRemaining(documentID)
		if err != nil {
			return d, err
		}
		d.Lines = lines
	case d.DocumentType == domain.DocumentGT:
		extra, err := s.db.LoadTransportExtra(documentID)
		if err != nil {
			return d, err
		}
		if extra != nil {
			d.MovementPurpose = extra.MovementPurpose
			d.ShipFrom, d.ShipTo = &extra.ShipFrom, &extra.ShipTo
			d.MovementStartAt = extra.MovementStartAt
			d.ATDocCodeID = extra.ATDocCodeID
			vat := extra.RecipientIsVATPayer
			d.RecipientIsVATPayer = &vat
			d.StatusReason = extra.StatusReason
			d.StatusChangedAt = extra.StatusChangedAt
		}
		lines, err := s.db.LoadInvoiceLinesAsCreditRemaining(documentID)
		if err != nil {
			return d, err
		}
		d.Lines = lines
	}
	if domain.IsAnnullableIssuedType(d.DocumentType) {
		if err := s.db.LoadSaleCorrectionState(d); err != nil {
			return d, err
		}
	}
	if domain.IsSaleDocumentType(d.DocumentType) {
		sources, err := s.db.SourceDocumentsForSale(documentID)
		if err != nil {
			return d, err
		}
		for _, src := range sources {
			if domain.IsSaleDocumentType(src.Type) {
				d.CorrectsInvoiceNo = src.InvoiceNo
				continue
			}
			d.SourceInvoiceNos = append(d.SourceInvoiceNos, src.InvoiceNo)
			if src.Type == domain.DocumentGR {
				d.SourceDeliveryNotes = append(d.SourceDeliveryNotes, store.LinkedDeliveryNote{
					DocumentID: src.ID, InvoiceNo: src.InvoiceNo, InvoiceDate: src.Date, CustomerTaxID: src.BuyerTaxID})
			}
		}
		if d.LinkedSaleInvoiceNos, err = s.db.CorrectingSales(documentID); err != nil {
			return d, err
		}
	}
	return d, nil
}

// InvoiceRevenueSummary is the ONLY service proxy for Admin hub net revenue stats.
func (s *FiscalService) InvoiceRevenueSummary(q store.InvoiceRevenueSummaryQuery) (*store.InvoiceRevenueSummary, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("fiscal: service not configured")
	}
	if q.StoreID == "" {
		q.StoreID = s.storeID
	}
	return s.db.InvoiceRevenueSummary(q)
}
