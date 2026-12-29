package print

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"farvoo-fiscal-agent/internal/fiscal/compliance"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/locale"
)

// BuildInput feeds BuildPayload — the ONLY print snapshot builder at issue time.
type BuildInput struct {
	DocumentID                string
	DocumentType              string
	PrintPurpose              string
	InvoiceNo                 string
	IssuedAt                  string
	RecoveredFrom             string // the original of a recovered document (domain.RecoveredMark)
	TableDisplayName          string
	SourceSystem              string // sale documents only
	LegalName                 string
	BusinessName              string
	TaxRegistrationNumber     string
	Address                   string
	SoftwareCertificateNumber string
	CustomerTaxID             string
	CustomerName              string
	CustomerCountry           string
	CustomerAddress           string // "" when not known
	Lines                     []LineAmounts
	Buckets                   []compliance.TaxBucket
	NetTotal                  string
	TaxPayable                string
	GrossTotal                string
	Payments                  []domain.PaymentInput
	ATCUD                     string
	QRContent                 string
	Hash                      string
	HashControl               int
	OriginalInvoiceNo         string
	CreditReason              string
	ReplacedInvoiceNo         string // annulled document this one replaces
	CorrectedInvoiceNo        string // invoice credited in full that this one corrects
	SupplyDate                string // YYYY-MM-DD of the goods or services when not IssuedAt's day
	SourceDocumentNos         []string // PF and GR the sale was made from
	InvoiceLocale             string // en | pt from locale.InvoiceLocaleFromUI; empty → pt
	ShipFromAddress           string // GR/GT
	ShipToAddress             string
	MovementStartAt           string
	ATDocCodeID               string
	RecipientIsVATPayer       bool
	MovementPurpose           string // GT only
}

// LineAmounts is frozen line money for the print payload.
type LineAmounts struct {
	ProductDescription string
	DisplayName        string
	Quantity           string
	UnitPriceGross     string // list price
	LineBeforeDiscount string
	DiscountAmount     string
	LineGross          string // paid
	LineNet            string
	LineTax            string
	VATRate            string
	TaxExemptionCode   string // 0% lines
	TaxExemptionReason string
}

// certificationLine is the ONLY wording of the certified-program mention: a receipt is "Emitido",
// every other document "Processado" (Portaria 363/2010 art. 6.º; Despacho 8632/2014).
func certificationLine(docType, certificateNumber string) string {
	verb := "Processado"
	if docType == string(domain.DocumentRG) {
		verb = "Emitido"
	}
	return fmt.Sprintf("%s por programa certificado n.º %s/AT", verb, certificateNumber)
}

// BuildPayload is the ONLY constructor for frozen fiscal print payloads.
func BuildPayload(in BuildInput) (*Payload, string, error) {
	qChars, err := compliance.QRHashChars(in.Hash)
	if err != nil {
		return nil, "", err
	}
	var lines []LineBlock
	for _, ln := range in.Lines {
		block := LineBlock{
			Description:    ln.ProductDescription,
			DisplayName:    ln.DisplayName,
			Quantity:       ln.Quantity,
			UnitPriceGross: ln.UnitPriceGross,
			VATRate:        ln.VATRate,
			LineGross:      ln.LineGross,
			LineNet:        ln.LineNet,
			LineTax:        ln.LineTax,
		}
		if in.DocumentType != string(domain.DocumentRG) { // a receipt line has no VAT rate to explain
			block.TaxExemptionCode, block.TaxExemptionReason = ln.TaxExemptionCode, ln.TaxExemptionReason
		}
		if discount, err := compliance.ParseDecimal(ln.DiscountAmount); err != nil {
			return nil, "", err
		} else if discount.IsPositive() {
			block.LineBeforeDiscount, block.DiscountAmount = ln.LineBeforeDiscount, ln.DiscountAmount
		}
		lines = append(lines, block)
	}
	var taxRows []TaxSummaryRow
	for _, b := range in.Buckets {
		base, _ := compliance.ParseDecimal(b.TaxBase)
		tax, _ := compliance.ParseDecimal(b.TaxAmount)
		gross := base.Add(tax)
		taxRows = append(taxRows, TaxSummaryRow{
			VATRate:   b.Rate,
			TaxBase:   compliance.Money2(base),
			TaxAmount: compliance.Money2(tax),
			Gross:     compliance.Money2(gross),
		})
	}
	var pays []PaymentBlock
	for _, p := range in.Payments {
		pays = append(pays, PaymentBlock{
			Method: p.Method, Amount: p.Amount,
			Tendered: p.Tendered, ChangeDue: p.ChangeDue,
		})
	}
	if len(pays) == 0 && domain.IsSaleDocumentType(domain.DocumentType(in.DocumentType)) {
		pays = []PaymentBlock{{Method: "CASH", Amount: in.GrossTotal}}
	}
	p := &Payload{
		Version:          PayloadVersion,
		DocumentID:       in.DocumentID,
		DocumentType:     in.DocumentType,
		PrintPurpose:     in.PrintPurpose,
		InvoiceNo:        in.InvoiceNo,
		IssuedAt:         in.IssuedAt,
		Locale:           locale.NormalizeInvoiceLocale(in.InvoiceLocale),
		TableDisplayName: strings.TrimSpace(in.TableDisplayName),
		SourceSystem:     in.SourceSystem,
		Merchant: MerchantBlock{
			LegalName:                 in.LegalName,
			BusinessName:              in.BusinessName,
			TaxRegistrationNumber:     in.TaxRegistrationNumber,
			Address:                   in.Address,
			SoftwareCertificateNumber: in.SoftwareCertificateNumber,
		},
		Customer: CustomerBlock{
			TaxID:       in.CustomerTaxID,
			CompanyName: in.CustomerName,
			Country:     in.CustomerCountry,
			Address:     in.CustomerAddress,
		},
		Lines:      lines,
		TaxSummary: taxRows,
		Totals: TotalsBlock{
			NetTotal:   in.NetTotal,
			TaxPayable: in.TaxPayable,
			GrossTotal: in.GrossTotal,
		},
		Payments: pays,
		Compliance: ComplianceBlock{
			ATCUD:             in.ATCUD,
			QR:                QRBlock{Content: in.QRContent},
			HashControlChars:  qChars,
			CertificationLine: certificationLine(in.DocumentType, in.SoftwareCertificateNumber),
			OriginalInvoiceNo: strings.TrimSpace(in.OriginalInvoiceNo),
			CreditReason:      strings.TrimSpace(in.CreditReason),
			ReplacedInvoiceNo: strings.TrimSpace(in.ReplacedInvoiceNo),
			CorrectedInvoiceNo: strings.TrimSpace(in.CorrectedInvoiceNo),
			SupplyDate:        strings.TrimSpace(in.SupplyDate),
			SourceDocumentNos: in.SourceDocumentNos,
			RecoveredFrom:     in.RecoveredFrom,
		},
		Transport: TransportBlock{
			ShipFromAddress:     strings.TrimSpace(in.ShipFromAddress),
			ShipToAddress:       strings.TrimSpace(in.ShipToAddress),
			MovementStartAt:     strings.TrimSpace(in.MovementStartAt),
			ATDocCodeID:         strings.TrimSpace(in.ATDocCodeID),
			RecipientIsVATPayer: in.RecipientIsVATPayer,
			MovementPurpose:     strings.TrimSpace(in.MovementPurpose),
		},
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(raw)
	p.PayloadHash = hex.EncodeToString(sum[:])
	return p, p.PayloadHash, nil
}
