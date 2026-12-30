-- A GR or GT is signed and saved first and reported to AT afterwards, so a lost connection no longer
-- stops it. at_state NULL: settled before this column existed, or AT is never told (recovered originals,
-- other types).
ALTER TABLE invoices ADD COLUMN at_state TEXT CHECK (at_state IN ('PENDING', 'NUMBER_TAKEN', 'REJECTED', 'CONFIRMED'));
ALTER TABLE invoices ADD COLUMN at_message TEXT;
-- An annulment counts once AT has it; until then this is who asked for it and why.
ALTER TABLE invoices ADD COLUMN annul_requested_at TEXT;
ALTER TABLE invoices ADD COLUMN annul_request_id TEXT;
ALTER TABLE invoices ADD COLUMN annul_requested_by TEXT REFERENCES operators(id);
ALTER TABLE invoices ADD COLUMN annul_request_reason TEXT;
CREATE INDEX idx_invoices_at_open ON invoices(store_id) WHERE at_state = 'PENDING' OR annul_requested_at IS NOT NULL;
