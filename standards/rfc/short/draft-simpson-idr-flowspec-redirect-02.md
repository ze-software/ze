# draft-simpson-idr-flowspec-redirect-02 - BGP Flow-Spec Extended Community for Traffic Redirect to IP Next Hop

## Meta

| Field | Value |
|-------|-------|
| Draft | draft-simpson-idr-flowspec-redirect-02 |
| Title | BGP Flow-Spec Extended Community for Traffic Redirect to IP Next Hop |
| Status | Internet Draft (Intended Standards Track, expired 2013-05-26) |
| Date | November 2012 |
| Obsoletes / Updates | None |
| Obsoleted By | None |
| Authors | James Uttaro (AT&T), Matthieu Texier (Arbor Networks), David Smith (Cisco Systems), Pradosh Mohapatra (Cisco Systems), Wim Henderickx (Alcatel-Lucent), Adam Simpson (Alcatel-Lucent) |
| Enrolment | enrolled |
| Enrolment reason | Section 3 defines the 0x0800 Flow-spec redirect/mirror to IP next-hop extended community, its default EBGP next-hop-origin validation check, and the per-EBGP-session disable switch. Ze implements 0x0800 encoding and detection (`FlowSpecActionKeyword`, `FlowSpecRedirectsToNextHop` in `internal/core/bgp/attribute/flowspec_action.go`), opt-in MP_REACH_NLRI next-hop carriage (`session { flowspec-redirect-next-hop true; }`), the default EBGP origin-AS check (`flowSpecRedirectRefused` in `internal/component/bgp/plugins/rib/rib_flowspec_redirect.go`) with action stripping and next-hop zeroing on refusal, and the per-session disable switch (`parseFlowSpecRedirectConfig`, `flowspec-redirect-check` in `internal/component/bgp/plugins/rib/yang/ze-rib.yang`). Dataplane packet redirection and mirroring (3-1) is not implemented in `flowspec-firewall` and is recorded as a `{gap}`. |
| Implementation | ze |
| Implementation reason | Ze's own Go implements BGP signaling, forwarding, EBGP redirect-to-IP validation, and per-session disable; dataplane packet redirection/mirroring is recorded as a `{gap}` on `DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-1`. |
| Support | drafts |
| Support area | BGP FlowSpec redirect/mirror to IP next-hop (0x0800) |
| Use cases | - |
| Optional use cases | - |

**Purpose:** Defines the BGP extended community `0x0800` ("Flow spec redirect/mirror to IP next-hop") for FlowSpec routes, redirecting (`C=0`) or mirroring (`C=1`) matching traffic toward the IPv4 or IPv6 address carried in the associated `MP_REACH_NLRI` Next Hop field, together with its default EBGP origin-AS validation check and per-session disable switch.

**Scope:** BGP FlowSpec routes (`ipv4/flow`, `ipv6/flow`, `ipv4/flow-vpn`, `ipv6/flow-vpn`; SAFI 133 and SAFI 134) carrying extended community type `0x0800`.

## Wire Formats

### Flow-spec Redirect/Mirror to IP Next-hop Extended Community Format

Type code: `0x0800` (Extended, Transitive — high-order type octet `0x08`, sub-type `0x00`).

```
    0                   1                   2                   3
    0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
   +-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
   |     0x08      |     0x00      |     Reserved                  |
   +-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+     (Set to zero and          |
   |                                     ignored on receipt)     |C|
   +-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+

        Flow-spec Redirect/Mirror to IP Next-hop Extended Community

                                 Figure 1
```

| Field | Offset | Size | Type | Constraints |
|-------|--------|------|------|-------------|
| Type High | 0 | 1 | uint8 | `0x08` (transitive extended) |
| Type Low (Sub-Type) | 1 | 1 | uint8 | `0x00` |
| Reserved | 2 | 47 bits | bits | Set to 0 on originate, ignored on receipt |
| C (Copy bit) | bit 63 (LSB of byte 7) | 1 bit | bit | `0` = redirect original packets, `1` = copy/mirror packets while forwarding originals normally |

