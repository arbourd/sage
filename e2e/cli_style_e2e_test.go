package e2e_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestCLIStyleStreamSeparationE2E verifies that mutating commands keep stdout
// completely empty (writing progress and receipts to stderr), while data and
// preview commands write strictly to stdout.
func TestCLIStyleStreamSeparationE2E(t *testing.T) {
	e := newEnv(t)
	source := e.writeLocalSkills("alpha")

	// Live `sage add`: stdout empty, progress/receipt on stderr.
	res := e.sage("add", source)
	e.requireCode(res, 0, "sage add <local>")
	if res.stdout != "" {
		t.Errorf("sage add wrote to stdout (want empty):\n%s", res.stdout)
	}
	if !strings.Contains(res.stderr, "Installed 1 resource") {
		t.Errorf("sage add missing receipt on stderr:\n%s", res.stderr)
	}

	// Live `sage sync`: stdout empty, progress/receipt on stderr.
	res = e.sage("sync")
	e.requireCode(res, 0, "sage sync")
	if res.stdout != "" {
		t.Errorf("sage sync wrote to stdout (want empty):\n%s", res.stdout)
	}
	if !strings.Contains(res.stderr, "Synced 1 resource") {
		t.Errorf("sage sync missing receipt on stderr:\n%s", res.stderr)
	}

	// `sage list`: table on stdout, hint on stderr.
	res = e.sage("list")
	e.requireCode(res, 0, "sage list")
	if !strings.Contains(res.stdout, "alpha") {
		t.Errorf("sage list missing alpha on stdout:\n%s", res.stdout)
	}
	if strings.Contains(res.stdout, "→ sage show") {
		t.Errorf("sage list leaked hint onto stdout:\n%s", res.stdout)
	}
	if !strings.Contains(res.stderr, "→ sage show") {
		t.Errorf("sage list missing hint on stderr:\n%s", res.stderr)
	}

	// `sage list --json`: valid JSON on stdout, empty stderr.
	res = e.sage("list", "--json")
	e.requireCode(res, 0, "sage list --json")
	if res.stderr != "" {
		t.Errorf("sage list --json wrote to stderr:\n%s", res.stderr)
	}
	var doc listJSONDoc
	if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
		t.Fatalf("sage list --json invalid JSON: %v\n%s", err, res.stdout)
	}

	// `sage skills remove`: stdout empty, confirmation + undo on stderr.
	res = e.sage("skills", "remove", "alpha")
	e.requireCode(res, 0, "sage skills remove")
	if res.stdout != "" {
		t.Errorf("sage skills remove wrote to stdout:\n%s", res.stdout)
	}
	if !strings.Contains(res.stderr, `Removed skill "alpha"`) || !strings.Contains(res.stderr, "Undo:") {
		t.Errorf("sage skills remove missing confirmation/undo on stderr:\n%s", res.stderr)
	}
}

