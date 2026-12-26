# Spec: BGP and Plugin-Host VRF Foundation (4e-1)

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P3 |
| Subsystem | bgp |
| Release reason | Post-release VRF support (Option B2): VRF-aware BGP wire/bridge contract, VRF-scoped daemon and server structures, VRF-pinned external/ExaBGP bus endpoints, and shared BGP YANG groupings |
| RFC gaps | - |
| Depends | spec-vrf-4e-0-unwind-plugin-copies.md (closed 2026-12-26; 9d6f1a7174) |
| Phase | 4e-1 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-26 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Under Option B2 (`plan/records/ruling-vrf-single-process-protocols.md`), every Ze built-in routing plugin (`bgp`, `bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`, `bgp-role`, `bgp-rs`, `bgp-rr`, BGP filter plugins, capability plugins, `ospf`, `isis`) runs as one VRF-aware process serving all configured network instances. `ProcessManager`, startup ordering, restart controllers, TLS connect-back tokens, `loadedPlugins`, and config-transaction participant identity remain strictly single-name (restored by `spec-vrf-4e-0-unwind-plugin-copies.md`).

Today, however, BGP's wire RPCs, `DirectBridge` hot-path slots, event formatters, daemon delivery/capability/claim/report structures, and BGP YANG schema assume a single flat address space: two peers with the same IP address (`192.0.2.2`) in `default` and in VRF `red` collide in `DeliveryGraph`, `Dissemination`, `CapabilityInjector`, `source.DefaultRegistry`, `report`, `importobserve`, `locatororigin`, `badpacket`, `cmd/announce`, and `CommitManager`. Moreover, there is no way for an operator to attach an unmodified VRF-unaware external plugin or ExaBGP script to a named VRF, and `ze-bgp-conf.yang` defines `container bgp` directly rather than through a shared YANG grouping usable under `/network/instance/*/bgp`.

This spec establishes the complete Option B2 foundation in four cohesive pillars, preparing the ground for the multi-VRF BGP reactor and BGP plugin implementations in `4e-2+`:

1. **Optional `network-instance` wire contract and `DirectBridge` slots**: Add optional `network-instance` (`omitempty`, absent = `default`, explicit empty string or `null` refused, bounded to `network-instance-label` 1..15 bytes) across all 22 BGP plugin wire RPC/callback carriers, `StructuredEvent`, JSON/text event formatters, `ribevents`, `filterapi`/`policychain`, and `DirectBridge` slots while preserving byte-identical default-instance wire frames (`TestDefaultInstanceKeepsItsBytes`) and zero added heap allocations on `DirectBridge`.
2. **VRF-scoped daemon, plugin-server, and core structures (single-name process management)**: Key all 15 peer-address and VRF-scoped daemon/core registries by `(network-instance, ...)` so overlapping IP addresses across VRFs are isolated end-to-end while process management stays strictly single-name.
3. **Explicit VRF-pinned external and ExaBGP endpoints**: Support `bus { endpoint <name> { network-instance <vrf>; external { run ...; } } }` with globally unique endpoint names and zero `declares-only` ghost copies, where the daemon pins all events, routes, OPEN validations, capability declarations, commands, and issue reports for that endpoint to `<vrf>` so unmodified external plugins and ExaBGP scripts operate transparently inside a VRF.
4. **Shared BGP YANG groupings (`A-5`)**: Factor `ze-bgp-conf.yang` into reusable `grouping bgp-instance-config` shared between top-level `bgp` and `/network/instance/*/bgp` without duplicating schema definitions (`4e-1` wraps top-level `bgp` in `grouping bgp-instance-config` and reuses the existing `grouping peer-fields` untouched without modifying or duplicating `grouping peer-fields`'s pre-existing `container bfd`, while moving that pre-existing `container bfd` into BFD's compound-gated augment remains owned by P1 `spec-yang-feature-opt-in-missing-build-refusal.md`), and update the per-VRF subset of the 21 BGP sub-plugin YANG modules augmenting `/bgp:bgp/...` (14 purely per-VRF, 3 split, 4 router-global only).

## Required Reading

### Architecture Docs
- [ ] `plan/records/ruling-vrf-single-process-protocols.md` - Option B2 owner ruling
  → Decision: One VRF-aware process per Ze built-in routing plugin; optional `network-instance` on BGP RPCs/events (absent = `default`); VRF-pinned external/ExaBGP endpoints via `bus { endpoint <name> { network-instance <vrf>; } }`; zero `(instance, name)` composite process keys and zero `declares-only` default copies.
  → Constraint: Default-instance wire messages must remain byte-identical and `DirectBridge` must add zero allocations.
- [ ] `ai/doors/system.md` - Public `pkg/` API contract, process boundary parity, and registration discipline
  → Constraint: `pkg/plugin/rpc` is public `pkg/` and cannot import `internal/`; every `DirectBridge` slot change must have exact wire RPC parity for forked plugins (`pkg/plugin/rpc`, `pkg/plugin/sdk`); every `pkg/` change must update `docs/architecture/api/process-protocol.md` and `docs/plugin-development/protocol.md` in the same diff.
- [ ] `docs/architecture/module-tiers.md` - Tier placement, compile-out, and schema-package import rules
  → Constraint: `ze-bgp-conf.yang` imports `ze-network-instance-conf` one-way (never the reverse) so `ze_bgp` compile-out stays intact; blank schema-to-schema Go imports are allowed by `./le arch tier check`.
- [ ] `docs/architecture/plugin/plugin-system.md` - Plugin registration, `network/instance/*/<block>` wildcard config roots, and `FilterInsertions`
  → Constraint: Single-process multi-VRF plugins receive per-VRF config sections through existing `config.DeclaredRootEntries`; external endpoints never inherit compiled-in registration defaults (`RunsExternalProgram`).
- [ ] `docs/architecture/api/process-protocol.md` and `docs/architecture/api/ipc_protocol.md` - 5-stage startup, `DirectBridge`, `StructuredEvent`, `source-policy`, `report-issue`, `DeliveryGraph`, `Dissemination`, `CapabilityInjector`, and event format
  → Constraint: Default-instance JSON/text/typed frames must match `TestDefaultInstanceKeepsItsBytes` (which uses `reflect.Value.IsZero()` on `StructuredEvent`); `PutStructuredEvent` must reset `NetworkInstance = ""` before returning pooled structs.
- [ ] `docs/architecture/api/architecture.md` - Bus participant model, `DeliveryGraph`, and `Dissemination` role graphs
  → Constraint: Compile role graphs once per input generation; never arbitrate roles via a central plugin list; preserve explicit `rib { to; from; }` bus controls.
- [ ] `docs/architecture/exabgp-bridge.md` - ExaBGP external bus endpoint wrapper and base64 `upd` framing
  → Decision: An ExaBGP script is an ordinary `bus { endpoint <name> { external { ... } } }` endpoint with no dedicated bridge config root; base64 `upd` format carries only BGP header + body with no VRF wrapper.
  → Constraint: Unmodified ExaBGP scripts pinned to a named VRF must receive standard JSON/text/base64 wire frames with `network-instance` omitted by the daemon.
- [ ] `docs/architecture/bgp/README.md`, `docs/architecture/wire/README.md`, `docs/architecture/wire/capabilities.md`, `docs/architecture/wire/nlri.md`, `docs/architecture/plugin/rib-storage-design.md` - BGP engine boundaries, `importobserve`, `ribevents`, `format`, `policychain`, and zero-copy hot paths
  → Constraint: Hot-path formatting (`fmtCache` in `bgp/server/events.go`) and `DirectBridge` delivery must preserve zero allocations on default and VRF paths; base64 `upd` framing stays unchanged.
- [ ] `docs/architecture/config/yang-config-design.md` and `docs/architecture/config/syntax.md` - YANG grouping reuse (`uses`/`import`), `augment`, `ze:first-pass`, and duplicate-declaration gate
  → Decision: Never duplicate the same YANG container, list, leaf, or typedef in two places (`docs/architecture/config/yang-config-design.md`, `## Design decisions`, 2026-12-21); factor shared groupings and reach them via `uses` / `import`.
  → Constraint: `./le yang duplicates check` refuses duplicated YANG blocks; `ze:first-pass` parses `bus` before `network { instance ... }`, so `parseSingleEndpointConfig` validates syntax and `internal` refusal while full `ValidateBusConfig` validates declared VRF references.
- [ ] `docs/architecture/api/capability-contract.md`, `docs/architecture/api/commands.md`, `docs/architecture/meta/role.md`, `docs/architecture/meta/filter-community.md`, `docs/architecture/bgp/filter-irr.md`, `docs/architecture/bgp/structural-forwarding.md` - BGP sub-plugin config scopes, capability survival, and named commit commands
  → Constraint: `CapabilityInjector.ReplacePluginCapabilities` replaces kept OPEN-policy declarations atomically per `(plugin, instance)` without dropping surviving VRF OPEN-policy entries; `CommitManager` keeps `send bgp` immediate and scopes held named commits by `(network-instance, commit-name)`.

