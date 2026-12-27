package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// 30 minutes is an idle limit, not a login length: work renews it, silence and timers do not, and
// neither gets past 8 hours or brings a logged-out session back.
func TestSessionRenewal(t *testing.T) {
	t.Setenv("FISCAL_ALLOW_DEV_KEY", "1")
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "fiscal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	storeID := "store-renew"
	opID, err := db.BootstrapOwner(storeID, "Admin", "123456")
	if err != nil {
		t.Fatal(err)
	}
	sm, err := NewSessionManager(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	if err := Mount(mux, HandlerDeps{
		Fiscal: service.New(db, nil, nil, dir, storeID), StoreID: storeID, DataDir: dir, Sessions: sm,
	}); err != nil {
		t.Fatal(err)
	}

	cookie := func(id string, loginAgo, seenAgo time.Duration) *http.Cookie {
		raw, _ := json.Marshal(sessionPayload{
			ID: id, OperatorID: opID, Role: "admin", DisplayName: "Admin", Epoch: 0,
			IssuedAt: time.Now().Add(-loginAgo).Unix(), LastSeen: time.Now().Add(-seenAgo).Unix(),
		})
		return &http.Cookie{Name: sessionCookieName, Value: base64.RawURLEncoding.EncodeToString(raw) + "." + sm.sign(raw)}
	}
	send := func(method, path string, c *http.Cookie, background bool) (int, *http.Cookie) {
		req := httptest.NewRequest(method, path, nil)
		req.RemoteAddr = "127.0.0.1:9"
		req.AddCookie(c)
		if background {
			req.Header.Set(backgroundHeader, "1")
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var got *http.Cookie
		for _, rc := range rec.Result().Cookies() {
			if rc.Name == sessionCookieName {
				got = rc
			}
		}
		return rec.Code, got
	}
	const path = "/local/v1/setup/lan-access"

	for _, tc := range []struct {
		name              string
		id                string
		loginAgo, seenAgo time.Duration
		background        bool
		status            int
		renewed           bool
	}{
		{"active long after login", "a", 2 * time.Hour, 20 * time.Minute, false, 200, true},
		{"cookie from before renewal existed", "", 20 * time.Minute, 20 * time.Minute, false, 200, true},
		{"seen seconds ago", "b", time.Hour, 5 * time.Second, false, 200, false},
		{"timer only", "c", time.Hour, 20 * time.Minute, true, 200, false},
		{"idle", "d", time.Hour, 31 * time.Minute, false, 401, false},
		{"past 8 hours", "e", 8*time.Hour + time.Minute, 5 * time.Minute, false, 401, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sent := cookie(tc.id, tc.loginAgo, tc.seenAgo)
			status, got := send(http.MethodGet, path, sent, tc.background)
			// lan-access may be unavailable in this bare setup; only the session gate matters here.
			if (status == 401) != (tc.status == 401) || (got != nil) != tc.renewed {
				t.Fatalf("status=%d renewed=%v, want %d %v", status, got != nil, tc.status, tc.renewed)
			}
			if got == nil {
				return
			}
			parse := func(c *http.Cookie) *Session {
				r := httptest.NewRequest(http.MethodGet, path, nil)
				r.AddCookie(c)
				s, err := sm.ParseRequest(r)
				if err != nil {
					t.Fatal(err)
				}
				return s
			}
			before, after := parse(sent), parse(got)
			if !after.IssuedAt.Equal(before.IssuedAt) {
				t.Fatal("renewal must not move the login time")
			}
			if time.Since(after.LastSeen) > 5*time.Second || after.ID == "" {
				t.Fatalf("bad renewed session %+v", after)
			}
		})
	}

	t.Run("logout wins over a request still running", func(t *testing.T) {
		_, late := send(http.MethodGet, path, cookie("z", time.Hour, 20*time.Minute), false)
		if late == nil {
			t.Fatal("want a renewed cookie")
		}
		if status, got := send(http.MethodPost, "/local/v1/setup/logout", cookie("z", time.Hour, 20*time.Minute), false); status != 200 || got == nil || got.MaxAge >= 0 {
			t.Fatalf("logout status=%d cookie=%v", status, got)
		}
		if status, _ := send(http.MethodGet, path, late, false); status != 401 {
			t.Fatalf("renewed cookie of a logged-out session: got %d, want 401", status)
		}
		if status, _ := send(http.MethodGet, path, cookie("other", time.Hour, time.Minute), false); status == 401 {
			t.Fatal("logout must not end the operator's other sessions")
		}
	})
}
