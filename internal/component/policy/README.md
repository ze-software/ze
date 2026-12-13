# Route Policy (internal/component/policy)

Owns Ze's protocol-neutral route policy library: the top-level `policy` YANG root, `ze:filter` type discovery and named filter instance namespace, filter chain parsing and route-field vocabulary checking, composable `statement` rules and match conditions, `address-group` validation and reference sources, Loc-RIB import policy compilation and evaluation snapshots, IGP export chains, and policy doctor checks. Does not own BGP-specific `WireUpdate` filter chain compilation (`internal/component/bgp/policychain`) or Linux policy-based routing `ip rule` programming (`internal/plugins/policyroute`).

## Primary design document (read first)

- `docs/architecture/rib/unified-locrib.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/forwarding.md` | Loc-RIB, sysrib, and policy boundaries and traps |
| `docs/architecture/route-selection.md` | Route validation and best-path selection context |
| `docs/architecture/config/yang-config-design.md` | `ze:filter` discovery, `ze:reference` sources, and `address-group` validation |
| `docs/architecture/plugin/plugin-system.md` | Policy plugin registration, boot ordering, and declared filter fields |
| `docs/architecture/api/process-protocol.md` | External filter Stage 1 declared field checking (`CheckDeclaredFilter`) |
| `docs/architecture/doctor-and-health-checks.md` | Policy doctor check registration and diagnostic codes |
| `docs/guide/route-policy.md` | Composable statements, match conditions, and protocol-neutral policy chains |
| `docs/guide/bgp-policy.md` | Named filter instances and BGP attachment usage |
| `ai/digests/rib.md` | Loc-RIB import policy evaluation and snapshot flow |
| `ai/rules/config.md` | YANG schema and validation rules |

## Packages here

- `.` (`internal/component/policy`) -- `policy` root, filter instance registry, chain parsing, route-field vocabulary, composable statements, match conditions, `address-group` validation, Loc-RIB import/export compilation, and doctor checks
- `yang` -- Embedded and registered YANG configuration schema for the top-level `policy` root
