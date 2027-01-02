# RFC 4724 - Graceful Restart Mechanism for BGP

Graceful Restart. Every requirement listed for RFC 4724, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 23 | of 26 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 2 | of 26 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 26 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Declared gap or no test | 0 | of 26 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Tests shown to detect a fault | 127 | 127 of 150 tests linked to requirements, 23 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Partial test coverage | 1 | of 26 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Audit verdicts | 25 | of 26 mandatory requirements reviewed | 1 weak, wrong or unimplemented, 3 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 26 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 26 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 26 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 26 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 26 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 26 | of 31 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 26 mandatory requirements: they add up to 26. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

A color names what the measure MEANS, not how well Ze scores on it. Green is a good outcome at any value, red is a bad one, and neither a population nor a scope count is an outcome, so both take no color. The number under the label is what says how far Ze has got. An outlined card with no colored edge, under Totals, is a total the other cards are counted against, not a measure.

| Card | Tone here | Why that color |
|---|---|---|
| Out of scope | neutral | no color: an obligation that never bound Ze is neither an achievement nor a failure, and counting it either way would be a claim |
| Tested both ways | ok | green at every value: a test pair is the outcome this gate exists to produce, and the count under the label is what says how far Ze has got |
| One polarity plus reason | ok | green at every value: where no counter-case exists, one polarity IS the complete answer, and a recorded reason is what the gate demands beside it |
| One polarity, unexcused | ok | green at zero, RED above it: one test direction is missing without a recorded reason |
| Partial test coverage | bad | green at zero, RED above it: testing one clause does not verify the whole requirement |
| Declared gap or no test | ok | green at zero, RED above it: a binding obligation that nothing shows Ze meets is owed, whether or not a reason is stated |
| Not applicable | neutral | no color: an obligation that never bound Ze is neither an achievement nor a failure, and counting it either way would be a claim |
| Met below Ze | neutral | no color: an obligation met below Ze is neither a test Ze wrote nor work Ze owes, and the two green counts above are what says how much Ze's own tests verify |
| Optional feature declined | neutral | no color: an obligation whose condition Ze never meets is neither an achievement nor a failure. The absent FEATURE is disclosed on the RFC's own status row, as an implementation gap a later scope decision can revisit |
| Linux cannot do this | neutral | neutral at every value: an evidenced platform limit is neither test verification nor a scope exemption |
| Tests shown to detect a fault | ok | green at every value: these tests have been shown to detect a deliberate fault. This card counts individual tests separately, so its total cannot be added to the requirement counts above |
| Audit verdicts | bad | RED on the first weak, wrong or unimplemented verdict, amber while a verdict is no longer current or a mandatory requirement is unreviewed, green when every one is judged sound and current |
| Mandatory requirements (MUST level) | outlined | outlined, with no colored edge: it is the total the other cards are counted against, not a measure, and a larger one is neither good news nor bad |

## At a glance

| Field | Value |
|---|---|
| Public row | Graceful Restart |
| Automatic checks | Included |
| Requirements | 31 |
| Mandatory requirements (MUST level) | 26 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 150 |
| Tests linked to requirements | 150 |
| Recorded audit verdicts | 25 |
| Fault test records | 127 |
| Summary | `standards/rfc/short/rfc4724.md` |
| Requirement table | `standards/rfc/requirements/rfc4724.md` |
| RFC text | `standards/rfc/full/rfc4724.txt` |

## Automatic checks

Included in automatic checks: Graceful Restart Mechanism for BGP (RFC 4724): 26 MUST-level requirements, both speaker roles. A restarting start of a network instance with graceful restart defers route selection for 120 seconds at most unless bgp update-delay max-delay says otherwise (RFC4724-4.1-5, RFC4724-4.1-8). The Restart State bit is set at every start of a router whose BGP ran with graceful restart before on the same database, whatever ended that run and whatever the Restart Time (RFC4724-4.1-4). Partly met: until BGP has selected its routes, a route of another protocol for the same prefix can replace a retained BGP route in the data plane (RFC4724-4.1-1). Where fib-vpp is the only FIB writer that holds after every restart (plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-vpp-forwarding-state.md). With fib-kernel a planned restart puts the BGP routes back first, so it holds only when a second planned restart comes before BGP selected its routes after the first (a decision of spec-bgp-graceful-restart-rfc-defects, closed: D11, AC-11 (q)), after a stop that recorded no routes, such as a crash or SIGTERM, when the next start comes after every restart window has ended, and where the operator sets max-delay 0. The FlowSpec rules go at every planned restart, with every FIB writer (plan/release/fixes/spec-bgp-graceful-restart-flowspec-rules.md).

## Published support status

**Area:** Graceful Restart

**Test verification:** 25 of 26 MUST proven

**Evidence:** interop 1, functional 1, unit 23

