package main

import (
	_ "embed"
	"net/http"
	"strings"

	"farvoo-fiscal-agent/internal/fiscal/bootstrap"
)

//go:embed wizard_ui_shared.js
var wizardUISharedJS []byte

func registerWizardUISharedRoute(mux *http.ServeMux) {
	mux.HandleFunc("/wizard-ui-shared.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(wizardUISharedJS)
	})
	bootstrap.RegisterSelectUI(mux)
}

func isWizardStaticPath(path string) bool {
	return path == "/wizard-ui-shared.js" || strings.HasPrefix(path, "/fiscal-ui/")
}
