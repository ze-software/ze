# Redistribute Orchestrator Plugin (internal/plugins/redistribute)

Implements the `redistribute-orchestrator` plugin: the single EventBus subscriber that receives `redistevents.RouteChangeBatch` updates from registered protocol producers, evaluates per-destination import rules and policy chains (`internal/component/config/redistribute/`) of the top-level `redistribute` block and of the one of each network instance, each for its own route table, tracks per-episode held routes and withdrawals, and coordinates late-join peer and consumer replays. Does not own protocol-specific producers or consumers, nor Loc-RIB selection (`internal/core/rib/locrib/`).

## Primary design document (read first)

`docs/architecture/rib/unified-locrib.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide EventBus, registration, and process-boundary contracts |
| `docs/architecture/plugin/plugin-system.md` | Plugin lifecycle, startup ordering, and config transaction callbacks |
| `docs/architecture/plugin/plugin-relationships.md` | Producer/consumer EventBus topics and cross-plugin redistribution wiring |
| `docs/architecture/api/process-protocol.md` | Accepted redistribution contributions at BGP input and process boundaries |
| `docs/architecture/doctor-and-health-checks.md` | Unconfirmed-withdrawal diagnostics and reporting |
| `docs/guide/redistribution.md` | Operator redistribution configuration, import rules, and policy semantics |
| `ai/digests/fib-programming.md` | Separation between the redistribution bus (`redistevents`) and Loc-RIB/FIB installation |
| `ai/rules/plugins.md` | Pure declarations and cross-boundary value rules |

## Packages here

- `.` -- `redistribute-orchestrator` plugin registration, EventBus producer subscription, route evaluation/dispatch, per-episode held-route and withdrawal state machine, late-join peer/consumer replay coordinator, config reload reconciliation, and withdrawal diagnostics.
