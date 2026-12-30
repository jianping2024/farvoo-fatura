package store

import (
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/refusal"
)

// The customer form has no email or country: saving it leaves both alone. A new customer never replaces a saved one.
func TestSavingACustomerKeepsWhatWasNotGiven(t *testing.T) {
	db := openTestDB(t)
	email, country, none := "Cliente@example.pt", "ES", ""
	in := LocalCustomerInput{CustomerTaxID: "517535009", CompanyName: "Farvoo Lda", Country: &country, Email: &email, Create: true}
	if _, err := db.UpsertLocalCustomer(in); err != nil {
		t.Fatal(err)
	}
	in.CompanyName, in.Country, in.Email = "Outra Lda", nil, nil
	if _, err := db.UpsertLocalCustomer(in); refusal.As(err) == nil || refusal.As(err).Code != refusal.CustomerExists {
		t.Fatalf("create on a saved NIF: %v", err)
	}
	in.Create = false
	got, err := db.UpsertLocalCustomer(in)
	if err != nil {
		t.Fatal(err)
	}
	list, err := db.ListCustomersPaged(CatalogListQuery{Q: "517535009"})
	if err != nil || len(list.Items) != 1 {
		t.Fatalf("list: %v %+v", err, list)
	}
	for _, c := range []CustomerRow{*got, list.Items[0]} {
		if c.CompanyName != "Outra Lda" || c.Email != "cliente@example.pt" || c.Country != "ES" {
			t.Errorf("saved %+v", c)
		}
	}
	in.Email = &none
	if got, err = db.UpsertLocalCustomer(in); err != nil || got.Email != "" {
		t.Errorf("an email given as empty is cleared: %v %+v", err, got)
	}
}
