package bootstrap

import (
	"strings"
	"testing"
)

// Every list opens in our own design in every browser, from one component. It comes before every other
// script: an open list must keep its keys (Esc would close the dialog, a digit would reach the scan box).
func TestAdminSelectListIsOurOwn(t *testing.T) {
	const tag = `<script src="/fiscal-ui/select.js"></script>`
	if strings.Count(adminHTML, tag) != 1 || strings.Index(adminHTML, "<script") != strings.Index(adminHTML, tag) {
		t.Error("select.js must be the first script of the page")
	}
	if !strings.Contains(adminHTML, `href="/fiscal-ui/select.css"`) {
		t.Error("the list has no style")
	}
	for name, src := range map[string]string{"index.html": adminHTML, "select.js": string(fiscalUISelectJS), "select.css": string(fiscalUISelectCSS)} {
		if strings.Contains(src, "base-select") || strings.Contains(src, "showPicker") {
			t.Errorf("%s opens the browser's own list", name)
		}
	}
}
