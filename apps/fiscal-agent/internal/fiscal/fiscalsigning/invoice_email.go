package fiscalsigning

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// InvoiceEmailStore is the seller info inside InvoiceEmailRequest.
type InvoiceEmailStore struct {
	NIF                       string `json:"nif"`
	LegalName                 string `json:"legal_name"`
	BusinessName              string `json:"business_name,omitempty"`
	AddressDetail             string `json:"address_detail"`
	City                      string `json:"city"`
	PostalCode                string `json:"postal_code"`
	Country                   string `json:"country"`
	Phone                     string `json:"phone,omitempty"`
	Email                     string `json:"email,omitempty"`
	SoftwareCertificateNumber string `json:"software_certificate_number"`
}

// InvoiceEmailCustomer is the frozen buyer snapshot inside InvoiceEmailRequest.
type InvoiceEmailCustomer struct {
	TaxID         string `json:"tax_id"`
	CompanyName   string `json:"company_name"`
	AddressDetail string `json:"address_detail"`
	City          string `json:"city"`
	PostalCode    string `json:"postal_code"`
	Country       string `json:"country"`
}

// InvoiceEmailDocument is the frozen header snapshot inside InvoiceEmailRequest.
type InvoiceEmailDocument struct {
	DocumentID        string `json:"document_id"`
	DocumentType      string `json:"document_type"`
	InvoiceNo         string `json:"invoice_no"`
	ATCUD             string `json:"atcud"`
	InvoiceDate       string `json:"invoice_date"`
	SystemEntryDate   string `json:"system_entry_date"`
	DocumentStatus    string `json:"document_status"`
	StatusReason      string `json:"status_reason,omitempty"`
	Hash4Chars        string `json:"hash_4chars"`
	HashControl       int    `json:"hash_control"`
	QRContent         string `json:"qr_content"`
	Currency          string `json:"currency"`
	NetTotal          string `json:"net_total"`
	TaxPayable        string `json:"tax_payable"`
	GrossTotal        string `json:"gross_total"`
	OriginalInvoiceNo string `json:"original_invoice_no,omitempty"`
	CreditReason      string `json:"credit_reason,omitempty"`
	CertificationText string `json:"certification_text"`      // printed as it is, like on paper
	NatureNotice      string `json:"nature_notice,omitempty"` // same; empty on invoices, NC and ND
}

// InvoiceEmailLine is one frozen line item inside InvoiceEmailRequest.
type InvoiceEmailLine struct {
	LineNumber         int    `json:"line_number"`
	ProductCode        string `json:"product_code"`
	Description        string `json:"description"`
	Quantity           string `json:"quantity"`
	UnitOfMeasure      string `json:"unit_of_measure"`
	UnitPriceNet       string `json:"unit_price_net"`
	UnitPriceGross     string `json:"unit_price_gross"`
	LineNet            string `json:"line_net"`
	LineTax            string `json:"line_tax"`
	LineBeforeDiscount string `json:"line_before_discount"`
	DiscountAmount     string `json:"discount_amount"`
	LineGross          string `json:"line_gross"`
	VATRate            string `json:"vat_rate"`
	TaxCode            string `json:"tax_code"`
	TaxExemptionCode   string `json:"tax_exemption_code,omitempty"`
	TaxExemptionReason string `json:"tax_exemption_reason,omitempty"`
}

// InvoiceEmailVATSummary groups line net and tax totals by IVA rate/code.
type InvoiceEmailVATSummary struct {
	VATRate    string `json:"vat_rate"`
	TaxCode    string `json:"tax_code"`
	TaxableNet string `json:"taxable_net"`
	TaxAmount  string `json:"tax_amount"`
}

// InvoiceEmailPayment is one payment row inside InvoiceEmailRequest; Method is the name to print.
type InvoiceEmailPayment struct {
	Method string `json:"method"`
	Amount string `json:"amount"`
}

// InvoiceEmailRequest is the payload sent to /api/print-agent/invoice-email.
type InvoiceEmailRequest struct {
	RequestKey string                   `json:"request_key"`
	To         string                   `json:"to"`
	ReplyTo    string                   `json:"reply_to,omitempty"`
	Locale     string                   `json:"locale"`
	CopyLabel  string                   `json:"copy_label"`
	Store      InvoiceEmailStore        `json:"store"`
	Customer   InvoiceEmailCustomer     `json:"customer"`
	Document   InvoiceEmailDocument     `json:"document"`
	Lines      []InvoiceEmailLine       `json:"lines"`
	VATSummary []InvoiceEmailVATSummary `json:"vat_summary"`
	Payments   []InvoiceEmailPayment    `json:"payments"`
}

// InvoiceEmailResponse is returned by /api/print-agent/invoice-email on success.
type InvoiceEmailResponse struct {
	OK                bool   `json:"ok"`
	Provider          string `json:"provider"`
	ProviderMessageID string `json:"provider_message_id"`
	FileName          string `json:"file_name"`
}

// InvoiceEmailError carries the structured cloud error code and HTTP status.
type InvoiceEmailError struct {
	Status        int
	Code          string
	RetryAfterSec int
}

func (e *InvoiceEmailError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("invoice_email: %d %s", e.Status, e.Code)
	}
	return fmt.Sprintf("invoice_email: %d", e.Status)
}

// SendInvoiceEmail POSTs a frozen invoice JSON snapshot to /api/print-agent/invoice-email.
// Cloud renders the A4 PDF and delivers via Resend (cloud stores) or Central Ops (on-prem stores).
func (c *Client) SendInvoiceEmail(ctx context.Context, payload InvoiceEmailRequest) (*InvoiceEmailResponse, error) {
	if c == nil || strings.TrimSpace(c.APIBase) == "" || strings.TrimSpace(c.JWT) == "" {
		return nil, fmt.Errorf("fiscalsigning: client not configured")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	url := strings.TrimRight(c.APIBase, "/") + "/api/print-agent/invoice-email"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.JWT)
	res, err := c.http().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var errBody struct {
			Error         string `json:"error"`
			RetryAfterSec int    `json:"retry_after_sec"`
		}
		_ = json.Unmarshal(raw, &errBody)
		code := strings.TrimSpace(errBody.Error)
		if code == "" {
			code = "email_unavailable"
		}
		return nil, &InvoiceEmailError{
			Status:        res.StatusCode,
			Code:          code,
			RetryAfterSec: errBody.RetryAfterSec,
		}
	}
	var out InvoiceEmailResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
