# Spec: exabgp-origin-intake-compatibility

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Eighteen ExaBGP API compatibility cases fail in GitHub CI `verify` (run 47314763648, commit 5c5a4444f8) after local-origin announcements and withdrawals were routed through `OriginIntake` and `selectedDispatch`, and after each ExaBGP script became a bus endpoint. |
| RFC gaps | - |
| Depends | - |
| Phase | Design drafted 2026-12-04. Thomas decided C-1 and C-2 the same day; C-3 to C-8 stay open. Not yet presentable: it waits on the steps still listed under "Owed before `design`" |
| Handoff | - |
| Updated | 2026-12-04 |

## Task

Restore ExaBGP API compatibility for the 18 failing cases in
`test/exabgp-compat/api/` by sending the routes of a migrated ExaBGP peer as
they were announced: on the direct rail of the reactor's batch API, with no
best-path election between the announcement and the peer. ExaBGP runs no
election. It keeps what a script announced in one outgoing table per neighbor
and sends it. Ze did the same for these peers until 2026-11-17, and the direct
rail still holds every behaviour the fixtures record.

The spec also carries four pieces of work the direct rail does not give:

1. A helper that ExaBGP holds to API 4 at run time keeps its routes when it
   exits (cluster 3).
2. A script can address the peer it created (cluster 5).
3. A route offered twice at once on the origin-intake rail is not withdrawn
   (cluster 4, as it reaches Ze's own API).
4. An announcement on the origin-intake rail is not answered as done while
   the session's deciding process has not admitted that session (cluster 7).

Thomas confirmed the direct-rail approach, and the placement of its switch on
the BGP peer, on 2026-12-04 (C-1 and C-2, recorded as a decision row of
`docs/architecture/exabgp-bridge.md`). C-3 to C-8 are still his to answer.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/exabgp-bridge.md` - the wrapper, batching, groups, script exit, the create-neighbor table
  → Decision: an ExaBGP script is an ordinary bus endpoint; no second config root and no second runner
  → Constraint: the script's API version stays inside the translator and is never an endpoint setting
- [ ] `docs/architecture/update-building.md` - "What a Withdrawal Carries", "A Withdrawal Names a Route This Connection Advertised", "Local Duplicate Evidence in the Shared Adj-RIB-Out", "One final ownership and duplicate boundary"
  → Constraint: every rail records through one final writer, which holds one owner per route and suppresses a local duplicate
- [ ] `docs/architecture/api/process-protocol.md` - origin intake, "Original local output across process and Peer lifetimes"
  → Constraint: a peer without an ordinary selecting owner keeps direct origination; a failed offer never grants direct output around the provider
- [ ] `docs/architecture/bgp/replay-cursor.md` - what the RIB replays at session up and on a refresh
  → Constraint: peer-up replay is selective and carries the new session's token
- [ ] `docs/architecture/plugin/plugin-system.md` - "Peer-up barrier", "Session-ready reports"
  → Constraint: a barrier or a report is about timing, never about permission
- [ ] `docs/exabgp/exabgp-differences.md` - "One wrapper endpoint per script", "Explicit route-exchange policy"
  → Constraint: a migration decision is written per migrated peer and never inherited by a hand-written one

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4271.md` - Section 4.3 withdrawn routes, Section 9.2 duplicate advertisement
  → Constraint: a speaker should not advertise the same route twice from its Adj-RIB-Out
- [ ] `standards/rfc/short/rfc4760.md` - Section 4
  → Constraint: an UPDATE holding MP_UNREACH_NLRI need not carry any other attribute, so both withdrawal shapes are valid

**Key insights:**
- The direct or intake choice is already made per destination peer (`offerOriginBatch`).
- A direct route survives a reconnect only on a peer that is not an ordinary destination of the RIB.
- ExaBGP keeps an outgoing table per neighbor and elects nothing.

## Current Behavior

**Source files read:**
- [ ] `internal/component/bgp/reactor/origin_intake.go` - `offerOriginBatch` partitions peers between origin intake and the direct rail; `offerIssuedOrigin` accepts the provider's answer
- [ ] `internal/component/bgp/reactor/reactor_api_batch.go` - the direct announce and withdraw rails and their builders
- [ ] `internal/component/bgp/reactor/origin_direct.go` - `directOriginTable`, per-participant ownership of direct routes and its exit cleanup
- [ ] `internal/component/bgp/reactor/origin_runtime.go` - `EndOriginOwnerWithPolicy`, the exit cleanup of both rails
- [ ] `internal/component/bgp/reactor/register_source_lease.go` - `sourceGenerationCleanup` reads `keep` from the endpoint's static leaf
- [ ] `internal/component/bgp/reactor/session_ownership.go` - `adjOutWrite.allow`, the final writer's admission
- [ ] `internal/component/bgp/reactor/selected_flush.go` - `writeSelectedWithdrawal` writes a bare MP_UNREACH_NLRI
- [ ] `internal/component/bgp/reactor/selected_origin.go` - `selectOrigin` builds a one-NLRI batch
- [ ] `internal/component/bgp/reactor/peer_static_restore.go` - `restoreConfigured`, `restoreConfiguredOrigin`
- [ ] `internal/component/bgp/reactor/replay_transition.go` - `classifyLocalReplaySource` checks a direct contribution is current
- [ ] `internal/component/bgp/reactor/reactor_peers.go` - `AddDynamicPeer`
- [ ] `internal/component/bgp/reactor/policy_absence.go` - `learnedExportAbsences`
- [ ] `internal/component/bgp/plugins/rib/rib.go` - `handleStructuredState` chooses between the selection worker and the SENT-history replay
- [ ] `internal/component/bgp/plugins/rib/rib_origins.go` - `originIntake`, `originBarrier`, `originResult`
- [ ] `internal/component/bgp/plugins/rib/rib_ordinary_destination.go` - `updateSelectedDestination`
- [ ] `internal/component/bgp/plugins/rib/rib_replay.go` - `collectPeerUpReplay`
- [ ] `internal/component/bgp/plugins/rib/rib_selected_failure.go` - `selectedBarrierError`
- [ ] `internal/component/bgp/plugins/cmd/peer/create.go` - `handleBgpPeerCreate` and its keyword table
- [ ] `internal/component/plugin/server/dissemination.go` - `ResolveDisseminationOwner`
- [ ] `internal/component/plugin/server/command.go` - `PermitSenderPeer`
- [ ] `internal/component/plugin/server/dispatch.go` - the participant-exit event reads the static `on-exit`
- [ ] `internal/component/plugin/server/reload_declarations.go` - a reload that changes `on-exit` is a changed declaration
- [ ] `internal/component/plugin/origin_intake.go` - `OriginProducerFromContext`
- [ ] `internal/exabgp/migration/migrate.go` - `MigrateFromExaBGP`, `neighborNeedsRIB`
- [ ] `internal/exabgp/migration/migrate_bus.go` - `resolveEndpointOnExit`, `populateEndpointBusFilters`
- [ ] `test/exabgp-compat/api/api-ipv6.ci` - the unicast withdrawal is bare and the mup withdrawal carries its attributes
- [ ] `test/exabgp-compat/api/api-on-exit-v4-keep.ci` - the helper is held to API 4 by its first command, with no version pinned

**Behavior to preserve:**
- A peer written by hand keeps origin intake and RIB election for every producer.
- The withdrawal shapes of `update-building.md`, "What a Withdrawal Carries", on the direct rail.
- Per-participant ownership of direct routes, and `on-exit` as an operator leaf.
- `bgp-rib` keeps the sent routes of a migrated peer for a new session and a route refresh.

**Behavior to change:**
- A migrated peer's routes take the direct rail (C-1, C-2).
- A process may state its exit disposition at run time.
- A participant may address the peer it created.
- On the origin-intake rail, a repeated offer is not withdrawn and an offer is not answered before the session is admitted.

## Where the behaviour changed

No commit has touched `test/exabgp-compat/api` or `test/exabgp-compat/etc`
since 2026-11-16, so the fixtures of the 18 cases predate every commit below.
The producers changed:

| Commit | Date | What it changed |
|--------|------|-----------------|
| `ed8d787959` | 2026-11-17 | Added scoped origin intake and selected local route writes |
| `a27a951239` | 2026-11-18 | Made the RIB plugin the ordinary dissemination owner, so `announceNLRIBatch` and `withdrawNLRIBatch` hand a peer's routes to `offerOriginBatch` and no longer write them on the direct rail |
| `b3ed7e62ac` | 2026-11-24 | Removed the internal bridge; each script is a bus endpoint, `on-exit` is a static leaf of the endpoint, and `create neighbor ... api <process>` became a tolerated no-op |

The direct rail in `reactor_api_batch.go` still holds every behaviour the
fixtures expect (`buildBatchWithdrawUpdate`, the multi-NLRI build of
`writeDirectAnnounceNLRIBatch`, `peerWithdrawArmed`, `restoreConfigured`). A
peer whose configured dissemination owner supports origin intake never reaches
it.

## Failure Clusters

Each cause below was read at the producer on 2026-12-04. "Read" means the code
path was read and matches the frames in the CI log; "inferred" means the frames
fit the path and one named check is still owed.

1. **Bare `MP_UNREACH_NLRI` withdrawals (9 cases: api-ipv4, api-ipv6,
   api-broken-flow, api-flow, api-mvpn, api-rtc, api-sr-policy, api-vpls,
   api-vpnv4). Read.**
   `offerOriginBatch` captures a build only for an announce, so the attributes
   a withdraw command wrote are dropped before `withdrawOriginFromPeer`. The
   RIB then selects the key absent and `writeSelectedWithdrawal`
   (`selected_flush.go`) writes MP_UNREACH_NLRI alone for every family but
   IPv4 unicast. `docs/architecture/update-building.md`, "What a Withdrawal
   Carries", states that a non-unicast withdrawal carries the caller's
   attributes, and records that dropping them was a defect fixed on
   2026-09-06. RFC 4760 Section 4 allows both shapes, so the page decides:
   the producer regressed, the fixtures are right.
2. **Multi-NLRI batch splits (3 cases: api-attributes-path, api-group,
   api-group-inline). Read.**
   `offerOriginBatch` offers each NLRI in its own `OriginIntake` call and waits
   for that call's settlement before the next, and `selectOrigin` builds a
   one-NLRI batch. The first route is on the wire before the second is
   offered. `docs/architecture/exabgp-bridge.md`, "A group is applied at its
   end", states that such routes leave in one UPDATE.
3. **A script's exit withdraws where the fixture expects the route kept or
   given back (3 cases). The earlier capture named `RetireSelectedOwner`; that
   was wrong.** `hasSelectedOwner` compares the ended process with the
   selecting process recorded on the slot, which is the RIB, so
   `RetireSelectedOwner` matches nothing when a script exits. The withdrawal
   comes from `EndOriginOwnerWithPolicy` with `keep` false:
   `retireOriginCandidate` sends the RIB an origin withdrawal, the key is
   selected absent, and the writer sends an explicit withdrawal.
   - **api-no-respawn, api-on-exit-v4-keep. Inferred.** ExaBGP keeps the
     routes of a helper it detected as API 4 at run time. `ze exabgp migrate`
     writes `on-exit keep` only when the API version is pinned to 4
     (`resolveEndpointOnExit`, `isExaBGPAPIVersion4`), neither fixture pins
     it, and the wrapper has no way to tell the engine at exit which API its
     script was held to. Check owed: the migrated config of each case carries
     no `on-exit` leaf.
   - **api-on-exit-configured. Read.** The withdrawal is followed by
     `restoreConfiguredOrigin`, so the peer sees a withdrawal and then the
     configured route. The fixture expects the configured route to replace
     the script's route with no withdrawal between them, which the direct
     rail's `restoreConfigured` did.
4. **A route announced twice in one batch is withdrawn (api-fast, and the
   first unexpected frame of api-flow). Inferred; the earlier capture called
   this an ordering mismatch.** The peer received the announcement of
   1.1.0.0/25 and then a withdrawal of the same 1.1.0.0/25, which no command
   asked for. The batch dispatches the same announce twice and the bridge log
   shows the batch's commands in flight together. The second `issueOriginal`
   invalidates the first receipt, which cancels the first call's context; the
   first `offerIssuedOrigin` then fails and `compensateOriginIntake` withdraws
   the origin the second call is about to offer again. Check owed: a reactor
   test that offers one origin twice concurrently and counts withdrawals. The
   direct rail suppressed the repeat (RFC 4271 Section 9.2).
5. **A peer the script created cannot be deleted by it (api-v6-vocabulary).
   Read from the log.** `peer create 127.0.0.9 ... api api-v6-vocabulary` is
   answered done; `peer delete 127.0.0.9` is refused by the bus send gate
   because the endpoint's `send > to` list, written by the migration from the
   configured neighbor, does not cover `/bgp/ip/127.0.0.9`. The script exits
   on the refusal and its route is withdrawn, which is the frame the mock
   reports. `convertNeighborCreate` drops `api <process>` on the claim that a
   runtime peer inherits bus wiring; it does not when `send > to` is a list.
6. **api-packets-receive fails in CI and passes locally. Not established.** On
   its second connection the peer received a withdrawal of 10.0.2.0/24 where
   the announcement of 10.0.1.0/24 was expected, and the announce command was
   answered "BGP selected output did not settle" after a write to the first
   connection met a broken pipe. A CI reproduction with the daemon log is owed.
7. **An announcement is answered done before the RIB has admitted the session
   (functional test 1488 `update-text-sr-policy-addpath`, Ze's own
   `send bgp * update text`, added 2026-12-04 from the main session's
   diagnosis). Cause read; the CI window is inferred.** The peer's first
   message after OPEN is the shutdown Cease: the add and the del were both
   answered OK and nothing reached the wire. `selectedDispatch.originIntake`
   (`rib_origins.go`) waits in `originBarrier`, whose loop visits only the
   destinations the RIB has admitted for that peer and owner. With none
   admitted it returns at once, and `originResult` answers `Announced` 0 with
   an admission whose outcome is retained and no error.
   `offerIssuedOrigin` accepts that answer. The RIB admits a destination only
   when it handles the session's up state (`updateSelectedDestination`,
   `destinationOwnerUp`). So between the reactor's Established and that
   handling, an announce is answered as done with nothing written, and a del
   that follows removes the retained origin before any worker sends it. No
   log line times the admission, so the window in CI is inferred. Cluster 6
   may be the same window.

