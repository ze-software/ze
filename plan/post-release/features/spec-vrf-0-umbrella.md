# Spec: vrf-0 -- Network instances (`network { instance }`) as VRF architecture (Umbrella)

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Full VRF isolation is not yet offered; the August correction refuses the formerly silent schema-only leaf, so that old defect is not deferred again. |
| Depends | spec-bgp-netns |
| Phase | - |
| Updated | 2026-12-29 |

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

Make `network { instance <name> { ... } }` Ze's first-class VRF abstraction across both the Linux kernel dataplane and the VPP dataplane (both post-release per `ai/META-DECISIONS.md`). Every shared dataplane, system, and Ze built-in routing plugin runs as **one network-instance-aware process** serving all configured network instances (Option B2, owner choice, 2026-12-25, `plan/records/ruling-vrf-single-process-protocols.md`, superseding the 2026-12-21 per-instance protocol-copy choice): one multi-VRF BGP `Reactor`, one `bgp-rib`, shared `bgp-rpki` and `bgp-filter-irr` caches, and single VRF-aware `ospf` and `isis` processes, with explicit `bus { endpoint <name> { network-instance <vrf>; } }` scoping for unmodified external plugins and ExaBGP scripts.

This umbrella supersedes both the earlier full-copy-per-VRF ("hub-of-hubs") model and the dropped November `netns <name> { ... }` wrapper (`spec-bgp-listen-netns.md`, marked `OBSOLETE` 2026-12-21 pending deletion per owner decision). `spec-bgp-netns` (`vpp.lcp.netns` default `""` host namespace) is **kept** and is a prerequisite for VPP management listeners.

Existing top-level config (`interface`, `bgp`, `ospf`, `static`, `firewall`, services without `network-instance`) belongs to the implicit `default` instance (internal table ID `254`, which is Linux `RT_TABLE_MAIN`, with no l3mdev device; on VPP, the IPv4/IPv6 table that `fib vpp table-id` names, 0 by default). Named instances are declared explicitly under `network { instance <name> { ... } }`.

### Design Decisions (agreed with owner)

