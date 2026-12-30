# ZeBGP vs ExaBGP Implementation Comparison Report

> **Historical snapshot (superseded):** This report was generated in December 2025
> against an early ZeBGP prototype and is retained only for historical reference.
> Do not use it to judge current Ze behavior. On 2026-12-30 its lists of missing
> features and its wrong "not supported" rows were checked against the code and
> corrected. The other rows still describe the prototype, and the ExaBGP column
> was not checked again. For current behavior, see
> [exabgp-bridge.md](../architecture/exabgp-bridge.md),
> [exabgp-differences.md](exabgp-differences.md), and `docs/features.md`.

**Generated:** 2025-12-20
**Purpose:** Identify logic differences between ZeBGP (Go) and ExaBGP (Python) implementations

---

## Executive Summary

| Area | ZeBGP Approach | ExaBGP Approach | Alignment Level |
|------|----------------|-----------------|-----------------|
| **Message Parsing** | Wire-level, minimal | Deep parsing, full validation | Medium |
| **Capability Negotiation** | See section 2.1 | 18 capabilities, RFC 9072 | Medium |
| **Path Attributes** | Struct-based, no cache | Class-based, extensive cache | Medium |
| **NLRI Types** | Good coverage | Complete coverage | Good |
| **FSM** | Event-driven, 90s hold | Procedural, 180s hold | Medium |
| **Reactor/Session** | Goroutines | Asyncio/generators | Different paradigm |
| **Config Parsing** | Schema-driven | Section-based | Good |

---

## 1. Message Parsing Comparison

### 1.1 OPEN Message

| Aspect | ZeBGP | ExaBGP |
|--------|-------|--------|
| **Capability Parsing** | Deferred (raw bytes stored) | Immediate (full object parsing) |
| **Version Validation** | Not shown in OPEN | Strict (only BGP v4) |
| **Error Handling** | Returns Go errors | Raises Python Notify exceptions |
| **Memory Model** | References optional params | Parses all capabilities into objects |
| **Extensibility** | Manual capability parsing needed | Registered capability handlers |

### 1.2 UPDATE Message

| Aspect | ZeBGP | ExaBGP |
|--------|-------|--------|
| **Parsing Depth** | 2-level (sections only) | Full recursive parsing |
| **Memory Usage** | Minimal (references) | Significant (parsed objects) |
| **Message Fragmentation** | Splits an UPDATE to the size the session allows | Automatic via generator |
| **EOR Detection** | Every family | Multi-family support |
| **MP-BGP Support** | MP_REACH_NLRI and MP_UNREACH_NLRI | Full MPRNLRI/MPURNLRI |
| **AddPath Support** | RFC 7911 | Full RFC 7911 support |
| **Message Size Handling** | Checked on receipt, split on sending | Dynamic fragmentation |

<!-- source: internal/component/bgp/message/update_split.go -- Splitter.Split -->
<!-- source: internal/component/bgp/message/eor.go -- IsEndOfRIBAnyFamily -->

### 1.3 NOTIFICATION Message

| Aspect | ZeBGP | ExaBGP |
|--------|-------|--------|
| **Shutdown Communication** | Read and sent (RFC 9003) | Full RFC 8203/9003 support |
| **Error Code Coverage** | 12 subcodes defined | 48+ subcodes mapped |
| **Data Parsing** | UTF-8 shutdown messages | UTF-8 shutdown messages |
| **Error Messages** | Generic | Detailed per-subcode |
| **Data Validation** | Length and UTF-8 checks | Length/UTF-8/overflow checks |

<!-- source: internal/component/bgp/message/notification.go -- ShutdownMessage, BuildShutdownData -->

### 1.4 KEEPALIVE Message

| Aspect | ZeBGP | ExaBGP |
|--------|-------|--------|
| **Payload Validation** | Refused: the length must be exactly 19 octets | Raises exception |
| **Memory Model** | Singleton | New instance |
| **Error Handling** | Strict | Strict |

### 1.5 Header Parsing

| Aspect | ZeBGP | ExaBGP |
|--------|-------|--------|
| **Parsing Errors** | Explicit error types | Implicit in protocol layer |
| **Type Validation** | Per-type length validation | Per-type length validation |
| **Message Lengths** | Per-type minimum, and exact for KEEPALIVE | Per-type min/exact lengths |
| **Extended Messages** | The upper bound follows the negotiation | Not visible in code |