The "event delivery: the plugin declared an event the peer does not grant it"
warnings in the same logs are not a cause: every route reaches the wire and
only its shape or its lifetime differs.

## What the check of the framing found

The framing handed to this design was: an ExaBGP script's announcements go on
the direct rail, and the switch sits on the script's bus endpoint, written by
`ze exabgp migrate`. It was checked against the code and the pages. Each row
is a conflict or a correction, with its source.

| # | Finding | Source read | Consequence |
|---|---------|-------------|-------------|
| K-1 | ExaBGP does keep an outgoing table per neighbor. What it lacks is an election and any propagation between neighbors | `exabgp-bridge.md`, "One write is one batch" ("holds what that read returned in its outgoing RIB"); `exabgp-differences.md`, "A route aimed wider than a `clear adj-rib out`"; the comment of `neighborNeedsRIB` (`internal/exabgp/migration/migrate.go`) | `bgp-rib` stays loaded for a migrated config: it is what keeps the sent routes for a new session and a route refresh. The placeholder name `rib bypass` says more than the design does |
| K-2 | The direct or intake choice is made per destination, never per sender, and two pages forbid direct output around a peer's configured ordinary owner | `offerOriginBatch` (`origin_intake.go`): a peer is direct when its `DisseminationOwner` is unset or explicit; `process-protocol.md`: "A peer without an ordinary selecting owner keeps direct origination" and "It does not grant direct output around the provider" | A switch on the endpoint departs from those statements. A switch on the peer agrees with them |
| K-3 | A direct route does not survive a reconnect on a peer the RIB owns | `handleStructuredState` (`plugins/rib/rib.go`): the SENT-history replay (`collectPeerUpReplay`) runs only when the destination is not an ordinary one; an ordinary destination replays its current selection, which holds no direct route. `directOriginTable` records contributions and replays nothing at session up | With the switch on the endpoint, a script's routes are lost when the session flaps, which `neighborNeedsRIB` says ExaBGP keeps. With the switch on the peer, the existing SENT-history replay restores them |
| K-4 | Two writers on one peer's Adj-RIB-Out are arbitrated only by the final writer, and one case is silently wrong | `adjOutWrite.allow` (`session_ownership.go`): a direct announce takes the slot whoever held it; a direct withdrawal of a slot holding a received route is owed to the RIB's recovery election (`owesWithdrawal`, whose rule is taken from `update-building.md`, "Shared ownership admission"; its body was not read); a direct withdrawal of a slot a selecting process holds for a local origin is written, and nothing tells the RIB. Only a registry retirement and an own-route withdrawal are restricted there. `directOriginTable` and `originReceiptStore` are separate records with no arbitration between them | With the switch on the endpoint, the same prefix announced by a script and by a RIB-fed producer toward one peer can leave the peer without the route the RIB believes it sent. With the switch on the peer, no selecting process writes to that peer |
| K-5 | A migrated config with two neighbors probably re-advertises routes learned from one to the other, which ExaBGP never does. Inferred | `selectedDispatch.publish` shares each changed winner with every destination batch; `learnedExportAbsences` says an IBGP peer with no export policy receives no learned route, so one with a policy does; `migrateSingleNeighbor` writes `filter export { final accept; }` on every migrated peer | A switch on the peer ends it, because the RIB dispatches nothing to a peer it does not own. A switch on the endpoint leaves it. Check owed: two mock peers, one sending a route |
| K-6 | The registration principle is kept when the leaf is BGP's own and names no plugin | `ai/META-DECISIONS.md`, "Code and dependencies"; precedents written by the migration and usable by any operator: `on-exit`, `session as-set accept`, `session flowspec-redirect-next-hop`, the import and export `final accept` filters | The leaf states what a peer's output is. No engine or config code names ExaBGP |
| K-7 | Two lines of `exabgp-differences.md`, "One wrapper endpoint per script", record as accepted differences what AC-3 and AC-6 require | "A scoped script does not reach a peer created at run time"; "a script that changes its own API version at run time no longer changes whether its routes are withdrawn when it exits" | The page and the fixtures disagree, and the page is the later text (2026-11-24 against fixtures of 2026-10). The run-time keep removes the second line. The first line is C-8: grant the created peer, or keep the difference and have the test judge rule on api-v6-vocabulary |
| K-8 | Two page passages describe code that no longer exists | `exabgp-bridge.md`, "A neighbor command is one of three things": `api <process>` becomes `attach exabgp-bridge`; `process-protocol.md`, "Original local output across process and Peer lifetimes": "The ExaBGP bridge still owns child-script `on-exit keep`/`withdraw`" and "No generic plugin `on-exit` leaf is introduced here" | Both passages were corrected on 2026-12-04 to what the code does today: `convertNeighborCreate` reads `api <process>` and drops it, and the `on-exit` leaf of an endpoint is read by `sourceGenerationCleanup` and `emitParticipantExit` |
| K-9 | Clusters 1 and 2 change the shape of a valid UPDATE, never its effect on the peer | `ai/META-DECISIONS-SITUATIONAL.md`, "ExaBGP compatibility": compatibility is the same effect on the remote router, not a byte-for-byte copy; RFC 4760 Section 4 | On the intake rail they are not compatibility defects by that rule. On a migrated peer the direct rail restores the recorded bytes anyway. C-3 asks what Ze's own API owes |

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Per-destination choice of rail | `internal/component/bgp/reactor/origin_intake.go` `offerOriginBatch` | Sends a local-origin batch to origin intake only for a peer whose configured ordinary owner declares it, and leaves every other peer on the direct rail | Extends: a peer marked as taking no selected output resolves no ordinary owner, so the existing partition puts it on the direct rail. No second test is added to the partition |
| Resolution of a peer's ordinary owner | `internal/component/plugin/server/dissemination.go` `ResolveDisseminationOwner`; callers in `bgp/config/dissemination.go`, `reactor/dissemination_snapshot.go`, `reactor/origin_grants.go` | Answers the one process whose declared grants make it the peer's selecting owner, or none | Extends: every resolution answers none for a marked peer, from one place |
| Direct announce and withdraw builders | `reactor/reactor_api_batch.go` `writeDirectAnnounceNLRIBatch`, `announceBatchToPeers`, `withdrawBatchFromPeers`, `buildBatchWithdrawUpdate`, `planBatchAttrs` | Builds one UPDATE per batch for a peer that groups updates, and a non-unicast withdrawal carrying the caller's attributes | Does not apply a change: reused as it stands |
| Duplicate suppression at the final writer | `reactor/session_ownership.go` `adjOutWrite.allow`, `holdsLocal`, `suppressesLocalDuplicate` | Withholds a local announce whose final bytes equal the slot's, under the socket lock | Does not apply a change: it is what answers cluster 4 on the direct rail |
| Per-participant ownership of direct routes | `reactor/origin_direct.go` `directOriginTable`, `endDirectOriginOwner`, `withdrawDirectWithOwnership` | Records each process's direct routes per peer, keeps them on exit when `keep` is set, re-announces a surviving participant's route, and withdraws with `RestoreConfigured` otherwise | Does not apply a change: it is the exit behaviour clusters 3 expect |
| Configured route given back | `reactor/peer_static_restore.go` `restoreConfigured` | Takes a withdrawn NLRI the peer's config also announces out of the withdrawal and sends the configured route in its place | Does not apply a change |
| SENT-history replay | `bgp/plugins/rib/rib.go` `handleStructuredState`, `rib_replay.go` `collectPeerUpReplay`; `replay_transition.go` `classifyLocalReplaySource` | On a peer that is not an ordinary destination, re-advertises the stored sent routes at session up, as an initial-replay batch that `originBatchEligible` keeps off origin intake and the final writer admits under `adjOutInitial`, and on a route refresh (`replayLegacyRefresh`). `classifyLocalReplaySource` checks that a direct route's contribution is still current on the refresh's replay offer alone: the session-up replay makes no such check (A-7) | Does not apply a change: it is how a direct route survives a reconnect (K-3, A-1) |
| Exit disposition of an endpoint | `internal/component/plugin/yang/ze-plugin-conf.yang` leaf `on-exit`; readers `reactor/register_source_lease.go` `sourceGenerationCleanup` and `plugin/server/dispatch.go` (participant-exit event) | A static leaf read from the process's config at exit | Extends: the process may state its disposition at run time, and both readers ask one accessor |
| Migration of `on-exit` | `internal/exabgp/migration/migrate_bus.go` `resolveEndpointOnExit`, `isExaBGPAPIVersion4` | Writes `on-exit keep` for an explicit keep or a pinned API 4, and nothing for an explicit withdraw | Replaces the API-version half: the wrapper states it. The migration writes what the ExaBGP config wrote, withdraw included |
| Script API version | `internal/exabgp/bridge/bridge_script_version.go` `ScriptVersion.Detect` | Holds a script to the API of its first telling command, inside the wrapper | Extends: the wrapper states the exit disposition when the version is decided |
| Bus send-target gate | `plugin/server/command.go` `PermitSenderPeer`; `Peer.maySend` | Refuses a plugin's command or route toward a peer its compiled `send > to` list does not cover | Extends: the compiled graph adds a created peer to its creator's targets |
| Run-time peer creation | `reactor/reactor_peers.go` `AddDynamicPeer`, `recordCreatedPeerLocked`; `bgp/plugins/cmd/peer/create.go` `handleBgpPeerCreate`; `internal/exabgp/bridge/bridge_neighbor.go` `convertNeighborCreate` | Builds and records a peer from a command, with no record of who created it; the wrapper drops `api <process>` | Extends: the creating participant is recorded with the peer |
| Origin receipt replacement | `reactor/origin_receipt.go` `issueOriginal`, `origin_intake.go` `offerIssuedOrigin`, `origin_intake_compensation.go` `compensateOriginIntake` | A second offer of one key invalidates the first receipt; a first call still in flight fails and compensates with a withdrawal | Extends: an offer identical to the one in flight joins it (cause inferred, A-3) |
| Peer-up delivery | `reactor/peer_up_delivery.go` `startEstablishedSession`, `awaitPeerUpDeliveryForMarker`; `plugin-system.md`, "Peer-up barrier" | The engine delivers the up state to one plugin at a time and waits for each result on the delivery goroutine (`onPeerStateChangeTo`, `bgp/server/events.go`). The reactor records, per session, that the whole notification returned (`Session.awaitPeerUpDeliveryReturn`) and, for a plugin that declares the peer-up barrier, that it acknowledged (`sessionPluginReadiness.AcknowledgePeerUp`). It holds no record for the deciding process, which declares no barrier | Extends: the delivery loop also records the deciding process's acknowledgement for the session, and an origin offer toward an established session waits on that record (A-4) |

