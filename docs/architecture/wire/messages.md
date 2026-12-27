# BGP Message Wire Format

## TL;DR (Read This First)

| Concept | Description |
|---------|-------------|
| **Header** | 19 bytes: 16-byte marker (0xFF), 2-byte length, 1-byte type |
| **Types** | 1=OPEN, 2=UPDATE, 3=NOTIFICATION, 4=KEEPALIVE, 5=ROUTE-REFRESH |
| **Max Size** | 4,096 bytes standard. Extended Message permits 65,535 bytes except for OPEN. KEEPALIVE remains 19 bytes. |
| **Key Types** | `Message` interface, `MessageType`, `ParseHeader()` |
| **Pattern** | All messages share header; type-specific body follows |

**When to read full doc:** Message parsing, wire format debugging, new message types.

---

**Source:** RFC 4271, ExaBGP `bgp/message/`
**Purpose:** Document wire format for all BGP message types

---

## Message Header (RFC 4271 Section 4.1)

All BGP messages share a common 19-byte header:

```
 0                   1                   2                   3
 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                                                               |
+                                                               +
|                                                               |
+                            Marker                             +
|                                                               |
+                                                               +
|                                                               |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|          Length               |      Type     |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

| Field | Bytes | Value |
|-------|-------|-------|
| Marker | 16 | All 0xFF (16 bytes of 255) |
| Length | 2 | Total message length (19-4096, or 19-65535 with extended) |
| Type | 1 | Message type code |

<!-- source: internal/component/bgp/message/header.go -- MarkerLen, HeaderLen, MaxMsgLen, ExtMsgLen, Marker -->

### Message Types

| Code | Name | RFC |
|------|------|-----|
| 1 | OPEN | RFC 4271 |
| 2 | UPDATE | RFC 4271 |
| 3 | NOTIFICATION | RFC 4271 |
| 4 | KEEPALIVE | RFC 4271 |
| 5 | ROUTE-REFRESH | RFC 2918 |

<!-- source: internal/component/bgp/message/header.go -- MessageType, TypeOPEN..TypeROUTEREFRESH -->

### Message Length Constraints

| Message Type | Minimum | Maximum (Standard) | Maximum (Extended) |
|--------------|---------|--------------------|--------------------|
| OPEN | 29 | 4,096 | 4,096 |
| UPDATE | 23 | 4,096 | 65,535 |
| NOTIFICATION | 21 | 4,096 | 65,535 |
| KEEPALIVE | 19 | 19 | 19 |
| ROUTE-REFRESH | 23 | 23 | 23 |

<!-- source: internal/component/bgp/message/header.go -- Header.ValidateLengthWithMax, MaxMsgLen, ExtMsgLen, Min*Len -->
<!-- source: internal/component/bgp/reactor/session_handlers.go -- Session.validateRouteRefreshLength -->

---

## 1. OPEN Message (Type 1)

RFC 4271 Section 4.2

```
 0                   1                   2                   3
 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|    Version    |     My Autonomous System      |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|           Hold Time           |      BGP Identifier           |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                         (BGP Identifier cont.)                |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
| Opt Parm Len  |   Optional Parameters (variable)              |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

| Field | Bytes | Description |
|-------|-------|-------------|
| Version | 1 | BGP version (always 4) |
| My AS | 2 | 2-byte AS number (use AS_TRANS 23456 if 4-byte) |
| Hold Time | 2 | Hold timer in seconds (0 or >= 3) |
| BGP Identifier | 4 | Router ID (IPv4 format) |
| Opt Parm Len | 1 | Length of optional parameters |
| Optional Parameters | Variable | Capabilities |

When the Optional Parameters exceed 255 octets, or are framed with two-octet
Parameter Lengths, Ze writes the RFC 9072 extended form: Opt Parm Len and the
next octet are both 255, a two-octet Extended Opt. Parm. Length follows, and
each parameter carries a two-octet Parameter Length. The body ahead of the
parameters is then 13 octets instead of 10, and the message ends with the last
parameter.

Every OPEN writer builds its Optional Parameters through one packer,
`capability.PackOptionalParams`, which chooses the framing from the whole
field: the base form while the sum over parameters of 2 + value length is at
most 255, so a single Capabilities parameter stays in the base form up to 253
octets of capabilities and switches from 254. It returns the extended flag the
`Open` stores, so the envelope and the parameters agree, and it refuses
parameters whose Extended Opt. Parm. Length would exceed 65535 (one parameter
above 65532 octets of capabilities) rather than send an OPEN missing them.

