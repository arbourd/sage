package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFormatTimeAgo(t *testing.T) {
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		t    time.Time
		want string
	}{
		{"just now", now.Add(-30 * time.Second), "just now"},
		{"one minute", now.Add(-1 * time.Minute), "1 minute ago"},
		{"5 minutes", now.Add(-5 * time.Minute), "5 minutes ago"},
		{"one hour", now.Add(-1 * time.Hour), "1 hour ago"},
		{"3 hours", now.Add(-3 * time.Hour), "3 hours ago"},
		{"one day", now.Add(-24 * time.Hour), "1 day ago"},
		{"3 days", now.Add(-72 * time.Hour), "3 days ago"},
		{"7 days", now.Add(-7 * 24 * time.Hour), "7 days ago"},
		{"future", now.Add(time.Minute), "just now"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatTimeAgo(tc.t, now); got != tc.want {
				t.Errorf("formatTimeAgo = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFormatLastSyncedLineFreshReturnsShortLine(t *testing.T) {
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	cfg := &Config{LastSyncedAt: now.Add(-2 * time.Hour).Format(time.RFC3339)}
	line := formatLastSyncedLine(cfg, now)
	if !strings.Contains(line, "2 hours ago") {
		t.Errorf("fresh line = %q, want 2 hours ago", line)
	}
	if strings.Contains(line, "sage sync --preview") {
		t.Errorf("fresh line must not contain stale hint, got %q", line)
	}
	if !strings.Contains(line, "sage list") {
		t.Errorf("fresh line must contain sage list, got %q", line)
	}
}

func TestFormatLastSyncedLineStaleContainsSyncPreview(t *testing.T) {
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	cfg := &Config{LastSyncedAt: now.Add(-4 * 24 * time.Hour).Format(time.RFC3339)}
	line := formatLastSyncedLine(cfg, now)
	if !strings.Contains(line, "4 days ago") {
		t.Errorf("stale line = %q, want 4 days ago", line)
	}
	if !strings.Contains(line, "sage sync --preview") {
		t.Errorf("stale line must contain sync --preview, got %q", line)
	}
}

func TestFormatLastSyncedLineEdgeCases(t *testing.T) {
	now := time.Now().UTC()
	if got := formatLastSyncedLine(&Config{}, now); got != "" {
		t.Errorf("empty LastSyncedAt got %q, want empty", got)
	}
	if got := formatLastSyncedLine(&Config{LastSyncedAt: "not-a-time"}, now); got != "" {
		t.Errorf("bad LastSyncedAt got %q, want empty", got)
	}
	// Exactly at 72h boundary is stale.
	cfg := &Config{LastSyncedAt: now.Add(-72 * time.Hour).Format(time.RFC3339)}
	if line := formatLastSyncedLine(cfg, now); !strings.Contains(line, "sage sync --preview") {
		t.Errorf("72h boundary must be stale, got %q", line)
	}
}

func TestTouchLastSyncWritesRFC3339(t *testing.T) {
	dir := t.TempDir()
	cfg := &Config{SchemaVersion: CurrentSchemaVersion}
	if err := cfg.Save(dir); err != nil {
		t.Fatal(err)
	}
	cfg2, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	touchLastSync(dir, cfg2)
	if cfg2.LastSyncedAt == "" {
		t.Fatal("LastSyncedAt not set")
	}
	if _, err := time.Parse(time.RFC3339, cfg2.LastSyncedAt); err != nil {
		t.Fatalf("LastSyncedAt %q is not RFC3339: %v", cfg2.LastSyncedAt, err)
	}
	cfg3, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg3.LastSyncedAt != cfg2.LastSyncedAt {
		t.Errorf("persisted LastSyncedAt %q != %q", cfg3.LastSyncedAt, cfg2.LastSyncedAt)
	}
}

func TestBareSageShowsContinueAndLastSync(t *testing.T) {
	dir := setupTestAgentsDir(t)
	src := t.TempDir()
	mkFile(t, src, "s/SKILL.md", "---\nname: s\n---\n")
	cfg := &Config{Skills: []Resource{{Name: "s", LocalPath: src, Path: "s"}}}
	if err := cfg.Save(dir); err != nil {
		t.Fatal(err)
	}
	// Set a recent sync time so the "fresh" path is exercised.
	now := time.Now().UTC()
	cfg2, _ := LoadConfig(dir)
	cfg2.LastSyncedAt = now.Add(-30 * time.Minute).Format(time.RFC3339)
	if err := cfg2.Save(dir); err != nil {
		t.Fatal(err)
	}
	prevNow := nowFunc
	nowFunc = func() time.Time { return now }
	t.Cleanup(func() { nowFunc = prevNow })
	out, _, err := runCLI(t)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Continue where you left off") {
		t.Errorf("bare sage missing continue line:\n%s", out)
	}
	if !strings.Contains(out, "sage sync --preview") {
		t.Errorf("bare sage missing sync --preview:\n%s", out)
	}
	if !strings.Contains(out, "sage list") {
		t.Errorf("bare sage missing sage list:\n%s", out)
	}
	if !strings.Contains(out, "Last sync:") {
		t.Errorf("bare sage missing Last sync line:\n%s", out)
	}
}

func TestBareSageEmptyStillShowsOnboarding(t *testing.T) {
	dir := setupTestAgentsDir(t)
	if err := (&Config{}).Save(dir); err != nil {
		t.Fatal(err)
	}
	out, errOut, err := runCLI(t)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "No resources in manifest") {
		t.Errorf("empty bare sage must show status on stdout:\n%s", out)
	}
	if strings.Contains(out, "Get started:") {
		t.Errorf("empty bare sage leaked onboarding hint onto stdout:\n%s", out)
	}
	if !strings.Contains(errOut, "Get started:") || !strings.Contains(errOut, "sage add") {
		t.Errorf("empty bare sage missing onboarding hint on stderr:\n%s", errOut)
	}
}

func TestBareSageUnknownArgErrors(t *testing.T) {
	setupTestAgentsDir(t)
	if _, _, err := runCLI(t, "unknown-cmd"); err == nil {
		t.Fatal("expected error for unknown bare arg")
	} else if !strings.Contains(err.Error(), "unknown command") {
		t.Errorf("wrong error: %v", err)
	}
}
func TestRemoveBumpsLastSyncedAt(t *testing.T) {
	dir := t.TempDir()
	cfg := &Config{SchemaVersion: CurrentSchemaVersion}
	cfg.Skills = []Resource{{Name: "s", LocalPath: "/tmp/src", Path: "s"}}
	if err := cfg.Save(dir); err != nil {
		t.Fatal(err)
	}
	// Set an old timestamp.
	oldTime := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	cfg.LastSyncedAt = oldTime.Format(time.RFC3339)
	if err := cfg.Save(dir); err != nil {
		t.Fatal(err)
	}
	fixed := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	prev := nowFunc
	nowFunc = func() time.Time { return fixed }
	t.Cleanup(func() { nowFunc = prev })
	// Simulate what remove does: load, remove, save, touch.
	loaded, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	loaded.RemoveSkill("s")
	if err := loaded.SaveForRemove(dir); err != nil {
		t.Fatal(err)
	}
	touchLastSync(dir, loaded)
	if loaded.LastSyncedAt == oldTime.Format(time.RFC3339) {
		t.Fatal("LastSyncedAt not bumped after remove")
	}
	if loaded.LastSyncedAt != fixed.Format(time.RFC3339) {
		t.Errorf("LastSyncedAt = %q, want %q (nowFunc)", loaded.LastSyncedAt, fixed.Format(time.RFC3339))
	}
	reloaded, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.LastSyncedAt != fixed.Format(time.RFC3339) {
		t.Errorf("persisted LastSyncedAt = %q, want %q", reloaded.LastSyncedAt, fixed.Format(time.RFC3339))
	}
}

func TestTouchLastSyncUsesNowFunc(t *testing.T) {
	dir := t.TempDir()
	cfg := &Config{SchemaVersion: CurrentSchemaVersion}
	if err := cfg.Save(dir); err != nil {
		t.Fatal(err)
	}
	fixed := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	prev := nowFunc
	nowFunc = func() time.Time { return fixed }
	t.Cleanup(func() { nowFunc = prev })
	loaded, _ := LoadConfig(dir)
	touchLastSync(dir, loaded)
	if loaded.LastSyncedAt != fixed.Format(time.RFC3339) {
		t.Errorf("touchLastSync = %q, want %q", loaded.LastSyncedAt, fixed.Format(time.RFC3339))
	}
}

func TestBareSageIncludesCommandsInTotal(t *testing.T) {
	dir := setupTestAgentsDir(t)
	// Only a command, no other kinds — should not show empty onboarding.
	cfg := &Config{Commands: []Resource{{Name: "deploy", LocalPath: "/tmp/src", Path: "deploy.sh"}}}
	if err := cfg.Save(dir); err != nil {
		t.Fatal(err)
	}
	out, _, err := runCLI(t)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "No resources in manifest") {
		t.Errorf("commands-only manifest must not be treated as empty: %q", out)
	}
	if !strings.Contains(out, "Tracked 1 resource") {
		t.Errorf("want Tracked 1 resource, got %q", out)
	}
}

