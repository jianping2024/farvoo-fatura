package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/escposenc"
)

// 80mm paper ≈ 48 chars (Font A). Layout follows reference thermal receipts.
const escposWidth = 48


// Top: no extra LF — most printers already feed after ESC @ init.
// Bottom pad before GS V 66 cut — single source for station slip, pre-bill, and receipt tickets.
const (
	escposTopMarginLines = 0

	escposBottomMarginLinesV042 = 2
	escposCutFeedDotsDefaultV042 = 0x18 // 24 dots
	escposCutFeedDotsTallV042    = 0x38 // 56 dots — tickets with double-height blocks
)

// Halved from v0.4.42 baselines (integer dot math).
const (
	escposBottomMarginLines    = escposBottomMarginLinesV042 / 2              // 1 LF
	escposCutFeedDotsDefault   = escposCutFeedDotsDefaultV042 / 2             // 12 dots
	escposCutFeedDotsTall      = escposCutFeedDotsTallV042 / 2                // 28 dots
)

type ticketLabels struct {
	connectionTest string
	guestOrder     string
	receipt        string
	preBill        string
	openTable      string // cold-open slip title (receipt_variant=open_table)
	tableNo        string
	guest          string
	items          string
	qty            string
	originalPrice  string
	feeDetails     string
	originalTotal  string
	subtotal       string
	amountDue      string
	orderTime      string
	printedBy      string
	printTime      string
	printedByVal   string
	orderedBy      string
	amountPaid     string
	station        string
	itemCountOne   string // station slip meta, right of guest count
	itemCountMany  string // fmt verb %d = total qty
	// pre-bill legal chrome (Consulta de Mesa) — print_locale; empty locale → pt
	notAnInvoice     string
	invoiceFillHint  string
	invoiceFillName  string
	invoiceFillNIF   string
	invoiceFillAddr  string
	thankYouVisit    string
}

func labelsFor(locale string) ticketLabels {
	switch locale {
	case "zh":
		return ticketLabels{
			connectionTest: "打印测试",
			guestOrder:     "出菜单",
			receipt:        "收据",
			preBill:        "预结账单",
			openTable:      "开台",
			tableNo:        "桌号",
			guest:          "人数",
			items:          "菜品",
			qty:            "数量",
			originalPrice:  "原价",
			feeDetails:     "费用明细",
			originalTotal:  "原价合计",
			subtotal:       "小计",
			amountDue:      "应付",
			orderTime:      "下单时间",
			printedBy:      "打印",
			printTime:      "打印时间",
			printedByVal:   "系统",
			orderedBy:      "下单方",
			amountPaid:     "实付",
			station:          "档口",
			itemCountOne:     "共1份",
			itemCountMany:    "共%d份",
			notAnInvoice:     "此单据不可作为发票使用",
			invoiceFillHint:  "请填写发票信息",
			invoiceFillName:  "姓名",
			invoiceFillNIF:   "税号",
			invoiceFillAddr:  "地址",
			thankYouVisit:    "谢谢光临",
		}
	case "en":
		return ticketLabels{
			connectionTest: "PRINT TEST",
			guestOrder:     "Guest Order",
			receipt:        "Receipt",
			preBill:        "Table Consultation",
			openTable:      "Open table",
			tableNo:        "Table No.",
			guest:          "Guest",
			items:          "Items",
			qty:            "Qty",
			originalPrice:  "Pri",
			feeDetails:     "Fee Details",
			originalTotal:  "Original price",
			subtotal:       "Subtotal",
			amountDue:      "Amount Due",
			orderTime:      "Order Time",
			printedBy:      "Printed By",
			printTime:      "Print Time",
			printedByVal:   "Customer/Merchant",
			orderedBy:      "Ordered By",
			amountPaid:     "Amount Paid",
			station:          "Station",
			itemCountOne:     "1 item",
			itemCountMany:    "%d items",
			notAnInvoice:     "THIS DOCUMENT IS NOT AN INVOICE",
			invoiceFillHint:  "FILL IN FOR INVOICE",
			invoiceFillName:  "Name",
			invoiceFillNIF:   "NIF",
			invoiceFillAddr:  "Address",
			thankYouVisit:    "THANK YOU FOR YOUR VISIT",
		}
	default: // pt (pt-PT semantics)
		return ticketLabels{
			connectionTest: "TESTE IMPRESSÃO",
			guestOrder:     "Pedido",
			receipt:        "Recibo",
			preBill:        "Consulta Mesa",
			openTable:      "Abrir mesa",
			tableNo:        "Mesa",
			guest:          "Conv.",
			items:          "Artigos",
			qty:            "Qtd",
			originalPrice:  "Preço",
			feeDetails:     "Detalhe taxas",
			originalTotal:  "Preço original",
			subtotal:       "Subtotal",
			amountDue:      "A pagar",
			orderTime:      "Hora pedido",
			printedBy:      "Impresso por",
			printTime:      "Hora impressão",
			printedByVal:   "Cliente/Estabelecimento",
			orderedBy:      "Pedido por",
			amountPaid:     "Valor pago",
			station:          "Estação",
			itemCountOne:     "1 artigo",
			itemCountMany:    "%d artigos",
			notAnInvoice:     "ESTE DOCUMENTO NÃO SERVE DE FATURA",
			invoiceFillHint:  "PARA A FATURA PREENCHER",
			invoiceFillName:  "NOME",
			invoiceFillNIF:   "NIF",
			invoiceFillAddr:  "MORADA",
			thankYouVisit:    "OBRIGADO PELA SUA VISITA",
		}
	}
}

