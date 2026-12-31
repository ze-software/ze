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
| Doc review | 2026-12-31: read the changes to `docs/guide/route-reflection.md` since the previous review; they concern replay, departures and long-lived stale routes, and contradict nothing here. `buildDynamicPeerSettings` still copies the group template. The new text of the guide was not judged against code. |
| Defect review | 2026-11-23: RFC 7947 Section 2.1 pre-policy Adj-RIB-In retention implemented (`spec-rfc7947-adj-rib-in-accepts-filtered-updates`); dynamic-peer journal rows of 2026-08-12 and 2026-08-13 remain open |
| Extra criteria | supported: dynamic route-server peers against a third-party client = bgp/bgp-route-server-dynamic-frr |

## Description

Route server (`bgp-rs`) supports dynamic peers for IXP deployments. Peers connect dynamically and inherit the settings of a peer group template, `rs-client true` included. Control communities on a route choose the clients that receive it. <!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- buildDynamicPeerSettings --> <!-- source: internal/component/bgp/wireu/community.go -- CommunityPolicy.ShouldForwardTo --> Route-server client peers (`rs-client true`) retain ingress-denied UPDATEs in `bgp-adj-rib-in` marked import-filtered on the `update-filtered` rail while omitting them from Loc-RIB, forwarding, and replay (RFC 7947 Section 2.1). <!-- source: internal/component/bgp/reactor/reactor_notify.go -- retainDeniedIngress, enqueueFilteredIngress -->
