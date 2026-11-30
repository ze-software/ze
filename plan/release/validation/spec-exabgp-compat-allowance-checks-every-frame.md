# Spec: exabgp-compat-allowance-checks-every-frame

| Field | Value |
|-------|-------|
| Status | blocked |
| Scope | protocol |
| Priority | P2 |
| Subsystem | bgp |
| Release reason | ExaBGP compatibility evidence: an allowed `exabgp-compat` case reports SKIP after checking only the frames up to its first divergence, so a regression in any later frame of the same case reads as the allowed difference |
| RFC gaps | - |
| Depends | - |
| Phase | 5/6, selected local BGP repair and VPN helper startup amendment |
| Handoff | - |
| Updated | 2026-11-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Blocker

Thomas's terminal approval is the remaining closure condition. The independent design judgment approves `8b36c0e7bcac`. The owner receipt under `tmp/spec-design/approved/` still identifies `671abf916b83`. The commit gate in `internal/le/spec/design/approval.go` (`Approved`) matches the owner receipt to the current design. It covers the historical comparison through the first restored route, current scope before helper startup, and the two interop decision rows’ permanent source citations. The implementation and independent review are complete at `dd36c69ab9`.

To clear the blocker, Thomas runs the following from his terminal in the main checkout. The approval output must identify digest `8b36c0e7bcac`.

```sh
./le spec design approve spec plan/release/validation/spec-exabgp-compat-allowance-checks-every-frame.md words 'Approve checking the first restored flow, delivering the current helper scope before startup, and citing the permanent commits for both decisions.'
```

The main session can then resume closure with the approved design and the pinned review artifact.

## Task

Goal: an allowed `exabgp-compat` case still checks every frame after the
allowed divergence.

On 2026-11-30 Thomas directed: “Extend #4 to include the BGP repair.”
The 4.2 `api-flow` case exposed a repeated selected local advertisement on
an established connection. Fix ordinary re-announcement in the shared BGP
destination writer. The selected route must stay installed at its newest
revision when its final advertisement is identical. An explicit refresh
must still transmit it. The historical burst, its release recording and the
separate acknowledged whole-window comparison are all required for closure. For the historical Ze run, check the ordered exchange through the first reannouncement of the withdrawn route.

Thomas included the first-command startup failure from the original 4.2
`api-attributes-vpn` run in #4. A helper with permission to feed a peer must
start with its effective bus scope and its first VPN announcement must reach
that peer. A denied destination must remain denied. The fixture, script and
wire allowance stay intact.

