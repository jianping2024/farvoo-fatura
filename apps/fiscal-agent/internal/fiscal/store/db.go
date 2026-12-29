package store

import (
	"database/sql"
	"embed"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// DB wraps SQLite access for fiscal authority.
type DB struct {
	SQL *sql.DB
	// Path is the SQLite file path passed to Open (for VACUUM INTO backup).
	Path string

	clock   clockGuard
	storage atomic.Pointer[func() error]

	annulments atomic.Pointer[func([]Annulment) (func(), error)] // see announceAnnulment
}

// Open opens (or creates) the fiscal SQLite file and applies migrations.
func Open(path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil && filepath.Dir(path) != "." && filepath.Dir(path) != "" {
		return nil, err
	}
	dsn := path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1) // serialize writers; series lock + IMMEDIATE
	d := &DB{SQL: sqlDB, Path: path}
	if err := d.backupBeforeUpgrade(); err != nil {
		// A full disk must not keep the store closed: each migration is a transaction of its own.
		log.Printf("store: no backup before the upgrade: %v", err)
	}
	if err := d.Migrate(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	if _, err := d.PurgeExpiredAuditLogs(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("store: purge audit_log: %w", err)
	}
	return d, nil
}

// SetStorageGate sets what is asked before a new document: is there room to keep it? nil: nobody.
func (d *DB) SetStorageGate(gate func() error) {
	if gate == nil {
		d.storage.Store(nil)
		return
	}
	d.storage.Store(&gate)
}

func (d *DB) assertStorage() error {
	if gate := d.storage.Load(); gate != nil {
		return (*gate)()
	}
	return nil
}

// Close closes the underlying connection.
func (d *DB) Close() error {
	if d == nil || d.SQL == nil {
		return nil
	}
	return d.SQL.Close()
}

// Migrate applies embedded SQL migrations once (tracked in schema_migrations).
func (d *DB) Migrate() error {
	if _, err := d.SQL.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version TEXT PRIMARY KEY NOT NULL,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return err
	}
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		return err
	}
	fkDisabled := false
	defer func() {
		if fkDisabled {
			_, _ = d.SQL.Exec(`PRAGMA foreign_keys = ON`)
		}
	}()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		var exists int
		err := d.SQL.QueryRow(`SELECT COUNT(1) FROM schema_migrations WHERE version = ?`, e.Name()).Scan(&exists)
		if err != nil {
			return err
		}
		if exists > 0 {
			continue
		}
		if !fkDisabled {
			if _, err := d.SQL.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
				return fmt.Errorf("store: disable foreign_keys for migrate: %w", err)
			}
			fkDisabled = true
		}
		body, err := migrationFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			return err
		}
		tx, err := d.SQL.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(body)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("store: migrate %s: %w", e.Name(), err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES (?, datetime('now'))`, e.Name()); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	if fkDisabled {
		if err := d.checkForeignKeys(); err != nil {
			return err
		}
	}
	return nil
}

// backupBeforeUpgrade makes a backup when a database in use is about to get new migrations.
func (d *DB) backupBeforeUpgrade() error {
	var used int
	if err := d.SQL.QueryRow(`SELECT COUNT(1) FROM sqlite_master WHERE name = 'invoices'`).Scan(&used); err != nil || used == 0 {
		return err
	}
	if err := d.SQL.QueryRow(`SELECT COUNT(1) FROM invoices`).Scan(&used); err != nil || used == 0 {
		return err
	}
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		return err
	}
	for _, e := range entries {
		var done int
		if err := d.SQL.QueryRow(`SELECT COUNT(1) FROM schema_migrations WHERE version = ?`, e.Name()).Scan(&done); err != nil {
			return err
		}
		if done == 0 {
			_, err := d.BackupFiscalDB(d.BackupDir(), BackupUpgrade)
			return err
		}
	}
	return nil
}

func (d *DB) checkForeignKeys() error {
	rows, err := d.SQL.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		return fmt.Errorf("store: foreign_key_check: %w", err)
	}
	defer rows.Close()
	if rows.Next() {
		var table, parent string
		var rowID int64
		var fkID int
		if err := rows.Scan(&table, &rowID, &parent, &fkID); err != nil {
			return fmt.Errorf("store: foreign_key_check violation: %w", err)
		}
		return fmt.Errorf("store: foreign_key_check violation: table=%s rowid=%d parent=%s fkid=%d", table, rowID, parent, fkID)
	}
	return rows.Err()
}
