package print

import (
	"strings"

	"farvoo-fiscal-agent/internal/fiscal/compliance"
)

// The texts below are what paper prints; the emailed PDF is sent them and prints them as they are.

// CertificationText is the certified-program mention of a document with its hash characters.
func CertificationText(docType, hash, certificateNumber string) (string, error) {
	chars, err := compliance.QRHashChars(hash)
	if err != nil {
		return "", err
	}
	return formatCertificationFace(chars, certificationLine(docType, certificateNumber)), nil
}

// NatureNotice is the mandatory line of a document that is not an invoice (Despacho 8632/2014 1.2), else "".
func NatureNotice(docType string) string {
	if isInvoiceDocument(docType) {
		return ""
	}
	return notAnInvoice
}

// PaymentMethodName is a payment method in the language of the document.
func PaymentMethodName(invoiceLocale, method string) string {
	return formatPaymentMethod(receiptLabels(invoiceLocale), method)
}

// VATPercent is a stored rate (0.13) as the percentage to print, without the sign: "13".
func VATPercent(rate string) string {
	return strings.TrimSuffix(formatVATPercent(rate), "%")
}
