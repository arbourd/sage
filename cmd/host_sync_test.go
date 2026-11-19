package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPortableLocalPathAndResolveLocalPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	codeRoot := filepath.Join(home, "code")
	skillRepo := filepath.Join(codeRoot, "go-skills")
	mkFile(t, skillRepo, "go/SKILL.md", "---\nname: go\ndescription: Go skill\n---\nbody\n")

	envCodeRoot := filepath.Join(t.TempDir(), "custom-code")
	envSkillRepo := filepath.Join(envCodeRoot, "env-skills")
	mkFile(t, envSkillRepo, "cobra/SKILL.md", "---\nname: cobra\ndescription: Cobra skill\n---\nbody\n")

	t.Run("portableLocalPath normalizes all known code roots", func(t *testing.T) {
		t.Setenv("SAGE_CODE_DIR", envCodeRoot)
		cases := []struct {
			name string
			in   string
			want string
		}{
			{name: "windows drive code root", in: `~/code\go-skills`, want: "~/code/go-skills"},
			{name: "windows forward slash", in: "~/code/go-skills/sub", want: "~/code/go-skills/sub"},
			{name: "linux share code root", in: "~/code/go-skills", want: "~/code/go-skills"},
			{name: "windows user home code root", in: `~/code\go-skills`, want: "~/code/go-skills"},
			{name: "macos user home code root", in: "~/code/go-skills", want: "~/code/go-skills"},
			{name: "root code root", in: "~/code/go-skills", want: "~/code/go-skills"},
			{name: "already portable", in: "~/code/go-skills", want: "~/code/go-skills"},
			{name: "current home code root", in: skillRepo, want: "~/code/go-skills"},
			{name: "SAGE_CODE_DIR root", in: envSkillRepo, want: "~/code/env-skills"},
			{name: "outside code roots unchanged", in: "/tmp/other-dir/skill", want: "/tmp/other-dir/skill"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if got := portableLocalPath(tc.in); got != tc.want {
					t.Errorf("portableLocalPath(%q) = %q, want %q", tc.in, got, tc.want)
				}
			})
		}
	})

	t.Run("resolveLocalPath resolves cross-host prefixes to existing candidate root", func(t *testing.T) {
		t.Setenv("SAGE_CODE_DIR", "")
		cases := []struct {
			name string
			raw  string
			want string
		}{
			{name: "portable tilde path", raw: "~/code/go-skills", want: skillRepo},
			{name: "windows D drive path on any host", raw: `~/code\go-skills`, want: skillRepo},
			{name: "linux ~/code path on any host", raw: "~/code/go-skills", want: skillRepo},
			{name: "factory ~/code path on any host", raw: "~/code/go-skills", want: skillRepo},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got, err := resolveLocalPath(tc.raw)
				if err != nil {
					t.Fatalf("resolveLocalPath(%q) unexpected error: %v", tc.raw, err)
				}
				if !samePath(got, tc.want) {
					t.Errorf("resolveLocalPath(%q) = %q, want %q", tc.raw, got, tc.want)
				}
			})
		}
	})

	t.Run("resolveLocalPath prefers SAGE_CODE_DIR when set", func(t *testing.T) {
		t.Setenv("SAGE_CODE_DIR", envCodeRoot)
		for _, raw := range []string{
			"~/code/env-skills",
			"$SAGE_CODE_DIR/env-skills",
			"${SAGE_CODE_DIR}/env-skills",
			`~/code\env-skills`,
			"~/code/env-skills",
		} {
			got, err := resolveLocalPath(raw)
			if err != nil {
				t.Fatalf("resolveLocalPath(%q) error: %v", raw, err)
			}
			if !samePath(got, envSkillRepo) {
				t.Errorf("resolveLocalPath(%q) = %q, want %q", raw, got, envSkillRepo)
			}
		}
	})

	t.Run("sameResource treats cross-host local_path spellings as identical", func(t *testing.T) {
		a := Resource{Name: "go", LocalPath: `~/code\go-skills`, Path: "go"}
		b := Resource{Name: "go", LocalPath: "~/code/go-skills", Path: "go"}
		c := Resource{Name: "go", LocalPath: "~/code/go-skills", Path: "go"}
		if !sameResource(a, b) || !sameResource(b, c) {
			t.Errorf("expected sameResource to match portable equivalents: a=%+v b=%+v c=%+v", a, b, c)
		}
	})

	t.Run("sage add stores portable ~/code/<rel> in sage.yaml", func(t *testing.T) {
		t.Setenv("SAGE_CODE_DIR", "")
		agents := setupTestAgentsDir(t)
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		agentsDir = agents
		withAddFlags(t, false, "", "", "")

		var runErr error
		_ = captureStdout(t, func() {
			runErr = addCmd.RunE(addCmd, []string{skillRepo})
		})
		if runErr != nil {
			t.Fatalf("addCmd failed: %v", runErr)
		}

		cfg, err := LoadConfig(agents)
		if err != nil {
			t.Fatalf("LoadConfig: %v", err)
		}
		if len(cfg.Skills) != 1 {
			t.Fatalf("len(cfg.Skills) = %d, want 1", len(cfg.Skills))
		}
		if cfg.Skills[0].LocalPath != "~/code/go-skills" {
			t.Errorf("saved LocalPath = %q, want %q", cfg.Skills[0].LocalPath, "~/code/go-skills")
		}
	})
}

