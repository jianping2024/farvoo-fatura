package bootstrap

import (
	"regexp"
	"strings"
	"testing"
)

// Restaurants do not scan: every text that names scanning or barcodes needs a typed version or sits in
// a part that only shops see, and nothing typed there may be taken for a scan.
func TestScannerIsForShopsOnly(t *testing.T) {
	if !strings.Contains(adminFunc(t, "scannerEnabled"), "return mode === 'retail';") {
		t.Error("scannerEnabled must follow the store type")
	}
	if !strings.Contains(adminFunc(t, "applyMode"), "FiscalAdminI18n.setScanner(scannerEnabled());") {
		t.Error("the texts must follow the store type")
	}
	if strings.Count(adminHTML, `class="scanner-only"`) != 2 || strings.Count(adminHTML, `class="field scanner-only"`) != 1 {
		t.Error("the barcode column (head and cells) and the barcode field are for shops only")
	}

	shopOnly := regexp.MustCompile(`^(errors\.barcode_|errors\.order_dialog_open$|product\.barcode_|product\.field\.barcodes$)`)
	// Keys are the same in all three bundles, so zh and en find the texts; pt only has to stay clean.
	scanning := map[string]*regexp.Regexp{
		"zh": regexp.MustCompile(`扫|条码|店内码`),
		"en": regexp.MustCompile(`(?i)\bscan|barcode`),
		"pt": regexp.MustCompile(`(?i)leia|leitura|\blid[ao]s|barras`),
	}
	for locale, re := range scanning {
		bundle := i18nBundle(t, locale)
		for key, text := range bundle {
			if !re.MatchString(text) || shopOnly.MatchString(key) {
				continue
			}
			if strings.HasSuffix(key, ".typed") {
				t.Errorf("%s %s still names scanning: %s", locale, key, text)
			} else if locale != "pt" && bundle[key+".typed"] == "" {
				t.Errorf("%s %s needs a .typed version: %s", locale, key, text)
			}
		}
	}

	entry := string(fiscalUIOrderEntryJS)
	if strings.Count(entry, "BARCODE.test(") != 3 || strings.Count(entry, "return o.scannerEnabled() && BARCODE.test(text);") != 1 {
		t.Error("the order entry must ask isBarcode, not the pattern itself")
	}
	if !strings.Contains(entry, "o.scannerEnabled() && fieldBefore.el === el ? misplacedScan(") {
		t.Error("without a scanner a number in a field stays in the field")
	}
}
