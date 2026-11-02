package cmd

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

var importPreview bool
var importPreviewJSON bool

var importCmd = &cobra.Command{
	Use:   "import [file|-]",
	Short: "Restore resources from a bootstrap file created by 'sage export'",
	Long: `Restore resources from a bootstrap file.

The bootstrap is the output of 'sage export' (or 'sage export --json'):

  sage export > bootstrap.sh
  sage export --json > bootstrap.json

Replay it on a new machine, in CI, or in a container — without needing bash:

  sage import bootstrap.sh
  sage import bootstrap.json
  sage export --json | sage import -

Accepts shell lines ("sage add <src>" with POSIX quoting and "#" comments)
or the JSON document from 'sage export --json' (any object with an "entries"
array containing repo/path/ref/local_path or install_cmd). Remote entries
are cloned and installed; locals are skipped (directory not portable).

Flags:
  --preview           show what would install without changing anything
  --preview --json    machine-readable preview on stdout

Best-effort: one failing entry does not abort the others. Prints a summary
and exits non-zero when any entry fails.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if importPreviewJSON && !importPreview {
			return fmt.Errorf("--json requires --preview")
		}
		data, err := readImportInput(args)
		if err != nil {
			return err
		}
		if len(strings.TrimSpace(string(data))) == 0 {
			fmt.Fprintln(cmd.OutOrStdout(), "# nothing to import: input is empty")
			return nil
		}
		sources, err := parseImportSources(data)
		if err != nil {
			return err
		}
		if len(sources) == 0 {
			fmt.Fprintln(cmd.OutOrStdout(), "# nothing to import: no sources found in input")
			return nil
		}
		if importPreview {
			return runImportPreview(sources)
		}
		return runImport(sources)
	},
}

func init() {
	importCmd.Flags().BoolVar(&importPreview, "preview", false, "show what would install without changing anything")
	importCmd.Flags().BoolVar(&importPreviewJSON, "json", false, "output preview report as JSON (requires --preview)")
	rootCmd.AddCommand(importCmd)
}

// readImportInput reads the bootstrap from a file, stdin ("-"), or stdin when
// no argument is given and stdin is piped. When run interactively with no
// argument and no piped input, it returns an error rather than blocking.
func readImportInput(args []string) ([]byte, error) {
	if len(args) == 0 {
		info, err := os.Stdin.Stat()
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeCharDevice != 0 {
			return nil, fmt.Errorf("no input file given; provide a path, \"-\", or pipe a bootstrap (e.g. sage export --json | sage import -)")
		}
		return io.ReadAll(os.Stdin)
	}
	if args[0] == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(args[0])
}

// parseImportSources detects the bootstrap format (JSON vs shell) and returns
// the normalized source arguments. Local entries are not filtered here so
// the preview can report them as skipped.
func parseImportSources(data []byte) ([]string, error) {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil, nil
	}
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return parseImportJSON(data)
	}
	return parseImportShell(data), nil
}

func parseImportJSON(data []byte) ([]string, error) {
	var doc struct {
		Entries []struct {
			Repo       string `json:"repo"`
			Path       string `json:"path"`
			Ref        string `json:"ref"`
			LocalPath  string `json:"local_path"`
			InstallCmd string `json:"install_cmd"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parsing bootstrap JSON: %w", err)
	}
	var out []string
	for _, e := range doc.Entries {
		if e.LocalPath != "" {
			out = append(out, e.LocalPath)
			continue
		}
		if e.Repo == "" {
			if e.InstallCmd != "" {
				if arg := shellArgFromInstallCmd(e.InstallCmd); arg != "" {
					out = append(out, arg)
				}
			}
			continue
		}
		src := e.Repo
		if e.Path != "" && e.Path != "." {
			src = strings.TrimRight(src, "/") + "/" + e.Path
		}
		if e.Ref != "" {
			src += "@" + e.Ref
		}
		out = append(out, src)
	}
	return out, nil
}

func shellArgFromInstallCmd(line string) string {
	rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "sage add"))
	return shellUnquote(strings.TrimSpace(rest))
}

func parseImportShell(data []byte) []string {
	var out []string
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !strings.HasPrefix(line, "sage add ") {
			continue
		}
		arg := strings.TrimSpace(strings.TrimPrefix(line, "sage add"))
		if arg == "" {
			continue
		}
		out = append(out, shellUnquote(arg))
	}
	return out
}

// shellUnquote reverses shellQuote for the single-quote form it emits.
// It handles: 'a'\”b' -> a'b, ” -> "", and bare tokens unchanged.
func shellUnquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) < 2 || s[0] != '\'' || s[len(s)-1] != '\'' {
		return s
	}
	return strings.ReplaceAll(s[1:len(s)-1], "'\\''", "'")
}

// importPreviewEntry is one row of the machine-readable import preview.
type importPreviewEntry struct {
	Kind   ResourceKind `json:"kind"`
	Name   string       `json:"name"`
	Source string       `json:"source"`
	Dest   string       `json:"dest"`
	Status string       `json:"status"` // "would_install" | "already_tracked" | "skipped_local" | "failed"
	Error  string       `json:"error,omitempty"`
}

// importPlanResult is the unified outcome for one bootstrap source before rendering.
type importPlanResult struct {
	entry importPreviewEntry
}

