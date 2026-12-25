package domain

import "farvoo-fiscal-agent/internal/fiscal/compliance"

// FSGrossLimitEUR is the tax-inclusive gross ceiling for fatura simplificada.
// 100.00 stays FS; any greater amount is signed as FT (CIVA art. 40 services).
const FSGrossLimitEUR = "100.00"

// ApplyFSGrossLimit promotes an FS request to FT when this document's
// paid tax-inclusive total (after discount) is greater than
// FSGrossLimitEUR. FT and FR are unchanged. Signed documents are not rewritten.
func ApplyFSGrossLimit(docType DocumentType, lines []SaleLine) (DocumentType, error) {
	if docType != DocumentFS {
		return docType, nil
	}
	_, total, err := SaleMoney(lines)
	if err != nil {
		return "", err
	}
	limit, err := compliance.ParseDecimal(FSGrossLimitEUR)
	if err != nil {
		return "", err
	}
	if total.Gross.GreaterThan(limit) {
		return DocumentFT, nil
	}
	return DocumentFS, nil
}
