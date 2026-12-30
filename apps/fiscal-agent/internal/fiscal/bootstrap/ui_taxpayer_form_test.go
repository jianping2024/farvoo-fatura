package bootstrap

import (
	"reflect"
	"strings"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/store"
)

// Saving the store replaces every field the Agent keeps: one the page does not show and send is wiped.
func TestStoreFormSendsEveryTaxpayerField(t *testing.T) {
	save, load := adminFunc(t, "saveTaxpayerSettings"), adminFunc(t, "loadSavedStoreForms")
	typ := reflect.TypeOf(store.TaxpayerInput{})
	for i := range typ.NumField() {
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
		if name == "store_id" { // the Agent's own store
			continue
		}
		if !strings.Contains(save, "\n        "+name+": ") {
			t.Errorf("%s is not sent: saving the store wipes it", name)
		}
		if name != "country" && name != "timezone" && !strings.Contains(load, "= t."+name) { // these two are fixed
			t.Errorf("%s is not loaded: saving the store overwrites it", name)
		}
	}
}
