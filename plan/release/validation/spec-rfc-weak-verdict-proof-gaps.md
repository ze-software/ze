# Spec: rfc-weak-verdict-proof-gaps

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P2 |
| Subsystem | evidence |
| Release reason | Adds proof and changes no producer. AC-1 is owed before the first release: `standards/rfc/short/rfc4271.md` names `route-server` in its Use cases row, and `standards/rfc/profiles/route-server.md` is a release profile. AC-2 may wait until after the first release: the Use cases row of `standards/rfc/short/rfc2205.md` is `-`. In AC-7 to AC-9 the same test decides each row: one whose RFC summary names a release profile in its Use cases row is owed before the first release, and the others may wait |
| RFC gaps | RFC4271-5.1.2-2, RFC2205-3-40 |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Provenance: AC-11 of `spec-rfc-verdict-test-fix-pass` (closed 2026-11-14,
`plan/learned/051-rfc-verdict-test-fix-pass.md`) needs every `weak` audit
verdict named in an owning spec's acceptance criteria. Each row below has a
guard that exists in the producer, but no tagged unit goes red when the guard
is broken. This spec adds that proof. It changes no producer.

The mechanism specs own the journal row and the producer. The proof is homed
here because their edit gates refuse an edit today for gaps of their own:

- `spec-bgp-refresh-reapplies-export-policy` (closed) previously owned the
  RFC4271-5.1.2-2 journal row. Refused: "Incomplete section: ### Changed-Wire
  Census ... omits a speaker" and "AC-9 states only an absence".
- `plan/post-release/features/spec-rsvp-routing-and-interface-integration.md` owns the
  RFC2205-3-40 journal row and the transport. Refused: "Missing required
  section: ## Existing Mechanisms ... (Status design)".

### RFC4271-5.1.2-2

RFC 4271 Section 5.1.2: "When a given BGP speaker advertises the route to an
internal peer, the advertising speaker SHALL NOT modify the AS_PATH attribute
associated with the route."

Producer, read 2026-11-14: `reactorForwardRSSection`
(`internal/component/bgp/reactor/forward_rs.go`) hands `!facts.isEBGP` to
`runEgressPolicyChain`, and gates as-override and the AS_PATH prepend on
`facts.isEBGP`. Internal destinations reach this route-server rail. Every
tagged forward unit passes `rs` false, and the other tagged units call the
chain, the writers or the dry run directly. So changing either guard reddens no
tagged unit (`standards/rfc/audit/rfc4271/RFC4271-5.1.2-2.json`).

### RFC2205-3-40

RFC 2205 Section 3.11.5: "On a router or multi-homed host, the identity of the
interface (real or virtual) on which a diverted message is received, as well as
the IP source address and IP TTL with which it arrived, must also be available
to the RSVP process."

Producer, read 2026-11-14: `receivedIPv4Packet`
(`internal/plugins/rsvpte/transport_linux.go`) reads the IP TTL from `data[8]`,
which is correct. The tagged unit `TestIntegrationRSVPPathCarriage` already
enforces the interface and the source. But the lab sets the frame's IP TTL from
Send_TTL and diverts it before any decrement, so a producer that reported the
RSVP common header's Send_TTL instead would pass too
(`standards/rfc/audit/rfc2205/RFC2205-3-40.json`).

### RFC1332-2.1-3 and RFC1332-2.1-4

The full LCP restart-counter closure found these pre-existing proof gaps on
2026-11-15 when its required fixture admission made their audits stale.
This spec owns their proof as AC-3 and AC-4. They are outside the four LCP
goals and 22 acceptance criteria; no LCP scope was removed.
These two additions concern distinct-polarity and whole-requirement proof.
The unobserved-guard description above applies to the original AC-1/AC-2.

