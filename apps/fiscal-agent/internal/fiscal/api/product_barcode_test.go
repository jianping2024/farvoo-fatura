package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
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

func TestLookupProduct(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "f.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	deps := HandlerDeps{Fiscal: service.New(db, nil, nil, dir, "store-demo-001")}
	save := func(code string, barcodes ...string) {
		t.Helper()
		in := []store.BarcodeInput{}
		for _, b := range barcodes {
			in = append(in, store.BarcodeInput{Barcode: b})
		}
		if _, err := db.UpsertLocalFiscalProduct(store.LocalProductInput{
			ProductCode: code, DisplayName: code, SaftName: "Item " + code, UnitPriceGross: "1.00", VATRate: "23.00", Barcodes: &in,
		}); err != nil {
			t.Fatal(err)
		}
	}
	save("A", "5601234567892")
	save("UPC", "036000291452")
	save("5601234567892") // a product code equal to A's barcode
	save("OLD", "96385074")
	save("OLD")
	save("GONE", "4006381333931")
	if _, err := db.SQL.Exec(`UPDATE fiscal_products SET active = 0 WHERE product_code = 'GONE'`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, code, want string }{
		{"barcode wins over an equal product code", "5601234567892", "A"},
		{"product code", " UPC ", "UPC"},
		{"UPC-A read as EAN-13", "0036000291452", "UPC"},
		{"part of a code is no match", "560123", ""},
		{"removed barcode", "96385074", ""},
		{"inactive by barcode", "4006381333931", ""},
		{"inactive by code", "GONE", ""},
		{"empty", "", ""},
	} {
		rr := httptest.NewRecorder()
		handleLookupProduct(rr, httptest.NewRequest(http.MethodGet, "/local/v1/products/lookup?code="+url.QueryEscape(c.code), nil), deps)
		if c.want == "" {
			if rr.Code != 404 || !strings.Contains(rr.Body.String(), `"error":"product_not_found"`) {
				t.Errorf("%s: %d %s", c.name, rr.Code, rr.Body.String())
			}
		} else if rr.Code != 200 || !strings.Contains(rr.Body.String(), `"product_code":"`+c.want+`"`) || !strings.Contains(rr.Body.String(), `"barcodes":[`) {
			t.Errorf("%s: %d %s", c.name, rr.Code, rr.Body.String())
		}
	}
}
