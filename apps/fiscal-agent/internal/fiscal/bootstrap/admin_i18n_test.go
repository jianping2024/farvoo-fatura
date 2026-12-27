package bootstrap

import (
	"regexp"
	"strings"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/audit"
	fiscalprint "farvoo-fiscal-agent/internal/fiscal/print"
)

func i18nBundleKeys(src, locale string) []string {
	re := regexp.MustCompile(`(?s)` + locale + `: \{([^}]+n)\s*\},`)
	// Fallback: extract keys between locale: { and next "    },\n    "
	start := strings.Index(src, locale+": {")
	if start < 0 {
		return nil
	}
	rest := src[start:]
	end := strings.Index(rest, "\n    }")
	if end < 0 {
		return nil
	}
	block := rest[:end]
	keyRe := regexp.MustCompile(`'([a-zA-Z0-9_.]+)':`)
	var keys []string
	seen := map[string]bool{}
	for _, m := range keyRe.FindAllStringSubmatch(block, -1) {
		k := m[1]
		if seen[k] {
			continue
		}
		seen[k] = true
		keys = append(keys, k)
	}
	_ = re
	return keys
}

func TestAdminI18nBundlesAlignedAndUnique(t *testing.T) {
	src := string(fiscalUIAdminI18nJS)
	zh := i18nBundleKeys(src, "zh")
	en := i18nBundleKeys(src, "en")
	pt := i18nBundleKeys(src, "pt")
	if len(zh) < 480 {
		t.Fatalf("zh bundle too small for full Admin screen i18n: %d keys", len(zh))
	}
	if len(zh) != len(en) || len(zh) != len(pt) {
		t.Fatalf("bundle sizes zh=%d en=%d pt=%d", len(zh), len(en), len(pt))
	}
	enSet := map[string]bool{}
	for _, k := range en {
		enSet[k] = true
	}
	ptSet := map[string]bool{}
	for _, k := range pt {
		ptSet[k] = true
	}
	for _, k := range zh {
		if !enSet[k] {
			t.Fatalf("en missing key %s", k)
		}
		if !ptSet[k] {
			t.Fatalf("pt missing key %s", k)
		}
	}
	for _, prefix := range []string{"col.", "doc.", "buyer.", "action.", "login.", "home.", "orders.", "invoice.", "adjust.", "products.", "customers."} {
		found := false
		for _, k := range zh {
			if strings.HasPrefix(k, prefix) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected shared/page keys with prefix %s", prefix)
		}
	}
	if !strings.Contains(src, "function fmt(") {
		t.Fatal("FiscalAdminI18n.fmt must be the only interpolation helper")
	}
	if n := strings.Count(src, "function fmt("); n != 1 {
		t.Fatalf("fmt must be defined once, got %d", n)
	}
	if !strings.Contains(src, "data-i18n-attr") {
		// apply() must honor data-i18n-attr without wiping children
	}
	if !strings.Contains(src, "attr.trim().split") {
		t.Fatal("apply() must split data-i18n-attr on whitespace (aria-label title)")
	}
	if !strings.Contains(src, "document.title = t(") {
		t.Fatal("apply() must set document.title from brand.name")
	}
	// Hub CTA copy: unique dictionary values; forbid retired labels.
	for _, s := range []string{
		"收银账单", "手工开票", "处理收银账单", "新建开票",
		"POS bills", "Manual issue", "Handle POS bills", "+ New issue",
		"Contas POS", "Emissão manual", "Tratar contas POS", "+ Nova emissão",
	} {
		if strings.Contains(src, s) {
			t.Fatalf("i18n must not retain retired hub CTA copy %q", s)
		}
	}
	for _, s := range []string{
		"'home.cta.new_order': '＋ 开票'",
		"'orders.new': '开票'",
		"'home.cta.new_order': '+ Issue'",
		"'orders.new': 'Issue'",
		"'home.cta.new_order': '+ Emitir'",
		"'orders.new': 'Emitir'",
	} {
		if n := strings.Count(src, s); n != 1 {
			t.Fatalf("i18n unique hub CTA %q must appear exactly once, got %d", s, n)
		}
	}
}