func TestInvertedSymlinkRepairAndHostHarnessSync(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("SAGE_HOSTNAME", "factory")

	prevAgentsDir := agentsDir
	agentsDir = filepath.Join(home, ".agents")
	t.Cleanup(func() { agentsDir = prevAgentsDir })

	// Create local skill in ~/code/test-skills
	skillRepo := filepath.Join(home, "code", "test-skills")
	mkFile(t, skillRepo, "alpha/SKILL.md", "---\nname: alpha\ndescription: alpha skill\n---\nalpha body\n")

	// Set up ~/.omp/agent/skills with an existing file that must NOT be deleted when
	// repairing inverted symlinks on ~/.agents/skills and ~/.gemini/config/skills.
	ompAgentDir := filepath.Join(home, ".omp", "agent")
	ompSkillsDir := filepath.Join(ompAgentDir, "skills")
	mkFile(t, ompSkillsDir, "preserved-skill/SKILL.md", "---\nname: preserved-skill\ndescription: preserved\n---\npreserved\n")

	if err := os.MkdirAll(agentsDir, 0755); err != nil {
		t.Fatal(err)
	}
	geminiConfigDir := filepath.Join(home, ".gemini", "config")
	if err := os.MkdirAll(geminiConfigDir, 0755); err != nil {
		t.Fatal(err)
	}
	claudeDir := filepath.Join(home, ".claude")
	if err := os.MkdirAll(claudeDir, 0755); err != nil {
		t.Fatal(err)
	}
	codexDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codexDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create inverted symlinks: ~/.agents/skills -> ~/.omp/agent/skills and ~/.gemini/config/skills -> ~/.omp/agent/skills
	agentsSkills := filepath.Join(agentsDir, "skills")
	geminiSkills := filepath.Join(geminiConfigDir, "skills")
	if err := createLink(ompSkillsDir, agentsSkills); err != nil {
		t.Skipf("symlinks/junctions not supported: %v", err)
	}
	if err := createLink(ompSkillsDir, geminiSkills); err != nil {
		t.Skipf("symlinks/junctions not supported: %v", err)
	}

	// Populate ~/.agents with AGENTS.md, omp configs/agents, claude agents, and mcp/factory.json
	wantInstructions := "# Global Instructions\nBe concise.\n"
	mkFile(t, agentsDir, "AGENTS.md", wantInstructions)
	mkFile(t, agentsDir, "omp/agents/pm.md", "# PM Agent\n")
	mkFile(t, agentsDir, "omp/config.yml", "theme: dark\n")
	mkFile(t, agentsDir, "omp/models.yml", "providers:\n  provider:\n    apiKey: \"${SAGE_PROVIDER_API_KEY}\"\n")
	mkFile(t, agentsDir, "claude/agents/reviewer.md", "# Reviewer Agent\n")
	mkFile(t, agentsDir, "mcp/factory.json", `{"mcpServers":{"codegraph":{"command":"/usr/bin/codegraph","args":["serve","--mcp"]}}}`)

	// Pre-populate ~/.omp/agent/models.yml with a concrete sk-... secret to verify preservation
	mkFile(t, ompAgentDir, "models.yml", "providers:\n  provider:\n    apiKey: \"sk-existing_secret_key_999\"\n")

	// Save manifest with a cross-host Windows LocalPath (`~/code\test-skills`)
	cfg := &Config{
		SchemaVersion: CurrentSchemaVersion,
		Skills: []Resource{
			{Name: "alpha", LocalPath: `~/code\test-skills`, Path: "alpha"},
		},
	}
	if err := cfg.Save(agentsDir); err != nil {
		t.Fatal(err)
	}

	t.Setenv("SAGE_PROVIDER_API_KEY", "")
	var syncErr error
	_ = captureStdout(t, func() {
		syncErr = syncCmd.RunE(syncCmd, nil)
	})
	if syncErr != nil {
		t.Fatalf("syncCmd failed: %v", syncErr)
	}

	// 1. Verify ~/.agents/skills and ~/.gemini/config/skills are now real directories
	for _, dir := range []string{agentsSkills, geminiSkills} {
		fi, err := os.Lstat(dir)
		if err != nil {
			t.Fatalf("Lstat(%s): %v", dir, err)
		}
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			t.Errorf("expected %s to be repaired into a real directory, got mode %v", dir, fi.Mode())
		}
	}

	// Verify preserved-skill was not destroyed during symlink removal and was migrated
	if _, err := os.Stat(filepath.Join(agentsSkills, "preserved-skill", "SKILL.md")); err != nil {
		t.Errorf("expected preserved-skill to survive in %s: %v", agentsSkills, err)
	}

	// Verify ~/.omp/agent/skills now links to ~/.agents/skills
	ompSkillsFi, err := os.Lstat(ompSkillsDir)
	if err != nil {
		t.Fatalf("Lstat(%s): %v", ompSkillsDir, err)
	}
	if ompSkillsFi.Mode()&os.ModeSymlink == 0 && ompSkillsFi.IsDir() {
		t.Errorf("expected %s to be a symlink/junction to %s", ompSkillsDir, agentsSkills)
	}
	if _, err := os.Stat(filepath.Join(ompSkillsDir, "alpha", "SKILL.md")); err != nil {
		t.Errorf("expected skill alpha to be reachable via ~/.omp/agent/skills: %v", err)
	}

	// 2. Verify AGENTS.md propagated to RULES.md, GEMINI.md, CLAUDE.md, and Codex's AGENTS.md
	for _, dst := range []string{
		filepath.Join(ompAgentDir, "RULES.md"),
		filepath.Join(home, ".gemini", "GEMINI.md"),
		filepath.Join(claudeDir, "CLAUDE.md"),
		filepath.Join(codexDir, "AGENTS.md"),
	} {
		got, err := os.ReadFile(dst)
		if err != nil {
			t.Fatalf("reading synced %s: %v", dst, err)
		}
		if string(got) != wantInstructions {
			t.Errorf("%s = %q, want %q", dst, string(got), wantInstructions)
		}
	}

	// 3. Verify OMP agents, config.yml, and models.yml secret preservation
	if got, err := os.ReadFile(filepath.Join(ompAgentDir, "agents", "pm.md")); err != nil || string(got) != "# PM Agent\n" {
		t.Errorf("omp/agents/pm.md = %q (err=%v)", string(got), err)
	}
	if got, err := os.ReadFile(filepath.Join(ompAgentDir, "config.yml")); err != nil || string(got) != "theme: dark\n" {
		t.Errorf("omp/config.yml = %q (err=%v)", string(got), err)
	}
	modelsGot, err := os.ReadFile(filepath.Join(ompAgentDir, "models.yml"))
	if err != nil {
		t.Fatalf("reading models.yml: %v", err)
	}
	if !strings.Contains(string(modelsGot), "sk-existing_secret_key_999") {
		t.Errorf("models.yml did not preserve existing sk- key:\n%s", string(modelsGot))
	}
	if strings.Contains(string(modelsGot), "${SAGE_PROVIDER_API_KEY}") {
		t.Errorf("models.yml still contains placeholder:\n%s", string(modelsGot))
	}

	// Verify SAGE_PROVIDER_API_KEY env var substitution as well
	t.Setenv("SAGE_PROVIDER_API_KEY", "sk-env_override_key_777")
	if err := syncOMPModelsYML(filepath.Join(agentsDir, "omp", "models.yml"), filepath.Join(ompAgentDir, "models.yml")); err != nil {
		t.Fatalf("syncOMPModelsYML with env: %v", err)
	}
	modelsEnvGot, err := os.ReadFile(filepath.Join(ompAgentDir, "models.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(modelsEnvGot), "sk-env_override_key_777") {
		t.Errorf("models.yml did not apply SAGE_PROVIDER_API_KEY env var:\n%s", string(modelsEnvGot))
	}

	// 4. Verify Claude agents synced
	if got, err := os.ReadFile(filepath.Join(claudeDir, "agents", "reviewer.md")); err != nil || string(got) != "# Reviewer Agent\n" {
		t.Errorf("claude/agents/reviewer.md = %q (err=%v)", string(got), err)
	}

	// 5. Verify Host MCP Config synced to ~/.gemini/config/mcp_config.json and ~/.omp/agent/mcp.json
	for _, mcpDst := range []string{
		filepath.Join(geminiConfigDir, "mcp_config.json"),
		filepath.Join(ompAgentDir, "mcp.json"),
	} {
		raw, err := os.ReadFile(mcpDst)
		if err != nil {
			t.Fatalf("reading %s: %v", mcpDst, err)
		}
		var parsed map[string]any
		if err := json.Unmarshal(raw, &parsed); err != nil {
			t.Fatalf("unmarshaling %s: %v", mcpDst, err)
		}
		servers, ok := parsed["mcpServers"].(map[string]any)
		if !ok || servers["codegraph"] == nil {
			t.Errorf("%s missing mcpServers.codegraph: %+v", mcpDst, parsed)
		}
	}
}

