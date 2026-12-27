-- One product has many barcodes; one barcode in use belongs to one product. A barcode taken off a
-- product is kept with active = 0. lookup_key is domain.BarcodeLookupKey.
CREATE TABLE product_barcodes (
  id TEXT PRIMARY KEY NOT NULL,
  product_id TEXT NOT NULL,
  barcode TEXT NOT NULL,
  lookup_key TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('STANDARD','INTERNAL')),
  is_primary INTEGER NOT NULL DEFAULT 0 CHECK (is_primary IN (0,1)),
  active INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0,1)),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE (product_id, lookup_key),
  -- The primary barcode is the EAN written to SAF-T, so it must be a standard code in use.
  CHECK (is_primary = 0 OR (active = 1 AND kind = 'STANDARD')),
  FOREIGN KEY (product_id) REFERENCES fiscal_products(id)
);
CREATE UNIQUE INDEX idx_product_barcodes_in_use ON product_barcodes(lookup_key) WHERE active = 1;
CREATE UNIQUE INDEX idx_product_barcodes_primary ON product_barcodes(product_id) WHERE is_primary = 1;

-- The product's EAN when the document was issued. NULL: none, or issued before this migration.
ALTER TABLE invoice_lines ADD COLUMN product_ean TEXT;
