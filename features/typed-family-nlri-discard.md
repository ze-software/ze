# Typed-family NLRI discard (RFC 7606 Section 5.4)

## Meta

| Field | Value |
|-------|-------|
| Name | Typed-family NLRI discard (RFC 7606 Section 5.4) |
| Kind | protocol |
| Subsystem | bgp |
| Scope | partial |
| Scope gaps | draft-ietf-bess-mup-safi remaining MUST gaps (25 rows in standards/rfc/short/draft-ietf-bess-mup-safi.md, including Section 3.1.3.1/3.1.4.1/3.1.5 TLV validation rules) |
| Level | experimental |
| Components | internal/component/bgp/plugins/nlri |
| Real-path tests | test/plugin/rfc7606-54-discard-unrecognized-nlri.ci, test/plugin/rfc7606-54-discard-unrecognized-mup-nlri.ci, test/plugin/rfc7606-54-bgpls-override-propagates.ci, test/plugin/mup-t1st-malformed-treat-as-withdraw.ci, test/plugin/mup-dsd-without-prefix-sid-withdraw.ci, test/plugin/mup-dsd-ebgp-prefix-sid-discarded-withdraw.ci, test/plugin/mup-dsd-nexthop-locator-mismatch-withdraw.ci, test/plugin/mup-dsd-locator-unresolved-kept.ci, test/plugin/mup-isd-without-prefix-sid-withdraw.ci, test/plugin/mup-isd-originator-mismatch-withdraw.ci |
| Interop | bgp/bgp-rfc7606-typed-nlri-discard, bgp/bgp-mup-malformed-t1st-withdraw-gobgp, bgp/bgp-mup-dsd-gobgp |
| RFCs | rfc7606, draft-ietf-bess-mup-safi |
| Docs | docs/features/bgp-protocol.md |
| Stub evidence | bgp/bgp-rfc7606-typed-nlri-discard |
| Doc review | 2026-12-31: the section "Unrecognized NLRI types in a typed family" of `docs/features/bgp-protocol.md` and the MUP functions named here did not change since 2026-12-28, and the MUP summary still holds 25 gaps; the other sections are outside this subject. |
| Defect review | 2026-10-07: no plan/immediate spec or journal row found naming these NLRI plugins |
| Extra criteria | supported: MCAST-VPN unrecognized route type discarded through the daemon = test/plugin/rfc7606-54-discard-unrecognized-mcast-vpn-nlri.ci |

## Description

Answered per family by the plugin that owns it, because Section 5.4 leaves the ruling to the family's own document. EVPN, MCAST-VPN and MUP discard an unrecognized route type. BGP-LS does not: an unrecognized NLRI type is its common case, and RFC 9552 Section 5.2 requires those to be preserved and propagated rather than treated as an error, so only that NLRI is reported unparsed and decoding continues. MUP also answers a third verdict: a malformed route of a type it implements, such as a Type 1 Session Transformed route whose mandatory fields overrun its declared Length, is treated as withdrawn (draft-ietf-bess-mup-safi Section 3.1.3.1), so an earlier generation of that route is withdrawn and the withdrawal relayed, while one Ze cannot key is discarded. Both Direct Segment Discovery (Section 3.3.6) and Interwork Segment Discovery (Section 3.3.3) routes are checked through an UPDATE-level check registered beside MUP's recognizer: either route type announced with no Prefix-SID attribute (including when RFC 8669 Section 4 discards Prefix-SID on an EBGP peer without `accept-srv6-prefix-sid true`) is treated as withdrawn, and a DSD `MP_REACH_NLRI` next hop (Section 3.3.6) or an ISD NLRI Address field (Section 3.3.3, ignoring the `MP_REACH_NLRI` next hop) that disagrees with the IS-IS SRv6 locator originator is treated as withdrawn with `doctor-bgp-mup-locator-mismatch`, while an unresolved locator keeps the route unverified and warns with `doctor-bgp-mup-locator-unresolved`. <!-- source: internal/component/bgp/plugins/nlri/mup/rfc7606.go -- recognizerFor --> <!-- source: internal/component/bgp/plugins/nlri/mup/rfc7606.go -- updateCheckFor, checkSegmentDiscovery, checkDSDOriginator, checkISDOriginator --> <!-- source: internal/core/bgp/nlri/nlritype/nlritype.go -- Retain --> <!-- source: internal/component/bgp/plugins/nlri/mup/rfc7606.go -- typed-NLRI ruling --> <!-- source: internal/component/bgp/plugins/nlri/ls/plugin.go -- RFC 9552 Section 5.2 preservation -->
