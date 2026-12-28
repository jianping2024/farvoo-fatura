package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

// Upgrading a store that already issues: nothing issued changes, everybody chooses a PIN once, and a
// ticket still has at most one valid sale.
func TestMigrate026KeepsExistingData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	raw, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(0)")
	if err != nil {
		t.Fatal(err)
	}
	raw.SetMaxOpenConns(1)
	exec := func(db *sql.DB, q string) error { _, err := db.Exec(q); return err }
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(exec(raw, `CREATE TABLE schema_migrations (version TEXT PRIMARY KEY NOT NULL, applied_at TEXT NOT NULL)`))
	entries, err := migrationFS.ReadDir("migrations")
	must(err)
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".sql") || e.Name() >= "026" {
			continue
		}
		body, err := migrationFS.ReadFile("migrations/" + e.Name())
		must(err)
		must(exec(raw, string(body)))
		must(exec(raw, `INSERT INTO schema_migrations VALUES ('`+e.Name()+`', 'x')`))
	}
	sale := func(id, status string, no int) string {
		n := string(rune('0' + no))
		return `INSERT INTO invoices (id, store_id, document_type, series_id, series_code, sequence_number, invoice_no, atcud, hash, hash_control,
			signing_key_version, previous_hash, qr_content, invoice_date, system_entry_date, document_status, print_status, gross_total, net_total,
			tax_payable, source_id, software_certificate_number, credited_gross_total, source_system, scope_type, scope_id, fiscal_purpose, created_at)
			VALUES ('` + id + `','s1','FT','ser-1','FT2026',` + n + `,'FT FT2026/` + n + `','A-` + n + `','h',1,1,'','qr','2026-12-25','2026-12-25T10:00:00',
			'` + status + `','PRINTED','30.00','24.39','5.61','op-1','0','0.00','farvoo','ticket','ticket-1','sale','x')`
	}
	must(exec(raw, `INSERT INTO series (id, store_id, document_type, series_code, validation_code, fiscal_year, last_number, status, created_at, updated_at)
		VALUES ('ser-1','s1','FT','FT2026','VAL',2026,1,'ACTIVE','x','x')`))
	must(exec(raw, `INSERT INTO operators (id, mesa_user_id, store_id, role, display_name, pin_hash, created_at, updated_at) VALUES ('op-1','m-1','s1','admin','Op','h','x','x')`))
	must(exec(raw, sale("old", "SIGNED", 1)))
	must(raw.Close())

	db, err := Open(path)
	must(err)
	defer db.Close()
	var status, qr, must1 string
	var replaces, supply sql.NullString
	must(db.SQL.QueryRow(`SELECT document_status, qr_content, replaces_invoice_id, supply_date FROM invoices WHERE id = 'old'`).Scan(&status, &qr, &replaces, &supply))
	must(db.SQL.QueryRow(`SELECT pin_must_change FROM operators WHERE id = 'op-1'`).Scan(&must1))
	if status != "SIGNED" || qr != "qr" || replaces.Valid || supply.Valid || must1 != "1" {
		t.Fatalf("after upgrade: %s %s %v %v pin_must_change=%s", status, qr, replaces, supply, must1)
	}
	if exec(db.SQL, sale("twin", "SIGNED", 2)) == nil {
		t.Fatal("two valid sales for one ticket")
	}
	must(exec(db.SQL, `UPDATE invoices SET document_status = 'A' WHERE id = 'old'`))
	must(exec(db.SQL, sale("new", "SIGNED", 2)))
}
