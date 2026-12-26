# Bus Filter Compiler and Delivery Graph (`internal/component/plugin/busgraph`)

Owns Ze's pure bus filter compiler, tag interner, runtime tag filter matchers, immutable `CompiledBus` and `DeliveryGraph` snapshots, and peer dissemination ownership resolver and validator. Has zero dependency on `internal/component/plugin/server` or any protocol engine (`internal/component/bgp/*`); thin `*Server` lifecycle wrappers (`SetBusConfig`, `UpdateDeliveryGraph`, live participant-filter push, and role-graph caching) stay in `internal/component/plugin/server/`.

## Primary design document (read first)

- `docs/architecture/api/architecture.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and package-tier contracts |
| `internal/component/plugin/README.md` | Enclosing plugin infrastructure overview and sibling packages |
| `docs/architecture/api/process-protocol.md` | Stage-1 dissemination declarations, Stage-2 participant filter projection, and VRF-pinned endpoint rules |
| `docs/architecture/plugin/plugin-system.md` | Plugin registration declarations (`Sends`, `Receives`, `Claims`, `Dissemination`) |
| `docs/architecture/core-design.md` | Section 19 component import boundaries |
| `ai/rules/performance.md` | Zero-allocation hot-path lookup guarantees on `CompiledBus`, `DeliveryGraph`, and `BusTagMatcher` |

## Key files

- `bus_tag_intern.go` — `TagInterner`, `TagID`, `TagValueID`, `BusTagValue`, and zero-alloc `BusTagMatcher`
- `bus_filter.go` — `CompileBus`, `CompiledBus`, `BusParticipantInput`, `CompiledParticipantFilter`, `BusEdgeOrigin`, `BusSendRefusalReason`, and sender authentication
- `bus_filter_rib.go` — `rib { to; from; }` compilation, ordinary-dissemination filtering, and created-peer send grants
- `bus_runtime_tag.go` — Runtime non-direction tag extraction and compiled-bus receiver filtering (`FilterReceiversByCompiledSender`, `FilterReceiversByEngineReceive`, `FilterReceiversByInboundTags`)
- `delivery_graph.go` — `DeliveryPeer`, `DeliveryGraph`, `BuildDeliveryGraph`, `Inspect`, `InspectEdges`, and Stage-2 filter projection
- `dissemination.go` — `DisseminationProcess`, `DisseminationOwner`, and `DeliveryGraph.ResolveDisseminationOwner*`
- `dissemination_validate.go` — `DisseminationGrantError`, `DeliveryGraph.ValidateDisseminationBindings`, and `NewDisseminationGraph`
- `dissemination_config.go` — `DisseminationConfigResolver`, `RegisterDisseminationConfigResolver`, and `CaptureCandidateDissemination`
