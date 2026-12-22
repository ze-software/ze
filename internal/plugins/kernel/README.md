# Kernel Route Observer Plugin (internal/plugins/kernel)

Observes externally-installed kernel routes (such as DHCP, PPP, or manual routes) via `internal/core/routewatch`, taking only the routes of the main table (`networkinstance.DefaultTableID`), filtering out Ze-owned (`rtproto.IsZe`), kernel-direct, and redirect routes and IPv6 routes limited to a source prefix, and emits typed `redistevents.RouteChangeBatch` events on the EventBus for route redistribution. Holds every such route of a prefix and announces the one the kernel prefers (lowest metric), so a prefix is withdrawn only with its last route. Follows the table through a `routewatch.MainTable` (`follow.go`): it reads the routes the kernel holds when it starts, and checks the ones it holds after a link change, because Linux then drops IPv4 routes without a route event, and IPv6 ones too when a sysctl tells it to hide them. Answers a `redistevents.ReplayRequestEvent` with the routes it currently announces, each with the next hop and metric last announced, under the lock that orders its other announcements. Withdraws what it announced before `runKernelPlugin` returns, so nothing outlives a stopped plugin. Answers the runtime doctor check `kernel-route-import` (`doctor.go`) while the routes it holds can be out of date: `doctor-kernel-routewatch-down` when it cannot follow the table, or when the system has none, and `doctor-kernel-routes-unreadable` when a read of a family failed. Without a running importer the answer is an error, never "healthy". Lost events are no finding, because the plugin repairs them itself: it raises the error event `doctor-kernel-route-events-lost`, at most once in ten minutes. Does not install routes into the kernel FIB (`internal/plugins/fib/` owns FIB programming).

## Primary design document (read first)

`docs/architecture/rib/unified-locrib.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and process-boundary contracts |
| `docs/architecture/plugin/plugin-system.md` | Plugin registration, startup stages, and EventBus injection |
| `docs/architecture/plugin/plugin-relationships.md` | Cross-plugin EventBus topics and redistribution relationships |
| `docs/architecture/doctor-and-health-checks.md` | Runtime checks a plugin answers, and event codes |
| `docs/guide/redistribution.md` | Operator configuration and semantics for redistributing `kernel` routes |
| `ai/digests/fib-programming.md` | Distinction between route installation (Loc-RIB/FIB) and redistribution (`redistevents`) |
| `ai/rules/plugins.md` | Pure plugin declarations and process-boundary obligations |

## Packages here

- `.` -- Kernel route observer (`routeObserver`), the routes held for a prefix (`heldRoutes`), the reads that keep them true to the kernel (`reader`), what the operator is told when they are not (`importFault`), EventBus and logger storage, and plugin registration.
- `events` -- Registers the `kernel` redistribution protocol (`NoDrain`) and typed `RouteChange` EventBus handle.
- `yang` -- Embedded compiled YANG configuration schema (`ze-kernel-conf.yang`) for the kernel plugin.
