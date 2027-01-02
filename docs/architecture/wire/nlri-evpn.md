# EVPN NLRI Wire Format (RFC 7432)

**Source:** ExaBGP `bgp/message/update/nlri/evpn/`
**Family:** AFI 25 (L2VPN), SAFI 70 (EVPN)

<!-- source: internal/core/family/family.go -- AFIL2VPN, SAFIEVPN -->
<!-- source: internal/component/bgp/plugins/nlri/evpn/types.go -- L2VPNEVPN -->

---

## Common Header

All EVPN NLRIs share this structure:

```
+---------------------------+
|   Route Type (1 octet)    |
+---------------------------+
|   Length (1 octet)        |  Payload length (excludes header)
+---------------------------+
|   Route Data (variable)   |  Type-specific payload
+---------------------------+
```

<!-- source: internal/component/bgp/plugins/nlri/evpn/types.go -- EVPN common header structure -->

---

## Route Types

| Type | Name | ExaBGP Class |
|------|------|--------------|
| 1 | Ethernet Auto-Discovery | `EthernetAD` |
| 2 | MAC/IP Advertisement | `MAC` |
| 3 | Inclusive Multicast Ethernet Tag | `Multicast` |
| 4 | Ethernet Segment | `Segment` |
| 5 | IP Prefix | `Prefix` |

<!-- source: internal/component/bgp/plugins/nlri/evpn/types.go -- EVPNRouteType1..EVPNRouteType5 -->

### Received lengths

The session checks the Length of every received route, announced or withdrawn,
before the RIB or a relay sees it. The octets are those after the two-octet header:

| Type | Accepted Length | RFC |
|------|-----------------|-----|
| 1 | 25 | RFC 7432 Section 7.1 |
| 2 | 33 or 36 (no IP), 37 or 40 (IPv4), 49 or 52 (IPv6); the second of each has two labels | RFC 7432 Section 7.2 |
| 3 | 17 (IPv4), 29 (IPv6) | RFC 7432 Section 7.3 |
| 4 | 23 (IPv4), 35 (IPv6) | RFC 7432 Section 7.4 |
| 5 | 34 (IPv4), 58 (IPv6) | RFC 9136 Section 3.1 |

Any other length resets the session. RFC 7606 Section 5.3 makes the attribute
incorrect when the length of an NLRI is inconsistent with the AFI/SAFI, and
Section 3(j) requires the reset when the NLRI cannot be parsed. RFC 9136 asks for
treat-as-withdraw for some combinations of field values, and names no reaction to a
wrong Length. EVPN registers the check as its `nlrisyntax` Retain answer
(`retainEVPNNLRI`), and `typedNLRIEdit` reaches it through that registry.

The check reads the Length alone. A route whose Length is accepted and whose inner
address length octet disagrees with it is not refused here.

<!-- source: internal/component/bgp/message/evpn_nlri.go -- validEVPNNLRILengths, validEVPNRouteLength, retainEVPNNLRI -->
<!-- source: internal/component/bgp/reactor/session_validation_nlritype.go -- typedNLRIEdit -->

---

## Type 1: Ethernet Auto-Discovery

### Wire Format

```
+---------------------------+
|   Route Type = 1          |  1 octet
+---------------------------+
|   Length = 25             |  1 octet
+---------------------------+
|   RD (8 octets)           |  Route Distinguisher
+---------------------------+
|   ESI (10 octets)         |  Ethernet Segment Identifier
+---------------------------+
|   Ethernet Tag (4 octets) |
+---------------------------+
|   MPLS Label (3 octets)   |  One fixed-width field
+---------------------------+
```
The payload length is 25 bytes; the total NLRI length is 27 bytes. The label
field is present even when its value is zero, as required for Ethernet A-D per
ES. It is not a variable MPLS label stack. Received low bits are preserved;
decoding does not require a bottom-of-stack bit.

### ExaBGP Offsets

```python
# After 2-byte header:
# RD: 2-10, ESI: 10-20, ETag: 20-24, Label: 24-27
```

<!-- source: internal/component/bgp/plugins/nlri/evpn/types.go -- EVPNType1.WriteTo, EVPNType1.Len -->

---