<!-- source: internal/core/bgp/capability/optional_params.go -- PackOptionalParams -->
<!-- source: internal/component/bgp/message/open.go -- Open struct -->
<!-- source: internal/component/bgp/message/open.go -- writeToExtended -->

### Optional Parameters

```
 0                   1
 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
| Parm. Type    | Parm. Length  |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|          Parameter Value (variable)           |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

| Parm Type | Name | RFC |
|-----------|------|-----|
| 2 | Capabilities | RFC 5492 |

<!-- source: internal/core/bgp/capability/optional_params.go -- ParseFromOptionalParams -->

An unknown Optional Parameter type causes OPEN Message Error / Unsupported
Optional Parameters (2/4). A malformed recognized parameter, including a
malformed capability TLV inside Type 2, causes OPEN Message Error / Unspecific
(2/0) with no Data field. Unknown capability codes inside a well-formed Type 2
parameter remain acceptable under RFC 5492 Section 3.

The capability parser checks each known value's complete length. Multiprotocol
and four-octet ASN capabilities require exactly four value octets; an FQDN
capability must end after its hostname and domain fields. Extra octets are
malformed input, even when the initial fields would otherwise negotiate a
usable capability. An empty Type 2 parameter is also malformed.

Unsupported Capability (2/7) is a separate rejection: its Data carries complete
capability code/length/value tuples encoded as in OPEN (RFC 5492 Section 5).
Missing requirements use local advertised values; refused capabilities use peer
advertised values. In particular, an ASN4 tuple carries four value octets, not an
empty value. Per-family ADD-PATH rejection carries code 69 and the advertised
family direction rather than a Multiprotocol tuple.

<!-- source: internal/core/bgp/capability/optional_params.go -- ParseFromOptionalParams -->
<!-- source: internal/component/bgp/reactor/session_handlers.go -- rejectOpenCapabilityError -->

### Capability TLV (within Optional Parameter Type 2)

```
 0                   1
 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
| Cap. Code     | Cap. Length   |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|          Capability Value (variable)          |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

<!-- source: internal/core/bgp/capability/capability.go -- Capability interface, Parse -->

---

## 2. UPDATE Message (Type 2)

RFC 4271 Section 4.3

```
+-----------------------------------------------------+
|   Withdrawn Routes Length (2 octets)                |
+-----------------------------------------------------+
|   Withdrawn Routes (variable)                       |
+-----------------------------------------------------+
|   Total Path Attribute Length (2 octets)            |
+-----------------------------------------------------+
|   Path Attributes (variable)                        |
+-----------------------------------------------------+
|   Network Layer Reachability Information (variable) |
+-----------------------------------------------------+
```

| Field | Bytes | Description |
|-------|-------|-------------|
| Withdrawn Routes Length | 2 | Length of withdrawn routes section |
| Withdrawn Routes | Variable | IPv4 prefixes being withdrawn |
| Path Attribute Length | 2 | Length of path attributes section |
| Path Attributes | Variable | Path attributes (see ATTRIBUTES.md) |
| NLRI | Variable | IPv4 prefixes being announced |

### Withdrawn Routes / NLRI Format (IPv4)

```
+---------------------------+
|   Length (1 octet)        |
+---------------------------+
|   Prefix (variable)       |
+---------------------------+
```

Prefix bytes = ceil(Length / 8)

Example: 10.0.0.0/24 = `18 0A 00 00` (length=24, 3 prefix bytes)

<!-- source: internal/core/bgp/wire/update_sections.go -- UpdateSections, ParseUpdateSections -->
<!-- source: internal/component/bgp/message/update.go -- UPDATE message handling -->

RFC 7606 replaces the base protocol's resets for malformed ORIGIN, AS_PATH,
NEXT_HOP, MED and LOCAL_PREF with treat-as-withdraw. The receive path delivers
withdrawals for their NLRI without closing the session. Malformed AGGREGATOR
and ATOMIC_AGGREGATE use attribute discard.

