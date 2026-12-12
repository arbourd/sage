package cmd

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"text/tabwriter"

	"github.com/spf13/cobra"
)

func newListCmd(root *rootOptions) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List all managed resources",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := LoadConfig(root.agentsDir)
			if err != nil {
				return err
			}

			out := root.stdout()
			if asJSON {
				return printListJSON(out, cfg)
			}

			total := len(cfg.Skills) + len(cfg.Agents) + len(cfg.Tasks) + len(cfg.Memories) + len(cfg.Commands)
			if total == 0 {
				_, _ = fmt.Fprintln(out, "No resources in manifest. Use 'sage add' to add one.")
				root.infoln()
				root.infoln(emptyOnboardingHint())
				return nil
			}

			w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)

			printGroup(w, "Skills", cfg.Skills)
			printGroup(w, "Agents", cfg.Agents)
			printGroup(w, "Tasks", cfg.Tasks)
			printGroup(w, "Memories", cfg.Memories)
			printGroup(w, "Commands", cfg.Commands)

			if err := w.Flush(); err != nil {
				return err
			}
			root.infoln()
			root.infoln("  → sage show <name> to open · sage sync --preview to check drift")
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "output the manifest as JSON")
	return cmd
}

// emptyOnboardingHint is printed under every "No resources in manifest" empty
// state (list, sync, sync --preview — the global empty states). It turns the
// dead-end message into a one-copy-paste path to <60s "aha": a starter local
// or remote add. The function itself contains no IO — callers decide whether to
// print it (human mode) or suppress it (JSON mode) — so the manifest-empty
// message remains trivially greppable.
func emptyOnboardingHint() string {
	if local := localDiscoveryHint(); local != "" {
		return local + "\n\nOr try a remote starter:\n  sage add spf13/go-skills/go    # starter skills (preview first: sage add spf13/go-skills/go --preview)"
	}
	return "Get started:\n  sage add spf13/go-skills/go    # starter skills (preview first: sage add spf13/go-skills/go --preview)"
}

// localDiscoveryHint probes the current working directory for installable
// resources. When found it returns a 1-click "sage add ." hint so a user
// who already has local skills/agents in their checkout hits Aha without a
// network fetch. Empty string means nothing discoverable — the caller falls
// back to the remote starter. Errors are swallowed so a broken cwd never
// blocks the empty-state message.
func localDiscoveryHint() string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	kinds, err := detectKinds(cwd)
	if err != nil {
		return ""
	}
	summary := kindSummary(kinds)
	if summary == "" {
		return ""
	}
	return fmt.Sprintf("Found %s in the current directory — try:\n  sage add . --preview  # preview without writing\n  sage add .             # install", summary)
}

// listOutput is the stable machine-readable shape of `sage list --json`. Every
// resource kind is always present, as an empty array when empty, so consumers
// can index a kind without a nil check. The schema is additive-only: new keys
// may appear, existing keys keep their name, type, and meaning.
type listOutput struct {
	Skills   []listEntry `json:"skills"`
	Agents   []listEntry `json:"agents"`
	Tasks    []listEntry `json:"tasks"`
	Memories []listEntry `json:"memories"`
	Commands []listEntry `json:"commands"`
}

// listEntry is one resource in the JSON output. Field names mirror the
// manifest's stable snake_case keys. Local resources set local_path with an
// empty repo; remote resources set repo with an empty local_path. Ref is an
// empty string when unset, never the table's "(default)" or "(local)" labels.
type listEntry struct {
	Name      string `json:"name"`
	Repo      string `json:"repo"`
	Path      string `json:"path"`
	Ref       string `json:"ref"`
	LocalPath string `json:"local_path"`
}

// printListJSON writes the manifest as one compact JSON document followed by a
// newline. Entries are sorted by name within each kind, matching the table.
func printListJSON(w io.Writer, cfg *Config) error {
	out := listOutput{
		Skills:   toEntries(cfg.Skills),
		Agents:   toEntries(cfg.Agents),
		Tasks:    toEntries(cfg.Tasks),
		Memories: toEntries(cfg.Memories),
		Commands: toEntries(cfg.Commands),
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(out)
}

// toEntries converts a resource slice into JSON entries sorted by name. The
// result is always non-nil so an empty kind marshals as [] rather than null.
func toEntries(resources []Resource) []listEntry {
	entries := make([]listEntry, 0, len(resources))
	for _, r := range resources {
		entries = append(entries, listEntry{
			Name:      r.Name,
			Repo:      redactURL(r.Repo),
			Path:      r.Path,
			Ref:       r.Ref,
			LocalPath: r.LocalPath,
		})
	}
	slices.SortFunc(entries, func(a, b listEntry) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return entries
}

func printGroup(w *tabwriter.Writer, label string, resources []Resource) {
	if len(resources) == 0 {
		return
	}

	slices.SortFunc(resources, func(a, b Resource) int {
		return cmp.Compare(a.Name, b.Name)
	})

	_, _ = fmt.Fprintf(w, "\n%s:\n", label)
	_, _ = fmt.Fprintln(w, "  NAME\tSOURCE\tPATH\tREF")
	for _, r := range resources {
		source := redactURL(r.Repo)
		ref := r.Ref
		if r.LocalPath != "" {
			source = r.LocalPath
			ref = "(local)"
		} else if ref == "" {
			ref = "(default)"
		}
		_, _ = fmt.Fprintf(w, "  %s\t%s\t%s\t%s\n", r.Name, source, r.Path, ref)
	}
}
