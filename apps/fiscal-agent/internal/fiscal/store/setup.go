package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/ptnif"
	"farvoo-fiscal-agent/internal/fiscal/refusal"

	"github.com/google/uuid"
)

// UpsertTaxpayer writes taxpayer_settings for a store (ONLY taxpayer write path).
func (d *DB) UpsertTaxpayer(p TaxpayerInput) error {
	now := time.Now().UTC().Format(time.RFC3339)
	email := strings.ToLower(strings.TrimSpace(p.Email))
	tx, err := d.SQL.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var saved string
	err = tx.QueryRow(`SELECT tax_registration_number FROM taxpayer_settings WHERE store_id = ?`, p.StoreID).Scan(&saved)
	isNew := errors.Is(err, sql.ErrNoRows)
	if err != nil && !isNew {
		return err
	}
	nif, err := storeNIF(tx, p.StoreID, saved, p.TaxRegistrationNumber)
	if err != nil {
		return err
	}
	if isNew {
		_, err = tx.Exec(`INSERT INTO taxpayer_settings (
			id, store_id, tax_registration_number, legal_name, business_name,
			address_detail, city, postal_code, country, timezone, phone, email,
			tax_country_region, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, 'PT', ?, ?)`,
			"tax-"+uuid.NewString(), p.StoreID, nif, p.LegalName, nullStr(p.BusinessName),
			p.AddressDetail, p.City, p.PostalCode, p.Country, p.Timezone, nullStr(email), now, now)
	} else {
		_, err = tx.Exec(`UPDATE taxpayer_settings SET
			tax_registration_number=?, legal_name=?, business_name=?, address_detail=?, city=?, postal_code=?,
			country=?, timezone=?, email=?, updated_at=?
			WHERE store_id=?`,
			nif, p.LegalName, nullStr(p.BusinessName), p.AddressDetail, p.City, p.PostalCode,
			p.Country, p.Timezone, nullStr(email), now, p.StoreID)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// storeNIF is the ONLY rule for the store's own NIF: a real one, and never another once a document was
// issued under it (its QR code and signature carry it; another NIF is another company).
func storeNIF(q querier, storeID, saved, typed string) (string, error) {
	nif := ptnif.Clean(typed)
	if saved != "" && nif == saved {
		return saved, nil
	}
	if !ptnif.Valid(nif) || nif == ptnif.FinalConsumer {
		return "", refusal.New(refusal.TaxpayerNIFInvalid, "store: %q is not a valid store NIF", typed)
	}
	locked, err := storeNIFLocked(q, storeID)
	if err != nil {
		return "", err
	}
	if locked {
		return "", refusal.New(refusal.TaxpayerNIFLocked, "store: documents were issued under NIF %s", saved)
	}
	return nif, nil
}

func storeNIFLocked(q querier, storeID string) (locked bool, err error) {
	err = q.QueryRow(`SELECT EXISTS (SELECT 1 FROM invoices WHERE store_id = ?)`, storeID).Scan(&locked)
	return locked, err
}

// StoreNIFLocked tells the settings page that the NIF can no longer change.
func (d *DB) StoreNIFLocked(storeID string) (bool, error) { return storeNIFLocked(d.SQL, storeID) }

// TaxpayerInput is setup form data.
type TaxpayerInput struct {
	StoreID               string `json:"store_id"`
	TaxRegistrationNumber string `json:"tax_registration_number"`
	LegalName             string `json:"legal_name"`
	BusinessName          string `json:"business_name"`
	AddressDetail         string `json:"address_detail"`
	City                  string `json:"city"`
	PostalCode            string `json:"postal_code"`
	Country               string `json:"country"`
	Timezone              string `json:"timezone"`
	Email                 string `json:"email,omitempty"`
}

// UpsertATCredentials stores sealed AT password (ONLY at_credentials write path).
func (d *DB) UpsertATCredentials(storeID, username, ciphertext, wrapMeta string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	var id string
	err := d.SQL.QueryRow(`SELECT id FROM at_credentials WHERE store_id = ?`, storeID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = d.SQL.Exec(`INSERT INTO at_credentials (
			id, store_id, username, password_ciphertext, salt, wrap_meta, last_ok_at, last_error, created_at, updated_at
		) VALUES (?, ?, ?, ?, NULL, ?, NULL, NULL, ?, ?)`,
			"atc-"+uuid.NewString(), storeID, username, ciphertext, wrapMeta, now, now)
		return err
	}
	if err != nil {
		return err
	}
	_, err = d.SQL.Exec(`UPDATE at_credentials SET username=?, password_ciphertext=?, salt=NULL, wrap_meta=?,
		last_error=NULL, updated_at=? WHERE store_id=?`,
		username, ciphertext, wrapMeta, now, storeID)
	return err
}

// ATCredentialRow is stored AT login.
type ATCredentialRow struct {
	Username           string
	PasswordCiphertext string
	WrapMeta           string
}

// GetATCredentials loads sealed credentials.
func (d *DB) GetATCredentials(storeID string) (*ATCredentialRow, error) {
	var r ATCredentialRow
	err := d.SQL.QueryRow(`SELECT username, password_ciphertext, COALESCE(wrap_meta,'') FROM at_credentials WHERE store_id = ?`,
		storeID).Scan(&r.Username, &r.PasswordCiphertext, &r.WrapMeta)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// MarkATCredentialsOK updates last_ok_at and clears last_error.
func (d *DB) MarkATCredentialsOK(storeID string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := d.SQL.Exec(`UPDATE at_credentials SET last_ok_at=?, last_error=NULL, updated_at=? WHERE store_id=?`,
		now, now, storeID)
	return err
}

// MarkATCredentialsError stores a sanitized error.
func (d *DB) MarkATCredentialsError(storeID, msg string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	if len(msg) > 200 {
		msg = msg[:200]
	}
	_, err := d.SQL.Exec(`UPDATE at_credentials SET last_error=?, updated_at=? WHERE store_id=?`, msg, now, storeID)
	return err
}

// UpsertOperator creates/updates operator metadata — does NOT change active (use SetOperatorActive).
func (d *DB) UpsertOperator(id, storeID, role, displayName, mesaUserID string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	if mesaUserID == "" {
		mesaUserID = "mesa-" + id
	}
	canNC := 0
	if role == "owner" || role == "admin" {
		canNC = 1
	}
	var oldRole sql.NullString
	var oldActive int
	_ = d.SQL.QueryRow(`SELECT role, active FROM operators WHERE store_id=? AND id=?`, storeID, id).Scan(&oldRole, &oldActive)
	if oldRole.Valid && oldActive == 1 && oldRole.String == "owner" && role == "cashier" {
		if err := d.assertCanRemoveActiveOwner(storeID, id); err != nil {
			return err
		}
	}
	_, err := d.SQL.Exec(`INSERT INTO operators (
		id, mesa_user_id, store_id, role, display_name, active, pin_hash, can_issue_nc, synced_at, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, 1, NULL, ?, NULL, ?, ?)
	ON CONFLICT(id) DO UPDATE SET display_name=excluded.display_name, role=excluded.role,
		can_issue_nc=CASE WHEN excluded.role IN ('owner','admin') THEN 1 ELSE operators.can_issue_nc END,
		updated_at=excluded.updated_at`,
		id, mesaUserID, storeID, role, displayName, canNC, now, now)
	if err != nil {
		return err
	}
	if oldRole.Valid && oldRole.String != role {
		return d.BumpOperatorSessionEpoch(storeID, id)
	}
	return nil
}

// SetOperatorCanIssueNC is the ONLY write path for operators.can_issue_nc.
func (d *DB) SetOperatorCanIssueNC(storeID, operatorID string, canIssue bool) error {
	if !canIssue {
		var role string
		var active, canNC int
		err := d.SQL.QueryRow(`SELECT role, active, can_issue_nc FROM operators WHERE store_id=? AND id=?`,
			storeID, operatorID).Scan(&role, &active, &canNC)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if active == 1 && role == "owner" && canNC == 1 {
			if err := d.assertRemainsOwnerWithNC(storeID, operatorID); err != nil {
				return err
			}
		}
	}
	v := 0
	if canIssue {
		v = 1
	}
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := d.SQL.Exec(`UPDATE operators SET can_issue_nc=?, updated_at=? WHERE store_id=? AND id=? AND active=1`,
		v, now, storeID, operatorID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// OperatorCanIssueNC returns whether operator may issue credit notes.
func (d *DB) OperatorCanIssueNC(storeID, operatorID string) (bool, error) {
	var v int
	err := d.SQL.QueryRow(`SELECT can_issue_nc FROM operators WHERE store_id=? AND id=? AND active=1`,
		storeID, operatorID).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, err
	}
	return v == 1, nil
}

// EnsureConsumidorFinal inserts the system default customer once.
func (d *DB) EnsureConsumidorFinal() error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := d.SQL.Exec(`INSERT OR IGNORE INTO customers (
		id, customer_tax_id, company_name, address_detail, city, postal_code, country,
		account_id, self_billing_indicator, completeness_status, created_at, updated_at
	) VALUES ('cust-final', '999999990', 'Consumidor Final', 'Desconhecido', 'Desconhecido', 'Desconhecido', 'PT',
		'Desconhecido', 0, 'SYSTEM_DEFAULT', ?, ?)`, now, now)
	return err
}

// SaveActivation writes installation + signing_keys (ONLY activation write path).
func (d *DB) SaveActivation(p ActivationInput) error {
	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := d.SQL.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.Exec(`INSERT OR REPLACE INTO signing_keys (
		id, key_version, public_key_pem, wrapped_private_key, status, created_at, retired_at, submitted_to_at_at
	) VALUES (?, ?, ?, ?, 'ACTIVE', ?, NULL, NULL)`,
		fmt.Sprintf("sk-%d", p.KeyVersion), p.KeyVersion, p.PublicKeyPEM, p.WrappedPrivateKey, now)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT OR REPLACE INTO agent_installations (
		installation_id, store_id, taxpayer_nif, device_id, device_public_key,
		hardware_fingerprint, key_protection_level, signing_key_version, provisioned_at, revoked_at
	) VALUES (?, ?, ?, ?, ?, NULL, ?, ?, ?, NULL)`,
		p.InstallationID, p.StoreID, p.TaxpayerNIF, p.DeviceID, p.DevicePublicKey,
		p.KeyProtectionLevel, p.KeyVersion, now)
	if err != nil {
		return err
	}
	// This PC signs from now on: its backups are no longer meant for another one.
	if _, err = tx.Exec(`DELETE FROM fiscal_meta WHERE key = ?`, metaKeyHandover); err != nil {
		return err
	}
	return tx.Commit()
}

// ClearLocalActivation retires ACTIVE signing_keys after cloud revoke/not-active — ONLY local deactivate path.
func (d *DB) ClearLocalActivation() error {
	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := d.SQL.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err = tx.Exec(`UPDATE signing_keys SET status='RETIRED', retired_at=? WHERE status='ACTIVE'`, now); err != nil {
		return err
	}
	if _, err = tx.Exec(`UPDATE agent_installations SET revoked_at=? WHERE revoked_at IS NULL`, now); err != nil {
		return err
	}
	return tx.Commit()
}

// ActivationInput is persisted at activate time.
type ActivationInput struct {
	InstallationID     string
	StoreID            string
	TaxpayerNIF        string
	DeviceID           string
	DevicePublicKey    string
	KeyProtectionLevel string
	KeyVersion         int
	PublicKeyPEM       string
	WrappedPrivateKey  string
}

// ActiveSigningKey loads ACTIVE product key row.
func (d *DB) ActiveSigningKey() (wrapped string, pub string, version int, err error) {
	err = d.SQL.QueryRow(`SELECT wrapped_private_key, public_key_pem, key_version FROM signing_keys
		WHERE status='ACTIVE' ORDER BY key_version DESC LIMIT 1`).Scan(&wrapped, &pub, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", 0, ErrNotFound
	}
	return wrapped, pub, version, err
}

// SetupStatus is GET /setup/status payload source.
type SetupStatus struct {
	TaxpayerOK            bool   `json:"taxpayer_ok"`
	ATCredsOK             bool   `json:"at_credentials_ok"`
	SeriesOK              bool   `json:"series_ok"`
	NCSeriesOK            bool   `json:"nc_series_ok"`
	NDSeriesOK            bool   `json:"nd_series_ok"`
	FSSeriesOK            bool   `json:"fs_series_ok"`
	FRSeriesOK            bool   `json:"fr_series_ok"`
	RGSeriesOK            bool   `json:"rg_series_ok"`
	PFSeriesOK            bool   `json:"pf_series_ok"`
	CMSeriesOK            bool   `json:"cm_series_ok"`
	GRSeriesOK            bool   `json:"gr_series_ok"`
	GTSeriesOK            bool   `json:"gt_series_ok"`
	ActivatedOK           bool   `json:"activated_ok"`
	OperatorOK            bool   `json:"operator_ok"`
	SeriesCode            string `json:"series_code,omitempty"`
	Validation            string `json:"validation_code,omitempty"`
	NCSeriesCode          string `json:"nc_series_code,omitempty"`
	NCValidation          string `json:"nc_validation_code,omitempty"`
	NDSeriesCode          string `json:"nd_series_code,omitempty"`
	NDValidation          string `json:"nd_validation_code,omitempty"`
	FSSeriesCode          string `json:"fs_series_code,omitempty"`
	FSValidation          string `json:"fs_validation_code,omitempty"`
	FRSeriesCode          string `json:"fr_series_code,omitempty"`
	FRValidation          string `json:"fr_validation_code,omitempty"`
	RGSeriesCode          string `json:"rg_series_code,omitempty"`
	RGValidation          string `json:"rg_validation_code,omitempty"`
	PFSeriesCode          string `json:"pf_series_code,omitempty"`
	PFValidation          string `json:"pf_validation_code,omitempty"`
	CMSeriesCode          string `json:"cm_series_code,omitempty"`
	CMValidation          string `json:"cm_validation_code,omitempty"`
	GRSeriesCode          string `json:"gr_series_code,omitempty"`
	GRValidation          string `json:"gr_validation_code,omitempty"`
	GTSeriesCode          string `json:"gt_series_code,omitempty"`
	GTValidation          string `json:"gt_validation_code,omitempty"`
	ReadyToIssue          bool   `json:"ready_to_issue"`
	ReadyToReceipt        bool   `json:"ready_to_receipt"`
	ReadyToProforma       bool   `json:"ready_to_proforma"`
	ReadyToConsulta       bool   `json:"ready_to_consulta"`
	ReadyToDeliveryNote   bool   `json:"ready_to_delivery_note"`
	ReadyToGT             bool   `json:"ready_to_gt"`
	LocalProvisionAllowed bool   `json:"local_provision_allowed"`
	FiscalProfileOK       bool   `json:"fiscal_profile_ok"`
	FiscalProfile         string `json:"fiscal_profile,omitempty"`
	MaxFiscalTerminals    int    `json:"max_fiscal_terminals"`
	TerminalsUsed         int    `json:"terminals_used"`
	// Document types with a series of any state: their documents exist even after it was closed.
	SeriesTypes []string `json:"series_types"`
	// Document types that can be entered again from an original (active recovery series).
	RecoverySeriesTypes []string `json:"recovery_series_types"`
}

// GetSetupStatus summarizes readiness for storeID. What Admin receives is service.SetupStatus.
func (d *DB) GetSetupStatus(storeID string) (*SetupStatus, error) {
	s := &SetupStatus{}
	var n int
	_ = d.SQL.QueryRow(`SELECT COUNT(1) FROM taxpayer_settings WHERE store_id=?`, storeID).Scan(&n)
	s.TaxpayerOK = n > 0
	_ = d.SQL.QueryRow(`SELECT COUNT(1) FROM at_credentials WHERE store_id=?`, storeID).Scan(&n)
	s.ATCredsOK = n > 0
	for _, t := range []struct {
		docType   string
		ok        *bool
		code, val *string
	}{
		{"FT", &s.SeriesOK, &s.SeriesCode, &s.Validation},
		{"NC", &s.NCSeriesOK, &s.NCSeriesCode, &s.NCValidation},
		{"ND", &s.NDSeriesOK, &s.NDSeriesCode, &s.NDValidation},
		{"FS", &s.FSSeriesOK, &s.FSSeriesCode, &s.FSValidation},
		{"FR", &s.FRSeriesOK, &s.FRSeriesCode, &s.FRValidation},
		{"RG", &s.RGSeriesOK, &s.RGSeriesCode, &s.RGValidation},
		{"PF", &s.PFSeriesOK, &s.PFSeriesCode, &s.PFValidation},
		{"CM", &s.CMSeriesOK, &s.CMSeriesCode, &s.CMValidation},
		{"GR", &s.GRSeriesOK, &s.GRSeriesCode, &s.GRValidation},
		{"GT", &s.GTSeriesOK, &s.GTSeriesCode, &s.GTValidation},
	} {
		if active, err := d.ActiveSeries(storeID, t.docType, SeriesNormal); err == nil {
			*t.ok, *t.code, *t.val = true, active.Code, active.ValidationCode
		}
	}
	s.SeriesTypes, s.RecoverySeriesTypes = []string{}, []string{}
	list, err := d.ListSeries(storeID)
	if err != nil {
		return nil, err
	}
	for _, series := range list {
		if !slices.Contains(s.SeriesTypes, series.DocumentType) {
			s.SeriesTypes = append(s.SeriesTypes, series.DocumentType)
		}
		if series.Purpose == SeriesRecovery && series.Status == seriesActive {
			s.RecoverySeriesTypes = append(s.RecoverySeriesTypes, series.DocumentType)
		}
	}
	_ = d.SQL.QueryRow(`SELECT COUNT(1) FROM signing_keys WHERE status='ACTIVE'`).Scan(&n)
	s.ActivatedOK = n > 0
	n, err = d.CountActiveOperatorsWithPIN(storeID)
	if err == nil {
		s.OperatorOK = n > 0
	}
	profileOK, profile, maxTerm, err := d.FiscalProfileOK(storeID)
	if err == nil {
		s.FiscalProfileOK = profileOK
		s.FiscalProfile = profile
		s.MaxFiscalTerminals = maxTerm
	}
	used, _ := d.CountActiveFiscalTerminals(storeID)
	s.TerminalsUsed = used
	s.LocalProvisionAllowed = os.Getenv("FISCAL_ALLOW_LOCAL_PROVISION") == "1"
	s.ReadyToIssue = s.TaxpayerOK && s.SeriesOK && s.FSSeriesOK && s.ActivatedOK && s.OperatorOK && s.FiscalProfileOK
	s.ReadyToReceipt = s.RGSeriesOK && s.ActivatedOK && s.OperatorOK
	s.ReadyToProforma = s.PFSeriesOK && s.ActivatedOK && s.OperatorOK
	s.ReadyToConsulta = s.CMSeriesOK && s.ActivatedOK && s.OperatorOK
	s.ReadyToDeliveryNote = s.GRSeriesOK && s.ActivatedOK && s.OperatorOK
	s.ReadyToGT = s.GTSeriesOK && s.ActivatedOK && s.OperatorOK
	return s, nil
}
