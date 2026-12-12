package cmd

import (
	"os"
	"strings"
)

// stdoutIsTTY reports whether os.Stdout is an interactive terminal. Overridden
// in tests to verify both TTY and piped behavior deterministically.
var stdoutIsTTY = func() bool {
	return fileIsTTY(os.Stdout)
}

// stderrIsTTY reports whether os.Stderr is an interactive terminal. Overridden
// in tests to verify per-stream TTY detection deterministically.
var stderrIsTTY = func() bool {
	return fileIsTTY(os.Stderr)
}

func fileIsTTY(f *os.File) bool {
	if f == nil {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

// colorEnabledFor reports whether ANSI color should be emitted on a stream. It
// respects --no-color, NO_COLOR (https://no-color.org), TERM=dumb, explicit
// SAGE_COLOR overrides ("always"/"never"), and the stream's TTY check so piped
// output stays free of ANSI escape sequences by default.
func colorEnabledFor(noColorFlag bool, isTTY func() bool) bool {
	if noColorFlag {
		return false
	}
	if val, ok := os.LookupEnv("NO_COLOR"); ok && val != "" {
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
		if isTTY == nil {
			return false
		}
		return isTTY()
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

func colorizeFor(s, code string, enabled bool) string {
	if !enabled {
		return s
	}
	return code + s + ansiReset
}

// colorStatusFor returns the status word colorized for drift output.
func colorStatusFor(st syncPlanStatus, enabled bool) string {
	if !enabled {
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

func colorCheckFor(enabled bool) string {
	return colorizeFor("✓", ansiGreen, enabled)
}

func colorCrossFor(enabled bool) string {
	return colorizeFor("✗", ansiRed, enabled)
}
