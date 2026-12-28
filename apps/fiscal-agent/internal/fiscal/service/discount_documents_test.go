package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/billsync"
	"farvoo-fiscal-agent/internal/fiscal/catalog"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	fiscalprint "farvoo-fiscal-agent/internal/fiscal/print"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/service"
)

func credit(svc *service.FiscalService, reqID, docID string, lines ...domain.CreditLineRequest) (*domain.IssueResult, error) {
	return svc.IssueCreditNote(context.Background(), domain.CreditNoteRequest{
		RequestID: reqID, OriginalInvoiceID: docID, OperatorID: "op-demo-cashier", StationID: "st-uat",
		FiscalTerminalID: domain.LoopbackFiscalTerminalID, FiscalTerminalLabel: "127.0.0.1", Reason: "Devolução",
		CreditFull: len(lines) == 0, Lines: lines,
	})
}

func byQty(q string) domain.CreditLineRequest {
	return domain.CreditLineRequest{OriginalLineNumber: 1, Quantity: q}
}

func byAmount(a string) domain.CreditLineRequest {
	return domain.CreditLineRequest{OriginalLineNumber: 1, LineGross: a}
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	got := ""
	var ce *service.CodedError
	if re := refusal.As(err); re != nil {
		got = re.Code
	} else if errors.As(err, &ce) {
		got = ce.Code
	}
	if got != code {
		t.Fatalf("got %v, want %s", err, code)
	}
}

const noteLine = `SELECT quantity, line_gross, discount_amount FROM invoice_lines WHERE invoice_id = ?`

// Each step credits line 1; want is quantity|paid|discount of the NC line. Shares follow the paid
// amount and always add up to it.
func TestCreditNotesFollowPaidAmount(t *testing.T) {
	cases := []struct {
		name, line string
		steps      []domain.CreditLineRequest
		want       []string
	}{
		{"two equal portions", "M|Menu|13.00|2|11.00|22.00|2.00|20.00",
			[]domain.CreditLineRequest{byQty("1"), byQty("1")}, []string{"1|10.00|1.00", "1|10.00|1.00"}},
		{"thirds: the last takes the rest", "M|Menu|13.00|3|3.50|10.50|0.50|10.00",
			[]domain.CreditLineRequest{byQty("1"), byQty("1"), byQty("1")}, []string{"1|3.33|0.17", "1|3.33|0.17", "1|3.34|0.16"}},
		{"by amount, quantity from the paid price", "M|Menu|13.00|1|50.00|50.00|5.00|45.00",
			[]domain.CreditLineRequest{byAmount("22.50"), byAmount("22.50")}, []string{"0.50|22.50|2.50", "0.50|22.50|2.50"}},
		{"one cent of a shared dish", "M|Menu|13.00|0.3333|10.00|3.34|0.00|3.34",
			[]domain.CreditLineRequest{byAmount("0.01"), byAmount("3.33")}, []string{"0.001|0.01|0.00", "0.3323|3.33|0.00"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			db, svc := seedService(t)
			ft := issueTicket(t, svc, ticketOf(t, "t-nc", "FT", c.line))
			paid := strings.Split(c.line, "|")[7]
			for i, step := range c.steps {
				nc, err := credit(svc, "nc-"+string(rune('a'+i)), ft.DocumentID, step)
				if err != nil {
					t.Fatal(err)
				}
				if got := queryText(t, db, noteLine, nc.DocumentID); got != c.want[i] {
					t.Fatalf("NC %d: %s want %s", i+1, got, c.want[i])
				}
			}
			if got := queryText(t, db, `SELECT credited_gross_total FROM invoices WHERE id = ?`, ft.DocumentID); got != paid {
				t.Fatalf("credited %s want %s", got, paid)
			}
			for _, more := range []domain.CreditLineRequest{byQty("0.01"), byAmount("0.01")} {
				if _, err := credit(svc, "nc-more", ft.DocumentID, more); err == nil {
					t.Fatal("credited more than was paid")
				}
			}
			if _, err := credit(svc, "nc-full", ft.DocumentID); err == nil {
				t.Fatal("full credit accepted with nothing left")
			}
		})
	}
}

func TestCreditFullDiscountedThreeRates(t *testing.T) {
	db, svc := seedService(t)
	ft := issueTicket(t, svc, ticketOf(t, "t-full", "FT",
		"P1|Pão|6.00|2|2.50|5.00|0.50|4.50", "P2|Bacalhau|13.00|1|50.00|50.00|5.00|45.00", "P3|Vinho|23.00|1|12.30|12.30|1.23|11.07"))
	nc, err := credit(svc, "nc-1", ft.DocumentID)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := queryText(t, db, invoiceMoney, nc.DocumentID), queryText(t, db, invoiceMoney, ft.DocumentID); got != want {
		t.Fatalf("NC %s, invoice %s", got, want)
	}
	if got, want := queryText(t, db, lineMoney, nc.DocumentID), queryText(t, db, lineMoney, ft.DocumentID); got != want {
		t.Fatalf("NC lines\n%s\ninvoice lines\n%s", got, want)
	}
}

