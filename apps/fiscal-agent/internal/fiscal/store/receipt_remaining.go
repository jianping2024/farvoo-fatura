package store

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"farvoo-fiscal-agent/internal/fiscal/compliance"
	"farvoo-fiscal-agent/internal/fiscal/domain"

	"github.com/shopspring/decimal"
)

// ReceiptInvoiceRemaining is what is still owed on a sale and its debit notes.
type ReceiptInvoiceRemaining struct {
	GrossTotal               string `json:"gross_total"`
	CreditedGrossTotal       string `json:"credited_gross_total"`
	SettledAtIssueTotal      string `json:"settled_at_issue_total"`
	ReceivedGrossTotal       string `json:"received_gross_total"`
	RemainingReceivableTotal string `json:"remaining_receivable_total"`

	Documents []ReceivableDocument // what makes up the remaining total, in the order it is paid
}

// ReceivableDocument is a sale or debit note with the part of it that is owed, or that a receipt settles.
type ReceivableDocument struct {
	DocumentID string `json:"document_id"`
	InvoiceNo  string `json:"invoice_no"`
	Amount     string `json:"amount"`
}

// ReceiptRemainingForInvoice is the ONLY reader/calculator of what a customer owes (RG ceiling).
func (d *DB) ReceiptRemainingForInvoice(invoiceID string) (*ReceiptInvoiceRemaining, error) {
	return receiptRemaining(d.SQL, invoiceID)
}

type receiptQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
	Query(query string, args ...any) (*sql.Rows, error)
}

// receiptRemaining: sale + debit notes - credit notes - paid at issue - receipts. The sale is paid first,
// then its debit notes, oldest first.
func receiptRemaining(q receiptQuerier, invoiceID string) (*ReceiptInvoiceRemaining, error) {
	var gross, credited, debited, received decimal.Decimal
	sale := ReceivableDocument{DocumentID: invoiceID}
	err := q.QueryRow(`SELECT gross_total, COALESCE(credited_gross_total,'0.00'), COALESCE(debited_gross_total,'0.00'),
		COALESCE(received_gross_total,'0.00'), `+quotedNo("invoices")+` FROM invoices WHERE id = ?`, invoiceID).
		Scan(&gross, &credited, &debited, &received, &sale.InvoiceNo)
	if err != nil {
		return nil, err
	}
	settled, err := settledAtIssueTotal(q, invoiceID)
	if err != nil {
		return nil, err
	}
	remaining := decimal.Max(gross.Add(debited).Sub(credited).Sub(settled).Sub(received), decimal.Zero)
	out := &ReceiptInvoiceRemaining{
		GrossTotal:               compliance.Money2(gross),
		CreditedGrossTotal:       compliance.Money2(credited),
		SettledAtIssueTotal:      compliance.Money2(settled),
		ReceivedGrossTotal:       compliance.Money2(received),
		RemainingReceivableTotal: compliance.Money2(remaining),
	}

	// A credit note names the sale, but one within the amount debited is there to take the debit back.
	ofSale := gross.Sub(settled)
	if credited.GreaterThan(debited) {
		ofSale = ofSale.Sub(credited)
	}
	rows, err := q.Query(`SELECT i.id, `+quotedNo("i")+`, i.gross_total, COALESCE((SELECT json_group_array(r.amount)
			FROM invoice_receipt_references r JOIN invoices rg ON rg.id = r.receipt_invoice_id
			WHERE r.paid_invoice_id = i.id AND rg.document_status <> 'A'), '[]')
		FROM invoices i WHERE i.id = ?1 OR i.document_type = 'ND' AND i.document_status <> 'A' AND i.id IN (
			SELECT il.invoice_id FROM invoice_line_references lr JOIN invoice_lines il ON il.id = lr.credit_line_id
			WHERE lr.original_invoice_id = ?1)
		ORDER BY i.id <> ?1, i.rowid`, invoiceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var doc ReceivableDocument
		var open decimal.Decimal
		var paidJSON string
		if err := rows.Scan(&doc.DocumentID, &doc.InvoiceNo, &open, &paidJSON); err != nil {
			return nil, err
		}
		if doc.DocumentID == invoiceID {
			open = ofSale
		}
		var paid []decimal.Decimal
		if err := json.Unmarshal([]byte(paidJSON), &paid); err != nil {
			return nil, fmt.Errorf("store: receipts of %s: %w", doc.InvoiceNo, err)
		}
		for _, amount := range paid {
			open = open.Sub(amount)
		}
		if open = decimal.Min(open, remaining); !open.IsPositive() {
			continue
		}
		remaining = remaining.Sub(open)
		doc.Amount = compliance.Money2(open)
		out.Documents = append(out.Documents, doc)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if remaining.IsPositive() {
		return nil, fmt.Errorf("store: %s of what is owed on %s belongs to no document", remaining, sale.InvoiceNo)
	}
	return out, nil
}

// settle splits an amount received over the documents owed, in order.
func (r *ReceiptInvoiceRemaining) settle(amount decimal.Decimal) ([]ReceivableDocument, error) {
	var out []ReceivableDocument
	for _, doc := range r.Documents {
		owed, err := compliance.ParseDecimal(doc.Amount)
		if err != nil {
			return nil, err
		}
		part := decimal.Min(owed, amount)
		if !part.IsPositive() {
			break
		}
		amount = amount.Sub(part)
		doc.Amount = compliance.Money2(part)
		out = append(out, doc)
	}
	if amount.IsPositive() {
		return nil, ErrReceiptAmountExceeded
	}
	return out, nil
}

// settledAtIssueTotal sums invoice_payments that settle at issue (excludes ACCOUNT).
func settledAtIssueTotal(q receiptQuerier, invoiceID string) (decimal.Decimal, error) {
	rows, err := q.Query(`SELECT method, amount FROM invoice_payments WHERE invoice_id = ?`, invoiceID)
	if err != nil {
		return decimal.Zero, err
	}
	defer rows.Close()
	sum := decimal.Zero
	for rows.Next() {
		var method, amount string
		if err := rows.Scan(&method, &amount); err != nil {
			return decimal.Zero, err
		}
		if !domain.IsSettlingPaymentMethod(method) {
			continue
		}
		amt, err := compliance.ParseDecimal(amount)
		if err != nil {
			return decimal.Zero, fmt.Errorf("store: payment amount: %w", err)
		}
		sum = sum.Add(amt)
	}
	return sum, rows.Err()
}
