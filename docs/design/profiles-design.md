# Profile-Based Skill & Agent Loading (`sage profile`)

## Problem

`~/.agents/sage.yaml` currently tracks ~170 skills and 12+ agents and installs every resource globally into `~/.agents/skills/`, `~/.omp/agent/skills/`, and `~/.gemini/config/skills/`. Every interactive session across OMP, Claude Code, and Gemini loads all ~170 skill descriptions into the turn-1 system prompt:

1. **Prompt overhead**: ~4,500–6,000 tokens consumed on turn 1 before any user task begins.
2. **Router dilution**: Unrelated domain skills (e.g., 35+ marketing/SEO/CRO skills, 16 blog pipeline skills, 13 Obsidian ritual skills) compete with engineering or game-development skills during intent matching.
3. **All-or-nothing local `.agents/`**: Running `sage --local add` clones remotes from scratch per repo instead of drawing instantaneously from the already-synced global catalog.

## Goals

1. **Two-tier global storage (`catalog` vs `active`)**: Materialize all tracked resources into `~/.agents/catalog/<kind>/<name>` during `sage sync`, while linking only active global profiles (default: `core`) into `~/.agents/skills/`, `~/.gemini/config/skills/`, `~/.omp/agent/`, and `~/.claude/`.
2. **Zero-network project profile activation**: `sage profile use <profile...>` (and `sage profile use --auto`) activates profile-scoped skills and agents in `./.agents/` in `<50ms` by symlinking from `~/.agents/catalog/`.
3. **100% backward compatibility**: If `sage.yaml` defines no `profiles` tags and no `active_profiles`, `sage sync` behaves identically to today (all resources active globally).
4. **`cli-style` compliance**: Support `--preview` and `--json` on mutating profile commands, deterministic exit codes, and shell completion for profile names.

## Non-Goals

1. Replacing harness-native skill loaders (OMP, Claude Code, and Gemini already merge global `~/.agents/skills/` with workspace `./.agents/skills/` and `./.claude/skills/`).
2. Mutating upstream skill repositories to store profile metadata (`profiles` lives in `sage.yaml`, not `SKILL.md`).

---

## Manifest Schema (`cmd/config.go`)

`loadConfig` in `cmd/config.go` enforces `dec.KnownFields(true)`. Both `Resource` and `Config` gain optional profile fields while keeping `schema_version: 1`:

```go
type Resource struct {
	Name      string   `yaml:"name"`
	Repo      string   `yaml:"repo"`
	Path      string   `yaml:"path"`
	Ref       string   `yaml:"ref,omitempty"`
	LocalPath string   `yaml:"local_path,omitempty"`
	Profiles  []string `yaml:"profiles,omitempty"`
}

type ProfileSpec struct {
	Description string   `yaml:"description,omitempty"`
	Includes    []string `yaml:"includes,omitempty"` // e.g. game-dev includes [go]
	DetectFiles []string `yaml:"detect_files,omitempty"`
	DetectGrep  []string `yaml:"detect_grep,omitempty"`
}

type Config struct {
	SchemaVersion  int                    `yaml:"schema_version"`
	LastSyncedAt   string                 `yaml:"last_synced_at,omitempty"`
	ActiveProfiles []string               `yaml:"active_profiles,omitempty"`
	Profiles       map[string]ProfileSpec `yaml:"profiles,omitempty"`
	Skills         []Resource             `yaml:"skills,omitempty"`
	Agents         []Resource             `yaml:"agents,omitempty"`
	Tasks          []Resource             `yaml:"tasks,omitempty"`
	Memories       []Resource             `yaml:"memories,omitempty"`
	Commands       []Resource             `yaml:"commands,omitempty"`
}
```

### Example `~/.agents/sage.yaml`