<!-- source: internal/component/bgp/message/header.go -- ValidateLength, ValidateLengthWithMax -->

---

## 2. Capability Negotiation Comparison

### 2.1 Supported Capabilities

**ZeBGP:**

| Capability | Code | Specification |
|------------|------|---------------|
| Multiprotocol Extensions | 1 | RFC 4760 |
| Route Refresh | 2 | RFC 2918 |
| Extended Next Hop | 5 | RFC 8950 |
| Extended Message | 6 | RFC 8654 |
| BGP Role | 9 | RFC 9234 |
| Graceful Restart | 64 | RFC 4724 |
| 4-Byte AS Number | 65 | RFC 6793 |
| ADD-PATH | 69 | RFC 7911 |
| Enhanced Route Refresh | 70 | RFC 7313 |
| Long-Lived Graceful Restart | 71 | RFC 9494 |
| FQDN | 73 | draft-walton-bgp-hostname-capability |
| BFD Strict Mode | 74 | draft-ietf-idr-bgp-bfd-strict-mode |
| Software Version | 75 | draft-abraitis-bgp-version-capability |
| Paths Limit | 76 | draft-abraitis-idr-addpath-paths-limit |
| Link-Local Next Hop | 77 | draft-ietf-idr-linklocal-capability |

Ze also reads and writes the extended optional parameters of RFC 9072.

<!-- source: internal/core/bgp/capability/capability.go -- CodeEnhancedRouteRefresh, CodeRole, CodeLinkLocalNextHop -->
<!-- source: internal/component/bgp/plugins/softver/softver.go -- softverCapCode -->
<!-- source: internal/component/bgp/message/open.go -- ExtendedParamMarker -->

**ExaBGP Additional Capabilities:**
- Outbound Route Filtering (3)
- Dynamic Capability (67)
- Multi-Session BGP (68)
- Operational (0xB9)
- Cisco variants (0x80, 0x83)

### 2.2 Negotiation Logic

| Aspect | ZeBGP | ExaBGP |
|--------|-------|--------|
| **Parsing** | Sequential TLV, with the RFC 9072 extended format | Complex with RFC 9072 extended format |
| **Negotiation** | Pure intersection, silent | Intersection + validation + error generation |
| **Conflict Handling** | Silent/no reporting | Active detection & RFC error codes |
| **Architecture** | Stateless functions | Stateful Negotiated class |
| **Unknown Caps** | Preserved as-is | Classified by IANA range |
| **Validation** | None | Comprehensive pre-connection validation |
| **Error Return** | Simple errors | RFC 4271 error tuples |

### 2.3 ADD-PATH Handling

| Aspect | ZeBGP | ExaBGP |
|--------|-------|--------|
| **Storage** | Mode field per family | Separate send/recv tracking |
| **Negotiation** | Per-family asymmetric | RequirePath class |
| **Modes** | None/Receive/Send/Both | Same via bitwise ops |

### 2.4 Extended Message

| Aspect | ZeBGP | ExaBGP |
|--------|-------|--------|
| **Size Constants** | 4096 and 65535 | INITIAL_SIZE=4096, EXTENDED_SIZE=65535 |
| **Integration** | Applied on negotiation, each direction on its own | Applied on negotiation |

---

## 3. Path Attributes Comparison

### 3.1 ORIGIN

| Aspect | ZeBGP | ExaBGP |
|--------|-------|--------|
| **Validation** | Strict - rejects invalid | Permissive - accepts any |
| **Caching** | None | All 3 instances pre-cached |
| **Parsing** | Function-based | Classmethod-based |

### 3.2 AS_PATH / AS4_PATH

| Aspect | ZeBGP | ExaBGP |
|--------|-------|--------|
| **Segment max** | Relies on caller | Auto-splits at 255 |
| **AS_TRANS** | Explicit constant (23456) | Via `ASN.trans()` object |
| **Merge strategy** | Explicit merge function | Implicit during unpack |
| **Peer support** | Parameter-driven | `negotiated.asn4` flag |

### 3.3 Communities

| Aspect | ZeBGP | ExaBGP |
|--------|-------|--------|
| **Design** | Flat types | Hierarchical OOP |
| **Large comm dedup** | Yes | Yes |
| **Extended IPv6** | Yes (RFC 5701) | Yes (RFC 5701) |
| **Sorting** | None | Auto-sort |