RFC 1332 Section 2.1 ties the maximum transmitted IP packet to the PPP
Information-field maximum and requires fragmentation of larger datagrams.
`pppSession.afterLCPOpen` in `internal/component/l2tp/ppp/session_run.go`
installs the transmit MTU through `Backend.SetMTU` before connecting the
channel. `TestIPMTUInstalledFromNegotiatedMRU` in
`internal/component/l2tp/ppp/rfc1332_mtu_test.go` records one fake-backend MTU
call for peer MRU 1400, requires exactly 1400 and then redundantly rejects a
value above 1400. Both polarity tags use that same input and observation.
The recorded constant-1500 break proves that installed-value assertion.
It does not observe transmitted IP lengths or Linux fragmentation.

The independent audit therefore records `weak` for both requirements. The
LCP work added only `LCP: testLCPConfig()` to admit the existing fixture;
it changed no prior assertion or tag. These findings establish a missing
proof, not a production fragmentation defect. The producer stays unchanged
unless the real-kernel proof exposes such a defect.

### RFC1661-6.4-7 client repeated-draw control

The same 2026-11-15 audit found a pre-existing client proof gap, owned here
as AC-5. In `internal/component/l2tp/pppoeclient/session.go`,
`generateDifferentMagic` correctly rejects a random draw equal to the prior
Magic-Number and tries again. `TestClientLCPMagicNakRedrawsAndUsesNegotiatedValue`
in `rfc1661_lcp_reply_test.go` checks the new request and subsequent Echo,
but its random source almost never repeats the old number. Removing the
client's `magic != previous` guard therefore usually leaves that test green.
The server's deterministic repeated-draw test drives another implementation
and cannot prove this client guard.

Retain the positive client wire assertions and native reachability records.
The audit records `weak` until deterministic client proof exercises the old
draw followed by a fresh draw through the real negotiator/helper path and
rejects a targeted removal of that guard. The LCP counter work added only an
explicit Max-Failure fixture value to this unit. It changed neither the
random-number producer nor these assertions. This is outside all 22 LCP
counter ACs and establishes no runtime Magic-Number defect.

### Tests that prove less than their claim, found by the revert burn-down

`spec-rfc-evidence-strength-2-revert-upgrade-burndown` replaced the `revert`
proofs of the corpus with targeted `mutant` ones. Each test below has such a
record, so it goes red for one break of its claim. The reading of the breaks
found a second break of the same claim that the test would miss. On 2027-01-01
the closing agent checked that no later commit strengthened the test and that no
other spec owns it. AC-7 owns the table.

