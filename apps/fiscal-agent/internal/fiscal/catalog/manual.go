package catalog

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"farvoo-fiscal-agent/internal/fiscal/compliance"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/store"
	"farvoo-fiscal-agent/internal/fiscal/vatpercent"

	"github.com/shopspring/decimal"
)

// ManualLineInput is one manual FT line: catalog code and/or temp fields.
type ManualLineInput struct {
	ProductCode    string `json:"product_code"`
	DisplayName    string `json:"display_name"`
	SaftName       string `json:"saft_name"`
	UnitPriceGross string `json:"unit_price_gross"`
	VATRatePercent string `json:"vat_rate_percent"`
	// Line taken over from an issued PF / CM / GR: the code it has there. Price and name are the line's own.
	SourceProductCode string `json:"source_product_code"`
	// Temp line: goods (P, the default) or service (S); a catalog line takes the product's type.
	ProductType string `json:"product_type"`
	// Temp line at 0%; a catalog line takes the product's code.
	TaxExemptionCode string `json:"tax_exemption_code"`
	Quantity         string `json:"quantity"`
	// Only for lines taken over from an issued PF / GR; empty = quantity × price, no discount.
	LineBeforeDiscount string `json:"line_before_discount"`
	DiscountAmount     string `json:"discount_amount"`
}

// ManualIssueInput is the ONLY API input for manual FT/FS/FR/PF/CM/GR/GT (before snapshot build).
type ManualIssueInput struct {
	RequestID           string
	DocumentType        string
	CustomerNIF         string
	CustomerName        string
	CustomerAddress     string // GR/GT: required; FT/FR: as far as the customer gives it
	CustomerCity        string
	CustomerPostalCode  string
	PaymentMethod       string
	Tendered            string // CASH only; empty → no tendered/change
	CashPart            string // MIXED only; the rest is Multibanco, empty → amounts not known
	TableDisplayName    string
	ExpectedTotal       string // total shown to the customer; empty → not checked
	Lines               []ManualLineInput
	ProformaID          string         // optional; sale → PF link
	ConsultaIDs         []string       // optional; sale → CM links
	DeliveryNoteIDs     []string       // optional; FT → GR links
	ConfirmReinvoice    bool           // a linked GR may already be invoiced
	ConfirmInvoiceAgain bool           // the credited invoice may already be issued again
	ConfirmQuantityLines []int         // 1-based lines whose unusual quantity was checked
	ConfirmZeroTotal    bool           // an invoice of €0 is meant
	SupplyDate          string         // optional; sale → day of the supply YYYY-MM-DD
	CorrectsInvoiceID   string         // optional; sale → the credited invoice it corrects
	ValidUntil          string         // optional; PF only YYYY-MM-DD
	ShipFrom            domain.Address // GR/GT load point; zero → store address
	ShipTo              domain.Address // GR/GT unload point; zero → customer address
	MovementStartAt     string
	RecipientIsVATPayer *bool  // GR/GT customer; nil → default true. FT/FR: true = personal NIF used for business
	MovementPurpose     string // GT: transfer | customer
	Recovery            *domain.Recovery // set: entered again from the original
}

// CurrentPrice is a catalogue line's price as it would be invoiced now.
type CurrentPrice struct {
	ProductCode    string `json:"product_code"`
	UnitPriceGross string `json:"unit_price_gross"`
	VATRatePercent string `json:"vat_rate_percent"`
}

// PriceChangedError: the document would not cost what the customer was shown.
type PriceChangedError struct {
	Shown, Total string
	Prices       []CurrentPrice
}

func (e *PriceChangedError) Error() string {
	return fmt.Sprintf("catalog: total is %s, not the %s shown", e.Total, e.Shown)
}

// unusualQuantity is our own number: a barcode scanned into the quantity has 8 digits or more.
var unusualQuantity = decimal.NewFromInt(1000)

// confirmUnusual asks once about what is legal but usually a typing mistake.
func confirmUnusual(in ManualIssueInput, lines []domain.SaleLine, total decimal.Decimal) error {
	for i, ln := range lines {
		qty, err := compliance.ParseDecimal(ln.Quantity)
		if err != nil {
			return refusal.AtLine(i+1, err)
		}
		if qty.GreaterThanOrEqual(unusualQuantity) && !slices.Contains(in.ConfirmQuantityLines, i+1) {
			return refusal.AtLine(i+1, refusal.New(refusal.QuantityUnusual, "catalog: quantity %s needs confirming", ln.Quantity))
		}
	}
	if total.IsZero() && !in.ConfirmZeroTotal && domain.IsSaleDocumentType(domain.DocumentType(strings.ToUpper(strings.TrimSpace(in.DocumentType)))) {
		return refusal.New(refusal.TotalZero, "catalog: an invoice of 0 needs confirming")
	}
	return nil
}

