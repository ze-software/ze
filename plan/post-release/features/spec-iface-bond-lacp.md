# Spec: iface-bond-lacp

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | config |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Adds a capability absent from the supported release (link aggregation). No shipped behavior depends on it. VPP support is phased post-release under Phase 6 in this spec |
| RFC gaps | - |
| Depends | `plan/release/fixes/spec-iface-restore-permanent-mac.md` (skeleton: released member gets its permanent MAC back); `plan/post-release/features/spec-vpp-interface-in-use.md` (design: Phase 6 registers the VPP bond-member role) |
| Phase | 6/6 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

An operator must be able to aggregate ethernet ports into one bond interface,
with IEEE 802.3ad (802.1AX) LACP or a static mode, carrying addresses, units
(VLANs), MTU, QoS maps, CoS bindings, VRRP groups, and DHCP client settings,
so that a router has a redundant and wider uplink to a switch. VyOS offers
`interfaces bonding` with modes, hash policy, LACP rate, min-links, and
primary member. Ze has no aggregation at all.

| # | Operator need |
|---|---------------|
| 1 | Create `bond0` under `interface { bond bond0 { ... } }` from two or more ethernet entries, mode `802.3ad` (default), LACP rate `slow` or `fast`, LACP mode `active` or `passive`, transmit hash policy `layer2`, `layer2+3`, or `layer3+4` (plus kernel-only `encap2+3`, `encap3+4`, `vlan+srcmac`) |
| 2 | Static modes: `active-backup` (with kernel-only `primary` and `primary-reselect`), `balance-xor`, `broadcast`, `balance-rr` |
| 3 | Kernel-only `min-links`: the bond stays carrier-down below N active (collecting/distributing in 802.3ad) members, including when a partner refuses LACP on a carrier-up link |
| 4 | Units, addresses, MTU, MAC override, CoS, VRRP, and DHCP live on the bond, never on an enslaved member; enslaved members carry no active IPv6 link-local address |
| 5 | `show interface bond0` lists members, actor/partner LACP IDs, keys, state flags, aggregator ID, and optional LACPDU counters when exposed by the backend; `ze doctor` reports missing kernel bond support, degraded bonds, and missing VPP `lacp_plugin.so` |
| 6 | Add or remove a member without disturbing the bond MAC or remaining collecting members; move a member across aggregators (bond-to-bond or bridge-to-bond) in one commit without `EBUSY`; update bond parameters cleanly via live update, controlled bounce, or journaled recreate (never a silent no-op) |
| 7 | On `backend vpp` (Phase 6, post-release), native VPP `BondEthernet` and `lacp_plugin.so` provide the supported subset, LCP mirroring, `spec-vpp-interface-in-use.md` role registration, and graceful LACP withdrawal on clean managed VPP stop; unsupported leaves are refused at verify |

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/iface/logical-name-resolution.md` - selectors and aggregators
  → Decision: `config_apply.go` resolves against the config being applied via one listing per apply, never calling `Resolve`
  → Constraint: a bond wears a member's address, so `mac match` must exclude the bond and read membership from `IFLA_MASTER` (`devicesWithMAC`, `aggregatingDevices`); members stay selectable by their permanent address
  → Constraint: a member named by a selector is enslaved in Phase 2a after the selector map exists, never by logical name
- [ ] `docs/architecture/iface/management.md` - link event queue, resolver fan-out, and bond backend facts
  → Constraint: Phase 2a/2c/3 and `ifacenetlink.BondAddMember` keep enslaved members admin-down without active IPv6 link-local addresses; raw rtnetlink reads `IFLA_BOND_AD_LACP_ACTIVE`, `IFLA_BOND_AD_INFO`, and extra `IFLA_BOND_SLAVE_*` attributes without scraping `/proc/net/bonding/`
- [ ] `docs/architecture/core-design.md` - `ze:backend` and data-plane selectors
  → Decision: every data-plane selector names `kernel` or `vpp`; a backend that cannot build a bond or leaf exactly refuses at commit, reload, and `ze config validate`
  → Constraint: essential interface failures still follow existing plugin failure handling; VPP-only or kernel-only leaves are gated by `ze:backend` or the owning verifier
- [ ] `docs/architecture/config/yang-config-design.md` - YANG ownership and reference rules
  → Constraint: client settings owned by `cos` and `vrrp` stay in `ze-cos-conf.yang` and `ze-vrrp-conf.yang` as augments onto `bond`, never defined inside `ze-iface-conf.yang`
- [ ] `docs/architecture/vpp-host-tuning.md` and `docs/research/vpp-deployment-reference.md` - VPP startup.conf and plugin loading
  → Constraint: `vpp { plugins { lacp <bool>; } }` mirrors `wireguard_plugin.so` (default `false`, tree validator refuses `802.3ad` bonds on `backend vpp` when `lacp` is not enabled, `ze doctor` checks both parsed config and `vppctl show plugins`)
- [ ] `docs/features/interfaces.md` - interface model, declarative mutations, owned addresses, and VLAN MTU inheritance
  → Decision: interface state, MTU, and MAC changes stay declarative through config edit and `commit`; no `request interface` mutation command is added
- [ ] `docs/architecture/api/commands.md` - `show interface` envelope, kebab-case keys, pipes, and value kinds
  → Constraint: all new JSON fields under `bond` in `show interface` use lowercase kebab-case; `interface-type` value kind derives from `iface.KnownInterfaceTypes()`
- [ ] `docs/architecture/web-interface.md` - web UI interface views
  → Constraint: `page_interfaces.go` already derives types from `iface.SupportedTypes()`; adding the `bond` sub-page link to `workbench_sections.go` matches existing `ethernet`, `bridge`, and `tunnel` links
- [ ] `docs/architecture/config/syntax.md` - YANG syntax and list uniqueness
  → Constraint: `interface bond <name>` uses `ze:syntax "bracket"` on `leaf-list member`, matching `list bridge`, and keeps standard block/edge formatting rules
- [ ] `docs/architecture/plugin/plugin-system.md` - plugin startup and drain lifecycle
  → Constraint: Phase 6 graceful LACP withdrawal runs inside the `interface` plugin's registered `OnDrain` hook within `DrainBudget`

**Key insights:**
- `internal/component/iface/interface_reference.go` already derives `configuredInterfaceKinds()` dynamically from the compiled YANG schema (`schema.Lookup("interface")` list children), so `ze:reference "configured-interface"` picks up `bond` automatically with zero change to `interface_reference.go`.
- `internal/component/iface/config_bridge_members.go` currently calls `BridgeDelPort` only inside the rollback undo closure; it has no removed-member release loop, so cross-aggregator moves need a unified two-step release-before-enslave Phase 2a pass for both bonds and bridges.
- `deploy/kernel/runtime/runtime.config` and `runtime.require` do not enable `CONFIG_BONDING` (`7.3.0-ze` records `# CONFIG_BONDING is not set`), so the runtime kernel profile and `kernelcap_linux.go` probe must land in Phase 3 before QEMU tests can exercise Linux bonding.
- `vendor/go.fd.io/govpp/binapi/` contains neither `bond` nor `lacp` packages; Phase 6 starts with a standalone third-party vendoring commit generating VPP v26.06 `bond` and `lacp` binapi packages.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/iface/yang/ze-iface-conf.yang` - defines `ethernet`, `dummy`, `veth`, `bridge`, `tunnel`, `wireguard`, `xfrm`, `pppoe-client`, `loopback` using `interface-common`, `interface-l2`, and `interface-unit`; no `bond` list
- [ ] `internal/component/iface/backend.go` - `Backend` exposes `CreateBridge`, `BridgeAddPort`, `BridgeDelPort`, `BridgeSetSTP`; no bond CRUD or member/LACP state methods
- [ ] `internal/component/iface/config.go` - `bridgeEntry` embeds `ifaceEntry` and carries `Members`; `parseIfaceConfigWithOptions` enumerates interface kinds by literal key
- [ ] `internal/component/iface/config_apply.go` - Phase 1 creates links; Phase 2a runs `enslaveBridgeMembers`; Phase 2 sets MTU/MAC/offloads/units; Phase 2c sets admin-up; Phase 3 reconciles addresses; `devicesWithMAC` and `aggregatingDevices` already inspect `IFLA_MASTER`
- [ ] `internal/component/iface/config_bridge_members.go` - only calls `b.BridgeAddPort` with `b.BridgeDelPort` as the rollback undo; does not release members dropped from a bridge
- [ ] `internal/component/iface/discover.go` - `SupportedTypes()`, `KnownInterfaceTypes()`, `infoToZeType()` enumerate known kinds explicitly
- [ ] `internal/component/iface/show_interface.go` - `ShowInterfaceQuery` serves both daemon RPC and local `ze show interface`
- [ ] `internal/component/iface/doctor_linux.go` and `internal/component/iface/doctor_codes.go` - `checkEthernetInterfaces` uses `hasLowerDevice`; doctor codes registered in `doctorDiagnosticCodes`
- [ ] `internal/component/iface/interface_reference.go` - dynamically derives `configuredInterfaceKinds()` from compiled YANG schema
- [ ] `internal/component/iface/cmd/register_value_kinds.go` - `interface-type` value kind uses `iface.KnownInterfaceTypes()`
- [ ] `internal/plugins/iface/netlink/bridge_linux.go` - `BridgeAddPort` calls `LinkSetMaster` after checking master is a bridge; `BridgeDelPort` calls `LinkSetNoMaster`
- [ ] `internal/plugins/iface/netlink/counter_linux.go` - `counterSource.snapshot` reads raw `RTM_NEWLINK` attributes (`message.Data[unix.SizeofIfInfomsg:]`) for `bridgeSTPFromAttrs`
- [ ] `internal/plugins/iface/netlink/kernelcap_linux.go`, `register_kernelcap_linux.go`, `register_doctor_codes.go` - runtime kernel capability probes inside throwaway network namespaces (pattern: `xfrmInterfaceProbe`)
- [ ] `internal/plugins/iface/vpp/ifacevpp.go`, `query.go`, `doctor.go`, `lcp.go`, `verify_wireguard.go`, `register_wireguard_validator.go` - VPP interface backend, LCP pairing, and `wireguard_plugin.so` tree validator + doctor check
- [ ] `internal/component/vpp/startupconf.go`, `config.go`, `startup_feature.go` - emits `startup.conf` plugin enablement including `wireguard_plugin.so`
- [ ] `internal/component/config/graph.go` - `ifaceListKinds` hardcodes `dummy`, `ethernet`, `veth`, `bridge`, `tunnel`, `wireguard`, `xfrm`
- [ ] `internal/plugins/iface/ra/doctor.go` - `interfaceKinds` hardcodes `ethernet`, `veth`, `bridge`, `dummy`, `tunnel`, `wireguard`, `xfrm`
- [ ] `internal/component/web/workbench_sections.go` - hardcodes Interfaces sub-page links (`all`, `ethernet`, `bridge`, `vlan`, `tunnel`, `traffic`)
- [ ] `internal/plugins/cos/yang/ze-cos-conf.yang` and `internal/plugins/vrrp/yang/ze-vrrp-conf.yang` - augment `ethernet`, `dummy`, `veth`, `bridge` (and their `unit` / `ipv4` / `ipv6` subtrees)
- [ ] `vendor/github.com/vishvananda/netlink/link.go`, `link_linux.go`, `nl/link_linux.go` - `Bond` and `BondSlave` structs omit `IFLA_BOND_AD_LACP_ACTIVE`, leave `IFLA_BOND_AD_INFO` as a `TODO`, and omit extra slave attrs (`PRIO`, `ACTOR_PORT_PRIO`, `AD_CHURN_*`)
- [ ] `deploy/kernel/runtime/runtime.config` and `runtime.require` - omit `CONFIG_BONDING`
- [ ] `pkg/plugin/sdk/sdk_drain.go` - plugin drain hook (`OnDrain`, `DrainBudget`)

**Behavior to preserve:**
- Bridges, veths, tunnels, WireGuard, XFRM, PPPoE clients, and loopback behave identically to today.
- `mac match` keeps excluding aggregators and stacked devices via `IFLA_MASTER`.
- `configured-interface` reference checks and `interface-type` completion keep deriving dynamically from schema / `KnownInterfaceTypes()`.
- Daemon restart with an unchanged bond config on `backend kernel` (or `backend vpp` with `vpp.external == true`) adopts the existing bond with zero member flap.
- Existing `show interface` JSON shape keeps all current fields unchanged; bond state is added as an optional `bond` object (`omitempty`).

**Behavior to change:**
- Add `interface bond <name>` YANG list, mode/LACP/kernel-only leaves, and `cos`/`vrrp`/`qos-maps` augments.
- Replace literal-key enumeration across `internal/component/iface`, `internal/component/config/graph.go`, and `internal/plugins/iface/ra/doctor.go` with a package-level interface-kind registry (`register_kind_*.go`).
- Extend Phase 2a to release removed bond and bridge members before enslaving new ones (fixes pre-existing bridge drop gap).
- Add kernel bond backend (including raw rtnetlink for attributes missing in vendored `vishvananda/netlink`), `CONFIG_BONDING=y` in runtime kernel profile, and `bond` kernel capability probe.
- Add `show interface` bond state, `ze doctor` bond checks, Prometheus bond gauges, and `workbench_sections.go` `bond` nav link.
- Add Phase 6 (post-release) VPP bond + LACP backend, `vpp plugins lacp` startup config + validator + doctor check, LCP mirroring, `spec-vpp-interface-in-use.md` role registration, and `OnDrain` graceful LACP withdrawal for managed VPP.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Bridge kind and Phase 2a member enslave | `internal/component/iface/config.go` (`bridgeEntry`), `internal/component/iface/config_bridge_members.go` (`enslaveBridgeMembers`), `internal/plugins/iface/netlink/bridge_linux.go` (`BridgeAddPort`, `BridgeDelPort`) | Creates a bridge and enslaves resolved members via `LinkSetMaster`; only calls `BridgeDelPort` on rollback undo | Extends: adds a unified two-step Phase 2a release-before-enslave pass covering both `bond` and `bridge` members, reusing the same selector binding map (`interfaceTargets`) |
| Selector exclusion of aggregators | `internal/component/iface/config_apply.go` (`devicesWithMAC`, `aggregatingDevices`), `internal/component/iface/doctor_linux.go` (`hasLowerDevice`) | Excludes any device acting as an `IFLA_MASTER` from answering a member's MAC selector and stops doctor from flagging enslaved members missing | Extends: already handles bonds structurally via `IFLA_MASTER`; this spec adds tests proving AC-8 on bonds |
| Raw rtnetlink attribute decoding | `internal/plugins/iface/netlink/counter_linux.go` (`counterSource.snapshot`, `bridgeSTPFromAttrs`) | Reads raw `RTM_NEWLINK` attributes beyond `vishvananda/netlink`'s decoded struct | Extends: reuses this exact pattern for `IFLA_BOND_AD_LACP_ACTIVE`, `IFLA_BOND_AD_INFO`, and extra `IFLA_BOND_SLAVE_*` attributes without patching `vendor/` |
| Runtime kernel capability probe | `internal/plugins/iface/netlink/kernelcap_linux.go` (`xfrmInterfaceProbe`), `register_kernelcap_linux.go` | Probes netlink link creation in a throwaway network namespace and emits `doctor-*-unavailable` / `doctor-*-unknown` | Extends: registers `bond` probe (`RTM_NEWLINK` kind `bond` with invalid mode) emitting `doctor-bond-unavailable` / `doctor-bond-unknown` |
| Backend capability gate | `ze:backend` extension, `validateBackendGate` | Refuses unsupported nodes at commit, reload, and `ze config validate` | Extends: `list bond` declares `ze:backend "kernel vpp"`; kernel-only leaves declare `ze:backend "kernel"`; Phase 6 verifier refuses VPP-unsupported hash policies |
| VPP optional plugin enablement | `internal/component/vpp/startupconf.go` (`s.Plugins.Wireguard`), `internal/plugins/iface/vpp/verify_wireguard.go` (`verifyWireguardPluginTree`), `doctor.go` (`checkVPPWireguardPlugin`) | Gates `wireguard_plugin.so` in `startup.conf`, validates candidate tree across `interface` and `vpp` roots, and reports missing plugin in `ze doctor` | Extends: mirrors the exact pattern for `lacp_plugin.so` via `vpp { plugins { lacp <bool>; } }` and `verifyLACPPluginTree` |
| VPP interface-in-use role registry | `plan/post-release/features/spec-vpp-interface-in-use.md` (`vpp.RegisterInterfaceRoleProvider`) | Tracks incompatible VPP interface roles (`RoleBridgeMember`, `RoleMirrorDest`, `RoleLCP`, `RoleFeature`) | Extends (Phase 6): registers bond-member role so enslaved members refuse LCP, bridge, mirror-dest, and feature attachment while bonds allow `RoleLCP` and `RoleFeature` |
| Plugin drain hook | `pkg/plugin/sdk/sdk_drain.go` (`OnDrain`, `DrainBudget`) | Runs cleanup hooks on clean daemon stop within a declared deadline | Extends (Phase 6): `interface` plugin registers `OnDrain` (`DrainBudget: 5s`) to detach `802.3ad` members and wait ~200 ms on managed VPP stops only |
| Dynamic interface reference source | `internal/component/iface/interface_reference.go` (`configuredInterfaceKinds`) | Derives interface list kinds from compiled YANG schema for `ze:reference "configured-interface"` | Does not apply (already dynamic): automatically includes `bond` with no edit |
| `show interface` single query producer | `internal/component/iface/show_interface.go` (`ShowInterfaceQuery`), `internal/component/iface/cmd/register_value_kinds.go` | Serves daemon RPC and local `ze show interface` from one query type and `KnownInterfaceTypes()` | Extends: adds optional `bond` payload field (`omitempty`) and derives `KnownInterfaceTypes()` from the interface-kind registry |
| Interface-kind parsing and lists | `internal/component/iface/config.go` (`parseIfaceConfigWithOptions`), `discover.go` (`SupportedTypes`, `infoToZeType`), `internal/component/config/graph.go` (`ifaceListKinds`), `internal/plugins/iface/ra/doctor.go` (`interfaceKinds`) | Hardcode interface kind names in multiple switches and slices | Replaces: introduces a package-level interface-kind registry (`register_kind_*.go`) that all four consumers derive from |
| CoS and VRRP YANG augments | `internal/plugins/cos/yang/ze-cos-conf.yang`, `internal/plugins/vrrp/yang/ze-vrrp-conf.yang` | Augment `ethernet`, `dummy`, `veth`, `bridge` (and `unit` / `ipv4` / `ipv6`) | Extends: adds matching augments targeting `bond`, `bond/unit`, `bond/unit/ipv4`, and `bond/unit/ipv6` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| standards/rfc/short/rfc7950.md | Compliance Checklist | `internal/component/iface`, `internal/component/config` | "[RFC7950-9.6-1] [MUST] The enumeration built-in type represents values from a set of assigned names. (§9.6)" | agrees | Bond `mode`, `hash-policy`, `primary-reselect`, `fail-over-mac`, `lacp/rate`, `lacp/mode`, and `lacp/select` are all validated as YANG enumerations |
| docs/architecture/iface/logical-name-resolution.md | The config apply path translates, and does not go through the resolver | Required Reading | "A bridge member is enslaved in Phase 2a, after the map exists, rather than beside the bridge create in Phase 1" | agrees | Bond members are enslaved in Phase 2a using the same `interfaceTargets` map, after release of removed bond and bridge members |
| docs/architecture/iface/management.md | Facts | Step 2 fact | "Vendored `vishvananda/netlink` `Bond` and `BondSlave` expose `Mode`, `XmitHashPolicy`, `LacpRate`, `MinLinks`, `AdSelect`, `AdActorSysPrio`, `Primary`, `PrimaryReselect`, `FailOverMac`, `Miimon`, `UpDelay`, `DownDelay`, `BondSlave.State`, `MiiStatus`, `LinkFailureCount`, `PermHardwareAddr`, `AggregatorId`, `AdActorOperPortState`, and `AdPartnerOperPortState`, while omitting `IFLA_BOND_AD_LACP_ACTIVE` and leaving `parseBondData` `IFLA_BOND_AD_INFO` as an unimplemented `TODO`." | agrees | Kernel backend uses vendored netlink for supported fields and raw rtnetlink for `IFLA_BOND_AD_LACP_ACTIVE`, `IFLA_BOND_AD_INFO`, and extra slave attrs |
| docs/architecture/iface/management.md | Facts | Step 2 fact | "Ze's runtime kernel profile (`deploy/kernel/runtime/runtime.config` and `deploy/kernel/runtime/runtime.require`) currently omits `CONFIG_BONDING` (built kernel `7.3.0-ze` records `# CONFIG_BONDING is not set`), whereas `CONFIG_BRIDGE`, `CONFIG_VETH`, `CONFIG_DUMMY`, `CONFIG_VLAN_8021Q`, `CONFIG_WIREGUARD`, and `CONFIG_XFRM_INTERFACE` are built in (`=y`)." | agrees | Phase 3 adds `CONFIG_BONDING=y` to `runtime.config`, requires it in `runtime.require`, and probes it in `kernelcap_linux.go` |
| docs/architecture/iface/management.md | Facts | Step 2 fact | "Linux 7.3 UAPI (`include/uapi/linux/if_link.h`) defines `IFLA_BOND_AD_LACP_ACTIVE` (29, `u8`: `0`=passive, `1`=active), `IFLA_BOND_AD_INFO_*` (aggregator, num_ports, actor_key, partner_key, partner_mac), and `IFLA_BOND_SLAVE_*` (state, mii_status, link_failure_count, perm_hwaddr, queue_id, ad_aggregator_id, ad_actor_oper_port_state `u8`, ad_partner_oper_port_state `u16`, prio, actor_port_prio, ad_churn_actor_state, ad_churn_partner_state), and defines no netlink attribute for per-member LACPDU packet counters." | agrees | `show interface` omits optional LACPDU packet counters (`omitempty`) on kernel rather than scraping `/proc` or fabricating zeros |
| docs/architecture/iface/management.md | Facts | Step 2 fact | "In Linux bonding (`drivers/net/bonding/`), `bond_enslave` copies the first slave's MAC onto a bond whose address type is `NET_ADDR_RANDOM` (`bond_set_dev_addr` -> `NET_ADDR_STOLEN`), preserves the bond MAC when subsequent slaves are appended or an explicit MAC is set (`NET_ADDR_SET`), and sets `IFF_NO_ADDRCONF` after `dev_close` so enslaved slaves carry no active IPv6 link-local; `bond_3ad_set_carrier` checks `__agg_active_ports(active) < bond->params.min_links` so carrier-up non-collecting slaves do not satisfy `min_links`; `bond_options.c` permits live updates to `xmit_hash_policy`, `min_links`, `ad_actor_sys_prio`, `primary`, `primary_reselect`, and `miimon`, requires `BOND_OPTFLAG_IFDOWN` for `lacp_rate`, `lacp_active`, and `ad_select`, and requires `BOND_OPTFLAG_NOSLAVES` for `mode` and `fail_over_mac`." | agrees | Phase 3 reload matrix, MAC handling, IPv6 link-local suppression, and `min-links` crossed-strand test follow these exact Linux bonding semantics; unverified status is tracked in Choices for Thomas |
| docs/research/vpp-deployment-reference.md | Facts | Step 2 fact | "`vendor/go.fd.io/govpp/binapi/` carries the `bond` and `lacp` generated binary-API packages from `go.fd.io/govpp v0.13.0` (commit `d5d2eb17a2`), with CRCs matching VPP v26.06-release (`bond.api` v2.1.0 `0xa03f5330`, `lacp.api` v2.0.0 `0xe1609dab`)." | agrees | Phase 6 vendored VPP v26.06 `bond` and `lacp` binapi packages in standalone commit `d5d2eb17a2` |
| docs/research/vpp-deployment-reference.md | Facts | Step 2 fact | "VPP v26.06 `src/vnet/bonding/bond.api` defines `bond_create2` (`id`, `use_custom_mac`, `mac_address`, `mode` in round-robin/active-backup/xor/broadcast/lacp, `lb` in L2/L34/L23/RR/BC/AB, `numa_only`, `gso`), `bond_delete`, `bond_add_member` (`sw_if_index`, `bond_sw_if_index`, `is_passive`, `is_long_timeout`), `bond_detach_member`, `sw_bond_interface_dump`, and `sw_member_interface_dump`, with no API fields for `min_links`, active-backup `primary`, `ad_actor_sys_prio`, `ad_select`, `fail_over_mac`, `miimon`, or `encap2+3`/`encap3+4`/`vlan+srcmac` hash policies; `src/plugins/lacp/lacp.api` (`lacp_plugin.so`) defines `sw_interface_lacp_dump`/`sw_interface_lacp_details` exposing actor/partner system priority, system ID, key, port priority, port number, and state bitmasks (and no LACPDU packet counters)." | agrees | Phase 6 exact-or-reject matrix matches these verified APIs; proven by `TestVPPBondLACPDeployment` |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "hash of the yang we pre-compiled" | agrees | Adding `bond` YANG nodes and augments regenerates the YANG cache hash cleanly |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "generates the built-in YANG cache on its first build" | agrees | No generated YANG Go files or cache manifest are committed |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "follow shell key conventions: Ctrl+C cancels active overlays" | agrees | Unchanged interactive editor key behavior |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "MUST be defined by X's module, attached to the client's tree by `augment`" | agrees | `cos` and `vrrp` augments on `bond` remain in `ze-cos-conf.yang` and `ze-vrrp-conf.yang`, never inside `ze-iface-conf.yang` |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Unrelated BGP BFD leaves; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "Standardize all BFD clients on the BGP form `bfd { profile <name>; }`" | agrees | Unrelated BFD client grammar; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "offers adoption when it opens: it lists the other sessions" | agrees | Unrelated session adoption; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "adoption offer is by identity (account and origin)" | agrees | Unrelated session adoption; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "Adopting requires the `config set` permission" | agrees | Unrelated session adoption; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "Only the sessions of the same user and the same origin are offered" | agrees | Unrelated session adoption; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "config editor's session verbs are verb first" | agrees | Unrelated session verbs; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "allow and deny source lists of a service are checked by the service itself" | agrees | Unrelated service ACLs; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | Unrelated WireGuard ACLs; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "`policy { address-group <name> }` is Ze's one named list of addresses" | agrees | Bonds add no named address list |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "deny, drop or reject rule that names an empty address group is refused at commit" | agrees | Unrelated firewall/policy rule; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | Unrelated address list keyword; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | Unrelated address list literal; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "names an address group holding `none` is accepted and blocks nobody" | agrees | Unrelated address group rule; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "Every named definition a config references by `@name` lives under `policy`" | agrees | Bonds introduce no `@name` definition |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "address group names each source of its members by the form of its entries: `cidr [ ... ]`" | agrees | Unrelated address group syntax; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "list may name a defined empty group alongside other members" | agrees | Unrelated address group rule; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | Unrelated policy group names; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "nonempty group with no address of the table’s family is refused" | agrees | Unrelated policy group family check; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "longest matching prefix wins across service `allow-from` and `deny-from`" | agrees | Unrelated service ACL matching; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "Equal-length matches on both service lists deny access" | agrees | Unrelated service ACL tie-break; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "management access change that would lock out the committing session requires a confirmed commit" | agrees | Risk R-1 calls out commit confirm when enslaving the management NIC; no lock-out override is bypassed |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | Unrelated policy pruning; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "Investigate chained set lookups and XFRM marks before setting any expansion limit" | agrees | Unrelated IPsec policy limit; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | Unrelated address group sources; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "address group `url` accepts HTTP and HTTPS without a scheme warning" | agrees | Unrelated address group URL; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "Use the group-level `invert yes` modifier for the complement of membership" | agrees | Unrelated address group invert; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | Unrelated address group invert; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "refuse `invert yes` on `dynamic` address groups at commit" | agrees | Unrelated dynamic group invert; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "Correlated `(source, destination)` 2-tuples stay separate from unary" | agrees | Unrelated superseded row; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "Add `external` as a 6th mutually exclusive firewall-augmented membership source" | agrees | Unrelated external address group; untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface`, `internal/component/config` | "remove `address-pair-group`, `source-destination-address`, PIPAPO concatenated pair lowering" | agrees | Unrelated address-pair-group removal; untouched |
| docs/features/interfaces.md | Design decisions | `internal/component/iface`, `internal/plugins/iface/netlink` | "`ze init` claims every discovered device by default" | agrees | Unchanged `ze init` discovery behavior |
| docs/features/interfaces.md | Design decisions | `internal/component/iface`, `internal/plugins/iface/netlink` | "`ze init --confirm` takes only an explicit answer" | agrees | Unchanged `ze init --confirm` behavior |
| docs/features/interfaces.md | Design decisions | `internal/component/iface`, `internal/plugins/iface/netlink` | "declarative through configuration editing and `commit`; no `request interface` mutation command" | agrees | Bond creation, member changes, and parameter updates are purely declarative config changes |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP" | agrees | Kernel-only bond leaves carry `ze:backend "kernel"` and VPP-unsupported hash policies are refused by the verifier under `backend vpp` |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "mismatch is refused at daemon start as well as at commit, reload and `ze config validate`" | agrees | Narrowed by the 2026-11-26 always-starts row; interface commits, reloads, and validate enforce one shared verdict |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set`" | agrees | Unrelated firewall verifier rule; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | `list bond` declares `ze:backend "kernel vpp"`; kernel-only leaves declare `ze:backend "kernel"`; never `netlink` |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Unrelated BGP policy; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "one underlying `policychain.Sets` next-hop intent exposed in two authoring forms" | agrees | Unrelated BGP policy; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | Unrelated BGP policy; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "standard last-write-wins folding while the auto-appended trailing `next-hop:auto`" | agrees | Unrelated BGP policy; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | Unrelated BGP policy; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | Unrelated BGP policy; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "published through one queryable implied-filter seam" | agrees | Unrelated BGP filter display; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | Unrelated non-essential service startup rule |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "superseded for the start: ze starts, that feature stays off, and `ze doctor` reports" | agrees | Unrelated non-essential start-time mismatch rule |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "The essential services, which are the interfaces, the firewall, the FIB" | agrees | Interface plugin stays essential |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | Superseded by 2026-12-14 row; no new mandatory declarations added |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "ze keeps only the management plane running" | agrees | Superseded by 2026-12-14 row; no management-only boot mode added |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30" | agrees | Uses existing interface plugin failure handling unchanged |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "reaches the peers without the reactor lock `r.mu`" | agrees | Unrelated BGP reactor lock; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "choose their peers under the lock, release it, and then write" | agrees | Unrelated BGP reactor lock; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "incomplete BGP peer definition, an undecodable peer family or a dynamic group" | agrees | Unrelated BGP peer failures; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "accepted configuration commit retries every BGP neighbour" | agrees | Unrelated BGP peer retry; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "`source-address` and `destination-address` are leaf-lists" | agrees | Unrelated firewall leaf-lists; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | Unrelated MPLS/FIB routing; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "built-in `admin` and `read-only` authorization profiles" | agrees | Unrelated authz profiles; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "BGP prefix-list entry may name an address group (`policy address-group`)" | agrees | Unrelated BGP prefix-list; untouched |
| docs/architecture/plugin/plugin-system.md | Design decisions | `internal/component/iface` | "starts each declared external program in query mode, never its run loop" | agrees | Bond validation reads only the YANG tree and interface-kind registry |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/component/vpp`, `internal/plugins/iface/vpp` | "Ze refuses to run VPP unmanaged" | agrees | Phase 6 graceful LACP withdrawal acts only on Ze-managed VPP (`vpp.external == false`) |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/component/vpp`, `internal/plugins/iface/vpp` | "manage and restart an external VPP: through a systemd unit, or by starting the binary directly" | agrees | Unchanged external VPP lifecycle |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/component/vpp`, `internal/plugins/iface/vpp` | "when the VPP process is alive, forwarding continued, and Ze reconnects" | agrees | Phase 6 reads `sw_bond_interface_dump` and `sw_member_interface_dump` to adopt live bonds without flap |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/component/vpp`, `internal/plugins/iface/vpp` | "When VPP could have crashed or stopped forwarding, Ze reflects it" | agrees | Unchanged VPP crash handling |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/component/vpp`, `internal/plugins/iface/vpp` | "One timer: the alive test and the loss declaration" | agrees | Superseded by Two limits row; untouched |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/component/vpp`, `internal/plugins/iface/vpp` | "makes sure the process is terminal (kill through the retained pidfd" | agrees | Unchanged VPP termination path |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/component/vpp`, `internal/plugins/iface/vpp` | "Inside the single timer Ze reconnects to the same pidfd-proven process" | agrees | Unchanged VPP recovery forms |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/component/vpp`, `internal/plugins/iface/vpp` | "Blackholing during the restart is accepted." | agrees | Unchanged VPP restart behavior |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/component/vpp`, `internal/plugins/iface/vpp` | "detects the settings and adapts. No unit policy is required" | agrees | Unchanged systemd unit handling |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/component/vpp`, `internal/plugins/iface/vpp` | "Two limits. The alive test and the loss declaration use the same time" | agrees | Unchanged VPP loss timers |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/component/vpp`, `internal/plugins/iface/vpp` | "Form (1) adopts on the presence of data" | agrees | Phase 6 background reconcile repairs bond drift without killing a live VPP |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/component/vpp`, `internal/plugins/iface/vpp` | "recovery deadline and a crash-loop limit (N restarts inside a window)" | agrees | Unchanged recovery bounds |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/component/vpp`, `internal/plugins/iface/vpp` | "After a withdrawal Ze keeps retrying recovery with a growing backoff." | agrees | Unchanged recovery retry |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/component/vpp`, `internal/plugins/iface/vpp` | "The VPP loss itself triggers no withdrawal" | agrees | Unchanged VPP loss handling |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/component/vpp`, `internal/plugins/iface/vpp` | "whose pidfd does not resolve to the configured systemd unit is reported" | agrees | Unchanged pidfd check |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/component/vpp`, `internal/plugins/iface/vpp` | "no installation of Ze is without it" | agrees | Applies from first VPP-shipping release |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/component/vpp`, `internal/plugins/iface/vpp` | "Ze starts only its own VPP, the one installed with Ze" | agrees | Unchanged binary selection |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/component/vpp`, `internal/plugins/iface/vpp` | "Every Ze patch is ported to VPP version 26" | agrees | Phase 6 targets VPP v26.06 `bond.api` and `lacp.api` |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/component/vpp`, `internal/plugins/iface/vpp` | "Every appliance image carries Ze's VPP, test images included" | agrees | Applies from first VPP-shipping release |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/component/vpp`, `internal/plugins/iface/vpp` | "nFPM stays the tool that assembles the package" | agrees | Unchanged packaging |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/component/vpp`, `internal/plugins/iface/vpp` | "VPP is post-release. The first release ships the Linux kernel data plane and carries no VPP" | agrees | All VPP bond work is kept post-release inside Phase 6 of this post-release spec |
| docs/architecture/vpp-host-tuning.md | Design decisions | `internal/component/vpp` | "does not believe the host has enough resources for VPP to remain stable, it warns" | agrees | Unchanged VPP resource estimate warning |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "The pipe wins: a command path names the subject and stops" | agrees | `show interface` keeps its existing subject and pipe surface |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "A pipe operation works on the answer of the command before it." | agrees | No custom pipe bypass |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "reserve storage for its restart marker" | agrees | Unrelated BGP GR marker; untouched |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "In `\| text` and `\| table` output, a record holding scalar keys beside a nested list" | agrees | `show interface bond0` renders bond scalar fields above the member list |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | Unrelated BGP command; untouched |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | Bond config uses declarative edit and `commit` only |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Unchanged shell commands |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "Each operational subject owns one rich, logically nested data tree" | agrees | Bond state nests cleanly under `show interface`'s `bond` key |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "`\| status` and `\| summary` are standard pipe commands" | agrees | Unchanged pipe vocabulary |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally" | agrees | Structured JSON keeps the same `bond` shape regardless of terminal width |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze" | agrees | Bond members are a list of rows with `name`, never a map keyed by member name |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "`peer` vs `address` field names across all five `show bgp`" | agrees | Unrelated BGP peer row fields; untouched |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "Uniform route payload shape and pipe lookup" | agrees | Unrelated BGP route row; untouched |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "Every command that has `\| limit` keys declares one default selector" | agrees | `show interface bond0` continues to rewrite through `\| limit name bond0` |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "When the one word typed after a command names a view that command registers" | agrees | Unchanged view precedence |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "A word left over after a command's declared grammar" | agrees | Unchanged leftover-word refusal |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | `interface-type` accepts `bond` automatically via `iface.KnownInterfaceTypes()` |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "whose `\| limit family` key has the BGP address family as its type" | agrees | Unrelated BGP family key; untouched |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | No aliases or deprecated spellings added |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | No new view or child command added |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "configured object whose name is the word of a child command, below a command that selects that object" | agrees | Bond names use the existing `ValidateIfaceName` guard |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "one word typed after `show bgp rib` is an IP form" | agrees | Unrelated `show bgp rib` selector; untouched |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "`\| limit` is pre-processing: it narrows the command's own data" | agrees | Unchanged pipe ordering |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "The BGP peers are their own subject, `show bgp peer`" | agrees | Unrelated BGP peer command; untouched |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "`show bgp peer` answers the peer rows themselves" | agrees | Unrelated BGP peer answer; untouched |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "`show bgp \| summary` answers the BGP summary" | agrees | Unrelated BGP summary; untouched |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "State\|#Active/Received/Accepted/Damped" | agrees | Unrelated BGP summary cell; untouched |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | Unrelated BGP history; untouched |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected (`kebab-case`)" | agrees | All new `bond` JSON keys and member columns use lowercase kebab-case (`hash-policy`, `min-links`, `lacp-rate`, `lacp-mode`, `system-priority`, `aggregator-id`, `actor-system-id`, `partner-system-id`, `actor-state`, `partner-state`, `lacpdu-rx`, `lacpdu-tx`) |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "On `show bgp peer`, the default key is `name`. `show bgp peer Check`" | agrees | Unrelated BGP peer selector; untouched |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "filter per the destination ip (ip)" | agrees | Unrelated BGP peer `ip` filter; untouched |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "`\| limit asn 65001` selects peers in remote AS 65001" | agrees | Unrelated BGP peer `asn` filter; untouched |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "On `show bgp peer`, `name` selects a configured name only." | agrees | Unrelated BGP peer selector; untouched |
| docs/architecture/api/process-protocol.md | Design decisions | `internal/component/iface` | "Every engine operation names the message it carries or `none`" | agrees | No new engine operation added |
| docs/architecture/api/process-protocol.md | Design decisions | `internal/component/iface` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Bond interface events use the existing lossless interface event bus |
| docs/architecture/api/process-protocol.md | Design decisions | `internal/component/iface` | "plugin that only an optional dependency edge loads" | agrees | Unchanged optional plugin boot rule |
| docs/architecture/api/process-protocol.md | Design decisions | `internal/component/iface` | "mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | Unrelated ExaBGP grant; untouched |
| docs/architecture/config/syntax.md | Design decisions | `internal/component/config` | "short form at the edge of the tree is a screen display only" | agrees | Unchanged display folding |
| docs/architecture/config/syntax.md | Design decisions | `internal/component/config` | "list the printer groups into one multi-entry block" | agrees | Unchanged grouped list display |
| docs/architecture/config/syntax.md | Design decisions | `internal/component/config` | "validation hint whose line is the line that opens a context" | agrees | Unchanged context hint display |
| docs/architecture/config/syntax.md | Design decisions | `internal/component/config` | "deactivated list entry never shares its key with another entry" | agrees | `bond` obeys standard single-key list uniqueness |
| docs/architecture/config/syntax.md | Design decisions | `internal/component/config` | "`ze config edit -f` refuses a config name the folder's store holds" | agrees | Unchanged file-mode guard |
| docs/architecture/config/syntax.md | Design decisions | `internal/component/config` | "`connection md5` of a BGP peer, a group and a dynamic group holds `password` alone" | agrees | Unrelated BGP MD5 leaf; untouched |
| docs/architecture/web-interface.md | Design decisions | `internal/component/web` | "No default: refuse to start Looking Glass unless auth-mode" | agrees | Unrelated LG auth; untouched |
| docs/architecture/web-interface.md | Design decisions | `internal/component/web` | "Login form + session cookie (matching the web UI)" | agrees | Unrelated LG login; untouched |
| docs/architecture/web-interface.md | Design decisions | `internal/component/web` | "Gate the JSON API under the same per-user authentication" | agrees | Unrelated LG API auth; untouched |
| docs/architecture/web-interface.md | Design decisions | `internal/component/web` | "Enforce each authenticated user's RBAC profile against the underlying show commands" | agrees | Unrelated LG RBAC; untouched |
| docs/architecture/web-interface.md | Design decisions | `internal/component/web` | "browser that presents no credential to the web UI, or to a looking glass in `user` mode" | agrees | Unrelated web auth redirect; untouched |
| docs/architecture/web-interface.md | Design decisions | `internal/component/web` | "shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | Unrelated auth mode naming; untouched |
| docs/architecture/web-interface.md | Design decisions | `internal/component/web` | "looking glass is a public service that needs neither TLS nor authentication" | agrees | Unrelated LG TLS; untouched |
| docs/architecture/web-interface.md | Design decisions | `internal/component/web` | "RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Unrelated LG API TLS; untouched |
| docs/architecture/fleet-config.md | Design decisions | `internal/component/config` | "installs it on the running listener at that reload" | agrees | Unrelated managed listener cert reload; untouched |
| docs/architecture/fleet-config.md | Design decisions | `internal/component/config` | "Allow first provisioning and later edits from the device’s web Config tab" | agrees | Unrelated fleet web editing; untouched |
| docs/architecture/update-building.md | Design decisions | `internal/component/config` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | Unrelated FlowSpec option; untouched |
| docs/architecture/update-building.md | Design decisions | `internal/component/config` | "condition-flip rebuild of a direct row (`refeed-local`)" | agrees | Unrelated BGP update rebuild; untouched |
| docs/features/dns-resolver.md | Design decisions | `internal/component/config` | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | Unrelated DNS resolver; untouched |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | `internal/component/config` | "Ze excludes BGP route-flap dampening (RFC 2439)" | agrees | Unrelated BGP dampening; untouched |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | `internal/component/config` | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | Unrelated BGP re-advertisement; untouched |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | `internal/component/config` | "unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | Unrelated BGP re-advertisement; untouched |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | `internal/component/config` | "peer's link scope is published by the watch fan-out" | agrees | Unrelated BGP link scope; untouched |
| docs/architecture/l2tp/bng-5-pppoe.md | Design decisions | `internal/component/config` | "D-1, a VPP API loss with the process alive, is resolved by the VPP lifecycle rules" | agrees | Unrelated PPPoE lifecycle; untouched |
| docs/architecture/l2tp/bng-5-pppoe.md | Design decisions | `internal/component/config` | "When Ze adopts the VPP, retained owners are read back by exact identity" | agrees | Unrelated PPPoE adoption; untouched |
| docs/architecture/l2tp/bng-5-pppoe.md | Design decisions | `internal/component/config` | "a reconnect to the same pidfd-proven process whose full readback matches (option C) keeps the sessions" | agrees | Unrelated superseded PPPoE row; untouched |
| docs/architecture/l2tp/bng-5-pppoe.md | Design decisions | `internal/component/config` | "resolves on the VPP lifecycle's two recovery forms" | agrees | Unrelated PPPoE recovery; untouched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | `internal/component/config` | "Static policy groups hold values without per-entry expiry" | agrees | Unrelated policy group; untouched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | `internal/component/config` | "All firewall tables referencing a dynamic policy group share its learned addresses" | agrees | Unrelated dynamic group; untouched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | `internal/component/config` | "Refresh the shared expiry of a learned address" | agrees | Unrelated dynamic group; untouched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | `internal/component/config` | "restrict each `dynamic` address group to at most one firewall table" | agrees | Unrelated dynamic group; untouched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | `internal/component/config` | "Preserve learned `dynamic` group entries and remaining timeouts" | agrees | Unrelated dynamic group; untouched |
| docs/architecture/hub-architecture.md | Design decisions | `internal/component/config` | "Start interfaces first, then configured SSH independently of BGP" | agrees | Bond apply happens inside the existing interfaces startup step |
| docs/architecture/hub-architecture.md | Design decisions | `internal/component/config` | "Start eligible routing protocols in ascending order of configured `rib distance`" | agrees | Unrelated routing startup order; untouched |
| docs/architecture/hub-architecture.md | Design decisions | `internal/component/config` | "Start configured SSH without waiting for VPP firewall programming" | agrees | Unrelated SSH startup; untouched |
| docs/architecture/hub-architecture.md | Design decisions | `internal/component/config` | "Stagger eligible routing protocol starts by one second" | agrees | Unrelated routing stagger; untouched |
| docs/architecture/hub-architecture.md | Design decisions | `internal/component/config` | "govern configuration apply order on boot, recovery and live commits" | agrees | Bonds apply inside the existing interfaces step |
| docs/architecture/hub-architecture.md | Design decisions | `internal/component/config` | "Order BGP in the routing configuration apply sequence by `rib distance ebgp`" | agrees | Unrelated BGP apply order; untouched |
| docs/architecture/storage-backends.md | Design decisions | `internal/component/config` | "Configuration restore uses the active saved filter records in an existing backup" | agrees | Unrelated backup restore; untouched |
| docs/architecture/storage-backends.md | Design decisions | `internal/component/config` | "stage the selected configuration with its filter inputs" | agrees | Unrelated live restore; untouched |
| docs/architecture/storage-backends.md | Design decisions | `internal/component/config` | "Keep the BGP graceful-restart marker beside the database" | agrees | Unrelated BGP GR marker; untouched |
| docs/architecture/api/architecture.md | Design decisions | `internal/component/config` | "places an inline `# implied: ...` comment on the same line" | agrees | Unrelated implied display; untouched |
| docs/architecture/api/architecture.md | Design decisions | `internal/component/config` | "Everything on the bus is a participant named by its configuration path" | agrees | Unrelated bus participants; untouched |
| docs/architecture/api/architecture.md | Design decisions | `internal/component/config` | "A `send > to` list written on a participant replaces the destinations" | agrees | Unrelated bus config; untouched |
| docs/architecture/api/architecture.md | Design decisions | `internal/component/config` | "A `receive > from` list limits who may address a participant" | agrees | Unrelated bus config; untouched |
| docs/architecture/api/architecture.md | Design decisions | `internal/component/config` | "send and a receive allow-list of message names" | agrees | Unrelated bus config; untouched |
| docs/architecture/api/architecture.md | Design decisions | `internal/component/config` | "compile into one filter per participant" | agrees | Unrelated bus config; untouched |
| docs/architecture/api/architecture.md | Design decisions | `internal/component/config` | "bus does not arbitrate between participants" | agrees | Unrelated bus arbitration; untouched |
| docs/architecture/api/architecture.md | Design decisions | `internal/component/config` | "One display shows every registered default beside what the operator wrote" | agrees | Unrelated bus display; untouched |
| docs/architecture/api/architecture.md | Design decisions | `internal/component/config` | "Keep allowing plaintext gNMI on loopback" | agrees | Unrelated gNMI TLS; untouched |
| docs/architecture/api/architecture.md | Design decisions | `internal/component/config` | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | Unrelated BGP distribution; untouched |
| docs/architecture/api/architecture.md | Design decisions | `internal/component/config` | "origin NLRI that carries an explicit `path-information`" | agrees | Unrelated ADD-PATH rail; untouched |
| docs/architecture/api/architecture.md | Design decisions | `internal/component/config` | "dissemination role graph is compiled once per input generation" | agrees | Unrelated dissemination graph; untouched |
| docs/architecture/api/architecture.md | Design decisions | `internal/component/config` | "API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | Unrelated API config sessions; untouched |
| docs/architecture/ike/ipsec-7-ikev2-engine.md | Design decisions | `internal/component/config` | "IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | Unrelated IPsec engine; untouched |
| docs/architecture/cli/command-completion.md | Design decisions | `internal/component/config` | "keyed `\| limit` key that declares a value check completes its value from that declaration" | agrees | `interface-type` completes `bond` from `KnownInterfaceTypes()` |
| docs/architecture/testing/interop.md | Design decisions | `internal/component/config` | "checks only the kernel capabilities it actually requires" | agrees | `bond-lacp-linux-peer` declares the bond kernel capability only |
| docs/architecture/testing/interop.md | Design decisions | `internal/component/config` | "End the historical 4.2 api-flow comparison" | agrees | Unrelated ExaBGP interop; untouched |
| docs/architecture/testing/interop.md | Design decisions | `internal/component/config` | "Repair the scoped VPN helper startup race" | agrees | Unrelated VPN interop; untouched |
| docs/architecture/plugin/feature-gates.md | Design decisions | `internal/component/config` | "`ze_exabgp` is a dependent gate of `ze_bgp`" | agrees | Unrelated ExaBGP gate; untouched |
| docs/architecture/pki/tls-listeners.md | Design decisions | `internal/component/config` | "looking glass may serve plain HTTP, because what it publishes is public" | agrees | Unrelated LG TLS; untouched |
| docs/architecture/pki/tls-listeners.md | Design decisions | `internal/component/config` | "shared `listenerTLSMaterial` precedence" | agrees | Unrelated TLS cert selection; untouched |
| docs/architecture/pki/tls-listeners.md | Design decisions | `internal/component/config` | "certificate that cannot be presented never stops ze from starting" | agrees | Unrelated TLS startup; untouched |
| docs/architecture/pki/tls-listeners.md | Design decisions | `internal/component/config` | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/`" | agrees | Unrelated LG API TLS; untouched |
| docs/architecture/route-selection.md | Design decisions | `internal/component/config` | "BGP RIB resolves next hops against directly connected networks" | agrees | Unrelated BGP next-hop resolution; untouched |
| docs/architecture/fleet-alarms.md | Design decisions | `internal/component/config` | "After the configured offline grace period from declaration" | agrees | Unrelated fleet alarm; untouched |
| docs/architecture/address-group-owner.md | Design decisions | `internal/component/config` | "Replace `firewall domain-group` with an address group" | agrees | Unrelated domain group; untouched |
| docs/architecture/address-group-owner.md | Design decisions | `internal/component/config` | "bounded change log for sourced address groups" | agrees | Unrelated address group log; untouched |
| docs/architecture/rib/unified-locrib.md | Design decisions | `internal/component/config` | "RIB code the reactor code are based on the same commit compile" | agrees | Unrelated RIB external plugin; untouched |
| docs/architecture/config/system-update.md | Design decisions | `internal/component/config` | "A Ze release is named YY.WW.DR" | agrees | Unrelated release naming; untouched |
| docs/architecture/config/system-update.md | Design decisions | `internal/component/config` | "R in YY.WW.DR is the build's number within its UTC day" | agrees | Unrelated build numbering; untouched |
| docs/architecture/resolve.md | Design decisions | `internal/component/config` | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | Unrelated DNS resolver; untouched |
| docs/architecture/appliance/self-update.md | Design decisions | `internal/component/config` | "automatic update is for Linux only. The appliance is immutable infrastructure." | agrees | Unrelated appliance updater; untouched |
| docs/architecture/fleet-interface.md | Design decisions | `internal/component/config` | "missing relay grant stays visible while the device is offline" | agrees | Unrelated fleet alarm; untouched |
| docs/architecture/fleet-interface.md | Design decisions | `internal/component/config` | "End the old occurrence. Show a new alarm only if fresh samples qualify." | agrees | Unrelated fleet alarm; untouched |
| docs/architecture/fleet-interface.md | Design decisions | `internal/component/config` | "When a critical alarm becomes visible again after its cause clears" | agrees | Unrelated fleet toast; untouched |
| docs/architecture/fleet-interface.md | Design decisions | `internal/component/config` | "Leave unstarted devices on their prior version" | agrees | Unrelated fleet rollout; untouched |
| docs/architecture/fleet-interface.md | Design decisions | `internal/component/config` | "Add the device Alarms tab" | agrees | Unrelated fleet web tab; untouched |
| docs/architecture/fleet-interface.md | Design decisions | `internal/component/config` | "Do not build the fleet interface in ze by default" | agrees | Unrelated fleet build tag; untouched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Config: `interface { bond <name> { ... } }` in `ze-iface-conf.yang` (plus `vpp { plugins { lacp <bool>; } }` in `ze-vpp-conf.yang` for Phase 6, and `cos` / `vrrp` augments).
- CLI / API / Web: `show interface`, `show interface <bond>`, `show interface | limit type bond`, `ze doctor`, Prometheus `/metrics`, and web `/show/iface/?type=bond`.

### YANG Surface (`interface bond <name>`)

| Node | Type / Values | Backend | Default | Notes |
|------|---------------|---------|---------|-------|
| `name` | string (list key) | kernel, vpp | - | `unique "mac/address"` on `list bond`; `ze:os "linux"; ze:backend "kernel vpp";` |
| `member` | `leaf-list` string, `ze:syntax "bracket"`, `ze:reference "configured-interface"` | kernel, vpp | - | Ethernet entries only; verified unique across all bonds and bridges; members carry no address, unit, MTU, MAC override, or DHCP |
| `mode` | enum: `802.3ad`, `active-backup`, `balance-xor`, `broadcast`, `balance-rr` | kernel, vpp | `802.3ad` | `lacp` container only accepted under `802.3ad`; `primary`/`primary-reselect` only under `active-backup`; `hash-policy` only under `802.3ad` or `balance-xor` |
| `hash-policy` | enum: `layer2`, `layer2+3`, `layer3+4`, `encap2+3`, `encap3+4`, `vlan+srcmac` | kernel (all 6); vpp (`layer2`, `layer2+3`, `layer3+4`) | `layer2+3` | VPP verifier refuses `encap2+3`, `encap3+4`, `vlan+srcmac` with CLI path and fix |
| `min-links` | uint16 (`0..65535`) | kernel (`ze:backend "kernel"`) | `0` | Verify refuses `min-links > len(member)` when members are present |
| `primary` | string, `ze:reference "configured-interface"` | kernel (`ze:backend "kernel"`) | - | Must be in this bond's `member` list; valid only for `active-backup` |
| `primary-reselect` | enum: `always`, `better`, `failure` | kernel (`ze:backend "kernel"`) | `always` | Valid only for `active-backup` |
| `fail-over-mac` | enum: `none`, `active`, `follow` | kernel (`ze:backend "kernel"`) | `none` | Kernel-only |
| `miimon` | uint32 (ms) | kernel (`ze:backend "kernel"`) | `100` | Link monitoring interval in ms |
| `up-delay` | uint32 (ms) | kernel (`ze:backend "kernel"`) | `0` | Must be multiple of `miimon` when `miimon > 0` |
| `down-delay` | uint32 (ms) | kernel (`ze:backend "kernel"`) | `0` | Must be multiple of `miimon` when `miimon > 0` |
| `lacp/rate` | enum: `slow`, `fast` | kernel, vpp | `slow` | `slow` = 30 s (90 s timeout), `fast` = 1 s (3 s timeout) |
| `lacp/mode` | enum: `active`, `passive` | kernel, vpp | `active` | Uses `IFLA_BOND_AD_LACP_ACTIVE`; a host kernel that rejects it with `EINVAL`/`EOPNOTSUPP` fails exact-or-reject |
| `lacp/system-priority` | uint16 (`1..65535`) | kernel (`ze:backend "kernel"`) | `65535` | Maps to `IFLA_BOND_AD_ACTOR_SYS_PRIO` |
| `lacp/select` | enum: `stable`, `bandwidth`, `count` | kernel (`ze:backend "kernel"`) | `stable` | Maps to `IFLA_BOND_AD_SELECT` |
| `uses interface-l2` | existing grouping | kernel, vpp | - | `mac/match` refused at verify on bond (virtual device has no permanent hardware MAC) |
| `uses interface-unit` | existing grouping | kernel, vpp | - | `qos-maps` on `bond/unit`; `cos` augments `bond` and `bond/unit`; `vrrp` augments `bond/unit/ipv4` and `bond/unit/ipv6` |

### Parameter Reload Behavior (Never Silent No-Op)

| Backend | Parameter group | Reload action |
|---------|----------------|---------------|
| kernel | `hash-policy`, `min-links`, `lacp/system-priority`, `primary`, `primary-reselect`, `miimon`, `up-delay`, `down-delay` | Live in-place `RTM_NEWLINK` changelink (`flags == 0`), zero member flap |
| kernel | `lacp/rate`, `lacp/mode`, `lacp/select` | Controlled bounce (`BOND_OPTFLAG_IFDOWN`): admin-down bond, changelink, admin-up bond; members stay enslaved |
| kernel | `mode`, `fail-over-mac` | Journaled member release (`BOND_OPTFLAG_NOSLAVES`): release members, admin-down bond, changelink, re-enslave members, admin-up bond |
| vpp (Phase 6) | `lacp/rate`, `lacp/mode` | Detach and re-add affected members with new `is_long_timeout` / `is_passive` flags |
| vpp (Phase 6) | `mode`, `hash-policy` | Journaled delete and recreate `BondEthernet`, re-enslave members, re-establish LCP pair and VLAN units |

### VPP Exact-or-Reject Matrix (Phase 6, post-release)

| Feature / Leaf | VPP Support | Enforcement |
|----------------|-------------|-------------|
| Modes `802.3ad`, `active-backup`, `balance-xor`, `broadcast`, `balance-rr` | Supported via `bond_create2` | `ze:backend "kernel vpp"` |
| `hash-policy`: `layer2`, `layer2+3`, `layer3+4` | Supported (`lb` enum) | VPP verifier accepts |
| `hash-policy`: `encap2+3`, `encap3+4`, `vlan+srcmac` | Unsupported | VPP verifier refuses with `opererr` naming CLI path and valid policies |
| `lacp/rate` (`slow`/`fast`), `lacp/mode` (`active`/`passive`) | Supported (`bond_add_member` `is_long_timeout`, `is_passive`) | Tree validator `iface-vpp-lacp-plugin` requires `vpp plugins lacp true` for `802.3ad` bonds; static bonds need no `lacp_plugin.so` |
| Explicit `mac/address`, VLAN units, LCP mirroring | Supported (`use_custom_mac`, `SetupLCPPair`, `lcp-auto-subint`) | `DeleteInterface` deletes LCP pair before `bond_delete`; physical bond members hold no LCP pairs while enslaved |
| `min-links` (>0), `primary`, `primary-reselect`, `fail-over-mac`, `miimon`, `up-delay`, `down-delay`, `lacp/system-priority`, `lacp/select` | Unsupported | `ze:backend "kernel"` refuses under `backend vpp` |

### Transformation Path
1. Schema & parse: YANG parses `interface bond <name>` through the new interface-kind registry (`register_kind_*.go`) instead of literal-key switches.
2. Verify: checks member uniqueness across all bonds and bridges, refuses member-local L3/unit/MTU/MAC-override/DHCP options using CLI spelling (e.g., `unit 10 vlan-id`), refuses `mac/match` on a bond, enforces mode-specific leaves, checks `min-links <= len(member)`, enforces `primary` membership, enforces `ze:backend` gates, and (Phase 6) runs `verifyLACPPluginTree` and VPP hash-policy checks.
3. Phase 1: creates/adopts bonds (and on VPP, sets up LCP pair for the bond) before bridges so bonds can serve as bridge members.
4. Phase 2a (two-step unified release-before-enslave): step 1 releases removed members from BOTH `previous.Bond` and `previous.Bridge` (preventing `EBUSY` on single-commit cross-aggregator moves); step 2 enslaves new bond members (bringing each member admin-down before `LinkSetMaster` on kernel so `dev_close` flushes existing `fe80::/64` and `bond_enslave` sets `IFF_NO_ADDRCONF`), then enslaves bridge members (allowing a bond as a bridge member).
5. Phase 2: sets MTU, MAC, VLAN units, QoS maps, offloads on the bond; skips enslaved members for MTU/MAC/admin-up (Phase 2c) and address reconcile (Phase 3) while keeping member MTU untouched when a member's ethernet stanza is deleted while still enslaved.
6. Show & observability: `show interface` populates optional `bond` object (`omitempty`) via raw rtnetlink (`IFLA_BOND_AD_INFO` and slave attrs in `counterSource.snapshot` / `show_linux.go`) or VPP dumps (`sw_bond_interface_dump`, `sw_member_interface_dump`, `sw_interface_lacp_dump`); updates Prometheus gauges `ze_interface_bond_members_active` and `ze_interface_bond_members_configured`.
7. Clean stop drain (Phase 6): on `backend vpp` with `vpp.external == false`, `interface` plugin `OnDrain` (`DrainBudget: 5s`) detaches active `802.3ad` members and waits ~200 ms within `input.Deadline` so slow-rate (90 s) peers stop forwarding promptly; `backend kernel` and `vpp.external == true` leave bonds intact for hitless restart.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| iface to kernel | `vishvananda/netlink` `Bond` + raw rtnetlink (`IFLA_BOND_AD_LACP_ACTIVE`, `IFLA_BOND_AD_INFO`, `IFLA_BOND_SLAVE_*`) + `LinkSetMaster`/`LinkSetNoMaster` | No |
| iface to VPP (Phase 6) | GoVPP `bond` (`bond_create2`, `bond_delete`, `bond_add_member`, `bond_detach_member`, `sw_bond_interface_dump`, `sw_member_interface_dump`) and `lacp` (`sw_interface_lacp_dump`) | No |
| iface to config/ra/web | Package-level interface-kind registry (`ListNames()`, `SupportedTypes()`, `KnownInterfaceTypes()`) | No |
| iface to `spec-vpp-interface-in-use` (Phase 6) | `vpp.RegisterInterfaceRoleProvider` for enslaved VPP bond members | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/component/`, `scripts/`, `test/`, and `website/` for `permanent-mac-address`, `master-index`, `vlan-id`, `interface:created`, `interface/created`, `SupportedTypes`, `KnownInterfaceTypes`, `infoToZeType`, `CanonicalInterfaceType`, `BridgeDelPort`, and `show interface`. Positive controls matched `internal/component/iface/iface.go` (`TopicCreated`, `PermanentMAC`, `MasterIndex`), `internal/component/iface/discover.go` (`SupportedTypes`), `internal/component/iface/cmd/register_value_kinds.go` (`KnownInterfaceTypes`), `internal/component/web/page_interfaces.go` (`SupportedTypes`), `internal/component/mtu/cmd/run.go` (`CanonicalInterfaceType`), and `test/plugin/interface-type-show.ci`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `show interface` JSON | writer | `internal/plugins/iface/netlink/show_linux.go`, `internal/plugins/iface/vpp/query.go` (Phase 6), `internal/component/iface/show_interface.go` (`ShowInterfaceQuery`) | `InterfaceInfo` carries `"type"`, `"permanent-mac-address"`, `"master-index"` | Preserve all existing fields; add optional `"bond"` object (`omitempty`, lowercase kebab-case keys, optional `*uint64` LACPDU counters omitted when backend exposes none) and `"type": "bond"` |
| `show interface` JSON | reader | `internal/component/iface/cmd/show_interface.go`, `internal/component/iface/cmd/register_value_kinds.go`, `internal/component/web/page_interfaces.go`, `internal/component/mtu/cmd/run.go`, `test/plugin/show-interface-default-name.ci`, `test/plugin/interface-type-show.ci`, external API/MCP/REST/gRPC clients | Readers inspect `CanonicalInterfaceType`, `KnownInterfaceTypes`, and JSON keys | Preserve existing behavior; `KnownInterfaceTypes()` adds `"bond"` automatically; readers ignore unknown optional `"bond"` key |
| `interface/{created,up,down}` EventBus JSON | writer | `internal/plugins/iface/netlink/monitor_linux.go`, `internal/plugins/iface/vpp/monitor.go` (Phase 6) | Emits `TopicCreated` (`"interface/created"`) and link up/down payloads | Preserve envelope; bond links emit `"type": "bond"` |
| `interface/{created,up,down}` EventBus JSON | reader | `internal/component/iface/resolve.go`, `internal/component/iface/link_queue.go`, `internal/component/iface/device_owner.go`, `internal/component/ike/engine/dynamic_wan.go`, `test/plugin/vpp-loopback-reload-create.ci`, external bus plugins | Subscribers react to `TopicCreated` (`interface/created`) and link state changes | Preserve; subscribers keyed on device name/index handle bond events identically to bridge/ethernet |

