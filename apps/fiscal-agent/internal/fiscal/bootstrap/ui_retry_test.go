package bootstrap

import (
	"os"
	"strings"
	"testing"
)

// A retry after a lost reply must send the same request_id, so the id is made when the form or the
// order is opened, never when it is submitted.
func TestAdminRequestIDsAreMadeOnOpen(t *testing.T) {
	i18nBytes, err := os.ReadFile("ui/admin-i18n.js")
	if err != nil {
		t.Fatal(err)
	}
	i18n := string(i18nBytes)
	body := func(name string) string {
		_, rest, ok := strings.Cut(adminHTML, "function "+name+"(")
		if !ok {
			t.Fatalf("missing %s", name)
		}
		fn, _, _ := strings.Cut(rest, "\n  }\n")
		return fn
	}
	for opener, want := range map[string]string{
		"openReceiptModal": "receiptRequestId = 'rg-' + detail.document_id + '-' + Date.now();",
		"newBlankOrder":    "requestId: 'req-order-' + Date.now() + '-' + rnd",
	} {
		if !strings.Contains(body(opener), want) {
			t.Errorf("%s must make the request id", opener)
		}
	}
	for _, want := range []string{"request_id: receiptRequestId,", "request_id: currentOrder.requestId,"} {
		if strings.Count(adminHTML, want) != 1 {
			t.Errorf("want one %q", want)
		}
	}
	if strings.Contains(body("receiptInvoice"), "Date.now()") {
		t.Error("receiptInvoice must not make its own request id")
	}
	if strings.Count(i18n, "'errors.idempotency_conflict'") != 3 {
		t.Error("idempotency_conflict needs a message in zh, en and pt")
	}
}
