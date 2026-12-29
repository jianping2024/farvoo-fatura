package saft

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"farvoo-fiscal-agent/internal/escposenc"
	"farvoo-fiscal-agent/internal/fiscal/compliance"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/ptnif"
	"farvoo-fiscal-agent/internal/fiscal/software"
	"farvoo-fiscal-agent/internal/fiscal/store"

	"github.com/shopspring/decimal"
)

const auditNS = "urn:OECD:StandardAuditFile-Tax:PT_1.04_01"

// BuildInput is input for the ONLY SAF-T XML builder. StartDate/EndDate (YYYY-MM-DD, one
// fiscal year) bound the period; CreatedDate is the day the file is produced (Header 1.12).
type BuildInput struct {
	Taxpayer    *store.TaxpayerSettings
	StartDate   string
	EndDate     string
	CreatedDate string
	Invoices    []store.SAFTInvoice
	Payments    []store.SAFTPayment         // RG receipts → Payments table
	WorkDocs    []store.SAFTWorkingDocument // PF, CM → WorkingDocuments
	Movements   []store.SAFTStockMovement   // GR/GT → MovementOfGoods
}

// BuildResult is SAF-T XML output and validation outcome.
type BuildResult struct {
	XMLBytes         []byte
	ValidationStatus string
	ValidationErrors []string
	TotalNet         string
	TotalTax         string
	TotalGross       string
	TotalCredit      string
	TotalDebit       string
}

