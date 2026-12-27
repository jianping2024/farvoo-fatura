package service

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"path/filepath"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/fiscalsigning"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
)

const (
	ErrCodeEmailUnavailable   = "email_unavailable"
	ErrCodeEmailInvalid       = "invalid_email"
	ErrCodeEmailTooLarge      = "attachment_too_large"
	ErrCodeSAFTIntegrityError = "saft_file_integrity_mismatch"
	saftEmailMaxZipBytes      = 10 * 1024 * 1024
	saftEmailTimeout          = 40 * time.Second
)

// EmailSAFTInput is the input for FiscalService.EmailSAFT.
type EmailSAFTInput struct {
	ExportID   string
	To         string
	OperatorID string
}

// EmailSAFTResult is the API response for sending a SAF-T ZIP by email.
type EmailSAFTResult struct {
	OK                bool   `json:"ok"`
	ExportID          string `json:"export_id"`
	To                string `json:"to"`
	FileName          string `json:"file_name"`
	ZipBytes          int    `json:"zip_bytes"`
	Provider          string `json:"provider"`
	ProviderMessageID string `json:"provider_message_id,omitempty"`
}

func normalizeSingleEmail(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 254 {
		return "", coded(ErrCodeEmailInvalid, "valid email address required")
	}
	addr, err := mail.ParseAddress(trimmed)
	if err != nil || addr.Address != trimmed {
		return "", coded(ErrCodeEmailInvalid, "valid email address required")
	}
	return strings.ToLower(addr.Address), nil
}

func zipSingleFile(innerName string, data []byte) (string, []byte, error) {
	base := filepath.Base(strings.TrimSpace(innerName))
	if base == "" || base == "." || base == "/" {
		return "", nil, refusal.New(refusal.RequestIncomplete, "invalid export file name")
	}
	zipName := strings.TrimSuffix(base, filepath.Ext(base)) + ".zip"

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	hdr := &zip.FileHeader{
		Name:     base,
		Method:   zip.Deflate,
		Modified: time.Now().UTC(),
	}
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return "", nil, err
	}
	if _, err := w.Write(data); err != nil {
		return "", nil, err
	}
	if err := zw.Close(); err != nil {
		return "", nil, err
	}
	return zipName, buf.Bytes(), nil
}

// EmailSAFT zips an archived SAF-T (PT) XML export and relays it through the store's Farvoo API
// (/api/print-agent/saft-email), which routes cloud stores to Resend and on-prem stores to Central Ops.
func (s *FiscalService) EmailSAFT(ctx context.Context, in EmailSAFTInput) (*EmailSAFTResult, error) {
	to, err := normalizeSingleEmail(in.To)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(s.cloud.APIBase) == "" || strings.TrimSpace(s.cloud.JWT) == "" {
		return nil, coded(ErrCodeCloudNotPaired, "store cloud connection not configured")
	}
	row, xmlBytes, err := s.GetSAFTExportFile(in.ExportID)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(xmlBytes)
	actualSHA := hex.EncodeToString(sum[:])
	if row.FileSHA256 != "" && !strings.EqualFold(row.FileSHA256, actualSHA) {
		return nil, coded(ErrCodeSAFTIntegrityError, "archived SAF-T file checksum mismatch")
	}

	zipName, zipBytes, err := zipSingleFile(row.FileName, xmlBytes)
	if err != nil {
		return nil, err
	}
	if len(zipBytes) > saftEmailMaxZipBytes {
		return nil, coded(ErrCodeEmailTooLarge, "SAF-T ZIP exceeds email attachment limit")
	}

	client := &fiscalsigning.Client{
		APIBase: s.cloud.APIBase,
		JWT:     s.cloud.JWT,
		Client:  &http.Client{Timeout: saftEmailTimeout},
	}
	resp, err := client.SendSAFTEmail(ctx, fiscalsigning.SAFTEmailRequest{
		To:               to,
		ExportID:         row.ID,
		FileName:         zipName,
		ZipBase64:        base64.StdEncoding.EncodeToString(zipBytes),
		StartDate:        row.StartDate,
		EndDate:          row.EndDate,
		TaxpayerNIF:      row.TaxpayerNIF,
		InvoiceCount:     row.InvoiceCount,
		FileSHA256:       actualSHA,
		ValidationStatus: row.ValidationStatus,
	})
	opID := in.OperatorID
	if opID == "" {
		opID = "op-demo-cashier"
	}
	if err != nil {
		var se *fiscalsigning.SAFTEmailError
		code := ErrCodeEmailUnavailable
		if errors.As(err, &se) {
			code = se.Code
			if se.RetryAfterSec > 0 {
				_ = s.db.InsertAuditLog(opID, "EMAIL_SAFT_FAILED", "saft_exports", row.ID,
					fmt.Sprintf(`{"to":%q,"file_name":%q,"error":%q}`, to, zipName, code))
				return nil, coded(code, fmt.Sprintf("email failed: %s (retry in %ds)", code, se.RetryAfterSec))
			}
		}
		_ = s.db.InsertAuditLog(opID, "EMAIL_SAFT_FAILED", "saft_exports", row.ID,
			fmt.Sprintf(`{"to":%q,"file_name":%q,"error":%q}`, to, zipName, code))
		return nil, coded(code, "email send failed: "+code)
	}

	_ = s.db.InsertAuditLog(opID, "EMAIL_SAFT", "saft_exports", row.ID,
		fmt.Sprintf(`{"to":%q,"file_name":%q,"zip_bytes":%d,"provider":%q,"provider_message_id":%q}`,
			to, zipName, len(zipBytes), resp.Provider, resp.ProviderMessageID))

	return &EmailSAFTResult{
		OK:                true,
		ExportID:          row.ID,
		To:                to,
		FileName:          zipName,
		ZipBytes:          len(zipBytes),
		Provider:          resp.Provider,
		ProviderMessageID: resp.ProviderMessageID,
	}, nil
}
