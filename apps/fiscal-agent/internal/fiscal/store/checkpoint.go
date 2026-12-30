package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Checkpoint is what the database looked like when the program last saw it, kept outside the database.
// Compared at the next start it shows a backup put back or data changed by another program
// (Despacho 8632/2014 3.1.3).
type Checkpoint struct {
	Version int                `json:"v"`
	Nonce   string             `json:"nonce"`          // equals fiscal_meta db_nonce unless the file was swapped
	Prev    string             `json:"prev,omitempty"` // set only while the nonce is being replaced
	At      string             `json:"at"`
	Series  []CheckpointSeries `json:"series"`
	Events  []IntegrityEvent   `json:"events,omitempty"` // an older database put back does not know the latest ones
}

const (
	checkpointVersion = 5
	digestVersion     = 5 // first checkpoint version with today's signedDocuments: older digests cannot be compared
	annulmentVersion  = 4 // first one whose Annulled holds only what this program annulled
)

// CheckpointSeries is a series and what its documents were.
type CheckpointSeries struct {
	Series
	ID       string  `json:"id"`
	LastHash string  `json:"last_hash"`
	Digest   string  `json:"digest"`
	Annulled []int64 `json:"annulled,omitempty"`
	// Annulments this program was about to make: a power cut leaves open whether they were.
	Annulling []int64 `json:"annulling,omitempty"`
}

// noNonce is Checkpoint.Prev while the database gets its first nonce.
const noNonce = "none"

// sameDatabase tells whether nonce, read from the database, belongs to this checkpoint.
func (c *Checkpoint) sameDatabase(nonce string) bool {
	if nonce == "" {
		nonce = noNonce
	}
	return nonce == c.Nonce || nonce == c.Prev
}

func (c *CheckpointSeries) place() scanFrom { return scanFrom{c.LastNumber, c.LastHash, c.Digest} }

func (c *CheckpointSeries) setPlace(p scanFrom) {
	c.LastNumber, c.LastHash, c.Digest = p.number, p.hash, p.digest
}

// Kinds of IntegrityEvent.
const (
	EventRestore = "restore" // a backup was put back, here or by copying files
	EventMoved   = "moved"   // the backup made for a new PC was put into use there
	EventMissing = "missing" // documents disappeared from the database in use
	EventBroken  = "broken"  // numbers, chain or signatures do not hold
	EventChanged = "changed" // content of an issued document is not what it was
	EventReport  = "report"  // the producer's technical report on alterations (DL 28/2019 art. 11.º 2 c)
	EventSeen    = "seen"    // an administrator took note
)

// IntegrityEvent is a permanent record; the ID follows from what happened.
type IntegrityEvent struct {
	ID         string          `json:"id"`
	At         string          `json:"at"`
	Kind       string          `json:"kind"`
	OperatorID string          `json:"operator_id,omitempty"`
	Reason     string          `json:"reason,omitempty"`
	Detail     IntegrityDetail `json:"detail"`
}

// IntegrityDetail says what an event is about.
type IntegrityDetail struct {
	File   string        `json:"file,omitempty"` // the backup restored from Admin
	Series []EventSeries `json:"series,omitempty"`
	Seen   []string      `json:"seen,omitempty"`   // event IDs
	Report string        `json:"report,omitempty"` // the file as imported
}

// EventSeries is one series in an event.
type EventSeries struct {
	Code         string  `json:"series_code"`
	DocumentType string  `json:"document_type"`
	Issued       int64   `json:"issued"`                  // highest number known to have been issued
	Kept         int64   `json:"kept"`                    // highest number still in the database
	LostAnnulled []int64 `json:"lost_annulled,omitempty"` // were annulled and are valid now
	NewAnnulled  []int64 `json:"new_annulled,omitempty"`  // annulled by another program
	Problem      string  `json:"problem,omitempty"`
	FirstBad     int64   `json:"first_bad,omitempty"`
	Bad          int     `json:"bad,omitempty"`
}

