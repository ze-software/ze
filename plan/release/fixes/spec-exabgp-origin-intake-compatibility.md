# Spec: exabgp-origin-intake-compatibility

| Field | Value |
|-------|-------|
| Status | done |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Eighteen ExaBGP API compatibility cases fail in GitHub CI `verify` (run 47314763648, commit 5c5a4444f8) after local-origin announcements and withdrawals were routed through `OriginIntake` and `selectedDispatch`, and after each ExaBGP script became a bus endpoint. |
| RFC gaps | - |
| Depends | - |
| Phase | Design drafted 2026-12-04. Thomas decided C-1 and C-2 the same day, then moved the switch from the BGP peer to the bus (the `rib` block), which also settles C-3 and C-5. C-4 and C-6 to C-16 carried a proposed answer until 2026-12-05, when they were decided (the end of this cell); his ruling of 2026-12-04 answers the second question of C-14. Revised after each refusal by a design judge: the defects each one named are answered in place, the third revision also applies that ruling, the fourth opens C-15 on the form of the hand-back, the tenth makes `rib from disable` reach `bgp-adj-rib-in`'s learned-route replay (design item 6, the main session's reading of Thomas's words), and the design waited for a fresh judge. Revised again on 2026-12-05 for a change Thomas made to what the migration writes: `rib { to disable; from enable; }` on every script endpoint and every converted peer, where it wrote `from disable` on both (C-2). That revision assumed that a converted peer keeps the RIB as its ordinary owner, and a judge refused it on digest 4592e034b913: the owner resolution needs one peer that sends to the RIB, the migration leaves none, and so a converted peer of a migrated config has no ordinary owner (K-2). Revised the same day from that fact: the 18 cases run a direct producer toward a peer with no ordinary owner, on the existing choice of rail, the departures that need the RIB as a converted peer's owner arise only once a peer feeds the RIB, and the questions and departures that need `rib from disable` concern an operator-written line alone. That revision was finished the same day from the producing code: three Facts rows on `rib-transition.md` (what makes a process a peer's owner, when each reader of that owner is resolved, and which sent rows each refresh sends again), the open points read and written into the design, and a proposed answer to the second question of C-16. A judge refused that text on digest ac46c1009f60: it gave no verdict on the `config/syntax.md` row of 2026-12-05, and the validator that runs before the owner resolution (`validateDisseminationProcess`) refuses, at load and at reload, a config whose peers keep the RIB's destination grants while nothing feeds the RIB, which is the migrated config, so the premise was never reached. Revised the same day: the validator takes a node's `rib to disable` as its stated opt-out of the source half (design item 7, AC-24, the main session's reading of Thomas's decisions), the first two Facts rows of `rib-transition.md` are corrected for the validator and for a dynamic group's template, the Wiring Test credits `api-ipv6.ci` with what it proves and names the case that proves the peer-side cut, and K-9 agrees with the existing partition. A design judge approved that text on digest 41b2d803c689, which superseded ac46c1009f60. On 2026-12-05 Thomas approved the script exit ("ok"), and the main session decided every other choice and departure, C-4, C-6 to C-13, the first question of C-14, C-15 and C-16, under his rule that what follows from his rulings is decided and recorded with its reason (the table "Decisions of 2026-12-05"); none waits on his word. That revision settled the open points by reading and wrote the design they needed: design item 8 (one owner for a running peer, resolved over one set of nodes), design item 9 (`rib to disable` keeps a peer's routes out of the learned-route store), the `rib` lines of a peer created at run time (its creator's, when no bus rule matches its path), the refusal of a reload that changes a running endpoint's `rib to`, AC-25 and AC-26, and two more `departs` rows. That revision (digest e52f7349386d) was finished the same day: the main session decided the last point of C-16, a peer with `rib to disable` inside the scope of `bgp-rr` or `bgp-rs`, which gets no rule and no refusal, and accepted design item 8 as the rule of C-6; a `departs` row on `rib-storage-design.md`, "Adj-RIB-In route keys", for design item 9 (item 19), twenty-six `departs` rows on nine pages; five Facts rows on `rib-transition.md` and `api/architecture.md` for what the decisions were read on, each cited; and the verdicts and wording that still described the decided choices as open. A judge refused digest 2f9d01186140 on 2026-12-05 for wording and one missing row: a paragraph of "Documents departed from" that said the 18 cases need Thomas's approval, no `departs` row for item 19's departure from `docs/guide/rpki.md`, "Validation Flow", step 3, and AC-26 calling the point of a peer inside `bgp-rr` or `bgp-rs` scope reported rather than stating the decided behaviour. Revised the same day, the design unchanged: those three answered, a `departs` row on `docs/guide/rpki.md` (twenty-seven `departs` rows on ten pages, six of them Thomas's: the five of the script exit and item 13's), the wording that still read as pending (C-6, C-8, items 1, 2 and 9, design item 5, the condition-flip row) stated as decided, and the Reason cells of C-6 and C-15 citing the rulings they follow from. A judge refused digest 041b025f4a01 on 2026-12-05 for four wordings alone: the Existing Mechanisms row on the learned-route store and the `agrees` row on the `exabgp-bridge.md` Fact of a neighbor sent no route from another still called the `bgp-rr` and `bgp-rs` point of design item 9 reported, the "Bound selected refresh request" row still said `internal/core/bgp/ribevents` joins Subsystems changed once C-15 is answered, and the authority row of item 17 gave "The simplest correct answer" as its ruling. Revised the same day, the design unchanged: the two rows state the decided behaviour, the third states the directory listed, and item 17's ruling cites what the C-6 row of "Decisions of 2026-12-05" cites. One more design judge is owed on digest f499d3cd59da, which supersedes 041b025f4a01, 2f9d01186140, 41b2d803c689 and e52f7349386d. Not yet presentable: it waits on that judge and on the steps still listed under "Owed before `design`" |
| Handoff | - |
| Updated | 2026-12-06 |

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

The bus decision brings one more piece: a peer with `rib from disable`,
which the RIB sends nothing, still has to be answered when it asks for a
route refresh (RFC 2918 Section 4), and today only the RIB answers one
(C-14). Since 2026-12-05 no migrated config holds such a peer: an operator
writes the line. A converted peer keeps `rib from enable` and has no
ordinary owner, and `bgp-rib` answers its refresh from its sent history, as
it answers every such peer today (A-1).

Thomas confirmed the direct-rail approach on 2026-12-04 (C-1). On the same
day he placed its switch on the bus, never on the BGP peer (C-2): each bus
participant carries a `rib` block that says whether it sends to the RIB and
whether it receives from it. This is recorded as a decision row of
`docs/architecture/exabgp-bridge.md` and of `docs/architecture/api/architecture.md`.
The `bgp` block gains nothing. On 2026-12-05 he set what `ze exabgp migrate`
writes: `rib { to disable; from enable; }` on every script endpoint and on
every peer it converts, where the design first wrote `from disable` on both.
No migrated source feeds the RIB, so the RIB holds nothing of its own to send
a converted peer. The `from` line is written so that the operator sees the
switch, and it matters once a peer, or a dynamic group's template, sends its
received routes to the RIB.
The code agrees in its owner resolution: a process is a peer's ordinary
owner only when one node of the config, a peer or a dynamic group's
template, sends it its received updates, and every converted peer says
`rib to disable`. It disagrees one step earlier. The validator that runs
before that resolution refuses, at load and at reload, a config whose
peers keep the RIB's destination grants while nothing feeds the RIB, and
the migrated config is that config. The design has the validator take a
node's `rib to disable` as the operator's stated decision that the node
does not feed the RIB (design item 7, AC-24). The migrated config then
loads, and a converted peer of a migrated config has no ordinary owner
(K-2). The RIB becomes the owner of the converted peers once a peer or a
dynamic group feeds it.
The `from disable` option stays, for an operator who writes it. C-3 and C-5
follow from the bus decision. On 2026-12-04 he ruled the second question of
C-14: a peer with `rib from disable` is answered as ExaBGP answers it, a
route-server client included, which is a decision row of
`docs/architecture/exabgp-bridge.md`. On 2026-12-05 he approved the script
exit with "ok": the wrapper states keep or withdraw from its script's API,
an `on-exit` the operator wrote wins, and the migration copies `on-exit` as
the ExaBGP config wrote it. The other choices, C-4, C-6 to C-13, the first
question of C-14, C-15 and C-16, and the other departures are decided by
the main session, each with its reason, under his rule that a choice or a
departure which follows from his rulings is decided and recorded, not put
to him (`ai/META-DECISIONS.md`, "Rules for the main session"). The table
"Decisions of 2026-12-05" is that record. That includes the last point of
C-16, a peer with `rib to disable` inside the scope of `bgp-rr` or
`bgp-rs`: no rule and no refusal (design item 9).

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
  → Constraint: a plugin's peer-up replay is selective and carries the new session's token; the reactor's replay of its direct record departs from the section (item 12 of "Documents departed from")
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
- [ ] `internal/component/plugin/server/dissemination.go` - `ResolveDisseminationOwner` makes a process a candidate owner of a peer only when the peer grants it the declaration's destination set (`disseminationDestination`) and at least one peer of the graph grants it the declaration's whole `SourceReceive` set (`disseminationSource`, which walks the graph's peers)
- [ ] `internal/component/bgp/plugins/rib/rib_dissemination.go` - `disseminationDecls`: for `bgp-rib`, `SourceReceive` is `update-received` and `state`
- [ ] `internal/component/plugin/server/command.go` - `PermitSenderPeer`
- [ ] `internal/component/plugin/server/dispatch.go` - the participant-exit event reads the static `on-exit`
- [ ] `internal/component/plugin/server/reload_declarations.go` - a reload that changes `on-exit` is a changed declaration
- [ ] `internal/component/plugin/origin_intake.go` - `OriginProducerFromContext`
- [ ] `internal/exabgp/migration/migrate.go` - `MigrateFromExaBGP`, `neighborNeedsRIB`
- [ ] `internal/exabgp/migration/migrate_bus.go` - `resolveEndpointOnExit`, `populateEndpointBusFilters`
- [ ] `internal/component/bgp/reactor/session_handlers.go` - `handleRouteRefresh` screens and counts a received ROUTE-REFRESH and answers nothing
- [ ] `internal/component/bgp/reactor/selected_refresh.go` - `SelectRefresh` writes one BoRR or EoRR for the selecting process
- [ ] `internal/component/bgp/reactor/selected_refresh_owner.go` - the session's record of an unfinished Begin is keyed by a selecting process
- [ ] `internal/component/bgp/reactor/destination_marker.go` - `SendBoundRefresh` writes a marker for a replay bound to a session
- [ ] `internal/component/bgp/plugins/rib/rib_structured.go` - `handleRefreshStructured`
- [ ] `internal/component/bgp/plugins/rib/rib_selected_refresh.go` - `queueSelectedRefresh`, `replayLegacyRefresh`
- [ ] `internal/component/bgp/plugins/rib/rib_selected_refresh_configured.go` - `configuredForSession`, `replayConfiguredSent`
- [ ] `internal/component/bgp/plugins/rib/rib_commands.go` - `outboundResend`, `resendFamiliesBracketed`, `sendRoutes`
- [ ] `internal/component/bgp/plugins/rib/rib_replay_destination.go` - `sendRefreshMarker`
- [ ] `internal/component/bgp/plugins/cmd/rib/rib.go` - `forwardRibClearOut`, the engine-side front of `clear bgp rib out`
- [ ] `internal/component/bgp/plugins/rs/server_handlers.go` - `handleRefresh` asks each other route-server client that supports the family to refresh it (`runCapturedRefresh`), and writes nothing to the client that asked
- [ ] `internal/component/bgp/reactor/reactor_readvertise.go` - `runReadvertisePass` takes `runOrdinaryReadvertisePass` for a peer with an ordinary selecting owner (`ordinarySelectedExport`) and `runExplicitReadvertisePass` for any other; both run, per candidate family, `readvertiseStaticRoutesForFamily`, `sendDefaultOriginateRoutesForFamily` and `runRefeedLocalIfAvailable`
- [ ] `internal/exabgp/migration/migrate_unimplemented.go` - the `aigp` capability keyword is warned about and never translated
- [ ] `internal/component/bgp/server/selected_state.go` - `selectedStatePeer` sets `OrdinaryReplayOwned` on an UP only for a captured connection whose peer has an ordinary owner, and `selectedRefreshPeer` projects a received ROUTE-REFRESH from the same captured owner
- [ ] `internal/component/bgp/reactor/peer_selected_state.go` - `selectedDestinationForSession` answers no owner for an explicit owner and for an absent or failed snapshot
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib.go` - `handleStructuredState` and `handleState` skip `runPeerUpReplay` (stored routes, then `replayFlowSpecsTo`) when `OrdinaryReplayOwned` is set, and otherwise run it unless `replayDrivenElsewhere` answers true; `signalSessionReady` runs either way
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib_claims.go` - `replayDrivenElsewhere` answers true only when a claimant (`bgp-rs`, `bgp-rr`) declared the replay claim and the event does not list it among the unheld roles
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib_commands.go` - `replayCommand`, the operator's `request bgp adj-rib-in replay <peer>`, relays every other peer's stored routes to the target with no check of the target's bus lines
- [ ] `test/exabgp-compat/api/api-ipv6.ci` - the unicast withdrawal is bare and the mup withdrawal carries its attributes
- [ ] `test/exabgp-compat/api/api-on-exit-v4-keep.ci` - the helper is held to API 4 by its first command, with no version pinned

**Behavior to preserve:**
- With no `rib` block written, every producer and every peer keeps origin intake and RIB election, as today.
- The withdrawal shapes of `update-building.md`, "What a Withdrawal Carries", on each rail.
- Per-participant ownership of direct routes, and `on-exit` as an operator leaf.

**Behavior to change:**
- A producer whose bus `rib` block says `to disable` sends its routes on the direct rail, exactly as written (C-1, C-2).
- `ze exabgp migrate` writes `rib { to disable; from enable; }` on every script endpoint and every converted peer, so a migrated script's routes reach a converted peer on the direct rail. With every converted peer saying `to disable`, no peer sends to the RIB, and no converted peer has an ordinary owner (AC-8).
- A peer whose bus `rib` block says `from disable` is sent nothing by the RIB, and no learned route by `bgp-adj-rib-in`'s automatic peer-up replay when a config loads that plugin (design item 6); one that says `to disable` feeds no received route to the RIB.
- A peer whose bus `rib` block says `to disable` also sends nothing to a store of learned routes (`bgp-adj-rib-in` today), so no replay of that store carries its routes to another peer (design item 9, C-16).
- A peer created at run time carries its creator's `rib` lines unless a bus rule matches its path (C-9).
- A running peer's ordinary owner is resolved over one set of nodes, at load, at reload and when a peer is created or removed, so the choice of rail and the state facts read one owner (design item 8).
- A reload that changes a running endpoint's `rib to` is refused and names the restart of ze (C-6).
- The direct rail sends a peer's new session the routes its record holds (consequence 2 of C-2).
- The reactor answers the route refresh, and `clear bgp rib out`, of a peer with `rib from disable`, from the peer's configured routes and the direct record (C-14).
- On a peer the RIB still feeds, a direct route wins its prefix while it stands, and the RIB's route is sent again when it is withdrawn (consequence 1 of C-2).
- A process may state its exit disposition at run time.
- A participant may address the peer it created, and so may each endpoint the creation named (C-4, C-8).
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
`ze exabgp migrate`. It was checked against the code and the pages, and the
first answer placed the switch on the BGP peer. Thomas then placed it on the
bus, on both sides (C-2): a producer says whether it sends to the RIB, and a
peer says whether it receives from the RIB and whether what it receives
enters the RIB. Each row is a finding with its source, and its consequence
under that decision. On 2026-12-05 he set the lines the migration writes to
`to disable` and `from enable`, on script endpoints and converted peers
alike, and each consequence is stated for that config, in which no peer
sends to the RIB and so no converted peer has an ordinary owner (K-2).

| # | Finding | Source read | Consequence |
|---|---------|-------------|-------------|
| K-1 | ExaBGP does keep an outgoing table per neighbor. What it lacks is an election and any propagation between neighbors | `exabgp-bridge.md`, "One write is one batch" ("holds what that read returned in its outgoing RIB"); `exabgp-differences.md`, "A route aimed wider than a `clear adj-rib out`"; the comment of `neighborNeedsRIB` (`internal/exabgp/migration/migrate.go`) | The direct rail's own record (`directOriginTable`, the Facts row of `process-protocol.md`) is Ze's outgoing table for a script's routes, kept per peer and per participant. `bgp-rib` keeps loading for what the rest of the config needs; the `rib` lines decide what each participant exchanges with it, never whether it loads. The comment of `neighborNeedsRIB` says ze keeps a script's routes across a reconnect only in the RIB plugin: the reactor's replay of the direct record at session up (design item 4) makes that reason stale, and the implementation rewrites the comment to what a migrated config still needs `bgp-rib` for |
| K-2 | Today the direct or intake choice is made per destination, never per sender, and two pages forbid direct output around a peer's configured ordinary owner | `offerOriginBatch` (`origin_intake.go`): a peer is direct when its `DisseminationOwner` is unset or explicit; `process-protocol.md`: "A peer without an ordinary selecting owner keeps direct origination" and "It does not grant direct output around the provider" | `ResolveDisseminationOwner` makes a process a peer's owner only when `disseminationSource` finds one node of the graph that grants the process the declaration's whole `SourceReceive` set, which for `bgp-rib` is `update-received` and `state` (`rib_dissemination.go`). The nodes are the peers and, at load and at reload, one template per dynamic group (first Facts row of `rib-transition.md`). `rib to disable` removes the RIB's reception of a peer's received updates (design item 3), and the migration writes it on every converted peer, so a migrated config holds no such node, although it declares `bgp-rib`. Today that config never reaches the resolution: `validateDisseminationProcess` (`dissemination_validate.go`), which the config check, the reactor's load and reload and a process start run first, refuses a peer that keeps a process's destination grants while no node is a source, and a converted peer with `rib from enable` is such a peer. The design changes that validator: a node that says `rib to disable` has stated that it does not feed the RIB, and is not refused for it (design item 7, AC-24). With that change a converted peer of a migrated config has no ordinary owner, so it agrees with both statements, and today's partition leaves every producer direct toward it. A peer with `rib from disable` has no ordinary owner either; no migrated peer carries that line. A producer with `rib to disable` toward a peer the RIB owns is direct output around the provider: it departs from the second statement (consequence 1 of C-2, recorded under Design documents). A migrated config meets that only once one node sends to the RIB, which makes the RIB the owner of every converted peer: a native peer the operator adds with no `rib to disable`, a dynamic group the operator adds whose template carries no such line, which counts from the load, before any member of the group exists, or a peer the operator creates by command with no bus rule on its path; a peer a script creates carries its creator's `rib to disable` and is no source (C-9). The 18 cases as migrated do not run on this departure, api-v6-vocabulary included, whose script creates a peer: `offerOriginBatch` reads the owner in a peer's settings, which only a load or a reload resolves (`resolveDisseminationSettings`), and `AddDynamicPeer` resolves no running peer's owner, so the converted peer stays direct while the created peer exists (second Facts row of `rib-transition.md`). The state facts read another copy of the owner, resolved again at the converted peer's next session, and that copy can then name the RIB today: design item 8 closes the difference by resolving every copy of the owner over one set of nodes |
| K-3 | A direct route does not survive a reconnect on a peer the RIB owns, and the direct rail's record is never replayed | `handleStructuredState` (`plugins/rib/rib.go`): the SENT-history replay (`collectPeerUpReplay`) runs only when the destination is not an ordinary one; an ordinary destination replays its current selection, which holds no direct route. `directOriginTable` keeps each direct route per peer across a session end and nothing reads it at session up (Facts row of `process-protocol.md`) | Consequence 2 of C-2: the direct rail sends a new session the routes its record holds, whatever the peer's owner. A converted peer of a migrated config has no ordinary owner, so it is not the first case of the finding as the migration writes it: `bgp-rib`'s sent-history replay runs for it and re-sends its script's routes at a reconnect today (`collectPeerUpReplay`), which is how `old-4.2/api-teardown` passed before 2026-11-18. It becomes that case once a peer feeds the RIB and the RIB is its owner: the reactor's replay is then what brings the script's routes back (AC-9). The reactor's replay takes the direct rows over from the sent history on every peer (C-11), which also answers A-7. A peer with `rib from disable` is sent nothing by the RIB, the sent-history replay included, so the reactor also answers that peer's route refresh (C-14). Every other peer keeps `bgp-rib`'s refresh answer: the sent-history refresh for a peer with no ordinary owner, a converted peer included (A-1), and, for a peer the RIB owns, the selection worker's bracket, which already checks each direct row against the record (A-10) |
| K-4 | Two writers on one peer's Adj-RIB-Out are arbitrated only by the final writer, and one case is silently wrong | `adjOutWrite.allow` (`session_ownership.go`): a direct announce takes the slot whoever held it. `owesWithdrawal` owes a withdrawal to the RIB's recovery election only for a slot whose owner has a received source (`entry.owner.source`); a direct withdrawal is written whatever holds its slot, a slot a selecting process holds for a selected route included, and the final writer stages no owed work for it (Facts row of `update-building.md`). Whether `bgp-rib` selects again when the sent event of that withdrawal reaches it was not read. The announce side is as loose: the branch of `allow` that admits the RIB's selected announce makes no test of who holds the slot, and the function reads the slot only to withhold identical bytes, so a selected write takes a slot a direct route holds (second Facts row of `update-building.md`). `directOriginTable` and `originReceiptStore` are separate records with no arbitration between them | Consequence 1 of C-2 makes this case a rule, and the rule is ownership of the slot, never the order of two writes: a slot a direct route holds is not taken by the RIB while that route stands, and when the direct route is withdrawn the RIB's route for that prefix is sent again. Neither half exists today: both are new work in the final writer and the RIB (design item 5, C-12, AC-16). A converted peer of a migrated config has no ordinary owner, so the rule changes nothing for it. It comes under the rule once a peer feeds the RIB, which makes the RIB its owner and can give the RIB a route for a prefix a script also announces |
| K-5 | A migrated config with two neighbors probably re-advertises routes learned from one to the other, which ExaBGP never does. Inferred | `selectedDispatch.publish` shares each changed winner with every destination batch; `learnedExportAbsences` says an IBGP peer with no export policy receives no learned route, so one with a policy does; `migrateSingleNeighbor` writes `filter export { final accept; }` on every migrated peer | `rib to disable` on each converted peer keeps its received routes out of the RIB, which ends it for `bgp-rib`: with no peer that sends to the RIB, the RIB is no converted peer's owner, selects for none and holds no learned route. `bgp-adj-rib-in`, which `bgp-rpki`, `bgp-rr` and `bgp/pre-policy-rib` load and the migration never declares, stores a peer's routes whatever its `rib to` says, and its automatic peer-up replay sends them to every other peer that has no ordinary owner and that no claimant holds (Facts row of `process-protocol.md`, 2026-12-05). A converted peer is such a peer: `selectedStatePeer` sets `ordinary-replay-owned` only for a peer with an owner, and the peer keeps `rib from enable`, so the learned-replay fact of design item 6 is not stated for it either. On a migrated config to which an operator adds one of those plugins, a converted peer is therefore replayed the routes the other converted peers sent, which ExaBGP never does; as the migration writes the config, the plugin is not loaded. That is today's code. What stops it is the `rib to disable` the migration writes on every converted peer, which keeps the peer's routes out of that store (design item 9, the second question of C-16, AC-26), and, for a peer the operator wants to receive nothing, `rib from disable` (design item 6). The operator's `request bgp adj-rib-in replay` relays stored routes to a converted peer too, as to any peer today. Check owed: two mock peers, one sending a route (A-2) |
| K-6 | The registration principle is kept when the setting is the bus's own and names no plugin | `ai/META-DECISIONS.md`, "Code and dependencies"; precedents written by the migration and usable by any operator: `on-exit`, `session as-set accept`, `session flowspec-redirect-next-hop`, the import and export `final accept` filters | The `rib` block states what a participant exchanges with the RIB. "The RIB" is the process that holds the declared ordinary dissemination role (`DisseminationDecl`), never a plugin name, and no engine or config code names ExaBGP |
| K-7 | Two lines of `exabgp-differences.md`, "One wrapper endpoint per script", record as accepted differences what AC-3 and AC-6 require | "A scoped script does not reach a peer created at run time"; "a script that changes its own API version at run time no longer changes whether its routes are withdrawn when it exits" | The page and the fixtures disagree, and the page is the later text (2026-11-24 against fixtures of 2026-10). The run-time keep removes the second line. The first line is C-8: grant the created peer, or keep the difference and have the test judge rule on api-v6-vocabulary |
| K-8 | Two page passages describe code that no longer exists | `exabgp-bridge.md`, "A neighbor command is one of three things": `api <process>` becomes `attach exabgp-bridge`; `process-protocol.md`, "Original local output across process and Peer lifetimes": "The ExaBGP bridge still owns child-script `on-exit keep`/`withdraw`" and "No generic plugin `on-exit` leaf is introduced here" | Both passages were corrected on 2026-12-04 to what the code does today: `convertNeighborCreate` reads `api <process>` and drops it, and the `on-exit` leaf of an endpoint is read by `sourceGenerationCleanup` and `emitParticipantExit` |
| K-9 | Clusters 1 and 2 change the shape of a valid UPDATE, never its effect on the peer | `ai/META-DECISIONS-SITUATIONAL.md`, "ExaBGP compatibility": compatibility is the same effect on the remote router, not a byte-for-byte copy; RFC 4760 Section 4 | On the intake rail they are not compatibility defects by that rule. The 18 cases reach the direct rail anyway, through the existing partition: a converted peer of a migrated config has no ordinary owner (K-2), so every producer is direct toward it, and the direct rail's builders write the recorded bytes. The script's own `rib to disable` is what keeps it on that rail once a peer feeds the RIB (design item 1, AC-23). C-3 is answered: a producer that keeps `to enable` has chosen the RIB's output, whose withdrawal is bare |

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Bus rules per participant | `internal/component/plugin/yang/ze-plugin-conf.yang` grouping `participant-bus`, list `endpoint`, list `participant`; `docs/architecture/api/architecture.md`, "Message Bus and Participant Wiring" | Compiles a participant's `receive` and `send` rules, written on the participant, its endpoint entry or a central `bus { participant <path> }` entry, into one filter per participant | Extends: the `rib` block joins the endpoint list and the central participant list and compiles into the same filter. It is not added to the `participant-bus` grouping, because that grouping is also augmented onto `bgp > peer` and `bgp > group`, and the decision forbids the setting there. A config that writes a `rib` block in a BGP peer's or group's `bus` block, or in the `bgp` block, is refused by the parse, which finds no such name in the schema there. The refusal names the line and carries a fix line pointing to `bus { participant <path> { rib { ... } } }`: register a dedicated misplaced-block parse hint beside `retired_leaf.go` (do NOT reuse `MustRegisterRetiredLeaf`, which formats `"<name> is no longer a leaf of <path>"` — factually wrong for a `rib` container that was never a leaf of BGP) (AC-19, C-13) |
| Per-destination choice of rail | `internal/component/bgp/reactor/origin_intake.go` `offerOriginBatch` | Sends a local-origin batch to origin intake only for a peer whose configured ordinary owner declares it, and leaves every other peer on the direct rail | Extends: a sender whose compiled filter says `rib to disable` keeps every peer on the direct rail. A peer with `rib from disable` resolves no ordinary owner, so the existing partition already leaves it direct. So does a converted peer of a migrated config, which resolves no ordinary owner because no peer sends to the RIB (the next row): a migrated script reaches it by the existing partition. The first is new work, because today's partition reads the peer's configured owner alone, never the sender, and a migrated script needs it once a peer feeds the RIB and the RIB becomes the converted peers' owner |
| Resolution of a peer's ordinary owner | `internal/component/plugin/server/dissemination.go` `ResolveDisseminationOwner`; callers in `bgp/config/dissemination.go`, `reactor/dissemination_snapshot.go`, `reactor/origin_grants.go` | Answers the one process whose declared grants make it the peer's selecting owner, or none. A process is a candidate only when the peer grants it the declaration's destination set (`disseminationDestination`) and at least one node of the graph, a peer or, at load and at reload, a dynamic group's template, grants it the whole `SourceReceive` set (`disseminationSource`), which for `bgp-rib` is `update-received` and `state` (`bgp/plugins/rib/rib_dissemination.go`). The resolver therefore answers none for every peer of a config in which no node sends its received updates to the RIB. Today such a config is refused before the resolver runs when a peer keeps the destination grants (the next row) | Relies on the resolver's source requirement as it stands: `rib to disable` on every converted peer leaves a migrated config with no node that grants the set, so each converted peer resolves none, once the validator of the next row accepts the config. Extends: every resolution answers none for a peer whose compiled filter says `rib from disable`, from one place. The state facts change too, because an answer of none is not enough: `selectedStatePeer` (`bgp/server/selected_state.go`) gives a peer with no owner the same projection whether it says `rib from enable` or `rib from disable`, so neither `bgp-rib` (which keeps its sent-history replay for the first, A-1, and sends the second nothing) nor `bgp-adj-rib-in` (whose automatic replay runs for both) can tell them apart. The published owner snapshot records that its answer of none comes from `rib from disable`, the capture beside `SelectedOwner` (`selectedDestinationForSession`) copies it into the peer's state, and the projection carries it on the UP state event and the received ROUTE-REFRESH event as one new fact, the learned-replay fact of design item 6, which both plugins read |
| Validation of dissemination grants, run before any owner is resolved | `internal/component/plugin/server/dissemination_validate.go` `ValidateDisseminationBindings`, `validateDisseminationProcess`, `peerOptedOutOfProcess`; called by `validateDisseminationOnGraph` (`bgp/config/dissemination.go`: `ze config validate`, a commit and the start), by `Server.ResolveDisseminationOwners` (the reactor's load and reload, through `resolveDisseminationSettings`) and by `validateDisseminationForProcess` (a process start) | Refuses a partial grant three ways: a node that grants a process a destination send and not its whole destination set; a node that grants the whole destination set while no node of the graph grants the source set ("has no complete source on this same instance"); and a node that grants no destination send and less than the whole source set. `peerOptedOutOfProcess` excuses the first and the third for a node whose own `send` rules leave the process none of its events while the process kept its whole declared reception. The second has no excuse. A converted peer is refused by the second, and `peerOptedOutOfProcess` would not excuse it: its state still reaches the RIB, so that test answers false | Extends, with a second stated opt-out beside `peerOptedOutOfProcess`: the validator does not raise the second or the third refusal on a node whose compiled filter says `rib to disable`. Every node with no such line keeps today's refusals and fix lines, so a source that a narrowed bus rule cut, with no `rib` line, is still refused, and the refusal is raised on that node (design item 7, AC-24). Without the extension the migrated config is refused at load and at reload |
| Admission of a peer's received routes into the RIB | The RIB's receive grant on the peer, compiled into the bus filter (`docs/architecture/api/architecture.md`, "Feature Requirements") | The RIB receives the peer's `bgp:update` unless an override cuts it, and such a cut is refused when a configured feature needs it | Extends: `rib to disable` on a peer removes that reception, and the existing requirement check (`validateBGPBusRequirements`, `checkFlowSpecRequirements` in `bgp/config/bus_requirements.go`) reads the line feature by feature, as the table of design item 3 states: redistribution of BGP and an explicit `aigp` refuse it, naming the feature, and the FlowSpec requirement no longer covers such a peer (answer to C-10). Scripts subscribed to the peer still receive its updates |
| Final writer arbitration | `reactor/session_ownership.go` `adjOutWrite.allow`, `owesWithdrawal` | A direct announce is an originated write with no authority, and it takes the slot whoever held it. The RIB's selected announce does the same: its branch makes no test of who holds the slot. A plugin's peer-up replay (`adjOutInitial`) is refused on a populated slot. A direct withdrawal is written whatever holds the slot, and a withdrawal is owed to the RIB's recovery election only for a source-bound write on a slot that holds a received route (first and second Facts rows of `update-building.md`) | Extends, with one rule of slot ownership (design item 5, C-12): a slot a direct route holds is marked, the RIB's selected write for that slot is held back and answered as such while the mark stands, and a direct withdrawal of a marked slot that displaced the RIB's route hands the prefix back to the RIB, which sends its current route (consequence 1 of C-2, AC-16). The hand-back's carrier is C-15's answer: the bound `request bgp rib refresh-selected` restricted to the prefix, sent once the writer's locks are released (the row on the bound selected refresh request) |
| Selected-write result values | `pkg/plugin/rpc/selected.go` `SelectedRouteOutcome` (`SelectedWritten`, `SelectedSuppressed`, `SelectedAbsent`, `SelectedStaleRevision`, `SelectedUnchanged`) carried in `SelectedRouteResult` and checked by `SelectRoutesOutput.Validate`; produced by the reactor's selected writer (`selectOrigin`, the final writer) | One final receipt per selected route: written, suppressed (policy retired the output), absent, stale revision, or unchanged. Zero and unknown values are refused | Extends (C-12, R-4): one value is added, held back by a direct route, which the final writer answers when the slot rule withholds the RIB's selected announce. It is a value of the public `pkg/plugin/rpc` contract and crosses both transports; `bgp-rib` treats it as settled, and it gains its page (R-4) |
| Direct announce and withdraw builders | `reactor/reactor_api_batch.go` `writeDirectAnnounceNLRIBatch`, `announceBatchToPeers`, `withdrawBatchFromPeers`, `buildBatchWithdrawUpdate`, `planBatchAttrs` | Builds one UPDATE per batch for a peer that groups updates, and a non-unicast withdrawal carrying the caller's attributes | Does not apply a change: reused as it stands |
| Duplicate suppression at the final writer | `reactor/session_ownership.go` `adjOutWrite.allow`, `holdsLocal`, `suppressesLocalDuplicate` | Withholds a local announce whose final bytes equal the slot's, under the socket lock | Does not apply a change: it is what answers cluster 4 on the direct rail |
| Per-participant ownership of direct routes | `reactor/origin_direct.go` `directOriginTable`, `endDirectOriginOwner`, `withdrawDirectWithOwnership` | Records each process's direct routes per peer, keeps them across a session end, keeps them on exit when `keep` is set, re-announces a surviving participant's route, and withdraws with `RestoreConfigured` otherwise. Nothing reads it at session up (Facts row of `process-protocol.md`) | Extends: it is the exit behaviour clusters 3 expect, and it becomes the replay of direct routes: a new session is sent the routes it holds, and the route refresh of a peer with `rib from disable` is answered from it and from the peer's configured routes (consequence 2 of C-2, C-14, AC-9, AC-20) |
| Session's initial routing update | `reactor/peer_initial_sync.go` `Peer.sendInitialRoutes` | Sends the peer's static routes under the static lock (`sendStaticRoutesWithNextHops`), then its default-originate routes (`sendDefaultOriginateRoutes`), both with the config-static flag, then holds the End-of-RIB, bounded, until every plugin that registers the peer on the peer-up event has processed it | Extends (design item 4, C-11, C-12): a third phase, after default-originate and before the End-of-RIB, sends the routes `directOriginTable` holds for the peer, written under the authority of a direct announce and never as an initial replay (`adjOutInitial`). The two phases it has are unchanged, and the reactor's refresh answer for a peer with `rib from disable` sends the same three sets (C-14) |
| Configured route given back | `reactor/peer_static_restore.go` `restoreConfigured` | Takes a withdrawn NLRI the peer's config also announces out of the withdrawal and sends the configured route in its place | Extends (design item 5): skipped for a direct withdrawal of the last direct route whose slot records a displaced RIB route, which is handed back to the RIB instead; every other withdrawal gives the configured route back as today |
| Withheld-withdrawal report | `reactor/session.go` `Session.advertised`, set by `noteAdvertised` (`session_write.go`); `reactor/reactor_api_batch.go` `peerWithdrawArmed`, `logWithdrawWithheld`; `route.ErrWithdrawWithheld` on the command's answer; `update-building.md`, "A Withdrawal Names a Route This Connection Advertised" | A withdrawal toward a connection that has advertised nothing is not written, and the producer is told: an info line naming the peer, the family, the count and RFC 4271 Section 4.3, a per-peer withheld counter, and `route.ErrWithdrawWithheld` among the warnings of a `done` answer | Extends (C-12, item 15). Today's path decides per connection before any write: `withdrawBatchFromPeers` splits the fan-out with `splitOnAdvertised`, and its sentinel (`route.ErrWithdrawWithheld`, `route/route.go`), its log line (`logWithdrawWithheld`) and its counter (`adjRIBOut.withheldCount`) all say that the session advertised nothing (RFC 4271 Section 4.3). The slot rule's hold-back is decided per prefix at the final writer, on a connection that is armed, so it gets reports of its own beside these: a sentinel `route.ErrWithdrawHeldForRIB`, whose reason is that the RIB's route holds this prefix on that peer, so the withdrawal would remove it; an Info line of its own naming the peer and the prefix; and a per-peer counter of its own beside `withheldCount`. The existing three keep their meaning and their arming rule. The writer records each prefix it holds back during its walk, as it records a bound replay it skips (`expectedSkipped`, carried back to the caller on the write item); that the same carriage serves a withdrawal is new work. `withdrawBatchFromPeers` reads the record after the write and answers the new sentinel naming each peer and prefix. One peer never meets both reasons, because a connection that advertised nothing holds no RIB route on a slot, but one answer over several peers can carry both, and then names both. Every site that answers `route.ErrWithdrawWithheld` as a warning or a success answers the new sentinel the same way: the update command's two answers (`update_result.go`, `update_text.go`), the announce registry (`announce/registry.go`), the direct table's withdrawal (`withdrawDirectOrigin`, `origin_direct.go`) and the recovery branch of `withdrawNLRIBatch` (`recoverNLRIBatch`, `reactor_api_batch.go`) |
| Session's record of an unfinished Begin | `reactor/selected_refresh_owner.go` `selectedRefreshPending`, `Session.recordSelectedRefresh`, `selectedRefreshOwner` | Records, per negotiated family, which selecting process wrote a Begin that has no End yet, so no other incarnation ends or overwrites it, and terminal cleanup clears it | Extends (C-14): the engine becomes a holder beside a selecting process, so the reactor's own bracket for a peer with `rib from disable` is recorded, no process ends it, and the session's end clears it |
| SENT-history replay | `bgp/plugins/rib/rib.go` `handleStructuredState`, `rib_replay.go` `collectPeerUpReplay`; `replay_transition.go` `classifyLocalReplaySource` | On a peer that is not an ordinary destination, re-advertises the stored sent routes at session up, as an initial-replay batch that `originBatchEligible` keeps off origin intake and the final writer admits under `adjOutInitial`, and on a route refresh (`replayLegacyRefresh`). `classifyLocalReplaySource` checks that a direct route's contribution is still current on the refresh's replay offer alone: the session-up replay makes no such check (A-7) | Replaced at session up for direct routes: the direct rail replays its own record, so `bgp-rib`'s peer-up replay no longer re-sends a direct route, and `bgp-rib` sends a peer with `rib from disable` nothing, at session up or on a refresh, which it tells from the learned-replay fact of design item 6. It keeps serving the other sent rows of a peer with no ordinary owner that keeps `rib from enable`, and its refresh answer for such a peer is unchanged (A-1, A-8, C-14). A converted peer of a migrated config is such a peer |
| Automatic peer-up replay of learned routes by `bgp-adj-rib-in`, and its gate | `internal/component/bgp/plugins/adj_rib_in/rib.go` `handleStructuredState` and `handleState` (typed and JSON delivery), `runPeerUpReplay`, `buildReplayRoutes`, `relayRoutesTo`, `replayFlowSpecsTo`, `signalSessionReady`; `rib_claims.go` `replayDrivenElsewhere`, `applyStartupClaims`; `rib_commands.go` `replayCommand`; the advisory `ordinary-replay-owned` set by `selectedStatePeer` (`bgp/server/selected_state.go`); `rib-storage-design.md`, "Bounded selected output"; Facts row of `process-protocol.md` added on 2026-12-05 | On an UP, `bgp-adj-rib-in` records the peer's state and, unless the event says `ordinary-replay-owned`, relays the stored routes learned from the other peers that `walkReplayRoutes` keeps (eligible, not import-filtered, not denied by an applied source policy, FlowSpec copies left out) to the new session, then the FlowSpec rules it fetches from the selecting RIB, under the peer's owner and initial-replay token, and reports the session ready either way. It stands down when `replayDrivenElsewhere` answers that a claimant (`bgp-rs`, `bgp-rr`) declared the replay claim and takes the peer's delivery. The engine sets `ordinary-replay-owned` only for a peer with an ordinary owner, so a peer whose resolution answers none, a peer with `rib from disable` included, is replayed every learned route on a config that loads the plugin and no claimant holds the peer. `request bgp adj-rib-in replay <peer>` relays the same routes on an operator's command | Extends (design item 6): the gate gains one input, the learned-replay fact the engine states for an UP of a peer with `rib from disable`. Both handlers read it beside `ordinary-replay-owned` and before `replayDrivenElsewhere`: when it is set, `runPeerUpReplay` is not run, neither its stored routes nor its FlowSpec rules, and `signalSessionReady` is still sent. The plugin records the fact with the peer's state, and `replayCommand` refuses a target whose current session carries it, naming the peer and the `rib from` line. The page-reading commands an explicit owner relays under its own send grant (`replay-routes`, `replay-path`) are unchanged, and so is every peer without `rib from disable`, a converted peer included: it has no ordinary owner, so wherever an operator loads the plugin it is replayed to as today (K-5, C-16) |
| Answer to a ROUTE-REFRESH and to `clear bgp rib out` | `reactor/session_handlers.go` `handleRouteRefresh`; `bgp/plugins/rib` `handleRefreshStructured`, `queueSelectedRefresh`, `replayLegacyRefresh`, `replayConfiguredSent`, `outboundResend`; `bgp/plugins/cmd/rib` `forwardRibClearOut`; `reactor` `SelectRefresh`, `SendBoundRefresh` | The reactor screens and counts a received ROUTE-REFRESH and answers nothing. `bgp-rib` answers from the refresh event: its selection worker brackets an ordinary destination's selection and then the session's config-static and direct local rows, and its sent-history replay brackets every other peer. `clear bgp rib out` is `bgp-rib`'s command, reached through a front in the engine, and resends in the same two ways. The reactor writes a BoRR or an EoRR only for a process that asks (third Facts row of `update-building.md`) | Extends (C-14): for a peer with `rib from disable`, which neither answer of `bgp-rib` reaches, the reactor answers itself, with the two sets its initial routing update sends (the configured routes, default-originate included, and the direct record) and its own bracket, each route carrying its slot's stored sent receipt ("The receipt the reactor's own writes carry"). Both answers of `bgp-rib` are unchanged for every peer without the line: a converted peer of a migrated config, which has no ordinary owner, gets the sent-history answer |
| Condition-flip re-advertisement pass | `internal/component/bgp/reactor/reactor_readvertise.go` `Peer.runReadvertisePass`, `runOrdinaryReadvertisePass`, `runExplicitReadvertisePass`, `runRefeedLocalIfAvailable`; `docs/architecture/bgp/interface-event-reactions.md` | When a peer's IPv6 next-hop condition flips, its per-peer worker runs one pass over each candidate family of the established session. The pass takes `runOrdinaryReadvertisePass` when the peer has an ordinary selecting owner (`ordinarySelectedExport`) and `runExplicitReadvertisePass` otherwise. Both run, per family, the configured routes (`readvertiseStaticRoutesForFamily`), default-originate (`sendDefaultOriginateRoutesForFamily`) and the direct local rows, which `runRefeedLocalIfAvailable` asks of `bgp-rib` through `request bgp rib refeed-local` and skips when no running process registers that command. The ordinary pass then brackets the owner's `refresh-selected`; the explicit pass relays learned routes through the peer's explicit replay owners | Extends (C-14): a peer with `rib from disable` has no ordinary owner, so it takes the explicit pass. For it the direct-row step rebuilds the rows from the reactor's direct record, as a same-session write whose revision advances and whose owner is kept, carrying each slot's stored sent receipt with no replay marker ("The receipt the reactor's own writes carry"), in place of asking `bgp-rib`, which sends that peer nothing. The configured and default-originate steps and the explicit owners' relay are unchanged, and the unit stays the whole candidate family. Every other peer keeps `refeed-local`. The ordinary pass's `refresh-selected` request keeps its form for the pass: the per-prefix mode C-15 decided is the next row's, and the pass never sends it |
| Bound selected refresh request | `internal/core/bgp/ribevents` `RefreshSelectedCommand` (`request bgp rib refresh-selected`); sent by `reactor/reactor_readvertise.go` `dispatchBoundFamilyCommand`, which calls `dispatchReadvertiseCommand` and the dispatcher's `ForwardToPlugin`; `plugin/server/command.go` `routeToProcess` carries the command to the process that registers it over the `execute-command` callback (`rpc.ExecuteCommandInput`); declared in Go by `bgp-rib` as a hidden command (`plugins/rib/rib.go`, with `refreshSelectedFailureDecls`) and answered by `bgp/plugins/rib/rib_commands.go` `refreshSelectedCommand` | The ordinary condition-flip pass sends it bound to the peer, its owner, the session and the family: `dispatchBoundFamilyCommand` builds a fixed list of seven tokens. It reaches the process that registers the command, never named. The command has no YANG node, so `command.ValidateModelArgs` finds no argument definitions (`commandArgDefs`) and `routeToProcess` passes the tokens unjudged, as a declared command with no node is accepted for a compiled-in plugin (`hub-architecture.md`, "What the daemon does at start"). Its grammar is `parseBoundFamilyCommand`, which refuses any count but seven. `bgp-rib` parses the bound arguments, queues a selected refresh of that family for the captured destination, waits for it to settle and answers done, or answers an error. No path asks it for one prefix | Extends, under C-15's answer (design item 5, AC-16): the command gains one optional trailing argument naming the handed-back prefixes, parsed by `parseBoundFamilyCommand` after the seven bound tokens, with no YANG node, and `refreshSelectedCommand` gains a mode that, given it, queues the current selected item for those keys alone and writes it with no BoRR and no EoRR, or the withdrawal when the RIB holds no route by then. Without the argument the command and its answer are unchanged. `dispatchBoundFamilyCommand` gains an optional trailing-argument parameter that only the hand-back fills; the condition-flip pass passes none. `ForwardToPlugin`, `routeToProcess` and `ExecuteCommandInput` are unchanged. The argument description of `RefreshSelectedCommand` changes, so `internal/core/bgp/ribevents` is listed under Subsystems changed (C-15, decided on 2026-12-05), beside `bgp/plugins/rib`. Any answer but done makes the reactor write the withdrawal it held back and raise `raiseReadvertiseWarning` |
| Exit disposition of an endpoint | `internal/component/plugin/yang/ze-plugin-conf.yang` leaf `on-exit`; readers `reactor/register_source_lease.go` `sourceGenerationCleanup` and `plugin/server/dispatch.go` (participant-exit event) | A static leaf read from the process's config at exit | Extends: the process may state its disposition at run time, and both readers ask one accessor |
| Migration of `on-exit` | `internal/exabgp/migration/migrate_bus.go` `resolveEndpointOnExit`, `isExaBGPAPIVersion4` | Writes `on-exit keep` for an explicit keep or a pinned API 4, and nothing for an explicit withdraw | Replaces the API-version half: the wrapper states it. The migration writes what the ExaBGP config wrote, withdraw included |
| Script API version | `internal/exabgp/bridge/bridge_script_version.go` `ScriptVersion.Detect` | Holds a script to the API of its first telling command, inside the wrapper | Extends: the wrapper states the exit disposition when the version is decided |
| Engine operation registry | `internal/component/plugin/server/dispatch_registry.go` `engineOps` (one `engineOp` per plugin-to-engine RPC); the operation YANG of `internal/core/ipc/yang`; the SDK calls of `pkg/plugin/sdk`; the decision row of `process-protocol.md` that every engine operation names the message it carries or none with a reason | Each runtime RPC a plugin sends the engine is one entry, from which the JSON path, the direct path and the typed bridge setter derive, so an operation works over both transports | Extends: the exit disposition is one new entry with its YANG, its `pkg/plugin/rpc` input, its SDK call and its declaration that it carries no bus message, with the reason. No second path is added |
| Migration's bus writer | `internal/exabgp/migration/migrate.go` `migrateProcesses`; `migrate_bus.go` `populateEndpointBusFilters`; the migration's warnings (`MigrateResult.Warnings`) | `migrateProcesses` turns each ExaBGP process into an external endpoint and picks its endpoint name (`endpointProcessNames`); `populateEndpointBusFilters` writes each script endpoint's `receive` and `send` blocks from the neighbors' `api` blocks. No `rib` block is written, and no `bus { participant <peer path> }` entry is written for a converted peer | Extends (C-2, AC-8): each script endpoint gains `rib { to disable; from enable; }`, each converted peer gains a central `bus { participant <peer path> }` entry carrying the same two lines, the `from` line written although `enable` is its default, so that the operator sees the switch, and a migration warning names those lines and what they do |
| Wrapper run line | `internal/exabgp/migration/migrate_bus.go` `buildWrapperRunCommand`; `internal/plugins/exabgp/main.go` `parsePluginArgs` | The migration writes `ze exabgp plugin` with `--family`, `--route-refresh`, `--add-path`, `--encoder` and `--form`, then the script's command line, and never `--respawn` or `--on-exit`; the wrapper parses those flags and the script's argv | Extends (C-4): `buildWrapperRunCommand` writes the map from ExaBGP process name to endpoint name, and `parsePluginArgs` gains the option that reads it. The wrapper refuses, by name, an `api` name the map does not hold; a run line without the option maps the wrapper's own script alone. The option's spelling follows the parser's existing flags |
| Bus send-target gate | `plugin/server/command.go` `PermitSenderPeer`; `Peer.maySend` | Refuses a plugin's command or route toward a peer its compiled `send > to` list does not cover | Extends: the compiled graph adds a created peer to the targets of its creator and of each endpoint its creation named (C-4 option (b), C-8 option (a)) |
| Display of a participant's effective bus entries | `internal/component/plugin/server/register_implied.go` registers `provideImpliedBus` through `config.RegisterImpliedBusProvider`; `provideImpliedBus` and `BuildImpliedParticipants` (`autoload_reasons.go`) project the compiled bus, and each rule or edge carries a `BusEdgeOrigin` (`bus_filter.go`: registered, written, inherited, required, dormant) rendered as the reason behind it; the "One display" decision row of `api/architecture.md` | `\| implied` shows each participant's registered defaults beside what the operator wrote, and the line or registration behind each entry, from the daemon's live compiled bus or, offline, from the config compiled alone | Extends (C-4, C-8, AC-6, AC-21): a send target the creator grant adds is shown on the creator's entry and on each named endpoint's, with the peer creation that granted it as its origin. A grant exists only at run time, so the live projection shows it and the offline one, which compiles the config alone, has none to show |
| Run-time peer creation | `reactor/reactor_peers.go` `AddDynamicPeer`, `recordCreatedPeerLocked`; `bgp/plugins/cmd/peer/create.go` `handleBgpPeerCreate`; `internal/exabgp/bridge/bridge_neighbor.go` `convertNeighborCreate` | Builds and records a peer from a command, with no record of who created it; the wrapper drops `api <process>` | Extends: the creating participant and the endpoints its command named are recorded with the peer, and the wrapper passes each `api` name on as its endpoint (C-4 option (b)) |
| Origin receipt replacement | `reactor/origin_receipt.go` `issueOriginal`, `origin_intake.go` `offerIssuedOrigin`, `origin_intake_compensation.go` `compensateOriginIntake` | A second offer of one key invalidates the first receipt; a first call still in flight fails and compensates with a withdrawal | Extends: an offer identical to the one in flight joins it (cause inferred, A-3) |
| Peer-up delivery | `reactor/peer_up_delivery.go` `startEstablishedSession`, `awaitPeerUpDeliveryForMarker`; `plugin-system.md`, "Peer-up barrier" | The engine delivers the up state to one plugin at a time and waits for each result on the delivery goroutine (`onPeerStateChangeTo`, `bgp/server/events.go`). The reactor records, per session, that the whole notification returned (`Session.awaitPeerUpDeliveryReturn`) and, for a plugin that declares the peer-up barrier, that it acknowledged (`sessionPluginReadiness.AcknowledgePeerUp`). It holds no record for the deciding process, which declares no barrier | Extends: the delivery loop also records the deciding process's acknowledgement for the session, and an origin offer toward an established session waits on that record (A-4) |
| Reload of a peer's ownership | `docs/architecture/api/architecture.md`, "The model" ("A changed effective owner joins the existing session-restart decision"); `reactor/dissemination_snapshot.go` `resolveDisseminationSettings`, `reactor/operation.go` `verifyConfigOperation` (named by the page, not read) | A reload compares each running peer with its candidate under the owner captured in its live forwarding snapshot, and a peer whose effective ordinary owner changed is re-established even when the raw grant lists are equal. A change of what the RIB receives from a peer is a bus filter change and applies live | Extends (C-6): a peer's `rib from` flip changes its effective owner, so it already rides this decision. A peer's `rib to` flip changes the RIB's reception, and through the source requirement of the owner resolution it can change the effective owner of every peer: the flip to `enable` on the first peer that sends to the RIB gives each peer with complete destination grants an owner, and the flip to `disable` on the last such peer takes it away. Those peers ride the existing decision, which compares the captured owner with the candidate's; that a reload resolves and re-establishes each of them was not read past the page (`resolveDisseminationSettings`). A `to` flip that leaves another source peer in place changes no owner: that it re-establishes the flipped peer's session is new work, a second input to the same decision |
| Reload of an external endpoint | `internal/component/plugin/server/reload_declarations.go` `RefuseChangedDeclarations`, `externalDeclarationsEqual`; `docs/architecture/hub-architecture.md`, "What the daemon does at start" | A reload that changes one of six process fields of an external endpoint (`run`, `encoding`, `respawn`, `timeout`, `on-exit`, `delivery-queue-max`) is refused whole and names a restart of ze. Bus send and receive rules lie outside those fields and reload live. A reload starts no endpoint and stops none; an endpoint is started again by a respawn or by `request plugin restart` | Extends (C-6): the check gains one compared value, the `rib to` of each endpoint the daemon runs. A reload that changes it is refused whole and names the restart of ze, as a changed `on-exit` is: the routes the endpoint already sent sit on one rail and its later withdrawal would take the other, so the change needs a new incarnation, and no reload starts or stops an endpoint. `RefuseChangedDeclarations` compares the external list alone today, so comparing a compiled-in endpoint's `rib to` is new work in the same check; the two kinds differ only in how they reach the bus (the plugin infrastructure door). An endpoint's `rib from` is a bus rule and applies live, as the other bus rules do |
| Central bus entry on a covering path | `internal/component/config/bus_validate.go` `applyCentralParticipantOverrides`, `bus_validate_rules.go` `resolveTargetPath`; `bgp/config/bus_participants.go` `resolveBGPSecondaryIPPath`; `plugin/server/delivery_graph.go` `applyCentralOverrideToInput`; `api/architecture.md`, "Groups and Dynamic Peers" | A central `bus { participant <path> }` entry must name a configured participant, a path that covers one, or a `/bgp/ip/<address>` that a peer has or that a dynamic group's range holds (the rule is then dormant and bound to that group); any other path is refused at load. The delivery graph is compiled again whenever a peer is added, and gives each peer the entry on its own path, then on a secondary path, then on its parent's path or its nearest ancestor's | Relies on it and extends (C-9): the `rib` lines ride these entries as the other items do. A peer created by command sits at `/bgp/peer/peer-<address>`, which no entry of a migrated config can name without covering every hand-written peer too, so with no matching entry the created peer carries its creator's `rib` lines, recorded with it ("The `rib` lines of a peer created at run time") |
| The owner a session captures, and the reload's comparison | `reactor/dissemination_snapshot.go` `buildDisseminationSnapshot`, `reloadSettingsSnapshot`, `resolveDisseminationSettings`; `plugin/server/dissemination.go` `ResolveDisseminationOwnerForPeer`; `reactor/delivery_graph.go` `publishDeliveryGraphLocked`; `reactor/reactor_api.go` `reconcilePeersJournaled` | A session's owner is resolved against the published graph, which holds the reactor's peers and no template. The settings owner is resolved at load and at reload over the candidate's peers and the templates, and a reload compares each running peer under the owner its live snapshot holds. A peer created at run time is in the first node set and in no candidate, and a template is in the second alone (second Facts row of `rib-transition.md`) | Extends (design item 8): one node set for every resolution, the running peers and one node per template; the settings owners are resolved again when a peer is created or removed; and a running peer whose owner changes joins the session-restart decision a reload applies |
| Reception of a peer's routes by the learned-route store | `bgp/plugins/adj_rib_in` (the store, its validation gate `applyDecision`, its page reads `replay-routes` and `replay-path`, its pre-policy view); its readers `bgp/plugins/rpki` (`Dependencies`), `bgp/plugins/rr` (`replayForPeer`, `ClaimSessionScope`) and `bgp/plugins/rs` | `bgp-adj-rib-in` stores every route a peer sends, whatever the peer's bus lines say, holds it behind the validation gate when `bgp-rpki` runs, replays it at another peer's session up, and serves it to the page reads of an explicit owner | Extends (design item 9, C-16): the store takes nothing from a peer whose state carries the fact that its routes stay out of the RIB (`rib to disable`). The pre-policy view is unchanged. A peer with `rib to disable` inside the scope of `bgp-rr` or `bgp-rs` gets no rule and no refusal: the owner forwards its live updates, and nothing of that peer is stored in the learned-route store, so nothing of it is replayed to a client that comes up later (design item 9, decided on 2026-12-05, the C-16 rows of "Decisions of 2026-12-05") |

## Design documents

Written on 2026-12-04 from `./le spec design documents`, after C-1 and C-2
were answered, and revised the same day when Thomas moved the switch to the
bus, again after each refusal by a design judge, and on 2026-12-05 when he
set the migration's `from` line to `enable`. That last revision removed no
row and changed no verdict: it changed what the rows on a producer with
`rib to disable` and on a peer with `rib from disable` say of a migrated
config. A judge refused that revision on digest 4592e034b913, and the one
that answers it, the same day, removed no row either: it restates those
rows from the fact that a converted peer of a migrated config has no
ordinary owner, and adds four `agrees` rows on `rib-transition.md`: one for
the section that states the source half of the owner resolution, and one
for each of the page's three Facts rows (what makes a process an owner,
when each reader of the owner is resolved, and which sent rows each refresh
sends again). A judge refused that text on digest ac46c1009f60. The revision that
answers it removed no row. It adds the verdict that the `config/syntax.md`
row of 2026-12-05 lacked, quotes the first two Facts rows of
`rib-transition.md` as corrected for the validator and for a dynamic
group's template, and restates the rows that had the owner resolution
alone leave a migrated config with no ordinary owner: the validator that
runs before it refuses that config today, and design item 7 changes the
validator. On 2026-12-05 the text gained the decisions of that day (the
table "Decisions of 2026-12-05"): two `departs` rows, on
`hub-architecture.md` and on `api/architecture.md`, "Groups and Dynamic
Peers", a verdict on the fourth decision row of `config/syntax.md`, and the
rows restated for design items 8 and 9. The same day it gained a
`departs` row on `rib-storage-design.md`, "Adj-RIB-In route keys", which
design item 9 changes, and five `agrees` rows on Facts rows of
`rib-transition.md` and `api/architecture.md` that record what the
decisions were read on. After the judge that refused digest
2f9d01186140, it gained a `departs` row on `docs/guide/rpki.md`,
"Validation Flow", step 3, which design item 9 changes too (item 19).
Every decision row of a derived
page has a verdict. Twenty-seven rows are `departs`, on ten pages. Each is
decided: six by Thomas, the five rows of the script exit he approved on
2026-12-05 and item 13's row, which is his route-refresh ruling of
2026-12-04, and
twenty-one by the main session under his rule that a departure which follows
from his rulings is decided and recorded with its reason
(`ai/META-DECISIONS.md`, "Rules for the main session"). The table under
"Documents departed from" names the authority and the ruling for each
group, and the pages are corrected in the implementation work:

- `api/architecture.md`, three rows: the grant of a created peer beside a
  written `send > to` list (C-4, C-8), the FlowSpec requirement that no
  longer covers a peer with `rib to disable` (C-10), and a fourth case of
  "Groups and Dynamic Peers", a peer created by command, which takes its
  creator's `rib` lines (C-9).
- `hub-architecture.md`, one row: a reload that changes a running
  endpoint's `rib to` is refused although the six declaration fields are as
  they were (C-6).
- `exabgp-differences.md`, three rows: the two accepted differences this
  design removes (C-8, AC-3), and the sentence on what the migration writes
  for `on-exit`.
- `exabgp-bridge.md`, two rows: the same sentence on what the migration
  writes for `on-exit`, and the `api <process>` words of `create neighbor`,
  which the wrapper reads and drops today (C-4, C-8, AC-21).
- `exabgp-migration.md`, one row: the same sentence on `on-exit`.
- `process-protocol.md`, eight rows: three statements that an ordinary owner
  is offered, or refuses, before direct output, and direct output around the
  provider (consequence 1 of C-2); a manual withdrawal and the restoration
  path that keep their existing behavior (C-12); the SENT replay that keeps
  its existing path (C-11, C-14); the wrapper that decides nothing at exit
  (AC-3).
- `update-building.md`, four rows: a peer-up replay that takes a populated
  slot, and a direct withdrawal that no longer has its ordinary meaning on a
  peer the RIB feeds (C-12, the two statements of item 8 of "Documents
  departed from"); a direct withdrawal on an armed connection that is not
  written because the RIB's route holds its slot (C-12, item 15); and the
  refresh of a route-server client with `rib from disable`, which does not
  re-advertise the routes its owner forwarded (C-14, Thomas's ruling,
  item 13).
- `rib-storage-design.md`, three rows: a recipient outside the selection that
  keeps the RIB's sent-history refresh (C-14); the replay claims and the
  unheld-role fallback, which no longer decide `bgp-adj-rib-in`'s automatic
  replay for a peer with `rib from disable` (design item 6, item 16); and
  the store's one entry per received route, which it no longer keeps for a
  peer with `rib to disable` (design item 9, item 19).
- `bgp/replay-cursor.md`, one row: the peer-up replay authority, which the
  reactor's replay of its direct record does not carry while it takes a
  populated slot (C-12).
- `docs/guide/rpki.md`, one row: step 3 of "Validation Flow", which tells
  the operator that every route is stored as pending, while a peer with
  `rib to disable` has nothing stored (design item 9, item 19).

C-8 is decided as option (a) with C-4 option (b), so its three rows (on
`api/architecture.md`, `exabgp-differences.md` and `exabgp-bridge.md`)
stand as departures. Thomas was told consequence 1 of C-2 and did not
object; that is not an approval, and its departures are decided by the
main session from his C-2 ruling and the bus decision rows. A
migrated config does not meet consequence 1 as the migration writes it: its
converted peers have no ordinary owner, so the 18 cases do not rest on the
four `process-protocol.md` rows it brings (the first statement of item 5
and the three of item 7 of "Documents departed from"). Those rows arise
once a peer feeds the RIB.
"What a
Withdrawal Carries" was rewritten on 2026-12-04 to the C-3 answer and no
longer departs.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | The exit disposition is an engine operation a forked plugin sends over its connection, the creator grant is a fact of the compiled delivery graph, and the wrapper that uses both is always an external process (invariant 5). |
| `ai/doors/bgp-engine.md` | Boundaries | the door covering `internal/component/bgp/reactor` | "Never name a plugin package from the reactor." | agrees | `rib from disable` makes the owner resolution answer none, and `rib to disable` is a fact of the sender's compiled filter. The reactor reads both through the delivery graph and names neither `bgp-rib` nor the wrapper. |
| `ai/doors/bgp-plugins.md` | Boundaries | the door covering `internal/component/bgp/plugins/cmd/peer` | "A barrier or a report is about timing, never about permission." | agrees | The cluster 7 wait delays the answer to an offer until the deciding process took the session. It grants nothing and refuses nothing, and the end of the session releases it. |
| `ai/doors/plugin-infra.md` | Boundaries | the door covering `internal/component/plugin/server` | "One engine-op entry per RPC." | agrees | The exit disposition statement is one engine-op entry, reached by the JSON path and the direct path alike. |
| `ai/doors/system-plugins.md` | Boundaries | the door covering `internal/plugins/exabgp` and `internal/exabgp` | "Every plugin here can run in another process." | agrees | The wrapper states its exit disposition through the SDK call, over its own connection. |
| `ai/META-DECISIONS.md` | Code and dependencies | an owner rule, added beyond the derivation | "code name a specific feature, plugin, field or path is wrong, however" | agrees | Invariant 2: the `rib` block is the bus's own and names no plugin, "the RIB" is the holder of the declared ordinary dissemination role, and the operation and the grant are open to any process (K-6). |
| `ai/META-DECISIONS-SITUATIONAL.md` | ExaBGP compatibility | an owner rule, added beyond the derivation | "done, not asked. It lives only in the bridge and the migration." | agrees | What is ExaBGP's own stays in the wrapper (the API version a script is held to, and the statement the wrapper makes from it) and in the migration (it writes the `rib` lines, and `on-exit` as the ExaBGP config wrote it). The `rib` block, the exit disposition operation and the creator grant are general mechanisms of the bus and of BGP that name no ExaBGP, as `session as-set accept` is. |
| `ai/META-DECISIONS-SITUATIONAL.md` | ExaBGP compatibility | an owner rule, added beyond the derivation | "same effect on the remote router, not a byte-for-byte copy." | agrees | K-9: clusters 1 and 2 change the shape of a valid UPDATE and never its effect. The 18 cases get the recorded bytes anyway, on the direct rail, which they reach through the existing partition because a converted peer of a migrated config has no ordinary owner (K-2); a producer that keeps `to enable` toward a peer the RIB owns gets the RIB's shapes (C-3). |
| `docs/architecture/exabgp-bridge.md` | Design decisions | the `// Design:` page of `internal/component/bgp/reactor/peer_static_restore.go`; modified by this spec | "and the switch is on the bus, never on the BGP peer" | agrees | The row is C-1 and C-2 as Thomas answered them, rewritten on 2026-12-04 from the peer placement he first took. It was rewritten again on 2026-12-05 to what he then said of the `from` line: the migration writes `from enable`, and writing `from disable` or leaving the line out is forbidden. This design is its implementation: `ze exabgp migrate` writes `rib { to disable; from enable; }` on every script endpoint and every converted peer, and nothing is added to the `bgp` block. The row's reason, that no migrated source feeds the RIB, is what the owner resolution enforces: with no peer that sends to the RIB, no converted peer has an ordinary owner (the row on `rib-transition.md`). Since 2026-12-05 the row names what makes the `from` line matter as the code has it, "once a peer, or a dynamic group's template, sends its received routes to the RIB": the main session corrected that wording, committed in `1359dbe723` with his `Decision-changed` line (item 9.2 of "Owed before `design`"). The row of 2026-12-04 was committed in `fe445dba72` with his `Decision-changed` line, and the rewrite of 2026-12-05 in `7d38852082`. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same page | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | The design adds no config root, no runner and no endpoint setting for ExaBGP. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same page; the row records Thomas's ruling on the second question of C-14 | "answers a route refresh the way ExaBGP does" | agrees | The design is that ruling: the reactor answers the route refresh, and `clear bgp rib out`, of every peer with `rib from disable` with its configured routes, default-originate included, and the direct record, and nothing else ("A route refresh on a peer the RIB does not feed", AC-20). A peer with an explicit owner, a route-server client included, gets the same answer, with no rule of its own and no refusal at commit. Since 2026-12-05 no migrated peer carries the line, so the ruling governs a peer on which an operator writes it. A converted peer keeps `rib from enable` and has no ordinary owner: the row's wording does not cover it, and the design does not rest it on the row. It is answered by `bgp-rib`'s sent-history refresh, as every peer with no ordinary owner is today (A-1), which re-sends the session's sent rows: on a migrated config as the migration writes it, the scripts' routes and the configured routes, the set the ruling names. The row does not have to cover a peer with no ordinary owner: `bgp-rib` answers its refresh from the sent rows it keeps across a session end (third Facts row of `rib-transition.md`). |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same page | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Neighbor inspection is not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same page | "request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready`" | agrees | The delivery of received UPDATEs to the wrapper is not touched. |
| `docs/architecture/exabgp-bridge.md` | Facts | same page | "ExaBGP 6.0 keeps the routes an API command announces in the outgoing table of each neighbor the command matches, and a new session of that neighbor is sent every route the table holds." | agrees | The direct rail's record gives a migrated peer the same two properties: its routes are kept per peer, and a new session is sent them again once the record is replayed at session up (AC-9, A-8). |
| `docs/architecture/api/process-protocol.md` | Facts | the `// Design:` page of `internal/component/bgp/reactor/origin_direct.go`; modified by this spec | "The direct rail keeps a per-peer record of what each process announced on it, and nothing reads that record when a session comes up. `directOriginTable` holds, per Peer incarnation and per participant, the family, NLRI and build of each route a process wrote or queued on the direct rail. A session end removes nothing from it: an entry leaves on an explicit withdrawal, on its process's exit without `keep`, on the peer's removal and at reactor stop. Its readers are the exit cleanup (`endOwner`), the peer removal (`removePeer`), the reactor stop (`clear`) and the refresh's replay offer (`isContributionCurrent`). `restoreConfigured` keeps no record of process routes: it reads the peer's configured routes when a withdrawal is written." | agrees | Consequence 2 of C-2 rests on it: the record ExaBGP's resend needs exists, and the work is to read it at session up, on every peer, and on the route refresh of every peer with `rib from disable` (C-14). |
| `docs/architecture/exabgp-bridge.md` | Facts | same page | "ExaBGP 5.0.15 sends a neighbor's new session every route its outgoing table holds." | agrees | Same as the row above, for the 5.0 line. |
| `docs/architecture/exabgp-bridge.md` | Facts | same page | "ExaBGP 6.0 decides what happens to the routes of a helper that exited in this order: the on-exit word of its process block when one is written, then keep for a helper held to API 4, then withdraw for a helper held to API 6 and for one whose API is undecided." | agrees | The precedence of the run-time statement is this order: the operator's leaf, then the wrapper's statement of keep for a script held to API 4, then withdraw (AC-3, AC-10). |
| `docs/architecture/exabgp-bridge.md` | Facts | same page | "ExaBGP 4.2.25 and 5.0.15 hold no on-exit word, no exit marker and no withdrawal of a helper's routes: the rule that decides what happens to an exited helper's routes exists from 6.0 only." | agrees | A script held to API 4 keeps its routes, which is what these releases do; the wrapper states keep for it. |
| `docs/architecture/exabgp-bridge.md` | Facts | same page | "ExaBGP 6.0 sends a neighbor no route it received from another neighbor: a received route is written to the incoming table of the neighbor it came from, and the writers of an outgoing table that were read take a configured route or an API command." | agrees | It holds for every converted peer of a migrated config as the migration writes it. Each converted peer carries `rib to disable`, so the routes it sends do not enter the RIB, and with no peer that sends to the RIB no converted peer has an ordinary owner: `bgp-rib` selects nothing for it and holds no learned route. A producer's routes reach the peer on the direct rail, by the existing choice of rail, and its configured routes from its config, which are ExaBGP's two writers (AC-8, K-5). The migration declares no plugin that loads `bgp-adj-rib-in`. Three cases fall outside the fact and are named: a peer the operator adds that sends to the RIB, which makes the RIB the converted peers' owner, so that they receive its routes, which is what the `from enable` line is written to show; a peer the operator creates by command with no bus rule on its path, whose routes enter the RIB (a peer a script creates carries its creator's `rib to disable`, C-9); and a route reflector or route server the operator binds a converted peer to, whose forwards are that owner's (design item 9, decided on 2026-12-05: such a peer gets no rule and no refusal; the owner forwards its live updates, and nothing of it is stored in the learned-route store, so nothing of it is replayed to a client that comes up later). `bgp-adj-rib-in` does not fall outside it: where an operator loads the plugin with `bgp-rpki` or `bgp/pre-policy-rib`, the store takes nothing a converted peer sent, because each carries `rib to disable` (design item 9, AC-26), so neither its automatic peer-up replay nor the operator's `request bgp adj-rib-in replay` has a route of one converted peer to send another. For a peer on which an operator writes `rib from disable` and that has no explicit owner, the fact holds through design item 6: `bgp-rib` sends it nothing, and `bgp-adj-rib-in` runs no automatic replay for it and refuses it as the target of the operator command (AC-22). A peer with an explicit owner, a route-server or reflector client, still receives what that owner forwards and replays: design item 2 keeps the owner's role, and Thomas's ruling of C-14 gives such a peer with `rib from disable` ExaBGP's answer with no rule of its own, ExaBGP having no route server whose behaviour this fact could describe. |
| `docs/architecture/exabgp-bridge.md` | Facts | same page | "ExaBGP 6.0 create neighbor and peer create take the api word any number of times, each followed by a process name, and record those names as the api processes of the neighbor they create." | agrees | The grant gives the creating script the peer it created (C-8 option (a)), and gives each process the command names the same peer, at its creation and on its creator's authority alone (C-4 option (b), AC-21). C-4 option (a) would refuse a name other than the script's own, as a documented difference. |
| `docs/architecture/exabgp-bridge.md` | A group is applied at its end | same page | "gives none. The routes of a closed group are translated, netted and sent as one" | agrees | AC-2: on the direct rail a batch is built as one UPDATE for a peer that groups updates (`announceBatchToPeers`). |
| `docs/architecture/exabgp-bridge.md` | Script exit, respawn, and route ownership | same page | "Route ownership belongs to the BGP engine per participant, the same way the" | agrees | The engine keeps ownership per participant (`directOriginTable`) and the wrapper gains no ledger. The run-time statement changes which word the engine reads at exit, never who holds the routes. The section's sentence on what the migration writes departs: it is the next row. |
| `docs/architecture/exabgp-bridge.md` | Script exit, respawn, and route ownership | same page | "`on-exit keep` or API 4 keep-on-exit behavior requires it) and is not intended" | departs | The sentence says `ze exabgp migrate` emits `on-exit keep` where API 4 keep-on-exit behavior requires it. Rule 5 of "A process states its exit disposition at run time" removes that half: the migration writes `on-exit` only as the ExaBGP config wrote it, and the wrapper states `keep` for a script it holds to API 4 (AC-3, AC-10). The same statement stands on `process-protocol.md`, `exabgp-differences.md` and `exabgp-migration.md`, and each has its `departs` row. It is decided by the authority that "Documents departed from" names; the sentence is rewritten in phase 3. |
| `docs/architecture/exabgp-bridge.md` | One bus endpoint per ExaBGP process | same page | "each ExaBGP script is an ordinary `bus { endpoint <name> { ... } }` stanza" | agrees | The endpoint stanza gains the bus's generic `rib` block, which any endpoint may carry, and no ExaBGP setting; the exit disposition is stated at run time. |
| `docs/architecture/exabgp-bridge.md` | A neighbor command is one of three things | same page; added on 2026-12-04 after the fourth design judge found the departure | "`api <process>` is read and dropped (`convertNeighborCreate`)." | departs | The section says the wrapper drops every `api <process>` word of `create neighbor`; its table maps the word to "accepted and dropped: `create bgp peer` has no keyword for it"; and it says which peers the script addresses "is decided by its endpoint's `send` and `receive` blocks". C-4 option (b) with C-8 option (a) changes all three ("The peer a participant created is in its send scope", AC-21): the wrapper turns each named process into its endpoint through the name map of its run line and passes it with the creation, `create bgp peer` gains the argument that carries those endpoints, and the creator and each named endpoint have the created peer among their send targets beside their written lines. Under C-4 option (a) the section still departs: a name other than the script's own is refused by name rather than dropped, and the creator is still granted. Under C-8 option (b) no grant is built and the section stands. The section "Bus scoping replaces ExaBGP's neighbor `api` block" states the same scope in general words ("the bus itself filters per peer and per message kind using the endpoint's `receive` and `send` blocks"), and its narrowing reads the compiled filter, which carries the grant: it is given no row of its own and gains a sentence naming the grant in the same rewrite. It is item 14 of "Documents departed from" and is decided by the authority that "Documents departed from" names with C-4 and C-8; the section is rewritten in phase 4. |
| `docs/exabgp/exabgp-differences.md` | One wrapper endpoint per script (bus model differences) | added beyond the derivation: the page records as accepted two differences this design removes | "A scoped script does not reach a peer created at run time." | departs | C-8 option (a) with C-4 option (b): the grant lets a script reach the peer it created, and lets each script the creation named reach it too, so the line is removed. Under C-8 option (b) the line stays and the test judge rules on api-v6-vocabulary. |
| `docs/exabgp/exabgp-differences.md` | One wrapper endpoint per script (bus model differences) | same page | "an in-wrapper ledger, a script that changes its own API version at run time no" | departs | AC-3: the wrapper's run-time statement makes the API a script is held to decide again whether its routes are kept, with no ledger in the wrapper. The sentence is removed with phase 3. |
| `docs/exabgp/exabgp-differences.md` | One wrapper endpoint per script (bus model differences) | same page | "default (unless `external { on-exit keep; }` is set, which `ze exabgp migrate`" | departs | The bullet says the migration writes `on-exit keep` where ExaBGP retains. ExaBGP retains for a helper it holds to API 4 at run time, which the migration cannot see and no longer guesses from a pinned version: it writes `on-exit` only as the ExaBGP config wrote it, and the wrapper states the rest (rules 4 and 5, AC-3). Same departure as the row on `exabgp-bridge.md`, "Script exit, respawn, and route ownership". It is decided by the authority that "Documents departed from" names; the bullet is rewritten in phase 3. |
| `docs/exabgp/exabgp-migration.md` | Config Migration | added beyond the derivation: the page states the migration rule this design removes | "becomes `external { on-exit keep; }` for `on-exit keep` and for a process held" | departs | The page says a process held to API version 4 with no `on-exit` leaf migrates to `on-exit keep`, and that `on-exit withdraw` writes nothing. Rule 5 changes both: a pinned API 4 writes nothing, because the wrapper states `keep` for it, and a written `on-exit withdraw` is written as `withdraw`, so that the operator's word wins over the wrapper's statement (AC-10). Same departure as the row on `exabgp-bridge.md`. It is decided by the authority that "Documents departed from" names; the paragraph is rewritten in phase 3. |
| `docs/architecture/api/process-protocol.md` | Design decisions | the `// Design:` page of `internal/component/bgp/config/dissemination_config.go`; modified by this spec | "Every engine operation names the message it carries or `none` with a reason" | agrees | The exit disposition operation declares that it carries no bus message, with its reason: it states the caller's own disposition and addresses no participant. |
| `docs/architecture/api/process-protocol.md` | Design decisions | same page | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | The row forbids dropping an event on queue overflow, and the design drops none. Two of the messages it adds are not events: the replay of direct routes reads the reactor's own record (`directOriginTable`), at session up and for the refresh of a peer with `rib from disable` (C-11, C-14), and the held-back answer of a selected write (C-12) is the result of the process's own call. The third, the hand-back of a displaced prefix (design item 5, Data Flow step 6, the "Engine to `bgp-rib`" row of Boundaries Crossed, R-3), is not an event either: C-15 was decided on 2026-12-05 as option (a), a request with an answer, `request bgp rib refresh-selected` with an optional prefix argument, which the condition-flip pass already sends the deciding process through the `execute-command` callback. No event carries it, so the row's rule on event delivery does not reach it. Where `bgp-rib` still keeps a sent history, for a peer it feeds, that history rests on this row as it does today. |
| `docs/architecture/api/process-protocol.md` | Design decisions | same page | "is dropped when it fails, and ze starts without it" | agrees | `bgp-rib` on a migrated config is declared by the config as it is today; the `rib` lines change what a participant exchanges with it, never whether it loads. |
| `docs/architecture/api/process-protocol.md` | Mutating local-origin intake | same page | "keeps direct origination; an absent or unready configured owner refuses intake." | departs | The first half stands: a peer with `rib from disable` resolves no ordinary selecting owner, so it keeps direct origination. The second half departs for one producer class: a producer with `rib to disable` is never offered to intake, so toward a peer whose configured owner is absent or unready its route goes out on the direct rail where the page says intake is refused. Every producer that keeps `to enable` is still refused there. A migrated config does not meet this row or the two below as the migration writes it: a converted peer has no ordinary owner, so the first half covers it, and its scripts reach it by the existing choice of rail. It meets them once a peer feeds the RIB, which makes `bgp-rib` the configured owner of every converted peer. It follows from consequence 1 of C-2 and is decided by the authority that "Documents departed from" names; the sentence is rewritten in phase 2. |
| `docs/architecture/api/process-protocol.md` | Mutating local-origin intake | same page | "Announce/Withdraw batch entry points, an ordinary configured owner with intake" | departs | The page says such an owner receives the offer before direct output. For a producer with `rib to disable` the owner receives no offer at all: `offerOriginBatch` leaves every peer on the direct rail for that sender, a peer whose ordinary owner declares intake included (design item 1). For every other producer the statement stands. Same approval and same rewrite as the row above. |
| `docs/architecture/api/process-protocol.md` | Mutating local-origin intake | same page | "An absent, stopped, pre-Stage1 or still-starting configured owner refuses the" | departs | The page says such an owner refuses the offer before direct output. A producer with `rib to disable` makes no offer, so nothing is refused and its route reaches the peer directly while the owner is absent, stopped or starting. That is what the line asks for: the producer's routes do not go to the RIB, so the state of the RIB does not hold them. For every other producer the refusal stands. Same approval and same rewrite. |
| `docs/architecture/api/process-protocol.md` | Original local output across process and Peer lifetimes | same page | "name branch. Rejected or failed replay is an error. It does not grant direct" | departs | A producer with `rib to disable` sends direct output to a peer whose ordinary owner is the RIB, which is direct output around the provider. A migrated config does so only once a peer feeds the RIB: as the migration writes it, no converted peer has an ordinary owner, and there is no provider to go around. Consequence 1 of C-2 states the rule for it (the direct route wins its prefix while it stands, and the RIB's route is sent again on its withdrawal), and Thomas did not object when told; the departure is decided by the main session from his C-2 ruling. The same section says an accepted direct entry "cannot withdraw an entry now owned by a selecting process": under the slot rule of design item 5 a selecting process does not come to own a slot while a direct route holds it, so that paragraph is rewritten with this one. The section is rewritten with phase 2 to state the rule. |
| `docs/architecture/api/process-protocol.md` | Original local output across process and Peer lifetimes | same page | "script's routes and decides nothing at exit: it ends with its script, and the" | departs | The paragraph says the wrapper decides nothing at exit, that the endpoint's `on-exit` leaf decides alone, and that `ze exabgp migrate` writes `on-exit keep` for a process it finds held to API 4. The run-time exit disposition changes all three: the wrapper states `keep` or `withdraw` once it knows its script's API, the leaf decides only when the operator wrote it, and the migration's rule for a pinned API 4 is removed (rules 1, 4 and 5 of "A process states its exit disposition at run time", AC-3, AC-10). The wrapper still keeps no ledger. It is decided by the authority that "Documents departed from" names; the paragraph is rewritten in phase 3. |
| `docs/architecture/api/process-protocol.md` | Original local output across process and Peer lifetimes | same page | "manual API withdrawals retain their existing behavior." | departs | The paragraph ends by saying a current direct withdrawal and an explicit manual API withdrawal keep their existing behavior, which is to be written whatever holds the slot (first Facts row of `update-building.md`). Under the slot rule (design item 5, C-12) a direct withdrawal that meets a slot the RIB's selection holds, with no direct route on it, is not written, and one that ends the last direct route of a slot that displaced the RIB's route is answered by the RIB's route in place of a withdrawal. On a peer with no ordinary owner the sentence stands, and a converted peer of a migrated config is one. The departure arises once a peer feeds the RIB, which makes the RIB the converted peers' owner and can give it a route for the prefix. It is decided by the authority that "Documents departed from" names with C-12; the paragraph is rewritten in phase 2. |
| `docs/architecture/api/process-protocol.md` | Original local output across process and Peer lifetimes | same page | "scopes retain their existing restoration path. Configuration and SENT state" | departs | The page says a direct scope keeps its existing restoration path, which is `restoreConfigured`: a withdrawn prefix the peer's config also announces is given back as the configured route. Under the slot rule that path is taken only when the slot records no displaced RIB route. When it does, the prefix is handed back to the RIB, whose route is written, and `restoreConfigured` is not asked (the last three rows of the table of design item 5). The second sentence stands: configuration and SENT state gain no election authority. On a peer with no ordinary owner the path is unchanged, and a converted peer of a migrated config is one: a slot a script's route took from the peer's configured route goes back to that route through `restoreConfigured` (AC-4). The departure arises once a peer feeds the RIB. It is decided by the authority that "Documents departed from" names with C-12; the paragraph is rewritten in phase 2. |
| `docs/architecture/api/process-protocol.md` | Mutating local-origin intake | same page | "Explicit RS/RR, received maintenance, source recovery and SENT replay keep" | departs | The page says SENT replay keeps its existing path. Two parts of it move (C-11 option (a), C-14): at session up `bgp-rib`'s sent history no longer re-sends a direct route, which the reactor replays from its own record; and a peer with `rib from disable` is sent nothing from that history, at session up or on a refresh, the reactor answering both. Explicit route server and reflector output, received maintenance and source recovery keep their paths, and so does the SENT replay of every other row of a peer the RIB feeds. A converted peer of a migrated config meets the first part: it has no ordinary owner and keeps `rib from enable`, so today `bgp-rib`'s sent history re-sends its script's routes at a reconnect, and under this design the reactor does. Its refresh keeps the SENT replay as the page states it (A-1). The second part is met by a peer on which an operator writes `rib from disable`. It is decided by the authority that "Documents departed from" names with C-11 and C-14; the sentence is rewritten in phase 2. |
| `docs/architecture/api/process-protocol.md` | Facts | same page; row added by this spec on 2026-12-04 | "The engine delivers a peer's up state to one process at a time and waits for each result, and it tells the reactor that a process acknowledged only when that process's compiled registration declares the peer-up barrier. `onPeerStateChangeTo` calls `AcknowledgePeerUp` and `SignalPeerUpBarrier` for a process `procRequiresPeerUpBarrier` accepts and for no other, and `bgp-rs` is the one plugin that declares `PeerUpBarrier`. The reactor therefore holds no record that the process deciding a peer's ordinary output took the up state: what it holds per session is that the whole notification returned (`Session.awaitPeerUpDeliveryReturn`)." | agrees | A-4 and the cluster 7 wait rest on it: the record an origin offer waits on does not exist, so the delivery loop adds it, and the offer does not wait on the whole notification. |
| `docs/architecture/api/process-protocol.md` | Facts | same page; row added by this spec on 2026-12-05 | "Only an ordinary owner, or a replay claimant that takes the peer's delivery, stands `bgp-adj-rib-in`'s automatic peer-up replay down. `selectedStatePeer` sets `ordinary-replay-owned` on an UP only when the session is captured and the peer has an ordinary owner, and reads nothing of the peer's bus lines beyond what the owner resolution answered. On an UP that carries neither that advisory nor the reason `attached`, `handleStructuredState` and `handleState` run `runPeerUpReplay` unless `replayDrivenElsewhere` answers that a claimant declared `bgp-peer-up-replay` and is not listed among the event's unheld roles; `signalSessionReady` runs either way. `runPeerUpReplay` relays the stored routes learned from every other peer that `walkReplayRoutes` keeps, which skips FlowSpec copies, ineligible routes, import-filtered routes and routes an applied source policy denies, and then the FlowSpec rules it fetches from the selecting RIB. `request bgp adj-rib-in replay <peer>` relays the same stored routes on an operator's command with no check of the target's bus lines." | agrees | Design item 6 rests on it: a peer with `rib from disable` has no ordinary owner and the same projection as a peer that keeps `rib from enable`, so on a config that loads `bgp-adj-rib-in` and no claimant holds the peer it is replayed every learned route today. The gate therefore needs an input of its own, the learned-replay fact, and the operator's replay command a refusal. K-5 rests on the row too: a converted peer has no ordinary owner, so the advisory is not set for it, and where an operator loads the plugin the replay reaches it. |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | same page; added on 2026-12-05 because design item 6 extends the advisory it describes | "then skip automatic peer-up replay and still report readiness for that connection." | agrees | The paragraph gives `ordinary-replay-owned` its meaning: the captured connection has an ordinary selected-output owner, auxiliary stores skip automatic peer-up replay and still report readiness, and a destination served by an explicit role carries false. Design item 6 keeps that advisory and that meaning, and adds beside it a second fact with a meaning of its own, the peer's `rib from disable`, which auxiliary stores read the same way: skip the automatic replay, report readiness. A peer with `rib from disable` and an explicit owner carries false for the first and true for the second. Phase 2 adds a paragraph naming the new fact. |
| `docs/architecture/update-building.md` | Design decisions | the `// Design:` page of `internal/component/bgp/reactor/selected_flush.go` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | The direct rail keeps that gate. The design adds no session setting. |
| `docs/architecture/update-building.md` | Design decisions | same page | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write" | agrees | Two writes of this design are judged against the row. The replay of the direct record at session up is neither of the row's cases: it is the first write of each route on a new session, which holds no receipt of it yet, so it takes a new receipt and records its owner as any first announce does, on an empty slot or on one the peer's configured route or the RIB's selection already filled (the row below on "Local Duplicate Evidence in the Shared Adj-RIB-Out"). The answer to a ROUTE-REFRESH and to `clear bgp rib out` on a peer with `rib from disable` (C-14) is the row's replay: a route the current export policy permits keeps its owner and its revision, and one the policy now denies is withdrawn and its sent receipt ended. A replay marker alone would not keep the owner, because `initBatchOwner` gives a batch with only `NLRIBatch.Replay` no authority and the writer records the write's own owner; each route of the answer therefore carries its slot's stored sent receipt, as the condition-flip rebuild does, read in the one place "The receipt the reactor's own writes carry" states. The source of the replayed routes moves, for that peer, from `bgp-rib`'s sent history to the reactor's record and the peer's configured routes; the rule does not move. The row's first case, the condition-flip rebuild, is asked of `bgp-rib` by the reactor's re-advertisement pass today: `runRefeedLocalIfAvailable` sends `request bgp rib refeed-local` for each candidate family, from both passes of `runReadvertisePass`. A peer with `rib from disable` takes the explicit pass, and for it that step rebuilds the direct rows from the direct record under the same rule, carrying the same stored receipt with no replay marker, the revision advancing and the owner kept (C-14, the Existing Mechanisms row on the pass). |
| `docs/architecture/update-building.md` | What a Withdrawal Carries | same page; rewritten by this spec on 2026-12-04 | "A producer that leaves `to enable` has chosen the RIB's output, and its withdrawal takes the RIB's shape." | agrees | The section was rewritten to the C-3 answer: the direct rail carries the caller's attributes for every family but unicast (AC-1), and the RIB's selected writer writes the bare shape. |
| `docs/architecture/update-building.md` | Local Duplicate Evidence in the Shared Adj-RIB-Out | same page | "Every output rail records through the same final writer. Local advertisements" | agrees | Cluster 4 on a migrated peer is answered here: the second identical announce reaches the final writer, which withholds it (`suppressesLocalDuplicate`). |
| `docs/architecture/update-building.md` | Local Duplicate Evidence in the Shared Adj-RIB-Out | same page | "it may populate only an empty slot while that initial phase remains open." | departs | The sentence is about a deliberate peer-up replay, and `adjOutInitial` in `adjOutWrite.allow` enforces it: an initial replay that meets a populated slot is refused. The replay of the direct record at session up is a resend at peer-up that takes a populated slot: one the peer's configured route filled, or one the RIB's selection filled when it landed first. It is written under the authority its first announce carried, an originated direct write with no selecting process and no source, and not under the initial-replay token, so the check of `adjOutInitial` is untouched and every plugin's peer-up replay keeps the empty-slot rule (design items 4 and 5, C-12). It is recorded as a departure because the page's sentence, read plainly, covers every peer-up replay. It is decided by the authority that "Documents departed from" names; the sentence is rewritten in phase 2 to say which replays it binds, and the section gains the slot rule. |
| `docs/architecture/update-building.md` | Selected-route transactions | same page | "decides this boundary. Current direct output still retires, and explicit manual" | departs | The page says explicit manual withdrawals retain their ordinary semantics, and the Facts row below says what those are: a direct withdrawal is written whatever holds its slot. On a peer the RIB feeds, the slot rule changes it for a producer with `rib to disable`: its withdrawal is not written on a slot the RIB's route holds (item 15), and where a slot its direct route holds displaced the RIB's route the prefix is handed back and the RIB's route is written in place of the withdrawal (design item 5, AC-16). On an empty slot it is written as today. On a peer with no ordinary owner the sentence stands, and the restriction on a registry retirement that the same paragraph states is kept. A converted peer of a migrated config has no ordinary owner, so the sentence stands for it. Both changed cases need the RIB as the peer's owner and the RIB's route on the slot, so a migrated config meets them once a peer feeds the RIB. It is decided by the authority that "Documents departed from" names with C-12; the paragraph is rewritten in phase 2. |
| `docs/architecture/update-building.md` | A Withdrawal Names a Route This Connection Advertised | same page; added on 2026-12-04 after the eighth design judge | "every later withdrawal is written, whether or not the peer holds the route named. A key-based rule would be a different rule and a wrong one" | departs | For one case only: a direct withdrawal of a prefix whose slot the RIB's selected route holds, with no direct route there, is not written, because it would remove the RIB's route from a peer the RIB feeds; that is a rule on who holds the slot, the kind of rule the sentence calls wrong (design item 5, C-12, AC-16). The answer keeps the section's other rule, that a withdrawal not written is reported and never answered with a bare done, through reports of its own, because the section's are about the connection: `route.ErrWithdrawWithheld`, the line of `logWithdrawWithheld` and `withheldCount` say that the session advertised nothing (RFC 4271 Section 4.3), and they keep that meaning. The producer is told through a sentinel of its own, `route.ErrWithdrawHeldForRIB`, among the warnings of its answer, whose reason is that the RIB's route holds this prefix on that peer, so the withdrawal would remove it; with an Info line of its own naming the peer and the prefix, and a per-peer counter of its own (the Existing Mechanisms row on the withheld-withdrawal report). Every other direct withdrawal on an armed connection is written as the page says, an empty slot included, and a connection that advertised nothing still withholds, with the section's own reports. The hand-back of a displaced prefix is not this departure: the RIB's route written in its place replaces the direct route on the peer, and when the hand-back is not answered with done the withdrawal is written. A migrated config meets the case once the RIB is a converted peer's owner and holds a route for the prefix, which needs a peer that feeds the RIB. It is decided by the authority that "Documents departed from" names with C-12; the section gains the exception in phase 2 (item 15 of "Documents departed from"). |
| `docs/architecture/update-building.md` | Facts | same page; row added by this spec on 2026-12-04 | "A withdrawal on the direct rail is written whatever holds its slot, and the final writer stages no owed work for it. Such a withdrawal reaches `adjOutWrite.allow` as an originated write with no authority, so `sourceBound` is false, and `owesWithdrawal` answers false for every write that is not source-bound and for every slot whose owner has no received source. The withdrawal is admitted, on a slot a selecting process holds for a selected route included; only a registry retirement, an own-route policy removal and an unowned stale batch are refused there." | agrees | K-4 and consequence 1 of C-2 rest on it: nothing today gives a withdrawn direct route's prefix back to the RIB, so the hand-back is new work. |
| `docs/architecture/update-building.md` | Facts | same page; row added by this spec on 2026-12-04 | "This row covers three of the announcements `adjOutWrite.allow` admits, a selecting process's, a direct one and a plugin's peer-up replay, and of the three only the last is refused a populated slot; the forwarded, expected and recovery branches are outside it. A selecting process's announcement (`adjOutSelected`) is checked for its selection and, for a local route, for its issued origin record, and by no test of who holds the slot. A direct announcement is an originated write with no authority, so `sourceBound` is false and no authority branch runs for it. Both then reach the end of the function, which reads the slot only when its bytes equal the write's, to withhold the repeat, and otherwise records the write's owner on the slot. A peer-up replay (`adjOutInitial`) is not written when the slot holds a route." | agrees | K-4, A-8 and C-12 rest on it: today nothing keeps the RIB's selected announce off a slot a direct route holds, so the hold-back is new work, and a direct announce and the session-up replay take a populated slot under the authority they already carry. |
| `docs/architecture/update-building.md` | Facts | same page; row added by this spec on 2026-12-04 | "The reactor answers no ROUTE-REFRESH by itself, and it writes a BoRR or an EoRR only when a process asks for one. `Session.handleRouteRefresh` screens and counts a received ROUTE-REFRESH and returns. `bgp-rib` answers a normal request from the refresh event: for an ordinary destination it asks its selection worker for a refresh, whose Configured phase re-sends the config-static and direct local rows of the session, and for any other peer it replays its sent history between a BoRR and an EoRR. `clear bgp rib out` is a command of `bgp-rib` that resends in the same two ways. The markers are written by `SelectRefresh` for the selecting process, by `SendBoundRefresh` for a replay bound to a session, and by `sendRouteRefresh` for the sender that asked." | agrees | C-14 rests on it: no part of the engine answers a refresh for a peer `bgp-rib` does not send to, so the reactor's answer is new work. On a peer the RIB owns the existing answer already re-sends the direct rows (A-10), and on a peer with no ordinary owner that keeps `rib from enable`, a converted peer included, the sent-history answer stands (A-1). |
| `docs/architecture/update-building.md` | Facts | same page | "On an established IPv4 unicast neighbor with inbound soft reconfiguration disabled, FRR 10.7.1 sends a normal ROUTE-REFRESH for that family on an inbound soft clear if the neighbor advertised route refresh capability." | agrees | The interop scenario of C-14 rests on it: an inbound soft clear on FRR is what sends Ze the ROUTE-REFRESH the scenario needs. |
| `docs/architecture/update-building.md` | Local Duplicate Evidence in the Shared Adj-RIB-Out | same page | "the refresh withdrew the family instead of restoring it." | departs | The paragraph binds the refresh rail to RFC 2918 Section 4, "shall re-advertise to that peer the Adj-RIB-Out of the <AFI, SAFI>", and records that a bracket missing the routes makes the peer purge them at the EoRR (RFC 7313 Section 4). The reactor's answer (C-14) writes each route as a replay, so the duplicate check does not withhold it, and on a peer with no explicit owner its two sets are the peer's whole Adj-RIB-Out for the family (A-9): there it agrees. That rests on design item 6: neither `bgp-rib` nor `bgp-adj-rib-in`'s automatic replay writes into such a peer's table, and the operator's `request bgp adj-rib-in replay` is refused for it, so a forwarded or replayed write reaches it only from a process A-9's check names. On a peer with `rib from disable` that also has an explicit owner, a route-server client, the routes the owner forwarded are in that Adj-RIB-Out and are not re-advertised by the reactor, so with Enhanced Route Refresh the peer may purge them at the EoRR. That is left out by Thomas's ruling, not by the duplicate check: such a peer gets ExaBGP's answer with no rule of its own (C-14, R-6). The default configuration path, where no peer carries `rib from disable`, is unchanged, and since 2026-12-05 that includes every migrated config: the departure needs an operator to write `rib from disable` on a route-server client. It is recorded as a departure for that configuration (item 13 of "Documents departed from"); the paragraph gains a sentence in phase 2 naming it. |
| `docs/architecture/bgp/replay-cursor.md` | What it buys | in Required Reading; the design departs from it | "Peer-up replay is a different authority, not an absent-owner exception to that" | departs | The paragraph says a peer-up replay carries the new session's `initial-replay` token, that the writer requires that token while the initial End-of-RIB is owed, and that a stored local path "can populate an empty slot but cannot displace an advertisement already accepted on that session". The reactor's replay of its direct record is written in that window, in the session's initial routing update, without the token, and takes a slot the peer's configured route or the RIB's selection already filled: it carries the authority its first announce carried, a direct write (design item 4, C-12). Every plugin's peer-up replay keeps the paragraph as written. It is the departure of the parallel sentence of `update-building.md`, "Local Duplicate Evidence in the Shared Adj-RIB-Out", and is decided by the authority that "Documents departed from" names with C-12; the paragraph is rewritten in phase 2 to say which replays it binds. The paragraph before it, "A ROUTE-REFRESH includes them, subject to the current outbound policy", stands: the reactor's answer for a peer with `rib from disable` includes the peer's configured routes under its current export policy, and phase 2 adds a sentence naming the reactor as the answerer for such a peer (C-14). |
| `docs/architecture/bgp/replay-cursor.md` | What it buys | same page | "carries the stored sent receipt and no replay marker. The final writer still" | agrees | The paragraph gives the condition-flip rebuild of a direct row, `request bgp rib refeed-local`, its rule: a same-session write that carries the stored sent receipt and no replay marker, admitted only while the path record holds that receipt, the owner kept and the revision set to the rebuild's own receipt. For a peer with `rib from disable` the reactor's re-advertisement pass rebuilds the direct rows itself (the Existing Mechanisms row on the pass), under the same rule. The direct record keeps no sent receipt (Facts row of `process-protocol.md`), so the rebuild carries the receipt the slot holds for the direct route, read where "The receipt the reactor's own writes carry" states, the place the reactor's refresh answer reads it too. The RIB's half of the paragraph, applying the rebuild's sent feedback to its row, has no row to apply for such a peer, which `bgp-rib` sends nothing. Phase 2 adds a sentence naming the reactor's rebuild beside `refeed-local`. |
| `docs/architecture/plugin/rib-storage-design.md` | Bounded selected output | same page as its Design decisions row below | "Non-selected recipients retain their legacy SENT replay and marker order under" | departs | The page says a recipient outside the selection keeps `bgp-rib`'s sent-history refresh and its markers. A peer with `rib from disable` is such a recipient and is sent nothing by the RIB, so it loses that replay, and the reactor answers its refresh and writes its markers (C-14). A recipient outside the selection that keeps `rib from enable` keeps the replay as the page states it. A converted peer of a migrated config is such a recipient and keeps `rib from enable`: it keeps the sent-history refresh as the page states it (A-1), and at a reconnect its direct rows are re-sent by the reactor in place of that history, which is the session-up half of item 11 of "Documents departed from". The half that takes the replay away needs an operator to write `rib from disable`. It is decided by the authority that "Documents departed from" names with C-14; the sentence is rewritten in phase 2. |
| `docs/architecture/plugin/rib-storage-design.md` | Bounded selected output | same page; added on 2026-12-05 after the tenth design judge | "current selection on reconnect. With no ordinary owner, existing RS/RR claims" | departs | The paragraph says that, for a peer with no ordinary owner, the replay claims of `bgp-rs` and `bgp-rr` and the per-peer unheld-role fallback (`replayDrivenElsewhere`) still decide `bgp-adj-rib-in`'s automatic replay. A peer with `rib from disable` has no ordinary owner, and for it they no longer decide: the learned-replay fact stands the replay down whatever the claims and the unheld roles say, stored routes and FlowSpec rules alike, and the plugin still reports the session ready (design item 6, AC-22). A claimant's own replay and forwards toward a client it holds are not this plugin's automatic replay and are unchanged (design item 2). Every peer without `rib from disable`, which since 2026-12-05 is every peer of a migrated config, keeps the paragraph as written. A converted peer has no ordinary owner, so the paragraph governs it: on a config where an operator loads `bgp-adj-rib-in`, its claims and its fallback decide the replay toward a converted peer (K-5). So does the explicit replay the paragraph's last sentence names, except the operator's `request bgp adj-rib-in replay`, which refuses such a peer as its target. That `rib from disable` covers `bgp-adj-rib-in`'s stored routes is the main session's reading of Thomas's words "You just decide if something goes to the rib or from the rib" (voice-transcribed): a store of learned routes is a RIB too, so the line means the peer receives nothing from either. The main session decided it on that reading (C-16); the paragraph is rewritten in phase 2 (item 16 of "Documents departed from"). |
| `docs/architecture/plugin/rib-storage-design.md` | Adj-RIB-In route keys | same page; added on 2026-12-05 for design item 9 | "`bgp-adj-rib-in` stores one entry per received route" | departs | The section says the store keeps an entry for every route a peer sends, with no exception, and `docs/guide/rpki.md`, "Validation Flow", step 3, says the same to the operator (the next row). Design item 9 makes an exception: the store takes no route from a peer whose current session carries the fact that its routes stay out of the RIB (`rib to disable`), and ignores a validation decision that names such a peer (AC-26). The main session decided it on 2026-12-05 (C-16, second question), on Thomas's words "You just decide if something goes to the rib or from the rib" (voice-transcribed): a store of learned routes is a RIB too. The section and the guide's step are rewritten in phase 2 (item 19 of "Documents departed from"). |
| `docs/guide/rpki.md` | Validation Flow | added beyond the derivation on 2026-12-05, after the judge that refused digest 2f9d01186140: the operator's page of `bgp-rpki`, which loads `bgp-adj-rib-in`, and item 19 departs from its step 3 | "3. The adj-rib-in plugin stores the route as "pending"" | departs | Step 3 tells the operator that every route a peer sends is stored as pending before the rpki plugin validates it. Design item 9 makes an exception: a peer whose current session carries `rib to disable` has nothing stored and nothing held pending behind the validation gate, its updates still reach the plugins, and a validation decision that names it is ignored (AC-26). The main session decided it on 2026-12-05 (C-16, second question), on the reading the row above states. The step is rewritten in phase 2 to name the exception (item 19 of "Documents departed from"). |
| `docs/architecture/rib-transition.md` | Ordinary selected-route advertisement | the `// Design:` page of `internal/component/bgp/plugins/rib/rib_dissemination.go`; added on 2026-12-05 after the judge that refused digest 4592e034b913 | "Attach one `bgp-rib` process to the source and destination peers with the" | agrees | The section has ordinary selected-route advertisement need one `bgp-rib` process attached to the source peers as well as to the destination, and its anchor, `ResolveDisseminationOwner`, enforces both halves: the destination grants on the peer itself (`disseminationDestination`), and the declaration's whole `SourceReceive` set, `update-received` and `state` for `bgp-rib`, granted by at least one peer of the graph (`disseminationSource`). The design relies on the source half and changes neither half of that resolver: `rib to disable` on every converted peer cuts the RIB's reception of received updates on each (design item 3), so a migrated config attaches `bgp-rib` to no source peer and no converted peer has an ordinary owner (K-2). The section does not say what happens to a config that attaches the process to a destination and to no source. The code refuses it in the validator that runs before the resolver, and the design adds one stated opt-out there, a node's `rib to disable` (design item 7, AC-24). The next row cites the page's fact for the requirement and for that refusal. |
| `docs/architecture/rib-transition.md` | Facts | same page; added on 2026-12-05 | "A process is a peer's ordinary selected-output owner only when that peer grants it the destination set of its dissemination declaration and at least one node of the delivery graph, which may be the destination itself, grants it the declaration's whole source set. For `bgp-rib` the source set is the peer's received updates and its state. Only the nodes the graph was built from are walked as sources. For BGP the reactor's load and reload build the graph from the configured peers and one node per dynamic group's template, so a template that grants the source set is a source before its group has a member, and the live graph the reactor publishes holds its own peers and no template. A bus endpoint that produces routes and a redistributed protocol are not nodes, so neither makes a process an owner. A validator runs before the resolution, in the configuration check, in the reactor's load and reload and at a process start. It refuses a node that grants a process the whole destination set while no node of the graph grants it the source set, and nothing excuses that refusal. A configuration in which a peer keeps the destination grants of `bgp-rib` and no node sends its received updates to `bgp-rib` is therefore refused, and reaches no resolution that would answer no owner." | agrees | The design rests on this fact and changes the validator it describes. Every converted peer says `rib to disable` and keeps the RIB's destination grants, so a migrated config has no node that sends its received updates to the RIB, and as the fact stands it is refused at load. Design item 7 has the validator pass over a node that says `rib to disable`: the config then loads, and no converted peer has an ordinary owner (K-2, design item 1, AC-24). The two halves of the resolution are unchanged. What makes the RIB their owner is a node that sends it its received updates, a peer or a dynamic group's template, and nothing else: a producer that keeps `rib to enable` and a redistributed route are no source, and they reach a converted peer on the direct rail by the existing partition (`offerOriginBatch`). The spec therefore says "a peer that sends to the RIB" wherever it states what the code needs, and the decision row of `exabgp-bridge.md` says the same since 2026-12-05: "once a peer, or a dynamic group's template, sends its received routes to the RIB". Design item 8 changes one thing the fact records: the graph the reactor publishes gains the template nodes, as sources. |
| `docs/architecture/rib-transition.md` | Facts | same page; added on 2026-12-05 | "A running peer's ordinary owner has two readers, resolved at different times and against different graphs. The choice of rail for a local-origin batch reads the owner in the peer's settings, which is resolved when the configuration is loaded and at each reload, against the configured peers and one node per dynamic group's template, and by nothing on the path that creates a peer at run time. The state facts sent to plugins, `ordinary-replay-owned` among them, read the owner snapshot that the peer resolves again against the live delivery graph each time its forwarding facts are rebuilt, which a new session does. The live graph holds the reactor's own peers and no template, and a peer created at run time joins it at once. The two readers can therefore disagree for a running peer in two cases: after a creation that gives a process its first source peer, where the live graph has a source the settings did not have, and while a dynamic group's template is a process's only source and no peer of the live graph grants the source set, where the settings have a source the live graph does not have." | agrees | The fact stands as what the code does today, and the design closes both disagreements it records (design item 8, AC-25). The 18 cases meet neither: under C-9 a peer a script creates carries its creator's `rib to disable` and is no source, so api-v6-vocabulary keeps reaching its converted peer by the existing partition while the created peer exists, and runs on neither design item 1 nor item 7 of "Documents departed from" (K-2). The first disagreement is met when an operator creates, by command, a peer that feeds the RIB on a config that had no source: today a converted peer whose session comes up while that peer exists is told it has an ordinary owner, and from then the RIB and the choice of rail disagree about it. Design item 8 has every copy of the owner resolved over one set of nodes, the running peers and one node per template, resolves the settings owners again at a creation, and re-establishes a running peer whose owner changes. The second is met when an operator adds a dynamic group whose template feeds the RIB: today the settings name the RIB as each converted peer's owner from the load, which is the case of design item 1 (AC-23), while the state facts say no owner until a peer of the live graph grants the source set. With the template nodes in the published graph, both readers name the RIB from the load. |
| `docs/architecture/rib-transition.md` | Facts | same page; added on 2026-12-05 | "`bgp-rib` records a sent row for each route of an UPDATE sent to a peer whose sent event carries no replay marker. The row is kept per peer, carries the session of that write, and stays across a session end. A sent event that carries the replay marker and is no policy transition changes no row, so a route sent again as a replay keeps the session of the write that recorded it. The refresh of a peer with no ordinary owner collects the rows of the family with no test of the session that wrote them, leaves out the rows its own replay checks refuse, and offers each of the others to the engine, which decides whether it is written. The Configured phase of an ordinary destination's refresh takes only the config-static and direct local rows whose session is the current one." | agrees | The design relies on both refresh readers as they stand. A converted peer of a migrated config has no ordinary owner, so its refresh after a reconnect offers its script's rows again whether or not the reactor's replay at session up recorded them again: the row of the first announce is still held (A-1). What the engine does with the offer of a row whose script lost the route while the session was down was not read (open point 1 of "Owed before `design`"). Once the RIB owns the peer, the Configured phase finds a direct row only when its session is the current one, so the design has the reactor's replay at session up written as a direct announce whose sent event carries no replay marker, which records the row again with the new session (design item 4, A-10). |
| `docs/architecture/rib-transition.md` | Facts | same page; added on 2026-12-05 with design item 8 | "A reload resolves the ordinary owner of the peers its candidate configuration declares over those peers and one node per dynamic group's template, and over no peer created at run time that the configuration does not declare. Such a created peer stays running, kept by the reactor's record of created peers. Each running peer enters the reload's comparison with the owner its live snapshot holds, which was resolved against the live delivery graph, while its candidate carries the owner resolved over the candidate's node set." | agrees | Design item 8 rests on it: no reload brings the two copies of a running peer's owner together while a created peer is the only source, so the item makes every resolution walk one node set, the created peers a reload keeps included (point 10.3 of "Owed before `design`"). |
| `docs/architecture/rib-transition.md` | Facts | same page; added on 2026-12-05 with design item 8 | "The configuration check builds the delivery graph it judges from the configured peers and one node per dynamic group, each such node at the group's path `/bgp/group/<name>` and carrying the group's own `bus` block. The graph of the configuration check therefore holds the templates, as the reactor's load and reload do." | agrees | Design item 8's node set takes the templates from the graph the check already builds, and a central entry on `/bgp/group/<name>` reaches the template by its own path (point 10.5 of "Owed before `design`"). |
| `docs/architecture/rib-transition.md` | Facts | same page; added on 2026-12-05 for point 10.1 of "Owed before `design`" | "The reactor writes a peer's configured routes and its default-originate routes with the replay kind `ReplayNone`, which marks an ordinary announcement and not a replay: at session up, on a reconcile of the configured route list, on a family's readvertisement and for a queued withdrawal." | agrees | A-10 and design item 4 rest on it: a configured route the reactor writes is an ordinary announcement, so `bgp-rib` records its sent row with the current session, and the reactor's replay of its direct record at session up is written the same way. The path from the kind to the event's marker, which the row names as not read, stays owed with A-10. |
| `docs/architecture/api/architecture.md` | Design decisions | the `// Design:` page of `internal/component/plugin/server/dissemination.go` | "A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds to them. Present and empty means nobody" | departs | C-8 option (a) with C-4 option (b): the grant puts a created peer among the send targets of the participant that created it, and of each endpoint the creation named, beside a written list. The row forbids an add or remove form and merging a member's list into its group's, and the grant is neither: no config line adds a destination, and an endpoint is granted only by being named when the peer is created, by the participant creating it. It is recorded as a departure because the grant puts a destination beside a written list, and it is decided by the main session with C-4 and C-8: ExaBGP compatibility is agreed. |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "Everything on the bus is a participant named by its configuration path." | agrees | The creator of a peer is recorded as the bus participant whose command created it, and a process states its exit disposition for itself alone. |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "A `receive > from` list limits who may address a participant." | agrees | The creator grant adds no receive side. |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "A send and a receive allow-list of message names" | agrees | The grant covers the target alone; the message kinds stay the endpoint's `send > allow`. |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "compile into one filter per participant" | agrees | The created peer is added in the compiled delivery graph that both gates read; no second filter exists. |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "The bus does not arbitrate between participants" | agrees | The bus picks no winner: two scripts that announce one prefix to one peer are arbitrated by the engine's per-participant ownership, as today, and a direct route against the RIB's route on one peer by the engine's final writer (invariant 1, AC-16). |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "One display shows every registered default beside what the operator wrote" | agrees | The display shows the granted peer and the peer creation that produced it (the creator grant's last sentence), and each participant's effective `rib` lines with their `enable` defaults. |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "it keeps the line intact and places an inline `# implied: ...` comment on the same line" | agrees | The `rib` lines are written by the migration or the operator; their defaults appear under `\| implied` as any other registered default, and no written line gains an implied member. |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "Keep allowing plaintext gNMI on loopback" | agrees | No listener is touched. |
| `docs/architecture/api/architecture.md` | Design decisions | same page; added by this spec on 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer." | agrees | This design is its implementation: the `rib` block on the endpoint and central participant lists, both directions `enable` by default and written separately, and nothing in the `bgp` block or in the `bus` block augmented onto a BGP node. That the config refuses a `rib` block written on a BGP node, where it could have ignored it, is decided by the main session on his words "That option should not exist on the peer" (C-13); the refusal carries a fix line that points to the `bus { participant <path> { rib { ... } } }` form. |
| `docs/architecture/api/architecture.md` | Feature Requirements (Replacing Derived Bindings) | same page | "`bgp-rib` receives `bgp:update` and `bgp:state` from the peer" | departs | The table requires this of every peer once a FlowSpec family or an explicit `aigp` is configured, and `checkFlowSpecRequirements` asks it of every BGP peer as soon as one peer has a FlowSpec family. The answer to C-10 narrows the FlowSpec requirement to the peers whose received routes enter the RIB: a peer with `rib to disable` owes the RIB neither message for FlowSpec (design item 3, AC-17). Without it the migrated api-flow and api-broken-flow configs are refused at commit, and AC-1 and AC-5 cannot be met. The explicit `aigp` and redistribution requirements are not narrowed. It is decided by the authority that "Documents departed from" names with C-10; the table row is rewritten in phase 2. |
| `docs/architecture/api/architecture.md` | Facts | same page; added on 2026-12-05 with the decision of C-9 | "When the delivery graph is compiled, a participant takes the central `bus { participant <path> }` entry written on its own path, else the entry on the first of its secondary paths that has one, such as `/bgp/ip/<address>` for a BGP peer. Where the compilation applies a parent's entry, the participant takes as its parent's block the entry on its parent's path, else the entry on the nearest ancestor of its own path. A member of a dynamic group, whose path is `/bgp/group/<name>/peer/<peer>`, therefore takes the entry on the group's path `/bgp/group/<name>`, which is the path of the group's template." | agrees | "The `rib` lines of a peer created at run time" rests on it: an entry on a covering path reaches a peer created after the load, and a dynamic group's template and its members take one entry on the group's path. |
| `docs/architecture/api/architecture.md` | Facts | same page; added on 2026-12-05 with the decision of C-9 | "The bus validation keeps a central `bus { participant <path> }` entry only on a path it resolves when the configuration is checked. A `/bgp/ip/<address>` path resolves to the configured peers with that address, else, marked dormant, to the path `/bgp/group/<name>` of each dynamic group whose range holds the address, and is refused when neither holds it. Any other path resolves to the configured participants it covers on a segment boundary, and is refused when it covers none. A peer that `create bgp peer` builds is named `peer-` and its address with each colon written as a hyphen, and joins the configuration as a standalone peer under that name, so an entry on its own path names no configured participant when the configuration is checked." | agrees | The table of central entries in "The `rib` lines of a peer created at run time" rests on it: no central rule a migrated config can write covers a created peer alone, so a created peer with no rule on its path inherits its creator's lines (C-9). |
| `docs/architecture/hub-architecture.md` | What the daemon does at start | the `// Design:` page of `internal/component/plugin/server/reload_declarations.go`; added beyond the decision rows because C-6 relies on it | "A reload that leaves those declarations as they were is not affected." | departs | The row names six declaration fields of an external plugin whose change refuses a reload, and says a reload that leaves them as they were is not affected. C-6 adds one value the same check compares, the `rib to` of an endpoint the daemon runs: a reload that changes it is refused whole and names the restart of ze, as a changed `on-exit` is, although the six fields are as they were. An endpoint's `rib from` and every other bus rule still reload live, no endpoint is started or stopped by a reload, and the declarations, the published modules and every other plugin are unchanged. Decided by the main session (C-6): the refusal reuses the mechanism that exists, where starting one endpoint again at a reload would be a new one. The row gains the value in phase 2 (item 17 of "Documents departed from"). |
| `docs/architecture/api/architecture.md` | Groups and Dynamic Peers | the `// Design:` page of `internal/component/plugin/server/dissemination.go`; added on 2026-12-05 with the decision of C-9 | "Three cases and one rule:" | departs | The section gives three cases of where a peer's `bus` lines come from: a member that states no line, a member that writes one, and a peer a dynamic group creates. C-9 adds a fourth that the section does not hold, with one item that follows a rule of its own: a peer created by command takes the `rib` lines of the bus rule its path matches and, when none matches, those of the participant that created it, where every other item of such a peer comes from registration and the central entries. The three cases stand as written, and the design relies on the third for a dynamic group: a central entry on the group's path reaches the template by its own path and each member as its parent's block (`applyCentralOverrideToInput`). Decided by the main session (C-9): ExaBGP compatibility is agreed, and no central entry a migrated config can write covers a created peer without covering every hand-written peer too. The section gains the case in phase 4 (item 18 of "Documents departed from"). |
| `docs/architecture/config/system-update.md` | Design decisions | the `// Design:` page of `internal/component/config/system/backend.go`, reached through `internal/component/config` | "A Ze release is named by calendar version with a two-digit year" | agrees | No release name, update backend or version string is touched: the change in this directory is the bus validation alone. |
| `docs/architecture/appliance/self-update.md` | Design decisions | the `// Design:` page of `internal/component/config/system/selfupdate.go`, reached through `internal/component/config` | "The automatic update is for Linux only. The appliance is immutable infrastructure." | agrees | No update path is touched. |
| `docs/architecture/core-design.md` | Design decisions | the `// Design:` page of `internal/component/bgp/reactor/peer.go` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Bears on C-6 and design item 8. A change of a peer's `rib` lines changes its effective owner or its RIB reception, and `api/architecture.md` already sends a changed effective owner through the session-restart decision; C-6, decided on 2026-12-05, re-establishes that neighbour alone, which is this row applied. A `to` flip that gives the config its first peer that sends to the RIB, or takes away its last, changes the effective owner of every peer the RIB can own; each of those neighbours' definitions then requires re-establishment, so none of them is an unrelated neighbour. Design item 8 applies the same rule when `create bgp peer` creates a peer, or a created peer is removed, at run time: a running peer whose owner the change moves is re-established, and every peer whose owner is unchanged keeps its session. The row's words govern an accepted commit and forbid restarting an unrelated established neighbour; a creation is no commit, and the row forbids nothing outside one, so item 8 extends the row's rule to a second trigger and restarts only the neighbours whose effective definition changed. It departs from nothing in the row. No unrelated neighbour restarts. |
| `docs/architecture/core-design.md` | Design decisions | same page | "preserves the originator-chosen next hop on locally originated routes" | agrees | A migrated peer's script routes stay locally originated on the direct rail, so the trailing `next-hop:auto` leaves their next hop as the script wrote it. |
| `docs/architecture/core-design.md` | Design decisions | same page | "The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot" | agrees | `bgp-rib` stays declared on a migrated config. `rib from disable` removes its role as a peer's selecting owner, never the plugin. The feature requirement check that can refuse a `rib to` line is BGP's own validator, and this row names BGP among the services that hold the boot; the design adds no start-time exclusion that would drop or prune BGP's configuration. A `rib` block on a BGP node is refused by the parse, before any service is judged. |
| `docs/architecture/core-design.md` | Design decisions | same page | "reaches the peers without the reactor lock `r.mu`" | agrees | The creator is added to the record of a created peer, and nothing is added to the subscriber's path; a site that adds a peer still replaces the published list under the same hold. |
| `docs/architecture/core-design.md` | Design decisions | same page | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | The `rib` block sits on the bus, not in the peer definition, and has defaults, so it cannot make a peer definition incomplete. |
| `docs/architecture/core-design.md` | Design decisions | same page | "Ze always starts." | agrees | The design does refuse some configs, so the row is answered leg by leg. The refusals are two, and both travel paths that exist: `rib to disable` on a peer that redistribution of BGP or an explicit `aigp` still needs in the RIB, refused by the feature requirement check that this page says runs at validate, commit, reload and start (the row on "Redistribution Bus Requirements" below; design item 3, AC-17); and a `rib` block written on a BGP node, which the schema does not hold there, refused by the parse as any name no schema defines (invariant 4, AC-19). At commit and at reload both refuse the whole config, which is what this row requires of a reload. At start this row governs neither. The feature requirement check is BGP's own registered validator (`validateBGPBusRequirements`), and the row of 2026-11-29 limits this row to the additional services and names BGP among the essential services that hold the boot. The refusal of a `rib` block on a BGP node is the full parse refusing a name no schema defines, which `hub-architecture.md`, "What the daemon does at start", says ends the start with exit 1 today: that is the parse's behavior for any such name, and the design does not add it. The design adds no service block, no approximation and no new start-time path. A migrated config meets neither refusal: the migration writes the `rib` block under the top-level `bus` alone, and under the answer to C-10 a FlowSpec peer with `rib to disable` no longer fails the requirement. What a failed feature requirement check does at `ze start` today (management plane only, or exit) was not read; the caller of `config.ValidateBusConfig` on the start path settles it, and this design does not change it. |
| `docs/architecture/core-design.md` | Redistribution Bus Requirements (Replacing Derived Bindings) | same page; added beyond the decision rows because design item 3 and the row above rely on it | "against the compiled bus filters at validate, commit, reload, and start:" | agrees | The design adds no checking point: a peer's `rib to` is read by the same check at the same four points. The section's rule that `import bgp` requires the RIB to receive from every peer is kept, so `rib to disable` on a peer of a config that redistributes BGP is refused, naming the feature (AC-17). Only the FlowSpec requirement is narrowed, and that one is stated on `api/architecture.md`, "Feature Requirements", where it departs. |
| `docs/architecture/core-design.md` | Design decisions | same page | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | The `rib` lines say which process decides a peer's output and add no next-hop setting. |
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
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/bgp/plugins/cmd/peer/create.go` | "The pipe wins: a command path names the subject and stops" | agrees | `create bgp peer` gains no `rib` word: a created peer takes its `rib` lines from the bus rule its path matches and, when none matches, from the participant whose command created it (C-9). Neither is a word of the command path. Under C-4 option (b) it gains one creation argument, the bus endpoints granted the new peer, which sits with its other creation keywords and describes the peer being created. No scope, presentation or format word joins a command path, and `clear bgp rib out` keeps its path and its arguments (C-14). |
| `docs/architecture/api/commands.md` | Design decisions | same page | "A pipe operation works on the answer of the command before it." | agrees | No pipe operation is added or changed. |
| `docs/architecture/api/commands.md` | Design decisions | same page | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | No restart marker is read or written. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/core/ipc/yang/ze-plugin-engine.yang` | "we should use/store the hash of the yang we pre-compiled" | agrees | The `rib` block and the operation are YANG source; the pre-compiled schema is regenerated with them and its hash check is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same page | "A fresh download generates the built-in YANG cache on its first build." | agrees | No generated YANG file is added to Git. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same page | "The interactive CLI and config editor follow shell key conventions" | agrees | No key handling is touched. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to `internal/component/plugin/yang/ze-plugin-conf.yang` | "the hierarchical printer drops the braces where a block holds one statement with nothing beneath it" | agrees | The row was rewritten on 2026-12-04 by another spec: the short form is now a screen display only, and every saved or file form prints the full block. The `rib` block holds two leaves, so it keeps its braces on a screen too, and what `ze exabgp migrate` writes is a file, printed in the full block form by the same serializer. The printer needs no new form. |
| `docs/architecture/config/syntax.md` | Design decisions | same page | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | The design adds no grouped list. |
| `docs/architecture/config/syntax.md` | Design decisions | same page; the row is of 2026-12-05, written by another spec, and its verdict was added after the judge that refused digest ac46c1009f60 | "A validation hint whose line is the line that opens a context" | agrees | The row rules where the editor draws a hint whose line opens a context: not in the view under that context's path. The design adds no hint of its own and no rule for drawing one. Its refusals are raised where refusals are raised today: a `rib` block written on a BGP node (AC-19) by the parse, which finds a name the schema does not hold there and refuses it with the fix line C-13 registers for that name; the feature refusals of design item 3 by the bus requirements check (`validateBGPBusRequirements`). The refused `rib {` line itself opens a context, but one the schema does not hold there, so no view under its path exists for the row to govern; the design changes nothing in how the editor draws a hint on that line in the views that hold it. A feature refusal that names a line that opens a context is shown as the row rules for every such hint. |
| `docs/architecture/config/syntax.md` | Design decisions | same page; the row is of 2026-12-05, written by another spec, and its verdict was added that day | "A deactivated list entry never shares its key with another entry of the same list." | agrees | The row forbids two entries of one list under one key when one is deactivated, and has every door refuse the command that would create the pair. The design adds one block to the entries of two lists that exist, the `endpoint` and `participant` lists of the bus, and no list, key or deactivated form of its own; each entry the migration writes has a key of its own, an endpoint name or a peer path. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | the `// Design:` page of `internal/component/plugin/server/grammar_audit_test.go` | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`." | agrees | The `rib` block sits under the existing `bus` entries; no top-level block is added. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | same page | "BGP family selection uses `show bgp family <afi> <safi>`." | agrees | No operational command path is added. |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `internal/component/bgp/reactor/recovery_owed.go` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | No fixture and no comparison rule changes: the 18 cases and the `old-4.2` cases run as they stand. |
| `docs/architecture/testing/interop.md` | Design decisions | same page | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No interop suite or capability is added. |
| `docs/architecture/testing/interop.md` | Design decisions | same page | "Repair the scoped VPN helper startup race in spec #4." | agrees | That repair and its fixture are not touched. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | anchored to `internal/component/bgp/reactor/adj_rib_out.go` | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | No refusal class is added, and the direct rail records its refusals as today. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to `internal/component/bgp/reactor/link_scope.go` | "The unit of an interface or neighbor change re-advertisement is the candidate family toward the peer whose answer changed" | agrees | One step of the re-advertisement pass changes its source for a peer with `rib from disable`: its direct rows are rebuilt from the reactor's direct record, where `runRefeedLocalIfAvailable` asks `bgp-rib` for them today (the Existing Mechanisms row on the pass, C-14). The unit stays the whole candidate family: every direct row of the family is rebuilt, beside its configured and default-originate routes, no per-route rail is added and no peer or family that is not a candidate sends anything. C-15's per-prefix mode of `refresh-selected` is not a re-advertisement after an interface or neighbor change: the reactor sends it only when a direct withdrawal hands a displaced prefix back to the RIB, and the condition-flip pass keeps sending the command without the argument, for the whole family, so the row still agrees. |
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

### The `rib` block on the bus

Route distribution that is not normal BGP distribution is controlled on the
bus only (C-2, decision rows of `exabgp-bridge.md` and `api/architecture.md`).
Each participant's `bus { endpoint <name> }` or `bus { participant <path> }`
entry may carry one `rib` block. The `bgp` block gains nothing, and the block
is not added to the `participant-bus` grouping, which the bus module also
augments onto `bgp > peer` and `bgp > group`.

| Field | Type | Description |
|-------|------|-------------|
| `rib > to` | enumeration `enable`, `disable`; default `enable` | Whether what this participant sends enters the RIB |
| `rib > from` | enumeration `enable`, `disable`; default `enable` | Whether the RIB sends this participant anything |

Each direction is written and read on its own: neither implies the other.
"The RIB" is the process that holds the declared ordinary dissemination role
for the peer (`DisseminationDecl`), so no engine or config code names a
plugin. For `from disable`, and only for it, the line also reaches a store
of learned routes that replays them at session up, `bgp-adj-rib-in` today,
through a fact the engine states and the store reads, the engine naming
neither (design item 6). `to disable` reaches such a store the same way:
the store takes nothing from a peer that says it (design item 9). Both
follow the main session's reading that a store of learned routes is a RIB
too (C-16). Every answer in the design text below was decided by
2026-12-05, and the table "Decisions of 2026-12-05" records each with its
reason.

| Participant | Line | Effect |
|-------------|------|--------|
| A producer (a script endpoint, any plugin that sends routes) | `to disable` | Its route commands go to each target peer on the direct rail, exactly as written: no origin intake, no election, withdrawal attributes and the batch's grouping kept |
| A producer | `from disable` | It receives no message whose sender is the RIB |
| A BGP peer, named by its path in `bus { participant <path> }` | `to disable` | The routes the peer sends do not enter the RIB. They still reach every participant subscribed to the peer's updates, a script included |
| A BGP peer | `from disable` | The RIB sends the peer nothing: every resolution of the peer's ordinary owner answers none, the engine's state facts mark it as no selected destination and carry the learned-replay fact, and the RIB starts no selection worker for it. `bgp-adj-rib-in`'s store of learned routes is a RIB too, so it sends the peer nothing either (design item 6, K-5) |

What follows, each through a mechanism that exists or a named extension:

1. `offerOriginBatch` keeps every peer on the direct rail for a sender whose
   compiled filter says `to disable`, and, as today, for every sender toward
   a peer with no ordinary owner. A migrated script reaches a converted peer
   by the second, on the partition as it stands: every converted peer says
   `to disable`, so no node of a migrated config sends to the RIB, and the
   owner resolution, which needs one such node, answers none for each of
   them (K-2). That answer needs one change ahead of it: the validator that
   runs before the resolution refuses such a config today, and design
   item 7 has it pass over a node that says `rib to disable`. The first is
   new work, and a migrated config needs it once a peer
   feeds the RIB: the RIB is then the owner of every converted peer, and
   today's partition, which reads the peer's configured owner alone, would
   offer the script's route to origin intake. The 18 cases do not exercise
   the first, so they cannot tell it broken from working: AC-23 does.
2. A process that claims the role explicitly, such as a route server, keeps
   its role and its forwards: `from disable` removes the ordinary owner only.
   The route refresh of its client is answered by the reactor, as for every
   peer with `from disable` (C-14, Thomas's ruling).
3. `rib to disable` on a peer removes the RIB's reception of that peer's
   updates (`bgp:update`, direction received). The peer's state still
   reaches the RIB. The existing feature requirement check
   (`validateBGPBusRequirements`) reads the line beside the reception grant,
   feature by feature:

   | Feature | With `rib to disable` on a peer | Why |
   |---------|----------------------------------|-----|
   | FlowSpec (answer to C-10) | Accepted. The requirement that the RIB receive `bgp:update` and `bgp:state` covers only the peers whose received routes enter the RIB; the in-daemon requirements of the same check are unchanged | A peer whose routes stay out of the RIB has nothing there to authorize or validate, and the other peers are validated against what the RIB holds, which rightly leaves it out. Today `checkFlowSpecRequirements` asks it of every BGP peer as soon as one peer has a FlowSpec family, which would refuse the migrated api-flow and api-broken-flow configs |
   | Redistribution that imports BGP | Refused at commit, naming the feature, the peer and the line | The rule says the RIB receives from every peer, and the line cuts one. Not narrowed by this spec |
   | Explicit `aigp` | Refused at commit, the same way | The selection it asks for reads the RIB. Not narrowed by this spec |

   A refusal names the feature, the peer and the `rib to` line to remove.
   ExaBGP has no redistribution, so a migrated config cannot meet the first
   refusal. It cannot meet the second either: the migration never writes an
   `aigp` setting. The header of `migrate_unimplemented.go` says the `aigp`
   capability keyword reaches a warning that names the peer and is never
   translated, and no other file of the migration names `aigp`.
4. **Consequence 2 of C-2: the direct rail replays its record.** ExaBGP sends
   a new session every route its outgoing table holds (Facts rows of
   `exabgp-bridge.md`). `directOriginTable` already holds, per peer and per
   participant, every direct route still standing, and keeps it across a
   session end; nothing reads it at session up today (Facts row of
   `process-protocol.md`). At session up the reactor sends the routes the
   record holds for that peer. For a peer with `rib from disable` it also
   answers a route refresh from the same record and the peer's configured
   routes, its default-originate routes included ("A route refresh on a
   peer the RIB does not feed", C-14). A route
   its script withdrew, or lost at exit without `keep`, has left the record,
   so it is not sent again (A-7 is answered by construction). `bgp-rib`'s
   peer-up replay no longer re-sends a direct route, and `bgp-rib` sends a
   peer with `from disable` nothing. A converted peer of a migrated config
   has no ordinary owner, so today `bgp-rib`'s sent history brings its
   script's routes back at a reconnect; the reactor's replay takes that
   over, for every peer. A converted peer cannot do without it once a peer
   feeds the RIB: it is then an ordinary destination, whose session-up
   replay is the RIB's current selection, and that selection holds no
   direct route (K-3).

   Where and under which authority the replay is written (C-12, decided
   on 2026-12-05):

   | Question | Answer |
   |----------|--------|
   | Who writes it | The reactor, as one phase of the session's own initial routing update (`sendInitialRoutes`), after the peer's configured routes and before the End-of-RIB. No plugin replays it |
   | Under which authority | The one the route's first announce carried: an originated direct write that names no selecting process and no received source. It is not the initial-replay authority (`adjOutInitial`) that a plugin's peer-up replay carries, and its sent event carries no replay marker: `bgp-rib` then records the row again with the new session, which the Configured phase of an ordinary destination's refresh needs (third Facts row of `rib-transition.md`, A-10) |
   | What that authority does on a populated slot | It takes the slot, as the first announce did. An initial replay would be refused there, which is why the replay is not written as one: the direct record is the engine's own current record of standing routes, not stored history |
   | A route the queue also holds | A direct announce or withdrawal queued in `p.opQueue` while the session was down may carry older attributes than the latest standing state in `directOriginTable`, which byte-identical duplicate suppression (`RFC 4271 Section 9.2`) does not hide. `sendInitialRoutes` therefore drains `p.opQueue` (or drops superseded direct entries) BEFORE replaying `directOriginTable`, and only then writes EOR, so stale queued writes never overwrite newer standing direct routes on the wire |
   | Route refresh | For a peer with `rib from disable`, the same record and the peer's configured routes, default-originate included, each written as a replay, so the duplicate check does not withhold it (`NLRIBatch.Replay`), and carrying its slot's stored sent receipt, so the writer keeps its owner and revision; the section on that refresh states it, and "The receipt the reactor's own writes carry" states where the receipt is read (C-14). For every other peer `bgp-rib`'s refresh stays the one answer: its sent-history refresh for a peer with no ordinary owner, which a converted peer of a migrated config is (A-1), and, for a peer the RIB owns, its selection worker's bracket, whose Configured phase re-sends the direct rows of the session (A-10) |

   This departs from `update-building.md`, "Local Duplicate Evidence in the
   Shared Adj-RIB-Out", which lets a deliberate peer-up replay populate only
   an empty slot, and from `bgp/replay-cursor.md`, "What it buys", which
   gives a peer-up replay the `initial-replay` token and lets a stored local
   path populate only an empty slot. A migrated config meets both whenever a
   script and the peer's config announce one prefix.
5. **Consequence 1 of C-2: a direct route against the RIB's route.** A peer
   the RIB owns takes the RIB's selection and the direct routes of every
   producer with `to disable` that targets it. A converted peer of a
   migrated config is not such a peer, and becomes one once a peer feeds
   the RIB. For one prefix, the
   direct route wins while it stands, and when it is withdrawn the RIB's
   current route for that prefix is sent again in place of a bare
   withdrawal.

   The order of the two writes cannot give this, at a new session or
   between sessions. `sendInitialRoutes` waits for the peer-up notification
   to return so that what a plugin writes from its handler precedes Ze's own
   table, the RIB's selection for an ordinary destination is written by its
   worker at any later time, and the RIB can select the prefix again while
   the direct route stands. Today the branch of `adjOutWrite.allow` that
   admits a selected announce makes no test of who holds the slot, so
   whichever write lands last wins (K-4). The rule is therefore one of
   slot ownership at the final writer (C-12, decided on 2026-12-05):

   | Write that meets the slot of prefix P toward the peer | What the final writer does |
   |-------------------------------------------------------|----------------------------|
   | A direct announce of P, a first one or the session-up replay | It takes the slot whoever held it, as today, and marks the slot as held by a direct route. When the slot held the RIB's selected route, the slot also records that the RIB has a route for P |
   | The RIB's selected announce of P, while the mark stands | Not written, and no sent event is produced. The slot records that the RIB has a route for P. The selecting process is answered that its route is held back by a direct route (`SelectedHeldBack`): a disposition of its own beside written, unchanged and suppressed, because an answer of written would be false and suppressed means policy retired the output; `bgp-rib` keeps `acknowledged[key].possible` true (eligible to re-advertise on hand-back) while marking the prefix not-currently-on-wire |
   | The RIB's selected withdrawal of P, while the mark stands | Not written: the slot is not the selection's. The record that the RIB has a route for P is cleared. `allow` already withholds a selected withdrawal of a slot the selection does not own; whether a direct announce clears the slot's selection today was not read, and the recorder of a direct write (`recordSection`) settles it |
   | A plugin's peer-up replay of P (`adjOutInitial`), while the mark stands | Refused on the populated slot, as today |
   | A direct withdrawal of P when another participant's direct route for P survives | The survivor is re-announced, as today (`withdrawDirectWithOwnership`); the mark stands |
   | A direct withdrawal of P, the last direct route, when the slot records that the RIB has a route for P | The withdrawal is held back, the direct mark is cleared, and the prefix is handed back to the peer's ordinary owner via `request bgp rib refresh-selected` (once writer locks are released), bound to the peer, its owner, the session and the family, restricted to P, with no BoRR/EoRR. Because `recordNLRI` cleared `entry.selection` when the direct announce took the slot, a RIB route withdrawn or denied by export policy while the direct route stood causes `writeSelected` to write nothing and still return `done`; checking only `done` would leak the withdrawn direct route on the wire permanently. The reactor therefore checks whether a replacement selected announce for P actually wrote to the slot during hand-back (comparing the slot revision/owner before and after `refresh-selected`): whenever the hand-back fails OR completes with `done` without writing a replacement route for P, the reactor immediately writes the held-back withdrawal of P (and raises `raiseReadvertiseWarning` when the RPC itself failed) |
   | A direct withdrawal of P, the last direct route, with no such record | As today: the peer's configured route for P is given back (`restoreConfigured`), or the withdrawal is written |
   | A direct withdrawal of P when the RIB's selected route holds the slot and no direct route does | Not written, because writing it would remove the RIB's route from the peer: this is the one withdrawal the rule holds back. The producer is answered with reports of its own, never with a bare done: `route.ErrWithdrawHeldForRIB` among the warnings of the command's answer, whose reason is that the RIB's route holds P on that peer, so the withdrawal would remove it; an Info line naming the peer and P; and a per-peer counter of its own. The reports of a connection that advertised nothing (`route.ErrWithdrawWithheld`, `logWithdrawWithheld`, `withheldCount`) keep that meaning alone (the Existing Mechanisms row on the withheld-withdrawal report). Today it is written and withdraws the RIB's route (Facts row of `update-building.md`). It departs from `update-building.md`, "A Withdrawal Names a Route This Connection Advertised", for this case alone (item 15 of "Documents departed from") |
   | A direct withdrawal of P on a connection that has advertised a route, when the slot is empty | Written, as today: once the connection has advertised anything, every later withdrawal is written whether or not the peer holds the route (`update-building.md`, "A Withdrawal Names a Route This Connection Advertised"). A connection that has advertised nothing withholds it with `route.ErrWithdrawWithheld`, its line and its counter, as today |

   The mark lives on the slot and leaves with the direct withdrawal, with
   the exit cleanup of the route's last holder, and with the session. The
   direct record outlives the session, so a new session is covered from its
   first write: when the RIB's write lands before the direct replay, the
   replay takes the slot and records the RIB's route as displaced, and when
   it lands after, it is held back. The peer may then see the RIB's route
   and next the direct route for P, which is one implicit replacement. A
   peer with no ordinary owner has no selected write to hold back, so the
   rule changes nothing for it: that is a peer with `rib from disable`, and
   every converted peer of a migrated config, where no peer sends to the
   RIB. There a script's withdrawal ends as it does on the direct rail
   today, the peer's configured route given back where its config announces
   the prefix (AC-4). The rule acts on a migrated config once a peer feeds
   the RIB, which makes the RIB the converted peers' owner: that is the
   case the `from enable` line is written for.

   This departs from `process-protocol.md`, "Original local output across
   process and Peer lifetimes", and from `update-building.md`,
   "Selected-route transactions" and, for the one withdrawal the rule holds
   back, "A Withdrawal Names a Route This Connection Advertised" (item 15 of
   "Documents departed from", AC-16).
6. **`rib from disable` reaches both RIBs.** Thomas's words were "You just
   decide if something goes to the rib or from the rib" (voice-transcribed).
   `bgp-adj-rib-in`'s stored routes are a RIB too, so the main session reads
   `from disable` as: the peer receives nothing from either, no selected
   output from `bgp-rib` and no learned-route replay from `bgp-adj-rib-in`.
   The main session decided it on that reading (C-16, item 16 of
   "Documents departed from"). Today the line does not reach
   `bgp-adj-rib-in`: the plugin's automatic peer-up replay stands down only
   for `ordinary-replay-owned`, which the engine sets for a peer with an
   ordinary owner, or for a replay claimant that takes the peer's delivery
   (Facts row of `process-protocol.md`, 2026-12-05). A peer with `rib from
   disable` has neither, so on a config that loads the plugin (`bgp-rpki`,
   which depends on it, `bgp-rr`, which depends on it, or
   `bgp/pre-policy-rib`, which requires it) it is sent every eligible route
   learned from the other peers at session up, and those routes then
   sit in its Adj-RIB-Out outside the reactor's two sets, where a refresh
   under Enhanced Route Refresh purges them at the EoRR.

   A migrated config writes no `rib from disable`, so the fact is never
   stated for a converted peer. That does not spare a converted peer the
   replay. It has no ordinary owner, so `ordinary-replay-owned` is not set
   for it, and on a migrated config to which an operator adds a plugin that
   loads `bgp-adj-rib-in`, with no claimant holding the peer, it is sent at
   session up every eligible route the other converted peers sent, which
   ExaBGP never does (K-5). As the migration writes the config, the plugin
   is not loaded. This item alone would not spare a converted peer: design
   item 9 does, because the store takes nothing from a peer that says
   `rib to disable`, which every converted peer does. An operator who
   wants a peer to receive nothing writes `rib from disable` on it, which
   is what this item builds. The item states what the option needs for a peer on which the
   line is written, so that the reactor's refresh answer for that peer
   covers its whole table (A-9).

   The smallest extension of what exists is one more input to the gate the
   plugin already has, stated by the engine as `ordinary-replay-owned` is:

   | Question | Answer |
   |----------|--------|
   | The fact | The learned-replay fact: this peer's compiled filter says `rib from disable`. Its typed field and JSON member are new; the member's name follows the state event's existing kebab-case members and is settled with its page. It is a fact of its own, never a second meaning of `ordinary-replay-owned`, which keeps saying that the connection has an ordinary owner (`process-protocol.md`, the paragraph on that advisory) |
   | Where it is captured | Where `SelectedOwner` is: the owner resolution already answers none for such a peer from one place, the published owner snapshot (`selectedOwnerSnapshot`) records that the none comes from `rib from disable`, and `selectedDestinationForSession` hands it with the owner to the two sites that fill the peer's state (`boundPeerInfo`, `reactor_notify.go`) |
   | Where it is projected | `selectedStatePeer` sets it on an UP of a captured session for every recipient, as it sets `ordinary-replay-owned`, and clears it otherwise; `selectedRefreshPeer` carries it on a received ROUTE-REFRESH. The state event and the refresh event carry it in their typed form (`rpc.StructuredEvent`) and their JSON and text forms, so a forked plugin reads it too |
   | `bgp-adj-rib-in` | `handleStructuredState` and `handleState` (`adj_rib_in/rib.go`) read it beside `ordinary-replay-owned`, before `replayDrivenElsewhere`: when it is set, `runPeerUpReplay` is not run, neither the stored routes nor the FlowSpec rules (`replayFlowSpecsTo`), and `signalSessionReady` is still sent, so the session's End-of-RIB is not held. The plugin records the fact with the peer's state (`recordPeerState`), and the operator's `request bgp adj-rib-in replay <peer>` (`replayCommand`) refuses a target whose current session carries it, naming the peer and the `rib from` line to remove from its `bus { participant <path> }` entry |
   | `bgp-rib` | Its state handler skips the sent-history replay of a peer whose UP carries the fact, its refresh handler answers no refresh for it, and its `clear bgp rib out` resend leaves it out: the reactor answers that peer ("A route refresh on a peer the RIB does not feed"). A peer with no owner and no fact keeps the sent-history replay (A-1) |
   | What it does not change | An explicit owner's role and forwards: `bgp-rs` and `bgp-rr` read whole pages of stored routes through `replay-routes` and `replay-path` and relay them under their own send grant to a client they hold, which is that owner's output and not `bgp-adj-rib-in`'s automatic replay (item 2 above, C-14). Every peer without `rib from disable` |
   | Why not the claim logic | `replayDrivenElsewhere` answers false whenever no claimant runs, which is the case on a config that loads the plugin for `bgp-rpki` or `bgp/pre-policy-rib` alone, so no claim can carry the line |
   | `rib to disable` | Not this item's: the store takes nothing from a peer that says it (design item 9) |
   | The operator's replay command | Refused for such a target (C-16, sub-choice (a1)), which keeps A-9 whole |

   With it, a peer with `rib from disable` and no explicit owner holds in
   its Adj-RIB-Out only what the reactor's two sets write and what A-9's
   check names. It departs from `rib-storage-design.md`, "Bounded selected
   output", whose sentence lets the claims and the unheld-role fallback
   decide that replay for every peer with no ordinary owner (item 16 of
   "Documents departed from", AC-22).
7. **The validator takes `rib to disable` as a stated opt-out.** Before
   any owner is resolved, `ValidateDisseminationBindings` runs
   `validateDisseminationProcess` (`dissemination_validate.go`) for each
   process that declares a dissemination role. It has three callers, and
   the change is made in that one function, so it reaches all three: the
   config check (`validateDisseminationOnGraph`, run by `ze config
   validate`, a commit and the start), the reactor's load and reload
   (`Server.ResolveDisseminationOwners`, called by
   `resolveDisseminationSettings`), and a process start
   (`validateDisseminationForProcess`). The owner a running peer resolves
   again against the live graph (`ResolveDisseminationOwnerForPeer`) does
   not run it.

   The validator refuses a partial grant three ways:

   | # | The node | Today's refusal | Today's excuse |
   |---|----------|-----------------|----------------|
   | 1 | Grants the process a destination send, and not its whole destination set | "has incomplete destination grants" | `peerOptedOutOfProcess`: the node's own `send` rules leave the process none of its events, and the process kept its whole declared reception |
   | 2 | Grants the whole destination set, while no node of the graph grants the source set | "has no complete source on this same instance" | None |
   | 3 | Grants no destination send and less than the whole source set | "has incomplete source grants" | `peerOptedOutOfProcess` |

   A converted peer meets the second. It keeps `rib from enable` and its
   bus rules cut nothing else, so the destination set `bgp-rib` declares
   (`rib_dissemination.go`: it receives the peer's `state`, `refresh` and
   `update-sent`, and sends `update`) is whole. Its `rib to disable` cuts
   `update-received` (design item 3), every converted peer carries the
   line, and so no node grants the source set, `update-received` and
   `state`. With design item 3 built and the validator as it stands, the
   migrated config is refused at load and at reload.
   `peerOptedOutOfProcess` would not excuse the peer either: its state
   still reaches the RIB, so that test answers false.

   The rule: a node whose compiled filter says `rib to disable` has stated
   that it does not feed the role holder, in the words of Thomas's
   decision row: "a peer with `to disable` keeps what it receives out of
   the RIB" (`api/architecture.md`). That is a stated opt-out of the
   source half, of the kind `peerOptedOutOfProcess` already honours for a
   node that leaves a process no event at all. The validator reads the
   line on the node it is judging, and does not raise the second or the
   third refusal on a node that carries it, for the process whose
   reception of that node's received updates the line removed (item 3:
   the holder of the ordinary role) and for no other. A process that
   claims a role explicitly, such as a route server, is judged on that
   node as today: the line cuts nothing of its reception, so a source it
   lost to a narrowed bus rule is still refused. A node the process is
   not attached to at all is skipped by the validator's loop today, and
   stays skipped. The first refusal is
   unchanged, and so is every refusal on a node with no such line. `rib
   from disable` changes nothing in the validator: on a peer it leaves the
   peer's grants as they are, which is how an explicit owner keeps its
   forwards to such a peer (item 2), and the owner resolution reads it.

   | Config | With design item 3 built and the validator unchanged | With this item |
   |--------|-------------------------------------------------------|----------------|
   | Every peer carries `rib to disable` and `rib from enable`: the migrated config | Refused, second refusal | Accepted. Every peer resolves no ordinary owner, and every producer reaches it on the direct rail |
   | The first config, plus one peer with no `rib` line and default bus rules | Accepted: that peer is a source, and the RIB owns every peer that keeps its destination grants | Unchanged |
   | The first config, plus one peer that keeps the destination grants, carries no `rib` line, and whose received updates a narrowed bus rule keeps from the RIB | Refused, second refusal | Refused as today, with today's message and fix line. The refusal is raised on that peer: the peers that carry the line are passed over |
   | No peer carries a `rib` line, and a narrowed bus rule keeps every peer's received updates from the RIB | Refused, second refusal | Refused as today |
   | The first config, plus one peer that `peerOptedOutOfProcess` excuses | Refused, second refusal, on a converted peer | Accepted: the converted peers are passed over, and that peer is excused as today |
   | A peer with `rib to disable` and `rib from disable`, alone or among converted peers | Refused, second refusal | Accepted, and the peer resolves none |
   | A peer with `rib to disable` that grants the RIB no destination send, while its state still reaches the RIB | Refused, third refusal | Accepted |

   An accepted config with no source is not a silent case. Each peer
   resolves no ordinary owner, which the existing partition reads as the
   direct rail (item 1), and `bgp-rib` answers its refresh from the sent
   history (A-1). The peer's `rib from enable` has no effect until a node
   feeds the RIB, which is what the decision row records: "the line
   matters only once a peer, or a dynamic group's template, sends its
   received routes to the RIB" (`exabgp-bridge.md`). The rule is decided
   by the main session: it follows from his decision that the migration
   writes these lines, since a config the migration writes has to load.

   Two consequences were read, and are stated here:

   - A reload that the second refusal stopped is now accepted: one that
     writes `rib to disable` on the last node that fed the RIB, while
     other peers keep the destination grants. Each of those peers changes
     owner, from the RIB to none, and a changed effective owner joins the
     existing session-restart decision (`api/architecture.md`, "The
     model"; `TestDisseminationOwnerClassRestartsSameNamedProcess`
     asserts that a changed owner is a restart reason). The node whose
     line changed follows C-6 (AC-15), and the same page has a reload
     that removes a complete source grant revoke that peer's leases
     before it is acknowledged. Not read: `peerSettingsRestartReason`
     and `revokeRemovedSourceGrants` themselves.
   - A dynamic group's template is a node of the graph at load and at
     reload. Its path is the group's when its settings carry the group's
     name (`deliveryPeerPathForSettings`); whether they do was not read.
     A template with no `rib to disable` that grants the source set is a
     source before any member of the group exists. The RIB is then the
     settings owner of every peer that keeps the destination grants,
     which is the case item 1 and AC-23 cover. The live graph holds the
     reactor's running peers and no template, so until a member exists
     the state facts say that such a peer has no owner (second Facts row
     of `rib-transition.md`). Read on 2026-12-05: the
     template's settings carry the group's name and its bus path,
     `/bgp/group/<name>` (`reactor/config.go`), and a central
     `bus { participant <path> }` entry on that path reaches the template
     by its own path and each member the group accepts as its parent's
     block (`applyCentralOverrideToInput`), so one entry gives both the
     same `rib` lines. Design item 8 closes the difference between the
     two graphs.

   `TestDisseminationSettingsPreservesUnreadDynamicSources` asserts the
   second refusal for a destination whose only source, a dynamic group's
   template, is removed. Its destination carries no `rib` line, so its
   expectation stands and the test is not edited: it stays the proof that
   a source lost with no `rib` line is still refused. A change to that
   expectation would lower what the test proves and would go to the test
   judge.
8. **One owner for a running peer (C-9, points 9.3 and 9.5 of "Owed
   before `design`").** Two readers of a running peer's ordinary owner
   disagree today (second Facts row of `rib-transition.md`). The choice of
   rail reads the owner in the peer's settings, resolved at load and at
   reload over the configured peers and one node per dynamic group's
   template. The state facts read the owner each session captures against
   the graph the reactor publishes, which holds its running peers and no
   template (`buildDisseminationSnapshot`,
   `ResolveDisseminationOwnerForPeer`, `publishDeliveryGraphLocked`). Read
   on 2026-12-05: a reload does not bring them together. Its candidate set
   does not hold a peer created at run time that its file does not
   declare: `reconcilePeersJournaled` resolves the candidate's peers and
   the templates, keeps the created peer running by its mark, and compares
   each running peer under the owner its live snapshot holds
   (`reloadSettingsSnapshot`). While a created peer is the only source,
   every reload therefore finds a changed owner for each peer that
   reconnected since the creation and restarts it, and the new session
   captures the live owner again.

   The rule: every resolution of an ordinary owner walks one set of nodes,
   and a running peer whose answer changes is re-established.

   | Question | Answer |
   |----------|--------|
   | The node set | The peers the reactor runs, or for a candidate will run, and one node per dynamic group's template. A reload resolves over its candidate's peers, the templates and the created peers it keeps running. The graph the reactor publishes carries the template nodes too, as sources only, so the owner a session captures walks the nodes the settings walked |
   | When it is resolved | At load, at reload, and when a peer is created or removed at run time, where the reactor resolves the settings owner of every running peer again, as a reload does. A member of a dynamic group that comes or goes changes nothing: its template is already a node |
   | A running peer whose owner changes | It is re-established, by the session-restart decision a reload applies to a changed effective owner (`api/architecture.md`, "The model"; the `core-design.md` row of 2026-12-01 on a neighbour whose effective definition requires re-establishment). No peer whose owner is unchanged restarts |
   | Which copy stands | The owner in the peer's settings, resolved as above. A session captures its owner when it comes up, over the same nodes, so the choice of rail, the state facts, the admission of a selected write and the reload's comparison read one owner for the life of a session |
   | A migrated config | A creation by a script restarts no session: the created peer carries its creator's `rib to disable` ("The `rib` lines of a peer created at run time"), so it is no source and no converted peer's owner changes. The rule acts when an operator creates, by command, a peer with no bus rule on its path on a config whose peers all say `rib to disable`: that peer is the first source, and each peer that keeps the RIB's destination grants is re-established with the RIB as its owner |
   | The validator at a process start | `validateDisseminationForProcess` judges the published graph. With the template nodes in it, a config whose only source is a template with no member is judged as the load judged it. That such a start is refused today was inferred, never observed |

   What a reload resolves over, and that the graph of the config check
   holds the templates, are Facts rows of `rib-transition.md`. Not read:
   `ResolveDisseminationOwnerForPeer` past its node list, which
   it takes from the published graph's peers and the destination; how a
   template node enters the published graph without becoming a delivery
   target. AC-25 proves the rule.
9. **`rib to disable` keeps a peer's routes out of the learned-route
   store (C-16, second question).** On the reading of item 6, a store of
   learned routes is a RIB too, so a peer whose routes do not go to the
   RIB sends them to no such store either. It is also the answer that
   keeps ExaBGP's behaviour on a migrated config to which an operator adds
   a plugin that loads `bgp-adj-rib-in`: every converted peer keeps
   `rib from enable`, so nothing on the receiving peer stops the store's
   replay, and ExaBGP sends a neighbor no route it received from another
   (Facts row of `exabgp-bridge.md`).

   | Question | Answer |
   |----------|--------|
   | The fact | The peer's compiled filter says `rib to disable`: what the peer sends stays out of the RIB. It is a fact of its own beside the learned-replay fact of item 6, with a typed field and a JSON member named with that one |
   | Where it is captured and projected | As the fact of item 6 is: with the peer's state, onto the UP state event in its typed, JSON and text forms, to every recipient. The engine names no plugin |
   | `bgp-adj-rib-in` | Records the fact with the peer's state and takes no route from a peer whose current session carries it: nothing of that peer is stored, held behind the validation gate, replayed at another peer's session up, sent by the operator's replay command or served to a page read (`replay-routes`, `replay-path`). The peer's updates are still delivered to the plugin, as to every participant subscribed to them |
   | A route that arrives before the UP | Not read: whether the store can take a route of a session before it handles that session's up state. If it can, it drops what it took from the peer when the UP carries the fact |
   | `bgp-rpki` | Accepted, with no refusal. It validates received routes through the store's gate, and a peer whose routes are installed nowhere has none to validate. The store ignores a validation decision that names such a peer; today a decision that finds no pending route is buffered as an early decision or dropped (`applyDecision`, `bufferOrDropEarlyLocked`). In addition, `AdjRIBInManager.routeEligible` (`adj_rib_in/rib_eligibility.go`) checks `r.ribIn[receivedPeer]` and returns `false` when the store holds nothing for that peer: it MUST check the peer's recorded `rib-to-disable` session fact first and bypass the empty-`ribIn` ineligibility check for excluded peers so live forwarding on `bgp-rr` / `bgp-rs` is not silently blocked when `bgp-rpki` is active |
   | `bgp/pre-policy-rib` | Accepted, and unchanged. Its view is a separate copy of what the peers it names sent, shown to the operator, which by its module's description "cannot install or advertise routes". No peer receives anything from it, so it is no RIB in the sense of the line, as a script subscribed to the peer's updates is none |
   | `bgp-rr` and `bgp-rs` | Accepted, with no rule of their own and no refusal, decided by the main session on 2026-12-05 (the table "Decisions of 2026-12-05"). Both relay the store's pages to a client that comes up (`replayForPeer` reads `replay-routes`), and `bgp-rr` claims every IBGP session by its registration (`ClaimSessionScope`). A peer inside such an owner's scope that says `rib to disable` has its live updates forwarded by the owner and none stored, so a client that comes up later is replayed nothing of it. That is accepted: Thomas's route-refresh ruling, the decision row of `exabgp-bridge.md`, gives a route-server client with `rib from disable` the ExaBGP answer "with no rule of its own and no refusal, because ExaBGP is not a route server and has no behaviour of its own to copy there", and he said "ExaBGP cannot be a valid route server. So, don't worry about trying to make it work with Ze" (voice-transcribed). A refusal at commit would make every converted IBGP peer of a migrated config to which an operator adds `bgp-rr` refuse the config, a rule written for a route server ExaBGP never was |
   | `rib from disable` | Not this item's (item 6) |

   A migrated config meets the item only once an operator adds a plugin
   that loads the store. AC-26 proves it. The item departs from
   `rib-storage-design.md`, "Adj-RIB-In route keys", which says the store
   keeps one entry per received route, and from `docs/guide/rpki.md`,
   "Validation Flow", step 3, which tells the operator that the store
   keeps every route as pending (item 19 of "Documents departed from").

`ze exabgp migrate` writes `rib { to disable; from enable; }` on every
script endpoint and, under `bus { participant <peer path> }`, on every peer
it converts (Thomas, 2026-12-05, decision row of `exabgp-bridge.md`). The
`to disable` lines give ExaBGP's behaviour: a script's routes go to the
peer as written, and no source feeds the RIB, so the RIB has nothing of its
own to send a converted peer. In the code, no peer then sends to the RIB,
so the RIB is the ordinary owner of no converted peer (K-2). The `from
enable` line is the default, written so that the operator sees the switch;
it matters, in the words recorded with the decision, once a peer, or a
dynamic group's template, sends its received routes to the RIB: the RIB
then becomes a converted peer's owner, and the peer receives what it
selects (first Facts row of `rib-transition.md`). A producer that keeps `rib to
enable` and a redistributed route do not make it one: toward a peer with no
ordinary owner they stay on the direct rail, and they reach a converted
peer whatever its `from` line says. The decision row says so since
2026-12-05 (item 9.2 of "Owed before `design`"). The migration never writes `from disable`, and never leaves the
`from` line out. It keeps declaring `bgp-rib` as it does today. A participant with no `rib` block keeps
today's behaviour.

### The `rib` lines of a peer created at run time

`create bgp peer` gains no `rib` word (C-2). The one argument it gains
names the endpoints granted the new peer (C-4 option (b)) and says nothing
of the RIB. A peer created at run time takes its `rib` lines from the bus
rule its path matches and, when none matches, from the participant that
created it (C-9).

What a bus rule can reach was read on 2026-12-05. The delivery graph is
compiled again each time a peer is added, from the reactor's peers and the
central bus entries, and gives each peer the entry on its own path, then
the entry on a secondary path, then the entry on its parent's path or on
the nearest ancestor of its path (`publishDeliveryGraphLocked`,
`applyCentralOverrideToInput`). An entry on a covering path therefore
reaches a peer created after the load. Which entries a config may write is
the other half (`resolveTargetPath`, `resolveBGPSecondaryIPPath`). Both
halves are Facts rows of `api/architecture.md`:

| Central entry | At load | Reaches a peer created later |
|---------------|---------|------------------------------|
| `/bgp/ip/<address>`, an address no configured peer has | Refused, unless a dynamic group's range holds the address: the rule is then dormant and bound to that group, which is what the resolver's `dormant` answer says | A member of that group only |
| `/bgp/peer/peer-<address>`, the path a created peer gets (`peerConfigNameFor`, `deliveryPeerPathForSettings`) | Refused: it names no configured participant | No |
| `/bgp/peer` | Accepted only when the config holds a standalone peer. A migrated config holds none: every converted peer sits at `/bgp/group/<group>/peer/<name>` (`migrate.go`) | Yes, where it is accepted |
| `/bgp` | Accepted: it covers the configured peers | Yes, and also every peer the operator later writes by hand, which would then not feed the RIB |

No central rule a migrated config can write covers a created peer without
covering every hand-written peer too, which would undo what the
`from enable` line is written for. So the created peer inherits:

| Case | The created peer's `rib` lines |
|------|--------------------------------|
| A bus rule matches its path | That rule's lines, as for any peer: the operator's written word wins |
| No rule matches | The lines of the participant whose command created it, each direction on its own. A migrated script says `to disable` and `from enable`, so what the created peer sends stays out of the RIB, and the migrated config still has no peer that feeds the RIB |
| No creating endpoint, the operator's own command | Both `enable`, the defaults |

The inherited lines are recorded with the created peer, beside its creator
("The peer a participant created is in its send scope"), so a restore of
created peers carries them, and the display of the peer's effective bus
entries shows them with the creation as their origin. When the running
peers are written to the config file, the inherited lines are written as
the peer's central `bus { participant <path> }` entry, so the saved config
loads to the same lines.

A producer's `to` says what it sends stays out of the RIB, and a peer's
`to` says what it receives does. The inheritance copies each word, and the
two agree for a script that sends past the RIB and creates a peer the RIB
is to learn nothing from. The reason is ExaBGP compatibility, which is
agreed: ExaBGP sends a neighbor no route it received from another, a
created neighbor included. A creation by a script therefore changes no
running peer's owner (design item 8).

A dynamic group's template and its members take one central entry on the
group's path: the template by its own path, each member as its parent's
block.

### A reload that changes `rib` lines

Decided as C-6.

| Change | What the reload does |
|--------|----------------------|
| A running peer's `rib from` | Its effective owner changes, so it rides the existing session-restart decision and is re-established |
| A running peer's `rib to` | The peer is re-established: the line joins that decision as a second input, because the routes the peer sent before the change would otherwise stay in the RIB, or stay out of it, against the new line. Where the change gives the config its first source or takes away its last, every peer whose owner changes is re-established too (design item 8) |
| A running endpoint's `rib to` | The reload is refused whole, naming the endpoint, the line and the restart of ze, and the running config is kept. Because `parseReloadConfigText` (`cmd/ze/hub/main_reload.go`) invokes `RefuseChangedDeclarations` during pre-parse `FirstPass` (which excludes compiled-in endpoints and does not compile central `bus { participant ... }` overrides), the running-endpoint `rib to` check MUST run after full config parse and bus filter compilation — comparing every running internal and external endpoint's compiled `rib to` setting against its active compiled filter. The routes the endpoint already sent sit on one rail and its later withdrawal would take the other, so the change needs a new incarnation, and no reload starts or stops an endpoint |
| A running endpoint's `rib from` | Applies live, as the other bus rules do |
| A participant that is not running | Applies |

Refusing was chosen over starting the endpoint again because it reuses the
mechanism that exists. The check compares the external endpoints today; a
compiled-in endpoint's `rib to` is compared the same way, since the two
kinds differ only in how they reach the bus.

### A route refresh on a peer the RIB does not feed

RFC 2918 Section 4 has a speaker that receives a ROUTE-REFRESH re-advertise
to that peer the Adj-RIB-Out of the family, under its outbound policy
(`update-building.md` quotes it). No part of the engine does that by itself
today. `Session.handleRouteRefresh` screens and counts the message and
answers nothing. The answer comes from the process that receives the refresh
event, and the reactor writes a BoRR or an EoRR only for a process that asks
(third Facts row of `update-building.md`). `bgp-rib` answers in two ways:
for an ordinary destination its selection worker brackets its selection and
then the rows the session itself wrote, and for every other peer it replays
its sent history between the two markers. `clear bgp rib out` is the same
resend, started by the operator.

A peer with `rib from disable` is sent nothing by the RIB, so neither answer
reaches it, and such a peer that asked for a refresh would get none. In
this section, "a peer the RIB does not feed" is a peer with that line. No
migrated config writes the line since 2026-12-05: a converted peer keeps
`rib from enable`, has no ordinary owner, and is answered by `bgp-rib`'s
sent-history refresh, as every such peer is today (the paragraph on the
peers without the line, below).
This section states what the option owes a peer on which an operator
writes it.
Decided (the first question of C-14, by the main session on 2026-12-05):
the reactor answers such a peer itself, as it does at session up.

| Question | Answer |
|----------|--------|
| What starts it | A normal ROUTE-REFRESH received from a peer whose compiled filter says `rib from disable`, for a family the session negotiated, after the screening `handleRouteRefresh` already does. And `clear bgp rib out` when it selects such a peer |
| What is sent | For the family asked, the two sets the session's initial routing update sends, in its order (`sendInitialRoutes`): the peer's configured routes, then the routes the direct record holds for the peer (design item 4). The configured set is the peer's static routes (`sendStaticRoutesWithNextHops`) and then its default-originate routes for the family (`sendDefaultOriginateRoutes`), both written with the config-static flag (`configStatic`), so the default route is in the configured set: with Enhanced Route Refresh it is written inside the bracket and the peer does not purge it at the EoRR. Nothing else: on a peer with no ordinary owner every producer's route is direct, `bgp-rib` sends it nothing, and `bgp-adj-rib-in`'s automatic replay does not run for it and its operator replay refuses it (design item 6), so these two sets are the peer's whole table when no process is its explicit owner, the forwarded and replayed writes included as A-9's check states them. When one is, as for a route-server client, the routes it forwarded are not sent again, which is ExaBGP's answer (Thomas's ruling, C-14). A prefix both sets hold is sent once, as the direct route, and the configured route is not written over it ("The receipt the reactor's own writes carry", the row on a prefix both sets hold) |
| Under which rule | Each route is written as a replay, so the duplicate check does not withhold it, under the peer's current export policy: a route the policy still permits keeps its owner and its revision, and one it now denies is withdrawn (the replay row of `update-building.md`, Design decisions, 2026-11-30). A replay marker alone gives the write no authority, so each route carries its slot's stored sent receipt, which is what keeps the owner and the revision ("The receipt the reactor's own writes carry", below) |
| Markers | When Enhanced Route Refresh was negotiated, a BoRR before the routes and an EoRR after them (RFC 7313 Section 4), written by the reactor under the locks a marker already takes, the BoRR only after the family's End-of-RIB (`checkBoRRAllowedHeld`). The session's record of an unfinished Begin names a selecting process today (`selectedRefreshPending`). It gains the engine as a holder, so that no process ends the engine's bracket and the session's end clears it |
| `clear bgp rib out` | The command stays `bgp-rib`'s. Its front in the engine (`forwardRibClearOut`) already restricts the selector and hands it to `bgp-rib`; it also asks the reactor to resend for the selected peers with `rib from disable`, and the answer sums both (`resent`, `refused`, `peers`). `bgp-rib` holds no destination for those peers and resends nothing to them. How the front joins the two answers was not designed past this row |
| A condition flip | The reactor's re-advertisement pass asks `bgp-rib` to rebuild a session's direct rows today (`runRefeedLocalIfAvailable`, `request bgp rib refeed-local`). A peer with `rib from disable` takes the explicit pass, and for it that step rebuilds the rows from the direct record, as a same-session write whose revision advances and whose owner is kept, carrying each slot's stored sent receipt with no replay marker (same decision row, the Existing Mechanisms row on the pass, "The receipt the reactor's own writes carry", below) |
| The refresh event | Still delivered to every participant subscribed to it, a script included |

#### The receipt the reactor's own writes carry

The reactor's refresh answer and its condition-flip rebuild of a direct row
both write a route the session already carries, and the replay row of
`update-building.md` (Design decisions, 2026-11-30) has both keep the
route's owner. A batch that carries only a replay marker
(`NLRIBatch.Replay`) gets no authority (`initBatchOwner`,
`reactor_api_batch.go`), so the final writer would record the write's own
owner on the slot. Each of these writes therefore carries the slot's stored
sent receipt, read in one place. This is the one statement of it; the
condition-flip row above, the replay rows of `## Design documents` and the
Existing Mechanisms row on the pass cite it.

| Question | Answer |
|----------|--------|
| Where the receipt is read | For each route, the `revision` of the slot's entry (`adjRIBOutRoute`) in the session's Adj-RIB-Out (`Session.adjOut`), read under that table's lock (`adjRIBOut.mu`) by the peer's worker before the write. It is the sent receipt the Expected branch of `adjOutWrite.allow` compares with the write's `expectedMessage` (`session_ownership.go`) |
| How a direct route carries it | As the batch's `SentOwnerMessage`, which `initBatchOwner` turns into the Expected authority with that `expectedMessage`. The write must reach the wire before the reactor's EoRR: `queueExpectedBatch` queues a receipt-carrying write behind forwards only when its target names no destination owner, so the reactor's batch is bound to the peer as its destination owner; how a batch's `DestinationOwner` reaches the target's was not read. The receipt is one value per batch: routes whose slots hold the same receipt, as the routes of one UPDATE do, share a batch, and routes with different receipts go in different batches |
| How a configured route carries it | The static writer and the default-originate writer build their own write items (`fwdItem`, with the config-static flag) and no batch (`readvertiseStaticRoutesForFamily`, `sendStaticRoutesWithNextHops`, `sendDefaultOriginateRoutes`), and both static writers write with no replay marker (`ReplayNone`). The refresh answer sets on each item the same receipt, as the Expected authority and its `expectedMessage`, the two fields `initBatchOwner` sets from `SentOwnerMessage`, and the refresh replay marker. The condition-flip pass's configured step is unchanged |
| A prefix both sets hold | When a script and the peer's config announce one prefix, the direct route holds the slot: the script's route wins while it stands (C-12). The refresh answer writes the direct route for that slot, with the slot's receipt, and does not write the configured route over it. The configured route is written again only when the direct route is withdrawn, by the rule of design item 5: `restoreConfigured` gives it back where the slot records no displaced RIB route, and the hand-back applies where it does. This is the one statement of the rule for the refresh answer; the "What is sent" row and AC-20 cite it |
| What the final writer does | Admits the write only while the slot still holds that receipt, and keeps the slot's owner (`adjOutWrite.allow`). A refresh write carries the refresh replay marker, so the slot keeps its revision; the condition-flip rebuild carries none, so the revision advances to the rebuild's own receipt (`session_ownership_walk.go`). These are the two cases of the replay row |
| A slot with no entry | A route the policy withdrew, or one no write of this session reached, has no receipt to carry. It is sent with none, as a first announce under a fresh receipt: the replay row's case of a route the policy permits again |
| A slot whose receipt changed after the read | The writer skips the write, as it skips any expected write whose receipt the slot no longer holds, and the later write stands |

A peer without the line is not touched. A peer that keeps `rib from enable`
and has no ordinary owner keeps `bgp-rib`'s sent-history refresh
(`queueSelectedRefresh`, `replayLegacyRefresh`), and a converted peer of a
migrated config is one (AC-9, A-1). The answer re-sends the session's sent
rows, which on a migrated config as the migration writes it are the
scripts' routes and the configured routes. On an ordinary destination,
which a converted peer becomes once a peer feeds the RIB, the selection
worker keeps its bracket, and its Configured phase already re-sends the
rows the session wrote, the direct rows included (`configuredForSession`,
A-10). The replay offer checks a direct row against the direct record
(`classifyLocalReplaySource`); the path that sends such a row without a
replay transaction was not read for that check. One process answers one
refresh, and the reactor writes no second bracket.

The sent-history answer for a converted peer was read on 2026-12-05 (third
Facts row of `rib-transition.md`). `bgp-rib` keeps a peer's sent rows
across a session end, and the refresh of a peer with no ordinary owner
collects the rows of the family with no test of the session that wrote
them and offers each to the engine. The row of a script's route is recorded
at its first announce, so the refresh after a reconnect finds it whether or
not the reactor's replay at session up recorded it again. Thomas's ruling, which is worded for a peer with `rib
from disable`, therefore does not have to cover a peer with no ordinary
owner that keeps `rib from enable` (open point 1 of "Owed before
`design`").

The reactor answers every peer with `rib from disable`, one that has an
explicit owner included, such as a route-server client. Thomas ruled it on
2026-12-04 (C-14, decision row of `exabgp-bridge.md`): ExaBGP cannot be a
route server, so such a peer gets ExaBGP's answer, with no rule of its own
and no refusal at commit. The main session's reading of his words, which he
did not contradict, is the one this section states: the reactor re-sends
the scripts' routes and the configured routes, and nothing else. The
explicit owner keeps its role and its forwards. What it does with the
refresh event is its own: `bgp-rs` asks each other client that supports the
family to refresh it (`handleRefresh`, `runCapturedRefresh`, which sends
each one `request peer <address> refresh <family>` through
`peerDestinationAction`) and writes nothing to the client that asked. That
the routes those clients send again then reach the client that asked as
ordinary forwards, outside the reactor's bracket, is inferred: the forward
path of `bgp-rs` was not read for it. A route the owner forwarded before
the refresh and that is not forwarded again before the reactor's EoRR may
be purged by the peer then (RFC 7313 Section 4). That is the consequence
the ruling accepts (R-6, item 13 of "Documents departed from").

This departs from `process-protocol.md`, "Mutating local-origin intake", and
from `rib-storage-design.md`, "Bounded selected output" (AC-20).

### What the direct rail resolves, per cluster

A converted peer of a migrated config has no ordinary owner (K-2), so a
migrated script reaches the direct rail through the existing partition of
`offerOriginBatch`, as it did until 2026-11-18, and the functions below
were read for exactly that peer. Design item 1, the sender's own `rib to
disable`, is new work that the 18 cases do not exercise: it acts once a
peer feeds the RIB and the RIB becomes the converted peers' owner. That
each function behaves the same toward a peer the RIB owns was not read,
except the final writer's admission of a direct write, which the Facts
rows of `update-building.md` state for any slot (R-7, AC-23).

| Cluster | Resolved by the direct rail | Evidence (function read) | What remains |
|---------|-----------------------------|--------------------------|--------------|
| 1 | Yes | `withdrawNLRIBatch` passes a peer that `offerOriginBatch` leaves direct, today one with no ordinary owner and under design item 1 every peer of a sender with `rib to disable`, to `withdrawDirectWithOwnership`, then `writeWithdrawNLRIBatch`, `withdrawBatchFromPeers` and `buildBatchWithdrawUpdate`, which adds the block `planBatchAttrs` plans to MP_UNREACH_NLRI for every family but unicast | Nothing: a producer that keeps `rib to enable` has chosen the RIB's bare shape (C-3) |
| 2 | Yes | `announceBatchToPeers` builds one UPDATE per unit, and `nlriUnitLen` makes the unit the whole batch for a peer that groups updates | A producer that keeps `rib to enable` is elected one NLRI at a time, by its choice (C-3). A-6: the three cases keep `group-updates` true |
| 3, api-on-exit-configured | Yes | `endDirectOriginOwner` withdraws with `RestoreConfigured`; `writeWithdrawNLRIBatch` calls `restoreConfigured`, which sends the configured route and takes the NLRI out of the withdrawal | Nothing |
| 3, api-no-respawn and api-on-exit-v4-keep | No | `directOriginTable.endOwner` keeps the routes only when `keep` is true, and `sourceGenerationCleanup` reads `keep` from the static leaf alone | The run-time statement below |
| 4 | Yes | The direct rail issues no receipt. The second identical announce reaches `adjOutWrite.allow`, where `holdsLocal` finds the slot's signature and NLRI equal and `suppressesLocalDuplicate` withholds it. No withdrawal is produced | The intake rail's defect, fixed below for Ze's own API |
| 5 | No, independent | `PermitSenderPeer` refuses a target the compiled graph does not hold unless the rule's target is every peer | The creator grant below |
| 6 | Not established | "BGP selected output did not settle" is produced only by `selectedBarrierError` (`rib_selected_failure.go`), on the RIB's origin-intake path and its selected barrier. No origin offer is made toward a peer with no ordinary owner (`offerOriginBatch`), and a converted peer of a migrated config is one, with no selection worker, so a command toward it is not answered from origin intake. Once a peer feeds the RIB a converted peer has a selection worker; a script with `rib to disable` still makes no origin offer, and whether the selected barrier can then answer a command toward it was not read | The case is run in CI on the direct rail. If cluster 7's window is its cause, the hold below covers a RIB-fed peer |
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
whose authenticated command created it, and the bus endpoints that command
named for the new peer (C-4 option (b)). The record lives with the
created peer, so a restore of created peers carries it. A peer the operator
created has no creator; the endpoints the operator's command named are
granted it the same way.

The compiled delivery graph adds the created peer's path to the send targets
of its creator and of each named endpoint. Both gates read that graph, so
their commands (`PermitSenderPeer`) and their routes (`Peer.maySend`) reach
the peer. The grant covers the target only: the message kinds an endpoint
may send are still its own `send > allow`, and the rail its routes take is
still its own `rib` line. It ends when the peer is removed. No receive grant
is added, for the creator or for a named endpoint, which matches an ExaBGP
`api` block that names a process and no direction. The display of a
participant's effective bus entries shows the granted peer and the peer
creation that produced it, as it shows the line behind every other entry.

The authority is the creator's alone, and it exists at creation alone:

| Rule | Statement |
|------|-----------|
| Who may grant | The participant whose command creates the peer, for that peer and no other |
| When | In the creating command. No command grants a peer after its creation, and none widens a grant |
| Whom | Bus endpoints the config holds, named by their endpoint name. A name that is no endpoint refuses the whole command, naming it, and creates no peer |
| What a granted endpoint gets | The peer as a send target, as its creator has it, and nothing its own lines do not give |

ExaBGP's `create neighbor` and `peer create` take the `api` word any number
of times and record each named process on the neighbor (Facts row of
`exabgp-bridge.md`). The wrapper turns each name into its endpoint and
passes it on with the creation. `ze exabgp migrate` renames a process to
make an endpoint name, by a rule that cannot be recomputed from one name, so
the migration writes the map from ExaBGP process name to endpoint name into
each wrapper's run line, and the wrapper refuses, by name, an `api` name the
map does not hold (C-4). The word of the new argument of `create bgp peer`
is not chosen here: it follows the command's existing keyword table and
`ai/rules/cli.md`, and is shown to Thomas with C-4.

### Two fixes on the origin-intake rail

They reach Ze's own API and every producer that keeps `rib to enable`, which
stay on the RIB path toward every peer the RIB owns.

1. **Repeat offer (cluster 4).** An offer that names the producer, source,
   key, peer and build of an offer still in flight joins that offer and
   returns its result. It issues no new receipt, so nothing is cancelled and
   nothing is compensated. To prevent caller-cancellation poisoning (where the
   first caller timing out triggers `compensateOriginIntake` and withdraws the
   route underneath a still-waiting joining caller), the in-flight offer runs
   under a shared context canceled only when the last attached waiter cancels
   or times out; an individual caller whose context expires simply detaches and
   returns its own context error. An offer with a different build replaces the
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

1. For one prefix toward one peer, one route is on the wire: a producer's
   direct route while it stands, otherwise the RIB's selection. The engine's
   final writer decides, never the bus, by who holds the slot and never by
   which write came last: the RIB's write does not take a slot a direct
   route holds, at a new session included, and a direct withdrawal hands the
   prefix back to the RIB (consequence 1 of C-2, C-12).
2. No engine or config code names ExaBGP or a plugin. The `rib` block, the
   operation and the creator grant are each usable by any operator or
   plugin, and "the RIB" is the holder of the declared ordinary role;
   `from disable` reaches a learned-route store through a fact the engine
   states and the store reads, never by name (design item 6, C-16).
3. A participant with no `rib` block behaves as it does today.
4. The `bgp` block, and the `bus` block augmented onto a BGP node, carry no
   `rib` setting, and a config that writes one there is refused (AC-19).
   The decision row forbids the setting on a BGP node. That the config
   refuses it there, where it could have ignored it or applied it, is the
   main session's decision on Thomas's words "That option should not exist
   on the peer" (voice-transcribed, C-13). The parse refuses the name,
   which the schema does not hold there, and the refusal carries a fix
   line that points to the `bus { participant <path> { rib { ... } } }`
   form.
5. Every feature works when the plugin runs in another process: the
   operation is an RPC, and the grant and the `rib` lines are facts of the
   compiled graph.
6. A running peer has one ordinary owner. The choice of rail, the state
   facts, the admission of a selected write and the reload's comparison
   read the same answer for the life of a session, and a peer whose answer
   changes is re-established (design item 8).
7. A peer that says `rib to disable` sends its routes to no RIB: neither
   the holder of the ordinary role nor a store of learned routes takes
   them (design items 3 and 9).

## Data Flow

### Entry Point
- A line an ExaBGP script writes on its stdout, read by the wrapper and sent
  to the daemon as a `send bgp <selector> update text ...` command.
- The same command from Ze's own API, CLI or a plugin.
- The `rib` blocks of `bus { endpoint }` and `bus { participant }`, compiled into each participant's filter at load and at reload.
- The wrapper's statement of its exit disposition, a plugin RPC.
- `create bgp peer`, a command, from a script's `create neighbor`.

### Transformation Path
1. The wrapper translates and nets one batch of lines (`internal/exabgp/bridge`).
2. The update command builds an NLRI batch and calls the reactor's batch API.
3. `offerOriginBatch` reads the sender's `rib to` and each matched peer's
   resolved ordinary owner. A sender with `to disable`, or a peer with no
   owner, stays on the direct rail; any other is offered to the peer's owner.
4. Direct rail: one build per batch and per set of equal peers, recorded in
   `directOriginTable`, then the final writer, which admits ownership,
   suppresses a duplicate, marks the slot as held by a direct route, and
   records a displaced RIB route.
5. At session up the reactor sends the peer the routes its direct record
   holds, in the session's initial routing update, after the configured
   routes and before the End-of-RIB, under the authority of a direct
   announce. That does not depend on when the RIB writes: the final writer
   holds back the RIB's selected write on a slot a direct route holds
   (design item 5). When a peer with `rib from disable` asks for a route
   refresh, or the operator runs `clear bgp rib out` for it, the reactor
   sends its configured routes, default-originate included, and its direct
   record again as replays, each carrying its slot's stored sent receipt
   ("The receipt the reactor's own writes carry"),
   between its own BoRR and EoRR (C-14).
6. A direct withdrawal of a slot that displaced a RIB route hands the prefix
   back to the RIB's selected writer, which writes its current route. The
   hand-back is a request from the reactor to the peer's deciding process:
   the bound `request bgp rib refresh-selected` command with an optional
   argument that names the prefixes (C-15, decided on 2026-12-05). An
   answer other than done makes the reactor write the withdrawal it held
   back. A direct withdrawal of a slot the
   RIB's route holds, with no direct route there, is not written, and the
   producer is answered with `route.ErrWithdrawHeldForRIB`, its own Info
   line and its own counter (item 15); on an empty slot of an armed
   connection the withdrawal is written as today.
7. At process exit, the generation cleanup reads the exit disposition and
   keeps, re-announces, gives back or withdraws each direct route.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Script to wrapper | ExaBGP's line protocol | No |
| Wrapper to engine | plugin RPC: the update command, the new disposition statement, `create bgp peer` | No |
| Engine to `bgp-adj-rib-in` | the UP state event carrying the learned-replay fact of a peer with `rib from disable` (design item 6), typed and JSON | No |
| Engine to `bgp-rib` | state facts carrying whether the peer is a selected destination and the learned-replay fact; the peer's updates, unless its `rib to` cuts them; the hand-back of a displaced prefix, as the bound `request bgp rib refresh-selected` command the condition-flip pass already sends that process, with an optional prefix argument, through the `execute-command` callback (C-15) | No |
| Engine to peer | UPDATE | No |
| Config to engine | the `rib` blocks through the bus YANG; the compiled delivery graph | No |

### Changed-Wire Census

**Search evidence:** owed before `design`. The wires this design changes are
known and listed; their writers and readers have not been searched.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Plugin protocol: the exit disposition statement (new) | writer | The ExaBGP wrapper, through the SDK | owed | New operation; no plugin sends it today |
| Plugin protocol: the exit disposition statement (new) | reader | The plugin server's engine operations | owed | New operation |
| Plugin protocol: the held-back disposition of a selected write (new, C-12) | writer | The final writer's answer to a selected write, returned by the reactor | owed | New result value; no write is answered with it today |
| Plugin protocol: the hand-back of a displaced prefix to the peer's deciding process (new, C-12) (C-15) | writer | The reactor, after a direct withdrawal ends the last direct route of a slot that recorded a displaced RIB route | read for the carrier: `dispatchBoundFamilyCommand`, `routeToProcess` | Decided (C-15): one optional prefix argument on `request bgp rib refresh-selected`, sent as today's forwarded commands are, through the existing `execute-command` callback (`ExecuteCommandInput`); no new RPC type |
| Plugin protocol: the hand-back of a displaced prefix to the peer's deciding process (new, C-12) (C-15) | reader | The peer's authenticated ordinary owner: `bgp-rib` in the tree (`refreshSelectedCommand`), and any deciding process built on the SDK that registers the command | owed | Any answer other than done from the reader, a reader that does not take the argument included, makes the reactor write the withdrawal the slot rule held back (C-15) |
| Plugin protocol: the held-back disposition of a selected write (new, C-12) | reader | The deciding process: `bgp-rib` in the tree, and any deciding process built on the SDK | owed | New result value; a reader that does not know it is the risk R-4 names |
| Plugin protocol: the learned-replay fact on the UP state event and the received ROUTE-REFRESH event (new, design item 6) | writer | The engine's projection (`selectedStatePeer`, `selectedRefreshPeer`) from the peer's captured state, into the typed event (`rpc.StructuredEvent`), the JSON event (`internal/component/bgp` event) and its text forms (`internal/component/bgp/format`) | read: `selectedStatePeer`, `getStructuredStateEvent`; located by search, not read: the two writers of `ordinary-replay-owned` in `format` (`text_human.go`, `text_json.go`) | New member beside `ordinary-replay-owned`; absent means the peer does not say `rib from disable` |
| Plugin protocol: the learned-replay fact (new, design item 6) | reader | `bgp-adj-rib-in` (`handleStructuredState`, `handleState`), `bgp-rib` (its state and refresh handlers), and any plugin built on the SDK that reads state events | read for `bgp-adj-rib-in`; owed for `bgp-rib` and the SDK | A reader that does not know the member keeps today's behaviour, which for an auxiliary store outside the tree is the replay this design stops: the page names the member so such a store can read it |
| Command answer: `request bgp adj-rib-in replay <peer>` refuses a target with `rib from disable` (new, design item 6) | writer | `bgp-adj-rib-in` (`replayCommand`) | read: `replayCommand` | A new refusal naming the peer and the line; every other target is answered as today |
| Plugin protocol: the fact that a peer's routes stay out of the RIB, on the UP state event (new, design item 9) | writer | The engine's projection, as for the learned-replay fact, into the typed, JSON and text forms of the state event | owed | New member beside the learned-replay fact; absent means the peer does not say `rib to disable` |
| Plugin protocol: the fact that a peer's routes stay out of the RIB (new, design item 9) | reader | `bgp-adj-rib-in` (its state handlers and its store), and any store of learned routes built on the SDK | read: `handleStructuredState` (`adj_rib_in/rib.go`); owed for the store's writers | A reader that does not know the member keeps storing the peer's routes, which is today's behaviour |
| Config file: the central `bus { participant <path> }` entry written for a created peer when the running peers are saved (new, C-9) | writer | The peer command plugin's save of the running peer set (`handleBgpPeerSave`, named by the comment of `recordCreatedPeerLocked`, not read) | owed | New lines in a saved config; a created peer with no inherited line writes none |
| Reload answer: the refusal of a changed `rib to` on a running endpoint (new, C-6) | writer | The plugin server's declaration check (`RefuseChangedDeclarations`) | read: `RefuseChangedDeclarations`, `externalDeclarationsEqual`, `changedLeaves` | The existing refusal, naming one more leaf, raised as `doctor-config-reload-refused` as today |
| Config: the `rib` block of `bus { endpoint }` and `bus { participant }` (new) | reader | The bus YANG, the compiled delivery graph, the owner resolution, `offerOriginBatch` | owed | New block; absent means today's behaviour |
| Migrated config: `rib { to disable; from enable; }` on every script endpoint and converted peer, `on-exit withdraw` | writer | `ze exabgp migrate` | owed | Every migrated config in the repository is regenerated in the same work |
| Migrated config: `rib { to disable; from enable; }` on every script endpoint and converted peer, `on-exit withdraw` | reader | The plugin config; the compiled delivery graph | owed | Additive |
| UPDATE toward a migrated peer | writer | The direct rail in place of the selected writer | read: the per-cluster table | Returns to the bytes the fixtures record |
| UPDATE toward a migrated peer | reader | The peer, outside the repository | RFC 4271, RFC 4760 | Both shapes are valid |
| Command: `create bgp peer` takes the endpoints granted the new peer (new, C-4) | writer | The ExaBGP wrapper's translation of `create neighbor` and `peer create`; an operator or any plugin | owed | New argument; a command without it grants the creator alone |
| Command: `create bgp peer` takes the endpoints granted the new peer (new, C-4) | reader | The command's handler in the peer command plugin (`handleBgpPeerCreate`) | owed | New argument |
| Wrapper run line: the map from ExaBGP process name to endpoint name (new, C-4) | writer | `ze exabgp migrate` (`buildWrapperRunCommand`, `internal/exabgp/migration/migrate_bus.go`) | owed | Every migrated config in the repository is regenerated in the same work |
| Wrapper run line: the map from ExaBGP process name to endpoint name (new, C-4) | reader | The wrapper's option parser (`parsePluginArgs`, `internal/plugins/exabgp/main.go`) | owed | New option; a run line without it maps the wrapper's own script alone |
| ROUTE-REFRESH BoRR and EoRR toward a peer with `rib from disable` (C-14) | writer | The reactor, where `bgp-rib`'s replay wrote them through `SendBoundRefresh` | read: third Facts row of `update-building.md` | Same messages from another holder; the session's record of an unfinished Begin gains the engine as a holder |
| ROUTE-REFRESH BoRR and EoRR toward a peer with `rib from disable` (C-14) | reader | The peer, outside the repository | RFC 7313 Section 4 | Unchanged on the wire |
| Answer of `clear bgp rib out`: `resent`, `refused`, `peers` (C-14) | writer | `bgp-rib` (`outboundResend`) and, for the peers it does not feed, the reactor through the command's front (`forwardRibClearOut`) | read: both functions | Same three counts, summed |
| Answer of `clear bgp rib out`: `resent`, `refused`, `peers` (C-14) | reader | Every interface that runs the command | owed | Same keys |
| Warning on the answer of a withdrawal command: `route.ErrWithdrawHeldForRIB` beside `route.ErrWithdrawWithheld` (C-12, item 15) | writer | The reactor (`withdrawBatchFromPeers`), from the final writer's record of the prefixes it held back | read: `withdrawBatchFromPeers`, `logWithdrawWithheld` | A new warning text naming each peer and prefix; the existing warning keeps its text and meaning |
| Warning on the answer of a withdrawal command (C-12, item 15) | reader | The update command's answers (`update_result.go`, `update_text.go`), the announce registry, `withdrawDirectOrigin` and the recovery branch of `withdrawNLRIBatch`, each of which takes the existing sentinel as a warning or a success; and every interface that shows the warnings | read: each `errors.Is` site; interfaces owed | Each site takes the new sentinel as it takes the existing one |

### Integration Points
- `offerOriginBatch` - reads the sender's `rib to` beside the peer's resolved owner.
- The owner resolution - answers none for a peer with `rib from disable`, and its published snapshot records why.
- `selectedDestinationForSession`, `selectedStatePeer` and `selectedRefreshPeer` - capture and project the learned-replay fact onto the UP state event and the received ROUTE-REFRESH event (design item 6).
- `bgp-adj-rib-in`'s `handleStructuredState` and `handleState` - read the learned-replay fact beside `ordinary-replay-owned`, before `replayDrivenElsewhere`, and skip `runPeerUpReplay`; `replayCommand` refuses such a target.
- `bgp-rib`'s state, refresh and `clear bgp rib out` paths - read the learned-replay fact and send such a peer nothing.
- The session's initial routing update (`sendInitialRoutes`) and the refresh answer - the direct record is sent from them.
- The final writer (`adjOutWrite.allow`) - marks a slot a direct route holds, holds back the RIB's selected write on it, records a displaced RIB route and hands its prefix back on a direct withdrawal, and holds back a direct withdrawal of a slot the RIB's route holds with no direct route there, recording the prefix for the caller.
- `withdrawBatchFromPeers` - reads the writer's record of held-back prefixes and answers `route.ErrWithdrawHeldForRIB`, its Info line and its per-peer counter, beside the per-connection `splitOnAdvertised` path it keeps.
- The reactor's refresh answer and its condition-flip rebuild - read each slot's stored sent receipt from the session's Adj-RIB-Out and carry it ("The receipt the reactor's own writes carry").
- The selected-write answer to the deciding process - gains the held-back disposition.
- The feature requirement check (`checkFlowSpecRequirements`) - reads a peer's `rib to` beside its reception grant (C-10).
- The bus validation (`applyCentralParticipantOverrides`, `parseSingleEndpointConfig`) - reads the `rib` block into the participant's bus block.
- `sourceGenerationCleanup` and the participant-exit event - read one answer for the exit disposition.
- The compiled delivery graph - holds a created peer's creator.
- `ScriptVersion.Detect` - the point where the wrapper states its disposition.
- The peer-up delivery loop (`onPeerStateChangeTo`) - records, for the session, the deciding process's acknowledgement, which is the fact an origin offer waits on. The whole notification's return (`Session.awaitPeerUpDeliveryReturn`) is not that fact (A-4).
- `Session.handleRouteRefresh` - where the reactor starts its own answer for a peer with `rib from disable` (C-14).
- `forwardRibClearOut` - asks the reactor to resend for the selected peers the RIB does not feed, and joins the two answers.
- `runExplicitReadvertisePass` - for a peer with `rib from disable`, rebuilds the direct rows from the direct record in place of `runRefeedLocalIfAvailable` (C-14).
- The session's record of an unfinished Begin (`selectedRefreshPending`) - gains the engine as a holder.
- `convertNeighborCreate` and `handleBgpPeerCreate` - carry the endpoints a creation grants (C-4).
- The display of a participant's effective bus entries (`provideImpliedBus`, `BuildImpliedParticipants`) - shows a created peer's grant on the creator's entry and on each named endpoint's, with the creation as its origin (AC-6, AC-21).
- `buildWrapperRunCommand` and `parsePluginArgs` - write and read the map from ExaBGP process name to endpoint name (C-4).
- `migrateProcesses` and `populateEndpointBusFilters` - write the `rib` lines of each script endpoint and the central entries of the converted peers (AC-8).
- The engine operation registry (`engineOps`) - holds the exit disposition operation.
- The selected-write result values (`rpc.SelectedRouteOutcome`) - gain the held-back value (C-12).

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Run the 9 `MP_UNREACH_NLRI` withdrawal cases under `le test exabgp api` | Each case passes: a non-unicast withdrawal from a script with `rib to disable` carries the attributes its command wrote, as `update-building.md` states for the direct rail | An IPv4 or IPv6 unicast withdrawal carries none, as the page states |
| AC-2 | Run the 3 multi-NLRI batch cases under `le test exabgp api` | The routes of one batch reach the peer in one UPDATE | A peer with `group-updates false` receives one UPDATE per NLRI, by its own setting |
| AC-3 | Run api-no-respawn and api-on-exit-v4-keep under `le test exabgp api` | The routes of a helper held to API 4 at run time stay advertised after it exits | A helper held to API 6, or whose endpoint carries `on-exit withdraw`, has its routes withdrawn |
| AC-4 | Run api-on-exit-configured under `le test exabgp api` | When the script exits, the configured route replaces the script's route with no withdrawal between them | None |
| AC-5 | Run api-fast and api-flow under `le test exabgp api` | A route announced twice in one batch is announced once and stays advertised | A withdrawal the script wrote is still sent |
| AC-6 | Run api-v6-vocabulary under `le test exabgp api` | The script deletes the peer it created and its later route is advertised. While the created peer exists, the display of the endpoint's effective bus entries shows it with the peer creation that granted it | A peer the script did not create, was not named for at its creation, and its `send > to` does not name stays refused |
| AC-7 | Run api-packets-receive in CI | The case passes, or its cause is established and fixed | None |
| AC-8 | `ze exabgp migrate` on a config with two neighbors and a process; the first neighbor sends a route | Every script endpoint and every converted peer carries `rib to disable` and `rib from enable`, both written, the migrated `bgp` block carries no RIB setting, the migration's warning names the lines and what they do, the script's routes reach its neighbor, and the second neighbor receives its own configured and script routes only | A peer with no `rib` block, written by hand, still receives learned routes under its export policy. Once the operator adds a peer that sends to the RIB, the RIB is the converted peers' owner and that peer's routes reach them, which keep `rib from enable`. Where an operator loads `bgp-adj-rib-in`, it stores nothing a converted peer sent, so its replay sends a converted peer no route of another (design item 9, AC-26) |
| AC-9 | A migrated peer whose session ends and comes back while its script still runs, and again after a script with `keep` exited, and a route refresh from the peer after the reconnect; then the same refresh on that config with one hand-written peer that feeds the RIB | The script's routes are sent again on the new session, by the reactor from the direct rail's record. In answer to the refresh they are sent again by `bgp-rib` from its sent history, between its own markers, a converted peer having no ordinary owner (A-1); and, once a peer feeds the RIB, by the RIB as the converted peer's owner, which re-sends the session's direct rows inside its own bracket (A-10) (`old-4.2/api-teardown` stays green) | A route the script withdrew, or lost at its exit without `keep`, whether the session was up or down when it exited, is not sent again |
| AC-10 | An API 4 helper whose endpoint carries `on-exit withdraw` exits | Its routes are withdrawn: the operator's leaf wins over the wrapper's statement | None |
| AC-11 | One origin offered twice at the same time to a peer that keeps selected output | The peer receives one announcement, and the route stays advertised | An offer with different attributes replaces the first and is sent |
| AC-12 | Functional test `update-text-sr-policy-addpath`: an add then a del sent as soon as the session is Established | The announcement and then the withdrawal reach the peer, each answered after it is written | An add toward a peer with no session is retained and answered with zero announcements. So is an add a plugin sends from inside its own peer-up handler, which does not wait |
| AC-13 | An `update text` announce from a producer with no `rib` block to a hand-written peer with no `rib` block | The route enters origin intake and is elected by the RIB, as today | None |
| AC-14 | A script with `rib to disable` runs `create neighbor` and announces to the created peer | The route reaches the created peer on the direct rail, exactly as written; the created peer carries its creator's `rib to disable` and `rib from enable`, no bus rule matching its path, so what it sends does not enter the RIB, no converted peer's owner changes and no session restarts (C-9, design item 8) | A bus rule on the created peer's path wins over its creator's lines. A peer the operator creates from the CLI has both lines `enable` |
| AC-15 | A reload that changes the `rib` lines of a running peer, then one that changes them on a running endpoint | The peer's session is re-established and the new session follows the new lines. The reload that changes the running endpoint's `rib to` is refused whole, naming the endpoint, the line and the restart of ze, and the running config is kept; one that changes only its `rib from` applies live (C-6) | A reload that changes the lines of a participant that is not running applies |
| AC-16 | A peer with no `rib` block takes prefix P from the RIB; a script with `rib to disable` announces P to it, then withdraws it | The script's route replaces the RIB's on the peer. While it stands, a new selection of P by the RIB is not sent to the peer and is answered to the RIB as held back, never as written. After the session ends and comes back, the script's route is the one standing for P, whichever of the RIB's write and the direct replay reached the new session first. On the withdrawal the peer is sent the RIB's current route for P, and no bare withdrawal of P. A second withdrawal of P by the script, whose slot the RIB's route then holds, is not written, and the script's command is answered with the warning `route.ErrWithdrawHeldForRIB`, naming the peer and P and that the RIB's route holds P, not with a bare done; an Info line names the peer and P, and the peer's own counter of such withdrawals counts it, while `route.ErrWithdrawWithheld` and `withheldCount` are not used for it (item 15 of "Documents departed from") | A peer whose RIB holds no route for P at the withdrawal is sent the withdrawal. At a new session the peer may be sent the RIB's route for P and then the script's. Under C-15's answer, when the hand-back request is not answered with done (no running owner, a command its owner does not register, an error answer, or a session that ended), the peer is sent the withdrawal of P and a warning is raised |
| AC-17 | A peer with `rib to disable` sends a route; a script subscribed to the peer's updates and a second peer fed by the RIB are running. Then the same line on a peer of a config where another peer carries a FlowSpec family, and on a peer of a config that redistributes BGP or writes an explicit `aigp` | The script receives the route; the RIB does not hold it and the second peer is not sent it. The config with the FlowSpec family is accepted (answer to C-10), so the migrated api-flow and api-broken-flow configs load | The config with redistribution of BGP or an explicit `aigp` is refused at commit, naming the feature, the peer and the `rib to` line |
| AC-18 | A script endpoint with `rib from disable` subscribes to updates | It receives no message whose sender is the RIB | Updates from the peers it subscribes to still reach it |
| AC-19 | A config writes a `rib` block inside a BGP peer's or group's `bus` block, or in the `bgp` block | The config is refused, naming the line and the `bus { participant <path> }` form that holds it | None |
| AC-20 | A peer with `rib from disable`, which holds a configured route, a default-originate route and a script's route of one family, sends a ROUTE-REFRESH for that family; then the operator runs `clear bgp rib out` for that peer. Then the same on a route-server client with `rib from disable` | Each time the three routes are sent again by the reactor, between a BoRR and an EoRR when Enhanced Route Refresh was negotiated, so the peer purges none of them at the EoRR, the default route included, and `clear bgp rib out` counts the peer and its routes in its answer. The route-server client is answered the same way, and its config is accepted | A route its script withdrew is not sent again, and a route the current export policy denies is withdrawn. A peer without Enhanced Route Refresh is sent the routes and no marker. A peer the RIB feeds is answered by the RIB alone, with one bracket. A route the route server forwarded to its client is not among the routes the reactor sends again, by Thomas's ruling (C-14). A prefix that the script and the peer's config both announce is sent as the script's route alone, never as the configured route written over it; the configured route is sent again only after the script withdraws its route, through `restoreConfigured` ("The receipt the reactor's own writes carry") |
| AC-21 | A script runs `create neighbor ... api <second process>`, and the second process's script then announces to the created peer | The route reaches the created peer, on the rail and with the message kinds the second endpoint's own lines give, and the display of the second endpoint's effective bus entries shows the peer with the creation that granted it | An endpoint the creation did not name stays refused, and no command grants the peer after its creation. A name that maps to no endpoint refuses the creation, naming it, and creates no peer |
| AC-22 | A config that loads `bgp-adj-rib-in` (through `bgp-rpki`, `bgp/pre-policy-rib`, or `bgp-rr` with the peer outside its clients) holds a peer A that has sent routes, FlowSpec rules among them, and a peer B with `rib from disable` and no explicit owner; B's session comes up, then the operator runs `request bgp adj-rib-in replay` for B | B receives no route learned from A at session up, from `bgp-adj-rib-in` or from `bgp-rib`, FlowSpec rules included, and its End-of-RIB is not held for a replay that does not run: `bgp-adj-rib-in` still reports the session ready. The replay command is refused, naming B and its `rib from` line, and sends nothing. B's configured routes and the routes a producer sent it are still sent | A peer without `rib from disable` is replayed as today. A client of `bgp-rs` or `bgp-rr` with `rib from disable` still receives what that owner forwards and replays (design item 2, C-14) |
| AC-23 | A migrated config to which one hand-written peer with no `rib` block is added, so that a peer sends to the RIB and the RIB resolves as every converted peer's owner; the script withdraws a non-unicast route and sends a group of routes to its converted peer | The withdrawal reaches the converted peer with the attributes its command wrote, and the group in one UPDATE: the script's own `rib to disable` keeps it on the direct rail toward a peer the RIB owns (design item 1). The case is red when the sender's line is not read: the withdrawal then leaves bare, and the group one NLRI at a time | A producer with no `rib` block toward the same peer is offered to origin intake and gets the RIB's shapes (C-3) |
| AC-24 | A config that declares `bgp-rib` and whose peers all carry `rib to disable` and `rib from enable` is checked by `ze config validate`, loaded at start and reloaded. Then the same config with the `rib` lines removed and a narrowed bus rule that keeps each peer's received updates from the RIB in their place. Then the first config with one more peer that has that narrowed rule and no `rib` line | The first config is accepted by all three, every peer resolves no ordinary owner, and a route a producer sends reaches the peer on the direct rail. The second is refused as today, with today's message ("has no complete source on this same instance") and fix line. The third is refused the same way, and the refusal names the peer that carries no `rib` line (design item 7) | A peer whose own `send` rules already leave the RIB none of its events is excused as today (`peerOptedOutOfProcess`). A peer with `rib to disable` and `rib from disable` is accepted and resolves none |
| AC-25 | A config whose peers all carry `rib to disable` and keep the RIB's destination grants. The operator runs `create bgp peer` for a peer with no bus rule on its path, then a reload that changes nothing, then `delete bgp peer` for it. Then a config whose only source is a dynamic group's template, with no member connected | After the creation each running peer is re-established, and on its new session both readers name the RIB: a producer with no `rib` block is offered to origin intake, and the UP state event says the peer has an ordinary owner. The reload restarts no session. After the removal the peers are re-established and have no owner. With the template alone, both readers name the RIB from the load (design item 8) | A peer a script with `rib to disable` creates carries that line, is no source and restarts no session (AC-14). A peer whose owner does not change keeps its session |
| AC-26 | A config that loads `bgp-adj-rib-in` through `bgp-rpki` holds a peer A with `rib to disable` and `rib from enable`, which has sent routes, and a peer B with the same lines; B's session comes up, then the operator runs `request bgp adj-rib-in replay` for B. Then the same config with `bgp/pre-policy-rib` naming A | B receives no route A sent, at session up or from the command, and the store holds no route of A. `bgp-rpki` runs with no refusal and reports no error for A's routes. The pre-policy view still shows what A sent (design item 9) | A peer with no `rib` line is stored and replayed as today. A script subscribed to A's updates still receives them. A peer with `rib to disable` inside the scope of `bgp-rr` or `bgp-rs` takes no rule and no refusal: the config loads, the owner forwards A's live updates, nothing of A is stored in the learned-route store, and so a client that comes up later is replayed nothing of A (design item 9, the table "Decisions of 2026-12-05") |

## Wiring Test

Test names marked new are planned. The existing cases are the fixtures that
fail today.

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A migrated config whose script endpoint and peer carry `rib to disable` and `rib from enable`, and a script that withdraws a non-unicast route | → | The migration's `rib` lines, the validator passing over a node that says `rib to disable` (design item 7), and `buildBatchWithdrawUpdate` on the direct rail. With design item 3 built, the case is red while the validator still refuses the migrated config, which then does not load. It proves that the script is direct, and not which mechanism made it so: with the peer-side cut of design item 3 no peer has an ordinary owner and the existing partition of `offerOriginBatch` leaves the script direct, and without the cut the RIB owns the peer and the script's own line keeps it direct (design item 1). Either of the two broken alone leaves the case green, so it is the proof of neither: the next row proves design item 1, and the row on `peer-rib-to-disable-feeds-scripts-only` proves the cut | `test/exabgp-compat/api/api-ipv6.ci` |
| A peer with `rib to disable` sends a route, while a script subscribed to its updates and a second peer the RIB feeds are running | → | The peer-side cut of the RIB's reception of the peer's received updates (design item 3) | new functional case `peer-rib-to-disable-feeds-scripts-only` in the plugin suite: red when the cut is not made, because the RIB then holds the route and sends it to the second peer (AC-17) |
| `ze config validate`, the start and a reload of a config that declares `bgp-rib` and whose peers all carry `rib to disable` and `rib from enable` | → | `validateDisseminationProcess` passing over a node that says `rib to disable`, reached through `validateDisseminationOnGraph` and through `Server.ResolveDisseminationOwners` (design item 7) | new functional case `rib-to-disable-on-every-peer-loads` in the plugin suite: red while the validator is unchanged, because the config is refused. Its second config makes the same cut with a narrowed bus rule and no `rib` line, and stays refused (AC-24) |
| The same migrated config with one hand-written peer that has no `rib` block, and a script that withdraws a non-unicast route | → | `offerOriginBatch` keeps a sender with `rib to disable` direct toward a peer the RIB owns (design item 1) | new functional case `api-direct-beside-rib-fed-peer` in the ExaBGP compatibility suite: red when the sender's line is not read, because the withdrawal then leaves bare (AC-23) |
| A script held to API 4 at run time exits | → | The wrapper's statement, the generation cleanup, `directOriginTable.endOwner` | `test/exabgp-compat/api/api-on-exit-v4-keep.ci` |
| A script runs `peer create` then `peer delete` | → | The creator recorded with the peer, the compiled graph, `PermitSenderPeer` | `test/exabgp-compat/api/api-v6-vocabulary.ci` |
| `send bgp * update text` add then del right after Established | → | The wait, before `OriginIntake`, on the deciding process's acknowledgement of the session's up state | `test/plugin/update-text-sr-policy-addpath.ci` |
| A session of a migrated peer ends and comes back | → | The direct rail's replay of `directOriginTable` at session up, with `bgp-rib`'s sent history no longer re-sending a direct row. A converted peer has no ordinary owner, so today the sent history alone brings the routes back: the case proves that the routes return, and `TestDirectRecordReplayedAtSessionUpAndRefresh` with `TestSentHistoryReplayLeavesDirectRowsToReactor` proves which of the two sent them | `test/exabgp-compat/old-4.2/api-teardown.ci` |
| `ze exabgp migrate` on a two-neighbor config | → | The migration writes the `rib` lines; the RIB takes nothing from the peers, is the owner of none, and so sends them nothing | new functional case `migrated-peers-exchange-no-learned-route` in the ExaBGP compatibility suite |
| A `rib to disable` script announces then withdraws a prefix the RIB also sends | → | The final writer's record of the displaced RIB route, the hand-back to the RIB's selected writer | new functional case `direct-route-hands-prefix-back-to-rib` in the plugin suite |
| A peer with `rib from disable` sends a ROUTE-REFRESH | → | `handleRouteRefresh`, the reactor's answer from the peer's configured routes and the direct record | new functional case `refresh-on-peer-rib-does-not-feed` in the plugin suite |
| A script runs `create neighbor ... api <second process>` | → | The wrapper's name map, the granted endpoints recorded with the peer, the compiled graph | new functional case `api-create-neighbor-api-second-process` in the ExaBGP compatibility suite |
| A peer with `rib from disable` comes up on a config that loads `bgp-adj-rib-in` | → | The learned-replay fact on the UP state event, `bgp-adj-rib-in`'s state handlers, `replayCommand` | new functional case `adj-rib-in-no-replay-to-rib-from-disable` in the plugin suite |
| The operator runs `create bgp peer` on a config whose peers all carry `rib to disable` | → | The settings owners resolved again at the creation, over the running peers and the templates, and the session-restart decision (design item 8) | new functional case `owner-agrees-after-run-time-creation` in the plugin suite: red today, because a producer with no `rib` block stays on the direct rail toward a peer whose state event names the RIB as its owner (AC-25) |
| A peer with `rib to disable` sends routes on a config that loads `bgp-adj-rib-in` through `bgp-rpki`, and a second peer comes up | → | The fact on the UP state event, and the store taking nothing from the peer (design item 9) | new functional case `adj-rib-in-stores-nothing-from-rib-to-disable` in the plugin suite: red today, because the second peer is replayed the first peer's routes (AC-26) |
| A reload that changes a running script endpoint's `rib to` | → | `RefuseChangedDeclarations` comparing the endpoint's `rib to` (C-6) | new functional case `reload-refuses-changed-endpoint-rib-to` in the reload suite: red today, because the reload is accepted (AC-15) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRIBBlockCompilesIntoParticipantFilter` (new) | The `rib` block on an endpoint and on a central participant entry compiles into the participant's filter, both directions default `enable`, and the schema offers no `rib` block on a BGP node (AC-19) | |
| `TestOwnerResolutionAnswersNoneForRIBFromDisabledPeer` (new) | Entered through `resolveDisseminationSettings` for the load, so that the validator runs first, and through the peer's owner snapshot for the live graph. Every resolution of the ordinary owner of a peer with `rib from disable` answers none. So does every resolution on a config whose peers all say `rib to disable`, which the validator accepts (design item 7). One peer without the line gives each peer with complete destination grants its owner, and at load so does a dynamic group's template without the line | |
| `TestDisseminationValidatorTakesRIBToDisableAsOptOut` (new) | Entered through `Server.ResolveDisseminationOwners` and through `validateDisseminationOnGraph`. A graph whose peers keep a process's destination grants, and whose received updates a narrowed bus rule keeps from that process, with no `rib` line, is refused with today's message and fix line. The same graph with `rib to disable` on every peer in place of the narrowed rule is accepted, and each peer resolves none. With the line on every peer but one, which keeps the narrowed rule, it is refused, and the refusal names that peer. A peer with the line that grants no destination send is not refused for its incomplete source grants, a peer `peerOptedOutOfProcess` excuses is still excused, and a process that claims its role explicitly is still refused on a peer with the line when a narrowed bus rule cut that process's source (AC-24) | |
| `TestDisseminationSettingsPreservesUnreadDynamicSources` (existing, not edited) | Its destination carries no `rib` line, so the removal of its only source is still refused. It stays green with design item 7 built, and goes red if the validator stops refusing a source lost with no `rib` line | |
| `TestOfferOriginBatchKeepsRIBToDisabledSenderDirect` (new) | A sender with `rib to disable` stays on the direct rail toward a peer the RIB owns, where a sender without the line is offered to origin intake; a peer with no ordinary owner stays direct for every sender | |
| `TestDirectRecordReplayedAtSessionUpAndRefresh` (new) | A new session of any peer, and the route refresh of a peer with `rib from disable`, are sent the routes `directOriginTable` holds for the peer, and none it no longer holds (AC-9, AC-20) | |
| `TestDirectWithdrawalHandsPrefixBackToRIB` (new) | A direct withdrawal of a slot that displaced a RIB route sends the RIB's route, never a bare withdrawal (AC-16) | |
| `TestSelectedWriteHeldBackOnDirectHeldSlot` (new) | A selected announce that meets a slot a direct route holds writes nothing and is answered as held back; at a new session the direct route stands whichever of the two writes lands first; a direct withdrawal of a slot the RIB's selection holds writes nothing and is answered with `route.ErrWithdrawHeldForRIB`, logged on its own Info line and counted on its own per-peer counter, while `route.ErrWithdrawWithheld` and `withheldCount` stay unchanged; a direct withdrawal of an empty slot on an armed connection is written (AC-16) | |
| `TestWithheldAndHeldForRIBAnswersStayDistinct` (new) | One withdrawal fanned out to a peer whose session advertised nothing and to a peer whose slot for the prefix the RIB's route holds is answered with both warnings, each naming its own peer; the update command, the announce registry and `withdrawDirectOrigin` take the new sentinel as they take the existing one (AC-16) | |
| `TestFlowSpecRequirementSkipsRIBToDisabledPeer` (new) | A config with a FlowSpec peer and `rib to disable` on a peer is accepted, and the same line with redistribution of BGP or an explicit `aigp` is refused, naming the feature (AC-17) | |
| `TestExitDispositionPrecedence` (new) | The operator's leaf wins, then the process's last statement, then withdraw; a restart starts with none | |
| `TestExitDispositionReadByBothCleanups` (new) | The reactor cleanup and the participant-exit event read the same answer | |
| `TestMigrateWritesRIBLinesAndOnExitAsWritten` (new) | The migration writes `rib to disable` and `rib from enable` on every script endpoint and converted peer, never `rib from disable`, nothing in the `bgp` block, `on-exit` as the ExaBGP config wrote it, and nothing for a pinned API 4 | |
| `TestCreatedPeerIsInCreatorSendScope` (new) | The compiled graph adds a created peer to the targets of its creator and of each endpoint its creation named, and to no other participant's; a creation that names no endpoint grants the creator alone, and one that names an unknown endpoint creates no peer (AC-6, AC-21) | |
| `TestOfferOriginRepeatJoinsInFlightOffer` (new) | One origin offered twice at once yields one announcement and no withdrawal (AC-11) | |
| `TestOfferOriginWaitsForOwnerPeerUpDelivery` (new) | An offer toward an Established session waits for the deciding process's acknowledgement of the up state, an ended session releases it, and an offer from the process whose own delivery is running does not wait (AC-12) | |
| `TestReloadRIBLineChange` (new) | AC-15, under the C-6 answer | |
| `TestReactorAnswersRefreshForPeerRIBDoesNotFeed` (new) | A ROUTE-REFRESH from a peer with `rib from disable` is answered by the reactor with the peer's configured routes, its default-originate route included, and its direct record, as replays under the current export policy, between a BoRR and an EoRR when negotiated, a peer with an explicit owner included; each re-sent route keeps its slot's owner and revision because it carries the slot's stored sent receipt, and a route whose slot holds none is sent under a fresh receipt; a peer the RIB feeds gets no answer from the reactor (AC-20) | |
| `TestReadvertisePassRebuildsDirectRowsForRIBFromDisabledPeer` (new) | A condition flip on a peer with `rib from disable` rebuilds its direct rows of each candidate family from the direct record, carrying each slot's stored sent receipt with no replay marker, revision advanced and owner kept, and asks `bgp-rib` for no `refeed-local`; a peer the RIB feeds still gets `refeed-local` (C-14) | |
| `TestSentHistoryReplayLeavesDirectRowsToReactor` (new) | On a peer with no ordinary owner that keeps `rib from enable`, `bgp-rib`'s peer-up replay re-sends its other sent rows and no direct row, and its refresh answer replays the sent history as today (A-1, A-7) | |
| `TestStateProjectionCarriesLearnedReplayFact` (new) | An UP of a captured session of a peer with `rib from disable` carries the learned-replay fact to every recipient, on the typed, JSON and text forms, and a received ROUTE-REFRESH carries it too; a peer with an explicit owner and the line carries it with `ordinary-replay-owned` false; a peer without the line, a DOWN and an uncaptured session carry none (AC-22) | |
| `TestAdjRIBInSkipsReplayForRIBFromDisabledPeer` (new) | On both delivery forms, an UP carrying the learned-replay fact runs no stored-route and no FlowSpec replay whatever the claims and unheld roles say, and still reports the session ready; the same UP without it replays as today; `request bgp adj-rib-in replay` refuses a target whose session carries the fact, naming the peer and the line (AC-22) | |
| `TestWrapperMapsAPINamesToEndpoints` (new) | The wrapper turns each `api` name of `create neighbor` into its endpoint through the map of its run line, and refuses a name the map does not hold (AC-21) | |
| `TestOwnersResolvedOverOneNodeSet` (new) | Entered through the creation and the removal of a peer and through a reload. The settings owner and the owner a session captures are the same answer for every running peer: after a creation that adds the first source, after its removal, after a reload whose file does not declare the created peer, and on a config whose only source is a dynamic group's template with no member. A peer whose owner changes is marked for re-establishment, and one whose owner does not change keeps its session (AC-25) | |
| `TestCreatedPeerCarriesCreatorRIBLines` (new) | A peer created by an endpoint with `rib to disable`, with no bus rule on the new peer's path, compiles with that line and is no source; a bus rule on its path wins; a peer created with no creating endpoint has both lines `enable`; a restore of created peers keeps the lines, and the saved peer set writes them as the peer's central entry (AC-14) | |
| `TestStoreTakesNothingFromRIBToDisabledPeer` (new) | On both delivery forms, an UP that carries the fact that the peer's routes stay out of the RIB makes `bgp-adj-rib-in` store, replay and serve nothing of that peer and ignore a validation decision that names it, while the pre-policy view still records it; a peer without the fact is stored as today (AC-26) | |
| `TestReloadRefusesChangedEndpointRIBTo` (new) | A reload that changes the `rib to` of an endpoint the daemon runs, external or compiled-in, is refused whole and names the endpoint, the leaf and the restart of ze; a change of its `rib from` alone, and a change on an endpoint that does not run, are accepted (AC-15) | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| none | The design adds no numeric input: `rib to` and `rib from` are two enumerations (`enable`, `disable`), the exit disposition is a third (`keep`, `withdraw`), and the endpoints a creation grants are names | N/A | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| The 18 failing cases | `test/exabgp-compat/api/` | Each ExaBGP script reads and sends what it did against ExaBGP | |
| `api-teardown` | `test/exabgp-compat/old-4.2/api-teardown.ci` | A script's routes come back after a session ends | |
| `api-refresh-on-converted-peer` (new) | the ExaBGP compatibility suite | AC-9's refresh legs, with Enhanced Route Refresh negotiated. First, A-1: a converted peer, which has no ordinary owner, reconnects, then sends a ROUTE-REFRESH, and is sent its script's routes and its configured routes again inside one bracket by `bgp-rib`'s sent-history refresh, so it purges none at the EoRR. Second, A-10: the same on that config with one hand-written peer that feeds the RIB, where the RIB answers as the converted peer's owner | |
| `api-direct-beside-rib-fed-peer` (new) | the ExaBGP compatibility suite | AC-23: a script with `rib to disable` stays on the direct rail toward a converted peer the RIB owns | |
| `update-text-sr-policy-addpath` | `test/plugin/update-text-sr-policy-addpath.ci` | Ze's own API announces and withdraws right after Established | |
| `migrated-peers-exchange-no-learned-route` (new) | the ExaBGP compatibility suite | A migrated neighbor receives nothing another neighbor sent | |
| `api-on-exit-v4-withdraw-leaf` (new) | the ExaBGP compatibility suite | AC-10 | |
| `api-create-neighbor-direct` (new) | the ExaBGP compatibility suite | AC-14 | |
| `direct-route-hands-prefix-back-to-rib` (new) | the plugin suite | AC-16 | |
| `peer-rib-to-disable-feeds-scripts-only` (new) | the plugin suite | AC-17, AC-18 | |
| `refresh-on-peer-rib-does-not-feed` (new) | the plugin suite | AC-20 | |
| `api-create-neighbor-api-second-process` (new) | the ExaBGP compatibility suite | AC-21 | |
| `adj-rib-in-no-replay-to-rib-from-disable` (new) | the plugin suite | AC-22: a peer with `rib from disable` on a config with `bgp-rpki` receives no route another peer sent, and `request bgp adj-rib-in replay` for it is refused | |
| `owner-agrees-after-run-time-creation` (new) | the plugin suite | AC-25 | |
| `adj-rib-in-stores-nothing-from-rib-to-disable` (new) | the plugin suite | AC-26 | |
| `reload-refuses-changed-endpoint-rib-to` (new) | the reload suite | AC-15: a reload that changes a running script's `rib to` is refused and names the restart | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| The ExaBGP compatibility suite in proof mode | `test/exabgp-compat/` | ExaBGP at the pinned commits | Each recorded frame is what ExaBGP sends for the same script | |
| `refresh-rib-from-disable` (new) | the interop suite | FRR | After an inbound soft clear on FRR, which sends Ze a ROUTE-REFRESH (Facts row of `update-building.md`), Ze sends the family's routes again (AC-20). Owed before the scenario is written: the FRR output that shows a re-sent UPDATE arrived, read in FRR's source at the version the lab runs | |

## Risks & Assumptions

| ID | Assumption | Basis | If wrong | Validated by | Status |
|----|-----------|-------|----------|--------------|--------|
| A-1 | The engine accepts `bgp-rib`'s SENT-history replay, at session up and on a route refresh, on a peer with no ordinary owner while `bgp-rib` keeps its grants | `selectedStatePeer` (`bgp/server/selected_state.go`) projects no selected destination when the peer has no owner, and `handleStructuredState` then takes the replay branch; `process-protocol.md`: "SENT replay keep their existing paths". Read on 2026-12-04. Session up: `replayRoutesWithCursorContext` sends each stored group as an initial-replay batch; `originBatchEligible` keeps such a batch off origin intake whatever the peer's owner; `initBatchOwner` gives it `adjOutInitial`, and the final writer's check of that authority (`session_ownership.go`) reads the session, its initial-replay token and the owed End-of-RIB, never an owner. `establishedPeerInfo` reports the token while the initial sync owes its End-of-RIB or the replay fence is up; the setter of that flag was not read. Refresh: `handleRefreshStructured`, `queueSelectedRefresh` and `replayLegacyRefresh` replay the sent inventory of a destination that is not eligible, and `handleReplayOffer` classifies a local row with `classifyLocalReplaySource`. Only `handleReplayRenew` asks for a configured exporting owner (`resolveExportOfferOwner`), and it refuses a peer that has none. Under this design the assumption covers a peer with no ordinary owner that keeps `rib from enable`, such as a route-server client written by hand, and every converted peer of a migrated config, where no peer sends to the RIB: its direct routes are replayed at session up by the reactor, and its refresh is answered from the sent history. A converted peer leaves the assumption once a peer feeds the RIB (A-10); a peer with `rib from disable` is sent nothing by `bgp-rib`, and its direct routes are replayed and refreshed by the reactor | Such a peer loses at a reconnect the sent rows `bgp-rib` still replays for it, the routes its explicit owner forwarded among them, or its route refresh is answered with nothing; the direct routes are not affected, because the reactor replays them on every peer | `TestSentHistoryReplayLeavesDirectRowsToReactor` (new), on a peer with no ordinary owner that keeps `rib from enable`. The first leg of `api-refresh-on-converted-peer` (new) validates the refresh on a converted peer after a reconnect (AC-9). `old-4.2/api-teardown` and AC-20 exercise the reactor's replay and do not validate A-1 | Verified by reading for session up. Read on 2026-12-05 for the rows a refresh finds (third Facts row of `rib-transition.md`): `handleSentStructured` records the row of a direct route at its first announce, the DOWN branch of `handleStructuredState` removes no sent row, and `replayLegacyRefresh` takes the whole family inventory (`collectRibOutRoutes`) with no test of the session that wrote a row, so the refresh of a converted peer after a reconnect finds its script's rows whether or not the reactor's replay at session up recorded them again. Read for a refresh up to the source classification: `classifyLocalReplaySource` names a local row a direct one only while its contribution in the direct record is current, and names it configured or other local otherwise. It drops nothing itself, and what the offer then does with a row that is no longer a current direct contribution, the row of a route its script lost while the session was down (A-7), was not read: the rest of the replay offer and its commit were not read, and a renew toward a peer with no owner is refused |
| A-2 | A migrated two-neighbor config re-advertises learned routes today | K-5. Read on 2026-12-04: `learnedExportAbsences` withholds learned routes from an IBGP peer of an ordinary owner only while the peer has no export policy, and the migration writes `final accept` on every migrated peer (`migrate.go`). `selectedDispatch.publish` was not read | AC-8's second half proves nothing new, and K-5 leaves the argument for the peer placement | A functional run with two mock peers before the fix | Not settled by reading: the run is owed |
| A-3 | Cluster 4's cause is the receipt replacement | The cluster's frames. Read on 2026-12-04: `issueOriginal` invalidates the current receipt of the same key, which cancels the first call's context (`beginOriginCall`); `selectedDispatch.originIntake` then removes the origin it had admitted, and `compensateOriginIntake` sends a withdrawal of the same receipt; `joinOriginPredecessors` makes the second offer wait for both | The repeat-offer fix misses, and AC-11 stays red | The reactor test the cluster names | Verified by reading. That the two commands of the batch overlap comes from the CI bridge log and was not re-read; the test is still owed, as AC-11's red |
| A-4 | The reactor can tell, per session, that the up state was delivered to the deciding process | `plugin-system.md`, "Peer-up barrier": each delivery result is awaited. Read on 2026-12-04: `Session.awaitPeerUpDeliveryReturn` reports that the whole notification returned, which `startEstablishedSession` records when `announceEstablished` returns, a refused or failed delivery included. Each process's result exists only on the delivery goroutine (`onPeerStateChangeTo`), which records an acknowledgement in the reactor for a plugin that declares the peer-up barrier alone (`sessionPluginReadiness.AcknowledgePeerUp`), and `bgp-rib` declares none. `bgp-watchdog` announces from inside its peer-up handler (`handleStateUp`), so a wait on the whole notification would wait on itself | The hold needs the RIB to report admission instead | Reading `peer_up_delivery.go`; AC-12 | Refuted as written: the reactor knows the whole notification returned, never the deciding process's delivery. The Design section now states the record the delivery loop adds and the rule for an offer made from inside a handler. The order of delivery between the deciding process and a plugin that announces from its handler was not read |
| A-5 | The plugin config tells an unwritten `on-exit` from a written `withdraw` | `plugin.PluginConfig.OnExit` is empty or a word; `canonicalOnExit` maps empty to withdraw. Read on 2026-12-04: `parseSingleEndpointConfig` sets `OnExit` only for a written, non-empty leaf, read with `Tree.Get`, and `ApplyDefaults` fills a map, never the tree | Rule 1 of the run-time statement needs the leaf's YANG default removed | Reading the config extraction | Verified by reading, one leg unread: whether the tree handed to `ExtractPluginsFromTree` can carry a filled default |
| A-6 | The three cluster 2 cases migrate with `group-updates` true | ExaBGP's default. Read on 2026-12-04: `api-group.conf` and `api-group-inline.conf` write `group-updates true`; `api-attributes-path.conf` writes none, the migration copies the leaf only when it is written (`migrate.go`), and the leaf defaults to true (`ze-bgp-conf.yang`) | Their fixtures expect a split, and cluster 2 has another cause | Reading the three migrated configs | Verified |
| A-7 | A script that exits without `keep` while its peer has no session leaves no row for the next session to replay | Found on 2026-12-04 while reading for A-1. `endDirectOriginOwner` withdraws through `writeWithdrawNLRIBatch`; `peerWithdrawArmed` withholds a direct withdrawal from a peer whose connection advertised nothing; the session-up replay checks no direct contribution, because `classifyLocalReplaySource` is reached from the refresh's replay offer alone. What then removes the row from `bgp-rib`'s sent history was not found | The next session of a migrated peer is sent a route its script lost at exit, against AC-9's survivor | Reading `writeWithdrawNLRIBatch` toward a peer with no session and the sent-event handling of `bgp-rib`; a case of AC-9 in which the script exits while the session is down | Answered by the design of 2026-12-04, still to prove: the session-up replay of direct routes now reads `directOriginTable`, from which an exit without `keep` removes the route whether the session is up or not; AC-9's survivor proves it |
| A-8 | As first written: a direct replay after the RIB's at session up leaves the direct route standing on a prefix both hold. As revised: with the slot rule of design item 5, the direct route stands whichever of the two writes reaches the new session first, and the peer is not sent one direct route twice | Read on 2026-12-04 in `adjOutWrite.allow` (`session_ownership.go`), `initBatchOwner` (`reactor_api_batch.go`), `beginAdjOut`, `sendInitialRoutes` and `startEstablishedSession`, and `handleStructuredState` (`plugins/rib/rib.go`). An initial replay (`adjOutInitial`) is refused on a populated slot. A direct announce is an originated write with no authority and takes the slot whoever held it. The selected announce branch makes no test of who holds the slot and records its own owner. A new session starts with an empty table. The initial routing update waits for the peer-up notification to return, so a plugin's handler writes come before Ze's own table, and an ordinary destination replays its current selection through its worker, at no fixed point against that update | AC-16 breaks at a reconnect, or the peer is sent a direct route twice | `TestDirectRecordReplayedAtSessionUpAndRefresh`, `TestSelectedWriteHeldBackOnDirectHeldSlot`, AC-16 across a reconnect | Refuted as first written, by reading: a direct replay written as an initial replay after the RIB's is refused on the populated slot, and under any authority a selected write that lands after it takes the slot, so no order of the two replays keeps the direct route. The Design section now states the slot rule and the authority of the replay (C-12). Verified by reading for the three authorities as they stand today. Read on 2026-12-05: `writeSelected` (`selected_flush.go`) checks that its selection is current and its revision (`work.current`, `selectedCurrent`, `checkSelectedRevision`) and then the export policy, and as far as its opening shows makes no test of who holds the slot before its items reach the final writer; the body of `checkSelectedRevision` was not read. `drainAndCloseQueueGate` (`peer_initial_sync.go`) sends each queued announce that is not marked retired through the session's own send. Not read: the authority that send carries, and so whether the duplicate check withholds the second copy of a direct announce that is both in the record and in the queue. The read that settles it is the `PeerOpAnnounce` case of that function down to its write, with `holdsLocal`, in phase 2; the rule itself is proved by AC-16. What the writer does today for the three announcements is the second Facts row of `update-building.md` |
| A-9 | Nothing but the peer's configured routes, its default-originate routes included, and the direct record writes into the table of a peer that has `rib from disable` and no explicit owner, no forwarded and no replayed write included, so the reactor's bracket covers the whole family | By design the RIB sends such a peer nothing, `bgp-adj-rib-in` runs no automatic replay for it and refuses it as the target of its operator replay (design item 6), and every producer's route toward a peer with no ordinary owner takes the direct rail (`offerOriginBatch`), which records it. The initial routing update writes the static routes and then the default-originate routes, both with the config-static flag (`sendInitialRoutes`, `sendDefaultOriginateRoutes`, read on 2026-12-04), and the reactor's answer writes both, so a default route is inside the bracket. Read on 2026-12-04: the three writers of a refresh marker and both answers of `bgp-rib` (third Facts row of `update-building.md`) | A route left out of the bracket is purged by the peer at the EoRR (RFC 7313 Section 4) | Enumerating every write that reaches the final writer toward such a peer, by kind, and showing each is in the two sets, stopped by design item 6, or an explicit owner's: configured and default-originate (in the bracket); direct (in the bracket); selected (none, the peer having no ordinary owner); forwarded, meaning a cached UPDATE sent with `send bgp <selector> cached <id>` and the live forward of a route server or reflector, by any process whose send rules reach the peer; and replayed, meaning every relay of stored routes (`RelayStoredRoute`): `bgp-adj-rib-in`'s automatic replay and its operator command, an explicit owner's page relay (`replay-routes`, `replay-path`), and `bgp-rib`'s sent-history replay. A forwarded or replayed write from a process that is not the peer's explicit owner is the case the check exists to find. AC-20 and AC-22 with Enhanced Route Refresh negotiated | Not validated. The replayed writes of `bgp-adj-rib-in` and `bgp-rib` are closed by design item 6, read on 2026-12-05 for `bgp-adj-rib-in`'s two state handlers and its operator command. The forwarded writes were not enumerated: a cached-UPDATE forward toward such a peer by a process that is not its explicit owner was not looked for, and the callers of the final writer were not listed. If one exists, its routes are outside the bracket, and the "What is sent" row and item 13 name it as they name an explicit owner's forwards. A peer that also has an explicit owner is outside the assumption: the routes its owner forwards are written into its table and are not in the reactor's bracket, and Thomas ruled on 2026-12-04 that such a peer gets that answer anyway, with no rule of its own (C-14, R-6) |
| A-10 | On a converted peer the RIB owns, which a converted peer is once a peer feeds the RIB and is not as the migration writes the config (A-1 covers that case), `bgp-rib`'s answer to a ROUTE-REFRESH and its `clear bgp rib out` resend re-send the routes a script sent the session on the direct rail, inside the RIB's own bracket, although the RIB's selection for that peer is empty | Read on 2026-12-05: `queueSelectedRefresh` hands an eligible destination's refresh to the selection worker (`requestRefresh`) and no other; `replayConfiguredSent` runs after the selected receipts and before the EoRR, over the rows `configuredForSession` keeps, which are every config-static or direct (not selected) local-origin SENT row of the captured session; third Facts row of `update-building.md`. Found when the migration's `from` line became `enable`: until then a migrated peer was answered by the reactor | A migrated peer that asks for a refresh is not sent its script's routes again, and with Enhanced Route Refresh it purges them at the EoRR (RFC 7313 Section 4) | AC-9's refresh leg, with Enhanced Route Refresh negotiated: the functional case `api-refresh-on-converted-peer` (new) | Read for the selection of the rows and the phase's place in the bracket. Read on 2026-12-05 (third Facts row of `rib-transition.md`): `configuredForSession` keeps a row only when its session is the current one, and `handleSentStructured` changes no row for a sent event that carries the replay marker. The assumption therefore holds on one condition, which design item 4 states: the reactor's replay of a direct route at session up is written as a direct announce whose sent event carries no replay marker, so that `bgp-rib` records the row again with the new session. Written as a replay, the row would keep the session of its first announce and the Configured phase would leave it out. Read on 2026-12-05 for the marker: the reactor's own writers of configured and default-originate routes (`peer_static_wire.go`, `peer_initial_sync.go`), the policy reload and the selected flush pass `ReplayNone`, and `session_write.go` turns a write into a refresh replay in one place (`effectiveReplayKind`), whose condition was not read. A batch carries its own replay fields, and for a direct announce `initBatchOwner` finds neither `InitialReplay` nor `SentOwnerMessage` set. Not read: that the worker reaches the Configured phase when the selection for the family is empty; the path that sends such a row without a replay transaction. The run that settles both is the second leg of `api-refresh-on-converted-peer` |

| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Closed on 2026-12-04: Thomas answered C-1 and C-2, and moved the switch to the bus the same day | - | - |
| R-2 | A migrated config that an operator later turns into a router takes no route from its converted peers into the RIB, because each carries `rib to disable`. Once the operator adds a peer that sends its received updates to the RIB, the RIB is the owner of every converted peer, because each keeps `rib from enable`, and sends them what it selects: that peer's routes under each converted peer's export policy, and the local-origin routes of every producer that keeps `rib to enable`. Until such a peer exists the RIB owns no converted peer, and a producer that keeps `rib to enable` reaches them on the direct rail (first Facts row of `rib-transition.md`) | The operator sees the RIB hold nothing a converted peer sent, or a converted peer receive routes ExaBGP never sent it | Both `rib` lines are written in the config, `from enable` included although it is the default, and the migration's warning names them and what they do (AC-8) |
| R-3 | The hand-back of consequence 1 needs the RIB to send its route for a prefix it believes already sent, which no path does today | AC-16 red | The final writer's record of the displaced route is the trigger; the RIB's selected writer sends its current winner for that prefix as a fresh write. The request that carries the hand-back is the bound `request bgp rib refresh-selected` with an optional prefix argument, and an answer other than done makes the reactor write the withdrawal it held back (C-15, decided on 2026-12-05) |
| R-4 | The held-back answer is a new disposition of a selected write, which crosses the plugin protocol: a deciding process that does not know it could read it as a failure and retry | A RIB-fed peer with a direct route shows repeated selected writes for one prefix | The disposition is added to the protocol's result values with its page, `bgp-rib` treats it as settled, and a deciding process outside the tree meets it only when a producer with `rib to disable` holds a slot toward a peer it feeds and it selects a route for the same prefix. Every migrated script is such a producer, but as the migration writes the config no deciding process feeds a converted peer, so a migrated config meets it only once a peer feeds the RIB |
| R-5 | The slot rule adds a check on the path of every selected write | A drop in the selected-output rate in the existing benchmarks | The mark is one field of the slot the writer already reads under the same lock; no lookup in the direct record is made on that path |
| R-6 | The reactor's refresh bracket leaves a route out, and the peer purges it at the EoRR | A peer with `rib from disable` loses a route after it asked for a refresh | On a peer with no explicit owner the reactor's two sets are the whole table (A-9), and AC-20 proves the bracket holds both. On a peer that also has an explicit owner, a route-server client, the routes the owner forwarded are outside the bracket and may be purged until the owner forwards them again. That is accepted by Thomas's ruling, voice-transcribed: "ExaBGP cannot be a valid route server. So, don't worry about trying to make it work with Ze because it doesn't work with EXABGP" (C-14). No rule of its own and no refusal at commit is added for it |
| R-7 | A direct producer toward a peer the RIB owns is a combination no config ran before: until `a27a951239` (2026-11-18) the RIB was no peer's ordinary owner. The 18 cases do not run it: a converted peer of a migrated config has no ordinary owner, which is the peer the direct rail served until that commit and the peer the per-cluster evidence was read for. A migrated config reaches the combination once a peer feeds the RIB | The case of AC-23 fails where the 18 cases pass, for a write the RIB's worker made on the same session or for a direct-rail function that tests the peer's owner | The final writer's admission of a direct write is read for any slot (Facts rows of `update-building.md`), and the slot rule keeps the RIB off a slot a direct route holds. `api-direct-beside-rib-fed-peer` is the proof, and each function of the per-cluster table is read again for a peer with an ordinary owner in phase 2 |

## Design presentation

### What changes

Each bus participant may say whether it sends to the RIB and whether it
receives from it, both on by default; the `bgp` block gains nothing. A script
that sends past the RIB reaches its peer exactly as written, and a peer
whose routes stay out of the RIB gives the RIB nothing to send on.
`ze exabgp migrate` writes `rib { to disable; from enable; }` on every script
and every peer it converts. No migrated source feeds the RIB, so the RIB has
nothing of its own to send a converted peer, which is sent only what is
announced to it, as an ExaBGP neighbor is. The `from enable` line is written
so that the operator sees the switch, and it matters once the operator adds
a source that feeds the RIB, which in the code is a peer, or a dynamic
group, that sends the RIB its received updates (first Facts row of
`rib-transition.md`). The 18 cases
get back the bytes and the
lifetimes they record on the direct rail's existing builders, which they
reach through the existing choice of rail: with no peer that sends to the
RIB, a converted peer has no ordinary owner. For that config to load, the
check that runs before an owner is resolved stops refusing a peer that
says `rib to disable`. Today it refuses every config whose peers accept
the RIB's output while nothing feeds the RIB, and it still refuses one in
which the feed was cut by a bus rule with no `rib` line. Choosing that rail from the
sender's line is new work, which a migrated config needs once a peer feeds
the RIB. A peer on which an operator writes
`rib from disable` takes nothing from the RIB: neither `bgp-rib` nor the
store of learned routes that `bgp-adj-rib-in` keeps sends it anything. A peer
that says `rib to disable` sends that store nothing either, so adding a
plugin that loads it to a migrated config moves no route between converted
peers. A peer a script creates carries the script's `rib` lines. A running
peer has one owner, resolved again when a peer is created or removed, and a
peer whose owner changes is re-established. A reload that changes a running
script's `rib to` is refused and names a restart. The direct rail sends a new
session the routes its record holds, and a direct route that displaced the
RIB's gives the prefix back to the RIB when it is withdrawn. A script keeps its routes at exit when ExaBGP would, because
the wrapper tells the engine once it knows the script's API. A script can
address the peer it created, and so can each script the creation named. A
peer with `rib from disable` is answered by the reactor when it asks for a
route refresh. Ze's own API, which stays on the RIB path, no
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
8. A peer on which an operator wrote `rib from disable` sends a
   ROUTE-REFRESH for a family in which a script announced a route. Before,
   with the `rib` lines alone: no answer, because the RIB sends that peer
   nothing and the reactor answers no refresh. After: the peer's configured
   routes and the script's routes of that family, between a BoRR and an
   EoRR when Enhanced Route Refresh was negotiated. A converted peer keeps
   `rib from enable`, has no ordinary owner, and is answered from
   `bgp-rib`'s sent history, as such a peer is today.
9. `create neighbor 127.0.0.9 ... api second` from one script, then an
   announce to 127.0.0.9 from the script of the process `second`. Before:
   refused, because the second endpoint's `send > to` does not hold the
   peer. After: sent.
10. A peer with `rib from disable` comes up on a config with `bgp-rpki`,
    while another peer has sent routes. Before: `bgp-adj-rib-in` replays
    every one of them to it at session up. After: it is sent none, and
    `request bgp adj-rib-in replay` for it is refused, naming the line.
11. A config whose peers all carry `rib to disable` and `rib from enable`,
    as the migration writes it. Before, with the `rib` lines alone: refused
    at load and at reload, "has no complete source on this same instance".
    After: it loads, and each peer has no ordinary owner. The same cut made
    by a narrowed bus rule with no `rib` line is refused before and after.
12. A script with `rib to disable` runs `create neighbor 127.0.0.9 ...` on a
    migrated config, and 127.0.0.9 sends a route. Before, with the `rib`
    lines alone: the route enters the RIB, the created peer is the config's
    first source, and each converted peer that reconnects is told the RIB
    owns it while its script still writes to it directly. After: the
    created peer carries the script's `to disable`, its route stays out of
    the RIB, and no converted peer changes owner.
13. An operator adds `bgp-rpki` to a migrated config with two neighbors,
    and the first sends a route. Before, with the `rib` lines alone: the
    second neighbor is replayed that route when its session comes up.
    After: `bgp-adj-rib-in` stores nothing the first neighbor sent, and
    the second receives nothing of it.
14. A reload changes a running script's `rib to` from `disable` to
    `enable`. Before, with the `rib` lines alone: accepted, and the routes
    the script already sent stay on the direct rail while its withdrawals
    go to the RIB. After: the reload is refused, naming the endpoint, the
    line and the restart of ze.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| A switch on the script's endpoint alone (the framing handed to this design) | It leaves what the migrated peers send entering the RIB, so they exchange learned routes (K-5). The chosen design keeps its producer half and adds `rib to disable` on each converted peer, and it builds the replay of direct routes and the hand-back of a displaced prefix that K-3 and K-4 showed missing |
| One leaf on the BGP peer (`selected-output`), the first answer to C-2 | Thomas ruled that distribution control is on the bus only and that a peer carries no such setting |
| Every endpoint that runs `ze exabgp plugin` is direct, by a Stage 1 declaration of the wrapper | The operator cannot see or change it, and it names ExaBGP where a bus rule serves any producer |
| Cut `bgp-rib`'s bus grants on the migrated peers so that it is no longer their owner | It uses a side effect as a switch nobody named. The `rib` block names it: `rib to disable` on every converted peer cuts the same reception, with the same effect on ownership, as a line the operator reads and can change |
| `ze exabgp migrate` writes `rib { to disable; from disable; }` on every script endpoint and converted peer (this design until 2026-12-05), or leaves the `from` line out | Thomas ruled both out on 2026-12-05: no migrated source feeds the RIB, so `from disable` adds nothing for a migrated config, and the line is written as `from enable` so that the operator sees the switch (decision row of `exabgp-bridge.md`) |
| Keep `bgp-rib`'s sent-history replay as the resend of direct routes | That replay serves a converted peer as the migration writes the config, but it does not run for an ordinary destination, which a converted peer becomes once a peer feeds the RIB (K-3); a peer with `rib from disable` is sent nothing by the RIB; and the replay does not check that a direct route is still current at session up (A-7) |
| Carry a withdrawal's attributes and a batch's packing across `OriginIntake` | The earlier capture's plan. It adds data to a per-key call for two shape differences that change nothing for the peer (K-9), and answers none of clusters 3 to 5 |
| A ledger of announced routes inside the wrapper, withdrawn by it at exit | A second record of what `directOriginTable` holds, and a wrapper that dies leaves the routes behind |
| `ze exabgp migrate` writes `on-exit keep` whenever the version is not pinned | A 6.0 script under automatic detection would then keep routes ExaBGP withdraws |
| Change the fixtures | They record what ExaBGP sends, and clusters 3 to 5 are routes withdrawn or commands refused, never a shape |
| Keep `bgp-rib`'s sent-history refresh for a peer with `rib from disable` (C-14 option (b)) | It is the RIB sending that peer routes, which the line forbids, and it re-sends from a history where the reactor holds the current record |
| The reactor answers every peer's route refresh for direct routes, a peer the RIB feeds included | Two answerers and two brackets for one family: the RIB's refresh already re-sends the direct rows of a peer it feeds |
| A peer with `rib from disable` and an explicit owner keeps that owner as its refresh answerer, or the combination is refused at commit | Thomas ruled both out on 2026-12-04: such a peer gets ExaBGP's answer, with no rule of its own and no refusal, because ExaBGP is not a route server (C-14, decision row of `exabgp-bridge.md`) |
| Set `ordinary-replay-owned` for a peer with `rib from disable`, so `bgp-adj-rib-in` needs no change | The advisory says the connection has an ordinary owner (`process-protocol.md`), and the peer has none: every reader and every display of the event would be told a false fact, and `bgp-rib` would still have nothing that tells such a peer from one that keeps `rib from enable` |
| Carry the line through the replay claim, as `bgp-rs` and `bgp-rr` stand the replay down | A claim exists only when a claimant runs, and a config that loads `bgp-adj-rib-in` for `bgp-rpki` or `bgp/pre-policy-rib` has none (`replayDrivenElsewhere`) |
| Leave `bgp-adj-rib-in` outside the line, as a store that is not "the RIB" | It sends learned routes to a peer whose line says it receives nothing from the RIB, the reverse of the line's intent, and those routes sit outside the reactor's refresh bracket (A-9) |
| Refuse `create neighbor ... api <other process>` (C-4 option (a)) | ExaBGP records each named process on the neighbor, and compatibility is agreed, so the refusal would be a difference Ze chose |
| Start one endpoint again when a reload changes its `rib to` (the first answer to C-6) | No reload starts or stops an endpoint today. The refusal a changed `on-exit` meets exists and tells the operator the same thing: restart ze |
| A central bus rule that the migration writes to cover created peers (the first answer to C-9) | Read on 2026-12-05: a rule on a created peer's own path or address is refused at load, `/bgp/peer` is refused on a migrated config, which holds no standalone peer, and `/bgp` also covers every peer the operator later writes by hand |
| `rib` words on `create bgp peer` (C-9 option (c)) | A RIB setting on a BGP command, against the C-2 ruling |
| Leave the two copies of a running peer's owner as they are, and name the case | A converted peer would be the RIB's destination and a script's direct target at once, and every reload would restart it. A defect is fixed, not recorded |
| Leave `bgp-adj-rib-in` storing the routes of a peer with `rib to disable` (the second question of C-16 answered no) | On a migrated config to which an operator adds `bgp-rpki`, converted peers would exchange learned routes, which ExaBGP never does |

### Documents departed from

A migrated config, where every script and every converted peer carries
`rib { to disable; from enable; }`, has no node that sends to the RIB, so
no converted peer has an ordinary owner once the validator accepts the
config (K-2, design item 7). That change to the validator departs from no
page: the refusal of a destination with no source is stated on no page
under `docs/architecture/`, `docs/guide/` or `docs/features/` (searched
for its message and for "at least one source"), and the first Facts row
of `rib-transition.md` records it as what the code does today. As the
migration writes it,
it meets these departures: the exit disposition its wrapper states at run
time (items 6 and 10, with the second line of item 4); the grant when a
script creates a peer (item 1, with the first line of item 4 and item 14);
the FlowSpec requirement when it holds a FlowSpec peer (item 9); the
session-up replay of its direct record onto a slot its configured route
already filled, when a script and the peer's config announce one prefix, as
in api-on-exit-configured (the first statement of item 8, and item 12); and
the session-up half of item 11, the reactor re-sending a direct route where
`bgp-rib`'s sent history did. The 18 cases need those departures, each as
far as a case reaches it, and each is decided (the authority table below
names who decided it and the ruling it follows from). Their rail departs
from nothing:
a peer with no ordinary owner keeps direct origination, as
`process-protocol.md` says.

It meets the departures that need the RIB as a converted peer's owner once
a node feeds the RIB, which is a native peer the operator adds, a dynamic
group the operator adds whose template carries no `rib to disable`, or a
peer the operator creates by command with no bus rule on its path (C-9):
item 7 and the first
statement of item 5, direct output around a provider with no offer and no
refusal; and, when the RIB also holds a route for a prefix on a converted
peer, the two withdrawal sentences of item 5, the second statement of
item 8, and item 15. api-v6-vocabulary, whose script creates a peer, does
not reach item 7: the created peer carries its creator's `rib to disable`,
so it is no source and no converted peer's owner changes (C-9, design
item 8).

It meets none of the departures that need `rib from disable`, a line only
an operator writes since 2026-12-05: the refresh half of item 11, item 13,
which needs the line on a route-server client, and item 16, which needs it
on a config that loads `bgp-adj-rib-in`. It meets item 19 once an operator
adds a plugin that loads `bgp-adj-rib-in`: every converted peer says `rib
to disable`, so the store takes nothing from it.

The table of `## Design documents` carries
twenty-seven `departs` rows, on ten pages: `api/architecture.md` (items 1,
9 and 18), `hub-architecture.md` (item 17), `exabgp-differences.md` (item 4, two rows, and item 10, one row),
`exabgp-bridge.md` (item 10, one row, and item 14, one row),
`exabgp-migration.md` (item 10, one row),
`process-protocol.md` (the three rows of item 5, item 6, the three rows of
item 7 and one row of item 11), `update-building.md` (the two rows of
item 8, item 13 and item 15),
`rib-storage-design.md` (one row of item 11, item 16 and item 19),
`bgp/replay-cursor.md` (item 12) and `docs/guide/rpki.md` (item 19). Items 2 and 3 agree, and are listed
because they bear on a choice.

Each departure is decided, and none waits on Thomas. Six rows are his: he
approved the first group, five rows, and item 13's row is his own ruling.
The other twenty-one are decided by the main session under his rule that a
departure which follows from his rulings is decided and recorded with its
reason (`ai/META-DECISIONS.md`, "Rules for the main session"). Where an
item below is worded as waiting for an approval, this table is the record.
The pages are corrected in the implementation work, each in the phase its
row names.

| Group | Items, and their `departs` rows | Decided by | The ruling it follows from |
|-------|---------------------------------|------------|----------------------------|
| The script exit | The second line of item 4, item 6 and item 10: five rows | Thomas, "ok", 2026-12-05 | His approval of the wrapper stating keep or withdraw from the script's API, an `on-exit` the operator wrote winning, and the migration copying `on-exit` as the ExaBGP config wrote it |
| The creator grant | Item 1, the first line of item 4 and item 14: three rows | The main session | ExaBGP compatibility is agreed, so what it needs is done, not asked (`ai/META-DECISIONS-SITUATIONAL.md`, "ExaBGP compatibility"): ExaBGP records every process a creation names on the neighbor |
| Direct output beside the RIB | Items 5, 7, 8, 12 and 15: ten rows | The main session | The bus switch decision rows of `api/architecture.md` and `exabgp-bridge.md`: a producer with `to disable` sends its commands to the peer as written, outside the RIB's election. Consequence 1 of C-2 follows from it |
| Who re-sends a peer's routes | Items 11 and 13: three rows | The main session for item 11's two rows; item 13's row is Thomas's own ruling | His route-refresh ruling row of `exabgp-bridge.md`, and the decision row of `api/architecture.md`: `from disable` means the RIB sends the participant nothing |
| The FlowSpec requirement | Item 9: one row | The main session | The decision row of `api/architecture.md`: a peer with `to disable` keeps what it receives out of the RIB. His decision that the migration writes that line needs the migrated config to load |
| The learned-route store | Item 16, and item 19 on `rib-storage-design.md` and on `docs/guide/rpki.md`: three rows | The main session | His words "You just decide if something goes to the rib or from the rib. The default being on" (voice-transcribed): the store of learned routes is a RIB, so `from disable` stops its replay to the peer (item 16) and `to disable` keeps the peer's routes out of it (item 19) |
| The reload of an endpoint | Item 17: one row | The main session | The rulings the C-6 row of "Decisions of 2026-12-05" cites: his decision row of 2026-11-26 that Ze always starts (`core-design.md`), whose words "A reload whose config cannot be served stays refused as a whole" keep refused a reload that changes a running endpoint's `rib to`, since that change needs a new incarnation and no reload starts one; and his rule "A design starts from the mechanisms Ze already has" (`ai/META-DECISIONS.md`, "How agents work"): the refusal a changed `on-exit` meets (`RefuseChangedDeclarations`) exists, where starting an endpoint again would be a new mechanism. His row of 2026-12-01 on re-establishment covers the peer's half, which departs from nothing |
| A created peer's `rib` lines | Item 18: one row | The main session | ExaBGP compatibility is agreed: ExaBGP sends a neighbor no route received from another, a created neighbor included |

1. `docs/architecture/api/architecture.md`, Design decisions, the row on a
   written `send > to` list: it "replaces the destinations its messages have
   by registration; it never adds to them. Present and empty means nobody".
   The grant puts a created peer in the targets of its creator, and of each
   endpoint the creation named (C-4 option (b)), beside a written list.
   Before: a script whose `send > to` names two configured peers cannot
   address a third it created, nor one another script created and named it
   for. After: it can, while that peer exists, and no config line changed.
   This is a departure from the row, decided by the main session with C-4
   and C-8.
2. `docs/architecture/core-design.md`, Design decisions, the row of
   2026-12-01: an accepted commit retries every BGP neighbour whose
   effective definition requires re-establishment. The C-6 decision is
   that row applied to a peer whose `rib` lines change.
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
5. `docs/architecture/api/process-protocol.md`, "Original local output
   across process and Peer lifetimes": "It does not grant direct output
   around the provider". A producer with `rib to disable` toward a peer the
   RIB owns is exactly that. A migrated config holds no such peer as the
   migration writes it, and holds one once a peer feeds the RIB. Consequence 1 of C-2 states the
   rule that replaces it (the direct route wins while it stands, and the
   RIB's route is sent again on its withdrawal). Thomas was told and did not
   object; the departure is decided by the main session from his C-2 ruling, and the section is
   rewritten in phase 2.

   The same section holds a paragraph on an accepted direct entry that
   "cannot withdraw an entry now owned by a selecting process": under the
   slot rule a selecting process does not come to own a slot a direct route
   holds, so that paragraph is rewritten with it.

   Two more sentences of that section depart, with C-12. The first says
   current direct withdrawals and explicit manual API withdrawals "retain
   their existing behavior". Before: a direct withdrawal is written whatever
   holds its slot. After, on a peer the RIB feeds: one that meets a slot the
   RIB's selection holds is not written, and one that ends the last direct
   route of a slot that displaced the RIB's route is answered by the RIB's
   route. The second says direct scopes "retain their existing restoration
   path". Before: a withdrawn prefix the peer's config also announces is
   given back as the configured route (`restoreConfigured`). After: when the
   slot recorded a displaced RIB route, the prefix goes back to the RIB and
   `restoreConfigured` is not asked. Both sentences stand as written on a
   peer with no ordinary owner, which every converted peer of a migrated
   config is until a peer feeds the RIB.
6. `docs/architecture/api/process-protocol.md`, the same section, the
   paragraph on `on-exit`: the wrapper "decides nothing at exit: it ends
   with its script, and the leaf decides", and `ze exabgp migrate` writes
   `on-exit keep` for a process it finds held to API 4. The run-time exit
   disposition replaces all three statements: the wrapper states `keep` or
   `withdraw`, the leaf decides only when the operator wrote it, and the
   migration's rule for a pinned API 4 is removed (AC-3, AC-10). The
   paragraph is rewritten in phase 3.
7. `docs/architecture/api/process-protocol.md`, "Mutating local-origin
   intake", three statements: an ordinary configured owner with intake
   "receives the offer before direct output"; "An absent, stopped,
   pre-Stage1 or still-starting configured owner refuses the offer before
   direct output"; and "an absent or unready configured owner refuses
   intake". A producer with `rib to disable` makes no offer, so its route
   reaches the peer with no offer and with no refusal, whatever the state of
   the peer's owner. For every producer that keeps `to enable` the three
   statements stand. A migrated config meets it only once a peer feeds the
   RIB: until then a converted peer has no ordinary owner, and the page's
   own first half, that such a peer keeps direct origination, covers it. It
   follows from consequence 1 of C-2, and the three sentences are rewritten
   in phase 2.
8. `docs/architecture/update-building.md`, two statements (C-12). "Local
   Duplicate Evidence in the Shared Adj-RIB-Out": a deliberate peer-up
   replay "may populate only an empty slot while that initial phase remains
   open". The replay of the direct record at session up takes a populated
   slot, under the authority of a direct announce; a plugin's peer-up replay
   keeps the rule. "Selected-route transactions": "explicit manual
   withdrawals retain their ordinary semantics". On a peer the RIB feeds, a
   direct withdrawal is written as today on an empty slot of an armed
   connection; it is not written on a slot the RIB's route holds with no
   direct route there (item 15); and one that ends the last direct route of
   a slot that displaced the RIB's route hands the prefix back, so the
   RIB's route is written in its place. Both are rewritten in phase 2, with
   the slot rule.
9. `docs/architecture/api/architecture.md`, "Feature Requirements
   (Replacing Derived Bindings)": a FlowSpec family requires that "`bgp-rib`
   receives `bgp:update` and `bgp:state` from the peer". The C-10 decision
   requires it only of the peers whose received routes enter the RIB. The table row is rewritten in phase 2.
10. The `on-exit` sentence of three more pages, held to one standard with
    item 6. `docs/architecture/exabgp-bridge.md`, "Script exit, respawn, and
    route ownership": `ze exabgp migrate` emits `on-exit keep` when "API 4
    keep-on-exit behavior requires it". `docs/exabgp/exabgp-differences.md`,
    "One wrapper endpoint per script": `on-exit keep` is what the migration
    "writes where ExaBGP retains". `docs/exabgp/exabgp-migration.md`,
    "Config Migration": the leaf becomes `on-exit keep` "for a process held
    to API version 4 with no `on-exit` leaf", and `on-exit withdraw` writes
    nothing. Before: a config that pins API 4 migrates to `on-exit keep`,
    and one that writes `on-exit withdraw` migrates to no leaf. After: the
    first migrates to no leaf, because the wrapper states `keep` once it
    holds its script to API 4, pinned or detected; the second migrates to
    `on-exit withdraw`, so that the operator's word wins over that
    statement (AC-3, AC-10). The three sentences are rewritten in phase 3.
11. Who re-sends a peer's routes (C-11, C-14).
    `docs/architecture/api/process-protocol.md`, "Mutating local-origin
    intake": "SENT replay keep their existing paths".
    `docs/architecture/plugin/rib-storage-design.md`, "Bounded selected
    output": "Non-selected recipients retain their legacy SENT replay and
    marker order". Before: at session up and on a route refresh, a peer the
    RIB does not select for is re-sent its routes by `bgp-rib` from its sent
    history, direct routes included, between `bgp-rib`'s markers on a
    refresh. After: a direct route is re-sent at session up by the reactor,
    from its own record, on every peer; and a peer with `rib from disable`
    is sent nothing by `bgp-rib`, the reactor answering its route refresh
    and `clear bgp rib out` with the peer's configured routes and the
    direct record, between its own markers. Every peer without the line
    keeps `bgp-rib`'s refresh as the pages state it. A converted peer of a
    migrated config has no ordinary owner and meets the session-up half
    alone. Both sentences are rewritten in phase 2.
12. `docs/architecture/bgp/replay-cursor.md`, "What it buys", the paragraph
    on peer-up replay: it "is a different authority", the writer "requires
    that token while the initial EOR is owed", and a stored local path "can
    populate an empty slot but cannot displace an advertisement already
    accepted on that session". Before: every peer-up resend is a plugin's
    stored-history replay under the session's `initial-replay` token, onto
    an empty slot only. After: the reactor also replays its direct record in
    the session's initial routing update, before the End-of-RIB, without
    that token and under the authority of a direct announce, and takes a
    slot the peer's configured route or the RIB's selection filled (design
    item 4, C-12). A plugin's peer-up replay keeps the paragraph. It is the
    same departure as the first statement of item 8, and the paragraph is
    rewritten in phase 2 with that sentence, to say which replays it binds.
13. `docs/architecture/update-building.md`, "Local Duplicate Evidence in the
    Shared Adj-RIB-Out", the paragraph that quotes RFC 2918 Section 4: a
    refresh "shall re-advertise to that peer the Adj-RIB-Out", and a bracket
    missing the routes made the peer purge them, so "the refresh withdrew
    the family instead of restoring it". Before: every refresh answer
    re-sends the peer's whole table for the family. After: a route-server
    client with `rib from disable` is answered by the reactor with its
    configured routes and the scripts' routes alone, so the routes its
    route server forwarded are not re-sent, and with Enhanced Route Refresh
    the client may purge them at the EoRR until they are forwarded again.
    Thomas ruled that such a peer gets ExaBGP's answer with no rule of its
    own: "ExaBGP cannot be a valid route server. So, don't worry about
    trying to make it work with Ze because it doesn't work with EXABGP"
    (voice-transcribed, C-14). Every peer without `rib from disable`, the
    default, keeps the paragraph as written. The paragraph gains a sentence
    in phase 2 naming the exception.
14. `docs/architecture/exabgp-bridge.md`, "A neighbor command is one of
    three things", three statements: `api <process>` "is read and dropped
    (`convertNeighborCreate`)"; the table row that maps `api <process>`,
    repeated, to "accepted and dropped: `create bgp peer` has no keyword
    for it"; and "Which peers the script addresses is decided by its
    endpoint's `send` and `receive` blocks". Before: the wrapper drops every
    `api` word of `create neighbor` and `peer create`, and a script reaches
    only the peers its written lines name. After (C-4 option (b), C-8
    option (a), AC-21): the wrapper passes each named process on as its
    endpoint, `create bgp peer` carries those endpoints, and the creator and
    each named endpoint have the created peer among their send targets
    beside their written lines. It is the departure of item 1 and of the
    first line of item 4, seen from the wrapper's page, and is decided by
    the main session with C-4 and C-8. The
    section is rewritten in phase 4, and "Bus scoping replaces ExaBGP's
    neighbor `api` block" gains a sentence naming the grant.
15. `docs/architecture/update-building.md`, "A Withdrawal Names a Route
    This Connection Advertised": once a connection has advertised
    anything, "every later withdrawal is written, whether or not the peer
    holds the route named. A key-based rule would be a different rule and a
    wrong one". Before: a direct withdrawal on an armed connection is
    always written. After (C-12, AC-16): a direct withdrawal of a prefix
    whose slot the RIB's selected route holds, with no direct route there,
    is not written. The producer is answered with reports of its own: the
    sentinel `route.ErrWithdrawHeldForRIB` among the warnings of its answer,
    whose reason is that the RIB's route holds this prefix on that peer, so
    the withdrawal would remove it; an Info line naming the peer and the
    prefix; and a per-peer counter of its own. The section's reports
    (`route.ErrWithdrawWithheld`, `logWithdrawWithheld`, `withheldCount`)
    keep their meaning, a connection that advertised nothing, and are not
    used for it. Every other direct withdrawal on an armed connection, an
    empty slot included, is written as the section says. It needs a
    producer with `rib to disable` toward a peer the RIB feeds, and is
    decided by the main session with C-12. The section gains the exception in phase 2, and its
    "What an operator sees" row gains the new sentinel, line and counter.
16. `docs/architecture/plugin/rib-storage-design.md`, "Bounded selected
    output": "With no ordinary owner, existing RS/RR claims and per-peer
    unheld-role fallback still decide auxiliary replay". Before: for every
    peer with no ordinary owner, `bgp-adj-rib-in` replays the routes it
    learned from the other peers at session up, FlowSpec rules included,
    unless a replay claimant takes the peer's delivery, and the operator's
    `request bgp adj-rib-in replay` sends them to any target. After
    (design item 6, AC-22): for a peer with `rib from disable`, the
    learned-replay fact stands that replay down whatever the claims and the
    unheld roles say, the session is still reported ready, and the operator
    command refuses the peer, naming it and the line. A claimant's own
    output to a client it holds is unchanged (design item 2, C-14), and
    every peer without the line keeps the sentence. It rests on the main
    session's reading of Thomas's words "You just decide if something goes
    to the rib or from the rib" (voice-transcribed): `bgp-adj-rib-in`'s
    store is a RIB, so `from disable` means the peer receives from neither.
    The main session decided it on that reading (C-16). The paragraph is
    rewritten in phase 2.
17. `docs/architecture/hub-architecture.md`, "What the daemon does at
    start", the row on a reload whose external plugins differ. It names six
    fields (`run`, `encoding`, `respawn`, `timeout`, `on-exit`,
    `delivery-queue-max`) and says "A reload that leaves those declarations
    as they were is not affected". Before: a reload that changes a running
    endpoint's `rib to` is accepted, as every bus rule is. After (C-6,
    AC-15): it is refused whole and names the restart of ze, as a changed
    `on-exit` is, although the six fields are unchanged. The row gains the
    value in phase 2.
18. `docs/architecture/api/architecture.md`, "Groups and Dynamic Peers":
    "Three cases and one rule". Before: the section holds no case for a
    peer created by command, whose bus lines come from registration and
    the central entries alone. After (C-9, AC-14): such a peer takes the
    `rib` lines of the bus rule its path matches and, when none matches,
    those of the participant that created it. The section gains the case
    in phase 4.
19. `docs/architecture/plugin/rib-storage-design.md`, "Adj-RIB-In route
    keys": "`bgp-adj-rib-in` stores one entry per received route", and
    `docs/guide/rpki.md`, "Validation Flow", step 3: "3. The adj-rib-in
    plugin stores the route as "pending"", which tells the operator the
    same and has its own `departs` row. Before: the store keeps every route
    each peer sends, holds it behind the validation gate, replays it to the
    other peers at session up and serves it to a page read, and the guide
    tells the operator that every route is stored as pending. After
    (design item 9, AC-26): a peer whose current session carries the fact
    that its routes stay out of the RIB (`rib to disable`) has nothing
    stored, nothing held behind the gate, nothing replayed and nothing
    served; its updates still reach the plugin, and a validation decision
    that names it is ignored. The guide's step names that exception.
    Every peer without the line keeps the sentence, and the pre-policy view
    of `bgp/pre-policy-rib` is unchanged. `bgp-rpki`, `bgp-rr` and `bgp-rs`
    take no rule of their own and no refusal (design item 9). It rests on
    the main session's reading of Thomas's words "You just decide if
    something goes to the rib or from the rib" (voice-transcribed): a
    store of learned routes is a RIB too, so a peer whose routes do not go
    to the RIB sends them to no such store either. The main session
    decided it on that reading (C-16, second question). The section and
    the guide's step are rewritten in phase 2.

`docs/architecture/update-building.md`, "What a Withdrawal Carries", no
longer departs: it was rewritten on 2026-12-04 to the C-3 answer.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | His words, transcribed and cut off: "exabgp never installed routes to the RIB so they do not need to do ..". Does he mean that a migrated ExaBGP peer's routes take the direct rail and skip `OriginIntake` and `selectedDispatch`? | (a) Yes, recommended: it is the only reading under which the 18 fixtures pass unchanged on existing code. (b) No: the routes stay on the RIB path, and the withdrawal attributes, the packing, the exit and the repeat offer are each built into origin intake | (a) yes. Asked "Migrated ExaBGP routes skip the RIB, and the switch sits on the BGP peer", recommended yes, he answered "yes" (voice-transcribed). Thomas, 2026-12-04 |
| C-2 | Where the switch sits | (a) On the peer, recommended: K-2 to K-5. One writer class per peer, reconnect through the existing replay, no learned routes between migrated neighbors, no page departed from. (b) On the script's endpoint, as first framed: a script could then inject into a peer the RIB also feeds, at the cost of a new replay of direct routes at session up, a rule for the same prefix on both rails, and a departure | (a) on the peer, in the same answer as C-1: the leaf is written false by `ze exabgp migrate`, and `bgp-rib` stays loaded for the sent-history replay. Thomas, 2026-12-04. Superseded the same day: he ruled, voice-transcribed, "the control of the route should be only done on the bus, not on the peer. That option should not exist on the peer", and "You just decide if something goes to the rib or from the rib. The default being on", then approved the `rib` block with `to` and `from` lines on `bus { endpoint }` and on `bus { participant <peer path> }`: "Yes, it is the right design". The peer leaf is dropped. He did not object to consequences 1 and 2 when told them. Thomas, 2026-12-04. On 2026-12-05 he changed what the migration writes, voice-transcribed: "we do not have to have nothing FROM the rib disable for exabgp - we want option placed there", then "I am sorry if I said otherwise previously"; asked to confirm that the migration writes `rib { to disable; from enable }`, he answered "rib { to disable; from enable }: correct". The reasoning put to him, which he accepted: no migrated source feeds the RIB, so the RIB has nothing of its own to send a converted peer, which behaves as an ExaBGP neighbor without `from disable`; the `from` line is written so that the operator sees the switch, and matters once the operator adds a source that feeds the RIB. Recorded in the decision row of `exabgp-bridge.md`, committed in `7d38852082`. The `rib` block, its two defaults of `enable` and the `from disable` option are unchanged. Thomas, 2026-12-05 |
| C-3 | On a peer that keeps selected output, Ze's own `update text` withdraws with a bare MP_UNREACH_NLRI and sends one UPDATE per NLRI (clusters 1 and 2 on the intake rail) | (a) Leave both, recommended: both shapes are valid (RFC 4760 Section 4), compatibility is the effect on the peer and not the bytes, and a withdrawal the RIB elects is no longer one command's. It is a departure he approves or refuses: `update-building.md`, "What a Withdrawal Carries", names no rail, states that a non-unicast withdrawal carries the caller's attributes and calls the bare shape a defect fixed on 2026-09-06, so under (a) that section is rewritten. The basis given earlier, that the section is scoped to the direct rail, was wrong. (b) Carry the withdrawal's attributes and the batch's packing across origin intake in this spec: the section stands as written, and the selected writer has to be handed attributes with an absence | Resolved by C-2: a producer with `rib to disable` sends its withdrawals as written, attributes included; a producer that leaves `to enable` has chosen the RIB's output, whose withdrawal is bare. "What a Withdrawal Carries" was rewritten on 2026-12-04 to say so, and option (b) is not built. Thomas, 2026-12-04 |
| C-4 | `create neighbor ... api <process>` naming a process other than the script's own | (a) Refuse it by name: the wrapper cannot map another ExaBGP process to its endpoint without the name map of option (b), and a participant granting another participant scope needs an authority rule nothing has today. It becomes a documented difference, which is his to accept: ExaBGP 6.0 takes any number of `api` words on `create neighbor` and records each name on the neighbor it creates (the fact row of `exabgp-bridge.md`), and compatibility is agreed. (b) Recommended: `create bgp peer` takes the endpoints to grant, and each named script is granted the new peer at its creation, on its creator's authority alone | Decided on 2026-12-05, see the table "Decisions of 2026-12-05": (b), written through the design ("The peer a participant created is in its send scope", AC-21). ExaBGP records every named process on the neighbor and compatibility is agreed, so a refusal would be a difference Ze chose rather than one it is forced into. The wrapper maps each ExaBGP process name to its endpoint and refuses by name one that maps to no endpoint. The migration's rule (`endpointProcessNames`, `migrate_process_name.go`, header read) replaces characters outside letters, digits and `-`, strips a leading `-`, cuts at 64 characters and resolves a collision in input order across all processes, so a wrapper cannot recompute it from one name: the migration writes the name map into each wrapper's run line. The authority rule is the creator's: a participant grants scope only over a peer it creates, at creation, and each granted endpoint keeps its own `send > allow` and `rib` lines. The bus decision does not remove the question: the `rib` lines choose the rail a granted route takes, never whether the endpoint may address the peer. Decided by the main session on 2026-12-05 (the table "Decisions of 2026-12-05") |
| C-5 | The leaf's name | (a) `selected-output` in the peer's `behavior` container, recommended: "selected output" is already the term in `ze show bgp rib status` and the doctor text. (b) `rib bypass`, the placeholder, which K-1 shows says too much. (c) His own | Resolved by C-2: no peer leaf exists. The setting is the bus's `rib` block with its `to` and `from` lines, each `enable` or `disable`, in the syntax he approved. Thomas, 2026-12-04 |
| C-6 | A reload that changes the leaf on a running peer | (a) Refuse it, naming the peer and the fix, recommended: exact, and rare. (b) Re-establish the neighbour, as `core-design.md` rules for a definition change that needs it: the session ends, and what running producers had announced to the peer on the old rail is not carried to the new one unless that carry is designed too | Decided on 2026-12-05, see the table "Decisions of 2026-12-05", which wins where it differs from the reasoning below: the peer's half re-establishes it, and an endpoint's `rib to` change is refused and names a restart. The reasoning, re-read under the bus decision, in two halves. A peer whose `rib` lines change: re-establish that neighbour alone, which is option (b). A changed effective owner already joins the session-restart decision (`api/architecture.md`, "Message Bus and Participant Wiring"), and that is the `core-design.md` row of 2026-12-01 applied. What carries: the direct record is per peer and is replayed at the new session whatever the RIB does. What follows the new lines rather than carrying: the routes of a producer that keeps `rib to enable` live in the RIB's origin intake, so after a flip of the peer's `from` to `disable` the RIB no longer sends them to that peer, and after a flip to `enable` it sends them at the new session; the new session starts with an empty Adj-RIB-Out, so nothing stale is left on the peer. An endpoint whose `rib to` changes: the routes it already sent sit on one rail and its later withdrawal would go to the other, so the change needs a new incarnation. `externalDeclarationsEqual` refuses a change of an external endpoint's process fields such as `on-exit`, but its own comment says bus filters reload live, and it covers external processes only; so a `rib to` change could restart that endpoint (its exit handled under the old line, the new incarnation under the new one), internal endpoints included. That restart is new work, and the refusal used for `on-exit` exists, so the decision takes the refusal. A change of an endpoint's `rib from` applies live. Corrected after the judge's review, against the two "Reload" rows of Existing Mechanisms: of a peer's two lines only `from` changes its effective owner, so only a `from` flip rides the existing session-restart decision; a `to` flip changes what the RIB receives from the peer, which reloads live today, so re-establishing the session for it is new work (the routes the peer sent before the flip would otherwise stay in the RIB, or stay out of it, against the new line). And no reload starts or stops an endpoint today: `RefuseChangedDeclarations` refuses the whole reload and names a restart of ze, so starting one endpoint again for a changed `rib to` is new work on the start-again path of `request plugin restart`. Corrected again on 2026-12-05, after the judge that refused digest 4592e034b913: a `to` flip can change owners too. The owner resolution needs one peer that sends to the RIB (K-2), so the flip to `enable` on the first such peer gives every peer with complete destination grants an owner, and the flip to `disable` on the last takes it away: a migrated config to which the operator adds a first native peer changes the owner of every converted peer in that one reload. Each such peer rides the existing session-restart decision, as any changed effective owner does; that a reload resolves and re-establishes all of them was not read. Decided by the main session on 2026-12-05 (the table "Decisions of 2026-12-05") |
| C-7 | Where the cluster 7 wait lives | (a) In the engine, recommended: an offer toward an Established session waits until the deciding process acknowledged that session's up state. No wire change. It is not the delivery the reactor already awaits: that one is the whole notification, and waiting on it would make a plugin that announces from its peer-up handler wait on itself (A-4), so the delivery loop records the deciding process's acknowledgement. (b) The answer stays and the tests wait on a RIB readiness condition. The answer is not false, since it reports zero announcements and a retained admission, but an add and a del sent in that window net to nothing on the wire, and nothing tells the caller that its add was never sent | Decided on 2026-12-05, see the table "Decisions of 2026-12-05": (a), unchanged by the bus decision, which leaves cluster 7 where it was: on the origin-intake rail, which a producer with `rib to enable` takes toward a peer the RIB owns. `rib from enable` alone does not put a peer there: a converted peer of a migrated config keeps the line and has no ordinary owner, so no offer is made toward it and the wait never runs for it. An answer of done when nothing was written is a silently wrong value (`ai/rules/principles.md`), and (b) moves that fault onto every caller. The wait is timing, never permission, as the BGP plugins door requires: it grants and refuses nothing and ends with the session. Decided by the main session on 2026-12-05 (the table "Decisions of 2026-12-05") |
| C-8 | A script addressing the peer it created (cluster 5). `exabgp-differences.md` records the refusal as an accepted difference, and a decision row says a written `send > to` list never adds a destination | (a) Grant the created peer to its creator, and to each endpoint its creation named (C-4 option (b)), recommended: ExaBGP binds a created neighbor to the processes its `api` words name, and compatibility is agreed. It is decided by the main session as a departure from that row. (b) Keep the documented difference: no grant is built, and the test judge rules on changing api-v6-vocabulary to expect the refusal. Compatibility with ExaBGP is agreed, so whether a script reaches the peer it created is not the choice: the choice is the departure from the `send > to` row and from the line of `exabgp-differences.md`, which the main session decided | Decided on 2026-12-05, see the table "Decisions of 2026-12-05": (a), unchanged by the bus decision, with the granted set of C-4 option (b). ExaBGP binds a created neighbor to the processes its `api` words name (Facts row of `exabgp-bridge.md`), and compatibility is agreed, so keeping the refusal keeps a difference the agreement rules out. The grant is a fact of the compiled graph, adds no add form to the operator's `send > to` and widens no message kind, but it puts a destination beside a written list, so it is a departure from that row, decided by the main session (the authority table of "Documents departed from"). The `rib` lines do not touch it: they choose the rail of a granted route, never its target. Decided by the main session on 2026-12-05 (the table "Decisions of 2026-12-05") |
| C-9 | How a peer created at run time gets its `rib` lines, now that `create bgp peer` gains no `rib` word | (a) As first proposed, superseded by the decision of 2026-12-05 (the table "Decisions of 2026-12-05"), which keeps the bus rule and adds the creator's lines where none matches: from the bus rule its path matches, as a dynamic-group peer takes a central `/bgp/ip/<address>` rule today (`api/architecture.md`, "Groups and Dynamic Peers"), and both `enable` when none matches. A script with `rib to disable` already sends its own routes to the peer it created as written (AC-14), and in a migrated config every converted peer has `rib to disable`, so the RIB holds nothing learned from them to send. What remains is what a created peer itself sends: with no rule on its path its routes enter the RIB, and it is then the one peer of a migrated config that sends to the RIB: by the owner resolution the RIB becomes the owner of every converted peer, each of which keeps `rib from enable`, and sends them the created peer's routes. ExaBGP never does that, and a created peer is the one source that feeds the RIB in a migrated config without the operator adding it. `addPeerLocked` republishes the delivery graph when a peer is created, and `offerOriginBatch` reads a peer's owner from its settings, which `resolveDisseminationSettings` fills at load and at reload. Read on 2026-12-05: nothing on the creation path resolves a running peer's owner again, so a creation moves no running peer to origin intake before the next reload. The state facts read another copy of the owner, the snapshot each peer resolves again against the live graph when its forwarding facts are rebuilt (`buildDisseminationSnapshot`), which a new session does. A converted peer that reconnects while the created peer exists is then told it has an ordinary owner: the RIB starts its selection worker for it and `bgp-rib`'s sent-history replay stands down, while the choice of rail still reads no owner (second Facts row of `rib-transition.md`). A reload resolves the settings copy again; that its candidate set holds the created peer, so that the two copies then agree, was not read. So the answer to this choice also has to say which of the two a creation leaves in force until then (open point 3 of "Owed before `design`"). The migration closes it by writing `rib { to disable; from enable; }` on a central rule that covers created peers, if a participant path can name them before they exist. Whether a central rule on a subtree path reaches a peer created by command, rather than by a dynamic group, is half read. The `bus-participant-path` validator does not settle it: it checks the path's syntax alone (`BusParticipantPathValidator`, `plugin.ValidateBusPathSyntax`). The bus validation accepts a central entry whose path is a prefix covering configured participants and keeps it as a prefix rule (`applyCentralParticipantOverrides`, `synthesizePrefixParticipant`), and its `resolveTargetPath` answers a `dormant` flag whose meaning was not read. What settles it is the body of `resolveTargetPath` (`bus_validate_rules.go`) and how the delivery graph applies a prefix rule to a peer `AddDynamicPeer` adds after load; if none can, the leftover case is a line of `exabgp-differences.md`. (b) The created peer inherits its creator's lines: a producer's `to` and a peer's `to` mean different things, and they coincide only for ExaBGP. (c) `create bgp peer` takes `rib` words: a RIB setting on a BGP command, against the C-2 ruling | Decided by the main session on 2026-12-05 (the table "Decisions of 2026-12-05") |
| C-10 | Conflict found on 2026-12-04: `rib to disable` on every converted peer meets the FlowSpec requirement. `checkFlowSpecRequirements` (`bgp/config/bus_requirements.go`) requires the selected RIB to receive `bgp:update` (received) and `bgp:state` from every BGP peer as soon as any peer has a FlowSpec family, and api-flow and api-broken-flow are among the 18 cases. As designed (design item 3), every migrated config with a FlowSpec peer would be refused at commit | (a) Taken on 2026-12-05: the requirement covers only peers whose received routes enter the RIB. A peer with `rib to disable` keeps its FlowSpec routes out of the RIB, so nothing of it is authorized or validated there, and the routes of the other peers are validated against what the RIB holds, which correctly excludes it. The check reads the `rib to` line beside the reception grant. ExaBGP validates nothing, so the migrated case loses nothing it had. (b) `rib to disable` keeps the RIB's reception and only stops installation: the requirement then holds unchanged, at the cost of delivering every received update to a RIB that discards it | Decided on 2026-12-05, see the table "Decisions of 2026-12-05": (a), written into design item 3 and AC-17 as the spec's answer, and into `## Design documents` as a departure from `api/architecture.md`, "Feature Requirements". It narrows the FlowSpec requirement alone; redistribution of BGP and explicit `aigp` still refuse the line. Without it AC-1 (api-flow, api-broken-flow) and AC-5 (api-flow) cannot be met, because their migrated configs do not load. Decided by the main session on 2026-12-05 (the table "Decisions of 2026-12-05"); touches AC-1, AC-5, AC-8 and AC-17 |
| C-11 | How the direct rail's routes are re-sent at a new session (consequence 2 of C-2). Design item 4, K-3 and the alternatives table state the design | (a) Taken on 2026-12-05: the direct rail replays its own record (`directOriginTable`) at session up, for every peer; `bgp-rib`'s peer-up replay stops re-sending direct routes, and `bgp-rib` sends a peer with `rib from disable` nothing. Who then answers that peer's route refresh was unread when this choice was written; it is read now, and it is C-14. It is ExaBGP's outgoing table, and a route its script withdrew or lost at exit is gone from it (A-7). (b) The cheaper existing path: `bgp-rib`'s sent-history replay keeps re-sending a direct route on a peer with no ordinary owner, as today (A-1), and `from disable` means only that the RIB elects nothing for the peer. It reads Thomas's "the RIB sends the peer nothing" narrowly, leaves A-7 open, and does not cover a peer the RIB owns, an ordinary destination for which the sent-history replay does not run (K-3). A converted peer of a migrated config has no ordinary owner, so under (b) its script's routes still come back after a reconnect, as they do today; they stop coming back once a peer feeds the RIB. | Decided by the main session on 2026-12-05 (the table "Decisions of 2026-12-05"). A migrated config as the migration writes it works under either option; it rests on (a) once a peer feeds the RIB, and for A-7. Under (a), where the replay is written and under which authority is C-12 |
| C-12 | How "the script's route wins while it stands" is kept, at a new session and between sessions, on a peer the RIB also feeds (consequence 1 of C-2). The design first ran the direct replay after the RIB's and named no authority; the judge found that an initial replay may populate only an empty slot, and reading `adjOutWrite.allow` showed that no order of the two writes can keep the rule (A-8) | (a) Taken on 2026-12-05: ownership of the slot at the final writer, as the table of design item 5 states it. A slot a direct route holds is marked; the RIB's selected write for it is held back and answered as held back; the direct replay is written by the reactor in the session's initial routing update under the authority of a direct announce, so it takes the slot when the RIB got there first; a direct withdrawal hands a displaced prefix back. One rule covers the new session and the RIB selecting again between sessions. What the writer does today is the second Facts row of `update-building.md`. The rule costs six departures: three from `update-building.md` (a peer-up replay on a populated slot and the meaning of a direct withdrawal on a RIB-fed peer, the two statements of item 8 of "Documents departed from"; and a direct withdrawal on an armed connection not written because the RIB's route holds its slot, item 15), one from `bgp/replay-cursor.md` (the same peer-up replay on a populated slot, item 12) and two from `process-protocol.md` (a manual withdrawal and the restoration path that keep their existing behavior, item 5), a new disposition of a selected write, a sentinel, log line and counter of its own for the withdrawal it holds back, and at a new session the peer may see the RIB's route and then the script's. (b) The direct replay runs first, before the peer-up notification, as an initial replay into the empty table: it agrees with the page's sentence, but it needs new ordering in front of the notification the initial update waits on, and it still needs the hold-back of (a) for a selected write that lands later or between sessions, so it adds work and removes none. (c) Last write wins and the direct replay runs last: no new rule at the writer, but the RIB selecting the prefix again replaces the script's route, which is not "wins while it stands" | Decided on 2026-12-05, see the table "Decisions of 2026-12-05": (a), with the six departures it brings. The question reaches a migrated config in two steps. As the migration writes it, a converted peer has no ordinary owner and the slot rule has nothing to arbitrate, but the session-up replay of the direct record onto a slot the peer's configured route filled is met at once (the first statement of item 8, and item 12). The rest, C-15's hand-back included, is met once a peer feeds the RIB, which makes the RIB the converted peers' owner |
| C-13 | His words, voice-transcribed: "That option should not exist on the peer". The decision row forbids a RIB setting on a BGP peer, the `bus` block augmented onto a BGP node included. What a config that writes `rib` there meets was not said | (a) Taken on 2026-12-05, the main session's reading: the schema does not hold the block there, so the config is refused, and the refusal names the line and the `bus { participant <path> }` form that holds it (invariant 4, AC-19). (b) The block is accepted there and compiles like the central form: against the row as written | Decided by the main session on 2026-12-05: (a), on his words, with a fix line that points to `bus { participant <path> { rib { ... } } }` (the table "Decisions of 2026-12-05") |
| C-14 | Who answers a ROUTE-REFRESH, and `clear bgp rib out`, for a peer with `rib from disable`. RFC 2918 Section 4 has the speaker re-advertise the family's Adj-RIB-Out. Today the reactor answers no refresh by itself and only `bgp-rib` does (third Facts row of `update-building.md`), and under C-2 `bgp-rib` sends such a peer nothing, so such a peer that asks gets no route. Since 2026-12-05 no migrated peer carries the line: a converted peer keeps `rib from enable`, has no ordinary owner, and is answered by `bgp-rib`'s sent-history refresh (A-1), or, once a peer feeds the RIB, as an ordinary destination (A-10). Thomas's ruling is worded for a peer with `rib from disable`; it does not have to cover a peer with no ordinary owner, whose refresh `bgp-rib` answers from the sent rows it keeps across a session end (open point 1 of "Owed before `design`"). The question now concerns a peer on which an operator writes `rib from disable`, and what the option owes it under RFC 2918 Section 4 and Thomas's ruling. C-11 left this unread; it is read now | (a) Taken on 2026-12-05: the reactor answers, as it does at session up, with the peer's configured routes, default-originate included, and its direct record, as replays under the current export policy, between its own BoRR and EoRR when Enhanced Route Refresh was negotiated. `clear bgp rib out` reaches the reactor through the command's front for the peers the RIB does not feed, and a peer the RIB feeds keeps the RIB's answer ("A route refresh on a peer the RIB does not feed", AC-20). It costs two departures (`process-protocol.md`, `rib-storage-design.md`, the two rows of item 11 of "Documents departed from") and an engine holder in the session's record of an unfinished Begin. (b) `bgp-rib` keeps its sent-history refresh for such a peer: no new code in the reactor, but it is the RIB sending that peer routes, which the line forbids, and it reads a history where the reactor holds the current record. Sending no answer is not an option: RFC 2918 Section 4 requires one. Second question: a peer that has an explicit owner (a route-server client) and `rib from disable`. The earlier proposal kept the explicit owner as its refresh answerer; Thomas's ruling replaces it | First question: decided by the main session on 2026-12-05, (a): the engine answers (the table "Decisions of 2026-12-05"); since 2026-12-05 it bears on no migrated config and on none of the 18 cases. Second question: decided, and since 2026-12-05 it governs an operator-written `rib from disable` alone. Such a peer is answered as every peer with `rib from disable` is, as ExaBGP answers it, with no rule of its own and no refusal at commit; the routes its owner forwarded are not among the routes the reactor sends again (R-6). The ruling brings one departure of its own, from `update-building.md` (item 13). Thomas, voice-transcribed: "ExaBGP cannot be a valid route server. So, don't worry about trying to make it work with Ze because it doesn't work with EXABGP", then "We have no feature in exabgp, so if we copy the current exabgp behavior, we have it's okay". That the reactor re-sends the scripts' routes and the configured routes and nothing else is the main session's reading of those words, which he did not contradict. Recorded as a decision row of `exabgp-bridge.md`. Thomas, 2026-12-04 |
| C-15 | The form of the hand-back of a displaced prefix (design item 5, Data Flow step 6, the "Engine to `bgp-rib`" row of Boundaries Crossed, R-3). Found by the fourth design judge: the design makes it a message from the engine to the peer's deciding process and gives it no form. No path today asks the RIB to send again one prefix it believes it already sent | (a) Taken on 2026-12-05, reusing the request the reactor already sends that process: `request bgp rib refresh-selected` (`ribevents.RefreshSelectedCommand`). The condition-flip pass sends it to the peer's authenticated ordinary owner, checked against the process that registers the command and never named, through `dispatchBoundFamilyCommand`, bound to the peer, its owner, the session and the family, and the owner answers with a status once the destination settles (`runOrdinaryReadvertisePass`, `refreshSelectedCommand`). It extends by one optional trailing argument naming the prefixes handed back, after the seven bound tokens: with it, the owner queues its current selected item for those keys alone, as a fresh write with no BoRR and no EoRR, or the withdrawal when it holds no route by then; without it the command is unchanged. The reactor sends it once the final writer's locks are released, from the peer's worker, because the owner's write goes back through that writer. It is a request with an answer, not an event. It crosses the plugin protocol as every forwarded command does, through the existing `execute-command` callback (`routeToProcess`, `ExecuteCommandInput`), so `pkg/plugin/rpc` gains nothing for it. The command is a hidden one `bgp-rib` declares in Go (`plugins/rib/rib.go`), with no YANG node: `routeToProcess` finds no argument definitions for it and passes its tokens unjudged, as a declared command with no node is accepted for a compiled-in plugin (`hub-architecture.md`, "What the daemon does at start"). The argument is therefore an optional tail that `parseBoundFamilyCommand` parses, which today refuses any count but seven, and no YANG node is added. `dispatchBoundFamilyCommand`, which builds a fixed list of seven tokens, gains an optional trailing-argument parameter that only the hand-back fills; the condition-flip pass passes none. The argument description of `RefreshSelectedCommand` in `internal/core/bgp/ribevents` changes: that directory is under Subsystems changed, beside `internal/component/bgp/plugins/rib`. When the request is not answered with done (no running owner, a command its owner does not register, an error answer, or a session that ended), the reactor writes the withdrawal of P that the slot rule held back, and raises a warning as the condition-flip pass does for a command that fails (`raiseReadvertiseWarning`), so the direct route does not outlive its holder. A deciding process built on the SDK that does not take the argument gets that withdrawal on whatever answer it gives, the same class of risk as R-4. (b) The same command unchanged: the owner refreshes the whole family for one withdrawn prefix, between markers when Enhanced Route Refresh was negotiated, which puts brackets on the wire and a family's writes on every such withdrawal. (c) An event to the deciding process: an event carries no answer, so the reactor cannot tell when to write the withdrawal in its place, and it adds an event where a request already exists | Decided on 2026-12-05, see the table "Decisions of 2026-12-05": (a). `internal/core/bgp/ribevents` is under Subsystems changed |

| C-16 | What `rib from disable` reaches. Found by the tenth design judge: with `bgp-adj-rib-in` loaded (by `bgp-rpki`, which depends on it, by `bgp-rr`, which depends on it, or by `bgp/pre-policy-rib`, which requires it), a peer with `rib from disable` is replayed every eligible route learned from the other peers at session up, and those routes sit outside the reactor's refresh bracket (Facts row of `process-protocol.md`, 2026-12-05). His words were "You just decide if something goes to the rib or from the rib" (voice-transcribed). Since 2026-12-05 no migrated peer carries the line. A converted peer has no ordinary owner, so `ordinary-replay-owned` is not set for it and it is replayed to wherever an operator loads the plugin (K-5). The first question therefore concerns a peer on which an operator writes `rib from disable`, and the second, on `rib to disable`, now bears on every migrated config to which such a plugin is added: the store's reception of a converted peer's routes is what lets them reach another converted peer. It is kept because the reactor's refresh answer for such a peer, which Thomas's ruling defines, covers the peer's whole table only when nothing else writes into it (A-9) | (a) Taken on 2026-12-05, the main session's reading: a store of learned routes is a RIB too, so the peer receives from neither: the engine states the learned-replay fact and `bgp-adj-rib-in` runs no automatic replay for the peer (design item 6, item 16, AC-22). Sub-choice: the operator's `request bgp adj-rib-in replay` toward such a peer is (a1) refused, naming the peer and the line, as proposed, which keeps A-9 whole; or (a2) left as an explicit operator action whose routes A-9 and the "What is sent" row name as outside the bracket. Second question: whether `rib to disable` also keeps a peer's routes out of `bgp-adj-rib-in`, which `bgp-rpki` and `bgp/pre-policy-rib` read. Decided on 2026-12-05, on the same reading: yes. If a store of learned routes is a RIB, his words decide both directions of it, and a peer whose routes do not go to the RIB sends them to no such store either. It is also the one answer that keeps ExaBGP's behaviour on a migrated config to which an operator adds such a plugin: by his decision the migration writes `from enable` on every converted peer, so nothing on the receiving peer stops the replay, and ExaBGP sends a neighbor no route it received from another (Facts row of `exabgp-bridge.md`). It is expressed as design item 6 expresses `from disable`: the engine states, with the peer's state, that the peer's routes stay out of the RIB, the store reads that fact and stores nothing from the peer, and the engine names no plugin. A feature that needs that peer's routes in the store refuses the line at commit, naming the feature, the peer and the line, as the table of design item 3 does for the RIB; read on 2026-12-05, none of `bgp-rpki`, `bgp-rr`, `bgp-rs` and `bgp/pre-policy-rib` is given such a refusal, and the design text of this answer is design item 9. (b) "The RIB" stays the role holder alone: `bgp-adj-rib-in` keeps replaying to such a peer, the departure of item 16 disappears, and the "What is sent" row, A-9 and item 13 name its routes as outside the bracket. The second question is then answered no, and the replay toward a converted peer becomes a line of `exabgp-differences.md` | Decided on 2026-12-05, see the table "Decisions of 2026-12-05": (a) with (a1), and yes to the second question, both on the main session's reading of his words. The design text of the second answer is design item 9 and AC-26; it departs from `rib-storage-design.md`, "Adj-RIB-In route keys" (item 19 of "Documents departed from"). `bgp-rpki` and `bgp/pre-policy-rib` need no route of such a peer in the store, and a peer inside the scope of `bgp-rr` or `bgp-rs` gets no rule and no refusal (design item 9) |

### Decisions of 2026-12-05

Thomas, voice-transcribed: "Stop asking me questions you have the answer
for". The rule recorded from it (`ai/META-DECISIONS.md`, "Rules for the
main session", commit `bb8026059b`): a departure or a design choice that
follows from his rulings is decided by the main session and recorded with
its reason in the spec. This table is that record. It wins over the
Decision column above where the two differ, and no row of it is Thomas's
approval except the first.

| Choice | Decision | Decided by | Reason, and the ruling it follows from |
|--------|----------|------------|----------------------------------------|
| The script exit, which has no row above ("A process states its exit disposition at run time") | The wrapper states keep or withdraw from its script's API, an `on-exit` the operator wrote wins, and the migration copies `on-exit` as the ExaBGP config wrote it | Thomas: "ok" | His approval |
| C-4, C-8 | C-4 option (b) with C-8 option (a): a created peer is granted to its creator and to each endpoint its `api` words name, through the name map on the wrapper's run line. A name the map does not hold is refused by name | The main session | ExaBGP compatibility is agreed (`ai/META-DECISIONS-SITUATIONAL.md`, "ExaBGP compatibility"): ExaBGP records every named process on the neighbor |
| C-6 | A reload that changes a peer's `rib` lines re-establishes that peer. One that changes a running endpoint's `rib to` is refused and names a restart, as a changed `on-exit` is. An endpoint's `rib from` applies live ("A reload that changes `rib` lines") | The main session | The peer's half: his decision row of 2026-12-01 on re-establishment (`core-design.md`). The endpoint's half: his decision row of 2026-11-26 that Ze always starts (`core-design.md`), whose words "A reload whose config cannot be served stays refused as a whole" keep refused a reload the running endpoint cannot serve, since a `rib to` change needs a new incarnation and no reload starts one; and his rule that a design starts from the mechanisms Ze already has (`ai/META-DECISIONS.md`, "How agents work"): refusing reuses `RefuseChangedDeclarations`, where starting an endpoint again would be a new mechanism |
| C-7 | (a): the engine waits until the deciding process acknowledged the session | The main session | A defect, not a choice: an answer of done with nothing written is a silently wrong value, and a logic bug is fixed, never asked |
| C-9 | A peer created at run time takes its `rib` lines from the bus rule its path matches and, when none matches, from its creator ("The `rib` lines of a peer created at run time"). Every copy of a running peer's owner is resolved over one set of nodes (design item 8) | The main session | ExaBGP compatibility. The read of 2026-12-05 found that no central rule a migrated config can write covers a created peer alone. The two owner copies are a defect, which is fixed |
| C-10 | (a): the FlowSpec requirement covers only the peers whose received routes enter the RIB | The main session | The decision row of `api/architecture.md`: a peer with `to disable` keeps what it receives out of the RIB. Without it the migrated FlowSpec configs do not load |
| C-11 | (a): the direct rail replays its own record at session up, on every peer | The main session | ExaBGP compatibility: ExaBGP sends a new session every route its outgoing table holds (Facts rows of `exabgp-bridge.md`) |
| C-12 | (a): ownership of the slot at the final writer | The main session | Consequence 1 of C-2, which follows from the bus decision rows: a producer with `to disable` sends outside the RIB's election |
| C-13 | (a): a `rib` block on a BGP node is refused, with a fix line that points to `bus { participant <path> { rib { ... } } }` | The main session | His words "That option should not exist on the peer", and the decision row of `api/architecture.md` that forbids the setting there |
| C-14, first question | (a): the engine answers the refresh of a peer with `rib from disable` | The main session | RFC 2918 Section 4 requires an answer, and his route-refresh ruling row of `exabgp-bridge.md` says what is sent |
| C-15 | (a): `request bgp rib refresh-selected` with an optional prefix argument. `internal/core/bgp/ribevents` joins Subsystems changed | The main session | His rule "A design starts from the mechanisms Ze already has" (`ai/META-DECISIONS.md`, "How agents work"): it extends the request the reactor already sends the deciding process, where an event would add a second path beside it |
| C-16 | First question: (a) with (a1), the operator's replay command toward such a peer is refused naming the line. Second question: yes, `rib to disable` keeps a peer's routes out of the learned-route store (design item 9), which departs from `rib-storage-design.md`, "Adj-RIB-In route keys" (item 19 of "Documents departed from") | The main session | His words "You just decide if something goes to the rib or from the rib. The default being on", and ExaBGP compatibility for the second question |
| C-16, a peer with `rib to disable` inside the scope of `bgp-rr` or `bgp-rs` | No rule and no refusal: the store takes nothing from the peer, the owner forwards its live updates, and the owner's replay to a client that comes up later carries no route of it (design item 9) | The main session | His route-refresh ruling, the decision row of `exabgp-bridge.md`: a route-server client with `rib from disable` gets the ExaBGP answer "with no rule of its own and no refusal, because ExaBGP is not a route server and has no behaviour of its own to copy there", and his words "ExaBGP cannot be a valid route server. So, don't worry about trying to make it work with Ze" (voice-transcribed) |
| Design item 8 | Every resolution of a running peer's ordinary owner walks one node set, at load, at reload and when a peer is created or removed at run time; a running peer whose owner changes is re-established, and no other | The main session | The same rule as C-6: his decision row of 2026-12-01 on re-establishment (`core-design.md`) retries a neighbour whose effective definition requires it and forbids restarting an unrelated one. The two owner copies are a defect, which is fixed (Facts rows of `rib-transition.md`) |

## Subsystems changed

The list is the design's as Thomas answered C-1 and C-2, the switch on the
bus, with the choices decided on 2026-12-05.

`internal/component/config/yang` is not on the list, and was checked. Its
participant synthesizer (`bus_participants.go`, `compiled_participants.go`,
`participant_source.go`) grafts a `bus` container that uses the
`participant-bus` grouping onto each registered participant node, a BGP
peer and group included. The `rib` block is kept out of that grouping, so
the graft is unchanged and offers no `rib` block on a BGP node. The block
sits on the `endpoint` and `participant` lists of the bus module itself,
and it reaches the compiled filter through the bus validation of
`internal/component/config` and the bus block value of
`internal/component/plugin`, which are listed. The `bus-participant-path`
validator checks a path's syntax alone and is unchanged.

- `internal/component/plugin/yang` - the `rib` block on the `endpoint` and `participant` lists, not in the `participant-bus` grouping
- `internal/component/plugin` - the bus block value that carries a participant's rules from the config to the compiled filter (`BusBlock`, `ParseBusBlockFromMap`, `bus_config.go`) gains the two `rib` lines; the peer's state (`PeerInfo`, `types_bgp.go`) gains the captured learned-replay fact beside `SelectedOwner` (design item 6)
- `internal/component/config` - the bus validation reads the `rib` block of an endpoint entry and of a central participant entry and merges it into the participant's block (`parseSingleEndpointConfig`, `applyCentralParticipantOverrides`, `mergeBusBlocks`, `bus_validate.go`); the parse refuses a `rib` block on a BGP node, which the schema does not hold there, and its refusal carries the fix line that names the central form (AC-19, C-13, the last bullet for this directory below)
- `internal/component/plugin/server` - the `rib` lines in the compiled filter; the owner resolution answers none for `rib from disable`; the validator of dissemination grants passes over a node that says `rib to disable` (design item 7); the exit disposition operation; the created peer in its creator's send targets; the reload rule of C-6
- `internal/component/bgp/server` - the peer-up delivery loop records the deciding process's acknowledgement for the session; the state and refresh projections (`selectedStatePeer`, `selectedRefreshPeer`) and the typed state event carry the learned-replay fact (design item 6)
- `internal/component/bgp` - the JSON event (`event.go`) gains the learned-replay member beside `ordinary-replay-owned` (design item 6)
- `internal/component/bgp/format` - the text and JSON writers of the state event write the learned-replay member, as they write `ordinary-replay-owned` (design item 6)
- `internal/component/bgp/plugins/adj_rib_in` - both state handlers skip the automatic peer-up replay, stored routes and FlowSpec rules, for an UP carrying the learned-replay fact and still report the session ready; the plugin records the fact with the peer's state and `request bgp adj-rib-in replay` refuses such a target (design item 6, AC-22)
- `internal/component/bgp/config` - the owner resolution at load; the feature requirement check reads a peer's `rib to`: the FlowSpec requirement covers only the peers whose routes enter the RIB (C-10), and redistribution of BGP and explicit `aigp` refuse the line
- `internal/component/bgp/reactor` - the sender's `rib to` in the choice of rail; the published owner snapshot records that its answer of none comes from `rib from disable`, and `selectedDestinationForSession` hands that fact to the peer's state (design item 6); the replay of the direct record in the session's initial routing update and on a refresh; the final writer's slot rule (the mark of a slot a direct route holds, the hold-back of the RIB's selected write, the record of a displaced RIB route and its hand-back, the hold-back of a direct withdrawal of a slot the RIB's route holds with its own answer, Info line and per-peer counter, C-12); a peer's `rib to` as an input of the session-restart decision (C-6); the creator recorded with a created peer; the repeat offer joins; the session's record of the deciding process's acknowledgement, and the wait of an origin offer on it; the cleanup reads the stated disposition; the answer to a ROUTE-REFRESH and to `clear bgp rib out` for a peer with `rib from disable`, with its own bracket and the engine as a holder of an unfinished Begin (C-14); the condition-flip pass rebuilds the direct rows of such a peer from the direct record (C-14); both read each slot's stored sent receipt from the session's Adj-RIB-Out and carry it; the endpoints a creation grants, recorded with the created peer (C-4)
- `internal/component/bgp/plugins/rib` - sends a peer with `rib from disable` nothing, at session up, on a refresh and on `clear bgp rib out`, telling it from the learned-replay fact; leaves direct routes out of its peer-up replay; sends its route again for a handed-back prefix, on `request bgp rib refresh-selected` restricted to the prefix (C-15)
- `internal/core/bgp/ribevents` - the argument description of `RefreshSelectedCommand` gains the optional trailing argument that names the handed-back prefixes (C-15)
- `internal/component/bgp/plugins/cmd/rib` - the front of `clear bgp rib out` asks the reactor to resend for the selected peers the RIB does not feed, and joins the two answers (C-14)
- `internal/component/bgp/plugins/cmd/peer` - `create bgp peer` hands the reactor the creating participant and the endpoints it grants (C-4, C-8)
- `internal/component/bgp/route` - the sentinel `ErrWithdrawHeldForRIB` beside `ErrWithdrawWithheld`, for a direct withdrawal the slot rule holds back because the RIB's route holds the prefix on the peer (C-12, item 15)
- `internal/component/bgp/plugins/cmd/update` - the update command's answers take `route.ErrWithdrawHeldForRIB` as a warning on `done`, as they take `route.ErrWithdrawWithheld` (C-12, item 15)
- `internal/component/bgp/plugins/cmd/announce` - the announce registry's retraction takes `route.ErrWithdrawHeldForRIB` as a success with its reason logged, as it takes `route.ErrWithdrawWithheld` (C-12, item 15)
- `internal/component/plugin/process` - the disposition a process incarnation stated
- `pkg/plugin/rpc` - the operation's method and input; the held-back disposition of a selected write (C-12); the learned-replay member of `StructuredEvent`, reset with the event's other members (design item 6); nothing for the hand-back of a displaced prefix, which rides the existing `execute-command` callback (C-15)
- `pkg/plugin/sdk` - the call a plugin makes
- `internal/core/ipc/yang` - the operation's YANG
- `internal/plugins/exabgp` - the wrapper states its disposition; it reads the map from ExaBGP process name to endpoint name from its run line (C-4)
- `internal/exabgp/bridge` - the version decision reports to the wrapper; `create neighbor` and `peer create` carry their `api` names as endpoints (C-4)
- `internal/exabgp/migration` - `rib { to disable; from enable; }` on every script endpoint and converted peer; `on-exit` as the ExaBGP config wrote it; the name map on each wrapper's run line (C-4); the comment of `neighborNeedsRIB` (`migrate.go`), which says ze keeps a script's routes across a reconnect only in the RIB plugin and which the reactor's replay of the direct record makes stale, rewritten to what a migrated config still needs `bgp-rib` for (the refresh answer, graceful restart)

Added with the decisions of 2026-12-05, in directories the list above already names:

- `internal/component/plugin/server` - the declaration check compares the `rib to` of each endpoint the daemon runs and refuses a reload that changes it (C-6); every owner resolution walks the running peers and one node per dynamic group's template (design item 8); a created peer's compiled filter carries its creator's `rib` lines when no bus rule matches its path (C-9)
- `internal/component/bgp/reactor` - the graph it publishes carries the template nodes; the settings owners are resolved again when a peer is created or removed, a reload's resolution counts the created peers it keeps, and a running peer whose owner changes is re-established (design item 8); the creator's `rib` lines recorded with a created peer (C-9); the fact that a peer's routes stay out of the RIB, captured for its state (design item 9)
- `internal/component/plugin` - the peer's state (`PeerInfo`) gains the fact that the peer's routes stay out of the RIB, beside the learned-replay fact (design item 9)
- `internal/component/bgp/server` - the state projection carries that fact (design item 9)
- `internal/component/bgp` - the JSON event gains its member (design item 9)
- `internal/component/bgp/format` - the text and JSON writers of the state event write it (design item 9)
- `pkg/plugin/rpc` - the typed event gains its member (design item 9); the hand-back rides the existing `execute-command` callback, so the package gains nothing for C-15
- `internal/component/bgp/plugins/adj_rib_in` - the store takes nothing from a peer whose state carries that fact and ignores a validation decision that names it; the pre-policy view is unchanged (design item 9, AC-26)
- `internal/component/bgp/plugins/cmd/peer` - the save of the running peers writes a created peer's inherited `rib` lines as its central entry (C-9)
- `internal/component/config` - the fix line of the refusal of a `rib` block on a BGP node, registered for that name (C-13)

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the `rib` block, the operation's
   registration and the creator record exist and do nothing yet
   - Tests: the sixteen rows of the Wiring Test table
   - Verify: each fixture still fails for its recorded reason
2. **Phase: The `rib` block** -- the compiled filter, the choice of rail, the
   owner resolution, the validator's `rib to disable` opt-out (design
   item 7), the RIB's reception, the replay of the direct record,
   the slot rule of the final writer with its held-back answer and the
   hand-back of a displaced prefix, the FlowSpec requirement, the migration,
   the reload rule. Pages rewritten in this phase, each to the rule the
   design states: `process-protocol.md`, "Mutating local-origin intake"
   (the three statements of item 7 of "Documents departed from") and
   "Original local output across process and Peer lifetimes" (direct output
   around the provider, the paragraph on a direct entry and a selecting
   process, the sentence on a manual withdrawal and the sentence on the
   restoration path), and the sentence of "Mutating local-origin intake" on
   SENT replay; `update-building.md`, "Local Duplicate Evidence in the Shared
   Adj-RIB-Out" (the peer-up replay sentence, the RFC 2918 paragraph for
   a route-server client with `rib from disable`, item 13, and the
   paragraph on a selecting process's Begin, which gains the engine's own
   Begin) and
   "Selected-route transactions", and "A Withdrawal Names a Route This
   Connection Advertised" (the exception of item 15); `api/architecture.md`,
   "Feature Requirements"; `rib-storage-design.md`, "Bounded selected
   output", and `bgp/replay-cursor.md`, "What it buys", for the refresh of a
   peer the RIB does not feed (C-14), which this phase also builds, for the
   paragraph on peer-up replay, which is rewritten with the peer-up replay
   sentence of `update-building.md` (item 12), and for the paragraph on the
   condition-flip rebuild, which gains the reactor's rebuild for a peer with
   `rib from disable`
   - Also built here: the condition-flip pass rebuilds the direct rows of a peer with `rib from disable` from the direct record (C-14); the learned-replay fact, its capture and projection, and its readers in `bgp-adj-rib-in` and `bgp-rib` (design item 6), with the pages it makes wrong: `process-protocol.md`, a paragraph beside the one on `ordinary-replay-owned`; `api/architecture.md`, "The model", a sentence beside its one on the same advisory; and `rib-storage-design.md`, "Bounded selected output", the sentence of item 16
   - RFC tags: the reactor's refresh answer for a peer with `rib from disable` needs tests tagged with `standards/rfc/short/rfc2918.md` requirement 4-3 (re-advertise the Adj-RIB-Out of the family) and `rfc7313.md` requirements 4-1 (a BoRR before the re-advertisement that answers a received ROUTE-REFRESH) and 4-2 (an EoRR after it); `rfc7313.md` requirement 4-13 (a locally initiated refresh bracketed with BoRR and EoRR) tags only the `clear bgp rib out` leg. Each tagged test carries its discrimination record (`./le rfc record`, run by the main thread)
   - Tests: `TestReactorAnswersRefreshForPeerRIBDoesNotFeed`, `TestSelectedWriteHeldBackOnDirectHeldSlot`, `TestWithheldAndHeldForRIBAnswersStayDistinct`, `TestFlowSpecRequirementSkipsRIBToDisabledPeer`, `TestRIBBlockCompilesIntoParticipantFilter`, `TestOwnerResolutionAnswersNoneForRIBFromDisabledPeer`, `TestOfferOriginBatchKeepsRIBToDisabledSenderDirect`, `TestDirectRecordReplayedAtSessionUpAndRefresh`, `TestDirectWithdrawalHandsPrefixBackToRIB`, `TestMigrateWritesRIBLinesAndOnExitAsWritten`, `TestReloadRIBLineChange`, `TestReadvertisePassRebuildsDirectRowsForRIBFromDisabledPeer`, `TestSentHistoryReplayLeavesDirectRowsToReactor`, `TestStateProjectionCarriesLearnedReplayFact`, `TestAdjRIBInSkipsReplayForRIBFromDisabledPeer`, `TestDisseminationValidatorTakesRIBToDisableAsOptOut`; `TestDisseminationSettingsPreservesUnreadDynamicSources` stays green and is not edited
   - Also built here, from the decisions of 2026-12-05: the owner resolution over one set of nodes and the re-establishment it brings (design item 8); the store's reception of a peer with `rib to disable` (design item 9); the refusal of a reload that changes a running endpoint's `rib to` (C-6), with the row of `hub-architecture.md` it makes wrong; the fix line of the refusal of a `rib` block on a BGP node (C-13). The lines a created peer inherits are built in phase 4 with the creator record (C-9), with the case that "Groups and Dynamic Peers" of `api/architecture.md` gains
   - Tests added with them: `TestOwnersResolvedOverOneNodeSet`, `TestStoreTakesNothingFromRIBToDisabledPeer`, `TestReloadRefusesChangedEndpointRIBTo`, and in phase 4 `TestCreatedPeerCarriesCreatorRIBLines`
   - Verify: clusters 1, 2, 4 and api-on-exit-configured turn green; `api-teardown` stays green; AC-15 to AC-19 and AC-22 to AC-26
3. **Phase: The exit disposition** -- the operation, both readers, the
   wrapper
   - Tests: `TestExitDispositionPrecedence`, `TestExitDispositionReadByBothCleanups`
   - Verify: api-no-respawn and api-on-exit-v4-keep turn green
4. **Phase: The creator grant**
   - Tests: `TestCreatedPeerIsInCreatorSendScope`, `TestWrapperMapsAPINamesToEndpoints`
   - Verify: api-v6-vocabulary turns green; AC-21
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
- [ ] AC-1 to AC-26 all demonstrated
- [ ] The scoped tests pass, run by the main thread: `./le test functional exabgp`, `./le test functional plugin`, and the package tests of each directory under Subsystems changed
- [ ] Every A-N confirmed or broken, none `unvalidated`

## Owed before `design`

1. Done on 2026-12-04: Thomas answered C-1 and C-2, then moved the switch to
   the bus; the answer is a decision row of `docs/architecture/exabgp-bridge.md`
   (rewritten, committed in `fe445dba72` with his `Decision-changed` line)
   and of `docs/architecture/api/architecture.md`. C-3 and C-5 are resolved by
   it. The second question of C-14 was answered by his ruling the same day,
   recorded as a decision row of `exabgp-bridge.md`. Done on
   2026-12-05: he approved the script exit with "ok", and the main session
   decided C-4, C-6 to C-13, the first question of C-14, C-15 and C-16,
   and the twenty-one other `departs` rows, under his rule that a choice or a
   departure which follows from his rulings is decided and recorded with
   its reason (`ai/META-DECISIONS.md`, commit `bb8026059b`). The table
   "Decisions of 2026-12-05" and the authority table of "Documents
   departed from" are the record, and nothing here waits on his word. On 2026-12-05 he set the
   migration's lines to `rib { to disable; from enable; }` (C-2); the
   decision row of `exabgp-bridge.md` was rewritten and committed in
   `7d38852082`. A converted peer of a migrated config has no ordinary
   owner (K-2), so the 18 cases do not rest on item 7 or on the first
   statement of item 5, which arise once a peer feeds the RIB: they rest
   on the departures the first paragraph of "Documents departed from"
   lists. C-14, the first question of C-16 and items 13 and 16 concern an
   operator-written `rib from disable` alone; the second question of C-16
   bears on a migrated config to which an operator adds a plugin that
   loads `bgp-adj-rib-in`; and C-9 widens, because a peer a script creates
   sends to the RIB and so makes the RIB the owner of every converted
   peer.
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
   `exabgp-bridge.md` (K-8, "Script exit, respawn, and route ownership";
   "A neighbor command is one of three things", the `api <process>` row of
   its table and the paragraph after it, item 14; and a sentence in "Bus
   scoping replaces ExaBGP's neighbor `api` block" naming the creator
   grant), `process-protocol.md` (K-8; the new operation and the held-back
   disposition; the hand-back request, in the form C-15 settles; "Mutating local-origin intake", the three statements on an
   offer or a refusal before direct output; "Original local output across
   process and Peer lifetimes", for consequence 1, for the paragraph on a
   direct entry and a selecting process, and for the `on-exit` paragraph
   that says the wrapper decides nothing at exit),
   `update-building.md` ("Local Duplicate Evidence in the Shared
   Adj-RIB-Out", the peer-up replay sentence, the slot rule and the
   exception to the RFC 2918 paragraph, item 13, and, in the paragraph on
   a selecting process's Begin ("Only a successful End from that
   incarnation clears it"), which this design does not depart from,
   a sentence that the reactor's own Begin, for the refresh of a peer with
   `rib from disable` (C-14), leaves an obligation the engine holds, which
   only the reactor's End or the end of the session clears and no process
   can end; "Selected-route
   transactions", the meaning of a direct withdrawal; "A Withdrawal Names a
   Route This Connection Advertised", the exception of item 15 and the new
   sentinel, line and counter in its "What an operator sees" row),
   `exabgp-differences.md` (K-7, and the `on-exit` bullet),
   `api/architecture.md` (the bus syntax, the FlowSpec row of "Feature
   Requirements", and in "The model" a sentence naming the learned-replay
   fact beside the one on `ordinary-replay-owned`), `config/syntax.md` (the `rib` block),
   `api/architecture.md` again (the paragraph that begins "Peer-output
   ownership can be declared separately from bus filters", which gains the
   validator's `rib to disable` opt-out, design item 7),
   `rib-transition.md` (the first Facts row, whose sentence that nothing
   excuses the refusal is corrected in the phase that builds the opt-out),
   `docs/guide/route-reflection.md` ("Without Route Reflection", which
   tells the operator to attach `bgp-rib` to the source and destination
   peers and states no refusal: a sentence on a peer that says `rib to
   disable`, which grants no received UPDATEs and is not refused for it),
   `docs/exabgp/exabgp-migration.md` (the `rib` lines, the `on-exit` rule
   and the name map of the run line), `api/commands.md` (the endpoints
   `create bgp peer` grants), `rib-storage-design.md` and
   `bgp/replay-cursor.md` (who answers the refresh of a peer the RIB does
   not feed; for the second, also the paragraph on peer-up replay, item 12,
   and the paragraph on the condition-flip rebuild), `rib-storage-design.md`
   again ("Bounded selected output", the sentence of item 16 on the replay
   claims and the unheld-role fallback; "Adj-RIB-In route keys", the
   sentence of item 19 on one entry per received route),
   `docs/guide/rpki.md` ("Validation Flow", step 3, item 19),
   `process-protocol.md` again (the sentence on SENT replay, the
   sentence on a manual withdrawal, the sentence on the restoration
   path, and a paragraph naming the learned-replay fact beside the one on
   `ordinary-replay-owned`) and the configuration guide. "What a Withdrawal Carries" of `update-building.md` (C-3) was
   rewritten on 2026-12-04.
7. From the earlier capture, still owed: reproduce each of the 18 failing
   cases through `le test exabgp api` and record its failure output beside
   its cluster; run each of the 9 cluster 1 cases against ExaBGP in proof
   mode (`--dut exabgp`) to record the bytes the pinned ExaBGP sends;
   reproduce cluster 6 in CI with the daemon log.
8. The design judge, then the main session presents the design. The
   latest refused digest is 2f9d01186140 (below). Digest ac46c1009f60
   was refused before it, for five
   defects: a decision row of `config/syntax.md` with no verdict; the
   validator that refuses the migrated config before any owner is
   resolved, which no design text changed; a dynamic group's template as
   a source, missing from the Facts rows; a Wiring Test row that credited
   `api-ipv6.ci` with more than it proves; and two rows that still
   credited the script's line with the recorded bytes. This text answers
   each (design item 7, AC-24, the two corrected Facts rows of
   `rib-transition.md`, the Wiring Test rows, K-9). A judge approved that text on
   digest 41b2d803c689, which superseded ac46c1009f60. The text then
   gained the decisions of 2026-12-05 and the design they needed (design
   items 8 and 9, the sections on a created peer's lines and on a reload,
   two `departs` rows and one verdict), and was revised again the same
   day: a `departs` row for design item 9 (item 19 of "Documents departed
   from"), five Facts rows on `rib-transition.md` and `api/architecture.md`
   cited as `agrees` rows, the verdicts of the `config/syntax.md`,
   `core-design.md`, `process-protocol.md` and `api/commands.md` rows
   brought to the decisions, and the decision on `bgp-rr` and `bgp-rs`.
   A judge refused that text on digest 2f9d01186140 for three defects: a
   paragraph saying the 18 cases need Thomas's approval, no `departs` row
   for `docs/guide/rpki.md`, "Validation Flow", step 3 (item 19), and
   AC-26 naming the `bgp-rr` and `bgp-rs` point as reported rather than
   decided. This text answers each, adds the row (twenty-seven `departs`
   rows on ten pages), states as decided the wording that still read as
   pending, and cites the rulings in the Reason cells of C-6 and C-15.
   A judge refused digest 041b025f4a01 on four wordings alone: two rows
   that still called the `bgp-rr` and `bgp-rs` point of design item 9
   reported (the Existing Mechanisms row on the learned-route store, the
   `agrees` row on the `exabgp-bridge.md` Fact of a neighbor sent no route
   from another), "once C-15 is answered" in the "Bound selected refresh
   request" row, and "The simplest correct answer" as the ruling of item
   17's authority row. This text states the decided behaviour in the two
   rows, the directory as listed, and the rulings the C-6 row of
   "Decisions of 2026-12-05" cites; the design is unchanged.
   One more design judge is owed, on digest f499d3cd59da, which
   supersedes 041b025f4a01 and 2f9d01186140.
9. Points for the main session, found on 2026-12-05 while answering that
   refusal and read at the producing code the same day. Each states what
   the read settled and what was left then. Item 10 says where each stands
   since the decisions of that day, and wins where the two differ.
   1. Settled by reading: the refresh of a converted peer. The
      route-refresh decision row of `exabgp-bridge.md` is worded for a
      peer with `rib from disable`. A converted peer keeps `rib from
      enable` and has no ordinary owner, and the design answers it with
      `bgp-rib`'s sent-history refresh. `bgp-rib` keeps a peer's sent
      rows across a session end, and that refresh collects the rows of
      the family with no test of the session that wrote them and offers
      each to the engine (third Facts row of `rib-transition.md`, A-1),
      so the row does not have to be widened to a peer with no ordinary
      owner. Once the RIB owns the peer, its
      refresh finds a direct row only when the row carries the current
      session, which the design gives it by having the reactor's replay
      at session up written as a direct announce with no replay marker
      (design item 4, A-10). Left: which reactor writes set that marker;
      the commit of a replay offer; and what the offer does with the row
      of a route its script lost while the session was down, which is
      still in the inventory and is no current direct contribution (A-7).
      AC-9's "not sent again" rests on that for the refresh leg.
   2. A possible difference with the reason recorded in Thomas's decision
      row, reported and not resolved: the row says the `from` line
      matters once the operator adds a source that feeds the RIB. In the
      code only a node of the delivery graph is such a source, a peer or
      a dynamic group's template: the RIB becomes a converted peer's
      owner when one of them grants it the source set, and nothing else
      is walked (first Facts row of `rib-transition.md`). A producer
      that keeps `rib to enable` and a redistributed route are offered to
      origin intake only toward a peer that has an ordinary owner
      (`offerOriginBatch`), so toward a converted peer of a migrated
      config they stay on the direct rail and reach it whatever its
      `from` line says: for them the line changes nothing until a peer
      sends to the RIB. Not read: `checkRedistributionRequirements`, and
      the path between the redistribution consumer's command
      (`InjectRoute`) and that partition. Whether his words cover a peer
      alone, or the design should make another source count, is his to
      say. The decision row is not edited here.
   3. Read: a peer created at run time moves no running peer's choice of
      rail, so api-v6-vocabulary runs on neither design item 1 nor
      item 7 of "Documents departed from" while its created peer exists
      (second Facts row of `rib-transition.md`, K-2). Found by the same
      read, and left for C-9: the state facts read another copy of the
      owner, resolved again at a peer's next session against the live
      graph, which holds the created peer. A converted peer that
      reconnects while a created peer feeds the RIB is then an ordinary
      destination for `bgp-rib` and still direct for a producer. That
      holds in today's code for any config whose first source peer is
      created at run time. C-9's answer has to say which copy a creation
      leaves in force. Not read: that a reload's candidate set holds the
      created peer.
   4. `bgp-adj-rib-in` on a migrated config. A converted peer has no
      ordinary owner, so wherever an operator loads the plugin its
      automatic replay sends a converted peer the routes the other
      converted peers sent (K-5). C-16 now proposes an answer to its
      second question: on the reading that a store of learned routes is a
      RIB, `rib to disable` keeps a peer's routes out of that store too.
      Superseded by point 10.4: the main session decided it on 2026-12-05,
      and its design text is design item 9, AC-26, the `departs` row of
      item 19 of "Documents departed from" and their rows.
   5. Found on 2026-12-05 while answering the refusal of digest
      ac46c1009f60, and read the same day. Settled by reading: the
      validator that runs before the owner resolution refuses the
      migrated config, and design item 7 changes it. The rule of that
      item is the main session's reading of Thomas's decisions, shown to
      him with the design. Left:
      - Where a dynamic group's template takes its `rib` lines. Its node
        carries the group's path when its settings carry the group's
        name, which was not read. Whether a central `bus { participant
        <path> }` entry on that path reaches the template, and the peers
        the group accepts, was not read. C-9's answer has to cover it
        with the created peer.
      - The second disagreement of the two readers. A template that is
        the RIB's only source makes the RIB the settings owner of each
        converted peer from the load, while the live graph has no source
        until one of its peers grants the set (second Facts row of
        `rib-transition.md`). C-9's answer has to say which copy stands.
      - A process start outside a configure attempt runs the validator
        against the live graph (`validateDisseminationForProcess`,
        `Server.ValidateDisseminationBindings`), which holds no
        template. Inferred, not observed: on a config whose only source
        is a template with no member, that start is refused today. It is
        today's behaviour and this design does not change it; whether it
        is a defect was not settled.
      - Whether the graph of the config check holds the templates
        (`compileBGPBusContext`, not read).
10. Where the points of item 9 stand, and what is still owed, since the
    decisions of 2026-12-05.
    1. Point 1, read further. For the marker: the reactor's own writers
       of configured and default-originate routes pass no replay marker
       (a Facts row of `rib-transition.md`), and a direct announce batch
       sets none (A-10). Still owed, a read:
       the replay offer from its call of `classifyLocalReplaySource` to
       its commit (`replay_transition.go`), for the row of a route its
       script lost while the session was down, which that function names
       other local. Still owed, a run: the case of AC-9 in which the
       script exits without `keep` while the session is down, followed by
       a ROUTE-REFRESH, in `api-refresh-on-converted-peer`
       (`./le test functional exabgp`), which is red if the route is sent
       again.
    2. Point 2, closed. The main session corrected the decision row of
       `exabgp-bridge.md` to "once a peer, or a dynamic group's template,
       sends its received routes to the RIB", which is what the code has;
       it landed in `1359dbe723` with Thomas's `Decision-changed` line.
       The spec follows that wording.
    3. Point 3, closed by design item 8. Read: a reload's candidate set
       does not hold a created peer its file does not declare, so no
       reload brings the two copies of the owner together (a Facts row of
       `rib-transition.md`).
    4. Point 4, written: design item 9, AC-26, the `departs` row of item
       19 and their rows. Read: `bgp-rpki` and `bgp/pre-policy-rib` need
       no route of a peer with `rib to disable` in the store. Decided by
       the main session on 2026-12-05: a peer inside the scope of `bgp-rr`
       or `bgp-rs`, whose replay to a later client reads the store, gets
       no rule and no refusal (the row of design item 9, the table
       "Decisions of 2026-12-05"). Not read: the callers of `request bgp adj-rib-in replay`
       in `plugins/rs`, which the comment of `replayCommand` names for its
       cut-bounded form. If a route server still calls it for a client it
       holds, the refusal of C-16 (a1) has to let that caller through.
    5. Point 5. Read: a template's node carries the group's path, a
       central entry on that path reaches the template and its members,
       and the graph of the config check holds the templates
       (`buildBGPDeliveryPeersFromTree` adds one node per dynamic group).
       These are Facts rows of `rib-transition.md` and `api/architecture.md`.
       Closed by design item 8: the second disagreement of the two
       readers, and the process start judged against a graph with no
       template.
    6. Owed reads that stay, each named in its row: A-8 (the queue
       drain's write and `holdsLocal`), A-9 (the callers of the final
       writer, for a forwarded write from a process that is not the
       peer's explicit owner), the seam that carries the fix line of
       C-13, and the legs design item 8 names.
    7. Owed runs that stay: the two-peer run of A-2, and item 7 above.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `refactor-removes-feature.md` | 2026-12-03 | ExaBGP 5.0.15 API compatibility via OriginIntake and selectedDispatch |

---

## Implementation Summary

### What Was Implemented
- **Bus `rib { to enable | disable; from enable | disable; }` block & YANG schema** (`3be9c1835d`): added `rib` container under `bus { endpoint }` and `bus { participant }` in `internal/component/plugin/yang/ze-plugin-conf.yang`, parsed in `internal/component/plugin/bus_rib.go` (`ParseBusRIBConfig`), compiled into `ParticipantFilter` in `internal/component/plugin/server/bus_filter_rib.go`, surfaced in `show config running | implied` and `show event delivery` (`autoload_reasons.go`, `delivery_graph.go`), and refused when misplaced under `bgp` / `bgp peer` / `bgp group` via `config.MustRegisterMisplacedBlock` (`internal/component/config/misplaced_block.go`, `internal/component/bgp/config/register.go`).
- **Endpoint exit disposition & run-time protocol** (`3be9c1835d`, `6ce857621d`, `3bac42046d`): added `SetExitDisposition` RPC/engine op (`pkg/plugin/rpc/exit_disposition.go`, `pkg/plugin/sdk/sdk_exit_disposition.go`, `internal/component/plugin/server/dispatch_exit_disposition.go`) and authoritative precedence `operator leaf -> runtime statement -> withdraw` (`internal/component/plugin/process/exit_disposition.go`), read identically by reactor cleanup (`internal/component/bgp/reactor/origin_runtime.go`) and participant-exit events. Removed YANG default on `on-exit` so unwritten vs written `withdraw` stay distinct (`A-5`).
- **ExaBGP migration & wrapper** (`6ce857621d`): `ze exabgp migrate` (`internal/exabgp/migration/migrate.go`, `migrate_bus.go`) emits `rib { to disable; from enable; }` on each script endpoint and converted peer's `bus { participant }` entry, emits `--api-endpoint <name>=<endpoint>` map arguments, preserves `on-exit` as written, and emits migration warnings naming the `rib` lines. The wrapper (`internal/plugins/exabgp/`, `internal/exabgp/bridge/bridge_neighbor.go`) maps `create neighbor ... api <names>` through `--api-endpoint`, refuses unknown API names, and reports `keep` at run time when held to API 4.
- **Dissemination validator opt-out, owner unification & reload gates** (`3be9c1835d`, `3bac42046d`, `681e68ebde`, `fd9205e581`): `validateDisseminationProcess` (`internal/component/plugin/server/dissemination_validate.go`) treats `rib { to disable; }` as an explicit source opt-out for the ordinary owner while preserving refusals on unstated narrowed rules and explicit role claimants. `resolveDisseminationSettingsWithRIB` / `publishDeliveryGraphLocked` / `reconcileRunningDisseminationOwners` (`internal/component/bgp/reactor/dissemination_snapshot.go`, `delivery_graph.go`) unify owner resolution across load, reload, runtime creation/removal, and dynamic-group templates. `Server.RefuseChangedEndpointRIBTo` (`internal/component/plugin/server/reload_declarations.go`, `cmd/ze/hub/main_reload.go`) refuses live `rib to` flips on running endpoints while allowing peer `rib` flips to re-establish sessions; `reload.go` installs candidate bus config before `VerifyConfig` and `runTxCoordinator` and restores on failure.
- **State/refresh bus fact projection, RIB & Adj-RIB-In guards** (`af4fc1ff97`): `selectedStatePeer` / `selectedRefreshPeer` (`internal/component/bgp/server/selected_state.go`) project `rib-from-disable` and `rib-to-disable` on UP state events (and `rib-from-disable` on ROUTE-REFRESH) across typed, JSON, and text rails. `bgp-rib` skips peer-up SENT replay of direct rows (`collectPeerUpReplay`), honors `SelectedHeldBack`, supports prefix-restricted `refresh-selected`, and leaves `rib-from-disable` peers to the reactor. `bgp-adj-rib-in` skips replay and refuses `request bgp adj-rib-in replay` for `rib-from-disable` peers, and stores nothing and ignores validation decisions for `rib-to-disable` peers while letting `bgp-rpki` and `bgp/pre-policy-rib` operate cleanly.
- **Reactor direct-origin rail, slot arbitration, hand-back & refresh** (`681e68ebde`, `3bac42046d`, `56b8eab08d`): `offerOriginBatch` keeps `rib to disable` senders on the direct rail, joins concurrent duplicate offers (`TestOfferOriginRepeatJoinsInFlightOffer`), and waits for the ordinary owner's peer-up delivery latch (`TestOfferOriginWaitsForOwnerPeerUpDelivery`). `adjOutWrite.allow`, `writeSelected`, and `writeWithdrawNLRIBatch` enforce `directHeld` / `displacedRIB`, returning `rpc.SelectedHeldBack` for held-back selections, handing prefixes back via prefix-restricted `refresh-selected` on last direct withdrawal, and returning `route.ErrWithdrawHeldForRIB` (distinct from `route.ErrWithdrawWithheld`) when a direct withdrawal targets a RIB-held slot. `ResendDirectAndConfiguredForPeer` (`internal/component/bgp/reactor/reactor_rib_refresh.go`) and `rebuildDirectOriginsForFamily` (`reactor_readvertise.go`) answer ROUTE-REFRESH, `clear bgp rib out`, and condition flips for `rib-from-disable` peers with BoRR/EoRR bracketing when Enhanced Route Refresh is negotiated, and `mayForwardOrRelay` blocks non-explicit forwards toward `rib-from-disable` peers.
- **Created-peer grants & inherited `rib` lines** (`3be9c1835d`, `3bac42046d`, `681e68ebde`): `recordCreatedPeerSendGrants` (`delivery_graph.go`), `AddDynamicPeerWithGrant` (`reactor_peers.go`), and `create bgp peer` (`plugins/cmd/peer/create.go`) grant target-only send scope to the creator and named `grant-endpoint` arguments, inherit creator `rib` lines when no central rule matches, persist them on `save`, and reconcile running owners.
- **Functional, interop & RFC coverage** (`d43760f975`, `56b8eab08d`, `c2a77a318b`, `63ea9745be`): promoted 14 new `.ci` functional tests (`13 test/plugin/*.ci`, `1 test/reload/reload-refuses-changed-endpoint-rib-to.ci`), tightened `test/plugin/update-text-sr-policy-addpath.ci` and 6 ExaBGP compat fixtures, added FRR 10.7.1 `refresh-rib-from-disable` interop scenario and checker, and rejudged/resealed RFC 2918, 7313, 5575, 7606, 7752, 7911, 9494, and 9552 audit rows.

### Bugs Found/Fixed
- **Candidate bus config installed after reload tx coordinator** (`fd9205e581`): `Server.reloadConfig` (`internal/component/plugin/server/reload.go`) previously installed the candidate bus config only after `runTxCoordinator`, causing reload peer reconciliation to evaluate against stale `rib` lines. Fixed by installing candidate bus config before `VerifyConfig` and restoring on error; covered by `TestReloadInstallsCandidateBusConfigBeforeTxCoordinatorAndRestoresOnFailure` (`internal/component/plugin/server/reload_bus_ordering_test.go`).
- **Peer-up delivery latch race** (`56b8eab08d`): `startEstablishedSession` could allow an immediate `update text` offer to race ahead of `announceEstablished` creating the delivery latch. Fixed by arming the owner peer-up delivery latch before releasing the session; covered by `TestOfferOriginWaitsForOwnerPeerUpDelivery` (`internal/component/bgp/reactor/rib_origin_intake_test.go`) and tightened `test/plugin/update-text-sr-policy-addpath.ci`.
- **`create bgp peer` family default prefix-max omitted** (`56b8eab08d`): runtime-created peers built via `create bgp peer` omitted negotiated family handling for API-created direct peers. Fixed in `internal/component/bgp/reactor/reactor_peers.go` and `internal/component/bgp/plugins/cmd/peer/create.go`; covered by `test/plugin/api-create-neighbor-direct.ci` and `test/plugin/api-create-neighbor-api-second-process.ci`.
- **Stale withdrawal-rail sentence in `docs/architecture/update-building.md`, "What a Withdrawal Carries"** (found during closure Design Documents Lens): prose still stated the bus `rib` block was "not built yet". Updated in Commit A to state the implemented producer-selected rail rule.

### Documentation Updates
- Updated all 10 departed design/guide pages (`docs/architecture/exabgp-bridge.md`, `docs/exabgp/exabgp-differences.md`, `docs/exabgp/exabgp-migration.md`, `docs/architecture/api/process-protocol.md`, `docs/architecture/update-building.md`, `docs/architecture/bgp/replay-cursor.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/guide/rpki.md`, `docs/architecture/api/architecture.md`, `docs/architecture/hub-architecture.md`) and 7 supporting pages (`docs/architecture/config/syntax.md`, `docs/architecture/api/commands.md`, `docs/guide/route-reflection.md`, `docs/architecture/testing/interop.md`, `docs/architecture/rib-transition.md`, `docs/guide/configuration.md`, `docs/guide/plugins.md`), each carrying updated `<!-- source: ... -->` and `<!-- test: ... -->` anchors matching the landed symbols.
- Added news fragment `website/changes/fragments/exabgp-origin-intake-compatibility.md`, closed owned journal row in `plan/journal/refactor-removes-feature.md`, and marked closed in `plan/records/release-user-defects-by-impact.md`.
- `./le doc check all`: 0 findings in any file touched by this spec (3184/3184 digest anchors resolved; all YANG contract, handler, help-shape, and source-anchor checks green; 2 unrelated pre-existing drift rows in `docs/guide/dataplane-features.md` and `internal/le/cli/catalog/catalog.go`).

### Deviations from Plan
- **Test name for reload peer `rib` flip:** TDD Plan listed `TestReloadRIBLineChange`; implemented as `TestPeerRIBFlipForcesReloadRestart` (`internal/component/bgp/reactor/rib_origin_intake_test.go`) alongside `TestReloadRefusesChangedEndpointRIBTo` (`internal/component/plugin/server/bus_rib_test.go`) and `TestReloadInstallsCandidateBusConfigBeforeTxCoordinatorAndRestoresOnFailure` (`internal/component/plugin/server/reload_bus_ordering_test.go`), covering the full AC-15 / C-6 contract.
- **Directory placement of 6 new migrated-config functional tests:** TDD Plan listed `api-refresh-on-converted-peer`, `api-direct-beside-rib-fed-peer`, `migrated-peers-exchange-no-learned-route`, `api-on-exit-v4-withdraw-leaf`, `api-create-neighbor-direct`, and `api-create-neighbor-api-second-process` as "in the ExaBGP compatibility suite"; promoted under `test/plugin/` (where Ze's native `.ci` functional runner runs custom multi-peer/reload/plugin topologies, whereas `test/exabgp-compat/` runs ExaBGP `.conf` fixture parity cases). All 6 run in `./le test functional` and passed 80/80 stress-repro and 100% live.
- **Reload refusal call site:** `cmd/ze/hub/main_reload.go` runs `RefuseChangedEndpointRIBTo` alongside `RefuseChangedDeclarations` before candidate PKI/apply so a refused `rib to` flip leaves running listeners, PKI, and config untouched.
- **FRR Docker live run deferred to Linux CI/Docker host:** `test/interop/scenarios/refresh-rib-from-disable/{ze.conf,frr.conf}`, FRR 10.7.1 checker, direct-origin helper, and 5/5 `interoplab/bgp` unit tests are committed and passing (`56b8eab08d`), and live Ze-to-Ze ROUTE-REFRESH with BoRR/EoRR passed in `test/plugin/refresh-on-peer-rib-does-not-feed.ci` (80/80 stress-repro + live). Live Docker execution could not run locally (no Docker on macOS) and timed out on the `claude` Linux host during `alpine:3.24.3` probe at 17:25Z.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | A-4 assumed the reactor could tell per session that peer-up had been delivered to the deciding process via `Session.awaitPeerUpDeliveryReturn` | `awaitPeerUpDeliveryReturn` reports only whole-notification return, and `bgp-watchdog` announces from inside its own peer-up handler (self-deadlock if waiting on the whole notification) | Design-phase source read of `peer_up_delivery.go` and `onPeerStateChangeTo` | Added per-owner delivery latch (`markOwnerPeerUpDelivered` / `waitOwnerPeerUpDelivery`) that skips waiting when called from inside the owning plugin's delivery; proved by `TestOfferOriginWaitsForOwnerPeerUpDelivery` and `test/plugin/update-text-sr-policy-addpath.ci` |
| assumption | A-8 initially assumed a direct replay written as `adjOutInitial` after RIB replay would leave the direct route standing | `adjOutInitial` is refused on a populated slot, and an ordinary selected write took the slot regardless of holder | Design-phase source read of `session_ownership.go` and `selected_flush.go` | Implemented `directHeld` / `displacedRIB` slot arbitration, `SelectedHeldBack`, and direct replay under `adjOutUnspecified` (`replayDirectOriginsForSession`); proved by `TestDirectRecordReplayedAtSessionUpAndRefresh`, `TestSelectedWriteHeldBackOnDirectHeldSlot`, and `test/plugin/direct-route-hands-prefix-back-to-rib.ci` |
| approach | `Server.reloadConfig` installed candidate bus config only after `runTxCoordinator` finished | Reload peer reconciliation reads `Server`'s active compiled bus config, so a peer `rib` flip during reload saw the old `rib` lines | Functional testing of live peer `rib` flip on reload | Moved candidate bus config installation ahead of `VerifyConfig` and `runTxCoordinator` with restore-on-failure (`fd9205e581`); covered by `TestReloadInstallsCandidateBusConfigBeforeTxCoordinatorAndRestoresOnFailure` |
| approach | First pass of `bridge_neighbor.go` passed comma-separated `grant-endpoint` values | CLI `ValidateArgs` expects repeated `grant-endpoint <name>` arguments rather than a single comma-joined token | Functional testing of `api-create-neighbor-api-second-process.ci` | Emitted repeated `grant-endpoint` tokens and added `TestWrapperMapsAPINamesToEndpoints` (`internal/exabgp/bridge/bridge_neighbor_test.go`, `internal/plugins/exabgp/wrapper_test.go`) |
| approach | Closure review found stale prose in `docs/architecture/update-building.md` ("What a Withdrawal Carries") claiming the bus `rib` block was "not built yet" | Commit `681e68ebde` implemented per-producer `rib to` rail selection in `offerOriginBatch` | Design Documents Lens read of `update-building.md` during `/ze-close` | Updated `docs/architecture/update-building.md` in Commit A to describe the built behavior |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Restore all 18 failing ExaBGP API compatibility cases in `test/exabgp-compat/api/` via direct rail | Done | `internal/exabgp/migration/migrate.go`, `internal/component/bgp/reactor/origin_intake.go`, `internal/component/bgp/reactor/reactor_api_batch.go` | `./le test exabgp api -a` 70/70 (100.0%) PASS; `encoding` 42/42 PASS; `old-5.0` 47/47 + 25 allowed; `old-4.2` 22/22 + 12 allowed |
| Helper held to API 4 keeps routes on exit (cluster 3) with operator `on-exit` leaf precedence | Done | `internal/component/plugin/process/exit_disposition.go`, `pkg/plugin/rpc/exit_disposition.go`, `internal/plugins/exabgp/` | Precedence `operator leaf -> runtime statement -> withdraw`; covered by `api-no-respawn`, `api-on-exit-v4-keep`, `api-on-exit-v4-withdraw-leaf.ci` |
| Script can address the peer it created and named `api` endpoints (cluster 5, AC-21) | Done | `internal/component/plugin/server/delivery_graph.go`, `internal/component/bgp/plugins/cmd/peer/create.go`, `internal/exabgp/bridge/bridge_neighbor.go` | Target-only send grant + inherited `rib` lines + `--api-endpoint` map; covered by `api-v6-vocabulary`, `api-create-neighbor-direct.ci`, `api-create-neighbor-api-second-process.ci` |
| Concurrent duplicate origin offers join without spurious withdrawal (cluster 4, AC-11) | Done | `internal/component/bgp/reactor/origin_intake.go` | Covered by `TestOfferOriginRepeatJoinsInFlightOffer`, `api-fast`, `api-flow` |
| `update text` add/del right after Established waits for owner peer-up delivery (AC-12) | Done | `internal/component/bgp/reactor/peer_up_delivery.go`, `internal/component/bgp/reactor/origin_intake.go` | Covered by `TestOfferOriginWaitsForOwnerPeerUpDelivery` and tightened `test/plugin/update-text-sr-policy-addpath.ci` |
| Bus `rib { to; from; }` switch on endpoints & central participants, never on BGP nodes (design items 1–9) | Done | `internal/component/plugin/yang/ze-plugin-conf.yang`, `internal/component/plugin/server/bus_filter_rib.go`, `internal/component/bgp/reactor/reactor_rib_refresh.go`, `internal/component/bgp/plugins/rib/rib.go`, `internal/component/bgp/plugins/adj_rib_in/rib.go` | All 9 design items implemented and covered by unit + functional tests |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `./le test exabgp api -a` (9 MP_UNREACH withdrawal cases PASS); `buildBatchWithdrawUpdate` (`internal/component/bgp/reactor/reactor_api_batch.go`) | 17/18 ExaBGP 6.0.0 proof mode PASS (all 9 cluster-1 withdrawal cases PASS) |
| AC-2 | Done | `./le test exabgp api -a` (`api-group`, `api-group-inline`, `api-attributes-path` PASS) | Direct rail preserves grouped multi-NLRI batches |
| AC-3 | Done | `./le test exabgp api -a` (`api-no-respawn`, `api-on-exit-v4-keep` PASS); `TestExitDispositionPrecedence`, `TestExitDispositionReadByBothCleanups` | API 4 runtime `keep` keeps routes across script exit |
| AC-4 | Done | `./le test exabgp api -a` (`api-on-exit-configured` PASS) | Configured route replaces script route with no intermediate withdrawal |
| AC-5 | Done | `./le test exabgp api -a` (`api-fast`, `api-flow` PASS); `TestOfferOriginRepeatJoinsInFlightOffer` | Repeat announce in batch sent once and stays advertised |
| AC-6 | Done | `./le test exabgp api -a` (`api-v6-vocabulary` PASS); `TestCreatedPeerIsInCreatorSendScope` (`internal/component/bgp/plugins/cmd/peer/create_grant_test.go`) | Creator send grant visible in `BuildImpliedParticipants` |
| AC-7 | Done | `./le test exabgp api -a` (`api-packets-receive` PASS) | Fixed alongside cluster 1–5; 70/70 suite green |
| AC-8 | Done | `TestMigrateWritesRIBLinesAndOnExitAsWritten` (`internal/exabgp/migration/migrate_bus_test.go`); `test/plugin/migrated-peers-exchange-no-learned-route.ci` | Migration writes `rib { to disable; from enable; }` on endpoints & peers, nothing in `bgp` |
| AC-9 | Done | `test/exabgp-compat/old-4.2/api-teardown.ci`; `test/plugin/api-refresh-on-converted-peer.ci`; `TestDirectRecordReplayedAtSessionUpAndRefresh`, `TestSentHistoryReplayLeavesDirectRowsToReactor` | Covers both no-owner (`A-1`) and RIB-owned (`A-10`) refresh legs + down-exit survivor |
| AC-10 | Done | `test/plugin/api-on-exit-v4-withdraw-leaf.ci`; `TestExitDispositionPrecedence` (`internal/component/plugin/process/exit_disposition_test.go`) | Explicit `on-exit withdraw` overrides API 4 runtime `keep` |
| AC-11 | Done | `TestOfferOriginRepeatJoinsInFlightOffer` (`internal/component/bgp/reactor/rib_origin_intake_test.go`) | Concurrent identical origin offers produce one announcement and zero withdrawals |
| AC-12 | Done | `TestOfferOriginWaitsForOwnerPeerUpDelivery` (`internal/component/bgp/reactor/rib_origin_intake_test.go`); `test/plugin/update-text-sr-policy-addpath.ci` | 80/80 stress-repro PASS, zero `time.sleep` |
| AC-13 | Done | `TestOfferOriginBatchKeepsRIBToDisabledSenderDirect` (`internal/component/bgp/reactor/rib_origin_intake_test.go`) | Default (`rib to enable`) producer enters RIB origin intake |
| AC-14 | Done | `TestCreatedPeerCarriesCreatorRIBLines` (`internal/component/bgp/reactor/rib_origin_intake_test.go`); `test/plugin/api-create-neighbor-direct.ci` | Created peer inherits creator `rib` lines, no owner change or peer restart |
| AC-15 | Done | `TestPeerRIBFlipForcesReloadRestart` (`internal/component/bgp/reactor/rib_origin_intake_test.go`); `TestReloadRefusesChangedEndpointRIBTo` (`internal/component/plugin/server/bus_rib_test.go`); `test/reload/reload-refuses-changed-endpoint-rib-to.ci` | Peer `rib` flip re-establishes; running endpoint `rib to` flip refused whole |
| AC-16 | Done | `TestDirectWithdrawalHandsPrefixBackToRIB`, `TestSelectedWriteHeldBackOnDirectHeldSlot`, `TestWithheldAndHeldForRIBAnswersStayDistinct` (`internal/component/bgp/reactor/rib_slot_refresh_test.go`); `test/plugin/direct-route-hands-prefix-back-to-rib.ci` | Full slot arbitration, `SelectedHeldBack`, prefix hand-back, and `route.ErrWithdrawHeldForRIB` |
| AC-17 | Done | `TestFlowSpecRequirementSkipsRIBToDisabledPeer` (`internal/component/bgp/config/bus_requirements_rib_test.go`); `test/plugin/peer-rib-to-disable-feeds-scripts-only.ci` | Script receives route, RIB does not; FlowSpec allowed; redistribute BGP & explicit AIGP refused |
| AC-18 | Done | `TestRIBBlockCompilesIntoParticipantFilter` (`internal/component/plugin/server/bus_rib_test.go`); `test/plugin/peer-rib-to-disable-feeds-scripts-only.ci` | Script endpoint with `rib from disable` receives peer updates and nothing from RIB |
| AC-19 | Done | `TestMisplacedRIBUnderBGPNodesRefused` (`internal/component/bgp/config/misplaced_rib_test.go`); `TestRIBBlockCompilesIntoParticipantFilter` | Misplaced `rib` under `bgp`, `bgp peer`, or `bgp group` refused naming `bus { participant <path> }` |
| AC-20 | Done | `TestReactorAnswersRefreshForPeerRIBDoesNotFeed`, `TestRFC2918ReactorReAdvertisesAdjRIBOutOnRefreshForRIBFromDisablePeer`, `TestRFC7313ReactorBracketsRefreshWithBoRRAndEoRRForRIBFromDisablePeer`, `TestForwardRibClearOutSumsRIBAndReactorCounts`; `test/plugin/refresh-on-peer-rib-does-not-feed.ci`; `test/interop/scenarios/refresh-rib-from-disable/` | Reactor resends static, default-originate, and direct routes with BoRR/EoRR; `clear bgp rib out` sums counts |
| AC-21 | Done | `TestWrapperMapsAPINamesToEndpoints` (`internal/exabgp/bridge/bridge_neighbor_test.go`, `internal/plugins/exabgp/wrapper_test.go`); `TestCreatedPeerIsInCreatorSendScope`; `test/plugin/api-create-neighbor-api-second-process.ci` | Named second process receives target-only grant; unknown name refused |
| AC-22 | Done | `TestStateProjectionCarriesLearnedReplayFact` (`internal/component/bgp/server/selected_state_rib_test.go`); `TestAdjRIBInSkipsReplayForRIBFromDisabledPeer` (`internal/component/bgp/plugins/adj_rib_in/rib_bus_facts_test.go`); `test/plugin/adj-rib-in-no-replay-to-rib-from-disable.ci` | Adj-RIB-In skips replay, signals ready, refuses operator replay command |
| AC-23 | Done | `TestOfferOriginBatchKeepsRIBToDisabledSenderDirect`; `test/plugin/api-direct-beside-rib-fed-peer.ci` | Direct script stays direct toward RIB-owned peer |
| AC-24 | Done | `TestDisseminationValidatorTakesRIBToDisableAsOptOut` (`internal/component/plugin/server/bus_rib_test.go`); `test/plugin/rib-to-disable-on-every-peer-loads.ci` | All-`rib to disable` config validates, loads, and reloads; narrowed non-`rib` rule stays refused |
| AC-25 | Done | `TestOwnersResolvedOverOneNodeSet` (`internal/component/bgp/reactor/rib_origin_intake_test.go`); `test/plugin/owner-agrees-after-run-time-creation.ci` | Settings owner and live session owner agree across create, no-op reload, delete, and dynamic-group template |
| AC-26 | Done | `TestStoreTakesNothingFromRIBToDisabledPeer` (`internal/component/bgp/plugins/adj_rib_in/rib_bus_facts_test.go`); `test/plugin/adj-rib-in-stores-nothing-from-rib-to-disable.ci` | Adj-RIB-In stores nothing for `rib to disable` peer; RPKI has no error; pre-policy view still shows routes |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestRIBBlockCompilesIntoParticipantFilter` | Done | `internal/component/plugin/server/bus_rib_test.go` | PASS |
| `TestOwnerResolutionAnswersNoneForRIBFromDisabledPeer` | Done | `internal/component/plugin/server/bus_rib_test.go` | PASS |
| `TestDisseminationValidatorTakesRIBToDisableAsOptOut` | Done | `internal/component/plugin/server/bus_rib_test.go` | PASS |
| `TestDisseminationSettingsPreservesUnreadDynamicSources` | Done | `internal/component/bgp/reactor/dissemination_consistency_test.go` | Existing, untouched, PASS |
| `TestOfferOriginBatchKeepsRIBToDisabledSenderDirect` | Done | `internal/component/bgp/reactor/rib_origin_intake_test.go` | PASS |
| `TestDirectRecordReplayedAtSessionUpAndRefresh` | Done | `internal/component/bgp/reactor/rib_slot_refresh_test.go` | PASS |
| `TestDirectWithdrawalHandsPrefixBackToRIB` | Done | `internal/component/bgp/reactor/rib_slot_refresh_test.go` | PASS |
| `TestSelectedWriteHeldBackOnDirectHeldSlot` | Done | `internal/component/bgp/reactor/rib_slot_refresh_test.go` | PASS |
| `TestWithheldAndHeldForRIBAnswersStayDistinct` | Done | `internal/component/bgp/reactor/rib_slot_refresh_test.go` | PASS |
| `TestFlowSpecRequirementSkipsRIBToDisabledPeer` | Done | `internal/component/bgp/config/bus_requirements_rib_test.go` | PASS |
| `TestExitDispositionPrecedence` | Done | `internal/component/plugin/process/exit_disposition_test.go` | PASS |
| `TestExitDispositionReadByBothCleanups` | Done | `internal/component/bgp/reactor/rib_origin_intake_test.go` | PASS |
| `TestMigrateWritesRIBLinesAndOnExitAsWritten` | Done | `internal/exabgp/migration/migrate_bus_test.go` | PASS |
| `TestCreatedPeerIsInCreatorSendScope` | Done | `internal/component/bgp/plugins/cmd/peer/create_grant_test.go` | PASS |
| `TestOfferOriginRepeatJoinsInFlightOffer` | Done | `internal/component/bgp/reactor/rib_origin_intake_test.go` | PASS |
| `TestOfferOriginWaitsForOwnerPeerUpDelivery` | Done | `internal/component/bgp/reactor/rib_origin_intake_test.go` | PASS |
| `TestReloadRIBLineChange` | Changed | `internal/component/bgp/reactor/rib_origin_intake_test.go` (`TestPeerRIBFlipForcesReloadRestart`) | Plus `TestReloadInstallsCandidateBusConfigBeforeTxCoordinatorAndRestoresOnFailure` (`reload_bus_ordering_test.go`), PASS |
| `TestReactorAnswersRefreshForPeerRIBDoesNotFeed` | Done | `internal/component/bgp/reactor/rib_slot_refresh_test.go` | PASS |
| `TestReadvertisePassRebuildsDirectRowsForRIBFromDisabledPeer` | Done | `internal/component/bgp/reactor/rib_slot_refresh_test.go` | PASS |
| `TestSentHistoryReplayLeavesDirectRowsToReactor` | Done | `internal/component/bgp/plugins/rib/rib_bus_facts_test.go` | PASS |
| `TestStateProjectionCarriesLearnedReplayFact` | Done | `internal/component/bgp/server/selected_state_rib_test.go` | PASS |
| `TestAdjRIBInSkipsReplayForRIBFromDisabledPeer` | Done | `internal/component/bgp/plugins/adj_rib_in/rib_bus_facts_test.go` | PASS |
| `TestWrapperMapsAPINamesToEndpoints` | Done | `internal/exabgp/bridge/bridge_neighbor_test.go`, `internal/plugins/exabgp/wrapper_test.go` | PASS |
| `TestOwnersResolvedOverOneNodeSet` | Done | `internal/component/bgp/reactor/rib_origin_intake_test.go` | PASS |
| `TestCreatedPeerCarriesCreatorRIBLines` | Done | `internal/component/bgp/reactor/rib_origin_intake_test.go` | PASS |
| `TestStoreTakesNothingFromRIBToDisabledPeer` | Done | `internal/component/bgp/plugins/adj_rib_in/rib_bus_facts_test.go` | PASS |
| `TestReloadRefusesChangedEndpointRIBTo` | Done | `internal/component/plugin/server/bus_rib_test.go` | PASS |
| Extra unit & RFC tests added | Done | `misplaced_rib_test.go` (`TestMisplacedRIBUnderBGPNodesRefused`), `bus_rib_test.go` (`TestBusRIBConfigParseCloneEqual`, `TestParseBusRIBRefusesInvalidInput`), `rfc2918_rib_from_disable_test.go` (`TestRFC2918ReactorReAdvertisesAdjRIBOutOnRefreshForRIBFromDisablePeer`, `TestRFC7313ReactorBracketsRefreshWithBoRRAndEoRRForRIBFromDisablePeer`), `clear_rib_from_disable_test.go` (`TestForwardRibClearOutSumsRIBAndReactorCounts`), `rib_bus_facts_test.go` (`TestSelectedHeldBackAndPrefixRefreshSelected`), `create_grant_test.go` (`TestPeerSaveWritesCreatedPeerInheritedRIB`), `check_refresh_rib_from_disable_test.go` (5 tests) | All PASS |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| All 32 declared subsystem directories in `## Subsystems changed` | Done | Every edited Go/YANG/test file lies within the declared subsystems (`3be9c1835d`..`63ea9745be`) |
| 14 new functional `.ci` files + tightened `update-text-sr-policy-addpath.ci` + 6 ExaBGP compat fixtures | Done | Promoted in `c2a77a318b`; 6 migrated-config `.ci` files placed in `test/plugin/` (noted in Deviations) |
| `test/interop/scenarios/refresh-rib-from-disable/{ze.conf,frr.conf}` + `internal/le/interoplab/bgp/*refresh_rib_from_disable*` | Done | Landed in `56b8eab08d`; 5/5 interoplab unit tests PASS |
| 10 departed docs + 7 supporting docs + 8 RFC audit files | Done | Landed in `d43760f975`, `63ea9745be`, and `docs/architecture/update-building.md` in Commit A |

### Audit Summary
- **Total items:** 66 (6 task requirements + 26 ACs + 27 TDD unit tests + 1 extra unit group + 4 file groups + 2 interop entries)
- **Done:** 65
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (`TestReloadRIBLineChange` implemented as `TestPeerRIBFlipForcesReloadRestart` + `TestReloadInstallsCandidateBusConfigBeforeTxCoordinatorAndRestoresOnFailure`; 6 new `.ci` files placed in `test/plugin/` — both recorded in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Restore all 18 failing ExaBGP API compatibility cases (`test/exabgp-compat/api/`) without regressing encoding/4.2/5.0 suites | Functional + ExaBGP 6.0.0 proof mode | `./le test exabgp api -a`: 70/70 (100.0%) PASS; `./le test exabgp encoding -a`: 42/42 (100.0%) PASS; `./le test exabgp old-4.2 -a`: 22/22 pass + 12 allowed, 0 failed; `./le test exabgp old-5.0 -a`: 47/47 pass + 25 allowed, 0 failed; proof mode (`--dut exabgp` on 18 cases): 17/18 PASS (all 9 cluster-1 withdrawal cases + clusters 2–6 pass; `api-group-inline` coalesced 2 inline groups into 1 UPDATE in ExaBGP 6.0.0) |
| API 4 exit-keep disposition with operator `on-exit` override | Unit + functional | `TestExitDispositionPrecedence`, `TestExitDispositionReadByBothCleanups`, `api-no-respawn`, `api-on-exit-v4-keep`, `api-on-exit-configured`, `test/plugin/api-on-exit-v4-withdraw-leaf.ci` (80/80 stress-repro + live PASS) |
| Created-peer addressing, named `api` endpoint grants, inherited `rib` lines, unified owner resolution | Unit + functional | `TestCreatedPeerIsInCreatorSendScope`, `TestWrapperMapsAPINamesToEndpoints`, `TestCreatedPeerCarriesCreatorRIBLines`, `TestOwnersResolvedOverOneNodeSet`; `api-v6-vocabulary`, `test/plugin/api-create-neighbor-direct.ci`, `test/plugin/api-create-neighbor-api-second-process.ci`, `test/plugin/owner-agrees-after-run-time-creation.ci` (all 80/80 stress-repro + live PASS) |
| Concurrent duplicate origin offers & immediate post-Established add/del | Unit + functional | `TestOfferOriginRepeatJoinsInFlightOffer`, `TestOfferOriginWaitsForOwnerPeerUpDelivery`; `api-fast`, `api-flow`, `test/plugin/update-text-sr-policy-addpath.ci` (80/80 stress-repro + live PASS, zero `time.sleep`) |
| Bus `rib { to; from; }` opt-out, direct-vs-RIB slot arbitration, Adj-RIB-In isolation, reload gates | Unit + functional | All 14 promoted functional tests (`test/plugin/*.ci`, `test/reload/reload-refuses-changed-endpoint-rib-to.ci`) passed 80/80 under 32-burner `stress-repro` and 100% live; all 27 spec unit tests + extras PASS |
| Reactor-answered ROUTE-REFRESH (RFC 2918 / RFC 7313) for `rib from disable` peers | Unit + functional + FRR 10.7.1 interop scenario | `TestReactorAnswersRefreshForPeerRIBDoesNotFeed`, `TestRFC2918ReactorReAdvertisesAdjRIBOutOnRefreshForRIBFromDisablePeer`, `TestRFC7313ReactorBracketsRefreshWithBoRRAndEoRRForRIBFromDisablePeer`, live Ze-to-Ze proof in `test/plugin/refresh-on-peer-rib-does-not-feed.ci` (80/80 stress-repro + live PASS), and FRR 10.7.1 scenario `test/interop/scenarios/refresh-rib-from-disable/{ze.conf,frr.conf}` with 5/5 `interoplab/bgp` unit tests PASS (live Docker execution unavailable locally on macOS and `claude` Linux Docker daemon timed out during `alpine:3.24.3` probe at 17:25Z) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | All in-scope design items (1–9), ACs (AC-1..AC-26), unit tests, functional tests, FRR scenario/checker code, docs, and RFC audit updates landed on `main` (`3be9c1835d`..`63ea9745be`). Live Docker execution of `refresh-rib-from-disable` is an environment run owed once Docker on `claude` / GitHub CI runs it, not unimplemented work. | none |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/exabgp-origin-intake-compatibility-7109a816-27c1-4e1c-b32c-8802d63c1f07.md` |
| `./le spec review check` | clean (`review_gate: OK (175 code files, clean, hashes match ...)` + `internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang` pinned to HEAD blob `452e6245cfbbb500eb85b35346e92f4e314cf81e`) |
| Rounds | 1 |
| Reviewer lenses used | logic+wiring, security+edge-cases, design-documents+RFC+style (inline `/ze-review` + `/ze-review-spec` over all 10 `Spec-work:` commits `3be9c1835d`..`63ea9745be`) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | NOTE | Stale sentence stating bus `rib` block was "not built yet" | `docs/architecture/update-building.md`, "What a Withdrawal Carries" | Updated prose in Commit A (doc-only; 0 code BLOCKER, 0 code ISSUE across all 176 reviewed code files) |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| 28 new Go production & test files (`3be9c1835d`..`fd9205e581`) | yes | `ls -ld`: `bus_requirements_rib_test.go`, `misplaced_rib_test.go`, `adj_rib_in/rib_bus_facts_test.go`, `cmd/peer/create_grant_test.go`, `cmd/rib/clear_rib_from_disable_test.go`, `plugins/rib/rib_bus_facts_test.go`, `reactor_rib_refresh.go`, `rfc2918_rib_from_disable_test.go`, `rib_origin_intake_test.go`, `rib_slot_refresh_test.go`, `selected_state_rib_test.go`, `misplaced_block.go`, `misplaced_block_test.go`, `bus_rib_test.go`, `exit_disposition.go`, `exit_disposition_test.go`, `bus_filter_rib.go`, `server/bus_rib_test.go`, `dispatch_exit_disposition.go`, `reload_bus_ordering_test.go`, `check_refresh_rib_from_disable*.go` (3), `register_refresh_rib_from_disable.go`, `rpc/exit_disposition*.go` (2), `sdk/sdk_exit_disposition*.go` (2) |
| 14 new functional `.ci` files (`c2a77a318b`) | yes | `ls -ld`: `test/plugin/{adj-rib-in-no-replay-to-rib-from-disable,adj-rib-in-stores-nothing-from-rib-to-disable,api-create-neighbor-api-second-process,api-create-neighbor-direct,api-direct-beside-rib-fed-peer,api-on-exit-v4-withdraw-leaf,api-refresh-on-converted-peer,direct-route-hands-prefix-back-to-rib,migrated-peers-exchange-no-learned-route,owner-agrees-after-run-time-creation,peer-rib-to-disable-feeds-scripts-only,refresh-on-peer-rib-does-not-feed,rib-to-disable-on-every-peer-loads}.ci` and `test/reload/reload-refuses-changed-endpoint-rib-to.ci` |
| 5 existing `.ci` files named in Wiring Test / Functional Tests + 2 FRR scenario configs + news fragment | yes | `ls -ld`: `test/exabgp-compat/api/{api-ipv6,api-on-exit-v4-keep,api-v6-vocabulary}.ci`, `test/exabgp-compat/old-4.2/api-teardown.ci`, `test/plugin/update-text-sr-policy-addpath.ci`, `test/interop/scenarios/refresh-rib-from-disable/{ze.conf,frr.conf}`, `website/changes/fragments/exabgp-origin-intake-compatibility.md` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-7 | All 18 ExaBGP API compatibility cases pass | `./le test exabgp api -a` 70/70 (100.0%) PASS; `encoding` 42/42 PASS; `old-4.2` 22/22 + 12 allowed; `old-5.0` 47/47 + 25 allowed; proof mode 17/18 PASS |
| AC-8..AC-10 | Migration writes `rib` lines, session-up/refresh direct replay, `on-exit withdraw` override | `rg` confirmed `TestMigrateWritesRIBLinesAndOnExitAsWritten` (`migrate_bus_test.go`), `TestDirectRecordReplayedAtSessionUpAndRefresh` (`rib_slot_refresh_test.go`), `TestSentHistoryReplayLeavesDirectRowsToReactor` (`rib_bus_facts_test.go`), `TestExitDispositionPrecedence` (`exit_disposition_test.go`); `migrated-peers-exchange-no-learned-route.ci`, `api-refresh-on-converted-peer.ci`, `api-on-exit-v4-withdraw-leaf.ci` 80/80 stress-repro PASS |
| AC-11..AC-13 | Concurrent repeat offer joins, post-Established delivery wait, default producer enters RIB | `rg` confirmed `TestOfferOriginRepeatJoinsInFlightOffer` (`rib_origin_intake_test.go`), `TestOfferOriginWaitsForOwnerPeerUpDelivery` (`rib_origin_intake_test.go`), `TestOfferOriginBatchKeepsRIBToDisabledSenderDirect` (`rib_origin_intake_test.go`); `update-text-sr-policy-addpath.ci` 80/80 stress-repro PASS |
| AC-14..AC-16 | Created-peer `rib` inheritance, reload gates, direct-vs-RIB slot arbitration & hand-back | `rg` confirmed `TestCreatedPeerCarriesCreatorRIBLines` (`rib_origin_intake_test.go`), `TestPeerRIBFlipForcesReloadRestart` (`rib_origin_intake_test.go`), `TestReloadRefusesChangedEndpointRIBTo` (`bus_rib_test.go`), `TestDirectWithdrawalHandsPrefixBackToRIB` (`rib_slot_refresh_test.go`), `TestSelectedWriteHeldBackOnDirectHeldSlot` (`rib_slot_refresh_test.go`), `TestWithheldAndHeldForRIBAnswersStayDistinct` (`rib_slot_refresh_test.go`); `.ci` tests 80/80 PASS |
| AC-17..AC-19 | Peer `rib to disable` cuts RIB/allows FlowSpec/refuses redistribute+AIGP, endpoint `rib from disable`, misplaced `rib` refused | `rg` confirmed `TestFlowSpecRequirementSkipsRIBToDisabledPeer` (`bus_requirements_rib_test.go`), `TestRIBBlockCompilesIntoParticipantFilter` (`bus_rib_test.go`), `TestMisplacedRIBUnderBGPNodesRefused` (`misplaced_rib_test.go`); `peer-rib-to-disable-feeds-scripts-only.ci` 80/80 PASS |
| AC-20..AC-22 | Reactor refresh + BoRR/EoRR + clear-out sum, `create neighbor ... api`, Adj-RIB-In skips `rib from disable` | `rg` confirmed `TestReactorAnswersRefreshForPeerRIBDoesNotFeed` (`rib_slot_refresh_test.go`), `TestRFC2918ReactorReAdvertisesAdjRIBOutOnRefreshForRIBFromDisablePeer` (`rfc2918_rib_from_disable_test.go`), `TestForwardRibClearOutSumsRIBAndReactorCounts` (`clear_rib_from_disable_test.go`), `TestWrapperMapsAPINamesToEndpoints` (`bridge_neighbor_test.go`), `TestAdjRIBInSkipsReplayForRIBFromDisabledPeer` (`adj_rib_in/rib_bus_facts_test.go`); `.ci` tests 80/80 PASS |
| AC-23..AC-26 | Direct script beside RIB-fed peer, all-`rib to disable` validator opt-out, unified owner across create/reload/delete, Adj-RIB-In stores nothing for `rib to disable` | `rg` confirmed `TestDisseminationValidatorTakesRIBToDisableAsOptOut` (`bus_rib_test.go`), `TestOwnersResolvedOverOneNodeSet` (`rib_origin_intake_test.go`), `TestStoreTakesNothingFromRIBToDisabledPeer` (`adj_rib_in/rib_bus_facts_test.go`); `api-direct-beside-rib-fed-peer.ci`, `rib-to-disable-on-every-peer-loads.ci`, `owner-agrees-after-run-time-creation.ci`, `adj-rib-in-stores-nothing-from-rib-to-disable.ci` all 80/80 PASS |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Migrated script non-unicast withdrawal on direct rail | `test/exabgp-compat/api/api-ipv6.ci` | yes (`./le test exabgp api -a` 70/70 PASS) |
| Peer `rib to disable` feeds scripts only, not RIB | `test/plugin/peer-rib-to-disable-feeds-scripts-only.ci` | yes (`# VALIDATES: AC-17, AC-18`, 80/80 stress-repro + live PASS) |
| All-`rib to disable` config validates, loads, reloads | `test/plugin/rib-to-disable-on-every-peer-loads.ci` | yes (`# VALIDATES: AC-24`, 80/80 stress-repro + live PASS) |
| Direct script beside RIB-owned peer keeps withdrawal attrs & batching | `test/plugin/api-direct-beside-rib-fed-peer.ci` | yes (`# VALIDATES: AC-23`, 80/80 stress-repro + live PASS) |
| API 4 exit keeps routes; `on-exit withdraw` overrides | `test/exabgp-compat/api/api-on-exit-v4-keep.ci`, `test/plugin/api-on-exit-v4-withdraw-leaf.ci` | yes (70/70 api PASS; 80/80 stress-repro + live PASS) |
| `peer create` / `peer delete` creator grant & `api <second>` grant | `test/exabgp-compat/api/api-v6-vocabulary.ci`, `test/plugin/api-create-neighbor-direct.ci`, `test/plugin/api-create-neighbor-api-second-process.ci` | yes (70/70 api PASS; 80/80 stress-repro + live PASS) |
| `update text` add then del right after Established | `test/plugin/update-text-sr-policy-addpath.ci` | yes (tightened, zero `time.sleep`, 80/80 stress-repro + live PASS) |
| Reconnect replay & refresh on converted peer (A-1 & A-10) | `test/exabgp-compat/old-4.2/api-teardown.ci`, `test/plugin/api-refresh-on-converted-peer.ci` | yes (old-4.2 22/22 PASS; 80/80 stress-repro + live PASS) |
| Two migrated neighbors exchange no learned routes | `test/plugin/migrated-peers-exchange-no-learned-route.ci` | yes (`# VALIDATES: AC-8`, 80/80 stress-repro + live PASS) |
| Direct route replaces RIB slot & hands prefix back on withdrawal | `test/plugin/direct-route-hands-prefix-back-to-rib.ci` | yes (`# VALIDATES: AC-16`, 80/80 stress-repro + live PASS) |
| Reactor answers ROUTE-REFRESH + `clear bgp rib out` for `rib from disable` | `test/plugin/refresh-on-peer-rib-does-not-feed.ci` | yes (`# VALIDATES: AC-20`, 80/80 stress-repro + live PASS) |
| Adj-RIB-In skips replay & refuses command for `rib from disable` | `test/plugin/adj-rib-in-no-replay-to-rib-from-disable.ci` | yes (`# VALIDATES: AC-22`, 80/80 stress-repro + live PASS) |
| Unified owner across `create bgp peer`, no-op reload, `delete bgp peer` | `test/plugin/owner-agrees-after-run-time-creation.ci` | yes (`# VALIDATES: AC-25`, 80/80 stress-repro + live PASS) |
| Adj-RIB-In stores nothing for `rib to disable` peer under `bgp-rpki` | `test/plugin/adj-rib-in-stores-nothing-from-rib-to-disable.ci` | yes (`# VALIDATES: AC-26`, 80/80 stress-repro + live PASS) |
| Reload refuses changed `rib to` on running endpoint | `test/reload/reload-refuses-changed-endpoint-rib-to.ci` | yes (`# VALIDATES: AC-15`, 80/80 stress-repro + live PASS) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestSentHistoryReplayLeavesDirectRowsToReactor` (`internal/component/bgp/plugins/rib/rib_bus_facts_test.go`) and leg 1 of `test/plugin/api-refresh-on-converted-peer.ci` confirm `bgp-rib` leaves direct rows to reactor at session up and replays SENT history on refresh for a peer with no ordinary owner |
| A-2 | confirmed | `test/plugin/migrated-peers-exchange-no-learned-route.ci` confirms two migrated neighbors with `rib { to disable; from enable; }` exchange no learned routes while `TestMigrateWritesRIBLinesAndOnExitAsWritten` confirms migration writes `rib` lines on every peer |
| A-3 | confirmed | `TestOfferOriginRepeatJoinsInFlightOffer` (`internal/component/bgp/reactor/rib_origin_intake_test.go`) and `api-fast`/`api-flow` PASS confirm receipt-replacement cancellation was cluster 4's cause and joining in-flight identical offers resolves it |
| A-4 | broken | Refuted as originally written (see Mistake Log): `awaitPeerUpDeliveryReturn` waits on the whole notification, not the deciding process; replaced by per-owner delivery latch (`markOwnerPeerUpDelivered` / `waitOwnerPeerUpDelivery`) verified by `TestOfferOriginWaitsForOwnerPeerUpDelivery` and `test/plugin/update-text-sr-policy-addpath.ci` |
| A-5 | confirmed | Removed YANG default on `on-exit` (`internal/component/plugin/yang/ze-plugin-conf.yang`) and `TestExitDispositionPrecedence` (`internal/component/plugin/process/exit_disposition_test.go`) + `test/plugin/api-on-exit-v4-withdraw-leaf.ci` confirm unwritten vs written `withdraw` stay distinct |
| A-6 | confirmed | `api-group`, `api-group-inline`, and `api-attributes-path` all migrate with `group-updates true` and pass in `./le test exabgp api -a` (70/70) |
| A-7 | confirmed | `directOriginTable` (`internal/component/bgp/reactor/origin_direct.go`) removes routes on non-keep exit regardless of session state; `TestDirectRecordReplayedAtSessionUpAndRefresh` and `test/plugin/api-refresh-on-converted-peer.ci` prove lost routes are not re-sent after reconnect or refresh |
| A-8 | broken | Refuted as first written (see Mistake Log): revised slot rule (`directHeld` / `displacedRIB`, `SelectedHeldBack`, direct replay under `adjOutUnspecified`) verified by `TestDirectRecordReplayedAtSessionUpAndRefresh`, `TestSelectedWriteHeldBackOnDirectHeldSlot`, and `test/plugin/direct-route-hands-prefix-back-to-rib.ci` |
| A-9 | confirmed | `Peer.mayForwardOrRelay` and `filterForwardPermittedPeers` (`internal/component/bgp/reactor/send_permission.go`) block non-explicit cached/relayed forwards toward `rib-from-disable` peers, and `bgp-adj-rib-in` + `bgp-rib` skip replay, so `ResendDirectAndConfiguredForPeer` brackets the full family (`TestReactorAnswersRefreshForPeerRIBDoesNotFeed`, `test/plugin/refresh-on-peer-rib-does-not-feed.ci`) |
| A-10 | confirmed | `replayDirectOriginsForSession` writes direct rows with `ReplayNone` so `bgp-rib` records them under the new session and `replayConfiguredSent` re-sends them inside BoRR/EoRR once a peer feeds the RIB; proved by leg 2 of `test/plugin/api-refresh-on-converted-peer.ci` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| All 10 departed design/guide pages (`exabgp-bridge.md`, `exabgp-differences.md`, `exabgp-migration.md`, `process-protocol.md`, `update-building.md`, `replay-cursor.md`, `rib-storage-design.md`, `rpki.md`, `api/architecture.md`, `hub-architecture.md`) | Updated in `63ea9745be` and Commit A (`update-building.md`, "What a Withdrawal Carries"); every departed section read and verified against landed code (`file + symbol`) | yes |
| 7 supporting pages (`syntax.md`, `commands.md`, `route-reflection.md`, `interop.md`, `rib-transition.md`, `configuration.md`, `plugins.md`) | Updated in `56b8eab08d`, `63ea9745be`; `./le doc check all` reports 0 findings in all touched pages (3184/3184 digest anchors resolved) | yes |
| Doctor checks & CLI commands | `doctor-config-reload-refused` reused by `RefuseChangedEndpointRIBTo` (`internal/component/plugin/server/reload_declarations.go`, `docs/architecture/hub-architecture.md`); `./le doc yang-contract command-contract` and `help-shape` PASS | yes |
| RFC compliance records (`standards/rfc/short/rfc{2918,7313,5575,7606,7752,7911,9494,9552}.md`) | Rejudged and resealed in `d43760f975` and `63ea9745be`; `./le rfc check` reported 0 stale/missing rows | yes |
| Release news fragment & citers | `website/changes/fragments/exabgp-origin-intake-compatibility.md` written; owned journal row `plan/journal/refactor-removes-feature.md` marked `fixed:`; `plan/records/release-user-defects-by-impact.md` marked `closed` | yes |
