# sage (`spf13/sage`) — Agent Instructions

`sage` (`github.com/spf13/sage`) is the Go CLI synchronization engine for the `.agents` protocol and multi-harness agent environments.

## Architecture & Key Files

- `cmd/`: Cobra CLI entrypoints (`add`, `sync`, `list`, `remove`, `skills`, `agents`, `tasks`, `memories`).
- `sync.go` & `host_sync.go`: Core `sage sync` — fetches remote git sources and portable `~/code/...` local paths from `~/.agents/sage.yaml`, installs to `~/.agents/skills/` (+ `~/.gemini/config/skills/` mirror), and syncs host harnesses.
- Always follow the `go`, `cobra-viper`, and `cli-style` skills when modifying `sage`. Enforce the `go.mod` floor.

## Agent & Skill Ecosystem Integration (`dotagents` + `sage`)

### Architecture Map

- **`~/code/<repo>`**: Canonical source repositories for the author's skills.
- **`~/.agents` (`github.com/spf13/dotagents`)**: Canonical multi-harness configuration repository (`sage.yaml`, `AGENTS.md`, `agents/`, `omp/`, `claude/`, `mcp/`).
- **`~/code/sage` (`github.com/spf13/sage`)**: CLI sync engine (`sage sync`) that links `~/code/<repo>/<skill>` into `~/.agents/skills/`, `~/.gemini/config/skills/`, and `~/.omp/agent/skills/`, and propagates `AGENTS.md` (`RULES.md`, `GEMINI.md`, `CLAUDE.md`), `agents/`, `omp/`, `claude/`, and `mcp/` across all harnesses.

### Sync & Reload Protocol on Every Update

1. **Updating `sage` itself (`~/code/sage`)**: run `go test ./... && go install .` locally and verify `sage sync`, then commit and push. Other machines pick it up with `git pull --ff-only && go install . && sage sync`.
2. **Editing a skill (`SKILL.md`) in one of the skill repositories**: skills are symlinked (`~/.agents/skills/<name> -> ~/code/<repo>/<name>`), so edits are live immediately on the current machine. Commit and push, then pull on the other machines with `git -C ~/code/<repo> pull --ff-only`.
3. **Adding, renaming, or removing a skill**: run `sage sync` locally (auto-discovers new skills in `~/code/<repo>` and records portable `local_path: ~/code/<repo>` in `~/.agents/sage.yaml`), then commit and push both the skill repo and `~/.agents`.
