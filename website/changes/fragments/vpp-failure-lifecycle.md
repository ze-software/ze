---
spec: vpp-failure-lifecycle
topic: VPP
feature: vpp-failure-lifecycle
pages: docs/architecture/testing/interop.md, docs/features/interfaces.md, docs/features/srv6.md, docs/guide/bfd.md, docs/guide/docker.md, docs/guide/monitoring.md, docs/guide/traffic-control.md, docs/guide/vpp.md, docs/guide/vrrp.md, docs/research/vpp-deployment-reference.md
compare: none: checked docs/comparison.md, website/compare/nos/platform.md, and website/compare/nos/routing.md; no comparison row describes VPP process supervision or crash recovery
checked: docs/features/bgp-protocol.md, docs/features/configuration.md, docs/features/interoperability-testing.md, docs/guide/add-path.md, docs/guide/anomaly.md, docs/guide/as112.md, docs/guide/authentication.md, docs/guide/bgp-peering.md, docs/guide/bgp-policy.md, docs/guide/command-reference.md, docs/guide/configuration.md, docs/guide/ddos-mitigation.md, docs/guide/dns-resolver.md, docs/guide/firewall.md, docs/guide/ipsec.md, docs/guide/isis.md, docs/guide/l2tp.md, docs/guide/looking-glass.md, docs/guide/mpls.md, docs/guide/mrt-analysis.md, docs/guide/network-instances.md, docs/guide/operations.md, docs/guide/ospf.md, docs/guide/plugins.md, docs/guide/policy-routing.md, docs/guide/pppoe.md, docs/guide/quickstart.md, docs/guide/route-policy.md, docs/guide/route-reflection.md, docs/guide/rsvp-te.md, docs/guide/source-access-lists.md, docs/guide/static-routes.md, docs/guide/ze-install.md, docs/plugin-development/schema.md, website/compare/nos/platform.md, website/compare/nos/routing.md, website/labs/vpp-dataplane/index.html
---

## Before

When Ze lost its VPP binary API connection, a single failed probe terminated VPP immediately in child mode, while `vpp { external true; }` left external VPP processes unsupervised without process-identity verification, bounded recovery limits, crash-loop protection, or dataplane withdrawal. After a VPP restart, IGP and LDP sockets could remain bound to replaced TAP ifindexes, BFD did not issue RFC 5880 Forwarding Plane Reset notifications, and `show vpp` exposed `external` rather than the active supervision method.

## After

Ze supervises every VPP instance itself, automatically choosing systemd unit supervision (`ze-vpp@<release>.service`) when systemd is active or direct child execution (`exec`) on appliances and containers, and refusing the deleted `vpp.external` leaf with guidance to remove it. `show vpp` now reports `start-method` (`systemd` or `exec`), `/run/ze-vpp/start-record` matches the API peer's `SO_PEERPIDFD` identity and bundle manifest digest without reading `/proc/<pid>/exe`, and `ze doctor` flags foreign or outside-unit processes, missing capabilities, unit misconfigurations, active recovery, and absent ports (`doctor-vpp-not-ours`, `doctor-vpp-outside-unit`, `doctor-vpp-start-method`, `doctor-vpp-recovery`, `doctor-vpp-port-absent`).

During an outage, `vpp.recovery` (`alive-time`, `verify-time`, `deadline`, `long-read-time`, and `crash-loop`) distinguishes transient slowness from genuine failure: Ze adopts a surviving VPP process via `vpp/adopted` without disrupting forwarding or running a blocking route dump, restarts a failed VPP via `vpp/reconnected` while rebinding IGP/LDP sockets and triggering BFD `Forwarding Plane Reset` (`LocalDiag = 4`), and withdraws VPP-backed interfaces (`vpp/withdrawn`) only after exceeding the recovery deadline or crash-loop limit until VPP returns (`vpp/recovered`).

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
