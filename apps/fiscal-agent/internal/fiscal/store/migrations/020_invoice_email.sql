-- Invoice email support (docs/fiscal-invoice-email.zh.md).
-- Adds optional contact emails on customers (never for 999999990 at app layer)
-- and taxpayer_settings (used as Reply-To), plus invoice_email_logs.
-- Does NOT modify immutable fiscal columns on invoices or invoice_customer_snapshots.

ALTER TABLE customers ADD COLUMN email TEXT;
ALTER TABLE taxpayer_settings ADD COLUMN email TEXT;

CREATE TABLE IF NOT EXISTS invoice_email_logs (
  id TEXT PRIMARY KEY NOT NULL,
  invoice_id TEXT NOT NULL,
  store_id TEXT NOT NULL,
  recipient_email TEXT NOT NULL,
  locale TEXT NOT NULL DEFAULT 'pt-PT',
  status TEXT NOT NULL,
  copy_label TEXT NOT NULL,
  provider TEXT,
  provider_message_id TEXT,
  error_code TEXT,
  error_message TEXT,
  operator_id TEXT NOT NULL,
  created_at TEXT NOT NULL,
  FOREIGN KEY (invoice_id) REFERENCES invoices(id),
  FOREIGN KEY (operator_id) REFERENCES operators(id)
);

CREATE INDEX IF NOT EXISTS idx_invoice_email_logs_invoice
  ON invoice_email_logs(invoice_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_invoice_email_logs_store_created
  ON invoice_email_logs(store_id, created_at DESC);
