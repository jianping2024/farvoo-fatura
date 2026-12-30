package bootstrap

import (
	"strings"
	"testing"
)

func TestAdminCashDrawerUniqueWriters(t *testing.T) {
	html := adminHTML
	if strings.Count(html, `id="btnOpenCashDrawer"`) != 1 {
		t.Fatal("ONLY one #btnOpenCashDrawer")
	}
	if strings.Count(html, `function openCashDrawer`) != 1 {
		t.Fatal("ONLY openCashDrawer")
	}
	if strings.Count(html, `function saveCashDrawerPin`) != 1 {
		t.Fatal("ONLY saveCashDrawerPin")
	}
	if strings.Count(html, `function refreshCashDrawerPanel`) != 1 {
		t.Fatal("ONLY refreshCashDrawerPanel")
	}
	if strings.Count(html, `function syncMainChrome`) != 1 {
		t.Fatal("ONLY syncMainChrome for open-drawer dock visibility")
	}
	if strings.Count(html, `syncMainChrome(name);`) != 1 {
		t.Fatal("syncMainChrome must be called only from showView")
	}
	if !strings.Contains(html, `chrome.hidden = name !== 'invoices';`) {
		t.Fatal("open-drawer dock must show ONLY on invoices hub")
	}
	if strings.Count(html, `POST', '/local/v1/cash-drawer/open'`) != 1 {
		t.Fatalf("ONLY one POST cash-drawer/open got %d", strings.Count(html, `POST', '/local/v1/cash-drawer/open'`))
	}
	if strings.Count(html, `PUT', '/local/v1/setup/cash-drawer'`) != 1 {
		t.Fatal("ONLY one PUT setup/cash-drawer")
	}
	if strings.Count(html, `GET', '/local/v1/setup/cash-drawer'`) != 1 {
		t.Fatal("ONLY one GET setup/cash-drawer")
	}
	if !strings.Contains(html, `id="mainChrome"`) {
		t.Fatal("main-chrome host for drawer button required")
	}
	if !strings.Contains(html, `id="mainChrome" hidden`) {
		t.Fatal("mainChrome must start hidden until showView(invoices)")
	}
	if !strings.Contains(html, `id="cashDrawerPin"`) {
		t.Fatal("settings pin select required")
	}
}

func TestAdminCashDrawerDockBottomLeftPrimary(t *testing.T) {
	html := adminHTML
	// Its own row after the scrolling content: a floating dock covered the invoice list.
	scroll, end, dock := strings.Index(html, `id="mainScroll"`), strings.Index(html, `</main>`), strings.Index(html, `id="mainChrome"`)
	if scroll < 0 || !(scroll < end && end < dock) {
		t.Fatal("drawer dock must come after #mainScroll content, not inside it")
	}
	if !strings.Contains(html, `flex: 0 0 3.5rem;`) {
		t.Fatal("drawer dock must take its own row")
	}
	// Must be primary button level — not secondary ghost.
	if strings.Contains(html, `class="secondary btn-drawer"`) || strings.Contains(html, `class="btn-drawer secondary"`) {
		t.Fatal("btnOpenCashDrawer must not use secondary (ghost) level")
	}
	if !strings.Contains(html, `class="btn-drawer" id="btnOpenCashDrawer"`) {
		t.Fatal("btnOpenCashDrawer must use primary button + btn-drawer size only")
	}
	// The order page has its own button beside "issue": smaller in rank, same action.
	_, foot, _ := strings.Cut(html, `<div class="order-actions">`)
	foot, _, _ = strings.Cut(foot, "</div>")
	if !strings.Contains(foot, `class="secondary" id="btnOrderCashDrawer"`) || !strings.Contains(foot, `id="btnIssueInvoice"`) {
		t.Fatal("the order page needs a secondary drawer button beside the issue button")
	}
	if !strings.Contains(html, `['#btnOpenCashDrawer', '#btnOrderCashDrawer', '#btnCashDrawerTest'].forEach(`) {
		t.Fatal("every drawer button must be bound in one place")
	}
}
