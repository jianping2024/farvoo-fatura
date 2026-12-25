-- Checkout invoice ticket v2: list price, discount and paid amount per line; one invoice per ticket.
-- No legacy rows exist (no store has issued yet): the columns are required, a database that
-- already holds invoice_lines must be rebuilt.
ALTER TABLE invoice_lines ADD COLUMN line_before_discount TEXT NOT NULL;
ALTER TABLE invoice_lines ADD COLUMN discount_amount TEXT NOT NULL;

-- One checkout ticket is signed at most once.
CREATE UNIQUE INDEX idx_invoices_ticket_sale
  ON invoices(store_id, source_system, scope_id)
  WHERE scope_type = 'ticket' AND fiscal_purpose = 'sale';

-- Local bill drafts and splitting are gone: the restaurant sends finished tickets.
DROP TABLE bill_sync_drafts;
