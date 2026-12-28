package main

import (
	"net"
	"net/http"
	"path/filepath"
	"testing"
)

// Restoring a backup restarts the fiscal part inside the tray program: same address, new database handle.
func TestRestartEmbeddedFiscal(t *testing.T) {
	dir := t.TempDir()
	prev := configPathOverride
	configPathOverride = filepath.Join(dir, "config.json")
	defer func() { configPathOverride = prev }()
	l, err := net.Listen("tcp", "127.0.0.1:17880") // the embedded part has no other address
	if err != nil {
		t.Skip("another agent is running: ", err)
	}
	_ = l.Close()
	t.Setenv("FISCAL_DB", filepath.Join(dir, "fiscal.db"))
	t.Setenv("FISCAL_DATA_DIR", filepath.Join(dir, "secure"))
	t.Setenv("FISCAL_AT_ENV", "mock")
	t.Setenv("FISCAL_ALLOW_LOCAL_PROVISION", "0")
	if err := startEmbeddedFiscal(&config{RestaurantID: "store-1"}); err != nil {
		t.Fatal(err)
	}
	defer stopEmbeddedFiscal()
	first, url := embeddedFiscal, embeddedFiscalURL
	if err := startEmbeddedFiscal(&config{RestaurantID: "store-1", DeviceID: "later"}); err != nil {
		t.Fatal(err)
	}
	restartEmbeddedFiscal()
	if embeddedFiscal == nil || embeddedFiscal == first || embeddedFiscalURL != url || embeddedFiscalCfg.DeviceID != "later" {
		t.Fatalf("not restarted: %p %q", embeddedFiscal, embeddedFiscalURL)
	}
	resp, err := http.Get(loopbackAdminURL(url) + "/local/v1/health")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatal(resp.Status)
	}
}
