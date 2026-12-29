package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/compliance"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/fiscalsigning"
	"farvoo-fiscal-agent/internal/fiscal/print"
	"farvoo-fiscal-agent/internal/fiscal/ptnif"
	"farvoo-fiscal-agent/internal/fiscal/store"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

const (
	ErrCodeDocTypeNotEmailable = "doc_type_not_emailable"
	ErrCodeDocumentAnnulled    = "document_annulled"
	ErrCodeRateLimited         = "rate_limited"
	invoiceEmailTimeout        = 40 * time.Second
)

// emailableDocTypes defines V1 allowed document types (docs/fiscal-invoice-email.zh.md §1.3).
var emailableDocTypes = map[string]bool{
	"FS": true,
	"FT": true,
	"FR": true,
	"NC": true,
	"ND": true,
	"RG": true,
	"PF": true,
}

var allowedEmailLocales = map[string]bool{
	"pt-PT": true,
	"en":    true,
	"zh":    true,
}

// EmailInvoiceInput is the input for FiscalService.EmailInvoice.
type EmailInvoiceInput struct {
	StoreID        string
	DocumentID     string
	To             string
	Locale         string
	SaveToCustomer bool
	OperatorID     string
}

// EmailInvoiceResult is the API response for sending an invoice PDF via cloud email relay.
type EmailInvoiceResult struct {
	OK                bool   `json:"ok"`
	LogID             string `json:"log_id"`
	DocumentID        string `json:"document_id"`
	InvoiceNo         string `json:"invoice_no"`
	To                string `json:"to"`
	Locale            string `json:"locale"`
	CopyLabel         string `json:"copy_label"`
	Provider          string `json:"provider"`
	ProviderMessageID string `json:"provider_message_id,omitempty"`
}

func normalizeEmailLocale(raw string) string {
	l := strings.TrimSpace(raw)
	if allowedEmailLocales[l] {
		return l
	}
	return "pt-PT"
}

func buildVATSummary(lines []store.InvoiceEmailSnapshotLine) []fiscalsigning.InvoiceEmailVATSummary {
	type key struct{ rate, code string }
	type agg struct{ net, tax decimal.Decimal }
	m := map[key]*agg{}
	for _, l := range lines {
		k := key{rate: l.VATRate, code: l.TaxCode}
		a, ok := m[k]
		if !ok {
			a = &agg{}
			m[k] = a
		}
		if n, err := compliance.ParseDecimal(l.LineNet); err == nil {
			a.net = a.net.Add(n)
		}
		if t, err := compliance.ParseDecimal(l.LineTax); err == nil {
			a.tax = a.tax.Add(t)
		}
	}
	keys := make([]key, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].rate != keys[j].rate {
			return keys[i].rate < keys[j].rate
		}
		return keys[i].code < keys[j].code
	})
	out := make([]fiscalsigning.InvoiceEmailVATSummary, 0, len(keys))
	for _, k := range keys {
		a := m[k]
		out = append(out, fiscalsigning.InvoiceEmailVATSummary{
			VATRate:    print.VATPercent(k.rate),
			TaxCode:    k.code,
			TaxableNet: compliance.Money2(a.net),
			TaxAmount:  compliance.Money2(a.tax),
		})
	}
	return out
}

