package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

func TestUpsertProductBarcodes(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "f.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	deps := HandlerDeps{Fiscal: service.New(db, nil, nil, dir, "store-demo-001")}
	for _, c := range []struct {
		name, code, extra string
		status            int
		want              string
	}{
		{"new", "A", `"create":true,"barcodes":[{"barcode":"5601234567892"},{"barcode":"5601234567893","internal":true}]`, 200, `"is_primary":true`},
		{"code taken", "A", `"create":true,"barcodes":[]`, 409, `"error":"product_exists"`},
		{"mistyped", "B", `"barcodes":[{"barcode":"5601234567894"}]`, 400, `"error":"barcode_check_digit"`},
		{"taken barcode", "B", `"barcodes":[{"barcode":"5601234567892"}]`, 409, `"product_name":"Item A"`},
		{"none", "B", `"create":true`, 200, `"barcodes":[]`},
	} {
		body := `{"product_code":"` + c.code + `","display_name":"Item ` + c.code + `","unit_price_gross":"1.00","vat_rate":"23.00",` + c.extra + `}`
		rr := httptest.NewRecorder()
		handleUpsertProduct(rr, httptest.NewRequest(http.MethodPost, "/local/v1/products", strings.NewReader(body)), deps)
		if rr.Code != c.status || !strings.Contains(rr.Body.String(), c.want) || !json.Valid(rr.Body.Bytes()) {
			t.Errorf("%s: %d %s", c.name, rr.Code, rr.Body.String())
		}
	}
}