### Integration Points
- `internal/component/iface/config_apply.go` — Phase 1 creates bonds before bridges; Phase 2a runs unified two-step release-before-enslave for bonds and bridges; Phase 2c and Phase 3 skip enslaved bond members.
- `internal/component/iface/config_bridge_members.go` — refactored into shared aggregator member reconciliation covering both bond and bridge members.
- `internal/plugins/iface/netlink/counter_linux.go` — parses `IFLA_BOND_AD_INFO` and extra `IFLA_BOND_SLAVE_*` attributes from raw `RTM_NEWLINK` dumps alongside `bridgeSTPFromAttrs`.
- `internal/component/vpp/startupconf.go` — emits `plugin lacp_plugin.so { enable }` when `s.Plugins.LACP` is true.
- `internal/plugins/iface/vpp/verify_lacp.go` — registers `config.RegisterTreeValidator("iface-vpp-lacp-plugin", ...)` matching `verify_wireguard.go`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Config flows YANG → kind registry → verifier → Phase 1/2a/2/2c/3 → `Backend` interface → netlink or VPP plugin |
| No unintended coupling (components stay isolated) | Yes | `cos` and `vrrp` augments live in their own YANG modules; VPP `lacp_plugin.so` config lives in `ze-vpp-conf.yang`; `config/graph.go` and `ra/doctor.go` read from the registry |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `interfaceTargets`, `devicesWithMAC`/`aggregatingDevices`, `counterSource.snapshot` raw rtnetlink decoding, `kernelcap.InThrowawayNetworkNamespace`, `wireguard_plugin.so` validator/doctor pattern, and `ShowInterfaceQuery` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Raw rtnetlink decoding parses `message.Data` slice in place; `InterfaceInfo.Bond` is an optional pointer (`nil` for non-bond links) |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them | Yes | New `bond` kind registers via `register_kind_bond.go` `init()`, doctor codes register via `doctorDiagnosticCodes` / `register_doctor_codes.go`, kernelcap probe registers via `register_kernelcap_linux.go`, VPP role registers via `vpp.RegisterInterfaceRoleProvider` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name | Yes | Searched `parseIfaceConfigWithOptions`, `allIfaceEntries`, `desiredState`, `refuseDuplicateInterfaceNames`, `validateVPPQoSMaps`, `anyRFSEnabled`, `zeManageable`, `recreateManagedInterface`, `SupportedTypes`, `infoToZeType`, `ifaceType`, `internal/component/config/graph.go` (`ifaceListKinds`), `internal/plugins/iface/ra/doctor.go` (`interfaceKinds`), `internal/component/iface/interface_reference.go`, `internal/component/iface/cmd/register_value_kinds.go`, and `internal/component/web/page_interfaces.go`: all derive from the new interface-kind registry (`workbench_sections.go` is a curated top-level navigation menu rather than a full kind enumeration; it already omits `dummy`, `veth`, `wireguard`, `xfrm`, `pppoe-client`, and `loopback` while adding `vlan` and `traffic`) |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Using vendored `vishvananda/netlink` bond link type needs no further approval | Owner standing rule for `vishvananda/netlink` | - | Owner rule and commits `9a0f99601e`, `0fa5e42b5a` | confirmed |
| A-2 | VPP v26.06 `bond.api` and `lacp.api` (`lacp_plugin.so`) support `802.3ad`, `active-backup`, `balance-xor`, `broadcast`, `balance-rr`, `layer2`/`layer2+3`/`layer3+4`, `lacp_rate`, and `lacp_mode` | `docs/research/vpp-deployment-reference.md` `## Facts` | VPP refuses unsupported leaves or the whole kind via `ze:backend` / verifier | Commit `d5d2eb17a2` (matching CRCs: `bond.api` `0xa03f5330`, `lacp.api` `0xe1609dab`) and `TestVPPBondLACPDeployment` PASS (3.73s) on `ze-vpp-deployment:latest` | confirmed |
| A-3 | Linux `bond_enslave` still copies the first slave's MAC onto a bond in `NET_ADDR_RANDOM` (`NET_ADDR_STOLEN`), preserves it on subsequent appends, and preserves explicit MAC (`NET_ADDR_SET`) | `docs/architecture/iface/management.md` `## Facts` (`bond_main.c`) | Bond MAC logic and selector exclusion tests differ | `TestBondMACAndLinkLocalIntegration` and `test/plugin/iface-bond-member-mtu-mac.ci` PASS in QEMU on `7.3.0-ze` (`CONFIG_BONDING=y`, commits `0fa5e42b5a`, `d6dafbca96`) | confirmed |
| A-4 | Linux 7.3 UAPI defines `IFLA_BOND_AD_LACP_ACTIVE` (`0`=passive, `1`=active) over rtnetlink; a host kernel that does not support it returns `EINVAL`/`EOPNOTSUPP` | `docs/architecture/iface/management.md` `## Facts` | Exact-or-reject refuses `lacp mode passive` on host kernels that reject `IFLA_BOND_AD_LACP_ACTIVE` | `TestBondLACPPeerAndMinLinksIntegration`, `TestBondStaticModesAndReloadFlagsIntegration`, and `TestBondLACPPassiveAndSlowRatePeerIntegration` PASS in QEMU on `7.3.0-ze` (`CONFIG_BONDING=y`, commits `0fa5e42b5a`, `9298ff35ec`) | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Enslaving the management NIC drops the SSH session | SSH lost on commit | Confirmed commit + doctor warning when a member carries the management address |
| R-2 | Member's own settings fight the bond (MTU, MAC, L3 address) | Jumbo frames drop silently or duplicate IPv6 link-local appears | AC-4, AC-5, AC-6, AC-21 |
| R-3 | Crossed-strand or silent/mismatched partner leaves member carrier-up without LACP sync | Traffic blackholes on 1-link bond | AC-14 tests `min-links` with carrier-up non-collecting member |
| R-4 | Single-commit member move across aggregators fails with `EBUSY` | Commit fails moving port from `bond0` to `bond1` or bridge to bond | AC-15 two-step Phase 2a releases all removed members before any enslave |
| R-5 | Live parameter reload silently ignores `BOND_OPTFLAG_IFDOWN` or `BOND_OPTFLAG_NOSLAVES` option changes | Config shows new `lacp/rate` or `mode` while kernel stays on old value | AC-16 explicit live / bounce / journaled-recreate matrix |
| R-6 | Clean daemon stop on managed VPP leaves slow-rate (90 s) partner blackholing | Peer keeps forwarding into dead VPP for up to 90 s | AC-22 `OnDrain` detaches `802.3ad` members and waits ~200 ms within `DrainBudget: 5s` |
| R-7 | Runtime kernel lacks `CONFIG_BONDING` | `RTM_NEWLINK` kind `bond` returns `EOPNOTSUPP` | Phase 3 adds `CONFIG_BONDING=y` to `runtime.config` + `runtime.require` and registers `kernelcap` probe (`doctor-bond-unavailable` / `doctor-bond-unknown`) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Aggregated uplink traffic drops, wrong MAC/MTU drops frames silently, cross-aggregator commit fails with `EBUSY`, or bridge member removal changes existing bridge behavior |
| How is it reverted? | Remove the `bond` entry from config (members released and permanent MAC/MTU restored) or revert the commit(s) |
| Who else touches this path? | Bridge membership (`config_bridge_members.go`), `mac/match` selectors (`config_apply.go`), DHCP client, VRRP (macvlan parent), CoS (`ze-cos-conf.yang`), `config/graph.go`, `ra/doctor.go`, `spec-iface-restore-permanent-mac.md`, `spec-vpp-interface-in-use.md` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Config with `interface bond bond0` (mode `802.3ad`, two ethernet members) | → | Interface-kind registry → verifier → Phase 1 bond create → Phase 2a member enslave → netlink `Bond` | `test/plugin/iface-bond-lacp-apply.ci` |
| Config with `interface bond bond0` on `backend vpp` with `vpp plugins lacp true` (Phase 6) | → | `verifyLACPPluginTree` → `startupconf.go` `lacp_plugin.so` → VPP `bond_create2` / `bond_add_member` / LCP | `TestVPPBondLACPDeployment` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `bond0`, mode `802.3ad`, `lacp rate fast`, members `eth1 eth2`, far end a Linux kernel `802.3ad` bond | Both members reach LACP collecting and distributing; traffic passes; `show interface bond0` reports actor/partner system IDs, keys, state flags, and aggregator ID per member | None; optional LACPDU packet counters are omitted on kernel because Linux netlink exposes none |
| AC-2 | Each static mode (`active-backup` with `primary`/`primary-reselect`, `balance-xor` with `hash-policy`, `broadcast`, `balance-rr`) | Kernel bond reports the exact configured mode and options via netlink readback | None |
| AC-3 | `min-links 2`, one member link carrier-down | `bond0` reports carrier down; carrier returns when the second member link comes back up | None |
| AC-4 | An address, unit, MTU, MAC override, or DHCP configured on an enslaved bond member | Verify refuses, naming the member and offending option in CLI spelling (e.g., `unit 10 vlan-id`), never an internal field name | None |
| AC-5 | Bond MTU 9000; member's ethernet config deleted while member stays in the bond | Member keeps MTU 9000 while enslaved; returns to its own or default MTU only after release | None |
| AC-6 | Third member appended to a running bond | Bond MAC stays identical to its pre-append MAC | None |
| AC-7 | `bond0` explicit `mac address` configured | Bond carries the configured MAC and enslaved members transmit with it | None |
| AC-8 | Member bound by `mac match` | Member stays bound by permanent MAC after enslave; bond never answers that selector; `ze doctor` does not report member missing or ambiguous | None |
| AC-9 | Member removed from a bond | Member is released via `LinkSetNoMaster`, its MTU and permanent MAC are restored (via `spec-iface-restore-permanent-mac.md`), and remaining members stay collecting | None |
| AC-10 | One ethernet entry listed in two aggregators (two bonds, or a bond and a bridge) | Verify refuses, naming both aggregators | None |
| AC-11 | Bond removed entirely | Bond deleted, every member released and restored | None |
| AC-12 | `backend vpp` with VPP-unsupported leaf (`min-links`, `primary`, `fail-over-mac`, `miimon`, `lacp system-priority`, `lacp select`, or `encap2+3`/`encap3+4`/`vlan+srcmac`) or `802.3ad` without `vpp plugins lacp true` | Commit, reload, and `ze config validate` refuse naming the CLI/YANG path, backend/plugin cause, and exact fix; supported VPP subset applies cleanly (Phase 6) | None |
| AC-13 | Daemon restart with unchanged bond config on `backend kernel` or `backend vpp` with `vpp.external == true` | Existing bond is adopted with zero member flap and collecting state preserved | None |
| AC-14 | `min-links 2`, member 1 collecting/distributing, member 2 carrier-up with silent or mismatched partner (crossed-strand / partner-refused LACP) | `bond0` stays carrier-down so traffic is not blackholed; carrier rises once partner negotiates collecting/distributing | None |
| AC-15 | Single commit moves a member from `bond0` to `bond1`, or from `bridge br0` to `bond0` (or vice versa) | Commit succeeds with zero `EBUSY` because Phase 2a releases all removed bond and bridge members before enslaving any new member | None |
| AC-16 | Existing bond parameter modified: (a) live field (`hash-policy`, `min-links`, `lacp/system-priority`, `primary`, `primary-reselect`, `miimon`, `up-delay`, `down-delay`), (b) `IFDOWN` field (`lacp/rate`, `lacp/mode`, `lacp/select`), (c) `NOSLAVES` field (`mode`, `fail-over-mac`) | (a) updates in place with zero member flap; (b) admin-downs bond, updates, admin-ups keeping members; (c) journaled release, update, re-enslave, admin-up; VPP performs detach/re-add or journaled recreate; readback confirms new value | None |
| AC-17 | VLAN unit configured on a bond (`bond0.100`, plus `qos-maps` and `cos`) | VLAN unit carries `bond0`'s MTU, passes tagged traffic, and reports QoS/CoS bindings | None |
| AC-18 | Bond configured as a member of a bridge (`br0`) | Phase 1 creates bond before bridge; Phase 2a enslaves `bond0` to `br0`; L2 forwarding passes across `br0` | None |
| AC-19 | VRRP group configured on `bond0` or `bond0.100` | VRRP macvlan attaches to `bond0`/`bond0.100`, elects master, and advertises VIP | None |
| AC-20 | DHCPv4/DHCPv6 client configured on `bond0` | Client acquires and installs lease on `bond0`; enslaved members hold no DHCP client | None |
| AC-21 | Physical member brought up with existing IPv6 link-local `fe80::/64`, then enslaved to `bond0` | `ifacenetlink.BondAddMember` brings member admin-down before `LinkSetMaster`, flushing `fe80::/64` and leaving `IFF_NO_ADDRCONF` active; Phase 2c and Phase 3 skip the member, so it holds zero IPv6 link-local while enslaved | None |
| AC-22 | Clean daemon stop on `backend vpp` with `vpp.external == false` and active `802.3ad` bonds (Phase 6) | `OnDrain` detaches bond members and waits ~200 ms within `DrainBudget: 5s` so slow-rate (90 s) partner drops the member immediately | None; on `backend kernel` and `vpp.external == true`, bonds stay intact per AC-13 |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Builds an 802.3ad LACP uplink and inspects member state | config → kind registry → verify → Phase 1/2a → netlink Bond → `show interface bond0` | `test/plugin/iface-bond-lacp-apply.ci` |
| 2 | Configures an address, unit, or MTU on a bond member by mistake | config → verify refusal in CLI spelling | `test/plugin/iface-bond-member-refused.ci` |
| 3 | Changes `min-links` and has one partner refuse LACP while staying carrier-up | config → kernel `bond_3ad_set_carrier` → `bond0` down | `test/plugin/iface-bond-min-links-partner-refused.ci` |
| 4 | Moves a port from `bond0` to `bond1` (or `br0` to `bond0`) in one commit | config → Phase 2a two-step release-before-enslave | `test/plugin/iface-bond-member-move.ci` |
| 5 | Composes VLANs, bridge membership, VRRP, and DHCP on a bond | config → Phase 1/2a/2/3 + `cos`/`vrrp`/`dhcp` | `test/plugin/iface-bond-composition.ci` |
| 6 | Runs `802.3ad` bond on `backend vpp` (Phase 6) | config → `verifyLACPPluginTree` → `startupconf.go` → GoVPP `bond`/`lacp` → LCP → `OnDrain` | `TestVPPBondLACPDeployment` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestBondMemberOptionsRefused` | AC-4, AC-10 (CLI-spelled member option refusals, cross-aggregator duplicates) | |
| `TestBondModeAndLeafValidation` | Mode-specific leaves, `mac/match` refusal on bond, `primary` membership, `up-delay`/`down-delay` multiple of `miimon`, `min-links` bounds | |
| `TestBondKindRegistryDerivation` | `SupportedTypes()`, `KnownInterfaceTypes()`, `config/graph.go`, `ra/doctor.go`, and `parseIfaceConfigWithOptions` derive `bond` from registry | |
| `TestBondPhase2aReleaseBeforeEnslave` | AC-15 (bond→bond, bridge→bond, bond→bridge in one commit; zero `EBUSY`) | |
| `TestBondReloadActionSelection` | AC-16 (live vs `IFDOWN` vs `NOSLAVES` vs VPP detach/recreate) | |
| `TestBondAddMemberFlushesLinkLocal` | AC-21 (admin-down before `LinkSetMaster`; Phase 2c/3 skip enslaved member) | |
| `TestBondRawRtnetlinkDecode` | `IFLA_BOND_AD_LACP_ACTIVE`, `IFLA_BOND_AD_INFO`, extra `IFLA_BOND_SLAVE_*` decode and omitted LACPDU counters | |
| `TestBondSelectorExclusion` | AC-8 (`devicesWithMAC`, `aggregatingDevices`, doctor `hasLowerDevice` ignore bond wearing member MAC) | |
| `TestVPPBondExactOrReject` | AC-12 (Phase 6: VPP `hash-policy` refusals, `verifyLACPPluginTree`, `startupconf.go` `lacp_plugin.so`) | |
| `TestVPPBondOnDrain` | AC-22 (Phase 6: detach on managed VPP stop only; untouched on kernel or `vpp.external == true`) | |
| `TestBondKernelCapProbeAndDoctor` | `doctor-bond-unavailable`, `doctor-bond-unknown`, `doctor-iface-bond-degraded`, `doctor-vpp-lacp` | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `min-links` | `0..len(member)` | `len(member)` | N/A (`uint16`) | `len(member) + 1` |
| `lacp/system-priority` | `1..65535` | `1`, `65535` | `0` | `65536` |
| `miimon` | `0..uint32` | `0` | N/A | N/A |
| `up-delay` / `down-delay` | multiples of `miimon` when `miimon > 0` | `2 * miimon` | N/A | `miimon + 1` (non-multiple) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `iface-bond-lacp-apply` | `test/plugin/` | AC-1, AC-2, AC-3 (`option=needs-linux`) | |
| `iface-bond-member-refused` | `test/plugin/` | AC-4, AC-10 | |
| `iface-bond-member-mtu-mac` | `test/plugin/` | AC-5, AC-6, AC-7, AC-8, AC-9, AC-11, AC-13, AC-21 (`option=needs-linux`) | |
| `iface-bond-min-links-partner-refused` | `test/plugin/` | AC-14 (crossed-strand / silent partner, `option=needs-linux`) | |
| `iface-bond-member-move` | `test/plugin/` | AC-15 (single-commit bond↔bond and bridge↔bond, `option=needs-linux`) | |
| `iface-bond-reload` | `test/plugin/` | AC-16 (live, `IFDOWN`, `NOSLAVES`, `option=needs-linux`) | |
| `iface-bond-composition` | `test/plugin/` | AC-17, AC-18, AC-19, AC-20 (VLAN+QoS+CoS, bond-in-bridge, VRRP, DHCP, `option=needs-linux`) | |

### Interop & VPP Deployment Tests
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bond-lacp-linux-peer` | `test/interop/scenarios/` | Linux kernel `802.3ad` bond in peer netns | LACP negotiation, fast/slow rate, passive/active, failover, and `min-links` | |
| `TestVPPBondLACPDeployment` | `internal/plugins/iface/vpp/` (Phase 6) | Real VPP v26.06 with `lacp_plugin.so` | AC-12, AC-22, LCP mirroring, `spec-vpp-interface-in-use.md` roles, binapi CRCs | |

