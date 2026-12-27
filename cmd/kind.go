package cmd

import (
	"cmp"
	"context"
	"errors"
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

// kindEmptyHints holds the per-kind onboarding block printed to stderr when a
// `sage <kind> list` finds nothing tracked.
var kindEmptyHints = map[ResourceKind][]string{
	KindSkill: {
		"Try a starter skill:",
		"  sage add spf13/go-skills/go --preview  # preview without writing",
		"  sage add spf13/go-skills/go            # install",
	},
	KindAgent: {
		"Get started with an agent:",
		"  sage agents add owner/repo/my-agent --preview  # preview without writing",
		"  sage agents add owner/repo/my-agent             # install",
	},
	KindTask: {
		"Get started with a task:",
		"  sage tasks add owner/repo/tasks/daily-review --preview  # preview without writing",
		"  sage tasks add owner/repo/tasks/daily-review             # install",
	},
	KindMemory: {
		"Get started with a memory:",
		"  sage memories add owner/repo/memories/arch.md --preview  # preview without writing",
		"  sage memories add owner/repo/memories/arch.md             # install",
	},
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

type kindAddOptions struct {
	root        *rootOptions
	path        string
	name        string
	ref         string
	preview     bool
	previewJSON bool
}

// runKindAdd is the shared implementation for `sage <kind> add`.
func runKindAdd(ctx context.Context, spec kindSpec, o *kindAddOptions, args []string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if o.previewJSON && !o.preview {
		return usageErrorf("--json requires --preview")
	}
	if o.name != "" {
		if _, err := validateResourceName(o.name); err != nil {
			return err
		}
	}
	// Skills supports `sage skills add <local-path>` (symlinked); other kinds
	// are remote-only and `sage add <local>` is the generic local entrypoint.
	if spec.Kind == KindSkill {
		arg := strings.Join(args, " ")
		if isLocalPath(arg) {
			if !o.preview {
				unlock, lerr := acquireAndRecover(o.root, o.root.agentsDir)
				if lerr != nil {
					return lerr
				}
				defer unlock()
			}
			ao := &addOptions{
				root:        o.root,
				path:        o.path,
				name:        o.name,
				ref:         o.ref,
				preview:     o.preview,
				previewJSON: o.previewJSON,
			}
			return ao.addLocalSource(ctx, arg)
		}
	}
	repo, ref, resPath, err := parseRepoArg(strings.Join(args, " "), o.ref, o.path)
	if err != nil {
		return err
	}
	if hasCredentials(repo) {
		return usageErrorf("source URL must not contain credentials: %s", redactURL(repo))
	}
	if resPath == "" {
		if !o.preview || !o.previewJSON {
			o.root.infof("Cloning %s to detect %ss ...\n", redactURL(repo), spec.Singular)
		}
		tmpDir, err := cloneRepoContext(ctx, repo, ref)
		if err != nil {
			return redactError(err)
		}
		defer func() { _ = os.RemoveAll(tmpDir) }()
		paths, err := spec.Finder(tmpDir)
		if err != nil {
			return fmt.Errorf("searching for %ss: %w", spec.Singular, err)
		}
		switch len(paths) {
		case 0:
			return notFoundErrorf("%s", spec.NoMarkerErr)
		case 1:
			resPath = paths[0]
			if !o.preview || !o.previewJSON {
				o.root.infof("  Found %s at: %s\n", spec.Singular, resPath)
			}
		default:
			if !o.preview || !o.previewJSON {
				o.root.infof("  Multiple %ss found:\n", spec.Plural)
				for _, p := range paths {
					o.root.infof("    %s\n", filepath.Base(p))
				}
			}
			cfg, err := LoadConfig(o.root.agentsDir)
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
			if o.preview {
				plans := make([]resourcePlan, 0, len(batch))
				for _, b := range batch {
					dest, err := containedResourceDestination(o.root.agentsDir, b.Kind, b.Resource.Name)
					if err != nil {
						return err
					}
					plans = append(plans, resourcePlan{Kind: b.Kind, Name: b.Resource.Name, Path: b.Resource.Path, Dest: dest})
				}
				printAddPreviewTo(o.root.stdout(), cfg, plans, repo, ref, o.previewJSON)
				return nil
			}
			unlock, lerr := acquireAndRecover(o.root, o.root.agentsDir)
			if lerr != nil {
				return lerr
			}
			defer unlock()
			cfg, err = LoadConfig(o.root.agentsDir)
			if err != nil {
				return err
			}
			if err := validateBatch(cfg, batch); err != nil {
				return err
			}
			o.root.infoln("  Installing all ...")
			if err := installBatch(ctx, o.root, cfg, batch, tmpDir); err != nil {
				return err
			}
			printAddDone(o.root, len(batch))
			return nil
		}
	}
	name := o.name
	if name == "" {
		name = kindResourceName(spec.Kind, resPath, repo)
	}
	if _, err := validateResourceName(name); err != nil {
		return err
	}
	cfg, err := LoadConfig(o.root.agentsDir)
	if err != nil {
		return err
	}
	r := Resource{Name: name, Repo: repo, Path: resPath, Ref: ref}
	if o.preview {
		if !o.previewJSON {
			o.root.infof("Cloning %s ...\n", redactURL(repo))
		}
		tmpDir, err := cloneRepoContext(ctx, repo, ref)
		if err != nil {
			return redactError(err)
		}
		defer func() { _ = os.RemoveAll(tmpDir) }()
		if _, err := detectRepoResource(resPath, tmpDir); err != nil {
			return err
		}
		dest, err := containedResourceDestination(o.root.agentsDir, spec.Kind, name)
		if err != nil {
			return err
		}
		plans := []resourcePlan{{Kind: spec.Kind, Name: name, Path: resPath, Dest: dest}}
		printAddPreviewTo(o.root.stdout(), cfg, plans, repo, ref, o.previewJSON)
		return nil
	}
	unlock, lerr := acquireAndRecover(o.root, o.root.agentsDir)
	if lerr != nil {
		return lerr
	}
	defer unlock()
	cfg, err = LoadConfig(o.root.agentsDir)
	if err != nil {
		return err
	}
	if err := cfg.AddResource(spec.Kind, r); err != nil {
		return err
	}
	o.root.infof("Syncing %s %q from %s (path: %s) ...\n", spec.Singular, name, redactURL(repo), resPath)
	txns, err := syncResourceContext(ctx, o.root.agentsDir, spec.Kind, r, o.root.stderr())
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			_ = rollbackAll(txns)
			return err
		}
		return fmt.Errorf("sync failed: %w", redactError(err))
	}
	if err := cfg.Save(o.root.agentsDir); err != nil {
		_ = rollbackAll(txns)
		return err
	}
	if err := commitAll(txns); err != nil {
		return err
	}
	o.root.infof("  ✓ %s\n", name)
	printAddDone(o.root, 1)
	return nil
}

