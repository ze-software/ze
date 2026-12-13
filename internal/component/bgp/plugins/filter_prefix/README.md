# BGP Prefix-List Filter Plugin (`internal/component/bgp/plugins/filter_prefix`)

Owns the `bgp-filter-prefix` plugin: named `prefix-list` policy definitions (CIDR prefix and `ge`/`le` length bounds with accept/reject entries), reference completion and validation, and compiled match conditions for BGP policy chains and unified Loc-RIB policy statements. Does not own IRR-derived prefix filtering (`internal/component/bgp/plugins/filter_irr/`) or policy chain execution (`internal/component/bgp/policychain/`).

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
| `docs/guide/route-policy.md` | Operator syntax and semantics for `prefix-list` match conditions |
| `docs/guide/bgp-policy.md` | BGP policy attachment points and prefix filtering behavior |
| `docs/guide/plugins.md` | BGP filter plugin configuration and operator contract |
| `ai/rules/plugins.md` | Pure declarations, cross-boundary value types, and registration rules |
| `standards/rfc/short/rfc4271.md` | BGP-4 NLRI prefix matching context |

## Packages here

- `.` — `bgp-filter-prefix` plugin registration, config transaction handling, CIDR/`ge`/`le` matching, `prefix-list` reference source, and match condition compilation.
- `yang` — Embedded compiled YANG schema module for `policy/prefix-list`.
