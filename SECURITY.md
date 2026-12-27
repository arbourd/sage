# Security policy

sage installs third-party instructions and executable helpers from arbitrary git
repositories into a directory in your home folder, and it removes and replaces
files there. A defect in how it resolves a destination, or in how it activates a
change, is not a cosmetic bug — the blast radius is your home directory. Reports
are welcome and are handled privately.

## Reporting a vulnerability

**Use GitHub Security Advisories.** Open a private advisory at:

<https://github.com/spf13/sage/security/advisories/new>

That channel is private between you and the maintainer, and it is the preferred
route: it keeps the discussion, the fix, and the eventual credit in one place,
and it can issue a CVE if the report warrants one.

Please do **not** open a public issue, pull request, or discussion for a
vulnerability, and do not test against repositories or machines you do not own.

### What to include

- The version, commit, and build date from `sage version`, plus your OS and architecture.
- The exact command you ran, and the repository or directory you pointed it at.
- What you expected on disk and what actually ended up there.
- If you can, the smallest reproduction: a scratch `--agents-dir` in a temporary
  directory is usually enough, and keeps your real agents directory out of it.
- Whether the issue is already public anywhere.

## Supported versions and fix policy

sage is pre-1.0. Security fixes land on the default branch and are released in
the newest tagged version. **Only the latest release line receives fixes.**
Earlier releases are not patched; the remedy for a vulnerability in an older
version is to upgrade, and the release notes will say so when that is the case.

`sage` is distributed as source (`go install github.com/spf13/sage@vX.Y.Z`) and
as signed-off archives per release. Version tags are never moved and never
deleted: if a release turns out to be bad, it is retracted and a new version is
published, so a version you pinned always means the same bytes.

## Threat model

### Assets protected

- **User home directory outside managed roots.** Arbitrary files outside
  `<agents-dir>` and explicitly documented harness mirror targets must never be
  read, modified, overwritten, or deleted.
- **User-authored harness files.** Hand-written commands, rules, skills, and
  existing directories in `~/.claude`, `~/.codex`, `~/.gemini`, `~/.omp`, and
  `~/.config/opencode` must never be silently clobbered.
- **Credentials and tokens.** GitHub tokens (`GITHUB_TOKEN`, `GH_TOKEN`,
  `gh auth token`), URL credentials, and host-local provider API keys in
  `models.yml` or MCP configs must never leak into stdout, stderr, error
  messages, JSON reports, or `sage.yaml`.

### Trust boundaries

| Boundary | Trust assumption | Enforcement |
|---|---|---|
| Remote git repositories (`sage add`, `sage sync`, `sage import`) | **Untrusted.** May contain symlinks, special files, path-traversal names, malformed YAML, oversized files, or hostile git hooks/filters. | System `git` CLI preferred for blobless sparse partial clones (falling back to in-process `go-git`) with `-c core.hooksPath=/dev/null`, `-c core.autocrlf=false`, `-c core.eol=lf`, `-c core.fsmonitor=false`, `-c submodule.recurse=false`, `GIT_LFS_SKIP_SMUDGE=1`, and inherited `GIT_DIR`/`GIT_WORK_TREE`/`GIT_INDEX_FILE`/`GIT_COMMON_DIR` stripped; `Lstat` refusal of symlinks and special files; portable name validation + `securejoin`; `O_NOFOLLOW` on Unix writes; group/world write bits stripped (`&^ 0o022`); bounded manifest reads. |
| Skill frontmatter & rule markdown (`SKILL.md`, `rules/*.md`) | **Untrusted.** May contain malformed YAML, multi-line scalars, or oversized inputs. | Strict YAML node inspection, 2 MiB size cap on `SKILL.md`, 10 MiB cap on config/rule files, fuzz-tested parsers. |
| Harness mirror manifests (`.sage-commands.json`, `.sage-rules.json`, `.sage-profile-links`) and env vars (`SAGE_HOSTNAME`, `SAGE_GEMINI_PLUGIN`) | **Untrusted for path safety.** May be tampered with or misconfigured. | Every filename and identifier validated through `validateResourceName` and ancestor-symlink checks before read, write, or delete; host-local secret configs (`models.yml`, `mcp.json`, `mcp_config.json`) always written with mode `0600` (tightening any pre-existing wider mode). |
| Local operator & `<agents-dir>/sage.yaml` | **Trusted operator intent**, validated fail-closed. | Strict YAML decoding (`KnownFields(true)`), single-document enforcement, schema version check, profile detection rules confined to the target repo root, atomic `fileflow` writes. |

