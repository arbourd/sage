package cmd

import (
	"bytes"
	"runtime/debug"
	"strings"
	"testing"
)

func vcsBuildInfo(revision, when, modified string) *debug.BuildInfo {
	return &debug.BuildInfo{
		Main: debug.Module{Version: "(devel)"},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: revision},
			{Key: "vcs.time", Value: when},
			{Key: "vcs.modified", Value: modified},
		},
	}
}

func TestResolveBuildMetadata(t *testing.T) {
	tests := []struct {
		name     string
		injected buildMetadata
		bi       *debug.BuildInfo
		want     buildMetadata
	}{
		{
			name: "plain go build with no version control information",
			want: buildMetadata{Version: develVersion, Commit: unknownValue, CommitDate: unknownValue, BuildDate: unknownValue, Dirty: unknownValue},
		},
		{
			name: "development build from a dirty checkout",
			bi:   vcsBuildInfo("abc1234", "2026-09-21T10:00:00Z", "true"),
			want: buildMetadata{Version: develVersion, Commit: "abc1234", CommitDate: "2026-09-21T10:00:00Z", BuildDate: unknownValue, Dirty: "true"},
		},
		{
			name: "go install reports the module version",
			bi:   &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}},
			want: buildMetadata{Version: "v0.1.0", Commit: unknownValue, CommitDate: unknownValue, BuildDate: unknownValue, Dirty: unknownValue},
		},
		{
			name:     "release archive reports the injected identity",
			injected: buildMetadata{Version: "v0.1.0", Commit: "def4567", BuildDate: "2026-09-20T00:00:00Z"},
			want:     buildMetadata{Version: "v0.1.0", Commit: "def4567", CommitDate: unknownValue, BuildDate: "2026-09-20T00:00:00Z", Dirty: unknownValue},
		},
		{
			name:     "injected identity wins, the commit date still comes from the checkout",
			injected: buildMetadata{Version: "v0.2.0", Commit: "injected", BuildDate: "2026-09-19T00:00:00Z"},
			bi:       vcsBuildInfo("vcs-sha", "2026-09-21T10:00:00Z", "true"),
			want:     buildMetadata{Version: "v0.2.0", Commit: "injected", CommitDate: "2026-09-21T10:00:00Z", BuildDate: "2026-09-19T00:00:00Z", Dirty: "true"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.want.GoVersion = "go1.26.6"
			got := resolveBuildMetadata(tt.injected, tt.bi, "go1.26.6")
			if got != tt.want {
				t.Errorf("resolveBuildMetadata() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// executeRoot runs the real command tree and returns what it wrote.
func executeRoot(t *testing.T, args ...string) string {
	t.Helper()
	buf := &bytes.Buffer{}
	rootCmd.SetOut(buf)
	rootCmd.SetErr(buf)
	rootCmd.SetArgs(args)
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		rootCmd.SetArgs(nil)
	})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("sage %s: %v", strings.Join(args, " "), err)
	}
	return buf.String()
}

// TestVersionCommandMatchesVersionFlag pins the acceptance criterion that both
// spellings produce identical output from one formatter.
func TestVersionCommandMatchesVersionFlag(t *testing.T) {
	fromFlag := executeRoot(t, "--version")
	fromCommand := executeRoot(t, "version")

	if fromFlag != fromCommand {
		t.Errorf("sage --version and sage version disagree:\n--version:\n%s\nversion:\n%s", fromFlag, fromCommand)
	}
	if !strings.HasPrefix(fromFlag, "sage version "+develVersion) {
		t.Errorf("a development build should report %q, got:\n%s", develVersion, fromFlag)
	}
	for _, field := range []string{"commit:", "commit date:", "built:", "go:", "dirty:"} {
		if !strings.Contains(fromFlag, field) {
			t.Errorf("version output is missing %q:\n%s", field, fromFlag)
		}
	}
}
