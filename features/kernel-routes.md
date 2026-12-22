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
| Docs | docs/architecture/core-design.md |
| Doc review | 2026-11-29: The Kernel Route Redistribution section matches `handleRouteEvent` on excluding kernel, redirect and Ze protocol IDs, including the IPsec source guard. Eligible adds and removals go through the redistribution event bus. |
| Defect review | 2026-10-07: no immediate spec or journal row names internal/plugins/kernel; test/parse/redistribute-kernel.ci proves config parsing only |
| Extra criteria | supported: a network-namespace test proving the protocol filter and the withdraw on shutdown = none yet |

## Description

Redistribute externally-installed kernel routes into BGP via `redistribute { destination bgp { import kernel } }`. Consumes parsed route events from a shared netlink route watcher (`internal/core/routewatch/`). Only routes of the main table (254) are imported: a route another program puts in any other table is ignored. Routes Ze installs itself are filtered out (the protocols `rtproto.IsZe` names: IPsec source guard 248, GTSM 249, fib-kernel 250, static 251, policy-route 252), as are RTPROT_KERNEL (2) and RTPROT_REDIRECT (1). A main-table route of every other protocol is emitted as a RouteChangeBatch, for example DHCP (16), PPP/manual (BOOT=3) and admin static (STATIC=4) routes. Keeps the next hop and metric last announced for each prefix; announces the current routes again when a destination or a BGP peer comes up late, and withdraws all on shutdown. IPv4 and IPv6. Shares a single netlink subscription with fib-kernel (route re-assertion). <!-- source: internal/plugins/kernel/kernel.go -- routeObserver.handleRouteEvent, reemitAll, withdrawAll --> <!-- source: internal/core/rtproto/rtproto.go -- IsZe --> <!-- source: internal/plugins/kernel/events/events.go -- redistevents producer --> <!-- source: internal/core/routewatch/routewatch.go -- shared netlink subscription -->
