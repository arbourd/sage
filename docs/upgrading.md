# Upgrading to v0.1.0

This is the migration guide for anyone moving onto `v0.1.0`, and the source the
release notes are drawn from.

Read this before you upgrade if you hand-edit `sage.yaml` or keep local skill
directories. Most of what changed makes sage refuse to do something it used to do
quietly; almost nothing changes where files end up.

**Why there is no notice period.** `go install github.com/spf13/sage@latest`
resolves to the default branch, so anyone who installed that way has already been
running these changes with no release boundary and nothing to read. `v0.1.0` is
the first tagged release, and it is the point from which upgrades have a version
to refer to.

## Who is affected

| If you… | You are affected by |
|---|---|
| Hand-edit `sage.yaml` and added your own keys | Unknown fields are now rejected — **the most likely breakage** (see below) |
| Carry a `sage.yaml` written before this version with no `schema_version` | Nothing breaks; the key is added the next time sage saves |
| Have resource names with a trailing space, a `:`, a path separator, or a reserved device name | The name is now rejected instead |
| Have two resources that differ only by case or sanitization | The install is now refused instead of one silently replacing the other |
| Own a skill whose `SKILL.md` frontmatter has an unusable `name:` | It now installs as a mirrored copy with the name repaired, instead of a live symlink |
| Ever hit an interrupted `sage add`/`sync` | Leftovers are now reconciled on the next command |
| Only use `sage add`, `sage list`, `sage sync`, and the per-type `remove` commands with valid names | Nothing changes |

## Behavior changes

### 1. `sage.yaml` carries `schema_version`, and an unversioned manifest is legacy input

**Before:** the manifest had no schema version. **Now:** sage writes
`schema_version: 1` as the first key.

A manifest with the key missing is still accepted — it is read as legacy version
1 and the key is added the next time sage saves, which is any `add` or `sync`.
Reading commands (`sage list`) do not rewrite the file. Verified: a manifest
without the key loads, `sage list` succeeds, and after the next `add` the file
starts with `schema_version: 1`.

`schema_version: 0` written explicitly is **not** treated as legacy — it is
refused, because an explicit number is a claim and zero is not a version this
code has ever written:

```
Error: unsupported schema_version 0 in <agents-dir>/sage.yaml (supported: 1)
```

Any other number is refused the same way: `unsupported schema_version 2 in
<agents-dir>/sage.yaml (supported: 1)`.

**What to do:** nothing, unless you set `schema_version` by hand to something
other than `1`. If you did, delete the key and let sage write it.

### 2. Unknown manifest fields are rejected instead of discarded

**Before:** an unrecognized key in `sage.yaml` was silently ignored. **Now:** the
manifest fails to load, and the command exits without touching anything.

```
Error: parsing <agents-dir>/sage.yaml: yaml: unmarshal errors:
  line 2: field not_a_field not found in type cmd.Config
```

This is the change most likely to affect you. It is deliberate: a misspelled key
used to mean your intent was dropped in silence, and a resource you believed you
had configured would never be installed.

**Recovery path, in order:**

1. Read the error. It names the offending field and the line number.
2. Back up the file: copy `<agents-dir>/sage.yaml` somewhere safe.
3. Delete the named key — the whole `key: value` line — and run `sage list`
   again. A field sage does not know is a typo or a leftover from a version that
   never wrote it; there is nothing to migrate it to.
4. If you meant to configure something sage supports, check the accepted shape
   in the README's "The Manifest" section. The recognized keys are
   `schema_version`, and `skills`, `agents`, `tasks`, `memories`, `commands`,
   each holding `name`, `repo`, `path`, `ref`, and `local_path`.

Nothing is written while a manifest is rejected, so a failed load never leaves
you with a half-migrated file: the original is exactly as you left it.

### 3. Resource names must equal their portable form

**Before:** a name was sanitized and the result used. **Now:** names are
validated, and a name that is not already in portable form is refused.

```
Error: invalid resource name "bad/name": contains path separators
Error: invalid resource name " CON ": leading or trailing whitespace not allowed
```

A name is rejected if it is empty, is `.` or `..`, contains a path separator or
`:`, contains control characters, begins or ends with whitespace, or is a
reserved device name such as `CON`.

**What to do:** rename the source directory, or pass an acceptable name
explicitly, for example `sage skills add ./my-skill --name my-skill`. Reserved
device names are refused rather than renamed, because renaming silently would
leave the installed name not matching what you asked for.

### 4. Duplicate and case-fold-colliding names are refused before anything is written

**Before:** a second resource could silently take the name of one already
installed. **Now:** the collision is detected before any mutation.

```
Error: resource name "OK" collides with existing "ok" (same portable name)
```

Collisions are also detected *within* a single batch — adding one directory that
holds a skill named `dup` and a memory named `dup` fails before either is
installed:

```
Error: memory "dup" and skill "dup" in batch sanitize or case-fold to the same portable name "dup"
```

