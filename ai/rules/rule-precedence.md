# Rule Precedence

**When:** when two rules point in different directions, or you are deciding whether to stop, ask, delegate, or continue
**Severity:** blocking
**Related:** completion, planning, testing

## Directives

**A higher rung always wins over a lower one.** The ladder settles stop/ask/delegate/continue when independent rules collide; it never overrides a rule's technical subject matter, and simplicity sits beneath correctness and scope integrity so it cuts machinery rather than guards or conformance.

**The ladder. Each rung MUST decide what its row names:**

| Rung | Governs | Rules | What it does to the decision |
|------|---------|-------|------------------------------|
| 1 | Irreversible or destructive action | `never-destroy-work`, `git-safety` bans, `AGENTS.md` hard bans | Stop and ask. Nothing lower licenses it |
| 1 | Foundational principles | `principles` | The root causes the rest of the corpus derives from |
| 2 | Correctness owed outside this repo | `rfc-compliance`, `interop-and-goal-validation`, `documentation` | Verify real entry points, fix defects, follow implemented RFCs, keep docs true |
| 3 | Scope integrity | `completion`, `testing` | Meet agreed criteria without weakening proof; owner decides scope changes |
| 4 | Phase boundaries | `planning` | End the phase, report, and hand off; never skip independent review |
| 5 | Autonomy | `completion` | Finish what you were asked to do without re-asking |

**Deferral versus parking turns on one question: does the goal of this work still hold if you leave it?** If no, fix it now; if yes, handle it as `ai/META-DECISIONS.md` directs (fix small problems in hand; record big non-blocking ones in `plan/journal/<class>.md` owned by an existing spec before closing and stopping; ignore what nobody would meet).
**Stopping at a phase boundary is not asking permission, and a question already answered by `ai/META-DECISIONS.md`, an RFC, or an agreed design is never put to Thomas.** When a higher rung genuinely forces a question, ask *how* to fix it, never whether to skip or weaken it.

**When the ladder cannot resolve a conflict, name both rules and the reading you took in one or two sentences** — stopping instead on rungs 1 or 2. Silently picking a side hides the judgment from review.
