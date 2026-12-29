package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/refusal"
)

// Why a backup was made; part of its file name.
const (
	BackupManual        = ""               // asked for; never removed by the program
	BackupAuto          = "auto"           // hourly and on exit
	BackupUpgrade       = "upgrade"        // before the tables change
	BackupBeforeRestore = "before-restore" // the database a restore replaced; never removed by the program
)

const (
	keepRecentBackups = 48
	keepDailyBackups  = 30 // days
	backupTimeLayout  = "20060102-150405"
	partSuffix        = ".part"
)

// BackupFile is one backup of this database.
type BackupFile struct {
	Name string    `json:"name"`
	Kind string    `json:"kind"`
	At   time.Time `json:"at"`
	Size int64     `json:"bytes"`
	Path string    `json:"path"`
}

func (d *DB) backupBase() string {
	return strings.TrimSuffix(filepath.Base(d.Path), filepath.Ext(d.Path))
}

// BackupDir is where backups go: next to the database.
func (d *DB) BackupDir() string { return filepath.Join(d.Dir(), "backups") }

// Dir is the folder of the database.
func (d *DB) Dir() string { return filepath.Dir(d.Path) }

func (d *DB) newBackupPath(dir, kind string) string {
	if kind != "" {
		kind += "-"
	}
	return filepath.Join(dir, fmt.Sprintf("%s-%s%s-%s.db", d.backupBase(), kind, time.Now().UTC().Format(backupTimeLayout), uuidShort()))
}