func runKindList(root *rootOptions, spec kindSpec) error {
	cfg, err := LoadConfig(root.agentsDir)
	if err != nil {
		return err
	}
	out := root.stdout()
	resources := cfg.Resources(spec.Kind)
	if len(resources) == 0 {
		// Status line is data (stdout); the onboarding hints are progress
		// messaging (stderr), matching `sage list`'s empty state.
		_, _ = fmt.Fprintf(out, "No %s in manifest.\n", spec.Plural)
		root.infoln()
		for _, line := range kindEmptyHints[spec.Kind] {
			root.infoln(line)
		}
		return nil
	}
	slices.SortFunc(resources, func(a, b Resource) int { return cmp.Compare(a.Name, b.Name) })
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	header := "NAME\tREPO\tPATH\tREF"
	if spec.Kind == KindSkill {
		header = "NAME\tSOURCE\tPATH\tREF"
	}
	_, _ = fmt.Fprintln(w, header)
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
			_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.Name, source, r.Path, ref)
			continue
		}
		ref := r.Ref
		if ref == "" {
			ref = "(default)"
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.Name, redactURL(r.Repo), r.Path, ref)
	}
	return w.Flush()
}

func runKindRemove(root *rootOptions, spec kindSpec, name string, preview, previewJSON bool) error {
	if previewJSON && !preview {
		return usageErrorf("--json requires --preview")
	}
	cfg, err := LoadConfigForRemove(root.agentsDir)
	if err != nil {
		return err
	}
	if preview {
		plan, err := buildRemovePlan(root.agentsDir, cfg, spec.Kind, name)
		if err != nil {
			return err
		}
		if previewJSON {
			printRemovePreviewJSONTo(root.stdout(), plan)
		} else {
			printRemovePreviewTo(root.stdout(), plan)
		}
		return nil
	}
	unlock, lerr := acquireAndRecover(root, root.agentsDir)
	if lerr != nil {
		return lerr
	}
	defer unlock()
	cfg, err = LoadConfigForRemove(root.agentsDir)
	if err != nil {
		return err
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
		return notFoundError(fmt.Errorf("%s", msg), fmt.Sprintf("sage %s list", spec.Plural))
	}
	if _, err := validateResourceName(storedName); err == nil {
		tracked.Name = storedName
		dests, skipped, err := managedDestinations(root.agentsDir, spec.Kind, tracked)
		if err != nil {
			return err
		}
		for _, p := range skipped {
			root.warnf("warning: leaving %s in place (not managed by Sage)\n", p)
		}
		for _, dest := range dests {
			if err := os.RemoveAll(dest); err != nil {
				return fmt.Errorf("removing %s: %w", dest, err)
			}
		}
	}
	if err := cfg.SaveForRemove(root.agentsDir); err != nil {
		return err
	}
	touchLastSyncTo(root.agentsDir, cfg, root.stderr())
	root.infof("Removed %s %q\n", spec.Singular, storedName)
	redactedRepo := redactURL(tracked.Repo)
	undoSrc := redactedRepo
	if tracked.LocalPath != "" {
		undoSrc = tracked.LocalPath
		if tracked.Path != "" && tracked.Path != "." {
			undoSrc = tracked.LocalPath + "/" + tracked.Path
		}
	} else if tracked.Path != "" && tracked.Path != "." {
		undoSrc = redactedRepo + "/" + tracked.Path
	}
	if undoSrc != "" {
		root.infof("  Undo: %s\n", removalUndoHint(removePlan{Kind: spec.Kind, Name: storedName, Source: undoSrc}))
	}
	return nil
}

