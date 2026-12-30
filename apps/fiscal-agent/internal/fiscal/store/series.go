package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/compliance"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"github.com/google/uuid"
)

// What a series numbers.
const (
	SeriesNormal   = "normal"
	SeriesRecovery = "recovery" // documents with a domain.Recovery, nothing else
)

const (
	seriesActive    = "ACTIVE"
	seriesFailed    = "FAILED"    // the check found it broken; active again once it passes
	seriesSuspended = "SUSPENDED" // documents of it were lost: it can only be closed
	seriesClosed    = "CLOSED"    // for good: never active again
)

var (
	// ErrSeriesMissing: the document type has no ACTIVE normal series with a validation code.
	ErrSeriesMissing = errors.New("store: no active series with validation code")
	// ErrSeriesCodeTaken: the code belongs to another document type or purpose, or to a closed series.
	// Codes are never used twice (Despacho 8632/2014 1.8).
	ErrSeriesCodeTaken = errors.New("store: series code already used")
)

// Series is one row of the series table.
type Series struct {
	ID               string `json:"-"`
	StoreID          string `json:"store_id"`
	DocumentType     string `json:"document_type"`
	Code             string `json:"series_code"`
	Purpose          string `json:"purpose"`
	ValidationCode   string `json:"validation_code"`
	Status           string `json:"status"`
	FiscalYear       int    `json:"fiscal_year"`
	LastNumber       int64  `json:"last_number"`
	RegisteredAt     string `json:"registered_at"`
	ClosedAt         string `json:"closed_at,omitempty"`
	ClosedBy         string `json:"closed_by,omitempty"`
	ClosedReason     string `json:"closed_reason,omitempty"`
	ClosedLastNumber int64  `json:"closed_last_number,omitempty"`
	ATClosedAt       string `json:"at_closed_at,omitempty"`
	IssuedLastNumber int64  `json:"issued_last_number,omitempty"` // SUSPENDED: highest number known to have been issued

	lastHash string
}

const seriesSelect = `SELECT id, store_id, document_type, series_code, purpose, COALESCE(validation_code,''), status, fiscal_year,
	last_number, last_hash, COALESCE(registered_at,''), COALESCE(closed_at,''), COALESCE(closed_by,''), COALESCE(closed_reason,''),
	COALESCE(closed_last_number,0), COALESCE(at_closed_at,''), COALESCE(issued_last_number,0) FROM series`

func scanSeries(row interface{ Scan(...any) error }) (*Series, error) {
	var s Series
	err := row.Scan(&s.ID, &s.StoreID, &s.DocumentType, &s.Code, &s.Purpose, &s.ValidationCode, &s.Status, &s.FiscalYear,
		&s.LastNumber, &s.lastHash, &s.RegisteredAt, &s.ClosedAt, &s.ClosedBy, &s.ClosedReason, &s.ClosedLastNumber, &s.ATClosedAt, &s.IssuedLastNumber)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &s, err
}

// SeriesPurpose tells which series numbers a document.
func SeriesPurpose(rec *domain.Recovery) string {
	if rec != nil {
		return SeriesRecovery
	}
	return SeriesNormal
}

// activeSeries is the ONLY answer to "which series numbers the next document of this type".
func activeSeries(q rowQuerier, storeID, docType, purpose string) (*Series, error) {
	s, err := scanSeries(q.QueryRow(seriesSelect+` WHERE store_id = ? AND document_type = ? AND purpose = ?
		AND status = 'ACTIVE' AND validation_code <> '' ORDER BY fiscal_year DESC, updated_at DESC LIMIT 1`, storeID, docType, purpose))
	if errors.Is(err, ErrNotFound) {
		var code string
		if err := q.QueryRow(`SELECT COALESCE(MAX(series_code), '') FROM series WHERE store_id = ? AND document_type = ? AND purpose = ?
			AND status IN ('SUSPENDED', 'FAILED')`, storeID, docType, purpose).Scan(&code); err != nil {
			return nil, err
		}
		if code != "" {
			return nil, refusal.New(refusal.SeriesSuspended, "store: %s was stopped by the database check", code)
		}
		if purpose == SeriesRecovery {
			return nil, refusal.New(refusal.RecoverySeriesMissing, "store: no active %s recovery series", docType)
		}
		return nil, fmt.Errorf("%w: %s", ErrSeriesMissing, docType)
	}
	return s, err
}