| Requirement and polarity | Test | What the test does not see |
|--------------------------|------|----------------------------|
| RFC9072-3-1 negative | `TestRFC9072ExtendedDetectionByNonExtOPType` (`internal/component/bgp/message`) | The length-255 classic fixture is also too short for the extended reading, so a wrong extended reading fails too. Octets `02 00 01 02` would make it succeed |
| RFC4760-3-3 and RFC4760-3-4, both | `TestRFC4760MPReachUpdateCarriesOriginASPathAndIBGPLocalPref` (`internal/component/bgp/message`) | `attribute.OriginIGP` is the zero value, so the "stated" and the "bare" route are one input. Only attribute codes are read, never values |
| RFC9136-3.1-1 negative, on receipt | `TestRFC9136IPPrefixRouteReceivedWithAnotherLengthIsRefused` (`internal/component/bgp/plugins/nlri/evpn`) | The all-zero bodies are refused without the Length check at three of the four lengths |
| RFC8277-2.4-1 positive | `TestLabeledWithdrawalEventNeverReachesTheLabelDecoder` (`internal/component/bgp/format`) | The assertion that the event carries no label is never the one that fails |
| RFC7311-3.2-4 negative | `TestRFC7311AIGPTransitiveDiscardedOnReceive` (`internal/component/bgp/reactor`) | `rfc7311EBGPSession` leaves AIGP disabled, so the session drops the attribute for that reason too |
| RFC7311-3.4.1-2 positive | `TestAIGPOriginationControlsReachWire` (`internal/component/bgp/reactor`) | The claim says the setting is absent. The test sets it to false and never reads a configuration |
| RFC7311-3.3-4 positive | `TestAIGPSessionReceiveBoundary` (`internal/component/bgp/reactor`) | The returned action is ignored |
| RFC7947-x-1 negative | `TestReactorForwardRSEBGPPrepend` (`internal/component/bgp/reactor`) | Only the body length is read, never the AS that was prepended |
| RFC4456-x-2 positive | `TestReactorForwardRRNonClientRule` (`internal/component/bgp/reactor`) | "Not reflected" is a silence of 400 ms, not a fence |
| RFC4659-3.4-1 | the two session tests that call the family check directly, and the three relay tests that call the next-hop helpers | The forwarding rails are not driven. `TestRFC4659VPNv6RouteSentWhenNegotiated` does drive the configured-route path |
| DRAFT-ABRAITIS-BGP-VERSION-CAPABILITY-3-5 positive | `TestSoftverZeroValueCapabilityIsIgnored` (`internal/component/bgp/plugins/softver`) | One half never reaches the decoder |
| DRAFT-WALTON-BGP-HOSTNAME-CAPABILITY-4-1 positive | `TestPeerShowCommandsDisplayFQDN`, `TestReactorSessionPropagatesAndClearsPeerFQDN` | The name is shown to be displayed, not to be unused elsewhere |
| DRAFT-IETF-IDR-BGP-BFD-STRICT-MODE-10-1 and 10-2 positive | `TestSessionBFDStrictWithholdsKeepalive` (`internal/component/bgp/reactor`) | Neither the connection nor the OPEN is checked. Sibling tagged tests check both, so the tag can move |
| RFC8893-1-1 positive | `TestRPKIPluginPublishesOriginValidatorSeam` (`internal/component/bgp/plugins/rpki`) | Nothing shows egress policy asking the seam. `TestRFC8893EgressValidationAppliesAfterEgressConfigAndPolicy` does, so the tag can move |
| RFC5882-4.2.2.2-1 and RFC5882-4.4-1 positive | `TestBFDClient_TeardownOnDown` and the session-sharing test (`internal/component/bgp/reactor`) | One session and one request |
| RFC7611-2.1-1 and RFC7611-2.3-2 | `TestRFC7611OwnRouteNeverReacceptedIntoSource`, `TestACCEPTOwnDoesNotEnableAcceptanceImplicitly` (`internal/component/bgp/reactor`) | No VRF, Route Distinguisher or Route Target takes part |
| RFC9687-4.3-10 positive | `TestRFC9687PeerDrivenTeardownStopsTheSendHoldTimer` (`internal/component/bgp/reactor`) | Only the stored deadline is read |
| RFC8669-6-1 negative | the tagged tests of `internal/component/bgp/message/rfc8669_tlv_length_test.go` | The burn-down recorded that a review asked for stronger tests here and did not say what they miss. Read the requirement first |
| RFC9494-4.2-3 | `TestRFC9494ConsecutiveRestartExpiryDeletesEveryConnectionsRoutes` (`internal/component/bgp/plugins/gr`) | Which plugin deletes the older routes: the RIB runs an expiry timer of its own |
| RFC7296-2.23-13 negative | `TestNattUnauthenticatedPacketDoesNotMoveTheEndpoint` (`internal/component/ike/engine`) | The forged packet reuses an answered Message ID, so it never reaches the integrity check |
| RFC7296-2.11-2 negative | `TestRFC7296ReplyDoesNotGoToTheConfiguredEndpoint` (`internal/component/ike/engine`) | A reply to the wrong address: both endpoints differ by port alone |
| RFC4301-6.2-3 positive | `TestRFC4301LocalGeneratedICMPUsesReturnSA` (`internal/component/ike/engine`) | The recorded break is caught by `newICMPReturnDecoder`, which reads the mapping flag back from the kernel before any packet is sent. No record shows the assertion on the traffic fail |
| RFC9190-2.1.4-3 negative | `TestEAPTLS13CompletedExchangeCarriesNoAlert` (`internal/core/eap`) | An encrypted alert |
| RFC9915-18.2.4-6 positive | `TestRFC9915Section1824RenewAtT1CarriesLease` (`internal/plugins/iface/dhcp`) | `ElapsedTime()` answers 0 for an absent option, so its absence passes |
| RFC9915-18.2.1-2, 18.2.2-3, 18.2.7-3 and 21.9-1 | the message builder tests of `rfc9915_dhcp_v6_messages_linux_test.go` | They read what the builder returns. `runExchange` writes the option again before it sends |
| RFC9915-18-1 positive | `TestRFC9915Section1825ExpiryRemovesAndSolicits` (`internal/plugins/iface/dhcp`) | That the Solicit follows the removal |
| RFC3954-x-1 and RFC3954-x-9 positive | `TestWriteExportPacketWithTemplate`, `TestNetflow9Template`, `TestNetflow9FlowTemplate` (`internal/plugins/flowexport/netflow9`) | The order, and that a template ID is never reassigned. Sibling tagged tests see both, so the tags can move |
| RFC1661-2-1 positive | `TestRFC1661ProtocolWithOddHighOctetTreatedUnrecognized` (`internal/component/l2tp/ppp`) | The claim covers every Protocol value Ze transmits. The test checks seven constants it lists itself and one sent frame, the Protocol-Reject, so a wrong value written by `pap.go`, `chap.go` or `ncp.go` passes. See one frame per protocol. The `enforced` verdict of the row is then judged again |
| RFC7684-5-1 negative, the two Extended fuzz targets | `internal/plugins/ospf/packet/rfc7684_fuzz_test.go` | No seed is shorter than a TLV header, so an ordinary run never tries one. The recorded break panics, which an older form of the test also caught, so no record shows the "was accepted" arm red |
| RFC2865-4.1-3 negative | `TestNoAuthIsAdmittedWithARADIUSClientConfigured` (`internal/component/l2tp/plugins/authradius`) | A request sent by a goroutine after `handle` returns: `assertNoRequest` does not wait |
| RFC2865-4.1-3 positive | `TestCredentialBearingMethodStillReachesTheServer` (`internal/component/l2tp/plugins/authradius`) | The request itself. It reads only `Handled`. `TestRFC2865SubscriberAccessRequestCarriesCredential` carries the same positive and reads the request of a CHAP login |

