package bootstrap

import (
	"strings"
	"testing"
)

// The annul / correct buttons follow the document and the operator's permission only: an old mistake
// must stay correctable when the setup is no longer ready to issue.
func TestAdminHTMLAnnulAndCorrectGate(t *testing.T) {
	i := strings.Index(adminHTML, "function invoiceCanAnnulIssued(inv) {")
	if i < 0 {
		t.Fatal("missing invoiceCanAnnulIssued")
	}
	body := adminHTML[i : i+strings.Index(adminHTML[i:], "\n  }")]
	if !strings.Contains(body, "inv.can_annul") || !strings.Contains(body, "operator_can_issue_nc") || strings.Contains(body, "ready_to") {
		t.Fatalf("gate: %s", body)
	}
	for part, n := range map[string]int{
		"/correct', {":                        1,
		"function openCorrectModal":           1,
		"function isAnnulledForGood":          1,
		"/local/v1/products/tax-exemption'":   1,
		"async function syncProductExemption": 1,
		"function cancelChangePin":            1,
	} {
		if got := strings.Count(adminHTML, part); got != n {
			t.Errorf("%q: %d times, want %d", part, got, n)
		}
	}
}