// TestReAddUnchangedLocalSourceDoesNotRewriteManifest pins the no-op re-add
// contract behind e2e's TestTwoSkillsInOneSourceDirectoryAreBothLinked:
// adding a local directory twice must not rewrite sage.yaml, not even
// last_synced_at, so the agents tree stays byte-identical even when the wall
// clock crosses a second boundary between the two adds. nowFunc is pinned to
// distinct times to simulate that boundary deterministically, with no sleep.
func TestReAddUnchangedLocalSourceDoesNotRewriteManifest(t *testing.T) {
	dir := setupTestAgentsDir(t)

	src := t.TempDir()
	mkFile(t, src, "first-skill/SKILL.md", "---\nname: first-skill\ndescription: one\n---\n")
	mkFile(t, src, "second-skill/SKILL.md", "---\nname: second-skill\ndescription: two\n---\n")

	first := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	prevNow := nowFunc
	t.Cleanup(func() { nowFunc = prevNow })
	nowFunc = func() time.Time { return first }
	if _, _, err := runCLI(t, "add", src); err != nil {
		t.Fatalf("first add: %v", err)
	}
	before, err := os.ReadFile(filepath.Join(dir, "sage.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	// The second add runs a full second later: if it still bumped
	// last_synced_at, the manifest bytes would differ.
	nowFunc = func() time.Time { return first.Add(5 * time.Second) }
	if _, _, err := runCLI(t, "add", src); err != nil {
		t.Fatalf("re-add: %v", err)
	}
	after, err := os.ReadFile(filepath.Join(dir, "sage.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Errorf("re-adding an unchanged directory rewrote sage.yaml:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}
