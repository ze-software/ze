# Spec: vrf -- Network instance devices, tables, sockets, and interface binding

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Full VRF isolation is not yet offered; the August correction refuses the formerly silent schema-only leaf, so that old defect is not deferred again. |
| Depends | spec-vrf-2-route-tables (closed), spec-bgp-netns |
| Phase | 3 |
| Updated | 2026-12-27 |

## Post-Compaction Recovery

**Re-read these after context compaction:**
1. This spec file
2. `plan/post-release/features/spec-vrf-0-umbrella.md`
3. `spec-bgp-netns` (`vpp.lcp.netns` default `""`)
4. `internal/component/iface/yang/ze-iface-conf.yang` - stub `vrf` leaf, `list veth`, `list bridge`
5. `internal/component/iface/host_side_apply.go` - `hostSidePass`, and `config_apply.go` - `BridgeSetSTP`
6. `internal/component/vpp/startupconf.go` - `linux_nl_plugin.so` loading
7. `internal/plugins/fib/kernel/mplscontext_linux.go` - existing MPLS priorities `1` and `2`
8. `deploy/kernel/runtime/` - Ze kernel config and patches

## Task

Phase 3 child of `plan/post-release/features/spec-vrf-0-umbrella.md`. Lands **after** Phase 1 (schema, validation, phased refusals, `DataPlaneFeature` walk, CLI grammar) and Phase 2 (`spec-vrf-2-route-tables`: `locrib` + forked-plugin RPCs + `sysrib` + unambiguous wire `TableID` + `fib-kernel`/`fib-vpp` per-table keys), and **before** Phase 4 (nested config delivery, protocols, and services), so no routing protocol runs inside an instance before its devices, tables, rules, sysctls, and `vrfnet` socket helper exist. **Lifts Phase 1's verify refusal on named `network { instance }` blocks** (nested `bgp`/`ospf`/`isis`/`static` remain refused until Phase 4, `import` until Phase 6, and `route-distinguisher`/`route-target` until Phase 8b).

**Linux comes first, in a spec of its own.** `spec-vrf-3-linux-instances` owns AC-1 to AC-6, the Linux half of AC-7, AC-12, and AC-15 to AC-20. Thomas agreed to that split on 2026-12-22, its choice C-1. Where the Linux text below differs from that spec, that spec is right. What stays here is VPP: the other half of AC-7, and AC-8, AC-9, AC-10, AC-13 and AC-14, which need `spec-bgp-netns`. AC-11 needs no instance, so it can be a spec of its own. Until the VPP work lands, a VPP router refuses a named instance.

**The default instance is table `254` everywhere in Ze**, on both data planes, and `0` names no table (`internal/core/networkinstance/registry.go`, `DefaultTableID`). On VPP, the main table is the VPP table that `fib vpp table-id` names, 0 by default, and a value in `1000..1999` is refused, because those numbers belong to instances. Thomas agreed to this on 2026-12-22: choice C-3 of `spec-vrf-2-route-tables`. `fib-vpp` maps `254` to that table where it calls VPP. Where this spec writes VPP's built-in table `0`, it is VPP's own number for the table that VPP always holds.

Interfaces stay VRF-free under top-level `interface { ... }` (owner choice, 2026-12-21). Membership lives in `network { instance <name> { table <1000..1999>; interface [ <unit> ... ]; } }`, so this spec **deletes** the schema-only stub `leaf vrf` in `ze-iface-conf.yang`, `unimplementedVRFValidator`, its registration, and `validators_vrf_test.go`.

