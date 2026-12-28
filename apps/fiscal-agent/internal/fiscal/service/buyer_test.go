package service_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/catalog"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

const (
	companyNIF = "503504564"
	personNIF  = "123456789"
	buyerRow   = `SELECT customer_tax_id, company_name, address_detail, city, postal_code FROM invoice_customer_snapshots WHERE invoice_id = ?`
	savedBuyer = `SELECT company_name, address_detail, city, postal_code FROM customers WHERE customer_tax_id = ?`
)

func buyerOrder(reqID, docType, nif, name, street, city, postal string, business bool) catalog.ManualIssueInput {
	in := manualOrder(reqID, docType)
	in.CustomerNIF, in.CustomerName, in.RecipientIsVATPayer = nif, name, &business
	in.CustomerAddress, in.CustomerCity, in.CustomerPostalCode = street, city, postal
	return in
}

// CIVA art. 36 n.5 a) wants the name and address of a taxable person, but customers often give the NIF
// alone: the invoice is issued all the same and says what is missing.
func TestMissingBuyerDetailsNeverStopASale(t *testing.T) {
	n := 0
	for _, docType := range []string{"FT", "FR"} {
		db, svc := seedService(t)
		for _, c := range []struct {
			nif, name, street, city, postal string
			business                        bool
			missing                         string
		}{
			{companyNIF, "", "", "", "", false, "name detail city postal_code"},
			{"500697256", "Certa Lda", "", "", "", false, "detail city postal_code"},
			{"500697256", "Certa Lda", "Rua 9", "", "", false, "city postal_code"},
			{"500697256", "Certa Lda", "Rua 9", "Braga", "4700", false, "postal_code"},
			{"509442013", "Outra Lda", "Rua 9", "Braga", "4700-001", false, ""},
			{"500697256", "Certa Lda", "Rua 9", "Braga", "4700-001", false, ""},
			{personNIF, "Ana", "", "", "", true, "detail city postal_code"},
			{personNIF, "Ana", "", "", "", false, ""},
		} {
			n++
			inv, err := issueOrder(svc, buyerOrder(fmt.Sprintf("b-%d", n), docType, c.nif, c.name, c.street, c.city, c.postal, c.business))
			if err != nil {
				t.Fatalf("%s %+v refused: %v", docType, c, err)
			}
			d, err := svc.GetInvoiceDetail(inv.DocumentID)
			if err != nil || strings.Join(inv.BuyerDetailsMissing, " ") != c.missing || strings.Join(d.BuyerDetailsMissing, " ") != c.missing || d.BuyerIsBusiness != c.business {
				t.Fatalf("%s %+v: issued %v, detail %v %v, %v", docType, c, inv.BuyerDetailsMissing, d.BuyerDetailsMissing, d.BuyerIsBusiness, err)
			}
		}
		mustEqual(t, "wrong postal code replaced", queryText(t, db, savedBuyer, "500697256"), "Certa Lda|Rua 9|Braga|4700-001")
	}
}

func TestBuyersWithoutAddressAreNotMarked(t *testing.T) {
	db, svc := seedService(t)
	for i, c := range []struct{ docType, nif, row string }{
		{"FT", personNIF, "123456789|123456789|Desconhecido|Desconhecido|Desconhecido"},
		{"FR", "", "999999990|Consumidor Final|Desconhecido|Desconhecido|Desconhecido"},
		{"FS", companyNIF, "503504564|503504564|Desconhecido|Desconhecido|Desconhecido"},
	} {
		inv, err := issueOrder(svc, buyerOrder("n-"+string(rune('1'+i)), c.docType, c.nif, "", "", "", "", false))
		if err != nil {
			t.Fatalf("%s %s: %v", c.docType, c.nif, err)
		}
		mustEqual(t, c.docType, queryText(t, db, buyerRow, inv.DocumentID), c.row)
		if d, err := svc.GetInvoiceDetail(inv.DocumentID); err != nil || d.BuyerDetailsMissing != nil {
			t.Fatalf("%s marked as missing details: %v", c.docType, err)
		}
	}
	_, err := issueOrder(svc, buyerOrder("n-9", "FT", "B12345674", "Cliente SL", "Calle 1", "Madrid", "28001", true))
	wantCode(t, err, refusal.CustomerNIFInvalid)
}

