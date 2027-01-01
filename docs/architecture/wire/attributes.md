# BGP Path Attributes Wire Format

## TL;DR (Read This First)

| Concept | Description |
|---------|-------------|
| **Header** | Flags (1) + Type (1) + Length (1-2 bytes) |
| **Flags** | 0x80=Optional, 0x40=Transitive, 0x20=Partial, 0x10=ExtLen |
| **Key Codes** | 1=ORIGIN, 2=AS_PATH, 3=NEXT_HOP, 4=MED, 5=LOCAL_PREF |
| **ASN4 Impact** | AS_PATH uses 2-byte ASNs by default, 4-byte with ASN4 cap |
| **Key Types** | `Attribute` interface, `AttributeCode`, `AttributeFlags` |

**When to read full doc:** Attribute parsing, new attribute types, ASN4 encoding.
<!-- source: internal/core/bgp/attribute/attribute.go -- AttributeCode, AttributeFlags, Attribute interface -->

---

**Source:** RFC 4271, various RFCs, ExaBGP `bgp/message/update/attribute/`
**Purpose:** Document wire format for all BGP path attributes

---

## Attribute Header Format

All path attributes share a common header:

```
 0                   1                   2
 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|  Attr. Flags  |  Attr. Type   |    Length     |  (1 byte length)
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
         or
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|  Attr. Flags  |  Attr. Type   |         Length (2 bytes)      |  (extended length)
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```
<!-- source: internal/core/bgp/attribute/attribute.go -- ParseHeader, WriteHeaderTo -->

### Attribute Flags

```
 0 1 2 3 4 5 6 7
+-+-+-+-+-+-+-+-+
|O|T|P|E|  Rsv  |
+-+-+-+-+-+-+-+-+
```

| Bit | Name | Value | Description |
|-----|------|-------|-------------|
| 0 | Optional | 0x80 | 1=Optional, 0=Well-known |
| 1 | Transitive | 0x40 | 1=Transitive, 0=Non-transitive |
| 2 | Partial | 0x20 | 1=Partial (set by non-originating AS) |
| 3 | Extended Length | 0x10 | 1=2-byte length, 0=1-byte length |
| 4-7 | Reserved | | Must be 0 |
<!-- source: internal/core/bgp/attribute/attribute.go -- FlagOptional, FlagTransitive, FlagPartial, FlagExtLength -->

