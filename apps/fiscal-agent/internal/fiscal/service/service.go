package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/at"
	"farvoo-fiscal-agent/internal/fiscal/billsync"
	"farvoo-fiscal-agent/internal/fiscal/catalog"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/fiscalsigning"
	"farvoo-fiscal-agent/internal/fiscal/locale"
	"farvoo-fiscal-agent/internal/fiscal/protect"
	"farvoo-fiscal-agent/internal/fiscal/signer"
	"farvoo-fiscal-agent/internal/fiscal/software"
	"farvoo-fiscal-agent/internal/fiscal/store"

	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"github.com/google/uuid"
)

// API error codes (stable).
const (
	ErrCodeTaxpayerMissing      = "taxpayer_missing"
	ErrCodeATCredsMissing       = "at_credentials_missing"
	ErrCodeSeriesMissing        = "series_missing"
	ErrCodeSeriesAlreadyActive  = "series_already_active"
	ErrCodeSeriesCodeTaken      = "series_code_taken"
	ErrCodeSignerNotReady       = "signer_not_ready"
	ErrCodeOpsActivatePending   = "ops_activate_pending"
	ErrCodeCloudNotPaired       = "cloud_not_paired"
	ErrCodeCloudPairingRejected = "cloud_pairing_rejected"
	ErrCodeATSOAPFailed         = "at_soap_failed" // unreachable, misconfigured or login refused
	ErrCodeATSeriesRejected     = "at_series_rejected"
	ErrCodeReprintNotAllowed    = "reprint_not_allowed"
	ErrCodeClockRollback        = "clock_rollback"
	ErrCodePriceChanged         = "price_changed"
)

// CodedError carries a stable error code for HTTP.
// Field/Part are optional machine hints (e.g. transport_address_incomplete → ship_to/city).
// Prices are the current catalogue prices of a price_changed document.
type CodedError struct {
	Code  string
	Msg   string
	Field string
	Part  string

	Prices []catalog.CurrentPrice
}

func (e *CodedError) Error() string { return e.Msg }

func coded(code, msg string) error { return &CodedError{Code: code, Msg: msg} }

// failedAs names the step an unexpected error stopped; an error that already carries a code keeps it.
func failedAs(code string, err error) error {
	var ce *CodedError
	var te *domain.SAFTTextError
	if refusal.As(err) != nil || errors.As(err, &ce) || errors.As(err, &te) {
		return err
	}
	return coded(code, err.Error())
}

// cloudCallErr is the ONLY mapping of a cloud 401 (pairing token rejected). It must never surface as
// "unauthorized": that code belongs to the operator session gate and logs the Admin out.
func cloudCallErr(err error) error {
	if errors.Is(err, fiscalsigning.ErrUnauthorized) {
		return coded(ErrCodeCloudPairingRejected, "cloud rejected agent pairing token; please re-pair print agent")
	}
	return err
}

func codedField(code, msg, field, part string) error {
	return &CodedError{Code: code, Msg: msg, Field: field, Part: part}
}

// ErrCodeSAFTTextInvalid: a free-text field would not survive SAF-T (Windows-1252 / XSD length).
// The error stays a *domain.SAFTTextError (field, reason, limits); api.writeCoded and
// mapBillSyncErr turn it into this code.
const ErrCodeSAFTTextInvalid = billsync.CodeSAFTTextInvalid

// validateSaleText is the ONLY new-sale SAF-T text step (FT/FS/FR, PF, CM, GR, GT): before signing,
// numbering and AT. Replaces the snapshot with the cleaned text that gets frozen.
func validateSaleText(snap *domain.SaleSnapshot) error {
	clean, err := snap.ValidateSAFTText()
	if err != nil {
		return err
	}
	*snap = clean
	return nil
}

// FiscalService orchestrates setup + issuance.
type FiscalService struct {
	db          *store.DB
	signer      store.Signer
	at          at.Client
	transport   at.TransportClient // Documentos de Transporte (GR/GT); ONLY via IssueDeliveryNote / IssueTransportNote
	transportMu sync.Mutex         // serializes PrepareTransport → AT → IssueGR/IssueGT (number must not move)
	dataDir     string
	storeID     string
	cloud       CloudProvision
	UILocaleFn  func() string // live ui_locale; nil → zh → invoice pt (scheme A)
}

