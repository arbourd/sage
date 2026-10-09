package cmd

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"text/tabwriter"

	"github.com/spf13/cobra"
)

var listJSON bool

var listCmd = &cobra.Command{
	Use:   "list",
	Short: "List all managed resources",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := LoadConfig(agentsDir)
		if err != nil {
			return err
		}

		if listJSON {
			return printJSON(cfg)
		}

		total := len(cfg.Skills) + len(cfg.Agents) + len(cfg.Tasks) + len(cfg.Memories)
		if total == 0 {
			fmt.Println("No resources in manifest. Use 'sage add' to add one.")
			return nil
		}

		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)

		printGroup(w, "Skills", cfg.Skills)
		printGroup(w, "Agents", cfg.Agents)
		printGroup(w, "Tasks", cfg.Tasks)
		printGroup(w, "Memories", cfg.Memories)

		return w.Flush()
	},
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

// printJSON writes the manifest as one compact JSON document followed by a
// newline. Entries are sorted by name within each kind, matching the table.
func printJSON(cfg *Config) error {
	out := listOutput{
		Skills:   toEntries(cfg.Skills),
		Agents:   toEntries(cfg.Agents),
		Tasks:    toEntries(cfg.Tasks),
		Memories: toEntries(cfg.Memories),
		Commands: toEntries(cfg.Commands),
	}
	enc := json.NewEncoder(os.Stdout)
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
			Repo:      r.Repo,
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

	fmt.Fprintf(w, "\n%s:\n", label)
	fmt.Fprintln(w, "  NAME\tSOURCE\tPATH\tREF")
	for _, r := range resources {
		source := redactURL(r.Repo)
		ref := r.Ref
		if r.LocalPath != "" {
			source = r.LocalPath
			ref = "(local)"
		} else if ref == "" {
			ref = "(default)"
		}
		fmt.Fprintf(w, "  %s\t%s\t%s\t%s\n", r.Name, source, r.Path, ref)
	}
}

func init() {
	listCmd.Flags().BoolVar(&listJSON, "json", false, "output the manifest as JSON")
	rootCmd.AddCommand(listCmd)
}