**Unmet:** RFC4724-4.1-1


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 23 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 3 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 1 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **26** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (23):** [`RFC4724-3-2`](#rfc4724-3-2), [`RFC4724-3-3`](#rfc4724-3-3), [`RFC4724-3-4`](#rfc4724-3-4), [`RFC4724-3-5`](#rfc4724-3-5), [`RFC4724-4-1`](#rfc4724-4-1), [`RFC4724-4-2`](#rfc4724-4-2), [`RFC4724-4.1-2`](#rfc4724-4.1-2), [`RFC4724-4.1-4`](#rfc4724-4.1-4), [`RFC4724-4.1-5`](#rfc4724-4.1-5), [`RFC4724-4.1-6`](#rfc4724-4.1-6), [`RFC4724-4.1-7`](#rfc4724-4.1-7), [`RFC4724-4.1-8`](#rfc4724-4.1-8), [`RFC4724-4.2-1`](#rfc4724-4.2-1), [`RFC4724-4.2-2`](#rfc4724-4.2-2), [`RFC4724-4.2-3`](#rfc4724-4.2-3), [`RFC4724-4.2-4`](#rfc4724-4.2-4), [`RFC4724-4.2-5`](#rfc4724-4.2-5), [`RFC4724-4.2-6`](#rfc4724-4.2-6), [`RFC4724-4.2-7`](#rfc4724-4.2-7), [`RFC4724-4.2-8`](#rfc4724-4.2-8), [`RFC4724-4.2-9`](#rfc4724-4.2-9), [`RFC4724-4.2-10`](#rfc4724-4.2-10), [`RFC4724-4.2-11`](#rfc4724-4.2-11)

**Annotated (including scoped evidence) (3):** [`RFC4724-3-1`](#rfc4724-3-1), [`RFC4724-4.1-1`](#rfc4724-4.1-1), [`RFC4724-4.1-3`](#rfc4724-4.1-3)

**Partial test coverage (subset of annotated; zero whole-requirement credit) (1):** [`RFC4724-4.1-1`](#rfc4724-4.1-1)

## Figures

- **MUST bar**: Ze verified 25, Not built 1
- **Overview bar**: Ze MUST verified 25, SHOULD verified 2, Not assessed 3, Not built 1

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 26 |
| MUST rows kept (the MUST bar) | 26 |
| Ze verified | 25 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 1 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 5 |
| SHOULD verified | 2 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 3 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc4724.json](../../../../../data/rfc/rfc4724.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC4724-3-1` | A BGP speaker MUST NOT include more than one instance of the Graceful Restart Capability in the capability advertisement (Section 3) | MUST NOT | 3 | **positive:** `unit/verify` [`TestExtractGRCapabilities_CapabilityDecl`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_test.go#L125). **negative:** no negative test. **{single-polarity}:** extractGRCapabilitiesWithOmissions (internal/component/bgp/plugins/gr/gr_capability.go) appends one code-64 declaration per peer, and Peer.pluginCapabilitySnapshot (internal/component/bgp/reactor/peer.go) writes each declaration it is given as one capability |
| `RFC4724-3-2` | The remaining bits are reserved and MUST be set to zero by the sender and ignored by the receiver. (Section 3) | MUST | 3 | **positive:** `unit/verify` [`TestGracefulRestartEncodeReservedBits`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L473). **positive:** `unit/verify` [`TestRFC4724ReceiverIgnoresReservedRestartFlags`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc4724_reserved_bits_test.go#L53). **negative:** `unit/verify` [`TestGracefulRestartEncodeReservedBits`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L484). **negative:** `unit/verify` [`TestRFC4724ReceiverIgnoresReservedRestartFlags`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc4724_reserved_bits_test.go#L54) |
| `RFC4724-3-3` | The remaining bits are reserved and MUST be set to zero by the sender and ignored by the receiver. (Section 3) | MUST | 3 | **positive:** `unit/verify` [`TestGracefulRestartEncodeReservedBits`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L479). **positive:** `unit/verify` [`TestRFC4724ReceiverIgnoresReservedAddressFamilyFlags`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc4724_reserved_bits_test.go#L73). **negative:** `unit/verify` [`TestGracefulRestartEncodeReservedBits`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L493). **negative:** `unit/verify` [`TestRFC4724ReceiverIgnoresReservedAddressFamilyFlags`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc4724_reserved_bits_test.go#L74) |
| `RFC4724-3-4` | If more than one instance of the Graceful Restart Capability is carried in the capability advertisement, the receiver of the advertisement MUST ignore all but the last instance of the Graceful Restart Capability. (Section 3) | MUST | 3 | **positive:** `unit/verify` [`TestNegotiateGracefulRestartLastInstance`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/negotiated_test.go#L62). **negative:** `unit/verify` [`TestNegotiateGracefulRestartLastInstance`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/negotiated_test.go#L70) |
| `RFC4724-3-5` | When set (value 1), this bit indicates that the BGP speaker has restarted, and its peer MUST NOT wait for the End-of-RIB marker from the speaker before advertising routing information to the speaker. (Section 3) | MUST NOT | 3 | **positive:** `unit/verify` [`TestRFC4724PeerRestartStateBitDoesNotDelayInitialRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_rbit_no_wait_test.go#L34). **positive:** `unit/verify` [`TestRFC4724RestartStateBitPeerIsNotWaitedForUnderUpdateDelay`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_rbit_update_delay_test.go#L121). **negative:** `unit/verify` [`TestRFC4724PeerRestartStateBitDoesNotDelayInitialRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_rbit_no_wait_test.go#L38). **negative:** `unit/verify` [`TestRFC4724RestartStateBitClearPeerIsWaitedForUnderUpdateDelay`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_rbit_update_delay_test.go#L158) |
| `RFC4724-4-1` | The End-of-RIB marker MUST be sent by a BGP speaker to its peer once it completes the initial routing update (including the case when there is no update to send) for an address family after the BGP session is established. (Section 4) | MUST | 4 | **positive:** `unit/verify` [`TestBuildEOR_IPv4Unicast`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L16). **positive:** `unit/verify` [`TestInitialSyncEORReachesTheSilentFamilyToo`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L112). **positive:** `unit/verify` [`TestInitialSyncEORSentWhenNeitherSideDeclaredAFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L779). **positive:** `unit/verify` [`TestInitialSyncMarkerWaitsForNoProcess`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L812). **positive:** `unit/verify` [`TestInitialSyncShutsTheQueueGateAndFreesTheRailsWithTheMarker`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L357). **positive:** `unit/verify` [`TestMarkerFollowsReplayReport`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_marker_first_routes_test.go#L95). **positive:** `unit/verify` [`TestPredecessorSyncWritesNothingOnSuccessor`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_rapid_reconnect_test.go#L95). **negative:** `unit/verify` [`TestIsEndOfRIBAnyFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L224). **negative:** `unit/verify` [`TestMarkerFollowsReplayReport`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_marker_first_routes_test.go#L98). **negative:** `unit/verify` [`TestRFC4724EndOfRIBNotSentBeforeTheInitialUpdateCompletes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_reactor_b_test.go#L23). **positive:** `interop/nightly` [`checkNoFamilyEndOfRIB`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L1263) |
| `RFC4724-4-2` | It is noted that the normal BGP procedures MUST be followed when the TCP session terminates due to the sending or receiving of a BGP NOTIFICATION message. (Section 4) | MUST | 4 | **positive:** `unit/verify` [`TestCloseCauseReachesTheStateEvent`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_peer_close_cause_event_test.go#L96). **positive:** `unit/verify` [`TestGRStateManagerNotificationBypass`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L220). **positive:** `unit/verify` [`TestPeerCloseNamesTheNotificationTheNeighborSent`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_close_test.go#L46). **positive:** `unit/verify` [`TestRFC4724NotificationCloseRetainsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_close_reason_test.go#L25). **positive:** `unit/verify` [`TestRFC4724NotificationDropsRoutesRetainedFromAPriorRestart`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_notification_prior_cycle_test.go#L104). **negative:** `unit/verify` [`TestCloseCauseReachesTheStateEvent`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_peer_close_cause_event_test.go#L102). **negative:** `unit/verify` [`TestGRStateManagerRouteRetention`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L46). **negative:** `unit/verify` [`TestPeerCloseNamesTheTransportLoss`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_close_test.go#L74). **negative:** `unit/verify` [`TestRFC4724TransportCloseRetains`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_close_reason_test.go#L47) |
| `RFC4724-4.1-1` | When the Restarting Speaker restarts, it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB (Section 4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestPrepareWritesRetainedRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/config/rfc4724_prepare_test.go#L25). **positive:** `unit/verify` [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L88). **positive:** `unit/verify` [`TestStartHookSeedsOnlyHeldPrefixes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/retainedroutes/rfc4724_start_test.go#L23). **positive:** `unit/verify` [`TestStopForRestartRefusesBGPBeforeFirstClose`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restart_start_test.go#L30). **positive:** `unit/verify` [`TestVPPKeepsItsRoutesWhenThePluginStops`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_stop_test.go#L48). **positive:** `unit/verify` [`TestVPPStaleRouteOutlivesTheSelectionDeferral`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_stale_sweep_test.go#L214). **negative:** `unit/verify` [`TestPrepareWritesRetainedRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/config/rfc4724_prepare_test.go#L26). **negative:** `unit/verify` [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L89). **negative:** `unit/verify` [`TestStartHookSeedsOnlyHeldPrefixes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/retainedroutes/rfc4724_start_test.go#L24). **{partial}:** tested "it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB"; gap "When the Restarting Speaker restarts"; the split is by case, not by clause: after each of these restarts Ze puts no BGP route back in its Loc-RIB at the start, so until BGP has selected its routes, a route of another protocol for the same prefix, such as OSPF or IS-IS, replaces the BGP route in the data plane. (a) Every restart where no FIB writer says that it keeps its routes, such as fib-vpp alone: internal/component/bgp/retainedroutes/record.go::Record answers nil. A VPP in its systemd unit keeps the routes all the same, and a VPP that Ze spawned stops with Ze and loses them. plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-vpp-forwarding-state.md owns it. (b) A second planned restart before BGP has selected its routes after the first: internal/component/bgp/config/register.go::recordRunningRoutes writes no record, by a decision of spec-bgp-graceful-restart-rfc-defects, closed (D11, AC-11 (q)), because the record of a stop is all or nothing. (c) A start after a stop that recorded no routes, such as a crash or SIGTERM. (d) A planned restart whose next start comes after every restart window has ended: internal/component/config/storage withholds the recorded routes then, because the neighbors have given them up. (e) A start of a network instance with bgp update-delay max-delay 0: no selection waits there, so internal/component/bgp/retainedroutes/start.go::Start.putBack puts nothing back. (f) The FlowSpec rules at every planned restart, with every FIB writer: the stop removes the firewall tables of Ze by default (internal/component/firewall/engine.go::flushOnStop), and the next start removes the FlowSpec table in every case (internal/plugins/flowspec-firewall/engine.go::clearStaleRules), so no FlowSpec filter is in place until BGP has selected the family. The Forwarding State bit of the family is clear, which tells the neighbors so. plan/release/fixes/spec-bgp-graceful-restart-flowspec-rules.md owns it. **Partial test coverage:** Tests and fault test records cover only the part marked Tested; they do not verify the whole requirement. partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Independent re-judgement 2027-01-02 after 742a1f4155, 5708888273 and 8493513473 (attribute tables), by reading; no test was run. RFC 4724 Section 4.1. Tested: "it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB". Gap: "When the Restarting Speaker restarts", producer internal/component/bgp/retainedroutes/record.go::Record. In the code map only reconcileFlowSpecs moved: it reads the extended communities of a winning rule through storage.Attributes in place of a pool handle. It still passes over a family that selectionDefer holds, so case (f) is as the annotation says: no FlowSpec rule is published before BGP has selected the family. The other cases (a) to (e) rest on producers that did not move since the judgement before this one. The tagged tests did not move either: the planned stop records only routes that the forwarding plane holds, StopForRestart closes the Loc-RIBs to BGP before the first session closes, the start puts back held routes only and they win over OSPF, fib-kernel keeps its routes at a stop unless flush-on-stop is true and sweeps after SelectionComplete, and fib-vpp sends no delete at a stop or before the deferral ends. Limits: seeding is tagged for the default instance alone, no tagged test covers that the daemon calls SetRouteTables or that the restart command calls StopForRestart, and no tagged test runs a drift check during the deferral, an adoption or a stop. |
| `RFC4724-4.1-2` | When the Restarting Speaker restarts, it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB and MUST mark them as stale. (Section 4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L90). **positive:** `unit/verify` [`TestVPPMarksTheLeftoversAnotherSourceHides`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_hidden_leftover_test.go#L284). **negative:** `unit/verify` [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L91). **negative:** `unit/verify` [`TestVPPMarksTheLeftoversAnotherSourceHides`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_hidden_leftover_test.go#L285) |
| `RFC4724-4.1-3` | It MUST NOT differentiate between stale and other information during forwarding. (Section 4.1) | MUST NOT | 4.1 | **positive:** `unit/verify` [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L92). **positive:** `unit/verify` [`TestVPPStaleRouteOutlivesTheSelectionDeferral`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_stale_sweep_test.go#L215). **negative:** no negative test. **{single-polarity}:** fib-kernel's startupSweep (internal/plugins/fib/kernel/fibkernel.go) and fib-vpp's markStale (internal/plugins/fib/vpp/routesource.go) list the surviving routes and note them as stale in Ze's own memory alone, with zero modifications, replacements, or metric or preference downgrades in the kernel or in VPP, so stale routes forward identically to fresh routes with no code path that differentiates stale forwarding entries |
| `RFC4724-4.1-4` | To re-establish the session with its peer, the Restarting Speaker MUST set the "Restart State" bit in the Graceful Restart Capability of the OPEN message. (Section 4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestRFC4724OpenInsideTheRestartWindowSetsRestartState`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restart_state_test.go#L67). **positive:** `unit/verify` [`TestSetRBitOnCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/grmarker/rfc4724_grmarker_test.go#L292). **negative:** `unit/verify` [`TestRFC4724OpenOutsideTheRestartWindowClearsRestartState`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restart_state_test.go#L109). **negative:** `unit/verify` [`TestSetRBitTimeGatePattern`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/grmarker/rfc4724_grmarker_test.go#L533) |
| `RFC4724-4.1-5` | However, it MUST defer route selection for an address family until it either (a) receives the End-of-RIB marker from all its peers (excluding the ones with the "Restart State" bit set in the received capability and excluding the ones that do not advertise the graceful restart capability) or (b) the Selection_Deferral_Timer referred to below has expired. (Section 4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestDynamicMemberUpDuringTheWaitIsWaitedFor`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_deferral_member_test.go#L64). **positive:** `unit/verify` [`TestFlowSpecRuleIsNotPublishedWhileItsFamilyIsDeferred`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_flowspec_deferral_test.go#L30). **positive:** `unit/verify` [`TestRFC4724RIBSelectionDeferralPerFamilyAndTimer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_selection_deferral_test.go#L95). **positive:** `unit/verify` [`TestRFC4724SelectionDeferralTimerAndExclusions`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restarting_test.go#L33). **negative:** `unit/verify` [`TestDynamicMemberUpDuringTheWaitIsWaitedFor`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_deferral_member_test.go#L65). **negative:** `unit/verify` [`TestFlowSpecRuleIsNotPublishedWhileItsFamilyIsDeferred`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_flowspec_deferral_test.go#L31). **negative:** `unit/verify` [`TestRFC4724RIBSelectionDeferralPerFamilyAndTimer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_selection_deferral_test.go#L96). **negative:** `unit/verify` [`TestRFC4724SelectionDeferralTimerAndExclusions`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restarting_test.go#L34) |
| `RFC4724-4.1-6` | After the BGP speaker performs route selection, the forwarding state of the speaker MUST be updated and any previously marked stale information MUST be removed. (Section 4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L93). **positive:** `unit/verify` [`TestRouteRefreshedAfterTheCompletionIsNotSwept`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_sweep_replay_test.go#L88). **positive:** `unit/verify` [`TestShortBoundFedInstanceOutlastsItsFeeder`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_sweep_instance_test.go#L271). **positive:** `unit/verify` [`TestSweepLeavesTheInstanceStillDeferred`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_sweep_instance_test.go#L205). **positive:** `unit/verify` [`TestUnansweredReplayIsAskedAgainAndBounded`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_sweep_replay_test.go#L148). **positive:** `unit/verify` [`TestVPPHiddenLeftoverGoesWithItsInstance`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_hidden_leftover_test.go#L240). **positive:** `unit/verify` [`TestVPPStaleRouteOutlivesTheSelectionDeferral`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_stale_sweep_test.go#L216). **positive:** `unit/verify` [`TestVPPStaleSweepIsBounded`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_stale_sweep_test.go#L242). **positive:** `unit/verify` [`TestVPPSweepsEachInstanceAlone`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_stale_sweep_test.go#L286). **negative:** `unit/verify` [`TestInstanceThatWaitedForNothingIsSweptAtSweepDelay`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_sweep_instance_test.go#L320). **negative:** `unit/verify` [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L94). **negative:** `unit/verify` [`TestReplayAnswerFollowsEveryEarlierChange`](https://github.com/ze-software/ze/blob/main/internal/component/sysrib/rfc4724_replay_answer_test.go#L28). **negative:** `unit/verify` [`TestRouteRefreshedAfterTheCompletionIsNotSwept`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_sweep_replay_test.go#L89). **negative:** `unit/verify` [`TestSweepLeavesTheInstanceStillDeferred`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_sweep_instance_test.go#L206). **negative:** `unit/verify` [`TestSweepWaitsForANamedInstanceAlone`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_sweep_instance_test.go#L247). **negative:** `unit/verify` [`TestVPPHiddenLeftoverGoesWithItsInstance`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_hidden_leftover_test.go#L241). **negative:** `unit/verify` [`TestVPPStaleRouteOutlivesTheSelectionDeferral`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_stale_sweep_test.go#L217). **negative:** `unit/verify` [`TestVPPSweepsEachInstanceAlone`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_stale_sweep_test.go#L285) |
| `RFC4724-4.1-7` | Once the initial update is complete for an address family (including the case that there is no routing update to send), the End-of-RIB marker MUST be sent. (Section 4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestBuildEOR_IPv4Unicast`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L20). **positive:** `unit/verify` [`TestMarkerFollowsReplayReport`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_marker_first_routes_test.go#L102). **positive:** `unit/verify` [`TestMarkerWaitsForAnOwnerThatWaitsForItsSources`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_slow_owner_marker_test.go#L19). **positive:** `unit/verify` [`TestRFC4724EndOfRIBSentOnceTheInitialUpdateIsComplete`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_initial_update_eor_test.go#L42). **positive:** `unit/verify` [`TestRestartHoldEndsAfterSelectionComplete`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_selection_hold_test.go#L87). **negative:** `unit/verify` [`TestIsEndOfRIBAnyFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L228). **negative:** `unit/verify` [`TestMarkerWaitsForAnOwnerThatWaitsForItsSources`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_slow_owner_marker_test.go#L21). **negative:** `unit/verify` [`TestRFC4724EndOfRIBSentOnceTheInitialUpdateIsComplete`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_initial_update_eor_test.go#L44). **negative:** `unit/verify` [`TestRestartHoldEndsAfterSelectionComplete`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_selection_hold_test.go#L89) |
| `RFC4724-4.1-8` | To put an upper bound on the amount of time a router defers its route selection, an implementation MUST support a (configurable) timer that imposes this upper bound. (Section 4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestRFC4724RIBSelectionDeferralPerFamilyAndTimer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_selection_deferral_test.go#L97). **positive:** `unit/verify` [`TestRFC4724SelectionDeferralTimerAndExclusions`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restarting_test.go#L31). **negative:** `unit/verify` [`TestRFC4724RIBSelectionDeferralPerFamilyAndTimer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_selection_deferral_test.go#L98). **negative:** `unit/verify` [`TestRFC4724SelectionDeferralTimerAndExclusions`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restarting_test.go#L32) |
| `RFC4724-4.2-1` | In case it does not detect the termination of the old TCP session and still considers the BGP session as being established, it MUST treat the subsequent open connection from the peer as an indication of the termination of the old TCP session and act accordingly (when the Graceful Restart Capability has been received from the peer). (Section 4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC4724EstablishedGRCollisionClosesOldWithoutNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_collision_test.go#L96). **negative:** `unit/verify` [`TestRFC4724EstablishedGRCollisionClosesOldWithoutNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_collision_test.go#L97) |
| `RFC4724-4.2-2` | "Acting accordingly" in this context means that the previous TCP session MUST be closed, and the new one retained. (Section 4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC4724EstablishedGRCollisionClosesOldWithoutNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_collision_test.go#L98). **negative:** `unit/verify` [`TestRFC4724EstablishedGRCollisionClosesOldWithoutNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_collision_test.go#L99) |
| `RFC4724-4.2-3` | When the Receiving Speaker detects termination of the TCP session for a BGP session with a peer that has advertised the Graceful Restart Capability, it MUST retain the routes received from the peer for all the address families that were previously received in the Graceful Restart Capability and MUST mark them as stale routing information. (Section 4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestDownRetainsAQueuedRouteForAReflectorClient`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_down_queued_update_test.go#L72). **positive:** `unit/verify` [`TestDownRetainsAQueuedRouteForARouteServerClient`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_down_queued_update_test.go#L62). **positive:** `unit/verify` [`TestDownRetainsAQueuedRouteForAnOrdinaryClient`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_down_queued_update_test.go#L50). **positive:** `unit/verify` [`TestGRStateManagerRouteRetention`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L42). **positive:** `unit/verify` [`TestRFC4724RetentionCoversEveryAdvertisedFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_retention_test.go#L167). **positive:** `unit/verify` [`TestRFC4724SessionDownRetainsAndMarksRoutesStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_retention_test.go#L69). **negative:** `unit/verify` [`TestGRStateManagerNoGRCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L297). **negative:** `unit/verify` [`TestRFC4724SessionDownWithoutCapabilityRetainsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_retention_test.go#L97). **positive:** `functional/verify` [`gr-retained-count-on-tcp-loss.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/gr-retained-count-on-tcp-loss.ci#L5). **negative:** `functional/verify` [`gr-notification-retains-no-route.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/gr-notification-retains-no-route.ci#L5) |
| `RFC4724-4.2-4` | To deal with possible consecutive restarts, a route (from the peer) previously marked as stale MUST be deleted. (Section 4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestGRConsecutiveRestartClearsPriorStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L272). **positive:** `unit/verify` [`TestRFC4724ConsecutiveRestartDeletesThePreviouslyStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_consecutive_test.go#L40). **negative:** `unit/verify` [`TestGRConsecutiveRestartClearsPriorStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L286). **negative:** `unit/verify` [`TestRFC4724ConsecutiveRestartDeletesBeforeMarking`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_consecutive_test.go#L51) |
| `RFC4724-4.2-5` | The router MUST NOT differentiate between stale and other routing information during forwarding. (Section 4.2) | MUST NOT | 4.2 | **positive:** `unit/verify` [`TestComparePair_GRStaleCompetesNormally`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/bestpath_test.go#L853). **positive:** `unit/verify` [`TestRFC4724ElectionRanksRetainedRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_election_retained_test.go#L53). **negative:** `unit/verify` [`TestRFC4724GRStaleRouteIsDecidedByItsAttributesAlone`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_stale_forwarding_test.go#L27) |
| `RFC4724-4.2-6` | In re-establishing the session, the "Restart State" bit in the Graceful Restart Capability of the OPEN message sent by the Receiving Speaker MUST NOT be set unless the Receiving Speaker has restarted. (Section 4.2) | MUST NOT | 4.2 | **positive:** `unit/verify` [`TestRFC4724OpenOutsideTheRestartWindowClearsRestartState`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restart_state_test.go#L108). **positive:** `unit/verify` [`TestSetRBitTimeGatePattern`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/grmarker/rfc4724_grmarker_test.go#L531). **negative:** `unit/verify` [`TestRFC4724OpenInsideTheRestartWindowSetsRestartState`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restart_state_test.go#L68). **negative:** `unit/verify` [`TestSetRBitOnCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/grmarker/rfc4724_grmarker_test.go#L296) |
| `RFC4724-4.2-7` | If the session does not get re-established within the "Restart Time" that the peer advertised previously, the Receiving Speaker MUST delete all the stale routes from the peer that it is retaining. (Section 4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestGRStateManagerTimerExpiry`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L67). **positive:** `unit/verify` [`TestRFC4724RestartTimeExpiryDeletesTheStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L144). **positive:** `unit/verify` [`TestRFC4724ZeroRestartTimeExpiresAfterStaleMarking`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_retention_test.go#L115). **negative:** `unit/verify` [`TestGRStateManagerReconnectWithFBit`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L105). **negative:** `unit/verify` [`TestGRStateManagerRestartExpiryAfterReconnect`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L428). **negative:** `unit/verify` [`TestGRStateManagerRestartExpiryRejectsOldCycle`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L379). **negative:** `unit/verify` [`TestRFC4724ReestablishedWithinRestartTimeKeepsTheRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L163) |
| `RFC4724-4.2-8` | Once the session is re-established, if the "Forwarding State" bit for a specific address family is not set in the newly received Graceful Restart Capability, or if a specific address family is not included in the newly received Graceful Restart Capability, or if the Graceful Restart Capability is not received in the re-established session at all, then the Receiving Speaker MUST immediately remove all the stale routes from the peer that it is retaining for that address family. (Section 4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestGRStateManagerReconnectFBitZero`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L143). **positive:** `unit/verify` [`TestRFC4724ReestablishedWithoutCapabilityPurgesOnTheStructuredPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_capability_absent_test.go#L32). **positive:** `unit/verify` [`TestRFC4724ReestablishedWithoutForwardingStatePurgesTheFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L192). **negative:** `unit/verify` [`TestGRStateManagerReconnectWithFBit`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L102). **negative:** `unit/verify` [`TestRFC4724ReestablishedWithForwardingStateKeepsTheRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L239) |
| `RFC4724-4.2-9` | The Receiving Speaker MUST send the End-of-RIB marker once it completes the initial update for an address family (including the case that it has no routes to send) to the peer. (Section 4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestBuildEOR_IPv4Unicast`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L22). **positive:** `unit/verify` [`TestInitialSyncEORReachesTheSilentFamilyToo`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L117). **positive:** `unit/verify` [`TestMarkerFollowsReplayReport`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_marker_first_routes_test.go#L100). **negative:** `unit/verify` [`TestIsEndOfRIBAnyFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L229). **negative:** `unit/verify` [`TestRFC4724EndOfRIBNotSentBeforeTheInitialUpdateCompletes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_reactor_b_test.go#L24) |
| `RFC4724-4.2-10` | The Receiving Speaker MUST replace the stale routes by the routing updates received from the peer. (Section 4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestEndOfRIBPurgeKeepsAQueuedResentRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_purge_queued_update_test.go#L77). **positive:** `unit/verify` [`TestFamilyRIB_InsertClearsStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/storage/rfc4724_stale_test.go#L147). **negative:** `unit/verify` [`TestFamilyRIB_InsertNewDuringStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/storage/rfc4724_stale_test.go#L179) |
| `RFC4724-4.2-11` | Once the End-of-RIB marker for an address family is received from the peer, it MUST immediately remove any routes from the peer that are still marked as stale for that address family. (Section 4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestEndOfRIBPurgeKeepsAQueuedResentRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_purge_queued_update_test.go#L78). **positive:** `unit/verify` [`TestGRStateManagerEORPurge`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L185). **positive:** `unit/verify` [`TestRFC4724EndOfRIBRemovesThatFamilysStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L91). **positive:** `unit/verify` [`TestRFC9494ConsecutiveRestartEORDeletesEveryConnectionsStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_rib_test.go#L234). **negative:** `unit/verify` [`TestGRStateManagerEORForNonGRPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L314). **negative:** `unit/verify` [`TestRFC4724EndOfRIBLeavesOtherFamiliesStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L114) |
| `RFC4724-2-1` | Although the End-of-RIB marker is specified for the purpose of BGP graceful restart, it is noted that the generation of such a marker upon completion of the initial update would be useful for routing convergence in general, and thus the practice is recommended. (Section 2) | RECOMMENDED | 2 | **positive:** no positive test. **negative:** no negative test |
| `RFC4724-4-3` | In addition, even if the speaker does not have the ability to preserve its forwarding state for any address family during BGP restart, it is still recommended that the speaker advertise the Graceful Restart Capability to its peer (Section 4) | RECOMMENDED | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC4724-4-4` | A BGP speaker MAY advertise the Graceful Restart Capability for an address family to its peer if it has the ability to preserve its forwarding state for the address family when BGP restarts. (Section 4) | MAY | 4 | **positive:** `unit/verify` [`TestRFC4724GRCapabilityKeepsEveryFamilyTheRIBStores`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_rib_families_test.go#L93). **positive:** `unit/verify` [`TestRFC4724GRCapabilityListsTheFamiliesOfTheSession`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_gr_capability_test.go#L101). **negative:** `unit/verify` [`TestRFC4724GRCapabilityClaimsNoFamilyItDoesNotCarry`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_gr_capability_test.go#L128). **negative:** `unit/verify` [`TestRFC4724GRCapabilityOmitsAFamilyNoRIBStores`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_rib_families_test.go#L60) |
| `RFC4724-4.2-12` | In the event that it determines that its peer's forwarding state is not viable prior to the re-establishment of the session, the speaker MAY delete all the stale routes from the peer that it is retaining. (Section 4.2) | MAY | 4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC4724-4.2-13` | To put an upper bound on the amount of time a router retains the stale routes, an implementation MAY support a (configurable) timer that imposes this upper bound. (Section 4.2) | MAY | 4.2 | **positive:** `unit/verify` [`TestEndOfRIBWaitEndsStaleRoutesAfterReturn`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_end_of_rib_wait_test.go#L99). **negative:** `unit/verify` [`TestEndOfRIBWaitEndsStaleRoutesAfterReturn`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_end_of_rib_wait_test.go#L100) |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC4724-4.1-1`](#rfc4724-4.1-1) When the Restarting Speaker restarts, it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB (Section 4.1) | {partial}, Partial test coverage | tested "it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB"; gap "When the Restarting Speaker restarts"; the split is by case, not by clause: after each of these restarts Ze puts no BGP route back in its Loc-RIB at the start, so until BGP has selected its routes, a route of another protocol for the same prefix, such as OSPF or IS-IS, replaces the BGP route in the data plane. (a) Every restart where no FIB writer says that it keeps its routes, such as fib-vpp alone: internal/component/bgp/retainedroutes/record.go::Record answers nil. A VPP in its systemd unit keeps the routes all the same, and a VPP that Ze spawned stops with Ze and loses them. plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-vpp-forwarding-state.md owns it. (b) A second planned restart before BGP has selected its routes after the first: internal/component/bgp/config/register.go::recordRunningRoutes writes no record, by a decision of spec-bgp-graceful-restart-rfc-defects, closed (D11, AC-11 (q)), because the record of a stop is all or nothing. (c) A start after a stop that recorded no routes, such as a crash or SIGTERM. (d) A planned restart whose next start comes after every restart window has ended: internal/component/config/storage withholds the recorded routes then, because the neighbors have given them up. (e) A start of a network instance with bgp update-delay max-delay 0: no selection waits there, so internal/component/bgp/retainedroutes/start.go::Start.putBack puts nothing back. (f) The FlowSpec rules at every planned restart, with every FIB writer: the stop removes the firewall tables of Ze by default (internal/component/firewall/engine.go::flushOnStop), and the next start removes the FlowSpec table in every case (internal/plugins/flowspec-firewall/engine.go::clearStaleRules), so no FlowSpec filter is in place until BGP has selected the family. The Forwarding State bit of the family is clear, which tells the neighbors so. plan/release/fixes/spec-bgp-graceful-restart-flowspec-rules.md owns it |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC4724-3-1`](#rfc4724-3-1)

A BGP speaker MUST NOT include more than one instance of the Graceful Restart Capability in the capability advertisement (Section 3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestExtractGRCapabilities_CapabilityDecl`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_test.go#L125) | unit/verify | mutant, verified |

### [`RFC4724-3-2`](#rfc4724-3-2)

The remaining bits are reserved and MUST be set to zero by the sender and ignored by the receiver. (Section 3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment 2026-12-30, by reading; no test was run. RFC 4724 Section 3: "The remaining bits are reserved and MUST be set to zero by the sender and ignored by the receiver." Sender: TestGracefulRestartEncodeReservedBits reads mask 0x70 of the first octet as zero for a normal and for an over-range Restart Time (0xFFFF), so WriteTo without its 0x0FFF mask turns it red. Receiver: TestRFC4724ReceiverIgnoresReservedRestartFlags requires the parse with 0x3 set to equal the clean parse, R clear and R set, so a reserved bit read as R or as Restart Time turns it red. Bit 0x4 is left out because RFC 8538 assigned it. Limit: the OPEN Ze sends carries the value bgp-gr built and SetRBit edited, not WriteTo; the OPEN bytes are read by the RFC4724-4.1-4 and RFC4724-4-4 tests.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestGracefulRestartEncodeReservedBits`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L484) | unit/verify | not verified |
| negative | [`TestRFC4724ReceiverIgnoresReservedRestartFlags`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc4724_reserved_bits_test.go#L54) | unit/verify | mutant, verified |
| positive | [`TestGracefulRestartEncodeReservedBits`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L473) | unit/verify | not verified |
| positive | [`TestRFC4724ReceiverIgnoresReservedRestartFlags`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc4724_reserved_bits_test.go#L53) | unit/verify | mutant, verified |

### [`RFC4724-3-3`](#rfc4724-3-3)

The remaining bits are reserved and MUST be set to zero by the sender and ignored by the receiver. (Section 3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment 2026-12-30, by reading; no test was run. RFC 4724 Section 3, the same sentence for the Flags for Address Family octet. Sender: TestGracefulRestartEncodeReservedBits reads mask 0x7F as zero with F set, and the whole octet as zero with F clear. Receiver: TestRFC4724ReceiverIgnoresReservedAddressFamilyFlags sets all seven reserved bits with F clear and with F set and requires the clean parse, so F read as flags != 0 turns it red.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestGracefulRestartEncodeReservedBits`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L493) | unit/verify | not verified |
| negative | [`TestRFC4724ReceiverIgnoresReservedAddressFamilyFlags`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc4724_reserved_bits_test.go#L74) | unit/verify | mutant, verified |
| positive | [`TestGracefulRestartEncodeReservedBits`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L479) | unit/verify | not verified |
| positive | [`TestRFC4724ReceiverIgnoresReservedAddressFamilyFlags`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc4724_reserved_bits_test.go#L73) | unit/verify | mutant, verified |

### [`RFC4724-3-4`](#rfc4724-3-4)

If more than one instance of the Graceful Restart Capability is carried in the capability advertisement, the receiver of the advertisement MUST ignore all but the last instance of the Graceful Restart Capability. (Section 3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. two GR instances with distinct restart time and family; Negotiate must keep the second; fails on first-wins or merge. The negative tag is the complement of the positive's assertion on the same input (two hats), not an independent case

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNegotiateGracefulRestartLastInstance`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/negotiated_test.go#L70) | unit/verify | mutant, verified |
| positive | [`TestNegotiateGracefulRestartLastInstance`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/negotiated_test.go#L62) | unit/verify | mutant, verified |

### [`RFC4724-3-5`](#rfc4724-3-5)

When set (value 1), this bit indicates that the BGP speaker has restarted, and its peer MUST NOT wait for the End-of-RIB marker from the speaker before advertising routing information to the speaker. (Section 3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4724PeerRestartStateBitDoesNotDelayInitialRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_rbit_no_wait_test.go#L38) | unit/verify | mutant, verified |
| negative | [`TestRFC4724RestartStateBitClearPeerIsWaitedForUnderUpdateDelay`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_rbit_update_delay_test.go#L158) | unit/verify | mutant, verified |
| positive | [`TestRFC4724PeerRestartStateBitDoesNotDelayInitialRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_rbit_no_wait_test.go#L34) | unit/verify | mutant, verified |
| positive | [`TestRFC4724RestartStateBitPeerIsNotWaitedForUnderUpdateDelay`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_rbit_update_delay_test.go#L121) | unit/verify | mutant, verified |

### [`RFC4724-4-1`](#rfc4724-4-1)

The End-of-RIB marker MUST be sent by a BGP speaker to its peer once it completes the initial routing update (including the case when there is no update to send) for an address family after the BGP session is established. (Section 4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2026-12-30 of the working tree, by reading; no test was run. RFC 4724 Section 4: "The End-of-RIB marker MUST be sent by a BGP speaker to its peer once it completes the initial routing update (including the case when there is no update to send) for an address family after the BGP session is established." The tag that observed no marker (TestRoutePushingBindingsCountBothRails) is gone, and no other tagged unit changed. TestMarkerFollowsReplayReport reads an empty wire until the last of two owners reported, then exactly one marker, in two sessions, and the marker of a session with no route. The sync tests read one marker for each negotiated family, the silent one and the implicit IPv4 unicast included. TestRFC4724EndOfRIBNotSentBeforeTheInitialUpdateCompletes reads an empty wire while the peer-up barrier is open. A marker sent early, twice or never turns one of them red.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestIsEndOfRIBAnyFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L224) | unit/verify | not verified |
| negative | [`TestMarkerFollowsReplayReport`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_marker_first_routes_test.go#L98) | unit/verify | mutant, verified |
| negative | [`TestRFC4724EndOfRIBNotSentBeforeTheInitialUpdateCompletes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_reactor_b_test.go#L23) | unit/verify | mutant, verified |
| positive | [`TestBuildEOR_IPv4Unicast`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L16) | unit/verify | not verified |
| positive | [`TestInitialSyncEORReachesTheSilentFamilyToo`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L112) | unit/verify | not verified |
| positive | [`TestInitialSyncEORSentWhenNeitherSideDeclaredAFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L779) | unit/verify | not verified |
| positive | [`TestInitialSyncMarkerWaitsForNoProcess`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L812) | unit/verify | mutant, verified |
| positive | [`TestInitialSyncShutsTheQueueGateAndFreesTheRailsWithTheMarker`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L357) | unit/verify | not verified |
| positive | [`TestMarkerFollowsReplayReport`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_marker_first_routes_test.go#L95) | unit/verify | mutant, verified |
| positive | [`TestPredecessorSyncWritesNothingOnSuccessor`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_rapid_reconnect_test.go#L95) | unit/verify | mutant, verified |
| positive | [`checkNoFamilyEndOfRIB`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L1263) | interop/nightly | not verified |

### [`RFC4724-4-2`](#rfc4724-4-2)

It is noted that the normal BGP procedures MUST be followed when the TCP session terminates due to the sending or receiving of a BGP NOTIFICATION message. (Section 4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment 2026-12-30, by reading; no test was run. RFC 4724 Section 4: "It is noted that the normal BGP procedures MUST be followed when the TCP session terminates due to the sending or receiving of a BGP NOTIFICATION message." onSessionDownPlan and handleStructuredState gained the stale-time limit, the end of the End-of-RIB wait and the refused retention. The branch for a NOTIFICATION is as before: rpc.ReasonForbidsRetention, no plan activated, and a purge of an earlier cycle. TestCloseCauseReachesTheStateEvent reads the reason for a received Cease, an operator teardown and a hold timer expiry on a running Peer, and tcp-failure for a transport loss. TestRFC4724NotificationCloseRetainsNothing requires no retention command; TestRFC4724NotificationDropsRoutesRetainedFromAPriorRestart reads both real stores empty of the route of an earlier restart before they handle the down. TestRFC4724TransportCloseRetains and TestGRStateManagerRouteRetention keep the rule tied to the NOTIFICATION.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestGRStateManagerRouteRetention`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L46) | unit/verify | not verified |
| negative | [`TestRFC4724TransportCloseRetains`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_close_reason_test.go#L47) | unit/verify | mutant, verified |
| negative | [`TestPeerCloseNamesTheTransportLoss`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_close_test.go#L74) | unit/verify | mutant, verified |
| negative | [`TestCloseCauseReachesTheStateEvent`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_peer_close_cause_event_test.go#L102) | unit/verify | mutant, verified |
| positive | [`TestGRStateManagerNotificationBypass`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L220) | unit/verify | not verified |
| positive | [`TestRFC4724NotificationCloseRetainsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_close_reason_test.go#L25) | unit/verify | mutant, verified |
| positive | [`TestRFC4724NotificationDropsRoutesRetainedFromAPriorRestart`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_notification_prior_cycle_test.go#L104) | unit/verify | mutant, verified |
| positive | [`TestPeerCloseNamesTheNotificationTheNeighborSent`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_close_test.go#L46) | unit/verify | mutant, verified |
| positive | [`TestCloseCauseReachesTheStateEvent`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_peer_close_cause_event_test.go#L96) | unit/verify | mutant, verified |

### [`RFC4724-4.1-1`](#rfc4724-4.1-1)

When the Restarting Speaker restarts, it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB (Section 4.1)

Records cover only part of this requirement: tested "it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB"; gap "When the Restarting Speaker restarts"; the split is by case, not by clause: after each of these restarts Ze puts no BGP route back in its Loc-RIB at the start, so until BGP has selected its routes, a route of another protocol for the same prefix, such as OSPF or IS-IS, replaces the BGP route in the data plane. (a) Every restart where no FIB writer says that it keeps its routes, such as fib-vpp alone: internal/component/bgp/retainedroutes/record.go::Record answers nil. A VPP in its systemd unit keeps the routes all the same, and a VPP that Ze spawned stops with Ze and loses them. plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-vpp-forwarding-state.md owns it. (b) A second planned restart before BGP has selected its routes after the first: internal/component/bgp/config/register.go::recordRunningRoutes writes no record, by a decision of spec-bgp-graceful-restart-rfc-defects, closed (D11, AC-11 (q)), because the record of a stop is all or nothing. (c) A start after a stop that recorded no routes, such as a crash or SIGTERM. (d) A planned restart whose next start comes after every restart window has ended: internal/component/config/storage withholds the recorded routes then, because the neighbors have given them up. (e) A start of a network instance with bgp update-delay max-delay 0: no selection waits there, so internal/component/bgp/retainedroutes/start.go::Start.putBack puts nothing back. (f) The FlowSpec rules at every planned restart, with every FIB writer: the stop removes the firewall tables of Ze by default (internal/component/firewall/engine.go::flushOnStop), and the next start removes the FlowSpec table in every case (internal/plugins/flowspec-firewall/engine.go::clearStaleRules), so no FlowSpec filter is in place until BGP has selected the family. The Forwarding State bit of the family is clear, which tells the neighbors so. plan/release/fixes/spec-bgp-graceful-restart-flowspec-rules.md owns it; they do not verify the whole requirement.

Audit verdict: partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Independent re-judgement 2027-01-02 after 742a1f4155, 5708888273 and 8493513473 (attribute tables), by reading; no test was run. RFC 4724 Section 4.1. Tested: "it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB". Gap: "When the Restarting Speaker restarts", producer internal/component/bgp/retainedroutes/record.go::Record. In the code map only reconcileFlowSpecs moved: it reads the extended communities of a winning rule through storage.Attributes in place of a pool handle. It still passes over a family that selectionDefer holds, so case (f) is as the annotation says: no FlowSpec rule is published before BGP has selected the family. The other cases (a) to (e) rest on producers that did not move since the judgement before this one. The tagged tests did not move either: the planned stop records only routes that the forwarding plane holds, StopForRestart closes the Loc-RIBs to BGP before the first session closes, the start puts back held routes only and they win over OSPF, fib-kernel keeps its routes at a stop unless flush-on-stop is true and sweeps after SelectionComplete, and fib-vpp sends no delete at a stop or before the deferral ends. Limits: seeding is tagged for the default instance alone, no tagged test covers that the daemon calls SetRouteTables or that the restart command calls StopForRestart, and no tagged test runs a drift check during the deferral, an adoption or a stop.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPrepareWritesRetainedRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/config/rfc4724_prepare_test.go#L26) | unit/verify | mutant, verified |
| negative | [`TestStartHookSeedsOnlyHeldPrefixes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/retainedroutes/rfc4724_start_test.go#L24) | unit/verify | mutant, verified |
| negative | [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L89) | unit/verify | mutant, verified |
| positive | [`TestPrepareWritesRetainedRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/config/rfc4724_prepare_test.go#L25) | unit/verify | mutant, verified |
| positive | [`TestStopForRestartRefusesBGPBeforeFirstClose`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restart_start_test.go#L30) | unit/verify | mutant, verified |
| positive | [`TestStartHookSeedsOnlyHeldPrefixes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/retainedroutes/rfc4724_start_test.go#L23) | unit/verify | mutant, verified |
| positive | [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L88) | unit/verify | mutant, verified |
| positive | [`TestVPPStaleRouteOutlivesTheSelectionDeferral`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_stale_sweep_test.go#L214) | unit/verify | mutant, verified |
| positive | [`TestVPPKeepsItsRoutesWhenThePluginStops`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_stop_test.go#L48) | unit/verify | mutant, verified |

### [`RFC4724-4.1-2`](#rfc4724-4.1-2)

When the Restarting Speaker restarts, it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB and MUST mark them as stale. (Section 4.1)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/plugins/fib/vpp/routesource.go::routeSource.readLeftovers moved. Independent re-judgement 2027-01-01 of the working tree, by reading; the judge ran no test. RFC 4724 Section 4.1: "and MUST mark them as stale." fib-kernel: startupSweep counts each listed route in staleRoutes under its prefix and table, and recordInstalledLocked clears the mark when a change installs that key. The test requires the mark on both surviving routes, and none on the refreshed one or on a new one, before the sweep. fib-vpp is now tagged too: readLeftovers walks each table once for every source, marks a route that VPP forwards by Ze's source as stale, and marks as hidden each prefix whose source can hide a route of Ze, because VPP does not say whether one is there. TestVPPMarksTheLeftoversAnotherSourceHides requires exactly the stale route and the four hidden prefixes, none for a source behind Ze's, and the loss of both kinds of mark when this run installs the prefix. Its fake keeps one route for each source and lists a prefix once under its best source, which is what the live VPP v26.06 run showed. Limits: a hidden mark is a possible leftover, not a known one; the fake holds IPv4 tables alone; when a table cannot be read fib-vpp marks nothing and the doctor check says so.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L91) | unit/verify | mutant, verified |
| negative | [`TestVPPMarksTheLeftoversAnotherSourceHides`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_hidden_leftover_test.go#L285) | unit/verify | mutant, verified |
| positive | [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L90) | unit/verify | mutant, verified |
| positive | [`TestVPPMarksTheLeftoversAnotherSourceHides`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_hidden_leftover_test.go#L284) | unit/verify | mutant, verified |

### [`RFC4724-4.1-3`](#rfc4724-4.1-3)

It MUST NOT differentiate between stale and other information during forwarding. (Section 4.1)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/plugins/fib/vpp/routesource.go::routeSource.readLeftovers moved. Independent re-judgement 2027-01-01 of the working tree, by reading; the judge ran no test. RFC 4724 Section 4.1: "It MUST NOT differentiate between stale and other information during forwarding." Ze could differentiate only by changing the entry that the data plane holds. startupSweep is unchanged and changes no kernel route; the kernel test requires no delete, replace or add after it. markStale changed: it now lists the routes of every source and keeps two sets, stale and hidden, in Ze's memory. It still sends VPP dumps alone. The removal under a hidden prefix is sent by the sweep of its instance, never while BGP defers. TestVPPStaleRouteOutlivesTheSelectionDeferral requires no ip_route_add_del_v2 while BGP defers. The single-polarity annotation is still right: no code path treats a stale entry differently. Limit: the VPP count starts after the writer opened.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L92) | unit/verify | mutant, verified |
| positive | [`TestVPPStaleRouteOutlivesTheSelectionDeferral`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_stale_sweep_test.go#L215) | unit/verify | mutant, verified |

### [`RFC4724-4.1-4`](#rfc4724-4.1-4)

To re-establish the session with its peer, the Restarting Speaker MUST set the "Restart State" bit in the Graceful Restart Capability of the OPEN message. (Section 4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment 2026-12-30, by reading; no test was run. RFC 4724 Section 4.1: "To re-establish the session with its peer, the Restarting Speaker MUST set the "Restart State" bit in the Graceful Restart Capability of the OPEN message." The bit no longer depends on the restart window. TestRFC4724OpenInsideTheRestartWindowSetsRestartState parses the OPEN with the window open, passed and absent and requires R set, Restart Time 120 and the tuple unchanged, so a bit tied to the window again, or to a planned restart alone, turns it red. TestRFC4724OpenOutsideTheRestartWindowClearsRestartState requires R clear on a cold start, so a bit set always turns it red. The bit ends for a peer once its session was Established (endRestartState, called by runOnce): Section 4.1 asks for it "To re-establish the session". The two grmarker tests prove the edit alone. Limit, outside the tests: a daemon with no database on disk cannot know that BGP ran before, and sends R clear after a restart.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSetRBitTimeGatePattern`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/grmarker/rfc4724_grmarker_test.go#L533) | unit/verify | mutant, verified |
| negative | [`TestRFC4724OpenOutsideTheRestartWindowClearsRestartState`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restart_state_test.go#L109) | unit/verify | mutant, verified |
| positive | [`TestSetRBitOnCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/grmarker/rfc4724_grmarker_test.go#L292) | unit/verify | mutant, verified |
| positive | [`TestRFC4724OpenInsideTheRestartWindowSetsRestartState`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restart_state_test.go#L67) | unit/verify | mutant, verified |

### [`RFC4724-4.1-5`](#rfc4724-4.1-5)

However, it MUST defer route selection for an address family until it either (a) receives the End-of-RIB marker from all its peers (excluding the ones with the "Restart State" bit set in the received capability and excluding the ones that do not advertise the graceful restart capability) or (b) the Selection_Deferral_Timer referred to below has expired. (Section 4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2027-01-02 after 742a1f4155, 5708888273 and 8493513473 (attribute tables), by reading; no test was run. RFC 4724 Section 4.1: "it MUST defer route selection for an address family until it either (a) receives the End-of-RIB marker from all its peers", with two exclusions, "or (b) the Selection_Deferral_Timer referred to below has expired." Only reconcileFlowSpecs moved: it reads extended communities through storage.Attributes. The isDeferred check still comes before the first rule of a family is collected. TestFlowSpecRuleIsNotPublishedWhileItsFamilyIsDeferred would fail without it: with ipv4/unicast released and ipv4/flow held it requires no event, still none after one of two End-of-RIB markers, and one rule after the second. The Loc-RIB test requires no route after one of two markers and after a duplicate, the route after the last, and the release at 45 and 90 seconds. The member tests cover both exclusions and a session that ends. None of these tests moved.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDynamicMemberUpDuringTheWaitIsWaitedFor`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_deferral_member_test.go#L65) | unit/verify | mutant, verified |
| negative | [`TestFlowSpecRuleIsNotPublishedWhileItsFamilyIsDeferred`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_flowspec_deferral_test.go#L31) | unit/verify | mutant, verified |
| negative | [`TestRFC4724RIBSelectionDeferralPerFamilyAndTimer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_selection_deferral_test.go#L96) | unit/verify | mutant, verified |
| negative | [`TestRFC4724SelectionDeferralTimerAndExclusions`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restarting_test.go#L34) | unit/verify | mutant, verified |
| positive | [`TestDynamicMemberUpDuringTheWaitIsWaitedFor`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_deferral_member_test.go#L64) | unit/verify | mutant, verified |
| positive | [`TestFlowSpecRuleIsNotPublishedWhileItsFamilyIsDeferred`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_flowspec_deferral_test.go#L30) | unit/verify | mutant, verified |
| positive | [`TestRFC4724RIBSelectionDeferralPerFamilyAndTimer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_selection_deferral_test.go#L95) | unit/verify | mutant, verified |
| positive | [`TestRFC4724SelectionDeferralTimerAndExclusions`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restarting_test.go#L33) | unit/verify | mutant, verified |

### [`RFC4724-4.1-6`](#rfc4724-4.1-6)

After the BGP speaker performs route selection, the forwarding state of the speaker MUST be updated and any previously marked stale information MUST be removed. (Section 4.1)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/plugins/fib/vpp/routesource.go::routeSource.readLeftovers moved. Independent re-judgement 2027-01-01 of the working tree, by reading; the judge ran no test. RFC 4724 Section 4.1: "After the BGP speaker performs route selection, the forwarding state of the speaker MUST be updated and any previously marked stale information MUST be removed." The earlier verdict missed one case: VPP lists a prefix only under the source that forwards it, so a leftover that another source hid was not marked and stayed for ever. Now newSweepSchedule runs sweepHiddenRoutes after sweepInstanceRoutes for each due instance: it asks VPP to remove Ze's own route under each hidden prefix that this run has not installed or removed since. TestVPPHiddenLeftoverGoesWithItsInstance runs the real schedule, batched or not, on a fake that hides routes as VPP does. It requires no removal before the sweep delay, then exactly the due removals, the leftover of the instance that still defers kept until that instance completes, the other owners' routes kept, and no forwarding by the leftover once the other route goes; the prefix announced again is the control and does forward. TestVPPHiddenLeftoverDeployment covers the same on a live VPP v26.06, where its caller reports a pass. For both writers the earlier tagged tests still keep the route refreshed after the completion, remove the other one at the replay answer and not before, and cover the bound without an answer and each instance alone. Limits: the tagged tests run over a mock of the kernel and of the VPP channel; a removal that VPP refuses or does not answer stays undone and is a doctor finding.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestReplayAnswerFollowsEveryEarlierChange`](https://github.com/ze-software/ze/blob/main/internal/component/sysrib/rfc4724_replay_answer_test.go#L28) | unit/verify | mutant, verified |
| negative | [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L94) | unit/verify | mutant, verified |
| negative | [`TestInstanceThatWaitedForNothingIsSweptAtSweepDelay`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_sweep_instance_test.go#L320) | unit/verify | mutant, verified |
| negative | [`TestSweepLeavesTheInstanceStillDeferred`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_sweep_instance_test.go#L206) | unit/verify | mutant, verified |
| negative | [`TestSweepWaitsForANamedInstanceAlone`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_sweep_instance_test.go#L247) | unit/verify | mutant, verified |
| negative | [`TestRouteRefreshedAfterTheCompletionIsNotSwept`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_sweep_replay_test.go#L89) | unit/verify | mutant, verified |
| negative | [`TestVPPHiddenLeftoverGoesWithItsInstance`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_hidden_leftover_test.go#L241) | unit/verify | mutant, verified |
| negative | [`TestVPPStaleRouteOutlivesTheSelectionDeferral`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_stale_sweep_test.go#L217) | unit/verify | mutant, verified |
| negative | [`TestVPPSweepsEachInstanceAlone`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_stale_sweep_test.go#L285) | unit/verify | mutant, verified |
| positive | [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L93) | unit/verify | mutant, verified |
| positive | [`TestShortBoundFedInstanceOutlastsItsFeeder`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_sweep_instance_test.go#L271) | unit/verify | mutant, verified |
| positive | [`TestSweepLeavesTheInstanceStillDeferred`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_sweep_instance_test.go#L205) | unit/verify | mutant, verified |
| positive | [`TestRouteRefreshedAfterTheCompletionIsNotSwept`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_sweep_replay_test.go#L88) | unit/verify | mutant, verified |
| positive | [`TestUnansweredReplayIsAskedAgainAndBounded`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_sweep_replay_test.go#L148) | unit/verify | mutant, verified |
| positive | [`TestVPPHiddenLeftoverGoesWithItsInstance`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_hidden_leftover_test.go#L240) | unit/verify | mutant, verified |
| positive | [`TestVPPStaleRouteOutlivesTheSelectionDeferral`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_stale_sweep_test.go#L216) | unit/verify | mutant, verified |
| positive | [`TestVPPStaleSweepIsBounded`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_stale_sweep_test.go#L242) | unit/verify | mutant, verified |
| positive | [`TestVPPSweepsEachInstanceAlone`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/vpp/rfc4724_stale_sweep_test.go#L286) | unit/verify | mutant, verified |

### [`RFC4724-4.1-7`](#rfc4724-4.1-7)

Once the initial update is complete for an address family (including the case that there is no routing update to send), the End-of-RIB marker MUST be sent. (Section 4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment 2026-12-30, by reading; no test was run. RFC 4724 Section 4.1: "Once the initial update is complete for an address family (including the case that there is no routing update to send), the End-of-RIB marker MUST be sent." TestRestartHoldEndsAfterSelectionComplete reads an empty wire after the last End-of-RIB of the neighbors, and after the bound, while the selection is not reported, and one IPv4 unicast marker once it is. TestMarkerWaitsForAnOwnerThatWaitsForItsSources reads the marker behind a route written at second 110 and after the report, never before. TestRFC4724EndOfRIBSentOnceTheInitialUpdateIsComplete reads the marker alone with nothing to send, and once behind the default route. A marker that precedes the routes, or that never comes, turns one of them red. An owner that never reports loses its wait after 150 seconds with a warning, which bounds the wait and is tested as such.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestIsEndOfRIBAnyFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L228) | unit/verify | not verified |
| negative | [`TestRFC4724EndOfRIBSentOnceTheInitialUpdateIsComplete`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_initial_update_eor_test.go#L44) | unit/verify | mutant, verified |
| negative | [`TestRestartHoldEndsAfterSelectionComplete`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_selection_hold_test.go#L89) | unit/verify | mutant, verified |
| negative | [`TestMarkerWaitsForAnOwnerThatWaitsForItsSources`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_slow_owner_marker_test.go#L21) | unit/verify | mutant, verified |
| positive | [`TestBuildEOR_IPv4Unicast`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L20) | unit/verify | not verified |
| positive | [`TestRFC4724EndOfRIBSentOnceTheInitialUpdateIsComplete`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_initial_update_eor_test.go#L42) | unit/verify | mutant, verified |
| positive | [`TestMarkerFollowsReplayReport`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_marker_first_routes_test.go#L102) | unit/verify | mutant, verified |
| positive | [`TestRestartHoldEndsAfterSelectionComplete`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_selection_hold_test.go#L87) | unit/verify | mutant, verified |
| positive | [`TestMarkerWaitsForAnOwnerThatWaitsForItsSources`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_slow_owner_marker_test.go#L19) | unit/verify | mutant, verified |

### [`RFC4724-4.1-8`](#rfc4724-4.1-8)

To put an upper bound on the amount of time a router defers its route selection, an implementation MUST support a (configurable) timer that imposes this upper bound. (Section 4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2026-12-31 of the working tree, by reading; no test was run. RFC 4724 Section 4.1: "an implementation MUST support a (configurable) timer that imposes this upper bound." arm, resume and releaseAll are unchanged. The bgp-rib test only gained waits for a settled release. Each wait moves the fake clock by one nanosecond at most, and the checks at 44 and 45 seconds, and at 89 and 90, still hold the release back one second before the bound and require the route at the bound. Zero arms nothing. A fixed, a longer or a missing timer turns the test red. Its two records are stale, because its body changed. Limit: the tagged tests hand the value to the timer themselves; the way from the max-delay leaf is held by untagged tests.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4724RIBSelectionDeferralPerFamilyAndTimer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_selection_deferral_test.go#L98) | unit/verify | mutant, verified |
| negative | [`TestRFC4724SelectionDeferralTimerAndExclusions`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restarting_test.go#L32) | unit/verify | mutant, verified |
| positive | [`TestRFC4724RIBSelectionDeferralPerFamilyAndTimer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_selection_deferral_test.go#L97) | unit/verify | mutant, verified |
| positive | [`TestRFC4724SelectionDeferralTimerAndExclusions`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restarting_test.go#L31) | unit/verify | mutant, verified |

### [`RFC4724-4.2-1`](#rfc4724-4.2-1)

In case it does not detect the termination of the old TCP session and still considers the BGP session as being established, it MUST treat the subsequent open connection from the peer as an indication of the termination of the old TCP session and act accordingly (when the Graceful Restart Capability has been received from the peer). (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-audit against RFC 4724 Sections 4.2 and 5 ('In case it does not detect the termination of the old TCP session and still considers the BGP session as being established, it MUST treat the subsequent open connection from the peer as an indication of the termination of the old TCP session and act accordingly (when the Graceful Restart Capability has been received from the peer)') after finishCollisionHandoff added a refuse-by-default comment above Session.CloseWithNotification (f49458370c) and rfc4724_collision_test.go updated its header path to standards/rfc/short/rfc4724.md. Zero code or test logic changed: detectCollision returns (true, true) when StateEstablished has peerAdvertisedGRFamilies() and (false, false) for absent or 0-family GR; finishCollisionHandoff silently closes the old TCP socket and retains the new one.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4724EstablishedGRCollisionClosesOldWithoutNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_collision_test.go#L97) | unit/verify | mutant, verified |
| positive | [`TestRFC4724EstablishedGRCollisionClosesOldWithoutNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_collision_test.go#L96) | unit/verify | mutant, verified |

### [`RFC4724-4.2-2`](#rfc4724-4.2-2)

"Acting accordingly" in this context means that the previous TCP session MUST be closed, and the new one retained. (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-audit against RFC 4724 Section 4.2 ('"Acting accordingly" in this context means that the previous TCP session MUST be closed, and the new one retained') after finishCollisionHandoff added a refuse-by-default comment above Session.CloseWithNotification (f49458370c) and rfc4724_collision_test.go updated its header path to standards/rfc/short/rfc4724.md. Zero code or test logic changed: positive subtest in TestRFC4724EstablishedGRCollisionClosesOldWithoutNotification proves 0 bytes / io.EOF on the old TCP socket and a retained readable/writable new socket in peer.inbound; negative subtest proves NOTIFICATION Cease/Connection Collision (6/7) on the new socket with oldSession.Conn() kept open when GR families are absent.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4724EstablishedGRCollisionClosesOldWithoutNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_collision_test.go#L99) | unit/verify | mutant, verified |
| positive | [`TestRFC4724EstablishedGRCollisionClosesOldWithoutNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_collision_test.go#L98) | unit/verify | mutant, verified |

### [`RFC4724-4.2-3`](#rfc4724-4.2-3)

When the Receiving Speaker detects termination of the TCP session for a BGP session with a peer that has advertised the Graceful Restart Capability, it MUST retain the routes received from the peer for all the address families that were previously received in the Graceful Restart Capability and MUST mark them as stale routing information. (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment 2026-12-30, by reading; no test was run. RFC 4724 Section 4.2: "it MUST retain the routes received from the peer for all the address families that were previously received in the Graceful Restart Capability and MUST mark them as stale routing information." TestRFC4724SessionDownRetainsAndMarksRoutesStale reads both advertised families stale in the real RIB, and a family the capability did not list as gone. The three TestDownRetainsAQueuedRoute tests lose the session while the last UPDATE waits in bgp-rib's queue and read that route retained at level 1, with no withdrawal at the client: a retention that overtakes the UPDATE turns them red. The two .ci tests show retention after a TCP loss and none after a NOTIFICATION. markPhysicalSourceCommand now also marks copies that stand behind the source and keeps the time of the loss; the routes it marks are as before. When bgp-rib refuses or does not answer the retention within its limit, nothing is retained and the error is reported.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestGRStateManagerNoGRCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L297) | unit/verify | mutant, verified |
| negative | [`TestRFC4724SessionDownWithoutCapabilityRetainsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_retention_test.go#L97) | unit/verify | mutant, verified |
| negative | [`gr-notification-retains-no-route.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/gr-notification-retains-no-route.ci#L5) | functional/verify | revert, verified |
| positive | [`TestGRStateManagerRouteRetention`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L42) | unit/verify | mutant, verified |
| positive | [`TestRFC4724RetentionCoversEveryAdvertisedFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_retention_test.go#L167) | unit/verify | mutant, verified |
| positive | [`TestRFC4724SessionDownRetainsAndMarksRoutesStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_retention_test.go#L69) | unit/verify | mutant, verified |
| positive | [`TestDownRetainsAQueuedRouteForAReflectorClient`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_down_queued_update_test.go#L72) | unit/verify | mutant, verified |
| positive | [`TestDownRetainsAQueuedRouteForARouteServerClient`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_down_queued_update_test.go#L62) | unit/verify | mutant, verified |
| positive | [`TestDownRetainsAQueuedRouteForAnOrdinaryClient`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_down_queued_update_test.go#L50) | unit/verify | mutant, verified |
| positive | [`gr-retained-count-on-tcp-loss.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/gr-retained-count-on-tcp-loss.ci#L5) | functional/verify | revert, verified |

### [`RFC4724-4.2-4`](#rfc4724-4.2-4)

To deal with possible consecutive restarts, a route (from the peer) previously marked as stale MUST be deleted. (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment 2026-12-30, by reading; no test was run. RFC 4724 Section 4.2: "To deal with possible consecutive restarts, a route (from the peer) previously marked as stale MUST be deleted." onSessionDownPlan also ends the End-of-RIB wait of the earlier return now; its conventional path still sets purgeAllPrevious, and handleStructuredState sends that purge before the new retention. Both tests in rfc4724_consecutive_test.go lose the session twice and read the real RIB: the route not sent again is gone, and the one sent again is stale at level 1. No purge, or a purge after the new marks, turns them red. A family in a running long-lived period is kept, as RFC 9494 Section 4.2 prescribes.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestGRConsecutiveRestartClearsPriorStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L286) | unit/verify | not verified |
| negative | [`TestRFC4724ConsecutiveRestartDeletesBeforeMarking`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_consecutive_test.go#L51) | unit/verify | mutant, verified |
| positive | [`TestGRConsecutiveRestartClearsPriorStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L272) | unit/verify | not verified |
| positive | [`TestRFC4724ConsecutiveRestartDeletesThePreviouslyStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_consecutive_test.go#L40) | unit/verify | mutant, verified |

### [`RFC4724-4.2-5`](#rfc4724-4.2-5)

The router MUST NOT differentiate between stale and other routing information during forwarding. (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment 2026-12-30, by reading; no test was run. RFC 4724 Section 4.2: "The router MUST NOT differentiate between stale and other routing information during forwarding." New unit TestRFC4724ElectionRanksRetainedRoute asks for the routes of a client while the source of one is down: at stale level 1 it comes first with the higher LOCAL_PREF and second with the lower one. Leaving a retained route out, or ranking level 1 below a fresh route, turns it red. TestComparePair_GRStaleCompetesNormally and TestRFC4724GRStaleRouteIsDecidedByItsAttributesAlone hold the same in SelectBest, ties included, so a preference for or against a stale route turns one of them red. The proof is at the election, whose answer the forwarding plane is given; the Loc-RIB, sysrib and fib-kernel hold no Receiving Speaker stale level.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4724GRStaleRouteIsDecidedByItsAttributesAlone`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_stale_forwarding_test.go#L27) | unit/verify | mutant, verified |
| positive | [`TestComparePair_GRStaleCompetesNormally`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/bestpath_test.go#L853) | unit/verify | mutant, verified |
| positive | [`TestRFC4724ElectionRanksRetainedRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_election_retained_test.go#L53) | unit/verify | mutant, verified |

### [`RFC4724-4.2-6`](#rfc4724-4.2-6)

In re-establishing the session, the "Restart State" bit in the Graceful Restart Capability of the OPEN message sent by the Receiving Speaker MUST NOT be set unless the Receiving Speaker has restarted. (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment 2026-12-30, by reading; no test was run. RFC 4724 Section 4.2: "the "Restart State" bit in the Graceful Restart Capability of the OPEN message sent by the Receiving Speaker MUST NOT be set unless the Receiving Speaker has restarted." TestRFC4724OpenOutsideTheRestartWindowClearsRestartState parses the OPEN and requires R clear on a cold start, with a passed deadline and no restart, and after endRestartState ran for the peer although the window is still open. A bit set always, or kept after the peer was back, turns it red. TestRFC4724OpenInsideTheRestartWindowSetsRestartState shows the exception: R is set after a restart. The two grmarker tests prove that the edit works on a copy and are support only.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSetRBitOnCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/grmarker/rfc4724_grmarker_test.go#L296) | unit/verify | mutant, verified |
| negative | [`TestRFC4724OpenInsideTheRestartWindowSetsRestartState`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restart_state_test.go#L68) | unit/verify | mutant, verified |
| positive | [`TestSetRBitTimeGatePattern`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/grmarker/rfc4724_grmarker_test.go#L531) | unit/verify | mutant, verified |
| positive | [`TestRFC4724OpenOutsideTheRestartWindowClearsRestartState`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restart_state_test.go#L108) | unit/verify | mutant, verified |

### [`RFC4724-4.2-7`](#rfc4724-4.2-7)

If the session does not get re-established within the "Restart Time" that the peer advertised previously, the Receiving Speaker MUST delete all the stale routes from the peer that it is retaining. (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment 2026-12-30, by reading; no test was run. RFC 4724 Section 4.2: "If the session does not get re-established within the "Restart Time" that the peer advertised previously, the Receiving Speaker MUST delete all the stale routes from the peer that it is retaining." The return of the session now also starts the wait for End-of-RIB; the Restart Time timer is stopped there as before. TestRFC4724RestartTimeExpiryDeletesTheStaleRoutes requires release-routes once one second passed, and TestRFC4724ZeroRestartTimeExpiresAfterStaleMarking reads the route gone from the real RIB on both event paths. TestRFC4724ReestablishedWithinRestartTimeKeepsTheRoutes requires the two new marks and nothing else for twice the Restart Time after a return. A timer that deletes nothing, or that survives the return, turns one of them red.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestGRStateManagerReconnectWithFBit`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L105) | unit/verify | not verified |
| negative | [`TestGRStateManagerRestartExpiryAfterReconnect`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L428) | unit/verify | mutant, verified |
| negative | [`TestGRStateManagerRestartExpiryRejectsOldCycle`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L379) | unit/verify | mutant, verified |
| negative | [`TestRFC4724ReestablishedWithinRestartTimeKeepsTheRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L163) | unit/verify | mutant, verified |
| positive | [`TestGRStateManagerTimerExpiry`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L67) | unit/verify | mutant, verified |
| positive | [`TestRFC4724RestartTimeExpiryDeletesTheStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L144) | unit/verify | mutant, verified |
| positive | [`TestRFC4724ZeroRestartTimeExpiresAfterStaleMarking`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_retention_test.go#L115) | unit/verify | mutant, verified |

### [`RFC4724-4.2-8`](#rfc4724-4.2-8)

Once the session is re-established, if the "Forwarding State" bit for a specific address family is not set in the newly received Graceful Restart Capability, or if a specific address family is not included in the newly received Graceful Restart Capability, or if the Graceful Restart Capability is not received in the re-established session at all, then the Receiving Speaker MUST immediately remove all the stale routes from the peer that it is retaining for that address family. (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment 2026-12-30, by reading; no test was run. RFC 4724 Section 4.2: when the F bit of a family is clear in the new capability, the family is missing from it, or no Graceful Restart Capability is received, "the Receiving Speaker MUST immediately remove all the stale routes from the peer that it is retaining for that address family." reconnectKeepsFamily keeps a family only when the new capability lists it with F set. TestRFC4724ReestablishedWithoutForwardingStatePurgesTheFamily matches the exact commands for the three triggers from a received OPEN, and requires that the other family is only marked again; the structured path is held for the missing capability. The negatives require no purge with F set for both families. Limit: the tagged tests read the commands and not the RIB; untagged tests of bgp-rib prove what the command removes. A code 64 with no tuple takes the branch of the omitted family and has no case of its own.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestGRStateManagerReconnectWithFBit`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L102) | unit/verify | not verified |
| negative | [`TestRFC4724ReestablishedWithForwardingStateKeepsTheRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L239) | unit/verify | mutant, verified |
| positive | [`TestGRStateManagerReconnectFBitZero`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L143) | unit/verify | not verified |
| positive | [`TestRFC4724ReestablishedWithoutCapabilityPurgesOnTheStructuredPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_capability_absent_test.go#L32) | unit/verify | mutant, verified |
| positive | [`TestRFC4724ReestablishedWithoutForwardingStatePurgesTheFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L192) | unit/verify | mutant, verified |

### [`RFC4724-4.2-9`](#rfc4724-4.2-9)

The Receiving Speaker MUST send the End-of-RIB marker once it completes the initial update for an address family (including the case that it has no routes to send) to the peer. (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment 2026-12-30, by reading; no test was run. RFC 4724 Section 4.2: "The Receiving Speaker MUST send the End-of-RIB marker once it completes the initial update for an address family (including the case that it has no routes to send) to the peer." TestMarkerFollowsReplayReport reads one marker on the session of a neighbor that came back, after both owners reported again, and none before the last report. TestInitialSyncEORReachesTheSilentFamilyToo reads the marker of the family with no route, and TestRFC4724EndOfRIBNotSentBeforeTheInitialUpdateCompletes an empty wire while the initial update is not complete. TestBuildEOR_IPv4Unicast and its negative prove the encoding only.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestIsEndOfRIBAnyFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L229) | unit/verify | not verified |
| negative | [`TestRFC4724EndOfRIBNotSentBeforeTheInitialUpdateCompletes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_reactor_b_test.go#L24) | unit/verify | mutant, verified |
| positive | [`TestBuildEOR_IPv4Unicast`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L22) | unit/verify | mutant, verified |
| positive | [`TestInitialSyncEORReachesTheSilentFamilyToo`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L117) | unit/verify | not verified |
| positive | [`TestMarkerFollowsReplayReport`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_marker_first_routes_test.go#L100) | unit/verify | mutant, verified |

### [`RFC4724-4.2-10`](#rfc4724-4.2-10)

The Receiving Speaker MUST replace the stale routes by the routing updates received from the peer. (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment 2026-12-30, by reading; no test was run. RFC 4724 Section 4.2: "The Receiving Speaker MUST replace the stale routes by the routing updates received from the peer." TestEndOfRIBPurgeKeepsAQueuedResentRoute drives a returned neighbor over real sessions, with bgp-rib in the daemon and on a connection of its own. The neighbor sends one of two stale routes again and its End-of-RIB while the UPDATE waits in bgp-rib's queue. The route ends fresh in bgp-rib and the client reads no withdrawal of it, so a purge that overtakes the UPDATE turns it red. In the store, an insert over a stale prefix clears the level, and a stale prefix that was not sent again keeps it.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestFamilyRIB_InsertNewDuringStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/storage/rfc4724_stale_test.go#L179) | unit/verify | mutant, verified |
| positive | [`TestFamilyRIB_InsertClearsStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/storage/rfc4724_stale_test.go#L147) | unit/verify | mutant, verified |
| positive | [`TestEndOfRIBPurgeKeepsAQueuedResentRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_purge_queued_update_test.go#L77) | unit/verify | mutant, verified |

### [`RFC4724-4.2-11`](#rfc4724-4.2-11)

Once the End-of-RIB marker for an address family is received from the peer, it MUST immediately remove any routes from the peer that are still marked as stale for that address family. (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment 2026-12-30, by reading; no test was run. RFC 4724 Section 4.2: "Once the End-of-RIB marker for an address family is received from the peer, it MUST immediately remove any routes from the peer that are still marked as stale for that address family." handleEOREvent sends the purge through endStaleFamilies now, before it returns, and the engine runs it behind the UPDATEs that came before the marker. TestRFC4724EndOfRIBRemovesThatFamilysStaleRoutes and TestRFC4724EndOfRIBLeavesOtherFamiliesStale match the exact command, for that family alone, and none for a family that is not retained. TestEndOfRIBPurgeKeepsAQueuedResentRoute reads the route that was not sent again gone from the real RIB and withdrawn at the client over a real session, and TestRFC9494ConsecutiveRestartEORDeletesEveryConnectionsStaleRoutes the routes of two earlier connections gone.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestGRStateManagerEORForNonGRPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L314) | unit/verify | not verified |
| negative | [`TestRFC4724EndOfRIBLeavesOtherFamiliesStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L114) | unit/verify | mutant, verified |
| positive | [`TestGRStateManagerEORPurge`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L185) | unit/verify | not verified |
| positive | [`TestRFC4724EndOfRIBRemovesThatFamilysStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L91) | unit/verify | mutant, verified |
| positive | [`TestRFC9494ConsecutiveRestartEORDeletesEveryConnectionsStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_rib_test.go#L234) | unit/verify | mutant, verified |
| positive | [`TestEndOfRIBPurgeKeepsAQueuedResentRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_purge_queued_update_test.go#L78) | unit/verify | mutant, verified |

### [`RFC4724-4-4`](#rfc4724-4-4)

A BGP speaker MAY advertise the Graceful Restart Capability for an address family to its peer if it has the ability to preserve its forwarding state for the address family when BGP restarts. (Section 4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-audit against RFC 4724 Section 4 ('A BGP speaker MAY advertise the Graceful Restart Capability for an address family to its peer if it has the ability to preserve its forwarding state for the address family when BGP restarts') after moving code-64 parameters into graceful-restart > short-lived. parseGRCapValue (gr_capability.go) emits '0000' when short-lived is absent, and when short-lived is present lists carried session families (or short-lived > family subset) gated by family.LookupFamily and nlrisplit.Supported(fam) with F-bit clear at config time (restartFlagsFor sets F on restart). All 4 tagged tests drive the full production config chain (LoadConfig -> ToPluginMap -> ExtractConfigSubtree -> refuseUncarriedGRFamilies -> extractGRCapabilities): positives TestRFC4724GRCapabilityListsTheFamiliesOfTheSession ('012c0001010000020100') and TestRFC4724GRCapabilityKeepsEveryFamilyTheRIBStores ('00780001850000010100', empty warnings); negatives TestRFC4724GRCapabilityClaimsNoFamilyItDoesNotCarry ('007800020100', no uncarried ipv4 tuple, F=0) and TestRFC4724GRCapabilityOmitsAFamilyNoRIBStores (runtime ipv4/rib-less SAFI 241 with !nlrisplit.Supported omitted with Warn naming peer and family, yielding '007800010100' for session list and '0078' for configured list naming only it). All 4 units carry current parseGRCapValue revert records (producer-sha a3291e8e472c81e7) in rfc/discrimination/rfc4724/RFC4724-4-4.json.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4724GRCapabilityClaimsNoFamilyItDoesNotCarry`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_gr_capability_test.go#L128) | unit/verify | mutant, verified |
| negative | [`TestRFC4724GRCapabilityOmitsAFamilyNoRIBStores`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_rib_families_test.go#L60) | unit/verify | mutant, verified |
| positive | [`TestRFC4724GRCapabilityListsTheFamiliesOfTheSession`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_gr_capability_test.go#L101) | unit/verify | mutant, verified |
| positive | [`TestRFC4724GRCapabilityKeepsEveryFamilyTheRIBStores`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_rib_families_test.go#L93) | unit/verify | mutant, verified |

### [`RFC4724-4.2-13`](#rfc4724-4.2-13)

To put an upper bound on the amount of time a router retains the stale routes, an implementation MAY support a (configurable) timer that imposes this upper bound. (Section 4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEndOfRIBWaitEndsStaleRoutesAfterReturn`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_end_of_rib_wait_test.go#L100) | unit/verify | mutant, verified |
| positive | [`TestEndOfRIBWaitEndsStaleRoutesAfterReturn`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_end_of_rib_wait_test.go#L99) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-21 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc4724.txt |
| Source fingerprint | 2941f918826e837a |
| Record | standards/rfc/extraction/rfc4724.json |
| Mapped sentences | 25 |
| Declined as scope | 3 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | reviewed | not stated |
| `1` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `3` | not stated | 5 | reviewed | not stated |
| `4` | not stated | 3 | reviewed | not stated |
| `4.1` | not stated | 7 | reviewed | not stated |
| `4.2` | not stated | 11 | reviewed | not stated |
| `5` | not stated | 2 | reviewed | not stated |
| `6` | not stated | 0 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |
| `8` | not stated | 0 | reviewed | not stated |
| `9` | not stated | 0 | reviewed | not stated |
| `10` | not stated | 0 | reviewed | not stated |
| `10.1` | not stated | 0 | reviewed | not stated |
| `10.2` | not stated | 0 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `4:3` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | A pointer sentence that hands the reader to sections 4.1 and 4.2. It adds no obligation of its own; the procedures it promises are the sites in those two sections. | The following sections detail the procedures that MUST be followed by the Restarting Speaker as well as the Receiving Speaker once the Restarting Speaker restarts. |
| `5:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | The quoted [BGP-4] sentence that section 5 removes. It sits under 'Replace this text:' and the next site carries the replacement, so this is the text RFC 4724 deletes rather than an obligation it imposes. | In response to an indication that the TCP connection is successfully established (Event 16 or Event 17), the second connection SHALL be tracked until it sends an OPEN message. |
| `5:2` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | The replacement keeps [BGP-4] Section 8.2.2's own collision handling for the case the Graceful Restart Capability was not received; section 5 opens 'The specific state machine modifications to [BGP-4], Section 8.2.2, are as follows.' RFC 4724 adds only the guard. The branch it does add, where the capability WAS received, is recorded as RFC4724-4.2-1 and RFC4724-4.2-2. | with If the Graceful Restart Capability with one or more AFIs/SAFIs has not been received for the session, then in response to an indication that a TCP connection is successfully established (Event 16 or Event 17), the second connection SHALL be tracked until it sends an OPEN message. |

## Superseded

No document obsoletes RFC 4724, so its obligations are stated where they were written.
