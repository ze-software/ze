---
spec: outbound-source-address-explicit
topic: Config
feature: outbound-source-address
pages: docs/guide/configuration.md, docs/guide/api.md, docs/guide/bmp.md, docs/guide/command-reference.md, docs/guide/config-archive.md, docs/guide/dns-resolver.md, docs/guide/firewall.md, docs/guide/flow-export.md, docs/guide/l2tp.md, docs/guide/logging.md, docs/guide/migrating-from-vyos.md, docs/guide/operations.md, docs/guide/radius.md, docs/guide/rpki.md, docs/guide/self-update.md, docs/guide/tacacs.md, docs/features/dns-resolver.md, website/use-cases/appliance-lifecycle/index.md, website/use-cases/fleet-management/index.md, website/use-cases/fttp-cpe/index.md, website/use-cases/route-server/index.md, website/use-cases/transit-edge-rpki/index.md
compare: none: searched website/compare/bgp.md, website/compare/nos.md, and docs/comparison.md; none documents outbound source-address selection or dotted config-session paths
---
## Before

Eight outbound services treated `source-address` as optional and let the operating system pick the local IP silently when omitted, while eight more services (router `system name-server`, LAN `service dns-resolver`, NTP, remote syslog and crash logging, non-`file://` config archive, `system update-check`, MCP OAuth, and `policy address-group` URL feeds) offered no source-address setting at all. RADIUS login, L2TP RADIUS, and TACACS+ accepted a single block-level `source-address` shared by all servers, `system name-server` was a bracketed leaf-list, `0.0.0.0` and `::` were accepted as silent aliases for OS selection, BGP `create bgp peer` and the web add-peer dialog invented `auto` when left blank, REST and gRPC config sessions split paths on dots so IP-keyed server entries could not be addressed, and setting a value on a list name reported success without creating an entry.

## After

Every configured outbound server entry requires an explicit `source-address` set to a concrete IP address of the server's family or `auto` to let the operating system choose. RADIUS login (IPv4 only), L2TP RADIUS (IPv4 only), and TACACS+ now carry `source-address` on each `server` entry; `system name-server` is now an ordered list (`name-server <address> { source-address ...; }`); and NTP, LAN DNS forwarding, non-`file://` archives, `system update-check`, MCP OAuth, `policy address-group` URL feeds, and host syslog destinations (`ze.log.source-address` for both `slogutil` and `crashlog`) require it as well. Services that bind their own listeners (`service dns-resolver`, `environment mcp`, and `l2tp auth radius`) also accept `source-address listener` to reuse a single non-wildcard listener binding address, or a mutually exclusive `source-listener <name>` when multiple listeners match. Unspecified addresses (`0.0.0.0`, `::`, `::0`, and `::ffff:0:0`) are refused on outbound sources and on BGP `connection local ip` with `accept false` (staying accepted with `accept true` as wildcard listeners), `create bgp peer` requires `local-address <ip|auto>`, and the web add-peer dialog no longer inserts `auto`. At `ze start`, entries with a missing or unusable source stay in the configuration closed and uncontacted (reported under `doctor-service-not-started`) while healthy servers and local accounts keep working; `ze config validate`, commit, and reload refuse them with the exact `set` command to fix them. RADIUS sends `NAS-IP-Address` for explicit or listener-resolved IPv4 addresses and `NAS-Identifier` alone under `auto`, with one socket per source. `show mtu` picks the first `system name-server` with a usable source and binds it. REST and gRPC config sessions now take path segments as word arrays (and URL path segments on REST `DELETE`), and setting a value on a list name or plain container is refused across all interfaces. `ze exabgp migrate --env` adds `source-address auto;` alongside copied host `log.destination` values. Existing configurations that use block-level RADIUS/TACACS+/L2TP `source-address`, bracketed `system name-server [ ... ]`, dotted REST/gRPC session paths, or `create bgp peer` without `local-address` must be updated.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