## Type 2: MAC/IP Advertisement

### Wire Format

```
+---------------------------+
|   Route Type = 2          |  1 octet
+---------------------------+
|   Length                  |  1 octet (33-52 depending on IP and labels)
+---------------------------+
|   RD (8 octets)           |
+---------------------------+
|   ESI (10 octets)         |
+---------------------------+
|   Ethernet Tag (4 octets) |
+---------------------------+
|   MAC Length (1 octet)    |  In bits (usually 48)
+---------------------------+
|   MAC Address (6 octets)  |
+---------------------------+
|   IP Length (1 octet)     |  In bits (0, 32, or 128)
+---------------------------+
|   IP Address (0/4/16)     |  Optional
+---------------------------+
|   MPLS Label1 (3 octets)  |  L2 VNI
+---------------------------+
|   MPLS Label2 (3 octets)  |  Optional L3 VNI
+---------------------------+
```

### Valid Lengths (including header)

| Scenario | Length |
|----------|--------|
| No IP, 1 label | 35 |
| No IP, 2 labels | 38 |
| IPv4, 1 label | 39 |
| IPv4, 2 labels | 42 |
| IPv6, 1 label | 51 |
| IPv6, 2 labels | 54 |

### ExaBGP Offsets

```python
# After 2-byte header:
# RD: 2-10, ESI: 10-20, ETag: 20-24
# MAClen: 24, MAC: 25-31, IPlen: 31
# IP: 32+ (0/4/16 bytes), Label: after IP
```

The MAC/IP length-field fixtures retain the mandatory first label; their
malformed cases vary only the advertised address length.

<!-- source: internal/component/bgp/plugins/nlri/evpn/types_test.go -- evpnT2Body, TestEVPNMACAddressLength, TestEVPNIPAddressLength -->

The short-IP octet fixtures instead end the framed body inside the advertised
IP field, so the IP decoder rejects them with `ErrEVPNTruncated`. The header
length matches the supplied body; these are not common-header truncation tests.
They also retain variants with the helper's three label octets appended.
For an address short by one octet, the IP decoder consumes the first label
octet and the label decoder rejects the two remaining octets with
`nlri.ErrShortRead`. Both variants must yield neither a route nor a remainder.
RFC 7432 Sections 7.2 and 9.2.1 fix the IP field's width; no delimiter identifies
an early label independently of that width.

<!-- source: internal/component/bgp/plugins/nlri/evpn/rfc7432_type2_ip_test.go -- TestRFC7432Type2IPAddressOctetsShort -->
<!-- source: internal/component/bgp/plugins/nlri/evpn/types.go -- ParseEVPN, parseEVPNType2 -->

### Route Key (for equality)

Per RFC 7432 Section 7.2, key components are:
- Ethernet Tag
- MAC Address
- IP Address (if present)

**NOT** included: ESI, Labels (these are attributes)

<!-- source: internal/component/bgp/plugins/nlri/evpn/types.go -- EVPNType2 wire format parsing -->

---

## Type 3: Inclusive Multicast Ethernet Tag

### Wire Format

```
+---------------------------+
|   Route Type = 3          |  1 octet
+---------------------------+
|   Length = 17/29          |  1 octet (IPv4/IPv6)
+---------------------------+
|   RD (8 octets)           |
+---------------------------+
|   Ethernet Tag (4 octets) |
+---------------------------+
|   IP Length (1 octet)     |  32 or 128 bits
+---------------------------+
|   Originating Router IP   |  4 or 16 octets
+---------------------------+
```

<!-- source: internal/component/bgp/plugins/nlri/evpn/types.go -- evpnType3 (Inclusive Multicast) -->

---

## Type 4: Ethernet Segment

### Wire Format

```
+---------------------------+
|   Route Type = 4          |  1 octet
+---------------------------+
|   Length = 23/35          |  1 octet (IPv4/IPv6)
+---------------------------+
|   RD (8 octets)           |
+---------------------------+
|   ESI (10 octets)         |
+---------------------------+
|   IP Length (1 octet)     |  32 or 128 bits
+---------------------------+
|   Originating Router IP   |  4 or 16 octets
+---------------------------+
```

