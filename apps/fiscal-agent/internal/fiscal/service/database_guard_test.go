package service_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/signer"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// pc is one computer with the program on it: start and stop as the real one does.
type pc struct {
	t        *testing.T
	dir      string
	db       *store.DB
	svc      *service.FiscalService
	restarts chan struct{}
}

func (p *pc) path() string { return filepath.Join(p.dir, "fiscal.db") }

func (p *pc) start() {
	p.t.Helper()
	secure := filepath.Join(p.dir, "secure")
	if err := os.MkdirAll(secure, 0o700); err != nil {
		p.t.Fatal(err)
	}
	if err := service.ApplyPendingRestore(p.path(), secure); err != nil {
		p.t.Fatal(err)
	}
	db, err := store.Open(p.path())
	if err != nil {
		p.t.Fatal(err)
	}
	if err := db.EnsureATEnvStamp("mock"); err != nil {
		p.t.Fatal(err)
	}
	sig, err := signer.LoadPEMFile(filepath.Join("..", "testdata", "dev_signing_key.pem"), 1)
	if err != nil {
		p.t.Fatal(err)
	}
	p.db, p.svc = db, service.New(db, sig, &countingAT{}, secure, demoStore)
	p.restarts = make(chan struct{}, 1)
	if err := p.svc.StartDatabaseGuard(func() { p.restarts <- struct{}{} }); err != nil {
		p.t.Fatal(err)
	}
}

func (p *pc) stop() {
	p.svc.StopDatabaseGuard()
	_ = p.db.Close()
}

// newPC is a store that has issued FT 1..n; FS is registered and was never used.
func newPC(t *testing.T, n int) *pc {
	t.Helper()
	p := &pc{t: t, dir: t.TempDir()}
	p.start()
	pub, _ := func() (string, error) {
		s, err := signer.LoadPEMFile(filepath.Join("..", "testdata", "dev_signing_key.pem"), 1)
		if err != nil {
			t.Fatal(err)
		}
		return s.PublicKeyPEM()
	}()
	if err := p.db.SeedDemoFromKeyFile(store.SeedDemoParams{
		StoreID: demoStore, TaxpayerNIF: "517535009", LegalName: "Demo Lda", Address: "Rua 1", City: "Lisboa",
		PostalCode: "1000-001", Timezone: "Europe/Lisbon", SeriesCode: "FT2026DEMO01", ValidationCode: "CSDF7T5H", FiscalYear: 2026,
		OperatorID: "op-demo-cashier", OperatorName: "A", SigningKeyVersion: 1, InstallationID: "i", DeviceID: "d", DevicePublicKey: "x",
	}, filepath.Join("..", "testdata", "dev_signing_key.pem"), pub); err != nil {
		t.Fatal(err)
	}
	if err := p.db.SetOperatorPIN(demoStore, "op-demo-cashier", demoPIN, false); err != nil {
		t.Fatal(err)
	}
	if err := p.svc.UpsertATCredentials(demoStore, "517535009/1", "pw"); err != nil {
		t.Fatal(err)
	}
	p.issue(n)
	t.Cleanup(func() { p.stop() })
	return p
}

func (p *pc) issue(n int) {
	p.t.Helper()
	for range n {
		if _, err := issueOrder(p.svc, manualOrder("r-"+time.Now().Format(time.RFC3339Nano), "FT")); err != nil {
			p.t.Fatal(err)
		}
	}
}

func (p *pc) refuses(code string) {
	p.t.Helper()
	_, err := issueOrder(p.svc, manualOrder("x-"+time.Now().Format(time.RFC3339Nano), "FT"))
	if r := refusal.As(err); r == nil || r.Code != code {
		p.t.Fatalf("issue: %v, want %s", err, code)
	}
}

// kinds returns the recorded events, oldest first.
func (p *pc) kinds() string {
	p.t.Helper()
	b, err := p.svc.ListBackups()
	if err != nil {
		p.t.Fatal(err)
	}
	var out []string
	for _, e := range b.Events {
		out = append(out, e.Kind)
	}
	slices.Reverse(out)
	return strings.Join(out, " ")
}

