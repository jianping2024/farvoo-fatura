package domain

import (
	"regexp"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/refusal"
)

// Where the original of a recovered document is.
const (
	RecoveredManual = "M" // written by hand on printed forms while the program was down (Despacho 8632/2014, 2.4)
	RecoveredLost   = "D" // issued by the program, then lost with its database; copied from the duplicate (2.5)
)

// Recovery names the original of a document that is entered again. The new document takes the original's
// date and a number of the recovery series; everybody keeps quoting the original number (2.4.6, 2.5.7).
type Recovery struct {
	Source   string `json:"source"`              // RecoveredManual | RecoveredLost
	TypeCode string `json:"type_code,omitempty"` // RecoveredLost only: the code printed before the series
	Series   string `json:"series"`
	Number   string `json:"number"` // as printed, leading zeros included
	Date     string `json:"date"`   // YYYY-MM-DD
	// GR and GT: the code AT gave the original, if known. AT is not told again: the original was reported
	// when the goods moved.
	ATDocCode string `json:"at_doc_code,omitempty"`
}

// Limits from the SAF-T types SAFPTHashControl (70 in all) and Reference (60).
var (
	recoveredTypeCode = regexp.MustCompile(`^[A-Za-z0-9]{1,10}$`)
	recoveredSeries   = regexp.MustCompile(`^[A-Za-z0-9._-]{1,35}$`)
	recoveredNumber   = regexp.MustCompile(`^[0-9]{1,10}$`)
	recoveredATCode   = regexp.MustCompile(`^[A-Za-z0-9]{0,30}$`)
)

// Checked returns the recovery with its text trimmed, or why it cannot be used. A nil recovery is a
// normal document and stays nil.
func (r *Recovery) Checked() (*Recovery, error) {
	if r == nil {
		return nil, nil
	}
	c := Recovery{Source: strings.TrimSpace(r.Source), TypeCode: strings.TrimSpace(r.TypeCode),
		Series: strings.TrimSpace(r.Series), Number: strings.TrimSpace(r.Number), Date: strings.TrimSpace(r.Date),
		ATDocCode: strings.TrimSpace(r.ATDocCode)}
	switch c.Source {
	case RecoveredManual:
		c.TypeCode = ""
	case RecoveredLost:
		if !recoveredTypeCode.MatchString(c.TypeCode) {
			return nil, refusal.New(refusal.RecoveredFromInvalid, "recovery: type code %q", c.TypeCode)
		}
	default:
		return nil, refusal.New(refusal.RecoveredFromInvalid, "recovery: source %q must be M or D", c.Source)
	}
	if !recoveredSeries.MatchString(c.Series) || !recoveredNumber.MatchString(c.Number) || strings.Trim(c.Number, "0") == "" ||
		!recoveredATCode.MatchString(c.ATDocCode) {
		return nil, refusal.New(refusal.RecoveredFromInvalid, "recovery: series %q number %q", c.Series, c.Number)
	}
	if _, err := time.Parse(time.DateOnly, c.Date); err != nil {
		return nil, refusal.New(refusal.RecoveryDateInvalid, "recovery: date %q must be YYYY-MM-DD", c.Date)
	}
	return &c, nil
}

// OriginalSeries is what stands before the slash of the original number.
func (r Recovery) OriginalSeries() string {
	if r.TypeCode != "" {
		return r.TypeCode + " " + r.Series
	}
	return r.Series
}

// OriginalNo is the number of the original as everybody quotes it.
func (r Recovery) OriginalNo() string { return r.OriginalSeries() + "/" + r.Number }

// RecoveredMark is the ONLY wording that names an original on paper and in SAF-T HashControl:
// "FTM abc/00001", "FTD XY 2013A/00099" (2.4.5.2, 2.5.5.2).
func RecoveredMark(docType, source, originalNo string) string {
	return docType + source + " " + originalNo
}

// RecoveredCopyText is the mandatory mention on a recovered document, always in Portuguese (2.2.9, 2.2.11).
func RecoveredCopyText(mark string) string { return "Cópia do documento original - " + mark }
