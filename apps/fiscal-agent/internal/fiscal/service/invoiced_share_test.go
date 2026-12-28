package service_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
)

// A PF or CM may be invoiced in parts (people paying separately), never for more than its total.
func TestPFAndCMAreNotInvoicedTwice(t *testing.T) {
	for _, docType := range []string{"PF", "CM"} {
		t.Run(docType, func(t *testing.T) {
			db, svc := seedConsulta(t)
			if err := db.UpsertActiveSeries("store-demo-001", "PF", "PF2026DEMO01", "PFVAL1234", 2026); err != nil {
				t.Fatal(err)
			}
			src, err := issueOrder(svc, manualOrder("src", docType)) // 2 × 10.00
			if err != nil {
				t.Fatal(err)
			}
			n := 0
			invoice := func(qty string) (*domain.IssueResult, error) {
				n++
				in := manualOrder(fmt.Sprintf("sale-%d", n), "FT")
				in.Lines[0].Quantity = qty
				if docType == "PF" {
					in.ProformaID = src.DocumentID
				} else {
					in.ConsultaIDs = []string{src.DocumentID}
				}
				return issueOrder(svc, in)
			}
			mustIssue := func(qty string) *domain.IssueResult {
				t.Helper()
				res, err := invoice(qty)
				if err != nil {
					t.Fatal(err)
				}
				return res
			}
			refused := func(qty, code string) {
				t.Helper()
				_, err := invoice(qty)
				wantCode(t, err, code)
			}
			share := func(done, left string, offered bool) {
				t.Helper()
				d, err := svc.GetInvoiceDetail(src.DocumentID)
				if err != nil || d.InvoicedGrossTotal != done || d.RemainingToInvoice != left || d.CanIssueSaleFrom != offered {
					t.Fatalf("invoiced %q left %q offered %v (%v)", d.InvoicedGrossTotal, d.RemainingToInvoice, d.CanIssueSaleFrom, err)
				}
			}

			share("", "", true)
			refused("3", refusal.SourceOverRemaining)
			mustEqual(t, "a refused sale takes no number", queryText(t, db, `SELECT last_number FROM series WHERE document_type = 'FT'`), "0")
			mustIssue("1")
			share("10.00", "10.00", true)
			refused("2", refusal.SourceOverRemaining)
			second := mustIssue("1")
			share("20.00", "0.00", false)
			refused("1", refusal.SourceFullyInvoiced)

			fixed, err := correct(svc, "fix", second.DocumentID, "503504564", "Outra Lda")
			if err != nil {
				t.Fatalf("a wrong buyer can still be corrected: %v", err)
			}
			share("20.00", "0.00", false)
			if _, err := annul(svc, "annul", fixed.DocumentID); err != nil {
				t.Fatal(err)
			}
			share("10.00", "10.00", true)

			third := mustIssue("1")
			share("20.00", "0.00", false)
			if _, err := credit(svc, "nc", third.DocumentID, byQty("1")); err != nil {
				t.Fatal(err)
			}
			share("10.00", "10.00", true)
			mustIssue("1")
			refused("1", refusal.SourceFullyInvoiced)
		})
	}
}

// Two tills press "issue" for the same bill at the same moment: one invoice.
func TestSameBillFromTwoTills(t *testing.T) {
	db, svc := seedConsulta(t)
	cm, err := issueOrder(svc, manualOrder("src", "CM"))
	if err != nil {
		t.Fatal(err)
	}
	errs := make([]error, 6)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			in := manualOrder(fmt.Sprintf("till-%d", i), "FT")
			in.ConsultaIDs = []string{cm.DocumentID}
			_, errs[i] = issueOrder(svc, in)
		}()
	}
	wg.Wait()
	var refusedAs []string
	for _, err := range errs {
		if err != nil {
			if refusal.As(err) == nil {
				t.Fatalf("not refused cleanly: %v", err)
			}
			refusedAs = append(refusedAs, refusal.As(err).Code)
		}
	}
	mustEqual(t, "invoices", queryText(t, db, `SELECT COUNT(*) FROM invoices WHERE document_type = 'FT'`), "1")
	mustEqual(t, "others", strings.Join(refusedAs, ","), strings.TrimSuffix(strings.Repeat(refusal.SourceFullyInvoiced+",", 5), ","))
}
