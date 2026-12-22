# Spec: vrf -- Network instance devices, tables, sockets, and interface binding

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Full VRF isolation is not yet offered; the August correction refuses the formerly silent schema-only leaf, so that old defect is not deferred again. |
| Depends | spec-vrf-2-route-tables.md, spec-bgp-netns.md |
| Phase | 3 |
| Updated | 2026-12-22 |

## Post-Compaction Recovery

**Re-read these after context compaction:**
1. This spec file
2. `plan/post-release/features/spec-vrf-0-umbrella.md`
3. `plan/post-release/features/spec-bgp-netns.md` (`vpp.lcp.netns` default `""`)
4. `internal/component/iface/yang/ze-iface-conf.yang` - stub `vrf` leaf, `list veth`, `list bridge`
5. `internal/component/iface/config_apply.go` - `SetupLCPPair` and `BridgeSetSTP`
6. `internal/component/vpp/startupconf.go` - `linux_nl_plugin.so` loading
7. `internal/plugins/fib/kernel/mplscontext_linux.go` - existing MPLS priorities `1` and `2`
8. `deploy/kernel/runtime/` - Ze kernel config and patches

## Task

Phase 3 child of `plan/post-release/features/spec-vrf-0-umbrella.md`. Lands **after** Phase 1 (schema, validation, phased refusals, `DataPlaneFeature` walk, CLI grammar) and Phase 2 (`spec-vrf-2-route-tables.md`: `locrib` + forked-plugin RPCs + `sysrib` + unambiguous wire `TableID` + `fib-kernel`/`fib-vpp` per-table keys), and **before** Phase 4 (nested config delivery, protocols, and services), so no routing protocol runs inside an instance before its devices, tables, rules, sysctls, and `vrfnet` socket helper exist. **Lifts Phase 1's verify refusal on named `network { instance }` blocks** (nested `bgp`/`ospf`/`isis`/`static` remain refused until Phase 4, `import` until Phase 6, and `route-distinguisher`/`route-target` until Phase 8b).

**The Linux half has a proposed design in another spec.** `plan/post-release/features/spec-vrf-3-linux-instances.md` designs AC-1 to AC-6, the Linux half of AC-7, AC-12, and AC-15 to AC-20. That split is a proposal, its choice C-1, and Thomas has not agreed to it. Until he answers, every goal and acceptance criterion stays in this spec.

**The default instance is table `254` everywhere in Ze**, on both data planes, and `0` names no table (`internal/core/networkinstance/registry.go`, `DefaultTableID`). On VPP, the main table is the VPP table that `fib vpp table-id` names, 0 by default, and a value in `1000..1999` is refused, because those numbers belong to instances. Thomas agreed to this on 2026-12-22: choice C-3 of `spec-vrf-2-route-tables.md`. `fib-vpp` maps `254` to that table where it calls VPP. Where this spec writes VPP's built-in table `0`, it is VPP's own number for the table that VPP always holds.

Interfaces stay VRF-free under top-level `interface { ... }` (owner choice, 2026-12-21). Membership lives in `network { instance <name> { table <1000..1999>; interface [ <unit> ... ]; } }`, so this spec **deletes** the schema-only stub `leaf vrf` in `ze-iface-conf.yang`, `unimplementedVRFValidator`, its registration, and `validators_vrf_test.go`.

