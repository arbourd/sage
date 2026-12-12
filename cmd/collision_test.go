package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAddRejectsNameAlreadyTakenByAnotherKind tests:
// `sage add` with a name already taken by another kind fails and mutates nothing
// (assert the manifest on disk is unchanged).
func TestAddRejectsNameAlreadyTakenByAnotherKind(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)

	initialManifest := "schema_version: 1\nskills:\n  - name: my-tool\n    repo: https://example.com/org/my-tool\n"
	manifestPath := filepath.Join(agentsDir, "sage.yaml")
	if err := os.WriteFile(manifestPath, []byte(initialManifest), 0644); err != nil {
		t.Fatal(err)
	}

	srcDir := t.TempDir()
	agentDir := filepath.Join(srcDir, "my-tool")
	mkFile(t, agentDir, "agent.md", "agent content")

	_, _, err := runCLI(t, "add", agentDir)
	if err == nil {
		t.Fatal("expected error adding agent with name colliding with existing skill, got nil")
	}

	if !strings.Contains(err.Error(), "my-tool") {
		t.Errorf("error %q should mention colliding name 'my-tool'", err.Error())
	}
	if !strings.Contains(err.Error(), "skill") {
		t.Errorf("error %q should mention existing kind 'skill'", err.Error())
	}

	// Assert manifest on disk is completely unchanged.
	currentManifest, rerr := os.ReadFile(manifestPath)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if string(currentManifest) != initialManifest {
		t.Errorf("manifest was mutated on failure:\ngot:\n%s\nwant:\n%s", string(currentManifest), initialManifest)
	}

	// Assert destination on disk was not created.
	dest := filepath.Join(agentsDir, "agents", "my-tool")
	if _, serr := os.Stat(dest); !os.IsNotExist(serr) {
		t.Errorf("destination %s was created despite collision", dest)
	}
}

// TestDesignVsDesignCollisionNamingBoth tests:
// `Design` vs `design` (same kind and different kind) is rejected as a collision,
// with both names in the error.
func TestDesignVsDesignCollisionNamingBoth(t *testing.T) {
	t.Run("Config.Validate same kind", func(t *testing.T) {
		cfg := &Config{
			Skills: []Resource{
				{Name: "design", Repo: "https://example.com/repo1"},
				{Name: "Design", Repo: "https://example.com/repo2"},
			},
		}
		err := cfg.Validate()
		if err == nil {
			t.Fatal("expected error for same kind Design vs design in Validate(), got nil")
		}
		if !strings.Contains(err.Error(), "design") || !strings.Contains(err.Error(), "Design") {
			t.Errorf("error %q should name both 'design' and 'Design'", err.Error())
		}
	})

	t.Run("Config.Validate different kind", func(t *testing.T) {
		cfg := &Config{
			Skills: []Resource{
				{Name: "design", Repo: "https://example.com/repo1"},
			},
			Agents: []Resource{
				{Name: "Design", Repo: "https://example.com/repo2"},
			},
		}
		// Cross-kind names live in different directories, so a pre-existing
		// manifest must keep loading; the collision is rejected at add time.
		if err := cfg.Validate(); err != nil {
			t.Fatalf("Validate() must not reject a cross-kind collision, got: %v", err)
		}
		if err := cfg.AddTask(Resource{Name: "DESIGN"}); err == nil {
			t.Fatal("expected AddTask to reject a cross-kind collision")
		}
	})

	t.Run("AddSkill same kind collision", func(t *testing.T) {
		cfg := &Config{}
		if err := cfg.AddSkill(Resource{Name: "design"}); err != nil {
			t.Fatal(err)
		}
		err := cfg.AddSkill(Resource{Name: "Design"})
		if err == nil {
			t.Fatal("expected error adding Design when design exists in same kind, got nil")
		}
		if !strings.Contains(err.Error(), "design") || !strings.Contains(err.Error(), "Design") {
			t.Errorf("error %q should name both 'design' and 'Design'", err.Error())
		}
	})

	t.Run("AddAgent different kind collision", func(t *testing.T) {
		cfg := &Config{}
		if err := cfg.AddSkill(Resource{Name: "design"}); err != nil {
			t.Fatal(err)
		}
		err := cfg.AddAgent(Resource{Name: "Design"})
		if err == nil {
			t.Fatal("expected error adding agent Design when skill design exists, got nil")
		}
		if !strings.Contains(err.Error(), "design") || !strings.Contains(err.Error(), "Design") {
			t.Errorf("error %q should name both 'design' and 'Design'", err.Error())
		}
	})

	t.Run("validateBatch same kind collision", func(t *testing.T) {
		batch := []batchItem{
			{Kind: KindSkill, Resource: Resource{Name: "design"}},
			{Kind: KindSkill, Resource: Resource{Name: "Design"}},
		}
		err := validateBatch(nil, batch)
		if err == nil {
			t.Fatal("expected error for batch with same kind Design vs design, got nil")
		}
		if !strings.Contains(err.Error(), "design") || !strings.Contains(err.Error(), "Design") {
			t.Errorf("error %q should name both 'design' and 'Design'", err.Error())
		}
	})

	t.Run("validateBatch different kind collision", func(t *testing.T) {
		batch := []batchItem{
			{Kind: KindSkill, Resource: Resource{Name: "design"}},
			{Kind: KindAgent, Resource: Resource{Name: "Design"}},
		}
		err := validateBatch(nil, batch)
		if err == nil {
			t.Fatal("expected error for batch with different kind Design vs design, got nil")
		}
		if !strings.Contains(err.Error(), "design") || !strings.Contains(err.Error(), "Design") {
			t.Errorf("error %q should name both 'design' and 'Design'", err.Error())
		}
	})
}