- **Shared socket helper (`internal/core/vrfnet/`):** lands in Phase 3 (before Phase 4 protocols and services) providing `vrfnet.Listen` and `vrfnet.Dial` using `SO_BINDTODEVICE` (`default` binds no device).
- **Linux kernel backend (`internal/plugins/iface/netlink/` and `deploy/kernel/runtime/`):**
  - Enable `CONFIG_NET_L3_MASTER_DEV=y`, `CONFIG_NET_VRF=y`, and `CONFIG_NF_CONNTRACK_ZONES=y` in `deploy/kernel/runtime/` (`kernel.config`, `kernel.require`, `runtime.config`, `runtime.require` — currently off in the installed `7.3.0-ze` kernel) and register runtime capability checks (`register_link_requirements_linux.go`).
  - Create Linux `netlink.Vrf` master devices with manual `Table: N` (`1000..1999` from `iprule.VRFTables`; `default` is `RT_TABLE_MAIN` `254` with no device) and enslave member units via `LinkSetMaster`. Instance names MUST be at most 15 bytes (Linux `IFNAMSIZ-1`), MUST NOT be reserved names `default`, `all`, or `lo` (Linux always has a `lo` netdevice), and MUST NOT collide with any configured interface name.
  - With a named instance in the config, enforce socket-isolation sysctls via `sysctl`: `net.ipv4.tcp_l3mdev_accept=0`, `net.ipv4.udp_l3mdev_accept=0`, and `net.ipv4.raw_l3mdev_accept=0` (note `raw_l3mdev_accept` defaults to `1` in Linux, so leaving it untouched leaks non-default instance packets to unbound raw sockets in `default`, e.g., OSPF/BFD). Without an instance Ze asks for none of the three.
  - **One fixed Linux FIB rule layout (fixes overlapping IPs, PBR inside an instance, MPLS `1`/`2`, operator rules, and IPsec `30000` together):**
    - It is the same on every router, with or without a named instance, and only the rule for the local table moves (owner choice, 2026-12-22: choice C-4 of `spec-vrf-3-linux-instances.md`, which is the source of the ranges below).
    - **The move of the local rule** belongs to the interface component. With the first instance it adds `lookup local` at `pref 1001` and then deletes the rule at `pref 0`, before it makes a device. With the last instance it adds the rule at `pref 0`, marked `Protocol: unix.RTPROT_KERNEL`, releases the members, deletes the device, and then deletes the rules at `1001` and `1000`. No rule of MPLS, of a policy or of the operator moves, so the owners of these rules wait for nothing.
    - `pref 100..999`: `policyroute` for the members of instances, at most **900** rules, one for each mark, and empty on a router with no member. These rules run before `l3mdev`, so PBR works **inside** an instance. They also run before `lookup local`, so each marking rule on a member has a guard: two nftables sets of `ze_pr` for each instance, one for IPv4 and one for IPv6, hold the addresses of all its members, and a packet for one of them stays unmarked (owner choice, 2026-12-22: choice C-2). `fib daddr type` is used nowhere, because before Linux v6.16 it finds only the addresses of the default instance, and Debian 13 ships v6.12. The one test of this guard also runs in a Debian 13 guest (choice C-3).
    - `pref 1000`: `lookup [l3mdev-table]` (keeps overlapping IPs inside their instance). Absent when no VRF device exists.
    - `pref 0` without an instance, `pref 1001` with one: `lookup local`, before MPLS, the policies of the default instance and IPsec.
    - `pref 1010` / `pref 1011`: MPLS `mplsContextPriority` and `mplsGuardPriority`, moved once from `1` / `2` in `internal/plugins/fib/kernel/mplscontext_linux.go`. **The conflict check in `mplscontext_linux.go` MUST also be updated** (before this phase it exempts only `Priority == 0 && Table == RT_TABLE_LOCAL && Protocol == RTPROT_KERNEL`) so it exempts the `l3mdev` rule at `1000`, added by Ze or by Linux with the first VRF device, and `lookup local` at `0` or `1001`.
    - `pref 1100..9999` and `pref 20000..32765` without `30000`: operator `routing { rule }` entries, always after `lookup local` and MPLS. Every router refuses an operator rule at `1..1099`, `10000..19999` or `30000`. It also refuses one whose mark and mask can match a mark in `0x50000..0x5FFFF` or `0x5a000000..0x5a00ffff`, and one whose `input-interface` names a configured instance.
    - `pref 10000..19999`: `policyroute` for the default instance, at most 10,000 rules, one for each mark, with no guard, because they run after `lookup local`.
    - `pref 30000`: `IPsecSourceGuardPriority` (unchanged, after `lookup local`).
    - `pref 32766`: `lookup main`.
  - **IPv6 RA and PPPoE client default routes (shared with `plan/post-release/features/spec-dhcp-learned-routes-table-and-next-hop.md`):** update `internal/component/iface/register.go` (`handleRouterDiscovered`, `handleRouterLost`, `handleLinkDownIPv6`, and `handleLinkUpIPv6`) so install, remove, and metric-change ALL carry the owning unit's `network { instance }` table ID (otherwise an uplink in `red` leaves stale routes or writes `::/0` into `main`). Update `internal/component/iface/pppoe_native_write.go` (`addNativeRoute` / `removeNativeRoute`) identically for PPPoE client IPv4 `0.0.0.0/0`. Coordinate with `spec-dhcp-learned-routes-table-and-next-hop.md` so RA/DHCP/PPPoE table placement is shared, not implemented twice.
  - **Firewall `iif` Phase 3..7 guard:** when Phase 3 enslaves `eth0.100` to `red`, Linux reports forwarded packets as `iif = red`, which would silently bypass an existing firewall rule matching `eth0.100`. Phase 3 refuses at config verify any `firewall` rule matching an enslaved unit — **both exact interface names and wildcard patterns such as `eth0*`** — and Phase 7 lifts that refusal once `from/to { network-instance }` and VRF-aware `iif` handling land.
  - **Permanent default-instance protocol/static/BFD refusal on enslaved units:** permanently refuse at config verify any top-level (`default`-instance) `ospf` interface, `isis` interface, `static` route, or `bfd` interface binding (including a `default`-instance BGP peer naming an interface for its BFD session) naming an interface unit assigned to a non-default `network { instance }`, so default OSPF/IS-IS/static/BFD can never run on an enslaved unit and leak routes or run sessions in `main`.
  - **Unowned-feature refusals on enslaved units (moved from Phase 4):** beside the firewall guard, Phase 3 refuses at config verify **`VRRP`, `DHCP` (client/server), `LDP`, `RSVP-TE`, and `IPsec`** configured on any interface unit enslaved to a non-default `network { instance }`, so no non-VRF-aware feature is silently accepted once Phase 3 allows `eth0.100` to join `red`. For **`IPsec`**, also refuse tunnels bound to a **local IP address owned by an enslaved interface** (not only tunnels naming the interface directly).
  - **IPsec docs:** update `docs/guide/ipsec.md` and `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` where both state Ze `"never moves the local rule"`.
  - Install high-metric `unreachable 0.0.0.0/0` and `unreachable ::/0` routes in every non-default Linux VRF table so lookup misses never fall through to `main`.
  - **Limit on SRv6 routes:** when an encapsulation names no table, Linux looks the outer packet up by the routing rules and the packet's mark. A kernel without Ze's patch `deploy/kernel/runtime/patches/0014-seg6-forward-ttl.patch` also uses the ingress device for a forwarded packet, so for a packet from an enslaved unit it looks for the SID in the instance's table (`docs/architecture/fib/fib-depth-4-srv6.md`, "Facts": read in the v7.3 source, not run).
  - Support `interface cross-connect <name>` (`port <name>` x 2, lowered to Linux `veth` pairs, leaving existing kernel-only `interface veth` untouched) including `vlan-id` units, 3+-instance `interface bridge` + `cross-connect`, and BGP peering.
  - Refuse on every router a WireGuard `fwmark` in the marks of policy routing (`0x50000..0x5FFFF`) or of the MPLS bypass (`0x5a000000..0x5a00ffff`).
  - The Ze kernel patch for static `next-table <instance>` is not in this phase. It moved to Phase 6, `plan/post-release/features/spec-vrf-6-redistribution.md`, the first phase with a user for it (owner choice, 2026-12-22: choice C-1). What was decided about it before still holds there: a patch in `deploy/kernel/runtime/patches/` (owner choice, 2026-12-20), and overlapping two-way routes allowed with a depth cap and mandatory bounce-drop tests (2026-12-21). It is a self-contained `lwtunnel` action with bounded recursion depth and route-cache invalidation, a `vishvananda/netlink` patch, and a runtime capability check refusing cleanly on stock distribution kernels.