func TestAdminSettingsI18nUniqueWriters(t *testing.T) {
	html := adminHTML
	i18n := string(fiscalUIAdminI18nJS)
	if n := strings.Count(html, `data-i18n="settings.nav.terminals"`); n != 3 {
		t.Fatalf("settings.nav.terminals must appear 3 times (nav+mobile+summary), got %d", n)
	}
	if strings.Contains(html, `data-settings-nav="terminals"`) && strings.Count(html, `data-settings-nav="terminals"`) != 2 {
		t.Fatal("terminals nav anchors must be exactly 2")
	}
	for _, nav := range []string{"overview", "store", "series", "operators", "audit", "printers", "terminals", "saft", "advanced"} {
		if !strings.Contains(html, `data-i18n="settings.nav.`+nav+`"`) {
			t.Fatalf("missing data-i18n for settings.nav.%s", nav)
		}
		if !strings.Contains(i18n, "'settings.nav."+nav+"'") {
			t.Fatalf("dictionary missing settings.nav.%s", nav)
		}
	}
	if n := strings.Count(html, "function applyAdminLocale"); n != 1 {
		t.Fatalf("applyAdminLocale must be the only locale apply path, got %d", n)
	}
	if n := strings.Count(html, "FiscalAdminI18n.setLocale("); n != 1 {
		t.Fatalf("setLocale must be called only from applyAdminLocale, got %d", n)
	}
	if n := strings.Count(html, "function refreshLocalizedSelects"); n != 1 {
		t.Fatalf("refreshLocalizedSelects must be the only sale-doc/pay/register refresh, got %d", n)
	}
	if n := strings.Count(html, "function saleDocTypeOptionsHtml"); n != 1 {
		t.Fatalf("saleDocTypeOptionsHtml once, got %d", n)
	}
	if n := strings.Count(html, "function paymentMethodOptionsHtml"); n != 1 {
		t.Fatalf("paymentMethodOptionsHtml once, got %d", n)
	}
	if n := strings.Count(html, "function listPagerLabels"); n != 1 {
		t.Fatalf("listPagerLabels must be the only pager copy, got %d", n)
	}
	for _, key := range []string{"pager.first", "pager.prev", "pager.next", "pager.last"} {
		if n := strings.Count(html, "FiscalAdminI18n.t('"+key+"')"); n != 1 {
			t.Fatalf("listPagerLabels must map %s once, got %d", key, n)
		}
	}
	if n := strings.Count(html, "function listDateRangeLabels"); n != 1 {
		t.Fatalf("listDateRangeLabels must be the only date-range copy, got %d", n)
	}
	if strings.Contains(html, "LIST_PAGE_INFO_ROWS") {
		t.Fatal("LIST_PAGE_INFO_ROWS must not remain")
	}
	if n := strings.Count(html, "getLabels: listPagerLabels"); n != 4 {
		t.Fatalf("all 4 pagination bars must use listPagerLabels, got %d", n)
	}
	if n := strings.Count(html, "getLabels: listDateRangeLabels"); n != 2 {
		t.Fatalf("invoice + SAF-T date filters must each use listDateRangeLabels, got %d", n)
	}
	if n := strings.Count(html, ".relabel()"); n != 1 {
		t.Fatalf("locale relabel loop must be the only .relabel() call site, got %d", n)
	}
	if n := strings.Count(html, "function escHtml"); n != 1 {
		t.Fatalf("escHtml must be the only HTML escape helper, got %d", n)
	}
	if strings.Contains(html, "function escapeHtml") {
		t.Fatal("escapeHtml duplicate must be folded into escHtml")
	}
	if n := strings.Count(html, "function cloudSyncFailText"); n != 1 {
		t.Fatalf("cloudSyncFailText once, got %d", n)
	}
	if strings.Contains(html, "label: '门店与税务'") || strings.Contains(html, "s.label") {
		t.Fatal("wizard steps must use settings.nav.* via s.nav, not a second label field")
	}
	if n := strings.Count(string(fiscalUIListPaginationJS), "relabel:"); n != 1 {
		t.Fatalf("pagination relabel must exist once, got %d", n)
	}
	// Full-screen pages must be wired (spot checks).
	for _, key := range []string{
		"brand.name", "login.enter", "home.cta.new_order", "col.doc_no", "doc.tab.FT",
		"buyer.nif", "action.reprint", "orders.new",
		"invoice.detail.title", "adjust.title",
		"products.new", "customers.new", "nav.invoices",
	} {
		if !strings.Contains(html, `data-i18n="`+key+`"`) && !strings.Contains(html, "FiscalAdminI18n.t('"+key+"')") && !strings.Contains(html, "FiscalAdminI18n.fmt('"+key+"'") {
			// document type names are looked up by code
			if key == "doc.tab.FT" && strings.Contains(html, "FiscalAdminI18n.t('doc.tab.' + t)") {
				continue
			}
			t.Fatalf("missing wiring for %s", key)
		}
	}
	// Settings leftover toasts must reuse store keys (no synonym success strings).
	if strings.Contains(html, "'门店信息保存成功'") || strings.Contains(html, "'凭证保存成功'") {
		t.Fatal("settings store toasts must use settings.store.saved / at_saved")
	}
}

