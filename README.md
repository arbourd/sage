# sage

A CLI tool for managing shared AI agent resources across tools — Warp/Oz, Claude Code, GitHub Copilot, VS Code, and Gemini.

Follows the [.agents Protocol](https://dotagentsprotocol.com) — a vendor-neutral open standard. Resources live in various git repos; sage fetches them and syncs them into `~/.agents/` (or a local `.agents/` for per-project configs).

## Install

```
go install github.com/spf13/sage@latest
```

## Quick Start

Add anything from a git repo — sage auto-detects skills, agents, tasks, and memories:

```
sage add spf13/go-skills/go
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

`sage add <repo>` clones the repo, scans for all resource types, and installs them all. `<repo>` accepts:

| Format | Example |
|--------|---------|
| Full git URL | `https://github.com/owner/repo.git` |
| GitHub tree URL | `https://github.com/owner/repo/tree/main/go` |
| GitHub shorthand | `spf13/go-skills/cobra-viper` |
| npx install command | `npx skills@latest add spf13/go-skills/go` |

| Flag | Description |
|------|-------------|
| `--path` | Path to a specific resource within the repo |
| `--name` | Local name override |
| `--ref` | Git branch, tag, or commit to track |

## Resource Types

sage supports all resource types defined by the [.agents Protocol](https://dotagentsprotocol.com):

| Type | Marker | Installed to |
|------|--------|-------------|
| Skills | `SKILL.md` | `~/.agents/skills/<name>/` |
| Agents | `agent.md` | `~/.agents/agents/<name>/` |
| Tasks | `task.md` | `~/.agents/tasks/<name>/` |
| Memories | `memories/*.md` | `~/.agents/memories/<name>` |

Each type has its own subcommand (`sage skills`, `sage agents`, `sage tasks`, `sage memories`) with `add`, `list`, and `remove`.

### `sage skills add <repo> [flags]`

Add a skill. Searches for directories containing `SKILL.md`.

### `sage agents add <repo> [flags]`

Add a sub-agent profile. Searches for directories containing `agent.md`.

### `sage tasks add <repo> [flags]`

Add a repeat task. Searches for directories containing `task.md`.

### `sage memories add <repo> [flags]`

Add memory files. Searches for `.md` files inside `memories/` directories.

### `sage <type> list`

List all managed resources of that type.

### `sage <type> remove <name>`

Remove a resource from the manifest and delete its local files.

### `sage sync`

Re-sync all resources of all types from their upstream sources.

## How It Works

sage maintains a manifest (`~/.agents/sage.yaml`) that tracks where each resource came from:

```yaml
skills:
  - name: go
    repo: https://github.com/spf13/go-skills
    path: go
agents:
  - name: code-reviewer
    repo: https://github.com/owner/agents
    path: agents/code-reviewer
tasks:
  - name: daily-review
    repo: https://github.com/owner/tasks
    path: tasks/daily-review
memories:
  - name: arch-decisions
    repo: https://github.com/owner/memories
    path: memories/arch-decisions.md
```

When you `add` or `sync`, sage shallow-clones the repo, copies the resource into the appropriate `~/.agents/<type>/` directory, and cleans up. No local cache, no external `git` dependency — sage uses [go-git](https://github.com/go-git/go-git) for a single self-contained binary.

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

**Gemini** — reference from `.gemini/settings.json` or instruction files.

## License

[Mozilla Public License 2.0](LICENSE)
