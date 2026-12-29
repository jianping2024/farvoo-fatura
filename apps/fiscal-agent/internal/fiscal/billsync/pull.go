package billsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/domain"
)

var defaultHTTPClient = &http.Client{Timeout: 30 * time.Second}

// Puller fetches pending bill syncs and acks — ONLY cloud HTTP client for bill sync.
type Puller struct {
	APIBase string
	JWT     string
	Client  *http.Client
	// ProcessJob issues or reprints one job (service.ProcessBillSyncJob); its document is acked back.
	ProcessJob func(ctx context.Context, job CloudJob) (*domain.IssueResult, error)
}

func (p *Puller) client() *http.Client {
	if p.Client != nil {
		return p.Client
	}
	return defaultHTTPClient
}

// PullAndIngest is the ONLY compensation/doorbell entry: GET pending → issue or reprint → ack.
func (p *Puller) PullAndIngest(ctx context.Context) (processed int, err error) {
	if p == nil || p.ProcessJob == nil {
		return 0, fmt.Errorf("billsync: puller not configured")
	}
	jobs, err := p.fetchPending(ctx)
	if err != nil {
		return 0, err
	}
	for _, job := range jobs {
		if err := p.ingestAndAck(ctx, job); errors.Is(err, ErrWait) {
			log.Printf("bill-sync: job=%s waits: %v", job.ID, err)
			continue
		} else if err != nil {
			return processed, err
		}
		processed++
	}
	return processed, nil
}

func (p *Puller) fetchPending(ctx context.Context) ([]CloudJob, error) {
	url := strings.TrimRight(p.APIBase, "/") + "/api/print-agent/pending-bill-syncs"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+p.JWT)
	res, err := p.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("pending-bill-syncs %s: %s", res.Status, string(raw))
	}
	var out struct {
		Jobs []CloudJob `json:"jobs"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Jobs, nil
}

func (p *Puller) ingestAndAck(ctx context.Context, job CloudJob) error {
	res, err := p.ProcessJob(ctx, job)
	if errors.Is(err, ErrWait) {
		return err
	}
	if err != nil {
		code, msg := CodePersistFailed, err.Error()
		if ie := AsIngestError(err); ie != nil {
			code, msg = ie.Code, ie.Message
		}
		log.Printf("bill-sync: job=%s failed code=%s error=%s", job.ID, code, msg)
		return p.ack(ctx, job.ID, "failed", code, msg, "", "")
	}
	log.Printf("bill-sync: job=%s succeeded invoice_no=%s document_id=%s", job.ID, res.InvoiceNo, res.DocumentID)
	return p.ack(ctx, job.ID, "succeeded", "", "", res.InvoiceNo, res.DocumentID)
}

func (p *Puller) ack(ctx context.Context, jobID, status, errCode, errMsg, invoiceNo, documentID string) error {
	body := map[string]any{"status": status}
	if errCode != "" {
		body["error_code"] = errCode
	}
	if errMsg != "" {
		body["error_message"] = errMsg
	}
	if invoiceNo != "" {
		body["invoice_no"] = invoiceNo
	}
	if documentID != "" {
		body["document_id"] = documentID
	}
	raw, _ := json.Marshal(body)
	url := strings.TrimRight(p.APIBase, "/") + "/api/print-agent/bill-syncs/" + jobID + "/ack"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.JWT)
	res, err := p.client().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("bill-sync ack %s: %s", res.Status, string(b))
	}
	return nil
}
