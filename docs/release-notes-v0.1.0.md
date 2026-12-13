# sage v0.1.0

The first tagged release. sage installs and synchronizes shared AI agent
resources — skills, agents, tasks, memories, and commands — from git
repositories or local directories into one agents directory, records where each
came from, and keeps it in step with its source.

This text is written and reviewed before the tag is cut, so the tag carries
notes a person wrote rather than notes a tool generated.

## What sage does not do

Read this before installing anything from someone else's repository.

- **sage installs and synchronizes files. It does not verify that any tool
  discovers, activates, or consumes what it installs.** Wiring a tool to read
  the agents directory is a one-time step you perform yourself.
- **You are installing someone else's instructions into your home directory.**
  Skills, agents, and tasks are instructions your AI tool will follow. `sage
  add` does not review, sandbox, or vet them.
- **Resources may contain executable content.** sage copies or links the files a
  resource contains; it never runs them. Anything a resource ships — helper
  scripts, hooks, binaries — runs only if you or your agent choose to run it,
  and its behavior is your responsibility.
- **`sage sync` follows mutable refs silently.** Unless you pinned `--ref`,
  every sync re-fetches the source's default branch, so the bytes of an
  installed resource can change between syncs with nothing to review. Read the
  source before you trust it, and pin a tag or commit when you care.
- **sage writes outside the agents directory in exactly one case.** Skill
  installs are mirrored to `~/.gemini/config/skills/` when the agents directory
  resolves to `~/.agents`. Point `--agents-dir` or `--local` anywhere else and
  nothing outside that directory is written.
- **A skill whose manifest `name:` is unusable is repaired in the installed
  copy**, and such a local skill is installed as a mirrored copy rather than a
  live symlink. The source tree is never modified.

## Install

With a Go toolchain (1.26.6 or newer):

```bash
go install github.com/spf13/sage@v0.1.0
sage version
```

Without one, download the archive for your platform from the release page and
verify it against the published `checksums.txt` before running it:

```bash
go run github.com/spf13/sage/hack/verify-checksums@v0.1.0 .
```

Archives are published for Linux, macOS, and Windows on AMD64 and ARM64,
stamped with the version, commit, and commit date so `sage version` reports
what you are running. Tags are never moved and never deleted: if a release turns
out to be bad it will be retracted and a new version published, so a pinned
version always means the same bytes.

## Supported

- **Resource types:** skills, agents, tasks, memories — the four the `.agents`
  protocol defines — plus `commands`.
- **Sources:** local directories, and remote git repositories fetched
  anonymously over HTTPS (public GitHub URLs are the documented form).
- **Platforms:** Windows, macOS, and Linux, at Go 1.26.6 and the current stable
  release. CI runs the full gate on all three.
- **Safety properties**, each covered by a test: destinations never escape the
  managed root; activation is staged and transactional, so a failed update
  never destroys the working install; credentials never appear in output, errors,
  or fixtures; a rejected command mutates nothing.

## Not in this release

Stated so the limits are visible rather than implied: no MCP configuration, no
protocol layer merging (`~/.agents` merged with `./.agents`), no lock files or
resolved-commit provenance, no `update`/`discover`/`doctor` commands, no
Homebrew/Scoop/Debian/RPM packaging, and no signing or provenance attestation.
Compatibility across consumer tools is not claimed and not tested. Harness
targeting and environment portability are a separate, later piece of work.

## Behavior changes

This is the first tagged release, so there is no previous version to upgrade
from — but `go install …@latest` resolves to the default branch, so anyone who
installed that way has already been running these changes with no notice. The
full migration guide, with the error text you would see and the remedy for each,
is in [upgrading.md](upgrading.md). In brief:

- `sage.yaml` now carries `schema_version: 1`; a manifest without the key is
  read as legacy input and the key is added on the next save. An explicit
  unsupported version is refused.
- **Unknown manifest fields are rejected instead of silently discarded.** A
  hand-edited manifest with an extra or misspelled key now fails to load, with
  the field and line named. This is the change most likely to affect someone;
  `upgrading.md` gives the recovery path.
- Resource names must equal their portable form; separators, `:`, control
  characters, edge whitespace, and reserved device names are refused rather than
  silently rewritten.
- Duplicate and case-fold-colliding resource names are refused before any
  mutation, instead of one silently replacing the other.
- A skill whose manifest `name:` is unusable is repaired in the installed copy,
  which is then a mirrored directory rather than a symlink, and the repair is
  announced.
- A failed update rolls back instead of destroying the previous install, and
  paths abandoned by an interrupted run are reconciled on the next command.

## Protocol position

No protocol-level behavior changed in this release. What changed is that the
relationship to the [`.agents` protocol](https://dotagentsprotocol.com) is now
documented precisely — a draft specification, of which sage implements the
resource markers and deliberately diverges elsewhere (YAML rather than
`config.json`, no layer merging, no `mcp.json`, no `agents.md`). The README
carries the full table, so no conformance is implied that does not exist.

The manifest format itself is sage's own (`sage.yaml`), not the protocol's
`config.json`, and `schema_version` describes that format.

## Security fixes

All three were found by the security review of this change set and fixed
**before** the first tag, so no released version is affected:

- A `--path` containing `..` escaped the cloned repository for the purposes of
  the existence check and directory listing that ran before the install was
  refused. Containment is now checked at first use (`52ka`).
- Recovery of abandoned transaction paths deleted `<agents-dir>/skills.sage-backup`
  when a kind directory contained an entry named exactly `.sage-backup` (`0kff`).
- A credential supplied as a URL query parameter was neither refused nor
  redacted, so it was echoed in output and stored in the manifest. Such
  credentials are now refused and rendered as `REDACTED` (`cebp`).

Reporting a vulnerability is covered in [../SECURITY.md](../SECURITY.md).

## License

Mozilla Public License 2.0.
