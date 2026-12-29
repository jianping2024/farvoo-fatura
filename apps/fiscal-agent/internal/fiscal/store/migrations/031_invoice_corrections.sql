-- Ofício-Circulado 25131/2026, 65-66: a new invoice that takes the place of one credited in full names it.
CREATE TABLE invoice_correction_references (
  sale_invoice_id TEXT PRIMARY KEY NOT NULL REFERENCES invoices(id),
  credited_invoice_id TEXT NOT NULL REFERENCES invoices(id),
  created_at TEXT NOT NULL
);
CREATE INDEX idx_correction_refs_credited ON invoice_correction_references(credited_invoice_id);
