# Skill Manifest Repair Design

## Problem

Some skills load into `~/.agents\skills\...` successfully from Sage's perspective but still fail in downstream tooling because their `SKILL.md` frontmatter contains an invalid `name:` value such as `ckm:design` or `react:components`. The downstream loader rejects names containing characters outside its allowed set.

Sage should repair these invalid skill manifest names automatically during install and sync, without modifying the upstream source tree.

## Goals

1. Repair invalid skill `name:` values automatically for both local and remote skills.
2. Preserve current behavior for valid skills.
3. Avoid mutating the source repository or local development tree.
4. Keep repaired output deterministic across repeated `sage sync` runs.
5. Emit clear user-facing output when a repair happens.

## Non-Goals

1. Changing agent, task, memory, or command manifest handling.
2. Rewriting arbitrary manifest fields beyond the skill frontmatter `name:` field.
3. Attempting to recover from malformed or unreadable frontmatter beyond the specific repairable invalid-name case.

## Recommended Approach

Add a skill-specific manifest repair layer into Sage's installation pipeline. Sage should inspect `SKILL.md` before finalizing an installed skill. If the frontmatter `name:` is valid, Sage should keep its current behavior. If the `name:` is invalid but repairable, Sage should install a patched view that changes only the manifest `name:` field in the installed copy.

For remote skills, Sage already copies files into `~/.agents\skills\<resource-name>`, so it can patch the copied `SKILL.md` in place after install.

For local skills, Sage currently prefers symlinks so edits are live. That remains the default for valid skills. For invalid skills only, Sage should switch to a generated mirror under `~/.agents\skills\<resource-name>` and patch the mirrored `SKILL.md`, leaving the source directory untouched.

## Architecture

### 1. Manifest inspector

Add a helper that:

1. Detects whether a resource is a skill and whether `SKILL.md` exists.
2. Reads the file and extracts YAML frontmatter.
3. Returns the original manifest `name:` value, if present.
4. Validates that value against the downstream loader's allowed character set: letters, numbers, hyphens, underscores, dots, and spaces.

If the manifest cannot be read or parsed well enough to identify the `name:` field, Sage should keep returning an error rather than guessing.

### 2. Name sanitizer

Add a deterministic sanitizer for invalid skill names. The sanitizer should:

1. Replace unsupported characters with `-`.
2. Collapse repeated separators where needed.
3. Trim leading and trailing separators and whitespace.
4. Preserve already-valid names unchanged.

Examples:

| Original | Sanitized |
|---|---|
| `ckm:design` | `ckm-design` |
| `ckm:banner-design` | `ckm-banner-design` |
| `react:components` | `react-components` |

If sanitization produces an empty string, Sage should return a specific error.

### 3. Install strategy selector

Add a skill-only decision point in install and sync:

1. **Valid skill manifest name**: keep existing install behavior.
2. **Invalid remote skill manifest name**: copy normally, then patch installed `SKILL.md`.
3. **Invalid local skill manifest name**: do not symlink; instead build a mirrored install directory and patch only the mirrored `SKILL.md`.

This keeps the current live-symlink workflow for valid local skills while still allowing safe repair for invalid ones.

### 4. Repair reporter

When Sage repairs a manifest, print a short note such as:

`repaired skill manifest name "ckm:design" -> "ckm-design"`

This should appear during both `sage add` and `sage sync`.

## Data Flow

### `sage add`

1. Detect the resource as usual.
2. If the resource kind is not `skill`, do nothing new.
3. If the resource kind is `skill`, inspect `SKILL.md`.
4. If the manifest name is valid, finish install normally.
5. If invalid, sanitize it and install a repaired view according to the selected strategy.
6. Report the repair in console output.

### `sage sync`

1. Re-run the same inspection and repair logic for each tracked skill.
2. Repaired output must be deterministic so repeated syncs converge to the same installed result.
3. Newly discovered local skills during directory re-scan must use the same logic before choosing symlink versus mirrored install.

## Collision Handling

Sanitized manifest names are metadata inside `SKILL.md`, while Sage's installed directory name still comes from the tracked resource name. Even so, Sage should guard against ambiguous repairs within a single installed skill operation:

1. If two distinct invalid source names sanitize to the same replacement within the same operation and that would make the installed manifest ambiguous, fail with a specific collision error.
2. Do not silently append counters or invent unique names.

The first version can scope collision detection to the set of skills being processed in the current add or sync run.

## Error Handling

1. **Missing `SKILL.md`**: retain existing behavior.
2. **Malformed frontmatter with no reliable `name:` extraction**: return a real error.
3. **Invalid-but-repairable `name:`**: repair automatically.
4. **Sanitization collision**: fail with a clear collision error.
5. **Sanitization to empty value**: fail with a clear error.

## Testing

Add tests for:

1. Manifest name validation.
2. Sanitization rules and deterministic output.
3. Remote skill install/sync patching the copied `SKILL.md`.
4. Local skill install/sync keeping valid skills as symlinks.
5. Local skill install/sync materializing invalid skills as mirrored directories instead of symlinks.
6. Collision errors.
7. No behavior change for non-skill resources.

## Implementation Notes

1. Keep this logic in shared helpers so `sage add`, `sage skills add`, and `sage sync` use the same repair path.
2. Limit edits to the installed artifact's `SKILL.md`; do not rewrite descriptions, metadata, or body content.
3. Prefer simple frontmatter rewriting over full markdown transformation so the change remains easy to reason about.

## Result

Sage will continue to manage skills by resource directory name, but installed skills will no longer fail downstream solely because the skill author used unsupported characters in the manifest `name:` field. Valid local skills remain live symlinks, invalid local skills become safe mirrored installs, and remote skills are repaired in place after copy.
