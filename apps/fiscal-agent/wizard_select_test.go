package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The printer pages use the same <select> list as the Admin page.
func TestPrinterPagesUseTheSharedSelectList(t *testing.T) {
	mux := http.NewServeMux()
	registerWizardUISharedRoute(mux)
	for _, path := range []string{"/fiscal-ui/select.js", "/fiscal-ui/select.css"} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK || !isWizardStaticPath(path) {
			t.Errorf("%s: %d, static %v", path, w.Code, isWizardStaticPath(path))
		}
		for name, page := range map[string]string{"configure": string(configureUIHTML), "setup": string(setupUIHTML)} {
			if !strings.Contains(page, `"`+path+`"`) {
				t.Errorf("%s page does not load %s", name, path)
			}
		}
	}
}
