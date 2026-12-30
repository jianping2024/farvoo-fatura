// Package audit is the ONLY action code / summary / RBAC filter source for audit_log UI.
package audit

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

// OwnerVisibleActions is the ONLY owner whitelist (design §3.3).
var OwnerVisibleActions = map[string]bool{
	"LOGIN":               true,
	"LOGIN_FAILED":        true,
	"LOGOUT":              true,
	"PIN_CHANGE":          true,
	"PIN_RESET":           true,
	"OPERATOR_ACTIVATE":   true,
	"OPERATOR_DEACTIVATE": true,
	"EXPORT_SAFT":         true,
	"SALE_ANNUL":          true,
	"SALE_CORRECT":        true,
	"DOCUMENT_ANNUL":      true,
	"CLOCK_CONFIRM":       true,
	"SERIES_CLOSE":        true,
	"DOCUMENT_RECOVER":    true,
	"AT_CODE_ENTERED":     true,
}

// ownerActionOrder is the ONLY stable ordering for SQL IN and dropdowns.
var ownerActionOrder = []string{
	"LOGIN", "LOGIN_FAILED", "LOGOUT", "PIN_CHANGE", "PIN_RESET",
	"OPERATOR_ACTIVATE", "OPERATOR_DEACTIVATE", "EXPORT_SAFT",
	"SALE_ANNUL", "SALE_CORRECT", "DOCUMENT_ANNUL", "CLOCK_CONFIRM",
	"SERIES_CLOSE", "DOCUMENT_RECOVER", "AT_CODE_ENTERED",
}

// OwnerActionList returns owner-visible actions in stable order.
func OwnerActionList() []string {
	out := make([]string, len(ownerActionOrder))
	copy(out, ownerActionOrder)
	return out
}

// allActions is the ONLY list of audit actions the UI can filter by, in stable order.
// Labels live in the Admin dictionary (audit.action.<code>); this package returns codes only.
var allActions = append(append([]string{}, ownerActionOrder...),
	"fiscal_db_backup", "BACKUP_FOLDER_SET", "prepare_machine_swap",
	"series_integrity_failed", "series_integrity_healed", "at_transport_unsaved",
)

// OwnerMayView reports whether role owner may see action (admin always may).
func OwnerMayView(action string) bool {
	return OwnerVisibleActions[action]
}

// FilterActionsForRole returns the action codes the role may filter by.
func FilterActionsForRole(role string) []string {
	switch role {
	case "admin":
		return append([]string{}, allActions...)
	case "owner":
		return OwnerActionList()
	default:
		return nil
	}
}

var sensitiveDetailKeys = map[string]bool{
	"password": true, "pin": true, "key": true, "private_key": true,
}

// Summary kinds; the Admin dictionary holds the sentence (audit.summary.<kind>).
const (
	SummaryOperator = "operator"
	SummaryPeriod   = "period"
	SummarySeries   = "series"
	SummaryFile     = "file"
	SummaryDetail   = "detail" // untranslated key=value preview
)

// Summarize is the ONLY audit row summary builder (design §5.2). It returns a kind and a
// language-neutral value; an empty value means the action label already says it all.
func Summarize(entityType, detailJSON, operatorDisplayName string) (kind, value string) {
	switch strings.TrimSpace(entityType) {
	case "operator":
		return SummaryOperator, strings.TrimSpace(operatorDisplayName)
	case "saft_exports":
		return SummaryPeriod, saftPeriod(detailJSON)
	case "series":
		return SummarySeries, detailString(detailJSON, "series_code")
	case "sqlite":
		if p := detailString(detailJSON, "path"); p != "" {
			return SummaryFile, filepath.Base(p)
		}
		return SummaryFile, ""
	case "installation":
		return "", ""
	default:
		return SummaryDetail, safeDetailPreview(detailJSON)
	}
}

func saftPeriod(detailJSON string) string {
	var m map[string]any
	if json.Unmarshal([]byte(strings.TrimSpace(detailJSON)), &m) != nil {
		return ""
	}
	y, yok := m["year"]
	mo, mok := m["month"]
	if !yok || !mok {
		return ""
	}
	return formatPeriod(y, mo)
}

func formatPeriod(y, mo any) string {
	switch yv := y.(type) {
	case float64:
		switch mv := mo.(type) {
		case float64:
			return formatPeriodInt(int(yv), int(mv))
		}
	case int:
		if mv, ok := mo.(int); ok {
			return formatPeriodInt(yv, mv)
		}
	}
	return ""
}

func formatPeriodInt(y, m int) string {
	if y < 2000 || m < 1 || m > 12 {
		return ""
	}
	return fmt.Sprintf("%d-%02d", y, m)
}

func intString(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func detailString(detailJSON, key string) string {
	var m map[string]any
	if json.Unmarshal([]byte(strings.TrimSpace(detailJSON)), &m) != nil {
		return ""
	}
	v, ok := m[key]
	if !ok {
		return ""
	}
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func safeDetailPreview(detailJSON string) string {
	detailJSON = strings.TrimSpace(detailJSON)
	if detailJSON == "" || detailJSON == "{}" {
		return ""
	}
	var m map[string]any
	if json.Unmarshal([]byte(detailJSON), &m) != nil {
		return ""
	}
	parts := make([]string, 0, len(m))
	for k, v := range m {
		if sensitiveDetailKeys[strings.ToLower(k)] {
			continue
		}
		parts = append(parts, k+"="+stringifyPreview(v))
	}
	if len(parts) == 0 {
		return ""
	}
	if len(parts) > 3 {
		parts = parts[:3]
	}
	return strings.Join(parts, " ")
}

func stringifyPreview(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return intString(int(t))
	default:
		b, _ := json.Marshal(t)
		return string(b)
	}
}
