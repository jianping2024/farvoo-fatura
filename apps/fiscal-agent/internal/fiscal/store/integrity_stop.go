package store

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/techreport"
)

// querier reads from the database in use, a transaction or a snapshot.
type querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// stops tells whether data was altered. Putting a backup back is no alteration: it has its own rules
// (Despacho 8632/2014 2.5.1).
func (e *IntegrityEvent) stops() bool {
	return e.Kind == EventMissing || e.Kind == EventBroken || e.Kind == EventChanged
}

// openAlterations returns the alterations the producer has not reported on. The signature of a report is
// checked every time: a row written by another program opens nothing.
func openAlterations(q querier) ([]IntegrityEvent, error) {
	events, err := integrityEvents(q, `WHERE kind IN ('`+strings.Join([]string{EventMissing, EventBroken, EventChanged, EventReport}, `','`)+`')`)
	if err != nil {
		return nil, err
	}
	var reports []*techreport.Report
	for _, e := range events {
		if e.Kind == EventReport {
			if r, err := techreport.Open([]byte(e.Detail.Report)); err == nil {
				reports = append(reports, r)
			}
		}
	}
	return slices.DeleteFunc(events, func(e IntegrityEvent) bool {
		return !e.stops() || slices.ContainsFunc(reports, func(r *techreport.Report) bool { return r.Covers(e.ID) })
	}), nil
}

// OpenAlterations is what keeps the program stopped, newest first.
func (d *DB) OpenAlterations() ([]IntegrityEvent, error) { return openAlterations(d.SQL) }

// assertIntegrity is the ONLY rule for DL 28/2019 art. 11.º 2 c): after an alteration nothing is issued,
// recovered or annulled until the producer has reported on it.
func assertIntegrity(q querier) error {
	open, err := openAlterations(q)
	if err != nil {
		return err
	}
	if len(open) > 0 {
		return refusal.New(refusal.IntegrityStop, "store: issued data was altered (%s, %s): the producer's technical report is needed", open[0].Kind, open[0].At)
	}
	return nil
}

// ImportReport is the ONLY way out of the stop. The report must be about this store and about something
// still open.
func (d *DB) ImportReport(storeID, operatorID string, file []byte) error {
	r, err := techreport.Open(file)
	if err != nil {
		return refusal.New(refusal.ReportInvalid, "store: %v", err)
	}
	us, err := d.reportStore(storeID)
	if err != nil {
		return err
	}
	open, err := d.OpenAlterations()
	if err != nil {
		return err
	}
	if r.Anomaly.Store.StoreID != us.StoreID || r.Anomaly.Store.NIF != us.NIF ||
		!slices.ContainsFunc(open, func(e IntegrityEvent) bool { return r.Covers(e.ID) }) {
		return refusal.New(refusal.ReportNotForThis, "store: report %s is about %s, not about what is open here", r.Number, r.Anomaly.Store.StoreID)
	}
	e := newIntegrityEvent(EventReport, IntegrityDetail{Report: string(file)}, string(file))
	e.OperatorID, e.Reason = operatorID, r.Number
	return d.addIntegrityEvents(e)
}

func (d *DB) reportStore(storeID string) (techreport.Store, error) {
	s := techreport.Store{StoreID: storeID}
	err := d.SQL.QueryRow(`SELECT tax_registration_number, legal_name FROM taxpayer_settings WHERE store_id = ?`, storeID).Scan(&s.NIF, &s.Name)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return s, err
}

// compareFor limits the search through the backups, which may be on a slow drive.
const compareFor = 20 * time.Second

// Anomaly collects what is known about the open alterations, with the documents that differ from the
// newest backup made before.
func (d *DB) Anomaly(storeID string, backups []BackupFile) (*techreport.Anomaly, error) {
	open, err := d.OpenAlterations()
	if err != nil {
		return nil, err
	}
	a := &techreport.Anomaly{Format: techreport.AnomalyFormat, CreatedAt: time.Now().UTC().Format(time.RFC3339), Changes: []techreport.Change{}}
	if a.Store, err = d.reportStore(storeID); err != nil {
		return nil, err
	}
	type key struct{ docType, code string }
	series := map[key][]int64{} // numbers whose annulment was changed
	for _, e := range open {
		detail, err := json.Marshal(e.Detail)
		if err != nil {
			return nil, err
		}
		a.Findings = append(a.Findings, techreport.Finding{ID: e.ID, At: e.At, Kind: e.Kind, Detail: detail})
		for _, s := range e.Detail.Series {
			k := key{s.DocumentType, s.Code}
			series[k] = append(append(series[k], s.LostAnnulled...), s.NewAnnulled...)
		}
	}
	deadline := time.Now().Add(compareFor)
	err = d.snapshot(d.Path, func(now querier) error {
		for _, f := range backups {
			if len(series) == 0 {
				return nil
			}
			if time.Now().After(deadline) {
				a.ChangesNote = "not every backup was compared"
				return nil
			}
			_ = d.snapshot(f.Path, func(was querier) error { // one that cannot be read says nothing
				for k, annulled := range series {
					found, err := compareSeries(was, now, storeID, k.docType, k.code, annulled)
					if err != nil {
						return err
					}
					if len(found) == 0 {
						continue
					}
					delete(series, k)
					for i := range found {
						found[i].Backup = f.Name
					}
					a.Changes = append(a.Changes, found...)
				}
				return nil
			})
		}
		return nil
	})
	if len(series) > 0 && a.ChangesNote == "" {
		a.ChangesNote = "some series have no backup from before the alteration"
	}
	slices.SortStableFunc(a.Changes, func(x, y techreport.Change) int { return cmp.Compare(x.Document, y.Document) })
	return a, err
}

