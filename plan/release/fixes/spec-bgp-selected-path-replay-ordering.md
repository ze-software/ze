# Spec: bgp-selected-path-replay-ordering

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P2 |
| Subsystem | bgp |
| Release reason | Delayed single-path Adj-RIB-In replay responses must not overwrite, delete, or resurrect newer live or selected destination state on Route Server or Route Reflector peers |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-30 |

Split out of `spec-rfc7947-adj-rib-in-accepts-filtered-updates`
on 2026-11-22 (owner approval) so RFC 7947 Section 2.1 pre-policy Adj-RIB-In
retention lands cleanly without carrying an orthogonal RR/RS cold-worker
redesign.

## Task

Validation-triggered single-path replay (`ribevents.RelayReplayPath` calling
`adj_rib_in.replayPathCommand`, followed by `RelayStoredRoute`) reads one named
source path from `bgp-adj-rib-in` and separately relays its answer to a
destination peer. Even with bound destination replay (`RelayStoredRouteBound`)
and cold source catch-up (`coldBoundRelaySource`) landed on HEAD, the two-RPC
sequence remains uncoordinated across the query-to-write window:

1. **Same-source replacement/withdrawal race:** a newer live UPDATE (announcement,
   unheld withdrawal, or End-of-RIB retirement) from the same source can arrive
   while `replay-path` is in flight or delayed. An absent-path withdrawal carries
   `MsgID: 0` and `SourceReceipt: 0`, which `retireOriginalStoredRoute` refuses,
   while an ordinary forwarded withdrawal in `adjOutWrite.allow` ignores `MsgID`.
   A delayed old announcement or withdrawal is not fenced by a per-query ticket
   invalidated at the receive publication frontier.
2. **Intervening destination takeover / selected winner / absence ABA:** a
   foreign peer takeover, local origination, validation withdrawal, `adjOutSelected`
   winner, or full `absent → announce → withdraw → absent` cycle can occur on the
   destination key with no new source UPDATE while the query response is held.
   Inspecting only the final `adjOut.routes[key]` slot cannot detect an absence
   ABA cycle.
3. **RS live source-worker blocking:** `bgp-rs` (`server_validation.go`,
   `validationChanged` and `replayValidation`) still executes single-path replay
   synchronously on its live per-source forwarding worker (`rs.workers`),
   stalling live UPDATE forwarding for that source whenever a validation replay
   waits on the receive store or destination FIFO, whereas `bgp-rr`
   (`rr/validation.go`) already uses a dedicated coalescing joined validation
   worker.
4. **Receive-store terminal/denied truthfulness:** `adj_rib_in.replayPathCommand`
   does not check `r.terminal != nil` (unlike `routeEligible` and
   `eligibilityProgress`), and strips `stored.MsgID` to zero on retained
   `ImportFiltered` or `sourcePolicyDeniedLocked` withdrawals, making retained
   denials indistinguishable from genuinely absent paths.

Goal: coordinate single-path replay end-to-end inside one authenticated,
cancellable engine operation (`ze-plugin-engine:replay-path`) served identically
over DirectBridge and forked RPC, backed by short-lived per-query
source/destination tickets (bounded to `0..1` active cold query per calling
process), frontier invalidation on live inbound UPDATEs and EOR, sticky
destination-key invalidation through final `writeMu` + `adjOut.mu` admission,
exact-identity ticket cleanup, truthful explicit outcomes (`applied`,
`superseded`, `refused`, `canceled`), and a dedicated coalescing joined
validation worker in `bgp-rs`.

**A new UPDATE that exports the same route (added 2026-12-19).** The final
writer keeps a digest of what it wrote for a received route.
`adjOutWrite.holdsReceived` (`session_ownership_received.go` in the reactor)
compares it only within one received UPDATE. A source can send a new UPDATE
that changes only what export policy strips, such as a community. The peer is
then sent the same route again. RFC 4271 Section 9.2 says: "A BGP speaker
SHOULD NOT advertise a given feasible BGP route from its Adj-RIB-Out if it
would produce an UPDATE message containing the same BGP route as was previously
advertised." Local routes are compared on their bytes alone (`holdsLocal`).

To be designed: when nothing is written, the destination slot and the sent
inventory of `bgp-rib` still have to take the revision of the new source
UPDATE, and today only a write and its sent event move them. The tickets of
this spec concern the same slot, so the two are designed together. AC-8 states
the result, and its tests are named by that design.

**One slow export filter holds every forward (added 2026-12-30).**
`aigp.dispatch` is held while export filters run, so one client's slow filter
delays the cached forwards, elections, selected routes and AIGP replays of all
sources. AC-9 states the result. Step 5 of the Transformation Path keeps
`aigp.dispatch` and also says that no lock is held across export IPC. Today
both cannot be true, so the design has to reconcile them. When receive
validation is on, or the UPDATE carries FlowSpec, `forwardUpdateValidated` also
holds the source's `validationForwardMu` across the same filters. The design
also names the tests of AC-9.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/core-design.md` - reactor forwarding, ownership, lock order, and peer lifecycles
  → Decision: reactor owns wire admission, forwarding locks, and per-peer lifecycle; plugins remain isolated behind engine RPCs.
  → Constraint: preserve lock order (`aigp.dispatch` before `validationForwardMu`; `writeMu` before `adjOut.mu`); never hold locks across IPC, event drain, or export execution.
- [ ] `docs/architecture/plugin/rib-storage-design.md` - Adj-RIB-In storage, validation eligibility, `receivePublicationCut`, and `replayPathCommand`
  → Decision: `receivePublicationCut.wait` closes the gap before `Process.DrainEventsApplied` so cold reads observe applied events.
  → Constraint: `replayPathCommand` answers one named original `(source, owner, connectionID, family, prefix, pathID)` path and never substitutes a sibling owner or connection; a terminal store must fail closed.
- [ ] `docs/architecture/api/process-protocol.md` - plugin RPC wire format, `engineOps` dispatch registry, cancellable bound writes, and DirectBridge parity
  → Decision: every engine operation declares its `BusMessage` (or `BusExemptReason`) in one `engineOps` entry driving JSON socket, in-process Direct, and typed DirectBridge paths identically.
  → Constraint: engine-to-plugin event delivery is lossless; bound operations require authenticated `plugin.SelectedOwner`, exact `(DestinationOwner, DestinationSession)`, and finite `deadline-ms`.
- [ ] `docs/architecture/bgp/structural-forwarding.md` - receive validation gating, RS/RR validation replay, and ADD-PATH identifier ownership
  → Decision: receive validation partitions UPDATEs in `forwardValidationWire` and reconciles verdict flips via retained single-path replay.
  → Constraint: validation replay must not block unrelated destination traffic, cold recovery, or the SDK event callback loop.
- [ ] `docs/architecture/update-building.md` - `adjRIBOut`, `adjOutWrite.allow`, bound flush completion, and original-source retirement
  → Decision: `adjRIBOut` under `writeMu` then `adjOut.mu` is the single final ownership boundary for destination writes.
  → Constraint: unticketed `MsgID == 0` never acquires withdrawal authority; ticket-validated absent-path retirement may retire only the exact `(SourceOwner, SourceConnectionID, PathID)` slot and never touches foreign, local, or `adjOutSelected` slots.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4271.md` - Section 3.2 Adj-RIB-Out, Section 9.2 Update-Send Process
  → Constraint: only current selected/feasible routes are advertised and stale/superseded state must never overwrite or resurrect withdrawn routes.
- [ ] `standards/rfc/short/rfc7947.md` - Section 2.1 pre-policy Adj-RIB-In retention and Decision Process
  → Constraint: import-filtered paths remain excluded from advertisement; single-path replay must report retained filtered paths truthfully as withdrawn with their original `MsgID`.
- [ ] `standards/rfc/short/rfc4456.md` - Section 6 Route Reflection
  → Constraint: revalidated paths reflected by `bgp-rr` obey reflection client/non-client rules and must not displace newer reflected or selected winners.
- [ ] `standards/rfc/short/rfc7911.md` - Sections 2–5 ADD-PATH Path Identifier ownership
  → Constraint: single-path replay preserves per-source received Path Identifiers (including zero) without releasing or colliding with live destination ADD-PATH bindings.
- [ ] `standards/rfc/short/rfc4724.md` - Section 4.2 End-of-RIB stale route retirement
  → Constraint: an inbound EOR marker retiring stale routes for a source family invalidates any active source replay ticket for that peer/family before retirement proceeds.
- [ ] `standards/rfc/short/rfc6811.md` - Section 4 RPKI re-validation
  → Constraint: RPKI cache updates still propagate eligible revalidated announcements and ineligible withdrawals without delayed replays resurrecting withdrawn state.
- [ ] `standards/rfc/short/draft-ietf-sidrops-aspa-verification.md` - Section 5.7 retained ineligible paths
  → Constraint: retained ineligible paths re-evaluated on ASPA change are relayed through the same ticket-ordered single-path replay boundary.

