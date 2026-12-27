package bootstrap_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/bootstrap"
	"farvoo-fiscal-agent/internal/fiscal/worker"
)

func TestMountRoutesHealth(t *testing.T) {
	dir := t.TempDir()
	rt, err := bootstrap.StartCore(bootstrap.Options{
		DBPath:    filepath.Join(dir, "f.db"),
		DataDir:   filepath.Join(dir, "sec"),
		StoreID:   "store-demo-001",
		Version:   "1.2.3",
		PrintSink: &worker.MemorySink{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	req := httptest.NewRequest(http.MethodGet, "/local/v1/health", nil)
	rr := httptest.NewRecorder()
	rt.Mux.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("status %d body %s", rr.Code, rr.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["version"] != "1.2.3" {
		t.Fatalf("health version = %v, want 1.2.3", body["version"])
	}
}

func TestAdminHTMLShowsAppVersion(t *testing.T) {
	dir := t.TempDir()
	rt, err := bootstrap.StartCore(bootstrap.Options{
		DBPath:    filepath.Join(dir, "f.db"),
		DataDir:   filepath.Join(dir, "sec"),
		StoreID:   "store-demo-001",
		PrintSink: &worker.MemorySink{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	rt.Mux.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("status %d body %s", rr.Code, rr.Body.String())
	}
	html := rr.Body.String()
	for _, want := range []string{`id="loginAppVersion"`, `id="sidebarAppVersion"`, `id="settingsAppVersion"`, `loadAppVersion`} {
		if !strings.Contains(html, want) {
			t.Fatalf("admin HTML missing %q", want)
		}
	}
}
