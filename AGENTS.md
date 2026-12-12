# sage (`spf13/sage`) — Agent Instructions

`sage` (`github.com/spf13/sage`) is a single-binary Go CLI that installs and synchronizes shared AI agent resources (skills, agents, tasks, memories, and commands) across coding environments using the `.agents` directory convention (`~/.agents` or project-local `./.agents`).

## Architecture & Key Files

- `main.go`: Minimal entry point delegating to `cmd`.
- `cmd/`: Cobra CLI entrypoints and core sync machinery:
  - `root.go`, `add.go`, `sync.go`, `sync_preview.go`, `list.go`, `show.go`, `export.go`, `import.go`, `validate.go`, `version.go`: Top-level commands.
  - `kind.go`, `skills.go`, `agents.go`, `tasks.go`, `memories.go`: Per-kind subcommands (`add`, `list`, `remove`).
  - `profile.go`, `profile_resolve.go`: Two-tier catalog and profile-scoped activation (`sage profile`).
  - `clone.go`, `install.go`, `discover.go`, `security.go`, `name.go`, `config.go`, `skill_manifest.go`, `localpath.go`: Git fetching, transactional activation, discovery, URL redaction, portable naming, manifest I/O, and portable local paths.
  - `host_sync.go`, `claude_and_rules_sync.go`: Host harness mirroring (Gemini/Antigravity, Claude Code, Codex, OMP, OpenCode).
- `e2e/`: Black-box CLI end-to-end tests running the compiled binary against a temporary `HOME`.
- `hack/verify-checksums/`: Cross-platform release checksum verifier.

## Development Rules

- **Go floor**: Respect `go.mod` (`go 1.26.0`, `toolchain go1.26.6`).
- **Test isolation**: All tests MUST use `t.TempDir()` and never mutate the developer's real `~/.agents` or host tool directories.
- **Required verification before commit**:
  ```bash
  gofmt -l .
  go vet ./...
  golangci-lint run ./...
  go test -race -count=1 ./...
  ```
- **Invariants**: See [CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md) — never regress destination containment, transactional rollback, credential redaction, preview read-only guarantees, or help-text honesty.
