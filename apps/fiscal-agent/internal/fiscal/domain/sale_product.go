package domain

import (
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"fmt"
	"strings"
)

// DefaultSaleDocumentType is the product default when document_type is omitted.
const DefaultSaleDocumentType = DocumentFS

// SaleDocumentTypes are issuable sale invoices in restaurant product (FT + FS + FR).
var SaleDocumentTypes = []DocumentType{DocumentFT, DocumentFS, DocumentFR}

// IsAnnullableIssuedType reports whether dt goes through store.AnnulIssued: invoices, notes, receipts.
func IsAnnullableIssuedType(dt DocumentType) bool {
	return IsSaleDocumentType(dt) || dt == DocumentNC || dt == DocumentND || dt == DocumentRG
}

// IsSaleDocumentType reports whether dt is an issuable product sale type (manual + Local API).
func IsSaleDocumentType(dt DocumentType) bool {
	for _, t := range SaleDocumentTypes {
		if dt == t {
			return true
		}
	}
	return false
}

// IsAdjustableOriginalDocumentType reports originals eligible for NC/ND in product (FT + FS + FR).
func IsAdjustableOriginalDocumentType(dt DocumentType) bool {
	return IsSaleDocumentType(dt)
}

// AdminInvoiceListDocumentTypes is the tab order on Admin invoice list (FT/FS/FR/NC/ND/RG/CM/PF/GR/GT).
var AdminInvoiceListDocumentTypes = []DocumentType{
	DocumentFT, DocumentFS, DocumentFR, DocumentNC, DocumentND, DocumentRG, DocumentCM, DocumentPF, DocumentGR, DocumentGT,
}

// CanReceive reports sales a receipt (RG) may settle: an FT may be on account; FS and FR are paid at once, so
// only what a debit note added later can be owed.
func CanReceive(dt DocumentType, debitedGross string) bool {
	return CanBeOnAccount(dt) || IsSaleDocumentType(dt) && strings.Trim(debitedGross, "0.") != ""
}

// ParseInvoiceListDocumentType validates document_type for GET /local/v1/fiscal-documents.
func ParseInvoiceListDocumentType(s string) (DocumentType, error) {
	dt := DocumentType(strings.ToUpper(strings.TrimSpace(s)))
	if dt == "" {
		return "", fmt.Errorf("document_type required")
	}
	for _, allowed := range AdminInvoiceListDocumentTypes {
		if dt == allowed {
			return dt, nil
		}
	}
	return "", fmt.Errorf("document_type must be FT, FS, FR, NC, ND, RG, CM, PF, GR, or GT")
}

// IsProformaDocumentType reports document_type PF.
func IsProformaDocumentType(dt DocumentType) bool {
	return dt == DocumentPF
}

// IsDeliveryNoteDocumentType reports document_type GR.
func IsDeliveryNoteDocumentType(dt DocumentType) bool {
	return dt == DocumentGR
}

// IsTransportNoteDocumentType reports document_type GT.
func IsTransportNoteDocumentType(dt DocumentType) bool {
	return dt == DocumentGT
}

// IsLinkableProformaWorkStatus reports PF statuses that may be referenced by a sale invoice.
func IsLinkableProformaWorkStatus(s string) bool {
	switch DocumentStatus(s) {
	case WorkStatusNormal, WorkStatusInvoiced:
		return true
	default:
		return false
	}
}

// CanInvoiceConsulta is the ONLY rule for issuing a sale here from a CM. A CM of the restaurant is
// invoiced by the restaurant's own ticket when it is paid; doing it here too would invoice it twice.
func CanInvoiceConsulta(sourceSystem, status string) bool {
	return sourceSystem != SourceFarvoo && DocumentStatus(status) != WorkStatusAnnulled
}

// LinkableDeliveryNoteStatuses is the ONLY set of GR statuses an FT may reference
// (normal or already partly invoiced; never annulled).
var LinkableDeliveryNoteStatuses = []DocumentStatus{WorkStatusNormal, WorkStatusInvoiced}

// IsLinkableDeliveryNoteStatus reports GR statuses that may be referenced by an FT.
func IsLinkableDeliveryNoteStatus(s string) bool {
	for _, st := range LinkableDeliveryNoteStatuses {
		if DocumentStatus(s) == st {
			return true
		}
	}
	return false
}

// ParseSaleDocumentType resolves product sale document type; empty → DefaultSaleDocumentType.
func ParseSaleDocumentType(s string) (DocumentType, error) {
	dt := DocumentType(strings.ToUpper(strings.TrimSpace(s)))
	if dt == "" {
		return DefaultSaleDocumentType, nil
	}
	if !IsSaleDocumentType(dt) {
		return "", refusal.New(refusal.RequestIncomplete, "document_type must be FT, FS, or FR")
	}
	return dt, nil
}

// ParseBillSyncDocumentType reads a restaurant ticket's type: FT or FS, always explicit
// (FR stays on the manual/API sale path).
func ParseBillSyncDocumentType(s string) (DocumentType, error) {
	switch dt := DocumentType(s); dt {
	case DocumentFT, DocumentFS:
		return dt, nil
	default:
		return "", fmt.Errorf("document_type %q must be FT or FS", s)
	}
}