// TestCLIStyleSemanticExitCodesAndJSONErrorsE2E drives the compiled binary
// through exit codes 0, 1, 2, 3, 4, and 5, and verifies the structured JSON
// error envelope on stderr when `--json` is active.
func TestCLIStyleSemanticExitCodesAndJSONErrorsE2E(t *testing.T) {
	e := newEnv(t)
	source := e.writeLocalSkills("taken")
	res := e.sage("add", source)
	e.requireCode(res, 0, "seed add")

	// Exit 2: invalid usage (unknown flag, unknown command, --json without --preview, bad name).
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"unknown flag", []string{"list", "--bogus-flag"}},
		{"unknown command", []string{"not-a-subcommand"}},
		{"json without preview", []string{"sync", "--json"}},
		{"invalid name", []string{"skills", "add", source, "--name", "bad/name"}},
		{"credentialed URL", []string{"add", "https://user:secret@github.com/owner/repo"}},
	} {
		t.Run("exit2_"+tc.name, func(t *testing.T) {
			r := e.sage(tc.args...)
			e.requireCode(r, 2, tc.name)
			if r.stdout != "" {
				t.Errorf("%s wrote to stdout: %q", tc.name, r.stdout)
			}
		})
	}

	// Exit 3: permission failure on unreadable manifest (POSIX non-root).
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		t.Run("exit3_permission_denied", func(t *testing.T) {
			permDir := filepath.Join(e.root, "perm-agents")
			if err := os.MkdirAll(permDir, 0o755); err != nil {
				t.Fatal(err)
			}
			manifest := filepath.Join(permDir, "sage.yaml")
			if err := os.WriteFile(manifest, []byte("schema_version: 1\n"), 0o000); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(manifest, 0o644) })
			r := e.sage("--agents-dir", permDir, "list")
			e.requireCode(r, 3, "unreadable manifest")
		})
	}

	// Exit 4: not found across show, remove, sync selector, profile, and local path.
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"show missing", []string{"show", "missing-skill"}},
		{"remove missing", []string{"skills", "remove", "missing-skill"}},
		{"sync missing selector", []string{"sync", "missing-skill"}},
		{"profile show missing", []string{"profile", "show", "missing-profile"}},
		{"add nonexistent path", []string{"add", filepath.Join(e.root, "does-not-exist")}},
	} {
		t.Run("exit4_"+tc.name, func(t *testing.T) {
			r := e.sage(tc.args...)
			e.requireCode(r, 4, tc.name)
			if r.stdout != "" {
				t.Errorf("%s wrote to stdout: %q", tc.name, r.stdout)
			}
		})
	}

	// Exit 5: conflict / precondition failure (collision, bad manifest schema, init-hook outside git).
	t.Run("exit5_collision", func(t *testing.T) {
		r := e.sage("skills", "add", source, "--name", "TAKEN")
		e.requireCode(r, 5, "case-fold collision")
	})
	t.Run("exit5_unsupported_schema", func(t *testing.T) {
		badDir := filepath.Join(e.root, "bad-schema")
		if err := os.MkdirAll(badDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(badDir, "sage.yaml"), []byte("schema_version: 99\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		r := e.sage("--agents-dir", badDir, "list")
		e.requireCode(r, 5, "unsupported schema")
	})
	t.Run("exit5_init_hook_outside_git", func(t *testing.T) {
		nonGit := filepath.Join(e.root, "not-a-git-repo")
		if err := os.MkdirAll(nonGit, 0o755); err != nil {
			t.Fatal(err)
		}
		r := e.sageIn(nonGit, "profile", "init-hook")
		e.requireCode(r, 5, "profile init-hook outside git")
	})

	// Structured JSON error envelope on stderr when `--json` is active.
	t.Run("json_error_envelope_on_stderr", func(t *testing.T) {
		r := e.sage("show", "missing-skill", "--json")
		e.requireCode(r, 4, "show missing --json")
		if r.stdout != "" {
			t.Fatalf("expected empty stdout on JSON error, got:\n%s", r.stdout)
		}
		var env struct {
			Error struct {
				Code      string `json:"code"`
				ExitCode  int    `json:"exit_code"`
				Message   string `json:"message"`
				Run       string `json:"run"`
				Retryable bool   `json:"retryable"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(r.stderr), &env); err != nil {
			t.Fatalf("stderr is not valid JSON error envelope: %v\nstderr:\n%s", err, r.stderr)
		}
		if env.Error.Code != "NOT_FOUND" || env.Error.ExitCode != 4 || env.Error.Retryable {
			t.Errorf("unexpected JSON error payload: %+v", env.Error)
		}
		if env.Error.Run != "sage list" {
			t.Errorf("expected run hint %q, got %q", "sage list", env.Error.Run)
		}
	})
}

// TestCLIStyleShortFlagsAndProfilesAliasE2E verifies `-n`, `-q`, `-v` (with
// `-v` overriding `-q`), `--version`, and the `profiles` plural alias on the
// compiled binary.
func TestCLIStyleShortFlagsAndProfilesAliasE2E(t *testing.T) {
	e := newEnv(t)
	source := e.writeLocalSkills("alpha")

	// -n short preview flag on add.
	res := e.sage("add", "-n", source)
	e.requireCode(res, 0, "sage add -n")
	if !strings.Contains(res.stdout, "Preview only") {
		t.Errorf("sage add -n missing preview output:\n%s", res.stdout)
	}
	e.requireAbsent(e.manifest(), "sage add -n must not write manifest")

	// -q quiet flag silences stderr on add & sync.
	res = e.sage("add", "-q", source)
	e.requireCode(res, 0, "sage add -q")
	if res.stdout != "" || res.stderr != "" {
		t.Errorf("sage add -q expected silent output, got stdout=%q stderr=%q", res.stdout, res.stderr)
	}

	// -v overrides -q.
	res = e.sage("sync", "-q", "-v")
	e.requireCode(res, 0, "sage sync -q -v")
	if res.stdout != "" {
		t.Errorf("sage sync -q -v wrote to stdout:\n%s", res.stdout)
	}
	if !strings.Contains(res.stderr, "using agents directory:") || !strings.Contains(res.stderr, "Synced 1 resource") {
		t.Errorf("sage sync -q -v missing verbose/progress output on stderr:\n%s", res.stderr)
	}

	// -n on sync and skills remove.
	res = e.sage("sync", "-n")
	e.requireCode(res, 0, "sage sync -n")
	if !strings.Contains(res.stdout, "preview only") {
		t.Errorf("sage sync -n missing preview output:\n%s", res.stdout)
	}
	res = e.sage("skills", "remove", "alpha", "-n")
	e.requireCode(res, 0, "sage skills remove -n")
	if !strings.Contains(res.stdout, "Preview only") {
		t.Errorf("sage skills remove -n missing preview output:\n%s", res.stdout)
	}

	// --version still works while -v is --verbose.
	res = e.sage("--version")
	e.requireCode(res, 0, "sage --version")
	if !strings.HasPrefix(res.stdout, "sage version ") {
		t.Errorf("unexpected --version output: %q", res.stdout)
	}

	// `profiles` plural alias works identically to `profile`.
	manifest := "schema_version: 1\nprofiles:\n  core:\n    description: Baseline\nskills:\n  - name: alpha\n    local_path: " + source + "\n    path: alpha\n    profiles: [core]\n"
	if err := os.WriteFile(e.manifest(), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	r1 := e.sage("profile", "list", "--json")
	e.requireCode(r1, 0, "sage profile list --json")
	r2 := e.sage("profiles", "list", "--json")
	e.requireCode(r2, 0, "sage profiles list --json")
	if r1.stdout != r2.stdout {
		t.Errorf("profiles list != profile list:\n%s\nvs\n%s", r1.stdout, r2.stdout)
	}
}

// TestCLIStyleSIGINTCancelsMidSyncCleanlyE2E sends a real SIGINT to a running
// `sage sync` process mid-clone against a blocking local HTTP server and
// verifies it exits 130 with existing installed files untouched and zero
// staging/backup artifacts left on disk.
func TestCLIStyleSIGINTCancelsMidSyncCleanlyE2E(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("os.Interrupt delivery via Process.Signal is not supported on Windows")
	}

	e := newEnv(t)

	// Seed an installed remote skill so we can prove SIGINT leaves it intact.
	v1 := fmt.Sprintf(validSkillManifest, "remote-sig", "version-one")
	repoDir := e.newRemoteRepo("remote-sig", v1)
	res := e.sage("add", fileURL(repoDir))
	e.requireCode(res, 0, "seed remote skill")
	installedPath := filepath.Join(e.agentsDir(), "skills", "remote-sig", "SKILL.md")
	e.requireContent(installedPath, v1, "initial v1 installed")

	// Start a local HTTP server that signals when sage starts cloning, then
	// blocks until the request context or test finishes.
	connected := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case connected <- struct{}{}:
		default:
		}
		<-r.Context().Done()
	}))
	defer srv.Close()

	// Point the tracked skill's repo at the blocking server so `sage sync`
	// enters a real in-flight clone.
	manifest := fmt.Sprintf("schema_version: 1\nskills:\n  - name: remote-sig\n    repo: %s/repo.git\n    path: remote-sig\n", srv.URL)
	if err := os.WriteFile(e.manifest(), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(cliPath, "sync")
	cmd.Dir = e.work
	cmd.Env = append(environWithout("HOME", "USERPROFILE", "XDG_CONFIG_HOME", "GITHUB_TOKEN", "GH_TOKEN", "GIT_ASKPASS"),
		"HOME="+e.home,
		"USERPROFILE="+e.home,
		"XDG_CONFIG_HOME="+filepath.Join(e.home, ".config"),
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	if err := cmd.Start(); err != nil {
		t.Fatalf("start sage sync: %v", err)
	}

	select {
	case <-connected:
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("timed out waiting for sage sync to contact server\nstdout:\n%s\nstderr:\n%s", stdout.String(), stderr.String())
	}

	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		_ = cmd.Process.Kill()
		t.Fatalf("sending SIGINT: %v", err)
	}

	waitDone := make(chan error, 1)
	go func() { waitDone <- cmd.Wait() }()

	var waitErr error
	select {
	case waitErr = <-waitDone:
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("sage sync did not exit promptly after SIGINT\nstdout:\n%s\nstderr:\n%s", stdout.String(), stderr.String())
	}

	var exitErr *exec.ExitError
	if !errors.As(waitErr, &exitErr) {
		t.Fatalf("expected ExitError after SIGINT, got %v", waitErr)
	}
	if exitErr.ExitCode() != 130 {
		t.Errorf("exit code after SIGINT = %d, want 130\nstdout:\n%s\nstderr:\n%s", exitErr.ExitCode(), stdout.String(), stderr.String())
	}
	if stdout.String() != "" {
		t.Errorf("interrupted sage sync wrote to stdout:\n%s", stdout.String())
	}

	// Existing v1 skill must remain byte-for-byte intact and no staging/backup artifacts may exist.
	e.requireContent(installedPath, v1, "v1 skill survives SIGINT mid-sync intact")
	if err := filepath.WalkDir(e.home, func(p string, d os.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if strings.HasSuffix(d.Name(), ".sage-stage") || strings.HasSuffix(d.Name(), ".sage-backup") {
			t.Errorf("leftover transaction artifact after SIGINT: %s", p)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
