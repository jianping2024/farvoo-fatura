package compliance_test

import (
	"strings"
	"testing"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/compliance"
)

func qrOf(t *testing.T, docType, tax, gross string, buckets ...compliance.TaxBucket) string {
	t.Helper()
	got, err := compliance.BuildQR(compliance.QRInput{
		IssuerNIF: "517535009", CustomerTaxID: "999999990", CustomerCountry: "PT", DocumentType: docType, DocumentStatus: "N",
		InvoiceDate: time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC), InvoiceNo: docType + " A/1", ATCUD: "ABCD1234-1",
		Buckets: buckets, TaxPayable: tax, GrossTotal: gross, HashBase64: strings.Repeat("abcdefghij", 18), SoftwareCertificateNum: "9999",
	})
	if err != nil {
		t.Fatal(err)
	}
	return got[strings.Index(got, "*I1:")+1 : strings.Index(got, "*Q:")]
}

// Fields I1..O of the QR, as in the examples of the official specification v1.1.
func TestQRTaxFields(t *testing.T) {
	b := func(rate, base, tax string) compliance.TaxBucket {
		return compliance.TaxBucket{Rate: rate, TaxBase: base, TaxAmount: tax}
	}
	for _, c := range []struct{ name, got, want string }{
		{"simplified invoice", qrOf(t, "FS", "0.15", "0.80", b("0.23", "0.65", "0.15")), "I1:PT*I7:0.65*I8:0.15*N:0.15*O:0.80"},
		{"every mainland rate", qrOf(t, "PF", "15072.44", "125165.12", b("0.00", "12345.34", "0.00"), b("0.06", "12532.65", "751.96"), b("0.13", "52789.00", "6862.57"), b("0.23", "32425.69", "7457.91")),
			"I1:PT*I2:12345.34*I3:12532.65*I4:751.96*I5:52789.00*I6:6862.57*I7:32425.69*I8:7457.91*N:15072.44*O:125165.12"},
		{"only exempt: one field, no tax", qrOf(t, "FT", "0.00", "10.00", b("0", "10.00", "0.00")), "I1:PT*I2:10.00*N:0.00*O:10.00"},
		{"receipt states no rate", qrOf(t, "RG", "0.00", "24.60", b("0.00", "24.60", "0.00")), "I1:0*L:24.60*N:0.00*O:24.60"},
	} {
		if c.got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, c.got, c.want)
		}
	}
	if _, err := compliance.BuildQR(compliance.QRInput{DocumentType: "FT", HashBase64: strings.Repeat("abcdefghij", 18), InvoiceDate: time.Now(),
		Buckets: []compliance.TaxBucket{b("0.05", "1.00", "0.05")}}); err == nil {
		t.Error("a rate without a QR field was dropped silently")
	}
}
