package cmd

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func setupTestAgentsDir(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	prevAgentsDir := agentsDir
	dir := filepath.Join(home, ".agents")
	agentsDir = dir
	t.Cleanup(func() { agentsDir = prevAgentsDir })

	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSaveAtomic_FailedWriteLeavesPreviousManifestUntouched(t *testing.T) {
	dir := setupTestAgentsDir(t)
	manifestPath := filepath.Join(dir, "sage.yaml")

	// 1. Write an initial valid manifest.
	cfg1 := &Config{
		SchemaVersion: CurrentSchemaVersion,
		Skills: []Resource{
			{Name: "initial-skill", Repo: "https://example.com/repo", Path: "."},
		},
	}
	if err := cfg1.Save(dir); err != nil {
		t.Fatalf("initial save failed: %v", err)
	}

	origBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("reading initial manifest: %v", err)
	}

	// 2. Test failure during rename in Save.
	cfg2 := &Config{
		SchemaVersion: CurrentSchemaVersion,
		Skills: []Resource{
			{Name: "initial-skill", Repo: "https://example.com/repo", Path: "."},
			{Name: "second-skill", Repo: "https://example.com/repo2", Path: "."},
		},
	}

	testManifestRenameHook = func(oldpath, newpath string) error {
		return errors.New("simulated rename failure")
	}
	t.Cleanup(func() { testManifestRenameHook = nil })

	err = cfg2.Save(dir)
	if err == nil || !strings.Contains(err.Error(), "simulated rename failure") {
		t.Fatalf("expected simulated rename failure from Save, got: %v", err)
	}

	// Verify no temporary files remain in dir.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "sage-") && strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("temporary file was not cleaned up after failed rename: %s", e.Name())
		}
	}

	// Verify the manifest is byte-identical to original.
	afterBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("reading manifest after failed save: %v", err)
	}
	if !bytes.Equal(origBytes, afterBytes) {
		t.Fatalf("manifest bytes changed after failed rename: got %q, want %q", string(afterBytes), string(origBytes))
	}

	// Verify the manifest still parses and contains original data.
	loaded, err := LoadConfig(dir)
	if err != nil {
		t.Fatalf("failed to parse manifest after failed save: %v", err)
	}
	if len(loaded.Skills) != 1 || loaded.Skills[0].Name != "initial-skill" {
		t.Fatalf("unexpected content after failed save: %+v", loaded)
	}

	// 3. Test failure during rename in SaveForRemove.
	err = cfg2.SaveForRemove(dir)
	if err == nil || !strings.Contains(err.Error(), "simulated rename failure") {
		t.Fatalf("expected simulated rename failure from SaveForRemove, got: %v", err)
	}
	afterBytes2, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("reading manifest after failed SaveForRemove: %v", err)
	}
	if !bytes.Equal(origBytes, afterBytes2) {
		t.Fatalf("manifest bytes changed after failed SaveForRemove: got %q, want %q", string(afterBytes2), string(origBytes))
	}

	// 4. Test failure during write in saveTo.
	testManifestRenameHook = nil
	testManifestWriteHook = func(f *os.File) error {
		return errors.New("simulated write hook failure")
	}
	t.Cleanup(func() { testManifestWriteHook = nil })

	err = cfg2.Save(dir)
	if err == nil || !strings.Contains(err.Error(), "simulated write hook failure") {
		t.Fatalf("expected simulated write failure from Save, got: %v", err)
	}
	afterBytes3, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("reading manifest after failed write: %v", err)
	}
	if !bytes.Equal(origBytes, afterBytes3) {
		t.Fatalf("manifest bytes changed after failed write: got %q, want %q", string(afterBytes3), string(origBytes))
	}
}

