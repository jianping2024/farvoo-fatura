package audit

import "testing"

func TestOwnerMayView(t *testing.T) {
	if !OwnerMayView("LOGIN") || OwnerMayView("fiscal_db_backup") {
		t.Fatal("owner whitelist")
	}
	// The owner is who asks which documents were annulled.
	for _, a := range []string{"SALE_ANNUL", "SALE_CORRECT", "DOCUMENT_ANNUL"} {
		if !OwnerMayView(a) {
			t.Fatalf("owner cannot see %s", a)
		}
	}
}

func TestSummarize(t *testing.T) {
	for _, c := range []struct{ entity, detail, operator, kind, value string }{
		{"operator", "{}", "张三", SummaryOperator, "张三"},
		{"operator", "{}", "", SummaryOperator, ""},
		{"saft_exports", `{"year":2026,"month":3}`, "", SummaryPeriod, "2026-03"},
		{"series", `{"series_code":"FT2026"}`, "", SummarySeries, "FT2026"},
		{"sqlite", `{"path":"/tmp/fiscal-backup.db"}`, "", SummaryFile, "fiscal-backup.db"},
		{"installation", "{}", "", "", ""},
		{"", `{"pin":"secret"}`, "", SummaryDetail, ""},
	} {
		kind, value := Summarize(c.entity, c.detail, c.operator)
		if kind != c.kind || value != c.value {
			t.Fatalf("%s %s: got (%q, %q), want (%q, %q)", c.entity, c.detail, kind, value, c.kind, c.value)
		}
	}
}

func TestFilterActionsForRole(t *testing.T) {
	owner := FilterActionsForRole("owner")
	if len(owner) != len(OwnerVisibleActions) {
		t.Fatalf("owner filters: got %d want %d", len(owner), len(OwnerVisibleActions))
	}
	if admin := FilterActionsForRole("admin"); len(admin) <= len(owner) {
		t.Fatal("admin should have more filters than owner")
	}
	if got := FilterActionsForRole("cashier"); got != nil {
		t.Fatalf("cashier filters: %v", got)
	}
}
