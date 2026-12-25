# Spec: BGP and Plugin-Host VRF Foundation (4e-1)

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | bgp |
| Release reason | Post-release VRF support (Option B2): VRF-aware BGP wire/bridge contract, VRF-scoped daemon and server structures, VRF-pinned external/ExaBGP bus endpoints, and shared BGP YANG groupings |
| RFC gaps | - |
| Depends | spec-vrf-4e-0-unwind-plugin-copies.md |
| Phase | 4e-1 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-25 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Under Option B2 (`plan/records/ruling-vrf-single-process-protocols.md`), every Ze built-in routing plugin (`bgp`, `bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`, `bgp-role`, `bgp-rs`, `bgp-rr`, BGP filter plugins, capability plugins, `ospf`, `isis`) runs as one VRF-aware process serving all configured network instances. `ProcessManager`, startup ordering, restart controllers, TLS connect-back tokens, `loadedPlugins`, and config-transaction participant identity remain strictly single-name (restored by `spec-vrf-4e-0-unwind-plugin-copies.md`).

Today, however, BGP's wire RPCs, `DirectBridge` hot-path slots, event formatters, daemon delivery/capability/claim/report structures, and BGP YANG schema assume a single flat address space: two peers with the same IP address (`192.0.2.2`) in `default` and in VRF `red` collide in `DeliveryGraph`, `Dissemination`, `CapabilityInjector`, `source.DefaultRegistry`, `report`, `importobserve`, `locatororigin`, `badpacket`, `cmd/announce`, and `CommitManager`. Moreover, there is no way for an operator to attach an unmodified VRF-unaware external plugin or ExaBGP script to a named VRF, and `ze-bgp-conf.yang` defines `container bgp` directly rather than through a shared YANG grouping usable under `/network/instance/*/bgp`.

This spec establishes the complete Option B2 foundation in four cohesive pillars, preparing the ground for the multi-VRF BGP reactor and BGP plugin implementations in `4e-2+`:

1. **Optional `network-instance` wire contract and `DirectBridge` slots**: Add optional `network-instance` (`omitempty`, absent = `default`, explicit empty string refused) across BGP plugin wire RPCs, `StructuredEvent`, JSON/text event formatters, and `DirectBridge` slots while preserving byte-identical default-instance wire frames (`TestDefaultInstanceKeepsItsBytes`) and zero added heap allocations on `DirectBridge`.
2. **VRF-scoped daemon, plugin-server, and core structures (single-name process management)**: Key peer-address and VRF-scoped daemon registries by `(network-instance, ...)` so overlapping IP addresses across VRFs are isolated end-to-end while process management stays single-name.
3. **Explicit VRF-pinned external and ExaBGP endpoints**: Support `bus { endpoint <name> { network-instance <vrf>; external { run ...; } } }` with globally unique endpoint names and zero `declares-only` ghost copies, where the daemon pins all events, routes, OPEN validations, capability declarations, commands, and issue reports for that endpoint to `<vrf>` so unmodified external plugins and ExaBGP scripts operate transparently inside a VRF.
4. **Shared BGP YANG groupings (`A-5`)**: Factor `ze-bgp-conf.yang` into reusable YANG grouping(s) shared between top-level `bgp` and `/network/instance/*/bgp` without duplicating schema definitions, and define the augment contract for BGP sub-plugins targeting `/bgp:bgp/...`.

## Required Reading

### Architecture Docs
- [ ] `plan/records/ruling-vrf-single-process-protocols.md` - Option B2 owner ruling
  → Decision: One VRF-aware process per Ze built-in routing plugin; optional `network-instance` on BGP RPCs/events (absent = `default`); VRF-pinned external/ExaBGP endpoints via `bus { endpoint <name> { network-instance <vrf>; } }`; zero `(instance, name)` composite process keys and zero `declares-only` default copies.
  → Constraint: Default-instance wire messages must remain byte-identical and `DirectBridge` must add zero allocations.
- [ ] `ai/doors/system.md` - Public `pkg/` API contract, process boundary parity, and registration discipline
  → Constraint: Every `DirectBridge` slot change must have exact wire RPC parity for forked plugins (`pkg/plugin/rpc`, `pkg/plugin/sdk`), and every `pkg/` change must update `docs/architecture/api/process-protocol.md` and `docs/plugin-development/protocol.md` in the same diff.
- [ ] `docs/architecture/plugin/plugin-system.md` - Plugin registration, `network/instance/*/<block>` wildcard config roots, and `FilterInsertions`
  → Constraint: Single-process multi-VRF plugins receive per-VRF config sections through existing `config.DeclaredRootEntries`; external endpoints never inherit compiled-in registration defaults (`RunsExternalProgram`).
- [ ] `docs/architecture/api/process-protocol.md` and `docs/architecture/api/ipc_protocol.md` - 5-stage startup, `DirectBridge`, `StructuredEvent`, `source-policy`, `report-issue`, `DeliveryGraph`, `Dissemination`, `CapabilityInjector`, and event format
  → Constraint: Default-instance JSON/text/typed frames must match `TestDefaultInstanceKeepsItsBytes`; `PutStructuredEvent` must reset `NetworkInstance` before returning pooled structs.
- [ ] `docs/architecture/api/architecture.md` - Bus participant model, `DeliveryGraph`, and `Dissemination` role graphs
  → Constraint: Compile role graphs once per input generation; never arbitrate roles via a central plugin list; preserve explicit `rib { to; from; }` bus controls.
- [ ] `docs/architecture/bgp/README.md` and `docs/architecture/wire/README.md` - BGP engine boundaries, `importobserve`, `ribevents`, `format`, and zero-copy hot paths
  → Constraint: Hot-path formatting and `DirectBridge` delivery must preserve zero allocations on default and VRF paths.
- [ ] `docs/architecture/config/yang-config-design.md` and `docs/architecture/config/syntax.md` - YANG grouping reuse (`uses`/`import`), `augment`, and duplicate-declaration gate
  → Decision: Never duplicate the same YANG container, list, leaf, or typedef in two places (`docs/architecture/config/yang-config-design.md`, `## Design decisions`, 2026-12-21); factor shared groupings and reach them via `uses` / `import`.
  → Constraint: `./le yang duplicates check` refuses duplicated YANG blocks; `ze:first-pass` on `bus` must keep external endpoint `network-instance` validation clean.

