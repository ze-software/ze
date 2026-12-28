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
| Doc review | 2026-12-28: judged the section "Unrecognized NLRI types in a typed family" of `docs/features/bgp-protocol.md` and this declaration against `RecognizeNLRI`, `recognizerFor`, `updateCheckFor`, `checkSegmentDiscovery`, `checkDSDOriginator` and `checkISDOriginator` of the MUP plugin, `nlritype.RetainUpdate`, the MUP, MVPN and EVPN registrations, and the text of RFC 9552. That section did not change since 2026-12-17. Corrected here: the RFC 9552 rule on unknown NLRI types is in Section 5.2, not 5.1, and MUP withdraws every malformed route of an implemented type that it can key, not only one Type 1 case. The 25 MUST gaps are still in the MUP summary. Read but not judged against code: how held generations are kept and sent (session_validation_nlritype_held.go, comments only). The other changes to the page since 2026-12-17 (`show rib bgp`, aggregation, OTC, extended communities, L3VPN, long-lived graceful restart) are outside this subject |
| Defect review | 2026-10-07: no plan/immediate spec or journal row found naming these NLRI plugins |
| Extra criteria | supported: MCAST-VPN unrecognized route type discarded through the daemon = test/plugin/rfc7606-54-discard-unrecognized-mcast-vpn-nlri.ci |

## Description

Answered per family by the plugin that owns it, because Section 5.4 leaves the ruling to the family's own document. EVPN, MCAST-VPN and MUP discard an unrecognized route type. BGP-LS does not: an unrecognized NLRI type is its common case, and RFC 9552 Section 5.2 requires those to be preserved and propagated rather than treated as an error, so only that NLRI is reported unparsed and decoding continues. MUP also answers a third verdict: a malformed route of a type it implements, such as a Type 1 Session Transformed route whose mandatory fields overrun its declared Length, is treated as withdrawn (draft-ietf-bess-mup-safi Section 3.1.3.1), so an earlier generation of that route is withdrawn and the withdrawal relayed, while one Ze cannot key is discarded. Both Direct Segment Discovery (Section 3.3.6) and Interwork Segment Discovery (Section 3.3.3) routes are checked through an UPDATE-level check registered beside MUP's recognizer: either route type announced with no Prefix-SID attribute (including when RFC 8669 Section 4 discards Prefix-SID on an EBGP peer without `accept-srv6-prefix-sid true`) is treated as withdrawn, and a DSD `MP_REACH_NLRI` next hop (Section 3.3.6) or an ISD NLRI Address field (Section 3.3.3, ignoring the `MP_REACH_NLRI` next hop) that disagrees with the IS-IS SRv6 locator originator is treated as withdrawn with `doctor-bgp-mup-locator-mismatch`, while an unresolved locator keeps the route unverified and warns with `doctor-bgp-mup-locator-unresolved`. <!-- source: internal/component/bgp/plugins/nlri/mup/rfc7606.go -- recognizerFor --> <!-- source: internal/component/bgp/plugins/nlri/mup/rfc7606.go -- updateCheckFor, checkSegmentDiscovery, checkDSDOriginator, checkISDOriginator --> <!-- source: internal/core/bgp/nlri/nlritype/nlritype.go -- Retain --> <!-- source: internal/component/bgp/plugins/nlri/mup/rfc7606.go -- typed-NLRI ruling --> <!-- source: internal/component/bgp/plugins/nlri/ls/plugin.go -- RFC 9552 Section 5.2 preservation -->
