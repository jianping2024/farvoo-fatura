package store

import (
	"database/sql"

	"github.com/shopspring/decimal"

	"farvoo-fiscal-agent/internal/fiscal/compliance"
	"farvoo-fiscal-agent/internal/fiscal/domain"
)

// SAFTReceived is money that came in for a document.
type SAFTReceived struct {
	Method, Amount, Date string
}

// loadSAFTReceived is the ONLY reader of payments for SAF-T: what a sale or a receipt says was paid, and
// for a sale or debit note also what its valid receipts brought in later (Portaria 302/2016 4.1.4.20.6; AT FAQ 2783:
// always and only when the payment is on record, with or without a receipt). On account is not paid yet.
// A corrected document goes by the day of the first one: that is when the money came in.
func (d *DB) loadSAFTReceived(documentID string) ([]SAFTReceived, error) {
	rows, err := d.SQL.Query(`WITH RECURSIVE
		docs(id, skip, take) AS (
			SELECT id, 0, NULL FROM invoices WHERE id = ?1
			UNION ALL SELECT r.receipt_invoice_id,
				(SELECT CAST(ROUND(IFNULL(SUM(b.amount), 0) * 100) AS INTEGER) FROM invoice_receipt_references b
					WHERE b.receipt_invoice_id = r.receipt_invoice_id AND b.line_number < r.line_number),
				CAST(ROUND(r.amount * 100) AS INTEGER)
				FROM invoice_receipt_references r JOIN invoices i ON i.id = r.receipt_invoice_id
				WHERE r.paid_invoice_id = ?1 AND i.document_status <> 'A'),
		versions(id, replaces, day) AS (
			SELECT i.id, i.replaces_invoice_id, i.invoice_date FROM invoices i JOIN docs ON docs.id = i.id
			UNION ALL SELECT v.id, old.replaces_invoice_id, old.invoice_date
				FROM versions v JOIN invoices old ON old.id = v.replaces)
		SELECT docs.id, docs.skip, docs.take, p.method, p.amount, v.day FROM versions v
		JOIN docs ON docs.id = v.id JOIN invoice_payments p ON p.invoice_id = v.id
		WHERE v.replaces IS NULL ORDER BY v.day, (SELECT rowid FROM invoices WHERE id = v.id), p.rowid`, documentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SAFTReceived
	var current string
	var skip, take decimal.Decimal
	for rows.Next() {
		var r SAFTReceived
		var doc string
		var skipCents int64
		var takeCents sql.NullInt64
		if err := rows.Scan(&doc, &skipCents, &takeCents, &r.Method, &r.Amount, &r.Date); err != nil {
			return nil, err
		}
		if doc != current {
			current, skip, take = doc, decimal.New(skipCents, -2), decimal.New(takeCents.Int64, -2)
		}
		amount, err := compliance.ParseDecimal(r.Amount)
		if err != nil {
			return nil, err
		}
		if takeCents.Valid { // its part of a receipt: the money of the lines before it is not its own
			before := decimal.Min(skip, amount)
			skip = skip.Sub(before)
			amount = decimal.Min(amount.Sub(before), take)
			take = take.Sub(amount)
		}
		if !amount.IsPositive() || !domain.IsSettlingPaymentMethod(r.Method) {
			continue
		}
		r.Amount = compliance.Money2(amount)
		out = append(out, r)
	}
	return out, rows.Err()
}
