package bootstrap

import (
	_ "embed"
	"net/http"
)

// Shared Fiscal Admin UI assets (restaurant design: one Toast, pages call showToast).
//
//go:embed ui/toast.js
var fiscalUIToastJS []byte

//go:embed ui/toast.css
var fiscalUIToastCSS []byte

//go:embed ui/select.js
var fiscalUISelectJS []byte

//go:embed ui/select.css
var fiscalUISelectCSS []byte

//go:embed ui/date-picker.js
var fiscalUIDatePickerJS []byte

//go:embed ui/date-picker.css
var fiscalUIDatePickerCSS []byte

//go:embed ui/time-picker.js
var fiscalUITimePickerJS []byte

//go:embed ui/time-picker.css
var fiscalUITimePickerCSS []byte

//go:embed ui/date-range.js
var fiscalUIDateRangeJS []byte

//go:embed ui/date-range.css
var fiscalUIDateRangeCSS []byte

//go:embed ui/list-pagination.js
var fiscalUIListPaginationJS []byte

//go:embed ui/list-pagination.css
var fiscalUIListPaginationCSS []byte

//go:embed ui/printer-station.js
var fiscalUIPrinterStationJS []byte

//go:embed ui/order-entry.js
var fiscalUIOrderEntryJS []byte

//go:embed ui/recovery-fields.js
var fiscalUIRecoveryFieldsJS []byte

//go:embed ui/admin-i18n.js
var fiscalUIAdminI18nJS []byte

// RegisterSelectUI serves the one <select> list of the Admin page and the printer pages.
func RegisterSelectUI(mux *http.ServeMux) {
	mux.HandleFunc("GET /fiscal-ui/select.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(fiscalUISelectJS)
	})
	mux.HandleFunc("GET /fiscal-ui/select.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(fiscalUISelectCSS)
	})
}

func registerFiscalUIRoutes(mux *http.ServeMux) {
	RegisterSelectUI(mux)
	mux.HandleFunc("GET /fiscal-ui/toast.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(fiscalUIToastJS)
	})
	mux.HandleFunc("GET /fiscal-ui/toast.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(fiscalUIToastCSS)
	})
	mux.HandleFunc("GET /fiscal-ui/date-picker.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(fiscalUIDatePickerJS)
	})
	mux.HandleFunc("GET /fiscal-ui/date-picker.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(fiscalUIDatePickerCSS)
	})
	mux.HandleFunc("GET /fiscal-ui/time-picker.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(fiscalUITimePickerJS)
	})
	mux.HandleFunc("GET /fiscal-ui/time-picker.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(fiscalUITimePickerCSS)
	})
	mux.HandleFunc("GET /fiscal-ui/date-range.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(fiscalUIDateRangeJS)
	})
	mux.HandleFunc("GET /fiscal-ui/date-range.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(fiscalUIDateRangeCSS)
	})
	mux.HandleFunc("GET /fiscal-ui/list-pagination.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(fiscalUIListPaginationJS)
	})
	mux.HandleFunc("GET /fiscal-ui/list-pagination.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(fiscalUIListPaginationCSS)
	})
	mux.HandleFunc("GET /fiscal-ui/printer-station.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(fiscalUIPrinterStationJS)
	})
	mux.HandleFunc("GET /fiscal-ui/recovery-fields.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(fiscalUIRecoveryFieldsJS)
	})
	mux.HandleFunc("GET /fiscal-ui/order-entry.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(fiscalUIOrderEntryJS)
	})
	mux.HandleFunc("GET /fiscal-ui/admin-i18n.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(fiscalUIAdminI18nJS)
	})
}