func (p *pc) exec(q string, args ...any) {
	p.t.Helper()
	if _, err := p.db.SQL.Exec(q, args...); err != nil {
		p.t.Fatal(err)
	}
}

func (p *pc) status(code string) string {
	return queryText(p.t, p.db, `SELECT status || ' ' || COALESCE(issued_last_number, '-') FROM series WHERE series_code = ?`, code)
}

// offline changes the database while the program is not running.
func (p *pc) offline(change func()) {
	p.t.Helper()
	p.stop()
	db, err := store.Open(p.path())
	if err != nil {
		p.t.Fatal(err)
	}
	p.db = db
	change()
	_ = db.Close()
	p.start()
}

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	raw, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDatabaseCheckIsQuietInNormalUse(t *testing.T) {
	p := newPC(t, 3)
	doc := queryText(t, p.db, `SELECT id FROM invoices WHERE sequence_number = 2`)
	if _, err := annul(p.svc, "a-1", doc); err != nil {
		t.Fatal(err)
	}
	p.stop()
	p.start()
	p.issue(1)
	mustEqual(t, "after a normal exit", p.kinds(), "")

	// Power cut: neither the last checkpoint nor the last backup was made.
	_ = p.db.Close()
	p.start()
	p.issue(1)
	mustEqual(t, "after a power cut", p.kinds(), "")
	mustEqual(t, "series", p.status("FT2026DEMO01"), "ACTIVE -")
	if st, err := p.svc.SetupStatus("", "op-demo-cashier"); err != nil || st.Database != nil {
		t.Fatalf("%+v %v", st.Database, err)
	}
}

func TestOldDatabaseCopiedBack(t *testing.T) {
	p := newPC(t, 2)
	f, err := p.svc.BackupFiscalDB("op-demo-cashier")
	if err != nil {
		t.Fatal(err)
	}
	p.issue(3)
	last := queryText(t, p.db, `SELECT id FROM invoices WHERE sequence_number = 1`)
	if _, err := annul(p.svc, "a-1", last); err != nil {
		t.Fatal(err)
	}
	p.stop()
	copyFile(t, f.Path, p.path())
	p.start()

	mustEqual(t, "events", p.kinds(), "restore")
	b, _ := p.svc.ListBackups()
	e := b.Events[0].Detail.Series
	if b.Restores != 1 || len(e) != 1 || e[0].Issued != 5 || e[0].Kept != 2 || !slices.Equal(e[0].LostAnnulled, []int64{1}) {
		t.Fatalf("%d %+v", b.Restores, e)
	}
	mustEqual(t, "series", p.status("FT2026DEMO01"), "SUSPENDED 5")
	p.refuses(refusal.SeriesSuspended)
	if st, _ := p.svc.SetupStatus("", "op-demo-cashier"); st.Database == nil || !slices.Equal(st.Database.Stopped, []string{"FT2026DEMO01"}) || len(st.Database.Events) != 1 {
		t.Fatalf("%+v", st.Database)
	}
	// Verifying again does not bring it back, and nor does registering its code.
	if _, err := p.svc.VerifySeriesIntegrity(true, true, "op-demo-cashier"); err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "still", p.status("FT2026DEMO01"), "SUSPENDED 5")
	_, err = p.svc.RegisterSeries(t.Context(), service.SeriesRegisterRequest{SeriesCode: "FT2026DEMO01", FiscalYear: 2026})
	wantCode(t, err, service.ErrCodeSeriesCodeTaken)

	if _, err := closeSeries(p.svc, "FT2026DEMO01", 4); refusal.As(err) == nil {
		t.Fatalf("closed below a number known to be issued: %v", err)
	}
	res, err := closeSeries(p.svc, "FT2026DEMO01", 0)
	if err != nil || res.Series.ClosedLastNumber != 5 {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := p.svc.RegisterSeries(t.Context(), service.SeriesRegisterRequest{SeriesCode: "FT2026N01", FiscalYear: 2026}); err != nil {
		t.Fatal(err)
	}
	p.issue(1)
	if err := p.svc.MarkDatabaseEventsSeen([]string{b.Events[0].ID}, "op-demo-cashier"); err != nil {
		t.Fatal(err)
	}
	if st, _ := p.svc.SetupStatus("", "op-demo-cashier"); st.Database != nil {
		t.Fatalf("%+v", st.Database)
	}
	p.stop()
	p.start()
	mustEqual(t, "recorded once", p.kinds(), "restore seen")

	// The same copy a second time counts again, and the record of the first survives it.
	p.stop()
	copyFile(t, f.Path, p.path())
	p.start()
	if b, _ := p.svc.ListBackups(); b.Restores != 2 {
		t.Fatalf("restores %d", b.Restores)
	}
	// Closed and replaced after that backup was made: both come back as they were known.
	mustEqual(t, "closed again", queryText(t, p.db, `SELECT status || closed_last_number || (at_closed_at IS NOT NULL) FROM series WHERE series_code = 'FT2026DEMO01'`), "CLOSED51")
	mustEqual(t, "registered later", p.status("FT2026N01"), "SUSPENDED 1")
	mustEqual(t, "validation code", queryText(t, p.db, `SELECT validation_code <> '' FROM series WHERE series_code = 'FT2026N01'`), "1")
	if _, err := p.db.SQL.Exec(`DELETE FROM integrity_events`); err == nil {
		t.Fatal("the record can be deleted")
	}
}

