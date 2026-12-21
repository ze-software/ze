# Spec: vrf

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Full VRF isolation is not yet offered; the August correction refuses the formerly silent schema-only leaf, so that old defect is not deferred again. |
| Depends | spec-vrf-0-umbrella.md |
| Phase | - |
| Updated | 2026-12-21 |

## Post-Compaction Recovery

**Re-read these after context compaction:**
1. This spec file
2. `.claude/rules/planning.md`
3. `internal/component/iface/yang/ze-iface-conf.yang` - the stub `vrf` leaf
4. `internal/plugins/iface/netlink/` - link creation / enslavement
5. `ai/rules/planning.md` - skeleton; full DESIGN not yet done

## Task

This skeleton is the device and interface-membership child of
`plan/post-release/features/spec-vrf-0-umbrella.md`, occupying its phase 2. The umbrella already
records the agreed VRF architecture; this child's detailed design has not
started. It reuses that architecture rather than defining a second stack.

Ze exposes a per-interface `vrf` config leaf, but it is a **schema-only stub**: no
Go code reads or applies it, and Ze creates no VRF devices and enslaves no
interfaces. Features that depend on VRF (VRF-bound services, per-VRF routing
tables, WireGuard-in-VRF fwmark rules) cannot work.

**Corrected 2026-08-29: the leaf no longer accepts a value silently.** It carried
`type string` with a description promising "Traffic on this unit uses the VRF's
routing table instead of the main table", and a config that set it validated,
committed, and changed nothing: an operator who put a unit in a VRF for isolation
got traffic on the main table with no error. The leaf now carries
`ze:validate "unimplemented-vrf"`, and `unimplementedVRFValidator`
(`internal/component/config/validators.go`) refuses every value with a message
saying VRF is not implemented and the isolation is not in force. That refusal is
a placeholder for this spec, not a substitute for it: implementing VRF means
deleting the validator, its registration, and the `ze:validate` binding.

Implement real VRF support on both the Linux kernel dataplane and the VPP dataplane (both post-release per `ai/META-DECISIONS.md`):

- **Linux kernel backend (`internal/plugins/iface/netlink/`):**
  - Create Linux VRF master devices (`netlink.Vrf` with `Table: N`) and enslave member interfaces (`LinkSetMaster`), each VRF bound to its own routing table (default VRF = table 0 internally / `RT_TABLE_MAIN` 254 with no l3mdev device).
  - Install high-metric `unreachable 0.0.0.0/0` and `unreachable ::/0` routes in every non-default Linux VRF table so lookup misses never fall through to `main`.
  - Provide the routing/fwmark rules that make VRF-bound interfaces (including tunnels such as WireGuard) forward out of the correct table without colliding with `policyroute`'s fwmark range (`0x50000..0x5FFFF`).
  - Support `interface cross-connect <name>` (`port <name>` x 2) lowered to Linux `veth` pairs (keeping existing kernel-only `interface veth` untouched) and `interface bridge` for 3+-VRF real-hop stitching.
  - Carry the Ze kernel patch requirement (owner choice, 2026-12-20) for static `next-table <vrf>` (~300-500 line self-contained `lwtunnel` action with bounded recursion depth and route-cache invalidation, `vishvananda/netlink` patch, and runtime kernel-capability check refusing `next-table` cleanly on stock distribution kernels lacking the patch).
