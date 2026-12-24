---
kind: directive
level: MUST
stage:
rationale: ai/rationale/rule-precedence.md
---
**The ladder. Each rung MUST decide what its row names:**

| Rung | Governs | Rules | What it does to the decision |
|------|---------|-------|------------------------------|
| 1 | Irreversible or destructive action | `never-destroy-work`, `git-safety` bans, `AGENTS.md` hard bans | Stop and ask. Nothing lower licenses it |
| 1 | Foundational principles | `principles` | The root causes the rest of the corpus derives from |
| 2 | Correctness owed outside this repo | `rfc-compliance`, `interop-and-goal-validation`, `documentation` | Verify real entry points, fix defects, follow implemented RFCs, keep docs true |
| 3 | Scope integrity | `completion`, `testing` | Meet agreed criteria without weakening proof; owner decides scope changes |
| 4 | Phase boundaries | `planning` | End the phase, report, and hand off; never skip independent review |
| 5 | Autonomy | `completion` | Finish what you were asked to do without re-asking |