// collectImportPlans clones each remote source once and classifies it without
// mutating the filesystem or manifest. One canonical traversal serves both
// human and JSON renderers — no duplicated clone loops.
func collectImportPlans(sources []string, cfg *Config) []importPlanResult {
	out := make([]importPlanResult, 0, len(sources))
	for _, src := range sources {
		if isLocalPath(src) {
			out = append(out, importPlanResult{entry: importPreviewEntry{
				Kind: KindSkill, Name: src, Source: src,
				Status: "skipped_local", Error: "local source not portable on this machine",
			}})
			continue
		}
		repo, ref, resPath, err := parseRepoArg(src, "", "")
		if err != nil {
			out = append(out, importPlanResult{entry: importPreviewEntry{Source: src, Status: "failed", Error: err.Error()}})
			continue
		}
		tmpDir, cerr := cloneRepo(repo, ref)
		if cerr != nil {
			out = append(out, importPlanResult{entry: importPreviewEntry{Source: src, Status: "failed", Error: redactError(cerr).Error()}})
			continue
		}
		var plans []resourcePlan
		if resPath != "" {
			plans, err = planSingleRepo(repo, resPath, tmpDir)
		} else {
			_, plans, err = planAllRepo(repo, tmpDir)
		}
		os.RemoveAll(tmpDir)
		if err != nil {
			out = append(out, importPlanResult{entry: importPreviewEntry{Source: src, Status: "failed", Error: err.Error()}})
			continue
		}
		for _, p := range plans {
			status := "would_install"
			if _, ok := findConfigResource(cfg, p.Kind, p.Name); ok {
				status = "already_tracked"
			}
			out = append(out, importPlanResult{entry: importPreviewEntry{
				Kind: p.Kind, Name: p.Name, Source: src, Dest: p.Dest, Status: status,
			}})
		}
		if len(plans) == 0 {
			out = append(out, importPlanResult{entry: importPreviewEntry{Source: src, Status: "failed", Error: "no resources found"}})
		}
	}
	return out
}

func runImportPreview(sources []string) error {
	if importPreviewJSON {
		return runImportPreviewJSON(sources)
	}
	cfg, err := LoadConfig(agentsDir)
	if err != nil {
		return err
	}
	results := collectImportPlans(sources, cfg)
	total := 0
	for _, r := range results {
		e := r.entry
		switch e.Status {
		case "failed":
			fmt.Printf("  - %s -> failed: %s\n", e.Source, e.Error)
		case "skipped_local":
			fmt.Printf("  - %s -> skipped (local source not portable on this machine)\n", e.Source)
		default:
			suffix := ""
			if e.Status == "already_tracked" {
				suffix = " (already tracked)"
			}
			fmt.Printf("  %s %q -> %s [%s]%s\n", e.Kind, e.Name, e.Dest, e.Source, suffix)
		}
		total++
	}
	fmt.Printf("%d resource(s) would be installed. Preview only — nothing changed. Re-run without --preview to apply.\n", total)
	return nil
}

func runImportPreviewJSON(sources []string) error {
	cfg, err := LoadConfig(agentsDir)
	if err != nil {
		return err
	}
	results := collectImportPlans(sources, cfg)
	entries := make([]importPreviewEntry, 0, len(results))
	for _, r := range results {
		entries = append(entries, r.entry)
	}
	if entries == nil {
		entries = []importPreviewEntry{}
	}
	out := struct {
		Entries []importPreviewEntry `json:"entries"`
		Count   int                  `json:"count"`
	}{Entries: entries, Count: len(entries)}
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	return enc.Encode(out)
}

func runImport(sources []string) error {
	cfg, err := LoadConfig(agentsDir)
	if err != nil {
		return err
	}
	var okCount, failCount, skipCount int
	for _, src := range sources {
		if isLocalPath(src) {
			fmt.Printf("Skipping local source %q (not portable on this machine)\n", src)
			skipCount++
			continue
		}
		arg := src
		if err := runImportOne(cfg, arg); err != nil {
			fmt.Printf("  \u2717 %s: %v\n", src, err)
			failCount++
			continue
		}
		okCount++
	}
	fmt.Println()
	fmt.Printf("Import done: %d installed, %d skipped (local), %d failed\n", okCount, skipCount, failCount)
	if okCount > 0 {
		printAddDone(okCount)
	}
	if failCount > 0 {
		return fmt.Errorf("%d source(s) failed to import", failCount)
	}
	return nil
}

func runImportOne(cfg *Config, arg string) error {
	if isLocalPath(arg) {
		return fmt.Errorf("local path %q is not portable", arg)
	}
	repo, ref, resPath, err := parseRepoArg(arg, "", "")
	if err != nil {
		return err
	}
	if hasCredentials(repo) {
		return fmt.Errorf("source URL must not contain credentials: %s", redactURL(repo))
	}
	if addLatestTag {
		if ref != "" {
			return fmt.Errorf("cannot combine --latest-tag with an explicit ref")
		}
		latest, err := resolveLatestTag(repo)
		if err != nil {
			return err
		}
		ref = latest
	}
	tmpDir, err := cloneRepo(repo, ref)
	if err != nil {
		return redactError(err)
	}
	defer os.RemoveAll(tmpDir)

	if resPath != "" {
		return addSinglePath(cfg, repo, ref, resPath, tmpDir)
	}
	return addAllKinds(cfg, repo, ref, tmpDir)
}
