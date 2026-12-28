package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/at"
	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/signer"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// Admin replaces its whole status with the answer of a saved setting. Each answer must be what
// GET /setup/status says: a shorter one hid the credit, debit and annul buttons, showed the new code as the
// FT series and locked the cloud activation of a paired store.
func TestSavedSettingAnswersTheFullStatus(t *testing.T) {
	t.Setenv("FISCAL_ALLOW_DEV_KEY", "1")
	t.Setenv("FISCAL_ALLOW_LOCAL_PROVISION", "1")
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "fiscal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const storeID = "store-status"
	admin, err := db.BootstrapOwner(storeID, "Admin", "123456")
	if err != nil {
		t.Fatal(err)
	}
	pem, err := os.ReadFile(filepath.Join("..", "testdata", "dev_signing_key.pem"))
	if err != nil {
		t.Fatal(err)
	}
	key, err := signer.LoadPEM(pem, 1)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := key.PublicKeyPEM()
	if err != nil {
		t.Fatal(err)
	}
	dev, err := signer.GenerateDeviceKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := signer.SaveDeviceKey(dir, dev); err != nil {
		t.Fatal(err)
	}
	wrapped, err := signer.WrapProductPEM(&dev.Private.PublicKey, pem)
	if err != nil {
		t.Fatal(err)
	}
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true, "installation_id": "inst-1", "status": "registered", "fiscal_profile": "restaurant",
			"signing_key_version": 1, "product_public_key_pem": pub, "wrapped_private_key": wrapped,
		})
	}))
	defer cloud.Close()

	svc := service.New(db, nil, &at.MockClient{ValidationCode: "CSDF7T5H"}, dir, storeID)
	svc.SetCloudProvision(service.CloudProvision{APIBase: cloud.URL, JWT: "jwt", DeviceID: "dev-1"})
	sm, err := NewSessionManager(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	if err := Mount(mux, HandlerDeps{Fiscal: svc, StoreID: storeID, DataDir: dir, Sessions: sm}); err != nil {
		t.Fatal(err)
	}
	var cookie *http.Cookie
	send := func(method, path string, body any) map[string]any {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "/local/v1/setup/"+path, strings.NewReader(string(raw)))
		req.RemoteAddr = "127.0.0.1:9"
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		out := map[string]any{}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		for _, c := range rec.Result().Cookies() {
			if c.Name == sessionCookieName {
				cookie = c
			}
		}
		return out
	}
	type body = map[string]any
	send("POST", "login", body{"operator_id": admin, "pin": "123456"})
	series := func(docType string) body {
		return body{"document_type": docType, "series_code": docType + "2026T01", "fiscal_year": 2026}
	}
	for _, step := range []struct {
		method, path string
		body         body
	}{
		{"PUT", "taxpayer", body{"tax_registration_number": "517535009", "legal_name": "Demo", "address_detail": "Rua 1",
			"city": "Lisboa", "postal_code": "1000-001", "country": "PT", "timezone": "Europe/Lisbon"}},
		{"PUT", "at-credentials", body{"username": "517535009/1", "password": "mock-only"}},
		{"POST", "series/register", series("FT")},
		{"POST", "series/register", series("NC")},
		{"POST", "series/register", series("ND")},
		{"POST", "activate-from-cloud", body{}},
		{"POST", "activate", body{"product_private_key_pem": string(pem)}},
		{"POST", "series/register", series("PF")},
		{"POST", "series/register", series("PF")}, // already there
		{"PUT", "operator", body{"id": admin, "can_issue_nc": false}},
		{"PUT", "operator", body{"id": admin, "can_issue_nc": true}},
	} {
		got := send(step.method, step.path, step.body)
		if step.path == "series/register" {
			if got["registered_series_code"] != step.body["series_code"] || got["document_type"] != step.body["document_type"] {
				t.Errorf("registration answer %v", got)
			}
			for _, k := range []string{"registered_series_code", "document_type", "idempotent_hit"} {
				delete(got, k)
			}
		}
		if want := send("GET", "status", nil); !reflect.DeepEqual(got, want) {
			t.Errorf("%s %v\n got %v\nwant %v", step.path, step.body["document_type"], got, want)
		}
	}
	st := send("GET", "status", nil)
	if st["series_code"] != "FT2026T01" {
		t.Errorf("FT series shown as %v", st["series_code"])
	}
	for _, k := range []string{"cloud_paired_ok", "operator_can_issue_nc", "ready_to_credit", "ready_to_debit"} {
		if st[k] != true {
			t.Errorf("%s = %v", k, st[k])
		}
	}
}
