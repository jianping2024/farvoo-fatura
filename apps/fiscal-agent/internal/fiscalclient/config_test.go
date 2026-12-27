package fiscalclient

import (
	"os"
	"strings"
	"testing"
)

func TestNormalizeAgentBase(t *testing.T) {
	got, err := NormalizeAgentBase("192.168.1.10", "17880")
	if err != nil || got != "http://192.168.1.10:17880" {
		t.Fatalf("got %q err=%v", got, err)
	}
	got, err = NormalizeAgentBase("pos-agent", "")
	if err != nil || got != "http://pos-agent:17880" {
		t.Fatalf("default port: got %q err=%v", got, err)
	}
	if _, err := NormalizeAgentBase("", "17880"); err == nil {
		t.Fatal("expected error for empty host")
	}
	if _, err := NormalizeAgentBase("http://bad", "17880"); err == nil {
		t.Fatal("expected error for scheme in host")
	}
}

func TestNormalizeAgentBaseURL(t *testing.T) {
	got, err := NormalizeAgentBaseURL("http://192.168.1.10:17880/")
	if err != nil || got != "http://192.168.1.10:17880" {
		t.Fatalf("got %q err=%v", got, err)
	}
	if _, err := NormalizeAgentBaseURL("https://192.168.1.10:17880"); err == nil {
		t.Fatal("expected https rejected")
	}
	if _, err := NormalizeAgentBaseURL("http://192.168.1.10:17880/extra"); err == nil {
		t.Fatal("expected path rejected")
	}
}

func TestSplitAgentBase(t *testing.T) {
	host, port, err := SplitAgentBase("http://10.0.0.5:17880")
	if err != nil || host != "10.0.0.5" || port != "17880" {
		t.Fatalf("host=%q port=%q err=%v", host, port, err)
	}
}

func TestSettingsErrorCodesHaveWording(t *testing.T) {
	page, err := os.ReadFile("settings.html")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NormalizeAgentBase("", ""); SettingsErrorCode(err) != "host_required" {
		t.Fatalf("empty host: %v", err)
	}
	if err := ProbeHealth("http://127.0.0.1:1"); SettingsErrorCode(err) != "unreachable" {
		t.Fatalf("closed port: %v", err)
	}
	for _, code := range []string{"host_required", "host_invalid", "port_invalid", "unreachable", "unhealthy", "unknown"} {
		if n := strings.Count(string(page), code+": '"); n != 3 {
			t.Errorf("%s: want wording in 3 languages, got %d", code, n)
		}
	}
}
