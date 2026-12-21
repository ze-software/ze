# Spec: vrf -- Network instance devices, tables, and interface binding

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Full VRF isolation is not yet offered; the August correction refuses the formerly silent schema-only leaf, so that old defect is not deferred again. |
| Depends | spec-vrf-0-umbrella.md |
| Phase | 2 |
| Updated | 2026-12-21 |

## Post-Compaction Recovery

**Re-read these after context compaction:**
1. This spec file
2. `plan/post-release/features/spec-vrf-0-umbrella.md`
3. `internal/component/iface/yang/ze-iface-conf.yang` - stub `vrf` leaf, `list veth`, `list bridge`
4. `internal/component/iface/config_apply.go` - `SetupLCPPair` and `BridgeSetSTP`
5. `internal/component/vpp/startupconf.go` - `linux_nl_plugin.so` loading
6. `internal/plugins/iface/netlink/` and `internal/plugins/iface/vpp/`

## Task

Phase 2 child of `plan/post-release/features/spec-vrf-0-umbrella.md`. Owns the single shared `iface` component's `network { instance <name> }` device/table lifecycle, interface unit binding, kernel config requirements, Linux `ip rule` priority layout, VPP LCP/STP fixes, and `interface cross-connect` (`port` x 2) across both Linux kernel and VPP (both post-release per `ai/META-DECISIONS.md`).

Interfaces stay VRF-free under top-level `interface { ... }` (owner choice, 2026-12-21). Membership lives in `network { instance <name> { table <1000..1999>; interface [ <unit> ... ]; } }`, so this spec **deletes** the schema-only stub `leaf vrf` in `ze-iface-conf.yang`, `unimplementedVRFValidator`, its registration, and `validators_vrf_test.go` in the same change that enables real `network { instance }` membership.

- **Linux kernel backend (`internal/plugins/iface/netlink/` and kernel config):**
  - Enable `CONFIG_NET_L3_MASTER_DEV=y`, `CONFIG_NET_VRF=y`, and `CONFIG_NF_CONNTRACK_ZONES=y` in Ze's kernel config (currently off in the installed `7.3.0-ze` kernel) and register runtime capability checks (`register_link_requirements_linux.go`).
  - Create Linux `netlink.Vrf` master devices with manual `Table: N` (`1000..1999` from `iprule.VRFTables`, no duplicate `routing { table }` entry; `default` is `RT_TABLE_MAIN` `254` with no device) and enslave member units via `LinkSetMaster`.
  - Reorder Linux FIB rules (owner choice, 2026-12-21, Option A): install `pref 10` (`lookup [l3mdev-table]`) and `pref 50` (`lookup local`), deleting kernel defaults `pref 0` and `pref 1000`. Preserves `policyroute` (`pref 100+`) and `IPsecSourceGuardPriority` (`pref 30000`) after `lookup local`. Reserve priorities `1..99` for system rules in `ze-routing-table-conf.yang`.
  - Install high-metric `unreachable 0.0.0.0/0` and `unreachable ::/0` routes in every non-default Linux VRF table so lookup misses never fall through to `main`.
  - Support `interface cross-connect <name>` (`port <name>` x 2, lowered to Linux `veth` pairs, keeping existing kernel-only `interface veth` untouched) including `vlan-id` units, 3+-instance `interface bridge` + `cross-connect`, and BGP peering.
  - Coordinate WireGuard `fwmark` rules without colliding with `policyroute`'s fwmark range (`0x50000..0x5FFFF`).
  - Carry the Ze kernel patch requirement (owner choice, 2026-12-20; per-prefix cycle rule 2026-12-21) for static `next-table <instance>` (~300-500 line self-contained `lwtunnel` action with bounded recursion depth and route-cache invalidation, `vishvananda/netlink` patch, and runtime capability check refusing cleanly on stock distribution kernels).

