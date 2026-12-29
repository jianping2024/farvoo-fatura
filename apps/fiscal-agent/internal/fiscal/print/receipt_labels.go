package print

import "farvoo-fiscal-agent/internal/fiscal/locale"

// ReceiptLabels is the ONLY fiscal ticket chrome copy (scheme A: en | pt),
// excluding the document-number line prefix (ONLY documentNoPrefix).
// Certification line stays Portuguese in BuildPayload — not in this struct.
// pt-PT accents are intentional; thermal auto prints them in WPC1252 Font A
// (docs/fiscal-thermal-text-encoding.zh.md) — do not ASCII-fold to hide code-page bugs.
type ReceiptLabels struct {
	ClientePrefix     string
	NIFClientePrefix  string
	AddressPrefix     string
	OriginalDocPrefix string
	PrevBillPrefix    string // consulta de mesa: the one it came from
	InvoiceDataTitle  string // consulta de mesa: blanks for the customer who wants a NIF on the invoice
	InvoiceDataFields [3]string
	ReasonPrefix      string
	SourceDocPrefix   string // PF or GR the sale was made from
	ReplacesPrefix    string // annulled document this one replaces
	CorrectsPrefix    string // credited invoice this one corrects
	SupplyDatePrefix  string
	MesaPrefix        string
	ViaOriginal       string
	ViaReprint        string
	HeaderQty         string
	HeaderPrice       string
	HeaderDesc        string
	Sum               string
	Discount          string // line under a discounted item
	Net               string
	VAT               string // column / money label "IVA" (same both langs)
	Total             string
	VATSummaryTitle   string
	ColRate           string
	ColBase           string
	ColVAT            string
	ColTot            string
	PayCash           string
	PayCard           string
	PayMBWay          string
	PayMultibanco     string
	PayMixed          string
	PayOther          string
	PayAccount        string
	PayFallback       string
	Tendered          string // Valor entregue
	ChangeDue         string // Troco
}

// receiptLabels is the ONLY constructor for fiscal ticket chrome labels
// (document number prefix is ONLY documentNoPrefix).
func receiptLabels(invoiceLocale string) ReceiptLabels {
	switch locale.NormalizeInvoiceLocale(invoiceLocale) {
	case "en":
		return ReceiptLabels{
			ClientePrefix:     "Customer: ",
			NIFClientePrefix:  "Customer NIF: ",
			AddressPrefix:     "Address: ",
			OriginalDocPrefix: "Original doc: ",
			PrevBillPrefix:    "Previous bill: ",
			InvoiceDataTitle:  "Fill in for the invoice",
			InvoiceDataFields: [3]string{"Name: ", "NIF: ", "Address: "},
			ReasonPrefix:      "Reason: ",
			SourceDocPrefix:   "Source document: ",
			ReplacesPrefix:    "Replaces annulled: ",
			CorrectsPrefix:    "Corrects invoice (credited): ",
			SupplyDatePrefix:  "Date of supply: ",
			MesaPrefix:        "TABLE: ",
			ViaOriginal:       "1st Copy - Original",
			ViaReprint:        "2nd Copy - Reprint",
			HeaderQty:         "Qty",
			HeaderPrice:       "Price",
			HeaderDesc:        "VAT%-Desc",
			Sum:               "Sum",
			Discount:          "Discount",
			Net:               "Net",
			VAT:               "IVA",
			Total:             "TOTAL",
			VATSummaryTitle:   "VAT summary",
			ColRate:           "Rate",
			ColBase:           "Base",
			ColVAT:            "IVA",
			ColTot:            "Tot",
			PayCash:           "Cash",
			PayCard:           "Card",
			PayMBWay:          "MB Way",
			PayMultibanco:     "Multibanco",
			PayMixed:          "Mixed",
			PayOther:          "Other",
			PayAccount:        "On account",
			PayFallback:       "Payment",
			Tendered:          "Tendered",
			ChangeDue:         "Change",
		}
	default:
		return ReceiptLabels{
			ClientePrefix:     "Cliente: ",
			NIFClientePrefix:  "NIF Cliente: ",
			AddressPrefix:     "Morada: ",
			OriginalDocPrefix: "Documento original: ",
			PrevBillPrefix:    "Consulta anterior: ",
			InvoiceDataTitle:  "Dados para a fatura",
			InvoiceDataFields: [3]string{"Nome: ", "NIF: ", "Morada: "},
			ReasonPrefix:      "Motivo: ",
			SourceDocPrefix:   "Documento de origem: ",
			ReplacesPrefix:    "Substitui (anulado): ",
			CorrectsPrefix:    "Corrige a fatura (creditada): ",
			SupplyDatePrefix:  "Data dos bens/serviços: ",
			MesaPrefix:        "MESA: ",
			ViaOriginal:       "1ª Via - Original",
			ViaReprint:        "2ª Via - Reprint",
			HeaderQty:         "Qtd",
			HeaderPrice:       "Preço",
			HeaderDesc:        "IVA%-Desc",
			Sum:               "Soma",
			Discount:          "Desconto",
			Net:               "Líquido",
			VAT:               "IVA",
			Total:             "TOTAL",
			VATSummaryTitle:   "Resumo IVA",
			ColRate:           "Taxa",
			ColBase:           "Base",
			ColVAT:            "IVA",
			ColTot:            "Tot",
			PayCash:           "Numerário",
			PayCard:           "Cartão",
			PayMBWay:          "MB Way",
			PayMultibanco:     "Multibanco",
			PayMixed:          "Misto",
			PayOther:          "Outro",
			PayAccount:        "Conta corrente",
			PayFallback:       "Pagamento",
			Tendered:          "Valor entregue",
			ChangeDue:         "Troco",
		}
	}
}
