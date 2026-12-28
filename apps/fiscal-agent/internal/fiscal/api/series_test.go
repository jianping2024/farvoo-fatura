package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/at"
	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/signer"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// Series are listed and closed by an admin with the PIN; a recovered invoice goes in and comes out of the
// same endpoints as any other.
func TestSeriesCloseAndRecoverOverHTTP(t *testing.T) {
	t.Setenv("FISCAL_ALLOW_DEV_KEY", "1")
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "fiscal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	key := filepath.Join("..", "testdata", "dev_signing_key.pem")
	sig, err := signer.LoadPEMFile(key, 1)
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := sig.PublicKeyPEM()
	const storeID, admin = "store-1", "op-1"
	if err := db.SeedDemoFromKeyFile(store.SeedDemoParams{StoreID: storeID, TaxpayerNIF: "517535009", LegalName: "Demo", Address: "Rua 1",
		City: "Lisboa", PostalCode: "1000-001", Timezone: "Europe/Lisbon", SeriesCode: "FT26", ValidationCode: "CSDF7T5H", FiscalYear: 2026,
		OperatorID: admin, OperatorName: "A", SigningKeyVersion: 1, InstallationID: "i", DeviceID: "d", DevicePublicKey: "x"}, key, pub); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertOperator(admin, storeID, "admin", "A", ""); err != nil {
		t.Fatal(err)
	}
	if err := db.SetOperatorPIN(storeID, admin, "482915", false); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertOperator("op-2", storeID, "cashier", "C", ""); err != nil {
		t.Fatal(err)
	}
	if err := db.SetOperatorPIN(storeID, "op-2", "482916", false); err != nil {
		t.Fatal(err)
	}
	if err := db.SetLocalDefaultStation(storeID, "st"); err != nil {
		t.Fatal(err)
	}
	svc := service.New(db, sig, &at.MockClient{ValidationCode: "CSDF7T5H"}, dir, storeID)
	if err := svc.UpsertATCredentials(storeID, "517535009/1", "mock-only"); err != nil {
		t.Fatal(err)
	}
	sm, err := NewSessionManager(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	if err := Mount(mux, HandlerDeps{Fiscal: svc, StoreID: storeID, DataDir: dir, Sessions: sm}); err != nil {
		t.Fatal(err)
	}
	var cookie *http.Cookie
	send := func(want int, method, path, body string) map[string]any {
		t.Helper()
		req := httptest.NewRequest(method, "/local/v1/"+path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:9"
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s, want %d", method, path, rec.Code, rec.Body, want)
		}
		for _, c := range rec.Result().Cookies() {
			if c.Name == sessionCookieName {
				cookie = c
			}
		}
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	const closeFT = `{"series_code":"FT26","reason":"Base de dados reposta","pin":"482915"}`
	send(200, "POST", "setup/login", `{"operator_id":"op-2","pin":"482916"}`)
	send(403, "GET", "setup/series", "")
	send(403, "POST", "setup/series/close", closeFT)
	send(200, "POST", "setup/login", `{"operator_id":"op-1","pin":"482915"}`)

	send(200, "POST", "setup/series/register", `{"series_code":"RFT1","document_type":"FT","purpose":"recovery","fiscal_year":2026}`)
	st := send(200, "GET", "setup/status", "")
	if got, _ := json.Marshal(st["recovery_series_types"]); string(got) != `["FT"]` {
		t.Fatalf("recovery types %s", got)
	}
	issued := send(200, "POST", "fiscal-documents/manual", `{"request_id":"r1","station_id":"st","document_type":"FT","customer_nif":"509442013","payment_method":"CASH",
		"lines":[{"display_name":"Menu","saft_name":"Menu","unit_price_gross":"9.50","vat_rate_percent":"13","quantity":"1"}],
		"recovery":{"source":"M","series":"abc","number":"00001","date":"2026-02-20"}}`)
	det := send(200, "GET", "fiscal-documents/"+issued["document_id"].(string), "")
	if det["recovered_from"] != "FTM abc/00001" || det["issued_at"] != "2026-02-20" || det["recovered_at"] == nil || fmt.Sprint(det["buyer_details_missing"]) != "[name detail city postal_code]" {
		t.Fatalf("detail %v", det)
	}
	// Found under its own number and under the original's.
	for _, q := range []string{"RFT1", "abc/00001"} {
		list := send(200, "GET", "fiscal-documents?from=2026-02-20&to=2026-02-20&q="+q, "")
		if list["total"] != float64(1) {
			t.Fatalf("search %s: %v", q, list)
		}
	}

	if e := send(401, "POST", "setup/series/close", strings.Replace(closeFT, "482915", "000001", 1)); e["error"] != "pin_wrong" {
		t.Fatalf("%v", e)
	}
	if res := send(200, "POST", "setup/series/close", closeFT); res["at"] != service.SeriesATNotNeeded && res["at"] != service.SeriesATTold {
		t.Fatalf("%v", res)
	}
	if st := send(200, "GET", "setup/status", ""); st["series_ok"] != false || st["series_types"] == nil {
		t.Fatalf("status after closing: %v", st)
	}
}
