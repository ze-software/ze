# MP_REACH_NLRI and MP_UNREACH_NLRI Ordering

## Key Insight

**MP_REACH_NLRI and MP_UNREACH_NLRI are NOT attributes in the semantic sense.**

They are NLRI encoded as attributes - a wire format hack to carry non-IPv4 address families in the Path Attributes field (RFC 4760).

<!-- source: internal/core/bgp/attribute/attribute.go -- AttrMPReachNLRI (14), AttrMPUnreachNLRI (15) -->

## Why This Matters

Path attributes (ORIGIN, AS_PATH, NEXT_HOP, COMMUNITIES, etc.) **apply to** NLRI. Semantically:

```
Attributes → describe → NLRI
```

That was the original argument for placing MP_REACH_NLRI after the attributes
that describe it. RFC 7606 Section 5.1 settles the question the other way, and
Ze follows it: see Generation Strategy.

## Generation Strategy

Every UPDATE Ze composes puts the MP attributes first. `attribute.OrderAttributes`
decides the order:

1. **MP_UNREACH_NLRI** (withdrawals), if present
2. **MP_REACH_NLRI** (announcements), if present
3. **Every other attribute in ascending type-code order**

RFC 7606 Section 5.1: "The MP_REACH_NLRI or MP_UNREACH_NLRI attribute (if
present) SHALL be encoded as the very first path attribute in an UPDATE
message."

```
+-----------------------------------------+  first path attribute
| MP_UNREACH_NLRI (15) - withdrawals      |
| MP_REACH_NLRI (14) - announcements      |
+-----------------------------------------+
| Other attributes, by type code          |
|   - ORIGIN (1)                          |
|   - AS_PATH (2)                         |
|   - NEXT_HOP (3) - for IPv4 only        |
|   - ... CLUSTER_LIST (10) ...           |
|   - EXTENDED_COMMUNITIES (16) ...       |
+-----------------------------------------+
```

Every builder that writes a block from scratch reaches this order: the message
package through `WriteAttributesOrdered`, the reactor announce rails through
`attrEmitter`, and the splitters by writing each MP chunk ahead of the base
attributes. A route therefore leaves the daemon as one byte string whichever
builder produced it.

<!-- source: internal/core/bgp/attribute/origin.go -- OrderAttributes, WriteAttributesOrdered -->
<!-- source: internal/component/bgp/message/update_build.go -- BuildUnicast writes through WriteAttributesOrdered -->
<!-- source: internal/core/bgp/attribute/mpnlri.go -- MP_REACH_NLRI, MP_UNREACH_NLRI encoding -->
<!-- source: internal/component/bgp/message/rfc7606_mp_first_test.go -- TestRFC7606Section51MPAttributeEncodedFirst -->

**Rationale:** RFC 7606 updates RFC 4271, so its SHALL wins for codes 14 and 15
and RFC 4271's SHOULD orders the rest. MP_UNREACH_NLRI leads MP_REACH_NLRI
because a withdrawal precedes an announcement, as Withdrawn Routes precede NLRI
in RFC 4271 Section 4.3. Section 5.1 also forbids the two in one UPDATE, so that
choice only matters for a block a caller has not yet split.

### Relayed UPDATEs lead with the MP attribute too

Ze is the sender of what it relays, so a relayed UPDATE leaves Ze in the same
order. The relay changes nothing it does not have to: an UPDATE whose MP
attribute already leads is handed on as received, and one whose sender put the
MP attribute elsewhere is relayed with the MP attribute moved to the front
(MP_UNREACH_NLRI, then MP_REACH_NLRI) and every other byte unchanged. Owner
ruling of 2026-10-19: "reorder only when the sender's order is wrong".

`message.MPAttributesTrail` decides whether the order is wrong, and
`message.WriteMPAttributesFirst` moves the attributes. Every relay producer uses
them or reaches the same order:

| Producer | A trailing MP attribute |
|----------|-------------------------|
| `buildFwdBody`, same context | `fwdReorderMPFirst` copies the body into a read-pool buffer with the MP attribute first |
| `buildFwdBody`, re-encoded for the destination | `fwdMPFirstUpdate` copies the attribute section with the MP attribute first. The re-encode keeps the source's order (`wireu.TranscodeASPath` appends AS4_PATH last), so the source's verdict holds |
| A split (`SplitWireUpdate`, `Splitter.SplitCompliant`) | Each chunk is written MP first, as for a composed UPDATE |
| A per-destination rebuild (`buildModifiedPayload`) | `attrEmitter.emitMP` writes every MP attribute, sourced or added, ahead of the rest. An attribute the rebuild adds (LOCAL_PREF toward an internal peer, ORIGINATOR_ID and CLUSTER_LIST on reflection) takes its ascending type-code place among the other attributes, and `attrEmitter.run` does not read the sourced MP attribute's position for it, so the rebuilt bytes are the same wherever the sender put the MP attribute |
| A stored route replayed (`writeRelayPayload`) | The synthesized MP_REACH_NLRI is written first |
| An originated UPDATE an export filter replaced (`writeOrdinaryUpdateBody`) | The override's attribute section is copied into a read-pool buffer with the MP attribute first. An originated UPDATE no filter replaced is composed MP first and is not walked |

The check costs nothing per destination peer. `wireu.WireUpdate.MPAttributesTrail`
shares the cached shape verdict `MixesNLRIFields` computes once per received
UPDATE (see "Where requirement 2 is enforced"), so a compliant UPDATE pays one
bool read and keeps the zero-copy forward with no allocation.

<!-- source: internal/component/bgp/message/rfc7606_shape.go -- MPAttributesTrail, WriteMPAttributesFirst -->
<!-- source: internal/component/bgp/wireu/wire_update.go -- WireUpdate.MPAttributesTrail, ensureShape -->
<!-- source: internal/component/bgp/reactor/forward_body.go -- buildFwdBody, fwdReorderMPFirst, fwdMPFirstUpdate -->
<!-- source: internal/component/bgp/reactor/forward_build.go -- attrEmitter.emitMP -->
<!-- source: internal/component/bgp/reactor/relay_payload.go -- writeRelayPayload -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeOrdinaryUpdateBody -->
<!-- source: internal/component/bgp/reactor/rfc7606_forward_mp_first_test.go -- TestForwardMovesTrailingMPAttributeFirstSameContext, TestForwardLeadingMPAttributeKeepsZeroCopy -->

## RFC Compliance Analysis

**RFC 4271 Section 5** recommends (SHOULD) ordering path attributes by ascending
type code. RFC 4760 assigned type code 14 to MP_REACH_NLRI and 15 to
MP_UNREACH_NLRI. Strict type-code ordering would place announcements (14)
before withdrawals (15), contradicting the withdrawal-first principle that
RFC 4271 Section 4.3 established by placing Withdrawn Routes before NLRI in
the UPDATE wire format. This was an oversight in RFC 4760's type code
assignment.

**RFC 7606 Section 5.1** (the major BGP error handling fixup RFC, updates both
RFC 4271 and RFC 4760) addresses this with two requirements:

1. "The MP_REACH_NLRI or MP_UNREACH_NLRI attribute (if present) SHALL be
   encoded as the very first path attribute in an UPDATE message."

2. "An UPDATE message MUST NOT contain more than one of the following:
   non-empty Withdrawn Routes field, non-empty Network Layer Reachability
   Information field, MP_REACH_NLRI attribute, and MP_UNREACH_NLRI attribute."

Requirement 2 means MP_REACH and MP_UNREACH **cannot appear in the same
UPDATE** per RFC 7606. Each UPDATE carries either announcements or withdrawals
for multiprotocol families, never both. This eliminates the intra-message
ordering question entirely.

Requirement 1 means whichever MP attribute is present goes first, before all
regular attributes. This supersedes RFC 4271's type-code ordering for these
attributes.

### Where requirement 2 is enforced

The obligation binds the SENDER, and ze is the sender of the bytes it relays
even when another speaker composed them. "We only forward what we received" is
a policy choice, not an exemption. So the restriction is enforced at every point
where ze puts an UPDATE on the wire, not only where it builds one:

| Point | Enforcement |
|-------|-------------|
| Origination | Compliant by construction: announcements set NLRI without Withdrawn Routes, withdrawals are withdraw-only |
| Origination, after an export filter replaced the body | `writeOrdinaryUpdateBody` splits the override with `Splitter.SplitCompliant`, because the override is whatever the filter returned |
| Re-chunking an oversized UPDATE | `buildCombinedUpdates` and `Splitter.splitUpdateWithMP` drain each component into its own message |
| Relay, same context | `buildFwdBody` splits when the shape mixes, as well as when the size overflows |
| Relay, re-encoded for the destination | Same, via `Splitter.SplitCompliant` |

`message.NLRIBearingFieldCount` is the single definition of how many of the four
fields an UPDATE carries; both the wire and parsed paths call it rather than
each keeping their own notion of "mixed".

