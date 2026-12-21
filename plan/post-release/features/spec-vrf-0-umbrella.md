# Spec: vrf-0 -- Network instances (`network { instance }`) as VRF architecture (Umbrella)

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Full VRF isolation is not yet offered; the August correction refuses the formerly silent schema-only leaf, so that old defect is not deferred again. |
| Depends | - |
| Phase | - |
| Updated | 2026-12-21 |

## Post-Compaction Recovery

**Re-read these after context compaction:**
1. This spec file (you're reading it now)
2. `.claude/rules/planning.md` -- workflow rules
3. `internal/component/iface/register.go` -- shared interface component registration
4. `internal/component/sysrib/route_view_output.go` -- current main-table-only publication gate (`routeViewValidateOutputEntry`)
5. `internal/plugins/fib/kernel/fibkernel.go` and `internal/plugins/fib/vpp/routesource.go` -- single shared FIB writers
6. `internal/component/vpp/startupconf.go` -- VPP startup plugin list (`linux_nl_plugin.so`)
7. `internal/core/iprule/iprule.go` -- reserved table ranges (`VRFTables` `1000..1999`)
8. Child specs listed in the unified Phase 1..9 table below

## Task

Make `network { instance <name> { ... } }` Ze's first-class VRF abstraction across both the Linux kernel dataplane and the VPP dataplane (both post-release per `ai/META-DECISIONS.md`). Every shared dataplane and system component runs as **one network-instance-aware instance** with state keyed by table ID / instance name; only routing protocols (`bgp`, and `ospf` / `isis` where configured inside an instance) instantiate separately per network-instance (owner choice, 2026-12-21).

This umbrella supersedes the earlier full-copy-per-VRF ("hub-of-hubs") model, which conflicted with Ze's single-owner runtime across `fib-kernel`, `iface`, `firewall`, and `sysrib`:

- `fib-kernel` sweeping a second instance would delete the default instance's routes.
- Loading a second `iface` backend would close the default backend.
- `firewall` uses one shared owner name and would replace the default instance's rules.
- `sysrib` has no VRF key in its route table and refuses a second system RIB.

Existing top-level config (`interface`, `bgp`, `ospf`, `static`, services without `network-instance`) belongs to the implicit `default` instance (internal table ID `0`; Linux `RT_TABLE_MAIN` `254` with no l3mdev device; VPP built-in IPv4/IPv6 table `0`). Named instances are declared explicitly under `network { instance <name> { ... } }`, keeping Ze's Exa LNS Surfprotect use case clean with an explicit return path between `surfprotect` and `default`.

### Design Decisions (agreed with owner)

| Decision | Detail |
|----------|--------|
| Shared components, per-instance protocols (owner choice, 2026-12-21) | One network-instance-aware copy of every shared component (`iface`, `sysrib`, `fib-kernel`, `fib-vpp`, `firewall`, `static`, `sysctl`) with state keyed by `(tableID, ...)` or instance name. Separate instances per network-instance only for routing protocols (`bgp`, and `ospf` / `isis` when configured inside an instance). No full-stack hub-of-hubs spawning copies of `iface`, `fib-kernel`, `firewall`, `sysrib`, `ssh`, or `ntp` |
| Canonical config syntax (owner choice, 2026-12-21) | `network { instance <name> { table <id>; interface [ eth0.100 ... ]; bgp { ... }; ospf { ... }; isis { ... }; static { ... }; import { ... }; route-distinguisher ...; route-target { ... }; } }`. Interfaces stay VRF-free under top-level `interface { ... }` (Nokia SR Linux / Junos style: interface is L2/unit config, `network { instance }` owns L3 separation); the stub `leaf vrf` in `ze-iface-conf.yang` is deleted once `network { instance }` lands. Commit refuses any interface unit listed in more than one `network { instance }`. Unlisted units and top-level routing config belong to the implicit `default` instance |
| Manual table IDs in `1000..1999` (owner choice, 2026-12-21) | Every non-default `network { instance }` requires an explicit manual `table <id>` inside Ze's already-reserved `iprule.VRFTables` range (`1000..1999`), which `routing { table }` already refuses. This lets operators using containers know the exact table ID deterministically, prevents collisions with operator policy-routing tables, `PolicyRouteAutoTables` (`2000..2999`), and `IPsecSourceGuardTables` (`3000..3999`), and removes the duplicate `routing { table }` requirement |
| Services and outbound clients (owner choice, 2026-12-21) | Services stay under `environment { <service> { server <name> { ... } } }` using the shared `zt:listener` grouping with an added `leaf network-instance` (defaulting to `default`), allowing one service to bind multiple IPs across different network-instances (including the same IP and port in two different instances). Outbound clients (`TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, `syslog`) carry `network-instance <name>;` per server/profile entry, defaulting to `default`, and dial via `internal/core/vrfnet` |
| Policy routing and CLI naming (owner choice, 2026-12-21) | Policy routing action is `then { network-instance <name>; }`, resolving via the `network { instance }` registry to its table ID (`1000..1999`). Operational CLI uses `show network instance` and `show network instance <name> <command>` |
| No `netns` for VRFs (owner choice, 2026-12-21) | Linux `l3mdev` VRF devices (single netns) are the sole Linux backend, matching VPP's flat `TableID` space and preserving zero-hop route leaking, `next-table`, `ip rule` policy routing, and MPLS L3VPN. `netns` remains strictly for containers and the test harness (`./le test qemu netns`), not as a routing config primitive |
| Kernel VRF devices and config flags | Non-default instances get `netlink.Vrf` with `Table: N` (`1000..1999`). Default instance has no l3mdev device. Ze's kernel config enables `CONFIG_NET_L3_MASTER_DEV=y`, `CONFIG_NET_VRF=y`, and `CONFIG_NF_CONNTRACK_ZONES=y` (currently off in the installed `7.3.0-ze` kernel), paired with capability checks |
| Linux overlapping-IP `ip rule` ordering (owner choice, 2026-12-21, Option A) | Reorder Linux FIB rules to `pref 10` (`lookup [l3mdev-table]`) and `pref 50` (`lookup local`), deleting kernel defaults `pref 0` and `pref 1000`. Non-default instance traffic stays isolated even when overlapping an address owned by the router in `default`, while `policyroute` (`pref 100+`) and `IPsecSourceGuardPriority` (`pref 30000`) continue to evaluate after `lookup local`. System rules reserve priorities `1..99` in `ze-routing-table-conf.yang` |
| Linux unreachable default guard | Every non-default Linux VRF table holds high-metric `unreachable 0.0.0.0/0` and `unreachable ::/0` routes so lookup misses never fall through to `main` |
| Service socket binding | Listeners and dialers bind per socket with `SO_BINDTODEVICE` via `internal/core/vrfnet/` (no global `tcp_l3mdev_accept` sysctl). Missing `network-instance` is judged from config, never by probing a socket (avoiding VyOS T9559). Default instance binds no device |
| Firewall table prefix and conntrack zones | Non-default instances use `ze_<instance>_` prefix on kernel (default keeps `ze_`). Conntrack zones (`ct zone set <N>`) apply **original direction only** (matching VyOS) so cross-instance reply packets match the original conntrack entry instead of breaking NAT or stateful firewall. Helpers and `nf_conntrack_max` remain global under `system conntrack` |
| Single shared VPP daemon and FIB source | Under `vpp`, all instances share the single VPP supervisor (`internal/component/vpp`). `fib-vpp` MUST keep the single shared `"ze-fib-vpp"` VPP FIB source and MUST NOT call `fib_source_add` per instance (VPP allocates at most 255 source IDs and never frees them); route ownership and stale sweeping are scoped strictly by `(table, prefix)`. When `fib-vpp` owns VPP routes, `internal/component/vpp/startupconf.go` MUST NOT load `linux_nl_plugin.so` (keeping `linux_cp_plugin.so` + `tap_plugin.so` for TAP punt/inject) so host-side `fib-kernel` programming mirrored l3mdev tables cannot override `fib-vpp` |
| Table-addressed FIB contract | Every `(system-rib, best-change)` add, update, and withdraw carries the owning instance's explicit `TableID`. Cross-instance leaks also carry `NextHopTableID` plus explicit `HasNextHopTable` (or sentinel `NextHopTableUnset = ^uint32(0)`) so `default` (`TableID = 0`) is never confused with "inherit owning table". Relaxing `internal/component/sysrib/route_view_output.go` (`routeViewValidateOutputEntry`, currently rejecting any `TableID` other than `0` or `254`), per-`(table, prefix)` ownership, `FibPath.TableID`, and table-scoped VPP stale sweeping are owned by Track B of `plan/post-release/features/spec-fib-nexthop-objects-vpp-metric.md` (AC-9, AC-13) |
| Cross-instance route leaking (Phase 6) | Control-plane leaking uses cross-instance EventBus redistribution with per-family (IPv4 and IPv6) import policy. Kernel installs leaked routes with explicit resolved gateway plus egress device beside the high-metric unreachable default guard. VPP installs leaked routes with explicit `FibPath.TableID = sourceTable` (`HasNextHopTable = true`) and explicit egress `SwIfIndex` (or `~0` for recursive resolution in the source table); VPP's built-in default drop (`FIB_SOURCE_DEFAULT_ROUTE`) prevents fallthrough to table `0` |
| Static `next-table <instance>` (owner choice, 2026-12-20; per-prefix cycle rule 2026-12-21) | Supported on both backends with no silent approximation (`ip rule` and `dev <vrf-dev>` workarounds are forbidden). VPP uses a native table-lookup `FibPath` (`SwIfIndex = ~0`, zero next-hop address, `FibPath.TableID = targetTable`, family derived from destination prefix). Linux uses a dedicated ~300-500 line kernel patch in Ze's own kernel (self-contained `lwtunnel` action carrying target table ID, bounded recursion depth, and route-cache invalidation on table change), a matching `vishvananda/netlink` patch, and a runtime capability check refusing `next-table` cleanly on stock distro kernels. **Cycle detection is per-prefix**: disjoint two-way leaking (e.g., `red` to `blue` for `10.2.0.0/24` and `blue` to `red` for `10.1.0.0/24`) is allowed; self-loops and prefix-overlapping cycles are refused at verify, backed by a runtime depth cap |
| Real-hop inter-instance stitching (`interface cross-connect`, owner choices 2026-12-21) | Dataplane-neutral `interface cross-connect <name>` (`ze:backend "kernel vpp"`) carrying a `list port` with `min-elements 2` and `max-elements 2`, where each `port <name>` is an operator-chosen interface name registered as a `configured-interface` target (so both ports appear directly in `network { instance ... { interface [ ... ] } }`, `bridge { member [ ... ] }`, firewall, and `show interface`). Deleting the block deletes both ends atomically; existing kernel-only `interface veth` stays untouched. On `kernel`: lowers to Linux `veth` pairs supporting `vlan-id` multiplexing, 3+-instance `interface bridge` + `cross-connect`, and BGP peering. On `vpp` (Option A): lowers to VPP `pipe` pairs (`pipe_create` / `pipe_delete`, vendoring GoVPP's `pipe` binapi in a separate dependency commit) for **untagged 2-instance point-to-point L3 links** only; `vlan-id` units on `cross-connect`, 3+-instance bridging over `cross-connect`, and BGP/LCP across `cross-connect` are refused at verify under `vpp` until spiked on pinned VPP `v26.06` in Phase 9 (`spec-vrf-vpp-advanced.md`) |
| Service socket binding on VPP (owner choice, 2026-12-20; refined 2026-12-21) | Under `interface backend vpp`, `vpp.lcp.enabled` is a router-wide switch, and `SetupLCPPair` is extended beyond `dummy`/`bond` to cover `ethernet` (and VLAN subinterfaces) so management listeners work on Ethernet ports. For any non-default `network { instance }` hosting Linux services/listeners when `vpp.lcp.enabled` is true and the instance has LCP-shadowed interfaces, Ze mirrors the instance onto a matching Linux l3mdev VRF device (same table ID) for its TAP shadows, with host-side `fib-kernel` beside `fib-vpp` (and `linux_nl_plugin.so` disabled so `fib-kernel` never overrides `fib-vpp`). Config verify refuses non-default `network-instance` services/listeners under `vpp` whenever `vpp.lcp.enabled` is false or the instance has no LCP-shadowed interfaces |
| Bridge STP handling on VPP | `internal/component/iface/config_apply.go` skips `BridgeSetSTP(..., false)` when `BridgeSTPUnreported` under `vpp`, while refusing explicit `stp true` at verify under `vpp` |

### Exact-or-Reject Matrix on VPP

Every Linux-only or unproven-on-`v26.06` mechanism either maps to a verified native VPP equivalent or is refused at config verify (and `ze config validate`) under `vpp`. No mechanism silently falls back to table `0` or approximates behavior.

| Mechanism | Linux Kernel Behavior | VPP Equivalent or Verify-Time Refusal | Owning Phase / Spec |
|-----------|----------------------|----------------------------------------|---------------------|
| `nftables ct zone set`, per-instance `ct timeout`, `system conntrack` | Raw/prerouting original-direction-only `ct zone set <N>` and per-chain `ct timeout` objects; global helpers and `nf_conntrack_max` | Refused at verify under `firewall backend vpp` / `interface backend vpp`. Ordinary instances without explicit conntrack-zone or `ct timeout` config remain valid via per-interface ACL `PERMIT_REFLECT` and instance-scoped ACL tags (`ze/ze_<name>_<table>/<chain>`) | Phase 7 (`spec-vrf-7-conntrack-zones.md`) |
| NAT44-ED inside a non-default `network { instance }` | Per-instance nftables NAT with original-direction-only `ct zone` | Refused at verify under `firewall backend vpp` until multi-instance NAT44-ED table/route isolation is designed and verified on pinned VPP `v26.06` (Option A) | Phase 7 refusal; Phase 9 (`spec-vrf-vpp-advanced.md`) |
| `SO_BINDTODEVICE` on host services, management listeners, and outbound clients | Binds listener/dialer sockets to the Linux l3mdev VRF device; `default` binds nothing | Supported when router-wide `vpp.lcp.enabled` is true and the instance has LCP-shadowed interfaces (including Ethernet), mirroring the instance onto a Linux l3mdev VRF device with `linux_nl_plugin.so` disabled. Refused at verify whenever `vpp.lcp.enabled` is false or the instance has no LCP-shadowed interfaces; `default` stays accepted | Phase 4 (`spec-vrf-4-services.md`, `spec-vrf-management-listeners.md`) |
| `policy route` (`then { network-instance <name> }`) and `routing rule` (fwmark + `ip rule`) | `ze_pr` nftables packet marking plus Linux `ip rule` table selection | Refused at verify under `interface backend vpp` by the existing `DataPlaneFeature` declarations (`Planes: ["kernel"]` in `internal/plugins/policyroute/register.go` and `internal/plugins/routingtable/register.go`) until a VPP ABF backend exists | Phase 3 |
| WireGuard `fwmark` table selection | `wgctrl` fwmark on outer UDP paired with `ip rule` | Refused at verify under `interface backend vpp` (`ze:backend "kernel"` on `leaf fwmark` plus defense-in-depth refusal in `internal/plugins/iface/vpp/wireguard.go`). VPP separates inner and outer tables natively via `sw_interface_set_table` and `WireguardPeer.TableID` (matching GRE `OuterTableID`, IPIP `TableID`, VXLAN `EncapVrfID`) | Phase 2 (`spec-vrf.md`) |
| Static `next-table <instance>` | Ze kernel patch (`lwtunnel` action with bounded depth and cache invalidation) plus `vishvananda/netlink` patch and runtime capability check; refused cleanly on stock distro kernels | Native VPP table-lookup `FibPath` (`SwIfIndex = ~0`, zero next-hop, `FibPath.TableID = targetTable`, family from destination prefix) with per-prefix cycle rejection and bounded lookup depth | Phase 2 / Phase 6 (`spec-vrf.md`, `spec-vrf-6-redistribution.md`, `spec-fib-nexthop-objects-vpp-metric.md`) |
| `interface cross-connect` (`port` x 2) — untagged 2-instance link | Linux `veth` pair | VPP `pipe` pair (`pipe_create` / `pipe_delete`, vendored GoVPP `pipe` API) | Phase 2 (`spec-vrf.md`) |
| `interface cross-connect` `vlan-id`, 3+-instance bridging over `cross-connect`, and BGP/LCP across `cross-connect` | Supported natively on Linux (`veth` + 802.1Q VLANs + Linux `bridge` + BGP) | Refused at verify under `vpp` (Option A) until spiked on pinned VPP `v26.06` (checking `pipe` VLAN restriction, bridge flooding vs MAC learning, and `lcp_itf_pair_add_del` on `pipe`) | Phase 2 refusal; Phase 9 (`spec-vrf-vpp-advanced.md`) |
| `interface bridge` `stp true` | Linux bridge STP via sysfs | Refused at verify under `vpp`; `BridgeSetSTP(..., false)` skipped when `BridgeSTPUnreported` | Phase 2 (`spec-vrf.md`) |

### Scope

**In Scope:**

| Area | Description |
|------|-------------|
| `network { instance <name> }` schema & registry | YANG config block, manual table IDs (`1000..1999`), interface unit membership list (refusing duplicates across instances), implicit `default` instance |
| Per-instance routing protocols | Separate instances per `network-instance` for `bgp`, `ospf`, and `isis` only |
| Single shared VRF-aware components | `iface`, `sysrib` (including `route_view_output.go`), `fib-kernel`, `fib-vpp`, `firewall`, `static`, and `sysctl` handle all instances in one component copy keyed by `(tableID, ...)` |
| Linux kernel VRF devices & rule order | `netlink.Vrf`, kernel config flags (`CONFIG_NET_L3_MASTER_DEV`, `CONFIG_NET_VRF`, `CONFIG_NF_CONNTRACK_ZONES`), `pref 10 l3mdev` / `pref 50 local`, unreachable defaults |
| VPP tables, LCP fixes & Option A boundaries | IPv4/IPv6 `ip_table_add_del`, `sw_interface_set_table` bind/rebind, disable `linux_nl_plugin.so`, Ethernet `SetupLCPPair`, `BridgeSetSTP` fix, untagged `pipe` `cross-connect`, exact-or-reject for deferred `v26.06` items |
| Services & outbound clients | `internal/core/vrfnet/` `SO_BINDTODEVICE`, `zt:listener` `network-instance` leaf (multi-listener across instances), `(network-instance, addr)` reload migration, and outbound clients (`TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, `syslog`) |
| Dynamic lifecycle & metrics | Runtime create/delete, hot reload, graceful drain, per-instance metrics labels (`network_instance="..."`) |
| Cross-instance leaking & `next-table` | Per-family IPv4/IPv6 EventBus redistribution with `HasNextHopTable`; static `next-table` with per-prefix cycle rejection |
| Policy routing integration | `then { network-instance <name> }` resolves to table ID `1000..1999`, fwmark + `ip rule` |
| Conntrack zone isolation | Kernel original-direction-only `ct zone set` and `ct timeout`; VPP verify-time refusal for `ct zone`, `ct timeout`, `system conntrack`, and non-default NAT44-ED |
| MPLS L3VPN (RFC 4364) | Split cleanly into Phase 8a (dataplane label-pop-into-VRF and `[transport, vpn]` label stacking) and Phase 8b (BGP/MPLS IP VPN PE control plane + FRR interop) |
| CLI surface | `show network instance` and `show network instance <name> <command>` dispatch |

**Out of Scope:**

| Area | Reason |
|------|--------|
| Per-VRF `netns` / Juniper logical-systems | Explicitly rejected for VRF: breaks zero-hop leaking, `next-table`, `ip rule`, L3VPN, and VPP parity. Full virtual-router isolation would be a separate feature |
| Per-subscriber VRFs (BNG) | Future, requires L2TP completion |

### Child Specs (Unified Phase 1..9 Roadmap)

This single table is the authoritative phase numbering across the umbrella and all child specs.

| Phase | Spec | Scope | Depends |
|-------|------|-------|---------|
| 1 | `spec-vrf-1-protocol-multi.md` | Per-instance routing protocol lifecycle (`bgp`, `ospf`, `isis`), `network { instance <name> { table <1000..1999>; interface [ ... ]; } }` schema and registry, and `show network instance` CLI dispatch | - |
| 2 | `spec-vrf.md` | Device and interface-membership child for both backends: delete stub `leaf vrf` / `unimplementedVRFValidator`; kernel config flags (`CONFIG_NET_L3_MASTER_DEV`, `CONFIG_NET_VRF`, `CONFIG_NF_CONNTRACK_ZONES`), Linux `netlink.Vrf`, `pref 10 l3mdev` / `pref 50 local`, unreachable defaults, WireGuard fwmark; VPP IPv4/IPv6 `ip_table_add_del`, `sw_interface_set_table` bind/rebind, disable `linux_nl_plugin.so` when `fib-vpp` owns VPP routes, extend `SetupLCPPair` to `ethernet` + VLAN subinterfaces, LCP mirroring, `BridgeSetSTP` VPP fix, tunnel/WireGuard underlay table separation with `fwmark` refusal; `interface cross-connect` (`port` x 2, untagged `pipe` on VPP / `veth` on kernel) with Option A verify-time refusals for deferred VPP items; Ze kernel `next-table` patch requirement | Phase 1 |
| 3 | `spec-vrf-3-shared-components.md` | Single-process `network-instance`-aware shared components: `sysrib` (including relaxing `route_view_output.go`, `routeViewValidateOutputEntry` for non-main tables), `firewall` (kernel `ze_<instance>_` prefix and VPP `ze/ze_<name>_<table>/<chain>` ACL tags), `static`, `sysctl` (per-device keys), `policy route` (`then { network-instance <name> }`), and per-instance metrics labels (`network_instance="..."`) | Phase 2 |
| 4 | `spec-vrf-4-services.md` and `spec-vrf-management-listeners.md` | `internal/core/vrfnet/` `SO_BINDTODEVICE` helper; `zt:listener` `leaf network-instance` (multiple listeners per service across instances, including same IP+port in different instances); `(network-instance, addr)` reload migration in `cmd/ze/hub/listener_migrate.go`; VPP LCP checks; outbound clients (`TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, `syslog`) | Phase 3 |
| 5 | `spec-vrf-5-dynamic.md` | Runtime `network { instance }` create/delete, graceful drain, hot reload, and VPP teardown ordering (withdraw routes, detach/delete interfaces, delete tables) | Phase 3 |
| 6 | `spec-vrf-6-redistribution.md` | Cross-instance EventBus route leaking with per-family (IPv4 and IPv6) import policy and explicit `HasNextHopTable`; static `next-table <instance>` per-prefix cycle rejection and depth cap across VPP native table-lookup paths and Ze's patched Linux kernel | Phase 3 |
| 7 | `spec-vrf-7-conntrack-zones.md` | Kernel nftables **original-direction-only** `ct zone set <N>` in raw/prerouting and per-chain `ct timeout` objects (depends on `spec-cpe-4` for global helpers/table-size). On VPP, verify-time refusal for explicit `ct zone`, `ct timeout`, `system conntrack`, and non-default NAT44-ED | Phase 3, cpe-4 |
| 8a | `spec-vrf-8a-l3vpn-dataplane.md` | MPLS L3VPN dataplane on both kernel and VPP: Linux MPLS label-pop-into-VRF, `[transport, vpn]` label stacking on kernel and VPP, and per-instance `labelRoute.ipTableID` on VPP (replacing single `f.ipTableID`) | Phase 3 |
| 8b | `spec-vrf-8b-l3vpn-pe.md` | RFC 4364 BGP/MPLS IP VPN PE control plane: per-instance RD, Route-Target `import`/`export`/`both`, VPN label allocation, export/import with policy, PE MUSTs in `standards/rfc/short/rfc4364.md`, multi-domain VPN re-origination (VyOS T9338), and FRR remote PE interop on kernel and VPP | Phase 6, Phase 8a |
| 9 | `spec-vrf-vpp-advanced.md` | Pinned VPP `v26.06` verification spike, design, and implementation for the four Option A deferred VPP items: VLAN multiplexing on `cross-connect`, 3+-instance bridging over `cross-connect`, BGP/LCP across `cross-connect`, and per-instance VPP NAT44-ED (lifting Phase 2 / Phase 7 refusals only when each passes on `v26.06`) | Phase 2, Phase 7 |

`plan/post-release/features/spec-fib-nexthop-objects-vpp-metric.md` splits into **Track A** (VRF-independent, unblocked now: AC-4 Linux nexthop objects, AC-8 VPP metric, AC-10 kernel/VPP parity, AC-11 VPP blackhole, AC-12 VPP LFA/TI-LFA backup) and **Track B** (table-addressed FIB contract for `network { instance }`: AC-9, AC-13, including `route_view_output.go`, `routeViewValidateOutputEntry` and `HasNextHopTable`). Neither spec waits circularly on the other: Track A runs immediately, and Track B implements the table-addressed wire/writer contract consumed by Phase 3 and Phase 6.

Phase 6 owes, beyond the row above (VyOS T9410, T9345): an import policy per address family on a leak (IPv6 as well as IPv4) and a refusal at verify of an address family a named instance does not carry.

## Required Reading

### Architecture Docs
- [ ] `docs/features/interfaces.md` - interface management through netlink, `configured-interface` resolution
- [ ] `docs/architecture/core-design.md` - overall architecture, plugin model, host-side `fib-kernel` beside `fib-vpp` (2026-11-23)
- [ ] `docs/architecture/fib/fib-vpp-route-ownership.md` - single `"ze-fib-vpp"` VPP FIB source and stale IP route sweep
- [ ] `docs/architecture/firewall/fw-6-firewall-vpp.md` - VPP ACL tags (64-byte cap), `PERMIT_REFLECT`, NAT44-ED
- [ ] `docs/research/vpp-deployment-reference.md` - VPP supervisor, GoVPP binary API, and LCP
- [ ] `docs/architecture/static-routes.md` - static routes, routing-table registry, and VPP static backend
- [ ] `docs/architecture/policyroute/policy-routing.md` - `ze_pr` nftables marking and kernel `ip rule` ranges
- [ ] `docs/architecture/config/syntax.md` - listener conflict detection at parse time
- [ ] `ai/rules/plugins.md` and `ai/rules/goroutine-lifecycle.md`
- [ ] `vendor/github.com/vishvananda/netlink/link.go` and `rule.go` - `netlink.Vrf` and `Rule`

### RFC Summaries (MUST for protocol work)
- [ ] `standards/rfc/short/rfc4364.md` - BGP/MPLS IP VPNs (L3VPN)
- [ ] `standards/rfc/short/rfc4271.md` - BGP-4: session management, UPDATE processing

## Current Behavior (MANDATORY)

**Source files verified:**
- [x] `internal/component/sysrib/route_view_output.go` (`routeViewValidateOutputEntry`) - refuses any `TableID` other than `0` or `254` ("This session owns only main-table forwarding").
- [x] `internal/component/vpp/startupconf.go` (`buildStartupConf`) - loads `linux_nl_plugin.so` unconditionally whenever `vpp.lcp.enabled` is true.
- [x] `internal/component/iface/config_apply.go` (`applyConfigPass`) - calls `SetupLCPPair` only for `dummy` and `bond` (never `ethernet`), and calls `BridgeSetSTP` whenever `BridgeSTPUnreported`.
- [x] `internal/plugins/firewall/vpp/backend_linux.go` (`nat44Enable`, `nat44AddDelOutputInterface`) - enables NAT44-ED globally with output-interface binding and no per-instance NAT table isolation.
- [x] `cmd/ze/hub/listener_migrate.go` (`serviceChange`, `Reconfigurable`) - diffs listeners by `oldAddr` vs `newAddr` only, with no `network-instance` key.
- [x] `internal/core/iprule/iprule.go` (`VRFTables`, `PolicyRouteAutoTables`, `IPsecSourceGuardTables`) and `internal/core/routingtable/registry.go` (`ValidateTableID`) - reserve `1000..1999`, `2000..2999`, and `3000..3999`; `ValidateTableID` refuses `1000..1999` for `routing { table }`.
- [x] `internal/plugins/iface/vpp/ifacevpp.go` - `CreateBridge` / `BridgeAddPort` exist; `CreateVeth` returns `errNotSupported`; no `ip_table_add_del` or `sw_interface_set_table`.
- [x] `internal/component/ssh/yang/ze-ssh-conf.yang` and `internal/component/web/yang/ze-web-conf.yang` - already use named `list server` entries carrying `uses zt:listener`.

**Behavior to preserve:**
- Non-instance Ze deployments work unchanged (implicit `default` instance, main table `254` / VPP table `0`).
- Single `"ze-fib-vpp"` VPP FIB source across all instances.
- High-metric `unreachable 0.0.0.0/0` and `unreachable ::/0` in every non-default Linux VRF table.
- Native VPP `next-table` `FibPath` encoding.
- Judging a missing `network-instance` from config rather than probing a socket.
- `policyroute` (`pref 100+`) and `IPsecSourceGuardPriority` (`pref 30000`) continue to evaluate after `lookup local`.

**Behavior to change:**
- Replace full-copy-per-VRF spawning with single `network-instance`-aware shared components and per-instance routing protocols (`bgp`, `ospf`, `isis`).
- Replace `vrf` leaf on interface units with `network { instance <name> { table <1000..1999>; interface [ ... ]; } }`.
- Add `leaf network-instance` to `zt:listener` and outbound client configs, and key reload migration by `(network-instance, addr)`.
- Reorder Linux `ip rule` priorities (`pref 10 l3mdev`, `pref 50 local`).
- Disable `linux_nl_plugin.so` when `fib-vpp` owns VPP routes, extend `SetupLCPPair` to Ethernet, and skip `BridgeSetSTP(..., false)` on `BridgeSTPUnreported` under `vpp`.
- Relax `sysrib/route_view_output.go` and key shared component maps by `(tableID, ...)`.

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| VPN-IPv4/IPv6 NLRI codec | `internal/component/bgp/plugins/nlri/vpn` | Encodes and decodes SAFI 128 with RD, label, and RT | Extends (Phase 8b): PE imports/exports instance routes through it |
| VPN route reflection | `internal/component/bgp/plugins/rr` | Reflects VPN routes | Unchanged: PE is a client of it |
| MPLS label programming | `internal/core/mplsfib`, `fib-kernel`, `fib-vpp` | LDP and RSVP-TE install labels | Extends (Phase 8a): Linux pop-into-VRF, `[transport, vpn]` label stacking, VPP per-instance `labelRoute.ipTableID` |
| System RIB and publication gate | `internal/component/sysrib`, `fibimport.go`, `route_view_output.go` | Single system RIB; refuses `TableID` outside `0` and `254` | Extends (Phase 3 & FIB Track B): single VRF-aware `sysrib`, relaxed gate, explicit `TableID` and `HasNextHopTable` |
| Interface stub `vrf` leaf | `internal/component/iface/yang/ze-iface-conf.yang`, `validators.go` | Refused by `unimplementedVRFValidator` | Replaced (Phase 2): stub leaf and validator deleted; membership lives in `network { instance }` |
| Redistribution bus | `internal/core/redistevents` | Moves routes between protocols with import rules | Extends (Phase 6): cross-instance leak with per-family import policy |
| Reserved table ranges | `internal/core/iprule/iprule.go` | Reserves `1000..1999` (`VRFTables`), refusing them in `routing { table }` | Reused (Phase 1): manual `network { instance }` `table` IDs allocate from `1000..1999` |
| Listener grouping & migration | `zt:listener`, `internal/component/config/listener.go`, `cmd/ze/hub/listener_migrate.go` | Named `server`/`listener` lists; conflict/reload keyed on address+port only | Extends (Phase 4): adds `network-instance` leaf; keys conflict and reload diff by `(network-instance, addr)` |
| VPP startup plugins | `internal/component/vpp/startupconf.go` | Loads `tap_plugin.so`, `linux_cp_plugin.so`, and `linux_nl_plugin.so` when `vpp.lcp.enabled` | Extends (Phase 2): omit `linux_nl_plugin.so` when `fib-vpp` owns VPP routes |
| VPP interface backend | `internal/plugins/iface/vpp` (`ifacevpp.go`, `fib.go`, `lcp.go`, `tunnel.go`, `vxlan.go`, `wireguard.go`) | `CreateBridge` / `BridgeAddPort` exist; `CreateVeth` refused; `fib.go` hardcodes table `0`; underlay table fields left at `0` | Extends (Phase 2): IPv4/IPv6 `ip_table_add_del`, `sw_interface_set_table`, tunnel underlay IDs, `fwmark` refusal, LCP mirroring, untagged `pipe` `cross-connect`; deferred items in Phase 9 |
| VPP FIB writer | `internal/plugins/fib/vpp` (`fibvpp.go`, `backend.go`, `routesource.go`, `mpls.go`, `srv6_state.go`) | Single `"ze-fib-vpp"` FIB source; sweeps all IP tables; `mplsInstalled` prefix-only; `FibPath.TableID` left `0`; `labelRoute.ipTableID` fixed to `f.ipTableID` | Extends (FIB Track B & Phase 8a): keep single source, scope sweep to owned tables, key all maps by `(table, prefix)`, set `FibPath.TableID`, per-instance pop `ipTableID` |
| VPP firewall backend | `internal/plugins/firewall/vpp` (`verify.go`, `backend_linux.go`, `nat_linux.go`) | ACL `ze/<table>/<chain>` (64-byte cap), `PERMIT_REFLECT`, global NAT44-ED | Extends (Phase 3, Phase 7, Phase 9): instance-scoped ACL tags, verify refusal of `ct zone`/`ct timeout`/non-default NAT44-ED until Phase 9 |
| VPP static backend | `internal/plugins/static/vpp/backend.go` | Direct `IPRouteAddDel` in `b.tableID`; `FibPath.TableID` left `0` | Extends (FIB Track B & Phase 6): `FibPath.TableID` for intra-instance resolution and native `next-table` paths |
| Data-plane verdict gate | `internal/component/config/dataplane_verdict.go` | Evaluates `DataPlaneFeature` (`policy route`, `routing rule` already `Planes: ["kernel"]`) | Reused: enforces Option A verify-time refusals under `vpp` |

## Data Flow (MANDATORY)

### Entry Points

| Entry | Format | Network-instance impact |
|-------|--------|-------------------------|
| BGP / OSPF / IS-IS wire | Protocol messages | Each routing protocol instance belongs to one `network { instance }` and publishes tagged with its `TableID` |
| Config file | YANG tree (`network { instance <name> }`, `environment { ... }`, `interface { ... }`) | Single registry maps instance name to table ID (`1000..1999`), device name, zone ID, and member units |
| CLI command | Text (`show network instance <name> ...`) | Dispatches to the named instance's protocol state or filters shared component state by instance/table ID |
| Runtime API | Add/delete `network { instance }` | Shared components create/remove tables, devices, rules, and protocol instances atomically |

### Transformation Path

1. Config parse validates `network { instance <name> }` manual `table` IDs (`1000..1999`, unique), verifies each listed `interface` unit exists and appears in at most one instance, and validates all `network-instance` references on services, outbound clients, `policy route`, and `next-table` routes against the registry (never probing sockets).
2. `iface` (single shared component) creates Linux `netlink.Vrf` devices (plus `pref 10 l3mdev` / `pref 50 local` rules and unreachable defaults) or VPP IPv4/IPv6 tables (`ip_table_add_del`), binds/rebinds units and VLAN subinterfaces, handles `cross-connect` pairs, and mirrors LCP-enabled instances onto Linux l3mdev devices on VPP.
3. Per-instance routing protocol processes (`bgp`, `ospf`, `isis`) run for each instance that declares them, publishing routes tagged with that instance's `TableID`.
4. Single shared `sysrib` keys routes by `(tableID, prefix)`, relaxes `route_view_output.go`, and emits `BestChangeEntry` with explicit `TableID` (and `HasNextHopTable` + `NextHopTableID` for leaks) on every add, update, and withdraw.
5. Single shared `fib-kernel` / `fib-vpp` programs routes into the exact table keyed by `(tableID, prefix)` (with `linux_nl_plugin.so` disabled on VPP).
6. Single shared `firewall` / `policyroute` / `sysctl` applies per-instance table prefixes, original-direction-only `ct zone`, VPP ACL tags, and `then { network-instance <name> }` rules.
7. Services (`zt:listener`) and outbound clients (`TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, `syslog`) bind/dial through `internal/core/vrfnet` using the configured `network-instance`.

### Boundaries Crossed

| Boundary | How | Verified |
|----------|-----|----------|
| Config -> shared registry | `network { instance }` names, table IDs (`1000..1999`), member units | [ ] |
| Protocol instance -> shared `sysrib` | Route publications carry explicit `TableID` | [ ] |
| `sysrib` -> `fib-kernel` / `fib-vpp` | `BestChangeEntry` carries explicit `TableID`, `HasNextHopTable`, `NextHopTableID` | [ ] |
| `iface/vpp` -> Linux l3mdev (LCP) | TAP shadow enslaved to mirrored Linux VRF device (`linux_nl_plugin.so` disabled) | [ ] |
| Service / client -> kernel | `vrfnet` `SO_BINDTODEVICE` on each listener/dialer socket | [ ] |

### Shared Components and Per-Instance Routing Protocols

| Component | Multiplicity | State Key / Context | Behaviour |
|-----------|-------------|---------------------|-----------|
| `iface` (kernel) | Single shared | `tableID` / `device` | Creates `netlink.Vrf`, reorders `pref 10 l3mdev` / `pref 50 local`, installs high-metric unreachable defaults, enslaves member units, manages `cross-connect` (`veth`) and `bridge` |
| `iface` (VPP) | Single shared | `tableID` / `instance` | Creates/deletes IPv4+IPv6 tables (`ip_table_add_del`), binds/rebinds units (`sw_interface_set_table`, removing addresses before rebind), extends `SetupLCPPair` to Ethernet, mirrors LCP instances onto Linux l3mdev devices, skips `BridgeSetSTP(..., false)` on `BridgeSTPUnreported`, manages untagged `cross-connect` (`pipe`) |
| `sysrib` | Single shared | `(tableID, prefix)` | Accepts non-main tables in `route_view_output.go`; publishes `rib/best-change/<instance>/...` with explicit `TableID`, `HasNextHopTable`, and `NextHopTableID` |
| `fib-kernel` | Single shared | `(tableID, prefix)` | Programs `Route.Table = tableID` (normalizing `0` to `254`); never sweeps another table's routes |
| `fib-vpp` | Single shared | `(tableID, prefix)` | Single `"ze-fib-vpp"` VPP FIB source across all instances; `IPRouteV2.TableID = tableID`; `FibPath.TableID` from `HasNextHopTable`/`NextHopTableID` else owning `tableID`; table-scoped stale sweep; per-instance `labelRoute.ipTableID` (Phase 8a) |
| `firewall` (kernel) | Single shared | `instance` / `zone` | Prefix `ze_<instance>_` (`ze_` for `default`); original-direction-only `ct zone set <zone>` in raw/prerouting |
| `firewall` (VPP) | Single shared | `instance` / `tableID` | ACL tag `ze/ze_<instance>_<table>/<chain>` (64-byte cap); refuses explicit `ct zone`, `ct timeout`, `system conntrack`, and non-default NAT44-ED until Phase 9 |
| `static` (kernel / VPP) | Single shared | `tableID` | Programs static routes per table; `next-table` uses Ze kernel `lwtunnel` patch or VPP native `FibPath` with per-prefix cycle rejection |
| `sysctl` | Single shared | `device` | Manages per-VRF device keys (`net.ipv4.conf.<dev>.forwarding`, etc.); global conntrack stays under `system conntrack` |
| `policyroute` | Single shared | `instance` -> `tableID` | `then { network-instance <name> }` resolves to `1000..1999`, installs `ze_pr` mark + `ip rule` (`pref 100+`); refused on VPP |
| `bgp`, `ospf`, `isis` | Per-instance | `instance` (`bgp:<name>`, etc.) | Separate process/instance per `network { instance }` that configures it; binds sockets via `vrfnet` |
| Services (`ssh`, `web`, `rest`, `grpc`, `gnmi`, `mcp`, `lg`, `prometheus`) | Single server process, per-listener VRF | `(network-instance, addr)` | Each `server <name>` / `listener <name>` entry under `environment { ... }` binds independently via `vrfnet`; reload diffs by `(network-instance, addr)` |
| Outbound clients (`TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, `syslog`) | Shared client, per-endpoint VRF | `network-instance` per server/profile | Dials through `vrfnet` using configured instance (defaults to `default`) |

### EventBus Topic Scoping

| Today | Network-instance-aware |
|-------|------------------------|
| `rib/best-change/bgp` | `rib/best-change/<instance>/bgp` (`default` when omitted) |
| `rib/replay-request` | `rib/replay-request/<instance>` |
| `iface/created` | `iface/created/<instance>` |

Prefix matching stays intact: `rib/best-change/default/` matches all protocols in `default`, and `rib/best-change/` matches all instances for Phase 6 redistribution.

### Config Syntax (Summary)

No fenced code blocks appear in specs (`ai/rules/spec-no-code.md`); the agreed operator syntax is:

| Surface | Canonical Path | Key Rules |
|---------|---------------|-----------|
| Interfaces | Top-level `interface { ... }` | VRF-free; physical ports, VLAN units, `cross-connect <name>` (`port <name>` x 2), `bridge <name>` (`member [ ... ]`). Stub `leaf vrf` removed in Phase 2 |
| Network instances | `network { instance <name> { table <1000..1999>; interface [ <unit> ... ]; ... } }` | Mandatory unique manual `table` in `1000..1999`; optional `route-distinguisher`, `route-target { import/export/both }`, `bgp`, `ospf`, `isis`, `static`, and `import { from instance <src> { ipv4 { policy ... }; ipv6 { policy ... }; } }` |
| Services (inbound) | `environment { <svc> { server <name> { ip ...; port ...; network-instance <name>; } } }` | `leaf network-instance` in shared `zt:listener`; one service may bind multiple IPs across different instances (even same IP+port in different instances) |
| Outbound clients | Per-server/profile `network-instance <name>;` on `TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, `syslog` | Defaults to `default` when omitted |
| Policy routing | `policy { route <name> { term <t> { from { ... } then { network-instance <name>; } } } }` | Resolves directly via `network { instance }` registry (no duplicate `routing { table }` entry) |
| Operational CLI | `show network instance`, `show network instance <name> <subcmd>` | Filters shared components by instance/table ID and dispatches protocol commands to `<name>`'s protocol instance |

### LNS Surfprotect Return-Path Fix

In the earlier umbrella example, `surfprotect` had only a default route pointing out `tun100`, so reply packets from the content filter looped straight back out `tun100` with no return path to subscribers in `default`. The corrected topology requires **both** directions explicitly:

1. `default` uses `policy { route surfprotect { ... then { network-instance surfprotect; } } }` to steer subscriber outbound HTTP/HTTPS flows into `surfprotect` (`table 1001`, interface `tun100`).
2. `surfprotect` carries either an explicit control-plane import/leak of the subscriber pool prefixes from `default` (`HasNextHopTable = true`, `NextHopTableID = 0`) or a static `next-table default` route for subscriber prefixes, plus original-direction-only `ct zone` so return packets from `tun100` route back to subscribers in `default` and match the original conntrack entry.

### Forward Compatibility

| Existing spec / feature | Transition under `network { instance }` |
|-------------------------|-----------------------------------------|
| `routing { table }` (`internal/core/routingtable`) | Kept for operator policy-routing tables outside `1000..1999`. `network { instance }` does **not** require a matching `routing { table }` entry; its mandatory manual `table` ID lives in `iprule.VRFTables` (`1000..1999`) |
| `policy route` | `then { network-instance <name> }` resolves via the `network { instance }` registry; existing `then { table <name> }` continues to resolve via `routing { table }` |
| `system conntrack` (`spec-cpe-4`) | Helpers, `nf_conntrack_max`, and default timeouts stay global under `system conntrack`; per-instance zones and `ct timeout` land in Phase 7 |
| `spec-fib-nexthop-objects-vpp-metric.md` | Track A (AC-4, AC-8, AC-10, AC-11, AC-12) proceeds independently of VRF; Track B (AC-9, AC-13) delivers the table-addressed FIB contract for Phases 3 and 6 |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| `network { instance red { table 1001; interface [ eth0.100 ]; bgp { ... } } }` | -> | Shared `iface`/`sysrib`/`fib` + per-instance BGP | `test/plugin/ni-basic.ci` |
| `show network instance red rib` | -> | Filters shared `sysrib` by table `1001` | `test/plugin/ni-cli.ci` |
| BGP UPDATE on `red`'s peer | -> | Stored and programmed in table `1001` only | `test/plugin/ni-update.ci` |
| Runtime add/delete of `network { instance blue { table 1002; } }` | -> | Dynamic lifecycle in shared components | `test/plugin/ni-dynamic.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Two `network { instance }` blocks with `bgp` configured | Shared single `iface`, `sysrib`, `fib-kernel`/`fib-vpp`, `firewall`, `static`, `sysctl` serve both; two independent BGP instances run without shared mutable state |
| AC-2 | Config with no `network { instance }` block | Behaves identically to today (implicit `default` instance, table `254` / VPP table `0`) |
| AC-3 | `show network instance surfprotect route` and `show route` | First returns only `surfprotect`'s routes (`table 1001`); second returns `default`'s routes |
| AC-4 | Same prefix `10.0.0.0/8` in `default` and `red` (`table 1001`) | Stored, updated, and withdrawn independently in `sysrib`, `fib-kernel`, and `fib-vpp` with zero cross-table collision or false deletion |
| AC-5 | Adding `network { instance red { table 1001; } }` to a running router | Does not delete `default`'s routes, close `default`'s `iface` backend, or replace `default`'s firewall rules |
| AC-6 | Manual `table` ID outside `1000..1999`, duplicated across two instances, or omitted | Refused at config verify and `ze config validate` |
| AC-7 | Interface unit listed in two `network { instance }` blocks | Refused at config verify and `ze config validate` |
| AC-8 | LNS Surfprotect topology with subscriber return route | Outbound traffic steers to `tun100` in `surfprotect` (`1001`) and filter replies return cleanly to subscribers in `default` with conntrack and NAT intact (original-direction-only `ct zone`) |
| AC-9 | Overlapping IP on router in `default` vs customer in `red` (Linux) | `pref 10 l3mdev` routes `red`'s packet inside `red`; `pref 50 lookup local` delivers `default` local traffic; `policyroute` (`pref 100+`) and IPsec (`pref 30000`) continue working |
| AC-10 | Kernel config verification | Ze's built kernel enables `CONFIG_NET_L3_MASTER_DEV=y`, `CONFIG_NET_VRF=y`, and `CONFIG_NF_CONNTRACK_ZONES=y`; capability checks report missing options cleanly |
| AC-11 | Two-way static `next-table` leaking (disjoint vs overlapping prefixes) | Disjoint prefixes (`red` -> `blue` `10.2.0.0/24`, `blue` -> `red` `10.1.0.0/24`) accepted; self-loops and prefix-overlapping cycles refused at verify; runtime recursion depth capped; stock distro kernels refuse cleanly via capability check |
| AC-12 | Services bound to multiple IPs across different instances (including same IP+port in two instances) and reload moving `0.0.0.0:2222` to `mgmt` | Accepted without conflict; reload diffs `(network-instance, addr)`, rebinds cleanly, and rolls back on failure; missing instance refused from config (never socket probe) |
| AC-13 | Outbound clients (`TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, `syslog`) with `network-instance mgmt` | Reach servers inside `mgmt` via `vrfnet` `SO_BINDTODEVICE`; SSH in `mgmt` authenticates via TACACS+ in `mgmt` |
| AC-14 | `interface cross-connect` (`port` x 2) on `kernel` and `vpp` | Kernel supports untagged 2-instance, VLAN-multiplexed, and 3+-instance `bridge` + `cross-connect` + BGP; VPP supports untagged 2-instance `pipe` pairs and refuses `vlan-id`, 3+-instance bridging over `cross-connect`, and BGP/LCP across `cross-connect` at verify until Phase 9 (`spec-vrf-vpp-advanced.md`) |
| AC-15 | VPP `linux_nl_plugin.so`, LCP Ethernet, and `BridgeSetSTP` | `linux_nl_plugin.so` is omitted when `fib-vpp` owns VPP routes; `SetupLCPPair` covers `ethernet` + VLAN subinterfaces; `BridgeSetSTP(..., false)` is skipped when `BridgeSTPUnreported` under `vpp` and `stp true` is refused |
| AC-16 | VPP non-default instance services with and without LCP | Accepted when `vpp.lcp.enabled` is true and the instance has LCP-shadowed interfaces (mirrored onto Linux l3mdev device); refused at verify when `vpp.lcp.enabled` is false or the instance has no LCP-shadowed interfaces |
| AC-17 | VPP IPv4/IPv6 table lifecycle and single FIB source | Creates IPv4+IPv6 tables (`ip_table_add_del`) before binding, removes addresses before rebinding (`sw_interface_set_table`), withdraws routes and detaches interfaces before deleting tables, keeps single `"ze-fib-vpp"` source with table-scoped sweep |
| AC-18 | Cross-instance control-plane leak (IPv4 and IPv6) from `default` into `red` (`1001`) | `HasNextHopTable = true` with `NextHopTableID = 0` resolves next hop in `default`, never falling back to `1001`; per-family import policy re-evaluates without restart |
| AC-19 | Exact-or-reject on VPP for Phase 7 items | Refuses explicit `ct zone`, `ct timeout`, `system conntrack`, and non-default NAT44-ED under `vpp` until Phase 9; refuses `policy route` (`then { network-instance }`), `routing rule`, and WireGuard `fwmark` |
| AC-20 | Metrics scoping | Shared components emit `network_instance="default"` / `network_instance="<name>"` labels |
| AC-21 | MPLS L3VPN dataplane (Phase 8a) and PE control plane (Phase 8b) | Linux and VPP support label-pop-into-VRF (`labelRoute.ipTableID` per instance on VPP) and `[transport, vpn]` label stacking; FRR remote PE interop passes in both directions on kernel and VPP |
| AC-22 | Phase 9 VPP `v26.06` advanced items | Tracked in `spec-vrf-vpp-advanced.md`; each Option A refusal is removed only after its pinned `v26.06` functional test passes |

## Open Questions

| # | Question | Status |
|---|----------|--------|
| Q1 | Process model (full copies vs shared aware components) | **Resolved (2026-12-21):** one `network-instance`-aware copy of shared components; separate instances only for routing protocols (`bgp`, `ospf`, `isis`) |
| Q2 | Config placement (`vrf` leaf vs `network { instance }`) | **Resolved (2026-12-21):** `network { instance <name> { table <1000..1999>; interface [ ... ]; ... } }`; interfaces stay VRF-free; services use `zt:listener` `leaf network-instance` |
| Q3 | Table ID allocation | **Resolved (2026-12-21):** mandatory manual `table <id>` in `1000..1999` (`iprule.VRFTables`), no duplicate `routing { table }` entry |
| Q4 | `netns` for VRFs | **Resolved (2026-12-21):** no `netns` for VRFs; `l3mdev` on Linux, FIB tables on VPP |
| Q5 | Linux overlapping-IP `ip rule` order | **Resolved (2026-12-21, Option A):** `pref 10 l3mdev`, `pref 50 lookup local`; `1..99` reserved; `policyroute` `100+` and IPsec `30000` unchanged |
| Q6 | VPP `pipe` / NAT44-ED scope | **Resolved (2026-12-21, Option A):** untagged 2-instance `pipe` now; VLANs on `cross-connect`, 3+-instance bridging over `cross-connect`, BGP/LCP over `cross-connect`, and non-default NAT44-ED refused on `vpp` until Phase 9 (`spec-vrf-vpp-advanced.md`) |
| Q7 | Service socket binding | **Resolved:** `SO_BINDTODEVICE` per socket via `internal/core/vrfnet/` |
| Q8 | Conntrack zone direction | **Resolved (2026-12-21):** original direction only (matching VyOS) so cross-instance replies match the original entry |

## Implementation Phases

Follows the single unified Phase 1..9 table in `## Child Specs` above:

1. **Phase 1 (`spec-vrf-1-protocol-multi.md`)** -- per-instance `bgp`/`ospf`/`isis`, `network { instance }` schema & registry, `show network instance` CLI dispatch.
2. **Phase 2 (`spec-vrf.md`)** -- Linux kernel config flags, `netlink.Vrf`, `pref 10`/`pref 50` rules, unreachable defaults, VPP IPv4/IPv6 tables, disable `linux_nl_plugin.so`, Ethernet `SetupLCPPair`, `BridgeSetSTP` fix, `interface cross-connect` (Option A on VPP), kernel `next-table` patch, delete stub `leaf vrf`.
3. **Phase 3 (`spec-vrf-3-shared-components.md`)** -- shared `sysrib` (`route_view_output.go`), `firewall`, `static`, `sysctl`, `policy route`, metrics labels (consuming Track B of `spec-fib-nexthop-objects-vpp-metric.md`).
4. **Phase 4 (`spec-vrf-4-services.md` & `spec-vrf-management-listeners.md`)** -- `vrfnet`, `zt:listener` `network-instance`, `(network-instance, addr)` reload migration, outbound clients.
5. **Phase 5 (`spec-vrf-5-dynamic.md`)** -- dynamic create/delete, hot reload, teardown order.
6. **Phase 6 (`spec-vrf-6-redistribution.md`)** -- cross-instance EventBus leaks (`HasNextHopTable`), per-family policy, static `next-table` per-prefix cycle/depth checks.
7. **Phase 7 (`spec-vrf-7-conntrack-zones.md`)** -- original-direction-only `ct zone`, `ct timeout`, VPP refusals (including non-default NAT44-ED).
8. **Phase 8a (`spec-vrf-8a-l3vpn-dataplane.md`)** -- Linux pop-into-VRF and `[transport, vpn]` label stacking on kernel and VPP.
9. **Phase 8b (`spec-vrf-8b-l3vpn-pe.md`)** -- RFC 4364 BGP/MPLS IP VPN PE control plane and FRR interop.
10. **Phase 9 (`spec-vrf-vpp-advanced.md`)** -- VPP `v26.06` spike and implementation of deferred `cross-connect` and NAT44-ED items.

## TDD Test Plan

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-basic` | `test/plugin/ni-basic.ci` | `network { instance red { table 1001; } }` with shared components and per-instance BGP | |
| `ni-cli` | `test/plugin/ni-cli.ci` | `show network instance red rib` filters by table `1001` | |
| `ni-update` | `test/plugin/ni-update.ci` | BGP UPDATE on `red` lands in table `1001` only | |
| `ni-dynamic` | `test/plugin/ni-dynamic.ci` | Runtime add/delete leaves `default`'s routes, interfaces, and firewall intact | |
| `ni-lns-return` | `test/qemu/ni-lns-return.ci` | LNS Surfprotect return path + original-direction-only `ct zone` + overlapping IP `pref 10`/`50` | |
| `ni-leak-isolation` | `test/qemu/ni-leak-isolation.ci` | Kernel cross-instance IPv4/IPv6 leak (including `default` -> `red` via `HasNextHopTable`) + unreachable default | |
| `ni-next-table-kernel` | `test/qemu/ni-next-table-kernel.ci` | Ze kernel `next-table` LPM, disjoint two-way allowed, overlapping cycle refused, stock-kernel refusal | |
| `ni-cross-connect` | `test/qemu/ni-cross-connect.ci` | Kernel `interface cross-connect` (2-instance, VLAN-multiplexed, 3-instance `bridge`) | |
| `vpp-ni-table-isolation` | `test/vpp/vpp-ni-table-isolation.ci` | VPP IPv4/IPv6 table create/bind/rebind/teardown, single `"ze-fib-vpp"` source, `linux_nl_plugin.so` absent | |
| `vpp-ni-leak-next-table` | `test/vpp/vpp-ni-leak-next-table.ci` | VPP cross-instance leak (`HasNextHopTable` + `default` -> `red`) and static `next-table` | |
| `vpp-ni-pipe-stitching` | `test/vpp/vpp-ni-pipe-stitching.ci` | VPP untagged 2-instance `cross-connect` (`pipe`) + Option A verify-time refusals for deferred items | |
| `vpp-ni-lcp-services` | `test/vpp/vpp-ni-lcp-services.ci` | VPP Ethernet LCP TAP mirroring into Linux l3mdev device (`SO_BINDTODEVICE`) and refusal when LCP off | |
| `vpp-ni-exact-or-reject` | `test/vpp/vpp-ni-exact-or-reject.ci` | Verify-time refusals for `policy route`, `routing rule`, `ct zone`, `ct timeout`, `system conntrack`, non-default NAT44-ED, WireGuard `fwmark`, `bridge stp true` | |

### Interop Tests
Phase 6 (cross-instance leaking) and Phase 8b (L3VPN PE, `spec-vrf-8b-l3vpn-pe.md`) run FRR remote PE interop on both kernel and VPP (proven red with import reverted). Note that OSPFv2 L3VPN DN-bit interop (`spec-ospf-ext-13-l3vpn-dn-bit.md`) runs against **BIRD**, not FRR.

## Files to Modify

Umbrella scope; detailed per-file lists live in each child spec:

- `internal/component/iface/register.go` and `config_apply.go` - Phase 2
- `internal/component/vpp/startupconf.go` - omit `linux_nl_plugin.so` when `fib-vpp` owns VPP routes (Phase 2)
- `internal/component/sysrib/route_view_output.go`, `sysrib.go`, `fibimport.go` - Phase 3 / FIB Track B
- `internal/plugins/fib/kernel/` and `internal/plugins/fib/vpp/` - Phase 3 / FIB Track B / Phase 8a
- `internal/plugins/firewall/nftables/` and `internal/plugins/firewall/vpp/` - Phase 3 / Phase 7
- `cmd/ze/hub/listener_migrate.go` and `internal/component/config/listener.go` - Phase 4
- `internal/core/vrfnet/` (new) - Phase 4

## Failure Routing

| Failure | Route To |
|---------|----------|
| Child gate red | Fix in the owning child spec |
| Behavior mismatch with umbrella decisions | Update the child, not the invariant |
| VPP `v26.06` behavior contradicts Option A assumption | Record in `spec-vrf-vpp-advanced.md` and keep verify-time refusal until resolved |

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-22 all demonstrated across child specs (Phases 1..9) and `spec-fib-nexthop-objects-vpp-metric.md` Track B
- [ ] Wiring Test table complete
- [ ] Backwards compatibility proven (AC-2)
- [ ] All child specs closed; learned summary written to `plan/learned/NNN-vrf-0-umbrella.md`
