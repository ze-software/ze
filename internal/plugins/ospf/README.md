# OSPF Routing Plugin (internal/plugins/ospf)

Implements native OSPFv2 (RFC 2328) and OSPFv3 (RFC 5340 / RFC 5838) as link-state interior gateway protocols over a unified address-family engine. Owns packet/LSA wire codecs, raw IPv4 and IPv6 transports, interface and neighbor state machines, per-area LSDB and flooding, Dijkstra SPF with LFA/TI-LFA backups and Loc-RIB installation, Segment Routing (RFC 8665/8666), graceful restart, virtual links, opaque/TE/RI LSAs, authentication/IPsec, and redistribution wiring; does not program kernel or VPP FIB routes directly.

## Primary design document (read first)

`docs/architecture/ospf/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag (`ze_ospf`) contracts |
| `ai/doors/routing-protocols.md` | Routing-protocol boundaries (`NeedsDataPlane`, Loc-RIB install, OSPFv2/OSPFv3 pair trap, RFC/interop rules) |
| `docs/architecture/ospf/ospf-4-component-config.md` | OSPF engine skeleton, dispatcher, and configuration transactions |
| `docs/architecture/ospf/ospf-af-unify.md` | Shared address-family strategy unifying OSPFv2 and OSPFv3 engines |
| `docs/architecture/ospf/ospf-8-spf-rib.md` | SPF computation and Loc-RIB route installation |
| `docs/architecture/wire/ospf.md` | OSPFv2 wire format and Segment Routing extensions |
| `docs/architecture/wire/ospfv3.md` | OSPFv3 wire format, extended LSAs, and multi-AF encoding |
| `docs/architecture/forked-route-install.md` | Route installation over `route-install` RPC when running in a separate process |
| `ai/digests/ospf.md` | End-to-end OSPFv2 and OSPFv3 code flow and invariants |
| `ai/rules/rfc-compliance.md` | Mandatory RFC quotes, wire diagrams, and conformance rules |
| `ai/rules/protocol.md` | Wire protocol implementation and peer interop obligations |

## Packages here

- `.` -- Top-level OSPF plugin registration, unified OSPFv2/OSPFv3 engine, config transactions, dispatcher, BFD/IPsec/LDP-sync/GR/TE/RI/SR/virtual-link wiring, BGP-LS export, doctor checks, and `show ospf` / `clear ospf` handlers.
- `cli` -- Offline `ze ospf decode` CLI subcommand decoding OSPF packets and LSAs to JSON.
- `iface` -- Per-interface OSPF runtime: interface state machine (ISM), Hello exchange, DR/BDR election, and NBMA handling.
- `lsdb` -- Per-area and link-scope OSPF link-state database, LSA flooding, origination, aging, NSSA translation, and opaque/AS-scope storage.
- `neighbor` -- Neighbor state machine (NSM), neighbor table, Database Description exchange, and LS Request management.
- `packet` -- OSPFv2 packet, LSA, opaque/TE/RI/grace/extended-link/prefix TLV wire codec and authentication verification.
- `redistribute` -- OSPF redistribution producer (`source.go`), consumer (`consumer.go`), and export chain wiring.
- `redistribute/events` -- Typed `redistevents` EventBus producer handle for OSPF route-change batches.
- `spf` -- Shortest-path-first computation, inter-area/external/NSSA route calculation, LFA/TI-LFA backup computation, cut-edge detection, and Loc-RIB route installation.
- `sr` -- Address-family-neutral OSPF Segment Routing (RFC 8665/8666) SRGB/SRLB, codecs, and label installation.
- `transport` -- OSPFv2 raw IPv4 socket transport, multicast group membership, Linux/other backends, doctor checks, and metrics.
- `types` -- Pure OSPFv2 value types (`AreaID`, `RouterID`, `LSAKey`, `LSType`, `Metric`, `Options`, checksums).
- `v3/packet` -- OSPFv3 (RFC 5340) packet, LSA, extended LSA, prefix, grace LSA, and TLV wire codec.
- `v3/transport` -- OSPFv3 raw IPv6 socket transport, multicast membership, Linux/other backends, doctor checks, and metrics.
- `v3/types` -- Pure OSPFv3 leaf value types (`RouterID`, `Instance`, `Interface`, 16-bit `LSType`, `Options`, `Prefix`).
- `wire` -- Address-family-neutral `RawPacket` handed from OSPFv2/OSPFv3 transports to the unified engine.
- `yang` -- Embedded compiled YANG command and configuration schemas for OSPF.
