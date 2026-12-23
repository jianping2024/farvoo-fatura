package main

import (
	"flag"
	"io"
	"strings"

	"farvoo-fiscal-agent/internal/fiscal/locale"
)

// loadAgentUILocale / setAgentUILocale are the ONLY config.json ui_locale load/save
// entrypoints for tray + embedded Fiscal Admin (defaultConfigPath).
//
// Dual HTTP surfaces (do not merge):
//   - Admin GET|PUT /local/v1/setup/ui-locale → UILocaleGet/Set → these helpers
//   - Wizard POST /api/ui-locale → applyUILocaleToConfig + saveConfig(wizard path);
//     wizard may also set text_encoding in the same save.
// fiscal-local (no callbacks) uses locale.PrefsFile — not config.json.

func loadAgentUILocale() string {
	c, err := loadConfig(defaultConfigPath())
	if err != nil || c == nil {
		return "zh"
	}
	return c.uiLocale()
}

// applyUILocaleToConfig is the ONLY mutation of config.UILocale (normalize + assign).
func applyUILocaleToConfig(c *config, code string) {
	if c == nil {
		return
	}
	c.UILocale = locale.NormalizeUILocale(code)
}

func setAgentUILocale(code string) error {
	path := defaultConfigPath()
	c, err := loadConfig(path)
	if err != nil {
		c = &config{}
	}
	applyUILocaleToConfig(c, code)
	return saveConfig(path, c)
}

// seedAgentUILocaleIfEmpty writes ui_locale to config.json only when no ui_locale is stored yet.
// Used when the installer launches the agent with --ui-locale=<zh|en|pt> so upgrades keep user prefs.
func seedAgentUILocaleIfEmpty(path, raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	c, err := loadConfig(path)
	if err != nil || c == nil {
		c = &config{}
	}
	if strings.TrimSpace(c.UILocale) != "" {
		return false
	}
	applyUILocaleToConfig(c, raw)
	return saveConfig(path, c) == nil
}

// seedUILocaleFromArgs probes --ui-locale / -ui-locale before tray/admin startup.
func seedUILocaleFromArgs(args []string) {
	if len(args) == 0 {
		return
	}
	fs := flag.NewFlagSet("ui-locale-probe", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	loc := fs.String("ui-locale", "", "")
	_ = fs.Parse(args)
	if strings.TrimSpace(*loc) == "" {
		return
	}
	_ = seedAgentUILocaleIfEmpty(defaultConfigPath(), *loc)
}
