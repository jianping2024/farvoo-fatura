package domain

import (
	"slices"
	"strings"
)

// IssuedOriginalDocumentStatuses is the shared status set for reprint gate and bill-sync "already invoiced".
var IssuedOriginalDocumentStatuses = []DocumentStatus{
	DocumentSigned,
	DocumentCreditedPartial,
	DocumentCreditedFull,
	DocumentDebitedPartial,
	DocumentDebitedFull,
}

// CanCorrect is the ONLY gate for a credit or debit note on a document: a sale that is neither annulled nor
// fully credited (Despacho 8632/2014 3.3.7). A note of one kind does not stop one of the other.
func CanCorrect(docType, docStatus string) bool {
	return IsSaleDocumentType(DocumentType(docType)) && DocumentStatus(docStatus) != DocumentCreditedFull &&
		slices.Contains(IssuedOriginalDocumentStatuses, DocumentStatus(docStatus))
}

// IsReprintableDocumentStatus reports whether an ORIGINAL sale/NC/ND/RG may enqueue a REPRINT job.
// For PF and CM use IsReprintableDocument (doc-type aware).
func IsReprintableDocumentStatus(s string) bool {
	st := DocumentStatus(s)
	for _, allowed := range IssuedOriginalDocumentStatuses {
		if st == allowed {
			return true
		}
	}
	return false
}

// IsReprintableDocument is the ONLY reprint status gate (sale statuses or PF/CM/GR N/F or GT N).
func IsReprintableDocument(docType, docStatus string) bool {
	switch DocumentType(docType) {
	case DocumentPF, DocumentCM, DocumentGR:
		switch DocumentStatus(docStatus) {
		case WorkStatusNormal, WorkStatusInvoiced:
			return true
		default:
			return false
		}
	case DocumentGT:
		return DocumentStatus(docStatus) == WorkStatusNormal
	}
	return IsReprintableDocumentStatus(docStatus)
}

// IssuedOriginalDocumentStatusSQLIn returns SQL IN literals for IssuedOriginalDocumentStatuses (single source).
func IssuedOriginalDocumentStatusSQLIn() string {
	parts := make([]string, len(IssuedOriginalDocumentStatuses))
	for i, st := range IssuedOriginalDocumentStatuses {
		parts[i] = "'" + string(st) + "'"
	}
	return strings.Join(parts, ",")
}

// CanInvoiceAgain: a sale credited in full may be issued again, naming the one it corrects
// (Ofício-Circulado 25131/2026, 65-66).
func CanInvoiceAgain(docType DocumentType, status DocumentStatus) bool {
	return IsSaleDocumentType(docType) && status == DocumentCreditedFull
}
