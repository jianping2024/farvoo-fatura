package service_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/billsync"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/saft"
	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

func annulReq(reqID, docID string) domain.AnnulRequest {
	return domain.AnnulRequest{RequestID: reqID, DocumentID: docID, OperatorID: "op-demo-cashier", Reason: "Venda não realizada", OriginalRecovered: true}
}

func annul(svc *service.FiscalService, reqID, docID string) (*domain.IssueResult, error) {
	return svc.AnnulIssued(context.Background(), annulReq(reqID, docID))
}

func correct(svc *service.FiscalService, reqID, docID, nif, name string) (*domain.IssueResult, error) {
	r := annulReq(reqID, docID)
	r.Reason = "NIF do cliente errado"
	return svc.CorrectSale(context.Background(), domain.CorrectSaleRequest{
		AnnulRequest: r, Buyer: domain.Buyer{NIF: nif, Name: name, Address: domain.Address{Detail: "Rua 2", City: "Porto", PostalCode: "4000-001"}}, StationID: "st-uat",
		FiscalTerminalID: domain.LoopbackFiscalTerminalID, FiscalTerminalLabel: "127.0.0.1",
	})
}

const (
	docState  = `SELECT document_status, IFNULL(status_reason,'') FROM invoices WHERE id = ?`
	signedRow = `SELECT invoice_no, atcud, hash, qr_content, gross_total, net_total, tax_payable, invoice_date, system_entry_date FROM invoices WHERE id = ?`
	soldLines = `SELECT group_concat(l) FROM (SELECT line_number||product_code||IFNULL(product_ean,'')||product_description||quantity||unit_price_gross||
		line_before_discount||discount_amount||unit_price_net||line_gross||line_net||line_tax||vat_rate||tax_code AS l FROM invoice_lines WHERE invoice_id = ? ORDER BY line_number)`
	paidRows = `SELECT group_concat(method||amount||IFNULL(tendered,'')||IFNULL(change_due,'')) FROM invoice_payments WHERE invoice_id = ?`
)

func mustEqual(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: got %q want %q", what, got, want)
	}
}

func TestAnnulSale(t *testing.T) {
	for _, docType := range []string{"FT", "FS", "FR"} {
		t.Run(docType, func(t *testing.T) {
			db, svc := seedService(t)
			inv, err := issueOrder(svc, manualOrder("s-1", docType))
			if err != nil {
				t.Fatal(err)
			}
			before := queryText(t, db, signedRow, inv.DocumentID)
			noReason := annulReq("a-0", inv.DocumentID)
			noReason.Reason = " "
			if _, err := svc.AnnulIssued(context.Background(), noReason); err == nil {
				t.Fatal("annulled without a reason")
			}
			withCustomer := annulReq("a-0", inv.DocumentID)
			withCustomer.OriginalRecovered = false
			_, err = svc.AnnulIssued(context.Background(), withCustomer)
			wantCode(t, err, refusal.OriginalNotRecovered)
			res, err := annul(svc, "a-1", inv.DocumentID)
			if err != nil || res.DocumentStatus != domain.WorkStatusAnnulled {
				t.Fatalf("%+v %v", res, err)
			}
			mustEqual(t, "state", queryText(t, db, docState, inv.DocumentID), "A|Venda não realizada")
			mustEqual(t, "signed content", queryText(t, db, signedRow, inv.DocumentID), before)
			mustEqual(t, "waiting copy", queryText(t, db, `SELECT job_status FROM local_print_jobs WHERE invoice_id = ?`, inv.DocumentID), "FAILED")
			if again, err := annul(svc, "a-1", inv.DocumentID); err != nil || !again.IdempotentHit {
				t.Fatalf("retry: %+v %v", again, err)
			}
			_, err = svc.ReprintDocument(context.Background(), inv.DocumentID, "op-demo-cashier", "st-uat")
			wantCode(t, err, service.ErrCodeReprintNotAllowed)
			_, err = credit(svc, "nc-1", inv.DocumentID)
			wantCode(t, err, service.ErrCodeCreditNotAllowed)
			_, err = correct(svc, "c-1", inv.DocumentID, "503504564", "Outra Lda")
			wantCode(t, err, service.ErrCodeAnnulNotAllowed)
			sum, err := svc.InvoiceRevenueSummary(store.InvoiceRevenueSummaryQuery{})
			if err != nil || sum.GrossNetSum != "0.00" || sum.InvoiceCount != 0 {
				t.Fatalf("revenue still counts it: %+v %v", sum, err)
			}
			if list, err := svc.ListInvoices(store.InvoiceListQuery{}); err != nil || list.Total != 1 || list.GrossTotalSum != "0.00" {
				t.Fatalf("list: %+v %v", list, err)
			}
			next, err := issueOrder(svc, manualOrder("s-2", docType))
			if err != nil || !strings.HasSuffix(next.InvoiceNo, "/2") {
				t.Fatalf("numbering after an annulment: %+v %v", next, err)
			}
		})
	}
}