- **VPP backend (`internal/plugins/iface/vpp/`):**
  - Create and delete VPP IPv4 and IPv6 FIB tables (`ip_table_add_del` with `IsIP6: false` and `IsIP6: true`, `TableID: N`, `Name: <vrf>`; table 0 is built-in default and is never created or deleted).
  - Bind interfaces and VLAN subinterfaces to their VRF tables via `sw_interface_set_table` for both address families, enforcing VPP's strict ordering: create tables before binding; bind before `sw_interface_add_del_address`; on live reload rebind between VRFs, remove addresses first, run `sw_interface_set_table` for both AFs, then re-add addresses; on VRF teardown, withdraw Ze routes and detach/delete interfaces before `ip_table_add_del(IsAdd: false)`.
  - Reconcile live VPP tables and interface bindings on boot and VPP reconnect using `ip_table_dump` and `sw_interface_get_table`.
  - Extend `ListKernelRoutes`, `RouteLookup`, and `AddressIsLocal` in `internal/plugins/iface/vpp/fib.go` to accept a table ID instead of hardcoding `TableID: 0`.
  - Separate WireGuard and tunnel inner overlay VRF (`sw_interface_set_table`) from outer underlay table (`WireguardPeer.TableID`, `GreTunnel.OuterTableID`, `IpipTunnel.TableID`, `VxlanAddDelTunnelV3.EncapVrfID`), and refuse Linux `wireguard fwmark` under `interface backend vpp` (`ze:backend "kernel"` on `leaf fwmark` in `ze-iface-conf.yang` plus defense-in-depth refusal in `internal/plugins/iface/vpp/wireguard.go`).
  - Mirror VRFs hosting Linux control-plane services or management listeners onto matching Linux l3mdev VRF devices (same table ID) and enslave their LCP TAP shadow interfaces into them when LCP is enabled on that VRF (owner choice, 2026-12-20; see `spec-vrf-management-listeners.md`).
  - Implement VPP `pipe` pairs (`pipe_create` / `pipe_delete`, vendoring GoVPP's `pipe` binary API in a separate dependency commit) behind `interface cross-connect <name>` (`port <name>` x 2, `ze:backend "kernel vpp"`), register both `port` names as first-class `configured-interface` targets (usable in `bridge { member [ ... ]; }`, firewall, BGP/IGP, and `show interface`), and widen `list bridge` to `ze:backend "kernel vpp"` (reusing `CreateBridge` / `BridgeAddPort` already in `internal/plugins/iface/vpp/ifacevpp.go`) for 3+-VRF real-hop stitching (owner choice, 2026-12-21).
- **Shared validation:** Replace the `unimplemented-vrf` refusal with validation of real VRF names and membership when the feature becomes functional.

This child owns the VRF table/device lifecycle, interface binding and make-before-break rebinding order, Linux unreachable-default guard, WireGuard/tunnel underlay table separation, LCP VRF mirroring, and `cross-connect` pairs (`veth` on kernel / `pipe` on VPP) plus `bridge` on both backends. Route table programming, explicit `BestChangeEntry.TableID` (and `NextHopTableID`) production/consumption, per-`(table, prefix)` FIB ownership, `FibPath.TableID` resolution table, and table-scoped VPP stale sweeping belong to `plan/post-release/features/spec-fib-nexthop-objects-vpp-metric.md` (AC-9) with no duplication here. VRF-bound services remain owned by the umbrella's phase 5 (`spec-vrf-5-services.md` and `spec-vrf-management-listeners.md`). Detailed research and design remain required before this skeleton is ready to implement.

## Required Reading

### Architecture Docs
- [ ] `internal/plugins/iface/netlink/` - how links are created and enslaved (bridge uses `LinkSetMaster`).
  → Constraint: VRF enslavement mirrors bridge-port enslavement but binds a routing table; today `LinkSetMaster` is used only for bridge ports.
- [ ] `internal/plugins/policyroute/` - existing ip-rule / fwmark machinery (independent mark range).
  → Constraint: VRF table selection must coordinate with, not collide with, policyroute's fwmark range.
- [ ] `internal/plugins/iface/vpp/` - VPP interface, LCP, tunnel, WireGuard, and FIB readback code.
  → Constraint: `ip_table_add_del`, `sw_interface_set_table`, `ip_table_dump`, and `sw_interface_get_table` exist in vendored GoVPP; `pipe` binapi is not yet vendored.
- [ ] `docs/research/vpp-deployment-reference.md` and `docs/features/interfaces.md` - VPP interface/LCP contracts and design decisions.
- [ ] `ai/rules/platform-linux.md` - VRF is Linux-only; QEMU and VPP integration tests are mandatory.
  → Constraint: never skip QEMU or VPP tests for "needs hardware".

### RFC Summaries (MUST for protocol work)
- [ ] N/A - VRF is a dataplane feature (Linux kernel `vrf`/l3mdev and VPP IP FIB tables), not a wire protocol. No RFC summary required.

**Key insights:**
- The `vrf` leaf already exists in config; the work is dataplane + routing-table plumbing, plus wiring the leaf to it.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/iface/netlink/bridge_linux.go` - `LinkSetMaster` is used only for bridge ports (bridge_linux.go), never for VRF; there is no `netlink.Vrf` device creation anywhere in the kernel backend.
- [ ] `internal/component/iface/yang/ze-iface-conf.yang` - per-unit `leaf vrf` is a string with `ze:validate "unimplemented-vrf"`. The refusal must stay until VRF device and membership behavior is implemented; then replace it with real name and membership validation.
  -> Decision: the leaf is REFUSED rather than deleted. Nothing in the config walk emits `ErrTypeUnknown` (`internal/component/config/validate_sections.go`), so deleting the leaf would leave `vrf red` skipped in silence, which is the defect again with a different spelling.
- [ ] `internal/plugins/policyroute/rules_linux.go` - the only ip-rule/fwmark machinery, with its own independent mark range; no VRF or table linkage.
- [ ] `internal/plugins/iface/vpp/ifacevpp.go` - `CreateVeth` returns `errNotSupported`; no `ip_table_add_del` or `sw_interface_set_table` calls exist.
- [ ] `internal/plugins/iface/vpp/fib.go` - `ListKernelRoutes`, `RouteLookup`, and `AddressIsLocal` hardcode `TableID: 0`.
- [ ] `internal/plugins/iface/vpp/wireguard.go` - leaves `WireguardPeer.TableID` at 0 and ignores `spec.FWMark`; `ze-iface-conf.yang` `leaf fwmark` lacks `ze:backend "kernel"`.
- [ ] `internal/plugins/iface/vpp/tunnel.go` and `internal/plugins/iface/vpp/vxlan.go` - leave `GreTunnel.OuterTableID`, `IpipTunnel.TableID`, and `VxlanAddDelTunnelV3.EncapVrfID` at 0.
- [ ] `internal/plugins/iface/vpp/lcp.go` - creates host TAP shadows without enslaving them into a Linux l3mdev VRF device.
- [ ] `internal/component/iface/yang/ze-iface-conf.yang` - no `list cross-connect` exists yet; `list veth` is kernel-only and gives the peer end no units (`register_kind_veth.go` forbids declaring the peer as a second interface and does not register peer names as `configured-interface`); `list bridge` carries `ze:backend "kernel"` even though `internal/plugins/iface/vpp/ifacevpp.go` already implements `CreateBridge` (`BridgeDomainAddDelV2`) and `BridgeAddPort` / `BridgeDelPort` (`SwInterfaceSetL2Bridge`).

**Behavior to preserve:**
- Non-VRF interfaces behave exactly as today.
- policyroute's existing fwmark range and rules are not disturbed.

**Behavior to change:**
- The `vrf` leaf becomes functional: VRF devices are created, members enslaved, tables bound.
- The `unimplemented-vrf` refusal is removed in the same change that makes the leaf functional. A leaf that both refuses and applies is the worse state.

## Data Flow (MANDATORY)

### Entry Point
- Config: a top-level `vrf` definition (name → routing table id) plus the existing per-unit `vrf <name>` membership leaf in `ze-iface-conf.yang`.
- Applied via the iface kernel backend at config apply.

### Transformation Path
1. Config parsed: VRF definitions (name, table ID, reconciled with `routing { table }` and `iprule.VRFTables`) and per-interface `vrf` membership.
2. **Kernel boot/apply:** create Linux l3mdev VRF master devices (`netlink.Vrf` with `Table: N`), install high-metric `unreachable 0.0.0.0/0` and `unreachable ::/0` in every non-default table, enslave member interfaces (`LinkSetMaster`), create `veth` pairs for `interface cross-connect` (`port` x 2), and create Linux bridges for 3+-VRF stitching (leaving existing `interface veth` untouched).
3. **VPP boot/apply:** create VPP IPv4 and IPv6 tables (`ip_table_add_del` for `IsIP6: false` and `IsIP6: true`) before binding any interface or subinterface (`sw_interface_set_table` for both AFs), and bind before calling `sw_interface_add_del_address`. Create VPP `pipe` pairs (`pipe_create`) for `interface cross-connect` (`port` x 2) and VPP bridge domains (`BridgeDomainAddDelV2` / `SwInterfaceSetL2Bridge`) for `interface bridge` 3+-VRF stitching. Set inner overlay VRF via `sw_interface_set_table` and outer underlay table via `WireguardPeer.TableID`, `GreTunnel.OuterTableID`, `IpipTunnel.TableID`, or `VxlanAddDelTunnelV3.EncapVrfID`.
4. **VPP live reload rebinding (make-before-break safety):** remove IPv4/IPv6 addresses from the interface first, call `sw_interface_set_table` for both AFs to move it to the target VRF, then re-add addresses. Because `sysrib` always emits explicit `BestChangeEntry.TableID` (`spec-fib-nexthop-objects-vpp-metric.md` AC-9), route updates never infer a table from the interface mid-rebind.
5. **VPP reconnect reconciliation:** query `ip_table_dump` and `sw_interface_get_table` to reconcile live tables and interface bindings after a VPP restart or reconnect.
6. **Teardown:** withdraw Ze routes from the VRF table, detach or delete member interfaces/subinterfaces (and `cross-connect` `pipe`/`veth` pairs atomically, bridge memberships, and LCP shadows), then delete the non-default VPP IPv4/IPv6 tables (`ip_table_add_del` with `IsAdd: false`) or Linux VRF master device.
7. **LCP VRF mirroring (VPP with LCP):** when a VRF carries host services or management listeners and LCP is enabled, create the matching Linux l3mdev VRF device (same table ID) and enslave each LCP TAP shadow interface to it.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config ↔ iface kernel/VPP backends | VRF defs + membership → Linux l3mdev or VPP IP tables + binding | [ ] |
| iface ↔ routing/sysrib | per-VRF table id; explicit `BestChangeEntry.TableID` owned by `spec-fib-nexthop-objects-vpp-metric.md` AC-9 | [ ] |
| iface ↔ policyroute | fwmark/table rules coordinated on kernel, no mark-range collision; `policy route` refused on VPP | [ ] |
| iface/vpp ↔ Linux l3mdev (LCP) | LCP TAP shadow enslaved to mirrored Linux VRF device for `SO_BINDTODEVICE` host services | [ ] |

### Integration Points
- `internal/plugins/iface/netlink/` - Linux VRF device creation, unreachable default guard, enslavement, `cross-connect` (`veth` pairs) and `bridge` stitching.
- `internal/plugins/iface/vpp/` - VPP IPv4/IPv6 table lifecycle, `sw_interface_set_table` bind/rebind, `fib.go` table-aware readback, tunnel/WireGuard underlay table IDs, `fwmark` refusal, LCP TAP VRF mirroring, VPP `pipe` pairs for `interface cross-connect`, and VPP bridge domains for `interface bridge`.
- `internal/component/iface/` - parse VRF defs and membership; validate the `vrf` leaf; add `list cross-connect` (`ze:backend "kernel vpp"`, `list port` with `min-elements 2; max-elements 2;`), register `cross-connect` port names as `configured-interface` targets, widen `list bridge` to `ze:backend "kernel vpp"` (leaving `list veth` untouched on `kernel`), and tighten `leaf fwmark` to `ze:backend "kernel"`.
- `internal/plugins/policyroute/` and `internal/component/sysrib/` - kernel fwmark coordination and explicit table-addressed FIB contract (`spec-fib-nexthop-objects-vpp-metric.md`).

### Architectural Verification
- [ ] No bypassed layers (config via the standard iface path)
- [ ] No unintended coupling (VRF logic in iface/routing, not scattered)
- [ ] No duplicated functionality (reuse enslavement + rule machinery)
- [ ] Registration over hardcoding — VRF handling stays within iface/routing plugins; no per-VRF special-case in a core struct.

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The kernel backend can create l3mdev VRF devices and enslave members | `LinkSetMaster` already used for bridges | needs new netlink message plumbing | spike with the netlink library | unvalidated |
| A-2 | policyroute's fwmark range can coexist with VRF table selection | policyroute uses a fixed mark range | collision requires coordination | read policyroute marks during RESEARCH | unvalidated |
| A-3 | sysrib can install routes into per-VRF tables | routing table model | routing rework needed | read sysrib during RESEARCH | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Partial VRF (device made, routing not table-aware) leaks traffic to main table | traffic uses wrong table in QEMU test | do not ship until end-to-end table isolation is proven in QEMU |
| R-2 | Interaction with existing services binding to main table | services break when moved to a VRF | phase: interface enslavement first, service binding later |
| R-3 | VPP rejects `sw_interface_set_table` with `VNET_API_ERROR_ADDRESS_FOUND_FOR_INTERFACE` if addresses are still present | live VRF rebind fails on reload | remove addresses before `sw_interface_set_table` for both AFs, then re-add addresses |
| R-4 | Deleting a VPP table while routes or interfaces still reference it orphans state or fails teardown | VRF delete fails or leaves forwarding active | withdraw Ze routes and detach/delete interfaces before `ip_table_add_del(IsAdd: false)` |
| R-5 | GoVPP `pipe` binary API is not yet vendored | `interface cross-connect` on VPP cannot build | land the vendored `pipe` GoVPP package in a separate dependency commit before implementing VPP `pipe` support (`ai/META-DECISIONS-SITUATIONAL.md`) |

## Wiring Test (MANDATORY)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `set interfaces ... vrf red` + VRF def | → | kernel backend creates VRF master, enslaves the unit | `test/qemu/vrf-enslave.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | define VRF `red` (table N) and assign an interface | VRF device exists; interface is enslaved to it |
| AC-2 | route learned on a VRF interface | installed into the VRF's table, not main |
| AC-3 | traffic on a VRF interface | uses the VRF table (isolation proven in QEMU) |
| AC-4 | WireGuard interface in a VRF | encrypted traffic routes out the correct table |
| AC-5 | invalid `vrf` leaf value | config verify rejects (leaf validation tightened) |
| AC-6 | no `vrf` on an interface | unchanged, uses main table (kernel) or table 0 (VPP) |
| AC-7 | Named VRF `red` (table N) created and deleted under `interface backend vpp` | VPP creates both IPv4 and IPv6 tables `N` (`ip_table_add_del`) before binding, never creates or deletes table 0, and withdraws routes plus detaches/deletes interfaces before deleting tables `N` |
| AC-8 | VPP interface or VLAN subinterface bound to VRF `red`, then rebound to VRF `blue` with addresses configured | Bind runs before `sw_interface_add_del_address`; live reload removes addresses, runs `sw_interface_set_table` for both AFs to `blue`, and re-adds addresses cleanly with no `VNET_API_ERROR_ADDRESS_FOUND_FOR_INTERFACE` |
| AC-9 | Table-isolated forwarding on both backends | Non-default Linux VRF tables hold high-metric `unreachable 0.0.0.0/0` and `unreachable ::/0` so misses never fall through to `main`; non-default VPP tables drop misses via VPP's built-in default drop and never fall through to table 0; `iface/vpp/fib.go` readbacks (`ListKernelRoutes`, `RouteLookup`, `AddressIsLocal`) query the requested table instead of hardcoding 0 |
| AC-10 | WireGuard and GRE/IPIP/VXLAN tunnels in a VRF under `interface backend vpp` | Inner overlay VRF binds via `sw_interface_set_table`, outer underlay table uses `WireguardPeer.TableID` / `GreTunnel.OuterTableID` / `IpipTunnel.TableID` / `VxlanAddDelTunnelV3.EncapVrfID`; Linux `wireguard fwmark` is refused at verify (`ze:backend "kernel"`) and in `wireguard.go` |
| AC-11 | VRF `mgmt` with LCP enabled under `interface backend vpp` | Ze creates the matching Linux l3mdev VRF device (same table ID) and enslaves the LCP TAP shadow interface into it; when LCP is disabled on `mgmt`, VRF-bound host services refuse at verify (`spec-vrf-management-listeners.md`) |
| AC-12 | `interface cross-connect <name>` with two `port <name>` entries (2 VRFs direct or VLAN-multiplexed `vlan-id` units) on `kernel` or `vpp` | Lowered to Linux `veth` pair on `kernel` and VPP `pipe` pair (`pipe_create` / `pipe_delete`) on `vpp`, with each port bound to its own VRF table, decrementing TTL across the hop, supporting per-interface ACLs and local peering, deleting both ports atomically when the block leaves config, refusing port count != 2 or colliding port names at verify, and leaving existing kernel-only `interface veth` untouched |
| AC-13 | VPP reconnect or restart with non-default VRFs configured | `iface/vpp` reconciles live tables and bindings via `ip_table_dump` and `sw_interface_get_table` so missing tables and mismatched bindings are restored |
| AC-14 | 3+ VRFs stitched through `interface bridge` (`ze:backend "kernel vpp"`) plus one `interface cross-connect` per VRF | Each `cross-connect` has one `port` addressed in its VRF and its second `port` unaddressed and listed in `bridge { member [ ... ]; }`; `configured-interface` resolves `cross-connect` port names cleanly and forwards across the shared L2 domain on both `kernel` (Linux bridge + `veth`) and `vpp` (VPP bridge domain + `pipe`) |

## End-to-End User Stories (MANDATORY for new features)

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | puts two interfaces in different VRFs | config → VRF devices + enslavement → isolated tables | `test/qemu/vrf-enslave.ci` |
| 2 | runs a service bound to a VRF | service binds within the VRF | `test/qemu/vrf-service.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestVRFLeafValidation` | `internal/component/iface/..._test.go` | `vrf` leaf constraint + completion | |
| `TestVRFEnslavePlan` | `internal/plugins/iface/netlink/vrf_test.go` | membership → enslavement plan and unreachable default guard | |
| `TestVPPVRFTableLifecycle` | `internal/plugins/iface/vpp/vrf_test.go` | IPv4+IPv6 `ip_table_add_del` order, rebind-with-addresses order, teardown order, table-0 never deleted, reconnect dump reconciliation | |
| `TestCrossConnectValidation` | `internal/component/iface/cross_connect_test.go` | `interface cross-connect` `min-elements 2` / `max-elements 2` `port` constraint, duplicate/colliding port name refusal, `configured-interface` / bridge-member resolution of `port` names, and atomic teardown plan | |
| `TestVPPPipePair` | `internal/plugins/iface/vpp/pipe_test.go` | `pipe_create` / `pipe_delete` wiring for `interface cross-connect`, per-port VRF binding, and VPP bridge-domain port membership | |
| `TestVPPWireguardFWMarkRefused` | `internal/plugins/iface/vpp/verify_wireguard_test.go` | verify-time and backend refusal of `wireguard fwmark` on VPP plus `WireguardPeer.TableID` underlay wiring | |

### Boundary Tests (MANDATORY for numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| VRF table id | 1-4294967295 (design may reserve) | design | 0 (main reserved) | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `vrf-enslave` | `test/qemu/vrf-enslave.ci` | interface enslaved, unreachable default guard, table isolation proven on kernel | |
| `vpp-vrf-enslave` | `test/vpp/vpp-vrf-enslave.ci` | VPP IPv4/IPv6 table creation, interface/subinterface binding, default-drop isolation, teardown | |
| `vpp-vrf-rebind` | `test/vpp/vpp-vrf-rebind.ci` | live reload rebinds addressed VPP interface across VRFs cleanly without orphaned routes | |
| `vpp-vrf-wireguard` | `test/vpp/vpp-vrf-wireguard.ci` | VPP WireGuard inner/outer table separation and verify-time `fwmark` refusal | |
| `vrf-cross-connect` | `test/qemu/vrf-cross-connect.ci` | Kernel `interface cross-connect` (2-VRF direct and 3-VRF via `interface bridge`) real-hop stitching with TTL decrement, ACL boundary, peering, and atomic teardown | |
| `vpp-vrf-pipe` | `test/vpp/vpp-vrf-pipe.ci` | VPP `interface cross-connect` (`pipe` pair: 2-VRF direct and 3-VRF via `interface bridge`) real-hop inter-VRF stitching with TTL decrement, ACL boundary, peering, and atomic teardown | |

### Interop Tests (MANDATORY for protocol features)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N/A - dataplane feature; validated by QEMU functional tests, not a peer daemon | - | - | table isolation is a kernel behaviour, tested in QEMU | - |

### Future (if deferring any tests)
- Device and table-isolation evidence, including WireGuard AC-4, is required here. Service-binding evidence belongs to phase 5 of `plan/post-release/features/spec-vrf-0-umbrella.md`; it remains required for the cross-child service story.

## Files to Modify
- `internal/component/iface/yang/ze-iface-conf.yang` - top-level VRF defs; tighten the `vrf` leaf and drop its `ze:validate "unimplemented-vrf"` binding; add `list cross-connect` (`ze:backend "kernel vpp"`, `list port` with `min-elements 2; max-elements 2;`); widen `list bridge` to `ze:backend "kernel vpp"` (leaving `list veth` untouched on `kernel`)
- `internal/component/config/validators.go`, `validators_register.go` - delete `unimplementedVRFValidator` and its registration
- `internal/component/config/validators_vrf_test.go` - delete; its assertions become the AC-5 validation tests
- `internal/component/iface/` - parse VRF defs + membership; validation
- `internal/plugins/iface/netlink/` - VRF device creation + enslavement
- `internal/component/sysrib/` / `internal/plugins/policyroute/` - per-VRF table routing

## Files to Create
- `internal/plugins/iface/netlink/vrf_linux.go` - VRF device + enslavement
- `internal/plugins/iface/netlink/vrf_test.go` - unit tests
- `test/qemu/vrf-enslave.ci` - QEMU functional test

## Implementation Steps

### /implement Stage Mapping
| /implement Stage | Spec Section |
|------------------|--------------|
| 1. Read spec | This file (skeleton — run `/ze-spec` RESEARCH/DESIGN first) |

### Implementation Phases
1. **Child RESEARCH/DESIGN (not started):** use the umbrella's agreed architecture for kernel VRF plumbing, the sysrib table model, policyroute coordination and QEMU test design. This child is not implementable as-is.

## Mistake Log
### Wrong Assumptions
| What was assumed | What was true | How discovered | Impact |
|------------------|---------------|----------------|--------|

## Known Limitations
- Skeleton only: acceptance criteria and tests are provisional placeholders for DESIGN.
- WireGuard-in-VRF table selection remains AC-4 of this child; it cannot be omitted from closure without an owner-approved scope change and an existing destination.

## Implementation Summary
### What Was Implemented
- Nothing yet (skeleton).

## Review Gate

<!-- BLOCKING (ai/rules/planning.md Review Gate). Filled by /ze-implement's /ze-review gate: -->
<!-- the final review before closure, run AFTER the inline critical/security/doc reviews, over the complete diff. -->
<!-- Every BLOCKER and ISSUE (severity > NOTE) must be fixed, then re-run /ze-review. -->
<!-- Loop until the review returns 0 BLOCKER/0 ISSUE (only NOTEs, or nothing). Paste the final clean run. -->
<!-- NOTE-only findings do not block — record them and proceed. -->

### Run 1 (initial)
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|
|   | BLOCKER / ISSUE / NOTE | [what /ze-review reported] | file:line | fixed in <commit/line> / deferred (id) / acknowledged |

### Fixes applied
- [short bullet per BLOCKER/ISSUE, naming the file and change]

### Run 2+ (re-runs until clean)
<!-- Add a new block per re-run. Final run MUST show zero BLOCKER/ISSUE. -->
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|

### Final status
- [ ] `/ze-review` re-run shows 0 BLOCKER, 0 ISSUE
- [ ] All NOTEs recorded above (or explicitly "none")

## Checklist

### Goal Gates (MUST pass)
- [ ] Full `/ze-spec` DESIGN completed and approved before implementation
- [ ] QEMU table-isolation test passes
- [ ] `./le verify worktree` passes (after implementation)
- [ ] Feature code integrated (`internal/*`)

### Quality Gates (SHOULD pass)
- [ ] Interface/routing docs updated

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional tests for end-to-end behavior (QEMU)

### Post-wave corrections (2026-07-10)

The planned `internal/plugins/iface/netlink/vrf_linux.go` (Files to Create) now falls inside two gates the followup wave added or widened:

- `ze-platform-vet` (`internal/le/` native action tables; live stage at `internal/le/verify/engine/run.go`, `:141`) vets `./internal/plugins/iface/...` under GOOS=darwin and GOOS=freebsd. The `_linux.go` suffix excludes the file itself from those builds, but any VRF symbol referenced from non-suffixed backend code needs an `_other.go` counterpart (matching the existing `default_other.go`/`backend_other.go` pattern) or the vet fails.
- `ze-iface-resolution-check` (`internal/le/` native action tables; gate source `internal/le/ifaceresolution/ifaceresolution.go`) forbids direct kernel name resolution (`LinkByName`, `net.InterfaceByName`, SIOCGIFINDEX) outside an allowlist. `internal/plugins/iface/netlink/` is allowlisted as "the single kernel owner" (`internal/le/ifaceresolution/ifaceresolution.go`), so VRF device creation and enslavement code placed there is covered by the existing entry. However, any VRF-related resolution added OUTSIDE that tree (e.g. in the sysrib/policyroute table integration this spec plans) must go through the shared resolver (`internal/component/iface/resolve.go` Resolve, `:71` Addresses, `:80` Subscribe) or the gate fails.
