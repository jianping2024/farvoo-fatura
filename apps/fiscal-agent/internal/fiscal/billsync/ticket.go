package billsync

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"farvoo-fiscal-agent/internal/fiscal/compliance"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/store"
	"farvoo-fiscal-agent/internal/fiscal/vatpercent"

	"github.com/shopspring/decimal"
)

const (
	// ContractVersion is the only ticket format accepted.
	ContractVersion = 2
	// maxTableSessions bounds one ticket: a merged party is a handful of tables.
	maxTableSessions = 100
	// ScopeTicket is invoices.scope_type of a ticket sale; scope_id is the ticket_id.
	ScopeTicket = "ticket"
)

// Ticket is one finished restaurant collection (contract v2): one ticket, at most one invoice. With
// document_type CM it is a bill shown before payment instead (consulta de mesa): same dishes and
// totals, no payment.
// The restaurant owns every amount; this side proves them and refuses, it never corrects.
type Ticket struct {
	ContractVersion     int           `json:"contract_version"`
	RequestID           string        `json:"request_id"`
	TicketID            string        `json:"ticket_id"`
	SourceSystem        string        `json:"source_system"`
	SourceSaleID        string        `json:"source_sale_id"`
	TableDisplayName    string        `json:"table_display_name"`
	DocumentType        string        `json:"document_type"` // FT | FS | CM; domain.ApplyFSLimit may turn FS into FT
	CustomerNIF         string        `json:"customer_nif"`
	CustomerName        string        `json:"customer_name"`
	Lines               []TicketLine  `json:"lines"`
	GrossBeforeDiscount string        `json:"gross_before_discount"`
	DiscountTotal       string        `json:"discount_total"`
	GrossTotal          string        `json:"gross_total"` // paid
	PaymentMethod       string        `json:"payment_method"`
	PaymentLines        []PaymentLine `json:"payment_lines"`
	// Meals (table sessions) this is about, the current one first, then those merged into it. A CM
	// belongs to the first; a sale names every CM of all of them. Optional on a sale.
	TableSessionIDs []string `json:"table_session_ids"`
}

// IsConsulta reports a bill shown before payment.
func (t Ticket) IsConsulta() bool { return t.DocumentType == string(domain.DocumentCM) }

// TicketLine is one dish. ItemCode and VATRate arrive null while the dish is not set up yet.
type TicketLine struct {
	ItemCode           string `json:"item_code"`
	Name               string `json:"name"`
	VATRate            string `json:"vat_rate"` // percent, "13.00"
	Qty                string `json:"qty"`      // up to 4 decimals
	UnitPriceGross     string `json:"unit_price_gross"`
	LineBeforeDiscount string `json:"line_before_discount"`
	DiscountAmount     string `json:"discount_amount"`
	LineGross          string `json:"line_gross"` // paid
}

// PaymentLine is one tender row (never MIXED as method).
type PaymentLine struct {
	Method string `json:"method"`
	Amount string `json:"amount"`
}

// Job is a decoded cloud payload: a reprint of an existing document, or a ticket.
type Job struct {
	ReprintDocumentID string
	Ticket            Ticket
}

// ParseJob is the ONLY payload decoder. A reprint carries only reprint_document_id, no ticket.
func ParseJob(payload json.RawMessage) (Job, error) {
	var in struct {
		Ticket
		ReprintDocumentID string `json:"reprint_document_id"`
	}
	if err := json.Unmarshal(payload, &in); err != nil {
		return Job{}, ingestErr(CodeValidationFailed, "payload json: "+err.Error())
	}
	if id := strings.TrimSpace(in.ReprintDocumentID); id != "" {
		return Job{ReprintDocumentID: id}, nil
	}
	t := in.Ticket
	if t.ContractVersion != ContractVersion {
		return Job{}, ingestErr(CodeUnsupportedContract, fmt.Sprintf("contract_version %d not supported, want %d", t.ContractVersion, ContractVersion))
	}
	t.TicketID, t.SourceSaleID = strings.TrimSpace(t.TicketID), strings.TrimSpace(t.SourceSaleID)
	if t.TicketID == "" || t.SourceSaleID == "" || strings.TrimSpace(t.RequestID) == "" {
		return Job{}, ingestErr(CodeValidationFailed, "request_id, ticket_id and source_sale_id required")
	}
	if t.SourceSystem != domain.SourceFarvoo {
		return Job{}, ingestErr(CodeValidationFailed, "source_system must be "+domain.SourceFarvoo)
	}
	for i, id := range t.TableSessionIDs {
		if t.TableSessionIDs[i] = strings.TrimSpace(id); t.TableSessionIDs[i] == "" {
			return Job{}, ingestErr(CodeValidationFailed, fmt.Sprintf("table_session_ids[%d] is empty", i))
		}
	}
	if len(t.TableSessionIDs) > maxTableSessions {
		return Job{}, ingestErr(CodeValidationFailed, fmt.Sprintf("table_session_ids has more than %d entries", maxTableSessions))
	}
	return Job{Ticket: t}, nil
}

