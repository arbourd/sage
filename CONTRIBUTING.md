# Contributing to sage

Thanks for considering a change. This document is everything you need to build,
test, and scope a contribution — you should not have to read the source or the
CI configuration to find out what is required.

## What sage is, and what it is not

sage **installs and synchronizes files**: it fetches skills, agents, tasks,
memories, and commands from git repositories or local directories into one
agents directory, records where each one came from, and keeps it in step with
its source.

sage does **not** verify that any tool discovers, activates, or consumes what it
installs, and it never executes the content it installs. A change that implies
otherwise — in code, help text, or documentation — is a regression. Keep every
claim traceable to a test, to CI, or to the `.agents` protocol specification.

## Repository layout

| Path | What lives there |
|---|---|
| `main.go` | entry point; wires signal-aware context, calls `cmd.NewRootCmd()`, and maps errors to semantic exit codes |
| `cmd/` | one file per command group plus the shared machinery |
| `cmd/clone.go` | fetching, path containment, transactional activation, credential redaction |
| `cmd/name.go` | portable resource-name validation and destination resolution |
| `cmd/skill_manifest.go` | skill frontmatter parsing and the installed-copy repair |
| `cmd/config.go` | the `sage.yaml` manifest |
| `cmd/*_test.go` | unit and integration tests, in the same package as the code |
| `e2e/` | the end-to-end CLI cycle: builds the binary and drives it against a temporary HOME |
| `docs/design/` | design notes for behavior that has already shipped |
| `.github/workflows/` | `ci.yml` (the required checks) and `release.yml` (tag-driven archives) |

## Build and test

Requires **Go 1.26.6 or newer** (`go.mod` pins `toolchain go1.26.6`).

```bash
go build -trimpath ./...
go vet ./...
go test -count=1 ./...
go test -count=1 ./e2e/...
go run golang.org/x/vuln/cmd/govulncheck@v1.8.0 ./...
```

## The required checks

CI runs these steps in this order on `ubuntu-latest`, `macos-latest`, and
`windows-latest`, at Go `1.26.6` and at `stable`. Every step uses the runner's
native shell, and any nonzero exit fails the job:

```bash
go mod tidy
go fmt ./...
git diff --exit-code
go vet ./...
go test -count=1 ./e2e/...
go test -count=1 ./...
go test -race -count=1 ./...    # Linux and macOS only: -race needs a C compiler
go build -trimpath ./...
go run golang.org/x/vuln/cmd/govulncheck@v1.8.0 ./...
```

Run them in that order locally and you have reproduced CI exactly. Two notes:

- `go mod tidy` and `go fmt ./...` run **before** `git diff --exit-code`, so
  module or formatting drift fails the job on every OS without shell-specific
  output tests — which is also why you must run all three.
- `go test ./e2e/...` is a named step *and* part of `go test ./...`;
  the e2e tests build the real binary and drive it against a temporary `HOME`,
  so they never touch your own `~/.agents` or `~/.gemini`.

## Formatting

`gofmt` is the only formatter, applied through `go fmt ./...`. The tree is
`gofmt`-clean and CI fails on any diff the command produces. `.gitattributes`
normalizes line endings to LF in the repository and gives `*.bat`/`*.cmd` CRLF.

## Invariants that must not regress

These are the promises sage makes about the user's machine. Read the test before
changing the code it defends; if your change requires different behavior, the
test should fail first, and the change should say why.

### 1. A resource destination never escapes the managed root

Names are validated as portable before use, and destinations are resolved with
`securejoin` under the expected kind root, with symlink and reparse-point
components rejected first.

- Code: `cmd/name.go` (`validateResourceName`, `containedResourceDestination`), `cmd/clone.go` (path-component checks before `securejoin.SecureJoin`).
- Tests: `TestContainedResourceDestination`, `TestContainedResourceDestinationRejectsSymlinkAncestor`, `TestContainedResourceDestinationRejectsJunctionAncestor`, `TestEscapesRel`, `TestAddFlagRejectsUnsafeNames`, `TestRemovalRejectsSymlinkAncestorAndPreservesTarget` (`cmd/name_test.go`); `TestSyncMirrorFailsOnAncestorSymlink` (`cmd/sync_test.go`); `TestSyncResourceFromDirDoesNotFollowSymlinkLeaf` (`cmd/clone_test.go`).

### 2. Activation is staged and transactional; a failed update never destroys the working install

An update is staged beside its destination, the previous version is backed up,
the swap is a rename, and a failure at any point restores what was there. Paths
left behind by an interrupted run are reconciled on the next command.

- Code: `cmd/clone.go` (`syncResourceFromDir`, `rollbackAll`, `commitAll`, `recoverAbandonedInRoots`), `cmd/config.go` (`Save`).
- Tests: `TestTransactionalUpdate_FailedCopySurvivesPreviousResource`, `TestTransactionalUpdate_FailedSwapSurvivesPreviousResource`, `TestTransactionalUpdate_RollbackOnManifestSaveFailure`, `TestTransactionalUpdate_InterruptedActivationRecoveredOnNextRun`, `TestTransactionalUpdate_AbandonedBackupAndStagingCleanedOnNextRun`, `TestTransactionalUpdate_MultiRootFailureRestoresEarlierRoot`, `TestConflictPolicy_SymlinkRestoredOnRollback`, `TestConflictPolicy_ExistingDirectoryUpdatedTransactionally`, `TestConflictPolicy_SyncLocalResourceRefusesRealDirectory` (`cmd/clone_test.go`); `TestSaveAtomic_FailedWriteLeavesPreviousManifestUntouched` (`cmd/config_test.go`); `TestStagedRepairFailureSurvivesPreviousInstall`, `TestSyncResourceFromDirKeepsExistingSkillWhenRepairFails` (`cmd/skill_manifest_test.go`).

