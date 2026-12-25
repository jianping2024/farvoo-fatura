package billsync

import (
	"encoding/json"
	"strings"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/domain"
)

// discounted: 10% off a €50.00 + €10.00 table, paid €54.00.
func discounted() Ticket {
	return Ticket{
		ContractVersion: 2, RequestID: "r1", TicketID: "t1", SourceSystem: "farvoo", SourceSaleID: "s1",
		TableDisplayName: "A-02", DocumentType: "FT", CustomerNIF: "509442013", CustomerName: "Cliente Lda",
		Lines: []TicketLine{
			{ItemCode: "006", Name: "Bacalhau", VATRate: "13.00", Qty: "1", UnitPriceGross: "50.00", LineBeforeDiscount: "50.00", DiscountAmount: "5.00", LineGross: "45.00"},
			{ItemCode: "B1", Name: "Vinho", VATRate: "23.00", Qty: "2", UnitPriceGross: "5.00", LineBeforeDiscount: "10.00", DiscountAmount: "1.00", LineGross: "9.00"},
		},
		GrossBeforeDiscount: "60.00", DiscountTotal: "6.00", GrossTotal: "54.00",
		PaymentMethod: "MIXED", PaymentLines: []PaymentLine{{"CASH", "4.00"}, {"MULTIBANCO", "50.00"}},
	}
}

// oneLine is a single undiscounted CASH line of the given quantity, price and collected amount.
func oneLine(qty, unit, before string) Ticket {
	t := discounted()
	t.Lines = []TicketLine{{ItemCode: "X", Name: "Prato", VATRate: "13.00", Qty: qty, UnitPriceGross: unit, LineBeforeDiscount: before, DiscountAmount: "0.00", LineGross: before}}
	t.GrossBeforeDiscount, t.DiscountTotal, t.GrossTotal = before, "0.00", before
	t.PaymentMethod, t.PaymentLines = "CASH", []PaymentLine{{"CASH", before}}
	return t
}

func TestTicketSaleMapsWithoutChangingAmounts(t *testing.T) {
	got, err := discounted().Sale()
	if err != nil {
		t.Fatal(err)
	}
	s := got.Snapshot
	if got.DocumentType != domain.DocumentFT || s.ScopeType != "ticket" || s.ScopeID != "t1" || s.SourceSaleID != "s1" ||
		s.Customer.TaxID != "509442013" || s.DisplayMeta["table_display_name"] != "A-02" {
		t.Fatalf("header %+v", got)
	}
	want := domain.SaleLine{ProductCode: "006", DisplayName: "Bacalhau", SaftName: "Bacalhau", Quantity: "1.00",
		UnitPriceGross: "50.00", LineBeforeDiscount: "50.00", DiscountAmount: "5.00", VATRate: "0.13", ProductType: "P", UnitOfMeasure: "UN"}
	if s.Lines[0] != want {
		t.Fatalf("line %+v", s.Lines[0])
	}
	if len(s.Payments) != 2 || s.Payments[0].Amount != "4.00" || s.Payments[1].Method != "MULTIBANCO" {
		t.Fatalf("payments %+v", s.Payments)
	}
	if len(got.Products) != 2 || got.Products[0].UnitPriceGross != "50.00" || got.Products[0].VATRate != "13.00" {
		t.Fatalf("catalogue must keep the list price: %+v", got.Products)
	}
}

