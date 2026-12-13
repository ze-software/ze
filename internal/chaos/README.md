# Chaos Simulation & Fault Injection (`internal/chaos`)

Deterministic and live-process BGP chaos testing, VOPR-style swarm fuzzing, property-based route validation, failing-case minimization, event replay, and the live chaos web dashboard and MCP server behind `./le chaos`. Functional `.ci` test execution lives in `internal/test/`, and the production BGP engine lives in `internal/component/bgp/`.

## Primary design document (read first)

`docs/architecture/chaos-web-dashboard.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide boundaries, compile tags, and `internal/` vs `pkg/` rules |
| `docs/architecture/chaos-web-dashboard.md` | Chaos orchestrator, in-process simulation, swarm fuzzing, validation, web dashboard, and MCP tools |
| `docs/architecture/mrt.md` | MRT recording format produced by chaos report consumers |
| `docs/architecture/web-components.md` | `.templ` markup rules and HTMX component conventions for `web/` |
| `ai/digests/bgp-reactor.md` | BGP reactor lifecycle and invariants checked by in-process chaos |
| `ai/rules/testing.md` | Deterministic test assertions, timeouts, and test-quality rules |
| `ai/rules/go-standards.md` | Ze Go conventions, goroutine lifecycle, and error handling |

## Packages here

- `.` (`package chaos`) — Fault-injection primitives, virtual clock, and ordered timer heap for deterministic simulation.
- `engine` — Chaos event scheduling and parameterized chaos action types.
- `fuzz` — Multi-seed in-process swarm fuzzing profiles, runner, and automatic failing-profile minimization.
- `guard` — Filters chaos actions that are incompatible with a peer's current state.
- `inprocess` — In-process chaos fault scheduler, runner, and online reactor invariant checker (`StateChecker`).
- `mcp` — Exposes chaos dashboard state and controls as MCP tools for agent queries.
- `mocknet` — In-memory dialer, listener, and connection pairs with seeded stream fault injection.
- `orchestrator` — Live `./le chaos run` CLI entry point, child `ze` process management, and listener conflict checks.
- `peer` — Simulated BGP peer sessions and unbounded event buffers for chaos drives.
- `replay` — Event log replay and run-to-run diff comparison for `./le chaos run`.
- `report` — Chaos metrics, run summaries, and MRT recording consumer.
- `route` — Route dynamics scheduling and announcement/withdrawal action types.
- `scenario` — Deterministic BGP peer profile, route, and multi-target configuration generators.
- `shrink` — Automatic failing test-case minimization for chaos runs.
- `validation` — Expected-vs-actual route propagation state model and property-based checks.
- `watchdog` — Detects reconnect timeouts, convergence plateaus, and other anomalies during chaos runs.
- `web` — Live chaos web dashboard server, `.templ` views, and static asset sets.
