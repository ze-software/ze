# RFC 4724 - Graceful Restart Mechanism for BGP

Graceful Restart. Every requirement listed for RFC 4724, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 24 | of 26 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 2 | of 26 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 26 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 26 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 0 | of 26 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Tests shown to detect a fault | 75 | 75 of 102 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test, its stated claim, and the relevant code are checked against the saved record for changes; the deliberate fault is not run again. Having both positive and negative tests verifies a requirement only after both tests have been shown to detect a fault |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 26 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 26 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 26 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified: it is OS verified once a tagged test checks that layer's behavior on the state Ze installs, with a recorded break, and an OS testing gap until then |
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
| Partial test coverage | ok | green at zero, RED above it: testing one clause does not verify the whole requirement |
| Declared gap or no test | ok | green at zero, RED above it: a binding obligation that nothing shows Ze meets is owed, whether or not a reason is stated |
| Not applicable | neutral | no color: an obligation that never bound Ze is neither an achievement nor a failure, and counting it either way would be a claim |
| Met below Ze | neutral | no color: an obligation met below Ze is neither a test Ze wrote nor work Ze owes, and the two green counts above are what says how much Ze's own tests verify |
| Optional feature declined | neutral | no color: an obligation whose condition Ze never meets is neither an achievement nor a failure. The absent FEATURE is disclosed on the RFC's own status row, as an implementation gap a later scope decision can revisit |
| Linux cannot do this | neutral | neutral at every value: an evidenced platform limit is neither test verification nor a scope exemption |
| Tests shown to detect a fault | ok | green at every value: these tests have been shown to detect a deliberate fault. This card counts individual tests separately, so its total cannot be added to the requirement counts above |
| Audit verdicts | warn | RED on the first weak, wrong or unimplemented verdict, amber while a verdict is no longer current or a mandatory requirement is unreviewed, green when every one is judged sound and current |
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
| Test tags | 102 |
| Tests linked to requirements | 102 |
| Recorded audit verdicts | 25 |
| Fault test records | 75 |
| Summary | `standards/rfc/short/rfc4724.md` |
| Requirement table | `standards/rfc/requirements/rfc4724.md` |
| RFC text | `standards/rfc/full/rfc4724.txt` |

## Automatic checks

Included in automatic checks: Graceful Restart Mechanism for BGP (RFC 4724): all 26 MUST-level requirements are implemented and proven across internal/component/bgp (GR capability advertise/negotiate, Restart-State/Forwarding-State bits, End-of-RIB send/detect, Receiving Speaker stale retention/expiry/purge, GR Established collision override without NOTIFICATION, and Restarting Speaker per-family route selection deferral + configurable Selection_Deferral_Timer) and internal/plugins/fib/kernel (Restarting Speaker forwarding-state preservation, stale marking, non-differentiation during forwarding, and post-selection update and stale removal).

## Published support status

**Area:** Graceful Restart

**Test verification:** 26 of 26 MUST proven

**Evidence:** interop 1, functional 1, unit 24