// TicketSale is a proven ticket, ready to issue.
type TicketSale struct {
	DocumentType domain.DocumentType
	Snapshot     domain.SaleSnapshot
	Products     []store.ProductUpsertInput // list prices; one per item_code
}

// Sale is the ONLY ticket → sale step: checks every amount, then maps without changing any.
func (t Ticket) Sale() (TicketSale, error) {
	docType, err := domain.ParseBillSyncDocumentType(t.DocumentType)
	if t.IsConsulta() {
		docType, err = domain.DocumentCM, nil
	}
	if err != nil {
		return TicketSale{}, ingestErr(CodeValidationFailed, err.Error())
	}
	if len(t.Lines) == 0 {
		return TicketSale{}, ingestErr(CodeValidationFailed, "lines required")
	}
	if err := t.checkDishesSetUp(); err != nil {
		return TicketSale{}, err
	}
	paid, err := t.checkMoney()
	if err != nil {
		return TicketSale{}, ingestErr(CodeValidationFailed, err.Error())
	}
	var payments []domain.PaymentInput
	if !t.IsConsulta() {
		if payments, err = t.payments(paid); err != nil {
			return TicketSale{}, ingestErr(CodeValidationFailed, err.Error())
		}
	} else if len(t.PaymentLines) > 0 || t.PaymentMethod != "" {
		return TicketSale{}, ingestErr(CodeValidationFailed, "a CM is not paid: no payment_method or payment_lines")
	} else if len(t.TableSessionIDs) == 0 {
		return TicketSale{}, ingestErr(CodeValidationFailed, "a CM needs table_session_ids")
	}
	products, err := t.products()
	if err != nil {
		return TicketSale{}, err
	}

	sale := domain.SaleSnapshot{
		SourceSystem: domain.SourceFarvoo, SourceSaleID: t.SourceSaleID,
		ScopeType: ScopeTicket, ScopeID: t.TicketID, FiscalPurpose: "sale",
		Payments: payments, DisplayMeta: map[string]string{},
	}
	if t.IsConsulta() {
		sale.ScopeType, sale.ScopeID, sale.FiscalPurpose = domain.ScopeTableSession, t.TableSessionIDs[0], "consulta"
	}
	if table := strings.TrimSpace(t.TableDisplayName); table != "" {
		sale.DisplayMeta["table_display_name"] = table
	}
	if err := domain.ApplyBuyer(&sale, domain.Buyer{NIF: t.CustomerNIF, Name: t.CustomerName}); err != nil {
		return TicketSale{}, ingestErr(CodeValidationFailed, err.Error())
	}
	for i, ln := range t.Lines {
		rate, err := vatpercent.ToDecimal(ln.VATRate)
		if err != nil {
			return TicketSale{}, ingestErr(CodeInvalidVATRate, ln.label(i)+": "+err.Error())
		}
		name := strings.TrimSpace(ln.Name)
		sale.Lines = append(sale.Lines, domain.SaleLine{
			ProductCode: strings.TrimSpace(ln.ItemCode), DisplayName: name, SaftName: name,
			Quantity: compliance.FormatQuantity(decimal.RequireFromString(ln.Qty)), UnitPriceGross: ln.UnitPriceGross,
			LineBeforeDiscount: ln.LineBeforeDiscount, DiscountAmount: ln.DiscountAmount,
			VATRate: rate, ProductType: domain.ProductGoods, UnitOfMeasure: "UN",
		})
	}
	return TicketSale{DocumentType: docType, Snapshot: sale, Products: products}, nil
}