<!-- source: internal/component/bgp/plugins/nlri/evpn/types.go -- evpnType4 (Ethernet Segment) -->

---

## Type 5: IP Prefix

### Wire Format

```
+---------------------------+
|   Route Type = 5          |  1 octet
+---------------------------+
|   Length = 34/58          |  1 octet (IPv4/IPv6)
+---------------------------+
|   RD (8 octets)           |
+---------------------------+
|   ESI (10 octets)         |
+---------------------------+
|   Ethernet Tag (4 octets) |
+---------------------------+
|   IP Prefix Length (1)    |  In bits
+---------------------------+
|   IP Prefix (4/16 octets) |  Full address width
+---------------------------+
|   Gateway IP (4/16)       |  Same AF as prefix
+---------------------------+
|   MPLS Label (3 octets)   |
+---------------------------+
```

RFC 9136 Section 3 uses a fixed-width prefix address and gateway, followed by
one three-octet label. The prefix length identifies the significant bits; it
does not shorten either address field. Local encoding masks host bits and
requires the gateway to use the prefix's address family. An omitted gateway
is encoded as zero and an omitted label retains the mandatory zero-valued field.

<!-- source: internal/component/bgp/plugins/nlri/evpn/types.go -- EVPNType5 (IP Prefix) -->

### Overlay Index

RFC 9136 Section 3.2 makes a non-zero ESI or GW IP the route's Overlay Index,
and Section 3.1 holds each field to zero unless it is the index. An originated
IP Prefix route names its index with the route keyword `overlay-index`, and Ze
checks the two fields against it before writing any byte:

| `overlay-index` | ESI (octets 8-17) | GW IP |
|-----------------|-------------------|-------|
| `esi` | must be non-zero | must be zero or absent |
| `gateway-ip` | must be zero or absent | must be a non-zero address |
| `none` | must be zero or absent | must be zero or absent |
| keyword omitted | must be zero or absent | must be zero or absent |

The keyword is accepted on `ip-prefix` routes only, in the route command, in
native configuration and in `update text`. Each refusal names the field, the
reason and the keyword or field to change. The label is not checked: RFC 9136
says it SHOULD be zero when an Overlay Index is used. Received routes are not
judged against this table; the receive-side rules (both fields non-zero, a zero
label without an index) are open gaps in `standards/rfc/short/rfc9136.md`.

<!-- source: internal/component/bgp/plugins/nlri/evpn/overlay_index.go -- checkOverlayIndex -->
<!-- source: internal/component/bgp/plugins/nlri/evpn/encode.go -- parseL2VPNArgs -->
<!-- source: internal/component/bgp/plugins/nlri/evpn/plugin.go -- buildEVPNFromParams -->

---

## ExaBGP Implementation

### Base Class

```python
@NLRI.register(AFI.l2vpn, SAFI.evpn)
class EVPN(NLRI):
    HEADER_SIZE = 2  # type(1) + length(1)
    CODE: ClassVar[int] = -1  # Set by decorator

    def __init__(self, packed: Buffer) -> None:
        NLRI.__init__(self, AFI.l2vpn, SAFI.evpn)
        self._packed = bytes(packed)

    def pack_nlri(self, negotiated: Negotiated) -> Buffer:
        return self._packed  # Zero-copy
```

### Type 2 (MAC) Example

```python
@EVPN.register_evpn_route(code=2)
class MAC(EVPN):
    NAME = 'MAC/IP advertisement'
    SHORT_NAME = 'MACAdv'

    @property
    def rd(self) -> RouteDistinguisher:
        return RouteDistinguisher(self._packed[2:10])

    @property
    def esi(self) -> ESI:
        return ESI(self._packed[10:20])

    @property
    def mac(self) -> MACQUAL:
        return MACQUAL(self._packed[25:31])

    @property
    def ip(self) -> IP | None:
        iplen_bits = self._packed[31]
        if iplen_bits == 0:
            return None
        return IP.create_ip(self._packed[32:32 + iplen_bits // 8])

    def __eq__(self, other):
        # ESI and label NOT part of comparison
        return (self.CODE == other.CODE and
                self.rd == other.rd and
                self.etag == other.etag and
                self.mac == other.mac and
                self.ip == other.ip)
```

