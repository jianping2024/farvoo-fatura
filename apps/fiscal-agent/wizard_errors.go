package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// Codes a wizard page can receive in "error_code". Each one has its words, in every language,
// under err_<code> in ui_i18n.go; MesaWizardUI.formatError is the ONLY place that shows them.
const (
	wizRequestIncomplete = "request_incomplete"
	wizAgentStarting     = "agent_starting"
	wizNotPaired         = "not_paired"
	wizAgentRevoked      = "agent_revoked"
	wizAPIBaseInvalid    = "api_base_invalid"
	wizPairCodeFormat    = "pair_code_format"
	wizPairCodeInvalid   = "pair_code_invalid"
	wizPairCodeUsed      = "pair_code_used"
	wizRateLimited       = "rate_limited"
	wizCloudUnreachable  = "cloud_unreachable"
	wizCloudFailed       = "cloud_failed"
	wizConfigSaveFailed  = "config_save_failed"
	wizPrinterInvalid    = "printer_invalid"
	wizPrinterScanFailed = "printer_scan_failed"
	wizTestNeedsPrinter  = "test_needs_printer"
	wizTestPrintFailed   = "test_print_failed"
	wizStationConflict   = "station_mapping_conflict"
)

// wizardError is a failure with a code the page can explain; Err is technical detail for the log.
type wizardError struct {
	Code string
	Err  error
}

func (e *wizardError) Error() string {
	if e.Err != nil {
		return e.Code + ": " + e.Err.Error()
	}
	return e.Code
}

func (e *wizardError) Unwrap() error { return e.Err }

func wizErr(code string, err error) error { return &wizardError{Code: code, Err: err} }

// cloudHTTPError is a non-2xx answer from the cloud. Code is its machine code, when it sent one.
type cloudHTTPError struct {
	Status int
	Code   string
	Body   string
}

func (e *cloudHTTPError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.Status, e.Body) }

func newCloudHTTPError(status int, body []byte) error {
	var payload struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	_ = json.Unmarshal(body, &payload)
	code := payload.Code
	if code == "" {
		code = payload.Error
	}
	return &cloudHTTPError{Status: status, Code: code, Body: string(body)}
}

// cloudErrorCode names why a call to the cloud failed.
func cloudErrorCode(err error) string {
	var he *cloudHTTPError
	var rse *RoutingSyncError
	switch {
	case errors.As(err, &he):
		switch {
		case he.Status == http.StatusUnauthorized:
			return wizAgentRevoked
		case he.Status == http.StatusTooManyRequests || he.Code == wizRateLimited:
			return wizRateLimited
		}
		return wizCloudFailed
	case errors.As(err, &rse):
		switch rse.Code {
		case wizStationConflict:
			return wizStationConflict
		case "unauthorized":
			return wizAgentRevoked
		}
		return wizCloudFailed
	}
	return wizCloudUnreachable
}

// claimErrorCode names why pairing failed.
func claimErrorCode(err error) string {
	var he *cloudHTTPError
	if errors.As(err, &he) {
		switch {
		case he.Code == "code_already_used":
			return wizPairCodeUsed
		case strings.HasPrefix(he.Code, "invalid"), he.Status == http.StatusNotFound, he.Status == http.StatusUnauthorized:
			return wizPairCodeInvalid
		}
	}
	return cloudErrorCode(err)
}

// writeWizardError is the ONLY wizard failure reply: the page gets the code, the log gets the cause.
func writeWizardError(w http.ResponseWriter, c *config, status int, code string, cause error) {
	if cause != nil {
		agentLogTech(c, "log_wizard_error", code+": "+cause.Error())
	}
	writePairJSON(w, status, map[string]string{"error_code": code})
}
