# Routing Table Registry Plugin (`internal/plugins/routingtable`)

Owns the `routing-table` system plugin registration, YANG configuration and command schemas (`ze-routing-table-conf`, `ze-routing-table-cmd`), live config verification/application for the top-level `routing` container (`routing { table ...; rule ...; }`), standalone kernel fwmark rule reconciliation, and the `show routing rule` command, while re-exporting `internal/core/routingtable` registry helpers. Does not own the core routing-table store (`internal/core/routingtable`) or static/policy route installation (`internal/plugins/static`, `internal/plugins/policyroute`).

## Primary design document (read first)

- `docs/architecture/static-routes.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and YANG config transaction contracts |
| `docs/architecture/plugin/plugin-system.md` | Plugin registration fields, startup stages, and `OnConfigApply` behavior |
| `docs/architecture/config/transaction-protocol.md` | Config verify, apply, and rollback stream protocol |
| `docs/architecture/policyroute/policy-routing.md` | Policy-routing consumer of named kernel routing tables |
| `ai/patterns/plugin.md` | Plugin registration and file layout pattern |
| `ai/rules/plugins.md` | Pure declaration, placement, and process-boundary obligations |

## Packages here

- `.` -- `routing-table` plugin registration, logger wiring, config verification/application, standalone `routing { rule }` validation/reconciliation, `show routing rule` handler, and `internal/core/routingtable` re-exports.
- `yang` -- Embeds and registers the compiled `ze-routing-table-conf` and `ze-routing-table-cmd` YANG schema modules.
