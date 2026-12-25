package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestPrintTemplatesLifecycle(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	// Initially empty.
	if _, err := db.GetActivePrintTemplate("store-1", "receipt_80mm"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	// First save creates version 1.
	row1, err := db.SaveActivePrintTemplate("store-1", "receipt_80mm", "前台省纸版", "compact", 1, `{"schema_version":1}`, 0, "op-1")
	if err != nil {
		t.Fatalf("save v1: %v", err)
	}
	if row1.Version != 1 || !row1.IsActive {
		t.Fatalf("unexpected v1 row: %+v", row1)
	}

	// Optimistic concurrency conflict.
	if _, err := db.SaveActivePrintTemplate("store-1", "receipt_80mm", "冲突版", "standard", 1, `{"schema_version":1}`, 99, "op-2"); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("expected ErrVersionConflict, got %v", err)
	}

	// Valid update bumps version to 2.
	row2, err := db.SaveActivePrintTemplate("store-1", "receipt_80mm", "大字版", "large_total", 1, `{"schema_version":1}`, 1, "op-2")
	if err != nil {
		t.Fatalf("save v2: %v", err)
	}
	if row2.Version != 2 || row2.Name != "大字版" || row2.ID != row1.ID {
		t.Fatalf("unexpected v2 row: %+v", row2)
	}

	got, err := db.GetActivePrintTemplate("store-1", "receipt_80mm")
	if err != nil {
		t.Fatalf("get active: %v", err)
	}
	if got.Version != 2 || got.BasePreset != "large_total" {
		t.Fatalf("unexpected active row: %+v", got)
	}

	// Reset clears custom template.
	if err := db.ResetActivePrintTemplate("store-1", "receipt_80mm"); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if _, err := db.GetActivePrintTemplate("store-1", "receipt_80mm"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after reset, got %v", err)
	}
}
