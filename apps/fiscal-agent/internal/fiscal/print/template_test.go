package print

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func testTemplatePayload() *Payload {
	return &Payload{
		Version:          PayloadVersion,
		DocumentType:     "FT",
		PrintPurpose:     "original",
		InvoiceNo:        "FT 2026/001",
		IssuedAt:         "2026-12-25T13:30:00Z",
		Locale:           "pt",
		TableDisplayName: "12",
		Merchant: MerchantBlock{
			LegalName:                 "RESTAURANTE TESTE LDA",
			BusinessName:              "Teste Bistro",
			TaxRegistrationNumber:     "517535009",
			Address:                   "Rua da Prata 123, Lisboa",
			SoftwareCertificateNumber: "0000",
		},
		Customer: CustomerBlock{
			CompanyName: "Consumidor Final",
			TaxID:       "999999990",
			Country:     "PT",
		},
		Lines: []LineBlock{
			{Description: "Cafe", Quantity: "1.00", UnitPriceGross: "1.20", VATRate: "13", LineGross: "1.20"},
		},
		TaxSummary: []TaxSummaryRow{
			{VATRate: "13", TaxBase: "1.06", TaxAmount: "0.14", Gross: "1.20"},
		},
		Totals: TotalsBlock{
			NetTotal:   "1.06",
			TaxPayable: "0.14",
			GrossTotal: "1.20",
		},
		Payments: []PaymentBlock{
			{Method: "cash", Amount: "1.20"},
		},
		Compliance: ComplianceBlock{
			ATCUD:             "TEST-1",
			HashControlChars:  "ABCD",
			CertificationLine: "Processado por programa certificado n. 0000/AT",
			QR:                QRBlock{Content: "A:517535009*B:999999990*D:FT"},
		},
	}
}

func TestBuiltInPresetsValidate(t *testing.T) {
	presets := BuiltInPresets()
	if len(presets) != 3 {
		t.Fatalf("expected 3 presets, got %d", len(presets))
	}
	for _, p := range presets {
		if err := ValidateTemplate(p.Template); err != nil {
			t.Fatalf("preset %q invalid: %v", p.ID, err)
		}
		raw, err := json.Marshal(p.Template)
		if err != nil {
			t.Fatalf("preset %q marshal failed: %v", p.ID, err)
		}
		if _, err := ParseTemplateJSON(string(raw)); err != nil {
			t.Fatalf("preset %q roundtrip parse failed: %v", p.ID, err)
		}
	}
}

func TestValidateTemplateComplianceGates(t *testing.T) {
	// Locked block cannot be hidden.
	tpl := DefaultTemplate()
	setBlock(&tpl, "qr_code", func(b *TemplateBlock) { b.Visible = false })
	if err := ValidateTemplate(tpl); err == nil {
		t.Fatalf("expected error when hiding locked qr_code")
	}

	// 2x1 is disallowed in P0.
	tpl = DefaultTemplate()
	setBlock(&tpl, "merchant_legal_name", func(b *TemplateBlock) { b.SizeMode = "2x1" })
	if err := ValidateTemplate(tpl); err == nil {
		t.Fatalf("expected error for unsupported 2x1 size_mode")
	}

	// items_table cannot use 2x2.
	tpl = DefaultTemplate()
	setBlock(&tpl, "items_table", func(b *TemplateBlock) { b.SizeMode = "2x2" })
	if err := ValidateTemplate(tpl); err == nil {
		t.Fatalf("expected error for items_table size_mode=2x2")
	}

	// Cut feed below safe minimum is rejected (protects QR code).
	tpl = DefaultTemplate()
	tpl.CutFeedDots = 10
	if err := ValidateTemplate(tpl); err == nil {
		t.Fatalf("expected error for cut_feed_dots below minimum")
	}

	// Visible block after qr_code is rejected.
	tpl = DefaultTemplate()
	var footer TemplateBlock
	var rest []TemplateBlock
	for _, b := range tpl.Blocks {
		if b.ID == "custom_footer" {
			b.Visible = true
			b.CustomText = "Obrigado!"
			footer = b
			continue
		}
		rest = append(rest, b)
	}
	tpl.Blocks = append(rest, footer)
	if err := ValidateTemplate(tpl); err == nil {
		t.Fatalf("expected error when visible custom_footer appears after qr_code")
	}

	// Forbidden fiscal keyword in custom_footer is rejected.
	tpl = DefaultTemplate()
	setBlock(&tpl, "custom_footer", func(b *TemplateBlock) {
		b.Visible = true
		b.CustomText = "ATCUD: FAKE-123"
	})
	if err := ValidateTemplate(tpl); err == nil {
		t.Fatalf("expected error for forbidden fiscal keyword in custom_text")
	}
}

func TestRenderESCPOSWithTemplateParityAndCustom(t *testing.T) {
	SetThermalEncoding("latin")
	t.Cleanup(func() { SetThermalEncoding("auto") })

	p := testTemplatePayload()
	defaultBytes := RenderESCPOS(p)
	std := DefaultTemplate()
	explicitBytes := RenderESCPOSWithTemplate(p, &std)
	if !bytes.Equal(defaultBytes, explicitBytes) {
		t.Fatalf("default template render differs from RenderESCPOS (len %d vs %d)", len(defaultBytes), len(explicitBytes))
	}

	// Invalid template falls back safely to default bytes.
	bad := DefaultTemplate()
	bad.CutFeedDots = 0
	fallbackBytes := RenderESCPOSWithTemplate(p, &bad)
	if !bytes.Equal(defaultBytes, fallbackBytes) {
		t.Fatalf("invalid template should safely fall back to default render")
	}

	// Custom header & footer render and 2x2 TOTAL emits GS ! 0x11.
	custom := DefaultTemplate()
	setBlock(&custom, "custom_header", func(b *TemplateBlock) {
		b.Visible = true
		b.CustomText = "Bem-vindo!"
	})
	setBlock(&custom, "custom_footer", func(b *TemplateBlock) {
		b.Visible = true
		b.CustomText = "Volte sempre!"
	})
	setBlock(&custom, "totals_grand", func(b *TemplateBlock) {
		b.SizeMode = "2x2"
	})
	raw := RenderESCPOSWithTemplate(p, &custom)
	if !strings.Contains(string(raw), "Bem-vindo!") {
		t.Fatalf("expected custom_header text in ESC/POS stream")
	}
	if !strings.Contains(string(raw), "Volte sempre!") {
		t.Fatalf("expected custom_footer text in ESC/POS stream")
	}
	if !bytes.Contains(raw, []byte{0x1D, 0x21, 0x11}) {
		t.Fatalf("expected GS ! 0x11 for 2x2 totals_grand")
	}
}