## Design documents

Written on 2026-12-04 from `./le spec design documents`, after C-1 and C-2
were answered. Every decision row of a derived page has a verdict. Four
verdicts are `departs`, on three pages. Three wait on a choice that is still
open: C-3 (the withdrawal shape on a peer that keeps selected output) and
C-8 (the creator grant, and the first of the two lines of the differences
page), and the other option of each choice turns its row into `agrees`. The
fourth, the second line of the differences page, follows from AC-3.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | The exit disposition is an engine operation a forked plugin sends over its connection, the creator grant is a fact of the compiled delivery graph, and the wrapper that uses both is always an external process (invariant 4). |
| `ai/doors/bgp-engine.md` | Boundaries | the door covering `internal/component/bgp/reactor` | "Never name a plugin package from the reactor." | agrees | The leaf makes the owner resolution answer none. The reactor reads the resolved owner as it does today and names neither `bgp-rib` nor the wrapper. |
| `ai/doors/bgp-plugins.md` | Boundaries | the door covering `internal/component/bgp/plugins/cmd/peer` | "A barrier or a report is about timing, never about permission." | agrees | The cluster 7 wait delays the answer to an offer until the deciding process took the session. It grants nothing and refuses nothing, and the end of the session releases it. |
| `ai/doors/plugin-infra.md` | Boundaries | the door covering `internal/component/plugin/server` | "One engine-op entry per RPC." | agrees | The exit disposition statement is one engine-op entry, reached by the JSON path and the direct path alike. |
| `ai/doors/system-plugins.md` | Boundaries | the door covering `internal/plugins/exabgp` and `internal/exabgp` | "Every plugin here can run in another process." | agrees | The wrapper states its exit disposition through the SDK call, over its own connection. |
| `ai/META-DECISIONS.md` | Code and dependencies | an owner rule, added beyond the derivation | "code name a specific feature, plugin, field or path is wrong, however" | agrees | Invariant 2: the leaf is BGP's own and names no plugin, and the operation and the grant are open to any process (K-6). |
| `ai/META-DECISIONS-SITUATIONAL.md` | ExaBGP compatibility | an owner rule, added beyond the derivation | "done, not asked. It lives only in the bridge and the migration." | agrees | What is ExaBGP's own stays in the wrapper (the API version a script is held to, and the statement the wrapper makes from it) and in the migration (it writes the leaf, and `on-exit` as the ExaBGP config wrote it). The peer leaf, the exit disposition operation and the creator grant are general mechanisms of BGP and of the bus that name no ExaBGP, as `session as-set accept` is. |
| `ai/META-DECISIONS-SITUATIONAL.md` | ExaBGP compatibility | an owner rule, added beyond the derivation | "same effect on the remote router, not a byte-for-byte copy." | agrees | K-9: clusters 1 and 2 change the shape of a valid UPDATE and never its effect. The direct rail restores the recorded bytes on a migrated peer anyway; C-3 asks what a peer that keeps selected output owes. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | the `// Design:` page of `internal/component/bgp/reactor/peer_static_restore.go`; modified by this spec | "the switch that says so sits on the BGP peer" | agrees | The row is C-1 and C-2 as Thomas answered them, and this design is its implementation: the leaf is on the peer, `ze exabgp migrate` writes it false, and no endpoint or wrapper declaration decides the rail. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same page | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | The design adds no config root, no runner and no endpoint setting for ExaBGP. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same page | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Neighbor inspection is not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same page | "request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready`" | agrees | The delivery of received UPDATEs to the wrapper is not touched. |
| `docs/architecture/exabgp-bridge.md` | Facts | same page | "ExaBGP 6.0 keeps the routes an API command announces in the outgoing table of each neighbor the command matches, and a new session of that neighbor is sent every route the table holds." | agrees | The direct rail with `bgp-rib`'s sent-history replay gives a migrated peer the same two properties: its routes are kept per peer, and a new session is sent them again (AC-9, A-1). |
| `docs/architecture/exabgp-bridge.md` | Facts | same page | "ExaBGP 5.0.15 sends a neighbor's new session every route its outgoing table holds." | agrees | Same as the row above, for the 5.0 line. |
| `docs/architecture/exabgp-bridge.md` | Facts | same page | "ExaBGP 6.0 decides what happens to the routes of a helper that exited in this order: the on-exit word of its process block when one is written, then keep for a helper held to API 4, then withdraw for a helper held to API 6 and for one whose API is undecided." | agrees | The precedence of the run-time statement is this order: the operator's leaf, then the wrapper's statement of keep for a script held to API 4, then withdraw (AC-3, AC-10). |
| `docs/architecture/exabgp-bridge.md` | Facts | same page | "ExaBGP 4.2.25 and 5.0.15 hold no on-exit word, no exit marker and no withdrawal of a helper's routes: the rule that decides what happens to an exited helper's routes exists from 6.0 only." | agrees | A script held to API 4 keeps its routes, which is what these releases do; the wrapper states keep for it. |
| `docs/architecture/exabgp-bridge.md` | Facts | same page | "ExaBGP 6.0 sends a neighbor no route it received from another neighbor: a received route is written to the incoming table of the neighbor it came from, and the writers of an outgoing table that were read take a configured route or an API command." | agrees | A peer whose leaf is false is sent no route learned from another peer (AC-8, K-5). |
| `docs/architecture/exabgp-bridge.md` | Facts | same page | "ExaBGP 6.0 create neighbor and peer create take the api word any number of times, each followed by a process name, and record those names as the api processes of the neighbor they create." | agrees | The creator grant gives the creating script the peer it created (C-8). A name other than the script's own is C-4: ExaBGP accepts it, and option (a) of C-4 would refuse it as a documented difference. |
| `docs/architecture/exabgp-bridge.md` | A group is applied at its end | same page | "gives none. The routes of a closed group are translated, netted and sent as one" | agrees | AC-2: on the direct rail a batch is built as one UPDATE for a peer that groups updates (`announceBatchToPeers`). |
| `docs/architecture/exabgp-bridge.md` | Script exit, respawn, and route ownership | same page | "Route ownership belongs to the BGP engine per participant, the same way the" | agrees | The engine keeps ownership per participant (`directOriginTable`) and the wrapper gains no ledger. The run-time statement changes which word the engine reads at exit, never who holds the routes. The section's sentence on what the migration writes is rewritten with phase 3. |
| `docs/architecture/exabgp-bridge.md` | One bus endpoint per ExaBGP process | same page | "each ExaBGP script is an ordinary `bus { endpoint <name> { ... } }` stanza" | agrees | The switch is on the peer and the exit disposition is stated at run time, so the endpoint stanza gains no setting. |
| `docs/exabgp/exabgp-differences.md` | One wrapper endpoint per script (bus model differences) | added beyond the derivation: the page records as accepted two differences this design removes | "A scoped script does not reach a peer created at run time." | departs | C-8 option (a): the creator grant lets a script reach the peer it created, and the line is removed. Under option (b) the line stays and the test judge rules on api-v6-vocabulary. |
| `docs/exabgp/exabgp-differences.md` | One wrapper endpoint per script (bus model differences) | same page | "an in-wrapper ledger, a script that changes its own API version at run time no" | departs | AC-3: the wrapper's run-time statement makes the API a script is held to decide again whether its routes are kept, with no ledger in the wrapper. The sentence is removed with phase 3. |
| `docs/architecture/api/process-protocol.md` | Design decisions | the `// Design:` page of `internal/component/bgp/config/dissemination_config.go`; modified by this spec | "Every engine operation names the message it carries or `none` with a reason" | agrees | The exit disposition operation declares that it carries no bus message, with its reason: it states the caller's own disposition and addresses no participant. |
| `docs/architecture/api/process-protocol.md` | Design decisions | same page | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event is added and none is dropped. The sent-history replay rests on `bgp-rib` receiving every sent event of a migrated peer, which this row guarantees. |
| `docs/architecture/api/process-protocol.md` | Design decisions | same page | "is dropped when it fails, and ze starts without it" | agrees | `bgp-rib` on a migrated config is declared by the config as it is today; the leaf changes its role on a peer, never whether it loads. |
| `docs/architecture/api/process-protocol.md` | Mutating local-origin intake | same page | "keeps direct origination; an absent or unready configured owner refuses intake." | agrees | The peer placement is this sentence applied: a peer whose leaf is false resolves no ordinary selecting owner, so it keeps direct origination, and `offerOriginBatch` gains no second test. |
| `docs/architecture/api/process-protocol.md` | Original local output across process and Peer lifetimes | same page | "name branch. Rejected or failed replay is an error. It does not grant direct" | agrees | No direct output is granted around a provider: a peer has an ordinary owner, and every local origin goes to it, or it has none. The endpoint placement Thomas did not take would have departed from this. |
| `docs/architecture/update-building.md` | Design decisions | the `// Design:` page of `internal/component/bgp/reactor/selected_flush.go` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | The precedent for the leaf: a peer setting any operator may write, which `ze exabgp migrate` writes. The direct rail keeps that gate. |
| `docs/architecture/update-building.md` | Design decisions | same page | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write" | agrees | Direct rows and their replay are reused as they stand: a direct route on a migrated peer is replayed at session up and on a refresh under the owner and revision rules of this row. |
| `docs/architecture/update-building.md` | What a Withdrawal Carries | same page | "Until 2026-09-06 every withdrawal took the bare shape, so `send bgp <selector> update text <attributes> nlri <family> del <nlri>` was acknowledged and the attributes never reached the wire." | departs | A migrated peer gets the shape this section states (AC-1). On a peer that keeps selected output the origin-intake rail writes the bare shape for every family but IPv4 unicast, which the section names no rail to allow and calls a defect. Under C-3 option (a) the section is rewritten to say that such a withdrawal is the deciding process's and carries no attributes; under option (b) the code carries them and nothing departs. |
| `docs/architecture/update-building.md` | Local Duplicate Evidence in the Shared Adj-RIB-Out | same page | "Every output rail records through the same final writer. Local advertisements" | agrees | Cluster 4 on a migrated peer is answered here: the second identical announce reaches the final writer, which withholds it (`suppressesLocalDuplicate`). |
| `docs/architecture/api/architecture.md` | Design decisions | the `// Design:` page of `internal/component/plugin/server/dissemination.go` | "A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds to them. Present and empty means nobody" | departs | C-8 option (a): the creator grant puts the peer a participant created among its send targets beside a written list. The row forbids an add or remove form and merging a member's list into its group's, and the grant is neither, so Thomas may read the row as untouched. It is recorded as a departure so that the grant waits for his word. Under option (b) nothing departs. |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "Everything on the bus is a participant named by its configuration path." | agrees | The creator of a peer is recorded as the bus participant whose command created it, and a process states its exit disposition for itself alone. |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "A `receive > from` list limits who may address a participant." | agrees | The creator grant adds no receive side. |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "A send and a receive allow-list of message names" | agrees | The grant covers the target alone; the message kinds stay the endpoint's `send > allow`. |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "compile into one filter per participant" | agrees | The created peer is added in the compiled delivery graph that both gates read; no second filter exists. |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "The bus does not arbitrate between participants" | agrees | Two scripts that announce one prefix to one peer are arbitrated by the engine's per-participant ownership, as today, and the leaf gives a peer one class of writer (invariant 1). |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "One display shows every registered default beside what the operator wrote" | agrees | The display shows the granted peer and the peer creation that produced it (the creator grant's last sentence). |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "it keeps the line intact and places an inline `# implied: ...` comment on the same line" | agrees | The leaf is written by the migration, never implied, so no line gains an implied member. |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "Keep allowing plaintext gNMI on loopback" | agrees | No listener is touched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/bgp/yang/ze-bgp-conf.yang` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Bears on C-6. The row names the IP connection, negotiated capabilities and message encoding, and the leaf is none of them, so the row does not choose between refusing the change and re-establishing the neighbour. Option (b) of C-6 is this row applied to the leaf; option (a) refuses the commit and so never reaches it. Neither leaves a corrected neighbour stopped or restarts an unrelated one. |
| `docs/architecture/core-design.md` | Design decisions | same page | "preserves the originator-chosen next hop on locally originated routes" | agrees | A migrated peer's script routes stay locally originated on the direct rail, so the trailing `next-hop:auto` leaves their next hop as the script wrote it. |
| `docs/architecture/core-design.md` | Design decisions | same page | "The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot" | agrees | `bgp-rib` stays declared on a migrated config. The leaf removes its role as a peer's selecting owner, never the plugin. |
| `docs/architecture/core-design.md` | Design decisions | same page | "reaches the peers without the reactor lock `r.mu`" | agrees | The creator is added to the record of a created peer, and nothing is added to the subscriber's path; a site that adds a peer still replaces the published list under the same hold. |
| `docs/architecture/core-design.md` | Design decisions | same page | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | The leaf is a boolean with a default, so it cannot make a peer definition incomplete. |
| `docs/architecture/core-design.md` | Design decisions | same page | "Ze always starts." | agrees | The design adds no refusal at start: either value of the leaf is served. |
| `docs/architecture/core-design.md` | Design decisions | same page | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | The leaf says which process decides a peer's output and adds no next-hop setting. |
| `docs/architecture/core-design.md` | Design decisions | same page | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | No policy authoring form is added. |
| `docs/architecture/core-design.md` | Design decisions | same page | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain step is added or moved. |
| `docs/architecture/core-design.md` | Design decisions | same page | "Within an export chain, explicit next-hop sets" | agrees | Chain folding is not touched. |
| `docs/architecture/core-design.md` | Design decisions | same page | "are refused on import chains at config load" | agrees | Import chains are not touched. |
| `docs/architecture/core-design.md` | Design decisions | same page | "is published through one queryable implied-filter seam" | agrees | The design inserts no chain member. |
| `docs/architecture/core-design.md` | Design decisions | same page | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The design programs no data plane. |
| `docs/architecture/core-design.md` | Design decisions | same page | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | The design adds no data-plane verdict. |
| `docs/architecture/core-design.md` | Design decisions | same page | "is superseded for the start: ze starts, that feature stays off" | agrees | No data-plane mismatch is involved. |
| `docs/architecture/core-design.md` | Design decisions | same page | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall leaf and no `ze:backend` annotation is touched. |
| `docs/architecture/core-design.md` | Design decisions | same page | "Every data-plane selector names the plane it programs" | agrees | No selector is added. |
| `docs/architecture/core-design.md` | Design decisions | same page | "ze keeps only the management plane running" | agrees | No mandatory or management-plane declaration changes. |
| `docs/architecture/core-design.md` | Design decisions | same page | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | No firewall leaf is touched. |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | anchored to `internal/component/bgp/reactor/adj_rib_out.go` | "The order of one prefix (an announcement then its withdrawal, a route then its replacement) is still owed." | agrees | AC-12 rests on it: on a peer that keeps selected output, the add and then the del of one prefix reach the peer in that order. The design asserts no order between different prefixes on that rail. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | anchored to `internal/component/bgp/config/filter_insertion.go` | "starts each declared external program in query mode, never its run loop" | agrees | The wrapper's declaration is unchanged: the exit disposition is stated at run time, never at Stage 1. |
| `docs/architecture/plugin/plugin-system.md` | Peer-up barrier | same page | "delivers the peer-up event to one plugin at a time and waits for each" | agrees | The cluster 7 wait extends this delivery: the loop that waits for each result records the deciding process's, and an origin offer waits on that record (A-4). |
| `docs/architecture/route-selection.md` | Design decisions | the `// Design:` page of `internal/component/bgp/config/aigp_binding_test.go` | "The BGP RIB resolves next hops against directly connected networks" | agrees | `bgp-rib` keeps loading its connected source. The design changes which peers it selects output for, never how it resolves a next hop. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/bgp/yang/ze-bgp-api.yang` | "The pipe wins: a command path names the subject and stops" | agrees | `create bgp peer` gains one keyword for the peer's setting. No scope, presentation or format word joins a command path. |
| `docs/architecture/api/commands.md` | Design decisions | same page | "A pipe operation works on the answer of the command before it." | agrees | No pipe operation is added or changed. |
| `docs/architecture/api/commands.md` | Design decisions | same page | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | No restart marker is read or written. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/bgp/yang/ze-bgp-conf.yang` | "we should use/store the hash of the yang we pre-compiled" | agrees | The leaf and the operation are YANG source; the pre-compiled schema is regenerated with them and its hash check is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same page | "A fresh download generates the built-in YANG cache on its first build." | agrees | No generated YANG file is added to Git. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same page | "The interactive CLI and config editor follow shell key conventions" | agrees | No key handling is touched. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to `internal/component/bgp/yang/ze-bgp-conf.yang` | "The hierarchical printer drops the braces at the edge of the tree" | agrees | The leaf is a plain boolean in the peer's `behavior` container, and the migration writes it through the same serializer, so the printer needs no new form. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | the `// Design:` page of `internal/component/plugin/server/grammar_audit_test.go` | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`." | agrees | The leaf sits under the BGP peer; no top-level block is added. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | same page | "BGP family selection uses `show bgp family <afi> <safi>`." | agrees | No operational command path is added. |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `internal/component/bgp/reactor/recovery_owed.go` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | No fixture and no comparison rule changes: the 18 cases and the `old-4.2` cases run as they stand. |
| `docs/architecture/testing/interop.md` | Design decisions | same page | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No interop suite or capability is added. |
| `docs/architecture/testing/interop.md` | Design decisions | same page | "Repair the scoped VPN helper startup race in spec #4." | agrees | That repair and its fixture are not touched. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | anchored to `internal/component/bgp/reactor/adj_rib_out.go` | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | No refusal class is added, and the direct rail records its refusals as today. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to `internal/component/bgp/reactor/link_scope.go` | "The unit of an interface or neighbor change re-advertisement is the candidate family toward the peer whose answer changed" | agrees | No re-advertisement rail is changed. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | same page | "runs the first flip immediately, then coalesces bursts behind a per-peer cooldown" | agrees | Not touched. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | same page | "A peer's link scope is published by the watch fan-out, the configuration reload and the establishment" | agrees | Not touched. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | same page | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support." | agrees | No route suppression is added. |
| `docs/guide/graceful-restart.md` | Design decisions | the `// Design:` page of `internal/component/bgp/config/gr_marker_doctor_test.go` | "use symmetric `short-lived` and `long-lived` containers inside `graceful-restart`" | agrees | No graceful-restart configuration is touched. |
| `docs/architecture/storage-backends.md` | Design decisions | the `// Design:` page of `internal/component/bgp/config/gr_marker_reservation_test.go` | "Configuration restore uses the active saved filter records in an existing backup." | agrees | No restore path is read or written. |
| `docs/architecture/storage-backends.md` | Design decisions | same page | "During a live configuration restore, stage the selected configuration with its filter inputs." | agrees | No filter input is added. |
| `docs/architecture/storage-backends.md` | Design decisions | same page | "Keep the BGP graceful-restart marker beside the database" | agrees | No restart marker is read or written. |
| `docs/architecture/fleet-config.md` | Design decisions | the `// Design:` page of `internal/component/bgp/plugins/cmd/peer/fleet_samples.go` | "installs it on the running listener at that reload" | agrees | No managed listener or certificate is touched. |
| `docs/architecture/fleet-config.md` | Design decisions | same page | "An authorized operator can commit the first or a later version of a declared device" | agrees | No fleet surface is touched. |
| `docs/architecture/fleet-alarms.md` | Design decisions | the `// Design:` page of `internal/component/plugin/server/managed_alarms.go` | "For a declared device that has never connected" | agrees | No alarm is touched. |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `internal/component/plugin/server/command.go` | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No web or looking-glass surface is touched. |
| `docs/architecture/web-interface.md` | Design decisions | same page | "Login form + session cookie (matching the web UI), plus header auth for scripts/programs." | agrees | Same. |
| `docs/architecture/web-interface.md` | Design decisions | same page | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | Same. |
| `docs/architecture/web-interface.md` | Design decisions | same page | "Enforce each authenticated user's RBAC profile against the underlying show commands" | agrees | Same. |
| `docs/architecture/web-interface.md` | Design decisions | same page | "is sent to the login page and returned to the page it asked for after login" | agrees | Same. |
| `docs/architecture/web-interface.md` | Design decisions | same page | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | Same. |
| `docs/architecture/web-interface.md` | Design decisions | same page | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | Same. |
| `docs/architecture/web-interface.md` | Design decisions | same page | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Same. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | the `// Design:` page of `internal/component/plugin/server/managed_apply.go` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No listener or certificate is touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | same page | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | Same. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | same page | "A certificate that cannot be presented never stops ze from starting." | agrees | Same. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | same page | "answers on every listener the operator configures, HTTP or HTTPS" | agrees | Same. |
| `docs/features/interfaces.md` | Design decisions | the `// Design:` page of `internal/component/plugin/server/ensure.go` | "`ze init` claims every discovered device by default" | agrees | `ze init` is not touched. |
| `docs/features/interfaces.md` | Design decisions | same page | "`ze init --confirm` takes only an explicit answer" | agrees | Same. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | anchored to `pkg/plugin/sdk/sdk.go` | "An install of Ze that is not a package lives under /usr/local" | agrees | The design installs nothing and changes no launcher; a migrated endpoint still runs `ze exabgp plugin` through it. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same page | "The launcher runs the latest installed version" | agrees | Same. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same page | "The systemd unit that ze install systemd writes runs the launcher." | agrees | Same. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same page | "Old versions are kept: installing a version removes no other." | agrees | Same. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same page | "The version commands take the spelling the CLI grammar requires" | agrees | No `ze` command is added. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same page | "There is no install.sh." | agrees | Same. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same page | "Ze does not require root to run." | agrees | Same. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same page | "A first-release version directory holds ze alone" | agrees | Same. |

## Design

### A peer that takes no selected output

One boolean leaf on the BGP peer says whether the peer's output is elected.
It is BGP's own setting and any operator may write it. The name is a
placeholder (C-5).

| Field | Type | Description |
|-------|------|-------------|
| `selected-output` in the peer's `behavior` container, inherited from the group as `group-updates` is | boolean, default true | True: the peer takes the output its ordinary deciding process selects, as today. False: the peer has no ordinary deciding process. Routes announced to it are sent as announced, and Ze sends it no route learned from another peer |

What false changes, each through a mechanism that exists:

1. Every resolution of the peer's ordinary owner answers none. `offerOriginBatch`
   then leaves the peer on the direct rail for every producer: a script, the
   operator's CLI, a plugin, an accepted redistribution.
2. The engine's state facts mark the peer as not a selected destination, so
   the RIB starts no selection worker for it and dispatches it nothing (K-5).
3. `bgp-rib` keeps its grants on the peer. It still stores the routes the
   peer sends, records what was sent to it, and replays that history at
   session up and on a route refresh, as it does for any peer that is not an
   ordinary destination (K-3).
4. A process that claims the role explicitly, such as a route server, is not
   affected: the leaf removes the ordinary owner only.

`ze exabgp migrate` writes the leaf as false on every peer it migrates, and
keeps declaring `bgp-rib` as it does today. `create bgp peer` takes a keyword
of the same name, and the wrapper sends it with every `create neighbor`, so a
peer a script creates behaves as its configured peers do. A peer written by
hand without the leaf keeps today's behaviour, whichever process announces to
it.

A reload that changes the leaf on a running peer is refused, naming the peer
and the fix (C-6): the routes admitted on one rail have no record on the
other.

### What the direct rail resolves, per cluster

| Cluster | Resolved by the direct rail | Evidence (function read) | What remains |
|---------|-----------------------------|--------------------------|--------------|
| 1 | Yes | `withdrawNLRIBatch` passes a peer with no ordinary owner to `withdrawDirectWithOwnership`, then `writeWithdrawNLRIBatch`, `withdrawBatchFromPeers` and `buildBatchWithdrawUpdate`, which adds the block `planBatchAttrs` plans to MP_UNREACH_NLRI for every family but unicast | The intake rail still writes the bare shape for Ze's own API (C-3) |
| 2 | Yes | `announceBatchToPeers` builds one UPDATE per unit, and `nlriUnitLen` makes the unit the whole batch for a peer that groups updates | The intake rail still offers one NLRI at a time (C-3). A-6: the three cases keep `group-updates` true |
| 3, api-on-exit-configured | Yes | `endDirectOriginOwner` withdraws with `RestoreConfigured`; `writeWithdrawNLRIBatch` calls `restoreConfigured`, which sends the configured route and takes the NLRI out of the withdrawal | Nothing |
| 3, api-no-respawn and api-on-exit-v4-keep | No | `directOriginTable.endOwner` keeps the routes only when `keep` is true, and `sourceGenerationCleanup` reads `keep` from the static leaf alone | The run-time statement below |
| 4 | Yes | The direct rail issues no receipt. The second identical announce reaches `adjOutWrite.allow`, where `holdsLocal` finds the slot's signature and NLRI equal and `suppressesLocalDuplicate` withholds it. No withdrawal is produced | The intake rail's defect, fixed below for Ze's own API |
| 5 | No, independent | `PermitSenderPeer` refuses a target the compiled graph does not hold unless the rule's target is every peer | The creator grant below |
| 6 | Not established | "BGP selected output did not settle" is produced only by `selectedBarrierError` (`rib_selected_failure.go`), which a peer with no selection worker cannot reach | The case is run in CI on the direct rail. If cluster 7's window is its cause, the hold below covers a RIB-fed peer |
| 7 | Not applicable: Ze's own API on a RIB-fed peer | See the cluster | The hold below |

### A process states its exit disposition at run time

ExaBGP decides at exit: a helper with no `on-exit` word keeps its routes when
it was held to API 4 and loses them when held to API 6. The version is known
only once the script writes its first telling command, which is before its
first route. The wrapper therefore states the disposition, never the version:
`exabgp-bridge.md` keeps the API version inside the translator.

One engine operation, open to any process for its own incarnation:

| Field | Type | Description |
|-------|------|-------------|
| disposition | enumeration: `keep`, `withdraw` | What happens to the routes this process incarnation originated when it exits |

Rules:

1. An `on-exit` leaf the operator wrote wins, `withdraw` included. With no
   leaf, the process's last statement decides. With neither, the routes are
   withdrawn, as today.
2. The statement binds one incarnation. A restarted endpoint starts with none.
3. The reactor's cleanup and the participant-exit event read the same answer.
4. The wrapper states `keep` when its script is held to API 4, at start when
   the version is pinned and at detection otherwise, and states `withdraw` if
   a later `api version` line moves the script to API 6.
5. `ze exabgp migrate` writes `on-exit keep` or `on-exit withdraw` when the
   ExaBGP process wrote one, and nothing otherwise. Its rule for a pinned
   API 4 is removed: the wrapper is the one place that knows the version.

The operation carries a YANG registration, works over both transports, and
is refused before the handshake ends. It declares that it carries no bus
message, with its reason: it states the caller's own exit disposition and
addresses no participant.

### The peer a participant created is in its send scope

The reactor records, with a peer created at run time, the bus participant
whose authenticated command created it. The record lives with the created
peer, so a restore of created peers carries it. A peer the operator created
has no creator.

The compiled delivery graph adds the created peer's path to its creator's
send targets. Both gates read that graph, so the creator's commands
(`PermitSenderPeer`) and its routes (`Peer.maySend`) reach the peer. The
grant covers the target only: the message kinds the endpoint may send are
still its `send > allow`. It ends when the peer is removed. No receive grant
is added, which matches an ExaBGP `api` block that names a process and no
direction. The display of a participant's effective bus entries shows the
granted peer and the peer creation that produced it, as it shows the line
behind every other entry.

The wrapper keeps accepting `api <process>`. A name other than the script's
own is C-4.

### Two fixes on the origin-intake rail

They reach Ze's own API, which stays on the RIB path for every peer that
keeps selected output.

1. **Repeat offer (cluster 4).** An offer that names the producer, source,
   key, peer and build of an offer still in flight joins that offer and
   returns its result. It issues no new receipt, so nothing is cancelled and
   nothing is compensated. An offer with a different build replaces the
   earlier one as today.
2. **Offer before admission (cluster 7).** An origin offer toward a peer
   whose current session is Established waits until the up state of that
   session has been delivered to the peer's deciding process, which is when
   the RIB admits the destination. The wait is bounded by the request's
   deadline and ends at once when the session ends. An offer toward a peer
   with no session is retained as intent, as today. An answer of zero
   announcements with no admitted destination is then reachable only for a
   peer that is down, where it is true.

   The wait is on the deciding process's own delivery, never on the whole
   peer-up notification. The notification returns only once every plugin's
   handler has, and a plugin that announces from inside its handler
   (`bgp-watchdog`, `handleStateUp`) would wait on a notification that its own
   handler holds open. The reactor records no acknowledgement for the deciding
   process today (A-4), so the delivery loop records it, as it already does
   for a plugin that declares the peer-up barrier. An offer from the process
   whose own delivery is running does not wait: it is retained as today.
   That the deciding process then sends a retained origin when it admits the
   session is taken from cluster 7's reading and was not read at the
   producer; the delivery order between the deciding process and such a
   plugin was not read either (A-4).

### Invariants

1. One peer has one class of writer for local routes: the deciding process,
   or the producers themselves. The leaf chooses, per peer.
2. No engine or config code names ExaBGP or a plugin. The leaf, the
   operation and the creator grant are each usable by any operator or plugin.
3. A hand-written peer with no leaf behaves as it does today.
4. Every feature works when the plugin runs in another process: the
   operation is an RPC, and the grant is a fact of the compiled graph.

## Data Flow

### Entry Point
- A line an ExaBGP script writes on its stdout, read by the wrapper and sent
  to the daemon as a `send bgp <selector> update text ...` command.
- The same command from Ze's own API, CLI or a plugin.
- The peer leaf, read from the config tree at load and at reload.
- The wrapper's statement of its exit disposition, a plugin RPC.
- `create bgp peer`, a command, from a script's `create neighbor`.

### Transformation Path
1. The wrapper translates and nets one batch of lines (`internal/exabgp/bridge`).
2. The update command builds an NLRI batch and calls the reactor's batch API.
3. `offerOriginBatch` reads each matched peer's resolved ordinary owner. A
   peer with none stays on the direct rail; any other is offered to its owner.
4. Direct rail: one build per batch and per set of equal peers, then the
   final writer, which admits ownership and suppresses a duplicate.
5. The sent event reaches `bgp-rib`, which stores it as sent history.
6. At session up, `bgp-rib` replays that history to a peer that is not an
   ordinary destination.
7. At process exit, the generation cleanup reads the exit disposition and
   keeps, re-announces, gives back or withdraws each direct route.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Script to wrapper | ExaBGP's line protocol | No |
| Wrapper to engine | plugin RPC: the update command, the new disposition statement, `create bgp peer` | No |
| Engine to `bgp-rib` | state facts carrying whether the peer is a selected destination; sent events | No |
| Engine to peer | UPDATE | No |
| Config to engine | the peer leaf through the YANG tree; the compiled delivery graph | No |

### Changed-Wire Census

**Search evidence:** owed before `design`. The wires this design changes are
known and listed; their writers and readers have not been searched.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Plugin protocol: the exit disposition statement (new) | writer | The ExaBGP wrapper, through the SDK | owed | New operation; no plugin sends it today |
| Plugin protocol: the exit disposition statement (new) | reader | The plugin server's engine operations | owed | New operation |
| `create bgp peer` grammar: one new keyword | writer | The wrapper's `convertNeighborCreate`; an operator | owed | Additive |
| `create bgp peer` grammar: one new keyword | reader | `handleBgpPeerCreate` | owed | Additive |
| Migrated config: the peer leaf, `on-exit withdraw` | writer | `ze exabgp migrate` | owed | Every migrated config in the repository is regenerated in the same work |
| Migrated config: the peer leaf, `on-exit withdraw` | reader | The BGP config loader; the plugin config | owed | Additive leaf |
| UPDATE toward a migrated peer | writer | The direct rail in place of the selected writer | read: the per-cluster table | Returns to the bytes the fixtures record |
| UPDATE toward a migrated peer | reader | The peer, outside the repository | RFC 4271, RFC 4760 | Both shapes are valid |

### Integration Points
- `offerOriginBatch` - reads the peer's resolved owner; unchanged.
- The owner resolution - answers none for a marked peer.
- `sourceGenerationCleanup` and the participant-exit event - read one answer for the exit disposition.
- The compiled delivery graph - holds a created peer's creator.
- `ScriptVersion.Detect` - the point where the wrapper states its disposition.
- The peer-up delivery loop (`onPeerStateChangeTo`) - records, for the session, the deciding process's acknowledgement, which is the fact an origin offer waits on. The whole notification's return (`Session.awaitPeerUpDeliveryReturn`) is not that fact (A-4).

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Run the 9 `MP_UNREACH_NLRI` withdrawal cases under `le test exabgp api` | Each case passes: a non-unicast withdrawal to a migrated peer carries the attributes its command wrote, as `update-building.md` states for the direct rail | An IPv4 or IPv6 unicast withdrawal carries none, as the page states |
| AC-2 | Run the 3 multi-NLRI batch cases under `le test exabgp api` | The routes of one batch reach the peer in one UPDATE | A peer with `group-updates false` receives one UPDATE per NLRI, by its own setting |
| AC-3 | Run api-no-respawn and api-on-exit-v4-keep under `le test exabgp api` | The routes of a helper held to API 4 at run time stay advertised after it exits | A helper held to API 6, or whose endpoint carries `on-exit withdraw`, has its routes withdrawn |
| AC-4 | Run api-on-exit-configured under `le test exabgp api` | When the script exits, the configured route replaces the script's route with no withdrawal between them | None |
| AC-5 | Run api-fast and api-flow under `le test exabgp api` | A route announced twice in one batch is announced once and stays advertised | A withdrawal the script wrote is still sent |
| AC-6 | Run api-v6-vocabulary under `le test exabgp api` | The script deletes the peer it created and its later route is advertised. While the created peer exists, the display of the endpoint's effective bus entries shows it with the peer creation that granted it | A peer the script did not create and its `send > to` does not name stays refused |
| AC-7 | Run api-packets-receive in CI | The case passes, or its cause is established and fixed | None |
| AC-8 | `ze exabgp migrate` on a config with two neighbors and a process; the first neighbor sends a route | Every migrated peer carries the leaf as false, the migration's warning for each peer names the leaf and what it does, the script's routes reach its neighbor, and the second neighbor receives its own configured and script routes only | A peer written by hand with the leaf true or absent still receives learned routes under its export policy |
| AC-9 | A migrated peer whose session ends and comes back while its script still runs, and again after a script with `keep` exited | The script's routes are advertised again on the new session (`old-4.2/api-teardown` stays green) | A route the script withdrew, or lost at its exit without `keep`, is not sent again |
| AC-10 | An API 4 helper whose endpoint carries `on-exit withdraw` exits | Its routes are withdrawn: the operator's leaf wins over the wrapper's statement | None |
| AC-11 | One origin offered twice at the same time to a peer that keeps selected output | The peer receives one announcement, and the route stays advertised | An offer with different attributes replaces the first and is sent |
| AC-12 | Functional test `update-text-sr-policy-addpath`: an add then a del sent as soon as the session is Established | The announcement and then the withdrawal reach the peer, each answered after it is written | An add toward a peer with no session is retained and answered with zero announcements. So is an add a plugin sends from inside its own peer-up handler, which does not wait |
| AC-13 | An `update text` announce to a hand-written peer with no leaf | The route enters origin intake and is elected by the RIB, as today | None |
| AC-14 | A script runs `create neighbor` and announces to the created peer | The created peer takes no selected output, and the route reaches it on the direct rail | None |
| AC-15 | A reload that changes the leaf on a running peer | The reload is refused, naming the peer, the reason and the command that fixes it | A reload that changes the leaf on a peer that is not running applies |

## Wiring Test

Test names marked new are planned. The existing cases are the fixtures that
fail today.

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A migrated config whose peer carries the leaf as false, and a script that withdraws a non-unicast route | → | `offerOriginBatch` leaves the peer direct, `buildBatchWithdrawUpdate` | `test/exabgp-compat/api/api-ipv6.ci` |
| A script held to API 4 at run time exits | → | The wrapper's statement, the generation cleanup, `directOriginTable.endOwner` | `test/exabgp-compat/api/api-on-exit-v4-keep.ci` |
| A script runs `peer create` then `peer delete` | → | The creator recorded with the peer, the compiled graph, `PermitSenderPeer` | `test/exabgp-compat/api/api-v6-vocabulary.ci` |
| `send bgp * update text` add then del right after Established | → | The wait, before `OriginIntake`, on the deciding process's acknowledgement of the session's up state | `test/plugin/update-text-sr-policy-addpath.ci` |
| A session of a migrated peer ends and comes back | → | `handleStructuredState`, `collectPeerUpReplay` | `test/exabgp-compat/old-4.2/api-teardown.ci` |
| `ze exabgp migrate` on a two-neighbor config | → | The migration writes the leaf; the RIB dispatches nothing to the peer | new functional case `migrated-peers-exchange-no-learned-route` in the ExaBGP compatibility suite |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestOwnerResolutionAnswersNoneForUnselectedPeer` (new) | Every resolution of a marked peer's ordinary owner answers none, at load and live | |
| `TestOfferOriginBatchLeavesUnselectedPeerDirect` (new) | A marked peer stays on the direct rail for a script, the operator and an accepted redistribution | |
| `TestExitDispositionPrecedence` (new) | The operator's leaf wins, then the process's last statement, then withdraw; a restart starts with none | |
| `TestExitDispositionReadByBothCleanups` (new) | The reactor cleanup and the participant-exit event read the same answer | |
| `TestMigrateWritesUnselectedPeerAndOnExitAsWritten` (new) | The migration writes the leaf on every peer, `on-exit` as the ExaBGP config wrote it, and nothing for a pinned API 4 | |
| `TestCreatedPeerIsInCreatorSendScope` (new) | The compiled graph adds a created peer to its creator's targets and to no other participant's | |
| `TestOfferOriginRepeatJoinsInFlightOffer` (new) | One origin offered twice at once yields one announcement and no withdrawal (AC-11) | |
| `TestOfferOriginWaitsForOwnerPeerUpDelivery` (new) | An offer toward an Established session waits for the deciding process's acknowledgement of the up state, an ended session releases it, and an offer from the process whose own delivery is running does not wait (AC-12) | |
| `TestReloadRefusesUnselectedChangeOnRunningPeer` (new) | AC-15 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| none | The design adds a boolean and an enumeration | N/A | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| The 18 failing cases | `test/exabgp-compat/api/` | Each ExaBGP script reads and sends what it did against ExaBGP | |
| `api-teardown` | `test/exabgp-compat/old-4.2/api-teardown.ci` | A script's routes come back after a session ends | |
| `update-text-sr-policy-addpath` | `test/plugin/update-text-sr-policy-addpath.ci` | Ze's own API announces and withdraws right after Established | |
| `migrated-peers-exchange-no-learned-route` (new) | the ExaBGP compatibility suite | A migrated neighbor receives nothing another neighbor sent | |
| `api-on-exit-v4-withdraw-leaf` (new) | the ExaBGP compatibility suite | AC-10 | |
| `api-create-neighbor-direct` (new) | the ExaBGP compatibility suite | AC-14 | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| The ExaBGP compatibility suite in proof mode | `test/exabgp-compat/` | ExaBGP at the pinned commits | Each recorded frame is what ExaBGP sends for the same script | |

## Risks & Assumptions

| ID | Assumption | Basis | If wrong | Validated by | Status |
|----|-----------|-------|----------|--------------|--------|
| A-1 | The engine accepts `bgp-rib`'s SENT-history replay, at session up and on a route refresh, on a peer with no ordinary owner while `bgp-rib` keeps its grants | `selectedStatePeer` (`bgp/server/selected_state.go`) projects no selected destination when the peer has no owner, and `handleStructuredState` then takes the replay branch; `process-protocol.md`: "SENT replay keep their existing paths". Read on 2026-12-04. Session up: `replayRoutesWithCursorContext` sends each stored group as an initial-replay batch; `originBatchEligible` keeps such a batch off origin intake whatever the peer's owner; `initBatchOwner` gives it `adjOutInitial`, and the final writer's check of that authority (`session_ownership.go`) reads the session, its initial-replay token and the owed End-of-RIB, never an owner. `establishedPeerInfo` reports the token while the initial sync owes its End-of-RIB or the replay fence is up; the setter of that flag was not read. Refresh: `handleRefreshStructured`, `queueSelectedRefresh` and `replayLegacyRefresh` replay the sent inventory of a destination that is not eligible, and `handleReplayOffer` classifies a local row with `classifyLocalReplaySource`. Only `handleReplayRenew` asks for a configured exporting owner (`resolveExportOfferOwner`), and it refuses a peer that has none | A migrated peer loses its script routes at a reconnect, or answers a route refresh with nothing | `old-4.2/api-teardown`, AC-9, and a refresh case in the ExaBGP compatibility suite | Verified by reading for session up. Read for a refresh up to the source classification: the rest of the replay offer and its commit were not read, and a renew toward a peer with no owner is refused |
| A-2 | A migrated two-neighbor config re-advertises learned routes today | K-5. Read on 2026-12-04: `learnedExportAbsences` withholds learned routes from an IBGP peer of an ordinary owner only while the peer has no export policy, and the migration writes `final accept` on every migrated peer (`migrate.go`). `selectedDispatch.publish` was not read | AC-8's second half proves nothing new, and K-5 leaves the argument for the peer placement | A functional run with two mock peers before the fix | Not settled by reading: the run is owed |
| A-3 | Cluster 4's cause is the receipt replacement | The cluster's frames. Read on 2026-12-04: `issueOriginal` invalidates the current receipt of the same key, which cancels the first call's context (`beginOriginCall`); `selectedDispatch.originIntake` then removes the origin it had admitted, and `compensateOriginIntake` sends a withdrawal of the same receipt; `joinOriginPredecessors` makes the second offer wait for both | The repeat-offer fix misses, and AC-11 stays red | The reactor test the cluster names | Verified by reading. That the two commands of the batch overlap comes from the CI bridge log and was not re-read; the test is still owed, as AC-11's red |
| A-4 | The reactor can tell, per session, that the up state was delivered to the deciding process | `plugin-system.md`, "Peer-up barrier": each delivery result is awaited. Read on 2026-12-04: `Session.awaitPeerUpDeliveryReturn` reports that the whole notification returned, which `startEstablishedSession` records when `announceEstablished` returns, a refused or failed delivery included. Each process's result exists only on the delivery goroutine (`onPeerStateChangeTo`), which records an acknowledgement in the reactor for a plugin that declares the peer-up barrier alone (`sessionPluginReadiness.AcknowledgePeerUp`), and `bgp-rib` declares none. `bgp-watchdog` announces from inside its peer-up handler (`handleStateUp`), so a wait on the whole notification would wait on itself | The hold needs the RIB to report admission instead | Reading `peer_up_delivery.go`; AC-12 | Refuted as written: the reactor knows the whole notification returned, never the deciding process's delivery. The Design section now states the record the delivery loop adds and the rule for an offer made from inside a handler. The order of delivery between the deciding process and a plugin that announces from its handler was not read |
| A-5 | The plugin config tells an unwritten `on-exit` from a written `withdraw` | `plugin.PluginConfig.OnExit` is empty or a word; `canonicalOnExit` maps empty to withdraw. Read on 2026-12-04: `parseSingleEndpointConfig` sets `OnExit` only for a written, non-empty leaf, read with `Tree.Get`, and `ApplyDefaults` fills a map, never the tree | Rule 1 of the run-time statement needs the leaf's YANG default removed | Reading the config extraction | Verified by reading, one leg unread: whether the tree handed to `ExtractPluginsFromTree` can carry a filled default |
| A-6 | The three cluster 2 cases migrate with `group-updates` true | ExaBGP's default. Read on 2026-12-04: `api-group.conf` and `api-group-inline.conf` write `group-updates true`; `api-attributes-path.conf` writes none, the migration copies the leaf only when it is written (`migrate.go`), and the leaf defaults to true (`ze-bgp-conf.yang`) | Their fixtures expect a split, and cluster 2 has another cause | Reading the three migrated configs | Verified |
| A-7 | A script that exits without `keep` while its peer has no session leaves no row for the next session to replay | Found on 2026-12-04 while reading for A-1. `endDirectOriginOwner` withdraws through `writeWithdrawNLRIBatch`; `peerWithdrawArmed` withholds a direct withdrawal from a peer whose connection advertised nothing; the session-up replay checks no direct contribution, because `classifyLocalReplaySource` is reached from the refresh's replay offer alone. What then removes the row from `bgp-rib`'s sent history was not found | The next session of a migrated peer is sent a route its script lost at exit, against AC-9's survivor | Reading `writeWithdrawNLRIBatch` toward a peer with no session and the sent-event handling of `bgp-rib`; a case of AC-9 in which the script exits while the session is down | unvalidated |

| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Closed on 2026-12-04: Thomas answered C-1 and C-2 as the design recommends | - | - |
| R-2 | A migrated config that an operator later turns into a router sends no learned route to its migrated peers | The operator sees a peer receive nothing learned | The leaf is written in the config, and the migration's warning for each peer names it and what it does (AC-8) |

## Design presentation

### What changes

A BGP peer gains one setting that says its output is not elected: Ze sends
it what is announced to it and nothing learned elsewhere, which is what
ExaBGP does. `ze exabgp migrate` writes it on every peer it migrates, so the
18 cases get back the bytes and the lifetimes they record, on code that
already exists. A script keeps its routes at exit when ExaBGP would, because
the wrapper tells the engine once it knows the script's API. A script can
address the peer it created. Ze's own API, which stays on the RIB path, no
longer withdraws a route offered twice and no longer answers an announce
before the RIB has taken the session.

### Before and after

1. `withdraw ipv6 mup ...` from a script to a migrated peer. Before: an
   UPDATE holding MP_UNREACH_NLRI alone. After: MP_UNREACH_NLRI with ORIGIN,
   AS_PATH, LOCAL_PREF and the attributes the line wrote.
2. A group of three routes that differ in their prefix. Before: three
   UPDATEs. After: one.
3. A 4.x script announces a route and exits. Before: the route is withdrawn.
   After: it stays.
4. A script exits and its peer's config announces the same prefix. Before: a
   withdrawal, then the configured route. After: the configured route alone.
5. One write holding the same announce twice. Before: the route, then its
   withdrawal. After: the route.
6. `peer create 127.0.0.9 ...` then `peer delete 127.0.0.9` from a scoped
   script. Before: the delete is refused and the script stops. After: done.
7. `send bgp * update text ... add` then `del` right after Established on a
   RIB-fed peer. Before: both answered OK, nothing on the wire. After: the
   announcement, then the withdrawal.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| The switch on the script's endpoint (the framing handed to this design) | K-2, K-3, K-4 and K-5: it departs from two page statements, loses the script's routes at a reconnect unless a new replay of direct contributions is built, leaves two unarbitrated writers on one peer, and leaves the migrated peers exchanging learned routes. It was C-2's option (b), which Thomas did not take |
| Every endpoint that runs `ze exabgp plugin` is direct, by a Stage 1 declaration of the wrapper | Same four findings, and the operator cannot see or change it |
| Cut `bgp-rib`'s bus grants on the migrated peers so that it is no longer their owner | It removes the grants the SENT-history replay needs, and it uses a side effect as a switch nobody named |
| Carry a withdrawal's attributes and a batch's packing across `OriginIntake` | The earlier capture's plan. It adds data to a per-key call for two shape differences that change nothing for the peer (K-9), and answers none of clusters 3 to 5 |
| A ledger of announced routes inside the wrapper, withdrawn by it at exit | A second record of what `directOriginTable` holds, and a wrapper that dies leaves the routes behind |
| `ze exabgp migrate` writes `on-exit keep` whenever the version is not pinned | A 6.0 script under automatic detection would then keep routes ExaBGP withdraws |
| Change the fixtures | They record what ExaBGP sends, and clusters 3 to 5 are routes withdrawn or commands refused, never a shape |

### Documents departed from

The peer placement departs from nothing: `process-protocol.md` already says
a peer without an ordinary selecting owner keeps direct origination. The
table of `## Design documents` carries four departures, on three pages:
item 1 below (C-8), the two lines of item 4 (C-8 for the first, AC-3 for the
second) and item 5 (C-3). Items 2 and 3 agree, and are listed because they
bear on a choice.

1. `docs/architecture/api/architecture.md`, Design decisions, the row on a
   written `send > to` list: it "replaces the destinations its messages have
   by registration; it never adds to them. Present and empty means nobody".
   The creator grant puts a created peer in its creator's targets beside a
   written list. This is a departure unless Thomas reads the row as being
   about the config form only. It needs his approval with C-8.
2. `docs/architecture/core-design.md`, Design decisions, the row of
   2026-12-01: an accepted commit retries every BGP neighbour whose
   effective definition requires re-establishment. C-6 option (a) refuses
   the commit and so never reaches that row. Option (b) is that row applied
   to the leaf.
3. `docs/architecture/api/process-protocol.md`, Design decisions: every
   engine operation names the message it carries or `none` with a reason.
   The exit disposition operation agrees: it carries none, because it
   states the caller's own exit disposition and addresses no participant.

4. `docs/exabgp/exabgp-differences.md`, "One wrapper endpoint per script
   (bus model differences)", two lines. "A scoped script does not reach a
   peer created at run time" is removed by the creator grant (C-8 option
   (a)). The sentence that a script changing its own API version at run time
   no longer changes whether its routes are withdrawn is removed by the
   run-time exit disposition (AC-3). After this work the page records
   neither as a difference.
