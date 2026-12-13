# BGP-LS Topology Exporter Plugin (`internal/component/bgp/plugins/ls_export`)

Owns the `bgp-ls-export` plugin: subscribing to native `linkstateevents` topology snapshots from IS-IS, OSPF, and `bgp-epe`, mapping native routing domains to BGP-LS Instance-IDs, encoding standard RFC 9552/9085/9086/9514 BGP-LS NLRIs and attributes, and reconciling announcements and withdrawals toward BGP-LS collector peers. Does not own the BGP-LS wire NLRI codec (`internal/component/bgp/plugins/nlri/ls/`, `internal/core/bgp/nlri/bgpls/`) or IGP link-state databases (`internal/plugins/isis/`, `internal/plugins/ospf/`).

## Primary design document (read first)

`docs/architecture/wire/nlri-bgpls.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `docs/architecture/wire/nlri.md` | Generic NLRI framing, MP next-hop readers, and family registry overview |
| `docs/architecture/wire/bgpls-attribute-naming.md` | Canonical BGP-LS attribute TLV naming conventions |
| `docs/architecture/plugin/plugin-system.md` | `ConfigNeeds` optional-dependency resolution (`isis`, `ospf`) and registration rules |
| `docs/architecture/plugin/plugin-relationships.md` | Bus subscriptions, startup tiers, and config transaction participation |
| `docs/architecture/doctor-and-health-checks.md` | Runtime doctor check (`bgp-ls-export`) and diagnostic code registration |
| `docs/architecture/bgp/README.md` | BGP engine architecture and plugin boundary overview |
| `ai/doors/bgp-plugins.md` | BGP plugin boundaries, process-split rules, traps, and verification gates |
| `standards/rfc/short/rfc9552.md` | Distribution of Link-State and TE Information Using BGP (BGP-LS) |
| `standards/rfc/short/rfc9085.md` | BGP-LS Extensions for Segment Routing |
| `standards/rfc/short/rfc9086.md` | BGP-LS Extensions for BGP Egress Peer Engineering |
| `standards/rfc/short/rfc9514.md` | BGP-LS Extensions for SRv6 |

## Packages here

- `.` — `bgp-ls-export` plugin runtime, domain-mapping config and tree validators, snapshot state reconciliation, BGP-LS NLRI/attribute encoding, EPE originator handling, and doctor checks.
- `yang` — Embedded compiled YANG schema augmenting `bgp` with `ls-export` domain and source configuration.