// BackupFiscalDB is the ONLY fiscal SQLite snapshot path (D6.3): VACUUM INTO a file in dir, under its own name only
// once it is complete. It reads through its own connection, so invoicing goes on meanwhile.
func (d *DB) BackupFiscalDB(dir, kind string) (*BackupFile, error) {
	if d == nil || d.SQL == nil {
		return nil, fmt.Errorf("store: db not open")
	}
	if strings.TrimSpace(d.Path) == "" {
		return nil, fmt.Errorf("store: db path unknown")
	}
	if dir == d.BackupDir() { // any other folder is somebody's: a missing one is a drive not plugged in
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	path := d.newBackupPath(dir, kind)
	if err := vacuumInto(d.Path, path); err != nil {
		return nil, err
	}
	return d.backupFile(path)
}

// vacuumInto writes a complete copy of the database at src to dst, or nothing.
func vacuumInto(src, dst string) error {
	db, err := sql.Open("sqlite", src+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	defer db.Close()
	part := dst + partSuffix
	defer os.Remove(part)
	_ = os.Remove(part)
	if _, err := db.Exec(`VACUUM INTO '` + strings.ReplaceAll(part, `'`, `''`) + `'`); err != nil {
		return fmt.Errorf("store: vacuum into: %w", err)
	}
	return publishPart(part, dst)
}

// publishPart flushes a finished .part file to disk and gives it its name.
func publishPart(part, dst string) error {
	f, err := os.OpenFile(part, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	err = errors.Join(f.Chmod(0o600), f.Sync(), f.Close())
	if err != nil {
		return err
	}
	return os.Rename(part, dst)
}

func (d *DB) backupFile(path string) (*BackupFile, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	for _, p := range []string{
		`^` + regexp.QuoteMeta(d.backupBase()) + `-(?:(auto|upgrade|before-restore)-)?(\d{8}-\d{6})-[0-9a-f]+\.db$`,
		`^fiscal-()(\d{8}-\d{6})-[0-9a-f]+\.db$`, // made by versions that did not name the database
	} {
		if m := regexp.MustCompile(p).FindStringSubmatch(fi.Name()); m != nil {
			at, err := time.Parse(backupTimeLayout, m[2])
			return &BackupFile{Name: fi.Name(), Kind: m[1], At: at, Size: fi.Size(), Path: path}, err
		}
	}
	return nil, fmt.Errorf("store: %s is not a backup of %s", fi.Name(), filepath.Base(d.Path))
}

// ListBackups returns this database's backups in dir, newest first. A missing dir has none.
func (d *DB) ListBackups(dir string) ([]BackupFile, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []BackupFile{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []BackupFile{}
	for _, e := range entries {
		if f, err := d.backupFile(filepath.Join(dir, e.Name())); err == nil && !e.IsDir() {
			out = append(out, *f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out, nil
}

// PruneBackups removes the program's own backups in dir beyond the newest 48 and the last one of each of
// the past 30 days.
func (d *DB) PruneBackups(dir string, now time.Time) error {
	files, err := d.ListBackups(dir)
	if err != nil {
		return err
	}
	var errs []error
	recent, days := 0, map[string]bool{}
	for _, f := range files {
		if f.Kind != BackupAuto && f.Kind != BackupUpgrade {
			continue
		}
		recent++
		day := f.At.Format(time.DateOnly)
		lastOfDay := !days[day] && now.Sub(f.At) < keepDailyBackups*24*time.Hour
		days[day] = true
		if recent > keepRecentBackups && !lastOfDay {
			errs = append(errs, os.Remove(f.Path))
		}
	}
	return errors.Join(errs...)
}

// CopyBackup puts a backup into another folder too.
func (d *DB) CopyBackup(f *BackupFile, dir string) error {
	src, err := os.Open(f.Path)
	if err != nil {
		return err
	}
	defer src.Close()
	dst := filepath.Join(dir, f.Name)
	part := dst + partSuffix
	defer os.Remove(part)
	out, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, src)
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	return publishPart(part, dst)
}

// stagedRestore is the checked copy that replaces the database at the next start.
func stagedRestore(dbPath string) string { return dbPath + ".restore" }

// DropStagedRestore gives up a restore while the database is still in place; false: it already moved.
func DropStagedRestore(dbPath string) bool {
	if _, err := os.Stat(dbPath); err != nil {
		return false
	}
	return os.Remove(stagedRestore(dbPath)) == nil
}

// StageRestore checks that the backup at path belongs to this store and AT environment and can be read by
// this program, and leaves a copy for ApplyStagedRestore.
func (d *DB) StageRestore(path, storeID, atEnv string) error {
	b, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=query_only(1)")
	if err != nil {
		return err
	}
	defer b.Close()
	unusable := func(format string, args ...any) error {
		return refusal.New(refusal.BackupUnusable, "store: backup %s: "+format, append([]any{filepath.Base(path)}, args...)...)
	}
	var state, env string
	if err := b.QueryRow(`PRAGMA integrity_check(1)`).Scan(&state); err != nil || state != "ok" {
		return unusable("integrity_check: %s %v", state, err)
	}
	if err := b.QueryRow(`SELECT value FROM fiscal_meta WHERE key = ?`, metaKeyATEnv).Scan(&env); err != nil || env != atEnv {
		return unusable("AT environment %q, not %q (%v)", env, atEnv, err)
	}
	const nifOf = `SELECT COALESCE((SELECT tax_registration_number FROM taxpayer_settings WHERE store_id = ?), '')`
	var theirs, ours string
	if err := b.QueryRow(nifOf, storeID).Scan(&theirs); err != nil {
		return unusable("%v", err)
	}
	if err := d.SQL.QueryRow(nifOf, storeID).Scan(&ours); err != nil {
		return err
	}
	if theirs == "" || (ours != "" && ours != theirs) {
		return unusable("another store or taxpayer")
	}
	rows, err := b.Query(`SELECT version FROM schema_migrations`)
	if err != nil {
		return unusable("%v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return unusable("%v", err)
		}
		if _, err := migrationFS.Open("migrations/" + v); err != nil {
			return unusable("made by a newer program (%s)", v)
		}
	}
	if err := rows.Err(); err != nil {
		return unusable("%v", err)
	}
	return vacuumInto(path, stagedRestore(d.Path))
}

// ApplyStagedRestore replaces the closed database with the staged copy and keeps the old one as a backup.
// It can be repeated after a power cut: the old file is moved first, and only while the copy waits.
func ApplyStagedRestore(dbPath string) error {
	staged := stagedRestore(dbPath)
	if _, err := os.Stat(staged); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	d := &DB{Path: dbPath}
	if err := os.MkdirAll(d.BackupDir(), 0o700); err != nil {
		return err
	}
	if _, err := os.Stat(dbPath); err == nil {
		kept := d.newBackupPath(d.BackupDir(), BackupBeforeRestore)
		if err := foldWAL(dbPath); errors.Is(err, errDatabaseInUse) {
			return err
		}
		if err := os.Rename(dbPath, kept); err != nil {
			return err
		}
		// Left only by a damaged database, which is what restores are for: keep its files together, unread.
		for _, suffix := range []string{"-wal", "-shm"} {
			if err := os.Rename(dbPath+suffix, kept+suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(dbPath + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return os.Rename(staged, dbPath)
}

var errDatabaseInUse = errors.New("store: another program has the database open")

// foldWAL writes the -wal file into the database file.
func foldWAL(dbPath string) error {
	db, err := sql.Open("sqlite", dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var busy, log, done int
	if err := db.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &log, &done); err != nil {
		return err
	}
	if busy != 0 {
		return errDatabaseInUse
	}
	return nil
}

func uuidShort() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%x", b)
}
