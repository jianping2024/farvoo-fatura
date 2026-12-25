package api

import (
	"encoding/json"
	"net/http"

	"farvoo-fiscal-agent/internal/fiscal/service"
)

func handleEmailFiscalDocument(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	opID, ok := RequireOperatorID(w, r)
	if !ok {
		return
	}
	var body struct {
		To             string `json:"to"`
		Locale         string `json:"locale"`
		SaveToCustomer bool   `json:"save_to_customer"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	res, err := deps.Fiscal.EmailInvoice(r.Context(), service.EmailInvoiceInput{
		StoreID:        deps.StoreID,
		DocumentID:     r.PathValue("documentId"),
		To:             body.To,
		Locale:         body.Locale,
		SaveToCustomer: body.SaveToCustomer,
		OperatorID:     opID,
	})
	if err != nil {
		writeCoded(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func handleListFiscalDocumentEmails(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	rows, err := deps.Fiscal.ListInvoiceEmailLogs(deps.StoreID, r.PathValue("documentId"))
	if err != nil {
		writeCoded(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"emails": rows})
}