```yaml
schema_version: 1
active_profiles:
  - core
profiles:
  core:
    description: Always-on baseline skills and core orchestration agents
  go:
    description: Go engineering, Cobra/Viper CLIs, profiling, and release workflows
    detect_files: ["go.mod"]
  game-dev:
    description: 2D game studio (Ebitengine, GDD, procedural art/audio, sprite animation, balance)
    includes: ["go"]
    detect_files: ["GDD.md", "*.spcscore"]
    detect_grep: ["go.mod:github.com/hajimehoshi/ebiten"]
  writing:
    description: blog article pipeline, voice rubric, copyediting, and humanizer
    detect_files: ["concept.md", "plan.md", "evaluation.md"]
  web-design:
    description: Frontend UI/UX, Hallmark, Impeccable, CSS motion, Hugo, Svelte, and shadcn
    detect_files: ["hugo.toml", "svelte.config.js", "components.json", "DESIGN.md", "SITE.md"]
  ops:
    description: Homelab, Obsidian vault operations, Google Workspace (gog), and Orca environments
    detect_files: ["orca.yaml"]
  pm:
    description: Product charters, PRDs, red-teaming, assumption audits, and master schedules
  growth:
    description: SEO, CRO, copywriting, ads, lifecycle email, pricing, and launch playbooks

skills:
  - name: i-have-adhd
    repo: ""
    path: i-have-adhd
    local_path: ~/code/steve-skills
    profiles: [core]
  - name: go
    repo: ""
    path: go
    local_path: ~/code/go-skills
    profiles: [go]
  - name: ebitengineer
    repo: https://github.com/danicat/skills
    path: game-dev/ebitengineer
    ref: main
    profiles: [game-dev]
  - name: balance-check
    repo: ""
    path: balance-check
    local_path: ~/code/steve-skills
    profiles: [game-dev]
```

---

## Canonical Profile Taxonomy (`dotagents`)

| Profile | Target Repo / Trigger | Skills Included | Agents Included |
| :--- | :--- | :--- | :--- |
| **`core`** *(Global)* | Always active globally | `i-have-adhd`, `verification-before-completion`, `git-commit`, `sage`, `kata`, `roborev-fix`, `systematic-debugging`, `simplify`, `remember`, `obsidian-capture`, `commit-and-delegate`, `find-skills`, `context-budget`, `using-git-worktrees`, `repo-setup` (15) | `pm`, `implement`, `orch`, `orchestrator`, `deep-think`, `ship`, `vault-ops` |
| **`go`** | `go.mod` | `go`, `cobra-viper`, `cli-style`, `cli-design`, `go-profiling`, `go-release`, `go-spec-reviewer`, `fileflow-pathologize`, `wails`, `tdd`, `gauntlet`, `crucible`, `distill`, `simplicity-refactor-loop`, `project-audit` (15) | `gauntlet`, `crucible` |
| **`game-dev`** | `ebiten` in `go.mod`, `GDD.md` | Includes `go` + `vibe-game-developer`, `ebitengineer`, `game-design`, `procedural-art`, `procedural-composer`, `sprite-animation`, `nes-spc-composition`, `gemini-image`, `balance-check` (9 + `go`) | `gauntlet`, `crucible` |
| **`writing`** | `content/posts/`, `concept.md` | `article-pipeline`, `article-ideation`, `article-planning`, `article-research`, `article-writing`, `article-editing`, `article-revision`, `article-copyedit`, `article-citation-audit`, `article-red-team`, `article-illustrator`, `article-publishing`, `article-seo`, `article-promotion`, `article-gauntlet`, `spf13-voice`, `humanizer`, `tighten`, `nat-write`, `ste-writing`, `narrative-structure`, `storytelling`, `deconstruct`, `decorator`, `article-extractor` (25) | `author`, `article-gauntlet` |
| **`web-design`** | `hugo.toml`, `package.json`, `DESIGN.md` | `impeccable`, `hallmark`, `design-taste-frontend`, `css-motion`, `shadcn-ui`, `react-components`, `stitch-react-components`, `stitch-loop`, `design-md`, `site-md`, `enhance-prompt`, `remotion`, `svelte-skills`, `hugo`, `laws-of-ux`, `ux-cognitive-flow`, `explain-interface`, `teardown`, `state-machine`, `break`, `build-design`, `desktop-gui-dev` (22) | Core |
| **`ops`** | `orca.yaml`, vault / homelab | `obsidian-hybrid-search`, `obsidian-vault-guide`, `obsidian-daily`, `obsidian-weekly`, `obsidian-focus`, `obsidian-cli`, `obsidian-markdown`, `obsidian-bases`, `json-canvas`, `defuddle`, `validate-daily`, `daily-harvest`, `harvest-cli`, `weekly-partner`, `meeting-attribution`, `person-enricher`, `gdoc-transcript-sync`, `gog`, `orca-cli`, `orca-per-workspace-env`, `orchestration`, `hermes` (22) | `infra`, `vault-ops` |
| **`pm`** | Strategy / spec repos | `pm-charter`, `pm-prd`, `pm-advisor`, `pm-facilitator`, `strategic-partner`, `assumption-audit`, `plan-red-team`, `master-schedule`, `prd`, `create-specification`, `feature-forge`, `grill-me`, `to-spec`, `to-tickets`, `architecture-designer`, `api-designer`, `the-fool`, `uno-reverse` (18) | `pm`, `deep-think` |
| **`growth`** | Explicit opt-in (`sage profile use growth`) | All 35+ marketing, SEO, CRO, copywriting, ads, lifecycle email, pricing, launch, competitor, and social skills | Core |

