package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type config struct {
	APIBase         string            `json:"api_base"`
	AgentJWT        string            `json:"agentjwt"`
	DeviceID        string            `json:"device_id"`
	RestaurantID    string            `json:"restaurant_id,omitempty"`
	PrinterHost     string            `json:"printer_host,omitempty"`
	DefaultPrinter  string            `json:"default_printer,omitempty"` // legacy file field; not used for receipt routing
	CashierPrinter  string            `json:"cashier_printer,omitempty"` // legacy; cleared on save, not used for routing
	StationPrinters map[string]string `json:"station_printers,omitempty"`
	Schedule        *scheduleConfig   `json:"schedule,omitempty"`
	Poll            *pollConfig       `json:"poll,omitempty"`
	// SupabaseURL: optional explicit Supabase Realtime URL (e.g. https://xxx.supabase.co); if omitted, inferred from api_base.
	SupabaseURL string `json:"supabase_url,omitempty"`
	// AnonKey + AccessToken + RefreshToken: Supabase Auth session for Realtime (not agentjwt).
	AnonKey      string `json:"anon_key,omitempty"`
	AccessToken  string `json:"access_token,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	// NotificationMode: "realtime" (default) or "polling" (fallback).
	NotificationMode string `json:"notification_mode,omitempty"`
	// UILocale: zh | en | pt — Admin + tray UI; invoice chrome via locale.InvoiceLocaleFromUI (scheme A).
	UILocale string `json:"ui_locale,omitempty"`
	// ValidUntil: RFC3339 from claim; used for tray renewal hints (half-year credential).
	ValidUntil string `json:"valid_until,omitempty"`
	// TextEncoding: auto (Han as bitmap) | han_firmware | utf8 | latin — thermal glyphs; see docs/fiscal-thermal-text-encoding.zh.md
	TextEncoding string `json:"text_encoding,omitempty"`
	// StationPtNameSize: station_ticket first dish name (print_names[0]) Font A size — "1x2" (default) | "2x2".
	StationPtNameSize string `json:"station_pt_name_size,omitempty"`
	// HanBitmapFontPx: Mesa ticket Chinese bitmap base (1×1 cell); 16–40, default 22. Agent-local only.
	HanBitmapFontPx int `json:"han_bitmap_font_px,omitempty"`
	// StationNameOneLine: station_ticket — each print_names entry at most one paper line (hard discard).
	StationNameOneLine bool `json:"station_name_one_line,omitempty"`
	// StationNoteOneLine: station_ticket — note (» …) at most one paper line (hard discard).
	StationNoteOneLine bool `json:"station_note_one_line,omitempty"`
	// PrintBuzzer: beep after cut — off (default) | esc_b | bel | drawer. See printer_buzzer.go.
	PrintBuzzer string `json:"print_buzzer,omitempty"`
	// FiscalAllowLocalProvision: allow Admin activate with pasted product PEM (UAT only).
	// nil / omitted → default false (Ops cloud provision). Explicit true enables.
	// Env FISCAL_ALLOW_LOCAL_PROVISION wins when set (CI / forced override).
	FiscalAllowLocalProvision *bool `json:"fiscal_allow_local_provision,omitempty"`
	// FiscalATEnv: mock | test | prod. Set → wins over process FISCAL_AT_ENV (product path).
	// Empty → process FISCAL_AT_ENV (CI) or mock. Invalid → Fiscal start fails.
	FiscalATEnv string `json:"fiscal_at_env,omitempty"`
	// AT live (test/prod) materials — product path is config.json only (docs/fiscal-at-live-integration.zh.md §4.1).
	// Relative paths resolve against the Agent install dir (exe dir).
	FiscalATClientCert     string `json:"fiscal_at_client_cert,omitempty"`
	FiscalATClientCertPass string `json:"fiscal_at_client_cert_pass,omitempty"`
	FiscalATPasswordPubkey string `json:"fiscal_at_password_pubkey,omitempty"`
	FiscalATSeriesURL      string `json:"fiscal_at_series_url,omitempty"`
	FiscalATTransportURL   string `json:"fiscal_at_transport_url,omitempty"`
	// FiscalAllowLAN: allow Admin listen on LAN (0.0.0.0:17880). nil/false → loopback only.
	// Product path: Admin → config.json only (no FISCAL_ALLOW_LAN / FISCAL_BIND).
	FiscalAllowLAN *bool `json:"fiscal_allow_lan,omitempty"`
	// CashDrawerPin: ESC/POS drawer kick pin 2 or 5 (default 2). ONLY Agent config path.
	CashDrawerPin int `json:"cash_drawer_pin,omitempty"`
}

// hasRealtimeSession is true when claim returned Supabase Auth credentials for Realtime.
func (c *config) hasRealtimeSession() bool {
	if c == nil {
		return false
	}
	return strings.TrimSpace(c.AnonKey) != "" &&
		strings.TrimSpace(c.AccessToken) != "" &&
		strings.TrimSpace(c.RefreshToken) != ""
}

// resolveNotificationMode returns the configured mode or default to realtime.
func (c *config) resolveNotificationMode() NotificationMode {
	mode := NotificationMode(c.NotificationMode)
	if mode == NotificationModePolling {
		return NotificationModePolling
	}
	return NotificationModeRealtime
}

// getSupabaseURL returns the Realtime/Auth edge URL after aligning same-host
// supabase_url scheme with api_base (Mode B Tunnel proto mismatch heal).
func (c *config) getSupabaseURL() string {
	_ = alignSupabaseURLWithAPIBase(c)
	if strings.TrimSpace(c.SupabaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(c.SupabaseURL), "/")
	}
	return inferSupabaseURL(c.APIBase)
}

// alignSupabaseURLWithAPIBase is the sole heal for claim/proxy writing http:// on the
// same host the agent reached via https:// api_base. Different hosts (cloud Supabase
// project URL vs Vercel app) are left unchanged. Returns true if SupabaseURL changed.
func alignSupabaseURLWithAPIBase(c *config) bool {
	if c == nil {
		return false
	}
	apiOrigin, apiHost, ok := httpOriginAndHost(c.APIBase)
	if !ok {
		return false
	}
	sb := strings.TrimSpace(c.SupabaseURL)
	if sb == "" {
		return false
	}
	_, sbHost, ok := httpOriginAndHost(sb)
	if !ok || !strings.EqualFold(apiHost, sbHost) {
		return false
	}
	want := strings.TrimRight(apiOrigin, "/")
	cur := strings.TrimRight(sb, "/")
	if strings.EqualFold(cur, want) {
		if cur != want {
			c.SupabaseURL = want
			return true
		}
		return false
	}
	c.SupabaseURL = want
	return true
}

func httpOriginAndHost(raw string) (origin string, host string, ok bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", false
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "", "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", "", false
	}
	return scheme + "://" + u.Host, u.Hostname(), true
}

// persistAlignedSupabaseURL writes config when same-host scheme heal changed the file.
func persistAlignedSupabaseURL(path string, c *config) {
	if c == nil || path == "" {
		return
	}
	if !alignSupabaseURLWithAPIBase(c) {
		return
	}
	if err := saveConfig(path, c); err != nil {
		return
	}
}

// configPathOverride is set by tests only.
var configPathOverride string

func defaultConfigPath() string {
	if configPathOverride != "" {
		return configPathOverride
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "farvoo-fiscal-agent.json"
	}
	return filepath.Join(home, ".config", "farvoo-fiscal-agent", "config.json")
}

func loadConfig(path string) (*config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c config
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

func saveConfig(path string, c *config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o600)
}

func normalizeHostPort(hostPort string, defaultPort string) string {
	hostPort = strings.TrimSpace(hostPort)
	if hostPort == "" {
		return ""
	}
	if strings.Contains(hostPort, ":") {
		return hostPort
	}
	return hostPort + ":" + defaultPort
}

func isReceiptPrintJobType(jobType string) bool {
	return jobType == "order_receipt" || jobType == "pre_bill"
}

func (c *config) resolveReceiptPrinterID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", fmt.Errorf("receipt_printer_id required")
	}
	if id == "cashier" {
		return "", fmt.Errorf("receipt_printer_id cashier is no longer supported; use station:{id}")
	}
	const prefix = "station:"
	if !strings.HasPrefix(id, prefix) {
		return "", fmt.Errorf("unknown receipt_printer_id %q", id)
	}
	sid := strings.TrimSpace(id[len(prefix):])
	if sid == "" {
		return "", fmt.Errorf("invalid receipt_printer_id")
	}
	if c.StationPrinters != nil {
		if v := strings.TrimSpace(c.StationPrinters[sid]); v != "" {
			return v, nil
		}
	}
	return "", fmt.Errorf("no station_printers mapping for print_station_id %s", sid)
}

func (c *config) printerAddrForJob(job printJob) (string, error) {
	if isReceiptPrintJobType(job.Type) {
		var p struct {
			ReceiptPrinterID string `json:"receipt_printer_id"`
		}
		_ = json.Unmarshal(job.Payload, &p)
		return c.resolveReceiptRouting(job, p.ReceiptPrinterID)
	}

	if job.Type == "station_ticket" {
		var p struct {
			PrintStationID string `json:"print_station_id"`
		}
		_ = json.Unmarshal(job.Payload, &p)
		sid := strings.TrimSpace(p.PrintStationID)
		if sid == "" {
			return "", fmt.Errorf("station_ticket missing print_station_id")
		}
		if c.StationPrinters != nil {
			if v := strings.TrimSpace(c.StationPrinters[sid]); v != "" {
				return v, nil
			}
		}
		return "", fmt.Errorf("no station_printers mapping for print_station_id %s", sid)
	}

	// Unknown job types: do not route to cashier (keeps roles separate).
	return "", fmt.Errorf("unsupported print job type %q", job.Type)
}

// pairing is what claiming a pair code gives this PC, and all that pairing may change in config.json.
type pairing struct {
	APIBase      string
	AgentJWT     string
	DeviceID     string
	RestaurantID string
	ValidUntil   string
	SupabaseURL  string
	AnonKey      string
	AccessToken  string
	RefreshToken string
}

// pairedConfig is the ONLY way a pairing gets into config.json: the saved config with p written into it, so
// every setting of this PC stays. What belongs to the restaurant itself goes when another one is paired.
func pairedConfig(configPath string, p pairing) *config {
	c, err := loadConfig(configPath)
	if err != nil {
		c = &config{}
	}
	if !sameRestaurant(c.RestaurantID, p.RestaurantID) {
		c.StationPrinters, c.Schedule, c.Poll = nil, nil, nil
	}
	c.APIBase, c.AgentJWT, c.DeviceID, c.RestaurantID, c.ValidUntil = p.APIBase, p.AgentJWT, p.DeviceID, p.RestaurantID, p.ValidUntil
	c.SupabaseURL, c.AnonKey, c.AccessToken, c.RefreshToken = p.SupabaseURL, p.AnonKey, p.AccessToken, p.RefreshToken
	_ = alignSupabaseURLWithAPIBase(c)
	return c
}

// sameRestaurant: a config from before restaurant_id was saved counts as the restaurant paired now.
func sameRestaurant(saved, paired string) bool {
	saved = strings.TrimSpace(saved)
	return saved == "" || saved == strings.TrimSpace(paired)
}

// mappedPrinterTargets returns deduplicated routing targets from station_printers.
func (c *config) mappedPrinterTargets() []printerTarget {
	if c == nil || c.StationPrinters == nil {
		return nil
	}
	seen := make(map[string]bool)
	var out []printerTarget
	for _, addr := range c.StationPrinters {
		addr = strings.TrimSpace(addr)
		if addr == "" {
			continue
		}
		pt, err := parsePrinterTarget(addr)
		if err != nil {
			continue
		}
		key := targetKey(pt)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, pt)
	}
	return out
}

func deviceIDForPairing(configPath string) string {
	if prev, err := loadConfig(configPath); err == nil {
		if id := strings.TrimSpace(prev.DeviceID); looksLikeUUID(id) {
			return id
		}
	}
	return newUUID()
}

func looksLikeUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, ch := range s {
		switch i {
		case 8, 13, 18, 23:
			if ch != '-' {
				return false
			}
		default:
			if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
				return false
			}
		}
	}
	return true
}