A NEXT_HOP whose length is not 4 is malformed in every UPDATE (RFC 7606 Section
7.3). Its address must be a unicast host address only when the legacy NLRI field
holds routes. With that field empty no route uses the attribute, and RFC 4760
Section 3 has the receiver ignore it, so 0.0.0.0 beside a valid MP_REACH_NLRI is
accepted.

An unrecognized well-known attribute still causes NOTIFICATION 3/2, with the
complete attribute in its Data field. Invalid IPv4 NLRI or Withdrawn Routes
syntax causes NOTIFICATION 3/10. Section-length overruns retain NOTIFICATION
3/1, and so do duplicate MP attributes: RFC 7606 Section 3 (g) names Malformed
Attribute List for them, because the fault is in the list rather than in either
attribute. That holds when one of the repeated attributes is also incorrect. An
incorrect MP_REACH_NLRI or MP_UNREACH_NLRI that is not repeated sends 3/9 (Optional
Attribute Error) with the whole MP attribute in the Data field, as RFC 4760
Section 7 and RFC 4271 Section 6.3 ask: either attribute with an Optional or
Transitive bit that conflicts with RFC 4760, an MP_REACH_NLRI shorter than 5 octets
or an MP_UNREACH_NLRI shorter than 3 (RFC 7606 Section 5.3), an MP_REACH_NLRI
whose next-hop length its AFI/SAFI does not admit (RFC 7606 Section 7.11) or
whose next hop overruns the attribute, and NLRI that cannot be parsed. That NLRI
is judged by the prefix walk for unicast and multicast and by a family's
registered syntax rule otherwise (`nlri.md`, "NLRI Receive Validation"); 3/10
does not apply, because RFC 4271 Section 6.3 assigns it to the legacy NLRI field
only. A typed family whose own splitter cannot walk the section sends the same. An SR Policy NLRI of the wrong length for its AFI
is treat-as-withdraw (RFC 9830 Section 5). An AS_SET or AS_CONFED_SET segment in
AS_PATH or AS4_PATH is treat-as-withdraw (RFC 9774 Section 3), and on AS4_PATH it
outranks the attribute discard AS 0 earns (RFC 7606 Section 3(h)). An OTC Attribute
(code 35) whose length is not 4 is treat-as-withdraw (RFC 9234 Section 5) on every
session and for every address family, with or without a BGP Role.

<!-- source: internal/component/bgp/message/rfc9234.go -- validateOTCAttr -->
<!-- test: internal/component/bgp/message/rfc9234_otc_length_test.go TestRFC9234OTCLengthNotFourIsTreatAsWithdraw -->
<!-- source: internal/component/bgp/message/rfc7606.go -- ValidateUpdateRFC7606Peer, validateNextHopAttr, validateNextHopValue, incorrectMPAttributeReset -->
<!-- source: internal/component/bgp/reactor/session_validation.go -- rfc7606NLRISyntaxAction, rfc7606ResetNotification -->

At the default log level, every RFC 7606 action other than session reset
(attribute discard, treat-as-withdraw, an NLRI syntax error, a late attribute
error) logs one ERROR record, `BGP UPDATE from peer failed validation, part of
it was dropped`, with `peer`, `event`, `attr`, `attr-name`, `description` and a
`next-step`. An attribute discard logs one record for each attribute it
removes, each with that attribute's own reason, because RFC 8669 Section 6 asks
for an error "when discarding an attribute": the validator carries a
description beside every discard entry, and a session policy that adds a
discard after the walk (the RFC 8669 Section 4 EBGP boundary, a disabled AIGP)
records its reason the same way. ERROR, not WARN, because RFC 8669 Section 4.1 asks for "an error"
on an invalid Prefix-SID beside "a warning" on a conflicting one. The record is
rate-limited per peer and per attribute code to one a second; the next record
of that code carries `suppressed`, the count it replaced, and a suppressed call
allocates nothing. A session reset logs `RFC 7606 session-reset` at WARN.

<!-- source: internal/component/bgp/reactor/session_rfc7606_errlog.go -- logRFC7606Error, logRFC7606Discards -->
<!-- source: internal/component/bgp/message/rfc7606.go -- RFC7606ValidationResult.AddDiscard -->
<!-- source: internal/component/bgp/reactor/log_window.go -- logWindow.allow -->

