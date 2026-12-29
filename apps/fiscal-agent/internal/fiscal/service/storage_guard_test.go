package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/billsync"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

const mb = 1 << 20

// disk is a PC disk with room for free bytes, and a USB drive in usb.
type disk struct {
	free uint64
	usb  string
	err  error
}

func (d *disk) put(svc *service.FiscalService) {
	svc.FakeDisk(func(string) (uint64, error) { return d.free, d.err },
		func(_, b string) (bool, error) {
			if _, err := os.Stat(b); err != nil {
				return false, err
			}
			return b != d.usb, nil
		})
}

func dbFiles(t *testing.T, dir string) int {
	t.Helper()
	left, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range left {
		if !strings.HasSuffix(f, ".db") {
			t.Fatalf("half a backup left: %s", f)
		}
	}
	return len(left)
}

func (p *pc) notice() service.DatabaseNotice {
	p.t.Helper()
	st, err := p.svc.SetupStatus("", "op-demo-cashier")
	if err != nil {
		p.t.Fatal(err)
	}
	if st.Database == nil {
		return service.DatabaseNotice{}
	}
	return *st.Database
}

func TestDiskGettingFull(t *testing.T) {
	const op = "op-demo-cashier"
	p := newPC(t, 1)
	d := &disk{free: 2048 * mb, usb: t.TempDir()}
	d.put(p.svc)
	if n := p.notice(); n.External != "missing" || n.DiskFreeMB != nil || n.Refusing {
		t.Fatalf("%+v", n)
	}
	// A folder on the same disk is no external copy.
	same := t.TempDir()
	if err := p.svc.SetSecondBackupFolder(same, op); err != nil {
		t.Fatal(err)
	}
	if n := p.notice(); n.External != "same_disk" {
		t.Fatalf("%+v", n)
	}
	if b, err := p.svc.ListBackups(); err != nil || !b.SecondSame {
		t.Fatalf("%+v %v", b, err)
	}

	d.free = 100 * mb // just enough: warned, still issuing, still backed up here
	if n := p.notice(); n.DiskFreeMB == nil || *n.DiskFreeMB != 100 || n.Refusing {
		t.Fatalf("%+v", n)
	}
	p.issue(1)

	d.free = 100*mb - 1
	local := dbFiles(t, p.db.BackupDir())
	p.refuses(refusal.StorageFull)
	if n := p.notice(); !n.Refusing {
		t.Fatalf("%+v", n)
	}
	if _, err := p.svc.BackupFiscalDB(op); err == nil {
		t.Fatal("a backup took the last space")
	}
	mustEqual(t, "numbers", queryText(t, p.db, `SELECT last_number FROM series WHERE series_code = 'FT2026DEMO01'`), "2")

	// One external copy, and it goes on; nothing more is written here.
	if err := p.svc.SetSecondBackupFolder(d.usb, op); err != nil {
		t.Fatal(err)
	}
	if n := p.notice(); n.Refusing || n.External != "" || n.BackupLate || n.DiskFreeMB == nil {
		t.Fatalf("%+v", n)
	}
	p.issue(1)
	if a, b := dbFiles(t, p.db.BackupDir()), dbFiles(t, d.usb); a != local || b != 1 {
		t.Fatalf("here %d (was %d), usb %d", a, local, b)
	}

	// The copy is renewed before it stops counting, although nothing changed.
	p.svc.GuardTick(time.Now().Add(2 * time.Hour))
	n := dbFiles(t, d.usb)
	p.svc.AgeExternal(21 * time.Hour)
	p.svc.GuardTick(time.Now())
	if got := dbFiles(t, d.usb); got != n+1 {
		t.Fatalf("not renewed: %d, was %d", got, n)
	}

	// Unplugged for a day: refused. Plugged in again: the next minute it goes on.
	p.svc.AgeExternal(25 * time.Hour)
	away := d.usb + "-away"
	if err := os.Rename(d.usb, away); err != nil {
		t.Fatal(err)
	}
	p.svc.GuardTick(time.Now())
	p.refuses(refusal.StorageFull)
	if n := p.notice(); !n.Refusing || !n.BackupLate {
		t.Fatalf("%+v", n)
	}
	if err := os.Rename(away, d.usb); err != nil {
		t.Fatal(err)
	}
	p.svc.GuardTick(time.Now())
	p.issue(1)
	if got := dbFiles(t, p.db.BackupDir()); got != local {
		t.Fatalf("here %d, was %d", got, local)
	}

	// The backups outside are offered for a restore.
	b, err := p.svc.ListBackups()
	if err != nil || !slices.ContainsFunc(b.Files, func(f store.BackupFile) bool { return filepath.Dir(f.Path) == d.usb }) {
		t.Fatalf("%+v %v", b, err)
	}

	d.err = errors.New("no answer") // unknown must not stop a store
	p.svc.AgeExternal(48 * time.Hour)
	p.issue(1)
	d.err = nil
}

