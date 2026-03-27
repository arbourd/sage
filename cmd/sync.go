package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var syncCmd = &cobra.Command{
	Use:   "sync",
	Short: "Sync all resources from the manifest",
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

		type entry struct {
			kind ResourceKind
			res  Resource
		}
		var all []entry
		for _, r := range cfg.Skills   { all = append(all, entry{KindSkill, r}) }
		for _, r := range cfg.Agents   { all = append(all, entry{KindAgent, r}) }
		for _, r := range cfg.Tasks    { all = append(all, entry{KindTask, r}) }
		for _, r := range cfg.Memories { all = append(all, entry{KindMemory, r}) }

		// Group by (repo, ref) so each repo is cloned at most once.
		type repoKey struct{ repo, ref string }
		groups := make(map[repoKey][]entry)
		var order []repoKey
		for _, e := range all {
			k := repoKey{e.res.Repo, e.res.Ref}
			if _, seen := groups[k]; !seen {
				order = append(order, k)
			}
			groups[k] = append(groups[k], e)
		}

		var failed int
		for _, k := range order {
			entries := groups[k]
			if len(entries) == 1 {
				e := entries[0]
				fmt.Printf("Syncing %s %q from %s ...\n", e.kind, e.res.Name, e.res.Repo)
				if err := syncResource(agentsDir, e.kind, e.res); err != nil {
					fmt.Printf("  ✗ %s\n", err)
					failed++
				} else {
					fmt.Printf("  ✓ %s\n", e.res.Name)
				}
				continue
			}

			fmt.Printf("Cloning %s (for %d resources) ...\n", k.repo, len(entries))
			tmpDir, err := cloneRepo(k.repo, k.ref)
			if err != nil {
				fmt.Printf("  ✗ clone failed: %s\n", err)
				failed += len(entries)
				continue
			}

			for _, e := range entries {
				fmt.Printf("  Syncing %s %q ...\n", e.kind, e.res.Name)
				if err := syncResourceFromDir(agentsDir, e.kind, tmpDir, e.res); err != nil {
					fmt.Printf("    ✗ %s\n", err)
					failed++
				} else {
					fmt.Printf("    ✓ %s\n", e.res.Name)
				}
			}
			os.RemoveAll(tmpDir)
		}

		if failed > 0 {
			return fmt.Errorf("%d resource(s) failed to sync", failed)
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(syncCmd)
}
