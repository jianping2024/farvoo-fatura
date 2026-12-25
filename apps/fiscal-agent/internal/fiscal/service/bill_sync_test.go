package service_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/billsync"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// ticketOf builds a CASH ticket and its totals. Line fields: code|name|vat|qty|unit|before|discount|paid.
func ticketOf(t *testing.T, id, docType string, lines ...string) billsync.Ticket {
	t.Helper()
	tk := billsync.Ticket{
		ContractVersion: 2, RequestID: "req-" + id, TicketID: id, SourceSystem: "farvoo", SourceSaleID: "sale-1",
		TableDisplayName: "A-02", DocumentType: docType, PaymentMethod: "CASH",
	}
	var sum [3]int64
	for _, l := range lines {
		f := strings.Split(l, "|")
		tk.Lines = append(tk.Lines, billsync.TicketLine{ItemCode: f[0], Name: f[1], VATRate: f[2], Qty: f[3],
			UnitPriceGross: f[4], LineBeforeDiscount: f[5], DiscountAmount: f[6], LineGross: f[7]})
		for i := range sum {
			sum[i] += cents(t, f[5+i])
		}
	}
	tk.GrossBeforeDiscount, tk.DiscountTotal, tk.GrossTotal = euros(sum[0]), euros(sum[1]), euros(sum[2])
	tk.PaymentLines = []billsync.PaymentLine{{Method: "CASH", Amount: tk.GrossTotal}}
	return tk
}

func cents(t *testing.T, s string) int64 {
	t.Helper()
	var e, c int64
	if _, err := fmt.Sscanf(s, "%d.%02d", &e, &c); err != nil {
		t.Fatalf("%q: %v", s, err)
	}
	return e*100 + c
}

func euros(c int64) string { return fmt.Sprintf("%d.%02d", c/100, c%100) }

