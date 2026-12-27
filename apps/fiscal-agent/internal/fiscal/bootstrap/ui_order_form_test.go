package bootstrap

import (
	"strings"
	"testing"
)

func adminFunc(t *testing.T, name string) string {
	t.Helper()
	_, rest, ok := strings.Cut(adminHTML, "function "+name+"(")
	if !ok {
		t.Fatalf("missing %s", name)
	}
	fn, _, _ := strings.Cut(rest, "\n  }\n")
	return fn
}

// Buyer, payment and transport fields live in the page, not on the order: a new order must clear
// every one of them or the next customer is invoiced to the previous buyer.
func TestNewOrderClearsTheWholeInvoiceForm(t *testing.T) {
	if !strings.Contains(adminFunc(t, "newBlankOrder"), "resetOrderForm();") {
		t.Error("newBlankOrder must reset the form")
	}
	reset := adminFunc(t, "resetOrderForm")
	_, view, _ := strings.Cut(adminHTML, `id="view-order-invoice"`)
	view, _, _ = strings.Cut(view, "</section>")
	n := 0
	for _, tag := range []string{"<input ", "<select "} {
		for _, part := range strings.Split(view, tag)[1:] {
			_, id, _ := strings.Cut(part, `id="`)
			id, _, _ = strings.Cut(id, `"`)
			n++
			if !strings.Contains(reset, id) {
				t.Errorf("resetOrderForm must cover #%s", id)
			}
		}
	}
	if n < 15 {
		t.Fatalf("found only %d fields", n)
	}
}

// Redrawing the table on each keystroke drops the caret after the first digit.
func TestQuantityInputKeepsTheCaret(t *testing.T) {
	_, h, ok := strings.Cut(adminHTML, "$('#orderLines').addEventListener('input'")
	if !ok {
		t.Fatal("missing quantity handler")
	}
	h, _, _ = strings.Cut(h, "\n  });")
	if strings.Contains(h, "renderOrderLines(") || !strings.Contains(h, "syncOrderLineRow(") {
		t.Error("typing a quantity must update its row, not redraw the table")
	}
}

func TestIssueSendsTheShownTotal(t *testing.T) {
	if strings.Count(adminHTML, "expected_total: ") != 1 {
		t.Error("issueCurrentOrder must send expected_total")
	}
	i18n := string(fiscalUIAdminI18nJS)
	for _, key := range []string{"'errors.price_changed'", "'order.toast.bad_qty'"} {
		if strings.Count(i18n, key) != 3 {
			t.Errorf("%s needs zh, en and pt", key)
		}
	}
}