Found while closing `spec-config-validate-every-repo-config` AC-12: the judge
of `test/exabgp-compat/old-4.2/conf-flow.ci` and `old-5.0/conf-flow.ci`
(88e7a340ab) observed that both cases are allowed on frame 1 of 11, and that a
mutation of any of frames 2..11 still reads SKIP. At discovery the mock returned at the
first frame it could not match, the run failed with that frame's text, the
`option=allowed-error:` text matched it, and the case was recorded SKIP with
the ten later frames never compared.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`, `ai/doors/le-tooling.md` - the harness and the mock live under `internal/le` and `internal/test`
  -> Constraint: a `.ci` that names a case the harness cannot judge fails loudly; it never vanishes (`docs/architecture/testing/ci-format.md`, "An unparseable test file fails")
- [ ] `docs/architecture/testing/interop.md` - the `exabgp-compat` mock and its case format
- [ ] `ai/doors/bgp-engine.md`, `ai/doors/bgp-plugins.md`, `ai/doors/plugin-infra.md` and `ai/doors/core.md` — the reactor owns final socket admission, the deciding RIB owns refresh intent, and both plugin transports use the same public operation.
- [ ] `docs/architecture/update-building.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md` — preserve final ownership, possible advertised output, actual send accounting and bounded final receipts.
- [ ] `rfc/short/rfc4271.md` §9.2 and `rfc/short/rfc2918.md` §4 — distinguish ordinary duplicate suppression from required refresh replay.
- [ ] `docs/architecture/config/exabgp-syntax.md` - the documented differences an allowance names (redirect and copy, traffic class above 63, flow label width)

**Key insights:**
- The mock already has a mode that keeps matching after a mismatch: the recorder (`-s` save) continues past a divergent frame and counts it.

### Ordinary announcements and explicit refresh in two peers

RFC 4271 §9.2 says a speaker should suppress another ordinary advertisement
of the same feasible route to the same peer. RFC 2918 §4 requires the speaker
to readvertise the requested, negotiated family's Adj-RIB-Out under its
outbound policy. [RFC 4271 §9.2](https://www.rfc-editor.org/rfc/rfc4271#section-9.2)
and [RFC 2918 §4](https://www.rfc-editor.org/rfc/rfc2918#section-4).

FRR 10.7.1 suppresses duplicate outbound announcements by default. An
unchanged active local static path needs no new advertisement. At egress,
`bgp_adj_out_set_subgroup` compares the current or queued attributes and
labels. A refresh forces readvertisement for its negotiated family.
[FRR default](https://github.com/FRRouting/frr/blob/f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1/doc/user/bgp.rst),
[local announcements](https://github.com/FRRouting/frr/blob/f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1/bgpd/bgp_route.c),
[outbound comparison](https://github.com/FRRouting/frr/blob/f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1/bgpd/bgp_updgrp_adv.c)
and [refresh handling](https://github.com/FRRouting/frr/blob/f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1/bgpd/bgp_packet.c).

In the existing FRR scenario, `frr.conf` activates IPv4 unicast for the Ze
neighbor and does not configure inbound soft reconfiguration. On that
established session, FRR's `peer_clear_soft` checks `bgp_soft_reconfig_in`.
When local reconfiguration is disabled and Ze advertised the capability, it
calls `bgp_route_refresh_send` for a normal request. AC-9 identifies this
FRR-to-Ze packet and its family on Ze’s `eth0` before counting Ze-to-FRR
readvertisements on the same TCP connection.
[FRR inbound soft clear](https://github.com/FRRouting/frr/blob/f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1/bgpd/bgpd.c),
[local reconfiguration check](https://github.com/FRRouting/frr/blob/f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1/bgpd/bgp_route.c)
and [route-refresh transmission](https://github.com/FRRouting/frr/blob/f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1/bgpd/bgp_packet.c).

BIRD 3.4.0's `rte_recalculate` uses `rte_same` to recognize an ordinary
update with unchanged attributes, source and filter state. That repeat
does not trigger export. A peer's refresh reaches `bgp_rx_route_refresh`,
which selects the channel. `bgp_begin_route_refresh` then resends stored
outbound routes or feeds the export channel again.
[BIRD route comparison](https://gitlab.nic.cz/labs/bird/-/blob/c3669497e3949b942d86d07e343092cc439b4659/nest/rt-table.c),
[refresh receipt](https://gitlab.nic.cz/labs/bird/-/blob/c3669497e3949b942d86d07e343092cc439b4659/proto/bgp/packets.c)
and [channel replay](https://gitlab.nic.cz/labs/bird/-/blob/c3669497e3949b942d86d07e343092cc439b4659/proto/bgp/bgp.c).

These observations come from independent review of the pinned peer sources.
The socket regressions and the pinned 4.2 helper runs below supply the wire
and process-lifetime evidence for this fixture.

## Current Behavior (MANDATORY)

The earlier harness phases have landed. Before that change the runner accepted
a historical wire failure when its text contained the allowed diagnostic; the
first divergence could therefore hide an unchecked final group.

**Current source and behavior**

- `exabgp_case.go` reads the release recording and checks wire declarations; `readExaBGPCaseForDUT` selects the release or Ze comparison. `matchExaBGPFrames`, the inspected OPEN and decoded route paths match each ordinary step or its exact reviewed difference. `observeWireOmissions` proves declared absence over its full window or the specified terminal close.
- `judgeExaBGPAllowed` accepts a wire allowance only on a completed comparison. A migration allowance checks a typed migration refusal's own diagnostic. `runOneExaBGPTest` requires the final successful mock result. A stale allowance, extra frame, timeout or unexplained process failure remains visible.
- The current reactor's ordinary local repeat guard excludes source-bound selected writes. In both permanent socket regressions this sends a second identical body for a new valid origin receipt on the same established destination. `writeSelected` currently derives written vs suppressed from physical announcement counts; the deciding RIB treats suppressed as retired.
- Preserve the landed harness, the pinned seven-step recording, its finite input and existing replay and ownership rules. The remaining product change belongs at actual selected writer admission and settlement.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Allowance options | `parseExaBGPCI`, `checkExaBGPAllowedPair`, `readExaBGPOption` | Discovery binds a reason to a migration diagnostic or exact wire declarations. The mock validates declarations against the recording and applies them in Ze mode. | Preserve the completed harness; this amendment fixes its speaker. |
| Case and group order | `orderExaBGPCase`, `runExaBGPGroup`, `matchExaBGPFrames` | Sessions and sequence groups execute in order. Frames may arrive in any order within a group. A signal or notification occupies its own group. | Retain ordering and action barriers. Compare an allowed alternate in the same group and session as its original. An early frame fails in the current group. |
| Ordinary frames and documents | `bgpFrameEqual`, `matchExaBGPDocument`, `exabgpReplay.matched` | A matched frame discharges one occurrence, its attached document is checked, and replay sees its actual bytes. | Keep those obligations for the selected expectation. |
| Inspected OPEN | `serveExaBGPConnection`, `checkExaBGPOpenSteps` | The mock compares the first inspected OPEN byte for byte before completing the handshake. | An explicit OPEN substitution is checked at that same point. |
| Decoded routes | `matchExaBGPRoutes`, `readExaBGPRoutes` | The 4.2 reader matches a decoded announce or withdraw in the current group. Routes left in an already-decoded UPDATE after that group completes supply the next group. | Apply differences at the decoded-route comparator. Preserve the existing carry of decoded routes after completion, and reject any unmatched route before completion. |
| Successful mock and runner verdict | `runExaBGPServer`, `runOneExaBGPTest`, `judgeExaBGPAllowed` | The exact final `successful` record and process result certify whole-script completion. The runner records SKIP for the completed Ze wire allowance. A stale declaration fails. | Keep the present wire verdict and its original release-proof mode. |
| Expected migration failure | `judgeExaBGPAllowed`, `exabgpMigrationRefusal` | Only the migration process’s error diagnostic may excuse its declared failure. | Keep migration and wire results independent. |
| Save mode | `matchExaBGPFrames`, `matchExaBGPRoutes`, `frameRecorder` | A capturing recorder counts an unmatched item and continues collecting observations. Its mismatch count does not establish a valid comparison. | Keep capture separate from judgment. A normal comparison continues only after matching an explicit alternate or establishing a declared omission. |
| Final per-destination duplicate comparison | `session_ownership.go` (`allow` and `sourceBound`), `session_ownership_walk.go` (`recordNLRI`) | The existing local comparator checks the final attribute signature and exact outgoing NLRI. A selected local item carries selected writer authority and bypasses the ordinary local comparison on both IPv4 and MP paths. | Reuse the current slot's comparison for an admitted ordinary selected local announcement after policy and normalization. Readable equality must cover the actual outgoing slot, family, path identifier including zero, exact NLRI, attributes and MP next hop. Unreadable evidence requires the real write. |
| Selection lifetime and retirement | `selectOrigin`, `selectedWrite.current`, `writeSelected`, `retireSelected`, `setSelected` | The issued origin, exact destination Session, current owner and current revision are checked under the final writer's lock. Retirement removes earlier attempts which the replacement did not keep. | Settle a proven equal surviving slot at the new current revision **and** attempt under those same fences. Preserve the native-key index, retain legitimate siblings, retire only displaced slots, and preserve cancellation and failed-flush handling. |
| Final receipt and route-refresh scheduling | `SelectRoutesOutput.Validate`, `selectedDispatch.completeLocked`, `refreshStep` | The RIB holds possible output for a written receipt and treats suppressed output as retired. Ordinary and explicit refresh batches currently use the same request. Enhanced refresh markers can be unnegotiated. | Carry explicit refresh intent on this bounded request and distinguish physically written, retained without sending, and retired. The deciding RIB still owns its refresh and ordinary workers. |
| Current local resend exemption and revision | `adjOutWrite.allow` in `session_ownership.go`, `adjOutWrite.recordNLRI` in `session_ownership_walk.go`, `NLRIBatch.Replay` | On a direct local resend the writer reads its replay mark and exempts the admitted UPDATE from ordinary suppression. The recording walk preserves the existing nonzero slot revision. | Reuse the final writer’s distinction between an ordinary announcement and admitted replay. The explicit selected request carries the equivalent intent across the RIB boundary; it cannot mint authority or borrow a direct sent receipt. Keep the direct cursor’s revision semantics and check the current selected revision on its own rail. |
| Script batches and lifetime | `docs/architecture/exabgp-bridge.md`, “One write is one batch, and a batch nets before it reaches the wire” and “Script exit, respawn, and route ownership” | A pipe read can combine complete commands. Exit policy independently controls the participant's routes. | Check the historical burst and the individually acknowledged sequence independently. The bridge’s `BatchReader.cut` and `netRun` in `internal/exabgp/bridge/bridge_batch.go` justify allowing B after the withdrawal when A was installed by an earlier read. The batch dispatches A’s withdrawal before its surviving announcements. Preserve both contracts and investigate each remaining failure on its own evidence. |
| Order of pending selected keys | `rib_selected_dispatch.go`, `pendingItemsLocked`; `rib_selected_refresh.go`, `itemsForKeysLocked`; `bridge_lines.go`, `ScriptLines.dispatch`; `rib_origins.go`, `originBarrier` | Multiple distinct keys already pending for one destination are iterated from a map. FlowSpec dispatch waits for each command and origin admission checks settlement for its key on the established destination. | Use the actual reads, command receipts and peer frames to determine which keys overlapped. The map alone cannot establish that B followed the restoring A on this helper. |
| Initial peer graph and configure | `reactor/delivery_graph.go`, `publishDeliveryGraphLocked`; `reactor/reactor.go`, `StartWithContext`; `plugin/server/startup.go`, `deliverConfigRPCWithCoordinator`, `signalStartupComplete` | Stage 2 refreshes a missing filter or missing declared rules; an existing scoped rule can still lack its resolved peer address. BGP's own configure publishes its peers. After all phases the server refreshes, runs the reactor’s final rebuild/peer start, then requests post-startup. | Use the existing peer and endpoint compiler as authority. Test which snapshots are actually delivered. Keep Stage-2 configure and Stage-3 capability claims in their existing stages. |
| Participant-filter delivery | `plugin/server/delivery_graph.go`, `Stage2FilterFor`, `swapDeliveryGraphLocked`, `enqueueParticipantFilterPush`, `pushParticipantFilters`; `plugin/server/poststartup.go`, `sendPostStartupTo` | The graph is immutable and swapped under a lock, whereas the following push uses a captured graph and only considers currently running processes. Per-process post-startup independently calls the captured connection with a timeout. | Admit each endpoint’s post-startup work against its current compiled projection on this same connection. Do not require another handler or an Established peer to finish. Retain normal live rebuild delivery. |
| SDK and wrapper startup | `plugin/ipc/configure_serving.go`, `SendConfigureServing`; `plugin/ipc/rpc.go`, `CallRPC`; `sdk_dispatch.go`, `handleConfigure`, `handleParticipantFilter`; `exabgp/main_sdk.go`, `runSDKWithPlugin`; `bridgerun/fleet.go`, `ApplyFilter`, `deriveSendScope`, `Start` | SDK configure stores the filter before invoking callbacks; rebuilds replace it. The wrapper applies it and starts the helper in `OnAllPluginsReady`. A scoped rule with no resolved targets can yield `NoPeers`; nil instead means unscoped. | Exercise socket and negotiated DirectBridge callback paths. Keep server authorization and distinguish absent configuration, an explicit empty scope, a missing scoped projection and an actual denial. |
| Historical comparison and migration environment | `exabgp_case.go`, `orderExaBGPCase`; `exabgp_server.go`, `matchExaBGPFrames`; `cmd_exabgp.go`, `parseExaBGPCI`, `exaBGPClientEnv`, `migrateExaBGPConfig`; `migrate_bus.go`, `isExaBGPAPIVersion4`, `resolveEndpointOnExit` | The mock groups recorded steps and binds exact per-occurrence allowances. The native runner applies the fixture's environment to the daemon. Migration interprets API 4 as keep-on-exit but its child currently inherits only the process environment. | Use the release order and existing allowance bindings to identify A’s ordered transitions and the independently interleaved End-of-RIB and B. Forward the fixture environment to the migration child so the case can select API 4. Keep the migration default and historical input. |
| Scenario announcements | `internal/le/interoplab/bgp/helper.go`, `announcementPlan` | The refresh and ordinary FRR scenarios share one branch which announces three distinct local IPv4 prefixes. | Extend only the refresh scenario with an acknowledged repeat of the target after its first advertisement. Keep the two sibling prefixes and the existing routes-to-FRR stimulus. |
| FRR assertions | `internal/le/interoplab/bgp/checkers.go`, `scenarioOperations` | The refresh entry polls the three FRR routes twice and checks the established session. An unchanged table can pass without a single refresh packet. | Extend that entry with the repeat-completion barrier, FRR inbound soft clear and trace assertions. Retain the original prefix and session checks. |
| Bounded packet capture | `internal/le/interoplab/bgp/check_packet_capture.go`, `packetCapture`, `packetCaptureComplete` | The Ze lab image supplies tcpdump and GNU timeout. The helper captures on Ze’s `eth0`, waits for activation in that container, and checks final packet and drop counts after the capture joins. | Start that capture on Ze before the TCP handshake. Decode both directions of the single Ze–FRR TCP connection, identifying the requesting peer and the returning advertisements. Report capture-completeness failures under the actual scenario; the shared diagnostic currently names DelayOpen. A lost, truncated, unjoined or packet-limit capture cannot prove an absent duplicate. |
| Full-duplex BGP connection history | `check_delayopen_wire.go`, `delayOpenHistory`; `internal/core/pcap`, `Reassemble`; `extended_relay.go`, `readExtendedFrame` | The native history validates the TCP handshake, acknowledgements and stream completeness, splits messages by direction on each connection, and records each message type and its first-byte and complete-frame timestamps. | Use the same history for the single established Ze–FRR connection, beginning before its SYN. Match frame bodies to that connection, direction and message ordinal. Reject missing, truncated or replaced streams and count each BGP message once across TCP retransmissions. |
| Content checks on the validated history | `check_gobgp_reload_wire.go`, `requireGoBGPReloadWire`, `requireGoBGPReloadFrames`, `gobgpReloadIPv4Prefixes` | The reload checker already extracts the joined pcap via base64, uses that history, checks its packet count against the capture log, and walks the same reassembled directions with the shared frame reader to inspect OPEN and UPDATE bodies. | Apply the same body-inspection pattern with `message.UnpackOpen`, `message.UnpackUpdate` and `message.UnpackRouteRefresh`. Read capabilities from both OPENs, typed AFI/SAFI and subtype from each refresh, and announced and withdrawn IPv4 NLRI from UPDATEs using the negotiated framing. Correlate those values with the native history's direction and times. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | System door | "A script written against ExaBGP's process API" | agrees | The test still exercises the migrated script through the bridge and observes its wire output. |
| `ai/doors/le-tooling.md` | Boundaries | Test launcher and mock | "Never import `internal/le` from product code" | agrees | The fixture reader, comparison and result handling stay in the development tools. |
| `docs/architecture/testing/interop.md` | What It Tests | Mock and case reader | "A Ze wire allowance can also discharge its declared step with an exact substitute or an observed omission." | agrees | The first four phases implemented this change. The historical final group has an expressly bounded omission. All signal barriers and the default omission window hold. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | The 4.2 fixture uses local sockets. The distinct FRR scenario uses its own declared Docker capabilities and does not introduce host requirements for unrelated cases. |
| `docs/architecture/testing/ci-format.md` | An unparseable test file fails; it never hides or vanishes | CLI case reader | "Unparseable outranks skipped." | agrees | A malformed or ambiguous allowance fails fixture discovery before the runner can mark the case SKIP. |
| `docs/architecture/testing/runner-architecture.md` | Layers | CLI runner | "Every functional suite moves through the same five stages" | agrees | Discovery and execution stay in the native runner and the final per-case verdict reaches its reporting stage. |
| `docs/functional-tests.md` | How an ExaBGP Compatibility Case Passes | Mock completion | "requires that exact final line and a successful mock exit" | agrees | An incomplete run, unexpected output or process failure cannot discharge a wire allowance. |
| `docs/functional-tests.md` | How an ExaBGP Compatibility Case Passes | Historical Ze prefix | "unless a historical Ze fixture requests the ordered prefix described below" | agrees | Require A’s transitions in order. EOR and B must each occur exactly once before the restoring A. |
| `docs/functional-tests.md` | ExaBGP Verify Output | Omission deadline | "first reannouncement of the withdrawn flow" | agrees | In the explicitly marked historical group, end at the verified reannouncement. The independent acknowledged test keeps the full deadline. |
| `docs/architecture/exabgp-bridge.md` | Script exit, respawn, and route ownership | ExaBGP 4 origin retention | "API 4 keep-on-exit behavior" | agrees | Let the fixture supply the release version to the existing migration path. |
| `docs/functional-tests.md` | How an ExaBGP Compatibility Case Passes | Sequence order | "frame that arrives before its group is a failure" | agrees | A later group's frame encountered while proving an omission fails immediately. The comparator never buffers it to satisfy a future group. |
| `docs/functional-tests.md` | How an ExaBGP Compatibility Case Passes | Frames owed by the release script | "each group must match its recorded frames" | agrees | The original release remains independently testable. Ze must account for every release step under the existing allowance contract. |
| `docs/functional-tests.md` | ExaBGP Verify Output | Fixture option ownership | "A historical fixture keeps its release recording." | agrees | Preserve the 4.2 helper and raw records when investigating the authentic burst. |
| `docs/functional-tests.md` | ExaBGP Verify Output | CLI runner and fixture authors | "The runner searches for that text only in the diagnostic from the migration process's error exit." | agrees | A wire defect remains visible after any earlier allowed difference. |
| `docs/architecture/testing/interop.md` | Facts | Current compatibility harness | "Outside save mode the ExaBGP frame matcher returns at the first unexpected frame in a group." | agrees | The design extends the comparison through the remainder of the fixture and binds the final verdict to the producer. |
| `docs/architecture/testing/interop.md` | Facts | Current compatibility harness | "In save mode the ExaBGP frame matcher counts an unexpected frame and continues reading the group." | agrees | The design extends the comparison through the remainder of the fixture and binds the final verdict to the producer. |
| `docs/functional-tests.md` | Facts | Current compatibility harness | "In Ze mode, a migration allowance requires the declared diagnostic in the refused migration process’s stderr, and a wire allowance requires the mock to complete the fixture." | agrees | Both conditions must continue to hold throughout the production repair. |
| `ai/doors/bgp-engine.md` | Boundaries | Destination writer | "The engine reaches plugin features only through what they register" | agrees | The existing registered selected operation spans the deciding plugin and BGP reactor. |
| `ai/doors/bgp-plugins.md` | Boundaries | Deciding RIB | "Reach the engine through the bus, DirectBridge or a text command" | agrees | Carry refresh intent and final receipts over both existing transports. |
| `ai/doors/plugin-infra.md` | Who depends on it from outside | Public plugin API | "A plugin in any language" | agrees | Update the YANG contract, wire DTOs and SDK documentation together. |
| `ai/doors/core.md` | Where it sits | Engine RPC YANG | "It cannot be compiled out." | agrees | Only the public method schema lives in core. Socket ownership remains in BGP. |
| `ai/META-DECISIONS.md` | Ze is pre-release | Plugin protocol compatibility | "every plugin in the tree is rebuilt with it" | agrees | Update all in-tree callers and consumers directly. Ordinary remains the default; refresh is explicit. There is no version gate. |
| `docs/architecture/update-building.md` | Facts | Independently reviewed peer behavior | "FRR 10.7.1 enables outbound duplicate suppression by default. An unchanged active local static path is ignored, and the outbound comparison checks labels and accepts matching attributes from either the advertised path or a queued advertisement." | agrees | Separate ordinary duplicate admission from a changed advertisement. |
| `docs/architecture/update-building.md` | Facts | Independently reviewed peer behavior | "FRR 10.7.1 forces readvertisement for the negotiated family when it receives a normal ROUTE-REFRESH. Its ordinary outbound duplicate comparison exempts those forced updates." | agrees | Expect refresh to readvertise installed eligible output. |
| `docs/architecture/update-building.md` | Facts | Independently reviewed peer behavior | "On an established IPv4 unicast neighbor with inbound soft reconfiguration disabled, FRR 10.7.1 sends a normal ROUTE-REFRESH for that family on an inbound soft clear if the neighbor advertised route refresh capability." | agrees | Require the actual FRR request on the wire as the boundary in AC-9. |
| `docs/architecture/update-building.md` | Facts | AC-9 OPEN negotiation | "FRR 10.7.1 advertises both Route Refresh (code 2) and Enhanced Route Refresh (code 70) in its capability-bearing OPEN." | agrees | Check both OPENs on the lab connection before trusting the negotiated bracket. |
| `docs/architecture/update-building.md` | Facts | AC-9 marker handling | "FRR 10.7.1 ignores a BoRR received before the family’s End-of-RIB when the peer advertised Graceful Restart. An accepted BoRR marks that family’s routes stale and starts the stale-path timer. An EoRR requires a pending BoRR, stops the timer and clears the remaining stale routes only when peer NSF is active." | agrees | Observe the initial End-of-RIB and the entire replay bracket, then check that FRR remains established with the three routes. |
| `docs/architecture/update-building.md` | Facts | Independently reviewed peer behavior | "BIRD 3.4.0 recognizes an ordinary repeat by its route attributes, source and filter state. An unchanged route returns from recalculation before export." | agrees | Keep ordinary equality separate from repair of a changed route. |
| `docs/architecture/update-building.md` | Facts | Independently reviewed peer behavior | "BIRD 3.4.0 handles an incoming route refresh for a particular channel by resending its stored outbound routes or requesting an export refeed." | agrees | Replay eligible output for the requested family. |
| `docs/architecture/update-building.md` | Facts | Reactor socket regression | "Before the repair, Ze sent byte-identical UPDATEs when a selected local IPv4 unicast or IPv4 FlowSpec announcement was repeated on the same session." | agrees | Exercise both wire encodings through the final Session writer. |
| `docs/architecture/testing/interop.md` | Facts | Historical and controlled stimulus | "Before the repair, both the original 4.2 api-flow helper and a helper that waited for each of the same seven commands to be acknowledged made Ze repeat the 255.255.255.255/32 source-and-destination FlowSpec announcement." | agrees | Use independent burst and acknowledged runs. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal. Thomas approved “Approve exact wire allowances, full fixture comparison, and diagnostic matching for migration refusals.” and then said “Yes. Stop once we’ve seen the first route added back.” Applied together, those decisions require a failed historical verdict if a positive is still owed at restoration. The independent acknowledged case observes its full silence interval." | departs | Source citation only. Retain `e5f81a992f` and replace the active spec path with `64fdde8592`, which records the restoration ruling. |
| `docs/architecture/testing/interop.md` | Facts | Single helper | "After the selected-writer repair, a single 4.2 api-flow helper that waited for each of the seven commands to be acknowledged produced five frames through the full omission interval: FlowSpec End-of-RIB, announcement of A, announcement of B, withdrawal of A and reannouncement of A." | agrees | Require this independent full-window observation in the permanent suite. |
| `docs/architecture/testing/interop.md` | Facts | Historical helper | "With API 4 pinned at migration, one run of the original 4.2 api-flow helper announced A then B and later repeated withdrawals and announcements of A. In another native run, the first UPDATE after End-of-RIB announced B while A was still owed. With the version unset, Ze withdrew B while the withdrawal and reannouncement of A were still owed." | agrees | Pin the fixture’s API version during migration and fail on any unexpected frame through the first reannouncement. |
| `docs/architecture/testing/interop.md` | Facts | Historical interleaving | "In a native run of the unmodified 4.2 api-flow helper, the first UPDATE after FlowSpec End-of-RIB announced B while the comparator was expecting A. All seven release records belong to one unordered group." | agrees | Require EOR and the independent B announcement once each by the restoring A. Keep all three A transitions ordered. |
| `docs/architecture/testing/interop.md` | Facts | Historical End-of-RIB timing | "The original 4.2 api-flow helper sleeps two seconds before its first command. It does not wait for the FlowSpec End-of-RIB. Ze’s initial synchronization sends its own marker independently of later process-originated routes." | agrees | The historical comparison checks for one End-of-RIB by the terminal reannouncement. Only the separate acknowledged helper establishes an End-of-RIB barrier before its first command. |
| `docs/architecture/testing/interop.md` | Facts | Interpreting a historical failure | "The deciding RIB iterates a map when selecting distinct pending destination keys. The bridge dispatches the surviving FlowSpec commands serially, and an accepted origin waits for settlement for its key on the matching destination." | agrees | Trace actual overlap, command settlement and frames on that session before attributing a terminal failure to Ze. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4. Thomas chose “Fix it within #4”." | departs | Source citation only. Replace the active spec path with `ede0b9630d`, which records the scope ruling, and `5844138922`, which implements it. |
| `docs/architecture/testing/interop.md` | Facts | VPN original | "In round 36 of the native 4.2 repetition, the unchanged api-attributes-vpn helper’s first announcement was refused because its selector matched no peer, and the mock reported an outstanding VPN UPDATE." | agrees | Reproduce filter delivery and the first command under controlled schedules before attributing the failure to either source path. |
| `docs/architecture/api/process-protocol.md` | Facts | Initial filter lifecycle | "Stage 2 projects a participant filter from the current delivery graph. After the startup phases settle, the server refreshes the graph, signals reactor startup completion, then starts the per-process post-startup fan-out." | agrees | Use the final resolved graph before admitting the endpoint callback, without waiting for peer establishment. |
| `docs/architecture/api/process-protocol.md` | Facts | Stale or missed filter | "A graph swap is serialized, but its participant notifications are enqueued after the swap lock is released. The worker considers running processes with a connection. The SDK stores each filter it receives and then invokes the registered handler after releasing its state lock." | agrees | Test out-of-order publication and same-connection completion independently of the observed VPN failure. |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | Post-startup notification | "a single slow or broken plugin cannot delay notification to the rest" | agrees | Current-filter admission is scoped to the endpoint receiving post-startup and bounded by its delivery deadline. |
| `docs/architecture/exabgp-bridge.md` | Bus scoping replaces ExaBGP's neighbor `api` block | Wrapper projection | "The bus hands each participant its compiled filter generically at Stage 2" | agrees | Use the bus-owned resolved peer IPs for the first script command. Keep explicit deny, runtime send enforcement and later rebuilds. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "it keeps the line intact and places an inline" | agrees | The change consumes the compiled graph and does not edit or render implied configuration. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path" | agrees | Look up the existing named participant in the active graph and bind its admission to its process incarnation. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `send > to` list written on a participant replaces the destinations" | agrees | Exercise the one configured destination and refuse another peer. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `receive > from` list limits who may address a participant" | agrees | Live and initial projections preserve all receive fields, including explicitly empty lists. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus enforces them when it receives the message" | agrees | Keep receiver-side command authorization during startup and after revocation. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "compile into one filter per participant" | agrees | Project the same compiled authority on configure, live updates and first use. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | No role/arbitration or privilege expansion accompanies the startup correction. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default" | agrees | Applied-snapshot bookkeeping concerns notification delivery only. The existing display reads its registered and configured sources. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | The plugin callback uses its already negotiated transport. gNMI listener authorization is unaffected. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "a command path names the subject and stops" | agrees | The wrapper sends the original command through the existing dispatcher and its compiled target scope. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it" | agrees | No command parser, pipe operation or answer transformation is needed to order participant-filter delivery. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-11-23 | "starts each declared external program in query mode" | agrees | Apply the runtime first-command ordering only to a running captured process. Offline config validation keeps the query handshake. |
| `ai/doors/system-plugins.md` | Who depends on it from outside | Existing scripts | "An operator's ExaBGP script" | agrees | Run the original config and script through the normal wrapper. |
| `docs/architecture/testing/interop.md` | Facts | AC-9 capture in the Ze container | "The Ze BGP lab image installs tcpdump and GNU coreutils. The native capture helper runs tcpdump on eth0 under GNU timeout and checks its listening marker in the Ze container." | agrees | Start the existing capture on Ze’s interface and verify completion before using the two directions of the trace as evidence. |
| `docs/architecture/testing/interop.md` | Facts | Pinned release control | "In one ExaBGP 4.2.25 release run, the original api-flow helper executed three times before its seven-frame fixture passed. A separate extended observation counted six helper executions and fourteen frames before EOF. In the extended capture, frames 5 through 14 were five pairs of the original 63-byte withdrawal of A followed by its 76-byte reannouncement." | agrees | First process exit cannot delimit this historical exchange. Keep the seven-frame release proof and the independent acknowledged Ze omission window. |
| `docs/architecture/update-building.md` | Local Duplicate Evidence in the Shared Adj-RIB-Out | Final writer | "An authorized withdrawal, an admitted batch carrying `NLRIBatch.Replay`, and an explicitly requested selected refresh" | agrees | Each exception reaches the wire under its existing ownership and eligibility checks. |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | Compare the actual negotiated output after policy. The Simpson configuration and encoding are unchanged. |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row" | agrees | Direct rebuilds and cursor replay retain their existing owner and revision rules. A new ordinary selection advances the selected revision independently of the last sent receipt. |
| `docs/architecture/api/process-protocol.md` | Current selection validation | Selected request and receipt | "An ordinary selected origin retained identical eligible output at the requested revision." | agrees | Outcome 5 acknowledges the installed revision. Explicit refresh uses the same authority and export checks and returns a written receipt after transmission. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | The existing authenticated method keeps its grant and typed payload. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No wire write means no new sent event was produced. Actual sends still publish normally. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads" | agrees | The operation retains its current dispatcher and dependencies. |
| `docs/plugin-development/protocol.md` | Selected output receipts | SDK users | "Keep that route eligible for withdrawal and refresh." | agrees | The SDK distinguishes the unchanged receipt from physical transmission and from retirement on both transports. |
| `docs/architecture/plugin/rib-storage-design.md` | Bounded selected output | Deciding RIB | "Suppression confirms retirement" | agrees | The existing suppressed outcome still means retirement. A retained result instead keeps the current acknowledged output available to refresh and withdrawal. |
| `docs/architecture/exabgp-bridge.md` | One write is one batch, and a batch nets before it reaches the wire | Historical burst | "Each row states what the batch DISPATCHES." | agrees | A pipe batch is a separate input to the writer and must be evidenced separately. |
| `docs/architecture/exabgp-bridge.md` | Script exit, respawn, and route ownership | Finite helper | "When an endpoint process exits, the engine withdraws its originated routes by default" | agrees | Check the actual migrated endpoint policy, exit, restart and resulting frames separately. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | The historical process follows the normal bus lifecycle. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64`" | agrees | The measured script uses the existing wrapper and transport. The repair resides at the BGP destination. |
| `rfc/short/rfc4271.md` | Compliance Checklist | Additional contract cited for the wire repair | "[RFC4271-9.2-1] [SHOULD NOT] A BGP speaker SHOULD NOT advertise a given feasible BGP route from its Adj-RIB-Out if it would produce an UPDATE message containing the same BGP route as was previously advertised. (§9.2)" | agrees | Discriminate the ordinary repeated local route from explicit readvertisement through the destination socket. |
| `rfc/short/rfc2918.md` | Compliance Checklist | Additional contract cited for the wire repair | "[RFC2918-4-3] [MUST] Otherwise, the BGP speaker shall re- advertise to that peer the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its outbound route filtering policy. (S4)" | agrees | Discriminate the ordinary repeated local route from explicit readvertisement through the destination socket. |
| `rfc/short/rfc7313.md` | Compliance Checklist | Enhanced-refresh lab contract | "[RFC7313-4-13] [MUST] Before the speaker starts a route refresh that is either initiated locally (§4)" | agrees | Read with the responding-to-a-request requirement below. |
| `rfc/short/rfc7313.md` | Compliance Checklist | Enhanced-refresh lab contract | "[RFC7313-4-1] [MUST] or in response to a "normal route refresh request" from the peer, the speaker MUST send a BoRR message. (§4) {single-polarity: positive; both refresh producers, RIBManager.handleRefresh (internal/component/bgp/plugins/rib/rib.go) and handleRefreshStructured (rib_structured.go), dispatch the BoRR before sendRoutes in one straight-line path with no input that selects a re-advertisement without it, so no refusal path exists to drive a negative}" | agrees | Require Ze’s leading marker on the measured enhanced-refresh connection. |
| `rfc/short/rfc7313.md` | Compliance Checklist | Enhanced-refresh lab contract | "[RFC7313-4-2] [MUST] After the speaker completes the re-advertisement of the entire Adj-RIB-Out to the peer, it MUST send an EoRR message. (§4)" | agrees | Require Ze’s trailing marker after the replayed advertisements. |
| `rfc/short/rfc7313.md` | Compliance Checklist | Enhanced-refresh lab contract | "[RFC7313-4-6] [MUST NOT] For a BGP speaker that supports the BGP Graceful Restart, it MUST NOT send a BoRR for an <AFI, SAFI> to a neighbor before it sends the EoR for the <AFI, SAFI> to the neighbor. (§4)" | agrees | Hold the FRR request until Ze has sent the initial family End-of-RIB when required by graceful restart. |
| `docs/architecture/api/update-syntax.md` | Raw Passthrough Commands | BGP writer or selected operation | "PATHS-LIMIT can refuse malformed input before any bytes are sent." | agrees | Raw diagnostic injection retains its own validation and does not enter the selected-origin comparator. |
| `docs/architecture/bgp/egress-attribute-rules.md` | ATOMIC_AGGREGATE policy admission | BGP writer or selected operation | "preserve foreign owners and omit withdrawals for paths the recipient never held" | agrees | Current slot ownership and policy removal are checked before duplicate admission. |
| `docs/architecture/bgp/on-demand-origination.md` | The decisions | BGP writer or selected operation | "Explicit manual withdrawals keep their existing semantics." | agrees | Manual withdrawals and registry retirement keep their own authority. |
| `docs/architecture/bgp/replay-cursor.md` | What it buys | BGP writer or selected operation | "neither retrying another group nor completion grants authority" | agrees | A refresh flag requests replay but cannot claim authority over another route or Session. |
| `docs/architecture/bgp/structural-forwarding.md` | Receive validation and cache changes | BGP writer or selected operation | "a replay in flight after a purge or a source withdrawal still meets no entry and is refused" | agrees | Received-source validation and replay continue on their existing path. |
| `docs/architecture/buffer-architecture.md` | When a copy is deliberate | BGP writer or selected operation | "A copy on the wire path MUST match one of the triggers below." | agrees | Reuse final slot evidence; keep no additional route payload history. |
| `docs/architecture/rib/unified-locrib.md` | The two triggers do not collapse | BGP writer or selected operation | "per received UPDATE, duplicates included" | agrees | The repair concerns issued local origins. Received route-server and reflector forwarding keeps its own trigger. |
| `docs/architecture/rib-transition.md` | Ordinary selected-route advertisement | BGP writer or selected operation | "worker sends the current selection and subsequent changes through the final engine writer" | agrees | Keep the established current-selection worker and its serial destination writes. |
| `docs/architecture/api/ipc_protocol.md` | Plugin Startup Protocol | BGP writer or selected operation | "All plugins must complete each stage before any proceed to next." | agrees | Selected output retains normal startup. AC-10 adds no cross-plugin barrier. |
| `docs/architecture/api/wire-format.md` | Method Naming | BGP writer or selected operation | "No method is derived from a module's file name." | agrees | The registered method name remains stable while its fields and outcomes are extended. |
| `docs/architecture/config/yang-config-design.md` | API Schemas: `ze-bgp-api.yang` and `ze-*-cmd.yang` | BGP writer or selected operation | "The declaration publishes the exact method a plugin sends without adding an operator command." | agrees | Change the input and result of the existing declared engine RPC in its YANG schema. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The change adds no data-plane feature or configuration. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start" | agrees | There is no data-plane configuration change. The superseding boot ruling below continues to govern. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation" | agrees | The RPC field has no firewall or VPP interpretation. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No data-plane selector is introduced. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Compare after the export chain has selected the next hop. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Egress export chains configure next-hop rewriting through one underlying" | agrees | The comparator consumes the existing export result. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into `policychain.Chain`" | agrees | The writer uses the final encoding after existing next-hop steps. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "explicit next-hop sets" | agrees | The last effective next-hop choice is part of the comparison. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Final next-hop evidence includes the MP next hop when present. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | Selected origins retain their chosen next hop. Explicit export rewrites still apply. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | The comparator adds no filter-chain member. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts." | agrees | A failed first-use filter correction belongs to the affected endpoint’s bounded outcome; the daemon and unrelated endpoints retain their startup policies. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start" | agrees | The superseding rule still governs services that fail startup. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "when one fails at boot, ze does not start in service" | agrees | AC-10 admits an endpoint’s post-startup callback only after the existing startup checks. A refusal or exclusion that would remove an essential service still prevents in-service startup. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "reaches the peers without the reactor lock `r.mu`" | agrees | The decision requires an immutable published peer list for the subscriber. In the working tree, `onFilterDefinitionChanged` calls `Reactor.Peers()`, which takes `r.mu.RLock`. That subscriber and its locking belong to separate work. AC-10 reads the plugin server’s published delivery graph. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value is `yes` fails at boot" | agrees | The public contract is rebuilt together. A mandatory plugin boot failure keeps the existing management-plane handling. |
| `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md` | Traps | Shared interop scenario registry | "the checker keys FRR's kernel with `ip xfrm` first" | agrees | Keep the OSPF/IPsec entries and their prerequisite and readback operations intact. The BGP change extends only the operation list for `bgp-route-refresh-frr`. |