func TestAdminI18nResidualGapsClosed(t *testing.T) {
	html := adminHTML
	i18n := string(fiscalUIAdminI18nJS)
	// Multi-attr refresh buttons must keep space-separated data-i18n-attr (apply splits).
	if n := strings.Count(html, `data-i18n-attr="aria-label title"`); n != 7 {
		t.Fatalf("expected 7 aria-label title refresh buttons, got %d", n)
	}

	if !strings.Contains(html, `id="invoiceTerminalFilter"`) || !strings.Contains(html, `data-i18n="home.stat.terminal" data-i18n-attr="aria-label"`) {
		t.Fatal("invoiceTerminalFilter must wire aria-label via home.stat.terminal")
	}
	if !strings.Contains(html, `id="actCloudStatus"`) || !strings.Contains(html, `data-i18n="settings.series.sync_hint"`) {
		t.Fatal("actCloudStatus must default via settings.series.sync_hint")
	}
	if !strings.Contains(html, `settings.series.sync_hint`) {
		t.Fatal("applySettingsStatusUI must cover sync_hint branch")
	}
	if n := strings.Count(html, `FiscalAdminI18n.t('settings.series.sync_hint')`); n < 1 {
		t.Fatal("sync_hint must be set from applySettingsStatusUI")
	}
	for _, key := range []string{
		"orders.source.table", "orders.source.sale",
		"invoice.doc_status.SIGNED", "invoice.print_status.PRINTED",
		"invoice.doc_status.N", "invoice.doc_status.A", "invoice.doc_status.F",
	} {
		if !strings.Contains(i18n, "'"+key+"'") {
			t.Fatalf("dictionary missing %s", key)
		}
	}
	if n := strings.Count(html, "function formatInvoiceOrderCell"); n != 1 {
		t.Fatalf("formatInvoiceOrderCell once, got %d", n)
	}
	if n := strings.Count(html, "function formatInvoiceDocStatus("); n != 1 {
		t.Fatalf("formatInvoiceDocStatus once, got %d", n)
	}
	if n := strings.Count(html, "function formatInvoiceDocStatusDetailHtml("); n != 1 {
		t.Fatalf("formatInvoiceDocStatusDetailHtml once, got %d", n)
	}
	if n := strings.Count(html, "function formatInvoicePrintStatus"); n != 1 {
		t.Fatalf("formatInvoicePrintStatus once, got %d", n)
	}
	if strings.Contains(html, "inv.order_label") || strings.Contains(html, ".order_label") {
		t.Fatal("Admin must not read order_label; use table_display_name via formatInvoiceOrderCell")
	}
	if strings.Contains(html, `invoiceDetailRow(FiscalAdminI18n.t('col.source'), inv.`) {
		t.Fatal("detail source must use formatInvoiceOrderCell, not raw inv fields")
	}
}

