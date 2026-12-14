---
spec: service-source-access-lists
topic: Security
---

## Before

Only the LAN DNS resolver and AS112 accepted a per-service `allow-from` list, each using its own private parser that silently masked host bits and offered no `deny-from` or named address groups. Restricting SSH, web, REST, gRPC, gNMI, MCP, looking glass, Prometheus, plugin hub, BMP, image server, GeoDNS, L2TP, TFTP, RADIUS CoA, or WireGuard by client source address required hand-authored firewall tables per host.

## After

All 18 client-facing services now share the `policy:source-access` YANG grouping (`allow-from` and `deny-from`), accepting bare hosts, canonical CIDR prefixes, `@name` references to `policy address-group`, and lone `none`. The 17 services whose sockets Ze binds enforce source checks in process on every accepted TCP connection or received UDP datagram using one zero-allocation prefix-trie lookup (longest-prefix wins, deny wins ties), preserve each protocol's native refusal (`RCODE REFUSED`, HTTP 403 on DoH, TFTP ERROR 2, silent CoA/L2TP/AS112 discard, pre-TLS/pre-banner TCP close), swap policies atomically on reload without rebinding or dropping established connections, and export per-service `ze_<service>_source_refused_total{reason}` Prometheus counters. Plain commits over SSH, web, REST, gRPC, gNMI, or MCP that would lock out the committing session's own address are refused with a fix to allow the address or use `commit confirmed`. WireGuard gains the same two lists via the `firewall-wireguard` plugin, lowering them into the reserved firewall table `ze_wireguard_source_access` with `doctor-wireguard-access-missing` readiness verification and boot-time data-plane enforcement.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