- **VPP backend (`internal/plugins/iface/vpp/`, `internal/component/vpp/`, `internal/component/iface/`):**
  - **Multicast-safe `linux_nl_plugin.so` / `fib-vpp` resolution on pinned VPP `v26.06`:** DO NOT blindly omit `linux_nl_plugin.so`: in VPP `v26.06` it also enables local multicast acceptance on mirrored ports (without it, OSPF hellos can stop arriving), and `linux-nl` has only three settings (all for buffers and batching), so route copying cannot be disabled via config. The choice was between (a) a priority for the `"ze-fib-vpp"` FIB source that outranks `linux-nl`, and (b) leaving `linux_nl_plugin.so` out. `spec-bgp-netns` made choice (a) and built it: `fibSourcePriority` is `0x10` (`internal/plugins/fib/vpp/routesource.go`), and `linux_nl_plugin.so` stays loaded. A Linux route typed by hand still comes first, and `ze doctor` names it under `doctor-fib-vpp-linux-route`. What this phase owes is the proof for the table of each instance.
  - **Require `spec-bgp-netns` (`vpp.lcp.netns == ""`) and `fib kernel` for host services:** Ze cannot bind inside `"dataplane"`. Mirror non-default instances hosting Linux services/listeners onto matching Linux l3mdev VRF devices (same table ID) and enslave their LCP TAP shadows only when router-wide `vpp.lcp.enabled` is true, `vpp.lcp.netns == ""`, `fib kernel` is enabled for host return routes, and the instance has LCP-shadowed interfaces.
  - **Linux devices of ports and VLAN subinterfaces:** built by `spec-bgp-netns`. `hostSidePass` (`internal/component/iface/host_side_apply.go`) asks the backend for one for each enabled Ethernet port, VLAN, tunnel, WireGuard interface, dummy and bond, through `HostSideBackend`. `SetupLCPPair` and `RemoveLCPPair` left the `Backend` interface. What stays for this phase is to put each device in the Linux VRF device of its instance, after the pair is made and before the addresses are added.
  - **Bridge STP fix:** in `internal/component/iface/config_apply.go`, skip `BridgeSetSTP(..., false)` when `BridgeSTPUnreported` under `vpp`, while refusing explicit `stp true` at verify under `vpp`.
  - Create and delete VPP IPv4 and IPv6 tables (`ip_table_add_del` with `IsIP6: false` and `IsIP6: true`, `TableID: N`, `Name: <instance>`; VPP's built-in table `0` is never created or deleted). **Phase 3 is the sole owner of VPP teardown ordering** (withdraw routes, detach/delete interfaces including `pipe` `cross-connect` pairs and LCP shadows, then `ip_table_add_del(IsAdd: false)`); Phase 5 (`spec-vrf-5-dynamic.md`) performs graceful drain and listener stop before invoking this teardown. Phase 3 also adds live `interfaces` membership to `show network instance` (omitted in Phase 1) covering both `default` and each named instance.
  - Bind units and VLAN subinterfaces via `sw_interface_set_table` for both AFs with strict ordering: create tables before binding; bind before `sw_interface_add_del_address`; on live reload rebind, remove addresses first, call `sw_interface_set_table` for both AFs, then re-add addresses; on teardown, withdraw Ze routes and detach/delete interfaces before `ip_table_add_del(IsAdd: false)`.
  - Reconcile live VPP tables and bindings on boot and reconnect using `ip_table_dump` and `sw_interface_get_table`.
  - Extend `ListKernelRoutes`, `RouteLookup`, and `AddressIsLocal` in `internal/plugins/iface/vpp/fib.go` to accept a table ID instead of hardcoding `TableID: 0`.
  - Separate WireGuard and tunnel inner overlay instance (`sw_interface_set_table`) from outer underlay table (`WireguardPeer.TableID`, `GreTunnel.OuterTableID`, `IpipTunnel.TableID`, `VxlanAddDelTunnelV3.EncapVrfID`), and refuse Linux `wireguard fwmark` under `vpp`.
  - **Option A `interface cross-connect` boundaries (owner choice, 2026-12-21):** implement VPP `pipe` pairs (`pipe_create` / `pipe_delete`, vendoring GoVPP's `pipe` binapi in a separate dependency commit) behind `interface cross-connect <name>` (`port <name>` x 2, `ze:backend "kernel vpp"`) for **untagged 2-instance point-to-point L3 links**, registering both `port` names as `configured-interface` targets. Pinned VPP `v26.06` `pipe` source confirms `"we do not support the tagged traffic"`; refuse `vlan-id` units on `cross-connect`, 3+-instance bridging over `cross-connect`, and BGP/LCP across `cross-connect` at verify under `vpp` (tracked in Phase 9, `spec-vrf-vpp-advanced.md`).

Route table isolation (`locrib` + forked-plugin RPCs + `sysrib`), relaxing `route_view_output.go`, unambiguous wire `TableID` and `NextHopTableID` (`254` = `default`, `0` = missing/unset), and table-scoped VPP stale sweeping belong to Phase 2 (`spec-vrf-2-route-tables`). Services and outbound clients belong to Phase 4 (`spec-vrf-4-protocols-and-services.md`, `spec-vrf-management-listeners`).

## Required Reading

### Architecture Docs
- [ ] `internal/plugins/iface/netlink/` - `LinkSetMaster` for bridges and link requirements
- [ ] `internal/plugins/policyroute/` - `ip rule` priorities (`100+`), fwmark range (`0x50000..0x5FFFF`)
- [ ] `internal/plugins/fib/kernel/mplscontext_linux.go` - existing MPLS priorities `1` and `2`
- [ ] `internal/plugins/iface/vpp/` - VPP interface, LCP, tunnel, WireGuard, and FIB readback code
- [ ] `internal/component/vpp/startupconf.go` - `linux_nl_plugin.so` loading
- [ ] `docs/research/vpp-deployment-reference.md` and `docs/features/interfaces.md`
- [ ] `docs/guide/ipsec.md` and `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - `"never moves the local rule"` claims updated in Phase 3
- [ ] `plan/post-release/features/spec-dhcp-learned-routes-table-and-next-hop.md` - shared ownership of RA/DHCP/PPPoE learned routes
- [ ] `ai/rules/platform-linux.md` - Linux integration tests mandatory (`option=needs-linux`)

### RFC Summaries
- [ ] N/A - dataplane feature, not a wire protocol.

## Current Behavior (MANDATORY)

**Source files verified:**
- [x] `internal/component/iface/yang/ze-iface-conf.yang` - carries stub per-unit `leaf vrf` with `ze:validate "unimplemented-vrf"`; no `list cross-connect`; `list veth` is kernel-only with unaddressed peer (`register_kind_veth.go`); `list bridge` is `ze:backend "kernel"` even though `ifacevpp.go` implements `CreateBridge` / `BridgeAddPort`.
- [x] `internal/plugins/fib/kernel/mplscontext_linux.go` - defines `mplsContextPriority = 1` and `mplsGuardPriority = 2`, refuses a second selector rule for the same `key.tableID` (`unix.EEXIST`), and its conflict check exempts only `Priority == 0 && Table == RT_TABLE_LOCAL && Protocol == RTPROT_KERNEL`, refusing any unmarked rule with `Priority <= mplsGuardPriority`.
- [x] `internal/component/iface/register.go` (`handleRouterDiscovered`, `handleRouterLost`, `handleLinkDownIPv6`, `handleLinkUpIPv6`) and `internal/component/iface/pppoe_native_write.go` (`addNativeRoute`, `removeNativeRoute`) - install, remove, and change metrics on IPv6 RA and PPPoE client IPv4 default routes without passing a table ID.
- [x] `internal/component/vpp/startupconf.go` (`buildStartupConf`) - unconditionally loads `linux_nl_plugin.so` whenever `vpp.lcp.enabled` is true and does not know whether `fib vpp` is configured. With choice (a) it needs no such knowledge.
- [x] `internal/component/iface/config_apply.go` (`applyConfigPass`) - gives each enabled port, VLAN, tunnel, WireGuard interface, dummy and bond its Linux device through `hostSidePass` (`spec-bgp-netns`); calls `BridgeSetSTP` whenever `BridgeSTPUnreported`.
- [x] `internal/core/iprule/iprule.go` (`VRFTables`, `PolicyRouteAutoTables`, `IPsecSourceGuardTables`, `IPsecSourceGuardPriority`) - reserves `1000..1999`, `2000..2999`, `3000..3999`, priority `30000`.
- [x] `internal/plugins/routingtable/yang/ze-routing-table-conf.yang` - permits operator rule priorities `1..32765` without `30000`, overlapping the priorities Ze's own rules take in this phase (`1..1099` and `10000..19999`).
- [x] `internal/plugins/iface/vpp/ifacevpp.go` - `CreateVeth` returns `errNotSupported`; no `ip_table_add_del` or `sw_interface_set_table`.
- [x] `internal/plugins/iface/vpp/fib.go` - `ListKernelRoutes`, `RouteLookup`, `AddressIsLocal` hardcode `TableID: 0`.
- [x] `internal/plugins/iface/vpp/wireguard.go`, `tunnel.go`, `vxlan.go` - leave underlay table IDs at `0`; `leaf fwmark` lacks `ze:backend "kernel"`.
- [x] `internal/plugins/iface/vpp/lcp.go` - creates host TAP shadows with no Linux l3mdev enslavement.
- [x] `deploy/kernel/runtime/` - Ze kernel config files (`kernel.config`, `kernel.require`, `runtime.config`, `runtime.require`, `patches/`); `CONFIG_NET_L3_MASTER_DEV`, `CONFIG_NET_VRF`, and `CONFIG_NF_CONNTRACK_ZONES` are off in the installed `7.3.0-ze` kernel.

**Behavior to preserve:**
- Non-instance interfaces and existing kernel-only `interface veth` behave unchanged.
- `policyroute` fwmark range (`0x50000..0x5FFFF`) and `IPsecSourceGuardPriority` (`30000`) stay intact.
- MPLS context/guard rules stay after `lookup local`.
- VPP local multicast acceptance (OSPF hellos) on mirrored ports stays intact.

**Behavior to change:**
- Delete stub `leaf vrf`, `unimplementedVRFValidator`, its registration, and `validators_vrf_test.go`.
- Add `internal/core/vrfnet/` (`SO_BINDTODEVICE`).
- Enable Linux kernel VRF/conntrack-zone options in `deploy/kernel/runtime/`, enforce `tcp/udp/raw_l3mdev_accept=0` with an instance, give every router the one rule layout, install unreachable defaults.
- Prove the route priority of `fib-vpp` in the table of each instance, put each LCP device in the Linux VRF device of its instance, fix `BridgeSetSTP` on VPP, implement VPP table lifecycle and untagged `pipe` `cross-connect`.

## Data Flow (MANDATORY)

### Entry Point
- Top-level `interface { ... }` (VRF-free, including `cross-connect` and `bridge`) plus `network { instance <name> { table <1000..1999>; interface [ <unit> ... ]; } }`.

### Transformation Path
1. Receive validated `network { instance }` registry from Phase 1 (instance names 1..15 bytes, not `default`/`all`/`lo`, no collision with interface names, unique `table` IDs `1000..1999`, unique unit membership).
2. **Kernel apply** (`spec-vrf-3-linux-instances.md` has the full order)**:** with an instance, enforce `tcp/udp/raw_l3mdev_accept=0`; for the first instance, add `lookup local` at `pref 1001` and then delete the rule at `pref 0`; for the last one, add it at `pref 0` with `Protocol: unix.RTPROT_KERNEL`, release the members, delete the device, and then delete the rules at `1001` and `1000`; no other rule moves; create `netlink.Vrf` (`Table: N`); install high-metric `unreachable 0.0.0.0/0` and `unreachable ::/0` in every non-default table; enslave member units (`LinkSetMaster`); pass owning table ID in `handleRouterDiscovered`/`handleRouterLost`/`handleLinkDownIPv6`/`handleLinkUpIPv6` and `pppoe_native_write.go` (`addNativeRoute`/`removeNativeRoute`); create `veth` pairs for `interface cross-connect` and Linux `bridge` for 3+-instance stitching.
3. **VPP apply:** create IPv4+IPv6 tables (`ip_table_add_del`) before binding (`sw_interface_set_table` for both AFs), and bind before adding addresses; create untagged `pipe` pairs (`pipe_create`) for `interface cross-connect`; put each LCP device in its Linux VRF device after the pair is made and before the addresses; set tunnel underlay table IDs; skip `BridgeSetSTP(..., false)` on `BridgeSTPUnreported`.
4. **VPP live reload rebind:** remove addresses, call `sw_interface_set_table` for both AFs, re-add addresses.
5. **VPP reconnect reconciliation:** reconcile tables and bindings via `ip_table_dump` and `sw_interface_get_table`.
6. **Teardown:** withdraw routes, detach/delete member units (and `cross-connect` pairs atomically, bridge memberships, LCP shadows), then delete non-default VPP IPv4/IPv6 tables (`IsAdd: false`) or Linux `netlink.Vrf` device.
7. **LCP VRF mirroring (VPP):** when router-wide `vpp.lcp.enabled` is true, `vpp.lcp.netns == ""`, `fib kernel` is enabled, and a non-default instance has LCP-shadowed interfaces, create the matching Linux l3mdev VRF device (same table ID) and enslave each TAP shadow to it.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config <-> single shared `iface` | `network { instance }` registry -> Linux l3mdev or VPP IP tables | [ ] |
| `iface` <-> `sysrib` / `fib` | explicit `TableID` owned by `spec-vrf-2-route-tables` | [ ] |
| `iface/vpp` <-> VPP startup | multicast-safe `linux-nl` / `fib-vpp` config wired to active FIB backend | [ ] |
| `iface/vpp` <-> Linux l3mdev (LCP) | TAP shadow enslaved to mirrored Linux VRF device (`vpp.lcp.netns == ""`) | [ ] |
| Phase 4 protocols/services <-> kernel | `internal/core/vrfnet/` `SO_BINDTODEVICE` | [ ] |

### Integration Points
- `internal/core/vrfnet/` (new) - shared `SO_BINDTODEVICE` helper for Phase 4.
- `internal/component/iface/` - delete stub `leaf vrf`, add `list cross-connect` (`port` x 2, `configured-interface` target), pass owning instance table ID in `register.go` (`handleRouterDiscovered`, `handleRouterLost`, `handleLinkDownIPv6`, `handleLinkUpIPv6`) and `pppoe_native_write.go` (`addNativeRoute`, `removeNativeRoute`), put the LCP devices of an instance in its Linux VRF device (`hostSidePass`), skip `BridgeSetSTP(..., false)` on VPP when `BridgeSTPUnreported`.
- `internal/plugins/fib/vpp/routesource.go` - one priority for the routes of `ze-fib-vpp` in every VPP table (built by `spec-bgp-netns`; `startupconf.go` needs no change).
- `internal/plugins/fib/kernel/mplscontext_linux.go` - move `mplsContextPriority`/`mplsGuardPriority` from `1`/`2` to `1010`/`1011` on every router and update the conflict check to exempt the `l3mdev` rule at `1000`, added by Ze or by Linux, and `local` at `0` or `1001`.
- `internal/plugins/policyroute/` - two priority bands (`100..999` for members, `10000..19999` for the default instance) and the guard sets of each instance.
- `internal/plugins/iface/netlink/` - `netlink.Vrf`, `l3mdev` sysctls, the `l3mdev` rule at `1000` and the move of the local rule between `0` and `1001`, unreachable default guard, capability checks, `cross-connect` (`veth`) + `bridge`.
- `internal/plugins/iface/vpp/` - table lifecycle, rebind ordering, `fib.go` table-aware readback, tunnel underlay IDs, `fwmark` refusal, LCP mirroring, untagged `pipe` pairs.
- `internal/plugins/routingtable/yang/ze-routing-table-conf.yang` - on every router, accept an operator rule at `1100..9999` and at `20000..32765` without `30000`, and refuse it elsewhere.
- `deploy/kernel/runtime/` - enable `CONFIG_NET_L3_MASTER_DEV=y`, `CONFIG_NET_VRF=y`, `CONFIG_NF_CONNTRACK_ZONES=y`.

## Risks & Assumptions

| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Installed `7.3.0-ze` kernel lacks `CONFIG_NET_VRF`, `CONFIG_NET_L3_MASTER_DEV`, `CONFIG_NF_CONNTRACK_ZONES` | `netlink.Vrf` add returns `EOPNOTSUPP` | Enable all three `=y` in `deploy/kernel/runtime/` and register capability checks |
| R-2 | Omitting `linux_nl_plugin.so` breaks local multicast acceptance (OSPF hellos) on VPP `v26.06`; keeping it overrides `fib-vpp`, and `v26.06` has no config switch to turn off route copying | OSPF stays `Init` or `fib-vpp` routes overwritten | Resolved for the main table by `spec-bgp-netns`: `linux_nl_plugin.so` stays loaded, and `"ze-fib-vpp"` has a priority that outranks it. Prove it for the table of each instance |
| R-3 | `raw_l3mdev_accept=1` (Linux default) leaks non-default instance raw packets to unbound sockets in `default` | OSPF/BFD/raw sockets in `default` receive `red`'s packets | Set `net.ipv4.tcp_l3mdev_accept=0`, `udp_l3mdev_accept=0`, `raw_l3mdev_accept=0` via `sysctl` |
| R-4 | VPP rejects `sw_interface_set_table` with `VNET_API_ERROR_ADDRESS_FOUND_FOR_INTERFACE` | Live rebind fails | Remove addresses first, rebind both AFs, re-add addresses |
| R-5 | GoVPP `pipe` binapi not yet vendored | `interface cross-connect` on VPP fails to build | Vendor `pipe` package in a separate dependency commit (`ai/META-DECISIONS-SITUATIONAL.md`) |
| R-6 | Pinned `v26.06` `pipe` explicitly rejects tagged traffic (`"we do not support the tagged traffic"`) | VLANs on `cross-connect` fail | Refuse at verify under `vpp` (Option A); Phase 9 (`spec-vrf-vpp-advanced.md`) designs an alternative primitive |

## Wiring Test (MANDATORY)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| `network { instance red { table 1001; interface [ eth0.100 ]; } }` | -> | Shared `iface` creates `netlink.Vrf` / VPP tables and binds `eth0.100` | `test/plugin/ni-enslave.ci`, `test/vpp/vpp-vrf-enslave.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Non-default `network { instance red { table 1001; interface [ eth0.100 ]; } }` | Kernel creates `netlink.Vrf` (`table 1001`) and enslaves `eth0.100`; stub `leaf vrf` and `unimplementedVRFValidator` are deleted |
| AC-2 | Table ID outside `1000..1999`, duplicated, unit in two instances, instance name `default`, `all`, or `lo`, name > 15 bytes, or name clashing with an interface | Refused at config verify and `ze config validate` |
| AC-3 | Linux overlapping IP, PBR inside `red`, MPLS context/guard, operator `routing { rule }`, IPsec guard, and zero-instance routers | Every router has one layout: `pref 100..999` PBR on members (at most 900 rules, guarded by the sets of the instance's addresses), `pref 1000 l3mdev`, `pref 1010`/`1011` MPLS (conflict check exempts the `l3mdev` rule at `1000` and `local` at `0` or `1001`), `pref 1100..9999` and `20000..32765` without `30000` operator rules (refused elsewhere), `pref 10000..19999` PBR of the default instance (no guard), `pref 30000` IPsec. `lookup local` is at `pref 0` with no instance and at `1001` with one. The first instance adds the rule at `1001` before it deletes the one at `0`; the last one adds it at `0` with `Protocol: unix.RTPROT_KERNEL` before it deletes those at `1001` and `1000`. No other rule moves |
| AC-4 | `l3mdev` socket isolation sysctls, with an instance in the config | `net.ipv4.tcp_l3mdev_accept=0`, `udp_l3mdev_accept=0`, and `raw_l3mdev_accept=0` enforced; unbound raw socket in `default` receives no packets from `red` |
| AC-5 | Non-default Linux VRF table miss | High-metric `unreachable 0.0.0.0/0` and `unreachable ::/0` prevent fallthrough to `main` |
| AC-6 | Ze kernel config in `deploy/kernel/runtime/` | `CONFIG_NET_L3_MASTER_DEV=y`, `CONFIG_NET_VRF=y`, and `CONFIG_NF_CONNTRACK_ZONES=y` enabled; capability check reports missing options cleanly |
| AC-7 | WireGuard / GRE / IPIP / VXLAN tunnel in an instance | Kernel refuses a WireGuard `fwmark` in `0x50000..0x5FFFF` or `0x5a000000..0x5a00ffff`; VPP binds inner overlay via `sw_interface_set_table`, sets outer underlay table (`WireguardPeer.TableID`, `OuterTableID`, `TableID`, `EncapVrfID`), and refuses `wireguard fwmark` at verify and in `wireguard.go` |
| AC-8 | VPP IPv4/IPv6 table lifecycle, rebind-with-addresses, and reconnect | Creates IPv4+IPv6 tables before binding, never creates/deletes VPP's built-in table `0`, removes addresses before rebinding and re-adds after, withdraws routes and detaches interfaces before deleting tables, and reconciles via `ip_table_dump` / `sw_interface_get_table` |
| AC-9 | VPP `linux-nl` / `fib-vpp` multicast-safe resolution on `v26.06` | In the table of each instance, no route that Linux learned overrides one of `fib-vpp`, AND local multicast (OSPF hellos) still arrives on mirrored ports. One exception: a Linux route typed by hand comes first, `blackhole`, `unreachable` and `prohibit` included, and `ze doctor` names it (`doctor-fib-vpp-linux-route`). The proof is made for each table |
| AC-10 | The LCP device of an Ethernet port or a VLAN subinterface in a non-default instance (`spec-bgp-netns` makes the device) | The device is enslaved into the mirrored Linux l3mdev device when `vpp.lcp.enabled` is true, `vpp.lcp.netns == ""`, and `fib kernel` is enabled |
| AC-11 | VPP `interface bridge` | Skips `BridgeSetSTP(..., false)` when `BridgeSTPUnreported`; refuses explicit `stp true` at verify under `vpp` |
| AC-12 | `interface cross-connect <name>` (`port` x 2) on `kernel` | Lowers to Linux `veth` pair; supports untagged 2-instance, VLAN-multiplexed, and 3+-instance `interface bridge` + `cross-connect` + BGP; deletes both ports atomically; leaves existing `interface veth` untouched |
| AC-13 | `interface cross-connect <name>` (`port` x 2) on `vpp` (Option A) | Lowers to VPP `pipe` pair (`pipe_create` / `pipe_delete`) for untagged 2-instance point-to-point L3 links with TTL decrement and atomic teardown; refuses `vlan-id` units (`v26.06` `"we do not support the tagged traffic"`), 3+-instance bridging over `cross-connect`, and BGP/LCP across `cross-connect` at verify |
| AC-14 | `iface/vpp/fib.go` readbacks | `ListKernelRoutes`, `RouteLookup`, and `AddressIsLocal` accept and query a table ID instead of hardcoding `0` |
| AC-15 | `internal/core/vrfnet/` helper | `Listen` and `Dial` bind `SO_BINDTODEVICE` for non-default instances and bind nothing for `default` |
| AC-16 | Top-level `firewall` rule matching an enslaved unit (exact name or wildcard such as `eth0*`, Phase 3..7 gap) | Refused at config verify in Phase 3 (explaining Linux `iif` switch from unit to instance device); lifted in Phase 7 |
| AC-17 | Uplink in a non-default `network { instance }` with IPv6 RA `route-priority` or PPPoE client default route | `handleRouterDiscovered`, `handleRouterLost`, `handleLinkDownIPv6`, `handleLinkUpIPv6` (`register.go`) and `addNativeRoute`/`removeNativeRoute` (`pppoe_native_write.go`) install, remove, and change metrics in the owning instance's table, leaving no stale routes in `main` (shared with `spec-dhcp-learned-routes-table-and-next-hop.md`) |
| AC-18 | `VRRP`, `DHCP` (client/server), `LDP`, `RSVP-TE`, or `IPsec` configured on a unit enslaved to a non-default `network { instance }` (including an `IPsec` tunnel bound to a local IP address owned by an enslaved interface) | Refused at config verify starting in Phase 3 (beside the firewall refusal) so no non-VRF-aware feature is accepted once units can join an instance |
| AC-19 | Top-level (`default`-instance) `ospf` interface, `isis` interface, `static` route, or `bfd` interface binding (including a `default`-instance BGP peer naming an interface for its BFD session) naming an interface unit assigned to a non-default `network { instance }` | Permanently refused at config verify so default-instance OSPF/IS-IS/static/BFD can never run on an enslaved unit and leak routes or run sessions in `main` |
| AC-20 | Operator runs `show network instance` once Phase 3 tracks live bindings | Reports the live `interfaces` list for both `default` (all interfaces not assigned to a named instance) and each named instance (e.g., `red`) |

## TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestNetworkInstanceMembershipValidation` | `internal/component/iface/network_instance_test.go` | AC-1, AC-2 (table `1000..1999`, reserved `default`/`all`/`lo`, <= 15-byte name, interface collision, unique membership, stub `leaf vrf` gone) | |
| `TestVRFEnslaveRuleOrderAndSysctls` | `internal/plugins/iface/netlink/vrf_test.go` | AC-1, AC-3, AC-4, AC-5 (`1000`; the local rule moves from `0` to `1001` and back, new rule before old, and the one at `0` carries `Protocol: unix.RTPROT_KERNEL`; no move with zero instances; `tcp/udp/raw_l3mdev_accept=0`, unreachable defaults) | |
| `TestMPLSContextRulePriorities` | `internal/plugins/fib/kernel/mplscontext_test.go` | AC-3 (`1010`/`1011` on every router) | |
| `TestMPLSContextConflictCheckWithVRFAndMovedLocal` | `internal/plugins/fib/kernel/mplscontext_test.go` | AC-3 (conflict check exempts the `l3mdev` rule at `1000`, added by Ze or by Linux, and `local` at `0` or `1001`, still refuses unrelated unmarked rules `<= 1011`) | |
| `TestPolicyRouteBandsAndOperatorRuleRanges` | `internal/plugins/policyroute/`, `internal/plugins/routingtable/` | AC-3, with an instance and without one (> 900 rules on members and > 10,000 of the default instance refused; operator `routing { rule }` refused at `1..1099`, `10000..19999` and `30000`) | |
| `TestFirewallRuleOnEnslavedUnitRefusedUntilPhase7` | `internal/component/iface/network_instance_test.go` | AC-16 (exact names and wildcards such as `eth0*`) | |
| `TestUnownedFeaturesOnEnslavedUnitRefusedInPhase3` | `internal/component/iface/network_instance_test.go` | AC-18 (`VRRP`, `DHCP`, `LDP`, `RSVP-TE`, `IPsec` incl. local IP owned by enslaved unit) | |
| `TestDefaultProtocolsOnEnslavedUnitRefusedPermanently` | `internal/component/iface/network_instance_test.go` | AC-19 (default-instance `ospf`, `isis`, `static`, and `bfd` incl. default BGP peer BFD interface bindings naming enslaved unit) | |
| `TestShowNetworkInstanceInterfacesForDefaultAndNamed` | `internal/plugins/networkinstance/cmd_show_test.go` | AC-20 (live `interfaces` list for both `default` and named instances such as `red`) | |
| `TestIPv6RADefaultRouteLifecycleUsesInstanceTable` | `internal/component/iface/register_ra_test.go` | AC-17 (`handleRouterDiscovered`, `handleRouterLost`, `handleLinkDownIPv6`, `handleLinkUpIPv6`) | |
| `TestPPPoEClientDefaultRouteUsesInstanceTable` | `internal/component/iface/pppoe_native_consumer_test.go` | AC-17 (`addNativeRoute`, `removeNativeRoute`) | |
| `TestVRFNetListenAndDial` | `internal/core/vrfnet/vrfnet_test.go` | AC-15 | |
| `TestHostSideJoinsInstanceDevice` | `internal/component/iface/host_side_apply_test.go` | AC-10 | |
| `TestBridgeSTPSkippedOnVPPUnreported` | `internal/component/iface/config_apply_test.go` | AC-11 | |
| `TestVPPVRFTableLifecycle` | `internal/plugins/iface/vpp/vrf_test.go` | AC-8, AC-14 | |
| `TestCrossConnectValidation` | `internal/component/iface/cross_connect_test.go` | AC-12, AC-13 | |
| `TestVPPPipePair` | `internal/plugins/iface/vpp/pipe_test.go` | AC-13 | |
| `TestVPPWireguardFWMarkRefused` | `internal/plugins/iface/vpp/verify_wireguard_test.go` | AC-7 | |

### Boundary Tests
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `network instance table` | `1000..1999` | `1999` | `999` | `2000` |
| `network instance name` | `1..15` bytes | 15 bytes | 0 bytes | 16 bytes |
| `policyroute ip rule count`, members | `0..900` (`pref 100..999`) | `900` | N/A | `901` |
| `policyroute ip rule count`, default instance | `0..10000` (`pref 10000..19999`) | `10000` | N/A | `10001` |
| `routing rule priority` (operator), lower range | `1100..9999` | `9999` | `1099` | `10000` |
| `routing rule priority` (operator), upper range | `20000..32765` (excl. `30000` IPsec) | `32765` | `19999` | `32766` |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-enslave` | `test/plugin/ni-enslave.ci` | Kernel `netlink.Vrf`, unreachable defaults, overlapping-IP, PBR-in-instance, MPLS `1010`/`1011`, `raw_l3mdev_accept=0`, IPv6 RA `route-priority`, `show network instance` live `interfaces` for `default` and `red` (`option=needs-linux`) | |
| `ni-cross-connect` | `test/plugin/ni-cross-connect.ci` | Kernel `cross-connect` (2-instance, VLAN-multiplexed, 3-instance `bridge`, `option=needs-linux`) | |
| `vpp-vrf-enslave` | `test/vpp/vpp-vrf-enslave.ci` | VPP IPv4/IPv6 table lifecycle, LCP devices in the Linux VRF device of their instance, and the route priority of `fib-vpp` in the table of each instance | |
| `vpp-vrf-rebind` | `test/vpp/vpp-vrf-rebind.ci` | Live reload rebinds addressed VPP interface across instances | |
| `vpp-vrf-wireguard` | `test/vpp/vpp-vrf-wireguard.ci` | Inner/outer table separation and `fwmark` refusal | |
| `vpp-vrf-pipe` | `test/vpp/vpp-vrf-pipe.ci` | Untagged 2-instance VPP `pipe` `cross-connect` + Option A verify refusals | |

## Files to Modify
- `internal/core/vrfnet/` (new) - `SO_BINDTODEVICE` helper
- `internal/component/iface/yang/ze-iface-conf.yang` - delete stub `leaf vrf` and its `ze:validate "unimplemented-vrf"`; add `list cross-connect` (`ze:backend "kernel vpp"`, `list port` with `min-elements 2; max-elements 2;`); tighten `leaf fwmark` to `ze:backend "kernel"`
- `internal/component/config/validators.go`, `validators_register.go`, `validators_vrf_test.go` - delete `unimplementedVRFValidator`, its registration, and its test
- `internal/component/iface/host_side_apply.go` - put the LCP devices of an instance in its Linux VRF device
- `internal/component/iface/config_apply.go` - skip `BridgeSetSTP(..., false)` when `BridgeSTPUnreported` under `vpp`
- `internal/component/iface/register.go` - pass owning instance table ID in `handleRouterDiscovered`, `handleRouterLost`, `handleLinkDownIPv6`, and `handleLinkUpIPv6`
- `internal/component/iface/pppoe_native_write.go` - pass owning instance table ID in `addNativeRoute` and `removeNativeRoute`
- `docs/guide/ipsec.md` and `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - update `"never moves the local rule"` claims
- `internal/plugins/fib/kernel/mplscontext_linux.go` - move `mplsContextPriority`/`mplsGuardPriority` to `1010`/`1011` on every router and update conflict check to exempt the `l3mdev` rule at `1000`, added by Ze or by Linux, and `local` at `0` or `1001`
- `internal/plugins/policyroute/` - the bands `100..999` (members, at most 900 rules) and `10000..19999` (default instance, at most 10,000), and the guard sets
- `internal/plugins/routingtable/yang/ze-routing-table-conf.yang` - accept operator rule priorities `1100..9999` and `20000..32765` without `30000`, on every router
- `internal/plugins/iface/netlink/` - `vrf_linux.go`, `vrf_other.go` (for `ze-platform-vet`), `l3mdev` sysctls, capability checks
- `internal/plugins/iface/vpp/` - table lifecycle, `fib.go`, `wireguard.go`, `tunnel.go`, `vxlan.go`, `lcp.go`, `pipe.go`
- `deploy/kernel/runtime/` (`kernel.config`, `kernel.require`, `runtime.config`, `runtime.require`) - enable `CONFIG_NET_L3_MASTER_DEV=y`, `CONFIG_NET_VRF=y`, `CONFIG_NF_CONNTRACK_ZONES=y`

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `discarded-error-becomes-destructive.md` | 2026-12-22 | `fib vpp table-id` naming a table VPP does not hold |

## Checklist
- [ ] Full `/ze-spec` DESIGN completed (including `## Design documents` verdicts) before promotion to `ready`
- [ ] Linux integration (`option=needs-linux`) and VPP functional tests pass
- [ ] `ze-platform-vet` (`_other.go` counterparts) and `ze-iface-resolution-check` pass

## Disposition

| Field | Value |
|---|---|
| Date | 2026-12-27 |
| Checked at | `45baf110e6` |
| Verdict | REWORK |

All Linux kernel Phase 3 deliverables and `spec-bgp-netns` prerequisites have landed on `main` across closed sibling specs: Linux `netlink.Vrf` enslavement and `unimplemented-vrf` deletion (`e2204e092f`, `spec-vrf-3-linux-instances`), name/table validation (`e73002e508`, `211ef27576`), the unified Linux `ip rule` layout and MPLS/policyroute/routingtable priority bands (`6164d8af51`, `e2204e092f`, `66bd93ea82`), `l3mdev` socket isolation sysctls and unreachable defaults (`e2204e092f`), `deploy/kernel/runtime/` `CONFIG_NET_VRF` / `CONFIG_NET_L3_MASTER_DEV` / `CONFIG_NF_CONNTRACK_ZONES` (`c9a509056f`), Linux kernel `cross-connect` (`veth`) (`e2204e092f`), `internal/core/vrfnet/` (`2f9882bed7`, `97971d0290`, `3bff0ad888`), Phase 3..7 firewall/unowned-feature/permanent-default refusals (`71d912f619`, `af68981198`, `4cdc60b8e6`, `4002691029`), IPv6 RA / PPPoE table-aware default routes (`e2204e092f`), `show network instance` Linux row reporting (`211ef27576`), `fib-vpp` per-table routing and `fibSourcePriority = 0x10` (`33b011ea60`, `fe0ba4c4f3`), and `HostSideBackend` (`4038172668`, `spec-bgp-netns`).

What remains is the VPP Phase 3 scope plus lifting VPP named-instance refusals:
1. VPP IPv4+IPv6 table lifecycle, `sw_interface_set_table` ordering, live address-preserving rebind, teardown order, and reconnect reconciliation (`internal/plugins/iface/vpp/`) — AC-8.
2. VPP FIB readback table mapping (`ListKernelRoutes`, `RouteLookup`, `AddressIsLocal`) replacing `refuseNamedInstance` (`internal/plugins/iface/vpp/fib.go`, `fib_instance.go`) — AC-14.
3. VPP tunnel/WireGuard overlay-vs-underlay table separation and `wireguard fwmark` refusal (`ze-iface-conf.yang`, `internal/plugins/iface/vpp/{wireguard,tunnel,vxlan}.go`) — AC-7 (VPP half).
4. LCP TAP host-side Linux VRF mirroring and enslavement when `vpp.lcp.enabled && vpp.lcp.netns == ""` and `fib kernel` are active (`internal/component/iface/host_side_apply.go`, `internal/plugins/iface/vpp/{host_side,lcp}.go`) plus VPP `networkinstance` listener/dataplane/show updates (`internal/plugins/networkinstance/{dataplane,listener_address,cmd_show}.go`, `internal/component/iface/{instance_validate,instance_place}.go`) — AC-10, AC-20 (VPP).
5. Per-instance `fib-vpp` priority vs `linux-nl` and local multicast acceptance proof in non-default VPP tables (`internal/plugins/fib/vpp/`) plus resolving the open `2026-12-22` journal row in `plan/journal/discarded-error-becomes-destructive.md` — AC-9.
6. VPP `BridgeSetSTP(..., false)` skip on `BridgeSTPUnreported` (`internal/component/iface/config_apply.go`) and explicit `stp true` verify refusal under `vpp` — AC-11.
7. VPP `interface cross-connect` (`pipe_create`/`pipe_delete`) via vendored `go.fd.io/govpp/binapi/pipe` (separate dependency commit) with Option A verify refusals (`vlan-id`, 3+-instance bridging, BGP/LCP across `cross-connect`) — AC-13.

Smallest redesign for `main`: rework `plan/post-release/features/spec-vrf.md` from `skeleton` to `design` scoped strictly to the remaining VPP Phase 3 items above, add `## Existing Mechanisms` and `## Design documents`, update `## Files to Modify` and `## TDD Test Plan` accordingly, run `./le spec design check` and independent `ze-design-judge`, then implement and prove live on VPP v26.06.