// EmailInvoice sends a frozen invoice snapshot to the store's Farvoo Cloud API
// (/api/print-agent/invoice-email), which renders an A4 PDF and delivers via Resend / Central Ops.
// Never mutates fiscal invoice columns or signing chain.
func (s *FiscalService) EmailInvoice(ctx context.Context, in EmailInvoiceInput) (*EmailInvoiceResult, error) {
	to, err := normalizeSingleEmail(in.To)
	if err != nil {
		return nil, err
	}
	locale := normalizeEmailLocale(in.Locale)
	if strings.TrimSpace(s.cloud.APIBase) == "" || strings.TrimSpace(s.cloud.JWT) == "" {
		return nil, coded(ErrCodeCloudNotPaired, "store cloud connection not configured")
	}

	snap, err := s.db.GetInvoiceEmailSnapshot(in.DocumentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, coded(ErrCodeNotFound, "fiscal document not found")
	}
	if err != nil {
		return nil, err
	}
	if in.StoreID != "" && snap.StoreID != in.StoreID {
		return nil, coded(ErrCodeNotFound, "fiscal document not found")
	}
	if !emailableDocTypes[snap.DocumentType] {
		return nil, coded(ErrCodeDocTypeNotEmailable, "document type cannot be emailed")
	}

	if snap.DocumentType != "PF" && snap.DocumentStatus == string(domain.WorkStatusAnnulled) {
		return nil, coded(ErrCodeDocumentAnnulled, "document is annulled")
	}

	tp, err := s.db.GetTaxpayerSettings(snap.StoreID)
	if err != nil {
		return nil, coded(ErrCodeTaxpayerMissing, "taxpayer settings required before emailing invoices")
	}

	hasSent, err := s.db.HasSentInvoiceEmail(snap.DocumentID)
	if err != nil {
		return nil, err
	}
	copyLabel := "ORIGINAL"
	if hasSent {
		copyLabel = "SECOND_COPY"
	}

	hash4, err := compliance.QRHashChars(snap.Hash)
	if err != nil {
		return nil, err
	}
	certification, err := print.CertificationText(snap.DocumentType, snap.Hash, snap.SoftwareCertificateNumber)
	if err != nil {
		return nil, err
	}

	lines := make([]fiscalsigning.InvoiceEmailLine, 0, len(snap.Lines))
	for _, l := range snap.Lines {
		lines = append(lines, fiscalsigning.InvoiceEmailLine{
			LineNumber:         l.LineNumber,
			ProductCode:        l.ProductCode,
			Description:        l.Description,
			Quantity:           l.Quantity,
			UnitOfMeasure:      l.UnitOfMeasure,
			UnitPriceNet:       l.UnitPriceNet,
			UnitPriceGross:     l.UnitPriceGross,
			LineNet:            l.LineNet,
			LineTax:            l.LineTax,
			LineBeforeDiscount: l.LineBeforeDiscount,
			DiscountAmount:     l.DiscountAmount,
			LineGross:          l.LineGross,
			VATRate:            print.VATPercent(l.VATRate),
			TaxCode:            l.TaxCode,
			TaxExemptionCode:   l.TaxExemptionCode,
			TaxExemptionReason: l.TaxExemptionReason,
		})
	}
	payments := make([]fiscalsigning.InvoiceEmailPayment, 0, len(snap.Payments))
	for _, p := range snap.Payments {
		payments = append(payments, fiscalsigning.InvoiceEmailPayment{
			Method: print.PaymentMethodName("pt", p.Method), // the PDF is in Portuguese
			Amount: p.Amount,
		})
	}

	reqPayload := fiscalsigning.InvoiceEmailRequest{
		RequestKey: uuid.NewString(),
		To:         to,
		ReplyTo:    strings.ToLower(strings.TrimSpace(tp.Email)),
		Locale:     locale,
		CopyLabel:  copyLabel,
		Store: fiscalsigning.InvoiceEmailStore{
			NIF:                       tp.TaxRegistrationNumber,
			LegalName:                 tp.LegalName,
			BusinessName:              tp.BusinessName,
			AddressDetail:             tp.AddressDetail,
			City:                      tp.City,
			PostalCode:                tp.PostalCode,
			Country:                   tp.Country,
			Phone:                     tp.Phone,
			Email:                     strings.ToLower(strings.TrimSpace(tp.Email)),
			SoftwareCertificateNumber: snap.SoftwareCertificateNumber,
		},
		Customer: fiscalsigning.InvoiceEmailCustomer{
			TaxID:         snap.CustomerTaxID,
			CompanyName:   snap.CustomerName,
			AddressDetail: snap.CustomerAddress,
			City:          snap.CustomerCity,
			PostalCode:    snap.CustomerPostalCode,
			Country:       snap.CustomerCountry,
		},
		Document: fiscalsigning.InvoiceEmailDocument{
			DocumentID:        snap.DocumentID,
			DocumentType:      snap.DocumentType,
			InvoiceNo:         snap.InvoiceNo,
			ATCUD:             snap.ATCUD,
			InvoiceDate:       snap.InvoiceDate,
			SystemEntryDate:   snap.SystemEntryDate,
			DocumentStatus:    snap.DocumentStatus,
			StatusReason:      snap.StatusReason,
			Hash4Chars:        hash4,
			HashControl:       snap.HashControl,
			QRContent:         snap.QRContent,
			Currency:          "EUR",
			NetTotal:          snap.NetTotal,
			TaxPayable:        snap.TaxPayable,
			GrossTotal:        snap.GrossTotal,
			OriginalInvoiceNo: snap.OriginalInvoiceNo,
			CreditReason:      snap.CreditReason,
			CertificationText: certification,
			NatureNotice:      print.NatureNotice(snap.DocumentType),
		},
		Lines:      lines,
		VATSummary: buildVATSummary(snap.Lines),
		Payments:   payments,
	}

	client := &fiscalsigning.Client{
		APIBase: s.cloud.APIBase,
		JWT:     s.cloud.JWT,
		Client:  &http.Client{Timeout: invoiceEmailTimeout},
	}
	opID := in.OperatorID
	if opID == "" {
		opID = "op-demo-cashier"
	}

	resp, err := client.SendInvoiceEmail(ctx, reqPayload)
	if err != nil {
		var ie *fiscalsigning.InvoiceEmailError
		code := ErrCodeEmailUnavailable
		msg := "email send failed"
		if errors.As(err, &ie) {
			code = ie.Code
			if ie.RetryAfterSec > 0 {
				msg = fmt.Sprintf("email failed: %s (retry in %ds)", code, ie.RetryAfterSec)
			} else {
				msg = "email send failed: " + code
			}
		}
		_, _ = s.db.InsertInvoiceEmailLog(store.InsertInvoiceEmailLogInput{
			InvoiceID:      snap.DocumentID,
			StoreID:        snap.StoreID,
			RecipientEmail: to,
			Locale:         locale,
			Status:         "failed",
			CopyLabel:      copyLabel,
			ErrorCode:      code,
			ErrorMessage:   msg,
			OperatorID:     opID,
		})
		_ = s.db.InsertAuditLog(opID, "EMAIL_INVOICE_FAILED", "invoices", snap.DocumentID,
			fmt.Sprintf(`{"to":%q,"invoice_no":%q,"locale":%q,"error":%q}`, to, snap.InvoiceNo, locale, code))
		return nil, coded(code, msg)
	}

	logRow, _ := s.db.InsertInvoiceEmailLog(store.InsertInvoiceEmailLogInput{
		InvoiceID:         snap.DocumentID,
		StoreID:           snap.StoreID,
		RecipientEmail:    to,
		Locale:            locale,
		Status:            "sent",
		CopyLabel:         copyLabel,
		Provider:          resp.Provider,
		ProviderMessageID: resp.ProviderMessageID,
		OperatorID:        opID,
	})
	_ = s.db.InsertAuditLog(opID, "EMAIL_INVOICE", "invoices", snap.DocumentID,
		fmt.Sprintf(`{"to":%q,"invoice_no":%q,"locale":%q,"copy_label":%q,"provider":%q,"provider_message_id":%q}`,
			to, snap.InvoiceNo, locale, copyLabel, resp.Provider, resp.ProviderMessageID))

	if in.SaveToCustomer && snap.CustomerTaxID != "" && snap.CustomerTaxID != ptnif.FinalConsumer {
		_ = s.db.UpdateCustomerEmail(snap.CustomerTaxID, to)
	}

	logID := ""
	if logRow != nil {
		logID = logRow.ID
	}
	return &EmailInvoiceResult{
		OK:                true,
		LogID:             logID,
		DocumentID:        snap.DocumentID,
		InvoiceNo:         snap.InvoiceNo,
		To:                to,
		Locale:            locale,
		CopyLabel:         copyLabel,
		Provider:          resp.Provider,
		ProviderMessageID: resp.ProviderMessageID,
	}, nil
}

// ListInvoiceEmailLogs returns email attempts for one invoice.
func (s *FiscalService) ListInvoiceEmailLogs(storeID, documentID string) ([]store.InvoiceEmailLogRow, error) {
	snap, err := s.db.GetInvoiceEmailSnapshot(documentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, coded(ErrCodeNotFound, "fiscal document not found")
	}
	if err != nil {
		return nil, err
	}
	if storeID != "" && snap.StoreID != storeID {
		return nil, coded(ErrCodeNotFound, "fiscal document not found")
	}
	return s.db.ListInvoiceEmailLogs(documentID, 50)
}
