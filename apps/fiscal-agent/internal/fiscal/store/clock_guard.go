package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/refusal"
)

// ErrClockRollback is returned when the series already has a document of a later day: no document of an
// earlier day may follow it (Despacho 8632/2014, 3.4.2). Confirming the clock does not help.
var ErrClockRollback = errors.New("store: the series already has a document of a later day")

// Why the system clock needs a look before anything is issued.
const (
	ClockBehindLast      = "behind_last"      // earlier than the last document (3.4.3)
	ClockNetworkMismatch = "network_mismatch" // another day, or hours away from network time (3.4.2)
	ClockLongGap         = "long_gap"         // no network time, and days after the last document (3.4.2)
)

const (
	clockDrift      = 10 * time.Minute // tolerated whatever the date
	clockMaxOffset  = 2 * time.Hour
	clockMaxGap     = 72 * time.Hour
	clockConfirmFor = 12 * time.Hour
)

// ClockState compares the system clock with the last document and with network time. Reason is empty
// when nothing needs confirming.
type ClockState struct {
	Reason     string
	System     time.Time
	LastIssued time.Time // zero: nothing issued yet
	Network    time.Time // zero: unknown
}

// clockGuard remembers that an operator said the system clock is right.
type clockGuard struct {
	mu        sync.Mutex
	network   func() (time.Time, bool)
	confirmed time.Time // the system clock then
	since     time.Time // monotonic: shows whether the clock was changed again afterwards
}

// SetNetworkTime sets where network time comes from (netclock). Without it only documents are compared.
func (d *DB) SetNetworkTime(f func() (time.Time, bool)) {
	d.clock.mu.Lock()
	defer d.clock.mu.Unlock()
	d.clock.network = f
}

// ConfirmClock records that an operator checked the system clock. It holds until the clock is changed
// again, 12 hours pass or the program restarts.
func (d *DB) ConfirmClock(now time.Time) {
	d.clock.mu.Lock()
	defer d.clock.mu.Unlock()
	d.clock.confirmed, d.clock.since = now, time.Now()
}

func (g *clockGuard) isConfirmed(now time.Time) bool {
	if g.confirmed.IsZero() {
		return false
	}
	passed := time.Since(g.since)
	jump := now.Round(0).Sub(g.confirmed.Round(0).Add(passed))
	return passed < clockConfirmFor && jump.Abs() < clockDrift
}

type rowQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
}

// ClockState is what the Admin page shows; the gate below uses the same answer.
func (d *DB) ClockState(storeID string, now time.Time) (ClockState, error) {
	return d.clockState(d.SQL, storeID, now)
}

func (d *DB) clockState(q rowQuerier, storeID string, now time.Time) (ClockState, error) {
	st := ClockState{System: now}
	// created_at is UTC: the hour repeated when summer time ends is not a clock set back.
	var last, tz string
	if err := q.QueryRow(`SELECT COALESCE((SELECT MAX(created_at) FROM invoices WHERE store_id = ?1), ''),
		COALESCE((SELECT timezone FROM taxpayer_settings WHERE store_id = ?1), '')`, storeID).Scan(&last, &tz); err != nil {
		return st, fmt.Errorf("store: last document: %w", err)
	}
	if last != "" {
		t, err := time.Parse(time.RFC3339, last)
		if err != nil {
			return st, fmt.Errorf("store: last document: %w", err)
		}
		st.LastIssued = t
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}

	d.clock.mu.Lock()
	defer d.clock.mu.Unlock()
	networkKnown := false
	if d.clock.network != nil {
		st.Network, networkKnown = d.clock.network()
	}
	switch {
	case !st.LastIssued.IsZero() && now.Truncate(time.Second).Before(st.LastIssued):
		st.Reason = ClockBehindLast
	case networkKnown:
		off := now.Round(0).Sub(st.Network.Round(0)).Abs()
		otherDay := now.In(loc).Format(time.DateOnly) != st.Network.In(loc).Format(time.DateOnly)
		if off > clockMaxOffset || off > clockDrift && otherDay {
			st.Reason = ClockNetworkMismatch
		}
	case !st.LastIssued.IsZero() && now.Sub(st.LastIssued) > clockMaxGap:
		st.Reason = ClockLongGap
	}
	if d.clock.isConfirmed(now) {
		st.Reason = ""
	}
	return st, nil
}

// assertClock is the ONLY clock gate before a document is numbered, communicated to AT or annulled. now
// is in the store's timezone. docType is empty when no number is taken (annulment).
func (d *DB) assertClock(q rowQuerier, storeID, docType string, now time.Time) error {
	if docType != "" {
		var lastDay string
		if err := q.QueryRow(`SELECT COALESCE(MAX(i.invoice_date), '') FROM invoices i JOIN series s ON s.id = i.series_id
			WHERE s.store_id = ? AND s.document_type = ? AND s.status = 'ACTIVE'`, storeID, docType).Scan(&lastDay); err != nil {
			return fmt.Errorf("store: last day of series: %w", err)
		}
		if today := now.Format(time.DateOnly); today < lastDay {
			return fmt.Errorf("%w (today=%s last=%s)", ErrClockRollback, today, lastDay)
		}
	}
	st, err := d.clockState(q, storeID, now)
	if err != nil {
		return err
	}
	if st.Reason == "" {
		return nil
	}
	detail := []string{"computer " + now.Format("2006-01-02 15:04")}
	if !st.Network.IsZero() {
		detail = append(detail, "network "+st.Network.In(now.Location()).Format("2006-01-02 15:04"))
	}
	if !st.LastIssued.IsZero() {
		detail = append(detail, "last document "+st.LastIssued.In(now.Location()).Format("2006-01-02 15:04"))
	}
	return refusal.New(refusal.ClockUnverified,
		"the date or time of the invoicing computer may be wrong (%s): check it, confirm it in the invoicing program, then try again", strings.Join(detail, ", "))
}
