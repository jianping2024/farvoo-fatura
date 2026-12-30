package store

import (
	"database/sql"
	"fmt"
	"strings"

	"farvoo-fiscal-agent/internal/fiscal/compliance"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	fiscalprint "farvoo-fiscal-agent/internal/fiscal/print"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/vatexemption"
	"farvoo-fiscal-agent/internal/fiscal/vatpercent"

	"github.com/google/uuid"
)

// preparedLine is one line as frozen in invoice_lines and in the print payload.
type preparedLine struct {
	LineNumber         int
	ProductCode        string
	ProductEAN         string // frozen from the catalog (new sale) or the original line (NC, ND)
	ProductDescription string
	DisplayName        string
	Quantity           string
	UnitOfMeasure      string
	UnitPriceGross     string // list price
	LineBeforeDiscount string
	DiscountAmount     string
	UnitPriceNet       string // paid
	LineGross          string // paid
	LineNet            string
	LineTax            string
	VATRate            string
	TaxCode            string
	TaxExemptionCode   string
	TaxExemptionReason string
	ProductType        string
}

// setMoney is the ONLY copy of priced amounts onto a stored line.
func (l *preparedLine) setMoney(m compliance.LineMoney) {
	l.LineBeforeDiscount = compliance.Money2(m.BeforeDiscount)
	l.DiscountAmount = compliance.Money2(m.Discount)
	l.UnitPriceNet = m.UnitNet
	l.LineGross = compliance.Money2(m.Gross)
	l.LineNet = compliance.Money2(m.Net)
	l.LineTax = compliance.Money2(m.Tax)
}

// buildLines prices sale lines for FT/FS/FR, PF, GR and GT.
func buildLines(in []domain.SaleLine) ([]preparedLine, compliance.DocumentMoney, error) {
	if len(in) == 0 {
		return nil, compliance.DocumentMoney{}, fmt.Errorf("store: no lines")
	}
	money, total, err := domain.SaleMoney(in)
	if err != nil {
		return nil, compliance.DocumentMoney{}, fmt.Errorf("store: %w", err)
	}
	lines := make([]preparedLine, 0, len(in))
	for i, sl := range in {
		code := sl.ProductCode
		if code == "" {
			code = fmt.Sprintf("LINE%d", i+1)
		}
		exemptionCode, exemptionReason, err := lineTax(sl)
		if err != nil {
			return nil, compliance.DocumentMoney{}, refusal.AtLine(i+1, err)
		}
		productType, err := domain.ParseProductType(sl.ProductType)
		if err != nil {
			return nil, compliance.DocumentMoney{}, refusal.AtLine(i+1, err)
		}
		ln := preparedLine{
			LineNumber: i + 1, ProductCode: code, ProductDescription: sl.EffectiveSaftName(), DisplayName: sl.DisplayName,
			Quantity: sl.Quantity, UnitOfMeasure: orDefault(sl.UnitOfMeasure, "UN"), UnitPriceGross: sl.UnitPriceGross,
			VATRate: sl.VATRate, TaxCode: compliance.TaxCodeForRate(sl.VATRate), ProductType: productType,
			TaxExemptionCode: exemptionCode, TaxExemptionReason: exemptionReason,
		}
		ln.setMoney(money[i])
		lines = append(lines, ln)
	}
	return lines, total, nil
}

// lineTax is the ONLY tax gate of a new sale line: a mainland rate, and at 0% an official exemption
// code, whose wording is frozen with the line. Above 0% no exemption is kept.
func lineTax(sl domain.SaleLine) (code, reason string, err error) {
	percent, err := vatpercent.FromDecimal(sl.VATRate)
	if err != nil {
		return "", "", refusal.New(refusal.VATRateInvalid, "store: %v", err)
	}
	if percent, err = vatpercent.Normalize(percent); err != nil {
		return "", "", err
	}
	return exemptionFor(percent, sl.TaxExemptionCode)
}

