package bootstrap

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/api"
	"farvoo-fiscal-agent/internal/fiscal/at"
	"farvoo-fiscal-agent/internal/fiscal/locale"
	fiscalprint "farvoo-fiscal-agent/internal/fiscal/print"
	"farvoo-fiscal-agent/internal/fiscal/netclock"
	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/signer"
	"farvoo-fiscal-agent/internal/fiscal/software"
	"farvoo-fiscal-agent/internal/fiscal/store"
	"farvoo-fiscal-agent/internal/fiscal/worker"
)

// Options holds store path and bind settings.
type Options struct {
	DBPath                    string
	DataDir                   string
	BindAddr                  string
	AllowLAN                  bool // H2: required for 0.0.0.0 / non-loopback BindAddr (no env)
	Version                   string // main.Version (VERSION via ldflags) → software.SetVersion
	StoreID                   string
	SigningKeyPEMPath         string
	Seed                      bool
	PrintSink                 worker.Sink // Memory UAT / fiscal-local; Agent uses PrintBytesFn
	ATClient                  at.Client
	StationPrintersFn         worker.StationPrintersFn // live config.station_printers
	StationMetaFn             func() []api.StationMeta // cloud print_stations labels; may be nil
	PrintBytesFn              worker.PrintBytesFn      // Agent: parsePrinterTarget+printToTarget ONLY
	UILocaleGet               func() string            // nil → file prefs under DataDir
	UILocaleSet               func(string) error
	LanAccessGet              func() (api.LanAccessSnapshot, error)
	LanAccessSet              func(allow bool) (api.LanAccessSnapshot, error)
	CashDrawerPinGet          func() int
	CashDrawerPinSet          func(pin int) error
	Restart                   func() // closes this Runtime and starts another one; needed to restore a backup
	AutoSessionSecretFile     bool // ONLY fiscal_embed sets true (Retail session_hmac.key)
}

// Runtime is a started fiscal stack (HTTP optional).
type Runtime struct {
	DB      *store.DB
	Service *service.FiscalService
	Worker  *worker.Worker
	Sink    *worker.MemorySink
	Server  *http.Server
	Mux     *http.ServeMux
	DataDir string
	StoreID string
	// OpenCashDrawer kicks the local-default station (Farvoo hang-queue / no HTTP session).
	OpenCashDrawer func() error
	cancel         context.CancelFunc
}

