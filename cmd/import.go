package cmd

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

func newImportCmd(root *rootOptions) *cobra.Command {
	var preview bool
	var previewJSON bool

	cmd := &cobra.Command{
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
  -n, --preview       show what would install without changing anything
  --preview --json    machine-readable preview on stdout

Best-effort: one failing entry does not abort the others. Prints a summary
and exits non-zero when any entry fails.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if previewJSON && !preview {
				return usageErrorf("--json requires --preview")
			}
			data, err := readImportInput(cmd.InOrStdin(), args)
			if err != nil {
				return err
			}
			if len(strings.TrimSpace(string(data))) == 0 {
				if preview && previewJSON {
					return writeImportPreviewJSON(root.stdout(), nil)
				}
				root.infoln("# nothing to import: input is empty")
				return nil
			}
			sources, err := parseImportSources(data)
			if err != nil {
				return err
			}
			if len(sources) == 0 {
				if preview && previewJSON {
					return writeImportPreviewJSON(root.stdout(), nil)
				}
				root.infoln("# nothing to import: no sources found in input")
				return nil
			}
			if preview {
				return runImportPreview(cmd.Context(), root, sources, previewJSON)
			}
			return runImport(cmd.Context(), root, sources)
		},
	}
	cmd.Flags().BoolVarP(&preview, "preview", "n", false, "show what would install without changing anything")
	cmd.Flags().BoolVar(&previewJSON, "json", false, "output preview report as JSON (requires --preview)")
	return cmd
}

// readImportInput reads the bootstrap from a file, stdin ("-"), or stdin when
// no argument is given and stdin is piped. When run interactively with no
// argument and no piped input, it returns a usage error rather than blocking.
func readImportInput(stdin io.Reader, args []string) ([]byte, error) {
	if stdin == nil {
		stdin = os.Stdin
	}
	if len(args) == 0 {
		if f, ok := stdin.(*os.File); ok {
			info, err := f.Stat()
			if err != nil {
				return nil, err
			}
			if info.Mode()&os.ModeCharDevice != 0 {
				return nil, usageErrorf("no input file given; provide a path, \"-\", or pipe a bootstrap (e.g. sage export --json | sage import -)")
			}
		}
		return io.ReadAll(stdin)
	}
	if args[0] == "-" {
		return io.ReadAll(stdin)
	}
	data, err := os.ReadFile(args[0])
	if err != nil {
		// os.ReadFile echoes the argument verbatim; a URL-shaped argument can
		// carry a password, so redact before the error leaves this function.
		return nil, redactError(err)
	}
	return data, nil
}

// importSource holds one parsed bootstrap entry, keeping structured repo/path/ref
// separate so remote sub-paths are never concatenated into broken URLs.
type importSource struct {
	raw  string // local path or unparsed remote arg
	repo string
	path string
	ref  string
}

func (s importSource) target() string {
	if s.repo != "" {
		return s.repo
	}
	return s.raw
}

func (s importSource) display() string {
	t := redactURL(s.target())
	if s.path != "" && s.path != "." {
		t += " --path " + s.path
	}
	if s.ref != "" {
		t += " --ref " + s.ref
	}
	return t
}

// parseImportSources detects the bootstrap format (JSON vs shell) and returns
// the normalized source entries. Local entries are not filtered here so
// the preview can report them as skipped.
func parseImportSources(data []byte) ([]importSource, error) {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil, nil
	}
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return parseImportJSON(data)
	}
	return parseImportShell(data)
}

func parseImportJSON(data []byte) ([]importSource, error) {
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
		return nil, usageError(fmt.Errorf("parsing bootstrap JSON: %w", err))
	}
	var out []importSource
	for _, e := range doc.Entries {
		if e.LocalPath != "" {
			out = append(out, importSource{raw: e.LocalPath})
			continue
		}
		if e.Repo == "" {
			if e.InstallCmd != "" {
				src, ok, perr := parseImportShellLine(e.InstallCmd)
				if perr != nil {
					return nil, perr
				}
				if ok {
					out = append(out, src)
				}
			}
			continue
		}
		out = append(out, importSource{
			repo: e.Repo,
			path: e.Path,
			ref:  e.Ref,
		})
	}
	return out, nil
}

func parseImportShell(data []byte) ([]importSource, error) {
	var out []importSource
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		src, ok, err := parseImportShellLine(sc.Text())
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, src)
		}
	}
	return out, nil
}