**Key insights:**
- 21 BGP plugin YANG modules currently `augment "/bgp:bgp..."`; during DESIGN we must classify which plugin augments apply per-VRF under `/network/instance/*/bgp` (such as `role`, `gr`, `hostname`, `softver`, `llnh`, `rs`, `rib`, `adj_rib_in`, `filter_community`, `filter_irr`, `rpki` peer policy, NLRI payload choices) versus router-global top-level `/bgp:bgp` blocks (RPKI RTR cache servers, BMP collectors, BGP-LS export, EPE).
- Because `ProcessManager`, startup, restart, TLS tokens, and commit participants stay single-name, all VRF isolation in `4e-1` lives cleanly in data keys (`(network-instance, peer/selector/source)`), wire payloads (`network-instance`, `omitempty`), and endpoint VRF pinning.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `pkg/plugin/rpc/bridge.go` - Defines `DirectBridge` typed slots (`DeliverStructured`, `FilterSlot`, `ForwardCached`, `ReleaseCached`, `RelayStoredRoute`, `SelectRoutes`, `InjectWireRoute`, `UpdateRouteSel`, `BatchValidate`, `EmitEvent`, `DispatchCommand`, `DispatchCommandArgs`, etc.) and pooled `StructuredEvent` with no `NetworkInstance` field.
- [ ] `pkg/plugin/rpc/types.go` - Defines `FilterUpdateInput`, `CapabilityDecl`, `UpdateRouteInput`, `ForwardCachedInput`, `ReleaseCachedInput`, `RelayStoredRouteInput`, `RouteMetricsInput`, `InjectWireRouteInput`, `BatchValidateInput`/`ValidationDecision`, `DispatchCommandInput`, `DispatchCommandArgsInput`, `EmitEventInput`, `SourcePolicyIdentity`, and `ValidateOpenInput`, none carrying `NetworkInstance`.
- [ ] `pkg/plugin/rpc/filter_slot.go` - Defines `FilterRoute` wrapping `*FilterUpdateInput` and `FilterView` without a `NetworkInstance()` accessor.
- [ ] `pkg/plugin/rpc/selected.go` and `pkg/plugin/rpc/selected_refresh.go` - Define `SelectRoutesInput` and `SelectRefreshInput` keyed only by `Destination` address string and session/owner IDs without `NetworkInstance`.
- [ ] `pkg/plugin/rpc/peer_ready.go` - Defines `PeerReadyInput` keyed by `Peer`, `Group`, and `Address` without `NetworkInstance`.
- [ ] `pkg/plugin/rpc/report.go` - Defines `ReportIssueInput` without `NetworkInstance`.
- [ ] `pkg/plugin/sdk/sdk_engine.go` - Exposes SDK methods (`UpdateRoute*`, `UpdateRouteSel*`, `DispatchCommand*`, `EmitEvent*`, etc.) targeting `DirectBridge` and framed RPC without VRF scoping.
- [ ] `internal/component/bgp/format/text_json.go` - Formats BGP UPDATE and state events into pooled buffers (`appendFilterResultJSON`, `appendPeerJSON`, `appendStateChangeJSON`) with no `network-instance` field.
- [ ] `internal/component/bgp/server/default_instance_bytes_test.go` and `internal/component/plugin/server/default_instance_bytes_test.go` - Pin the exact default-instance JSON, text, typed `StructuredEvent`, Stage 1, commit, and `update-route` wire bytes.
- [ ] `internal/component/plugin/server/delivery_graph.go` - Keys `DeliveryGraph.peers` and `sourceOnlyPeers` by bare `addr string` (`map[string]*peerDelivery`), causing collisions when two VRFs configure the same peer IP.
- [ ] `internal/component/plugin/server/dissemination.go` - Resolves dissemination owners against `DeliveryGraph` by bare `peer` address string without matching source and destination network instances.
- [ ] `internal/component/plugin/registration.go` - `CapabilityInjector` stores `globalCaps []InjectedCapability` and `peerCaps map[string][]InjectedCapability` with no network-instance dimension; `ReplacePluginCapabilities` replaces flat per-plugin entries.
- [ ] `internal/component/bgp/config/filter_insertion.go` - `insertDeclaredFilters` and `anyPeerHolds` evaluate a single flat `bgpTree` and global `registry.LoadedPlugins` without per-VRF tree/active-plugin scoping.
- [ ] `internal/component/plugin/server/startup_claims.go` - Advertises flat `[]string` exclusive claims at Stage 2 configure with no dynamic per-instance claim tracking or runtime retraction.
- [ ] `internal/component/plugin/coordinator.go` - Holds named protocol reactors (`reactors map[string]any`) and delegates BGP calls without threading `network-instance`.
- [ ] `internal/core/report/report.go` and `internal/component/plugin/server/dispatch_report.go` - Deduplicates warnings by `warningKey{source, code, subject}` with no `network-instance` field and enforces only a flat per-plugin raise rate limit.
- [ ] `internal/core/bgp/ribevents/ribevents.go` - Carries BGP-RIB `BestChange`, `ReplayRequest`, `ReplayComplete`, validation, recovery, and selection-deferral events without a `network-instance` field.
- [ ] `internal/component/bgp/importobserve/receive.go` - `importobserve.Session` carries `Address`, `Name`, `Owner`, `Connection`, and `AS` without `NetworkInstance`.
- [ ] `internal/core/source/registry.go` - `Registry.peerIdx` maps bare `netip.Addr` to `SourceID`, aliasing identical peer IPs in different VRFs onto one `SourceID`.
- [ ] `internal/core/locatororigin/index.go` - `Index` keys snapshots by `source` string and resolves `Resolve(sid netip.Addr)` globally without network-instance scoping.
- [ ] `internal/core/badpacket/badpacket.go` - `PacketRecord` records `Protocol` and `Peer` without `NetworkInstance`.
- [ ] `internal/component/bgp/plugins/cmd/announce/announce.go` - Global `Registry` tracks on-demand announcements without network-instance scoping.
- [ ] `internal/component/bgp/transaction/commit_manager.go` and `internal/component/bgp/plugins/cmd/commit/commit.go` - `CommitManager` stores open named commits in `map[string]*Transaction` with no network-instance scope.
- [ ] `internal/component/plugin/server/source_policy.go` - `SourcePolicyOwner` coordinates prepare/apply/abort/finalize over `rpc.SourcePolicyIdentity` without a `network-instance` scope.
- [ ] `internal/component/plugin/yang/ze-plugin-conf.yang` - `bus > endpoint` supports `internal`, `external`, `encoding`, `delivery-queue-max`, `rib`, and `participant-bus`, with no `network-instance` leaf.
- [ ] `internal/component/bgp/yang/ze-bgp-conf.yang` - Declares `container bgp` inline rather than referencing a reusable grouping; `/network/instance` (`internal/plugins/networkinstance/yang/ze-network-instance-conf.yang`) has no `bgp` container augment.

**Behavior to preserve:**
- Default-instance wire messages remain byte-identical to `TestDefaultInstanceKeepsItsBytes` (in both `plugin/server` and `bgp/server`) when `network-instance` is omitted or `default`.
- `DirectBridge` hot paths add zero heap allocations per call/event.
- Single-name process management in `ProcessManager`, startup tiers, restart controllers, TLS connect-back tokens, `loadedPlugins`, and config-transaction participants (no `(instance, name)` composite process keys, no `declares-only` ghost copies).
- Internal and forked external plugins observe identical semantics for every RPC, callback, filter, capability, and event.
- Unmodified external plugins and ExaBGP scripts require zero code changes to run in `default` or in a VRF-pinned `bus { endpoint <name> { network-instance <vrf>; } }` block.