func TestAnnulSaleRefusals(t *testing.T) {
	db, svc := seedService(t)
	inv, err := issueOrder(svc, manualOrder("s-1", "FT"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL.Exec(`UPDATE operators SET can_issue_nc = 0 WHERE id = 'op-demo-cashier'`); err != nil {
		t.Fatal(err)
	}
	_, err = annul(svc, "a-1", inv.DocumentID)
	wantCode(t, err, service.ErrCodeNotePermission)
	_, err = correct(svc, "c-1", inv.DocumentID, "503504564", "Certa Lda")
	wantCode(t, err, service.ErrCodeNotePermission)
	if _, err := db.SQL.Exec(`UPDATE operators SET can_issue_nc = 1 WHERE id = 'op-demo-cashier'`); err != nil {
		t.Fatal(err)
	}
	if _, err := credit(svc, "nc-1", inv.DocumentID, byAmount("1.00")); err != nil {
		t.Fatal(err)
	}
	_, err = annul(svc, "a-2", inv.DocumentID)
	wantCode(t, err, service.ErrCodeAnnulHasNotes)
	_, err = correct(svc, "c-2", inv.DocumentID, "503504564", "Certa Lda")
	wantCode(t, err, service.ErrCodeAnnulHasNotes)
	mustEqual(t, "documents", queryText(t, db, `SELECT COUNT(*) FROM invoices`), "2")
}

func TestCorrectSaleReissuesTheSameSale(t *testing.T) {
	db, svc := seedService(t)
	order := manualOrder("s-1", "FT")
	order.PaymentMethod = "ACCOUNT"
	inv, err := issueOrder(svc, order)
	if err != nil {
		t.Fatal(err)
	}
	// The goods went out in an earlier month than today.
	if _, err := db.SQL.Exec(`UPDATE invoices SET invoice_date = '2026-01-15', system_entry_date = '2026-01-15T10:00:00' WHERE id = ?`, inv.DocumentID); err != nil {
		t.Fatal(err)
	}
	for i, amount := range []string{"5.00", "7.50"} {
		if _, err := receipt(svc, "rg-"+string(rune('1'+i)), inv.DocumentID, amount); err != nil {
			t.Fatal(err)
		}
	}
	_, err = correct(svc, "c-0", inv.DocumentID, "509442013", "Cliente Lda")
	wantCode(t, err, refusal.CorrectionNoChange)
	_, err = correct(svc, "c-0", inv.DocumentID, "111111111", "")
	wantCode(t, err, refusal.CustomerNIFInvalid)
	mustEqual(t, "untouched", queryText(t, db, docState, inv.DocumentID), "SIGNED|")

	signed := queryText(t, db, signedRow, inv.DocumentID)
	fixed, err := correct(svc, "c-1", inv.DocumentID, "503504564", "Certa Lda")
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "old state", queryText(t, db, docState, inv.DocumentID), "A|NIF do cliente errado")
	mustEqual(t, "old signed content", queryText(t, db, signedRow, inv.DocumentID), signed)
	mustEqual(t, "lines", queryText(t, db, soldLines, fixed.DocumentID), queryText(t, db, soldLines, inv.DocumentID))
	mustEqual(t, "payments", queryText(t, db, paidRows, fixed.DocumentID), queryText(t, db, paidRows, inv.DocumentID))
	mustEqual(t, "buyer", queryText(t, db, `SELECT customer_tax_id, company_name, address_detail FROM invoice_customer_snapshots WHERE invoice_id = ?`, fixed.DocumentID), "503504564|Certa Lda|Rua 2")
	mustEqual(t, "link", queryText(t, db, `SELECT document_type, document_status, replaces_invoice_id, supply_date, received_gross_total FROM invoices WHERE id = ?`, fixed.DocumentID),
		"FT|SIGNED|"+inv.DocumentID+"|2026-01-15|12.50")
	mustEqual(t, "receipts", queryText(t, db, `SELECT group_concat(s) FROM (SELECT i.document_status||':'||r.amount||':'||(r.original_invoice_id = ?) AS s
		FROM invoices i JOIN invoice_receipt_references r ON r.receipt_invoice_id = i.id ORDER BY i.sequence_number)`, fixed.DocumentID),
		"A:5.00:0,A:7.50:0,SIGNED:5.00:1,SIGNED:7.50:1")
	mustEqual(t, "drawer and text", queryText(t, db, `SELECT json_extract(payload_json,'$.compliance.replaced_invoice_no'), json_extract(payload_json,'$.compliance.supply_date')
		FROM local_print_jobs WHERE invoice_id = ?`, fixed.DocumentID), inv.InvoiceNo+"|2026-01-15")

	if again, err := correct(svc, "c-1", inv.DocumentID, "503504564", "Certa Lda"); err != nil || again.DocumentID != fixed.DocumentID || !again.IdempotentHit {
		t.Fatalf("retry: %+v %v", again, err)
	}
	_, err = correct(svc, "c-2", inv.DocumentID, "500697256", "")
	wantCode(t, err, service.ErrCodeAnnulNotAllowed)

	// Wrong again: the second correction still carries the first date of supply.
	last, err := correct(svc, "c-3", fixed.DocumentID, "500697256", "Final Lda")
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "supply date", queryText(t, db, `SELECT supply_date FROM invoices WHERE id = ?`, last.DocumentID), "2026-01-15")
	det, err := svc.GetInvoiceDetail(fixed.DocumentID)
	if err != nil || det.CanAnnul || det.ReplacesInvoiceNo != inv.InvoiceNo || det.ReplacedByNo != last.InvoiceNo || det.RemainingReceivableTotal != "" {
		t.Fatalf("detail: %+v %v", det, err)
	}
	snap, err := db.GetInvoiceEmailSnapshot(last.DocumentID)
	if err != nil || snap.OriginalInvoiceNo != fixed.InvoiceNo || !strings.Contains(snap.CreditReason, "2026-01-15") {
		t.Fatalf("email: %+v %v", snap, err)
	}
	mustEqual(t, "chain", chainErrors(t, db), "0")
}

