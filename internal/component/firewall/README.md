# Firewall Component (internal/component/firewall)

Owns Ze's backend-agnostic firewall data model, YANG schema, configuration parser and validator, 5-stage plugin engine, multi-owner table registry, table reservations, packet trace evaluator, drift auditing, and firewall-scoped plugins (`irr`, `domain`, `wireguard`). Does not implement Linux nftables or VPP dataplane programming, which live under `internal/plugins/firewall`.

## Primary design document (read first)

- `docs/architecture/firewall/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Multi-owner `ze_` prefix enforcement, reservations, legacy sweep, commit observers, restore, and `flush-on-shutdown` |
| `docs/architecture/firewall/backend-command-dispatch.md` | Backend-dispatched show handlers, enrichers, and health checks |
| `docs/architecture/firewall/firewall-irr.md` | IRR address-group sets, table-local set merging, and fail-closed verification |
| `docs/architecture/firewall/firewall-domain-group.md` | DNS-sourced address groups, state persistence, and enricher wiring |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | VPP verifier contract and startup ordering |
| `docs/architecture/api/process-protocol.md` | Forked-plugin firewall table contribution RPC and generation cleanup |
| `docs/architecture/config/transaction-protocol.md` | Five-stage verify, apply, and rollback config transaction semantics |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check registration and diagnostic code conventions |
| `ai/digests/firewall.md` | End-to-end firewall code flow and load-bearing invariants |
| `ai/rules/config.md` | YANG schema and config validation rules |

## Packages here

- `.` (`internal/component/firewall`) -- Abstract model, config parser, validators, `Backend` interface, multi-owner table registry, engine lifecycle, packet trace, drift audit, and contribution RPCs
- `cli` -- Local `ze firewall` subcommand registration and CLI entry point
- `cmd` -- Text formatters for applied firewall tables and per-term counters
- `plugins/domain` -- `firewall-domain` plugin populating nftables sets from DNS resolution
- `plugins/domain/yang` -- Compiled YANG schema for `firewall-domain` configuration and commands
- `plugins/irr` -- `firewall-irr` plugin building interval sets and interface bindings from stored IRR prefixes
- `plugins/irr/yang` -- Compiled YANG schema for `firewall-irr` configuration and commands
- `plugins/wireguard` -- `firewall-wireguard` plugin enforcing WireGuard interface `allow-from` and `deny-from` source access lists through a reserved firewall table
- `plugins/wireguard/yang` -- YANG augment attaching `policy:source-access` to `interface wireguard`
- `yang` -- Compiled YANG configuration, API, and command schemas for the firewall component