### Changed fixture and process records

The historical fixtures write release `raw`, `announce` and `withdraw` steps and
the two allowance options. The runner's case discovery reads options in
`cmd_exabgp.go`; `readExaBGPCase` and `readExaBGPOption` read the script and
`orderExaBGPCase` groups it. Release proof consumes the original steps.
The Ze runner passes its comparison mode when it starts the mock. The
frame, inspected OPEN and decoded-route comparators consume the selected
expectations. `runExaBGPServer` owns the final result across connections;
the runner collects that process's exit and output, and `judgeExaBGPAllowed`
owns the per-case verdict. The mock's port and reload signal records, and its sole terminal line
`successful`, keep their existing spellings and producers.

### Selected output across the process boundary

The BGP UPDATE format stays the same. The repair changes whether the final
writer emits a body and extends the existing `select-routes` request and
response. The deciding RIB sends ordinary work through `selectedDispatch`
and explicit replay through `refreshStep`. Both use `SelectRoutesInput`.
An omitted refresh flag means ordinary work. Only an explicitly marked
refresh bypasses the ordinary equality decision. The mark grants no family,
ownership, policy or Session authority. Route Refresh must work when enhanced
markers are unnegotiated, and an ordinary new selection which arrives during
a refresh must still be handled as ordinary work.

The Go SDK's `SelectRoutes`, DirectBridge's typed callback, the server's
registered socket handler `opSelectRoutes`, `NewSelectedBatch` and the
coordinator carry the request to the same reactor. The engine owns the
decision and emits one final receipt per route. Add outcome 5,
`SelectedUnchanged`, for an ordinary selected origin whose current eligible
output remains installed and needs no new advertisement. The response echoes
the new requested and current revision. `SelectedWritten` still requires an
actual announcement. `SelectedSuppressed` and `SelectedAbsent` still confirm
retirement. A missing, unknown, contradictory or stale receipt cannot settle
current work. Both RPC transports and their bounded frame-size accounting
must agree on the new field and result.

The RIB's cached ordinary request envelope is smaller than one carrying an
explicit refresh flag. Size each producer's actual envelope before it sends
the batch, including an at-limit request and one over the limit. Do not
accept a retained receipt on a refresh, a received route or an absence.