func TestCreditFullAfterPartialTakesTheRest(t *testing.T) {
	db, svc := seedService(t)
	ft := issueTicket(t, svc, ticketOf(t, "t-rest", "FT", "M|Menu|13.00|2|11.00|22.00|2.00|20.00", "V|Vinho|23.00|1|10.00|10.00|1.00|9.00"))
	if _, err := credit(svc, "nc-1", ft.DocumentID, byQty("1")); err != nil {
		t.Fatal(err)
	}
	nc, err := credit(svc, "nc-2", ft.DocumentID)
	if err != nil {
		t.Fatal(err)
	}
	if got := queryText(t, db, noteLine+` ORDER BY line_number`, nc.DocumentID); got != "1.00|10.00|1.00\n1.00|9.00|1.00" {
		t.Fatalf("rest %s", got)
	}
}

// Partial credits are told apart by request_id: a retry is the same NC, a changed request is refused.
func TestCreditPartialRetry(t *testing.T) {
	db, svc := seedService(t)
	ft := issueTicket(t, svc, ticketOf(t, "t-retry", "FT", "M|Menu|13.00|2|11.00|22.00|2.00|20.00"))
	first, err := credit(svc, "nc-1", ft.DocumentID, byQty("1"))
	if err != nil {
		t.Fatal(err)
	}
	again, err := credit(svc, "nc-1", ft.DocumentID, byQty("1"))
	if err != nil || !again.IdempotentHit || again.DocumentID != first.DocumentID {
		t.Fatalf("retry %+v %v", again, err)
	}
	_, err = credit(svc, "nc-1", ft.DocumentID, byQty("2"))
	wantCode(t, err, service.ErrCodeIdempotencyConflict)
	_, err = credit(svc, "nc-2", ft.DocumentID, byQty("1.5"))
	wantCode(t, err, service.ErrCodeCreditAmountExceeded)
	_, err = credit(svc, "nc-2", ft.DocumentID, byAmount("10.01"))
	wantCode(t, err, service.ErrCodeCreditAmountExceeded)
	for _, bad := range [][]domain.CreditLineRequest{
		{byQty("0")}, {byQty("-1")}, {byQty("1/2")}, {byQty("0.5"), byQty("0.5")},
		{{OriginalLineNumber: 1, Quantity: "1", LineGross: "10.00"}}, {{OriginalLineNumber: 7, Quantity: "1"}},
	} {
		_, err = credit(svc, "nc-bad", ft.DocumentID, bad...)
		wantCode(t, err, refusal.NoteLineInvalid)
	}
	if got := queryText(t, db, `SELECT credited_gross_total FROM invoices WHERE id = ?`, ft.DocumentID); got != "10.00" {
		t.Fatalf("credited %s", got)
	}
}