// Low but not at the limit: straight to the drive, and here only while the drive is away.
func TestLowDiskWritesOutside(t *testing.T) {
	const op = "op-demo-cashier"
	p := newPC(t, 1)
	d := &disk{free: 500 * mb, usb: t.TempDir()}
	d.put(p.svc)
	local := func() int { return dbFiles(t, p.db.BackupDir()) }
	if err := p.svc.SetSecondBackupFolder(d.usb, op); err != nil {
		t.Fatal(err)
	}
	if local() != 0 || dbFiles(t, d.usb) != 1 {
		t.Fatalf("here %d", local())
	}
	if err := os.Rename(d.usb, d.usb+"-away"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.svc.BackupFiscalDB(op); err != nil {
		t.Fatal(err)
	}
	if n := p.notice(); local() != 1 || !n.BackupLate {
		t.Fatalf("here %d %+v", local(), n)
	}
	if err := os.Rename(d.usb+"-away", d.usb); err != nil {
		t.Fatal(err)
	}
}

// Every kind of document asks for room; annulling one does not need any.
func TestNoRoomForAnyDocument(t *testing.T) {
	db, svc := seedService(t)
	inv, err := issueOrder(svc, manualOrder("a", "FT"))
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.StartDatabaseGuard(nil); err != nil {
		t.Fatal(err)
	}
	defer svc.StopDatabaseGuard()
	d := &disk{free: 10 * mb}
	d.put(svc)
	const numbers = `SELECT group_concat(last_number) FROM (SELECT last_number FROM series ORDER BY id)`
	before := queryText(t, db, numbers)
	full := func(name string, err error) {
		t.Helper()
		if r := refusal.As(err); r == nil || r.Code != refusal.StorageFull {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, dt := range []string{"FT", "FS", "FR", "PF", "CM", "GR"} {
		_, err := issueOrder(svc, manualOrder("s-"+dt, dt))
		full(dt, err)
	}
	_, err = credit(svc, "nc", inv.DocumentID, byAmount("1.00"))
	full("NC", err)
	_, err = debit(svc, "nd", inv.DocumentID, "1.00")
	full("ND", err)
	mustEqual(t, "numbers", queryText(t, db, numbers), before)
	if again, err := issueOrder(svc, manualOrder("a", "FT")); err != nil || again.DocumentID != inv.DocumentID {
		t.Fatalf("a repeat of an issued request: %v", err)
	}
	if _, err := annul(svc, "x", inv.DocumentID); err != nil {
		t.Fatal(err)
	}
}

// A restaurant bill is not refused: it stays pending and is issued with the first pull after the export.
func TestRestaurantBillWaitsForRoom(t *testing.T) {
	db, svc := seedService(t)
	if err := svc.StartDatabaseGuard(nil); err != nil {
		t.Fatal(err)
	}
	defer svc.StopDatabaseGuard()
	d := &disk{free: 10 * mb, usb: t.TempDir()}
	d.put(svc)
	jobs := []billsync.CloudJob{jobOf(t, ticketOf(t, "t-1", "FS", "M|Menu|13.00|1|20.00|20.00|0.00|20.00")),
		jobOf(t, ticketOf(t, "t-2", "FS", "M|Menu|13.00|1|20.00|20.00|0.00|20.00"))}
	acks := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]any{"jobs": jobs})
			return
		}
		acks++
	}))
	defer srv.Close()
	pull := (&billsync.Puller{APIBase: srv.URL, JWT: "test", ProcessJob: svc.ProcessBillSyncJob}).PullAndIngest
	if n, err := pull(context.Background()); err != nil || n != 0 || acks != 0 {
		t.Fatalf("n=%d acks=%d %v", n, acks, err)
	}
	if err := svc.SetSecondBackupFolder(d.usb, "op-demo-cashier"); err != nil {
		t.Fatal(err)
	}
	if n, err := pull(context.Background()); err != nil || n != 2 || acks != 2 {
		t.Fatalf("n=%d acks=%d %v", n, acks, err)
	}
	mustEqual(t, "invoices", queryText(t, db, `SELECT COUNT(*) FROM invoices`), "2")
}
