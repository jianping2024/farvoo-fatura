package api

import (
	"encoding/json"
	"net/http"

	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

func writeBackups(w http.ResponseWriter, deps HandlerDeps) {
	b, err := deps.Fiscal.ListBackups()
	if err != nil {
		writeCoded(w, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func handleListBackups(w http.ResponseWriter, _ *http.Request, deps HandlerDeps) {
	writeBackups(w, deps)
}

func handleSetBackupFolder(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	var body struct {
		Folder string `json:"folder"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	operatorID, ok := RequireOperatorID(w, r)
	if !ok {
		return
	}
	if err := deps.Fiscal.SetSecondBackupFolder(body.Folder, operatorID); refusal.As(err) != nil {
		writeCoded(w, err)
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, "backup_failed", err.Error())
		return
	}
	writeBackups(w, deps)
}

func handleRestoreBackup(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	var body struct {
		Name   string `json:"name"`
		Reason string `json:"reason"`
		PIN    string `json:"pin"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	operatorID, ok := RequireOperatorID(w, r)
	if !ok {
		return
	}
	err := deps.Fiscal.RestoreBackup(service.RestoreRequest{
		Name: body.Name, Reason: body.Reason,
		OperatorID: operatorID, PIN: body.PIN, ClientIP: store.ClientIPFromRemoteAddr(r.RemoteAddr),
	})
	if writePINErr(w, err, "pin_wrong") {
		return
	}
	if err != nil {
		writeCoded(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"restarting": true})
}

func handleIntegritySeen(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	operatorID, ok := RequireOperatorID(w, r)
	if !ok {
		return
	}
	if err := deps.Fiscal.MarkDatabaseEventsSeen(body.IDs, operatorID); err != nil {
		writeCoded(w, err)
		return
	}
	writeSetupStatus(w, deps, deps.StoreID, SessionFromContext(r.Context()), nil)
}
