---
kind: directive
level: MUST
stage:
---
**A change that adds or changes a surface future agents use, verify, document, or avoid MUST update its canonical discovery sources in the same work: `// Design:` headers on Go files, `<!-- source: -->` anchors on docs, directory and subsystem `README.md` indexes, `ai/doors/system.md`, `ai/digests/*.md`, `ai/INDEX.md`, the owning `docs/architecture/` page for a contract, and a registered `ze doctor` check for a new runtime dependency.** Do not edit the untracked derived indexes (`ai/CODE-TO-DOCS.md`, `ai/DOCS-TO-CODE.md`, `ai/PACKAGE-MAP.md`) directly, because they regenerate from those canonical sources. A private change owes none of that only when it changes no user or agent behavior, breaks no documented contract or invariant, makes no page stale, and sets no pattern later work uses.
