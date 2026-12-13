# BGP Reject-ASN Filter Plugin (`internal/component/bgp/plugins/filter_path_asn`)

Owns the `bgp-filter-path-asn` plugin: named `reject-asn` policy lists that drop routes carrying listed ASNs at configured path positions (`direct`, `indirect`, `transit`, `origin`, `anywhere`, `nth`, `regex`), curated transit-free completion suggestions, `show bgp reject-asn` commands, and rejection counters. Does not own RFC 9234 role-implied upstream checks (`internal/component/bgp/plugins/role/`) or AS-path regex lists (`internal/component/bgp/plugins/filter_aspath/`).

## Primary design document (read first)

`docs/architecture/bgp/filter-path-asn.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/bgp-plugins.md` | Subsystem boundaries, filter registration, process boundary, and traps |
| `docs/architecture/bgp/README.md` | BGP engine architecture, policy filter chains, and lazy route view |
| `docs/architecture/plugin/plugin-system.md` | Plugin registration fields, command declarations, and deferred metrics injection |
| `docs/architecture/api/commands.md` | `show bgp reject-asn` command contract, default selector, and `limit` pipe |
| `docs/guide/route-policy.md` | Operator syntax for `reject-asn` match conditions in policy statements |
| `docs/plugin-development/metrics.md` | `ze_filter_path_asn_rejects_total` counter registration and label bounds |
| `ai/rules/plugins.md` | Pure declarations, cross-boundary value types, and registration rules |
| `standards/rfc/short/rfc6793.md` | Four-octet AS number reconstruction (`AS4_PATH`) before matching |
| `standards/rfc/short/rfc7454.md` | BGP Operations and Security (Section 9 transit-leak mitigation) |

## Packages here

- `.` — `bgp-filter-path-asn` plugin registration, config parsing, position and regex matcher, curated transit-free table, `show bgp reject-asn` commands, completion suggestions, and metrics.
- `yang` — Embedded compiled YANG schema modules for `policy/reject-asn` config and commands.
