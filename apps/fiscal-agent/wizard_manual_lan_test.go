package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestNormalizeManualLanPrinterAddrJS(t *testing.T) {
	if runtime.GOOS == "windows" {
		// CI/agent Windows may lack node; mac/linux dev runners have it.
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not available")
	}
	jsPath := filepath.Join(".", "wizard_ui_shared.js")
	body, err := os.ReadFile(jsPath)
	if err != nil {
		t.Fatal(err)
	}
	script := string(body) + `
const cases = [
  { in: '192.168.1.248', want: 'tcp:192.168.1.248:9100' },
  { in: 'tcp:10.0.0.5:9100', want: 'tcp:10.0.0.5:9100' },
  { in: ' 192.168.1.248:9100 ', want: 'tcp:192.168.1.248:9100' },
  { in: '', err: 'manual_lan_empty' },
  { in: 'winspool:POS', err: 'manual_lan_invalid' },
  { in: 'http://1.2.3.4', err: 'manual_lan_invalid' },
];
let failed = 0;
for (const c of cases) {
  const got = MesaWizardUI.normalizeManualLanPrinterAddr(c.in);
  if (c.err) {
    if (got.errorKey !== c.err) { console.error('FAIL', c, got); failed++; }
  } else if (got.addr !== c.want) {
    console.error('FAIL', c, got); failed++;
  }
}
const list = MesaWizardUI.rememberManualLanAddr([], 'tcp:192.168.1.248:9100');
const list2 = MesaWizardUI.rememberManualLanAddr(list, 'tcp:192.168.1.248:9100');
if (list2.length !== 1) { console.error('dedupe fail', list2); failed++; }
const merged = MesaWizardUI.mergeLanPrinterList(
  [{ addr: 'tcp:192.168.0.10:9100' }],
  ['tcp:192.168.1.248:9100'],
  { st1: 'tcp:192.168.1.248:9100', st2: 'winspool:X' }
);
const addrs = merged.list.map(p => p.addr).sort();
if (addrs.join(',') !== 'tcp:192.168.0.10:9100,tcp:192.168.1.248:9100') {
  console.error('merge fail', addrs); failed++;
}
process.exit(failed ? 1 : 0);
`
	cmd := exec.Command(node, "-e", script)
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node normalize tests failed: %v\n%s", err, out)
	}
}

func TestManualLanI18nKeys(t *testing.T) {
	keys := []string{
		"manual_lan_label", "manual_lan_hint", "manual_lan_placeholder",
		"manual_lan_add", "manual_lan_empty", "manual_lan_invalid",
	}
	for _, loc := range []string{"zh", "en", "pt"} {
		bundle := uiBundleMap(loc)
		for _, key := range keys {
			if strings.TrimSpace(bundle[key]) == "" || bundle[key] == key {
				t.Fatalf("locale %s missing %s", loc, key)
			}
		}
	}
}

func TestConfigureSetupHaveManualLanUI(t *testing.T) {
	for _, name := range []string{"configure", "setup"} {
		var html string
		if name == "configure" {
			html = string(configureUIHTML)
		} else {
			html = string(setupUIHTML)
		}
		for _, needle := range []string{
			`id="manualLanInput"`,
			`id="manualLanAddBtn"`,
			`MesaWizardUI.normalizeManualLanPrinterAddr`,
			`MesaWizardUI.mergeLanPrinterList`,
			`MesaWizardUI.rememberManualLanAddr`,
		} {
			if !strings.Contains(html, needle) {
				t.Fatalf("%s missing %s", name, needle)
			}
		}
	}
	body := string(wizardUISharedJS)
	for _, name := range []string{
		"normalizeManualLanPrinterAddr",
		"rememberManualLanAddr",
		"mergeLanPrinterList",
	} {
		if n := strings.Count(body, "function "+name); n != 1 {
			t.Fatalf("%s must be defined once, got %d", name, n)
		}
	}
}
