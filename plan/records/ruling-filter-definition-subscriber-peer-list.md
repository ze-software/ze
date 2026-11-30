# Ruling: the filter-definition subscriber reaches the peers through a published list

- **Date:** 2026-11-30
- **Owner:** Thomas Mangin
- **Context:** Phase 4 of `plan/release/fixes/spec-bgp-refresh-reapplies-export-policy.md` (D-3) makes a filter plugin's `config-apply` emit `bgp:filter-definition-changed`, and the reactor's subscriber `Reactor.onFilterDefinitionChanged` (`internal/component/bgp/reactor/reactor_filter_events.go`) runs synchronously inside that emit. The subscriber copies the peers through `Reactor.Peers`, which takes the reactor lock `r.mu` for reading. A phase agent traced a four-step cycle at each producer: a route refresh holds `r.mu` as reader while its session write waits on a forked filter plugin's `filter-update`; the reload of the same commit queues on `r.mu` as writer; that commit's `config-apply` in the filter plugin emits the notice; the subscriber queues on `r.mu` behind the writer. After `rpc.FilterUpdateTimeout` (5 s) the member's `on-error` rejects an unrelated route.

## Decision

The main session asked Thomas "How should the reactor reach its peers without its lock?" and put three options:

- **Option A:** the reactor publishes a read-only peer list, an atomic pointer to an immutable slice of its peers, replaced under `r.mu` held for writing at every site that adds a peer to `r.peers` or removes one. The subscriber loads that list and takes only each peer's own `p.mu`, which is not in the cycle.
- **Option B:** the three writers that hold `r.mu` across a session write (`sendRouteRefreshContext`, `SoftClearPeer`, `announceEOR` without the forward pool) release it before they write.
- **Option C:** a change to the SDK's emit. Ruled out by the main session before the question.

Thomas's word, as voice-transcribed:

> "A"

The main session read it as choosing Option A. This record was written by an agent from the brief the main session gave it, which carried the question and the answer above. The main session holds the conversation and corrects this record if its reading differs.

## What this requires

1. The subscriber takes no `r.mu`, for reading or writing, on any path, `Reactor.Peers` included.
2. Every site that adds a peer to `r.peers` or removes one replaces the published list while it holds `r.mu` for writing. A published slice is never changed in place.
3. A peer added after the subscriber loaded the list owes no raise: it starts with its watermark raised to the next message id and has sent nothing. A peer removed after the load is raised to no effect.
4. A test checks that the published list always equals `r.peers`, and a deadlock test recreates the four steps and fails, with a bounded wait, when the notice waits.

## What this sets aside

Option B changes three unrelated write paths, and any later writer that holds `r.mu` across a write closes the cycle again. Option C changes the emit whose synchronous return is the receipt the emitting plugin's apply waits for, in the public `pkg/` contract.