// TestBatchCollisionRejectsBeforeEitherIsWritten tests:
// Two entries in one batch resolving to the same name are rejected before
// either is written (assert neither destination exists).
func TestBatchCollisionRejectsBeforeEitherIsWritten(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)

	manifestPath := filepath.Join(agentsDir, "sage.yaml")
	initialContent := "schema_version: 1\n"
	if err := os.WriteFile(manifestPath, []byte(initialContent), 0644); err != nil {
		t.Fatal(err)
	}

	srcDir := t.TempDir()
	mkFile(t, srcDir, "skills/common/SKILL.md", "skill content")
	mkFile(t, srcDir, "agents/common/agent.md", "agent content")

	_, _, err := runCLI(t, "add", srcDir)
	if err == nil {
		t.Fatal("expected error adding batch with colliding names, got nil")
	}

	if !strings.Contains(err.Error(), "common") {
		t.Errorf("error %q should mention colliding name 'common'", err.Error())
	}

	// Assert neither destination was created on disk.
	skillDest := filepath.Join(agentsDir, "skills", "common")
	if _, serr := os.Stat(skillDest); !os.IsNotExist(serr) {
		t.Errorf("skill destination %s was created despite batch collision", skillDest)
	}
	agentDest := filepath.Join(agentsDir, "agents", "common")
	if _, serr := os.Stat(agentDest); !os.IsNotExist(serr) {
		t.Errorf("agent destination %s was created despite batch collision", agentDest)
	}

	// Assert manifest on disk is completely unchanged.
	content, rerr := os.ReadFile(manifestPath)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if string(content) != initialContent {
		t.Errorf("manifest was mutated:\ngot:\n%s\nwant:\n%s", string(content), initialContent)
	}
}

// TestReaddIdenticalResourceSucceeds tests:
// Re-adding the identical resource still succeeds.
func TestReaddIdenticalResourceSucceeds(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)

	srcDir := t.TempDir()
	skillDir := filepath.Join(srcDir, "my-skill")
	mkFile(t, skillDir, "SKILL.md", "---\nname: my-skill\n---\nversion 1")

	// First add
	if _, _, err := runCLI(t, "add", skillDir); err != nil {
		t.Fatalf("first add failed: %v", err)
	}

	cfg, err := LoadConfig(agentsDir)
	if err != nil {
		t.Fatalf("LoadConfig after first add: %v", err)
	}
	if len(cfg.Skills) != 1 || cfg.Skills[0].Name != "my-skill" {
		t.Fatalf("expected 1 skill 'my-skill', got: %+v", cfg.Skills)
	}

	// Update source content
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: my-skill\n---\nversion 2"), 0644); err != nil {
		t.Fatal(err)
	}

	// Re-add identical resource
	if _, _, err := runCLI(t, "add", skillDir); err != nil {
		t.Fatalf("re-add identical resource failed: %v", err)
	}

	cfgAfter, err := LoadConfig(agentsDir)
	if err != nil {
		t.Fatalf("LoadConfig after re-add: %v", err)
	}
	if len(cfgAfter.Skills) != 1 || cfgAfter.Skills[0].Name != "my-skill" {
		t.Fatalf("expected 1 skill 'my-skill' after re-add, got: %+v", cfgAfter.Skills)
	}
}

