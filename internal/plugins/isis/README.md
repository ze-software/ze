# IS-IS Routing Plugin (internal/plugins/isis)

Implements native IS-IS (ISO/IEC 10589, RFC 1195 / 5305 / 5308 / 5301) as a link-state interior gateway protocol running directly over Layer 2. Owns the PDU/TLV wire codec, raw L2 transport, per-interface circuits, adjacency FSM, per-level LSDB and flooding, DIS election, Dijkstra SPF and Loc-RIB route installation, authentication, and redistribution wiring; does not write kernel routes directly (`sysrib` and `fib-*` own FIB programming).

## Primary design document (read first)

`docs/architecture/isis/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag (`ze_isis`) contracts |
| `ai/doors/routing-protocols.md` | Routing-protocol boundaries (`NeedsDataPlane`, Loc-RIB install, RFC/interop rules, traps) |
| `docs/architecture/isis/isis-4-component-config.md` | Engine orchestration, incremental circuit reconciliation, and configuration model |
| `docs/architecture/isis/isis-9-spf-rib.md` | SPF computation and route installation into Loc-RIB |
| `docs/architecture/isis/isis-11-redistribution.md` | Producer and consumer wiring for protocol-agnostic route redistribution |
| `docs/architecture/wire/isis.md` | IS-IS PDU and TLV wire-format specification |
| `docs/architecture/forked-route-install.md` | Route installation over `route-install` RPC when running in a separate process |
| `ai/digests/isis.md` | End-to-end IS-IS code flow and invariants |
| `ai/rules/rfc-compliance.md` | Mandatory RFC quotes, wire diagrams, and conformance rules |
| `ai/rules/protocol.md` | Wire protocol implementation and peer interop obligations |

## Packages here

- `.` -- Top-level IS-IS plugin registration, engine orchestration, config transactions, PDU dispatch, authentication, BGP-LS export, drain, doctor checks, and `show isis` handlers.
- `adjacency` -- IS-IS adjacency finite state machine and per-circuit neighbor table.
- `circuit` -- Per-interface IS-IS circuit runtime driving Hello exchange, DIS election, and adjacency management.
- `cli` -- Offline `ze isis` CLI codec tooling (`decode`).
- `lsdb` -- Per-level IS-IS link-state database, LSP origination, pseudonode generation, aging, and SNP/LSP flooding.
- `packet` -- IS-IS PDU and TLV wire codec (headers, Hellos, LSPs, CSNP/PSNP, ISH, IPv4/IPv6/auth TLVs, ISO checksum).
- `redistribute` -- IS-IS redistribution producer (`source.go`), consumer (`consumer.go`), and export chain wiring.
- `redistribute/events` -- Typed `redistevents` EventBus producer handle for IS-IS route-change batches.
- `spf` -- Shortest-path-first computation over the LSDB graph, level leaking, IPv6 reachability, and Loc-RIB route installer.
- `transport` -- Raw Layer-2 socket transport (802.3 + LLC framing, multicast membership, Linux backend, doctor checks, and metrics).
- `types` -- Pure IS-IS domain value types (`SystemID`, `SourceID`, `LSPID`, `NET`, `Metric`, `SequenceNumber`, lifetimes).
- `yang` -- Embedded compiled YANG command and configuration schemas for IS-IS.