type stationSlipOptions struct {
	ShowCategoryGroup bool `json:"show_category_group"`
}

type jobLine struct {
	ItemIndex           int     `json:"item_index"`
	ItemCode            string  `json:"item_code"`
	ItemName            string  `json:"item_name"`
	DisplayName         string  `json:"display_name"`
	Qty                 int     `json:"qty"`
	ShareQtyLabel       string  `json:"share_qty_label"`
	Note                string  `json:"note"`
	UnitPrice           float64 `json:"unit_price"`
	CategoryGroupSort   int     `json:"category_group_sort"`
	CategoryGroupHeader string  `json:"category_group_header"`
	// PrintNames — station_ticket multilang dish names in print order (no item_code).
	// docs/station-slip-print-names.zh.md; empty → single stationSlipItemLabel row.
	PrintNames []string `json:"print_names"`
}

// receiptDiscount — one named reduction on a bill (amount = positive euros it takes off).
type receiptDiscount struct {
	Label  string  `json:"label"`
	Amount float64 `json:"amount"`
}

type jobPayload struct {
	Locale               string              `json:"locale"`
	ConnectionTest       bool                `json:"connection_test"`
	RestaurantName       string              `json:"restaurant_name"`
	TableDisplayName     string              `json:"display_name"`
	TableID              string              `json:"table_id"`
	GuestCount           int                 `json:"guest_count"`
	AdultCount           int                 `json:"adult_count"` // open_table sole headcount
	ChildCount           int                 `json:"child_count"` // open_table sole headcount
	StationDisplayNamePt string              `json:"station_display_name_pt"`
	StationDisplayNameEn string              `json:"station_display_name_en"`
	StationDisplayNameZh string              `json:"station_display_name_zh"`
	StationSlipOptions   *stationSlipOptions `json:"station_slip_options"`
	HanBitmapFontPx      int                 `json:"han_bitmap_font_px"`
	Lines                []jobLine           `json:"lines"`
	Subtotal             float64             `json:"subtotal"`
	Discounts            []receiptDiscount   `json:"discounts"`
	AmountDue            float64             `json:"amount_due"`
	AmountPaid           float64             `json:"amount_paid"`
	PaymentMethod        string              `json:"payment_method"`
	OrderedBy            string              `json:"ordered_by"`
	OrderTime            string              `json:"order_time"`
	PrintTime            string              `json:"print_time"`
	// pre_bill | checkout_bill | split_payment | final | open_table (empty → final on order_receipt)
	ReceiptVariant string `json:"receipt_variant"`
	PayerName      string `json:"payer_name"`
}

func parseJobPayload(job printJob) jobPayload {
	var p jobPayload
	_ = json.Unmarshal(job.Payload, &p)
	p.Locale = normalizePrintLocale(p.Locale)
	return p
}

// formatTableNoLabel prints table labels from JSON (string or legacy numeric).
// Prefix and table id are space-separated (e.g. "Mesa 16A", "Table No. 01").
func formatTableNoLabel(lab ticketLabels, tableNo string) string {
	t := strings.TrimSpace(tableNo)
	if t == "" {
		return ""
	}
	if len(t) <= 2 {
		if n, err := strconv.Atoi(t); err == nil && strconv.Itoa(n) == t {
			return fmt.Sprintf("%s %02d", lab.tableNo, n)
		}
	}
	return fmt.Sprintf("%s %s", lab.tableNo, t)
}

func (p jobPayload) tableNoLabel(lab ticketLabels) string {
	return formatTableNoLabel(lab, p.TableDisplayName)
}

// receiptHeaderTitle — fixed title from printTicketLabels (payload.locale); dish lines keep menu names.
func receiptHeaderTitle(variant string, lab ticketLabels) string {
	if variant == "pre_bill" {
		if t := strings.TrimSpace(lab.preBill); t != "" {
			return t
		}
	}
	return lab.receipt
}