The relay check has to be cheap, because a route reflector runs it once per
destination. `wireu.WireUpdate.MixesNLRIFields` caches the verdict on the
received UPDATE, whose pointer is shared across the per-peer forward loop, so
the attribute walk is paid once per message rather than once per peer (measured
3.3ns against 51.7ns, both allocation-free). A compliant single-field UPDATE
therefore still takes the zero-copy path: the received bytes are handed to the
destination without a parse or a copy.

<!-- source: internal/component/bgp/message/rfc7606_shape.go -- NLRIBearingFieldCount, the single definition -->
<!-- source: internal/component/bgp/reactor/forward_body.go -- buildFwdBody, both relay branches -->
<!-- source: internal/component/bgp/wireu/split.go -- SplitWireUpdate, shape as well as size -->

Receiving is deliberately unaffected: requirement 3 of the same section obliges
ze to accept these fields in any position or combination, and it does.

### A relayed UPDATE that advertises nothing gains no attribute

A different RFC, the same concern: the shape of an UPDATE ze relays.

RFC 7606 Section 5.1 governs how many NLRI-bearing fields one message carries.
RFC 4271 Section 4.3 governs what a message carrying NONE of them holds. An
UPDATE that withdraws only "will not include path attributes or Network Layer
Reachability Information".

Section 6.3 makes the alternative a wire error. "If any of the well-known
mandatory attributes are not present, then the Error Subcode MUST be set to
Missing Well-known Attribute."

FRR 10.3.1 answers a relayed withdrawal that carries one stamped attribute with
`Missing well-known attribute <TYPE>`, then `rcvd UPDATE with errors in attr(s)!!
Withdrawing route`. It names whichever well-known mandatory attribute it misses
first, so the type depends on what was stamped: `AS_PATH` measured 2026-08-04 in
interop scenario 53, where a lone NEXT_HOP was added. The withdrawal never takes
effect, and the route stays live at the peer. An RFC 4724 Section 2 End-of-RIB
stops being a marker under the same stamp.

Five per-destination rules add an attribute during a relay. Every one of them
used to add it whatever the UPDATE carried:

| Rule | Producer | RFC |
|------|----------|-----|
| AS_PATH prepend to an external peer | `wireu.ASPathEdit.Record` | 4271 Section 5.1.2 |
| next-hop rewrite (export-chain `next-hop:self`, eBGP `next-hop:auto`, or `policy { statement }`) | `applyEgressNextHopIntent` / `applyNextHopWireForBase` | 4271 Section 5.1.3 |
| reflection attributes to an internal peer | `forwardUpdateCore`, `reactorForwardRS`, landing on `originatorIDHandler` and `clusterListHandler` | 4456 Section 8 |
| egress community tag | `filter_community`'s egress step, landing on `genericCommunityHandler` | 7947 Section 2.3.2.2 |
| a policy chain's sets on any code | `runIngressPolicyChainMeta` / `runEgressPolicyChainForPeer`, landing on `genericAttrSetHandler` | operator policy |

The first is gated in `ASPathEdit.Record`, the only frame that holds the whole
payload. The other four are gated in ONE place, `planAttr`
(`reactor/forward_build.go`). That is the only place an `AttrModHandler` runs. A
code absent from the source is not planned when the body being written carries no
reachable NLRI.

Rewriting an attribute the source already holds stays allowed. Presence is what a
receiver's well-known-mandatory check reads, and re-encoding an AS_PATH that rode
along is still owed (RFC 6793 Section 4.2.2).

One gate rather than one guard per rule, for four reasons:

- `buildModifiedPayload` is reached from five drivers, not one.
- A driver cannot tell CREATE from MODIFY. Only `planAttr` knows `src == nil`.
- One producer lives in a plugin package that cannot see a reactor-local flag.
- The question must be asked of the body the rebuild WRITES. An export chain that
  denies every prefix passes an empty `nlriOverride`, so a source-only reading
  calls an emptying body an advertisement. The same holds for MP_REACH_NLRI: an
  `AttrModReplaceNLRI` op that empties its NLRI drops the attribute, so a body
  whose only advertisement was that MP_REACH_NLRI counts as not advertising
  (`advertiseGate.mpReachWritten`).