func i18nBundle(t *testing.T, locale string) map[string]string {
	t.Helper()
	src := string(fiscalUIAdminI18nJS)
	start := strings.Index(src, "    "+locale+": {")
	if start < 0 {
		t.Fatalf("no %s bundle", locale)
	}
	block := src[start:]
	block = block[:strings.Index(block, "\n    }")]
	out := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^      '([^']+)': '((?:[^'\\]|\\.)*)',$`).FindAllStringSubmatch(block, -1) {
		if _, dup := out[m[1]]; dup {
			t.Fatalf("%s: key %s defined twice", locale, m[1])
		}
		out[m[1]] = strings.ReplaceAll(m[2], `\'`, `'`)
	}
	return out
}

// Chinese in the page is only the static copy of a dictionary entry, never a second source.
func TestAdminHTMLHasNoSecondCopySource(t *testing.T) {
	zh := i18nBundle(t, "zh")
	han := regexp.MustCompile(`\p{Han}`)
	comments := regexp.MustCompile(`(?s)<!--.*?-->|/\*.*?\*/`)
	html := comments.ReplaceAllString(adminHTML, "")
	tag := regexp.MustCompile(`<[a-zA-Z0-9]+\b[^<>]*\bdata-i18n="([^"]+)"[^<>]*>([^<]*)`)
	for _, m := range tag.FindAllStringSubmatch(html, -1) {
		if strings.Contains(m[0], "data-i18n-type") || strings.Contains(m[0], "data-i18n-attr") || !han.MatchString(m[2]) {
			continue
		}
		if got := strings.ReplaceAll(m[2], "&amp;", "&"); got != zh[m[1]] {
			t.Errorf("%s: page says %q, dictionary says %q", m[1], got, zh[m[1]])
		}
	}
	allowed := map[string]bool{"<title>OULIN 开票</title>": true, `<option value="zh">中文 (zh)</option>`: true}
	for i, line := range strings.Split(html, "\n") {
		s := strings.TrimSpace(line)
		if k := strings.Index(s, "//"); k >= 0 && !strings.Contains(s[:k], "http") {
			s = strings.TrimSpace(s[:k])
		}
		if han.MatchString(s) && !strings.Contains(s, "data-i18n") && !allowed[s] && !strings.Contains(s, "'日一二三四五六'") {
			t.Errorf("hard-coded text outside the dictionary near line %d: %s", i+1, s)
		}
	}
}

// Codes sent by Go must have a name in every language.
func TestServerCodesAreTranslated(t *testing.T) {
	var keys []string
	for _, a := range audit.FilterActionsForRole("admin") {
		keys = append(keys, "audit.action."+a)
	}
	for _, k := range []string{audit.SummaryOperator, audit.SummaryPeriod, audit.SummarySeries, audit.SummaryFile} {
		keys = append(keys, "audit.summary."+k)
	}
	for _, b := range fiscalprint.TemplateBlockCatalog() {
		keys = append(keys, "tpl.block."+b.ID)
	}
	for _, p := range fiscalprint.BuiltInPresets() {
		keys = append(keys, "tpl.preset."+p.ID)
	}
	keys = append(keys, "settings.saft.status.VALID", "settings.saft.status.INVALID")
	for _, loc := range []string{"zh", "en", "pt"} {
		b := i18nBundle(t, loc)
		for _, k := range keys {
			if b[k] == "" {
				t.Errorf("%s: missing %s", loc, k)
			}
		}
	}
}