func (ln TicketLine) label(i int) string {
	return fmt.Sprintf("line %d %q", i+1, strings.TrimSpace(ln.Name))
}

// checkDishesSetUp names every dish still missing its code, tax rate or name, so they can all be
// fixed in one go.
func (t Ticket) checkDishesSetUp() error {
	code := ""
	var problems []string
	for i, ln := range t.Lines {
		var missing []string
		if strings.TrimSpace(ln.ItemCode) == "" {
			missing = append(missing, "item_code")
			code = CodeEmptyItemCode
		}
		if strings.TrimSpace(ln.VATRate) == "" {
			missing = append(missing, "vat_rate")
			if code == "" {
				code = CodeInvalidVATRate
			}
		}
		if strings.TrimSpace(ln.Name) == "" {
			missing = append(missing, "name")
			if code == "" {
				code = CodeValidationFailed
			}
		}
		if len(missing) > 0 {
			problems = append(problems, ln.label(i)+": missing "+strings.Join(missing, ", "))
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return ingestErr(code, strings.Join(problems, "; "))
}

var (
	moneyText = regexp.MustCompile(`^\d+(\.\d{1,2})?$`)
	qtyText   = regexp.MustCompile(`^\d+(\.\d{1,4})?$`)
)

func parseMoney(field, s string) (decimal.Decimal, error) {
	if !moneyText.MatchString(s) {
		return decimal.Zero, fmt.Errorf("%s %q must be a non-negative amount with at most 2 decimals", field, s)
	}
	return decimal.NewFromString(s)
}

// Quantity × unit price is only a sanity check on line_before_discount, which is exact:
//   - qtyRounding: a third of a dish arrives as 0.3333, off by at most half of its 4th decimal;
//   - shareRounding: seats that share a dish each round to a cent and one seat takes what is left,
//     and an even split moves cents between dishes. Over 6000 random bills run through the
//     restaurant's own ticket code the gap grew to about a cent per four seats: 14.7 cents at
//     60 seats. 20 cents covers that; a wrong quantity or price is normally far outside it.
var (
	qtyRounding   = decimal.RequireFromString("0.00005")
	shareRounding = decimal.RequireFromString("0.20")
)

// checkMoney proves every line and total and returns the paid total.
func (t Ticket) checkMoney() (decimal.Decimal, error) {
	var before, discount, gross decimal.Decimal
	for i, ln := range t.Lines {
		fail := func(format string, args ...any) error {
			return fmt.Errorf("%s: %s", ln.label(i), fmt.Sprintf(format, args...))
		}
		if !qtyText.MatchString(ln.Qty) {
			return decimal.Zero, fail("qty %q must be a positive number with at most 4 decimals", ln.Qty)
		}
		qty := decimal.RequireFromString(ln.Qty)
		if !qty.IsPositive() {
			return decimal.Zero, fail("qty must be positive")
		}
		var amounts [4]decimal.Decimal
		for j, f := range []struct{ name, val string }{
			{"unit_price_gross", ln.UnitPriceGross}, {"line_before_discount", ln.LineBeforeDiscount},
			{"discount_amount", ln.DiscountAmount}, {"line_gross", ln.LineGross},
		} {
			d, err := parseMoney(f.name, f.val)
			if err != nil {
				return decimal.Zero, fail("%s", err)
			}
			amounts[j] = d
		}
		unit, lineBefore, lineDiscount, lineGross := amounts[0], amounts[1], amounts[2], amounts[3]
		if !lineBefore.Sub(lineDiscount).Equal(lineGross) {
			return decimal.Zero, fail("line_before_discount %s - discount_amount %s is not line_gross %s", ln.LineBeforeDiscount, ln.DiscountAmount, ln.LineGross)
		}
		if qty.Mul(unit).Sub(lineBefore).Abs().GreaterThan(unit.Mul(qtyRounding).Add(shareRounding)) {
			return decimal.Zero, fail("line_before_discount %s does not fit qty %s x unit_price_gross %s", ln.LineBeforeDiscount, ln.Qty, ln.UnitPriceGross)
		}
		before, discount, gross = before.Add(lineBefore), discount.Add(lineDiscount), gross.Add(lineGross)
	}
	for _, f := range []struct {
		name, val string
		lines     decimal.Decimal
	}{
		{"gross_before_discount", t.GrossBeforeDiscount, before},
		{"discount_total", t.DiscountTotal, discount},
		{"gross_total", t.GrossTotal, gross},
	} {
		total, err := parseMoney(f.name, f.val)
		if err != nil {
			return decimal.Zero, err
		}
		if !total.Equal(f.lines) {
			return decimal.Zero, fmt.Errorf("%s %s is not the sum of the lines %s", f.name, f.val, compliance.Money2(f.lines))
		}
	}
	if !gross.IsPositive() {
		return decimal.Zero, fmt.Errorf("gross_total must be positive")
	}
	return gross, nil
}

// payments checks the tender rows against the paid total.
func (t Ticket) payments(paid decimal.Decimal) ([]domain.PaymentInput, error) {
	switch t.PaymentMethod {
	case domain.PaymentCash, domain.PaymentMultibanco, domain.PaymentMixed:
	default:
		return nil, fmt.Errorf("payment_method %q must be CASH, MULTIBANCO or MIXED", t.PaymentMethod)
	}
	if len(t.PaymentLines) == 0 {
		return nil, fmt.Errorf("payment_lines required")
	}
	var sum decimal.Decimal
	used := map[string]bool{}
	out := make([]domain.PaymentInput, 0, len(t.PaymentLines))
	for i, p := range t.PaymentLines {
		if p.Method != domain.PaymentCash && p.Method != domain.PaymentMultibanco {
			return nil, fmt.Errorf("payment_lines[%d]: method %q must be CASH or MULTIBANCO", i, p.Method)
		}
		amount, err := parseMoney("amount", p.Amount)
		if err != nil {
			return nil, fmt.Errorf("payment_lines[%d]: %w", i, err)
		}
		if !amount.IsPositive() {
			return nil, fmt.Errorf("payment_lines[%d]: amount must be positive", i)
		}
		used[p.Method] = true
		sum = sum.Add(amount)
		out = append(out, domain.PaymentInput{Method: p.Method, Amount: p.Amount})
	}
	if t.PaymentMethod == domain.PaymentMixed {
		if len(used) != 2 {
			return nil, fmt.Errorf("MIXED needs both CASH and MULTIBANCO payment_lines")
		}
	} else if len(used) != 1 || !used[t.PaymentMethod] {
		return nil, fmt.Errorf("payment_lines do not match payment_method %s", t.PaymentMethod)
	}
	if !sum.Equal(paid) {
		return nil, fmt.Errorf("payment_lines add up to %s, gross_total is %s", compliance.Money2(sum), t.GrossTotal)
	}
	return out, nil
}

// products lists the catalogue entries of a ticket. One code is one name and one tax rate; the
// price may differ (cashier-priced take-away) and the catalogue keeps the first.
func (t Ticket) products() ([]store.ProductUpsertInput, error) {
	byCode := map[string]store.ProductUpsertInput{}
	var out []store.ProductUpsertInput
	for i, ln := range t.Lines {
		vat, err := vatpercent.Normalize(ln.VATRate)
		if err != nil {
			return nil, ingestErr(CodeInvalidVATRate, ln.label(i)+": "+err.Error())
		}
		code, name := strings.TrimSpace(ln.ItemCode), strings.TrimSpace(ln.Name)
		if prev, ok := byCode[code]; ok {
			if prev.DisplayName != name || prev.VATRate != vat {
				return nil, ingestErr(CodeItemCodeConflict, fmt.Sprintf("%s: item_code %q is already %q at %s%%", ln.label(i), code, prev.DisplayName, prev.VATRate))
			}
			continue
		}
		if _, _, err := store.CleanProductText(code, name, name); err != nil {
			return nil, ingestErr(CodeSAFTTextInvalid, ln.label(i)+": "+err.Error())
		}
		p := store.ProductUpsertInput{
			ProductCode: code, DisplayName: name, SaftName: name, UnitPriceGross: ln.UnitPriceGross,
			VATRate: vat, TaxCode: store.TaxCodeFromVATPercent(vat),
		}
		byCode[code] = p
		out = append(out, p)
	}
	return out, nil
}