5. `docs/architecture/update-building.md`, "What a Withdrawal Carries". The
   section names no rail: it states that a non-unicast withdrawal carries the
   caller's attributes and calls the bare shape a defect fixed on
   2026-09-06. On a peer that keeps selected output the origin-intake rail
   writes the bare shape. Under C-3 option (a) the section is rewritten to
   say so: a withdrawal toward such a peer is the deciding process's and
   carries no attributes. Under option (b) the section stands and nothing
   departs.

The endpoint placement Thomas did not take (C-2 option (b)) would also have
departed from `process-protocol.md`, "Original local output across process
and Peer lifetimes": "It does not grant direct output around the provider".

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | His words, transcribed and cut off: "exabgp never installed routes to the RIB so they do not need to do ..". Does he mean that a migrated ExaBGP peer's routes take the direct rail and skip `OriginIntake` and `selectedDispatch`? | (a) Yes, recommended: it is the only reading under which the 18 fixtures pass unchanged on existing code. (b) No: the routes stay on the RIB path, and the withdrawal attributes, the packing, the exit and the repeat offer are each built into origin intake | (a) yes. Asked "Migrated ExaBGP routes skip the RIB, and the switch sits on the BGP peer", recommended yes, he answered "yes" (voice-transcribed). Thomas, 2026-12-04 |
| C-2 | Where the switch sits | (a) On the peer, recommended: K-2 to K-5. One writer class per peer, reconnect through the existing replay, no learned routes between migrated neighbors, no page departed from. (b) On the script's endpoint, as first framed: a script could then inject into a peer the RIB also feeds, at the cost of a new replay of direct routes at session up, a rule for the same prefix on both rails, and a departure | (a) on the peer, in the same answer as C-1: the leaf is written false by `ze exabgp migrate`, and `bgp-rib` stays loaded for the sent-history replay. Thomas, 2026-12-04 |
| C-3 | On a peer that keeps selected output, Ze's own `update text` withdraws with a bare MP_UNREACH_NLRI and sends one UPDATE per NLRI (clusters 1 and 2 on the intake rail) | (a) Leave both, recommended: both shapes are valid (RFC 4760 Section 4), compatibility is the effect on the peer and not the bytes, and a withdrawal the RIB elects is no longer one command's. It is a departure he approves or refuses: `update-building.md`, "What a Withdrawal Carries", names no rail, states that a non-unicast withdrawal carries the caller's attributes and calls the bare shape a defect fixed on 2026-09-06, so under (a) that section is rewritten. The basis given earlier, that the section is scoped to the direct rail, was wrong. (b) Carry the withdrawal's attributes and the batch's packing across origin intake in this spec: the section stands as written, and the selected writer has to be handed attributes with an absence | |
| C-4 | `create neighbor ... api <process>` naming a process other than the script's own | (a) Refuse it by name, recommended: the wrapper cannot map another ExaBGP process to its endpoint, and a participant granting another participant scope needs an authority rule nothing has today. It becomes a documented difference, which is his to accept: ExaBGP 6.0 takes any number of `api` words on `create neighbor` and records each name on the neighbor it creates (the fact row of `exabgp-bridge.md`), and compatibility is agreed. (b) `create bgp peer` takes the endpoints to grant | |
| C-5 | The leaf's name | (a) `selected-output` in the peer's `behavior` container, recommended: "selected output" is already the term in `ze show bgp rib status` and the doctor text. (b) `rib bypass`, the placeholder, which K-1 shows says too much. (c) His own | |
| C-6 | A reload that changes the leaf on a running peer | (a) Refuse it, naming the peer and the fix, recommended: exact, and rare. (b) Re-establish the neighbour, as `core-design.md` rules for a definition change that needs it: the session ends, and what running producers had announced to the peer on the old rail is not carried to the new one unless that carry is designed too | |
| C-7 | Where the cluster 7 wait lives | (a) In the engine, recommended: an offer toward an Established session waits until the deciding process acknowledged that session's up state. No wire change. It is not the delivery the reactor already awaits: that one is the whole notification, and waiting on it would make a plugin that announces from its peer-up handler wait on itself (A-4), so the delivery loop records the deciding process's acknowledgement. (b) The answer stays and the tests wait on a RIB readiness condition. The answer is not false, since it reports zero announcements and a retained admission, but an add and a del sent in that window net to nothing on the wire, and nothing tells the caller that its add was never sent | |
| C-8 | A script addressing the peer it created (cluster 5). `exabgp-differences.md` records the refusal as an accepted difference, and a decision row says a written `send > to` list never adds a destination | (a) Grant the created peer to its creator, recommended: ExaBGP binds a created neighbor to the process it names, and compatibility is agreed. It needs his approval as a departure from that row. (b) Keep the documented difference: no grant is built, and the test judge rules on changing api-v6-vocabulary to expect the refusal. Compatibility with ExaBGP is agreed, so whether a script reaches the peer it created is not what is asked: what is asked is his approval of the departure from the `send > to` row and from the line of `exabgp-differences.md` | |