func (p jobPayload) stationName() string {
	switch p.Locale {
	case "zh":
		if s := strings.TrimSpace(p.StationDisplayNameZh); s != "" {
			return s
		}
	case "en":
		if s := strings.TrimSpace(p.StationDisplayNameEn); s != "" {
			return s
		}
	}
	if s := strings.TrimSpace(p.StationDisplayNamePt); s != "" {
		return s
	}
	return strings.TrimSpace(p.StationDisplayNameEn)
}

func (p jobPayload) venueName() string {
	if s := strings.TrimSpace(p.RestaurantName); s != "" {
		return s
	}
	return "restaurant"
}

// stationSlipShowCategoryGroup — 唯一写法：出品联是否打印大类行，只读这里。
func (p jobPayload) stationSlipShowCategoryGroup() bool {
	return p.StationSlipOptions != nil && p.StationSlipOptions.ShowCategoryGroup
}

type escposWriter struct {
	prefix          []byte
	content         bytes.Buffer
	textMode        escposTextMode
	printLocale     string
	hanFontPx       int
	// stationFirstName2x2 — station_ticket print_names[0] at Font A 2×2 (else 1×2). From agent config.
	stationFirstName2x2 bool
	// stationNameOneLine / stationNoteOneLine — agent config; gate via stationSlipKeepLines only.
	stationNameOneLine bool
	stationNoteOneLine bool
	// buzzerMode — print_buzzer from agent config (printer_buzzer.go), read once per ticket.
	buzzerMode         string
	hadDoubleHeight    bool
	alignMode          byte
	boldOn             bool
	underlineOn        bool
	doubleW            bool
	doubleH            bool
	lastTextBitmap     bool
}

func writeMarginLines(b *bytes.Buffer, lines int) {
	for i := 0; i < lines; i++ {
		b.WriteByte('\n')
	}
}

func cutFeedDots(hadDoubleHeight bool) byte {
	if hadDoubleHeight {
		return escposCutFeedDotsTall
	}
	return escposCutFeedDotsDefault
}

func newEscpos() *escposWriter {
	w := &escposWriter{textMode: escposTextLatin, hanFontPx: bitmapTextDefaultFontPx, buzzerMode: printBuzzerFromConfig()}
	w.init()
	return w
}

func newEscposForTicket(p jobPayload) *escposWriter {
	w := newEscpos()
	w.printLocale = normalizePrintLocale(p.Locale)
	w.hanFontPx = hanBitmapFontPxFromConfig()
	w.applyTextMode(textModeForThermal())
	return w
}

func newEscposForStationTicket(p jobPayload) *escposWriter {
	w := newEscposForTicket(p)
	w.stationFirstName2x2 = stationPtNameSizeIs2x2(stationPtNameSizeFromConfig())
	w.stationNameOneLine = stationNameOneLineFromConfig()
	w.stationNoteOneLine = stationNoteOneLineFromConfig()
	return w
}

func (w *escposWriter) init() { w.prefix = append(w.prefix, 0x1B, 0x40) }

func (w *escposWriter) applyTextMode(mode escposTextMode) {
	w.textMode = mode
	switch mode {
	case escposTextUTF8:
		w.enableUTF8()
	default:
		w.enableLatin()
	}
}

// enableLatin selects WPC1252 for text_encoding=latin escape hatch / ASCII Font A lines.
func (w *escposWriter) enableLatin() {
	w.prefix = append(w.prefix, escposenc.SelectCodeTable(escposenc.CodeTableWPC1252)...)
}

func (w *escposWriter) enableUTF8() {
	w.prefix = append(w.prefix, 0x1B, 0x39, 0x01)
}

func (w *escposWriter) align(mode byte) {
	w.alignMode = mode
	w.content.Write([]byte{0x1B, 0x61, mode})
}

func (w *escposWriter) bold(on bool) {
	n := byte(0)
	if on {
		n = 1
	}
	w.boldOn = on
	w.content.Write([]byte{0x1B, 0x45, n})
}

func (w *escposWriter) underline(on bool) {
	n := byte(0)
	if on {
		n = 1
	}
	w.underlineOn = on
	w.content.Write([]byte{0x1B, 0x2D, n})
}

func (w *escposWriter) size(doubleW, doubleH bool) {
	if doubleH {
		w.hadDoubleHeight = true
	}
	n := byte(0)
	if doubleH {
		n |= 0x01
	}
	if doubleW {
		n |= 0x10
	}
	w.doubleW = doubleW
	w.doubleH = doubleH
	w.content.Write([]byte{0x1D, 0x21, n})
}

