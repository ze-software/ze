---
kind: directive
level: MUST
stage:
---
**Every spec MUST carry its metadata table right under `# Spec:`, and update `Status` at the start of each phase** so the file never lies about its state (`docs/contributing/spec-workflow.md`). Hooks validate the table and refuse source edits unless the claimed spec is `in-progress`.