// StartCore opens DB, optional seed, starts print worker — no Listen.
// ONLY core bootstrap path used by Agent embed and fiscal-local.
func StartCore(opts Options) (*Runtime, error) {
	software.SetVersion(opts.Version)
	if opts.DBPath == "" {
		return nil, fmt.Errorf("bootstrap: DBPath required")
	}
	if opts.StoreID == "" {
		opts.StoreID = "store-demo-001"
	}
	if opts.DataDir == "" {
		opts.DataDir = filepath.Join(filepath.Dir(opts.DBPath), "secure")
	}
	if err := os.MkdirAll(opts.DataDir, 0o700); err != nil {
		return nil, err
	}

	atEnv, err := at.EnvFromProcess()
	if err != nil {
		return nil, err
	}
	if opts.Seed && atEnv != at.EnvMock {
		return nil, fmt.Errorf("bootstrap: Seed (demo validation code) requires FISCAL_AT_ENV=mock, got %s", atEnv)
	}

	if err := service.ApplyPendingRestore(opts.DBPath, opts.DataDir); err != nil {
		return nil, fmt.Errorf("bootstrap: restore: %w", err)
	}
	db, err := store.Open(opts.DBPath)
	if err != nil {
		return nil, err
	}
	if err := db.EnsureATEnvStamp(string(atEnv)); err != nil {
		_ = db.Close()
		return nil, err
	}

	if opts.Seed {
		if opts.SigningKeyPEMPath == "" {
			_ = db.Close()
			return nil, fmt.Errorf("bootstrap: SigningKeyPEMPath required when Seed=true")
		}
		_ = os.Setenv("FISCAL_ALLOW_DEV_KEY", "1")
		sig, err := signer.LoadPEMFile(opts.SigningKeyPEMPath, 1)
		if err != nil {
			_ = db.Close()
			return nil, err
		}
		pub, err := sig.PublicKeyPEM()
		if err != nil {
			_ = db.Close()
			return nil, err
		}
		year := time.Now().Year()
		if err := db.SeedDemoFromKeyFile(store.SeedDemoParams{
			StoreID: opts.StoreID, TaxpayerNIF: "517535009", LegalName: "Farvoo Demo Lda",
			Address: "Rua Demo 1", City: "Lisboa", PostalCode: "1000-001", Timezone: "Europe/Lisbon",
			SeriesCode:                fmt.Sprintf("FT%dDEMO01", year),
			ValidationCode:            "CSDF7T5H", FiscalYear: year,
			OperatorID: "op-demo-cashier", OperatorName: "Demo Admin", SigningKeyVersion: 1,
			InstallationID: "inst-demo-001", DeviceID: "device-demo-001", DevicePublicKey: "DEV-DEVICE-PUB",
		}, opts.SigningKeyPEMPath, pub); err != nil {
			_ = db.Close()
			return nil, err
		}
	}

	svc := service.New(db, nil, opts.ATClient, opts.DataDir, opts.StoreID)
	if wrapped, _, ver, err := db.ActiveSigningKey(); err == nil {
		if sig, err2 := signer.NewUnwrappingSigner(opts.DataDir, wrapped, ver); err2 == nil {
			svc.SetSigner(sig)
		}
	}

	// Before anything can be issued.
	if err := svc.StartDatabaseGuard(opts.Restart); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("bootstrap: database check: %w", err)
	}

	uiGet := opts.UILocaleGet
	uiSet := opts.UILocaleSet
	if uiGet == nil || uiSet == nil {
		prefs := &locale.PrefsFile{Path: locale.PathInDataDir(opts.DataDir)}
		if uiGet == nil {
			uiGet = prefs.Get
		}
		if uiSet == nil {
			uiSet = prefs.Set
		}
	}
	svc.UILocaleFn = uiGet

	pinGet := opts.CashDrawerPinGet
	pinSet := opts.CashDrawerPinSet
	if pinGet == nil || pinSet == nil {
		pinPrefs := &fiscalprint.PinPrefsFile{Path: fiscalprint.PathInDataDir(opts.DataDir)}
		if pinGet == nil {
			pinGet = pinPrefs.Get
		}
		if pinSet == nil {
			pinSet = pinPrefs.Set
		}
	}

	mem := &worker.MemorySink{}
	sink := opts.PrintSink
	if sink == nil {
		sink = mem
	}
	w := &worker.Worker{
		DB: db, StoreID: opts.StoreID, Sink: sink,
		StationPrintersFn: opts.StationPrintersFn,
		PrintBytesFn:      opts.PrintBytesFn,
		CashDrawerPinFn:   pinGet,
	}
	ctx, cancel := context.WithCancel(context.Background())
	go w.Loop(ctx, 200*time.Millisecond)
	go svc.RunMovementReports(ctx)
	network := netclock.New(svc.CloudAPIBase)
	db.SetNetworkTime(network.Now)
	go network.Run(ctx)

	mux := http.NewServeMux()
	sessions, err := api.NewSessionManager(opts.DataDir, opts.AutoSessionSecretFile)
	if err != nil {
		cancel()
		svc.StopDatabaseGuard()
		_ = db.Close()
		return nil, fmt.Errorf("bootstrap: session manager: %w", err)
	}
	handlerDeps := api.HandlerDeps{
		Fiscal: svc, StoreID: opts.StoreID, DataDir: opts.DataDir,
		StationPrintersFn: opts.StationPrintersFn,
		StationMetaFn:     opts.StationMetaFn,
		UILocaleGet:       uiGet,
		UILocaleSet:       uiSet,
		LanAccessGet:      opts.LanAccessGet,
		LanAccessSet:      opts.LanAccessSet,
		CashDrawerPinGet:  pinGet,
		CashDrawerPinSet:  pinSet,
		PrintBytesFn:      opts.PrintBytesFn,
		Sessions:          sessions,
	}
	if err := MountRoutes(mux, handlerDeps); err != nil {
		cancel()
		svc.StopDatabaseGuard()
		_ = db.Close()
		return nil, err
	}

	return &Runtime{
		DB: db, Service: svc, Worker: w, Sink: mem, Mux: mux,
		DataDir: opts.DataDir, StoreID: opts.StoreID, cancel: cancel,
		OpenCashDrawer: func() error {
			_, _, err := api.KickCashDrawerOnLocalDefault(handlerDeps)
			return err
		},
	}, nil
}

// MountRoutes registers fiscal API + Admin UI on mux (ONLY HTTP mount path).
func MountRoutes(mux *http.ServeMux, deps api.HandlerDeps) error {
	if err := api.Mount(mux, deps); err != nil {
		return err
	}
	registerFiscalUIRoutes(mux)
	mux.HandleFunc("GET /", serveAdminHTML)
	mux.HandleFunc("GET /admin", serveAdminHTML)
	mux.HandleFunc("GET /fiscal", serveAdminHTML)
	mux.HandleFunc("GET /fiscal/", serveAdminHTML)
	return nil
}

// Listen starts HTTP on BindAddr using rt.Mux.
func (rt *Runtime) Listen(bindAddr string) error {
	if bindAddr == "" {
		bindAddr = "127.0.0.1:17880"
	}
	if rt.Mux == nil {
		return fmt.Errorf("bootstrap: mux nil")
	}
	const maxRequestBodyBytes = 10 << 20 // 10 MiB
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
		}
		rt.Mux.ServeHTTP(w, r)
	})
	srv := &http.Server{
		Addr:              bindAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		err := srv.ListenAndServe()
		if err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()
	select {
	case err := <-errCh:
		return err
	case <-time.After(150 * time.Millisecond):
	}
	rt.Server = srv
	return nil
}

// Start = StartCore + Listen (fiscal-local / agent embed convenience).
func Start(opts Options) (*Runtime, error) {
	if opts.BindAddr == "" {
		opts.BindAddr = "127.0.0.1:17880"
	}
	rt, err := StartCore(opts)
	if err != nil {
		return nil, err
	}
	if err := validateBindAddr(opts.BindAddr, opts.AllowLAN); err != nil {
		_ = rt.Close()
		return nil, err
	}
	if err := rt.Listen(opts.BindAddr); err != nil {
		_ = rt.Close()
		return nil, err
	}
	return rt, nil
}

// Close shuts down worker and HTTP.
func (rt *Runtime) Close() error {
	if rt.cancel != nil {
		rt.cancel()
	}
	if rt.Server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = rt.Server.Shutdown(ctx)
	}
	if rt.Service != nil {
		rt.Service.StopDatabaseGuard()
	}
	if rt.DB != nil {
		return rt.DB.Close()
	}
	return nil
}

func serveAdminHTML(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(adminHTML))
}