// TestAddAllKindsBatchCollisionRejectsBeforeEitherIsWritten tests:
// In addAllKinds (remote repo scanning), two entries resolving to the same name
// are rejected before either is written or manifest mutated.
func TestAddAllKindsBatchCollisionRejectsBeforeEitherIsWritten(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)

	manifestPath := filepath.Join(agentsDir, "sage.yaml")
	initialContent := "schema_version: 1\n"
	if err := os.WriteFile(manifestPath, []byte(initialContent), 0644); err != nil {
		t.Fatal(err)
	}

	tmpDir := t.TempDir()
	mkFile(t, tmpDir, "skills/common/SKILL.md", "skill content")
	mkFile(t, tmpDir, "agents/common/agent.md", "agent content")

	cfg, err := LoadConfig(agentsDir)
	if err != nil {
		t.Fatal(err)
	}

	opts := &addOptions{root: &rootOptions{agentsDir: agentsDir, quiet: true}}
	err = opts.addAllKinds(t.Context(), cfg, "https://example.com/repo", "main", tmpDir)
	if err == nil {
		t.Fatal("expected error from addAllKinds with colliding entries, got nil")
	}

	if !strings.Contains(err.Error(), "common") {
		t.Errorf("error %q should mention colliding name 'common'", err.Error())
	}

	// Assert neither destination was created on disk.
	skillDest := filepath.Join(agentsDir, "skills", "common")
	if _, serr := os.Stat(skillDest); !os.IsNotExist(serr) {
		t.Errorf("skill destination %s was created despite batch collision", skillDest)
	}
	agentDest := filepath.Join(agentsDir, "agents", "common")
	if _, serr := os.Stat(agentDest); !os.IsNotExist(serr) {
		t.Errorf("agent destination %s was created despite batch collision", agentDest)
	}

	// Assert manifest on disk is completely unchanged.
	content, rerr := os.ReadFile(manifestPath)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if string(content) != initialContent {
		t.Errorf("manifest was mutated:\ngot:\n%s\nwant:\n%s", string(content), initialContent)
	}
}

// TestSyncLocalRescanCollidingEntriesRejectedBeforeMutation tests:
// When sage sync performs a local re-scan, if new entries in the directory
// collide with each other, they are rejected before either is written.
func TestSyncLocalRescanCollidingEntriesRejectedBeforeMutation(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)

	srcDir := t.TempDir()
	mkFile(t, srcDir, "skills/first/SKILL.md", "first skill")

	cfg := &Config{
		Skills: []Resource{
			{Name: "first", LocalPath: srcDir, Path: "skills/first"},
		},
	}
	if err := cfg.Save(agentsDir); err != nil {
		t.Fatal(err)
	}

	// Now add two new colliding resources to srcDir
	mkFile(t, srcDir, "skills/dup/SKILL.md", "dup skill")
	mkFile(t, srcDir, "agents/dup/agent.md", "dup agent")

	_, _, err := runCLI(t, "sync")
	if err == nil {
		t.Fatal("expected sync to report failure due to colliding resources, got nil")
	}

	// Neither colliding resource should have been installed
	skillDest := filepath.Join(agentsDir, "skills", "dup")
	if _, serr := os.Stat(skillDest); !os.IsNotExist(serr) {
		t.Errorf("skill destination %s was created despite collision", skillDest)
	}
	agentDest := filepath.Join(agentsDir, "agents", "dup")
	if _, serr := os.Stat(agentDest); !os.IsNotExist(serr) {
		t.Errorf("agent destination %s was created despite collision", agentDest)
	}

	cfgAfter, err := LoadConfig(agentsDir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	for _, s := range cfgAfter.Skills {
		if s.Name == "dup" {
			t.Error("colliding skill 'dup' was added to manifest")
		}
	}
	for _, a := range cfgAfter.Agents {
		if a.Name == "dup" {
			t.Error("colliding agent 'dup' was added to manifest")
		}
	}
}

