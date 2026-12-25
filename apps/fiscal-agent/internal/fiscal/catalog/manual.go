package catalog

import (
	"fmt"
	"strings"

	"farvoo-fiscal-agent/internal/fiscal/billsync"
	"farvoo-fiscal-agent/internal/fiscal/compliance"
	"farvoo-fiscal-agent/internal/fiscal/domain"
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
	Quantity       string `json:"quantity"`
}

// ManualIssueInput is the ONLY API input for manual FT/FS/FR/PF/GR/GT (before snapshot build).
type ManualIssueInput struct {
	RequestID            string
	DocumentType         string
	CustomerNIF          string
	CustomerName         string
	CustomerAddress      string // GR/GT: required address detail
	CustomerCity         string
	CustomerPostalCode   string
	PaymentMethod        string
	Tendered             string // CASH only; empty → no tendered/change
	TableDisplayName     string
	Lines                []ManualLineInput
	ProformaID           string // optional; sale → PF link
	DeliveryNoteIDs      []string // optional; FT → GR links
	ValidUntil           string // optional; PF only YYYY-MM-DD
	ShipFrom             domain.Address // GR/GT load point; zero → store address
	ShipTo               domain.Address // GR/GT unload point; zero → customer address
	MovementStartAt      string
	RecipientIsVATPayer  *bool  // GR/GT customer; nil → default true
	MovementPurpose      string // GT: transfer | customer
}

// BuildManualSaleSnapshot is the ONLY builder for manual FT → IssueDocument.
func BuildManualSaleSnapshot(db *store.DB, in ManualIssueInput) (domain.SaleSnapshot, error) {
	if db == nil {
		return domain.SaleSnapshot{}, fmt.Errorf("catalog: db required")
	}
	req := strings.TrimSpace(in.RequestID)
	if req == "" {
		return domain.SaleSnapshot{}, fmt.Errorf("catalog: request_id required")
	}
	if len(in.Lines) == 0 {
		return domain.SaleSnapshot{}, fmt.Errorf("catalog: lines required")
	}
	outLines := make([]domain.SaleLine, 0, len(in.Lines))
	var gross decimal.Decimal
	for i, ln := range in.Lines {
		code := strings.TrimSpace(ln.ProductCode)
		qty := strings.TrimSpace(ln.Quantity)
		if qty == "" {
			qty = "1"
		}
		var display, saft, price, vatPercent string
		if code != "" {
			row, err := db.GetFiscalProductByCode(code)
			if err != nil {
				return domain.SaleSnapshot{}, fmt.Errorf("catalog: lines[%d]: %w", i, err)
			}
			display = row.DisplayName
			saft = row.SaftName
			price = row.UnitPriceGross
			vatPercent = row.VATRate
			if display == "" {
				display = code
			}
		} else {
			display = strings.TrimSpace(ln.DisplayName)
			saft = strings.TrimSpace(ln.SaftName)
			price = strings.TrimSpace(ln.UnitPriceGross)
			vatPercent = strings.TrimSpace(ln.VATRatePercent)
			if display == "" || saft == "" || price == "" || vatPercent == "" {
				return domain.SaleSnapshot{}, fmt.Errorf("catalog: lines[%d]: temp line needs display_name, saft_name, unit_price_gross, vat_rate_percent", i)
			}
			code = fmt.Sprintf("TEMP-%d", i+1)
		}
		norm, err := vatpercent.Normalize(vatPercent)
		if err != nil {
			return domain.SaleSnapshot{}, fmt.Errorf("catalog: lines[%d]: %w", i, err)
		}
		dec, err := billsync.PercentVATToDecimal(norm)
		if err != nil {
			return domain.SaleSnapshot{}, fmt.Errorf("catalog: lines[%d]: %w", i, err)
		}
		outLines = append(outLines, domain.SaleLine{
			ProductCode:    code,
			DisplayName:    display,
			SaftName:       saft,
			Quantity:       qty,
			UnitPriceGross: price,
			VATRate:        dec,
			ProductType:    "P",
			UnitOfMeasure:  "UN",
		})
		lg, _, _, _, err := compliance.LineFromGross(qty, price, dec)
		if err != nil {
			return domain.SaleSnapshot{}, fmt.Errorf("catalog: lines[%d]: %w", i, err)
		}
		gDec, err := compliance.ParseDecimal(lg)
		if err != nil {
			return domain.SaleSnapshot{}, fmt.Errorf("catalog: lines[%d]: %w", i, err)
		}
		gross = gross.Add(gDec)
	}
	total := compliance.Money2(gross)
	pay := domain.NormalizePaymentMethod(in.PaymentMethod)
	if !domain.IsKnownPaymentMethod(pay) {
		return domain.SaleSnapshot{}, fmt.Errorf("catalog: unknown payment_method %q", pay)
	}
	sale := domain.SaleSnapshot{
		SourceSystem:  "manual",
		SourceSaleID:  req,
		ScopeType:     "manual",
		ScopeID:       req,
		FiscalPurpose: "sale",
		Lines:         outLines,
		Payments: []domain.PaymentInput{
			{Method: pay, Amount: total},
		},
	}
	if err := domain.ApplyCashTenderToSale(&sale, in.Tendered); err != nil {
		return domain.SaleSnapshot{}, fmt.Errorf("catalog: %w", err)
	}
	if t := strings.TrimSpace(in.TableDisplayName); t != "" {
		sale.DisplayMeta = map[string]string{"table_display_name": t}
	}
	if err := billsync.ApplyCustomerOverride(&sale, in.CustomerNIF, in.CustomerName); err != nil {
		return domain.SaleSnapshot{}, err
	}
	return sale, nil
}