## Subsystems changed

The list is the design's as Thomas answered C-1 and C-2. C-8 option (b)
removes the creator's part of the reactor, `cmd/peer` and plugin server
bullets.

- `internal/component/bgp/yang` - the peer leaf
- `internal/component/bgp/server` - the peer-up delivery loop records the deciding process's acknowledgement for the session
- `internal/component/bgp/config` - the owner resolution at load answers none for a marked peer; the reload refusal
- `internal/component/bgp/reactor` - the live owner resolution; the creator recorded with a created peer; the repeat offer joins; the session's record of the deciding process's acknowledgement, and the wait of an origin offer on it; the cleanup reads the stated disposition
- `internal/component/bgp/plugins/cmd/peer` - `create bgp peer` takes the leaf's keyword and hands the reactor the creating participant
- `internal/component/plugin/server` - the exit disposition operation; the created peer in its creator's send targets
- `internal/component/plugin/process` - the disposition a process incarnation stated
- `pkg/plugin/rpc` - the operation's method and input
- `pkg/plugin/sdk` - the call a plugin makes
- `internal/core/ipc/yang` - the operation's YANG
- `internal/plugins/exabgp` - the wrapper states its disposition
- `internal/exabgp/bridge` - the version decision reports to the wrapper; `create neighbor` carries the leaf's keyword
- `internal/exabgp/migration` - the leaf on every migrated peer; `on-exit` as the ExaBGP config wrote it

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the peer leaf, the operation's
   registration and the creator record exist and do nothing yet
   - Tests: the six rows of the Wiring Test table
   - Verify: each fixture still fails for its recorded reason
