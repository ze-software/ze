# Rule File Format

**When:** authoring or editing any rule: a point file under `ai/rules/points/`, its manifest, or a check's binding comment
**Severity:** blocking
**Related:** repo-maintenance

## Directives

**Before adding a rule point, decide whether it belongs in `ai/rules/` at all.** Rules drift back into piles of orders when every incident spawns a new point file:

1. **A program can check it?** Put it in a test, linter, or `./le` hook, not prose.
2. **Product or architecture decision?** Put it in `## Design decisions` on its owning `docs/architecture/` page, not `ai/rules/`.
3. **An existing root cause already covers it?** Tighten that note by a sentence instead of adding a new point file.
4. **Incident story or measurements?** Put them in `ai/rationale/` or `plan/learned/` and link via `rationale:`, never inline in the rule body.
5. **Hard limit, irreversible act, or hook-bound contract?** Use `kind: directive`; everything else is `kind: note` explaining the cause.

**A rule is a directory of points, and `ai/rules/<rule>.md` is generated from it. You MUST edit the points; you MUST NOT edit the rendered file.** `writeRenderedRule` in `internal/le/hookruntime/writeedit.go` refuses the edit and names the canonical point directory. The layout, the manifest spine, the frontmatter fields, the header elements, the trigger requirements, the body budget, the renderer's refusals, the `// ze point:` binding and the generator order are all in `docs/contributing/rule-authoring.md`.

## Every directive states a level

- A point is written as an explanation unless it is a hard limit: `kind: note`, which names the problem the rule exists to prevent and owes no obligation word. An agent that understands the problem finds the right behavior in a case nobody wrote down, and one explained cause replaces the several orders drawn from it (`ai/META-DECISIONS.md`, "How to read and write these rules"). `kind: directive` is for the line that holds whatever the reader makes of it: an act nobody can undo, a ban a hook enforces, or an exact format a tool reads.
- Every point whose `kind` is `directive` MUST state its obligation in a capitalised RFC 2119 keyword, and its `level:` MUST name the strongest tier the body states: MAY, then SHOULD with SHOULD NOT, then MUST with MUST NOT. A directive whose weight a reader infers from tone is a directive two readers weigh differently.
- The lowercase spellings `must`, `shall`, `should` and `may` MUST NOT appear in a directive body, and a block that states no obligation is `kind: note` or `kind: table`. `writePointLanguage` (`internal/le/hookruntime/writeedit.go`) refuses the write and `./le ai rules check metadata` refuses the finished tree. The accepted keywords and how each maps to a level are in `docs/contributing/rule-authoring.md`.
