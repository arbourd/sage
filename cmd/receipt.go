package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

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

func (o *rootOptions) elapsedSuffix() string {
	if o == nil || o.startedAt.IsZero() {
		return ""
	}
	d := nowFunc().Sub(o.startedAt)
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

func printAddDone(o *rootOptions, n int) {
	if n <= 0 || o.isQuiet() {
		return
	}
	_, _ = fmt.Fprintf(o.stderr(), "\n%s Installed %d %s to %s%s\n", colorCheckFor(o.stderrColor()), n, resourceLabel(n), shortAgentsDir(o.agentsDir), o.elapsedSuffix())
	_, _ = fmt.Fprintln(o.stderr(), "  → sage show to open · sage list to verify · sage sync --preview to check drift")
}

func printSyncDone(o *rootOptions, n int) {
	if n <= 0 || o.isQuiet() {
		return
	}
	_, _ = fmt.Fprintf(o.stderr(), "\n%s Synced %d %s — all up to date%s.\n", colorCheckFor(o.stderrColor()), n, resourceLabel(n), o.elapsedSuffix())
	_, _ = fmt.Fprintln(o.stderr(), "  → sage show <name> to open · sage sync --preview to verify")
}
