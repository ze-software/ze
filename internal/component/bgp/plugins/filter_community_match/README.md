# BGP Community Match Filter Plugin (`internal/component/bgp/plugins/filter_community_match`)

Owns the `bgp-filter-community-match` plugin: named `community-match` policy definitions (ordered standard, extended, and large community match entries, first match wins, accept/reject), reference completion and validation, and compiled match conditions for BGP policy chains and unified Loc-RIB policy statements. Does not own community tagging, stripping, or scrubbing (`internal/component/bgp/plugins/filter_community/`).

## Primary design document (read first)

`docs/architecture/bgp/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/bgp-plugins.md` | Subsystem boundaries, filter registration, process boundary, and traps |
| `docs/architecture/plugin/plugin-system.md` | Plugin registration fields, config roots/reads, and `ConfigTx` lifecycle |
| `docs/architecture/plugin/plugin-relationships.md` | Filter plugin reload behavior and cross-plugin relationships |
| `docs/architecture/wire/attributes.md` | Wire format for standard, extended, and large community attributes |
| `docs/architecture/config/transaction-protocol.md` | Config verify, apply, and rollback transaction contract |
| `docs/guide/route-policy.md` | Operator syntax and semantics for `community-match` conditions |
| `docs/guide/plugins.md` | BGP filter plugin configuration and operator contract |
| `ai/rules/plugins.md` | Pure declarations, cross-boundary value types, and registration rules |
| `standards/rfc/short/rfc1997.md` | BGP Communities Attribute |
| `standards/rfc/short/rfc4360.md` | BGP Extended Communities Attribute |
| `standards/rfc/short/rfc8092.md` | BGP Large Communities Attribute |

## Packages here

- `.` — `bgp-filter-community-match` plugin registration, config transaction handling, community matching, `community-match` reference source, and match condition compilation.
- `yang` — Embedded compiled YANG schema module for `policy/community-match`.
