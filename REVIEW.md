# Review guidelines: sage

`sage` is a Go CLI (`go 1.26.0`, Cobra/pflag) that installs and synchronizes skills, agents, tasks, memories, and commands from git remotes and local directories into `~/.agents` (or `./.agents`) and mirrors active resources to installed host harnesses. `cmd/` holds the CLI and sync engine; `e2e/` holds black-box tests.

## Flag (medium or higher)

- Destination resolution and replacement: any path that can escape the managed agents root or a host harness directory, a symlink that is followed, overwritten, or misclassified as "live" instead of drift, or any remove/replace flow that can delete user files outside the managed manifest. `SECURITY.md` sets the blast radius as the home directory; treat it as the repo's security contract.
- Manifest-diff invariants: any sync/remove path that reclassifies already-tracked resources or touches resources outside the selection. `sage sync <selector>` must leave unselected tracked siblings in a container directory tracked.
- Preview honesty: `--preview` / `--json` must not mutate disk or `sage.yaml`, must not print progress output on stdout under `--json`, and must report the same plan a real run would execute.
- Credential redaction: every output path that prints a manifest source URL (both human tables and `--json` views) must go through `redactURL` / `redactCredURLs` (`cmd/security.go`, covered by `cmd/clone_test.go`).
- Argument parsing order: sugar/validation that runs after a dispatch decision (`@ref` on a local path bypassing `parseRepoArg`), or flags whose documented semantics differ between `sage <cmd>` and `sage skills <cmd>`.

## Don't flag

- Speculative performance or refactors ("consider extracting") without benchmark evidence, and error-message wording that no test asserts.
- Style, naming, comment/doc prose, and anything `gofmt`/linters already enforce.
- Windows-only behavior unless a `_windows`/`_unix` test pair or e2e case exercises it.

## Severity

- high: reachable bug, regression, data loss, security hole, or a contract/acceptance-criteria gap.
- medium: real defect with limited reach, or a missing test for new non-trivial logic.
- low: everything else (not reported).
