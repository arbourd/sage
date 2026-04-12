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

		// Separate local (symlinked) resources from remote (git) resources.
		type localKey string
		localGroups := make(map[localKey][]entry)
		var localOrder []localKey
		var remoteAll []entry

		for _, e := range all {
			if e.res.LocalPath != "" {
				k := localKey(e.res.LocalPath)
				if _, seen := localGroups[k]; !seen {
					localOrder = append(localOrder, k)
				}
				localGroups[k] = append(localGroups[k], e)
			} else {
				remoteAll = append(remoteAll, e)
			}
		}

		var failed int
		configDirty := false

		// --- Local resources ---
		for _, k := range localOrder {
			entries := localGroups[k]
			localDir := string(k)
			fmt.Printf("Syncing local source %s ...\n", localDir)

			// Re-create symlinks for all known resources under this source.
			for _, e := range entries {
				fmt.Printf("  Linking %s %q ...\n", e.kind, e.res.Name)
				if err := syncLocalResource(agentsDir, e.kind, e.res); err != nil {
					fmt.Printf("    ✗ %s\n", err)
					failed++
				} else {
					fmt.Printf("    ✓ %s\n", e.res.Name)
				}
			}

			// Re-scan for resources that were added since the last `sage add`.
			// Only do this when we have "container" entries (path != "."),
			// meaning the whole directory was originally registered.
			hasContainer := false
			for _, e := range entries {
				if e.res.Path != "." && e.res.Path != "" {
					hasContainer = true
					break
				}
			}
			if !hasContainer {
				continue
			}

			kinds, err := detectKinds(localDir)
			if err != nil {
				fmt.Printf("  ✗ re-scan failed: %s\n", err)
				failed++
				continue
			}

			// Build the set of paths already tracked for this source.
			tracked := make(map[string]bool)
			for _, e := range entries {
				tracked[e.res.Path] = true
			}

			type newItem struct {
				kind ResourceKind
				path string
			}
			var newItems []newItem
			for _, p := range kinds[KindSkill]   { if !tracked[p] { newItems = append(newItems, newItem{KindSkill, p}) } }
			for _, p := range kinds[KindAgent]   { if !tracked[p] { newItems = append(newItems, newItem{KindAgent, p}) } }
			for _, p := range kinds[KindTask]    { if !tracked[p] { newItems = append(newItems, newItem{KindTask, p}) } }
			for _, p := range kinds[KindMemory]  { if !tracked[p] { newItems = append(newItems, newItem{KindMemory, p}) } }
			for _, p := range kinds[KindCommand] { if !tracked[p] { newItems = append(newItems, newItem{KindCommand, p}) } }

			for _, it := range newItems {
				name := resourceName(it.kind, it.path, localDir)
				r := Resource{Name: name, LocalPath: localDir, Path: it.path}
				addToConfig(cfg, it.kind, r)
				configDirty = true
				fmt.Printf("  New %s %q found, linking ...\n", it.kind, name)
				if err := syncLocalResource(agentsDir, it.kind, r); err != nil {
					fmt.Printf("    ✗ %s\n", err)
					failed++
				} else {
					fmt.Printf("    ✓ %s\n", name)
				}
			}
		}

		// --- Remote resources ---
		// Group by (repo, ref) so each repo is cloned at most once.
		type repoKey struct{ repo, ref string }
		groups := make(map[repoKey][]entry)
		var order []repoKey
		for _, e := range remoteAll {
			k := repoKey{e.res.Repo, e.res.Ref}
			if _, seen := groups[k]; !seen {
				order = append(order, k)
			}
			groups[k] = append(groups[k], e)
		}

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

		if configDirty {
			if err := cfg.Save(agentsDir); err != nil {
				return fmt.Errorf("saving manifest: %w", err)
			}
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