**Behavior to change:**
- Add optional `network-instance` (`omitempty`, absent = `default`, explicit empty `""` refused) to all BGP plugin wire RPCs, `DirectBridge` slots, `StructuredEvent`, and JSON/text BGP event formatters.
- Scope daemon, plugin-server, and core peer/route/report structures by `network-instance` so overlapping peer IP addresses (such as `192.0.2.2` in `default` and `red`) never collide.
- Add `network-instance` pinning to `bus > endpoint` for external/ExaBGP endpoints with automatic daemon-side filtering and stamping.
- Refactor `ze-bgp-conf.yang` into shared YANG grouping(s) used by both top-level `bgp` and `/network/instance/*/bgp` (and plan BGP sub-plugin augments).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Network instance registry and YANG types | `internal/core/networkinstance/registry.go`, `internal/component/config/yang/coreyang/ze-types.yang` (`network-instance-name`) | Validates and tracks configured network instances (`default` + named VRFs) and provides shared `zt:network-instance-name` | Extends: reuses `networkinstance.DefaultName`, `zt:network-instance-name`, and reference validation for `bus > endpoint > network-instance` and wire normalization |
| Wildcard network-instance config roots | `internal/component/config/declared_root.go` (`DeclaredRootEntries`) | Expands `network/instance/*/<block>` into per-instance `ConfigSection` and `ConfigOperation` entries | Does not apply (reused directly): `ze-bgp-conf` augment at `/network/instance/*/bgp` plugs straight into `DeclaredRootEntries` |
| `DirectBridge` and `rpc` wire types | `pkg/plugin/rpc/bridge.go`, `pkg/plugin/rpc/types.go`, `pkg/plugin/rpc/filter_slot.go`, `selected.go`, `selected_refresh.go`, `peer_ready.go`, `report.go` | Shared typed in-process fast path and JSON wire codec for all plugin RPCs and events | Extends: adds optional `NetworkInstance` (`json:"network-instance,omitempty"`) to existing structs and `DirectBridge` slots instead of creating parallel VRF RPC methods |
| Compiled bus `DeliveryGraph` and `Dissemination` | `internal/component/plugin/server/delivery_graph.go`, `dissemination.go` | Compiles participant bus rules and peer dissemination ownership once per config generation | Extends: keys peers by `peerKey{instance, addr}` and scopes source/destination matching to the same network instance |
| `CapabilityInjector` | `internal/component/plugin/registration.go` (`CapabilityInjector`) | Stores global and per-selector OPEN capabilities with atomic whole-candidate reload replace | Extends: scopes global and per-selector capability maps by `network-instance` and preserves atomic reload replacement |
| `FilterInsertions` | `internal/component/bgp/config/filter_insertion.go`, `internal/component/plugin/registry/filter_insertion.go` | Inserts plugin-declared filter chain members based on peer/group config and session facts | Extends: evaluates insertions per VRF `bgpTree` with per-VRF `any-peer` and active-plugin checks |
| Exclusive claims | `internal/component/plugin/server/startup_claims.go` | Advertises Stage-2 flat claim tokens across the daemon | Replaces flat Stage-2-only map with per-instance claim state supporting dynamic runtime claim updates/retractions while preserving Stage-2 bootstrap delivery |
| Operational report bus | `internal/core/report/report.go`, `internal/component/plugin/server/dispatch_report.go` | Deduplicates warnings on `(source, code, subject)` and rate-limits plugin `report-issue` raises | Extends: includes `network-instance` in `warningKey` and `Issue` (`omitempty`) and enforces per-instance fairness quota |
| Shared peer/route registries | `internal/core/source/registry.go`, `internal/core/bgp/ribevents/`, `internal/core/locatororigin/`, `internal/core/badpacket/`, `internal/component/bgp/importobserve/`, `internal/component/bgp/transaction/`, `internal/component/bgp/plugins/cmd/announce/` | Global in-daemon indexes and event types for BGP peer sources, RIB changes, SRv6 locators, bad wire frames, pre-import observations, commits, and on-demand announcements | Extends: adds `network-instance` dimension to each key/payload so overlapping VRF peers and prefixes never alias |
| Static VRF YANG grouping pattern | `internal/plugins/static/yang/ze-static-conf.yang` | Defines reusable `grouping static-routes` and augments `/network-instance:network/network-instance:instance` | Extends (follows exact pattern): applies the same grouping-and-augment structure to `ze-bgp-conf.yang` |

## Design documents