**Key insights:**
- Bound destination flush (`RelayStoredRouteBound`, `boundForwardStage`), cold source catch-up (`coldBoundRelaySource`), and `Process.DrainEventsApplied` already exist on HEAD and are extended rather than rebuilt.
- Putting the ticket lifecycle inside one engine-side `ze-plugin-engine:replay-path` operation eliminates cross-RPC ticket leaks on plugin crash, guarantees DirectBridge and forked RPC parity, and lets the engine sample `Peer.receiveCut()` and run `drainReceiveStore` directly without exposing reactor internals to plugins.
- Sticky invalidation on `adjRIBOut` per destination key is strictly necessary to defeat absence ABA (`absent → announce → withdraw → absent`), because final slot state alone looks identical before and after the cycle.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/core/bgp/ribevents/replay.go` (`ReplayPathCommand`, `RelayReplayPath`) - dispatches `request bgp adj-rib-in replay-path` and separately calls `relay` (`RelayStoredRoute`); holds no source or destination ticket across the two calls.
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib_replay_path.go` (`replayPathCommand`) - reads one `(source, owner, connectionID, family, prefix, pathID)` path from `pending` or `ribIn`; does not fail closed when `r.terminal != nil`; zeroes `MsgID` on `ImportFiltered` / `sourcePolicyDeniedLocked` withdrawals as well as genuinely absent paths.
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib_eligibility.go` (`routeEligible`, `eligibilityProgress`) - fails closed on `r.terminal != nil` and validates exact `(PeerOwner, ConnectionID, MsgID)`; an old received `MsgID` can become an ineligible withdrawal while ordinary forwarded withdrawals ignore `MsgID`.
- [ ] `internal/component/bgp/reactor/session_ownership.go` (`beginAdjOut`, `adjOutWrite.allow`, `applyStaged`) - enforces final `adjRIBOut` ownership under `writeMu` then `adjOut.mu`; `adjOutForwarded` withdrawals match `(source, received, addPath)` and ignore `MsgID`; no sticky per-key destination replay ticket invalidation exists today.
- [ ] `internal/component/bgp/reactor/adj_rib_out.go` (`adjRIBOut`, `adjOutPath`, `adjOutOwed.noteAnnouncer`, `clearRoutes`) - models current advertised destination slots, owed recovery keys, and tombstones; has no active destination replay-path ticket map.
- [ ] `internal/component/bgp/reactor/receive_publication.go` (`acceptedReceive`, `receiveCut`, `receivePublicationCut.wait`) - tracks monotonic accepted vs completed received UPDATE message IDs per peer without checking or invalidating active source replay tickets.
- [ ] `internal/component/bgp/reactor/reactor_notify.go` (`notifyOneMessage`) - calls `peer.acceptedReceive(messageID)` before RS fast-path forwarding and delivery worker enqueue, and decodes inbound `IsEOR()` markers; performs no active replay-ticket invalidation.
- [ ] `internal/component/bgp/reactor/policy_reload.go` (`drainReceiveStore`) - waits for `store.Process.DrainEventsApplied(ctx)` with no locks held.
- [ ] `internal/component/plugin/process/delivery.go` (`DrainEventsApplied`) - waits for lossless application of every prior event admitted to the process and retains the first delivery failure stickily.
- [ ] `internal/component/bgp/reactor/recovery_owed.go` (`recoveryWorker.decide`) & `internal/component/bgp/reactor/relay_recovery.go` (`recoveryAdmission.admit`) - settles owed destination keys after source departure or contested announcements; its convergence contract is not a strict stale-response rejection guard for single-path replay.
- [ ] `internal/component/bgp/reactor/reactor_api_relay.go` (`relayStoredRoutes`, `relayUseOriginalRetirement`), `internal/component/bgp/reactor/relay_bound.go` (`RelayStoredRouteBound`, `boundForwardStage`), `internal/component/bgp/reactor/relay_cold_source.go` (`coldBoundRelaySource`), `internal/component/bgp/reactor/relay_retire_original.go` (`retireOriginalStoredRoute`) - already enforce authenticated bound destination flush (`tryDispatchBound` + `writeSelectedItem`), cold source cut/eligibility polling, and exact-`MsgID` retirement; `retireOriginalStoredRoute` refuses `MsgID == 0`, so missing-path withdrawals from `replayPathCommand` fail instead of safely retiring unchanged slots.
- [ ] `internal/component/bgp/reactor/forward_validation.go` (`forwardUpdateCore`, `forwardValidationWire`) - acquires `aigp.dispatch` before `validationForwardMu` and partitions UPDATEs by current validation verdict.
- [ ] `internal/component/bgp/reactor/forward_pool.go` (`tryDispatchBound`, `dispatchOverflow`) - admits bound carriers and overflow items into per-destination worker FIFOs.
- [ ] `internal/component/bgp/plugins/rs/server_validation.go` (`validationChanged`, `replayValidation`), `internal/component/bgp/plugins/rs/source_policy.go` (`settleSource`), `internal/component/bgp/plugins/rs/retained_settlement.go` (`settleRetainedEvents`), & `internal/component/bgp/plugins/rs/target_snapshot.go` (`relayToTarget`) - RS runs `replayValidation` synchronously on the live per-source worker (`rs.workers`) using two-step `ribevents.RelayReplayPath`; `settleRetainedEvents` currently joins `rs.workers.settleAll(ctx)` alone, which covers validation only because validation rides on `rs.workers`.
- [ ] `internal/component/bgp/plugins/rr/validation.go` (`validationQueue`, `startValidation`, `runValidation`, `settleValidation`, `replayValidation`) & `internal/component/bgp/plugins/rr/actor.go` (`relayToPeer`) - RR already runs validation replay on a dedicated coalescing joined worker, but still invokes uncoordinated two-step `ribevents.RelayReplayPath`.
- [ ] `internal/component/plugin/server/dispatch_registry.go` (`engineOps`) & `internal/component/plugin/server/dispatch_cached_bound.go` (`relayStoredRouteRequest`, `cachedWriteOwner`) & `internal/core/ipc/yang/ze-plugin-engine.yang` - single registry wiring JSON, Direct, and typed DirectBridge engine ops with `BusMessage` authorization and `cancellationScope`.

**Behavior to preserve:**
- Normal live forwarding FIFO order, zero-copy wire forwarding, and native RS pending gates (`fwdPool.dispatchOverflow` / `tryDispatchBound`).
- Unrelated destination traffic and cold recovery (`recoveryWorker`) progress while any single-path replay query is paused.
- Existing `request bgp adj-rib-in replay-path` 7-argument CLI grammar and `ReplayPage` JSON structure, existing `ze-plugin-engine:relay-stored-route` wire contract for peer-up and FlowSpec replay, and existing `bgp-rr` coalescing validation settlement semantics.
- Lock ordering (`aigp.dispatch` before `validationForwardMu`; `writeMu` before `adjOut.mu`) and zero locks held across IPC, event drain, or export execution.
- Lossless engine-to-plugin event delivery (`process-protocol.md` decision of 2026-11-25) and per-op `BusMessage` authorization (`process-protocol.md` decision of 2026-11-23).

**Behavior to change:**
- Add one coordinated, cancellable engine RPC (`ze-plugin-engine:replay-path`, DirectBridge + forked RPC) that registers a short-lived source/destination ticket (bounded to `0..1` active cold query per authenticated calling process) before sampling `receiveCut()` and draining the captured receive store, invalidates matching tickets at the inbound UPDATE/EOR frontier and stickily on any intervening same-key destination `adjRIBOut` decision, admits prepared output through ordinary eligibility/export/ownership machinery without blocking `fwdPool` workers, unregisters by exact ticket identity after releasing locks, and returns explicit `applied` / `superseded` / `refused` / `canceled` outcomes.
- Move `bgp-rs` unicast single-path validation replay off its live per-source forwarding workers onto a dedicated coalescing joined validation worker (mirroring `bgp-rr`), joined by `source_policy.go` (`settleSource`), `retained_settlement.go` (`settleRetainedEvents`), and shutdown, while keeping FlowSpec `parkValidation` (`rs/server_validation.go:90-175`) on `rs.workers` so FlowSpec rules remain ordered behind per-source `batch.processed` unicast UPDATEs; switch both `bgp-rs` and `bgp-rr` unicast single-path validation replay to `Plugin.ReplayPath`.
- Make `adj_rib_in.replayPathCommand` fail closed when `r.terminal != nil` and preserve `stored.MsgID` on retained `ImportFiltered` / `sourcePolicyDeniedLocked` withdrawals while leaving `MsgID: 0` strictly for genuinely absent paths.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Bound destination stored-route relay and joined flush | `internal/component/bgp/reactor/relay_bound.go` (`RelayStoredRouteBound`, `boundForwardStage`), `internal/component/plugin/server/dispatch_cached_bound.go` (`cachedWriteOwner`, `relayStoredRouteRequest`) | Authenticates calling `plugin.SelectedOwner`, binds exact `(DestinationOwner, DestinationSession)` + finite `deadline-ms`, dispatches via `tryDispatchBound`, and joins final write under `writeMu` | Extends: reuses `cachedWriteOwner`, `boundForwardStage`, `tryDispatchBound`, and `writeSelectedItem`, adding the short-lived `replayPathTicket` check under `writeMu` + `adjOut.mu` |
| Received UPDATE publication frontier | `internal/component/bgp/reactor/receive_publication.go` (`Peer.acceptedReceive`, `Peer.receiveCut`, `receivePublicationCut.wait`), `internal/component/bgp/reactor/reactor_notify.go` (`notifyOneMessage`) | Records monotonic accepted vs completed UPDATE IDs per peer before forwarding/delivery and lets cold readers wait for publication | Extends: `Peer.acceptedReceive` advances the frontier first and invalidates matching active source replay tickets (atomic zero-cost fast-path when none are active), and `notifyOneMessage` invalidates matching source tickets on inbound `IsEOR()` retirement before import/projection/selection/forwarding |
| Applied-event drain for receive store | `internal/component/bgp/reactor/policy_reload.go` (`drainReceiveStore`), `internal/component/plugin/process/delivery.go` (`Process.DrainEventsApplied`) | Drains all previously admitted events on a captured `*process.Process` without holding reactor locks, failing closed on delivery error or process exit | Extends: called directly by the reactor's coordinated `ReplayPath` after `receivePublicationCut.wait` on the exact captured store process |
| Final `adjRIBOut` ownership and original-source retirement | `internal/component/bgp/reactor/adj_rib_out.go` (`adjRIBOut`), `internal/component/bgp/reactor/session_ownership.go` (`beginAdjOut`, `adjOutWrite.allow`, `applyStaged`), `internal/component/bgp/reactor/relay_retire_original.go` (`retireOriginalStoredRoute`) | Serializes all destination path installs, replacements, withdrawals, recovery decisions, selected outputs, and exact-`MsgID` retirements under `writeMu` then `adjOut.mu` | Extends: attaches active per-key destination replay tickets to `adjRIBOut` with sticky invalidation on any intervening same-key write/decision/reset, and permits ticket-validated absent-path (`MsgID: 0`) retirement for exact `(SourceOwner, SourceConnectionID, PathID)` only |
| Engine RPC dispatch registry and cancellable cold RPCs | `internal/component/plugin/server/dispatch_registry.go` (`engineOps`), `pkg/plugin/sdk/sdk_emit_applied.go` (`EmitEventApplied`), `pkg/plugin/rpc/mux_cancel.go` (`CallRPCCancellable`), `internal/core/ipc/yang/ze-plugin-engine.yang` | Declares each plugin-to-engine RPC once in `engineOps` with `BusMessage`, `cancellationScope`, and shared `handle`; cold cancellable ops (`EmitEventApplied`) call `callEngineWithResult` on DirectBridge and `CallRPCCancellable` on socket without adding a hot-path bridge slot | Extends: adds one `engineOps` entry for `ze-plugin-engine:replay-path` (`BusMessage: busMsgBGPUpdate`), its YANG RPC, `pkg/plugin/rpc/replay_path.go`, and `pkg/plugin/sdk/sdk_replay_path.go` (`Plugin.ReplayPath`) so both transports run one evaluator |
| Single-path receive-store query | `internal/component/bgp/plugins/adj_rib_in/rib_replay_path.go` (`replayPathCommand`), `internal/core/bgp/ribevents/replay.go` (`ReplayPathCommand`, `RelayReplayPath`) | Answers one named `(source, owner, connectionID, family, prefix, pathID)` path as a one-route `ReplayPage` | Extends: adds `r.terminal != nil` fail-closed check and preserves `stored.MsgID` on retained policy/import-filtered withdrawals; invoked from the reactor's coordinated `ReplayPath` on the captured store process; keeps `RelayReplayPath` for direct callers |
| Coalescing joined validation worker | `internal/component/bgp/plugins/rr/validation.go` (`validationQueue`, `startValidation`, `runValidation`, `settleValidation`) | Coalesces `ValidationRoute` notifications off the SDK callback loop, relays on a dedicated worker, and joins on source-policy phases, retained cleanup (`rr/source_cleanup.go`), and shutdown | Extends: `bgp-rr` switches its unicast replay call to `Plugin.ReplayPath`; `bgp-rs` adopts the exact same coalescing joined validation worker pattern (`rs/validation_worker.go`), joined from `rs/source_policy.go` (`settleSource`), `rs/retained_settlement.go` (`settleRetainedEvents`), and shutdown |
| RS retained-event cleanup settlement | `internal/component/bgp/plugins/rs/retained_settlement.go` (`settleRetainedEvents`) | Joins departures, `rs.workers.settleAll(ctx)`, pending downs, replays, and active output under the applied request's work deadline before removing membership and releasing empty source leases | Extends: joins `rs.settleValidation(ctx)` alongside `rs.workers.settleAll(ctx)` (mirroring `rr/source_cleanup.go:71`) so queued unicast validation replays finish before cleanup mutates membership or releases leases |
| Destination FIFO admission | `internal/component/bgp/reactor/forward_pool.go` (`fwdPool.dispatchOverflow`, `fwdPool.tryDispatchBound`) | Admits prepared forwarding groups and bound carriers into per-destination worker FIFOs without stalling unrelated destinations | Extends: used under the short source-ticket publication check to enqueue prepared single-path replay output with no blocking placeholder on forward workers |
| Cold recovery worker | `internal/component/bgp/reactor/recovery_owed.go` (`recoveryWorker`), `internal/component/bgp/reactor/relay_recovery.go` (`recoveryAdmission.admit`) | Re-elects replacement routes or withdrawals for owed destination keys | Does not apply as the stale-replay guard: recovery is an eventual convergence contract, not a strict per-query rejection fence; its decisions participate in sticky destination-ticket invalidation on `adjRIBOut` |
| Cold bound source polling | `internal/component/bgp/reactor/relay_cold_source.go` (`coldBoundRelaySource`) | Polls `LookupEligibilityRequest`/`LookupFlowSpecRequest` after `receiveCut().wait` for `RelayStoredRouteBound` | Does not replace per-query tickets: preserved unchanged for `RelayStoredRouteBound` (peer-up and FlowSpec replay); coordinated `ReplayPath` instead holds source/destination tickets across `receiveCut().wait`, `drainReceiveStore`, `replay-path`, preparation, and final write admission |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "DirectBridge is an in-process optimization of the same protocol, not a second protocol: an external plugin gets the same behavior over RPC." | agrees | `ze-plugin-engine:replay-path` registers one `engineOps` entry serving JSON socket RPC and DirectBridge `DispatchRPC` through the exact same `replayPathRequest` evaluator, and queries the captured receive store over the existing command dispatcher on both transports. |
| `docs/architecture/core-design.md` | 9. Data Flow Summary | `// Design:` page of `reactor_notify.go`, `rs/server.go`; anchored to `adj_rib_out.go`, `session_ownership.go`, `relay_bound.go` | "Receive UPDATE → Assign msg-id → Ingress filter pipeline → Cache WireUpdate+Meta → StructuredEvent dispatched ONCE" | agrees | Moving RS validation replay to a dedicated coalescing worker and invalidating source tickets at `acceptedReceive` before ingress/forwarding preserves the single-dispatch forwarding flow and lock hierarchy (`aigp.dispatch` before `validationForwardMu`; `writeMu` before `adjOut.mu`). |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `reactor_notify.go`, `rs/server.go` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP. Two host-side uses stay accepted, so that mixed setups remain possible once VRFs are added: a `fib kernel` block beside a `fib vpp` block, which programs the Linux route table for the router's own traffic, and `sysctl`, which sets the Linux kernel's own tunables. A `fib kernel` block with no `fib vpp` block beside it is refused, for now." | agrees | Unchanged: this spec touches only BGP single-path replay ordering and does not alter kernel/VPP backend compatibility or commit validation. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `reactor_notify.go`, `rs/server.go` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Unchanged: no data-plane mismatch or configuration validation behavior is altered by this spec. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `reactor_notify.go`, `rs/server.go` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP. The `ze:backend` annotation of `flow-offload` is deleted with theirs; `flow-offload` stays refused on VPP because VPP has no flowtable and the `flowtable` list keeps its `ze:backend "kernel"` annotation." | agrees | Unchanged: VPP firewall verification and `ze:backend` annotations are untouched by BGP single-path replay ordering. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `reactor_notify.go`, `rs/server.go` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`: `interface backend`, `firewall backend` and `traffic control backend` take `kernel` where they took `netlink`, `nft` and `tc`, and each defaults to `kernel`; the `fib` blocks already name `kernel` and `vpp`. The plane a registration declares and the value a `ze:backend` annotation names are the same word. A second implementation on the same plane, such as eBPF, takes a value of its own when it exists. In Thomas's words (voice-transcribed): "should tc and netfilter be renamed to kernel? so we have vpp and kernel?", then "please do it"." | agrees | Unchanged: no data-plane selector or backend registration name is changed. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `reactor_notify.go`, `rs/server.go` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration (`session { next-hop }`). Ze automatically appends `next-hop auto` at the end of the export chain when no earlier export filter has already set a next-hop outcome (`self`, `unchanged`, or an explicit address), so ordinary eBGP rewrites to self while iBGP and route-server clients preserve the received next hop. In Thomas's words (voice-transcribed): "I would think that all the rewrite should be in the prefix export and not under configuration. I believe we should automatically add to the export prefix list the auto at the end of the list if not defined with something else. So if no one, for example, used a self or unchanged, we should automatically change it on eBGP. Because otherwise we have two ways to modify packets on the way out to the peer.", then "Unify into the export chain it is the way I want it."" | agrees | Single-path replay prepares routes through the ordinary `forwardUpdateCore` egress export chain and adds no next-hop knob or bypass. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `reactor_notify.go`, `rs/server.go` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms: `policy { modify <name> { set { next-hop self \| unchanged \| auto \| <ip>; } } }` for matched/conditional rules, and built-in chain references `next-hop:self`, `next-hop:unchanged`, and `next-hop:auto` for peer-wide policy without a wrapper `modify` block. Selected by Thomas on 2026-11-23 ("Option A: Extend policy modify (self\|unchanged\|auto\|<ip>) AND provide built-in next-hop:self / next-hop:unchanged / next-hop:auto chain refs")." | agrees | Unchanged: single-path replay preserves the existing export chain evaluation unchanged. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `reactor_notify.go`, `rs/server.go` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain` (parallel to `loop-detection`), never external plugin RPCs or a `pkg/plugin/rpc.FilterInsertion` tail extension. Config loading appends `next-hop:auto` at the tail of every export chain unless an unconditional `next-hop:self`, `next-hop:unchanged`, or `next-hop:auto` is already present, leaving `Policy.Configured()` false for unconfigured chains; operators override via `next-hop:unchanged`, and `inactive:next-hop:auto` is refused. Selected by Thomas on 2026-11-23 ("Option A: Built-in BGP engine step appended at config compile time (like loop-detection; zero RPC; override via next-hop:unchanged, no inactive:next-hop:auto)")." | agrees | Unchanged: no export chain step or `FilterInsertion` contract is altered. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `reactor_notify.go`, `rs/server.go` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding while the auto-appended trailing `next-hop:auto` acts only when next-hop is still unset. For a whole-UPDATE raw override (`wireOverride`), Ze compares each emitted next-hop field against the received UPDATE (matching `forward_med.go` provenance): trailing `auto` is skipped only when the raw override changed the next-hop bytes or an earlier chain member already selected `unchanged`/`self`/explicit. Selected by Thomas on 2026-11-23 ("Option A: Provenance check on raw overrides (like MED): skip trailing auto only when the raw override changed the next-hop bytes or an earlier member set unchanged/self")." | agrees | Unchanged: single-path replay reuses `forwardUpdateCore` without altering next-hop folding or raw override provenance. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `reactor_notify.go`, `rs/server.go` | "Explicit next-hop addresses in `policy { modify <name> { set { next-hop <ip>; } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH (through `NextHopProfile` and `ValidatePeerGlobalNextHop`) on both export and import chains. Egress-only next-hop modes (`self`, `unchanged`, `auto`), whether written as built-in `next-hop:*` refs or inside `policy { modify }`, are refused on import chains at config load. Selected by Thomas on 2026-11-23 ("Option A: Support IPv4 + IPv6/MP_REACH for explicit next-hop on both export and import; refuse self/unchanged/auto on import at config load")." | agrees | Unchanged: import/export next-hop validation is unaffected. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `reactor_notify.go`, `rs/server.go` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes (static config routes, ExaBGP `announce`, API announcements). Explicit export-chain next-hop actions (`next-hop:self`, `modify { set { next-hop ... } }`) apply uniformly to both forwarded and locally originated routes. Selected by Thomas on 2026-11-23 ("Option A: Trailing next-hop:auto applies to forwarded routes only (preserves static/ExaBGP/API explicit next-hop); explicit next-hop:self / modify next-hop applies to both forwarded and originated routes")." | agrees | Unchanged: single-path replay carries learned routes through the same forwarded export path and never overwrites locally originated routes (AC-2). |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `reactor_notify.go`, `rs/server.go` | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam carrying direction, position, reference and `implied-by` reason so `\| implied` displays every extra chain member alongside the operator's written filter list. In Thomas's words (2026-11-23): "Can you make sure that \| implied show the extra chain members when it displays the filter ?"." | agrees | Unchanged: implied filter publication and `\| implied` display are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `reactor_notify.go`, `rs/server.go` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started, ze runs with its other services, and the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code. Examples are a web certificate name that does not resolve, a looking-glass `server` entry with no certificate to present, and a looking-glass address list that does not parse. Where a service has several endpoints, only the endpoint that cannot be served stays down and the others serve. A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve. In Thomas's words (voice-transcribed): "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; asked about a reload, "reload stay refused"; asked "Should only that endpoint stay down while the others serve", "yes". The reason is that a daemon that does not start brings up no networking, so the operator cannot reach the box to correct it." | agrees | Unchanged: this spec adds no startup refusal or service configuration gate; single-path replay handles unavailable/stopped stores or peers via explicit per-call `refused` outcomes. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `reactor_notify.go`, `rs/server.go` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP "is refused at daemon start", is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix. A commit, a reload and `ze config validate` still refuse such a configuration, by the same verdict as before. Thomas was asked whether the rule that ze always starts replaces the refusal at start, "(a) yes, ze starts, that feature stays off and ze doctor reports the mismatch, while commit and reload still refuse it; (b) no", and answered "2a" (voice-transcribed). The reason is the one of the row above: a daemon that does not start brings up no networking, so the operator cannot reach the box to correct the mismatch." | agrees | Unchanged: startup vs commit/reload VPP/kernel handling is unaffected. |
| `docs/architecture/plugin/rib-storage-design.md` | Validation eligibility | `// Design:` page of `receive_publication.go`, `adj_rib_in/rib_replay_path.go`, `rs/source_policy.go`; modified by this spec | "The internal `replay-path` command takes destination, source address, family, prefix, path identifier, original peer owner and original physical connection. It answers the current path, including pending or ineligible state, as a one-route replay page, and relays nothing: the caller (`bgp-rs`, `bgp-rr`) relays it under its own send grant to the reactor's validation gate for reconciliation, because the operator gives the store no `send [ update ]` (`ribevents.RelayReplayPath`). An absent path uses `StoredRoute.Withdraw`; every retained path carries its original `MsgID`." | departs | Departs from the two-step caller-relayed path: for RS/RR unicast validation reconciliation, the engine itself now queries the captured receive store (`replay-path`) and relays the ticket-validated answer inside the new 11th wire-reaching engine RPC (`ze-plugin-engine:replay-path`) under the calling plugin's own `bgp:update` send grant, rather than `bgp-rs`/`bgp-rr` calling `ribevents.RelayReplayPath` in two uncoordinated steps; `replayPathCommand` also fails closed on `r.terminal != nil` and preserves `stored.MsgID` on retained policy/import-filtered withdrawals. |
| `docs/architecture/behavior/peer-lifecycle.md` | TL;DR | `// Design:` page of `receive_publication.go`; anchored to `reactor_notify.go` | "A peer outlives its sessions, so the `Peer` also carries the two counters that fence its forwarded routes across them." | agrees | Active source replay tickets capture exact `(SourceOwner, SourceConnectionID, generation)` and are invalidated on session generation change, EOR retirement, and peer teardown, preserving peer-lifecycle fencing unchanged. |
| `docs/architecture/api/process-protocol.md` | Accepted redistribution at BGP input | `// Design:` of `dispatch_registry.go`, `relay_bound.go`, `relay_retire_original.go`; anchored to `ze-plugin-engine.yang`, `rib_replay_path.go`; modified by this spec | "Validation-triggered `request bgp adj-rib-in replay-path` takes destination, source address, family, prefix, path ID, original peer owner and original connection ID. The last two come from the original `ValidationRoute`; the receive store never substitutes a sibling's path when that original is absent." | agrees | Preserves the exact `replay-path` receive-store contract and adds `ze-plugin-engine:replay-path` as a cancellable, authenticated engine operation with identical DirectBridge and JSON socket semantics, per-process `0..1` concurrency bound, and explicit `applied`/`superseded`/`refused`/`canceled` outcomes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `adj_rib_in/rib_replay_path.go`, `dispatch_registry.go` | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | `ze-plugin-engine:replay-path` declares `BusMessage: busMsgBGPUpdate` in `engineOps` and authorizes every call against the authenticated calling process's compiled filter for `bgp:update` to the destination peer. |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `adj_rib_in/rib_replay_path.go`, `dispatch_registry.go` | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed network event losslessly" | agrees | Unchanged: no event-delivery queue is made lossy; `DrainEventsApplied` relies on lossless ordered event delivery to the receive store, and RS's coalescing validation worker coalesces `ValidationRoute` keys inside `bgp-rs` after lossless SDK delivery. |
| `docs/architecture/bgp/structural-forwarding.md` | Receive validation and cache changes | `// Design:` page of `rs/server_validation.go`, `rr/validation.go`; modified by this spec | "`validationChanged` enqueues route keys on the route server's existing source workers. Each worker flushes its buffered live UPDATEs before asking Adj-RIB-In for `replay-path`, which answers the current retained path or an explicit withdrawal for a removed path; the worker relays that answer itself, under the route server's own send grant." | departs | Departs for unicast validation replay: `rs.validationChanged` moves unicast route keys off `rs.workers` onto a dedicated coalescing joined validation worker (`rs/validation_worker.go`) that calls `Plugin.ReplayPath` (`ze-plugin-engine:replay-path`), eliminating live source-worker blocking and uncoordinated two-step relay; FlowSpec `parkValidation` (`rs/server_validation.go:90-175`) explicitly stays on `rs.workers` to preserve per-source `batch.processed` ordering. |
| `docs/architecture/update-building.md` | Bound cache and stored replay completion | `// Design:` page of `adj_rib_out.go`, `session_ownership.go`; modified by this spec | "An owned stored withdrawal matches only the current acknowledged SENT slot's original source owner, physical connection, receipt when supplied, native key, received path identifier and message generation. It does not ask revoked import policy for announce permission. Message zero is not withdrawal authority." | departs | Departs specifically for ticket-validated absent-path (`MsgID: 0`) withdrawals inside coordinated `ze-plugin-engine:replay-path`: while unticketed `MsgID == 0` remains refused in `retireOriginalStoredRoute`, an active uninvalidated source/destination `replayPathTicket` grants narrow withdrawal authority to retire an exact `(SourceOwner, SourceConnectionID, PathID)` slot under `writeMu` + `adjOut.mu` (sparing foreign, local, and `adjOutSelected` slots) when no intervening source or destination change occurred. |
| `docs/architecture/update-building.md` | Design decisions | `// Design:` page of `adj_rib_out.go`, `session_ownership.go` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in (`session { flowspec-redirect-next-hop true; }`, default `false`), written automatically by `ze exabgp migrate` when a migrated neighbor uses Simpson actions or serves an API process on a FlowSpec family" | agrees | Unchanged: FlowSpec MP_REACH next-hop emission gating is untouched by unicast single-path replay ordering. |
| `docs/architecture/api/architecture.md` | Data Flow: Config to Delivery | anchored to `reactor_notify.go`; modified by this spec | "A validation change takes the same route: the owner reads the path's current state (`request bgp adj-rib-in replay-path`, a one-route page) and relays it itself." | departs | Departs in two related ways on this section: adds `ze-plugin-engine:replay-path` as the 11th wire-reaching command sharing `filterPermittedPeers` (alongside the existing ten, including `forward-cached` and `relay-stored-route`), and moves RS/RR unicast validation replay from two-step caller-relayed `replay-path` + `relay-stored-route` to engine-coordinated `ze-plugin-engine:replay-path` judged on the calling plugin's own compiled `bgp:update` filter. |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `reactor_notify.go` | "When `\| implied` modifies an existing config line (such as inserting automatic members into a `filters [ ... ];` list), it keeps the line intact and places an inline `# implied: ...` comment on the same line after the statement naming what was added and why, rather than placing a comment only above the line or splitting the list across multiple lines. In Thomas's words (2026-11-23): "No, it should be on the same line and say what was added"." | agrees | Unchanged: `\| implied` formatting is untouched by single-path replay ordering. |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `reactor_notify.go` | "Everything on the bus is a participant named by its configuration path. A participant registers the messages it sends and receives, events and commands alike, and with nothing written that registration is what runs" | agrees | Unchanged: `bgp-rs`, `bgp-rr`, and `bgp-adj-rib-in` keep their registered participant paths and message sets; `ze-plugin-engine:replay-path` carries `bgp:update`. |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `reactor_notify.go` | "A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds to them. Present and empty means nobody" | agrees | Unchanged: compiled bus filter `send > to` semantics govern `ze-plugin-engine:replay-path` identically to `relay-stored-route`. |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `reactor_notify.go` | "A `receive > from` list limits who may address a participant. Absent means everybody; present and empty means nobody" | agrees | Unchanged: `receive > from` bus filter semantics are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `reactor_notify.go` | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant: absent means everything declared, empty means nothing. The bus enforces them when it receives the message" | agrees | `engineOps` enforces `bgp:update` against the calling participant's compiled `send > allow` list at the engine boundary. |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `reactor_notify.go` | "What is written on the participant and what is written in the `bus` section compile into one filter per participant. A disagreement between the two places, or between an allow-list and a destination on one participant, is refused at commit naming both lines" | agrees | Unchanged: bus filter compilation and commit conflict checks are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `reactor_notify.go` | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner. A plugin that must not duplicate another limits itself" | agrees | Unchanged: no bus-level role arbitration is added; destination `adjRIBOut` sticky invalidation arbitrates wire ownership per destination slot. |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `reactor_notify.go` | "One display shows every registered default beside what the operator wrote, the defaults a written list replaced, and the line that produced each effective entry" | agrees | Unchanged: bus effective-entry display is untouched. |
| `docs/architecture/forward-congestion-pool.md` | Invariant | anchored to `relay_bound.go` | "Work from an ended source session is different: it is no longer a current route and is discarded before writing." | agrees | Single-path replay enqueues through `tryDispatchBound` / `dispatchOverflow` with no blocking placeholder on forward workers, discarding ended or superseded source work before writing while keeping unrelated destination traffic flowing. |
| `docs/architecture/memory/lifetime-contracts.md` | TL;DR | anchored to `reactor_notify.go` | "On the hot path Ze **borrows** bytes (zero-copy slices) rather than copying them." | agrees | Active source/destination replay tickets retain only compact scalar keys and pointers, never borrowed receive-buffer slices; hot-path `acceptedReceive` reads an atomic counter without allocating or copying. |
| `docs/architecture/bgp/replay-cursor.md` | What it buys | anchored to `session_ownership.go` | "A stale command cannot overwrite a later advertisement." | agrees | Sticky destination ticket invalidation on `adjRIBOut` extends this exact guarantee to delayed single-path validation replays, including absence ABA cycles. |
| `docs/architecture/api/ipc_protocol.md` | Answer Protocol | anchored to `ze-plugin-engine.yang`, `dispatch_registry.go` | | silent | `ze-plugin-engine:replay-path` uses standard single-line `#<id> <method> <json>` / `#<id> ok <json>` RPC framing well below `MaxMessageSize` and does not change record-answer protocol framing. |
| `docs/architecture/api/wire-format.md` | Transport | anchored to `ze-plugin-engine.yang` | | silent | Covers newline-delimited transport framing and method naming conventions, which `ze-plugin-engine:replay-path` follows unchanged without altering wire framing. |
| `docs/architecture/config/yang-config-design.md` | API Schemas: `ze-bgp-api.yang` and `ze-*-cmd.yang` | anchored to `ze-plugin-engine.yang` | "An rpc no node reaches and a notification declare their wire method with `ze:method`. This includes the plugin IPC protocol in `internal/core/ipc/yang/` and operations registered by a subsystem, such as BGP source leases. The declaration publishes the exact method a plugin sends without adding an operator command." | agrees | `rpc replay-path` in `internal/core/ipc/yang/ze-plugin-engine.yang` declares `ze:method "ze-plugin-engine:replay-path"` with no CLI command node, satisfying the command contract gate without exposing an operator command. |
| `docs/architecture/rib/unified-locrib.md` | Owner requirement: internal and external system RIB | anchored to `dispatch_registry.go`, `session_ownership.go` | | silent | Governs system-RIB (FIB) cross-source best-path election; this spec governs BGP peer-to-peer single-path validation replay in RS/RR and leaves unified Loc-RIB untouched. |
| `docs/architecture/behavior/fsm.md` | States | anchored to `reactor_notify.go` | | silent | Governs RFC 4271 BGP FSM state transitions; this spec leaves FSM states and transitions unchanged and only invalidates active replay tickets when a session tears down or receives UPDATE/EOR. |
| `docs/architecture/bgp/egress-attribute-rules.md` | The two rules | anchored to `reactor_notify.go`, `session_ownership.go` | | silent | Governs egress attribute stripping/mutation order inside `forwardUpdateCore`; single-path replay reuses `forwardUpdateCore` unchanged. |
| `docs/architecture/exabgp-bridge.md` | The bridge translates in two directions | anchored to `reactor_notify.go` | | silent | Governs the ExaBGP compatibility wrapper (`ze exabgp plugin`); single-path replay ordering touches neither ExaBGP translation nor wrapper delivery. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | anchored to `reactor_notify.go` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper; the bridge config section and the internal bridge mode do not exist" | agrees | Unchanged: ExaBGP wrapper endpoints and bus configuration are untouched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | anchored to `reactor_notify.go` | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready` using Ze's positional counted wire grammar (`upd <flags> <local-as> <remote-as> <conn-id> <n>:<peer> <n>:<local> <n>:<router-id> <n>:<extra-addpath> <n>:<b64-body>`, zero key names, `0:` when absent) over pooled `WriteBatchFrame` `MuxConn` batching while keeping low-frequency control/session events as JSON; `ze exabgp plugin` renders hot IPv4/IPv6 unicast UPDATEs directly into a `[]byte` buffer from wire bytes and falls back to the wire-backed `Event` renderer for non-unicast families and error cases" | agrees | Unchanged: `FormatBase64` positional UPDATE delivery and `ze exabgp plugin` rendering are untouched. |
| `docs/architecture/meta/role.md` | Keys Set | anchored to `reactor_notify.go` | | silent | Governs RFC 9234 `src-role` route metadata; single-path replay preserves existing `relayRebuiltMeta` and OTC egress handling unchanged. |
| `docs/architecture/mrt.md` | Packages | anchored to `reactor_notify.go` | | silent | Governs MRT table dump and BGP4MP message capture; raw wire observation in `reactor_notify.go` is unchanged. |
| `docs/architecture/buffer-architecture.md` | Architecture Overview | anchored to `adj_rib_out.go`, `session_ownership.go`, `rs/server.go` | | silent | Governs pooled buffer allocation and zero-copy iterators; single-path replay reuses existing read-buffer pools via `buildRelayUpdate` and adds no new buffer pool or copy on the hot path. |
| `docs/architecture/api/update-syntax.md` | Overview | anchored to `session_ownership.go` | | silent | Governs text `send bgp ... update text` grammar; this spec does not add or modify text update syntax. |
| `docs/architecture/bgp/on-demand-origination.md` | The decisions | anchored to `session_ownership.go` | | silent | Governs on-demand local route origination; single-path replay preserves local originations untouched (AC-2) and does not change origination semantics. |
| `docs/architecture/testing/interop.md` | The suites, one per protocol area | anchored to `session_ownership.go` | | silent | Governs Docker interop suite layout; this spec makes no wire-visible BGP protocol change and requires no new Docker interop scenario. |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `session_ownership.go` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires (`Suite.KernelCapabilities` unioned with selected `ScenarioPlan.KernelCapabilities`); suites whose selected scenarios require none run without unrelated kernel features (such as SRv6 or IPsec)" | agrees | Unchanged: Docker interop capability checks are untouched. |
| `docs/architecture/api/commands.md` | Overview | anchored to `rs/server.go` | "Request bodies and plugin RPC payloads do not carry identity fields. Caller identity is injected only by trusted transport wiring." | agrees | `ReplayPathInput` carries no caller-identity field; the engine derives caller identity strictly from the authenticated `*process.Process` (`proc.SelectedOwner()`). |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `rs/server.go` | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | Unchanged: no CLI command path or pipe grammar is added or changed. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `rs/server.go` | "A command may override any generic pipe operation that acts on its data, as long as the answer keeps the generic's data format: every data operator of the catalog is overridable, each held to its generic's answer shape; a format, paging, `save` and `log` are the data format or its display, and stay the generic's. In Thomas's words: "I believe it should be possible to overwrite more command as long as their data format is not changed."" | agrees | Unchanged: pipe override semantics are unaffected. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `rs/server.go` | "A pipe operation works on the answer of the command before it. It may narrow the answer, extend it, transform it, or deliver it somewhere, such as saving it to a file. It never changes what the command does" | agrees | Unchanged: no pipe operation behavior is changed. |
| `docs/architecture/api/text-parser.md` | Current Parser | anchored to `rs/server.go` | | silent | Governs `textparse` tokenization of legacy text events; single-path replay uses structured `ValidationRoute` events and JSON/DirectBridge `ze-plugin-engine:replay-path`. |
| `docs/architecture/doctor-and-health-checks.md` | The runtime phase: checks only the daemon runs | anchored to `rs/server.go` | | silent | Governs `ze doctor` check registration and phases; this spec introduces no new doctor check or doctor code. |
| `docs/architecture/plugin/plugin-system.md` | RS cleanup admission and settlement | `// Design:` page of `rs/retained_settlement.go`; anchored to `rs/server.go`, `rs/retained_settlement.go` | "Its combined settlement function uses the applied request's work deadline to join departures, UPDATE/validation workers, superseded replay lifetimes and actual captured output. It changes removed membership and releases empty source leases only after those joins succeed." | agrees | `rs/retained_settlement.go` (`settleRetainedEvents`) is extended to join `rs.settleValidation(ctx)` alongside `rs.workers.settleAll(ctx)` under the applied request's work deadline (mirroring `rr/source_cleanup.go:71`), so moving RS unicast validation replay to `rs/validation_worker.go` preserves complete UPDATE and validation worker settlement before membership removal or lease release. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | anchored to `rs/server.go` | "With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop, and validates against its declaration" | agrees | Unchanged: query-mode external plugin declaration validation is untouched. |
| `docs/guide/route-reflection.md` | Forwarding and Destination Election | anchored to `adj_rib_in/rib_replay_path.go`, `rs/server_validation.go`, `rr/validation.go`; modified by this spec | "The route reflector also reconciles retained unicast paths on validation changes. It coalesces notifications before requesting replay, so a receive-store callback never waits for an RPC into that same store." | agrees | Extends the same coalescing worker and stale-replay suppression behavior to `bgp-rs` and documents it alongside `bgp-rr` in the route-reflection guide. |
| `docs/plugin-development/protocol.md` | Runtime RPCs (Plugin to Engine) | anchored to `ze-plugin-engine.yang`; modified by this spec | "Plugins call the engine during runtime through these SDK methods:" | agrees | Adds `ze-plugin-engine:replay-path` (`Plugin.ReplayPath`, `ReplayPathInput`, `ReplayPathOutput`) to the Runtime RPCs table beside `relay-stored-route` and `select-routes`. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `bgp-rib/validation-change` event delivered to `bgp-rs` (`rs.validationChanged`) or `bgp-rr` (`rr.validationChanged`).
- Coalesced `ribevents.ValidationRoute` keys are picked up by the plugin's dedicated joined validation worker (`rs/validation_worker.go` or `rr/validation.go`), which calls `sdk.Plugin.ReplayPath(ctx, rpc.ReplayPathInput)` over DirectBridge (internal) or `#<id> ze-plugin-engine:replay-path <json>` (forked RPC).

