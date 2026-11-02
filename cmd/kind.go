package cmd

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
)

// kindSpec parametrizes the differences between resource kinds so that
// skills/agents/tasks/memories share one implementation instead of four
// near-identical 180-line command bodies.
type kindSpec struct {
	Kind        ResourceKind
	Plural      string
	Singular    string
	Finder      func(string) ([]string, error)
	NoMarkerErr string
	NpxPkg      string
}

var kindSpecs = []kindSpec{
	{KindSkill, "skills", "skill", findSkills, "no SKILL.md found in repo; use --path to specify the skill directory", "skills@latest"},
	{KindAgent, "agents", "agent", findAgents, "no agent.md found in repo; use --path to specify the agent directory", "agents@latest"},
	{KindTask, "tasks", "task", findTasks, "no task.md found in repo; use --path to specify the task directory", "tasks@latest"},
	{KindMemory, "memories", "memory", findMemories, "no memory .md files found in repo; use --path to specify a file", "memories@latest"},
}

func kindSpecFor(k ResourceKind) kindSpec {
	for _, s := range kindSpecs {
		if s.Kind == k {
			return s
		}
	}
	return kindSpec{Kind: k, Plural: string(k) + "s", Singular: string(k)}
}

func kindLongHelp(s kindSpec) string {
	return fmt.Sprintf(`Add a %s from a git repository.

Accepted formats for <repo>:

  Full git URL:
    sage %s add https://github.com/owner/repo.git

  GitHub tree URL (sets repo, branch, and path automatically):
    sage %s add https://github.com/owner/repo/tree/main/%s-name

  GitHub shorthand owner/repo/path (uses repo's default branch):
    sage %s add owner/repo/%s-name
    sage %s add spf13/%s/my-%s

  npx install command (paste directly from a %s's README):
    sage %s add npx %s add owner/repo/%s-name`,
		s.Singular, s.Plural,
		s.Plural, s.Singular,
		s.Plural, s.Singular,
		s.Plural, s.Plural, s.Singular,
		s.Singular, s.Plural, s.NpxPkg, s.Singular,
	)
}

func kindResourceName(kind ResourceKind, p, repo string) string {
	if p == "." {
		return repoName(repo)
	}
	if kind == KindMemory {
		return strings.TrimSuffix(filepath.Base(p), ".md")
	}
	return filepath.Base(p)
}