To be derived and checked during DESIGN via `./le spec design documents spec plan/post-release/features/spec-vrf-4e-1-bgp-vrf-foundation.md`.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `plan/records/ruling-vrf-single-process-protocols.md` | What Option B2 states | Owner ruling | "BGP plugin RPCs, `DirectBridge` slots, `StructuredEvent`, `DeliveryGraph`, `Dissemination`, `CapabilityInjector`, `FilterInsertions`, `Claims`, and `report` carry an optional `network-instance` field (`omitempty`, absent meaning `default`, preserving byte-identical default-instance messages and zero added allocations on `DirectBridge`)." | agrees | Directly implements the Option B2 wire, bridge, daemon-registry, VRF-pinned endpoint, and YANG foundation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/yang` | "When the same YANG structure or type is needed in two places, factor it into a reusable grouping or typedef and reach it through YANG import (uses / type) rather than defining the same YANG twice." | agrees | Extracts `ze-bgp-conf.yang` into reusable grouping(s) used by both top-level `container bgp` and `/network/instance/*/bgp` |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "The dissemination role graph is compiled once per input generation (the published node set, the central bus configuration and the endpoint declarations) and shared by every per-peer resolution" | agrees | Preserves single-compile-per-generation role graph while keying peers by `(network-instance, addr)` |
| `docs/architecture/exabgp-bridge.md` | Design decisions | VRF-pinned ExaBGP endpoints | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper; the bridge config section and the internal bridge mode do not exist" | agrees | ExaBGP scripts pin to a VRF through the standard `bus { endpoint <name> { network-instance <vrf>; external { run ...; } } }` block with no bridge-specific config root |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- **Configuration**: Top-level `bgp { ... }`, VRF `network { instance <vrf> { bgp { ... } } }`, and `bus { endpoint <name> { network-instance <vrf>; external { run ...; } } }` parsed by `internal/component/config`.
- **Engine-to-plugin**: Peer events (UPDATE, state, OPEN, refresh, filtered), `filter-update`, `validate-open`, `peer-ready`, and `source-policy` callbacks originating from the BGP engine/server.
- **Plugin-to-engine**: `update-route`, `forward-cached`, `release-cached`, `relay-stored-route`, `select-routes`, `select-refresh`, `inject-wire-route`, `route-metrics`, `batch-validate`, `emit-event`, `dispatch-command`, `dispatch-command-args`, `declare-capabilities`, and `report-issue` RPCs from internal (`DirectBridge`) or external (TLS framed RPC) plugins.

### Transformation Path
1. **Wire normalization**: On every inbound wire RPC, an absent `network-instance` decodes to `default`, a non-empty string names that VRF, and an explicit empty string (`""`) is refused with an operator error. On every outbound wire RPC/event for `default`, `network-instance` is omitted (`omitempty` / zero value) so bytes match `TestDefaultInstanceKeepsItsBytes`.
2. **VRF-pinned external endpoint boundary (`plugin/server`)**: For an endpoint configured with `bus { endpoint <name> { network-instance <vrf>; external { ... } } }`:
   - Outbound (engine → plugin): `DeliveryGraph` delivers only events belonging to `<vrf>` to `<name>`, and the server strips/omits `network-instance` on the formatted event wire for VRF-unaware pinned endpoints so unmodified external plugins and ExaBGP scripts see standard BGP event syntax.
   - Inbound (plugin → engine): Any route update, capability declaration, OPEN validation, command dispatch, or issue report arriving from `<name>` with absent `network-instance` is automatically stamped by the daemon with `<vrf>`; any inbound request from `<name>` explicitly naming a different VRF is refused fail-closed.
3. **VRF-aware built-in plugin boundary (`DirectBridge` & forked RPC)**: A single built-in plugin process receives events and callbacks carrying `NetworkInstance` (`""` for `default`, or `<vrf>` for a named VRF) and replies with the matching `NetworkInstance`, routed through `DeliveryGraph` (`peerKey{instance, addr}`), `Dissemination`, `CapabilityInjector`, `Coordinator`, `source.DefaultRegistry`, `report`, `ribevents`, `importobserve`, `locatororigin`, `badpacket`, `cmd/announce`, `CommitManager`, and `SourcePolicy`.
4. **YANG schema**: Top-level `bgp` and `/network/instance/*/bgp` instantiate the same `ze-bgp-conf` grouping(s) and feed per-VRF config trees into `FilterInsertions` and `DeclaredRootEntries`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ Internal Plugin | `DirectBridge` typed slots carrying `NetworkInstance string` (`""` = `default`), zero added allocations | No |
| Engine ↔ Forked / External Plugin | Newline-framed YANG RPC JSON and BGP JSON/text/base64 event streams with optional `network-instance` (`omitempty`) | No |
| Engine ↔ VRF-Pinned ExaBGP / External Script | Daemon-side event filtering and inbound `network-instance` stamping in `plugin/server`; script wire bytes stay standard | No |
| Plugin Server ↔ Core Registries (`report`, `source`, `ribevents`, `locatororigin`, `badpacket`) | Typed Go value fields carrying `NetworkInstance` (`""` or `"default"` normalized consistently) | No |
| YANG Schema ↔ Config Validation & Editor | Shared `ze-bgp-conf` grouping under top-level `bgp` and `/network/instance/*/bgp`, plus `bus > endpoint > network-instance` | No |

### Changed-Wire Census

This spec adds an optional `network-instance` field (`omitempty`, absent = `default`) to BGP plugin RPCs, callbacks, `StructuredEvent`, BGP JSON/text events, and `ribevents`. Every default-instance writer omits the field; every reader treats absent as `default` and refuses explicit empty `""`. Detailed symbol-by-symbol search across all Go, YANG, and external/ExaBGP consumers will be completed during DESIGN.

**Search evidence:** Preliminary inspection of `pkg/plugin/rpc/{types,bridge,filter_slot,selected,selected_refresh,peer_ready,report}.go`, `internal/component/bgp/format/text_json.go`, `internal/core/bgp/ribevents/ribevents.go`, and `internal/component/plugin/yang/ze-plugin-conf.yang`; exhaustive grep across `pkg/`, `internal/`, `test/`, and `docs/` owed in DESIGN.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| BGP plugin engine RPCs (`update-route`, `forward-cached`, `release-cached`, `relay-stored-route`, `select-routes`, `select-refresh`, `inject-wire-route`, `route-metrics`, `batch-validate`, `emit-event`, `dispatch-command`, `dispatch-command-args`, `declare-capabilities`, `report-issue`) | writer & reader | `pkg/plugin/rpc/`, `pkg/plugin/sdk/`, `internal/component/plugin/server/`, `internal/core/ipc/yang/ze-plugin-engine.yang` | Read `pkg/plugin/rpc/types.go`, `selected.go`, `selected_refresh.go`, `report.go`, `sdk_engine.go` | Add optional `network-instance` (`omitempty`); absent = `default`; explicit `""` refused; default-instance bytes preserved (`TestDefaultInstanceKeepsItsBytes`) |
| BGP plugin callbacks (`filter-update`, `validate-open`, `peer-ready`, `source-policy`) | writer & reader | `pkg/plugin/rpc/`, `pkg/plugin/sdk/`, `internal/component/plugin/server/`, `internal/component/bgp/policychain/`, `internal/core/ipc/yang/ze-plugin-callback.yang` | Read `pkg/plugin/rpc/types.go`, `filter_slot.go`, `peer_ready.go`, `source_policy.go` | Add optional `network-instance` (`omitempty`); absent = `default`; explicit `""` refused; zero-alloc `FilterRoute` accessor on `DirectBridge` |
| BGP events (`StructuredEvent`, JSON, text, base64) and `ribevents` | writer & reader | `pkg/plugin/rpc/bridge.go`, `internal/component/bgp/format/`, `internal/component/bgp/server/`, `internal/core/bgp/ribevents/`, `internal/exabgp/bridge/` | Read `bridge.go`, `text_json.go`, `default_instance_bytes_test.go`, `ribevents.go` | Add optional `network-instance` (`omitempty`); omit for `default` and for VRF-pinned external/ExaBGP scripts; reset in `PutStructuredEvent` |
| External third-party plugins and ExaBGP scripts (outside repo) | reader & writer | Third-party processes spawned via `bus { endpoint <name> { external { run ...; } } }` | `ai/doors/system.md`, `docs/architecture/exabgp-bridge.md` | Fully preserved without modification: `default` bytes unchanged; VRF-pinned endpoints receive filtered `<vrf>` events and have inbound requests stamped with `<vrf>` |

### Integration Points
- `internal/component/plugin/yang/ze-plugin-conf.yang` — `bus > endpoint > network-instance` leaf (type `zt:network-instance-name`) with validation refusing pinning on built-in `internal` multi-VRF endpoints and refusing references to undeclared network instances.
- `internal/component/bgp/yang/ze-bgp-conf.yang` and BGP sub-plugin `yang/` modules — shared grouping(s) and `/network/instance/*/bgp` augment registered via `init()` and verified by `./le yang duplicates check`.
- `internal/core/ipc/yang/ze-plugin-engine.yang` and `ze-plugin-callback.yang` — document optional `network-instance` leaves on the updated RPC definitions.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | |
| No unintended coupling (components stay isolated) | No | |
| No duplicated functionality (extends existing, does not recreate) | No | |
| Zero-copy preserved where applicable (refs, not copies) | No | |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `spec-vrf-4e-0-unwind-plugin-copies.md` has landed so `ProcessManager`, startup, restart, TLS tokens, `loadedPlugins`, and `config/transaction` are single-name before `4e-1` starts | Dependency order established in Option B2 plan | `4e-1` would collide with dead `instancekey` signatures | Verify `4e-0` closed before claiming `4e-1` | unvalidated |
| A-2 | Default-instance empty-string representation (`""` in Go structs, `omitempty` on JSON wire) preserves 0 allocations on `DirectBridge` and exact wire bytes on JSON/text | `StructuredEvent` pooling in `pkg/plugin/rpc/bridge.go` and `TestDefaultInstanceKeepsItsBytes` | Pointer `*string` fields would allocate on named VRFs or break struct zero-check | `DirectBridge` alloc benchmark (`0 allocs/op` delta) and `TestDefaultInstanceKeepsItsBytes` | unvalidated |
| A-3 | Distinguishing absent vs explicit-empty `network-instance: ""` on JSON decode can be done cleanly at wire decode boundaries without allocating on `DirectBridge` | `pkg/plugin/rpc` JSON unmarshal paths vs typed `DirectBridge` handlers | Could silently accept `"network-instance": ""` as `default` if naive `string` field used without raw/custom check | Explicit negative decode tests for `"network-instance": ""` on every updated RPC | unvalidated |
| A-4 | Unmodified ExaBGP scripts pinned via `bus { endpoint <name> { network-instance red; external { run "ze exabgp plugin ..."; } } }` require no ExaBGP wrapper wire changes when `plugin/server` filters outbound events to `red` and stamps inbound requests with `red` | `docs/architecture/exabgp-bridge.md` and `internal/component/plugin/server/` dispatch architecture | Would need minimal pass-through adjustment in `internal/exabgp/bridge` if any command inspects raw peer path | Functional/unit test running an unmodified ExaBGP script pinned to `red` | unvalidated |
| A-5 | `ze-bgp-conf.yang` can be factored into shared YANG grouping(s) used by both top-level `bgp` and `/network/instance/*/bgp`, and BGP sub-plugin augments can target the appropriate per-VRF vs router-global paths without violating `./le yang duplicates check` or goyang augment/leafref rules | `internal/plugins/static/yang/ze-static-conf.yang` pattern and 21 `augment "/bgp:bgp..."` modules found by grep | Leafrefs or `ze:reference` paths inside `ze-bgp-conf` or sub-plugin augments may require relative paths or grouping-level refinement | YANG compiler generation (`go generate`), `./le yang duplicates check`, and schema validation unit tests | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Adding `NetworkInstance` to `StructuredEvent` or `DirectBridge` method signatures leaks a non-zero value across `sync.Pool` reuse or adds heap allocations | `TestDefaultInstanceKeepsItsBytes` fails, cross-VRF event leaks instance name, or `DirectBridge` benchmark shows `+1 allocs/op` | Clear `NetworkInstance` in `PutStructuredEvent`, pass `string` by value on `DirectBridge` slots, and gate with an allocation benchmark test |
| R-2 | Forked external plugins diverge from `DirectBridge` internal plugins on one or more of the 17+ updated RPC/callback types | Parity test passes internal and fails under `registry.WrapRunnerForTest` (forced JSON RPC) | Run every new wire-contract test on both `DirectBridge` and forced-socket RPC via `registry.WrapRunnerForTest` |
| R-3 | Overlapping peer IP `192.0.2.2` in `default` and `red` collides in a missed flat map (e.g., `DeliveryGraph.pathToAddr`, `CapabilityInjector.peerByCode`, `source.peerIdx`, `report.warningKey`, `CommitManager`, or `cmd/announce`) | Two-VRF overlapping-IP test shows wrong peer, merged capabilities, overwritten warning, or shared `SourceID` | Dedicated overlapping-IP (`192.0.2.2` in `default` and `red`) isolation tests covering every single registry listed in Pillar 2 |
| R-4 | A VRF-pinned external endpoint sends an explicit `network-instance` targeting another VRF (e.g. `blue` from an endpoint pinned to `red`), attempting cross-VRF privilege escalation | Security test succeeds instead of refusing | Enforce fail-closed pinning in `plugin/server`: absent is stamped with pinned VRF, matching pinned VRF is accepted, any other VRF is refused with an operator error |
| R-5 | Noisy VRF exhausts global report-bus warning slots and starves `default` or other VRFs | Warning-quota test evicts `default` warnings under `red` flood | Enforce per-instance fairness quota in `report` / `pluginReportRate` alongside existing per-plugin raise bounds |
| R-6 | Sub-plugin YANG augments on `/bgp:bgp/...` (21 modules) create relative-path or leafref failures when instantiated under `/network/instance/*/bgp` | `go generate ./internal/component/config/yang` or `./le yang duplicates check` fails | Audit all 21 augmenting modules during DESIGN, separate router-global augments (RPKI servers, BMP collectors, LS-export, EPE) from per-VRF peer/group/container augments, and verify with compiled YANG tests |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Default-instance BGP plugin wire compatibility, `DirectBridge` zero-alloc throughput, YANG schema compilation, forked plugin parity, or VRF isolation between overlapping peers |
| How is it reverted? | Clean rollback of `4e-1` commits before any `4e-2+` multi-VRF reactor/plugin work consumes the new fields; default-instance wire bytes remain unchanged throughout |
| Who else touches this path? | `spec-vrf-4e-0-unwind-plugin-copies.md` (prerequisite); `4e-2+` specs (multi-VRF BGP reactor, `bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`, `bgp-rs`, `bgp-rr`, filters) will build directly on `4e-1` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `bus { endpoint <name> { network-instance red; external { ... } } }` config | → | YANG validation, `DeliveryGraph` pinning, outbound event filtering, inbound VRF stamping | `TestVRFPinnedExternalEndpointWiring` (finalized in DESIGN) |
| `network { instance red { bgp { ... } } }` config | → | Shared `ze-bgp-conf` YANG grouping, `DeclaredRootEntries`, per-VRF `FilterInsertions` | `TestNetworkInstanceBGPYANGGroupingWiring` (finalized in DESIGN) |
| Internal (`DirectBridge`) and forked (JSON RPC) BGP RPCs with `network-instance` | → | `pkg/plugin/rpc`, `pkg/plugin/sdk`, `plugin/server` dispatch, `Coordinator` | `TestBGPVRFWireAndBridgeParityWiring` (finalized in DESIGN) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Default-instance BGP plugin handshake, events (JSON, text, `StructuredEvent`), filter calls, capabilities, route updates, commits, and issue reports | `TestDefaultInstanceKeepsItsBytes` in both `internal/component/plugin/server` and `internal/component/bgp/server` pass unchanged; no `network-instance` key appears on any default-instance wire frame | None; default-instance wire bytes must be 100% preserved |
| AC-2 | Hot-path `DirectBridge` benchmark for `StructuredEvent` delivery, `FilterSlot`, `ForwardCached`, `SelectRoutes`, and `UpdateRouteSel` | Zero added heap allocations (`0 allocs/op` delta) compared to pre-`4e-1` baseline; `PutStructuredEvent` clears `NetworkInstance` before pooling | None; hot-path allocation regression is forbidden by `ai/rules/performance.md` |
| AC-3 | Every updated BGP wire RPC and callback (`StructuredEvent`, `FilterUpdateInput`/`FilterRoute`, `ValidateOpenInput`, `PeerReadyInput`, `CapabilityDecl`, `ForwardCachedInput`, `ReleaseCachedInput`, `RelayStoredRouteInput`, `SelectRoutesInput`, `SelectRefreshInput`, `UpdateRouteInput`, `InjectWireRouteInput`, `RouteMetricsInput`, `BatchValidateInput`/`ValidationDecision`, `EmitEventInput`, `DispatchCommandInput`/`DispatchCommandArgsInput`, `ReportIssueInput`, `SourcePolicyIdentity`) invoked both over `DirectBridge` and forced JSON RPC (`WrapRunnerForTest`) | Internal and forked transports produce identical behavior for `default` and named VRFs; absent `network-instance` decodes as `default`; explicit empty `"network-instance": ""` is refused | None; every listed carrier must pass both internal and forked parity tests |
| AC-4 | Two overlapping peers at `192.0.2.2` configured simultaneously in `default` and in VRF `red` | `DeliveryGraph`, `Dissemination`, `CapabilityInjector` (including atomic reload replace), `FilterInsertions` (including `any-peer`), `ExclusiveClaims` (including dynamic retraction), `Coordinator`, `report` (`warningKey` + per-instance quota), `ribevents`, `importobserve`, `source.DefaultRegistry`, `locatororigin`, `badpacket`, `cmd/announce`, `CommitManager`, and `SourcePolicy` keep `default/192.0.2.2` and `red/192.0.2.2` completely isolated with zero aliasing, overwrite, or cross-VRF leakage | None; every listed daemon/core structure must have an overlapping-IP isolation test |
| AC-5 | Unmodified external plugin or ExaBGP script configured under `bus { endpoint exabgp-red { network-instance red; external { run ...; } } }` | ProcessManager tracks one single-name process `exabgp-red` with zero `declares-only` ghost copies; daemon delivers only `red` events (in standard format with no extra VRF field breaking VRF-unaware scripts), stamps inbound routes/commands/capabilities/OPEN-validations/reports from `exabgp-red` with `red`, and refuses any inbound payload explicitly naming another VRF; configuring `network-instance` on a built-in `internal` endpoint or naming an undeclared VRF is refused with an operator error and fix | None; unmodified ExaBGP scripts must work in `red` with zero script edits |
| AC-6 | Configuration containing both top-level `bgp { ... }` and `network { instance red { bgp { ... } } }` | Compiles, validates, parses, and serializes cleanly via shared `ze-bgp-conf` YANG grouping(s); `./le yang duplicates check` reports zero duplicate declarations; per-VRF BGP sub-plugin augments resolve cleanly under `/network/instance/*/bgp` | Sub-plugin blocks explicitly classified as router-global (e.g., RPKI RTR cache servers, BMP collectors, BGP-LS export, EPE) remain under top-level `bgp` only, documented in DESIGN |
| AC-7 | `SourcePolicy` import-policy reload on a peer in VRF `red` while a peer with the same IP `192.0.2.2` runs in `default` | `SourcePolicyIdentity` scopes prepare/apply/abort/finalize to `red/192.0.2.2`, draining and settling only `red` sources in the single multi-VRF owner plugin without disrupting `default/192.0.2.2` | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures BGP peers with the same IP `192.0.2.2` in `default` and in `network instance red bgp` | `ze-bgp-conf` shared grouping → `config` validation → `DeliveryGraph` (`peerKey{instance, addr}`), `CapabilityInjector`, `FilterInsertions`, `source.DefaultRegistry`, `report` | `TestOverlappingPeerIsolationAcrossVRFs` |
| 2 | Attaches an unmodified ExaBGP script to VRF `red` via `bus { endpoint exabgp-red { network-instance red; external { run ...; } } }` | `ze-plugin-conf` validation → single-name `ProcessManager` → `plugin/server` event filter & inbound VRF stamper → `Coordinator` | `TestUnmodifiedExaBGPScriptPinnedToVRF` and functional `.ci` test |
| 3 | Runs a built-in or third-party VRF-aware BGP plugin both in-process (`DirectBridge`) and forked (`process separate`) | `pkg/plugin/sdk` ↔ `DirectBridge` / TLS RPC ↔ `plugin/server` ↔ `Coordinator` with `network-instance` | `TestBGPVRFWireAndBridgeParity` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestDefaultInstanceKeepsItsBytes` (`plugin/server` & `bgp/server`) | AC-1: default-instance JSON, text, and `StructuredEvent` wire bytes unchanged | |
| `BenchmarkDirectBridgeVRFZeroAlloc` (`pkg/plugin/rpc`) | AC-2: zero added heap allocations on `DirectBridge` hot paths and `PutStructuredEvent` reset | |
| `TestRPCNetworkInstanceWireCodecAndRejectEmpty` (`pkg/plugin/rpc`) | AC-3: absent=`default`, named=`red`, explicit `""` refused across all 17+ RPC/callback types | |
| `TestBGPVRFWireAndBridgeParity` (`internal/component/plugin/server`) | AC-3: internal `DirectBridge` and forked `WrapRunnerForTest` RPC parity | |
| `TestDeliveryGraphAndDisseminationOverlappingIP` (`internal/component/plugin/server`) | AC-4: `192.0.2.2` in `default` and `red` isolated in `DeliveryGraph` and `Dissemination` | |
| `TestCapabilityInjectorPerInstanceAndReloadReplace` (`internal/component/plugin`) | AC-4: per-VRF global/peer caps and atomic reload replacement | |
| `TestFilterInsertionsPerVRFTreeAndAnyPeer` (`internal/component/bgp/config`) | AC-4: per-VRF `bgpTree` insertions; `any-peer` in `red` does not leak into `default` | |
| `TestExclusiveClaimsPerInstanceAndDynamicRetraction` (`internal/component/plugin/server`) | AC-4: per-VRF exclusive claims and dynamic retraction without flat Stage-2 leakage | |
| `TestReportWarningKeyAndPerInstanceQuota` (`internal/core/report` & `plugin/server`) | AC-4: `warningKey` includes `network-instance`; VRF warning flood cannot starve `default` | |
| `TestCoreRegistriesOverlappingIP` (`source`, `ribevents`, `importobserve`, `locatororigin`, `badpacket`, `cmd/announce`, `transaction`) | AC-4: `192.0.2.2` in `default` and `red` isolated across every core/BGP registry | |
| `TestSourcePolicyPerVRFDrainIsolation` (`internal/component/plugin/server`) | AC-7: `SourcePolicyIdentity` drains/settles only `red` sources | |
| `TestVRFPinnedExternalEndpointFilteringAndStamping` (`internal/component/plugin/server`) | AC-5: outbound filtering, inbound VRF stamping, cross-VRF mismatch refusal, single-name process, refusal on `internal` endpoints | |
| `TestBGPYANGGroupingTopLevelAndNetworkInstance` (`internal/component/bgp/yang` & `internal/component/config`) | AC-6: shared grouping validates under both `/bgp` and `/network/instance/*/bgp` with zero YANG duplicates | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Per-instance report warning quota (in `report` / `dispatch_report.go`) | To be fixed in DESIGN (1..maxWarningCap) | max quota | 0 | max + 1 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `vrf-pinned-external-endpoint` | `test/plugin/vrf-pinned-external-endpoint.ci` | Unmodified external plugin / ExaBGP script pinned via `bus { endpoint <name> { network-instance red; external { ... } } }` receives `red` events and originates into `red` without touching `default` | |
| `vrf-bgp-yang-config-validate` | `test/plugin/vrf-bgp-yang-config-validate.ci` | `ze config validate` accepts valid `network { instance red { bgp { ... } } }` and refuses invalid `bus > endpoint > network-instance` (undeclared VRF, `internal` endpoint) with exact fix | |

### Interop Tests (Scope: protocol)
N/A in `4e-1` — this spec builds the wire/server/bridge/YANG foundation without yet opening VRF TCP sessions in the BGP reactor; real peer-to-peer VRF BGP interop scenarios land in `4e-2+` once the multi-VRF BGP reactor connects sockets inside Linux VRFs.

## Subsystems changed
- `pkg/plugin/rpc` - add optional `NetworkInstance` (`json:"network-instance,omitempty"`) across BGP RPC inputs, callbacks, `StructuredEvent`, `FilterRoute`, `DirectBridge` slots, and explicit-empty decode rejection
- `pkg/plugin/sdk` - thread optional `NetworkInstance` through SDK engine methods and callback wrappers preserving internal/forked parity and zero-alloc `DirectBridge` paths
- `internal/core/ipc/yang` - add optional `network-instance` leaves to BGP plugin RPCs in `ze-plugin-engine.yang` and `ze-plugin-callback.yang`
- `internal/core/report` - add `NetworkInstance` to `Issue` (`omitempty`) and `warningKey`, plus per-instance warning quota enforcement
- `internal/core/bgp/ribevents` - add optional `NetworkInstance` (`omitempty`) to BGP-RIB best-change, replay, validation, recovery, and selection-deferral events
- `internal/core/source` - key peer `SourceID` reverse index `peerIdx` by `(network-instance, ip)`
- `internal/core/locatororigin` - scope SRv6 locator-originator snapshots and lookups by `network-instance`
- `internal/core/badpacket` - add optional `NetworkInstance` (`omitempty`) to `PacketRecord`
- `internal/component/plugin` - scope `CapabilityInjector` (global, per-peer, atomic reload replace) and `Coordinator` routing by `network-instance`
- `internal/component/plugin/registry` - support per-VRF active-plugin checks for `FilterInsertions` and VRF-pinned endpoint metadata
- `internal/component/plugin/server` - scope `DeliveryGraph` (`peerKey{instance, addr}`), `Dissemination`, `ExclusiveClaims` (per-instance + dynamic retraction), `dispatch_report` (per-instance quota), `SourcePolicy`, and implement VRF-pinned external endpoint event filtering and inbound VRF stamping
- `internal/component/plugin/yang` - add `network-instance` leaf (type `zt:network-instance-name`) to `bus > endpoint` in `ze-plugin-conf.yang`
- `internal/component/bgp/format` - emit optional `network-instance` in JSON and text BGP event formatters for non-default instances only (preserving `TestDefaultInstanceKeepsItsBytes`)
- `internal/component/bgp/server` - thread `PeerInfo.NetworkInstance` into `StructuredEvent` and formatted event dispatch while stripping/omitting for VRF-pinned VRF-unaware external endpoints
- `internal/component/bgp/config` - evaluate `FilterInsertions` (including `any-peer`) per VRF `bgpTree` and validate `network/instance/*/bgp` config resolution
- `internal/component/bgp/importobserve` - add `NetworkInstance` to `importobserve.Session`
- `internal/component/bgp/transaction` - scope `CommitManager` open named commits by `network-instance`
- `internal/component/bgp/plugins/cmd/announce` - scope tracked on-demand origination registry by `network-instance`
- `internal/component/bgp/plugins/cmd/commit` - thread `network-instance` through named commit commands
- `internal/component/bgp/yang` - extract shared BGP YANG grouping(s) in `ze-bgp-conf.yang` and augment `/network-instance:network/network-instance:instance` with `container bgp`
- `internal/component/bgp/plugins` - update per-VRF BGP sub-plugin YANG augments (from the 21 modules augmenting `/bgp:bgp/...`) to cover `/network-instance:network/network-instance:instance/bgp:bgp/...` where applicable

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/plugin/yang/ze-plugin-conf.yang` (`bus > endpoint > network-instance`), `internal/component/bgp/yang/ze-bgp-conf.yang` (shared grouping + `/network/instance/*/bgp`), `internal/core/ipc/yang/` (RPC leaves), and per-VRF BGP sub-plugin `yang/` augments |
| YANG validation constraints | Yes | `bus > endpoint > network-instance` uses `zt:network-instance-name` from `ze-types.yang`; shared BGP grouping preserves all existing native YANG constraints |
| YANG custom validators | Yes | Validate `bus > endpoint > network-instance` references a configured network instance (via `zt:network-instance-name` reference source) and refuse pinning on `internal` built-in multi-VRF endpoints |
| CLI commands/flags | No | No new top-level CLI commands in `4e-1`; existing `announce`/`commit` command handlers gain internal VRF scoping |
| CLI grammar (keyword before value) | N-A | No new CLI command grammar added |
| Editor autocomplete | Yes | Automatic via `zt:network-instance-name` reference source on `bus > endpoint > network-instance` and via shared YANG grouping under `network instance <name> bgp` |
| Functional test for new RPC/API | Yes | `test/plugin/vrf-pinned-external-endpoint.ci` and `test/plugin/vrf-bgp-yang-config-validate.ci` |
| Pipe completeness | N-A | No new command output surfaces added |
| Env var registration | No | No new environment variables |
| Doctor check for runtime dependencies | No | No new OS/kernel/socket dependencies (Linux VRF checks already live in `4a`/`4b`) |
| Doctor code per problem class | Yes | Verify refusal/warning codes for cross-VRF pinned endpoint mismatch and per-instance report-quota overflow during DESIGN |
| Prometheus counters/metrics | No | Existing plugin/report metrics unchanged in `4e-1`; per-VRF BGP session metrics belong to `4e-2+` |
| BGP family surface (new SAFI / capability / attribute) | No | No new address family, capability code, or path attribute |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | Check `features/` during DESIGN (`bus > endpoint > network-instance` and `/network/instance/*/bgp` schema surface) |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md` (`bus > endpoint > network-instance`, `network > instance > bgp` grouping) |
| 3 | CLI command added/changed? | No | No CLI command grammar changes in `4e-1` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/process-protocol.md`, `docs/architecture/api/ipc_protocol.md`, `docs/architecture/api/architecture.md` |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md`, `docs/architecture/plugin/plugin-system.md` |
| 6 | Has a user guide page? | Yes | `docs/guide/plugins.md`, `docs/architecture/exabgp-bridge.md` (VRF-pinned external/ExaBGP endpoints) |
| 7 | Wire format changed? | No | BGP RFC wire format unchanged; plugin RPC JSON/text/base64 updated under item 8 |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, `docs/plugin-development/README.md`, `ai/rules/plugins.md` if applicable |
| 9 | RFC behavior implemented, changed, or newly proven? | No | Foundation plumbing only; RFC 4364 L3VPN and multi-VRF BGP sessions land in `4e-2+` |
| 10 | Test infrastructure changed? | No | Uses existing `WrapRunnerForTest` and `.ci` runner |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Foundation prerequisite; operator-visible BGP-in-VRF capability lands in `4e-2` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/plugin/plugin-system.md`, `docs/architecture/api/architecture.md`, `docs/architecture/api/process-protocol.md`, `docs/architecture/bgp/README.md`, `docs/architecture/diagnostics/production-diagnostics.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No new plugin or event type name; existing payloads gain optional `network-instance` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derive via `./le spec citation anchors spec plan/post-release/features/spec-vrf-4e-1-bgp-vrf-foundation.md` during DESIGN |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Verify examples in `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, and `docs/guide/plugins.md` |

### Public Pages (BLOCKING when an operator sees the change)
To be populated during DESIGN starting from `./le doc pages list` over the changed directories and grepping `docs/` and `website/` for `network-instance`, `bus endpoint`, and `ExaBGP`.

| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | Pending DESIGN search | Pending DESIGN | |
| User documentation (`docs/guide/`, `docs/features/`) | Pending DESIGN search | Pending DESIGN | |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | Pending DESIGN search | Pending DESIGN | |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | Pending DESIGN search | Pending DESIGN | |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | Pending DESIGN search | Pending DESIGN | wiki sync |

## Design presentation

To be completed during DESIGN before moving to `ready`.

### What changes

Pending DESIGN.

### Before and after

Pending DESIGN.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Per-VRF copies of each built-in plugin (Option A) | Reversed by `plan/records/ruling-vrf-single-process-protocols.md`: PE scaling wall (650-2,600 processes, duplicated RPKI/IRR tables), breaks RFC 4364 L3VPN/EVPN cross-VRF attribute preservation, and requires composite `(instance, name)` plugin-host rewrite |
| Separate VRF RPC method names alongside existing BGP RPCs | Violates `ai/rules/no-layering.md` and doubles the plugin SDK/wire surface; optional `network-instance` (`omitempty`, absent = `default`) keeps one protocol with byte-identical default frames |
| Duplicate `ze-bgp-conf.yang` container under `/network/instance/*/bgp` | Forbidden by `docs/architecture/config/yang-config-design.md` (`## Design decisions`, 2026-12-21) and `./le yang duplicates check` |

