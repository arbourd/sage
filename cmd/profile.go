package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
)

const profileManagedMarkerFile = ".sage-profile-links"

var (
	profileJSON    bool
	profilePreview bool
	profileAuto    bool
	profileGlobal  bool
	profileQuiet   bool
)

// ProfileDiffEntry describes one resource link or prune operation during
// `sage profile use` or `sage profile clear`.
type ProfileDiffEntry struct {
	Action  string       `json:"action"` // "link", "prune", "unchanged", "skip"
	Kind    ResourceKind `json:"kind"`
	Name    string       `json:"name"`
	Source  string       `json:"source,omitempty"`
	Target  string       `json:"target"`
	Warning string       `json:"warning,omitempty"`
}

// ProfileUseReport is the structured result for `sage profile use` and `clear`.
type ProfileUseReport struct {
	Scope            string             `json:"scope"` // "local" or "global"
	AgentsDir        string             `json:"agents_dir"`
	Requested        []string           `json:"requested_profiles"`
	ExpandedProfiles []string           `json:"expanded_profiles"`
	Preview          bool               `json:"preview,omitempty"`
	Linked           int                `json:"linked"`
	Pruned           int                `json:"pruned"`
	Unchanged        int                `json:"unchanged"`
	Skipped          int                `json:"skipped,omitempty"`
	Changes          []ProfileDiffEntry `json:"changes"`
}

// ProfileListEntry is one row in `sage profile list`.
type ProfileListEntry struct {
	Name         string   `json:"name"`
	Description  string   `json:"description,omitempty"`
	Includes     []string `json:"includes,omitempty"`
	SkillsCount  int      `json:"skills_count"`
	AgentsCount  int      `json:"agents_count"`
	DetectRules  []string `json:"detect_rules,omitempty"`
	ActiveGlobal bool     `json:"active_global"`
	ActiveLocal  bool     `json:"active_local"`
}

// ProfileShowReport is the structured output of `sage profile show <name>`.
type ProfileShowReport struct {
	Name             string   `json:"name"`
	Description      string   `json:"description,omitempty"`
	Includes         []string `json:"includes,omitempty"`
	ExpandedProfiles []string `json:"expanded_profiles"`
	DetectFiles      []string `json:"detect_files,omitempty"`
	DetectGrep       []string `json:"detect_grep,omitempty"`
	Skills           []string `json:"skills"`
	Agents           []string `json:"agents"`
	Tasks            []string `json:"tasks,omitempty"`
	Memories         []string `json:"memories,omitempty"`
}

// ProfileDetectReport is the structured output of `sage profile detect`.
type ProfileDetectReport struct {
	Directory        string                  `json:"directory"`
	MatchedProfiles  []string                `json:"matched_profiles"`
	ExpandedProfiles []string                `json:"expanded_profiles"`
	Matches          []ProfileDetectionMatch `json:"matches"`
}

var profileCmd = &cobra.Command{
	Use:   "profile",
	Short: "Manage profile-scoped skill and agent loading",
	Long: `Manage profile-scoped skill and agent loading across global (~/.agents)
and project-local (./.agents) workspaces.

Examples:
  sage profile list
  sage profile show game-dev
  sage profile detect
  sage profile use game-dev --preview
  sage profile use --auto
  sage profile use core --global`,
}

var profileListCmd = &cobra.Command{
	Use:   "list",
	Short: "List all available profiles and their resource counts",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		globalDir := resolveGlobalAgentsDir()
		globalCfg, err := LoadConfig(globalDir)
		if err != nil {
			return err
		}
		localCfg, _ := LoadConfig(".agents")

		entries := buildProfileListEntries(globalCfg, localCfg)
		out := cmd.OutOrStdout()
		if profileJSON {
			return writeJSON(out, entries)
		}
		if len(entries) == 0 {
			fmt.Fprintln(out, "No profiles defined in manifest.")
			return nil
		}

		w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "PROFILE\tINCLUDES\tSKILLS\tAGENTS\tACTIVE\tDESCRIPTION")
		for _, e := range entries {
			inc := "-"
			if len(e.Includes) > 0 {
				inc = strings.Join(e.Includes, ",")
			}
			active := "-"
			switch {
			case e.ActiveGlobal && e.ActiveLocal:
				active = "global,local"
			case e.ActiveGlobal:
				active = "global"
			case e.ActiveLocal:
				active = "local"
			}
			fmt.Fprintf(w, "%s\t%s\t%d\t%d\t%s\t%s\n",
				e.Name, inc, e.SkillsCount, e.AgentsCount, active, e.Description)
		}
		return w.Flush()
	},
}

