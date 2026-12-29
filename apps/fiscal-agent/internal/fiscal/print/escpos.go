package print

import (
	"bytes"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"farvoo-fiscal-agent/internal/escposenc"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/locale"
)

// Receipt usable width (Font A cols) — same as kitchen escposWidth (48) so
// dashes/money rows fill an 80mm POS roll like VOZ/Pingo samples. Do not shrink.
const receiptWidth = 48

// Resumo IVA column band widths (sum = receiptWidth).
var ivaSummaryColWidths = []int{10, 14, 12, 12}

// Default ESC/POS line height (ESC 2) on most 80mm printers.
const escposLineDots = 30

// v0.4.40 software vertical padding baselines (dots).
const (
	receiptTopGapDotsV040      = escposLineDots / 2 // 15 — ESC J after LegalName
	receiptBottomFeedTotalV040 = 85                 // writeQR trailing LF (30) + GS V 66 (55)
)

// Current targets: top ×½ of v0.4.40; bottom ×⅔ of v0.4.40 (integer dot math).
const (
	receiptTopGapDots      byte = receiptTopGapDotsV040 / 2               // 7 — ESC J only; NOT ESC d
	receiptBottomFeedTotal      = receiptBottomFeedTotalV040 * 2 / 3      // 56
	cutFeedDots            byte = receiptBottomFeedTotal - escposLineDots // 26 — GS V 66 n (writeQR LF fixed 30)
)

// escFeedDots emits ESC J n — feed n dots (buffer empty → feed only). Do NOT use ESC d (0x64): that feeds n lines.
func escFeedDots(n byte) []byte { return []byte{0x1B, 0x4A, n} }

// receiptStreamBegin is the ONLY fiscal receipt stream prefix (tear-to-content).
// Skips ESC @ to avoid firmware self-test feed (~24–30 dots); sets encoding + default line spacing.
func receiptStreamBegin() []byte {
	var out []byte
	switch thermalEncoding {
	case "utf8":
		out = append(out, 0x1B, 0x39, 0x01) // ESC 9 1 — UTF-8 printers only
	default:
		out = append(out, escposenc.SelectCodeTable(escposenc.CodeTableWPC1252)...)
	}
	out = append(out, 0x1B, 0x32) // ESC 2 — default line spacing
	return out
}

// RenderESCPOS is the ONLY fiscal receipt ESC/POS renderer (from frozen Payload).
// Uses DefaultTemplate() (byte-identical to docs/fiscal-ft-receipt-layout.zh.md).
func RenderESCPOS(p *Payload) []byte {
	return RenderESCPOSWithTemplate(p, nil)
}

