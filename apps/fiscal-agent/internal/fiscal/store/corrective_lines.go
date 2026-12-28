package store

import (
	"errors"
	"fmt"
	"strings"

	"farvoo-fiscal-agent/internal/fiscal/compliance"

	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"github.com/shopspring/decimal"
)

// Quantity derived from an amount keeps the ticket precision (4 decimals): two would turn
// a small refund into 0.00.
const correctiveQtyDecimals = 4

var minCorrectiveQty = decimal.New(1, -correctiveQtyDecimals)

// lineShare is a quantity of an original line with the paid amount and discount that go with it.
type lineShare struct{ Quantity, Gross, Discount decimal.Decimal }

func (s lineShare) sub(o lineShare) lineShare {
	return lineShare{s.Quantity.Sub(o.Quantity), s.Gross.Sub(o.Gross), s.Discount.Sub(o.Discount)}
}

func (l origLineRow) share() (lineShare, error) {
	return parseLineShare(l.Quantity, l.LineGross, l.DiscountAmount)
}

func parseLineShare(quantity, gross, discount string) (lineShare, error) {
	q, errQ := compliance.ParseDecimal(quantity)
	g, errG := compliance.ParseDecimal(gross)
	d, errD := compliance.ParseDecimal(discount)
	return lineShare{q, g, d}, errors.Join(errQ, errG, errD)
}

// correctiveShare is the ONLY amount rule for NC and ND lines. Shares follow the PAID amount:
// by quantity = paid × quantity ÷ original quantity; by amount derives the quantity back from
// the paid amount; the list price is never used. left is what can still be credited (NC), nil
// when there is no ceiling (ND). Whoever takes everything left gets the exact remainder, so
// partial credits always add up to the original line.
func correctiveShare(orig lineShare, left *lineShare, in CreditLineInput) (lineShare, error) {
	qtyStr, grossStr := strings.TrimSpace(in.Quantity), strings.TrimSpace(in.LineGross)
	all := orig
	if left != nil {
		all = *left
	}
	if all.Quantity.LessThan(minCorrectiveQty) {
		all.Quantity = minCorrectiveQty // amount refunds rounded the quantity away before the money
	}
	var out lineShare
	switch {
	case grossStr != "" && qtyStr != "":
		return lineShare{}, refusal.New(refusal.NoteLineInvalid, "store: note line: specify quantity or line_gross, not both")
	case grossStr != "":
		g, err := compliance.ParseDecimal(grossStr)
		if err != nil {
			return lineShare{}, refusal.New(refusal.NoteLineInvalid, "store: note line: %v", err)
		}
		out.Gross = g.Round(2)
		if left != nil && out.Gross.Equal(left.Gross) {
			return all, nil
		}
		out.Quantity = decimal.NewFromInt(1)
		if orig.Gross.IsPositive() {
			out.Quantity = out.Gross.Mul(orig.Quantity).Div(orig.Gross).Round(correctiveQtyDecimals)
		}
		if most := all.Quantity.Sub(minCorrectiveQty); left != nil && out.Quantity.GreaterThan(most) {
			out.Quantity = most // money is still left, so keep some quantity for it
		}
		if out.Quantity.LessThan(minCorrectiveQty) {
			out.Quantity = minCorrectiveQty
		}
	case qtyStr != "":
		q, err := compliance.ParseDecimal(qtyStr)
		if err != nil {
			return lineShare{}, refusal.New(refusal.NoteLineInvalid, "store: note line: %v", err)
		}
		if !q.IsPositive() {
			return lineShare{}, refusal.New(refusal.NoteLineInvalid, "store: note line: quantity %s must be positive", qtyStr)
		}
		if left != nil && q.Equal(left.Quantity) {
			return all, nil
		}
		if left != nil && q.GreaterThan(left.Quantity) {
			return lineShare{}, ErrCreditAmountExceeded
		}
		out.Quantity = q
		out.Gross = orig.Gross.Mul(q).Div(orig.Quantity).Round(2)
		if left != nil && out.Gross.GreaterThan(left.Gross) {
			out.Gross = left.Gross // earlier roundings already took this cent
		}
	default:
		return all, nil
	}
	if left != nil && out.Gross.GreaterThan(left.Gross) {
		return lineShare{}, ErrCreditAmountExceeded
	}
	if orig.Gross.IsPositive() {
		out.Discount = orig.Discount.Mul(out.Gross).Div(orig.Gross).Round(2)
	}
	if left != nil && out.Discount.GreaterThan(left.Discount) {
		out.Discount = left.Discount
	}
	return out, nil
}