---

## Two-Tier Storage & Sync Architecture

### 1. Global Catalog (`~/.agents/catalog/`)

During global `sage sync`:
1. Every resource in `~/.agents/sage.yaml` is synced into `~/.agents/catalog/<kind>/<name>` (using existing symlink logic for valid `local_path` resources and atomic staged copies + manifest repair for remote/repaired resources).
2. `resolveActiveResources(cfg, activeProfiles)` expands profile `includes` transitively:
   - If `cfg.ActiveProfiles` is empty and no resource has `Profiles`, **all** resources are active (legacy mode).
   - Otherwise, resources matching `cfg.ActiveProfiles` (plus any resource with `profiles: [core]`) are selected.
3. Active global skills are linked from `~/.agents/catalog/skills/<name>` into `~/.agents/skills/<name>` and mirrored to `~/.gemini/config/skills/<name>`. Stale links in `~/.agents/skills/` that belong to inactive catalog skills are pruned cleanly.
4. Active global agents in `~/.agents/agents/` (and `omp/agents/`, `claude/agents/`) are synced to `~/.omp/agent/agents/` and `~/.claude/agents/`.

### 2. Project-Local Profile Activation (`./.agents/`)

When `sage profile use <profile...>` or `sage profile use --auto` runs in a project repo `<project>`:
1. Resolves requested profiles (expanding `includes`, e.g., `game-dev` → `["game-dev", "go"]`).
2. Writes `./.agents/sage.yaml` with `active_profiles: [game-dev, go]`.
3. For each resource in global `~/.agents/sage.yaml` matching those profiles (excluding resources already active globally in `core` unless `--standalone` is passed):
   - Creates a symlink `./.agents/skills/<name> -> ~/.agents/catalog/skills/<name>`.
   - Creates a symlink `./.agents/agents/<name>.md -> ~/.agents/catalog/agents/<name>.md`.
   - If `./.claude/` exists in the project, links `./.claude/skills/<name>` and `./.claude/agents/<name>.md`.
4. Prunes symlinks in `./.agents/skills/` that were previously managed by `sage profile` but are no longer in the active profile set.

### 3. Orca Worktree & Dynamic Activation Mechanics

Because Orca (`orca worktree create` / `orca agent launch`) spawns each agent in an isolated git worktree directory, `sage profile` handles worktrees and dynamic loading across three layers:

1. **Git-Clean Worktree Inheritance (`.agents/.gitignore`)**:
   - `sage profile use` writes a `.agents/.gitignore` containing `skills/`, `agents/`, `tasks/`, `memories/`, `commands/`, and `!.gitignore`, `!sage.yaml`.
   - Committing the 3-line `.agents/sage.yaml` (`active_profiles: [game-dev]`) means every new Orca worktree inherits the project's profile declaration without dirtying `git status` with 25 symlinks.
