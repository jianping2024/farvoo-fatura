package main

import (
	"errors"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

type printerListEntry struct {
	Addr  string `json:"addr"`
	Label string `json:"label"`
}

type setupRequestBody struct {
	StationPrinters   map[string]string `json:"station_printers"`
	ForceTakeover     bool              `json:"force_takeover,omitempty"`
	UILocale          string            `json:"ui_locale,omitempty"`
	TextEncoding      string            `json:"text_encoding,omitempty"`
	StationPtNameSize string            `json:"station_pt_name_size,omitempty"`
}

func discoverAllPrinters(timeout time.Duration, workers int) (tcp []printerListEntry, winspool []printerListEntry, err error) {
	if workers <= 0 {
		workers = 32
	}
	if timeout <= 0 {
		timeout = 600 * time.Millisecond
	}
	found, err := discoverPrinters9100(timeout, workers)
	if err != nil {
		return nil, nil, err
	}
	for _, p := range found {
		tcp = append(tcp, printerListEntry{
			Addr:  schemeTCP + ":" + p.Addr,
			Label: p.Addr + " (LAN)",
		})
	}
	tcp = dedupePrinterList(tcp)
	names, _ := listWinspoolPrinterNames()
	sort.Strings(names)
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		winspool = append(winspool, printerListEntry{
			Addr:  schemeWinspool + ":" + name,
			Label: name + " (USB / Windows)",
		})
	}
	winspool = dedupePrinterList(winspool)
	return tcp, winspool, nil
}

func dedupePrinterList(list []printerListEntry) []printerListEntry {
	if len(list) < 2 {
		return list
	}
	out := make([]printerListEntry, 0, len(list))
	seen := make(map[string]struct{}, len(list))
	for _, p := range list {
		addr := strings.TrimSpace(p.Addr)
		if addr == "" {
			continue
		}
		key := strings.ToLower(strings.Join(strings.Fields(addr), " "))
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		p.Addr = addr
		p.Label = strings.TrimSpace(p.Label)
		out = append(out, p)
	}
	return out
}

func reloadConfig(configPath string, fallback *config) *config {
	if c, err := loadConfig(configPath); err == nil {
		return c
	}
	if fallback != nil {
		return fallback
	}
	return &config{}
}

func writeConfigureState(w http.ResponseWriter, cfg *config) {
	stationCount := 0
	if cfg.StationPrinters != nil {
		stationCount = len(cfg.StationPrinters)
	}
	loc := cfg.uiLocale()
	writePairJSON(w, http.StatusOK, map[string]any{
		"paired":                strings.TrimSpace(cfg.AgentJWT) != "",
		"api_base":              cfg.APIBase,
		"device_id":             cfg.DeviceID,
		"station_printers":      cfg.StationPrinters,
		"station_count":         stationCount,
		"ui_locale":             loc,
		"text_encoding":          normalizeTextEncoding(cfg.TextEncoding),
		"station_pt_name_size":   normalizeStationPtNameSize(cfg.StationPtNameSize),
		"han_bitmap_font_px":     resolveHanBitmapFontPx(cfg.HanBitmapFontPx),
		"station_name_one_line":  cfg.StationNameOneLine,
		"station_note_one_line":  cfg.StationNoteOneLine,
		"print_buzzer":           normalizePrintBuzzer(cfg.PrintBuzzer),
		"ui":                     uiBundleMap(loc),
		"pair_path":              "/pair",
	})
}

