-- Consulta de mesa (CM): the signed bill a restaurant shows before payment (Despacho 8632/2014 1.1).
-- A sale names every CM of the meal, so one sale has 0..N of them (a PF is at most one).
CREATE TABLE invoice_consulta_references (
  sale_invoice_id TEXT NOT NULL REFERENCES invoices(id),
  consulta_invoice_id TEXT NOT NULL REFERENCES invoices(id),
  created_at TEXT NOT NULL,
  PRIMARY KEY (sale_invoice_id, consulta_invoice_id)
);
CREATE INDEX idx_consulta_refs_cm ON invoice_consulta_references(consulta_invoice_id);

-- A CM printed again after the order changed names the one it came from (Despacho 8632/2014 1.3).
ALTER TABLE invoices ADD COLUMN previous_consulta_id TEXT REFERENCES invoices(id);
