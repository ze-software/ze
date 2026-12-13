# BGP AS-Path Regex Filter Plugin (`internal/component/bgp/plugins/filter_aspath`)

Owns the `bgp-filter-aspath` plugin: named `as-path-list` policy definitions (ordered regular-expression entries, first match wins, accept/reject), reference completion and validation, and compiled match conditions for BGP policy chains and unified Loc-RIB policy statements. Does not own policy chain compilation (`internal/component/bgp/policychain/`) or AS-path wire reconstruction (`internal/component/bgp/policyview/`).

## Primary design document (read first)

`docs/architecture/bgp/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/bgp-plugins.md` | Subsystem boundaries, filter registration, process boundary, and traps |
| `docs/architecture/plugin/plugin-system.md` | Plugin registration fields, config roots/reads, and `ConfigTx` lifecycle |
| `docs/architecture/plugin/plugin-relationships.md` | Filter plugin reload behavior and cross-plugin relationships |
| `docs/architecture/config/transaction-protocol.md` | Config verify, apply, and rollback transaction contract |
| `docs/architecture/api/process-protocol.md` | `filter-update` RPC framing and Stage 1 declarations |
| `docs/guide/route-policy.md` | Operator syntax and semantics for `as-path-list` match conditions |
| `docs/guide/plugins.md` | BGP filter plugin configuration and operator contract |
| `ai/rules/plugins.md` | Pure declarations, cross-boundary value types, and registration rules |
| `standards/rfc/short/rfc4271.md` | BGP-4 `AS_PATH` attribute semantics |
| `standards/rfc/short/rfc6793.md` | Four-octet AS number reconstruction (`AS4_PATH`) |

## Packages here

- `.` — `bgp-filter-aspath` plugin registration, config transaction handling, regex matching, `as-path-list` reference source, and match condition compilation.
- `yang` — Embedded compiled YANG schema module for `policy/as-path-list`.
