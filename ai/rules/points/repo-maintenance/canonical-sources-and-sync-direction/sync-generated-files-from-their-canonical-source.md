---
kind: directive
level: MUST NOT
stage:
---
**A generated file MUST NOT be edited. Edit its canonical source, then run its sync command.**

| Canonical source | Generates | Sync command |
|------------------|-----------|--------------|
| `ai/INSTRUCTIONS.md` | `AGENTS.md`, which every agent reads (the sync removes a root `CLAUDE.md`, because Claude Code ignores `AGENTS.md` while one exists) | `./le ai sync update` |
| `ai/skills/*.md` | the per-tool `SKILL.md` stubs, holding each skill's name, description and a pointer to its source | `./le ai sync update` |
| `ai/rules/points/<rule>/` | `ai/rules/<rule>.md` | `./le ai rules update render` |
| A rule's points or manifest | `TRIGGERS.md`, `CORE.md` | `./le ai rules update render`, then `update condensed` |
| `// Design:` headers and `<!-- source: -->` anchors | `ai/DOCS-TO-CODE.md`, `ai/CODE-TO-DOCS.md` (untracked, materialized on demand) | `./le doc index update` |
| Go package doc comments | `ai/PACKAGE-MAP.md` (untracked, materialized on demand) | `./le repo package-map update` |
| `features/*.md` | `docs/features.md` (untracked, derived on demand by the Bash hook) | none (`docs/features.md` has no `./le feature update` verb; validate declarations with `./le feature check`) |
| `standards/rfc/short/*.md` | `docs/features/rfc-status.md`, `ai/RFC-REQUIREMENTS.md`, `standards/rfc/enrolled.txt`, `standards/rfc/not-enrolled.txt`, `standards/rfc/requirements/<stem>.md`, `standards/rfc/graph.tsv` (untracked, materialized on demand) | `./le rfc update` |