// CloudProvision is Farvoo API identity for Ops-wrapped product key pull.
type CloudProvision struct {
	APIBase  string
	JWT      string
	DeviceID string
}

// New returns a FiscalService. signer may be nil until Activate; IssueDocument loads from DB if nil.
func New(db *store.DB, sig store.Signer, atClient at.Client, dataDir, storeID string) *FiscalService {
	if atClient == nil {
		atClient = at.NewFromEnv()
	}
	return &FiscalService{
		db: db, signer: sig, at: atClient, transport: at.NewTransportFromEnv(),
		dataDir: dataDir, storeID: storeID,
	}
}

// SetTransportClient replaces the Documentos de Transporte client (tests).
func (s *FiscalService) SetTransportClient(tc at.TransportClient) {
	if s == nil {
		return
	}
	s.transport = tc
}

// SetCloudProvision configures Agent→Farvoo fiscal-signing client (ONLY cloud provision config entry).
func (s *FiscalService) SetCloudProvision(c CloudProvision) {
	if s == nil {
		return
	}
	s.cloud = c
}

// invoiceLocale is the ONLY service-side ticket locale (scheme A via locale.InvoiceLocaleFromUI).
func (s *FiscalService) invoiceLocale() string {
	ui := "zh"
	if s != nil && s.UILocaleFn != nil {
		ui = s.UILocaleFn()
	}
	return locale.InvoiceLocaleFromUI(ui)
}

// CloudAPIBase is the Farvoo server this program is paired with; empty when it is not.
func (s *FiscalService) CloudAPIBase() string {
	if !s.cloudPaired() {
		return ""
	}
	return s.cloud.APIBase
}

func (s *FiscalService) cloudPaired() bool {
	if s == nil {
		return false
	}
	return strings.TrimSpace(s.cloud.APIBase) != "" && strings.TrimSpace(s.cloud.JWT) != ""
}

// SetSigner replaces the in-memory signer after activation.
func (s *FiscalService) SetSigner(sig store.Signer) { s.signer = sig }

func (s *FiscalService) ensureSigner() (store.Signer, error) {
	if s.signer != nil {
		return s.signer, nil
	}
	wrapped, _, ver, err := s.db.ActiveSigningKey()
	if err != nil {
		return nil, coded(ErrCodeSignerNotReady, "signing key not activated")
	}
	sig, err := signer.NewUnwrappingSigner(s.dataDir, wrapped, ver)
	if err != nil {
		return nil, coded(ErrCodeSignerNotReady, err.Error())
	}
	s.signer = sig
	return sig, nil
}

// UpsertTaxpayer is the ONLY taxpayer setup entry.
func (s *FiscalService) UpsertTaxpayer(p store.TaxpayerInput) error {
	if p.StoreID == "" {
		p.StoreID = s.storeID
	}
	if p.Country == "" {
		p.Country = "PT"
	}
	if p.Timezone == "" {
		p.Timezone = "Europe/Lisbon"
	}
	if p.TaxRegistrationNumber == "" || p.LegalName == "" || p.AddressDetail == "" || p.City == "" || p.PostalCode == "" {
		return refusal.New(refusal.TaxpayerFieldsRequired, "taxpayer required fields missing")
	}
	for _, f := range []struct {
		name     string
		v        *string
		min, max int
	}{
		{"legal_name", &p.LegalName, 1, domain.SAFTMaxCompanyName},
		{"business_name", &p.BusinessName, 0, domain.SAFTMaxBusinessName},
		{"address_detail", &p.AddressDetail, 1, domain.SAFTMaxAddressDetail},
		{"city", &p.City, 1, domain.SAFTMaxCity},
		{"postal_code", &p.PostalCode, 1, domain.SAFTMaxPostalCode},
	} {
		t, err := domain.ValidateSAFTText("taxpayer."+f.name, *f.v, f.min, f.max)
		if err != nil {
			return err
		}
		*f.v = t
	}
	if err := s.db.EnsureConsumidorFinal(); err != nil {
		return err
	}
	return s.db.UpsertTaxpayer(p)
}

// UpsertATCredentials seals and stores AT password — ONLY credentials write via service.
func (s *FiscalService) UpsertATCredentials(storeID, username, password string) error {
	if storeID == "" {
		storeID = s.storeID
	}
	if username == "" || password == "" {
		return refusal.New(refusal.ATLoginRequired, "username and password required")
	}
	ct, meta, err := protect.Seal(s.dataDir, []byte(password))
	if err != nil {
		return err
	}
	return s.db.UpsertATCredentials(storeID, username, ct, meta)
}

