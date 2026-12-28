# Spec: vrf-8b-l3vpn-pe -- RFC 4364 BGP/MPLS IP VPN PE control plane

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P3 |
| Subsystem | bgp |
| Release reason | MPLS L3VPN PE control plane is post-release (`spec-vrf-0-umbrella.md`); Phase 8b builds on the closed Phase 6 cross-instance leaking (`spec-vrf-6-redistribution`) and the closed Phase 8a L3VPN dataplane (`spec-vrf-8a-l3vpn-dataplane`). |
| RFC gaps | RFC4364-4.3.1-1, RFC4364-4.3.1-2, RFC4364-4.3.2-1, RFC4364-4.3.2-2, RFC4659-3.2-1, RFC4659-4-1, RFC4659-4-2, RFC4659-4-3, RFC4659-4-6, RFC4659-4-7 |
| Depends | - |
| Phase | 4/4 |
| Handoff | - |
| Updated | 2026-12-28 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Disposition

| Item | Detail |
|------|--------|
| Date | 2026-12-27 |
| Checked at | 3d6eeb2426 (baseline `spec-vrf-8b-l3vpn-pe.md` 2026-12-25) |
| Verdict | REWORK |
| Targets at HEAD | Core targets (`internal/component/bgp/plugins/nlri/vpn/`, `internal/component/bgp/plugins/rib/`, `internal/component/bgp/attrpool/handle.go`, `internal/core/rib/locrib/table_set.go`, `internal/core/rib/locrib/default.go`) exist; skeleton placeholder `Files to Modify` lacked directory bullets, `## Design documents`, and `## Design presentation` |
| Solved check | Partly met at prerequisite layer: Phase 8a (`spec-vrf-8a-l3vpn-dataplane`, closed) landed Linux VRF `OpPop`, VPP DEAG `OpPop`, and `sysrib` `[transport, vpn]` label stacking; VPN NLRI codecs and `UpdateBuilder.BuildVPN` already exist; PE RD/RT config, in-memory RT import/export, label allocation, and FRR PE interop remain absent |
| Ground shift | (1) Phase 1 never created stub `route-distinguisher` / `route-target` leaves or a verify refusal (`internal/plugins/networkinstance/yang/ze-network-instance-conf.yang` carries `name`, `table`, `interface` only), so Phase 8b adds them cleanly under `ze_bgp`-gated `ze-rib.yang` using shared `ze-types.yang` groupings/typedefs; (2) VPP `mpls_route_add_del` binds `mr_eos_proto` to `e.FEC`, so dual-stack VRFs require per-`(VRF, AF)` VPN labels rather than one shared VRF label; (3) `mpNextHopAddr` / `parseNextHopAddr` does not `.Unmap()` RFC 4659 Section 3.2.1.2 `::ffff:a.b.c.d` next hops for IPv4-core resolution; (4) forked `bgp-rib` cannot invoke in-process `mplsfib.Apply` (Go closure `Acknowledge`) or `locrib.DefaultTables()`, requiring `ze-plugin:mpls-fib-apply` RPC and forked `redistevents`/`routeinstall` parity; (5) Phase 6 (`spec-vrf-6-redistribution`, closed) adds `rib_leak.go` and `network` `ConfigReads` in `bgp-rib`, which Phase 8b extends rather than duplicating |
| Decisions check | Preserves `plan/records/ruling-vrf-single-process-protocols.md` (Option B2), `ai/doors/system.md` (forked plugin RPC parity), shared RD/RT model with `plan/post-release/features/spec-bgp-evpn-instance-route-targets.md`, and `ze_bgp` compile-out isolation (`docs/architecture/config/yang-config-design.md`) |

Reasoning: The skeleton's L3VPN PE goal remains valid and urgent as the final PE control-plane phase built atop Phase 6 route leaking and Phase 8a dataplane forwarding. Five concrete shifts since the baseline require reworking the skeleton into a complete design: removing the inaccurate "lifts Phase 1 verify refusal" framing because Phase 1 never defined RD/RT leaves; allocating per-`(VRF, AF)` VPN labels rather than one label per VRF so VPP DEAG `OpPop` works identically for IPv4 and IPv6; unmapping IPv4-mapped IPv6 next hops (`::ffff:a.b.c.d`) across `bgp-rib` and `sysrib`; adding `ze-plugin:mpls-fib-apply` so forked `bgp-rib` receives the same synchronous MPLS dataplane acknowledgement and replay support as in-process `bgp-rib`; and expanding `## Existing Mechanisms` and `## Design documents` to integrate cleanly with Phase 6 and RFC 4364 / RFC 4659 MUSTs.

## Task

Phase 8b child of `plan/post-release/features/spec-vrf-0-umbrella.md` implementing the RFC 4364 / RFC 4659 BGP/MPLS IP VPN PE control plane on top of Phase 6 (`spec-vrf-6-redistribution`, closed) and Phase 8a (`spec-vrf-8a-l3vpn-dataplane`, closed):

- **Shared RD/RT config model with `both` shorthand:** Add shared `route-target` types and `route-target-policy` (`import`, `export`, ephemeral `both`, `allow-ce`) in `ze-types.yang`, paired with `ze:validate "route-target"`, RFC 4360 / RFC 5668 / RFC 5396 canonical parsing in `internal/core/bgp/attribute`, and a reusable `ExpandRouteTargetBoth` normalization pass in `internal/component/config` so `both` expands deterministically into separate `import` and `export` lists on load, fmt, and commit (`show` and subsequent single-direction edits always agree with applied config, shared with `spec-bgp-evpn-instance-route-targets.md`). Augment `/network-instance:network/network-instance:instance` inside `ze_bgp`-gated `ze-rib.yang` so `ze_network-instance-conf` keeps zero `ze_bgp` coupling and `route-distinguisher` / `route-target` disappear cleanly when `ze_bgp` is compiled out.
- **Single VRF-aware `bgp-rib` direct in-memory RT import/export & per-`(VRF, AF)` label allocation (Option B2):** Inside the single `bgp-rib` process, `default` holds VPNv4 (`ipv4/mpls-vpn`, `1/128`) and VPNv6 (`ipv6/mpls-vpn`, `2/128`) alongside per-VRF tables. `bgp-rib` allocates one MPLS label per `(VRF, AF)` from a non-colliding range, synchronously installs `(mpls-fib, entry)` VRF `OpPop` routes (`TableID = vrfTableID`, `FEC = 0.0.0.0/0` or `::/0`, `Source = mplsfib.SourceL3VPN`) through the new `ze-plugin:mpls-fib-apply` RPC (working identically in-process and forked) BEFORE originating VPNv4/VPNv6 routes into `default`, and handles `(mpls-fib, replay-request)`. Only VPNv4/VPNv6 routes whose Extended Communities match at least one configured VRF `import` RT are imported into that VRF table (retaining multi-RD candidates for BGP best-path selection), while unmapping RFC 4659 Section 3.2.1.2 `::ffff:a.b.c.d` next hops across `bgp-rib` and `sysrib` so IPv6 VPN routes resolve over an IPv4 MPLS/LDP core.
- **Zero-copy `attrpool.Handle` preservation, RFC 4364 Section 4.3.1 CE RT sanitization, and Section 4.3.6 local VRF-to-VRF:** Exporting VRF routes to `default` VPNv4/VPNv6 and importing VPNv4/VPNv6 routes to CE BGP reuses `attrpool.Handle`s in place (replacing only `Bundle.ExtCommunities` via a zero-copy helper matching `overrideEntryMED`), preserves RFC 4364 Section 4.3.6 BGP path attributes across the PE/CE boundary (originated through wire-level attribute transmission so unknown transitive `OtherAttrs` survive), enforces RFC 4364 Section 4.3.1 CE RT filtering/stripping (`allow-ce`), and performs RFC 4364 Section 4.3.6 direct same-PE VRF-to-VRF RT exchange (`NextHopTableID = srcTableID`, zero MPLS labels).
- **Non-BGP customer VRFs (in-process & forked parity):** Customer VRFs with `route-distinguisher` and `route-target` plus connected, static, OSPF, or IS-IS routes (and NO `bgp { }` block) run through lightweight VRF state inside the exact same `bgp-rib` process, observing VRF winners from `locrib.Table(tableID)` (in-process) or `redistevents.RouteChange` batches (forked) and installing RT-matched VPN routes into `locrib.Table(tableID)` / `routeinstall.NewForTable(tableID)` with `Labels: [vpnLabel]` and `NextHopTableID: 254` while suppressing re-export loops.
- **Interop:** FRR remote PE interop on BOTH Linux kernel and VPP (L3VPN IPv4 + IPv6 customer VRFs over an LDP/MPLS backbone), proven red when RT import is reverted.

## Required Reading

### Architecture Docs
- [ ] `plan/post-release/features/spec-vrf-0-umbrella.md` - Phase 8b umbrella scope and Option B2 constraints
  → Decision: Single VRF-aware `bgp-rib` process holds `default` (VPNv4/VPNv6) and per-VRF tables with no `(instance, name)` plugin copies (`plan/records/ruling-vrf-single-process-protocols.md`).
  → Constraint: Do not touch non-L3VPN default-only families or add per-VRF protocol daemon processes.
- [ ] `plan/records/ruling-vrf-single-process-protocols.md` - Option B2 single VRF-aware `bgp-rib` ruling
  → Decision: Direct in-memory RT import/export happens inside `bgp-rib` across `default` and VRF tables rather than bouncing VPN routes through JSON IPC or external helpers.
- [ ] `docs/architecture/plugin/rib-storage-design.md` - `bgp-rib` storage, `attrpool.Handle`, and Option B2 VRF runtime
  → Constraint: `FamilyRIB` stores `SAFIVPN` (`1/128`, `2/128`) in the opaque backend keyed by `keyVPN` (`[bits:1][RD:8][prefix]`); `checkRouteBestChangeLocked` captures snapshots under shard lock and notifies cross-VRF targets ONLY after releasing shard and peer locks.
- [ ] `plan/post-release/features/spec-bgp-evpn-instance-route-targets.md` - shared RD/RT model with EVPN
  → Decision: Store separate canonical `import` and `export` RT lists, with `both` handled as a write-time expansion shorthand so `show` and single-direction edits never disagree with applied state.
- [ ] `docs/architecture/mpls/mpls-kernel.md` - Phase 8a Linux kernel and VPP MPLS VRF termination semantics
  → Constraint: `mplsfib.Apply` is synchronous and producers must never advertise a label before the data plane acknowledges `OpPop`; VPP `mpls_route_add_del` binds `mr_eos_proto` to `e.FEC` (`0.0.0.0/0` vs `::/0`), requiring separate VPN labels per address family.
- [ ] `docs/architecture/rib/unified-locrib.md` - `locrib.TableSet.Table(tableID)` and `sysrib` `[transport, vpn]` resolution
  → Constraint: `bgp-rib` stamps imported remote-PE VPN routes in `locrib.Table(vrfTableID)` with `Labels: [vpnLabel]` and `NextHopTableID: 254`; forked plugins observe `locrib.DefaultTables() == nil` and must preserve parity over EventBus/`routeinstall`.
- [ ] `docs/architecture/config/yang-config-design.md` - feature-owned YANG augments and `ze:ephemeral`
  → Constraint: Feature-specific YANG augments belong in the owning feature module (`ze-rib.yang` under `ze_bgp`), never in `ze-network-instance-conf.yang`, so `ze_bgp`-less builds compile cleanly with no dangling VPN leaves.
- [ ] `docs/architecture/api/process-protocol.md` - plugin RPC registration and engine ops
  → Constraint: Every engine op (`ze-plugin:mpls-fib-apply`) declares its typed request/response payload and works identically over in-process DirectBridge and external framed RPC.

### RFC Summaries
- [ ] `standards/rfc/short/rfc4364.md` - BGP/MPLS IP VPNs
  → Constraint: Enforce `RFC4364-4.3.1-1` / `RFC4364-4.3.1-2` (filter unauthorized CE RTs when permitted, strip CE RTs when not allowed before attaching export RTs), `RFC4364-4.3.2-1` / `RFC4364-4.3.2-2` / `RFC4364-4.3.2-4` (LDP DU transport, discard non-matching VPN routes when PE is neither RR nor `retain-rt`), and `RFC4364-4.3.6` same-PE VRF-to-VRF distribution without MPLS labels.
- [ ] `standards/rfc/short/rfc4659.md` - BGP-MPLS IP VPN Extension for IPv6 VPN
  → Constraint: Enforce `RFC4659-3.2-1` / `RFC4659-3.2-2` (assign/advertise MPLS label with AFI=2/SAFI=128) and `RFC4659-3.2.1.2-1` / `RFC4659-4-2` (IPv4-mapped IPv6 next hop `::ffff:a.b.c.d` selects IPv4 MPLS transport tunneling in table 254).

