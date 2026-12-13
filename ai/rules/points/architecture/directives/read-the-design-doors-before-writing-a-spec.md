---
kind: directive
level: MUST
stage:
---
**`ai/doors/system.md` (the single platform door) and the `README.md` and primary design document of every subsystem a spec changes MUST be read in full before a session or a subagent writes or edits that spec (`plan/**/spec-*.md`).** `writeSpecDoorsRead` in `internal/le/hookruntime/specdoors.go` enforces `ai/doors/system.md` (and any `ai/doors/` page derived by `./le spec design documents`), and `writeDocsRead` in `internal/le/hookruntime/docsread.go` enforces each declared subsystem's `README.md` and primary design document. A path the spec only cites, in Current Behavior or in prose, owes no gate read, and a brand-new spec that declares nothing owes `system.md` alone. A whole Read, or a whole `cat` with no pipe, is the read counted. A spec rewritten from habit drops a platform contract `ai/doors/system.md` holds, such as third-party plugins in any language.