// SeriesRegisterResult is returned by RegisterSeries (ONLY series registration entry).
type SeriesRegisterResult struct {
	IdempotentHit bool
	SeriesCode    string
	DocumentType  string
}

// RegisterSeries calls AT (or mock) and persists ACTIVE series — ONLY series registration entry.
// Same ACTIVE series_code → idempotent (no AT). Different ACTIVE code for same document_type → reject.
func (s *FiscalService) RegisterSeries(ctx context.Context, storeID, seriesCode, docType string, fiscalYear int) (*SeriesRegisterResult, error) {
	if storeID == "" {
		storeID = s.storeID
	}
	docType = strings.ToUpper(strings.TrimSpace(docType))
	if docType == "" {
		docType = "FT"
	}
	if fiscalYear == 0 {
		fiscalYear = time.Now().Year()
	}
	seriesCode = strings.TrimSpace(seriesCode)
	if seriesCode == "" {
		seriesCode = fmt.Sprintf("%s%dDEMO01", docType, fiscalYear)
	}

	st, err := s.db.GetSetupStatus(storeID)
	if err != nil {
		return nil, err
	}
	if !st.TaxpayerOK {
		return nil, coded(ErrCodeTaxpayerMissing, "configure taxpayer first")
	}

	hasSame, err := s.db.ActiveSeriesHasCode(storeID, docType, seriesCode)
	if err != nil {
		return nil, err
	}
	if hasSame {
		return &SeriesRegisterResult{IdempotentHit: true, SeriesCode: seriesCode, DocumentType: docType}, nil
	}

	existingCode, err := s.db.ActiveSeriesCodeForDocType(storeID, docType)
	if err == nil && !strings.EqualFold(existingCode, seriesCode) {
		return nil, coded(ErrCodeSeriesAlreadyActive,
			fmt.Sprintf("%s series already active (%s); refuse registering %s", docType, existingCode, seriesCode))
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}

	// Before AT: a code bound locally to another type cannot be stored (UNIQUE store+series_code),
	// so registering it at AT would leave an orphan series there.
	if boundType, err := s.db.SeriesDocTypeForCode(storeID, seriesCode); err == nil && boundType != docType {
		return nil, coded(ErrCodeSeriesCodeTaken,
			fmt.Sprintf("series code %s is already used by %s; choose another code for %s", seriesCode, boundType, docType))
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}

	cred, err := s.db.GetATCredentials(storeID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, coded(ErrCodeATCredsMissing, "configure AT credentials first")
	}
	if err != nil {
		return nil, err
	}
	pass, err := protect.Open(s.dataDir, cred.PasswordCiphertext, cred.WrapMeta)
	if err != nil {
		return nil, err
	}
	certN, _ := strconv.Atoi(software.CertificateNumber)

	res, err := s.at.RegisterSeries(ctx, at.RegisterRequest{
		Username: cred.Username, Password: string(pass),
		SeriesCode: seriesCode, DocumentType: docType, FiscalYear: fiscalYear, SoftwareCertNumber: certN,
	})
	if err != nil {
		_ = s.db.MarkATCredentialsError(storeID, err.Error())
		return nil, mapSeriesRegisterError(err)
	}
	if err := s.db.UpsertActiveSeries(storeID, docType, seriesCode, res.ValidationCode, fiscalYear); err != nil {
		return nil, err
	}
	_ = s.db.MarkATCredentialsOK(storeID)
	return &SeriesRegisterResult{IdempotentHit: false, SeriesCode: seriesCode, DocumentType: docType}, nil
}

