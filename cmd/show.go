package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"
)

func newShowCmd(root *rootOptions) *cobra.Command {
	var asJSON bool
	var where bool
	var open bool

	cmd := &cobra.Command{
		Use:   "show [<name|selector>...]",
		Short: "Show installed resource info or open its directory",
		Long: `Show where an installed resource lives on disk.

With no arguments, list every tracked resource with its installed path.

  sage show

With a selector, show one resource's installed path and source:

  sage show cobra-viper
  sage show my-skill --where    # print only the path (for piping to an editor)

With --open, launch the resource in your editor/file browser ($EDITOR,
$VISUAL, or OS default):

  sage show cobra-viper --open`,
		Args:              cobra.ArbitraryArgs,
		ValidArgsFunction: completeShowNames(root),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := LoadConfig(root.agentsDir)
			if err != nil {
				return err
			}
			if len(args) == 0 {
				return runShowAll(root, cfg, asJSON)
			}
			return runShowOne(cmd.Context(), root, cfg, args, asJSON, where, open)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "output as JSON")
	cmd.Flags().BoolVar(&where, "where", false, "print only the installed path")
	cmd.Flags().BoolVar(&open, "open", false, "open the resource in $EDITOR or OS default")
	return cmd
}

type showEntry struct {
	Kind      ResourceKind `json:"kind"`
	Name      string       `json:"name"`
	Installed string       `json:"installed_path"`
	Source    string       `json:"source"`
	LocalPath string       `json:"local_path,omitempty"`
	Repo      string       `json:"repo,omitempty"`
	Path      string       `json:"path,omitempty"`
	Ref       string       `json:"ref,omitempty"`
}

func completeShowNames(root *rootOptions) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		cfg, err := LoadConfig(root.agentsDir)
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		lower := strings.ToLower(toComplete)
		var out []string
		for _, r := range allResources(cfg) {
			if toComplete == "" || strings.Contains(strings.ToLower(r.Name), lower) {
				out = append(out, r.Name)
			}
		}
		return out, cobra.ShellCompDirectiveNoFileComp
	}
}

func allResources(cfg *Config) []Resource {
	var all []Resource
	all = append(all, cfg.Skills...)
	all = append(all, cfg.Agents...)
	all = append(all, cfg.Tasks...)
	all = append(all, cfg.Memories...)
	all = append(all, cfg.Commands...)
	return all
}

func allResourcesWithKind(agentsDir string, cfg *Config) []showEntry {
	var out []showEntry
	collect := func(kind ResourceKind, resources []Resource) {
		for _, r := range resources {
			dest, _ := containedResourceDestination(agentsDir, kind, r.Name)
			if kind == KindMemory {
				// Prefer the variant that exists on disk.
				if _, err := os.Lstat(dest); err != nil {
					if _, err2 := os.Lstat(dest + ".md"); err2 == nil {
						dest = dest + ".md"
					}
				}
			}
			redactedRepo := redactURL(r.Repo)
			src := redactedRepo
			if r.LocalPath != "" {
				src = r.LocalPath
				if r.Path != "" && r.Path != "." {
					src = r.LocalPath + "/" + r.Path
				}
			} else if r.Path != "" && r.Path != "." {
				src = redactedRepo + "/" + r.Path
			}
			out = append(out, showEntry{
				Kind:      kind,
				Name:      r.Name,
				Installed: dest,
				Source:    src,
				LocalPath: r.LocalPath,
				Repo:      redactedRepo,
				Path:      r.Path,
				Ref:       r.Ref,
			})
		}
	}
	collect(KindSkill, cfg.Skills)
	collect(KindAgent, cfg.Agents)
	collect(KindTask, cfg.Tasks)
	collect(KindMemory, cfg.Memories)
	collect(KindCommand, cfg.Commands)
	return out
}

func runShowAll(root *rootOptions, cfg *Config, asJSON bool) error {
	out := root.stdout()
	entries := allResourcesWithKind(root.agentsDir, cfg)
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Kind != entries[j].Kind {
			return entries[i].Kind < entries[j].Kind
		}
		return entries[i].Name < entries[j].Name
	})
	if len(entries) == 0 {
		if asJSON {
			_, err := fmt.Fprintln(out, `{"entries":[],"count":0}`)
			return err
		}
		_, _ = fmt.Fprintln(out, "No resources in manifest. Use 'sage add' to add one.")
		root.infoln()
		root.infoln(emptyOnboardingHint())
		return nil
	}
	if asJSON {
		doc := struct {
			Entries []showEntry `json:"entries"`
			Count   int         `json:"count"`
		}{Entries: entries, Count: len(entries)}
		enc := json.NewEncoder(out)
		enc.SetEscapeHTML(false)
		return enc.Encode(doc)
	}
	for _, e := range entries {
		_, _ = fmt.Fprintf(out, "%s %q → %s\n", e.Kind, e.Name, e.Installed)
	}
	return nil
}

