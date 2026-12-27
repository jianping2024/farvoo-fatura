package compliance

import (
	"sort"

	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"github.com/shopspring/decimal"
)

// MustDecimal parses a decimal string; panics only in tests — production uses ParseDecimal.
func ParseDecimal(s string) (decimal.Decimal, error) {
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero, refusal.New(refusal.LineAmountInvalid, "compliance: invalid decimal %q: %v", s, err)
	}
	return d, nil
}

// Money2 formats with exactly two decimal places (GrossTotal / Hash / QR).
func Money2(d decimal.Decimal) string {
	return d.StringFixed(2)
}

// UnitPriceDecimals is the precision of the net unit price (SAF-T UnitPrice). Line and document
// amounts stay 2dp; a finer unit price keeps Quantity × UnitPrice within rounding of the line net.
const UnitPriceDecimals = 6

// LineInput is one sale line before pricing. LineBeforeDiscount is what the seller collected for
// the line before discount; empty means Quantity × UnitPriceGross. DiscountAmount empty means none.
type LineInput struct {
	Quantity           string
	UnitPriceGross     string
	LineBeforeDiscount string
	DiscountAmount     string
	VATRate            string // decimal rate, "0.23"
}

// LineMoney is one priced line. Always BeforeDiscount − Discount = Gross and Net + Tax = Gross.
type LineMoney struct {
	BeforeDiscount decimal.Decimal
	Discount       decimal.Decimal
	Gross          decimal.Decimal // paid, VAT included
	Net            decimal.Decimal
	Tax            decimal.Decimal
	UnitNet        string // paid net unit price, UnitPriceDecimals
	VATRate        string
}

// PriceLine is the ONLY sale line pricing: FS €100 limit, manual entry and every issued sale use it.
func PriceLine(in LineInput) (LineMoney, error) {
	qty, err := ParseDecimal(in.Quantity)
	if err != nil {
		return LineMoney{}, err
	}
	price, err := ParseDecimal(in.UnitPriceGross)
	if err != nil {
		return LineMoney{}, err
	}
	if price.IsNegative() {
		return LineMoney{}, refusal.New(refusal.LineAmountInvalid, "compliance: negative unit price %s", in.UnitPriceGross)
	}
	before := qty.Mul(price).Round(2)
	if in.LineBeforeDiscount != "" {
		if before, err = ParseDecimal(in.LineBeforeDiscount); err != nil {
			return LineMoney{}, err
		}
	}
	discount := decimal.Zero
	if in.DiscountAmount != "" {
		if discount, err = ParseDecimal(in.DiscountAmount); err != nil {
			return LineMoney{}, err
		}
	}
	return LineFromPaid(qty, before.Sub(discount), discount, in.VATRate)
}

// LineFromPaid is the ONLY split of a paid amount into net + VAT (tax = gross − net); credit and
// debit notes, whose amounts are shares of a paid line, enter here directly.
func LineFromPaid(qty, gross, discount decimal.Decimal, vatRate string) (LineMoney, error) {
	rate, err := ParseDecimal(vatRate)
	if err != nil {
		return LineMoney{}, err
	}
	if rate.IsNegative() || rate.GreaterThan(decimal.NewFromInt(1)) {
		return LineMoney{}, refusal.New(refusal.VATRateInvalid, "compliance: VAT rate %q must be a decimal rate such as 0.23", vatRate)
	}
	if !qty.IsPositive() {
		return LineMoney{}, refusal.New(refusal.LineAmountInvalid, "compliance: quantity %s must be positive", qty)
	}
	if gross.IsNegative() || discount.IsNegative() {
		return LineMoney{}, refusal.New(refusal.LineAmountInvalid, "compliance: line amounts must not be negative (paid %s, discount %s)", gross, discount)
	}
	if !gross.Equal(gross.Round(2)) || !discount.Equal(discount.Round(2)) {
		return LineMoney{}, refusal.New(refusal.LineAmountInvalid, "compliance: line amounts must have at most 2 decimals (paid %s, discount %s)", gross, discount)
	}
	onePlus := decimal.NewFromInt(1).Add(rate)
	net := gross.Div(onePlus).Round(2)
	return LineMoney{
		BeforeDiscount: gross.Add(discount),
		Discount:       discount,
		Gross:          gross,
		Net:            net,
		Tax:            gross.Sub(net),
		UnitNet:        gross.Div(onePlus.Mul(qty)).StringFixed(UnitPriceDecimals),
		VATRate:        vatRate,
	}, nil
}

// DocumentMoney is the document totals and VAT buckets of its lines.
type DocumentMoney struct {
	Gross, Net, Tax decimal.Decimal
	Buckets         []TaxBucket // ascending rate
}

// SumLines is the ONLY line → document total.
func SumLines(lines []LineMoney) DocumentMoney {
	var doc DocumentMoney
	type bucket struct{ rate, net, tax decimal.Decimal }
	byRate := map[string]*bucket{}
	var rates []string
	for _, ln := range lines {
		doc.Gross = doc.Gross.Add(ln.Gross)
		doc.Net = doc.Net.Add(ln.Net)
		doc.Tax = doc.Tax.Add(ln.Tax)
		b, ok := byRate[ln.VATRate]
		if !ok {
			b = &bucket{rate: decimal.RequireFromString(ln.VATRate)}
			byRate[ln.VATRate] = b
			rates = append(rates, ln.VATRate)
		}
		b.net = b.net.Add(ln.Net)
		b.tax = b.tax.Add(ln.Tax)
	}
	sort.SliceStable(rates, func(i, j int) bool { return byRate[rates[i]].rate.LessThan(byRate[rates[j]].rate) })
	for _, r := range rates {
		doc.Buckets = append(doc.Buckets, TaxBucket{Rate: r, TaxBase: Money2(byRate[r].net), TaxAmount: Money2(byRate[r].tax)})
	}
	return doc
}

// FormatQuantity prints a quantity with at least two decimals ("1.00", "0.3333"), never rounding.
func FormatQuantity(q decimal.Decimal) string {
	if q.Equal(q.Round(2)) {
		return q.StringFixed(2)
	}
	return q.String()
}

// TaxCodeForRate maps mainland PT VAT rate to SAF-T tax code.
func TaxCodeForRate(vatRate string) string {
	switch vatRate {
	case "0.06":
		return "RED"
	case "0.13":
		return "INT"
	case "0.23":
		return "NOR"
	case "0", "0.00":
		return "ISE"
	default:
		return "NOR"
	}
}