// chainErrors counts documents whose previous_hash is not the hash before it in the series.
func chainErrors(t *testing.T, db *store.DB) string {
	return queryText(t, db, `SELECT COUNT(*) FROM invoices i WHERE IFNULL(i.previous_hash,'') <>
		IFNULL((SELECT hash FROM invoices p WHERE p.series_id = i.series_id AND p.sequence_number = i.sequence_number - 1), '')`)
}

// A failure half way leaves the old invoice valid.
func TestCorrectSaleIsAllOrNothing(t *testing.T) {
	db, svc := seedService(t)
	order := manualOrder("s-1", "FT")
	order.PaymentMethod = "ACCOUNT"
	inv, err := issueOrder(svc, order)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := receipt(svc, "rg-1", inv.DocumentID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL.Exec(`UPDATE series SET status = 'RETIRED' WHERE document_type = 'RG'`); err != nil {
		t.Fatal(err)
	}
	const all = `SELECT (SELECT group_concat(id||document_status||print_status||received_gross_total) FROM invoices), (SELECT group_concat(last_number||last_hash) FROM series),
		(SELECT group_concat(job_status) FROM local_print_jobs), (SELECT COUNT(*) FROM idempotency_keys)`
	before := queryText(t, db, all)
	_, err = correct(svc, "c-1", inv.DocumentID, "503504564", "Certa Lda")
	wantCode(t, err, service.ErrCodeSeriesMissing)
	mustEqual(t, "database", queryText(t, db, all), before)
}

func TestAnnulAndCorrectKeepSourceLinks(t *testing.T) {
	db, svc := seedService(t)
	status := func(id string) string {
		return queryText(t, db, `SELECT document_status FROM invoices WHERE id = ?`, id)
	}
	pf, err := issueOrder(svc, manualOrder("pf-1", "PF"))
	if err != nil {
		t.Fatal(err)
	}
	svc.SetTransportClient(&captureTransport{})
	if err := svc.UpsertATCredentials("store-demo-001", "517535009/1", "pw"); err != nil {
		t.Fatal(err)
	}
	delivery, err := svc.IssueDeliveryNote(context.Background(), grRequest("gr-1"))
	if err != nil {
		t.Fatal(err)
	}
	gr := delivery.DocumentID
	order := manualOrder("s-1", "FT")
	order.ProformaID, order.DeliveryNoteIDs = pf.DocumentID, []string{gr}
	inv, err := issueOrder(svc, order)
	if err != nil {
		t.Fatal(err)
	}
	fixed, err := correct(svc, "c-1", inv.DocumentID, "503504564", "Certa Lda")
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "after correcting", status(pf.DocumentID)+status(gr), "FF")
	for _, id := range []string{pf.DocumentID, gr} {
		det, err := svc.GetInvoiceDetail(id)
		if err != nil || strings.Join(det.LinkedSaleInvoiceNos, ",") != fixed.InvoiceNo {
			t.Fatalf("%s invoiced by %v, want only %s (%v)", det.InvoiceNo, det.LinkedSaleInvoiceNos, fixed.InvoiceNo, err)
		}
	}
	if _, err := annul(svc, "a-1", fixed.DocumentID); err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "after annulling", status(pf.DocumentID)+status(gr), "NN")
}