func registerUILocaleRoute(mux *http.ServeMux, configPath string, cfg **config) {
	// Wizard companion to Admin PUT /local/v1/setup/ui-locale: same applyUILocaleToConfig
	// mutation; may also persist text_encoding. Do not merge HTTP surfaces.
	mux.HandleFunc("/api/ui-locale", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			Locale               string `json:"ui_locale"`
			TextEncoding         string `json:"text_encoding"`
			StationPtNameSize    string `json:"station_pt_name_size"`
			HanBitmapFontPx      *int   `json:"han_bitmap_font_px"`
			StationNameOneLine   *bool  `json:"station_name_one_line"`
			StationNoteOneLine   *bool  `json:"station_note_one_line"`
			PrintBuzzer          string `json:"print_buzzer"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 512)).Decode(&body); err != nil {
			writeWizardError(w, *cfg, http.StatusBadRequest, wizRequestIncomplete, err)
			return
		}
		c := reloadConfig(configPath, *cfg)
		if strings.TrimSpace(body.Locale) != "" {
			applyUILocaleToConfig(c, body.Locale)
		}
		if strings.TrimSpace(body.TextEncoding) != "" {
			c.TextEncoding = normalizeTextEncoding(body.TextEncoding)
		}
		if strings.TrimSpace(body.StationPtNameSize) != "" {
			c.StationPtNameSize = normalizeStationPtNameSize(body.StationPtNameSize)
		}
		if body.HanBitmapFontPx != nil {
			c.HanBitmapFontPx = resolveHanBitmapFontPx(*body.HanBitmapFontPx)
		}
		if body.StationNameOneLine != nil {
			c.StationNameOneLine = *body.StationNameOneLine
		}
		if body.StationNoteOneLine != nil {
			c.StationNoteOneLine = *body.StationNoteOneLine
		}
		if strings.TrimSpace(body.PrintBuzzer) != "" {
			c.PrintBuzzer = normalizePrintBuzzer(body.PrintBuzzer)
		}
		if err := saveConfig(configPath, c); err != nil {
			writeWizardError(w, c, http.StatusInternalServerError, wizConfigSaveFailed, err)
			return
		}
		applyThermalEncodingFromConfig(c)
		*cfg = c
		loc := c.uiLocale()
		writePairJSON(w, http.StatusOK, map[string]any{
			"status":                "ok",
			"ui_locale":             loc,
			"text_encoding":         normalizeTextEncoding(c.TextEncoding),
			"station_pt_name_size":  normalizeStationPtNameSize(c.StationPtNameSize),
			"han_bitmap_font_px":    resolveHanBitmapFontPx(c.HanBitmapFontPx),
			"station_name_one_line": c.StationNameOneLine,
			"station_note_one_line": c.StationNoteOneLine,
			"print_buzzer":          normalizePrintBuzzer(c.PrintBuzzer),
			"ui":                    uiBundleMap(loc),
		})
	})
}

func applyPrinterSetup(cfg *config, body setupRequestBody) (map[string]string, error) {
	cfg.DefaultPrinter = ""
	cfg.PrinterHost = ""
	cfg.CashierPrinter = ""
	cleaned := map[string]string{}
	for sid, raw := range body.StationPrinters {
		sid = strings.TrimSpace(sid)
		raw = strings.TrimSpace(raw)
		if sid == "" || raw == "" {
			continue
		}
		st, err := parsePrinterTarget(raw)
		if err != nil {
			return nil, err
		}
		cleaned[sid] = st.Display
	}
	if len(cleaned) > 0 {
		cfg.StationPrinters = cleaned
	} else {
		cfg.StationPrinters = nil
	}
	return cleaned, nil
}

func registerPrinterWizardRoutes(mux *http.ServeMux, configPath string, cfg **config, logPrefix string) {
	registerWizardUISharedRoute(mux)

	mux.HandleFunc("/api/printers", func(w http.ResponseWriter, r *http.Request) {
		tcp, win, err := discoverPrintersForAPI(printersAPIForceRefresh(r))
		if err != nil && len(tcp) == 0 && len(win) == 0 {
			writeWizardError(w, *cfg, http.StatusInternalServerError, wizPrinterScanFailed, err)
			return
		}
		writePairJSON(w, http.StatusOK, map[string]any{"tcp": tcp, "winspool": win})
	})

	mux.HandleFunc("/api/print-stations", func(w http.ResponseWriter, r *http.Request) {
		c := reloadConfig(configPath, *cfg)
		*cfg = c
		if strings.TrimSpace(c.AgentJWT) == "" {
			writeWizardError(w, c, http.StatusUnauthorized, wizNotPaired, nil)
			return
		}
		stations, err := fetchPrintStations(c.APIBase, c.AgentJWT)
		if err != nil {
			writeWizardError(w, c, http.StatusBadGateway, cloudErrorCode(err), err)
			return
		}
		writePairJSON(w, http.StatusOK, map[string]any{"stations": stations})
	})

	mux.HandleFunc("/api/setup-state", func(w http.ResponseWriter, r *http.Request) {
		c := reloadConfig(configPath, *cfg)
		*cfg = c
		writeConfigureState(w, c)
	})

	mux.HandleFunc("/api/setup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		c := reloadConfig(configPath, *cfg)
		if strings.TrimSpace(c.AgentJWT) == "" {
			writeWizardError(w, c, http.StatusUnauthorized, wizNotPaired, nil)
			return
		}
		var body setupRequestBody
		if err := json.NewDecoder(io.LimitReader(r.Body, 65536)).Decode(&body); err != nil {
			writeWizardError(w, c, http.StatusBadRequest, wizRequestIncomplete, err)
			return
		}
		if loc := strings.TrimSpace(body.UILocale); loc != "" {
			applyUILocaleToConfig(c, loc)
		}
		if enc := strings.TrimSpace(body.TextEncoding); enc != "" {
			c.TextEncoding = normalizeTextEncoding(enc)
		}
		if size := strings.TrimSpace(body.StationPtNameSize); size != "" {
			c.StationPtNameSize = normalizeStationPtNameSize(size)
		}
		status, resp := persistStationPrinterSetup(configPath, cfg, c, body)
		if status >= 200 && status < 300 {
			applyThermalEncodingFromConfig(c)
		}
		writePairJSON(w, status, resp)
	})

	mux.HandleFunc("/api/test-print", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		c := reloadConfig(configPath, *cfg)
		if strings.TrimSpace(c.AgentJWT) == "" {
			writeWizardError(w, c, http.StatusUnauthorized, wizNotPaired, nil)
			return
		}
		var body testPrintRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil {
			writeWizardError(w, c, http.StatusBadRequest, wizRequestIncomplete, err)
			return
		}
		if err := runTestPrintForStation(c, body.StationID, body.Printer, body.Locale, body.Kind); err != nil {
			agentLog(c, "log_test_print_fail", err.Error())
			code := wizTestPrintFailed
			var we *wizardError
			if errors.As(err, &we) {
				code = we.Code
			}
			writeWizardError(w, c, http.StatusBadRequest, code, nil)
			return
		}
		agentLog(c, "log_test_print_station", strings.TrimSpace(body.StationID))
		writePairJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
}

func registerPairWizardRoute(mux *http.ServeMux, configPath string, cfg **config, logPrefix string, onSuccess func()) {
	mux.HandleFunc("/api/pair", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			APIBase string `json:"api_base"`
			Code    string `json:"code"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil {
			writePairJSON(w, http.StatusBadRequest, map[string]string{"error_code": wizRequestIncomplete})
			return
		}
		apiBase, err := normalizeAPIBase(body.APIBase)
		if err != nil {
			writeWizardError(w, nil, http.StatusBadRequest, wizAPIBaseInvalid, err)
			return
		}
		code := strings.TrimSpace(body.Code)
		if len(code) != 6 {
			writePairJSON(w, http.StatusBadRequest, map[string]string{"error_code": wizPairCodeFormat})
			return
		}
		for _, ch := range code {
			if ch < '0' || ch > '9' {
				writePairJSON(w, http.StatusBadRequest, map[string]string{"error_code": wizPairCodeFormat})
				return
			}
		}

		deviceID := deviceIDForPairing(configPath)
		paired, err := claim(apiBase, code, deviceID)
		if err != nil {
			writeWizardError(w, nil, http.StatusBadRequest, claimErrorCode(err), err)
			return
		}
		next := pairedConfig(configPath, *paired)
		if err := saveConfig(configPath, next); err != nil {
			writeWizardError(w, nil, http.StatusInternalServerError, wizConfigSaveFailed, err)
			return
		}
		if cfg != nil {
			*cfg = next
		}
		agentLogLocale(localeFromConfigPath(configPath), "log_pair_ok")
		writePairJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		schedulePairOnSuccess(onSuccess)
	})
}