| Decision | Detail |
|----------|--------|
| Single VRF-aware process per Ze plugin — Option B2 (owner choice, 2026-12-25, `plan/records/ruling-vrf-single-process-protocols.md`, superseding 2026-12-21 "Shared components, per-instance protocols") | One network-instance-aware running process for every Ze built-in component and routing plugin (`iface`, `locrib`, `sysrib`, `fib-kernel`, `fib-vpp`, `firewall`, `static`, `bfd`, `sysctl`, `policyroute`, `redistribute`, `bgp`, `bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`, `bgp-role`, `bgp-rs`, `bgp-rr`, `bgp-filter-*`, `bgp-hostname`, `bgp-softver`, `bgp-llnh`, `bgp-route-refresh`, `ospf`, `isis`) with state keyed by `(tableID, ...)` or instance name; `locrib` does it with one Loc-RIB per table (C-1, 2026-12-22). Inside `bgp`, one multi-VRF `Reactor` manages peers and listeners keyed by `(network-instance, address)`; one `bgp-rib` holds `default` (including VPNv4/VPNv6/EVPN) alongside per-VRF tables for direct in-memory Route-Target import/export; `bgp-rpki` shares one VRP/ASPA cache and RTR session group across VRFs and `bgp-filter-irr` shares one compiled dataset cache and `statestore` interest key across VRFs. No `(instance, name)` plugin copies and no `declares-only` default copies; unmodified external plugins and ExaBGP scripts run in a named VRF via an explicit bus endpoint (`bus { endpoint <name> { network-instance <vrf>; } }`) |
| Canonical config syntax (owner choice, 2026-12-21) | `network { instance <name> { table <id>; interface [ eth0.100 ... ]; bgp { ... }; ospf { ... }; isis { ... }; static { ... }; import { ... }; route-distinguisher ...; route-target { ... }; } }`. Interfaces stay VRF-free under top-level `interface { ... }` (stub `leaf vrf` deleted in Phase 3). Commit refuses any interface unit in more than one instance, reserved instance names `default`, `all`, and `lo`, any instance name longer than 15 bytes (Linux `IFNAMSIZ-1`), and any instance name colliding with a configured interface name |
| Single top-level `firewall` (owner choice, 2026-12-21) | Keep one top-level `firewall { ... }` block whose rules match on `network-instance` (`from { network-instance <name>; }`, `to { network-instance <name>; }`). No `firewall` block inside `network { instance }`. Because Linux switches forwarded packets' `iif` from `eth0.100` to `<instance>` as soon as Phase 3 enslaves the unit, Phase 3 refuses at verify any `firewall` rule matching an enslaved unit — **both exact interface names and wildcard patterns such as `eth0*`** — and Phase 7 lifts that refusal once `from/to { network-instance }` and VRF-aware `iif` handling land |
| Manual table IDs in `1000..1999` (owner choice, 2026-12-21) | Every non-default `network { instance }` requires an explicit manual `table <id>` inside Ze's already-reserved `iprule.VRFTables` range (`1000..1999`), which `routing { table }` already refuses. Deterministic for containers, collision-free with `PolicyRouteAutoTables` (`2000..2999`) and `IPsecSourceGuardTables` (`3000..3999`), and removes duplicate `routing { table }` entries |
| Services and outbound clients (owner choice, 2026-12-21) | Services stay under `environment { <service> { server <name> { ... } } }` using shared `zt:listener` with `leaf network-instance` (defaulting to `default`), allowing multiple IPs across different instances (even same IP+port in two instances). Outbound clients (`TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, `syslog`) carry `network-instance <name>;` per server/profile entry, defaulting to `default`, and dial via `internal/core/vrfnet` |
| Operational & mutating CLI naming (owner choice, 2026-12-21) | Both read and mutating commands use the instance-first form: `show network instance`, `show network instance <name> <command>`, `clear network instance <name> <command>`, and `request network instance <name> <command>` (e.g., clearing a BGP peer in `red` when `default` has the same peer address). Default instance keeps bare unwrapped commands (`show route`, `clear bgp peer ...`) |
| Drop `netns <name> { ... }` wrapper (owner choice, 2026-12-21) | `spec-bgp-listen-netns.md` is marked `OBSOLETE` (pending deletion). Linux `l3mdev` VRF devices (single netns) are the sole Linux backend. `spec-bgp-netns` (`vpp.lcp.netns` default `""` host namespace) is kept |
| Shared `locrib` + forked RPCs + `sysrib` + unambiguous wire `TableID` | Owned solely by `spec-vrf-2-route-tables` (Phase 2, decoupled from `spec-fib-nexthop-objects-vpp-metric.md`). `internal/core/rib/locrib/` holds **one Loc-RIB per table** in one table set (next row, C-1). The **forked-plugin route RPCs** (`pkg/plugin/rpc/types.go`: `RouteInstallEntry`, `RouteRemoveEntry`; `internal/component/plugin/server/dispatch_route.go`: `routeKey`, `applyRouteInstall`, `applyRouteRemove`, disconnect cleanup) AND `internal/component/sysrib/` (`prefixKey`, `routeViewValidateOutputEntry`) gain `TableID`. `RouteMetricsInput` and `InjectWireRouteInput` gain it in Phase 4 (C-2). BGP, OSPF, IS-IS, static, and connected routes carry their owning table ID, while RSVP-TE stays in `default` (`254`). Kernel routes of tables other than main are not imported before Phase 6 (C-4). One unambiguous wire encoding is used for both `TableID` and `NextHopTableID`: **`254` = `default` (main table)** and **`0` = missing/unset** (no extra boolean flags). **Add, update, AND withdraw all refuse `TableID == 0`**; `NextHopTableID == 0` inherits the owning route's `TableID`; `NextHopTableID == 254` explicitly resolves the next hop in `default` (`fib-vpp` maps `254` at its boundary to the VPP table that C-3 names). Ze's EventBus has **no** prefix matching: messages carry explicit `TableID`, never relying on topic-prefix subscriptions |
| Four choices of the Phase 2 design (owner choice, 2026-12-22; source: `spec-vrf-2-route-tables`, choices C-1 to C-4) | **C-1:** one Loc-RIB per table, not one store with a `(tableID, family.Family)` key. **C-2:** `inject-wire-route` and `route-metrics` carry a table in Phase 4, not in Phase 2. **C-3:** the main table (`254`) is the VPP table that `fib vpp table-id` names, 0 by default, not always VPP table `0`; a value in `1000..1999` is refused. **C-4:** kernel routes that other programs put in other tables are not imported before Phase 6. These replace what this table said before that date |
| Kernel config flags & `l3mdev` sysctls | Enable `CONFIG_NET_L3_MASTER_DEV=y`, `CONFIG_NET_VRF=y`, and `CONFIG_NF_CONNTRACK_ZONES=y` in `deploy/kernel/runtime/` (`kernel.config`, `kernel.require`, `runtime.config`, `runtime.require`). With a named instance in the config, enforce `net.ipv4.tcp_l3mdev_accept=0`, `udp_l3mdev_accept=0`, and `raw_l3mdev_accept=0` (Linux defaults `raw_l3mdev_accept` to `1`) via `sysctl` so same IP+port works and unbound raw sockets in `default` never receive `red`'s packets |
| One fixed Linux `ip rule` layout on every router (owner choice, 2026-12-22; source: `spec-vrf-3-linux-instances.md`, choice C-4) | The layout is the same with and without a named instance, and only the rule for the local table moves. `pref 0` without an instance, `1001` with one: `lookup local`. `100..999`: `policyroute` for the members of instances, at most 900 rules, one for each mark, with the guard of the next row; empty on a router with no member. `1000`: `lookup [l3mdev-table]`, absent when no VRF device exists. `1010` / `1011`: the MPLS selector and guard, today at `1` / `2`. `1100..9999` and `20000..32765` without `30000`: operator `routing { rule }` entries. `10000..19999`: `policyroute` for the default instance, at most 10,000 rules, one for each mark, with no guard, because they come after `lookup local`. `30000`: `IPsecSourceGuardPriority`. `32766`: `lookup main`. Every router refuses an operator rule at `1..1099`, `10000..19999` or `30000`. The interface component moves the local rule in Phase 3: with the first instance it adds the rule at `1001` and then deletes the one at `0`; with the last one it adds the rule at `0`, marked `Protocol: unix.RTPROT_KERNEL`, and deletes those at `1001` and `1000` once the device is gone. No rule of MPLS, of a policy or of the operator moves with an instance |
| Guard of policy routing on a member (owner choice, 2026-12-22; source: `spec-vrf-3-linux-instances.md`, choice C-2) | A marking rule on a member leaves the packets for the router alone. It reads two nftables sets of `ze_pr` for each instance, one for IPv4 and one for IPv6, which hold the addresses of all members of that instance. `fib daddr type` is used nowhere: before Linux v6.16 it finds only the addresses of the default instance, and Debian 13 ships v6.12 |
| Linux unreachable default guard | Every non-default Linux VRF table holds high-metric `unreachable 0.0.0.0/0` and `unreachable ::/0` routes so lookup misses never fall through to `main` |
| Service socket binding | Per-socket `SO_BINDTODEVICE` via `internal/core/vrfnet/` (lands in Phase 3 before Phase 4 protocols). Missing `network-instance` is judged from config, never by probing a socket (VyOS T9559) |
| Full VyOS conntrack-zone fix (Phase 7) | On Linux: (1) original-direction-only `ct zone set <N>` in raw/prerouting so cross-instance replies match the original entry, (2) outgoing traffic zoning, and (3) a NAT chain preventing identical reply collisions from two instances. Helpers and `nf_conntrack_max` remain global under `system conntrack` |
| Single shared VPP daemon, FIB source, and `linux-nl` resolution | All instances share the single VPP supervisor and single `"ze-fib-vpp"` FIB source (never `fib_source_add` per instance; table-scoped stale sweep). In VPP `v26.06`, `linux_nl_plugin.so` has only three buffer/batching settings, so route copying cannot be turned off via config — and blindly omitting `linux_nl_plugin.so` loses local multicast acceptance (OSPF hellos) on mirrored ports. Phase 3 chooses between outranking `linux-nl`'s FIB source priority with `"ze-fib-vpp"` or omitting `linux_nl_plugin.so` and installing explicit local multicast punt/accept entries, wiring `startupconf.go` to the active FIB backend config |
| Static `next-table <instance>` & overlapping two-way rule (owner choice, 2026-12-21) | Native VPP table-lookup `FibPath` (`SwIfIndex = ~0`, zero next-hop, `FibPath.TableID = targetTable`, family from prefix) and Ze kernel `lwtunnel` patch (`deploy/kernel/runtime/patches/`, refused on stock distro kernels; no `ip rule` or `dev <vrf-dev>` workaround). Phase 6 owns the patch, because it is the first phase with a user for it (owner choice, 2026-12-22; `spec-vrf-3-linux-instances.md`, choice C-1). Direct self-loops (`X -> X`) and exact-same-prefix cycles are refused at verify. **Overlapping two-way `next-table` routes** (e.g., `red` `0.0.0.0/0 -> default` + `default` `10.1.0.0/24 -> red`) are **allowed**, protected by the runtime recursion depth cap and mandatory non-deferrable bounce-drop safety tests on both backends |
| `interface cross-connect` (owner choice, 2026-12-21, Option A on VPP) | Dataplane-neutral `interface cross-connect <name>` (`ze:backend "kernel vpp"`, `list port` with `min-elements 2; max-elements 2;`, ports registered as `configured-interface` targets, atomic deletion; existing kernel-only `interface veth` untouched). Kernel lowers to `veth` (supporting VLANs, 3+-instance `bridge`, BGP). VPP lowers to `pipe` (`pipe_create` / `pipe_delete`) for untagged 2-instance L3 links and per-VLAN `pipe` pairs for `vlan-id` units (`qos-map` refused), supports 3+-instance `bridge` domains with MAC learning (`list bridge` `kernel vpp`), and supports BGP/LCP over unbridged `cross-connect` ports via BVI promotion (`spec-vrf-vpp-advanced` (closed)) |
| VPP management listeners | Require router-wide `vpp.lcp.enabled` true, `vpp.lcp.netns == ""` (`spec-bgp-netns`), `fib kernel` enabled for host return routes, and LCP-shadowed interfaces in the instance (extending `SetupLCPPair` to Ethernet + VLAN subinterfaces in Phase 3). Verify refuses otherwise |
| Bridge STP handling on VPP | Skip `BridgeSetSTP(..., false)` when `BridgeSTPUnreported` under `vpp`; refuse explicit `stp true` at verify under `vpp` |

### Exact-or-Reject Matrix on VPP

| Mechanism | Linux Kernel Behavior | VPP Equivalent or Verify-Time Refusal | Owning Phase / Spec |
|-----------|----------------------|----------------------------------------|---------------------|
| `nftables ct zone set`, per-instance `ct timeout`, `system conntrack` | Full VyOS fix (original-direction `ct zone`, outgoing zoning, reply-collision NAT chain); global helpers & `nf_conntrack_max` | Refused at verify under `vpp`; ordinary instances rely on the single top-level `firewall` resolving `from/to { network-instance <name> }` to the member VPP interfaces (`SwIfIndex` set) of that instance and attaching top-level ACLs on those interfaces (with `PERMIT_REFLECT` for stateful return traffic) | Phase 7 |
| NAT44-ED inside non-default `network { instance }` | Per-instance nftables NAT with conntrack zones | Per-instance `Nat44EdAddDelVrfTable` / `Nat44EdAddDelVrfRoute` and VRF-scoped pools/mappings (`VrfID` `0` and `1000..1999`, reactive per-VRF `masquerade`) | Phase 7 refusal lifted in Phase 9 (`spec-vrf-vpp-advanced` (closed)) |
| `SO_BINDTODEVICE` on host services, listeners, outbound clients | Binds to Linux l3mdev device (`default` binds nothing); `tcp/udp/raw_l3mdev_accept=0` | Supported when `vpp.lcp.enabled` is true, `vpp.lcp.netns == ""`, `fib kernel` is enabled, and instance has LCP-shadowed interfaces (including Ethernet); refused otherwise | Phase 3 (`spec-vrf.md`), Phase 4 (`spec-vrf-management-listeners`, closed) |
| `policy route` (`then { network-instance }`) and `routing rule` | `ze_pr` mark + `ip rule`: `pref 10000..19999` for a policy of the default instance, with no guard, and `pref 100..999` for a policy on a member, whose guard reads the sets of the instance's addresses | Refused at verify under `vpp` (`Planes: ["kernel"]`) | Phase 3 (`spec-vrf-3-linux-instances.md`) for the priorities, the guard and policies on members; Phase 6 (`spec-vrf-6-redistribution`, closed) for `then { network-instance }` |
| WireGuard `fwmark` table selection | `wgctrl` fwmark + `ip rule`; every router refuses a `fwmark` in `0x50000..0x5FFFF` or `0x5a000000..0x5a00ffff`, the marks of policy routing and the MPLS bypass | Refused at verify under `vpp`; VPP uses `sw_interface_set_table` + `WireguardPeer.TableID` | Phase 3 (`spec-vrf-3-linux-instances.md` for Linux, `spec-vrf.md` for VPP) |
| Static `next-table <instance>` | Ze kernel `lwtunnel` patch (`deploy/kernel/runtime/patches/`); refused on stock kernels | Native VPP `FibPath` (`SwIfIndex = ~0`, zero next-hop, `FibPath.TableID = targetTable`); overlapping two-way allowed with depth cap + bounce-drop tests | Phase 6 (`spec-vrf-6-redistribution`, closed) |
| `interface cross-connect` — untagged 2-instance link | Linux `veth` pair | VPP `pipe` pair (`pipe_create` / `pipe_delete`) | Phase 3 (`spec-vrf-3-linux-instances.md` for Linux, `spec-vrf.md` for VPP) |
| `interface cross-connect` `vlan-id`, 3+-instance bridging, BGP/LCP across `cross-connect` | Supported natively on Linux | Supported via dedicated per-VLAN `pipe` pairs, VPP `bridge` (`Learn: true` + BVI + `UserInstance >= 1` pipe MACs), and BVI-promoted LCP TAPs on unbridged ports (`qos-map` on VLANs and `bridge stp true` stay refused) | Phase 3 refusal lifted in Phase 9 (`spec-vrf-vpp-advanced` (closed)) |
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
| 1 | `spec-vrf-1-config-delivery` (closed, `dfc44e5e9e`) | Core `network { instance <name> { table <1000..1999>; interface [ ... ]; } }` schema & `typedef network-instance-name` export (no stub protocol sub-blocks); reserved names (`default`, `all`, `lo`), <= 15-byte name & interface-collision validation; `show network instance` (implicit `default` row without `interfaces` column until Phase 3); plain operator-facing refusal of any named `network { instance }` until Phase 3. Nested list config delivery, list-nested `DataPlaneFeature` / selector walk, and `show`/`clear`/`request` per-instance dispatch live in Phase 4 | - |
| 2 | `spec-vrf-2-route-tables` (closed, `c9846213cc`) | Sole owner of table-addressed route contract (decoupled from `spec-fib-nexthop-objects-vpp-metric` (closed)): one `internal/core/rib/locrib/` Loc-RIB per table, held in one table set, for BGP, OSPF, IS-IS, static, and connected routes (RSVP-TE stays in `default` `254`; kernel routes of the main table only, until Phase 6); **forked-plugin route RPCs** that install and remove routes (`pkg/plugin/rpc/types.go` + `internal/component/plugin/server/dispatch_route.go`; `inject-wire-route` and `route-metrics` wait for Phase 4); the main table on VPP is the table `fib vpp table-id` names; `internal/component/sysrib/` (`prefixKey`, relaxing `routeViewValidateOutputEntry` to accept `254` and the whole reserved range `1000..1999` so Phase 2's test-plugin tests pass before Phase 3); unambiguous wire `TableID` and `NextHopTableID` (`254` = `default`, `0` = missing/unset, no extra flags; **`TableID == 0` refused on add, update, AND withdraw**); per-`(table, prefix)` ownership in `fib-kernel` & `fib-vpp` (single `"ze-fib-vpp"` source, table-scoped sweep, `FibPath.TableID`); explicit table-tagged EventBus messages. Functional tests use a test plugin RPC (`test/plugin/fib-vrf-table.ci`, `test/vpp/vpp-fib-vrf-table.ci`); bounce-drop runtime tests belong solely to Phase 6 | Phase 1 |
| 3, Linux half (first; owner choice, 2026-12-22, C-1 of the spec) | `spec-vrf-3-linux-instances` (closed, `be3b026896`) | Devices, tables, sockets, and binding on Linux (lifts Phase 1 refusal on named `network { instance }` for the kernel data plane; adds live `interfaces` membership to `show network instance` covering both `default` and named instances): `internal/core/vrfnet/` (`SO_BINDTODEVICE`); delete stub `leaf vrf` / `unimplementedVRFValidator`; reserve `lo` beside `default` and `all`; `deploy/kernel/runtime/` flags (`CONFIG_NET_L3_MASTER_DEV`, `CONFIG_NET_VRF`, `CONFIG_NF_CONNTRACK_ZONES`); `tcp/udp/raw_l3mdev_accept=0` with an instance; **the one rule layout of every router** (row "One fixed Linux `ip rule` layout" above) with the move of the local rule between `0` and `1001`, and an MPLS conflict check that accepts the `l3mdev` rule at `1000`, whoever added it, and `local` at `0` or `1001`; the guard sets of policies on members, whose one test also runs in a Debian 13 guest (C-3); unreachable defaults; IPv6 RA (`handleRouterDiscovered`, `handleRouterLost`, `handleLinkDownIPv6`, `handleLinkUpIPv6`) and PPPoE (`pppoe_native_write.go`) default routes shared with `spec-dhcp-learned-routes-table-and-next-hop.md`; **permanent verify refusal** for default-instance `ospf`/`isis`/`static`/`bfd` (incl. default BGP peer BFD interface bindings) naming an enslaved unit; verify refusals for firewall rules matching enslaved units (exact and wildcards such as `eth0*`) until Phase 7 AND for **unowned features (`VRRP`, `DHCP`, `LDP`, `RSVP-TE`, `IPsec` incl. local IP owned by an enslaved unit)**; update IPsec docs' `"never moves the local rule"` statements; `interface cross-connect` on `veth` | Phase 2 |
| 3, VPP half | `spec-vrf` (closed, `20b7d6073e`) | VPP IPv4/IPv6 tables and **sole ownership of VPP teardown ordering**, tunnel underlay tables, multicast-safe `linux-nl`/`fib-vpp` resolution on `v26.06`, Ethernet `SetupLCPPair`, LCP mirroring (`vpp.lcp.netns == ""` + `fib kernel`), `interface cross-connect` on `pipe` (Option A). The `BridgeSetSTP` fix needs no instance and can be a spec of its own. Until this half lands, a VPP router refuses a named instance | Phase 3 Linux half, `spec-bgp-netns` |
| 4 | `spec-vrf-4-protocols-and-services` (closed, `f981401a2c`; sub-specs: `spec-vrf-4a` `dc5f410bac`, `spec-vrf-4d-bfd` `44f3edbbc1`, `spec-vrf-4e-0-unwind-plugin-copies` `9d6f1a7174`, `spec-vrf-4e-1-bgp-vrf-foundation` `c5ae557255`, `spec-vrf-4e-2-bgp-vrf-engine` `0c0fabc82e`, `spec-vrf-4f-ospf-in-an-instance` `e6877b25ee`, `spec-vrf-4g-isis-in-an-instance` `4654686399`) + `spec-vrf-management-listeners` (closed, `1fa1d68d84`) | **Nested list config delivery** to components AND **list-nested `DataPlaneFeature`/selector walk** (moved from Phase 1; the start refuses a mismatch inside an instance); single VRF-aware processes for Ze routing plugins under Option B2 (`plan/records/ruling-vrf-single-process-protocols.md`: one multi-VRF `bgp` `Reactor`, one `bgp-rib`, shared `bgp-rpki`/`bgp-filter-irr` caches, VRF-aware `ospf` and `isis`, augmenting `/ni:network/ni:instance` via YANG `import` + `grouping`/`uses`, optional `network-instance` wire field on BGP RPCs/events with absent = `default`, and explicit `bus { endpoint <name> { network-instance <vrf>; } }` scoping for unmodified external/ExaBGP scripts); `show`, `clear`, and `request network instance <name> <command>` handlers; the table of `inject-wire-route` and `route-metrics`; `show rib rpf` of an instance; shared `static`, `sysctl`, metrics labels (`network_instance="..."`); BFD `leaf vrf` -> `network-instance` rename; inbound `zt:listener` (`(network-instance, addr)` reload migration in `listener_migrate.go`); outbound clients (`TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, `syslog`) | Phase 3 |
| 5 | `spec-vrf-5-dynamic` (closed, `05efb59d2e`) | Runtime hot reload of running protocols/listeners, graceful BGP/IGP drain on instance deletion, and non-disruptive add/delete leaving `default` untouched (the move of the Linux local rule, and VPP teardown ordering, live wholly in Phase 3) | Phase 4 |
| 6 | `spec-vrf-6-redistribution` (closed, `5bb03b03f4`) | Lifts Phase 1 refusal on nested `import`; import of the kernel routes that other programs put in an instance's table; cross-instance EventBus leaking with per-family (IPv4/IPv6) import policy and wire `NextHopTableID` (`254` = `default`, `0` = inherit; no prefix matching), plus direct in-process BGP-to-BGP VRF leaking inside the single VRF-aware `bgp-rib` sharing `attrpool.Handle`s with full BGP path attributes (Option B2, `plan/records/ruling-vrf-single-process-protocols.md`); static `next-table` with its Ze kernel patch in `deploy/kernel/runtime/patches/` (moved here from Phase 3; self-loop & exact-same-prefix refused; overlapping two-way allowed with depth cap + mandatory bounce-drop tests); **routing half** of LNS Surfprotect return path (`next-table default`; stateful end-to-end completes in Phase 7); `policy route` (`then { network-instance }`), moved here from Phase 4 (option (a) of choice C-5 in `spec-vrf-4-protocols-and-services` (closed): taken at the recommended option while Thomas is away, not his ruling, and open for him to reverse) | Phase 4 |
| 7 | `spec-vrf-7-firewall-and-conntrack` (closed, `b9b2f6254c`) | Single top-level `firewall { ... }` with `from/to { network-instance <name>; }`; Linux `iif` switch (`eth0.100` -> `red`) handling (lifts Phase 3 exact/wildcard verify refusal on enslaved units); full VyOS conntrack-zone fix (original-direction `ct zone`, outgoing zoning, reply-collision NAT chain); **completes end-to-end LNS Surfprotect return path**; VPP verify refusals for `ct zone`, `ct timeout`, `system conntrack`, and non-default NAT44-ED | Phase 4, Phase 6 |
| 8a | `spec-vrf-8a-l3vpn-dataplane` (closed, `17295d6478`) | MPLS L3VPN dataplane on kernel and VPP: Linux label-pop-into-VRF, `[transport, vpn]` label stacking, VPP per-instance `labelRoute.ipTableID` | Phase 4 |
| 8b | `spec-vrf-8b-l3vpn-pe` (closed, `4962e4c748`) | Lifts Phase 1 refusal on `route-distinguisher`/`route-target`; RFC 4364 BGP/MPLS IP VPN PE control plane inside the single VRF-aware `bgp-rib` (holding `default` VPNv4/VPNv6 alongside per-VRF tables for direct in-memory RT import/export, zero-copy `attrpool.Handle` reuse preserving RFC 4364 Section 4.3.6 BGP attributes, and serving non-BGP customer VRFs through the same RT table wired to `locrib`'s `TableSet.Table(tableID)`) + FRR remote PE interop on kernel and VPP | Phase 6, Phase 8a |
| 9 | `spec-vrf-vpp-advanced` (closed, `4a6404ec31`) | Pinned VPP `v26.06` spike & implementation for deferred VPP items: VLANs on `cross-connect` (per-VLAN `pipe` pairs), 3+-instance bridging over `cross-connect`, BGP/LCP across `cross-connect`, per-instance VPP NAT44-ED | Phase 3, Phase 7 |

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

1. `default`: `policy { route surfprotect { ... then { network-instance surfprotect; } } }` (a policy of the default instance, so at `pref 10000..19999`, after `lookup local` and with no guard) steers outbound HTTP/HTTPS to `tun100` in `surfprotect` (`table 1001`).
2. `surfprotect`: static `next-table default` for subscriber pool prefixes (backed by Ze's kernel `lwtunnel` patch in `deploy/kernel/runtime/patches/`, Phase 6), OR a future subscriber route format carrying explicit interface + next-hop.
3. Top-level `firewall`: full VyOS conntrack-zone fix (original-direction `ct zone`, outgoing zoning, reply-collision NAT chain) so return packets match the original conntrack entry.

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| Shared `locrib` | `internal/core/rib/locrib/` | Single process-wide store keyed by `family.Family` only | Extends (Phase 2): the same store, one per table, held by a table set |
| System RIB & gate | `internal/component/sysrib/` | Single system RIB; refuses non-main `TableID` | Extends (Phase 2): accepts `254` and `1000..1999`, unambiguous wire `TableID` and `NextHopTableID` (`254` = `default`, `0` = missing/unset) |
| Config loader & verdict gate | `internal/component/config/` (`dataplane_verdict.go`, `backend_gate.go`, `dataplane_start_exclude.go`) | Does not walk inside list entries for `DataPlaneFeature` or nested components; the start refuses a mismatch under `network/instance`, because that root holds the start | Phase 1 adds core schema + plain named-instance refusal; Phase 4 adds nested component delivery and the list-nested `DataPlaneFeature`/selector walk. The start exclusion does not change |
| `vrfnet` socket helper | `internal/core/vrfnet/` (new) | Absent | Added (Phase 3, before Phase 4 protocols) |
| MPLS rule priorities & conflict check | `internal/plugins/fib/kernel/mplscontext_linux.go` | Priorities `1` and `2`; conflict check exempts only `pref 0` kernel local | Moves (Phase 3) to `1010`/`1011` on every router, where they stay when an instance comes or goes, and updates conflict check to exempt the `l3mdev` rule at `1000`, added by Ze or by Linux, and `local` at `0` or `1001` |
| VPP startup plugins | `internal/component/vpp/startupconf.go` | Loads `linux_nl_plugin.so` blindly | Extends (Phase 3): multicast-safe `linux-nl`/`fib-vpp` resolution on `v26.06` |
| VPP LCP default | `spec-bgp-netns` | Changes `vpp.lcp.netns` default from `"dataplane"` to `""` | Prerequisite for Phase 3/4 VPP listeners |
| `firewall` | `internal/plugins/firewall/` | Single top-level ruleset | Extends (Phase 7): `from/to { network-instance }`, Linux `iif` handling, full VyOS conntrack fix |
| `bfd` | `internal/component/bfd/yang/ze-bfd-conf.yang` | Carries `leaf vrf` | Extends (Phase 4): rename to `network-instance` |
| `listener_migrate.go` | `cmd/ze/hub/listener_migrate.go` | Diffs `oldAddr`/`newAddr` only | Extends (Phase 4): keys/diffs by `(network-instance, addr)` |
| `spec-vrf-2-route-tables` (closed, `c9846213cc`) | `plan/post-release/features/` | Closed | Phase 2 sole owner of table-addressed contract (`locrib`, forked RPCs, `sysrib`, per-table FIB ownership), decoupled from `spec-fib-nexthop-objects-vpp-metric` (closed) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Two `network { instance }` blocks with `bgp` configured | Shared single VRF-aware processes serve both across every Ze built-in component and routing plugin (`iface`, `sysrib`, `fib`, `firewall`, `static`, `bfd`, `sysctl`, `redistribute`, one `locrib` table set with a Loc-RIB per table, one multi-VRF `bgp` `Reactor` with peers/listeners keyed by `(network-instance, address)`, one `bgp-rib`, shared `bgp-rpki`/`bgp-filter-irr` caches, and single VRF-aware `ospf`/`isis`) with no `(instance, name)` plugin copies; unmodified external plugins and ExaBGP scripts scope to a VRF through `bus { endpoint <name> { network-instance <vrf>; } }` |
| AC-2 | Phased refusals & Phase 4 nested delivery / verdict walk | Phase 1 refuses **any named `network { instance }`** with plain operator-facing wording until Phase 3 (premature protocol/redistribution/L3VPN blocks are refused at parse time because Phase 1 defines core `network/instance` only); Phase 4 delivers nested subtrees, walks list-nested `DataPlaneFeature`/selectors under `vpp`, and refuses that configuration at the start with the message of the commit |
| AC-3 | Config with no non-default `network { instance }` block | Behaves as today, with `lookup local` at `pref 0`, but for the changes of Phase 3 that hold on every router. `spec-vrf-3-linux-instances` (closed) ("Behavior to change") has the full list. **Rules:** MPLS is at `1010`/`1011`, and the policies of the default instance are at `10000..19999`. With a VRF device made by hand, operator rules, policies and the MPLS bypass run after the table of that device. **Newly refused:** an operator rule at priority `1..1099` or `10000..19999`; an operator rule whose mark and mask can match a mark in `0x50000..0x5FFFF` or `0x5a000000..0x5a00ffff`; with the kernel firewall, a `mark-set` that can give a packet such a mark; a WireGuard `fwmark` in either range; a BFD `vrf` that names no configured instance, a VRF device made by hand included and with no replacement on VPP; and policies with more than 500 different next hops, or more than 10,000 different destinations. **New:** a mark of policy routing ends when its packet arrives again; the route of a policy next hop is written again when its interface returns; a commit or a start succeeds when the next hop of a policy is behind a configured interface that is down, missing or without its address; a start with no policy removes the policy routing that an earlier Ze left in the kernel, and that of another Ze which still runs in the same network namespace, with a warning in the log that names what went; `show network instance` has the key `interfaces`; and `show interface` knows the type `vrf`, also for `\| limit type vrf` |
| AC-4 | `show` / `clear` / `request network instance red ...` | Dispatches to `red` (e.g., clearing a BGP peer in `red` leaves `default`'s identical peer untouched) |
| AC-5 | Same prefix `10.0.0.0/8` in `default` and `red` | Independent across BGP, OSPF, IS-IS, static, and connected routes (RSVP-TE stays in `default` `254`), both in-process and over forked-plugin route RPCs (`pkg/plugin/rpc/types.go`, `dispatch_route.go`), through the Loc-RIB of each table, `sysrib`, `fib-kernel`, and `fib-vpp` with zero collision; a kernel route that another program put in a table other than main is not imported before Phase 6, and is never announced as a main-table route; from Phase 6, one in `red`'s table is imported for `red` (`spec-vrf-6-redistribution` AC-5); **wire `TableID == 0` refused on add, update, AND withdraw** (`254` = `default`) |
| AC-6 | Instance name `default`, `all`, or `lo`, name > 15 bytes, colliding with an interface, table outside `1000..1999`, duplicated table, or unit in two instances | Refused at config verify and `ze config validate` |
| AC-7 | Linux overlapping IP, PBR inside `red`, MPLS `1010`/`1011`, operator `routing { rule }`, IPsec `30000` | All coexist cleanly under `pref 100..999` (PBR on members, at most 900 rules, guarded by the sets of the instance's addresses) / `1000` (`l3mdev`) / `1001` (`local`) / `1010..1011` (MPLS; conflict check exempts the `l3mdev` rule at `1000` and `local` at `0` or `1001`) / `1100..9999` and `20000..32765` without `30000` (operator rules) / `10000..19999` (PBR of the default instance) / `30000` (IPsec). Creating the first instance or deleting the last one moves the local rule alone; IPv6 RA (`handleRouterDiscovered`, `handleRouterLost`, `handleLinkDownIPv6`, `handleLinkUpIPv6`) and PPPoE (`pppoe_native_write.go`) defaults use owning instance table |
| AC-8 | Linux `l3mdev` socket sysctls | With an instance in the config, `tcp/udp/raw_l3mdev_accept=0` enforced; unbound raw socket in `default` receives no packets from `red` |
| AC-9 | Kernel config flags in `deploy/kernel/runtime/` | `CONFIG_NET_L3_MASTER_DEV=y`, `CONFIG_NET_VRF=y`, `CONFIG_NF_CONNTRACK_ZONES=y` enabled |
| AC-10 | Overlapping two-way `next-table` (`red` `0.0.0.0/0 -> default`, `default` `10.1.0.0/24 -> red`) | Accepted at verify (only self-loop and exact-same-prefix refused); unmatched bouncing packet drops cleanly at runtime depth cap on both VPP and Ze's patched kernel with zero panic, lockup, or hang |
| AC-11 | Single top-level `firewall` matching `network-instance` + full VyOS conntrack-zone fix | Phase 3 refuses firewall rules matching enslaved units (exact names and wildcards such as `eth0*`); Phase 7 lifts that refusal once `from/to { network-instance }` and Linux `iif` switch (`eth0.100` -> `red`) handling land; original-direction `ct zone`, outgoing zoning, and reply-collision NAT chain preserve cross-instance NAT/stateful traffic |
| AC-12 | Services bound to multiple IPs across instances + reload moving `0.0.0.0:2222` to `mgmt` | Accepted without conflict; reload diffs `(network-instance, addr)` and rolls back on failure; missing instance refused from config |
| AC-13 | Outbound clients (`TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, `syslog`) & `BFD` | Dial via `vrfnet` using `network-instance` (BFD renames `leaf vrf`); unimplemented features (`VRRP`, `DHCP`, `LDP`, `RSVP-TE`, `IPsec` incl. local IP owned by an enslaved unit) refused at verify on enslaved units starting in Phase 3 (`spec-vrf-3-linux-instances` (closed)); default-instance `ospf`/`isis`/`static`/`bfd` (incl. default BGP peer BFD interface bindings) naming an enslaved unit permanently refused starting in Phase 3 |
| AC-14 | VPP `linux-nl` multicast safety, `vpp.lcp.netns == ""`, and `fib kernel` check | `fib-vpp` routes never overridden while local multicast (OSPF hellos) still arrives; VPP listeners refuse if `vpp.lcp.netns != ""` or `fib kernel` is missing |
| AC-15 | `interface cross-connect` (`port` x 2) on `kernel` and `vpp` | Kernel supports VLANs, 3+-instance `bridge`, BGP; VPP supports untagged 2-instance `pipe` and refuses VLANs (`v26.06` confirmed unsupported), 3+-instance bridging, and BGP/LCP until Phase 9 |
| AC-16 | Cross-instance control-plane leak (`default` -> `red`) | Wire `NextHopTableID = 254` resolves next hop in `default` (`fib-vpp` maps `254` to the VPP table `fib vpp table-id` names, 0 by default); `NextHopTableID = 0` inherits owning `TableID`; explicit table-tagged EventBus messages (no prefix matching) |
| AC-17 | MPLS L3VPN (Phases 8a/8b) | Linux pop-into-VRF, `[transport, vpn]` label stacking, VPP per-instance `labelRoute.ipTableID`, FRR remote PE interop |
| AC-18 | Phase 9 (`spec-vrf-vpp-advanced` (closed)) | Each deferred VPP `v26.06` refusal lifted only after its functional test passes |
| AC-19 | LNS Surfprotect return path | Outbound subscriber traffic steered by `policy route` of the default instance (`pref 10000..19999`) to `tun100` in `surfprotect` (`1001`), and return traffic routed back to `default` via `next-table default` on Ze's patched kernel with full VyOS conntrack-zone fix keeping stateful/NAT flows intact |
| AC-20 | Adding or deleting a non-default `network { instance }` on a running router | Leaves `default`'s routes, `iface` backend, and top-level `firewall` rules untouched (zero deleted `default` routes, closed backend, or replaced rules) |

## TDD Test Plan

### Functional Tests (real Ze directories)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-basic` | `test/plugin/ni-basic.ci` | Nested delivery, `DataPlaneFeature` walk, shared components, per-instance BGP | |
| `ni-cli` | `test/plugin/ni-cli.ci` | `show`, `clear`, and `request network instance red ...` (same peer IP in `default` and `red`) | |
| `ni-dynamic` | `test/plugin/ni-dynamic.ci` | Runtime add/delete leaves `default`'s routes, interfaces, and firewall intact | |
| `ni-lns-return` | `test/plugin/ni-lns-return.ci` | LNS Surfprotect return path (`next-table default`) + full VyOS conntrack-zone fix (`option=needs-linux`) | |
| `ni-rule-order` | `test/plugin/ni-rule-order.ci` | Overlapping IP, PBR inside `red`, MPLS `1010`/`1011` + conflict check, the two operator ranges `1100..9999` and `20000..32765`, IPsec `30000`, `raw_l3mdev_accept=0` (`option=needs-linux`) | |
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
- `internal/component/config/` (`validate_sections.go` in Phase 1; nested component delivery loader, `dataplane_verdict.go`, `backend_gate.go` in Phase 4)
- `internal/core/rib/locrib/` (a table set holding one `RIB` per table), `pkg/plugin/rpc/types.go`, `internal/component/plugin/server/dispatch_route.go`, and `internal/component/sysrib/` (`route_view_output.go`, `sysrib.go`, `fibimport.go`, `internal/component/sysrib/events/events.go`) - Phase 2 (`spec-vrf-2-route-tables`)
- `internal/core/vrfnet/` (new), `internal/component/iface/` (incl. `register.go` IPv6 RA handlers and `pppoe_native_write.go` shared with `spec-dhcp-learned-routes-table-and-next-hop.md`), `internal/component/vpp/startupconf.go`, `internal/plugins/fib/kernel/mplscontext_linux.go` (priorities, conflict check), `internal/plugins/policyroute/` (the two bands, the guard sets), `internal/plugins/routingtable/yang/ze-routing-table-conf.yang`, `docs/guide/ipsec.md`, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `deploy/kernel/runtime/` - Phase 3
- `internal/component/bfd/yang/ze-bfd-conf.yang`, `cmd/ze/hub/listener_migrate.go`, `internal/component/config/listener.go` - Phase 4
- `internal/plugins/firewall/` - Phase 7

## Checklist
- [x] All 20 ACs demonstrated across Phases 1..9 (`spec-vrf-2-route-tables`..`spec-vrf-vpp-advanced` closed on `main`)
- [ ] `spec-bgp-listen-netns.md` deleted (`OBSOLETE` marked 2026-12-21; pending its own deletion commit); `spec-bgp-netns` retained
- [x] Mandatory non-deferrable bounce-drop tests pass on both Ze's patched kernel and VPP (`test/plugin/ni-next-table-bounce-drop.ci`, `test/vpp/vpp-next-table-bounce-drop.ci`)
- [x] `## Design documents` completed on each implemented child spec before promotion to `ready`

---

## Implementation Summary

This spec served as the umbrella coordination spec across VRF Phases 1 through 9. Every architectural phase and feature increment was implemented, verified, and closed through its dedicated child spec on `main`:

- **Phase 1 (`spec-vrf-1-config-delivery`, closed `dfc44e5e9e`)**: Core `network { instance }` YANG schema, `typedef network-instance-name`, reserved-name/table/interface validation, `show network instance`, and initial plain operator refusal.
- **Phase 2 (`spec-vrf-2-route-tables`, closed `c9846213cc`)**: Table-addressed Loc-RIB (`internal/core/rib/locrib/`), `sysrib` (`internal/component/sysrib/`) table validation and EventBus messages, forked-plugin route RPCs (`pkg/plugin/rpc/types.go`, `internal/component/plugin/server/dispatch_route.go`), and per-table FIB ownership in kernel and VPP.
- **Phase 3 (`spec-vrf-3-linux-instances` closed `be3b026896`; `spec-vrf` closed `20b7d6073e`)**: Linux L3 master devices, fixed `ip rule` layout (`local` moved between `0` and `1001`, MPLS priorities `1010`/`1011`), `l3mdev` socket sysctls, `vrfnet` binding, runtime kernel flags, IPv6 RA (`internal/component/iface/register.go`) and PPPoE (`internal/component/iface/pppoe_native_write.go`) defaults, VPP IPv4/IPv6 tables, multicast-safe `linux-nl`/`fib-vpp` resolution (`internal/component/vpp/startupconf.go`), LCP mirroring, and `interface cross-connect`.
- **Phase 4 (`spec-vrf-4-protocols-and-services` closed `f981401a2c`, `spec-vrf-4a` `dc5f410bac`, `spec-vrf-4d-bfd` `44f3edbbc1`, `spec-vrf-4e-0-unwind-plugin-copies` `9d6f1a7174`, `spec-vrf-4e-1-bgp-vrf-foundation` `c5ae557255`, `spec-vrf-4e-2-bgp-vrf-engine` `0c0fabc82e`, `spec-vrf-4f-ospf-in-an-instance` `e6877b25ee`, `spec-vrf-4g-isis-in-an-instance` `4654686399`, `spec-vrf-management-listeners` `1fa1d68d84`)**: Nested list config delivery, Option B2 single VRF-aware processes (`bgp`, `ospf`, `isis`, `static`, `bfd`, `sysctl`), `show`/`clear`/`request network instance` handlers, `(network-instance, addr)` listener migration (`cmd/ze/hub/listener_migrate.go`), and outbound clients (`TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, `syslog`).
- **Phase 5 (`spec-vrf-5-dynamic`, closed `05efb59d2e`)**: Non-disruptive runtime hot reload and graceful teardown leaving `default` untouched.
- **Phase 6 (`spec-vrf-6-redistribution`, closed `5bb03b03f4`)**: External kernel-table import, cross-instance leaking via `NextHopTableID`, static `next-table` with Ze's `lwtunnel` kernel patch and mandatory bounce-drop tests, and `policy route` (`then { network-instance }`).
- **Phase 7 (`spec-vrf-7-firewall-and-conntrack`, closed `b9b2f6254c`)**: Top-level `firewall` `from/to { network-instance }`, Linux `iif` switching, VyOS conntrack-zone fix completing LNS Surfprotect return path, and VPP per-instance ACL / conntrack / non-default NAT44-ED refusals.
- **Phase 8 (`spec-vrf-8a-l3vpn-dataplane` closed `17295d6478`; `spec-vrf-8b-l3vpn-pe` closed `4962e4c748`)**: Linux and VPP MPLS L3VPN dataplane + RFC 4364 BGP/MPLS IP VPN PE control plane and FRR interop.
- **Phase 9 (`spec-vrf-vpp-advanced`, closed `4a6404ec31`)**: VPP `v26.06` VLANs on `cross-connect`, 3+-instance bridging over `cross-connect`, BGP/LCP across `cross-connect`, and per-instance VPP NAT44-ED.

This closure commit adds no Go code, updates `docs/architecture/cli/command-namespacing.md` and `features/network-instance.md`, cleans up `spec-vrf-0-umbrella.md` citations in sibling docs/specs, and transfers the 3 open `2026-12-28` journal rows in `plan/journal/view-reads-one-instance-of-several.md` to `plan/post-release/features/spec-vrf-bgp-reactor-instance-keying.md`.

## Mistake Log

| Phase | Error / Assumption Broken | Fix Applied | Preventable? |
|-------|--------------------------|-------------|--------------|
| Closure | Sibling docs (`docs/architecture/cli/command-namespacing.md`) and 5 `plan/` specs still cited `spec-vrf-0-umbrella.md` directly | Repointed `command-namespacing.md` to `docs/guide/network-instances.md`, updated `features/network-instance.md` `Doc review`, and rewrote active/obsolete spec citations to bare stem `spec-vrf-0-umbrella` (closed) | Yes (run `git grep` for the umbrella path before closing) |

## Implementation Audit

| Deliverable | Spec Requirement | Implemented In | Tested In | Status |
|-------------|-----------------|----------------|-----------|--------|
| Config & validation (Phase 1) | AC-2, AC-6 | Closed commit `dfc44e5e9e` | `test/plugin/ni-basic.ci` | COMPLETE |
| Table-addressed Loc-RIB & `sysrib` (Phase 2) | AC-5, AC-16 | Closed commit `c9846213cc` (`internal/core/rib/locrib/`, `internal/component/sysrib/`, `pkg/plugin/rpc/types.go`, `internal/component/plugin/server/dispatch_route.go`) | `test/plugin/ni-basic.ci`, `test/vpp/vpp-ni-leak-next-table.ci` | COMPLETE |
| Linux & VPP dataplane (Phase 3) | AC-3, AC-7, AC-8, AC-9, AC-14, AC-15 | Closed commits `be3b026896`, `20b7d6073e` (`internal/component/iface/`, `internal/plugins/fib/kernel/mplscontext_linux.go`, `internal/component/vpp/startupconf.go`) | `test/vpp/vpp-vrf-pipe.ci` | COMPLETE |
| Single-process protocols & services (Phase 4) | AC-1, AC-4, AC-12, AC-13 | Closed commits `f981401a2c`, `1fa1d68d84` (`cmd/ze/hub/listener_migrate.go`, `internal/component/bfd/yang/ze-bfd-conf.yang`, `docs/architecture/cli/command-namespacing.md`) | `test/plugin/ni-basic.ci`, `test/plugin/ni-cli.ci`, `test/vpp/vpp-vrf-listener.ci` | COMPLETE |
| Dynamic reload & drain (Phase 5) | AC-20 | Closed commit `05efb59d2e` | `test/plugin/ni-dynamic.ci` | COMPLETE |
| Redistribution & `next-table` bounce drop (Phase 6) | AC-10, AC-16, AC-19 | Closed commit `5bb03b03f4` | `test/plugin/ni-leak-isolation.ci`, `test/plugin/ni-next-table-bounce-drop.ci`, `test/vpp/vpp-next-table-bounce-drop.ci`, `test/vpp/vpp-ni-leak-next-table.ci` | COMPLETE |
| Firewall & conntrack zones (Phase 7) | AC-11, AC-19 | Closed commit `b9b2f6254c` | `test/firewall/ni-firewall-iif.ci`, `test/plugin/ni-lns-return.ci`, `test/vpp/vpp-ni-firewall.ci` | COMPLETE |
| MPLS L3VPN & FRR PE interop (Phase 8a/8b) | AC-17 | Closed commits `17295d6478`, `4962e4c748` | `test/vpp/vpp-ni-l3vpn-pe.ci` | COMPLETE |
| VPP `v26.06` advanced features (Phase 9) | AC-15, AC-18 | Closed commit `4a6404ec31` (`internal/plugins/firewall/vpp/backend_linux.go`) | `test/vpp/vpp-cc-vlan.ci`, `test/vpp/vpp-cc-bridge-3ni.ci`, `test/vpp/vpp-cc-bgp.ci`, `test/vpp/vpp-nat44-multi-ni.ci` | COMPLETE |
| Open BGP VRF reactor keying journal transfer | 3 open `2026-12-28` rows in `plan/journal/view-reads-one-instance-of-several.md` | `plan/post-release/features/spec-vrf-bgp-reactor-instance-keying.md` | Verified via `## Owned journal rows` match against `plan/journal/view-reads-one-instance-of-several.md` | COMPLETE |

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence (Functional Test / Commit / Verification) | Achieved? |
|------------------|---------------------------------------------------|-----------|
| Full VRF isolation (`network { instance }`) across Phases 1..9 on Linux & VPP | All 19 child specs closed on `main` (`dfc44e5e9e` through `4a6404ec31`); VRF functional suite present under `test/plugin/ni-*.ci`, `test/firewall/ni-firewall-iif.ci`, and `test/vpp/vpp-*.ci` | Yes |
| Safe umbrella retirement without breaking citations or journal ownership | All live citers updated (`docs/architecture/cli/command-namespacing.md`, `features/network-instance.md`, and 5 sibling specs); 3 open BGP VRF journal rows re-homed to `plan/post-release/features/spec-vrf-bgp-reactor-instance-keying.md` | Yes |

## Work Not Done

| Missing / Deferred Item | Spec Path Covering Remaining Work | Notes |
|-------------------------|----------------------------------|-------|
| BGP reactor instance-keying gaps recorded on `2026-12-28` (reactor lookups answering for another instance's peer, reactor loops over `default` only, and views/checks of VRF peers) | `plan/post-release/features/spec-vrf-bgp-reactor-instance-keying.md` | Owns all 3 `open:` rows in `plan/journal/view-reads-one-instance-of-several.md` (`## Owned journal rows`) |
| Standalone deletion of legacy netns listener spec (`OBSOLETE` since 2026-12-21) | `plan/post-release/features/spec-bgp-listen-netns.md` | Left on disk in `plan/post-release/features/`; its `Depends` and prose refs to `spec-vrf-0-umbrella.md` are updated to bare stem `spec-vrf-0-umbrella` (closed) |

## Review Gate

| Field | Value |
|-------|-------|
| Rounds | 1 |
| Verdict | CLEAN |
| BLOCKERs | 0 |
| ISSUEs | 0 |
| NOTEs | 3 |
| Artifact | `tmp/review/vrf-0-umbrella-2a37fd0d-8dd2-4f6d-9c24-aff913cc985b.md` (`./le spec review check` passed) |

| Run | Reviewer | Verdict | BLOCKERs | ISSUEs | NOTEs |
|-----|----------|---------|----------|--------|-------|
| 1 | `research` (`VRF Umbrella Closure Reviewer`) | CLEAN | 0 | 0 | 3 |

NOTEs (non-blocking):
- `spec-vrf-bgp-reactor-instance-keying.md` mirrors the journal's `internal/component/bgp/config/graph.go` path (`delivery_graph_test.go` exists on disk; `Subsystems changed` names `internal/component/bgp/config`).
- Outside these 9 files, `plan/release/fixes/spec-bgp-labeled-unicast-labels.md` retains pre-existing `spec-vrf-8a-l3vpn-dataplane.md` mentions.

### Fixes applied

None required (documentation and closure metadata only; no Go source files changed).

## Pre-Commit Verification

### Files Exist (ls)
| Path | Result |
|------|--------|
| `plan/post-release/features/spec-vrf-bgp-reactor-instance-keying.md` | Present (created for the 3 open BGP VRF journal rows) |
| `docs/architecture/cli/command-namespacing.md` | Present (repointed from umbrella spec to `docs/guide/network-instances.md`) |
| `features/network-instance.md` | Present (`Doc review` updated `2026-12-29`) |
| `test/plugin/ni-basic.ci`, `test/plugin/ni-cli.ci`, `test/plugin/ni-dynamic.ci`, `test/plugin/ni-leak-isolation.ci`, `test/plugin/ni-lns-return.ci`, `test/plugin/ni-next-table-bounce-drop.ci`, `test/firewall/ni-firewall-iif.ci` | Present (`ls -la` verified) |
| `test/vpp/vpp-vrf-pipe.ci`, `test/vpp/vpp-vrf-listener.ci`, `test/vpp/vpp-ni-leak-next-table.ci`, `test/vpp/vpp-next-table-bounce-drop.ci`, `test/vpp/vpp-ni-firewall.ci`, `test/vpp/vpp-ni-l3vpn-pe.ci`, `test/vpp/vpp-cc-vlan.ci`, `test/vpp/vpp-cc-bridge-3ni.ci`, `test/vpp/vpp-cc-bgp.ci`, `test/vpp/vpp-nat44-multi-ni.ci` | Present (`ls -la` verified) |

### AC Verified (grep/test)
| Check | Scope | Result |
|-------|-------|--------|
| `git log --all --diff-filter=D --oneline -- "plan/*/*/spec-vrf*.md"` | All 19 VRF child specs | Verified all Phases 1..9 closed on `main` (`dfc44e5e9e` .. `4a6404ec31`) |
| `./le spec citation` | Plan & tree citation integrity | `OK (642 specs, 73 baselined dangling, 59 line-token WARN)` |
| `./le spec citation anchors spec plan/post-release/features/spec-vrf-0-umbrella.md` | Umbrella design doc coverage | Passed (exit `0`) |

### Wiring Verified (end-to-end)
| Flow | Evidence | Result |
|------|----------|--------|
| CLI VRF dispatch & `command-namespacing.md` -> `docs/guide/network-instances.md` | `command-namespacing.md` updated link; `features/network-instance.md` `Doc review` renewed | Verified in Commit A diff |
| Open journal row ownership continuity across Commit B deletion | `spec-vrf-bgp-reactor-instance-keying.md` carries exact 3 `2026-12-28` rows from `plan/journal/view-reads-one-instance-of-several.md` | Verified against `plan/journal/view-reads-one-instance-of-several.md` |

### Assumptions Resolved
| ID | Assumption / Scope Item | Outcome | Evidence |
|----|------------------------|---------|----------|
| A-1 | All 9 VRF phases (`spec-vrf-1` through `spec-vrf-vpp-advanced`) landed before closing the umbrella | Confirmed | `git log --all --diff-filter=D --oneline` shows all 19 child specs merged and closed on `main` |
| A-2 | Closing `spec-vrf-0-umbrella.md` requires no Go changes and preserves open journal ownership | Confirmed | Zero `.go` files modified; `spec-vrf-bgp-reactor-instance-keying.md` owns the 3 open `2026-12-28` rows |

### Documentation Verified
| Doc File | Verification | Result |
|----------|-------------|--------|
| `docs/architecture/cli/command-namespacing.md` | Replaced closed `spec-vrf-0-umbrella.md` link with `[Network Instances](../../guide/network-instances.md)` (`spec-vrf-0-umbrella`, closed) | Updated in Commit A |
| `features/network-instance.md` | Prepended `2026-12-29` `Doc review` entry covering the `command-namespacing.md` repoint while preserving prior review entries | Updated in Commit A |
| `docs/architecture/api/commands.md`, `docs/architecture/api/ipc_protocol.md`, `docs/architecture/forked-route-install.md`, `docs/architecture/web-interface.md` | Declared `// Design:` docs of `pkg/plugin/rpc/types.go`, `internal/component/plugin/server/dispatch_route.go`, and `cmd/ze/hub/listener_migrate.go`; unaffected by this closure commit (route RPC and listener migration changes landed in Phases 2 and 4) | Verified unaffected |
| `plan/post-release/features/spec-{bgp-listen-netns,fleet-0-umbrella,ospf-ext-0-umbrella,ospf-ext-13-l3vpn-dn-bit,sla-0-umbrella}.md` | Cleared live `.md` references to closed VRF specs (`git grep` clean) | Updated in Commit A |

### Core Insight

Every child phase of the `network { instance }` VRF program is landed and closed on `main`, and the three open `2026-12-28` BGP reactor instance-keying journal rows now have a dedicated owning spec (`plan/post-release/features/spec-vrf-bgp-reactor-instance-keying.md`), allowing the umbrella coordination spec to close cleanly without dangling citations or orphaned journal debt.
