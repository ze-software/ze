# IXP Route Server Dynamic Peers

## Meta

| Field | Value |
|-------|-------|
| Name | IXP Route Server Dynamic Peers |
| Kind | protocol |
| Subsystem | bgp |
| Scope | partial |
| Scope gaps | Dynamic-peer journal rows of 2026-08-12 and 2026-08-13 remain open |
| Level | experimental |
| Components | internal/component/bgp/plugins/rs, internal/component/bgp/reactor |
| Real-path tests | test/plugin/dynamic-peer-applies-group-filters.ci, test/plugin/dynamic-peer-negotiates-configured-families.ci, test/plugin/dynamic-peer-gets-group-role-capability.ci |
| RFCs | rfc7947 |
| Docs | docs/guide/route-reflection.md |
| Doc review | 2026-12-28: judged this declaration and the changes to `docs/guide/route-reflection.md` since 2026-11-28 that concern the route server or dynamic peers. Code read: `buildDynamicPeerSettings`, `retainDeniedIngress`, `enqueueFilteredIngress`, `routeEligible`, `ShouldForwardTo`, the registration and bus declarations of `bgp-rs`, `Policy.AcceptsAtEnd`, `BGPPeersInRanges`, `sendDepartureTo`, `LLGREgressFilter`, `validateDisseminationProcess`, and the start of the two readvertisement passes of reactor_readvertise.go. No wrong statement found in the guide. The community sentence of this declaration is rewritten, because it was not a full sentence. Read but not judged against code: the doctor check `bgp-route-server-attach` and its fixes (only the names were confirmed), the end of the readvertisement passes (page relay, enhanced-refresh brackets), and the unchanged text on elections, workers, congestion and VPN departures. The `bgp-rr` changes are outside this subject and were not judged |
| Defect review | 2026-11-23: RFC 7947 Section 2.1 pre-policy Adj-RIB-In retention implemented (`spec-rfc7947-adj-rib-in-accepts-filtered-updates`); dynamic-peer journal rows of 2026-08-12 and 2026-08-13 remain open |
| Extra criteria | supported: dynamic route-server peers against a third-party client = bgp/bgp-route-server-dynamic-frr |

## Description

Route server (`bgp-rs`) supports dynamic peers for IXP deployments. Peers connect dynamically and inherit the settings of a peer group template, `rs-client true` included. Control communities on a route choose the clients that receive it. <!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- buildDynamicPeerSettings --> <!-- source: internal/component/bgp/wireu/community.go -- CommunityPolicy.ShouldForwardTo --> Route-server client peers (`rs-client true`) retain ingress-denied UPDATEs in `bgp-adj-rib-in` marked import-filtered on the `update-filtered` rail while omitting them from Loc-RIB, forwarding, and replay (RFC 7947 Section 2.1). <!-- source: internal/component/bgp/reactor/reactor_notify.go -- retainDeniedIngress, enqueueFilteredIngress -->
