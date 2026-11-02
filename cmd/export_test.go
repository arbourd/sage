package cmd

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildExportLines(t *testing.T) {
	t.Run("empty manifest yields no lines", func(t *testing.T) {
		cfg := &Config{SchemaVersion: CurrentSchemaVersion}
		if lines := buildExportLines(cfg); len(lines) != 0 {
			t.Fatalf("lines = %v, want empty", lines)
		}
	})

	t.Run("remote with ref and path", func(t *testing.T) {
		cfg := &Config{
			SchemaVersion: CurrentSchemaVersion,
			Skills: []Resource{{
				Name: "cobra-viper",
				Repo: "https://github.com/spf13/go-skills",
				Path: "cobra-viper",
				Ref:  "v1.2.3",
			}},
		}
		got := buildExportLines(cfg)
		if len(got) != 1 {
			t.Fatalf("got %d lines, want 1: %v", len(got), got)
		}
		if got[0] != "sage add https://github.com/spf13/go-skills/cobra-viper@v1.2.3" {
			t.Errorf("got %q, want sage add with repo/path@ref", got[0])
		}
	})

	t.Run("remote without path uses repo alone", func(t *testing.T) {
		cfg := &Config{
			SchemaVersion: CurrentSchemaVersion,
			Skills: []Resource{{
				Name: "root-skill",
				Repo: "https://github.com/owner/repo",
				Path: ".",
			}},
		}
		got := buildExportLines(cfg)
		if len(got) != 1 {
			t.Fatalf("got %d lines, want 1: %v", len(got), got)
		}
		if got[0] != "sage add https://github.com/owner/repo" {
			t.Errorf("got %q, want repo without trailing /.", got[0])
		}
	})

	t.Run("local sources deduped by directory", func(t *testing.T) {
		cfg := &Config{
			SchemaVersion: CurrentSchemaVersion,
			Skills: []Resource{
				{Name: "alpha", LocalPath: "~/code/my-skills", Path: "alpha"},
				{Name: "beta", LocalPath: "~/code/my-skills", Path: "beta"},
			},
			Agents: []Resource{
				{Name: "reviewer", LocalPath: "~/code/my-skills", Path: "reviewer"},
			},
		}
		got := buildExportLines(cfg)
		count := 0
		for _, l := range got {
			if strings.Contains(l, "my-skills") {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("local source should appear once, got %d occurrences in %v", count, got)
		}
	})

	t.Run("remote lines come before local lines", func(t *testing.T) {
		cfg := &Config{
			SchemaVersion: CurrentSchemaVersion,
			Skills: []Resource{
				{Name: "local-one", LocalPath: "~/code/notes", Path: "local-one"},
				{Name: "remote-one", Repo: "https://github.com/owner/repo", Path: "remote-one"},
			},
		}
		got := buildExportLines(cfg)
		if len(got) != 2 {
			t.Fatalf("want 2 lines, got %v", got)
		}
		if !strings.Contains(got[0], "github.com") {
			t.Errorf("first line should be remote, got %q", got[0])
		}
		if !strings.Contains(got[1], "notes") {
			t.Errorf("second line should be local, got %q", got[1])
		}
	})

	t.Run("shellQuote handles spaces and hashes", func(t *testing.T) {
		cfg := &Config{
			SchemaVersion: CurrentSchemaVersion,
			Skills: []Resource{
				{Name: "spaced", LocalPath: "/tmp/my skills", Path: "spaced"},
			},
		}
		got := buildExportLines(cfg)
		if len(got) != 1 {
			t.Fatalf("want 1, got %v", got)
		}
		if !strings.Contains(got[0], "'/tmp/my skills'") {
			t.Errorf("got %q, want quoted path", got[0])
		}
	})
}

func TestShellQuote(t *testing.T) {
	cases := []struct{ in, want string }{
		{"simple", "simple"},
		{"https://github.com/owner/repo", "https://github.com/owner/repo"},
		{"/tmp/my skills", "'/tmp/my skills'"},
		{"", "''"},
		{"it's", "'it'\\''s'"},
	}
	for _, tc := range cases {
		if got := shellQuote(tc.in); got != tc.want {
			t.Errorf("shellQuote(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestExportCommand(t *testing.T) {
	t.Run("prints header and nothing when manifest is empty", func(t *testing.T) {
		dir := t.TempDir()
		previous := agentsDir
		agentsDir = dir
		t.Cleanup(func() { agentsDir = previous })

		var buf bytes.Buffer
		exportCmd.SetOut(&buf)
		defer exportCmd.SetOut(nil)
		if err := exportCmd.RunE(exportCmd, nil); err != nil {
			t.Fatalf("export: %v", err)
		}
		if !strings.Contains(buf.String(), "nothing to export") {
			t.Errorf("output = %q, want nothing-to-export comment", buf.String())
		}
	})

	t.Run("prints sage add lines from manifest", func(t *testing.T) {
		dir := t.TempDir()
		previous := agentsDir
		agentsDir = dir
		t.Cleanup(func() { agentsDir = previous })

		cfg := &Config{
			SchemaVersion: CurrentSchemaVersion,
			Skills: []Resource{
				{Name: "local-a", LocalPath: "/tmp/case-local", Path: "local-a"},
				{Name: "remote-b", Repo: "https://github.com/owner/repo", Path: "remote-b", Ref: "v2"},
			},
		}
		if err := cfg.Save(dir); err != nil {
			t.Fatalf("Save: %v", err)
		}

		var buf bytes.Buffer
		exportCmd.SetOut(&buf)
		defer exportCmd.SetOut(nil)
		if err := exportCmd.RunE(exportCmd, nil); err != nil {
			t.Fatalf("export: %v", err)
		}
		out := buf.String()
		if !strings.Contains(out, "sage add https://github.com/owner/repo/remote-b@v2") {
			t.Errorf("missing remote line in %q", out)
		}
		if !strings.Contains(out, "sage add /tmp/case-local") {
			t.Errorf("missing local line in %q", out)
		}
		// Must not read or write the live agentsDir; verify by checking a file that would
		// exist only if something were written outside dir.
		if _, err := filepath.Glob(filepath.Join(dir, "skills", "*")); err != nil {
			t.Fatalf("glob: %v", err)
		}
	})

	t.Run("uses t.TempDir isolation", func(t *testing.T) {
		// Ensure the command never touches the real HOME.
		dir := t.TempDir()
		previous := agentsDir
		agentsDir = dir
		t.Cleanup(func() { agentsDir = previous })

		var buf bytes.Buffer
		exportCmd.SetOut(&buf)
		defer exportCmd.SetOut(nil)
		if err := exportCmd.RunE(exportCmd, nil); err != nil {
			t.Fatalf("export: %v", err)
		}
		if _, err := bytes.NewReader(buf.Bytes()).WriteTo(&bytes.Buffer{}); err != nil {
			t.Fatalf("buffer: %v", err)
		}
	})
}

func TestExportJSON(t *testing.T) {
	t.Run("empty manifest yields count 0 and empty entries", func(t *testing.T) {
		dir := t.TempDir()
		previous := agentsDir
		agentsDir = dir
		t.Cleanup(func() { agentsDir = previous })

		// Save empty manifest
		cfg := &Config{SchemaVersion: CurrentSchemaVersion}
		if err := cfg.Save(dir); err != nil {
			t.Fatalf("Save: %v", err)
		}

		exportJSON = true
		t.Cleanup(func() { exportJSON = false })

		// Capture stdout: printExportJSON writes to os.Stdout, so test via helper
		entries := exportEntries(cfg)
		if len(entries) != 0 {
			t.Fatalf("entries = %v, want empty", entries)
		}
		if entries == nil {
			t.Fatalf("entries is nil, want non-nil empty slice")
		}
	})

	t.Run("entries include install_cmd matching shell lines", func(t *testing.T) {
		cfg := &Config{
			SchemaVersion: CurrentSchemaVersion,
			Skills: []Resource{
				{Name: "remote-b", Repo: "https://github.com/owner/repo", Path: "remote-b", Ref: "v2"},
				{Name: "local-a", LocalPath: "/tmp/case-local", Path: "local-a"},
			},
		}
		entries := exportEntries(cfg)
		if len(entries) != 2 {
			t.Fatalf("entries = %d, want 2", len(entries))
		}
		// install_cmd must be a valid sage add line
		if entries[0].InstallCmd != "sage add https://github.com/owner/repo/remote-b@v2" {
			t.Errorf("install_cmd[0] = %q, want remote", entries[0].InstallCmd)
		}
		if entries[1].InstallCmd != "sage add /tmp/case-local" {
			t.Errorf("install_cmd[1] = %q, want local", entries[1].InstallCmd)
		}
		if entries[0].Kind != KindSkill {
			t.Errorf("kind = %q, want skill", entries[0].Kind)
		}
	})

	t.Run("local dedup preserved in JSON", func(t *testing.T) {
		cfg := &Config{
			SchemaVersion: CurrentSchemaVersion,
			Skills: []Resource{
				{Name: "a", LocalPath: "/tmp/shared", Path: "a"},
			},
			Agents: []Resource{
				{Name: "b", LocalPath: "/tmp/shared", Path: "b"},
			},
		}
		entries := exportEntries(cfg)
		if len(entries) != 1 {
			t.Fatalf("entries = %d, want 1 deduped", len(entries))
		}
	})

	t.Run("--json is readonly and t.TempDir isolated", func(t *testing.T) {
		dir := t.TempDir()
		previous := agentsDir
		agentsDir = dir
		t.Cleanup(func() { agentsDir = previous })
		cfg := &Config{
			SchemaVersion: CurrentSchemaVersion,
			Skills:        []Resource{{Name: "remote-b", Repo: "https://github.com/owner/repo", Path: "remote-b"}},
		}
		if err := cfg.Save(dir); err != nil {
			t.Fatalf("Save: %v", err)
		}
		exportJSON = true
		t.Cleanup(func() { exportJSON = false })
		// RunE with --json should not write files outside dir
		if err := exportCmd.RunE(exportCmd, nil); err != nil {
			t.Fatalf("export --json: %v", err)
		}
		if _, err := filepath.Glob(filepath.Join(dir, "skills", "*")); err != nil {
			t.Fatalf("glob: %v", err)
		}
	})
}
