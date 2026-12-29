package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/fiscalsigning"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

func seedTestInvoiceForEmail(t *testing.T, db *store.DB, docID, docType, invoiceNo, customerTaxID string) {
	t.Helper()
	if err := db.UpsertTaxpayer(store.TaxpayerInput{
		StoreID:               "store-1",
		TaxRegistrationNumber: "517535009",
		LegalName:             "Restaurante Exemplo Lda",
		BusinessName:          "Restaurante Exemplo",
		AddressDetail:         "Rua Exemplo 10",
		City:                  "Lisboa",
		PostalCode:            "1000-001",
		Country:               "PT",
		Timezone:              "Europe/Lisbon",
		Email:                 "LOJA@Exemplo.PT",
	}); err != nil {
		t.Fatal(err)
	}
	_, _ = db.SQL.Exec(`INSERT OR IGNORE INTO operators (
		id, mesa_user_id, store_id, role, display_name, active, can_issue_nc, created_at, updated_at
	) VALUES ('op-1', 'mesa-1', 'store-1', 'admin', 'Admin', 1, 1, datetime('now'), datetime('now'))`)
	_, _ = db.SQL.Exec(`INSERT OR IGNORE INTO series (
		id, store_id, document_type, series_code, validation_code, fiscal_year, last_number, last_hash, status, created_at, updated_at
	) VALUES ('ser-1', 'store-1', ?, 'SER2026', 'ABCD1234', 2026, 1, '', 'ACTIVE', datetime('now'), datetime('now'))`, docType)

	custID := "cust-final"
	if customerTaxID == "999999990" {
		_, _ = db.SQL.Exec(`INSERT OR IGNORE INTO customers (
			id, customer_tax_id, company_name, address_detail, city, postal_code, country,
			account_id, self_billing_indicator, completeness_status, created_at, updated_at
		) VALUES ('cust-final', '999999990', 'Consumidor Final', 'Desconhecido', 'Desconhecido', 'Desconhecido', 'PT',
			'Desconhecido', 0, 'SYSTEM_DEFAULT', datetime('now'), datetime('now'))`)
	} else {
		row, err := db.UpsertLocalCustomer(store.LocalCustomerInput{
			CustomerTaxID: customerTaxID, CompanyName: "Cliente Lda",
			AddressDetail: "Av. Liberdade 1", City: "Lisboa", PostalCode: "1250-001", Country: "PT",
		})
		if err != nil {
			t.Fatal(err)
		}
		custID = row.ID
	}

	hash := "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789abcdefghijklmnopqrstuvwxyz=="
	_, err := db.SQL.Exec(`INSERT INTO invoices (
		id, store_id, document_type, series_id, series_code, sequence_number, invoice_no, atcud,
		hash, hash_control, signing_key_version, previous_hash, qr_content,
		invoice_date, system_entry_date, document_status, print_status,
		gross_total, net_total, tax_payable, customer_id, source_id, software_certificate_number, created_at
	) VALUES (?, 'store-1', ?, 'ser-1', 'SER2026', 1, ?, 'ABCD1234-1',
		?, 1, 1, '', 'A:517535009*B:'||?,
		'2026-12-25', '2026-12-25T10:15:30', 'SIGNED', 'PRINTED',
		'12.30', '10.00', '2.30', ?, 'op-1', '1234', '2026-12-25T10:15:30Z')`,
		docID, docType, invoiceNo, hash, customerTaxID, custID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.SQL.Exec(`INSERT INTO invoice_customer_snapshots (
		invoice_id, customer_tax_id, company_name, address_detail, city, postal_code, country
	) VALUES (?, ?, 'Cliente Lda', 'Av. Liberdade 1', 'Lisboa', '1250-001', 'PT')`, docID, customerTaxID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.SQL.Exec(`INSERT INTO invoice_lines (
		id, invoice_id, line_number, product_code, product_description, display_name,
		quantity, unit_of_measure, unit_price_gross, line_before_discount, discount_amount, unit_price_net, line_gross, line_net, line_tax,
		vat_rate, tax_code
	) VALUES ('line-'||?, ?, 1, 'P1', 'Prato do Dia', 'Prato do Dia', '1', 'UN', '13.67', '13.67', '1.37', '10.00', '12.30', '10.00', '2.30', '0.23', 'NOR')`,
		docID, docID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.SQL.Exec(`INSERT INTO invoice_payments (id, invoice_id, method, amount, paid_at, operator_id)
		VALUES ('pay-'||?, ?, 'MULTIBANCO', '12.30', '2026-12-25T10:15:30Z', 'op-1')`, docID, docID)
	if err != nil {
		t.Fatal(err)
	}
}

func TestEmailInvoice_OriginalSecondCopyAndSaveCustomer(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "fiscal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	seedTestInvoiceForEmail(t, db, "inv-1", "FT", "FT 2026/1", "517535009")

	var got []fiscalsigning.InvoiceEmailRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/print-agent/invoice-email" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		var req fiscalsigning.InvoiceEmailRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		got = append(got, req)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true, "provider": "resend", "provider_message_id": "re_1", "file_name": "FT_2026_1.pdf",
		})
	}))
	defer srv.Close()

	svc := New(db, nil, nil, dir, "store-1")
	svc.SetCloudProvision(CloudProvision{APIBase: srv.URL, JWT: "jwt-1"})

	res1, err := svc.EmailInvoice(context.Background(), EmailInvoiceInput{
		StoreID: "store-1", DocumentID: "inv-1", To: " Cliente@Empresa.PT ",
		Locale: "pt-PT", SaveToCustomer: true, OperatorID: "op-1",
	})
	if err != nil {
		t.Fatalf("first EmailInvoice failed: %v", err)
	}
	if res1.CopyLabel != "ORIGINAL" || res1.To != "cliente@empresa.pt" || res1.Provider != "resend" {
		t.Fatalf("unexpected first result: %+v", res1)
	}
	if got[0].ReplyTo != "loja@exemplo.pt" {
		t.Fatalf("expected reply_to loja@exemplo.pt, got %q", got[0].ReplyTo)
	}
	if got[0].Document.Hash4Chars != "AKU4" {
		t.Fatalf("unexpected hash_4chars: %q", got[0].Document.Hash4Chars)
	}
	if len(got[0].VATSummary) != 1 || got[0].VATSummary[0].TaxAmount != "2.30" {
		t.Fatalf("unexpected vat summary: %+v", got[0].VATSummary)
	}

	if ln := got[0].Lines[0]; ln.LineBeforeDiscount != "13.67" || ln.DiscountAmount != "1.37" || ln.LineGross != "12.30" || ln.VATRate != "23" || got[0].VATSummary[0].VATRate != "23" {
		t.Fatalf("discount or VAT rate: %+v %+v", ln, got[0].VATSummary)
	}

	cust, err := db.GetCustomerByTaxID("517535009")
	if err != nil {
		t.Fatal(err)
	}
	if cust.Email != "cliente@empresa.pt" {
		t.Fatalf("expected customer email saved, got %q", cust.Email)
	}

	// Second send must be marked SECOND_COPY.
	res2, err := svc.EmailInvoice(context.Background(), EmailInvoiceInput{
		StoreID: "store-1", DocumentID: "inv-1", To: "other@empresa.pt",
		Locale: "en", OperatorID: "op-1",
	})
	if err != nil {
		t.Fatalf("second EmailInvoice failed: %v", err)
	}
	if res2.CopyLabel != "SECOND_COPY" {
		t.Fatalf("expected SECOND_COPY, got %q", res2.CopyLabel)
	}

	logs, err := svc.ListInvoiceEmailLogs("store-1", "inv-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 2 {
		t.Fatalf("expected 2 email logs, got %d", len(logs))
	}

	var auditCount int
	_ = db.SQL.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='EMAIL_INVOICE' AND entity_id='inv-1'`).Scan(&auditCount)
	if auditCount != 2 {
		t.Fatalf("expected 2 EMAIL_INVOICE audit rows, got %d", auditCount)
	}
}

func TestEmailInvoice_RejectsGRAndFinalConsumerSaveAndLogsFailure(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "fiscal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	seedTestInvoiceForEmail(t, db, "inv-gr", "GR", "GR 2026/1", "999999990")
	seedTestInvoiceForEmail(t, db, "inv-fs", "FS", "FS 2026/1", "999999990")

	if err := db.UpdateCustomerEmail("999999990", "leak@example.pt"); err == nil {
		t.Fatal("expected UpdateCustomerEmail to reject 999999990")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "rate_limited", "retry_after_sec": 30})
	}))
	defer srv.Close()

	svc := New(db, nil, nil, dir, "store-1")
	svc.SetCloudProvision(CloudProvision{APIBase: srv.URL, JWT: "jwt-1"})

	var ce *CodedError
	_, err = svc.EmailInvoice(context.Background(), EmailInvoiceInput{
		StoreID: "store-1", DocumentID: "inv-gr", To: "a@b.pt", OperatorID: "op-1",
	})
	if !errors.As(err, &ce) || ce.Code != ErrCodeDocTypeNotEmailable {
		t.Fatalf("expected doc_type_not_emailable, got %v", err)
	}

	_, err = svc.EmailInvoice(context.Background(), EmailInvoiceInput{
		StoreID: "store-1", DocumentID: "inv-fs", To: "a@b.pt", OperatorID: "op-1",
	})
	if !errors.As(err, &ce) || ce.Code != ErrCodeRateLimited {
		t.Fatalf("expected rate_limited, got %v", err)
	}

	logs, err := svc.ListInvoiceEmailLogs("store-1", "inv-fs")
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || logs[0].Status != "failed" || logs[0].ErrorCode != "rate_limited" {
		t.Fatalf("unexpected failed log: %+v", logs)
	}
}

// The PDF prints the same mandatory texts as paper: they are sent, not rewritten in the cloud.
func TestEmailInvoice_SendsMandatoryTexts(t *testing.T) {
	const notInvoice = "Este documento não serve de fatura"
	for docType, want := range map[string][2]string{
		"FT": {"AKU4-Processado por programa certificado n.º 1234/AT", ""},
		"NC": {"AKU4-Processado por programa certificado n.º 1234/AT", ""},
		"PF": {"AKU4-Processado por programa certificado n.º 1234/AT", notInvoice},
		"RG": {"AKU4-Emitido por programa certificado n.º 1234/AT", notInvoice},
	} {
		dir := t.TempDir()
		db, err := store.Open(filepath.Join(dir, "fiscal.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		seedTestInvoiceForEmail(t, db, "doc", docType, docType+" 2026/1", "517535009")
		if _, err := db.SQL.Exec(`UPDATE invoice_payments SET method = 'CASH'`); err != nil {
			t.Fatal(err)
		}
		var got fiscalsigning.InvoiceEmailRequest
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&got)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		}))
		defer srv.Close()
		svc := New(db, nil, nil, dir, "store-1")
		svc.SetCloudProvision(CloudProvision{APIBase: srv.URL, JWT: "jwt-1"})
		if _, err := svc.EmailInvoice(context.Background(), EmailInvoiceInput{StoreID: "store-1", DocumentID: "doc", To: "a@b.pt", OperatorID: "op-1"}); err != nil {
			t.Fatal(docType, err)
		}
		if text := [2]string{got.Document.CertificationText, got.Document.NatureNotice}; text != want || got.Payments[0].Method != "Numerário" {
			t.Errorf("%s: %q, payment %q", docType, text, got.Payments[0].Method)
		}
	}
}
