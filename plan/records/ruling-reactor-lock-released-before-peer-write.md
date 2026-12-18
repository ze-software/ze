# Ruling: the reactor releases its lock before it writes to a peer

- **Date:** 2026-12-18
- **Owner:** Thomas Mangin
- **Context:** `sendRouteRefreshContext` and `SoftClearPeer` hold the reactor lock `r.mu` across a write to a peer's session. While one slow peer does not read, a config reload queues on `r.mu` as writer, and whatever needs the lock next queues behind it. Agents read two deadlocks of the same shape in the code; nobody has seen one happen. The ruling of 2026-11-30 (`ruling-filter-definition-subscriber-peer-list.md`) chose a published peer list for a related deadlock, over releasing this lock, and its row in `docs/architecture/core-design.md` forbids releasing the lock *instead of* the list.

## Decision

The main session explained the stall with one slow peer, said that the published list would stay, and asked Thomas whether BGP may also release the lock before it writes to a peer. It recommended yes.

Thomas's words:

> "yes we should allow the best parallelism"

The main session reads them as: yes, the two commands choose their peers under the lock, release it, and then write. The published peer list of 2026-11-30 stays, so this is done as well as that ruling and not in place of it.

## What this requires

1. The two commands hold `r.mu` only while they select the peers, and write to no session under it.
2. The published peer list, and the subscriber that reads it without `r.mu`, are unchanged.
3. A test with a peer that does not read shows that a writer of `r.mu` is not held up by the pending write.