func parseImportShellLine(rawLine string) (importSource, bool, error) {
	line := strings.TrimSpace(rawLine)
	if line == "" || strings.HasPrefix(line, "#") || !strings.HasPrefix(line, "sage add ") {
		return importSource{}, false, nil
	}
	tokens, err := splitShellTokens(strings.TrimSpace(strings.TrimPrefix(line, "sage add")))
	if err != nil {
		return importSource{}, false, usageErrorf("invalid bootstrap line %q: %v", line, err)
	}
	if len(tokens) == 0 {
		return importSource{}, false, nil
	}
	var src importSource
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		switch {
		case tok == "--path":
			if i+1 >= len(tokens) || tokens[i+1] == "" {
				return importSource{}, false, usageErrorf("missing value for --path in bootstrap line %q", line)
			}
			i++
			src.path = tokens[i]
		case strings.HasPrefix(tok, "--path="):
			val := strings.TrimPrefix(tok, "--path=")
			if val == "" {
				return importSource{}, false, usageErrorf("missing value for --path in bootstrap line %q", line)
			}
			src.path = val
		case tok == "--ref":
			if i+1 >= len(tokens) || tokens[i+1] == "" {
				return importSource{}, false, usageErrorf("missing value for --ref in bootstrap line %q", line)
			}
			i++
			src.ref = tokens[i]
		case strings.HasPrefix(tok, "--ref="):
			val := strings.TrimPrefix(tok, "--ref=")
			if val == "" {
				return importSource{}, false, usageErrorf("missing value for --ref in bootstrap line %q", line)
			}
			src.ref = val
		case strings.HasPrefix(tok, "-"):
			return importSource{}, false, usageErrorf("unexpected flag %q in bootstrap line %q", tok, line)
		case src.raw == "" && src.repo == "":
			src.raw = tok
		default:
			return importSource{}, false, usageErrorf("unexpected extra argument %q in bootstrap line %q", tok, line)
		}
	}
	if src.raw == "" {
		return importSource{}, false, usageErrorf("missing source argument in bootstrap line %q", line)
	}
	if src.path != "" || src.ref != "" {
		src.repo = src.raw
		src.raw = ""
	}
	return src, true, nil
}

// splitShellTokens splits a POSIX single-quoted shell argument list into
// unquoted tokens (matching shellQuote). It errors on an unterminated quote.
func splitShellTokens(s string) ([]string, error) {
	var tokens []string
	var cur strings.Builder
	inToken := false
	i := 0
	for i < len(s) {
		c := s[i]
		if c == ' ' || c == '\t' {
			if inToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inToken = false
			}
			i++
			continue
		}
		inToken = true
		if c == '\'' {
			i++
			closed := false
			for i < len(s) {
				if s[i] == '\'' {
					i++
					closed = true
					break
				}
				cur.WriteByte(s[i])
				i++
			}
			if !closed {
				return nil, errors.New("unterminated single quote")
			}
			continue
		}
		if c == '\\' && i+1 < len(s) {
			i++
			cur.WriteByte(s[i])
			i++
			continue
		}
		cur.WriteByte(c)
		i++
	}
	if inToken {
		tokens = append(tokens, cur.String())
	}
	return tokens, nil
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
func collectImportPlans(ctx context.Context, agentsDir string, sources []importSource, cfg *Config) ([]importPlanResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	out := make([]importPlanResult, 0, len(sources))
	for _, src := range sources {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		displaySrc := src.display()
		target := src.target()
		if isLocalPath(target) {
			out = append(out, importPlanResult{entry: importPreviewEntry{
				Kind: KindSkill, Name: target, Source: displaySrc,
				Status: "skipped_local", Error: "local source not portable on this machine",
			}})
			continue
		}
		repo, ref, resPath, err := parseRepoArg(target, src.ref, src.path)
		if err != nil {
			out = append(out, importPlanResult{entry: importPreviewEntry{Source: displaySrc, Status: "failed", Error: redactError(err).Error()}})
			continue
		}
		tmpDir, cerr := cloneRepoContext(ctx, repo, ref)
		if cerr != nil {
			if errors.Is(cerr, context.Canceled) || errors.Is(cerr, context.DeadlineExceeded) {
				return nil, cerr
			}
			out = append(out, importPlanResult{entry: importPreviewEntry{Source: displaySrc, Status: "failed", Error: redactError(cerr).Error()}})
			continue
		}
		var plans []resourcePlan
		if resPath != "" {
			plans, err = planSingleRepoIn(agentsDir, "", repo, resPath, tmpDir)
		} else {
			_, plans, err = planAllRepoIn(agentsDir, "", repo, tmpDir)
		}
		_ = os.RemoveAll(tmpDir)
		if err != nil {
			out = append(out, importPlanResult{entry: importPreviewEntry{Source: displaySrc, Status: "failed", Error: redactError(err).Error()}})
			continue
		}
		for _, p := range plans {
			status := "would_install"
			if _, ok := findConfigResource(cfg, p.Kind, p.Name); ok {
				status = "already_tracked"
			}
			out = append(out, importPlanResult{entry: importPreviewEntry{
				Kind: p.Kind, Name: p.Name, Source: displaySrc, Dest: p.Dest, Status: status,
			}})
		}
		if len(plans) == 0 {
			out = append(out, importPlanResult{entry: importPreviewEntry{Source: displaySrc, Status: "failed", Error: "no resources found"}})
		}
	}
	return out, nil
}

