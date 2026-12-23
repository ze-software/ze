---
kind: directive
level: MUST
stage:
---
- A point is written as an explanation unless it is a hard limit: `kind: note`, which names the problem the rule exists to prevent and owes no obligation word. An agent that understands the problem finds the right behavior in a case nobody wrote down, and one explained cause replaces the several orders drawn from it (`ai/META-DECISIONS.md`, "How to read and write these rules"). `kind: directive` is for the line that holds whatever the reader makes of it: an act nobody can undo, a ban a hook enforces, or an exact format a tool reads.
- Every point whose `kind` is `directive` MUST state its obligation in a capitalised RFC 2119 keyword, and its `level:` MUST name the strongest tier the body states: MAY, then SHOULD with SHOULD NOT, then MUST with MUST NOT. A directive whose weight a reader infers from tone is a directive two readers weigh differently.
- The lowercase spellings `must`, `shall`, `should` and `may` MUST NOT appear in a directive body, and a block that states no obligation is `kind: note` or `kind: table`. `writePointLanguage` (`internal/le/hookruntime/writeedit.go`) refuses the write and `./le ai rules check metadata` refuses the finished tree. The accepted keywords and how each maps to a level are in `docs/contributing/rule-authoring.md`.
