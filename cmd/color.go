package cmd

import (
	"os"
	"strings"
)

// colorEnabled reports whether ANSI color should be emitted. It respects the
// NO_COLOR standard (https://no-color.org) and TERM=dumb, and allows an
// explicit SAGE_COLOR override for scripting. No TTY probe is made so output
// stays deterministic inside tests and pipes unless suppressed.
func colorEnabled() bool {
	if noColor {
		return false
	}
	if _, ok := os.LookupEnv("NO_COLOR"); ok {
		return false
	}
	if strings.EqualFold(os.Getenv("TERM"), "dumb") {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("SAGE_COLOR"))) {
	case "never", "off", "false", "0":
		return false
	case "always", "on", "true", "1":
		return true
	default:
		return true
	}
}

const (
	ansiReset  = "\x1b[0m"
	ansiRed    = "\x1b[31m"
	ansiGreen  = "\x1b[32m"
	ansiYellow = "\x1b[33m"
	ansiCyan   = "\x1b[36m"
	ansiDim    = "\x1b[2m"
)

func colorize(s, code string) string {
	if !colorEnabled() {
		return s
	}
	return code + s + ansiReset
}

// colorStatus returns the status word colorized for drift output.
func colorStatus(st syncPlanStatus) string {
	if !colorEnabled() {
		return string(st)
	}
	switch st {
	case syncPlanChanged:
		return ansiYellow + string(st) + ansiReset
	case syncPlanIdentical:
		return ansiDim + string(st) + ansiReset
	case syncPlanNew:
		return ansiGreen + string(st) + ansiReset
	case syncPlanRemoved:
		return ansiRed + string(st) + ansiReset
	case syncPlanLive:
		return ansiCyan + string(st) + ansiReset
	default:
		return string(st)
	}
}

func colorCheck() string {
	return colorize("✓", ansiGreen)
}

func colorCross() string {
	return colorize("✗", ansiRed)
}