**Key insights:**
- `internal/plugins/networkinstance/yang/ze-network-instance-conf.yang` never had stub `route-distinguisher` or `route-target` leaves; augmenting `/network-instance:network/network-instance:instance` in `internal/component/bgp/plugins/rib/yang/ze-rib.yang` keeps `network-instance` independent of `ze_bgp`.
- Using `ze:ephemeral` on `leaf-list both` plus `config.ExpandRouteTargetBoth` alongside `ApplyPasswordHashing` guarantees identical behavior on CLI `set`, `import`, `LoadConfig`, and `ze config fmt` without inventing a second config tree transform path.
- `fib/vpp` ties DEAG `OpPop` payload protocol (`mr_eos_proto`) to `e.FEC`'s family, so allocating one MPLS label per `(VRF, AF)` (`0.0.0.0/0` and `::/0`) unifies Linux kernel and VPP behind one allocator and one code path.
- `parseNextHopAddr` in `bgp-rib` and `nhResolver.ResolveWithTransport` in `sysrib` must `.Unmap()` `netip.Addr` so `::ffff:a.b.c.d` next hops look up IPv4 table 254 rather than failing IPv6 LPM.
- Multi-homed VPN prefixes arriving with different Route Distinguishers map to the same IP prefix in a target VRF, so `bgp-rib` must key imported VPN candidates by `(rd, fam, prefix)` so RFC 4271 best-path election chooses among all RDs rather than overwriting by IP prefix.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/networkinstance/yang/ze-network-instance-conf.yang` - defines only `name`, `table`, `interface` under `/network/instance`; contains no `route-distinguisher` or `route-target` nodes.
- [ ] `internal/component/config/yang/coreyang/ze-types.yang` - defines `typedef route-distinguisher` (`(([02]:)?[0-9]+(\.[0-9]+)?|(1:)?[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+):[0-9]+`), while `typedef extended-community` only accepts `(target|origin):[0-9]+:[0-9]+` and no `typedef route-target` or `grouping route-target-policy` exists.
- [ ] `internal/core/bgp/nlri/rd.go` - `RouteDistinguisher`, `ParseRouteDistinguisher`, and `ParseRDString` implement RFC 4364 Section 4.2 Type 0/1/2 RD wire codec and `asplain`/`asdot`/IPv4 parsing.
- [ ] `internal/core/bgp/attribute/builder_parse.go` and `internal/core/bgp/attribute/extcomm_decoded.go` - `ParseSingleExtCommunity` parses `target:`/`rt:`/`origin:` extended communities across AS2/IPv4/AS4; `AppendDecoded` renders them deterministically.
- [ ] `internal/component/bgp/plugins/nlri/rtc/encode.go` - `parseRouteTarget` privately prepends `"target:"` and checks RFC 4360 Section 4 bytes; no shared `attribute.ParseRouteTarget` / `FormatRouteTarget` helper exists in `internal/core/bgp/attribute/`.
- [ ] `internal/component/bgp/plugins/nlri/vpn/vpn.go` and `internal/component/bgp/message/update_build_vpn.go` - full wire codec (`NewVPN`, `Bytes`, `decodeVPNNLRI`) and buffer-first `BuildVPN` / `buildMPReachVPN` for `1/128` and `2/128` including RD=0 and `::ffff:` IPv4-mapped IPv6 next hops.
- [ ] `internal/component/bgp/plugins/cmd/update/update_wire.go` - `ParseUpdateWire` supports raw hex attributes (`attr set ...`) + `nhop self` + raw/text NLRI transmission, preserving unknown transitive attributes (`OtherAttrs`).
- [ ] `internal/component/bgp/plugins/rib/rib_vrf_runtime.go`, `config_tx.go`, `rib_bestchange.go`, and `rib_leak.go` - `ribPlugin` hosts Option B2 `RIBManager`s for VRFs that configure `bgp { }`, reads `network` config root, handles `SAFIVPN` best-path selection in `default`, and implements cross-VRF `vrfLeakStore` leaking for `network/instance/*/import`; it skips `!cidr` mirroring in `checkRouteBestChangeLocked`, leaves `::ffff:a.b.c.d` unmapped in `parseNextHopAddr`, and performs no RD/RT PE import/export, label allocation, or non-BGP VRF hosting.
- [ ] `internal/component/sysrib/nhresolver.go` - `ResolveWithTransport` resolves `NextHopTableID: 254` + `[transport, vpn]` label stack from Phase 8a, using `familyForAddr(current)` without `.Unmap()`.
- [ ] `internal/core/mplsfib/events.go` and `internal/plugins/fib/vpp/mplsentry.go` - `mplsfib.Apply` uses in-process Go callback `EntryBatch.Acknowledge`; `fib/vpp` DEAG `OpPop` binds `mr_eos_proto` to `e.FEC`.

**Behavior to preserve:**
- Non-VRF `ipv4/mpls-vpn` (`1/128`) and `ipv6/mpls-vpn` (`2/128`) BGP speaker, route reflector (`bgp-rr`), route reflection without configured VRFs (`retain` behavior for RR), ExaBGP `announce` / `update` flows, and existing `bgp-vpn-frr` / `bgp-vpn-gobgp` interop scenarios keep working unchanged.
- Phase 6 `network/import` and `network/instance/*/import` cross-VRF route leaking (`vrfLeakStore` and `redistribute-orchestrator`) stays completely intact and non-interfering with RT-based L3VPN import/export.
- Default-only `validateInstanceBGPBlocks` refusals for configuring `ipv4/mpls-vpn` or `ipv6/mpls-vpn` directly as customer SAFI inside `network/instance/*/bgp` stay refused (VPNv4/VPNv6 belong on `default` backbone sessions, while customer VRFs run IPv4/IPv6 unicast and connect to VPNv4/VPNv6 via RD/RT).
- All `ze_bgp`-less builds (`ze_core`, `ze_isis`, `ze_ospf`) continue to compile with zero references to `internal/component/bgp` and zero `route-distinguisher` / `route-target` nodes in the schema.

**Behavior to change:**
- `/network/instance` gains optional `route-distinguisher` and `route-target { import [ ... ]; export [ ... ]; both [ ... ]; allow-ce [ ... ]; }` inside `ze_bgp`-gated `ze-rib.yang`.
- `both` expands cleanly into `import` and `export` on config load, fmt, and commit instead of lingering as a conflicting sibling leaf.
- `bgp-rib` extends `ribPlugin` to host RT-enabled non-BGP customer VRFs beside BGP VRFs, allocate per-`(VRF, AF)` `mplsfib` VRF `OpPop` labels via synchronous `ze-plugin:mpls-fib-apply` RPC, perform direct in-memory RT import/export and same-PE VRF-to-VRF exchange with zero-copy `attrpool.Handle` reuse, enforce RFC 4364 Section 4.3.1 CE RT stripping/filtering, and unmap `::ffff:a.b.c.d` next hops (also in `sysrib`).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Route Distinguisher type & parser | `internal/component/config/yang/coreyang/ze-types.yang` (`typedef route-distinguisher`), `internal/core/bgp/nlri/rd.go` (`RouteDistinguisher`, `ParseRDString`) | Validates and encodes RFC 4364 Type 0/1/2 RDs in zero-alloc wire format | **extends**: reuses directly on `/network/instance` and aligns RFC 4364 Type 0/1/2 encoding across VRF origination and keying |
| Extended community & RT parser | `internal/core/bgp/attribute/builder_parse.go` (`ParseSingleExtCommunity`), `internal/component/bgp/plugins/nlri/rtc/encode.go` (`parseRouteTarget`) | Parses `target:`/`origin:` extended communities; private RT parser only in `nlri/rtc` | **extends**: promotes `ParseRouteTarget` / `IsRouteTarget` / `FormatRouteTarget` into `internal/core/bgp/attribute/` so `ze-types`, `networkinstance`, `bgp-rib`, `nlri/rtc`, and EVPN share one canonical RT implementation |
| Ephemeral write-time tree normalization | `internal/component/config/password_hash.go` (`ApplyPasswordHashing`), `ze:ephemeral` in `ze-extensions.yang`, `internal/component/cli/editor_commit.go` (`dropPlaintextPasswordEntries`) | Expands write-only `plaintext-*` ephemeral leaves into canonical config on load/fmt/commit and strips commit metadata | **extends**: adds `ExpandRouteTargetBoth` alongside `ApplyPasswordHashing` for `ze:ephemeral` `route-target/both`, expanding into canonical `import` + `export` lists |
| VPN NLRI codec & builder | `internal/component/bgp/plugins/nlri/vpn/` (`VPN`, `NewVPN`), `internal/component/bgp/message/update_build_vpn.go` (`BuildVPN`), `internal/core/bgp/attribute/mpnlri.go` (`SAFIVPN` `MPNextHopProfile`) | Encodes/decodes `1/128` and `2/128` NLRIs and next hops (`RD=0`, `::ffff:` IPv4-mapped IPv6) | **extends**: reuses unchanged for encoding locally originated VPNv4/VPNv6 NLRIs and parsing received routes in `bgp-rib` |
| Wire raw UPDATE origination | `internal/component/bgp/plugins/cmd/update/update_wire.go` (`ParseUpdateWire`) & `internal/component/bgp/reactor/origin_build.go` | Originates routes carrying verbatim raw path attributes + `nhop self` + NLRI bytes (`OtherAttrs` preserved) | **extends**: used by `bgp-rib` to originate VPNv4/VPNv6 and CE BGP routes with full preserved `attrpool.Handle` attribute bytes |
| Option B2 single VRF-aware `bgp-rib` & cross-VRF leak store | `internal/component/bgp/plugins/rib/rib_vrf_runtime.go` (`ribPlugin`), `rib_leak.go` (`vrfLeakStore`), `attrpool/handle.go` | Hosts `default` + BGP VRF `RIBManager`s sharing `attrpool`, with lock-safe `leakSnapshot` projection and `overrideEntryMED` zero-copy handle reuse | **extends**: hosts RD/RT VRF runtime (BGP and non-BGP VRFs), adds `vpnImportStore` keyed by `(rd, fam, pfx)` and `overrideEntryExtCommunities` matching `overrideEntryMED` |
| Per-table Loc-RIB & forked event/install parity | `internal/core/rib/locrib/table_set.go` (`TableSet.Table`), `internal/core/redistevents/`, `internal/core/rib/routeinstall/` | Arbitrates per-table best paths in-process (`254`, `1000..1999`) and bridges forked producers via EventBus + RPC | **extends**: non-BGP VRFs read `locrib.Table(tableID)` in-process (or `redistevents.RouteChange` forked) and mirror imported VPN winners via `locrib` / `routeinstall` |
| Phase 8a L3VPN MPLS dataplane | `internal/core/mplsfib/events.go` (`OpPop` with `TableID`), `internal/component/sysrib/nhresolver.go` (`ResolveWithTransport`), `internal/plugins/fib/{kernel,vpp}/` | Programs kernel VRF `l3mdev` and VPP DEAG `OpPop` routes (`TableID` `1000..1999`), stacks `[transport, vpn]` in `sysrib` when `NextHopTableID == 254` | **extends**: `bgp-rib` allocates per-`(VRF, AF)` labels with `SourceL3VPN`, installs `OpPop` via `ze-plugin:mpls-fib-apply` RPC, and `.Unmap()`s `::ffff:` next hops so `sysrib` resolves IPv4 transport |
| DirectBridge & Plugin SDK RPCs | `pkg/plugin/rpc/bridge.go`, `pkg/plugin/sdk/` | Uniform in-process DirectBridge and external framed RPC mechanism | **extends**: adds `ze-plugin:mpls-fib-apply` so `bgp-rib` installs acknowledged `mplsfib` entries equally well in-process and forked |
| LDP MPLS label allocation | `internal/plugins/ldp/lib.go` (`LIB.AllocateLabel`) | Allocates local labels starting at 16 upward | **does not apply (partitioned)**: L3VPN PE uses a dedicated distinct default range (`100000..1048575`) and source ID `SourceL3VPN` (`6`) with EEXIST collision skip rather than sharing LDP's internal map |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/plugin/server`, `pkg/plugin/*` | "With no daemon running, a command that parses a config" | agrees | `network-instance` and `bgp-rib` schema/config validators run purely over parsed config and query-mode external plugin declarations with no daemon assumptions |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/bgp/plugins/rib` | "runs as one VRF-aware process serving all network instances (Option B2)" | agrees | L3VPN PE RD/RT import/export, label allocation, and non-BGP VRF hosting all execute inside the single `bgp-rib` `ribPlugin` process |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration." | agrees | `route-distinguisher` and `route-target` augment `/network-instance:network/network-instance:instance` from `ze_bgp`-gated `ze-rib.yang` (`ze-types.yang` holds reusable typedef/grouping only), so non-BGP builds carry zero L3VPN nodes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config`, `internal/component/bgp/plugins/rib` | "When the same YANG structure or type is needed in two places, factor it into a reusable grouping or typedef" | agrees | `typedef route-target` and `grouping route-target-policy` live once in `ze-types.yang` and are imported by `ze-rib.yang` (and reusable by future EVPN) |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | "The RIB owes no order between different prefixes it sends together" | agrees | Tests and selected-output paths preserve single-prefix/same-(RD, prefix) ordering without asserting cross-prefix wire sequence |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/core/rib`, `internal/component/sysrib` | "The RIB code the reactor code are based on the same commit compile" | agrees | Forked `bgp-rib` and `sysrib` share the same compiled families (`1/128`, `2/128`, `ipv4/unicast`, `ipv6/unicast`) and `ze-plugin:mpls-fib-apply` contract |
| `docs/architecture/rib/unified-locrib.md` | Owner requirement: internal and external system RIB | `internal/component/sysrib` | "support it both from internal and external correctly" | agrees | `sysrib`'s IPv4-mapped `.Unmap()` fix runs inside shared `nhResolver.ResolveWithTransport` for both internal and forked system RIBs |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/bgp/plugins/rib` | "The BGP RIB resolves next hops against directly connected networks" | agrees | Preserved intact; PE next hops resolve through `default` `locrib.Table(254)` (or remote metric RPC when forked) |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/server`, `pkg/plugin/*` | "Every engine operation names the message it carries" | agrees | New `ze-plugin:mpls-fib-apply` engine op explicitly declares its typed JSON RPC input/output structs (`MPLSFIBApplyInput`, `MPLSFIBApplyOutput`) and works over DirectBridge and framed RPC |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/server` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | `(mpls-fib, replay-request)` and `redistevents.RouteChange` use existing lossless EventBus delivery |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/plugins/networkinstance`, `internal/component/cli` | "The token-position rule for operational commands stays unchanged" | agrees | `show network instance` surfaces RD/RT using existing object-rooted / instance-first grammar without adding ad-hoc `--flags` |
| `docs/architecture/mpls/mpls-kernel.md` | Facts | `internal/core/mplsfib`, `internal/component/sysrib` | "Linux `AF_MPLS` pop routes whose `RTA_OIF` resolves to a VRF master device (`*netlink.Vrf`) strip the bottom MPLS label and perform IPv4/IPv6 FIB lookup in that VRF routing table, whereas `lo` egress pops look up in the main routing table." | agrees | `bgp-rib` emits `OpPop` with `TableID = vrfTableID`, `NextHop = zero`, and `Source = mplsfib.SourceL3VPN` (`6`), delegating to Phase 8a's VRF device termination |
| `docs/architecture/mpls/mpls-kernel.md` | Facts | `internal/core/mplsfib`, `internal/component/bgp/plugins/rib` | "In VPP v26.06 (`mpls_route_add_del`), an EOS=1 MPLS `pop` route whose unicast `FibPath` carries `SwIfIndex = ~0`, `NLabels = 1` (`implicitNullLabel` 3), and `FibPath.TableID = vrfIPTable` acts as a DEAG lookup path that pops the VPN label and routes the inner IPv4/IPv6 packet in VPP IP table `vrfIPTable` when that table exists." | agrees | Because `fib-vpp` derives `mr_eos_proto` from `e.FEC`, `bgp-rib` allocates one distinct VPN label for `(VRF, ipv4)` (`FEC: 0.0.0.0/0`) and one for `(VRF, ipv6)` (`FEC: ::/0`) |
| `standards/rfc/short/rfc4364.md` | Compliance Checklist | `internal/component/bgp/plugins/rib` | "[RFC4364-4.3.1-1] [MUST] If the CE is allowed to attach RTs to its routes, the PE MUST filter out all routes that contain RTs that the customer is not allowed to use. (§4.3.1)" | agrees | When `route-target allow-ce` is configured on an instance, CE BGP routes carrying any RT not listed in `allow-ce` are filtered out before VPN-IPv4/VPN-IPv6 conversion |
| `standards/rfc/short/rfc4364.md` | Compliance Checklist | `internal/component/bgp/plugins/rib` | "[RFC4364-4.3.1-2] [MUST] If the CE is not allowed to attach RTs to its routes, but does so anyway, the PE MUST remove the RT before converting the customer's route to a VPN- IPv4 route. (§4.3.1)" | agrees | When `route-target allow-ce` is absent (default), `overrideEntryExtCommunities` strips all Route-Target extended communities (type high `0x00`/`0x01`/`0x02`, subtype `0x02`) received from CE BGP before attaching the instance's `export` RTs |
| `standards/rfc/short/rfc4364.md` | Compliance Checklist | `internal/component/bgp/plugins/rib` | "[RFC4364-4.3.2-1] [MUST] To ensure interoperability among systems that implement this VPN architecture using MPLS label switched paths as the tunneling technology, all such systems MUST support Label Distribution Protocol (LDP) [MPLS-LDP]. (§4.3.2)" | agrees | FRR PE interop tests on both Linux kernel and VPP verify end-to-end L3VPN forwarding over LDP-signaled backbone LSPs |
| `standards/rfc/short/rfc4364.md` | Compliance Checklist | `internal/component/bgp/plugins/rib` | "[RFC4364-4.3.2-2] [MUST] In particular, Downstream Unsolicited mode MUST be supported on interfaces that are neither Label Controlled ATM (LC-ATM) [MPLS-ATM] nor Label Controlled Frame Relay (LC-FR) [MPLS-FR] interfaces (§4.3.2)" | agrees | Verified alongside `RFC4364-4.3.2-1` in FRR L3VPN PE interop tests over LDP DU Ethernet links |
| `standards/rfc/short/rfc4659.md` | Compliance Checklist | `internal/component/bgp/plugins/rib`, `internal/component/sysrib` | "[RFC4659-3.2-1] [MUST] When distributing IPv6 VPN routes, the advertising PE router MUST assign and distribute MPLS labels with the IPv6 VPN routes. (Section 3.2)" | agrees | `bgp-rib` assigns the `(VRF, ipv6)` VPN label on every originated `ipv6/mpls-vpn` route and installs its VRF `OpPop` (`FEC: ::/0`) first |
| `standards/rfc/short/rfc4659.md` | Compliance Checklist | `internal/component/bgp/plugins/rib`, `internal/component/sysrib` | "[RFC4659-4-2] [MUST] When the 16-octet IPv6 address contained in the BGP Next Hop field is encoded as an IPv4-mapped IPv6 address (see Section 3.2.1.2), the ingress PE MUST use IPv4 tunneling unless explicitly configured to do otherwise. (Section 4)" | agrees | `bgp-rib` and `sysrib` `.Unmap()` `::ffff:a.b.c.d` next hops so table-254 lookup selects the IPv4 MPLS transport LSP (e.g., LDP over IPv4 core) |
| `standards/rfc/short/rfc4360.md` | Compliance Checklist | `internal/core/bgp/attribute` | "[RFC4360-2-1] [MUST] Two extended communities are declared equal only when all 8 octets of the community are equal. (§2)" | agrees | Canonical RT comparison, parsing, and deduplication in `internal/core/bgp/attribute` and `bgp-rib` compare all 8 octets cleanly |
| `standards/rfc/short/rfc4360.md` | Compliance Checklist | `internal/core/bgp/attribute`, `internal/component/bgp/plugins/rib` | "[RFC4360-6-1] [MUST NOT] The Extended Community attribute MUST NOT be used to modify the BGP best path selection algorithm in a way that leads to forwarding loops. (§6)" | agrees | RT filtering and attachment govern import/export scope only without altering RFC 4271 best-path tie-breakers; re-export loops are blocked explicitly |
| `standards/rfc/short/rfc5701.md` | Compliance Checklist | `internal/core/bgp/attribute` | "[RFC5701-2-1] [MUST] The IPv6 Address Specific Extended Community Attribute is a transitive, optional BGP attribute [BGP-4]. (§2)" | agrees | Preserved alongside 8-octet Extended Communities across zero-copy `attrpool.Handle` attribute stripping and origination |
| `docs/architecture/update-building.md` | Design decisions | `spec subsystems` | "Gate draft-simpson 0x0800" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/update-building.md` | Design decisions | `spec subsystems` | "A condition-flip rebuild of" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-30) |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `spec subsystems` | "Record the exact count, latest" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-01) |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "The short form at the edge" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-04) |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "A list the printer groups" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-04) |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "A validation hint whose line" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-05) |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "A deactivated list entry never" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-05) |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "`ze config edit -f` refuses" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-08) |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "`connection md5` of a BGP" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-18) |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "A BGP configuration where" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-23) |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "A duplicate watchdog route," | agrees | Phase 8b does not alter or conflict with this decision (2026-12-25) |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `spec subsystems` | "Ze excludes BGP route-flap" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-02) |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `spec subsystems` | "Interface and neighbor change" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-22) |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `spec subsystems` | "The unit of an interface or" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-30) |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `spec subsystems` | "A peer's link scope is published" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-30) |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `spec subsystems` | "A commit that removes an address" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `spec subsystems` | "The loss of its local address" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | `spec subsystems` | "Every `policy route` rule" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-27) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "modifies an existing config line (such as inserting automatic members" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "Everything on the bus is a" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "A `send > to` list written" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "A `receive > from` list limits" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "A send and a receive allow-list" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "What is written on the participant" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "The bus does not arbitrate" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "One display shows every registered" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "Keep allowing plaintext gNMI" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-24) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "REST, gRPC and gNMI give no" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-22) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "Route distribution that is" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-04) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "An origin NLRI that carries" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-08) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "The dissemination role graph" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-08) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "An API config session (REST," | agrees | Phase 8b does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/config/environment.md` | Design decisions | `spec subsystems` | "Whenever a setting has an" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/config/environment.md` | Design decisions | `spec subsystems` | "Configuration settings remain" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/config/environment.md` | Design decisions | `spec subsystems` | "The precedence order in the" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/config/environment.md` | Design decisions | `spec subsystems` | "An environment-only bootstrap" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/config/environment.md` | Design decisions | `spec subsystems` | "Syslog accepts hostnames as" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/config/environment.md` | Design decisions | `spec subsystems` | "Logging configuration lives" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/config/environment.md` | Design decisions | `spec subsystems` | "supports multiple syslog hosts (each with its own address or hostname" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/hub-architecture.md` | Design decisions | `spec subsystems` | "Start interfaces first, then" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-13) |
| `docs/architecture/hub-architecture.md` | Design decisions | `spec subsystems` | "Start eligible routing protocols" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-13) |
| `docs/architecture/hub-architecture.md` | Design decisions | `spec subsystems` | "Start configured SSH without" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-13) |
| `docs/architecture/hub-architecture.md` | Design decisions | `spec subsystems` | "Stagger eligible routing protocol" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-13) |
| `docs/architecture/hub-architecture.md` | Design decisions | `spec subsystems` | "The three ordering decisions" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/hub-architecture.md` | Design decisions | `spec subsystems` | "Order BGP in the routing configuration" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "The pipe wins: a command path" | agrees | Phase 8b does not alter or conflict with this decision (2026-08-21) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "A pipe operation works on the answer of the command before it." | agrees | Phase 8b does not alter or conflict with this decision (2026-11-30) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "When BGP graceful restart" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-01) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "a record holding scalar keys beside a nested list renders its scalar" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-06) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "are retired into" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-08) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Interface admin state (`up`/`down`)," | agrees | Phase 8b does not alter or conflict with this decision (2026-12-06) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "they change the machine's state directly, in place of the Unix commands." | agrees | Phase 8b does not alter or conflict with this decision (2026-12-08) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Each operational subject owns" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-07) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "are standard pipe commands across subjects. Server-side indexed narrowing" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-07) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "fits the terminal horizontally. Ze uses horizontal columns when they fit" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-07) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Identity-keyed maps no longer" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-08) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "`peer` vs `address` field" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-24) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Uniform route payload shape" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-17) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "One word typed after the command is the value of that selector, and the dispatcher rewrites the line into the pipe form in one place" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-09) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "When the one word typed after" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-09) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "A word left over after a command's" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-09) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Every command declares, for" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-10) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "it is judged by that type's check, the address-family registry lookup with no shorthand expansion" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-10) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Before the first release Ze" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-13) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "A command may not register" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-10) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "A configured object whose" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-11) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "is an IP form and only an IP form, as on other routers, where the word after the route-table command is an address or a prefix" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "it narrows the command's own data, in the daemon or the plugin, before the command answers." | agrees | Phase 8b does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "The BGP peers are their own" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "`show bgp peer` answers the" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "The compact table keeps every field it carries, and is not cut to the ten or so columns the other NOSes show" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "the session state name when the session is not established, in lower case as Ze's" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Shown a history example whose row held" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-15) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Every operational JSON key" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-17) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "On `show bgp peer`, the default" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-19) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Thomas said (voice-transcribed) “we" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-19) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "selects peers in remote AS 65001." | agrees | Phase 8b does not alter or conflict with this decision (2026-12-19) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "On `show bgp peer`, `name`" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-19) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "A named commit holds announcements" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-21) |
| `docs/architecture/web-interface.md` | Design decisions | `spec subsystems` | "No default: refuse to start" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-24) |
| `docs/architecture/web-interface.md` | Design decisions | `spec subsystems` | "Login form + session cookie" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-24) |
| `docs/architecture/web-interface.md` | Design decisions | `spec subsystems` | "Gate the JSON API under the" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-24) |
| `docs/architecture/web-interface.md` | Design decisions | `spec subsystems` | "Enforce each authenticated" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-24) |
| `docs/architecture/web-interface.md` | Design decisions | `spec subsystems` | "A browser that presents no" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-30) |
| `docs/architecture/web-interface.md` | Design decisions | `spec subsystems` | "The shared-secret authentication" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-30) |
| `docs/architecture/web-interface.md` | Design decisions | `spec subsystems` | "The looking glass is a public" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-30) |
| `docs/architecture/web-interface.md` | Design decisions | `spec subsystems` | "The RFC 8522 API follows the" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-30) |
| `docs/architecture/storage-backends.md` | Design decisions | `spec subsystems` | "Configuration restore uses" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-01) |
| `docs/architecture/storage-backends.md` | Design decisions | `spec subsystems` | "During a live configuration" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-01) |
| `docs/architecture/storage-backends.md` | Design decisions | `spec subsystems` | "Keep the BGP graceful-restart" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-01) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "A commit fails when it configures" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "A configuration that holds" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "The VPP firewall verifier," | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Every data-plane selector" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "BGP egress next-hop rewriting" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Egress export chains configure" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-04) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Built-in `next-hop:auto`," | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Within an export chain, explicit" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Explicit next-hop addresses" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-04) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Auto-appended trailing `next-hop:auto`" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Every automatic filter-chain" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Ze always starts. The configuration" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-26) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "The rule of 2026-11-23 above," | agrees | Phase 8b does not alter or conflict with this decision (2026-11-26) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "The two rows of 2026-11-26" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-29) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Each plugin registers its" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-30) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "When a plugin whose `mandatory`" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-30) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Keep existing plugin failure" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "The reactor's subscriber of" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-30) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "The two reactor commands that" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-18) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "An incomplete BGP peer definition," | agrees | Phase 8b does not alter or conflict with this decision (2026-12-01) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "An accepted configuration" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-01) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "A firewall term's `source-address`" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-04) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Table-0 MPLS ingress pushes" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-28) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Ze provides the built-in `admin`" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-09) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "A BGP prefix-list entry may" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-11) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Ze accepts by default a second" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-22) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Ze never starts with a policy" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-23) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "The two 2026-11-26 and 2026-11-29" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "By default a long-lived stale" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-27) |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `spec subsystems` | "The IPsec engine (the `ike`" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-18) |
| `docs/architecture/cli/command-completion.md` | Design decisions | `spec subsystems` | "key that declares a value check completes its value from that declaration" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-10) |
| `docs/architecture/fleet-config.md` | Design decisions | `spec subsystems` | "A reload that changes the" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/fleet-config.md` | Design decisions | `spec subsystems` | "Thomas chose “Allow first" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-25) |
| `docs/architecture/resolve.md` | Design decisions | `spec subsystems` | "Ze itself never reads or uses" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/resolve.md` | Design decisions | `spec subsystems` | "Ze CLI commands obtain their" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/resolve.md` | Design decisions | `spec subsystems` | "Local CLI DNS configuration" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/testing/interop.md` | Design decisions | `spec subsystems` | "Each Docker interop suite" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/testing/interop.md` | Design decisions | `spec subsystems` | "End the historical 4.2 api-flow" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-30) |
| `docs/architecture/testing/interop.md` | Design decisions | `spec subsystems` | "Repair the scoped VPN helper" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-30) |
| `docs/architecture/appliance/self-update.md` | Design decisions | `spec subsystems` | "The automatic update is for" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-28) |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `spec subsystems` | "`ze_exabgp` is a dependent" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-19) |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `spec subsystems` | "Every shipped optional feature" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-21) |
| `docs/architecture/address-group-owner.md` | Design decisions | `spec subsystems` | "Replace `firewall domain-group`" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-11) |
| `docs/architecture/address-group-owner.md` | Design decisions | `spec subsystems` | "Move the bounded change log" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `spec subsystems` | "The looking glass may serve" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `spec subsystems` | "The web and looking glass" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `spec subsystems` | "A certificate that cannot" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-26) |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `spec subsystems` | "In `open` mode the RFC 8522" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-30) |
| `docs/architecture/fleet-alarms.md` | Design decisions | `spec subsystems` | "For a declared device that" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-25) |
| `docs/architecture/mcp/overview.md` | Design decisions | `spec subsystems` | "MCP gives no access to a caller" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-22) |
| `docs/architecture/aaa-tacacs.md` | Design decisions | `spec subsystems` | "A RADIUS or TACACS+ server" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-22) |
| `docs/architecture/provisioning/image-server.md` | Design decisions | `spec subsystems` | "An enabled image server names" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-22) |
| `docs/architecture/config/system-update.md` | Design decisions | `spec subsystems` | "A Ze release is named YY.WW.DR:" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-09) |
| `docs/architecture/config/system-update.md` | Design decisions | `spec subsystems` | "R in YY.WW.DR is the build's" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-17) |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `spec subsystems` | "A peer filtered by IRR does" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-22) |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `spec subsystems` | "Lists refresh at the configured" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-22) |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `spec subsystems` | "An install of Ze that is not" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-28) |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `spec subsystems` | "The launcher runs the latest" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-28) |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `spec subsystems` | "The systemd unit that ze install" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-28) |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `spec subsystems` | "Old versions are kept: installing" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-28) |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `spec subsystems` | "The version commands take" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-28) |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `spec subsystems` | "There is no install.sh. The" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-28) |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `spec subsystems` | "Ze does not require root to" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-28) |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `spec subsystems` | "A first-release version directory" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-28) |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `spec subsystems` | "On vendor Linux kernels, the" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-06) |
| `docs/architecture/meta/role.md` | Design decisions | `spec subsystems` | "Follow the RFC, BIRD and FRR" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-07) |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `spec subsystems` | "A peer with `rib from disable`" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-04) |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `spec subsystems` | "Use the 5.0 format for API" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-03) |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `spec subsystems` | "An ExaBGP script is an ordinary" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `spec subsystems` | "The routes of a migrated ExaBGP" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-05) |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `spec subsystems` | "ExaBGP wrapper endpoints request" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-27) |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `spec subsystems` | "Static policy groups hold" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `spec subsystems` | "All firewall tables referencing" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-13) |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `spec subsystems` | "Refresh the shared expiry" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-13) |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `spec subsystems` | "The 2026-12-13 cross-table" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `spec subsystems` | "Preserve learned `dynamic`" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-14) |
| `docs/guide/graceful-restart.md` | Design decisions | `spec subsystems` | "Graceful Restart and Long-Lived" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-22) |
| `docs/guide/graceful-restart.md` | Design decisions | `spec subsystems` | "Preserve LLGR_STALE on every" | agrees | Phase 8b does not alter or conflict with this decision (2026-10-14) |
| `docs/guide/graceful-restart.md` | Design decisions | `spec subsystems` | "Toward an IBGP neighbour without" | agrees | Phase 8b does not alter or conflict with this decision (2026-10-14) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "we should use/store the hash" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-01) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "A fresh download generates" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-01) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The interactive CLI and config" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-02) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "BGP BFD leaves (`strict`," | agrees | Phase 8b does not alter or conflict with this decision (2026-11-24) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "BFD client grammar across" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-24) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "A session editor (SSH, attached" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-08) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The adoption offer is by identity" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-08) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "the one typing the same changes needs; a user whose profile refuses it is offered nothing." | agrees | Phase 8b does not alter or conflict with this decision (2026-12-08) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Only the sessions of the same" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-08) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The config editor's session" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-09) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The allow and deny source" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-11) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "WireGuard, whose socket the" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-11) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "is Ze's one named list of addresses and prefixes. Every config leaf where an operator writes addresses or prefixes" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-11) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Refuse the commit: a deny," | agrees | Phase 8b does not alter or conflict with this decision (2026-12-11) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "One keyword, `none`, may stand" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-11) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "A deny, drop or reject rule" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-11) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The row above that begins" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-11) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Every named definition a config" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "An address group names each" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "A list may name a defined" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Keep `address-group` with" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "A nonempty group with no address" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The longest matching prefix" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Equal-length matches on both" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "A management access change" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Protect the entire `policy`" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Investigate chained set lookups" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "An address group has at most" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "An address group `url` accepts" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "modifier for the complement of membership. The default is ordinary membership." | agrees | Phase 8b does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "`invert yes` applies to `cidr`," | agrees | Phase 8b does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The 2026-12-12 row above is" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "so BGP prefix-lists and service ACLs never encounter pairs." | agrees | Phase 8b does not alter or conflict with this decision (2026-12-18) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Add `external` as a 6th mutually" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-18) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The two 2026-12-18 rows above" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-20) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Use `tcp-mss` for the fixed" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-21) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Every service that contacts" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-22) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The source address of the" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-22) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Ze has no built-in server." | agrees | Phase 8b does not alter or conflict with this decision (2026-12-22) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "An IPsec peer that Ze connects" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-22) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Completion lists the well-known" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-22) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "On a service that binds its" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The 2026-12-12 `policy` root" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The shared draft of the session" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-27) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Pending changes carry no numbers:" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-27) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "When Ze cannot tell what the" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-27) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "An entry renamed, saved, and" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-27) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "When you delete an entry in" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-27) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "`discard saved all` clears" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-27) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "`discard force <path>` confirms" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-27) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Resuming a session that clashes" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-27) |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `spec subsystems` | "The BGP Egress Peer Engineering" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-01) |
| `docs/architecture/api/process-protocol.md` | Design decisions | `spec subsystems` | "At boot, a plugin that only" | agrees | Phase 8b does not alter or conflict with this decision (2026-11-28) |
| `docs/architecture/api/process-protocol.md` | Design decisions | `spec subsystems` | "Narrow exception to the 2026-11-23" | agrees | Phase 8b does not alter or conflict with this decision (2026-12-06) |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
1. **Configuration:** Operator sets `network { instance <name> { table <id>; interface [...]; route-distinguisher <rd>; route-target { import [...]; export [...]; both [...]; allow-ce [...]; } } }`.
2. **Backbone BGP (`default`):** Remote PE / RR sessions deliver `ipv4/mpls-vpn` (`1/128`) and `ipv6/mpls-vpn` (`2/128`) UPDATEs into `bgp` reactor -> `(bgp, update)` / DirectBridge -> `default` `RIBManager`.
3. **Customer VRF routes:** Received from CE BGP peers in `network/instance/<name>/bgp` -> VRF `RIBManager`, OR from connected/static/OSPF/IS-IS via `locrib.Table(vrfTableID)` (in-process) / `redistevents.RouteChange` (forked).
4. **MPLS replay & teardown:** `fib-kernel` / `fib-vpp` emits `(mpls-fib, replay-request)`; `bgp-rib` re-applies active VRF `OpPop` entries synchronously via `ze-plugin:mpls-fib-apply`.

### Transformation Path
1. **Config normalization & delivery:** `ExpandRouteTargetBoth` runs alongside `ApplyPasswordHashing` during `LoadConfig`, `ze config fmt`, and editor commit, expanding `both` into canonical deduplicated `import` and `export` lists and deleting ephemeral `both`. `bgp-rib` reads the `network` config root in `config_tx.go`, validates RD/RTs and duplicate RDs, and updates `ribPlugin`'s VRF L3VPN state (starting lightweight VRF state even for non-BGP VRFs).
2. **Label allocation & synchronous MPLS installation:** For each L3VPN VRF (`export` RTs present and valid `route-distinguisher`), `bgp-rib` allocates two stable labels from `100000..1048575` (`(vrfTable, IPv4)` and `(vrfTable, IPv6)`), calls `sdk.Plugin.ApplyMPLSEntries` (`ze-plugin:mpls-fib-apply`), skipping on `EEXIST` collision up to a bounded retry count, and waits for synchronous data-plane acknowledgement (`fib-kernel` VRF device `OpPop` or `fib-vpp` DEAG `OpPop`) BEFORE originating VPN routes into `default`. On label exhaustion or data-plane refusal, `bgp-rib` suppresses export origination and raises doctor finding `doctor-bgp-l3vpn-label`.
3. **Backbone VPN -> VRF import (`1/128`, `2/128` -> VRF):** `default` `RIBManager` runs `checkRouteBestChangeLocked` per `(RD, prefix)`. Outside shard locks, `projectVPNImport` matches the route's Extended Communities against active VRF `import` RTs. For each matching target VRF, it extracts the bottom VPN label via `nlri.ParseLabelStack`, unmaps `::ffff:a.b.c.d` next hops, clones the `RouteEntry` (reusing `ASPath`, `Communities`, `LargeCommunities`, `OtherAttrs` handles zero-copy), inserts into the target VRF's `vpnImportStore` keyed by `(rd, fam, pfx)`, runs best-path selection across remote PEs/RDs + local CE routes, mirrors the selected path to `locrib.Table(vrfTableID)` (or `routeinstall.Sink`) with `Labels: [vpnLabel]` and `NextHopTableID: 254` (triggering Phase 8a's `[transport, vpn]` push stack in `sysrib`), and—when the target VRF has CE BGP peers—originates the stripped unicast route via `update hex` with preserved wire attributes (`OtherAttrs` included).
4. **VRF -> Backbone VPN export & same-PE Section 4.3.6:** When a VRF's native unicast best path changes (CE BGP winner or non-BGP `locrib`/`redistevents` winner; imported VPN routes and `NextHopTableID != 0` leaks are excluded to prevent loops):
   - If the VRF has a configured `route-distinguisher` and non-empty `export` RTs, and its per-`(VRF, AF)` MPLS label is data-plane-acknowledged, `bgp-rib` applies RFC 4364 Section 4.3.1 (if `allow-ce` is configured and non-empty, drop routes containing any RT not in `allow-ce`; otherwise strip all RT extended communities from `Bundle.ExtCommunities`), attaches the VRF's `export` RTs via `overrideEntryExtCommunities` (sharing `ASPath`, `Communities`, `LargeCommunities`, `OtherAttrs` handles zero-copy), builds the VPN NLRI (`vpn.NewVPN` with RD, `[vpnLabel]`, prefix), and originates `ipv4/mpls-vpn` or `ipv6/mpls-vpn` into `default` peers via `update hex attr set ... nhop self nlri ...`.
   - For any co-located VRF on the same PE whose `import` RTs intersect those exported RTs, `bgp-rib` performs RFC 4364 Section 4.3.6 direct in-memory import keyed by source VRF, installing into target `locrib.Table(dstTableID)` with `NextHopTableID = srcTableID` and NO MPLS label.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config / CLI Editor -> Daemon `config.Tree` | YANG `ze:ephemeral` + `ExpandRouteTargetBoth` normalization; `ToPluginMap` delivers canonical `import` / `export` / `allow-ce` / `route-distinguisher` | Yes (Design) |
| `bgp-rib` <-> `plugin/server` -> `mplsfib` (`fib-kernel` / `fib-vpp`) | Typed synchronous `ze-plugin:mpls-fib-apply` RPC (`pkg/plugin/rpc`, DirectBridge in-process, framed JSON external) + `(mpls-fib, replay-request)` EventBus | Yes (Design) |
| `bgp-rib` (`default`) <-> `bgp` Reactor | `UpdateRouteRequest` (`update hex attr set <raw> nhop self nlri ipv4/mpls-vpn|ipv6/mpls-vpn|ipv4/unicast|ipv6/unicast`) preserving `OtherAttrs` and `attrpool` values | Yes (Design) |
| `bgp-rib` <-> Non-BGP VRF `locrib` / `sysrib` | In-process `locrib.Table(tableID)` `InsertForward`/`OnChange`; forked `redistevents.RouteChange` + `routeinstall.NewForTable(tableID)` | Yes (Design) |

### Changed-Wire Census

**Search evidence:** Searched `internal/` and `pkg/` for `Method.*=`, `UpdateRoute`, `mpNextHopAddr`, `parseRouteTarget`, `SAFIVPN`, `ConfigRoot`, `ApplyPasswordHashing`, `test/interop/`, `test/` (`.ci`), and `ze-network-instance-conf` across Go, YANG, and shell/Python/frr fixtures; positive controls: `MethodRouteInstallBatch`, `ParseSingleExtCommunity`, `BuildVPN`, and `bgp-vpn-frr` interop fixtures.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `ze-plugin:mpls-fib-apply` RPC | writer | `pkg/plugin/sdk/sdk_mpls.go` (`ApplyMPLSEntries`, `RemoveMPLSLabelSource`) from `internal/component/bgp/plugins/rib` | DirectBridge and framed JSON RPC caller for `MPLSFIBApplyInput` | New wire op; backward-compatible addition |
| `ze-plugin:mpls-fib-apply` RPC | reader | `internal/component/plugin/server/dispatch_mpls.go` (`opMPLSFIBApply`) -> `internal/core/mplsfib/events.go` (`Apply`, `ApplyReplay`, `RemoveLabelSource`) | Registered engine op in plugin server | New wire op; enforces `ValidateEntry` and synchronous acknowledgement |
| `network/instance` config JSON (`ConfigSection`) | writer | `internal/component/config/tree.go` (`ToPluginMap`) after `ExpandRouteTargetBoth` (`internal/component/config/`) | Reads `ze-network-instance-conf.yang` + `ze-rib.yang` augment | Additive optional fields (`route-distinguisher`, `route-target/{import,export,allow-ce}`); `both` removed before emission |
| `network/instance` config JSON (`ConfigSection`) | reader | `internal/core/networkinstance/config.go` (`ParseMap`), `internal/component/bgp/plugins/rib/config_tx.go`, existing VRF plugins (`ospf`, `isis`, `static`, `iface`) | `iface`/`ospf`/`isis`/`static` ignore unknown keys in instance map | Preserved; existing non-VPN readers unaffected |
| BGP `ipv4/mpls-vpn` (`1/128`) & `ipv6/mpls-vpn` (`2/128`) UPDATE | writer | `internal/component/bgp/plugins/rib` -> `update_wire.go` (`ParseUpdateWire`) -> `internal/component/bgp/reactor/selected_origin.go` / `BuildVPN` | `BuildVPN` + `MPNextHopProfile` already encode `RD=0` and `::ffff:a.b.c.d` | Reused unchanged wire encoding (`RFC4364`, `RFC4659`) |
| BGP `ipv4/mpls-vpn` (`1/128`) & `ipv6/mpls-vpn` (`2/128`) UPDATE | reader | `internal/component/bgp/reactor`, `internal/component/bgp/plugins/rib/rib_bestchange.go` (`mpNextHopAddr`), remote FRR/BIRD/GoBGP PEs (`test/interop/scenarios/`) | `.Unmap()` `::ffff:a.b.c.d` in `mpNextHopAddr` + `nhResolver` | Fixes IPv4-mapped IPv6 next-hop unmapping without changing wire bytes |

### Integration Points
- `internal/core/bgp/attribute`: exports shared `ParseRouteTarget`, `IsRouteTarget`, `FormatRouteTarget` reused by `network-instance`, `ze-types`, `bgp-rib`, `nlri/rtc`, and future EVPN.
- `internal/component/bgp/plugins/rib`: `ribPlugin` hosts L3VPN VRF controllers alongside Phase 6's `vrfLeakStore` and `RIBManager`s.
- `internal/component/sysrib/nhresolver.go`: `.Unmap()`s IPv4-mapped IPv6 next hops during `ResolveWithTransport` for `[transport, vpn]` label stacking.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | Config normalized at config layer; dataplane labels go through `ze-plugin:mpls-fib-apply` -> `mplsfib.Apply` -> `fib-kernel`/`fib-vpp`; routes enter VRF tables via `locrib.Table` / `routeinstall` and reach FIB solely through `sysrib` |
| No unintended coupling | Yes | `ze-network-instance-conf.yang` imports only `ze-types`, zero `ze_bgp` dependency; `ze-rib.yang` owns the `/network/instance` L3VPN augment under `ze_bgp` |
| No duplicated functionality | Yes | Reuses `nlri/vpn`, `UpdateBuilder.BuildVPN`, `update hex`, `attrpool`, `locrib.TableSet`, `mplsfib.OpPop`, and `sysrib` `[transport, vpn]` stacking |
| Zero-copy preserved | Yes | `attrpool.Handle`s shared across `default` <-> VRF via `RouteEntry.Clone()` + `overrideEntryExtCommunities` (only `ExtCommunities` handle re-interned) |
| Registration over hardcoding, outbound | Yes | `ze-plugin:mpls-fib-apply` registers via `RegisterEngineOp`; `route-target` validator registers via `RegisterValidators`; `SourceL3VPN` follows existing MPLS source constant pattern |
| Registration over hardcoding, inbound | Yes | No switch or central table enumerates L3VPN instances or features; `ze-types.yang` + `ze-rib.yang` + `ze-network-instance-conf` drive completion and validation uniformly |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Phase 6 (`spec-vrf-6-redistribution`, closed) lands `rib_leak.go`, `config_tx.go`, `rib_vrf_runtime.go`, and `redistevents.RouteChangeEntry.NextHopTableID` in substantially the current form | Working tree `git diff` of Phase 6 files and instructions | Merge conflict or minor refactor in `bgp-rib` before Phase 8b claims | Closed on `main` across `ef56d16ff3`, `5c83a4c38b`, `2da7c6a23a`, `8e32cb9e3b`, `3595acc52b`, `5bb03b03f4`; exact symbols verified present (`ribPlugin`, `vrfLeakStore`, `ExtractInstanceImportRules`, `NextHopTableID`) | confirmed |
| A-2 | `update hex attr set <raw> nhop self nlri ipv4/mpls-vpn\|ipv6/mpls-vpn add <nlri>` in `update_wire.go` + `reactor` admits raw attributes (`OtherAttrs`), computes per-peer `ExportPolicy` and `nhop self` (`RD=0`, `::ffff:` for VPNv6 over IPv4), and withdraws cleanly on `del` | Read `update_wire.go`, `origin_build.go`, `selected_origin.go`, `mpnlri.go`, and `update_build_vpn.go` | Originating VPNv4/VPNv6 or CE BGP routes via `update hex` would fail or lose attributes on wire | Dedicated reactor + `bgp-rib` integration unit tests in Stage C Phase 3 | confirmed |
| A-3 | VPP DEAG `OpPop` requires separate VPN labels per `(VRF, AF)` (`0.0.0.0/0` vs `::/0`) while Linux `l3mdev` accepts both seamlessly | `docs/architecture/mpls/mpls-kernel.md` Facts table & `internal/plugins/fib/vpp/mplsentry.go` | Could waste a second label on Linux (harmless; 1M-label space) vs broken IPv6 on VPP | `TestL3VPNLabelAllocatorCollisionAndReplay`, `test/vpp/vpp-ni-l3vpn-pe.ci` (80/80 under load), and `l3vpn-pe-vpp-frr` interop PASS on `Rex Claude` (per-`(VRF, AF)` VPP DEAG `OpPop` labels `100000..100003` confirmed in `vppctl show mpls fib`) | confirmed |
| A-4 | Non-BGP VRFs when `bgp-rib` runs forked can observe local VRF routes accurately via `(redistribute, route-change)` (`redistevents.RouteChangeBatch` carrying `Table` and `NextHopTableID`) + `(redistribute, replay-request)` | `internal/core/redistevents/events.go` and `internal/plugins/redistribute/instance_import.go` | Forked non-BGP VRF could see multiple protocols for one prefix without `locrib` AD resolution | `TestL3VPNNonBGPVRFInProcessAndForked` (`rib_l3vpn_pe_test.go`) comparing in-process `locrib` vs forked `redistevents` parity + `test/plugin/ni-l3vpn-pe.ci` (80/80 under load including forked mode) | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | MPLS label collision with LDP (`16..`) or RSVP-TE (`1000..`) or EPE configured SRGB | `mplsfib.Apply` returns `unix.EEXIST` or duplicate-label refusal | Allocate from `100000..1048575`, skip occupied labels up to bounded retries on `EEXIST`, and surface `doctor-bgp-l3vpn-label` failing closed before advertising VPN routes |
| R-2 | Import/export routing loop between `default` VPN table and non-BGP/BGP VRFs (`VRF -> VPN -> same VRF` or `imported VPN -> re-exported VPN`) | Duplicate prefixes oscillating in `locrib` or `bgp-rib` | Exclude `vpnImportStore` entries and `NextHopTableID != 0` / `Source == bgpProtocolID` paths from VRF export; key `locrib` imported VPN paths with distinct `vpnLocRIBInstance` |
| R-3 | Deadlock between `RIBManager.sh.mu`, `r.peerMu`, `ribPlugin.mu`, and synchronous `ApplyMPLSEntries` / `UpdateRoute` RPCs | Blocked unit test or timeout under concurrent reload/withdraw | Capture snapshots under lock, release ALL locks before cross-VRF projection, `ApplyMPLSEntries`, or `UpdateRoute` calls (matching `rib_leak.go` discipline) |
| R-4 | Sibling Phase 6 uncommitted edits touched before closure | Dirty file conflict in `bgp/plugins/rib` | Hard gate: do NOT edit `internal/component/bgp/plugins/rib/` or `internal/plugins/redistribute/` until `spec-vrf-6-redistribution` closes |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Only routers configuring `route-distinguisher` / `route-target` on `network { instance }` (or VPNv4/VPNv6 next-hop unmapping); non-VRF BGP, ordinary VRF unicast BGP/OSPF/IS-IS, and non-BGP builds stay isolated |
| How is it reverted? | Single commit revert (for Commit A); runtime VRFs withdraw labels cleanly via `RemoveMPLSLabelSource` |
| Who else touches this path? | `spec-vrf-6-redistribution` (Phase 6, closed); future `spec-bgp-evpn-instance-route-targets.md` consumes shared `route-target-policy` and `attribute.ParseRouteTarget` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze.conf` / CLI `network instance <vrf> route-target both ...` | → | `ExpandRouteTargetBoth` + `ParseRouteTarget` + `config_tx.go` | `TestExpandRouteTargetBothCanonicalLists` |
| `bgp-rib` VRF label allocator | → | `sdk.Plugin.ApplyMPLSEntries` -> `opMPLSFIBApply` -> `mplsfib.Apply` | `TestMPLSFIBApplyRPCAcknowledgedInProcessAndForked` |
| `default` `ipv4/mpls-vpn` / `ipv6/mpls-vpn` best-path -> VRF Loc-RIB & CE BGP | → | `RIBManager.projectVPNImport` -> `locrib.Table` & `UpdateRoute` | `TestL3VPNPEImportExportEndToEnd` |
| Non-BGP VRF `locrib` / `redistevents` route -> `default` VPNv4/VPNv6 | → | `RIBManager.exportNonBGPVRFRoute` -> `UpdateRoute` (`update hex`) | `TestL3VPNNonBGPVRFInProcessAndForked` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Non-default instance with `route-distinguisher` and `route-target` (`import`, `export`, `both`) | `bgp-rib` allocates distinct per-`(VRF, AF)` MPLS labels (`0.0.0.0/0` & `::/0`), installs VRF `OpPop` entries synchronously in active dataplane (`fib-kernel` / `fib-vpp`) via `ze-plugin:mpls-fib-apply` before advertising, originates VPNv4/VPNv6 in `default` with RD, VPN label, and export RTs, and imports ONLY RT-matched VPNv4/VPNv6 routes (preserving multi-RD best-path selection across distinct PEs) into the target VRF table | Routes in `default` VPN table lacking any matching VRF `import` RT remain filtered out from VRF tables (`RFC4364-4.3.2-4`); non-VRF RR/explicit `retain` speakers still hold received VPN routes for reflection |
| AC-2 | Customer VRF with CE BGP peer exchanging routes across VPNv4/VPNv6 (including RFC 4659 Section 3.2.1.2 `::ffff:a.b.c.d` next hops and RFC 4364 Section 4.3.6 same-PE VRF-to-VRF) | Direct in-memory import/export inside `bgp-rib` reuses `attrpool.Handle`s zero-copy, preserves RFC 4364 Section 4.3.6 BGP path attributes (AS_PATH, ORIGIN, MED, COMMUNITIES, LARGE_COMMUNITIES, unknown transitive `OtherAttrs`) across VPNv4/VPNv6 <-> CE BGP, unmaps `::ffff:a.b.c.d` next hops into table 254 IPv4 lookup, installs same-PE VRF-to-VRF leaks with `NextHopTableID: srcTableID` and no MPLS label, and enforces RFC 4364 Section 4.3.1 (default strips CE RTs; `allow-ce` drops unauthorized RTs) | Non-RT extended communities (e.g., `origin:` / Site of Origin) stay preserved on VRF->VPN export unless policy removes them, per RFC 4364 Section 7 |
| AC-3 | Non-BGP customer VRF (`route-distinguisher` + `route-target` + static, connected, or OSPF routes, NO `bgp { }` block) | Served through the exact same `bgp-rib` RT import/export table wired to `locrib.DefaultTables().Table(tableID)` (in-process) and `redistevents` + `routeinstall` (forked): local VRF routes export as VPNv4/VPNv6 in `default`, RT-matched VPN routes install into the VRF's Loc-RIB with `Labels: [vpnLabel]` and `NextHopTableID: 254`, and imported routes never re-export back into `default` | Existing Phase 6 `network/import` `vrf-leak` entries remain untouched and excluded from VPN export so no two leaking paths fight |
| AC-4 | FRR remote PE interop on BOTH Linux kernel and VPP | End-to-end L3VPN IPv4 and IPv6 packet forwarding between customer CE networks across two VRFs over an LDP/MPLS backbone between Ze PE and FRR remote PE; proven RED when RT import is reverted | Non-matching VRFs with disjoint RTs keep overlapping prefixes isolated with no cross-VRF leakage |
| AC-5 | Config validation, `both` normalization, live reload, replay & doctor | `both` expands deterministically into `import` and `export` lists on load, fmt, and commit (`show` agrees after single-direction edits); invalid RD/RT, `export` without RD, and duplicate RD across VRFs fail with `opererr` fixes; `ze_bgp`-less builds expose zero RD/RT nodes; live reload updates RTs/labels non-disruptively; `(mpls-fib, replay-request)` restores VRF `OpPop` entries; `ze show doctor` reports label failures under `doctor-bgp-l3vpn-label` | Existing instances without RD/RT continue running unchanged unicast BGP/IGP/static protocols |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures PE VRF `cust-a` with RD `65000:10` and `route-target both 65000:10` + backbone VPNv4/VPNv6 + LDP | `ExpandRouteTargetBoth` -> `ze-rib` parse -> per-`(VRF, AF)` label alloc -> `ze-plugin:mpls-fib-apply` `OpPop` -> `bgp-rib` RT export/import -> `locrib.Table(1001)` (`Labels`, `NextHopTableID=254`) -> `sysrib` `[ldp, vpn]` stack -> `fib-kernel` / `fib-vpp` | `test/plugin/ni-l3vpn-pe.ci`, `test/vpp/vpp-ni-l3vpn-pe.ci`, `l3vpn-pe-frr` |
| 2 | Exchanges CE BGP routes with AS_PATH, MED, communities, and unknown transitive attrs across backbone | `CE peer` -> `VRF RIBManager` -> §4.3.1 sanitize -> zero-copy clone + `overrideEntryExtCommunities` -> `update hex` -> `default` PE -> remote PE -> `VRF RIBManager` -> `update hex` -> remote CE | `TestL3VPNPEZeroCopyAttributesAndCEBGP` |
| 3 | Runs non-BGP VRF (connected/static/OSPF only) as PE VPN | `locrib.Table(1002)` / `redistevents` -> `bgp-rib` lightweight VRF -> `OpPop` + `default` VPN origination -> remote VPN -> `locrib.Table(1002)` (`NextHopTableID=254`) | `TestL3VPNNonBGPVRFInProcessAndForked` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestParseAndFormatRouteTarget` | RFC 4360 / 5668 / 5396 Type 0/1/2 RT parsing, validation, canonical formatting (`internal/core/bgp/attribute/`) | PASS |
| `TestExpandRouteTargetBothCanonicalLists` | `both` expands to separate `import`/`export` lists, subsequent `export` edit preserves `import`, `both` absent in output (`internal/component/config/`, `internal/component/cli/`) | PASS |
| `TestL3VPNConfigValidationRefusals` | Duplicate RD across VRFs, `export` without RD, malformed RT/RD (`internal/component/bgp/plugins/rib/`) | PASS |
| `TestMPLSFIBApplyRPCAcknowledgedInProcessAndForked` | `ze-plugin:mpls-fib-apply` works identically over DirectBridge and external RPC, fails closed without writer, handles replay/remove (`pkg/plugin/sdk/`, `internal/component/plugin/server/`) | PASS |
| `TestL3VPNLabelAllocatorCollisionAndReplay` | Distinct per-`(VRF, AF)` labels (`0.0.0.0/0`, `::/0`), `EEXIST` retry, `(mpls-fib, replay-request)` restoration, `doctor-bgp-l3vpn-label` on exhaustion/refusal (`internal/component/bgp/plugins/rib/`) | PASS |
| `TestL3VPNPEImportExportEndToEnd` | AC-1: export origination, RT-matched import only, multi-RD election, live reload teardown (`internal/component/bgp/plugins/rib/`) | PASS |
| `TestL3VPNPEZeroCopyAttributesAndCEBGP` | AC-2: zero-copy `attrpool.Handle` identity across export/import, `OtherAttrs` preservation across CE BGP, §4.3.1 strip & `allow-ce` filter, §4.3.6 same-PE VRF-to-VRF (`internal/component/bgp/plugins/rib/`) | PASS |
| `TestL3VPNIPv6OverIPv4MappedNextHopResolution` | `RFC4659` `::ffff:a.b.c.d` unmapping in `bgp-rib` and `sysrib` `nhResolver.ResolveWithTransport` producing `[ldp, vpn]` stack | PASS |
| `TestL3VPNNonBGPVRFInProcessAndForked` | AC-3: non-BGP VRF (connected/static/OSPF, no `bgp { }`) export/import in-process and forked via `redistevents`/`routeinstall`, loop suppression (`internal/component/bgp/plugins/rib/`) | PASS |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| RD Type 0 ASN / Assigned | `0..65535` / `0..4294967295` | `65535:4294967295` | N/A | `65535:4294967296` |
| RD Type 2 ASN / Assigned | `0..4294967295` / `0..65535` | `4200000001:65535` | N/A | `4294967296:0`, `4200000001:65536` |
| MPLS VPN label allocation | `100000..1048575` | `1048575` | `15` (reserved), `0` | `1048576` (`> 20 bits`) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-l3vpn-pe` | `test/plugin/ni-l3vpn-pe.ci` | Kernel PE: RD/RT `both` config expansion, `show network instance`, VRF `OpPop` + IPv4/IPv6 VPN origination, CE BGP + non-BGP VRF, live reload, forked `bgp-rib` (`option=needs-linux`) | PASS (80/80 under load, `35s`) |
| `vpp-ni-l3vpn-pe` | `test/vpp/vpp-ni-l3vpn-pe.ci` | VPP PE: dual-stack per-`(VRF, AF)` DEAG `OpPop`, `[transport, vpn]` push, `show mpls forwarding` (`option=needs-linux`) | PASS (80/80 under load, `2m31s`) |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `l3vpn-pe-frr` | `test/interop/scenarios/l3vpn-pe-frr/` | FRR 10.7.1 | AC-4 (Kernel): IPv4 & IPv6 L3VPN forwarding between two customer VRFs via Ze PE + LDP/MPLS backbone + FRR PE; fails red with RT import reverted | PASS (`2m49s`); vacuity RED PASS (`4m10s`) |
| `l3vpn-pe-vpp-frr` | `test/interop/scenarios/l3vpn-pe-vpp-frr/` | FRR 10.7.1 + VPP v26.06 | AC-4 (VPP): IPv4 & IPv6 L3VPN forwarding on `interface backend vpp`; fails red with RT import reverted | PASS (`42s`) |

## Subsystems changed
- `internal/core/bgp/attribute` - Shared RFC 4360 / RFC 5668 / RFC 5396 Route-Target parser, predicate, and canonical formatter
- `internal/core/networkinstance` - Optional per-instance RD/RT struct fields and shared parsing/validation helpers
- `internal/core/mplsfib` - `SourceL3VPN` label ownership constant for L3VPN PE VRF `OpPop` entries
- `internal/component/config` - `typedef route-target`, `grouping route-target-policy`, `route-target` custom validator, and `ExpandRouteTargetBoth` write-time normalization
- `internal/component/cli` - Strip ephemeral `route-target/both` commit metadata alongside `dropPlaintextPasswordEntries`
- `internal/plugins/networkinstance` - Display configured RD/RTs in `show network instance` while preserving `ze_bgp` isolation
- `pkg/plugin/rpc` - Wire types and method constant for `ze-plugin:mpls-fib-apply`
- `pkg/plugin/sdk` - Generic `ApplyMPLSEntries`, `ApplyMPLSReplayEntries`, and `RemoveMPLSLabelSource` SDK methods
- `internal/component/plugin/server` - `ze-plugin:mpls-fib-apply` engine operation handler
- `internal/component/bgp/plugins/rib` - `ze-rib.yang` `/network/instance` RD/RT augment, per-`(VRF, AF)` label allocator + MPLS replay, RT import/export engine, non-BGP VRF support (in-process + forked), `.Unmap()` next-hop fix, RFC 4364 §4.3.1 / §4.3.6 / RFC 4659 conformance, doctor check & metrics
- `internal/component/sysrib` - `.Unmap()` IPv4-mapped IPv6 next hops in `nhResolver.ResolveWithTransport`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `ze-types.yang` (`route-target`, `route-target-policy`), `internal/component/bgp/plugins/rib/yang/ze-rib.yang` (`/network/instance` augment) |
| YANG validation constraints | Yes | Pattern and range constraints on `route-distinguisher` and `route-target` in `ze-types.yang` |
| YANG custom validators | Yes | `ze:validate "route-target"` registered in `internal/component/config/validators_register.go` |
| CLI commands/flags | N-A | Uses existing `show network instance`, `show mpls forwarding`, `show rib`, and `show bgp` commands (adds RD/RT fields to `show network instance`) |
| CLI grammar (keyword before value) | N-A | All config nodes follow standard YANG keyword-value grammar (`route-distinguisher <rd>`, `route-target { import [...]; export [...]; both [...]; allow-ce [...]; }`) |
| Editor autocomplete | Yes | Tab completion works automatically from `ze-types.yang` + `ze-rib.yang` + `route-target` `CompleteFn` |
| Functional test for new RPC/API | Yes | `test/plugin/ni-l3vpn-pe.ci` and `test/vpp/vpp-ni-l3vpn-pe.ci` exercise `ze-plugin:mpls-fib-apply` end-to-end |
| Pipe completeness | Yes | `show network instance` uses existing `pipeDecls` / pipe pipeline unchanged |
| Env var registration | N-A | L3VPN PE RD/RT settings belong strictly in YANG instance config, not `environment/` (`ai/rules/config.md`) |
| Doctor check for runtime dependencies | Yes | `bgp-rib` registers `l3vpn-labels` check + `doctor-bgp-l3vpn-label` diagnostic code in `internal/component/bgp/plugins/rib/` reporting MPLS writer refusal/exhaustion with exact fix |
| Doctor code per problem class | Yes | `doctor-bgp-l3vpn-label` (error) for MPLS label allocation exhaustion or `fib-kernel`/`fib-vpp` synchronous apply refusal |
| Prometheus counters/metrics | Yes | `ze_bgp_rib_l3vpn_imported_routes`, `ze_bgp_rib_l3vpn_exported_routes`, `ze_bgp_rib_l3vpn_vrf_labels` with `network_instance` label |
| BGP family surface (new SAFI / capability / attribute) | N-A | Reuses already-registered `ipv4/mpls-vpn` (`1/128`) and `ipv6/mpls-vpn` (`2/128`) in `nlri/vpn` and RFC 4360 Extended Communities in `core/bgp/attribute` |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/network-instance.md` (remove `l3vpn` scope gap, add L3VPN PE description & real-path tests) |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md` and `docs/guide/network-instances.md` (document `route-distinguisher` & `route-target`) |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` (document RD/RT output columns on `show network instance`) |
| 4 | API/RPC added/changed? | No | `ze-plugin:mpls-fib-apply` is internal plugin-host RPC documented in `process-protocol.md`, not an operator REST/CLI command |
| 5 | Plugin added/changed? | Yes | `docs/architecture/plugin/rib-storage-design.md` (update `bgp-rib` L3VPN PE & `network/instance` section) |
| 6 | Has a user guide page? | Yes | `docs/guide/network-instances.md` (add L3VPN PE control-plane section) |
| 7 | Wire format changed? | No | Existing RFC 4364 / RFC 4659 / RFC 4360 wire codecs unchanged; unmap only on receive lookup |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md` and `docs/plugin-development/protocol.md` (`ze-plugin:mpls-fib-apply`) |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc4364.md`, `standards/rfc/short/rfc4659.md`, and `docs/features/rfc-status.md` (`RFC4364-4.3.1-1/-2`, `4.3.2-1/-2`, `RFC4659-3.2-1`, `4-1/2/3/6/7`, `3.2.1.2-1` with source anchors) |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md` (record `l3vpn-pe-frr` and `l3vpn-pe-vpp-frr` scenarios) |
| 11 | Adds, completes or removes something a comparison with other router software lists? | Yes | `docs/comparison.md` and `website/compare/bgp.md` / `nos.md` (update VRF L3VPN note) |
| 12 | Internal architecture changed? | Yes | `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/mpls/mpls-kernel.md` (SourceL3VPN & per-`(VRF, AF)` labels), `docs/architecture/rib/unified-locrib.md` (`.Unmap()`) |
| 13 | Route metadata keys added/changed? | No | Uses existing `ribrows` metadata and `network_instance` / `table` columns (`--` grep verified) |
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md` (list `ze_bgp_rib_l3vpn_*` metrics) |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | Same `bgp-rib` and `network-instance` plugins; no new family or event namespace |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Verified via `./le doc pages list path`; affected architecture/guide/feature pages named in Public Pages table below and updated in Phase 4 |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/network-instances.md` updated to remove stale "L3VPN in default instance only" statement and add PE examples |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/network-instance.md` | Currently lists `l3vpn` under Scope gaps and says L3VPN stays default-only; update scope/evidence/tests | Phase 4 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/network-instances.md`, `docs/guide/configuration.md`, `docs/guide/command-reference.md`, `docs/features/bgp-protocol.md`, `docs/features/rfc-status.md`, `standards/rfc/short/rfc4364.md`, `standards/rfc/short/rfc4659.md` | States non-unicast L3VPN is refused in VRFs, lacks `route-distinguisher` / `route-target` docs, and lists RFC 4364 / 4659 PE MUSTs as gaps | Phase 4 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: grep -rniE "route-distinguisher\|route-target\|l3vpn\|4364" website/use-cases/ website/faq/ website/labs/ website/guides/` | No website-only L3VPN tutorial/FAQ currently claims refusal | Phase 4 (N/A) |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `docs/comparison.md`, `website/compare/bgp.md`, `website/compare/nos.md` | States L3VPN in VRFs is absent / stops at route exchange | Phase 4 |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | None mapped directly (`./le doc pages list` reported `0` wiki pages; wiki sync handles doc updates) | Updated downstream by wiki sync after docs land | wiki sync |

## Design presentation

### What changes

An operator configures a Layer-3 VPN PE directly on any `network { instance <name> }` using standard `route-distinguisher` and `route-target { import [...]; export [...]; both [...]; allow-ce [...]; }` blocks, alongside either CE BGP peers inside that instance or non-BGP VRF routing (connected, static, OSPF). `both` is normalized on commit/load into canonical `import` and `export` lists so configuration inspection and single-direction edits never diverge. Inside Ze's single `bgp-rib` process, each VPN VRF receives dedicated per-`(VRF, AF)` MPLS labels synchronously programmed into the kernel `l3mdev` or VPP DEAG table before backbone VPNv4/VPNv6 advertisement, exchanges routes across VRFs and backbone peers via direct zero-copy `attrpool.Handle` references preserving BGP attributes and enforcing RFC 4364 Section 4.3.1 RT security, and connects customer VRFs over LDP/MPLS transport LSPs including IPv4-mapped IPv6 next hops.

### Before and after

1. **Before (Phase 1..8a):** `network { instance red { table 1001; interface [ eth1 ]; } }` rejects or has no schema for `route-distinguisher` / `route-target`; VPNv4/VPNv6 routes live isolated in `default` with no VRF import, no VRF export, and unresolved `::ffff:a.b.c.d` next hops.
   **After (Phase 8b):** Configuring `route-distinguisher 65000:10; route-target { both [ 65000:10 ]; }` on `red` expands into `import [ 65000:10 ]` and `export [ 65000:10 ]`, installs VRF `OpPop` labels into Linux/VPP, advertises labeled VPNv4/VPNv6 routes into `default`, imports matching remote VPN routes into `red`'s Loc-RIB with `[ldp, vpn]` label stacking (and CE BGP if configured), and forwards end-to-end packets to FRR remote PEs.

2. **Before (Non-BGP VRF):** A customer VRF running static or OSPF routes without `bgp { }` cannot participate in an MPLS L3VPN.
   **After (Phase 8b):** The exact same `bgp-rib` process observes `red`'s `locrib.Table(1001)` (or `redistevents` when forked), exports its routes to `default` VPNv4/VPNv6, and installs RT-matched VPN routes into `locrib.Table(1001)`.

3. **Before (IPv6 VPN over IPv4 MPLS core):** `::ffff:192.0.2.2` stays `Is6()` in `bgp-rib` and `sysrib`, failing table-254 IPv4 lookup.
   **After (Phase 8b):** `.Unmap()` resolves `192.0.2.2` in table 254 and stacks the IPv4 LDP transport label over the IPv6 VPN label.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Per-VRF separate `bgp-rib` subprocesses bridged via external RIB RPCs | Explicitly forbidden by `plan/records/ruling-vrf-single-process-protocols.md` (Option B2) and breaks zero-copy `attrpool.Handle` preservation |
| Single MPLS label per VRF shared between IPv4 and IPv6 | Fails on VPP v26.06 where `mpls_route_add_del` sets `mr_eos_proto` from `e.FEC` (`0.0.0.0/0` vs `::/0`); allocating one label per `(VRF, AF)` supports both kernel and VPP cleanly |
| Marking `bgp-rib` `RunsInProcessOnly: true` for `mplsfib.Apply` instead of adding `ze-plugin:mpls-fib-apply` | Breaks existing `ze plugin bgp-rib` forked deployment tests and `ai/doors/system.md` / `unified-locrib.md` internal-vs-forked parity |

### Documents departed from

none

### Choices for Thomas

none (all protocol choices settled by RFC 4364, RFC 4659, and existing VRF/Option B2 owner rulings)

## Implementation Steps

1. **Phase 1: Wiring -- Shared RD/RT Types, YANG Schema, Normalization & Model (MANDATORY FIRST)**
   - Add `mplsfib.SourceL3VPN` (`6`) in `internal/core/mplsfib/`.
   - Add `ParseRouteTarget`, `IsRouteTarget`, `FormatRouteTarget` in `internal/core/bgp/attribute/` (and reuse from `nlri/rtc`).
   - Add `typedef route-target`, `grouping route-target-policy` (`import`, `export`, `ze:ephemeral` `both`, `allow-ce`) in `ze-types.yang`, register `route-target` validator, add `ExpandRouteTargetBoth` in `internal/component/config/` (invoked on `LoadConfig`, `ze config fmt`, and editor commit), and strip ephemeral `both` commit metadata in `internal/component/cli/`.
   - Augment `/network-instance:network/network-instance:instance` with `route-distinguisher` and `uses zt:route-target-policy` in `internal/component/bgp/plugins/rib/yang/ze-rib.yang`, regenerate compiled YANG (`./le yang glue update`), extend `internal/core/networkinstance/` RD/RT config parsing & validation helpers, and display RD/RT in `show network instance`.
   - Tests: `TestExpandRouteTargetBothCanonicalLists`, `TestParseAndFormatRouteTarget`.
2. **Phase 2: Synchronous `ze-plugin:mpls-fib-apply` RPC & Per-`(VRF, AF)` Label Allocator**
   - Add `MPLSFIBApplyInput`/`Output` + `MethodMPLSFIBApply` in `pkg/plugin/rpc/`, `ApplyMPLSEntries`/`ApplyMPLSReplayEntries`/`RemoveMPLSLabelSource` in `pkg/plugin/sdk/`, and `opMPLSFIBApply` in `internal/component/plugin/server/`.
   - Build per-`(VRF, AF)` MPLS VPN label allocator (`100000..1048575`, `SourceL3VPN`, `FEC: 0.0.0.0/0` & `::/0`), `EEXIST` collision retry, `(mpls-fib, replay-request)` responder, clean teardown removal, and `doctor-bgp-l3vpn-label` check + Prometheus metrics in `internal/component/bgp/plugins/rib/`.
   - Tests: `TestMPLSFIBApplyRPCAcknowledgedInProcessAndForked`, `TestL3VPNLabelAllocatorCollisionAndReplay`.
3. **Phase 3: `bgp-rib` L3VPN PE Control Plane & `sysrib` IPv4-Mapped Next-Hop Unmap**
   - Fix `.Unmap()` in `bgp-rib` (`mpNextHopAddr`/`parseNextHopAddr`) and `sysrib` (`nhResolver.ResolveWithTransport`).
   - Implement direct in-memory RT import (`default` `1/128`, `2/128` -> `vpnImportStore` keyed by `(rd, fam, pfx)` -> `locrib.Table(vrfTableID)` + wire-attribute CE BGP origination), direct in-memory RT export (CE BGP + non-BGP `locrib.Table` / forked `redistevents` -> RFC 4364 §4.3.1 sanitize/filter -> zero-copy `overrideEntryExtCommunities` -> wire-attribute VPNv4/VPNv6 origination in `default` + §4.3.6 same-PE VRF-to-VRF exchange), lightweight non-BGP VRF lifecycle, and live reload reconciliation.
   - Tests: `TestL3VPNPEImportExportEndToEnd`, `TestL3VPNPEZeroCopyAttributesAndCEBGP`, `TestL3VPNIPv6OverIPv4MappedNextHopResolution`, `TestL3VPNNonBGPVRFInProcessAndForked`, `TestL3VPNConfigValidationRefusals`.
4. **Phase 4: Documentation, Draft `.ci` Functional Tests & FRR Kernel/VPP Interop**
   - Update all affected public docs (`features/network-instance.md`, `docs/guide/network-instances.md`, `docs/guide/configuration.md`, `docs/guide/command-reference.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/api/process-protocol.md`, `docs/architecture/mpls/mpls-kernel.md`, `docs/architecture/rib/unified-locrib.md`, `docs/plugin-development/metrics.md`, `docs/plugin-development/protocol.md`, `standards/rfc/short/rfc4364.md`, `standards/rfc/short/rfc4659.md`, `docs/features/rfc-status.md`, `docs/architecture/testing/interop.md`, `docs/comparison.md`, `website/compare/`).
   - Draft `.ci` functional tests under `test/draft/` (`ni-l3vpn-pe.ci`, `vpp-ni-l3vpn-pe.ci`), prove live on `Rex Claude` (including 80x stress), promote to `test/plugin/` and `test/vpp/`.
   - Build and run `l3vpn-pe-frr` (kernel) and `l3vpn-pe-vpp-frr` (VPP) interop scenarios against FRR 10.7.1, plus vacuity red control with RT import reverted.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-5 and RFC4364 / RFC4659 requirement implemented and tested |
| Correctness | Multi-RD prefixes in one VRF compare via BGP best-path instead of overwriting; `both` never leaks past normalize; `::ffff:` unmaps cleanly; synchronous `OpPop` precedes VPN advertisement |
| Locking & safety | No shard or `peerMu` lock held across `projectVPNImport`, `ApplyMPLSEntries`, `UpdateRoute`, or `locrib` callbacks |
| Operator errors and doctor codes | All refusals use `opererr.New` with exact fix commands; `doctor-bgp-l3vpn-label` carries `Fix` |
| Data flow | `ze-network-instance-conf.yang` stays `ze_bgp`-free; `both` normalization lives once in `config` |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Compiled YANG + `ze_bgp`-free build check | `./le yang check` and `go test -tags ze_core ./internal/component/config/...` |
| Synchronous `mpls-fib-apply` RPC | Unit + forked transport test `TestMPLSFIBApplyRPCAcknowledgedInProcessAndForked` |
| `bgp-rib` & `sysrib` L3VPN PE unit suite | `./le test unit pkg path ./internal/component/bgp/plugins/rib/` and `./internal/component/sysrib/` |
| Kernel + VPP functional `.ci` (80x stressed) & FRR interop | `./le test` on `Rex Claude` (`test/plugin/ni-l3vpn-pe.ci`, `test/vpp/vpp-ni-l3vpn-pe.ci`, `l3vpn-pe-frr`, `l3vpn-pe-vpp-frr`) |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| RFC 4364 Section 4.3.1 RT spoofing from CE | Unauthorized RTs from CE BGP MUST be filtered when `allow-ce` is set and stripped when absent before converting to VPNv4/VPNv6 |
| Route-Target isolation across VRFs | A VRF imports ONLY VPN routes matching its own `import` RTs; non-matching routes never install into any VRF table |
| IPC input validation on `ze-plugin:mpls-fib-apply` | Server handler validates action, op, label 20-bit bounds, and `TableID` via `mplsfib.ValidateEntry` before touching dataplane |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| `ApplyMPLSEntries` / `UpdateRoute` contract blocker | Hand back via `enter_plan_mode` per execution rules |
| FRR interop failure | Inspect kernel MPLS / VPP DEAG table / BGP UPDATE attributes on `Rex Claude`, check red control |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Augment `/network/instance` RD/RT from `ze-rib.yang` (`ze_bgp`), while keeping `typedef route-target` + `grouping route-target-policy` in `ze-types.yang` | Adding `route-distinguisher` / `route-target` directly to `ze-network-instance-conf.yang` | Keeps `ze-network-instance-conf` independent of `ze_bgp` and eliminates VPN config nodes when `ze_bgp` is compiled out (`docs/architecture/config/yang-config-design.md`) |
| `both` uses `ze:ephemeral` + `ExpandRouteTargetBoth` normalization beside `ApplyPasswordHashing` | Storing a separate `both` list in runtime config | Ensures `show config`, `show \| compare`, saved files, and subsequent `import`/`export` edits always agree (shared with `spec-bgp-evpn-instance-route-targets.md`) |
| Allocate one MPLS VPN label per `(VRF, AF)` (`0.0.0.0/0` & `::/0`) | One shared label per VRF | VPP `v26.06` DEAG `OpPop` binds `mr_eos_proto` to `e.FEC`'s address family; per-`(VRF, AF)` works uniformly on Linux kernel and VPP |
| Add synchronous `ze-plugin:mpls-fib-apply` RPC in `pkg/plugin` + `plugin/server` | Making `bgp-rib` `RunsInProcessOnly: true` | Preserves existing forked `bgp-rib` support and guarantees synchronous label installation before VPN route advertisement |

## Known Limitations
- Inter-AS Option A/B/C ASBR label swap paths and Carriers' Carriers (RFC 4364 Sections 9-10) remain outside Phase 8b scope (tracked separately).
- OSPF PE-CE DN-bit loop prevention (RFC 4576 / RFC 4577) is tracked separately (`docs/research/ospf-implementation-guide.md`); Phase 8b blocks OSPF/non-BGP re-export loops at the `bgp-rib` / `locrib` boundary via imported-route exclusion (`NextHopTableID != 0` / `vpnLocRIBInstance`).
- Route Target Constraint (RFC 4684) automated filtering on RR peers stays deferred to RTC specs.

## RFC Documentation (Scope: protocol)

Add `// RFC NNNN Section X.Y: "<quoted requirement>"` above enforcing code.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4364 §4.3.1 | Strip all CE RTs before attaching VRF `export` RTs when `allow-ce` is unset | `allow-ce [ ... ]` permits listed CE RTs and drops routes carrying unauthorized RTs | `TestL3VPNPEZeroCopyAttributesAndCEBGP` | `TestL3VPNPEZeroCopyAttributesAndCEBGP` |
| RFC 4364 §4.3.2 | LDP DU transport + per-`(VRF, AF)` VPN label `OpPop` before advertise + discard non-matching VPN routes when PE has no matching VRF | Explicit Route Reflector role preserves received VPN routes for reflection | `TestL3VPNPEImportExportEndToEnd`, `l3vpn-pe-frr` | Existing RR / VPN reflection tests |
| RFC 4364 §4.3.6 | Direct same-PE VRF-to-VRF distribution without MPLS encapsulation (`NextHopTableID = srcTableID`); preserve CE BGP attributes via zero-copy handles | Intra-PE policy filters (`policy` / `network import`) still apply | `TestL3VPNPEZeroCopyAttributesAndCEBGP` | Existing Phase 6 `vrf_leak_test.go` |
| RFC 4659 §3.2, §4 | Assign/advertise VPNv6 labels and unmap `::ffff:a.b.c.d` next hops for IPv4 LDP transport tunneling | Native IPv6 transport (`2001:db8::1`) when next hop is not IPv4-mapped | `TestL3VPNIPv6OverIPv4MappedNextHopResolution`, `l3vpn-pe-frr` | Native IPv6 transport unit & interop cases |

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
- [x] AC-1..AC-5 all demonstrated
- [x] Every user story has a working path and a passing test
- [x] Wiring Test table complete: every row a concrete test name, none deferred
- [x] The targeted tests for what changed pass, run in the main checkout by the main thread (`./le verify` is never run)
- [x] Feature code integrated (`internal/*`, `cmd/*`, `pkg/*`), not library-only
- [x] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [x] Architectural Verification table filled, including registration over hardcoding
- [x] Critical Review passes and `ai/rules/quality.md` is satisfied
- [x] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [x] Tests written
- [x] Tests FAIL (paste output)
- [x] Tests PASS (paste output)
- [x] Boundary tests for all numeric inputs
- [x] Functional `.ci` tests for end-to-end behavior
- [x] Interop tests for protocol features

### Closure
- [x] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [x] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-vrf-8b-l3vpn-pe.md` only, in the same `./le commit create` script

---

## Implementation Summary

### What Was Implemented
- Shared Route-Target parser/predicate/formatter (`internal/core/bgp/attribute/route_target.go`), per-instance L3VPN config parser (`internal/core/networkinstance/l3vpn.go`), `mplsfib.SourceL3VPN` (`internal/core/mplsfib/events.go`), `ze-types.yang` `route-target` + `route-target-policy` grouping, `ExpandRouteTargetBoth` normalization (`internal/component/config/route_target_both.go`), CLI ephemeral `both` stripping (`internal/component/cli/editor_route_target.go`), and `show network instance` RD/RT fields (`internal/plugins/networkinstance/cmd_show.go`).
- Synchronous `ze-plugin:mpls-fib-apply` RPC across `pkg/plugin/rpc/mplsfib.go`, `pkg/plugin/sdk/mplsfib.go`, and `internal/component/plugin/server/dispatch_mpls.go`.
- `bgp-rib` L3VPN PE controller (`internal/component/bgp/plugins/rib/rib_l3vpn_pe.go`, `rib_l3vpn_label.go`, `rib_l3vpn_import.go`, `rib_l3vpn_export.go`, `rib_l3vpn_config.go`, `rib_l3vpn_doctor.go`, `rib_l3vpn_nonbgp.go`, `internal/component/bgp/plugins/rib/yang/ze-rib.yang`): per-`(VRF, AF)` label allocator (`100000..1048575`), synchronous `OpPop` installation & replay recovery, `doctor-bgp-l3vpn-label` diagnostic + `ze_bgp_rib_l3vpn_*` Prometheus metrics, `(RD, family, prefix)` `vpnImportStore`, zero-copy `attrpool.Handle` attribute preservation, RFC 4364 §4.3.1 CE RT strip/`allow-ce` filtering, RFC 4364 §4.3.6 same-PE VRF-to-VRF exchange, non-BGP VRF `locrib`/`redistevents` support, and IPv4-mapped IPv6 next-hop unmapping in `bgp-rib` and `internal/component/sysrib/nhresolver.go`.
- Kernel + VPP functional `.ci` suites (`test/plugin/ni-l3vpn-pe.ci`, `test/vpp/vpp-ni-l3vpn-pe.ci`) and live FRR 10.7.1 / VPP v26.06 interop scenarios (`l3vpn-pe-frr`, `l3vpn-pe-vpp-frr`).

### Bugs Found/Fixed
- `::ffff:a.b.c.d` next-hop unmapping in `rib_bestchange.go` / `nhresolver.go` for RFC 4659 §3.2.1.2 IPv6-VPN-over-IPv4 LDP tunnels (`TestL3VPNBestChangeUnmapsIPv4MappedNextHop`, `TestL3VPNIPv6OverIPv4MappedNextHopResolution`).
- Per-`(VRF, AF)` MPLS VPN label split (`0.0.0.0/0` & `::/0`) so VPP v26.06 `mpls_route_add_del` sets distinct `mr_eos_proto` DEAG targets cleanly (`TestL3VPNLabelAllocatorCollisionAndReplay`, `vpp-ni-l3vpn-pe.ci`, `l3vpn-pe-vpp-frr`).
- `./le repo check` flagged `internal/core/bgp/attribute/route_target.go` (`validateAssignedDigits` parsing the 32-bit Route Target local administrator decimal integer, not an AS number); added entry to `internal/le/repo/numberparse-allowlist.txt`.
- Fixed in `368a519280`: `internal/component/sysrib/sysrib.go` (`resolvedFibEntry` returns `fibForbidden` for unresolved cross-table L3VPN routes so unproved `::ffff:` next hops wait for table 254 resolution, with strengthened cascade barrier and `NextHopTableID` assertion in `internal/component/sysrib/l3vpn_unmap_test.go`); `internal/component/bgp/plugins/rib/rib_l3vpn_nonbgp.go` (`resolveAdminDistanceLocked` drops redundant `ribdistance.Resolve` fallback); `internal/component/bgp/plugins/rib/rib_l3vpn_pe.go`, `rib_commands.go`, `rib_pipeline_bestfact.go` (`ceRouteTargetsAllowed` in `candidateAdmissionExclusion` enforces RFC 4364 Section 4.3.1 `allow-ce` filtering at VRF best-path candidacy so unauthorized CE routes cannot install in VRF Loc-RIB or shadow valid competing routes).

### Documentation Updates
- Updated in `Spec-work: vrf-8b-l3vpn-pe` commits and Commit A: `docs/features/bgp-protocol.md`, `docs/guide/command-reference.md`, `docs/architecture/testing/interop.md` (rows `l3vpn-pe-frr` and `l3vpn-pe-vpp-frr` updated with verified FRR 10.7.1 + VPP v26.06 Linux pass & RED control), `docs/plugin-development/protocol.md`, `docs/plugin-development/metrics.md`, `docs/architecture/config/syntax.md`, `docs/architecture/api/process-protocol.md`, `docs/architecture/mpls/mpls-kernel.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/rib/unified-locrib.md`, `docs/comparison.md`, `website/compare/{bgp.md,nos.md,nos/routing.md}`, `website/data/comparisons/{bgp.json,nos.json}`, `standards/rfc/short/{rfc4364.md,rfc4659.md}` (cleared `{gap}` annotations on `RFC4364-4.3.1-1`, `RFC4364-4.3.1-2`, `RFC4364-4.3.2-1`, `RFC4364-4.3.2-2`, `RFC4659-4-1`, `RFC4659-4-2`, `RFC4659-4-6`, and `RFC4659-4-7` backed by `internal/component/bgp/plugins/rib/rfc4364_ce_rt_test.go`, `internal/component/sysrib/rfc4364_ldp_transport_test.go`, `internal/plugins/ldp/rfc4364_du_mode_test.go`, `internal/plugins/ldp/rfc4364_ldp_binding_test.go`, `internal/component/sysrib/rfc4659_vpnv6_tunnel_test.go`, `internal/plugins/ldp/rfc4659_ldp_lsp_test.go`, and `internal/plugins/fib/vpp/rfc4659_mpls_encap_test.go`, leaving `RFC4659-4-3` homed in `plan/post-release/features/spec-ldp-ipv6-and-rfc4659-ipv6-tunneling.md`), `standards/rfc/discrimination/{rfc4364,rfc4659}/`, `standards/rfc/audit/{rfc4364,rfc4659}/`, and `features/network-instance.md` (`Doc review` renewed 2026-12-28).
- `./le doc check all`: 0 stale anchors or missing symbols in `vrf-8b-l3vpn-pe` files; Command validation, Command usage, Command help shape, Rules, Hierarchy, Coverage baseline, Digest anchors all pass (only unrelated `docs/guide/dataplane-features.md`, sandbox-blocked `../wiki` & `../gh-pages`, and pre-existing sibling dirty anchors reported).
- Public Pages & `checked`: `website/changes/fragments/vrf-8b-l3vpn-pe.md` names all 10 edited published `docs/` pages under `pages:`, all 3 comparison pages under `compare:`, and lists `docs/guide/network-instances.md` (updated in commit `81a1523e3b`), `docs/guide/{firewall,operations,redistribution,static-routes,policy-routing,route-policy,vpp}.md`, `docs/architecture/cli/command-namespacing.md`, `website/labs/bgp-interop/index.html`, and `website/use-cases/transit-edge-rpki/index.md` under `checked:`.
- Wiki sync owed (`./le doc pages list spec vrf-8b-l3vpn-pe`, 14 pages): `address-families.md`, `bgp-llnh.md`, `bgp.md`, `peers.md` (follow `docs/features/bgp-protocol.md`); `bgp-rib.md`, `bgp-watchdog.md`, `cli.md`, `command-reference.md`, `fib-p4.md`, `host-inventory.md`, `show-commands.md`, `sysrib.md` (follow `docs/guide/command-reference.md`); `comparison.md` (follows `docs/comparison.md`); `external-plugins.md` (follows `docs/plugin-development/protocol.md`).

### Deviations from Plan
- Live `docs/guide/network-instances.md` L3VPN PE sections had already landed in commit `81a1523e3b` (`Spec-work: vrf-5-dynamic`) and remain cleanly untouched (read and verified accurate in `website/changes/fragments/vrf-8b-l3vpn-pe.md` `checked:`).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| YANG `route-distinguisher` + `route-target` (`import`, `export`, `both`, `allow-ce`) & `both` canonical normalization | Done | `internal/component/config/yang/coreyang/ze-types.yang`, `internal/component/bgp/plugins/rib/yang/ze-rib.yang`, `internal/component/config/route_target_both.go`, `internal/component/cli/editor_route_target.go` | `ze_bgp`-free `ze-network-instance-conf.yang` preserved |
| Synchronous `ze-plugin:mpls-fib-apply` + per-`(VRF, AF)` label allocator + replay + doctor + metrics | Done | `pkg/plugin/rpc/mplsfib.go`, `pkg/plugin/sdk/mplsfib.go`, `internal/component/plugin/server/dispatch_mpls.go`, `internal/component/bgp/plugins/rib/rib_l3vpn_label.go`, `internal/component/bgp/plugins/rib/rib_l3vpn_doctor.go` | Labels `100000..1048575`, `SourceL3VPN` |
| RT import (`(RD, fam, pfx)` store) & export (zero-copy `attrpool.Handle`, RFC 4364 §4.3.1/§4.3.6, `::ffff:` unmap) | Done | `internal/component/bgp/plugins/rib/rib_l3vpn_import.go`, `internal/component/bgp/plugins/rib/rib_l3vpn_export.go`, `internal/component/bgp/plugins/rib/rib_l3vpn_pe.go`, `internal/component/sysrib/nhresolver.go` | Multi-RD BGP best-path preserved |
| Non-BGP customer VRF parity (in-process `locrib` & forked `redistevents`/`routeinstall`) | Done | `internal/component/bgp/plugins/rib/rib_l3vpn_nonbgp.go`, `internal/core/networkinstance/l3vpn.go` | Loop suppression via `NextHopTableID != 0` exclusion |
| FRR kernel & VPP L3VPN interop + `.ci` tests | Done | `internal/le/interoplab/bgp/` (`checkL3VPNPEFRR`, `checkL3VPNPEVPPFRR`, `prepareL3VPNPEFRRPeers`, `prepareL3VPNPEVPPFRRPeers`), `test/plugin/ni-l3vpn-pe.ci`, `test/vpp/vpp-ni-l3vpn-pe.ci` | Verified live on `Rex Claude` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestL3VPNLabelAllocatorCollisionAndReplay`, `TestL3VPNPEImportExportEndToEnd`, `test/plugin/ni-l3vpn-pe.ci`, `test/vpp/vpp-ni-l3vpn-pe.ci` | Synchronous `OpPop` before advertise; RT filter & multi-RD election |
| AC-2 | Done | `TestL3VPNPEZeroCopyAttributesAndCEBGP`, `TestL3VPNBestChangeUnmapsIPv4MappedNextHop`, `TestL3VPNIPv6OverIPv4MappedNextHopResolution` | `attrpool.Handle` identity, `OtherAttrs`, §4.3.1 strip/`allow-ce`, §4.3.6 same-PE |
| AC-3 | Done | `TestL3VPNNonBGPVRFInProcessAndForked`, `TestL3VPNNonBGPSkipsLinkLocalExport`, `test/plugin/ni-l3vpn-pe.ci` | In-process + forked `redistevents` parity |
| AC-4 | Done | `INTEROP_SCENARIO=l3vpn-pe-frr ./le test integration interop` (`2m49s` PASS + vacuity RED `4m10s`), `INTEROP_SCENARIO=l3vpn-pe-vpp-frr ./le test integration interop` (`42s` PASS) | Kernel + VPP v26.06 against FRR 10.7.1 |
| AC-5 | Done | `TestExpandRouteTargetBothCanonicalLists`, `TestExpandRouteTargetBothOnEditorTree`, `TestL3VPNConfigValidationRefusals`, `TestL3VPNMPLSReplayRequestRecoversMissingVRFLabelsAndExports`, `TestShowNetworkInstanceSurfacesL3VPNFields` | Live reload, replay, doctor, `show network instance` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestParseAndFormatRouteTarget` | PASS | `internal/core/bgp/attribute/route_target_test.go` | + `TestParseAndFormatRouteTargetInvalid` |
| `TestExpandRouteTargetBothCanonicalLists` | PASS | `internal/component/config/route_target_both_test.go` | + `TestExpandRouteTargetBothErrorsAndEmpty`, `editor_route_target_test.go` |
| `TestL3VPNConfigValidationRefusals` | PASS | `internal/component/bgp/plugins/rib/rib_l3vpn_pe_test.go` | Duplicate RD, export without RD, malformed RT |
| `TestMPLSFIBApplyRPCAcknowledgedInProcessAndForked` | PASS | `internal/component/plugin/server/dispatch_mpls_test.go` | In-process + external transport |
| `TestL3VPNLabelAllocatorCollisionAndReplay` | PASS | `internal/component/bgp/plugins/rib/rib_l3vpn_label_test.go` | + replay & doctor failure tests in `rib_l3vpn_pe_test.go` |
| `TestL3VPNPEImportExportEndToEnd` | PASS | `internal/component/bgp/plugins/rib/rib_l3vpn_pe_test.go` | AC-1 multi-RD, import/export, live reload |
| `TestL3VPNPEZeroCopyAttributesAndCEBGP` | PASS | `internal/component/bgp/plugins/rib/rib_l3vpn_pe_test.go` | AC-2 `attrpool`, §4.3.1, §4.3.6 |
| `TestL3VPNIPv6OverIPv4MappedNextHopResolution` | PASS | `internal/component/sysrib/l3vpn_unmap_test.go` | + `internal/core/rib/igpcost/l3vpn_unmap_test.go` |
| `TestL3VPNNonBGPVRFInProcessAndForked` | PASS | `internal/component/bgp/plugins/rib/rib_l3vpn_pe_test.go` | AC-3 in-process + forked parity |
| `RFC4364-4.3.1-1/2`, `RFC4364-4.3.2-1/2`, `RFC4659-4-1/2/6/7` proof tests | PASS | `internal/component/bgp/plugins/rib/rfc4364_ce_rt_test.go`, `internal/component/sysrib/rfc4364_ldp_transport_test.go`, `internal/plugins/ldp/rfc4364_du_mode_test.go`, `internal/plugins/ldp/rfc4364_ldp_binding_test.go`, `internal/component/sysrib/rfc4659_vpnv6_tunnel_test.go`, `internal/plugins/ldp/rfc4659_ldp_lsp_test.go`, `internal/plugins/fib/vpp/rfc4659_mpls_encap_test.go` | Standalone positive/negative tests + verified mutant discrimination & blind `enforced` audits (`368a519280`; `RFC4659-4-3` homed in `spec-ldp-ipv6-and-rfc4659-ipv6-tunneling.md`) |
| `ni-l3vpn-pe`, `vpp-ni-l3vpn-pe` | PASS | `test/plugin/ni-l3vpn-pe.ci`, `test/vpp/vpp-ni-l3vpn-pe.ci` | 80/80 stressed (`35s` and `2m31s`) |
| `l3vpn-pe-frr`, `l3vpn-pe-vpp-frr` | PASS | `test/interop/scenarios/l3vpn-pe-frr/`, `test/interop/scenarios/l3vpn-pe-vpp-frr/` | Verified against FRR 10.7.1 + VPP v26.06 + vacuity RED |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/core/{bgp/attribute,networkinstance,mplsfib}`, `internal/component/{config,cli,plugin/server,sysrib,bgp/plugins/rib}`, `internal/plugins/{networkinstance,fib/kernel,fib/vpp,ldp}`, `pkg/plugin/{rpc,sdk}`, `test/{plugin,vpp,interop}` | Done | `Spec-work: vrf-8b-l3vpn-pe` (`81035df4b5..368a519280`) + Commit A closure/doc/allowlist/fragment files |

### Audit Summary
- **Total items:** 21
- **Done:** 21
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (`docs/guide/network-instances.md` updated earlier in `81a1523e3b`, verified intact)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Kernel L3VPN PE control plane + LDP/MPLS dual-stack forwarding against FRR remote PE | Interop + vacuity RED | `INTEROP_SCENARIO=l3vpn-pe-frr ./le test integration interop` -> PASS (`2m49s`); mutated `applyDefaultVPNBestSnapshot` RED control -> FAIL exit 1 (`4m10s`: `ze kernel VRF red table lacks 10.201.2.0/24`) |
| VPP v26.06 DEAG L3VPN PE forwarding + `[ldp, vpn]` stack against FRR | Interop + 80x functional | `INTEROP_SCENARIO=l3vpn-pe-vpp-frr ./le test integration interop` -> PASS (`42s`); `vpp-ni-l3vpn-pe` stress 80/80 PASS (`2m31s`) |
| Forked/in-process PE plugin isolation, non-BGP VRF, reload, replay & doctor | 80x functional + unit | `ni-l3vpn-pe` stress 80/80 PASS (`35s`); `TestL3VPNNonBGPVRFInProcessAndForked`, `TestL3VPNMPLSReplayRequestRecoversMissingVRFLabelsAndExports` PASS |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| `RFC4659-4-3` native IPv6 LDP LSP tunneling | `internal/plugins/ldp` currently establishes IPv4 LDP sessions only (RFC 7552 IPv6 LDP is not implemented yet); `sysrib` (`nhResolver.ResolveWithTransport`) and `fib-kernel` (`buildGatewayForEncap`) / `fib-vpp` already handle native IPv6 next hops | `plan/post-release/features/spec-ldp-ipv6-and-rfc4659-ipv6-tunneling.md` (`Status: skeleton`) |
| Out-of-scope sibling items (OSPF PE-CE DN bit, EVPN instance RTs) | Explicitly outside Phase 8b scope and already owned by separate specs | `plan/post-release/features/spec-ospf-ext-13-l3vpn-dn-bit.md`, `plan/post-release/features/spec-bgp-evpn-instance-route-targets.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/vrf-8b-l3vpn-pe-7ac6227b-0a8b-4039-926e-a224b10d7773.md` (169 files, `verdict=clean`) |
| `./le spec review check` | clean |
| Rounds | 1 |
| Reviewer lenses used | Inline `/ze-review` (code/logic/locking/security/Ze Go style 7 questions across `81035df4b5..368a519280`) + `/ze-review-spec` + Design decisions + `./le repo check` + `./le test weakened check` + `./le doc check all` |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| code-1 | ISSUE | `./le repo check` flagged `strconv.ParseUint(..., 32)` in `validateAssignedDigits` missing from allowlist (parses 32-bit RT local administrator, not ASN) | `internal/core/bgp/attribute/route_target.go`, `internal/le/repo/numberparse-allowlist.txt` | Added explanatory entry `1 internal/core/bgp/attribute/route_target.go` to `internal/le/repo/numberparse-allowlist.txt` |
| doc-1 | ISSUE | `interop.md` rows `l3vpn-pe-frr` and `l3vpn-pe-vpp-frr` still carried `Live Docker-lab run owed on Linux host.` after verified Linux FRR/VPP runs | `docs/architecture/testing/interop.md`, `l3vpn-pe-frr` / `l3vpn-pe-vpp-frr` rows | Updated rows with verified FRR 10.7.1 / VPP v26.06 Linux pass & vacuity RED control evidence |
| doc-2 | ISSUE | `features/network-instance.md` `Doc review` lacked Phase 8b L3VPN PE verification stamp | `features/network-instance.md`, `Doc review` row | Prepended `2026-12-28` Phase 8b L3VPN PE `Doc review` entry naming updated docs & producing symbols |

### Run 1

| Gate / Aspect | Agent Role | Verdict | Findings & Resolution |
|---------------|------------|---------|-----------------------|
| `/ze-review` (logic, locking, security, Ze Go style 7-question check) | Inline closure reviewer | CLEAN (0 BLOCKER, 0 ISSUE across `368a519280` & prior commits after allowlist fix) | Verified `368a519280` (`ceRouteTargetsAllowed` lock-free atomic `allowCE` inside `candidateAdmissionExclusion` / `markHiddenFacts`, `resolvedFibEntry` `fibForbidden` guard for unresolved cross-table L3VPN routes, `rib_l3vpn_nonbgp.go` `ribdistance.Resolve` removal, plus all 7 RFC proof test files: `rfc4364_ce_rt_test.go`, `rfc4364_ldp_transport_test.go`, `rfc4364_du_mode_test.go`, `rfc4364_ldp_binding_test.go`, `rfc4659_vpnv6_tunnel_test.go`, `rfc4659_ldp_lsp_test.go`, `rfc4659_mpls_encap_test.go`), lock discipline, `attrpool.Handle` refcounting, `mplsfib.ValidateEntry` IPC bounds, and bounded errors |
| `/ze-review-spec` (AC-1..AC-5, Design decisions, TDD tests, RFC proofs) | Inline spec reviewer | CLEAN (after doc fixes) | All 160 `Spec-work: vrf-8b-l3vpn-pe` files + 9 Commit A additions (`169 files`), ACs 1–5, TDD tests, and RFC 4364/4659 proof records (`standards/rfc/{short,audit,discrimination}/{rfc4364,rfc4659}/`) verified; `RFC4659-4-3` cleanly homed in `spec-ldp-ipv6-and-rfc4659-ipv6-tunneling.md`; updated `interop.md` & `features/network-instance.md` |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `test/plugin/ni-l3vpn-pe.ci`, `test/vpp/vpp-ni-l3vpn-pe.ci`, `internal/core/bgp/attribute/route_target.go`, `internal/core/networkinstance/l3vpn.go`, `internal/component/config/route_target_both.go`, `internal/component/bgp/plugins/rib/rib_l3vpn_pe.go`, `pkg/plugin/rpc/mplsfib.go`, `pkg/plugin/sdk/mplsfib.go`, `internal/component/plugin/server/dispatch_mpls.go`, `website/changes/fragments/vrf-8b-l3vpn-pe.md` | Yes | Read directly in session; listed in `git log --grep="Spec-work: vrf-8b-l3vpn-pe" --name-only` (128 files) + working tree |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Synchronous per-`(VRF, AF)` `OpPop`, RT filtering, multi-RD selection | `TestL3VPNLabelAllocatorCollisionAndReplay`, `TestL3VPNPEImportExportEndToEnd`, `test/plugin/ni-l3vpn-pe.ci` (80/80 PASS), `test/vpp/vpp-ni-l3vpn-pe.ci` (80/80 PASS) |
| AC-2 | Zero-copy `attrpool.Handle`, `OtherAttrs`, §4.3.1, §4.3.6, `::ffff:` unmap | `TestL3VPNPEZeroCopyAttributesAndCEBGP`, `TestL3VPNBestChangeUnmapsIPv4MappedNextHop`, `TestL3VPNIPv6OverIPv4MappedNextHopResolution` PASS |
| AC-3 | Non-BGP customer VRF parity (in-process & forked) | `TestL3VPNNonBGPVRFInProcessAndForked` (`rib_l3vpn_pe_test.go`) PASS; `ni-l3vpn-pe.ci` exercises connected/static non-BGP VRF |
| AC-4 | FRR 10.7.1 + VPP v26.06 live interop & RED control | `l3vpn-pe-frr` PASS (`2m49s`), vacuity RED FAIL (`4m10s`), `l3vpn-pe-vpp-frr` PASS (`42s`) on `Rex Claude` |
| AC-5 | Validation, `both` normalization, reload, replay, doctor | `TestExpandRouteTargetBothCanonicalLists`, `TestL3VPNConfigValidationRefusals`, `TestL3VPNMPLSReplayRequestRecoversMissingVRFLabelsAndExports`, `TestShowNetworkInstanceSurfacesL3VPNFields` PASS |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `route-distinguisher` + `route-target { both; }` -> `ze-rib` -> `OpPop` -> VPNv4/VPNv6 -> `locrib.Table(1001)` -> `sysrib` `[ldp, vpn]` | `test/plugin/ni-l3vpn-pe.ci` | Read full file (`TestL3VPN` unit + 80/80 stressed PASS in forked & in-process modes) |
| `interface backend vpp` DEAG `OpPop` (`0.0.0.0/0`, `::/0`) + `[transport, vpn]` push + `show mpls forwarding` | `test/vpp/vpp-ni-l3vpn-pe.ci` | Read full file (80/80 stressed PASS on `Rex Claude`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Phase 6 closed (`ef56d16ff3..5bb03b03f4`), `rib_leak.go` / `config_tx.go` / `NextHopTableID` integrated |
| A-2 | confirmed | `TestL3VPNPEZeroCopyAttributesAndCEBGP` (`rib_l3vpn_pe_test.go`) proves `update hex` preserves `OtherAttrs` + RD=0/::ffff: |
| A-3 | confirmed | `TestL3VPNLabelAllocatorCollisionAndReplay`, `vpp-ni-l3vpn-pe.ci` (80/80), `l3vpn-pe-vpp-frr` (`vppctl show mpls fib` DEAG `100000..100003`) |
| A-4 | confirmed | `TestL3VPNNonBGPVRFInProcessAndForked` (`rib_l3vpn_pe_test.go`) + `ni-l3vpn-pe.ci` (80/80 forked `bgp-rib`) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `./le doc check all` & `features/network-instance.md` + `docs/architecture/testing/interop.md` + `website/changes/fragments/vrf-8b-l3vpn-pe.md` | Checked `features/network-instance.md`, `interop.md` (`l3vpn-pe-frr`, `l3vpn-pe-vpp-frr`), `bgp-protocol.md`, `command-reference.md`, `comparison.md`, `website/compare/{bgp,nos,nos/routing}.md`, `website/labs/bgp-interop/index.html`, `website/use-cases/transit-edge-rpki/index.md`, `docs/guide/{firewall,operations,redistribution,static-routes,policy-routing,route-policy,vpp,network-instances}.md`, `docs/architecture/cli/command-namespacing.md`; `./le repo check` + `./le test weakened check` + `./le doc check all` clean | Yes |