// Build generates SAF-T(PT) 1.04_01 XML in Windows-1252 (no BOM).
func Build(in BuildInput) (*BuildResult, error) {
	if in.Taxpayer == nil {
		return nil, fmt.Errorf("saft: taxpayer required")
	}
	if len(in.StartDate) < 4 || len(in.EndDate) < 4 || in.StartDate[:4] != in.EndDate[:4] || in.StartDate > in.EndDate {
		return nil, fmt.Errorf("saft: period %s..%s must be ordered dates within one fiscal year", in.StartDate, in.EndDate)
	}
	var valErrs []string

	totalNet := decimal.Zero
	totalTax := decimal.Zero
	totalGross := decimal.Zero
	totalCredit := decimal.Zero
	totalDebit := decimal.Zero

	customers := map[string]customerEntry{}
	// Each product once, as on its latest sale in the period: a credit or debit note repeats what the
	// original invoice said, so it only counts for a product with no sale here.
	products := map[string]store.SAFTLine{}
	productFrom := map[string]string{}
	taxes := map[taxKey]struct{}{}

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="Windows-1252"?>`)
	b.WriteString(`<AuditFile xmlns="` + auditNS + `">`)
	writeHeader(&b, in)

	b.WriteString(`<MasterFiles>`)
	collectLine := func(docNo, docType, entryDate string, ln store.SAFTLine) {
		if utf8.RuneCountInString(strings.TrimSpace(ln.ProductDescription)) < domain.SAFTMinProductDesc {
			valErrs = append(valErrs, fmt.Sprintf("%s line %d: ProductDescription needs at least %d characters", docNo, ln.LineNumber, domain.SAFTMinProductDesc))
		}
		from := "1" + entryDate
		if docType == "NC" || docType == "ND" {
			from = "0" + entryDate
		}
		if from >= productFrom[ln.ProductCode] {
			products[ln.ProductCode], productFrom[ln.ProductCode] = ln, from
		}
		taxes[taxKeyFromLine(ln)] = struct{}{}
		if isZeroRate(ln.VATRate) && (strings.TrimSpace(ln.TaxExemptionReason) == "" || strings.TrimSpace(ln.TaxExemptionCode) == "") {
			valErrs = append(valErrs, fmt.Sprintf("%s line %d: 0%% VAT requires TaxExemptionReason and TaxExemptionCode", docNo, ln.LineNumber))
		}
	}
	for _, mov := range in.Movements {
		addCustomer(customers, saftCustomer(mov.Customer))
		for _, ln := range mov.Lines {
			collectLine(mov.DocumentNumber, mov.MovementType, mov.SystemEntryDate, ln)
		}
	}
	for _, inv := range in.Invoices {
		addCustomer(customers, saftCustomer(inv.Customer))
		for _, ln := range inv.Lines {
			collectLine(inv.InvoiceNo, inv.DocumentType, inv.SystemEntryDate, ln)
			if inv.Status == "A" {
				continue // Portaria 302/2016 4.1.2–4.1.3: annulled documents are listed, not summed
			}
			n, _ := compliance.ParseDecimal(ln.LineNet)
			if lineIsDebit(inv.DocumentType) {
				totalDebit = totalDebit.Add(n)
			} else {
				totalCredit = totalCredit.Add(n)
			}
		}
		if inv.Status == "A" {
			continue
		}
		g, _ := compliance.ParseDecimal(inv.GrossTotal)
		n, _ := compliance.ParseDecimal(inv.NetTotal)
		t, _ := compliance.ParseDecimal(inv.TaxPayable)
		if lineIsDebit(inv.DocumentType) {
			totalNet = totalNet.Sub(n)
			totalTax = totalTax.Sub(t)
			totalGross = totalGross.Sub(g)
		} else {
			totalNet = totalNet.Add(n)
			totalTax = totalTax.Add(t)
			totalGross = totalGross.Add(g)
		}
	}
	for _, pay := range in.Payments {
		addCustomer(customers, saftCustomer(pay.Customer))
	}
	for _, wd := range in.WorkDocs {
		addCustomer(customers, saftCustomer(wd.Customer))
		for _, ln := range wd.Lines {
			collectLine(wd.DocumentNumber, wd.WorkType, wd.SystemEntryDate, ln)
		}
	}
	writeMasterFiles(&b, customers, products, taxes)
	b.WriteString(`</MasterFiles>`)

	b.WriteString(`<SourceDocuments>`)
	b.WriteString(`<SalesInvoices>`)
	fmt.Fprintf(&b, `<NumberOfEntries>%d</NumberOfEntries>`, len(in.Invoices))
	fmt.Fprintf(&b, `<TotalDebit>%s</TotalDebit>`, compliance.Money2(totalDebit))
	fmt.Fprintf(&b, `<TotalCredit>%s</TotalCredit>`, compliance.Money2(totalCredit))
	for _, inv := range in.Invoices {
		writeInvoice(&b, inv)
	}
	b.WriteString(`</SalesInvoices>`)
	// XSD order: SalesInvoices, MovementOfGoods, WorkingDocuments, Payments.
	writeMovementOfGoods(&b, in.Movements)
	writeWorkingDocuments(&b, in.WorkDocs)
	writePayments(&b, in.Payments)
	b.WriteString(`</SourceDocuments>`)
	b.WriteString(`</AuditFile>`)

	xmlUTF8 := b.String()
	valErrs = append(valErrs, encodingErrors(xmlUTF8)...)
	xmlBytes := escposenc.Windows1252(xmlUTF8)
	status := "VALID"
	if len(valErrs) > 0 {
		status = "INVALID"
	}
	return &BuildResult{
		XMLBytes:         xmlBytes,
		ValidationStatus: status,
		ValidationErrors: valErrs,
		TotalNet:         compliance.Money2(totalNet),
		TotalTax:         compliance.Money2(totalTax),
		TotalGross:       compliance.Money2(totalGross),
		TotalCredit:      compliance.Money2(totalCredit),
		TotalDebit:       compliance.Money2(totalDebit),
	}, nil
}

type taxKey struct {
	TaxType          string
	TaxCountryRegion string
	TaxCode          string
	VATRate          string
}

func taxKeyFromLine(ln store.SAFTLine) taxKey {
	return taxKey{ln.TaxType, ln.TaxCountryRegion, ln.TaxCode, ln.VATRate}
}

// lineIsDebit is the ONLY rule for which side a source-document line amount goes on
// (Portaria 302/2016 4.1.4.20.6/7): credit notes reverse revenue (DebitAmount); invoices,
// debit notes, pro-formas and movements credit it (CreditAmount).
func lineIsDebit(docType string) bool { return docType == "NC" }

// writeLineAmount writes the line amount: net of VAT, after discounts (we have none).
func writeLineAmount(b *strings.Builder, docType string, ln store.SAFTLine) {
	if lineIsDebit(docType) {
		writeElem(b, "DebitAmount", ln.LineNet)
	} else {
		writeElem(b, "CreditAmount", ln.LineNet)
	}
}

// writeLineTax writes Tax, the exemption pair the XSD requires when TaxPercentage is 0, and
// the line discount: the closing elements of every sales, working and movement line.
func writeLineTax(b *strings.Builder, ln store.SAFTLine) {
	b.WriteString(`<Tax>`)
	writeElem(b, "TaxType", ln.TaxType)
	writeElem(b, "TaxCountryRegion", ln.TaxCountryRegion)
	writeElem(b, "TaxCode", ln.TaxCode)
	writeElem(b, "TaxPercentage", vatRatePercent(ln.VATRate))
	b.WriteString(`</Tax>`)
	if isZeroRate(ln.VATRate) {
		writeElem(b, "TaxExemptionReason", ln.TaxExemptionReason)
		writeElem(b, "TaxExemptionCode", ln.TaxExemptionCode)
	}
	if s := settlementAmount(ln); s != "" {
		writeElem(b, "SettlementAmount", s)
	}
}

// settlementAmount is the ONLY decision on SettlementAmount: the line discount without VAT, like
// the other line amounts, so line amount + SettlementAmount = list price without VAT. Omitted when
// the line has no discount, or one that is below a cent without VAT. Portaria 302/2016 4.1.4.19.18
// does not say with or without VAT; see docs/fiscal-m5-saft.zh.md.
func settlementAmount(ln store.SAFTLine) string {
	discount, err := compliance.ParseDecimal(ln.DiscountAmount)
	if err != nil || !discount.IsPositive() {
		return ""
	}
	paid, err := compliance.ParseDecimal(ln.LineGross)
	if err != nil {
		return ""
	}
	paidNet, err := compliance.ParseDecimal(ln.LineNet)
	if err != nil {
		return ""
	}
	list, err := compliance.LineFromPaid(decimal.NewFromInt(1), paid.Add(discount), decimal.Zero, ln.VATRate)
	if err != nil {
		return ""
	}
	net := list.Net.Sub(paidNet)
	if !net.IsPositive() {
		return ""
	}
	return compliance.Money2(net)
}

func isZeroRate(vatRate string) bool {
	d, err := compliance.ParseDecimal(vatRate)
	return err == nil && d.IsZero()
}

func writeHeader(b *strings.Builder, in BuildInput) {
	t := in.Taxpayer
	b.WriteString(`<Header>`)
	writeElem(b, "AuditFileVersion", "1.04_01")
	writeElem(b, "CompanyID", t.TaxRegistrationNumber)
	writeElem(b, "TaxRegistrationNumber", t.TaxRegistrationNumber)
	writeElem(b, "TaxAccountingBasis", "F") // 1.4: invoicing program
	writeText(b, "CompanyName", t.LegalName, domain.SAFTMaxCompanyName)
	if t.BusinessName != "" {
		writeText(b, "BusinessName", t.BusinessName, domain.SAFTMaxBusinessName)
	}
	b.WriteString(`<CompanyAddress>`)
	writeAddress(b, domain.Address{Detail: t.AddressDetail, City: t.City, PostalCode: t.PostalCode, Country: t.Country})
	b.WriteString(`</CompanyAddress>`)
	writeElem(b, "FiscalYear", in.StartDate[:4])
	writeElem(b, "StartDate", in.StartDate)
	writeElem(b, "EndDate", in.EndDate)
	writeElem(b, "CurrencyCode", "EUR")
	writeElem(b, "DateCreated", in.CreatedDate)
	writeElem(b, "TaxEntity", "Global") // one NIF = one store
	writeElem(b, "ProductCompanyTaxID", software.ProducerTaxID)
	writeElem(b, "SoftwareCertificateNumber", software.CertificateNumber)
	writeElem(b, "ProductID", software.ProductID())
	writeElem(b, "ProductVersion", software.Version())
	b.WriteString(`</Header>`)
}

func writeMasterFiles(b *strings.Builder, customers map[string]customerEntry, products map[string]store.SAFTLine, taxes map[taxKey]struct{}) {
	cids := make([]string, 0, len(customers))
	for k := range customers {
		cids = append(cids, k)
	}
	sort.Strings(cids)
	for _, k := range cids {
		c := customers[k]
		b.WriteString(`<Customer>`)
		writeElem(b, "CustomerID", c.ID)
		writeText(b, "AccountID", c.AccountID, domain.SAFTMaxID)
		writeText(b, "CustomerTaxID", c.CustomerTaxID, domain.SAFTMaxID)
		writeText(b, "CompanyName", c.CompanyName, domain.SAFTMaxCompanyName)
		b.WriteString(`<BillingAddress>`)
		writeAddress(b, domain.Address{Detail: c.AddressDetail, City: c.City, PostalCode: c.PostalCode, Country: c.Country})
		b.WriteString(`</BillingAddress>`)
		fmt.Fprintf(b, `<SelfBillingIndicator>%d</SelfBillingIndicator>`, c.SelfBillingIndicator)
		b.WriteString(`</Customer>`)
	}
	pcodes := make([]string, 0, len(products))
	for k := range products {
		pcodes = append(pcodes, k)
	}
	sort.Strings(pcodes)
	for _, code := range pcodes {
		p := products[code]
		b.WriteString(`<Product>`)
		writeElem(b, "ProductType", p.ProductType)
		writeText(b, "ProductCode", p.ProductCode, domain.SAFTMaxProductCode)
		writeText(b, "ProductDescription", p.ProductDescription, domain.SAFTMaxProductDesc)
		number := p.ProductEAN
		if number == "" {
			number = p.ProductCode
		}
		writeText(b, "ProductNumberCode", number, domain.SAFTMaxProductCode)
		b.WriteString(`</Product>`)
	}
	tkeys := make([]taxKey, 0, len(taxes))
	for k := range taxes {
		tkeys = append(tkeys, k)
	}
	sort.Slice(tkeys, func(i, j int) bool {
		return tkeys[i].TaxCode < tkeys[j].TaxCode
	})
	if len(tkeys) == 0 {
		return
	}
	b.WriteString(`<TaxTable>`)
	for _, tk := range tkeys {
		b.WriteString(`<TaxTableEntry>`)
		writeElem(b, "TaxType", tk.TaxType)
		writeElem(b, "TaxCountryRegion", tk.TaxCountryRegion)
		writeElem(b, "TaxCode", tk.TaxCode)
		writeText(b, "Description", "IVA "+tk.TaxCode, domain.SAFTMaxTaxDescription)
		writeElem(b, "TaxPercentage", vatRatePercent(tk.VATRate))
		b.WriteString(`</TaxTableEntry>`)
	}
	b.WriteString(`</TaxTable>`)
}

// source is SourceBilling / SourcePayment: P made here, M entered again from an original made elsewhere
// (Despacho 8632/2014 2.4.4, 2.5.4).
func source(r store.RecoveredFrom) string {
	if r.Source != "" {
		return "M"
	}
	return "P"
}

// hashControl is the signing key version; a recovered document adds its original: "1-FTM abc/00001".
func hashControl(keyVersion int, docType string, r store.RecoveredFrom) string {
	if r.Source == "" {
		return strconv.Itoa(keyVersion)
	}
	return strconv.Itoa(keyVersion) + "-" + r.Mark(docType)
}

func writeInvoice(b *strings.Builder, inv store.SAFTInvoice) {
	b.WriteString(`<Invoice>`)
	writeElem(b, "InvoiceNo", inv.InvoiceNo)
	writeElem(b, "ATCUD", inv.ATCUD)
	b.WriteString(`<DocumentStatus>`)
	writeElem(b, "InvoiceStatus", inv.Status)
	writeElem(b, "InvoiceStatusDate", inv.StatusDate)
	if inv.StatusReason != "" {
		writeText(b, "Reason", inv.StatusReason, domain.SAFTMaxReason)
	}
	writeElem(b, "SourceID", inv.StatusSourceID)
	writeElem(b, "SourceBilling", source(inv.Recovered))
	b.WriteString(`</DocumentStatus>`)
	writeElem(b, "Hash", inv.Hash)
	writeElem(b, "HashControl", hashControl(inv.HashControl, inv.DocumentType, inv.Recovered))
	if len(inv.InvoiceDate) >= 7 {
		if m, err := strconv.Atoi(inv.InvoiceDate[5:7]); err == nil {
			fmt.Fprintf(b, `<Period>%d</Period>`, m) // 4.1.4.6: month 1–12
		}
	}
	writeElem(b, "InvoiceDate", inv.InvoiceDate)
	writeElem(b, "InvoiceType", inv.DocumentType)
	b.WriteString(`<SpecialRegimes>`)
	fmt.Fprintf(b, `<SelfBillingIndicator>%d</SelfBillingIndicator>`, inv.Customer.SelfBillingIndicator)
	b.WriteString(`<CashVATSchemeIndicator>0</CashVATSchemeIndicator><ThirdPartiesBillingIndicator>0</ThirdPartiesBillingIndicator></SpecialRegimes>`)
	writeElem(b, "SourceID", inv.SourceID)
	writeElem(b, "SystemEntryDate", inv.SystemEntryDate)
	writeElem(b, "CustomerID", saftCustomer(inv.Customer).ID)
	for _, ln := range inv.Lines {
		writeLine(b, inv, ln)
	}
	b.WriteString(`<DocumentTotals>`)
	writeElem(b, "TaxPayable", inv.TaxPayable)
	writeElem(b, "NetTotal", inv.NetTotal)
	writeElem(b, "GrossTotal", inv.GrossTotal)
	writeReceived(b, "Payment", inv.Received)
	b.WriteString(`</DocumentTotals>`)
	b.WriteString(`</Invoice>`)
}

func writeLine(b *strings.Builder, inv store.SAFTInvoice, ln store.SAFTLine) {
	b.WriteString(`<Line>`)
	fmt.Fprintf(b, `<LineNumber>%d</LineNumber>`, ln.LineNumber)
	writeOrderReferences(b, ln, inv.OrderReferences)
	writeLineProduct(b, ln)
	writeElem(b, "TaxPointDate", inv.SupplyDate)
	if ln.ReferenceOriginalInvoice != "" {
		b.WriteString(`<References>`)
		writeText(b, "Reference", ln.ReferenceOriginalInvoice, domain.SAFTMaxReference)
		if ln.ReferenceReason != "" {
			writeText(b, "Reason", ln.ReferenceReason, domain.SAFTMaxReason)
		}
		b.WriteString(`</References>`)
	}
	writeText(b, "Description", ln.ProductDescription, domain.SAFTMaxLineDesc)
	writeLineAmount(b, inv.DocumentType, ln)
	writeLineTax(b, ln)
	b.WriteString(`</Line>`)
}

// writeOrderReferences names the source documents once, on the first line.
func writeOrderReferences(b *strings.Builder, ln store.SAFTLine, refs []store.SAFTOrderReference) {
	if ln.LineNumber != 1 {
		return
	}
	for _, ref := range refs {
		b.WriteString(`<OrderReferences>`)
		writeText(b, "OriginatingON", ref.OriginatingON, domain.SAFTMaxReference)
		if ref.OrderDate != "" {
			writeElem(b, "OrderDate", ref.OrderDate)
		}
		b.WriteString(`</OrderReferences>`)
	}
}

func writeWorkingDocuments(b *strings.Builder, docs []store.SAFTWorkingDocument) {
	if len(docs) == 0 {
		return
	}
	totalCredit := decimal.Zero
	for _, d := range docs {
		if d.WorkStatus == "A" {
			continue
		}
		for _, ln := range d.Lines {
			n, _ := compliance.ParseDecimal(ln.LineNet)
			totalCredit = totalCredit.Add(n)
		}
	}
	b.WriteString(`<WorkingDocuments>`)
	fmt.Fprintf(b, `<NumberOfEntries>%d</NumberOfEntries>`, len(docs))
	writeElem(b, "TotalDebit", "0.00")
	writeElem(b, "TotalCredit", compliance.Money2(totalCredit))
	for _, d := range docs {
		writeWorkDocument(b, d)
	}
	b.WriteString(`</WorkingDocuments>`)
}

func writeWorkDocument(b *strings.Builder, d store.SAFTWorkingDocument) {
	b.WriteString(`<WorkDocument>`)
	writeElem(b, "DocumentNumber", d.DocumentNumber)
	writeElem(b, "ATCUD", d.ATCUD)
	b.WriteString(`<DocumentStatus>`)
	writeElem(b, "WorkStatus", d.WorkStatus)
	writeElem(b, "WorkStatusDate", d.WorkStatusDate)
	if r := strings.TrimSpace(d.StatusReason); r != "" {
		writeText(b, "Reason", r, domain.SAFTMaxReason)
	}
	writeElem(b, "SourceID", d.StatusSourceID)
	writeElem(b, "SourceBilling", source(d.Recovered))
	b.WriteString(`</DocumentStatus>`)
	writeElem(b, "Hash", d.Hash)
	writeElem(b, "HashControl", hashControl(d.HashControl, d.WorkType, d.Recovered))
	writeElem(b, "WorkDate", d.WorkDate)
	writeElem(b, "WorkType", d.WorkType)
	writeElem(b, "SourceID", d.SourceID)
	writeElem(b, "SystemEntryDate", d.SystemEntryDate)
	writeElem(b, "CustomerID", saftCustomer(d.Customer).ID)
	for _, ln := range d.Lines {
		writeWorkLine(b, d, ln)
	}
	b.WriteString(`<DocumentTotals>`)
	writeElem(b, "TaxPayable", d.TaxPayable)
	writeElem(b, "NetTotal", d.NetTotal)
	writeElem(b, "GrossTotal", d.GrossTotal)
	b.WriteString(`</DocumentTotals>`)
	b.WriteString(`</WorkDocument>`)
}

func writeWorkLine(b *strings.Builder, d store.SAFTWorkingDocument, ln store.SAFTLine) {
	b.WriteString(`<Line>`)
	fmt.Fprintf(b, `<LineNumber>%d</LineNumber>`, ln.LineNumber)
	writeOrderReferences(b, ln, d.OrderReferences)
	writeLineProduct(b, ln)
	writeElem(b, "TaxPointDate", d.WorkDate)
	writeText(b, "Description", ln.ProductDescription, domain.SAFTMaxLineDesc)
	writeLineAmount(b, d.WorkType, ln)
	writeLineTax(b, ln)
	b.WriteString(`</Line>`)
}

func writeMovementOfGoods(b *strings.Builder, moves []store.SAFTStockMovement) {
	if len(moves) == 0 {
		return
	}
	// Portaria 4.2.1 counts lines of annulled (A) documents too; 4.2.2 sums quantities without them.
	lineCount := 0
	qtyIssued := decimal.Zero
	for _, m := range moves {
		for _, ln := range m.Lines {
			lineCount++
			if m.MovementStatus == "A" {
				continue
			}
			q, _ := compliance.ParseDecimal(ln.Quantity)
			qtyIssued = qtyIssued.Add(q)
		}
	}
	b.WriteString(`<MovementOfGoods>`)
	fmt.Fprintf(b, `<NumberOfMovementLines>%d</NumberOfMovementLines>`, lineCount)
	writeElem(b, "TotalQuantityIssued", compliance.Money2(qtyIssued))
	for _, m := range moves {
		writeStockMovement(b, m)
	}
	b.WriteString(`</MovementOfGoods>`)
}

func writeStockMovement(b *strings.Builder, m store.SAFTStockMovement) {
	b.WriteString(`<StockMovement>`)
	writeElem(b, "DocumentNumber", m.DocumentNumber)
	writeElem(b, "ATCUD", m.ATCUD)
	b.WriteString(`<DocumentStatus>`)
	writeElem(b, "MovementStatus", m.MovementStatus)
	writeElem(b, "MovementStatusDate", m.MovementStatusDate)
	if r := strings.TrimSpace(m.StatusReason); r != "" {
		writeText(b, "Reason", r, domain.SAFTMaxReason)
	}
	writeElem(b, "SourceID", m.StatusSourceID)
	writeElem(b, "SourceBilling", source(m.Recovered))
	b.WriteString(`</DocumentStatus>`)
	writeElem(b, "Hash", m.Hash)
	writeElem(b, "HashControl", hashControl(m.HashControl, m.MovementType, m.Recovered))
	writeElem(b, "MovementDate", m.MovementDate)
	mt := strings.TrimSpace(m.MovementType)
	if mt == "" {
		mt = "GR"
	}
	writeElem(b, "MovementType", mt)
	writeElem(b, "SystemEntryDate", m.SystemEntryDate)
	writeElem(b, "CustomerID", saftCustomer(m.Customer).ID)
	writeElem(b, "SourceID", m.SourceID)
	// XSD order: … SourceID, ShipTo, ShipFrom, MovementStartTime, ATDocCodeID, Line, DocumentTotals.
	writeShippingPoint(b, "ShipTo", m.ShipTo)
	writeShippingPoint(b, "ShipFrom", m.ShipFrom)
	if t := strings.TrimSpace(m.MovementStartAt); t != "" {
		writeElem(b, "MovementStartTime", t)
	}
	if c := strings.TrimSpace(m.ATDocCodeID); c != "" {
		writeElem(b, "ATDocCodeID", c)
	}
	for _, ln := range m.Lines {
		writeMovementLine(b, m, ln)
	}
	b.WriteString(`<DocumentTotals>`)
	writeElem(b, "TaxPayable", m.TaxPayable)
	writeElem(b, "NetTotal", m.NetTotal)
	writeElem(b, "GrossTotal", m.GrossTotal)
	b.WriteString(`</DocumentTotals>`)
	b.WriteString(`</StockMovement>`)
}

// writeShippingPoint writes ShippingPointStructure with its AddressStructure (AddressDetail,
// City, PostalCode, Country all mandatory). Pre-017 rows carry only free text → "Desconhecido".
func writeShippingPoint(b *strings.Builder, tag string, a domain.Address) {
	if a.IsZero() {
		return
	}
	b.WriteString(`<` + tag + `><Address>`)
	writeAddress(b, a)
	b.WriteString(`</Address></` + tag + `>`)
}

// writeAddress writes AddressStructure (AddressDetail, City, PostalCode, Country, all mandatory);
// unknown parts (pre-017 free text, final consumer) are "Desconhecido".
func writeAddress(b *strings.Builder, a domain.Address) {
	n := a.Normalize()
	orUnknown := func(v string) string {
		if v == "" {
			return unknown
		}
		return v
	}
	writeText(b, "AddressDetail", orUnknown(n.Detail), domain.SAFTMaxAddressDetail)
	writeText(b, "City", orUnknown(n.City), domain.SAFTMaxCity)
	writeText(b, "PostalCode", orUnknown(n.PostalCode), domain.SAFTMaxPostalCode)
	writeElem(b, "Country", n.Country)
}

// writeLineProduct writes the product block shared by every source-document line.
func writeLineProduct(b *strings.Builder, ln store.SAFTLine) {
	writeText(b, "ProductCode", ln.ProductCode, domain.SAFTMaxProductCode)
	writeText(b, "ProductDescription", ln.ProductDescription, domain.SAFTMaxProductDesc)
	writeElem(b, "Quantity", ln.Quantity)
	writeText(b, "UnitOfMeasure", ln.UnitOfMeasure, domain.SAFTMaxUnitOfMeasure)
	writeElem(b, "UnitPrice", ln.UnitPriceNet)
}

func writeMovementLine(b *strings.Builder, m store.SAFTStockMovement, ln store.SAFTLine) {
	b.WriteString(`<Line>`)
	fmt.Fprintf(b, `<LineNumber>%d</LineNumber>`, ln.LineNumber)
	writeLineProduct(b, ln)
	writeText(b, "Description", ln.ProductDescription, domain.SAFTMaxLineDesc)
	writeLineAmount(b, m.MovementType, ln)
	writeLineTax(b, ln)
	b.WriteString(`</Line>`)
}

func writePayments(b *strings.Builder, payments []store.SAFTPayment) {
	if len(payments) == 0 {
		return
	}
	totalCredit := decimal.Zero
	for _, p := range payments {
		if p.Status == "A" {
			continue
		}
		g, _ := compliance.ParseDecimal(p.GrossTotal)
		totalCredit = totalCredit.Add(g)
	}
	b.WriteString(`<Payments>`)
	fmt.Fprintf(b, `<NumberOfEntries>%d</NumberOfEntries>`, len(payments))
	writeElem(b, "TotalDebit", "0.00")
	writeElem(b, "TotalCredit", compliance.Money2(totalCredit))
	for _, p := range payments {
		writePayment(b, p)
	}
	b.WriteString(`</Payments>`)
}

// writeReceived is the ONLY writer of money received: Payment in a sale, PaymentMethod in a receipt.
func writeReceived(b *strings.Builder, name string, received []store.SAFTReceived) {
	for _, r := range received {
		b.WriteString("<" + name + ">")
		writeElem(b, "PaymentMechanism", PaymentMechanism(r.Method))
		writeElem(b, "PaymentAmount", r.Amount)
		writeElem(b, "PaymentDate", r.Date)
		b.WriteString("</" + name + ">")
	}
}

func writePayment(b *strings.Builder, p store.SAFTPayment) {
	b.WriteString(`<Payment>`)
	writeElem(b, "PaymentRefNo", p.PaymentRefNo)
	writeElem(b, "ATCUD", p.ATCUD)
	writeElem(b, "TransactionDate", p.TransactionDate)
	writeElem(b, "PaymentType", "RG")
	b.WriteString(`<DocumentStatus>`)
	writeElem(b, "PaymentStatus", p.Status)
	writeElem(b, "PaymentStatusDate", p.StatusDate)
	if p.StatusReason != "" {
		writeText(b, "Reason", p.StatusReason, domain.SAFTMaxReason)
	}
	writeElem(b, "SourceID", p.StatusSourceID)
	writeElem(b, "SourcePayment", source(p.Recovered))
	b.WriteString(`</DocumentStatus>`)
	writeReceived(b, "PaymentMethod", p.Received)
	writeElem(b, "SourceID", p.SourceID)
	writeElem(b, "SystemEntryDate", p.SystemEntryDate)
	writeElem(b, "CustomerID", saftCustomer(p.Customer).ID)
	for i, ln := range p.Lines {
		b.WriteString(`<Line>`)
		fmt.Fprintf(b, `<LineNumber>%d</LineNumber>`, i+1)
		b.WriteString(`<SourceDocumentID>`)
		writeText(b, "OriginatingON", ln.InvoiceNo, domain.SAFTMaxReference)
		writeElem(b, "InvoiceDate", ln.InvoiceDate)
		b.WriteString(`</SourceDocumentID>`)
		writeElem(b, "CreditAmount", ln.Amount)
		b.WriteString(`</Line>`)
	}
	b.WriteString(`<DocumentTotals>`)
	writeElem(b, "TaxPayable", "0.00")
	writeElem(b, "NetTotal", p.GrossTotal)
	writeElem(b, "GrossTotal", p.GrossTotal)
	b.WriteString(`</DocumentTotals>`)
	b.WriteString(`</Payment>`)
}

func writeElem(b *strings.Builder, name, value string) {
	fmt.Fprintf(b, "<%s>%s</%s>", name, xmlEscape(value), name)
}

// writeText is the ONLY writer for free-text SAF-T fields: it caps the value at the XSD limit
// from domain's table (characters). Entry validation enforces the same limits on new data; the
// cap only keeps signed historic documents exportable.
func writeText(b *strings.Builder, name, value string, max int) {
	if utf8.RuneCountInString(value) > max {
		value = string([]rune(value)[:max])
	}
	writeElem(b, name, value)
}

func xmlEscape(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, `"`, "&quot;")
	return s
}