`completeLocked` must continue to consider the retained path advertised to
that destination. Its subsequent removal, refresh and lifetime cleanup remain
owed. The refresh worker's source-barrier and acknowledgement consumers must
distinguish current output from an actual send. Keep the actual wire message,
announced-route and withdrawn-route counts and sent-event receipt unchanged
for the duplicate alone. An actual changed route or sibling retirement in
the same writer transaction still gets its own accounting.

The census searched Go and non-Go sources for `select-routes`,
`SelectRoutesInput`, `SelectRoutesOutput`, `SelectedWritten`,
`SelectedSuppressed` and `current-revision`. The YANG producer of the public
schema is `ze-plugin-engine.yang`; `selected.go` owns validation and size
accounting. Both in-tree RIB batch producers, both SDK transports, dispatch,
reactor settlement, acknowledgement and the active refresh worker are named
above. Historical Python and shell helpers use legacy text commands only.
External plugins using the updated method must rebuild against its declared
contract, per the owner's pre-release protocol decision.

The regular worker's policy reoffers remain ordinary even during a refresh.
Both the received refresh event and local resend enter the RIB's refresh
worker. Configured cursor replay and legacy replay have their own existing
wire authority. Preserve their behavior. In the updated SDK, check
`TestSelectRoutesSDKResultParity` and `TestSelectRoutesItemSizesComposeExactFrames`;
in the RIB, check `TestOrdinaryRefreshReplaysCurrentSelection` and
`TestSelectedDispatchReadyFollowsFinalWriterReceipt`.

### VPN helper startup and the current participant filter

The migrated 4.2 config grants `add-remove` the neighbor `127.0.0.1`. Its first
helper command announces two VPN prefixes. In round 36 the wrapper refused the
selector before dispatch and the peer never received the required UPDATE.
The log identifies neither the configure projection nor any later filter. First
write tests that deliberately hold and release the three events separately:
configure receipt, a graph update and admission to `OnAllPluginsReady`.
Observe the resolved send-rule targets in the SDK and in the translator when
it handles its first command. An explicitly empty/denied rule is a separate
negative control even if both paths currently produce the same diagnostic.

Use the existing per-process post-startup delivery after the reactor’s final
peer rebuild. For a participant with bus scope, compare the current immutable
graph’s projection with the projection this exact process and connection has
successfully applied. An acknowledged Stage-2 configure counts. When they
match, send the ordinary post-startup notification directly. When they differ,
use the existing participant-filter callback and wait for that connection’s
response within its own post-startup budget. Before admitting post-startup,
check that the process/connection is still current and the applied projection
still matches the currently published graph. A completed older snapshot cannot
discharge a newer one. Coalesce notifications toward the actual installed
graph, irrespective of the order its publishers leave the swap lock. Serialize
filter sends per incarnation so an older callback in flight cannot reinstall a
superseded filter after a newer one. Equality covers the whole participant
filter including resolved peer addresses and denies. Recheck after callbacks,
and on concurrent change repeat only within the existing deadline. A graph
change after the admission point uses normal live delivery and current daemon
send authorization. No new RPC field, capability, or transport is needed.

Do not hold a server, graph, process or SDK mutex while invoking user code.
In particular, release filter-delivery admission before `SendPostStartup`:
a handler may issue a nested engine operation and await a later live filter.
Graph publication only schedules live work and never waits on plugin code.
Keep socket `SendConfigureServing` reentrant, and keep both `CallRPC` paths
(DirectBridge callback and JSON socket). A wait, failure or restart at one
endpoint cannot block another endpoint’s callback or reactor peer start.
Cancellation, timeout or connection replacement prevents claiming success for
the old endpoint and follows its existing post-startup outcome reporting.
An ordinary endpoint with no scoped filter gains no prerequisite. Preserve
optional live-callback handling for external peers returning `unknown method` or
`not-understood`, and server-side deny on every dispatch. A missing scoped
projection is never sent as a nil unrestricted grant. A supported scoped
endpoint that cannot install an owed filter must not launch on stale scope.

Publishing a graph sooner can improve Stage-2 inputs but cannot by itself
order live deliveries. Refreshing all plugins synchronously would introduce a
global dependency on handlers that can wait for peer progress. The concrete
reproduction must distinguish first configure, missed push and stale push;
fix the demonstrated responsible paths and preserve existing results on the
negative schedules. Do not add delays to the helper or wait for Established.

## Allowance contract

The release recording remains the source for every ordinary expectation and for
proof mode. A fixture with a wire allowance retains its reason and attaches a
Ze expectation to each differing release step. Each declaration identifies
the session, sequence group and exact original frame or decoded route, including
its occurrence when duplicated. It states the complete replacement or an
explicit omission. An extra item names its group and exact value. Ambiguous,
unused, duplicate or unbound declarations fail with the fixture location.
The mock uses the existing predicates for ordinary frames and documents. An
inspected OPEN comparison stays byte-exact. A replacement carries its own
document expectation where the original step checks a document.

By default, frames within a group can arrive in any order. A replacement discharges
one named occurrence and holds Ze to its exact alternate value. A missing
ordinary frame, a different substitute, or an undeclared extra while the
group is being read fails. A withheld item needs evidence of its absence:
after the positive expectations of that group have arrived the mock observes
through the case's existing message deadline, or an expected session close.
A frame belonging to a later group or session that arrives before this
observation completes fails immediately and names the current group. Only after
that group completes may the next group consume input or an action run. It rejects a partial frame, unrelated socket error, early
client failure or outer run timeout as evidence of silence. A reappearing
omitted item or an original in place of its substitute names the obsolete
allowance. Reloads, subsequent sessions, replay and document comparisons
remain owed. Proof mode checks the unmodified release script with its original
matcher. Save mode can still collect evidence beyond a divergence and cannot
turn that evidence into a passing verdict.

A script specifies a finite exchange. In a final group that owes positive
items only, observation ends as soon as the last owed item matches, as it does
for an ordinary fixture. A duplicate arriving while another item is still
owed fails unless the fixture declares another occurrence. Traffic sent after
that last item lies outside the completed script. By default a final group declaring an
omission owes its silence observation through the deadline or
expected close described above, even after its final positive item has
matched. An unexpected frame in this interval fails. Test both boundaries
over a controlled connection, including a duplicate before the last item and
the return of an omitted item after the last positive match.

The historical 4.2 `api-flow` fixture opts in with
`option=allowed-wire-window:ordered-prefix interleave 1,3`. The numbers
identify one-based positive occurrences in release-file order after binding
the allowances: 1 is IPv4 FlowSpec End-of-RIB and 3 is B. The mock checks
A’s announcement, withdrawal and first reannouncement in that order. Both
End-of-RIB and B are required exactly once by that reannouncement, in any
order relative to each other, the first A and its withdrawal. A is the
port-3128 flow at `0.0.0.0/32`. B matches source and destination
`255.255.255.255/32`. Each non-KEEPALIVE frame must match a currently owed
positive under the normal checked frame comparison. Reject a duplicate,
a stale omission, a changed frame, a B withdrawal, and an early timeout or
close. On observing the restoring A, stop immediately and fail if either
End-of-RIB or B is still owed. Later frames cannot rescue the verdict. A subsequent helper cycle is outside the completed exchange.

A missing EOR or B at restoration is a failed historical fixture: its required
evidence was incomplete at the agreed boundary. A conforming exchange can
fail that test. A protocol or producer defect requires a separate finding.
Correlate the actual helper writes, pipe reads, exits and respawns with each
command’s admission and selected-writer receipt and the bytes received on
that same session. Compare with the full-window acknowledged companion and
the original pinned release. Preserve the failed verdict while diagnosing it.

Discovery requires a single session and a final raw UPDATE group with an
explicit omission, unambiguous non-terminal positive ordinals to interleave and an
unchanged terminal positive repeated from earlier in the group. Reject any
interleaving that can match an anchor, any changed release value that can
match the terminal, and any addition without a release position. The release
matcher still checks the original seven raw steps in their unordered group.


The case sets the existing `option=env:exabgp_api_version=4`. Apply the case
environment to `ze exabgp migrate` as well as the daemon, with fixture values
taking precedence over inherited ones. This produces `on-exit keep` for
the unchanged helper. The permanent independent Ze case uses the same seven
commands, waits for End-of-RIB and for each acknowledgement, and keeps its
helper and peer alive through the full omission window. A late UPDATE,
including another withdrawal or announcement of A, fails that case.

The mock emits the existing terminal line `successful` only after the last
step of the last session and after every declared Ze difference has been
observed. A stale difference is an error before the terminal line. The
runner requires the exact final line from the mock, its zero exit status and
the normal client outcome. It classifies that one completion as SKIP for a
Ze wire-allowance case and as PASS for an ordinary case or release proof.
Embedding the word in another output line cannot establish completion. A stale declaration, another error, incomplete result or timeout
fails even if diagnostic output contains the old allowed words. A fully
matching original requires deletion of its allowance. A pre-session migration
refusal keeps its existing text allowance, matched against that migration's
own error. It cannot excuse a later mock or daemon failure. Every wire
allowance in both historical suites, including OPENs, withheld frames and
4.2 decoded routes, is converted and independently judged. The two conf-flow
fixtures name the deliberate differences in their reasons. A new difference
seen during conversion needs its own supporting evidence.

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `./le test exabgp` over `test/exabgp-compat/old-*/` cases carrying `option=allowed:`

### Transformation Path
1. `readExaBGPCase` reads the expected frames and the allowance
2. `serveExaBGPConnection` matches each frame the speaker sends
3. An excused divergence consumes its declared expectation and matching continues; an unexcused one fails the case
4. The mock emits its terminal result after all sessions, and the runner records SKIP only for that completed result or the explicit migration refusal
5. For a locally originated path the deciding RIB issues its bounded request.
   The engine admits the issued origin, validates the selecting revision,
   builds destination output, applies export policy and compares the exact
   eligible slot under the writer lock. An actual send or authenticated
   retained slot then settles the selecting worker's obligation.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| mock to harness | the mock's final stdout record and process exit, read by the native runner | No |
| deciding plugin to reactor and back | Authenticated selected request and final receipt over both DirectBridge and framed JSON | Owed |