<!-- source: internal/core/bgp/attribute/community.go -- LargeCommunities, ParseIPv6ExtendedCommunities -->

### 3.4 MP_REACH_NLRI / MP_UNREACH_NLRI

| Aspect | ZeBGP | ExaBGP |
|--------|-------|--------|
| **Family negotiation** | Checked against the negotiated families | Strict validation |
| **Extended nexthop** | Via the RFC 8950 capability | Via capability flag |
| **AddPath** | Via negotiation | Via negotiation |
| **Route Distinguisher** | VPN families | Full VPN support |
| **Chunking** | Respects the message size | Respects attr size limits |
| **Error handling** | Strict | Error recovery fallback |

<!-- source: internal/component/bgp/reactor/session_validation.go -- validateUpdateFamilies -->
<!-- source: internal/component/bgp/message/chunk_mp_nlri.go -- ChunkMPNLRI -->

---

## 4. NLRI Types Comparison

### 4.1 Coverage

Checked on 2026-10-22 against Ze's NLRI plugins (`internal/component/bgp/plugins/nlri/`)
and ExaBGP commit f9bfb853b (`src/exabgp/bgp/message/update/nlri/`). Where the two
projects still differ in behavior, [ExaBGP differences](exabgp-differences.md)
lists it; how Ze accepts ExaBGP commands and emits ExaBGP JSON is in
[the ExaBGP bridge](../architecture/exabgp-bridge.md).

| Type | ZeBGP | ExaBGP |
|------|-------|--------|
| IPv4/IPv6 Unicast | Full | Full |
| IPv4/IPv6 Multicast | Full | Full |
| IPVPN | Full | Full |
| EVPN (5 types) | Full (route types 1 to 5) | Full |
| FlowSpec (`ipv4/flow`, `ipv6/flow`, `ipv4/flow-vpn`, `ipv6/flow-vpn`) | Yes: component types 1 to 13 (RFC 8955, RFC 8956), every RFC 8955 Section 7 action, redirect-to-IP, the Simpson redirect, interface-set, and the RFC 8956 Section 6.1 IPv6 route-target redirect, sent as `redirect:[<ipv6>]:<nn>` and translated from ExaBGP's `redirect [<ipv6>]:<nn>` | Yes: the same components and actions, and the IPv6 route-target redirect (`redirect [<ipv6>]:<nn>`) |
| BGP-LS | Full | Full |
| VPLS (`l2vpn/vpls`) | Yes | Yes |
| RTC | Yes (update text, ExaBGP bridge) | Yes |
| MVPN (`ipv4/mvpn`, `ipv6/mvpn`) | Yes | Yes |
| MUP (`ipv4/mup`, `ipv6/mup`) | Yes | Yes |
| SR Policy (`ipv4/sr-policy`, `ipv6/sr-policy`) | Yes | Yes |

### 4.2 ADD-PATH Support

| NLRI Type | ZeBGP | ExaBGP |
|-----------|-------|--------|
| INET | Yes | Yes |
| IPVPN | Yes | Yes |
| EVPN | Yes | No (TODO) |
| BGP-LS | No | No (TODO) |
| FlowSpec | Yes | No |

---

## 5. FSM Comparison

### 5.1 State Definitions

Both use same RFC 4271 states:
- IDLE (0x01)
- ACTIVE (0x02)
- CONNECT (0x04)
- OPENSENT (0x08)
- OPENCONFIRM (0x10)
- ESTABLISHED (0x20)

### 5.2 Timer Defaults

| Timer | ZeBGP | ExaBGP | RFC 4271 |
|-------|-------|--------|----------|
| Hold Time | 90s | 180s | 90s |
| Connect Retry | 120s | N/A | 120s |
| Keepalive | hold/3 | hold/3 | hold/3 |

### 5.3 Architecture

| Aspect | ZeBGP | ExaBGP |
|--------|-------|--------|
| **FSM Architecture** | Event-driven | Procedural/Direct state change |
| **Timer Implementation** | time.Timer objects | Polling-based with timestamps |
| **Error Handling** | Event + channel signaling | Exception raising (Notify) |
| **Concurrency Model** | Goroutines + sync primitives | Asyncio single-threaded |