**Key insights:**
- Every one of the 21 BGP sub-plugin YANG modules augmenting `/bgp:bgp...` has been read and classified into 14 purely per-VRF, 3 split (`rib`, `rpki`, `rs`), and 4 router-global only (`bmp`, `ls_export`, `epe`, `healthcheck`).
- `pkg/plugin/rpc` structs use plain `NetworkInstance string` (`json:"network-instance,omitempty"`, `""` = `default`) rather than `*string` or an `internal/` type, preserving `pkg/` visibility, `reflect.Value.IsZero()` compatibility, and 0 heap allocations on `DirectBridge`; absent vs explicit-empty `"network-instance": ""` or `null` is distinguished cleanly at JSON decode by one shared raw-JSON helper (`checkWireNetworkInstance`) matching the existing `ForwardCachedInput.UnmarshalJSON` pattern.
- Because `ProcessManager`, startup, restart, TLS tokens, and commit participants stay single-name, all VRF isolation in `4e-1` lives cleanly in data keys (`(network-instance, peer/selector/source)`), wire payloads (`network-instance`, `omitempty`), and endpoint VRF pinning.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `pkg/plugin/rpc/bridge.go` - Defines `DirectBridge` typed slots (`DeliverStructured`, `FilterSlot`, `ForwardCached`, `ReleaseCached`, `RelayStoredRoute`, `SelectRoutes`, `InjectWireRoute`, `UpdateRouteSel`, `BatchValidate`, `EmitEvent`, `DispatchCommand`, `DispatchCommandArgs`, `CurrentSelection`, `CurrentExportOffer`, `OriginIntake`, `OriginAdmissionLookup`, `ForwardTargets`) and pooled `StructuredEvent` with no `NetworkInstance` field.
- [ ] `pkg/plugin/rpc/types.go` - Defines `FilterUpdateInput`, `CapabilityDecl`, `UpdateRouteInput`, `ForwardCachedInput` (already has custom `UnmarshalJSON`), `ReleaseCachedInput`, `RelayStoredRouteInput` + `StoredRoute`, `RouteMetricsInput`, `InjectWireRouteInput`, `BatchValidateInput`/`ValidationDecision`, `DispatchCommandInput`, `DispatchCommandArgsInput`, `EmitEventInput`, `SourcePolicyIdentity` (`SourcePolicyInput`/`Output`), and `ValidateOpenInput`, none carrying `NetworkInstance`.
- [ ] `pkg/plugin/rpc/filter_slot.go` - Defines `FilterRoute` wrapping `*FilterUpdateInput` and `FilterView` without a `NetworkInstance()` accessor.
- [ ] `pkg/plugin/rpc/selected.go`, `pkg/plugin/rpc/bridge_selected.go`, and `pkg/plugin/rpc/selected_refresh.go` - Define `SelectRoutesInput`, `DirectBridge` selection slots, and `SelectRefreshInput`/`Output` keyed only by `Destination` address string and session/owner IDs without `NetworkInstance`.
- [ ] `pkg/plugin/rpc/origin_intake.go`, `current_selection.go`, `current_export_offer.go`, `origin_admission_lookup.go`, and `forward_targets.go` - Define the remaining BGP plugin callback inputs/outputs (`OriginIntakeInput`, `CurrentSelectionInput`/`Output`, `CurrentExportOfferInput`/`Output`, `OriginAdmissionLookupInput`/`Output`) without `NetworkInstance`.
- [ ] `pkg/plugin/rpc/peer_ready.go` and `pkg/plugin/rpc/report.go` - Define `PeerReadyInput` and `ReportIssueInput` without `NetworkInstance`.
- [ ] `pkg/plugin/sdk/sdk_engine.go` - Exposes SDK methods (`UpdateRoute*`, `UpdateRouteSel*`, `DispatchCommand*`, `EmitEvent*`, `ForwardCached`, `ReleaseCached`, `RelayStoredRoute`, `SelectRoutes`, `SelectRefresh`, `InjectWireRoute`, `RouteMetrics`, `BatchValidate`, `ReportIssue`, etc.) targeting `DirectBridge` and framed RPC without VRF scoping.
- [ ] `internal/core/ipc/yang/ze-plugin-engine.yang` and `ze-plugin-callback.yang` - Declare the YANG RPC schemas for all engine-to-plugin and plugin-to-engine RPCs without `network-instance` leaves.
- [ ] `internal/component/bgp/format/text_json.go`, `json.go`, `text.go`, `base64.go` - Format BGP UPDATE, OPEN, refresh, filtered, and state events into pooled buffers (`appendPeerJSON`, `peerMap`, `appendStateChangeJSON`, `AppendUpdate`, `AppendState`, `AppendOpen`, `AppendRouteRefresh`, `AppendBase64Update`) with no `network-instance` field.
- [ ] `internal/component/bgp/server/events.go` - Builds pooled `StructuredEvent` values and caches formatted event bytes per `(encoding, format)` in `fmtCache` without `omitInstance` or `NetworkInstance`.
- [ ] `internal/component/bgp/server/default_instance_bytes_test.go` and `internal/component/plugin/server/default_instance_bytes_test.go` - Pin the exact default-instance JSON, text, typed `StructuredEvent` (via `reflect.Value.IsZero()`), Stage 1, commit, and `update-route` wire bytes.
- [ ] `internal/component/bgp/policychain/external.go` and `internal/component/bgp/filterapi/filterapi.go` - Build `rpc.FilterUpdateInput` from `ExternalRoute` in `judgeExternal` and pass `PeerFilterInfo` to in-process filters without `NetworkInstance`.
- [ ] `internal/component/plugin/server/delivery_graph.go` - Keys `DeliveryGraph.peers`, `pathToAddr`, and `sourceOnlyPeers` by bare `addr string` (`map[string]*peerDelivery`), causing collisions when two VRFs configure the same peer IP.
- [ ] `internal/component/plugin/server/dissemination.go` - Resolves dissemination owners against `DeliveryGraph` by bare `peer` address string without matching source and destination network instances.
- [ ] `internal/component/plugin/registration.go` - `CapabilityInjector` stores `globalCaps []InjectedCapability` and `peerCaps map[string][]InjectedCapability` with no network-instance dimension; `ReplacePluginCapabilities` replaces flat per-plugin entries.
- [ ] `internal/component/bgp/config/filter_insertion.go` - `insertDeclaredFilters` and `anyPeerHolds` evaluate a single flat `bgpTree` and global `registry.LoadedPlugins` without per-VRF tree/active-plugin scoping.
- [ ] `internal/component/plugin/server/startup_claims.go` - Advertises Stage-2 exclusive claims and already implements `UnheldRoles` (currently carrying `instancekey.Scope`, which prerequisite `spec-vrf-4e-0-unwind-plugin-copies.md` unwinds back to single-name process keys); once unwound, claims are flat Stage-2-only with no `network-instance` scope or dynamic runtime claim updates/retractions.
- [ ] `internal/component/plugin/coordinator.go` - Holds named protocol reactors (`reactors map[string]any`) and delegates peer-addressed BGP calls without threading `network-instance`.
- [ ] `internal/core/report/report.go` and `internal/component/plugin/server/dispatch_report.go` - Deduplicates warnings by `warningKey{source, code, subject}` with no `network-instance` field, holds a flat `warningCap` (default `1024`), and enforces only a flat per-plugin raise rate limit.
- [ ] `internal/core/bgp/ribevents/{ribevents,replay,recovery,validation,flowspec,gate_remote}.go` - Carries `BestChangeBatch`, `ReplayPage`, `ValidationRoute` (with `JSONSizeBound`), `RecoveryRequest` (`AppendRecoveryArgs`/`ParseRecoveryArgs`), `FlowSpecChange`, `SelectionDeferredEvent`/`SelectionCompleteEvent`, and the selection-deferral map without `NetworkInstance`.
- [ ] `internal/component/bgp/importobserve/receive.go` - `importobserve.Session` carries `Address`, `Name`, `Owner`, `Connection`, and `AS` without `NetworkInstance`.
- [ ] `internal/core/source/registry.go` - `Registry.peerIdx` maps bare `netip.Addr` to `SourceID`, aliasing identical peer IPs in different VRFs onto one `SourceID`.
- [ ] `internal/core/locatororigin/index.go` - `Index` keys snapshots by `source` string and resolves `Resolve(sid netip.Addr)` globally without network-instance scoping.
- [ ] `internal/core/badpacket/badpacket.go` - `PacketRecord` records `Protocol` and `Peer` without `NetworkInstance`.
- [ ] `internal/component/bgp/plugins/cmd/announce/{announce,registry}.go` - Global `Registry` tracks on-demand announcements (`tagEntry`) without network-instance scoping.
- [ ] `internal/component/bgp/transaction/commit_manager.go` and `internal/component/bgp/plugins/cmd/commit/commit.go` - `CommitManager` stores open named commits in `map[string]*Transaction` with no network-instance scope.
- [ ] `internal/component/plugin/server/source_policy.go` - `SourcePolicyOwner` coordinates prepare/apply/abort/finalize over `rpc.SourcePolicyIdentity` without a `network-instance` scope.
- [ ] `internal/component/plugin/yang/ze-plugin-conf.yang`, `internal/component/plugin/bus_config.go`, `internal/component/config/bus_validate.go`, `internal/component/config/first_pass.go` - `bus > endpoint` supports `internal`, `external`, `encoding`, `delivery-queue-max`, `rib`, and `participant-bus`, parsed under `ze:first-pass`, with no `network-instance` leaf.
- [ ] `internal/exabgp/bridge/bridge_command.go` and `bridge_event.go` - External wrapper translating Ze JSON/text/base64 events and text/update commands for unmodified ExaBGP scripts with no VRF awareness required.
- [ ] `internal/component/bgp/yang/ze-bgp-conf.yang`, `internal/plugins/networkinstance/yang/ze-network-instance-conf.yang`, `internal/plugins/static/yang/ze-static-conf.yang`, and all 21 BGP sub-plugin `yang/` modules augmenting `/bgp:bgp...` - `ze-bgp-conf.yang` declares `container bgp` inline (and `grouping peer-fields` carries a pre-existing `container bfd`, which `4e-1` reuses untouched without modifying or duplicating it, while moving that pre-existing `container bfd` into BFD's compound-gated `ze_bgp && ze_bfd` augment remains owned by P1 `spec-yang-feature-opt-in-missing-build-refusal.md`) and `/network/instance` has no `bgp` container augment.

**Behavior to preserve:**
- Default-instance wire messages remain byte-identical to `TestDefaultInstanceKeepsItsBytes` (in both `plugin/server` and `bgp/server`) when `network-instance` is omitted or `default`.
- `DirectBridge` hot paths add zero heap allocations per call/event (`0 allocs/op` delta).
- Base64 `upd` wire format (`format/base64.go`) remains raw BGP header + body with no VRF wrapper (preserving the 2026-11-27 `exabgp-bridge.md` design decision).
- Single-name process management in `ProcessManager`, startup tiers, restart controllers, TLS connect-back tokens, `loadedPlugins`, and config-transaction participants (no `(instance, name)` composite process keys, no `declares-only` ghost copies).
- Internal and forked external plugins observe identical semantics for every RPC, callback, filter, capability, and event.
- Unmodified external plugins and ExaBGP scripts require zero code changes to run in `default` or in a VRF-pinned `bus { endpoint <name> { network-instance <vrf>; } }` block.

**Behavior to change:**
- Add optional `network-instance` (`omitempty`, absent = `default`, explicit empty `""` or `null` refused, bounded to `network-instance-label` 1..15 bytes) to all 22 BGP plugin wire RPC/callback carriers, `DirectBridge` slots, `StructuredEvent`, JSON/text BGP event formatters, `ribevents`, `filterapi.PeerFilterInfo`, and `policychain.ExternalRoute`.
- Scope all 15 daemon, plugin-server, and core peer/route/report structures by `network-instance` so overlapping peer IP addresses (such as `192.0.2.2` in `default` and `red`) never collide, and add per-instance report-bus fairness quotas protecting `default` from a noisy VRF.
- Add `network-instance` pinning to `bus > endpoint` for external/ExaBGP endpoints with two-stage validation (`ze:first-pass` syntax + `internal` refusal; full-tree declared-VRF check) and daemon-side outbound filtering (`omitInstance`) and inbound stamping/fail-closed mismatch refusal.
- Refactor `ze-bgp-conf.yang` into `grouping bgp-instance-config` used by both top-level `bgp` (which retains router-global `as-notation`, `drain-on-shutdown`, and `ze:related`) and `/network/instance/*/bgp`, and update the 14 purely per-VRF and 3 split (`rib`, `rpki`, `rs`) BGP sub-plugin YANG modules so their per-VRF blocks resolve under both paths with zero YANG duplicates.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Network instance registry, scope helpers, and YANG types | `internal/core/networkinstance/registry.go`, `validate.go`, `internal/component/config/yang/coreyang/ze-types.yang` (`network-instance-name`, `network-instance-label`) | Validates and tracks configured network instances (`default` + named VRFs, 1..15-byte labels), provides `Scope`/`ScopeFromWire`/`Wire` (from `4e-0`), and provides `zt:network-instance-name` | Extends: reuses `networkinstance.DefaultName`, `Scope`/`ScopeFromWire`/`Wire`, `zt:network-instance-name`, and `ze:reference "network-instance"` for `bus > endpoint > network-instance` and internal VRF normalization |
| Wildcard network-instance config roots | `internal/component/config/declared_root.go` (`DeclaredRootEntries`) | Expands `network/instance/*/<block>` into per-instance `ConfigSection` and `ConfigOperation` entries | Does not apply (reused directly): `ze-bgp-conf` augment at `/network/instance/*/bgp` plugs straight into `DeclaredRootEntries` |
| `DirectBridge` and `rpc` wire types + raw JSON field check | `pkg/plugin/rpc/{bridge,types,filter_slot,selected,bridge_selected,selected_refresh,origin_intake,current_selection,current_export_offer,origin_admission_lookup,peer_ready,report}.go` | Shared typed in-process fast path and JSON wire codec (including custom `UnmarshalJSON` on `ForwardCachedInput`) for all plugin RPCs and events | Extends: adds optional `NetworkInstance string` (`json:"network-instance,omitempty"`) to existing 22 carriers and `DirectBridge` slots plus shared `checkWireNetworkInstance` on JSON decode instead of creating parallel VRF RPC methods |
| Compiled bus `DeliveryGraph` and `Dissemination` | `internal/component/plugin/server/delivery_graph.go`, `dissemination.go` | Compiles participant bus rules and peer dissemination ownership once per config generation | Extends: keys peers by `peerKey{instance, addr}`, recognizes `/network/instance/<vrf>/bgp/...` peer paths, and scopes source/destination matching to the same network instance |
| `CapabilityInjector` | `internal/component/plugin/registration.go` (`CapabilityInjector`) | Stores global and per-selector OPEN capabilities with atomic whole-candidate `ReplacePluginCapabilities` and OPEN-policy survival | Extends: scopes global (`map[string][]InjectedCapability`) and per-selector (`capPeerKey{instance, selector}`) maps by `network-instance` and preserves atomic reload replacement |
| `FilterInsertions` | `internal/component/bgp/config/filter_insertion.go`, `internal/component/plugin/registry/filter_insertion.go` | Inserts plugin-declared filter chain members based on peer/group config and session facts | Extends: evaluates insertions per VRF `bgpTree` with per-VRF `anyPeerHolds` and pinned external endpoint filtering |
| Exclusive claims | `internal/component/plugin/server/startup_claims.go` (`advertiseClaims`, `UnheldRoles`) | Advertises Stage-2 exclusive claims and already provides `UnheldRoles` (unwound to single-name process keys by `4e-0`) | Extends: replaces flat Stage-2-only map with `claimScope{instance, token}` keyed by `networkinstance.Scope`, adds dynamic runtime claim updates/retractions, and threads `networkinstance.Scope` through existing `UnheldRoles(instance, procs, eligible)` while preserving Stage-2 bootstrap delivery |
| Operational report bus | `internal/core/report/report.go`, `internal/component/plugin/server/dispatch_report.go` | Deduplicates warnings on `warningKey{source, code, subject}`, caps active warnings at `warningCap` (`1024`), and rate-limits plugin `report-issue` raises | Extends: includes `networkInstance` in `warningKey` and `Issue` (`omitempty`), enforces bounded per-`(source, instance)` and named-VRF bus fairness quotas, and protects `default` warnings in `evictOldestWarning` |
| Shared peer/route registries and policy chain carriers | `internal/core/source/registry.go`, `internal/core/bgp/ribevents/`, `internal/core/locatororigin/`, `internal/core/badpacket/`, `internal/component/bgp/importobserve/`, `internal/component/bgp/filterapi/`, `internal/component/bgp/policychain/`, `internal/component/bgp/transaction/`, `internal/component/bgp/plugins/cmd/{announce,commit}/` | Global in-daemon indexes, policy filter carriers, and event types for BGP peer sources, RIB changes, SRv6 locators, bad wire frames, pre-import observations, commits, and on-demand announcements | Extends: adds `network-instance` dimension to each key/payload so overlapping VRF peers and prefixes never alias |
| Event formatting cache | `internal/component/bgp/server/events.go` (`fmtCache`), `internal/component/bgp/format/{text_json,json,text,base64}.go` | Formats BGP events once per `(encoding, format)` across subscribers | Extends: keys `fmtCache` on `(encoding, format, omitInstance)` and emits `network-instance` in JSON/text only when non-empty and not suppressed (`omitInstance == false`) |
| `ze:first-pass` bus config validation | `internal/component/config/first_pass.go`, `bus_validate.go`, `internal/component/plugin/bus_config.go` | Parses `bus` endpoints before full config tree assembly and validates endpoint references in `ValidateBusConfig` | Extends: adds syntax check and `internal` pinning refusal in `parseSingleEndpointConfig`, and validates declared VRF names in `ValidateBusConfig` via `ze:reference "network-instance"` |
| Static VRF YANG grouping pattern | `internal/plugins/static/yang/ze-static-conf.yang` | Defines reusable `grouping static-routes` and augments `/network-instance:network/network-instance:instance` | Extends (follows exact pattern): applies the same grouping-and-augment structure to `ze-bgp-conf.yang` and the 17 per-VRF/split BGP sub-plugin YANG modules |

## Design documents

Derived via `./le spec design documents spec plan/post-release/features/spec-vrf-4e-1-bgp-vrf-foundation.md`. Every derived `## Design decisions` row has an explicit verdict below; zero rows depart.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `plan/records/ruling-vrf-single-process-protocols.md` | What Option B2 states | Owner ruling | "BGP plugin RPCs, `DirectBridge` slots, `StructuredEvent`, `DeliveryGraph`, `Dissemination`, `CapabilityInjector`, `FilterInsertions`, `Claims`, and `report` carry an optional `network-instance` field (`omitempty`, absent meaning `default`, preserving byte-identical default-instance messages and zero added allocations on `DirectBridge`)." | agrees | Directly implements all four pillars of the Option B2 wire, bridge, daemon-registry, VRF-pinned endpoint, and shared YANG foundation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/yang` | "When the same YANG structure or type is needed in two places, factor it into a reusable grouping or typedef and reach it through YANG import (uses / type) rather than defining the same YANG twice." | agrees | Extracts `grouping bgp-instance-config` in `ze-bgp-conf.yang` and shared groupings in per-VRF sub-plugin modules, instantiated via `uses` at both `/bgp` and `/network/instance/*/bgp` |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "The dissemination role graph is compiled once per input generation (the published node set, the central bus configuration and the endpoint declarations) and shared by every per-peer resolution" | agrees | Preserves single-compile-per-generation `roleGraph` while keying peers by `peerKey{instance, addr}` and filtering sources to the same network instance |
| `docs/architecture/exabgp-bridge.md` | Design decisions | VRF-pinned ExaBGP endpoints | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper; the bridge config section and the internal bridge mode do not exist" | agrees | ExaBGP scripts pin to a VRF through the standard `bus { endpoint <name> { network-instance <vrf>; external { run ...; } } }` block with no bridge-specific config root |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/plugin` | "With no daemon running, a command" | agrees | Preserves query-mode offline config parsing for external programs; `network-instance` pinning adds no run-loop startup during offline validation |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/plugin` | "Every Ze routing plugin (`bgp`, `bgp-rib`," | agrees | Directly implements Option B2 single-process multi-VRF routing plugins, optional wire `network-instance`, and VRF-pinned external endpoints |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "The pipe wins: a command path" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "answer of the command before it." | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "When BGP graceful restart is enabled," | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "output, a record holding scalar keys" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "and `show bgp family` are retired" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "Interface admin state (`up`/`down`), MTU, MAC" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "The shell commands `ze interface up`," | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "Each operational subject owns one rich," | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "are standard pipe commands across subjects." | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "fits the terminal horizontally. Ze uses" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "Identity-keyed maps no longer exist in" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "`peer` vs `address` field names across" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "Uniform route payload shape and pipe" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "keys declares one default selector: one" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "When the one word typed after" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "A word left over after a" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "Every command declares, for each of" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "`show bgp` and `show bgp rib`," | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "Before the first release Ze owes" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "A command may not register a" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "A configured object whose name is" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "word typed after `show bgp rib`" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "is pre-processing: it narrows the command's" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "The BGP peers are their own" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "`show bgp peer` answers the peer" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "answers the BGP summary as the" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "the state cell of each peer" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "names the configured peer in `name`," | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "Every operational JSON key and every" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "On `show bgp peer`, the default" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "Thomas said (voice-transcribed) “we also want" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "selects peers in remote AS 65001." | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "On `show bgp peer`, `name` selects" | agrees | Unchanged by `4e-1`: adds no new CLI commands, views, pipes, or operational JSON row formats; all existing command/pipe/field rulings stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/announce`, `cmd/commit` | "A named commit holds announcements through" | agrees | Preserves immediate `send bgp` and bounded `request commit announce` semantics while scoping `CommitManager` by `commitKey{instance, name}` |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/bgp/plugins/rib/yang`, `adj_rib_in/yang` | "The RIB owes no order between" | agrees | Preserves RIB prefix-order independence; `4e-1` only adds optional `network-instance` to `ribevents`/RPCs and per-VRF YANG augments |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `internal/component/bgp/plugins/filter_irr/yang` | "A peer filtered by IRR does" | agrees | Preserves IRR list-before-session and refresh-failure rules; `4e-1` only extends `ze-filter-irr.yang` to `/network/instance/*/bgp` via existing grouping |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `internal/component/bgp/plugins/filter_irr/yang` | "Lists refresh at the configured interval." | agrees | Preserves IRR list-before-session and refresh-failure rules; `4e-1` only extends `ze-filter-irr.yang` to `/network/instance/*/bgp` via existing grouping |
| `docs/architecture/meta/role.md` | Design decisions | `internal/component/bgp/plugins/role/yang` | "Follow the RFC, BIRD and FRR" | agrees | Preserves RFC 9234 private-ASN OTC behavior; `4e-1` only extends `ze-role.yang` to `/network/instance/*/bgp` via existing grouping |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/bgp/plugins/rs/yang`, `bgp/server` | "Record the exact count, latest reason" | agrees | Preserves atomic per-peer route refusal accounting; `4e-1` only adds `network-instance` wire/event plumbing and per-VRF RS peer-policy YANG augments |
| `docs/architecture/api/process-protocol.md` | Design decisions | `pkg/plugin/rpc`, `internal/component/plugin/server` | "Every engine operation names the message" | agrees | Preserves compiled bus-profile authorization for every engine RPC while adding optional `network-instance` and VRF-pinned endpoint stamping/mismatch refusal |
| `docs/architecture/api/process-protocol.md` | Design decisions | `pkg/plugin/rpc`, `internal/component/plugin/server` | "Engine-to-plugin event delivery never drops events" | agrees | Preserves lossless engine-to-plugin event delivery across VRFs and VRF-pinned external endpoints |
| `docs/architecture/api/process-protocol.md` | Design decisions | `pkg/plugin/rpc`, `internal/component/plugin/server` | "At boot, a plugin that only" | agrees | Preserves optional boot-time plugin drop behavior under single-name `ProcessManager` |
| `docs/architecture/api/process-protocol.md` | Design decisions | `pkg/plugin/rpc`, `internal/component/plugin/server` | "Narrow exception to the 2026-11-23 bus-filter" | agrees | Preserves `process.Process.AllowsASSetOrigination` as an internal, non-wire boolean grant minted solely when spawning a verified direct `ze exabgp plugin` external endpoint (including VRF-pinned `ze exabgp plugin` endpoints under Pillar 3), never exposed on the SDK/RPC wire or granted to arbitrary external plugins |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/component/config` / `plugin` | "Replace `firewall domain-group` with an address" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/component/config` / `plugin` | "Move the bounded change log for" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "A commit fails when it configures" | agrees | Unchanged by `4e-1`: data-plane backend checks, reactor lock discipline, MPLS/firewall/authz/policy-route rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "A configuration that holds such a" | agrees | Unchanged by `4e-1`: data-plane backend checks, reactor lock discipline, MPLS/firewall/authz/policy-route rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "The VPP firewall verifier, not a" | agrees | Unchanged by `4e-1`: data-plane backend checks, reactor lock discipline, MPLS/firewall/authz/policy-route rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "Every data-plane selector names the plane" | agrees | Unchanged by `4e-1`: data-plane backend checks, reactor lock discipline, MPLS/firewall/authz/policy-route rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "BGP egress next-hop rewriting belongs exclusively" | agrees | Preserves `policychain` next-hop folding while threading `ExternalRoute.NetworkInstance` into `rpc.FilterUpdateInput` |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "Egress export chains configure next-hop rewriting" | agrees | Preserves `policychain` next-hop folding while threading `ExternalRoute.NetworkInstance` into `rpc.FilterUpdateInput` |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are" | agrees | Preserves `policychain` next-hop folding while threading `ExternalRoute.NetworkInstance` into `rpc.FilterUpdateInput` |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "Within an export chain, explicit next-hop" | agrees | Preserves `policychain` next-hop folding while threading `ExternalRoute.NetworkInstance` into `rpc.FilterUpdateInput` |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "<name> { rule <name> { set" | agrees | Preserves `policychain` next-hop folding while threading `ExternalRoute.NetworkInstance` into `rpc.FilterUpdateInput` |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "Auto-appended trailing `next-hop:auto` applies only to" | agrees | Preserves `policychain` next-hop folding while threading `ExternalRoute.NetworkInstance` into `rpc.FilterUpdateInput` |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "Every automatic filter-chain member Ze inserts" | agrees | Preserves automatic filter-chain insertion ordering while evaluating `FilterInsertions` per VRF `bgpTree` |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "Ze always starts. The configuration of" | agrees | Preserves existing plugin failure handling and single-name `ProcessManager` lifecycle |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "The rule of 2026-11-23 above, that" | agrees | Unchanged by `4e-1`: data-plane backend checks, reactor lock discipline, MPLS/firewall/authz/policy-route rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "The two rows of 2026-11-26 above" | agrees | Preserves existing plugin failure handling and single-name `ProcessManager` lifecycle |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "Each plugin registers its own implied" | agrees | Preserves existing plugin failure handling and single-name `ProcessManager` lifecycle |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "When a plugin whose `mandatory` value" | agrees | Preserves existing plugin failure handling and single-name `ProcessManager` lifecycle |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "Keep existing plugin failure handling. This" | agrees | Preserves existing plugin failure handling and single-name `ProcessManager` lifecycle |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`)" | agrees | Unchanged by `4e-1`: data-plane backend checks, reactor lock discipline, MPLS/firewall/authz/policy-route rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "The two reactor commands that write" | agrees | Unchanged by `4e-1`: data-plane backend checks, reactor lock discipline, MPLS/firewall/authz/policy-route rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "An incomplete BGP peer definition, an" | agrees | Unchanged by `4e-1`: data-plane backend checks, reactor lock discipline, MPLS/firewall/authz/policy-route rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "An accepted configuration commit retries every" | agrees | Unchanged by `4e-1`: data-plane backend checks, reactor lock discipline, MPLS/firewall/authz/policy-route rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "A firewall term's `source-address` and `destination-address`" | agrees | Unchanged by `4e-1`: data-plane backend checks, reactor lock discipline, MPLS/firewall/authz/policy-route rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "Table-0 MPLS ingress pushes flow through" | agrees | Unchanged by `4e-1`: data-plane backend checks, reactor lock discipline, MPLS/firewall/authz/policy-route rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "Ze provides the built-in `admin` and" | agrees | Unchanged by `4e-1`: data-plane backend checks, reactor lock discipline, MPLS/firewall/authz/policy-route rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "A BGP prefix-list entry may name" | agrees | Unchanged by `4e-1`: data-plane backend checks, reactor lock discipline, MPLS/firewall/authz/policy-route rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "Ze accepts by default a second" | agrees | Unchanged by `4e-1`: data-plane backend checks, reactor lock discipline, MPLS/firewall/authz/policy-route rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "Ze never starts with a policy" | agrees | Unchanged by `4e-1`: data-plane backend checks, reactor lock discipline, MPLS/firewall/authz/policy-route rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `bgp/config`, `config` | "The two 2026-11-26 and 2026-11-29 rows" | agrees | Preserves existing plugin failure handling and single-name `ProcessManager` lifecycle |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/config` / `plugin` | "Ze itself never reads or uses" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/config` / `plugin` | "Ze CLI commands obtain their DNS" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/config` / `plugin` | "Local CLI DNS configuration lives in" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/component/config` / `plugin` | "Thomas said (voice-transcribed):" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/provisioning/image-server.md` | Design decisions | `internal/component/config` / `plugin` | "An enabled image server names the" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/config` / `plugin` | "An install of Ze that is" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/config` / `plugin` | "The launcher runs the latest installed" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/config` / `plugin` | "The systemd unit that ze install" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/config` / `plugin` | "Old versions are kept: installing a" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/config` / `plugin` | "The version commands take the spelling" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/config` / `plugin` | "There is no install.sh. The Linux" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/config` / `plugin` | "Ze does not require root to" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/config` / `plugin` | "A first-release version directory holds ze" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/config` / `plugin` | "On vendor Linux kernels, the generated" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `internal/component/config` / `plugin` | "The IPsec engine (the `ike` plugin)" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config`, `bgp/yang`, `plugin/yang` | "The short form at the edge" | agrees | Preserves short-form display, multi-entry printing, deactivated entry keys, and validation hint formatting for `/network/instance/*/bgp` and `bus > endpoint > network-instance` |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config`, `bgp/yang`, `plugin/yang` | "A list the printer groups into" | agrees | Preserves short-form display, multi-entry printing, deactivated entry keys, and validation hint formatting for `/network/instance/*/bgp` and `bus > endpoint > network-instance` |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config`, `bgp/yang`, `plugin/yang` | "A validation hint whose line is" | agrees | Preserves short-form display, multi-entry printing, deactivated entry keys, and validation hint formatting for `/network/instance/*/bgp` and `bus > endpoint > network-instance` |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config`, `bgp/yang`, `plugin/yang` | "A deactivated list entry never shares" | agrees | Preserves short-form display, multi-entry printing, deactivated entry keys, and validation hint formatting for `/network/instance/*/bgp` and `bus > endpoint > network-instance` |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config`, `bgp/yang`, `plugin/yang` | "`ze config edit -f` refuses a" | agrees | Unchanged by `4e-1`: `ze config edit -f`, MD5, dynamic-group range overlap, and watchdog config rules stay intact under `grouping bgp-instance-config` |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config`, `bgp/yang`, `plugin/yang` | "`connection md5` of a BGP peer," | agrees | Unchanged by `4e-1`: `ze config edit -f`, MD5, dynamic-group range overlap, and watchdog config rules stay intact under `grouping bgp-instance-config` |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config`, `bgp/yang`, `plugin/yang` | "A BGP configuration where the address" | agrees | Unchanged by `4e-1`: `ze config edit -f`, MD5, dynamic-group range overlap, and watchdog config rules stay intact under `grouping bgp-instance-config` |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config`, `bgp/yang`, `plugin/yang` | "A duplicate watchdog route, or a" | agrees | Unchanged by `4e-1`: `ze config edit -f`, MD5, dynamic-group range overlap, and watchdog config rules stay intact under `grouping bgp-instance-config` |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` / `plugin` | "Whenever a setting has an environment" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` / `plugin` | "Configuration settings remain in their own" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` / `plugin` | "The precedence order in the first" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` / `plugin` | "An environment-only bootstrap variable (with its" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` / `plugin` | "Syslog accepts hostnames as well as" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` / `plugin` | "{ ... } }` (outside `environment" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` / `plugin` | "{ log { syslog { ..." | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` / `plugin` | "Start interfaces first, then configured SSH" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` / `plugin` | "Start eligible routing protocols in ascending" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` / `plugin` | "Start configured SSH without waiting for" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` / `plugin` | "Stagger eligible routing protocol starts by" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` / `plugin` | "The three ordering decisions of 2026-12-13" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` / `plugin` | "Order BGP in the routing configuration" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` / `plugin` | "No default: refuse to start Looking" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` / `plugin` | "Login form + session cookie (matching" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` / `plugin` | "Gate the JSON API under the" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` / `plugin` | "Enforce each authenticated user's RBAC profile" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` / `plugin` | "A browser that presents no credential" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` / `plugin` | "The shared-secret authentication mode, and the" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` / `plugin` | "The looking glass is a public" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` / `plugin` | "The RFC 8522 API follows the" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` / `plugin` | "Configuration restore uses the active saved" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` / `plugin` | "During a live configuration restore, stage" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` / `plugin` | "Keep the BGP graceful-restart marker beside" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/component/config` / `plugin` | "key that declares a value check" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/config` / `plugin` | "A reload that changes the certificate" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/config` / `plugin` | "Thomas chose “Allow first provisioning and" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "The token-position rule for operational commands" | agrees | Unchanged by `4e-1`: operational CLI token-position and family selection rules are untouched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "The BGP Egress Peer Engineering and" | agrees | Directly respected: `bgp epe` and `bgp ls-export` remain router-global under top-level `/bgp:bgp` only (Pillar 4 classification) |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config` / `plugin` | "Each Docker interop suite and scenario" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config` / `plugin` | "End the historical 4.2 api-flow comparison" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config` / `plugin` | "Repair the scoped VPN helper startup" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/component/config` / `plugin` | "The automatic update is for Linux" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/component/bgp/yang`, `internal/component/plugin` | "`ze_exabgp` is a dependent gate of" | agrees | Preserves `ze_bgp` and `ze_exabgp` compile-out by keeping the YANG import strictly one-way (`ze-bgp-conf` imports `ze-network-instance-conf`, never the reverse) |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/component/bgp/yang`, `internal/component/plugin` | "Every shipped optional feature is default-on" | agrees | Preserves `ze_bgp` and `ze_exabgp` compile-out by keeping the YANG import strictly one-way (`ze-bgp-conf` imports `ze-network-instance-conf`, never the reverse) |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` / `plugin` | "The looking glass may serve plain" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` / `plugin` | "The web and looking glass use" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` / `plugin` | "A certificate that cannot be presented" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` / `plugin` | "In `open` mode the RFC 8522" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/config` / `plugin` | "The BGP RIB resolves next hops" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/component/config` / `plugin` | "For a declared device that has" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/mcp/overview.md` | Design decisions | `internal/component/config` / `plugin` | "MCP gives no access to a" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/config`, `bgp/yang` | "Ze excludes BGP route-flap dampening (RFC" | agrees | Unchanged by `4e-1`: interface/address change reactions and route-flap dampening exclusion are untouched (VRF reactor sessions belong to `4e-2+`) |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/config`, `bgp/yang` | "Interface and neighbor change re-advertisement runs" | agrees | Unchanged by `4e-1`: interface/address change reactions and route-flap dampening exclusion are untouched (VRF reactor sessions belong to `4e-2+`) |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/config`, `bgp/yang` | "The unit of an interface or" | agrees | Unchanged by `4e-1`: interface/address change reactions and route-flap dampening exclusion are untouched (VRF reactor sessions belong to `4e-2+`) |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/config`, `bgp/yang` | "A peer's link scope is published" | agrees | Unchanged by `4e-1`: interface/address change reactions and route-flap dampening exclusion are untouched (VRF reactor sessions belong to `4e-2+`) |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/config`, `bgp/yang` | "A commit that removes an address" | agrees | Unchanged by `4e-1`: interface/address change reactions and route-flap dampening exclusion are untouched (VRF reactor sessions belong to `4e-2+`) |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/config`, `bgp/yang` | "The loss of its local address" | agrees | Unchanged by `4e-1`: interface/address change reactions and route-flap dampening exclusion are untouched (VRF reactor sessions belong to `4e-2+`) |
| `docs/architecture/aaa-tacacs.md` | Design decisions | `internal/component/config` / `plugin` | "A RADIUS or TACACS+ server that" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` / `plugin` | "A Ze release is named YY.WW.DR:" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` / `plugin` | "R in YY.WW.DR is the build's" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/config` / `plugin` | "Static policy groups hold values without" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/config` / `plugin` | "All firewall tables referencing a dynamic" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/config` / `plugin` | "Refresh the shared expiry of a" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/config` / `plugin` | "The 2026-12-13 cross-table row above is" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/config` / `plugin` | "Preserve learned `dynamic` group entries and" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/config` / `plugin` | "`ze init` claims every discovered device" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/config` / `plugin` | "`ze init --confirm` takes only an" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/config` / `plugin` | "Interface admin state (`up`/`down`), MTU, MAC" | agrees | Unchanged by `4e-1` (derived via shared `internal/component/config` or `internal/component/plugin` subtree); existing behavior and contracts are preserved untouched |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins/gr/yang` | "Graceful Restart and Long-Lived Graceful Restart" | agrees | Preserves symmetric `short-lived`/`long-lived` GR YANG grammar and LLGR_STALE/NO_EXPORT semantics; `4e-1` reuses existing GR groupings under `/network/instance/*/bgp` |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins/gr/yang` | "Preserve LLGR_STALE on every further advertisement" | agrees | Preserves symmetric `short-lived`/`long-lived` GR YANG grammar and LLGR_STALE/NO_EXPORT semantics; `4e-1` reuses existing GR groupings under `/network/instance/*/bgp` |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins/gr/yang` | "Toward an IBGP neighbour without LLGR" | agrees | Preserves symmetric `short-lived`/`long-lived` GR YANG grammar and LLGR_STALE/NO_EXPORT semantics; `4e-1` reuses existing GR groupings under `/network/instance/*/bgp` |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/format`, `bgp/server` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop" | agrees | Unchanged by `4e-1`: FlowSpec Simpson opt-in and `refeed-local` revision semantics are untouched |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/format`, `bgp/server` | "A condition-flip rebuild of a direct" | agrees | Unchanged by `4e-1`: FlowSpec Simpson opt-in and `refeed-local` revision semantics are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "we should use/store the hash of" | agrees | Preserves pre-compiled YANG hash check and generated-cache workflow after refactoring `ze-bgp-conf.yang` and 17 sub-plugin modules |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "A fresh download generates the built-in" | agrees | Preserves pre-compiled YANG hash check and generated-cache workflow after refactoring `ze-bgp-conf.yang` and 17 sub-plugin modules |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "The interactive CLI and config editor" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "The settings a client gives feature" | agrees | `4e-1` does not modify or duplicate `grouping peer-fields`'s pre-existing `container bfd` (it only wraps top-level `bgp` in `grouping bgp-instance-config` reusing the existing `grouping peer-fields` untouched); moving that pre-existing `container bfd` into BFD's compound-gated `ze_bgp && ze_bfd` augment remains owned by P1 `spec-yang-feature-opt-in-missing-build-refusal.md` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`):" | agrees | `4e-1` leaves `grouping peer-fields` and its pre-existing `container bfd` untouched without modifying or duplicating those leaves; moving them into BFD's compound-gated `ze_bgp && ze_bfd` augment remains owned by P1 `spec-yang-feature-opt-in-missing-build-refusal.md` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "BFD client grammar across BGP, OSPFv2/OSPFv3," | agrees | Preserves the existing `bfd` client grammar across `/bgp:bgp` and `/network/instance/*/bgp` by reusing `grouping peer-fields` untouched; moving `container bfd` into BFD's compound-gated augment remains owned by P1 `spec-yang-feature-opt-in-missing-build-refusal.md` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "A session editor (SSH, attached console)" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "The adoption offer is by identity" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "Adopting requires the `config set` permission," | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "Only the sessions of the same" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "The config editor's session verbs are" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "The allow and deny source lists" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "WireGuard, whose socket the kernel holds," | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "`policy { address-group <name> }` is" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "Refuse the commit: a deny, drop" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "One keyword, `none`, may stand alone" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "A deny, drop or reject rule" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "The row above that begins" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "Every named definition a config references" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "An address group names each source" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "A list may name a defined" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "Keep `address-group` with `cidr`, `port-group` with" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "A nonempty group with no address" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "The longest matching prefix wins across" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "Equal-length matches on both service lists" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "A management access change that would" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "Protect the entire `policy` root against" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "Investigate chained set lookups and XFRM" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "An address group has at most" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "An address group `url` accepts HTTP" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "Use the group-level `invert yes` modifier" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "`invert yes` applies to `cidr`, `dns`," | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "The 2026-12-12 row above is narrowed" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "{ address-pair-group <name> { pair <id>" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "Add `external` as a 6th mutually" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "The two 2026-12-18 rows above are" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "Use `tcp-mss` for the fixed MSS" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "Every service that contacts a configured" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "The source address of the row" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "Ze has no built-in server. It" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "An IPsec peer that Ze connects" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "Completion lists the well-known public DNS" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "On a service that binds its" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/yang` | "The 2026-12-12 `policy` root protection row" | agrees | Unchanged by `4e-1`: CLI editor, session adoption, `policy` address-groups, service allow/deny lists, and outbound `source-address` rules are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "modifies an existing config line (such" | agrees | Preserves implied-pipe list formatting when per-VRF `FilterInsertions` materialize automatic members |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "Everything on the bus is a" | agrees | Preserves configuration-path bus participant identity across both `/bgp/...` and `/network/instance/<vrf>/bgp/...` peers |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "A `send > to` list written" | agrees | Preserves `send > to`, `receive > from`, and allow-list compilation per `peerKey{instance, addr}` without cross-VRF leakage |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "A `receive > from` list limits" | agrees | Preserves `send > to`, `receive > from`, and allow-list compilation per `peerKey{instance, addr}` without cross-VRF leakage |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "A send and a receive allow-list" | agrees | Preserves `send > to`, `receive > from`, and allow-list compilation per `peerKey{instance, addr}` without cross-VRF leakage |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "What is written on the participant" | agrees | Preserves `send > to`, `receive > from`, and allow-list compilation per `peerKey{instance, addr}` without cross-VRF leakage |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "The bus does not arbitrate between" | agrees | Preserves non-arbitrating bus design and per-instance dynamic `ExclusiveClaims` without central role arbitration |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "One display shows every registered default" | agrees | Preserves `show event delivery` provenance while keying compiled peer entries by `peerKey{instance, addr}` |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "Keep allowing plaintext gNMI on loopback" | agrees | Unchanged by `4e-1`: API listener TLS/auth and API config-session delta commits are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "REST, gRPC and gNMI give no" | agrees | Unchanged by `4e-1`: API listener TLS/auth and API config-session delta commits are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "Route distribution that is not normal" | agrees | Preserves bus-only `rib { to; from; }` route distribution controls across VRFs and VRF-pinned endpoints |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "An origin NLRI that carries an" | agrees | Preserves direct-rail `path-information` handling while adding optional `network-instance` to route RPCs |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "An API config session (REST, gRPC," | agrees | Unchanged by `4e-1`: API listener TLS/auth and API config-session delta commits are untouched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/format`, VRF-pinned ExaBGP endpoints | "A peer with `rib from disable`" | agrees | Preserves bus-level `rib { to; from; }` controls and route-refresh behavior for unmodified ExaBGP scripts pinned to a VRF |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/format`, VRF-pinned ExaBGP endpoints | "Use the 5.0 format for API" | agrees | Unchanged by `4e-1`: API 4 neighbor inspection format is untouched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/format`, VRF-pinned ExaBGP endpoints | "The routes of a migrated ExaBGP" | agrees | Preserves bus-level `rib { to; from; }` controls and route-refresh behavior for unmodified ExaBGP scripts pinned to a VRF |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/format`, VRF-pinned ExaBGP endpoints | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`)" | agrees | Preserves unmodified `format/base64.go` positional `upd` wire framing; VRF-pinned base64 endpoints rely on daemon-side `DeliveryGraph` filtering |
| `standards/rfc/short/rfc9234.md` | Compliance Checklist | `internal/component/bgp/plugins/role/yang`, `internal/component/plugin` | "[RFC9234-4.1-1] [MUST] If the BGP Role is locally configured, the eBGP speaker MUST advertise the BGP Role Capability in the BGP OPEN message. (S4.1)" | agrees | `CapabilityInjector` scopes per-peer capabilities by `capPeerKey{instance, selector}` and atomically swaps via `ReplacePluginCapabilities`, so overlapping peer IPs across VRFs each advertise their own Role capability without collision |
| `standards/rfc/short/rfc9234.md` | Compliance Checklist | `pkg/plugin/rpc`, `internal/component/bgp/server` | "[RFC9234-4.2-2] [MUST] If the Roles do not correspond, the BGP speaker MUST reject the connection using the Role Mismatch Notification (code 2, subcode 11). (S4.2)" | agrees | `ValidateOpenInput.NetworkInstance` and per-instance `CapabilityInjector` OPEN-policy survival ensure Role Mismatch validation stays isolated and fail-closed per `(network-instance, peer)` |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- **Configuration**: Top-level `bgp { ... }`, VRF `network { instance <vrf> { bgp { ... } } }`, and `bus { endpoint <name> { network-instance <vrf>; external { run ...; } } }` parsed by `internal/component/config` (`first_pass.go` + `bus_validate.go` + `ze-bgp-conf.yang` + 17 per-VRF sub-plugin YANG modules).
- **Engine-to-plugin**: Peer events (UPDATE, state, OPEN, refresh, filtered) via `StructuredEvent` / `fmtCache` (`bgp/server/events.go`), plus callbacks (`filter-update`, `validate-open`, `peer-ready`, `source-policy`, `origin-intake`, `current-selection`, `current-export-offer`, `origin-admission-lookup`).
- **Plugin-to-engine**: Engine RPCs (`declare-capabilities`, `update-route`, `forward-cached`, `release-cached`, `relay-stored-route`, `select-routes`, `select-refresh`, `route-metrics`, `inject-wire-route`, `batch-validate`, `emit-event`, `dispatch-command`, `dispatch-command-args`, `report-issue`) from internal (`DirectBridge`) or external (TLS framed RPC) plugins.

### Transformation Path
1. **Wire normalization (`pkg/plugin/rpc`)**:
   - Every one of the 22 RPC/callback carriers carries public `NetworkInstance string` tagged `json:"network-instance,omitempty"`. In Go, `""` means `default` (matching `TestDefaultInstanceKeepsItsBytes` `reflect.Value.IsZero()` and costing 0 allocations on `DirectBridge`).
   - On every JSON wire decode, one shared helper (`checkWireNetworkInstance`) inspects the raw JSON object before/during unmarshal: absent key decodes to `""` (`default`); non-empty valid `network-instance-label` (1..15 bytes, `[a-z0-9][a-z0-9-]*` or `"default"`, normalized so wire `"default"` maps to `""` on outbound) is accepted; explicit `"network-instance": ""` or `"network-instance": null` or over-length/invalid label is refused with an operator error.
   - `DirectBridge` passes `NetworkInstance string` by value (zero allocations); `PutStructuredEvent` clears `ev.NetworkInstance = ""` before returning to `sync.Pool`.
2. **Event formatting (`bgp/format` and `bgp/server`)**:
   - `bgp/server/events.go` keys `fmtCache` on `(encoding, format, omitInstance)`.
   - When `NetworkInstance != ""` and `omitInstance == false`, JSON format emits `"network-instance":"<vrf>"` at the `bgp` envelope level immediately after `"peer"` (`appendPeerJSON` / `peerMap`), and text format emits `network-instance <vrf>` in the peer header.
   - When `NetworkInstance == ""` (`default`) or `omitInstance == true` (VRF-pinned external/ExaBGP endpoint), the field is omitted so output bytes are identical to today (`TestDefaultInstanceKeepsItsBytes`). Base64 `upd` format (`format/base64.go`) is never altered.
3. **VRF-pinned external endpoint boundary (`plugin/server` and `config`)**:
   - At config parse (`ze:first-pass`), `parseSingleEndpointConfig` validates `network-instance` label syntax, refuses `network-instance` on any `internal` endpoint with an operator error + fix, and records `PluginConfig.NetworkInstance`. Full-tree `ValidateBusConfig` plus `ze:reference "network-instance"` refuses any undeclared VRF name.
   - Outbound (engine → plugin): `DeliveryGraph` restricts delivery to events belonging to `<vrf>` for pinned endpoint `<name>`, and `bgp/server/events.go` formats those events with `omitInstance = true` so unmodified external plugins and ExaBGP scripts see standard wire syntax.
   - Inbound (plugin → engine): For every RPC/callback reply from `<name>`, `plugin/server` stamps absent `NetworkInstance` with `<vrf>`; if the payload names a different VRF, `plugin/server` refuses fail-closed and raises `doctor-plugin-request-refused`. Verified direct `ze exabgp plugin` endpoints pinned to a VRF retain the internal, non-wire `process.Process.AllowsASSetOrigination` grant; no AS_SET grant is ever exposed on the wire or granted to arbitrary external plugins.
4. **VRF-aware built-in plugin and daemon boundary (`plugin`, `plugin/server`, `bgp`, `core`)**:
   - All 15 daemon/server/core structures key by `(network-instance, ...)` while `ProcessManager`, startup, restart, TLS tokens, `loadedPlugins`, and config transactions remain strictly single-name:
     - `DeliveryGraph`: `peerKey{instance, addr}`; recognizes both `/bgp/peer/<name>` (`/bgp/group/<g>/peer/<name>`) and `/network/instance/<vrf>/bgp/peer/<name>` (`/network/instance/<vrf>/bgp/group/<g>/peer/<name>`); `roleGraph` stays single-compile-per-generation.
     - `Dissemination`: `peerKey{instance, addr}`; source matching restricted to the same `instance`; single-name `DisseminationProcess.Name`.
     - `CapabilityInjector`: `globalCaps` keyed by `instance`, `peerCaps` keyed by `capPeerKey{instance, selector}`; `ReplacePluginCapabilities` atomically swaps a plugin's full multi-VRF declaration set without dropping surviving VRF OPEN-policy entries.
     - `FilterInsertions`: evaluated per VRF `bgpTree`; `anyPeerHolds` scans only peers/groups in that VRF; pinned external endpoint insertions apply only to their pinned VRF.
     - `ExclusiveClaims`: keyed by `claimScope{instance, token}` → set of single-name claimants; supports dynamic runtime claim updates and retractions plus `UnheldRoles(instance, procs, eligible)`.
     - `Coordinator`: threads `networkInstance` through peer-addressed methods while keeping `reactors["bgp"]` single-entry.
     - `report` and `dispatch_report`: `Issue.NetworkInstance` (`omitempty`), `warningKey{source, networkInstance, code, subject}`, bounded fairness quotas: per-`(source, instance)` cap `max(1, warningCap/32)` (`ReportActiveWarningsPerInstanceShare = 32`, giving 32 at default `warningCap = 1024`), named-VRF aggregate cap `max(1, warningCap/4)` (256 at `1024`), and `default`-protecting eviction in `evictOldestWarning`.
     - `ribevents`: optional `NetworkInstance` (`omitempty`) on `BestChangeBatch`, `ReplayPage`, `ValidationRoute` (updating `validationRouteJSON` and `JSONSizeBound`), `RecoveryRequest` (`AppendRecoveryArgs`/`ParseRecoveryArgs`), `FlowSpecChange`, `SelectionDeferredEvent`/`SelectionCompleteEvent`, and per-instance deferral map key.
     - `importobserve.Session`, `filterapi.PeerFilterInfo`, `policychain.ExternalRoute`: carry `NetworkInstance string`.
     - `source.DefaultRegistry`: `peerSourceKey{instance, ip}` in `peerIdx`.
     - `locatororigin.Index`: `sourceKey{instance, source}` and instance-scoped `Resolve`.
     - `badpacket.PacketRecord`: optional `NetworkInstance string` (`omitempty`).
     - `cmd/announce`: `tagEntry` / registry keyed by `(instance, ...)`.
     - `CommitManager` & `cmd/commit`: `commitKey{instance, name}` (keeping `send bgp` immediate).
     - `SourcePolicy`: `SourcePolicyIdentity.NetworkInstance` and single-name `CaptureSourcePolicyOwnersOf`.
5. **Shared BGP YANG schema (`bgp/yang` and 17 BGP sub-plugin `yang/` dirs)**:
   - `ze-bgp-conf.yang` extracts `grouping bgp-instance-config` (everything per-VRF), keeps `as-notation`, `drain-on-shutdown`, and `ze:related` on top-level `container bgp` only, imports `ze-network-instance-conf` one-way, and augments `/network-instance:network/network-instance:instance` with `container bgp { uses bgp-instance-config; }`.
   - The 14 purely per-VRF and 3 split (`rib`, `rpki`, `rs`) BGP sub-plugin YANG modules factor shared groupings where inline bodies existed (`adj_rib_in`, `filter_community`) and augment `/network/instance:network/network-instance:instance/bgp:bgp/...` alongside `/bgp:bgp/...`, while the 4 router-global modules (`bmp`, `ls_export`, `epe`, `healthcheck`) and the split router-global containers (`rib`'s read-only `config false` `container rib`, `rpki`'s RTR servers, and `rs`'s worker queue size) stay on `/bgp:bgp` only.

### Detailed Pillar Specifications

#### Pillar 1 — All 22 Wire Carriers, `DirectBridge`, Formatters, and `ribevents`

| Category | Carrier (Go struct / slot) | Wire field / accessor | Default (`""`) behavior |
|----------|----------------------------|-----------------------|-------------------------|
| Engine RPC (1) | `CapabilityDecl` | `NetworkInstance string` (`json:"network-instance,omitempty"`) | Omitted on wire; applies to `default` |
| Engine RPC (2) | `UpdateRouteInput` + `DirectBridge.UpdateRouteSel*` | `NetworkInstance string` (`omitempty`) + by-value arg | Omitted on wire; targets `default` |
| Engine RPC (3) | `ForwardCachedInput` | `NetworkInstance string` (`omitempty`) + `checkWireNetworkInstance` in existing `UnmarshalJSON` | Omitted on wire; targets `default` |
| Engine RPC (4) | `ReleaseCachedInput` | `NetworkInstance string` (`omitempty`) | Omitted on wire; targets `default` |
| Engine RPC (5) | `RelayStoredRouteInput` + `StoredRoute.SourceNetworkInstance` | `NetworkInstance` & `SourceNetworkInstance` (`omitempty`) | Omitted on wire; targets `default` |
| Engine RPC (6) | `SelectRoutesInput` + `DirectBridge.SelectRoutes` | `NetworkInstance string` (`omitempty`) | Omitted on wire; targets `default` |
| Engine RPC (7) | `SelectRefreshInput` / `SelectRefreshOutput` | `NetworkInstance string` (`omitempty`) | Omitted on wire; targets `default` |
| Engine RPC (8) | `RouteMetricsInput` | `NetworkInstance string` (`omitempty`) | Omitted on wire; targets `default` |
| Engine RPC (9) | `InjectWireRouteInput` | `NetworkInstance string` (`omitempty`) | Omitted on wire; targets `default` |
| Engine RPC (10) | `ValidationDecision` (`BatchValidateInput`) | `NetworkInstance string` (`omitempty`) | Omitted on wire; targets `default` |
| Engine RPC (11) | `EmitEventInput` | `NetworkInstance string` (`omitempty`) | Omitted on wire; targets `default` |
| Engine RPC (12) | `DispatchCommandInput` | `NetworkInstance string` (`omitempty`) | Omitted on wire; targets `default` |
| Engine RPC (13) | `DispatchCommandArgsInput` | `NetworkInstance string` (`omitempty`) | Omitted on wire; targets `default` |
| Engine RPC (14) | `ReportIssueInput` | `NetworkInstance string` (`omitempty`) | Omitted on wire; targets `default` |
| Callback (15) | `FilterUpdateInput` + `FilterRoute.NetworkInstance()` | `NetworkInstance string` (`omitempty`) + zero-alloc accessor | Omitted on wire; `default` |
| Callback (16) | `ValidateOpenInput` | `NetworkInstance string` (`omitempty`) | Omitted on wire; `default` |
| Callback (17) | `PeerReadyInput` | `NetworkInstance string` (`omitempty`) | Omitted on wire; `default` |
| Callback (18) | `SourcePolicyIdentity` (`SourcePolicyInput`/`Output`) | `NetworkInstance string` (`omitempty`) | Omitted on wire; `default` |
| Callback (19) | `OriginIntakeInput` | `NetworkInstance string` (`omitempty`) | Omitted on wire; `default` |
| Callback (20) | `CurrentSelectionInput` / `CurrentSelectionOutput` | `NetworkInstance string` (`omitempty`) | Omitted on wire; `default` |
| Callback (21) | `CurrentExportOfferInput` / `CurrentExportOfferOutput` | `NetworkInstance string` (`omitempty`) | Omitted on wire; `default` |
| Callback (22) | `OriginAdmissionLookupInput` / `OriginAdmissionLookupOutput` | `NetworkInstance string` (`omitempty`) | Omitted on wire; `default` |
| Event carrier | `StructuredEvent` + `PutStructuredEvent` | `NetworkInstance string` (zero-value for `default`; cleared in `PutStructuredEvent`) | Passes `reflect.Value.IsZero()` unchanged |
| RIB events | `ribevents.{BestChangeBatch, ReplayPage, ValidationRoute, RecoveryRequest, FlowSpecChange, SelectionDeferredEvent, SelectionCompleteEvent}` + deferral map | `NetworkInstance string` (`omitempty`) + `JSONSizeBound` updated for max 15-byte label + `AppendRecoveryArgs`/`ParseRecoveryArgs` | Omitted on wire; `default` |

#### Pillar 4 — Classification of All 21 BGP Sub-Plugin YANG Modules Augmenting `/bgp:bgp`

| # | Module (`internal/component/bgp/plugins/.../yang/`) | Scope class | Top-level `/bgp:bgp` | Per-VRF `/network/instance/*/bgp` | Grouping refactor needed |
|---|-----------------------------------------------------|-------------|----------------------|-----------------------------------|--------------------------|
| 1 | `adj_rib_in/yang/ze-bgp-adj-rib-in-conf.yang` | Purely per-VRF | `container pre-policy-rib` | `container pre-policy-rib` | Factor `grouping pre-policy-rib-config` |
| 2 | `filter_community/yang/ze-filter-community.yang` | Purely per-VRF | `community-sets`, peer/group `community-filter` | `community-sets`, peer/group `community-filter` | Factor `grouping community-sets`, reuse existing `grouping community-filter-fields` |
| 3 | `filter_irr/yang/ze-filter-irr.yang` | Purely per-VRF | peer/group `irr` | peer/group `irr` | Reuse existing `grouping irr-session-config` |
| 4 | `gr/yang/ze-graceful-restart.yang` | Purely per-VRF | peer/group `graceful-restart` / `llgr` | peer/group `graceful-restart` / `llgr` | Reuse existing GR/LLGR groupings |
| 5 | `hostname/yang/ze-hostname.yang` | Purely per-VRF | peer/group `session/capability/hostname` | peer/group `session/capability/hostname` | Reuse existing hostname grouping |
| 6 | `llnh/yang/ze-link-local-nexthop.yang` | Purely per-VRF | peer/group `session/capability/link-local-nexthop` | peer/group `session/capability/link-local-nexthop` | Reuse existing LLNH grouping |
| 7 | `rib/yang/ze-rib.yang` | Split | `grouping rib-settings` (at `/bgp`, `group`, `peer`, `group/peer`) + read-only `container rib { config false; ... }` | `grouping rib-settings` at `/network/instance/*/bgp` (and `group`, `peer`, `group/peer`) only; read-only `config false` `container rib` stays under top-level `/bgp:bgp` only (unused operational placeholder; live routes use `show rib bgp`) | Reuse existing `grouping rib-settings` (no refactor needed); keep `config false` `container rib` on `/bgp:bgp` only |
| 8 | `role/yang/ze-role.yang` | Purely per-VRF | peer/group `role` | peer/group `role` | Reuse existing role grouping |
| 9 | `softver/yang/ze-softver.yang` | Purely per-VRF | peer/group `session/capability/software-version` | peer/group `session/capability/software-version` | Reuse existing softver grouping |
| 10 | `nlri/evpn/yang/ze-evpn-conf.yang` | Purely per-VRF | route payload choice (`evpn`) | route payload choice (`evpn`) | Reuse existing EVPN route grouping |
| 11 | `nlri/flowspec/yang/ze-flowspec-conf.yang` | Purely per-VRF | route payload choice (`flowspec`) | route payload choice (`flowspec`) | Reuse existing FlowSpec route grouping |
| 12 | `nlri/mup/yang/ze-mup-conf.yang` | Purely per-VRF | route payload choice (`mup`) | route payload choice (`mup`) | Reuse existing MUP route grouping |
| 13 | `nlri/mvpn/yang/ze-mvpn-conf.yang` | Purely per-VRF | route payload choice (`mvpn`) | route payload choice (`mvpn`) | Reuse existing MVPN route grouping |
| 14 | `nlri/srpolicy/yang/ze-sr-policy-conf.yang` | Purely per-VRF | route payload choice (`sr-policy`) | route payload choice (`sr-policy`) | Reuse existing SR-Policy route grouping |
| 15 | `nlri/vpls/yang/ze-vpls-conf.yang` | Purely per-VRF | route payload choice (`vpls`) | route payload choice (`vpls`) | Reuse existing VPLS route grouping |
| 16 | `rpki/yang/ze-rpki.yang` | Split | `rpki` RTR cache servers + peer/group `rpki-policy` | peer/group `rpki-policy` only (RTR cache servers are shared router-global) | Reuse existing `grouping rpki-peer-policy`; keep `rpki-config` on `/bgp:bgp` only |
| 17 | `rs/yang/ze-rs-conf.yang` | Split | `route-server` worker queue size + peer/group `rs-client` / RS behavior | peer/group `rs-client` / RS behavior only (worker queue size is process-global) | Reuse existing `rs-session-config`/`rs-behavior-config`; keep `route-server` worker knob on `/bgp:bgp` only |
| 18 | `bmp/yang/ze-bmp-conf.yang` | Router-global only | `bmp` collectors | None (collectors observe all instances from router-global config) | Unchanged |
| 19 | `ls_export/yang/ze-bgp-ls-export-conf.yang` | Router-global only | `ls-export` | None (router-global IGP-to-BGP-LS export) | Unchanged |
| 20 | `epe/yang/ze-bgp-epe-conf.yang` | Router-global only | `epe` | None (router-global EPE segment allocation) | Unchanged |
| 21 | `healthcheck/yang/ze-healthcheck-conf.yang` | Router-global only | `healthcheck` | None (router-global probe config; see `C-1`) | Unchanged |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ Internal Plugin | `DirectBridge` typed slots carrying `NetworkInstance string` (`""` = `default`), zero added allocations | Yes |
| Engine ↔ Forked / External Plugin | Newline-framed YANG RPC JSON and BGP JSON/text/base64 event streams with optional `network-instance` (`omitempty`, explicit `""` or `null` refused by `checkWireNetworkInstance`) | Yes |
| Engine ↔ VRF-Pinned ExaBGP / External Script | Daemon-side outbound event filtering (`omitInstance = true`) and inbound `network-instance` stamping / cross-VRF mismatch refusal in `plugin/server`; script wire bytes stay standard | Yes |
| Plugin Server ↔ Core Registries (`report`, `source`, `ribevents`, `locatororigin`, `badpacket`) | Typed Go value fields carrying `NetworkInstance` normalized via `internal/core/networkinstance` | Yes |
| YANG Schema ↔ Config Validation & Editor | Shared `grouping bgp-instance-config` under top-level `bgp` and `/network/instance/*/bgp`, 17 per-VRF sub-plugin augments, plus `bus > endpoint > network-instance` | Yes |

### Changed-Wire Census

This spec adds an optional `network-instance` field (`omitempty`, absent = `default`, explicit empty `""` or `null` refused) to all 22 BGP plugin RPC/callback carriers, `StructuredEvent`, JSON/text BGP event streams, and `ribevents`. Every default-instance writer omits the field; every reader treats absent as `default` and refuses explicit empty `""` or `null`. Base64 `upd` framing is preserved byte-for-byte.

**Search evidence:** Searched `pkg/`, `internal/`, `cmd/`, `test/`, and `docs/` with `rg -l 'ze-plugin-engine:|ze-plugin-callback:'`, `rg -l 'StructuredEvent|DeliverStructured|FilterUpdateInput|ValidateOpenInput|PeerReadyInput|ReportIssueInput'`, and `rg -l 'ze-plugin-engine:|ze-plugin-callback:|"type":"bgp"' test/ internal/test/` (positive controls: `pkg/plugin/sdk/sdk_engine.go`, `pkg/plugin/rpc/bridge.go`, `internal/component/plugin/server/dispatch.go`, `internal/component/bgp/server/events.go`, `internal/component/bgp/policychain/external.go`, `internal/core/ipc/yang/{ze-plugin-engine,ze-plugin-callback}.yang`, `test/plugin/*.ci`, `test/exabgp-compat/**/*.run`, `internal/test/pluginengine/`), plus direct reads of `internal/exabgp/bridge/{bridge_command,bridge_event}.go`, `internal/component/bgp/format/{text_json,json,text,base64}.go`, and `internal/core/bgp/ribevents/*.go`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| BGP plugin engine RPCs (14 RPCs: `declare-capabilities`, `update-route`, `forward-cached`, `release-cached`, `relay-stored-route`, `select-routes`, `select-refresh`, `route-metrics`, `inject-wire-route`, `batch-validate`, `emit-event`, `dispatch-command`, `dispatch-command-args`, `report-issue`) | writer | `pkg/plugin/sdk/sdk_engine.go`, `pkg/plugin/rpc/{types,selected,selected_refresh,report}.go`, `internal/test/pluginengine/` | `rg -l 'ze-plugin-engine:'` + direct read of `sdk_engine.go` and `pkg/plugin/rpc/*.go` | Change: add optional `NetworkInstance string` (`json:"network-instance,omitempty"`); omit for `default` (`""`) so default wire bytes stay identical (`TestDefaultInstanceKeepsItsBytes`) |
| BGP plugin engine RPCs (14 RPCs: `declare-capabilities`, `update-route`, `forward-cached`, `release-cached`, `relay-stored-route`, `select-routes`, `select-refresh`, `route-metrics`, `inject-wire-route`, `batch-validate`, `emit-event`, `dispatch-command`, `dispatch-command-args`, `report-issue`) | reader | `internal/component/plugin/server/` (`dispatch*.go`, `startup_claims.go`, `dispatch_report.go`), `pkg/plugin/rpc/` (`checkWireNetworkInstance`), `internal/core/ipc/yang/ze-plugin-engine.yang` | `rg -l 'ze-plugin-engine:'` + direct read of `plugin/server/` and `ze-plugin-engine.yang` | Change: decode optional `network-instance`; absent = `default`; refuse explicit `""`/`null`/invalid label; for VRF-pinned external endpoints stamp absent with pinned VRF and refuse mismatch fail-closed |
| BGP plugin callbacks (8 callbacks: `filter-update`, `validate-open`, `peer-ready`, `source-policy`, `origin-intake`, `current-selection`, `current-export-offer`, `origin-admission-lookup`) | writer | `internal/component/bgp/policychain/external.go` (`judgeExternal`), `internal/component/bgp/server/validate.go`, `internal/component/plugin/server/source_policy.go`, `pkg/plugin/rpc/{types,filter_slot,peer_ready,origin_intake,current_selection,current_export_offer,origin_admission_lookup}.go` | `rg -l 'ze-plugin-callback:'` + direct read of `policychain/external.go`, `source_policy.go`, `pkg/plugin/rpc/*.go` | Change: add optional `NetworkInstance string` (`omitempty`); omit for `default`; zero-alloc `FilterRoute.NetworkInstance()` on `DirectBridge` |
| BGP plugin callbacks (8 callbacks: `filter-update`, `validate-open`, `peer-ready`, `source-policy`, `origin-intake`, `current-selection`, `current-export-offer`, `origin-admission-lookup`) | reader | `pkg/plugin/sdk/` callback handlers, built-in BGP plugins (`role`, `gr`, `rs`, `rib`, `adj_rib_in`, `filter_*`), `internal/core/ipc/yang/ze-plugin-callback.yang` | `rg -l 'ze-plugin-callback:'` + direct read of `ze-plugin-callback.yang` | Change: decode optional `network-instance` via `checkWireNetworkInstance`; refuse explicit `""`/`null`; built-in plugins continue working unchanged on `default` until `4e-2+` adds multi-VRF plugin state |
| BGP event streams (`StructuredEvent`, JSON, text) | writer | `internal/component/bgp/server/events.go` (`fmtCache`, `getStructured*`), `internal/component/bgp/format/{text_json,json,text}.go`, `pkg/plugin/rpc/bridge.go` (`StructuredEvent`, `PutStructuredEvent`) | `rg -l 'StructuredEvent|DeliverStructured'` + direct read of `events.go`, `format/*.go`, `bridge.go` | Change: emit `"network-instance":"<vrf>"` (JSON) / `network-instance <vrf>` (text) only when `NetworkInstance != ""` and `!omitInstance`; reset `NetworkInstance` in `PutStructuredEvent`; preserve `TestDefaultInstanceKeepsItsBytes` |
| BGP event streams (`StructuredEvent`, JSON, text) | reader | Built-in BGP plugins, `internal/exabgp/bridge/bridge_event.go`, `test/plugin/*.ci`, `test/exabgp-compat/**/*.run` (Python/shell helpers), external third-party plugins (outside repo) | `rg -l '"type":"bgp"' test/ internal/test/` + direct read of `internal/exabgp/bridge/bridge_event.go` | Preserve unmodified: default-instance streams and VRF-pinned external/ExaBGP streams (`omitInstance = true`) carry identical bytes to today; VRF-aware plugins read optional `network-instance` |
| BGP base64 `upd` event stream | writer & reader | `internal/component/bgp/format/base64.go` (writer); `internal/exabgp/bridge/bridge_event.go` and external base64 consumers (readers) | Direct read of `format/base64.go` and `docs/architecture/exabgp-bridge.md` | Preserve byte-for-byte unchanged per 2026-11-27 design decision; VRF-pinned base64 endpoints rely on daemon-side `DeliveryGraph` filtering |
| Internal `ribevents` JSON/arg payloads (`BestChangeBatch`, `ReplayPage`, `ValidationRoute`, `RecoveryRequest`, `FlowSpecChange`, `SelectionDeferredEvent`, `SelectionCompleteEvent`) | writer & reader | `internal/core/bgp/ribevents/{ribevents,replay,recovery,validation,flowspec,gate_remote}.go` and its callers in `bgp-rib`, `bgp-adj-rib-in`, `bgp-rs`, `bgp-rr`, `bgp-gr` | Direct read of all 6 files under `internal/core/bgp/ribevents/` | Change: add optional `NetworkInstance string` (`omitempty`), update `validationRouteJSON`/`JSONSizeBound`, `AppendRecoveryArgs`/`ParseRecoveryArgs`, and deferral map key; default payloads omit field |

### Integration Points
- `internal/component/plugin/yang/ze-plugin-conf.yang`, `internal/component/plugin/bus_config.go`, `internal/component/config/bus_validate.go`, `internal/component/config/first_pass.go` — `bus > endpoint > network-instance` leaf (type `zt:network-instance-name`) with two-stage validation refusing pinning on `internal` endpoints (`ze:first-pass`) and refusing references to undeclared network instances (`ValidateBusConfig` + `ze:reference "network-instance"`).
- `internal/component/bgp/yang/ze-bgp-conf.yang` and the 17 per-VRF/split BGP sub-plugin `yang/` modules — `grouping bgp-instance-config`, `/network/instance/*/bgp` augment, and sub-plugin augments registered via `init()` and verified by `./le yang duplicates check`.
- `internal/core/ipc/yang/ze-plugin-engine.yang` and `ze-plugin-callback.yang` — optional `network-instance` leaves on all updated RPC definitions.
- `internal/component/bgp/filterapi/filterapi.go` and `internal/component/bgp/policychain/external.go` — `NetworkInstance` field on `PeerFilterInfo` and `ExternalRoute` threaded into `rpc.FilterUpdateInput`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | All 22 RPC/callback carriers flow through `pkg/plugin/rpc` (`checkWireNetworkInstance`, `DirectBridge`) and `internal/component/plugin/server` endpoint enforcement into `Coordinator`; `ze-bgp-conf` and 17 sub-plugin YANG modules flow through `config` schema/validators and `DeclaredRootEntries`; verified by `TestBGPVRFWireAndBridgeParityWiring`, `TestVRFPinnedExternalEndpointWiring`, `TestNetworkInstanceBGPYANGGroupingWiring`, and both promoted `.ci` tests |
| No unintended coupling (components stay isolated) | Yes | `pkg/plugin/rpc` imports zero `internal/` packages; `ze-bgp-conf.yang` imports `ze-network-instance-conf` strictly one-way preserving `ze_bgp` compile-out; `./le arch tier check` passes 100% clean |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends existing 22 RPC/callback types, `DirectBridge` slots, `DeliveryGraph`, `CapabilityInjector`, `FilterInsertions`, `ExclusiveClaims`, `report`, and `ze-bgp-conf.yang` (`grouping bgp-instance-config`) rather than creating parallel VRF RPC verbs or copied YANG schemas; `./le yang duplicates check` reports zero duplicates across all `4e-1` modules |
| Zero-copy preserved where applicable (refs, not copies) | Yes | `BenchmarkDirectBridgeVRFZeroAlloc` in `pkg/plugin/rpc` proves `0 allocs/op` delta between `default` and `red` across all 5 sub-benchmarks (`StructuredEventPool` 0/0, `FilterSlot` 1/1, `ForwardCached` 0/0, `SelectRoutes` 6/6, `UpdateRouteSel` 0/0); `PutStructuredEvent` resets `NetworkInstance`; `TestFilterBatchAllocationBudget` passes |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | No hardcoded BGP plugin list or family list added to core; `AddressFamilyValidator` in `internal/component/config/validators.go` now derives its family set dynamically from `registry.AllFamilies()` (`RegistrySnapshot.builtinFamilies`); new diagnostic `report.CodeReportQuotaExceeded` registers via `diagnostic.Register` in `internal/component/plugin/server/doctor_codes.go`; all 17 BGP sub-plugin YANG augments register via `init()` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Audited `internal/component/config/validators.go`, `internal/component/policy/reference_source.go`, `internal/component/config/yang_schema_order_test.go`, `internal/component/plugin/all/positional_list_order_test.go`, and `internal/component/plugin/server/doctor_codes.go`: `bus > endpoint > network-instance` derives declared VRF validation from `ze:reference "network-instance"` and `networkinstance` registry; `AddressFamilyValidator` derives families from `registry.AllFamilies()`; `chainLeafAt` strips `network/instance/<name>` generically via `stripNetworkInstanceScope` without naming `bgp`; `ProcessManager`, startup, restart, and commit participants stay strictly single-name |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `spec-vrf-4e-0-unwind-plugin-copies.md` has landed before `4e-1` starts, so `ProcessManager`/startup/restart/TLS tokens/`loadedPlugins`/`config/transaction` are single-name and `internal/core/networkinstance` provides `Scope`/`ScopeFromWire`/`Wire` (`4e-1` does not modify or duplicate `grouping peer-fields`'s pre-existing `container bfd` — it only wraps top-level `bgp` in `grouping bgp-instance-config` reusing `grouping peer-fields` untouched, while moving that pre-existing `container bfd` into BFD's compound-gated augment remains owned by P1 `spec-yang-feature-opt-in-missing-build-refusal.md`) | `spec-vrf-4e-0-unwind-plugin-copies.md` closed at `9d6f1a7174` (2026-12-26) | `4e-1` would collide with dead `instancekey` signatures | Verified `4e-0` closed at `9d6f1a7174` | confirmed |
| A-2 | Default-instance empty-string representation (`""` in Go structs, `omitempty` on JSON wire) preserves 0 allocations on `DirectBridge` and exact wire bytes on JSON/text | `StructuredEvent` pooling in `pkg/plugin/rpc/bridge.go` and `reflect.Value.IsZero()` in `TestDefaultInstanceKeepsItsBytes` | Pointer `*string` fields would allocate on named VRFs or break struct zero-check | `BenchmarkDirectBridgeVRFZeroAlloc` (`0 allocs/op` delta across all 5 sub-benchmarks) and `TestDefaultInstanceKeepsItsBytes` (PASS unchanged in both `plugin/server` and `bgp/server`) | confirmed |
| A-3 | Distinguishing absent vs explicit-empty `"network-instance": ""` or `null` on JSON decode via `checkWireNetworkInstance` can be done cleanly at wire decode boundaries without allocating on `DirectBridge` | Existing `ForwardCachedInput.UnmarshalJSON` and `currentSelectionFields` in `pkg/plugin/rpc/` | Could silently accept `"network-instance": ""` as `default` if naive `string` field used without raw check | `TestRPCNetworkInstanceWireCodecAndRejectEmpty` (PASS across all 22 carriers with absent, named `red`, explicit `""`, `null`, 16-byte, mixed-case, and unicode cases) | confirmed |
| A-4 | Unmodified ExaBGP scripts pinned via `bus { endpoint <name> { network-instance red; external { run "ze exabgp plugin ..."; } } }` require no ExaBGP wrapper wire changes when `plugin/server` filters outbound events to `red` (`omitInstance = true`) and stamps inbound requests with `red` | Direct read of `internal/exabgp/bridge/{bridge_command,bridge_event}.go` and `docs/architecture/exabgp-bridge.md` | Would need minimal pass-through adjustment in `internal/exabgp/bridge` if any command inspects raw peer path | `TestVRFPinnedExternalEndpointFilteringAndStamping`, `TestVRFPinnedExternalEndpointWiring`, and `test/plugin/vrf-pinned-external-endpoint.ci` (PASS 1/1 twice on Linux KVM with zero edits to `internal/exabgp/bridge`) | confirmed |
| A-5 | `ze-bgp-conf.yang` can be factored into `grouping bgp-instance-config` used by both top-level `bgp` and `/network/instance/*/bgp` (importing `ze-network-instance-conf` one-way; `4e-1` does not modify or duplicate `grouping peer-fields`'s pre-existing `container bfd` — it only wraps top-level `bgp` in `grouping bgp-instance-config` reusing the existing `grouping peer-fields` untouched, while moving that pre-existing `container bfd` into BFD's compound-gated augment remains owned by P1 `spec-yang-feature-opt-in-missing-build-refusal.md`), and the 14 purely per-VRF + 3 split (`rib`, `rpki`, `rs`) BGP sub-plugin augments can target both paths without violating `./le yang duplicates check`, `ze_bgp` compile-out, or goyang augment/reference rules | Direct read of `ze-bgp-conf.yang` (zero `leafref`s), `ze-static-conf.yang`, and all 21 sub-plugin YANG modules | A sub-plugin augment targeting an inline container or choice inside `grouping bgp-instance-config` may need its own grouping factored first | `go generate ./internal/component/config/yang` (195 dirs clean), `./le yang duplicates check` (0 duplicates), `./le arch tier check` (100% clean), `TestBGPYANGGroupingTopLevelAndNetworkInstance`, and `test/plugin/vrf-bgp-yang-config-validate.ci` (PASS 1/1 + 80/80 stress-repro) | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Adding `NetworkInstance` to `StructuredEvent` or `DirectBridge` method signatures leaks a non-zero value across `sync.Pool` reuse or adds heap allocations | `TestDefaultInstanceKeepsItsBytes` fails, cross-VRF event leaks instance name, or `BenchmarkDirectBridgeVRFZeroAlloc` shows `+1 allocs/op` | Clear `ev.NetworkInstance = ""` in `PutStructuredEvent`, pass `string` by value on `DirectBridge` slots, and gate with `BenchmarkDirectBridgeVRFZeroAlloc` |
| R-2 | Forked external plugins diverge from `DirectBridge` internal plugins on one or more of the 22 updated RPC/callback carriers | Parity test passes internal and fails under `registry.WrapRunnerForTest` (forced JSON RPC) | Run `TestBGPVRFWireAndBridgeParity` across all 22 carriers on both `DirectBridge` and forced-socket RPC via `registry.WrapRunnerForTest` |
| R-3 | Overlapping peer IP `192.0.2.2` in `default` and `red` collides in a missed flat map (e.g., `DeliveryGraph.pathToAddr`, `CapabilityInjector.peerByCode`, `source.peerIdx`, `report.warningKey`, `CommitManager`, or `cmd/announce`) | Two-VRF overlapping-IP test shows wrong peer, merged capabilities, overwritten warning, or shared `SourceID` | Dedicated overlapping-IP (`192.0.2.2` in `default` and `red`) isolation tests covering every single one of the 15 structures in Pillar 2 |
| R-4 | A VRF-pinned external endpoint sends an explicit `network-instance` targeting another VRF (e.g. `blue` from an endpoint pinned to `red`), attempting cross-VRF privilege escalation | Security test succeeds instead of refusing | Enforce fail-closed pinning in `plugin/server`: absent is stamped with pinned VRF, any mismatched VRF is refused with an operator error and raises `doctor-plugin-request-refused` (and see `C-2` on explicit matching VRF) |
| R-5 | Noisy VRF exhausts global report-bus warning slots (`warningCap = 1024`) and starves `default` or other VRFs | Warning-quota test evicts `default` warnings under `red` flood | Enforce per-`(source, instance)` cap (`max(1, warningCap/32)` = 32), named-VRF bus cap (`max(1, warningCap/4)` = 256), and `default`-protecting eviction in `evictOldestWarning` |
| R-6 | `ze:first-pass` parses `bus` before `network { instance ... }`, which could either falsely reject valid VRF names on first pass or skip declared-VRF validation on full pass | Config validation test rejects a declared VRF during first pass or accepts an undeclared VRF | Keep syntax + `internal`-pinning refusal in `parseSingleEndpointConfig` (first pass) and declared-VRF existence check in `ValidateBusConfig` + `ze:reference "network-instance"` (full pass) |
| R-7 | `ze-bgp-conf.yang` importing `ze-network-instance-conf` creates a compile-out dependency cycle if `ze-network-instance-conf` ever imports `ze-bgp-conf` | `./le arch tier check` or `go build -tags ze_core` fails | Keep import strictly one-way (`ze-bgp-conf` imports `ze-network-instance-conf`, matching `ze-static-conf.yang`) so `ze_bgp` remains cleanly compile-out-able |
| R-8 | Sub-plugin YANG augments on `/bgp:bgp/...` (17 per-VRF/split modules) duplicate inline definitions or fail goyang path resolution under `/network/instance/*/bgp` | `go generate ./internal/component/config/yang` or `./le yang duplicates check` fails | Factor reusable groupings (`adj_rib_in`, `filter_community`, `rib`, etc.) and reuse existing groupings via `uses` in both augment targets; verify with `./le yang duplicates check` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Default-instance BGP plugin wire compatibility, `DirectBridge` zero-alloc throughput, YANG schema compilation, `ze_bgp` compile-out, forked plugin parity, or VRF isolation between overlapping peers |
| How is it reverted? | Clean rollback of `4e-1` commits before any `4e-2+` multi-VRF reactor/plugin work consumes the new fields; default-instance wire bytes remain unchanged throughout |
| Who else touches this path? | `spec-vrf-4e-0-unwind-plugin-copies.md` (prerequisite); `4e-2+` specs (multi-VRF BGP reactor, `bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`, `bgp-rs`, `bgp-rr`, filters) will build directly on `4e-1` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `bus { endpoint exabgp-red { network-instance red; external { run ...; } } }` config | → | `ze-plugin-conf.yang`, `parseSingleEndpointConfig`, `ValidateBusConfig`, `DeliveryGraph` pinning, `fmtCache` (`omitInstance`), inbound VRF stamper & mismatch refuser | `TestVRFPinnedExternalEndpointWiring` |
| `network { instance red { bgp { ... } } }` config | → | `ze-bgp-conf.yang` (`grouping bgp-instance-config`), 17 per-VRF sub-plugin augments, `DeclaredRootEntries`, per-VRF `FilterInsertions` | `TestNetworkInstanceBGPYANGGroupingWiring` |
| Internal (`DirectBridge`) and forked (`WrapRunnerForTest` JSON RPC) BGP RPCs & callbacks with `network-instance` | → | `pkg/plugin/rpc` (`checkWireNetworkInstance`, `DirectBridge`), `pkg/plugin/sdk`, `policychain.judgeExternal`, `plugin/server` dispatch, `Coordinator` | `TestBGPVRFWireAndBridgeParityWiring` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Default-instance BGP plugin handshake, events (JSON, text, base64, `StructuredEvent`), filter calls, capabilities, route updates, commits, `ribevents`, and issue reports | `TestDefaultInstanceKeepsItsBytes` in both `internal/component/plugin/server` and `internal/component/bgp/server` pass unchanged; default-instance payloads produce exact byte-identical wire output with no `network-instance` key while delivering all default-instance events and RPCs normally | None; default-instance wire bytes must be 100% preserved for existing plugins and ExaBGP scripts |
| AC-2 | Hot-path `DirectBridge` benchmark for `StructuredEvent` delivery, `FilterSlot` (`FilterRoute.NetworkInstance()`), `ForwardCached`, `SelectRoutes`, and `UpdateRouteSel` on both `default` and named VRF `red` | Operations complete with valid `NetworkInstance` propagation and zero added heap allocations (`0 allocs/op` delta) compared to pre-`4e-1` baseline; `PutStructuredEvent` clears `NetworkInstance` to `""` before returning to `sync.Pool` | None; hot-path allocation regression is forbidden by `ai/rules/performance.md` |
| AC-3 | All 22 updated BGP wire RPC and callback carriers (`CapabilityDecl`, `UpdateRouteInput`, `ForwardCachedInput`, `ReleaseCachedInput`, `RelayStoredRouteInput`+`StoredRoute`, `SelectRoutesInput`, `SelectRefreshInput`/`Output`, `RouteMetricsInput`, `InjectWireRouteInput`, `ValidationDecision`, `EmitEventInput`, `DispatchCommandInput`, `DispatchCommandArgsInput`, `ReportIssueInput`, `FilterUpdateInput`+`FilterRoute`, `ValidateOpenInput`, `PeerReadyInput`, `SourcePolicyIdentity`, `OriginIntakeInput`, `CurrentSelectionInput`/`Output`, `CurrentExportOfferInput`/`Output`, `OriginAdmissionLookupInput`/`Output`) invoked over both `DirectBridge` and forced JSON RPC (`WrapRunnerForTest`) | Internal and forked transports deliver identical payloads and outcomes for both `default` and named VRF `red`; absent `network-instance` decodes as `default`; explicit empty `"network-instance": ""`, `"network-instance": null`, or invalid/over-length label (>15 bytes) is refused with an operator error | None; every listed carrier must pass both internal and forked parity tests and reject invalid wire values |
| AC-4 | Two overlapping peers at `192.0.2.2` configured simultaneously in `default` and in VRF `red` | All 15 Pillar 2 structures (`DeliveryGraph`, `Dissemination`, `CapabilityInjector` with atomic reload replace, `FilterInsertions` with per-VRF `anyPeerHolds`, `ExclusiveClaims` with dynamic runtime retraction, `Coordinator`, `report`/`dispatch_report` with `warningKey` + per-`(source, instance)` cap 32 + named-VRF bus cap 256 + `default`-protecting eviction, `ribevents`, `importobserve`, `source.DefaultRegistry`, `locatororigin`, `badpacket`, `cmd/announce`, `CommitManager`/`cmd/commit`, and `SourcePolicy`) deliver and track `default/192.0.2.2` and `red/192.0.2.2` independently with zero aliasing, overwrite, starvation, or cross-VRF leakage, while `ProcessManager` remains single-name | None; every listed daemon/core structure must pass an overlapping-IP isolation test |
| AC-5 | Unmodified external plugin or ExaBGP script configured under `bus { endpoint exabgp-red { network-instance red; external { run ...; } } }` | `ProcessManager` tracks one single-name process `exabgp-red` with zero `declares-only` ghost copies; daemon delivers `red` events (and only `red` events) formatted with `omitInstance = true` so standard JSON/text/base64 parsers succeed unchanged, stamps absent `network-instance` on inbound routes/commands/capabilities/OPEN-validations/reports from `exabgp-red` with `red`, and refuses cross-VRF mismatch fail-closed with `doctor-plugin-request-refused`; configuring `network-instance` on a built-in `internal` endpoint or naming an undeclared VRF is refused with an operator error naming the fix | Explicit matching `"network-instance": "red"` from a `red`-pinned endpoint is governed by `C-2` (default recommendation: accepted as matching, any other VRF refused) |
| AC-6 | Configuration containing both top-level `bgp { ... }` and `network { instance red { bgp { ... } } }` including per-VRF sub-plugin blocks (`adj_rib_in`, `filter_community`, `filter_irr`, `gr`, `hostname`, `llnh`, `rib` `rib-settings`, `role`, `softver`, `rpki` peer policy, `rs` peer policy, and the 6 NLRI payload modules) | Compiles, validates, parses, and serializes cleanly via `grouping bgp-instance-config` and shared sub-plugin groupings; `./le yang duplicates check` reports zero duplicate declarations; `./le arch tier check` passes with `ze_bgp` compile-out intact | Top-level-only leaves (`as-notation`, `drain-on-shutdown`), split router-global containers (`rib` read-only `config false` `container rib`, `rpki` RTR servers, `rs` worker queue size), and the 4 router-global sub-plugin modules (`bmp`, `ls_export`, `epe`, `healthcheck`) remain under top-level `/bgp:bgp` only because they configure process- or router-wide collectors/servers/read-only placeholders shared across all VRFs |
| AC-7 | `SourcePolicy` import-policy reload on peer `192.0.2.2` in VRF `red` while peer `192.0.2.2` runs in `default` | `SourcePolicyIdentity` scopes prepare/apply/abort/finalize to `(red, 192.0.2.2)`, draining and settling only `red` sources in the single multi-VRF owner plugin while `default/192.0.2.2` continues forwarding uninterrupted | None; cross-VRF drain interference is never permitted |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures BGP peers with the same IP `192.0.2.2` in `default` and in `network instance red bgp` | `ze-bgp-conf` `grouping bgp-instance-config` → `config` validation → `DeliveryGraph` (`peerKey{instance, addr}`), `CapabilityInjector`, `FilterInsertions`, `source.DefaultRegistry`, `report` | `TestOverlappingPeerIsolationAcrossVRFs` |
| 2 | Attaches an unmodified ExaBGP script to VRF `red` via `bus { endpoint exabgp-red { network-instance red; external { run ...; } } }` | `ze-plugin-conf` validation (`first_pass` + `ValidateBusConfig`) → single-name `ProcessManager` → `plugin/server` event filter (`omitInstance`) & inbound VRF stamper → `Coordinator` | `TestVRFPinnedExternalEndpointFilteringAndStamping` and `test/plugin/vrf-pinned-external-endpoint.ci` |
| 3 | Runs a built-in or third-party VRF-aware BGP plugin both in-process (`DirectBridge`) and forked (`process separate`) | `pkg/plugin/sdk` ↔ `DirectBridge` / TLS RPC (`checkWireNetworkInstance`) ↔ `plugin/server` ↔ `Coordinator` with `network-instance` | `TestBGPVRFWireAndBridgeParity` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestDefaultInstanceKeepsItsBytes` (`plugin/server` & `bgp/server`) | AC-1: default-instance JSON, text, base64, and `StructuredEvent` wire bytes unchanged | |
| `BenchmarkDirectBridgeVRFZeroAlloc` (`pkg/plugin/rpc`) | AC-2: zero added heap allocations on `DirectBridge` hot paths and `PutStructuredEvent` reset | |
| `TestRPCNetworkInstanceWireCodecAndRejectEmpty` (`pkg/plugin/rpc`) | AC-3: absent=`default`, named=`red`, explicit `""`/`null`/invalid label refused across all 22 RPC/callback carriers | |
| `TestBGPVRFWireAndBridgeParity` (`internal/component/plugin/server`) | AC-3: internal `DirectBridge` and forked `WrapRunnerForTest` RPC parity for `default` and `red` | |
| `TestEventFormatNetworkInstanceAndOmitInstance` (`internal/component/bgp/format` & `bgp/server`) | AC-1, AC-5: JSON/text emit `network-instance` for `red` when `!omitInstance`, omit when `default` or `omitInstance=true`, base64 unchanged, `fmtCache` separates cached slices | |
| `TestDeliveryGraphAndDisseminationOverlappingIP` (`internal/component/plugin/server`) | AC-4: `192.0.2.2` in `default` and `red` (both `/bgp/peer/...` and `/network/instance/red/bgp/peer/...`) isolated in `DeliveryGraph` and `Dissemination` | |
| `TestCapabilityInjectorPerInstanceAndReloadReplace` (`internal/component/plugin`) | AC-4: per-VRF global/peer caps, atomic `ReplacePluginCapabilities`, and surviving OPEN-policy entries across VRFs | |
| `TestFilterInsertionsPerVRFTreeAndAnyPeer` (`internal/component/bgp/config`) | AC-4: per-VRF `bgpTree` insertions; `anyPeerHolds` in `red` does not leak into `default`; pinned external insertions stay in pinned VRF | |
| `TestExclusiveClaimsPerInstanceAndDynamicRetraction` (`internal/component/plugin/server`) | AC-4: `claimScope{instance, token}`, dynamic runtime retraction, and `UnheldRoles(instance, procs, eligible)` | |
| `TestReportWarningKeyAndPerInstanceQuota` (`internal/core/report` & `plugin/server`) | AC-4: `warningKey` includes `networkInstance`; per-`(source, instance)` cap (32) and named-VRF bus cap (256) cannot starve or evict `default` warnings | |
| `TestCoreRegistriesOverlappingIP` (`source`, `ribevents`, `importobserve`, `locatororigin`, `badpacket`, `cmd/announce`, `transaction`, `cmd/commit`, `policychain`) | AC-4: `192.0.2.2` in `default` and `red` isolated across every core/BGP registry and `ribevents` JSON/arg size bounds | |
| `TestSourcePolicyPerVRFDrainIsolation` (`internal/component/plugin/server`) | AC-7: `SourcePolicyIdentity` drains/settles only `(red, 192.0.2.2)` without disturbing `(default, 192.0.2.2)` | |
| `TestVRFPinnedExternalEndpointFilteringAndStamping` (`internal/component/plugin/server` & `config`) | AC-5: `first_pass` + `ValidateBusConfig` checks, outbound filtering (`omitInstance`), inbound VRF stamping, cross-VRF mismatch refusal (`doctor-plugin-request-refused`), single-name process, refusal on `internal` endpoints | |
| `TestBGPYANGGroupingTopLevelAndNetworkInstance` (`internal/component/bgp/yang` & `internal/component/config`) | AC-6: `grouping bgp-instance-config` + all 17 per-VRF/split sub-plugin augments validate under both `/bgp` and `/network/instance/*/bgp`; router-global blocks stay top-level only; zero YANG duplicates | |
| `TestOverlappingPeerIsolationAcrossVRFs` (`internal/component/plugin/server`) | User Story 1 end-to-end isolation across config, `DeliveryGraph`, `CapabilityInjector`, `FilterInsertions`, `source.DefaultRegistry`, and `report` | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Wire `network-instance` label length (`checkWireNetworkInstance`) | 1..15 bytes (`network-instance-label`) | 15 bytes | 0 bytes (explicit `""` refused) | 16 bytes (refused) |
| Per-`(source, instance)` active warning cap (`max(1, warningCap/32)` at default `warningCap=1024`) | 1..32 active warnings | 32 (admitted) | 0 (N/A — quota floor is 1) | 33 (33rd warning bounded/evicts within that `(source, instance)` only, never `default`) |
| Named-VRF aggregate active warning cap (`max(1, warningCap/4)` at default `warningCap=1024`) | 1..256 active warnings across all named VRFs | 256 (admitted) | 0 (N/A — quota floor is 1) | 257 (evicts oldest named-VRF warning, never a `default` warning) |
| `ribevents.ValidationRoute` `JSONSizeBound` with max `network-instance` label | 0..15-byte label inside wire buffer | 15-byte label fits within `JSONSizeBound` | N/A | 16-byte label refused before serialization |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `vrf-pinned-external-endpoint` | `test/plugin/vrf-pinned-external-endpoint.ci` | Unmodified external plugin / ExaBGP script pinned via `bus { endpoint <name> { network-instance red; external { ... } } }` receives `red` events (standard wire format) and originates into `red` without touching `default`, while cross-VRF payload is refused | |
| `vrf-bgp-yang-config-validate` | `test/plugin/vrf-bgp-yang-config-validate.ci` | `ze config validate` accepts valid `network { instance red { bgp { ... } } }` (with per-VRF sub-plugin blocks) and refuses invalid `bus > endpoint > network-instance` (undeclared VRF, `internal` endpoint) and router-global blocks placed inside a VRF with exact fix | |

### Interop Tests (Scope: protocol)
N/A in `4e-1` — this spec builds the wire/server/bridge/YANG foundation without yet opening VRF TCP sessions in the BGP reactor; real peer-to-peer VRF BGP interop scenarios land in `4e-2+` once the multi-VRF BGP reactor connects sockets inside Linux VRFs.

## Subsystems changed
- `pkg/plugin/rpc` - add optional `NetworkInstance` (`json:"network-instance,omitempty"`) across all 22 BGP RPC/callback carriers, `StructuredEvent` (+ `PutStructuredEvent` reset), `FilterRoute.NetworkInstance()`, `DirectBridge` slots, and shared `checkWireNetworkInstance` raw-JSON decode check
- `pkg/plugin/sdk` - thread optional `NetworkInstance` through SDK engine methods and callback wrappers preserving internal/forked parity and zero-alloc `DirectBridge` paths
- `internal/core/ipc/yang` - add optional `network-instance` leaves to BGP plugin RPCs in `ze-plugin-engine.yang` and `ze-plugin-callback.yang`
- `internal/core/report` - add `NetworkInstance` to `Issue` (`omitempty`) and `warningKey`, define `CodeReportQuotaExceeded = "doctor-report-quota-exceeded"` beside `CodeReportBusFull`, and enforce per-`(source, instance)` cap (`warningCap/32`), named-VRF bus cap (`warningCap/4`), and `default`-protecting eviction
- `internal/core/bgp/ribevents` - add optional `NetworkInstance` (`omitempty`) to `BestChangeBatch`, `ReplayPage`, `ValidationRoute` (`JSONSizeBound`), `RecoveryRequest` (`AppendRecoveryArgs`/`ParseRecoveryArgs`), `FlowSpecChange`, `SelectionDeferredEvent`/`SelectionCompleteEvent`, and per-instance deferral map
- `internal/core/source` - key peer `SourceID` reverse index `peerIdx` by `peerSourceKey{instance, ip}`
- `internal/core/locatororigin` - scope SRv6 locator-originator snapshots (`sourceKey{instance, source}`) and `Resolve` by `network-instance`
- `internal/core/badpacket` - add optional `NetworkInstance` (`omitempty`) to `PacketRecord`
- `internal/component/config` - validate `bus > endpoint > network-instance` in `first_pass.go` (syntax + refuse `internal`) and `bus_validate.go` (refuse undeclared VRF via `ze:reference "network-instance"`), derive `AddressFamilyValidator` from `registry.AllFamilies()`, fix `PluginConfig` `rangeValCopy` loops, and update positional slot pins in `yang_schema_order_test.go`
- `internal/component/policy` - strip `network/instance/<name>` prefix in `chainLeafAt` (`reference_source.go`) so filter-chain references inside `/network/instance/*/bgp/filter/...` resolve cleanly
- `internal/component/plugin` - scope `CapabilityInjector` (global, `capPeerKey{instance, selector}`, atomic `ReplacePluginCapabilities`), `PluginConfig.NetworkInstance`, and `Coordinator` routing by `network-instance`
- `internal/component/plugin/all` - update positional list slot pins in `positional_list_order_test.go` for `network > instance > bgp`
- `internal/component/plugin/registry` - support per-VRF active-plugin checks for `FilterInsertions`, VRF-pinned endpoint metadata, and `RegistrySnapshot.builtinFamilies` capture/restore for `registry.AllFamilies()`
- `internal/component/plugin/server` - scope `DeliveryGraph` (`peerKey{instance, addr}`, VRF peer paths), `Dissemination`, `ExclusiveClaims` (`claimScope{instance, token}` + dynamic retraction + `UnheldRoles`), `dispatch_report` (per-instance quota), `SourcePolicy` (`SourcePolicyIdentity.NetworkInstance`), register `report.CodeReportQuotaExceeded` (`doctor-report-quota-exceeded`) via `diagnostic.Register` in `doctor_codes.go`, and implement VRF-pinned external endpoint event filtering and inbound VRF stamping / mismatch refusal (`doctor-plugin-request-refused`)
- `internal/component/plugin/yang` - add `network-instance` leaf (type `zt:network-instance-name`) to `bus > endpoint` in `ze-plugin-conf.yang`
- `internal/component/bgp/format` - emit optional `network-instance` in JSON (`appendPeerJSON`/`peerMap`) and text BGP event formatters for non-default instances when `!omitInstance` (preserving `TestDefaultInstanceKeepsItsBytes` and leaving `format/base64.go` unchanged)
- `internal/component/bgp/server` - thread `PeerInfo.NetworkInstance` into `StructuredEvent` and key `fmtCache` on `(encoding, format, omitInstance)` to omit `network-instance` for VRF-pinned VRF-unaware external endpoints
- `internal/component/bgp/filterapi` - add `NetworkInstance` to `PeerFilterInfo`
- `internal/component/bgp/policychain` - add `NetworkInstance` to `ExternalRoute` and thread into `rpc.FilterUpdateInput` in `judgeExternal`
- `internal/component/bgp/config` - evaluate `FilterInsertions` (including `anyPeerHolds` and pinned external endpoints) per VRF `bgpTree` and validate `network/instance/*/bgp` config resolution
- `internal/component/bgp/importobserve` - add `NetworkInstance` to `importobserve.Session`
- `internal/component/bgp/transaction` - scope `CommitManager` open named commits by `commitKey{instance, name}`
- `internal/component/bgp/plugins/cmd/announce` - scope tracked on-demand origination registry (`tagEntry`) by `network-instance`
- `internal/component/bgp/plugins/cmd/commit` - thread `network-instance` through named commit commands
- `internal/component/bgp/yang` - extract `grouping bgp-instance-config` in `ze-bgp-conf.yang`, keep `as-notation`/`drain-on-shutdown`/`ze:related` top-level only, import `ze-network-instance-conf` one-way, and augment `/network-instance:network/network-instance:instance` with `container bgp`
- `internal/component/bgp/plugins/adj_rib_in/yang` - factor `grouping pre-policy-rib-config` and augment `/network/instance/*/bgp` alongside `/bgp`
- `internal/component/bgp/plugins/filter_community/yang` - factor `grouping community-sets`, reuse `community-filter-fields`, and augment `/network/instance/*/bgp` alongside `/bgp`
- `internal/component/bgp/plugins/filter_irr/yang` - augment `/network/instance/*/bgp` peer/group paths reusing `irr-session-config`
- `internal/component/bgp/plugins/gr/yang` - augment `/network/instance/*/bgp` peer/group paths reusing GR/LLGR groupings
- `internal/component/bgp/plugins/hostname/yang` - augment `/network/instance/*/bgp` peer/group paths reusing hostname grouping
- `internal/component/bgp/plugins/llnh/yang` - augment `/network/instance/*/bgp` peer/group paths reusing LLNH grouping
- `internal/component/bgp/plugins/rib/yang` - reuse existing `grouping rib-settings` to augment `/network/instance/*/bgp` (and its `group`/`peer`/`group/peer` targets) while keeping read-only `config false` `container rib` top-level only
- `internal/component/bgp/plugins/role/yang` - augment `/network/instance/*/bgp` peer/group paths reusing role grouping
- `internal/component/bgp/plugins/rpki/yang` - augment `/network/instance/*/bgp` peer/group paths reusing `rpki-peer-policy` while keeping `rpki` RTR cache servers top-level only
- `internal/component/bgp/plugins/rs/yang` - augment `/network/instance/*/bgp` peer/group paths reusing `rs-session-config`/`rs-behavior-config` while keeping `route-server` worker queue size top-level only
- `internal/component/bgp/plugins/softver/yang` - augment `/network/instance/*/bgp` peer/group paths reusing softver grouping
- `internal/component/bgp/plugins/nlri/evpn/yang` - augment `/network/instance/*/bgp` route payload choice reusing EVPN grouping
- `internal/component/bgp/plugins/nlri/flowspec/yang` - augment `/network/instance/*/bgp` route payload choice reusing FlowSpec grouping
- `internal/component/bgp/plugins/nlri/mup/yang` - augment `/network/instance/*/bgp` route payload choice reusing MUP grouping
- `internal/component/bgp/plugins/nlri/mvpn/yang` - augment `/network/instance/*/bgp` route payload choice reusing MVPN grouping
- `internal/component/bgp/plugins/nlri/srpolicy/yang` - augment `/network/instance/*/bgp` route payload choice reusing SR-Policy grouping
- `internal/component/bgp/plugins/nlri/vpls/yang` - augment `/network/instance/*/bgp` route payload choice reusing VPLS grouping

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/plugin/yang/ze-plugin-conf.yang` (`bus > endpoint > network-instance`), `internal/component/bgp/yang/ze-bgp-conf.yang` (`grouping bgp-instance-config` + `/network/instance/*/bgp`), `internal/core/ipc/yang/{ze-plugin-engine,ze-plugin-callback}.yang`, and the 17 per-VRF/split BGP sub-plugin `yang/` modules |
| YANG validation constraints | Yes | `bus > endpoint > network-instance` uses `zt:network-instance-name` from `ze-types.yang`; shared BGP grouping preserves all existing native YANG constraints; wire decode enforces `network-instance-label` (1..15 bytes) |
| YANG custom validators | Yes | `internal/component/config/first_pass.go` (`parseSingleEndpointConfig`) refuses pinning on `internal` endpoints and invalid syntax; `internal/component/config/bus_validate.go` (`ValidateBusConfig`) + `ze:reference "network-instance"` refuses undeclared VRF names |
| CLI commands/flags | No | No new top-level CLI commands in `4e-1`; existing `announce`/`commit` command handlers gain internal VRF scoping |
| CLI grammar (keyword before value) | N-A | No new CLI command grammar added |
| Editor autocomplete | Yes | Automatic via `zt:network-instance-name` (`ze:reference "network-instance"`) on `bus > endpoint > network-instance` and via shared YANG grouping under `network instance <name> bgp` |
| Functional test for new RPC/API | Yes | `test/plugin/vrf-pinned-external-endpoint.ci` and `test/plugin/vrf-bgp-yang-config-validate.ci` |
| Pipe completeness | N-A | No new command output surfaces added |
| Env var registration | No | No new environment variables |
| Doctor check for runtime dependencies | No | No new OS/kernel/socket dependencies (Linux VRF checks already live in `4a`/`4b`) |
| Doctor code per problem class | Yes | Cross-VRF request mismatch from a VRF-pinned external endpoint refuses fail-closed and raises existing `doctor-plugin-request-refused` (runtime, `internal/component/plugin/server/`); per-instance report-bus quota overflow bounds active warnings within the offending `(source, instance)` and logs a throttled warning carrying `report.CodeReportQuotaExceeded` (`doctor-report-quota-exceeded`, constant defined beside `CodeReportBusFull` in `internal/core/report/` and its `diagnostic.CodeMeta` registered via `diagnostic.Register` in `internal/component/plugin/server/doctor_codes.go`) while preserving `default` warnings |
| Prometheus counters/metrics | No | Existing plugin/report metrics unchanged in `4e-1`; per-VRF BGP session metrics belong to `4e-2+` |
| BGP family surface (new SAFI / capability / attribute) | No | No new address family, capability code, or path attribute |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/network-instance.md` and `features/plugins.md` (record `bus > endpoint > network-instance` pinning and `/network/instance/*/bgp` shared schema foundation; live BGP-in-VRF sessions stay noted as `4e-2+`) |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md` (`bus > endpoint > network-instance`, `network > instance > bgp` grouping) |
| 3 | CLI command added/changed? | No | No CLI command grammar changes in `4e-1` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/process-protocol.md`, `docs/architecture/api/ipc_protocol.md`, `docs/architecture/api/architecture.md` |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md`, `docs/architecture/plugin/plugin-system.md` |
| 6 | Has a user guide page? | Yes | `docs/guide/plugins.md`, `docs/guide/network-instances.md`, `docs/architecture/exabgp-bridge.md` (VRF-pinned external/ExaBGP endpoints) |
| 7 | Wire format changed? | No | BGP RFC wire format unchanged; plugin RPC JSON/text updated under item 8; base64 `upd` unchanged |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, `docs/plugin-development/README.md` |
| 9 | RFC behavior implemented, changed, or newly proven? | No | Foundation plumbing only; RFC 4364 L3VPN and multi-VRF BGP sessions land in `4e-2+` |
| 10 | Test infrastructure changed? | No | Uses existing `WrapRunnerForTest` and `.ci` runner |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Foundation prerequisite; operator-visible BGP-in-VRF capability lands in `4e-2+` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/plugin/plugin-system.md`, `docs/architecture/api/architecture.md`, `docs/architecture/api/process-protocol.md`, `docs/architecture/bgp/README.md`, `docs/architecture/diagnostics/production-diagnostics.md` |
| 13 | Route metadata keys added/changed? | No | None (`network-instance` is a first-class wire/struct field, not a `meta/*` key) |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No new plugin or event type name; existing payloads gain optional `network-instance` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived via `./le spec citation anchors spec plan/post-release/features/spec-vrf-4e-1-bgp-vrf-foundation.md`; implementation phases update anchored sections in `docs/architecture/api/{process-protocol,ipc_protocol,architecture,capability-contract,commands}.md`, `docs/architecture/plugin/{plugin-system,rib-storage-design}.md`, `docs/architecture/bgp/README.md`, `docs/architecture/config/{syntax,yang-config-design}.md`, `docs/architecture/exabgp-bridge.md`, and `docs/plugin-development/protocol.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Verify and update examples in `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, `docs/guide/plugins.md`, and `docs/guide/network-instances.md` |

### Public Pages (BLOCKING when an operator sees the change)
Populated from direct searches over `features/`, `docs/guide/`, `docs/features/`, `docs/comparison.md`, and `website/` (`rg -l 'network-instance|bus.*endpoint|exabgp.*plugin' features/ docs/guide/ docs/features/ docs/comparison.md website/compare/ website/use-cases/ website/faq/ website/labs/ website/guides/`; note `./le doc pages list` could not stat `../wiki/.git` inside this sandbox, so wiki pages are identified from the matching `docs/guide/` pages for the standard wiki sync).

| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/network-instance.md`, `features/plugins.md` | Must document `bus > endpoint > network-instance` pinning for external/ExaBGP scripts and `/network/instance/*/bgp` shared schema foundation (while keeping live multi-VRF BGP sessions attributed to `4e-2+`) | Phase 5 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/network-instances.md`, `docs/guide/plugins.md`, `docs/guide/configuration.md` | `network-instances.md` and `plugins.md` do not yet describe VRF-pinned external/ExaBGP `bus > endpoint > network-instance` syntax or `/network/instance/*/bgp` schema structure | Phase 5 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: rg -l 'network-instance|bus.*endpoint|exabgp.*plugin' website/use-cases/ website/faq/ website/labs/ website/guides/` returned no pages describing BGP VRF bus pinning or VRF BGP config blocks | No website-only page is contradicted by this foundation spec (operator-visible BGP-in-VRF guides belong to `4e-2+`) | N/A |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: rg -l 'network-instance|bus.*endpoint|exabgp.*plugin' docs/comparison.md website/compare/` | Foundation plumbing only; comparison rows for BGP-in-VRF flip when `4e-2+` enables live VRF BGP sessions | N/A |
| Wiki (`grep -il "network-instance\|plugins" ../wiki/*.md`) | Wiki mirrors of `docs/guide/network-instances.md`, `docs/guide/plugins.md`, `docs/guide/configuration.md` | Follow the `docs/guide/` updates made in Phase 5 | wiki sync |

## Design presentation

### What changes

This spec builds the Option B2 multi-VRF foundation across BGP's plugin wire protocol, in-process `DirectBridge`, daemon/core registries, external/ExaBGP bus configuration, and BGP YANG schema — while keeping every built-in plugin strictly single-process and every default-instance wire byte unchanged.

1. **Optional `network-instance` wire contract (`pkg/plugin/rpc`, `pkg/plugin/sdk`, `bgp/format`, `bgp/server`, `ribevents`, `policychain`):** All 22 BGP plugin RPC/callback carriers, `StructuredEvent`, JSON/text event formatters, and `ribevents` gain an optional `network-instance` string (`omitempty`, absent = `default`). Default-instance wire bytes remain byte-identical (`TestDefaultInstanceKeepsItsBytes`), `DirectBridge` adds zero heap allocations (`PutStructuredEvent` resets `NetworkInstance`), base64 `upd` framing is untouched, and an explicit empty `"network-instance": ""` or `null` or label over 15 bytes is refused on JSON decode.
2. **VRF-scoped daemon and core structures with single-name process management:** All 15 daemon/server/core registries (`DeliveryGraph`, `Dissemination`, `CapabilityInjector`, `FilterInsertions`, `ExclusiveClaims`, `Coordinator`, `report`/`dispatch_report`, `ribevents`, `importobserve`, `source.DefaultRegistry`, `locatororigin`, `badpacket`, `cmd/announce`, `CommitManager`/`cmd/commit`, `SourcePolicy`) key peer/route/warning state by `(network-instance, ...)` so identical peer IPs such as `192.0.2.2` in `default` and `red` never collide, and a noisy VRF cannot starve `default` warnings (per-`(source, instance)` cap 32, named-VRF bus cap 256, `default`-protecting eviction). `ProcessManager`, startup, restart, TLS tokens, and commit participants stay strictly single-name.
3. **VRF-pinned external and ExaBGP endpoints (`ze-plugin-conf.yang`, `config`, `plugin/server`):** Operators attach any unmodified external plugin or ExaBGP script to a named VRF via `bus { endpoint <name> { network-instance <vrf>; external { run ...; } } }`. Config validation refuses pinning on `internal` endpoints and refuses undeclared VRFs. At runtime, the daemon delivers only `<vrf>` events to `<name>` with `network-instance` omitted (`omitInstance = true`), stamps absent `network-instance` on inbound requests with `<vrf>`, and refuses cross-VRF requests fail-closed (`doctor-plugin-request-refused`).
4. **Shared BGP YANG groupings (`ze-bgp-conf.yang` + 17 sub-plugin modules):** `ze-bgp-conf.yang` factors `grouping bgp-instance-config` and instantiates it at both top-level `bgp` (which retains `as-notation`, `drain-on-shutdown`, and `ze:related`) and `/network/instance/*/bgp` (importing `ze-network-instance-conf` one-way to preserve `ze_bgp` compile-out; `4e-1` does not modify or duplicate `grouping peer-fields`'s pre-existing `container bfd`, reusing the existing `grouping peer-fields` untouched while moving that pre-existing `container bfd` into BFD's compound-gated augment remains owned by P1 `spec-yang-feature-opt-in-missing-build-refusal.md`). All 21 augmenting BGP sub-plugin YANG modules are classified: 14 purely per-VRF and 3 split (`rib`, `rpki`, `rs`) augment `/network/instance/*/bgp` via shared groupings with zero YANG duplicates, while 4 router-global modules (`bmp`, `ls_export`, `epe`, `healthcheck`) and the split router-global containers (`rib` read-only `config false` `container rib`, `rpki` RTR servers, `rs` worker queue size) stay top-level only.

### Before and after

```mermaid
flowchart LR
    subgraph Engine["Ze Daemon (Single-Name ProcessManager)"]
        DG["DeliveryGraph\npeerKey{instance, addr}"]
        CI["CapabilityInjector\ncapPeerKey{instance, sel}"]
        RB["Report Bus\nwarningKey{src, inst, code, subj}\nper-instance quota"]
        FC["Event Format Cache\n(encoding, format, omitInstance)"]
    end

    Builtin["Built-in VRF-Aware Plugin\n(single process, e.g. bgp-rib)\nDirectBridge / JSON RPC"]
    Pinned["Unmodified ExaBGP / External Script\nbus endpoint exabgp-red\nnetwork-instance red"]

    DG --> FC
    FC -->|"default: no network-instance\nred: network-instance=red"| Builtin
    Builtin -->|"RPC with optional network-instance\n(absent=default, '' refused)"| DG
    FC -->|"red events only\nomitInstance=true (standard bytes)"| Pinned
    Pinned -->|"standard RPC (no VRF field)\ndaemon stamps red, refuses mismatch"| DG
```

1. **VRF-pinned ExaBGP / external endpoint configuration**

Before (cannot pin an unmodified external/ExaBGP script to VRF `red`; only `default` exists):

```text
bus {
    endpoint exabgp-peer {
        external {
            run "ze exabgp plugin -- ./my-script.py";
        }
    }
}
```

After (explicit VRF pinning on any `external` endpoint; refused on `internal` endpoints and undeclared VRFs):

```text
network {
    instance red {
        table 1000;
        bgp {
            router-id 10.0.0.1;
            session { asn { local 65001; } }
            peer ce-red {
                connection { remote { ip 192.0.2.2; } }
                session { asn { remote 65100; } }
            }
        }
    }
}

bus {
    endpoint exabgp-red {
        network-instance red;
        external {
            run "ze exabgp plugin -- ./my-script.py";
        }
    }
}
```

2. **BGP JSON event wire frame (default vs named VRF vs VRF-pinned external script)**

Before (flat single-instance state event, exact shape pinned by `TestDefaultInstanceKeepsItsBytes`):

```text
{"type":"bgp","bgp":{"message":{"type":"state"},"peer":{"group":"g1","local":{"address":"192.0.2.1","as":65001},"name":"p1","router-id":"192.0.2.1","remote":{"address":"192.0.2.2","as":65002,"router-id":"192.0.2.2"}},"peer-owner":7,"connection-id":"8","state":"up","destination-session":"9","session-generation":"10"}}
```

After — `default` instance (byte-identical to before, `TestDefaultInstanceKeepsItsBytes` unchanged) AND `red` event sent to `exabgp-red` (`omitInstance = true`, byte-identical standard shape):

```text
{"type":"bgp","bgp":{"message":{"type":"state"},"peer":{"group":"g1","local":{"address":"192.0.2.1","as":65001},"name":"p1","router-id":"192.0.2.1","remote":{"address":"192.0.2.2","as":65002,"router-id":"192.0.2.2"}},"peer-owner":7,"connection-id":"8","state":"up","destination-session":"9","session-generation":"10"}}
```

After — `red` event sent to a VRF-aware built-in or non-pinned plugin (`omitInstance = false`):

```text
{"type":"bgp","bgp":{"message":{"type":"state"},"peer":{"group":"g1","local":{"address":"192.0.2.1","as":65001},"name":"p1","router-id":"192.0.2.1","remote":{"address":"192.0.2.2","as":65002,"router-id":"192.0.2.2"}},"network-instance":"red","peer-owner":7,"connection-id":"8","state":"up","destination-session":"9","session-generation":"10"}}
```

3. **BGP plugin RPC wire frame (`update-route`)**

Before (always targets `default`):

```text
{"rpc":"ze-plugin-engine:update-route","input":{"peer":"192.0.2.2","update":"announce route 203.0.113.0/24 next-hop self"}}
```

After — `default` (omitted, byte-identical), named VRF `red` (accepted), explicit empty (refused):

```text
Default:  {"rpc":"ze-plugin-engine:update-route","input":{"peer":"192.0.2.2","update":"announce route 203.0.113.0/24 next-hop self"}}
VRF red:  {"rpc":"ze-plugin-engine:update-route","input":{"network-instance":"red","peer":"192.0.2.2","update":"announce route 203.0.113.0/24 next-hop self"}}
Invalid:  {"rpc":"ze-plugin-engine:update-route","input":{"network-instance":"","peer":"192.0.2.2","update":"..."}}
          -> refused: network-instance must not be empty; omit the field for the default network instance
```

4. **Validation refusal when pinning a built-in `internal` endpoint or targeting an undeclared VRF**

Before (no `network-instance` leaf on `bus > endpoint`):

```text
unknown statement: network-instance
```

After (`internal` endpoint refusal on first pass, undeclared VRF refusal in `ValidateBusConfig`):

```text
bus endpoint bgp-rib: network-instance pinning is only supported on external endpoints (built-in internal plugins serve all configured network instances in one process)
  fix: remove network-instance from bus endpoint bgp-rib

bus endpoint exabgp-red: unknown network-instance "red"
  fix: define network instance red before referencing it, or change bus endpoint exabgp-red network-instance
```

5. **Overlapping peer `192.0.2.2` in `default` and `red`**

Before (both peers hash onto `"192.0.2.2"` in `DeliveryGraph`, `CapabilityInjector`, `source.DefaultRegistry`, `report.warningKey`, `CommitManager`, and `cmd/announce`, causing cross-VRF collisions):

```text
DeliveryGraph["192.0.2.2"]        <- red overwrites default
source.peerIdx[192.0.2.2]         <- red aliases default's SourceID
report.warningKey{src,code,subj}  <- red warning overwrites default warning; flood evicts default
```

After (strictly isolated by `network-instance`, single-name `ProcessManager` unchanged):

```text
DeliveryGraph[peerKey{"default", "192.0.2.2"}] != DeliveryGraph[peerKey{"red", "192.0.2.2"}]
source.peerIdx[peerSourceKey{"default", 192.0.2.2}] != source.peerIdx[peerSourceKey{"red", 192.0.2.2}]
report.warningKey{src, "red", code, subj} capped at 32 per (source, instance) / 256 named-VRF total; default warnings protected
```

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Per-VRF copies of each built-in plugin (Option A) | Reversed by `plan/records/ruling-vrf-single-process-protocols.md`: PE scaling wall (650–2,600 processes, duplicated RPKI/IRR tables), breaks RFC 4364 L3VPN/EVPN cross-VRF attribute preservation, and requires composite `(instance, name)` plugin-host rewrite |
| Separate VRF RPC method names alongside existing BGP RPCs | Violates `ai/rules/no-layering.md` and doubles the plugin SDK/wire surface; optional `network-instance` (`omitempty`, absent = `default`) keeps one protocol with byte-identical default frames |
| `*string` pointer field for `NetworkInstance` in `pkg/plugin/rpc` to distinguish absent vs empty | Allocates a heap string header on every named-VRF call on `DirectBridge`, violating zero-alloc hot-path requirements; `string` + `checkWireNetworkInstance` on JSON decode achieves zero allocations on `DirectBridge` and exact absent-vs-empty rejection on wire |
| Importing `internal/core/networkinstance.Scope` directly into `pkg/plugin/rpc` | Forbidden by Go module visibility (`pkg/` is external SDK API and cannot import `internal/`); `pkg/plugin/rpc` keeps public `string` + `checkWireNetworkInstance`, while `internal/` packages convert through `networkinstance.ScopeFromWire` |
| Duplicate `ze-bgp-conf.yang` container under `/network/instance/*/bgp` | Forbidden by `docs/architecture/config/yang-config-design.md` (`## Design decisions`, 2026-12-21) and `./le yang duplicates check` |
| Wrapping base64 `upd` frames with a VRF prefix | Forbidden by `docs/architecture/exabgp-bridge.md` (`## Design decisions`, 2026-11-27: base64 `upd` carries only BGP header + body); VRF-pinned base64 endpoints rely on daemon-side `DeliveryGraph` filtering |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Confirm the 14/3/4 classification of the 21 BGP sub-plugin YANG modules augmenting `/bgp:bgp` (see Pillar 4 table): specifically whether `healthcheck` stays router-global only (alongside `bmp`, `ls_export`, `epe`, plus read-only `config false` `container rib` in `ze-rib.yang`, `rpki` RTR servers, `rs` worker queue size, `as-notation`, and `drain-on-shutdown`) | (a) Recommended: keep `bmp`, `ls_export`, `epe`, `healthcheck`, `as-notation`, `drain-on-shutdown`, read-only `container rib`, `rpki` RTR servers, and `rs` worker queue size router-global under `/bgp`, and put the 14 purely per-VRF modules + `rib` `rib-settings` + `rpki`/`rs` peer policies under `/network/instance/*/bgp`; (b) Also instantiate `healthcheck` per-VRF under `/network/instance/*/bgp` | (a) Decided 2026-12-26 (owner approved "all (a)") |
| C-2 | On a VRF-pinned external endpoint (`bus { endpoint exabgp-red { network-instance red; external { ... } } }`), how should the daemon treat an inbound RPC that explicitly sends `"network-instance": "red"` (matching its pin)? | (a) Recommended: accept absent (stamped `red`) and explicit matching `"red"`, refuse any other VRF fail-closed with `doctor-plugin-request-refused`; (b) Refuse any explicit `network-instance` field on a pinned endpoint (only absent allowed) | (a) Decided 2026-12-26 (owner approved "all (a)") |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add `network-instance` leaf to `ze-plugin-conf.yang`, extract `grouping bgp-instance-config` and `/network/instance/*/bgp` augment in `ze-bgp-conf.yang`, add `NetworkInstance string` fields to all 22 `pkg/plugin/rpc` carriers, `StructuredEvent`, `DirectBridge` slots, `filterapi.PeerFilterInfo`, and `policychain.ExternalRoute`, and write failing wiring tests.
   - Tests: `TestVRFPinnedExternalEndpointWiring`, `TestNetworkInstanceBGPYANGGroupingWiring`, `TestBGPVRFWireAndBridgeParityWiring`
   - Verify: every entry point compiles and is reachable; wiring tests fail because behavior is not yet wired.
2. **Phase: Wire Contract, Formatters & `DirectBridge` Parity** -- implement `checkWireNetworkInstance` (absent = `default`, explicit `""`/`null`/invalid >15-byte label refused) across all 22 `pkg/plugin/rpc` carriers, update `DirectBridge` slots and `PutStructuredEvent` cleanup, thread `NetworkInstance` through `pkg/plugin/sdk`, `internal/core/ipc/yang/`, `internal/component/bgp/format/` (`appendPeerJSON`, `peerMap`, text header; `base64.go` unchanged), `internal/component/bgp/server/` (`fmtCache` keyed on `(encoding, format, omitInstance)`), `filterapi`, `policychain`, and `internal/core/bgp/ribevents/`.
   - Tests: `TestDefaultInstanceKeepsItsBytes`, `BenchmarkDirectBridgeVRFZeroAlloc`, `TestRPCNetworkInstanceWireCodecAndRejectEmpty`, `TestBGPVRFWireAndBridgeParity`, `TestEventFormatNetworkInstanceAndOmitInstance`
   - Verify: `TestDefaultInstanceKeepsItsBytes` passes unchanged; `BenchmarkDirectBridgeVRFZeroAlloc` shows `0 allocs/op` delta; internal and forced-forked parity tests pass.
3. **Phase: VRF-Scoped Daemon & Core Registries** -- key `DeliveryGraph` by `peerKey{instance, addr}` (with `/network/instance/<vrf>/bgp/...` peer paths), scope `Dissemination`, `CapabilityInjector` (`capPeerKey{instance, selector}`, atomic `ReplacePluginCapabilities`), `FilterInsertions` (per-VRF `bgpTree` and `anyPeerHolds`), `ExclusiveClaims` (`claimScope{instance, token}`, dynamic retraction, `UnheldRoles`), `Coordinator`, `report` (`warningKey`, per-`(source, instance)` cap 32, named-VRF bus cap 256, `default`-protecting eviction, `doctor-report-quota-exceeded`), `importobserve`, `source.DefaultRegistry` (`peerSourceKey{instance, ip}`), `locatororigin` (`sourceKey{instance, source}`), `badpacket`, `cmd/announce`, `CommitManager`/`cmd/commit` (`commitKey{instance, name}`), and `SourcePolicy` (`SourcePolicyIdentity.NetworkInstance`).
   - Tests: `TestDeliveryGraphAndDisseminationOverlappingIP`, `TestCapabilityInjectorPerInstanceAndReloadReplace`, `TestFilterInsertionsPerVRFTreeAndAnyPeer`, `TestExclusiveClaimsPerInstanceAndDynamicRetraction`, `TestReportWarningKeyAndPerInstanceQuota`, `TestCoreRegistriesOverlappingIP`, `TestSourcePolicyPerVRFDrainIsolation`, `TestOverlappingPeerIsolationAcrossVRFs`
   - Verify: overlapping `192.0.2.2` in `default` and `red` passes isolation across all 15 structures; `ProcessManager` remains single-name.
4. **Phase: VRF-Pinned External & ExaBGP Endpoints** -- implement `parseSingleEndpointConfig` (first-pass syntax + refuse `internal` pinning) and `ValidateBusConfig` (`ze:reference "network-instance"` undeclared-VRF refusal), outbound `<vrf>` filtering with `omitInstance = true`, inbound VRF stamping and cross-VRF mismatch refusal (`doctor-plugin-request-refused`), and functional `.ci` test `test/plugin/vrf-pinned-external-endpoint.ci`.
   - Tests: `TestVRFPinnedExternalEndpointFilteringAndStamping`, `TestVRFPinnedExternalEndpointWiring`, `test/plugin/vrf-pinned-external-endpoint.ci`
   - Verify: unmodified external/ExaBGP script operates transparently inside `red` with zero `declares-only` ghost copies.
5. **Phase: BGP Sub-Plugin YANG Augments & Documentation** -- wire the 14 purely per-VRF and 3 split (`rib`, `rpki`, `rs`) BGP sub-plugin YANG augments under `/network/instance/*/bgp` (factoring groupings in `adj_rib_in` and `filter_community`, reusing existing `grouping rib-settings` in `ze-rib.yang`), add `test/plugin/vrf-bgp-yang-config-validate.ci`, regenerate compiled YANG, verify `./le yang duplicates check` and `./le arch tier check`, and update all protocol, SDK, plugin, config, feature, and guide docs listed in the Documentation Update Checklist and Public Pages table in the same diff.
   - Tests: `TestBGPYANGGroupingTopLevelAndNetworkInstance`, `TestNetworkInstanceBGPYANGGroupingWiring`, `test/plugin/vrf-bgp-yang-config-validate.ci`
   - Verify: zero YANG duplicates, `ze_bgp` compile-out clean, all anchored docs and public pages updated.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-7, all 22 wire carriers, all 15 Pillar 2 registries, and all 21 YANG modules are implemented and tested |
| Default-instance wire preservation | `TestDefaultInstanceKeepsItsBytes` passes without modification; explicit `""` and `null` are rejected on all 22 carriers |
| Zero-alloc `DirectBridge` | `BenchmarkDirectBridgeVRFZeroAlloc` confirms 0 added allocations and `PutStructuredEvent` resets `NetworkInstance` |
| Process-boundary parity | Every updated RPC/callback is tested on both `DirectBridge` and forced JSON RPC (`WrapRunnerForTest`) |
| Single-name process host preserved | Zero `(instance, name)` composite keys added to `ProcessManager`, startup, restart, TLS tokens, or commit participants; zero `declares-only` ghost copies |
| Overlapping IP isolation | `192.0.2.2` in `default` and `red` passes isolation tests across every Pillar 2 structure |
| Operator errors and doctor codes | Every refusal (`internal` pinning, undeclared VRF, empty/invalid wire `network-instance`, cross-VRF mismatch) is an `opererr` with a fix on the last line; cross-VRF mismatch raises `doctor-plugin-request-refused`; report quota overflow logs `doctor-report-quota-exceeded` |
| YANG reuse and compile-out | Zero duplicated YANG blocks (`./le yang duplicates check` clean); `ze-bgp-conf.yang` -> `ze-network-instance-conf.yang` import is strictly one-way (`./le arch tier check` clean) |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Default-instance byte baselines pass | Scoped `go test` on `internal/component/plugin/server` and `internal/component/bgp/server` |
| Zero-alloc `DirectBridge` benchmark | Scoped `go test -bench=BenchmarkDirectBridgeVRFZeroAlloc -benchmem ./pkg/plugin/rpc/` |
| Overlapping-IP and forked-parity unit tests pass | Scoped `./le test unit pkg` on all modified packages |
| YANG generation, duplicate check, and tier check clean | `go generate ./internal/component/config/yang`, `./le yang duplicates check`, `./le arch tier check` |
| Functional tests pass | `./le test plugin` on `vrf-pinned-external-endpoint` and `vrf-bgp-yang-config-validate` |

### Security Review Checklist

| Check | What to look for |
|-------|------------------|
| Cross-VRF endpoint escape | A VRF-pinned external endpoint must never receive events from another VRF or inject routes/commands/capabilities/reports into another VRF (explicit mismatch refused fail-closed with `doctor-plugin-request-refused`) |
| Explicit empty or null `network-instance` | `"network-instance": ""` and `"network-instance": null` refused on wire decode (`checkWireNetworkInstance`) rather than silently defaulting or matching an empty map bucket |
| Report-bus starvation across VRFs | Per-`(source, instance)` cap (`warningCap/32` = 32), named-VRF bus cap (`warningCap/4` = 256), and `default`-protecting eviction prevent one VRF from evicting `default` or other VRFs' operational warnings |
| Unbounded `network-instance` string length on wire | Bound inbound `network-instance` wire strings to the YANG `network-instance-label` ceiling (1..15 bytes, valid label charset) before map lookups or storage |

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
| Optional `network-instance` (`omitempty`, absent = `default`, `string` + `checkWireNetworkInstance`) on existing 22 BGP RPC/callback carriers and `DirectBridge` slots | Separate VRF RPC methods, `*string` fields, or per-VRF plugin copies | Preserves `pkg/` visibility, byte-identical default-instance wire frames (`TestDefaultInstanceKeepsItsBytes`), zero added `DirectBridge` allocations, explicit-empty refusal, and single-process Option B2 architecture |
| Daemon-side VRF filtering (`omitInstance = true`) and inbound stamping for `bus { endpoint <name> { network-instance <vrf>; external { ... } } }` | Requiring external/ExaBGP scripts to speak VRF-aware wire fields or spawning ghost `declares-only` copies | Unmodified ExaBGP scripts and third-party plugins run in any VRF with zero script edits and single-name `ProcessManager` |
| Bounded report-bus fairness quotas (`warningCap/32` per `(source, instance)`, `warningCap/4` named-VRF aggregate, `default`-protecting eviction) | Flat global `warningCap` eviction or unbounded warning map | Prevents a noisy VRF from starving `default` or other VRFs while keeping total active warning memory strictly bounded by `warningCap` |
| Shared `grouping bgp-instance-config` in `ze-bgp-conf.yang` + 14 per-VRF / 3 split / 4 router-global sub-plugin classification | Copying BGP YANG definitions into `ze-network-instance-conf.yang` | Enforces single source of truth (`docs/architecture/config/yang-config-design.md`, 2026-12-21), preserves `ze_bgp` compile-out via one-way import, and passes `./le yang duplicates check` |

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

---

## Implementation Summary

### What Was Implemented
- **Pillar 1 — Optional `network-instance` wire contract and `DirectBridge` slots** (`7590797447`, `9ee8312655`): Added optional `NetworkInstance string` (`omitempty`, absent = `default`, explicit empty `""`/`null`/over-15B/non-lowercase-label refused via `checkWireNetworkInstance` in `pkg/plugin/rpc/network_instance.go`) across all 22 BGP plugin RPC/callback carriers, `DirectBridge` slots, `StructuredEvent` (reset in `PutStructuredEvent`), `FilterRoute.NetworkInstance()`, `pkg/plugin/sdk` methods, `internal/core/ipc/yang/{ze-plugin-engine,ze-plugin-callback}.yang`, `internal/component/bgp/format/{text_json,json,text}.go` (`base64.go` preserved unchanged), `internal/component/bgp/server/events.go` (`fmtCache` keyed on `(encoding, format, omitInstance)`), `internal/core/bgp/ribevents`, `internal/component/bgp/filterapi`, and `internal/component/bgp/policychain`.
- **Pillar 2 — VRF-scoped daemon, plugin-server, and core registries** (`7590797447`, `9ee8312655`): Keyed all 15 structures by `network-instance` while keeping `ProcessManager`, startup, restart, TLS tokens, and config-transaction participants strictly single-name: `DeliveryGraph` (`peerKey{instance, addr}` and `/network/instance/<vrf>/bgp/...` paths), `Dissemination`, `CapabilityInjector` (`capPeerKey{instance, selector}` and atomic `ReplacePluginCapabilities`), `FilterInsertions` (per-VRF `bgpTree` and `anyPeerHolds`), `ExclusiveClaims` (`claimScope{instance, token}`, dynamic retraction, `UnheldRoles`), `Coordinator`, `report`/`dispatch_report` (`warningKey`, per-`(source, instance)` cap 32, named-VRF bus cap 256, `default`-protecting eviction, `report.CodeReportQuotaExceeded` registered in `doctor_codes.go`), `ribevents`, `importobserve`, `source.DefaultRegistry`, `locatororigin`, `badpacket`, `cmd/announce`, `CommitManager`/`cmd/commit`, and `SourcePolicy` (`SourcePolicyIdentity.NetworkInstance`).
- **Pillar 3 — VRF-pinned external and ExaBGP endpoints** (`916fe15078`, `9ee8312655`, `934085f051`): Added `bus > endpoint > network-instance` (`zt:network-instance-name`, `ze:reference "network-instance"`) in `ze-plugin-conf.yang` with two-stage validation (`parseSingleEndpointConfig` syntax + `internal` refusal; `ValidateBusConfig` declared-VRF enforcement), daemon-side outbound event filtering with `omitInstance = true`, and inbound stamping (absent stamped with pinned VRF; explicit matching VRF accepted per Owner Decision C-2=(a); mismatched VRF, explicit `"default"`, and explicit `""` refused fail-closed raising `doctor-plugin-request-refused`).
- **Pillar 4 — Shared BGP YANG groupings** (`916fe15078`, `3a138d8ab2`, `934085f051`): Extracted `grouping bgp-instance-config` in `ze-bgp-conf.yang` (keeping `as-notation`, `drain-on-shutdown`, and top-level `ze:related` on top-level `bgp` only, importing `ze-network-instance-conf` one-way, reusing existing `grouping peer-fields` untouched), augmented `/network/instance/*/bgp` across all 14 purely per-VRF and 3 split (`rib`, `rpki`, `rs`) BGP sub-plugin YANG modules via shared groupings while keeping the 4 router-global modules (`bmp`, `ls_export`, `epe`, `healthcheck`) and split router-global containers top-level only, regenerated compiled YANG (`go generate ./internal/component/config/yang`), and updated `test/parse/ni-config-refusals.ci` (`Weakening-approved: parse.ni-config-refusals`).

### Bugs Found/Fixed
- **`chainLeafAt` VRF-scoped filter-chain lookup (`internal/component/policy/reference_source.go`, commit `3a138d8ab2`):** `ze config validate` in `vrf-bgp-yang-config-validate.ci` surfaced that `chainLeafAt` matched only root-level `bgp/filter/...` and missed `/network/instance/<vrf>/bgp/filter/...`. Fixed by stripping `network/instance/<name>` in `stripNetworkInstanceScope`; covered by `TestChainLeafAtNetworkInstanceScoped`.
- **`AddressFamilyValidator` hardcoded family set (`internal/component/config/validators.go` + `internal/component/plugin/registry`, commit `3a138d8ab2`):** `vrf-bgp-yang-config-validate.ci` surfaced that `AddressFamilyValidator` missed registered built-in families when validating VRF BGP family leaves. Fixed by reading `registry.AllFamilies()` and saving/restoring `builtinFamilies` in `RegistrySnapshot`; covered by `TestAddressFamilyValidator*`.
- **Positional list order pins & `PluginConfig` `rangeValCopy` (`3a138d8ab2`):** Updated positional slot pins in `internal/component/config/yang_schema_order_test.go` and `internal/component/plugin/all/positional_list_order_test.go` (judge-approved) and switched `PluginConfig` range loops to index iteration to satisfy `rangeValCopy`.
- **Closure doc-audit fixes (Commit A):** Updated four renamed source anchors in `docs/architecture/api/process-protocol.md` (`deliverEventCaptured` → `deliverEventCapturedInInstance`, `deliverEventApplied` → `deliverEventAppliedInInstance`, `dispatchCommandResponse` → `dispatchCommandResponseInInstance`), fixed two shortened package paths in `docs/architecture/api/commands.md` (`cmd/commit`, `cmd/announce` → `internal/component/bgp/plugins/cmd/{commit,announce}`), and renewed `Doc review` and `Real-path tests` in `features/network-instance.md`.

### Documentation Updates
- Updated 19 architecture, protocol, guide, and feature docs in `3cbdd0e662` (`docs/architecture/api/{architecture,capability-contract,commands,ipc_protocol,process-protocol}.md`, `docs/architecture/bgp/README.md`, `docs/architecture/config/{syntax,yang-config-design}.md`, `docs/architecture/diagnostics/production-diagnostics.md`, `docs/architecture/exabgp-bridge.md`, `docs/architecture/plugin/{plugin-system,rib-storage-design}.md`, `docs/guide/{configuration,network-instances,plugins}.md`, `docs/plugin-development/{README,protocol}.md`, `features/{network-instance,plugins}.md`) plus the anchor/link/feature repairs in Commit A (`docs/architecture/api/{process-protocol,commands}.md`, `features/network-instance.md`).
- `./le doc check all` (at `3cbdd0e662`, verified by main thread) and `./le doc check links` (at closure): 0 errors in any `4e-1` doc page (the single link error in the tree is pre-existing unrelated `docs/guide/appliance.md`).
- **Public pages (every row of `### Public Pages` + news fragment `website/changes/fragments/vrf-4e-1-bgp-vrf-foundation.md`):**
  - Feature declarations: `features/network-instance.md` (`3cbdd0e662` + Commit A), `features/plugins.md` (`3cbdd0e662`).
  - User docs (`pages:` in fragment): `docs/guide/network-instances.md`, `docs/guide/plugins.md`, `docs/guide/configuration.md`, `docs/plugin-development/protocol.md`, `docs/architecture/api/commands.md` (`3cbdd0e662` + Commit A).
  - Website-only / comparison: `compare: none: foundation plumbing only; live multi-VRF BGP sessions land in 4e-2+`.
  - Audited under `checked:` in fragment (every page read directly against the change and confirmed still accurate): `docs/guide/policy-routing.md`, `website/developers/index.md`, `website/compare/bgp.md`, `website/compare/nos.md`, `website/use-cases/fleet-management/index.md`, `website/use-cases/flowspec-injection/index.md`, `website/use-cases/route-server/index.md`, `website/use-cases/transit-edge-rpki/index.md`.
- **Wiki pages left behind until the next wiki sync:** Wiki mirrors of `docs/guide/network-instances.md`, `docs/guide/plugins.md`, and `docs/guide/configuration.md` (note: sandbox blocked `./le doc pages list` from stating `../wiki/.git`; main thread runs `./le doc pages list spec vrf-4e-1-bgp-vrf-foundation` / reads `wiki=` output of `./le commit create`).

### Deviations from Plan
- Added two supporting subsystem updates discovered when running `vrf-bgp-yang-config-validate.ci` on Linux (`internal/component/policy/reference_source.go` `chainLeafAt` stripping `network/instance/<name>` and `internal/component/config/validators.go` `AddressFamilyValidator` using `registry.AllFamilies()` + `RegistrySnapshot.builtinFamilies`, plus positional slot pins in `internal/component/config/yang_schema_order_test.go` and `internal/component/plugin/all/positional_list_order_test.go`). Recorded in `## Subsystems changed` above.
- Removed one stale row (`docs/features/dns-resolver.md`) from `## Design documents` because concurrent commit `9987460699` removed `## Design decisions` from `docs/features/dns-resolver.md` (consolidating it into `docs/architecture/resolve.md`, already covered).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Assumed `/network/instance/*/bgp/filter/...` chain references resolved via existing `chainLeafAt` without stripping the VRF prefix | `chainLeafAt` in `internal/component/policy/reference_source.go` expected top-level `bgp/filter/...` and missed `/network/instance/<vrf>/bgp/filter/...` | Running `test/plugin/vrf-bgp-yang-config-validate.ci` on Linux | Added `stripNetworkInstanceScope` in `3a138d8ab2` with `TestChainLeafAtNetworkInstanceScoped` |
| approach | Assumed `AddressFamilyValidator` already accepted all built-in BGP address families under `/network/instance/*/bgp` | `AddressFamilyValidator` used a static list rather than `registry.AllFamilies()` | Running `test/plugin/vrf-bgp-yang-config-validate.ci` on Linux | Derived family set from `registry.AllFamilies()` and captured `builtinFamilies` in `RegistrySnapshot` (`3a138d8ab2`) |
| approach | Renamed `deliverEventCaptured`/`deliverEventApplied`/`dispatchCommandResponse` to `*InInstance` and added shortened paths `cmd/commit`/`cmd/announce` in docs without re-running link/anchor checks | `docs/architecture/api/process-protocol.md` still anchored the old symbol names and `docs/architecture/api/commands.md` carried two unrooted paths | `./le doc check all` and `./le doc check links` during closure review | Fixed all 4 anchors and 2 links in Commit A |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Pillar 1: Optional `network-instance` wire contract & `DirectBridge` slots (22 carriers, `StructuredEvent`, formatters, `ribevents`, `filterapi`/`policychain`) | Done | `pkg/plugin/rpc/network_instance.go`, `pkg/plugin/rpc/{bridge,types,filter_slot,selected,bridge_selected,selected_refresh,origin_intake,current_selection,current_export_offer,origin_admission_lookup,peer_ready,report}.go`, `pkg/plugin/sdk/sdk_engine.go`, `internal/core/ipc/yang/{ze-plugin-engine,ze-plugin-callback}.yang`, `internal/component/bgp/format/`, `internal/component/bgp/server/events.go`, `internal/core/bgp/ribevents/`, `internal/component/bgp/{filterapi,policychain}/` | `base64.go` unchanged; `TestDefaultInstanceKeepsItsBytes` passes unchanged; `0 allocs/op` delta on `DirectBridge` |
| Pillar 2: VRF-scoped daemon, plugin-server, and core structures (all 15 structures; single-name `ProcessManager`) | Done | `internal/component/plugin/server/{delivery_graph,dissemination,startup_claims,dispatch_report,source_policy,doctor_codes}.go`, `internal/component/plugin/{registration,coordinator}.go`, `internal/component/bgp/config/filter_insertion.go`, `internal/core/{report,source,locatororigin,badpacket,bgp/ribevents}/`, `internal/component/bgp/{importobserve,transaction,plugins/cmd/{announce,commit}}/` | Overlapping `192.0.2.2` in `default` and `red` isolated across all 15 structures; single-name process host preserved |
| Pillar 3: Explicit VRF-pinned external & ExaBGP endpoints (`bus > endpoint > network-instance`) | Done | `internal/component/plugin/yang/ze-plugin-conf.yang`, `internal/component/plugin/bus_config.go`, `internal/component/config/{first_pass,bus_validate}.go`, `internal/component/plugin/server/endpoint_network_instance.go` | Two-stage validation (`internal` + undeclared VRF refused); outbound `omitInstance = true`; inbound stamping + C-2=(a) matching acceptance + fail-closed mismatch refusal (`doctor-plugin-request-refused`) |
| Pillar 4: Shared BGP YANG groupings (`grouping bgp-instance-config` + 14 per-VRF & 3 split sub-plugin augments; 4 router-global top-level only) | Done | `internal/component/bgp/yang/ze-bgp-conf.yang`, 17 BGP sub-plugin `yang/` modules, generated compiled YANG under `internal/component/config/yang/`, `internal/component/policy/reference_source.go`, `internal/component/config/validators.go` | Zero YANG duplicates; one-way import preserves `ze_bgp` compile-out; `grouping peer-fields` reused untouched |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestDefaultInstanceKeepsItsBytes` (`internal/component/plugin/server` & `internal/component/bgp/server`), `TestEventFormatNetworkInstanceAndOmitInstance` | Default-instance JSON, text, base64, and `StructuredEvent` bytes preserved unchanged |
| AC-2 | Done | `BenchmarkDirectBridgeVRFZeroAlloc`, `TestStructuredEventPoolResetsNetworkInstance` (`pkg/plugin/rpc`), `TestFilterBatchAllocationBudget` (`pkg/plugin/sdk`) | `0 allocs/op` delta across all 5 sub-benchmarks (`StructuredEventPool` 0/0, `FilterSlot` 1/1, `ForwardCached` 0/0, `SelectRoutes` 6/6, `UpdateRouteSel` 0/0) |
| AC-3 | Done | `TestRPCNetworkInstanceWireCodecAndRejectEmpty` (`pkg/plugin/rpc`), `TestSDKNetworkInstanceBridgeAndWireParity` (`pkg/plugin/sdk`), `TestBGPVRFWireAndBridgeParity`, `TestBGPVRFWireAndBridgeParityWiring` (`internal/component/plugin/server`) | All 22 carriers tested on both `DirectBridge` and forced JSON RPC (`WrapRunnerForTest`) with negative empty/null/16B/mixed-case/unicode rejections |
| AC-4 | Done | `TestDeliveryGraphAndDisseminationOverlappingIP`, `TestCapabilityInjectorPerInstanceAndReloadReplace`, `TestFilterInsertionsPerVRFTreeAndAnyPeer`, `TestExclusiveClaimsPerInstanceAndDynamicRetraction`, `TestReportWarningKeyAndPerInstanceQuota`, `TestOverlappingPeerIsolationAcrossVRFs`, `TestCoordinatorNetworkInstanceRouting`, `TestRegistryOverlappingPeerIPAcrossInstances`, `TestRIBEventsNetworkInstanceAndBounds`, `TestSessionCarriesNetworkInstance`, `TestIndexOverlappingSIDAcrossInstances`, `TestPacketRecordNetworkInstance`, `TestRegistryOverlappingPeerAcrossInstances`, `TestCommitManagerOverlappingNameAcrossInstances`, `TestCommitHandlersNetworkInstanceIsolation`, `TestExternalFilterThreadsNetworkInstance` | All 15 structures verified with overlapping `192.0.2.2` in `default` and `red` |
| AC-5 | Done | `TestParseBusConfigNetworkInstance`, `TestBusEndpointNetworkInstanceValidation`, `TestVRFPinnedExternalEndpointWiring`, `TestVRFPinnedExternalEndpointFilteringAndStamping`, `test/plugin/vrf-pinned-external-endpoint.ci` | Proved end-to-end on Linux KVM with single-name `ext-red`, real VRF `red` (table 1000), TLS 1.3 connect-back, `show warnings` stamping, fail-closed `doctor-plugin-request-refused` in `show doctor`, and outbound `default`-instance BGP event isolation |
| AC-6 | Done | `TestNetworkInstanceBGPYANGGroupingWiring`, `TestBGPYANGGroupingTopLevelAndNetworkInstance`, `test/plugin/vrf-bgp-yang-config-validate.ci`, `test/parse/ni-config-refusals.ci`, `go generate ./internal/component/config/yang`, `./le yang duplicates check`, `./le arch tier check`, `./le doc yang-contract help-shape` | All 17 per-VRF/split sub-plugin blocks validate under `/network/instance/*/bgp`; router-global blocks refused under VRF; 0 duplicates; 100% tier clean |
| AC-7 | Done | `TestSourcePolicyPerVRFDrainIsolation` (`internal/component/plugin/server/delivery_dissemination_network_instance_test.go`) | Draining `(red, 192.0.2.2)` leaves `(default, 192.0.2.2)` untouched |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestDefaultInstanceKeepsItsBytes` | Done | `internal/component/plugin/server/default_instance_bytes_test.go`, `internal/component/bgp/server/default_instance_bytes_test.go` | PASS unchanged |
| `BenchmarkDirectBridgeVRFZeroAlloc` | Done | `pkg/plugin/rpc/network_instance_test.go` | `0 allocs/op` delta across all 5 sub-benchmarks |
| `TestRPCNetworkInstanceWireCodecAndRejectEmpty` | Done | `pkg/plugin/rpc/network_instance_test.go` | PASS (all 22 carriers + negative cases) |
| `TestBGPVRFWireAndBridgeParity` + `TestBGPVRFWireAndBridgeParityWiring` | Done | `internal/component/plugin/server/vrf_parity_isolation_network_instance_test.go` | PASS (internal + forced JSON RPC) |
| `TestEventFormatNetworkInstanceAndOmitInstance` | Done | `internal/component/bgp/format/network_instance_test.go`, `internal/component/bgp/server/network_instance_test.go` | PASS |
| `TestDeliveryGraphAndDisseminationOverlappingIP` | Done | `internal/component/plugin/server/delivery_dissemination_network_instance_test.go` | PASS |
| `TestCapabilityInjectorPerInstanceAndReloadReplace` | Done | `internal/component/plugin/capability_network_instance_test.go` | PASS |
| `TestFilterInsertionsPerVRFTreeAndAnyPeer` | Done | `internal/component/bgp/config/filter_insertion_network_instance_test.go` | PASS |
| `TestExclusiveClaimsPerInstanceAndDynamicRetraction` | Done | `internal/component/plugin/server/delivery_dissemination_network_instance_test.go` | PASS |
| `TestReportWarningKeyAndPerInstanceQuota` | Done | `internal/core/report/network_instance_test.go` | PASS (32 per `(source, instance)`, 256 named-VRF aggregate, `default`-protecting eviction) |
| Core & BGP registry overlapping-IP suite (9 tests) | Done | `internal/core/{source,bgp/ribevents,locatororigin,badpacket}/network_instance_test.go`, `internal/component/bgp/{importobserve/receive_test.go,policychain/network_instance_test.go,transaction/network_instance_test.go,plugins/cmd/{announce,commit}/network_instance_test.go}` | All 9 tests PASS |
| `TestSourcePolicyPerVRFDrainIsolation` | Done | `internal/component/plugin/server/delivery_dissemination_network_instance_test.go` | PASS |
| `TestVRFPinnedExternalEndpointFilteringAndStamping` + `TestVRFPinnedExternalEndpointWiring` + `TestBusEndpointNetworkInstanceValidation` | Done | `internal/component/plugin/server/vrf_pinned_endpoint_network_instance_test.go`, `internal/component/config/bus_network_instance_test.go` | PASS |
| `TestBGPYANGGroupingTopLevelAndNetworkInstance` + `TestNetworkInstanceBGPYANGGroupingWiring` | Done | `internal/component/bgp/yang/vrf_grouping_test.go` | PASS |
| `TestOverlappingPeerIsolationAcrossVRFs` | Done | `internal/component/plugin/server/vrf_parity_isolation_network_instance_test.go` | PASS |
| `vrf-pinned-external-endpoint` (`.ci`) | Done | `test/plugin/vrf-pinned-external-endpoint.ci` | PASS 1/1 twice back-to-back on Linux KVM (`20.3s`, `13.0s`) |
| `vrf-bgp-yang-config-validate` (`.ci`) | Done | `test/plugin/vrf-bgp-yang-config-validate.ci` | PASS 1/1 (`2.5s`) + `stress-repro` 80/80 under 64 CPU burners / 16 parallel |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `pkg/plugin/rpc/` (wire carriers, `bridge.go`, `network_instance.go`, `network_instance_test.go`) | Done | Landed in `9ee8312655` |
| `pkg/plugin/sdk/` (`sdk_engine.go`, `network_instance_test.go`, `TestFilterBatchAllocationBudget`) | Done | Landed in `9ee8312655` |
| `internal/core/ipc/yang/{ze-plugin-engine,ze-plugin-callback}.yang` | Done | Landed in `916fe15078` |
| `internal/core/{report,source,locatororigin,badpacket,bgp/ribevents}/` | Done | Landed in `7590797447` |
| `internal/component/plugin/{.,registry,yang,server}/` | Done | Landed in `916fe15078`, `9ee8312655`, `3a138d8ab2` |
| `internal/component/bgp/{format,server,filterapi,policychain,config,importobserve,transaction,yang,plugins/cmd/{announce,commit},plugins/*/yang}/` | Done | Landed in `7590797447`, `916fe15078`, `9ee8312655` |
| `internal/component/config/{first_pass,bus_validate,validators,yang_schema_order_test}.go` + generated `internal/component/config/yang/` | Done | Landed in `916fe15078`, `9ee8312655`, `3a138d8ab2` |
| `internal/component/policy/reference_source.go` + `internal/component/plugin/all/positional_list_order_test.go` | Done | Added in `3a138d8ab2` (recorded in Deviations) |
| `test/plugin/vrf-bgp-yang-config-validate.ci`, `test/plugin/vrf-pinned-external-endpoint.ci`, `test/parse/ni-config-refusals.ci` | Done | Landed in `916fe15078`, `934085f051` |
| 19 updated doc pages + Commit A doc repairs + `website/changes/fragments/vrf-4e-1-bgp-vrf-foundation.md` | Done | Landed in `3cbdd0e662` + Commit A |

### Audit Summary
- **Total items:** 4 task pillars, 7 ACs, 17 TDD unit/functional suites, 10 file groups
- **Done:** All (100%)
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 supporting bug fixes (`chainLeafAt`, `AddressFamilyValidator` + slot pins) recorded in Deviations from Plan

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Default-instance wire compatibility preserved byte-for-byte | Unit baseline tests | `TestDefaultInstanceKeepsItsBytes` in `internal/component/plugin/server` and `internal/component/bgp/server` PASS unmodified (verified by main thread) |
| Zero added allocations on `DirectBridge` hot paths and pooled `StructuredEvent` reset | Benchmark + unit test | `BenchmarkDirectBridgeVRFZeroAlloc` (`pkg/plugin/rpc`): `0 allocs/op` delta between `default` and `red` across all 5 sub-benchmarks (`StructuredEventPool` 0/0, `FilterSlot` 1/1, `ForwardCached` 0/0, `SelectRoutes` 6/6, `UpdateRouteSel` 0/0); `TestStructuredEventPoolResetsNetworkInstance` PASS; `TestFilterBatchAllocationBudget` PASS |
| All 22 BGP plugin wire carriers support optional `network-instance`, reject explicit `""`/`null`/invalid labels, and preserve internal/forked parity | Unit + forced-forked parity tests | `TestRPCNetworkInstanceWireCodecAndRejectEmpty` (`pkg/plugin/rpc`), `TestSDKNetworkInstanceBridgeAndWireParity` (`pkg/plugin/sdk`), `TestBGPVRFWireAndBridgeParity`, and `TestBGPVRFWireAndBridgeParityWiring` (`internal/component/plugin/server` via `WrapRunnerForTest`) PASS |
| Overlapping peer IP (`192.0.2.2` in `default` and `red`) isolated across all 15 daemon/server/core registries while keeping `ProcessManager` single-name | Unit + integration isolation tests | `TestOverlappingPeerIsolationAcrossVRFs`, `TestDeliveryGraphAndDisseminationOverlappingIP`, `TestCapabilityInjectorPerInstanceAndReloadReplace`, `TestFilterInsertionsPerVRFTreeAndAnyPeer`, `TestExclusiveClaimsPerInstanceAndDynamicRetraction`, `TestReportWarningKeyAndPerInstanceQuota`, `TestSourcePolicyPerVRFDrainIsolation`, plus all 9 core/BGP registry tests PASS |
| Unmodified external plugin / ExaBGP script operates transparently inside a named VRF via `bus > endpoint > network-instance` with fail-closed cross-VRF isolation | Functional KVM `.ci` test + unit tests | `test/plugin/vrf-pinned-external-endpoint.ci` PASS 1/1 twice back-to-back via `./le test qemu ci` on Linux kernel `7.4.0-ze` KVM (`20.3s` and `13.0s`), proving single-name `ext-red`, real VRF `red` (table 1000), TLS 1.3 connect-back, `show warnings` stamping (absent + C-2=(a) matching `red`), fail-closed refusal of `blue`/`"default"`/`""` surfacing `doctor-plugin-request-refused` in `show doctor`, and outbound `default`-instance BGP event isolation |
| Shared BGP YANG groupings (`grouping bgp-instance-config` + 17 per-VRF/split sub-plugin augments) validate cleanly with zero duplicates and intact `ze_bgp` compile-out | Functional `.ci` test + stress test + generators/gates | `test/plugin/vrf-bgp-yang-config-validate.ci` PASS 1/1 (`2.5s`) AND `stress-repro` 80/80 PASS under 64 CPU burners / 16 parallel; `test/parse/ni-config-refusals.ci` PASS 1/1 (`2.6s`); `go generate ./internal/component/config/yang` (195 dirs), `./le yang duplicates check` (0 duplicates), `./le doc yang-contract help-shape` (5,001/5,001 config nodes, 192/192 RPCs), and `./le arch tier check` (100% clean) PASS |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Multi-VRF BGP `Reactor` (VRF socket binding, per-VRF peer/listener tables, live VRF BGP sessions) and VRF-aware built-in BGP plugins (`bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`, `bgp-role`, `bgp-rs`, `bgp-rr`, filters) | Explicitly out of scope for `4e-1` foundation (`## Known Limitations`); `4e-1` delivers the wire/bridge/registry/pinning/YANG foundation only | `plan/post-release/features/spec-vrf-4e-2-bgp-vrf-engine.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/vrf-4e-1-bgp-vrf-foundation-f17d96d4-2294-4771-89a6-1ab7dfb881e9.md` |
| `./le spec review check` | `review_gate: OK` — 182/182 `Spec-work:` code files pinned at HEAD blob SHA-256 (`181/181` clean working-tree files verified via `./le spec review check`; `internal/component/plugin/server/doctor_codes.go` pinned at HEAD blob `c6938d178dcd` due to concurrent-session working-tree edit) |
| Rounds | 1 |
| Reviewer lenses used | Independent closing agent (`ze-work`): logic+wiring, security+edge-cases, design-documents+style (`ze-go-style.md` 7-question pass), spec-completeness (`/ze-review-spec`), and documentation/public-page audit across all 7 landed commits (202 files, 182 code files) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| `docs-1` | ISSUE | Four source anchors referenced pre-rename symbols (`deliverEventCaptured`, `deliverEventApplied`, `dispatchCommandResponse`) renamed to `*InInstance` in `9ee8312655` | `docs/architecture/api/process-protocol.md` | Updated all 4 anchors to `*InInstance` in Commit A |
| `docs-2` | ISSUE | Two unrooted package paths (`cmd/commit`, `cmd/announce`) added in `3cbdd0e662` failed `./le doc check links` | `docs/architecture/api/commands.md` | Rewrote both paths to `internal/component/bgp/plugins/cmd/{commit,announce}` in Commit A |
| `docs-3` | ISSUE | `features/network-instance.md` needed `Doc review` renewed to `2026-12-26` after `docs/guide/network-instances.md` changed in `3cbdd0e662`, and `Real-path tests` updated with the two promoted `.ci` tests | `features/network-instance.md` | Renewed `Doc review` and added both promoted `.ci` tests in Commit A |
| `spec-1` | ISSUE | `## Subsystems changed` omitted `internal/component/policy` and `internal/component/plugin/all` from `3a138d8ab2`, and `## Design documents` carried a stale `docs/features/dns-resolver.md` row removed upstream by `9987460699` | `plan/post-release/features/spec-vrf-4e-1-bgp-vrf-foundation.md` | Updated `## Subsystems changed` and removed stale row in Commit A |
| `code-note-1` | NOTE | `rawJSONObjectHasKey` / `rawJSONArrayElements` / `rawJSONNestedField` in `internal/component/plugin/server/endpoint_network_instance.go` check exact lowercase JSON keys whereas `checkWireNetworkInstanceFields` uses `strings.EqualFold`; a mixed-case key such as `"Network-Instance": "default"` on a VRF-pinned endpoint is stamped to `pinned` rather than refused (remains fail-closed inside `pinned` with zero cross-VRF escape) | `internal/component/plugin/server/endpoint_network_instance.go` | Recorded as NOTE only (non-blocking; stays fail-closed inside pinned VRF) |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `pkg/plugin/rpc/network_instance.go`, `pkg/plugin/rpc/network_instance_test.go`, `pkg/plugin/sdk/network_instance_test.go` | Yes | Confirmed present by `ls -1` at closure |
| `internal/component/plugin/server/endpoint_network_instance.go`, `delivery_dissemination_network_instance_test.go`, `vrf_parity_isolation_network_instance_test.go`, `vrf_pinned_endpoint_network_instance_test.go` | Yes | Confirmed present by `ls -1` at closure |
| `internal/component/bgp/{config/filter_insertion,format/,plugins/cmd/announce/,plugins/cmd/commit/,policychain/,server/,transaction/}network_instance_test.go`, `importobserve/receive_test.go`, `yang/vrf_grouping_test.go` | Yes | All 9 files confirmed present by `ls -1` at closure |
| `internal/component/{config/bus,plugin/bus,plugin/capability,plugin/coordinator,plugin/registry/filter}_network_instance_test.go` | Yes | All 5 files confirmed present by `ls -1` at closure |
| `internal/core/{badpacket,bgp/ribevents,locatororigin,report,source}/network_instance_test.go` | Yes | All 5 files confirmed present by `ls -1` at closure |
| `test/plugin/vrf-bgp-yang-config-validate.ci`, `test/plugin/vrf-pinned-external-endpoint.ci` | Yes | Both promoted `.ci` files confirmed present by `ls -1` and read directly at closure |
| `website/changes/fragments/vrf-4e-1-bgp-vrf-foundation.md` | Yes | Created in Commit A and checked against `website/changes/fragments/README.md` schema |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Default-instance wire bytes unchanged | `TestDefaultInstanceKeepsItsBytes` in both `internal/component/plugin/server` and `internal/component/bgp/server` PASS unchanged; `format/base64.go` untouched across all 7 commits |
| AC-2 | Zero added heap allocations on `DirectBridge` + `PutStructuredEvent` reset | `BenchmarkDirectBridgeVRFZeroAlloc` (`0 allocs/op` delta: 0/0, 1/1, 0/0, 6/6, 0/0) and `TestStructuredEventPoolResetsNetworkInstance` PASS; `TestFilterBatchAllocationBudget` PASS |
| AC-3 | All 22 wire carriers support optional `network-instance`, reject empty/null/invalid labels, and match between `DirectBridge` and forked JSON RPC | `TestRPCNetworkInstanceWireCodecAndRejectEmpty`, `TestSDKNetworkInstanceBridgeAndWireParity`, `TestBGPVRFWireAndBridgeParity`, and `TestBGPVRFWireAndBridgeParityWiring` PASS |
| AC-4 | All 15 daemon/server/core structures isolate overlapping `192.0.2.2` across `default` and `red` with single-name `ProcessManager` | `TestOverlappingPeerIsolationAcrossVRFs`, `TestDeliveryGraphAndDisseminationOverlappingIP`, `TestCapabilityInjectorPerInstanceAndReloadReplace`, `TestFilterInsertionsPerVRFTreeAndAnyPeer`, `TestExclusiveClaimsPerInstanceAndDynamicRetraction`, `TestReportWarningKeyAndPerInstanceQuota`, and all 9 core/BGP registry tests PASS |
| AC-5 | VRF-pinned external/ExaBGP endpoint runs single-name, filters outbound (`omitInstance`), stamps inbound, and refuses cross-VRF fail-closed | `TestBusEndpointNetworkInstanceValidation`, `TestVRFPinnedExternalEndpointWiring`, `TestVRFPinnedExternalEndpointFilteringAndStamping`, and `test/plugin/vrf-pinned-external-endpoint.ci` PASS (twice on Linux KVM) |
| AC-6 | Shared `grouping bgp-instance-config` + 17 per-VRF/split sub-plugin augments validate with 0 duplicates and intact `ze_bgp` compile-out | `TestBGPYANGGroupingTopLevelAndNetworkInstance`, `TestNetworkInstanceBGPYANGGroupingWiring`, `test/plugin/vrf-bgp-yang-config-validate.ci` (PASS + 80/80 stress-repro), `go generate`, `./le yang duplicates check`, and `./le arch tier check` PASS |
| AC-7 | `SourcePolicy` drains `(red, 192.0.2.2)` without disturbing `(default, 192.0.2.2)` | `TestSourcePolicyPerVRFDrainIsolation` (`internal/component/plugin/server/delivery_dissemination_network_instance_test.go`) PASS |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `bus { endpoint ext-red { network-instance red; external { run ./ext-red.run; } } }` live daemon startup, TLS 1.3 connect-back, `show warnings` stamping, fail-closed `show doctor`, and outbound event isolation | `test/plugin/vrf-pinned-external-endpoint.ci` | Yes — file read directly; executes real `ze` daemon in Linux netns with VRF `red` (table 1000) and Python 3 external plugin speaking TLS process protocol; PASS 1/1 twice on Linux KVM (`20.3s`, `13.0s`) |
| `network { instance red { bgp { ... } } }` + all 17 per-VRF/split sub-plugin blocks + router-global refusal + `bus > endpoint > network-instance` refusals via `ze config validate` | `test/plugin/vrf-bgp-yang-config-validate.ci` | Yes — file read directly; executes real `ze config validate` over valid multi-VRF BGP config and all negative refusal matrices; PASS 1/1 (`2.5s`) + `stress-repro` 80/80 |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `spec-vrf-4e-0-unwind-plugin-copies.md` closed at `9d6f1a7174` before `4e-1` began; single-name `ProcessManager` and `networkinstance.Scope`/`ScopeFromWire`/`Wire` reused directly |
| A-2 | confirmed | `BenchmarkDirectBridgeVRFZeroAlloc` shows `0 allocs/op` delta across all 5 sub-benchmarks and `TestDefaultInstanceKeepsItsBytes` passes unchanged in both `plugin/server` and `bgp/server` |
| A-3 | confirmed | `TestRPCNetworkInstanceWireCodecAndRejectEmpty` proves `checkWireNetworkInstance` distinguishes absent from explicit `""`/`null`/over-15B/invalid labels across all 22 carriers with zero `DirectBridge` overhead |
| A-4 | confirmed | `TestVRFPinnedExternalEndpointFilteringAndStamping` and `test/plugin/vrf-pinned-external-endpoint.ci` PASS with zero modifications to `internal/exabgp/bridge` |
| A-5 | confirmed | `go generate ./internal/component/config/yang`, `./le yang duplicates check` (0 duplicates), `./le arch tier check` (100% clean), `TestBGPYANGGroupingTopLevelAndNetworkInstance`, and `test/plugin/vrf-bgp-yang-config-validate.ci` (PASS + 80/80 stress-repro) confirm shared groupings and one-way import |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Protocol, SDK, IPC, architecture, and command docs (`docs/architecture/api/{process-protocol,ipc_protocol,architecture,capability-contract,commands}.md`, `docs/plugin-development/{README,protocol}.md`) | Updated in `3cbdd0e662`; all 4 renamed `*InInstance` source anchors in `process-protocol.md` and 2 unrooted paths in `commands.md` repaired in Commit A; verified against `pkg/plugin/rpc/network_instance.go` and `internal/component/plugin/server/endpoint_network_instance.go` | Yes |
| Plugin, BGP, RIB, config, diagnostics, and ExaBGP docs (`docs/architecture/{plugin/{plugin-system,rib-storage-design},bgp/README,config/{syntax,yang-config-design},diagnostics/production-diagnostics,exabgp-bridge}.md`) | Updated in `3cbdd0e662`; verified against `ze-bgp-conf.yang`, `ze-plugin-conf.yang`, `internal/core/report/report.go`, and `internal/component/plugin/server/doctor_codes.go` | Yes |
| User guides & feature declarations (`docs/guide/{network-instances,plugins,configuration}.md`, `features/{network-instance,plugins}.md`) | Updated in `3cbdd0e662`; `features/network-instance.md` `Doc review` renewed to `2026-12-26` and `Real-path tests` updated in Commit A | Yes |
| News fragment (`website/changes/fragments/vrf-4e-1-bgp-vrf-foundation.md`) & checked website/guide pages | Written in Commit A with all 6 fixed headings; all 8 `checked:` pages (`docs/guide/policy-routing.md`, `website/developers/index.md`, `website/compare/{bgp,nos}.md`, `website/use-cases/{fleet-management,flowspec-injection,route-server,transit-edge-rpki}/index.md`) read directly and confirmed accurate | Yes |
| Categories marked `No` (CLI command grammar, RFC summaries, route `meta/*` keys, Prometheus metrics, BGP address families) | Confirmed by diff inspection of all 7 commits: zero new CLI commands, zero `standards/rfc/short/` changes, zero `meta/*` keys, zero new Prometheus counters, zero new BGP SAFIs/attributes | Yes |