// exemptionFor is the ONLY rule for products and lines: 0% needs a code of the official table.
func exemptionFor(vatPercent, code string) (string, string, error) {
	if vatPercent != "0.00" {
		return "", "", nil
	}
	reason, ok := vatexemption.Mention(code)
	if !ok {
		return "", "", refusal.New(refusal.VATExemptionRequired, "store: 0%% IVA needs an exemption code, got %q", code)
	}
	return strings.TrimSpace(code), reason, nil
}

// assertReverseChargeBuyer refuses an invoice whose IVA the buyer owes when the buyer has no NIF.
func assertReverseChargeBuyer(buyer domain.CustomerInput, lines []preparedLine) error {
	if domain.HasBuyerNIF(buyer) {
		return nil
	}
	for _, l := range lines {
		if vatexemption.BuyerOwesTax(l.TaxExemptionCode) {
			return refusal.AtLine(l.LineNumber, refusal.New(refusal.ExemptionNeedsBuyerNIF, "store: %s (%s) needs the buyer's NIF", l.TaxExemptionCode, l.TaxExemptionReason))
		}
	}
	return nil
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func toPrintLines(lines []preparedLine) []fiscalprint.LineAmounts {
	out := make([]fiscalprint.LineAmounts, 0, len(lines))
	for _, ln := range lines {
		out = append(out, fiscalprint.LineAmounts{
			ProductDescription: ln.ProductDescription, DisplayName: ln.DisplayName,
			Quantity: ln.Quantity, UnitPriceGross: ln.UnitPriceGross,
			LineBeforeDiscount: ln.LineBeforeDiscount, DiscountAmount: ln.DiscountAmount,
			LineGross: ln.LineGross, LineNet: ln.LineNet, LineTax: ln.LineTax, VATRate: ln.VATRate,
			TaxExemptionCode: ln.TaxExemptionCode, TaxExemptionReason: ln.TaxExemptionReason,
		})
	}
	return out
}

// insertSaleLines stores the lines of a new sale document (FT/FS/FR, PF, GR, GT), each under the
// code of its name and type and with the product's current EAN.
func insertSaleLines(tx *sql.Tx, invoiceID, taxRegion string, lines []preparedLine) error {
	for _, ln := range lines {
		var err error
		if ln.ProductEAN, err = productEAN(tx, ln.ProductCode, ln.ProductDescription); err != nil {
			return fmt.Errorf("store: line %d EAN: %w", ln.LineNumber, err)
		}
		if ln.ProductCode, err = productCodeFor(tx, ln.ProductCode, ln.ProductDescription, ln.ProductType); err != nil {
			return fmt.Errorf("store: line %d product code: %w", ln.LineNumber, err)
		}
		if _, err := insertInvoiceLine(tx, invoiceID, taxRegion, ln); err != nil {
			return err
		}
	}
	return nil
}

// insertInvoiceLine is the ONLY INSERT writer for invoice_lines.
func insertInvoiceLine(tx *sql.Tx, invoiceID, taxRegion string, ln preparedLine) (string, error) {
	id := uuid.NewString()
	_, err := tx.Exec(`INSERT INTO invoice_lines (
		id, invoice_id, line_number, product_code, product_ean, product_description, display_name,
		quantity, unit_of_measure, unit_price_gross, line_before_discount, discount_amount,
		unit_price_net, line_gross, line_net, line_tax,
		vat_rate, tax_type, tax_country_region, tax_code, tax_exemption_code, tax_exemption_reason, product_type
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'IVA', ?, ?, ?, ?, ?)`,
		id, invoiceID, ln.LineNumber, ln.ProductCode, nullStr(ln.ProductEAN), ln.ProductDescription, nullStr(ln.DisplayName),
		ln.Quantity, ln.UnitOfMeasure, ln.UnitPriceGross, ln.LineBeforeDiscount, ln.DiscountAmount,
		ln.UnitPriceNet, ln.LineGross, ln.LineNet, ln.LineTax,
		ln.VATRate, taxRegion, ln.TaxCode, nullStr(ln.TaxExemptionCode), nullStr(ln.TaxExemptionReason), ln.ProductType)
	if err != nil {
		return "", fmt.Errorf("store: insert line %d: %w", ln.LineNumber, err)
	}
	return id, nil
}
