package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestClaimErrorCode(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{newCloudHTTPError(404, []byte(`{"error":"invalid_or_expired_code"}`)), wizPairCodeInvalid},
		{newCloudHTTPError(409, []byte(`{"error":"code_already_used"}`)), wizPairCodeUsed},
		{newCloudHTTPError(429, []byte(`{"error":"rate_limited"}`)), wizRateLimited},
		{newCloudHTTPError(500, []byte(`oops`)), wizCloudFailed},
		{errors.New("dial tcp: no such host"), wizCloudUnreachable},
	} {
		if got := claimErrorCode(c.err); got != c.want {
			t.Errorf("%v: got %s, want %s", c.err, got, c.want)
		}
	}
	if got := cloudErrorCode(parseRoutingSyncError(http.StatusUnauthorized, nil)); got != wizAgentRevoked {
		t.Errorf("401 on save: got %s", got)
	}
}

// Every wizard error code has its words in every language, and pages show only those words.
func TestWizardErrorsHaveOneText(t *testing.T) {
	src, err := os.ReadFile("wizard_errors.go")
	if err != nil {
		t.Fatal(err)
	}
	codes := regexp.MustCompile(`(?m)^\twiz\w+\s*= "(\w+)"$`).FindAllStringSubmatch(string(src), -1)
	if len(codes) < 15 {
		t.Fatalf("found only %d codes; the scan is broken", len(codes))
	}
	for _, loc := range []string{"zh", "en", "pt"} {
		b := uiBundleMap(loc)
		known := map[string]bool{"err_unexpected": true}
		for _, m := range codes {
			known["err_"+m[1]] = true
			if strings.TrimSpace(b["err_"+m[1]]) == "" {
				t.Errorf("%s: err_%s has no text", loc, m[1])
			}
		}
		for k := range b {
			if strings.HasPrefix(k, "err_") && !known[k] {
				t.Errorf("%s: %s belongs to no error code", loc, k)
			}
		}
	}
	for _, f := range []string{"configure_ui.html", "setup_ui.html", "pair_ui.html", "wizard_ui_shared.js"} {
		page, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if m := regexp.MustCompile(`\bj\.error\b`).Find(page); m != nil {
			t.Errorf("%s shows the raw server error", f)
		}
	}
	for _, f := range []string{"wizard_routes.go", "wizard_persist.go", "tray_local_http_windows.go"} {
		code, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(code), `"error":`) {
			t.Errorf("%s replies with free text; use writeWizardError", f)
		}
	}
}

// Registering a route twice panics, which used to kill the pairing page when no tray was running.
func TestStandalonePairingPageStarts(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_ = runPairingWizard(ctx, filepath.Join(t.TempDir(), "config.json"), "")
}