## Subsystems changed
- `internal/component/iface` - YANG `list bond`, interface-kind registry (`register_kind_*.go`), verifier rules, two-step Phase 2a release-before-enslave, reload matrix, `show interface` optional `bond` payload, doctor checks/codes, Prometheus gauges, Phase 6 `OnDrain` hook
- `internal/component/iface/cmd` - derive `interface-type` value kind and help from registry (no literal bond list)
- `internal/plugins/iface/netlink` - kernel bond CRUD, raw rtnetlink for `IFLA_BOND_AD_LACP_ACTIVE` / `IFLA_BOND_AD_INFO` / extra slave attrs, admin-down before `LinkSetMaster`, `kernelcap` bond probe
- `internal/plugins/iface/vpp` - Phase 6 VPP bond + LACP backend, `verifyLACPPluginTree`, `vpp-lacp-plugin` doctor check, LCP pairing, `spec-vpp-interface-in-use.md` role registration
- `internal/plugins/iface/ra` - derive `interfaceKinds` in `doctor.go` from the interface-kind registry
- `internal/component/vpp` - Phase 6 `vpp { plugins { lacp <bool>; } }` YANG leaf, `PluginSettings.LACP`, and `startupconf.go` `lacp_plugin.so`
- `internal/component/config` - derive `ifaceListKinds` in `graph.go` from the interface-kind registry
- `internal/plugins/cos/yang` - augment `bond` and `bond/unit`
- `internal/plugins/vrrp/yang` - augment `bond/unit/ipv4` and `bond/unit/ipv6`
- `internal/component/web` - add `bond` sub-page link in `workbench_sections.go` (matching `ethernet`, `bridge`, `tunnel`)
- `deploy/kernel/runtime` - add `CONFIG_BONDING=y` to `runtime.config` and require `CONFIG_BONDING` in `runtime.require`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/iface/yang/ze-iface-conf.yang` (`list bond`), `internal/component/vpp/yang/ze-vpp-conf.yang` (`plugins/lacp`, Phase 6), `internal/plugins/cos/yang/ze-cos-conf.yang`, `internal/plugins/vrrp/yang/ze-vrrp-conf.yang` |
| YANG validation constraints | Yes | `enumeration`, `range`, `unique "mac/address"`, `ze:reference "configured-interface"`, `ze:syntax "bracket"`, `ze:backend` gates |
| YANG custom validators | Yes | Verifier rules for member options, cross-aggregator uniqueness, `primary` membership, `up-delay`/`down-delay` multiples, `min-links <= len(member)`, `mac/match` refusal, VPP `hash-policy`, and `verifyLACPPluginTree` |
| CLI commands/flags | No | Uses existing `show interface`, `show interface <name>`, `show interface | limit type bond`, and declarative config editing |
| CLI grammar (keyword before value) | N-A | No new CLI command added |
| Editor autocomplete | Yes | Automatic from YANG enums/`ze:reference`; `interface-type` value kind uses `KnownInterfaceTypes()` |
| Functional test for new RPC/API | Yes | `test/plugin/iface-bond-*.ci` cover `show interface` JSON and config/verify flows |
| Pipe completeness | Yes | `show interface` routes all bond output through existing `ShowInterfaceQuery` and pipes |
| Env var registration | N-A | No new environment variables |
| Doctor check for runtime dependencies | Yes | `kernelcap` probe for kernel `bond` (`internal/plugins/iface/netlink/register_kernelcap_linux.go`); `vpp-lacp-plugin` check (`internal/plugins/iface/vpp/doctor.go`, Phase 6) |
| Doctor code per problem class | Yes | `doctor-bond-unavailable`, `doctor-bond-unknown` (kernelcap), `doctor-iface-bond-degraded` (bond operstate/min-links/collecting mismatch), `doctor-vpp-lacp` (Phase 6 missing `lacp_plugin.so`) |
| Prometheus counters/metrics | Yes | `ze_interface_bond_members_active` and `ze_interface_bond_members_configured` gauges labeled by interface `name` and `mode` |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not a BGP family |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/interfaces.md` (add bond/LACP capability and evidence) |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/config-reference.md` |
| 3 | CLI command added/changed? | No | Existing `show interface` command unchanged; only optional `bond` payload field added |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` (document optional `bond` fields in `show interface` JSON) |
| 5 | Plugin added/changed? | Yes | `docs/guide/vpp.md` (Phase 6 `vpp plugins lacp true` and bond support matrix) |
| 6 | Has a user guide page? | Yes | `docs/guide/configuration.md` and `docs/guide/migrating-from-vyos.md` (map VyOS `interfaces bonding` to `interface bond`) |
| 7 | Wire format changed? | No | No BGP or protocol wire format changes (LACP runs in Linux kernel / VPP) |
| 8 | Plugin SDK/protocol changed? | No | Uses existing `OnDrain` / `DrainBudget` SDK hook unchanged |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No RFC summary under `standards/rfc/short/` for IEEE 802.1AX |
| 10 | Test infrastructure changed? | No | Uses existing `.ci`, QEMU, and interop harnesses |
| 11 | Affects daemon comparison? | Yes | `docs/comparison.md` (link aggregation / LACP row) |
| 12 | Internal architecture changed? | Yes | `docs/features/interfaces.md` (declared by `backend.go`, `config.go`, `config_apply.go`, `bridge_linux.go`), `docs/architecture/iface/management.md` (update `## Facts` row to `verified` after Phase 3 QEMU), `docs/research/vpp-deployment-reference.md` (update `## Facts` row after Phase 6) |
| 13 | Route metadata keys added/changed? | No | No route metadata keys |
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md` (`ze_interface_bond_members_active`, `ze_interface_bond_members_configured`) |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | Uses existing `interface` plugin and `interface/{created,up,down}` topics |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived via `./le spec citation anchors`: declared design doc `docs/features/interfaces.md` will be updated; advisory anchors (`docs/architecture/appliance/kernel-profiles.md`, `docs/architecture/config/apply-ordering.md`, `docs/architecture/config/yang-config-design.md`, `docs/architecture/iface/management.md`, `docs/architecture/iface/offload.md`, `docs/architecture/iface/vlan-qos-map.md`, `docs/architecture/plugin/plugin-system.md`, `docs/architecture/traffic/cos-plugin.md`, `docs/comparison.md`, `docs/config-reference.md`, `docs/guide/appliance.md`, `docs/guide/configuration.md`, `docs/guide/migrating-from-vyos.md`, `docs/guide/netlab.md`, `docs/guide/pppoe.md`, `docs/guide/traffic-usage.md`, `docs/guide/vpp.md`, `docs/guide/vrrp.md`, `docs/research/ripe-best-common-practices.md`, `features/interfaces.md`, `features/ipv6-router-advertisements.md`) reviewed at implementation — unaffected ones stay unchanged because bond extends `list bridge` without altering existing bridge/offload/PPPoE/netlab/appliance behavior |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Verify `docs/guide/configuration.md` and `docs/guide/migrating-from-vyos.md` bond examples against final YANG |

## Design presentation

### What changes

Operators can configure redundant, aggregated uplinks under `interface bond <name>` using IEEE 802.3ad LACP (active or passive, fast or slow) or static modes (`active-backup`, `balance-xor`, `broadcast`, `balance-rr`). Addresses, VLANs, QoS maps, CoS profiles, VRRP groups, and DHCP live on the bond while enslaved members stay free of conflicting settings and IPv6 link-local addresses. Moving a member between bonds or bridges in one commit works without `EBUSY`, live parameter edits apply cleanly (never silently ignored), `show interface` reports per-member LACP state, and `ze doctor` flags missing kernel bonding, degraded bonds, or missing VPP `lacp_plugin.so`. On Linux, Ze enables `CONFIG_BONDING=y` in its runtime kernel and uses raw rtnetlink rather than scraping `/proc`. Full VPP support (`BondEthernet`, `lacp_plugin.so`, LCP mirroring, role exclusion, and graceful LACP withdrawal on managed VPP stop) is phased post-release inside Phase 6 of this spec.

### Before and after

1. **Configuring an 802.3ad LACP uplink**
   - Before: Ze has no bond/LAG configuration; operators must use a single ethernet port or manage bonds outside Ze.
   - After: `interface { bond bond0 { mode 802.3ad; hash-policy layer3+4; min-links 2; lacp { rate fast; mode active; } member [ eth1 eth2 ]; unit 0 { ipv4 { address [ 192.0.2.1/30 ]; } } } }`
2. **Inspecting bond and LACP state**
   - Before: `show interface bond0` has no bond metadata or member LACP state.
   - After: `show interface bond0` returns a `bond` object containing `mode`, `hash-policy`, `min-links`, `lacp-rate`, `lacp-mode`, `aggregator-id`, and a `members` list with per-member `name`, `state`, `actor-system-id`, `partner-system-id`, `actor-key`, `partner-key`, `actor-state`, `partner-state`, and optional `lacpdu-rx`/`lacpdu-tx` (omitted on kernel).
3. **Mistakenly configuring a setting on a bond member**
   - Before: No aggregator member check existed for bonds.
   - After: Verify refuses with CLI spelling, e.g. `interface ethernet eth1 unit 10 vlan-id is not permitted while eth1 is a member of bond bond0; move the unit onto bond0`.
4. **Moving a port between aggregators in one commit**
   - Before: Bridge member code only called `BridgeDelPort` on rollback undo, so cross-aggregator moves risked `EBUSY`.
   - After: Removing `eth2` from `bond0` (or `br0`) and adding it to `bond1` in one commit releases `eth2` first, then enslaves it to `bond1` cleanly.
5. **Running a bond on `backend vpp` (Phase 6)**
   - Before: `interface bond` does not exist on VPP and `vendor/go.fd.io/govpp/binapi/` lacks `bond`/`lacp`.
   - After: Enabling `vpp { plugins { lacp true; } }` enables `lacp_plugin.so`, creates `BondEthernet` + LCP mirror, refuses unsupported leaves (`min-links`, `primary`, `encap2+3`, etc.) at verify, and gracefully detaches `802.3ad` members on clean managed VPP stop.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Separate child spec `spec-iface-bond-lacp-vpp.md` for VPP | Kept inside this post-release spec as Phase 6 so one design covers both planes and shares the exact-or-reject matrix (still offered as choice C-2 below) |
| Patch `vendor/github.com/vishvananda/netlink` for `IFLA_BOND_AD_LACP_ACTIVE` and `IFLA_BOND_AD_INFO` | Raw rtnetlink matches existing `bridgeSTPFromAttrs` in `counter_linux.go` with zero vendor fork maintenance |
| Scrape `/proc/net/bonding/<name>` for LACP state and counters | Violates Ze's pure-netlink rule; `/proc` text formats are fragile and optional LACPDU counters are better omitted than scraped |
| Keep literal-key switches in `parseIfaceConfigWithOptions`, `config/graph.go`, `ra/doctor.go` | Fails Architectural Verification ("Registration over hardcoding, inbound") |
| Drop/refuse all `interface bond` on `backend vpp` permanently | VPP v26.06 has native `bond.api` and `lacp.api`; phasing VPP support into Phase 6 avoids blocking Linux work while planning the full feature |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Interface list keyword for link aggregation | (a) `interface bond <name>` (matches Linux and matches concise `bridge`/`tunnel` naming) (recommended); (b) `interface bonding <name>` (matches VyOS literally) | Approved (a): `interface bond <name>` (2026-12-21, Thomas: "I agree with the 3 recommendations") |
| C-2 | Placement of VPP bond/LACP support | (a) Keep as Phase 6 inside this post-release spec (recommended); (b) Split Phase 6 into a separate child spec `spec-iface-bond-lacp-vpp` | Approved (a): keep VPP as Phase 6 inside this post-release spec (2026-12-21, Thomas: "I agree with the 3 recommendations") |
| C-3 | Live reload for `mode` / `fail-over-mac` (`BOND_OPTFLAG_NOSLAVES`) and VPP `mode` / `hash-policy` | (a) Perform controlled journaled member release + recreate (recommended — never a silent no-op); (b) Refuse in-place changes to `mode`/`fail-over-mac` and require delete + re-add | Approved (a): controlled journaled member release + recreate (2026-12-21, Thomas: "I agree with the 3 recommendations") |
| F-1 | Fact in `docs/architecture/iface/management.md` on Linux bonding `bond_enslave`, `bond_3ad_set_carrier`, and `bond_options.c` flags | Settled by Phase 3 QEMU integration tests on the rebuilt Ze runtime kernel carrying `CONFIG_BONDING=y` | Verified in Phase 3 (`0fa5e42b5a`, 2026-12-21) |
| F-2 | Fact in `docs/research/vpp-deployment-reference.md` on VPP v26.06 `bond.api` and `lacp.api` | Settled by Phase 6 binapi generation (`d5d2eb17a2`) and `TestVPPBondLACPDeployment` | Verified in Phase 6 (`2cbb0d6058`, 2026-12-21) |

## Implementation Steps

1. **Phase 1: Wiring & interface-kind registry (MANDATORY FIRST)** -- add `list bond` to `ze-iface-conf.yang`, add `cos`/`vrrp` augments, introduce `register_kind_*.go` registry in `internal/component/iface`, migrate `parseIfaceConfigWithOptions`, `SupportedTypes`, `infoToZeType`, `config/graph.go`, `ra/doctor.go`, and add `bond` link in `workbench_sections.go`. Write failing wiring test.
   - Tests: `TestBondKindRegistryDerivation`, `test/plugin/iface-bond-lacp-apply.ci` (fails stub)
   - Verify: `bond` parses and reaches stub backend; registry tests pass; wiring test fails because bond create is stubbed
2. **Phase 2: Verify rules** -- enforce member uniqueness across bonds/bridges, member-option refusals in CLI spelling, mode-specific leaves, `mac/match` refusal on bond, `primary` membership, `min-links` bounds, `up-delay`/`down-delay` multiples, and `ze:backend` gates.
   - Tests: `TestBondMemberOptionsRefused`, `TestBondModeAndLeafValidation`, `test/plugin/iface-bond-member-refused.ci`
   - Verify: invalid configs refused with exact CLI path and fix
3. **Phase 3: Kernel runtime config, backend & Phase 2a two-step apply** -- add `CONFIG_BONDING=y` to `deploy/kernel/runtime/runtime.config` and `runtime.require`; register `bond` probe in `kernelcap_linux.go`; implement `ifacenetlink` bond CRUD, raw rtnetlink (`IFLA_BOND_AD_LACP_ACTIVE`, `IFLA_BOND_AD_INFO`, extra slave attrs), admin-down before `LinkSetMaster`, Phase 1 bond-before-bridge ordering, Phase 2a unified release-before-enslave, and reload action matrix (live / `IFDOWN` / `NOSLAVES`); skip enslaved members in Phase 2c/3.
   - Tests: `TestBondPhase2aReleaseBeforeEnslave`, `TestBondReloadActionSelection`, `TestBondAddMemberFlushesLinkLocal`, `TestBondRawRtnetlinkDecode`, `TestBondSelectorExclusion`, `iface-bond-lacp-apply`, `iface-bond-member-mtu-mac`, `iface-bond-min-links-partner-refused`, `iface-bond-member-move`, `iface-bond-reload`, `iface-bond-composition`, interop `bond-lacp-linux-peer`
   - Verify: Linux kernel `## Facts` row updated to `verified`; A-3 and A-4 validated