- **Shared socket helper (`internal/core/vrfnet/`):** lands in Phase 3 (before Phase 4 protocols and services) providing `vrfnet.Listen` and `vrfnet.Dial` using `SO_BINDTODEVICE` (`default` binds no device).
- **Linux kernel backend (`internal/plugins/iface/netlink/` and `deploy/kernel/runtime/`):**
  - Enable `CONFIG_NET_L3_MASTER_DEV=y`, `CONFIG_NET_VRF=y`, and `CONFIG_NF_CONNTRACK_ZONES=y` in `deploy/kernel/runtime/` (`kernel.config`, `kernel.require`, `runtime.config`, `runtime.require` — currently off in the installed `7.3.0-ze` kernel) and register runtime capability checks (`register_link_requirements_linux.go`).
  - Create Linux `netlink.Vrf` master devices with manual `Table: N` (`1000..1999` from `iprule.VRFTables`; `default` is `RT_TABLE_MAIN` `254` with no device) and enslave member units via `LinkSetMaster`. Instance names MUST be at most 15 bytes (Linux `IFNAMSIZ-1`), MUST NOT be reserved names `default`, `all`, or `lo` (Linux always has a `lo` netdevice), and MUST NOT collide with any configured interface name.
  - Enforce socket-isolation sysctls via `sysctl`: `net.ipv4.tcp_l3mdev_accept=0`, `net.ipv4.udp_l3mdev_accept=0`, and `net.ipv4.raw_l3mdev_accept=0` (note `raw_l3mdev_accept` defaults to `1` in Linux, so leaving it untouched leaks non-default instance packets to unbound raw sockets in `default`, e.g., OSPF/BFD).
  - **Unified Linux FIB rule priority layout (fixes overlapping IPs, PBR inside an instance, MPLS `1`/`2`, operator rules, and IPsec `30000` together):**
    - Applied **only when at least one non-default `network { instance }` is configured**; routers with zero non-default instances keep `pref 0 lookup local`, MPLS `1`/`2`, and no 900-rule PBR cap untouched. **Phase 3 owns BOTH live transitions on a running router** (leaving graceful drain and VPP teardown to Phase 5): on `0 -> 1` non-default instance, install `pref 1000 l3mdev` and `pref 1001 lookup local`, swap MPLS rules (`1`/`2` -> `1010`/`1011`) inside `mplsContextState.mu` deleting each old selector before adding its replacement (because `ensureMPLSSelector` refuses a second rule for the same table, keeping a guard active fail-closed), then remove `pref 0 lookup local`; on `1 -> 0` non-default instances, restore `pref 0 lookup local` marked with **`Protocol: unix.RTPROT_KERNEL`** (so `ensureMPLSSelector`'s kernel-local exemption accepts it) **before** deleting `pref 1001` and `pref 1000` (make-before-break), then swap MPLS rules back (`1010`/`1011` -> `1`/`2`) under `mplsContextState.mu`.
    - `pref 100..999`: `policyroute` ONLY (max **900** rules **only when >= 1 non-default instance is configured**; config verify refuses > 900 `policyroute` `ip rule` entries when any non-default instance exists so rules never reach `1000`; guarded by nftables `fib daddr type != local` so PBR never steals local router packets; runs BEFORE `l3mdev` so PBR works **inside** non-default instances too).
    - `pref 1000`: `lookup [l3mdev-table]` (keeps overlapping IPs inside their instance).
    - `pref 1001`: `lookup local` (moved from `pref 0`, delivering `default` local traffic before MPLS and IPsec).
    - `pref 1010` / `pref 1011`: MPLS `mplsContextPriority` and `mplsGuardPriority` (moved from `1` / `2` in `internal/plugins/fib/kernel/mplscontext_linux.go` so they stay after `lookup local`). **The conflict check in `mplscontext_linux.go` MUST also be updated** (it currently exempts only `Priority == 0 && Table == RT_TABLE_LOCAL && Protocol == RTPROT_KERNEL` and refuses any unmarked rule `<= mplsGuardPriority`) so it exempts **both** Ze's `pref 1000 l3mdev` rule **and** Linux's kernel-auto-created `pref 1000 l3mdev` rule (`Protocol: unix.RTPROT_KERNEL`, inserted automatically when the first VRF device is created), plus the moved `pref 1001 lookup local` rule.
    - `pref 1020..32765` (excl. `30000`): ordinary operator `routing { rule }` entries — strictly after `lookup local` (`1001`) and MPLS (`1010`/`1011`) so unguarded operator rules cannot divert traffic meant for the router; verify refuses any operator `routing { rule }` with priority `< 1020` when a non-default `network { instance }` is configured.
    - `pref 30000`: `IPsecSourceGuardPriority` (unchanged, after `lookup local`).
    - `pref 32766`: `lookup main`.
    - Reserve `1000..1019` alongside `30000` in `internal/plugins/routingtable/yang/ze-routing-table-conf.yang`, and enforce the `>= 1020` floor whenever any non-default instance is configured.
  - **IPv6 RA and PPPoE client default routes (shared with `plan/post-release/features/spec-dhcp-learned-routes-table-and-next-hop.md`):** update `internal/component/iface/register.go` (`handleRouterDiscovered`, `handleRouterLost`, `handleLinkDownIPv6`, and `handleLinkUpIPv6`) so install, remove, and metric-change ALL carry the owning unit's `network { instance }` table ID (otherwise an uplink in `red` leaves stale routes or writes `::/0` into `main`). Update `internal/component/iface/pppoe_native_write.go` (`addNativeRoute` / `removeNativeRoute`) identically for PPPoE client IPv4 `0.0.0.0/0`. Coordinate with `spec-dhcp-learned-routes-table-and-next-hop.md` so RA/DHCP/PPPoE table placement is shared, not implemented twice.
  - **Firewall `iif` Phase 3..7 guard:** when Phase 3 enslaves `eth0.100` to `red`, Linux reports forwarded packets as `iif = red`, which would silently bypass an existing firewall rule matching `eth0.100`. Phase 3 refuses at config verify any `firewall` rule matching an enslaved unit — **both exact interface names and wildcard patterns such as `eth0*`** — and Phase 7 lifts that refusal once `from/to { network-instance }` and VRF-aware `iif` handling land.
  - **Permanent default-instance protocol/static/BFD refusal on enslaved units:** permanently refuse at config verify any top-level (`default`-instance) `ospf` interface, `isis` interface, `static` route, or `bfd` interface binding (including a `default`-instance BGP peer naming an interface for its BFD session) naming an interface unit assigned to a non-default `network { instance }`, so default OSPF/IS-IS/static/BFD can never run on an enslaved unit and leak routes or run sessions in `main`.
  - **Unowned-feature refusals on enslaved units (moved from Phase 4):** beside the firewall guard, Phase 3 refuses at config verify **`VRRP`, `DHCP` (client/server), `LDP`, `RSVP-TE`, and `IPsec`** configured on any interface unit enslaved to a non-default `network { instance }`, so no non-VRF-aware feature is silently accepted once Phase 3 allows `eth0.100` to join `red`. For **`IPsec`**, also refuse tunnels bound to a **local IP address owned by an enslaved interface** (not only tunnels naming the interface directly).
  - **IPsec docs:** update `docs/guide/ipsec.md` and `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` where both state Ze `"never moves the local rule"`.
  - Install high-metric `unreachable 0.0.0.0/0` and `unreachable ::/0` routes in every non-default Linux VRF table so lookup misses never fall through to `main`.
  - **Limit on SRv6 routes:** when an encapsulation names no table, Linux looks the outer packet up by the routing rules and the packet's mark. A kernel without Ze's patch `deploy/kernel/runtime/patches/0014-seg6-forward-ttl.patch` also uses the ingress device for a forwarded packet, so for a packet from an enslaved unit it looks for the SID in the instance's table (`docs/architecture/fib/fib-depth-4-srv6.md`, "Facts": read in the v7.3 source, not run).
  - Support `interface cross-connect <name>` (`port <name>` x 2, lowered to Linux `veth` pairs, leaving existing kernel-only `interface veth` untouched) including `vlan-id` units, 3+-instance `interface bridge` + `cross-connect`, and BGP peering.
  - Coordinate WireGuard `fwmark` rules without colliding with `policyroute`'s fwmark range (`0x50000..0x5FFFF`).
  - Carry the Ze kernel patch requirement (owner choice, 2026-12-20; overlapping two-way allowed with depth cap and mandatory bounce-drop tests, 2026-12-21) for static `next-table <instance>` in `deploy/kernel/runtime/patches/` (self-contained `lwtunnel` action with bounded recursion depth and route-cache invalidation, `vishvananda/netlink` patch, and runtime capability check refusing cleanly on stock distribution kernels).

- **VPP backend (`internal/plugins/iface/vpp/`, `internal/component/vpp/`, `internal/component/iface/`):**
  - **Multicast-safe `linux_nl_plugin.so` / `fib-vpp` resolution on pinned VPP `v26.06`:** DO NOT blindly omit `linux_nl_plugin.so` — in VPP `v26.06` it also enables local multicast acceptance on mirrored ports (without it, OSPF hellos can stop arriving), and `linux-nl` has only three settings (all for buffers and batching), so route copying cannot be disabled via config. In addition, `startupconf.go` does not currently know whether `fib vpp` is configured (and changing startup plugins requires a VPP restart). Phase 3 design MUST pick a verified solution on pinned `v26.06`: (a) ensure `fib-vpp`'s single `"ze-fib-vpp"` FIB source priority outranks `linux-nl`, or (b) omit `linux_nl_plugin.so` and install explicit local multicast punt/accept entries, wiring `startupconf.go` to the active FIB backend config.
  - **Require `spec-bgp-netns.md` (`vpp.lcp.netns == ""`) and `fib kernel` for host services:** Ze cannot bind inside `"dataplane"`. Mirror non-default instances hosting Linux services/listeners onto matching Linux l3mdev VRF devices (same table ID) and enslave their LCP TAP shadows only when router-wide `vpp.lcp.enabled` is true, `vpp.lcp.netns == ""`, `fib kernel` is enabled for host return routes, and the instance has LCP-shadowed interfaces.
  - **Extend `SetupLCPPair` to `ethernet` (and VLAN subinterfaces):** `internal/component/iface/config_apply.go` currently calls `SetupLCPPair` only for `dummy` and `bond`; extend it to `ethernet` and VLAN subinterfaces.
  - **Bridge STP fix:** in `internal/component/iface/config_apply.go`, skip `BridgeSetSTP(..., false)` when `BridgeSTPUnreported` under `vpp`, while refusing explicit `stp true` at verify under `vpp`.
  - Create and delete VPP IPv4 and IPv6 tables (`ip_table_add_del` with `IsIP6: false` and `IsIP6: true`, `TableID: N`, `Name: <instance>`; VPP's built-in table `0` is never created or deleted). **Phase 3 is the sole owner of VPP teardown ordering** (withdraw routes, detach/delete interfaces including `pipe` `cross-connect` pairs and LCP shadows, then `ip_table_add_del(IsAdd: false)`); Phase 5 (`spec-vrf-5-dynamic.md`) performs graceful drain and listener stop before invoking this teardown. Phase 3 also adds live `interfaces` membership to `show network instance` (omitted in Phase 1) covering both `default` and each named instance.
  - Bind units and VLAN subinterfaces via `sw_interface_set_table` for both AFs with strict ordering: create tables before binding; bind before `sw_interface_add_del_address`; on live reload rebind, remove addresses first, call `sw_interface_set_table` for both AFs, then re-add addresses; on teardown, withdraw Ze routes and detach/delete interfaces before `ip_table_add_del(IsAdd: false)`.
  - Reconcile live VPP tables and bindings on boot and reconnect using `ip_table_dump` and `sw_interface_get_table`.
  - Extend `ListKernelRoutes`, `RouteLookup`, and `AddressIsLocal` in `internal/plugins/iface/vpp/fib.go` to accept a table ID instead of hardcoding `TableID: 0`.
  - Separate WireGuard and tunnel inner overlay instance (`sw_interface_set_table`) from outer underlay table (`WireguardPeer.TableID`, `GreTunnel.OuterTableID`, `IpipTunnel.TableID`, `VxlanAddDelTunnelV3.EncapVrfID`), and refuse Linux `wireguard fwmark` under `vpp`.
  - **Option A `interface cross-connect` boundaries (owner choice, 2026-12-21):** implement VPP `pipe` pairs (`pipe_create` / `pipe_delete`, vendoring GoVPP's `pipe` binapi in a separate dependency commit) behind `interface cross-connect <name>` (`port <name>` x 2, `ze:backend "kernel vpp"`) for **untagged 2-instance point-to-point L3 links**, registering both `port` names as `configured-interface` targets. Pinned VPP `v26.06` `pipe` source confirms `"we do not support the tagged traffic"`; refuse `vlan-id` units on `cross-connect`, 3+-instance bridging over `cross-connect`, and BGP/LCP across `cross-connect` at verify under `vpp` (tracked in Phase 9, `spec-vrf-vpp-advanced.md`).

Route table isolation (`locrib` + forked-plugin RPCs + `sysrib`), relaxing `route_view_output.go`, unambiguous wire `TableID` and `NextHopTableID` (`254` = `default`, `0` = missing/unset), and table-scoped VPP stale sweeping belong to Phase 2 (`spec-vrf-2-route-tables.md`). Services and outbound clients belong to Phase 4 (`spec-vrf-4-protocols-and-services.md`, `spec-vrf-management-listeners.md`).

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
- [x] `internal/component/vpp/startupconf.go` (`buildStartupConf`) - unconditionally loads `linux_nl_plugin.so` whenever `vpp.lcp.enabled` is true and does not know whether `fib vpp` is configured.
- [x] `internal/component/iface/config_apply.go` (`applyConfigPass`) - calls `SetupLCPPair` only for `dummy` and `bond` (never `ethernet`); calls `BridgeSetSTP` whenever `BridgeSTPUnreported`.
- [x] `internal/core/iprule/iprule.go` (`VRFTables`, `PolicyRouteAutoTables`, `IPsecSourceGuardTables`, `IPsecSourceGuardPriority`) - reserves `1000..1999`, `2000..2999`, `3000..3999`, priority `30000`.
- [x] `internal/plugins/routingtable/yang/ze-routing-table-conf.yang` - permits operator rule priorities `1..32765`, overlapping system band `1000..1019`.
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
- Enable Linux kernel VRF/conntrack-zone options in `deploy/kernel/runtime/`, enforce `tcp/udp/raw_l3mdev_accept=0`, install `pref 1000`/`1001`/`1010`/`1011` rule layout, install unreachable defaults.
- Resolve VPP `linux_nl_plugin.so` multicast/route-copy conflict on `v26.06`, extend `SetupLCPPair` to Ethernet, fix `BridgeSetSTP` on VPP, implement VPP table lifecycle and untagged `pipe` `cross-connect`.

## Data Flow (MANDATORY)

### Entry Point
- Top-level `interface { ... }` (VRF-free, including `cross-connect` and `bridge`) plus `network { instance <name> { table <1000..1999>; interface [ <unit> ... ]; } }`.

### Transformation Path
1. Receive validated `network { instance }` registry from Phase 1 (instance names 1..15 bytes, not `default`/`all`/`lo`, no collision with interface names, unique `table` IDs `1000..1999`, unique unit membership).
2. **Kernel apply:** enforce `tcp/udp/raw_l3mdev_accept=0`; **when at least one non-default instance is configured**, handle both live transitions (owned here in Phase 3): `0 -> 1` installs `pref 1000 l3mdev` and `pref 1001 lookup local`, swaps MPLS rules `1`/`2` -> `1010`/`1011` inside `mplsContextState.mu` (deleting each old selector before adding its replacement, with updated conflict check), and removes `pref 0`; `1 -> 0` restores `pref 0 lookup local` with `Protocol: unix.RTPROT_KERNEL` before deleting `pref 1001`/`1000` (make-before-break) and swaps MPLS rules `1010`/`1011` -> `1`/`2`; create `netlink.Vrf` (`Table: N`); install high-metric `unreachable 0.0.0.0/0` and `unreachable ::/0` in every non-default table; enslave member units (`LinkSetMaster`); pass owning table ID in `handleRouterDiscovered`/`handleRouterLost`/`handleLinkDownIPv6`/`handleLinkUpIPv6` and `pppoe_native_write.go` (`addNativeRoute`/`removeNativeRoute`); create `veth` pairs for `interface cross-connect` and Linux `bridge` for 3+-instance stitching.
3. **VPP apply:** configure multicast-safe `linux-nl` / `fib-vpp` startup behavior; create IPv4+IPv6 tables (`ip_table_add_del`) before binding (`sw_interface_set_table` for both AFs), and bind before adding addresses; create untagged `pipe` pairs (`pipe_create`) for `interface cross-connect`; extend `SetupLCPPair` to `ethernet` + VLAN subinterfaces; set tunnel underlay table IDs; skip `BridgeSetSTP(..., false)` on `BridgeSTPUnreported`.
4. **VPP live reload rebind:** remove addresses, call `sw_interface_set_table` for both AFs, re-add addresses.
5. **VPP reconnect reconciliation:** reconcile tables and bindings via `ip_table_dump` and `sw_interface_get_table`.
6. **Teardown:** withdraw routes, detach/delete member units (and `cross-connect` pairs atomically, bridge memberships, LCP shadows), then delete non-default VPP IPv4/IPv6 tables (`IsAdd: false`) or Linux `netlink.Vrf` device.
7. **LCP VRF mirroring (VPP):** when router-wide `vpp.lcp.enabled` is true, `vpp.lcp.netns == ""`, `fib kernel` is enabled, and a non-default instance has LCP-shadowed interfaces, create the matching Linux l3mdev VRF device (same table ID) and enslave each TAP shadow to it.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config <-> single shared `iface` | `network { instance }` registry -> Linux l3mdev or VPP IP tables | [ ] |
| `iface` <-> `sysrib` / `fib` | explicit `TableID` owned by `spec-vrf-2-route-tables.md` | [ ] |
| `iface/vpp` <-> VPP startup | multicast-safe `linux-nl` / `fib-vpp` config wired to active FIB backend | [ ] |
| `iface/vpp` <-> Linux l3mdev (LCP) | TAP shadow enslaved to mirrored Linux VRF device (`vpp.lcp.netns == ""`) | [ ] |
| Phase 4 protocols/services <-> kernel | `internal/core/vrfnet/` `SO_BINDTODEVICE` | [ ] |

### Integration Points
- `internal/core/vrfnet/` (new) - shared `SO_BINDTODEVICE` helper for Phase 4.
- `internal/component/iface/` - delete stub `leaf vrf`, add `list cross-connect` (`port` x 2, `configured-interface` target), pass owning instance table ID in `register.go` (`handleRouterDiscovered`, `handleRouterLost`, `handleLinkDownIPv6`, `handleLinkUpIPv6`) and `pppoe_native_write.go` (`addNativeRoute`, `removeNativeRoute`), extend `SetupLCPPair` to `ethernet`, skip `BridgeSetSTP(..., false)` on VPP when `BridgeSTPUnreported`.
- `internal/component/vpp/startupconf.go` - multicast-safe `linux-nl` / `fib-vpp` resolution aware of active FIB backend.
- `internal/plugins/fib/kernel/mplscontext_linux.go` - move `mplsContextPriority`/`mplsGuardPriority` from `1`/`2` to `1010`/`1011` and update the conflict check to exempt both Ze's and Linux's kernel-auto-created `1000` `l3mdev` rule and `1001` `local`.
- `internal/plugins/iface/netlink/` - `netlink.Vrf`, `l3mdev` sysctls, `pref 1000`/`1001` rule manager (active only when >= 1 non-default instance exists), unreachable default guard, capability checks, `cross-connect` (`veth`) + `bridge`.
- `internal/plugins/iface/vpp/` - table lifecycle, rebind ordering, `fib.go` table-aware readback, tunnel underlay IDs, `fwmark` refusal, LCP mirroring, untagged `pipe` pairs.
- `internal/plugins/routingtable/yang/ze-routing-table-conf.yang` - reserve rule priorities `1000..1019` alongside `30000`, enforce `>= 1020` for operator rules when any non-default instance exists, and enforce `<= 900` `policyroute` rules (`100..999`).
- `deploy/kernel/runtime/` - enable `CONFIG_NET_L3_MASTER_DEV=y`, `CONFIG_NET_VRF=y`, `CONFIG_NF_CONNTRACK_ZONES=y` and add `next-table` patch under `patches/`.

## Risks & Assumptions

| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Installed `7.3.0-ze` kernel lacks `CONFIG_NET_VRF`, `CONFIG_NET_L3_MASTER_DEV`, `CONFIG_NF_CONNTRACK_ZONES` | `netlink.Vrf` add returns `EOPNOTSUPP` | Enable all three `=y` in `deploy/kernel/runtime/` and register capability checks |
| R-2 | Omitting `linux_nl_plugin.so` breaks local multicast acceptance (OSPF hellos) on VPP `v26.06`; keeping it overrides `fib-vpp`, and `v26.06` has no config switch to turn off route copying | OSPF stays `Init` or `fib-vpp` routes overwritten | Resolve on pinned `v26.06` during Phase 3 design (outrank `linux-nl` with `"ze-fib-vpp"` FIB source priority, or omit `linux_nl_plugin.so` and install explicit local multicast punts); wire `startupconf.go` to active FIB backend |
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
| AC-3 | Linux overlapping IP, PBR inside `red`, MPLS context/guard, operator `routing { rule }`, IPsec guard, and zero-instance routers | With zero non-default instances, `pref 0 lookup local`, MPLS `1`/`2`, and no 900-rule PBR cap stay untouched. Phase 3 owns both live transitions: `0 -> 1` swaps MPLS `1`/`2` -> `1010`/`1011` under `mplsContextState.mu` (deleting old selector before adding new) before removing `pref 0`; `1 -> 0` restores `pref 0` with `Protocol: unix.RTPROT_KERNEL` before deleting `pref 1001`/`1000` and swaps MPLS back. Active layout: `pref 100..999` PBR only (max 900 rules; `fib daddr type != local`), `pref 1000 l3mdev`, `pref 1001 lookup local`, `pref 1010`/`1011` MPLS (conflict check exempts both Ze's and Linux's kernel-auto-created `1000` `l3mdev` rule plus moved `1001` `local`), `pref 1020..32765` operator rules (`< 1020` refused), `pref 30000` IPsec |
| AC-4 | `l3mdev` socket isolation sysctls | `net.ipv4.tcp_l3mdev_accept=0`, `udp_l3mdev_accept=0`, and `raw_l3mdev_accept=0` enforced; unbound raw socket in `default` receives no packets from `red` |
| AC-5 | Non-default Linux VRF table miss | High-metric `unreachable 0.0.0.0/0` and `unreachable ::/0` prevent fallthrough to `main` |
| AC-6 | Ze kernel config in `deploy/kernel/runtime/` | `CONFIG_NET_L3_MASTER_DEV=y`, `CONFIG_NET_VRF=y`, and `CONFIG_NF_CONNTRACK_ZONES=y` enabled; capability check reports missing options cleanly |
| AC-7 | WireGuard / GRE / IPIP / VXLAN tunnel in an instance | Kernel coordinates `fwmark` cleanly; VPP binds inner overlay via `sw_interface_set_table`, sets outer underlay table (`WireguardPeer.TableID`, `OuterTableID`, `TableID`, `EncapVrfID`), and refuses `wireguard fwmark` at verify and in `wireguard.go` |
| AC-8 | VPP IPv4/IPv6 table lifecycle, rebind-with-addresses, and reconnect | Creates IPv4+IPv6 tables before binding, never creates/deletes VPP's built-in table `0`, removes addresses before rebinding and re-adds after, withdraws routes and detaches interfaces before deleting tables, and reconciles via `ip_table_dump` / `sw_interface_get_table` |
| AC-9 | VPP `linux-nl` / `fib-vpp` multicast-safe resolution on `v26.06` | `fib-vpp` routes are never overridden by `linux-nl`, AND local multicast (OSPF hellos) still arrives on mirrored ports; `startupconf.go` knows the active FIB backend |
| AC-10 | VPP `SetupLCPPair` on Ethernet and VLAN subinterfaces | Creates TAP shadow enslaved into mirrored Linux l3mdev device when `vpp.lcp.enabled` is true, `vpp.lcp.netns == ""`, and `fib kernel` is enabled |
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
| `TestVRFEnslaveRuleOrderAndSysctls` | `internal/plugins/iface/netlink/vrf_test.go` | AC-1, AC-3, AC-4, AC-5 (`1000`/`1001`, zero-instance no-op, make-before-break revert, `tcp/udp/raw_l3mdev_accept=0`, unreachable defaults) | |
| `TestMPLSContextRulePriorities` | `internal/plugins/fib/kernel/mplscontext_test.go` | AC-3 (`1010`/`1011` after `1001` `local`) | |
| `TestMPLSContextConflictCheckWithVRFAndMovedLocal` | `internal/plugins/fib/kernel/mplscontext_test.go` | AC-3 (conflict check exempts both Ze's and Linux's kernel-auto-created `1000` `l3mdev` rule and `1001` `local`, still refuses unrelated unmarked rules `<= 1011`) | |
| `TestMPLSContextLiveReprioritizeAndKernelLocalRestore` | `internal/plugins/fib/kernel/mplscontext_test.go` | AC-3 (deletes old selector before adding new under `mplsContextState.mu`; restored `pref 0` carries `Protocol: unix.RTPROT_KERNEL`) | |
| `TestPolicyRouteMax900CapAndOperatorRuleFloor` | `internal/plugins/routingtable/validate_test.go` | AC-3 (> 900 `policyroute` rules and operator `routing { rule }` `< 1020` refused only when >= 1 non-default instance exists) | |
| `TestFirewallRuleOnEnslavedUnitRefusedUntilPhase7` | `internal/component/iface/network_instance_test.go` | AC-16 (exact names and wildcards such as `eth0*`) | |
| `TestUnownedFeaturesOnEnslavedUnitRefusedInPhase3` | `internal/component/iface/network_instance_test.go` | AC-18 (`VRRP`, `DHCP`, `LDP`, `RSVP-TE`, `IPsec` incl. local IP owned by enslaved unit) | |
| `TestDefaultProtocolsOnEnslavedUnitRefusedPermanently` | `internal/component/iface/network_instance_test.go` | AC-19 (default-instance `ospf`, `isis`, `static`, and `bfd` incl. default BGP peer BFD interface bindings naming enslaved unit) | |
| `TestShowNetworkInstanceInterfacesForDefaultAndNamed` | `internal/plugins/networkinstance/cmd_show_test.go` | AC-20 (live `interfaces` list for both `default` and named instances such as `red`) | |
| `TestIPv6RADefaultRouteLifecycleUsesInstanceTable` | `internal/component/iface/register_ra_test.go` | AC-17 (`handleRouterDiscovered`, `handleRouterLost`, `handleLinkDownIPv6`, `handleLinkUpIPv6`) | |
| `TestPPPoEClientDefaultRouteUsesInstanceTable` | `internal/component/iface/pppoe_native_consumer_test.go` | AC-17 (`addNativeRoute`, `removeNativeRoute`) | |
| `TestVRFNetListenAndDial` | `internal/core/vrfnet/vrfnet_test.go` | AC-15 | |
| `TestSetupLCPPairEthernet` | `internal/component/iface/config_apply_test.go` | AC-10 | |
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
| `policyroute ip rule count` (when >= 1 non-default instance) | `1..900` (`pref 100..999`) | `900` | N/A | `901` |
| `routing rule priority` (operator, when >= 1 non-default instance) | `1020..32765` (excl. `30000` IPsec) | `32765` | `1019` | `32766` |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-enslave` | `test/plugin/ni-enslave.ci` | Kernel `netlink.Vrf`, unreachable defaults, overlapping-IP, PBR-in-instance, MPLS `1010`/`1011`, `raw_l3mdev_accept=0`, IPv6 RA `route-priority`, `show network instance` live `interfaces` for `default` and `red` (`option=needs-linux`) | |
| `ni-cross-connect` | `test/plugin/ni-cross-connect.ci` | Kernel `cross-connect` (2-instance, VLAN-multiplexed, 3-instance `bridge`, `option=needs-linux`) | |
| `vpp-vrf-enslave` | `test/vpp/vpp-vrf-enslave.ci` | VPP IPv4/IPv6 table lifecycle, Ethernet LCP mirroring, multicast-safe `linux-nl` / `fib-vpp` | |
| `vpp-vrf-rebind` | `test/vpp/vpp-vrf-rebind.ci` | Live reload rebinds addressed VPP interface across instances | |
| `vpp-vrf-wireguard` | `test/vpp/vpp-vrf-wireguard.ci` | Inner/outer table separation and `fwmark` refusal | |
| `vpp-vrf-pipe` | `test/vpp/vpp-vrf-pipe.ci` | Untagged 2-instance VPP `pipe` `cross-connect` + Option A verify refusals | |

## Files to Modify
- `internal/core/vrfnet/` (new) - `SO_BINDTODEVICE` helper
- `internal/component/iface/yang/ze-iface-conf.yang` - delete stub `leaf vrf` and its `ze:validate "unimplemented-vrf"`; add `list cross-connect` (`ze:backend "kernel vpp"`, `list port` with `min-elements 2; max-elements 2;`); tighten `leaf fwmark` to `ze:backend "kernel"`
- `internal/component/config/validators.go`, `validators_register.go`, `validators_vrf_test.go` - delete `unimplementedVRFValidator`, its registration, and its test
- `internal/component/iface/config_apply.go` - extend `SetupLCPPair` to `ethernet` + VLAN subinterfaces; skip `BridgeSetSTP(..., false)` when `BridgeSTPUnreported` under `vpp`
- `internal/component/iface/register.go` - pass owning instance table ID in `handleRouterDiscovered`, `handleRouterLost`, `handleLinkDownIPv6`, and `handleLinkUpIPv6`
- `internal/component/iface/pppoe_native_write.go` - pass owning instance table ID in `addNativeRoute` and `removeNativeRoute`
- `docs/guide/ipsec.md` and `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - update `"never moves the local rule"` claims
- `internal/component/vpp/startupconf.go` - multicast-safe `linux-nl` / `fib-vpp` config aware of active FIB backend
- `internal/plugins/fib/kernel/mplscontext_linux.go` - move `mplsContextPriority`/`mplsGuardPriority` to `1010`/`1011` and update conflict check to exempt both Ze's and Linux's kernel-auto-created `1000` `l3mdev` rule and `1001` `local`
- `internal/plugins/routingtable/yang/ze-routing-table-conf.yang` - reserve rule priorities `1000..1019`, enforce `>= 1020` for operator rules when any non-default instance exists, and cap `policyroute` at 900 rules (`100..999`)
- `internal/plugins/iface/netlink/` - `vrf_linux.go`, `vrf_other.go` (for `ze-platform-vet`), `l3mdev` sysctls, capability checks
- `internal/plugins/iface/vpp/` - table lifecycle, `fib.go`, `wireguard.go`, `tunnel.go`, `vxlan.go`, `lcp.go`, `pipe.go`
- `deploy/kernel/runtime/` (`kernel.config`, `kernel.require`, `runtime.config`, `runtime.require`, `patches/`) - enable `CONFIG_NET_L3_MASTER_DEV=y`, `CONFIG_NET_VRF=y`, `CONFIG_NF_CONNTRACK_ZONES=y` and carry `next-table` kernel patch

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `discarded-error-becomes-destructive.md` | 2026-12-22 | `fib vpp table-id` naming a table VPP does not hold |

## Checklist
- [ ] Full `/ze-spec` DESIGN completed (including `## Design documents` verdicts) before promotion to `ready`
- [ ] Linux integration (`option=needs-linux`) and VPP functional tests pass
- [ ] `ze-platform-vet` (`_other.go` counterparts) and `ze-iface-resolution-check` pass
