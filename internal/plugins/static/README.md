# Static Routes Plugin (`internal/plugins/static`)

Owns the `static` system plugin: parsing and diffing configured IPv4/IPv6 static routes, inserting main-table routes into the shared Loc-RIB (or via forked `routeinstall.Sink`), programming named-table routes through kernel netlink or `ze_vpp`-gated VPP backends, tracking BFD/link state, publishing redistribution events (`events`), serving `show static` commands, registering doctor checks, and providing YANG schemas. Does not own Loc-RIB selection (`internal/core/rib/locrib`), `sysrib` (`internal/component/sysrib`), or the named routing-table registry (`internal/plugins/routingtable`).

## Primary design document (read first)

- `docs/architecture/static-routes.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag (`ze_vpp`) contracts |
| `ai/doors/system-plugins.md` | System-plugin lifecycle, `OnConfigApply` nil-config traps, and gates |
| `ai/doors/forwarding.md` | Loc-RIB vs named-table kernel write split, `NeedsDataPlane`, and FIB ownership |
| `docs/architecture/forked-route-install.md` | Shipping Loc-RIB routes over the `route-install` RPC when running forked |
| `docs/architecture/plugin/plugin-system.md` | Plugin registration, startup stages, and cross-boundary value types |
| `docs/architecture/plugin/feature-gates.md` | `ze_vpp` build-tag gating for the VPP static backend |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check registration and diagnostic codes |
| `docs/architecture/api/commands.md` | `show` command registration, YANG RPC contracts, and answer shapes |
| `docs/guide/static-routes.md` | Operator static-route configuration, BFD tracking, and show output |
| `ai/digests/fib-programming.md` | End-to-end route-to-FIB programming flow (note: `docs/architecture/static-routes.md` is authoritative for static routes) |
| `ai/patterns/plugin.md` | Plugin registration and file layout pattern |
| `ai/rules/platform-linux.md` | Linux-only netlink/VPP code and non-Linux stubs |

## Packages here

- `.` -- Static route plugin engine, config parsing/diffing, Loc-RIB and direct backend programming, BFD/link tracking, `show` handlers, doctor checks, and plugin registration.
- `events` -- Static route protocol ID, redistribution event types, and LDP-decoratable protocol registration.
- `vpp` -- `ze_vpp`-gated VPP FIB static-route backend over GoVPP.
- `yang` -- Embeds and registers the compiled `ze-static-cmd` and `ze-static-conf` YANG schema modules.