// correctiveLine is an NC/ND line with the original line it refers to.
type correctiveLine struct {
	preparedLine
	Orig origLineRow
}

func correctivePrintLines(in []correctiveLine) []preparedLine {
	out := make([]preparedLine, len(in))
	for i, ln := range in {
		out[i] = ln.preparedLine
	}
	return out
}

// buildCorrectiveLines is the ONLY NC/ND line builder. full = every original line;
// credited nil = no ceiling (ND).
func buildCorrectiveLines(origLines []origLineRow, credited map[string]lineShare, full bool, inputs []CreditLineInput) ([]correctiveLine, compliance.DocumentMoney, error) {
	fail := func(err error) ([]correctiveLine, compliance.DocumentMoney, error) {
		return nil, compliance.DocumentMoney{}, err
	}
	byNo := map[int]origLineRow{}
	for _, ol := range origLines {
		byNo[ol.LineNumber] = ol
	}
	if full {
		inputs = make([]CreditLineInput, 0, len(origLines))
		for _, ol := range origLines {
			inputs = append(inputs, CreditLineInput{OriginalLineNumber: ol.LineNumber})
		}
	}
	var lines []correctiveLine
	var money []compliance.LineMoney
	seen := map[int]bool{}
	for _, in := range inputs {
		ol, ok := byNo[in.OriginalLineNumber]
		if !ok {
			return fail(refusal.New(refusal.NoteLineInvalid, "store: note line: unknown line %d", in.OriginalLineNumber))
		}
		if seen[ol.LineNumber] {
			return fail(refusal.New(refusal.NoteLineInvalid, "store: note line: line %d given twice", ol.LineNumber))
		}
		seen[ol.LineNumber] = true
		orig, err := ol.share()
		if err != nil {
			return fail(err)
		}
		var left *lineShare
		if credited != nil {
			l := orig.sub(credited[ol.ID])
			if !l.Gross.IsPositive() {
				continue
			}
			left = &l
		} else if !full && strings.TrimSpace(in.Quantity) == "" && strings.TrimSpace(in.LineGross) == "" {
			return fail(ErrDebitAmountExceeded)
		}
		share, err := correctiveShare(orig, left, in)
		if err != nil {
			return fail(err)
		}
		if !share.Gross.IsPositive() {
			if left != nil || full {
				continue
			}
			return fail(ErrDebitAmountExceeded)
		}
		m, err := compliance.LineFromPaid(share.Quantity, share.Gross, share.Discount, ol.VATRate)
		if err != nil {
			return fail(err)
		}
		qty := strings.TrimSpace(in.Quantity)
		if qty == "" {
			qty = compliance.FormatQuantity(share.Quantity)
		}
		ln := preparedLine{
			LineNumber: len(lines) + 1, ProductCode: ol.ProductCode, ProductEAN: ol.ProductEAN, ProductDescription: ol.ProductDescription,
			DisplayName: ol.DisplayName, Quantity: qty, UnitOfMeasure: orDefault(ol.UnitOfMeasure, "UN"),
			UnitPriceGross: ol.UnitPriceGross, VATRate: ol.VATRate, TaxCode: ol.TaxCode, ProductType: orDefault(ol.ProductType, "P"),
			TaxExemptionCode: ol.TaxExemptionCode, TaxExemptionReason: ol.TaxExemptionReason,
		}
		ln.setMoney(m)
		lines = append(lines, correctiveLine{ln, ol})
		money = append(money, m)
	}
	return lines, compliance.SumLines(money), nil
}

// correctiveBusinessKey: a valid full note exists once per invoice (annulling it frees the key); partial notes are told apart by
// request_id only, because crediting the same line and amount twice is legitimate.
func correctiveBusinessKey(storeID, kind, originalID, requestID string, full bool) string {
	if full {
		return fmt.Sprintf("%s|%s|%s|full", storeID, kind, originalID)
	}
	return fmt.Sprintf("%s|%s|%s|partial|%s", storeID, kind, originalID, requestID)
}