### Documents departed from

Pending `./le spec design documents` during DESIGN.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Which BGP sub-plugin YANG augments belong under `/network/instance/*/bgp` vs top-level `/bgp` only (e.g., RPKI RTR servers, BMP collectors, BGP-LS export, EPE) | To be presented with concrete table in DESIGN | Pending DESIGN |
| C-2 | Whether a VRF-pinned external endpoint (`bus { endpoint x { network-instance red; } }`) may ever send an explicit `network-instance: red` (accepted as matching) or must omit it | (a) Accept absent or matching `red`, refuse any other VRF; (b) Refuse any explicit `network-instance` on a pinned endpoint | Pending DESIGN |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add `network-instance` leaf to `ze-plugin-conf.yang`, extract shared `ze-bgp-conf.yang` grouping and `/network/instance/*/bgp` augment, add `NetworkInstance` fields to `pkg/plugin/rpc` types and `DirectBridge` slots, and write failing wiring tests (`TestVRFPinnedExternalEndpointWiring`, `TestNetworkInstanceBGPYANGGroupingWiring`, `TestBGPVRFWireAndBridgeParityWiring`).
2. **Phase: Wire Contract, Formatters & `DirectBridge` Parity** -- implement optional `network-instance` (`omitempty`, explicit `""` refused) across all listed `pkg/plugin/rpc` structs, `DirectBridge` slots (`PutStructuredEvent` cleanup, zero-alloc benchmark), `pkg/plugin/sdk`, `internal/core/ipc/yang/`, `internal/component/bgp/format/`, and `internal/component/bgp/server/`; verify `TestDefaultInstanceKeepsItsBytes` stays green.
3. **Phase: VRF-Scoped Daemon & Core Registries** -- key `DeliveryGraph` by `peerKey{instance, addr}`, scope `Dissemination`, `CapabilityInjector` (including reload replace), `FilterInsertions` (per-VRF `bgpTree` and `any-peer`), `ExclusiveClaims` (per-instance + dynamic retraction), `Coordinator`, `report` (`warningKey` + per-instance quota), `ribevents`, `importobserve`, `source.DefaultRegistry`, `locatororigin`, `badpacket`, `cmd/announce`, `CommitManager`, and `SourcePolicy` by `network-instance`.
4. **Phase: VRF-Pinned External & ExaBGP Endpoints** -- implement `bus > endpoint > network-instance` validation (refuse undeclared VRF and `internal` endpoints), outbound `<vrf>` event filtering (omitting `network-instance` for VRF-unaware pinned scripts), inbound VRF stamping and mismatch refusal, and verify unmodified ExaBGP script end-to-end.
5. **Phase: BGP Sub-Plugin YANG Augments & Documentation** -- wire per-VRF sub-plugin YANG augments under `/network/instance/*/bgp`, verify `./le yang duplicates check` and generated YANG cache, and update all protocol, SDK, plugin, and config docs in the same diff.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-7 and every listed RPC/registry/YANG target is implemented and tested |
| Default-instance wire preservation | `TestDefaultInstanceKeepsItsBytes` passes without modification; explicit `""` is rejected everywhere |
| Zero-alloc `DirectBridge` | Benchmark confirms 0 added allocations and `PutStructuredEvent` resets `NetworkInstance` |
| Process-boundary parity | Every updated RPC/callback is tested on both `DirectBridge` and forced JSON RPC (`WrapRunnerForTest`) |
| Single-name process host preserved | Zero `(instance, name)` composite keys added to `ProcessManager`, startup, restart, TLS tokens, or commit participants; zero `declares-only` ghost copies |
| Overlapping IP isolation | `192.0.2.2` in `default` and `red` passes isolation tests across every Pillar 2 structure |
| YANG reuse | Zero duplicated YANG blocks (`./le yang duplicates check` clean) |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Default-instance byte baselines pass | Scoped `go test` on `internal/component/plugin/server` and `internal/component/bgp/server` |
| Zero-alloc `DirectBridge` benchmark | Scoped `go test -bench=BenchmarkDirectBridgeVRFZeroAlloc -benchmem ./pkg/plugin/rpc/` |
| Overlapping-IP and forked-parity unit tests pass | Scoped `./le test unit pkg` on all modified packages |
| YANG generation and duplicate check clean | `./le yang duplicates check` and `go generate ./internal/component/config/yang` |
| Functional tests pass | `./le test plugin` on `vrf-pinned-external-endpoint` and `vrf-bgp-yang-config-validate` |

