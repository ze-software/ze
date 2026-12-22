# Spec: vrf-0 -- Network instances (`network { instance }`) as VRF architecture (Umbrella)

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Full VRF isolation is not yet offered; the August correction refuses the formerly silent schema-only leaf, so that old defect is not deferred again. |
| Depends | spec-bgp-netns.md |
| Phase | - |
| Updated | 2026-12-22 |

## Post-Compaction Recovery

**Re-read these after context compaction:**
1. This spec file (you're reading it now)
2. `.claude/rules/planning.md` -- workflow rules
3. `internal/core/rib/locrib/manager.go` -- the Loc-RIB (`RIB`), which Phase 2 makes one per table
4. `internal/component/sysrib/route_view_output.go` -- main-table-only publication gate (`routeViewValidateOutputEntry`)
5. `internal/component/iface/register.go` and `config_apply.go` -- shared interface component
6. `internal/plugins/fib/kernel/mplscontext_linux.go` -- MPLS priorities `1` and `2`
7. `internal/component/vpp/startupconf.go` -- VPP startup plugin list (`linux_nl_plugin.so`)
8. `internal/core/iprule/iprule.go` -- reserved table ranges (`VRFTables` `1000..1999`)
9. `deploy/kernel/runtime/` -- Ze kernel config and patches

## Task

Make `network { instance <name> { ... } }` Ze's first-class VRF abstraction across both the Linux kernel dataplane and the VPP dataplane (both post-release per `ai/META-DECISIONS.md`). Every shared dataplane and system component runs as **one network-instance-aware instance** with state keyed by table ID / instance name; only routing protocols (`bgp`, and `ospf` / `isis` where configured inside an instance) instantiate separately per network-instance (owner choice, 2026-12-21).

This umbrella supersedes both the earlier full-copy-per-VRF ("hub-of-hubs") model and the dropped November `netns <name> { ... }` wrapper (`spec-bgp-listen-netns.md`, marked `OBSOLETE` 2026-12-21 pending deletion per owner decision). `spec-bgp-netns.md` (`vpp.lcp.netns` default `""` host namespace) is **kept** and is a prerequisite for VPP management listeners.

Existing top-level config (`interface`, `bgp`, `ospf`, `static`, `firewall`, services without `network-instance`) belongs to the implicit `default` instance (internal table ID `254`, which is Linux `RT_TABLE_MAIN`, with no l3mdev device; on VPP, the IPv4/IPv6 table that `fib vpp table-id` names, 0 by default). Named instances are declared explicitly under `network { instance <name> { ... } }`.

### Design Decisions (agreed with owner)

| Decision | Detail |
|----------|--------|
| Shared components, per-instance protocols (owner choice, 2026-12-21) | One network-instance-aware copy of every shared component (`iface`, `locrib`, `sysrib`, `fib-kernel`, `fib-vpp`, `firewall`, `static`, `sysctl`, `policyroute`) with state keyed by `(tableID, ...)` or instance name; `locrib` does it with one Loc-RIB per table (C-1, 2026-12-22). Separate instances only for routing protocols (`bgp`, `ospf`, `isis`) using valid plugin identifiers without `:` colons (`bgp:<name>` is invalid) |
| Canonical config syntax (owner choice, 2026-12-21) | `network { instance <name> { table <id>; interface [ eth0.100 ... ]; bgp { ... }; ospf { ... }; isis { ... }; static { ... }; import { ... }; route-distinguisher ...; route-target { ... }; } }`. Interfaces stay VRF-free under top-level `interface { ... }` (stub `leaf vrf` deleted in Phase 3). Commit refuses any interface unit in more than one instance, reserved instance names `default`, `all`, and `lo`, any instance name longer than 15 bytes (Linux `IFNAMSIZ-1`), and any instance name colliding with a configured interface name |
| Single top-level `firewall` (owner choice, 2026-12-21) | Keep one top-level `firewall { ... }` block whose rules match on `network-instance` (`from { network-instance <name>; }`, `to { network-instance <name>; }`). No `firewall` block inside `network { instance }`. Because Linux switches forwarded packets' `iif` from `eth0.100` to `<instance>` as soon as Phase 3 enslaves the unit, Phase 3 refuses at verify any `firewall` rule matching an enslaved unit — **both exact interface names and wildcard patterns such as `eth0*`** — and Phase 7 lifts that refusal once `from/to { network-instance }` and VRF-aware `iif` handling land |
| Manual table IDs in `1000..1999` (owner choice, 2026-12-21) | Every non-default `network { instance }` requires an explicit manual `table <id>` inside Ze's already-reserved `iprule.VRFTables` range (`1000..1999`), which `routing { table }` already refuses. Deterministic for containers, collision-free with `PolicyRouteAutoTables` (`2000..2999`) and `IPsecSourceGuardTables` (`3000..3999`), and removes duplicate `routing { table }` entries |
| Services and outbound clients (owner choice, 2026-12-21) | Services stay under `environment { <service> { server <name> { ... } } }` using shared `zt:listener` with `leaf network-instance` (defaulting to `default`), allowing multiple IPs across different instances (even same IP+port in two instances). Outbound clients (`TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, `syslog`) carry `network-instance <name>;` per server/profile entry, defaulting to `default`, and dial via `internal/core/vrfnet` |
| Operational & mutating CLI naming (owner choice, 2026-12-21) | Both read and mutating commands use the instance-first form: `show network instance`, `show network instance <name> <command>`, `clear network instance <name> <command>`, and `request network instance <name> <command>` (e.g., clearing a BGP peer in `red` when `default` has the same peer address). Default instance keeps bare unwrapped commands (`show route`, `clear bgp peer ...`) |
| Drop `netns <name> { ... }` wrapper (owner choice, 2026-12-21) | `spec-bgp-listen-netns.md` is marked `OBSOLETE` (pending deletion). Linux `l3mdev` VRF devices (single netns) are the sole Linux backend. `spec-bgp-netns.md` (`vpp.lcp.netns` default `""` host namespace) is kept |
| Shared `locrib` + forked RPCs + `sysrib` + unambiguous wire `TableID` | Owned solely by `spec-vrf-2-route-tables.md` (Phase 2, decoupled from `spec-fib-nexthop-objects-vpp-metric.md`). `internal/core/rib/locrib/` holds **one Loc-RIB per table** in one table set (next row, C-1). The **forked-plugin route RPCs** (`pkg/plugin/rpc/types.go`: `RouteInstallEntry`, `RouteRemoveEntry`; `internal/component/plugin/server/dispatch_route.go`: `routeKey`, `applyRouteInstall`, `applyRouteRemove`, disconnect cleanup) AND `internal/component/sysrib/` (`prefixKey`, `routeViewValidateOutputEntry`) gain `TableID`. `RouteMetricsInput` and `InjectWireRouteInput` gain it in Phase 4 (C-2). BGP, OSPF, IS-IS, static, and connected routes carry their owning table ID, while RSVP-TE stays in `default` (`254`). Kernel routes of tables other than main are not imported before Phase 6 (C-4). One unambiguous wire encoding is used for both `TableID` and `NextHopTableID`: **`254` = `default` (main table)** and **`0` = missing/unset** (no extra boolean flags). **Add, update, AND withdraw all refuse `TableID == 0`**; `NextHopTableID == 0` inherits the owning route's `TableID`; `NextHopTableID == 254` explicitly resolves the next hop in `default` (`fib-vpp` maps `254` at its boundary to the VPP table that C-3 names). Ze's EventBus has **no** prefix matching: messages carry explicit `TableID`, never relying on topic-prefix subscriptions |
| Four choices of the Phase 2 design (owner choice, 2026-12-22; source: `spec-vrf-2-route-tables.md`, choices C-1 to C-4) | **C-1:** one Loc-RIB per table, not one store with a `(tableID, family.Family)` key. **C-2:** `inject-wire-route` and `route-metrics` carry a table in Phase 4, not in Phase 2. **C-3:** the main table (`254`) is the VPP table that `fib vpp table-id` names, 0 by default, not always VPP table `0`; a value in `1000..1999` is refused. **C-4:** kernel routes that other programs put in other tables are not imported before Phase 6. These replace what this table said before that date |
| Kernel config flags & `l3mdev` sysctls | Enable `CONFIG_NET_L3_MASTER_DEV=y`, `CONFIG_NET_VRF=y`, and `CONFIG_NF_CONNTRACK_ZONES=y` in `deploy/kernel/runtime/` (`kernel.config`, `kernel.require`, `runtime.config`, `runtime.require`). Enforce `net.ipv4.tcp_l3mdev_accept=0`, `udp_l3mdev_accept=0`, and `raw_l3mdev_accept=0` (Linux defaults `raw_l3mdev_accept` to `1`) via `sysctl` so same IP+port works and unbound raw sockets in `default` never receive `red`'s packets |
| Unified Linux `ip rule` priority layout | Applied **only when at least one non-default `network { instance }` is configured** (zero-instance routers keep `pref 0 lookup local`, MPLS `1`/`2`, and no 900-rule PBR cap untouched). **Phase 3 owns both live transitions** (`0 -> 1` and `1 -> 0`): transitions serialize inside `mplsContextState.mu` and delete each old selector before adding its replacement (because `ensureMPLSSelector` refuses a second rule for the same table, keeping a guard active fail-closed); deleting the last non-default instance restores `pref 0 lookup local` marked with `Protocol: unix.RTPROT_KERNEL` before deleting `pref 1001`/`1000` (make-before-break) and swaps MPLS rules back. Active layout: `pref 100..999`: `policyroute` ONLY (max 900 rules **only when >= 1 non-default instance exists**; nftables `fib daddr type != local` guard so PBR works **inside** non-default instances without stealing local router traffic); `pref 1000`: `lookup [l3mdev-table]`; `pref 1001`: `lookup local`; `pref 1010` / `1011`: MPLS `mplsContextPriority` / `mplsGuardPriority` (moved from `1` / `2` in `mplscontext_linux.go`, whose conflict check is updated to exempt **both** Ze's `pref 1000 l3mdev` rule **and** Linux's kernel-auto-created `pref 1000 l3mdev` rule, plus moved `pref 1001 lookup local`); `pref 1020..32765` (excl. `30000`): ordinary operator `routing { rule }` entries (strictly after `lookup local` and MPLS; verify refuses `< 1020` when any non-default instance exists); `pref 30000`: `IPsecSourceGuardPriority`; `pref 32766`: `lookup main`. Reserve `1000..1019` alongside `30000` in `ze-routing-table-conf.yang` |
| Linux unreachable default guard | Every non-default Linux VRF table holds high-metric `unreachable 0.0.0.0/0` and `unreachable ::/0` routes so lookup misses never fall through to `main` |
| Service socket binding | Per-socket `SO_BINDTODEVICE` via `internal/core/vrfnet/` (lands in Phase 3 before Phase 4 protocols). Missing `network-instance` is judged from config, never by probing a socket (VyOS T9559) |
| Full VyOS conntrack-zone fix (Phase 7) | On Linux: (1) original-direction-only `ct zone set <N>` in raw/prerouting so cross-instance replies match the original entry, (2) outgoing traffic zoning, and (3) a NAT chain preventing identical reply collisions from two instances. Helpers and `nf_conntrack_max` remain global under `system conntrack` |
| Single shared VPP daemon, FIB source, and `linux-nl` resolution | All instances share the single VPP supervisor and single `"ze-fib-vpp"` FIB source (never `fib_source_add` per instance; table-scoped stale sweep). In VPP `v26.06`, `linux_nl_plugin.so` has only three buffer/batching settings, so route copying cannot be turned off via config — and blindly omitting `linux_nl_plugin.so` loses local multicast acceptance (OSPF hellos) on mirrored ports. Phase 3 chooses between outranking `linux-nl`'s FIB source priority with `"ze-fib-vpp"` or omitting `linux_nl_plugin.so` and installing explicit local multicast punt/accept entries, wiring `startupconf.go` to the active FIB backend config |
| Static `next-table <instance>` & overlapping two-way rule (owner choice, 2026-12-21) | Native VPP table-lookup `FibPath` (`SwIfIndex = ~0`, zero next-hop, `FibPath.TableID = targetTable`, family from prefix) and Ze kernel `lwtunnel` patch (`deploy/kernel/runtime/patches/`, refused on stock distro kernels; no `ip rule` or `dev <vrf-dev>` workaround). Direct self-loops (`X -> X`) and exact-same-prefix cycles are refused at verify. **Overlapping two-way `next-table` routes** (e.g., `red` `0.0.0.0/0 -> default` + `default` `10.1.0.0/24 -> red`) are **allowed**, protected by the runtime recursion depth cap and mandatory non-deferrable bounce-drop safety tests on both backends |
| `interface cross-connect` (owner choice, 2026-12-21, Option A on VPP) | Dataplane-neutral `interface cross-connect <name>` (`ze:backend "kernel vpp"`, `list port` with `min-elements 2; max-elements 2;`, ports registered as `configured-interface` targets, atomic deletion; existing kernel-only `interface veth` untouched). Kernel lowers to `veth` (supporting VLANs, 3+-instance `bridge`, BGP). VPP lowers to `pipe` (`pipe_create` / `pipe_delete`, vendored in separate dep commit) for **untagged 2-instance L3 links** only; pinned `v26.06` `pipe` confirms `"we do not support the tagged traffic"`. VLANs, 3+-instance bridging, and BGP/LCP over `cross-connect` are refused at verify under `vpp` until Phase 9 (`spec-vrf-vpp-advanced.md`) |
| VPP management listeners | Require router-wide `vpp.lcp.enabled` true, `vpp.lcp.netns == ""` (`spec-bgp-netns.md`), `fib kernel` enabled for host return routes, and LCP-shadowed interfaces in the instance (extending `SetupLCPPair` to Ethernet + VLAN subinterfaces in Phase 3). Verify refuses otherwise |
| Bridge STP handling on VPP | Skip `BridgeSetSTP(..., false)` when `BridgeSTPUnreported` under `vpp`; refuse explicit `stp true` at verify under `vpp` |

### Exact-or-Reject Matrix on VPP

| Mechanism | Linux Kernel Behavior | VPP Equivalent or Verify-Time Refusal | Owning Phase / Spec |
|-----------|----------------------|----------------------------------------|---------------------|
| `nftables ct zone set`, per-instance `ct timeout`, `system conntrack` | Full VyOS fix (original-direction `ct zone`, outgoing zoning, reply-collision NAT chain); global helpers & `nf_conntrack_max` | Refused at verify under `vpp`; ordinary instances rely on the single top-level `firewall` resolving `from/to { network-instance <name> }` to the member VPP interfaces (`SwIfIndex` set) of that instance and attaching top-level ACLs on those interfaces (with `PERMIT_REFLECT` for stateful return traffic) | Phase 7 |
| NAT44-ED inside non-default `network { instance }` | Per-instance nftables NAT with conntrack zones | Refused at verify under `vpp` until Phase 9 multi-instance NAT44-ED design | Phase 7 refusal; Phase 9 (`spec-vrf-vpp-advanced.md`) |
| `SO_BINDTODEVICE` on host services, listeners, outbound clients | Binds to Linux l3mdev device (`default` binds nothing); `tcp/udp/raw_l3mdev_accept=0` | Supported when `vpp.lcp.enabled` is true, `vpp.lcp.netns == ""`, `fib kernel` is enabled, and instance has LCP-shadowed interfaces (including Ethernet); refused otherwise | Phase 3 (`spec-vrf.md`), Phase 4 (`spec-vrf-management-listeners.md`) |
| `policy route` (`then { network-instance }`) and `routing rule` | `ze_pr` mark (`fib daddr type != local`) + `ip rule` (`pref 100..999`) | Refused at verify under `vpp` (`Planes: ["kernel"]`) | Phase 4 |
| WireGuard `fwmark` table selection | `wgctrl` fwmark + `ip rule` | Refused at verify under `vpp`; VPP uses `sw_interface_set_table` + `WireguardPeer.TableID` | Phase 3 (`spec-vrf.md`) |
| Static `next-table <instance>` | Ze kernel `lwtunnel` patch (`deploy/kernel/runtime/patches/`); refused on stock kernels | Native VPP `FibPath` (`SwIfIndex = ~0`, zero next-hop, `FibPath.TableID = targetTable`); overlapping two-way allowed with depth cap + bounce-drop tests | Phase 3 / Phase 6 |
| `interface cross-connect` — untagged 2-instance link | Linux `veth` pair | VPP `pipe` pair (`pipe_create` / `pipe_delete`) | Phase 3 (`spec-vrf.md`) |
| `interface cross-connect` `vlan-id`, 3+-instance bridging, BGP/LCP across `cross-connect` | Supported natively on Linux | Refused at verify under `vpp` (`v26.06` `pipe` confirms `"we do not support the tagged traffic"`) | Phase 3 refusal; Phase 9 (`spec-vrf-vpp-advanced.md`) |
| `interface bridge` `stp true` | Linux bridge STP via sysfs | Refused at verify under `vpp`; `BridgeSetSTP(..., false)` skipped when `BridgeSTPUnreported` | Phase 3 (`spec-vrf.md`) |

### Unowned Features Matrix (Supported vs Refused in Non-Default Instances)

| Feature | Non-Default `network { instance }` Disposition | Owning Phase / Detail |
|---------|------------------------------------------------|-----------------------|
| **BFD** | Supported in Phase 4 | Rename existing `leaf vrf` in `internal/component/bfd/yang/ze-bfd-conf.yang` to `network-instance`; binds via `vrfnet` |
| **VRRP** | Refused at verify in non-default instances until designed | Needs per-instance socket binding + MAC/virtual-IP lifecycle |
| **DHCP server / client** | Refused at verify in non-default instances until designed | Needs `SO_BINDTODEVICE` on DHCP raw/UDP sockets and per-instance lease route table |
| **LDP** | Refused at verify in non-default instances (core/default only) | L3VPN PE uses LDP in `default` transport table (Phases 8a/8b) |
| **RSVP-TE** | Refused at verify in non-default instances (core/default only) | Transport tunnels live in `default` table (Phases 8a/8b) |
| **IPsec / IKE** | Refused at verify in non-default instances until designed | Needs per-instance IKE socket binding and XFRM `if_id` / table integration (`IPsecSourceGuardPriority = 30000` stays in `default`) |

### Child Specs (Unified Safe Phase 1..9 Roadmap)

Phase order guarantees **no routing protocol runs inside an instance before config delivery, shared route tables (`locrib` + `sysrib`), devices, rules, sysctls, and `vrfnet` all exist**.

| Phase | Spec | Scope | Depends |
|-------|------|-------|---------|
| 1 | `spec-vrf-1-config-delivery` (closed) | Core `network { instance <name> { table <1000..1999>; interface [ ... ]; } }` schema & `typedef network-instance-name` export (no stub protocol sub-blocks); reserved names (`default`, `all`, `lo`), <= 15-byte name & interface-collision validation; `show network instance` (implicit `default` row without `interfaces` column until Phase 3); plain operator-facing refusal of any named `network { instance }` until Phase 3. Nested list config delivery, list-nested `DataPlaneFeature` / selector walk (`dataplane_start_exclude.go` wildcard removal paths included), and `show`/`clear`/`request` per-instance dispatch live in Phase 4 | - |
| 2 | `spec-vrf-2-route-tables.md` | Sole owner of table-addressed route contract (decoupled from `spec-fib-nexthop-objects-vpp-metric.md`): one `internal/core/rib/locrib/` Loc-RIB per table, held in one table set, for BGP, OSPF, IS-IS, static, and connected routes (RSVP-TE stays in `default` `254`; kernel routes of the main table only, until Phase 6); **forked-plugin route RPCs** that install and remove routes (`pkg/plugin/rpc/types.go` + `internal/component/plugin/server/dispatch_route.go`; `inject-wire-route` and `route-metrics` wait for Phase 4); the main table on VPP is the table `fib vpp table-id` names; `internal/component/sysrib/` (`prefixKey`, relaxing `routeViewValidateOutputEntry` to accept `254` and the whole reserved range `1000..1999` so Phase 2's test-plugin tests pass before Phase 3); unambiguous wire `TableID` and `NextHopTableID` (`254` = `default`, `0` = missing/unset, no extra flags; **`TableID == 0` refused on add, update, AND withdraw**); per-`(table, prefix)` ownership in `fib-kernel` & `fib-vpp` (single `"ze-fib-vpp"` source, table-scoped sweep, `FibPath.TableID`); explicit table-tagged EventBus messages. Functional tests use a test plugin RPC (`test/plugin/fib-vrf-table.ci`, `test/vpp/vpp-fib-vrf-table.ci`); bounce-drop runtime tests belong solely to Phase 6 | Phase 1 |
| 3 | `spec-vrf.md` (proposed Linux half: `spec-vrf-3-linux-instances.md`, awaiting Thomas's answer; until he answers, `spec-vrf.md` owns the whole phase) | Devices, tables, sockets, and binding (lifts Phase 1 refusal on named `network { instance }`; adds live `interfaces` membership to `show network instance` covering both `default` and named instances): `internal/core/vrfnet/` (`SO_BINDTODEVICE`); delete stub `leaf vrf` / `unimplementedVRFValidator`; reserve `lo` beside `default` and `all`; `deploy/kernel/runtime/` flags (`CONFIG_NET_L3_MASTER_DEV`, `CONFIG_NET_VRF`, `CONFIG_NF_CONNTRACK_ZONES`) and `next-table` patch; `tcp/udp/raw_l3mdev_accept=0`; **both live `0 -> 1` and `1 -> 0` Linux FIB/MPLS rule transitions** (`100..999` PBR capped at 900 rules only when >= 1 non-default instance exists, `1000` `l3mdev`, `1001` `local`, `1010`/`1011` MPLS + conflict check exempting **both** Ze's and Linux's kernel-auto-created `1000` `l3mdev` rule + live swap inside `mplsContextState.mu`, `1020..32765` operator rules, `30000` IPsec; `1 -> 0` restores `pref 0` with `Protocol: unix.RTPROT_KERNEL`); unreachable defaults; IPv6 RA (`handleRouterDiscovered`, `handleRouterLost`, `handleLinkDownIPv6`, `handleLinkUpIPv6`) and PPPoE (`pppoe_native_write.go`) default routes shared with `spec-dhcp-learned-routes-table-and-next-hop.md`; **permanent verify refusal** for default-instance `ospf`/`isis`/`static`/`bfd` (incl. default BGP peer BFD interface bindings) naming an enslaved unit; verify refusals for firewall rules matching enslaved units (exact and wildcards such as `eth0*`) until Phase 7 AND for **unowned features (`VRRP`, `DHCP`, `LDP`, `RSVP-TE`, `IPsec` incl. local IP owned by an enslaved unit)**; update IPsec docs' `"never moves the local rule"` statements; VPP IPv4/IPv6 tables and **sole ownership of VPP teardown ordering**, multicast-safe `linux-nl`/`fib-vpp` resolution on `v26.06`, Ethernet `SetupLCPPair`, LCP mirroring (`vpp.lcp.netns == ""` + `fib kernel`), `BridgeSetSTP` fix, `interface cross-connect` (Option A) | Phase 2, `spec-bgp-netns.md` |
| 4 | `spec-vrf-4-protocols-and-services.md` + `spec-vrf-management-listeners.md` | **Nested list config delivery** to components AND **list-nested `DataPlaneFeature`/selector walk + `dataplane_start_exclude.go` wildcard (`"*"`) removal paths** (moved from Phase 1); per-instance routing protocols (`bgp`, `ospf`, `isis` using valid plugin names without `:`, augmenting `/ni:network/ni:instance` via YANG `import` + `grouping`/`uses`); `show`, `clear`, and `request network instance <name> <command>` handlers; the table of `inject-wire-route` and `route-metrics`; `show rib rpf` of an instance; shared `static`, `sysctl`, `policy route` (`then { network-instance }`), metrics labels (`network_instance="..."`); BFD `leaf vrf` -> `network-instance` rename; inbound `zt:listener` (`(network-instance, addr)` reload migration in `listener_migrate.go`); outbound clients (`TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, `syslog`) | Phase 3 |
| 5 | `spec-vrf-5-dynamic.md` | Runtime hot reload of running protocols/listeners, graceful BGP/IGP drain on instance deletion, and non-disruptive add/delete leaving `default` untouched (live Linux FIB/MPLS rule transitions and VPP teardown ordering live wholly in Phase 3) | Phase 4 |
| 6 | `spec-vrf-6-redistribution.md` | Lifts Phase 1 refusal on nested `import`; import of the kernel routes that other programs put in an instance's table; cross-instance EventBus leaking with per-family (IPv4/IPv6) import policy and wire `NextHopTableID` (`254` = `default`, `0` = inherit; no prefix matching); static `next-table` (self-loop & exact-same-prefix refused; overlapping two-way allowed with depth cap + mandatory bounce-drop tests); **routing half** of LNS Surfprotect return path (`next-table default`; stateful end-to-end completes in Phase 7) | Phase 4 |
| 7 | `spec-vrf-7-firewall-and-conntrack.md` | Single top-level `firewall { ... }` with `from/to { network-instance <name>; }`; Linux `iif` switch (`eth0.100` -> `red`) handling (lifts Phase 3 exact/wildcard verify refusal on enslaved units); full VyOS conntrack-zone fix (original-direction `ct zone`, outgoing zoning, reply-collision NAT chain); **completes end-to-end LNS Surfprotect return path**; VPP verify refusals for `ct zone`, `ct timeout`, `system conntrack`, and non-default NAT44-ED | Phase 4, Phase 6 |
| 8a | `spec-vrf-8a-l3vpn-dataplane.md` | MPLS L3VPN dataplane on kernel and VPP: Linux label-pop-into-VRF, `[transport, vpn]` label stacking, VPP per-instance `labelRoute.ipTableID` | Phase 4 |
| 8b | `spec-vrf-8b-l3vpn-pe.md` | Lifts Phase 1 refusal on `route-distinguisher`/`route-target`; RFC 4364 BGP/MPLS IP VPN PE control plane + FRR remote PE interop on kernel and VPP | Phase 6, Phase 8a |
| 9 | `spec-vrf-vpp-advanced.md` | Pinned VPP `v26.06` spike & implementation for deferred VPP items: VLANs on `cross-connect` (alternative primitive, `pipe` confirmed unsupported), 3+-instance bridging over `cross-connect`, BGP/LCP across `cross-connect`, per-instance VPP NAT44-ED | Phase 3, Phase 7 |

Note: `## Design documents` verdict tables are required when a spec moves from `skeleton` to `design` / `ready` via `/ze-spec`.

## Required Reading

### Architecture Docs
- [ ] `docs/features/interfaces.md` - interface management and `configured-interface` resolution
- [ ] `docs/architecture/core-design.md` - overall architecture and host-side `fib-kernel` beside `fib-vpp`
- [ ] `docs/architecture/rib/unified-locrib.md` - shared Loc-RIB before `sysrib`
- [ ] `docs/architecture/fib/fib-vpp-route-ownership.md` - single `"ze-fib-vpp"` FIB source
- [ ] `docs/architecture/firewall/fw-6-firewall-vpp.md` - VPP ACL tags and NAT44-ED
- [ ] `docs/research/vpp-deployment-reference.md` - pinned VPP `v26.06` and LCP
- [ ] `docs/architecture/cli/command-namespacing.md` - instance-first `show`/`clear`/`request network instance`
- [ ] `docs/architecture/mpls/mpls-kernel.md` - MPLS `mplsContextPriority` / `mplsGuardPriority`
- [ ] `docs/guide/ipsec.md` and `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - update `"never moves the local rule"` claims in Phase 3
- [ ] `docs/architecture/config/syntax.md` - listener conflict detection

### RFC Summaries
- [ ] `standards/rfc/short/rfc4364.md` - BGP/MPLS IP VPNs (L3VPN)
- [ ] `standards/rfc/short/rfc4271.md` - BGP-4

## Current Behavior (MANDATORY)

**Source files verified:**
- [x] `internal/core/rib/locrib/manager.go` (`RIB.families`, `familyShardsFor`) - keys shards by `family.Family` only, with no `tableID` / instance field; routes from different instances compete in the same `PathGroup` before `sysrib`.
- [x] `pkg/plugin/rpc/types.go` (`RouteInstallEntry`, `RouteRemoveEntry`, `RouteMetricsInput`, `InjectWireRouteInput`) and `internal/component/plugin/server/dispatch_route.go` (`routeKey`, `applyRouteInstall`, `applyRouteRemove`) - carry no `TableID`, so forked plugins (e.g., OSPF/IS-IS for `red`) drop routes into `default`.
- [x] `internal/component/sysrib/route_view_output.go` (`routeViewValidateOutputEntry`) - refuses any `TableID` other than `0` or `254`.
- [x] `internal/component/iface/register.go` (`handleRouterDiscovered`, `handleRouterLost`, `handleLinkDownIPv6`, `handleLinkUpIPv6`) and `internal/component/iface/pppoe_native_write.go` (`addNativeRoute`, `removeNativeRoute`) - install, remove, and re-metric IPv6 RA and PPPoE client IPv4 default routes with no table ID.
- [x] `internal/plugins/fib/kernel/mplscontext_linux.go` (`mplsContextPriority`, `mplsGuardPriority`, `ensureMPLSSelector`) - uses priorities `1` and `2`, refuses a second rule for the same table (`unix.EEXIST`), and exempts only `Priority == 0 && Table == RT_TABLE_LOCAL && Protocol == RTPROT_KERNEL`.
- [x] `internal/plugins/fib/kernel/nexthop_linux.go` (`buildRichRoute`) - sets `RTA_PRIORITY` from `routePriority(r.Distance, r.Metric)` (AD takes precedence over metric).
- [x] `internal/component/vpp/startupconf.go` (`buildStartupConf`) - unconditionally loads `linux_nl_plugin.so` when `vpp.lcp.enabled` is true; does not know whether `fib vpp` is configured.
- [x] `internal/component/iface/config_apply.go` (`applyConfigPass`) - calls `SetupLCPPair` only for `dummy` and `bond`; calls `BridgeSetSTP` whenever `BridgeSTPUnreported`.
- [x] `internal/plugins/firewall/vpp/backend_linux.go` (`nat44Enable`, `nat44AddDelOutputInterface`) - global NAT44-ED without per-instance isolation.
- [x] `cmd/ze/hub/listener_migrate.go` (`serviceChange`, `Reconfigurable`) - diffs only `oldAddr` vs `newAddr`.
- [x] `internal/component/bfd/yang/ze-bfd-conf.yang` - already carries `leaf vrf` (to rename to `network-instance`).
- [x] `internal/core/iprule/iprule.go` and `internal/core/routingtable/registry.go` (`ValidateTableID`) - reserve `1000..1999`, `2000..2999`, `3000..3999`.
- [x] `internal/component/ssh/yang/ze-ssh-conf.yang` and `internal/component/web/yang/ze-web-conf.yang` - named `list server` carrying `uses zt:listener`.

## LNS Surfprotect Return-Path Fix (Honest Constraint)

Ze's current subscriber routes carry only the prefix (no gateway or egress interface), so a plain control-plane leak from `default` into `surfprotect` cannot program a Linux route for return traffic yet. Therefore, the LNS return path uses:

1. `default`: `policy { route surfprotect { ... then { network-instance surfprotect; } } }` (running at `pref 100..999` with `fib daddr type != local`) steers outbound HTTP/HTTPS to `tun100` in `surfprotect` (`table 1001`).
2. `surfprotect`: static `next-table default` for subscriber pool prefixes (backed by Ze's kernel `lwtunnel` patch in `deploy/kernel/runtime/patches/`), OR a future subscriber route format carrying explicit interface + next-hop.
3. Top-level `firewall`: full VyOS conntrack-zone fix (original-direction `ct zone`, outgoing zoning, reply-collision NAT chain) so return packets match the original conntrack entry.

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| Shared `locrib` | `internal/core/rib/locrib/` | Single process-wide store keyed by `family.Family` only | Extends (Phase 2): the same store, one per table, held by a table set |
| System RIB & gate | `internal/component/sysrib/` | Single system RIB; refuses non-main `TableID` | Extends (Phase 2): accepts `254` and `1000..1999`, unambiguous wire `TableID` and `NextHopTableID` (`254` = `default`, `0` = missing/unset) |
| Config loader & verdict gate | `internal/component/config/` (`dataplane_verdict.go`, `backend_gate.go`, `dataplane_start_exclude.go`) | Does not walk inside list entries for `DataPlaneFeature` or nested components; start exclusion lacks `"*"` wildcard paths | Phase 1 adds core schema + plain named-instance refusal; Phase 4 adds nested component delivery, list-nested `DataPlaneFeature`/selector walk, and wildcard `"*"` start exclusion |
| `vrfnet` socket helper | `internal/core/vrfnet/` (new) | Absent | Added (Phase 3, before Phase 4 protocols) |
| MPLS rule priorities & conflict check | `internal/plugins/fib/kernel/mplscontext_linux.go` | Priorities `1` and `2`; conflict check exempts only `pref 0` kernel local | Moves (Phase 3) to `1010`/`1011` (when >= 1 non-default instance exists) and updates conflict check to exempt both Ze's and Linux's kernel-auto-created `1000` `l3mdev` rule plus moved `1001` `local` |
| VPP startup plugins | `internal/component/vpp/startupconf.go` | Loads `linux_nl_plugin.so` blindly | Extends (Phase 3): multicast-safe `linux-nl`/`fib-vpp` resolution on `v26.06` |
| VPP LCP default | `plan/post-release/features/spec-bgp-netns.md` | Changes `vpp.lcp.netns` default from `"dataplane"` to `""` | Prerequisite for Phase 3/4 VPP listeners |
| `firewall` | `internal/plugins/firewall/` | Single top-level ruleset | Extends (Phase 7): `from/to { network-instance }`, Linux `iif` handling, full VyOS conntrack fix |
| `bfd` | `internal/component/bfd/yang/ze-bfd-conf.yang` | Carries `leaf vrf` | Extends (Phase 4): rename to `network-instance` |
| `listener_migrate.go` | `cmd/ze/hub/listener_migrate.go` | Diffs `oldAddr`/`newAddr` only | Extends (Phase 4): keys/diffs by `(network-instance, addr)` |
| `spec-vrf-2-route-tables.md` | `plan/post-release/features/` | Absent | Phase 2 sole owner of table-addressed contract (`locrib`, forked RPCs, `sysrib`, per-table FIB ownership), decoupled from `spec-fib-nexthop-objects-vpp-metric.md` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Two `network { instance }` blocks with `bgp` configured | Shared single `iface`, `sysrib`, `fib`, `firewall`, `static`, `sysctl`, and one `locrib` table set with a Loc-RIB per table, serve both; two independent BGP instances run with valid plugin names (no `:`) |
| AC-2 | Phased refusals & Phase 4 nested delivery / verdict walk | Phase 1 refuses **any named `network { instance }`** with plain operator-facing wording until Phase 3 (premature protocol/redistribution/L3VPN blocks are refused at parse time because Phase 1 defines core `network/instance` only); Phase 4 delivers nested subtrees, walks list-nested `DataPlaneFeature`/selectors under `vpp`, and excludes mismatched nested features via `dataplane_start_exclude.go` wildcard `"*"` removal paths |
| AC-3 | Config with no non-default `network { instance }` block | Behaves identically to today (implicit `default` instance; `pref 0 lookup local`, MPLS `1`/`2`, and no 900-rule PBR cap untouched; Phase 3 owns both `0 -> 1` and `1 -> 0` live transitions, restoring `pref 0 lookup local` with `Protocol: unix.RTPROT_KERNEL` before deleting `pref 1001`/`1000` and swapping MPLS back cleanly under `mplsContextState.mu`) |
| AC-4 | `show` / `clear` / `request network instance red ...` | Dispatches to `red` (e.g., clearing a BGP peer in `red` leaves `default`'s identical peer untouched) |
| AC-5 | Same prefix `10.0.0.0/8` in `default` and `red` | Independent across BGP, OSPF, IS-IS, static, and connected routes (RSVP-TE stays in `default` `254`), both in-process and over forked-plugin route RPCs (`pkg/plugin/rpc/types.go`, `dispatch_route.go`), through the Loc-RIB of each table, `sysrib`, `fib-kernel`, and `fib-vpp` with zero collision; a kernel route that another program put in a table other than main is not imported before Phase 6, and is never announced as a main-table route; from Phase 6, one in `red`'s table is imported for `red` (`spec-vrf-6-redistribution.md` AC-5); **wire `TableID == 0` refused on add, update, AND withdraw** (`254` = `default`) |
| AC-6 | Instance name `default`, `all`, or `lo`, name > 15 bytes, colliding with an interface, table outside `1000..1999`, duplicated table, or unit in two instances | Refused at config verify and `ze config validate` |
| AC-7 | Linux overlapping IP, PBR inside `red`, MPLS `1010`/`1011`, operator `routing { rule }`, IPsec `30000` | All coexist cleanly under `pref 100..999` (PBR only, max 900 rules when >= 1 non-default instance exists) / `1000` / `1001` / `1010..1011` (live swap deletes old selector before adding new; conflict check exempts both Ze's and Linux's kernel-auto-created `1000` `l3mdev` rule plus `1001` `local`) / `1020..32765` (operator rules; `< 1020` refused) / `30000`; IPv6 RA (`handleRouterDiscovered`, `handleRouterLost`, `handleLinkDownIPv6`, `handleLinkUpIPv6`) and PPPoE (`pppoe_native_write.go`) defaults use owning instance table |
| AC-8 | Linux `l3mdev` socket sysctls | `tcp/udp/raw_l3mdev_accept=0` enforced; unbound raw socket in `default` receives no packets from `red` |
| AC-9 | Kernel config flags in `deploy/kernel/runtime/` | `CONFIG_NET_L3_MASTER_DEV=y`, `CONFIG_NET_VRF=y`, `CONFIG_NF_CONNTRACK_ZONES=y` enabled |
| AC-10 | Overlapping two-way `next-table` (`red` `0.0.0.0/0 -> default`, `default` `10.1.0.0/24 -> red`) | Accepted at verify (only self-loop and exact-same-prefix refused); unmatched bouncing packet drops cleanly at runtime depth cap on both VPP and Ze's patched kernel with zero panic, lockup, or hang |
| AC-11 | Single top-level `firewall` matching `network-instance` + full VyOS conntrack-zone fix | Phase 3 refuses firewall rules matching enslaved units (exact names and wildcards such as `eth0*`); Phase 7 lifts that refusal once `from/to { network-instance }` and Linux `iif` switch (`eth0.100` -> `red`) handling land; original-direction `ct zone`, outgoing zoning, and reply-collision NAT chain preserve cross-instance NAT/stateful traffic |
| AC-12 | Services bound to multiple IPs across instances + reload moving `0.0.0.0:2222` to `mgmt` | Accepted without conflict; reload diffs `(network-instance, addr)` and rolls back on failure; missing instance refused from config |
| AC-13 | Outbound clients (`TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, `syslog`) & `BFD` | Dial via `vrfnet` using `network-instance` (BFD renames `leaf vrf`); unimplemented features (`VRRP`, `DHCP`, `LDP`, `RSVP-TE`, `IPsec` incl. local IP owned by an enslaved unit) refused at verify on enslaved units starting in Phase 3 (`spec-vrf.md`); default-instance `ospf`/`isis`/`static`/`bfd` (incl. default BGP peer BFD interface bindings) naming an enslaved unit permanently refused starting in Phase 3 |
| AC-14 | VPP `linux-nl` multicast safety, `vpp.lcp.netns == ""`, and `fib kernel` check | `fib-vpp` routes never overridden while local multicast (OSPF hellos) still arrives; VPP listeners refuse if `vpp.lcp.netns != ""` or `fib kernel` is missing |
| AC-15 | `interface cross-connect` (`port` x 2) on `kernel` and `vpp` | Kernel supports VLANs, 3+-instance `bridge`, BGP; VPP supports untagged 2-instance `pipe` and refuses VLANs (`v26.06` confirmed unsupported), 3+-instance bridging, and BGP/LCP until Phase 9 |
| AC-16 | Cross-instance control-plane leak (`default` -> `red`) | Wire `NextHopTableID = 254` resolves next hop in `default` (`fib-vpp` maps `254` to the VPP table `fib vpp table-id` names, 0 by default); `NextHopTableID = 0` inherits owning `TableID`; explicit table-tagged EventBus messages (no prefix matching) |
| AC-17 | MPLS L3VPN (Phases 8a/8b) | Linux pop-into-VRF, `[transport, vpn]` label stacking, VPP per-instance `labelRoute.ipTableID`, FRR remote PE interop |
| AC-18 | Phase 9 (`spec-vrf-vpp-advanced.md`) | Each deferred VPP `v26.06` refusal lifted only after its functional test passes |
| AC-19 | LNS Surfprotect return path | Outbound subscriber traffic steered by `policy route` (`pref 100..999`) to `tun100` in `surfprotect` (`1001`), and return traffic routed back to `default` via `next-table default` on Ze's patched kernel with full VyOS conntrack-zone fix keeping stateful/NAT flows intact |
| AC-20 | Adding or deleting a non-default `network { instance }` on a running router | Leaves `default`'s routes, `iface` backend, and top-level `firewall` rules untouched (zero deleted `default` routes, closed backend, or replaced rules) |

