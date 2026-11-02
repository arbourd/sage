package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// listFixture writes a manifest holding every resource kind, with names that
// are deliberately out of order within each kind so the sort is exercised.
func listFixture(t *testing.T, dir string) {
	t.Helper()
	cfg := &Config{
		SchemaVersion: CurrentSchemaVersion,
		Skills: []Resource{
			{Name: "zeta", Repo: "https://example.com/zeta", Path: "zeta", Ref: "v2"},
			{Name: "alpha", LocalPath: "/src/alpha", Path: "alpha"},
		},
		Agents: []Resource{
			{Name: "reviewer", Repo: "https://example.com/agents", Path: "reviewer"},
		},
		Tasks: []Resource{
			{Name: "daily", LocalPath: "/src/tasks", Path: "daily"},
		},
		Memories: []Resource{
			{Name: "arch", LocalPath: "/src/mem", Path: "arch.md"},
		},
		Commands: []Resource{
			{Name: "deploy", Repo: "https://example.com/cmds", Path: "deploy.md", Ref: "main"},
		},
	}
	if err := cfg.Save(dir); err != nil {
		t.Fatalf("saving fixture manifest: %v", err)
	}
}

// runList runs `sage list` with the JSON flag set or cleared, capturing stdout
// and restoring the flag so tests do not leak state into one another.
func runList(t *testing.T, asJSON bool) string {
	t.Helper()
	prev := listJSON
	listJSON = asJSON
	t.Cleanup(func() { listJSON = prev })

	var runErr error
	out := captureStdout(t, func() { runErr = listCmd.RunE(listCmd, nil) })
	if runErr != nil {
		t.Fatalf("list: %v", runErr)
	}
	return out
}

// TestListJSONEmitsTheGoldenDocument pins the exact bytes of `sage list --json`
// for a populated manifest. The schema is machine-readable: all five kinds
// always present, stable snake_case fields, no display strings such as the
// table's "(local)".
func TestListJSONEmitsTheGoldenDocument(t *testing.T) {
	dir := setupTestAgentsDir(t)
	listFixture(t, dir)

	got := runList(t, true)

	want := `{"skills":[{"name":"alpha","repo":"","path":"alpha","ref":"","local_path":"/src/alpha"},{"name":"zeta","repo":"https://example.com/zeta","path":"zeta","ref":"v2","local_path":""}],"agents":[{"name":"reviewer","repo":"https://example.com/agents","path":"reviewer","ref":"","local_path":""}],"tasks":[{"name":"daily","repo":"","path":"daily","ref":"","local_path":"/src/tasks"}],"memories":[{"name":"arch","repo":"","path":"arch.md","ref":"","local_path":"/src/mem"}],"commands":[{"name":"deploy","repo":"https://example.com/cmds","path":"deploy.md","ref":"main","local_path":""}]}` + "\n"

	if got != want {
		t.Errorf("sage list --json output mismatch:\n got: %q\nwant: %q", got, want)
	}
}

// TestListJSONEmptyManifestEmitsFiveEmptyArrays covers the no-resources case:
// the JSON path still emits the full shape rather than the human "No resources"
// message or nulls.
func TestListJSONEmptyManifestEmitsFiveEmptyArrays(t *testing.T) {
	setupTestAgentsDir(t)

	got := runList(t, true)

	want := `{"skills":[],"agents":[],"tasks":[],"memories":[],"commands":[]}` + "\n"
	if got != want {
		t.Errorf("empty manifest JSON = %q, want %q", got, want)
	}

	// The human path still prints its message, not JSON.
	if human := runList(t, false); !strings.Contains(human, "No resources in manifest") {
		t.Errorf("human empty-manifest output = %q, want the No resources message", human)
	}
}

// TestListJSONSortsEntriesByNameInEveryKind guards the stable ordering contract.
func TestListJSONSortsEntriesByNameInEveryKind(t *testing.T) {
	dir := setupTestAgentsDir(t)
	cfg := &Config{
		SchemaVersion: CurrentSchemaVersion,
		Skills: []Resource{
			{Name: "charlie", Repo: "https://example.com/c", Path: "charlie"},
			{Name: "alpha", Repo: "https://example.com/a", Path: "alpha"},
			{Name: "bravo", Repo: "https://example.com/b", Path: "bravo"},
		},
		Commands: []Resource{
			{Name: "yankee", Repo: "https://example.com/y", Path: "yankee.md"},
			{Name: "xray", Repo: "https://example.com/x", Path: "xray.md"},
		},
	}
	if err := cfg.Save(dir); err != nil {
		t.Fatalf("saving fixture manifest: %v", err)
	}

	out := runList(t, true)
	var decoded listOutput
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("sage list --json produced invalid JSON: %v\n%s", err, out)
	}

	names := func(entries []listEntry) []string {
		got := make([]string, len(entries))
		for i, e := range entries {
			got[i] = e.Name
		}
		return got
	}

	if got := names(decoded.Skills); strings.Join(got, ",") != "alpha,bravo,charlie" {
		t.Errorf("skills order = %v, want [alpha bravo charlie]", got)
	}
	if got := names(decoded.Commands); strings.Join(got, ",") != "xray,yankee" {
		t.Errorf("commands order = %v, want [xray yankee]", got)
	}
}

