---
kind: directive
level: MUST
stage:
---
**`ai/doors/system.md` (the single platform door), the nearest enclosing `<subsystem>/README.md`, and its primary design document MUST be read in full before a session's or a subagent's first edit of a Go (tests included), YANG, or templ file.** `writeDesignDoorsRead` in `internal/le/hookruntime/writeedit.go` enforces `ai/doors/system.md` (and any page under `ai/doors/` whose `<!-- door-base: ... -->` header covers the file's path), and `writeDocsRead` in `internal/le/hookruntime/docsread.go` enforces the local `<subsystem>/README.md` and its primary design document; a whole Read, or a whole `cat` with no pipe, is the read counted.
