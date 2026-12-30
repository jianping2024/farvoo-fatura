package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/billsync"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/software"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// HandlerDeps groups dependencies for HTTP handlers.
type HandlerDeps struct {
	Fiscal            *service.FiscalService
	StoreID           string
	DataDir           string
	Sessions          *SessionManager
	StationPrintersFn func() map[string]string // live Agent station_printers; may be nil
	StationMetaFn     func() []StationMeta     // cloud print_stations; may be nil
	UILocaleGet       func() string            // live ui_locale; nil → zh
	UILocaleSet       func(string) error       // persist ui_locale; required for PUT
	LanAccessGet      func() (LanAccessSnapshot, error)
	LanAccessSet      func(allow bool) (LanAccessSnapshot, error)
	CashDrawerPinGet  func() int
	CashDrawerPinSet  func(pin int) error
	PrintBytesFn      func(printerRaw string, data []byte) error // Agent / fiscal-local physical out
}

// Mount registers fiscal local routes. Prefix: /local/v1
// deps.Sessions must be set by bootstrap.StartCore (ONLY session manager construction site).
func Mount(mux *http.ServeMux, deps HandlerDeps) error {
	if deps.Sessions == nil {
		return fmt.Errorf("api: Sessions required (use bootstrap.StartCore)")
	}
	registerFiscalRoutes(mux, deps)
	return nil
}

var allowedBeforePINChange = map[string]bool{
	"/local/v1/setup/change-pin": true,
	"/local/v1/setup/logout":     true,
}

func (deps HandlerDeps) guardAuto(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		mode := routeAuthFor(r)
		if mode == authPublic {
			h(w, r)
			return
		}
		sess, err := deps.Sessions.ParseRequest(r)
		if err != nil || sess == nil {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "session required")
			return
		}
		ctx, ok := deps.sessionContext(w, r, sess)
		if !ok {
			return
		}
		sess = SessionFromContext(ctx)
		if !roleAllowed(mode, sess.Role) {
			forbiddenRole(w, mode)
			return
		}
		// Sole LAN terminal gate for every authenticated route (loopback exempt).
		if !deps.requireActiveLANTerminal(w, r) {
			return
		}
		// A PIN somebody else chose opens nothing until its owner has changed it.
		if sess.PINMustChange && !allowedBeforePINChange[r.URL.Path] {
			writeErr(w, http.StatusForbidden, "pin_change_required", "change the pin first")
			return
		}
		deps.Sessions.Renew(w, r, *sess)
		h(w, r.WithContext(ctx))
	}
}

