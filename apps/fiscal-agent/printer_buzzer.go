package main

import "strings"

// Print-finished buzzer (agent-local, all thermal tickets). Default off: a command the
// printer does not know may print stray glyphs, so the operator opts in per site.
const (
	printBuzzerOff    = "off"
	printBuzzerEscB   = "esc_b"  // ESC B n t — most CN-made ESC/POS (Gprinter, Xprinter, HPRT, Sunmi…)
	printBuzzerBel    = "bel"    // BEL — Star (star line mode) and some clones
	printBuzzerDrawer = "drawer" // ESC p — external buzzer on the drawer kick port (also pops a drawer if wired)
)

var printBuzzerModes = []string{printBuzzerOff, printBuzzerEscB, printBuzzerBel, printBuzzerDrawer}

func normalizePrintBuzzer(raw string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	for _, m := range printBuzzerModes {
		if v == m {
			return v
		}
	}
	return printBuzzerOff
}

func printBuzzerFromConfig() string {
	cfg, err := loadConfig(defaultConfigPath())
	if err != nil || cfg == nil {
		return printBuzzerOff
	}
	return normalizePrintBuzzer(cfg.PrintBuzzer)
}

// printBuzzerBytes — ONLY source of buzzer bytes; appended after the cut ("滴滴滴" = 3 beeps).
func printBuzzerBytes(mode string) []byte {
	switch normalizePrintBuzzer(mode) {
	case printBuzzerEscB:
		return []byte{0x1B, 0x42, 3, 2} // 3 beeps × ~100ms
	case printBuzzerBel:
		return []byte{0x07, 0x07, 0x07}
	case printBuzzerDrawer:
		return []byte{0x1B, 0x70, 0x00, 0x32, 0x32} // pin 2, ~100ms on/off
	default:
		return nil
	}
}
