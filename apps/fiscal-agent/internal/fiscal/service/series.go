package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/at"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/software"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// SeriesRegisterRequest is input for RegisterSeries. Empty DocumentType is FT, empty Purpose is
// store.SeriesNormal, year 0 is this year.
type SeriesRegisterRequest struct {
	StoreID      string
	SeriesCode   string
	DocumentType string
	Purpose      string
	FiscalYear   int
}

// SeriesRegisterResult is returned by RegisterSeries (ONLY series registration entry).
type SeriesRegisterResult struct {
	IdempotentHit bool
	SeriesCode    string
	DocumentType  string
}

// RegisterSeries calls AT (or mock) and persists ACTIVE series — ONLY series registration entry.
// Same ACTIVE series_code → idempotent (no AT). Different ACTIVE code for the same document_type and
// purpose → reject.
func (s *FiscalService) RegisterSeries(ctx context.Context, req SeriesRegisterRequest) (*SeriesRegisterResult, error) {
	storeID := req.StoreID
	if storeID == "" {
		storeID = s.storeID
	}
	docType := strings.ToUpper(strings.TrimSpace(req.DocumentType))
	if docType == "" {
		docType = "FT"
	}
	purpose := req.Purpose
	switch purpose {
	case "":
		purpose = store.SeriesNormal
	case store.SeriesNormal, store.SeriesRecovery:
	default:
		return nil, refusal.New(refusal.RequestIncomplete, "unknown series purpose %q", purpose)
	}
	year := req.FiscalYear
	if year == 0 {
		year = time.Now().Year()
	}
	code := strings.TrimSpace(req.SeriesCode)
	if code == "" && purpose == store.SeriesRecovery {
		return nil, refusal.New(refusal.RequestIncomplete, "a recovery series needs a code")
	}
	if code == "" {
		code = fmt.Sprintf("%s%dDEMO01", docType, year)
	}

	st, err := s.db.GetSetupStatus(storeID)
	if err != nil {
		return nil, err
	}
	if !st.TaxpayerOK {
		return nil, coded(ErrCodeTaxpayerMissing, "configure taxpayer first")
	}

	active, err := s.db.ActiveSeries(storeID, docType, purpose)
	switch {
	case err == nil && active.Code == code:
		return &SeriesRegisterResult{IdempotentHit: true, SeriesCode: code, DocumentType: docType}, nil
	case err == nil && !strings.EqualFold(active.Code, code):
		return nil, coded(ErrCodeSeriesAlreadyActive,
			fmt.Sprintf("%s series already active (%s); refuse registering %s", docType, active.Code, code))
	case err != nil && !errors.Is(err, store.ErrSeriesMissing) && refusal.As(err) == nil:
		return nil, err
	}

	// Before AT: a code this store already used for something else cannot be stored, so registering it
	// at AT would leave an orphan series there.
	if old, err := s.db.SeriesByCode(storeID, code); err == nil {
		if err := old.UsableFor(docType, purpose); err != nil {
			return nil, coded(ErrCodeSeriesCodeTaken, err.Error())
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}

	user, pass, err := s.seriesCredentials(storeID)
	if err != nil {
		return nil, err
	}
	certN, _ := strconv.Atoi(software.CertificateNumber)
	res, err := s.at.RegisterSeries(ctx, at.RegisterRequest{
		Username: user, Password: pass, SeriesCode: code, DocumentType: docType, FiscalYear: year,
		Recovery: purpose == store.SeriesRecovery, SoftwareCertNumber: certN,
	})
	if err != nil {
		_ = s.db.MarkATCredentialsError(storeID, err.Error())
		return nil, mapSeriesRegisterError(err)
	}
	save := s.db.UpsertActiveSeries
	if purpose == store.SeriesRecovery {
		save = s.db.UpsertActiveRecoverySeries
	}
	if err := save(storeID, docType, code, res.ValidationCode, year); err != nil {
		return nil, err
	}
	_ = s.db.MarkATCredentialsOK(storeID)
	return &SeriesRegisterResult{IdempotentHit: false, SeriesCode: code, DocumentType: docType}, nil
}

// seriesCredentials reads the AT sub-user; unlike transport documents, series cannot do without it.
func (s *FiscalService) seriesCredentials(storeID string) (user, pass string, err error) {
	if user, pass, err = s.transportCredentials(storeID); err == nil && user == "" {
		err = coded(ErrCodeATCredsMissing, "configure AT credentials first")
	}
	return user, pass, err
}

// SeriesListItem is a series as the settings page shows it.
type SeriesListItem struct {
	store.Series
	ATPending bool `json:"at_pending,omitempty"` // closed here, AT still has to be told
}

// ListSeries returns every series of the store.
func (s *FiscalService) ListSeries(storeID string) ([]SeriesListItem, error) {
	if storeID == "" {
		storeID = s.storeID
	}
	list, err := s.db.ListSeries(storeID)
	if err != nil {
		return nil, err
	}
	out := make([]SeriesListItem, len(list))
	for i, series := range list {
		out[i] = SeriesListItem{Series: series, ATPending: series.Closed() && series.ATClosedAt == "" && atTakesClosing(&series, time.Now())}
	}
	return out, nil
}

// SeriesCloseRequest is input for CloseSeries. PIN is the operator's own, asked again because closing
// cannot be undone. LastNumber is the highest number really issued when documents were lost, else 0.
type SeriesCloseRequest struct {
	StoreID, SeriesCode, Reason string
	OperatorID, PIN, ClientIP   string
	LastNumber                  int64
}

// What AT knows about a closing.
const (
	SeriesATTold      = "told"
	SeriesATNotNeeded = "not_needed" // never used and too old to annul: AT has no operation for it
	SeriesATFailed    = "failed"     // closed here; send the same request again to tell AT
)

// SeriesCloseResult is the closed series and what became of telling AT.
type SeriesCloseResult struct {
	Series  *store.Series
	AT      string
	ATError string // SeriesATFailed: AT's own words or the connection error
}

// CloseSeries is the ONLY entry that ends a series. It is closed here first: after a failure of the
// program or the computer that must work without AT (Despacho 8632/2014 2.5.1), and a series closed here
// but open at AT does no harm, while the reverse would sign documents in a finished series.
func (s *FiscalService) CloseSeries(ctx context.Context, req SeriesCloseRequest) (*SeriesCloseResult, error) {
	if req.StoreID == "" {
		req.StoreID = s.storeID
	}
	reason, err := domain.ValidateStatusReason(req.Reason)
	if err != nil {
		return nil, err
	}
	if err := s.db.VerifyOperatorPIN(req.StoreID, req.OperatorID, req.PIN, req.ClientIP); err != nil {
		return nil, err
	}
	// A GR or GT may be waiting for AT with a number of this series.
	s.transportMu.Lock()
	defer s.transportMu.Unlock()
	series, already, err := s.db.CloseSeries(store.CloseSeriesParams{
		StoreID: req.StoreID, Code: strings.TrimSpace(req.SeriesCode), Reason: reason,
		OperatorID: req.OperatorID, LastNumber: req.LastNumber, NowUTC: time.Now().UTC(),
	})
	if errors.Is(err, store.ErrNotFound) {
		return nil, coded(ErrCodeSeriesMissing, "no series "+req.SeriesCode)
	}
	if err != nil {
		return nil, err
	}
	if !already {
		detail, _ := json.Marshal(map[string]any{"series_code": series.Code, "reason": reason, "last_number": series.ClosedLastNumber})
		_ = s.db.InsertAuditLog(req.OperatorID, "SERIES_CLOSE", "series", series.ID, string(detail))
	}
	res := &SeriesCloseResult{Series: series, AT: SeriesATTold}
	switch err := s.tellATSeriesClosed(ctx, req.StoreID, series); {
	case errors.Is(err, errNothingToTellAT):
		res.AT = SeriesATNotNeeded
	case err != nil:
		res.AT, res.ATError = SeriesATFailed, err.Error()
	}
	return res, nil
}

var errNothingToTellAT = errors.New("fiscal: unused series can no longer be annulled at AT")

func (s *FiscalService) tellATSeriesClosed(ctx context.Context, storeID string, series *store.Series) error {
	if series.ATClosedAt != "" {
		return nil
	}
	if !atTakesClosing(series, time.Now()) {
		return errNothingToTellAT
	}
	user, pass, err := s.seriesCredentials(storeID)
	if err != nil {
		return err
	}
	if err := s.at.CloseSeries(ctx, at.CloseRequest{
		Username: user, Password: pass, SeriesCode: series.Code, DocumentType: series.DocumentType,
		ValidationCode: series.ValidationCode, LastNumber: series.ClosedLastNumber, Reason: series.ClosedReason,
	}); err != nil {
		return err
	}
	return s.db.MarkSeriesClosedAtAT(series.ID)
}

// atTakesClosing: AT finishes a used series at any time, but annuls an unused one only on the day it was
// registered and the next (manual 1.3.3).
func atTakesClosing(series *store.Series, now time.Time) bool {
	if series.ClosedLastNumber > 0 {
		return true
	}
	t, err := time.Parse(time.RFC3339, series.RegisteredAt)
	if err != nil {
		return false
	}
	loc := lisbonLocation()
	return t.In(loc).AddDate(0, 0, 1).Format(time.DateOnly) >= now.In(loc).Format(time.DateOnly)
}

// checkRecovery is the ONLY gate for a document entered again from its original. It backdates a tax
// document, so it needs the permission for credit notes. nil is a normal document.
func (s *FiscalService) checkRecovery(storeID, operatorID string, rec *domain.Recovery) (*domain.Recovery, error) {
	if rec == nil {
		return nil, nil
	}
	allowed, err := s.db.OperatorCanIssueNC(storeID, operatorID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if !allowed {
		return nil, coded(ErrCodeNotePermission, "operator cannot recover documents")
	}
	return rec.Checked()
}

// auditRecovery records a recovered document once.
func (s *FiscalService) auditRecovery(rec *store.IssueRecord, operatorID string, from *domain.Recovery) {
	if from != nil && !rec.IdempotentHit {
		s.auditDocument("DOCUMENT_RECOVER", operatorID, rec.DocumentID, map[string]string{
			"invoice_no": rec.InvoiceNo, "original": domain.RecoveredMark(string(rec.DocumentType), from.Source, from.OriginalNo())})
	}
}
