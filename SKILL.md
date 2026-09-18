---
name: sage
description: Use when managing, adding, syncing, listing, or removing shared AI agent resources (skills, agents, tasks, memories) across coding environments using the sage CLI.
---

# Sage CLI Reference

`sage` is a Go CLI tool following the [.agents Protocol](https://dotagentsprotocol.com). It manages and synchronizes shared AI agent resources (skills, sub-agent profiles, tasks, and memories) into agent-visible locations (`~/.agents/` or local `.agents/`).

## Installation

```bash
go install github.com/spf13/sage@latest
```

## Common Operations

### Add Resources
Auto-detects and registers skills (`SKILL.md`), agents (`agent.md`), tasks (`task.md`), and memories (`memories/*.md`):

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
- Skills: `~/.agents/skills/<name>/SKILL.md` (and `~/.gemini/skills/<name>/`)
- Agents: `~/.agents/agents/<name>/agent.md`
- Tasks: `~/.agents/tasks/<name>/task.md`
- Memories: `~/.agents/memories/<name>/`
