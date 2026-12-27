-- "Consumidor Final" names the walk-in buyer only (domain.BuyerName). The order page used to save it
-- for a real NIF without a name; such a customer is stored under the NIF until the name is filled in.
-- Issued documents keep their own snapshot and are not touched.
UPDATE customers SET company_name = customer_tax_id
WHERE customer_tax_id <> '999999990' AND LOWER(TRIM(company_name)) = 'consumidor final';
