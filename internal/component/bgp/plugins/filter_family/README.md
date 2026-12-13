# BGP Family Filter Plugin (`internal/component/bgp/plugins/filter_family`)

Owns the `bgp-filter-family` plugin: named `family-filter` policy definitions that remove a configured address family's NLRI from an UPDATE or tear down the BGP session, unified Loc-RIB family evaluation, and export-chain guard doctor checks. Does not own address-family registration (`internal/core/family/`) or NLRI wire codecs (`internal/component/bgp/plugins/nlri/`).

## Primary design document (read first)

`docs/architecture/bgp/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/bgp-plugins.md` | Subsystem boundaries, filter registration, process boundary, and traps |
| `docs/architecture/plugin/plugin-system.md` | Plugin registration fields, `FilterTypes`, and `ConfigTx` lifecycle |
| `docs/architecture/plugin/plugin-relationships.md` | `bgp:filter-definition-changed` reload notifications and cross-plugin relationships |
| `docs/architecture/wire/nlri.md` | Address-family NLRI wire layout extracted from UPDATE payloads |
| `docs/architecture/rib/unified-locrib.md` | Unified Loc-RIB route evaluator contract (`rib_evaluator.go`) |
| `docs/architecture/doctor-and-health-checks.md` | Export-chain guard doctor checks and owned diagnostic codes |
| `docs/architecture/api/process-protocol.md` | `filter-update` RPC framing and Stage 1 declarations |
| `docs/guide/bgp-policy.md` | Operator syntax and semantics for `family-filter` policies |
| `ai/rules/plugins.md` | Pure declarations, cross-boundary value types, and registration rules |
| `standards/rfc/short/rfc4271.md` | BGP-4 NOTIFICATION and session tear-down rules (Section 6) |
| `standards/rfc/short/rfc4760.md` | Multiprotocol Extensions address-family rules (Section 6) |

## Packages here

- `.` — `bgp-filter-family` plugin registration, config transaction handling, family matching, per-update remove/tear-down handler, Loc-RIB evaluator, and doctor checks.
- `yang` — Embedded compiled YANG schema module for `policy/family-filter`.
