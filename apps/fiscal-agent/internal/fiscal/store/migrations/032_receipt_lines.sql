-- One receipt can settle an invoice and its debit notes (Portaria 302/2016 4.4.4.14): a line per document
-- paid. original_invoice_id is the sale they all belong to.
CREATE TABLE invoice_receipt_lines (
  receipt_invoice_id TEXT NOT NULL REFERENCES invoices(id),
  line_number INTEGER NOT NULL,
  original_invoice_id TEXT NOT NULL REFERENCES invoices(id),
  paid_invoice_id TEXT NOT NULL REFERENCES invoices(id),
  paid_invoice_no TEXT NOT NULL,
  amount TEXT NOT NULL,
  PRIMARY KEY (receipt_invoice_id, line_number)
);
INSERT INTO invoice_receipt_lines (receipt_invoice_id, line_number, original_invoice_id, paid_invoice_id, paid_invoice_no, amount)
  SELECT receipt_invoice_id, 1, original_invoice_id, original_invoice_id, original_invoice_no, amount FROM invoice_receipt_references;
DROP TABLE invoice_receipt_references;
ALTER TABLE invoice_receipt_lines RENAME TO invoice_receipt_references;
CREATE INDEX idx_receipt_refs_original ON invoice_receipt_references(original_invoice_id);
CREATE INDEX idx_receipt_refs_paid ON invoice_receipt_references(paid_invoice_id);
