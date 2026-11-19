# sage

[![CI](https://github.com/spf13/sage/actions/workflows/ci.yml/badge.svg)](https://github.com/spf13/sage/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/spf13/sage.svg)](https://pkg.go.dev/github.com/spf13/sage)
[![License: MPL 2.0](https://img.shields.io/badge/License-MPL_2.0-brightgreen.svg)](LICENSE)

**Install your agent resources once. Keep them in step from there — not once per tool, and not once per machine.**

sage installs skills, sub-agent profiles, tasks, memories, and commands from git repositories or local directories into a **single agents directory** (`~/.agents`, or a project-local `./.agents`), records where each one came from, and keeps it in step with its source. One directory to install into, and one command to refresh it: `sage add`, then `sage sync`.

You wrote a skill that finally gets your agent to stop making the same mistake. You have a sub-agent profile you delegate to, a task you run every morning, a memory file of decisions and conventions. Every tool wants its own copy in its own directory, so the same files get installed into each tool and each machine — and the copies drift the first time you improve one of them. sage removes that distribution problem rather than restating it.

## What you get

- **Install once per resource, not once per tool.** `sage add owner/repo/path` fetches the source and installs every resource it finds, so the same resource arrives the same way on the next machine you set up.
- **One command keeps everything current.** `sage sync` re-fetches remote skills, agents, tasks, and memories at their tracked ref and re-scans local sources for new ones, so improvements upstream — or edits of your own — land everywhere at once.
- **Live edits while you are still writing.** A local source is symlinked into place rather than copied, so the bytes your editor saves are the bytes your agent reads, with no stale copy to re-sync. (The one documented exception is a skill whose own manifest sage has to repair.)
- **You can always see what is installed, and where it came from.** `sage list` shows every skill, agent, task, and memory with its source, path, and ref, drawn from a `sage.yaml` manifest that is plain YAML you can read or edit by hand. Commands are the exception: they install but are not listed, so read `commands/` in the agents directory for those.
- **A failed update cannot take out a working install.** Updates are staged beside their destination and the previous version is restored if anything fails; paths left behind by an interrupted run are reconciled on your next command.
- **The dangerous failure modes are refused before anything is written.** Destinations cannot escape the managed root, colliding names and unknown manifest fields are rejected without mutating the tree, and credentials in a URL are refused and redacted from every message. Each of these is defended by tests.
- **Nothing else to install and nothing to keep running.** sage is a single Go binary that fetches over HTTPS by itself — no `git` binary, no cache directory, no daemon — and CI runs the full test gate on Linux, macOS, and Windows.

## Who sage is for

sage pays off when any of these is true:

- **You use more than one agent.** Claude Code, Antigravity / Gemini CLI, Copilot, Codex, Cursor, and Warp each look in their own directory for skills, sub-agents, and prompts. The [Agent Skills](https://agentskills.io) standard — the one Claude Code itself follows — tells clients to scan `.agents/skills/` in your home directory and in your project precisely so that skills installed by other clients are visible to yours, and Gemini CLI already reads `~/.agents/skills/` as an alias of `~/.gemini/config/skills/`. sage is what installs into that directory and keeps it current.
- **You set machines up more than once.** A new machine becomes `go install` plus `sage add` against sources you already own, instead of re-creating several tool-specific directories by hand.
- **You want to answer "where did this come from?"** Every install is recorded in `sage.yaml` with its source repo, ref, and sub-path, and `--ref` pins a tag or commit — so the instructions your agent follows have a provenance you can audit before the next `sage sync` moves them.
- **You publish resources** for a team or the public, and would rather point people at one command than document every tool's directory.
- **You want the types nothing else installs for you.** `tasks/` and `memories/` are defined by the [`.agents` protocol](https://dotagentsprotocol.com) rather than by any vendor standard, so there is no vendor installer to fall back on — sage is what places them predictably and records where they came from.

**Skip sage if either of these is true:**

- **You use exactly one agent, on one machine, and it already does what you need.** If Claude Code is your only tool, `~/.claude/skills/`, `~/.claude/agents/`, and `/plugin marketplace add owner/repo` followed by `/plugin install` already install and update from git — and as of this writing Claude Code does not read `~/.agents/` on its own, so sage would add a directory plus a wiring line rather than fill a gap. Install sage when the second tool, the second machine, or an auditable manifest is worth that wiring line. Not before.
- **You want MCP servers, hooks, or a plugin ecosystem managed for you.** sage installs files in the five resource types above and nothing else: no `mcp.json`, no hooks, no catalog to browse. Use [Claude Code plugins](https://code.claude.com/docs/en/plugin-marketplaces) or your tool's own extension system for those.

**The Claude Code case, spelled out.** Claude Code already reads `~/.claude/skills/`, `~/.claude/agents/`, and plugins from git marketplaces, so sage replaces nothing you have today. What it adds is placement in a tool-neutral directory (`~/.agents`), a manifest that records source, ref, and sub-path for every resource, `--ref` pinning, updates that roll back instead of half-applying, and one command that reproduces the whole set on a new machine. If two or more of those are worth a line in `CLAUDE.md` to you, sage earns its place; if none are, use `~/.claude/skills/` and skip it.

## What sage gives you over the alternatives

| Instead of… | That gets you | sage adds |
|---|---|---|
| **Per-tool native installs** — `/plugin marketplace add` plus `/plugin install` in Claude Code, `gemini skills install <url>`, or copying a directory into `.github/skills/` for Copilot | No wiring, vendor-managed updates, and the tightest integration with that one tool | One install per resource into the cross-client directory the Agent Skills standard points at, one manifest covering every tool, one `sage sync` — and no re-install pass when you add the next agent |
| **[`npx skills add`](https://github.com/vercel-labs/skills)** — the closest relative, covering Claude Code, Codex, Cursor, OpenCode, and dozens more clients | Skills from git, placed in each client's own directory | sage accepts the same command line (`sage add npx skills@latest add owner/repo/skill`) and adds agents, tasks, memories, and commands, a provenance manifest, pinned refs, and one static binary with no Node runtime |
| **A dotfiles repo or git submodule** with symlinks you maintain by hand | Full control, no new dependency, and it is fine for a handful of files | sage writes the symlink for local sources, re-fetches remotes at their tracked ref, records source, ref, and sub-path per resource, refuses names and destinations it cannot contain safely, and stages every update so a failure restores the previous install |

Every claim about another tool here links to that tool's own documentation, and vendor behavior changes — follow the link rather than trusting this table. sage verifies none of it. What sage guarantees sits on its own side of the boundary: it places and refreshes files, and it never runs them.

**Scope, up front.** sage **places and refreshes files**. It does not verify that any tool discovers, activates, or consumes what it installs — wiring a tool is a [one-time step you perform](#agent-configuration) — and it never executes the content it installs. Read [Safety](#safety-read-this-before-sage-add-someone-elses-repo) before you install anyone else's repository, and [Relationship to the `.agents` Protocol](#relationship-to-the-agents-protocol) for exactly which parts of that vendor-neutral **draft** specification are implemented.

## Install

Requires **Go 1.26.6 or newer**.

```bash
go install github.com/spf13/sage@latest
sage version   # version, commit, and build date of the binary you just installed
```

Tags also build prebuilt archives for Linux, macOS, and Windows (see
[`.github/workflows/release.yml`](.github/workflows/release.yml)). Verify a
download against the published `checksums.txt` before running it:

```bash
go run github.com/spf13/sage/hack/verify-checksums@<version> .
```

**Upgrading from an earlier build?** Read [docs/upgrading.md](docs/upgrading.md)
first: several checks that used to pass silently now fail loudly, and the
document says exactly what changed and what to do about each one.

## Quick Start

```bash
# Add everything a repo or directory contains (skills, agents, tasks, memories, commands)
sage add spf13/go-skills/go
sage add ~/code/my-skills

# Preview what an add would install, writing nothing
sage add spf13/go-skills/go --preview

# See what is installed, and refresh everything from its source
sage list
sage sync
```

When you want explicit control, every protocol resource type has its own subcommand:

```bash
sage skills add spf13/go-skills/cobra-viper
sage agents add owner/repo/my-agent
sage tasks add owner/repo/tasks/daily-review
sage memories add owner/repo/memories/arch-decisions.md
```

Remote sources are accepted as a full git URL, a GitHub tree URL, an `owner/repo/path` shorthand, or an `npx skills@latest add ...` command line.

## Safety: read this before `sage add <someone-elses-repo>`

- **You are installing someone else's instructions into your home directory.** Skills, agents, and tasks are instructions your AI tool will follow. `sage add` does not review, sandbox, or vet them.
- **Resources may contain executable content.** sage copies or links the files a resource contains; it never runs them. Anything a resource ships (helper scripts, hooks, binaries) runs only if you or your agent choose to run it, and its behaviour is your responsibility.
- **`sage sync` follows mutable refs silently.** Unless you pinned `--ref`, every sync re-fetches the source's default branch, so the bytes of an installed resource can change between syncs with nothing to review. Pin a tag or commit (`--ref v1.2.3`) when you care about that, and read the source before you trust it.
- **`sage sync --preview` is read-only.** It re-fetches each remote resource at its tracked ref into a temporary clone, compares it against what is installed, and reports the drift — then deletes the clone. It writes nothing: the installed tree and `sage.yaml` are untouched. It exits `0` when everything matches and `1` when anything drifted or could not be inspected, so it works as a pre-sync check.
- **Selective sync is the same sync, narrowed.** `sage sync <selector>...` shares the exact mutation semantics of a full sync: selecting a subset only narrows which resources are visited, and it does not change how any resource is fetched, staged, swapped, or mirrored, or which untracked resources a full sync discovers.
- **sage writes outside the agents directory in one case.** Skill installs are mirrored to `~/.gemini/config/skills/` (see [Agent Configuration](#agent-configuration)) whenever the agents directory resolves to `~/.agents`. Point `--agents-dir` or `--local` at any other directory and nothing outside it is written; the check is on the resolved path rather than on the flag, so spelling the default out with `--agents-dir ~/.agents` still mirrors.
- **sage will not make a resource work.** It places files. Whether a tool reads them, and how it interprets them, is outside anything sage verifies.
- **`--preview` writes nothing.** `sage add <source> --preview` resolves the source exactly as a real add would — cloning remote sources, detecting every resource, and computing each destination — then prints the plan and exits without creating a manifest, a symlink, or any installed files. It is sage's only flag that previews without writing.

## How It Works

sage keeps a manifest of every resource it installed and where that resource came from.

- **Remote resource** — `sage add owner/repo/path` shallow-clones the repository at the tracked ref and copies the resource into the agents directory. `sage sync` re-clones, so the installed copy follows its source.
- **Local resource** — `sage add ~/code/my-skills` creates a **symlink** from the agents directory to your source directory, so edits are live and no copy exists to go stale. This is the one place symlinks are explained; everything else cross-references here.
- **Gemini mirror** — when the agents directory resolves to `~/.agents` (the default, whether or not you pass it as `--agents-dir`), skills are also installed into `~/.gemini/config/skills/` for Gemini and Antigravity. Any other directory is not mirrored.
- **Command mirrors** — `~/.agents/commands/*.md` is the portable form of a slash command. A global `sage sync` also copies every markdown command into the private command directory of each harness installed on the host that only reads its own: `~/.omp/agent/commands/`, `~/.claude/commands/`, `~/.codex/commands/`, and `~/.config/opencode/commands/`. A hidden `.sage-commands.json` beside each mirror records exactly what sage placed there, so a command removed upstream is pruned on the next sync, and a file you wrote yourself in that directory is never overwritten (sage stops with an error naming it).
- **Transactions** — an update is staged beside its destination, the previous version is backed up, and the swap is renamed into place; on failure the previous version is restored. Staging and backup directories left behind by an interrupted run are reconciled on the next command.
- **No cache, no `git` binary** — cloning uses [go-git](https://github.com/go-git/go-git) inside the sage binary.

## Resource Types

sage installs the four markdown content types the [.agents Protocol](https://dotagentsprotocol.com) defines, plus one it does not (`commands`):

| Type | Marker | Installed to | Reach for it when |
|------|--------|--------------|-------------------|
| Skills | `SKILL.md` | `~/.agents/skills/<name>/` (and `~/.gemini/config/skills/<name>/` for global installs) | You keep re-explaining a procedure, or you want a capability the agent should reach for on its own |
| Agents | `agent.md` | `~/.agents/agents/<name>/` | You want a specialist profile to delegate a whole class of work to, with its own instructions |
| Tasks | `task.md` | `~/.agents/tasks/<name>/` | You want a recurring job (a review, a digest) that the agent runs on a schedule |
| Memories | `memories/*.md` | `~/.agents/memories/<name>` (a file; the `.md` suffix is dropped from the name) | You want durable context that survives a session: decisions, conventions, preferences |
| Commands | any `.md` file directly inside a `commands/` directory | `~/.agents/commands/<name>` (a file; `<name>` keeps its extension), then mirrored into each installed harness's own command directory on `sage sync` | You want a saved slash command (or helper file) alongside the agent configuration |

Marker files are matched case-insensitively (`SKILL.md`, `agent.md`, `task.md` all work).

Discovery walks the whole source tree but prunes directories that never hold installable resources: `.git`, `templates`, `testdata`, `vendor`, and `node_modules`. A `SKILL.md` sitting in a `templates/` scaffold — as in the `go-skills` repository — is scaffolding, not a skill, and is not registered.

Each of the four protocol types has its own subcommand (`sage skills`, `sage agents`, `sage tasks`, `sage memories`) with `add`, `list`, and `remove`. Commands have no subcommand of their own: `sage add` installs them, `sage sync` picks up commands that newly appear in a registered local source directory, and `sage list` does not show them. A command installed from a remote git repository is **not** re-fetched by `sage sync` — its installed copy stays as it was until you add it again.

## Command Reference

| Command | What it does |
|---------|--------------|
| `sage add <repo\|local-path>` | Detect every resource type at the source and install all of them |
| `sage skills add` / `agents add` / `tasks add` / `memories add` | Install one resource type |
| `sage list`, `sage <type> list` | List managed resources with their source, path, and ref |
| `sage <type> remove <name>` | Remove a resource from the manifest and delete its installed files |
| `sage sync [<selector>...]` | Re-fetch remote resources and re-scan local sources — with optional selectors, only the resources they name |
| `sage validate <dir>` | Check every skill under `<dir>` against the Agent Skills essentials, writing nothing |
| `sage version` | Print build identity (identical to `sage --version`) |

`sage add` flags: `--path` (a specific resource inside the source), `--name` (override the local name), `--ref` (branch, tag, or commit to track; remote only), `--latest-tag` (track the newest remote tag instead of the default branch; refused together with `--ref` or an `@ref` selector), `--preview` (resolve and print the install plan, then exit without writing anything).

Pin a version with `@ref` sugar on any remote source — shorthand, full git URL, or tree URL — or let `--latest-tag` pick the newest tag for you:

```bash
sage add spf13/go-skills/go@v1.2.0                              # shorthand with a tag selector
sage add https://github.com/owner/repo.git@v1.2.0               # full URL with a tag selector
sage add https://github.com/owner/repo/tree/main/skill-name@v2  # tree-URL ref (main) still wins
sage add spf13/go-skills --latest-tag                           # newest semver tag (v10 > v2 > v1)
```

The selector precedence is `--ref`, then the tree-URL ref, then `@ref`. `--latest-tag` picks the highest valid semver tag, falling back to the tag on the most recent commit when no tag is a version. `@ref` sugar is not accepted on local paths.

`sage sync --preview` reports drift without changing anything. It re-fetches each remote resource at its tracked ref, compares it against the installed copy, and prints one line per resource as `<status> <kind> <name> (<source>)`. A status is one of `changed`, `identical`, `new` (tracked in the manifest but not installed yet), `removed` (installed files that the source no longer has), or `live` (a local symlink, always current). A summary trailer follows:

```bash
$ sage sync --preview
identical skill cobra-viper (https://github.com/spf13/sage-skills)
changed agent reviewer (https://github.com/acme/agents)
live skill local-notes (/home/you/code/notes)
Summary: 1 changed, 1 identical, 0 new, 0 removed, 1 live. Preview only - nothing changed.
```

Exit codes: `0` when nothing has drifted and every resource is readable, `1` when any resource is `changed`, `new`, or `removed`, or when a resource could not be inspected (its repository is unreachable, say). It never writes to disk — running it before `sage sync` shows exactly what a real sync would move.

### Updating only what you name

`sage sync` accepts optional positional selectors, so you can refresh a subset instead of everything. A selector matches a tracked resource by **name** — canonicalized case- and path-insensitively, with the manifest spelling preserved in the output — or by **source repo**, and selects the union of both. Every repo spelling compares equal: the full `https://github.com/spf13/go-skills` URL, the scheme-less `github.com/spf13/go-skills`, the `spf13/go-skills` shorthand, a `.git` suffix, a trailing slash, and mixed case all name the same repo. A three-segment shorthand such as `spf13/go-skills/tdd` still means repo scope, not one resource.

```bash
sage sync cobra-viper                            # one tracked resource, by name
sage sync github.com/spf13/go-skills             # every resource from one repo (URL or owner/repo shorthand)
sage sync spf13/go-skills cobra-viper --preview  # compose selectors; preview the selected set only
```

Zero arguments keeps the existing refresh-everything behavior, unchanged. If a name selector matches resources of more than one kind, all of those matches update and the output names each resource's kind. Unknown selectors are a hard error: sage lists every selector that matched nothing and changes nothing — every selector is validated before any clone, copy, or manifest write. `--preview` composes with selectors and reports drift for the selected set only.

### Validating a local skill directory

`sage validate <dir>` checks the skills you are about to publish, before anyone installs them. It discovers every directory containing a `SKILL.md` under `<dir>` — the same walk `sage add` uses, so scaffolding, fixture, vendored, and dependency trees (`.git`, `templates`, `testdata`, `vendor`, `node_modules`) are skipped — and validates all of them, not just the first. The path is resolved against the current directory, so a relative path works like it does for `sage add`.

It checks each skill against the Agent Skills essentials:

- `SKILL.md` exists at the skill root and opens with YAML frontmatter (`---` delimiters on their own lines).
- The frontmatter declares `name` and `description` as non-empty strings.
- `name` matches the skill's directory name.
- `name` is portable and passes the same validation as any resource name (see [Name validation](#name-validation)).
- `allowed-tools`, when present, is a string — a YAML list is rejected.

One line is printed per skill (`ok <name>` or `FAIL <name>: <reasons>`) followed by a `N passed, M failed` trailer. It writes nothing, reads no manifest, and uses no network:

```bash
$ sage validate ./skills
ok cobra-viper
FAIL deploy: name "deploy-skill" does not match directory "deploy"; allowed-tools must be a string, not a list
1 passed, 1 failed
```

Exit code: `0` when every skill passes, `1` when any skill fails or when `<dir>` contains no skills (`no skills found under <dir>`).

Global flags:

| Flag | Meaning |
|------|---------|
| `--agents-dir <dir>` | Install into `<dir>` instead of `~/.agents`. The Gemini mirror only happens when `<dir>` resolves to `~/.agents`. |
| `--local` | Shorthand for a project-local `./.agents` directory. Ignored if `--agents-dir` is given explicitly. Project-local installs are never mirrored. |

## The Manifest

Every install is recorded in `<agents-dir>/sage.yaml`, which is plain YAML you can read and edit by hand:

```yaml
schema_version: 1
skills:
    - name: cobra-viper
      repo: https://github.com/spf13/go-skills
      path: cobra-viper
      ref: v1.2.3
    - name: my-skill
      repo: ""
      path: skills/my-skill
      local_path: /Users/you/code/my-skills
memories:
    - name: arch
      repo: ""
      path: memories/arch.md
      local_path: /Users/you/code/my-skills
```

- `schema_version` is `1`. An unsupported value is rejected with the supported version in the message.
- Unknown fields are **rejected**, not ignored: adding one gives `field <name> not found in type cmd.Config`, and the command exits without touching anything. Older manifests that predate a field will not load silently — you will be told.
- `repo` is empty for local resources, which carry `local_path` instead; `ref` is omitted when the default branch is tracked.

### Name validation

Resource names must equal their portable, sanitized form, so an install created on one operating system is safe on every other:

- Names cannot be empty, `.`, `..`, contain path separators or `:`, contain control characters, or begin or end with whitespace.
- Reserved device names are rejected rather than renamed: `sage add` on a directory named `CON` fails with `invalid resource name "CON": not in portable clean form (would sanitize to "CON_")`.
- Names that differ only by case or sanitization collide and are rejected **before** anything is written: `memory "dup" and skill "dup" in batch sanitize or case-fold to the same portable name "dup"`.
- When a **skill's own manifest** (`SKILL.md` frontmatter) declares an unusable `name`, sage repairs the copy it installs and leaves your source tree untouched: `repaired skill manifest name "bad/name" -> "bad-name"`.

## What an Agents Directory Looks Like

```
~/.agents/
├── sage.yaml                     # the manifest
├── skills/
│   ├── cobra-viper/              # copied from a remote repo
│   │   └── SKILL.md
│   └── my-skill -> ~/code/my-skills/skills/my-skill   # symlink for a local source
├── agents/
│   └── reviewer/
│       └── agent.md
├── tasks/
│   └── daily-review/
│       └── task.md
├── memories/
│   └── arch-decisions            # a file; the .md suffix is dropped
└── commands/
    └── deploy.md                 # a file; the extension is kept
```

`sage list` prints the same content as a table, grouped by type:

```
Skills:
  NAME      SOURCE                                     PATH             REF
  cobra-viper  https://github.com/spf13/go-skills      cobra-viper      v1.2.3
  my-skill  /Users/you/code/my-skills                  skills/my-skill  (local)

Memories:
  NAME  SOURCE                        PATH              REF
  arch  /Users/you/code/my-skills     memories/arch.md  (local)
```

`sage list --json` prints the same manifest as one machine-readable JSON
document instead of a table. Every kind is always present — as an empty array
when it has no entries — and each entry uses the manifest's stable snake_case
keys (`name`, `repo`, `path`, `ref`, `local_path`), with the raw values rather
than the table's `(local)`/`(default)` labels. Local resources set `local_path`
and leave `repo` empty; `ref` is `""` when unset. Entries are sorted by name
within each kind, and the output is a single compact line ending in a newline
(shown pretty-printed here for readability):

```json
{
  "skills": [
    { "name": "cobra-viper", "repo": "https://github.com/spf13/go-skills", "path": "cobra-viper", "ref": "v1.2.3", "local_path": "" },
    { "name": "my-skill", "repo": "", "path": "skills/my-skill", "ref": "", "local_path": "/Users/you/code/my-skills" }
  ],
  "agents": [],
  "tasks": [],
  "memories": [
    { "name": "arch", "repo": "", "path": "memories/arch.md", "ref": "", "local_path": "/Users/you/code/my-skills" }
  ],
  "commands": []
}
```

## Uninstall

Remove resources first, then sage itself:

```bash
# Remove individual resources (from the manifest and from disk)
sage skills remove cobra-viper
sage agents remove reviewer
sage tasks remove daily-review
sage memories remove arch-decisions

# Commands have no subcommand: delete their entry from <agents-dir>/sage.yaml
# and delete the matching file under <agents-dir>/commands/.

# Remove everything sage installed anywhere on this machine
rm -rf ~/.agents ~/.gemini/config/skills

# Remove the binary (go install puts it in GOBIN, or GOPATH/bin)
rm "$(go env GOPATH)/bin/sage"
```

`sage remove` does not exist; removal is per type. If you installed with `--local`, the files live in `<project>/.agents` rather than `~/.agents`.

## Troubleshooting

| Symptom | What it means | Fix |
|---------|---------------|-----|
| `... already exists as a real file/directory. To replace it with a local link, remove it first: sage skills remove <name>` | The destination holds a directory copied from a remote install, and sage will not delete it for you | Run the printed `remove` command, or delete the path, then add again |
| `invalid resource name "CON": not in portable clean form (would sanitize to "CON_")` | The name is not safe on every operating system | Rename the source directory (or use `--name`) |
| `memory "dup" and skill "dup" in batch sanitize or case-fold to the same portable name "dup"` | Two resources resolve to the same installed name | Give one of them a different name |
| `local path "...": ... The system cannot find the file specified` | The local source directory does not exist | Check the path, or drop `~` expansion problems by using an absolute path |
| `cloning https://github.com/owner/repo: authentication required: Repository not found` | The repository is private, or the name is wrong | `gh auth login`, or export `GITHUB_TOKEN`/`GH_TOKEN` |
| `cloning <repo>: ... reference not found` | `--ref` does not name an existing branch, tag, or commit | Check the ref name on the host, or omit `--ref` to track the default branch |
| `parsing <agents-dir>/sage.yaml: ... field <name> not found in type cmd.Config` | The manifest was hand-edited with a field sage does not know | Remove the field; see [The Manifest](#the-manifest) for the accepted shape |
| A skill is installed but the tool ignores it | sage only places files; nothing verifies activation | Complete the one-time wiring in [Agent Configuration](#agent-configuration) |

## Supported Platforms

CI runs the full gate on every push and pull request:

| Runner | Go versions |
|--------|-------------|
| `ubuntu-latest` | 1.26.6 and stable |
| `macos-latest` | 1.26.6 and stable |
| `windows-latest` | 1.26.6 and stable |

Each runner uses its native shell, and `go test -race` runs where the runner provides a C compiler (Linux and macOS). The same matrix gates contributions — see [`.github/workflows/ci.yml`](.github/workflows/ci.yml).

1.26.6 is the floor because `go.mod` pins `toolchain go1.26.6`.

## Development

```bash
go test -count=1 ./...
go vet ./...
go build -trimpath ./...
```

Contributions are welcome: open an issue at <https://github.com/spf13/sage/issues> or send a pull request. CI (`.github/workflows/ci.yml`) must be green, and it enforces `go mod tidy` and `go fmt ./...` by failing on any diff they produce.

- [CONTRIBUTING.md](CONTRIBUTING.md) — the required checks in order, the invariants a change must not regress and the tests that defend them, and the supported scope.
- `go test -count=1 ./e2e/...` drives the real CLI against a temporary `HOME`; it is part of CI on every platform.
- [SECURITY.md](SECURITY.md) — how to report a vulnerability privately, and what is in scope. Please do not open a public issue for one.

## Agent Configuration

sage places files; this is the step that makes a tool read them. Once per tool, per machine:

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

**Gemini / Antigravity** — no wiring needed, global or project-local: Gemini CLI reads `~/.agents/skills/` as an alias of `~/.gemini/config/skills/` and `.agents/skills/` as an alias of `.gemini/config/skills/`, and sage additionally mirrors global skill installs to `~/.gemini/config/skills/<name>/SKILL.md`.

None of these steps are verified by sage — if a tool changes how it discovers resources, update the wiring yourself.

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
