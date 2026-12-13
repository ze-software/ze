# BGP Remove-Private-AS Filter Plugin (`internal/component/bgp/plugins/filter_remove_private_as`)

Owns the `bgp-filter-remove-private-as` plugin: named `remove-private-as` action filters that strip RFC 6996 Private Use ASNs from `AS_PATH` and `AS4_PATH` or replace them with the peer ASN on import and export chains. Does not own AS-path loop detection (`internal/component/bgp/reactor/loopdetect/`) or AS-path regex matching (`internal/component/bgp/plugins/filter_aspath/`).

## Primary design document (read first)

`docs/architecture/bgp/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/bgp-plugins.md` | Subsystem boundaries, filter registration, process boundary, and traps |
| `docs/architecture/plugin/plugin-system.md` | Plugin registration fields, `FilterTypes`, and `ConfigTx` lifecycle |
| `docs/architecture/plugin/plugin-relationships.md` | `bgp:filter-definition-changed` reload notifications and cross-plugin relationships |
| `docs/architecture/api/json-format.md` | JSON key naming conventions (`remove-private-as`) |
| `docs/architecture/api/process-protocol.md` | `filter-update` RPC framing and Stage 1 declarations |
| `docs/architecture/config/transaction-protocol.md` | Config verify, apply, and rollback transaction contract |
| `docs/guide/plugins.md` | BGP filter plugin configuration and operator contract |
| `ai/rules/plugins.md` | Pure declarations, cross-boundary value types, and registration rules |
| `standards/rfc/short/rfc6793.md` | Four-octet AS number `AS_PATH`/`AS4_PATH` encoding |
| `standards/rfc/short/rfc6996.md` | Autonomous System Reservation for Private Use (Section 5 ranges) |

## Packages here

- `.` — `bgp-filter-remove-private-as` plugin registration, config transaction handling, and RFC 6996 Private Use ASN stripping and replacement evaluator.
- `yang` — Embedded compiled YANG schema module for `policy/remove-private-as`.
