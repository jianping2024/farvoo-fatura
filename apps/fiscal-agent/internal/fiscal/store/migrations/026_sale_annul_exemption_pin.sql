-- Annulling a sale document (FT/FS/FR and its receipts) and replacing it with a corrected one.
-- Ofício-Circulado 25131/2026: the new document names the annulled one and keeps the date of the
-- goods or services.
ALTER TABLE invoices ADD COLUMN replaces_invoice_id TEXT REFERENCES invoices(id);
ALTER TABLE invoices ADD COLUMN supply_date TEXT; -- NULL: same day as invoice_date

-- A document is replaced at most once.
CREATE UNIQUE INDEX idx_invoices_replaces ON invoices(replaces_invoice_id)
  WHERE replaces_invoice_id IS NOT NULL;

-- One checkout ticket has at most one VALID sale; an annulled one may be replaced.
DROP INDEX idx_invoices_ticket_sale;
CREATE UNIQUE INDEX idx_invoices_ticket_sale
  ON invoices(store_id, source_system, scope_id)
  WHERE scope_type = 'ticket' AND fiscal_purpose = 'sale' AND document_status <> 'A';

-- 0% products need an official exemption code (vatexemption); NULL cannot be invoiced.
ALTER TABLE fiscal_products ADD COLUMN tax_exemption_code TEXT;

-- A PIN chosen by somebody else must be changed by its owner before anything else. Existing PINs
-- were set by the manager, so everyone changes once after this upgrade.
ALTER TABLE operators ADD COLUMN pin_must_change INTEGER NOT NULL DEFAULT 1;