var profileShowCmd = &cobra.Command{
	Use:               "show <profile>",
	Short:             "Show skills, agents, and detection criteria for a profile",
	Args:              cobra.ExactArgs(1),
	ValidArgsFunction: completeProfileNames,
	RunE: func(cmd *cobra.Command, args []string) error {
		globalDir := resolveGlobalAgentsDir()
		cfg, err := LoadConfig(globalDir)
		if err != nil {
			return err
		}
		validated, err := cfg.ValidateProfiles(args[:1])
		if err != nil {
			return err
		}
		name := validated[0]
		spec, _ := lookupProfileSpec(cfg.Profiles, name)
		expanded := cfg.ExpandProfiles([]string{name})

		report := ProfileShowReport{
			Name:             name,
			Description:      spec.Description,
			Includes:         spec.Includes,
			ExpandedProfiles: expanded,
			DetectFiles:      spec.DetectFiles,
			DetectGrep:       spec.DetectGrep,
			Skills:           resourceNames(cfg.FilterResourcesByProfiles(KindSkill, []string{name})),
			Agents:           cfg.ProfileAgentNames([]string{name}),
			Tasks:            resourceNames(cfg.FilterResourcesByProfiles(KindTask, []string{name})),
			Memories:         resourceNames(cfg.FilterResourcesByProfiles(KindMemory, []string{name})),
		}

		out := cmd.OutOrStdout()
		if profileJSON {
			return writeJSON(out, report)
		}

		fmt.Fprintf(out, "Profile: %s\n", report.Name)
		if report.Description != "" {
			fmt.Fprintf(out, "  Description: %s\n", report.Description)
		}
		if len(report.Includes) > 0 {
			fmt.Fprintf(out, "  Includes:    %s (expanded: %s)\n", strings.Join(report.Includes, ", "), strings.Join(report.ExpandedProfiles, ", "))
		}
		if len(report.DetectFiles) > 0 {
			fmt.Fprintf(out, "  DetectFiles: %s\n", strings.Join(report.DetectFiles, ", "))
		}
		if len(report.DetectGrep) > 0 {
			fmt.Fprintf(out, "  DetectGrep:  %s\n", strings.Join(report.DetectGrep, ", "))
		}
		fmt.Fprintf(out, "  Skills (%d): %s\n", len(report.Skills), strings.Join(report.Skills, ", "))
		fmt.Fprintf(out, "  Agents (%d): %s\n", len(report.Agents), strings.Join(report.Agents, ", "))
		return nil
	},
}

var profileDetectCmd = &cobra.Command{
	Use:   "detect [dir]",
	Short: "Detect matching profiles for a project directory",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		targetDir := "."
		if len(args) == 1 {
			targetDir = args[0]
		}
		absDir, err := filepath.Abs(targetDir)
		if err != nil {
			absDir = filepath.Clean(targetDir)
		}

		globalDir := resolveGlobalAgentsDir()
		cfg, err := LoadConfig(globalDir)
		if err != nil {
			return err
		}

		matches, err := cfg.DetectProfiles(absDir)
		if err != nil {
			return err
		}
		var matchedNames []string
		for _, m := range matches {
			matchedNames = append(matchedNames, m.Profile)
		}
		expanded := cfg.ExpandProfiles(matchedNames)

		report := ProfileDetectReport{
			Directory:        absDir,
			MatchedProfiles:  matchedNames,
			ExpandedProfiles: expanded,
			Matches:          matches,
		}

		out := cmd.OutOrStdout()
		if profileJSON {
			return writeJSON(out, report)
		}
		if len(matches) == 0 {
			fmt.Fprintf(out, "No profiles detected in %s.\n", absDir)
			return nil
		}
		fmt.Fprintf(out, "Detected profiles in %s: %s (expanded: %s)\n",
			absDir, strings.Join(matchedNames, ", "), strings.Join(expanded, ", "))
		for _, m := range matches {
			fmt.Fprintf(out, "  ✓ %-12s (%s)\n", m.Profile, strings.Join(m.Reasons, "; "))
		}
		return nil
	},
}