func (w *escposWriter) text(s string) {
	if w.textMode == escposTextUTF8 {
		w.content.Write([]byte(s))
		w.lastTextBitmap = false
		return
	}
	// docs/fiscal-thermal-text-encoding.zh.md §3: auto (bitmap) rasters every NeedsRaster line;
	// han_firmware splits per line.
	raster := w.textMode == escposTextBitmap && escposenc.NeedsRaster(s)
	if w.textMode == escposTextHanFirmware {
		switch escposenc.LinePathFor(s) {
		case escposenc.PathHanFirmware:
			// Underline stays ESC - (Font A); never FS ! on Han — that clears GS ! height on store printers.
			w.content.Write(escposenc.HanFirmwareLine(s, escposenc.FontASize(w.doubleW, w.doubleH)))
			w.lastTextBitmap = false
			return
		case escposenc.PathRaster:
			raster = true
		}
	}
	if raster {
		w.writeRasterOr(escposBitmapText(s, bitmapTextStyle{
			Align:     w.alignMode,
			Bold:      w.boldOn,
			Underline: w.underlineOn,
			DoubleW:   w.doubleW,
			DoubleH:   w.doubleH,
		}, w.hanFontPx), s)
		return
	}
	w.content.Write(encodeWindows1252(s))
	w.lastTextBitmap = false
}

// writeRasterOr writes one GS v 0 row, or — when rendering failed — the text in printer Font A
// with runes beyond WPC1252 as '?' plus LF. Never drops the line. Either way the row is closed,
// so the caller's lf() is a no-op.
func (w *escposWriter) writeRasterOr(raster []byte, fallback string) {
	w.lastTextBitmap = true
	if len(raster) > 0 {
		w.content.Write(raster)
		return
	}
	log.Printf("thermal bitmap render failed; printing Font A fallback: %q", fallback)
	w.content.Write(escposenc.Windows1252Placeholder(fallback))
	w.content.WriteByte('\n')
}

// hanSizeRole — the canvas role matching the current GS ! size (sole source: w.size).
func (w *escposWriter) hanSizeRole() hanFontRole {
	switch {
	case w.doubleW:
		return hanFontLarge
	case w.doubleH:
		return hanFontBody
	default:
		return hanFontSmall
	}
}

func (w *escposWriter) lf() {
	if w.lastTextBitmap {
		w.lastTextBitmap = false
		return
	}
	w.content.WriteByte('\n')
}

func (w *escposWriter) writeResetPrintMode(out *bytes.Buffer) {
	out.Write([]byte{0x1B, 0x61, 0})
	out.Write([]byte{0x1D, 0x21, 0})
	out.Write([]byte{0x1B, 0x45, 0})
	out.Write([]byte{0x1B, 0x2D, 0})
	out.Write([]byte{0x1B, 0x32}) // ESC 2 — default line spacing
}

// finish assembles init + top pad + body + bottom pad (+ cut feed and print_buzzer when cut is true).
func (w *escposWriter) finish(cut bool) []byte {
	var out bytes.Buffer
	out.Write(w.prefix)
	writeMarginLines(&out, escposTopMarginLines)
	out.Write(w.content.Bytes())
	if cut {
		w.writeResetPrintMode(&out)
		writeMarginLines(&out, escposBottomMarginLines)
		out.Write([]byte{0x1D, 0x56, 0x42, cutFeedDots(w.hadDoubleHeight)})
		out.Write(printBuzzerBytes(w.buzzerMode))
	}
	return out.Bytes()
}
func (w *escposWriter) separator(ch rune) {
	w.align(0)
	w.size(false, false)
	w.bold(false)
	line := strings.Repeat(string(ch), escposWidth)
	w.text(line)
	w.lf()
}

const (
	escposColItems = 25 // leaves 9 for Qty (A999-C999) and 14 for price column
	escposColQty   = 9
	escposColPrice = escposWidth - escposColItems - escposColQty
)

func padField(s string, width int, alignRight bool) string {
	s = truncateDisplay(s, width)
	gap := width - displayWidth(s)
	if gap < 0 {
		gap = 0
	}
	if alignRight {
		return strings.Repeat(" ", gap) + s
	}
	return s + strings.Repeat(" ", gap)
}

func padFieldCenter(s string, width int) string {
	s = truncateDisplay(s, width)
	gap := width - displayWidth(s)
	if gap <= 0 {
		return s
	}
	left := gap / 2
	return strings.Repeat(" ", left) + s + strings.Repeat(" ", gap-left)
}

func padFieldRight(s string, width int) string {
	s = truncateDisplay(s, width)
	gap := width - displayWidth(s)
	if gap <= 0 {
		return s
	}
	return strings.Repeat(" ", gap) + s
}

func escposThreeColLine(left, mid, right string) string {
	return padField(left, escposColItems, false) +
		padFieldCenter(mid, escposColQty) +
		padField(right, escposColPrice, true)
}

