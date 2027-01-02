package service_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/catalog"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

const (
	demoStore = "store-demo-001"
	demoPIN   = "482915"
)

// seriesFixture is seedService with a counting AT, credentials, a PIN and a recovery series "R<type>1" for
// every document type.
func seriesFixture(t *testing.T) (*store.DB, *service.FiscalService, *countingAT, *captureTransport) {
	t.Helper()
	fake, moves := &countingAT{}, &captureTransport{}
	db, svc := seedServiceAT(t, fake)
	svc.SetTransportClient(moves)
	if err := svc.UpsertATCredentials(demoStore, "517535009/1", "pw"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetOperatorPIN(demoStore, "op-demo-cashier", demoPIN, false); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertActiveSeries(demoStore, "CM", "CM2026DEMO01", "CMVAL1234", 2026); err != nil {
		t.Fatal(err)
	}
	for _, dt := range []string{"FT", "FS", "FR", "NC", "ND", "RG", "PF", "CM", "GR", "GT"} {
		if _, err := svc.RegisterSeries(context.Background(), service.SeriesRegisterRequest{
			SeriesCode: "R" + dt + "1", DocumentType: dt, Purpose: store.SeriesRecovery, FiscalYear: 2026}); err != nil {
			t.Fatal(dt, err)
		}
	}
	return db, svc, fake, moves
}

func closeSeries(svc *service.FiscalService, code string, last int64) (*service.SeriesCloseResult, error) {
	return svc.CloseSeries(context.Background(), service.SeriesCloseRequest{
		SeriesCode: code, Reason: "Base de dados reposta", OperatorID: "op-demo-cashier", PIN: demoPIN, ClientIP: "127.0.0.1", LastNumber: last})
}

func manual(series, number, date string) *domain.Recovery {
	return &domain.Recovery{Source: "M", Series: series, Number: number, Date: date}
}

func recovered(reqID, docType string, rec *domain.Recovery) catalog.ManualIssueInput {
	in := manualOrder(reqID, docType)
	in.Recovery = rec
	return in
}

func TestCloseSeriesAndReplaceIt(t *testing.T) {
	db, svc, fake, _ := seriesFixture(t)
	first, err := issueOrder(svc, manualOrder("s-1", "FT"))
	if err != nil {
		t.Fatal(err)
	}
	before := queryText(t, db, signedRow, first.DocumentID)

	if _, err := svc.CloseSeries(context.Background(), service.SeriesCloseRequest{SeriesCode: "FT2026DEMO01", Reason: "x",
		OperatorID: "op-demo-cashier", PIN: "000001"}); !errors.Is(err, store.ErrPINMismatch) {
		t.Fatalf("wrong PIN: %v", err)
	}
	if _, err := svc.CloseSeries(context.Background(), service.SeriesCloseRequest{SeriesCode: "FT2026DEMO01", Reason: " ",
		OperatorID: "op-demo-cashier", PIN: demoPIN}); err == nil {
		t.Fatal("closed without a reason")
	}
	_, err = closeSeries(svc, "NOPE", 0)
	wantCode(t, err, service.ErrCodeSeriesMissing)

	res, err := closeSeries(svc, "FT2026DEMO01", 0)
	if err != nil || res.AT != service.SeriesATTold || res.Series.ClosedLastNumber != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if len(fake.closed) != 1 || fake.closed[0].LastNumber != 1 || fake.closed[0].DocumentType != "FT" || fake.closed[0].ValidationCode != "CSDF7T5H" {
		t.Fatalf("AT got %+v", fake.closed)
	}
	mustEqual(t, "documents kept", queryText(t, db, signedRow, first.DocumentID), before)
	mustEqual(t, "audit", queryText(t, db, `SELECT COUNT(*) FROM audit_log WHERE action = 'SERIES_CLOSE'`), "1")

	// Nothing more in it, and its code is spent.
	_, err = issueOrder(svc, manualOrder("s-2", "FT"))
	wantCode(t, err, service.ErrCodeSeriesMissing)
	reg := service.SeriesRegisterRequest{SeriesCode: "FT2026DEMO01", DocumentType: "FT", FiscalYear: 2026}
	calls := fake.calls
	_, err = svc.RegisterSeries(context.Background(), reg)
	wantCode(t, err, service.ErrCodeSeriesCodeTaken)
	if fake.calls != calls {
		t.Fatal("AT was asked for a code that cannot be used")
	}
	reg.SeriesCode = "FT2026B"
	if _, err := svc.RegisterSeries(context.Background(), reg); err != nil {
		t.Fatal(err)
	}
	next, err := issueOrder(svc, manualOrder("s-2", "FT"))
	if err != nil || next.InvoiceNo != "FT FT2026B/1" {
		t.Fatalf("%+v %v", next, err)
	}
	// The other way round: documents of the closed series are still corrected and annulled.
	if _, err := annul(svc, "a-1", first.DocumentID); err != nil {
		t.Fatalf("annul in a closed series: %v", err)
	}
	// Closing again changes nothing and does not tell AT twice.
	if res, err := closeSeries(svc, "FT2026DEMO01", 0); err != nil || res.AT != service.SeriesATTold || len(fake.closed) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestCloseSeriesWhenATFailsOrIsNotNeeded(t *testing.T) {
	db, svc, fake, _ := seriesFixture(t)
	if _, err := issueOrder(svc, manualOrder("s-1", "FT")); err != nil {
		t.Fatal(err)
	}
	// Restored from an old copy: the paper says 7.
	fake.closeErr = errors.New("AT down")
	res, err := closeSeries(svc, "FT2026DEMO01", 7)
	if err != nil || res.AT != service.SeriesATFailed || res.ATError != "AT down" || !res.Series.Closed() {
		t.Fatalf("%+v %v", res, err)
	}
	fake.closeErr = nil
	res, err = closeSeries(svc, "FT2026DEMO01", 0)
	if err != nil || res.AT != service.SeriesATTold || fake.closed[1].LastNumber != 7 {
		t.Fatalf("retry: %+v %v %+v", res, err, fake.closed)
	}
	if queryText(t, db, `SELECT at_closed_at IS NOT NULL FROM series WHERE series_code = 'FT2026DEMO01'`) != "1" {
		t.Fatal("AT's answer not stored")
	}
	if _, err := issueOrder(svc, manualOrder("s-2", "FS")); err != nil {
		t.Fatal(err)
	}
	if _, err := issueOrder(svc, manualOrder("s-3", "FS")); err != nil {
		t.Fatal(err)
	}
	_, err = closeSeries(svc, "FS2026DEMO01", 1)
	wantCode(t, err, refusal.SeriesLastInvalid)
	// Unused: annulled at AT while it still takes that, otherwise only closed here.
	calls := len(fake.closed)
	if res, err = closeSeries(svc, "FR2026DEMO01", 0); err != nil || res.AT != service.SeriesATTold || fake.closed[calls].LastNumber != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := db.SQL.Exec(`UPDATE series SET registered_at = '2026-01-02T10:00:00Z' WHERE series_code = 'NC2026DEMO01'`); err != nil {
		t.Fatal(err)
	}
	if res, err = closeSeries(svc, "NC2026DEMO01", 0); err != nil || res.AT != service.SeriesATNotNeeded || len(fake.closed) != calls+1 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestRecoveryRefusals(t *testing.T) {
	db, svc, _, _ := seriesFixture(t)
	today := time.Now()
	inDB, err := issueOrder(svc, manualOrder("s-1", "FT"))
	if err != nil {
		t.Fatal(err)
	}
	try := func(rec *domain.Recovery, code string) {
		t.Helper()
		_, err := issueOrder(svc, recovered("r-x", "FT", rec))
		wantCode(t, err, code)
	}
	try(manual("abc", "1", today.AddDate(0, 0, 2).Format(time.DateOnly)), refusal.RecoveryDateInvalid)
	try(manual("abc", "1", "2026-02-30"), refusal.RecoveryDateInvalid)
	try(manual("abc", "000", "2026-02-20"), refusal.RecoveredFromInvalid)
	try(manual("a/c", "1", "2026-02-20"), refusal.RecoveredFromInvalid)
	try(&domain.Recovery{Source: "D", Series: "abc", Number: "1", Date: "2026-02-20"}, refusal.RecoveredFromInvalid)
	try(&domain.Recovery{Source: "D", TypeCode: "FT", Series: "FT2026DEMO01", Number: "1", Date: "2026-02-20"}, refusal.RecoveryNotLost)

	one, err := issueOrder(svc, recovered("r-1", "FT", manual("abc", "00001", "2026-02-20")))
	if err != nil {
		t.Fatal(err)
	}
	// The same paper written another way is the same paper; a retry is not a second one.
	try(manual("ABC", "1", "2026-02-20"), refusal.RecoveryDuplicate)
	again, err := issueOrder(svc, recovered("r-1", "FT", manual("abc", "00001", "2026-02-20")))
	if err != nil || !again.IdempotentHit || again.DocumentID != one.DocumentID {
		t.Fatalf("%+v %v", again, err)
	}
	if _, err := issueOrder(svc, recovered("r-1", "FT", manual("abc", "00002", "2026-02-20"))); !isConflict(err) {
		t.Fatalf("request reused for another original: %v", err)
	}
	// A typo: annul, then recover the same paper again.
	if _, err := annul(svc, "a-1", one.DocumentID); err != nil {
		t.Fatal(err)
	}
	two, err := issueOrder(svc, recovered("r-2", "FT", manual("abc", "00001", "2026-02-20")))
	if err != nil || two.InvoiceNo != "FT RFT1/2" {
		t.Fatalf("%+v %v", two, err)
	}
	// Everyday numbering is untouched.
	next, err := issueOrder(svc, manualOrder("s-2", "FT"))
	if err != nil || next.InvoiceNo != "FT FT2026DEMO01/2" || inDB.InvoiceNo != "FT FT2026DEMO01/1" {
		t.Fatalf("%+v %v", next, err)
	}
	if _, err := closeSeries(svc, "RFT1", 0); err != nil {
		t.Fatal(err)
	}
	try(manual("abc", "9", "2026-02-20"), refusal.RecoverySeriesMissing)
	if _, err := db.SQL.Exec(`UPDATE operators SET can_issue_nc = 0 WHERE id = 'op-demo-cashier'`); err != nil {
		t.Fatal(err)
	}
	try(manual("abc", "9", "2026-02-20"), service.ErrCodeNotePermission)
}

// Every document type is recovered once: date, signature chain, paper, SAF-T. The export is checked
// against AT's schema by scripts/fiscal-saft-xsd-check.sh.
func TestRecoverEveryDocumentType(t *testing.T) {
	db, svc, _, moves := seriesFixture(t)
	docs := map[string]string{}
	for i, dt := range []string{"FT", "FS", "FR", "PF", "CM", "GR", "GT"} {
		in := recovered("r-"+dt, dt, manual("abc", "0000"+string(rune('1'+i)), "2026-02-20"))
		in.MovementStartAt = "2026-02-20T10:00:00Z" // long past: a recovered movement is not refused
		if dt == "FT" {
			in.PaymentMethod = "ACCOUNT"
		}
		if dt == "GR" {
			in.Recovery = &domain.Recovery{Source: "D", TypeCode: "GR", Series: "2025A", Number: "00099", Date: "2026-02-20", ATDocCode: "5552223331"}
		}
		if dt == "GT" {
			in.MovementPurpose = "customer"
		}
		res, err := issueOrder(svc, in)
		if err != nil {
			t.Fatal(dt, err)
		}
		docs[dt] = res.DocumentID
	}
	base := domain.CreditNoteRequest{RequestID: "r-NC", OriginalInvoiceID: docs["FT"], OperatorID: "op-demo-cashier", StationID: "st-uat",
		FiscalTerminalID: domain.LoopbackFiscalTerminalID, FiscalTerminalLabel: "127.0.0.1", Reason: "Devolução",
		Lines: []domain.CreditLineRequest{byQty("1")}, Recovery: manual("nn", "3", "2026-02-21")}
	nd, err := svc.IssueDebitNote(context.Background(), domain.DebitNoteRequest{RequestID: "r-ND", OriginalInvoiceID: docs["FR"], OperatorID: "op-demo-cashier",
		StationID: "st-uat", FiscalTerminalID: domain.LoopbackFiscalTerminalID, FiscalTerminalLabel: "127.0.0.1", Reason: "Juros",
		Lines: []domain.CreditLineRequest{byQty("1")}, Recovery: manual("dd", "4", "2026-02-21")})
	if err != nil {
		t.Fatal(err)
	}
	docs["ND"] = nd.DocumentID
	nc, err := svc.IssueCreditNote(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	docs["NC"] = nc.DocumentID
	rg, err := svc.IssueReceipt(context.Background(), domain.ReceiptRequest{RequestID: "r-RG", OriginalInvoiceID: docs["FT"], OperatorID: "op-demo-cashier",
		StationID: "st-uat", FiscalTerminalID: domain.LoopbackFiscalTerminalID, FiscalTerminalLabel: "127.0.0.1", Amount: "2.00",
		PaymentMethod: domain.PaymentCash, Recovery: manual("rr", "5", "2026-02-22")})
	if err != nil {
		t.Fatal(err)
	}
	docs["RG"] = rg.DocumentID
	if len(moves.docs) != 0 {
		t.Fatalf("AT was told of a recovered movement: %+v", moves.docs)
	}
	mustEqual(t, "days", queryText(t, db, `SELECT group_concat(DISTINCT invoice_date) FROM (SELECT invoice_date FROM invoices ORDER BY invoice_date)`), "2026-02-20,2026-02-21,2026-02-22")
	mustEqual(t, "AT code kept", queryText(t, db, `SELECT at_transport_doc_code FROM invoices WHERE id = ?`, docs["GR"]), "5552223331")
	mustEqual(t, "audit", queryText(t, db, `SELECT COUNT(*) FROM audit_log WHERE action = 'DOCUMENT_RECOVER'`), "10")
	if rep, err := svc.VerifySeriesIntegrity(false, false, "op-demo-cashier"); err != nil || !rep.OK {
		t.Fatalf("hash chain: %+v %v", rep, err)
	}
	for dt, want := range map[string]string{"FT": "FTM abc/00001", "GR": "GRD GR 2025A/00099", "NC": "NCM nn/3", "RG": "RGM rr/5"} {
		mustEqual(t, dt+" on paper", queryText(t, db, `SELECT json_extract(payload_json, '$.compliance.recovered_from') FROM local_print_jobs WHERE invoice_id = ?`, docs[dt]), want)
		det, err := svc.GetInvoiceDetail(docs[dt])
		if err != nil {
			t.Fatal(err)
		}
		mustEqual(t, dt+" detail", det.RecoveredFrom, want)
	}
	mail, err := db.GetInvoiceEmailSnapshot(docs["FT"])
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "mention in the e-mailed copy", mail.CreditReason, "Cópia do documento original - FTM abc/00001")
	// Annulling a recovered movement does not ask AT either.
	if _, err := svc.AnnulTransportNote(context.Background(), domain.AnnulTransportNoteRequest{
		RequestID: "a-gt", DocumentID: docs["GT"], OperatorID: "op-demo-cashier", Reason: "Engano"}); err != nil {
		t.Fatal(err)
	}
	if len(moves.docs) != 0 {
		t.Fatal("AT was told of an annulled recovered movement")
	}
	// An everyday note on a recovered invoice quotes the original number.
	base.RequestID, base.Recovery = "n-1", nil
	note, err := svc.IssueCreditNote(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	// The recovered documents and the everyday note may lie in different fiscal years: one export each.
	export := func(from, to string) string {
		t.Helper()
		out, err := svc.ExportSAFT(context.Background(), service.ExportSAFTInput{StartDate: from, EndDate: to, OperatorID: "op-demo-cashier"})
		if err != nil || out.ValidationStatus != "VALID" {
			t.Fatalf("%+v %v", out, err)
		}
		xml, err := os.ReadFile(out.FilePath)
		if err != nil {
			t.Fatal(err)
		}
		return string(xml)
	}
	const madeHere, fromOriginal = "<SourceBilling>P</SourceBilling>", "<SourceBilling>M</SourceBilling>"
	xml := export("2026-02-01", "2026-02-28")
	for _, want := range []string{"<HashControl>1-FTM abc/00001</HashControl>", "<HashControl>1-GRD GR 2025A/00099</HashControl>", "<HashControl>1-PFM abc/00004</HashControl>",
		fromOriginal, "<SourcePayment>M</SourcePayment>", "<Reference>abc/00001</Reference>", "<OriginatingON>abc/00001</OriginatingON>"} {
		if !strings.Contains(xml, want) {
			t.Errorf("SAF-T misses %s", want)
		}
	}
	if strings.Contains(xml, madeHere) {
		t.Error("a recovered document is marked as made here")
	}
	noteDay := queryText(t, db, `SELECT invoice_date FROM invoices WHERE id = ?`, note.DocumentID)
	everyday := export(noteDay, noteDay)
	if strings.Count(everyday, madeHere) != 1 || strings.Contains(everyday, fromOriginal) || !strings.Contains(everyday, "<Reference>abc/00001</Reference>") {
		t.Errorf("want the everyday note only, made here and quoting the original number: %s", everyday)
	}
	if to := os.Getenv("SAFT_XSD_FIXTURE_OUT"); to != "" {
		if err := os.WriteFile(to, []byte(xml), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
