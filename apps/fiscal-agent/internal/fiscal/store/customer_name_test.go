package store

import "testing"

// A NIF saved under the walk-in name before domain.BuyerName: migration 025 turns it into
// "name missing" (stored as the NIF), and the list has the fields a customer keeps.
func TestMigrate025ClearsPlaceholderCustomerNames(t *testing.T) {
	db := openTestDB(t)
	email := "a@example.com"
	for _, c := range [][2]string{{"517535009", "Farvoo Lda"}, {"509442013", "x"}} {
		if _, err := db.UpsertLocalCustomer(LocalCustomerInput{
			CustomerTaxID: c[0], CompanyName: c[1], City: "Lisboa", Email: &email,
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		`UPDATE customers SET company_name = 'Consumidor Final' WHERE customer_tax_id = '509442013'`,
		`DELETE FROM schema_migrations WHERE version = '025_customer_placeholder_names.sql'`,
	} {
		if _, err := db.SQL.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Migrate(); err != nil {
		t.Fatal(err)
	}
	res, err := db.ListCustomersPaged(CatalogListQuery{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]CustomerRow{}
	for _, r := range res.Items {
		got[r.CustomerTaxID] = r
	}
	if got["509442013"].CompanyName != "509442013" || got["517535009"].CompanyName != "Farvoo Lda" ||
		got["999999990"].CompanyName != "Consumidor Final" {
		t.Fatalf("names after migration: %+v", res.Items)
	}
	if res.Items[0].CustomerTaxID != "509442013" {
		t.Fatalf("missing names must come first: %+v", res.Items)
	}
	if r := got["509442013"]; r.City != "Lisboa" || r.Email != "a@example.com" {
		t.Fatalf("list must return address and email: %+v", r)
	}
}