**Unmet:** -


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 24 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 2 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **26** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (24):** [`RFC4724-3-2`](#rfc4724-3-2), [`RFC4724-3-3`](#rfc4724-3-3), [`RFC4724-3-4`](#rfc4724-3-4), [`RFC4724-3-5`](#rfc4724-3-5), [`RFC4724-4-1`](#rfc4724-4-1), [`RFC4724-4-2`](#rfc4724-4-2), [`RFC4724-4.1-1`](#rfc4724-4.1-1), [`RFC4724-4.1-2`](#rfc4724-4.1-2), [`RFC4724-4.1-4`](#rfc4724-4.1-4), [`RFC4724-4.1-5`](#rfc4724-4.1-5), [`RFC4724-4.1-6`](#rfc4724-4.1-6), [`RFC4724-4.1-7`](#rfc4724-4.1-7), [`RFC4724-4.1-8`](#rfc4724-4.1-8), [`RFC4724-4.2-1`](#rfc4724-4.2-1), [`RFC4724-4.2-2`](#rfc4724-4.2-2), [`RFC4724-4.2-3`](#rfc4724-4.2-3), [`RFC4724-4.2-4`](#rfc4724-4.2-4), [`RFC4724-4.2-5`](#rfc4724-4.2-5), [`RFC4724-4.2-6`](#rfc4724-4.2-6), [`RFC4724-4.2-7`](#rfc4724-4.2-7), [`RFC4724-4.2-8`](#rfc4724-4.2-8), [`RFC4724-4.2-9`](#rfc4724-4.2-9), [`RFC4724-4.2-10`](#rfc4724-4.2-10), [`RFC4724-4.2-11`](#rfc4724-4.2-11)

**Annotated (including scoped evidence) (2):** [`RFC4724-3-1`](#rfc4724-3-1), [`RFC4724-4.1-3`](#rfc4724-4.1-3)

## Figures

- **MUST bar**: Ze verified 26
- **Overview bar**: Ze MUST verified 26, SHOULD verified 1, Not assessed 4

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | complete |
| MUST rows | 26 |
| MUST rows kept (the MUST bar) | 26 |
| Ze verified | 26 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 0 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 5 |
| SHOULD verified | 1 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 4 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. Behavior provided by the operating system or a library is OS verified when a test checks it using the settings Ze installs and has also been shown to detect a deliberate fault; until then, it is an OS testing gap. Tests awaiting verification counts requirements a tagged test covers that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc4724.json](../../../data/rfc/rfc4724.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC4724-3-1` | A BGP speaker MUST NOT include more than one instance of the Graceful Restart Capability in the capability advertisement (Section 3) | MUST | 3 | **positive:** `unit/verify` [`TestExtractGRCapabilities_CapabilityDecl`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_test.go#L125). **negative:** no negative test. **{single-polarity}:** ze's GR sender emits exactly one code-64 declaration per peer (internal/component/bgp/plugins/gr/gr.go:703 extractGRCapabilities appends one CapabilityDecl per peer) and the encoder writes a single TLV (internal/core/bgp/capability/capability.go:553 WriteTo); there is no code path that emits two instances, so the more-than-one case cannot be constructed to test negatively |
| `RFC4724-3-2` | The remaining bits are reserved and MUST be set to zero by the sender and ignored by the receiver. (Section 3) | MUST | 3 | **positive:** `unit/verify` [`TestGracefulRestartEncodeReservedBits`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L478). **positive:** `unit/verify` [`TestRFC4724ReceiverIgnoresReservedRestartFlags`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc4724_reserved_bits_test.go#L53). **negative:** `unit/verify` [`TestGracefulRestartEncodeReservedBits`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L489). **negative:** `unit/verify` [`TestRFC4724ReceiverIgnoresReservedRestartFlags`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc4724_reserved_bits_test.go#L54) |
| `RFC4724-3-3` | The remaining bits are reserved and MUST be set to zero by the sender and ignored by the receiver. (Section 3) | MUST | 3 | **positive:** `unit/verify` [`TestGracefulRestartEncodeReservedBits`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L484). **positive:** `unit/verify` [`TestRFC4724ReceiverIgnoresReservedAddressFamilyFlags`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc4724_reserved_bits_test.go#L73). **negative:** `unit/verify` [`TestGracefulRestartEncodeReservedBits`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L498). **negative:** `unit/verify` [`TestRFC4724ReceiverIgnoresReservedAddressFamilyFlags`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc4724_reserved_bits_test.go#L74) |
| `RFC4724-3-4` | If more than one instance of the Graceful Restart Capability is carried in the capability advertisement, the receiver of the advertisement MUST ignore all but the last instance of the Graceful Restart Capability. (Section 3) | MUST | 3 | **positive:** `unit/verify` [`TestNegotiateGracefulRestartLastInstance`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/negotiated_test.go#L62). **negative:** `unit/verify` [`TestNegotiateGracefulRestartLastInstance`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/negotiated_test.go#L70) |
| `RFC4724-3-5` | When set (value 1), this bit indicates that the BGP speaker has restarted, and its peer MUST NOT wait for the End-of-RIB marker from the speaker before advertising routing information to the speaker. (Section 3) | MUST NOT | 3 | **positive:** `unit/verify` [`TestRFC4724PeerRestartStateBitDoesNotDelayInitialRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_rbit_no_wait_test.go#L34). **positive:** `unit/verify` [`TestRFC4724RestartStateBitPeerIsNotWaitedForUnderUpdateDelay`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_rbit_update_delay_test.go#L121). **negative:** `unit/verify` [`TestRFC4724PeerRestartStateBitDoesNotDelayInitialRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_rbit_no_wait_test.go#L38). **negative:** `unit/verify` [`TestRFC4724RestartStateBitClearPeerIsWaitedForUnderUpdateDelay`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_rbit_update_delay_test.go#L158) |
| `RFC4724-4-1` | The End-of-RIB marker MUST be sent by a BGP speaker to its peer once it completes the initial routing update (including the case when there is no update to send) for an address family after the BGP session is established. (Section 4) | MUST | 4 | **positive:** `unit/verify` [`TestBuildEOR_IPv4Unicast`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L16). **positive:** `unit/verify` [`TestInitialSyncEORReachesTheSilentFamilyToo`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L112). **positive:** `unit/verify` [`TestInitialSyncEORSentWhenNeitherSideDeclaredAFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L780). **positive:** `unit/verify` [`TestInitialSyncMarkerWaitsForNoProcess`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L813). **positive:** `unit/verify` [`TestInitialSyncShutsTheQueueGateAndFreesTheRailsWithTheMarker`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L357). **positive:** `unit/verify` [`TestPredecessorSyncWritesNothingOnSuccessor`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_rapid_reconnect_test.go#L95). **positive:** `unit/verify` [`TestRoutePushingBindingsCountBothRails`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L449). **negative:** `unit/verify` [`TestIsEndOfRIBAnyFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L224). **negative:** `unit/verify` [`TestRFC4724EndOfRIBNotSentBeforeTheInitialUpdateCompletes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_reactor_b_test.go#L23). **positive:** `interop/nightly` [`checkNoFamilyEndOfRIB`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L1286) |
| `RFC4724-4-2` | It is noted that the normal BGP procedures MUST be followed when the TCP session terminates due to the sending or receiving of a BGP NOTIFICATION message. (Section 4) | MUST | 4 | **positive:** `unit/verify` [`TestGRStateManagerNotificationBypass`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L220). **positive:** `unit/verify` [`TestPeerCloseNamesTheNotificationTheNeighborSent`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_close_test.go#L46). **positive:** `unit/verify` [`TestRFC4724NotificationCloseRetainsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_close_reason_test.go#L25). **negative:** `unit/verify` [`TestGRStateManagerRouteRetention`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L46). **negative:** `unit/verify` [`TestPeerCloseNamesTheTransportLoss`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_close_test.go#L74). **negative:** `unit/verify` [`TestRFC4724TransportCloseRetains`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_close_reason_test.go#L47) |
| `RFC4724-4.1-1` | When the Restarting Speaker restarts, it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB (Section 4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L87). **negative:** `unit/verify` [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L88) |
| `RFC4724-4.1-2` | When the Restarting Speaker restarts, it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB and MUST mark them as stale. (Section 4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L89). **negative:** `unit/verify` [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L90) |
| `RFC4724-4.1-3` | It MUST NOT differentiate between stale and other information during forwarding. (Section 4.1) | MUST NOT | 4.1 | **positive:** `unit/verify` [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L91). **negative:** no negative test. **{single-polarity}:** fib-kernel's startupSweep (internal/plugins/fib/kernel/fibkernel.go) retains every surviving kernel route in place with zero backend modifications, replacements, or metric downgrades, so stale routes forward identically to fresh routes with no code path that differentiates stale forwarding entries |
| `RFC4724-4.1-4` | To re-establish the session with its peer, the Restarting Speaker MUST set the "Restart State" bit in the Graceful Restart Capability of the OPEN message. (Section 4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestRFC4724OpenInsideTheRestartWindowSetsRestartState`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restart_state_test.go#L65). **positive:** `unit/verify` [`TestSetRBitOnCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/grmarker/rfc4724_grmarker_test.go#L275). **negative:** `unit/verify` [`TestRFC4724OpenOutsideTheRestartWindowClearsRestartState`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restart_state_test.go#L87). **negative:** `unit/verify` [`TestSetRBitTimeGatePattern`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/grmarker/rfc4724_grmarker_test.go#L517) |
| `RFC4724-4.1-5` | However, it MUST defer route selection for an address family until it either (a) receives the End-of-RIB marker from all its peers (excluding the ones with the "Restart State" bit set in the received capability and excluding the ones that do not advertise the graceful restart capability) or (b) the Selection_Deferral_Timer referred to below has expired. (Section 4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestRFC4724RIBSelectionDeferralPerFamilyAndTimer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_selection_deferral_test.go#L89). **positive:** `unit/verify` [`TestRFC4724SelectionDeferralTimerAndExclusions`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restarting_test.go#L33). **negative:** `unit/verify` [`TestRFC4724RIBSelectionDeferralPerFamilyAndTimer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_selection_deferral_test.go#L90). **negative:** `unit/verify` [`TestRFC4724SelectionDeferralTimerAndExclusions`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restarting_test.go#L34) |
| `RFC4724-4.1-6` | After the BGP speaker performs route selection, the forwarding state of the speaker MUST be updated and any previously marked stale information MUST be removed. (Section 4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L92). **negative:** `unit/verify` [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L93) |
| `RFC4724-4.1-7` | Once the initial update is complete for an address family (including the case that there is no routing update to send), the End-of-RIB marker MUST be sent. (Section 4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestBuildEOR_IPv4Unicast`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L20). **positive:** `unit/verify` [`TestRFC4724EndOfRIBSentOnceTheInitialUpdateIsComplete`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_initial_update_eor_test.go#L42). **negative:** `unit/verify` [`TestIsEndOfRIBAnyFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L228). **negative:** `unit/verify` [`TestRFC4724EndOfRIBSentOnceTheInitialUpdateIsComplete`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_initial_update_eor_test.go#L44) |
| `RFC4724-4.1-8` | To put an upper bound on the amount of time a router defers its route selection, an implementation MUST support a (configurable) timer that imposes this upper bound. (Section 4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestRFC4724RIBSelectionDeferralPerFamilyAndTimer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_selection_deferral_test.go#L91). **positive:** `unit/verify` [`TestRFC4724SelectionDeferralTimerAndExclusions`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restarting_test.go#L31). **negative:** `unit/verify` [`TestRFC4724RIBSelectionDeferralPerFamilyAndTimer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_selection_deferral_test.go#L92). **negative:** `unit/verify` [`TestRFC4724SelectionDeferralTimerAndExclusions`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restarting_test.go#L32) |
| `RFC4724-4.2-1` | In case it does not detect the termination of the old TCP session and still considers the BGP session as being established, it MUST treat the subsequent open connection from the peer as an indication of the termination of the old TCP session and act accordingly (when the Graceful Restart Capability has been received from the peer). (Section 4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC4724EstablishedGRCollisionClosesOldWithoutNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_collision_test.go#L96). **negative:** `unit/verify` [`TestRFC4724EstablishedGRCollisionClosesOldWithoutNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_collision_test.go#L97) |
| `RFC4724-4.2-2` | "Acting accordingly" in this context means that the previous TCP session MUST be closed, and the new one retained. (Section 4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC4724EstablishedGRCollisionClosesOldWithoutNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_collision_test.go#L98). **negative:** `unit/verify` [`TestRFC4724EstablishedGRCollisionClosesOldWithoutNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_collision_test.go#L99) |
| `RFC4724-4.2-3` | When the Receiving Speaker detects termination of the TCP session for a BGP session with a peer that has advertised the Graceful Restart Capability, it MUST retain the routes received from the peer for all the address families that were previously received in the Graceful Restart Capability and MUST mark them as stale routing information. (Section 4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestGRStateManagerRouteRetention`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L42). **positive:** `unit/verify` [`TestRFC4724RetentionCoversEveryAdvertisedFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_retention_test.go#L167). **positive:** `unit/verify` [`TestRFC4724SessionDownRetainsAndMarksRoutesStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_retention_test.go#L69). **negative:** `unit/verify` [`TestGRStateManagerNoGRCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L297). **negative:** `unit/verify` [`TestRFC4724SessionDownWithoutCapabilityRetainsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_retention_test.go#L97). **positive:** `functional/verify` [`gr-retained-count-on-tcp-loss.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/gr-retained-count-on-tcp-loss.ci#L5). **negative:** `functional/verify` [`gr-notification-retains-no-route.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/gr-notification-retains-no-route.ci#L5) |
| `RFC4724-4.2-4` | To deal with possible consecutive restarts, a route (from the peer) previously marked as stale MUST be deleted. (Section 4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestGRConsecutiveRestartClearsPriorStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L272). **positive:** `unit/verify` [`TestRFC4724ConsecutiveRestartDeletesThePreviouslyStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_consecutive_test.go#L40). **negative:** `unit/verify` [`TestGRConsecutiveRestartClearsPriorStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L286). **negative:** `unit/verify` [`TestRFC4724ConsecutiveRestartDeletesBeforeMarking`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_consecutive_test.go#L51) |
| `RFC4724-4.2-5` | The router MUST NOT differentiate between stale and other routing information during forwarding. (Section 4.2) | MUST NOT | 4.2 | **positive:** `unit/verify` [`TestComparePair_GRStaleCompetesNormally`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/bestpath_test.go#L852). **negative:** `unit/verify` [`TestRFC4724GRStaleRouteIsDecidedByItsAttributesAlone`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_stale_forwarding_test.go#L27) |
| `RFC4724-4.2-6` | In re-establishing the session, the "Restart State" bit in the Graceful Restart Capability of the OPEN message sent by the Receiving Speaker MUST NOT be set unless the Receiving Speaker has restarted. (Section 4.2) | MUST NOT | 4.2 | **positive:** `unit/verify` [`TestRFC4724OpenOutsideTheRestartWindowClearsRestartState`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restart_state_test.go#L86). **positive:** `unit/verify` [`TestSetRBitTimeGatePattern`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/grmarker/rfc4724_grmarker_test.go#L514). **negative:** `unit/verify` [`TestRFC4724OpenInsideTheRestartWindowSetsRestartState`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restart_state_test.go#L66). **negative:** `unit/verify` [`TestSetRBitOnCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/grmarker/rfc4724_grmarker_test.go#L279) |
| `RFC4724-4.2-7` | If the session does not get re-established within the "Restart Time" that the peer advertised previously, the Receiving Speaker MUST delete all the stale routes from the peer that it is retaining. (Section 4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestGRStateManagerTimerExpiry`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L67). **positive:** `unit/verify` [`TestRFC4724RestartTimeExpiryDeletesTheStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L139). **positive:** `unit/verify` [`TestRFC4724ZeroRestartTimeExpiresAfterStaleMarking`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_retention_test.go#L115). **negative:** `unit/verify` [`TestGRStateManagerReconnectWithFBit`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L105). **negative:** `unit/verify` [`TestGRStateManagerRestartExpiryAfterReconnect`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L428). **negative:** `unit/verify` [`TestGRStateManagerRestartExpiryRejectsOldCycle`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L379). **negative:** `unit/verify` [`TestRFC4724ReestablishedWithinRestartTimeKeepsTheRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L158) |
| `RFC4724-4.2-8` | Once the session is re-established, if the "Forwarding State" bit for a specific address family is not set in the newly received Graceful Restart Capability, or if a specific address family is not included in the newly received Graceful Restart Capability, or if the Graceful Restart Capability is not received in the re-established session at all, then the Receiving Speaker MUST immediately remove all the stale routes from the peer that it is retaining for that address family. (Section 4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestGRStateManagerReconnectFBitZero`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L143). **positive:** `unit/verify` [`TestRFC4724ReestablishedWithoutCapabilityPurgesOnTheStructuredPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_capability_absent_test.go#L32). **positive:** `unit/verify` [`TestRFC4724ReestablishedWithoutForwardingStatePurgesTheFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L186). **negative:** `unit/verify` [`TestGRStateManagerReconnectWithFBit`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L102). **negative:** `unit/verify` [`TestRFC4724ReestablishedWithForwardingStateKeepsTheRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L233) |
| `RFC4724-4.2-9` | The Receiving Speaker MUST send the End-of-RIB marker once it completes the initial update for an address family (including the case that it has no routes to send) to the peer. (Section 4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestBuildEOR_IPv4Unicast`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L22). **positive:** `unit/verify` [`TestInitialSyncEORReachesTheSilentFamilyToo`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L117). **negative:** `unit/verify` [`TestIsEndOfRIBAnyFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L229). **negative:** `unit/verify` [`TestRFC4724EndOfRIBNotSentBeforeTheInitialUpdateCompletes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_reactor_b_test.go#L24) |
| `RFC4724-4.2-10` | The Receiving Speaker MUST replace the stale routes by the routing updates received from the peer. (Section 4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestFamilyRIB_InsertClearsStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/storage/rfc4724_stale_test.go#L147). **negative:** `unit/verify` [`TestFamilyRIB_InsertNewDuringStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/storage/rfc4724_stale_test.go#L179) |
| `RFC4724-4.2-11` | Once the End-of-RIB marker for an address family is received from the peer, it MUST immediately remove any routes from the peer that are still marked as stale for that address family. (Section 4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestGRStateManagerEORPurge`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L185). **positive:** `unit/verify` [`TestRFC4724EndOfRIBRemovesThatFamilysStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L90). **positive:** `unit/verify` [`TestRFC9494ConsecutiveRestartEORDeletesEveryConnectionsStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_rib_test.go#L203). **negative:** `unit/verify` [`TestGRStateManagerEORForNonGRPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L314). **negative:** `unit/verify` [`TestRFC4724EndOfRIBLeavesOtherFamiliesStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L112) |
| `RFC4724-2-1` | Although the End-of-RIB marker is specified for the purpose of BGP graceful restart, it is noted that the generation of such a marker upon completion of the initial update would be useful for routing convergence in general, and thus the practice is recommended. (Section 2) | RECOMMENDED | 2 | **positive:** no positive test. **negative:** no negative test |
| `RFC4724-4-3` | In addition, even if the speaker does not have the ability to preserve its forwarding state for any address family during BGP restart, it is still recommended that the speaker advertise the Graceful Restart Capability to its peer (Section 4) | RECOMMENDED | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC4724-4-4` | A BGP speaker MAY advertise the Graceful Restart Capability for an address family to its peer if it has the ability to preserve its forwarding state for the address family when BGP restarts. (Section 4) | MAY | 4 | **positive:** `unit/verify` [`TestRFC4724GRCapabilityKeepsEveryFamilyTheRIBStores`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_rib_families_test.go#L93). **positive:** `unit/verify` [`TestRFC4724GRCapabilityListsTheFamiliesOfTheSession`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_gr_capability_test.go#L101). **negative:** `unit/verify` [`TestRFC4724GRCapabilityClaimsNoFamilyItDoesNotCarry`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_gr_capability_test.go#L128). **negative:** `unit/verify` [`TestRFC4724GRCapabilityOmitsAFamilyNoRIBStores`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_rib_families_test.go#L60) |
| `RFC4724-4.2-12` | In the event that it determines that its peer's forwarding state is not viable prior to the re-establishment of the session, the speaker MAY delete all the stale routes from the peer that it is retaining. (Section 4.2) | MAY | 4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC4724-4.2-13` | To put an upper bound on the amount of time a router retains the stale routes, an implementation MAY support a (configurable) timer that imposes this upper bound. (Section 4.2) | MAY | 4.2 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

RFC 4724 lists no missing behavior, and every mandatory requirement included in automatic checks has a linked test.

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior.

### [`RFC4724-3-1`](#rfc4724-3-1)

A BGP speaker MUST NOT include more than one instance of the Graceful Restart Capability in the capability advertisement (Section 3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestExtractGRCapabilities_CapabilityDecl`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_test.go#L125) | unit/verify | revert, verified |

### [`RFC4724-3-2`](#rfc4724-3-2)

The remaining bits are reserved and MUST be set to zero by the sender and ignored by the receiver. (Section 3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Sender half: TestGracefulRestartEncodeReservedBits (WriteTo masks to R bit and 12-bit time). Receiver half: TestRFC4724ReceiverIgnoresReservedRestartFlags parses the nibble with reserved 0x3 set, R clear and set, and requires the result equal to the clean parse. Judge breaks: R bit read with mask 0x9000, and Restart Time read with mask 0x3FFF, each turned the test red. Only 0x3 used because RFC 8538 assigned the N bit.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestGracefulRestartEncodeReservedBits`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L489) | unit/verify | not verified |
| negative | [`TestRFC4724ReceiverIgnoresReservedRestartFlags`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc4724_reserved_bits_test.go#L54) | unit/verify | revert, verified |
| positive | [`TestGracefulRestartEncodeReservedBits`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L478) | unit/verify | not verified |
| positive | [`TestRFC4724ReceiverIgnoresReservedRestartFlags`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc4724_reserved_bits_test.go#L53) | unit/verify | revert, verified |

### [`RFC4724-3-3`](#rfc4724-3-3)

The remaining bits are reserved and MUST be set to zero by the sender and ignored by the receiver. (Section 3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Sender half: TestGracefulRestartEncodeReservedBits (only F bit 0x80 per family). Receiver half: TestRFC4724ReceiverIgnoresReservedAddressFamilyFlags sets all seven reserved bits (0x7F) with F clear and set and requires the parse equal to the clean one. Judge break: ForwardingState read as flags != 0 turned it red.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestGracefulRestartEncodeReservedBits`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L498) | unit/verify | not verified |
| negative | [`TestRFC4724ReceiverIgnoresReservedAddressFamilyFlags`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc4724_reserved_bits_test.go#L74) | unit/verify | revert, verified |
| positive | [`TestGracefulRestartEncodeReservedBits`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L484) | unit/verify | not verified |
| positive | [`TestRFC4724ReceiverIgnoresReservedAddressFamilyFlags`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc4724_reserved_bits_test.go#L73) | unit/verify | revert, verified |

### [`RFC4724-3-4`](#rfc4724-3-4)

If more than one instance of the Graceful Restart Capability is carried in the capability advertisement, the receiver of the advertisement MUST ignore all but the last instance of the Graceful Restart Capability. (Section 3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. two GR instances with distinct restart time and family; Negotiate must keep the second; fails on first-wins or merge. The negative tag is the complement of the positive's assertion on the same input (two hats), not an independent case

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNegotiateGracefulRestartLastInstance`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/negotiated_test.go#L70) | unit/verify | revert, verified |
| positive | [`TestNegotiateGracefulRestartLastInstance`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/negotiated_test.go#L62) | unit/verify | revert, verified |

### [`RFC4724-3-5`](#rfc4724-3-5)

When set (value 1), this bit indicates that the BGP speaker has restarted, and its peer MUST NOT wait for the End-of-RIB marker from the speaker before advertising routing information to the speaker. (Section 3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4724PeerRestartStateBitDoesNotDelayInitialRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_rbit_no_wait_test.go#L38) | unit/verify | revert, verified |
| negative | [`TestRFC4724RestartStateBitClearPeerIsWaitedForUnderUpdateDelay`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_rbit_update_delay_test.go#L158) | unit/verify | revert, verified |
| positive | [`TestRFC4724PeerRestartStateBitDoesNotDelayInitialRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_rbit_no_wait_test.go#L34) | unit/verify | revert, verified |
| positive | [`TestRFC4724RestartStateBitPeerIsNotWaitedForUnderUpdateDelay`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_rbit_update_delay_test.go#L121) | unit/verify | revert, verified |

### [`RFC4724-4-1`](#rfc4724-4-1)

The End-of-RIB marker MUST be sent by a BGP speaker to its peer once it completes the initial routing update (including the case when there is no update to send) for an address family after the BGP session is established. (Section 4)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/reactor/rfc4724_rapid_reconnect_test.go::TestPredecessorSyncWritesNothingOnSuccessor moved. Independent re-audit against RFC 4724 Section 4 ('The End-of-RIB marker MUST be sent by a BGP speaker to its peer once it completes the initial routing update (including the case when there is no update to send) for an address family after the BGP session is established') after TestPredecessorSyncWritesNothingOnSuccessor updated QueueAnnounce's third argument from false to bgptypes.ReplayNone (typed enum equivalent for non-replay) and peer_initial_sync_test.go shifted outside its tagged units. All 10 tagged units retain exact assertions: TestPredecessorSyncWritesNothingOnSuccessor still verifies the successor connection writes exactly one UPDATE for 192.0.2.0/24 followed by exact IPv4 unicast End-of-RIB bytes and no UPDATE during syncJoinProbe; peer_initial_sync_test.go positives prove per-family EOR, silent family, no-MP, no-process wait, and queue-gate semantics; checkNoFamilyEndOfRIB proves FRR interop EOR decode; and negative TestRFC4724EndOfRIBNotSentBeforeTheInitialUpdateCompletes proves nothing is written (EORSent=0) before initial-update completion.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestIsEndOfRIBAnyFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L224) | unit/verify | not verified |
| negative | [`TestRFC4724EndOfRIBNotSentBeforeTheInitialUpdateCompletes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_reactor_b_test.go#L23) | unit/verify | revert, verified |
| positive | [`TestBuildEOR_IPv4Unicast`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L16) | unit/verify | not verified |
| positive | [`TestInitialSyncEORReachesTheSilentFamilyToo`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L112) | unit/verify | not verified |
| positive | [`TestInitialSyncEORSentWhenNeitherSideDeclaredAFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L780) | unit/verify | not verified |
| positive | [`TestInitialSyncMarkerWaitsForNoProcess`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L813) | unit/verify | revert, verified |
| positive | [`TestInitialSyncShutsTheQueueGateAndFreesTheRailsWithTheMarker`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L357) | unit/verify | not verified |
| positive | [`TestRoutePushingBindingsCountBothRails`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L449) | unit/verify | not verified |
| positive | [`TestPredecessorSyncWritesNothingOnSuccessor`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_rapid_reconnect_test.go#L95) | unit/verify | revert, verified |
| positive | [`checkNoFamilyEndOfRIB`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L1286) | interop/nightly | not verified |

### [`RFC4724-4-2`](#rfc4724-4-2)

It is noted that the normal BGP procedures MUST be followed when the TCP session terminates due to the sending or receiving of a BGP NOTIFICATION message. (Section 4)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/plugins/gr/gr.go::handleStateEvent, internal/component/bgp/plugins/gr/gr.go::handleStructuredState, internal/component/bgp/plugins/gr/gr_state.go::onSessionDownPlan moved. Independent re-audit against RFC 4724 Section 4 ('It is noted that the normal BGP procedures MUST be followed when the TCP session terminates due to the sending or receiving of a BGP NOTIFICATION message.') after onSessionDownPlan replaced append(newGRFamilies, immediate...) with slices.Concat(newGRFamilies, immediate). The NOTIFICATION guard (cap == nil || wasNotification) and rpc.ReasonForbidsRetention checks in handleStructuredState, handleStateEvent, onSessionDownPlan, and sessionCloseFor are untouched and dispatch no retain-routes or mark-stale commands on NOTIFICATION. All 6 tagged tests (gr_state_test.go, rfc4724_close_reason_test.go, peer_close_test.go) remain unchanged and prove zero retention and ReasonNotification/Event 25 on NOTIFICATION vs exact source-scoped retain-routes + mark-stale and ReasonTCPFailure/Event 18 on transport loss.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestGRStateManagerRouteRetention`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L46) | unit/verify | not verified |
| negative | [`TestRFC4724TransportCloseRetains`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_close_reason_test.go#L47) | unit/verify | revert, verified |
| negative | [`TestPeerCloseNamesTheTransportLoss`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_close_test.go#L74) | unit/verify | revert, verified |
| positive | [`TestGRStateManagerNotificationBypass`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L220) | unit/verify | not verified |
| positive | [`TestRFC4724NotificationCloseRetainsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_close_reason_test.go#L25) | unit/verify | revert, verified |
| positive | [`TestPeerCloseNamesTheNotificationTheNeighborSent`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_close_test.go#L46) | unit/verify | revert, verified |

### [`RFC4724-4.1-1`](#rfc4724-4.1-1)

When the Restarting Speaker restarts, it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB (Section 4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against RFC 4724 Section 4.1 ('When the Restarting Speaker restarts, it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB') after commit e861e1c4a9 replaced context.WithCancel(context.Background()) + defer cancel() with t.Context() for sweepCtx in TestRFC4724RestartingSpeakerForwardingState (modernize/testingcontext lint fix). Read standards/rfc/full/rfc4724.txt Section 4.1, standards/rfc/short/rfc4724.md, and TestRFC4724RestartingSpeakerForwardingState in full. All assertions are unchanged: default FlushOnStop is false, fib.run(ctx, false, ready) deletes zero routes on shutdown and startupSweep retains surviving routes with zero deletes (positive), while explicit flush-on-stop=true flushes 198.51.100.0/24 on shutdown (negative).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L88) | unit/verify | revert, verified |
| positive | [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L87) | unit/verify | revert, verified |

### [`RFC4724-4.1-2`](#rfc4724-4.1-2)

When the Restarting Speaker restarts, it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB and MUST mark them as stale. (Section 4.1)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/plugins/fib/kernel/fibkernel.go::fibKernel.processEvent moved. Re-judged against RFC 4724 Section 4.1 ('When the Restarting Speaker restarts, it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB and MUST mark them as stale.') after commit e861e1c4a9 replaced context.WithCancel(context.Background()) + defer cancel() with t.Context() for sweepCtx in TestRFC4724RestartingSpeakerForwardingState (modernize/testingcontext lint fix). Read standards/rfc/full/rfc4724.txt Section 4.1, standards/rfc/short/rfc4724.md, and TestRFC4724RestartingSpeakerForwardingState in full. All assertions are unchanged: startupSweep records both surviving routes in fib.retained and fib.staleTables with zero deletes (positive), refreshing 198.51.100.0/24 via processEvent clears its staleTables mark and newly installed 198.18.0.0/24 is never marked stale (negative), and post-selection sweep removes only unrefreshed 203.0.113.0/24.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L90) | unit/verify | revert, verified |
| positive | [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L89) | unit/verify | revert, verified |

### [`RFC4724-4.1-3`](#rfc4724-4.1-3)

It MUST NOT differentiate between stale and other information during forwarding. (Section 4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against RFC 4724 Section 4.1 ('It MUST NOT differentiate between stale and other information during forwarding.') and {single-polarity: positive} after commit e861e1c4a9 replaced context.WithCancel(context.Background()) + defer cancel() with t.Context() for sweepCtx in TestRFC4724RestartingSpeakerForwardingState (modernize/testingcontext lint fix). Read standards/rfc/full/rfc4724.txt Section 4.1, standards/rfc/short/rfc4724.md, and TestRFC4724RestartingSpeakerForwardingState in full. Assertions are unchanged: backend.deleted, backend.replaced, and backend.added are all verified empty after startupSweep, leaving stale routes indistinguishable from fresh routes during forwarding.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L91) | unit/verify | revert, verified |

### [`RFC4724-4.1-4`](#rfc4724-4.1-4)

To re-establish the session with its peer, the Restarting Speaker MUST set the "Restart State" bit in the Graceful Restart Capability of the OPEN message. (Section 4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged independently against RFC 4724 Section 4.1: "To re-establish the session with its peer, the Restarting Speaker MUST set the "Restart State" bit in the Graceful Restart Capability of the OPEN message." TestRFC4724OpenInsideTheRestartWindowSetsRestartState supplies a future restart deadline and a plugin code-64 value with R clear, builds and parses OPEN, and asserts R set, Restart Time 120 and the unchanged IPv4/unicast tuple. TestRFC4724OpenOutsideTheRestartWindowClearsRestartState supplies cold-start and expired deadlines and asserts R clear with Time 120, so unconditional setting and unconditional omission both fail. The test-only wire view delegates to Peer.pluginCapabilitySnapshot; that production function captures declarations once and invokes restartFlagsFor before buildOpenFromSnapshot packs its captured capabilities. Supplementary TestSetRBitOnCapability and TestSetRBitTimeGatePattern pin the SetRBit edit and copy preservation; their copied time condition is not the production-window proof. The fixture adaptation and helper-comment correction preserve these inputs, tags and assertions. Discrimination freshness is checked separately by the main thread; this rejudgment makes no new execution claim.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSetRBitTimeGatePattern`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/grmarker/rfc4724_grmarker_test.go#L517) | unit/verify | revert, verified |
| negative | [`TestRFC4724OpenOutsideTheRestartWindowClearsRestartState`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restart_state_test.go#L87) | unit/verify | revert, verified |
| positive | [`TestSetRBitOnCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/grmarker/rfc4724_grmarker_test.go#L275) | unit/verify | revert, verified |
| positive | [`TestRFC4724OpenInsideTheRestartWindowSetsRestartState`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restart_state_test.go#L65) | unit/verify | revert, verified |

### [`RFC4724-4.1-5`](#rfc4724-4.1-5)

However, it MUST defer route selection for an address family until it either (a) receives the End-of-RIB marker from all its peers (excluding the ones with the "Restart State" bit set in the received capability and excluding the ones that do not advertise the graceful restart capability) or (b) the Selection_Deferral_Timer referred to below has expired. (Section 4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-audit against RFC 4724 Section 4.1. All three previous defects are fixed: (1) parseSelectionDeferralConfig now uses configjson.ForEachPeer + configjson.PeerRemoteIP, skipping dynamic group templates and DynamicPeerIP, and TestRFC4724RIBSelectionDeferralPerFamilyAndTimer exercises real Ze BGP config JSON (named standalone peers, grouped peer, dynamic group template, string leaves); (2) knownFamilies ensures route-less converged families (proven via IPv4Multicast) are marked released while other families remain deferred; (3) both TestRFC4724RIBSelectionDeferralPerFamilyAndTimer and TestRFC4724SelectionDeferralTimerAndExclusions use 2 non-excluded GR peers plus 1 R=1 peer and 1 non-GR peer, proving partial EoR (1 of 2), duplicate EoR, and unnegotiated-family EoR keep deferral active while 2 of 2 releases per-family without waiting for R=1 or non-GR peers, and remaining deferred families release at Selection_Deferral_Timer expiry.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4724RIBSelectionDeferralPerFamilyAndTimer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_selection_deferral_test.go#L90) | unit/verify | revert, verified |
| negative | [`TestRFC4724SelectionDeferralTimerAndExclusions`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restarting_test.go#L34) | unit/verify | revert, verified |
| positive | [`TestRFC4724RIBSelectionDeferralPerFamilyAndTimer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_selection_deferral_test.go#L89) | unit/verify | revert, verified |
| positive | [`TestRFC4724SelectionDeferralTimerAndExclusions`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restarting_test.go#L33) | unit/verify | revert, verified |

### [`RFC4724-4.1-6`](#rfc4724-4.1-6)

After the BGP speaker performs route selection, the forwarding state of the speaker MUST be updated and any previously marked stale information MUST be removed. (Section 4.1)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/plugins/fib/kernel/fibkernel.go::fibKernel.processEvent, internal/plugins/fib/kernel/register.go::runFIBKernelPlugin moved. Re-judged against RFC 4724 Section 4.1 ('After the BGP speaker performs route selection, the forwarding state of the speaker MUST be updated and any previously marked stale information MUST be removed.') after commit e861e1c4a9 replaced context.WithCancel(context.Background()) + defer cancel() with t.Context() for sweepCtx in TestRFC4724RestartingSpeakerForwardingState (modernize/testingcontext lint fix; identical context lifetime canceling at test cleanup after waitAndSweepStale has already completed on SelectionComplete). Read standards/rfc/full/rfc4724.txt Section 4.1, standards/rfc/short/rfc4724.md, and TestRFC4724RestartingSpeakerForwardingState in full. All assertions are unchanged: Stage 2 -> Stage 5 deferral ordering, hold past 25ms fallback SweepDelay, forwarding update of 198.51.100.0/24 and add of 198.18.0.0/24, immediate post-SelectionComplete removal of unrefreshed stale 203.0.113.0/24 (positive), preservation of refreshed and fresh routes (negative), and empty fib.staleTables.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L93) | unit/verify | revert, verified |
| positive | [`TestRFC4724RestartingSpeakerForwardingState`](https://github.com/ze-software/ze/blob/main/internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go#L92) | unit/verify | revert, verified |

### [`RFC4724-4.1-7`](#rfc4724-4.1-7)

Once the initial update is complete for an address family (including the case that there is no routing update to send), the End-of-RIB marker MUST be sent. (Section 4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-14 by an independent auditor who authored neither 08fe903803 nor the uncommitted phase 2 of spec-single-owner-lifecycle-2-bgp-session. RFC 4724 Section 4.1 read: "Once the initial update is complete for an address family (including the case that there is no routing update to send), the End-of-RIB marker MUST be sent." Unit read: TestRFC4724EndOfRIBSentOnceTheInitialUpdateIsComplete (both tags); only its two sync calls changed. 08fe903803 moved the initial-sync gate (sendingInitialRoutes) and the End-of-RIB owed mark (initialSyncEOROwed) from Peer onto Session. In the tagged units named stale it replaced peer.sendInitialRoutes() with peer.runInitialSyncNow(), which is Peer.sendInitialRoutes(p.testInitialSync()) (initial_sync_helpers_test.go): the same production sync body, run on the session the fixture installed (or one built with NewSession(p.settings) and published through establishedSession as enterEstablished does); it replaced peer.<flag>.Store(v) with peer.testInitialSync().<flag>.Store(v) or setTestInitialSync, and drainAndCloseQueueGate now takes that session. git diff 08fe903803^ against the working tree shows no assertion, expected byte, driven input or tag prose changed in any of them, each under the RFC-approved line 08fe903803 carries. Questions 1, 3 and 4 answer exactly as the earlier judgement below; question 2 still rests on the same producers, whose discrimination records are retaken by ./le rfc record after this stamp. Verdict unchanged: enforced. Earlier judgement follows. New unit TestRFC4724EndOfRIBSentOnceTheInitialUpdateIsComplete drives peer.sendInitialRoutes on an established peer and reads the socket. Positive: empty table -> the wire is exactly the IPv4 unicast EoR (the RFC's "including the case that there is no routing update to send"); with default-originate -> [UPDATE 0.0.0.0/0, EoR], EORSent 1. Negative: no EoR precedes the route and exactly one follows it (a marker before completion violates "Once the initial update is complete"). Observed-red records +/- (revert peer_initial_sync.go::sendEORFamilies); both polarities share one break, which reddens the unit as a whole rather than the ordering clause alone. Message-level EoR encoding units stay as supplementary.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestIsEndOfRIBAnyFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L228) | unit/verify | not verified |
| negative | [`TestRFC4724EndOfRIBSentOnceTheInitialUpdateIsComplete`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_initial_update_eor_test.go#L44) | unit/verify | revert, verified |
| positive | [`TestBuildEOR_IPv4Unicast`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L20) | unit/verify | not verified |
| positive | [`TestRFC4724EndOfRIBSentOnceTheInitialUpdateIsComplete`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_initial_update_eor_test.go#L42) | unit/verify | revert, verified |

### [`RFC4724-4.1-8`](#rfc4724-4.1-8)

To put an upper bound on the amount of time a router defers its route selection, an implementation MUST support a (configurable) timer that imposes this upper bound. (Section 4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-audit against RFC 4724 Section 4.1 ('To put an upper bound on the amount of time a router defers its route selection, an implementation MUST support a (configurable) timer that imposes this upper bound') after updateDelayHold.arm changed its held map value type from *Session to heldInitialUpdate (carrying optional deferred peer-up delivery) and header comments updated to standards/rfc/short/rfc4724.md. Timer arming and MaxDelay deadline logic are unchanged. Both pairs of tagged tests (TestRFC4724RIBSelectionDeferralPerFamilyAndTimer in bgp-rib and TestRFC4724SelectionDeferralTimerAndExclusions in reactor) remain unchanged in body and prove configurable 45s and 90s upper bounds plus 0 disabling deferral.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4724RIBSelectionDeferralPerFamilyAndTimer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_selection_deferral_test.go#L92) | unit/verify | revert, verified |
| negative | [`TestRFC4724SelectionDeferralTimerAndExclusions`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restarting_test.go#L32) | unit/verify | revert, verified |
| positive | [`TestRFC4724RIBSelectionDeferralPerFamilyAndTimer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_selection_deferral_test.go#L91) | unit/verify | revert, verified |
| positive | [`TestRFC4724SelectionDeferralTimerAndExclusions`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restarting_test.go#L31) | unit/verify | revert, verified |

### [`RFC4724-4.2-1`](#rfc4724-4.2-1)

In case it does not detect the termination of the old TCP session and still considers the BGP session as being established, it MUST treat the subsequent open connection from the peer as an indication of the termination of the old TCP session and act accordingly (when the Graceful Restart Capability has been received from the peer). (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-audit against RFC 4724 Sections 4.2 and 5 ('In case it does not detect the termination of the old TCP session and still considers the BGP session as being established, it MUST treat the subsequent open connection from the peer as an indication of the termination of the old TCP session and act accordingly (when the Graceful Restart Capability has been received from the peer)') after finishCollisionHandoff added a refuse-by-default comment above Session.CloseWithNotification (f49458370c) and rfc4724_collision_test.go updated its header path to standards/rfc/short/rfc4724.md. Zero code or test logic changed: detectCollision returns (true, true) when StateEstablished has peerAdvertisedGRFamilies() and (false, false) for absent or 0-family GR; finishCollisionHandoff silently closes the old TCP socket and retains the new one.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4724EstablishedGRCollisionClosesOldWithoutNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_collision_test.go#L97) | unit/verify | revert, verified |
| positive | [`TestRFC4724EstablishedGRCollisionClosesOldWithoutNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_collision_test.go#L96) | unit/verify | revert, verified |

### [`RFC4724-4.2-2`](#rfc4724-4.2-2)

"Acting accordingly" in this context means that the previous TCP session MUST be closed, and the new one retained. (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-audit against RFC 4724 Section 4.2 ('"Acting accordingly" in this context means that the previous TCP session MUST be closed, and the new one retained') after finishCollisionHandoff added a refuse-by-default comment above Session.CloseWithNotification (f49458370c) and rfc4724_collision_test.go updated its header path to standards/rfc/short/rfc4724.md. Zero code or test logic changed: positive subtest in TestRFC4724EstablishedGRCollisionClosesOldWithoutNotification proves 0 bytes / io.EOF on the old TCP socket and a retained readable/writable new socket in peer.inbound; negative subtest proves NOTIFICATION Cease/Connection Collision (6/7) on the new socket with oldSession.Conn() kept open when GR families are absent.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4724EstablishedGRCollisionClosesOldWithoutNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_collision_test.go#L99) | unit/verify | revert, verified |
| positive | [`TestRFC4724EstablishedGRCollisionClosesOldWithoutNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_collision_test.go#L98) | unit/verify | revert, verified |

### [`RFC4724-4.2-3`](#rfc4724-4.2-3)

When the Receiving Speaker detects termination of the TCP session for a BGP session with a peer that has advertised the Graceful Restart Capability, it MUST retain the routes received from the peer for all the address families that were previously received in the Graceful Restart Capability and MUST mark them as stale routing information. (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/plugins/gr/gr.go::handleStateEvent, internal/component/bgp/plugins/gr/gr.go::handleStructuredState, internal/component/bgp/plugins/gr/gr_state.go::onSessionDownPlan, internal/component/bgp/plugins/rib/rib_source_commands.go::markPhysicalSourceCommand, internal/component/bgp/plugins/rib/rib_source_commands.go::retainPhysicalSourceCommand moved. Independent re-audit against RFC 4724 Section 4.2 ('When the Receiving Speaker detects termination of the TCP session for a BGP session with a peer that has advertised the Graceful Restart Capability, it MUST retain the routes received from the peer for all the address families that were previously received in the Graceful Restart Capability and MUST mark them as stale routing information.') after onSessionDownPlan replaced append(newGRFamilies, immediate...) with slices.Concat(newGRFamilies, immediate). The refactor produces the identical markStaleFams slice without mutating newGRFamilies, leaving retention, family allowlisting, and stale marking unchanged across GR and RIB. All 7 tagged tests (gr-retained-count-on-tcp-loss.ci, gr-notification-retains-no-route.ci, rfc4724_retention_test.go, gr_state_test.go) remain unchanged and prove exact advertised-family retention with stale-level=1 on TCP loss vs deletion on NOTIFICATION or absent GR capability.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestGRStateManagerNoGRCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L297) | unit/verify | not verified |
| negative | [`TestRFC4724SessionDownWithoutCapabilityRetainsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_retention_test.go#L97) | unit/verify | revert, verified |
| negative | [`gr-notification-retains-no-route.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/gr-notification-retains-no-route.ci#L5) | functional/verify | revert, verified |
| positive | [`TestGRStateManagerRouteRetention`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L42) | unit/verify | not verified |
| positive | [`TestRFC4724RetentionCoversEveryAdvertisedFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_retention_test.go#L167) | unit/verify | not verified |
| positive | [`TestRFC4724SessionDownRetainsAndMarksRoutesStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_retention_test.go#L69) | unit/verify | revert, verified |
| positive | [`gr-retained-count-on-tcp-loss.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/gr-retained-count-on-tcp-loss.ci#L5) | functional/verify | revert, verified |

### [`RFC4724-4.2-4`](#rfc4724-4.2-4)

To deal with possible consecutive restarts, a route (from the peer) previously marked as stale MUST be deleted. (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/plugins/gr/gr.go::handleStateEvent, internal/component/bgp/plugins/gr/gr.go::handleStructuredState, internal/component/bgp/plugins/gr/gr_state.go::onSessionDownPlan, internal/component/bgp/plugins/rib/rib_source_mutation.go::RIBManager.retainPhysicalStateLocked moved. Independent re-audit against RFC 4724 Section 4.2 ('To deal with possible consecutive restarts, a route (from the peer) previously marked as stale MUST be deleted.') after onSessionDownPlan replaced append(newGRFamilies, immediate...) with slices.Concat(newGRFamilies, immediate). Conventional consecutive-restart purgeAllPrevious and mixed-cycle purgePreviousFams in onSessionDownPlan, purge-before-mark ordering in dispatchRetained, and retainPhysicalStateLocked are unchanged. All 4 tagged units (TestGRConsecutiveRestartClearsPriorStale #1/#2, TestRFC4724ConsecutiveRestartDeletesThePreviouslyStaleRoutes, TestRFC4724ConsecutiveRestartDeletesBeforeMarking) remain unchanged and prove deletion of unrefreshed prior-stale routes before marking newly refreshed routes stale.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestGRConsecutiveRestartClearsPriorStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L286) | unit/verify | not verified |
| negative | [`TestRFC4724ConsecutiveRestartDeletesBeforeMarking`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_consecutive_test.go#L51) | unit/verify | revert, verified |
| positive | [`TestGRConsecutiveRestartClearsPriorStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L272) | unit/verify | not verified |
| positive | [`TestRFC4724ConsecutiveRestartDeletesThePreviouslyStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_consecutive_test.go#L40) | unit/verify | revert, verified |

### [`RFC4724-4.2-5`](#rfc4724-4.2-5)

The router MUST NOT differentiate between stale and other routing information during forwarding. (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-02 (BGP c25 judge). Positive TestComparePair_GRStaleCompetesNormally: a level-1 stale route with the higher LOCAL_PREF wins. New genuine negative (R1(b)) TestRFC4724GRStaleRouteIsDecidedByItsAttributesAlone drives SelectBest toward both violations in both argument orders: a fresh route with the higher LOCAL_PREF beats the stale one (staleness does not favour) and with all attributes equal the stale route from the lower address wins the tie-break (staleness costs nothing). Overlay probes: favouring level 1 reds only the negative; lowering the depreference threshold to 1 reds the positive and the tie subtest. Record: comparePair revert (-). The old negative tag on TestComparePair_LLGRStale proved RFC 9494 depreference and was removed (D-15). Proof is at the RIB best path the forwarding plane is handed; sysrib and fib-kernel hold no GR-stale distinction.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4724GRStaleRouteIsDecidedByItsAttributesAlone`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_stale_forwarding_test.go#L27) | unit/verify | revert, verified |
| positive | [`TestComparePair_GRStaleCompetesNormally`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/bestpath_test.go#L852) | unit/verify | revert, verified |

### [`RFC4724-4.2-6`](#rfc4724-4.2-6)

In re-establishing the session, the "Restart State" bit in the Graceful Restart Capability of the OPEN message sent by the Receiving Speaker MUST NOT be set unless the Receiving Speaker has restarted. (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged independently against RFC 4724 Section 4.2: "In re-establishing the session, the "Restart State" bit in the Graceful Restart Capability of the OPEN message sent by the Receiving Speaker MUST NOT be set unless the Receiving Speaker has restarted." TestRFC4724OpenOutsideTheRestartWindowClearsRestartState parses OPEN after cold-start and expired deadlines and asserts R clear with Restart Time 120. Its opposite, TestRFC4724OpenInsideTheRestartWindowSetsRestartState, parses the same configured payload inside the restart window and asserts R set, Time 120 and the unchanged IPv4/unicast tuple, so a producer that never sets R does not pass the pair. The test-only wire view still invokes the production Peer.pluginCapabilitySnapshot and restartFlagsFor; buildOpenFromSnapshot encodes that captured offer. The supplementary grmarker units prove the R-bit edit and preservation of the caller's unmodified payload, not the runtime window gate. The fixture adaptation and helper-comment correction preserve the original test inputs, tags and assertions. Discrimination freshness is checked separately by the main thread; this rejudgment makes no new execution claim.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSetRBitOnCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/grmarker/rfc4724_grmarker_test.go#L279) | unit/verify | revert, verified |
| negative | [`TestRFC4724OpenInsideTheRestartWindowSetsRestartState`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restart_state_test.go#L66) | unit/verify | revert, verified |
| positive | [`TestSetRBitTimeGatePattern`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/grmarker/rfc4724_grmarker_test.go#L514) | unit/verify | revert, verified |
| positive | [`TestRFC4724OpenOutsideTheRestartWindowClearsRestartState`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_restart_state_test.go#L86) | unit/verify | revert, verified |

### [`RFC4724-4.2-7`](#rfc4724-4.2-7)

If the session does not get re-established within the "Restart Time" that the peer advertised previously, the Receiving Speaker MUST delete all the stale routes from the peer that it is retaining. (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/plugins/gr/gr.go::grPlugin.releaseRoutes, internal/component/bgp/plugins/gr/gr_state.go::grStateManager.handleTimerExpired, internal/component/bgp/plugins/gr/gr_state.go::grStateManager.startRestartTimer, internal/component/bgp/plugins/rib/rib_source_commands.go::RIBManager.releasePhysicalSourceCommand moved. Independent re-audit against RFC 4724 Section 4.2 ('If the session does not get re-established within the "Restart Time" that the peer advertised previously, the Receiving Speaker MUST delete all the stale routes from the peer that it is retaining.') after onSessionReestablished was refactored to delegate to onSessionReestablishedComplete. Verified producers (gr.go::grPlugin.releaseRoutes, gr_consecutive.go::grPlugin.dispatchRetained, gr_state.go::grStateManager.handleTimerExpired, startRestartTimer, onSessionReestablished, onSessionReestablishedComplete, and rib_source_commands.go::RIBManager.releasePhysicalSourceCommand). onSessionReestablishedComplete still clears restartDeadline and stops restartTimer on reconnect, while timer expiry still clears peer state and dispatches release-routes via dispatchRetained to delete all retained stale routes. All 7 tagged units verified: positives TestRFC4724RestartTimeExpiryDeletesTheStaleRoutes (1s Restart Time expiry dispatches release-routes owner 701 connection 41), TestRFC4724ZeroRestartTimeExpiresAfterStaleMarking (synctest on structured and JSON paths against real RIB verifies retain -> mark-stale -> release order and real-RIB route deletion), and TestGRStateManagerTimerExpiry; negatives TestRFC4724ReestablishedWithinRestartTimeKeepsTheRoutes (nothing dispatched for 2s after timely reconnect), TestGRStateManagerReconnectWithFBit, TestGRStateManagerRestartExpiryRejectsOldCycle, and TestGRStateManagerRestartExpiryAfterReconnect. All Q1-Q4 and polarity checks pass.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestGRStateManagerReconnectWithFBit`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L105) | unit/verify | not verified |
| negative | [`TestGRStateManagerRestartExpiryAfterReconnect`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L428) | unit/verify | revert, verified |
| negative | [`TestGRStateManagerRestartExpiryRejectsOldCycle`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L379) | unit/verify | revert, verified |
| negative | [`TestRFC4724ReestablishedWithinRestartTimeKeepsTheRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L158) | unit/verify | mutant, verified |
| positive | [`TestGRStateManagerTimerExpiry`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L67) | unit/verify | revert, verified |
| positive | [`TestRFC4724RestartTimeExpiryDeletesTheStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L139) | unit/verify | mutant, verified |
| positive | [`TestRFC4724ZeroRestartTimeExpiresAfterStaleMarking`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_retention_test.go#L115) | unit/verify | revert, verified |

### [`RFC4724-4.2-8`](#rfc4724-4.2-8)

Once the session is re-established, if the "Forwarding State" bit for a specific address family is not set in the newly received Graceful Restart Capability, or if a specific address family is not included in the newly received Graceful Restart Capability, or if the Graceful Restart Capability is not received in the re-established session at all, then the Receiving Speaker MUST immediately remove all the stale routes from the peer that it is retaining for that address family. (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/plugins/gr/gr.go::grPlugin.handleStructuredState, internal/component/bgp/plugins/rib/rib_source_commands.go::RIBManager.purgePhysicalSourceCommand, internal/component/bgp/plugins/rib/rib_source_commands.go::RIBManager.releasePhysicalSourceCommand moved. Independent re-audit against RFC 4724 Section 4.2 (on re-establishment, immediately remove all retained stale routes for a family when F bit is clear, the family is omitted, or no GR capability is received at all) after handleStructuredState was updated to dispatch release-routes and forgetEarlierRetained when onSessionReestablishedComplete reports completed=true (all retained families purged) and the two capability-absent tests were updated with approved expectations. Verified producers (gr.go::grPlugin.handleStructuredState, forgetGRCapability; gr_state.go::grStateManager.onSessionReestablished, onSessionReestablishedComplete; rib_source_commands.go::RIBManager.purgePhysicalSourceCommand, releasePhysicalSourceCommand): release-routes is scoped to the old retained connection(s) via matchesReceived, leaving the successor connection's fresh routes untouched while clearing bgp-rib gr-state, safety timer, and retainedPeers. All 5 tagged units verified: TestRFC4724ReestablishedWithoutForwardingStatePurgesTheFamily covers all three triggers (F clear -> exact purgeIPv4; family omitted -> exact purgeIPv6; cap-65-only -> exact ElementsMatch of purgeIPv4, purgeIPv6, and release-routes for old connection 41) via handleEvent OPEN + UP; TestRFC4724ReestablishedWithoutCapabilityPurgesOnTheStructuredPath covers cap-65-only and empty-optional-params on the structured path with exact ElementsMatch of purgeIPv4, purgeIPv6, and release-routes; TestGRStateManagerReconnectFBitZero verifies per-family F=0 purge vs F=1 keep; negatives TestGRStateManagerReconnectWithFBit and TestRFC4724ReestablishedWithForwardingStateKeepsTheRoutes verify F=1 keeps stale routes with zero commands dispatched. All Q1-Q4 and polarity checks pass.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestGRStateManagerReconnectWithFBit`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L102) | unit/verify | not verified |
| negative | [`TestRFC4724ReestablishedWithForwardingStateKeepsTheRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L233) | unit/verify | mutant, verified |
| positive | [`TestGRStateManagerReconnectFBitZero`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L143) | unit/verify | not verified |
| positive | [`TestRFC4724ReestablishedWithoutCapabilityPurgesOnTheStructuredPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_capability_absent_test.go#L32) | unit/verify | revert, verified |
| positive | [`TestRFC4724ReestablishedWithoutForwardingStatePurgesTheFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L186) | unit/verify | mutant, verified |

### [`RFC4724-4.2-9`](#rfc4724-4.2-9)

The Receiving Speaker MUST send the End-of-RIB marker once it completes the initial update for an address family (including the case that it has no routes to send) to the peer. (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-14 by an independent auditor who authored neither 08fe903803 nor the uncommitted phase 2 of spec-single-owner-lifecycle-2-bgp-session. RFC 4724 Section 4.2 read: "The Receiving Speaker MUST send the End-of-RIB marker once it completes the initial update for an address family (including the case that it has no routes to send) to the peer." Units read: TestInitialSyncEORReachesTheSilentFamilyToo, TestRFC4724EndOfRIBNotSentBeforeTheInitialUpdateCompletes; only their sync calls changed. 08fe903803 moved the initial-sync gate (sendingInitialRoutes) and the End-of-RIB owed mark (initialSyncEOROwed) from Peer onto Session. In the tagged units named stale it replaced peer.sendInitialRoutes() with peer.runInitialSyncNow(), which is Peer.sendInitialRoutes(p.testInitialSync()) (initial_sync_helpers_test.go): the same production sync body, run on the session the fixture installed (or one built with NewSession(p.settings) and published through establishedSession as enterEstablished does); it replaced peer.<flag>.Store(v) with peer.testInitialSync().<flag>.Store(v) or setTestInitialSync, and drainAndCloseQueueGate now takes that session. git diff 08fe903803^ against the working tree shows no assertion, expected byte, driven input or tag prose changed in any of them, each under the RFC-approved line 08fe903803 carries. Questions 1, 3 and 4 answer exactly as the earlier judgement below; question 2 still rests on the same producers, whose discrimination records are retaken by ./le rfc record after this stamp. Verdict unchanged: enforced. Earlier judgement follows. Re-judged 2026-10-12 (independent auditor). SHIFTED by 4e731b2d96 (owner-approved lint-only reactor test edits). The tagged unit is byte-identical (gate-verified); the file-level changes are comment punctuation, slices.Concat over the same bytes, joined appends, strings.SplitSeq, newDefaultOriginatePeer taking its fixed addresses from constants with the same values, and registerTypeLenRecognizer losing a lo every caller passed as 1, none of which changes what a helper this unit calls produces. Verdict stands. Positive TestInitialSyncEORReachesTheSilentFamilyToo proves the marker is sent including for a family with no routes. Negative TestRFC4724EndOfRIBNotSentBeforeTheInitialUpdateCompletes: no End-of-RIB before the initial update for IPv4 unicast completes (plugin barrier held, sendInitialRoutes observed waiting, wire empty), then exactly that marker once it does. TestBuildEOR_IPv4Unicast proves encoding only. Rejudged 2026-10-12 after commit ce62c78c3b moved peer_initial_sync_test.go around these units: the tagged functions there were re-read and are byte-identical, their assertions and fixtures still carry the evidence this note cites, and the other cited units did not change, so the verdict stands. Rejudged 2026-10-12 after 7a637d6df5 renamed SendUpdateHeld to sendUpdateHeld in two comments of peer_initial_sync_test.go: every tagged unit cited here is byte-identical (gate-verified), the comment edits sit outside them, and the assertions and fixtures still carry the evidence this note cites, so the verdict stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestIsEndOfRIBAnyFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L229) | unit/verify | not verified |
| negative | [`TestRFC4724EndOfRIBNotSentBeforeTheInitialUpdateCompletes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4724_reactor_b_test.go#L24) | unit/verify | revert, verified |
| positive | [`TestBuildEOR_IPv4Unicast`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4724_eor_test.go#L22) | unit/verify | revert, verified |
| positive | [`TestInitialSyncEORReachesTheSilentFamilyToo`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_initial_sync_test.go#L117) | unit/verify | not verified |

### [`RFC4724-4.2-10`](#rfc4724-4.2-10)

The Receiving Speaker MUST replace the stale routes by the routing updates received from the peer. (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Insert of a stale prefix clears StaleLevel to fresh with the new attributes; the negative keeps an unrefreshed stale prefix stale while a new prefix is fresh

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestFamilyRIB_InsertNewDuringStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/storage/rfc4724_stale_test.go#L179) | unit/verify | revert, verified |
| positive | [`TestFamilyRIB_InsertClearsStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/storage/rfc4724_stale_test.go#L147) | unit/verify | revert, verified |

### [`RFC4724-4.2-11`](#rfc4724-4.2-11)

Once the End-of-RIB marker for an address family is received from the peer, it MUST immediately remove any routes from the peer that are still marked as stale for that address family. (Section 4.2)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/plugins/rib/rib_source_commands.go::RIBManager.purgePhysicalSourceCommand, internal/component/bgp/plugins/rib/rib_source_commands.go::RIBManager.releasePhysicalSourceCommand moved. Independent re-audit against RFC 4724 Section 4.2 ('Once the End-of-RIB marker for an address family is received from the peer, it MUST immediately remove any routes from the peer that are still marked as stale for that address family.') after handleEOREvent was updated to call onEORReceivedComplete and dispatch release-routes + forgetEarlierRetained once every retained family has completed EoR. Verified producers (gr.go::grPlugin.handleEOREvent, gr_consecutive.go::grPlugin.dispatchRetained, gr_state.go::grStateManager.onEORReceived, onEORReceivedComplete, rib_source_commands.go::RIBManager.purgePhysicalSourceCommand, releasePhysicalSourceCommand): per-family EoR dispatches purge-stale for that family across every retained connection, and only when the last family completes does it dispatch release-routes for the old retained connection(s), which preserves the successor connection's fresh routes via matchesReceived while clearing RIB gr-state and retainedPeers. All 5 tagged units verified: TestRFC4724EndOfRIBRemovesThatFamilysStaleRoutes (exact single purge-stale for IPv4 while IPv6 stays stale), TestRFC4724EndOfRIBLeavesOtherFamiliesStale (no IPv6 or whole-peer purge, unretained family dispatches nothing), TestGRStateManagerEORPurge / TestGRStateManagerEORForNonGRPeer, and end-to-end real-RIB TestRFC9494ConsecutiveRestartEORDeletesEveryConnectionsStaleRoutes (EoR from connection 43 deletes stale routes of connections 41 and 42, completes the cycle including release-routes on 41 and 42, and leaves connection 43's refreshed route fresh). All Q1-Q4 and polarity checks pass.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestGRStateManagerEORForNonGRPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L314) | unit/verify | not verified |
| negative | [`TestRFC4724EndOfRIBLeavesOtherFamiliesStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L112) | unit/verify | mutant, verified |
| positive | [`TestGRStateManagerEORPurge`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L185) | unit/verify | not verified |
| positive | [`TestRFC4724EndOfRIBRemovesThatFamilysStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_dispatch_test.go#L90) | unit/verify | mutant, verified |
| positive | [`TestRFC9494ConsecutiveRestartEORDeletesEveryConnectionsStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_rib_test.go#L203) | unit/verify | revert, verified |

### [`RFC4724-4-4`](#rfc4724-4-4)

A BGP speaker MAY advertise the Graceful Restart Capability for an address family to its peer if it has the ability to preserve its forwarding state for the address family when BGP restarts. (Section 4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-audit against RFC 4724 Section 4 ('A BGP speaker MAY advertise the Graceful Restart Capability for an address family to its peer if it has the ability to preserve its forwarding state for the address family when BGP restarts') after moving code-64 parameters into graceful-restart > short-lived. parseGRCapValue (gr_capability.go) emits '0000' when short-lived is absent, and when short-lived is present lists carried session families (or short-lived > family subset) gated by family.LookupFamily and nlrisplit.Supported(fam) with F-bit clear at config time (restartFlagsFor sets F on restart). All 4 tagged tests drive the full production config chain (LoadConfig -> ToPluginMap -> ExtractConfigSubtree -> refuseUncarriedGRFamilies -> extractGRCapabilities): positives TestRFC4724GRCapabilityListsTheFamiliesOfTheSession ('012c0001010000020100') and TestRFC4724GRCapabilityKeepsEveryFamilyTheRIBStores ('00780001850000010100', empty warnings); negatives TestRFC4724GRCapabilityClaimsNoFamilyItDoesNotCarry ('007800020100', no uncarried ipv4 tuple, F=0) and TestRFC4724GRCapabilityOmitsAFamilyNoRIBStores (runtime ipv4/rib-less SAFI 241 with !nlrisplit.Supported omitted with Warn naming peer and family, yielding '007800010100' for session list and '0078' for configured list naming only it). All 4 units carry current parseGRCapValue revert records (producer-sha a3291e8e472c81e7) in rfc/discrimination/rfc4724/RFC4724-4-4.json.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4724GRCapabilityClaimsNoFamilyItDoesNotCarry`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_gr_capability_test.go#L128) | unit/verify | revert, verified |
| negative | [`TestRFC4724GRCapabilityOmitsAFamilyNoRIBStores`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_rib_families_test.go#L60) | unit/verify | revert, verified |
| positive | [`TestRFC4724GRCapabilityListsTheFamiliesOfTheSession`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_gr_capability_test.go#L101) | unit/verify | revert, verified |
| positive | [`TestRFC4724GRCapabilityKeepsEveryFamilyTheRIBStores`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_rib_families_test.go#L93) | unit/verify | revert, verified |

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
