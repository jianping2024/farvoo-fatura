package store

import (
	"database/sql"
	"fmt"

	"farvoo-fiscal-agent/internal/fiscal/compliance"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	fiscalprint "farvoo-fiscal-agent/internal/fiscal/print"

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
		ln := preparedLine{
			LineNumber: i + 1, ProductCode: code, ProductDescription: sl.EffectiveSaftName(), DisplayName: sl.DisplayName,
			Quantity: sl.Quantity, UnitOfMeasure: orDefault(sl.UnitOfMeasure, "UN"), UnitPriceGross: sl.UnitPriceGross,
			VATRate: sl.VATRate, TaxCode: compliance.TaxCodeForRate(sl.VATRate), ProductType: orDefault(sl.ProductType, "P"),
		}
		ln.setMoney(money[i])
		lines = append(lines, ln)
	}
	return lines, total, nil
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
		})
	}
	return out
}

// insertSaleLines stores the lines of a new sale document (FT/FS/FR, PF, GR, GT) with each product's
// current EAN.
func insertSaleLines(tx *sql.Tx, invoiceID, taxRegion string, lines []preparedLine) error {
	for _, ln := range lines {
		var err error
		if ln.ProductEAN, err = productEAN(tx, ln.ProductCode); err != nil {
			return fmt.Errorf("store: line %d EAN: %w", ln.LineNumber, err)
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