func TestUnknownFieldsRejectedActionableErrorAndNoMutation(t *testing.T) {
	dir := setupTestAgentsDir(t)
	manifestPath := filepath.Join(dir, "sage.yaml")

	// Case 1: Unknown top-level field.
	topLevelContent := `schema_version: 1
unknown_feature_flag: true
skills:
  - name: test-skill
    repo: https://example.com/repo
    path: .
`
	if err := os.WriteFile(manifestPath, []byte(topLevelContent), 0644); err != nil {
		t.Fatal(err)
	}

	// LoadConfig must reject and name the unknown key.
	_, err := LoadConfig(dir)
	if err == nil {
		t.Fatal("expected LoadConfig to fail on unknown top-level field")
	}
	if !strings.Contains(err.Error(), "unknown_feature_flag") {
		t.Errorf("expected error to name unknown key %q, got: %v", "unknown_feature_flag", err)
	}

	// LoadConfigForRemove must also reject and name the unknown key.
	_, err = LoadConfigForRemove(dir)
	if err == nil {
		t.Fatal("expected LoadConfigForRemove to fail on unknown top-level field")
	}
	if !strings.Contains(err.Error(), "unknown_feature_flag") {
		t.Errorf("expected error to name unknown key %q, got: %v", "unknown_feature_flag", err)
	}

	// Command execution (syncCmd) must fail and mutate nothing.
	if err := syncCmd.RunE(syncCmd, nil); err == nil {
		t.Fatal("expected syncCmd to fail on unknown field")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "sage.yaml" {
			t.Errorf("unexpected file/directory created after failed sync: %s", e.Name())
		}
	}

	// Case 2: Unknown nested field within a resource.
	nestedContent := `schema_version: 1
skills:
  - name: test-skill
    repo: https://example.com/repo
    path: .
    unexpected_option: disabled
`
	if err := os.WriteFile(manifestPath, []byte(nestedContent), 0644); err != nil {
		t.Fatal(err)
	}

	_, err = LoadConfig(dir)
	if err == nil {
		t.Fatal("expected LoadConfig to fail on unknown nested field")
	}
	if !strings.Contains(err.Error(), "unexpected_option") {
		t.Errorf("expected error to name unknown nested key %q, got: %v", "unexpected_option", err)
	}

	_, err = LoadConfigForRemove(dir)
	if err == nil {
		t.Fatal("expected LoadConfigForRemove to fail on unknown nested field")
	}
	if !strings.Contains(err.Error(), "unexpected_option") {
		t.Errorf("expected error to name unknown nested key %q, got: %v", "unexpected_option", err)
	}
}

func TestUnsupportedSchemaVersionRejectsBeforeMutation(t *testing.T) {
	dir := setupTestAgentsDir(t)
	manifestPath := filepath.Join(dir, "sage.yaml")

	// Case 1: Future/unsupported schema_version (e.g. 2).
	futureContent := `schema_version: 2
skills:
  - name: future-skill
    repo: https://example.com/future
    path: .
`
	if err := os.WriteFile(manifestPath, []byte(futureContent), 0644); err != nil {
		t.Fatal(err)
	}

	_, err := LoadConfig(dir)
	if err == nil {
		t.Fatal("expected LoadConfig to reject schema_version: 2")
	}
	if !strings.Contains(err.Error(), "unsupported schema_version 2") {
		t.Errorf("expected error mentioning unsupported schema_version 2, got: %v", err)
	}

	_, err = LoadConfigForRemove(dir)
	if err == nil {
		t.Fatal("expected LoadConfigForRemove to reject schema_version: 2")
	}
	if !strings.Contains(err.Error(), "unsupported schema_version 2") {
		t.Errorf("expected error mentioning unsupported schema_version 2, got: %v", err)
	}

	// syncCmd must fail without creating any files or directories.
	if err := syncCmd.RunE(syncCmd, nil); err == nil {
		t.Fatal("expected syncCmd to fail on unsupported schema_version 2")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "sage.yaml" {
			t.Errorf("unexpected file/directory created after failed sync: %s", e.Name())
		}
	}

	// Case 2: Explicit schema_version: 0.
	zeroContent := `schema_version: 0
skills:
  - name: zero-skill
    repo: https://example.com/zero
    path: .
`
	if err := os.WriteFile(manifestPath, []byte(zeroContent), 0644); err != nil {
		t.Fatal(err)
	}

	_, err = LoadConfig(dir)
	if err == nil {
		t.Fatal("expected LoadConfig to reject explicit schema_version: 0")
	}
	if !strings.Contains(err.Error(), "unsupported schema_version 0") {
		t.Errorf("expected error mentioning unsupported schema_version 0, got: %v", err)
	}

	_, err = LoadConfigForRemove(dir)
	if err == nil {
		t.Fatal("expected LoadConfigForRemove to reject explicit schema_version: 0")
	}
	if !strings.Contains(err.Error(), "unsupported schema_version 0") {
		t.Errorf("expected error mentioning unsupported schema_version 0, got: %v", err)
	}

	// Case 3: Unsupported version on Save / SaveForRemove / Validate.
	unsupportedCfg := &Config{
		SchemaVersion: 99,
		Skills: []Resource{
			{Name: "skill", Repo: "https://example.com/repo", Path: "."},
		},
	}
	if err := unsupportedCfg.Save(dir); err == nil || !strings.Contains(err.Error(), "unsupported schema_version 99") {
		t.Errorf("expected Save to fail on unsupported schema_version 99, got: %v", err)
	}
	if err := unsupportedCfg.SaveForRemove(dir); err == nil || !strings.Contains(err.Error(), "unsupported schema_version 99") {
		t.Errorf("expected SaveForRemove to fail on unsupported schema_version 99, got: %v", err)
	}
	if err := unsupportedCfg.Validate(); err == nil || !strings.Contains(err.Error(), "unsupported schema_version 99") {
		t.Errorf("expected Validate to fail on unsupported schema_version 99, got: %v", err)
	}
}

