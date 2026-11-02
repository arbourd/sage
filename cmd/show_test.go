package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func captureShowStdout(t *testing.T, fn func()) string {
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = w
	fn()
	_ = w.Close()
	os.Stdout = old
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(r)
	return buf.String()
}

func seedTwoResourcesForShow(t *testing.T, dir string) {
	t.Helper()
	srcA := filepath.Join(t.TempDir(), "srcA")
	if err := os.MkdirAll(filepath.Join(srcA, "skills", "alpha"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcA, "skills", "alpha", "SKILL.md"), []byte("---\nname: alpha\ndescription: a\n---\n"), 0644); err != nil {
		t.Fatal(err)
	}
	srcB := filepath.Join(t.TempDir(), "srcB")
	if err := os.MkdirAll(srcB, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcB, "agent.md"), []byte("agent body\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		kind ResourceKind
		name string
		path string
		src  string
	}{
		{KindSkill, "alpha", "skills/alpha", srcA},
		{KindAgent, "beta", ".", srcB},
	} {
		r := Resource{Name: item.name, LocalPath: item.src, Path: item.path}
		if err := cfg.AddResource(item.kind, r); err != nil {
			t.Fatalf("AddResource %s: %v", item.name, err)
		}
		txns, err := syncLocalResource(dir, item.kind, r)
		if err != nil {
			t.Fatalf("syncLocalResource %s: %v", item.name, err)
		}
		if err := cfg.Save(dir); err != nil {
			t.Fatal(err)
		}
		if err := commitAll(txns); err != nil {
			t.Fatalf("commitAll %s: %v", item.name, err)
		}
	}
}

func TestShowAllListsInstalledPaths(t *testing.T) {
	dir := setupTestAgentsDir(t)
	seedTwoResourcesForShow(t, dir)
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := captureShowStdout(t, func() {
		_ = runShowAll(cfg, false)
	})
	if !strings.Contains(out, "alpha") || !strings.Contains(out, "beta") {
		t.Fatalf("show all output missing resources: %q", out)
	}
	if !strings.Contains(out, "→") {
		t.Fatalf("show all should contain arrow: %q", out)
	}
}

func TestShowAllJSON(t *testing.T) {
	dir := setupTestAgentsDir(t)
	seedTwoResourcesForShow(t, dir)
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := captureShowStdout(t, func() {
		_ = runShowAll(cfg, true)
	})
	var doc struct {
		Entries []showEntry `json:"entries"`
		Count   int         `json:"count"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &doc); err != nil {
		t.Fatalf("unmarshal show JSON: %v\nout=%q", err, out)
	}
	if doc.Count != 2 {
		t.Fatalf("count want 2 got %d", doc.Count)
	}
	if len(doc.Entries) != 2 {
		t.Fatalf("entries want 2 got %d", len(doc.Entries))
	}
	for _, e := range doc.Entries {
		if e.Installed == "" {
			t.Errorf("entry %q missing installed_path", e.Name)
		}
	}
}

func TestShowOneWhere(t *testing.T) {
	dir := setupTestAgentsDir(t)
	seedTwoResourcesForShow(t, dir)
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := captureShowStdout(t, func() {
		_ = runShowOne(cfg, []string{"alpha"}, false, true, false)
	})
	trimmed := strings.TrimSpace(out)
	if trimmed == "" {
		t.Fatal("show --where produced no output")
	}
	if strings.Contains(trimmed, "\n") {
		t.Fatalf("show --where should be one line, got: %q", out)
	}
	if !strings.Contains(trimmed, "alpha") {
		t.Fatalf("show --where should contain path with name, got: %q", trimmed)
	}
}

func TestShowOneDetail(t *testing.T) {
	dir := setupTestAgentsDir(t)
	seedTwoResourcesForShow(t, dir)
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := captureShowStdout(t, func() {
		_ = runShowOne(cfg, []string{"alpha"}, false, false, false)
	})
	if !strings.Contains(out, "installed:") {
		t.Fatalf("show detail missing installed: %q", out)
	}
	if !strings.Contains(out, "source:") {
		t.Fatalf("show detail missing source: %q", out)
	}
	if !strings.Contains(out, "live:") {
		t.Fatalf("show detail missing live: %q", out)
	}
}

func TestShowUnknownReturnsErrorWithHint(t *testing.T) {
	dir := setupTestAgentsDir(t)
	seedTwoResourcesForShow(t, dir)
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Typo that should trigger Did you mean.
	err = runShowOne(cfg, []string{"alpah"}, false, false, false)
	if err == nil {
		t.Fatal("expected error for unknown resource")
	}
	if !strings.Contains(err.Error(), "unknown resource") {
		t.Fatalf("want unknown resource error, got: %v", err)
	}
}

func TestShowEmptyManifest(t *testing.T) {
	dir := setupTestAgentsDir(t)
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := captureShowStdout(t, func() {
		_ = runShowAll(cfg, false)
	})
	if !strings.Contains(out, "No resources") {
		t.Fatalf("empty show should mention no resources: %q", out)
	}
	jout := captureShowStdout(t, func() {
		_ = runShowAll(cfg, true)
	})
	var doc struct {
		Entries []showEntry `json:"entries"`
		Count   int         `json:"count"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(jout)), &doc); err != nil {
		t.Fatalf("unmarshal empty show JSON: %v", err)
	}
	if doc.Count != 0 {
		t.Fatalf("empty count want 0 got %d", doc.Count)
	}
}

func TestShowSingleJSON(t *testing.T) {
	dir := setupTestAgentsDir(t)
	seedTwoResourcesForShow(t, dir)
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := captureShowStdout(t, func() {
		_ = runShowOne(cfg, []string{"alpha"}, true, false, false)
	})
	var doc struct {
		Entries []showEntry `json:"entries"`
		Count   int         `json:"count"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &doc); err != nil {
		t.Fatalf("unmarshal: %v\nout=%q", err, out)
	}
	if doc.Count != 1 || doc.Entries[0].Name != "alpha" {
		t.Fatalf("want alpha, got %+v", doc)
	}
}
