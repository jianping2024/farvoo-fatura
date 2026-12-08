package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func withPrintBuzzerConfig(t *testing.T, mode string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"agentjwt":"x","print_buzzer":"`+mode+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	prev := configPathOverride
	configPathOverride = path
	t.Cleanup(func() { configPathOverride = prev })
}

func TestNormalizePrintBuzzer(t *testing.T) {
	for in, want := range map[string]string{
		"": "off", "nope": "off", "OFF": "off", " ESC_B ": "esc_b", "bel": "bel", "drawer": "drawer",
	} {
		if got := normalizePrintBuzzer(in); got != want {
			t.Errorf("normalizePrintBuzzer(%q)=%q want %q", in, got, want)
		}
	}
}

func TestPrintBuzzerAfterCutOnEveryTicket(t *testing.T) {
	cut := []byte{0x1D, 0x56, 0x42}
	for mode, want := range map[string][]byte{
		"esc_b":  {0x1B, 0x42, 3, 2},
		"bel":    {0x07, 0x07, 0x07},
		"drawer": {0x1B, 0x70, 0x00, 0x32, 0x32},
	} {
		withPrintBuzzerConfig(t, mode)
		out := buildStationTicket(jobPayload{})
		i := bytes.LastIndex(out, cut)
		if i < 0 || !bytes.HasSuffix(out, want) || i+4 != len(out)-len(want) {
			t.Fatalf("%s: buzzer bytes must follow the cut at the very end; tail=% x", mode, out[max(0, len(out)-12):])
		}
	}
	withPrintBuzzerConfig(t, "off")
	out := buildStationTicket(jobPayload{})
	if i := bytes.LastIndex(out, cut); i+4 != len(out) {
		t.Fatalf("off: cut must be last; tail=% x", out[max(0, len(out)-12):])
	}
}

func TestPrintBuzzerConfigRoute(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg := reloadConfig(path, &config{})
	mux := http.NewServeMux()
	registerConfigureWizardRoutes(mux, path, &cfg, nil, nil)
	get := func() string {
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/configure-state", nil))
		var j struct {
			PrintBuzzer string `json:"print_buzzer"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &j); err != nil {
			t.Fatal(err)
		}
		return j.PrintBuzzer
	}
	if got := get(); got != "off" {
		t.Fatalf("default=%q want off", got)
	}
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/api/ui-locale", strings.NewReader(`{"print_buzzer":"esc_b"}`)))
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"print_buzzer":"esc_b"`) {
		t.Fatalf("save: %d %s", rr.Code, rr.Body.String())
	}
	if got := get(); got != "esc_b" {
		t.Fatalf("after save=%q", got)
	}
	disk, err := loadConfig(path)
	if err != nil || disk.PrintBuzzer != "esc_b" {
		t.Fatalf("config.json print_buzzer=%q err=%v", disk.PrintBuzzer, err)
	}
	// Other settings posted alone must not clear it.
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/ui-locale", strings.NewReader(`{"station_note_one_line":true}`)))
	if got := get(); got != "esc_b" {
		t.Fatalf("unrelated save cleared buzzer: %q", got)
	}
}

func TestWizardUIHasPrintBuzzer(t *testing.T) {
	for name, html := range map[string]string{
		"configure_ui.html": string(configureUIHTML),
		"setup_ui.html":     string(setupUIHTML),
	} {
		for _, want := range []string{`id="printBuzzer"`, "MesaWizardUI.bindPrintBuzzerSelect", "MesaWizardUI.fillPrintBuzzerSelect"} {
			if !strings.Contains(html, want) {
				t.Errorf("%s missing %s", name, want)
			}
		}
	}
	js := string(wizardUISharedJS)
	for _, want := range []string{"bindPrintBuzzerSelect:", "fillPrintBuzzerSelect:", "['off', 'esc_b', 'bel', 'drawer']"} {
		if !strings.Contains(js, want) {
			t.Errorf("wizard_ui_shared.js missing %s", want)
		}
	}
	for _, loc := range []string{"zh", "en", "pt"} {
		b := uiBundleMap(loc)
		for _, k := range []string{"print_buzzer_label", "print_buzzer_hint", "print_buzzer_saved",
			"print_buzzer_off", "print_buzzer_esc_b", "print_buzzer_bel", "print_buzzer_drawer"} {
			if strings.TrimSpace(b[k]) == "" || b[k] == k {
				t.Errorf("locale %s missing %s", loc, k)
			}
		}
	}
}