func issueTicket(t *testing.T, svc *service.FiscalService, tk billsync.Ticket) *domain.IssueResult {
	t.Helper()
	res, err := svc.ProcessBillSyncJob(context.Background(), jobOf(t, tk))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func queryText(t *testing.T, db *store.DB, q string, args ...any) string {
	t.Helper()
	rows, err := db.SQL.Query(q, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		cols, _ := rows.Columns()
		vals, ptrs := make([]string, len(cols)), make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		out = append(out, strings.Join(vals, "|"))
	}
	return strings.Join(out, "\n")
}

const invoiceMoney = `SELECT gross_total, net_total, tax_payable FROM invoices WHERE id = ?`
const lineMoney = `SELECT quantity, unit_price_gross, line_before_discount, discount_amount, line_gross, line_net, line_tax, vat_rate
	FROM invoice_lines WHERE invoice_id = ? ORDER BY line_number`

// 6 / 13 / 23% on one ticket with 10% off; VAT is taken from what was paid.
func TestTicketDiscountedThreeRates(t *testing.T) {
	db, svc := seedService(t)
	res := issueTicket(t, svc, ticketOf(t, "t-disc", "FS",
		"P1|Pão|6.00|2|2.50|5.00|0.50|4.50",
		"P2|Bacalhau|13.00|1|50.00|50.00|5.00|45.00",
		"P3|Vinho|23.00|1|12.30|12.30|1.23|11.07"))
	if res.DocumentType != domain.DocumentFS || res.IdempotentHit {
		t.Fatalf("%+v", res)
	}
	// By hand: 4.50/1.06=4.25, 45/1.13=39.82, 11.07/1.23=9.00.
	if got, want := queryText(t, db, invoiceMoney, res.DocumentID), "60.57|53.07|7.50"; got != want {
		t.Fatalf("invoice %s want %s", got, want)
	}
	want := "2.00|2.50|5.00|0.50|4.50|4.25|0.25|0.06\n1.00|50.00|50.00|5.00|45.00|39.82|5.18|0.13\n1.00|12.30|12.30|1.23|11.07|9.00|2.07|0.23"
	if got := queryText(t, db, lineMoney, res.DocumentID); got != want {
		t.Fatalf("lines\n%s\nwant\n%s", got, want)
	}
	if got := queryText(t, db, `SELECT scope_type, scope_id, source_sale_id FROM invoices WHERE id = ?`, res.DocumentID); got != "ticket|t-disc|sale-1" {
		t.Fatalf("scope %s", got)
	}
	if got := queryText(t, db, `SELECT unit_price_gross FROM fiscal_products WHERE product_code = 'P2'`); got != "50.00" {
		t.Fatalf("catalogue price %s, want the list price", got)
	}
}

// Three seats share one €10.00 dish: three tickets, three invoices, €10.00 in all.
func TestTicketThreeSeatsShareOneDish(t *testing.T) {
	db, svc := seedService(t)
	for i, paid := range []string{"3.34", "3.33", "3.33"} {
		issueTicket(t, svc, ticketOf(t, fmt.Sprintf("seat-%d", i), "FS", "D1|Prato|13.00|0.3333|10.00|"+paid+"|0.00|"+paid))
	}
	if got := queryText(t, db, `SELECT quantity, line_gross FROM invoice_lines ORDER BY line_gross DESC`); got != "0.3333|3.34\n0.3333|3.33\n0.3333|3.33" {
		t.Fatalf("lines %s", got)
	}
	if got := queryText(t, db, `SELECT COUNT(DISTINCT invoice_no) FROM invoices WHERE source_sale_id = 'sale-1'`); got != "3" {
		t.Fatalf("invoices %s", got)
	}
}

// The FS limit looks at the paid total, not at the list price.
func TestTicketFSLimitUsesPaidTotal(t *testing.T) {
	_, svc := seedService(t)
	for _, c := range []struct {
		id, line string
		want     domain.DocumentType
	}{
		{"at-limit", "M|Menu|13.00|1|110.00|110.00|10.00|100.00", domain.DocumentFS},
		{"above-limit", "M|Menu|13.00|1|110.00|110.00|9.99|100.01", domain.DocumentFT},
	} {
		if res := issueTicket(t, svc, ticketOf(t, c.id, "FS", c.line)); res.DocumentType != c.want {
			t.Errorf("%s: %s, want %s", c.id, res.DocumentType, c.want)
		}
	}
}

// Resending never signs twice: not with another NIF, other content, or after a full credit.
func TestTicketResendReturnsOriginal(t *testing.T) {
	db, svc := seedService(t)
	tk := ticketOf(t, "t-again", "FT", "M|Menu|13.00|1|20.00|20.00|2.00|18.00")
	first := issueTicket(t, svc, tk)
	check := func(step string, tk billsync.Ticket) {
		t.Helper()
		res := issueTicket(t, svc, tk)
		if !res.IdempotentHit || res.DocumentID != first.DocumentID || res.InvoiceNo != first.InvoiceNo {
			t.Fatalf("%s: got %+v want %s", step, res, first.InvoiceNo)
		}
	}
	check("same", tk)
	other := tk
	other.RequestID, other.CustomerNIF, other.CustomerName = "req-2", "509442013", "Cliente Lda"
	check("new NIF", other)
	other.Lines = []billsync.TicketLine{{Name: "broken"}}
	check("content is not checked again", other)
	if _, err := svc.IssueCreditNote(context.Background(), domain.CreditNoteRequest{
		RequestID: "nc-all", OriginalInvoiceID: first.DocumentID, OperatorID: "op-demo-cashier", StationID: "st-uat",
		FiscalTerminalID: domain.LoopbackFiscalTerminalID, FiscalTerminalLabel: "127.0.0.1", Reason: "Devolução", CreditFull: true,
	}); err != nil {
		t.Fatal(err)
	}
	check("after full credit", tk)
	if got := queryText(t, db, `SELECT COUNT(*) FROM invoices WHERE document_type = 'FT'`); got != "1" {
		t.Fatalf("%s FT signed", got)
	}
}

// The database itself refuses a second sale for a ticket, whatever the code above it does.
func TestTicketUniqueInDatabase(t *testing.T) {
	db, svc := seedService(t)
	res := issueTicket(t, svc, ticketOf(t, "t-uniq", "FS", "M|Menu|13.00|1|20.00|20.00|0.00|20.00"))
	other := issueTicket(t, svc, ticketOf(t, "t-other", "FS", "M|Menu|13.00|1|20.00|20.00|0.00|20.00"))
	if _, err := db.SQL.Exec(`UPDATE invoices SET scope_id = 't-uniq' WHERE id = ?`, other.DocumentID); err == nil || !strings.Contains(err.Error(), "UNIQUE") {
		t.Fatalf("second sale for %s accepted: %v", res.InvoiceNo, err)
	}
}

// A refused ticket leaves no document, number or product; the corrected resend is issued.
func TestTicketRefusedLeavesNothing(t *testing.T) {
	db, svc := seedService(t)
	const state = `SELECT (SELECT COUNT(*) FROM invoices), (SELECT COUNT(*) FROM fiscal_products),
		(SELECT COUNT(*) FROM idempotency_keys), (SELECT SUM(last_number) FROM series)`
	before := queryText(t, db, state)
	good := ticketOf(t, "t-fix", "FS", "N1|Novo prato|13.00|1|20.00|20.00|0.00|20.00")
	bad := good
	bad.Lines = append([]billsync.TicketLine(nil), good.Lines...)
	bad.Lines[0].ItemCode = ""
	if _, err := svc.ProcessBillSyncJob(context.Background(), jobOf(t, bad)); billsync.AsIngestError(err) == nil || billsync.AsIngestError(err).Code != "empty_item_code" {
		t.Fatalf("got %v", err)
	}
	if _, err := db.SQL.Exec(`UPDATE series SET status = 'CLOSED' WHERE document_type = 'FS'`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ProcessBillSyncJob(context.Background(), jobOf(t, good)); billsync.AsIngestError(err) == nil || billsync.AsIngestError(err).Code != "series_missing" {
		t.Fatalf("got %v", err)
	}
	if got := queryText(t, db, state); got != before {
		t.Fatalf("refused ticket left something: %s, was %s", got, before)
	}
	if _, err := db.SQL.Exec(`UPDATE series SET status = 'ACTIVE' WHERE document_type = 'FS'`); err != nil {
		t.Fatal(err)
	}
	if res := issueTicket(t, svc, good); res.IdempotentHit {
		t.Fatal("corrected ticket must be issued")
	}
}

func TestTicketNeedsDefaultStation(t *testing.T) {
	db, svc := seedService(t)
	if err := db.SetLocalDefaultStation("store-demo-001", ""); err != nil {
		t.Fatal(err)
	}
	_, err := svc.ProcessBillSyncJob(context.Background(), jobOf(t, ticketOf(t, "t-st", "FS", "M|Menu|13.00|1|20.00|20.00|0.00|20.00")))
	if ie := billsync.AsIngestError(err); ie == nil || ie.Code != "station_required" {
		t.Fatalf("got %v", err)
	}
}

// Cloud round trip: pending → issue / refuse / reprint → ack carries the document or the reason.
func TestPullerAcksTicketRefusalAndReprint(t *testing.T) {
	db, svc := seedService(t)
	good := ticketOf(t, "t-pull", "FS", "M|Menu|13.00|1|20.00|20.00|2.00|18.00")
	bad := good
	bad.TicketID, bad.GrossTotal = "t-bad", "18.01"
	jobs := []billsync.CloudJob{{ID: "j-good", Payload: jobOf(t, good).Payload}, {ID: "j-bad", Payload: jobOf(t, bad).Payload}}
	acks := map[string]map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]any{"jobs": jobs})
			return
		}
		raw, _ := io.ReadAll(r.Body)
		body := map[string]string{}
		_ = json.Unmarshal(raw, &body)
		acks[strings.Split(r.URL.Path, "/")[4]] = body
	}))
	defer srv.Close()
	p := &billsync.Puller{APIBase: srv.URL, JWT: "test", ProcessJob: svc.ProcessBillSyncJob}
	if n, err := p.PullAndIngest(context.Background()); err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	ok := acks["j-good"]
	if ok["status"] != "succeeded" || ok["document_id"] == "" || !strings.HasPrefix(ok["invoice_no"], "FS ") {
		t.Fatalf("good ack %v", ok)
	}
	if ko := acks["j-bad"]; ko["status"] != "failed" || ko["error_code"] != "validation_failed" || !strings.Contains(ko["error_message"], "18.01") {
		t.Fatalf("bad ack %v", ko)
	}

	jobs = []billsync.CloudJob{{ID: "j-re", Payload: json.RawMessage(`{"reprint_document_id":"` + ok["document_id"] + `"}`)}}
	if _, err := p.PullAndIngest(context.Background()); err != nil {
		t.Fatal(err)
	}
	if re := acks["j-re"]; re["status"] != "succeeded" || re["invoice_no"] != ok["invoice_no"] {
		t.Fatalf("reprint ack %v", re)
	}
	if got := queryText(t, db, `SELECT (SELECT COUNT(*) FROM invoices), (SELECT COUNT(*) FROM local_print_jobs WHERE print_purpose = 'REPRINT')`); got != "1|1" {
		t.Fatalf("invoices|reprints %s", got)
	}
}