func newKindAddCmd(root *rootOptions, spec kindSpec, pathUsage, nameUsage string) *cobra.Command {
	opts := &kindAddOptions{root: root}
	cmd := &cobra.Command{
		Use:   "add <repo>",
		Short: fmt.Sprintf("Add a %s from a git repository", spec.Singular),
		Long:  kindLongHelp(spec),
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runKindAdd(cmd.Context(), spec, opts, args)
		},
	}
	cmd.Flags().StringVar(&opts.path, "path", "", pathUsage)
	cmd.Flags().StringVar(&opts.name, "name", "", nameUsage)
	cmd.Flags().StringVar(&opts.ref, "ref", "", "git branch, tag, or commit to track")
	cmd.Flags().BoolVarP(&opts.preview, "preview", "n", false, "show what would install without writing anything")
	cmd.Flags().BoolVar(&opts.previewJSON, "json", false, "output preview report as JSON (requires --preview)")
	return cmd
}

func newKindListCmd(root *rootOptions, spec kindSpec) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: fmt.Sprintf("List managed %s", spec.Plural),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runKindList(root, spec)
		},
	}
}

func newKindRemoveCmd(root *rootOptions, spec kindSpec) *cobra.Command {
	var preview bool
	var previewJSON bool
	cmd := &cobra.Command{
		Use:               "remove <name>",
		Short:             fmt.Sprintf("Remove a %s", spec.Singular),
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeRemoveNames(root, spec.Kind),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runKindRemove(root, spec, args[0], preview, previewJSON)
		},
	}
	cmd.Flags().BoolVarP(&preview, "preview", "n", false, "show what would remove without changing anything")
	cmd.Flags().BoolVar(&previewJSON, "json", false, "output preview report as JSON (requires --preview)")
	return cmd
}
