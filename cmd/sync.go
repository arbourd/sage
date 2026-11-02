package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

// syncPreview is set by `sage sync --preview`: report drift without changing
// anything. That is the one and only preview spelling; no hyphenated "dry"
// flag is registered anywhere.
var syncPreview bool

// syncPreviewJSON is set by `sage sync --preview --json`: render the preview
// report as stable JSON rather than the human-readable table. It requires
// --preview and is validated in RunE before any clone or comparison.
var syncPreviewJSON bool

// testSyncClone lets tests observe (and count) the clones `sage sync` performs
// on its grouped remote path, so they can assert one clone per (repo, ref) and
// that a rejected selector list triggers no clone at all. It follows the
// testPreviewClone convention and is nil in production.
var testSyncClone func(repo, ref string) (string, error)

// resourceFilter decides whether a tracked resource participates in a sync
// run. Selectors compile to one filter that narrows the input set before any
// clone, copy, or manifest write; a nil filter leaves the set untouched.
type resourceFilter func(Resource) bool

// resourceSelector is the compiled form of the positional `sage sync`
// selectors. A selector selects a resource by name (compared through
// canonicalResourceName) or by source repo (compared through canonicalRepo
// after shorthand/host normalization); a resource is selected when any
// selector matches it either way. An empty selector selects everything, which
// is exactly the zero-arg behavior.
type resourceSelector struct {
	names map[string]bool
	repos map[string]bool
}

func (s *resourceSelector) empty() bool {
	return len(s.names) == 0 && len(s.repos) == 0
}

// matches reports whether r is selected. An empty selector matches every
// resource so the zero-arg path is unchanged.
func (s *resourceSelector) matches(r Resource) bool {
	if s.empty() {
		return true
	}
	if s.names[canonicalResourceName(r.Name)] {
		return true
	}
	return r.Repo != "" && s.repos[canonicalRepo(r.Repo)]
}

// trackedResources returns every resource `sage sync` manages (skills, agents,
// tasks, memories). Commands are not synced today and so are not selectable.
func trackedResources(cfg *Config) []Resource {
	all := make([]Resource, 0, len(cfg.Skills)+len(cfg.Agents)+len(cfg.Tasks)+len(cfg.Memories))
	all = append(all, cfg.Skills...)
	all = append(all, cfg.Agents...)
	all = append(all, cfg.Tasks...)
	all = append(all, cfg.Memories...)
	return all
}

// selectorRepo normalizes a repo selector so it compares equal to a tracked
// resource's Repo under canonicalRepo. It resolves the supported spellings —
// full URLs, the scheme-less dotted host form ("github.com/owner/repo"), and
// owner/repo shorthand with an optional third path segment — to a repo URL.
//
// The dotted host form is handled before shorthand parsing because
// parseGitHubShorthand would otherwise read "github.com" as the owner and
// yield "https://github.com/github.com/owner".
func selectorRepo(sel string) string {
	s := strings.TrimSpace(sel)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		return s
	}
	const host = "github.com/"
	if len(s) >= len(host) && strings.EqualFold(s[:len(host)], host) {
		if repoURL, _, ok := parseGitHubShorthand(s[len(host):]); ok {
			return repoURL
		}
		return s
	}
	if repoURL, _, ok := parseGitHubShorthand(s); ok {
		return repoURL
	}
	return s
}

func selectorHint(selectors []string, cfg *Config) string {
	var names []string
	for _, r := range trackedResources(cfg) {
		names = append(names, r.Name)
	}
	for _, raw := range selectors {
		if s := didYouMean(raw, names); s != "" {
			return s
		}
	}
	return ""
}

