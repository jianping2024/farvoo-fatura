package billsync

import (
	"fmt"
	"strings"

	"farvoo-fiscal-agent/internal/fiscal/compliance"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/ptnif"

	"github.com/shopspring/decimal"
)

const (
	defaultCustomerTaxID = ptnif.FinalConsumer
	defaultCustomerName  = ptnif.FinalConsumerName
)

// DraftToSaleSnapshot maps a whole_table sync Snapshot → SaleSnapshot.
// ONLY whole_table path in the Draft*ToSaleSnapshot family (see DraftPartToSaleSnapshot).
func DraftToSaleSnapshot(snap Snapshot) (domain.SaleSnapshot, error) {
	if strings.TrimSpace(snap.ScopeType) != "whole_table" {
		return domain.SaleSnapshot{}, ingestErr(CodeValidationFailed, fmt.Sprintf("DraftToSaleSnapshot requires whole_table (got %q)", snap.ScopeType))
	}
	saleID := strings.TrimSpace(snap.SourceSaleID)
	if saleID == "" {
		return domain.SaleSnapshot{}, ingestErr(CodeValidationFailed, "source_sale_id required")
	}
	lines, err := CollectLines(snap)
	if err != nil {
		return domain.SaleSnapshot{}, err
	}
	outLines, gross, err := mapDraftLines(lines)
	if err != nil {
		return domain.SaleSnapshot{}, err
	}
	total := strings.TrimSpace(snap.GrossTotal)
	if total == "" {
		total = compliance.Money2(gross)
	}
	return buildSaleSnapshot(saleID, "whole_table", saleID, outLines, total, tableMeta(snap)), nil
}

// DraftPartToSaleSnapshot seeds allocation from splits[] then delegates to DraftPersonFromAllocation
// (ONLY person SaleSnapshot builder). Adapter for legacy split payloads / unit tests.
func DraftPartToSaleSnapshot(snap Snapshot, scopeID string) (domain.SaleSnapshot, error) {
	if strings.TrimSpace(snap.ScopeType) != "split" && len(snap.Splits) == 0 {
		return domain.SaleSnapshot{}, ingestErr(CodeValidationFailed, fmt.Sprintf("DraftPartToSaleSnapshot requires split (got %q)", snap.ScopeType))
	}
	if err := FreezeSourceLines(&snap); err != nil {
		return domain.SaleSnapshot{}, err
	}
	alloc, err := AllocationFromSplits(snap)
	if err != nil {
		return domain.SaleSnapshot{}, err
	}
	return DraftPersonFromAllocation(snap, alloc, scopeID)
}

// ApplyCustomerOverride sets buyer on sale. Empty nif stays the final-consumer tax id.
// A supplied name is kept (so an FT issued from a non-VAT GR still matches that recipient);
// an empty name becomes Consumidor Final. ONLY customer override for draft→issue / manual FT.
func ApplyCustomerOverride(sale *domain.SaleSnapshot, nif, name string) error {
	if sale == nil {
		return ingestErr(CodeValidationFailed, "sale required")
	}
	nif = strings.TrimSpace(nif)
	name = strings.TrimSpace(name)
	if nif == "" {
		if name == "" {
			name = defaultCustomerName
		}
		sale.Customer = domain.CustomerInput{
			TaxID:       defaultCustomerTaxID,
			CompanyName: name,
			Country:     "PT",
		}
		return nil
	}
	norm, err := ptnif.NormalizeBuyer(nif)
	if err != nil {
		return ingestErr(CodeValidationFailed, err.Error())
	}
	if name == "" {
		name = norm
	}
	sale.Customer = domain.CustomerInput{
		TaxID:       norm,
		CompanyName: name,
		Country:     "PT",
	}
	return nil
}

