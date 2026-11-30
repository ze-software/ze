# Spec: exabgp-compat-allowance-checks-every-frame

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P2 |
| Subsystem | bgp |
| Release reason | ExaBGP compatibility evidence: an allowed `exabgp-compat` case reports SKIP after checking only the frames up to its first divergence, so a regression in any later frame of the same case reads as the allowed difference |
| RFC gaps | - |
| Depends | - |
| Phase | 5/6, approved selected local BGP repair |
| Handoff | - |
| Updated | 2026-11-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Goal: an allowed `exabgp-compat` case still checks every frame after the
allowed divergence.

On 2026-11-30 Thomas directed: “Extend #4 to include the BGP repair.”
The 4.2 `api-flow` case exposed a repeated selected local advertisement on
an established connection. Fix ordinary re-announcement in the shared BGP
destination writer. The selected route must stay installed at its newest
revision when its final advertisement is identical. An explicit refresh
must still transmit it. The historical burst, its release recording and the
whole-script comparison are separate evidence required for closure.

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
| Script batches and lifetime | `docs/architecture/exabgp-bridge.md`, “One write is one batch, and a batch nets before it reaches the wire” and “Script exit, respawn, and route ownership” | A pipe read can combine complete commands. Exit policy independently controls the participant's routes. | Check the historical burst and the individually acknowledged sequence independently. Neither netting nor a helper restart diagnoses final-writer equality. Preserve both contracts and investigate each remaining failure on its own evidence. |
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
| `docs/architecture/testing/interop.md` | What It Tests | Mock and case reader | "A Ze wire allowance can also discharge its declared step with an exact substitute or an observed omission." | agrees | The first four phases implemented this change. The BGP repair retains its observation window and signal barrier. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | The 4.2 fixture uses local sockets. The distinct FRR scenario uses its own declared Docker capabilities and does not introduce host requirements for unrelated cases. |
| `docs/architecture/testing/ci-format.md` | An unparseable test file fails; it never hides or vanishes | CLI case reader | "Unparseable outranks skipped." | agrees | A malformed or ambiguous allowance fails fixture discovery before the runner can mark the case SKIP. |
| `docs/architecture/testing/runner-architecture.md` | Layers | CLI runner | "Every functional suite moves through the same five stages" | agrees | Discovery and execution stay in the native runner and the final per-case verdict reaches its reporting stage. |
| `docs/functional-tests.md` | How an ExaBGP Compatibility Case Passes | Mock completion | "requires that exact final line and a successful mock exit" | agrees | An incomplete run, unexpected output or process failure cannot discharge a wire allowance. |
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
| `docs/architecture/testing/interop.md` | Facts | AC-9 capture in the Ze container | "The Ze BGP lab image installs tcpdump and GNU coreutils. The native capture helper runs tcpdump on eth0 under GNU timeout and checks its listening marker in the Ze container." | agrees | Start the existing capture on Ze’s interface and verify completion before using the two directions of the trace as evidence. |
| `docs/architecture/testing/interop.md` | Facts | Pinned release control | "In one ExaBGP 4.2.25 release run, the original api-flow helper executed three times before its seven-frame fixture passed. A separate extended observation counted six helper executions and fourteen frames before EOF." | agrees | First process exit cannot delimit this historical exchange. Keep the independent release result and the complete Ze omission window. |
| `docs/architecture/update-building.md` | Local Duplicate Evidence in the Shared Adj-RIB-Out | Final writer | "An authorized withdrawal, and an admitted batch carrying `NLRIBatch.Replay`" | agrees | Preserve the two documented exceptions to local duplicate suppression. An explicit selected refresh must also reach the wire. |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | Compare the actual negotiated output after policy. The Simpson configuration and encoding are unchanged. |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row" | agrees | Direct rebuilds and cursor replay retain their existing owner and revision rules. A new ordinary selection advances the selected revision independently of the last sent receipt. |
| `docs/architecture/api/process-protocol.md` | Current selection validation | Selected request and receipt | "Numeric outcomes are `1` written, `2` suppressed, `3` absent, or `4` stale revision." | departs | Add outcome 5 for already installed final output. Outcomes 1–4 retain their meanings; refresh becomes an explicit request property. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | The existing authenticated method keeps its grant and typed payload. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No wire write means no new sent event was produced. Actual sends still publish normally. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads" | agrees | The operation retains its current dispatcher and dependencies. |
| `docs/plugin-development/protocol.md` | Selected output receipts | SDK users | "Outcomes are written, suppressed, absent or stale revision" | departs | Document the fifth final outcome, default ordinary requests and explicit refresh for both transports. |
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
| `docs/architecture/api/ipc_protocol.md` | Plugin Startup Protocol | BGP writer or selected operation | "All plugins must complete each stage before any proceed to next." | agrees | The existing authenticated selected RPC runs after normal startup. |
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
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts." | agrees | The selected-output change runs only at route execution. Startup decisions are unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start" | agrees | The superseding rule still governs services that fail startup. |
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

