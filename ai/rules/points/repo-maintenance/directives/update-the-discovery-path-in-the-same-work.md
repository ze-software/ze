---
kind: note
level:
stage:
---
**Update canonical discovery sources in the same change** (`// Design:` headers, `<!-- source: -->` anchors, directory/subsystem `README.md` indexes, `ai/doors/system.md`, `ai/digests/*.md`, `ai/INDEX.md`, owning `docs/architecture/` pages, and a `ze doctor` check for new runtime dependencies). Never hand-edit untracked derived indexes (`ai/CODE-TO-DOCS.md`, `ai/DOCS-TO-CODE.md`, `ai/PACKAGE-MAP.md`). Hook reminders that belong in model context write to stdout (one line for `UserPromptSubmit`); zero-token banners write to stderr.
