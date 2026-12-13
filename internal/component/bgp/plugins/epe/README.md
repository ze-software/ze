# BGP EPE Plugin (`internal/component/bgp/plugins/epe`)

Owns the `bgp-epe` plugin: native BGP Egress Peer Engineering (RFC 9086) PeerNode, PeerAdj, and PeerSet segment allocation, link-state event emission, MPLS label replay, and label conflict doctor checks. Does not own BGP-LS NLRI wire encoding (`internal/core/bgp/nlri/bgpls/`) or kernel/VPP MPLS FIB programming (`internal/plugins/fib/`).

## Primary design document (read first)

`docs/architecture/wire/nlri-bgpls.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/bgp-plugins.md` | Subsystem boundaries, process-split rules, and verification gates |
| `docs/architecture/bgp/README.md` | BGP engine architecture and plugin event dispatch |
| `docs/architecture/plugin/plugin-system.md` | Plugin registration fields, config roots, and EventBus wiring |
| `docs/architecture/mpls/mpls-kernel.md` | Kernel MPLS label allocation and forwarding boundary |
| `docs/architecture/doctor-and-health-checks.md` | Label conflict doctor checks and owned diagnostic codes |
| `ai/rules/plugins.md` | Pure declarations, cross-boundary value types, and registration rules |
| `standards/rfc/short/rfc9086.md` | Border Gateway Protocol - Link State (BGP-LS) Extensions for Segment Routing BGP Egress Peer Engineering |
| `standards/rfc/short/rfc9552.md` | Distribution of Link-State and Traffic Engineering Information Using BGP |

## Packages here

- `.` — `bgp-epe` plugin registration, configuration parsing, EPE segment source lifecycle, MPLS label replay, and label conflict doctor checks.
- `yang` — Embedded compiled YANG schema module for BGP EPE configuration.