func (w *escposWriter) rightLine(s string, bold bool) {
	w.align(2)
	w.size(false, false)
	w.bold(bold)
	w.text(s)
	w.lf()
	w.bold(false)
	w.align(0)
}

func (w *escposWriter) writeReceiptMenuBodyLine(left, mid, right string, bold bool) {
	if w.textMode == escposTextBitmap && (escposenc.NeedsRaster(left) || escposenc.NeedsRaster(mid) || escposenc.NeedsRaster(right)) {
		w.writeRasterOr(escposHanReceiptRow(left, mid, right, w.hanFontPx, hanFontBody, bitmapTextStyle{
			Align: w.alignMode,
			Bold:  bold,
		}), escposThreeColLine(left, mid, right))
		w.lf()
		return
	}
	if bold {
		w.writeBody1x2Bold()
	} else {
		w.writeBody1x2()
	}
	w.text(escposThreeColLine(left, mid, right))
	w.lf()
}

func (w *escposWriter) writeReceiptPadLine(left, right string) {
	if w.textMode == escposTextBitmap && (escposenc.NeedsRaster(left) || escposenc.NeedsRaster(right)) {
		w.writeRasterOr(escposHanPadRow(left, right, w.hanFontPx, w.hanSizeRole(), bitmapTextStyle{
			Align: w.alignMode,
			Bold:  w.boldOn,
		}), escposPadLine(left, right, escposWidth))
		w.lf()
		return
	}
	w.text(escposPadLine(left, right, escposWidth))
	w.lf()
}

// receiptLabelRows splits a label so that every row leaves room for value on the right, both in
// Font A columns and, where Han is a raster, at the store's Han size.
func (w *escposWriter) receiptLabelRows(label, value string) []string {
	pieces := []string{label}
	if w.textMode == escposTextBitmap && escposenc.NeedsRaster(label) {
		fontPx := hanFontPxForRole(w.hanFontPx, w.hanSizeRole())
		maxPx := bitmapTextMaxWidthPx - measureHanTextWidth(value, fontPx, w.boldOn) - escposDisplayColToPx(1)
		pieces = wrapHanTextByPx(label, maxPx, fontPx, w.boldOn)
	}
	var rows []string
	for _, piece := range pieces {
		rows = append(rows, wrapDisplayWords(piece, escposWidth-displayWidth(value)-1)...)
	}
	if len(rows) == 0 {
		return []string{""}
	}
	return rows
}

// writeReceiptDiscountLine — label left, "-amount" right; a long label continues on the next rows.
func (w *escposWriter) writeReceiptDiscountLine(d receiptDiscount) {
	amount := "-" + formatMoney(d.Amount)
	rows := w.receiptLabelRows(d.Label, amount)
	w.writeReceiptPadLine(rows[0], amount)
	for _, row := range rows[1:] {
		w.text(row)
		w.lf()
	}
}

func (w *escposWriter) writeReceiptAmountDueLine(s string) {
	w.align(2)
	w.writeBody1x2Bold()
	w.text(s)
	w.lf()
	w.writeBody1x1()
	w.align(0)
}

func escposPadLine(left, right string, width int) string {
	left = truncateDisplay(left, width-2)
	right = truncateDisplay(right, width-2)
	gap := width - displayWidth(left) - displayWidth(right)
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + right
}

// writeBody1x1 — Font A normal (receipt fee/footer; station slip footer).
func (w *escposWriter) writeBody1x1() {
	w.size(false, false)
	w.bold(false)
	w.underline(false)
}

// writeBody1x2 — Font A double height (station slip menu body).
func (w *escposWriter) writeBody1x2() {
	w.size(false, true)
	w.bold(false)
	w.underline(false)
}

// writeBody1x2Bold — receipt column header and amount due (Font A 1×2 bold).
func (w *escposWriter) writeBody1x2Bold() {
	w.size(false, true)
	w.bold(true)
	w.underline(false)
}

// writeMasthead2x2Bold — ticket title and table number emphasis only.
func (w *escposWriter) writeMasthead2x2Bold() {
	w.size(true, true)
	w.bold(true)
}

func ticketBrandingWord(locale string) string {
	if printLocaleIsZh(locale) {
		return "餐厅"
	}
	return "restaurant"
}

func (w *escposWriter) writeTicketBranding() {
	w.align(0)
	w.writeBody1x1()
	w.text(ticketBrandingWord(w.printLocale))
	w.lf()
}

func (w *escposWriter) writeTicketMasthead(title string) {
	w.writeTicketBranding()
	w.align(1)
	w.writeMasthead2x2Bold()
	w.text(title)
	w.lf()
	w.separator('-')
}