var profileUseCmd = &cobra.Command{
	Use:               "use [<profile>...]",
	Short:             "Activate one or more profiles in ./.agents (or ~/.agents with --global)",
	Args:              cobra.ArbitraryArgs,
	ValidArgsFunction: completeProfileNames,
	RunE: func(cmd *cobra.Command, args []string) error {
		globalDir := resolveGlobalAgentsDir()
		globalCfg, err := LoadConfig(globalDir)
		if err != nil {
			return err
		}

		requested := args
		if profileAuto {
			if len(requested) > 0 {
				return fmt.Errorf("cannot combine positional profile names with --auto")
			}
			// If ./.agents/sage.yaml already declares active_profiles, honor it first.
			if localCfg, lerr := LoadConfig(".agents"); lerr == nil && len(localCfg.ActiveProfiles) > 0 {
				requested = localCfg.ActiveProfiles
			} else {
				matches, derr := globalCfg.DetectProfiles(".")
				if derr != nil {
					return derr
				}
				for _, m := range matches {
					requested = append(requested, m.Profile)
				}
			}
			if len(requested) == 0 {
				if profileQuiet {
					return nil
				}
				if profileJSON {
					return writeJSON(cmd.OutOrStdout(), ProfileUseReport{
						Scope:     "local",
						AgentsDir: ".agents",
						Preview:   profilePreview,
						Changes:   []ProfileDiffEntry{},
					})
				}
				fmt.Fprintln(cmd.OutOrStdout(), "No matching profiles detected for current directory.")
				return nil
			}
		}

		validated, err := globalCfg.ValidateProfiles(requested)
		if err != nil {
			return err
		}

		if profileGlobal {
			return executeGlobalProfileUse(globalDir, globalCfg, validated, profilePreview, profileJSON, profileQuiet, cmd.OutOrStdout())
		}
		targetLocalDir := ".agents"
		if cmd.Root().PersistentFlags().Changed("agents-dir") && !isGlobalAgentsDir(agentsDir) {
			targetLocalDir = agentsDir
		}
		return executeLocalProfileUse(globalDir, globalCfg, targetLocalDir, validated, profilePreview, profileJSON, profileQuiet, cmd.OutOrStdout())
	},
}

var profileClearCmd = &cobra.Command{
	Use:   "clear",
	Short: "Clear active profiles in ./.agents (or restore all global resources with --global)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		globalDir := resolveGlobalAgentsDir()
		globalCfg, err := LoadConfig(globalDir)
		if err != nil {
			return err
		}
		if profileGlobal {
			return executeGlobalProfileClear(globalDir, globalCfg, profilePreview, profileJSON, cmd.OutOrStdout())
		}
		targetLocalDir := ".agents"
		if cmd.Root().PersistentFlags().Changed("agents-dir") && !isGlobalAgentsDir(agentsDir) {
			targetLocalDir = agentsDir
		}
		return executeLocalProfileClear(targetLocalDir, profilePreview, profileJSON, cmd.OutOrStdout())
	},
}

var profileInitHookCmd = &cobra.Command{
	Use:   "init-hook",
	Short: "Install a git post-checkout hook for automatic Orca worktree profile materialization",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return installGitPostCheckoutHook(".", profilePreview, profileJSON, cmd.OutOrStdout())
	},
}

func init() {
	profileListCmd.Flags().BoolVar(&profileJSON, "json", false, "output as JSON")
	profileShowCmd.Flags().BoolVar(&profileJSON, "json", false, "output as JSON")
	profileDetectCmd.Flags().BoolVar(&profileJSON, "json", false, "output as JSON")

	profileUseCmd.Flags().BoolVar(&profileAuto, "auto", false, "auto-detect profiles from current directory or .agents/sage.yaml")
	profileUseCmd.Flags().BoolVar(&profileGlobal, "global", false, "apply profile filter to global ~/.agents instead of ./.agents")
	profileUseCmd.Flags().BoolVarP(&profilePreview, "preview", "n", false, "show link/prune changes without modifying disk")
	profileUseCmd.Flags().BoolVar(&profileJSON, "json", false, "output report as JSON")
	profileUseCmd.Flags().BoolVarP(&profileQuiet, "quiet", "q", false, "suppress non-error output")

	profileClearCmd.Flags().BoolVar(&profileGlobal, "global", false, "clear global profile filter and restore all catalog resources")
	profileClearCmd.Flags().BoolVarP(&profilePreview, "preview", "n", false, "show changes without modifying disk")
	profileClearCmd.Flags().BoolVar(&profileJSON, "json", false, "output report as JSON")

	profileInitHookCmd.Flags().BoolVarP(&profilePreview, "preview", "n", false, "preview hook installation without writing")
	profileInitHookCmd.Flags().BoolVar(&profileJSON, "json", false, "output as JSON")

	profileCmd.AddCommand(
		profileListCmd,
		profileShowCmd,
		profileDetectCmd,
		profileUseCmd,
		profileClearCmd,
		profileInitHookCmd,
	)
	rootCmd.AddCommand(profileCmd)
}

func resolveGlobalAgentsDir() string {
	if !localFlag && agentsDir != "" && agentsDir != ".agents" && isGlobalAgentsDir(agentsDir) {
		return agentsDir
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return agentsDir
	}
	return filepath.Join(home, ".agents")
}

// resourceActive reports whether r of kind belongs to the active resource set.
//
// Commands are harness-level shortcuts that sage discovers from a `commands/`
// directory, so they usually carry no profile — and a resource with no profiles
// matches no profile. An unprofiled command therefore stays active; a command
// that names profiles follows them like every other kind.
func resourceActive(kind ResourceKind, r Resource, expanded []string) bool {
	if ResourceMatchesProfiles(r, expanded) {
		return true
	}
	return kind == KindCommand && len(r.Profiles) == 0
}

