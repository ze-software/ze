# Ruling: plugins apply in the order they depend on each other

- **Date:** 2027-01-01, for a design of 2026-04-07
- **Owner:** Thomas Mangin
- **Context:** The design of the configuration transaction (`4c17ad0b34`, 2026-04-07, `docs/architecture/config/transaction-protocol.md`) has plugins apply in the order of their dependencies and undo in the reverse order. Commit `5d49ea61c1` of 2026-09-11, a fix of time limits, took the apply order out of the page, because the code did not do it. `docs/architecture/config/apply-ordering.md` then said that the order is by name and that nothing requires another one. No record was found that Thomas was asked.

## Decision

Shown this on 2027-01-01, he said (typed):

> "Put your design back where it should be and let's make sure that we have code, we follow the design which was implemented and was there initially until some one decided he knew better than me."

## The design, as it stood on 2026-04-07

> "Plugins in tier 0 have no dependencies in the participant set; tier `k` plugins depend (transitively) on plugins in tiers `0..k-1`. Plugins within a tier run concurrently so their cost is the max; tiers are serialized because tier `k+1` can only start after tier `k` finishes."

> "Rollback ack collection follows reverse dependency-tier order, computed via `registry.TopologicalTiers`."

## What the code does

Read in the code on 2027-01-01, not run. The undo has no order: `subscribeRollback` sends it to the participants in the order of their list, and only the answers are read in the reverse order of the dependencies, when every undo has already run. The apply never followed the dependencies: the first orchestrator sent the applies in the order of its participant list, and since `a6ea1ad0b0` (2026-09-08) the sections apply in the order of the participant names. The code is the side that changes.