// snapshot reads a database file as it is at one moment, on a connection of its own: invoicing goes on.
func (d *DB) snapshot(path string, read func(querier) error) error {
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=query_only(1)")
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	return read(tx)
}

const maxChanges = 500 // per series

// compareSeries returns how the documents of a series differ from an earlier copy. Later ones are not in it.
func compareSeries(was, now querier, storeID, docType, code string, annulled []int64) ([]techreport.Change, error) {
	const idOf = `SELECT id FROM series WHERE store_id = ? AND document_type = ? AND series_code = ?`
	var id string
	if err := was.QueryRow(idOf, storeID, docType, code).Scan(&id); errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	before := map[int64][32]byte{}
	if err := readDocuments(was, id, 0, func(doc *signedDocument) bool {
		before[doc.number] = doc.sum()
		return true
	}); err != nil {
		return nil, err
	}
	var differ []int64
	if err := readDocuments(now, id, 0, func(doc *signedDocument) bool {
		if sum, ok := before[doc.number]; ok && (sum != doc.sum() || slices.Contains(annulled, doc.number)) {
			differ = append(differ, doc.number)
		}
		delete(before, doc.number)
		return true
	}); err != nil {
		return nil, err
	}
	for n := range before { // no longer there
		differ = append(differ, n)
	}
	slices.Sort(differ)
	var out []techreport.Change
	for _, n := range differ {
		if len(out) >= maxChanges {
			break
		}
		a, err := oneDocument(was, id, n)
		if err != nil {
			return nil, err
		}
		b, err := oneDocument(now, id, n)
		if err != nil {
			return nil, err
		}
		out = append(out, documentChanges(a, b, slices.Contains(annulled, n))...)
	}
	return out, nil
}

func oneDocument(q querier, seriesID string, number int64) (*signedDocument, error) {
	var out *signedDocument
	err := readDocuments(q, seriesID, number-1, func(doc *signedDocument) bool {
		if doc.number == number {
			out = doc.clone()
		}
		return false
	})
	return out, err
}

func documentChanges(was, now *signedDocument, annulment bool) []techreport.Change {
	if now == nil {
		return []techreport.Change{{Document: was.no, Field: "document", Was: "issued", Now: "missing"}}
	}
	var out []techreport.Change
	add := func(field, a, b string) {
		if a != b {
			out = append(out, techreport.Change{Document: was.no, Field: field, Was: a, Now: b})
		}
	}
	add("invoice_no", was.no, now.no)
	add("invoice_date", was.day, now.day)
	add("system_entry_date", was.entry, now.entry)
	add("gross_total", was.gross, now.gross)
	add("previous_hash", was.prev, now.prev)
	add("hash", was.hash, now.hash)
	if annulment {
		add("annulled", fmt.Sprint(was.annulled), fmt.Sprint(now.annulled))
	}
	columns := func(prefix string, names []string, a, b any) {
		x, _ := a.([]any)
		y, _ := b.([]any)
		if len(x) != len(names) || len(y) != len(names) { // a row more or less
			add(prefix+"row", plain(a), plain(b))
			return
		}
		for i, name := range names {
			add(prefix+name, plain(x[i]), plain(y[i]))
		}
	}
	rows := func(prefix string, names []string, a, b any) {
		x, _ := a.([]any)
		y, _ := b.([]any)
		at := func(list []any, i int) any {
			if i < len(list) {
				return list[i]
			}
			return nil
		}
		for i := range max(len(x), len(y)) {
			columns(fmt.Sprintf("%s %d · ", prefix, i+1), names, at(x, i), at(y, i))
		}
	}
	columns("", headColumns, decoded(was.head), decoded(now.head))
	columns("customer · ", customerColumns, decoded(was.customer), decoded(now.customer))
	rows("line", append(slices.Clone(lineColumns), "reference"), decoded(was.lines), decoded(now.lines))
	rows("payment", paymentColumns, decoded(was.payments), decoded(now.payments))
	add("settled_documents", string(was.links), string(now.links))
	return out
}

func decoded(raw []byte) any {
	var v any
	_ = json.Unmarshal(raw, &v)
	return v
}

func plain(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	}
	raw, _ := json.Marshal(v)
	return string(raw)
}

// Annulment is a document about to be annulled by this program.
type Annulment struct {
	SeriesID string
	Number   int64
}

// SetAnnulmentWatch sets who is told before a document is annulled and, by the function it returns,
// afterwards. nil: nobody.
func (d *DB) SetAnnulmentWatch(watch func([]Annulment) (func(), error)) {
	if watch == nil {
		d.annulments.Store(nil)
		return
	}
	d.annulments.Store(&watch)
}

// announceAnnulment must run before the transaction that annuls: an annulment nobody announced was made by
// another program. Call the returned function after the transaction, whatever became of it.
func (d *DB) announceAnnulment(documentID string) (func(), error) {
	watch := d.annulments.Load()
	if watch == nil {
		return func() {}, nil
	}
	rows, err := d.SQL.Query(`SELECT series_id, sequence_number FROM invoices WHERE document_status <> 'A' AND id`+documentAndReceipts, documentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Annulment
	for rows.Next() {
		var a Annulment
		if err := rows.Scan(&a.SeriesID, &a.Number); err != nil {
			return nil, err
		}
		list = append(list, a)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil || list == nil {
		return func() {}, err
	}
	return (*watch)(list)
}
