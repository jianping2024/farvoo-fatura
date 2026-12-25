package billsync

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/domain"
)

func TestIngestAndAckLogsFailureAndSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	var buf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(origOut)

	p := &Puller{
		APIBase: srv.URL,
		JWT:     "test-jwt",
		Client:  srv.Client(),
		ProcessJob: func(ctx context.Context, job CloudJob) (*domain.IssueResult, error) {
			if job.ID == "job-fail" {
				return nil, NewIngestError(CodeSAFTTextInvalid, `line 3 "北京烤鸭": saft_name encoding`)
			}
			return &domain.IssueResult{InvoiceNo: "FT 2026/1", DocumentID: "doc-1"}, nil
		},
	}

	if err := p.ingestAndAck(context.Background(), CloudJob{ID: "job-fail"}); err != nil {
		t.Fatal(err)
	}
	if err := p.ingestAndAck(context.Background(), CloudJob{ID: "job-ok"}); err != nil {
		t.Fatal(err)
	}

	logged := buf.String()
	for _, want := range []string{
		"bill-sync: job=job-fail failed code=saft_text_invalid error=line 3 \"北京烤鸭\": saft_name encoding",
		"bill-sync: job=job-ok succeeded invoice_no=FT 2026/1 document_id=doc-1",
	} {
		if !strings.Contains(logged, want) {
			t.Fatalf("missing log %q in:\n%s", want, logged)
		}
	}
}
