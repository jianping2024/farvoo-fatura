package fiscalsigning

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// SAFTEmailRequest is the payload sent to /api/print-agent/saft-email.
type SAFTEmailRequest struct {
	To               string `json:"to"`
	ExportID         string `json:"export_id"`
	FileName         string `json:"file_name"`
	ZipBase64        string `json:"zip_base64"`
	StartDate        string `json:"start_date"`
	EndDate          string `json:"end_date"`
	TaxpayerNIF      string `json:"taxpayer_nif,omitempty"`
	InvoiceCount     int    `json:"invoice_count"`
	FileSHA256       string `json:"file_sha256,omitempty"`
	ValidationStatus string `json:"validation_status,omitempty"`
}

// SAFTEmailResponse is returned by /api/print-agent/saft-email on success.
type SAFTEmailResponse struct {
	OK                bool   `json:"ok"`
	Provider          string `json:"provider"`
	ProviderMessageID string `json:"provider_message_id"`
	FileName          string `json:"file_name"`
}

// SAFTEmailError carries the structured cloud error code and HTTP status.
type SAFTEmailError struct {
	Status        int
	Code          string
	RetryAfterSec int
}

func (e *SAFTEmailError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("saft_email: %d %s", e.Status, e.Code)
	}
	return fmt.Sprintf("saft_email: %d", e.Status)
}

// SendSAFTEmail POSTs a zipped SAF-T (PT) file to the store's Farvoo API email endpoint.
// Cloud stores deliver directly via Resend; on-prem stores relay through Central Ops.
func (c *Client) SendSAFTEmail(ctx context.Context, payload SAFTEmailRequest) (*SAFTEmailResponse, error) {
	if c == nil || strings.TrimSpace(c.APIBase) == "" || strings.TrimSpace(c.JWT) == "" {
		return nil, fmt.Errorf("fiscalsigning: client not configured")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	url := strings.TrimRight(c.APIBase, "/") + "/api/print-agent/saft-email"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.JWT)
	res, err := c.http().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var errBody struct {
			Error         string `json:"error"`
			RetryAfterSec int    `json:"retry_after_sec"`
		}
		_ = json.Unmarshal(raw, &errBody)
		code := strings.TrimSpace(errBody.Error)
		if code == "" {
			code = "email_unavailable"
		}
		return nil, &SAFTEmailError{
			Status:        res.StatusCode,
			Code:          code,
			RetryAfterSec: errBody.RetryAfterSec,
		}
	}
	var out SAFTEmailResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