// ActivateFiscal provisions device key + wraps product PEM — ONLY local-PEM activation entry (UAT).
func (s *FiscalService) ActivateFiscal(storeID, productPEM string) error {
	if storeID == "" {
		storeID = s.storeID
	}
	if os.Getenv("FISCAL_ALLOW_LOCAL_PROVISION") != "1" {
		return fmt.Errorf("fiscal: local provision disabled (use Ops activate + activate-from-cloud)")
	}
	productPEM = strings.TrimSpace(productPEM)
	if productPEM == "" {
		return fmt.Errorf("fiscal: product_private_key_pem required")
	}
	var nif string
	err := s.db.SQL.QueryRow(`SELECT tax_registration_number FROM taxpayer_settings WHERE store_id=?`, storeID).Scan(&nif)
	if err != nil {
		return coded(ErrCodeTaxpayerMissing, "configure taxpayer first")
	}

	dev, err := s.ensureDeviceKey()
	if err != nil {
		return err
	}
	wrapped, err := signer.WrapProductPEM(&dev.Private.PublicKey, []byte(productPEM))
	if err != nil {
		return err
	}
	inner, err := signer.LoadPEM([]byte(productPEM), 1)
	if err != nil {
		return fmt.Errorf("fiscal: product PEM: %w", err)
	}
	pub, err := inner.PublicKeyPEM()
	if err != nil {
		return err
	}
	deviceID := strings.TrimSpace(s.cloud.DeviceID)
	if deviceID == "" {
		deviceID = "device-local"
	}
	if err := s.db.SaveActivation(store.ActivationInput{
		InstallationID:     "inst-" + uuid.NewString(),
		StoreID:            storeID,
		TaxpayerNIF:        nif,
		DeviceID:           deviceID,
		DevicePublicKey:    dev.PublicPEM,
		KeyProtectionLevel: "SOFTWARE",
		KeyVersion:         1,
		PublicKeyPEM:       pub,
		WrappedPrivateKey:  wrapped,
	}); err != nil {
		return err
	}
	sig, err := signer.NewUnwrappingSigner(s.dataDir, wrapped, 1)
	if err != nil {
		return err
	}
	s.signer = sig
	return nil
}

// RegisterCloudDevice ensures B' and POSTs register — ONLY device-register orchestration.
func (s *FiscalService) RegisterCloudDevice(ctx context.Context) error {
	if s == nil {
		return fmt.Errorf("fiscal: service nil")
	}
	if strings.TrimSpace(s.cloud.APIBase) == "" || strings.TrimSpace(s.cloud.JWT) == "" || strings.TrimSpace(s.cloud.DeviceID) == "" {
		return coded(ErrCodeCloudNotPaired, "pair print agent with restaurant first")
	}
	dev, err := s.ensureDeviceKey()
	if err != nil {
		return err
	}
	cli := &fiscalsigning.Client{APIBase: s.cloud.APIBase, JWT: s.cloud.JWT}
	_, _, err = cli.RegisterDevicePublicKey(ctx, dev.PublicPEM)
	return cloudCallErr(err)
}

// ActivateFromCloud registers B' and pulls Ops-wrapped C — ONLY cloud activation entry.
func (s *FiscalService) ActivateFromCloud(ctx context.Context, storeID string) error {
	if storeID == "" {
		storeID = s.storeID
	}
	if !s.cloudPaired() {
		return coded(ErrCodeCloudNotPaired, "pair print agent with restaurant first")
	}
	if err := s.RegisterCloudDevice(ctx); err != nil {
		return err
	}
	var nif string
	err := s.db.SQL.QueryRow(`SELECT tax_registration_number FROM taxpayer_settings WHERE store_id=?`, storeID).Scan(&nif)
	if err != nil {
		return coded(ErrCodeTaxpayerMissing, "configure taxpayer first")
	}

	cli := &fiscalsigning.Client{APIBase: s.cloud.APIBase, JWT: s.cloud.JWT}
	if strings.TrimSpace(s.cloud.APIBase) != "" && strings.TrimSpace(s.cloud.JWT) != "" {
		if err := s.PullAndSaveStorePolicy(ctx, storeID); err != nil {
			ok, _, _, _ := s.db.FiscalProfileOK(storeID)
			if !ok {
				return err
			}
		}
	} else {
		ok, _, _, _ := s.db.FiscalProfileOK(storeID)
		if !ok {
			return coded(ErrCodeFiscalProfileMissing, "ops fiscal_profile not configured")
		}
	}

	dev, err := s.ensureDeviceKey()
	if err != nil {
		return err
	}
	bundle, err := cli.PullProvision(ctx)
	if err != nil {
		if errors.Is(err, fiscalsigning.ErrNotActive) {
			return coded(ErrCodeOpsActivatePending, "ops has not activated fiscal signing yet")
		}
		return cloudCallErr(err)
	}
	if err := s.db.SaveActivation(store.ActivationInput{
		InstallationID:     bundle.InstallationID,
		StoreID:            storeID,
		TaxpayerNIF:        nif,
		DeviceID:           s.cloud.DeviceID,
		DevicePublicKey:    dev.PublicPEM,
		KeyProtectionLevel: "SOFTWARE",
		KeyVersion:         bundle.SigningKeyVersion,
		PublicKeyPEM:       bundle.ProductPublicKeyPEM,
		WrappedPrivateKey:  bundle.WrappedPrivateKey,
	}); err != nil {
		return err
	}
	sig, err := signer.NewUnwrappingSigner(s.dataDir, bundle.WrappedPrivateKey, bundle.SigningKeyVersion)
	if err != nil {
		return err
	}
	s.signer = sig
	return nil
}