// TestLoadConfigForRemovePreservedWithCollidingNames tests:
// Preserve the LoadConfigForRemove/SaveForRemove escape hatch for invalid names.
func TestLoadConfigForRemovePreservedWithCollidingNames(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)

	collidingManifest := `schema_version: 1
skills:
  - name: design
    repo: https://example.com/repo1
  - name: Design
    repo: https://example.com/repo2
`
	manifestPath := filepath.Join(agentsDir, "sage.yaml")
	if err := os.WriteFile(manifestPath, []byte(collidingManifest), 0644); err != nil {
		t.Fatal(err)
	}

	// LoadConfig must fail due to the same-kind collision
	if _, err := LoadConfig(agentsDir); err == nil {
		t.Fatal("expected LoadConfig to fail on colliding manifest, got nil")
	}

	// LoadConfigForRemove must succeed (escape hatch)
	cfg, err := LoadConfigForRemove(agentsDir)
	if err != nil {
		t.Fatalf("LoadConfigForRemove failed: %v", err)
	}

	// Remove the colliding skill
	stored, ok := cfg.RemoveSkill("Design")
	if !ok || stored != "Design" {
		t.Fatalf("RemoveSkill failed: got (%q, %v)", stored, ok)
	}

	// SaveForRemove must succeed
	if err := cfg.SaveForRemove(agentsDir); err != nil {
		t.Fatalf("SaveForRemove failed: %v", err)
	}

	// Now LoadConfig must succeed because only 'design' remains
	cfgAfter, err := LoadConfig(agentsDir)
	if err != nil {
		t.Fatalf("LoadConfig after cleanup failed: %v", err)
	}
	if len(cfgAfter.Skills) != 1 || cfgAfter.Skills[0].Name != "design" {
		t.Errorf("expected 1 skill 'design', got: %+v", cfgAfter.Skills)
	}
	if len(cfgAfter.Agents) != 0 {
		t.Errorf("expected 0 agents, got: %+v", cfgAfter.Agents)
	}
}

// TestCommandNameCollisionsRejectedAcrossAdds covers commands, which have no
// CLI removal path: a same-kind collision must still be rejected so a second
// add cannot silently overwrite the first on a case-insensitive filesystem,
// while a cross-kind collision involving a command stays permitted.
func TestCommandNameCollisionsRejectedAcrossAdds(t *testing.T) {
	cfg := &Config{}
	if err := cfg.AddCommand(Resource{Name: "design", Repo: "https://example.com/a"}); err != nil {
		t.Fatalf("AddCommand failed: %v", err)
	}

	if err := cfg.AddCommand(Resource{Name: "Design", Repo: "https://example.com/b"}); err == nil {
		t.Fatal("expected a same-kind command collision to be rejected")
	}

	// A skill may reuse a command's name: commands cannot be removed via the CLI.
	if err := cfg.AddSkill(Resource{Name: "design", Repo: "https://example.com/c"}); err != nil {
		t.Fatalf("cross-kind collision with a command should be allowed, got: %v", err)
	}
}

// TestSameNameDifferentSourceRejected covers two distinct resources reusing one
// name: the second must not silently overwrite the first.
func TestSameNameDifferentSourceRejected(t *testing.T) {
	cfg := &Config{}
	if err := cfg.AddSkill(Resource{Name: "foo", LocalPath: "/src/a", Path: "foo"}); err != nil {
		t.Fatalf("first add failed: %v", err)
	}

	err := cfg.AddSkill(Resource{Name: "foo", LocalPath: "/src/b", Path: "foo"})
	if err == nil {
		t.Fatal("expected a different source reusing the same name to be rejected")
	}
	if !strings.Contains(err.Error(), filepath.Join("/src/a", "foo")) {
		t.Errorf("error %q should name the existing source", err.Error())
	}

	// The stored entry must be unchanged.
	if len(cfg.Skills) != 1 || cfg.Skills[0].LocalPath != "/src/a" {
		t.Fatalf("manifest entry was overwritten: %+v", cfg.Skills)
	}

	// Re-adding the identical source still succeeds.
	if err := cfg.AddSkill(Resource{Name: "foo", LocalPath: "/src/a", Path: "foo"}); err != nil {
		t.Fatalf("identical re-add should succeed, got: %v", err)
	}

	// Changing the ref of the same source is an update, not a collision.
	if err := cfg.AddSkill(Resource{Name: "bar", Repo: "https://example.com/r", Path: "bar"}); err != nil {
		t.Fatalf("add failed: %v", err)
	}
	if err := cfg.AddSkill(Resource{Name: "bar", Repo: "https://example.com/r", Path: "bar", Ref: "v2"}); err != nil {
		t.Fatalf("changing the ref of the same source should succeed, got: %v", err)
	}
	if cfg.Skills[len(cfg.Skills)-1].Ref != "v2" {
		t.Errorf("expected the ref update to be applied, got %+v", cfg.Skills)
	}
}