// newIntegrityEvent derives the ID from key, so finding the same thing again adds nothing.
func newIntegrityEvent(kind string, detail IntegrityDetail, key ...any) IntegrityEvent {
	sum := sha256.Sum256(fmt.Appendln([]byte(kind), key...))
	return IntegrityEvent{ID: hex.EncodeToString(sum[:16]), At: time.Now().UTC().Format(time.RFC3339), Kind: kind, Detail: detail}
}

// addIntegrityEvents is the ONLY write to integrity_events; an event already there stays as it is.
func (d *DB) addIntegrityEvents(events ...IntegrityEvent) error {
	for _, e := range events {
		detail, _ := json.Marshal(e.Detail)
		if _, err := d.SQL.Exec(`INSERT OR IGNORE INTO integrity_events (id, at, kind, operator_id, reason, detail_json) VALUES (?, ?, ?, ?, ?, ?)`,
			e.ID, e.At, e.Kind, e.OperatorID, e.Reason, string(detail)); err != nil {
			return fmt.Errorf("store: integrity event: %w", err)
		}
	}
	return nil
}

// IntegrityEvents returns every event, newest first.
func (d *DB) IntegrityEvents() ([]IntegrityEvent, error) { return integrityEvents(d.SQL, "") }

func integrityEvents(q querier, where string) ([]IntegrityEvent, error) {
	rows, err := q.Query(`SELECT id, at, kind, operator_id, reason, detail_json FROM integrity_events ` + where + ` ORDER BY at DESC, rowid DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IntegrityEvent{}
	for rows.Next() {
		var e IntegrityEvent
		var detail string
		if err := rows.Scan(&e.ID, &e.At, &e.Kind, &e.OperatorID, &e.Reason, &detail); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(detail), &e.Detail); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// MarkIntegrityEventsSeen records that an administrator took note of these events.
func (d *DB) MarkIntegrityEventsSeen(ids []string, operatorID string) error {
	e := newIntegrityEvent(EventSeen, IntegrityDetail{Seen: ids}, ids)
	e.OperatorID = operatorID
	return d.addIntegrityEvents(e)
}

const (
	metaKeyNonce    = "db_nonce"    // see Checkpoint.Nonce
	metaKeyHandover = "db_handover" // set when the PC gave up its signing key for another one
)

func (d *DB) meta(key string) (string, error) {
	var v string
	err := d.SQL.QueryRow(`SELECT value FROM fiscal_meta WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (d *DB) setMeta(key, value string) error {
	_, err := d.SQL.Exec(`INSERT INTO fiscal_meta (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, time.Now().UTC().Format(time.RFC3339))
	return err
}

// MarkHandover lets the next backup go on with the same series on another PC: this one can no longer sign.
func (d *DB) MarkHandover() error {
	return d.setMeta(metaKeyHandover, time.Now().UTC().Format(time.RFC3339))
}

// RestoreRequest is a restore asked for in Admin, carried across the restart.
type RestoreRequest struct {
	ID         string `json:"id"`
	File       string `json:"file"`
	OperatorID string `json:"operator_id"`
	Reason     string `json:"reason"`
	At         string `json:"at"`
}

// CheckDatabase compares the database with the last checkpoint (nil: none on this PC), records what it
// finds, suspends the series whose documents were lost, and returns the new checkpoint with the report on it. The caller
// replaces the nonce with RotateCheckpoint. Repeating it after a power cut changes nothing.
func (d *DB) CheckDatabase(old *Checkpoint, restore *RestoreRequest) (*Checkpoint, *SeriesIntegrityReport, error) {
	nonce, err := d.meta(metaKeyNonce)
	if err != nil {
		return nil, nil, err
	}
	handover, err := d.meta(metaKeyHandover)
	if err != nil {
		return nil, nil, err
	}
	if old != nil {
		if err := d.addIntegrityEvents(old.Events...); err != nil {
			return nil, nil, err
		}
	}
	known := map[string]*CheckpointSeries{}
	marks := map[string]int64{}
	knownDocuments := false
	if old != nil {
		for i := range old.Series {
			s := &old.Series[i]
			known[s.ID], marks[s.ID] = s, s.LastNumber
			knownDocuments = knownDocuments || s.LastNumber > 0
		}
	}
	rep, err := d.VerifySeriesIntegrity(VerifySeriesIntegrityOptions{BlockOnFail: true, marks: marks})
	if err != nil {
		return nil, nil, err
	}

	swapped := restore != nil
	if old == nil {
		swapped = swapped || nonce != ""
	} else {
		swapped = swapped || !old.sameDatabase(nonce)
	}
	switch {
	case swapped && handover != "" && !knownDocuments:
		err = d.recordRestore(EventMoved, nonce, old, rep, restore)
	case swapped:
		err = d.recordRestore(EventRestore, nonce, old, rep, restore)
	case old != nil:
		err = d.recordChanges(old, rep)
	}
	if err != nil {
		return nil, nil, err
	}

	next := &Checkpoint{Version: checkpointVersion, Nonce: nonce}
	if err := d.fillCheckpoint(next, rep); err != nil {
		return nil, nil, err
	}
	return next, rep, nil
}

// recordRestore records an older or foreign copy of the database put into use. After EventRestore every
// series with documents may have lost some, so none may go on (2.5.1).
func (d *DB) recordRestore(kind, nonce string, old *Checkpoint, rep *SeriesIntegrityReport, restore *RestoreRequest) error {
	var detail IntegrityDetail
	was := ""
	present := map[string]SeriesIntegrityRow{}
	for _, r := range rep.Series {
		present[r.SeriesID] = r
	}
	known := map[string]CheckpointSeries{}
	if old != nil {
		was = old.Nonce
		for _, s := range old.Series {
			known[s.ID] = s
		}
	}
	tx, err := d.SQL.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC().Format(time.RFC3339)
	if kind == EventRestore {
		for _, r := range rep.Series {
			k := known[r.SeriesID]
			issued := max(r.LastNumber, r.ExpectedNumber, k.LastNumber, k.IssuedLastNumber)
			if issued == 0 {
				continue // never used
			}
			detail.Series = append(detail.Series, EventSeries{Code: r.SeriesCode, DocumentType: r.DocumentType, Issued: issued,
				Kept: r.ExpectedNumber, LostAnnulled: lostAnnulments(k.Annulled, r.scan)})
			if r.Status == seriesClosed {
				continue
			}
			if k.Closed() {
				// Closed after the backup was made: it stays closed.
				_, err = tx.Exec(`UPDATE series SET status = 'CLOSED', closed_at = ?, closed_by = (SELECT id FROM operators WHERE id = ?), closed_reason = ?,
					closed_last_number = ?, at_closed_at = NULLIF(?, ''), updated_at = ? WHERE id = ?`,
					k.ClosedAt, k.ClosedBy, k.ClosedReason, k.ClosedLastNumber, k.ATClosedAt, now, r.SeriesID)
			} else {
				_, err = tx.Exec(`UPDATE series SET status = 'SUSPENDED', issued_last_number = ?, updated_at = ? WHERE id = ?`, issued, now, r.SeriesID)
			}
			if err != nil {
				return err
			}
		}
		// Registered after the backup was made: known to AT, so it has to come back to be closed.
		for _, k := range known {
			if _, ok := present[k.ID]; ok || (k.LastNumber == 0 && k.IssuedLastNumber == 0) {
				continue
			}
			issued := max(k.LastNumber, k.IssuedLastNumber)
			detail.Series = append(detail.Series, EventSeries{Code: k.Code, DocumentType: k.DocumentType, Issued: issued, LostAnnulled: k.Annulled})
			status := seriesSuspended
			if k.Closed() {
				status = seriesClosed
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO series (id, store_id, document_type, series_code, purpose, validation_code, fiscal_year,
				last_number, last_hash, status, registered_at, created_at, updated_at, issued_last_number,
				closed_at, closed_by, closed_reason, closed_last_number, at_closed_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, 0, '', ?, NULLIF(?, ''), ?, ?, ?,
				NULLIF(?, ''), (SELECT id FROM operators WHERE id = ?), NULLIF(?, ''), NULLIF(?, 0), NULLIF(?, ''))`,
				k.ID, k.StoreID, k.DocumentType, k.Code, k.Purpose, k.ValidationCode, k.FiscalYear, status, k.RegisteredAt, now, now, issued,
				k.ClosedAt, k.ClosedBy, k.ClosedReason, k.ClosedLastNumber, k.ATClosedAt); err != nil {
				return err
			}
		}
	}
	slices.SortFunc(detail.Series, func(a, b EventSeries) int { return strings.Compare(a.Code, b.Code) })
	if err := tx.Commit(); err != nil {
		return err
	}
	e := newIntegrityEvent(kind, detail, was, nonce)
	if restore != nil {
		e = newIntegrityEvent(kind, detail, restore.ID)
		e.OperatorID, e.Reason, e.Detail.File = restore.OperatorID, restore.Reason, restore.File
	}
	return d.addIntegrityEvents(e)
}