Some claims and comments state what is not true. AC-8 owns them.

| Where | What is wrong |
|-------|---------------|
| `RFC8522-3.3-1` negative, `TestRFC8522MandatoryCommands` (`internal/component/lg`) | The claim names `/v1/routers/9`. The test never requests it |
| `RFC7011-8-3` negative, `internal/plugins/flowexport/rfc7011_withdrawal_test.go` | The claim says that the replacing exporter starts before the old one stops. The burn-down read the opposite order in the code |
| `RFC4271-6.7-1`, `RFC4271-6.7-4` and `RFC4486-4-1`, `internal/component/bgp/reactor/session_prefix_test.go` | The claims cite line ranges of `session_prefix.go` (399, 448-463) that now hold other functions |
| `peerASAccepted`, `internal/component/bgp/reactor/session_as_migration.go` | The comment names `validateMigrationAS`, which does not exist. The function is `setMigrationAS`, in the same file |
| `parseStopCCN` (`internal/component/l2tp/tunnel_fsm.go`) and `parseCDN` (`session_fsm.go`) | The comments put the AVP lists of RFC 2661 Sections 6.4 and 6.12 in quotation marks, with commas and a full stop that the RFC does not have. The RFC lists one AVP per line. A quote of an RFC is exact |

Two audit verdicts are `weak` and had no owner. AC-9 owns them.

- `RFC5036-3.5.3-1`: no tagged test checks the KeepAlive Time that Ze sends
  (`NewSession`, `internal/plugins/ldp`). `TestSessionKeepaliveBoundaries` does,
  and carries no tag for this row.