// BuildManualSaleSnapshot is the ONLY builder for manual FT → IssueDocument.
func BuildManualSaleSnapshot(db *store.DB, in ManualIssueInput) (domain.SaleSnapshot, error) {
	if db == nil {
		return domain.SaleSnapshot{}, fmt.Errorf("catalog: db required")
	}
	req := strings.TrimSpace(in.RequestID)
	if req == "" {
		return domain.SaleSnapshot{}, refusal.New(refusal.RequestIncomplete, "catalog: request_id required")
	}
	if len(in.Lines) == 0 {
		return domain.SaleSnapshot{}, refusal.New(refusal.LinesRequired, "catalog: lines required")
	}
	outLines := make([]domain.SaleLine, 0, len(in.Lines))
	var prices []CurrentPrice
	for i, ln := range in.Lines {
		code := strings.TrimSpace(ln.ProductCode)
		qty := strings.TrimSpace(ln.Quantity)
		if qty == "" {
			qty = "1"
		}
		var display, saft, price, vatPercent, exemption, productType string
		if code != "" {
			row, err := db.GetFiscalProductByCode(code)
			if errors.Is(err, store.ErrNotFound) {
				return domain.SaleSnapshot{}, refusal.AtLine(i+1, refusal.New(refusal.ProductUnavailable, "catalog: product %q not found", code))
			}
			if err != nil {
				return domain.SaleSnapshot{}, refusal.AtLine(i+1, err)
			}
			display = row.DisplayName
			saft = row.SaftName
			price = row.UnitPriceGross
			if own := strings.TrimSpace(ln.UnitPriceGross); in.Recovery != nil && own != "" {
				price = own // what the original charged, not today's price
			}
			vatPercent = row.VATRate
			exemption = row.TaxExemptionCode
			productType = row.ProductType
			prices = append(prices, CurrentPrice{ProductCode: row.ProductCode, UnitPriceGross: price, VATRatePercent: vatPercent})
			if display == "" {
				display = code
			}
		} else {
			display = strings.TrimSpace(ln.DisplayName)
			saft = strings.TrimSpace(ln.SaftName)
			price = strings.TrimSpace(ln.UnitPriceGross)
			vatPercent = strings.TrimSpace(ln.VATRatePercent)
			exemption = ln.TaxExemptionCode
			var err error
			if productType, err = domain.ParseProductType(ln.ProductType); err != nil {
				return domain.SaleSnapshot{}, refusal.AtLine(i+1, err)
			}
			if display == "" || saft == "" || price == "" || vatPercent == "" {
				return domain.SaleSnapshot{}, refusal.AtLine(i+1, refusal.New(refusal.TempLineIncomplete, "catalog: temp line needs display_name, saft_name, unit_price_gross, vat_rate_percent"))
			}
			if code = strings.TrimSpace(ln.SourceProductCode); code == "" {
				code = "TEMP" // store.productCodeFor gives each typed name its own number
			}
		}
		norm, err := vatpercent.Normalize(vatPercent)
		if err != nil {
			return domain.SaleSnapshot{}, refusal.AtLine(i+1, err)
		}
		dec, err := vatpercent.ToDecimal(norm)
		if err != nil {
			return domain.SaleSnapshot{}, refusal.AtLine(i+1, err)
		}
		outLines = append(outLines, domain.SaleLine{
			ProductCode:    code,
			DisplayName:    display,
			SaftName:       saft,
			Quantity:       qty,
			UnitPriceGross: price,
			VATRate:        dec,

			TaxExemptionCode: exemption,

			ProductType:   productType,
			UnitOfMeasure: "UN",

			LineBeforeDiscount: strings.TrimSpace(ln.LineBeforeDiscount),
			DiscountAmount:     strings.TrimSpace(ln.DiscountAmount),
		})
	}
	_, sum, err := domain.SaleMoney(outLines)
	if err != nil {
		return domain.SaleSnapshot{}, fmt.Errorf("catalog: %w", err)
	}
	if err := confirmUnusual(in, outLines, sum.Gross); err != nil {
		return domain.SaleSnapshot{}, err
	}
	total := compliance.Money2(sum.Gross)
	if shown := strings.TrimSpace(in.ExpectedTotal); shown != "" {
		want, err := compliance.ParseDecimal(shown)
		if err != nil {
			return domain.SaleSnapshot{}, fmt.Errorf("catalog: expected_total: %w", err)
		}
		if !want.Equal(sum.Gross) {
			return domain.SaleSnapshot{}, &PriceChangedError{Shown: shown, Total: total, Prices: prices}
		}
	}
	pay := domain.NormalizePaymentMethod(in.PaymentMethod)
	if !domain.IsKnownPaymentMethod(pay) {
		return domain.SaleSnapshot{}, refusal.New(refusal.PaymentMethodInvalid, "catalog: unknown payment_method %q", pay)
	}
	payments, err := domain.TypedPayments(pay, total, in.CashPart)
	if err != nil {
		return domain.SaleSnapshot{}, err
	}
	sale := domain.SaleSnapshot{
		SourceSystem:  "manual",
		SourceSaleID:  req,
		ScopeType:     "manual",
		ScopeID:       req,
		FiscalPurpose: "sale",
		Lines:         outLines,
		Payments:      payments,
	}
	if err := domain.ApplyCashTenderToSale(&sale, in.Tendered); err != nil {
		return domain.SaleSnapshot{}, fmt.Errorf("catalog: %w", err)
	}
	if t := strings.TrimSpace(in.TableDisplayName); t != "" {
		sale.DisplayMeta = map[string]string{"table_display_name": t}
	}
	if err := domain.ApplyBuyer(&sale, domain.Buyer{NIF: in.CustomerNIF, Name: in.CustomerName,
		Address: domain.Address{Detail: in.CustomerAddress, City: in.CustomerCity, PostalCode: in.CustomerPostalCode},
		Business: in.RecipientIsVATPayer != nil && *in.RecipientIsVATPayer && (in.DocumentType == "FT" || in.DocumentType == "FR")}); err != nil {
		return domain.SaleSnapshot{}, err
	}
	return sale, nil
}
