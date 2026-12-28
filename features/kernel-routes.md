# Kernel Routes

## Meta

| Field | Value |
|-------|-------|
| Name | Kernel Routes |
| Kind | daemon |
| Subsystem | forwarding |
| Scope | complete |
| Level | experimental |
| Components | internal/plugins/kernel, internal/core/routewatch, internal/core/rtproto |
| Real-path tests | test/plugin/ni-kernel-import.ci |
| Docs | docs/architecture/core-design.md |
| Doc review | 2026-12-28: verified `features/kernel-routes.md`, `docs/guide/redistribution.md`, and `docs/architecture/core-design.md` against multi-table `routewatch.OpenTable` subscriptions (`internal/plugins/kernel/follow.go`), `(TableID, Prefix)`-keyed `routeObserver` (`internal/plugins/kernel/kernel.go`), and `test/plugin/ni-kernel-import.ci`. |
| Defect review | 2026-10-07: no immediate spec or journal row names internal/plugins/kernel; test/parse/redistribute-kernel.ci proves config parsing only |
| Extra criteria | supported: a network-namespace test proving the protocol filter and the withdraw on shutdown = none yet |

## Description

Redistribute externally-installed kernel routes into BGP via `redistribute { destination bgp { import kernel } }`. Follows the main table on a netlink socket of its own (`MainTable` in `internal/core/routewatch/`). Only routes of the configured instance tables are imported: a route another program puts in an unowned table is ignored, and so is an IPv6 route limited to a source prefix. Routes Ze installs itself are filtered out (the protocols `rtproto.IsZe` names: IPsec source guard 248, GTSM 249, fib-kernel 250, static 251, policy-route 252), as are RTPROT_KERNEL (2) and RTPROT_REDIRECT (1). A route of every other protocol in main or a named instance table is emitted as a RouteChangeBatch, for example DHCP (16), PPP/manual (BOOT=3) and admin static (STATIC=4) routes. Learns the routes the kernel already holds whenever it starts. When a prefix has several routes, announces the one with the lowest metric, and withdraws the prefix when the last one goes. Checks the IPv4 routes it holds against the kernel after a link goes down or loses its address, because Linux then drops IPv4 routes without a route event. The checks take a tenth of the time at most, however often links change. Keeps the next hop and metric last announced for each prefix; announces the current routes again when a destination or a BGP peer comes up late, and withdraws all when it stops, on shutdown or when a reload removes it. IPv4 and IPv6. <!-- source: internal/plugins/kernel/kernel.go -- routeObserver.handleRouteEvent, publishPreferred, reemitAll, withdrawAll --> <!-- source: internal/core/rtproto/rtproto.go -- IsZe --> <!-- source: internal/plugins/kernel/events/events.go -- redistevents producer --> <!-- source: internal/plugins/kernel/follow.go -- followTable, reader --> <!-- source: internal/core/routewatch/maintable_linux.go -- MainTable -->
