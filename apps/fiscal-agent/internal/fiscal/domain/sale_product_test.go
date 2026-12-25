package domain

import "testing"

func TestParseSaleDocumentType_AllowsFR(t *testing.T) {
	dt, err := ParseSaleDocumentType("FR")
	if err != nil || dt != DocumentFR {
		t.Fatalf("got %q %v", dt, err)
	}
	dt, err = ParseSaleDocumentType("")
	if err != nil || dt != DocumentFS {
		t.Fatalf("default %q %v", dt, err)
	}
	if _, err := ParseSaleDocumentType("NC"); err == nil {
		t.Fatal("expected NC reject")
	}
}

func TestParseBillSyncDocumentType_OnlyExplicitFTorFS(t *testing.T) {
	for _, bad := range []string{"FR", "", "NC", "ft"} {
		if _, err := ParseBillSyncDocumentType(bad); err == nil {
			t.Fatalf("%q must be rejected on a restaurant ticket", bad)
		}
	}
	dt, err := ParseBillSyncDocumentType("FT")
	if err != nil || dt != DocumentFT {
		t.Fatalf("got %q %v", dt, err)
	}
}

func TestIsAdjustableOriginal_IncludesFR(t *testing.T) {
	if !IsAdjustableOriginalDocumentType(DocumentFR) {
		t.Fatal("FR must be adjustable")
	}
}

func TestParseInvoiceListDocumentType_AllowsFR(t *testing.T) {
	dt, err := ParseInvoiceListDocumentType("FR")
	if err != nil || dt != DocumentFR {
		t.Fatalf("got %q %v", dt, err)
	}
}
