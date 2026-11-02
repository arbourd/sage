# Design notes

These documents describe behavior sage has already shipped. They are written
for contributors: read the one that covers the code you are about to change.

| Document | Covers |
|---|---|
| [skill-manifest-repair-design.md](skill-manifest-repair-design.md) | why an unportable skill manifest `name:` is repaired in the installed copy and never in the source tree |
| [skill-manifest-repair-plan.md](skill-manifest-repair-plan.md) | the implementation plan that work followed, task by task |
| [profiles-design.md](profiles-design.md) | profile-scoped skill & agent loading (`sage profile`), two-tier `~/.agents/catalog/` cache, and auto-detection rules |

Everything else under `docs/` is user- or contributor-facing documentation.
Maintainer working notes — internal decision memos and planning documents — are
deliberately not published here.

- Requirements, usage, and the command reference: [README](../../README.md)
- How to build, test, and contribute: [CONTRIBUTING.md](../../CONTRIBUTING.md)
- Reporting a vulnerability: [SECURITY.md](../../SECURITY.md)