// RenderESCPOSWithTemplate renders p using the given visual template.
// If tpl is nil or fails validation, it safely falls back to DefaultTemplate() so printing never stalls.
// Ticket chrome labels: ONLY receiptLabels(p.Locale) (scheme A).
// Text encoding: ONLY emitThermalLine (docs/fiscal-thermal-text-encoding.zh.md).
func RenderESCPOSWithTemplate(p *Payload, tpl *TemplateConfig) []byte {
	cutDots := cutFeedDots
	if tpl != nil {
		if err := ValidateTemplate(*tpl); err != nil {
			log.Printf("fiscal print: invalid template, falling back to default: %v", err)
			tpl = nil
		}
	}
	cfg := DefaultTemplate()
	if tpl != nil {
		cfg = *tpl
	}
	cutDots = byte(cfg.CutFeedDots)
	if p == nil {
		return []byte{0x1B, 0x40, 0x1D, 0x56, 0x42, cutDots}
	}
	L := receiptLabels(p.Locale)
	var b bytes.Buffer
	b.Write(receiptStreamBegin())

	curAlign := byte(0)
	align := func(n byte) {
		if n == curAlign {
			return
		}
		curAlign = n
		b.Write([]byte{0x1B, 0x61, n})
	}
	alignFor := func(a string) byte {
		switch a {
		case "center":
			return 1
		case "right":
			return 2
		default:
			return 0
		}
	}
	bold := func(on bool) {
		if on {
			b.Write([]byte{0x1B, 0x45, 1})
		} else {
			b.Write([]byte{0x1B, 0x45, 0})
		}
	}
	boldOn := false
	setBold := func(on bool) {
		if on == boldOn {
			return
		}
		boldOn = on
		bold(on)
	}
	doubleW := false
	doubleH := false
	curSize := "1x1"
	setSize := func(mode string) {
		if mode == "" {
			mode = "1x1"
		}
		if mode == curSize {
			return
		}
		curSize = mode
		switch mode {
		case "2x2":
			doubleW, doubleH = true, true
			b.Write([]byte{0x1D, 0x21, 0x11})
		case "1x2":
			doubleW, doubleH = false, true
			b.Write([]byte{0x1D, 0x21, 0x01})
		default:
			doubleW, doubleH = false, false
			b.Write([]byte{0x1D, 0x21, 0x00})
		}
	}
	setDoubleH := func(on bool) {
		if on {
			setSize("1x2")
		} else {
			setSize("1x1")
		}
	}
	w := func(s string) {
		emitThermalLine(&b, s, thermalLineStyle{
			Bold:       boldOn,
			DoubleW:    doubleW,
			DoubleH:    doubleH,
			BaseFontPx: cfg.HanBitmapFontPx,
		})
	}
	rule := func() { w(strings.Repeat("-", receiptWidth)) }
	feedBefore := func(dots int) {
		if dots > 0 {
			b.Write(escFeedDots(byte(dots)))
		}
	}

	isDefaultOrder := tpl == nil
	for _, blk := range cfg.Blocks {
		if !blk.Visible {
			continue
		}
		if !isDefaultOrder || blk.GapBeforeDots > 0 {
			feedBefore(blk.GapBeforeDots)
		}
		switch blk.ID {
		case "merchant_legal_name":
			align(alignFor(blk.Align))
			setBold(blk.Bold)
			setSize(blk.SizeMode)
			w(p.Merchant.LegalName)
			setSize("1x1")
			setBold(false)
			if cfg.TopGapDots > 0 {
				b.Write(escFeedDots(byte(cfg.TopGapDots)))
			}
		case "merchant_business_name":
			if p.Merchant.BusinessName != "" && p.Merchant.BusinessName != p.Merchant.LegalName {
				align(alignFor(blk.Align))
				setBold(blk.Bold)
				setSize(blk.SizeMode)
				w(p.Merchant.BusinessName)
				setSize("1x1")
				setBold(false)
			}
		case "merchant_address":
			if p.Merchant.Address != "" {
				align(alignFor(blk.Align))
				setBold(blk.Bold)
				setSize(blk.SizeMode)
				w(p.Merchant.Address)
				setSize("1x1")
				setBold(false)
			}
		case "merchant_nif":
			if p.Merchant.TaxRegistrationNumber != "" {
				align(alignFor(blk.Align))
				setBold(blk.Bold)
				setSize(blk.SizeMode)
				w("NIF: PT" + p.Merchant.TaxRegistrationNumber)
				setSize("1x1")
				setBold(false)
			}
		case "custom_header", "custom_footer":
			if txt := strings.TrimSpace(blk.CustomText); txt != "" {
				align(alignFor(blk.Align))
				setBold(blk.Bold)
				setSize(blk.SizeMode)
				w(txt)
				setSize("1x1")
				setBold(false)
			}
		case "doc_identity":
			align(alignFor(blk.Align))
			setBold(blk.Bold)
			w(formatFaturaNoLine(p.Locale, p.DocumentType, p.InvoiceNo))
			setBold(false)
			if strings.EqualFold(p.DocumentType, "PF") {
				w("PRO-FORMA")
			}
			if isConsulta(p.DocumentType) {
				w("CONSULTA DE MESA")
			}
			if strings.EqualFold(p.DocumentType, "GR") {
				w("GUIA DE REMESSA")
				if !p.Transport.RecipientIsVATPayer {
					w("Destinatario nao sujeito a IVA")
				}
			}
			if strings.EqualFold(p.DocumentType, "GT") {
				w("GUIA DE TRANSPORTE")
				if strings.EqualFold(p.Transport.MovementPurpose, "transfer") {
					w("Transferencia")
				}
				if !p.Transport.RecipientIsVATPayer {
					w("Destinatario nao sujeito a IVA")
				}
			}
			if notice := NatureNotice(p.DocumentType); notice != "" {
				w(notice)
			}
			if dt := formatIssuedAt(p.IssuedAt); dt != "" {
				w(dt)
			}
			w(formatViaLine(L, p.PrintPurpose))
			if p.Compliance.RecoveredFrom != "" {
				w(domain.RecoveredCopyText(p.Compliance.RecoveredFrom))
			}
			if orig := strings.TrimSpace(p.Compliance.OriginalInvoiceNo); orig != "" {
				prefix := L.OriginalDocPrefix
				if isConsulta(p.DocumentType) {
					prefix = L.PrevBillPrefix
				}
				w(prefix + orig)
			}
			for _, no := range p.Compliance.SourceDocumentNos {
				w(L.SourceDocPrefix + no)
			}
			if reason := strings.TrimSpace(p.Compliance.CreditReason); reason != "" {
				w(L.ReasonPrefix + reason)
			}
			if no := strings.TrimSpace(p.Compliance.ReplacedInvoiceNo); no != "" {
				w(L.ReplacesPrefix + no)
			}
			if no := strings.TrimSpace(p.Compliance.CorrectedInvoiceNo); no != "" {
				w(L.CorrectsPrefix + no)
			}
			if day := strings.TrimSpace(p.Compliance.SupplyDate); day != "" {
				w(L.SupplyDatePrefix + day)
			}
		case "mesa":
			if mesa := formatMesaLine(L, p.TableDisplayName); mesa != "" {
				align(alignFor(blk.Align))
				setBold(blk.Bold)
				setSize(blk.SizeMode)
				w(mesa)
				setSize("1x1")
				setBold(false)
			}
		case "customer":
			align(alignFor(blk.Align))
			if p.Customer.CompanyName != "" {
				w(L.ClientePrefix + p.Customer.CompanyName)
			}
			if p.Customer.TaxID != "" {
				w(L.NIFClientePrefix + p.Customer.TaxID)
			}
			if p.Customer.Address != "" {
				w(L.AddressPrefix + p.Customer.Address)
			}
			if strings.EqualFold(p.DocumentType, "GR") || strings.EqualFold(p.DocumentType, "GT") {
				if a := strings.TrimSpace(p.Transport.ShipFromAddress); a != "" {
					w("Carga: " + a)
				}
				if a := strings.TrimSpace(p.Transport.ShipToAddress); a != "" {
					w("Descarga: " + a)
				}
				if t := strings.TrimSpace(p.Transport.MovementStartAt); t != "" {
					w("Inicio transporte: " + t)
				}
				if c := strings.TrimSpace(p.Transport.ATDocCodeID); c != "" {
					w("ATDocCodeID: " + c)
				}
			}
		case "items_table":
			align(0)
			rule()
			if strings.EqualFold(p.DocumentType, string(domain.DocumentRG)) { // what it settles, not goods
				for _, ln := range p.Lines {
					w(moneyRow(ln.DisplayName, ln.LineGross, receiptWidth))
				}
				break
			}
			w(moneyRow(formatItemLinesHeader(L), L.Sum, receiptWidth))
			rule()
			for _, ln := range p.Lines {
				name := strings.TrimSpace(ln.DisplayName)
				if name == "" {
					name = strings.TrimSpace(ln.Description)
				}
				if ln.DiscountAmount == "" {
					w(formatItemLine(ln.Quantity, ln.UnitPriceGross, ln.VATRate, name, ln.LineGross, receiptWidth))
				} else {
					w(formatItemLine(ln.Quantity, ln.UnitPriceGross, ln.VATRate, name, ln.LineBeforeDiscount, receiptWidth))
					w(moneyRow(L.Discount, "-"+ln.DiscountAmount, receiptWidth))
				}
				for _, row := range formatExemption(ln.TaxExemptionCode, ln.TaxExemptionReason) {
					w(row)
				}
			}
		case "totals_subtotal_tax":
			align(0)
			rule()
			w(moneyRow(L.Net, p.Totals.NetTotal, receiptWidth))
			w(moneyRow(L.VAT, p.Totals.TaxPayable, receiptWidth))
		case "totals_grand":
			align(alignFor(blk.Align))
			setBold(blk.Bold)
			if blk.SizeMode == "2x2" {
				setSize("2x2")
				w(moneyRow(L.Total, p.Totals.GrossTotal, receiptWidth/2))
			} else if blk.SizeMode == "1x2" {
				setDoubleH(true)
				w(moneyRow(L.Total, p.Totals.GrossTotal, receiptWidth))
			} else {
				setSize("1x1")
				w(moneyRow(L.Total, p.Totals.GrossTotal, receiptWidth))
			}
			setSize("1x1")
			setBold(false)
			if curAlign != 0 {
				align(0)
			}
		case "payments":
			align(0)
			for _, pay := range p.Payments {
				writePaymentBlock(w, L, pay, receiptWidth)
			}
			if isConsulta(p.DocumentType) && !domain.HasBuyerNIF(domain.CustomerInput{TaxID: p.Customer.TaxID}) {
				rule()
				w(L.InvoiceDataTitle)
				for _, field := range L.InvoiceDataFields {
					w(field + strings.Repeat("_", receiptWidth-utf8.RuneCountInString(field)))
				}
			}
		case "iva_summary":
			align(0)
			rule()
			w(L.VATSummaryTitle)
			w(padColumns([]string{L.ColRate, L.ColBase, L.ColVAT, L.ColTot}, ivaSummaryColWidths))
			for _, row := range p.TaxSummary {
				w(padColumns([]string{
					formatVATPercent(row.VATRate),
					row.TaxBase,
					row.TaxAmount,
					row.Gross,
				}, ivaSummaryColWidths))
			}
		case "certification_line":
			align(alignFor(blk.Align))
			for _, line := range formatCertificationFaceLines(p.Compliance.HashControlChars, p.Compliance.CertificationLine, receiptWidth) {
				w(line)
			}
		case "atcud":
			if p.Compliance.ATCUD != "" {
				align(alignFor(blk.Align))
				w("ATCUD: " + p.Compliance.ATCUD)
			}
		case "qr_code":
			if qr := strings.TrimSpace(p.Compliance.QR.Content); qr != "" {
				align(alignFor(blk.Align))
				writeQR(&b, qr, 6)
			}
		}
	}
	align(0)

	// feed-then-cut: writeQR LF (30) + cutDots = receiptBottomFeedTotal (56 by default).
	b.Write([]byte{0x1D, 0x56, 0x42, cutDots})
	return b.Bytes()
}