With `ze.log.bgp.session=debug`, RFC 7606 error records include
`update-wire-hex`: the complete original UPDATE, including its 19-octet header.
Separate lists identify legacy announcements, legacy withdrawals, MP_REACH NLRI
and MP_UNREACH NLRI. Prefix families use readable prefixes. Other registered
families use individually framed NLRI hex, with AFI/SAFI and ADD-PATH bytes
retained. An unreadable remainder is labeled rather than omitted.
The disabled facility returns before formatting or allocating diagnostic data.
First-AS mismatch diagnostics also precede Partial-bit normalization. If an
earlier attribute discard rewrites bytes in place, its already-formatted original
wire hex is reused for a later first-AS error rather than copying the input body.

The local-address/subnet NEXT_HOP check is a separate RFC 4271 route-ignore
policy, not RFC 7606's malformed-length case. It can run on a coalesced batch;
its diagnostic explicitly uses `representation=processed` and
`update-processed-hex`, never the original-wire field.

<!-- source: internal/component/bgp/reactor/session_validation.go -- rfc7606Diagnostics, mpDiagnosticNLRI -->

Legacy IPv4 NLRI still requires a separate NEXT_HOP when the same UPDATE carries
MP_REACH_NLRI. The MP next hop serves only its own NLRI. Missing ORIGIN or AS_PATH
causes treat-as-withdraw for either announcement form.

The completed attribute walk also records the first AS_PATH value's offsets and
whether AS4_PATH or AS4_AGGREGATOR is present. The clean NEW-speaker path uses
that metadata for the eBGP first-AS check before batching or rewriting, without
another attribute scan. OLD-speaker and AS4-bearing paths prepare the existing
AS4 reconciliation once and reuse it when encoding. Abandoned walks publish
neither field; recorded offsets must not be reused after an attribute-section
rewrite.

When no reachable NLRI bytes exist in either the legacy field or MP_REACH_NLRI,
and the UPDATE carries a path attribute other than MP_UNREACH_NLRI, an attribute
error stronger than attribute discard escalates to session reset (RFC 7606
Section 5.2). An UPDATE whose only attribute is MP_UNREACH_NLRI is a withdrawal
that Section 5.2 exempts, and its errors keep their own verdict. A framing error
that abandons the walk still escalates, because the unread rest of the section
may hold other attributes. An empty MP_REACH is not evidence of a reachable route,
including when a later framing error abandons the attribute walk. This prevents
treat-as-withdraw from turning an empty MP_REACH into a false End-of-RIB marker.
Attribute-discard-only errors do not trigger this escalation. When the
escalated error is a walkable malformed NLRI inside an MP attribute, the reset
sends 3/9 with that MP attribute as Data (RFC 4760 Section 7); any other
escalated error sends 3/1.
Validation results retain the original reachable-NLRI fact for later Session
checks. A downstream attribute or typed-NLRI rewrite must not replace that fact
with the presence or absence of routes in the rewritten body.
Carrier-aware tunnel validation, AS4 reconciliation and first-AS checking use
the same original-reachability escalation before withdrawal synthesis. It applies
to genuine late attribute errors, not the
typed-NLRI filter's internal drop signal when every originally present route was
unrecognized. Reset diagnostics reuse original wire hex recorded before any
in-place attribute discard.

<!-- source: internal/component/bgp/reactor/session_validation.go -- rfc7606LateAttributeError -->
<!-- source: internal/component/bgp/reactor/session_read.go -- processValidatedMessage -->
<!-- source: internal/component/bgp/reactor/session_tunnel_encap.go -- tunnelReceiveError -->

AIGP validation walks every TLV, including those after the first metric. A
truncated TLV or a metric TLV whose inclusive length is not 11 causes attribute
discard, and so does a first metric of 0xffffffffffffffff (RFC 7311 Section 3.2).
Only the receive validator refuses that maximum: `AIGPMetricOffset` accepts it,
because a sender may cap a sum there. Unknown and repeated TLV types remain
valid; metric consumers use the first metric without copying the attribute.

<!-- source: internal/core/bgp/attribute/aigp.go -- AIGPMetricOffset -->
<!-- source: internal/component/bgp/message/rfc7606.go -- validateAIGPAttr -->

### Internal sent-origin receipt

