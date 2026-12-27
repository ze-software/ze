# BFD (internal/component/bfd)

Owns Ze's gated (`ze_bfd`) Bidirectional Forwarding Detection protocol component: the in-process client service API (`api`), RFC 5880/5881/5882/5883 packet codecs, authentication signers/verifiers, per-session FSM and timers, single-hop and multi-hop UDP transports, session engine, YANG schema, config transaction handling, Prometheus metrics, and `show bfd` CLI handlers. Does not implement client routing protocols (`bgp`, `ospf`, `static`), which subscribe to sessions through `internal/component/bfd/api`.

## Primary design document (read first)

- `docs/architecture/bfd.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `docs/architecture/protocol-skeleton.md` | Reference sub-package layout modeled on `internal/component/bfd` |
| `docs/architecture/ospf/bfd-client.md` | How routing protocols subscribe to BFD sessions and handle events |
| `docs/architecture/buffer-architecture.md` | Zero-allocation buffer and pool rules used by `bfd/packet` |
| `docs/architecture/config/transaction-protocol.md` | Five-stage verify, apply, and rollback transaction semantics for `bfd` config |
| `docs/architecture/diagnostics/packet-capture.md` | Raw packet capture hook exposed by BFD |
| `docs/guide/bfd.md` | Operator configuration, profiles, authentication, and `show bfd` commands |
| `standards/rfc/short/rfc5880.md` | Core BFD protocol, FSM, timers, echo, and authentication requirements |
| `standards/rfc/short/rfc5881.md` | Single-hop IPv4/IPv6 BFD UDP encapsulation and GTSM rules |
| `standards/rfc/short/rfc5882.md` | Generic application of BFD and multi-client session sharing |
| `standards/rfc/short/rfc5883.md` | Multi-hop BFD UDP encapsulation requirements |
| `ai/rules/rfc-compliance.md` | RFC quoting, wire diagrams, and discrimination-record obligations |
| `ai/rules/protocol.md` | Exact-or-reject validation and protocol implementation rules |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | BFD plugin entry point, YANG configuration parser, transaction handler, session identity helpers, and Prometheus metrics |
| `api` | In-process client-facing `Service` interface, registry (`GetService`), state-change events, snapshots, profile reference checks, and raw capture seam |
| `auth` | RFC 5880 Simple Password, Keyed/Meticulous Keyed MD5, and Keyed/Meticulous Keyed SHA1 signers, verifiers, and sequence persistence |
| `client/bgp/yang` | Embedded compiled YANG schema (`ze-bfd-bgp-conf.yang`) augmenting BGP peer and group `connection` containers with `bfd` under `ze_bfd && ze_bgp` |
| `client/ospf/yang` | Embedded compiled YANG schema (`ze-bfd-ospf-conf.yang`) augmenting OSPFv2 and OSPFv3 interface lists with `bfd` under `ze_bfd && ze_ospf` |
| `client/static/yang` | Embedded compiled YANG schema (`ze-bfd-static-conf.yang`) augmenting static route gateway next hops with `bfd` under `ze_bfd` |
| `cmd` | Engine-side RPC handlers formatting `show bfd` observability output |
| `engine` | BFD session registry, shared-session multiplexing, authentication join rules, event loop, echo loop, panic guard, and problem reporting |
| `packet` | Zero-copy 24-byte Control packet codec, authentication section parser, diagnostic codes, echo helpers, and buffer pool |
| `session` | Per-session RFC 5880 FSM, detection/transmit timers, and authentication sequence integration |
| `transport` | Single-hop and multi-hop IPv4/IPv6 UDP sockets (`Dual` wrapper), Linux GTSM/TTL options, loopback test transport, and panic guard |
| `yang` | Compiled YANG configuration and command schemas for BFD |