func TestSameNumbersButAnotherFileIsARestore(t *testing.T) {
	p := newPC(t, 2)
	f, err := p.svc.BackupFiscalDB("op-demo-cashier")
	if err != nil {
		t.Fatal(err)
	}
	p.stop()
	copyFile(t, f.Path, p.path())
	p.start()
	mustEqual(t, "events", p.kinds(), "restore")
}

func TestRestoreFromAdmin(t *testing.T) {
	p := newPC(t, 2)
	if err := p.db.UpsertActiveSeries(demoStore, "FS", "FS1", "FSVAL123", 2026); err != nil {
		t.Fatal(err)
	}
	f, err := p.svc.BackupFiscalDB("op-demo-cashier")
	if err != nil {
		t.Fatal(err)
	}
	p.issue(2)
	req := service.RestoreRequest{Name: f.Name, Reason: "Disco avariado", OperatorID: "op-demo-cashier", PIN: "000001"}
	if err := p.svc.RestoreBackup(req); !errors.Is(err, store.ErrPINMismatch) {
		t.Fatalf("wrong PIN: %v", err)
	}
	req.PIN = demoPIN
	bad := req
	bad.Name = "../fiscal.db"
	wantCode(t, p.svc.RestoreBackup(bad), service.ErrCodeNotFound)
	if err := os.WriteFile(filepath.Join(p.db.BackupDir(), "fiscal-20260101-000000-abcd1234.db"), []byte("not a database, really not"), 0o600); err != nil {
		t.Fatal(err)
	}
	bad.Name = "fiscal-20260101-000000-abcd1234.db"
	if r := refusal.As(p.svc.RestoreBackup(bad)); r == nil || r.Code != refusal.BackupUnusable {
		t.Fatalf("damaged backup: %v", r)
	}

	if err := p.svc.RestoreBackup(req); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.restarts:
	case <-time.After(5 * time.Second):
		t.Fatal("no restart")
	}
	p.issue(1) // sold in the last moment
	p.stop()
	// Power cut right after the files were swapped.
	if err := service.ApplyPendingRestore(p.path(), filepath.Join(p.dir, "secure")); err != nil {
		t.Fatal(err)
	}
	p.start()
	b, err := p.svc.ListBackups()
	if err != nil {
		t.Fatal(err)
	}
	e := b.Events[0]
	if b.Restores != 1 || e.Kind != store.EventRestore || e.Reason != "Disco avariado" || e.OperatorID != "op-demo-cashier" || e.Detail.File != f.Name ||
		e.Detail.Series[0].Issued != 5 || e.Detail.Series[0].Kept != 2 {
		t.Fatalf("%+v", e)
	}
	mustEqual(t, "documents", queryText(t, p.db, `SELECT COUNT(*) FROM invoices`), "2")
	mustEqual(t, "used series", p.status("FT2026DEMO01"), "SUSPENDED 5")
	mustEqual(t, "series never used", p.status("FS1"), "ACTIVE -")
	// The database it replaced is complete and can itself be restored.
	i := slices.IndexFunc(b.Files, func(f store.BackupFile) bool { return f.Kind == store.BackupBeforeRestore })
	if i < 0 {
		t.Fatal("the replaced database is gone")
	}
	kept, err := store.Open(b.Files[i].Path)
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "documents kept aside", queryText(t, kept, `SELECT COUNT(*) FROM invoices`), "5")
	_ = kept.Close()
	p.stop()
	p.start()
	mustEqual(t, "once", p.kinds(), "restore")
}

