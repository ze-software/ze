---
kind: note
level:
stage:
rationale: ai/rationale/git-safety.md
---
**Concurrent edits never block committing a compiling file.** Commit whole changed files (plus any dependency needed so HEAD plus selected files compiles) and acknowledge concurrent edits in the commit body; reserve `hunks <path> <patch-file>` strictly for genuinely separate changes that cannot land together (`docs/contributing/committing.md`).
