package service_test

import (
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/service"
)

// A sale names the PF, CM and GR it came from in SAF-T (Despacho 8632/2014, 1.3) and on the detail page;
// the paper leaves out the table bills. A recovered GR goes by the number of its original.
func TestSaleNamesItsSourceDocuments(t *testing.T) {
	db, svc, _, _ := seriesFixture(t)
	today := time.Now().Format(time.DateOnly)
	issue := func(reqID, docType string, change func(id string) string) *domain.IssueResult {
		t.Helper()
		in := manualOrder(reqID, docType)
		if reqID == "gr-old" {
			in = recovered(reqID, docType, manual("abc", "00007", "2026-02-20"))
			in.MovementStartAt = "2026-02-20T10:00:00Z"
		}
		if change != nil {
			in.ProformaID = change("PF")
			if cm := change("CM"); cm != "" {
				in.ConsultaIDs = []string{cm}
			}
			if gr := change("GR"); gr != "" {
				in.DeliveryNoteIDs = strings.Split(gr, ",")
			}
		}
		res, err := issueOrder(svc, in)
		if err != nil {
			t.Fatal(reqID, err)
		}
		return res
	}
	from := func(ids map[string]string) func(string) string { return func(k string) string { return ids[k] } }

	gr1, gr2, grOld := issue("gr-1", "GR", nil), issue("gr-2", "GR", nil), issue("gr-old", "GR", nil)
	pf, cm := issue("pf-1", "PF", nil), issue("cm-1", "CM", nil)
	fromGR := issue("ft-gr", "FT", from(map[string]string{"GR": gr1.DocumentID + "," + gr2.DocumentID}))
	fromOld := issue("ft-old", "FT", from(map[string]string{"GR": grOld.DocumentID}))
	fromPF := issue("fs-pf", "FS", from(map[string]string{"PF": pf.DocumentID}))
	fromCM := issue("fs-cm", "FS", from(map[string]string{"CM": cm.DocumentID}))
	plain := issue("ft-plain", "FT", nil)
	fixed, err := correct(svc, "fix", fromGR.DocumentID, "503504564", "Certa Lda")
	if err != nil {
		t.Fatal(err)
	}

	out, err := svc.ExportSAFT(context.Background(), service.ExportSAFTInput{StartDate: today[:4] + "-01-01", EndDate: today[:4] + "-12-31", OperatorID: "op-demo-cashier"})
	if err != nil || out.ValidationStatus != "VALID" {
		t.Fatalf("%+v %v", out, err)
	}
	raw, err := os.ReadFile(out.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Invoices []struct {
			No    string `xml:"InvoiceNo"`
			Lines []struct {
				Refs []struct {
					No   string `xml:"OriginatingON"`
					Date string `xml:"OrderDate"`
				} `xml:"OrderReferences"`
			} `xml:"Line"`
		} `xml:"SourceDocuments>SalesInvoices>Invoice"`
	}
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil } // only numbers and dates are read
	if err := dec.Decode(&file); err != nil {
		t.Fatal(err)
	}
	inSAFT := map[string]string{}
	for _, inv := range file.Invoices {
		var refs []string
		for _, ln := range inv.Lines {
			for _, r := range ln.Refs {
				refs = append(refs, r.No+"@"+r.Date)
			}
		}
		inSAFT[inv.No] = strings.Join(refs, ",")
	}

	both := gr1.InvoiceNo + "," + gr2.InvoiceNo
	bothDated := gr1.InvoiceNo + "@" + today + "," + gr2.InvoiceNo + "@" + today
	for _, c := range []struct {
		name                string
		sale                *domain.IssueResult
		saft, detail, paper string
	}{
		{"two GR", fromGR, bothDated, both, both},
		{"corrected", fixed, fromGR.InvoiceNo + "@" + today + "," + bothDated, both, both},
		{"recovered GR", fromOld, "abc/00007@2026-02-20", "abc/00007", "abc/00007"},
		{"PF", fromPF, pf.InvoiceNo + "@" + today, pf.InvoiceNo, pf.InvoiceNo},
		{"CM", fromCM, cm.InvoiceNo + "@" + today, cm.InvoiceNo, ""},
		{"no source", plain, "", "", ""},
	} {
		mustEqual(t, c.name+" in SAF-T", inSAFT[c.sale.InvoiceNo], c.saft)
		det, err := svc.GetInvoiceDetail(c.sale.DocumentID)
		if err != nil {
			t.Fatal(err)
		}
		mustEqual(t, c.name+" detail", strings.Join(det.SourceInvoiceNos, ","), c.detail)
		mustEqual(t, c.name+" on paper", queryText(t, db, `SELECT IFNULL((SELECT group_concat(value) FROM json_each(payload_json, '$.compliance.source_document_nos')), '')
			FROM local_print_jobs WHERE invoice_id = ? AND print_purpose = 'ORIGINAL'`, c.sale.DocumentID), c.paper)
	}
	if to := os.Getenv("SAFT_XSD_FIXTURE_OUT"); to != "" {
		if err := os.WriteFile(to, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
