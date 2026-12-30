package service_test

import (
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// The store's NIF is on every document it issued: it must be a real one, and stays once there is one.
func TestStoreNIF(t *testing.T) {
	db, svc := seedService(t)
	saved, err := db.GetTaxpayerSettings("store-demo-001")
	if err != nil {
		t.Fatal(err)
	}
	save := func(nif, city string) string {
		err := svc.UpsertTaxpayer(store.TaxpayerInput{StoreID: "store-demo-001", TaxRegistrationNumber: nif,
			LegalName: "Demo Lda", AddressDetail: "Rua 1", City: city, PostalCode: "1000-001"})
		if err == nil {
			return ""
		}
		re := refusal.As(err)
		if re == nil {
			t.Fatal(err)
		}
		return re.Code
	}
	state := func() string {
		return queryText(t, db, `SELECT tax_registration_number, city FROM taxpayer_settings WHERE store_id = ?`, "store-demo-001")
	}
	for _, bad := range []string{"123", "DE123456789", "111111111", "999999990", "5195503910"} {
		mustEqual(t, bad, save(bad, "Porto"), refusal.TaxpayerNIFInvalid)
	}
	mustEqual(t, "nothing saved", state(), saved.TaxRegistrationNumber+"|"+saved.City)
	mustEqual(t, "before the first document", save("509 442 013", "Porto"), "")
	mustEqual(t, "saved clean", state(), "509442013|Porto")
	if locked, err := db.StoreNIFLocked("store-demo-001"); err != nil || locked {
		t.Fatal(locked, err)
	}

	if _, err := issueOrder(svc, manualOrder("nif-lock", "FT")); err != nil {
		t.Fatal(err)
	}
	if locked, err := db.StoreNIFLocked("store-demo-001"); err != nil || !locked {
		t.Fatal(locked, err)
	}
	mustEqual(t, "after it", save("517535009", "Faro"), refusal.TaxpayerNIFLocked)
	mustEqual(t, "nothing changed", state(), "509442013|Porto")
	mustEqual(t, "the rest still changes", save("509442013", "Faro"), "")
	mustEqual(t, "address", state(), "509442013|Faro")
}

// Only an FT may be left unpaid: an FS is paid at once and an FR is itself the receipt.
func TestOnlyAnFTCanBeOnAccount(t *testing.T) {
	for _, c := range []struct{ docType, pay, want string }{
		{"FS", "ACCOUNT", refusal.PaymentMethodInvalid}, {"FR", "ACCOUNT", refusal.PaymentMethodInvalid}, {"FT", "ACCOUNT", ""},
		{"FS", "CASH", ""}, {"FR", "CARD", ""}, {"FT", "CASH", ""},
	} {
		db, svc := seedService(t)
		in := manualOrder("acc", c.docType)
		in.PaymentMethod = c.pay
		_, err := issueOrder(svc, in)
		got := ""
		if re := refusal.As(err); re != nil {
			got = re.Code
		} else if err != nil {
			t.Fatal(err)
		}
		mustEqual(t, c.docType+" "+c.pay, got, c.want)
		want := "1"
		if c.want != "" {
			want = "0" // no number is used up
		}
		mustEqual(t, c.docType+" stored", queryText(t, db, `SELECT COUNT(1) FROM invoices`), want)
	}
}
