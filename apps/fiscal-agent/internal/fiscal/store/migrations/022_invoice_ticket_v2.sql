-- Checkout invoice ticket v2: list price, discount and paid amount per line; one invoice per ticket.
-- Rebuild invoice_lines so the new NOT NULL columns have no bogus DEFAULT while preserving any
-- existing rows (before v2 there were no line discounts, so line_before_discount = line_gross and
-- discount_amount = '0.00'). Foreign keys are toggled off/checked by store.DB.Migrate().
CREATE TABLE invoice_lines_new (
  id TEXT PRIMARY KEY NOT NULL,
  invoice_id TEXT NOT NULL,
  line_number INTEGER NOT NULL,
  product_code TEXT NOT NULL,
  product_description TEXT NOT NULL,
  display_name TEXT,
  quantity TEXT NOT NULL,
  unit_of_measure TEXT NOT NULL DEFAULT 'UN',
  unit_price_gross TEXT NOT NULL,
  line_before_discount TEXT NOT NULL,
  discount_amount TEXT NOT NULL,
  unit_price_net TEXT NOT NULL,
  line_gross TEXT NOT NULL,
  line_net TEXT NOT NULL,
  line_tax TEXT NOT NULL,
  vat_rate TEXT NOT NULL,
  tax_type TEXT NOT NULL DEFAULT 'IVA',
  tax_country_region TEXT NOT NULL DEFAULT 'PT',
  tax_code TEXT NOT NULL,
  tax_exemption_code TEXT,
  tax_exemption_reason TEXT,
  product_type TEXT NOT NULL DEFAULT 'P',
  UNIQUE (invoice_id, line_number),
  FOREIGN KEY (invoice_id) REFERENCES invoices(id)
);

INSERT INTO invoice_lines_new (
  id, invoice_id, line_number, product_code, product_description, display_name,
  quantity, unit_of_measure, unit_price_gross, line_before_discount, discount_amount,
  unit_price_net, line_gross, line_net, line_tax, vat_rate,
  tax_type, tax_country_region, tax_code, tax_exemption_code, tax_exemption_reason, product_type
)
SELECT
  id, invoice_id, line_number, product_code, product_description, display_name,
  quantity, unit_of_measure, unit_price_gross, line_gross, '0.00',
  unit_price_net, line_gross, line_net, line_tax, vat_rate,
  tax_type, tax_country_region, tax_code, tax_exemption_code, tax_exemption_reason, product_type
FROM invoice_lines;

DROP TABLE invoice_lines;
ALTER TABLE invoice_lines_new RENAME TO invoice_lines;

-- One checkout ticket is signed at most once.
CREATE UNIQUE INDEX idx_invoices_ticket_sale
  ON invoices(store_id, source_system, scope_id)
  WHERE scope_type = 'ticket' AND fiscal_purpose = 'sale';

-- Local bill drafts and splitting are gone: the restaurant sends finished tickets.
DROP TABLE bill_sync_drafts;
