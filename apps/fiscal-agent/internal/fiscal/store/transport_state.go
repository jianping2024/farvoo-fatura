package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/domain"
	fiscalprint "farvoo-fiscal-agent/internal/fiscal/print"
)

// jobHeld is a GR/GT original waiting for the code AT prints on it.
const jobHeld = "HELD"

// movementSettled is true for a document nothing is open for at AT. Expects invoices aliased as `i`.
const movementSettled = `(IFNULL(i.at_state, 'CONFIRMED') = 'CONFIRMED' AND i.annul_requested_at IS NULL)`

// ErrMovementNotOpen: the document is not (or no longer) waiting for what was asked.
var ErrMovementNotOpen = errors.New("store: transport document is not open at AT")

// MovementAT is what the API shows of a document's report to AT (see domain.MovementATStatus).
type MovementAT struct {
	Status  string
	Message string
}

// movementATColumns pairs with movementATCols.status. Expects invoices aliased as `i`.
const movementATColumns = `IFNULL(i.at_state,''), IFNULL(i.at_message,''), i.annul_requested_at IS NOT NULL, IFNULL(i.movement_start_at,'')`

type movementATCols struct {
	state, message, start string
	annulling             bool
}

func (c *movementATCols) dest() []any { return []any{&c.state, &c.message, &c.annulling, &c.start} }

func (c *movementATCols) status(documentStatus string) string {
	return domain.MovementATStatus(documentStatus, c.state, c.annulling, c.start, time.Now())
}

// GetMovementAT reads the report state of one document.
func (d *DB) GetMovementAT(documentID string) (*MovementAT, error) {
	var c movementATCols
	var status string
	err := d.SQL.QueryRow(`SELECT i.document_status, `+movementATColumns+` FROM invoices i WHERE i.id = ?`, documentID).
		Scan(append([]any{&status}, c.dest()...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &MovementAT{Status: c.status(status), Message: c.message}, nil
}

// OpenMovements lists the documents to report or annul at AT without anybody asking, oldest first. One
// whose start has passed needs a person, unless its annulment was asked for.
func (d *DB) OpenMovements(storeID string) ([]string, error) {
	rows, err := d.SQL.Query(`SELECT i.id, i.document_status, `+movementATColumns+` FROM invoices i
		WHERE i.store_id = ? AND (i.at_state = 'PENDING' OR i.annul_requested_at IS NOT NULL) ORDER BY i.created_at, i.sequence_number`, storeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id, status string
		var c movementATCols
		if err := rows.Scan(append([]any{&id, &status}, c.dest()...)...); err != nil {
			return nil, err
		}
		if s := c.status(status); s == domain.ATStatusPending || s == domain.ATStatusAnnulPending {
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}

// SetMovementState records AT's answer to a report that was not accepted.
func (d *DB) SetMovementState(documentID, state, message string) error {
	return oneMovement(d.SQL.Exec(`UPDATE invoices SET at_state = ?, at_message = NULLIF(?, '')
		WHERE id = ? AND at_state IN ('PENDING', 'NUMBER_TAKEN')`, state, message, documentID))
}

// ConfirmMovement stores the code AT gave and lets the original print, now with the code on it.
func (d *DB) ConfirmMovement(documentID, code string) error {
	if code = strings.TrimSpace(code); code == "" {
		return fmt.Errorf("store: at_transport_doc_code required")
	}
	tx, err := d.SQL.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := oneMovement(tx.Exec(`UPDATE invoices SET at_state = 'CONFIRMED', at_message = NULL, at_transport_doc_code = ?
		WHERE id = ? AND at_state IN ('PENDING', 'NUMBER_TAKEN') AND document_status <> 'A'`, code, documentID)); err != nil {
		return err
	}
	var jobID, payload string
	if err := tx.QueryRow(`SELECT id, payload_json FROM local_print_jobs WHERE invoice_id = ? AND job_status = '`+jobHeld+`'`, documentID).
		Scan(&jobID, &payload); err != nil {
		return fmt.Errorf("store: held print job: %w", err)
	}
	filled, hash, err := fiscalprint.WithATDocCode([]byte(payload), code)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE local_print_jobs SET payload_json = ?, payload_hash = ? WHERE id = ?`, string(filled), hash, jobID); err != nil {
		return err
	}
	if err := releaseHeldPrint(tx, documentID); err != nil {
		return err
	}
	return tx.Commit()
}

// releaseHeldPrint sends the original to the printer once nothing is open at AT.
func releaseHeldPrint(tx *sql.Tx, documentID string) error {
	res, err := tx.Exec(`UPDATE local_print_jobs SET job_status = 'PENDING', updated_at = ? WHERE job_status = '`+jobHeld+`'
		AND invoice_id = (SELECT i.id FROM invoices i WHERE i.id = ? AND `+movementSettled+`)`, time.Now().UTC().Format(time.RFC3339), documentID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	_, err = tx.Exec(`UPDATE invoices SET print_status = ? WHERE id = ?`, string(domain.PrintPending), documentID)
	return err
}

// AnnulRequest is an annulment AT has not taken yet.
type AnnulRequest struct {
	RequestID, OperatorID, Reason string
}

// RequestMovementAnnul records the annulment before AT is asked, so that it survives a lost connection.
func (d *DB) RequestMovementAnnul(documentID string, r AnnulRequest) error {
	tx, err := d.SQL.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := assertIntegrity(tx); err != nil { // before AT annuls what could not be annulled here
		return err
	}
	if err := oneMovement(tx.Exec(`UPDATE invoices SET annul_requested_at = ?, annul_request_id = ?, annul_requested_by = ?, annul_request_reason = ?
		WHERE id = ? AND document_status = 'N'`, time.Now().UTC().Format(time.RFC3339), r.RequestID, r.OperatorID, r.Reason, documentID)); err != nil {
		return err
	}
	return tx.Commit()
}

const clearAnnulRequest = `annul_requested_at = NULL, annul_request_id = NULL, annul_requested_by = NULL, annul_request_reason = NULL`

// DropMovementAnnul forgets an annulment AT refused; the document goes on as it was.
func (d *DB) DropMovementAnnul(documentID, why string) error {
	tx, err := d.SQL.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := oneMovement(tx.Exec(`UPDATE invoices SET at_message = NULLIF(?, ''), `+clearAnnulRequest+` WHERE id = ?`, why, documentID)); err != nil {
		return err
	}
	if err := releaseHeldPrint(tx, documentID); err != nil {
		return err
	}
	return tx.Commit()
}

func oneMovement(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return err
	}
	return ErrMovementNotOpen
}