// filterActiveResources returns the resources of kind in the active set for
// requested profiles, using resourceActive's command rule.
func (c *Config) filterActiveResources(kind ResourceKind, requested []string) []Resource {
	expanded := c.ExpandProfiles(requested)
	var out []Resource
	for _, r := range c.Resources(kind) {
		if resourceActive(kind, r, expanded) {
			out = append(out, r)
		}
	}
	return out
}

func catalogRoot(baseAgentsDir string) string {
	return filepath.Join(baseAgentsDir, "catalog")
}

func syncInstallRoot(baseAgentsDir string, cfg *Config) string {
	if cfg != nil && len(cfg.ActiveProfiles) > 0 && isGlobalAgentsDir(baseAgentsDir) {
		return catalogRoot(baseAgentsDir)
	}
	return baseAgentsDir
}

// seedCatalogFromActive ensures that before a global profile filter prunes
// inactive entries from <agentsDir>/<subDir(kind)>, every existing entry is
// preserved inside <agentsDir>/catalog/<subDir(kind)>/<name>.
func seedCatalogFromActive(baseAgentsDir string, cfg *Config) error {
	if cfg == nil {
		return nil
	}
	catRoot := catalogRoot(baseAgentsDir)
	for _, kind := range allResourceKinds {
		for _, r := range cfg.Resources(kind) {
			activePath, err := containedResourceDestination(baseAgentsDir, kind, r.Name)
			if err != nil {
				continue
			}
			catPath, err := containedResourceDestination(catRoot, kind, r.Name)
			if err != nil {
				continue
			}
			// If catalog already has it, skip.
			if _, cerr := os.Lstat(catPath); cerr == nil {
				continue
			}
			fi, aerr := os.Lstat(activePath)
			if aerr != nil {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(catPath), dirMode); err != nil {
				return err
			}
			if fi.Mode()&os.ModeSymlink != 0 {
				target, rerr := os.Readlink(activePath)
				if rerr == nil {
					if !filepath.IsAbs(target) {
						target = filepath.Join(filepath.Dir(activePath), target)
					}
					if !samePath(target, catPath) {
						_ = createLink(target, catPath)
						continue
					}
				}
			}
			// Move real directory/file into catalog and replace activePath with link.
			if err := os.Rename(activePath, catPath); err != nil {
				if err := copyDir(activePath, catPath); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// resolveCatalogResourceSource locates the on-disk source for r in globalDir:
// 1. <globalDir>/catalog/<subDir(kind)>/<name>
// 2. <globalDir>/<subDir(kind)>/<name>
// 3. r.LocalPath + r.Path
func resolveCatalogResourceSource(globalDir string, kind ResourceKind, r Resource) (string, error) {
	catPath, err := containedResourceDestination(catalogRoot(globalDir), kind, r.Name)
	if err == nil {
		if _, serr := os.Stat(catPath); serr == nil {
			return catPath, nil
		}
	}
	directPath, err := containedResourceDestination(globalDir, kind, r.Name)
	if err == nil {
		if _, serr := os.Stat(directPath); serr == nil {
			return directPath, nil
		}
	}
	if r.LocalPath != "" {
		resolved, lerr := resolveLocalPath(r.LocalPath)
		if lerr == nil && resolved != "" {
			src := resolved
			if r.Path != "" && r.Path != "." {
				src = filepath.Join(resolved, filepath.FromSlash(r.Path))
			}
			if _, serr := os.Stat(src); serr == nil {
				return src, nil
			}
		}
	}
	return "", fmt.Errorf("%s %q is not installed in %s (run 'sage sync' first)", kind, r.Name, globalDir)
}

func reconcileGlobalActiveProfiles(globalDir string, cfg *Config, preview bool) (ProfileUseReport, error) {
	expanded := cfg.ExpandProfiles(cfg.ActiveProfiles)
	report := ProfileUseReport{
		Scope:            "global",
		AgentsDir:        globalDir,
		Requested:        cfg.ActiveProfiles,
		ExpandedProfiles: expanded,
		Preview:          preview,
		Changes:          []ProfileDiffEntry{},
	}

	if !preview {
		if err := seedCatalogFromActive(globalDir, cfg); err != nil {
			return report, err
		}
	}

	home, _ := os.UserHomeDir()
	isGlobal := home != "" && samePath(globalDir, filepath.Join(home, ".agents"))
	geminiConfigRoot := ""
	if isGlobal {
		geminiConfigRoot = filepath.Join(home, ".gemini", "config")
	}

	for _, kind := range allResourceKinds {
		for _, r := range cfg.Resources(kind) {
			active := resourceActive(kind, r, expanded)
			dst, err := containedResourceDestination(globalDir, kind, r.Name)
			if err != nil {
				continue
			}
			catSrc, _ := containedResourceDestination(catalogRoot(globalDir), kind, r.Name)
			if _, serr := os.Stat(catSrc); serr != nil {
				if resolved, rerr := resolveCatalogResourceSource(globalDir, kind, r); rerr == nil {
					catSrc = resolved
				}
			}

			_, dstErr := os.Lstat(dst)
			dstExists := dstErr == nil

			if active {
				if dstExists && sameSymlinkTarget(dst, catSrc) {
					report.Unchanged++
					continue
				}
				report.Linked++
				report.Changes = append(report.Changes, ProfileDiffEntry{
					Action: "link",
					Kind:   kind,
					Name:   r.Name,
					Source: catSrc,
					Target: dst,
				})
				if !preview && catSrc != "" {
					if dstExists {
						_ = os.RemoveAll(dst)
					}
					if err := createLink(catSrc, dst); err != nil {
						return report, err
					}
				}
			} else {
				if dstExists {
					report.Pruned++
					report.Changes = append(report.Changes, ProfileDiffEntry{
						Action: "prune",
						Kind:   kind,
						Name:   r.Name,
						Target: dst,
					})
					if !preview {
						_ = os.RemoveAll(dst)
					}
				}
				if kind == KindSkill && geminiConfigRoot != "" {
					if gemDst, gerr := containedResourceDestination(geminiConfigRoot, KindSkill, r.Name); gerr == nil {
						if _, stErr := os.Lstat(gemDst); stErr == nil {
							if !dstExists {
								report.Pruned++
								report.Changes = append(report.Changes, ProfileDiffEntry{
									Action: "prune",
									Kind:   kind,
									Name:   r.Name,
									Target: gemDst,
								})
							}
							if !preview {
								_ = os.RemoveAll(gemDst)
							}
						}
					}
				}
			}
		}
	}

	if !preview && isGlobal {
		_ = mirrorExistingSkills(globalDir)
		if home != "" {
			_ = syncClaudeGlobalSkills(globalDir, home)
		}
	}
	return report, nil
}

func executeGlobalProfileUse(globalDir string, cfg *Config, profiles []string, preview, asJSON, quiet bool, out io.Writer) error {
	cfg.ActiveProfiles = profiles
	report, err := reconcileGlobalActiveProfiles(globalDir, cfg, preview)
	if err != nil {
		return err
	}
	if !preview {
		if err := cfg.Save(globalDir); err != nil {
			return err
		}
	}
	return renderProfileUseReport(out, report, asJSON, quiet)
}

func executeGlobalProfileClear(globalDir string, cfg *Config, preview, asJSON bool, out io.Writer) error {
	allProfiles := cfg.KnownProfiles()
	cfg.ActiveProfiles = allProfiles
	report, err := reconcileGlobalActiveProfiles(globalDir, cfg, preview)
	if err != nil {
		return err
	}
	cfg.ActiveProfiles = nil
	report.Requested = nil
	report.ExpandedProfiles = nil
	if !preview {
		if err := cfg.Save(globalDir); err != nil {
			return err
		}
	}
	return renderProfileUseReport(out, report, asJSON, false)
}

func executeLocalProfileUse(globalDir string, globalCfg *Config, localAgentsDir string, profiles []string, preview, asJSON, quiet bool, out io.Writer) error {
	expanded := globalCfg.ExpandProfiles(profiles)
	absLocalDir, err := filepath.Abs(localAgentsDir)
	if err != nil {
		absLocalDir = filepath.Clean(localAgentsDir)
	}

	report := ProfileUseReport{
		Scope:            "local",
		AgentsDir:        localAgentsDir,
		Requested:        profiles,
		ExpandedProfiles: expanded,
		Preview:          preview,
		Changes:          []ProfileDiffEntry{},
	}

	desired := make(map[string]Resource) // "<kind>:<name>" -> Resource
	for _, kind := range allResourceKinds {
		for _, r := range globalCfg.filterActiveResources(kind, profiles) {
			desired[string(kind)+":"+r.Name] = r
		}
	}

	previouslyManaged := readProfileManagedMarker(absLocalDir)
	var nextManaged []string

	// 1. Link desired resources.
	for _, kind := range allResourceKinds {
		for _, r := range globalCfg.filterActiveResources(kind, profiles) {
			key := string(kind) + ":" + r.Name
			nextManaged = append(nextManaged, key)

			src, serr := resolveCatalogResourceSource(globalDir, kind, r)
			if serr != nil {
				// A single unavailable source must never fail the whole switch:
				// the other resources are still worth materializing.
				report.Skipped++
				report.Changes = append(report.Changes, ProfileDiffEntry{
					Action:  "skip",
					Kind:    kind,
					Name:    r.Name,
					Target:  filepath.Join(localAgentsDir, subDir(kind), r.Name),
					Warning: serr.Error(),
				})
				continue
			}
			dst, derr := containedResourceDestination(absLocalDir, kind, r.Name)
			if derr != nil {
				report.Skipped++
				report.Changes = append(report.Changes, ProfileDiffEntry{
					Action:  "skip",
					Kind:    kind,
					Name:    r.Name,
					Warning: derr.Error(),
				})
				continue
			}

			if fi, lerr := os.Lstat(dst); lerr == nil {
				if fi.Mode()&os.ModeSymlink != 0 && sameSymlinkTarget(dst, src) {
					report.Unchanged++
					continue
				}
				// Do not overwrite user-authored non-symlink directory unless previously managed.
				if fi.Mode()&os.ModeSymlink == 0 && !previouslyManaged[key] {
					report.Unchanged++
					continue
				}
			}

			report.Linked++
			report.Changes = append(report.Changes, ProfileDiffEntry{
				Action: "link",
				Kind:   kind,
				Name:   r.Name,
				Source: src,
				Target: dst,
			})
			if !preview {
				_ = os.RemoveAll(dst)
				if err := createLink(src, dst); err != nil {
					return err
				}
			}
		}
	}

	// 1b. Link standalone .md agents declared in ProfileSpec.Agents from <globalDir>/agents/<name>.md.
	for _, agentName := range globalCfg.ProfileAgentNames(profiles) {
		key := "agent-md:" + agentName
		if _, isDirAgent := desired[string(KindAgent)+":"+agentName]; isDirAgent {
			continue
		}
		srcMD := filepath.Join(globalDir, "agents", agentName+".md")
		if _, serr := os.Stat(srcMD); serr != nil {
			continue
		}
		desired[key] = Resource{Name: agentName}
		nextManaged = append(nextManaged, key)
		dstMD := filepath.Join(absLocalDir, "agents", agentName+".md")
		if fi, lerr := os.Lstat(dstMD); lerr == nil {
			if fi.Mode()&os.ModeSymlink != 0 && sameSymlinkTarget(dstMD, srcMD) {
				report.Unchanged++
				continue
			}
			if fi.Mode()&os.ModeSymlink == 0 && !previouslyManaged[key] {
				report.Unchanged++
				continue
			}
		}
		report.Linked++
		report.Changes = append(report.Changes, ProfileDiffEntry{
			Action: "link",
			Kind:   KindAgent,
			Name:   agentName,
			Source: srcMD,
			Target: dstMD,
		})
		if !preview {
			_ = os.RemoveAll(dstMD)
			if err := createLink(srcMD, dstMD); err != nil {
				return err
			}
		}
	}

	// 2. Prune previously managed links that are no longer in the desired set.
	var prevKeys []string
	for k := range previouslyManaged {
		prevKeys = append(prevKeys, k)
	}
	sort.Strings(prevKeys)
	for _, key := range prevKeys {
		if _, stillWanted := desired[key]; stillWanted {
			continue
		}
		kind, name, dst, derr := resolveManagedKeyDestination(absLocalDir, key)
		if derr != nil {
			continue
		}
		fi, lerr := os.Lstat(dst)
		if lerr != nil || fi.Mode()&os.ModeSymlink == 0 {
			continue
		}
		report.Pruned++
		report.Changes = append(report.Changes, ProfileDiffEntry{
			Action: "prune",
			Kind:   kind,
			Name:   name,
			Target: dst,
		})
		if !preview {
			_ = os.Remove(dst)
		}
	}

	if !preview {
		localCfg, lerr := LoadConfig(absLocalDir)
		if lerr != nil {
			localCfg = &Config{SchemaVersion: CurrentSchemaVersion}
		}
		localCfg.ActiveProfiles = profiles
		if err := localCfg.Save(absLocalDir); err != nil {
			return err
		}
		if err := writeProfileManagedMarker(absLocalDir, nextManaged); err != nil {
			return err
		}
		if err := ensureLocalAgentsGitignore(absLocalDir); err != nil {
			return err
		}
		if err := ensureLocalClaudeSkillsBridge(absLocalDir); err != nil {
			return err
		}
	}

	return renderProfileUseReport(out, report, asJSON, quiet)
}

func executeLocalProfileClear(localAgentsDir string, preview, asJSON bool, out io.Writer) error {
	absLocalDir, err := filepath.Abs(localAgentsDir)
	if err != nil {
		absLocalDir = filepath.Clean(localAgentsDir)
	}
	report := ProfileUseReport{
		Scope:     "local",
		AgentsDir: localAgentsDir,
		Preview:   preview,
		Changes:   []ProfileDiffEntry{},
	}

	previouslyManaged := readProfileManagedMarker(absLocalDir)
	var prevKeys []string
	for k := range previouslyManaged {
		prevKeys = append(prevKeys, k)
	}
	sort.Strings(prevKeys)

	for _, key := range prevKeys {
		kind, name, dst, derr := resolveManagedKeyDestination(absLocalDir, key)
		if derr != nil {
			continue
		}
		fi, lerr := os.Lstat(dst)
		if lerr != nil || fi.Mode()&os.ModeSymlink == 0 {
			continue
		}
		report.Pruned++
		report.Changes = append(report.Changes, ProfileDiffEntry{
			Action: "prune",
			Kind:   kind,
			Name:   name,
			Target: dst,
		})
		if !preview {
			_ = os.Remove(dst)
		}
	}

	if !preview {
		if localCfg, lerr := LoadConfig(absLocalDir); lerr == nil {
			localCfg.ActiveProfiles = nil
			_ = localCfg.Save(absLocalDir)
		}
		_ = os.Remove(filepath.Join(absLocalDir, profileManagedMarkerFile))
		removeLocalClaudeSkillsBridge(absLocalDir)
	}

	return renderProfileUseReport(out, report, asJSON, false)
}

func resolveManagedKeyDestination(absLocalDir, key string) (ResourceKind, string, string, error) {
	kindStr, name, ok := strings.Cut(key, ":")
	if !ok {
		return "", "", "", fmt.Errorf("invalid key %q", key)
	}
	if kindStr == "agent-md" {
		if _, err := validateResourceName(name); err != nil {
			return "", "", "", err
		}
		return KindAgent, name, filepath.Join(absLocalDir, "agents", name+".md"), nil
	}
	kind := ResourceKind(kindStr)
	dst, err := containedResourceDestination(absLocalDir, kind, name)
	return kind, name, dst, err
}

func runLocalProfileSync(localAgentsDir string, localCfg *Config, preview, asJSON bool, out io.Writer) error {
	globalDir := resolveGlobalAgentsDir()
	globalCfg, err := LoadConfig(globalDir)
	if err != nil {
		return err
	}
	validated, err := globalCfg.ValidateProfiles(localCfg.ActiveProfiles)
	if err != nil {
		return err
	}
	return executeLocalProfileUse(globalDir, globalCfg, localAgentsDir, validated, preview, asJSON, false, out)
}

func sameSymlinkTarget(linkPath, wantTarget string) bool {
	got, err := os.Readlink(linkPath)
	if err != nil {
		return false
	}
	if !filepath.IsAbs(got) {
		got = filepath.Join(filepath.Dir(linkPath), got)
	}
	if samePath(got, wantTarget) {
		return true
	}
	evalGot, err1 := filepath.EvalSymlinks(linkPath)
	evalWant, err2 := filepath.EvalSymlinks(wantTarget)
	return err1 == nil && err2 == nil && samePath(evalGot, evalWant)
}

func readProfileManagedMarker(localAgentsDir string) map[string]bool {
	out := make(map[string]bool)
	data, err := os.ReadFile(filepath.Join(localAgentsDir, profileManagedMarkerFile))
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			out[line] = true
		}
	}
	return out
}

func writeProfileManagedMarker(localAgentsDir string, keys []string) error {
	sort.Strings(keys)
	content := strings.Join(keys, "\n")
	if content != "" {
		content += "\n"
	}
	return writeFileAtomic(filepath.Join(localAgentsDir, profileManagedMarkerFile), []byte(content), fileMode)
}

func ensureLocalAgentsGitignore(localAgentsDir string) error {
	gitignorePath := filepath.Join(localAgentsDir, ".gitignore")
	if _, err := os.Stat(gitignorePath); err == nil {
		return nil
	}
	body := "# Managed by sage profile — ignore materialized profile state by default\n# Run 'git add -f .agents/sage.yaml' to pin active_profiles in git.\n*\n"
	return writeFileAtomic(gitignorePath, []byte(body), fileMode)
}

func renderProfileUseReport(out io.Writer, report ProfileUseReport, asJSON, quiet bool) error {
	if asJSON {
		return writeJSON(out, report)
	}
	if quiet {
		return nil
	}
	prefix := "Activated"
	if report.Preview {
		prefix = "Preview"
	}
	if len(report.Requested) == 0 {
		fmt.Fprintf(out, "%s profile clear in %s (%s): -%d pruned\n",
			prefix, report.AgentsDir, report.Scope, report.Pruned)
	} else {
		fmt.Fprintf(out, "%s profiles [%s] (expanded: %s) in %s (%s): +%d linked, -%d pruned, =%d unchanged",
			prefix,
			strings.Join(report.Requested, ", "),
			strings.Join(report.ExpandedProfiles, ", "),
			report.AgentsDir,
			report.Scope,
			report.Linked,
			report.Pruned,
			report.Unchanged,
		)
		if report.Skipped > 0 {
			fmt.Fprintf(out, ", !%d skipped", report.Skipped)
		}
		fmt.Fprintln(out)
	}
	for _, c := range report.Changes {
		switch c.Action {
		case "prune":
			fmt.Fprintf(out, "  - %s %s\n", c.Kind, c.Name)
		case "skip":
			fmt.Fprintf(out, "  ! %s %s (%s)\n", c.Kind, c.Name, c.Warning)
		default:
			fmt.Fprintf(out, "  + %s %s\n", c.Kind, c.Name)
		}
	}
	return nil
}

func buildProfileListEntries(globalCfg, localCfg *Config) []ProfileListEntry {
	if globalCfg == nil {
		return nil
	}
	names := globalCfg.KnownProfiles()
	globalActive := make(map[string]bool)
	if globalCfg != nil {
		for _, p := range globalCfg.ExpandProfiles(globalCfg.ActiveProfiles) {
			globalActive[p] = true
		}
	}
	localActive := make(map[string]bool)
	if localCfg != nil {
		for _, p := range globalCfg.ExpandProfiles(localCfg.ActiveProfiles) {
			localActive[p] = true
		}
	}

	var entries []ProfileListEntry
	for _, name := range names {
		spec, _ := lookupProfileSpec(globalCfg.Profiles, name)
		var rules []string
		for _, f := range spec.DetectFiles {
			rules = append(rules, "file:"+f)
		}
		for _, g := range spec.DetectGrep {
			rules = append(rules, "grep:"+g)
		}
		entries = append(entries, ProfileListEntry{
			Name:         name,
			Description:  spec.Description,
			Includes:     spec.Includes,
			SkillsCount:  len(globalCfg.FilterResourcesByProfiles(KindSkill, []string{name})),
			AgentsCount:  len(globalCfg.ProfileAgentNames([]string{name})),
			DetectRules:  rules,
			ActiveGlobal: globalActive[name],
			ActiveLocal:  localActive[name],
		})
	}
	return entries
}

func resourceNames(rs []Resource) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.Name)
	}
	sort.Strings(out)
	return out
}

