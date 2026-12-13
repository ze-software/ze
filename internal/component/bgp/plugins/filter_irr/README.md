# BGP IRR Filter Plugin (`internal/component/bgp/plugins/filter_irr`)

Owns the `bgp-filter-irr` plugin: fail-closed eBGP import prefix-list filtering backed by stored IRR and PeeringDB AS-SET datasets, atomic snapshot publication and live restore, ROUTE-REFRESH re-admission of held prefixes, `show bgp irr` commands, and stored-copy doctor checks. Does not own IRR/PeeringDB network fetching or dataset storage (`internal/plugins/irr/`, `internal/component/resolve/irr/`).

## Primary design document (read first)

`docs/architecture/bgp/filter-irr.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/bgp-plugins.md` | Subsystem boundaries, process-split rules, traps, and verification gates |
| `docs/architecture/bgp/README.md` | BGP engine architecture, policy filter chains, and event dispatch |
| `docs/architecture/irr-owner.md` | Stored IRR/PeeringDB dataset keys, generation notices, and owner contract |
| `docs/architecture/plugin/plugin-system.md` | Plugin registration fields, `ConfigTx`, and runtime doctor checks |
| `docs/architecture/api/commands.md` | `show bgp irr` command contract and pipe operations |
| `docs/architecture/api/process-protocol.md` | `filter-update` RPC route fields, state-store RPCs, and Stage 1 declarations |
| `docs/architecture/cli/command-verbs.md` | Verb-first command taxonomy for `show bgp irr` |
| `docs/architecture/doctor-and-health-checks.md` | Runtime `bgp-filter-irr-stored-copies` doctor check contract |
| `docs/guide/irr-filtering.md` | Operator configuration and re-admission behavior for IRR filtering |
| `ai/rules/plugins.md` | Pure declarations, cross-boundary value types, and registration rules |
| `standards/rfc/short/rfc2918.md` | Route Refresh capability used to re-admit previously rejected prefixes |
| `standards/rfc/short/rfc4271.md` | BGP-4 withdrawal handling (Section 9) |

## Packages here

- `.` — `bgp-filter-irr` plugin registration, stored dataset reader, prefix evaluator, ROUTE-REFRESH re-admission worker, live restore, `show bgp irr` handlers, and doctor checks.
- `yang` — Embedded compiled YANG schema modules for BGP IRR filter config and commands.