- `RFC5549-4-2`: no tagged test varies what the peer advertises, so
  `negotiateExtendedNextHop` could copy the local list and stay green. The
  `{single-polarity}` annotation of the row waives a negative that the same rule
  has under `RFC8950-4-2`.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`, `ai/doors/bgp-engine.md`, `ai/doors/routing-protocols.md` - the doors for the two producers

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4271.md` row RFC4271-5.1.2-2; `standards/rfc/full/rfc4271.txt` Section 5.1.2
- [ ] `standards/rfc/short/rfc2205.md` row RFC2205-3-40; `standards/rfc/full/rfc2205.txt` Section 3.11.5

## Current Behavior (MANDATORY)

**Source files read:** (2026-11-14, skeleton survey only)
- [ ] `internal/component/bgp/reactor/forward_rs.go` - `reactorForwardRSSection`, the two `isEBGP` guards
- [ ] `internal/plugins/rsvpte/transport_linux.go` - `receivedIPv4Packet`, `TTL: data[8]`

**Behavior to preserve:** both producers, unchanged.

**Behavior to change:** none. This spec adds tests and records.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Discrimination records | `./le rfc record`, `docs/contributing/rfc-conformance-gates.md` | Observes a break of the producer turning a tagged unit red, and stores the record | Extends: one record per guard |
| Independent re-judge | `./le rfc audit-stamp ... mode rejudge` | Writes a verdict from an agent that did not write the test | Extends: one re-judge per row |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- AC-1: a route forwarded on the route-server rail. AC-2: a diverted RSVP PATH message on the Linux transport.

### Transformation Path
1. The test drives the real entry point, and the record breaks the guard named in its AC.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Reactor → peer wire | the route-server forward rail | [ ] |
| Kernel → RSVP transport | raw socket receive, `receivedIPv4Packet` | [ ] |

