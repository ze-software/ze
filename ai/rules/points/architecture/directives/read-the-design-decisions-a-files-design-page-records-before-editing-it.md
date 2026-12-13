---
kind: directive
level: MUST
stage:
---
**The `## Design decisions` section of every page a file's `// Design:` header names MUST be read, as it stands, before a session's or a subagent's edit of that file when it is Go (tests included), YANG or templ; and before an edit of a spec, the section of every page `./le spec design documents` derives for that spec MUST be read, and no other page's is owed.** For a file, both the header on disk and the header the edit proposes count, every `// Design:` line of each. For a spec, the spec the edit leaves is derived, once, so a subsystem the edit removes owes nothing, and a page or a source file the spec only cites, in Current Behavior or in prose, owes nothing. A page with no such section owes nothing, because it records no owner decision, and a row added to the section owes it again. A header MUST name a page that exists. `writeDesignDoorsRead` (`internal/le/hookruntime/writeedit.go`) and `writeSpecDoorsRead` (`internal/le/hookruntime/specdoors.go`) refuse the edit beside `ai/doors/system.md` and print the Read that clears each section.
