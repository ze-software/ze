# BGP AS-Path Length Filter Plugin (`internal/component/bgp/plugins/filter_aspath_length`)

Owns the `bgp-filter-aspath-length` plugin: named `as-path-length` policy definitions (accept/reject based on AS-path hop count bounds), reference completion and validation, and compiled match conditions for BGP policy chains and unified Loc-RIB policy statements. Does not own policy chain compilation (`internal/component/bgp/policychain/`) or AS-path wire parsing (`internal/component/bgp/policyview/`).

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
| `docs/guide/route-policy.md` | Operator syntax and semantics for `as-path-length` match conditions |
| `docs/guide/plugins.md` | BGP filter plugin configuration and operator contract |
| `ai/rules/plugins.md` | Pure declarations, cross-boundary value types, and registration rules |
| `standards/rfc/short/rfc4271.md` | BGP-4 `AS_PATH` attribute and hop-count semantics |
| `standards/rfc/short/rfc6793.md` | Four-octet AS number reconstruction (`AS4_PATH`) |

## Packages here

- `.` — `bgp-filter-aspath-length` plugin registration, config transaction handling, hop-count evaluation, `as-path-length` reference source, and match condition compilation.
- `yang` — Embedded compiled YANG schema module for `policy/as-path-length`.