// ActiveSeries is activeSeries outside a transaction.
func (d *DB) ActiveSeries(storeID, docType, purpose string) (*Series, error) {
	return activeSeries(d.SQL, storeID, docType, purpose)
}

// SeriesByCode returns the series with this code in any status, or ErrNotFound.
func (d *DB) SeriesByCode(storeID, code string) (*Series, error) {
	return scanSeries(d.SQL.QueryRow(seriesSelect+` WHERE store_id = ? AND series_code = ?`, storeID, code))
}

// ListSeries returns every series of the store, closed ones too, newest first.
func (d *DB) ListSeries(storeID string) ([]Series, error) {
	rows, err := d.SQL.Query(seriesSelect+` WHERE store_id = ? ORDER BY status = 'CLOSED', document_type, purpose, created_at DESC`, storeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Series{}
	for rows.Next() {
		s, err := scanSeries(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

// UpsertActiveSeries stores a registered series for everyday documents.
func (d *DB) UpsertActiveSeries(storeID, docType, code, validationCode string, fiscalYear int) error {
	return d.saveRegisteredSeries(storeID, docType, SeriesNormal, code, validationCode, fiscalYear)
}

// UpsertActiveRecoverySeries stores a registered series for recovered documents.
func (d *DB) UpsertActiveRecoverySeries(storeID, docType, code, validationCode string, fiscalYear int) error {
	return d.saveRegisteredSeries(storeID, docType, SeriesRecovery, code, validationCode, fiscalYear)
}

// saveRegisteredSeries is the ONLY series registration write. A code in use for something else, or
// closed, is ErrSeriesCodeTaken.
func (d *DB) saveRegisteredSeries(storeID, docType, purpose, code, validationCode string, fiscalYear int) error {
	now := time.Now().UTC().Format(time.RFC3339)
	old, err := d.SeriesByCode(storeID, code)
	if errors.Is(err, ErrNotFound) {
		_, err = d.SQL.Exec(`INSERT INTO series (
			id, store_id, document_type, series_code, purpose, validation_code, fiscal_year,
			last_number, last_hash, status, registered_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, 0, '', 'ACTIVE', ?, ?, ?)`,
			"series-"+uuid.NewString(), storeID, docType, code, purpose, validationCode, fiscalYear, now, now, now)
		return err
	}
	if err != nil {
		return err
	}
	if err := old.UsableFor(docType, purpose); err != nil {
		return err
	}
	_, err = d.SQL.Exec(`UPDATE series SET validation_code=?, status='ACTIVE', fiscal_year=?,
		registered_at=COALESCE(registered_at, ?), updated_at=? WHERE id=?`,
		validationCode, fiscalYear, now, now, old.ID)
	return err
}

// UsableFor says whether registering this existing code again for docType and purpose is allowed.
func (s *Series) UsableFor(docType, purpose string) error {
	if s.DocumentType != docType || s.Purpose != purpose || s.Status == seriesClosed || s.Status == seriesSuspended {
		return fmt.Errorf("%w: %s is a %s %s series (%s)", ErrSeriesCodeTaken, s.Code, s.Purpose, s.DocumentType, s.Status)
	}
	return nil
}

// Closed reports whether the series was closed.
func (s *Series) Closed() bool { return s.Status == seriesClosed }

// Stopped reports whether the database check stopped the series.
func (s *Series) Stopped() bool { return s.Status == seriesSuspended || s.Status == seriesFailed }

// CloseSeriesParams is input for CloseSeries (validated by service.CloseSeries).
type CloseSeriesParams struct {
	StoreID, Code, Reason, OperatorID string
	LastNumber                        int64 // highest number really issued; 0 = the one in this database
	NowUTC                            time.Time
}

// CloseSeries is the ONLY write that ends a series. Nothing is deleted and it cannot be undone. A series
// already closed is returned as it is.
func (d *DB) CloseSeries(p CloseSeriesParams) (s *Series, already bool, err error) {
	tx, err := d.SQL.Begin()
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()
	byCode := func() (*Series, error) {
		return scanSeries(tx.QueryRow(seriesSelect+` WHERE store_id = ? AND series_code = ?`, p.StoreID, p.Code))
	}
	if s, err = byCode(); err != nil {
		return nil, false, err
	}
	if s.Closed() {
		return s, true, nil
	}
	// AT takes nothing more for a closed series.
	var open string
	switch err := tx.QueryRow(`SELECT invoice_no FROM invoices i WHERE series_id = ? AND document_status <> 'A'
		AND (at_state IN ('PENDING', 'NUMBER_TAKEN') OR annul_requested_at IS NOT NULL) LIMIT 1`, s.ID).Scan(&open); {
	case err == nil:
		return nil, false, refusal.New(refusal.SeriesOpenAtAT, "store: %s is still open at AT", open)
	case !errors.Is(err, sql.ErrNoRows):
		return nil, false, err
	}
	last := max(s.LastNumber, s.IssuedLastNumber)
	if p.LastNumber != 0 {
		if p.LastNumber < last {
			return nil, false, refusal.New(refusal.SeriesLastInvalid, "store: %s already reached %d, not %d", s.Code, last, p.LastNumber)
		}
		last = p.LastNumber
	}
	now := p.NowUTC.Format(time.RFC3339)
	if _, err = tx.Exec(`UPDATE series SET status = 'CLOSED', closed_at = ?, closed_by = ?, closed_reason = ?, closed_last_number = ?, updated_at = ?
		WHERE id = ? AND status <> 'CLOSED'`, now, p.OperatorID, p.Reason, last, now, s.ID); err != nil {
		return nil, false, fmt.Errorf("store: close series: %w", err)
	}
	if s, err = byCode(); err != nil {
		return nil, false, err
	}
	return s, false, tx.Commit()
}

// MarkSeriesClosedAtAT records that AT accepted the closing.
func (d *DB) MarkSeriesClosedAtAT(seriesID string) error {
	_, err := d.SQL.Exec(`UPDATE series SET at_closed_at = ? WHERE id = ? AND status = 'CLOSED'`,
		time.Now().UTC().Format(time.RFC3339), seriesID)
	return err
}

// issuer is the taxpayer block of a new document.
type issuer struct {
	nif, legalName, businessName, addressDetail, city, postalCode, taxRegion string
}

func (i issuer) address() string {
	return fmt.Sprintf("%s, %s %s", i.addressDetail, i.postalCode, i.city)
}

// docHead is what every new document has before its lines: issuer, day, series, number and ATCUD.
type docHead struct {
	issuer      issuer
	series      *Series
	seq         int64
	invoiceNo   string
	atcud       string
	day         time.Time // document day in the store's timezone
	invoiceDate string
	systemEntry string
	recovery    *domain.Recovery
	docType     string
}

// openDocument is the ONLY place that dates and numbers a new document. A recovered one takes the day of
// its original and the next number of the recovery series; anything else is of today.
func (d *DB) openDocument(q querier, storeID, docType string, nowUTC time.Time, rec *domain.Recovery) (*docHead, error) {
	h := &docHead{docType: docType, recovery: rec}
	if err := assertIntegrity(q); err != nil {
		return nil, err
	}
	if err := d.assertStorage(); err != nil {
		return nil, err
	}
	var tz string
	if err := q.QueryRow(`SELECT timezone, tax_registration_number, legal_name, COALESCE(business_name,''),
		address_detail, city, postal_code, tax_country_region FROM taxpayer_settings WHERE store_id = ?`, storeID).
		Scan(&tz, &h.issuer.nif, &h.issuer.legalName, &h.issuer.businessName,
			&h.issuer.addressDetail, &h.issuer.city, &h.issuer.postalCode, &h.issuer.taxRegion); err != nil {
		return nil, fmt.Errorf("store: taxpayer_settings: %w", err)
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.FixedZone("Europe/Lisbon", 0)
	}
	now := nowUTC.In(loc)
	h.day, h.systemEntry = now, now.Format("2006-01-02T15:04:05")
	if h.series, err = activeSeries(q, storeID, docType, SeriesPurpose(rec)); err != nil {
		return nil, err
	}
	if rec == nil {
		err = d.assertClock(q, storeID, h.series.ID, now)
	} else if err = d.assertClock(q, storeID, "", now); err == nil {
		h.day, err = recoveredDay(q, storeID, docType, now, rec)
	}
	if err != nil {
		return nil, err
	}
	h.invoiceDate = h.day.Format(time.DateOnly)
	h.seq = h.series.LastNumber + 1
	h.invoiceNo = compliance.FormatInvoiceNo(docType, h.series.Code, h.seq)
	h.atcud = compliance.FormatATCUD(h.series.ValidationCode, h.seq)
	return h, nil
}

// recoveredDay checks an original against what is stored and returns its day. Originals may arrive out of
// order: the date is the original's (2.4.3), the entry time shows when each was recovered.
func recoveredDay(q rowQuerier, storeID, docType string, now time.Time, rec *domain.Recovery) (time.Time, error) {
	day, err := time.ParseInLocation(time.DateOnly, rec.Date, now.Location())
	if err != nil || day.After(now) {
		return day, refusal.New(refusal.RecoveryDateInvalid, "store: the original's date %q is not a day up to today", rec.Date)
	}
	var stored, recovered int
	if err := q.QueryRow(`SELECT
		(SELECT COUNT(1) FROM invoices i JOIN series s ON s.id = i.series_id WHERE i.store_id = ?1 AND ?3 = 'D'
			AND i.document_type || ' ' || s.series_code = ?4 COLLATE NOCASE AND i.sequence_number = CAST(?5 AS INTEGER)),
		(SELECT COUNT(1) FROM invoices WHERE store_id = ?1 AND document_type = ?2 AND recovered_source = ?3
			AND recovered_series = ?4 COLLATE NOCASE AND CAST(recovered_number AS INTEGER) = CAST(?5 AS INTEGER)
			AND document_status <> 'A')`,
		storeID, docType, rec.Source, rec.OriginalSeries(), rec.Number).Scan(&stored, &recovered); err != nil {
		return day, fmt.Errorf("store: look up original: %w", err)
	}
	if stored > 0 {
		return day, refusal.New(refusal.RecoveryNotLost, "store: %s is in this database", rec.OriginalNo())
	}
	if recovered > 0 {
		return day, refusal.New(refusal.RecoveryDuplicate, "store: %s was already recovered", rec.OriginalNo())
	}
	return day, nil
}

// signPayload is the text whose signature chains the document to the one before it in the series.
func (h *docHead) signPayload(gross string) string {
	return compliance.BuildSignPayload(h.invoiceDate, h.systemEntry, h.invoiceNo, gross, h.series.lastHash)
}

// printedAt is the date on paper.
func (h *docHead) printedAt() string {
	return shownDate(h.invoiceDate, h.systemEntry, h.recovery != nil)
}

// shownDate is the ONLY rule for the date people see: the entry time, or the document's own day without an
// hour when that is another day (AT answered after midnight) or an original's (recovered).
func shownDate(day, entered string, recovered bool) string {
	if recovered || !strings.HasPrefix(entered, day) {
		return day
	}
	return entered
}

// recoveredFrom is the original named on paper, empty for a normal document.
func (h *docHead) recoveredFrom() string {
	if h.recovery == nil {
		return ""
	}
	return domain.RecoveredMark(h.docType, h.recovery.Source, h.recovery.OriginalNo())
}

// commit moves the series on to the signed document just inserted and records its original.
func (h *docHead) commit(tx *sql.Tx, documentID, hash, nowRFC string) error {
	if _, err := tx.Exec(`UPDATE series SET last_number = ?, last_hash = ?, updated_at = ? WHERE id = ?`,
		h.seq, hash, nowRFC, h.series.ID); err != nil {
		return err
	}
	if h.recovery == nil {
		return nil
	}
	_, err := tx.Exec(`UPDATE invoices SET recovered_source = ?, recovered_series = ?, recovered_number = ? WHERE id = ?`,
		h.recovery.Source, h.recovery.OriginalSeries(), h.recovery.Number, documentID)
	return err
}

// recoveryHash adds the original to the request hash, so a request_id reused for another original is a
// conflict, not a retry.
func recoveryHash(requestHash string, rec *domain.Recovery) string {
	if rec == nil {
		return requestHash
	}
	return hashJSON([]any{requestHash, rec})
}

// quotedNo is the ONLY SQL for the number other documents quote: the original's for a recovered document
// (Despacho 8632/2014 2.4.6, 2.5.7), its own otherwise.
func quotedNo(alias string) string {
	return strings.ReplaceAll(`COALESCE(@.recovered_series || '/' || @.recovered_number, @.invoice_no)`, "@", alias)
}

// RecoveredFrom is how a recovered document names its original (both empty: a normal document).
type RecoveredFrom struct {
	Source string // domain.RecoveredManual | domain.RecoveredLost
	No     string // the original's number
}

// Mark is domain.RecoveredMark, empty for a normal document.
func (r RecoveredFrom) Mark(docType string) string {
	if r.Source == "" {
		return ""
	}
	return domain.RecoveredMark(docType, r.Source, r.No)
}

const recoveredFromSelect = `COALESCE(i.recovered_source,''), COALESCE(i.recovered_series || '/' || i.recovered_number,'')`