### Integration Points
- `matchExaBGPFrames`, `serveExaBGPConnection` and `matchExaBGPRoutes` check the selected raw, OPEN and decoded expectations.
- `runOneExaBGPTest` establishes completion and `judgeExaBGPAllowed` gives the case its verdict.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | |
| No unintended coupling (components stay isolated) | No | |
| No duplicated functionality (extends existing, does not recreate) | No | |
| Zero-copy preserved where applicable (refs, not copies) | No | The writer reuses final attribute signature, native NLRI evidence and the current Adj-RIB-Out slot. No second route history or copied payload table. |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The group and session identities in the fixtures are sufficient to name every intended difference | The native case reader keeps each step in its session and sequence group | An unrepresentable difference would need its own contract before the fixture can be converted | Run every allowed historical case, with a late change and missing-frame controls in both conf-flow cases | Confirmed. All 37 historical allowances reached the expected verdict. The two independent late End-of-RIB mutations failed. |
| A-2 | Removing the proven duplicate may reveal a distinct burst-netting or finite-helper lifetime difference | The original writes seven commands without waiting. The diagnostic helper waits for separate acknowledgements and stays alive. | AC-4 remains open even with a correct writer. | Run both scripts after the repair; trace actual reads, acknowledgements, exit/respawn and frames against the pinned release. | Confirmed by the pinned-release, unchanged-burst and acknowledged runs. |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Other allowed cases carry later differences nobody saw | cases that were SKIP go red | Each is a real difference: document it and name it in its allowance, judged by `ze-test-judge` |
| R-2 | An equal slot is classified as retired or reaped as an earlier writer attempt | Next refresh/withdraw misses it, or a spurious withdrawal follows the duplicate | Assert installed revision, attempt, owner and acknowledgement across the socket and RIB worker. |
| R-3 | Suppression masks a changed route or refresh | One path or direction passes while nothing useful reaches the peer | Check a changed FlowSpec action and unicast attribute, a real withdrawal/reannouncement, same bytes to a different destination, and ordinary and enhanced refresh. |
| R-4 | A successful writer regression is mistaken for a complete 4.2 fixture proof | The strict mock still reports an outstanding step, a mismatch before the historical reannouncement, or a truncated independent observation | Preserve the burst and seven-frame release proof. Require both the complete historical prefix and the independent full window. |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Historical verdicts, selected-route acknowledgements and ordinary or refreshed advertisements to established BGP peers. |
| How is it reverted? | Per-commit revert |
| Who else touches this path? | Specs that add allowances to `test/exabgp-compat/old-*` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le test exabgp` on an allowed case | → | `serveExaBGPConnection` continuing past an excused frame | a unit test in `internal/le/interoplab/bgp` driving a case with an excused frame 1 and a mutated frame 5 |
| ExaBGP helper or a native selecting RIB's `SelectRoutes` | → | Origin admission, RIB selection, actual reactor Session writer and installed Adj-RIB-Out slot | Record final socket bodies and both transport receipts. Validate revision and actual send totals, then change, refresh and withdraw the installed route. |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | `test/exabgp-compat/old-4.2/conf-flow.ci` and `old-5.0/conf-flow.ci` as committed | SKIP with their allowance, after checking every raw step of each current fixture, including its final group |
| AC-2 | The same cases with an unexcused later step changed in the speaker or fixture, including the last ordinary frame | FAIL, naming the mutated frame |
| AC-3 | An allowed case whose allowed divergence is gone | FAIL, asking for the allowance to be deleted (unchanged) |
| AC-4 | Every other allowed `exabgp-compat` case | Still SKIP, or a newly visible difference is documented and named in its allowance under `ze-test-judge` |
| AC-5 | Issue the same local IPv4 unicast or IPv4 FlowSpec route twice, with separately admitted origin receipts and increasing current revisions for the same selecting owner and established destination. | Exactly one announcement reaches that peer. The second ordinary selection leaves the new revision and current attempt on the same eligible output slot, with a positive retained receipt and RIB acknowledgement. Its wire counts and sent event do not change. |
| AC-6 | Change the final unicast attributes or FlowSpec action, withdraw the selected route, then reannounce it. Exercise another session, owner, slot and ADD-PATH identity, stale authority and policy exclusion. | Initial, changed, readmitted and authorized withdrawal frames reach their proper recipient. Matching evidence applies only to the exact current selection and destination. Exclusion retires the old slot. A stale owner, revision, or session cannot claim or change a successor's output. |
| AC-7 | Request ordinary RFC 2918 refresh and negotiated enhanced refresh for an installed selected origin after an equal ordinary reissue; pass both ordinary and refresh requests on the typed and socket transports. | For the requested family the peer receives the eligible route again and the actual send counts advance; negotiated markers keep their order. A valid refresh succeeds without enhanced markers. Ordinary work on the same revision or during a refresh retains ordinary semantics. Suppressed, absent and stale results retain their separate meanings; contradictory or unknown results fail. |
| AC-8 | Run the authentic finite 4.2 `api-flow` burst with its explicit API-4 migration pin, ExaBGP 4.2.25 with the original release recording, and a separate permanent Ze case acknowledging the same seven commands. | The historical Ze comparison requires A, withdrawal of A and restored A in order. IPv4 FlowSpec End-of-RIB and B must each have arrived exactly once when the first restoration arrives. They may precede or follow either earlier A transition. Stop at restoration and fail immediately if either obligation is outstanding. This is the test’s completion condition, independent of when a helper or peer might send another frame. Check every frame through and including restored A. A stray frame, duplicate, missing or changed final frame, or B withdrawal before completion fails. Later helper generations may legitimately withdraw and reannounce A after completion. The original config, helper and seven raw release steps stay intact. The acknowledged helper waits for End-of-RIB and receives seven acknowledgements. Require its exact sequence End-of-RIB, A, B, withdrawal of A, A, followed by the full 60-second quiet interval on the live connection. Any extra UPDATE or early close there fails. All three runs are required. |
| AC-9 | In the existing `bgp-route-refresh-frr` lab, an authenticated Ze local origin on the ordinary deciding RIB is accepted twice with identical output, then FRR issues a real inbound soft clear for this neighbor/family. | The joined capture on Ze’s `eth0` contains one Ze-to-FRR announcement of the target before the FRR-to-Ze ROUTE-REFRESH, a Ze-to-FRR readvertisement after that request, and no withdrawal of the target. Set `session { capability { route-refresh enable; } }` on Ze’s peer1. Both captured OPENs must show basic and enhanced refresh advertised and received (codes 2 and 70); require Ze’s initial IPv4-unicast End-of-RIB before the request. Ze must send an IPv4-unicast BoRR, the replayed UPDATE and an IPv4-unicast EoRR in that order after FRR’s normal request. Missing negotiation or a missing marker fails this scenario; AC-7 separately covers ordinary refresh without enhanced markers. FRR remains established and retains the target and the two legitimate sibling prefixes. The OPEN negotiation and marker checks use the `bgp_open_capability` and `bgp_route_refresh_receive` facts in [UPDATE building](../../../docs/architecture/update-building.md#facts). An ordinary duplicate, no request, or an empty refresh interval fails even if FRR’s final route table looks right. |
| AC-10 | Start the original `old-4.2/api-attributes-vpn` config and helper. Under controlled startup deliver a partial then complete scoped projection; independently hold an older push across a newer graph, including revocation or process replacement. | The helper’s first permitted announcement produces both original VPN NLRIs and the complete historical case satisfies its existing wire assertions. A second, denied peer receives neither route. On socket and DirectBridge callbacks, post-startup observes this incarnation’s current effective scope. A stale push cannot undo a newer scope and an old connection cannot acknowledge for its replacement. Reentrant callbacks, an unrelated slow endpoint, cancellation and a no-bus/optional-callback endpoint preserve independent progress and bounded outcomes. |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| a test driving an excused first frame and a mutated fifth frame | `internal/le/interoplab/bgp/exabgp_allowance_test.go` | AC-2 | |
| Early-group, malformed-declaration, stale-declaration, wire completion and migration-error cases | Mock and native runner unit tests | An early later-group frame fails immediately, a malformed declaration fails discovery, and SKIP requires the completed mock or its declared migration refusal. A zero-exit process printing a line containing the word successful among other words fails. | |
| Ordinary selected origin on an Established recording Session | `internal/component/bgp/reactor/selected_origin_duplicate_test.go`, sharing the existing selected-origin writer fixture | First write, repeat with a new receipt and revision, changed final content, explicit refresh, absence and reannouncement. Check physical bodies, outgoing slot and attempt, peer statistics and sent-event counts. Exercise classic IPv4 and MP FlowSpec plus ADD-PATH identity and replacement Session. | Red observed in both families |
| `TestSelectedOriginRefreshWithoutEnhancedCapability` | `internal/component/bgp/reactor/selected_origin_duplicate_test.go` | AC-7. Negotiate IPv4 unicast with a recording peer whose OPEN advertises code 2 and omits code 70. After an identical ordinary reissue has settled, send the peer’s normal IPv4-unicast ROUTE-REFRESH. Drive `SelectRefresh` Begin, the refresh-marked `SelectRoutes` through the selected writer, and `SelectRefresh` End. Expect `rpc.SelectedRefreshNotNegotiated` (outcome 2) on both marker calls and a written receipt on the route. Decode exactly one new target UPDATE and zero BoRR or EoRR frames on the peer connection. | Owed |
| Historical `ordered-prefix interleave 1,3` on a recording connection | `internal/le/interoplab/bgp/exabgp_allowance_test.go` | Exercise all 12 permutations of End-of-RIB, B, A and withdrawal of A in which A precedes its withdrawal, followed by restored A. Reject an outstanding End-of-RIB or B at restoration even when the missing frame follows it, duplicate EOR, B or A, withdrawal before A, a missing or altered restoration and every undeclared UPDATE. The acknowledged companion separately enforces its sequential order and silence window. | AC-8 |
| `TestPostStartupUsesCurrentParticipantFilter` and `TestStaleParticipantFilterCannotOverwriteCurrent` (new) | `internal/component/plugin/server/participant_filter_test.go` and post-startup tests | Channel-controlled allowed/denied projections and single-connection acknowledgements, both transports. Capture original grant, obsolete no-target filter and latest allow or revoke. Park the stale send before rebuilding, replace a connection before acknowledgement and reenter through an engine command while a live filter can still complete. Confirm matching Stage 2 requires no corrective callback. | AC-10, reproduce before repair |
| Deciding RIB and plugin RPC | RIB dispatch/refresh, RPC DTOs, SDK and server transport tests | Retained receipt settles a current possible path in the deciding RIB, so future removal and refresh stay owed. The refresh mark survives both transports. Cover request/response size bounds, unknown receipt and misuse on an absence. | Owed |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `conf-flow` | `test/exabgp-compat/old-4.2/`, `old-5.0/` | AC-1, AC-2 | |
| `INTEROP_SCENARIO=bgp-route-refresh-frr ./le test integration interop` | Existing FRR scenario, `announcementPlan`, `checkers.go` and its two lab configs | Today the helper sends three prefixes once and the checker polls the same three routes twice. Extend it: activate the bounded tcpdump on Ze’s `eth0` before the session handshake, verify both OPENs advertise codes 2 and 70, wait for the initial advertisements and Ze’s IPv4-unicast End-of-RIB, bind the repeated target to a completed new selected revision, then issue FRR’s soft inbound clear. Join the capture and check its packet/drop totals against the native history. Decode both directions, AFI/SAFI, target NLRI and refresh subtypes on that connection. A type-5 message alone cannot establish a normal request or either marker. Count target announcements on each side of the actual request; retain the sibling routes as positive controls. Ensure the peer can send an actual refresh rather than answer its command from inbound soft-reconfiguration storage. | AC-9 owed |
| `old-4.2/api-flow` release proof and Ze run, plus `test/plugin/exabgp-api-flow-acknowledged.ci` and the existing refresh cases | The pinned 4.2 helper and seven-frame recording, the actual migrated daemon, a strict recording peer; `test/plugin/plugin-refresh.ci` | AC-5 through AC-8. Keep the original comparison and the permanent Ze-only acknowledged companion separately discoverable. Mutate a pre-boundary duplicate, a B withdrawal, the order of withdrawal/reannouncement and the final frame. Insert a late duplicate into the acknowledged case. All must fail, while a subsequent A cycle lies outside the completed historical prefix. | Owed |
| `old-4.2/api-attributes-vpn` | Original `.ci`, `etc/api-attributes-vpn.conf` and `etc/run/api-attributes-vpn.run` | Re-run the authentic case and the historical proof campaign that exposed round 36. Capture the allowed first command and both VPN prefixes at the peer. Preserve existing wire differences and every later assertion. | AC-10 owed |

## Files to Modify

The spec was created on 2026-11-01 in `660ec70b4b`. The directory-based
format was introduced on 2026-11-29 in `b66edaa89d` and added to the
template in `e640a79722`. This earlier spec retains its
file declarations under the existing-spec rule in
`docs/contributing/spec-workflow.md`, “Design approval”.

- `internal/le/interoplab/bgp/exabgp_case.go`, `internal/le/interoplab/bgp/exabgp_frame_equal.go`, `internal/le/interoplab/bgp/exabgp_old.go` and `internal/le/interoplab/bgp/exabgp_server.go` - implemented fixture declarations and complete per-session comparison.
- `internal/test/cli/cmd_exabgp_old.go`, `internal/test/cli/cmd_exabgp.go` and their tests `internal/test/cli/cmd_exabgp_old_test.go` and `internal/test/cli/cmd_exabgp_test.go` - parse and validate the case, select the DUT, and require the final result.
- `test/exabgp-compat/old-4.2/` and `test/exabgp-compat/old-5.0/` - reviewed wire declarations beside unchanged release recordings.
- `internal/component/bgp/reactor/session_ownership.go`, `internal/component/bgp/reactor/session_ownership_walk.go`, `internal/component/bgp/reactor/reactor_api_selected.go`, `internal/component/bgp/reactor/selected_flush.go` and `internal/component/bgp/reactor/selected_write.go` - admit ordinary or refresh work at the final classic/MP writer, retain current slots and account for actual writes.
- `internal/component/bgp/plugins/rib/rib_selected_dispatch.go`, `internal/component/bgp/plugins/rib/rib_selected_refresh.go` and `internal/component/bgp/plugins/rib/rib_selected_batch.go` - request intent, size budget and installed-output acknowledgement.
- `pkg/plugin/rpc/selected.go` and `internal/core/ipc/yang/ze-plugin-engine.yang` - the selected request and positive retained outcome, validation and public schema.
- `internal/component/bgp/plugins/rib/rib_selected_lifecycle_test.go` and `internal/component/bgp/plugins/rib/rib_ordinary_refresh_test.go` - positive retained receipt, subsequent refresh and removal.
- `pkg/plugin/rpc/selected_test.go`, `pkg/plugin/rpc/selected_sizes_test.go` and `pkg/plugin/sdk/sdk_selected_test.go` - valid/invalid outcomes, encoded budgets and both public transports.
- `internal/le/interoplab/bgp/helper.go`, `internal/le/interoplab/bgp/checkers.go` and `internal/le/interoplab/bgp/speaker_test.go` - the existing FRR refresh scenario’s stimulus and checker. Use the existing Ze-container capture and full-duplex history.
- `internal/le/interoplab/bgp/check_packet_capture.go` - keep the shared completeness check and identify the active scenario when it reports a capture error.
- `internal/le/interoplab/bgp/check_delayopen.go`, `internal/le/interoplab/bgp/prepare_gobgp_reload.go` and `internal/le/interoplab/bgp/check_gobgp_reload_wire.go` - use the same IPv4 BGP capture filter and tcpdump interrupt argument wherever these capture consumers require them.
- `test/interop/scenarios/bgp-route-refresh-frr/ze.conf` - bind the test origin and ordinary deciding RIB for the FRR session and explicitly enable the route-refresh capability on peer1. `ze-bgp-conf.yang` makes the capability opt-in; `config_capabilities.go` advertises basic and enhanced refresh together when enabled.
- `docs/architecture/testing/interop.md` and `docs/functional-tests.md` - allowance grammar, verdict, measured historical behavior and FRR wire proof.
- `docs/architecture/update-building.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/api/process-protocol.md` and `docs/plugin-development/protocol.md` - final writer, deciding RIB, public selected-operation contract and SDK.

- `internal/component/plugin/server/delivery_graph.go`, `internal/component/plugin/server/startup.go`, `internal/component/plugin/server/poststartup.go`, `internal/component/plugin/server/server.go` and `internal/component/plugin/server/participant_filter_test.go` - confirmed initial and live filter application on the captured connection, independent post-startup admission and startup regressions. `internal/component/plugin/ipc/rpc.go`, `pkg/plugin/sdk/sdk_dispatch.go` and `internal/plugins/exabgp/main_sdk.go` are existing transport/receiver controls. No new plugin protocol fields or BGP peer-start order are proposed.

## Files to Create

- `test/plugin/exabgp-api-flow-acknowledged.ci` - permanent Ze-only companion to the unchanged 4.2 helper. The release-population runner cannot discover a plugin-suite case.
- `internal/le/interoplab/bgp/exabgp_allowance.go`, `internal/le/interoplab/bgp/exabgp_omission.go` and `internal/le/interoplab/bgp/exabgp_allowance_test.go` - delivered by the earlier harness phases.
- `internal/component/bgp/reactor/selected_origin_duplicate_test.go` - the selected origin's real socket regression in IPv4 unicast and IPv4 FlowSpec.
- `internal/le/interoplab/bgp/check_route_refresh.go` and `internal/le/interoplab/bgp/check_route_refresh_test.go` - scoped checks on the full-duplex Ze–FRR trace from Ze’s `eth0`, including unchanged-table, duplicate-before-refresh and empty-bracket negative controls.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | Extend the existing `select-routes` request and final outcome in `internal/core/ipc/yang/ze-plugin-engine.yang`. No operator config or new method. |
| CLI commands/flags | Yes | `le test interop-bgp exabgp-server` receives the comparison mode from the outer runner’s existing `--dut` selection. `exaBGPServerArgs` must carry it in both the normal run and foreground debug run, and the usage reported by `runExaBGPServer` must name it. Direct helper invocations without a selection continue to compare the release script. |
| Functional test for selected RPC change | Yes | AC-5 to AC-8 exercise ordinary local selection, actual refresh output and both plugin transports. |
| Metrics | Yes | Verify no actual wire/message/route counter or sent callback increments on the ordinary identical route. Keep the existing suppression accounting separate. |
| Helper CLI coverage | Yes | Exercise both runner launch paths with Ze and release proof selected, including a named executable and the save-directory argument. Through the helper entry point check the default release comparison, explicit Ze comparison of a declared difference, and refusal of an unknown selection with usage. |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md` and `docs/functional-tests.md` document the new wire declarations and verdict. The latter’s “ExaBGP Compatibility Test Ports” section also gives the mock’s invocation in foreground mode and the effect of the comparison selection. |
| 11 | BGP and public plugin contract changed? | Yes | Update the selected writer, RIB completion, process protocol and SDK pages in phase 5 with the positive retained receipt and explicit refresh semantics. |

## Design presentation

### What changes

An allowance describes exactly what Ze sends differently from a release recording.
The compatibility runner can report SKIP only once the mock has checked the
whole script. An editor converting a fixture keeps the release baseline and
adds the documented Ze differences beside it.

The writer now proposed for phase 5 compares the final eligible local
advertisement with the current route on that connection. A proven duplicate
keeps its selected slot and acknowledges the new revision without sending.
The selected API gains an explicit refresh flag and outcome 5 for retained
output. Actual refresh still writes the route. The original burst and the
separately acknowledged commands must both be verified against the real peer. Only the historical Ze run ends at the first route’s reannouncement. The permanent acknowledged case continues listening through its full deadline.

