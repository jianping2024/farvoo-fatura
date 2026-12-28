-- Closing a series (Despacho 8632/2014 1.9, 2.5.1): it issues nothing more and every record stays.
-- A recovery series only takes documents first issued outside this database (2.4.1, 2.5.2).
ALTER TABLE series ADD COLUMN purpose TEXT NOT NULL DEFAULT 'normal'; -- normal | recovery
ALTER TABLE series ADD COLUMN closed_at TEXT;
ALTER TABLE series ADD COLUMN closed_by TEXT REFERENCES operators(id);
ALTER TABLE series ADD COLUMN closed_reason TEXT;
ALTER TABLE series ADD COLUMN closed_last_number INTEGER; -- highest number really issued; above last_number when documents were lost
ALTER TABLE series ADD COLUMN at_closed_at TEXT; -- when AT accepted the closing; NULL: not told yet

-- A recovered document names the original: M = written by hand on printed forms (2.4), D = issued by the
-- program and lost with its database (2.5). For D the series includes the type code before it ("FT FT2026A").
ALTER TABLE invoices ADD COLUMN recovered_source TEXT; -- M | D
ALTER TABLE invoices ADD COLUMN recovered_series TEXT;
ALTER TABLE invoices ADD COLUMN recovered_number TEXT;

-- One valid document per original (3.2.2); "1" and "00001" are the same number.
CREATE UNIQUE INDEX idx_invoices_recovered
  ON invoices(store_id, document_type, recovered_source, recovered_series COLLATE NOCASE, CAST(recovered_number AS INTEGER))
  WHERE recovered_source IS NOT NULL AND document_status <> 'A';
