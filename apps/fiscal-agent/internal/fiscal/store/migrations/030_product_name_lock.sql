-- Despacho 8632/2014 3.3.5: the name of a product already on a document never changes. Every new line
-- asks which name its code has on documents (store.productCodeFor).
CREATE INDEX idx_invoice_lines_product_code ON invoice_lines(product_code);