### 3. Credentials never appear in output, errors, or fixtures

URLs carrying credentials are refused, and any URL or error that reaches a
message is redacted first. Errors from the transport are formatted through the
same path, so a token cannot ride out inside an error string.

- Code: `cmd/clone.go` (`hasCredentials`, `redactURL`, `redactError`, `formatCloneError`).
- Tests: `TestRejectCredentialBearingURL`, `TestRedactURL`, `TestRedactCredURLs`, `TestRedactError`, `TestFormatCloneError`, `TestListRedactsCredentials`, `TestHasCredentialsIgnoresNonSecretAtSigns` (`cmd/clone_test.go`).

### 4. An unusable skill manifest `name:` is repaired in the installed copy only

When a skill's own `SKILL.md` declares a name its consumer cannot load, the
installed copy is mirrored (never symlinked) with the name rewritten to its
portable form, the repair is announced, and the user's source tree is left
byte-identical. Repairs are deterministic, so repeated `sync` runs converge.

- Code: `cmd/skill_manifest.go`, `cmd/clone.go` (`syncLocalResource`).
- Tests: `TestSyncResourceFromDirRepairsInvalidSkillManifestName`, `TestRewriteSkillManifestName`, `TestSyncLocalResourceMirrorsAndRepairsInvalidSkill`, `TestSyncLocalResourceUsesMirrorForInvalidSkillManifestName`, `TestSyncLocalResourceKeepsValidSkillSymlink`, `TestSyncLocalResourceConvertsSageManagedMirroredSkillInstallBackToSymlink`, `TestSyncLocalResourceDoesNotReplaceUnrelatedRealSkillDirectory`, `TestSyncDeterministicConvergence` (`cmd/skill_manifest_test.go`); `TestInvalidManifestNameIsRepairedInTheInstalledCopyWithTheSourceIntact` (`e2e/e2e_test.go`).

### 5. A rejected command mutates nothing

Name collisions — duplicates and case-fold or sanitization collisions, within a
batch or against what is already installed — are detected **before** any write,
and an unrecognized manifest field or unsupported `schema_version` fails the
load without touching the tree.

- Code: `cmd/name.go` (`CanonicalResourceNameCollision`), `cmd/config.go` (`LoadConfig`).
- Tests: `TestBatchCollisionRejectsBeforeEitherIsWritten`, `TestAddRejectsNameAlreadyTakenByAnotherKind`, `TestSyncLocalRescanCollidingEntriesRejectedBeforeMutation`, `TestSameNameDifferentSourceRejected`, `TestReaddIdenticalResourceSucceeds` (`cmd/collision_test.go`); `TestTwoNamesSanitizeOrCaseFoldRejected`, `TestInvalidManifestEntriesFailWithoutMutatingFiles` (`cmd/name_test.go`); `TestUnknownFieldsRejectedActionableErrorAndNoMutation`, `TestUnsupportedSchemaVersionRejectsBeforeMutation` (`cmd/config_test.go`); `TestNamesCollidingWithinOneBatchMutateNothing`, `TestCollidingNameMutatesNothing`, `TestRejectedNameMutatesNothing` (`e2e/e2e_test.go`).

### 6. Help text describes only capabilities that exist

A command's help may not advertise something sage cannot do; the tests fail the
build if the text drifts.

- Tests: `TestUnimplementedClaims`, `TestHelpTextAdvertisesNoUnimplementedCapability`, `TestRootLongDescribesInstalledResourceTypes`, `TestRemovalHintsNameRealCommands` (`cmd/root_test.go`).

## Supported scope

Scope a pull request against this list — anything outside it is a design
discussion first, not a patch:

- **Resource types**: skills, agents, tasks, memories (the four types the
  `.agents` protocol defines) and `commands`.
- **Sources**: local directories, and remote git repositories fetched
  anonymously over HTTPS. Public GitHub URLs are the documented, supported
  form; the e2e suite exercises a local `file://` repository so it needs no
  network.
- **Platforms**: Windows, macOS, and Linux, on the CI matrix above.
- **Go**: 1.26.6 or newer.

Explicitly out of scope for `v0.1.0`, and not to be added opportunistically:
MCP configuration, protocol layer merging (`~/.agents` merged with
`./.agents`), Homebrew/Scoop/Debian/RPM packaging, signing or provenance
attestation, and promotion. Harness targeting and environment portability
belong to a separate epic.

## Developer Certificate of Origin

This project uses the [Developer Certificate of Origin](https://developercertificate.org/)
instead of a contributor license agreement. Sign off every commit:

```bash
git commit -s
```

which appends `Signed-off-by: Your Name <you@example.com>` to the message,
certifying that you wrote the contribution or otherwise have the right to
submit it under the project's MPL-2.0 license. There is no CLA: nothing here needs
the copyright assignment a CLA exists to obtain.

## Pull requests

- One logical change per pull request. Split unrelated fixes.
- CI must be green. Run the full required-check list above before you push.
- Adding a feature means adding the test that fails without it. Removing or
  weakening one of the invariants above means changing the code and the test
  together, and saying why in the pull request.
- Keep the public tree honest: if a change makes a README, help text, or
  `docs/` statement untrue, fix that statement in the same pull request.
- Security reports do **not** belong in a pull request or a public issue — see
  [SECURITY.md](SECURITY.md).

Bug reports and feature proposals go to <https://github.com/spf13/sage/issues>;
the templates ask for what is needed to act on them.