4. **Phase 4: Observability (`show interface`, `ze doctor`, metrics)** -- expose optional `bond` object in `show interface` (kebab-case, omitted LACPDU counters on kernel), register `doctor-bond-unavailable`, `doctor-bond-unknown`, `doctor-iface-bond-degraded`, and export `ze_interface_bond_members_active` / `ze_interface_bond_members_configured`.
   - Tests: `TestBondKernelCapProbeAndDoctor`, `show interface` JSON checks in `iface-bond-lacp-apply.ci`
   - Verify: all new doctor codes registered and metrics appear on `/metrics`
5. **Phase 5: Docs & composition verification** -- update `features/interfaces.md`, `docs/features/interfaces.md`, `docs/guide/configuration.md`, `docs/guide/migrating-from-vyos.md`, `docs/config-reference.md`, `docs/architecture/api/commands.md`, `docs/plugin-development/metrics.md`, `docs/comparison.md`.
   - Verify: `./le doc consistency` clean for touched docs
6. **Phase 6: VPP backend (post-release)** -- first land standalone third-party vendoring commit adding VPP v26.06 `bond` and `lacp` packages under `vendor/go.fd.io/govpp/binapi/`; add `vpp { plugins { lacp <bool>; } }` in `ze-vpp-conf.yang`, `startupconf.go`, `verifyLACPPluginTree`, and `vpp-lacp-plugin` doctor check (`doctor-vpp-lacp`); implement VPP bond CRUD, `hash-policy` exact-or-reject verifier, LCP pairing (bond only, none on members), `spec-vpp-interface-in-use.md` role registration, and `OnDrain` (`DrainBudget: 5s`) graceful LACP withdrawal on managed VPP stop (`vpp.external == false`).
   - Tests: `TestVPPBondExactOrReject`, `TestVPPBondOnDrain`, `TestVPPBondLACPDeployment`
   - Verify: VPP `## Facts` row updated to `verified`, A-2 validated, `docs/guide/vpp.md` updated

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-22 has an implementation at file:line |
| Feature completeness | All 6 user stories have passing end-to-end tests |
| Correctness | Member option refusals print CLI spelling (never Go field names); cross-aggregator move releases before enslaving; `IFLA_BOND_AD_INFO` and `IFLA_BOND_AD_LACP_ACTIVE` decode endianness and widths accurately |
| Naming | All JSON keys under `bond` and Prometheus metric names are lowercase kebab-case / snake_case respectively |
| Data flow | Zero `/proc/net/bonding/` reads; no literal-key switches added anywhere |
| Operator errors and doctor codes | Every refusal is `opererr` with fix on last line; `doctor-bond-unavailable`, `doctor-bond-unknown`, `doctor-iface-bond-degraded`, `doctor-vpp-lacp` registered with descriptions and fixes |
| Rule: `spec-vpp-interface-in-use` | Enslaved VPP bond members refuse LCP, bridge, mirror-dest, and feature attachment while bonds permit LCP and features |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `list bond` in `ze-iface-conf.yang` + `cos`/`vrrp` augments | `./le config yang check` and unit tests |
| Interface-kind registry replacing literal-key switches | `TestBondKindRegistryDerivation` and grep check |
| `CONFIG_BONDING=y` in runtime kernel profile + `kernelcap` probe | grep `deploy/kernel/runtime/` + `TestBondKernelCapProbeAndDoctor` |
| Kernel bond backend + Phase 2a two-step move + reload matrix | `./le test functional plugin` for `iface-bond-*.ci` + QEMU tests |
| Phase 6 VPP binapi + `lacp_plugin.so` + `OnDrain` withdrawal | `TestVPPBondExactOrReject`, `TestVPPBondOnDrain`, `TestVPPBondLACPDeployment` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Bond names obey existing interface name validation (1–15 chars, no `/`, space, `..`); `min-links`, `system-priority`, `up-delay`/`down-delay` bounded by YANG and verifier |
| Management lockout | Doctor warns and confirmed commit protects when a bond member carries the management address |
| Resource exhaustion | Raw rtnetlink dump respects `counterLinksMax` cap in `counter_linux.go` |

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
| `interface bond <name>` with `ze:backend "kernel vpp"` and kernel-only leaves | VyOS `bonding`, separate kernel/VPP lists | Matches Ze naming (`bridge`, `tunnel`) and single-plane selector rule |
| Package-level interface-kind registry (`register_kind_*.go`) | Keep literal-key switches | Satisfies registration-over-hardcoding across `iface`, `config/graph.go`, and `ra/doctor.go` |
| Raw rtnetlink for missing bond attrs | Patch `vendor/github.com/vishvananda/netlink` or scrape `/proc` | Matches `bridgeSTPFromAttrs` with zero vendor patch and preserves pure-netlink rule |
| Unified Phase 2a release-before-enslave for bonds and bridges | Bond-only release loop | Prevents `EBUSY` on single-commit bond↔bond and bridge↔bond moves and fixes pre-existing bridge drop gap |
| Keep VPP bond/LACP as Phase 6 in this post-release spec | Separate child spec or refuse VPP permanently | One cohesive design + exact-or-reject matrix; stays strictly post-release |
| `OnDrain` graceful LACP withdrawal on managed VPP stops only | Always detach or never detach | Prevents 90 s slow-rate peer blackhole on managed VPP stop while keeping hitless restart on kernel and `vpp.external == true` |

