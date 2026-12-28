package bootstrap

import (
	"strings"
	"testing"
)

// Every list on the page opens in the page's own design, from one rule.
func TestAdminSelectListHasOneLook(t *testing.T) {
	if n := strings.Count(adminHTML, "::picker(select) {\n"); n != 1 {
		t.Fatalf("the open list must be styled once, got %d", n)
	}
	guard := strings.Index(adminHTML, "e.target.tagName === 'OPTION') e.stopImmediatePropagation()")
	if guard < 0 || guard > strings.Index(adminHTML, "/fiscal-ui/order-entry.js") {
		t.Fatal("an open list must keep its keys before any page shortcut sees them")
	}
}