// writeTableContext prints table no. (2×2 bold) and optional meta lines at body size.
func (w *escposWriter) writeTableContext(p jobPayload, lab ticketLabels, tableCentered bool, metaLines ...string) {
	if tableCentered {
		w.align(1)
	} else {
		w.align(0)
	}
	w.writeMasthead2x2Bold()
	if line := p.tableNoLabel(lab); line != "" {
		w.text(line)
		w.lf()
	}
	w.writeBody1x1()
	w.align(0)
	for _, line := range metaLines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		w.text(line)
		w.lf()
	}
}

func sortStationMenuLines(lines []jobLine) []jobLine {
	out := append([]jobLine(nil), lines...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.CategoryGroupSort != b.CategoryGroupSort {
			return a.CategoryGroupSort < b.CategoryGroupSort
		}
		return a.ItemIndex < b.ItemIndex
	})
	return out
}


func formatItemLabel(idx int, name string) string {
	name = strings.TrimSpace(name)
	if idx > 0 {
		return fmt.Sprintf("%03d-%s", idx, name)
	}
	return name
}

func formatMoney(v float64) string {
	return fmt.Sprintf("%.2f", v)
}

type receiptLineFields struct {
	label     string
	qtyCol    string
	priceCol  string
	lineTotal float64
	hasPrice  bool
}

func receiptLineFieldsFrom(ln jobLine) receiptLineFields {
	qty := ln.Qty
	if qty <= 0 {
		qty = 1
	}
	label := strings.TrimSpace(ln.DisplayName)
	lineTotal := ln.UnitPrice * float64(qty)
	qtyCol := fmt.Sprintf("%d", qty)
	if shareLabel := strings.TrimSpace(ln.ShareQtyLabel); shareLabel != "" {
		qtyCol = shareLabel
		lineTotal = ln.UnitPrice
	}
	priceCol := ""
	hasPrice := false
	if ln.UnitPrice > 0 {
		hasPrice = true
		priceCol = formatMoney(lineTotal)
	}
	return receiptLineFields{
		label:     label,
		qtyCol:    qtyCol,
		priceCol:  priceCol,
		lineTotal: lineTotal,
		hasPrice:  hasPrice,
	}
}

func (w *escposWriter) writeReceiptMenuLines(lines []jobLine, lab ticketLabels) (sum float64, hasPrice bool) {
	w.writeReceiptMenuBodyLine(lab.items, lab.qty, lab.originalPrice, true)
	for _, ln := range lines {
		fields := receiptLineFieldsFrom(ln)
		if fields.hasPrice {
			hasPrice = true
			sum += fields.lineTotal
		}
		w.writeReceiptMenuBodyLine(fields.label, fields.qtyCol, fields.priceCol, false)
	}
	w.writeBody1x1()
	return sum, hasPrice
}

func nowLocal() string {
	return time.Now().Format("2006-01-02 15:04")
}

func escposFromJob(job printJob) []byte {
	p := parseJobPayload(job)
	lab := printTicketLabels(p.Locale)
	// payload 0 = key missing (falls back to the default); used = what the Han raster renders at.
	log.Printf("print job %s (%s): han_bitmap_font_px payload=%d used=%d (agent config)",
		job.ID, job.Type, p.HanBitmapFontPx, hanBitmapFontPxFromConfig())

	switch job.Type {
	case "station_ticket":
		return buildStationTicket(p)
	case "order_receipt":
		if p.ConnectionTest {
			return buildConnectionTest(p, lab)
		}
		variant := strings.TrimSpace(p.ReceiptVariant)
		if variant == "" {
			variant = "final"
		}
		if variant == "open_table" {
			return buildOpenTableSlip(p)
		}
		withPayment := variant == "final" || variant == "split_payment"
		return buildOrderReceipt(p, printTicketLabels(p.Locale), withPayment, variant)
	case "pre_bill":
		p.ReceiptVariant = "pre_bill"
		return buildOrderReceipt(p, printTicketLabels(p.Locale), false, "pre_bill")
	default:
		return buildStationTicket(p)
	}
}

// buildOpenTableSlip — cold-open headcount notice only (adult/child).
// No dish lines, no portion/"共N份" count, no amount due. Does not share station menu body.
func buildOpenTableSlip(p jobPayload) []byte {
	lab := printTicketLabels(p.Locale)
	w := newEscposForStationTicket(p)
	title := strings.TrimSpace(lab.openTable)
	if title == "" {
		title = "Open table"
	}

	w.align(1)
	w.writeBody1x1()
	w.text(ticketBrandingWord(w.printLocale))
	w.lf()
	w.writeStationHeading2x2(title)
	w.text(title)
	w.lf()
	w.separator('=')

	w.writeStationTableLine(p.tableNoLabel(lab), stationSlipClock(stationSlipOrderAt(p)))

	adults := p.AdultCount
	if adults < 0 {
		adults = 0
	}
	children := p.ChildCount
	if children < 0 {
		children = 0
	}
	// Fixed A/C abbreviations (locale-independent) for kitchen glanceability at 2×2.
	headcount := fmt.Sprintf("A:%d  C:%d", adults, children)
	w.writeStationHeading2x2(headcount)
	w.align(1)
	w.text(headcount)
	w.lf()
	w.separator('=')

	w.writeStationSlipFooter(p, lab)
	return w.finish(true)
}

