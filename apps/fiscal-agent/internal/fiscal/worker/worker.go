package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	fiscalprint "farvoo-fiscal-agent/internal/fiscal/print"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// Sink writes ESC/POS bytes (Memory for UAT; production uses PrintBytesFn).
type Sink interface {
	WriteESCPOS(jobID string, data []byte) error
}

// PrintBytesFn is the ONLY physical fiscal out path when set (Agent injects parsePrinterTarget+printToTarget).
type PrintBytesFn func(printerRaw string, data []byte) error

// StationPrintersFn returns live station_id → printer raw (tcp:… / winspool:…).
type StationPrintersFn func() map[string]string

// CashDrawerPinFn returns live cash drawer pin (2 or 5); nil → pin2.
type CashDrawerPinFn func() int

// Worker claims local_print_jobs and renders via print.RenderESCPOSWithTemplate — ONLY print drain path.
type Worker struct {
	DB                *store.DB
	StoreID           string
	Sink              Sink // optional Memory capture / fiscal-local tests
	StationPrintersFn StationPrintersFn
	PrintBytesFn      PrintBytesFn
	CashDrawerPinFn   CashDrawerPinFn
}

var (
	errStationRequired    = errors.New("worker: station_id required for fiscal print")
	errStationUnmapped    = errors.New("worker: not mapped in station_printers")
	errPrintNotConfigured = errors.New("worker: print not configured")
)

// failCode is what a failed job stores in last_error: the code Admin translates (errors.<code>).
func failCode(err error) string {
	switch {
	case errors.Is(err, errStationRequired):
		return "station_required"
	case errors.Is(err, errStationUnmapped):
		return "station_unmapped"
	case errors.Is(err, errPrintNotConfigured):
		return "print_not_configured"
	default:
		return "print_failed"
	}
}

// RunOnce processes at most one PENDING job.
func (w *Worker) RunOnce(ctx context.Context) (bool, error) {
	_ = ctx
	jobID, stationID, payloadJSON, err := w.DB.ClaimNextPrintJob()
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var payload fiscalprint.Payload
	if err := json.Unmarshal(payloadJSON, &payload); err != nil {
		_ = w.DB.CompletePrintJob(jobID, false, failCode(err))
		return true, err
	}
	var tpl *fiscalprint.TemplateConfig
	if w.DB != nil && strings.TrimSpace(w.StoreID) != "" {
		if row, err := w.DB.GetActivePrintTemplate(w.StoreID, fiscalprint.ScopeReceipt80mm); err == nil && row != nil {
			if parsed, perr := fiscalprint.ParseTemplateJSON(row.TemplateJSON); perr == nil {
				tpl = parsed
			} else {
				log.Printf("fiscal print worker: invalid stored template %s, using default: %v", row.ID, perr)
			}
		} else if err != nil && !errors.Is(err, store.ErrNotFound) {
			log.Printf("fiscal print worker: load template failed, using default: %v", err)
		}
	}
	bytes := fiscalprint.RenderESCPOSWithTemplate(&payload, tpl)
	if fiscalprint.ShouldAppendCashDrawerKick(&payload) {
		pin := 2
		if w.CashDrawerPinFn != nil {
			pin = fiscalprint.NormalizeCashDrawerPin(w.CashDrawerPinFn())
		}
		bytes = fiscalprint.AppendCashDrawerKick(bytes, pin)
	}
	if err := w.writeBytes(jobID, stationID, bytes); err != nil {
		_ = w.DB.CompletePrintJob(jobID, false, failCode(err))
		return true, err
	}
	if err := w.DB.CompletePrintJob(jobID, true, ""); err != nil {
		return true, err
	}
	return true, nil
}

func (w *Worker) writeBytes(jobID, stationID string, data []byte) error {
	if w.PrintBytesFn != nil {
		sid := strings.TrimSpace(stationID)
		if sid == "" {
			return errStationRequired
		}
		raw := ""
		if w.StationPrintersFn != nil {
			if m := w.StationPrintersFn(); m != nil {
				raw = strings.TrimSpace(m[sid])
			}
		}
		if raw == "" {
			return fmt.Errorf("%w: station %q", errStationUnmapped, sid)
		}
		if err := w.PrintBytesFn(raw, data); err != nil {
			return err
		}
		if w.Sink != nil {
			_ = w.Sink.WriteESCPOS(jobID, data)
		}
		return nil
	}
	if w.Sink != nil {
		return w.Sink.WriteESCPOS(jobID, data)
	}
	return errPrintNotConfigured
}

// Loop polls until ctx cancelled.
func (w *Worker) Loop(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			ok, err := w.RunOnce(ctx)
			if err != nil {
				log.Printf("fiscal print worker: %v", err)
			} else if ok {
				log.Printf("fiscal print worker: job printed")
			}
		}
	}
}

// MemorySink keeps the last ticket for UAT asserts.
type MemorySink struct {
	LastJobID string
	LastBytes []byte
}

func (m *MemorySink) WriteESCPOS(jobID string, data []byte) error {
	m.LastJobID = jobID
	m.LastBytes = append([]byte(nil), data...)
	return nil
}