## Known Limitations
- MLAG (multi-chassis link aggregation) is not in this spec.
- Per-member LACPDU packet counters are omitted on the Linux kernel backend because Linux netlink exposes no netlink attribute for them.
- On Linux host kernels whose bonding driver does not accept `IFLA_BOND_AD_LACP_ACTIVE`, `lacp mode passive` fails under exact-or-reject.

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
- [ ] AC-1..AC-22 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features

### Closure
- [x] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [x] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [x] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [x] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [x] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
- **Phase 1 (`5c854b9d1b`):** Added `interface bond <name>` YANG list (`internal/component/iface/yang/ze-iface-conf.yang`), `cos`/`vrrp` augments (`internal/plugins/cos/yang/ze-cos-conf.yang`, `internal/plugins/vrrp/yang/ze-vrrp-conf.yang`), package-level interface-kind registry (`internal/component/iface/kind_registry.go`, `register_kind_*.go`) migrating `parseIfaceConfigWithOptions`, `SupportedTypes`, `infoToZeType`, `internal/component/config/graph.go`, and `internal/plugins/iface/ra/doctor.go`, plus `bond` nav link in `internal/component/web/workbench_sections.go` and golden fixtures.
- **Phase 2 (`e1c20513d8`):** Added bond verification (`internal/component/iface/config_bond_verify.go`) enforcing member uniqueness across bonds/bridges, CLI-spelled member option refusals, `mac/match` refusal on bonds, mode-specific leaves, numeric bounds, and VPP hash-policy exact-or-reject, plus `test/plugin/iface-bond-member-refused.ci`.
- **Phase 3 (`9a0f99601e`, `0fa5e42b5a`, `d6dafbca96`, `9298ff35ec`):** Enabled `CONFIG_BONDING=y` in `deploy/kernel/runtime/runtime.config` and `runtime.require`; added `bond` kernelcap probe (`internal/plugins/iface/netlink/kernelcap_linux.go`) and doctor codes (`doctor-bond-unavailable`, `doctor-bond-unknown`); implemented kernel bond CRUD (`bond_linux.go`), raw rtnetlink encode/decode (`bond_rtnetlink_linux.go`) for `IFLA_BOND_AD_LACP_ACTIVE`, `IFLA_BOND_AD_INFO`, and extra slave attrs with zero `/proc` reads; implemented unified two-step Phase 2a release-before-enslave, reload matrix (live / `ifdown` / `noslaves`), hitless adoption, and enslaved-member Phase 2/2c/3 skips (`config_bond_apply.go`); added 5 QEMU kernel integration tests (`bond_integration_linux_test.go`) and 6 QEMU `.ci` functional tests (`test/plugin/iface-bond-*.ci`).
- **Phase 4 (`cca4260e0f`):** Registered `doctor-iface-bond-degraded` and runtime `iface-bond` check (`doctor_bond.go`), exported `ze_interface_bond_members_active` and `ze_interface_bond_members_configured` gauges (`rate.go`), and added `TestShowInterfaceBondJSON`.
- **Phase 5 (`2c03cd9c60` + Commit A):** Updated `features/interfaces.md`, `docs/features/interfaces.md`, `docs/guide/configuration.md`, `docs/guide/migrating-from-vyos.md`, `docs/config-reference.md`, `docs/architecture/api/commands.md`, `docs/plugin-development/metrics.md`, `docs/guide/vpp.md`, `docs/architecture/iface/management.md`, `docs/research/vpp-deployment-reference.md`, `docs/comparison.md`, `website/compare/nos.md`, and `website/changes/fragments/iface-bond-lacp.md`.
- **Phase 6 (`d5d2eb17a2`, `2cbb0d6058`, `9298ff35ec`):** Vendored GoVPP v0.13.0 `bond` and `lacp` binapi packages matching VPP v26.06 CRCs (`bond.api` `0xa03f5330`, `lacp.api` `0xe1609dab`); added `vpp.plugins.lacp` (`ze-vpp-conf.yang`, `config.go`, `startupconf.go`) and `GetActiveVPPExternal()`; implemented VPP bond CRUD, `verifyLACPPluginTree`, `doctor-vpp-lacp`, enslaved-member role guards (`refuseIfBondMember` in `lcp.go`, `ifacevpp.go`, `mirror.go`), `fillBondInfos` LACP readback, VPP reattach/recreate reload, `OnDrain` (`DrainBudget: 5s`, 200ms context-aware settle wait, managed VPP only), and `TestVPPBondLACPDeployment` PASS (3.73s) on real VPP v26.06.

