package main

import (
	"net/http"
	"strings"
)

// persistStationPrinterSetup validates mapping locally, syncs to cloud first, then saves config.
func persistStationPrinterSetup(
	configPath string,
	cfg **config,
	c *config,
	body setupRequestBody,
) (int, map[string]any) {
	fail := func(status int, code string, cause error) (int, map[string]any) {
		agentLogTech(c, "log_wizard_error", code+": "+cause.Error())
		return status, map[string]any{"error_code": code}
	}
	cleaned, err := applyPrinterSetup(c, body)
	if err != nil {
		return fail(http.StatusBadRequest, wizPrinterInvalid, err)
	}

	// Drop deleted/foreign station ids before cloud sync (same sole rule as UI prune).
	if strings.TrimSpace(c.APIBase) != "" && strings.TrimSpace(c.AgentJWT) != "" {
		if stations, fetchErr := fetchPrintStations(c.APIBase, c.AgentJWT); fetchErr == nil {
			kept, removed := pruneStationPrintersToKnown(cleaned, stations)
			if len(removed) > 0 {
				agentLog(c, "log_station_maps_pruned", len(removed))
			}
			cleaned = kept
			if len(cleaned) > 0 {
				c.StationPrinters = cleaned
			} else {
				c.StationPrinters = nil
			}
		}
	}

	if syncErr := syncRoutingToCloud(c, body.ForceTakeover); syncErr != nil {
		if rse, ok := isRoutingSyncConflict(syncErr); ok {
			return http.StatusConflict, map[string]any{
				"error_code": rse.Code,
				"conflicts":  rse.Conflicts,
			}
		}
		code := cloudErrorCode(syncErr)
		if code == wizAgentRevoked {
			return fail(http.StatusUnauthorized, code, syncErr)
		}
		return fail(http.StatusBadGateway, code, syncErr)
	}

	if err := saveConfig(configPath, c); err != nil {
		return fail(http.StatusInternalServerError, wizConfigSaveFailed, err)
	}
	*cfg = c
	cleared := len(cleaned) == 0
	if cleared {
		agentLog(c, "log_station_maps_cleared")
	} else {
		agentLog(c, "log_station_maps_saved", len(cleaned))
	}
	return http.StatusOK, map[string]any{
		"status":           "ok",
		"station_printers": c.StationPrinters,
		"routing_sync":     "ok",
		"mapping_cleared":  cleared,
	}
}