### Integration Points
- `internal/component/bgp/reactor/` and `internal/plugins/rsvpte/` test files only

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Route forwarded on the route-server rail to an internal peer | → | `reactorForwardRSSection` | AC-1 unit, named at implementation |
| Diverted PATH with IP TTL unequal to Send_TTL | → | `receivedIPv4Packet` | AC-2 unit, named at implementation |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Row `RFC4271-5.1.2-2`, audit verdict `weak`. A route forwarded by `reactorForwardRSSection` to an internal and to an RFC 7705 migration-internal destination, through an export chain with an as-path-prepend and a remove-private member and with as-override set, plus an external destination as the control in the same fan-out | The test tells the guarded paths apart: toward each internal destination the AS_PATH is byte for byte the received one, and toward the external control it carries the edits. Proven when that unit carries the `RFC4271-5.1.2-2` tag, `./le rfc record` observes it red under a recorded break of each guard (the `!facts.isEBGP` handed to `runEgressPolicyChain`, and the `facts.isEBGP` gate on as-override and the prepend), and an agent that wrote neither re-judges the verdict `enforced` |
| AC-2 | Row `RFC2205-3-40`, audit verdict `weak`. A diverted PATH message whose IP TTL differs from its RSVP common header Send_TTL, raw-injected or sent through a non-RSVP forwarding hop in the lab | The test tells the IP TTL from the Send_TTL: `Packet.TTL` equals the IP TTL. Proven when the tagged unit asserts it, `./le rfc record` observes it red with the TTL read moved from `data[8]` to the Send_TTL octet, and an agent that wrote neither re-judges the verdict `enforced` |
| AC-3 | Row `RFC1332-2.1-3`, audit verdict `weak`. A real connected PPP unit with negotiated peer MRU 1400, datagrams at and above that boundary, and a default-MRU 1500 control | Observe transmitted IP packet lengths against the PPP Information-field capacity, excluding the Protocol field and framing. Distinct observations must reject a fixed 1500 limit and a wrongly reduced default limit. Preserve the existing installed-MTU test and records. Tagged proof, meaningful producer discrimination and an independent whole-requirement rejudgment are required |
| AC-4 | Row `RFC1332-2.1-4`, audit verdict `weak`. A real Linux PPP unit with MTU 1400 receives an oversized DF-clear IPv4 datagram, plus a smaller datagram as the control | Observe actual fragments on the PPP wire, each within the negotiated Information-field capacity, and reassemble the original payload. The smaller control remains unfragmented. Preserve existing evidence, add distinct tagged observations and record a meaningful break that makes the fragmentation assertion fail. An independent auditor rejudges the whole requirement |
| AC-5 | Row `RFC1661-6.4-7`, audit verdict `weak`. The PPPoE client receives its looped-back Magic Nak with deterministic entropy that yields the prior Magic-Number and then a fresh nonzero value | The real client negotiator/helper path rejects the repeated draw, sends the fresh value in its next request and carries the negotiated value to Echo. A fresh-first-draw control also succeeds. Retain the existing positive wire assertions and records. A targeted removal of the client `magic != previous` guard must fail the new assertion before an independent rejudgment restores whole-requirement enforcement |
| AC-6 | Rows `RFC5392-4-1` and `RFC5392-4-2`. An OSPF engine with an inter-AS interface beside an ordinary active one, and a Hello of a peer offered on both. The positive tests of today (`internal/plugins/ospf/rfc5392_te_originate_test.go`) check only that the LSA is built, so they stay green if Hellos are sent | The inter-AS interface opens no transport, sends no Hello and gets no neighbor, while the ordinary interface does all three. The two positive tags move to that test after the approval of `ze-test-judge`. `./le rfc record` observes it red with the inter-AS interface treated as an active one, and an agent that wrote neither judges both rows again |
| AC-7 | Each row of the table "Tests that prove less than their claim" | The test, or the sibling its tag moves to, sees what the last column says it misses. An independent `ze-test-judge` approves the change, `./le rfc record` observes the test red under a break of exactly that missing part, and an agent that wrote neither judges the requirement again where it has an audit verdict. No row leaves the table any other way |
| AC-8 | Each row of the table of wrong claims and comments | The text says what the test or the code does. Where the text is part of an `RFC requirement:` claim, the approval and a new record come with it, because the record pins the claim |
| AC-9 | Rows `RFC5036-3.5.3-1` and `RFC5549-4-2`, audit verdict `weak` | A tagged test fails when Ze proposes a KeepAlive Time of 0, and one fails when the peer did not advertise the pair. Each is observed red by `./le rfc record`, and an agent that wrote neither judges the row `enforced` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| named at implementation | `internal/component/bgp/reactor/` | AC-1 | planned |
| named at implementation, or `TestIntegrationRSVPPathCarriage` extended | `internal/plugins/rsvpte/rfc2205_transport_integration_linux_test.go` | AC-2 | planned |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| none | - | The proof is at the producer; the guards are not new behaviour | |

## Files to Modify
- Test files only, in `internal/component/bgp/reactor/` and `internal/plugins/rsvpte/`
- `standards/rfc/discrimination/` and `standards/rfc/audit/` records written by the tools

## Implementation Steps
1. Write each unit, tag it, and run it green over the current producer.
2. Record the break with `./le rfc record`.
3. Independent re-judge of each verdict.

## Known Limitations
- Skeleton: test shapes are chosen at implementation.

## RFC Documentation (Scope: protocol)
Each tag claims only what its test body checks.

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1 and AC-2 demonstrated
- [ ] `./le test unit pkg path ./internal/component/bgp/reactor/` passes
- [ ] `./le test unit pkg path ./internal/plugins/rsvpte/` passes (the AC-2 unit runs in QEMU with its integration tag)
- [ ] `./le rfc check` clean for `rfc4271` and `rfc2205`
- [ ] `/ze-review` gate clean (0 BLOCKER, 0 ISSUE)

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