---

## 6. Reactor/Session Management Comparison

### 6.1 Architecture

| Aspect | ZeBGP | ExaBGP |
|--------|-------|--------|
| **Concurrency** | Goroutine-per-peer | Single event loop |
| **I/O Model** | Blocking with deadlines | Non-blocking async |
| **Thread Safety** | Mutex-protected | Single-threaded |
| **Timer Accuracy** | Precise (hardware) | Polling-based |

### 6.2 Missing Features in ZeBGP

None of the six features this section listed in 2025 is missing today:

| Feature | In Ze |
|---------|-------|
| Configuration reload (SIGHUP) | Yes, also with `request reload` |
| Adj-RIB-In and Adj-RIB-Out | Yes, in the `bgp-adj-rib-in` and `bgp-rib` plugins |
| Graceful Restart (RFC 4724) | Yes, in the `bgp-gr` plugin |
| BMP | Yes, in the `bgp-bmp` plugin |
| Creating and deleting a peer through the API | Yes |
| Configuration file | Yes |

<!-- source: cmd/ze/hub/main_reload.go -- handleSIGHUPReload -->
<!-- source: internal/component/bgp/plugins/cmd/peer/create.go -- handleBgpPeerCreate -->

---

## 7. Configuration Parsing Comparison

### 7.1 Neighbor Configuration

| Feature | ZeBGP | ExaBGP |
|---------|-------|--------|
| **Hold Time Default** | 90 seconds | Not specified |
| **Hold Time Validation** | 0, or 3 to 65535 | 0 or >= 3 (RFC) |
| **Local Address** | An address or `auto` | Supports 'auto' |
| **TTL Config** | `ttl` with `max` (GTSM), `set` and `min` | ttl-security + incoming/outgoing |
| **Manual EOR** | `manual-eor` | Supported |

### 7.2 Capability Configuration

| Feature | ZeBGP | ExaBGP |
|---------|-------|--------|
| **ASN4 Default** | true | true |
| **Route-Refresh Default** | Not advertised until configured | true |
| **Extended-Message** | Not advertised until configured | Leaf, default=true |
| **Add-Path Type** | Flex (flag/value/block) | Enumeration |

<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- receive-hold-time, manual-eor, route-refresh, extended-message -->

---

## The gaps this report listed in 2025

The report listed ten differences to fix and an action list for them. None is
open in Ze today:

| Listed as missing | In Ze today |
|-------------------|-------------|
| Shutdown Communication (RFC 8203, RFC 9003) | Read, checked and sent |
| Length check for each message type | OPEN 29, UPDATE 23, NOTIFICATION 21 at least, KEEPALIVE exactly 19 |
| Extended Message size | Applied on negotiation |
| Extended optional parameters (RFC 9072) | Read and written |
| Enhanced Route Refresh (RFC 7313) | Advertised with Route Refresh |
| EVPN route types 1 and 4 | Decoded, each with its own type |
| IPv6 Extended Communities (RFC 5701) | Read and written |
| Splitting of MP_REACH_NLRI and MP_UNREACH_NLRI | Split to the message size |
| Check of the family against the negotiation | Checked |
| Sharing of equal attributes in memory | Stored once in shared pools |

<!-- source: internal/component/bgp/message/header.go -- ValidateLength -->
<!-- source: internal/component/bgp/plugins/nlri/evpn/types.go -- parseEVPNType1, parseEVPNType4 -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- route-refresh -->

---

## File Locations

### ZeBGP
- Messages: `internal/component/bgp/message/`
- Capabilities: `internal/core/bgp/capability/`
- Attributes: `internal/core/bgp/attribute/`
- NLRI: `internal/core/bgp/nlri/`
- FSM: `internal/component/bgp/fsm/`
- Reactor: `internal/component/bgp/reactor/`
- Config: `internal/component/config/`

### ExaBGP
- Messages: `src/exabgp/bgp/message/`
- Capabilities: `src/exabgp/bgp/message/open/capability/`
- Attributes: `src/exabgp/bgp/message/update/attribute/`
- NLRI: `src/exabgp/bgp/message/update/nlri/`
- FSM: `src/exabgp/bgp/fsm.py`
- Reactor: `src/exabgp/reactor/`
- Config: `src/exabgp/configuration/`