func runShowOne(ctx context.Context, root *rootOptions, cfg *Config, selectors []string, asJSON, where, open bool) error {
	entries := allResourcesWithKind(root.agentsDir, cfg)

	// Match by exact name (case-insensitive) or canonical name.
	matchEntry := func(sel string) []showEntry {
		var matched []showEntry
		for _, e := range entries {
			if strings.EqualFold(e.Name, sel) || canonicalResourceName(e.Name) == canonicalResourceName(sel) {
				matched = append(matched, e)
			}
		}
		return matched
	}

	var results []showEntry
	var unmatched []string
	for _, sel := range selectors {
		m := matchEntry(sel)
		if len(m) == 0 {
			unmatched = append(unmatched, sel)
			continue
		}
		results = append(results, m...)
	}

	if len(unmatched) > 0 {
		msg := fmt.Sprintf("unknown resource(s): %s", strings.Join(unmatched, ", "))
		var names []string
		for _, e := range entries {
			names = append(names, e.Name)
		}
		if hint := didYouMean(unmatched[0], names); hint != "" {
			msg += hint
		}
		return notFoundError(fmt.Errorf("%s", msg), "sage list")
	}

	if open {
		return openEntries(ctx, root, results)
	}
	out := root.stdout()
	if where {
		for _, r := range results {
			_, _ = fmt.Fprintln(out, r.Installed)
		}
		return nil
	}
	if asJSON {
		doc := struct {
			Entries []showEntry `json:"entries"`
			Count   int         `json:"count"`
		}{Entries: results, Count: len(results)}
		enc := json.NewEncoder(out)
		enc.SetEscapeHTML(false)
		return enc.Encode(doc)
	}
	for _, r := range results {
		_, _ = fmt.Fprintf(out, "%s %q\n", r.Kind, r.Name)
		_, _ = fmt.Fprintf(out, "  installed: %s\n", r.Installed)
		_, _ = fmt.Fprintf(out, "  source:    %s\n", r.Source)
		if r.Ref != "" {
			_, _ = fmt.Fprintf(out, "  ref:       %s\n", r.Ref)
		}
		// Report live status: is the installed path actually on disk?
		if fi, err := os.Lstat(r.Installed); err == nil {
			if fi.Mode()&os.ModeSymlink != 0 {
				if target, err := os.Readlink(r.Installed); err == nil {
					_, _ = fmt.Fprintf(out, "  live:      symlink → %s\n", target)
				}
			} else if fi.IsDir() {
				_, _ = fmt.Fprintf(out, "  live:      directory (%d entries)\n", countDirEntries(r.Installed))
			} else {
				_, _ = fmt.Fprintf(out, "  live:      file\n")
			}
		} else {
			_, _ = fmt.Fprintf(out, "  live:      not installed\n")
		}
	}
	return nil
}

func countDirEntries(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	return len(entries)
}

func openEntries(ctx context.Context, root *rootOptions, entries []showEntry) error {
	for _, e := range entries {
		// Prefer local source for local resources (the editable origin), otherwise installed path.
		target := e.Installed
		if e.LocalPath != "" {
			src := e.LocalPath
			if e.Path != "" && e.Path != "." {
				src = filepath.Join(e.LocalPath, filepath.FromSlash(e.Path))
			}
			if resolved, err := resolveLocalPath(e.LocalPath); err == nil && resolved != "" {
				if e.Path != "" && e.Path != "." {
					target = filepath.Join(resolved, filepath.FromSlash(e.Path))
				} else {
					target = resolved
				}
			} else {
				target = src
			}
		}
		if err := openPath(ctx, target); err != nil {
			return fmt.Errorf("opening %q: %w", e.Name, err)
		}
		root.infof("Opened %s %q → %s\n", e.Kind, e.Name, target)
	}
	return nil
}

// revealDir returns target when it is an existing directory, otherwise its
// parent directory so file browsers never execute non-directory targets.
func revealDir(target string) string {
	if fi, err := os.Stat(target); err == nil && fi.IsDir() {
		return target
	}
	return filepath.Dir(target)
}

// openRevealCommand returns the non-executing reveal command for goos.
// macOS uses `open -R` (never launches .app/.command bundles); Linux passes
// the containing directory to `xdg-open`.
func openRevealCommand(goos, target string) (string, []string) {
	if goos == "darwin" {
		return "open", []string{"-R", target}
	}
	return "xdg-open", []string{revealDir(target)}
}

func openPath(ctx context.Context, target string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	// Try $VISUAL / $EDITOR first so terminal editors work inside the same session.
	for _, envKey := range []string{"VISUAL", "EDITOR"} {
		if editor := strings.TrimSpace(os.Getenv(envKey)); editor != "" {
			parts := strings.Fields(editor)
			cmd := exec.CommandContext(ctx, parts[0], append(parts[1:], target)...)
			cmd.Stdin = os.Stdin
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			return cmd.Run()
		}
	}
	// Fall back to OS default opener (no shell invocation on Windows).
	return openPathOS(ctx, target)
}
