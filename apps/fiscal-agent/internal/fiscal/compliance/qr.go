package compliance

import (
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// TaxBucket is one VAT rate group for QR I-fields.
type TaxBucket struct {
	Rate   string // "0.06" / "0.13" / "0.23" / "0.00"
	TaxBase string
	TaxAmount string
}

// QRInput holds values for the AT QR string (specification v1.1, document/qr).
type QRInput struct {
	IssuerNIF              string
	CustomerTaxID          string
	CustomerCountry        string
	DocumentType           string // FT
	DocumentStatus         string // N
	InvoiceDate            time.Time
	InvoiceNo              string
	ATCUD                  string
	Buckets                []TaxBucket
	TaxPayable             string
	GrossTotal             string
	HashBase64             string
	SoftwareCertificateNum string
}

// BuildQR is the ONLY QR content builder. Fields joined with '*', key:value.
func BuildQR(in QRInput) (string, error) {
	qChars, err := QRHashChars(in.HashBase64)
	if err != nil {
		return "", err
	}
	dateF := in.InvoiceDate.Format("20060102")
	parts := []string{
		"A:" + in.IssuerNIF,
		"B:" + in.CustomerTaxID,
		"C:" + in.CustomerCountry,
		"D:" + in.DocumentType,
		"E:" + in.DocumentStatus,
		"F:" + dateF,
		"G:" + in.InvoiceNo,
		"H:" + in.ATCUD,
	}
	vat, err := vatFields(in.DocumentType, in.Buckets)
	if err != nil {
		return "", err
	}
	parts = append(parts, vat...)
	parts = append(parts,
		"N:"+in.TaxPayable,
		"O:"+in.GrossTotal,
		"Q:"+qChars,
		"R:"+in.SoftwareCertificateNum,
	)
	return strings.Join(parts, "*"), nil
}

// vatFields writes the tax fields (specification v1.1, table of point 4). I1 is the tax region and is
// mandatory: "PT", or "0" for a document that states no VAT rate, whose amount then goes in L. The
// exempt base is I2 and has no tax field. Only the mainland is supported; a rate that is none of its
// four is an error, because dropping it would sign a QR that does not add up.
func vatFields(docType string, buckets []TaxBucket) ([]string, error) {
	if docType == "RG" {
		var total decimal.Decimal
		for _, b := range buckets {
			base, err := ParseDecimal(b.TaxBase)
			if err != nil {
				return nil, err
			}
			total = total.Add(base)
		}
		return []string{"I1:0", "L:" + Money2(total)}, nil
	}
	slots := []struct{ rate, baseKey, taxKey string }{
		{"0.00", "I2", ""}, {"0.06", "I3", "I4"}, {"0.13", "I5", "I6"}, {"0.23", "I7", "I8"},
	}
	type sum struct{ base, tax decimal.Decimal }
	sums := map[string]sum{}
	for _, b := range buckets {
		rate, err := ParseDecimal(b.Rate)
		if err != nil {
			return nil, err
		}
		base, err := ParseDecimal(b.TaxBase)
		if err != nil {
			return nil, err
		}
		tax, err := ParseDecimal(b.TaxAmount)
		if err != nil {
			return nil, err
		}
		key := ""
		for _, sl := range slots {
			if rate.Equal(decimal.RequireFromString(sl.rate)) {
				key = sl.rate
			}
		}
		if key == "" {
			return nil, fmt.Errorf("compliance: QR has no field for VAT rate %q", b.Rate)
		}
		sums[key] = sum{sums[key].base.Add(base), sums[key].tax.Add(tax)}
	}
	out := []string{"I1:PT"}
	for _, sl := range slots {
		v, ok := sums[sl.rate]
		if !ok {
			continue
		}
		out = append(out, sl.baseKey+":"+Money2(v.base))
		if sl.taxKey != "" {
			out = append(out, sl.taxKey+":"+Money2(v.tax))
		}
	}
	return out, nil
}
