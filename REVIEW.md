# Review guidelines: sage

`sage` is Steve Francia's Go CLI (floor `go 1.26.0`, cobra/viper) that syncs skills, agents, commands and memories from git remotes and local `~/code/...` paths into `~/.agents/skills/`, `~/.gemini/config/skills/` and `~/.omp/agent/skills/`, replacing files in the user's home directory. `cmd/` holds the CLI, `internal/` the engine, `e2e/` the black-box tests.

## Flag (medium or higher)

- Destination resolution and replacement: a path that can escape the agents directory, a symlink that is followed, overwritten or reported as "live" instead of drift (job 1238), or any remove/replace flow that can delete user files outside the managed manifest. `SECURITY.md` sets the blast radius as the home directory; treat it as the repo's security contract.
- Manifest-diff invariants: a sync/remove path that reclassifies already-tracked resources or touches resources outside the selection. `sage sync <selector>` must leave unselected tracked siblings in a container directory tracked (jobs 1250, 1247).
- Preview honesty: `--preview` / `--json` must not mutate disk or `~/.agents/sage.yaml`, must not print linking/progress output for work they skip, and must report the same plan a real run would execute (job 1239).
- Credential redaction: any new output path that prints a manifest source URL must go through `redactURL` / `redactCredURLs` (`cmd/security.go`, covered by `cmd/clone_test.go`); a table path redacts but its `--json` twin does not is the recurring miss (job 1242, `sage list --json`).
- Argument parsing order: sugar/validation that runs after a dispatch decision (`@ref` on a local path bypassing `parseRepoArg`, job 1244), or flags whose documented semantics differ between `sage <cmd>` and `sage skills <cmd>`.
- Kata tickets: if the commit references `kata#<id>`, check the diff against that issue's acceptance criteria and report the gap.

## Don't flag

- Hardening for inputs the CLI cannot produce: hostile manifest URLs, round-trip loss for hand-edited YAML, TOCTOU between two operations in one process.
- Speculative performance or refactors ("consider extracting", "could use a single walk"), and error-message wording that no test asserts.
- Style, naming, comment/doc prose, and anything gofmt/linters already enforce; formatting-only "avoid the literal `--preview` token" churn has been re-reviewed twice as noise (jobs 1248, 1249).
- Windows-only behavior unless a `_windows`/`_unix` test pair or e2e case exercises it.

## Severity

- high: reachable bug, regression, data loss, security hole, or a contract/acceptance-criteria gap.
- medium: real defect with limited reach, or a missing test for new non-trivial logic.
- low: everything else (not reported; review_min_severity is medium).
