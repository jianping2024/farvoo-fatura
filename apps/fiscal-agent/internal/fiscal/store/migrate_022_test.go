package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrate022RebuildsNonEmptyInvoiceLines(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")

	// Apply all migrations prior to 022_invoice_ticket_v2.sql.
	raw, err := sql.Open("sqlite", dbPath+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	raw.SetMaxOpenConns(1)
	if _, err := raw.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version TEXT PRIMARY KEY NOT NULL,
		applied_at TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") || e.Name() >= "022_invoice_ticket_v2.sql" {
			continue
		}
		body, err := migrationFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := raw.Exec(string(body)); err != nil {
			t.Fatalf("apply %s: %v", e.Name(), err)
		}
		if _, err := raw.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES (?, datetime('now'))`, e.Name()); err != nil {
			t.Fatal(err)
		}
	}

	// Seed minimal parent rows + a legacy invoice_lines row + a child invoice_line_references row.
	if _, err := raw.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO invoice_lines (
		id, invoice_id, line_number, product_code, product_description, quantity, unit_of_measure,
		unit_price_gross, unit_price_net, line_gross, line_net, line_tax, vat_rate,
		tax_type, tax_country_region, tax_code, product_type
	) VALUES (
		'line-legacy-1', 'inv-legacy-1', 1, 'P1', 'Bacalhau', '2', 'UN',
		'15.00', '12.20', '30.00', '24.39', '5.61', '0.23',
		'IVA', 'PT', 'NOR', 'P'
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO invoice_line_references (
		id, credit_line_id, original_invoice_id, original_invoice_no, original_line_id, original_line_number, reason
	) VALUES (
		'ref-1', 'line-legacy-1', 'inv-legacy-1', 'FT 2026/1', 'line-orig-1', 1, 'test'
	)`); err != nil {
		t.Fatal(err)
	}
	// Insert matching parent invoice row so PRAGMA foreign_key_check passes strictly.
	if _, err := raw.Exec(`INSERT INTO invoices (
		id, store_id, document_type, series_id, series_code, sequence_number, invoice_no,
		atcud, hash, hash_control, signing_key_version, previous_hash, qr_content,
		invoice_date, system_entry_date, document_status, print_status,
		gross_total, net_total, tax_payable, source_id, software_certificate_number,
		credited_gross_total, created_at
	) VALUES (
		'inv-legacy-1', 's1', 'FT', 'ser-1', 'FT2026', 1, 'FT 2026/1',
		'A-1', 'h', 1, 1, '', '',
		'2026-12-25', '2026-12-25T10:00:00', 'SIGNED', 'PRINTED',
		'30.00', '24.39', '5.61', 'op-1', '0', '0.00', datetime('now')
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO series (
		id, store_id, document_type, series_code, validation_code, fiscal_year, last_number, status, created_at, updated_at
	) VALUES ('ser-1', 's1', 'FT', 'FT2026', 'VAL', 2026, 1, 'ACTIVE', datetime('now'), datetime('now'))`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO operators (
		id, mesa_user_id, store_id, role, display_name, created_at, updated_at
	) VALUES ('op-1', 'mesa-1', 's1', 'ADMIN', 'Op', datetime('now'), datetime('now'))`); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()

	// Upgrade via standard store.Open().
	db, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open(legacy.db) failed: %v", err)
	}
	defer db.Close()

	var before, discount, gross string
	if err := db.SQL.QueryRow(`SELECT line_before_discount, discount_amount, line_gross FROM invoice_lines WHERE id = 'line-legacy-1'`).
		Scan(&before, &discount, &gross); err != nil {
		t.Fatal(err)
	}
	if before != gross || before != "30.00" || discount != "0.00" {
		t.Fatalf("unexpected backfilled money: before=%q discount=%q gross=%q", before, discount, gross)
	}

	// Verify foreign_keys pragma is restored to ON.
	var fkOn int
	if err := db.SQL.QueryRow(`PRAGMA foreign_keys`).Scan(&fkOn); err != nil {
		t.Fatal(err)
	}
	if fkOn != 1 {
		t.Fatalf("expected PRAGMA foreign_keys=1 after Migrate, got %d", fkOn)
	}

	// Verify NOT NULL has no bogus default.
	if _, err := db.SQL.Exec(`INSERT INTO invoice_lines (
		id, invoice_id, line_number, product_code, product_description, quantity, unit_of_measure,
		unit_price_gross, unit_price_net, line_gross, line_net, line_tax, vat_rate,
		tax_type, tax_country_region, tax_code, product_type
	) VALUES (
		'line-bad', 'inv-legacy-1', 2, 'P2', 'Item', '1', 'UN',
		'10.00', '8.13', '10.00', '8.13', '1.87', '0.23',
		'IVA', 'PT', 'NOR', 'P'
	)`); err == nil {
		t.Fatal("expected INSERT omitting line_before_discount and discount_amount to fail NOT NULL constraint")
	}
}