// unknown is the SAF-T value for a required field the source does not know.
const unknown = domain.Unknown

// customerEntry is a document customer snapshot with its SAF-T identity resolved.
type customerEntry struct {
	ID string
	store.SAFTCustomer
}

// saftCustomer is the ONLY mapping from a document's customer snapshot to SAF-T identity;
// MasterFiles and every document's CustomerID use it. CustomerTaxID is the NIF, or 999999990
// when absent. CustomerID is the NIF when known, "CF" for the anonymous final consumer, and
// otherwise a stable code from name + address, so recipients without NIF stay distinct.
func saftCustomer(c store.SAFTCustomer) customerEntry {
	nif := strings.TrimSpace(c.CustomerTaxID)
	if nif != "" && nif != ptnif.FinalConsumer {
		return customerEntry{ID: nif, SAFTCustomer: c}
	}
	c.CustomerTaxID = ptnif.FinalConsumer
	name := strings.TrimSpace(c.CompanyName)
	if name == "" || strings.EqualFold(name, ptnif.FinalConsumerName) {
		// One canonical MasterFiles entry; per-document delivery addresses live in ShipTo.
		return customerEntry{ID: "CF", SAFTCustomer: store.SAFTCustomer{
			CustomerTaxID: ptnif.FinalConsumer, CompanyName: ptnif.FinalConsumerName,
			AddressDetail: unknown, City: unknown, PostalCode: unknown, Country: "PT", AccountID: unknown,
		}}
	}
	key := strings.ToLower(strings.Join([]string{name, c.AddressDetail, c.PostalCode, c.City, c.Country}, "|"))
	sum := sha256.Sum256([]byte(key))
	return customerEntry{ID: "C" + hex.EncodeToString(sum[:])[:12], SAFTCustomer: c}
}

