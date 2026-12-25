package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	fiscalprint "farvoo-fiscal-agent/internal/fiscal/print"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

func normalizeTemplateScope(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return fiscalprint.ScopeReceipt80mm
	}
	return s
}

func handleListPrintTemplatePresets(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	_ = r
	_ = deps
	writeJSON(w, http.StatusOK, map[string]any{
		"scope":   fiscalprint.ScopeReceipt80mm,
		"presets": fiscalprint.BuiltInPresets(),
		"blocks":  fiscalprint.TemplateBlockCatalog(),
	})
}

func handleGetActivePrintTemplate(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil || deps.Fiscal.DB() == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal database not configured")
		return
	}
	scope := normalizeTemplateScope(r.URL.Query().Get("scope"))
	if scope != fiscalprint.ScopeReceipt80mm {
		writeErr(w, http.StatusBadRequest, "unsupported_scope", "unsupported template scope")
		return
	}
	row, err := deps.Fiscal.DB().GetActivePrintTemplate(deps.StoreID, scope)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusOK, map[string]any{
			"scope":       scope,
			"is_custom":   false,
			"name":        "标准版",
			"base_preset": "standard",
			"version":     0,
			"template":    fiscalprint.DefaultTemplate(),
		})
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	tpl, perr := fiscalprint.ParseTemplateJSON(row.TemplateJSON)
	if perr != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"scope":       scope,
			"is_custom":   false,
			"name":        "标准版",
			"base_preset": "standard",
			"version":     row.Version,
			"template":    fiscalprint.DefaultTemplate(),
			"warning":     "stored_template_invalid_fallback",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":          row.ID,
		"scope":       row.TemplateScope,
		"is_custom":   true,
		"name":        row.Name,
		"base_preset": row.BasePreset,
		"version":     row.Version,
		"updated_at":  row.UpdatedAt,
		"updated_by":  row.UpdatedBy,
		"template":    tpl,
	})
}

func handlePutActivePrintTemplate(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil || deps.Fiscal.DB() == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal database not configured")
		return
	}
	opID, _ := RequireOperatorID(w, r)
	if opID == "" {
		return
	}
	var body struct {
		Scope           string                     `json:"scope"`
		Name            string                     `json:"name"`
		BasePreset      string                     `json:"base_preset"`
		ExpectedVersion int                        `json:"version"`
		Template        fiscalprint.TemplateConfig `json:"template"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	scope := normalizeTemplateScope(body.Scope)
	if scope != fiscalprint.ScopeReceipt80mm {
		writeErr(w, http.StatusBadRequest, "unsupported_scope", "unsupported template scope")
		return
	}
	if err := fiscalprint.ValidateTemplate(body.Template); err != nil {
		writeErr(w, http.StatusBadRequest, "template_invalid", err.Error())
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = "自定义模板"
	}
	preset := strings.TrimSpace(body.BasePreset)
	if preset == "" {
		preset = "standard"
	}
	rawJSON, err := json.Marshal(body.Template)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "encode_error", err.Error())
		return
	}
	row, err := deps.Fiscal.DB().SaveActivePrintTemplate(
		deps.StoreID, scope, name, preset, body.Template.SchemaVersion,
		string(rawJSON), body.ExpectedVersion, opID,
	)
	if errors.Is(err, store.ErrVersionConflict) {
		writeErr(w, http.StatusConflict, "version_conflict", "template was updated by another session; reload and retry")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":          row.ID,
		"scope":       row.TemplateScope,
		"is_custom":   true,
		"name":        row.Name,
		"base_preset": row.BasePreset,
		"version":     row.Version,
		"updated_at":  row.UpdatedAt,
		"updated_by":  row.UpdatedBy,
		"template":    body.Template,
	})
}

func handleResetActivePrintTemplate(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil || deps.Fiscal.DB() == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal database not configured")
		return
	}
	scope := normalizeTemplateScope(r.URL.Query().Get("scope"))
	if scope != fiscalprint.ScopeReceipt80mm {
		writeErr(w, http.StatusBadRequest, "unsupported_scope", "unsupported template scope")
		return
	}
	if err := deps.Fiscal.DB().ResetActivePrintTemplate(deps.StoreID, scope); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"scope":       scope,
		"is_custom":   false,
		"name":        "标准版",
		"base_preset": "standard",
		"version":     0,
		"template":    fiscalprint.DefaultTemplate(),
	})
}

func handleTestPrintTemplate(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.PrintBytesFn == nil {
		writeErr(w, http.StatusServiceUnavailable, "print_unavailable", "printer output not configured")
		return
	}
	var body struct {
		StationID string                     `json:"station_id"`
		Template  fiscalprint.TemplateConfig `json:"template"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if err := fiscalprint.ValidateTemplate(body.Template); err != nil {
		writeErr(w, http.StatusBadRequest, "template_invalid", err.Error())
		return
	}
	printerRaw := ""
	if deps.StationPrintersFn != nil {
		m := deps.StationPrintersFn()
		sid := strings.TrimSpace(body.StationID)
		if sid != "" {
			printerRaw = strings.TrimSpace(m[sid])
		}
		if printerRaw == "" {
			for _, v := range m {
				if strings.TrimSpace(v) != "" {
					printerRaw = strings.TrimSpace(v)
					break
				}
			}
		}
	}
	if printerRaw == "" {
		writeErr(w, http.StatusBadRequest, "printer_not_configured", "no printer mapped for test print")
		return
	}
	sample := sampleReceiptPayload()
	data := fiscalprint.RenderESCPOSWithTemplate(sample, &body.Template)
	if err := deps.PrintBytesFn(printerRaw, data); err != nil {
		writeErr(w, http.StatusBadGateway, "print_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bytes": len(data)})
}