// recordChanges compares the database in use with what it was when the program last saw it.
func (d *DB) recordChanges(old *Checkpoint, rep *SeriesIntegrityReport) error {
	present := map[string]SeriesIntegrityRow{}
	for _, r := range rep.Series {
		present[r.SeriesID] = r
	}
	var missing, changed []EventSeries
	for _, k := range old.Series {
		r, ok := present[k.ID]
		if !ok {
			if k.LastNumber > 0 {
				missing = append(missing, EventSeries{Code: k.Code, DocumentType: k.DocumentType, Issued: k.LastNumber})
			}
			continue
		}
		e := EventSeries{Code: r.SeriesCode, DocumentType: r.DocumentType, Issued: max(k.LastNumber, r.ExpectedNumber), Kept: r.ExpectedNumber,
			LostAnnulled: lostAnnulments(k.Annulled, r.scan)}
		if old.Version >= annulmentVersion {
			e.NewAnnulled = newAnnulments(&k, r.scan)
		}
		if r.scan.mark.hash != k.LastHash {
			missing = append(missing, e)
			if r.Status != seriesClosed {
				if _, err := d.SQL.Exec(`UPDATE series SET status = 'SUSPENDED', issued_last_number = ? WHERE id = ?`, e.Issued, k.ID); err != nil {
					return err
				}
			}
		} else if (old.Version >= digestVersion && r.scan.mark.digest != k.Digest) || len(e.LostAnnulled) > 0 || len(e.NewAnnulled) > 0 {
			changed = append(changed, e)
		}
	}
	var events []IntegrityEvent
	if missing != nil {
		events = append(events, newIntegrityEvent(EventMissing, IntegrityDetail{Series: missing}, old.At))
	}
	if changed != nil {
		events = append(events, newIntegrityEvent(EventChanged, IntegrityDetail{Series: changed}, old.At))
	}
	return d.addIntegrityEvents(events...)
}

