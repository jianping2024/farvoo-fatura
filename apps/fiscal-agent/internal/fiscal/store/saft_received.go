package store

import (
	"farvoo-fiscal-agent/internal/fiscal/compliance"
	"farvoo-fiscal-agent/internal/fiscal/domain"
)

// SAFTReceived is money that came in for a document.
type SAFTReceived struct {
	Method, Amount, Date string
}

// loadSAFTReceived is the ONLY reader of payments for SAF-T: what a sale or a receipt says was paid, and
// for a sale also what its valid receipts brought in later (Portaria 302/2016 4.1.4.20.6; AT FAQ 2783:
// always and only when the payment is on record, with or without a receipt). On account is not paid yet.
// A corrected document goes by the day of the first one: that is when the money came in.
func (d *DB) loadSAFTReceived(documentID string) ([]SAFTReceived, error) {
	rows, err := d.SQL.Query(`WITH RECURSIVE
		docs(id) AS (
			SELECT ?1
			UNION SELECT r.receipt_invoice_id FROM invoice_receipt_references r
				JOIN invoices i ON i.id = r.receipt_invoice_id
				WHERE r.original_invoice_id = ?1 AND i.document_status <> 'A'),
		versions(id, replaces, day) AS (
			SELECT i.id, i.replaces_invoice_id, i.invoice_date FROM invoices i JOIN docs ON docs.id = i.id
			UNION ALL SELECT v.id, old.replaces_invoice_id, old.invoice_date
				FROM versions v JOIN invoices old ON old.id = v.replaces)
		SELECT p.method, p.amount, v.day FROM versions v JOIN invoice_payments p ON p.invoice_id = v.id
		WHERE v.replaces IS NULL ORDER BY v.day, p.rowid`, documentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SAFTReceived
	for rows.Next() {
		var r SAFTReceived
		if err := rows.Scan(&r.Method, &r.Amount, &r.Date); err != nil {
			return nil, err
		}
		amount, err := compliance.ParseDecimal(r.Amount)
		if err != nil {
			return nil, err
		}
		if !amount.IsPositive() || !domain.IsSettlingPaymentMethod(r.Method) {
			continue
		}
		r.Amount = compliance.Money2(amount)
		out = append(out, r)
	}
	return out, rows.Err()
}
