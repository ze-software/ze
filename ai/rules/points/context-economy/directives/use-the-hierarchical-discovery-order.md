---
kind: directive
level: MUST
stage:
---
**When orienting in the repository, you MUST navigate in hierarchical order before reading code:**
- `ai/doors/system.md` (the single platform door), then the nearest enclosing `<subsystem>/README.md` and its primary design document under `docs/architecture/` for contracts and boundaries
- `docs/README.md`, the directory `README.md`, or `ai/INDEX.md` to locate the owning doc
- `ai/digests/<subsystem>.md` for traced flows, and `grep` on `ai/PACKAGE-MAP.md` from Bash (untracked, materialized on demand) for package roles: you MUST NOT read `ai/PACKAGE-MAP.md` whole
- `grep` on `ai/CODE-TO-DOCS.md` or `ai/DOCS-TO-CODE.md` from Bash (untracked, materialized on demand): you MUST NOT read either index whole
- `./le go symbols list path <file>` and `gopls` for Go symbol lookup