### No code execution on sync

`sage add`, `sage sync`, `sage validate`, `sage list`, `sage show`, and `sage export`
never execute scripts, hooks, or binaries found inside any cloned or local
resource. Normal sync uses the system `git` CLI (for sparse partial clones when
git >= 2.27 is installed) with hooks disabled (`core.hooksPath=/dev/null`),
fsmonitor and recursive submodules disabled, `GIT_LFS_SKIP_SMUDGE=1`, and
inherited repo-targeting variables stripped, falling back to `go-git` in-process;
note that operator-defined clean/smudge filters in the user's own git config are
not disabled by `GIT_LFS_SKIP_SMUDGE=1`. External commands are invoked only in
narrow, explicit paths: `gh auth token` (fixed arguments for GitHub HTTPS auth),
`git rev-parse --git-common-dir` (only on `sage profile init-hook`), and the
user's configured editor or OS file-browser reveal command (only when the user
explicitly passes `sage show --open`). On Windows, directory junctions are
created directly via Win32 `DeviceIoControl(FSCTL_SET_REPARSE_POINT)` without a
shell.

### Residual risks (by design)

- Prompt injection or malicious instructions inside a skill/agent markdown file
  are interpreted by the user's AI tool, not by `sage`.
- Helper scripts or binaries shipped inside a skill execute if the user or AI
  agent later runs them.
- Unpinned remote resources follow their upstream default branch on `sage sync`;
  pin a tag or commit SHA with `--ref` or `@<ref>` when immutability is required.

## In scope

Report anything that breaks one of these promises. Each entry names the code
that makes the promise and the regression test that already covers it, so you
can see what is known before you write up something new.

**Path escape outside the managed agents root.** A resource name, a resource
path inside a repository, or a destination that resolves outside the kind root
it belongs to — including via `..`, path separators, absolute paths, symlinked
or junction ancestors, or trailing dots and spaces.
Code: `cmd/name.go` (`validateResourceName`, `containedResourceDestination`),
`cmd/clone.go` (path-component checks before `securejoin.SecureJoin`).
Tests: `TestContainedResourceDestination`,
`TestContainedResourceDestinationRejectsSymlinkAncestor`,
`TestContainedResourceDestinationRejectsJunctionAncestor`, `TestEscapesRel`,
`TestAddFlagRejectsUnsafeNames`, `TestRemovalRejectsSymlinkAncestorAndPreservesTarget`,
`TestSyncMirrorFailsOnAncestorSymlink`, `TestSyncResourceFromDirDoesNotFollowSymlinkLeaf`.

**Credential disclosure in output, errors, or files.** A token or a password
from a URL or the environment reaching stdout, stderr, an error message, the
manifest, or a fixture. This includes credentials carried inside an error
returned by the git transport.
Code: `cmd/clone.go` (`hasCredentials`, `redactURL`, `redactError`, `formatCloneError`).
Tests: `TestRejectCredentialBearingURL`, `TestRedactURL`, `TestRedactCredURLs`,
`TestRedactError`, `TestFormatCloneError`, `TestListRedactsCredentials`,
`TestHasCredentialsIgnoresNonSecretAtSigns`.

**Arbitrary file write or removal.** Writing outside the destination it claimed,
removing something it does not own, or destroying a working install when an
update fails partway — including a failure between backup and rename, and
including recovery of paths abandoned by an interrupted run.
Code: `cmd/clone.go` (`syncResourceFromDir`, `rollbackAll`, `commitAll`,
`recoverAbandonedInRoots`), `cmd/config.go` (`Save`).
Tests: `TestTransactionalUpdate_FailedCopySurvivesPreviousResource`,
`TestTransactionalUpdate_FailedSwapSurvivesPreviousResource`,
`TestTransactionalUpdate_RollbackOnManifestSaveFailure`,
`TestTransactionalUpdate_InterruptedActivationRecoveredOnNextRun`,
`TestTransactionalUpdate_AbandonedBackupAndStagingCleanedOnNextRun`,
`TestTransactionalUpdate_MultiRootFailureRestoresEarlierRoot`,
`TestConflictPolicy_SymlinkRestoredOnRollback`,
`TestConflictPolicy_SyncLocalResourceRefusesRealDirectory`,
`TestSaveAtomic_FailedWriteLeavesPreviousManifestUntouched`,
`TestSkillsRemoveLeavesUnmanagedRealDirectoryInPlace`.