// TestIdenticalReaddWithCrossKindNameSucceeds covers re-adding an unchanged
// resource while an unrelated kind happens to share its name: an unchanged entry
// introduces no collision and must not abort the add.
func TestIdenticalReaddWithCrossKindNameSucceeds(t *testing.T) {
	existingSkill := Resource{Name: "foo", LocalPath: "/src", Path: "skills/foo"}
	cfg := &Config{
		Skills: []Resource{existingSkill},
		Agents: []Resource{{Name: "foo", Repo: "https://example.com/a"}},
	}

	// Re-adding the identical skill must succeed even though an agent shares the
	// name: an unchanged entry introduces no collision.
	if err := cfg.AddSkill(existingSkill); err != nil {
		t.Fatalf("identical re-add should succeed, got: %v", err)
	}

	// A different source under the same name still collides.
	if err := cfg.AddSkill(Resource{Name: "foo", LocalPath: "/other", Path: "skills/foo"}); err == nil {
		t.Fatal("expected a different source reusing the name to be rejected")
	}
}

// TestBatchAllowsCommandCrossKindCollision ensures the batch checks match
// checkCollision: a command and a skill sharing a name are permitted.
func TestBatchAllowsCommandCrossKindCollision(t *testing.T) {
	batch := []batchItem{
		{Kind: KindCommand, Resource: Resource{Name: "foo"}},
		{Kind: KindSkill, Resource: Resource{Name: "foo"}},
	}
	if err := validateBatch(nil, batch); err != nil {
		t.Fatalf("validateBatch rejected a command/skill name pair: %v", err)
	}
	accepted, errs := partitionBatch(nil, batch)
	if len(errs) != 0 {
		t.Fatalf("partitionBatch rejected a command/skill name pair: %v", errs)
	}
	if len(accepted) != 2 {
		t.Fatalf("expected both batch items accepted, got %d", len(accepted))
	}
}

// TestRepoCanonicalizationTreatsFormsAsSameSource covers the same repository
// expressed as a shorthand versus a full URL with a .git suffix.
func TestRepoCanonicalizationTreatsFormsAsSameSource(t *testing.T) {
	cfg := &Config{}
	if err := cfg.AddSkill(Resource{Name: "foo", Repo: "https://github.com/owner/repo", Path: "foo"}); err != nil {
		t.Fatalf("add failed: %v", err)
	}
	if err := cfg.AddSkill(Resource{Name: "foo", Repo: "https://github.com/owner/repo.git", Path: "foo"}); err != nil {
		t.Fatalf("same repo expressed as a .git URL should be an update, got: %v", err)
	}
	if len(cfg.Skills) != 1 {
		t.Fatalf("expected a single entry, got %+v", cfg.Skills)
	}
}

// TestPartitionBatchKeepsUnrelatedItems covers the behavior partitionBatch was
// introduced for: both sides of a within-batch collision are rejected while an
// unrelated item still proceeds.
func TestPartitionBatchKeepsUnrelatedItems(t *testing.T) {
	accepted, errs := partitionBatch(nil, []batchItem{
		{Kind: KindSkill, Resource: Resource{Name: "dup"}},
		{Kind: KindAgent, Resource: Resource{Name: "dup"}},
		{Kind: KindSkill, Resource: Resource{Name: "unrelated"}},
	})
	if len(errs) != 2 {
		t.Fatalf("expected both colliding items rejected, got %d errors: %v", len(errs), errs)
	}
	if len(accepted) != 1 || accepted[0].Resource.Name != "unrelated" {
		t.Fatalf("expected only 'unrelated' to proceed, got %+v", accepted)
	}
}