### Bugs Found/Fixed
- **VLAN-over-bond `ENETDOWN` (`d6dafbca96`):** `CreateVLAN` failed when a bond parent was not yet admin-up; fixed in `internal/component/iface/config_apply.go` via shared `ensureDeviceAdminUp` helper, covered by `TestBondVLANUnitBringsParentUpBeforeCreateVLAN`.
- **VPP `tap_plugin.so` dependency (`2cbb0d6058`):** With `plugin default { disable }`, `linux_cp_plugin.so` requires `tap_plugin.so` enabled (otherwise `lcp_itf_pair_add_del` returns `-30`); recorded in `docs/research/vpp-deployment-reference.md` `## Facts` and enabled in `TestVPPBondLACPDeployment`.
- **Linux 7.3.0-ze `bond_fill_info` omission (`0fa5e42b5a`):** `bond_fill_info` omits attrs 24-26 (`IFLA_BOND_AD_ACTOR_SYS_PRIO`, `IFLA_BOND_AD_USER_PORT_KEY`, `IFLA_BOND_AD_ACTOR_SYSTEM`) from `RTM_NEWLINK` dumps while `bond_changelink` accepts live attr 24 updates with ACK 0; recorded in `docs/architecture/iface/management.md` `## Facts`.

### Documentation Updates
- `features/interfaces.md` (`2c03cd9c60`, `d6dafbca96`, `2cbb0d6058`) — bond/LACP description, all 7 `test/plugin/iface-bond-*.ci` tests, `Doc review: 2026-12-21` (`<!-- source: internal/component/iface/config_bond_verify.go -- verifyBonds -->`, `config_bond_apply.go`, `bond_linux.go`, `bond_rtnetlink_linux.go`).
- `docs/features/interfaces.md` (`2c03cd9c60`, `d6dafbca96`, `2cbb0d6058`) — `Bonding / LACP` rows and `### Bond interface management` section.
- `docs/guide/configuration.md` (`2c03cd9c60`) — `interface bond` configuration guide and examples.
- `docs/guide/migrating-from-vyos.md` (`2c03cd9c60`) — VyOS `interfaces bonding` mapping.
- `docs/config-reference.md` (`2c03cd9c60`) — bond leaves and verifier rules.
- `docs/architecture/api/commands.md` (`2c03cd9c60`) — optional `bond` object in `show interface` JSON.
- `docs/plugin-development/metrics.md` (`2c03cd9c60`) — `ze_interface_bond_members_active`, `ze_interface_bond_members_configured`.
- `docs/guide/vpp.md` (`2cbb0d6058`) — `vpp-4` row updated with VPP bond/LACP, `vpp.plugins.lacp`, `doctor-vpp-lacp`, and `OnDrain`.
- `docs/architecture/iface/management.md` (`0fa5e42b5a`) — `## Facts` updated to `verified` on `7.3.0-ze` plus attrs 24-26 note.
- `docs/research/vpp-deployment-reference.md` (`2cbb0d6058`) — `## Facts` updated to `verified` on VPP v26.06 plus `tap_plugin.so` note.
- `docs/comparison.md` (Commit A) — updated netlab integration and Positioning sections to reflect proven kernel (`7.3.0-ze` QEMU) and post-release VPP (v26.06) bond/LACP, with `internal/plugins/iface/vpp/bond.go` source anchor.
- `website/compare/nos.md` (Commit A) — updated `Bonding / LAG` row, Scope FAQ, Product model snapshot, Ze summary, and Architecture summary accurately.
- `website/changes/fragments/iface-bond-lacp.md` (Commit A) — operator news fragment covering all 6 headings.
- `./le doc check all`: all checks passed except pre-existing unrelated `Rules gate map` issue in `internal/le/feature/register.go` (change-set check registration).