func TestTicketRejected(t *testing.T) {
	cases := []struct {
		name, code, msg string
		edit            func(*Ticket)
	}{
		{"line equation", CodeValidationFailed, `line 1 "Bacalhau": line_before_discount`, func(t *Ticket) { t.Lines[0].LineGross = "45.01" }},
		{"discount above the line", CodeValidationFailed, "line_before_discount", func(t *Ticket) { t.Lines[0].DiscountAmount = "50.01" }},
		{"before total", CodeValidationFailed, "gross_before_discount 60.01", func(t *Ticket) { t.GrossBeforeDiscount = "60.01" }},
		{"discount total", CodeValidationFailed, "discount_total 5.99", func(t *Ticket) { t.DiscountTotal = "5.99" }},
		{"paid total", CodeValidationFailed, "gross_total 54.01", func(t *Ticket) { t.GrossTotal = "54.01" }},
		{"missing total", CodeValidationFailed, "gross_total", func(t *Ticket) { t.GrossTotal = "" }},
		{"negative amount", CodeValidationFailed, "discount_amount", func(t *Ticket) { t.Lines[0].DiscountAmount = "-5.00" }},
		{"three decimals", CodeValidationFailed, "line_gross", func(t *Ticket) { t.Lines[0].LineGross = "45.000" }},
		{"exponent", CodeValidationFailed, "unit_price_gross", func(t *Ticket) { t.Lines[0].UnitPriceGross = "5e1" }},
		{"zero quantity", CodeValidationFailed, "qty", func(t *Ticket) { t.Lines[0].Qty = "0" }},
		{"negative quantity", CodeValidationFailed, "qty", func(t *Ticket) { t.Lines[0].Qty = "-1" }},
		{"five decimal quantity", CodeValidationFailed, "qty", func(t *Ticket) { t.Lines[0].Qty = "1.00001" }},
		{"fraction quantity", CodeValidationFailed, "qty", func(t *Ticket) { t.Lines[0].Qty = "1/2" }},
		{"quantity does not fit", CodeValidationFailed, "does not fit", func(t *Ticket) { t.Lines[0].Qty = "2" }},
		{"no lines", CodeValidationFailed, "lines", func(t *Ticket) { t.Lines = nil }},
		{"payments short", CodeValidationFailed, "payment_lines add up to 53.99", func(t *Ticket) { t.PaymentLines[0].Amount = "3.99" }},
		{"no payments", CodeValidationFailed, "payment_lines required", func(t *Ticket) { t.PaymentLines = nil }},
		{"zero payment", CodeValidationFailed, "positive", func(t *Ticket) { t.PaymentLines = append(t.PaymentLines, PaymentLine{"CASH", "0.00"}) }},
		{"mixed with one method", CodeValidationFailed, "MIXED", func(t *Ticket) { t.PaymentLines[0].Method = "MULTIBANCO" }},
		{"method mismatch", CodeValidationFailed, "payment_method CASH", func(t *Ticket) { t.PaymentMethod = "CASH" }},
		{"unknown method", CodeValidationFailed, "payment_method", func(t *Ticket) { t.PaymentMethod = "" }},
		{"unknown row method", CodeValidationFailed, "MBWAY", func(t *Ticket) { t.PaymentLines[0].Method = "MBWAY" }},
		{"no document type", CodeValidationFailed, "document_type", func(t *Ticket) { t.DocumentType = "" }},
		{"FR", CodeValidationFailed, "document_type", func(t *Ticket) { t.DocumentType = "FR" }},
		{"bad NIF", CodeValidationFailed, "", func(t *Ticket) { t.CustomerNIF = "123" }},
		{"decimal VAT", CodeInvalidVATRate, `line 1 "Bacalhau"`, func(t *Ticket) { t.Lines[0].VATRate = "0.13" }},
		{"fractional VAT", CodeInvalidVATRate, `line 1 "Bacalhau"`, func(t *Ticket) { t.Lines[0].VATRate = "6.50" }},
		{"same code other name", CodeItemCodeConflict, `line 2 "Vinho"`, func(t *Ticket) { t.Lines[1].ItemCode = "006"; t.Lines[1].VATRate = "13.00" }},
		{"same code other VAT", CodeItemCodeConflict, "006", func(t *Ticket) { t.Lines[1].ItemCode = "006"; t.Lines[1].Name = "Bacalhau" }},
		{"name SAF-T cannot hold", CodeSAFTTextInvalid, "line 1", func(t *Ticket) { t.Lines[0].Name = "北京烤鸭" }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tk := discounted()
			c.edit(&tk)
			_, err := tk.Sale()
			ie := AsIngestError(err)
			if ie == nil || ie.Code != c.code || !strings.Contains(ie.Message, c.msg) {
				t.Fatalf("got %v (%+v), want %s containing %q", err, ie, c.code, c.msg)
			}
		})
	}
}

