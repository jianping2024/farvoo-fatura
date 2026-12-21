package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// ErrClockRollback is returned when the system clock is earlier than the latest
// issued document's system_entry_date in the store (Option B: store-wide monotonic clock).
var ErrClockRollback = errors.New("store: system clock is earlier than last issued document")

// assertClockNotBeforeStoreLast is the ONLY clock-rollback gate for all document issuance paths.
// systemEntry must be formatted as YYYY-MM-DDTHH:MM:SS in the store's local timezone.
// Equality is allowed so back-to-back issues within the same second succeed.
func assertClockNotBeforeStoreLast(tx *sql.Tx, storeID, systemEntry string) error {
	var last string
	if err := tx.QueryRow(`SELECT COALESCE(MAX(system_entry_date), '') FROM invoices WHERE store_id = ?`, storeID).Scan(&last); err != nil {
		return fmt.Errorf("store: check latest system_entry_date: %w", err)
	}
	if last != "" && systemEntry < last {
		return fmt.Errorf("%w (current=%s last=%s)", ErrClockRollback, systemEntry, last)
	}
	return nil
}