// lostAnnulments returns the documents that were annulled and no longer are.
func lostAnnulments(was []int64, scan *documentScan) []int64 {
	var out []int64
	for _, n := range was {
		if n <= scan.end.number && !slices.Contains(scan.annulled, n) {
			out = append(out, n)
		}
	}
	return out
}

// newAnnulments returns the documents annulled without this program having said so.
func newAnnulments(was *CheckpointSeries, scan *documentScan) []int64 {
	var out []int64
	for _, n := range scan.annulled {
		if !slices.Contains(was.Annulled, n) && !slices.Contains(was.Annulling, n) {
			out = append(out, n)
		}
	}
	return out
}

func (d *DB) fillCheckpoint(c *Checkpoint, rep *SeriesIntegrityReport) error {
	list, err := allSeries(d.SQL)
	if err != nil {
		return err
	}
	scans := map[string]*documentScan{}
	for _, r := range rep.Series {
		scans[r.SeriesID] = r.scan
	}
	for _, s := range list {
		k := CheckpointSeries{Series: s, ID: s.ID}
		k.LastNumber = 0
		if scan := scans[s.ID]; scan != nil {
			k.setPlace(scan.end)
			k.Annulled = scan.annulled
		}
		c.Series = append(c.Series, k)
	}
	return d.stampCheckpoint(c)
}

func (d *DB) stampCheckpoint(c *Checkpoint) (err error) {
	c.At = time.Now().UTC().Format(time.RFC3339Nano)
	c.Events, err = d.IntegrityEvents()
	return err
}