func registerFiscalRoutes(mux *http.ServeMux, deps HandlerDeps) {
	g := deps.guardAuto
	mux.HandleFunc("GET /local/v1/health", g(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "module": "fiscal", "version": software.Version()})
	}))
	mux.HandleFunc("GET /local/v1/clock", g(func(w http.ResponseWriter, r *http.Request) {
		handleGetClock(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/clock/confirm", g(func(w http.ResponseWriter, r *http.Request) {
		handleConfirmClock(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/setup/status", g(func(w http.ResponseWriter, r *http.Request) {
		handleSetupStatus(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/setup/ui-locale", g(func(w http.ResponseWriter, r *http.Request) {
		handleGetUILocale(w, r, deps)
	}))
	mux.HandleFunc("PUT /local/v1/setup/ui-locale", g(func(w http.ResponseWriter, r *http.Request) {
		handlePutUILocale(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/setup/lan-access", g(func(w http.ResponseWriter, r *http.Request) {
		handleGetLanAccess(w, r, deps)
	}))
	mux.HandleFunc("PUT /local/v1/setup/lan-access", g(func(w http.ResponseWriter, r *http.Request) {
		handlePutLanAccess(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/setup/cash-drawer", g(func(w http.ResponseWriter, r *http.Request) {
		handleGetCashDrawer(w, r, deps)
	}))
	mux.HandleFunc("PUT /local/v1/setup/cash-drawer", g(func(w http.ResponseWriter, r *http.Request) {
		handlePutCashDrawer(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/cash-drawer/open", g(func(w http.ResponseWriter, r *http.Request) {
		handleOpenCashDrawer(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/setup/taxpayer", g(func(w http.ResponseWriter, r *http.Request) {
		handleGetTaxpayer(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/setup/at-credentials", g(func(w http.ResponseWriter, r *http.Request) {
		handleGetATCredentials(w, r, deps)
	}))
	mux.HandleFunc("PUT /local/v1/setup/taxpayer", g(func(w http.ResponseWriter, r *http.Request) {
		handleUpsertTaxpayer(w, r, deps)
	}))
	mux.HandleFunc("PUT /local/v1/setup/at-credentials", g(func(w http.ResponseWriter, r *http.Request) {
		handleUpsertAT(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/setup/series/register", g(func(w http.ResponseWriter, r *http.Request) {
		handleRegisterSeries(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/setup/series", g(func(w http.ResponseWriter, r *http.Request) {
		handleListSeries(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/setup/series/close", g(func(w http.ResponseWriter, r *http.Request) {
		handleCloseSeries(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/setup/activate", g(func(w http.ResponseWriter, r *http.Request) {
		handleActivate(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/setup/activate-from-cloud", g(func(w http.ResponseWriter, r *http.Request) {
		handleActivateFromCloud(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/setup/operators", g(func(w http.ResponseWriter, r *http.Request) {
		handleListOperators(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/setup/operators/manage", g(func(w http.ResponseWriter, r *http.Request) {
		handleListOperatorsManage(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/setup/bootstrap-owner", g(func(w http.ResponseWriter, r *http.Request) {
		handleBootstrapOwner(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/setup/login", g(func(w http.ResponseWriter, r *http.Request) {
		handleLogin(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/setup/logout", g(func(w http.ResponseWriter, r *http.Request) {
		handleLogout(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/setup/change-pin", g(func(w http.ResponseWriter, r *http.Request) {
		handleChangePIN(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/setup/terminals/pair", g(func(w http.ResponseWriter, r *http.Request) {
		handleTerminalPair(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/setup/terminals/summary", g(func(w http.ResponseWriter, r *http.Request) {
		handleTerminalSummary(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/setup/terminals", g(func(w http.ResponseWriter, r *http.Request) {
		handleListTerminals(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/setup/terminals/allow-next", g(func(w http.ResponseWriter, r *http.Request) {
		handleAllowNextTerminal(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/setup/terminals/{terminalId}/revoke", g(func(w http.ResponseWriter, r *http.Request) {
		handleRevokeTerminal(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/setup/terminals/{terminalId}/activate", g(func(w http.ResponseWriter, r *http.Request) {
		handleActivateTerminal(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/setup/terminals/{terminalId}/delete", g(func(w http.ResponseWriter, r *http.Request) {
		handleDeleteTerminal(w, r, deps)
	}))
	mux.HandleFunc("PUT /local/v1/setup/terminals/{terminalId}/station", g(func(w http.ResponseWriter, r *http.Request) {
		handleSetTerminalStation(w, r, deps)
	}))
	mux.HandleFunc("PUT /local/v1/setup/terminals/{terminalId}/label", g(func(w http.ResponseWriter, r *http.Request) {
		handleSetTerminalLabel(w, r, deps)
	}))
	mux.HandleFunc("PUT /local/v1/setup/print-station/local", g(func(w http.ResponseWriter, r *http.Request) {
		handleSetLocalPrintStation(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/setup/print-station", g(func(w http.ResponseWriter, r *http.Request) {
		handleGetEffectivePrintStation(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/setup/print-templates/presets", g(func(w http.ResponseWriter, r *http.Request) {
		handleListPrintTemplatePresets(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/setup/print-templates/active", g(func(w http.ResponseWriter, r *http.Request) {
		handleGetActivePrintTemplate(w, r, deps)
	}))
	mux.HandleFunc("PUT /local/v1/setup/print-templates/active", g(func(w http.ResponseWriter, r *http.Request) {
		handlePutActivePrintTemplate(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/setup/print-templates/reset", g(func(w http.ResponseWriter, r *http.Request) {
		handleResetActivePrintTemplate(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/setup/print-templates/test-print", g(func(w http.ResponseWriter, r *http.Request) {
		handleTestPrintTemplate(w, r, deps)
	}))
	mux.HandleFunc("PUT /local/v1/setup/terminals/max", g(func(w http.ResponseWriter, r *http.Request) {
		handleSetTerminalMax(w, r, deps)
	}))
	mux.HandleFunc("PUT /local/v1/setup/operator", g(func(w http.ResponseWriter, r *http.Request) {
		handleOperator(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/setup/backup", g(func(w http.ResponseWriter, r *http.Request) {
		handleBackupFiscalDB(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/setup/backups", g(func(w http.ResponseWriter, r *http.Request) {
		handleListBackups(w, r, deps)
	}))
	mux.HandleFunc("PUT /local/v1/setup/backup-folder", g(func(w http.ResponseWriter, r *http.Request) {
		handleSetBackupFolder(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/setup/restore", g(func(w http.ResponseWriter, r *http.Request) {
		handleRestoreBackup(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/setup/integrity/seen", g(func(w http.ResponseWriter, r *http.Request) {
		handleIntegritySeen(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/setup/integrity/anomaly", g(func(w http.ResponseWriter, _ *http.Request) {
		handleAnomaly(w, deps)
	}))
	mux.HandleFunc("POST /local/v1/setup/integrity/report", g(func(w http.ResponseWriter, r *http.Request) {
		handleImportReport(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/setup/integrity/verify", g(func(w http.ResponseWriter, r *http.Request) {
		handleVerifyIntegrity(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/setup/prepare-swap", g(func(w http.ResponseWriter, r *http.Request) {
		handlePrepareSwap(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/audit-log", g(func(w http.ResponseWriter, r *http.Request) {
		handleListAuditLog(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/fiscal-documents", g(func(w http.ResponseWriter, r *http.Request) {
		handleIssue(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/fiscal-documents/manual", g(func(w http.ResponseWriter, r *http.Request) {
		handleIssueManualFT(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/products", g(func(w http.ResponseWriter, r *http.Request) {
		handleListProducts(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/products/lookup", g(func(w http.ResponseWriter, r *http.Request) {
		handleLookupProduct(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/products", g(func(w http.ResponseWriter, r *http.Request) {
		handleUpsertProduct(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/products/tax-exemption", g(func(w http.ResponseWriter, r *http.Request) {
		handleSetProductTaxExemption(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/vat-exemptions", g(func(w http.ResponseWriter, r *http.Request) {
		handleListVATExemptions(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/customers", g(func(w http.ResponseWriter, r *http.Request) {
		handleListCustomers(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/customers", g(func(w http.ResponseWriter, r *http.Request) {
		handleUpsertCustomer(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/fiscal-documents", g(func(w http.ResponseWriter, r *http.Request) {
		handleListFiscalDocuments(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/delivery-notes/linkable", g(func(w http.ResponseWriter, r *http.Request) {
		handleListLinkableDeliveryNotes(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/fiscal-documents/revenue-summary", g(func(w http.ResponseWriter, r *http.Request) {
		handleFiscalDocumentRevenueSummary(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/fiscal-documents/{documentId}", g(func(w http.ResponseWriter, r *http.Request) {
		handleGetFiscalDocument(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/fiscal-documents/{documentId}/reprints", g(func(w http.ResponseWriter, r *http.Request) {
		handleReprint(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/fiscal-documents/{documentId}/email", g(func(w http.ResponseWriter, r *http.Request) {
		handleEmailFiscalDocument(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/fiscal-documents/{documentId}/email/history", g(func(w http.ResponseWriter, r *http.Request) {
		handleListFiscalDocumentEmails(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/fiscal-documents/{documentId}/credit-notes", g(func(w http.ResponseWriter, r *http.Request) {
		handleCreditNote(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/fiscal-documents/{documentId}/debit-notes", g(func(w http.ResponseWriter, r *http.Request) {
		handleDebitNote(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/fiscal-documents/{documentId}/receipts", g(func(w http.ResponseWriter, r *http.Request) {
		handleReceipt(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/fiscal-documents/{documentId}/correct", g(func(w http.ResponseWriter, r *http.Request) {
		handleCorrectSale(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/fiscal-documents/{documentId}/annul", g(func(w http.ResponseWriter, r *http.Request) {
		handleAnnulDocument(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/fiscal-documents/{documentId}/at-report", g(func(w http.ResponseWriter, r *http.Request) {
		handleMovementAT(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/saft/exports", g(func(w http.ResponseWriter, r *http.Request) {
		handleExportSAFT(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/saft/exports", g(func(w http.ResponseWriter, r *http.Request) {
		handleListSAFTExports(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/saft/exports/{exportId}", g(func(w http.ResponseWriter, r *http.Request) {
		handleGetSAFTExport(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/saft/exports/{exportId}/download", g(func(w http.ResponseWriter, r *http.Request) {
		handleDownloadSAFTExport(w, r, deps)
	}))
	mux.HandleFunc("POST /local/v1/saft/exports/{exportId}/email", g(func(w http.ResponseWriter, r *http.Request) {
		handleEmailSAFTExport(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/fiscal-documents/by-request/{requestId}", g(func(w http.ResponseWriter, r *http.Request) {
		handleGetByRequest(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/print-jobs/{printJobId}", g(func(w http.ResponseWriter, r *http.Request) {
		handleGetPrintJob(w, r, deps)
	}))
	mux.HandleFunc("GET /local/v1/printers", g(func(w http.ResponseWriter, r *http.Request) {
		handleListPrinters(w, r, deps)
	}))
	// Dev/UAT only: run the SAME PullAndIngest path as the doorbell, in-process.
	mux.HandleFunc("POST /local/v1/dev/bill-sync/pull", func(w http.ResponseWriter, r *http.Request) {
		handleDevBillSyncPull(w, r, deps)
	})
}

// handleDevBillSyncPull is the ONLY HTTP trigger for billsync.PullAndIngest (fiscal-local UAT).
// Gated by FISCAL_ALLOW_DEV_KEY=1. Uses FARVOO_API + FARVOO_JWT — same as production doorbell.
func handleDevBillSyncPull(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if os.Getenv("FISCAL_ALLOW_DEV_KEY") != "1" {
		writeErr(w, http.StatusForbidden, "dev_forbidden", "set FISCAL_ALLOW_DEV_KEY=1 for local UAT pull")
		return
	}
	if deps.Fiscal == nil || deps.Fiscal.DB() == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	apiBase := strings.TrimSpace(os.Getenv("FARVOO_API"))
	jwt := strings.TrimSpace(os.Getenv("FARVOO_JWT"))
	if apiBase == "" || jwt == "" {
		writeErr(w, http.StatusBadRequest, "farvoo_env_missing", "FARVOO_API and FARVOO_JWT required")
		return
	}
	n, err := (&billsync.Puller{
		APIBase: apiBase, JWT: jwt, ProcessJob: deps.Fiscal.ProcessBillSyncJob,
	}).PullAndIngest(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, "bill_sync_pull_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"processed": n})
}

func handleListPrinters(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	mapped := map[string]string{}
	if deps.StationPrintersFn != nil {
		mapped = deps.StationPrintersFn()
	}
	var meta []StationMeta
	if deps.StationMetaFn != nil {
		meta = deps.StationMetaFn()
	}
	stations := BuildPrinterStationList(mapped, meta)
	if stations == nil {
		stations = []PrinterStation{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"stations": stations})
}

// seriesRegistered is what a series registration adds to the status. The status has its own series_code
// (FT), so the new code has its own name.
type seriesRegistered struct {
	Code          string `json:"registered_series_code"`
	DocumentType  string `json:"document_type"`
	IdempotentHit bool   `json:"idempotent_hit"`
}

// writeSetupStatus is the ONLY full-status answer: GET /setup/status and every setting that changes it.
func writeSetupStatus(w http.ResponseWriter, deps HandlerDeps, storeID string, sess *Session, registered *seriesRegistered) {
	if sess == nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "operator session required")
		return
	}
	st, err := deps.Fiscal.SetupStatus(storeID, sess.OperatorID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "status_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, struct {
		*service.SetupStatus
		*seriesRegistered
	}{st, registered})
}

func handleSetupStatus(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	// Always agent store — ignore client store_id (no parallel-tenant leak via query).
	// Full status ONLY via sessionIfValidCookie (active+epoch); revoked → Public, never 401.
	if sess := deps.sessionIfValidCookie(r); sess != nil {
		writeSetupStatus(w, deps, deps.StoreID, sess, nil)
		return
	}
	st, err := deps.Fiscal.DB().GetSetupStatus(deps.StoreID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "status_failed", err.Error())
		return
	}
	entitled, opsProfile, paired := deps.Fiscal.OpsFiscalEntitled(r.Context())
	pub, err := BuildSetupStatusPublic(deps.StoreID, st, deps.Fiscal.DB(), entitled, paired, opsProfile)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "status_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pub)
}

func handleBackupFiscalDB(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	operatorID, ok := RequireOperatorID(w, r)
	if !ok {
		return
	}
	f, err := deps.Fiscal.BackupFiscalDB(operatorID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "backup_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"backup_path": f.Path, "bytes": f.Size})
}

func handleVerifyIntegrity(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	var body struct {
		OperatorID  string `json:"operator_id"`
		BlockOnFail *bool  `json:"block_on_fail"`
		HealOnPass  bool   `json:"heal_on_pass"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	block := true
	if body.BlockOnFail != nil {
		block = *body.BlockOnFail
	}
	id, ok := RequireOperatorID(w, r)
	if !ok {
		return
	}
	body.OperatorID = id
	rep, err := deps.Fiscal.VerifySeriesIntegrity(block, body.HealOnPass, body.OperatorID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "integrity_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func handlePrepareSwap(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	var body struct {
		OperatorID string `json:"operator_id"`
		Backup     *bool  `json:"backup"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	doBackup := true
	if body.Backup != nil {
		doBackup = *body.Backup
	}
	id, ok := RequireOperatorID(w, r)
	if !ok {
		return
	}
	body.OperatorID = id
	f, err := deps.Fiscal.PrepareMachineSwap(doBackup, body.OperatorID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "prepare_swap_failed", err.Error())
		return
	}
	st, _ := deps.Fiscal.DB().GetSetupStatus(deps.StoreID)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"backup_path":    f.Path,
		"backup_bytes":   f.Size,
		"activated_ok":   st != nil && st.ActivatedOK,
		"ready_to_issue": st != nil && st.ReadyToIssue,
		"next_steps": []string{
			"Copy backup_path to the new PC",
			"Stop Agent; replace fiscal.db with the backup (remove -wal/-shm if present)",
			"Start Agent: the database is checked and the move is recorded",
			"POST /local/v1/setup/activate-from-cloud (or local PEM in UAT)",
		},
	})
}

func handleUpsertTaxpayer(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	var body store.TaxpayerInput
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	storeID, ok := writeResolvedStoreID(w, deps, body.StoreID)
	if !ok {
		return
	}
	body.StoreID = storeID
	if err := deps.Fiscal.UpsertTaxpayer(body); err != nil {
		writeCoded(w, err)
		return
	}
	writeSetupStatus(w, deps, storeID, SessionFromContext(r.Context()), nil)
}

// handleGetTaxpayer returns saved taxpayer_settings so Admin edits real data, not HTML demo
// defaults (saving those would overwrite the store). Not configured → {}.
func handleGetTaxpayer(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	storeID, ok := writeResolvedStoreID(w, deps, r.URL.Query().Get("store_id"))
	if !ok {
		return
	}
	t, err := deps.Fiscal.DB().GetTaxpayerSettings(storeID)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusOK, map[string]any{})
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	locked, err := deps.Fiscal.DB().StoreNIFLocked(storeID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, struct {
		store.TaxpayerInput
		NIFLocked bool `json:"nif_locked"`
	}{store.TaxpayerInput{
		StoreID: t.StoreID, TaxRegistrationNumber: t.TaxRegistrationNumber, LegalName: t.LegalName,
		BusinessName: t.BusinessName, AddressDetail: t.AddressDetail, City: t.City, PostalCode: t.PostalCode,
		Country: t.Country, Timezone: t.Timezone, Email: t.Email,
	}, locked})
}

// handleGetATCredentials returns the saved AT username only — the password is never returned.
func handleGetATCredentials(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	storeID, ok := writeResolvedStoreID(w, deps, r.URL.Query().Get("store_id"))
	if !ok {
		return
	}
	c, err := deps.Fiscal.DB().GetATCredentials(storeID)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusOK, map[string]any{"password_set": false})
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"username": c.Username, "password_set": true})
}

func handleUpsertAT(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	var body struct {
		StoreID  string `json:"store_id"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	storeID, ok := writeResolvedStoreID(w, deps, body.StoreID)
	if !ok {
		return
	}
	if err := deps.Fiscal.UpsertATCredentials(storeID, body.Username, body.Password); err != nil {
		writeCoded(w, err)
		return
	}
	writeSetupStatus(w, deps, storeID, SessionFromContext(r.Context()), nil)
}

func handleRegisterSeries(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	var body struct {
		StoreID    string `json:"store_id"`
		SeriesCode string `json:"series_code"`
		DocType    string `json:"document_type"`
		Purpose    string `json:"purpose"`
		FiscalYear int    `json:"fiscal_year"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	storeID, ok := writeResolvedStoreID(w, deps, body.StoreID)
	if !ok {
		return
	}
	res, err := deps.Fiscal.RegisterSeries(r.Context(), service.SeriesRegisterRequest{
		StoreID: storeID, SeriesCode: body.SeriesCode, DocumentType: body.DocType, Purpose: body.Purpose, FiscalYear: body.FiscalYear,
	})
	if err != nil {
		writeCoded(w, err)
		return
	}
	writeSetupStatus(w, deps, storeID, SessionFromContext(r.Context()),
		&seriesRegistered{Code: res.SeriesCode, DocumentType: res.DocumentType, IdempotentHit: res.IdempotentHit})
}

func handleActivate(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	var body struct {
		StoreID              string `json:"store_id"`
		ProductPrivateKeyPEM string `json:"product_private_key_pem"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	storeID, ok := writeResolvedStoreID(w, deps, body.StoreID)
	if !ok {
		return
	}
	if err := deps.Fiscal.ActivateFiscal(storeID, body.ProductPrivateKeyPEM); err != nil {
		writeCoded(w, err)
		return
	}
	writeSetupStatus(w, deps, storeID, SessionFromContext(r.Context()), nil)
}

func handleActivateFromCloud(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	var body struct {
		StoreID string `json:"store_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	storeID, ok := writeResolvedStoreID(w, deps, body.StoreID)
	if !ok {
		return
	}
	if err := deps.Fiscal.ActivateFromCloud(r.Context(), storeID); err != nil {
		writeCoded(w, err)
		return
	}
	writeSetupStatus(w, deps, storeID, SessionFromContext(r.Context()), nil)
}

func handleListOperatorsManage(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	db := deps.Fiscal.DB()
	if db == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "db missing")
		return
	}
	rows, err := db.ListOperatorsForManage(deps.StoreID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	if rows == nil {
		rows = []store.OperatorManageRow{}
	}
	if s := SessionFromContext(r.Context()); s != nil && s.Role == "owner" {
		filtered := make([]store.OperatorManageRow, 0, len(rows))
		for _, row := range rows {
			if row.Role == "cashier" {
				filtered = append(filtered, row)
			}
		}
		rows = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{"operators": rows})
}

func setSessionCookieFromState(w http.ResponseWriter, deps HandlerDeps, operatorID string) {
	sm := deps.Sessions
	if sm == nil {
		return
	}
	st, err := deps.Fiscal.DB().GetOperatorSessionState(deps.StoreID, operatorID)
	if err != nil || st == nil || !st.Active {
		return
	}
	_ = sm.SetSessionCookie(w, Session{
		OperatorID:  operatorID,
		Role:        st.Role,
		DisplayName: st.DisplayName,
		Epoch:       st.SessionEpoch,
	})
}

func handleOperator(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	var body struct {
		ID          string `json:"id"`
		StoreID     string `json:"store_id"`
		Role        string `json:"role"`
		DisplayName string `json:"display_name"`
		PIN         string `json:"pin"`
		Active      *bool  `json:"active"`
		CanIssueNC  *bool  `json:"can_issue_nc"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	storeID, ok := writeResolvedStoreID(w, deps, body.StoreID)
	if !ok {
		return
	}
	body.StoreID = storeID
	if body.ID == "" {
		writeErr(w, http.StatusBadRequest, "id_required", "operator id required")
		return
	}
	actorRole := ""
	actorID := ""
	if s := SessionFromContext(r.Context()); s != nil {
		actorRole = s.Role
		actorID = s.OperatorID
	}
	touched := false
	if body.DisplayName != "" || body.Role != "" {
		touched = true
		if body.DisplayName == "" {
			writeErr(w, http.StatusBadRequest, "display_name_required", "display_name required")
			return
		}
		if err := deps.Fiscal.UpsertOperatorWithActor(actorRole, actorID, body.ID, body.StoreID, body.Role, body.DisplayName); err != nil {
			writeCoded(w, err)
			return
		}
	}
	if body.Active != nil {
		touched = true
		if err := deps.Fiscal.SetOperatorActiveWithActor(actorRole, body.StoreID, body.ID, *body.Active); err != nil {
			writeCoded(w, err)
			return
		}
		action := "OPERATOR_ACTIVATE"
		if !*body.Active {
			action = "OPERATOR_DEACTIVATE"
		}
		_ = deps.Fiscal.DB().InsertAuditLog(actorID, action, "operator", body.ID, "{}")
	}
	if body.PIN != "" {
		touched = true
		if err := deps.Fiscal.SetOperatorPINWithActor(actorRole, actorID, body.StoreID, body.ID, body.PIN); err != nil {
			writeCoded(w, err)
			return
		}
		_ = deps.Fiscal.DB().InsertAuditLog(actorID, "PIN_RESET", "operator", body.ID, "{}")
	}
	if body.CanIssueNC != nil {
		touched = true
		if err := deps.Fiscal.SetOperatorCanIssueNCWithActor(actorRole, body.StoreID, body.ID, *body.CanIssueNC); err != nil {
			writeCoded(w, err)
			return
		}
	}
	if !touched {
		writeErr(w, http.StatusBadRequest, "no_updates", "no operator fields to update")
		return
	}
	writeSetupStatus(w, deps, storeID, SessionFromContext(r.Context()), nil)
}

type issueBody struct {
	StoreID    string              `json:"store_id"`
	RequestID  string              `json:"request_id"`
	OperatorID string              `json:"operator_id"`
	StationID  string              `json:"station_id"`
	DocType    string              `json:"document_type"`
	Snapshot   domain.SaleSnapshot `json:"snapshot"`
}

func handleIssue(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	var body issueBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	storeID, ok := writeResolvedStoreID(w, deps, body.StoreID)
	if !ok {
		return
	}
	body.StoreID = storeID
	id, ok := RequireOperatorID(w, r)
	if !ok {
		return
	}
	body.OperatorID = id
	docType := domain.DocumentType(body.DocType)
	if docType == "" {
		docType = domain.DefaultSaleDocumentType
	}
	termID, termLabel, err := resolveIssueFiscalTerminal(r, deps)
	if err != nil {
		writeIssueTerminalErr(w, err)
		return
	}
	res, err := deps.Fiscal.IssueDocument(r.Context(), domain.IssueRequest{
		StoreID: body.StoreID, RequestID: body.RequestID, OperatorID: body.OperatorID,
		StationID: body.StationID, FiscalTerminalID: termID, FiscalTerminalLabel: termLabel,
		Snapshot: body.Snapshot,
	}, docType)
	if errors.Is(err, store.ErrConflict) {
		writeErr(w, http.StatusConflict, "idempotency_conflict", err.Error())
		return
	}
	if err != nil {
		writeCoded(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"document_id":     res.DocumentID,
		"invoice_no":      res.InvoiceNo,
		"atcud":           res.ATCUD,
		"document_type":   res.DocumentType,
		"document_status": res.DocumentStatus,
		"print_job_id":    res.PrintJobID,
		"print_status":    res.PrintStatus,
		"issued_at":       res.IssuedAt.UTC().Format(time.RFC3339),
		"idempotent_hit":  res.IdempotentHit,
	})
}

func handleGetByRequest(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	requestID := r.PathValue("requestId")
	storeID, ok := writeResolvedStoreID(w, deps, r.URL.Query().Get("store_id"))
	if !ok {
		return
	}
	res, err := deps.Fiscal.GetByRequestID(storeID, requestID)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, service.ErrCodeNotFound, "request not found")
		return
	}
	if err != nil {
		writeCoded(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"document_id": res.DocumentID, "invoice_no": res.InvoiceNo, "atcud": res.ATCUD,
		"document_type": res.DocumentType, "document_status": res.DocumentStatus,
		"print_job_id": res.PrintJobID, "print_status": res.PrintStatus,
		"issued_at": res.IssuedAt.UTC().Format(time.RFC3339), "idempotent_hit": true,
	})
}

func handleGetPrintJob(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	job, err := deps.Fiscal.GetPrintJob(r.PathValue("printJobId"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "print_job_not_found", "print job not found")
		return
	}
	if err != nil {
		writeCoded(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func writeCoded(w http.ResponseWriter, err error) {
	if writeSAFTTextErr(w, err) {
		return
	}
	if errors.Is(err, store.ErrLastOwnerConstraint) {
		writeErr(w, http.StatusConflict, "last_owner_constraint", err.Error())
		return
	}
	if errors.Is(err, store.ErrLastAdminConstraint) {
		writeErr(w, http.StatusConflict, "last_admin_constraint", err.Error())
		return
	}
	if re := refusal.As(err); re != nil {
		body := map[string]any{"error": re.Code, "message": re.Error()}
		if re.Line > 0 {
			body["line"] = re.Line
		}
		writeJSON(w, http.StatusBadRequest, body)
		return
	}
	var ce *service.CodedError
	if errors.As(err, &ce) {
		status := http.StatusBadRequest
		switch ce.Code {
		case service.ErrCodeManagerRequired, service.ErrCodeNotePermission, service.ErrCodeOwnerManagesCashiers, service.ErrCodeOwnRoleLocked, service.ErrCodeAdminRoleReserved, service.ErrCodeOpsFiscalNotEntitled, service.ErrCodeCloudNotPaired, service.ErrCodeCloudPairingRejected:
			status = http.StatusForbidden
		case service.ErrCodeATSOAPFailed, service.ErrCodeATSeriesRejected:
			status = http.StatusBadGateway
		case service.ErrCodeSignerNotReady, service.ErrCodeOpsActivatePending, service.ErrCodeFiscalProfileMissing, service.ErrCodeSeriesMissing, service.ErrCodeTaxpayerMissing, service.ErrCodeATCredsMissing,
			service.ErrCodeSeriesAlreadyActive, service.ErrCodeSeriesCodeTaken,
			service.ErrCodeCreditNotAllowed, service.ErrCodeCreditAmountExceeded, service.ErrCodeIdempotencyConflict,
			service.ErrCodeReceiptNotAllowed, service.ErrCodeReceiptAmountExceeded,
			service.ErrCodeNoInvoices, service.ErrCodeReprintNotAllowed, service.ErrCodeClockRollback,
			service.ErrCodeAnnulHasNotes, service.ErrCodeAnnulHasReceipt, service.ErrCodeAnnulReinvoiced, service.ErrCodeDocumentAnnulled,
			service.ErrCodePriceChanged:
			status = http.StatusConflict
		case service.ErrCodeSAFTIntegrityError:
			status = http.StatusConflict
		case service.ErrCodeEmailTooLarge:
			status = http.StatusRequestEntityTooLarge
		case "email_cooldown", "email_rate_limited", service.ErrCodeRateLimited:
			status = http.StatusTooManyRequests
		case service.ErrCodeNotFound, service.ErrCodeSAFTExportMissing:
			status = http.StatusNotFound
		case service.ErrCodeEmailUnavailable, "email_not_configured", "email_authentication_failed", "email_sender_forbidden":
			status = http.StatusServiceUnavailable
		case service.ErrCodeEmailInvalid, service.ErrCodeDocTypeNotEmailable:
			status = http.StatusBadRequest
		}
		body := map[string]any{"error": ce.Code, "message": ce.Msg}
		if ce.Field != "" {
			body["field"] = ce.Field
		}
		if ce.Part != "" {
			body["part"] = ce.Part
		}
		if ce.Prices != nil {
			body["prices"] = ce.Prices
		}
		writeJSON(w, status, body)
		return
	}
	writeErr(w, http.StatusInternalServerError, "internal_error", err.Error())
}

// writeSAFTTextErr is the ONLY HTTP shape of *domain.SAFTTextError: saft_text_invalid with
// field (dotted path), part (encoding | too_short | too_long) and the character limits, so Admin
// can name and focus the field. Reports whether err was one.
func writeSAFTTextErr(w http.ResponseWriter, err error) bool {
	var te *domain.SAFTTextError
	if !errors.As(err, &te) {
		return false
	}
	writeJSON(w, http.StatusBadRequest, map[string]any{
		"error": service.ErrCodeSAFTTextInvalid, "message": te.Error(),
		"field": te.Field, "part": te.Reason, "min": te.Min, "max": te.Max,
	})
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	if status >= http.StatusInternalServerError {
		// The page shows only the code; the cause is kept here for support.
		log.Printf("fiscal api: %s: %s", code, msg)
	}
	writeJSON(w, status, map[string]any{"error": code, "message": msg})
}