2. **Phase: The peer that takes no selected output** -- the owner
   resolution, the migration, the `create bgp peer` keyword, the reload
   refusal
   - Tests: `TestOwnerResolutionAnswersNoneForUnselectedPeer`, `TestOfferOriginBatchLeavesUnselectedPeerDirect`, `TestMigrateWritesUnselectedPeerAndOnExitAsWritten`, `TestReloadRefusesUnselectedChangeOnRunningPeer`
   - Verify: clusters 1, 2, 4 and api-on-exit-configured turn green; `api-teardown` stays green
3. **Phase: The exit disposition** -- the operation, both readers, the
   wrapper
   - Tests: `TestExitDispositionPrecedence`, `TestExitDispositionReadByBothCleanups`
   - Verify: api-no-respawn and api-on-exit-v4-keep turn green
4. **Phase: The creator grant**
   - Tests: `TestCreatedPeerIsInCreatorSendScope`
   - Verify: api-v6-vocabulary turns green
5. **Phase: The origin-intake rail** -- the repeat offer, the wait
   - Tests: `TestOfferOriginRepeatJoinsInFlightOffer`, `TestOfferOriginWaitsForOwnerPeerUpDelivery`
   - Verify: `update-text-sr-policy-addpath` turns green
6. **Phase: Pages** -- each page named under "Owed before `design`", item 6,
   in the phase that makes it wrong