// compileSelectors compiles the positional selectors into a matcher. Each
// selector must match at least one tracked resource by name or by source repo;
// if any does not, a single error lists every unmatched selector and nothing
// has been mutated. An empty selector list yields an empty selector that
// matches everything.
func compileSelectors(selectors []string, cfg *Config) (*resourceSelector, error) {
	sel := &resourceSelector{names: map[string]bool{}, repos: map[string]bool{}}
	if len(selectors) == 0 {
		return sel, nil
	}

	resources := trackedResources(cfg)
	var unmatched []string
	for _, raw := range selectors {
		nameKey := canonicalResourceName(raw)
		repoKey := canonicalRepo(selectorRepo(raw))

		matchedName, matchedRepo := false, false
		for _, r := range resources {
			if canonicalResourceName(r.Name) == nameKey {
				matchedName = true
			}
			if r.Repo != "" && canonicalRepo(r.Repo) == repoKey {
				matchedRepo = true
			}
		}
		if matchedName {
			sel.names[nameKey] = true
		}
		if matchedRepo {
			sel.repos[repoKey] = true
		}
		if !matchedName && !matchedRepo {
			unmatched = append(unmatched, raw)
		}
	}

	if len(unmatched) > 0 {
		msg := fmt.Sprintf("unknown selector(s): %s", strings.Join(unmatched, ", "))
		if hint := selectorHint(unmatched, cfg); hint != "" {
			msg += hint
		}
		return nil, fmt.Errorf("%s", msg)
	}
	return sel, nil
}