**Malicious repository content.** A repository that ships symlinks, hard links,
FIFOs, sockets, devices, or other special files, or whose resource path
traverses a symlink, and thereby influences where content is written or what it
points at. sage never follows a link it installs from a remote, and refuses
special files outright.
Code: `cmd/clone.go` (`specialFileType`, remote symlink refusal, `Lstat`-based
checks before use).
Tests: `TestSyncResourceRejectsRemoteSymlinks`, `TestSpecialFileRejected_Socket`,
`TestSpecialFileRejected_FIFO`, `TestSyncResourcePreservesExecutableBit`.

**Symlink and reparse-point TOCTOU.** A check that a path is a real directory
being invalidated before the write, or a managed-root ancestor being a symlink
or junction so that a validated name still lands somewhere else.
Tests: `TestContainedResourceDestinationRejectsSymlinkAncestor`,
`TestContainedResourceDestinationRejectsJunctionAncestor`,
`TestSyncMirrorFailsOnAncestorSymlink`, `TestSyncResourceFromDirDoesNotFollowSymlinkLeaf`.

**Hostile manifest input.** Frontmatter or `sage.yaml` content that causes
code execution, reads or writes outside the tree, unbounded resource
consumption, or a parse that changes the meaning of another field. Unknown
fields and unsupported `schema_version` values are refused before any mutation.
Code: `cmd/config.go` (`LoadConfig`), `cmd/skill_manifest.go`.
Tests: `TestUnknownFieldsRejectedActionableErrorAndNoMutation`,
`TestUnsupportedSchemaVersionRejectsBeforeMutation`,
`TestMultipleYAMLDocumentsRejected`, `TestMalformedTrailingContentRejected`,
`TestParseSkillManifestNameRejectsBlockScalar`,
`TestParseSkillManifestNameRejectsMultiLinePlainScalar`.

**Drift or ownership bypass.** A repeated run changing an install it should
leave alone, an install being replaced by something already present, or two
resources resolving to the same portable name so that one silently overwrites
the other. Collisions are rejected before anything is written.
Code: `cmd/name.go` (`CanonicalResourceNameCollision`).
Tests: `TestBatchCollisionRejectsBeforeEitherIsWritten`,
`TestAddRejectsNameAlreadyTakenByAnotherKind`,
`TestSyncLocalRescanCollidingEntriesRejectedBeforeMutation`,
`TestSameNameDifferentSourceRejected`, `TestTwoNamesSanitizeOrCaseFoldRejected`,
`TestSyncDeterministicConvergence`.

## Out of scope

These are known, deliberate properties rather than defects. A report about one
of them will be closed with a pointer here.

- **The content of a skill, agent, task, memory, or command is untrusted by
  design.** sage places files; it never executes them, and it does not review,
  sandbox, or vet what a resource says. Instructions telling your agent to do
  something harmful are the resource's author's doing, and the README says so
  before you install anything.
- **Consumers are not verified.** Whether a tool reads, discovers, or obeys an
  installed resource is outside anything sage does.
- **Anything a resource ships that you choose to run** — helper scripts,
  binaries, hooks — runs because you or your agent ran it, not because sage did.
- **`sage sync` following a mutable ref.** Re-fetching the default branch unless
  you pinned `--ref` is documented behavior, and the README calls out that
  installed bytes can change with nothing to review.
- **The Gemini mirror writing outside the agents directory.** It is documented:
  when the agents directory resolves to `~/.agents`, skills are also installed
  under `~/.gemini/config/skills/`. Any other directory is not mirrored.
- **Local paths in the manifest.** `sage.yaml` records the absolute path of a
  local source. That is provenance, not a secret, and it is by design.
- **Vulnerabilities in dependencies.** Report those upstream. If sage's own use
  of a dependency makes the issue reachable, that is in scope here.
- **Missing hardening with no reachable path.** Reports are judged on
  reachability; a theoretical issue with no way to trigger it will be recorded
  as such rather than fixed.

## What to expect from us

This is a small pre-1.0 project. These are the windows we can hold to, and no
more is promised:

| Stage | Window |
|---|---|
| Acknowledgement that the report was received | 7 days |
| Initial assessment: in scope or not, and how severe | 14 days |
| Fix or a stated mitigation plan | best effort, no fixed date |

Timelines are best effort and depend on severity and reachability. A report that
includes a reproduction gets an assessment much faster than one that does not.
If a fix needs a release, you will be told which version carries it; if you want
credit in the advisory, say so in the report.
