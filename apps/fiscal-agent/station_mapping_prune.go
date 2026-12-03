package main

import "strings"

// pruneStationPrintersToKnown keeps only mappings whose station id is in known.
// Sole Go prune path — same rule as MesaWizardUI.pruneStationPrintersToKnown.
func pruneStationPrintersToKnown(
	maps map[string]string,
	known []printStationRow,
) (kept map[string]string, removed []string) {
	valid := make(map[string]struct{}, len(known))
	for _, row := range known {
		id := strings.TrimSpace(row.ID)
		if id == "" {
			continue
		}
		valid[id] = struct{}{}
	}
	kept = map[string]string{}
	for sid, addr := range maps {
		sid = strings.TrimSpace(sid)
		addr = strings.TrimSpace(addr)
		if sid == "" || addr == "" {
			continue
		}
		if _, ok := valid[sid]; ok {
			kept[sid] = addr
			continue
		}
		removed = append(removed, sid)
	}
	if len(kept) == 0 {
		kept = nil
	}
	return kept, removed
}