func runImportPreview(ctx context.Context, root *rootOptions, sources []importSource, asJSON bool) error {
	cfg, err := LoadConfig(root.agentsDir)
	if err != nil {
		return err
	}
	results, err := collectImportPlans(ctx, root.agentsDir, sources, cfg)
	if err != nil {
		return err
	}
	out := root.stdout()
	if asJSON {
		entries := make([]importPreviewEntry, 0, len(results))
		for _, r := range results {
			entries = append(entries, r.entry)
		}
		return writeImportPreviewJSON(out, entries)
	}
	total := 0
	for _, r := range results {
		e := r.entry
		switch e.Status {
		case "failed":
			_, _ = fmt.Fprintf(out, "  - %s -> failed: %s\n", e.Source, e.Error)
		case "skipped_local":
			_, _ = fmt.Fprintf(out, "  - %s -> skipped (local source not portable on this machine)\n", e.Source)
		default:
			suffix := ""
			if e.Status == "already_tracked" {
				suffix = " (already tracked)"
			}
			_, _ = fmt.Fprintf(out, "  %s %q -> %s [%s]%s\n", e.Kind, e.Name, e.Dest, e.Source, suffix)
		}
		total++
	}
	_, _ = fmt.Fprintf(out, "%d resource(s) would be installed. Preview only — nothing changed. Re-run without --preview to apply.\n", total)
	return nil
}

func writeImportPreviewJSON(w io.Writer, entries []importPreviewEntry) error {
	if entries == nil {
		entries = []importPreviewEntry{}
	}
	doc := struct {
		Entries []importPreviewEntry `json:"entries"`
		Count   int                  `json:"count"`
	}{Entries: entries, Count: len(entries)}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(doc)
}

func runImport(ctx context.Context, root *rootOptions, sources []importSource) error {
	if ctx == nil {
		ctx = context.Background()
	}
	unlock, lerr := acquireAndRecover(root, root.agentsDir)
	if lerr != nil {
		return lerr
	}
	defer unlock()
	cfg, err := LoadConfig(root.agentsDir)
	if err != nil {
		return err
	}
	var okCount, failCount, skipCount int
	for _, src := range sources {
		if err := ctx.Err(); err != nil {
			return err
		}
		if isLocalPath(src.target()) {
			root.infof("Skipping local source %q (not portable on this machine)\n", src.display())
			skipCount++
			continue
		}
		if err := runImportOne(ctx, root, cfg, src); err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			root.warnf("  \u2717 %s: %v\n", src.display(), redactError(err))
			failCount++
			continue
		}
		okCount++
	}
	root.infoln()
	root.infof("Import done: %d installed, %d skipped (local), %d failed\n", okCount, skipCount, failCount)
	if okCount > 0 {
		printAddDone(root, okCount)
	}
	if failCount > 0 {
		return fmt.Errorf("%d source(s) failed to import", failCount)
	}
	return nil
}

func runImportOne(ctx context.Context, root *rootOptions, cfg *Config, src importSource) error {
	target := src.target()
	if isLocalPath(target) {
		return usageErrorf("local path %q is not portable", target)
	}
	repo, ref, resPath, err := parseRepoArg(target, src.ref, src.path)
	if err != nil {
		return err
	}
	if hasCredentials(repo) {
		return usageErrorf("source URL must not contain credentials: %s", redactURL(repo))
	}
	tmpDir, err := cloneRepoContext(ctx, repo, ref)
	if err != nil {
		return redactError(err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	opts := &addOptions{root: root}
	if resPath != "" {
		return opts.addSinglePath(ctx, cfg, repo, ref, resPath, tmpDir)
	}
	return opts.addAllKinds(ctx, cfg, repo, ref, tmpDir)
}