func TestSyncHostCommandsMirrorsAndPrunes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	agentsDir := filepath.Join(home, ".agents")
	ompAgentDir := filepath.Join(home, ".omp", "agent")
	claudeDir := filepath.Join(home, ".claude")
	codexDir := filepath.Join(home, ".codex")
	for _, dir := range []string{agentsDir, ompAgentDir, claudeDir, codexDir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}

	mkFile(t, agentsDir, "commands/sage-profile.md", "---\ndescription: switch profile\n---\nrun sage profile use $ARGUMENTS\n")
	mkFile(t, agentsDir, "commands/second.md", "---\ndescription: second\n---\nbody\n")

	if err := syncHostCommands(agentsDir, home, ompAgentDir); err != nil {
		t.Fatalf("syncHostCommands: %v", err)
	}

	wantDirs := []string{
		filepath.Join(ompAgentDir, "commands"),
		filepath.Join(claudeDir, "commands"),
		filepath.Join(codexDir, "commands"),
	}
	for _, dir := range wantDirs {
		for _, name := range []string{"sage-profile.md", "second.md"} {
			got, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatalf("%s/%s not mirrored: %v", dir, name, err)
			}
			if !strings.Contains(string(got), "description:") {
				t.Errorf("%s/%s content not copied verbatim: %q", dir, name, got)
			}
		}
		if _, err := os.Stat(filepath.Join(dir, commandMirrorManifest)); err != nil {
			t.Errorf("%s missing manifest: %v", dir, err)
		}
	}

	// A command deleted upstream is pruned from the harness mirrors.
	if err := os.Remove(filepath.Join(agentsDir, "commands", "second.md")); err != nil {
		t.Fatal(err)
	}
	if err := syncHostCommands(agentsDir, home, ompAgentDir); err != nil {
		t.Fatalf("second syncHostCommands: %v", err)
	}
	for _, dir := range wantDirs {
		if _, err := os.Stat(filepath.Join(dir, "second.md")); !os.IsNotExist(err) {
			t.Errorf("%s/second.md should be pruned, stat err = %v", dir, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "sage-profile.md")); err != nil {
			t.Errorf("%s/sage-profile.md should survive: %v", dir, err)
		}
	}

	// A hand-authored command of the same name is never overwritten.
	handAuthored := filepath.Join(claudeDir, "commands", "second.md")
	if err := os.MkdirAll(filepath.Dir(handAuthored), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(handAuthored, []byte("mine\n"), 0644); err != nil {
		t.Fatal(err)
	}
	mkFile(t, agentsDir, "commands/second.md", "---\ndescription: second\n---\nbody\n")
	err := syncHostCommands(agentsDir, home, ompAgentDir)
	if err == nil {
		t.Fatalf("expected a refusal to overwrite %s", handAuthored)
	}
	if !strings.Contains(err.Error(), "not created by sage") {
		t.Errorf("unexpected error: %v", err)
	}
	if got, _ := os.ReadFile(handAuthored); string(got) != "mine\n" {
		t.Errorf("hand-authored command was modified: %q", got)
	}

	// No source directory is a no-op, not an error.
	if err := os.RemoveAll(filepath.Join(agentsDir, "commands")); err != nil {
		t.Fatal(err)
	}
	if err := syncHostCommands(agentsDir, home, ompAgentDir); err != nil {
		t.Fatalf("syncHostCommands with no source dir: %v", err)
	}
}