// notAnInvoice is mandatory on every document that is not an invoice (Despacho 8632/2014).
const notAnInvoice = "Este documento não serve de fatura"

// isConsulta reports a bill shown before payment (consulta de mesa).
func isConsulta(docType string) bool {
	return strings.EqualFold(strings.TrimSpace(docType), string(domain.DocumentCM))
}

// isInvoiceDocument reports invoices and the notes that correct them; PF, CM, GR, GT and RG are not.
func isInvoiceDocument(docType string) bool {
	dt := domain.DocumentType(strings.ToUpper(strings.TrimSpace(docType)))
	return domain.IsSaleDocumentType(dt) || dt == domain.DocumentNC || dt == domain.DocumentND
}

// formatExemption is why a 0% line carries no VAT: "M07 Isento artigo 9.º do CIVA".
func formatExemption(code, reason string) []string {
	text := strings.TrimSpace(strings.TrimSpace(code) + " " + strings.TrimSpace(reason))
	if text == "" {
		return nil
	}
	return wrapWords("  "+text, receiptWidth)
}

// wrapWords breaks s at spaces so that no row is wider than width.
func wrapWords(s string, width int) []string {
	var out []string
	row := ""
	for _, word := range strings.SplitAfter(s, " ") {
		if row != "" && utf8.RuneCountInString(row+strings.TrimRight(word, " ")) > width {
			out = append(out, strings.TrimRight(row, " "))
			row = ""
		}
		row += word
	}
	return append(out, strings.TrimRight(row, " "))
}