---

## JSON Output

### Type 2 (MAC/IP)

```json
{
  "code": 2,
  "parsed": true,
  "raw": "...",
  "name": "MAC/IP advertisement",
  "rd": "65000:100",
  "esi": "00:11:22:33:44:55:66:77:88:99",
  "etag": 0,
  "mac": "aa:bb:cc:dd:ee:ff",
  "label": [ [100, 1601] ],
  "ip": "10.0.0.1"
}
```

### Generic (Unknown Type)

```json
{
  "code": 99,
  "parsed": false,
  "raw": "630A..."
}
```

---

## Ze Implementation Notes

### Local route origination

The route-command encoder and native `update` configuration support Ethernet
A-D, MAC/IP, IMET, Ethernet Segment, and IP Prefix NLRIs. `BuildEVPN` rejects
Ethernet A-D per-ES routes (Ethernet Tag `4294967295`) unless they have an
IPv4-address-specific Type 1 RD, a zero three-octet NLRI label, an ESI Label
extended community, and at least one Route Target. IMET advertisements require
at least one Route Target. Ethernet Segment advertisements require a Type 1 RD
and the dedicated ES-Import Route Target (`0x06/0x02`) specified by RFC 7432
Section 8.1.1; neither an ordinary Route Target nor an ESI Label substitutes for it.

An Ethernet A-D per-ES route also has its ESI Label checked against the
redundancy mode it signals (RFC 7432 Section 8.2.1). The route keyword
`redundancy-mode all-active` or `redundancy-mode single-active` states the mode
the operator wants, and it is accepted only on an `ethernet-ad` route with
`etag 4294967295`. Ze checks the ESI Label you supply against that mode. It
does not write the Label for you.

| Mode | Single-Active flag (low bit of octet 2) | ESI label (high-order 20 bits of octets 5 to 7) |
|------|------------------------------------------|--------------------------------------------------|
| `all-active` | must be 0 | must be a valid MPLS label, 16 to 1048575 (RFC 3032 Section 6 reserves 0 to 15) |
| `single-active` | must be 1 | any value (the RFC says SHOULD be valid, and Ze does not enforce it) |
| keyword omitted | states the mode | checked as `all-active` when the flag is 0 |

The keyword exists in the route command and in native configuration. A path
that validates NLRI bytes with no mode attached, such as a locally built API
batch, lets the flag state the mode, as in the last row. Each refusal names the
community, the reason, and the corrected community value.
The route-command builder also rejects an empty NLRI and requires an explicit
unicast next hop. Missing, unspecified, and multicast next hops are refused
before any UPDATE is built. Native configuration preserves `next-hop self`
through route conversion and resolves it from the connected session's local
endpoint before emission, independently of the NLRI's originator address or the
peer's default export next-hop policy.

The same checks apply to locally built API batches, including announcements
queued before a session is established. `update text` checks its announcements
before creating a batch. Withdrawals and received wire replay do not acquire
these sender checks; received NLRI still passes the session's framing and
fixed-field validation.

The local encoder also refuses extended-community values whose byte length is
not a multiple of eight. These incomplete values cannot satisfy a required
Route Target, ESI Label, or ES-Import community.

An IMET route command supplies its Route Target explicitly:

```
multicast rd 65000:7 next-hop 192.0.2.1 extended-community target:65000:100
```

`extended-community` can be repeated and accepts the shared named community
syntax or an eight-octet hexadecimal value. A Route Origin community is not a
substitute for a Route Target.

Native configuration supplies the same route fields after `l2vpn/evpn add`.
Shared path attributes belong in the `attribute` block:

```
update {
    attribute {
        next-hop 192.0.2.1;
        extended-community [ target:65000:100 0x0601000000001000 ];
    }
    nlri {
        l2vpn/evpn add ethernet-ad rd 192.0.2.1:7 esi 00:01:02:03:04:05:06:07:08:09 etag 4294967295 redundancy-mode all-active;
    }
}
```