**The reserved bits are cleared on every UPDATE Ze writes.** Received bits 4-7
are ignored, and a relay that copies the received attribute bytes would send
them on. `writeUpdateBody`, the writer every UPDATE funnels through, clears them
in the session's private copy of the body, the raw diagnostic write included,
in the same walk that removes LARGE_COMMUNITY repeats, clears the Prefix-SID
Label-Index fields, clears the Reserved octet of MP_REACH_NLRI (RFC 4760 Section
3), and writes 0x800000 into the Compatibility field of every
labeled-unicast and VPN withdrawal in MP_UNREACH_NLRI (RFC 8277 Section 2.4).
The same walk, `normalizeTransmittedUpdateAt`, removes non-transitive extended
communities towards an external peer (see
[attribute 16](#16-extended_community-code-16)) and zeroes the Reserved octets
`[2..6]` of an RFC 8097 `0x43/0x00` it sends.
No other flag bit is touched.
<!-- source: internal/component/bgp/reactor/session_egress_normalize.go -- normalizeTransmittedUpdate, normalizeTransmittedUpdateAt -->

### Flag Combinations

| Attribute Type | Flags |
|----------------|-------|
| Well-known Mandatory | 0x40 (Transitive) |
| Well-known Discretionary | 0x40 (Transitive) |
| Optional Transitive | 0xC0 (Optional + Transitive) |
| Optional Non-transitive | 0x80 (Optional only) |

These are the base flags. An accepted optional transitive attribute whose
Partial bit arrived set must keep that bit when its value is rebuilt (RFC 4271
Section 5). Generic Set handlers preserve it for surviving attributes such as
AGGREGATOR, as do the community handlers.
Well-known and optional non-transitive attributes do not inherit it. A new
attribute has no received bit to preserve; the rules for attaching it still
belong to its producer. Suppressing an attribute removes it altogether.
<!-- source: internal/component/bgp/reactor/filter_delta_handlers.go -- genericAttrSetHandler -->
<!-- source: internal/component/bgp/plugins/filter_community/handler.go -- emitCommunity -->

Which shape each attribute owes is declared once, per type code, and ze judges a received
flags octet against that declaration: a conflicting Optional or Transitive bit is
treat-as-withdraw (RFC 7606 Section 3.c), unless the attribute's own RFC mandates other
handling. MP_REACH_NLRI and MP_UNREACH_NLRI carry a session reset, whose NOTIFICATION is
3/9 with the whole attribute as Data (RFC 4760 Section 7), and a transitive AIGP an
attribute discard. An attribute ze does not recognize fixes no values, so its flags are
never judged.

The declaration travels with the registration. `attribute.RegisterName` takes the type
code, the display name and the flags specification in one call, and it is the only writer
of all three registries, so an attribute cannot become recognized without stating what its
flags must be. A plugin declares its own attribute that way: BGP-LS (29) in
`plugins/nlri/ls/register.go` and OTC (35) in `plugins/role/register.go` each pass one of
`WellKnownFlags`, `OptionalTransitiveFlags` or `OptionalNonTransitiveFlags`, the only
constructors of a `FlagsSpec`. The zero value declares nothing, and `RegisterName` panics
on it at startup rather than registering an attribute whose flags nothing judges.
<!-- source: internal/core/bgp/attribute/flags_spec.go -- flagsSpecs, AttributeCode.FlagsConflict -->
<!-- source: internal/core/bgp/attribute/attribute.go -- RegisterName -->

---

## Attribute Type Codes

<!-- source: internal/core/bgp/attribute/attribute.go -- AttributeCode constants -->

| Code | Hex | Name | Flags | RFC | Status |
|------|-----|------|-------|-----|--------|
| 1 | 0x01 | ORIGIN | 0x40 (WK-M) | RFC 4271 | implemented |
| 2 | 0x02 | AS_PATH | 0x40 (WK-M) | RFC 4271 | implemented |
| 3 | 0x03 | NEXT_HOP | 0x40 (WK-M) | RFC 4271 | implemented |
| 4 | 0x04 | MULTI_EXIT_DISC | 0x80 (O-NT) | RFC 4271 | implemented |
| 5 | 0x05 | LOCAL_PREF | 0x40 (WK-D) | RFC 4271 | implemented |
| 6 | 0x06 | ATOMIC_AGGREGATE | 0x40 (WK-D) | RFC 4271 | implemented |
| 7 | 0x07 | AGGREGATOR | 0xC0 (O-T) | RFC 4271 | implemented |
| 8 | 0x08 | COMMUNITY | 0xC0 (O-T) | RFC 1997 | implemented |
| 9 | 0x09 | ORIGINATOR_ID | 0x80 (O-NT) | RFC 4456 | implemented |
| 10 | 0x0A | CLUSTER_LIST | 0x80 (O-NT) | RFC 4456 | implemented |
| 14 | 0x0E | MP_REACH_NLRI | 0x80 (O-NT) | RFC 4760 | implemented |
| 15 | 0x0F | MP_UNREACH_NLRI | 0x80 (O-NT) | RFC 4760 | implemented |
| 16 | 0x10 | EXTENDED_COMMUNITY | 0xC0 (O-T) | RFC 4360 | implemented |
| 17 | 0x11 | AS4_PATH | 0xC0 (O-T) | RFC 6793 | implemented |
| 18 | 0x12 | AS4_AGGREGATOR | 0xC0 (O-T) | RFC 6793 | implemented |
| 22 | 0x16 | PMSI_TUNNEL | 0xC0 (O-T) | RFC 6514 | not implemented |
| 23 | 0x17 | TUNNEL_ENCAP | 0xC0 (O-T) | RFC 9012 | parsed; carrier-aware receive validation |
| 24 | 0x18 | TRAFFIC_ENGINEERING | 0x80 (O-NT) | RFC 5543 | receive validation |
| 25 | 0x19 | IPV6_EXT_COMMUNITY | 0xC0 (O-T) | RFC 5701 | implemented |
| 26 | 0x1A | AIGP | 0x80 (O-NT) | RFC 7311 | implemented |
| 29 | 0x1D | BGP_LS | 0x80 (O-NT) | RFC 9552 (RFC 7752) | implemented (plugin `bgp-nlri-ls`) |
| 32 | 0x20 | LARGE_COMMUNITY | 0xC0 (O-T) | RFC 8092 | implemented |
| 35 | 0x23 | OTC | 0xC0 (O-T) | RFC 9234 | implemented (plugin `bgp-role`; the length is judged on receipt from every peer, in `message/rfc9234.go`) |
| 40 | 0x28 | BGP_PREFIX_SID | 0xC0 (O-T) | RFC 8669, RFC 9252 | parsed (TLVs kept whole, decoded for JSON) |
| 128 | 0x80 | ATTR_SET | 0xC0 (O-T) | RFC 6368 | receive validation |
| 252 | 0xFC | ATTR_TOMBSTONE | 0x80/0xC0 (O, T mirrors discarded attr) | draft-mangin-idr-attr-tombstone-00 | marker implemented, Section 5.3 egress clear not implemented (provisional code point) |

Tunnel carrier constraints derive only from reachable legacy NLRI and
MP_REACH_NLRI. MP_UNREACH_NLRI is independently syntax-validated; a withdrawn
family does not constrain an unrelated announcement's tunnel type or endpoints.
RFC 9012 Section 6 carriers require exactly one Tunnel Egress Endpoint per TLV.
The receiver removes entire TLVs with invalid endpoint count, encoded length,
or an IPv4/IPv6 address whose most-specific IANA Special-Purpose Address Space
record explicitly marks Destination or Forwardable false. Invalid framing or
no surviving TLV invokes treat-as-withdraw when the original UPDATE carries
reachable NLRI. Otherwise RFC 7606 Section 5.2 escalates the error to session
reset; an empty MP_REACH attribute does not satisfy that reachability condition.
Private, shared, ULA and benchmarking addresses remain valid when both fields
permit them; this is not a global reachability or address-ownership test.

A raw policy filter's answer, a whole UPDATE body handed back on the import or
the export chain, passes the same check before ze installs or sends it:
`decodeFilterRawOverride` runs `applyTunnelEncap` over the answer, so its
invalid TLVs are removed too. An answer whose tunnel framing is invalid, or
that keeps no TLV, is refused as a filter failure: the import chain drops the
route and the export chain suppresses it toward that peer.
<!-- source: internal/component/bgp/reactor/filter_chain.go -- decodeFilterRawOverride, filterRawTunnelEncap -->

Actual SR Policy carriers (AFI 1 or 2, SAFI 73) require exactly one type-15 TLV
and ignore endpoint, color, UDP, and protocol sub-TLVs under RFC 9830 Sections
2.2 and 2.3. IPv4 unicast with tunnel type 15 is not an SR Policy carrier.
A SAFI 73 MP_REACH_NLRI that carries NLRI in an UPDATE with no attribute 23 is
treat-as-withdraw under RFC 9830 Section 4.2.1 ("The Tunnel Encapsulation
Attribute MUST be attached to the BGP UPDATE message") and Section 5; an
MP_REACH with no NLRI, or an MP_UNREACH-only withdrawal, needs no attribute 23.
`applyTunnelEncap` makes this check before it returns for an UPDATE without
the attribute. This validation does not provide SRPM/headend support, a tunnel dataplane
consumer, or the optional origin-AS ownership procedure. AFI zero still means
the next hop without classifying it here; unknown endpoint AFIs remain opaque.

The pure `ipregistry` core leaf embeds the canonical
[IPv4](https://www.iana.org/assignments/iana-ipv4-special-registry/iana-ipv4-special-registry.xml)
and [IPv6](https://www.iana.org/assignments/iana-ipv6-special-registry/iana-ipv6-special-registry.xml)
XML snapshots. Both shipped snapshots have IANA update date 2025-10-09.
They are parsed once; lookup is immutable, offline and allocation-free.
Longest-prefix selection preserves allowed exceptions and blank/N/A fields,
which are not false and do not inherit a less-specific record's prohibition.
IPv4-mapped IPv6 endpoints remain IPv6 and match that registry's mapped block.
Lookup distinguishes invalid input and an uninitialized registry from a valid
address with no special-purpose entry; only successfully parsed data is used.

`./le data ip-special-purpose update` deliberately refreshes the two fixed IANA
sources, validating both complete datasets before writing either snapshot.
It is not part of offline aggregate generation and does not run during BGP
receipt or builds. Fetch/parse failure preserves both existing files; the two
filesystem writes are not an atomic pair. The XML is the sole shipped dataset,
not a hand-maintained deny list or a second generated prefix table.
<!-- source: internal/core/ipregistry/registry.go -- Parse, Lookup, Registry.Lookup -->
<!-- source: internal/le/data/ipspecialpurpose/registry.go -- Write -->
<!-- source: internal/le/data/ipspecialpurpose/register.go -- init -->
<!-- source: internal/component/bgp/reactor/session_tunnel_encap.go -- applyTunnelEncap, tunnelTLVLayout, tunnelEndpointValid -->

Legend: WK=Well-known, O=Optional, M=Mandatory, D=Discretionary, T=Transitive, NT=Non-transitive.
Unimplemented attributes are parsed as opaque (raw bytes preserved for forwarding).

### ATTR_SET receive validation

RFC 6368 Section 5 defines this value envelope:

```
Value offset 0              4
             +--------------+------------------------------+
             | Origin AS(4) | Inner path attributes (...)  |
             +--------------+------------------------------+
Inner offset 0       1       2              3 or 4
             +-------+-------+--------------+--------------+
             | Flags | Code  | Length(1/2)  | Value (...)  |
             +-------+-------+--------------+--------------+
```

The inner stream uses the same registered Optional/Transitive declarations and
value validators as ordinary attributes. A malformed inner attribute makes the
enclosing ATTR_SET malformed, even when that attribute alone would receive
attribute discard. RFC 7606 Section 7.16 then treats the UPDATE as a withdrawal.
Inner AS_PATH and AGGREGATOR always use four-octet AS numbers, independent of the
outer session; customer iBGP attributes remain valid on an outer eBGP session.
An included NEXT_HOP is ignored after checking its framing. Unknown attributes
remain opaque. MP_REACH and MP_UNREACH are forbidden inside ATTR_SET, and nesting
is bounded to four levels.
<!-- source: internal/component/bgp/message/rfc7606_optional_attrs.go -- validateAttrSetDepth -->

---

## 1. ORIGIN (Code 1)

RFC 4271 - Origin of the path information.

```
+-+-+-+-+-+-+-+-+
|    Origin     |
+-+-+-+-+-+-+-+-+
```

| Value | Name | Description |
|-------|------|-------------|
| 0 | IGP | Originated in IGP |
| 1 | EGP | Originated in EGP |
| 2 | INCOMPLETE | Unknown origin |

**Length:** 1 byte
**Flags:** 0x40 (Well-known Mandatory)
<!-- source: internal/core/bgp/attribute/attribute.go -- AttrOrigin -->

---

## 2. AS_PATH (Code 2)

RFC 4271 - Sequence of ASNs traversed.

```
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
| Segment Type  | Segment Length|
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|     AS Number (2 or 4 bytes)  |  (repeated Segment Length times)
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

### Segment Types

| Type | Name | Notation |
|------|------|----------|
| 1 | AS_SET | [ ] |
| 2 | AS_SEQUENCE | ( ) |
| 3 | AS_CONFED_SEQUENCE | {( )} |
| 4 | AS_CONFED_SET | {[ ]} |

**AS Size:** 2 bytes without ASN4 capability, 4 bytes with ASN4
**Max Segment Length:** 255 ASNs per segment
<!-- source: internal/core/bgp/attribute/aspath.go -- ASPathSegmentType, ASSet, ASSequence, ASConfedSequence -->

RFC 9774 deprecates types 1 and 4, and Ze applies it on every peer but one kind.
On receive, a well-framed AS_PATH or AS4_PATH holding an AS_SET or AS_CONFED_SET
makes the UPDATE treat-as-withdraw, on every session whatever the AS width. The
exception is a peer whose config says `session as-set accept`: RFC 9774 Section 3
binds speakers "Unless explicitly configured by a network operator to do otherwise
(e.g., during a transition phase)". The leaf is that operator configuration: an
operator may set it on any peer, and `ze exabgp migrate` writes it for an ExaBGP
neighbor configured with `as-set accept`. Such a
peer keeps the route, and the AS_PATH and AS4_PATH validators still run every other
check (structure, AS 0); the send half below is unchanged for it. A
structural fault in the same AS_PATH keeps its RFC 7606 Section 7.2 description,
and a misframed AS4_PATH is not judged by this scan. On send, an UPDATE in which
any AS_PATH or AS4_PATH occurrence holds a set is written as the withdrawal of
its routes, so no set is announced. A peer that held the prefix receives the
withdrawal. Where the writer tracks what the peer holds (relay, Adj-RIB-Out
ownership), nothing reaches a peer that never held the prefix; the config
static-route and API announce rails do not track it, so they write the
withdrawal anyway, and it announces nothing. A configured raw `attribute` AS_PATH
is written beside the typed one, which is why every occurrence is judged. Raw
injection (`send bgp ... raw`) is exempt. The decoders and renderers still show
both types.
<!-- source: internal/component/bgp/message/rfc9774.go -- ASPathSetSegment, asPathSetVerdict, receivePolicy -->
<!-- source: internal/component/bgp/reactor/config_as_set.go -- applyASSetPolicy -->
<!-- source: internal/component/bgp/reactor/session_rfc9774.go -- transmittedPathHoldsSet, writeUpdateAsWithdrawal -->

On an EBGP session Ze also checks that the received AS_PATH starts with an
AS_SEQUENCE whose first AS is the peer's own, the MAY of RFC 4271 Section 6.3,
and handles an UPDATE that fails as treat-as-withdraw (RFC 7606 Section 7.2).
The check reads the path after RFC 6793 reconstruction, except for a peer
configured as AS_TRANS on a two-octet session, where it reads the AS_PATH as
received. It is on by default. RFC 7947 Section 2.2.2.2 requires that it can be
disabled per peer, for a route server that does not prepend its own AS: the
peer or group leaf `session enforce-first-as false` turns it off, and so does
a session whose own OPEN carries BGP Role RS-client. IBGP sessions never run it.
<!-- source: internal/component/bgp/reactor/session_validation.go -- firstASPeer, firstASMismatch, firstASOnWire, firstASPathMismatch -->
<!-- source: internal/component/bgp/reactor/session_validation_receive.go -- prepareRFC7606FirstAS -->

### Example

AS_PATH: (65001 65002 65003) [65004 65005], with four-octet AS numbers
```
02 03 0000FDE9 0000FDEA 0000FDEB  // SEQUENCE: 65001, 65002, 65003
01 02 0000FDEC 0000FDED           // SET: 65004, 65005
```
On a session with two-octet AS numbers each AS is two octets: `FDE9`, not
`0000FDE9`.

---

## 3. NEXT_HOP (Code 3)

RFC 4271 - Next hop IP address (IPv4 only in traditional UPDATE).

```
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                      IPv4 Address                             |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

**Length:** 4 bytes (IPv4)
**Flags:** 0x40 (Well-known Mandatory)

Note: For IPv6 and other families, next hop is in MP_REACH_NLRI. A NEXT_HOP in an
UPDATE whose legacy NLRI field is empty has its length checked and its address
ignored (`messages.md`, UPDATE).
<!-- source: internal/core/bgp/attribute/attribute.go -- AttrNextHop -->

A NEXT_HOP that Ze adds to a block without one takes the place of the
MP_REACH_NLRI, or goes before the first attribute of a higher type code (RFC 4271
Section 5). `NextHopInsertOffset` is that rule, and `WriteWithNextHop` writes a whole
block under it.
<!-- source: internal/core/bgp/attribute/nexthop_place.go -- NextHopInsertOffset, WriteWithNextHop -->

---

## 4. MULTI_EXIT_DISC (MED) (Code 4)

RFC 4271 - Multi-exit discriminator for external links.

```
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                           MED Value                           |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

**Length:** 4 bytes
**Flags:** 0x80 (Optional Non-transitive)

Lower MED is preferred.
<!-- source: internal/core/bgp/attribute/attribute.go -- AttrMED -->

---

## 5. LOCAL_PREF (Code 5)

RFC 4271 - Local preference (IBGP only).

```
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                       Local Preference                        |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

**Length:** 4 bytes
**Flags:** 0x40 (Well-known Discretionary)

Higher LOCAL_PREF is preferred. Default: 100.
<!-- source: internal/core/bgp/attribute/attribute.go -- AttrLocalPref -->

---

## 6. ATOMIC_AGGREGATE (Code 6)

RFC 4271 - Indicates route is an aggregate.

```
[Empty - Length = 0]
```

**Length:** 0 bytes
**Flags:** 0x40 (Well-known Discretionary)

Presence indicates the route is less specific than component routes.
<!-- source: internal/core/bgp/attribute/attribute.go -- AttrAtomicAggregate -->

---

## 7. AGGREGATOR (Code 7)

RFC 4271 - AS and IP address of the speaker that performed aggregation. The
address SHOULD be the speaker's BGP Identifier (RFC 4271 Section 5.1.7).

```
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|          AS Number            |    Aggregator IP Address      |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
| (Aggregator IP Address cont.) |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

**Length:** 6 bytes (2-byte AS) or 8 bytes (4-byte AS)
**Flags:** 0xC0 (Optional Transitive)
<!-- source: internal/core/bgp/attribute/attribute.go -- AttrAggregator -->

---

## 8. COMMUNITY (Code 8)

RFC 1997 - Community values for policy.

```
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                        Community Value                        |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

**Length:** 4 bytes per community (variable total)
**Flags:** 0xC0 (Optional Transitive)

### Well-Known Communities

| Value | Name |
|-------|------|
| 0xFFFF0000 | GRACEFUL_SHUTDOWN |
| 0xFFFFFF01 | NO_EXPORT |
| 0xFFFFFF02 | NO_ADVERTISE |
| 0xFFFFFF03 | NO_EXPORT_SUBCONFED |

### Format

Communities displayed as AS:Value (e.g., 65001:100)
<!-- source: internal/core/bgp/attribute/community.go -- CommunityNoExport, CommunityNoAdvertise, CommunityNoExportSubconfed -->

Registered community names retain their display spelling in both `String` and
`AppendText`. Both community parsers match names without regard to case and accept
the underscore spelling of a hyphenated name. `RegisterCommunityName` supplies
the display name and the parse keys together.
<!-- source: internal/core/bgp/attribute/community.go -- RegisterCommunityName, addCommunityText, communityValue -->

Tests that register synthetic attributes or communities run serially and restore
their registry state with `t.Cleanup`. Community tests restore both the display
and parse maps; attribute tests restore names, recognition bits and flags
declarations together. Selecting an unused code alone does not isolate repeated
runs in one process.

---

## 9. ORIGINATOR_ID (Code 9)

RFC 4456 - Router ID of route reflector client origin.

```
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                       Originator ID                           |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

**Length:** 4 bytes
**Flags:** 0x80 (Optional Non-transitive)
<!-- source: internal/core/bgp/attribute/attribute.go -- AttrOriginatorID -->

---

## 10. CLUSTER_LIST (Code 10)

RFC 4456 - List of route reflector cluster IDs.

```
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                        Cluster ID                             |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                         (repeated)                            |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

**Length:** 4 bytes per cluster ID (variable total)
**Flags:** 0x80 (Optional Non-transitive)
<!-- source: internal/core/bgp/attribute/attribute.go -- AttrClusterList -->

---

## 14. MP_REACH_NLRI (Code 14)

RFC 4760 - Multiprotocol reachable NLRI.

```
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|      AFI      |     SAFI      |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
| Next Hop Len  |   Network Address of Next Hop |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
| Reserved      |   NLRI (variable)             |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

| Field | Bytes | Description |
|-------|-------|-------------|
| AFI | 2 | Address Family |
| SAFI | 1 | Sub-Address Family |
| Next Hop Len | 1 | Length of next hop address |
| Next Hop | Variable | Next hop address(es) |
| Reserved | 1 | Sent as 0, a relayed attribute included; ignored on receipt |
| NLRI | Variable | Network reachability info |

**Flags:** 0x80 (Optional Non-transitive)

### Next Hop Lengths

| AFI/SAFI | Next Hop Len | Description |
|----------|--------------|-------------|
| IPv4 Unicast | 4 | Single IPv4 |
| IPv6 Unicast | 16 | Single IPv6 |
| IPv6 Unicast | 32 | IPv6 + link-local IPv6 |
| VPNv4 | 12 | RD (8) + IPv4 (4) |
| VPNv6 | 24 | RD (8) + IPv6 (16) |
| VPN IPv6 pair | 48 | RD (8) + IPv6 (16), repeated for link-local |
| BGP-LS (16388/71) | 4, 16, 32 | IPv4, IPv6, or IPv6 plus link-local |
| BGP-LS VPN (16388/72) | 12, 24, 48 | An eight-octet zero RD before each address |
`attribute.MPNextHopProfile` supplies lengths, address roles and per-address RD
framing. Linked family plugins register their contract with
`RegisterMPNextHopProfile` from their `init()`. This is a compile-time codec
declaration, without a new external-plugin RPC. Registration
rejects duplicate or built-in keys and copies the input lengths once.
Lookups return shared read-only lengths.
<!-- source: internal/core/bgp/attribute/mpnexthop.go -- RegisterMPNextHopProfile -->
<!-- source: internal/core/bgp/attribute/mpnlri.go -- MPNextHopProfile -->

The typed codec, generic plugin builder and VPN builder share address selection,
sizing and buffer writing. Selection converts native IPv4 only on an explicit
caller request or the VPN-IPv6 profile's default. Permission to admit mapped
input alone does not request conversion. Received fields retain their native
or mapped form.
<!-- source: internal/core/bgp/attribute/mpnexthop.go -- NextHopProfile.SelectAddress, NextHopProfile.WriteNextHops -->
<!-- source: internal/component/bgp/message/update_build_plugin.go -- BuildPlugin -->
<!-- source: internal/component/bgp/message/update_build_vpn.go -- buildMPReachVPN -->

VPN128's codec retains its legacy unprefixed IPv6 decode independently of strict
session lengths. The decoder skips received RDs without requiring them to be
zero. The writer emits zero RDs.
<!-- source: internal/core/bgp/attribute/mpnexthop.go -- NextHopProfile.DecodeNextHops, NextHopProfile.WriteNextHops -->
<!-- source: internal/core/bgp/attribute/attribute.go -- AttrMPReachNLRI -->
<!-- source: internal/core/bgp/attribute/mpnexthop.go -- RegisterMPNextHopProfile, NextHopProfile.SelectAddress, NextHopProfile.DecodeNextHops -->

Complete-field classification uses `NextHopProfile.DecodeNextHopField`.
Known profiles select their declared RD framing and legacy unprefixed decode.
For unknown profiles, complete fields retain the 4/12/16/24/32/48-octet layouts
independently of the NLRI AFI. The typed codec, wire accessor and CLI keep
`DecodeNextHops`, whose generic IPv4 address-list interpretation is distinct.
Both contracts share one RD layout decoder and inline address storage.
Decoding does not grant family or session admission.
<!-- source: internal/core/bgp/attribute/mpnexthop.go -- NextHopProfile.DecodeNextHopField, NextHopProfile.DecodeNextHops, decodeMPNextHopRD -->

---

## 15. MP_UNREACH_NLRI (Code 15)

RFC 4760 - Multiprotocol unreachable NLRI.

```
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|      AFI      |     SAFI      |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|   Withdrawn Routes (variable)                 |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

**Flags:** 0x80 (Optional Non-transitive)

No next hop - only withdrawn routes.
<!-- source: internal/core/bgp/attribute/attribute.go -- AttrMPUnreachNLRI -->

---

## 16. EXTENDED_COMMUNITY (Code 16)

RFC 4360 - Extended community values.

```
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|  Type (high)  |  Type (low)   |         Value                 |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                          Value (cont.)                        |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

**Length:** 8 bytes per community
**Flags:** 0xC0 (Optional Transitive)

### Type Codes (High Octet)

| High | Name |
|------|------|
| 0x00 | Two-Octet AS Specific |
| 0x01 | IPv4 Address Specific |
| 0x02 | Four-Octet AS Specific |
| 0x03 | Opaque |
| 0x06 | EVPN |
| 0x80 | Generic transitive experimental (RFC 7153); FlowSpec actions use it (RFC 8955) |

### Common Sub-Types

| Type:Sub | Name |
|----------|------|
| 0x00:0x02 | Route Target |
| 0x00:0x03 | Route Origin |
| 0x01:0x02 | Route Target (IPv4) |
| 0x06:0x00 | EVPN MAC Mobility |
| 0x06:0x01 | EVPN ESI Label |
| 0x43:0x00 | Origin Validation State (RFC 8097) |
<!-- source: internal/core/bgp/attribute/community.go -- ExtendedCommunity, ExtendedCommunities -->

**Non-transitive communities do not leave the AS.** The T bit, `0x40` of the
first octet, marks a community as non-transitive. Towards an external peer
`communityBoundary.filter` removes every such community from attribute 16 and
from attribute 25, and omits an attribute left empty (RFC 4360 Section 6, RFC
5701 Section 2). An internal peer receives them all. A community the operator
adds for that peer by export policy is still sent, unless the received route
already carried it. So is one on a route Ze
originates, from the configuration or the API, and one relayed between two
route-server clients (RFC 7947 Section 2.2.4). The
[egress attribute rules](../bgp/egress-attribute-rules.md) give each exception.
<!-- source: internal/component/bgp/reactor/session_non_transitive.go -- communityBoundary, boundaryExemption, betweenRouteServerClients -->

**RFC 8097 Origin Validation State (`0x43/0x00`) eBGP boundary.** RFC 8097
Section 2 restricts type `0x43`, sub-type `0x00` to an autonomous system by
default, with independent operator overrides for trusted eBGP boundaries:

- **Inbound:** `Session.sanitizeOriginValidationState` drops every `0x43/0x00`
  entry from an eBGP peer unless `session accept-origin-validation-state` is
  `true` (default `false`). It skips further validation and logs nothing for
  dropped eBGP entries. On iBGP or opted-in eBGP sessions, it ignores Reserved
  octets `[2..6]`, discards and logs values above `2`, and keeps the greatest
  valid state (`2 > 1 > 0`).
- **Outbound:** `Session.writeUpdateBody` runs `normalizeTransmittedUpdateAt`
  on the session's private `writeBuf` copy before ownership tracking, socket
  write, and `DirectionSent` events. When `originValidationStateSendAllowedHeld`
  is `false` (an eBGP peer without `session send-origin-validation-state true`),
  `communityBoundary.filter` strips every `0x43/0x00` entry in place, whatever
  added it. An UPDATE with no non-transitive community costs this filter no
  allocation. Transitive communities and header flags
  (`FlagPartial`, `FlagExtLength`) stay intact, and attribute 16 is omitted
  when nothing is left in it. When allowed (iBGP or opted-in eBGP),
  `ZeroOriginValidationStateReservedBytes` zeroes Reserved octets `[2..6]` in
  place.
<!-- source: internal/core/bgp/attribute/origin_validation_state.go -- SanitizeOriginValidationStateAttr, ZeroOriginValidationStateReservedBytes -->
<!-- source: internal/component/bgp/reactor/session_origin_validation.go -- Session.sanitizeOriginValidationState, Session.originValidationStateSendAllowedHeld, originValidationStateSendAllowedTo -->
<!-- source: internal/component/bgp/reactor/session_egress_normalize.go -- normalizeTransmittedUpdateAt -->

The separate IPv6 extended-community attribute (code 25, RFC 5701) carries
20-octet values. RFC 8956 Section 6.1 assigns the complete type `0x000d` to
IPv6 route-target redirect. Its named form is `redirect:[IPv6-address]:number`,
so the FlowSpec firewall can refuse the unsupported action rather than mistake
it for an unknown community. The same form is what config and `update text`
send it with (`attribute.ParseFlowSpecRedirectIPv6`), so a received one
round-trips: octets `00 0D`, the 16-octet address at offsets 2 to 17, the
2-octet value at 18 and 19. Subtype `0x0c` instead names redirect or copy to
an IPv6 next hop. Unrecognized types retain their raw hex form.
<!-- source: internal/core/bgp/attribute/extcomm_decoded.go -- IPv6ExtendedCommunity.AppendDecoded -->
<!-- source: internal/core/bgp/attribute/flowspec_encode.go -- FlowSpecRedirectIPv6 -->

---

## 17. AS4_PATH (Code 17)

RFC 6793 - 4-byte AS path for non-ASN4 peers.

Same format as AS_PATH but always uses 4-byte ASNs.

**Flags:** 0xC0 (Optional Transitive)

Sent when both hold:
1. The session did not negotiate the ASN4 capability
2. A non-confederation segment of the path holds an ASN > 65535

The local AS itself need not be above 65535.
<!-- source: internal/core/bgp/attribute/as4.go -- ASPathNeedsAS4 -->
<!-- source: internal/core/bgp/attribute/attribute.go -- AttrAS4Path -->
<!-- source: internal/core/bgp/attribute/as4.go -- AS4 path processing -->

When narrowing an UPDATE for an OLD speaker, `TranscodeASPath` bounds each
attribute header and value by Total Path Attribute Length. Trailing NLRI bytes
cannot complete a truncated attribute. A section overrun returns
`ErrUpdateMalformed` before output is written; valid trailing NLRI is preserved.
<!-- source: internal/component/bgp/wireu/aspath_transcode.go -- TranscodeASPath -->

### No received AS4_PATH survives ingest

The attribute is an EGRESS one. Ze reconciles the AS-path family once, when it
reads the UPDATE, and writes the result back into the payload: AS_PATH carries
the four-octet path RFC 6793 Section 4.2.3 constructs, AGGREGATOR carries the
four-octet aggregating node, and neither AS4_PATH nor AS4_AGGREGATOR is written
out. Every consumer downstream of that point reads one width, so no forward rail
performs a Section 4.2.3 step of its own and no relay can carry either attribute
to a peer that negotiated four octets, which Section 4.1 forbids.

An UPDATE that arrives on a four-octet session and carries an AS4 attribute
anyway is the Section 6 case: the attribute is discarded, the AS_PATH beside it
is left alone, and processing continues.

FRR and BIRD both place the reconciliation at ingest too, and neither carries
the pair past it.
<!-- source: internal/component/bgp/wireu/aspath_collapse.go -- CollapseAS4Family -->
<!-- source: internal/component/bgp/reactor/session_read.go -- collapseASPathFamily -->
<!-- source: internal/core/bgp/attribute/as4.go -- ReconcileASPathFamily -->

### An ORIGINATED route carries it too

The rule is one function, `attribute.AS4PathFor`, and both kinds of sender ask
it. `wireu` asks for a route ze RELAYS. The `UpdateBuilder` asks for a route ze
ORIGINATES: a static route, a route an API client announces, a route a family
plugin encodes. `message` cannot import `wireu` (the import runs the other way),
so the answer lives in `attribute`, which both import.

Every builder appends its AS_PATH through `UpdateBuilder.appendASPath`, which
adds the AS4_PATH when the peer is an OLD speaker and the path holds a
non-mappable AS number. A builder that took no configured AS_PATH still needs
it: ze prepends its own AS to a self-originated eBGP route, so a four-octet
LOCAL AS makes the path non-mappable with no operator input at all.

Until 2026-09-11 no originating builder wrote the attribute, and such a route
reached an OLD speaker as AS_TRANS with the real AS number carried nowhere.
<!-- source: internal/core/bgp/attribute/as4.go -- AS4PathFor -->
<!-- source: internal/component/bgp/message/update_build.go -- UpdateBuilder.appendASPath -->

### The policy prepend obeys the same two rules

The `as-path-prepend` filter action does not go through the per-destination
AS-path rail. It records an operation that the AS_PATH handler splices in front
of the value already in the payload, so the segment it builds is encoded at the
width of THAT payload, and never at four octets by default.

On the export chain the prepend, and the `remove-private` rewrite with it, is
skipped when the destination is an internal peer, because RFC 4271 Section
5.1.2 says the speaker "SHALL NOT modify the AS_PATH attribute" of a route it
advertises to one. "Internal" is the session's own verdict (`isIBGPWith`): the
peer AS equals the local AS, or it is the configured migration AS, which RFC
7705 Section 4.2 makes an iBGP session too. The other operations of the same
filter answer still apply. The `policy test peer` dry-run reports the same: an
export dry-run toward an internal peer lists no AS_PATH operation.

<!-- source: internal/component/bgp/reactor/filter_ordered.go -- runEgressPolicyChainASN4ForPeer -->

The width comes from the call site, and each one derives it from wherever the
payload came from. The import chain and the forwarded export chain read the
source encoding context, because those bytes are still in the sending peer's
encoding. `egressGate` passes the destination's send width, because the
session write path has already encoded that body in the destination's send
context.

At two octets, a local AS above 65535 is written as AS_TRANS by the same encoder
every other AS_PATH goes through, and the real value is then carried in AS4_PATH.
A MAPPABLE local AS records no AS4_PATH operation: RFC 6793 Section 4.2.3
reconstructs by taking AS numbers from the leading part of AS_PATH, which is
where a prepend lands, so the receiver recovers them without one.

The AS4_PATH ze emits is DERIVED from the outgoing path, and it holds the WHOLE
path. It is never the received one with the local AS numbers on top, because no
received AS4_PATH survives ingest (see above). Section 4.2.3 makes the receiver
take as many AS numbers from the leading part of AS_PATH as make the two counts
equal, so an AS4_PATH shorter than the AS_PATH would have the receiver read the
AS_TRANS placeholders ze just wrote in place of the real local AS.

`AS4PathForRewrite` still holds a merging branch for the case where the payload
it is handed already carries an AS4_PATH ze itself wrote. The policy prepend
(`prependASPathOps`, which a library chain's AS-path intent reaches through
`libraryASPathOps`) is that caller: it edits one payload in place, so it passes
the same width for both sides, and on a two-octet payload the AS4_PATH beside
it is ze's own derivation rather than a peer's attribute. `attribute.MergeAS4Path` is ze's declaration of
the receiver's rule, and running the path through it there emits what the
receiver must arrive at.
<!-- source: internal/component/bgp/reactor/aspath_edit.go -- prependASPathOps, prependAS4PathValue -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- libraryASPathOps -->
<!-- source: internal/component/bgp/wireu/aspath_as4.go -- AS4PathForRewrite -->

---

## 18. AS4_AGGREGATOR (Code 18)

RFC 6793 - 4-byte aggregator for non-ASN4 peers.

```
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                     4-Byte AS Number                          |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                   Aggregator IP Address                       |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

**Length:** 8 bytes
**Flags:** 0xC0 (Optional Transitive)

Like AS4_PATH, it is an EGRESS attribute. The ingest reconciliation chooses
between the AGGREGATOR and the AS4_AGGREGATOR once and writes one four-octet
AGGREGATOR back into the payload, so no received AS4_AGGREGATOR reaches a
forward rail. A length other than 8 is malformed (RFC 6793 Section 6): the
attribute is discarded there, the AGGREGATOR beside it is left as the peer sent
it, and the UPDATE continues. `appendAS4AggregatorFor` synthesizes the companion
again for a destination that negotiated two octets.

An ORIGINATED route gets the same pair. `UpdateBuilder.appendAggregator` writes
the AGGREGATOR with AS_TRANS in its AS field and the companion beside it, and
`attribute.AS4AggregatorFor` is the one function that answers whether one is
owed, for the originating builder and the forwarding rail alike.
<!-- source: internal/core/bgp/attribute/attribute.go -- AttrAS4Aggregator -->
<!-- source: internal/core/bgp/attribute/as4.go -- selectAggregator -->
<!-- source: internal/core/bgp/attribute/as4.go -- AS4AggregatorFor -->
<!-- source: internal/component/bgp/message/update_build.go -- UpdateBuilder.appendAggregator -->
<!-- source: internal/component/bgp/rib/commit.go -- appendAS4AggregatorFor -->

---

## 32. LARGE_COMMUNITY (Code 32)

RFC 8092 - Large community values (12 bytes each).

```
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                   Global Administrator                        |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                       Local Data Part 1                       |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                       Local Data Part 2                       |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

**Length:** 12 bytes per community
**Flags:** 0xC0 (Optional Transitive)

Format: GlobalAdmin:LocalData1:LocalData2 (e.g., 4294967295:100:200)
<!-- source: internal/core/bgp/attribute/community.go -- LargeCommunity, LargeCommunities -->

**A repeated value is removed at ingest.** RFC 8092 Section 3 requires a
receiver to silently remove redundant values. `publishBase` rewrites the
received UPDATE when the attribute holds a value twice, keeping the first
occurrence of each value in received order, so the RIB, the relays and every
rebuild see the deduplicated attribute. The check reads the value without
allocating (a pairwise scan up to 16 values, a seeded hash filter above), and
only an UPDATE that carries a repeat pays for the rebuild. The attribute keeps
the peer's flags and length-field width. `ParseLargeCommunities` removes repeats
as well, for a caller that decodes the value itself.
<!-- source: internal/component/bgp/reactor/rfc8092_large_community.go -- removeRedundantLargeCommunities -->
<!-- source: internal/core/bgp/attribute/community.go -- ParseLargeCommunities -->

**A repeated value is never transmitted.** RFC 8092 Section 3 also forbids
sending one, whatever produced it: an export policy that adds a value the route
already carries, an ingress tag, a plugin's raw body. `writeUpdateBody` compacts
the attribute in place in its private copy, keeping the first occurrence of each
value, and shortens the attribute length, the Total Path Attribute Length and
the message to match. It allocates nothing. COMMUNITIES and EXTENDED COMMUNITIES
are left as produced: neither RFC 1997 nor RFC 4360 forbids sending a repeat.
<!-- source: internal/component/bgp/reactor/session_egress_normalize.go -- compactLargeCommunities -->

---

## 40. BGP_PREFIX_SID (Code 40)

RFC 8669 and RFC 9252 - Segment Routing SIDs carried with a prefix.

The value is a run of TLVs. Every nesting level uses the same 3-octet header,
so one walk reads the TLVs, the SRv6 Sub-TLVs and the SRv6 Sub-Sub-TLVs.

```
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|     Type      |            Length             |  Value       //
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

**Flags:** 0xC0 (Optional Transitive)

| TLV | Name | RFC | Value |
|-----|------|-----|-------|
| 1 | Label-Index | 8669 Section 3.1 | RESERVED(1), Flags(2), Label Index(4). Length is 7 |
| 3 | Originator SRGB | 8669 Section 3.2 | Flags(2), then 6-octet ranges of Base(3) and Range(3) |
| 5 | SRv6 L3 Service | 9252 Section 2 | RESERVED(1), then Sub-TLVs |
| 6 | SRv6 L2 Service | 9252 Section 2 | RESERVED(1), then Sub-TLVs |

Sub-TLV 1 is the SRv6 SID Information Sub-TLV (RFC 9252 Section 3.1):
RESERVED1(1), SID(16), Flags(1), Endpoint Behavior(2), RESERVED2(1), then
Sub-Sub-TLVs. Sub-Sub-TLV 1 is the SID Structure (RFC 9252 Section 3.2.1): six
1-octet bit lengths, length 6.

Ze keeps the accepted attribute value whole and decodes a field where a reader
asks for one. Unknown TLVs are propagated unmodified (RFC 8669 Section 3), as
are the SRv6 Reserved fields (RFC 9252 Section 2). Receive policy and the
following ingest and export rules can remove or change the attribute:

| Case | What changes | Where |
|------|--------------|-------|
| An EBGP source not configured with `accept-srv6-prefix-sid` (RFC 8669 Section 4) | The attribute is discarded before publication | `Session.enforceRFC7606`, see [SRv6](../../features/srv6.md) |
| A repeated single-occurrence TLV (RFC 8669 Section 6, RFC 9252 Section 7) | Every copy after the first is discarded at ingest, so every consumer sees the attribute without it | `discardRepeatedPrefixSIDTLVs`, described below |
| The effective next-hop entity changes toward a destination, after export policy and configured rewriting (RFC 9252 Section 2) | The SRv6 L3 and L2 Service TLVs are removed and every other TLV is kept; an attribute left with no TLV is removed. An explicit rewrite to the received address preserves the Service TLVs | `applyEgressPrefixSIDNextHop`, `prefixSIDNextHopHandler` |
| An EBGP destination the operator has not configured for propagation (RFC 8669 Section 8) | The attribute is removed, on every rail that writes an UPDATE | `prefixSIDAllowedTo`, see [SRv6](../../features/srv6.md) |
| A transmitted Label-Index TLV (RFC 8669 Section 3.1) | Its Reserved octet and both Flags octets are cleared in the private outgoing buffer; received storage and Originator SRGB bytes are unchanged | `clearLabelIndexTLVs` |

<!-- source: internal/component/bgp/reactor/session_validation.go -- Session.enforceRFC7606 and discardRepeatedPrefixSIDTLVs -->
<!-- source: internal/component/bgp/reactor/session_prefix_sid.go -- clearLabelIndexTLVs -->
<!-- source: internal/component/bgp/reactor/forward_prefix_sid.go -- prefixSIDAllowedTo -->

The comparison uses the original received address and the final address for the
route's actual legacy or MP field, including raw export-policy replacements.
`auto` and `unchanged` do not exempt a policy-written change. IPv4-mapped and
native IPv4 spellings identify the same address; VPN Route Distinguishers are not
addresses. Adding or trimming the optional Link-Local half of a Global pair does
not change its Global entity. In the permitted absent-global VPN pair, the
Link-Local identifies the next hop instead. Ze removes received Service TLVs on
a change; it does not allocate or rebuild local Service SIDs.
RFC 9252's service carriers use MP_REACH. When a legacy sibling is also present,
its independent NEXT_HOP does not govern the MP service. Legacy-only input keeps
the same propagation safeguard; that is not an SRv6 origination capability.
When non-Service TLVs survive cleanup, the rebuilt Prefix-SID also keeps the
received Partial bit. Service-only cleanup may remove the whole attribute.
An MP carrier remains present when raw export policy temporarily leaves its
next-hop field empty or undecodable. Because `session { next-hop }` is removed
and a raw export override that alters next-hop bytes is not rewritten by
auto-appended trailing `next-hop:auto`, that field is judged as emitted unless
an explicit export-chain next-hop rewrite runs; an unrelated legacy next hop or
an unusable intermediate value cannot replace it.
<!-- source: internal/component/bgp/reactor/forward_prefix_sid.go -- applyEgressPrefixSIDNextHop -->

**A repeated single-occurrence TLV is discarded at ingest.** RFC 8669 Section 6
requires a receiver to discard every occurrence after the first of a TLV whose
specification allows one, and RFC 9252 Section 7 says the same of the SRv6 L3
and L2 Service TLVs. `publishBase` rewrites the received UPDATE when the
attribute repeats such a TLV, keeping the first of each and every other TLV in
received order, so the RIB, the relays, every rebuild and the JSON encoder see
the first TLV alone. The attributes after code 40 are copied unchanged. It runs
for route-server clients too.

Which types are single depends on the family the attribute is attached to,
read from the MP_REACH_NLRI, or IPv4 unicast for an UPDATE without one. The
SRv6 L3 Service (5) and L2 Service (6) TLVs are single on every family. The
Label-Index TLV (1) is single only on IPv4 and IPv6 labeled unicast: RFC 8669
Section 3.1 has it "ignored when received for other BGP AFI/SAFI
combinations", so on another family ze does not recognize it and propagates
every copy unmodified, like an unknown TLV. `PrefixSIDTLVSingleOccurrence` is
the one declaration of that set. An Originator SRGB TLV (3) is kept however
often it repeats on any family, because RFC 8669 Section 3.2 says it "MUST NOT
be changed during the propagation of the BGP update" and sets it no occurrence
limit, and so is a TLV ze does not know. The walk allocates nothing when
nothing repeats, and the attribute keeps the peer's flags and length-field
width. It runs after the RFC 7606 walk, which validates every TLV, the repeats
included, so a malformed second SRv6 Service TLV is still treat-as-withdraw.
<!-- source: internal/component/bgp/reactor/rfc8669_duplicate_tlv.go -- discardRepeatedPrefixSIDTLVs -->
<!-- source: internal/core/bgp/attribute/prefixsid_wire.go -- PrefixSIDTLVSingleOccurrence -->
<!-- source: internal/component/bgp/reactor/forward_prefix_sid.go -- prefixSIDNextHopHandler, prefixSIDAllowedTo -->

**The receive action depends on the family.** After the RFC 7606 walk has read
every attribute (MP_REACH_NLRI may follow code 40), `ClassifyPrefixSID` judges
the first code 40 value with the family `PrefixSIDRouteFamily` reads, the same
declaration the repeated-TLV discard and the egress Label-Index clear use. A
code 40 whose flags conflict is recorded by the walk and not judged again.

| Value | IPv4/IPv6 labeled unicast | Any other family |
|-------|---------------------------|------------------|
| Empty attribute | attribute-discard | attribute-discard |
| Label-Index TLV of a length other than 7, Originator SRGB TLV of a length other than 2 + 6N (N >= 1) | attribute-discard (RFC 8669 Section 6) | kept: the TLV is unrecognized there (Section 3.1, 3.2) |
| No Label-Index TLV | attribute-discard: the attribute is invalid (Section 4.1) | kept |
| A malformed SRv6 Service TLV (type 5 or 6), including one whose length overruns the attribute and stray octets inside a SID Information Sub-TLV | treat-as-withdraw (RFC 9252 Section 7) | treat-as-withdraw |
| Another TLV overrunning the attribute, or 1 or 2 octets after the last TLV | attribute-discard | attribute-discard, or treat-as-withdraw when a Service TLV was read before it, since that Service TLV's length then disagrees with the attribute |

Treat-as-withdraw in an UPDATE with no NLRI escalates to session reset (RFC
7606 Section 5.2). A SID Structure Sub-Sub-TLV whose length is not 6 is not
malformed (RFC 9252 Section 7, semantic validation): the attribute is kept.

The parser (`ParsePrefixSID`) then judges only what holds on every family: the
framing at all three levels and the SRv6 Service structure. A broken frame
returns an error and no attribute, rather than a value filled as far as the
bytes allowed. It keeps a type 1 or type 3 TLV of any length, because on
labeled unicast the receive step has already discarded a wrong one.
<!-- source: internal/core/bgp/attribute/prefixsid_classify.go -- ClassifyPrefixSID, PrefixSIDRouteFamily -->
<!-- source: internal/component/bgp/message/rfc7606.go -- validatePrefixSIDForRoutes -->

For local origination, the command and configuration paths share
`EncodePrefixSIDSRv6`. Its optional SID Structure is checked against the 128-bit
SID and the transposition range before encoding. Transposed bits must already be
zero in the supplied SID. The accepted text and argument restrictions are
documented in [the UPDATE syntax reference](../api/update-syntax.md).

<!-- source: internal/core/bgp/attribute/prefixsid.go -- EncodePrefixSIDSRv6, validateSRv6OriginStructure -->

The encoder sees no route, so the rule that depends on the route family is
judged where the attribute meets it. `CheckSRv6TranspositionForFamily` refuses
a non-zero transposition length or offset with a family that has no label
field, per RFC 9252 Section 7, and a transposition length wider than the label
field of a family that has one: 20 bits for IPv4 and IPv6 VPN (Sections 5.1 and
5.2) and 24 bits for EVPN (Section 6), the widths the receive side bounds the
same length with. The bound against the Function Length is not judged. The config loader calls it for each static
route with `StaticRoute.Family` and for each plugin route with its `nlri`
family, and `update text` calls it for each announcing section.

<!-- source: internal/core/bgp/attribute/prefixsid.go -- CheckSRv6TranspositionForFamily -->
<!-- source: internal/component/bgp/config/peers.go -- patchStaticRoutes -->

JSON, under the key `bgp-prefix-sid`, with one member per TLV. The member names
are ExaBGP's, so the two agree on the wire and in the API. A Label-Index or
Originator SRGB TLV whose length its RFC does not allow, which is kept off
labeled unicast, renders as `attribute-not-implemented-<type>` with its hex, and
a SID Structure whose length is not 6 as `sub-sub-tlv-1`, since their fields
cannot be read:

```json
{"sr-label-index": 777}
{"sr-label-index": 300, "sr-srgbs": [[800000, 4096], [1000000, 5000]]}
{"l3-service": [{"sid": "2001:db8:1:1::", "flags": 0, "endpoint_behavior": 72,
  "structure": {"locator-block-length": 64, "locator-node-length": 24,
  "function-length": 16, "argument-length": 0, "transposition-length": 0,
  "transposition-offset": 0}}]}
```

A TLV ze does not decode keeps its bytes and is named by its code:
`"attribute-not-implemented-9": "aabbcc"` for a TLV, `{"type": 7, "raw": "dead"}`
for an SRv6 Sub-TLV, and `"sub-sub-tlv-4": "beef"` for a Sub-Sub-TLV.
<!-- source: internal/core/bgp/attribute/prefixsid_wire.go -- ParsePrefixSID, appendPrefixSIDJSON -->

---

## Go Implementation Notes

### Attribute Interface

Defined in `internal/core/bgp/attribute/attribute.go`:

```go
type Attribute interface {
    Code() AttributeCode
    Flags() AttributeFlags
    Len() int
    WriteTo(buf []byte, off int) int
    WriteToWithContext(buf []byte, off int, srcCtx, dstCtx *bgpctx.EncodingContext) int
}

type AttributeCode uint8
type AttributeFlags uint8

const (
    FlagOptional   AttributeFlags = 0x80
    FlagTransitive AttributeFlags = 0x40
    FlagPartial    AttributeFlags = 0x20
    FlagExtLength  AttributeFlags = 0x10
)
```

**Note:** Context-dependent attributes (AS_PATH, Aggregator) use `PackWithContext`/`WriteToWithContext` for ASN4 encoding decisions. Most attributes ignore the context parameters.
<!-- source: internal/core/bgp/attribute/attribute.go -- Attribute interface, AttributeCode, AttributeFlags -->

### WireWriter Interface

Defined in `internal/core/bgp/context/context.go` - used by messages, not directly embedded by Attribute:

```go
type WireWriter interface {
    Len(ctx *EncodingContext) int
    WriteTo(buf []byte, off int, ctx *EncodingContext) int
}
```
<!-- source: internal/core/bgp/context/context.go -- WireWriter interface -->

### Attribute Parsing

Parsing uses `AttributesWire` (lazy parsing, `internal/core/bgp/attribute/wire.go`) or `ParseAttributes` (`internal/component/bgp/plugins/rib/storage/attrparse.go`).

Simplified parsing logic (pseudocode):

```
for each attribute in packed bytes:
    flags = byte[0]
    code = byte[1]
    if flags & 0x10 (ExtLength):
        length = bytes[2:4] as uint16, skip 4 bytes
    else:
        length = byte[2], skip 3 bytes
    parse attribute value from next 'length' bytes
```

Actual implementation uses `ParseHeader()` function in `attribute.go`.
<!-- source: internal/core/bgp/attribute/attribute.go -- ParseHeader -->
<!-- source: internal/core/bgp/attribute/wire.go -- AttributesWire -->

### The Attribute Span Index

`NewAttributesWire` walks the section once, at construction, and records one
`Span` per attribute: the value offset, the value length, the type code, and the
header size class. It also sets one presence bit per type code. Value parsing
stays lazy; only the layout is eager.

Offsets are relative to the start of the attribute section, never to the UPDATE
payload. A span is therefore valid against any byte array holding the same
section contents, which is what lets `WireUpdate.Snapshot` carry the index across
its copy instead of rebuilding it.
<!-- source: internal/core/bgp/attribute/span.go -- Span, SpanIndex, BuildSpanIndex -->

The index is built once and never written afterwards. That is what makes the base
shared-immutable, so `Has`, `GetRaw`, `Packed`, `Count` and `Spilled` take no
lock: many destination goroutines read one received UPDATE concurrently and do
not contend. Only `Get`, `All` and `ForEach` take a lock, and it guards the
parsed-value side table alone.
<!-- source: internal/core/bgp/attribute/wire.go -- AttributesWire.Has, GetRaw, parseAtLocked -->

**The index freezes which attributes an UPDATE has.** Code that rewrites the
attribute bytes must run before the first `Attrs()` call, or wrap its result in a
new `WireUpdate`. On the receive path that is why `enforceRFC7606` publishes the
base last, after its RFC 7606 Section 3.g duplicate strip, its in-place
attribute-discard branch, the RFC 8092 Section 3 redundant-value removal and
the RFC 8669 Section 6 repeated-TLV discard have all run.
<!-- source: internal/component/bgp/reactor/session_validation.go -- publishBase -->

---

## Real-World Attribute Count Distribution

Analysis of 112M routes from MRT dumps (RIPE RIS, LINX, RouteViews):

| Attrs | % | Cumulative | Typical Composition |
|-------|---|------------|---------------------|
| 3 | 23% | 23% | ORIGIN, AS_PATH, NEXT_HOP |
| 4 | 35% | 58% | + LOCAL_PREF or MED |
| 5 | 31% | **89%** | + COMMUNITY |
| 6 | 7% | **96%** | + LARGE_COMMUNITY or EXT_COMMUNITY |
| 7 | 3% | **99.6%** | + AGGREGATOR |
| 8 | 0.3% | **99.9%** | + ORIGINATOR_ID, CLUSTER_LIST |
| 9-10 | <0.1% | 100% | All attributes |

**Maximum observed:** 10 attributes

### Implementation Notes

`SpanIndex` holds 8 spans inline, so 99.9% of routes are indexed with no heap
allocation at all. A 9th attribute spills the remainder to a heap slice and the
receive path counts the event as `ze_bgp_update_span_spill_total`.

One span is 6 bytes, so the whole inline array is 48 bytes and rides inside the
`AttributesWire` allocation.

| Capacity | Coverage | Inline memory |
|----------|----------|---------------|
| 6 | 96% | 36 bytes |
| 8 | 99.9% | 48 bytes |
| 10 | 100% | 60 bytes |
<!-- source: internal/core/bgp/attribute/span.go -- SpanInline, SpanIndex.add -->

The table above is the measurement behind the constant: the maximum observed
attribute count is 10, and 8 covers 99.9% of the corpus.

---

## BGP-LS Attribute (Type 29)

Code 29, Optional Non-Transitive. RFC 9552 Section 5.3, which obsoletes RFC 7752: "The
BGP-LS Attribute (assigned value 29 by IANA) is an optional, non-transitive BGP Attribute".
The ls plugin passes those two fixed bit values to `attribute.RegisterName` with the name.

The BGP-LS attribute carries node, link, and prefix properties as a sequence of TLVs (Type-Length-Value). Ze decodes 40 TLV sub-types organized into categories:

| Category | TLV codes | Examples |
|----------|-----------|---------|
| Node | 263-267, 1024-1029 | ISIS area-id, router-id, SR capabilities, node name |
| Link | 1028-1036, 1088-1092, 1099-1105, 1114 | admin-group, TE metric, bandwidth, SID label |
| Prefix | 1152-1159 | prefix metric, OSPF forwarding, IGP flags, SRv6 locator |
| SRv6 | 1250-1252 | SRv6 SID structure, endpoint behavior, SID information |

Each TLV: 2-byte type + 2-byte length + value. Decoded via offset-based iterators (no allocation). See `docs/architecture/wire/bgpls-attribute-naming.md` for the full naming convention and JSON key mapping.

Source: `internal/component/bgp/plugins/nlri/ls/`.
<!-- source: internal/component/bgp/plugins/nlri/ls/register.go -- the BGP-LS code 29 registration -->
<!-- source: internal/core/bgp/nlri/bgpls/types.go -- BGP-LS TLV decoding -->

---

## ATTR_TOMBSTONE (Code 252)

Code 252 (`0xFC`), constant `attribute.AttrTombstone`. Optional; its Transitive
bit mirrors the discarded attribute at generation time. Defined by
draft-mangin-idr-attr-tombstone-00; the code point is provisional (Section 8, IANA
allocation pending).

When a speaker applies "attribute discard" per RFC 7606, it overwrites the
malformed or policy-discarded attribute's header and first two value bytes with an
ATTR_TOMBSTONE marker in place, preserving the wire layout for zero-copy
forwarding. The length field is never modified.

Section 5.1 gives a second procedure for a speaker that REBUILDS the path
attribute section: the discarded attribute is removed and one marker is inserted
whose value is exactly the (code, reason) pairs, two octets for each discarded
attribute. Ze uses each procedure where it applies, and the two rails agree on
the decision rather than on the bytes.

| Rail | Procedure | Marker value |
|------|-----------|--------------|
| `wireu.TranscodeASPath`, which narrows one payload for an OLD-speaker destination | in place, or rebuild for a value under 2 octets | the pair, then the discarded attribute's remaining octets zeroed |
| `wireu.ASPathEdit`, which records per-destination operations the forward path rebuilds from | rebuild | the pair alone, 2 octets |

Both mark the same attribute: an AGGREGATOR whose length is neither 6 nor 8, which
RFC 7606 Section 7.7 makes malformed and subject to attribute discard.

No length is exempt from the discard, because RFC 7606 Section 2 states the
treatment without a condition: "the malformed attribute MUST be discarded and the
UPDATE message continues to be processed". A value under 2 octets cannot hold the
pair in the space it occupies, so the in-place procedure does not apply to it and
the transcode rail takes the rebuild procedure for that one case, writing a
2-octet marker in place of the attribute and adjusting the attribute-section
length. `WriteTombstone` returning 0 is the guard that says so, and it is never
leave to forward the attribute.

The rebuild rail asks the question BEFORE it picks a rail
(`ASPathEdit.recordAggregatorDiscard`, called from `ASPathEdit.Record`), because
the answer depends on neither the AS number width nor the prepend. A destination
of the same width as the source reaches no AS-path re-encoding at all, and it is
owed the discard just the same.

The rebuild rail reaches the wire through one handler registered for code 252,
`reactor.tombstoneHandler`. It exists because the flags of every other attribute
follow that attribute's own type code, and this one's do not: Section 4.2 derives
the Transitive bit from the DISCARDED attributes, so the handler reads the codes
out of the marker's own value. A marker the source already carries is forwarded
unchanged and the local pairs are dropped, because the Section 5.1 merge of an
upstream marker with a local discard is not implemented.

| Field | Value | Reference |
|-------|-------|-----------|
| Flags | `0x80 \| (original_flags & 0x50)`: Optional set, Transitive and Extended Length mirror the discarded attribute, Partial cleared | Section 4.2 |
| Type | 252 | Section 8 |
| Value[0] | original attribute type code | Section 5.1 |
| Value[1] | reason code (0 unspecified, 1 EBGP-invalid, 2 invalid-length, 3 malformed-value, 4 local-policy) | Section 4.4 |
| Value[2..] | zeroed | Section 5.1 |

**Egress flag handling: the Section 5.3 clear is NOT implemented.** The
generation flags are stamped at receive time, where the destination is not yet
known, so a transitive discarded attribute yields a transitive marker (`0xC0`)
and keeps it on every rail. Section 5.3 asks a recognizing EBGP speaker to clear
the Transitive bit before forwarding the marker to an EBGP peer, so an EBGP peer
of ze can propagate the marker further.

Ze once did this, inside the whole-payload AS_PATH rewrite. That rewrite was
replaced by the per-destination edit set (`wireu.ASPathEdit`), which resolves the
AS-path family and nothing else, so the clear had no successor and stopped
running. Thomas retired the support on 2026-09-09 rather than rebuild it, and the
two helpers that performed it were deleted with the rewrite
(`plan/journal/unwired-feature.md`, 2026-09-09).

What ze still does is the marker itself: it is written at receive time and
forwarded with the layout and the flags it was written with.

Source: `internal/component/bgp/message/attr_discard.go` (receive-time stamp),
`internal/component/bgp/wireu/tombstone.go` (`WriteTombstone`),
`internal/component/bgp/wireu/aspath_transcode.go` (the marker written in place
over an AGGREGATOR ze cannot re-encode),
`internal/component/bgp/wireu/aspath_slot.go` (`recordAggregatorDiscard`, the
same decision recorded as operations for the rebuild),
`internal/component/bgp/reactor/filter_delta_handlers.go` (`tombstoneHandler`,
which emits the recorded marker).
<!-- source: internal/core/bgp/attribute/attribute.go -- AttrTombstone = 252 -->
<!-- source: internal/component/bgp/wireu/tombstone.go -- WriteTombstone -->
<!-- source: internal/component/bgp/wireu/aspath_slot.go -- recordAggregatorDiscard -->
<!-- source: internal/component/bgp/reactor/filter_delta_handlers.go -- tombstoneHandler -->

---

**Created:** 2025-12-19
**Last Updated:** 2026-07-21
