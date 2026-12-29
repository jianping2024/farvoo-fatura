package store

// ReceiptOriginalReference is what an RG settles (detail read model): the sale, and line by line the sale
// itself or its debit notes.
type ReceiptOriginalReference struct {
	OriginalInvoiceID string
	OriginalInvoiceNo string
	Paid              []ReceivableDocument
}

// ReceiptOriginalForDocument is the ONLY reader for RG → documents it settles.
func (d *DB) ReceiptOriginalForDocument(receiptInvoiceID string) (*ReceiptOriginalReference, error) {
	rows, err := d.SQL.Query(`SELECT r.original_invoice_id, `+quotedNo("o")+`, r.paid_invoice_id, r.paid_invoice_no, r.amount
		FROM invoice_receipt_references r JOIN invoices o ON o.id = r.original_invoice_id
		WHERE r.receipt_invoice_id = ? ORDER BY r.line_number`, receiptInvoiceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ref ReceiptOriginalReference
	for rows.Next() {
		var doc ReceivableDocument
		if err := rows.Scan(&ref.OriginalInvoiceID, &ref.OriginalInvoiceNo, &doc.DocumentID, &doc.InvoiceNo, &doc.Amount); err != nil {
			return nil, err
		}
		ref.Paid = append(ref.Paid, doc)
	}
	return &ref, rows.Err()
}

// receiptsPaying are the numbers of the valid receipts that settle a document, whole or in part.
func receiptsPaying(q creditLineQuerier, documentID string) ([]string, error) {
	return queryStrings(q, `SELECT i.invoice_no FROM invoice_receipt_references r JOIN invoices i ON i.id = r.receipt_invoice_id
		WHERE r.paid_invoice_id = ? AND i.document_status <> 'A' ORDER BY i.rowid`, documentID)
}