// runKindAdd is the shared implementation for `sage <kind> add`.
func runKindAdd(spec kindSpec, flagPath, flagName, flagRef *string, args []string) error {
	if err := perKindAddPreviewJSONViolation(); err != nil {
		return err
	}
	if *flagName != "" {
		if _, err := validateResourceName(*flagName); err != nil {
			return err
		}
	}
	// Skills supports `sage skills add <local-path>` (symlinked); other kinds
	// are remote-only and `sage add <local>` is the generic local entrypoint.
	if spec.Kind == KindSkill {
		arg := strings.Join(args, " ")
		if isLocalPath(arg) {
			return addLocalSource(arg)
		}
	}
	repo, ref, resPath, err := parseRepoArg(strings.Join(args, " "), *flagRef, *flagPath)
	if err != nil {
		return err
	}
	if hasCredentials(repo) {
		return fmt.Errorf("source URL must not contain credentials: %s", redactURL(repo))
	}
	if resPath == "" {
		fmt.Printf("Cloning %s to detect %ss ...\n", redactURL(repo), spec.Singular)
		tmpDir, err := cloneRepo(repo, ref)
		if err != nil {
			return redactError(err)
		}
		defer os.RemoveAll(tmpDir)
		paths, err := spec.Finder(tmpDir)
		if err != nil {
			return fmt.Errorf("searching for %ss: %w", spec.Singular, err)
		}
		switch len(paths) {
		case 0:
			return fmt.Errorf("%s", spec.NoMarkerErr)
		case 1:
			resPath = paths[0]
			fmt.Printf("  Found %s at: %s\n", spec.Singular, resPath)
		default:
			fmt.Printf("  Multiple %ss found:\n", spec.Plural)
			for _, p := range paths {
				fmt.Printf("    %s\n", filepath.Base(p))
			}
			fmt.Println("  Installing all ...")
			cfg, err := LoadConfig(agentsDir)
			if err != nil {
				return err
			}
			var batch []batchItem
			for _, p := range paths {
				name := kindResourceName(spec.Kind, p, repo)
				r := Resource{Name: name, Repo: repo, Path: p, Ref: ref}
				batch = append(batch, batchItem{Kind: spec.Kind, Resource: r})
			}
			if err := validateBatch(cfg, batch); err != nil {
				return err
			}
			if addPreview {
				plans := make([]resourcePlan, 0, len(batch))
				for _, b := range batch {
					dest, err := containedResourceDestination(agentsDir, b.Kind, b.Resource.Name)
					if err != nil {
						return err
					}
					plans = append(plans, resourcePlan{Kind: b.Kind, Name: b.Resource.Name, Path: b.Resource.Path, Dest: dest})
				}
				printAddPreview(cfg, plans, repo, ref)
				return nil
			}
			if err := installBatch(cfg, batch, tmpDir); err != nil {
				return err
			}
			printAddDone(len(batch))
			return nil
		}
	}
	name := *flagName
	if name == "" {
		name = kindResourceName(spec.Kind, resPath, repo)
	}
	if _, err := validateResourceName(name); err != nil {
		return err
	}
	cfg, err := LoadConfig(agentsDir)
	if err != nil {
		return err
	}
	r := Resource{Name: name, Repo: repo, Path: resPath, Ref: ref}
	if addPreview {
		if !addPreviewJSON {
			fmt.Printf("Cloning %s ...\n", redactURL(repo))
		}
		tmpDir, err := cloneRepo(repo, ref)
		if err != nil {
			return redactError(err)
		}
		defer os.RemoveAll(tmpDir)
		plans, err := planSingleRepo(repo, resPath, tmpDir)
		if err != nil {
			return err
		}
		printAddPreview(cfg, plans, repo, ref)
		return nil
	}
	if err := cfg.AddResource(spec.Kind, r); err != nil {
		return err
	}
	fmt.Printf("Syncing %s %q from %s (path: %s) ...\n", spec.Singular, name, redactURL(repo), resPath)
	txns, err := syncResource(agentsDir, spec.Kind, r)
	if err != nil {
		return fmt.Errorf("sync failed: %w", redactError(err))
	}
	if err := cfg.Save(agentsDir); err != nil {
		_ = rollbackAll(txns)
		return err
	}
	if err := commitAll(txns); err != nil {
		return err
	}
	fmt.Printf("  ✓ %s\n", name)
	printAddDone(1)
	return nil
}

func runKindList(spec kindSpec) error {
	cfg, err := LoadConfig(agentsDir)
	if err != nil {
		return err
	}
	resources := cfg.Resources(spec.Kind)
	if len(resources) == 0 {
		// Keep the exact strings the existing tests and e2e assert on.
		switch spec.Kind {
		case KindSkill:
			fmt.Println("No skills in manifest.")
			fmt.Println()
			fmt.Println("Try a starter skill:")
			fmt.Println("  sage add spf13/go-skills/go --preview  # preview without writing")
			fmt.Println("  sage add spf13/go-skills/go            # install")
			return nil
		case KindAgent:
			fmt.Println("No agents in manifest.")
			fmt.Println()
			fmt.Println("Get started with an agent:")
			fmt.Println("  sage agents add owner/repo/my-agent --preview  # preview without writing")
			fmt.Println("  sage agents add owner/repo/my-agent             # install")
			return nil
		case KindTask:
			fmt.Println("No tasks in manifest.")
			fmt.Println()
			fmt.Println("Get started with a task:")
			fmt.Println("  sage tasks add owner/repo/tasks/daily-review --preview  # preview without writing")
			fmt.Println("  sage tasks add owner/repo/tasks/daily-review             # install")
			return nil
		case KindMemory:
			fmt.Println("No memories in manifest.")
			fmt.Println()
			fmt.Println("Get started with a memory:")
			fmt.Println("  sage memories add owner/repo/memories/arch.md --preview  # preview without writing")
			fmt.Println("  sage memories add owner/repo/memories/arch.md             # install")
			return nil
		}
		fmt.Printf("No %s in manifest.\n", spec.Plural)
		return nil
	}
	slices.SortFunc(resources, func(a, b Resource) int { return cmp.Compare(a.Name, b.Name) })
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	header := "NAME\tREPO\tPATH\tREF"
	if spec.Kind == KindSkill {
		header = "NAME\tSOURCE\tPATH\tREF"
	}
	fmt.Fprintln(w, header)
	for _, r := range resources {
		if spec.Kind == KindSkill {
			source := redactURL(r.Repo)
			ref := r.Ref
			if r.LocalPath != "" {
				source = r.LocalPath
				ref = "(local)"
			} else if ref == "" {
				ref = "(default)"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.Name, source, r.Path, ref)
			continue
		}
		ref := r.Ref
		if ref == "" {
			ref = "(default)"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.Name, redactURL(r.Repo), r.Path, ref)
	}
	return w.Flush()
}