Within a group frames can arrive in any order. A replacement discharges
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
that last item lies outside the completed script. A final group declaring an
omission instead owes its silence observation through the deadline or
expected close described above, even after its final positive item has
matched. An unexpected frame in this interval fails. Test both boundaries
over a controlled connection, including a duplicate before the last item and
the return of an omitted item after the last positive match.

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
| A-1 | The group and session identities in the fixtures are sufficient to name every intended difference | The native case reader keeps each step in its session and sequence group | An unrepresentable difference would need its own contract before the fixture can be converted | Run every allowed historical case, with a late change and missing-frame controls in both conf-flow cases | unvalidated |
| A-2 | Removing the proven duplicate may reveal a distinct burst-netting or finite-helper lifetime difference | The original writes seven commands without waiting. The diagnostic helper waits for separate acknowledgements and stays alive. | AC-4 remains open even with a correct writer. | Run both scripts after the repair; trace actual reads, acknowledgements, exit/respawn and frames against the pinned release. | Unresolved |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Other allowed cases carry later differences nobody saw | cases that were SKIP go red | Each is a real difference: document it and name it in its allowance, judged by `ze-test-judge` |
| R-2 | An equal slot is classified as retired or reaped as an earlier writer attempt | Next refresh/withdraw misses it, or a spurious withdrawal follows the duplicate | Assert installed revision, attempt, owner and acknowledgement across the socket and RIB worker. |
| R-3 | Suppression masks a changed route or refresh | One path or direction passes while nothing useful reaches the peer | Check a changed FlowSpec action and unicast attribute, a real withdrawal/reannouncement, same bytes to a different destination, and ordinary and enhanced refresh. |
| R-4 | A successful writer regression is mistaken for a complete 4.2 fixture proof | The strict mock still reports an outstanding step, an extra after helper exit, or a truncated observation | Preserve the finite stimulus, compare with 4.2, and keep AC-4 open until the full observation passes. |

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
| AC-8 | Run the authentic finite 4.2 `api-flow` burst, its pinned release control and the separate diagnostic that waits for End-of-RIB and acknowledges each command. | After the repair the controlled Ze run emits the two distinct first announcements, the real later withdrawal and reannouncement, with no ordinary duplicates for commands four or five. For the historical case, preserve all seven original raw expectations, input and complete observation. A new unexplained frame while any obligation remains is FAIL. AC-4 requires the authentic historical case to complete with independently reviewed differences; the diagnostic cannot stand in for it. |
| AC-9 | In the existing `bgp-route-refresh-frr` lab, an authenticated Ze local origin on the ordinary deciding RIB is accepted twice with identical output, then FRR issues a real inbound soft clear for this neighbor/family. | The joined capture on Ze’s `eth0` contains one Ze-to-FRR announcement of the target before the FRR-to-Ze ROUTE-REFRESH, a Ze-to-FRR readvertisement after that request, and no withdrawal of the target. Set `session { capability { route-refresh enable; } }` on Ze’s peer1. Both captured OPENs must show basic and enhanced refresh advertised and received (codes 2 and 70); require Ze’s initial IPv4-unicast End-of-RIB before the request. Ze must send an IPv4-unicast BoRR, the replayed UPDATE and an IPv4-unicast EoRR in that order after FRR’s normal request. Missing negotiation or a missing marker fails this scenario; AC-7 separately covers ordinary refresh without enhanced markers. FRR remains established and retains the target and the two legitimate sibling prefixes. The OPEN negotiation and marker checks use the `bgp_open_capability` and `bgp_route_refresh_receive` facts in [UPDATE building](../../../docs/architecture/update-building.md#facts). An ordinary duplicate, no request, or an empty refresh interval fails even if FRR’s final route table looks right. |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| a test driving an excused first frame and a mutated later frame | `internal/le/interoplab/bgp/exabgp_server_test.go` | AC-2 | |
| Early-group, malformed-declaration, stale-declaration, wire completion and migration-error cases | Mock and native runner unit tests | An early later-group frame fails immediately, a malformed declaration fails discovery, and SKIP requires the completed mock or its declared migration refusal. A zero-exit process printing a line containing the word successful among other words fails. | |
| Ordinary selected origin on an Established recording Session | `internal/component/bgp/reactor/selected_origin_duplicate_test.go`, sharing the existing selected-origin writer fixture | First write, repeat with a new receipt and revision, changed final content, explicit refresh, absence and reannouncement. Check physical bodies, outgoing slot and attempt, peer statistics and sent-event counts. Exercise classic IPv4 and MP FlowSpec plus ADD-PATH identity and replacement Session. | Red observed in both families |
| `TestSelectedOriginRefreshWithoutEnhancedCapability` | `internal/component/bgp/reactor/selected_origin_duplicate_test.go` | AC-7. Negotiate IPv4 unicast with a recording peer whose OPEN advertises code 2 and omits code 70. After an identical ordinary reissue has settled, send the peer’s normal IPv4-unicast ROUTE-REFRESH. Drive `SelectRefresh` Begin, the refresh-marked `SelectRoutes` through the selected writer, and `SelectRefresh` End. Expect `rpc.SelectedRefreshNotNegotiated` (outcome 2) on both marker calls and a written receipt on the route. Decode exactly one new target UPDATE and zero BoRR or EoRR frames on the peer connection. | Owed |
| Deciding RIB and plugin RPC | RIB dispatch/refresh, RPC DTOs, SDK and server transport tests | Retained receipt settles a current possible path in the deciding RIB, so future removal and refresh stay owed. The refresh mark survives both transports. Cover request/response size bounds, unknown receipt and misuse on an absence. | Owed |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `conf-flow` | `test/exabgp-compat/old-4.2/`, `old-5.0/` | AC-1, AC-2 | |
| `INTEROP_SCENARIO=bgp-route-refresh-frr ./le test integration interop` | Existing FRR scenario, `announcementPlan`, `checkers.go` and its two lab configs | Today the helper sends three prefixes once and the checker polls the same three routes twice. Extend it: activate the bounded tcpdump on Ze’s `eth0` before the session handshake, verify both OPENs advertise codes 2 and 70, wait for the initial advertisements and Ze’s IPv4-unicast End-of-RIB, bind the repeated target to a completed new selected revision, then issue FRR’s soft inbound clear. Join the capture and check its packet/drop totals against the native history. Decode both directions, AFI/SAFI, target NLRI and refresh subtypes on that connection. A type-5 message alone cannot establish a normal request or either marker. Count target announcements on each side of the actual request; retain the sibling routes as positive controls. Ensure the peer can send an actual refresh rather than answer its command from inbound soft-reconfiguration storage. | AC-9 owed |
| `old-4.2/api-flow` release proof and Ze run, plus the independent acknowledged-command run and existing refresh cases | The pinned 4.2 helper and seven-frame recording, the actual migrated daemon, a strict recording peer; `test/plugin/plugin-refresh.ci` | AC-5 through AC-8. Capture the original and the paced diagnostic separately. A helper exit or restart and any following frame have to be attributable before closure. | Owed |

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
- `test/interop/scenarios/bgp-route-refresh-frr/ze.conf` - bind the test origin and ordinary deciding RIB for the FRR session and explicitly enable the route-refresh capability on peer1. `ze-bgp-conf.yang` makes the capability opt-in; `config_capabilities.go` advertises basic and enhanced refresh together when enabled.
- `docs/architecture/testing/interop.md` and `docs/functional-tests.md` - allowance grammar, verdict, measured historical behavior and FRR wire proof.
- `docs/architecture/update-building.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/api/process-protocol.md` and `docs/plugin-development/protocol.md` - final writer, deciding RIB, public selected-operation contract and SDK.

## Files to Create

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
separately acknowledged commands must both be verified against the real peer.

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
4. Issuing the same local IPv4 route twice at revisions 1 and 2 currently
   sends two byte-identical UPDATEs. The repair sends one and leaves revision
   2 advertised. A different ORIGIN or FlowSpec action then sends an UPDATE;
   a later authorized removal sends the withdrawal. Refresh of eligible
   installed output also sends an UPDATE even when its bytes are identical.
5. Today an equal ordinary or refreshed selected route reaches the RIB as a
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

The amendment departs from two current pages. In
`docs/architecture/api/process-protocol.md`, “Current selection validation”,
the public list ends at outcome 4. In `docs/plugin-development/protocol.md`,
“Selected output receipts”, the SDK likewise offers only those four results.
Today a second ordinary announcement can return 1 because it really writes;
2 would incorrectly say the prior slot was retired. Add 5 for a retained
selected origin and distinguish explicit refresh in the request as described
above. The public YANG outcome range grows from 1–4 to 1–5. Rebuild the
in-tree participants directly under the established pre-release decision.

### Choices for Thomas

The earlier approved phases replace the documented text allowance for wire
cases with explicit Ze expectations, while retaining diagnostic matching for
migration refusals.

Thomas approved the amended public receipt and refresh contract on 2026-11-30. His words were “Approve retaining unchanged selected local routes with outcome 5 and explicitly replaying them on refresh.” If the authentic finite
helper still causes additional traffic during the full omission window,
establish the pinned 4.2 behavior before proposing a further change. The
outstanding question would be whether the evidence calls for a bridge or
lifecycle repair, or a separate bounded historical observation with its own
independently justified end. No substitute end marker or altered helper is
authorized by this amendment.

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
refusals. The remaining 4.2 wire fixture, `api-flow`, is still open. Its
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
withdrawals and announcements of A. The authentic case remains open.

1. Initial unit regression: an excused frame 1 and a mutated frame 5 returned SKIP on the original runner
2. The allowance names its frames; the mock continues past an excused one
3. conf-flow red with a late mutation, then green as committed
4. Run every allowed `exabgp-compat` case
5. Reproduce and repair the ordinary selected local writer and its receipt.
   Run both families and both plugin transports, then the targeted actual
   refresh and removal cases with the normal session and ownership fences.
6. Independently re-run the unchanged 4.2 burst, the pinned release and the
   barrier-separated stimulus. Record actual socket frames and process
   lifetime. Diagnose the first remaining difference on that rail. Only
   close after AC-1 through AC-9 pass and every allowed change has been judged.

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
- A group that declares an omission may take until the existing message deadline to finish. A timeout of the whole case cannot prove that omission. A positive-only group completes with its last owed item.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions

### Goal Gates (MUST pass)
- [ ] AC-1..AC-4 all demonstrated
- [ ] The targeted tests pass: the scoped package tests of `internal/le/interoplab/bgp` and `internal/test/cli`, and `./le test exabgp`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec + journal rows
- [ ] **Commit B:** `remove plan/release/validation/spec-exabgp-compat-allowance-checks-every-frame.md` only
