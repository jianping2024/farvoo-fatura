package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
)

// saleSupplyDate is the ONLY decision of the day a sale's goods or services were supplied (SAF-T
// TaxPointDate; Despacho 8632/2014 3.2.12): the day a corrected document had, the day the operator gave,
// the day of the credited invoice this one corrects, the oldest delivery note (Portaria 302/2016
// 4.1.4.19.9). Empty means the day of the invoice, also when the supply is still to come (AT FAQ 2772).
// An invoice that corrects another always states it (Ofício-Circulado 25131/2026, 66).
func saleSupplyDate(tx *sql.Tx, p IssueParams, credited replacedDocument, invoiceDate string) (string, error) {
	if p.correction != nil {
		return p.correction.replaces.Date, nil
	}
	date := strings.TrimSpace(p.SupplyDate)
	if date != "" {
		if _, err := time.Parse(time.DateOnly, date); err != nil || date > invoiceDate {
			return "", refusal.New(refusal.SupplyDateInvalid, "store: supply date %q is not a day up to %s", date, invoiceDate)
		}
	} else if date = credited.Date; date == "" {
		for _, id := range p.DeliveryNoteIDs {
			var day string
			err := tx.QueryRow(`SELECT invoice_date FROM invoices WHERE id = ? AND document_type = 'GR'`, strings.TrimSpace(id)).Scan(&day)
			if errors.Is(err, sql.ErrNoRows) {
				continue // linkDeliveryNotesInTx refuses it
			}
			if err != nil {
				return "", err
			}
			if date == "" || day < date {
				date = day
			}
		}
	}
	if date == "" || date > invoiceDate {
		date = invoiceDate
	}
	if date == invoiceDate && credited.ID == "" {
		return "", nil
	}
	return date, nil
}

// creditedSale reads the invoice this sale corrects: one credited in full. Issuing again twice may be right
// (the sale is split), so it asks for confirmation, no more.
func creditedSale(tx *sql.Tx, p IssueParams) (replacedDocument, error) {
	var doc replacedDocument
	if p.CorrectsInvoiceID == "" {
		return doc, nil
	}
	var docType, status string
	err := tx.QueryRow(`SELECT i.id, `+quotedNo("i")+`, COALESCE(i.supply_date, i.invoice_date), i.document_type, i.document_status
		FROM invoices i WHERE i.id = ? AND i.store_id = ?`, p.CorrectsInvoiceID, p.StoreID).
		Scan(&doc.ID, &doc.InvoiceNo, &doc.Date, &docType, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return doc, ErrNotFound
	}
	if err != nil || p.correction != nil { // a corrected document takes over the link as it was
		return doc, err
	}
	if !domain.CanInvoiceAgain(domain.DocumentType(docType), domain.DocumentStatus(status)) {
		return doc, refusal.New(refusal.InvoiceAgainNotAllowed, "store: %s is not credited in full", doc.InvoiceNo)
	}
	again, err := correctingSales(tx, doc.ID)
	if err != nil {
		return doc, err
	}
	if len(again) > 0 && !p.ConfirmInvoiceAgain {
		return doc, refusal.New(refusal.InvoicedAgain, "store: %s was already invoiced again as %s", doc.InvoiceNo, strings.Join(again, ", "))
	}
	return doc, nil
}

// linkCreditedSaleInTx is the ONLY writer of invoice_correction_references (inside the sale tx).
func linkCreditedSaleInTx(tx *sql.Tx, credited replacedDocument, saleID, nowRFC string) error {
	if credited.ID == "" {
		return nil
	}
	_, err := tx.Exec(`INSERT INTO invoice_correction_references (sale_invoice_id, credited_invoice_id, created_at) VALUES (?, ?, ?)`,
		saleID, credited.ID, nowRFC)
	return err
}

// correctingSales are the numbers of the valid sales that correct a credited invoice.
func correctingSales(q creditLineQuerier, creditedID string) ([]string, error) {
	return queryStrings(q, `SELECT s.invoice_no FROM invoice_correction_references r JOIN invoices s ON s.id = r.sale_invoice_id
		WHERE r.credited_invoice_id = ? AND s.document_status <> 'A' ORDER BY s.rowid`, creditedID)
}

// CorrectingSales is correctingSales outside a transaction.
func (d *DB) CorrectingSales(creditedID string) ([]string, error) {
	return correctingSales(d.SQL, creditedID)
}