// documentNoPrefix is the ONLY ticket number-line prefix by document_type + locale.
// FT keeps "… No.:"; FS/FR/NC/ND use type name + ":" (market habit; no extra No.).
func documentNoPrefix(invoiceLocale, docType string) string {
	en := locale.NormalizeInvoiceLocale(invoiceLocale) == "en"
	switch strings.ToUpper(strings.TrimSpace(docType)) {
	case "FS":
		if en {
			return "Simplified invoice: "
		}
		return "Fatura simplificada: "
	case "FR":
		if en {
			return "Invoice-receipt: "
		}
		return "Fatura-recibo: "
	case "NC":
		if en {
			return "Credit note: "
		}
		return "Nota de crédito: "
	case "ND":
		if en {
			return "Debit note: "
		}
		return "Nota de débito: "
	case "RG":
		if en {
			return "Receipt: "
		}
		return "Recibo: "
	case "PF":
		if en {
			return "Proforma: "
		}
		return "Pro-forma: "
	case "CM": // the legal name in both languages
		return "Consulta de mesa: "
	case "GR":
		if en {
			return "Delivery note: "
		}
		return "Guia de remessa: "
	case "GT":
		if en {
			return "Transport guide: "
		}
		return "Guia de transporte: "
	default:
		// FT and unknown → fatura / invoice number label
		if en {
			return "Invoice No.: "
		}
		return "Fatura No.: "
	}
}

