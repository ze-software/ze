# BGP Community Filter Plugin (`internal/component/bgp/plugins/filter_community`)

Owns the `bgp-filter-community` plugin: standard, extended, and large community ingress and egress tagging and stripping, RFC 7454 community scrubbing, RFC 8195 relation tagging from `src-peer-role`, RFC 7999 blackhole guard and agreement enforcement, community JSON formatting, metrics, and doctor checks. Does not own `community-match` match lists (`internal/component/bgp/plugins/filter_community_match/`) or RFC 9234 peer role detection (`internal/component/bgp/plugins/role/`).

## Primary design document (read first)

`docs/architecture/meta/filter-community.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/bgp-plugins.md` | Subsystem boundaries, filter insertions, process boundary, and traps |
| `docs/architecture/bgp/README.md` | BGP engine architecture, policy filter chains, and egress rules |
| `docs/architecture/meta/README.md` | Route metadata key conventions and type contract |
| `docs/architecture/meta/role.md` | `src-peer-role` metadata key producer consumed by relation tagging |
| `docs/architecture/plugin/plugin-system.md` | Plugin registration fields, filter insertions, and process boundary rules |
| `docs/architecture/plugin/plugin-relationships.md` | `bgp:filter-definition-changed` reload notifications and ordering |
| `docs/architecture/api/json-format.md` | Community JSON attribute formatting rules |
| `docs/architecture/wire/attributes.md` | Wire encoding for standard, extended, and large communities |
| `docs/architecture/doctor-and-health-checks.md` | Blackhole withheld doctor check and diagnostic codes |
| `docs/guide/bgp-policy.md` | Operator syntax for community scrub, tag, strip, and blackhole settings |
| `docs/plugin-development/metrics.md` | Plugin Prometheus metrics registration |
| `ai/rules/plugins.md` | Pure declarations, cross-boundary value types, and registration rules |
| `standards/rfc/short/rfc1997.md` | BGP Communities Attribute |
| `standards/rfc/short/rfc4360.md` | BGP Extended Communities Attribute |
| `standards/rfc/short/rfc7454.md` | BGP Operations and Security (Section 11 community scrubbing) |
| `standards/rfc/short/rfc7999.md` | BLACKHOLE Community (Sections 3.1 and 3.2) |
| `standards/rfc/short/rfc8092.md` | BGP Large Communities Attribute |
| `standards/rfc/short/rfc8195.md` | Use of BGP Large Communities (Section 3.2 relation tagging) |

## Packages here

- `.` — `bgp-filter-community` plugin registration, ingress/relation/egress/blackhole-agreement evaluators, scrub and tag handlers, JSON formatting, metrics, and doctor checks.
- `yang` — Embedded compiled YANG schema module for BGP community filter configuration.
