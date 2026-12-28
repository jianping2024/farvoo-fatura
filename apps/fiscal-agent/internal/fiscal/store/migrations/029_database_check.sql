-- Despacho 8632/2014 3.1.3: every backup put back, and every sign that the data was changed outside the
-- program, stays on record for good (audit_log is purged after a year).
CREATE TABLE integrity_events (
  id TEXT PRIMARY KEY NOT NULL, -- derived from what happened, so the same finding is stored once
  at TEXT NOT NULL,
  kind TEXT NOT NULL, -- restore | moved | missing | broken | changed | seen
  operator_id TEXT NOT NULL DEFAULT '',
  reason TEXT NOT NULL DEFAULT '',
  detail_json TEXT NOT NULL DEFAULT '{}'
);
CREATE TRIGGER trg_integrity_events_no_update BEFORE UPDATE ON integrity_events
BEGIN SELECT RAISE(ABORT, 'integrity_events is append-only'); END;
CREATE TRIGGER trg_integrity_events_no_delete BEFORE DELETE ON integrity_events
BEGIN SELECT RAISE(ABORT, 'integrity_events is append-only'); END;

-- Status SUSPENDED: documents of the series were lost, so it can only be closed (2.5.1). This is the
-- highest number known to have been issued.
ALTER TABLE series ADD COLUMN issued_last_number INTEGER;

-- The check reads every document of every series.
CREATE INDEX idx_invoices_series ON invoices(series_id, sequence_number);
CREATE INDEX idx_invoice_payments_invoice ON invoice_payments(invoice_id);
