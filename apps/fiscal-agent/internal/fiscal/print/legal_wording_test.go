package print

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/domain"
)

func faceOf(t *testing.T, docType, locale string, edit func(*BuildInput)) (*Payload, string) {
	t.Helper()
	SetThermalEncoding("latin")
	t.Cleanup(func() { SetThermalEncoding("auto") })
	in := BuildInput{
		DocumentType: docType, InvoiceNo: docType + " A/1", PrintPurpose: "ORIGINAL", IssuedAt: "2026-12-28T10:05:06", InvoiceLocale: locale,
		LegalName: "Demo Lda", TaxRegistrationNumber: "517535009", SoftwareCertificateNumber: "1234",
		CustomerTaxID: "999999990", CustomerName: "Consumidor Final", CustomerCountry: "PT",
		Lines:    []LineAmounts{{DisplayName: "Item", Quantity: "1", UnitPriceGross: "10.00", LineBeforeDiscount: "10.00", DiscountAmount: "0.00", LineGross: "10.00", VATRate: "0.23"}},
		NetTotal: "8.13", TaxPayable: "1.87", GrossTotal: "10.00", Hash: strings.Repeat("abcdefghij", 18), ATCUD: "ABCD1234-1", QRContent: "A:1",
	}
	if edit != nil {
		edit(&in)
	}
	p, _, err := BuildPayload(in)
	if err != nil {
		t.Fatal(err)
	}
	// decodeTicketText reads Latin-1; 0x96 is the en dash of the printer's Windows-1252 table.
	return p, strings.ReplaceAll(decodeTicketText(RenderESCPOS(p)), "\u0096", "–")
}

func TestLegalWordingPerDocument(t *testing.T) {
	for _, dt := range []string{"FT", "FS", "FR", "NC", "ND", "PF", "CM", "GR", "GT", "RG"} {
		for _, loc := range []string{"pt", "en"} {
			_, face := faceOf(t, dt, loc, nil)
			invoice := strings.Contains("FT FS FR NC ND", dt)
			if n := strings.Count(face, "Este documento não serve de fatura"); (n == 0) != invoice || n > 1 {
				t.Errorf("%s %s: not-an-invoice line printed %d times", dt, loc, n)
			}
			want := "Processado por programa"
			if dt == "RG" {
				want = "Emitido por programa"
			}
			if flat := strings.ReplaceAll(face, "\n", " "); !strings.Contains(flat, want+" certificado n.º 1234/AT") {
				t.Errorf("%s %s: certification line missing in\n%s", dt, loc, face)
			}
			if !strings.Contains(face, "2026-12-28 10:05") {
				t.Errorf("%s %s: date is not AAAA-MM-DD", dt, loc)
			}
			cash := strings.Contains(face, "Numerário") || strings.Contains(face, "Cash")
			if sale := strings.Contains("FT FS FR", dt); cash != sale {
				t.Errorf("%s %s: cash line shown=%v on a document without payments", dt, loc, cash)
			}
		}
	}
}

func TestExemptionReasonAndReplacedDocumentOnFace(t *testing.T) {
	p, face := faceOf(t, "FT", "pt", func(in *BuildInput) {
		in.Lines[0].VATRate, in.Lines[0].TaxExemptionCode = "0.00", "M15"
		in.Lines[0].TaxExemptionReason = "Regime da margem de lucro – Objetos de coleção e antiguidades"
		in.ReplacedInvoiceNo, in.SupplyDate = "FT A/9", "2026-12-20"
		in.CorrectedInvoiceNo = "FT A/8"
		in.SourceDocumentNos = []string{"PF A/1", "GR A/2"}
		in.Payments = []domain.PaymentInput{{Method: "CASH", Amount: "10.00"}}
	})
	flat := strings.Join(strings.Fields(face), " ")
	for _, want := range []string{"M15 Regime da margem de lucro – Objetos de coleção e antiguidades", "Substitui (anulado): FT A/9", "Corrige a fatura (creditada): FT A/8", "Documento de origem: PF A/1", "Documento de origem: GR A/2", "Data dos bens/serviços: 2026-12-20"} {
		if !strings.Contains(flat, want) {
			t.Errorf("missing %q in\n%s", want, face)
		}
	}
	for _, row := range strings.Split(face, "\n") {
		if strings.Contains(row, "margem") && len([]rune(row)) > receiptWidth {
			t.Errorf("row wider than the paper: %q", row)
		}
	}
	if ShouldAppendCashDrawerKick(p) {
		t.Error("a corrected invoice collects nothing, the drawer must stay shut")
	}
	if _, face = faceOf(t, "FT", "pt", nil); strings.Contains(face, "Substitui") || strings.Contains(face, "Corrige") || strings.Contains(face, "origem") || strings.Contains(face, "Data dos bens") {
		t.Error("ordinary invoice mentions a replaced or source document")
	}
}

func TestConsultaDeMesaFace(t *testing.T) {
	_, face := faceOf(t, "CM", "pt", func(in *BuildInput) { in.OriginalInvoiceNo, in.TableDisplayName = "CM A/0", "12" })
	for _, want := range []string{"Consulta de mesa: CM A/1", "CONSULTA DE MESA", "Consulta anterior: CM A/0", "MESA: 12", "ATCUD: ABCD1234-1", "Dados para a fatura", "Nome: ____", "NIF: ____", "Morada: ____"} {
		if !strings.Contains(face, want) {
			t.Errorf("missing %q in\n%s", want, face)
		}
	}
	for _, row := range strings.Split(face, "\n") {
		if strings.Contains(row, "____") && len([]rune(row)) != receiptWidth {
			t.Errorf("blank does not fill the paper: %q", row)
		}
	}
	if _, face := faceOf(t, "CM", "pt", func(in *BuildInput) { in.CustomerTaxID = "509442013" }); strings.Contains(face, "Dados para a fatura") {
		t.Error("asks for a NIF it already has")
	}
}

func TestReceiptNamesEveryDocumentItSettles(t *testing.T) {
	_, face := faceOf(t, "RG", "pt", func(in *BuildInput) {
		note := in.Lines[0]
		in.Lines[0].DisplayName, in.Lines[0].LineGross = "Recibo FT FT2026DEMO01/123456", "20.00"
		note.DisplayName, note.LineGross = "Recibo ND ND2026DEMO01/123456", "2.00"
		in.Lines = append(in.Lines[:1:1], note)
	})
	for _, want := range []string{"Recibo FT FT2026DEMO01/123456 +20.00\n", "Recibo ND ND2026DEMO01/123456 +2.00\n"} {
		if !regexp.MustCompile(want).MatchString(face) {
			t.Errorf("%q missing in\n%s", want, face)
		}
	}
	if os.Getenv("SHOW") != "" {
		t.Log(face)
	}
}