func TestDebitNoteFollowsPaidAmount(t *testing.T) {
	db, svc := seedService(t)
	ft := issueTicket(t, svc, ticketOf(t, "t-nd", "FT", "M|Menu|13.00|2|11.00|22.00|2.00|20.00"))
	nd := func(req string, lines ...domain.CreditLineRequest) string {
		t.Helper()
		res, err := svc.IssueDebitNote(context.Background(), domain.DebitNoteRequest{
			RequestID: req, OriginalInvoiceID: ft.DocumentID, OperatorID: "op-demo-cashier", StationID: "st-uat",
			FiscalTerminalID: domain.LoopbackFiscalTerminalID, FiscalTerminalLabel: "127.0.0.1", Reason: "Ajuste",
			DebitFull: len(lines) == 0, Lines: lines, ConfirmOverOriginal: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		return queryText(t, db, noteLine, res.DocumentID)
	}
	if got := nd("nd-1", byQty("1")); got != "1|10.00|1.00" {
		t.Fatalf("by quantity %s", got)
	}
	if got := nd("nd-2", byAmount("5.00")); got != "0.50|5.00|0.50" {
		t.Fatalf("by amount %s", got)
	}
	if got := nd("nd-3", byAmount("30.00")); got != "3.00|30.00|3.00" {
		t.Fatalf("no ceiling %s", got)
	}
	if got := nd("nd-4"); got != "2.00|20.00|2.00" {
		t.Fatalf("full %s", got)
	}
}

// PF → FT and GR → FT keep list price, discount and paid amount, also with a changed quantity.
func TestDiscountCarriedFromProformaAndDeliveryNote(t *testing.T) {
	db, svc := seedService(t)
	svc.SetTransportClient(&captureTransport{})
	if err := svc.UpsertATCredentials("store-demo-001", "517535009/1", "pw"); err != nil {
		t.Fatal(err)
	}
	vatPayer := true
	manual := func(req, docType, pf string, grs []string, line catalog.ManualLineInput) string {
		t.Helper()
		res, err := svc.IssueManualFT(context.Background(), catalog.ManualIssueInput{
			RequestID: req, DocumentType: docType, CustomerNIF: "509442013", CustomerName: "Cliente Lda",
			CustomerAddress: "Rua 2", CustomerCity: "Porto", CustomerPostalCode: "4000-001",
			MovementStartAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339), RecipientIsVATPayer: &vatPayer,
			PaymentMethod: "CARD", ProformaID: pf, DeliveryNoteIDs: grs, Lines: []catalog.ManualLineInput{line},
		}, "op-demo-cashier", "st-uat", domain.LoopbackFiscalTerminalID, "127.0.0.1")
		if err != nil {
			t.Fatalf("%s: %v", req, err)
		}
		return res.DocumentID
	}
	src := catalog.ManualLineInput{DisplayName: "Menu", SaftName: "Menu", UnitPriceGross: "10.00", VATRatePercent: "13",
		Quantity: "0.3333", LineBeforeDiscount: "3.34", DiscountAmount: "0.34"}
	const want = "0.3333|10.00|3.34|0.34|3.00|2.65|0.35|0.13"

	pf := manual("pf-1", "PF", "", nil, src)
	if got := queryText(t, db, lineMoney, pf); got != want {
		t.Fatalf("PF %s", got)
	}
	// taken is what the Admin form sends back for an unchanged line.
	taken := func(docID string) catalog.ManualLineInput {
		t.Helper()
		items, err := db.LoadInvoiceItemLines(docID)
		if err != nil || len(items) != 1 {
			t.Fatalf("%+v %v", items, err)
		}
		it := items[0]
		return catalog.ManualLineInput{DisplayName: it.DisplayName, SaftName: it.SaftName, UnitPriceGross: it.UnitPriceGross,
			VATRatePercent: it.VATRatePercent, Quantity: it.Quantity, LineBeforeDiscount: it.LineBeforeDiscount, DiscountAmount: it.DiscountAmount}
	}
	if got := queryText(t, db, lineMoney, manual("ft-pf", "FT", pf, nil, taken(pf))); got != want {
		t.Fatalf("FT from PF %s", got)
	}
	gr := manual("gr-1", "GR", "", nil, src)
	if got := queryText(t, db, lineMoney, gr); got != want {
		t.Fatalf("GR %s", got)
	}
	if got := queryText(t, db, lineMoney, manual("ft-gr", "FT", "", []string{gr}, taken(gr))); got != want {
		t.Fatalf("FT from GR %s", got)
	}
	more := src
	more.Quantity, more.LineBeforeDiscount, more.DiscountAmount = "2", "", "2.04"
	if got := queryText(t, db, lineMoney, manual("ft-more", "FT", "", nil, more)); got != "2|10.00|20.00|2.04|17.96|15.89|2.07|0.13" {
		t.Fatalf("changed quantity %s", got)
	}
}

// Paper: list price, then the discount, then what was paid. PF, NC and reprint share the renderer.
func TestDiscountOnReceiptAndEmail(t *testing.T) {
	db, svc := seedService(t)
	svc.UILocaleFn = func() string { return "zh" }
	tk := ticketOf(t, "t-face", "FT", "M|Menu|13.00|1|50.00|50.00|5.00|45.00", "A|Água|23.00|1|2.00|2.00|0.00|2.00")
	tk.PaymentMethod, tk.PaymentLines = "MULTIBANCO", []billsync.PaymentLine{{Method: "MULTIBANCO", Amount: "47.00"}}
	ft := issueTicket(t, svc, tk)
	face := func(docID string) string {
		t.Helper()
		var p fiscalprint.Payload
		if err := json.Unmarshal([]byte(queryText(t, db, `SELECT payload_json FROM local_print_jobs WHERE invoice_id = ?`, docID)), &p); err != nil {
			t.Fatal(err)
		}
		return string(fiscalprint.RenderESCPOS(&p))
	}
	got := face(ft.DocumentID)
	if strings.Count(got, "Desconto") != 1 || !strings.Contains(got, "-5.00") || !strings.Contains(got, "50.00") || !strings.Contains(got, "47.00") {
		t.Fatalf("receipt %q", got)
	}
	if strings.Index(got, "50.00") > strings.Index(got, "-5.00") || strings.Index(got, "-5.00") > strings.Index(got, "47.00") {
		t.Fatalf("order must be list price, discount, paid: %q", got)
	}
	nc, err := credit(svc, "nc-face", ft.DocumentID, byQty("1"))
	if err != nil {
		t.Fatal(err)
	}
	if got := face(nc.DocumentID); !strings.Contains(got, "Desconto") || !strings.Contains(got, "45.00") {
		t.Fatalf("NC receipt %q", got)
	}
	snap, err := db.GetInvoiceEmailSnapshot(ft.DocumentID)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(snap)
	mail := string(raw)
	if !strings.Contains(mail, `"line_before_discount":"50.00"`) || !strings.Contains(mail, `"discount_amount":"5.00"`) || !strings.Contains(mail, `"line_gross":"45.00"`) {
		t.Fatalf("email %s", mail)
	}
}
