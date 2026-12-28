package store

import (
	"path/filepath"
	"testing"
)

// The new table and column appear, and opening the same database again changes nothing.
func TestMigrate027(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f.db")
	for i := 0; i < 2; i++ {
		db, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		var n int
		if err := db.SQL.QueryRow(`SELECT (SELECT COUNT(*) FROM invoice_consulta_references) +
			(SELECT COUNT(*) FROM invoices WHERE previous_consulta_id IS NOT NULL)`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%d %v", n, err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
