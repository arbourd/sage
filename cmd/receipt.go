package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// startedAt is set in root PersistentPreRunE so receipts report elapsed time
// without threading a duration through every call-site. Tests may pin it via
// nowFunc for determinism; zero means unknown and suppresses the suffix.
var startedAt time.Time

func shortAgentsDir(dir string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return dir
	}
	if dir == home {
		return "~"
	}
	if strings.HasPrefix(dir, home+string(filepath.Separator)) {
		return "~" + strings.TrimPrefix(dir, home)
	}
	return dir
}

func formatElapsed(d time.Duration) string {
	if d < 50*time.Millisecond {
		return "<0.1s"
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}

func elapsedSuffix() string {
	if startedAt.IsZero() {
		return ""
	}
	d := nowFunc().Sub(startedAt)
	if d < 0 {
		d = -d
	}
	return " in " + formatElapsed(d)
}

func resourceLabel(n int) string {
	if n == 1 {
		return "resource"
	}
	return "resources"
}

func printAddDone(n int) {
	if n <= 0 {
		return
	}
	fmt.Printf("\n%s Installed %d %s to %s%s\n", colorCheck(), n, resourceLabel(n), shortAgentsDir(agentsDir), elapsedSuffix())
	fmt.Println("  → sage show to open · sage list to verify · sage sync --preview to check drift")
}

func printSyncDone(n int) {
	if n <= 0 {
		return
	}
	fmt.Printf("\n%s Synced %d %s — all up to date%s.\n", colorCheck(), n, resourceLabel(n), elapsedSuffix())
	fmt.Println("  → sage show <name> to open · sage sync --preview to verify")
}
