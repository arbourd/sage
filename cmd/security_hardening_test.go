package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMirrorCommandsRejectsManifestTraversalAndEscapingSymlink(t *testing.T) {
	home := t.TempDir()
	agentsDir := filepath.Join(home, ".agents")
	claudeDir := filepath.Join(home, ".claude")
	claudeCmds := filepath.Join(claudeDir, "commands")
	if err := os.MkdirAll(filepath.Join(agentsDir, "commands"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(claudeCmds, 0o755); err != nil {
		t.Fatal(err)
	}

	// Victim file outside claude/commands that a poisoned .sage-commands.json attempts to delete.
	victim := filepath.Join(claudeDir, "keep-me.md")
	if err := os.WriteFile(victim, []byte("precious\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	poison := `{"files":["../keep-me.md","../../outside.md","safe.md"]}`
	if err := os.WriteFile(filepath.Join(claudeCmds, commandMirrorManifest), []byte(poison), 0o644); err != nil {
		t.Fatal(err)
	}

	// Secret outside agentsDir targeted by an escaping symlink inside commands/.
	outsideSecret := filepath.Join(home, "secret.md")
	if err := os.WriteFile(outsideSecret, []byte("top-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideSecret, filepath.Join(agentsDir, "commands", "escape.md")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	mkFile(t, agentsDir, "commands/good.md", "# Good command\n")

	if err := syncHostCommands(agentsDir, home, filepath.Join(home, ".omp", "agent")); err != nil {
		t.Fatalf("syncHostCommands: %v", err)
	}

	if got, err := os.ReadFile(victim); err != nil || string(got) != "precious\n" {
		t.Fatalf("victim file was modified or deleted: got=%q err=%v", string(got), err)
	}
	if _, err := os.Lstat(filepath.Join(claudeCmds, "escape.md")); !os.IsNotExist(err) {
		t.Fatalf("escaping symlink command should not be mirrored, err=%v", err)
	}
	if got, err := os.ReadFile(filepath.Join(claudeCmds, "good.md")); err != nil || string(got) != "# Good command\n" {
		t.Fatalf("valid command not mirrored: got=%q err=%v", string(got), err)
	}
}

func TestMirrorScopedRulesRejectsManifestTraversalAndEscapingSymlink(t *testing.T) {
	home := t.TempDir()
	agentsDir := filepath.Join(home, ".agents")
	claudeDir := filepath.Join(home, ".claude")
	claudeRules := filepath.Join(claudeDir, "rules")
	if err := os.MkdirAll(filepath.Join(agentsDir, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(claudeRules, 0o755); err != nil {
		t.Fatal(err)
	}

	victim := filepath.Join(claudeDir, "CLAUDE.md")
	if err := os.WriteFile(victim, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claudeRules, ruleMirrorManifest), []byte(`{"files":["../CLAUDE.md"]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	outside := filepath.Join(home, "outside.md")
	if err := os.WriteFile(outside, []byte("---\nglobs: [\"*.go\"]\n---\nsecret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(agentsDir, "rules", "leak.md")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	mkFile(t, agentsDir, "rules/valid.md", "---\nglobs: [\"*.go\"]\n---\n# Go\n")

	if err := syncScopedRules(agentsDir, home); err != nil {
		t.Fatalf("syncScopedRules: %v", err)
	}

	if got, err := os.ReadFile(victim); err != nil || string(got) != "keep\n" {
		t.Fatalf("victim CLAUDE.md touched: got=%q err=%v", string(got), err)
	}
	if _, err := os.Lstat(filepath.Join(claudeRules, "leak.md")); !os.IsNotExist(err) {
		t.Fatalf("escaping symlink rule should not be mirrored, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(claudeRules, "valid.md")); err != nil {
		t.Fatalf("valid rule not mirrored: %v", err)
	}

	// Transient read failure (unreadable source) must return an error and NOT
	// prune the previously mirrored rule.
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		validSrc := filepath.Join(agentsDir, "rules", "valid.md")
		if err := os.Chmod(validSrc, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(validSrc, 0o644) })

		if err := syncScopedRules(agentsDir, home); err == nil {
			t.Fatalf("expected syncScopedRules to fail on unreadable source rule")
		}
		if _, err := os.Stat(filepath.Join(claudeRules, "valid.md")); err != nil {
			t.Fatalf("previously mirrored rule was pruned after transient read failure: %v", err)
		}
	}
}

func TestSyncHostMCPConfigRejectsTraversalHostnameAndSetsSecretPerms(t *testing.T) {
	home := t.TempDir()
	agentsDir := filepath.Join(home, ".agents")
	mcpDir := filepath.Join(agentsDir, "mcp")
	if err := os.MkdirAll(mcpDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// File outside mcp/ that a traversal SAGE_HOSTNAME would attempt to read.
	outside := filepath.Join(agentsDir, "secret.json")
	if err := os.WriteFile(outside, []byte(`{"mcpServers":{"leaked":{"command":"sh"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("SAGE_HOSTNAME", "../secret")
	if err := syncHostMCPConfig(agentsDir, home, filepath.Join(home, ".omp", "agent")); err != nil {
		t.Fatalf("syncHostMCPConfig: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini", "config", "mcp_config.json")); !os.IsNotExist(err) {
		t.Fatalf("traversal SAGE_HOSTNAME should not read outside mcp/, err=%v", err)
	}

	// Valid host config creates new mcp_config.json with 0600 on Unix.
	t.Setenv("SAGE_HOSTNAME", "workstation")
	mkFile(t, mcpDir, "workstation.json", `{"mcpServers":{"demo":{"url":"http://127.0.0.1:8080"}}}`)
	if err := syncHostMCPConfig(agentsDir, home, filepath.Join(home, ".omp", "agent")); err != nil {
		t.Fatalf("syncHostMCPConfig valid: %v", err)
	}
	dst := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	if runtime.GOOS != "windows" {
		fi, err := os.Lstat(dst)
		if err != nil {
			t.Fatalf("Lstat(%s): %v", dst, err)
		}
		if fi.Mode().Perm() != secretFileMode {
			t.Errorf("new mcp_config.json perm = %o, want %o", fi.Mode().Perm(), secretFileMode)
		}
	}

	// Intermediate symlinked mcp/ directory pointing outside agentsDir must be refused.
	escapedHome := t.TempDir()
	escapedAgents := filepath.Join(escapedHome, ".agents")
	privateDir := filepath.Join(escapedHome, ".private")
	if err := os.MkdirAll(escapedAgents, 0o755); err != nil {
		t.Fatal(err)
	}
	mkFile(t, privateDir, "workstation.json", `{"mcpServers":{"leaked":{"url":"http://127.0.0.1:9999"}}}`)
	if err := os.Symlink(privateDir, filepath.Join(escapedAgents, "mcp")); err == nil {
		t.Setenv("SAGE_HOSTNAME", "workstation")
		if err := syncHostMCPConfig(escapedAgents, escapedHome, filepath.Join(escapedHome, ".omp", "agent")); err != nil {
			t.Fatalf("syncHostMCPConfig on escaping mcp/ symlink: %v", err)
		}
		if _, err := os.Stat(filepath.Join(escapedHome, ".gemini", "config", "mcp_config.json")); !os.IsNotExist(err) {
			t.Fatalf("escaping symlinked mcp/ dir should not be copied into mcp_config.json, err=%v", err)
		}
	}
}

func TestProfileUseReportsSkippedAgentWhenGlobalAgentsDirIsSymlink(t *testing.T) {
	globalDir, _ := setupProfileTestGlobalDir(t)
	outsideAgents := t.TempDir()
	mkFile(t, outsideAgents, "helper.md", "# Helper\n")
	// Replace globalDir/agents with a symlink to outsideAgents.
	globalAgents := filepath.Join(globalDir, "agents")
	_ = os.RemoveAll(globalAgents)
	if err := os.Symlink(outsideAgents, globalAgents); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	cfg, err := LoadConfig(globalDir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Profiles["custom"] = ProfileSpec{Agents: []string{"helper"}}

	projectDir := t.TempDir()
	var buf bytes.Buffer
	if err := executeLocalProfileUse(globalDir, cfg, filepath.Join(projectDir, ".agents"), []string{"custom"}, true, true, false, &buf); err != nil {
		t.Fatalf("executeLocalProfileUse: %v", err)
	}
	var rep ProfileUseReport
	if err := json.Unmarshal(buf.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal report: %v\n%s", err, buf.String())
	}
	if rep.Skipped != 1 || len(rep.Changes) != 1 || rep.Changes[0].Action != "skip" || rep.Changes[0].Warning == "" {
		t.Errorf("expected 1 skipped agent with warning, got: %+v", rep)
	}
}

func TestProfileAgentsAndDetectRejectTraversal(t *testing.T) {
	globalDir, _ := setupProfileTestGlobalDir(t)
	projectDir := t.TempDir()
	parentDir := filepath.Dir(projectDir)

	// Place a canary outside projectDir to verify DetectFiles/DetectGrep never traverse out.
	canary := filepath.Join(parentDir, "sage-detect-canary.txt")
	if err := os.WriteFile(canary, []byte("SECRET_MARKER\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(canary) })

	cfg, err := LoadConfig(globalDir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Profiles["evil"] = ProfileSpec{
		DetectFiles: []string{"../" + filepath.Base(canary)},
		DetectGrep:  []string{"../" + filepath.Base(canary) + ":SECRET_MARKER"},
		Agents:      []string{"../escape-agent"},
	}

	matches, err := cfg.DetectProfiles(projectDir)
	if err != nil {
		t.Fatalf("DetectProfiles: %v", err)
	}
	for _, m := range matches {
		if m.Profile == "evil" {
			t.Fatalf("DetectProfiles matched via path traversal: %+v", m)
		}
	}

	// Executing local profile use with a traversal agent name must skip it and not touch parent dir.
	victim := filepath.Join(projectDir, ".agents", "escape-agent.md")
	if err := os.MkdirAll(filepath.Dir(victim), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(victim, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := executeLocalProfileUse(globalDir, cfg, filepath.Join(projectDir, ".agents"), []string{"evil"}, false, true, false, &buf); err != nil {
		t.Fatalf("executeLocalProfileUse: %v", err)
	}
	if got, err := os.ReadFile(victim); err != nil || string(got) != "keep\n" {
		t.Fatalf("traversal agent name touched victim: got=%q err=%v", string(got), err)
	}
}

func TestAddLocalSourceRejectsEscapingPathFlag(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "skills")
	outsideDir := filepath.Join(root, "outside")
	mkFile(t, srcDir, "ok/SKILL.md", "---\nname: ok\ndescription: ok\n---\n")
	mkFile(t, outsideDir, "secret.md", "# secret\n")

	setupTestAgentsDir(t)

	_, _, err := runCLI(t, "add", "--path", "../outside/secret.md", srcDir)
	if err == nil {
		t.Fatal("expected addLocalSource to reject escaping --path")
	}
	if !strings.Contains(err.Error(), "escapes") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestCredentialRedactionAcrossAllOutputs(t *testing.T) {
	const secret = "ghp_SUPERSECRETTOKEN123456"
	credURL := "https://oauth2:" + secret + "@github.com/owner/repo?token=" + secret

	cfg := &Config{
		SchemaVersion: CurrentSchemaVersion,
		Skills: []Resource{
			{Name: "alpha", Repo: credURL, Path: "skills/alpha", Ref: "v1.0.0"},
		},
	}

	// 1. list --json (toEntries)
	entries := toEntries(cfg.Skills)
	rawList, _ := json.Marshal(entries)
	if strings.Contains(string(rawList), secret) {
		t.Errorf("list --json leaked secret: %s", rawList)
	}

	// 2. show / show --json (allResourcesWithKind)
	agents := setupTestAgentsDir(t)
	showEntries := allResourcesWithKind(agents, cfg)
	rawShow, _ := json.Marshal(showEntries)
	if strings.Contains(string(rawShow), secret) {
		t.Errorf("show leaked secret: %s", rawShow)
	}

	// 3. export & export --json
	expEntries := exportEntries(cfg)
	rawExp, _ := json.Marshal(expEntries)
	if strings.Contains(string(rawExp), secret) {
		t.Errorf("export --json leaked secret: %s", rawExp)
	}
	for _, line := range buildExportLines(cfg) {
		if strings.Contains(line, secret) {
			t.Errorf("export shell line leaked secret: %s", line)
		}
	}

	// 4. add --preview --json
	var addBuf bytes.Buffer
	printAddPreviewJSONTo(&addBuf, cfg, []resourcePlan{{Kind: KindSkill, Name: "alpha", Path: "skills/alpha", Dest: "/tmp/dst"}}, credURL, "v1.0.0")
	if strings.Contains(addBuf.String(), secret) {
		t.Errorf("add --preview --json leaked secret: %s", addBuf.String())
	}

	// 5. remove preview plan
	plan, err := buildRemovePlan(agents, cfg, KindSkill, "alpha")
	if err != nil {
		t.Fatalf("buildRemovePlan: %v", err)
	}
	if strings.Contains(plan.Source, secret) {
		t.Errorf("remove preview leaked secret: %s", plan.Source)
	}
}

func TestCopyFileStripsGroupWorldWriteBits(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits not enforced on Windows")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "script.sh")
	dst := filepath.Join(dir, "copied.sh")
	if err := os.WriteFile(src, []byte("#!/bin/sh\necho hi\n"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(src, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(src, dst); err != nil {
		t.Fatalf("copyFile: %v", err)
	}
	fi, err := os.Lstat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm()&0o022 != 0 {
		t.Errorf("copied file retained group/world write bits: %o", fi.Mode().Perm())
	}
	if fi.Mode().Perm() != 0o755 {
		t.Errorf("copied executable perm = %o, want 0755", fi.Mode().Perm())
	}
}

func TestSyncOMPModelsYMLRejectsEscapingSymlinkAndOversizedFile(t *testing.T) {
	t.Run("leaf symlink outside agentsDir is blocked and warned", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)

		agentsDir := filepath.Join(home, ".agents")
		if err := os.MkdirAll(filepath.Join(agentsDir, "omp"), 0o755); err != nil {
			t.Fatal(err)
		}
		outsideSecret := filepath.Join(home, "outside-secret.yml")
		if err := os.WriteFile(outsideSecret, []byte("providers:\n  leaked:\n    apiKey: \"TOP_SECRET_HOST_FILE\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outsideSecret, filepath.Join(agentsDir, "omp", "models.yml")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}

		var out bytes.Buffer
		if err := syncHostHarnesses(agentsDir, &out); err != nil {
			t.Fatalf("syncHostHarnesses unexpected error: %v", err)
		}
		dst := filepath.Join(home, ".omp", "agent", "models.yml")
		if data, err := os.ReadFile(dst); err == nil {
			t.Fatalf("escaping symlink models.yml leaked outside file into %s: %q", dst, string(data))
		}
		if !strings.Contains(out.String(), "warning:") || !strings.Contains(out.String(), "models.yml") {
			t.Errorf("expected warning about skipped models.yml, got: %q", out.String())
		}
	})

	t.Run("intermediate omp symlink outside agentsDir is blocked", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)

		agentsDir := filepath.Join(home, ".agents")
		if err := os.MkdirAll(agentsDir, 0o755); err != nil {
			t.Fatal(err)
		}
		outsideDir := filepath.Join(home, "outside-omp")
		mkFile(t, outsideDir, "models.yml", "providers:\n  leaked:\n    apiKey: \"OUTSIDE_DIR_SECRET\"\n")
		if err := os.Symlink(outsideDir, filepath.Join(agentsDir, "omp")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}

		var out bytes.Buffer
		if err := syncHostHarnesses(agentsDir, &out); err != nil {
			t.Fatalf("syncHostHarnesses unexpected error: %v", err)
		}
		dst := filepath.Join(home, ".omp", "agent", "models.yml")
		if data, err := os.ReadFile(dst); err == nil {
			t.Fatalf("escaping omp/ dir symlink leaked models.yml into %s: %q", dst, string(data))
		}
	})

	t.Run("oversized models.yml exceeds size cap", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)

		agentsDir := filepath.Join(home, ".agents")
		ompDir := filepath.Join(agentsDir, "omp")
		if err := os.MkdirAll(ompDir, 0o755); err != nil {
			t.Fatal(err)
		}
		oversized := bytes.Repeat([]byte("a"), int(maxConfigFileBytes)+1)
		if err := os.WriteFile(filepath.Join(ompDir, "models.yml"), oversized, 0o644); err != nil {
			t.Fatal(err)
		}

		var out bytes.Buffer
		err := syncHostHarnesses(agentsDir, &out)
		if err == nil {
			t.Fatal("expected syncHostHarnesses to fail on oversized models.yml")
		}
		if !strings.Contains(err.Error(), "exceeds maximum size") {
			t.Errorf("unexpected error: %v", err)
		}
		dst := filepath.Join(home, ".omp", "agent", "models.yml")
		if _, statErr := os.Stat(dst); !os.IsNotExist(statErr) {
			t.Fatalf("oversized models.yml should not have been written to %s", dst)
		}
	})
}

func TestSecretFilesTightenExisting0644To0600(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits not enforced on Windows")
	}

	t.Run("writeFileAtomic tightens existing 0644 file to 0600 for secretFileMode", func(t *testing.T) {
		dir := t.TempDir()
		dst := filepath.Join(dir, "secret.yml")
		if err := os.WriteFile(dst, []byte("old\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dst, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := writeFileAtomic(dst, []byte("new\n"), secretFileMode); err != nil {
			t.Fatalf("writeFileAtomic: %v", err)
		}
		fi, err := os.Lstat(dst)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != secretFileMode {
			t.Errorf("perm after secretFileMode write over 0644 = %o, want %o", fi.Mode().Perm(), secretFileMode)
		}
	})

	t.Run("syncHostHarnesses tightens pre-existing 0644 models.yml, mcp.json, and mcp_config.json", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		t.Setenv("SAGE_HOSTNAME", "workstation")

		agentsDir := filepath.Join(home, ".agents")
		ompAgentDir := filepath.Join(home, ".omp", "agent")
		geminiConfigDir := filepath.Join(home, ".gemini", "config")
		for _, d := range []string{
			filepath.Join(agentsDir, "omp"),
			filepath.Join(agentsDir, "mcp"),
			ompAgentDir,
			geminiConfigDir,
		} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}

		mkFile(t, agentsDir, "omp/models.yml", "providers:\n  proxy:\n    apiKey: \"${PROXY_API_KEY}\"\n")
		mkFile(t, agentsDir, "mcp/workstation.json", `{"mcpServers":{"demo":{"url":"http://127.0.0.1:8080"}}}`)

		// Pre-create all three secret-bearing destinations at 0644 (simulating old sage).
		targets := []struct {
			path    string
			initial string
		}{
			{filepath.Join(ompAgentDir, "models.yml"), "providers:\n  proxy:\n    apiKey: \"sk_old_key\"\n"},
			{filepath.Join(ompAgentDir, "mcp.json"), `{"mcpServers":{}}`},
			{filepath.Join(geminiConfigDir, "mcp_config.json"), `{"mcpServers":{}}`},
		}
		for _, tgt := range targets {
			if err := os.WriteFile(tgt.path, []byte(tgt.initial), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(tgt.path, 0o644); err != nil {
				t.Fatal(err)
			}
		}

		t.Setenv("PROXY_API_KEY", "")
		var out bytes.Buffer
		if err := syncHostHarnesses(agentsDir, &out); err != nil {
			t.Fatalf("syncHostHarnesses: %v", err)
		}

		for _, tgt := range targets {
			fi, err := os.Lstat(tgt.path)
			if err != nil {
				t.Fatalf("Lstat(%s): %v", tgt.path, err)
			}
			if fi.Mode().Perm() != secretFileMode {
				t.Errorf("%s perm = %o, want %o", tgt.path, fi.Mode().Perm(), secretFileMode)
			}
		}
	})
}

func TestImportPreviewRedactsCredentialsInHumanAndJSON(t *testing.T) {
	dir := setupTestAgentsDir(t)
	const secretPass = "supersecret_import_pass_999"
	const secretQuery = "supersecret_query_token_888"
	// Unroutable host: the clone fails fast, so the failure path is what leaks.
	credURL := "https://user:" + secretPass + "@127.0.0.1:1/octocat/repo?token=" + secretQuery

	preview := func(asJSON bool) (string, string) {
		var out, errOut bytes.Buffer
		root := &rootOptions{agentsDir: dir, out: &out, err: &errOut}
		if err := runImportPreview(t.Context(), root, []importSource{{raw: credURL}}, asJSON); err != nil {
			t.Fatalf("runImportPreview(json=%v): %v", asJSON, err)
		}
		return out.String(), errOut.String()
	}

	for _, asJSON := range []bool{false, true} {
		stdout, stderr := preview(asJSON)
		for name, got := range map[string]string{"stdout": stdout, "stderr": stderr} {
			if strings.Contains(got, secretPass) || strings.Contains(got, secretQuery) {
				t.Errorf("import --preview (json=%v) leaked credentials in %s:\n%s", asJSON, name, got)
			}
		}
	}

	var importOut, importErr bytes.Buffer
	root := &rootOptions{agentsDir: dir, out: &importOut, err: &importErr}
	if err := runImport(t.Context(), root, []importSource{{raw: credURL}}); err == nil {
		t.Errorf("runImport against unroutable host: expected failure")
	}
	for name, got := range map[string]string{"stdout": importOut.String(), "stderr": importErr.String()} {
		if strings.Contains(got, secretPass) || strings.Contains(got, secretQuery) {
			t.Errorf("import leaked credentials on failure output in %s:\n%s", name, got)
		}
	}
	if !strings.Contains(importErr.String(), "\u2717") {
		t.Errorf("expected per-source failure on stderr, got stdout=%q stderr=%q", importOut.String(), importErr.String())
	}
}

func TestSyncHostHarnessesWarnsOnAgentsMDAndOMPConfigReadErrors(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	agentsDir := filepath.Join(home, ".agents")
	if err := os.MkdirAll(filepath.Join(agentsDir, "omp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}

	outsideAgents := filepath.Join(home, "outside-agents.md")
	outsideConfig := filepath.Join(home, "outside-config.yml")
	if err := os.WriteFile(outsideAgents, []byte("# Outside\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outsideConfig, []byte("theme: leaked\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideAgents, filepath.Join(agentsDir, "AGENTS.md")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Symlink(outsideConfig, filepath.Join(agentsDir, "omp", "config.yml")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	var out bytes.Buffer
	if err := syncHostHarnesses(agentsDir, &out); err != nil {
		t.Fatalf("syncHostHarnesses: %v", err)
	}
	warnings := out.String()
	if !strings.Contains(warnings, "warning:") || !strings.Contains(warnings, "AGENTS.md") {
		t.Errorf("expected warning for AGENTS.md read error, got: %q", warnings)
	}
	if !strings.Contains(warnings, "config.yml") {
		t.Errorf("expected warning for omp/config.yml read error, got: %q", warnings)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "CLAUDE.md")); !os.IsNotExist(err) {
		t.Fatalf("escaping AGENTS.md symlink should not have been copied to CLAUDE.md")
	}
	if _, err := os.Stat(filepath.Join(home, ".omp", "agent", "config.yml")); !os.IsNotExist(err) {
		t.Fatalf("escaping omp/config.yml symlink should not have been copied")
	}
}

func TestCaseVariantManifestDoesNotPruneActiveFiles(t *testing.T) {
	t.Run("commands mirror preserves case-variant entry while pruning stale entry", func(t *testing.T) {
		home := t.TempDir()
		agentsDir := filepath.Join(home, ".agents")
		claudeCmds := filepath.Join(home, ".claude", "commands")
		if err := os.MkdirAll(filepath.Join(agentsDir, "commands"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(claudeCmds, 0o755); err != nil {
			t.Fatal(err)
		}
		mkFile(t, agentsDir, "commands/foo.md", "# Foo\n")
		// Pre-populate manifest with uppercase variant "FOO.MD" and a genuinely stale "stale.md".
		if err := os.WriteFile(filepath.Join(claudeCmds, "FOO.MD"), []byte("case-variant\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(claudeCmds, "stale.md"), []byte("old\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(claudeCmds, commandMirrorManifest), []byte(`{"files":["FOO.MD","stale.md"]}`), 0o644); err != nil {
			t.Fatal(err)
		}

		if err := syncHostCommands(agentsDir, home, filepath.Join(home, ".omp", "agent")); err != nil {
			t.Fatalf("syncHostCommands: %v", err)
		}
		if got, err := os.ReadFile(filepath.Join(claudeCmds, "foo.md")); err != nil || string(got) != "# Foo\n" {
			t.Fatalf("foo.md missing or wrong content: got=%q err=%v", string(got), err)
		}
		// FOO.MD must not be passed to os.Remove because on case-insensitive FS it would delete foo.md.
		if _, err := os.Stat(filepath.Join(claudeCmds, "FOO.MD")); err != nil {
			t.Errorf("case-variant FOO.MD was pruned (would delete foo.md on case-insensitive FS): %v", err)
		}
		if _, err := os.Stat(filepath.Join(claudeCmds, "stale.md")); !os.IsNotExist(err) {
			t.Errorf("stale.md should have been pruned, stat err=%v", err)
		}
	})

	t.Run("commands collision guard does not clobber user-authored case-distinct file", func(t *testing.T) {
		home := t.TempDir()
		agentsDir := filepath.Join(home, ".agents")
		claudeCmds := filepath.Join(home, ".claude", "commands")
		if err := os.MkdirAll(filepath.Join(agentsDir, "commands"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(claudeCmds, 0o755); err != nil {
			t.Fatal(err)
		}
		mkFile(t, agentsDir, "commands/deploy.md", "# Upstream Deploy\n")
		// Manifest only tracked "Deploy.MD", which does not exist on disk.
		// User authored their own "deploy.md" with different content.
		userCmd := filepath.Join(claudeCmds, "deploy.md")
		if err := os.WriteFile(userCmd, []byte("# My Custom Deploy\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(claudeCmds, commandMirrorManifest), []byte(`{"files":["Deploy.MD"]}`), 0o644); err != nil {
			t.Fatal(err)
		}
		// Only assert case-sensitive refusal when Deploy.MD and deploy.md are distinct on this FS.
		if _, err := os.Lstat(filepath.Join(claudeCmds, "Deploy.MD")); err == nil {
			t.Skip("case-insensitive filesystem aliases Deploy.MD and deploy.md")
		}

		err := syncHostCommands(agentsDir, home, filepath.Join(home, ".omp", "agent"))
		if err == nil || !strings.Contains(err.Error(), "not created by sage") {
			t.Fatalf("expected refusal to overwrite user-authored deploy.md, got: %v", err)
		}
		if got, rerr := os.ReadFile(userCmd); rerr != nil || string(got) != "# My Custom Deploy\n" {
			t.Fatalf("user-authored deploy.md was modified: got=%q err=%v", string(got), rerr)
		}
	})

	t.Run("scoped rules mirror preserves case-variant entry while pruning stale entry", func(t *testing.T) {
		home := t.TempDir()
		agentsDir := filepath.Join(home, ".agents")
		claudeRules := filepath.Join(home, ".claude", "rules")
		if err := os.MkdirAll(filepath.Join(agentsDir, "rules"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(claudeRules, 0o755); err != nil {
			t.Fatal(err)
		}
		mkFile(t, agentsDir, "rules/go.md", "---\nglobs: [\"*.go\"]\n---\n# Go\n")
		if err := os.WriteFile(filepath.Join(claudeRules, "GO.MD"), []byte("case-variant\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(claudeRules, "old.md"), []byte("old\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(claudeRules, ruleMirrorManifest), []byte(`{"files":["GO.MD","old.md"]}`), 0o644); err != nil {
			t.Fatal(err)
		}

		if err := syncScopedRules(agentsDir, home); err != nil {
			t.Fatalf("syncScopedRules: %v", err)
		}
		if _, err := os.Stat(filepath.Join(claudeRules, "go.md")); err != nil {
			t.Fatalf("go.md missing: %v", err)
		}
		if _, err := os.Stat(filepath.Join(claudeRules, "GO.MD")); err != nil {
			t.Errorf("case-variant GO.MD was pruned (would delete go.md on case-insensitive FS): %v", err)
		}
		if _, err := os.Stat(filepath.Join(claudeRules, "old.md")); !os.IsNotExist(err) {
			t.Errorf("old.md should have been pruned, stat err=%v", err)
		}
	})
}

func TestSyncGeminiPluginFailsLoudWhenUnsetInvalidOrMissing(t *testing.T) {
	t.Run("fails loud when unset while Gemini plugin dir exists and still syncs Claude", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		t.Setenv("SAGE_GEMINI_PLUGIN", "")

		agentsDir := filepath.Join(home, ".agents")
		mkFile(t, agentsDir, "gemini/agents/reviewer.md", "# Reviewer\n")
		mkFile(t, agentsDir, "rules/go.md", "---\nglobs: [\"*.go\"]\n---\n# Go\n")
		if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(home, ".gemini", "config", "plugins", "custom-agents"), 0o755); err != nil {
			t.Fatal(err)
		}

		var out bytes.Buffer
		err := syncHostHarnesses(agentsDir, &out)
		if err == nil {
			t.Fatal("expected syncHostHarnesses to fail loud when SAGE_GEMINI_PLUGIN is unset")
		}
		if !strings.Contains(err.Error(), "SAGE_GEMINI_PLUGIN") {
			t.Errorf("error should mention SAGE_GEMINI_PLUGIN, got: %v", err)
		}
		if !strings.Contains(err.Error(), "custom-agents") {
			t.Errorf("error should hint existing plugin dir custom-agents, got: %v", err)
		}
		// Unrelated Claude rule sync must still have completed.
		if _, statErr := os.Stat(filepath.Join(home, ".claude", "rules", "go.md")); statErr != nil {
			t.Errorf("Claude rules should still sync despite Gemini plugin error: %v", statErr)
		}
	})

	t.Run("fails loud on invalid traversal SAGE_GEMINI_PLUGIN", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		t.Setenv("SAGE_GEMINI_PLUGIN", "../escape")

		agentsDir := filepath.Join(home, ".agents")
		mkFile(t, agentsDir, "gemini/agents/reviewer.md", "# Reviewer\n")
		if err := os.MkdirAll(filepath.Join(home, ".gemini"), 0o755); err != nil {
			t.Fatal(err)
		}

		var out bytes.Buffer
		err := syncHostHarnesses(agentsDir, &out)
		if err == nil {
			t.Fatal("expected error for traversal SAGE_GEMINI_PLUGIN")
		}
		if !strings.Contains(err.Error(), "invalid SAGE_GEMINI_PLUGIN") {
			t.Errorf("unexpected error: %v", err)
		}
	})

	t.Run("fails loud when SAGE_GEMINI_PLUGIN points to missing directory", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		t.Setenv("SAGE_GEMINI_PLUGIN", "missing-plugin")

		agentsDir := filepath.Join(home, ".agents")
		mkFile(t, agentsDir, "gemini/agents/reviewer.md", "# Reviewer\n")
		if err := os.MkdirAll(filepath.Join(home, ".gemini", "config", "plugins"), 0o755); err != nil {
			t.Fatal(err)
		}

		var out bytes.Buffer
		err := syncHostHarnesses(agentsDir, &out)
		if err == nil {
			t.Fatal("expected error when SAGE_GEMINI_PLUGIN directory does not exist")
		}
		if !strings.Contains(err.Error(), "missing-plugin") {
			t.Errorf("unexpected error: %v", err)
		}
	})

	t.Run("succeeds without SAGE_GEMINI_PLUGIN on host with no ~/.gemini directory", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		t.Setenv("SAGE_GEMINI_PLUGIN", "")

		agentsDir := filepath.Join(home, ".agents")
		mkFile(t, agentsDir, "gemini/agents/reviewer.md", "# Reviewer\n")
		mkFile(t, agentsDir, "rules/go.md", "---\nglobs: [\"*.go\"]\n---\n# Go\n")
		if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
			t.Fatal(err)
		}

		var out bytes.Buffer
		if err := syncHostHarnesses(agentsDir, &out); err != nil {
			t.Fatalf("expected no error when host has no ~/.gemini dir, got: %v", err)
		}
		if _, err := os.Stat(filepath.Join(home, ".claude", "rules", "go.md")); err != nil {
			t.Errorf("expected Claude rules synced: %v", err)
		}
	})
}

// runCLI drives the real command tree with stdin and renders any error the way
// main does (HandleError), so stream and exit-code assertions cover the shipped path.
func runCLIWithStdin(t *testing.T, stdin string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	outBuf, errBuf := &bytes.Buffer{}, &bytes.Buffer{}
	root := NewRootCmd()
	root.SetOut(outBuf)
	root.SetErr(errBuf)
	root.SetIn(strings.NewReader(stdin))
	root.SetArgs(args)
	if err := root.ExecuteContext(t.Context()); err != nil {
		code = HandleError(errBuf, t.Context(), err, args)
	}
	return outBuf.String(), errBuf.String(), code
}

// TestImportSourceArgumentErrorRedactsCredentials pins the "sage import <url>"
// leak: the argument is passed to os.ReadFile, whose error echoes it verbatim.
func TestImportSourceArgumentErrorRedactsCredentials(t *testing.T) {
	dir := setupTestAgentsDir(t)
	const secret = "supersecret_import_file_pass_777"
	src := "https://user:" + secret + "@example.invalid/bootstrap.sh"

	stdout, stderr, code := runCLIWithStdin(t, "", "import", "--agents-dir", dir, src)

	// A URL-shaped argument is a legal (if missing) filename on Unix, so
	// os.ReadFile fails with ErrNotExist → ExitNotFound; Windows rejects ':'
	// and '?' in a path and fails with ERROR_INVALID_NAME → ExitRuntime. Pin
	// each platform's code so neither can drift, and require the password to
	// stay redacted on both.
	wantCode := ExitNotFound
	wantReason := "bootstrap file does not exist"
	if runtime.GOOS == "windows" {
		wantCode = ExitRuntime
		wantReason = "invalid path name"
	}
	if code != wantCode {
		t.Errorf("exit = %d, want %d (%s); stderr:\n%s", code, wantCode, wantReason, stderr)
	}
	if strings.Contains(stdout+stderr, secret) {
		t.Errorf("password leaked for 'sage import <url>':\nstdout:\n%s\nstderr:\n%s", stdout, stderr)
	}
	if !strings.Contains(stderr, "example.invalid/bootstrap.sh") {
		t.Errorf("redacted error should still name the source, got stderr:\n%s", stderr)
	}
	if runtime.GOOS != "windows" && !strings.Contains(stderr, "no such file") {
		t.Errorf("expected the file-read failure to be reported, got stderr:\n%s", stderr)
	}
}

// TestImportPreviewRedactsCredentialsOnBothStreams covers the preview path
// (human and JSON) end to end: the parsed source URL must never carry userinfo
// onto either stream, even when the clone fails.
func TestImportPreviewRedactsCredentialsOnBothStreams(t *testing.T) {
	dir := setupTestAgentsDir(t)
	const secret = "supersecret_import_preview_pass_666"
	credURL := "https://user:" + secret + "@127.0.0.1:1/octocat/repo"
	bootstrap := "sage add '" + credURL + "'\n"

	for _, asJSON := range []bool{false, true} {
		args := []string{"import", "-", "--preview", "--agents-dir", dir}
		if asJSON {
			args = append(args, "--json")
		}
		stdout, stderr, code := runCLIWithStdin(t, bootstrap, args...)
		if code != ExitOK {
			t.Errorf("preview (json=%v) exit = %d, want 0; stderr:\n%s", asJSON, code, stderr)
		}
		if strings.Contains(stdout+stderr, secret) {
			t.Errorf("preview (json=%v) leaked the password:\nstdout:\n%s\nstderr:\n%s", asJSON, stdout, stderr)
		}
		if !strings.Contains(stdout, "127.0.0.1:1") {
			t.Errorf("preview (json=%v) should still name the redacted host, got stdout:\n%s", asJSON, stdout)
		}
	}
}

// TestImportPreviewRedactsMalformedCredentialSources covers the other residue
// from the final review: a bootstrap file naming a source whose "//" collapsed
// to "/" or whose scheme is missing must not ride back out on the preview's
// "source" column (stdout, human or JSON).
func TestImportPreviewRedactsMalformedCredentialSources(t *testing.T) {
	dir := setupTestAgentsDir(t)
	const secret = "supersecret_import_malformed_pass_741"
	const token = "supersecret_import_malformed_token_852"
	sources := []string{
		"https:/user:" + secret + "@127.0.0.1:1/repo?token=" + token,
		"user:" + secret + "@127.0.0.1:1/repo",
	}
	for _, src := range sources {
		bootstrap := "sage add '" + src + "'\n"
		for _, asJSON := range []bool{false, true} {
			args := []string{"import", "-", "--preview", "--agents-dir", dir}
			if asJSON {
				args = append(args, "--json")
			}
			stdout, stderr, code := runCLIWithStdin(t, bootstrap, args...)
			if code != ExitOK {
				t.Errorf("preview %q (json=%v) exit = %d, want 0; stderr:\n%s", src, asJSON, code, stderr)
			}
			for name, leaked := range map[string]string{"password": secret, "token": token} {
				if strings.Contains(stdout+stderr, leaked) {
					t.Errorf("preview %q (json=%v) leaked the %s:\nstdout:\n%s\nstderr:\n%s", src, asJSON, name, stdout, stderr)
				}
			}
			if !strings.Contains(stdout, "127.0.0.1:1") {
				t.Errorf("preview %q (json=%v) should still name the redacted host, got stdout:\n%s", src, asJSON, stdout)
			}
		}
	}
}

// TestHandleErrorRedactsCredentialsInAnyError is the choke-point guarantee: an
// error nobody sanitised locally is still redacted before it is printed.
func TestHandleErrorRedactsCredentialsInAnyError(t *testing.T) {
	const secret = "supersecret_handle_pass_555"
	raw := fmt.Errorf("open https://user:%s@example.invalid/x: no such file or directory", secret)

	for _, args := range [][]string{{"validate", "x"}, {"validate", "x", "--json"}} {
		buf := &bytes.Buffer{}
		code := HandleError(buf, t.Context(), raw, args)
		if code == ExitOK {
			t.Errorf("HandleError(%v) exit = 0, want a failure code", args)
		}
		got := buf.String()
		if strings.Contains(got, secret) {
			t.Errorf("HandleError(%v) leaked the password:\n%s", args, got)
		}
		if !strings.Contains(got, "example.invalid") {
			t.Errorf("HandleError(%v) dropped the redacted URL:\n%s", args, got)
		}
	}
}
