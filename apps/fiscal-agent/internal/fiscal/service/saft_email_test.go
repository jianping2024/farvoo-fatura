package service

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/fiscalsigning"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

func TestEmailSAFT_ZipsXMLVerifiesChecksumAndAudits(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "fiscal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	xmlContent := []byte("<?xml version=\"1.0\" encoding=\"Windows-1252\"?><AuditFile><Header/></AuditFile>")
	xmlPath := filepath.Join(dir, "saft_517535009_2026-11.xml")
	if err := os.WriteFile(xmlPath, xmlContent, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(xmlContent)
	sha := hex.EncodeToString(sum[:])

	row, err := db.InsertSAFTExport(store.InsertSAFTExportInput{
		ID: "exp-1", StoreID: "store-1", TaxpayerNIF: "517535009",
		PeriodYear: 2026, PeriodMonth: 11,
		StartDate: "2026-11-01", EndDate: "2026-11-30",
		FileName: "saft_517535009_2026-11.xml", FilePath: xmlPath, FileSHA256: sha,
		InvoiceCount: 12, ValidationStatus: "VALID", CreatedBy: "op-admin",
	})
	if err != nil {
		t.Fatal(err)
	}

	var got fiscalsigning.SAFTEmailRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/print-agent/saft-email" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-jwt" {
			t.Fatalf("unexpected auth header: %s", r.Header.Get("Authorization"))
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true, "provider": "ops_relay", "provider_message_id": "msg-123", "file_name": got.FileName,
		})
	}))
	defer srv.Close()

	svc := New(db, nil, nil, dir, "store-1")
	svc.SetCloudProvision(CloudProvision{APIBase: srv.URL, JWT: "test-jwt"})

	res, err := svc.EmailSAFT(context.Background(), EmailSAFTInput{
		ExportID: row.ID, To: " Accountant@Example.PT ", OperatorID: "op-owner",
	})
	if err != nil {
		t.Fatalf("EmailSAFT failed: %v", err)
	}
	if !res.OK || res.To != "accountant@example.pt" || res.FileName != "saft_517535009_2026-11.zip" || res.Provider != "ops_relay" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if got.FileSHA256 != sha || got.InvoiceCount != 12 {
		t.Fatalf("unexpected metadata: %+v", got)
	}

	zipBytes, err := base64.StdEncoding.DecodeString(got.ZipBase64)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatal(err)
	}
	if len(zr.File) != 1 || zr.File[0].Name != "saft_517535009_2026-11.xml" {
		t.Fatalf("unexpected zip entries: %d", len(zr.File))
	}
	rc, err := zr.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	extracted, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(extracted, xmlContent) {
		t.Fatalf("extracted XML mismatch")
	}

	var auditCount int
	_ = db.SQL.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='EMAIL_SAFT' AND entity_id=?`, row.ID).Scan(&auditCount)
	if auditCount != 1 {
		t.Fatalf("expected 1 EMAIL_SAFT audit row, got %d", auditCount)
	}
}

func TestEmailSAFT_RejectsUnpairedAndBadChecksum(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "fiscal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	xmlPath := filepath.Join(dir, "saft.xml")
	if err := os.WriteFile(xmlPath, []byte("<AuditFile/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	row, _ := db.InsertSAFTExport(store.InsertSAFTExportInput{
		ID: "exp-2", StoreID: "store-1", TaxpayerNIF: "517535009",
		PeriodYear: 2026, PeriodMonth: 11,
		StartDate: "2026-11-01", EndDate: "2026-11-30",
		FileName: "saft.xml", FilePath: xmlPath, FileSHA256: "0000000000000000000000000000000000000000000000000000000000000000",
		ValidationStatus: "VALID", CreatedBy: "op-admin",
	})

	svc := New(db, nil, nil, dir, "store-1")
	_, err = svc.EmailSAFT(context.Background(), EmailSAFTInput{ExportID: row.ID, To: "a@b.pt"})
	var ce *CodedError
	if !errors.As(err, &ce) || ce.Code != ErrCodeCloudNotPaired {
		t.Fatalf("expected cloud_not_paired, got %v", err)
	}

	svc.SetCloudProvision(CloudProvision{APIBase: "http://127.0.0.1:1", JWT: "jwt"})
	_, err = svc.EmailSAFT(context.Background(), EmailSAFTInput{ExportID: row.ID, To: "a@b.pt"})
	if !errors.As(err, &ce) || ce.Code != ErrCodeSAFTIntegrityError {
		t.Fatalf("expected checksum mismatch, got %v", err)
	}
}