Re-adding the *same* resource from the *same* source is not a collision; it is an
idempotent no-op. Reusing a name for a different source is.

**What to do:** give one of them a different name with `--name`, or remove the
resource you no longer want first.

### 5. An unusable skill manifest `name:` is repaired in the installed copy, which is then a copy rather than a link

**Before:** a `SKILL.md` whose frontmatter `name:` was unusable (for example
`name: bad/name`, or the `ckm:design` style names some published skills carry)
was installed as-is, and the consumer rejected it. **Now:** sage installs a
mirrored copy with the name rewritten to its portable form and tells you:

```
repaired skill manifest name "bad/name" -> "bad-name"
```

Two consequences worth knowing:

- **The install is a real directory, not a symlink.** A symlink cannot carry a
  modified file. A local skill that used to be live-linked becomes a copy for as
  long as its manifest needs repair, so edits in your source appear after the
  next `sage sync` rather than immediately. Once the manifest is valid, sync
  converts it back to a symlink.
- **Your source tree is never touched.** The repair happens in the installed
  copy only. Verified against the shipped binary: the source `SKILL.md` is
  byte-identical before and after, and its digest is unchanged.

**What to do:** if you want the live symlink back, fix the `name:` in your source
`SKILL.md` yourself — a name without a `:` or path separator — and run
`sage sync`.

### 6. A failed update rolls back instead of destroying the working install

**Before:** a failure partway through an update could leave the resource
installed in a broken or partial state. **Now:** updates are staged beside the
destination, the previous version is backed up, the swap is a rename, and a
failure restores what was there.

Verified against the shipped binary: with a remote skill installed from a
`file://` repository, moving the repository away makes `sage sync` fail —

```
  ✗ cloning file:///…/repo: repository not found
Error: 1 resource(s) failed to sync
```

— and the installed copy still contains its previous content, with no staging or
backup directories left behind.

A destination that is already a real directory sage does not own is refused
rather than replaced, and the refusal writes nothing at all — no manifest change,
no partial install:

```
Error: <agents-dir>/skills/ok already exists as a real file/directory.
To replace it with a local link, remove it first:
  sage skills remove ok
```

### 7. Abandoned staging paths are recovered on startup

**Before:** an interrupted `sage add` or `sync` could leave `.sage-stage` and
`.sage-backup` directories beside your resources forever. **Now:** the next
command reconciles them — a staging directory is removed, and a backup whose
destination is missing is restored to it. This happens silently on success and
warns rather than failing if it cannot:

```
warning: recovering abandoned resource updates: <reason>
```

You do not need to clean up by hand. If you see that warning, a leftover path
could not be reconciled; inspect the directory it names.

## Upgrading from any earlier state

There is no in-place migration command and none is needed — this is the first
tagged release, so "upgrading" is replacing the binary:

```bash
go install github.com/spf13/sage@v0.1.0
```

Or download the archive for your platform from the release and verify it against
`checksums.txt`:

```bash
go run github.com/spf13/sage/hack/verify-checksums@v0.1.0 .
```

Before you do anything destructive, run a pre-flight check with the new binary
against your existing agents directory:

```bash
cp ~/.agents/sage.yaml ~/.agents/sage.yaml.bak   # or your --agents-dir
sage list                                        # must succeed and show your resources
```

If `sage list` succeeds, your manifest is loadable and your names are portable,
and nothing in this document will surprise you during an `add` or `sync`. If it
fails, the error text tells you which of the changes above applies.

Your installed resources are not rewritten by upgrading: the on-disk layout
(`skills/`, `agents/`, `tasks/`, `memories/`, `commands/`) and the marker-file
names are unchanged, and no command or flag changed meaning.

## Rollback

Keep the previous binary before you replace it, then put it back if you need to:

```bash
# before upgrading
cp "$(go env GOPATH)/bin/sage" ~/sage.previous    # sage.exe on Windows
# to roll back
cp ~/sage.previous "$(go env GOPATH)/bin/sage"
```

Rolling back is safe because upgrading does not migrate your data in place. The
only thing this version writes that an older one may not know about is
`schema_version: 1`, and an older build ignores it rather than rejecting it.
Verified against the shipped behavior: a binary built from `ba4ca0b` — the
commit before strict manifest validation — loads a manifest this version wrote,
and even silently ignores a key it does not recognize, where this version
refuses the same file with `field future_key not found in type cmd.Config`.
Resource names, paths, and the layout of `sage.yaml` are otherwise the same, and
repairs made by sync are confined to installed copies.

## What is not changing

- The on-disk layout inside the agents directory, and which marker file
  identifies each resource type.
- Command and flag names, and which command removes what.
- The one case where sage writes outside the agents directory: skills are
  mirrored to `~/.gemini/config/skills/` only when the agents directory resolves to
  `~/.agents`.
- That sage installs and synchronizes files, and does not verify that any tool
  consumes them.
