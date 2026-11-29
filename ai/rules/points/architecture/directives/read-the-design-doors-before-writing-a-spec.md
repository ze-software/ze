---
kind: directive
level: MUST
stage:
---
**`ai/doors/system.md` and the door of every subsystem a spec changes MUST be read in full before a session or a subagent writes or edits that spec (`plan/**/spec-*.md`).** The owed doors are exactly those `./le spec design documents` derives for the spec as the edit leaves it, through the same `door-base` coverage the code gate uses: the doors covering each directory of its `## Subsystems changed` (the files of Files to Modify and Files to Create, in an older spec), and a door the spec modifies. A path the spec only cites, in Current Behavior or in prose, owes no door, and a brand-new spec that declares nothing owes `system.md` alone. `writeSpecDoorsRead` in `internal/le/hookruntime/specdoors.go` refuses the Write, Edit or MultiEdit and names each unread door; a whole Read, or a whole `cat` with no pipe, is the read it counts. A spec rewritten from habit drops a contract the doors hold, such as third-party plugins in any language.