// Every dish that is not set up yet is listed at once.
func TestTicketNamesEveryDishNotSetUp(t *testing.T) {
	tk := discounted()
	raw, _ := json.Marshal(tk)
	raw = []byte(strings.Replace(strings.Replace(string(raw), `"item_code":"006"`, `"item_code":null`, 1), `"vat_rate":"23.00"`, `"vat_rate":null`, 1))
	job, err := ParseJob(raw)
	if err != nil {
		t.Fatal(err)
	}
	_, err = job.Ticket.Sale()
	ie := AsIngestError(err)
	if ie == nil || ie.Code != CodeEmptyItemCode || ie.Message != `line 1 "Bacalhau": missing item_code; line 2 "Vinho": missing vat_rate` {
		t.Fatalf("got %+v", ie)
	}
}

func TestTicketSameCodeMayHaveSeveralPrices(t *testing.T) {
	tk := discounted()
	tk.Lines[1].ItemCode, tk.Lines[1].Name, tk.Lines[1].VATRate = "006", "Bacalhau", "13.00"
	got, err := tk.Sale()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Products) != 1 || got.Products[0].UnitPriceGross != "50.00" {
		t.Fatalf("products %+v", got.Products)
	}
}

// Quantity × price only guards against broken data; the limit is 0.00005 × price + €0.20.
func TestTicketQuantityTolerance(t *testing.T) {
	cases := []struct {
		name, qty, unit, before string
		ok                      bool
	}{
		{"a third, one seat takes the odd cent", "0.3333", "10.00", "3.34", true},
		{"a third, the others", "0.3333", "10.00", "3.33", true},
		{"worst simulated 60-seat gap, 14.7 cents", "1", "10.00", "10.15", true},
		{"at the limit", "1", "10.00", "10.20", true},
		{"past the limit", "1", "10.00", "10.21", false},
		{"past the limit below", "1", "10.00", "9.79", false},
		{"past the limit for an expensive dish", "0.3333", "9000.00", "3000.50", false},
		{"expensive dish: quantity rounding grows with price", "0.3333", "9000.00", "3000.00", true},
		{"wrong quantity", "2", "10.00", "10.00", false},
	}
	for _, c := range cases {
		if _, err := oneLine(c.qty, c.unit, c.before).Sale(); (err == nil) != c.ok {
			t.Errorf("%s: err=%v, want ok=%v", c.name, err, c.ok)
		}
	}
}

func TestTicketPaidMustBePositive(t *testing.T) {
	tk := oneLine("1", "10.00", "10.00")
	tk.Lines[0].DiscountAmount, tk.Lines[0].LineGross = "10.00", "0.00"
	tk.DiscountTotal, tk.GrossTotal = "10.00", "0.00"
	if _, err := tk.Sale(); err == nil || !strings.Contains(err.Error(), "gross_total must be positive") {
		t.Fatalf("got %v", err)
	}
}

func TestParseJob(t *testing.T) {
	if j, err := ParseJob(json.RawMessage(`{"reprint_document_id":" doc-1 "}`)); err != nil || j.ReprintDocumentID != "doc-1" {
		t.Fatalf("reprint %+v %v", j, err)
	}
	// Fields this side does not use (party_id, line_key) are ignored.
	raw, _ := json.Marshal(discounted())
	if j, err := ParseJob([]byte(strings.Replace(string(raw), `{`, `{"party_id":"p1",`, 1))); err != nil || j.Ticket.TicketID != "t1" {
		t.Fatalf("ticket %+v %v", j, err)
	}
	for _, c := range []struct{ name, payload, code string }{
		{"previous format", `{"request_id":"r","source_sale_id":"s","source_system":"farvoo","scope_type":"whole_table","auto_issue":true,"lines":[]}`, CodeUnsupportedContract},
		{"future version", `{"contract_version":3}`, CodeUnsupportedContract},
		{"no ticket_id", `{"contract_version":2,"request_id":"r","source_sale_id":"s","source_system":"farvoo"}`, CodeValidationFailed},
		{"other system", `{"contract_version":2,"request_id":"r","ticket_id":"t","source_sale_id":"s","source_system":"x"}`, CodeValidationFailed},
		{"amount as number", `{"contract_version":2,"request_id":"r","ticket_id":"t","source_sale_id":"s","source_system":"farvoo","gross_total":10}`, CodeValidationFailed},
		{"not json", `{`, CodeValidationFailed},
	} {
		_, err := ParseJob([]byte(c.payload))
		if ie := AsIngestError(err); ie == nil || ie.Code != c.code {
			t.Errorf("%s: got %v, want %s", c.name, err, c.code)
		}
	}
}