// formatFaturaNoLine is the ONLY ticket label for invoice number
// (prefix ONLY from documentNoPrefix).
func formatFaturaNoLine(invoiceLocale, docType, invoiceNo string) string {
	return documentNoPrefix(invoiceLocale, docType) + strings.TrimSpace(invoiceNo)
}

// formatMesaLine is the ONLY ticket line for restaurant table (prefix from receiptLabels).
func formatMesaLine(L ReceiptLabels, tableDisplayName string) string {
	t := strings.TrimSpace(tableDisplayName)
	if t == "" {
		return ""
	}
	return L.MesaPrefix + t
}

// formatCertificationFace is the ONLY ticket face string for cert + control chars (no separate Hash: line).
// Sample style: "XLM/-Processado por programa certificado n.º 369/AT"
func formatCertificationFace(controlChars, certLine string) string {
	cert := strings.TrimSpace(certLine)
	chars := strings.TrimSpace(controlChars)
	if chars == "" {
		return cert
	}
	if cert == "" {
		return chars
	}
	return chars + "-" + cert
}

// formatCertificationFaceLines is the ONLY multi-line cert writer (intentional wrap when over width).
func formatCertificationFaceLines(controlChars, certLine string, width int) []string {
	face := formatCertificationFace(controlChars, certLine)
	if face == "" {
		return nil
	}
	if width <= 0 {
		width = receiptWidth
	}
	if utf8.RuneCountInString(face) <= width {
		return []string{face}
	}
	const prefer = "programa "
	if i := strings.Index(face, prefer); i >= 0 {
		cut := i + len(prefer)
		left := strings.TrimSpace(face[:cut])
		right := strings.TrimSpace(face[cut:])
		if left != "" && right != "" {
			return []string{left, right}
		}
	}
	// Hard wrap at width (rune-safe).
	runes := []rune(face)
	var out []string
	for len(runes) > 0 {
		n := width
		if n > len(runes) {
			n = len(runes)
		}
		out = append(out, string(runes[:n]))
		runes = runes[n:]
	}
	return out
}

// Item line bands (Font A cols) — Qtd / Preco must read as separate columns (not "Qtd Preco").
const (
	itemQtyBandW   = 8 // "1.00x" + pad
	itemPriceBandW = 8 // right-aligned unit price
)

// formatItemLinesHeader is the ONLY Items-table header label (from receiptLabels).
func formatItemLinesHeader(L ReceiptLabels) string {
	return padRunesBand(L.HeaderQty, itemQtyBandW, false) + padRunesBand(L.HeaderPrice, itemPriceBandW, false) + L.HeaderDesc
}

// formatItemLine builds one item row: "1.00x   19.95 23%-Name……39.90"
func formatItemLine(qty, unitPrice, vatRate, name, lineGross string, width int) string {
	q := strings.TrimSpace(qty)
	if q != "" && !strings.HasSuffix(strings.ToLower(q), "x") {
		q += "x"
	}
	vatTag := formatVATPercent(vatRate) + "-"
	prefix := padRunesBand(q, itemQtyBandW, false) + padRunesBand(strings.TrimSpace(unitPrice), itemPriceBandW, true) + " " + vatTag
	aw := utf8.RuneCountInString(strings.TrimSpace(lineGross))
	maxName := width - utf8.RuneCountInString(prefix) - aw - 1
	if maxName < 1 {
		return moneyRow(truncateRunes(prefix, width-aw-1), lineGross, width)
	}
	return moneyRow(prefix+truncateRunes(strings.TrimSpace(name), maxName), lineGross, width)
}

func padRunesBand(s string, width int, rightAlign bool) string {
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	if width <= 0 {
		return s
	}
	if n > width {
		return truncateRunes(s, width)
	}
	pad := strings.Repeat(" ", width-n)
	if rightAlign {
		return pad + s
	}
	return s + pad
}

func formatViaLine(L ReceiptLabels, purpose string) string {
	switch strings.TrimSpace(purpose) {
	case string(domain.PrintReprint):
		return L.ViaReprint
	default:
		return L.ViaOriginal
	}
}