func TestExistingValidManifestsLoadUnchangedAndMigrate(t *testing.T) {
	dir := setupTestAgentsDir(t)
	manifestPath := filepath.Join(dir, "sage.yaml")

	// Case 1: Legacy unversioned manifest.
	legacyContent := `skills:
  - name: legacy-skill
    repo: https://example.com/repo
    path: .
`
	if err := os.WriteFile(manifestPath, []byte(legacyContent), 0644); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatalf("expected legacy manifest to load cleanly, got: %v", err)
	}
	if cfg.SchemaVersion != CurrentSchemaVersion {
		t.Errorf("expected SchemaVersion to migrate to %d, got %d", CurrentSchemaVersion, cfg.SchemaVersion)
	}
	if len(cfg.Skills) != 1 || cfg.Skills[0].Name != "legacy-skill" {
		t.Fatalf("unexpected skills in loaded legacy config: %+v", cfg.Skills)
	}

	// Next Save writes schema_version: 1.
	if err := cfg.Save(dir); err != nil {
		t.Fatalf("saving migrated config: %v", err)
	}
	savedBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(savedBytes), "schema_version: 1") {
		t.Fatalf("expected saved manifest to contain 'schema_version: 1', got:\n%s", string(savedBytes))
	}

	// Case 2: Manifest with schema_version: 1.
	versionedContent := `schema_version: 1
skills:
  - name: versioned-skill
    repo: https://example.com/repo2
    path: .
`
	if err := os.WriteFile(manifestPath, []byte(versionedContent), 0644); err != nil {
		t.Fatal(err)
	}

	vCfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatalf("expected versioned manifest to load cleanly, got: %v", err)
	}
	if vCfg.SchemaVersion != CurrentSchemaVersion {
		t.Errorf("expected SchemaVersion %d, got %d", CurrentSchemaVersion, vCfg.SchemaVersion)
	}
	if len(vCfg.Skills) != 1 || vCfg.Skills[0].Name != "versioned-skill" {
		t.Fatalf("unexpected skills in loaded versioned config: %+v", vCfg.Skills)
	}

	// Case 3: Empty manifest directory (no sage.yaml exists yet).
	emptyDir := t.TempDir()
	emptyCfg, err := LoadConfig(emptyDir)
	if err != nil {
		t.Fatalf("expected non-existent manifest to load empty config, got: %v", err)
	}
	if emptyCfg.SchemaVersion != CurrentSchemaVersion {
		t.Errorf("expected SchemaVersion %d on empty config, got %d", CurrentSchemaVersion, emptyCfg.SchemaVersion)
	}
}

func TestMultipleYAMLDocumentsRejected(t *testing.T) {
	dir := setupTestAgentsDir(t)
	manifestPath := filepath.Join(dir, "sage.yaml")

	multiDocContent := `schema_version: 1
skills: []
---
schema_version: 1
skills: []
`
	if err := os.WriteFile(manifestPath, []byte(multiDocContent), 0644); err != nil {
		t.Fatal(err)
	}

	_, err := LoadConfig(dir)
	if err == nil {
		t.Fatal("expected LoadConfig to reject multiple YAML documents")
	}
	if !strings.Contains(err.Error(), "multiple YAML documents not supported") {
		t.Errorf("expected error about multiple YAML documents, got: %v", err)
	}
}

// TestTrailingDocumentSeparatorLoads covers a manifest whose last line is a
// document separator: it holds a single (null) trailing document and must load.
func TestTrailingDocumentSeparatorLoads(t *testing.T) {
	dir := setupTestAgentsDir(t)
	content := "schema_version: 1\nskills:\n  - name: cobra-viper\n    repo: https://example.com/x\n    path: .\n---\n"
	if err := os.WriteFile(filepath.Join(dir, "sage.yaml"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatalf("expected a trailing document separator to load, got: %v", err)
	}
	if len(cfg.Skills) != 1 || cfg.Skills[0].Name != "cobra-viper" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

// TestSavePreservesManifestPermissions ensures rewrites do not widen an
// existing manifest's mode.
func TestSavePreservesManifestPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes are not meaningful on Windows")
	}
	dir := setupTestAgentsDir(t)
	path := filepath.Join(dir, "sage.yaml")

	cfg := &Config{SchemaVersion: CurrentSchemaVersion, Skills: []Resource{{Name: "one"}}}
	if err := cfg.Save(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}

	cfg.Skills = append(cfg.Skills, Resource{Name: "two"})
	if err := cfg.Save(dir); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("manifest mode = %v, want 0600", info.Mode().Perm())
	}
}

// TestMalformedTrailingContentRejected ensures garbage after the first YAML
// document is reported rather than silently discarded.
func TestMalformedTrailingContentRejected(t *testing.T) {
	dir := setupTestAgentsDir(t)
	content := "schema_version: 1\nskills: []\n---\n[a: b\n"
	if err := os.WriteFile(filepath.Join(dir, "sage.yaml"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	if _, err := LoadConfig(dir); err == nil {
		t.Fatal("expected malformed trailing content to be rejected")
	}
}
