package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ErrVersionConflict indicates optimistic concurrency mismatch on print_templates.
var ErrVersionConflict = errors.New("store: version conflict")

// PrintTemplateRow mirrors the print_templates SQLite table (one column per field).
type PrintTemplateRow struct {
	ID            string `json:"id"`
	StoreID       string `json:"store_id"`
	TemplateScope string `json:"template_scope"`
	BasePreset    string `json:"base_preset"`
	SchemaVersion int    `json:"schema_version"`
	TemplateJSON  string `json:"template_json"`
	IsActive      bool   `json:"is_active"`
	Version       int    `json:"version"`
	UpdatedBy     string `json:"updated_by,omitempty"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
}

// GetActivePrintTemplate returns the active template for (storeID, scope), or ErrNotFound.
func (d *DB) GetActivePrintTemplate(storeID, scope string) (*PrintTemplateRow, error) {
	sid := strings.TrimSpace(storeID)
	sc := strings.TrimSpace(scope)
	var row PrintTemplateRow
	var isActive int
	var updatedBy sql.NullString
	err := d.SQL.QueryRow(`
		SELECT id, store_id, template_scope, base_preset, schema_version,
		       template_json, is_active, version, updated_by, created_at, updated_at
		FROM print_templates
		WHERE store_id = ? AND template_scope = ? AND is_active = 1
		LIMIT 1`, sid, sc).Scan(
		&row.ID, &row.StoreID, &row.TemplateScope, &row.BasePreset,
		&row.SchemaVersion, &row.TemplateJSON, &isActive, &row.Version,
		&updatedBy, &row.CreatedAt, &row.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	row.IsActive = isActive == 1
	row.UpdatedBy = updatedBy.String
	return &row, nil
}

// SaveActivePrintTemplate upserts the active template for (storeID, scope).
// The preset id is the only identity; the NOT NULL name column mirrors it (display names live in the UI dictionary).
// If expectedVersion > 0 and an active row exists with a different version, returns ErrVersionConflict.
func (d *DB) SaveActivePrintTemplate(storeID, scope, basePreset string, schemaVersion int, templateJSON string, expectedVersion int, updatedBy string) (*PrintTemplateRow, error) {
	sid := strings.TrimSpace(storeID)
	sc := strings.TrimSpace(scope)
	if sid == "" || sc == "" {
		return nil, fmt.Errorf("store: store_id and template_scope required")
	}
	now := time.Now().UTC().Format(time.RFC3339)

	tx, err := d.SQL.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var existingID string
	var existingVer int
	err = tx.QueryRow(`
		SELECT id, version
		FROM print_templates
		WHERE store_id = ? AND template_scope = ? AND is_active = 1
		LIMIT 1`, sid, sc).Scan(&existingID, &existingVer)

	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	var savedID string
	var newVer int
	var createdAt string

	if errors.Is(err, sql.ErrNoRows) {
		if expectedVersion > 0 {
			return nil, ErrVersionConflict
		}
		savedID = uuid.NewString()
		newVer = 1
		createdAt = now
		if _, err := tx.Exec(`
			INSERT INTO print_templates (
				id, store_id, template_scope, name, base_preset, schema_version,
				template_json, is_active, version, updated_by, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?)`,
			savedID, sid, sc, strings.TrimSpace(basePreset), strings.TrimSpace(basePreset),
			schemaVersion, templateJSON, newVer, nullableString(updatedBy), createdAt, now,
		); err != nil {
			return nil, err
		}
	} else {
		if expectedVersion > 0 && existingVer != expectedVersion {
			return nil, ErrVersionConflict
		}
		savedID = existingID
		newVer = existingVer + 1
		if _, err := tx.Exec(`
			UPDATE print_templates
			SET name = ?, base_preset = ?, schema_version = ?, template_json = ?,
			    version = ?, updated_by = ?, updated_at = ?
			WHERE id = ?`,
			strings.TrimSpace(basePreset), strings.TrimSpace(basePreset), schemaVersion,
			templateJSON, newVer, nullableString(updatedBy), now, savedID,
		); err != nil {
			return nil, err
		}
		_ = tx.QueryRow(`SELECT created_at FROM print_templates WHERE id = ?`, savedID).Scan(&createdAt)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return &PrintTemplateRow{
		ID:            savedID,
		StoreID:       sid,
		TemplateScope: sc,
		BasePreset:    strings.TrimSpace(basePreset),
		SchemaVersion: schemaVersion,
		TemplateJSON:  templateJSON,
		IsActive:      true,
		Version:       newVer,
		UpdatedBy:     strings.TrimSpace(updatedBy),
		CreatedAt:     createdAt,
		UpdatedAt:     now,
	}, nil
}

// ResetActivePrintTemplate clears the active custom template for (storeID, scope)
// so printing falls back to the built-in standard preset.
func (d *DB) ResetActivePrintTemplate(storeID, scope string) error {
	_, err := d.SQL.Exec(`
		DELETE FROM print_templates
		WHERE store_id = ? AND template_scope = ?`,
		strings.TrimSpace(storeID), strings.TrimSpace(scope),
	)
	return err
}

func nullableString(s string) any {
	v := strings.TrimSpace(s)
	if v == "" {
		return nil
	}
	return v
}
