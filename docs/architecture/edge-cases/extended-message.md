# Extended Message Support (RFC 8654)

## TL;DR

Capability 6 is directional. Advertising it permits the other speaker to send
messages up to 65,535 octets; receiving it permits Ze to send such messages.
The advertisements are independent, not a bilateral intersection. OPEN remains
limited to 4,096 octets and KEEPALIVE remains exactly 19 octets.

<!-- source: internal/core/bgp/capability/negotiated.go -- Negotiate, ExtendedMessageRecv, ExtendedMessageSend -->
<!-- source: internal/component/bgp/message/header.go -- Header.ValidateLengthWithMax -->

## Capability and limits

The Extended Message capability has code 6 and length 0. In an OPEN optional
parameter containing only this capability, the bytes are `02 02 06 00`:
parameter type 2, parameter length 2, capability code 6, capability length 0.
The BGP header remains 19 octets: a 16-octet marker, two-octet total Length,
and one-octet Type.

<!-- source: internal/core/bgp/capability/capability.go -- ExtendedMessage -->
<!-- source: internal/component/bgp/message/header.go -- HeaderLen, MarkerLen, MaxMsgLen, ExtMsgLen -->

[RFC 8654 Section 4](https://www.rfc-editor.org/rfc/rfc8654#section-4) says:

> A BGP speaker MAY send BGP Extended Messages to a peer only if the BGP
> Extended Message Capability was received from that peer.

[Section 6](https://www.rfc-editor.org/rfc/rfc8654#section-6) sets the receive
limit from the receiver's advertisement:

> For all messages except for OPEN and KEEPALIVE messages, if the receiver
> has advertised the BGP Extended Message Capability, this document raises
> that limit to 65,535.

| Local OPEN advertises 6 | Peer OPEN advertises 6 | Ze receive maximum | Ze send maximum |
|---|---|---|---|
| No | No | 4,096 | 4,096 |
| Yes | No | 65,535 | 4,096 |
| No | Yes | 4,096 | 65,535 |
| Yes | Yes | 65,535 | 65,535 |

These maxima do not replace message-specific minima or the OPEN and KEEPALIVE
exceptions. A 4,097-octet OPEN or a 20-octet KEEPALIVE is invalid in every row.

<!-- source: internal/component/bgp/message/header.go -- Header.ValidateLengthWithMax -->

## Ze implementation

`capability.Negotiated` and its `EncodingCaps` component retain
`ExtendedMessageRecv` from the local advertisement and `ExtendedMessageSend`
from the peer advertisement. `EncodingContext.ExtendedMessage()` selects the
field matching that context's direction. The reactor's outbound-only
`NegotiatedCapabilities.ExtendedMessage` projects the send permission.

<!-- source: internal/core/bgp/capability/negotiated.go -- Negotiate, buildSubComponents -->
<!-- source: internal/core/bgp/capability/encoding.go -- EncodingCaps -->
<!-- source: internal/core/bgp/context/context.go -- EncodingContext.ExtendedMessage -->
<!-- source: internal/component/bgp/reactor/negotiated.go -- NewNegotiatedCapabilities -->

Session negotiation selects the receive buffer pool from the local
advertisement and sizes the reusable write buffer from the peer advertisement.
Both the ordinary and coalesced readers validate the header before attempting
to read its declared body. Outbound rewrite scratch buffers are sized from the
body being rewritten, not from the session's unrelated receive permission.

Capability negotiation computes its result from the immutable prepared OPEN
before taking the session or writer lock. Publication then holds the session
lock; publishing the negotiated writer state and resizing its buffer remain one
writer-locked operation. A panic in the pure calculation cannot strand either
lock and block connection cleanup. Publication also records whether Ze's own
OPEN carried the LLGR Capability, which sizes no buffer.

<!-- source: internal/component/bgp/reactor/session_negotiate.go -- prepareNegotiation, publishNegotiation, negotiateWith -->
<!-- source: internal/component/bgp/reactor/session.go -- getReadBuffer -->
<!-- source: internal/component/bgp/reactor/session_read.go -- readFrame, readAndProcessMessage -->
<!-- source: internal/component/bgp/reactor/session_coalesce.go -- readAndProcessCoalesced -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeRawUpdateBody -->
<!-- source: internal/component/bgp/reactor/session_aigp.go -- writeUpdateWithoutAIGP -->

When next-hop admission partitions a mixed originated UPDATE, it retains at
most one extended-message body. It chooses this scratch pool from the input
length, then sizes each permitted output chunk to the destination's negotiated
send limit. An input too large for that retained body is refused with an error.
<!-- source: internal/component/bgp/reactor/session_aigp.go -- writeOriginatedPeerOwnUpdate -->

When an UPDATE exceeds the destination's send limit, `sendUpdateWithSplit`
partitions its NLRI into independently encoded UPDATEs. The ordinary session
writer checks again after export policy, next-hop normalization and AIGP
stripping: growth can make an initially legal chunk need another split.
That final split does not rerun export policy. Every resulting message enters
the same ownership, duplicate and PATHS-LIMIT admission as an unsplit message.
Explicit raw injection and already-filtered forwarding keep their separate
write paths. An indivisible attribute set that cannot fit is rejected rather
than sent oversized. When a forwarded UPDATE does not fit a peer limited to
4,096 octets, Ze does not send it and withdraws from that peer the routes it
announced. RFC 8654 Section 4 also asks the speaker to try removing attributes
first; Ze does not do that.

The shared splitter receives a synchronous per-family ADD-PATH selector.
Legacy withdrawn routes and trailing NLRI use IPv4 unicast's send mode;
MP_REACH and MP_UNREACH each use the AFI/SAFI in that attribute. A raw export
replacement can mix those modes, so the first MP attribute cannot determine
framing for the whole UPDATE. The ordinary final writer and parsed relay pass
the destination's immutable encoding context; homogeneous pre-policy builders
pass their fixed encoding mode. The size-fit fast path does not call the
selector, and splitting neither retains it nor walks routes to select framing.

`TestOrdinaryIPv6GrowthAsymmetricFraming` exercises both asymmetric directions,
legacy and MP withdrawals, exact final wire and commit counters. Its 4,093-octet
replacement requires the complete plain withdrawal to leave before a grown
indivisible IPv6 announcement is refused, with healthy subsequent delivery.

Ordinary next-hop normalization can materialize a bounded intermediate body
above the wire limit: adding a link-local address costs sixteen octets and can
also widen the attribute's length header by one octet. Only that normalization
call permits this extra space. The final writer splits it before emission;
forwarding rebuilds retain their existing wire-size ceiling.

<!-- source: internal/component/bgp/reactor/peer_send.go -- sendUpdateWithSplit -->
<!-- source: internal/component/bgp/message/update_split.go -- Splitter.Split -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeUpdateGated, writeOrdinaryUpdateBody -->
<!-- source: internal/component/bgp/reactor/egress_inject_filter.go -- normalizeOrdinaryNextHop -->
<!-- source: internal/component/bgp/reactor/forward_build.go -- buildModifiedPayload, buildModifiedPayloadWithLimit -->

## Invalid lengths and cleanup

A peer that has not advertised capability 6 must not accept an extended
message ([RFC 8654 Section 5](https://www.rfc-editor.org/rfc/rfc8654#section-5)).
Ze sends Message Header Error / Bad Message Length (NOTIFICATION 1/2), with
the erroneous two-octet Length as Data, and closes the connection. For example,
an UPDATE Length of 4,097 produces Data `10 01`; the reader does not wait for
the oversized body.

Fatal closure also invokes the peer lifecycle: timers and session resources
are released and the peer's Adj-RIB-In is cleared. The selecting RIB re-elects
surviving paths or removes routes with no survivor from the Loc-RIB. The route
server separately submits withdrawals from its failed-source inventory; that
does not by itself prove replacement-best delivery to recipients.
See [the Established FSM](../behavior/fsm-established.md) and
[peer lifecycle](../behavior/peer-lifecycle.md).

<!-- source: internal/component/bgp/reactor/session_read.go -- readAndProcessMessage -->
<!-- source: internal/component/bgp/reactor/session_coalesce.go -- readAndProcessCoalesced -->
<!-- source: internal/component/bgp/reactor/peer_run.go -- runOnce -->

The `plugin.PeerInfo` that `runOnce` builds for the session's wire observers carries the peer's AS as `rpc.RemoteAS`: a dynamic peer's settings hold 0 until its OPEN is negotiated, and `rpc.RemoteASOf` turns that 0 into the not-yet-known state, so an observer of the OPEN exchange sees `remote as unknown` (text) or no `remote.as` (JSON), never AS 0. See [peer lifecycle](../behavior/peer-lifecycle.md).

## The size of a NOTIFICATION Ze sends

Ze's own advertisement of capability 6 lets the peer send it messages of up to
65,535 octets, whether or not the peer advertised the capability itself. A
NOTIFICATION can copy part of such a message: the RFC 4760 Section 7 reset for
an MP_REACH_NLRI or MP_UNREACH_NLRI that cannot be parsed carries the whole
attribute as its Data. A peer that did not advertise capability 6 must not be
sent a NOTIFICATION larger than 4,096 octets
([RFC 8654 Section 5](https://www.rfc-editor.org/rfc/rfc8654#section-5)).

Every NOTIFICATION a session sends is written by `writeMessageHeld`, which
cuts the tail of the Data field to the peer's limit: 4,096 octets for a peer
that did not advertise capability 6, 65,535 for one that did. The Error Code,
the Error Subcode and the start of the Data survive, which for an attribute
error is the attribute's flags, type code and length. A cut is logged at WARN
with the original and the sent Data length, and raised on the report bus as a
recent event (`doctor-recent-events`), so `ze show errors` and `ze show doctor`
list it.

FRR and BIRD never meet this case: each raises its receive limit only when
both sides advertised capability 6 (`bgp_open_option_parse` in FRR, which sets
`peer->max_packet_size`, and `conn->ext_messages` in BIRD's OPEN handling), and neither cuts NOTIFICATION
Data. Ze keeps the receive limit RFC 8654 Section 6 sets, which follows its own
advertisement alone, so the cut is made at the send.

<!-- source: internal/component/bgp/reactor/session_write.go -- writeMessageHeld, notificationWithinPeerLimit -->
<!-- source: internal/component/bgp/message/rfc7606.go -- MPAttributeErrorNotification -->

## Regression boundaries

- `TestRFC8654ExtendedMessageDirections` asserts all four capability
  combinations, including the two asymmetric encoding components.
- `TestRFC8654ReceiveLimitFollowsLocalOPEN` exchanges OPENs and checks both
  readers at Length 4,096, 4,097 and 65,535, including exact accepted payloads
  and rejected-length NOTIFICATION data.
- `TestRFC8654NotificationToPeerWithoutExtendedMessage` sends a 4,832-octet
  UPDATE whose MP_UNREACH_NLRI overruns, after real OPENs in which Ze
  advertises capability 6, and reads the NOTIFICATION off the socket: exactly
  4,096 octets when the peer omitted the capability, the whole 4,830 when it
  advertised it.
- `TestRFC8654AnnouncementAccumulation` feeds standard-sized announcements
  through the accumulating reader, compares exact combined consumer payloads
  beyond 4,096 through 65,535 octets, and checks overflow/KEEPALIVE flushes.
- `TestRFC8654SendLimitFollowsPeerOPEN` observes actual emitted UPDATEs after
  each OPEN combination and checks that splitting preserves all withdrawals.
- `TestRFC8654AdvertisementDoesNotExtendControlBounds` asserts that OPEN and
  KEEPALIVE bounds do not expand.
- `TestRFC8654FatalLengthReleasesInstalledRoutes` seeds the real RIB and a
  recipient session before the fatal header, then asserts notification, EOF,
  storage cleanup, resource release and downstream withdrawals.
  `TestRFC8654ValidLengthRetainsInstalledRoutes` supplies the adjacent valid
  4,096-octet case and observes its changed MED in storage and recipient TCP.
  These assertions cover final cleanup, not the ordering of final route-owner
  release versus outbound advertisement admission.
- `TestRFC8654ExtendedAttributeDiscard` isolates malformed ATOMIC_AGGREGATE
  and AGGREGATOR against their valid counterparts through both readers.
  `TestRFC8654TreatAsWithdrawRemovesInstalledRoutes` observes actual RIB
  removal, downstream withdrawal and recovery after a malformed extended UPDATE.
  Its recovery UPDATE changes ORIGIN and MED: both prefixes must carry the
  exact new attributes in Adj-RIB-In and recipient TCP, and the recovered MED
  must appear in both Loc-RIB publications and selected paths. This observes
  the selected-path contract without requiring an optional UPDATE handle from
  a control-plane re-election.
- `TestRFC8654ExtendedDuplicateAttributes` compares the exact consumer attribute
  section after removing later recognized and unrecognized duplicates.
  `TestRFC8654ExtendedDuplicateMPResets` checks the MP exception: one occurrence
  is accepted, a second causes NOTIFICATION 3/1 with no additional dispatch.
- `TestRFC8654ExtendedTwoFamilyWithdrawalRecovery` isolates the extra synthesized
  MP-family dispatch with actual RIB and Loc-RIB removal and recipient TCP
  withdrawals. An unrelated IPv6 route survives, and both withdrawn routes
  recover on the same session. These receive-path cases compose with the
  clause-specific RFC 7606 tests; they are not a claim that selected malformed
  UPDATEs alone prove every referenced RFC 7606 obligation.
- `TestRFC8654FatalLengthReelectsAlternateBest` requires replacement attributes
  on recipient TCP after the fatal event and a single Loc-RIB replacement,
  without transient removal. Source-DOWN recovery queries the selecting RIB
  through the strict applied-delivery fence and one destination writer operation.
- `TestRFC7606CoalescedMalformedNLRIBoundaries` checks each original NLRI
  boundary through both readers, with standard and extended messages and
  ADD-PATH. A truncated /24 cannot consume the next UPDATE's default route.
  The reader dispatches a preceding valid announcement before NOTIFICATION 3/10.
- `TestRFC7606DiagnosticWireAndMPNLRI` requires separate original-message error
  records, exact header-inclusive wire hex, and legacy plus MP NLRI lists.
  IPv4, IPv6 and typed MP inputs compose with valid-input silence and the
  disabled-debug allocation guard. First-AS cases retain original bytes before
  Partial stamping or in-place discard, and use reconstructed OLD-speaker paths
  with both AGGREGATOR gate outcomes. A separate NEXT_HOP policy control requires
  an explicitly processed representation rather than claiming original wire.
  Empty MP_REACH plus a late first-AS or tunnel-endpoint error requires session
  reset with no consumer UPDATE or false End-of-RIB. Matching-AS, valid-endpoint
  and real-NLRI controls separate that requirement from valid empty input and
  ordinary withdrawal handling.
- `TestReceiveAdmissionSurvivesIdleTransition` stages a timer transition while
  an unexpected UPDATE is blocked at the existing session mutex. It requires
  FSM rejection and connection cleanup without an unclassified dispatch or EOR.

<!-- source: internal/component/bgp/reactor/rfc7606_receive_boundary_test.go -- TestRFC7606CoalescedMalformedNLRIBoundaries, TestRFC7606DiagnosticWireAndMPNLRI, TestReceiveAdmissionSurvivesIdleTransition -->

Fixture presence, native execution and fresh discrimination records are separate
proof obligations.
RFC 4271 Section 6 does not require a socket write to precede an unrelated
plugin's Adj-RIB-In cleanup. The route server retains compact withdrawal records
for its departure worker, which sends a departed source's records after the
DOWN handler has returned, and the forwarding queue retains its own work.
Two tests pause the output toward the recipient. They assert that its Adj-RIB-Out
still names the failed source meanwhile and that no withdrawal has reached it, and
that the withdrawal or the alternate reaches it afterwards:
`TestRFC8654FatalLengthHoldsRouteOwnerUntilRecoveryAdmission` on the route-server
path and `TestRFC8654FatalLengthOrdinaryRIBHoldsSourceOwnerUntilSelectedOutput`
on the ordinary `bgp-rib` path. Both also check the source lease, which is Ze's own
design and no requirement of an RFC. On the route-server path the lease can end before
the write to a client that reads slowly or loads its first table
([a departure and a client that cannot take it yet](../plugin/rib-storage-design.md#reflector-optional-replay-reads-and-current-replay-obligations)). See the
[RFC summary's proof boundaries](../../../standards/rfc/short/rfc8654.md#proof-boundaries).

<!-- source: internal/component/bgp/reactor/rfc8654_fatal_owner_order_test.go -- TestRFC8654FatalLengthHoldsRouteOwnerUntilRecoveryAdmission, TestRFC8654FatalLengthOrdinaryRIBHoldsSourceOwnerUntilSelectedOutput -->
<!-- source: internal/core/bgp/capability/rfc8654_extended_message_test.go -->
<!-- source: internal/component/bgp/reactor/rfc8654_directional_session_test.go -->
<!-- source: internal/component/bgp/reactor/rfc8654_fatal_length_cleanup_test.go -->
<!-- source: internal/component/bgp/reactor/rfc_receive_session_dispatch_test.go -->
<!-- source: internal/component/bgp/reactor/rfc8654_rib_recovery_test.go -->
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- emitPurgedWithdraws -->
<!-- source: internal/component/bgp/plugins/rs/server_handlers.go -- handleStateDown, enqueueDeparture, sendBatchedWithdrawals -->

The named FRR interop scenarios exercise a real producer and consumer. An
OPEN-only fixture relay makes asymmetric advertisements visible to Ze because
FRR 10.3.1 applies a bilateral gate itself. The relay does not rewrite UPDATEs.
Its results establish Ze's directional behavior, not native asymmetric
conformance by FRR. See [interop testing](../testing/interop.md).

