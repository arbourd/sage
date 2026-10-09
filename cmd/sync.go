package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

// syncPreview is set by `sage sync --preview`: report drift without changing
// anything. That is the one and only dry-run spelling; no hyphenated "dry"
// flag is registered anywhere.
var syncPreview bool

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

		if syncPreview {
			return runSyncPreview(agentsDir, cfg)
		}

		tracker := newSkillManifestCollisionTracker()

		type entry struct {
			kind ResourceKind
			res  Resource
		}
		var all []entry
		for _, r := range cfg.Skills {
			all = append(all, entry{KindSkill, r})
		}
		for _, r := range cfg.Agents {
			all = append(all, entry{KindAgent, r})
		}
		for _, r := range cfg.Tasks {
			all = append(all, entry{KindTask, r})
		}
		for _, r := range cfg.Memories {
			all = append(all, entry{KindMemory, r})
		}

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

		// --- Local resources ---
		for _, k := range localOrder {
			entries := localGroups[k]
			localDir := string(k)
			fmt.Printf("Syncing local source %s ...\n", localDir)

			// Re-create symlinks for all known resources under this source.
			for _, e := range entries {
				fmt.Printf("  Linking %s %q ...\n", e.kind, e.res.Name)
				txns, err := syncLocalResource(agentsDir, e.kind, e.res, tracker)
				if err != nil {
					// Install roots are independent: keep whatever linked successfully.
					_ = commitAll(txns)
					fmt.Printf("    ✗ %s\n", err)
					failed++
				} else {
					if err := commitAll(txns); err != nil {
						fmt.Printf("    ✗ commit failed: %s\n", err)
						failed++
					} else {
						fmt.Printf("    ✓ %s\n", e.res.Name)
					}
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
			for _, p := range kinds[KindSkill] {
				if !tracked[p] {
					newItems = append(newItems, newItem{KindSkill, p})
				}
			}
			for _, p := range kinds[KindAgent] {
				if !tracked[p] {
					newItems = append(newItems, newItem{KindAgent, p})
				}
			}
			for _, p := range kinds[KindTask] {
				if !tracked[p] {
					newItems = append(newItems, newItem{KindTask, p})
				}
			}
			for _, p := range kinds[KindMemory] {
				if !tracked[p] {
					newItems = append(newItems, newItem{KindMemory, p})
				}
			}
			for _, p := range kinds[KindCommand] {
				if !tracked[p] {
					newItems = append(newItems, newItem{KindCommand, p})
				}
			}

			var newBatch []batchItem
			for _, it := range newItems {
				name := resourceName(it.kind, it.path, localDir)
				if _, err := validateResourceName(name); err != nil {
					fmt.Printf("  warning: skipping unportable %s directory %q: %v\n", it.kind, name, err)
					continue
				}
				r := Resource{Name: name, LocalPath: localDir, Path: it.path}
				newBatch = append(newBatch, batchItem{Kind: it.kind, Resource: r})
			}

			// Reject colliding entries up front (both sides of a within-batch
			// collision) while still syncing the source's unrelated new resources.
			accepted, rejectedErrs := partitionBatch(cfg, newBatch)
			for _, rerr := range rejectedErrs {
				fmt.Printf("  ✗ %s\n", rerr)
				failed++
			}
			for _, b := range accepted {
				r := b.Resource
				name := r.Name
				previous, hadPrevious := findConfigResource(cfg, b.Kind, name)
				if err := addToConfig(cfg, b.Kind, r); err != nil {
					fmt.Printf("  ✗ %s\n", err)
					failed++
					continue
				}
				// undoInstall restores the config half of the transaction.
				undoInstall := func() {
					if hadPrevious {
						_ = addToConfig(cfg, b.Kind, previous)
						return
					}
					removeFromConfig(cfg, b.Kind, name)
				}
				fmt.Printf("  New %s %q found, linking ...\n", b.Kind, name)
				txns, err := syncLocalResource(agentsDir, b.Kind, r, tracker)
				if err != nil {
					fmt.Printf("    ✗ %s\n", err)
					failed++
					if len(txns) == 0 {
						// Nothing installed on any root; do not persist an entry.
						undoInstall()
						continue
					}
					// Install roots are independent: keep whatever installed and
					// record it, so a partial install is tracked, not orphaned.
					// Save first: a failed save must not leave a committed link.
					if serr := cfg.Save(agentsDir); serr != nil {
						_ = rollbackAll(txns)
						undoInstall()
						fmt.Printf("    ✗ saving manifest: %s\n", serr)
						failed++
						continue
					}
					if cerr := commitAll(txns); cerr != nil {
						fmt.Printf("    ✗ commit failed: %s\n", cerr)
						failed++
					}
					continue
				}
				if err := cfg.Save(agentsDir); err != nil {
					// Nothing was persisted, so undo the filesystem half too.
					_ = rollbackAll(txns)
					undoInstall()
					fmt.Printf("    ✗ saving manifest: %s\n", err)
					failed++
					continue
				}
				if err := commitAll(txns); err != nil {
					fmt.Printf("    ✗ commit failed: %s\n", err)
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
				fmt.Printf("Syncing %s %q from %s ...\n", e.kind, e.res.Name, redactURL(e.res.Repo))
				txns, err := syncResource(agentsDir, e.kind, e.res, tracker)
				if err != nil {
					fmt.Printf("  ✗ %s\n", redactError(err))
					failed++
				} else {
					if err := commitAll(txns); err != nil {
						fmt.Printf("  ✗ commit failed: %s\n", err)
						failed++
					} else {
						fmt.Printf("  ✓ %s\n", e.res.Name)
					}
				}
				continue
			}

			fmt.Printf("Cloning %s (for %d resources) ...\n", redactURL(k.repo), len(entries))
			tmpDir, err := cloneRepo(k.repo, k.ref)
			if err != nil {
				fmt.Printf("  ✗ clone failed: %s\n", redactError(err))
				failed += len(entries)
				continue
			}

			for _, e := range entries {
				fmt.Printf("  Syncing %s %q ...\n", e.kind, e.res.Name)
				txns, err := syncResourceFromDir(agentsDir, e.kind, tmpDir, e.res, tracker)
				if err != nil {
					fmt.Printf("    ✗ %s\n", redactError(err))
					failed++
				} else {
					if err := commitAll(txns); err != nil {
						fmt.Printf("    ✗ commit failed: %s\n", err)
						failed++
					} else {
						fmt.Printf("    ✓ %s\n", e.res.Name)
					}
				}
			}
			os.RemoveAll(tmpDir)
		}

		if err := mirrorExistingSkills(agentsDir); err != nil {
			fmt.Printf("✗ mirroring existing skills to Gemini: %s\n", err)
			failed++
		}

		if failed > 0 {
			return fmt.Errorf("%d resource(s) failed to sync", failed)
		}
		return nil
	},
}

func init() {
	syncCmd.Flags().BoolVar(&syncPreview, "preview", false, "report drift without changing anything (read-only; exits 1 when drift is found)")
	rootCmd.AddCommand(syncCmd)
}