func TestRestaurantTicketAfterCorrection(t *testing.T) {
	db, svc := seedService(t)
	tk := ticketOf(t, "t-1", "FT", "M|Menu|13.00|2|11.00|22.00|2.00|20.00")
	tk.CustomerNIF = "509442013"
	inv := issueTicket(t, svc, tk)
	fixed, err := correct(svc, "c-1", inv.DocumentID, "503504564", "Certa Lda")
	if err != nil {
		t.Fatal(err)
	}
	if again := issueTicket(t, svc, tk); again.DocumentID != fixed.DocumentID {
		t.Fatalf("resent ticket returned %s, want %s", again.InvoiceNo, fixed.InvoiceNo)
	}
	raw, _ := json.Marshal(map[string]string{"reprint_document_id": inv.DocumentID})
	if re, err := svc.ProcessBillSyncJob(context.Background(), billsync.CloudJob{ID: "re", Payload: raw}); err != nil || re.DocumentID != fixed.DocumentID {
		t.Fatalf("reprint of the old number: %+v %v", re, err)
	}
	if _, err := annul(svc, "a-1", fixed.DocumentID); err != nil {
		t.Fatal(err)
	}
	// Annulled and not replaced: a late resend must not issue a new invoice by itself.
	if again := issueTicket(t, svc, tk); again.DocumentID != fixed.DocumentID {
		t.Fatalf("resend after annulment returned %s", again.InvoiceNo)
	}
	mustEqual(t, "documents", queryText(t, db, `SELECT COUNT(*) FROM invoices`), "2")
}

// SAF-T: annulled documents are listed with status A and reason, and left out of every total.
// SAFT_XSD_FIXTURE_OUT writes the file for scripts/fiscal-saft-xsd-check.sh.
func TestSAFTWithAnnulledAndCorrected(t *testing.T) {
	db, svc := seedService(t)
	order := manualOrder("s-1", "FT")
	order.PaymentMethod = "ACCOUNT"
	order.Lines = append(order.Lines, order.Lines[0])
	order.Lines[1].VATRatePercent, order.Lines[1].TaxExemptionCode = "0", "M07"
	inv, err := issueOrder(svc, order)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := receipt(svc, "rg-1", inv.DocumentID, "5.00"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL.Exec(`UPDATE invoices SET invoice_date = '2026-01-15' WHERE id = ? OR document_type = 'RG'`, inv.DocumentID); err != nil {
		t.Fatal(err)
	}
	if _, err := correct(svc, "c-1", inv.DocumentID, "503504564", "Certa Lda"); err != nil {
		t.Fatal(err)
	}
	gone, err := issueOrder(svc, manualOrder("s-2", "FS"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := annul(svc, "a-1", gone.DocumentID); err != nil {
		t.Fatal(err)
	}
	taxpayer, err := db.GetTaxpayerSettings("store-demo-001")
	if err != nil {
		t.Fatal(err)
	}
	invoices, err := db.LoadSAFTInvoicesForPeriod("store-demo-001", "2000-01-01", "2999-12-31")
	if err != nil {
		t.Fatal(err)
	}
	payments, err := db.LoadSAFTPaymentsForPeriod("store-demo-001", "2000-01-01", "2999-12-31")
	if err != nil {
		t.Fatal(err)
	}
	built, err := saft.Build(saft.BuildInput{Taxpayer: taxpayer, StartDate: "2026-01-01", EndDate: "2026-12-31",
		CreatedDate: time.Now().Format("2006-01-02"), Invoices: invoices, Payments: payments})
	if err != nil || built.ValidationStatus != "VALID" {
		t.Fatalf("%+v %v", built, err)
	}
	if out := os.Getenv("SAFT_XSD_FIXTURE_OUT"); out != "" {
		if err := os.WriteFile(out, built.XMLBytes, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustEqual(t, "total", built.TotalGross, "40.00")
	x := string(built.XMLBytes)
	for part, n := range map[string]int{
		"<InvoiceStatus>A</InvoiceStatus>": 2, "<InvoiceStatus>N</InvoiceStatus>": 1,
		"<PaymentStatus>A</PaymentStatus>": 1, "<PaymentStatus>N</PaymentStatus>": 1,
		"<Reason>NIF do cliente errado</Reason>": 2, "<TaxPointDate>2026-01-15</TaxPointDate>": 4,
		"<OriginatingON>" + inv.InvoiceNo + "</OriginatingON><OrderDate>2026-01-15</OrderDate>": 1,
		"<PaymentDate>2026-01-15</PaymentDate>":                                                 3, // both receipts, and the new invoice
		"<TaxExemptionCode>M07</TaxExemptionCode>":                                              2,
		"<TotalCredit>5.00</TotalCredit>":                                                       1,
	} {
		if got := strings.Count(x, part); got != n {
			t.Errorf("%s: %d times, want %d", part, got, n)
		}
	}
}
