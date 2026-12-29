// Package billsync receives finished checkout tickets from the restaurant cloud.
package billsync

import (
	"encoding/json"
	"errors"
)

// Error codes for ack.
const (
	CodeUnsupportedContract = "unsupported_contract"
	CodeValidationFailed    = "validation_failed"
	CodeNotFound            = "not_found"
	CodeItemCodeConflict    = "item_code_conflict"
	CodeInvalidVATRate      = "invalid_vat_rate"
	CodeEmptyItemCode       = "empty_item_code"
	CodePersistFailed       = "persist_failed"
	CodeSAFTTextInvalid     = "saft_text_invalid" // name / item_code not storable as SAF-T text
)

// IngestError is a typed failure for ack.
type IngestError struct {
	Code    string
	Message string
}

func (e *IngestError) Error() string { return e.Message }

// ErrWait is a job that nothing is wrong with, but that cannot be done now: it is not acked, so it stays
// pending in the cloud and comes again with the next pull.
var ErrWait = errors.New("billsync: not now")

// NewIngestError builds a typed failure.
func NewIngestError(code, msg string) error { return ingestErr(code, msg) }

func ingestErr(code, msg string) error { return &IngestError{Code: code, Message: msg} }

// AsIngestError unwraps IngestError.
func AsIngestError(err error) *IngestError {
	var ie *IngestError
	if errors.As(err, &ie) {
		return ie
	}
	return nil
}

// CloudJob is one pending-bill-syncs row.
type CloudJob struct {
	ID      string          `json:"id"`
	Status  string          `json:"status"`
	Payload json.RawMessage `json:"payload"`
}