### Security Review Checklist

| Check | What to look for |
|-------|------------------|
| Cross-VRF endpoint escape | A VRF-pinned external endpoint must never receive events from another VRF or inject routes/commands/capabilities/reports into another VRF (explicit mismatch refused fail-closed) |
| Explicit empty `network-instance: ""` | Refused on wire decode rather than silently defaulting or matching an empty map bucket |
| Report-bus starvation across VRFs | Per-instance warning quota prevents one VRF from evicting `default` or other VRFs' operational warnings |
| Unbounded `network-instance` string length on wire | Bound inbound `network-instance` wire strings to the YANG `network-instance-label` ceiling (15 chars / `default`) before map lookups or storage |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Optional `network-instance` (`omitempty`, absent = `default`) on existing BGP RPCs and `DirectBridge` slots | Separate VRF RPC methods or per-VRF plugin copies | Preserves byte-identical default-instance wire frames, zero added `DirectBridge` allocations, and single-process Option B2 architecture |
| Daemon-side VRF filtering and inbound stamping for `bus { endpoint <name> { network-instance <vrf>; external { ... } } }` | Requiring external/ExaBGP scripts to speak VRF-aware wire fields or spawning ghost `declares-only` copies | Unmodified ExaBGP scripts and third-party plugins run in any VRF with zero script edits and single-name `ProcessManager` |
| Shared `ze-bgp-conf.yang` grouping instantiated at `/bgp` and `/network/instance/*/bgp` | Copying BGP YANG definitions into `ze-network-instance-conf.yang` | Enforces single source of truth (`docs/architecture/config/yang-config-design.md`, 2026-12-21) and passes `./le yang duplicates check` |

## Known Limitations
- Multi-VRF BGP `Reactor` (VRF socket binding via `vrfnet`/`vrffollow`, per-VRF peer/listener tables, per-VRF router-id/local-as/timers, dynamic groups) and VRF-aware BGP plugins (`bgp-rib` with RFC 4364/EVPN RT import/export, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`, `bgp-role`, `bgp-rs`, `bgp-rr`, filters, capability plugins) are implemented in subsequent `4e-2+` specs.
- OSPF and IS-IS single-process VRF support are separate specs outside `4e-1`.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-7 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied: lint fixed rather than disabled, the focused check for the changed behavior run once with its OUTPUT PASTED, and any red named with the one-line reason it is scaffolding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N/A in `4e-1` — Scope: plugin; BGP VRF peer interop lands in `4e-2+`)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-vrf-4e-1-bgp-vrf-foundation.md` only, in the same `./le commit create` script (commit A preserves the spec in history)
