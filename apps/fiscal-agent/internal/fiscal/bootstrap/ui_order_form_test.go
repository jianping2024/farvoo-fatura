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
	_, fields, _ := strings.Cut(adminHTML, "const ORDER_TEXT_FIELDS = [")
	fields, _, _ = strings.Cut(fields, "]")
	reset := adminFunc(t, "resetOrderForm") + fields
	kept := adminFunc(t, "captureOrderForm") + fields
	_, view, _ := strings.Cut(adminHTML, `id="view-order"`)
	view, _, _ = strings.Cut(view, "</section>")
	n := 0
	for _, tag := range []string{"<input ", "<select "} {
		for _, part := range strings.Split(view, tag)[1:] {
			_, id, _ := strings.Cut(part, `id="`)
			id, _, _ = strings.Cut(id, `"`)
			if id == "orderScan" { // orderEntry.reset
				continue
			}
			n++
			if !strings.Contains(reset, id) {
				t.Errorf("resetOrderForm must cover #%s", id)
			}
			if !strings.Contains(kept, id) {
				t.Errorf("the kept draft must cover #%s", id)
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
	for _, key := range []string{"'errors.price_changed'", "'errors.bad_quantity'"} {
		if strings.Count(i18n, key) != 3 {
			t.Errorf("%s needs zh, en and pt", key)
		}
	}
}

// One page: scan, pay, issue, next customer. The two old pages must not come back beside it.
func TestOrderIsOnePage(t *testing.T) {
	for _, gone := range []string{"view-order-new", "view-order-invoice", "btnConfirmOrder", "flow-step", "orderRegister", "renderInvoiceSummary"} {
		if strings.Contains(adminHTML, gone) {
			t.Errorf("%s belongs to the old order pages", gone)
		}
	}
	js := string(fiscalUIOrderEntryJS)
	for want, src := range map[string]string{
		"/local/v1/products/lookup?code=": adminHTML,
		"function submit(":                js,
		"function startIssue(":            adminHTML,
		"function newBlankOrder(":         adminHTML,
		"function saveOrderDraft(":        adminHTML,
	} {
		if n := strings.Count(src, want); n != 1 {
			t.Errorf("%s: want one, got %d", want, n)
		}
	}
	if n := strings.Count(adminHTML, "issueCurrentOrder("); n != 2 { // definition + startIssue
		t.Errorf("only startIssue may issue, got %d mentions", n)
	}
	if !strings.Contains(adminHTML, `id="btnIssueInvoice" data-no-enter`) {
		t.Error("Enter must never issue, not even with the button in focus")
	}
}

func TestLoginLandsOnTheTillForShops(t *testing.T) {
	if !strings.Contains(adminFunc(t, "landingView"), "mode === 'retail'") {
		t.Error("retail opens the order page")
	}
	if strings.Contains(adminFunc(t, "showView"), "currentOrder = null") {
		t.Error("leaving the order page must keep the order")
	}
	if !strings.Contains(adminFunc(t, "forceLogout"), "closeOrderSession(") {
		t.Error("logging out must drop the order")
	}
}

// A notice above the order once pushed the issue button under the drawer bar: the page must share out the
// window's height itself, and total, payment and issue button must stay outside the scrolling form.
func TestOrderPageKeepsPaymentAndIssueInSight(t *testing.T) {
	if strings.Contains(adminHTML, "calc(100vh") {
		t.Error("no fixed deduction from the window height: notices change what is left")
	}
	if !strings.Contains(adminFunc(t, "showView"), "toggle('order-page', name === 'order')") {
		t.Error("showView must switch the order page layout")
	}
	_, view, _ := strings.Cut(adminHTML, `id="view-order"`)
	view, _, _ = strings.Cut(view, "</section>")
	goods, sheet, ok := strings.Cut(view, `<div class="panel panel-sheet">`)
	if !ok || !strings.Contains(goods, `id="orderRecent"`) {
		t.Error("the last invoices belong under the goods, or they move the issue button")
	}
	_, foot, _ := strings.Cut(sheet, `<div class="sheet-foot">`)
	for _, id := range []string{"invPay", "invTendered", "invChange", "btnIssueInvoice"} {
		if !strings.Contains(foot, `id="`+id+`"`) {
			t.Errorf("#%s must be in the pinned foot", id)
		}
	}
}
