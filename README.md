# sage

A CLI tool for managing shared AI agent resources across tools — Warp/Oz, Claude Code, GitHub Copilot, VS Code, and Gemini.

Implements part of the [.agents Protocol](https://dotagentsprotocol.com), a vendor-neutral **draft** specification — see [Relationship to the `.agents` Protocol](#relationship-to-the-agents-protocol) for exactly what sage does and does not implement. Resources live in various git repos; sage fetches them and syncs them into `~/.agents/` (or a local `.agents/` for per-project configs). Global skills are also mirrored to `~/.gemini/skills/` for Gemini and Antigravity.

## Install

```
go install github.com/spf13/sage@latest
```

## Quick Start

Add anything from a git repo — sage auto-detects skills, agents, tasks, and memories:

```
sage add spf13/go-skills/go
```

Or add from a **local directory** (symlinked — edits are live):

```
sage add ~/code/my-skills
```

You can also use type-specific commands when you want explicit control:

```
sage skills add spf13/go-skills/cobra-viper
sage agents add owner/repo/my-agent
sage tasks add owner/repo/tasks/daily-review
sage memories add owner/repo/memories/arch-decisions.md
```

Keep everything up to date:

```
sage sync
```

**Local (per-project) config** — use `--agents-dir` to install into a project's `.agents/` instead of `~/.agents/`:

```
sage --agents-dir .agents add owner/repo/resource
```

## `sage add` — auto-detect anything

`sage add <repo|local-path>` accepts a remote git repo or a local directory. It scans for all resource types and installs them all.

### Remote repo formats

| Format | Example |
|--------|---------|
| Full git URL | `https://github.com/owner/repo.git` |
| GitHub tree URL | `https://github.com/owner/repo/tree/main/go` |
| GitHub shorthand | `spf13/go-skills/cobra-viper` |
| npx install command | `npx skills@latest add spf13/go-skills/go` |

### Local directory

```
sage add ~/code/my-skills            # link all resources found in the directory
sage add ~/code/my-skills/cobra-viper  # link a single skill
sage add ./my-skill                  # relative path works too
```

Resources are **symlinked**, not copied — edits inside the source directory are reflected immediately without re-syncing.

When you add a directory, sage records the path in the manifest. Later runs of `sage sync` **re-scan** the directory and automatically link any new resources added since the last `sage add`.

If a destination already exists as a real directory (e.g. previously installed from git), sage errors and tells you to remove it first:

```
sage skills remove cobra-viper
sage add ~/code/my-skills
```

| Flag | Description |
|------|-------------|
| `--path` | Path to a specific resource within the repo or local directory |
| `--name` | Local name override |
| `--ref` | Git branch, tag, or commit to track (remote only) |

## Resource Types

sage installs the four markdown content types the [.agents Protocol](https://dotagentsprotocol.com) defines, plus one it does not (`commands`):

| Type | Marker | Installed to |
|------|--------|-------------|
| Skills | `SKILL.md` | `~/.agents/skills/<name>/` and `~/.gemini/skills/<name>/` for global installs |
| Agents | `agent.md` | `~/.agents/agents/<name>/` |
| Tasks | `task.md` | `~/.agents/tasks/<name>/` |
| Memories | `memories/*.md` | `~/.agents/memories/<name>` |
| Commands | any file directly inside a `commands/` directory | `~/.agents/commands/<name>` (a file; `<name>` keeps its extension) |

Each of the four protocol types has its own subcommand (`sage skills`, `sage agents`, `sage tasks`, `sage memories`) with `add`, `list`, and `remove`. Commands have no subcommand of their own: `sage add` installs them, `sage sync` picks up commands that newly appear in a registered local source directory, and `sage list` does not show them. A command installed from a remote git repository is **not** re-fetched by `sage sync` — its installed copy stays as it was until you add it again.

### `sage skills add <repo|local-path> [flags]`

Add a skill. Searches for directories containing `SKILL.md`.

### `sage agents add <repo|local-path> [flags]`

Add a sub-agent profile. Searches for directories containing `agent.md`.

### `sage tasks add <repo|local-path> [flags]`

Add a repeat task. Searches for directories containing `task.md`.

### `sage memories add <repo|local-path> [flags]`

Add memory files. Searches for `.md` files inside `memories/` directories.

### `sage <type> list`

List all managed resources of that type.

### `sage <type> remove <name>`

Remove a resource from the manifest and delete its local files.

### `sage sync`

Re-sync all resources of all types from their upstream sources. For remote resources this re-clones the repo. For local resources this re-scans the source directory and links any newly added resources.

## How It Works

sage maintains a manifest (`~/.agents/sage.yaml`) that tracks where each resource came from.

**Remote resource:**
```yaml
skills:
  - name: cobra-viper
    repo: https://github.com/spf13/go-skills
    path: cobra-viper
```

**Local resource:**
```yaml
skills:
  - name: cobra-viper
    repo: ""
    path: cobra-viper
    local_path: ~/code/my-skills
```

For remote resources, `sage sync` shallow-clones the repo and copies files into `~/.agents/<type>/`. For local resources it creates (or refreshes) a symlink from `~/.agents/<type>/<name>` to the source directory. **Exception:** when a local skill has an invalid manifest `name:`, Sage creates a mirrored installed directory and repairs only the installed `SKILL.md` so the source tree stays unchanged. Global skills are also copied or linked into `~/.gemini/skills/<name>/`; local and custom `--agents-dir` installs are not mirrored. No local cache, no external `git` dependency — sage uses [go-git](https://github.com/go-git/go-git) for a single self-contained binary.

## Local Development Workflow

A common pattern when developing your own skills:

```bash
# One-time: register your local skills folder
sage add ~/code/my-skills

# Valid local resources stay live via symlink.
# Invalid skill manifest names are mirrored into ~/.agents/skills and repaired on sync.
# Added a new skill to ~/code/my-skills? Just sync:
sage sync
```

## Agent Configuration

**Claude Code** — add to `~/.claude/CLAUDE.md`:
```
Read and follow skills in ~/.agents/skills/ when relevant.
Read agent profiles in ~/.agents/agents/ for sub-agent delegation.
```

**GitHub Copilot** — add to `.github/copilot-instructions.md`:
```
Consult ~/.agents/skills/ for reusable skill definitions.
```

**Warp / Oz** — reference skills by path in Warp settings or project rules.

**Gemini / Antigravity** — Sage automatically installs global skills to `~/.gemini/skills/<name>/SKILL.md`.

## Relationship to the `.agents` Protocol

The [.agents Protocol](https://dotagentsprotocol.com) is a **draft** specification — the site is dated 2026-02-24 and describes itself as still evolving. sage implements the parts of it that its command tree supports, and diverges deliberately elsewhere. This table is the whole story, so you can tell what to expect without reading the source:

| Protocol specifies | sage | Consequence |
|---|---|---|
| `skills/*/skill.md`, `agents/*/agent.md`, `tasks/*/task.md`, `memories/*.md` | implements | Resource markers are matched case-insensitively (`SKILL.md`, `agent.md`, `task.md` all work) |
| `config.json` — "plain JSON for config, no YAML dependency" | `sage.yaml`, YAML | sage stores provenance (source repo, ref, sub-path) that the draft protocol does not define |
| Frontmatter is "simple `key: value` lines. Not full YAML" | full YAML (`gopkg.in/yaml.v3`) | Simple frontmatter parses fine; sage also accepts real YAML |
| Two layers, `~/.agents` + `./.agents`, "shallow-merge by key", "merge by ID (workspace wins)" | no merge or overlay | A global install and a project install are separate; `--agents-dir` (or `--local`) selects exactly one, and sage never merges them |
| `mcp.json` for MCP tools | not implemented | sage has no MCP support and installs no MCP configuration |
| `agents.md` (AGENTS.md-style instructions) | not implemented | sage neither installs nor reads `.agents/agents.md`; keep instruction files wherever your tool expects them |
| Atomic writes (temp file + rename) | implements | Manifest writes and resource swaps are staged and rolled back on failure |

If you are arriving from the protocol site expecting sage to read `config.json`, to merge `~/.agents` with `./.agents`, or to manage `mcp.json` or `agents.md`: it does none of those. Full conformance to the draft — JSON config, layered merge, MCP — is not implemented, and is intentionally not promised here while the specification can still change.

## License

[Mozilla Public License 2.0](LICENSE)