func TestBuyerIsSavedPrintedAndExported(t *testing.T) {
	db, svc := seedService(t)
	if _, err := issueOrder(svc, buyerOrder("s-0", "FS", companyNIF, "", "", "", "", false)); err != nil {
		t.Fatal(err)
	}
	inv, err := issueOrder(svc, buyerOrder("s-1", "FT", companyNIF, "Certa Lda", " Rua  9 ", "Braga", "4700-001", false))
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "document", queryText(t, db, buyerRow, inv.DocumentID), "503504564|Certa Lda|Rua 9|Braga|4700-001")
	mustEqual(t, "customer", queryText(t, db, savedBuyer, companyNIF), "Certa Lda|Rua 9|Braga|4700-001")
	var payload struct {
		Customer struct{ Address string }
	}
	if err := json.Unmarshal([]byte(queryText(t, db, `SELECT payload_json FROM local_print_jobs WHERE invoice_id = ?`, inv.DocumentID)), &payload); err != nil || payload.Customer.Address != "Rua 9, 4700-001 Braga" {
		t.Fatalf("ticket address %q %v", payload.Customer.Address, err)
	}

	// The next one needs the NIF alone, and a sale never changes what the customer list says.
	next, err := issueOrder(svc, buyerOrder("s-2", "FT", companyNIF, "", "", "", "", false))
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "next", queryText(t, db, buyerRow, next.DocumentID), "503504564|Certa Lda|Rua 9|Braga|4700-001")
	if _, err := issueOrder(svc, buyerOrder("s-3", "FT", companyNIF, "Certa Lda", "Rua 10", "Faro", "8000-001", false)); err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "customer kept", queryText(t, db, savedBuyer, companyNIF), "Certa Lda|Rua 9|Braga|4700-001")

	if _, err := svc.UpsertLocalCustomer(store.LocalCustomerInput{CustomerTaxID: "509442013", CompanyName: "Meia Lda", AddressDetail: "Rua 1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := issueOrder(svc, buyerOrder("s-5", "FT", "509442013", "", "Rua 1", "Faro", "8000-001", false)); err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "half an address completed", queryText(t, db, savedBuyer, "509442013"), "Meia Lda|Rua 1|Faro|8000-001")

	// A later simplified invoice without the address does not hide it in SAF-T.
	if _, err := issueOrder(svc, buyerOrder("s-4", "FS", companyNIF, "", "", "", "", false)); err != nil {
		t.Fatal(err)
	}
	xml := buildSAFT(t, db)
	if n := strings.Count(xml, "<CustomerTaxID>503504564</CustomerTaxID>"); n != 1 {
		t.Fatalf("%d customers", n)
	}
	for _, want := range []string{"<CompanyName>Certa Lda</CompanyName>", "<PostalCode>8000-001</PostalCode>"} {
		if !strings.Contains(xml, want) {
			t.Errorf("SAF-T lacks %s", want)
		}
	}
}

// A paid table bill is always invoiced: with the address when it is known, marked when it is not.
func TestTicketBuyerAddress(t *testing.T) {
	db, svc := seedService(t)
	issue := func(id string) *store.InvoiceDetail {
		tk := ticketOf(t, id, "FT", "A1|Menu|13.00|1|10.00|10.00|0.00|10.00")
		tk.SourceSaleID, tk.CustomerNIF, tk.CustomerName = "sale-"+id, companyNIF, "Certa Lda"
		res := issueTicket(t, svc, tk)
		d, err := svc.GetInvoiceDetail(res.DocumentID)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	first := issue("t-1")
	if first.BuyerDetailsMissing == nil || first.Customer.AddressDetail != "Desconhecido" {
		t.Fatalf("unknown address must be marked: %+v", first.Customer)
	}
	if _, err := svc.UpsertLocalCustomer(store.LocalCustomerInput{CustomerTaxID: companyNIF, CompanyName: "Certa Lda", AddressDetail: "Rua 9", City: "Braga", PostalCode: "4700-001"}); err != nil {
		t.Fatal(err)
	}
	if d := issue("t-2"); d.BuyerDetailsMissing != nil || d.Customer.AddressDetail != "Rua 9" {
		t.Fatalf("known address must be used: %+v", d.Customer)
	}

	// Correct and reissue adds the address to the first one.
	bare := domain.CorrectSaleRequest{AnnulRequest: annulReq("c-1", first.DocumentID), Buyer: domain.Buyer{NIF: companyNIF, Name: "Certa Lda"},
		StationID: "st-uat", FiscalTerminalID: domain.LoopbackFiscalTerminalID, FiscalTerminalLabel: "127.0.0.1"}
	_, err := svc.CorrectSale(context.Background(), bare)
	wantCode(t, err, refusal.CorrectionNoChange)
	fixed, err := correct(svc, "c-1", first.DocumentID, companyNIF, "Certa Lda")
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "reissued", queryText(t, db, buyerRow, fixed.DocumentID), "503504564|Certa Lda|Rua 2|Porto|4000-001")
	if d, err := svc.GetInvoiceDetail(fixed.DocumentID); err != nil || d.BuyerDetailsMissing != nil {
		t.Fatalf("still marked: %v", err)
	}

	// To another buyer who gives nothing but a NIF.
	bare.RequestID, bare.DocumentID, bare.Buyer = "c-2", fixed.DocumentID, domain.Buyer{NIF: personNIF, Business: true}
	last, err := svc.CorrectSale(context.Background(), bare)
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, "NIF alone", queryText(t, db, buyerRow, last.DocumentID), "123456789|123456789|Desconhecido|Desconhecido|Desconhecido")
	if d, err := svc.GetInvoiceDetail(last.DocumentID); err != nil || d.BuyerDetailsMissing == nil || !d.BuyerIsBusiness {
		t.Fatalf("not marked: %v", err)
	}
}