// buildStationTicket — internal station slip; fixed chrome from printTicketLabels(payload.locale).
func buildStationTicket(p jobPayload) []byte {
	lab := printTicketLabels(p.Locale)
	w := newEscposForStationTicket(p)
	w.writeStationSlipHeader(p, lab, lab.guestOrder)
	w.writeStationMenuLines(p, p.Lines)
	w.writeStationSlipFooter(p, lab)
	return w.finish(true)
}

// buildOrderReceipt — checkout / pre-bill / split-payment / final; chrome from printTicketLabels.
func buildOrderReceipt(p jobPayload, lab ticketLabels, withPayment bool, variant string) []byte {
	w := newEscposForTicket(p)
	isSplit := variant == "split_payment"
	payer := formatSplitPayerForReceipt(p.PayerName)

	w.writeTicketMasthead(receiptHeaderTitle(variant, lab))
	var meta []string
	if isSplit && payer != "" {
		meta = append(meta, fmt.Sprintf("%s:%s", lab.guest, payer))
	} else if p.GuestCount > 0 {
		meta = append(meta, fmt.Sprintf("%s:%d", lab.guest, p.GuestCount))
	}
	w.writeTableContext(p, lab, true, meta...)
	w.separator('-')

	var original float64
	hasPrice := false
	if len(p.Lines) > 0 {
		original, hasPrice = w.writeReceiptMenuLines(p.Lines, lab)
		w.separator('-')
	}

	if p.Subtotal > 0 {
		original = p.Subtotal
		hasPrice = true
	}
	due := original
	if p.AmountDue > 0 {
		due = p.AmountDue
		hasPrice = true
	}
	// A reduction without a line of its own (staff %) prints as the net price only.
	if len(p.Discounts) == 0 {
		original = due
	}
	if hasPrice && len(p.Lines) == 0 {
		w.separator('-')
	}
	if hasPrice {
		if !isSplit {
			w.text(lab.feeDetails)
			w.lf()
			w.writeReceiptPadLine(lab.originalTotal, formatMoney(original))
			w.writeReceiptPadLine(lab.subtotal, formatMoney(original))
			for _, d := range p.Discounts {
				w.writeReceiptDiscountLine(d)
			}
		}
		w.writeReceiptAmountDueLine(lab.amountDue + ":" + formatMoney(due))
		if withPayment {
			paid := due
			if p.AmountPaid > 0 {
				paid = p.AmountPaid
			}
			w.rightLine(lab.amountPaid+":"+formatMoney(paid), true)
			method := strings.TrimSpace(p.PaymentMethod)
			if method == "" {
				method = "Cash"
			}
			w.rightLine("-"+method+" Payment:"+formatMoney(paid), false)
		}
		if isSplit {
			w.separator('-')
		}
	}

	w.separator('-')

	orderedByVal := strings.TrimSpace(p.OrderedBy)
	if orderedByVal == "" {
		orderedByVal = lab.printedByVal
	}
	orderAt := strings.TrimSpace(p.OrderTime)
	if orderAt == "" {
		orderAt = nowLocal()
	}
	printAt := strings.TrimSpace(p.PrintTime)
	if printAt == "" {
		printAt = nowLocal()
	}
	w.text(fmt.Sprintf("%s:%s", lab.orderedBy, orderedByVal))
	w.lf()
	w.text(fmt.Sprintf("%s:%s", lab.orderTime, orderAt))
	w.lf()
	w.text(fmt.Sprintf("%s:%s", lab.printedBy, ticketBrandingWord(w.printLocale)))
	w.lf()
	w.text(fmt.Sprintf("%s:%s", lab.printTime, printAt))
	w.lf()

	if variant == "pre_bill" {
		writePreBillLegalBlock(w, lab)
	}

	return w.finish(true)
}

