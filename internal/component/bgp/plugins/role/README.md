# BGP Role and OTC Plugin (`internal/component/bgp/plugins/role`)

Owns the `bgp-role` plugin: RFC 9234 BGP Role capability (code 9) declaration and OPEN role-pair validation, learned-role lifecycle tracking, `bgp-role:otc-ingress` and `bgp-role:otc-egress` Only-to-Customer (OTC, attribute 35) route-leak prevention filters, `src-role`/`src-peer-role` route metadata publication, and role/upstream doctor checks. Does not own generic policy chain execution (`internal/component/bgp/policychain/`) or OPEN wire transport (`internal/component/bgp/reactor/`).

## Primary design document (read first)

`docs/architecture/meta/role.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and boundary contracts |
| `docs/guide/bgp-role.md` | Operator configuration for peer roles, strict validation, export sets, and OTC behavior |
| `docs/architecture/meta/README.md` | Route metadata key conventions shared across BGP filter plugins |
| `docs/architecture/wire/capabilities.md` | Capability code 9 wire layout and OPEN validation contract |
| `docs/architecture/api/process-protocol.md` | `validate-open`, `filter-update`, and `FilterInsertion` wire protocols |
| `docs/architecture/config/transaction-protocol.md` | Config verify, apply, rollback, and commit pruning of learned roles |
| `docs/architecture/doctor-and-health-checks.md` | Config and runtime doctor checks (`bgp-peer-no-role`, `bgp-role-config`, `bgp-role-runtime`) |
| `docs/architecture/bgp/README.md` | BGP engine architecture and plugin boundary overview |
| `standards/rfc/short/rfc9234.md` | Route Leak Prevention and Detection Using Roles in UPDATE and OPEN Messages |

## Packages here

- `.` — `bgp-role` plugin runtime, capability injection, OPEN validation, OTC ingress/egress filters, learned-role cleanup, metrics, and doctor checks. One run holds all its state in `roleRun` (`run.go`), so a new value the plugin writes is a field there, never a package variable.
- `yang` — Embedded compiled YANG schema augmenting BGP peer and group configuration with `role` leaves.