func TestRestoreRefusesAnotherStore(t *testing.T) {
	other := newPC(t, 1)
	other.exec(`UPDATE taxpayer_settings SET tax_registration_number = '509442013'`)
	f, err := other.svc.BackupFiscalDB("op-demo-cashier")
	if err != nil {
		t.Fatal(err)
	}
	p := newPC(t, 1)
	if err := os.MkdirAll(p.db.BackupDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	copyFile(t, f.Path, filepath.Join(p.db.BackupDir(), f.Name))
	err = p.svc.RestoreBackup(service.RestoreRequest{Name: f.Name, Reason: "x", OperatorID: "op-demo-cashier", PIN: demoPIN})
	if r := refusal.As(err); r == nil || r.Code != refusal.BackupUnusable {
		t.Fatalf("%v", err)
	}
}

func TestDatabaseChangedByAnotherProgram(t *testing.T) {
	t.Run("content", func(t *testing.T) {
		p := newPC(t, 3)
		p.offline(func() { p.exec(`UPDATE invoice_lines SET product_description = 'Outro' WHERE rowid = 1`) })
		mustEqual(t, "events", p.kinds(), "changed")
		p.issue(1) // shown, not stopped
		p.stop()
		p.start()
		mustEqual(t, "once", p.kinds(), "changed")
	})
	t.Run("customer", func(t *testing.T) {
		p := newPC(t, 1)
		p.offline(func() { p.exec(`UPDATE invoice_customer_snapshots SET customer_tax_id = '500100144'`) })
		mustEqual(t, "events", p.kinds(), "changed")
	})
	t.Run("annulled document valid again", func(t *testing.T) {
		p := newPC(t, 2)
		if _, err := annul(p.svc, "a-1", queryText(t, p.db, `SELECT id FROM invoices WHERE sequence_number = 1`)); err != nil {
			t.Fatal(err)
		}
		p.offline(func() { p.exec(`UPDATE invoices SET document_status = 'N' WHERE sequence_number = 1`) })
		mustEqual(t, "events", p.kinds(), "changed")
	})
	t.Run("signed amount", func(t *testing.T) {
		p := newPC(t, 3)
		p.offline(func() { p.exec(`UPDATE invoices SET gross_total = '1.00' WHERE sequence_number = 2`) })
		mustEqual(t, "events", p.kinds(), "broken changed")
		p.refuses(refusal.SeriesSuspended)
	})
	t.Run("last document removed", func(t *testing.T) {
		p := newPC(t, 3)
		p.offline(func() {
			p.exec(`PRAGMA foreign_keys = OFF`)
			p.exec(`UPDATE series SET last_number = 2, last_hash = (SELECT hash FROM invoices WHERE sequence_number = 2) WHERE series_code = 'FT2026DEMO01'`)
			p.exec(`DELETE FROM invoices WHERE sequence_number = 3`)
		})
		mustEqual(t, "events", p.kinds(), "missing")
		mustEqual(t, "series", p.status("FT2026DEMO01"), "SUSPENDED 3")
		p.refuses(refusal.SeriesSuspended)
	})
	t.Run("document in the middle removed", func(t *testing.T) {
		p := newPC(t, 3)
		p.offline(func() {
			p.exec(`PRAGMA foreign_keys = OFF`)
			p.exec(`DELETE FROM invoices WHERE sequence_number = 2`)
		})
		mustEqual(t, "events", p.kinds(), "broken changed")
		p.refuses(refusal.SeriesSuspended)
	})
}

func TestFirstCheckShowsOldDamageWithoutStopping(t *testing.T) {
	p := newPC(t, 3)
	p.stop()
	db, err := store.Open(p.path())
	if err != nil {
		t.Fatal(err)
	}
	p.db = db
	// As a store that never had the check: no nonce, no checkpoint.
	p.exec(`DELETE FROM fiscal_meta WHERE key = 'db_nonce'`)
	p.exec(`UPDATE invoices SET gross_total = '1.00' WHERE sequence_number = 1`)
	_ = db.Close()
	if err := os.Remove(filepath.Join(p.dir, "secure", "fiscal.check")); err != nil {
		t.Fatal(err)
	}
	p.start()
	mustEqual(t, "events", p.kinds(), "broken")
	p.issue(1)
	p.stop()
	p.start()
	p.issue(1)
	mustEqual(t, "once", p.kinds(), "broken")
}

func TestMoveToANewPC(t *testing.T) {
	old := newPC(t, 2)
	f, err := old.svc.PrepareMachineSwap(true, "op-demo-cashier")
	if err != nil {
		t.Fatal(err)
	}
	next := &pc{t: t, dir: t.TempDir()}
	next.start() // installed and opened before the copy
	next.stop()
	copyFile(t, f.Path, next.path())
	next.start()
	t.Cleanup(func() { next.stop() })
	mustEqual(t, "events", next.kinds(), "moved")
	mustEqual(t, "series goes on", next.status("FT2026DEMO01"), "ACTIVE -")
	next.issue(1)
	mustEqual(t, "number", queryText(t, next.db, `SELECT MAX(sequence_number) FROM invoices`), "3")

	// An ordinary backup on another PC is a restore: the first one may have issued more.
	g := newPC(t, 1)
	f, err = g.svc.BackupFiscalDB("op-demo-cashier")
	if err != nil {
		t.Fatal(err)
	}
	third := &pc{t: t, dir: t.TempDir()}
	copyFile(t, f.Path, third.path())
	third.start()
	t.Cleanup(func() { third.stop() })
	mustEqual(t, "events", third.kinds(), "restore")
	third.refuses(refusal.SeriesSuspended)
}

func TestSecondBackupFolderAndPruning(t *testing.T) {
	p := newPC(t, 1)
	for _, bad := range []string{"relative", filepath.Join(p.dir, "nowhere"), p.db.BackupDir(), p.path()} {
		if err := os.MkdirAll(p.db.BackupDir(), 0o700); err != nil {
			t.Fatal(err)
		}
		if r := refusal.As(p.svc.SetSecondBackupFolder(bad, "op-demo-cashier")); r == nil || r.Code != refusal.BackupFolderInvalid {
			t.Fatalf("%s: %v", bad, r)
		}
	}
	usb := t.TempDir()
	if err := p.svc.SetSecondBackupFolder(usb, "op-demo-cashier"); err != nil {
		t.Fatal(err)
	}
	if list, err := p.db.ListBackups(usb); err != nil || len(list) != 1 || list[0].Kind != store.BackupAuto {
		t.Fatalf("%+v %v", list, err)
	}
	// Pulled out: the backup on this PC is still made, and somebody is told.
	if err := os.RemoveAll(usb); err != nil {
		t.Fatal(err)
	}
	p.issue(1)
	if _, err := p.svc.BackupFiscalDB("op-demo-cashier"); err != nil {
		t.Fatal(err)
	}
	if st, _ := p.svc.SetupStatus("", "op-demo-cashier"); st.Database == nil || !st.Database.BackupLate {
		t.Fatalf("%+v", st.Database)
	}

	dir := t.TempDir()
	now := time.Date(2026, 6, 30, 12, 0, 0, 0, time.UTC)
	add := func(kind string, at time.Time) {
		if err := os.WriteFile(filepath.Join(dir, "fiscal-"+kind+at.Format("20060102-150405")+"-0a1b2c3d.db"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for h := range 24 * 40 {
		add("auto-", now.Add(-time.Duration(h)*time.Hour))
	}
	add("", now.AddDate(-1, 0, 0))
	add("before-restore-", now.AddDate(-1, 0, 0))
	if err := os.WriteFile(filepath.Join(dir, "fiscal-prod-auto-20200101-000000-0a1b2c3d.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := p.db.PruneBackups(dir, now); err != nil {
		t.Fatal(err)
	}
	list, err := p.db.ListBackups(dir)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, f := range list {
		kinds[f.Kind]++
	}
	// 48 recent ones cover today, yesterday and part of the day before; 28 more days keep their last one.
	if kinds[store.BackupAuto] != 48+27 && kinds[store.BackupAuto] != 48+28 {
		t.Fatalf("%v", kinds)
	}
	if kinds[store.BackupManual] != 1 || kinds[store.BackupBeforeRestore] != 1 {
		t.Fatalf("removed a backup somebody asked for: %v", kinds)
	}
	if _, err := os.Stat(filepath.Join(dir, "fiscal-prod-auto-20200101-000000-0a1b2c3d.db")); err != nil {
		t.Fatal("removed a backup of another database")
	}
}

func TestBackupBeforeUpgrade(t *testing.T) {
	p := newPC(t, 1)
	p.offline(func() {
		p.exec(`DELETE FROM schema_migrations WHERE version = '016_fiscal_meta.sql'`) // may run twice
	})
	b, err := p.svc.ListBackups()
	if err != nil || !slices.ContainsFunc(b.Files, func(f store.BackupFile) bool { return f.Kind == store.BackupUpgrade }) {
		t.Fatalf("%+v %v", b, err)
	}
	mustEqual(t, "events", p.kinds(), "")
}

func TestFailedBackupIsReportedAndSellingGoesOn(t *testing.T) {
	p := newPC(t, 1)
	// A file where the backup folder should be.
	if err := os.RemoveAll(p.db.BackupDir()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.db.BackupDir(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.svc.BackupFiscalDB("op-demo-cashier"); err == nil {
		t.Fatal("backup reported as made")
	}
	if st, _ := p.svc.SetupStatus("", "op-demo-cashier"); st.Database == nil || !st.Database.BackupLate {
		t.Fatalf("%+v", st.Database)
	}
	p.issue(1)
	p.stop()
	p.start()
	mustEqual(t, "events", p.kinds(), "")
	if err := os.Remove(p.db.BackupDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := p.svc.BackupFiscalDB("op-demo-cashier"); err != nil {
		t.Fatal(err)
	}
	if st, _ := p.svc.SetupStatus("", "op-demo-cashier"); st.Database != nil {
		t.Fatalf("%+v", st.Database)
	}
}

// FULL_DISK is a folder on a volume too small for a backup.
func TestSecondFolderOnAFullDisk(t *testing.T) {
	dir := os.Getenv("FULL_DISK")
	if dir == "" {
		t.Skip("FULL_DISK not set")
	}
	p := newPC(t, 2)
	if err := p.svc.SetSecondBackupFolder(dir, "op-demo-cashier"); err != nil {
		t.Fatal(err)
	}
	b, err := p.svc.ListBackups()
	if err != nil || b.SecondError == "" || len(b.Files) == 0 {
		t.Fatalf("%+v %v", b, err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "fiscal*")); left != nil {
		t.Fatalf("half a backup left: %v", left)
	}
	p.issue(1)
}
