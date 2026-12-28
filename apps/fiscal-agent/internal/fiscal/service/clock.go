package service

import (
	"encoding/json"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/store"
)

// ClockState says whether the system clock needs confirming before anything can be issued.
func (s *FiscalService) ClockState() (store.ClockState, error) {
	return s.db.ClockState(s.storeID, time.Now())
}

// ConfirmClock is the ONLY entry where an operator says the system clock is right (Despacho 8632/2014,
// 3.4.2 and 3.4.3). What the program showed them goes to the audit log.
func (s *FiscalService) ConfirmClock(operatorID string) error {
	st, err := s.ClockState()
	if err != nil {
		return err
	}
	if st.Reason == "" {
		return nil
	}
	detail := map[string]string{"reason": st.Reason, "system": st.System.UTC().Format(time.RFC3339)}
	if !st.LastIssued.IsZero() {
		detail["last_document"] = st.LastIssued.UTC().Format(time.RFC3339)
	}
	if !st.Network.IsZero() {
		detail["network"] = st.Network.UTC().Format(time.RFC3339)
	}
	b, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	if err := s.db.InsertAuditLog(operatorID, "CLOCK_CONFIRM", "clock", s.storeID, string(b)); err != nil {
		return err
	}
	s.db.ConfirmClock(time.Now())
	return nil
}