func runKindRemove(spec kindSpec, name string) error {
	if removePreviewJSON && !removePreview {
		return fmt.Errorf("--json requires --preview")
	}
	cfg, err := LoadConfigForRemove(agentsDir)
	if err != nil {
		return err
	}
	if removePreview {
		plan, err := buildRemovePlan(cfg, spec.Kind, name)
		if err != nil {
			return err
		}
		if removePreviewJSON {
			printRemovePreviewJSON(plan)
		} else {
			printRemovePreview(plan)
		}
		return nil
	}
	tracked, _ := findConfigResource(cfg, spec.Kind, name)
	storedName, ok := cfg.RemoveResource(spec.Kind, name)
	if !ok {
		msg := fmt.Sprintf("%s %q not found in manifest", spec.Singular, name)
		var names []string
		for _, r := range cfg.Resources(spec.Kind) {
			names = append(names, r.Name)
		}
		if hint := didYouMean(name, names); hint != "" {
			msg += hint
		}
		return fmt.Errorf("%s", msg)
	}
	if _, err := validateResourceName(storedName); err == nil {
		tracked.Name = storedName
		dests, skipped, err := managedDestinations(agentsDir, spec.Kind, tracked)
		if err != nil {
			return err
		}
		for _, p := range skipped {
			fmt.Printf("warning: leaving %s in place (not managed by Sage)\n", p)
		}
		for _, dest := range dests {
			if err := os.RemoveAll(dest); err != nil {
				return fmt.Errorf("removing %s: %w", dest, err)
			}
		}
	}
	if err := cfg.SaveForRemove(agentsDir); err != nil {
		return err
	}
	touchLastSync(agentsDir, cfg)
	fmt.Printf("Removed %s %q\n", spec.Singular, storedName)
	undoSrc := tracked.Repo
	if tracked.LocalPath != "" {
		undoSrc = tracked.LocalPath
		if tracked.Path != "" && tracked.Path != "." {
			undoSrc = tracked.LocalPath + "/" + tracked.Path
		}
	} else if tracked.Path != "" && tracked.Path != "." {
		undoSrc = tracked.Repo + "/" + tracked.Path
	}
	if undoSrc != "" {
		fmt.Printf("  Undo: %s\n", removalUndoHint(removePlan{Kind: spec.Kind, Name: storedName, Source: undoSrc}))
	}
	return nil
}

func newKindAddCmd(spec kindSpec, flagPath, flagName, flagRef *string) *cobra.Command {
	return &cobra.Command{
		Use:   "add <repo>",
		Short: fmt.Sprintf("Add a %s from a git repository", spec.Singular),
		Long:  kindLongHelp(spec),
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runKindAdd(spec, flagPath, flagName, flagRef, args)
		},
	}
}

func newKindListCmd(spec kindSpec) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: fmt.Sprintf("List managed %s", spec.Plural),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runKindList(spec)
		},
	}
}

func newKindRemoveCmd(spec kindSpec) *cobra.Command {
	return &cobra.Command{
		Use:               "remove <name>",
		Short:             fmt.Sprintf("Remove a %s", spec.Singular),
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeRemoveNames(spec.Kind),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runKindRemove(spec, args[0])
		},
	}
}
