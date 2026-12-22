# Kernel Route Observer Plugin (internal/plugins/kernel)

Observes externally-installed kernel routes (such as DHCP, PPP, or manual routes) via `internal/core/routewatch`, taking only the routes of the main table (`networkinstance.DefaultTableID`), filtering out Ze-owned (`rtproto.IsZe`), kernel-direct, and redirect routes, and emits typed `redistevents.RouteChangeBatch` events on the EventBus for route redistribution. Answers a `redistevents.ReplayRequestEvent` with the routes it currently announces, each with the next hop and metric last announced, under the lock that orders its other announcements. Does not install routes into the kernel FIB (`internal/plugins/fib/` owns FIB programming).

## Primary design document (read first)

`docs/architecture/rib/unified-locrib.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and process-boundary contracts |
| `docs/architecture/plugin/plugin-system.md` | Plugin registration, startup stages, and EventBus injection |
| `docs/architecture/plugin/plugin-relationships.md` | Cross-plugin EventBus topics and redistribution relationships |
| `docs/guide/redistribution.md` | Operator configuration and semantics for redistributing `kernel` routes |
| `ai/digests/fib-programming.md` | Distinction between route installation (Loc-RIB/FIB) and redistribution (`redistevents`) |
| `ai/rules/plugins.md` | Pure plugin declarations and process-boundary obligations |

## Packages here

- `.` -- Kernel route observer (`routeObserver`), EventBus and logger storage, and plugin registration.
- `events` -- Registers the `kernel` redistribution protocol (`NoDrain`) and typed `RouteChange` EventBus handle.
- `yang` -- Embedded compiled YANG configuration schema (`ze-kernel-conf.yang`) for the kernel plugin.