### Deviations from Plan
- **`bond-lacp-linux-peer` (`Changed`):** Instead of adding a separate scenario under `test/interop/scenarios/`, Linux kernel `802.3ad` peer negotiation (fast/slow rate, active/passive mode, failover, and `min-links` partner-refused hold-down) is proven against a real Linux kernel `802.3ad` peer bond in a separate peer netns inside QEMU (`7.3.0-ze` with `CONFIG_BONDING=y`, since the host kernel lacks `bonding.ko`) via `TestBondLACPPeerAndMinLinksIntegration`, `TestBondLACPPassiveAndSlowRatePeerIntegration`, `test/plugin/iface-bond-lacp-apply.ci`, and `test/plugin/iface-bond-min-links-partner-refused.ci`.
- **`vpp.RegisterInterfaceRoleProvider` (Phase 6 partial):** Awaits `plan/post-release/features/spec-vpp-interface-in-use.md` (currently `Status: design`); `ifacevpp` enforces bond-member LCP, bridge, and mirror exclusions directly via `refuseIfBondMember` in the meantime.
- **AC-9 permanent MAC restoration:** Member release (`LinkSetNoMaster`) and remaining-member continuity are implemented and verified; restoring the released member's permanent MAC awaits `plan/release/fixes/spec-iface-restore-permanent-mac.md` (currently `Status: skeleton`, listed in `Depends`).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `docs/comparison.md` and `website/compare/nos.md` still described bonding as "in development" / "pending QEMU" / "VPP refuses a bond" after implementation commits landed | Both kernel (`7.3.0-ze` QEMU) and post-release VPP (v26.06) bond/LACP are implemented and proven | `/ze-close` step 4 documentation review | Updated both files in Commit A |
| approach | `spec-iface-bond-lacp.md` design table quoted superseded pre-Phase-6 `Facts` cells from `docs/research/vpp-deployment-reference.md` and Choices `C-2` carried a dangling path to the uncreated `spec-iface-bond-lacp-vpp` child spec | `2cbb0d6058` updated those Fact cells to `verified`, and VPP stayed inside this spec rather than splitting to a child spec | `./le spec design check` and `./le spec citation` during `/ze-close` | Updated Fact rows to exact verified cells and changed `C-2` to bare `spec-iface-bond-lacp-vpp` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| 1. `interface bond <name>` 802.3ad LACP & hash policies | Done | `internal/component/iface/yang/ze-iface-conf.yang`, `internal/component/iface/bond.go` | Modes, rates, active/passive, 6 kernel / 3 VPP hash policies |
| 2. Static modes (`active-backup`, `balance-xor`, `broadcast`, `balance-rr`) | Done | `internal/plugins/iface/netlink/bond_linux.go`, `internal/plugins/iface/vpp/bond.go` | Includes `primary` and `primary-reselect` on kernel |
| 3. Kernel-only `min-links` | Done | `internal/component/iface/config_bond_verify.go`, `internal/plugins/iface/netlink/bond_integration_linux_test.go` | Carrier stays down on silent/mismatched partner |
| 4. L3/units/MTU/MAC/CoS/VRRP/DHCP on bond, none on enslaved members | Done | `internal/component/iface/config_bond_verify.go`, `internal/plugins/cos/yang/ze-cos-conf.yang`, `internal/plugins/vrrp/yang/ze-vrrp-conf.yang` | Enslaved members carry no IPv6 link-local |
| 5. `show interface bond0` and `ze doctor` checks | Done | `internal/component/iface/bond.go`, `internal/component/iface/doctor_bond.go`, `internal/plugins/iface/netlink/register_doctor_codes.go`, `internal/plugins/iface/vpp/register_doctor_codes.go` | Optional LACPDU counters omitted when backend exposes none |
| 6. Add/remove member, cross-aggregator move, reload matrix | Done | `internal/component/iface/config_bond_apply.go` | Two-step Phase 2a release-before-enslave; live/`ifdown`/`noslaves`/VPP reload |
| 7. VPP `BondEthernet` + `lacp_plugin.so` (Phase 6, post-release) | Done | `internal/plugins/iface/vpp/bond.go`, `verify_lacp.go`, `internal/component/vpp/startupconf.go` | Role registry wiring awaits `spec-vpp-interface-in-use.md` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestBondLACPPeerAndMinLinksIntegration`, `test/plugin/iface-bond-lacp-apply.ci`, `TestShowInterfaceBondJSON` | Real kernel peer netns in QEMU (`7.3.0-ze`) |
| AC-2 | Done | `TestBondStaticModesAndReloadFlagsIntegration`, `test/plugin/iface-bond-lacp-apply.ci` | Exact netlink readback |
| AC-3 | Done | `TestBondLACPPeerAndMinLinksIntegration`, `test/plugin/iface-bond-lacp-apply.ci` | Carrier drops and recovers |
| AC-4 | Done | `TestBondMemberOptionsRefused`, `test/plugin/iface-bond-member-refused.ci` | CLI-spelled refusals |
| AC-5 | Done | `TestBondMACAndLinkLocalIntegration`, `test/plugin/iface-bond-member-mtu-mac.ci` | Member keeps bond MTU until released |
| AC-6 | Done | `TestBondMACAndLinkLocalIntegration`, `test/plugin/iface-bond-member-mtu-mac.ci` | Bond MAC unchanged on third member append |
| AC-7 | Done | `TestBondMACAndLinkLocalIntegration`, `test/plugin/iface-bond-member-mtu-mac.ci` | Explicit MAC applied |
| AC-8 | Done | `TestBondSelectorExclusion`, `test/plugin/iface-bond-member-mtu-mac.ci` | `IFLA_MASTER` excludes bond from `mac match` |
| AC-9 | Changed | `test/plugin/iface-bond-member-mtu-mac.ci` | Release & continuity verified; permanent MAC restore owned by `spec-iface-restore-permanent-mac.md` |
| AC-10 | Done | `TestBondMemberOptionsRefused`, `test/plugin/iface-bond-member-refused.ci` | Refuses cross-aggregator duplicates naming both |
| AC-11 | Done | `test/plugin/iface-bond-member-mtu-mac.ci` | Bond deleted and members released |
| AC-12 | Done | `TestVPPBondExactOrReject`, `TestVPPBondLACPDeployment` | Refuses unsupported leaves and missing `vpp.plugins.lacp` |
| AC-13 | Done | `TestBondAdoptionNoFlap`, `test/plugin/iface-bond-member-mtu-mac.ci` | Hitless adoption on kernel and external VPP |
| AC-14 | Done | `TestBondLACPPeerAndMinLinksIntegration`, `test/plugin/iface-bond-min-links-partner-refused.ci` | Carrier stays down on silent partner |
| AC-15 | Done | `TestBondPhase2aReleaseBeforeEnslave`, `test/plugin/iface-bond-member-move.ci` | Zero `EBUSY` on single-commit moves |
| AC-16 | Done | `TestBondReloadActionSelection`, `TestBondStaticModesAndReloadFlagsIntegration`, `TestVPPBondReloadReattachAndRecreate`, `test/plugin/iface-bond-reload.ci` | Live, `ifdown`, `noslaves`, VPP reattach/recreate |
| AC-17 | Done | `TestBondVLANUnitBringsParentUpBeforeCreateVLAN`, `test/plugin/iface-bond-composition.ci` | VLAN unit + QoS/CoS |
| AC-18 | Done | `test/plugin/iface-bond-composition.ci` | Bond created before bridge, enslaved cleanly |
| AC-19 | Done | `test/plugin/iface-bond-composition.ci` | VRRP on bond |
| AC-20 | Done | `test/plugin/iface-bond-composition.ci` | DHCP client on bond |
| AC-21 | Done | `TestBondAddMemberFlushesLinkLocal`, `TestBondMACAndLinkLocalIntegration`, `test/plugin/iface-bond-member-mtu-mac.ci` | Admin-down before `LinkSetMaster` flushes `fe80::/64` |
| AC-22 | Done | `TestVPPBondOnDrain`, `TestVPPBondLACPDeployment` | `OnDrain` (`DrainBudget: 5s`, 200ms wait) on managed VPP only |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestBondMemberOptionsRefused` | Done | `internal/component/iface/config_bond_test.go`, `TestBondMemberOptionsRefused` | |
| `TestBondModeAndLeafValidation` | Done | `internal/component/iface/config_bond_test.go`, `TestBondModeAndLeafValidation` | |
| `TestBondKindRegistryDerivation` | Done | `internal/component/iface/kind_registry_test.go`, `TestBondKindRegistryDerivation` | |
| `TestBondPhase2aReleaseBeforeEnslave` | Done | `internal/component/iface/config_bond_apply_test.go`, `TestBondPhase2aReleaseBeforeEnslave` | |
| `TestBondReloadActionSelection` | Done | `internal/component/iface/config_bond_apply_test.go`, `TestBondReloadActionSelection` | |
| `TestBondAddMemberFlushesLinkLocal` | Done | `internal/component/iface/config_bond_apply_test.go`, `TestBondAddMemberFlushesLinkLocal` | |
| `TestBondRawRtnetlinkDecode` | Done | `internal/plugins/iface/netlink/bond_rtnetlink_linux_test.go`, `TestBondRawRtnetlinkDecode` | |
| `TestBondSelectorExclusion` | Done | `internal/component/iface/config_bond_apply_test.go`, `TestBondSelectorExclusion` | |
| `TestVPPBondExactOrReject` | Done | `internal/plugins/iface/vpp/bond_test.go`, `TestVPPBondExactOrReject` | |
| `TestVPPBondOnDrain` | Done | `internal/component/iface/config_bond_apply_test.go`, `TestVPPBondOnDrain` | |
| `TestBondKernelCapProbeAndDoctor` | Changed | `internal/plugins/iface/netlink/bond_rtnetlink_linux_test.go` (`TestBondKernelCapProbe`), `internal/component/iface/doctor_bond_test.go` (`TestBondDoctorDegraded`) | Split into two focused tests |
| `iface-bond-lacp-apply` | Done | `test/plugin/iface-bond-lacp-apply.ci` | `option=needs-linux` |
| `iface-bond-member-refused` | Done | `test/plugin/iface-bond-member-refused.ci` | |
| `iface-bond-member-mtu-mac` | Done | `test/plugin/iface-bond-member-mtu-mac.ci` | `option=needs-linux` |
| `iface-bond-min-links-partner-refused` | Done | `test/plugin/iface-bond-min-links-partner-refused.ci` | `option=needs-linux` |
| `iface-bond-member-move` | Done | `test/plugin/iface-bond-member-move.ci` | `option=needs-linux` |
| `iface-bond-reload` | Done | `test/plugin/iface-bond-reload.ci` | `option=needs-linux` |
| `iface-bond-composition` | Done | `test/plugin/iface-bond-composition.ci` | `option=needs-linux` |
| `bond-lacp-linux-peer` | Changed | `internal/plugins/iface/netlink/bond_integration_linux_test.go` (`TestBondLACPPeerAndMinLinksIntegration`, `TestBondLACPPassiveAndSlowRatePeerIntegration`), `test/plugin/iface-bond-lacp-apply.ci`, `test/plugin/iface-bond-min-links-partner-refused.ci` | Proven in QEMU peer netns on `7.3.0-ze` (see Deviations) |
| `TestVPPBondLACPDeployment` | Done | `internal/plugins/iface/vpp/bond_deployment_integration_linux_test.go`, `TestVPPBondLACPDeployment` | PASS (3.73s) on `ze-vpp-deployment:latest` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/iface/*` | Done | Schema, kind registry, verifier, apply, doctor, metrics, `OnDrain` |
| `internal/plugins/iface/netlink/*` | Done | Kernel bond CRUD, raw rtnetlink, `kernelcap` probe, doctor codes, QEMU integration tests |
| `internal/plugins/iface/vpp/*` | Done | VPP bond/LACP CRUD, `verifyLACPPluginTree`, `doctor-vpp-lacp`, role guards, deployment test |
| `internal/component/vpp/*` | Done | `vpp.plugins.lacp`, `startupconf.go`, `GetActiveVPPExternal` |
| `internal/component/config/graph.go`, `internal/plugins/iface/ra/doctor.go` | Done | Derived from interface-kind registry |
| `internal/plugins/cos/yang/ze-cos-conf.yang`, `internal/plugins/vrrp/yang/ze-vrrp-conf.yang` | Done | Bond augments |
| `internal/component/web/workbench_sections.go` | Done | Bond nav link + golden fixtures |
| `deploy/kernel/runtime/runtime.config`, `runtime.require` | Done | `CONFIG_BONDING=y` |
| `vendor/go.fd.io/govpp/binapi/{bond,lacp}/*` | Done | Standalone vendoring commit `d5d2eb17a2` |

### Audit Summary
- **Total items:** 58 (7 Task reqs, 22 ACs, 20 TDD tests, 9 subsystem/area rows)
- **Done:** 55
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 3 (`AC-9` permanent MAC restore owned by `spec-iface-restore-permanent-mac.md`; `TestBondKernelCapProbeAndDoctor` split into two focused tests; `bond-lacp-linux-peer` proven in QEMU peer netns instead of `test/interop/scenarios/`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| 802.3ad LACP negotiation, fast/slow rate, active/passive mode | QEMU integration + functional `.ci` | `TestBondLACPPeerAndMinLinksIntegration`, `TestBondLACPPassiveAndSlowRatePeerIntegration`, `test/plugin/iface-bond-lacp-apply.ci` (commits `0fa5e42b5a`, `d6dafbca96`, `9298ff35ec`) |
| Static bond modes with netlink readback | QEMU integration + functional `.ci` | `TestBondStaticModesAndReloadFlagsIntegration`, `test/plugin/iface-bond-lacp-apply.ci` |
| `min-links` holds carrier down on silent/mismatched partner | QEMU integration + functional `.ci` | `TestBondLACPPeerAndMinLinksIntegration`, `test/plugin/iface-bond-min-links-partner-refused.ci` |
| Member option refusals, MTU/MAC/link-local isolation | Unit + QEMU integration + `.ci` | `TestBondMemberOptionsRefused`, `TestBondMACAndLinkLocalIntegration`, `test/plugin/iface-bond-member-refused.ci`, `test/plugin/iface-bond-member-mtu-mac.ci` |
| `show interface` JSON, `ze doctor`, Prometheus gauges | Unit + functional `.ci` | `TestShowInterfaceBondJSON`, `TestBondDoctorDegraded`, `TestBondMetricsGauges`, `TestBondKernelCapProbe` |
| Single-commit cross-aggregator moves & reload matrix | Unit + QEMU integration + `.ci` | `TestBondPhase2aReleaseBeforeEnslave`, `TestBondReloadActionSelection`, `test/plugin/iface-bond-member-move.ci`, `test/plugin/iface-bond-reload.ci` |
| VPP `BondEthernet` + `lacp_plugin.so` + `OnDrain` (post-release) | Unit + real VPP v26.06 deployment test | `TestVPPBondExactOrReject`, `TestVPPBondOnDrain`, `TestVPPBondLACPDeployment` PASS (3.73s, commit `2cbb0d6058`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Register VPP bond members via `vpp.RegisterInterfaceRoleProvider` | That registry does not exist yet (`Status: design`); `ifacevpp` enforces bond-member LCP, bridge, and mirror exclusions directly via `refuseIfBondMember` in the meantime | `plan/post-release/features/spec-vpp-interface-in-use.md` |
| Restore a released bond member's permanent MAC address on `BondDelMember` (part of AC-9) | Shared permanent MAC restoration on removal is tracked separately across ethernet and bond releases (`Status: skeleton`) | `plan/release/fixes/spec-iface-restore-permanent-mac.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/iface-bond-lacp-b1b28ac0-9f55-498f-ae2d-25814673e757.md` |
| `./le spec review check` | `review_gate: OK (84 code files, clean, hashes match tmp/review/iface-bond-lacp-b1b28ac0-9f55-498f-ae2d-25814673e757.md)` |
| Rounds | 1 (0 BLOCKER, 0 ISSUE, 4 NOTE) |
| Reviewer lenses used | wiring, functional-test coverage, doc-drift + design-documents, logic/guards/edge-cases, security, allocation, altitude/simplicity, `docs/contributing/ze-go-style.md` 7-question pass (`panic()` reachability verified on closed typed enums only) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | NOTE | `docs/comparison.md` and `website/compare/nos.md` described bonding as pending/in development | `docs/comparison.md`, `website/compare/nos.md` | Updated in Commit A |
| doc-2 | NOTE | `spec-iface-bond-lacp.md` design table quoted old pre-Phase-6 Fact cells and Choices `C-2` cited nonexistent `spec-iface-bond-lacp-vpp.md` | `plan/post-release/features/spec-iface-bond-lacp.md` | Updated in Commit A |
| code-1 | NOTE | `drainActiveBonds` passes configured `e.Members` names directly rather than resolving selectors via `interfaceTargets` (safe for direct VPP names) | `internal/component/iface/config_bond_apply.go`, `drainActiveBonds` | Acknowledged (non-blocking) |
| code-2 | NOTE | `fillBondInfos` overwrites `bi.LACPRate`/`bi.LACPMode` per member (safe for homogeneous bonds) | `internal/plugins/iface/vpp/bond.go`, `fillBondInfos` | Acknowledged (non-blocking) |
| code-3 | NOTE | AC-9 permanent MAC restoration on release awaits `spec-iface-restore-permanent-mac.md` | `plan/release/fixes/spec-iface-restore-permanent-mac.md` | Documented in Work Not Done |
| code-4 | NOTE | `vpp.RegisterInterfaceRoleProvider` wiring awaits `spec-vpp-interface-in-use.md`; `refuseIfBondMember` enforces exclusions directly | `internal/plugins/iface/vpp/bond.go`, `refuseIfBondMember` | Documented in Work Not Done |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/iface/register_kind_bond.go` | Yes | `ls -la`: present (2598 bytes) |
| `internal/plugins/iface/netlink/bond_integration_linux_test.go` | Yes | `ls -la`: present (31378 bytes) |
| `internal/plugins/iface/vpp/bond_deployment_integration_linux_test.go` | Yes | `ls -la`: present (7852 bytes) |
| `test/plugin/iface-bond-composition.ci` | Yes | `ls -la`: present (1505 bytes) |
| `test/plugin/iface-bond-lacp-apply.ci` | Yes | `ls -la`: present (1763 bytes) |
| `test/plugin/iface-bond-member-move.ci` | Yes | `ls -la`: present (1140 bytes) |
| `test/plugin/iface-bond-member-mtu-mac.ci` | Yes | `ls -la`: present (1759 bytes) |
| `test/plugin/iface-bond-member-refused.ci` | Yes | `ls -la`: present (3637 bytes) |
| `test/plugin/iface-bond-min-links-partner-refused.ci` | Yes | `ls -la`: present (1220 bytes) |
| `test/plugin/iface-bond-reload.ci` | Yes | `ls -la`: present (1495 bytes) |
| `website/changes/fragments/iface-bond-lacp.md` | Yes | Written in Commit A |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-3 | 802.3ad LACP, static modes, `min-links` | `test/plugin/iface-bond-lacp-apply.ci` (`BOND-LACP-UP zbab0`, `BOND-LACP-CARRIER-DOWN zbab0`, `BOND-LACP-CARRIER-RECOVERED zbab0`) + `TestBondLACPPeerAndMinLinksIntegration` |
| AC-4, AC-10 | Member option & duplicate refusals | `internal/component/iface/config_bond_verify.go` (`verifyBonds`, `verifyBondMemberOptions`), `test/plugin/iface-bond-member-refused.ci` |
| AC-5..AC-9, AC-11, AC-13, AC-21 | MTU/MAC/link-local flush, adoption, release | `internal/plugins/iface/netlink/bond_linux.go` (`BondAddMember` calls `LinkSetDown` before `LinkSetMaster`), `internal/component/iface/config_apply.go` (`bondMembers` skips), `test/plugin/iface-bond-member-mtu-mac.ci` |
| AC-12, AC-22 | VPP exact-or-reject, `OnDrain` withdrawal | `internal/plugins/iface/vpp/bond.go` (`CreateBond`, `ShouldDrainBonds`, `refuseIfBondMember`), `internal/component/iface/register.go` (`OnDrain`), `TestVPPBondLACPDeployment` |
| AC-14 | Silent partner keeps `min-links` down | `test/plugin/iface-bond-min-links-partner-refused.ci` (`BOND-MIN-LINKS-HELD-DOWN zbpb0`, `BOND-MIN-LINKS-UP zbpb0`) |
| AC-15, AC-16 | Two-step Phase 2a move & reload matrix | `internal/component/iface/config_bond_apply.go` (`releaseRemovedAggregatorMembers`, `applyBondReload`, `runBondIfDownReload`, `runBondNoSlavesReload`), `test/plugin/iface-bond-member-move.ci`, `test/plugin/iface-bond-reload.ci` |
| AC-17..AC-20 | VLAN+QoS+CoS, bond-in-bridge, VRRP, DHCP | `test/plugin/iface-bond-composition.ci` + `ensureDeviceAdminUp` (`d6dafbca96`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `interface bond bond0` (802.3ad + static modes + `min-links`) | `test/plugin/iface-bond-lacp-apply.ci` | Yes: read file; `option=needs-linux`, runs `le test fixture plugin/iface-bond-lacp-apply`, asserts `BOND-LACP-UP`, `BOND-LACP-CARRIER-DOWN`, `BOND-LACP-CARRIER-RECOVERED` |
| `interface bond` silent partner `min-links` | `test/plugin/iface-bond-min-links-partner-refused.ci` | Yes: read file; `option=needs-linux`, asserts `BOND-MIN-LINKS-HELD-DOWN`, `BOND-MIN-LINKS-UP` |
| `interface bond` on `backend vpp` + `vpp plugins lacp true` | `TestVPPBondLACPDeployment` (Go integration test) | Yes: read file; runs real `ze-vpp-deployment:latest` (`vpp v26.06-release`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Owner standing rule for vendored `vishvananda/netlink` (`9a0f99601e`, `0fa5e42b5a`) |
| A-2 | confirmed | GoVPP v0.13.0 binapi CRCs match VPP v26.06 (`d5d2eb17a2`) and `TestVPPBondLACPDeployment` PASS (3.73s, `2cbb0d6058`) |
| A-3 | confirmed | `TestBondMACAndLinkLocalIntegration` and `iface-bond-member-mtu-mac.ci` PASS in QEMU on `7.3.0-ze` |
| A-4 | confirmed | `TestBondLACPPeerAndMinLinksIntegration`, `TestBondStaticModesAndReloadFlagsIntegration`, `TestBondLACPPassiveAndSlowRatePeerIntegration` PASS in QEMU on `7.3.0-ze` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Feature list & interfaces guide (`features/interfaces.md`, `docs/features/interfaces.md`) | Source anchors for `config_bond_verify.go`, `config_bond_apply.go`, `bond_linux.go`, `bond_rtnetlink_linux.go`, `vpp/bond.go`; `./le doc check all` source anchors valid (7424 paths) | Yes |
| User guides & API/metrics (`docs/guide/configuration.md`, `migrating-from-vyos.md`, `vpp.md`, `docs/architecture/api/commands.md`, `docs/plugin-development/metrics.md`) | All 6 pages listed in `internal/le/site/docsmanifest.go` and touched by `Spec-work: iface-bond-lacp` commits; doctor codes and gauges verified by `git grep` | Yes |
| Comparison pages (`docs/comparison.md`, `website/compare/nos.md`) | Updated in Commit A with `internal/plugins/iface/vpp/bond.go` anchor | Yes |
| News fragment (`website/changes/fragments/iface-bond-lacp.md`) | Written in Commit A with `topic: Interfaces`, `feature: interfaces`, all 6 headings | Yes |