## TDD Test Plan

### Functional Tests (real Ze directories)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-basic` | `test/plugin/ni-basic.ci` | Nested delivery, `DataPlaneFeature` walk, shared components, per-instance BGP | |
| `ni-cli` | `test/plugin/ni-cli.ci` | `show`, `clear`, and `request network instance red ...` (same peer IP in `default` and `red`) | |
| `ni-dynamic` | `test/plugin/ni-dynamic.ci` | Runtime add/delete leaves `default`'s routes, interfaces, and firewall intact | |
| `ni-lns-return` | `test/plugin/ni-lns-return.ci` | LNS Surfprotect return path (`next-table default`) + full VyOS conntrack-zone fix (`option=needs-linux`) | |
| `ni-rule-order` | `test/plugin/ni-rule-order.ci` | Overlapping IP, PBR inside `red`, MPLS `1010`/`1011` + conflict check, operator rule floor `1020`, IPsec `30000`, `raw_l3mdev_accept=0` (`option=needs-linux`) | |
| `ni-leak-isolation` | `test/plugin/ni-leak-isolation.ci` | Cross-instance IPv4/IPv6 leak (`default` -> `red` via `NextHopTableID = 254`) + unreachable default (`option=needs-linux`) | |
| `ni-next-table-bounce-drop` | `test/plugin/ni-next-table-bounce-drop.ci` | Mandatory non-deferrable: overlapping two-way `next-table` drops unmatched bouncing packet at depth cap on Ze's patched kernel (`option=needs-linux`) | |
| `ni-firewall-iif` | `test/firewall/ni-firewall-iif.ci` | Top-level `firewall` matching `network-instance`, Linux `iif` switch handling, reply-collision NAT chain | |
| `ni-cross-connect` | `test/plugin/ni-cross-connect.ci` | Kernel `interface cross-connect` (2-instance, VLAN-multiplexed, 3-instance `bridge`, `option=needs-linux`) | |
| `vpp-ni-table-isolation` | `test/vpp/vpp-ni-table-isolation.ci` | VPP IPv4/IPv6 tables, single `"ze-fib-vpp"` source, multicast-safe `linux-nl`/`fib-vpp` | |
| `vpp-ni-leak-next-table` | `test/vpp/vpp-ni-leak-next-table.ci` | VPP cross-instance leak (`NextHopTableID = 254`) and static `next-table` | |
| `vpp-next-table-bounce-drop` | `test/vpp/vpp-next-table-bounce-drop.ci` | Mandatory non-deferrable: overlapping two-way `next-table` drops unmatched bouncing packet at VPP depth cap | |
| `vpp-ni-pipe-stitching` | `test/vpp/vpp-ni-pipe-stitching.ci` | Untagged 2-instance VPP `pipe` + Option A verify refusals | |
| `vpp-ni-lcp-services` | `test/vpp/vpp-ni-lcp-services.ci` | VPP Ethernet LCP (`vpp.lcp.netns == ""`, `fib kernel` enabled) and refusals when missing | |