The original VPN helper can currently start with a participant filter that
rejects its first allowed command. Its own post-startup handler must see the
current compiled scope. A supported receiver that cannot apply a required
correction records a bounded failed post-startup outcome. Other plugins and
peer establishment continue independently.

### Before and after

1. Before the harness repair the first unexpected UPDATE in either historical
   conf-flow case could yield SKIP immediately. Today that SKIP requires the
   remaining ordinary routes and end markers to match as well.
2. Change an ordinary later UPDATE in the pre-repair fixture and the old runner
   still printed the allowed reason. The landed harness reports FAIL with the session,
   sequence group and unmatched expectation.
3. An allowance that has outlived the difference produces FAIL and names the
   declaration to remove. A documented configuration refusal produces SKIP
   only if migration itself returns its expected diagnostic.
4. Before the writer repair, issuing the same local IPv4 route twice at revisions 1 and 2
   sent two byte-identical UPDATEs. The repair sends one and leaves revision
   2 advertised. A different ORIGIN or FlowSpec action then sends an UPDATE;
   a later authorized removal sends the withdrawal. Refresh of eligible
   installed output also sends an UPDATE even when its bytes are identical.
5. Before the repair, an equal ordinary or refreshed selected route reached the RIB as a
   written result. After the repair the ordinary repeat yields retained
   (outcome 5); refresh is marked explicitly, reaches the socket and yields
   written (outcome 1). Export exclusion still retires the prior slot and
   yields suppressed (outcome 2).

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Continue reading and count differences | A regression can replace a deliberate difference and keep the same count. |
| Rerecord each entire case against Ze | It discards the independent release expectation and makes the difference disappearing invisible. |
| Suppress in the script bridge or RIB before egress | Input equality cannot establish equality after export policy, next-hop resolution and destination encoding. Independent unicast and acknowledged FlowSpec runs already reproduce the final-writer defect. |
| Reuse the suppressed receipt or infer refresh from the revision or a pending enhanced marker | The deciding RIB treats suppression as completed retirement. Ordinary work can repeat a revision, and RFC 2918 refresh can occur without enhanced markers. |
| Declare the duplicate an extra or replace the historical helper with the paced one | Either would hide the production defect or remove independent evidence about pipe reads and process lifetime. |

### Documents departed from

The previously approved harness phases changed the following historical contracts;
their sections now document the implemented comparison.

1. `docs/functional-tests.md`, “ExaBGP Verify Output”, formerly required a
   failed run bearing the declared text. Its current migration allowance
   accepts the migration process's own refusal diagnostic. Its wire
   allowance requires the completed comparison.
2. `docs/functional-tests.md`, “How an ExaBGP Compatibility Case Passes”,
   now documents substitutions and observed omissions of named release
   steps in Ze mode. Every group boundary and the final `successful` line
   still hold.
3. `docs/architecture/testing/interop.md`, “What It Tests”, now permits
   a signal after matching, or discharging the declared differences of,
   each preceding group. An early signal still fails.

Before the historical amendment, `docs/functional-tests.md` allowed frames within every group in any order and observed each omission until the deadline or expected close. The page now orders the three transitions of A and ends the historical exchange at its first restoration, which succeeds only when both End-of-RIB and B have arrived exactly once. The separate acknowledged case still observes the entire deadline.

Before the selected-output repair, `docs/architecture/api/process-protocol.md` and `docs/plugin-development/protocol.md` specified four outcomes. A repeated ordinary announcement that reached the wire returned 1. Both pages now document outcome 5 for an unchanged eligible local origin and an explicit request for refresh. The public YANG range is 1–5. The in-tree participants follow this contract directly under the established pre-release decision.