// writePreBillLegalBlock — ONLY Consulta de Mesa / pre_bill footer (not-an-invoice + NIF fill-in).
func writePreBillLegalBlock(w *escposWriter, lab ticketLabels) {
	w.separator('-')
	w.align(1)
	w.bold(true)
	w.writeBody1x1()
	for _, line := range wrapDisplay(lab.notAnInvoice, escposWidth) {
		w.text(line)
		w.lf()
	}
	w.bold(false)
	w.lf()
	w.text(lab.invoiceFillHint)
	w.lf()
	w.align(0)
	w.writePreBillFillField(lab.invoiceFillName)
	w.writePreBillFillField(lab.invoiceFillNIF)
	w.writePreBillFillField(lab.invoiceFillAddr)
	w.lf()
	w.align(1)
	w.text(lab.thankYouVisit)
	w.lf()
	w.align(0)
}

func (w *escposWriter) writePreBillFillField(label string) {
	w.text(preBillFillLine(label, escposWidth))
	w.lf()
}

// preBillFillLine — ONLY Consulta de Mesa blank (Nome / NIF / Morada): "LABEL: ________".
func preBillFillLine(label string, width int) string {
	prefix := strings.TrimRight(strings.TrimSpace(label), ":") + ": "
	n := width - displayWidth(prefix)
	if n < 4 {
		n = 4
	}
	return prefix + strings.Repeat("_", n)
}

func buildConnectionTest(p jobPayload, lab ticketLabels) []byte {
	w := newEscposForTicket(p)
	w.align(1)
	w.bold(true)
	w.size(true, true)
	w.text(lab.connectionTest)
	w.size(false, false)
	w.bold(false)
	w.lf()
	w.separator('-')
	w.align(0)
	w.text(p.venueName())
	w.lf()
	w.text(nowLocal())
	w.lf()
	return w.finish(true)
}

// buildCodePageProbe — ONLY code-page self-test slip, Latin + Chinese (docs/fiscal-thermal-text-encoding.zh.md §5).
// Chrome is ASCII on purpose; the reference row is a firmware-independent bitmap.
func buildCodePageProbe(venue string) []byte {
	w := newEscpos()
	w.applyTextMode(escposTextLatin)
	w.align(1)
	w.bold(true)
	w.text("CODE PAGE TEST")
	w.bold(false)
	w.lf()
	w.align(0)
	w.text(venue)
	w.lf()
	w.text(nowLocal())
	w.lf()
	w.separator('-')
	for _, sec := range []struct {
		title, sample, ask string
		rows               []byte
		withBitmapRef      bool
	}{
		{"Reference (image):", escposenc.CodePageProbeSample, "Which row matches the reference?", escposenc.CodePageProbeRows(), true},
		{"Chinese reference (image):", escposenc.HanProbeSample, "Which row matches the reference?", escposenc.HanProbeRows(), true},
		{"SIZE 1x2 + MIX (PT vs ZH B):", "", "Which ZH row is as tall as PT 1x2? MIX rows: PT and ZH same height?", escposenc.SizeProbeRows(), false},
	} {
		w.text(sec.title)
		w.lf()
		if sec.withBitmapRef {
			w.content.Write(escposBitmapText(sec.sample, bitmapTextStyle{}, w.hanFontPx))
			w.lastTextBitmap = true
			w.lf()
		}
		w.text(sec.ask)
		w.lf()
		w.content.Write(sec.rows)
		w.separator('-')
	}
	w.writeBitmapSizeProbe()
	return w.finish(true)
}

// bitmapSizeProbeBasePx — han_bitmap_font_px candidates printed on the self-test.
var bitmapSizeProbeBasePx = []int{22, 24}

// bitmapSizeProbeLines — Latin dish + Han note (only the note rasters) and a Han dish (canvas row).
var bitmapSizeProbeLines = []jobLine{
	{ItemCode: "902", ItemName: "Café Cheio", Qty: 3, Note: "三分糖"},
	{ItemCode: "015", ItemName: "宫保鸡丁", Qty: 1},
}

// writeBitmapSizeProbe — the real station menu path (writeStationMenuLines, bitmap mode) at a few
// han_bitmap_font_px, under a Font A reference row: does the Han raster match Font A size?
func (w *escposWriter) writeBitmapSizeProbe() {
	w.writeBody1x1()
	w.text("BITMAP SIZE (vs REF Font A):")
	w.lf()
	w.text("Which px block matches REF size?")
	w.lf()
	w.text("REF Font A")
	w.lf()
	w.writeStationItem(stationSlipQtyCodeLead(3, "902"), []string{"Café Cheio"}, "")

	savedMode, savedPx := w.textMode, w.hanFontPx
	w.textMode = escposTextBitmap
	for _, px := range bitmapSizeProbeBasePx {
		w.writeBody1x1()
		w.text(fmt.Sprintf("px=%d", px))
		w.lf()
		w.hanFontPx = px
		w.writeStationMenuLines(jobPayload{}, bitmapSizeProbeLines)
	}
	w.textMode, w.hanFontPx = savedMode, savedPx
	w.writeBody1x1()
	w.separator('-')
}