// ExtendCheckpoint adds what was issued since. It never goes back: documents that disappeared meanwhile
// stay in the checkpoint, so the next CheckDatabase reports them.
func (d *DB) ExtendCheckpoint(c *Checkpoint) error {
	list, err := allSeries(d.SQL)
	if err != nil {
		return err
	}
	next := make([]CheckpointSeries, 0, len(list))
	for _, s := range list {
		k := CheckpointSeries{Series: s, ID: s.ID}
		k.LastNumber = 0
		if i := slices.IndexFunc(c.Series, func(o CheckpointSeries) bool { return o.ID == s.ID }); i >= 0 {
			k.setPlace(c.Series[i].place())
			k.Annulled, k.Annulling = c.Series[i].Annulled, c.Series[i].Annulling
		}
		if s.LastNumber > k.LastNumber {
			scan, err := scanDocuments(d.SQL, s.ID, k.place(), 0, nil)
			if err != nil {
				return err
			}
			k.setPlace(scan.end)
		}
		next = append(next, k)
	}
	for _, o := range c.Series {
		if !slices.ContainsFunc(next, func(k CheckpointSeries) bool { return k.ID == o.ID }) {
			next = append(next, o)
		}
	}
	c.Series = next
	return d.stampCheckpoint(c)
}

// AnnounceAnnulments notes what is about to be annulled. Save the checkpoint before it happens.
func (c *Checkpoint) AnnounceAnnulments(list []Annulment) {
	for _, a := range list {
		if i := slices.IndexFunc(c.Series, func(s CheckpointSeries) bool { return s.ID == a.SeriesID }); i >= 0 {
			c.Series[i].Annulling = append(slices.Clone(c.Series[i].Annulling), a.Number)
		}
	}
}

// SettleAnnulments replaces what was announced by what became of it.
func (d *DB) SettleAnnulments(c *Checkpoint, list []Annulment) error {
	for _, a := range list {
		i := slices.IndexFunc(c.Series, func(s CheckpointSeries) bool { return s.ID == a.SeriesID })
		if i < 0 {
			continue
		}
		var done bool
		if err := d.SQL.QueryRow(`SELECT document_status = 'A' FROM invoices WHERE series_id = ? AND sequence_number = ?`, a.SeriesID, a.Number).Scan(&done); err != nil {
			return err
		}
		k := &c.Series[i]
		if at := slices.Index(k.Annulling, a.Number); at >= 0 {
			k.Annulling = slices.Delete(slices.Clone(k.Annulling), at, at+1)
		}
		if at, known := slices.BinarySearch(k.Annulled, a.Number); done && !known {
			k.Annulled = slices.Insert(slices.Clone(k.Annulled), at, a.Number)
		}
	}
	return nil
}

// KeepAnnounced carries what is being annulled right now into the checkpoint of a check while running.
func (c *Checkpoint) KeepAnnounced(old *Checkpoint) {
	for i := range c.Series {
		if at := slices.IndexFunc(old.Series, func(s CheckpointSeries) bool { return s.ID == c.Series[i].ID }); at >= 0 {
			c.Series[i].Annulling = old.Series[at].Annulling
		}
	}
}

// RotateCheckpoint gives database and checkpoint a new common nonce, so that every copy made before is
// recognised when it is put back. save must be durable; a power cut in between leaves Prev, which still
// matches the database.
func (d *DB) RotateCheckpoint(c *Checkpoint, save func(*Checkpoint) error) error {
	current, err := d.meta(metaKeyNonce)
	if err != nil {
		return err
	}
	c.Prev, c.Nonce = current, uuid.NewString()
	if current == "" {
		c.Prev = noNonce
	}
	if err := save(c); err != nil {
		return err
	}
	if err := d.setMeta(metaKeyNonce, c.Nonce); err != nil {
		return err
	}
	c.Prev = ""
	return save(c)
}

// Changes grows with every write to the database.
func (d *DB) Changes() (n int64, err error) {
	err = d.SQL.QueryRow(`SELECT total_changes()`).Scan(&n)
	return n, err
}