`wireu.WireUpdate` exposes a callback-only `SentOrigin` view for a successfully
buffered outgoing UPDATE. It is not a BGP wire attribute. The Session owns the
view; the event producer copies the source-incarnation, local-origin, and
send-scoped provenance scalars (`ConfigStatic`, `NextHopSelf`, and `Selected`
from the final writer's installed path record) onto `types.RawMessage` before
the callback returns. Received ADD-PATH provenance uses an optional
event-owned family/announcement-ordinal sidecar, preserving identifier zero
independently of destination framing. `Snapshot` does not retain the borrowed
view. Internal forwarding creates no generic metadata map for this receipt;
external event serializers format the typed fields only at their boundary.
The callback is buffered acceptance, not proof of a successful flush or TCP
delivery; ownership on a replacement Session requires its own replay authority.
<!-- source: internal/component/bgp/wireu/wire_update.go -- SentOrigin, SentPathSource, WireUpdate -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeRawUpdateBody -->

---

## 3. NOTIFICATION Message (Type 3)

RFC 4271 Section 4.5

```
 0                   1                   2                   3
 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
| Error code    | Error subcode |   Data (variable)             |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

| Field | Bytes | Description |
|-------|-------|-------------|
| Error Code | 1 | Error category |
| Error Subcode | 1 | Specific error |
| Data | Variable | Error-specific data |

### Error Codes

| Code | Name | Subcodes |
|------|------|----------|
| 1 | Message Header Error | 0=Unspecific, 1=Not Synchronized, 2=Bad Length, 3=Bad Type |
| 2 | OPEN Message Error | 0=Unspecific, 1=Unsupported Version, 2=Bad Peer AS, 3=Bad BGP ID, 4=Unsupported Param, 6=Unacceptable Hold Time, 7=Unsupported Capability, 11=Role Mismatch (RFC 9234) |
| 3 | UPDATE Message Error | 0=Unspecific, 1=Malformed Attr List, 2=Unrecognized Well-known Attr, 3=Missing Well-known Attr, 4=Attr Flags Error, 5=Attr Length Error, 6=Invalid ORIGIN, 7=AS Routing Loop (deprecated), 8=Invalid NEXT_HOP, 9=Optional Attr Error, 10=Invalid Network Field, 11=Malformed AS_PATH |
| 4 | Hold Timer Expired | 0=Unspecific |
| 5 | FSM Error (RFC 6608) | 0=Unspecified, 1=OpenSent, 2=OpenConfirm, 3=Established |
| 6 | Cease | 0=Unspecific, 1=Max Prefixes, 2=Admin Shutdown, 3=Peer Deconfigured, 4=Admin Reset, 5=Connection Rejected, 6=Config Change, 7=Connection Collision, 8=Out of Resources, 9=Hard Reset (RFC 8538), 10=BFD Down (RFC 9384) |
| 7 | ROUTE-REFRESH Message Error (RFC 7313) | 1=Invalid Message Length |
| 8 | Send Hold Timer Expired (RFC 9687) | 0=Unspecific |

Ze sends no UPDATE Message Error with subcode 3, 4, 5, 6, 8 or 11: RFC 7606
replaced the session reset for those errors.

<!-- source: internal/component/bgp/message/notification.go -- NotifyErrorCode, NotifyMessageHeader..NotifyCease -->
<!-- source: internal/component/bgp/message/notification.go -- NotifyHeader*, NotifyOpen*, NotifyUpdate*, NotifyCease* subcodes -->

### Shutdown Communication (RFC 8203/9003)

For Cease/Admin Shutdown (6,2) and Cease/Admin Reset (6,4):

```
+-------------------+
| Length (1 octet)  |  UTF-8 string length (0-128 legacy, 0-255 extended)
+-------------------+
| UTF-8 Message     |  Human-readable shutdown reason
+-------------------+
```

A text Ze encodes is at most 128 octets, because no capability tells Ze that the
peer accepts more (RFC 9003 Section 3), and Ze accepts up to 255. The `hex` form
of `request peer <selector> notify` sends the octets the operator typed.
<!-- source: internal/component/bgp/message/notification.go -- MaxShutdownMessageLen, BuildTeardownData, BuildShutdownData, Notification.ShutdownMessage -->
<!-- source: internal/component/bgp/plugins/cmd/peer/notify.go -- notifyData -->

---

## 4. KEEPALIVE Message (Type 4)

RFC 4271 Section 4.4

```
[Header only - no body]
```

KEEPALIVE has no message body. Total length is always 19 bytes (header only).

---

## 5. ROUTE-REFRESH Message (Type 5)

RFC 2918

```
 0                   1                   2                   3
 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|            AFI                | Reserved      |     SAFI      |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

| Field | Bytes | Description |
|-------|-------|-------------|
| AFI | 2 | Address Family Identifier |
| Reserved | 1 | 0=Query, 1=BoRR, 2=EoRR (RFC 7313) |
| SAFI | 1 | Subsequent Address Family Identifier |

### A Family This Speaker Did Not Advertise

RFC 2918 Section 4 obliges the speaker to ignore a ROUTE-REFRESH whose
<AFI, SAFI> it did not advertise at session establishment. `screenRouteRefresh`
applies the rule on the receive path before the message is delivered to any
plugin, using the negotiated family set, which excludes every family this
speaker did not advertise. The ignored message draws no NOTIFICATION and the
session stays Established.

<!-- source: internal/component/bgp/reactor/session_handlers.go -- screenRouteRefresh, routeRefreshFamilyUnadvertised -->

### Whose Capability Decides

RFC 2918 Section 4 conditions the answer to a ROUTE-REFRESH on what the speaker
that receives it advertised. `handleRouteRefresh` therefore reads
`Negotiated.LocalAdvertised`: a peer that did not advertise the capability itself
still gets its answer when Ze advertised it, and the message is ignored when Ze
did not.

Sending is the other direction, and needs the peer's capability. The
<AFI, SAFI> Ze asks for is one the session negotiated, which leaves out every
family the peer did not advertise. `sendRouteRefreshContext` skips a peer whose
session does not carry the family, for a normal refresh, BoRR and EoRR alike. A
command that finds no other peer to write to answers `ErrFamilyNotNegotiated`
in an operator error, so a command that sent nothing for that reason does not
read as a success. A peer without the capability is skipped in silence.

<!-- source: internal/component/bgp/reactor/session_handlers.go -- handleRouteRefresh -->
<!-- source: internal/core/bgp/capability/negotiated.go -- LocalAdvertised -->
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- sendRouteRefreshContextInInstance -->
<!-- source: internal/component/bgp/reactor/refresh_targets.go -- refreshFamilyRefused -->

### Reserved Field Values (RFC 7313)

| Value | Name | Description |
|-------|------|-------------|
| 0 | ROUTE_REFRESH_QUERY | Normal route refresh request |
| 1 | ROUTE_REFRESH_BEGIN | Beginning of Route Refresh (BoRR) |
| 2 | ROUTE_REFRESH_END | End of Route Refresh (EoRR) |

The redefinition is scoped to the capability. RFC 7313 Sections 4 and 5 apply
only when the speaker has received the Enhanced Route Refresh Capability
(code 70) from the peer. Without it the octet is RFC 2918's Reserved field.
Section 3 says the receiver ignores that field, so before any reader sees a
4-octet body from such a peer, the receive path delivers a copy whose third
octet is 0 (`normalizeReceivedRouteRefresh`): every consumer, plugins, the
received route set and the refresh handler alike, reads a plain refresh
whatever the peer sent. With it, a 4-octet message whose subtype is not 0, 1 or 2 is ignored before
any plugin sees it, and the speaker logs an error (RFC 7313 Section 5).

<!-- source: internal/component/bgp/reactor/session_handlers.go -- routeRefreshSubtypeUnknown -->
<!-- source: internal/component/bgp/reactor/selected_refresh_eor.go -- Session.normalizeReceivedRouteRefresh -->


### A Body That Is Not 4 Octets

Two NOTIFICATIONs are possible, and the same scoping picks between them. RFC
7313 Section 5 gives its ROUTE-REFRESH Message Error to a peer that sent
capability 70, and only for Message Subtype 1 and 2. Every other malformed
ROUTE-REFRESH gets RFC 4271 Section 6.1, because RFC 2918 defines no error
handling of its own.

| Peer sent capability 70 | Message Subtype | Error Code | Error Subcode | Data field |
|-------------------------|-----------------|------------|---------------|------------|
| No | any, and unread | 1 (Message Header Error) | 2 (Bad Message Length) | The erroneous Length field |
| Yes | 1 (BoRR) or 2 (EoRR) | 7 (ROUTE-REFRESH Message Error) | 1 (Invalid Message Length) | The complete ROUTE-REFRESH message |
| Yes | 0 (request), or absent because the body is under 3 octets | 1 (Message Header Error) | 2 (Bad Message Length) | The erroneous Length field |
| Yes | other than 0, 1 or 2 | None. RFC 7313 Section 5 obliges the speaker to ignore the message, whatever its length | | |

<!-- source: internal/component/bgp/message/routerefresh.go -- RouteRefresh struct, RouteRefreshSubtype -->
<!-- source: internal/component/bgp/reactor/session_handlers.go -- handleRouteRefresh, validateRouteRefreshLength -->

---

## Extended Message Support (RFC 8654)

The capability raises the maximum length of UPDATE, NOTIFICATION and ROUTE-REFRESH
from 4096 to 65535 bytes. Each direction depends on one advertisement:
- Receiving: Ze accepts more than 4096 bytes when Ze advertised the capability
- Sending: Ze sends more than 4096 bytes only when the peer advertised it
- OPEN stays limited to 4096 bytes and KEEPALIVE is always 19 bytes

[Extended messages](../edge-cases/extended-message.md) describes both limits.

<!-- source: internal/component/bgp/message/header.go -- ValidateLengthWithMax, MaxMessageLength -->

---

## Go Implementation Notes

### Message Interface

Message embeds WireWriter for zero-allocation encoding:

```go
// WireWriter in internal/core/bgp/context/context.go (not wire package due to import cycle)
type WireWriter interface {
    Len(ctx *EncodingContext) int
    WriteTo(buf []byte, off int, ctx *EncodingContext) int
}

// Message in internal/component/bgp/message/message.go
type Message interface {
    context.WireWriter
    Type() MessageType
}

type MessageType uint8

const (
    TypeOPEN         MessageType = 1
    TypeUPDATE       MessageType = 2
    TypeNOTIFICATION MessageType = 3
    TypeKEEPALIVE    MessageType = 4
    TypeROUTEREFRESH MessageType = 5
)

// Context-independent messages ignore context
func (k *Keepalive) Len(_ *context.EncodingContext) int { return HeaderLen }
func (k *Keepalive) WriteTo(buf []byte, off int, _ *context.EncodingContext) int {
    // write 19-byte header...
}

// Context-dependent messages use context for encoding decisions
func (u *Update) Len(ctx *context.EncodingContext) int {
    // Size depends on ASN4, ADD-PATH in context
}
```

### Header Parsing

```go
const (
    MarkerLen = 16
    HeaderLen = 19
    MaxMsgLen = 4096
    ExtMsgLen = 65535
)

var Marker = [16]byte{0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
                      0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}

func ParseHeader(data []byte) (Header, error) {
    if len(data) < HeaderLen {
        return Header{}, ErrShortRead
    }
    for i := range MarkerLen {
        if data[i] != 0xFF {
            return Header{}, ErrInvalidMarker
        }
    }
    length := binary.BigEndian.Uint16(data[16:18])
    if length < HeaderLen {
        return Header{}, ErrInvalidLength
    }
    return Header{
        Length: length,
        Type:   MessageType(data[18]),
    }, nil
}
```

ParseHeader only reports which check failed. Both session read paths
(`readAndProcessMessage` and the coalescing reader) answer its error with
`Session.notifyHeaderErr`, which sends the RFC 4271 Section 6.1 NOTIFICATION
before Event 21 fires and the connection closes: `ErrInvalidMarker` becomes 1/1
(Connection Not Synchronized) with no Data, and `ErrInvalidLength` becomes 1/2
(Bad Message Length) whose Data is the received Length field. Every FSM state
that reads a message header goes through one of those two paths.

<!-- source: internal/component/bgp/message/message.go -- Message interface, writeHeader -->
<!-- source: internal/component/bgp/message/header.go -- ParseHeader, Header struct -->
<!-- source: internal/component/bgp/reactor/session_read.go -- notifyHeaderErr -->
<!-- source: internal/core/bgp/context/context.go -- WireWriter interface -->

---

**Created:** 2025-12-19
**Last Updated: 2026-01-30
