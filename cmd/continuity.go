package cmd

import (
	"fmt"
	"os"
	"time"
)

// reEntryStaleAfter is the age beyond which a bare `sage` hints the user to
// re-verify their state. It is deliberately generous so the hint never fires
// inside normal fast iteration.
const reEntryStaleAfter = 72 * time.Hour

// touchLastSync writes the current UTC time to cfg.LastSyncedAt and persists
// it. It never fails fast: a clock error or fsync failure must not turn a
// successful sync/add/remove into a user-visible error. The in-memory update
// still takes effect so subsequent reads in the same process see it, and any
// persist error is logged only as a stderr warning.
func touchLastSync(agentsDir string, cfg *Config) {
	now := nowFunc().UTC()
	cfg.LastSyncedAt = now.Format(time.RFC3339)
	if err := cfg.Save(agentsDir); err != nil {
		fmt.Fprintf(os.Stderr, "warning: recording last sync time: %v\n", err)
	}
}

// formatTimeAgo returns a short human relative age like "2 days ago".
func formatTimeAgo(t time.Time, now time.Time) string {
	d := now.Sub(t)
	if d < 0 {
		d = -d
		return "just now"
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		mins := int(d.Minutes())
		if mins == 1 {
			return "1 minute ago"
		}
		return fmt.Sprintf("%d minutes ago", mins)
	case d < 24*time.Hour:
		hours := int(d.Hours())
		if hours == 1 {
			return "1 hour ago"
		}
		return fmt.Sprintf("%d hours ago", hours)
	default:
		days := int(d.Hours() / 24)
		if days == 1 {
			return "1 day ago"
		}
		return fmt.Sprintf("%d days ago", days)
	}
}

// formatLastSyncedLine returns the single bare-`sage` re-entry line, or "".
// It is the 3-day re-entry affordance: a user with zero working memory sees
// exactly one continue action. The line is deliberately one physical line so it
// never breaks an ADHD user's 1.5-second locus of attention.
func formatLastSyncedLine(cfg *Config, now time.Time) string {
	if cfg.LastSyncedAt == "" {
		return ""
	}
	parsed, err := time.Parse(time.RFC3339, cfg.LastSyncedAt)
	if err != nil {
		return ""
	}
	age := formatTimeAgo(parsed, now)
	if now.Sub(parsed) >= reEntryStaleAfter {
		return fmt.Sprintf("Last sync: %s → sage sync --preview to verify · sage list to review", age)
	}
	return fmt.Sprintf("Last sync: %s · sage list", age)
}

var nowFunc = time.Now