## Checklist

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional cases for each AC
- [ ] The ExaBGP compatibility suite in proof mode for the 18 cases

### Goal Gates (MUST pass)
- [ ] AC-1 to AC-15 all demonstrated
- [ ] The scoped tests pass, run by the main thread: `./le test functional exabgp`, `./le test functional plugin`, and the package tests of each directory under Subsystems changed
- [ ] Every A-N confirmed or broken, none `unvalidated`

## Owed before `design`

1. Done on 2026-12-04: Thomas answered C-1 and C-2, and the answer is a
   decision row of `docs/architecture/exabgp-bridge.md`. His answers to C-3
   to C-8 are still owed; C-3 and C-8 each carry a departure.
2. Done by reading on 2026-12-04 for A-1, A-3, A-5 and A-6, with the legs
   left unread named in each row. A-4 is refuted as written and the Design
   section was amended for it. Still owed: the two-peer run of A-2, and the
   read and the run of A-7.
3. Done on 2026-12-04: `## Design documents` carries a verdict on every
   decision row of the derived pages, and a row for each section and fact
   the design relies on or departs from. `./le spec design check` and the
   design judge have not passed it yet.
4. The Integration Checklist and the Architectural Verification table of
   the template.
5. Done on 2026-12-04: seven Facts rows on
   `docs/architecture/exabgp-bridge.md`, read at the pinned commits. Six are
   verified and cited in `## Design documents`. The seventh, the resend of
   the outgoing table at 4.2.25, is unverified and is not cited: the code
   that queues the routes again at that tag was not traced.
6. The search evidence of the Changed-Wire Census and the documentation
   checklist of the template. The pages this work makes wrong are known:
   `exabgp-bridge.md` (K-8, "Script exit, respawn, and route ownership"),
   `process-protocol.md` (K-8, the new operation, the leaf),
   `exabgp-differences.md` (K-7), `update-building.md` (C-3),
   `docs/exabgp/exabgp-migration.md` and the configuration guide.
7. From the earlier capture, still owed: reproduce each of the 18 failing
   cases through `le test exabgp api` and record its failure output beside
   its cluster; run each of the 9 cluster 1 cases against ExaBGP in proof
   mode (`--dut exabgp`) to record the bytes the pinned ExaBGP sends;
   reproduce cluster 6 in CI with the daemon log.
8. The design judge, then the main session presents the design.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `refactor-removes-feature.md` | 2026-12-03 | ExaBGP 5.0.15 API compatibility via OriginIntake and selectedDispatch |