### Interop Tests
Phase 6 / Phase 8b run FRR remote PE interop on kernel and VPP (proven red with import reverted). OSPFv2 DN-bit interop (`spec-ospf-ext-13-l3vpn-dn-bit.md`) runs against **BIRD** (external Type 5 DN bit only; Type 3/7 and VPN Route Tag in unit / Ze-to-Ze tests).

## Files to Modify
- `internal/component/config/` (`validate_sections.go` in Phase 1; nested component delivery loader, `dataplane_verdict.go`, `backend_gate.go`, `dataplane_start_exclude.go` in Phase 4)
- `internal/core/rib/locrib/` (a table set holding one `RIB` per table), `pkg/plugin/rpc/types.go`, `internal/component/plugin/server/dispatch_route.go`, and `internal/component/sysrib/` (`route_view_output.go`, `sysrib.go`, `fibimport.go`, `internal/component/sysrib/events/events.go`) - Phase 2 (`spec-vrf-2-route-tables.md`)
- `internal/core/vrfnet/` (new), `internal/component/iface/` (incl. `register.go` IPv6 RA handlers and `pppoe_native_write.go` shared with `spec-dhcp-learned-routes-table-and-next-hop.md`), `internal/component/vpp/startupconf.go`, `internal/plugins/fib/kernel/mplscontext_linux.go` (priorities, conflict check, live swap), `internal/plugins/routingtable/yang/ze-routing-table-conf.yang`, `docs/guide/ipsec.md`, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `deploy/kernel/runtime/` - Phase 3
- `internal/component/bfd/yang/ze-bfd-conf.yang`, `cmd/ze/hub/listener_migrate.go`, `internal/component/config/listener.go` - Phase 4
- `internal/plugins/firewall/` - Phase 7

## Checklist
- [ ] All 20 ACs demonstrated across Phases 1..9 (`spec-vrf-2-route-tables.md` owns Phase 2)
- [ ] `spec-bgp-listen-netns.md` deleted (`OBSOLETE` marked 2026-12-21; pending deletion); `spec-bgp-netns.md` retained
- [ ] Mandatory non-deferrable bounce-drop tests pass on both Ze's patched kernel and VPP
- [ ] `## Design documents` completed on each spec before promotion to `ready`