2. **Automatic Materialization on Worktree Checkout (`post-checkout` / Orca Setup)**:
   - `sage profile init-hook` (or `roborev`/`kata` repo init) installs a lightweight `post-checkout` git hook (`[ -f .agents/sage.yaml ] && sage profile sync --quiet || sage profile use --auto --quiet`).
   - When `orca worktree create --run-hooks` creates a worktree, the symlinks materialize from `~/.agents/catalog/` in `<15ms` before the agent's first turn starts.
3. **Dynamic Mid-Task & Subagent Loading**:
   - **New worktree workers / `orca agent launch`**: Receive the newly activated profile immediately at process start because each harness scans `<worktree>/.agents/skills/` and `<worktree>/.claude/skills/` on boot.
   - **Mid-session in an already-running chat**: Running `sage profile use <name>` immediately links `<worktree>/.agents/skills/<skill>`, making `skill://<name>` and file reads work right away; the top-level `<skills>` system-prompt list refreshes on session reload or child subagent spawn.

---

## CLI Surface (`cmd/profile.go`)

```text
sage profile list [--json]
  Lists all defined profiles, included parent profiles, skill/agent counts, and active status.

sage profile show <profile> [--json]
  Lists the exact skills, agents, and auto-detect rules belonging to <profile> (including inherited ones).

sage profile detect [--json]
  Scans current working directory against profile detect_files / detect_grep rules and prints matching profiles.

sage profile use [<profile>...] [--auto] [--global] [--preview] [--json]
  Activates one or more profiles in ./.agents (default) or ~/.agents (with --global).
  --auto detects matching profiles from current repository files and activates them.
  --preview (-n) reports which skills/agents would be linked or pruned without modifying disk.

sage profile clear [--preview] [--json]
  Removes profile-managed symlinks from ./.agents and clears active_profiles in ./.agents/sage.yaml.

sage add <source> --profile <profile>[,<profile>...]
  Tags newly added resource(s) with the specified profile(s) in sage.yaml.
```

---

## Implementation Plan (`~/code/sage`)

| Step | Files | Description | Estimate |
| :--- | :--- | :--- | :--- |
| **1. Schema & Profile Resolver** | `cmd/config.go`, `cmd/profile_resolve.go`, `cmd/profile_resolve_test.go` | Add `Profiles []string` to `Resource`, `ActiveProfiles []string` + `Profiles map[string]ProfileSpec` to `Config`. Implement cycle-safe transitive `includes` expansion and `detectProfiles(repoRoot, cfg)`. | ~25 min |
| **2. Catalog & Active Link Layer** | `cmd/install.go`, `cmd/sync.go`, `cmd/host_sync.go`, `cmd/sync_test.go` | Route `sage sync` when `ActiveProfiles` is non-empty through `~/.agents/catalog/<kind>/<name>` and reconcile active symlinks in `~/.agents/skills/` and `~/.gemini/config/skills/`. Preserve legacy direct install when `ActiveProfiles` is empty. | ~45 min |
| **3. `sage profile` Subcommands & `--profile` Flag** | `cmd/profile.go`, `cmd/add.go`, `cmd/profile_test.go` | Implement `sage profile {list,show,detect,use,clear}` with `--auto`, `--global`, `--preview`, `--json`, and shell completion. Add `--profile` flag to `sage add`. | ~35 min |
| **4. Tag `dotagents/sage.yaml`** | `~/code/dotagents/sage.yaml` | Populate `profiles:` definitions and tag the ~170 skills and 12 agents into `core`, `go`, `game-dev`, `writing`, `web-design`, `ops`, `pm`, and `growth`. | ~15 min |

## Verification Criteria

1. **Backward compatibility**: All existing `go test ./...` tests in `sage` pass unchanged when `ActiveProfiles` is empty.
2. **Transitive resolution**: `game-dev` automatically pulls in `go` skills without duplicating symlink transactions.
3. **Zero-network local activation**: `sage profile use game-dev` in an offline temp directory links all `game-dev` + `go` skills from `~/.agents/catalog/` in `<50ms` and exits `0`.
4. **Clean pruning**: Switching from `sage profile use writing` to `sage profile use go` removes `article-*` symlinks from `./.agents/skills/` while leaving any user-authored local skills untouched.
5. **Preview parity**: `sage profile use game-dev --preview --json` matches the exact link/prune set performed by a live run.
