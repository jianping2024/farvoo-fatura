package service_test

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/billsync"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/store"
	"farvoo-fiscal-agent/internal/fiscal/techreport"
)

var reportKey = func() ed25519.PrivateKey {
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		panic(err)
	}
	techreport.ProducerKey = pub
	return key
}()

// report is what the producer sends back for what the store exported.
func (p *pc) report() []byte {
	p.t.Helper()
	a, err := p.svc.Anomaly()
	if err != nil {
		p.t.Fatal(err)
	}
	raw, err := json.Marshal(a) // through a file, as in real life
	if err != nil {
		p.t.Fatal(err)
	}
	r := &techreport.Report{Number: "RT-1", Technician: "Técnico", Cause: "Edição direta <SQL> & \"outro\"", Conclusion: "Sem impacto"}
	if err := json.Unmarshal(raw, &r.Anomaly); err != nil {
		p.t.Fatal(err)
	}
	return sign(p.t, r)
}

func sign(t *testing.T, r *techreport.Report) []byte {
	t.Helper()
	file, err := techreport.Sign(r, reportKey)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func (p *pc) imports(file []byte, want string) {
	p.t.Helper()
	err := p.svc.ImportReport(file, "op-demo-cashier")
	if want == "" {
		if err != nil {
			p.t.Fatal(err)
		}
		return
	}
	if r := refusal.As(err); r == nil || r.Code != want {
		p.t.Fatalf("import: %v, want %s", err, want)
	}
}

func (p *pc) restart() { p.stop(); p.start() }

func refusedWith(t *testing.T, name, code string, err error) {
	t.Helper()
	if r := refusal.As(err); r == nil || r.Code != code {
		t.Errorf("%s: %v, want %s", name, err, code)
	}
}

// alter changes the database behind the program's back while it runs.
func (p *pc) alter(q string, args ...any) { p.exec(q, args...) }

func TestAlteredContentStopsUntilTheReport(t *testing.T) {
	p := newPC(t, 3)
	if _, err := p.svc.BackupFiscalDB("op-demo-cashier"); err != nil {
		t.Fatal(err)
	}
	p.offline(func() {
		p.exec(`UPDATE invoice_lines SET product_description = 'Outro' WHERE invoice_id = (SELECT id FROM invoices WHERE sequence_number = 2)`)
	})
	p.refuses(refusal.IntegrityStop)
	n := p.notice()
	if !n.Altered || len(n.Events) != 1 || n.Stopped != nil {
		t.Fatalf("%+v", n)
	}
	// Taking note does not lift it, and nor does a check that finds nothing new, or a restart.
	if err := p.svc.MarkDatabaseEventsSeen([]string{n.Events[0].ID}, "op-demo-cashier"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.svc.VerifySeriesIntegrity(true, true, "op-demo-cashier"); err != nil {
		t.Fatal(err)
	}
	p.restart()
	if n := p.notice(); !n.Altered || n.Events != nil {
		t.Fatalf("%+v", n)
	}
	p.refuses(refusal.IntegrityStop)

	a, err := p.svc.Anomaly()
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Changes) != 1 || a.Changes[0].Document != "FT FT2026DEMO01/2" || a.Changes[0].Field != "line 1 · product_description" ||
		a.Changes[0].Was != "Menu" || a.Changes[0].Now != "Outro" || a.Changes[0].Backup == "" || a.ChangesNote != "" || a.Store.NIF != "517535009" {
		t.Fatalf("%+v", a)
	}

	good := p.report()
	p.imports(good, "")
	p.issue(1) // the series is intact and goes on
	if n := p.notice(); n.Altered || n.Events != nil {
		t.Fatalf("%+v", n)
	}
	p.imports(good, refusal.ReportNotForThis) // nothing open any more
	p.restart()
	p.issue(1)
	mustEqual(t, "record", p.kinds(), "changed seen report")
	b, _ := p.svc.ListBackups()
	if b.Events[0].Detail.Report != string(good) || b.Events[0].Reason != "RT-1" {
		t.Fatalf("%+v", b.Events[0])
	}

	// A new alteration needs a new report.
	p.offline(func() { p.exec(`UPDATE invoice_payments SET method = 'CARD' WHERE rowid = 1`) })
	p.refuses(refusal.IntegrityStop)
	p.imports(good, refusal.ReportNotForThis)
	p.imports(p.report(), "")
	p.issue(1)
}

func TestReportsThatOpenNothing(t *testing.T) {
	p := newPC(t, 2)
	p.offline(func() { p.exec(`UPDATE invoice_customer_snapshots SET customer_tax_id = '500100144'`) })
	good := p.report()
	p.imports([]byte("{}"), refusal.ReportInvalid)
	p.imports([]byte("not json"), refusal.ReportInvalid)
	p.imports([]byte(strings.Replace(string(good), "Sem impacto", "Com impacto", 1)), refusal.ReportInvalid)

	_, stranger, _ := ed25519.GenerateKey(nil)
	r, err := techreport.Open(good)
	if err != nil {
		t.Fatal(err)
	}
	forged, err := techreport.Sign(r, stranger)
	if err != nil {
		t.Fatal(err)
	}
	p.imports(forged, refusal.ReportInvalid)

	other := *r
	other.Anomaly.Store.NIF = "509442013"
	p.imports(sign(t, &other), refusal.ReportNotForThis)
	other = *r
	other.Anomaly.Findings = []techreport.Finding{{ID: "another"}}
	p.imports(sign(t, &other), refusal.ReportNotForThis)

	// Written straight into the database, past the import.
	detail, _ := json.Marshal(store.IntegrityDetail{Report: string(forged)})
	p.exec(`INSERT INTO integrity_events (id, at, kind, detail_json) VALUES ('x', '2030-01-01T00:00:00Z', 'report', ?)`, string(detail))
	p.refuses(refusal.IntegrityStop)

	// Indented otherwise by a mail program or an editor: still the same report.
	p.imports([]byte("\xef\xbb\xbf"+strings.ReplaceAll(string(good), "\n", "\r\n")), "")
	p.issue(1)
}

// A report on one alteration leaves another one closed.
func TestReportOnPartOfIt(t *testing.T) {
	p := newPC(t, 3)
	p.offline(func() { p.exec(`UPDATE invoice_lines SET product_description = 'Outro' WHERE rowid = 1`) })
	first := p.report()
	p.offline(func() { p.exec(`UPDATE invoice_lines SET product_description = 'Outro' WHERE rowid = 2`) })
	p.imports(first, "")
	if n := p.notice(); !n.Altered {
		t.Fatalf("%+v", n)
	}
	p.refuses(refusal.IntegrityStop)
	p.imports(p.report(), "")
	p.issue(1)
}

// Lost documents: after the report the series still has to be replaced.
func TestReportDoesNotReviveASeries(t *testing.T) {
	p := newPC(t, 3)
	if _, err := p.svc.BackupFiscalDB("op-demo-cashier"); err != nil {
		t.Fatal(err)
	}
	p.offline(func() {
		p.exec(`PRAGMA foreign_keys = OFF`)
		p.exec(`UPDATE series SET last_number = 2, last_hash = (SELECT hash FROM invoices WHERE sequence_number = 2) WHERE series_code = 'FT2026DEMO01'`)
		p.exec(`DELETE FROM invoices WHERE sequence_number = 3`)
	})
	p.refuses(refusal.IntegrityStop)
	a, err := p.svc.Anomaly()
	if err != nil || len(a.Changes) != 1 || a.Changes[0].Document != "FT FT2026DEMO01/3" || a.Changes[0].Now != "missing" {
		t.Fatalf("%+v %v", a, err)
	}
	p.imports(p.report(), "")
	p.refuses(refusal.SeriesSuspended)
	if _, err := closeSeries(p.svc, "FT2026DEMO01", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := p.svc.RegisterSeries(t.Context(), service.SeriesRegisterRequest{SeriesCode: "FT2026N01", FiscalYear: 2026}); err != nil {
		t.Fatal(err)
	}
	p.issue(1)
	p.restart()
	p.issue(1)
}

func TestAnnulledByAnotherProgram(t *testing.T) {
	p := newPC(t, 3)
	id := func(n int) string { return queryText(t, p.db, `SELECT id FROM invoices WHERE sequence_number = ?`, n) }
	if _, err := annul(p.svc, "a-1", id(1)); err != nil {
		t.Fatal(err)
	}
	p.svc.GuardTick(time.Now()) // our own is known
	p.alter(`UPDATE invoices SET document_status = 'A' WHERE sequence_number = 2`)
	p.issue(1)
	p.svc.GuardTick(time.Now()) // the minute that adds new documents must not take the other one in
	mustEqual(t, "not looked at yet", p.kinds(), "")
	p.svc.GuardTick(time.Now().Add(25 * time.Hour)) // the daily check
	mustEqual(t, "daily", p.kinds(), "changed")
	b, _ := p.svc.ListBackups()
	if s := b.Events[0].Detail.Series; len(s) != 1 || !slices.Equal(s[0].NewAnnulled, []int64{2}) || s[0].LostAnnulled != nil {
		t.Fatalf("%+v", s)
	}
	p.refuses(refusal.IntegrityStop)
	p.restart()
	mustEqual(t, "once", p.kinds(), "changed")
}

// Everything this program does itself, with a power cut at the worst moments.
func TestOwnAnnulmentsRaiseNoAlarm(t *testing.T) {
	p := newPC(t, 3)
	id := func(n int) string {
		return queryText(t, p.db, `SELECT id FROM invoices WHERE document_type = 'FT' AND sequence_number = ?`, n)
	}
	crash := func() { _ = p.db.Close(); p.start() }
	if _, err := annul(p.svc, "a-1", id(1)); err != nil {
		t.Fatal(err)
	}
	crash()
	if _, err := correct(p.svc, "c-1", id(2), "509442013", "Outro Lda"); err != nil {
		t.Fatal(err)
	}
	crash()
	p.issue(1) // annulled before the next minute
	last := queryText(t, p.db, `SELECT id FROM invoices ORDER BY sequence_number DESC LIMIT 1`)
	if _, err := annul(p.svc, "a-2", last); err != nil {
		t.Fatal(err)
	}
	if _, err := annul(p.svc, "a-2", last); err != nil { // the same request again
		t.Fatal(err)
	}
	crash()
	if _, err := p.svc.VerifySeriesIntegrity(true, false, "op-demo-cashier"); err != nil {
		t.Fatal(err)
	}
	p.restart()
	mustEqual(t, "events", p.kinds(), "")
	p.issue(1)
}

// The checkpoint was written, the annulment was not: still valid, and no alarm.
func TestAnnulmentAnnouncedButNotMade(t *testing.T) {
	p := newPC(t, 2)
	c, _, err := p.db.CheckDatabase(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	series := queryText(t, p.db, `SELECT id FROM series WHERE series_code = 'FT2026DEMO01'`)
	c.AnnounceAnnulments([]store.Annulment{{SeriesID: series, Number: 1}, {SeriesID: series, Number: 2}})
	p.exec(`UPDATE invoices SET document_status = 'A' WHERE sequence_number = 2`)
	next, _, err := p.db.CheckDatabase(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "events", p.kinds(), "restore") // from the first call above, which knew no checkpoint
	i := slices.IndexFunc(next.Series, func(s store.CheckpointSeries) bool { return s.ID == series })
	if s := next.Series[i]; !slices.Equal(s.Annulled, []int64{2}) || s.Annulling != nil {
		t.Fatalf("%+v", s)
	}
}

func TestButtonFindsWhatChangedWhileRunning(t *testing.T) {
	p := newPC(t, 2)
	p.svc.GuardTick(time.Now())
	p.alter(`UPDATE invoice_lines SET product_description = 'Outro' WHERE rowid = 1`)
	if rep, err := p.svc.VerifySeriesIntegrity(true, false, "op-demo-cashier"); err != nil || !rep.Altered || !rep.OK {
		t.Fatalf("%+v %v", rep, err)
	}
	mustEqual(t, "events", p.kinds(), "changed")
	p.refuses(refusal.IntegrityStop)
}

// The check reads one moment of the database: selling meanwhile is no damage.
func TestCheckWhileSelling(t *testing.T) {
	p := newPC(t, 5)
	done := make(chan error)
	go func() {
		for range 15 {
			if _, err := p.svc.VerifySeriesIntegrity(true, false, "op-demo-cashier"); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	for {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			mustEqual(t, "events", p.kinds(), "")
			mustEqual(t, "series", p.status("FT2026DEMO01"), "ACTIVE -")
			return
		default:
			p.issue(1)
		}
	}
}

// Nothing is issued, recovered or annulled; what exists can still be asked for.
func TestStopIsForEveryDocument(t *testing.T) {
	db, svc := seedService(t)
	if err := db.UpsertActiveSeries(demoStore, "CM", "CM1", "CMVAL123", 2026); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, dt := range []string{"FT", "PF", "CM", "GR"} {
		res, err := issueOrder(svc, manualOrder("a-"+dt, dt))
		if err != nil {
			t.Fatal(err)
		}
		ids[dt] = res.DocumentID
	}
	later := manualOrder("a-later", "FT")
	later.PaymentMethod = "ACCOUNT"
	if res, err := issueOrder(svc, later); err != nil {
		t.Fatal(err)
	} else {
		ids["later"] = res.DocumentID
	}
	if err := svc.StartDatabaseGuard(nil); err != nil {
		t.Fatal(err)
	}
	defer svc.StopDatabaseGuard()
	if _, err := db.SQL.Exec(`UPDATE invoice_lines SET product_description = 'Outro' WHERE rowid = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.VerifySeriesIntegrity(true, false, "op-demo-cashier"); err != nil {
		t.Fatal(err)
	}
	const state = `SELECT (SELECT group_concat(last_number) FROM (SELECT last_number FROM series ORDER BY id)), (SELECT group_concat(document_status) FROM (SELECT document_status FROM invoices ORDER BY id))`
	before := queryText(t, db, state)
	stopped := func(name string, err error) { t.Helper(); refusedWith(t, name, refusal.IntegrityStop, err) }
	for _, dt := range []string{"FT", "FS", "FR", "PF", "CM", "GR", "GT"} {
		in := manualOrder("s-"+dt, dt)
		if dt == "GT" {
			in.MovementPurpose = domain.MovementPurposeCustomer
		}
		_, err := issueOrder(svc, in)
		stopped(dt, err)
	}
	_, err := credit(svc, "nc", ids["FT"], byAmount("1.00"))
	stopped("NC", err)
	_, err = debit(svc, "nd", ids["FT"], "1.00")
	stopped("ND", err)
	_, err = svc.IssueReceipt(context.Background(), domain.ReceiptRequest{RequestID: "rg", OperatorID: "op-demo-cashier", StationID: "st-uat",
		FiscalTerminalID: domain.LoopbackFiscalTerminalID, FiscalTerminalLabel: "127.0.0.1", OriginalInvoiceID: ids["later"], Amount: "1.00", PaymentMethod: "CASH"})
	stopped("RG", err)
	_, err = issueOrder(svc, recovered("rec", "FT", manual("F", "1", time.Now().Format(time.DateOnly))))
	stopped("recovered FT", err)
	_, err = annul(svc, "x-1", ids["FT"])
	stopped("annul FT", err)
	_, err = correct(svc, "x-2", ids["FT"], "509442013", "Outro Lda")
	stopped("correct FT", err)
	wd := func(req, id string) domain.AnnulWorkingDocRequest {
		return domain.AnnulWorkingDocRequest{RequestID: req, DocumentID: id, OperatorID: "op-demo-cashier", Reason: "Engano"}
	}
	_, err = svc.AnnulProforma(context.Background(), wd("x-3", ids["PF"]))
	stopped("annul PF", err)
	_, err = svc.AnnulConsultaMesa(context.Background(), wd("x-4", ids["CM"]))
	stopped("annul CM", err)
	_, err = svc.AnnulDeliveryNote(context.Background(), domain.AnnulDeliveryNoteRequest{RequestID: "x-5", DocumentID: ids["GR"], OperatorID: "op-demo-cashier", Reason: "Engano"})
	stopped("annul GR", err)
	mustEqual(t, "nothing changed", queryText(t, db, state), before)
	if again, err := issueOrder(svc, manualOrder("a-FT", "FT")); err != nil || again.DocumentID != ids["FT"] {
		t.Fatalf("a repeat of an issued request: %v", err)
	}
	if _, err := svc.BackupFiscalDB("op-demo-cashier"); err != nil {
		t.Fatal(err)
	}
}

// Also when the series was stopped too, a restaurant bill waits instead of failing.
func TestRestaurantBillWaitsForTheReport(t *testing.T) {
	p := newPC(t, 1)
	if err := p.db.UpsertActiveSeries(demoStore, "FS", "FS1", "FSVAL123", 2026); err != nil {
		t.Fatal(err)
	}
	if err := p.db.SetLocalDefaultStation(demoStore, "st-uat"); err != nil {
		t.Fatal(err)
	}
	p.offline(func() { p.exec(`UPDATE invoices SET gross_total = '1.00' WHERE document_type = 'FT'`) })
	jobs := []billsync.CloudJob{jobOf(t, ticketOf(t, "t-1", "FS", "M|Menu|13.00|1|20.00|20.00|0.00|20.00")),
		jobOf(t, ticketOf(t, "t-2", "FT", "M|Menu|13.00|1|20.00|20.00|0.00|20.00"))}
	acks := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]any{"jobs": jobs})
			return
		}
		acks++
	}))
	defer srv.Close()
	pull := func() (int, error) {
		return (&billsync.Puller{APIBase: srv.URL, JWT: "test", ProcessJob: p.svc.ProcessBillSyncJob}).PullAndIngest(context.Background())
	}
	if n, err := pull(); err != nil || n != 0 || acks != 0 {
		t.Fatalf("n=%d acks=%d %v", n, acks, err)
	}
	p.imports(p.report(), "")
	jobs = jobs[:1]
	if n, err := pull(); err != nil || n != 1 || acks != 1 {
		t.Fatalf("n=%d acks=%d %v", n, acks, err)
	}
	mustEqual(t, "FS", queryText(t, p.db, `SELECT COUNT(*) FROM invoices WHERE document_type = 'FS'`), "1")
}

// An older backup does not make it forgotten, and nor does it forget the report.
func TestRestoreKeepsTheStop(t *testing.T) {
	p := newPC(t, 2)
	f, err := p.svc.BackupFiscalDB("op-demo-cashier")
	if err != nil {
		t.Fatal(err)
	}
	p.offline(func() { p.exec(`UPDATE invoice_lines SET product_description = 'Outro' WHERE rowid = 1`) })
	back := func() {
		p.stop()
		copyFile(t, f.Path, p.path())
		for _, s := range []string{"-wal", "-shm"} {
			_ = os.Remove(p.path() + s)
		}
		p.start()
	}
	back()
	mustEqual(t, "events", p.kinds(), "changed restore")
	p.refuses(refusal.IntegrityStop)
	p.imports(p.report(), "")
	p.refuses(refusal.SeriesSuspended) // the rule for a restore
	back()
	if n := p.notice(); n.Altered {
		t.Fatalf("%+v", n)
	}
}

func TestPlainRestoreNeedsNoReport(t *testing.T) {
	p := newPC(t, 2)
	f, err := p.svc.BackupFiscalDB("op-demo-cashier")
	if err != nil {
		t.Fatal(err)
	}
	p.issue(1)
	p.stop()
	copyFile(t, f.Path, filepath.Join(p.dir, "fiscal.db"))
	p.start()
	if n := p.notice(); n.Altered || len(n.Stopped) != 1 {
		t.Fatalf("%+v", n)
	}
}
