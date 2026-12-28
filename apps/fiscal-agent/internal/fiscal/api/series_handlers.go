package api

import (
	"encoding/json"
	"net/http"

	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

func handleListSeries(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	storeID, ok := writeResolvedStoreID(w, deps, r.URL.Query().Get("store_id"))
	if !ok {
		return
	}
	list, err := deps.Fiscal.ListSeries(storeID)
	if err != nil {
		writeCoded(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"series": list})
}

func handleCloseSeries(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	var body struct {
		StoreID    string `json:"store_id"`
		SeriesCode string `json:"series_code"`
		Reason     string `json:"reason"`
		PIN        string `json:"pin"`
		LastNumber int64  `json:"last_number"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	operatorID, ok := RequireOperatorID(w, r)
	if !ok {
		return
	}
	storeID, ok := writeResolvedStoreID(w, deps, body.StoreID)
	if !ok {
		return
	}
	res, err := deps.Fiscal.CloseSeries(r.Context(), service.SeriesCloseRequest{
		StoreID: storeID, SeriesCode: body.SeriesCode, Reason: body.Reason, LastNumber: body.LastNumber,
		OperatorID: operatorID, PIN: body.PIN, ClientIP: store.ClientIPFromRemoteAddr(r.RemoteAddr),
	})
	if writePINErr(w, err, "pin_wrong") {
		return
	}
	if err != nil {
		writeCoded(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"series": res.Series, "at": res.AT, "at_error": res.ATError})
}
