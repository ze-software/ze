---
spec: vrf-4-protocols-and-services
topic: Interfaces
feature: network-instance
pages: docs/features/dns-resolver.md, docs/features/interfaces.md, docs/guide/bmp.md, docs/guide/configuration.md, docs/guide/dns-resolver.md, docs/guide/health-checks.md, docs/guide/irr-filtering.md, docs/guide/logging.md, docs/guide/network-instances.md, docs/guide/radius.md, docs/guide/rpki.md, docs/guide/tacacs.md
compare: website/compare/nos.md, website/compare/nos/services.md
checked: docs/guide/policy-routing.md, docs/guide/vpp.md, website/compare/bgp/monitoring.md, website/use-cases/appliance-lifecycle/index.md, website/use-cases/fttp-cpe/index.md, website/use-cases/route-server/index.md, website/use-cases/transit-edge-rpki/index.md
---

## Before

Phase 4 children `4a` through `4g` already delivered VRF-scoped static routes, management listeners, BFD sessions, BGP, OSPF, and IS-IS inside named network instances, while Ze's outbound management and protocol clients still sent from the default network instance only. RADIUS and TACACS+ authentication servers, NTP time servers, configured DNS forwarders and system name-servers, IRR filter resolvers, syslog hosts, RPKI cache servers, and BMP monitoring collectors could not reach targets reachable solely through a dedicated management VRF or another named instance, could not follow a re-created VRF device or newly added member interface, and refused link-local syslog zones on interfaces belonging to a named network instance.

## After

Ze's outbound management and protocol clients now support `network-instance` per server, host, forwarder, cache, or collector entry while keeping the default network instance when omitted and failing closed when the named instance's VRF device is absent. RADIUS, TACACS+, NTP, DNS resolvers, system name-servers, IRR filtering, syslog hosts, RPKI caches, and BMP collectors bind their outbound sockets and select configured source addresses strictly inside the named network instance, recover automatically when a VRF device is recreated or an interface address arrives later, buffer early syslog lines in `system { log { buffer } }` until the instance device appears, validate link-local syslog zones against interfaces in the host's own network instance, and report clear `show doctor` findings and fixes when an instance device or source address is unavailable.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
