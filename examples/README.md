# sage Examples

Ready-to-copy manifests, skills, rules, and MCP configurations for getting started with `sage`.

| Example | What it shows |
|---|---|
| [basic/sage.yaml](basic/sage.yaml) | Minimal manifest combining pinned remote skills and a local skill directory |
| [profiles/sage.yaml](profiles/sage.yaml) | Two-tier catalog with `core`, `go`, and `web` profiles, inheritance (`includes`), and repo auto-detection |
| [sample-skill/SKILL.md](sample-skill/SKILL.md) | Minimal valid Agent Skill passing `sage validate examples/sample-skill` |
| [rules/go.md](rules/go.md) | Glob-scoped modular rule mirrored to Claude Code (`~/.claude/rules/`) and Gemini/Antigravity |
| [mcp/workstation.json](mcp/workstation.json) | Host-scoped MCP server configuration synced by `SAGE_HOSTNAME=workstation sage sync` |

## Try an example safely

Use `--agents-dir` with a temporary directory so your real `~/.agents` is never touched:

```bash
sage validate examples/sample-skill
sage add examples/sample-skill --agents-dir /tmp/sage-demo --preview
sage add examples/sample-skill --agents-dir /tmp/sage-demo
sage list --agents-dir /tmp/sage-demo
rm -rf /tmp/sage-demo
```
