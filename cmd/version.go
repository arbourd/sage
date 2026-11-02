package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/spf13/cobra"
)

// Values the release pipeline injects. The archive build sets all three:
//
//	go build -ldflags "\
//	  -X github.com/spf13/sage/cmd.version=v0.1.0 \
//	  -X github.com/spf13/sage/cmd.commit=<sha> \
//	  -X github.com/spf13/sage/cmd.date=<RFC3339>"
var (
	version = ""
	commit  = ""
	date    = ""
)

var versionJSON bool

const (
	// develVersion is reported by a binary that carries no release version.
	develVersion = "devel"
	// unknownValue is reported for build identity a binary cannot know, such as
	// the commit of a binary built without version control information.
	unknownValue = "unknown"
)

// buildMetadata is the build identity of the running binary.
type buildMetadata struct {
	Version string
	Commit  string
	// CommitDate is the timestamp of the commit this binary was built from.
	CommitDate string
	// BuildDate is when the release archive was assembled. It is only known
	// when the release pipeline injects it, because a Go binary does not
	// otherwise record its own compile time.
	BuildDate string
	GoVersion string
	// Dirty is "true", "false", or unknownValue. It is only knowable for a
	// binary built from a version-controlled working tree.
	Dirty string
}

// versionJSONOutput is the stable machine-readable shape of `sage version --json`.
// Keys mirror buildMetadata in snake_case. The schema is additive-only.
type versionJSONOutput struct {
	Version    string `json:"version"`
	Commit     string `json:"commit"`
	CommitDate string `json:"commit_date"`
	Built      string `json:"built"`
	Go         string `json:"go"`
	Dirty      string `json:"dirty"`
}

// String renders the metadata; `sage version` and `sage --version` both print
// exactly this, so the two can never disagree. Every field is always printed —
// reporting unknownValue is better than a blank line a reader has to interpret.
func (m buildMetadata) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "sage version %s\n", m.Version)
	fmt.Fprintf(&b, "  commit:      %s\n", m.Commit)
	fmt.Fprintf(&b, "  commit date: %s\n", m.CommitDate)
	fmt.Fprintf(&b, "  built:       %s\n", m.BuildDate)
	fmt.Fprintf(&b, "  go:          %s\n", m.GoVersion)
	fmt.Fprintf(&b, "  dirty:       %s\n", m.Dirty)
	return b.String()
}

// JSON returns the machine-readable form of the metadata.
func (m buildMetadata) JSON() versionJSONOutput {
	return versionJSONOutput{
		Version:    m.Version,
		Commit:     m.Commit,
		CommitDate: m.CommitDate,
		Built:      m.BuildDate,
		Go:         m.GoVersion,
		Dirty:      m.Dirty,
	}
}

// resolveBuildMetadata merges the release pipeline's injected values (which win)
// with the metadata Go embeds in the binary, degrading to explicit unknowns so
// no field is ever blank.
func resolveBuildMetadata(injected buildMetadata, bi *debug.BuildInfo, goVersion string) buildMetadata {
	m := buildMetadata{
		Version:    injected.Version,
		Commit:     injected.Commit,
		CommitDate: unknownValue,
		BuildDate:  injected.BuildDate,
		GoVersion:  goVersion,
		Dirty:      unknownValue,
	}
	if bi != nil {
		// `go install <module>@<version>` reports the module version here; a
		// plain `go build` from a checkout reports "(devel)".
		if m.Version == "" && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
			m.Version = bi.Main.Version
		}
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				if m.Commit == "" {
					m.Commit = s.Value
				}
			case "vcs.time":
				if m.CommitDate == unknownValue {
					m.CommitDate = s.Value
				}
			case "vcs.modified":
				if s.Value == "true" || s.Value == "false" {
					m.Dirty = s.Value
				}
			}
		}
	}
	if m.Version == "" {
		m.Version = develVersion
	}
	if m.Commit == "" {
		m.Commit = unknownValue
	}
	if m.BuildDate == "" {
		m.BuildDate = unknownValue
	}
	return m
}

// currentBuildMetadata reports the identity of the running binary.
func currentBuildMetadata() buildMetadata {
	bi, _ := debug.ReadBuildInfo()
	return resolveBuildMetadata(buildMetadata{Version: version, Commit: commit, BuildDate: date}, bi, runtime.Version())
}

func printBuildMetadata(w io.Writer) error {
	_, err := io.WriteString(w, currentBuildMetadata().String())
	return err
}

func printBuildMetadataJSON(w io.Writer) error {
	m := currentBuildMetadata().JSON()
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(m)
}

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print build version, commit, and build date",
	Long: `Print build version, commit, and build date. With --json, emit a
machine-readable document for CI and agents: sage version --json | jq .version`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if versionJSON {
			return printBuildMetadataJSON(os.Stdout)
		}
		return printBuildMetadata(cmd.OutOrStdout())
	},
}

func init() {
	// Cobra renders --version from this template, so both spellings share the
	// formatter in String().
	rootCmd.Version = currentBuildMetadata().String()
	rootCmd.SetVersionTemplate("{{.Version}}")
	versionCmd.Flags().BoolVar(&versionJSON, "json", false, "output as JSON")
	rootCmd.AddCommand(versionCmd)
}