### Transformation Path
1. **Authenticate and admit (`dispatch_replay_path.go`, `engineOps`):** validate `ReplayPathInput` (non-zero `DestinationOwner`, `DestinationSession`, `SourceOwner`, `SourceConnectionID`, valid `Destination`/`Source` IPs, simple prefix `Family`/`Prefix`, positive finite `DeadlineMS`), check `proc.RequirePeerDeclarations()`, check `checkEngineOpBusSend(s, proc, busMsgBGPUpdate)`, capture `plugin.SelectedOwner` via `cachedWriteOwner`, and hand off to `reactor.ReplayPath`.
2. **Register short-lived ticket before cut (`replay_path_ticket.go`):** enforce the `0..1` active cold single-path query bound per authenticated calling process incarnation (returning explicit `refused` busy outcome if already active); resolve the exact source peer/session `(SourceOwner, SourceConnectionID)` and exact destination peer/session `(DestinationOwner, DestinationSession)` (returning `refused` if retired or mismatched); compute the destination `adjOutKey` (`fwdPathKey` for family + prefix + destination ADD-PATH mode); register the ticket on the reactor's caller map, the source peer's ticket list under `source.replayTicketMu`, and the destination `adjRIBOut.replayTickets[key]` under `dest.adjOut.mu`; sample `cut := source.receiveCut()` and capture the exact receive-store `*process.Process` registered for `request bgp adj-rib-in replay-path`; release all locks immediately.
3. **Inbound frontier invalidation (`reactor_notify.go`, `peer.go`):** every original received UPDATE on a peer advances `peer.acceptedReceive(messageID)` BEFORE acquiring `peer.replayTicketMu` to invalidate matching active source tickets (before import policy, projection, selection, or forwarding). This covers announcements, unheld withdrawals, EOR retirement (`IsEOR` for the ticket's family), and session generation change / peer teardown.
4. **Lock-free cut wait, store drain, and query (`replay_path_ticket.go`, `rib_replay_path.go`):** holding NO reactor, session, or `adjOut` locks, wait on `cut.wait(ctx)`, call `drainReceiveStore(ctx, capturedStore)` (`capturedStore.Process.DrainEventsApplied(ctx)`), verify the captured store process is unchanged and running (refusing if reconnected or stopped), and dispatch `request bgp adj-rib-in replay-path` to that exact captured store process. `replayPathCommand` fails closed on `r.terminal != nil`, returns retained `StoredRoute` with its original `MsgID` (including retained `ImportFiltered` / `sourcePolicyDeniedLocked` withdrawals), or an absent-path withdrawal (`Withdraw: true`, `MsgID: 0`).
5. **Prepare and verify source ticket before destination FIFO enqueue (`replay_path_ticket.go`, `relay_bound.go`):** prepare the answered `StoredRoute` through the ordinary eligibility/export/ownership machinery (`forwardUpdateCore` / `boundForwardStage`, preserving `aigp.dispatch` before `validationForwardMu` and holding no locks across export IPC). Under `source.replayTicketMu`, verify `!ticket.sourceInvalidated` and that source/caller/destination remain current; if invalidated, release staged items and return `superseded`. Enqueue the bound target write onto the destination's existing FIFO (`fwdPool.dispatchOverflow` / `tryDispatchBound`) with NO blocking placeholder on the forward worker so unrelated traffic and cold recovery progress freely.
6. **Final write admission under sticky destination ticket (`session_ownership.go`, `adj_rib_out.go`, `relay_bound.go`, `relay_retire_original.go`):** any intervening decision touching `adjOut` for that destination key (live forwarded announcement/withdrawal, foreign/local takeover, validation withdrawal, `adjOutSelected` write/retirement, `recoveryAdmission` write/withdrawal, or `adjOut.clearRoutes()` on session reset) stickily sets `destInvalidated = true` on every active destination ticket for that key — defeating announce/withdraw/absence ABA. When the bound target write reaches final admission under `writeMu` then `adjOut.mu`, it checks `ticket.sourceInvalidated`, `ticket.destInvalidated`, and `stage.current`: if invalidated, it writes nothing and reports `superseded`; if valid and absent-path withdrawal (`Withdraw: true`, `MsgID: 0`), it retires only an existing slot owned by exact `(SourceOwner, SourceConnectionID, PathID)` (sparing foreign, local, and `adjOutSelected` slots); if valid and announcement or retained-denied withdrawal, it writes through `writeSelectedItem` and flushes.
7. **Exact-identity cleanup and explicit completion receipt (`replay_path_ticket.go`, `dispatch_replay_path.go`):** on every exit path (defer after all locks are released), unregister the ticket from the caller map, source peer list, and destination `adjOut.replayTickets` strictly by exact ticket identity (`existing == ticket`) so stale cleanup never removes a successor ticket. Return `ReplayPathOutput{Completed: true, DeadlineMS: input.DeadlineMS, Outcome: applied|superseded|refused|canceled, Reason: ...}`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `bgp-rs` / `bgp-rr` coalescing worker → Engine | `sdk.Plugin.ReplayPath` (`DirectBridge` internal; `#<id> ze-plugin-engine:replay-path <json>` forked) | No |
| Engine (`reactor.ReplayPath`) → captured `bgp-adj-rib-in` | `Process.DrainEventsApplied` + `Dispatcher.ForwardToPlugin` (`request bgp adj-rib-in replay-path`) | No |
| Engine (`reactor.ReplayPath`) → destination FIFO & writer | `boundForwardStage` → `fwdPool.tryDispatchBound` / `dispatchOverflow` → `writeMu` → `adjOut.mu` | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/`, `pkg/`, `docs/`, and `test/` for `ReplayPathCommand`, `replay-path`, `RelayStoredRoute`, `MethodRelayStoredRoute`, `MethodSelectRoutes`, and `ze-plugin-engine:` RPC declarations (`internal/core/ipc/yang/ze-plugin-engine.yang`, `internal/component/plugin/server/dispatch_registry.go`). Positive controls confirmed: `internal/core/bgp/ribevents/replay.go` (`ReplayPathCommand`, `RelayReplayPath`), `internal/component/bgp/plugins/adj_rib_in/rib_replay_path.go` (`replayPathCommand`), `internal/component/bgp/plugins/rs/server_validation.go`, `internal/component/bgp/plugins/rr/validation.go`, `internal/component/plugin/server/dispatch_cached_bound.go` (`relayStoredRouteRequest`), `test/plugin/bgp-rs-rpki-revalidate-relay-forked.ci`, and `test/plugin/bgp-rr-rpki-revalidate-relay.ci`. No shell, Python, or embedded script produces or parses `ze-plugin-engine:replay-path` or `request bgp adj-rib-in replay-path`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `ze-plugin-engine:replay-path` (new JSON RPC over socket and DirectBridge `DispatchRPC`) | writer (request) / reader (response) | `pkg/plugin/sdk/sdk_replay_path.go` (`Plugin.ReplayPath`), called by `internal/component/bgp/plugins/rs/validation_worker.go` and `internal/component/bgp/plugins/rr/validation.go`; external third-party plugins over JSON socket | New YANG RPC in `internal/core/ipc/yang/ze-plugin-engine.yang`, new DTOs in `pkg/plugin/rpc/replay_path.go`, mirroring cold cancellable RPC pattern in `pkg/plugin/sdk/sdk_emit_applied.go` (`callEngineWithResult` on DirectBridge, `CallRPCCancellable` on socket) | Change (add): encodes `ReplayPathInput` with explicit destination/source/path/deadline fields and decodes `ReplayPathOutput` (`applied`/`superseded`/`refused`/`canceled`); proven on both DirectBridge and forked RPC in unit and `.ci` tests |
| `ze-plugin-engine:replay-path` (new JSON RPC over socket and DirectBridge `DispatchRPC`) | reader (request) / writer (response) | `internal/component/plugin/server/dispatch_replay_path.go` (`opReplayPath`, `replayPathRequest`, `replayPathCancellationScope`) wired in `internal/component/plugin/server/dispatch_registry.go` (`engineOps`) | Single `engineOps` entry (`BusMessage: busMsgBGPUpdate`, `cancellationScope`, `handle`; no `typedWire` slot) driving both JSON socket and DirectBridge `DispatchRPC` | Change (add): validates `ReplayPathInput`, checks `bgp:update` send grant on calling process, delegates to `reactor.ReplayPath`, encodes `ReplayPathOutput` |
| `request bgp adj-rib-in replay-path` (`ReplayPage` JSON answer) | writer | `internal/component/bgp/plugins/adj_rib_in/rib_replay_path.go` (`replayPathCommand`) | Existing 7-argument command registered in `adj_rib_in/rib.go` and routed by `adj_rib_in/rib_commands.go` | Preserve wire shape, tighten truthfulness: keep exact 7-arg grammar and `ReplayPage` JSON fields; fail closed on `r.terminal != nil`; preserve `stored.MsgID` on `ImportFiltered` and `sourcePolicyDeniedLocked` withdrawals while keeping `MsgID: 0` for absent paths |
| `request bgp adj-rib-in replay-path` (`ReplayPage` JSON answer) | reader | `internal/component/bgp/reactor/replay_path_ticket.go` (`queryCapturedReceiveStore`), `internal/core/bgp/ribevents/replay.go` (`RelayReplayPath`), direct command tests (`rfc7947_filtered_received_test.go`, `rfc7947_filtered_selection_test.go`, `draft_ietf_sidrops_aspa_verification_rib_aspa_retention_test.go`), external plugins | All existing readers decode `ribevents.ReplayPage` JSON | Preserve: all existing readers continue to decode `ReplayPage` without change; new reactor reader decodes the same `ReplayPage` and handles `statusError` from a terminal store as `refused` |
| `ze-plugin-engine:relay-stored-route` (`RelayStoredRouteInput` / `CachedWriteOutput`) | writer | `internal/component/bgp/plugins/rs/target_snapshot.go`, `internal/component/bgp/plugins/rr/actor.go`, `internal/component/bgp/plugins/adj_rib_in/rib.go`, external plugins | Unchanged DTOs in `pkg/plugin/rpc/types.go` and `pkg/plugin/rpc/cached_settlement.go` | Preserve unchanged: peer-up replay and FlowSpec replay (including RS FlowSpec `parkValidation` on `rs.workers`) keep using `RelayStoredRoute` unchanged; only unicast validation single-path replay in `bgp-rs` and `bgp-rr` moves to `Plugin.ReplayPath` |
| `ze-plugin-engine:relay-stored-route` (`RelayStoredRouteInput` / `CachedWriteOutput`) | reader | `internal/component/plugin/server/dispatch_cached_bound.go` (`relayStoredRouteRequest`), `internal/component/bgp/reactor/relay_bound.go` (`RelayStoredRouteBound`) | Existing `engineOps` entry in `dispatch_registry.go` | Preserve unchanged: unticketed `MsgID == 0` withdrawals remain refused in `retireOriginalStoredRoute`; ticketed absent-path retirement activates only when a valid `replayPathTicket` is attached by `reactor.ReplayPath` |

### Integration Points
- `internal/core/ipc/yang/ze-plugin-engine.yang` - declares `rpc replay-path` (`ze-plugin-engine:replay-path`) with YANG range/type constraints.
- `pkg/plugin/rpc/` & `pkg/plugin/sdk/` - defines `ReplayPathInput`/`ReplayPathOutput`/`ReplayPathOutcome` (`pkg/plugin/rpc/replay_path.go`) and `Plugin.ReplayPath` (`pkg/plugin/sdk/sdk_replay_path.go`) calling `callEngineWithResult` on DirectBridge and `CallRPCCancellable` on socket (mirroring `sdk_emit_applied.go`; no `pkg/plugin/rpc/bridge.go` change).
- `internal/component/plugin/` & `internal/component/plugin/server/` - `ReactorReplayPathCoordinator` interface (`coordinator_replay_path.go`) and single `engineOps` entry (`BusMessage: busMsgBGPUpdate`, `cancellationScope`, `handle`; no `typedWire` slot).
- `internal/component/bgp/reactor/` - per-reactor caller bound (`0..1`), per-peer source ticket invalidation at `acceptedReceive` / `IsEOR`, per-`adjRIBOut` sticky destination key invalidation through `writeMu` + `adjOut.mu`, and ticket-guarded `boundForwardStage` / `retireOriginalStoredRoute`.
- `internal/component/bgp/plugins/adj_rib_in/rib_replay_path.go` - terminal fail-closed check and `MsgID` preservation on retained-denied withdrawals.
- `internal/component/bgp/plugins/rs/` - dedicated coalescing joined validation worker (`validation_worker.go`) for unicast single-path replay, wired into `server.go`, `server_validation.go`, `source_policy.go` (`settleSource`), and `retained_settlement.go` (`settleRetainedEvents`), while keeping FlowSpec `parkValidation` (`server_validation.go:90-175`) on `rs.workers`.
- `internal/component/bgp/plugins/rr/validation.go` - calls `rr.plugin.ReplayPath` from existing `runValidation` worker.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Both internal and forked `bgp-rs`/`bgp-rr` call `Plugin.ReplayPath` → `engineOps` (`checkEngineOpBusSend` + `cachedWriteOwner`) → `reactor.ReplayPath` → captured receive store → `forwardUpdateCore` → `fwdPool` → `writeMu`/`adjOut.mu`; no layer is skipped |
| No unintended coupling (components stay isolated) | Yes | Reactor queries the receive store strictly through `Dispatcher.ForwardToPlugin` on `request bgp adj-rib-in replay-path` and never imports `bgp-adj-rib-in`, `bgp-rs`, or `bgp-rr`; `plugin/server` reaches reactor only through `plugin.ReactorReplayPathCoordinator` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends `engineOps`, `DirectBridge`, `CallRPCCancellable`, `receivePublicationCut`, `drainReceiveStore`, `boundForwardStage`, `adjRIBOut`, and `bgp-rr`'s coalescing `validationQueue` pattern rather than inventing parallel paths |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Active tickets hold compact scalar keys and pointers only; live hot-path `notifyOneMessage` checks a lock-free atomic count (`replayTicketCount.Load() == 0`) before touching `replayTicketMu`, adding zero allocations and zero mutex acquisitions when no cold query is active |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | `rpc.MethodReplayPath` registers in the single `engineOps` table; receive-store owner is discovered via `Dispatcher().Registry().Lookup(ribevents.ReplayPathCommand)` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched `internal/le/cli/dispatch/plugin_sends.go`, `internal/component/plugin/server/dispatch_registry.go`, and `internal/component/config/` for `MethodRelayStoredRoute` and `MethodSelectRoutes`; `ze-plugin-engine:replay-path` carries `BusMessage: busMsgBGPUpdate`, so compiled bus filters and `plugin_sends.go` require no new hardcoded message name |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | One active cold single-path replay query (`0..1`) per authenticated calling process suffices for RS and RR validation workers | `bgp-rr` (`rr/validation.go`) runs one sequential `runValidation` worker per process; `bgp-rs` (`rs/validation_worker.go`) adopts the same single coalescing worker | Parallel callers within one process would receive explicit `refused` (busy) outcomes | Boundary unit test with 2 concurrent queries from one calling process (`TestReplayPathBusyBoundPerProcess`) | unvalidated |
| A-2 | Hot-path inbound UPDATEs and destination `adjOut` writes incur zero lock contention when no single-path replay ticket is active | Atomic active-ticket counters on `Peer` and `adjRIBOut` short-circuit ticket checks on the common path | Hot-path forwarding latency regression | Code inspection of `notifyOneMessage` and `adjOutWrite.allow` plus existing reactor benchmarks | unvalidated |
| A-3 | FlowSpec validation replay continues safely via `LookupFlowSpecPath` + `RelayStoredRouteBound` while unicast prefix validation moves to `Plugin.ReplayPath` | `adj_rib_in.replayPathCommand` serves simple prefix families only; FlowSpec lives in mandatory `bgp-rib` (`rib_flowspec_validation.go`) | FlowSpec validation changes would lack single-path ticket protection if routed to `adj_rib_in` | Existing FlowSpec validation tests + `rs/validation_worker_test.go` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Holding locks across `receiveCut().wait`, `drainReceiveStore`, or `ForwardToPlugin` deadlocks SDK callback loop or `fwdPool` | Timeout or deadlock under `-race` in DirectBridge or forked RPC tests | Strict lock discipline: register ticket under short locks, release ALL locks before waiting/draining/querying/exporting, re-verify under short locks at enqueue and final admission; RS runs replay on dedicated coalescing worker off SDK callbacks |
| R-2 | Stale ticket cleanup removes a successor ticket registered for the same key or process | Missing invalidation or lost `0..1` busy guard under rapid key churn | Unregister strictly by exact ticket pointer identity (`existing == ticket`) after locks are released on every exit path |
| R-3 | Lock-order inversion between `source.replayTicketMu`, `aigp.dispatch`, `validationForwardMu`, `writeMu`, and `adjOut.mu` | `-race` deadlock or lock-order violation in concurrent live + replay probes | Never nest `source.replayTicketMu` inside `writeMu`/`adjOut.mu` or across export/IPC; registration acquires and releases `source.replayTicketMu` and `dest.adjOut.mu` separately (or strictly `source.replayTicketMu` only for source state, `dest.adjOut.mu` only for destination state, with final admission reading an atomic `sourceInvalidated` bool under `writeMu` + `adjOut.mu`) |
| R-4 | `source_policy.go` (`settleSource`) or `retained_settlement.go` (`settleRetainedEvents`) completes before queued RS validation replays finish after moving RS unicast validation to a separate worker | Stale pre-policy routes survive RFC 8212 apply/abort, or `bgp-gr/validation-cleanup` removes membership / releases leases while queued validation replays are still pending | Both `rs.settleSource` and `rs.settleRetainedEvents` join `rs.settleValidation(ctx)` alongside `rs.workers` (matching `rr/source_policy.go` and `rr/source_cleanup.go:71`) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Delayed single-path replay answers can overwrite newer routes, delete another peer's winner, resurrect withdrawn routes, or deadlock RS live forwarding |
| How is it reverted? | Single commit revert removes `ze-plugin-engine:replay-path`, ticket guards, and RS coalescing worker, restoring prior two-step `RelayReplayPath` |
| Who else touches this path? | Closed `spec-rfc7947-adj-rib-in-accepts-filtered-updates` added `ImportFiltered` suppression to `replayPathCommand`; `bgp-rs`, `bgp-rr`, `bgp-adj-rib-in`, `reactor`, and `plugin/server` share this path |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `sdk.Plugin.ReplayPath` (DirectBridge + forked RPC) → `engineOps` (`opReplayPath`) | → | `reactor.ReplayPath` ticket registration, frontier invalidation, and sticky `adjRIBOut` admission | `TestReplayPathWiringDirectAndForked` (`internal/component/bgp/reactor/replay_path_ordering_test.go`) |
| `bgp-rib/validation-change` delivered to `bgp-rs` | → | `rs.validationChanged` → `rs.runValidation` → `Plugin.ReplayPath` | `TestRSValidationWorkerCoalescesAndReplaysViaEngineOp` (`internal/component/bgp/plugins/rs/validation_worker_test.go`) |
| `bgp-rib/validation-change` delivered to `bgp-rr` | → | `rr.validationChanged` → `rr.runValidation` → `Plugin.ReplayPath` | `TestRRValidationWorkerUsesCoordinatedReplayPath` (`internal/component/bgp/plugins/rr/validation_test.go`) |
| Real daemon with forked `bgp-rs` receiving validation change while newer live UPDATE arrives | → | End-to-end forked RPC `ze-plugin-engine:replay-path` ordering | `test/plugin/bgp-rs-replay-path-ordering-forked.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Delayed old announcement or missing-path answer from `replayPathCommand` is released after a newer same-source replacement UPDATE, unheld withdrawal, or EOR retirement crossed `acceptedReceive` | The reactor invalidates the active source ticket at the inbound frontier, rejects the delayed replay with explicit `superseded` outcome, and preserves the destination's newer live route or withdrawn state intact | Only the newer live UPDATE's state (or post-EOR withdrawn state) survives on the destination peer, because it is causally later than the replay cut |
| AC-2 | Foreign peer announcement or local origination takes over the destination key while a single-path replay query/response is paused | Sticky destination-ticket invalidation fires on the takeover write under `writeMu` + `adjOut.mu`; when the delayed replay reaches admission it emits nothing, returns explicit `superseded`, and leaves the foreign or local winner's bytes and `adjOut` ownership untouched | The foreign or local winner survives intact with its original `adjOut` ownership and revision, because it won after the replay ticket was registered |
| AC-3 | Validation withdrawal or another `adjOutSelected` winner updates the destination key with no new source UPDATE while the single-path replay response is held | Sticky destination-ticket invalidation fires on the intervening decision; the delayed replay writes nothing, returns explicit `superseded`, and leaves the validation withdrawal or selected winner in effect | The validation withdrawal or newer `adjOutSelected` winner survives untouched, because the delayed query observed a pre-decision snapshot |
| AC-4 | Destination key undergoes a full absence ABA cycle (`absent → announce → withdraw → absent`) while a single-path replay query is paused | Sticky invalidation latched during the intervening announce/withdraw cycle rejects the delayed old announcement at final admission with explicit `superseded`, leaving the destination key absent | None: the key remains absent on the destination peer because the intervening cycle already decided its final state |
| AC-5 | Single-path replay query is paused at the receive store (both in `bgp-rs` coalescing validation worker and in `reactor.ReplayPath`) | Unrelated destination traffic, live source UPDATE forwarding on `bgp-rs`, and destination cold recovery (`recoveryWorker`) all complete promptly without waiting on the paused query, because no forward-worker placeholder or live-worker block is held | The paused query itself remains bounded by its own finite deadline while all unrelated traffic and recovery proceed normally |
| AC-6 | Caller cancels context / hits deadline, source or destination peer retires/reconnects, receive store disconnects/reconnects or is `r.terminal != nil`, or same calling process submits a 2nd concurrent cold query | The engine returns explicit `canceled` or `refused` outcome (busy refusal for a 2nd concurrent query), performs zero late writes to `adjOut` or the wire, and unregisters only the exact ticket identity so zero stale tickets remain and any successor ticket for the same key is undisturbed | A valid earlier active ticket survives a rejected 2nd concurrent busy request from the same process, and a newly registered successor ticket survives stale cleanup of an older ticket |
| AC-7 | The same single-path replay ordering, drain, delayed answer, cancellation, and busy-refusal scenarios run over both DirectBridge (internal plugin) and forked subprocess TLS RPC | Both transports execute the single `replayPathRequest` evaluator and produce identical `ReplayPathOutput` outcomes (`applied`, `superseded`, `refused`, `canceled`), wire output, and `adjOut` state | None: transport-specific behavioral divergence is forbidden |
| AC-8 | A source sends a new UPDATE for a route the destination holds, and after export policy its bytes equal those last written | The slot and the sent inventory of `bgp-rib` name the new source UPDATE, so the source's later withdrawal reaches the destination, and a delayed replay of the earlier UPDATE answers `superseded`. Nothing is written to the destination | An UPDATE whose bytes after export differ is written once. A route refresh writes the route again, because the peer asked for it |
| AC-9 | A client's export filter keeps its answer | Forwards from another source to another client are sent before the answer comes. A client whose own election is waiting at that moment, and whose session ends, connects again before the answer comes | What the held filter judges waits: the routes offered to that client. The forwards of the same source that follow a held one can wait too, because the order of one source is kept |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | RPKI/ASPA validation flips a held route on a route server while the source peer concurrently sends a newer replacement or withdrawal | `bgp-adj-rib-in` emits `bgp-rib/validation-change` → `bgp-rs` coalescing worker calls `Plugin.ReplayPath` → `engineOps` → `reactor.ReplayPath` ticket invalidates at `acceptedReceive` → `superseded`, newer route preserved on client wire | `TestReplayPathSameSourceReplacementAndWithdrawal` + `test/plugin/bgp-rs-replay-path-ordering-forked.ci` |
| 2 | RPKI/ASPA validation flips a route on a route reflector while another peer or local route takes over the destination prefix | `bgp-rr` `runValidation` calls `Plugin.ReplayPath` → `reactor.ReplayPath` sticky destination ticket invalidates on takeover → `superseded`, new winner preserved on client wire | `TestReplayPathForeignAndLocalTakeover` + `TestRRValidationWorkerUsesCoordinatedReplayPath` |
| 3 | Receive store pauses on one prefix's validation replay while live traffic and cold recovery run on the route server | `bgp-rs` live per-source worker keeps forwarding live UPDATEs; `fwdPool` and `recoveryWorker` deliver unrelated traffic and recovery replacements while `rs/validation_worker.go` awaits bounded `ReplayPath` | `TestReplayPathPausedQueryDoesNotBlockUnrelatedTrafficOrRecovery` + `TestRSValidationWorkerDoesNotBlockLiveSourceForwarding` |
| 4 | Operator runs `bgp-rs` as an external forked process (`process separate`) with RPKI revalidation under concurrent live UPDATE churn | Forked `ze plugin bgp-rs` calls `#id ze-plugin-engine:replay-path` over TLS RPC → same `replayPathRequest` evaluator enforces ticket ordering and returns explicit outcome | `test/plugin/bgp-rs-replay-path-ordering-forked.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestReplayPathWiringDirectAndForked` | `internal/component/bgp/reactor/replay_path_ordering_test.go` | Wiring test: `sdk.Plugin.ReplayPath` reaches `engineOps` → `reactor.ReplayPath` on both DirectBridge and forked RPC, returning `applied` on clean replay (AC-7) | |
| `TestReplayPathSameSourceReplacementAndWithdrawal` | `internal/component/bgp/reactor/replay_path_ordering_test.go` | AC-1: delayed old announcement and delayed missing-path answer rejected as `superseded` after newer same-source replacement, unheld withdrawal, or EOR retirement | |
| `TestReplayPathForeignAndLocalTakeover` | `internal/component/bgp/reactor/replay_path_ordering_test.go` | AC-2: foreign peer takeover and local origination stickily invalidate destination ticket; delayed replay returns `superseded` and spares new winner | |
| `TestReplayPathValidationWithdrawalAndSelectedWinner` | `internal/component/bgp/reactor/replay_path_ordering_test.go` | AC-3: intervening validation withdrawal or `adjOutSelected` winner with no new source UPDATE invalidates destination ticket; delayed replay returns `superseded` | |
| `TestReplayPathAbsenceABA` | `internal/component/bgp/reactor/replay_path_ordering_test.go` | AC-4: `absent → announce → withdraw → absent` cycle while query is held stickily invalidates destination ticket; old announcement stays absent (`superseded`) | |
| `TestReplayPathPausedQueryDoesNotBlockUnrelatedTrafficOrRecovery` | `internal/component/bgp/reactor/replay_path_ordering_test.go` | AC-5: pausing receive-store answer does not stall unrelated destination traffic or `recoveryWorker` cold recovery | |
| `TestReplayPathLifecycleCleanupAndExactIdentity` | `internal/component/bgp/reactor/replay_path_ordering_test.go` | AC-6: cancellation (`canceled`), peer retirement (`refused`), store disconnect/reconnect (`refused`), and exact-identity unregister never removes a successor ticket | |
| `TestReplayPathBusyBoundPerProcess` | `internal/component/bgp/reactor/replay_path_ordering_test.go` | Boundary (0..1): 1st active query succeeds; 2nd concurrent query from same calling process returns explicit `refused` (busy) without disturbing the 1st; different calling processes remain independent | |
| `TestReplayPathTransportParityDirectVsForked` | `internal/component/bgp/reactor/replay_path_ordering_test.go` | AC-7: runs AC-1..AC-6 matrix over both DirectBridge and real socket `MuxConn` RPC and asserts identical outcomes and wire state | |
| `TestReplayPathCommandTerminalAndDeniedMsgID` | `internal/component/bgp/plugins/adj_rib_in/rfc7947_filtered_test.go` | `replayPathCommand` fails closed when `r.terminal != nil`, preserves `stored.MsgID` on `ImportFiltered` / `sourcePolicyDeniedLocked` withdrawals, and keeps `MsgID: 0` only for absent paths | |
| `TestRSValidationWorkerCoalescesAndReplaysViaEngineOp` | `internal/component/bgp/plugins/rs/validation_worker_test.go` | RS coalescing worker coalesces duplicate keys off SDK callbacks, calls `Plugin.ReplayPath`, and settles cleanly on `source_policy.go` (`settleSource`), `retained_settlement.go` (`settleRetainedEvents`), and shutdown | |
| `TestRSValidationWorkerDoesNotBlockLiveSourceForwarding` | `internal/component/bgp/plugins/rs/validation_worker_test.go` | AC-5: paused validation replay on RS coalescing worker never stalls live UPDATE forwarding on `rs.workers` | |
| `TestRRValidationWorkerUsesCoordinatedReplayPath` | `internal/component/bgp/plugins/rr/validation_test.go` | `bgp-rr` `runValidation` calls `Plugin.ReplayPath` with exact captured destination/source tuples and handles `superseded` as settled while surfacing `refused`/`canceled` failures | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Active cold single-path queries per calling process | 0..1 | 1 | N/A | 2 (explicit `refused` busy outcome) |
| `destination-owner` / `destination-session` / `source-owner` / `source-connection-id` | 1..MaxUint64 | 1, MaxUint64 | 0 (refused before ticket registration) | N/A (uint64) |
| `deadline-ms` | 1..MaxInt64 (bounded by `CancellableRequestTimeout`) | now + budget | 0, -1 (refused before ticket registration) | > now + `CancellableRequestTimeout` (clamped/refused per `cachedWriteOwner`) |
| `path-id` | 0..MaxUint32 | 0, MaxUint32 | N/A (uint32; 0 is a legal RFC 7911 Path Identifier) | N/A (uint32) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `bgp-rs-replay-path-ordering-forked` | `test/plugin/bgp-rs-replay-path-ordering-forked.ci` | Forked `bgp-rs` receives RPKI revalidation while a newer live replacement/withdrawal arrives from the source peer; client receives only the newer live route and never sees the superseded replay overwrite or resurrect it (AC-1, AC-7) | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N-A | - | - | Internal single-path replay ordering guard and RS worker structure; BGP wire encoding and protocol negotiation are unchanged; covered by deterministic reactor/plugin unit tests and forked `.ci` functional test | |

## Files to Modify
- `internal/core/ipc/yang/ze-plugin-engine.yang` - declare `rpc replay-path` (`ze-plugin-engine:replay-path`)
- `internal/component/plugin/server/dispatch_registry.go` - register `rpc.MethodReplayPath` in `engineOps` (`BusMessage: busMsgBGPUpdate`, `cancellationScope`, `handle`)
- `internal/component/bgp/reactor/receive_publication.go` - advance `acceptedReceive` before invalidating matching active source replay tickets (atomic zero-cost fast-path when count is zero)
- `internal/component/bgp/reactor/reactor_notify.go` - invalidate matching active source replay tickets on inbound `IsEOR()` retirement
- `internal/component/bgp/reactor/adj_rib_out.go` - add per-key active destination replay tickets and sticky invalidation helpers on `adjRIBOut`
- `internal/component/bgp/reactor/session_ownership.go` - trigger sticky destination ticket invalidation on every intervening same-key write/decision and verify active ticket validity under `writeMu` + `adjOut.mu`
- `internal/component/bgp/reactor/relay_bound.go` - carry optional `replayTicket` through `boundForwardStage` and `flushPeer` final admission
- `internal/component/bgp/reactor/relay_retire_original.go` - allow ticket-validated absent-path withdrawal (`MsgID: 0`) to retire only exact `(SourceOwner, SourceConnectionID, PathID)` slots while keeping unticketed `MsgID == 0` refused
- `internal/component/bgp/plugins/adj_rib_in/rib_replay_path.go` - fail closed on `r.terminal != nil` and preserve `stored.MsgID` on `ImportFiltered` / `sourcePolicyDeniedLocked` withdrawals
- `internal/component/bgp/plugins/rs/server.go` - start and join dedicated coalescing validation worker
- `internal/component/bgp/plugins/rs/server_validation.go` - route unicast validation changes through coalescing worker and `Plugin.ReplayPath` (keeping FlowSpec `parkValidation` on `rs.workers`)
- `internal/component/bgp/plugins/rs/source_policy.go` - join RS validation worker (`settleValidation`) in `settleSource`
- `internal/component/bgp/plugins/rs/retained_settlement.go` - join RS validation worker (`settleValidation`) alongside `rs.workers.settleAll(ctx)` in `settleRetainedEvents`
- `internal/component/bgp/plugins/rr/validation.go` - call `Plugin.ReplayPath` for unicast single-path validation replay
- `docs/architecture/api/architecture.md` - add `ze-plugin-engine:replay-path` as the 11th wire-reaching command sharing `filterPermittedPeers` and document engine-coordinated unicast validation replay
- `docs/architecture/api/process-protocol.md` - document `ze-plugin-engine:replay-path`, per-process `0..1` bound, and explicit outcomes
- `docs/architecture/plugin/rib-storage-design.md` - document ticketed single-path replay ordering, frontier/sticky invalidation, engine-coordinated `ze-plugin-engine:replay-path`, and `replayPathCommand` terminal/denied truthfulness
- `docs/architecture/bgp/structural-forwarding.md` - document RS coalescing validation worker for unicast replay (noting FlowSpec `parkValidation` remains on `rs.workers`) and ticket-guarded validation replay
- `docs/architecture/update-building.md` - document sticky destination ticket invalidation on `adjRIBOut` and narrow ticket-validated absent-path (`MsgID: 0`) retirement
- `docs/guide/route-reflection.md` - document RS coalescing validation worker alongside RR
- `docs/plugin-development/protocol.md` - add `ze-plugin-engine:replay-path` (`Plugin.ReplayPath`, `ReplayPathInput`, `ReplayPathOutput`) to the Runtime RPCs table

## Files to Create
- `pkg/plugin/rpc/replay_path.go` - `MethodReplayPath`, `ReplayPathInput`, `ReplayPathOutput`, `ReplayPathOutcome`, validation and size helpers
- `pkg/plugin/sdk/sdk_replay_path.go` - `Plugin.ReplayPath` routing through `callEngineWithResult` on DirectBridge and `CallRPCCancellable` on socket (mirroring `sdk_emit_applied.go`)
- `internal/component/plugin/coordinator_replay_path.go` - `ReactorReplayPathCoordinator` interface and `Coordinator.ReplayPath` delegation (mirroring `coordinator_selected.go`)
- `internal/component/plugin/server/dispatch_replay_path.go` - shared `opReplayPath`, `replayPathRequest`, and `replayPathCancellationScope`
- `internal/component/bgp/reactor/replay_path_ticket.go` - short-lived source/destination ticket registry (`replayTickets`), `0..1` per-process bound, exact-identity unregister, and coordinated `reactorAPIAdapter.ReplayPath`
- `internal/component/bgp/plugins/rs/validation_worker.go` - dedicated coalescing joined validation worker for `bgp-rs`
- `internal/component/bgp/reactor/replay_path_ordering_test.go` - deterministic ordering, boundary, and DirectBridge/forked transport parity tests (AC-1..AC-7)
- `internal/component/bgp/plugins/rs/validation_worker_test.go` - RS coalescing validation worker and source-policy settlement tests
- `test/plugin/bgp-rs-replay-path-ordering-forked.ci` - end-to-end functional test for delayed single-path replay ordering over forked RPC

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/core/ipc/yang/ze-plugin-engine.yang` (`rpc replay-path` with `ze:method "ze-plugin-engine:replay-path"`); no user-facing config leaves added |
| YANG validation constraints | Yes | `internal/core/ipc/yang/ze-plugin-engine.yang` (`range "1..max"` on owner/session/connection/deadline leaves, `zt:ip-address` on source/destination, explicit `enumeration` on `outcome`) |
| YANG custom validators | No | Native YANG types and ranges cover all `rpc replay-path` fields; runtime validation in `pkg/plugin/rpc/replay_path.go` checks prefix syntax and registered family |
| CLI commands/flags | No | Internal plugin-to-engine RPC only; no CLI verb or flag added |
| CLI grammar (keyword before value) | N-A | No CLI command added or changed |
| Editor autocomplete | N-A | No config leaf or CLI command added |
| Functional test for new RPC/API | Yes | `test/plugin/bgp-rs-replay-path-ordering-forked.ci` exercises `ze-plugin-engine:replay-path` through real forked `bgp-rs` |
| Pipe completeness | N-A | Engine RPC returns structured JSON completion receipt, not a CLI answer stream |
| Env var registration | No | No new environment variable introduced |
| Doctor check for runtime dependencies | No | No new file path, socket, kernel module, port, binary, or external dependency |
| Doctor code per problem class | No | Single-path replay returns explicit per-call `ReplayPathOutput` outcomes (`applied`/`superseded`/`refused`/`canceled`) to the calling plugin, which already uses existing RS/RR lifecycle doctor codes on persistent relay failure |
| Prometheus counters/metrics | No | No new metric required; existing `adjRIBOut` and validation counters remain intact |
| BGP family surface (new SAFI / capability / attribute) | N-A | No new AFI/SAFI, capability, or attribute added |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Internal ordering fix for existing RPKI/ASPA validation replay; no feature level change |
| 2 | Config syntax changed? | No | No config syntax changed |
| 3 | CLI command added/changed? | No | No CLI command added or changed; `request bgp adj-rib-in replay-path` grammar unchanged |
| 4 | API/RPC added/changed? | No | Plugin-to-engine RPC documented in `process-protocol.md`; no operator/API command in `docs/architecture/api/commands.md` added |
| 5 | Plugin added/changed? | No | Existing `bgp-rs`, `bgp-rr`, and `bgp-adj-rib-in` retain identical configuration and capabilities |
| 6 | Has a user guide page? | Yes | `docs/guide/route-reflection.md` (note RS coalescing validation worker and stale replay suppression) |
| 7 | Wire format changed? | No | BGP wire format unchanged |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md` and `docs/plugin-development/protocol.md` (document `ze-plugin-engine:replay-path` RPC, `Plugin.ReplayPath`, `0..1` active bound, and explicit outcomes) |
| 9 | RFC behavior implemented, changed, or newly proven? | No | Existing RFC 4271/7947/4456/7911/4724/6811/ASPA rows already exist; no new RFC section claim added |
| 10 | Test infrastructure changed? | No | Uses existing `.ci` plugin runner and unit test harness |
| 11 | Affects daemon comparison? | No | No comparison-table change |
| 12 | Internal architecture changed? | Yes | `docs/architecture/api/architecture.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/bgp/structural-forwarding.md`, `docs/architecture/update-building.md` |
| 13 | Route metadata keys added/changed? | No | No route metadata key added or changed |
| 14 | Prometheus counters added/changed? | No | No Prometheus counter added or changed |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No new plugin, event type, send type, command, or capability; `ze-plugin-engine:replay-path` reuses `bgp:update` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived by `./le spec citation anchors`: `docs/architecture/api/architecture.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/api/process-protocol.md`, `docs/architecture/bgp/structural-forwarding.md`, `docs/architecture/update-building.md`, `docs/guide/route-reflection.md`, `docs/plugin-development/protocol.md` (all updated); `docs/architecture/plugin/plugin-system.md` (declared by `rs/retained_settlement.go`, unaffected: `settleRetainedEvents` continues to join both UPDATE and validation workers before membership removal and lease release as already documented); `docs/architecture/behavior/peer-lifecycle.md` (declared by `receive_publication.go`, unaffected: session generation counters and terminal observer ordering are preserved unchanged); `docs/architecture/core-design.md`, `docs/architecture/api/ipc_protocol.md`, `docs/architecture/api/commands.md` (unaffected: lock/dispatch/framing/command invariants are preserved unchanged) |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Checked `docs/guide/route-reflection.md` and `docs/architecture/api/process-protocol.md`: existing `bus` and `replay-path` examples remain valid |

## Design presentation

### What changes

Single-path validation replay in `bgp-rs` and `bgp-rr` moves from two uncoordinated calls (`request bgp adj-rib-in replay-path` followed by `relay-stored-route`) to one coordinated, cancellable engine RPC (`ze-plugin-engine:replay-path`) served identically over DirectBridge and forked TLS RPC. Before reading the receive store, the reactor registers a short-lived source/destination ticket (at most one active cold query per calling process), invalidates matching tickets at the inbound UPDATE/EOR publication frontier and stickily on any intervening same-key destination `adjRIBOut` write or decision (including `absent → announce → withdraw → absent` ABA cycles), prepares output through the ordinary export/ownership pipeline without blocking forward workers, unregisters only by exact ticket identity, and returns explicit `applied`, `superseded`, `refused`, or `canceled` outcomes. `bgp-rs` moves validation replay off its live per-source forwarding workers onto a dedicated coalescing joined validation worker (matching `bgp-rr`), and `bgp-adj-rib-in` fails closed on a terminal store while preserving original `MsgID` on retained policy-denied withdrawals.

### Before and after

1. **Delayed single-path replay after newer live UPDATE or withdrawal:**
   - Before: `bgp-rs` or `bgp-rr` calls `replay-path` then separately calls `relay-stored-route`; a delayed response carrying an older announcement or a missing-path `MsgID: 0` withdrawal can arrive after a newer live replacement, foreign takeover, or absence ABA cycle, causing stale overwrite, refusal of missing-path retirement, or route resurrection.
   - After: `bgp-rs` and `bgp-rr` call `ze-plugin-engine:replay-path`; any newer same-source UPDATE/EOR invalidates the source ticket at `acceptedReceive` and any intervening destination decision or absence ABA cycle stickily invalidates the destination ticket under `writeMu` + `adjOut.mu`, returning `{"completed":true,"deadline-ms":...,"outcome":"superseded"}` with zero wire writes.
2. **RS validation replay under store or destination pause:**
   - Before: `rs.validationChanged` dispatches all validation work onto the live per-source worker (`rs.workers`), stalling live UPDATE forwarding for that source peer whenever `replay-path` or `relay-stored-route` waits.
   - After: `rs.validationChanged` coalesces unicast validation keys into `rs/validation_worker.go` off both the SDK callback loop and `rs.workers` (while FlowSpec `parkValidation` in `rs/server_validation.go:90-175` stays on `rs.workers` to preserve per-source `batch.processed` ordering); live UPDATE forwarding, unrelated destination traffic, and `recoveryWorker` progress without blocking, while both `rs.settleSource` and `rs.settleRetainedEvents` join the validation worker cleanly during source-policy phases and retained cleanup.
3. **Receive-store terminal failure and retained-denied `replay-path` answers:**
   - Before: `adj_rib_in.replayPathCommand` ignores `r.terminal != nil` and returns `MsgID: 0` for both retained `ImportFiltered`/`sourcePolicyDeniedLocked` paths and genuinely absent paths.
   - After: `replayPathCommand` fails closed with `statusError` when `r.terminal != nil` (resulting in explicit `refused` from `ze-plugin-engine:replay-path`) and preserves `stored.MsgID` on retained denied withdrawals so only genuinely absent paths carry `MsgID: 0`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Client-managed ticket IDs spanning two separate RPCs (`replay-path` then `relay-stored-route`) | Leaks active tickets if a forked plugin crashes or disconnects between calls, exposes engine-internal `receiveCut()`/`DrainEventsApplied` choreography across the protocol boundary, and complicates `0..1` per-process enforcement |
| Relying on `adjOut.routes[key]` slot comparison alone at final write admission | Cannot detect absence ABA (`absent → announce → withdraw → absent`), where the slot is empty both before and after the intervening cycle |
| Holding a placeholder item on `fwdPool` destination workers during the receive-store query | Violates AC-5 by head-of-line blocking unrelated destination traffic and `recoveryWorker` cold recovery whenever a single-path query pauses |
| Keeping `bgp-rs` validation replay on live per-source workers (`rs.workers`) | Stalls live UPDATE forwarding for the source peer during cold store drain/query and risks SDK callback backpressure under forked RPC |
| Allowing unticketed `MsgID == 0` withdrawals in `retireOriginalStoredRoute` | Weakens the existing `update-building.md` invariant ("Message zero is not withdrawal authority") for ordinary callers; gating absent-path retirement strictly on a valid active `replayPathTicket` preserves the existing invariant while solving missing-path replay |

### Documents departed from

1. **`docs/architecture/update-building.md` — `Bound cache and stored replay completion`:**
   - Before: "An owned stored withdrawal matches only the current acknowledged SENT slot's original source owner, physical connection, receipt when supplied, native key, received path identifier and message generation. It does not ask revoked import policy for announce permission. Message zero is not withdrawal authority."
   - After: Unticketed `MsgID == 0` remains refused in `retireOriginalStoredRoute`, while a ticket-validated absent-path (`MsgID: 0`) withdrawal inside coordinated `ze-plugin-engine:replay-path` may retire an exact `(SourceOwner, SourceConnectionID, PathID)` slot under `writeMu` + `adjOut.mu` (sparing foreign, local, and `adjOutSelected` slots) only when neither its source ticket nor its sticky destination ticket was invalidated since ticket registration.
2. **`docs/architecture/bgp/structural-forwarding.md` — `Receive validation and cache changes`:**
   - Before: "`validationChanged` enqueues route keys on the route server's existing source workers. Each worker flushes its buffered live UPDATEs before asking Adj-RIB-In for `replay-path`, which answers the current retained path or an explicit withdrawal for a removed path; the worker relays that answer itself, under the route server's own send grant."
   - After: `rs.validationChanged` coalesces unicast validation keys onto a dedicated joined validation worker (`rs/validation_worker.go`) that calls `Plugin.ReplayPath` (`ze-plugin-engine:replay-path`), removing blocking store/relay RPCs from `rs.workers`; FlowSpec `parkValidation` (`rs/server_validation.go:90-175`) stays on `rs.workers` to preserve per-source `batch.processed` ordering against live unicast UPDATEs.
3. **`docs/architecture/plugin/rib-storage-design.md` — `Validation eligibility`:**
   - Before: "The internal `replay-path` command takes destination, source address, family, prefix, path identifier, original peer owner and original physical connection. It answers the current path, including pending or ineligible state, as a one-route replay page, and relays nothing: the caller (`bgp-rs`, `bgp-rr`) relays it under its own send grant to the reactor's validation gate for reconciliation, because the operator gives the store no `send [ update ]` (`ribevents.RelayReplayPath`). An absent path uses `StoredRoute.Withdraw`; every retained path carries its original `MsgID`."
   - After: `bgp-rs` and `bgp-rr` call `ze-plugin-engine:replay-path` instead of two-step `ribevents.RelayReplayPath`; the engine itself queries the captured receive store (`replay-path`) under short-lived source/destination tickets and relays the answer under the calling plugin's own `bgp:update` send grant. `replayPathCommand` fails closed on `r.terminal != nil` and preserves `stored.MsgID` on retained `ImportFiltered` / `sourcePolicyDeniedLocked` withdrawals while leaving `MsgID: 0` strictly for genuinely absent paths. `ribevents.RelayReplayPath` remains for direct command callers.
4. **`docs/architecture/api/architecture.md` — `Data Flow: Config to Delivery`:**
   - Before: "the `forward-cached` and `relay-stored-route` plugin RPCs and `send bgp <selector> raw` name their destinations directly, as an address list, one address, or one peer. All ten share one filter, `filterPermittedPeers`." and "A validation change takes the same route: the owner reads the path's current state (`request bgp adj-rib-in replay-path`, a one-route page) and relays it itself."
   - After: `ze-plugin-engine:replay-path` becomes the eleventh wire-reaching command sharing `filterPermittedPeers` (judged strictly on the calling plugin's compiled `bgp:update` filter, never borrowing `bgp-adj-rib-in`'s permissions), and RS/RR unicast validation changes invoke `ze-plugin-engine:replay-path` so the engine coordinates the `replay-path` store read and destination write under one ticket.

### Choices for Thomas

none

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- declare `ze-plugin-engine:replay-path` across YANG, `pkg/plugin/rpc`, `pkg/plugin/sdk`, `internal/component/plugin`, `internal/component/plugin/server`, and stub `reactor.ReplayPath`, and write failing wiring tests.
   - Tests: `TestReplayPathWiringDirectAndForked`, `TestRSValidationWorkerCoalescesAndReplaysViaEngineOp`, `TestRRValidationWorkerUsesCoordinatedReplayPath`
   - Files: `internal/core/ipc/yang/ze-plugin-engine.yang`, `pkg/plugin/rpc/replay_path.go`, `pkg/plugin/sdk/sdk_replay_path.go`, `internal/component/plugin/coordinator_replay_path.go`, `internal/component/plugin/server/dispatch_replay_path.go`, `internal/component/plugin/server/dispatch_registry.go`, `internal/component/bgp/reactor/replay_path_ticket.go`
   - Verify: entry points compile and are reachable on both DirectBridge and forked RPC; wiring tests fail because ticketed execution is a stub.
2. **Phase: Receive-store truthfulness and reactor ticket lifecycle** -- implement `r.terminal` check and `MsgID` retention in `adj_rib_in/rib_replay_path.go`; implement `replayPathTicket` registry (`0..1` per-process bound, exact-identity unregister), inbound frontier invalidation in `receive_publication.go` and `reactor_notify.go` (`acceptedReceive` → source tickets including unheld withdrawals and EOR), lock-free `receiveCut().wait` + `drainReceiveStore` + captured store query, and sticky destination-key invalidation in `adj_rib_out.go` / `session_ownership.go` / `relay_bound.go` / `relay_retire_original.go`.
   - Tests: `TestReplayPathCommandTerminalAndDeniedMsgID`, `TestReplayPathSameSourceReplacementAndWithdrawal`, `TestReplayPathForeignAndLocalTakeover`, `TestReplayPathValidationWithdrawalAndSelectedWinner`, `TestReplayPathAbsenceABA`, `TestReplayPathPausedQueryDoesNotBlockUnrelatedTrafficOrRecovery`, `TestReplayPathLifecycleCleanupAndExactIdentity`, `TestReplayPathBusyBoundPerProcess`, `TestReplayPathTransportParityDirectVsForked`
   - Files: `internal/component/bgp/plugins/adj_rib_in/rib_replay_path.go`, `internal/component/bgp/reactor/receive_publication.go`, `internal/component/bgp/reactor/reactor_notify.go`, `internal/component/bgp/reactor/adj_rib_out.go`, `internal/component/bgp/reactor/session_ownership.go`, `internal/component/bgp/reactor/relay_bound.go`, `internal/component/bgp/reactor/relay_retire_original.go`, `internal/component/bgp/reactor/replay_path_ticket.go`, `internal/component/bgp/reactor/replay_path_ordering_test.go`
   - Verify: tests fail → implement → tests pass under `-race` via scoped `./le test unit pkg path ...` commands.
3. **Phase: RS coalescing validation worker and RR migration** -- add `rs/validation_worker.go`, wire start/stop/coalescing in `rs/server.go` and `rs/server_validation.go` (keeping FlowSpec `parkValidation` in `rs/server_validation.go:90-175` on `rs.workers`), join `settleValidation` in both `rs/source_policy.go` (`settleSource`) and `rs/retained_settlement.go` (`settleRetainedEvents`), and switch unicast validation replay in `rs/server_validation.go` and `rr/validation.go` to `Plugin.ReplayPath`.
   - Tests: `TestRSValidationWorkerCoalescesAndReplaysViaEngineOp`, `TestRSValidationWorkerDoesNotBlockLiveSourceForwarding`, `TestRRValidationWorkerUsesCoordinatedReplayPath`
   - Files: `internal/component/bgp/plugins/rs/validation_worker.go`, `internal/component/bgp/plugins/rs/server.go`, `internal/component/bgp/plugins/rs/server_validation.go`, `internal/component/bgp/plugins/rs/source_policy.go`, `internal/component/bgp/plugins/rs/retained_settlement.go`, `internal/component/bgp/plugins/rr/validation.go`, `internal/component/bgp/plugins/rs/validation_worker_test.go`
   - Verify: unit tests pass under `-race` and existing `rs`/`rr` source-policy and validation suites stay green.
4. **Phase: End-to-end forked functional test and architecture documentation** -- add `test/plugin/bgp-rs-replay-path-ordering-forked.ci` and update architecture and guide pages with exact source anchors.
   - Tests: `test/plugin/bgp-rs-replay-path-ordering-forked.ci`, existing `test/plugin/bgp-rs-rpki-revalidate-relay*.ci` and `test/plugin/bgp-rr-rpki-revalidate-relay.ci`
   - Files: `test/plugin/bgp-rs-replay-path-ordering-forked.ci`, `docs/architecture/api/architecture.md`, `docs/architecture/api/process-protocol.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/bgp/structural-forwarding.md`, `docs/architecture/update-building.md`, `docs/guide/route-reflection.md`, `docs/plugin-development/protocol.md`
   - Verify: main thread runs scoped package tests, `./le test functional plugin`, `./le plugin boundary check`, `./le plugin declarations check`, `./le arch tier check`, and `./le doc check all`.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-9 has a concrete implementation at file:line and a non-vacuous test |
| Feature completeness | All 4 user stories execute end-to-end across DirectBridge and forked RPC with no broken link |
| Correctness | Lock order strictly preserved (`aigp.dispatch` before `validationForwardMu`; `writeMu` before `adjOut.mu`; no locks held across `receiveCut().wait`, `drainReceiveStore`, or `ForwardToPlugin`); `acceptedReceive` always precedes source-ticket invalidation; sticky destination invalidation catches `absent → announce → withdraw → absent` ABA |
| Naming | YANG/JSON fields kebab-case (`destination-owner`, `destination-session`, `source-owner`, `source-connection-id`, `path-id`, `deadline-ms`, `completed`, `outcome`, `reason`); explicit outcomes `applied`/`superseded`/`refused`/`canceled` |
| Data flow | `bgp-rs` and `bgp-rr` never call `reactor` directly; `reactor` never imports `adj_rib_in`, `rs`, or `rr`; `engineOps` has exactly one entry for `ze-plugin-engine:replay-path` |
| Operator errors and doctor codes | Every RPC validation refusal names the invalid field and fix; `r.terminal != nil` surfaces the terminal cause rather than answering a false absent withdrawal |
| Rule: `ai/rules/goroutine-lifecycle.md` | RS coalescing validation worker is one long-lived goroutine started once and joined cleanly on stop/shutdown, never one goroutine per event |
| Rule: `ai/rules/plugins.md` | `ze-plugin-engine:replay-path` carries a YANG RPC definition, `BusMessage: busMsgBGPUpdate`, and identical behavior on DirectBridge and forked TLS RPC |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `ze-plugin-engine:replay-path` YANG RPC, DTOs, SDK method (`callEngineWithResult` / `CallRPCCancellable`), and single `engineOps` entry | `./le test unit pkg path ./pkg/plugin/...`, `./le test unit pkg path ./internal/component/plugin/server/` |
| Reactor ticketed `ReplayPath`, frontier invalidation, sticky `adjOut` invalidation, and `0..1` bound | `./le test unit pkg path ./internal/component/bgp/reactor/ run TestReplayPath` |
| `adj_rib_in.replayPathCommand` terminal fail-closed and retained-denied `MsgID` preservation | `./le test unit pkg path ./internal/component/bgp/plugins/adj_rib_in/` |
| `bgp-rs` coalescing validation worker + `source_policy.go` settlement and `bgp-rr` `ReplayPath` call | `./le test unit pkg path ./internal/component/bgp/plugins/rs/`, `./le test unit pkg path ./internal/component/bgp/plugins/rr/` |
| End-to-end forked functional proof | `./le test functional plugin` (including `bgp-rs-replay-path-ordering-forked.ci`, `bgp-rs-rpki-revalidate-relay-forked.ci`, `bgp-rr-rpki-revalidate-relay.ci`) |
| Architecture boundaries and doc source anchors | `./le plugin boundary check`, `./le plugin declarations check`, `./le arch tier check`, `./le doc check all` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Reject zero `destination-owner`, `destination-session`, `source-owner`, `source-connection-id`, non-positive `deadline-ms`, invalid IPs/prefixes, or non-simple-prefix families before touching reactor state |
| Authorization (fail-closed) | Enforce `proc.RequirePeerDeclarations()`, `checkEngineOpBusSend(s, proc, busMsgBGPUpdate)`, and `cachedWriteOwner` (authenticated `plugin.SelectedOwner` + destination tuple); never allow caller-supplied identity strings or unauthorized destinations |
| Resource exhaustion / DoS | Bound active cold single-path queries to `0..1` per authenticated calling process incarnation (`refused` busy on 2nd concurrent call); bound every wait by finite `deadline-ms` and `rpc.CancellableRequestTimeout`; never leak tickets on cancellation, panic, peer teardown, or store disconnect |
| Untrusted / stale store responses | Capture exact receive-store `*process.Process` before drain; refuse if store disconnects/reconnects or reports `r.terminal != nil`; never let unticketed `MsgID == 0` bypass `retireOriginalStoredRoute` |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- Bound destination flush (`RelayStoredRouteBound` / `boundForwardStage`), `receivePublicationCut`, and `Process.DrainEventsApplied` are already present on HEAD; coordinating single-path replay inside one `ze-plugin-engine:replay-path` operation reuses all three without duplicating transport or ownership machinery.
- Checking `r.terminal != nil` in `adj_rib_in/rib_replay_path.go` closes a latent fail-open gap where a fenced receive store could answer `statusDone` with a stale or absent withdrawal instead of failing closed.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `guard-added-to-one-half-of-a-pair.md` | 2026-12-18 | `adjOutWrite.holdsReceived` compares within one received UPDATE only |
| `lock-held-across-a-join.md` | 2026-12-30 | `aigp.dispatch` held while export filters run |
| `lock-held-across-a-join.md` | 2026-12-30 | revoked source lease cuts a write to another client |
| `definite-non-delivery-kept-as-unknown-outcome.md` | 2026-12-30 | `endedByWriter`: a selected route refused between the seal and the close of a session |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Single coordinated `ze-plugin-engine:replay-path` RPC executing steps 1–6 in the engine | Two-step client RPCs (`replay-path` + `relay-stored-route`) with client-held ticket IDs | Keeps ticket lifecycle inside engine memory (no crash leaks), enforces DirectBridge/forked RPC parity in one `engineOps` evaluator, and accesses `receiveCut()` + `drainReceiveStore` directly |
| Sticky per-key destination invalidation on `adjRIBOut` | Comparing final `adjOut.routes[key]` slot state at write admission | Final slot comparison misses `absent → announce → withdraw → absent` ABA cycles; sticky invalidation on any intervening same-key decision defeats ABA with O(1) cost when active tickets exist |
| Atomic active-ticket fast-path check on `Peer` and `adjRIBOut` | Unconditional mutex acquisition on every inbound UPDATE and outbound write | Keeps the common hot forwarding path zero-alloc and lock-free when no cold single-path replay is active |
| Dedicated coalescing joined validation worker in `bgp-rs` mirroring `bgp-rr` | Keeping `replayValidation` on live per-source forwarding workers (`rs.workers`) | Prevents cold store/destination waits from stalling live source UPDATE forwarding and keeps SDK callbacks non-blocking |
| Ticket-gated absent-path (`MsgID: 0`) retirement for exact `(SourceOwner, SourceConnectionID, PathID)` | Allowing unticketed `MsgID == 0` in `retireOriginalStoredRoute` | Preserves the `update-building.md` invariant for unticketed callers while safely retiring unchanged slots when an active uninvalidated ticket proves no intervening source or destination change occurred |

## Known Limitations
- Scoped to simple prefix families served by `adj_rib_in.replayPathCommand` (`ipv4/unicast`, `ipv4/multicast`, `ipv6/unicast`, `ipv6/multicast`). Non-simple-prefix families (VPN/labeled `ValidationChange` consumer support) remain tracked in the existing open row of `plan/journal/parser-refuses-a-form-its-producer-emits.md` (2026-10-29).
- FlowSpec validation replay continues to read from mandatory `bgp-rib` (`LookupFlowSpecPath`) and relay via `RelayStoredRouteBound`.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4271 Sections 3.2, 9.2 | Default RS/RR forwarding advertises only current feasible routes and withdraws unfeasible ones without stale replay overwriting newer state | Explicit operator export policies and local originations remain preserved (AC-2) | `TestReplayPathSameSourceReplacementAndWithdrawal`, `TestReplayPathAbsenceABA` | `TestReplayPathForeignAndLocalTakeover` |
| RFC 7947 Section 2.1 | Pre-policy Adj-RIB-In retains import-filtered paths as ineligible; `replayPathCommand` answers them as withdrawn carrying their original `MsgID` | Explicit `session rs-client` transparency and import/export filter chains preserved | `TestReplayPathCommandTerminalAndDeniedMsgID`, `test/plugin/bgp-rs-replay-path-ordering-forked.ci` | `TestReplayPathForeignAndLocalTakeover` |
| RFC 4456 Section 6 | Route reflector validation replay reflects eligible paths according to client/non-client rules without displacing newer winners | Explicit RR client/non-client topology preserved | `TestRRValidationWorkerUsesCoordinatedReplayPath`, `TestReplayPathForeignAndLocalTakeover` | `TestRRValidationWorkerUsesCoordinatedReplayPath` |
| RFC 7911 Sections 2–5 | ADD-PATH single-path replay preserves per-source received Path Identifiers (including zero) without colliding with or freeing live destination bindings | Per-family, per-direction ADD-PATH send/receive negotiation preserved | `TestReplayPathSameSourceReplacementAndWithdrawal`, `TestReplayPathLifecycleCleanupAndExactIdentity` | `TestReplayPathSameSourceReplacementAndWithdrawal` |
| RFC 4724 Section 4.2 | Inbound EOR retiring stale routes for a source family invalidates matching active source replay tickets before retirement proceeds | Graceful Restart / LLGR retention policies preserved | `TestReplayPathSameSourceReplacementAndWithdrawal` | `TestReplayPathPausedQueryDoesNotBlockUnrelatedTrafficOrRecovery` |
| RFC 6811 Section 4 & draft-ietf-sidrops-aspa-verification Section 5.7 | Validation verdict flips deliver eligible announcements and ineligible withdrawals via ticketed single-path replay without resurrecting withdrawn routes | Explicit RPKI/ASPA validation enable/disable controls preserved | `TestReplayPathValidationWithdrawalAndSelectedWinner`, `test/plugin/bgp-rs-replay-path-ordering-forked.ci` | `TestRSValidationWorkerCoalescesAndReplaysViaEngineOp` |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Files to Modify names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-9 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests (`./le test unit pkg path ...`), `./le test functional plugin`, `./le plugin boundary check`, `./le plugin declarations check`, `./le arch tier check`, and `./le doc check all`
- [ ] Feature code integrated (`internal/*`, `pkg/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own or tracked in an existing open record

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A with reason documented above)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/fixes/spec-bgp-selected-path-replay-ordering.md` only, in the same `./le commit create` script