var syncCmd = &cobra.Command{
	Use:               "sync [<selector>...]",
	Short:             "Re-fetch remotes and re-scan local sources (selectors narrow by name or repo)",
	ValidArgsFunction: completeResourceNames,
	// Selectors are positional: a name or a source repo (see compileSelectors).
	Args: cobra.ArbitraryArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if syncPreviewJSON && !syncPreview {
			return fmt.Errorf("--json requires --preview")
		}
		cfg, err := LoadConfig(agentsDir)
		if err != nil {
			return err
		}

		selector, err := compileSelectors(args, cfg)
		if err != nil {
			return err
		}

		total := len(cfg.Skills) + len(cfg.Agents) + len(cfg.Tasks) + len(cfg.Memories)
		if total == 0 {
			if len(cfg.ActiveProfiles) > 0 && !isGlobalAgentsDir(agentsDir) {
				return runLocalProfileSync(agentsDir, cfg, syncPreview, syncPreviewJSON, cmd.OutOrStdout())
			}
			fmt.Println("No resources in manifest. Use 'sage add' to add one.")
			fmt.Println()
			fmt.Println(emptyOnboardingHint())
			return nil
		}

		if syncPreview {
			if selector.empty() {
				return runSyncPreviewWithJSON(agentsDir, cfg, syncPreviewJSON)
			}
			return runSyncPreviewWithJSON(agentsDir, cfg, syncPreviewJSON, selector.matches)
		}

		var failed int
		var syncedCount int

		if selector.empty() && isGlobalAgentsDir(agentsDir) {
			if err := ensureRealSkillsDirsForSync(agentsDir); err != nil {
				fmt.Printf("✗ repairing skills directories: %s\n", err)
				failed++
			}
		}

		syncTargetDir := syncInstallRoot(agentsDir, cfg)
		if len(cfg.ActiveProfiles) > 0 {
			if err := seedCatalogFromActive(agentsDir, cfg); err != nil {
				fmt.Printf("✗ seeding catalog: %s\n", err)
				failed++
			}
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

		// Narrow the set to the selected resources before the local/remote
		// split, so unselected sources are neither re-scanned nor cloned. The
		// zero-arg path skips this entirely: no selector, no filtering, no
		// behavior change.
		if !selector.empty() {
			kept := make([]entry, 0, len(all))
			for _, e := range all {
				if selector.matches(e.res) {
					kept = append(kept, e)
				}
			}
			all = kept
		}

		// Separate local (symlinked) resources from remote (git) resources.
		type localKey string
		localGroups := make(map[localKey][]entry)
		var localOrder []localKey
		var remoteAll []entry

		for _, e := range all {
			if e.res.LocalPath != "" {
				k := localKey(portableLocalPath(e.res.LocalPath))
				if _, seen := localGroups[k]; !seen {
					localOrder = append(localOrder, k)
				}
				localGroups[k] = append(localGroups[k], e)
			} else {
				remoteAll = append(remoteAll, e)
			}
		}

		// --- Local resources ---
		for _, k := range localOrder {
			entries := localGroups[k]
			localDir := string(k)
			resolvedDir, rerr := resolveLocalPath(localDir)
			if rerr != nil || resolvedDir == "" {
				resolvedDir = localDir
			}
			fmt.Printf("Syncing local source %s ...\n", localDir)

			// Re-create symlinks for all known resources under this source.
			for _, e := range entries {
				fmt.Printf("  Linking %s %q ...\n", e.kind, e.res.Name)
				txns, err := syncLocalResource(syncTargetDir, e.kind, e.res, tracker)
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
						syncedCount++
					}
				}
			}
			// Discovery of resources that appeared since `sage add` is a
			// full-sync concern: a selective sync must visit exactly the
			// selected set, so it never adopts unselected siblings here.
			if !selector.empty() {
				continue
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

			kinds, err := detectKinds(resolvedDir)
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
			for _, k := range allResourceKinds {
				for _, p := range kinds[k] {
					if !tracked[p] {
						newItems = append(newItems, newItem{k, p})
					}
				}
			}

			var newBatch []batchItem
			portableDir := portableLocalPath(localDir)
			for _, it := range newItems {
				name := kindResourceName(it.kind, it.path, resolvedDir)
				if _, err := validateResourceName(name); err != nil {
					fmt.Printf("  warning: skipping unportable %s directory %q: %v\n", it.kind, name, err)
					continue
				}
				r := Resource{Name: name, LocalPath: portableDir, Path: it.path}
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
				if err := cfg.AddResource(b.Kind, r); err != nil {
					fmt.Printf("  ✗ %s\n", err)
					failed++
					continue
				}
				// undoInstall restores the config half of the transaction.
				undoInstall := func() {
					if hadPrevious {
						_ = cfg.AddResource(b.Kind, previous)
						return
					}
					_, _ = cfg.RemoveResource(b.Kind, name)
				}
				fmt.Printf("  New %s %q found, linking ...\n", b.Kind, name)
				txns, err := syncLocalResource(syncTargetDir, b.Kind, r, tracker)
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
					syncedCount++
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
				txns, err := syncResource(syncTargetDir, e.kind, e.res, tracker)
				if err != nil {
					fmt.Printf("  ✗ %s\n", redactError(err))
					failed++
				} else {
					if err := commitAll(txns); err != nil {
						fmt.Printf("  ✗ commit failed: %s\n", err)
						failed++
					} else {
						fmt.Printf("  ✓ %s\n", e.res.Name)
						syncedCount++
					}
				}
				continue
			}

			fmt.Printf("Cloning %s (for %d resources) ...\n", redactURL(k.repo), len(entries))
			clone := cloneRepo
			if testSyncClone != nil {
				clone = testSyncClone
			}
			tmpDir, err := clone(k.repo, k.ref)
			if err != nil {
				fmt.Printf("  ✗ clone failed: %s\n", redactError(err))
				failed += len(entries)
				continue
			}

			for _, e := range entries {
				fmt.Printf("  Syncing %s %q ...\n", e.kind, e.res.Name)
				txns, err := syncResourceFromDir(syncTargetDir, e.kind, tmpDir, e.res, tracker)
				if err != nil {
					fmt.Printf("    ✗ %s\n", redactError(err))
					failed++
				} else {
					if err := commitAll(txns); err != nil {
						fmt.Printf("    ✗ commit failed: %s\n", err)
						failed++
					} else {
						fmt.Printf("    ✓ %s\n", e.res.Name)
						syncedCount++
					}
				}
			}
			os.RemoveAll(tmpDir)
		}

		if len(cfg.ActiveProfiles) > 0 {
			if _, err := reconcileGlobalActiveProfiles(agentsDir, cfg, false); err != nil {
				fmt.Printf("✗ reconciling active profiles: %s\n", err)
				failed++
			}
		}

		if err := mirrorExistingSkills(agentsDir); err != nil {
			fmt.Printf("✗ mirroring existing skills to Gemini: %s\n", err)
			failed++
		}

		if selector.empty() && isGlobalAgentsDir(agentsDir) {
			if err := syncHostHarnesses(agentsDir, cmd.OutOrStdout()); err != nil {
				fmt.Printf("✗ syncing host harnesses: %s\n", err)
				failed++
			}
		}

		if failed > 0 {
			return fmt.Errorf("%d resource(s) failed to sync", failed)
		}
		if selector.empty() {
			touchLastSync(agentsDir, cfg)
		}
		printSyncDone(syncedCount)
		return nil
	},
}

func init() {
	syncCmd.Flags().BoolVar(&syncPreview, "preview", false, "report drift without changing anything (read-only; exit 1 on drift)")
	syncCmd.Flags().BoolVar(&syncPreviewJSON, "json", false, "output preview report as JSON (requires --preview)")
	rootCmd.AddCommand(syncCmd)
}
