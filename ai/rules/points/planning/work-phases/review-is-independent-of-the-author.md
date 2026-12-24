---
kind: note
level:
stage:
rationale: ai/rationale/planning.md
---
**Work has three phases—planning/design, implementation, and review/audit—and review is always a context independent of the author.** A fresh session, post-implementation agent, or reviewer subagent satisfies independence (so `/ze-close` runs its own two+ producer-reading lenses without spawning readers). Round 1 reviews the whole diff; round N+1 reviews round N's fixes and touched siblings (scoped in the spec first); stop when no BLOCKER/ISSUE remains inside scope or always-in-scope (NOTEs and implausible cases never reopen a round). Treat unwired symbols, vacuous tests, missing entry-point/Linux proof, removed/fail-open guards, and RFC/interop defects as at least ISSUE, applying owner release timing. Closure owes a clean hash-pinned `./le spec review record` artifact covering the spec's `Spec-work:` change set (`review-override <reason>` records push debt). For `| Handoff | verify |` specs, implementation sets `| Status | verification |`, releases the claim, and stops without adding `plan/learned/` or removing the spec.
