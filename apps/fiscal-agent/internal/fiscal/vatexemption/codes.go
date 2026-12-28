// Package vatexemption is the ONLY table of reasons a line may carry 0% IVA: the tax authority's
// "Tabela dos códigos de motivo de isenção ou não liquidação de IVA", V4.0 of 18-06-2026
// (info.portaldasfinancas.gov.pt, e-Fatura manuals). Mention is the wording the invoice must show;
// it is also SAF-T TaxExemptionReason.
package vatexemption

import "strings"

// Code is one official exemption reason.
type Code struct {
	Code    string `json:"code"`
	Mention string `json:"mention"`
}

const selfAssessed = "IVA - autoliquidação"

var codes = []Code{
	{"M01", "Artigo 16.º n.º 6 do CIVA"},
	{"M02", "Artigo 6.º do Decreto-Lei n.º 198/90, de 19 de junho"},
	{"M04", "Isento artigo 13.º do CIVA"},
	{"M05", "Isento artigo 14.º do CIVA"},
	{"M06", "Isento artigo 15.º do CIVA"},
	{"M07", "Isento artigo 9.º do CIVA"},
	{"M09", "IVA – não confere direito a dedução"},
	{"M10", "IVA – regime de isenção"},
	{"M11", "Regime particular do tabaco"},
	{"M12", "Regime da margem de lucro – Agências de viagens"},
	{"M13", "Regime da margem de lucro – Bens em segunda mão"},
	{"M14", "Regime da margem de lucro – Objetos de arte"},
	{"M15", "Regime da margem de lucro – Objetos de coleção e antiguidades"},
	{"M16", "Isento artigo 14.º do RITI"},
	{"M19", "Outras isenções"},
	{"M20", "IVA – regime forfetário"},
	{"M21", "IVA – não confere direito à dedução"},
	{"M25", "Mercadorias à consignação"},
	{"M26", "Isenção de IVA com direito à dedução no cabaz alimentar"},
	{"M30", selfAssessed},
	{"M31", selfAssessed},
	{"M32", selfAssessed},
	{"M33", selfAssessed},
	{"M34", selfAssessed},
	{"M35", selfAssessed},
	{"M40", selfAssessed},
	{"M41", selfAssessed},
	{"M42", selfAssessed},
	{"M43", selfAssessed},
	{"M44", "IVA – Regras específicas - artigo 6.º"},
	{"M45", "IVA – regime transfronteiriço de isenção"},
	{"M46", "IVA – e-TaxFree"},
	{"M99", "Não sujeito ou não tributado"},
}

// All returns the table in official order.
func All() []Code { return append([]Code(nil), codes...) }

// BuyerOwesTax reports the reverse-charge codes: the buyer is a taxable person who pays the IVA, so
// the invoice must carry the buyer's NIF (CIVA art. 36 n.º 5 a) and n.º 13).
func BuyerOwesTax(code string) bool {
	mention, ok := Mention(code)
	return ok && mention == selfAssessed
}

// Mention returns the official wording of a code; ok is false for a code not in the table.
func Mention(code string) (mention string, ok bool) {
	code = strings.TrimSpace(code)
	for _, c := range codes {
		if c.Code == code {
			return c.Mention, true
		}
	}
	return "", false
}
