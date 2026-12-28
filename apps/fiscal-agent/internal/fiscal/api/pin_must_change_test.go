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

// A PIN chosen by the manager opens only the change-PIN form; the operator's own PIN opens the rest.
func TestPINChosenBySomebodyElseMustBeChanged(t *testing.T) {
	t.Setenv("FISCAL_ALLOW_DEV_KEY", "1")
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "fiscal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const storeID = "store-pin"
	admin, err := db.BootstrapOwner(storeID, "Admin", "123456")
	if err != nil {
		t.Fatal(err)
	}
	sm, err := NewSessionManager(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	if err := Mount(mux, HandlerDeps{Fiscal: service.New(db, nil, nil, dir, storeID), StoreID: storeID, DataDir: dir, Sessions: sm}); err != nil {
		t.Fatal(err)
	}
	send := func(c *http.Cookie, method, path, body string, want int, wantCode string) (*http.Cookie, map[string]any) {
		t.Helper()
		req := httptest.NewRequest(method, "/local/v1/"+path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:9"
		if c != nil {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if code, _ := out["error"].(string); rec.Code != want || code != wantCode {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		for _, rc := range rec.Result().Cookies() {
			if rc.Name == sessionCookieName {
				c = rc
			}
		}
		return c, out
	}
	login := func(id, pin string, mustChange bool) *http.Cookie {
		t.Helper()
		c, out := send(nil, "POST", "setup/login", `{"operator_id":"`+id+`","pin":"`+pin+`"}`, 200, "")
		if out["pin_must_change"] != mustChange {
			t.Fatalf("login %s: %v", id, out)
		}
		return c
	}
	const page, change = "fiscal-documents", "setup/change-pin"

	boss := login(admin, "123456", false) // chose the PIN personally
	send(boss, "GET", page, "", 200, "")
	send(boss, "PUT", "setup/operator", `{"id":"ana","display_name":"Ana","role":"cashier","pin":"111111"}`, 200, "")

	ana := login("ana", "111111", true)
	for _, path := range []string{page, "products", "setup/lan-access"} {
		send(ana, "GET", path, "", 403, "pin_change_required")
	}
	send(ana, "POST", change, `{"old_pin":"111111","new_pin":"111111"}`, 400, "pin_unchanged")
	send(ana, "POST", change, `{"old_pin":"999999","new_pin":"222222"}`, 401, "pin_mismatch")
	send(ana, "GET", page, "", 403, "pin_change_required")
	ana, _ = send(ana, "POST", change, `{"old_pin":"111111","new_pin":"222222"}`, 200, "")
	send(ana, "GET", page, "", 200, "")
	login("ana", "222222", false)

	// Reset by the manager: the open session ends and the next sign-in asks again.
	boss, _ = send(boss, "PUT", "setup/operator", `{"id":"ana","pin":"333333"}`, 200, "")
	send(ana, "GET", page, "", 401, "session_revoked")
	send(login("ana", "333333", true), "GET", page, "", 403, "pin_change_required")

	// Setting one's own PIN on the operators page is a choice of one's own.
	send(boss, "PUT", "setup/operator", `{"id":"`+admin+`","pin":"444444"}`, 200, "")
	login(admin, "444444", false)
}
