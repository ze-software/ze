# RFC 1997 well-known community suppression

## Meta

| Field | Value |
|-------|-------|
| Name | RFC 1997 well-known community suppression |
| Kind | protocol |
| Subsystem | bgp |
| Scope | complete |
| Level | experimental |
| Components | internal/component/bgp/reactor |
| Real-path tests | test/plugin/wellknown-no-export-egress.ci, test/plugin/wellknown-no-advertise-egress.ci, test/plugin/wellknown-no-export-withdraw-egress.ci |
| Interop | bgp/bgp-wellknown-noexport-frr |
| RFCs | rfc1997 |
| Docs | docs/guide/bgp-policy.md |
| Doc review | 2026-12-28: judged this declaration and the "Well-known communities (RFC 1997)" section of `docs/guide/bgp-policy.md` against `ScanWellKnown`, `AllowsEgressTo`, `wellKnownAllowsEgressInInstance`, the three callers of `scanWellKnownEgress` (forward_rs.go, reactor_api_forward.go, stale_readvertise_chain.go), the ingress steps of reactor_notify.go and `adjOutWrite.allow`. Corrected in both: the scan reads the route after the import chain, not as it arrived, and the writer drops the withdrawal toward a peer that was never sent the route. The last sentence of this declaration, on FRR and BIRD, is removed because it cited no source. Not judged: the sentence of that section on the order of checks in FRR and BIRD, and every other section of the guide. Those sections changed since 2026-11-28 (policy statements, IRR, stale readvertisement, ingress community rules, communities on egress, refresh) and are outside this subject |
| Defect review | 2026-10-07: no plan/immediate spec or journal row found naming the well-known community gate |

## Description

NO_EXPORT, NO_ADVERTISE and NO_EXPORT_SUBCONFED are honored on egress automatically, for every route received from a peer: on both forward rails, and when Ze sends a long-lived stale route again. There is no configuration and no switch. The scan reads the route as the import chain left it, before the export chain runs. An export policy that strips NO_EXPORT therefore does not permit the advertisement, but an import policy that strips it does. For a destination that the gate refuses, the announcement becomes a withdrawal, so a route already advertised is taken back. A destination that was never sent the route is sent nothing. <!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- scanWellKnownEgress over the source payload --> <!-- source: internal/component/bgp/reactor/stale_readvertise_chain.go -- scanWellKnownEgress on the stale rail --> <!-- source: internal/component/bgp/reactor/session_ownership.go -- adjOutWrite.allow -->
