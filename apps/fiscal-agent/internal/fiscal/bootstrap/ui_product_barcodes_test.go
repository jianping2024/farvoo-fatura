package bootstrap

import (
	"strings"
	"testing"
)

func TestProductFormBarcodes(t *testing.T) {
	save := adminFunc(t, "saveProductFromFields")
	if !strings.Contains(save, "addTypedBarcode();") {
		t.Error("a barcode still in the input must be saved with the product")
	}
	if !strings.Contains(adminFunc(t, "readProductFields"), "create: productWorkbenchMode !== 'edit'") {
		t.Error("a new product must not overwrite an existing one")
	}
	if !strings.Contains(adminFunc(t, "clearProductFields"), "setProductBarcodeRows([])") {
		t.Error("a new product must not start with the previous product's barcodes")
	}
	i18n := string(fiscalUIAdminI18nJS)
	for _, key := range []string{"errors.barcode_invalid", "errors.barcode_check_digit", "errors.barcode_in_use", "errors.product_exists",
		"product.field.barcodes", "product.barcode_ph", "product.barcode_add", "product.barcode_hint", "product.barcode_primary",
		"product.barcode_internal", "product.barcode_top", "product.barcode_remove"} {
		if strings.Count(i18n, "'"+key+"'") != 3 {
			t.Errorf("%s needs zh, en and pt", key)
		}
	}
}
