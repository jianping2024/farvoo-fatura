package api

import (
	"net/http"
	"time"
)

// handleGetClock tells the Admin page whether the clock of this computer needs confirming, and why.
func handleGetClock(w http.ResponseWriter, _ *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	st, err := deps.Fiscal.ClockState()
	if err != nil {
		writeCoded(w, err)
		return
	}
	out := map[string]any{"reason": st.Reason, "system_time": st.System.UTC().Format(time.RFC3339)}
	if !st.LastIssued.IsZero() {
		out["last_issued_at"] = st.LastIssued.UTC().Format(time.RFC3339)
	}
	if !st.Network.IsZero() {
		out["network_time"] = st.Network.UTC().Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, out)
}

func handleConfirmClock(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	operatorID, ok := RequireOperatorID(w, r)
	if !ok {
		return
	}
	if err := deps.Fiscal.ConfirmClock(operatorID); err != nil {
		writeCoded(w, err)
		return
	}
	handleGetClock(w, r, deps)
}