The question has two implementations, and a test holds them together.
`wireu.PayloadAdvertisesNLRI` answers it for a payload in hand, for callers that
hold nothing else (`ASPathEdit.Record`, the RFC 9234 OTC gate).
`advertiseGate.advertises` answers it inside the rebuild from values
`buildModifiedPayload` already computed (the attribute end, the span index), and
applies the legacy NLRI override and the `AttrModReplaceNLRI` ops on top, because
the body it asks about is not written yet.
`TestAdvertiseGateAgreesWithPayloadAdvertisesNLRI` runs both over every source
shape with no override and no op. The gate is asked lazily, so a rebuild that
only rewrites existing attributes never asks.
When every code is refused the rebuild reports "nothing to apply". A relayed
withdrawal therefore keeps the zero-copy forward path.

The AGGREGATOR discard shows what the gate refuses and what it lets through.
`ASPathEdit.Record` discards a malformed AGGREGATOR before it dispatches to a rail,
because no width and no prepend makes an unreadable length readable (RFC 7606
Section 7.7). The suppress that performs the discard names an attribute the source
already carries, so it is a MODIFY and the gate passes it. The ATTR_TOMBSTONE that
records the discard is a CREATE, so on a body with no reachable NLRI the gate refuses
it. A withdrawal loses the record of the discard, never the discard.

<!-- source: internal/component/bgp/wireu/advertise.go -- PayloadAdvertisesNLRI, the payload-only implementation -->
<!-- source: internal/component/bgp/reactor/forward_build.go -- advertiseGate, advertiseGate.mpReachWritten, planAttr create-versus-modify gate -->
<!-- source: internal/component/bgp/reactor/rfc4456_forward_build_withdraw_shape_test.go -- TestAdvertiseGateAgreesWithPayloadAdvertisesNLRI -->
<!-- source: internal/component/bgp/wireu/aspath_slot.go -- ASPathEdit.Record, recordAggregatorDiscard, the AS_PATH half -->
<!-- source: test/interop/scenarios/bgp-relay-withdraw-nexthop-self-frr -- FRR accepts the withdrawal with next-hop-self on -->
<!-- source: test/interop/scenarios/bgp-relay-withdraw-reflector-frr -- FRR accepts the reflected withdrawal -->

**Ze meets requirements 1 and 2 for every UPDATE it sends, composed or relayed:**

- **MP_UNREACH first:** Compliant. Withdrawal is the first attribute, matching
  both RFC 7606's SHALL and RFC 4271's withdrawal-first wire format.

- **MP_REACH first:** Compliant. A relayed UPDATE whose sender placed it
  elsewhere is reordered (see "Relayed UPDATEs lead with the MP attribute too").

<!-- source: internal/component/bgp/message/rfc7606_mp_first_test.go -- TestRFC7606Section51MPAttributeEncodedFirst -->

## Compatibility

Ze must still handle legacy UPDATEs that combine MP_REACH and MP_UNREACH (pre-
RFC 7606 implementations). RFC 7606 Section 5.1 notes: "Since older BGP
speakers may not implement these restrictions, an implementation MUST still be
prepared to receive these fields in any position or combination."

For ze's own outbound UPDATEs, the ordering is:
1. RFC 4271 Section 5: receivers MUST accept attributes in any order
2. RFC 7606 Section 5.1: MP attributes SHALL be first (ze complies for what it
   composes and for what it relays)
3. The SHOULD for type-code ordering is overridden by the SHALL in RFC 7606

## Implementation Notes

- When splitting large MP_REACH_NLRI, regenerate the MP attribute with chunked NLRI
- Regular attributes can be copied verbatim to each split UPDATE
- MP_UNREACH_NLRI splitting follows the same pattern
- Chunk boundaries come from the registered native `nlrisplit` walk, not a
  second family-size table. The generic chunker uses the withdrawal framer so
  labeled announcements and Compatibility-bearing withdrawals share their
  length envelope without interpreting the label stack.
- `SplitMPNLRI` stops after the first complete route beyond the byte limit.
  Repeated calls therefore do not rescan the remaining section. A malformed
  route encountered before that stop is refused, including when the whole
  section fits; `ChunkMPNLRI` validates the complete section.

<!-- source: internal/component/bgp/message/update_split.go -- UPDATE message splitting -->
<!-- source: internal/component/bgp/message/chunk_mp_nlri.go -- MP NLRI chunking -->

## References

- RFC 4760 Section 3: MP_REACH_NLRI format
- RFC 4760 Section 4: MP_UNREACH_NLRI format
- RFC 4271 Section 5: "A BGP speaker MUST be prepared to accept attributes in any order"

---

**Created:** 2026-01-01