// addCustomer lists a customer once: as on the last document, except that a document without the name or
// address (a simplified invoice needs neither) does not hide what another one says.
func addCustomer(customers map[string]customerEntry, c customerEntry) {
	if seen, ok := customers[c.ID]; ok {
		if c.CompanyName == c.CustomerTaxID {
			c.CompanyName = seen.CompanyName
		}
		if c.AddressDetail == unknown || c.AddressDetail == "" {
			c.AddressDetail, c.City, c.PostalCode, c.Country = seen.AddressDetail, seen.City, seen.PostalCode, seen.Country
		}
	}
	customers[c.ID] = c
}

func vatRatePercent(vatRate string) string {
	d, err := compliance.ParseDecimal(vatRate)
	if err != nil {
		return "0.00"
	}
	return compliance.Money2(d.Mul(decimal.NewFromInt(100)))
}

var textElem = regexp.MustCompile(`<([A-Za-z]+)>([^<]*)</`)

// encodingErrors is the ONLY SAF-T encoding check: every element of the finished document must
// be Windows-1252 (the file encoding), otherwise escposenc.Windows1252 would silently drop
// characters. Entry validation (domain.ValidateSAFTText) keeps new data clean; this reports what
// is already signed, naming the document (last InvoiceNo / DocumentNumber / PaymentRefNo seen).
func encodingErrors(xmlUTF8 string) []string {
	var errs []string
	doc := ""
	for _, m := range textElem.FindAllStringSubmatch(xmlUTF8, -1) {
		name, value := m[1], m[2]
		switch name {
		case "InvoiceNo", "DocumentNumber", "PaymentRefNo":
			doc = value + " "
		}
		if !domain.EncodesWindows1252(value) {
			errs = append(errs, fmt.Sprintf("%s%s %q: not Windows-1252", doc, name, value))
		}
	}
	return errs
}