// ApplyPaymentOverride sets payment method on sale (keeps Amount; empty → CASH).
// When lines are provided, expands to multi-row Payments (MIXED requires lines; fail-closed).
// ONLY payment override for draft→issue path.
func ApplyPaymentOverride(sale *domain.SaleSnapshot, method string, lines []PaymentLine) error {
	if sale == nil {
		return ingestErr(CodeValidationFailed, "sale required")
	}
	pay := domain.NormalizePaymentMethod(method)
	if !domain.IsKnownPaymentMethod(pay) {
		return ingestErr(CodeValidationFailed, fmt.Sprintf("unknown payment_method %q", method))
	}
	amount := "0.00"
	if len(sale.Payments) > 0 && strings.TrimSpace(sale.Payments[0].Amount) != "" {
		amount = strings.TrimSpace(sale.Payments[0].Amount)
	}

	if pay == domain.PaymentMixed {
		if len(lines) < 2 {
			return ingestErr(CodeValidationFailed, "MIXED requires payment_lines")
		}
		expanded := make([]domain.PaymentInput, 0, len(lines))
		var hasCash, hasMB bool
		for _, ln := range lines {
			m := domain.NormalizePaymentMethod(ln.Method)
			if m != domain.PaymentCash && m != domain.PaymentMultibanco {
				return ingestErr(CodeValidationFailed, "invalid payment_lines method")
			}
			amt := strings.TrimSpace(ln.Amount)
			if amt == "" {
				return ingestErr(CodeValidationFailed, "invalid payment_lines amount")
			}
			if m == domain.PaymentCash {
				hasCash = true
			}
			if m == domain.PaymentMultibanco {
				hasMB = true
			}
			expanded = append(expanded, domain.PaymentInput{Method: m, Amount: amt})
		}
		if !hasCash || !hasMB {
			return ingestErr(CodeValidationFailed, "MIXED requires CASH and MULTIBANCO lines")
		}
		sale.Payments = expanded
		return nil
	}

	if len(lines) > 0 {
		expanded := make([]domain.PaymentInput, 0, len(lines))
		for _, ln := range lines {
			m := domain.NormalizePaymentMethod(ln.Method)
			if m != domain.PaymentCash && m != domain.PaymentMultibanco {
				return ingestErr(CodeValidationFailed, "invalid payment_lines method")
			}
			amt := strings.TrimSpace(ln.Amount)
			if amt == "" {
				amt = amount
			}
			expanded = append(expanded, domain.PaymentInput{Method: m, Amount: amt})
		}
		sale.Payments = expanded
		return nil
	}

	sale.Payments = []domain.PaymentInput{{Method: pay, Amount: amount}}
	return nil
}

func tableMeta(snap Snapshot) map[string]string {
	meta := map[string]string{}
	if t := strings.TrimSpace(snap.TableDisplayName); t != "" {
		meta["table_display_name"] = t
	}
	return meta
}

func buildSaleSnapshot(saleID, scopeType, scopeID string, lines []domain.SaleLine, total string, meta map[string]string) domain.SaleSnapshot {
	if meta == nil {
		meta = map[string]string{}
	}
	return domain.SaleSnapshot{
		SourceSystem:  "farvoo",
		SourceSaleID:  saleID,
		ScopeType:     scopeType,
		ScopeID:       scopeID,
		FiscalPurpose: "sale",
		Lines:         lines,
		Customer: domain.CustomerInput{
			TaxID:       defaultCustomerTaxID,
			CompanyName: defaultCustomerName,
			Country:     "PT",
		},
		Payments: []domain.PaymentInput{
			{Method: "CASH", Amount: total},
		},
		DisplayMeta: meta,
	}
}

func mapDraftLines(lines []Line) ([]domain.SaleLine, decimal.Decimal, error) {
	if len(lines) == 0 {
		return nil, decimal.Zero, ingestErr(CodeValidationFailed, "no lines")
	}
	outLines := make([]domain.SaleLine, 0, len(lines))
	var gross decimal.Decimal
	for i, ln := range lines {
		code := strings.TrimSpace(ln.ItemCode)
		if code == "" {
			return nil, decimal.Zero, ingestErr(CodeEmptyItemCode, fmt.Sprintf("lines[%d]: item_code required", i))
		}
		norm, err := NormalizeVATPercent(ln.VATRate)
		if err != nil {
			return nil, decimal.Zero, err
		}
		dec, err := PercentVATToDecimal(norm)
		if err != nil {
			return nil, decimal.Zero, err
		}
		qty := strings.TrimSpace(ln.Qty)
		if qty == "" {
			qty = "1"
		}
		name := strings.TrimSpace(ln.Name)
		if name == "" {
			name = code
		}
		price := strings.TrimSpace(ln.UnitPriceGross)
		if price == "" {
			return nil, decimal.Zero, ingestErr(CodeValidationFailed, fmt.Sprintf("lines[%d]: unit_price_gross required", i))
		}
		lg, _, _, _, err := compliance.LineFromGross(qty, price, dec)
		if err != nil {
			return nil, decimal.Zero, ingestErr(CodeValidationFailed, fmt.Sprintf("lines[%d]: %s", i, err.Error()))
		}
		gDec, err := compliance.ParseDecimal(lg)
		if err != nil {
			return nil, decimal.Zero, ingestErr(CodeValidationFailed, fmt.Sprintf("lines[%d]: %s", i, err.Error()))
		}
		outLines = append(outLines, domain.SaleLine{
			ProductCode:    code,
			DisplayName:    name,
			SaftName:       name,
			Quantity:       qty,
			UnitPriceGross: price,
			VATRate:        dec,
			ProductType:    "P",
			UnitOfMeasure:  "UN",
		})
		gross = gross.Add(gDec)
	}
	return outLines, gross.Round(2), nil
}

// PercentVATToDecimal converts "23.00" → "0.23" for SaleSnapshot / IssueFT.
func PercentVATToDecimal(percent string) (string, error) {
	if err := ValidateVATPercent(percent); err != nil {
		return "", err
	}
	d, err := compliance.ParseDecimal(strings.TrimSpace(percent))
	if err != nil {
		return "", ingestErr(CodeInvalidVATRate, err.Error())
	}
	return d.Div(decimal.NewFromInt(100)).StringFixed(2), nil
}