func writeJSON(out io.Writer, v any) error {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func completeProfileNames(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	cfg, err := LoadConfig(resolveGlobalAgentsDir())
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var out []string
	prefix := strings.ToLower(strings.TrimSpace(toComplete))
	for _, name := range cfg.KnownProfiles() {
		if slices.Contains(args, name) {
			continue
		}
		if prefix == "" || strings.HasPrefix(name, prefix) {
			out = append(out, name)
		}
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

const sageHookStartMarker = "# >>> sage profile post-checkout >>>"
const sageHookEndMarker = "# <<< sage profile post-checkout <<<"

func installGitPostCheckoutHook(repoDir string, preview, asJSON bool, out io.Writer) error {
	gitCommonDir := filepath.Join(repoDir, ".git")
	if outBytes, err := exec.Command("git", "-C", repoDir, "rev-parse", "--git-common-dir").Output(); err == nil {
		resolved := strings.TrimSpace(string(outBytes))
		if resolved != "" {
			if !filepath.IsAbs(resolved) {
				resolved = filepath.Join(repoDir, resolved)
			}
			gitCommonDir = resolved
		}
	}
	if _, err := os.Stat(gitCommonDir); err != nil {
		return fmt.Errorf("not a git repository: %s", repoDir)
	}

	hookPath := filepath.Join(gitCommonDir, "hooks", "post-checkout")
	snippet := fmt.Sprintf("%s\nif command -v sage >/dev/null 2>&1; then\n  sage profile use --auto --quiet || true\nfi\n%s\n",
		sageHookStartMarker, sageHookEndMarker)

	existing, _ := os.ReadFile(hookPath)
	content := string(existing)
	action := "installed"
	if strings.Contains(content, sageHookStartMarker) {
		action = "unchanged"
	} else if len(existing) == 0 {
		content = "#!/bin/sh\n" + snippet
	} else {
		if !strings.HasSuffix(content, "\n") {
			content += "\n"
		}
		content += "\n" + snippet
		action = "updated"
	}

	if !preview && action != "unchanged" {
		if err := writeFileAtomic(hookPath, []byte(content), 0o755); err != nil {
			return err
		}
		_ = os.Chmod(hookPath, 0o755)
	}

	if asJSON {
		return writeJSON(out, map[string]any{
			"hook_path": hookPath,
			"action":    action,
			"preview":   preview,
		})
	}
	if preview {
		fmt.Fprintf(out, "Preview post-checkout hook (%s): %s\n", action, hookPath)
		return nil
	}
	fmt.Fprintf(out, "✓ post-checkout hook %s at %s\n", action, hookPath)
	return nil
}
