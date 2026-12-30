package domain

import (
	"strings"
	"time"
)

// What is known of a GR or GT at AT (invoices.at_state). Empty: settled, or AT is never told.
const (
	ATPending     = "PENDING"      // no answer yet: AT may or may not have it
	ATNumberTaken = "NUMBER_TAKEN" // AT says it has the number, so an answer was lost; its code is on AT's site
	ATRejected    = "REJECTED"     // AT refused it and does not have it
	ATConfirmed   = "CONFIRMED"    // AT has it and gave its code
)

// What the user sees and can act on (MovementATStatus). Empty: nothing to do.
const (
	ATStatusPending      = "pending"
	ATStatusStartPast    = "start_past" // never confirmed and too late to report
	ATStatusNumberTaken  = "number_taken"
	ATStatusRejected     = "rejected"
	ATStatusAnnulPending = "annul_pending"
)

const movementStartLayout = "2006-01-02T15:04:05"

// MovementStartPast reports whether a start (Lisbon wall time) is before the current minute: AT no
// longer gives a code, nor takes an annulment.
func MovementStartPast(startAt string, now time.Time) (bool, error) {
	loc, err := time.LoadLocation("Europe/Lisbon")
	if err != nil {
		loc = time.UTC
	}
	t, err := time.ParseInLocation(movementStartLayout, strings.TrimSpace(startAt), loc)
	if err != nil {
		return false, err
	}
	return t.Before(now.In(loc).Truncate(time.Minute)), nil
}

// MovementATStatus is the ONLY rule for what is still open between a GR/GT and AT.
func MovementATStatus(documentStatus, atState string, annulRequested bool, startAt string, now time.Time) string {
	switch {
	case documentStatus == string(WorkStatusAnnulled):
		return ""
	case annulRequested:
		return ATStatusAnnulPending
	case atState == ATNumberTaken:
		return ATStatusNumberTaken
	case atState == ATRejected:
		return ATStatusRejected
	case atState != ATPending:
		return ""
	}
	if past, err := MovementStartPast(startAt, now); err == nil && past {
		return ATStatusStartPast
	}
	return ATStatusPending
}

// ValidATDocCode checks a code copied from AT's site.
func ValidATDocCode(code string) bool { return code != "" && recoveredATCode.MatchString(code) }
