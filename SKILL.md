---
name: sage
description: Use when managing, adding, syncing, listing, or removing shared AI agent resources (skills, agents, tasks, memories, commands) across coding environments using the sage CLI.
---

# Sage CLI Reference

`sage` is a Go CLI tool that implements part of the [.agents Protocol](https://dotagentsprotocol.com) — a draft specification; it does not implement `config.json`, `mcp.json`, or the global/workspace layer merge. It manages and synchronizes shared AI agent resources (skills, sub-agent profiles, tasks, memories, and commands) into one agents root at a time (`~/.agents/` or a local `.agents/`); global skills are additionally mirrored to `~/.gemini/config/skills/`.

## Installation

```bash
go install github.com/spf13/sage@latest
```

## Common Operations

### Add Resources
Auto-detects and registers skills (`SKILL.md`), agents (`agent.md`), tasks (`task.md`), memories (`memories/*.md`), and commands (any file directly inside a `commands/` directory). Discovery prunes `.git`, `templates`, `testdata`, `vendor`, and `node_modules`, so scaffolding and fixtures are never registered as resources:

```bash
# Add a remote GitHub repository
sage add spf13/go-skills/go

# Add from a local directory (symlinked for live edits)
sage add ~/code/my-skills
```

### Sync All Resources
Re-scans local folders and updates remote git repositories:

```bash
sage sync
```

### List & Remove
```bash
sage list
sage skills list
sage skills remove <name>
```

## Protocol Directory Structure
- Skills: `~/.agents/skills/<name>/SKILL.md` (and `~/.gemini/config/skills/<name>/`)
- Agents: `~/.agents/agents/<name>/agent.md`
- Tasks: `~/.agents/tasks/<name>/task.md`
- Memories: `~/.agents/memories/<name>/`
- Commands: `~/.agents/commands/<name>` (a file; `<name>` keeps its extension)

Only skills, agents, tasks, and memories have their own subcommand (`sage skills|agents|tasks|memories` with `add`, `list`, `remove`). Commands are installed by `sage add` and shown by `sage list`; `sage sync` picks up commands newly found in a registered local directory and mirrors global `~/.agents/commands/*.md` into installed harnesses, while a command tracked from a remote repository is not re-fetched.