func sampleReceiptPayload() *fiscalprint.Payload {
	return &fiscalprint.Payload{
		Version:          fiscalprint.PayloadVersion,
		DocumentType:     "FT",
		PrintPurpose:     "original",
		InvoiceNo:        "FT 2026/TEST-1",
		IssuedAt:         "2026-12-25T13:30:00Z",
		Locale:           "pt",
		TableDisplayName: "12",
		Merchant: fiscalprint.MerchantBlock{
			LegalName:                 "RESTAURANTE FARVOO LDA",
			BusinessName:              "Farvoo Bistro",
			TaxRegistrationNumber:     "517535009",
			Address:                   "Rua da Prata 123, 1100-415 Lisboa",
			SoftwareCertificateNumber: "0000",
		},
		Customer: fiscalprint.CustomerBlock{
			CompanyName: "Consumidor Final",
			TaxID:       "999999990",
			Country:     "PT",
		},
		Lines: []fiscalprint.LineBlock{
			{Description: "Cafe Expresso", Quantity: "2.00", UnitPriceGross: "1.20", VATRate: "13", LineGross: "2.40"},
			{Description: "Bacalhau a Bras", Quantity: "1.00", UnitPriceGross: "14.50", VATRate: "13", LineGross: "14.50"},
		},
		TaxSummary: []fiscalprint.TaxSummaryRow{
			{VATRate: "13", TaxBase: "14.96", TaxAmount: "1.94", Gross: "16.90"},
		},
		Totals: fiscalprint.TotalsBlock{
			NetTotal:   "14.96",
			TaxPayable: "1.94",
			GrossTotal: "16.90",
		},
		Payments: []fiscalprint.PaymentBlock{
			{Method: "cash", Amount: "16.90", Tendered: "20.00", ChangeDue: "3.10"},
		},
		Compliance: fiscalprint.ComplianceBlock{
			ATCUD:             "TEST0000-1",
			HashControlChars:  "TEST",
			CertificationLine: "Processado por programa certificado n. 0000/AT",
			QR:                fiscalprint.QRBlock{Content: "A:517535009*B:999999990*C:PT*D:FT*E:N*F:20261225*G:FT 2026/TEST-1*H:TEST0000-1"},
		},
	}
}
