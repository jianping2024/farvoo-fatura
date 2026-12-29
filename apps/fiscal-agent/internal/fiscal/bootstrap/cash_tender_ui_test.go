package bootstrap

import (
	"strings"
	"testing"
)

func TestCashTenderUniqueWriters(t *testing.T) {
	html := string(adminHTML)
	checks := []struct {
		name string
		n    int
		sub  string
	}{
		{"bindCashTenderUI def", 1, "function bindCashTenderUI("},
		{"syncCashTenderWrap def", 1, "function syncCashTenderWrap("},
		{"readCashTenderedOrToast def", 1, "function readCashTenderedOrToast("},
		{"inv wrap", 1, `id="invCashTenderWrap"`},
		{"inv tendered", 1, `id="invTendered"`},
		{"orderCashTenderDue uses currentOrder", 1, "orderMoneyBreakdown(currentOrder)"},
		{"default tendered tracks due", 1, "delete tenderInput.dataset.tenderDue"},
		{"default fill when empty or prior due", 1, "raw === '' || (prevDue != null && raw === prevDue)"},
	}
	for _, c := range checks {
		got := strings.Count(html, c.sub)
		if got != c.n {
			t.Fatalf("%s: count=%d want %d", c.name, got, c.n)
		}
	}
	i18n := string(fiscalUIAdminI18nJS)
	for _, key := range []string{
		"'pay.tendered'", "'pay.change'",
		"'pay.toast.need_tendered'", "'errors.cash_tendered_invalid'",
	} {
		if strings.Count(i18n, key) != 3 { // zh + en + pt
			t.Fatalf("%s must appear once per locale (3), got %d", key, strings.Count(i18n, key))
		}
	}
}

// Both forms must send the cash part of a mixed payment; it is typed once and read once.
func TestCashPartReachesBothRequests(t *testing.T) {
	page := string(adminHTML)
	for part, n := range map[string]int{
		"cash_part: split.cashPart,":   2, // order body, receipt form
		"cash_part: opts.cash_part,":   1, // receipt body
		"function readCashPartOrToast": 1, "function syncCashPartWrap": 1,
	} {
		if got := strings.Count(page, part); got != n {
			t.Errorf("%s: %d times, want %d", part, got, n)
		}
	}
}