The two 2026-11-30 decision rows in `docs/architecture/testing/interop.md`
currently cite this spec’s active path, which closure removes. For the
historical FlowSpec rule, the proposed Source cell retains `e5f81a992f`
(the terminal approval for full comparison) and replaces the path with
`64fdde8592` (the recorded restoration decision). For the VPN startup rule,
replace the path with `ede0b9630d` (the recorded “Fix it within #4” decision)
and `5844138922` (the implemented first-command repair). Only the two Source
cells change. Both Decision cells, prohibitions and dates are preserved.

### Choices for Thomas

The pending approval covers these two citation replacements so readers can still find both decisions after closure: `e5f81a992f` and `64fdde8592` for the historical FlowSpec rule, `ede0b9630d` and `5844138922` for the VPN startup rule.

The earlier approved phases replace the documented text allowance for wire
cases with explicit Ze expectations, while retaining diagnostic matching for
migration refusals.

Thomas’s terminal approval for design `2ff71325ed26`, recorded in `e5f81a992f`, reads “Approve exact wire allowances, full fixture comparison, and diagnostic matching for migration refusals.” On the historical stopping point he said “Yes. Stop once we’ve seen the first route added back.” The design combines full comparison with that stopping point: if an expected positive is still missing at the first restoration, the fixture fails immediately. A later frame cannot complete it. This is the test’s interpretation of the two decisions.

Thomas approved the amended public receipt and refresh contract on 2026-11-30. His words were “Approve retaining unchanged selected local routes with outcome 5 and explicitly replaying them on refresh.” The independent acknowledged case observes the full omission deadline. The original script, config and release expectations are retained.

Thomas chose “Fix it within #4” for the VPN helper startup race. AC-10 preserves the historical first command and every peer-side comparison. The exact failing snapshot in round 36 remains undetermined until the controlled reproduction.

## Implementation Steps

### Progress on 2026-11-30

The runner regression first failed because `judgeExaBGPAllowed` changed a
late wire failure into SKIP when the test inserted the expected migration
diagnostic into the reported wire error. The scoped unit run of `internal/test/cli` and
`internal/le/interoplab/bgp` subsequently passed. The allowance matcher and
the typed migration verdict are exercised through their normal entry points.

Using the named working-tree launcher and draft fixtures, the mock completed
11 historical wire cases from 4.2 and 22 from 5.0. The two `conf-flow` cases
kept all 16 and 17 original raw steps respectively. Separate copies changed
the final expected IPv6 FlowSpec End-of-RIB octet from 85 to 84 in hex. Each
mutated case failed with one frame outstanding and printed the actual and
expected frame. The native 4.2 `conf-flow` comparison completed all 80 runs with
its expected wire allowance. In release proof mode ExaBGP 5.0.15 passed the 5.0
`conf-flow` draft against all 17 unmodified release raw expectations. Three other historical 5.0 allowances cover migration
refusals. The remaining 4.2 wire fixture at this point was `api-flow`. Its
finite helper sends seven commands without waiting for replies, and the
baseline capture shows repeated frames after its first exchange.

With the original 4.2 helper, the mock rejected a second announcement of the
`255.255.255.255/32` source-and-destination flow with three frames still owed.
A scratch helper waited for End-of-RIB and received an acknowledgement for
each of the same seven commands in order, yet the mock rejected the same
duplicate with the withdrawal still owed.

Both permanent reactor socket regressions independently failed before the
repair. The second issue sent the same unicast or FlowSpec body a second time.
The unicast scratch probe also changed ORIGIN and removed the path, confirming
the same destination writer can emit an actual changed body and withdrawal.
In the acknowledged FlowSpec trace both repeats reached the writer with a
current selected local slot, equal native identity, no replay flag and no
readable signature at the admission check. The original and diagnostic
failures occurred with outstanding positive obligations.

The pinned release control used ExaBGP 4.2.25, the original config and the
unmodified finite helper. In this run the original seven-frame script
completed with `successful` after three helper executions. A separate capture
held the peer open after that recording: six executions, fourteen frames,
then EOF. The seven additional frames did not match the diagnostic sentinel;
it served only to keep the capture open. A first process exit would therefore
cut short even this release control. An actual frame before the historical
comparison finishes must still be accounted for. The release run does not
by itself determine how to delimit a Ze omission across a respawn.

With the repaired writer, both original reactor duplicate tests passed. The
acknowledged 4.2 diagnostic completed all seven commands in one helper. Its
capture contained IPv4 FlowSpec End-of-RIB, A, B, withdrawal of A and A again.
The comparison completed its full observation interval with those five frames.

The unchanged historical helper exposed a second issue. With the API version
unset, the migration used Ze's default exit cleanup. Ze withdrew B while two
expected frames for A were still owed. The helper contains no withdrawal of B.
Running migration with the existing API-4 pin produced `on-exit keep`. With
the original configuration and helper, all five expected Ze frames then
matched. Six executions of the helper produced another ten withdrawals and
ten announcements of A during the omission interval. The mock rejected those
twenty extra frames. The extended 4.2.25 release capture also contained later
withdrawals and announcements of A. The native `job-historical-42-original-prefix-11f7b225.log` instead received B immediately after End-of-RIB while the comparator expected A. Independently, the bridge source permits a third order: one pipe read can install A, then a read containing the B commands and the A withdrawal dispatches that withdrawal before surviving B and the restoring A. This is a deduction from `netRun`. The capture establishes B-before-A only. The historical helper’s two-second sleep creates no End-of-RIB barrier. The 12 passing test permutations follow the comparison rule and make no prediction about how often a producer emits any given order. The approved historical end is the first reannouncement of A. The tests below exercise that rule through the native runner and the independent full-window case.

The named launcher and private Ze binary completed the unmodified historical
4.2 helper at the first restoration of A with every expected positive present.
A TCP relay then changed one point in each of four separate runs. The mock
rejected each altered frame: a changed traffic rate on the restored A with one
frame still owed, a duplicate B and a withdrawal of B with three still owed,
and an early restoration of A with two still owed. The independent companion
received all seven acknowledgements, observed a full minute of silence and
confirmed the helper was still running. Swapping the initial announcements or
injecting a later End-of-RIB each made that companion fail.

FRR 10.7.1 received the local route once before its refresh request. The wire
capture showed the negotiated refresh capabilities and exactly one replay
inside the enhanced refresh markers. FRR retained all three routes on its
established session. The lab recorded a passing verdict. Its Docker cleanup
timed out after that verdict; a separate check found no remaining container
or network for that run. The RIB and destination-writer repairs landed in
`4792a675c7` and `6019ac8d7d`.

The checker landed in `77332b5ae3` and the historical stopping rule in
`64fdde8592`. The original 4.2 flow completed 80 of 80 native runs under
load. The independent judge checked its unchanged seven raw release steps
and all four negative controls before the fixture landed in `e6b2b02114`.
The independent acknowledged case passed all 80 native stress invocations.
Each completed the wire comparison and confirmed the same helper was still
alive after the full 60-second interval. The regular plugin test directory
now contains `exabgp-api-flow-acknowledged.ci`.

In round 36 of the separate 4.2 historical batch, `api-attributes-vpn`
failed. Its helper immediately asks Ze to announce two prefixes. The bridge
refused that command because its active send filter had no matching peer,
although the configuration grants that helper the named peer. The test then
timed out waiting for the routes. The log records the refusal before dispatch.
It does not identify which filter snapshot was active in the bridge. All nine
other historical cases in that round completed their wire allowances.
The 4.2 `api-teardown` helper independently hit the same refusal in its 65th
trial. Its first command announced 1.1.0.0/16. The later administrative reset
reached the peer while that first announcement was still owed. The runner
reported both the rejected wire frame and the bridge's earlier refusal.
The server regressions then reproduced two independent schedules without
a sleep. In TestParticipantFilterAtPostStartup/granted-peer the central
graph held 192.0.2.1 before the callback, while the SDK's configured target
still had an empty address. In TestParticipantFilterIgnoresObsoletePublication
a newer filter had been installed in the SDK before the delayed older
publication restored the empty address. Both failed on that exact comparison.
The explicit-none control passed. These results distinguish the two defects.
The historical log alone does not tell which one happened in round 36.

Eight other 4.2 cases and all 21 remaining 5.0 cases completed 80 of 80
native trials apiece. Their original release directives stayed byte-identical.
With the startup repair, the historical VPN and teardown helpers each passed
80 of 80 more native trials. The VPN peer received both original prefixes.
The teardown peer received its announced routes before the reset. Promotion
preserved every original release directive in both files.

A prior disk-backed run completed 66 paired trials. In the next batch all
twelve daemons timed out before BGP established a session. Each still had
only its public CA certificate on disk. The successful 80-round rerun used
the test build's in-memory store and temporary configuration directories
on tmpfs. Its TCP peers, ExaBGP helpers and frame expectations were unchanged.

The independent two-neighbor test runs the original VPN helper. Its granted
neighbor received both VPN routes. The second neighbor received a separate
control route and neither helper route. The test passed 80 times. Granting the
helper both neighbors made the same check fail on the first forbidden route.
The original single-neighbor test continues to exercise immediate startup.




1. Initial unit regression: an excused frame 1 and a mutated frame 5 returned SKIP on the original runner
2. The allowance names its frames; the mock continues past an excused one
3. conf-flow red with a late mutation, then green as committed
4. Run every allowed `exabgp-compat` case
5. Reproduce and repair the ordinary selected local writer and its receipt.
   Run both families and both plugin transports, then the targeted actual
   refresh and removal cases with the normal session and ownership fences.
6. Independently re-run the unchanged 4.2 burst, the pinned release and the
   permanent acknowledged stimulus. Record the API-4 migrated `on-exit keep`,
   the historical terminal rule with all 12 admissible orders for the preceding four frames, seven release steps and the independent full silence window. Only
   close after AC-1 through AC-10 pass and every allowed change has been judged.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Correctness | A divergence the allowance does not name fails the case |
| Rule: testing | Every allowance change carries a `ze-test-judge` verdict |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Late-frame mutation fails | conf-flow run with a mutated frame |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | N-A, test tooling |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Test fails on behavior mismatch | Re-read the source in Current Behavior |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- Capture records unexpected input for inspection. Only a declared alternate or proven omission discharges an ordinary expectation in an allowed Ze run.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `green-that-could-not-have-been-red.md` | 2026-11-01 | exabgp-compat allowed case stops comparing at its first divergent frame |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The allowance names the frames it excuses | Allow any text match, as before the harness repair | A text match excuses the whole rest of the case |

## Known Limitations
- A group that declares an omission may take until the existing message deadline to finish. A timeout of the whole case cannot prove that omission. A positive-only group completes with its last owed item. The marked historical ordered prefix also ends at its last owed positive and establishes absence only up to that frame.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [x] Metadata table present, with a valid Status, Depends, Phase and Updated
- [x] Current Behavior and Data Flow sections completed
- [x] AC-N rows carry testable assertions

### Goal Gates (MUST pass)
- [x] AC-1 through AC-10 all demonstrated
- [x] The targeted tests pass: the scoped package tests of `internal/le/interoplab/bgp` and `internal/test/cli`, and `./le test exabgp`

### TDD
- [x] Tests written
- [x] Tests FAIL (paste output)
- [x] Tests PASS (paste output)

The default ExaBGP encoding run finished 42/42 in 40.3 s (job-exabgp-encoding-all-7c4912bb.log). The separate current API population recorded 49/68 with 19 failures, all reproduced in the saved 48/68 baseline. The four-package exploratory run job-unit-pkg-10a7b02a.log also failed outside the startup and selected-route regression filters. The focused startup server and selected RPC runs passed in job-unit-pkg-508f7018.log. The process and IPC packages passed in job-unit-pkg-09fd5fbe.log.

### Closure
- [x] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [x] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec + journal rows
- [ ] **Commit B:** `remove plan/release/validation/spec-exabgp-compat-allowance-checks-every-frame.md` only
---

## Implementation Summary

### What Was Implemented

The historical mock checks each wire declaration on its session and sequence group through completion. Only the migration stage can produce a permitted diagnostic refusal. The final BGP destination writer retains an identical ordinary selected origin and records the current revision. It still writes a changed advertisement, withdrawal or explicit refresh. The plugin server confirms a scoped helper’s current permissions on its own connection before starting it.

### Bugs Found/Fixed

The runner could return SKIP on an earlier divergence and hide corruption later in the fixture. The selected writer could transmit the same local advertisement twice. A permitted helper could lose its first VPN or teardown command while the graph and the helper saw different versions of its scope. The late-frame, recording-connection and both-neighbor controls below exercise those three failures.

### Documentation Updates

The testing and functional-test guides describe fixture declarations and observation endings. The writer, RIB, process protocol and SDK pages describe the retained receipt and refresh. The bridge and plugin transport pages describe startup scope. The release note covers both operator-visible changes. The owned journal row records the two failed final-frame mutations.

### Deviations from Plan

Thomas included the duplicate writer and startup repairs in this spec. For the original finite helper Thomas chose to stop when the first route was added back, after the outstanding End-of-RIB and second flow have arrived. The permanent companion proves the independent silence condition. The startup regressions live in three focused server test files. The two ordinary selected-origin tests have their own RFC-named file. The shared writer fixture remains in the original test file.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|-----------------------|----------------|--------|
| approach | Waiting for command acknowledgements was considered as an explanation for duplicate FlowSpec output. | A separately acknowledged ordinary repeat still wrote the same final bytes. | Recording-connection regressions failed in IPv4 unicast and FlowSpec. | Compare the final advertisement in the writer and exercise both the original and acknowledged helpers. |
| approach | The historical batch encountered a disk-backed startup timeout after 66 paired repetitions. | All twelve instances in the following wave stopped before BGP establishment during certificate store initialization. | Per-instance directory state and startup logs. | Run all 80 pairs again with a distinct tmpfs directory per case and the functional test memory store. |

## Implementation Audit

### Requirements from Task

| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Compare the whole allowed historical exchange | Done | internal/le/interoplab/bgp/exabgp_server.go, matchExaBGPFrames | AC-1 to AC-4 and AC-8 |
| Retain equal selected output, including the newest revision, and refresh explicitly | Done | internal/component/bgp/reactor/session_ownership.go, adjOutWrite.allow | AC-5 to AC-9 |
| Deliver the first permitted helper command with the current scope | Done | internal/component/plugin/server/participant_filter_delivery.go, admitParticipantFilter | AC-10 |

### Acceptance Criteria

| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | bindWireAllowances / matchExaBGPFrames | The original 16 and 17 raw steps remained intact. Each release fixture completed 80 native Ze runs. |
| AC-2 | Done | TestExaBGPAllowanceChecksLaterFrame | Changing the final End-of-RIB octet from 85 to 84 made both canonical fixture variants fail with their final frame owed. |
| AC-3 | Done | TestJudgeExaBGPAllowed / TestExaBGPAllowanceCaptureContinuesAfterStale | The CLI rejects a passing fixture with an obsolete allowance. A diagnostic embedded in a wire error is refused by TestExaBGPAllowedDiagnosticCannotExcuseLaterWireFailure. |
| AC-4 | Done | judgeExaBGPAllowed / serveExaBGPConnection | Final 4.2 population 12/12. Final 5.0 population 24/25 in the batch and api-mvpn passed in isolation after its mock listener timed out. |
| AC-5 | Done | adjOutWrite.allow / TestSelectedOriginDuplicateIPv4Unicast and TestSelectedOriginDuplicateIPv4FlowSpec | Both accepted replacements keep the newer revision, receive a positive retained outcome, and leave peer bytes and wire statistics unchanged. |
| AC-6 | Done | TestSelectedOriginDuplicateFinalPolicySlots / TestSelectedOriginDuplicateRequiresSameOwnerAndSession | Changed ORIGIN and FlowSpec action reach the peer. Replacement session, policy, ADD-PATH paths, stale write, withdrawal and reannouncement are independent controls. |
| AC-7 | Done | TestSelectedOriginRefreshWithoutEnhancedCapability / TestSelectedOriginRefreshWithEnhancedCapability | With basic refresh the peer receives one UPDATE and no enhanced marker. With both capabilities the same route is bracketed by the negotiated markers. RIB, schema, RPC and both transport suites exercise retained outcome 5. |
| AC-8 | Done | TestExaBGPAllowanceOrderedPrefix / exabgp-api-flow-acknowledged.ci | ExaBGP 4.2.25 passed the seven release steps. The original Ze helper completed 80/80 through first restoration. The separate helper completed 80/80 through seven acknowledgements plus 60 seconds alive and quiet. The relay made all four historical mutations fail. |
| AC-9 | Done | runRefreshOrigins / checkRouteRefreshFRR | FRR 10.7.1 wire history shows capabilities 2 and 70 on both OPENs, initial EOR, one target announcement before soft clear, one replay between BoRR and EoRR, no target withdrawal, and an Established session holding three routes. |
| AC-10 | Done | configureParticipantFilter / settleParticipantFilter / admitParticipantFilter / Process.WithParticipantFilter | Both original helpers completed 80/80 with the repaired DUT. The separate two-peer VPN case completed 80/80 and passed canonically. Granting both peers fails on the first forbidden VPN route. Server tests cover delayed publications, late physical replies, replacement, revocation, optional callbacks, recovery and reentry. |

### Tests from TDD Plan

| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Excused first frame and changed later frame, stale and invalid declarations, window and migration | Done | exabgp_allowance_test.go and cmd_exabgp_old_test.go | Mock and verdict tests passed in job-unit-pkg-b4f0f1e9.log. |
| Ordinary selected origin and explicit refresh over a recording connection | Done | rfc4271_selected_origin_duplicate_test.go and selected_origin_duplicate{,_scope}_test.go | Separate first/second admission, final attributes and peer output, ordinary and enhanced refresh. |
| Historical ordered prefix | Done | TestExaBGPAllowanceOrderedPrefix | All 12 preceding orders admitted. Missing or early restoration, stray update, duplicate, missing EOR or B fail. |
| Current scope at startup and stale graph cannot overwrite a newer admission | Done | participant_filter_{startup,admission,recovery}_test.go | Concrete test names include TestParticipantFilterAtPostStartup and TestParticipantFilterIgnoresObsoletePublication. |
| Deciding RIB and plugin RPC | Done | rib_selected_lifecycle_test.go, rib_ordinary_refresh_test.go, selected_test.go, selected_sizes_test.go, sdk_selected_test.go | Valid receipt, stale/invalid receipt, replay, removal, size and transport controls. |
| Conf-flow for both releases | Done | old-4.2/conf-flow.ci and old-5.0/conf-flow.ci | Final raw step damaged separately, both native comparisons rejected it. |
| FRR interoperability | Done | test/interop/scenarios/bgp-route-refresh-frr | The wire check passed. Docker cleanup timed out afterwards. The run left no container or network. |
| Original release and original Ze helper, acknowledged helper and plugin refresh | Done | old-4.2/api-flow.ci, exabgp-api-flow-acknowledged.ci, plugin-refresh.ci | Original release and Ze run plus independent full silence window and refresh test. |
| Original VPN helper and second peer | Done | old-4.2/api-attributes-vpn.ci and exabgp-api-attributes-vpn-scoped.ci | Permitted and denied neighbors independently observed. |

### Files from Plan

| File | Status | Notes |
|------|--------|-------|
| `internal/le/interoplab/bgp/check_delayopen.go`, `prepare_gobgp_reload.go` and `check_gobgp_reload_wire.go` | Present | Shared constants preserve the existing capture argument and interrupt signal. |
| `docs/contributing/spec-workflow.md` | Present | Existing design-approval guidance for pre-directory specs. |
| `internal/le/interoplab/bgp/exabgp_case.go` | Present | Implemented fixture declarations and complete per-session comparison. |
| `internal/le/interoplab/bgp/exabgp_frame_equal.go` | Present | Implemented fixture declarations and complete per-session comparison. |
| `internal/le/interoplab/bgp/exabgp_old.go` | Present | Implemented fixture declarations and complete per-session comparison. |
| `internal/le/interoplab/bgp/exabgp_server.go` | Present | Implemented fixture declarations and complete per-session comparison. |
| `internal/test/cli/cmd_exabgp_old.go` | Present | Parse and validate the case, select the DUT, and require the final result. |
| `internal/test/cli/cmd_exabgp.go` | Present | Parse and validate the case, select the DUT, and require the final result. |
| `internal/test/cli/cmd_exabgp_old_test.go` | Present | Parse and validate the case, select the DUT, and require the final result. |
| `internal/test/cli/cmd_exabgp_test.go` | Present | Parse and validate the case, select the DUT, and require the final result. |
| `test/exabgp-compat/old-4.2/` | Present | Reviewed wire declarations beside unchanged release recordings. |
| `test/exabgp-compat/old-5.0/` | Present | Reviewed wire declarations beside unchanged release recordings. |
| `internal/component/bgp/reactor/session_ownership.go` | Present | Admit ordinary or refresh work at the final classic/MP writer, retain current slots and account for actual writes. |
| `internal/component/bgp/reactor/session_ownership_walk.go` | Present | Admit ordinary or refresh work at the final classic/MP writer, retain current slots and account for actual writes. |
| `internal/component/bgp/reactor/reactor_api_selected.go` | Present | Admit ordinary or refresh work at the final classic/MP writer, retain current slots and account for actual writes. |
| `internal/component/bgp/reactor/selected_flush.go` | Present | Admit ordinary or refresh work at the final classic/MP writer, retain current slots and account for actual writes. |
| `internal/component/bgp/reactor/selected_write.go` | Present | Admit ordinary or refresh work at the final classic/MP writer, retain current slots and account for actual writes. |
| `internal/component/bgp/plugins/rib/rib_selected_dispatch.go` | Present | Request intent, size budget and installed-output acknowledgement. |
| `internal/component/bgp/plugins/rib/rib_selected_refresh.go` | Present | Request intent, size budget and installed-output acknowledgement. |
| `internal/component/bgp/plugins/rib/rib_selected_batch.go` | Present | Request intent, size budget and installed-output acknowledgement. |
| `pkg/plugin/rpc/selected.go` | Present | The selected request and positive retained outcome, validation and public schema. |
| `internal/core/ipc/yang/ze-plugin-engine.yang` | Present | The selected request and positive retained outcome, validation and public schema. |
| `internal/component/bgp/plugins/rib/rib_selected_lifecycle_test.go` | Present | Positive retained receipt, subsequent refresh and removal. |
| `internal/component/bgp/plugins/rib/rib_ordinary_refresh_test.go` | Present | Positive retained receipt, subsequent refresh and removal. |
| `pkg/plugin/rpc/selected_test.go` | Present | Valid/invalid outcomes, encoded budgets and both public transports. |
| `pkg/plugin/rpc/selected_sizes_test.go` | Present | Valid/invalid outcomes, encoded budgets and both public transports. |
| `pkg/plugin/sdk/sdk_selected_test.go` | Present | Valid/invalid outcomes, encoded budgets and both public transports. |
| `internal/le/interoplab/bgp/helper.go` | Present | The existing FRR refresh scenario’s stimulus and checker. |
| `internal/le/interoplab/bgp/checkers.go` | Present | The existing FRR refresh scenario’s stimulus and checker. |
| `internal/le/interoplab/bgp/speaker_test.go` | Present | The existing FRR refresh scenario’s stimulus and checker. |
| `internal/le/interoplab/bgp/check_packet_capture.go` | Present | Keep the shared completeness check and identify the active scenario when it reports a capture error. |
| `test/interop/scenarios/bgp-route-refresh-frr/ze.conf` | Present | Bind the test origin and ordinary deciding RIB for the FRR session and explicitly enable the route-refresh capability on peer1. |
| `docs/architecture/testing/interop.md` | Present | Allowance grammar, verdict, measured historical behavior and FRR wire proof. |
| `docs/functional-tests.md` | Present | Allowance grammar, verdict, measured historical behavior and FRR wire proof. |
| `docs/architecture/update-building.md` | Present | Final writer, deciding RIB, public selected-operation contract and SDK. |
| `docs/architecture/plugin/rib-storage-design.md` | Present | Final writer, deciding RIB, public selected-operation contract and SDK. |
| `docs/architecture/api/process-protocol.md` | Present | Final writer, deciding RIB, public selected-operation contract and SDK. |
| `docs/plugin-development/protocol.md` | Present | Final writer, deciding RIB, public selected-operation contract and SDK. |
| `internal/component/plugin/server/delivery_graph.go` | Present | Confirmed initial and live filter application on the captured connection, independent post-startup admission and startup regressions. |
| `internal/component/plugin/server/startup.go` | Present | Confirmed initial and live filter application on the captured connection, independent post-startup admission and startup regressions. |
| `internal/component/plugin/server/poststartup.go` | Present | Confirmed initial and live filter application on the captured connection, independent post-startup admission and startup regressions. |
| `internal/component/plugin/server/server.go` | Present | Confirmed initial and live filter application on the captured connection, independent post-startup admission and startup regressions. |
| `internal/component/plugin/server/participant_filter_test.go` | Present | Confirmed initial and live filter application on the captured connection, independent post-startup admission and startup regressions. |
| `internal/component/plugin/ipc/rpc.go` | Present | Existing socket and direct transport carrying the participant filter. |
| `pkg/plugin/sdk/sdk_dispatch.go` | Present | Existing SDK receiver for configure and filter updates. |
| `internal/plugins/exabgp/main_sdk.go` | Present | Existing bridge callback that uses the current filter for a helper command. |
| `test/plugin/exabgp-api-flow-acknowledged.ci` | Present | Permanent Ze-only companion to the unchanged 4.2 helper. |
| `internal/le/interoplab/bgp/exabgp_allowance.go` | Present | Delivered by the earlier harness phases. |
| `internal/le/interoplab/bgp/exabgp_omission.go` | Present | Delivered by the earlier harness phases. |
| `internal/le/interoplab/bgp/exabgp_allowance_test.go` | Present | Delivered by the earlier harness phases. |
| `internal/component/bgp/reactor/selected_origin_duplicate_test.go` | Present | The selected origin's real socket regression in IPv4 unicast and IPv4 FlowSpec. |
| `internal/le/interoplab/bgp/check_route_refresh.go` | Present | Scoped checks on the full-duplex Ze–FRR trace from Ze’s `eth0`, including unchanged-table, duplicate-before-refresh and empty-bracket negative controls. |
| `internal/le/interoplab/bgp/check_route_refresh_test.go` | Present | Scoped checks on the full-duplex Ze–FRR trace from Ze’s `eth0`, including unchanged-table, duplicate-before-refresh and empty-bracket negative controls. |

### Audit Summary

Three task requirements, ten acceptance criteria and nine groups of planned tests map to the named producers and controls above. The comparison and startup changes preserve the original historical configuration, scripts and release directives. Implementation files introduced to separate tests and transport admission are listed below.

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| A late defect in an allowed fixture fails | Native fixtures with deliberately altered wire input | The last End-of-RIB byte changed independently in both conf-flow cases. Both failed with one frame outstanding. Restoring the byte completed the 16- and 17-step fixtures. |
| Suppress the ordinary duplicate and still answer refresh | FRR packet capture and socket recordings | bgp-route-refresh-frr-4GSATQ4SXC42O5Z7ZCCU4DBHCP.jsonl records one ordinary target and exactly one target after FRR’s refresh, inside the negotiated markers. |
| Keep the first permitted VPN command and enforce the denied neighbor | Original helper, two BGP connections and inverse permission control | The original VPN helper passed 80 times independently of the two-peer case. Granting the second peer made the scoped case fail when that peer received its first forbidden prefix. |

The scratch evidence lives under tmp/session/2026-11-27-223303/scratch. The original population, wire mutations, second-peer control, delayed scope acknowledgements and FRR trace are respectively in job-ac10-all-37-historical-61c1a690.log with job-ac10-resumed-canonical-50-4fa3625c.log and job-ac10-final-api-mvpn-35a42761.log, job-flow-historical-mutation-controls-8269e48e.log, job-vpn-scope-and-grant-control-abcc6da1.log, job-unit-pkg-508f7018.log, and interop-recordings/bgp/bgp-route-refresh-frr-4GSATQ4SXC42O5Z7ZCCU4DBHCP.jsonl.

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| No acceptance criterion was transferred. | All three goals have native evidence. | This spec. |

The current local-origin selection and the FRR trace establish AC-7 and AC-9. The separate legacy refresh path still lacks proof for a non-idempotent export policy. The pre-policy route material required to replay that path is tracked by `plan/release/fixes/spec-bgp-refresh-reapplies-export-policy.md`.

The four new RFC4271-9.2-1 records exercise the two local ordinary-advertisement tests, with a distinct producer mutation for retaining an equal route and for sending a changed one. For the same peer and path the first mutation forced a fresh revision to transmit again. The second mutation ignored changed attributes while the NLRI stayed equal.

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | tmp/review/exabgp-compat-allowance-checks-every-frame-fa2c3a81-8a07-4c39-9832-7480e28ed4a1.md |
| `./le spec review check` | CLEAN. The native check matched 118 code files in the shared checkout. Six other code paths held concurrent uncommitted edits. An independent comparison against the tree of dd36c69ab9 verified all 124 code blobs and modes plus all four RFC evidence files in the native artifact. The closure commit checks the committed-tree population again. |
| Rounds | 3. The second pass covered de4161ca5a, 894e7cd0df and 9bd986f22e. The final pass reviewed the shared tcpdump stop command at dd36c69ab9 and its three consumers. |
| Reviewer lenses used | Final wire and verdict, existing receiver and RIB acknowledgement, current connection/scope, historical wire coverage, documentation and RFC traceability. |

### Findings fixed

| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | ISSUE | The local selected-origin regressions did not identify RFC4271-9.2-1, and the final writer needed the normative source reference. | selected-origin recording tests and adjOutWrite.allow | de4161ca5a records all four observations. The native discrimination command returned empty stale and unproven sets. |
| 2 | ISSUE | The three older audit verdicts included functions this work changed. | RFC2918-4-3 and RFC7911-2-1/2 | 894e7cd0df records the independent reviews. Both ADD-PATH verdicts remain enforced. RFC2918-4-3 is weak because legacy refresh lacks the non-idempotent export-policy proof described above. |
| 3 | ISSUE | The lab checker asserted the decoded NLRI type before accessing the prefix. Scoped lint also identified a copied participant struct and repeated capture arguments. | refreshTargets, missingParticipantScope, capture consumers and the startup fixture | 9bd986f22e validates the NLRI type. dd36c69ab9 shares the four tcpdump stop arguments across FRR, GoBGP and DelayOpen. The server regressions passed in 7.518 s. The final five capture tests passed in 3.176 s (ac10-capture-command-unit.log). The BGP lint report attributed none of its 98 findings to lines changed by this spec. |

## Pre-Commit Verification

### Files Exist (ls)

| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/bgp/reactor/selected_origin_duplicate_scope_test.go` | Yes | `ls -- internal/component/bgp/reactor/selected_origin_duplicate_scope_test.go` |
| `internal/component/bgp/reactor/selected_origin_duplicate_test.go` | Yes | `ls -- internal/component/bgp/reactor/selected_origin_duplicate_test.go` |
| `internal/component/plugin/process/participant_filter.go` | Yes | `ls -- internal/component/plugin/process/participant_filter.go` |
| `internal/component/plugin/server/participant_filter_admission_test.go` | Yes | `ls -- internal/component/plugin/server/participant_filter_admission_test.go` |
| `internal/component/plugin/server/participant_filter_delivery.go` | Yes | `ls -- internal/component/plugin/server/participant_filter_delivery.go` |
| `internal/component/plugin/server/participant_filter_recovery_test.go` | Yes | `ls -- internal/component/plugin/server/participant_filter_recovery_test.go` |
| `internal/component/plugin/server/participant_filter_startup_test.go` | Yes | `ls -- internal/component/plugin/server/participant_filter_startup_test.go` |
| `internal/core/ipc/yang/selected_routes_schema_test.go` | Yes | `ls -- internal/core/ipc/yang/selected_routes_schema_test.go` |
| `internal/le/interoplab/bgp/check_route_refresh.go` | Yes | `ls -- internal/le/interoplab/bgp/check_route_refresh.go` |
| `internal/le/interoplab/bgp/check_route_refresh_test.go` | Yes | `ls -- internal/le/interoplab/bgp/check_route_refresh_test.go` |
| `internal/le/interoplab/bgp/exabgp_allowance.go` | Yes | `ls -- internal/le/interoplab/bgp/exabgp_allowance.go` |
| `internal/le/interoplab/bgp/exabgp_allowance_test.go` | Yes | `ls -- internal/le/interoplab/bgp/exabgp_allowance_test.go` |
| `internal/le/interoplab/bgp/exabgp_omission.go` | Yes | `ls -- internal/le/interoplab/bgp/exabgp_omission.go` |
| `internal/le/interoplab/bgp/register_route_refresh.go` | Yes | `ls -- internal/le/interoplab/bgp/register_route_refresh.go` |
| `test/plugin/exabgp-api-attributes-vpn-scoped.ci` | Yes | `ls -- test/plugin/exabgp-api-attributes-vpn-scoped.ci` |
| `test/plugin/exabgp-api-flow-acknowledged.ci` | Yes | `ls -- test/plugin/exabgp-api-flow-acknowledged.ci` |
| `internal/component/bgp/reactor/rfc4271_selected_origin_duplicate_test.go` | Yes | `ls -- internal/component/bgp/reactor/rfc4271_selected_origin_duplicate_test.go` |
| `website/changes/fragments/exabgp-compat-allowance-checks-every-frame.md` | Yes | `ls -- website/changes/fragments/exabgp-compat-allowance-checks-every-frame.md` |
| `test/plugin/plugin-refresh.ci` | Yes | `ls -- test/plugin/plugin-refresh.ci` |
| `test/exabgp-compat/old-4.2/api-attributes-vpn.ci` | Yes | `ls -- test/exabgp-compat/old-4.2/api-attributes-vpn.ci` |
| `test/exabgp-compat/old-4.2/api-flow.ci` | Yes | `ls -- test/exabgp-compat/old-4.2/api-flow.ci` |
| `test/exabgp-compat/old-4.2/api-teardown.ci` | Yes | `ls -- test/exabgp-compat/old-4.2/api-teardown.ci` |
| `test/exabgp-compat/old-4.2/conf-flow.ci` | Yes | `ls -- test/exabgp-compat/old-4.2/conf-flow.ci` |
| `test/exabgp-compat/old-5.0/conf-flow.ci` | Yes | `ls -- test/exabgp-compat/old-5.0/conf-flow.ci` |
| `rfc/discrimination/rfc4271/RFC4271-9.2-1.json` | Yes | The native record contains two positive and two negative test discriminations. |

### AC Verified (grep/test)

| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Every original conf-flow step stays in the comparison. | bindWireAllowances / matchExaBGPFrames. The original 16 and 17 raw steps remained intact. Each release fixture completed 80 native Ze runs. |
| AC-2 | Reject an unexcused late frame. | TestExaBGPAllowanceChecksLaterFrame. Changing the final End-of-RIB octet from 85 to 84 made both canonical fixture variants fail with their final frame owed. |
| AC-3 | Require the declared difference to occur. | TestJudgeExaBGPAllowed / TestExaBGPAllowanceCaptureContinuesAfterStale. The CLI rejects a passing fixture with an obsolete allowance. A diagnostic embedded in a wire error is refused by TestExaBGPAllowedDiagnosticCannotExcuseLaterWireFailure. |
| AC-4 | Check all allowed cases. | judgeExaBGPAllowed / serveExaBGPConnection. Final 4.2 population 12/12. Final 5.0 population 24/25 in the batch and api-mvpn passed in isolation after its mock listener timed out. |
| AC-5 | Retain the same selected local route on the current destination. | adjOutWrite.allow / TestSelectedOriginDuplicateIPv4Unicast and TestSelectedOriginDuplicateIPv4FlowSpec. Both accepted replacements keep the newer revision, receive a positive retained outcome, and leave peer bytes and wire statistics unchanged. |
| AC-6 | Scope retention to the current final advertisement and owner. | TestSelectedOriginDuplicateFinalPolicySlots / TestSelectedOriginDuplicateRequiresSameOwnerAndSession. Changed ORIGIN and FlowSpec action reach the peer. Replacement session, policy, ADD-PATH paths, stale write, withdrawal and reannouncement are independent controls. |
| AC-7 | Replay on explicit refresh. | TestSelectedOriginRefreshWithoutEnhancedCapability / TestSelectedOriginRefreshWithEnhancedCapability. With basic refresh the peer receives one UPDATE and no enhanced marker. With both capabilities the same route is bracketed by the negotiated markers. RIB, schema, RPC and both transport suites exercise retained outcome 5. |
| AC-8 | Compare the authentic historical burst and the acknowledged helper. | TestExaBGPAllowanceOrderedPrefix / exabgp-api-flow-acknowledged.ci. ExaBGP 4.2.25 passed the seven release steps. The original Ze helper completed 80/80 through first restoration. The separate helper completed 80/80 through seven acknowledgements plus 60 seconds alive and quiet. The relay made all four historical mutations fail. |
| AC-9 | Prove ordinary retention and explicit replay on an independent BGP peer. | runRefreshOrigins / checkRouteRefreshFRR. FRR 10.7.1 wire history shows capabilities 2 and 70 on both OPENs, initial EOR, one target announcement before soft clear, one replay between BoRR and EoRR, no target withdrawal, and an Established session holding three routes. |
| AC-10 | Start a helper with its live scope and fence replacement connections. | configureParticipantFilter / settleParticipantFilter / admitParticipantFilter / Process.WithParticipantFilter. Both original helpers completed 80/80 with the repaired DUT. The separate two-peer VPN case completed 80/80 and passed canonically. Granting both peers fails on the first forbidden VPN route. Server tests cover delayed publications, late physical replies, replacement, revocation, optional callbacks, recovery and reentry. |

### Wiring Verified (end-to-end)

| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Historical CLI to mock and release fixture | test/exabgp-compat/old-4.2/conf-flow.ci and old-5.0/conf-flow.ci | Runner selects Ze or release. Both canonical cases enforce their final End-of-RIB. All 37 allowed cases reached their expected verdict on the final DUT. |
| Helper and selecting RIB to peer socket | test/plugin/exabgp-api-flow-acknowledged.ci and test/plugin/plugin-refresh.ci | Both functional cases passed. FRR independently issued the refresh and received the replay in its enhanced-refresh interval. |
| Startup graph to permitted and denied peer | test/plugin/exabgp-api-attributes-vpn-scoped.ci | The allowed side receives the two VPN routes. The denied side receives its control route. A grant-both mutation fails on the forbidden route. |

### Assumptions Resolved

| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Exact per-session and group occurrence declarations represent all 37 allowed historical cases. The late and missing-frame controls reject incorrect declarations. |
| A-2 | confirmed | The original 4.2 finite helper legitimately restarts. The separately acknowledged helper stays alive through the full 60-second silence window. Both 80-run campaigns passed. |

### Documentation Verified

| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Wire declarations and historical test completion | bindWireAllowances, matchExaBGPFrames, observeWireOmissions and judgeExaBGPAllowed | docs/architecture/testing/interop.md and docs/functional-tests.md describe both comparison modes, the observed historical prefix and the full-window companion. |
| Selected writer and RIB contract | adjOutWrite.allow, selected RPC validation and RIB dispatch/refresh | docs/architecture/update-building.md, docs/architecture/plugin/rib-storage-design.md, docs/architecture/api/process-protocol.md and docs/plugin-development/protocol.md cover retained output and explicit replay. |
| Startup projections and callbacks | configureParticipantFilter, admitParticipantFilter and Process.WithParticipantFilter | docs/architecture/api/architecture.md, docs/architecture/exabgp-bridge.md and ai/digests/plugin-transport.md document the connection/scope rule. |
| Code and fixture checks | The CLI smoke tests and all historical populations passed as described above. | The repository scan reports existing unrelated exported-symbol and integer-parsing findings. The weakened-test scan reports 15 changes outside this spec. Their complete outputs are in close4-repo.log and close4-weakened.log. |
| Documentation checks | ./le doc check all | Digest anchors resolve. The check fails on shared documentation, including generated wiki and website command catalogs that disagree with current command registration. See close4-docs.log. |

The review traced untrusted frames through `readBGPWireMessage`, which validates the complete header before accepting a body. A partial message or disconnected peer during the required observation period fails the comparison. The local writer checks destination, owner, revision, attributes and NLRI before retaining a slot. The startup path holds its receipt on the specific process connection, releases the process lock before invoking the endpoint and rechecks the current projection before admission. The two-peer denial control and the replacement-connection tests exercise those permission boundaries.