Length calculation: fixed 8 octets (one BGP Extended Community).

## Encoding Rules

- The extended community carries type `0x0800` followed by 6 octets whose least-significant bit is `C` (`0` for redirect, `1` for copy/mirror).
- All 47 bits other than `C` in the 6-octet value field should be set to 0 by the originating speaker and ignored on receipt.
- The redirection target IPv4 or IPv6 address is carried in the `Network Address of Next-Hop` field of the associated `MP_REACH_NLRI` attribute.
- In Ze, carrying a non-zero `MP_REACH_NLRI` next hop for `0x0800` FlowSpec routes is gated behind the per-session opt-in `session { flowspec-redirect-next-hop true; }` (`standards/rfc/short/rfc8955.md`, owner decision 2026-11-23), preserving RFC 8955 Section 4's zero-length default for peers that do not opt in.

## Decoding Rules

- Identify the action by type/sub-type `0x0800` regardless of the 47 reserved bits.
- Read the LSB of octet 7 (`C` bit) to distinguish redirect (`0`) from copy/mirror (`1`).
- Read the redirection target from the `MP_REACH_NLRI` next-hop field (4 octets for IPv4, 16 octets for IPv6).
- If the FlowSpec route also carries a redirect-to-VRF extended community (`0x8008`, or `0x8108`/`0x8208` per RFC 8955 Section 7.4), ignore the `0x0800` redirect-to-IP extended community.
- If the `MP_REACH_NLRI` next-hop field has length 0 or does not carry a valid IPv4 or IPv6 address, ignore the `0x0800` redirect-to-IP extended community.

## Validation

| Check | Valid | Invalid Action |
|-------|-------|----------------|
| Coexistence with redirect-to-VRF (`0x8008`) | Absent | Ignore redirect-to-IP (`0x0800`) |
| `MP_REACH_NLRI` next-hop presence | Valid IPv4 (4 octets) or IPv6 (16 octets) address | Ignore redirect-to-IP (`0x0800`) |
| RFC 5575 / RFC 8955 FlowSpec validation | Peer advertised best matching unicast route | Do not accept FlowSpec route |
| EBGP redirect next-hop origin-AS check (default enabled) | Longest prefix match for next hop `X` has last AS in `AS_PATH`/`AS4_PATH` equal to EBGP peer AS | Discard `0x0800` extended community and do not propagate it further (rule itself remains eligible) |
| Per-EBGP-session disable switch | `flowspec-redirect-check { enabled false; }` on peer/group | Skip the EBGP redirect next-hop origin-AS check for that session |

## MUST Requirements

- **Dataplane (forwarding):** Matching IPv4 or IPv6 packets MUST be redirected (`C=0`) or mirrored (`C=1`) to next-hop `B` found by longest-prefix-match FIB lookup of the `MP_REACH_NLRI` next-hop address (§3) — currently a `{gap}` in Ze (`flowspec-firewall` does not lower `0x0800` into dataplane redirect/mirror rules).
- **Validation (EBGP default check):** Speakers supporting `0x0800` MUST by default enforce the EBGP origin-AS check on received FlowSpec routes, discarding and not propagating `0x0800` when the last AS of the longest prefix match for `X` does not match the EBGP peer AS (§3).
- **Configuration (per-session disable):** It MUST be possible to disable this additional EBGP validation check on a per-EBGP session basis (§3).

## SHOULD/MAY

- [SHOULD] When advertising a `0x0800` FlowSpec route to an EBGP peer, reset the `MP_REACH_NLRI` next-hop address to an address of the advertising router by default (§3).
- [MAY] Configure the advertising router to keep the `MP_REACH_NLRI` next-hop unchanged toward an EBGP peer when the destination AS has a valid route to it (§3).
- [SHOULD] Apply the RFC 5575 / revised validation check by default to received FlowSpec routes carrying `0x0800` (§3).
- [SHOULD NOT] Accept a FlowSpec route with a destination prefix subcomponent from an EBGP peer unless that peer also advertised the best path for the matching unicast route (§3).

## Constants