// ensureDeviceKey loads or creates the local device keypair — ONLY device-key ensure path.
func (s *FiscalService) ensureDeviceKey() (*signer.DeviceBundle, error) {
	if dev, err := signer.LoadDeviceKey(s.dataDir); err == nil {
		return dev, nil
	}
	dev, err := signer.GenerateDeviceKey()
	if err != nil {
		return nil, err
	}
	if err := signer.SaveDeviceKey(s.dataDir, dev); err != nil {
		return nil, err
	}
	return dev, nil
}

// TryPullCloudProvisionIfNeeded reconciles cloud signing on Agent start (ONLY startup cloud sync).
// - Local active + cloud not_active/revoked → ClearLocalActivation (no per-issue cloud check).
// - Local not active + taxpayer OK → register + pull when Ops already activated.
func (s *FiscalService) TryPullCloudProvisionIfNeeded(ctx context.Context) {
	if s == nil || s.db == nil || !s.cloudPaired() {
		return
	}
	st, err := s.db.GetSetupStatus(s.storeID)
	if err != nil {
		return
	}
	if st.ActivatedOK {
		cli := &fiscalsigning.Client{APIBase: s.cloud.APIBase, JWT: s.cloud.JWT}
		_, pullErr := cli.PullProvision(ctx)
		if errors.Is(pullErr, fiscalsigning.ErrNotActive) {
			if clearErr := s.db.ClearLocalActivation(); clearErr == nil {
				s.signer = nil
			}
		}
		if !st.FiscalProfileOK {
			if err := s.PullAndSaveStorePolicy(ctx, s.storeID); err != nil {
				log.Printf("fiscal: pull store policy: %v", err)
			}
		}
		return
	}
	if !st.TaxpayerOK {
		return
	}
	if err := s.ActivateFromCloud(ctx, s.storeID); err != nil {
		log.Printf("fiscal: auto activate-from-cloud: %v", err)
	}
}

// SetupStatus is what a signed-in operator receives: the store, this running Agent and the operator.
type SetupStatus struct {
	store.SetupStatus
	CloudPairedOK      bool `json:"cloud_paired_ok"`
	PINMustChange      bool `json:"pin_must_change"` // see store.OperatorSessionState
	OperatorCanIssueNC bool `json:"operator_can_issue_nc"`
	ReadyToCredit      bool `json:"ready_to_credit"`
	ReadyToDebit       bool `json:"ready_to_debit"`
}

// SetupStatus is the ONLY builder of that answer: after a setting is saved Admin replaces its whole status
// with it, so a second, shorter version would hide buttons.
func (s *FiscalService) SetupStatus(storeID, operatorID string) (*SetupStatus, error) {
	if storeID == "" {
		storeID = s.storeID
	}
	base, err := s.db.GetSetupStatus(storeID)
	if err != nil {
		return nil, err
	}
	sess, err := s.db.GetOperatorSessionState(storeID, operatorID)
	if err != nil {
		return nil, err
	}
	canNC, err := s.db.OperatorCanIssueNC(storeID, operatorID)
	if err != nil && !errors.Is(err, store.ErrNotFound) { // not found: deactivated a moment ago
		return nil, err
	}
	return &SetupStatus{
		SetupStatus:        *base,
		CloudPairedOK:      s.cloudPaired(),
		PINMustChange:      sess.PINMustChange,
		OperatorCanIssueNC: canNC,
		ReadyToCredit:      base.NCSeriesOK && base.ActivatedOK && base.OperatorOK && canNC,
		ReadyToDebit:       base.NDSeriesOK && base.ActivatedOK && base.OperatorOK && canNC,
	}, nil
}