For IMET and Ethernet Segment routes, `ip` supplies the originating router's
address independently of the MP_REACH next hop. Without `ip`, the encoder uses
an explicit next-hop address; `next-hop self` alone cannot supply an
originating router's address while configuration is being parsed.
Both NLRI-only and route-command encoders reject a missing originating address
before writing IMET or Ethernet Segment bytes. MAC/IP advertisements always
carry their first three-octet label field, including when its value is zero.
`update text` also judges an SRv6 Prefix-SID against each EVPN section: a SID
Structure whose transposition length exceeds the 24-bit label field is refused
before any bytes are written (RFC 9252 Section 6).

<!-- source: internal/component/bgp/plugins/nlri/evpn/encode.go -- EncodeRoute -->
<!-- source: internal/component/bgp/message/update_build_evpn.go -- ValidateEVPNOrigination -->
<!-- source: internal/component/bgp/message/update_build_evpn.go -- checkESILabelRedundancy -->
<!-- source: internal/component/bgp/plugins/nlri/evpn/encode.go -- parseL2VPNArgs -->
<!-- source: internal/component/bgp/plugins/cmd/update/update_text.go -- ParseUpdateText -->
<!-- source: internal/component/bgp/plugins/nlri/evpn/config.go -- parseConfigRoute -->
<!-- source: internal/component/bgp/reactor/evpn_origination.go -- validateQueuedEVPNOrigin -->

### BGP control-plane role

Ze's EVPN role is a BGP control-plane speaker: it receives and propagates EVPN
routes and originates routes explicitly supplied by configuration or the API.
It does not instantiate MAC-VRFs, attach CEs, learn or age local MAC addresses,
elect a DF, allocate service labels, or forward Ethernet/BUM packets. Non-CIDR
EVPN best changes do not enter the system IP FIB.

This distinguishes route requirements from the following conditional PE
procedures in RFC 7432:

| Procedure | Condition in the RFC |
|-----------|----------------------|
| VLAN-to-Ethernet-Tag binding (§6.3) | A VLAN-aware bundle service has bridge tables and a provider VID assignment. Ze instead takes the explicit Ethernet Tag. |
| RT auto-derivation (§§7.10–7.10.1) | The PE chooses automatic RT derivation. Ze uses explicitly configured RTs, the other permitted choice. |
| Complete per-ES RT set (§8.2.1.1) | A PE knows the EVIs to which its Ethernet segment belongs. Ze requires an RT on each originated per-ES route but has no ES-to-EVI membership database from which to construct the entire set. |
| Split horizon and ESI-label assignment (§§8.3–8.3.1.2) | A multihomed PE forwards BUM traffic using ingress replication or P2MP MPLS LSPs. |
| DF election (§8.5) | PEs share an attached Ethernet segment. |
| Default-gateway MAC forwarding state (§10.1) | A PE acts as the EVPN default gateway and imports the gateway route. |
| Tree identity, EVI label binding, and aggregation re-advertisement (§11.2) | A PE selects and manages a P-multicast tree; aggregation additionally binds EVIs to that tree. |
| P2MP leaf selection and packet encapsulation (§13.1) | A PE forwards flooded CE packets over P2MP LSPs. |
| MAC-age withdrawal (§17.3) | A locally learned MAC entry ages out on a PE. |

These PE procedures are not implemented by the BGP role. Explicitly
originating a route does not create their missing service or forwarding
state, and is not evidence of full PE conformance.

<!-- source: internal/component/bgp/plugins/nlri/evpn/register.go -- init -->
<!-- source: internal/component/sysrib/sysrib.go -- processEvent -->

### Packed-Bytes-First Pattern

Store complete wire format including header:

```go
type EVPN struct {
    packed []byte  // [type:1][length:1][payload...]
}

func (e *EVPN) RouteType() int {
    return int(e.packed[0])
}

func (e *EVPN) RD() RouteDistinguisher {
    return ParseRD(e.packed[2:10])
}
```

### Type Registry

```go
var evpnRegistry = map[int]EVPNUnpacker{
    1: unpackEthernetAD,
    2: unpackMAC,
    3: unpackMulticast,
    4: unpackSegment,
    5: unpackPrefix,
}
```

<!-- source: internal/component/bgp/plugins/nlri/evpn/types.go -- EVPN type parsing and encoding -->

---

**Last Updated:** 2026-09-23
