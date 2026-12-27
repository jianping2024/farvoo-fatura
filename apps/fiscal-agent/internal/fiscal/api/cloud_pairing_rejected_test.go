package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// The Admin logs the operator out on 401. A cloud that rejects the pairing token must therefore
// answer with its own code, whichever cloud call is refused, and leave the session alone.
func TestActivateFromCloud_RejectedPairingIsNotASessionError(t *testing.T) {
	const register = "/api/print-agent/fiscal-signing/register"
	const policy = "/api/print-agent/fiscal-store-policy"
	const provision = "/api/print-agent/fiscal-signing/provision"
	for name, rejected := range map[string]string{"register": register, "policy": policy, "provision": provision} {
		t.Run(name, func(t *testing.T) {
			cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == rejected {
					http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok": true, "installation_id": "inst-1", "status": "registered", "fiscal_profile": "restaurant",
				})
			}))
			defer cloud.Close()

			dir := t.TempDir()
			db, err := store.Open(filepath.Join(dir, "fiscal.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			storeID := "store-rejected"
			if err := db.UpsertTaxpayer(store.TaxpayerInput{
				StoreID: storeID, TaxRegistrationNumber: "517535009", LegalName: "Demo",
				AddressDetail: "Rua 1", City: "Lisboa", PostalCode: "1000-001", Country: "PT", Timezone: "Europe/Lisbon",
			}); err != nil {
				t.Fatal(err)
			}
			svc := service.New(db, nil, nil, dir, storeID)
			svc.SetCloudProvision(service.CloudProvision{APIBase: cloud.URL, JWT: "revoked", DeviceID: "dev-1"})

			rec := httptest.NewRecorder()
			handleActivateFromCloud(rec, httptest.NewRequest(http.MethodPost, "/local/v1/setup/activate-from-cloud", nil),
				HandlerDeps{Fiscal: svc, StoreID: storeID, DataDir: dir})

			var body map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if rec.Code != http.StatusForbidden || body["error"] != "cloud_pairing_rejected" {
				t.Fatalf("want 403 cloud_pairing_rejected, got %d %v", rec.Code, body)
			}
		})
	}
}