// TestListJSONIsAdditiveSchemaShaped checks that decoding every kind yields a
// non-nil slice, so a consumer can iterate without a nil guard.
func TestListJSONIsAdditiveSchemaShaped(t *testing.T) {
	setupTestAgentsDir(t)

	out := runList(t, true)
	var decoded listOutput
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	for name, entries := range map[string][]listEntry{
		"skills":   decoded.Skills,
		"agents":   decoded.Agents,
		"tasks":    decoded.Tasks,
		"memories": decoded.Memories,
		"commands": decoded.Commands,
	} {
		if entries == nil {
			t.Errorf("kind %q decoded to nil, want an empty slice", name)
		}
	}
}

// TestListTableOutputIsUnchangedWithoutJSON pins the human table so the JSON
// path cannot silently alter it.
func TestListTableOutputIsUnchangedWithoutJSON(t *testing.T) {
	dir := setupTestAgentsDir(t)
	listFixture(t, dir)

	got := runList(t, false)
	if strings.Contains(got, "{") {
		t.Fatalf("table output unexpectedly contains JSON:\n%s", got)
	}

	for _, want := range []string{
		"Skills:",
		"Agents:",
		"Tasks:",
		"Memories:",
		"(local)",
		"(default)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("table output missing %q:\n%s", want, got)
		}
	}
}

// TestListJSONOnUnreadableManifestFailsLikeHumanOutput verifies the error path
// is identical with and without --json.
func TestListJSONOnUnreadableManifestFailsLikeHumanOutput(t *testing.T) {
	dir := setupTestAgentsDir(t)

	// A manifest whose entry name is invalid makes LoadConfig fail closed.
	bad := "schema_version: 1\nskills:\n  - name: \"bad:name\"\n    repo: https://example.com/x\n    path: .\n"
	if err := os.WriteFile(filepath.Join(dir, "sage.yaml"), []byte(bad), 0644); err != nil {
		t.Fatal(err)
	}

	for _, asJSON := range []bool{false, true} {
		prev := listJSON
		listJSON = asJSON
		err := listCmd.RunE(listCmd, nil)
		listJSON = prev
		if err == nil {
			t.Fatalf("list --json=%v succeeded on an invalid manifest, want an error", asJSON)
		}
	}
}
func TestLocalDiscoveryHintFound(t *testing.T) {
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "skills", "demo"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "skills", "demo", "SKILL.md"), []byte("---\nname: demo\n---\n"), 0644); err != nil {
		t.Fatal(err)
	}
	orig, _ := os.Getwd()
	if err := os.Chdir(work); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(orig)
	hint := localDiscoveryHint()
	if !strings.Contains(hint, "sage add .") {
		t.Errorf("localDiscoveryHint with discoverable resources = %q, want sage add . hint", hint)
	}
	if !strings.Contains(hint, "skill") {
		t.Errorf("localDiscoveryHint = %q, want skill count", hint)
	}
}

func TestLocalDiscoveryHintEmpty(t *testing.T) {
	work := t.TempDir()
	orig, _ := os.Getwd()
	if err := os.Chdir(work); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(orig)
	if got := localDiscoveryHint(); got != "" {
		t.Errorf("localDiscoveryHint in empty dir = %q, want empty", got)
	}
}

func TestEmptyOnboardingHintFallsBackToRemote(t *testing.T) {
	work := t.TempDir()
	orig, _ := os.Getwd()
	if err := os.Chdir(work); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(orig)
	hint := emptyOnboardingHint()
	if !strings.Contains(hint, "spf13/go-skills/go") {
		t.Errorf("emptyOnboardingHint without local resources = %q, want remote starter", hint)
	}
}

func TestEmptyOnboardingHintPrefersLocalWhenPresent(t *testing.T) {
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "skills", "demo"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "skills", "demo", "SKILL.md"), []byte("---\nname: demo\n---\n"), 0644); err != nil {
		t.Fatal(err)
	}
	orig, _ := os.Getwd()
	if err := os.Chdir(work); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(orig)
	hint := emptyOnboardingHint()
	if !strings.Contains(hint, "sage add .") {
		t.Errorf("hint with local resources = %q, want sage add .", hint)
	}
	if !strings.Contains(hint, "spf13/go-skills") {
		t.Errorf("hint with local resources must still offer remote fallback: %q", hint)
	}
}
