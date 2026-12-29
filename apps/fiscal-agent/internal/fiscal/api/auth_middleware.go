package api

import (
	"farvoo-fiscal-agent/internal/fiscal/service"
	"net/http"
	"strings"
)

type routeAuth int

const (
	authPublic routeAuth = iota
	authSession
	authManager
	authAdmin
)

type routeSpec struct {
	method string
	path   string
	auth   routeAuth
}

// publicRoutes are anonymous whitelist (H1).
var publicRoutes = []routeSpec{
	{http.MethodGet, "/local/v1/health", authPublic},
	{http.MethodGet, "/local/v1/setup/status", authPublic},
	{http.MethodGet, "/local/v1/setup/ui-locale", authPublic},
	{http.MethodGet, "/local/v1/setup/operators", authPublic},
	{http.MethodPost, "/local/v1/setup/login", authPublic},
	{http.MethodPost, "/local/v1/setup/bootstrap-owner", authPublic},
	{http.MethodPost, "/local/v1/setup/terminals/pair", authPublic},
	{http.MethodGet, "/local/v1/setup/terminals/summary", authPublic},
	{http.MethodPost, "/local/v1/dev/bill-sync/pull", authPublic},
}

func routeAuthFor(r *http.Request) routeAuth {
	p := r.URL.Path
	if p != "/" && strings.HasSuffix(p, "/") {
		p = strings.TrimRight(p, "/")
	}
	for _, spec := range publicRoutes {
		if r.Method == spec.method && p == spec.path {
			return authPublic
		}
	}
	adminPaths := map[string]bool{
		"/local/v1/setup/at-credentials":      true,
		"/local/v1/setup/series":              true,
		"/local/v1/setup/series/register":     true,
		"/local/v1/setup/series/close":        true,
		"/local/v1/setup/activate":            true,
		"/local/v1/setup/activate-from-cloud": true,
		"/local/v1/setup/backup":              true,
		"/local/v1/setup/backups":             true,
		"/local/v1/setup/backup-folder":       true,
		"/local/v1/setup/restore":             true,
		"/local/v1/setup/integrity/seen":      true,
		"/local/v1/setup/integrity/anomaly":   true,
		"/local/v1/setup/integrity/report":    true,
		"/local/v1/setup/integrity/verify":    true,
		"/local/v1/setup/prepare-swap":        true,
		"/local/v1/setup/terminals/max":       true,
	}
	if p == "/local/v1/setup/lan-access" && r.Method == http.MethodPut {
		return authAdmin
	}
	if adminPaths[p] {
		return authAdmin
	}
	if strings.HasPrefix(p, "/local/v1/setup/print-templates/") {
		return authAdmin
	}
	if p == "/local/v1/setup/cash-drawer" && r.Method == http.MethodPut {
		return authManager
	}
	managerPaths := map[string]bool{
		"/local/v1/setup/taxpayer":             true,
		"/local/v1/setup/operator":             true,
		"/local/v1/setup/terminals":            true,
		"/local/v1/setup/terminals/allow-next": true,
		"/local/v1/setup/print-station/local":  true,
	}
	if managerPaths[p] {
		return authManager
	}
	if p == "/local/v1/setup/operators/manage" {
		return authManager
	}
	if strings.HasPrefix(p, "/local/v1/setup/terminals/") {
		switch {
		case strings.HasSuffix(p, "/revoke") && r.Method == http.MethodPost:
			return authManager
		case strings.HasSuffix(p, "/activate") && r.Method == http.MethodPost:
			return authManager
		case strings.HasSuffix(p, "/delete") && r.Method == http.MethodPost:
			return authManager
		case strings.HasSuffix(p, "/station") && r.Method == http.MethodPut:
			return authManager
		case strings.HasSuffix(p, "/label") && r.Method == http.MethodPut:
			return authManager
		}
	}
	if strings.HasPrefix(p, "/local/v1/saft/exports") {
		return authManager
	}
	if p == "/local/v1/audit-log" {
		return authManager
	}
	return authSession
}

func roleAllowed(mode routeAuth, role string) bool {
	switch mode {
	case authAdmin:
		return role == "admin"
	case authManager:
		return role == "admin" || role == "owner"
	default:
		return true
	}
}

func forbiddenRole(w http.ResponseWriter, need routeAuth) {
	if need == authAdmin {
		writeErr(w, http.StatusForbidden, service.ErrCodeAdminRequired, "admin required")
		return
	}
	writeErr(w, http.StatusForbidden, service.ErrCodeManagerRequired, "admin or owner required")
}