func formatIssuedAt(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		time.DateOnly,
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			if layout == time.DateOnly { // recovered: the original's day, its hour is not known
				return t.Format(time.DateOnly)
			}
			return t.Format("2006-01-02 15:04") // AAAA-MM-DD: Despacho 8632/2014
		}
	}
	return s
}

func formatVATPercent(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimSuffix(s, "%")
	if s == "" {
		return "0%"
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return s + "%"
	}
	if f > 0 && f < 1 {
		f = f * 100
	}
	if f == float64(int(f)) {
		return fmt.Sprintf("%.0f%%", f)
	}
	return fmt.Sprintf("%.2f%%", f)
}

func formatPaymentMethod(L ReceiptLabels, method string) string {
	raw := strings.TrimSpace(method)
	if raw == "" {
		return L.PayFallback
	}
	switch domain.NormalizePaymentMethod(raw) {
	case domain.PaymentCash:
		return L.PayCash
	case domain.PaymentCard:
		return L.PayCard
	case domain.PaymentMBWay:
		return L.PayMBWay
	case domain.PaymentMultibanco:
		return L.PayMultibanco
	case domain.PaymentMixed:
		return L.PayMixed
	case domain.PaymentOther:
		return L.PayOther
	case domain.PaymentAccount:
		return L.PayAccount
	default:
		return method
	}
}

// writePaymentBlock is the ONLY ESC/POS writer for one payment row plus optional
// Valor entregue / Troco (when Tendered is set).
func writePaymentBlock(w func(string), L ReceiptLabels, pay PaymentBlock, width int) {
	w(moneyRow(formatPaymentMethod(L, pay.Method), pay.Amount, width))
	if t := strings.TrimSpace(pay.Tendered); t != "" {
		w(moneyRow(L.Tendered, t, width))
		w(moneyRow(L.ChangeDue, strings.TrimSpace(pay.ChangeDue), width))
	}
}

func moneyRow(label, amount string, width int) string {
	label = strings.TrimSpace(label)
	amount = strings.TrimSpace(amount)
	lw := utf8.RuneCountInString(label)
	aw := utf8.RuneCountInString(amount)
	if lw+aw+1 > width {
		keep := width - aw - 1
		if keep < 1 {
			return truncateRunes(amount, width)
		}
		label = truncateRunes(label, keep)
		lw = utf8.RuneCountInString(label)
	}
	gap := width - lw - aw
	if gap < 1 {
		gap = 1
	}
	return label + strings.Repeat(" ", gap) + amount
}

func padColumns(cols []string, widths []int) string {
	var b strings.Builder
	for i, c := range cols {
		w := 6
		if i < len(widths) {
			w = widths[i]
		}
		cell := truncateRunes(c, w)
		b.WriteString(cell)
		pad := w - utf8.RuneCountInString(cell)
		if pad > 0 && i < len(cols)-1 {
			b.WriteString(strings.Repeat(" ", pad))
		}
	}
	return truncateRunes(b.String(), receiptWidth)
}

func truncateRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	var b strings.Builder
	i := 0
	for _, r := range s {
		if i >= n-3 {
			break
		}
		b.WriteRune(r)
		i++
	}
	b.WriteString("...")
	return b.String()
}

// writeQR prints a model 2 code with error correction M, the level the specification requires.
func writeQR(b *bytes.Buffer, content string, moduleSize byte) {
	if moduleSize < 1 {
		moduleSize = 6
	}
	data := []byte(content)
	storeLen := len(data) + 3
	pL := byte(storeLen % 256)
	pH := byte(storeLen / 256)
	b.Write([]byte{0x1D, 0x28, 0x6B, 0x04, 0x00, 0x31, 0x41, 0x32, 0x00})
	b.Write([]byte{0x1D, 0x28, 0x6B, 0x03, 0x00, 0x31, 0x43, moduleSize})
	b.Write([]byte{0x1D, 0x28, 0x6B, 0x03, 0x00, 0x31, 0x45, 0x31})
	b.Write([]byte{0x1D, 0x28, 0x6B, pL, pH, 0x31, 0x50, 0x30})
	b.Write(data)
	b.Write([]byte{0x1D, 0x28, 0x6B, 0x03, 0x00, 0x31, 0x51, 0x30})
	b.WriteByte('\n')
}