| Name | Value | Usage |
|------|-------|-------|
| Flow-spec Redirect/Mirror to IP Next-hop | `0x0800` | Transitive extended community type/sub-type |
| Redirect action (`C=0`) | `08 00 00 00 00 00 00 00` | Redirect matching packets to `MP_REACH_NLRI` next hop |
| Copy/Mirror action (`C=1`) | `08 00 00 00 00 00 00 01` | Mirror copies of matching packets to `MP_REACH_NLRI` next hop |
| Conflicting Redirect-to-VRF | `0x8008` | Voids `0x0800` when present on the same route |

## Pitfalls

- **Edge cases:** "Last AS" in the EBGP check means the origin AS (rightmost ASN in `AS_SEQUENCE`); an `AS_SET` origin, empty `AS_PATH`, or missing covering route has no matching origin AS and refuses the redirect action.
- **Interop:** Conflicts with RFC 8955 Section 4's zero-length `MP_REACH_NLRI` next-hop rule for FlowSpec; Ze requires explicit `session { flowspec-redirect-next-hop true; }` opt-in before emitting a non-zero FlowSpec next hop.
- **Security:** Without the EBGP origin-AS check, an external peer could redirect traffic from many receivers toward an arbitrary third-party IP next hop, amplifying DDoS traffic (§4).

## Compliance Checklist

- [ ] [DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-1] [MUST] More specifically: if an IPv4 [or IPv6] packet with destination address D that is normally forwarded to a next-hop A matches a filter entry of the type described above it MUST instead be redirected (C=0) or mirrored (C=1) to next-hop B, where B is found by FIB lookup of the IPv4 [or IPv6] address contained in the MP_REACH_NLRI next-hop field (i.e. a longest-prefix-match lookup). (§3) {gap: Ze installs no dataplane packet redirection or mirroring rule for the 0x0800 redirect-to-IP extended community; internal/plugins/flowspec-firewall/translate.go::parseExtendedCommunities lowers only rate-limit, traffic-action, mark, and discard into firewall actions and does not translate 0x0800 into FIB-resolved redirect or mirror forwarding}
- [ ] [DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-2] [MUST] BGP speakers that support the redirect-to-IP extended community MUST also, by default, enforce the following check when receiving a flow-spec route from an EBGP peer: . If the flow-spec route has an IP next-hop X and includes a redirect-to-IP extended community, then the BGP speaker SHOULD discard the redirect-to-ip extended community (and not propagate it further with the flow-spec route) if the last AS in the AS_PATH or AS4_PATH attribute of the longest prefix match for X does not match the AS of the EBGP peer. (§3)
- [ ] [DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-3] [MUST] It MUST be possible to disable this additional validation check on a per-EBGP session basis. (§3)
- [ ] [DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-4] [SHOULD] When a flow-spec route with this community is advertised to an EBGP peer the next-hop address in the MP_REACH_NLRI SHOULD be reset to an address of the advertising router by default, per normal BGP procedures. (§3)
- [ ] [DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-5] [SHOULD] The validation check described in [RFC 5575] and revised in [VALIDATE] SHOULD be applied by default to received flow-spec routes with the redirect-to-IP extended community, as it is to all types of flow-spec routes. (§3)
- [ ] [DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-6] [SHOULD NOT] This means that a flow-spec route with a destination prefix subcomponent SHOULD NOT be accepted from an EBGP peer unless that peer also advertised the best path for the matching unicast route. (§3)
- [ ] [DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-7] [MAY] Alternatively, the advertising router MAY be configured to keep the next-hop unchanged, if it is known that the destination AS has a valid route to the next-hop address. (§3)

## References

| Tag | Document |
|-----|----------|
| [RFC2119] | RFC 2119, Key words for use in RFCs to Indicate Requirement Levels |
| [RFC5575] | RFC 5575, Dissemination of Flow Specification Rules |
| [IPV6-FLOW] | draft-ietf-idr-flow-spec-v6-00, Dissemination of Flow Specification Rules for IPv6 |
| [VALIDATE] | draft-ietf-idr-bgp-flowspec-oid-00, Revised Validation Procedure for BGP Flow Specifications |
