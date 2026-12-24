---
kind: note
level:
stage:
---
**Orient hierarchically and use symbol servers before reading whole files.** Start at `ai/doors/system.md`, then the nearest `<subsystem>/README.md` and primary `docs/architecture/` page (plus `docs/README.md`, `ai/INDEX.md`, or `ai/digests/<subsystem>.md`). Grep untracked `ai/PACKAGE-MAP.md`, `ai/CODE-TO-DOCS.md`, and `ai/DOCS-TO-CODE.md` from Bash — never read them whole.

For Go symbol lookups, locate the symbol with `./le go symbols list path <file>` first, then query LSP (`ToolSearch query="select:LSP"`) or `gopls` from Bash (never `gopls mcp`, which opens one fd per workspace file, and never use `gopls` as a post-edit check; run `./le go style check path <file>` and scoped tests instead). Details: `docs/contributing/navigating-the-code.md`.