- **VPP backend (`internal/plugins/iface/vpp/`, `internal/component/vpp/`, `internal/component/iface/`):**
  - **Disable `linux_nl_plugin.so` when `fib-vpp` owns VPP routes:** in `internal/component/vpp/startupconf.go`, keep `tap_plugin.so` and `linux_cp_plugin.so` for TAP punt/inject, but omit `linux_nl_plugin.so` so host-side `fib-kernel` routes for mirrored l3mdev VRF devices cannot be mirrored back into VPP and override `fib-vpp`.
  - **Extend `SetupLCPPair` to `ethernet` (and VLAN subinterfaces):** `internal/component/iface/config_apply.go` currently calls `SetupLCPPair` only for `dummy` and `bond`; extend it to `ethernet` and VLAN subinterfaces so management listeners work on Ethernet ports.
  - **Bridge STP fix:** in `internal/component/iface/config_apply.go`, skip `BridgeSetSTP(..., false)` when `BridgeSTPUnreported` under `vpp` (avoiding commit failure), while refusing explicit `stp true` at verify under `vpp`.
  - Create and delete VPP IPv4 and IPv6 tables (`ip_table_add_del` with `IsIP6: false` and `IsIP6: true`, `TableID: N`, `Name: <instance>`; table `0` is built-in `default` and is never created or deleted).
  - Bind units and VLAN subinterfaces via `sw_interface_set_table` for both AFs with strict ordering: create tables before binding; bind before `sw_interface_add_del_address`; on live reload rebind, remove addresses first, call `sw_interface_set_table` for both AFs, then re-add addresses; on teardown, withdraw Ze routes and detach/delete interfaces before `ip_table_add_del(IsAdd: false)`.
  - Reconcile live VPP tables and bindings on boot and reconnect using `ip_table_dump` and `sw_interface_get_table`.
  - Extend `ListKernelRoutes`, `RouteLookup`, and `AddressIsLocal` in `internal/plugins/iface/vpp/fib.go` to accept a table ID instead of hardcoding `TableID: 0`.
  - Separate WireGuard and tunnel inner overlay instance (`sw_interface_set_table`) from outer underlay table (`WireguardPeer.TableID`, `GreTunnel.OuterTableID`, `IpipTunnel.TableID`, `VxlanAddDelTunnelV3.EncapVrfID`), and refuse Linux `wireguard fwmark` under `vpp` (`ze:backend "kernel"` plus defense-in-depth refusal in `internal/plugins/iface/vpp/wireguard.go`).
  - Mirror non-default instances hosting Linux services/listeners onto matching Linux l3mdev VRF devices (same table ID) and enslave their LCP TAP shadow interfaces when router-wide `vpp.lcp.enabled` is true and the instance has LCP-shadowed interfaces (see `spec-vrf-management-listeners.md`).
  - **Option A `interface cross-connect` boundaries (owner choice, 2026-12-21):** implement VPP `pipe` pairs (`pipe_create` / `pipe_delete`, vendoring GoVPP's `pipe` binary API in a separate dependency commit) behind `interface cross-connect <name>` (`port <name>` x 2, `ze:backend "kernel vpp"`) for **untagged 2-instance point-to-point L3 links**, registering both `port` names as `configured-interface` targets. Under `vpp`, refuse at verify: `vlan-id` units on `cross-connect`, 3+-instance bridging over `cross-connect`, and BGP/LCP across `cross-connect` until spiked on pinned VPP `v26.06` in `spec-vrf-vpp-advanced.md` (Phase 9).

This child owns table/device lifecycle, kernel config flags, `ip rule` priority order, LCP/STP fixes, `cross-connect` pairs, and deleting stub `leaf vrf`. Route table programming, relaxing `sysrib/route_view_output.go`, `BestChangeEntry.TableID` / `HasNextHopTable`, per-`(table, prefix)` ownership, and table-scoped VPP stale sweeping belong to Track B of `spec-fib-nexthop-objects-vpp-metric.md` (AC-9, AC-13). Services and listeners belong to Phase 4 (`spec-vrf-4-services.md`, `spec-vrf-management-listeners.md`).

## Required Reading

### Architecture Docs
- [ ] `internal/plugins/iface/netlink/` - `LinkSetMaster` for bridges and link requirements
- [ ] `internal/plugins/policyroute/` - `ip rule` priorities (`100+`) and fwmark range (`0x50000..0x5FFFF`)
- [ ] `internal/plugins/iface/vpp/` - VPP interface, LCP, tunnel, WireGuard, and FIB readback code
- [ ] `internal/component/vpp/startupconf.go` - `linux_nl_plugin.so` loading
- [ ] `docs/research/vpp-deployment-reference.md` and `docs/features/interfaces.md`
- [ ] `ai/rules/platform-linux.md` - QEMU and VPP integration tests mandatory

### RFC Summaries
- [ ] N/A - dataplane feature, not a wire protocol.

## Current Behavior (MANDATORY)

**Source files verified:**
- [x] `internal/component/iface/yang/ze-iface-conf.yang` - carries stub per-unit `leaf vrf` with `ze:validate "unimplemented-vrf"`; no `list cross-connect`; `list veth` is kernel-only with unaddressed peer (`register_kind_veth.go`); `list bridge` is `ze:backend "kernel"` even though `ifacevpp.go` implements `CreateBridge` / `BridgeAddPort`.
- [x] `internal/component/vpp/startupconf.go` (lines 120-121) - unconditionally loads `linux_nl_plugin.so` whenever `vpp.lcp.enabled` is true.
- [x] `internal/component/iface/config_apply.go` (lines 972, 1309, 1351-1362) - calls `SetupLCPPair` only for `dummy` and `bond` (never `ethernet`); calls `BridgeSetSTP` whenever `BridgeSTPUnreported`.
- [x] `internal/core/iprule/iprule.go` (lines 61-72) - reserves `VRFTables` (`1000..1999`), `PolicyRouteAutoTables` (`2000..2999`), `IPsecSourceGuardTables` (`3000..3999`), `IPsecSourceGuardPriority` (`30000`).
- [x] `internal/plugins/routingtable/yang/ze-routing-table-conf.yang` - permits operator rule priorities `1..32765`, overlapping our new `1..99` system band.
- [x] `internal/plugins/iface/vpp/ifacevpp.go` - `CreateVeth` returns `errNotSupported`; no `ip_table_add_del` or `sw_interface_set_table`.
- [x] `internal/plugins/iface/vpp/fib.go` - `ListKernelRoutes`, `RouteLookup`, `AddressIsLocal` hardcode `TableID: 0`.
- [x] `internal/plugins/iface/vpp/wireguard.go`, `tunnel.go`, `vxlan.go` - leave underlay table IDs at `0`; `leaf fwmark` lacks `ze:backend "kernel"`.
- [x] `internal/plugins/iface/vpp/lcp.go` - creates host TAP shadows with no Linux l3mdev enslavement.
- [ ] `internal/plugins/iface/netlink/bridge_linux.go` - `LinkSetMaster` used only for bridges; no `netlink.Vrf` yet.
- [ ] Ze installed `7.3.0-ze` kernel config - `CONFIG_NET_L3_MASTER_DEV`, `CONFIG_NET_VRF`, and `CONFIG_NF_CONNTRACK_ZONES` are off.

**Behavior to preserve:**
- Non-instance interfaces and existing kernel-only `interface veth` behave unchanged.
- `policyroute` fwmark range (`0x50000..0x5FFFF`), priorities (`100+`), and `IPsecSourceGuardPriority` (`30000`) stay undisturbed.

**Behavior to change:**
- Delete stub `leaf vrf`, `unimplementedVRFValidator`, its registration, and `validators_vrf_test.go`; replace with `network { instance }` membership.
- Enable Linux kernel VRF/conntrack-zone options, create `netlink.Vrf` devices, reorder `ip rule` (`pref 10` / `pref 50`), install unreachable defaults.
- Disable `linux_nl_plugin.so` when `fib-vpp` owns VPP routes, extend `SetupLCPPair` to Ethernet, fix `BridgeSetSTP` on VPP, implement VPP table lifecycle and untagged `pipe` `cross-connect`.

## Data Flow (MANDATORY)

### Entry Point
- Top-level `interface { ... }` (VRF-free, including `cross-connect` and `bridge`) plus `network { instance <name> { table <1000..1999>; interface [ <unit> ... ]; } }`.

### Transformation Path
1. Parse and validate `network { instance }` manual `table` IDs (`1000..1999`, unique) and verify every referenced unit exists and appears in at most one instance.
2. **Kernel apply:** ensure `pref 10 l3mdev` and `pref 50 lookup local` rules (removing `pref 0` / `pref 1000`); create `netlink.Vrf` (`Table: N`); install high-metric `unreachable 0.0.0.0/0` and `unreachable ::/0` in every non-default table; enslave member units (`LinkSetMaster`); create `veth` pairs for `interface cross-connect` and Linux `bridge` for 3+-instance stitching.
3. **VPP apply:** start VPP without `linux_nl_plugin.so` when `fib-vpp` owns routes; create IPv4+IPv6 tables (`ip_table_add_del`) before binding (`sw_interface_set_table` for both AFs), and bind before adding addresses; create untagged `pipe` pairs (`pipe_create`) for `interface cross-connect`; extend `SetupLCPPair` to `ethernet` + VLAN subinterfaces; set tunnel underlay table IDs; skip `BridgeSetSTP(..., false)` on `BridgeSTPUnreported`.
4. **VPP live reload rebind:** remove addresses, call `sw_interface_set_table` for both AFs, re-add addresses.
5. **VPP reconnect reconciliation:** reconcile tables and bindings via `ip_table_dump` and `sw_interface_get_table`.
6. **Teardown:** withdraw routes, detach/delete member units (and `cross-connect` pairs atomically, bridge memberships, LCP shadows), then delete non-default VPP IPv4/IPv6 tables (`IsAdd: false`) or Linux `netlink.Vrf` device.
7. **LCP VRF mirroring (VPP):** when router-wide `vpp.lcp.enabled` is true and a non-default instance has LCP-shadowed interfaces, create the matching Linux l3mdev VRF device (same table ID) and enslave each TAP shadow to it.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config <-> single shared `iface` | `network { instance }` registry -> Linux l3mdev or VPP IP tables | [ ] |
| `iface` <-> `sysrib` / `fib` | explicit `TableID` owned by `spec-fib-nexthop-objects-vpp-metric.md` Track B | [ ] |
| `iface/vpp` <-> VPP startup | `linux_nl_plugin.so` omitted when `fib-vpp` owns VPP routes | [ ] |
| `iface/vpp` <-> Linux l3mdev (LCP) | TAP shadow enslaved to mirrored Linux VRF device | [ ] |

### Integration Points
- `internal/component/iface/` - delete stub `leaf vrf`, add `list cross-connect` (`port` x 2, `configured-interface` target), extend `SetupLCPPair` to `ethernet`, skip `BridgeSetSTP(..., false)` on VPP when `BridgeSTPUnreported`.
- `internal/component/vpp/startupconf.go` - omit `linux_nl_plugin.so` when `fib-vpp` owns VPP routes.
- `internal/plugins/iface/netlink/` - `netlink.Vrf`, `pref 10` / `pref 50` rule manager, unreachable default guard, kernel capability checks, `cross-connect` (`veth`) + `bridge`.
- `internal/plugins/iface/vpp/` - table lifecycle, rebind ordering, `fib.go` table-aware readback, tunnel underlay IDs, `fwmark` refusal, LCP mirroring, untagged `pipe` pairs.
- `internal/plugins/routingtable/yang/ze-routing-table-conf.yang` - reserve rule priorities `1..99` for system rules.

## Risks & Assumptions

| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Installed `7.3.0-ze` kernel lacks `CONFIG_NET_VRF`, `CONFIG_NET_L3_MASTER_DEV`, `CONFIG_NF_CONNTRACK_ZONES` | `netlink.Vrf` add returns `EOPNOTSUPP` | Enable all three `=y` in Ze kernel config and register capability checks before QEMU tests |
| R-2 | `linux_nl_plugin.so` overrides `fib-vpp` routes when LCP mirroring writes Linux VRF tables | VPP route priority/source overwritten | Omit `linux_nl_plugin.so` from `startupconf.go` when `fib-vpp` owns VPP routes |
| R-3 | VPP rejects `sw_interface_set_table` with `VNET_API_ERROR_ADDRESS_FOUND_FOR_INTERFACE` | Live rebind fails | Remove addresses first, rebind both AFs, re-add addresses |
| R-4 | GoVPP `pipe` binapi not yet vendored | `interface cross-connect` on VPP fails to build | Vendor `pipe` package in a separate dependency commit (`ai/META-DECISIONS-SITUATIONAL.md`) |
| R-5 | Deferred VPP `v26.06` items (`pipe` VLANs, bridge flooding, BGP/LCP over `pipe`) | Verify misses refusal or test fails | Refuse strictly at verify under `vpp` (Option A) and track in `spec-vrf-vpp-advanced.md` |

## Wiring Test (MANDATORY)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| `network { instance red { table 1001; interface [ eth0.100 ]; } }` | -> | Shared `iface` creates `netlink.Vrf` / VPP tables and binds `eth0.100` | `test/qemu/vrf-enslave.ci`, `test/vpp/vpp-vrf-enslave.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Non-default `network { instance red { table 1001; interface [ eth0.100 ]; } }` | Kernel creates `netlink.Vrf` (`table 1001`) and enslaves `eth0.100`; stub `leaf vrf` and `unimplementedVRFValidator` are deleted |
| AC-2 | Non-default instance table ID outside `1000..1999`, duplicated, or unit in two instances | Refused at config verify and `ze config validate` |
| AC-3 | Linux overlapping IP (`red` forwards to `10.0.0.1` while router owns `10.0.0.1` in `default`) | `pref 10 l3mdev` keeps `red`'s packet in `red`; `pref 50 lookup local` delivers `default` local traffic; `policyroute` (`100+`) and IPsec (`30000`) stay intact; priorities `1..99` reserved in `ze-routing-table-conf.yang` |
| AC-4 | Non-default Linux VRF table miss | High-metric `unreachable 0.0.0.0/0` and `unreachable ::/0` prevent fallthrough to `main` |
| AC-5 | Ze kernel config | `CONFIG_NET_L3_MASTER_DEV=y`, `CONFIG_NET_VRF=y`, and `CONFIG_NF_CONNTRACK_ZONES=y` enabled; capability check warns/refuses on kernels lacking them |
| AC-6 | WireGuard / GRE / IPIP / VXLAN tunnel in an instance | Kernel coordinates `fwmark` cleanly; VPP binds inner overlay via `sw_interface_set_table`, sets outer underlay table (`WireguardPeer.TableID`, `OuterTableID`, `TableID`, `EncapVrfID`), and refuses `wireguard fwmark` at verify and in `wireguard.go` |
| AC-7 | VPP IPv4/IPv6 table lifecycle, rebind-with-addresses, and reconnect | Creates IPv4+IPv6 tables before binding, never creates/deletes table `0`, removes addresses before rebinding and re-adds after, withdraws routes and detaches interfaces before deleting tables, and reconciles via `ip_table_dump` / `sw_interface_get_table` |
| AC-8 | VPP `startupconf.go` when `fib-vpp` owns VPP routes | Loads `tap_plugin.so` and `linux_cp_plugin.so` but omits `linux_nl_plugin.so` |
| AC-9 | VPP `SetupLCPPair` on Ethernet and VLAN subinterfaces | Creates TAP shadow enslaved into mirrored Linux l3mdev VRF device when `vpp.lcp.enabled` is true |
| AC-10 | VPP `interface bridge` | Skips `BridgeSetSTP(..., false)` when `BridgeSTPUnreported`; refuses explicit `stp true` at verify under `vpp` |
| AC-11 | `interface cross-connect <name>` (`port` x 2) on `kernel` | Lowers to Linux `veth` pair; supports untagged 2-instance, VLAN-multiplexed, and 3+-instance `interface bridge` + `cross-connect` + BGP; deletes both ports atomically; leaves existing `interface veth` untouched |
| AC-12 | `interface cross-connect <name>` (`port` x 2) on `vpp` (Option A) | Lowers to VPP `pipe` pair (`pipe_create` / `pipe_delete`) for untagged 2-instance point-to-point L3 links with TTL decrement and atomic teardown; refuses `vlan-id` units on `cross-connect`, 3+-instance bridging over `cross-connect`, and BGP/LCP across `cross-connect` at verify (tracked in `spec-vrf-vpp-advanced.md`) |
| AC-13 | `iface/vpp/fib.go` readbacks | `ListKernelRoutes`, `RouteLookup`, and `AddressIsLocal` accept and query a table ID instead of hardcoding `0` |

## TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestNetworkInstanceMembershipValidation` | `internal/component/iface/network_instance_test.go` | AC-1, AC-2 (table `1000..1999`, unique unit membership, stub `leaf vrf` gone) | |
| `TestVRFEnslaveAndRuleOrder` | `internal/plugins/iface/netlink/vrf_test.go` | AC-1, AC-3, AC-4 (`pref 10` / `pref 50`, unreachable defaults) | |
| `TestStartupConfOmitsLinuxNLForFibVPP` | `internal/component/vpp/startupconf_test.go` | AC-8 | |
| `TestSetupLCPPairEthernet` | `internal/component/iface/config_apply_test.go` | AC-9 | |
| `TestBridgeSTPSkippedOnVPPUnreported` | `internal/component/iface/config_apply_test.go` | AC-10 | |
| `TestVPPVRFTableLifecycle` | `internal/plugins/iface/vpp/vrf_test.go` | AC-7, AC-13 | |
| `TestCrossConnectValidation` | `internal/component/iface/cross_connect_test.go` | AC-11, AC-12 (`port` count = 2, name collisions, VPP Option A refusals) | |
| `TestVPPPipePair` | `internal/plugins/iface/vpp/pipe_test.go` | AC-12 | |
| `TestVPPWireguardFWMarkRefused` | `internal/plugins/iface/vpp/verify_wireguard_test.go` | AC-6 | |

### Boundary Tests
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `network instance table` | `1000..1999` | `1999` | `999` | `2000` |
| `routing rule priority` (operator) | `100..32765` (excl. `30000`) | `32765` | `99` (system band) | `32766` |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `vrf-enslave` | `test/qemu/vrf-enslave.ci` | Kernel `netlink.Vrf`, unreachable defaults, overlapping-IP `pref 10`/`50` | |
| `vrf-cross-connect` | `test/qemu/vrf-cross-connect.ci` | Kernel `cross-connect` (2-instance, VLAN-multiplexed, 3-instance `bridge`) | |
| `vpp-vrf-enslave` | `test/vpp/vpp-vrf-enslave.ci` | VPP IPv4/IPv6 table lifecycle, Ethernet LCP mirroring, `linux_nl_plugin.so` absent | |
| `vpp-vrf-rebind` | `test/vpp/vpp-vrf-rebind.ci` | Live reload rebinds addressed VPP interface across instances | |
| `vpp-vrf-wireguard` | `test/vpp/vpp-vrf-wireguard.ci` | Inner/outer table separation and `fwmark` refusal | |
| `vpp-vrf-pipe` | `test/vpp/vpp-vrf-pipe.ci` | Untagged 2-instance VPP `pipe` `cross-connect` + Option A verify refusals | |

## Files to Modify
- `internal/component/iface/yang/ze-iface-conf.yang` - delete stub `leaf vrf` and its `ze:validate "unimplemented-vrf"`; add `list cross-connect` (`ze:backend "kernel vpp"`, `list port` with `min-elements 2; max-elements 2;`); tighten `leaf fwmark` to `ze:backend "kernel"`
- `internal/component/config/validators.go`, `validators_register.go`, `validators_vrf_test.go` - delete `unimplementedVRFValidator`, its registration, and its test
- `internal/component/iface/config_apply.go` - extend `SetupLCPPair` to `ethernet` + VLAN subinterfaces; skip `BridgeSetSTP(..., false)` when `BridgeSTPUnreported` under `vpp`
- `internal/component/vpp/startupconf.go` - omit `linux_nl_plugin.so` when `fib-vpp` owns VPP routes
- `internal/plugins/routingtable/yang/ze-routing-table-conf.yang` - reserve rule priorities `1..99` for system rules
- `internal/plugins/iface/netlink/` - `vrf_linux.go`, `vrf_other.go` (for `ze-platform-vet`), kernel capability requirements
- `internal/plugins/iface/vpp/` - table lifecycle, `fib.go`, `wireguard.go`, `tunnel.go`, `vxlan.go`, `lcp.go`, `pipe.go`
- Ze kernel config (`internal/appliance/` / `third_party/unkernel/`) - enable `CONFIG_NET_L3_MASTER_DEV=y`, `CONFIG_NET_VRF=y`, `CONFIG_NF_CONNTRACK_ZONES=y`

## Checklist
- [ ] Full `/ze-spec` DESIGN completed before implementation
- [ ] QEMU and VPP functional tests pass
- [ ] `ze-platform-vet` (`_other.go` counterparts) and `ze-iface-resolution-check` pass
