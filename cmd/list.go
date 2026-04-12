package cmd

import (
	"cmp"
	"fmt"
	"os"
	"slices"
	"text/tabwriter"

	"github.com/spf13/cobra"
)

var listCmd = &cobra.Command{
	Use:   "list",
	Short: "List all managed resources",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := LoadConfig(agentsDir)
		if err != nil {
			return err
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
		source := r.Repo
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
	rootCmd.AddCommand(listCmd)
}
