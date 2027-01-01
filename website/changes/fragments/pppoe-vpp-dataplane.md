---
spec: pppoe-vpp-dataplane
topic: PPPoE
feature: pppoe-access
pages: docs/guide/pppoe.md, docs/guide/vpp.md, docs/research/vpp-deployment-reference.md, docs/guide/command-reference.md, docs/guide/monitoring.md, docs/guide/health-checks.md
compare: none: checked docs/comparison.md and website/compare/nos.md, website/compare/nos/architecture.md, website/compare/nos/interfaces.md, website/compare/nos/routing.md, website/compare/nos/security.md, website/compare/nos/services.md, website/compare/bgp.md, website/compare/bgp/core.md, website/compare/bgp/policy.md, website/compare/bgp/security.md; none needed updating for VPP PPPoE session forwarding
checked: docs/features/exabgp-compatibility.md, docs/features/interoperability-testing.md, docs/guide/add-path.md, docs/guide/anomaly.md, docs/guide/as112.md, docs/guide/authentication.md, docs/guide/bfd.md, docs/guide/bgp-peering.md, docs/guide/bgp-policy.md, docs/guide/ddos-mitigation.md, docs/guide/dns-resolver.md, docs/guide/ipsec.md, docs/guide/looking-glass.md, docs/guide/mrt-analysis.md, docs/guide/network-instances.md, docs/guide/operations.md, docs/guide/policy-routing.md, docs/guide/production-diagnostics.md, docs/guide/route-policy.md, docs/guide/rpki.md, docs/guide/rsvp-te.md, docs/guide/self-update.md, docs/guide/source-access-lists.md, docs/plugin-development/schema.md, website/compare/bgp.md, website/compare/bgp/core.md, website/compare/bgp/policy.md, website/compare/bgp/security.md, website/compare/nos.md, website/compare/nos/architecture.md, website/compare/nos/interfaces.md, website/compare/nos/routing.md, website/compare/nos/security.md, website/compare/nos/services.md, website/labs/bgp-interop/index.html, website/labs/ipsec-interop/index.html, website/labs/l2tp-interop/index.html, website/labs/pppoe-interop/index.html, website/labs/vlan-qos/index.html, website/labs/vpp-dataplane/index.html, website/quality/functional-ci.md, website/quality/quality.md, website/quality/verify-debugging.md, website/use-cases/as112/index.md, website/use-cases/exabgp-migration/index.md, website/use-cases/fttp-cpe/index.md, website/use-cases/route-server/index.md, website/use-cases/site-to-site-vpn/index.md, website/use-cases/transit-edge-rpki/index.md
---

## Before

PPPoE access interfaces could only forward subscriber traffic through the Linux kernel `pppoe` driver. Configuring `pppoe` under `interface backend vpp` was refused at validation and commit time because Ze carried no VPP PPPoE session provider, and subscriber rate configuration only offered the kernel `l2tp shaper` block.

## After

Ze now terminates PPPoE subscriber sessions on the VPP data plane whenever `interface backend vpp` is configured, using the same `pppoe` interface configuration syntax with no backend-specific PPPoE leaf:

- **VPP PPPoE data plane and LCP control path:** Discovery (PADI/PADO/PADR/PADS/PADT) and PPP/LCP/NCP control frames cross a per-access VPP `linux-cp` tap pair in the configured network-instance namespace, while subscriber IPv4 packets stay inside VPP from the access interface through `pppoe_plugin.so` (`pppoe_session_add_del_v2`) and `fib-vpp` subscriber routes.
- **Session lifecycle, recovery, and diagnostics:** PADS is sent only after VPP confirms session creation, teardown deletes the VPP session before sending PADT, `vpp/disconnected` drains VPP sessions without PADT while releasing pool leases, same-process reconnect reconciles orphaned control mappings and PADR creations, and `ze doctor` / `show warnings` report `doctor-vpp-pppoe-plugin`, `doctor-vpp-pppoe-policer-plugin`, `doctor-pppoe-backend-lost`, `doctor-pppoe-vpp-reconcile`, and `doctor-pppoe-vpp-socket-cleanup`.
- **Per-session VPP policing, CoA rate updates, and CLI controls:** `policy shaper <name>` (supporting `mode policer` on VPP while refusing `tbf` and `htb` at commit time) and RADIUS attributes (`Filter-Id` `"shaper:<name>"` or `"rate:..."`, `Mikrotik-Rate-Limit`, and `WISPr-Bandwidth-Max-Down` / `WISPr-Bandwidth-Max-Up`) drive per-session VPP policers with CoA live rate changes and `clear pppoe session` by `id`, `user`, or `address`.
- **Idle timeout and accounting counters:** VPP PPPoE sessions expose byte and packet counters through the session data plane for PPP idle detection and RADIUS Interim/Stop accounting.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