// IssueDocument signs a sale snapshot as FT / FS / FR.
func (s *FiscalService) IssueDocument(ctx context.Context, req domain.IssueRequest, docType domain.DocumentType) (*domain.IssueResult, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("fiscal: service not configured")
	}
	if req.RequestID == "" {
		return nil, refusal.New(refusal.RequestIncomplete, "request_id required")
	}
	if req.StoreID == "" {
		req.StoreID = s.storeID
	}
	if req.OperatorID == "" {
		return nil, refusal.New(refusal.RequestIncomplete, "operator_id required")
	}
	if len(req.Snapshot.Lines) == 0 {
		return nil, refusal.New(refusal.LinesRequired, "lines required")
	}
	if err := validateSaleText(&req.Snapshot); err != nil {
		return nil, err
	}
	switch docType {
	case domain.DocumentFT, domain.DocumentFS, domain.DocumentFR:
	default:
		return nil, refusal.New(refusal.RequestIncomplete, "document_type must be FT, FS, or FR")
	}
	_, profile, _, err := s.db.FiscalProfileOK(req.StoreID)
	if err != nil {
		return nil, err
	}
	docType, err = domain.ApplyFSLimit(docType, req.Snapshot, profile == "retail")
	if err != nil {
		return nil, err
	}
	ok, err := s.db.HasActiveSeries(req.StoreID, string(docType))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, coded(ErrCodeSeriesMissing, fmt.Sprintf("no ACTIVE %s series with validation_code", docType))
	}
	sig, err := s.ensureSigner()
	if err != nil {
		return nil, err
	}
	rec, err := s.db.IssueFT(ctx, sig, store.IssueParams{
		StoreID: req.StoreID, RequestID: req.RequestID, DocType: docType,
		Snapshot: req.Snapshot, OperatorID: req.OperatorID, StationID: req.StationID,
		FiscalTerminalID: req.FiscalTerminalID, FiscalTerminalLabel: req.FiscalTerminalLabel,
		InvoiceLocale: s.invoiceLocale(), ProformaID: req.ProformaID, DeliveryNoteIDs: req.DeliveryNoteIDs, ConfirmReinvoice: req.ConfirmReinvoice,
		ConsultaIDs: req.ConsultaIDs, TableSessionIDs: req.TableSessionIDs,
	})
	if errors.Is(err, store.ErrNotFound) {
		return nil, coded(ErrCodeNotFound, "linked document not found")
	}
	if errors.Is(err, store.ErrProformaNotAllowed) {
		return nil, coded(ErrCodeProformaNotAllowed, "proforma cannot be linked")
	}
	if errors.Is(err, store.ErrConsultaNotAllowed) {
		return nil, coded(ErrCodeConsultaNotAllowed, "consulta de mesa cannot be linked")
	}
	if errors.Is(err, store.ErrDeliveryNotAllowed) {
		return nil, coded(ErrCodeDeliveryNotAllowed, "delivery note cannot be linked")
	}
	if errors.Is(err, store.ErrClockRollback) {
		return nil, coded(ErrCodeClockRollback, "system clock is earlier than last issued document")
	}
	if err != nil {
		return nil, err
	}
	return issueResult(rec), nil
}

func issueResult(rec *store.IssueRecord) *domain.IssueResult {
	return &domain.IssueResult{
		DocumentID: rec.DocumentID, InvoiceNo: rec.InvoiceNo, ATCUD: rec.ATCUD,
		DocumentType: rec.DocumentType, DocumentStatus: rec.DocumentStatus,
		PrintJobID: rec.PrintJobID, PrintStatus: rec.PrintStatus,
		IssuedAt: rec.IssuedAt, IdempotentHit: rec.IdempotentHit,
	}
}

// GetByRequestID looks up a prior issue.
func (s *FiscalService) GetByRequestID(storeID, requestID string) (*domain.IssueResult, error) {
	if storeID == "" {
		storeID = s.storeID
	}
	rec, err := s.db.GetByRequestID(storeID, requestID)
	if err != nil {
		return nil, err
	}
	rec.IdempotentHit = true
	return issueResult(rec), nil
}

// GetPrintJob proxies store.
func (s *FiscalService) GetPrintJob(id string) (*store.PrintJobView, error) {
	return s.db.GetPrintJob(id)
}

// DB exposes the store to the API handlers.
func (s *FiscalService) DB() *store.DB { return s.db }
