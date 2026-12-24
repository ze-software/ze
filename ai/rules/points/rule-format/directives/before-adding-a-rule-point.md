---
kind: note
level:
stage:
---
**Before adding a rule point, decide whether it belongs in `ai/rules/` at all.** Rules drift back into piles of orders when every incident spawns a new point file:

1. **A program can check it?** Put it in a test, linter, or `./le` hook, not prose.
2. **Product or architecture decision?** Put it in `## Design decisions` on its owning `docs/architecture/` page, not `ai/rules/`.
3. **An existing root cause already covers it?** Tighten that note by a sentence instead of adding a new point file.
4. **Incident story or measurements?** Put them in `ai/rationale/` or `plan/learned/` and link via `rationale:`, never inline in the rule body.
5. **Hard limit, irreversible act, or hook-bound contract?** Use `kind: directive`; everything else is `kind: note` explaining the cause.
