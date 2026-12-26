# Spec: vpp-loopback-mac

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | Post-release VPP data plane; gives VPP loopbacks a deterministic host-unique locally-administered MAC so bridged loopbacks/BVIs do not collide on VPP's `de:ad:00:00:00:<n>` default and LCP TAPs inherit a host-unique MAC. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-26 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

`vppBackendImpl.CreateDummy` (`internal/plugins/iface/vpp/ifacevpp.go`) sends an
empty `interfaces.CreateLoopback{}` (all-zero `MacAddress`), letting VPP assign
the default loopback MAC address. In VPP v26.06, `vnet_create_loopback_interface`
assigns `de:ad:00:00:00:<instance & 0xff>` whenever `mac_address` is all-zero,
and copies any non-zero `mac_address` verbatim.

Because that default depends only on the VPP loopback instance number, two Ze
nodes creating their first dummy interface (`loop0`) receive the identical MAC
`de:ad:00:00:00:00`. When a loopback is attached to a bridge domain as a BVI,
VPP installs its MAC into the L2FIB with static BVI flags, so frames arriving
from a peer router with the same loopback MAC are dropped with
`L2LEARN_ERROR_MAC_MOVE_VIOLATE` and ARP between the two nodes fails silently.
Even without BVIs today (`BridgeAddPort` in `internal/plugins/iface/vpp/ifacevpp.go`
does not yet set BVI port type), VPP's `lcp_itf_pair_create` copies the
loopback's MAC onto its Linux LCP TAP at creation time, so every Ze VPP node's
first dummy TAP currently carries `de:ad:00:00:00:00`.

Goal: derive a deterministic, host-unique, locally-administered unicast MAC from
Ze's stable machine identity (`identity.Resolve(statestore.Store())`) and the
Ze interface name inside `vppBackendImpl.CreateDummy`, and pass it in
`interfaces.CreateLoopback{MacAddress: mac}` before the interface and its LCP
TAP are created. Preserve explicit `dummy <name> { mac { address ... } }`
override and `meta/iface/original-mac` restore, preserve existing MACs on kept
`"ze:<name>"` loopbacks adopted at reconnect/upgrade, fix the stale
`GetMACAddress` and `SetMACAddress` doc comments, extend `le test vpp stub` with
`sw_interface_set_mac_address` handling for end-to-end `.ci` proof, and prove
the derived MAC on real VPP v26.06 in `internal/le/test/deployment`.

Provenance: VyOS T8367 (`vpp: Fix identical default MAC on bridged loopback
interfaces`).

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform-wide registration, process-boundary, compile-tag, and `statestore` contracts
  → Decision: Keep VPP code behind `ze_vpp` in `internal/plugins/iface/vpp`; do not widen `pkg/` or add VPP-specific branches to always-on `internal/component/iface`.
  → Constraint: Runtime state reads go through `statestore.Store()` at runtime, never in `init()` and never by opening a second store.
- [ ] `internal/plugins/iface/README.md` and `docs/architecture/iface/README.md` - Ownership boundary between `internal/component/iface` and `internal/plugins/iface/vpp`
  → Decision: Keep `iface.Backend` and `iface.DeviceCreator` unchanged (`CreateDummy(name string) error`); confine VPP loopback MAC derivation to `internal/plugins/iface/vpp`.
  → Constraint: Every `CreateDummy` entry point (`applyConfigPass`, `add-interface`, rollback `Recreate`, CLI/RPC) works automatically through the existing `Backend` contract.
- [ ] `docs/architecture/iface/management.md` - Interface apply ordering, Phase 1 `EnsureHostSide` LCP TAP creation, and Phase 2 MAC override/restore
  → Decision: Passing the derived MAC in `CreateLoopback` ensures `EnsureHostSide` creates the LCP TAP with the host-unique MAC already present, and Phase 2 `recordOriginalMACBeforeOverride` / `restoreRemovedMACAddresses` snapshots and restores the derived MAC automatically.
  → Constraint: Do not break Phase 1 creation ordering or Phase 2 MAC restore semantics.
- [ ] `docs/research/vpp-deployment-reference.md` - VPP v26.06 `create_loopback`, BVI L2FIB collision, and `lcp_itf_pair_create` MAC copy facts, plus VPP design decisions
  → Decision: Rely on the verified VPP v26.06 fact that `vnet_create_loopback_interface` copies any non-zero `mac_address` verbatim and does not validate unicast/locally-administered bits itself, so Ze enforces the IEEE 802 bit mask before sending.
  → Constraint: Never send an all-zero or multicast MAC in `CreateLoopback`.
- [ ] `docs/architecture/zefs-format.md` and `internal/core/statestore/README.md` - `statestore` handle lifetime (`SetStore`/`Store`) and `meta/iface/original-mac` key
  → Decision: Resolve `machineID` lazily on first `CreateDummy` via `identity.Resolve(statestore.Store())` and cache the first non-empty value on `backendState`, because `statestore.SetStore` runs at daemon startup after package `init()`.
  → Constraint: Never call `identity.Resolve(statestore.Store())` in `init()`.
- [ ] `docs/architecture/container/README.md` and `internal/plugins/container/README.md` - Ze's existing deterministic locally-administered unicast MAC derivation idiom
  → Decision: Mirror `derivedHardwareAddress` (`internal/plugins/container/network/name.go`): SHA-256 over NUL-separated inputs truncated to 6 bytes with `(b0 | 0x02) &^ 0x01`, adding a domain prefix (`ze:vpp:loopback-mac:v1`) and `machineID`.
  → Constraint: NUL separators prevent concatenation collisions between `machineID` and `name`.
- [ ] `docs/architecture/testing/runner-architecture.md` and `internal/test/README.md` - `.ci` functional test runner and `le test vpp stub` architecture
  → Decision: Extend `le test vpp stub` (`internal/test/cli`) with `sw_interface_set_mac_address` state mutation and JSONL logging so a `.ci` test proves default derived MAC, explicit override, and removal restore without custom fixtures.
  → Constraint: Validate request body length before unmarshaling, reject unknown `sw_if_index` with `VNET_API_ERROR_INVALID_SW_IF_INDEX`, and copy `MacAddress` into `details.L2Address` verbatim to match VPP v26.06 loopback behavior.
- [ ] `docs/architecture/le-tooling.md` and `internal/le/README.md` - `le` deployment proof structure (`internal/le/test/deployment`)
  → Decision: Verify the derived MAC on real VPP v26.06 in the `vpp-iface` deployment proof (`internal/le/test/deployment`).
  → Constraint: Keep `internal/le` strictly outside shipped `ze` builds.

**Key insights:**
- Because `(mac[0] | 0x02) &^ 0x01` always sets bit 1 (`0x02`), the derived 6-byte MAC can never be all-zero (`00:00:00:00:00:00`) and can never be multicast/broadcast; VPP's `de:ad:00:00:00:<n>` fallback is mathematically unreachable on newly created Ze dummies.
- Keeping `CreateDummy(name string) error` unchanged covers all create paths, sets the MAC before `EnsureHostSide` creates the Linux LCP TAP, and lets Phase 2 explicit `mac { address }` override and `meta/iface/original-mac` restore work with zero changes to `internal/component/iface`.
- Pre-existing kept `"ze:<name>"` loopbacks are already recorded in `b.names` by `populateNameMap`, so `CreateDummy` returns `iface.ErrInterfaceExists` and never churns a live loopback's MAC on upgrade or reconnect.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/iface/vpp/ifacevpp.go` - `vppBackendImpl.CreateDummy` locks `opMu`, calls `ensureChannel`, returns `iface.ErrInterfaceExists` when `b.names.lookupIndex(name)` already exists, otherwise sends `&interfaces.CreateLoopback{}` (all-zero `MacAddress`), registers the returned `SwIfIndex` in `b.names`, and calls `finishCreateLocked`. `BridgeAddPort` sends `l2.SwInterfaceSetL2Bridge` without setting BVI port type.
- [ ] `internal/plugins/iface/vpp/query.go` - `populateNameMap` dumps all VPP interfaces, restores `"ze:<name>"` tagged entries into `b.names`, and adopts kept state via `adoptKept`. `GetMACAddress` calls `GetLink` and returns `info.MAC`, but its doc comment inaccurately claims loopbacks have a zero MAC. `SetMACAddress` parses an EUI-48 MAC, verifies `sw_if_index` via `resolveVerifiedLocked`, and sends `interfaces.SwInterfaceSetMacAddress`; its doc comment also inaccurately claims VPP rejects multicast/broadcast MACs (on VPP v26.06 loopbacks, `simulated_ethernet_mac_change` copies the 6-byte MAC verbatim without checking unicast/LAA bits).
- [ ] `internal/plugins/iface/vpp/naming.go` - `nameMap` maps Ze logical names to VPP `SwIfIndex` and native names (`loop0`, etc.).
- [ ] `internal/plugins/iface/vpp/kept.go` - `finishCreateLocked` invalidates `LinkHold` reuse marks, tags `"ze:<name>"` via `tagCreatedLocked`, scrubs residual MPLS/uRPF input features, and emits `(interface, created)`. `adoptKept` records `made` and deleters for pre-existing tagged interfaces.
- [ ] `internal/plugins/iface/vpp/delete.go` - `DeleteInterface` / `deleteLoopback` deletes loopbacks and releases input features and LCP pairs.
- [ ] `internal/plugins/iface/vpp/host_side.go` - `EnsureHostSide` creates the Linux LCP TAP (`lcp_itf_pair_add_del`) for `HostSideOwned` dummies, at which point VPP copies the loopback's MAC onto the Linux TAP.
- [ ] `internal/plugins/iface/vpp/register.go` - Registers `"vpp"` backend factory (`openLiveVPPBackend`) in `init()` with compile-time values only.
- [ ] `internal/component/iface/backend.go` - Declares `Backend.CreateDummy(name string) error`, `SetMACAddress`, `GetMACAddress`, and `ErrInterfaceExists`.
- [ ] `internal/component/iface/instance_backend.go` - Declares `DeviceCreator.CreateDummy(name string) error`.
- [ ] `internal/component/iface/config_apply.go` - `applyConfigPass` Phase 1 calls `creator.CreateDummy(e.Name)` then `hostSides.own(e.Name)`. Phase 2 calls `restoreRemovedMACAddresses`, then for each entry with `e.MACAddress != ""` reads `oldMAC` via `b.GetMACAddress(device)`, records it via `recordOriginalMACBeforeOverride`, and applies `b.SetMACAddress(device, e.MACAddress)`.
- [ ] `internal/component/iface/mac_restore.go` - `recordOriginalMACBeforeOverride` persists `oldMAC` under `meta/iface/original-mac` (`zefs.KeyIfaceOriginalMAC`) when `PermanentMAC == ""` (always true for VPP interfaces); `restoreRemovedMACAddresses` restores that recorded MAC via `b.SetMACAddress` when `mac { address }` is later removed.
- [ ] `internal/component/iface/operation.go` - `createInterfaceByType` dispatches `TypeDummy` to `creator.CreateDummy(name)` for incremental `add-interface` commit operations.
- [ ] `internal/component/iface/register_kind_dummy.go` - Registers the `dummy` interface kind (`HostSide: HostSideOwned`) and its rollback `Recreate` hook calling `creator.CreateDummy(e.Name)`.
- [ ] `internal/component/iface/yang/ze-iface-conf.yang` - `grouping interface-l2` (used by `dummy`) already declares `container mac { leaf address; }`, validated by `mac-address`.
- [ ] `internal/plugins/iface/netlink/manage_linux.go` - `netlinkBackend.CreateDummy` creates a Linux `netlink.Dummy` where the kernel generates a random locally-administered unicast MAC automatically.
- [ ] `internal/core/identity/identity.go` - `identity.Resolve(store)` returns a stable machine identity from `meta/instance/machine-id`, then `/etc/machine-id`, then `os.Hostname()`, then 16 bytes of `crypto/rand` persisted to zefs, or `"unknown"` if all fail.
- [ ] `internal/core/statestore/statestore.go` - `SetStore` registers the daemon's lifetime-owned store handle at startup; `Store()` returns it (or nil before startup / in standalone unit tests).
- [ ] `internal/plugins/container/network/name.go` - `derivedHardwareAddress(network, instance)` computes `sha256.Sum256([]byte(network + "\x00" + instance))[:6]` with `address[0] = (address[0] | 0x02) &^ 0x01`.
- [ ] `internal/test/cli/cmd_vpp_stub.go` - `vppStubState.handle` routes known interface mutations to `state.interfaces.mutate`; `sw_interface_set_mac_address` currently falls through to `errVPPStubUnhandled` (returns zero reply without updating `details.L2Address` or logging `mac_address`).
- [ ] `internal/test/cli/cmd_vpp_stub_interfaces.go` - `vppStubInterfaceTable.mutate` already handles `create_loopback`: copies non-zero `request.MacAddress` into `details.L2Address`, falls back to `de:ad:00:00:00:<index-1>` when all-zero, and logs `mac_address` and `sw_if_index`.
- [ ] `internal/le/test/deployment/vppifacescenarios.go` - Defines the real-VPP `vpp-iface` deployment scenarios (`vppScenarios` including `lcp-pair` which creates `dummy loop0` with LCP enabled).

**Behavior to preserve:**
- `iface.Backend` and `iface.DeviceCreator` method signatures remain unchanged (`CreateDummy(name string) error`).
- Linux kernel `netlinkBackend.CreateDummy` behavior is completely unchanged.
- Explicit `dummy <name> { mac { address <mac>; } }` override in Phase 2 still applies via `SetMACAddress` and overrides the derived MAC; removing `mac { address }` restores the pre-override MAC from `meta/iface/original-mac`.
- Pre-existing kept `"ze:<name>"` loopbacks adopted by `populateNameMap` return `iface.ErrInterfaceExists` from `CreateDummy` and keep their existing MAC without L2 churn on upgrade or reconnect.
- Re-applying an unchanged `dummy` config does not issue a second `CreateLoopback` (`test/plugin/vpp-loopback-reapply.ci`).
- `le test vpp stub` continues to fall back to `de:ad:00:00:00:<index-1>` when a raw test sends an all-zero `CreateLoopback{}`.

**Behavior to change:**
- `vppBackendImpl.CreateDummy(name)` derives a deterministic 6-byte locally-administered unicast MAC from `(machineID, name)` and populates `CreateLoopback.MacAddress` instead of sending all-zero bytes.
- `vppBackendImpl.GetMACAddress` and `vppBackendImpl.SetMACAddress` doc comments in `internal/plugins/iface/vpp/query.go` accurately reflect VPP v26.06 behavior (loopbacks carry an L2 MAC address while L3-only interfaces report `"00:00:00:00:00:00"`; VPP returns non-zero retval for unknown `sw_if_index` or interfaces/drivers that do not support MAC changes rather than rejecting multicast/broadcast MACs on loopbacks).
- `le test vpp stub` (`internal/test/cli`) handles `sw_interface_set_mac_address` by rejecting unknown indices with `INVALID_SW_IF_INDEX`, copying `MacAddress` into `details.L2Address` verbatim on existing interfaces, and logging `sw_if_index` and `mac_address`.
- `internal/le/test/deployment` verifies the derived loopback MAC (and its LCP TAP copy) on real VPP v26.06.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Stable host machine identity | `internal/core/identity/identity.go` `identity.Resolve` | Resolves a persistent host identity from `meta/instance/machine-id`, `/etc/machine-id`, hostname, or persisted random bytes | Extends by consuming `identity.Resolve(statestore.Store())` lazily on first `CreateDummy` via injectable `machineIDFn` on `backendState` |
| Daemon runtime state store | `internal/core/statestore/statestore.go` `statestore.Store` | Exposes the daemon's single lifetime-owned `Storage` handle registered at startup via `SetStore` | Extends by passing `statestore.Store()` to `identity.Resolve` lazily at create time rather than in `init()` |
| Deterministic locally-administered unicast MAC derivation | `internal/plugins/container/network/name.go` `derivedHardwareAddress` | Hashes NUL-separated inputs with SHA-256, truncates to 6 bytes, and applies IEEE 802 mask `(b0 \| 0x02) &^ 0x01` | Follows the same derivation idiom in `internal/plugins/iface/vpp` with domain tag `"ze:vpp:loopback-mac:v1"` and `machineID`; does not import `container/network` because `module-tiers.md` forbids cross-plugin imports |
| VPP dummy interface lifecycle and kept-interface adoption | `internal/plugins/iface/vpp/ifacevpp.go` `vppBackendImpl.CreateDummy`, `query.go` `populateNameMap`, `kept.go` `finishCreateLocked` | Creates VPP loopbacks with `CreateLoopback`, tags `"ze:<name>"`, and returns `iface.ErrInterfaceExists` on repeat or adopted calls | Extends `CreateDummy` to pass the derived `MacAddress` in `CreateLoopback`; preserves `ErrInterfaceExists` short-circuit so kept loopbacks retain their MAC |
| Explicit MAC override and boot-scoped restore | `internal/component/iface/config_apply.go` `applyConfigPass`, `mac_restore.go` `recordOriginalMACBeforeOverride` / `restoreRemovedMACAddresses` | Snapshots pre-override MAC into `meta/iface/original-mac` for devices without `IFLA_PERM_ADDRESS`, applies explicit `SetMACAddress`, and restores on leaf removal | Does not modify; automatically snapshots and restores the derived MAC because `GetMACAddress` returns it before Phase 2 override |
| VPP LCP TAP creation | `internal/plugins/iface/vpp/host_side.go` `EnsureHostSide` | Pairs each `HostSideOwned` dummy with a Linux TAP immediately after `CreateDummy`; VPP copies the loopback's MAC to the TAP | Does not modify; inherits the host-unique MAC automatically because `CreateLoopback` sets it before `EnsureHostSide` runs |
| GoVPP functional test stub | `internal/test/cli/cmd_vpp_stub.go` `vppStubState.handle`, `cmd_vpp_stub_interfaces.go` `vppStubInterfaceTable.mutate` | Simulates VPP binary API interface creation/dump/flags/address/tag and logs JSONL requests | Extends to handle `sw_interface_set_mac_address` so `.ci` tests verify explicit override and restore readbacks end to end |
| Real-VPP deployment proof suite | `internal/le/test/deployment/vppifacescenarios.go` `vppScenarios` | Drives `ze` against real VPP v26.06 in `ze-vpp-deployment:latest` for interface and LCP scenarios | Extends to verify the derived loopback MAC on real VPP v26.06 and on its paired Linux LCP TAP |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/research/vpp-deployment-reference.md` | Facts | `internal/plugins/iface/vpp` | "In VPP v26.06, `create_loopback` and `create_loopback_instance` (`vnet_create_loopback_interface`) assign `de:ad:00:00:00:<instance & 0xff>` whenever `mac_address` is all-zero, and copy any non-zero `mac_address` verbatim without checking unicast or locally-administered bits. A loopback attached to a bridge domain as a BVI (`set_int_l2_mode`) installs its MAC into the L2FIB with `L2FIB_ENTRY_RESULT_FLAG_BVI \| L2FIB_ENTRY_RESULT_FLAG_STATIC`, so frames arriving on another bridge port with that same source MAC drop with `L2LEARN_ERROR_MAC_MOVE_VIOLATE` (`l2learn_process`)." | agrees | `CreateDummy` always passes a non-zero locally-administered unicast MAC (`(b0 \| 0x02) &^ 0x01`), preventing VPP's `de:ad:00:00:00:<n>` fallback and enforcing unicast/LAA bits on Ze's side since VPP does not check them. |
| `docs/research/vpp-deployment-reference.md` | Facts | `internal/plugins/iface/vpp` | "In VPP v26.06, `sw_interface_set_mac_address` (`vl_api_sw_interface_set_mac_address_t_handler`) validates `sw_if_index` via `VALIDATE_SW_IF_INDEX` (returning `VNET_API_ERROR_INVALID_SW_IF_INDEX` for an unknown index), then calls `vnet_hw_interface_change_mac_address`, mapping any error (such as an interface without `hw_address` or a driver refusing the change) to `VNET_API_ERROR_UNIMPLEMENTED`. For loopbacks (`simulated_ethernet_mac_change` and `ethernet_mac_change`), it updates L2FIB and copies the 6-byte `mac_address` verbatim without checking unicast or locally-administered bits." | agrees | `le test vpp stub` matches this contract on loopbacks: it rejects unknown `sw_if_index` with `INVALID_SW_IF_INDEX` and copies the 6-byte `mac_address` into `details.L2Address` verbatim without unicast or locally-administered checks. Ze's `mac-address` YANG validator (`internal/component/config/validators.go` `MACAddressValidator` / `macPattern`, `internal/component/config/yang/coreyang/ze-types.yang` `typedef mac-address`) checks six colon-separated hex octets only (changing YANG MAC validation across all interface kinds is out of scope here); this spec guarantees unicast locally-administered non-zero bits on Ze's derived loopback MACs. |
| `docs/research/vpp-deployment-reference.md` | Facts | `internal/plugins/iface/vpp` | "In VPP v26.06 with `lcp-sync` on, an address added to or removed from an interface that has an LCP pair is written to the Linux device inside the request, before VPP answers it. When Linux refuses the address, VPP logs a warning and answers success. `lcp_itf_pair_create` gives the Linux device the MAC address, the MTU and the link state of the VPP interface, and no address the interface already has." | agrees | Setting the derived MAC in `CreateLoopback` ensures `EnsureHostSide`'s subsequent `lcp_itf_pair_create` gives the Linux TAP the host-unique MAC on creation. |
| `docs/research/vpp-deployment-reference.md` | Facts | `internal/plugins/iface/vpp` | "In VPP v26.06 each `create_loopback` request, and each `bond_create2` request with the id `~0`, makes a new interface. Neither message carries a name, so VPP cannot tell that a client asks a second time for an interface it already made." | agrees | `CreateDummy` keeps its `b.names.lookupIndex(name)` -> `iface.ErrInterfaceExists` guard before deriving or sending `CreateLoopback`, so repeat applies and adopted `"ze:<name>"` loopbacks never allocate duplicates. |
| `ai/doors/system.md` | The core knows nothing, and everything registers | `internal/plugins/iface/vpp` | "A compile tag is a boundary, and code MUST NOT reach across it." | agrees | All VPP loopback MAC derivation stays inside `ze_vpp`-gated `internal/plugins/iface/vpp`; always-on `internal/component/iface` has zero VPP imports or branches. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/test/deployment` | "Publish development documentation under `release/master/` and reserve `release/YY.WW.XX/` for each release." | agrees | Does not touch website release documentation publication layout. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/test/deployment` | "Use the feature catalogue for discovery, a primary operator guide for instructions and the feature inventory for evidence." | agrees | Maintains no parallel setup instructions in feature pages or guides. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/test/deployment` | "Validate rendered examples using the checkout's daemon and the CLI parser for laptop profiles." | agrees | Does not bypass site example validation. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/test/deployment` | "For Codex CLI, use the in-process adapter and verified reads. Keep one check chain with zero duplicated policy." | agrees | Does not alter Codex CLI hook infrastructure. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/test/deployment` | "`le` and `ze` are separate programs, and `le` contains no tool that loads Ze." | agrees | `le test vpp stub` and `internal/le/test/deployment` stay strictly in `le`/test tooling and drive `ze` as an external process. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/test/deployment` | "`le` hands the building of an appliance image to `ze-host`." | agrees | Does not add any image builder or component linkage to `le`. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "Ze refuses to run VPP unmanaged. When VPP is external, the operator accepts that Ze may terminate and restart it" | agrees | Does not alter VPP supervision or external-VPP restart policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "Ze knows how to manage and restart an external VPP: through a systemd unit, or by starting the binary directly" | agrees | Does not alter VPP process management or restart paths. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "After a failure, when the VPP process is alive, forwarding continued, and Ze reconnects and can read the state it configured, Ze continues from where it is" | agrees | Adopted `"ze:<name>"` loopbacks return `ErrInterfaceExists` on reconnect and retain their existing MAC without recreating or disturbing sessions. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model and makes sure IGP and BGP peers are updated" | agrees | Does not alter VPP crash/withdrawal model. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "One timer: the alive test and the loss declaration use the same time, and a probe missed inside it is not a loss." | agrees | Does not alter VPP liveness or loss timers. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "As soon as a loss is declared, Ze makes sure the process is terminal (kill through the retained pidfd, then wait for the exit proof)" | agrees | Does not alter VPP termination or pidfd exit-proof lifecycle. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "(1) Inside the single timer Ze reconnects to the same pidfd-proven process and a full readback of what it installed" | agrees | Preserves both form (1) reconnect adoption (keeping existing MAC) and form (2) fresh recreate (deterministic derived MAC). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "Blackholing during the restart is accepted. Routes are withdrawn (VPP-backed interfaces down in Ze's model" | agrees | Does not change restart blackholing or withdrawal policy; deterministic MAC ensures recreated loopbacks keep the same MAC across restarts. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "systemd configuration: Ze cannot be sure that an OS update will not change the unit's settings, so it detects the settings and adapts." | agrees | Does not touch systemd unit detection or policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "Two limits. The alive test and the loss declaration use the same time: a probe missed inside it is not a loss" | agrees | Does not alter VPP alive-test or reconnect-and-verify limits. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "Form (1) adopts on the presence of data" | agrees | Adopted `"ze:<name>"` loopbacks are kept in place by `populateNameMap` without MAC mutation. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery." | agrees | Does not alter recovery deadline or crash-loop bounds. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "After a withdrawal Ze keeps retrying recovery with a growing backoff." | agrees | Does not alter post-withdrawal retry backoff; deterministic MAC survives recovery. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "The VPP loss itself triggers no withdrawal: no VPP-backed interface goes down in Ze's model while Ze recovers." | agrees | Does not alter VPP loss handling or protocol timers. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "A process on VPP's API socket whose pidfd does not resolve to the configured systemd unit is reported, never refused or killed" | agrees | Does not touch API socket peer verification. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "Ze's own VPP build is always installed with Ze: no installation of Ze is without it." | agrees | Does not alter VPP packaging or installation layout. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "Ze starts only its own VPP, the one installed with Ze. When Ze finds no VPP in its own folder it starts none" | agrees | Does not alter which VPP binary Ze launches. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "Every Ze patch is ported to VPP version 26, and that one version is used everywhere." | agrees | Targets VPP v26.06 `create_loopback` and verifies against the pinned `ze-vpp-deployment:latest` (v26.06) image. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "Every appliance image carries Ze's VPP, test images included, by one path and with no setting that leaves it out." | agrees | Does not touch appliance image assembly. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "nFPM stays the tool that assembles the package, the package follows Debian Policy, and the APT and DNF repository comes after the first release." | agrees | Does not touch DEB/RPM packaging. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "VPP is post-release. The first release ships the Linux kernel data plane and carries no VPP" | agrees | Lives in `plan/post-release/features/`, touches only `ze_vpp`-gated VPP backend code and VPP test infrastructure, and makes no first-release support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "Ze starts VPP only in a way that it controls: it spawns the process itself, which the appliance needs, or it drives a systemd unit" | agrees | Does not alter VPP launch or supervision control. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "Who starts VPP and which VPP runs are two questions. Ze controls how VPP runs and starts, and may delegate the starting to systemd." | agrees | Does not alter VPP binary acceptance or systemd delegation. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "On a Linux server the `ze` program carries Ze's VPP and the hashes of its files, so one file is deployed." | agrees | Does not alter Linux VPP distribution or extraction. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "Without Ze's own VPP, Ze refuses to run the VPP backend." | agrees | Does not add any fallback to non-Ze VPP or kernel backend. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "A DEB, an RPM and every other package carry the same single `ze` program, with VPP inside it" | agrees | Does not alter package layout. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "Ze does not work with a VPP that is not its own: it reports it and does not use it." | agrees | Does not alter VPP provenance checks. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "The time between two tries to start VPP doubles, up to a maximum that is not long." | agrees | Does not alter VPP start retry backoff. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "After a withdrawal for repeated crashes, the VPP-backed interfaces come up in Ze's model only when VPP has stayed up for a wait." | agrees | Does not alter post-withdrawal stabilization wait. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/test/deployment` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Extending `vpp-iface` deployment proof adds no new host kernel capability requirements. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/test/deployment` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | Does not touch ExaBGP 4.2 api-flow interop fixtures. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/test/deployment` | "Repair the scoped VPN helper startup race in spec #4." | agrees | Does not touch VPN interop helper fixtures. |
| `docs/features/interfaces.md` | Design decisions | `internal/plugins/iface/vpp` | "`ze init` claims every discovered device by default, including the ones another program owns." | agrees | Does not touch `ze init` device discovery. |
| `docs/features/interfaces.md` | Design decisions | `internal/plugins/iface/vpp` | "`ze init --confirm` takes only an explicit answer: `yes`, `y`, `no` or `n`." | agrees | Does not touch `ze init --confirm` prompting. |
| `docs/features/interfaces.md` | Design decisions | `internal/plugins/iface/vpp` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`; no `request interface` mutation command" | agrees | Adds no imperative `request interface` mutation command; default loopback MAC derivation runs automatically at creation and explicit overrides remain declarative via `dummy <name> { mac { address ... } }`. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/iface/vpp` | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | Adds no new engine operation or plugin authorization rule. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/iface/vpp` | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed network event losslessly" | agrees | Does not alter event-bus delivery semantics. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/iface/vpp` | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | Does not alter optional plugin boot lifecycle. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/iface/vpp` | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | Does not touch ExaBGP `AS_SET` origination grants. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | Keeps VPP loopback MAC derivation strictly inside the VPP backend; does not mix kernel-only features with VPP. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Does not alter data-plane mismatch verdicts. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Does not touch VPP firewall verification or YANG annotations. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | Preserves the existing `interface { backend vpp; }` selector and adds no new selector values or aliases. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration" | agrees | Does not touch BGP next-hop rewriting. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | Does not touch BGP export chains or policy statements. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | Does not touch BGP engine filter steps. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | Does not touch BGP export next-hop folding. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4" | agrees | Does not touch BGP policy next-hop addresses. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | Does not touch BGP route origination or forwarding. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head)" | agrees | Does not touch BGP implied-filter display. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Does not add any startup refusal; `deriveLoopbackMAC` is infallible and never blocks daemon start. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | Does not alter startup vs commit data-plane mismatch handling. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the interfaces, the firewall, the FIB, the RIB" | agrees | Does not weaken essential service boot requirements. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Does not add central mandatory-plugin lists or overrides. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Does not alter plugin boot failure handling. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above." | agrees | Preserves existing plugin failure handling and config apply ordering. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | Does not touch BGP reactor locking. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "The two reactor commands that write to a peer's session under the reactor lock `r.mu` (`sendRouteRefreshContext`, `SoftClearPeer`) choose their peers under the lock" | agrees | Does not touch BGP reactor commands. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | Does not touch BGP peer validation. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Does not touch BGP neighbor retry behavior. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Does not touch firewall schema or syntax. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | Does not touch MPLS FIB or RIB routing. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Does not touch authorization profiles. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | Does not touch BGP prefix lists or address groups. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "Ze accepts by default a second BGP session whose neighbor presents a router-id that another neighbor of the same AS already uses" | agrees | Does not touch BGP shared router-id handling. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused" | agrees | Does not touch policy route or rescue startup behavior. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/iface/vpp` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | Does not touch earlier-configuration rescue boot. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it" | agrees | Adds no new commands or subcommands; `show interface \| json` keeps its pipe form. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it, or deliver it somewhere" | agrees | Does not alter any pipe operation. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | Does not touch BGP graceful restart markers. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "In `\| text` and `\| table` output, a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | Does not alter CLI table rendering. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | Does not touch `show bgp` commands. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`; no `request interface` command" | agrees | Adds no `request interface` command; VPP loopback MAC derivation is automatic and overrides remain declarative in config. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay: they change the machine's state directly" | agrees | Leaves shell `ze interface` commands untouched and adds no CLI mutation commands. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "Each operational subject owns one rich, logically nested data tree. Its bare default prints what an operator needs with no pipe." | agrees | Keeps `show interface` data tree unchanged (only the reported loopback `mac` value becomes host-unique). |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "`\| status` and `\| summary` are standard pipe commands across subjects. Server-side indexed narrowing uses `\| limit <key> <value>`." | agrees | Does not alter pipe command vocabulary. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally." | agrees | Does not alter terminal rendering or structured JSON output. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | Introduces no operational answer maps. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | Does not touch `show bgp` peer rows. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "Uniform route payload shape and pipe lookup: every BGP route row, `\| best` included, is one row" | agrees | Does not touch BGP route rows. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "Every command that has `\| limit` keys declares one default selector" | agrees | Adds no commands or `\| limit` keys. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "When the one word typed after a command names a view that command registers" | agrees | Does not touch view-word dispatch. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "A word left over after a command's declared grammar, and after the view-word or default-selector rewrite, is refused by the dispatcher" | agrees | Does not touch command grammar dispatch. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "Every command declares, for each of its `\| limit` keys, the type of the key's value, and has its default key" | agrees | Adds no `\| limit` keys. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family as its type" | agrees | Does not touch BGP family limit keys. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | Adds no legacy command spelling shims. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | Adds no command views or child commands. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "A configured object whose name is the word of a child command, below a command that selects that object by its default `\| limit` key" | agrees | Does not alter `ValidateIfaceName` or child-command name warnings. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | Does not touch `show bgp rib` or `show rib`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "`\| limit` is pre-processing: it narrows the command's own data, in the daemon or the plugin, before the command answers." | agrees | Does not alter `\| limit` vs `\| where` pipeline ordering. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | Does not touch `show bgp peer`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | Does not touch `show bgp peer` payload shape. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "`show bgp \| summary` answers the BGP summary as the summary command of the other NOSes does" | agrees | Does not touch `show bgp \| summary`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "In `\| text` and `\| table`, the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | Does not touch `show bgp \| summary` state cells. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "A transition row of `show bgp peer \| history` names the configured peer in `name`, not `peer`" | agrees | Does not touch `show bgp peer \| history`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected (`kebab-case`)" | agrees | Adds no new operational JSON keys or CLI table headers. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "On `show bgp peer`, the default key is `name`. `show bgp peer Check` means `show bgp peer \| limit name Check`." | agrees | Does not touch `show bgp peer` selectors. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "The main session reads this as `show bgp peer \| limit ip 127.0.0.2`, matching one remote IPv4 or IPv6 address." | agrees | Does not touch `show bgp peer \| limit ip`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "On `show bgp peer`, `\| limit asn 65001` selects peers in remote AS 65001." | agrees | Does not touch `show bgp peer \| limit asn`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "On `show bgp peer`, `name` selects a configured name only. A remote address, list or address pattern belongs to `ip`." | agrees | Does not touch `show bgp peer` key semantics. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/test/cli` | "A named commit holds announcements through its own action, `request commit announce <name> peer <selector> text <update text>`." | agrees | Does not touch BGP announcement commits. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/test/cli` | "The proposed alarm defaults apply together. A missing relay grant stays visible while the device is offline." | agrees | Does not touch fleet UI alarm defaults. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/test/cli` | "Thomas chose the following rule for Resource high at reconnect." | agrees | Does not touch fleet UI resource alarms. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/test/cli` | "When a critical alarm becomes visible again after its cause clears, show its toast to an authorized viewer of the affected device." | agrees | Does not touch fleet UI alarm toasts. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/test/cli` | "For Force complete on a staged rollout" | agrees | Does not touch fleet staged rollouts. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/test/cli` | "The post-release device page offers the same authorized alarm rows as the device filter on the estate or group Alarms tab." | agrees | Does not touch fleet device Alarms tab. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/test/cli` | "Do not build the fleet interface in ze by default; build it in zem (and zem-demo), keeping ze_fleet_ui as an opt-in build tag" | agrees | Does not link or modify `ze_fleet_ui`. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Config apply / commit / CLI / RPC entry points that create a dummy interface under `interface { backend vpp; }`:
  - `applyConfigPass` Phase 1 (`internal/component/iface/config_apply.go`)
  - Incremental `add-interface` operation (`internal/component/iface/operation.go` `createInterfaceByType`)
  - Rollback recreation (`internal/component/iface/register_kind_dummy.go` `Recreate`)
  - Direct dispatch (`internal/component/iface/dispatch.go` `CreateDummy`, `internal/component/iface/cmd/manage.go` `handleCreateDummy`, `internal/component/iface/cli/create.go` `cmdCreateDummy`)
- Format at entry: logical interface `name string` (already validated by `iface.ValidateIfaceName`).

### Transformation Path
1. `vppBackendImpl.CreateDummy(name)` acquires `b.opMu`, calls `b.ensureChannel()`, and checks `b.names.lookupIndex(name)`. If present (already created in this run or adopted from a `"ze:<name>"` tag by `populateNameMap`), it returns `iface.ErrInterfaceExists` immediately without modifying the existing MAC.
2. Otherwise, `b.resolveMachineIDLocked()` checks the cached `b.machineID` on `backendState`. On first miss, it invokes `b.machineIDFn()` (defaulting to `identity.Resolve(statestore.Store())`). If the returned string is non-empty, it caches it in `b.machineID` so subsequent creates across the backend and all `OpenCommitView` handles reuse it without re-reading zefs or `/etc/machine-id`.
3. `deriveLoopbackMAC(machineID, name)` hashes `"ze:vpp:loopback-mac:v1\x00" + machineID + "\x00" + name` with `crypto/sha256`, copies the first 6 bytes into `ethernet_types.MacAddress`, and applies `mac[0] = (mac[0] | 0x02) &^ 0x01` (locally-administered, unicast, guaranteed non-zero).
4. `CreateDummy` sends `&interfaces.CreateLoopback{MacAddress: mac}` over GoVPP (`b.ch`), validates `reply.Retval == 0`, records `(name, reply.SwIfIndex, name)` in `b.names`, and runs `b.finishCreateLocked(name, iface.TypeDummy, reply.SwIfIndex)` (tags `"ze:<name>"`, scrubs residual input features, emits `(interface, created)`).
5. In `applyConfigPass` Phase 1, `hostSides.own(e.Name)` (`EnsureHostSide`) immediately pairs the loopback with a Linux LCP TAP; VPP's `lcp_itf_pair_create` copies the derived MAC onto the TAP.
6. In `applyConfigPass` Phase 2, if the operator configured `mac { address <override>; }`, `b.GetMACAddress(device)` returns the derived MAC, `recordOriginalMACBeforeOverride` persists it in `meta/iface/original-mac`, and `b.SetMACAddress(device, e.MACAddress)` sends `SwInterfaceSetMacAddress`. If the operator later removes `mac { address }`, `restoreRemovedMACAddresses` reads `meta/iface/original-mac` and restores the derived MAC via `b.SetMACAddress`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `internal/component/iface` ↔ `internal/plugins/iface/vpp` | Existing `iface.Backend.CreateDummy(name string) error` and `DeviceCreator.CreateDummy(name string) error` (unchanged) | Yes |
| `internal/plugins/iface/vpp` ↔ `internal/core/identity` + `internal/core/statestore` | Direct Go call to leaf core packages (`identity.Resolve(statestore.Store())`) inside lazy helper, never in `init()` | Yes |
| `internal/plugins/iface/vpp` ↔ VPP daemon (or `le test vpp stub`) | GoVPP binary API over Unix socket (`create_loopback`, `sw_interface_set_mac_address`, `sw_interface_dump`) | Yes |

### Changed-Wire Census

**Search evidence:** Ran `rg -n "derivedHardwareAddress|CreateLoopback|create_loopback|SwInterfaceSetMacAddress|sw_interface_set_mac_address" internal/ pkg/ cmd/ test/`. Positive controls confirmed: `internal/plugins/iface/vpp/ifacevpp.go` (`CreateDummy`), `internal/plugins/iface/vpp/query.go` (`SetMACAddress`), `internal/test/cli/cmd_vpp_stub_interfaces.go` (`vppStubInterfaceTable.mutate`), `internal/plugins/container/network/name.go` (`derivedHardwareAddress`), and `internal/test/fixture/plugin_fixture_16_vpp.go` (`vppMsgCreateLoopback`). No shell, Python, or external-language carriers encode or decode either binary-API message in this repository.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| VPP binary API `create_loopback` (`interfaces.CreateLoopback`) | writer | `internal/plugins/iface/vpp/ifacevpp.go` `vppBackendImpl.CreateDummy` | Sends `&interfaces.CreateLoopback{}` with all-zero `MacAddress` | Change: populate `MacAddress` with `deriveLoopbackMAC(machineID, name)` (non-zero, locally-administered unicast); wire message layout unchanged |
| VPP binary API `create_loopback` (`interfaces.CreateLoopback`) | reader | Upstream VPP v26.06 `src/vnet/interface_api.c` `vl_api_create_loopback_t_handler` -> `src/vnet/ethernet/interface.c` `vnet_create_loopback_interface` | Verified in `docs/research/vpp-deployment-reference.md` `## Facts`: copies any non-zero `mac_address` verbatim | Preserve: wire-compatible; proven live in `internal/le/test/deployment` `vpp-iface` |
| VPP binary API `create_loopback` (`interfaces.CreateLoopback`) | reader | `internal/test/cli/cmd_vpp_stub_interfaces.go` `vppStubInterfaceTable.mutate` (`case "create_loopback"`) | Unmarshals `request.MacAddress`, copies non-zero MAC into `details.L2Address`, falls back to `de:ad:00:00:00:<index-1>` only when zero, logs `mac_address` | Preserve: already supports non-zero `MacAddress` and logs it to JSONL |
| VPP binary API `create_loopback` (`interfaces.CreateLoopback`) | reader | `internal/test/fixture/plugin_fixture_16_vpp.go`, `internal/test/fixture/vpp_fixture_firewall_wait_drivers.go`, `internal/test/fixture/vpp_fixture_firewall_wait_fault_drivers.go`, `internal/test/fixture/vpp_fixture_firewall_wait_log.go`, `internal/test/fixture/vpp_fixture_wedged.go`, `internal/test/fixture/misc_fixture_vpp_shutdown.go` | Read JSONL `msg == "create_loopback"` and `fields["sw_if_index"]` from stub log | Preserve: none assert all-zero `mac_address`; existing tests continue passing |
| VPP binary API `sw_interface_set_mac_address` (`interfaces.SwInterfaceSetMacAddress`) | writer | `internal/plugins/iface/vpp/query.go` `vppBackendImpl.SetMACAddress` | Parses EUI-48 MAC, resolves verified `sw_if_index`, sends `interfaces.SwInterfaceSetMacAddress` | Preserve: unchanged wire format and validation |
| VPP binary API `sw_interface_set_mac_address` (`interfaces.SwInterfaceSetMacAddress`) | reader | Upstream VPP v26.06 `src/vnet/interface_api.c` `vl_api_sw_interface_set_mac_address_t_handler` -> `src/vnet/interface.c` `vnet_hw_interface_change_mac_address_helper` -> `src/vnet/ethernet/interface.c` `simulated_ethernet_mac_change` / `ethernet_mac_change` | Verified in `docs/research/vpp-deployment-reference.md` `## Facts`: returns `VNET_API_ERROR_INVALID_SW_IF_INDEX` for unknown `sw_if_index`, maps driver/no-`hw_address` errors to `VNET_API_ERROR_UNIMPLEMENTED`, and on loopbacks updates L2FIB and copies the 6-byte `mac_address` verbatim without checking unicast or locally-administered bits | Preserve: external VPP binary API contract |
| VPP binary API `sw_interface_set_mac_address` (`interfaces.SwInterfaceSetMacAddress`) | reader | `internal/test/cli/cmd_vpp_stub.go` `vppStubState.handle` and `internal/test/cli/cmd_vpp_stub_interfaces.go` `vppStubInterfaceTable.mutate` | Currently hits `default: errVPPStubUnhandled`, answering retval 0 without updating `details.L2Address` or logging `mac_address` | Change: add explicit handler validating body length, rejecting unknown `sw_if_index` with `INVALID_SW_IF_INDEX`, copying `MacAddress` into `details.L2Address` verbatim, and logging `sw_if_index` + `mac_address` |

### Integration Points
- `backendState` (`internal/plugins/iface/vpp/ifacevpp.go`) - holds `machineIDFn func() string` (defaulting to `func() string { return identity.Resolve(statestore.Store()) }` in `newVPPBackend` and lazily when nil on struct literals) and `machineID string` (guarded by `opMu`, which `CreateDummy` already holds; also reachable from `OpenCommitView` handles because views share `*backendState`).
- `vppBackendImpl.CreateDummy` (`internal/plugins/iface/vpp/ifacevpp.go`) - calls `b.resolveMachineIDLocked()` and `deriveLoopbackMAC(machineID, name)` to populate `CreateLoopback.MacAddress`.
- `vppBackendImpl.GetMACAddress` and `vppBackendImpl.SetMACAddress` (`internal/plugins/iface/vpp/query.go`) - fix stale doc comments.
- `vppStubState.handle` (`internal/test/cli/cmd_vpp_stub.go`) and `vppStubInterfaceTable.mutate` (`internal/test/cli/cmd_vpp_stub_interfaces.go`) - add `sw_interface_set_mac_address` handling.
- `vppScenarios` (`internal/le/test/deployment/vppifacescenarios.go`) - verify derived loopback MAC (not `de:ad:00:00:00:00`, locally-administered unicast, matching LCP TAP MAC) on real VPP v26.06.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Derivation runs inside `vppBackendImpl.CreateDummy`, feeding `CreateLoopback` directly before `EnsureHostSide` and Phase 2 `SetMACAddress` |
| No unintended coupling (components stay isolated) | Yes | Only `internal/plugins/iface/vpp` imports leaf core packages `internal/core/identity` and `internal/core/statestore`; no cross-plugin import of `container/network` and no VPP knowledge added to `internal/component/iface` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `identity.Resolve`, `statestore.Store`, `meta/iface/original-mac` restore, and the existing `iface.Backend` seam; mirrors `container/network`'s 6-line SHA-256 + IEEE 802 mask idiom without violating plugin ownership (`module-tiers.md`) |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Not on a packet hot path; control-plane loopback creation runs once per dummy interface with stack-allocated `[32]byte` SHA-256 sum and `[6]byte` `ethernet_types.MacAddress` |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | No new commands, views, families, or core switches added; `"vpp"` backend remains registered via `iface.RegisterBackend` in `internal/plugins/iface/vpp/register.go` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Introduces no new config leaf, CLI verb, or interface kind; searched `internal/component/iface/` (`rg CreateDummy`) and `internal/plugins/iface/vpp/` (`rg CreateLoopback`); `internal/test/cli/cmd_vpp_stub.go` dispatches binary-API message names in its existing switch (adding `"sw_interface_set_mac_address"` beside `"sw_interface_set_flags"`), and `internal/le/test/deployment/vppifacescenarios.go` derives `VPPInterfaceFeatures()` from `vppScenarios` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | VPP v26.06 `create_loopback` copies any non-zero `mac_address` verbatim onto the new loopback interface and does not overwrite it with `de:ad:00:00:00:<n>` | `docs/research/vpp-deployment-reference.md` `## Facts` (read from VPP v26.06 `vnet_create_loopback_interface` at pinned commit `c3200b88dc46`) | Loopbacks would ignore `MacAddress` and require a follow-up `SwInterfaceSetMacAddress` call | Real-VPP deployment proof in `internal/le/test/deployment` (`vpp-iface`) | confirmed |
| A-2 | VPP v26.06 `lcp_itf_pair_create` copies the loopback's MAC address onto the Linux TAP created by `EnsureHostSide` | `docs/research/vpp-deployment-reference.md` `## Facts` (read from VPP v26.06 `lcp_itf_pair_create`) | Linux TAP would keep a separate random MAC instead of matching the loopback | Real-VPP deployment proof (`lcp-pair` / `loopback-mac` in `internal/le/test/deployment`) comparing VPP loopback MAC and Linux TAP MAC | confirmed |
| A-3 | `statestore.SetStore` has already run before the first `vppBackendImpl.CreateDummy` during daemon boot, so lazy `identity.Resolve(statestore.Store())` reads/persists `meta/instance/machine-id` | `internal/core/statestore/statestore.go` (`SetStore`/`Store`) and `cmd/ze/hub/main.go` startup ordering | `identity.Resolve(nil)` would skip zefs persistence and fall back to `/etc/machine-id` or hostname | Functional `.ci` test (`test/vpp/vpp-loopback-mac.ci`) seeding `meta/instance/machine-id` into the DUT store and verifying the exact derived MAC | confirmed |
| A-4 | Existing `internal/plugins/iface/vpp` and `internal/test/fixture` tests do not assert an all-zero `MacAddress` in `CreateLoopback` | `rg -n "CreateLoopback\|create_loopback" internal/ test/` checked every occurrence | Existing unit or functional tests would fail when `MacAddress` becomes non-zero | Scoped package tests (`internal/plugins/iface/vpp`, `internal/test/cli`) and `test/plugin/vpp-loopback-reapply.ci`, `test/plugin/vpp-loopback-reload-create.ci` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Calling `identity.Resolve(statestore.Store())` in `init()` or `newVPPBackend()` before `statestore.SetStore` would bypass zefs `meta/instance/machine-id` | Functional test with seeded zefs `meta/instance/machine-id` produces host `/etc/machine-id` MAC instead of seeded MAC | Resolve lazily inside `CreateDummy` on first call; cache only the first non-empty result; cover with unit test `TestCreateDummyResolvesMachineIDLazilyAndCaches` |
| R-2 | Direct struct construction `&vppBackendImpl{backendState: &backendState{...}}` in unit tests leaves `machineIDFn == nil` | Nil-function panic in existing `internal/plugins/iface/vpp` tests | Treat `b.machineIDFn == nil` as defaulting to `identity.Resolve(statestore.Store())` inside `resolveMachineIDLocked`, matching `recordDeleter`'s lazy-nil pattern |
| R-3 | Commit views created by `OpenCommitView` could re-resolve `machineID` or miss an injected `machineIDFn` if fields lived on `vppBackendImpl` instead of `backendState` | View test sees different or uncached machine ID | Store `machineIDFn` and `machineID` on `backendState` (shared by the backend and every commit view) under `opMu` |
| R-4 | Upgrade/reconnect against a running VPP holding existing `"ze:<name>"` loopbacks could churn L2 MACs if `CreateDummy` overwrote MACs on existing interfaces | Live ARP/BVI disruption on reconnect | Keep the `b.names.lookupIndex(name)` -> `iface.ErrInterfaceExists` check ahead of derivation and `CreateLoopback`, so adopted loopbacks retain their existing MAC |
| R-5 | `le test vpp stub` silently accepting `sw_interface_set_mac_address` via `errVPPStubUnhandled` (or skipping `sw_if_index` / body-length checks) would leave `details.L2Address` stale and make MAC override/restore tests vacuous | `sw_interface_dump` still returns the pre-override MAC after `SetMACAddress`, or an unknown `sw_if_index` returns retval 0 | Handle `sw_interface_set_mac_address` explicitly in `vppStubInterfaceTable.mutate`: validate `len(body) >= request.Size()`, return `api.INVALID_SW_IF_INDEX` when `sw_if_index` is absent, update `details.L2Address` verbatim, and log `sw_if_index` + `mac_address` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Only VPP `dummy` (loopback) MAC assignment under post-release `interface { backend vpp; }`. A wrong bit mask could produce a multicast MAC (which VPP would copy verbatim, breaking unicast forwarding/ARP); a wrong lock or nil deref could fail dummy creation. Kernel backend and non-VPP routers are untouched. |
| How is it reverted? | Single commit revert; no YANG schema or persistent zefs key format changes. |
| Who else touches this path? | `internal/component/iface` (calls `CreateDummy`, `GetMACAddress`, `SetMACAddress` through `Backend`), `internal/plugins/iface/vpp` (LCP pair creation and kept-interface adoption), `internal/test/cli` (VPP stub), `internal/le/test/deployment` (`vpp-iface` deployment proof). |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `interface { backend vpp; dummy lo0 { } }` daemon startup via `applyConfigPass` | → | `vppBackendImpl.CreateDummy` -> `resolveMachineIDLocked` -> `deriveLoopbackMAC` -> `CreateLoopback{MacAddress}` | `test/vpp/vpp-loopback-mac.ci` |
| `interface { backend vpp; dummy lo1 { mac { address <mac>; } } }` override and SIGHUP removal | → | `applyConfigPass` Phase 2 `recordOriginalMACBeforeOverride` + `SetMACAddress` -> `restoreRemovedMACAddresses` -> `vppStubInterfaceTable.mutate("sw_interface_set_mac_address")` | `test/vpp/vpp-loopback-mac.ci` |
| `ze` against real VPP v26.06 with `dummy` + LCP enabled | → | `vppBackendImpl.CreateDummy` -> VPP `vnet_create_loopback_interface` -> `lcp_itf_pair_create` | `internal/le/test/deployment` `vpp-iface` (`loopback-mac` / `lcp-pair`) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `vppBackendImpl.CreateDummy("lo0")` on a backend with machine ID `"node-a"` | Sends `interfaces.CreateLoopback` with `MacAddress` equal to `SHA-256("ze:vpp:loopback-mac:v1\x00node-a\x00lo0")[:6]` masked with `(b0 \| 0x02) &^ 0x01`: locally-administered bit (`0x02`) is 1, multicast bit (`0x01`) is 0, non-zero, and distinct from `de:ad:00:00:00:00` | None: every newly created VPP loopback must carry its derived locally-administered unicast MAC |
| AC-2 | Two backends with different machine IDs (`"node-a"` vs `"node-b"`) both create `"lo0"`; one backend creates `"lo0"` and `"lo1"`; one backend creates with `(id="ab", name="c")` vs `(id="a", name="bc")`; one backend recreates `"lo0"` after deletion | Distinct `(machineID, name)` pairs produce distinct MACs (including NUL-separated boundary pairs), and recreating `"lo0"` with the same `machineID` produces the exact same MAC | Theoretical 46-bit SHA-256 truncation collision across random inputs (negligible, matching `container/network` `derivedHardwareAddress`) |
| AC-3 | `newVPPBackend()` is constructed and `CreateDummy` is called multiple times (including across an `OpenCommitView` handle), plus a test where `machineIDFn` returns `""` once then `"node-a"` | `newVPPBackend()` invokes `machineIDFn` zero times; first `CreateDummy` returning non-empty `"node-a"` caches it on `backendState` so subsequent calls (including via `OpenCommitView`) invoke `machineIDFn` zero additional times; an empty return `""` is not cached so a subsequent call invokes `machineIDFn` again and still produces a valid non-zero LAA unicast MAC | Empty `machineID` still yields a valid non-zero LAA unicast MAC rather than failing dummy creation, because `identity.Resolve` itself never returns empty in normal operation |
| AC-4 | `applyConfigPass` creates `dummy lo0` on `vpp` backend with LCP enabled, or `add-interface` / rollback `Recreate` creates a dummy | `iface.Backend` and `iface.DeviceCreator` signatures stay `CreateDummy(name string) error`; `CreateLoopback` carries the derived MAC before `EnsureHostSide` creates the LCP TAP, so the loopback and its TAP both receive the derived MAC | None: all dummy creation paths go through `CreateDummy` |
| AC-5 | `dummy lo1 { mac { address 02:aa:bb:cc:dd:ee; } }` applied on `vpp` backend, then reloaded with `mac { address }` removed | Initial apply creates `lo1` with its derived MAC, snapshots that derived MAC into `meta/iface/original-mac`, and overrides it to `02:aa:bb:cc:dd:ee` via `SwInterfaceSetMacAddress`; reload removing `mac { address }` restores the derived MAC via `SwInterfaceSetMacAddress` and `show interface` reports the derived MAC | Existing boot-scoped `meta/iface/original-mac` semantics (reset on kernel reboot) are unchanged by design (`docs/architecture/zefs-format.md`) |
| AC-6 | Pre-existing `"ze:lo0"` loopback with MAC `de:ad:00:00:00:00` adopted by `populateNameMap`, followed by `CreateDummy("lo0")` | `CreateDummy("lo0")` returns `iface.ErrInterfaceExists` and sends neither `CreateLoopback` nor `SwInterfaceSetMacAddress`; the adopted loopback retains `de:ad:00:00:00:00` | Pre-existing loopbacks keep their prior MAC until deleted and recreated so upgrades do not cause live L2/ARP churn |
| AC-7 | `le test vpp stub` receives `sw_interface_set_mac_address` for (a) an existing loopback with a 6-byte `mac_address`, (b) an unknown `sw_if_index`, and (c) a truncated request body | (a) returns retval 0, logs `sw_if_index` and `mac_address`, and subsequent `sw_interface_dump` reports the updated `L2Address` verbatim; (b) returns `INVALID_SW_IF_INDEX` and leaves other interfaces unchanged; (c) returns a decode error before unmarshaling | Matches verified VPP v26.06 loopback behavior (`VALIDATE_SW_IF_INDEX` + verbatim 6-byte copy in `simulated_ethernet_mac_change` without unicast/LAA checks); Ze's `mac-address` YANG validator checks 6-octet hex syntax only (not multicast/broadcast/zero, and changing YANG MAC validation across all interface kinds is out of scope here), while this spec guarantees unicast locally-administered non-zero bits on Ze's derived loopback MACs |
| AC-8 | End-to-end `.ci` test `test/vpp/vpp-loopback-mac.ci` with seeded `meta/instance/machine-id` against `le test vpp stub`, and real-VPP `vpp-iface` deployment proof in `internal/le/test/deployment` | `.ci` test observes the exact derived MAC in `create_loopback` and `show interface \| json`, observes explicit `02:aa:bb:cc:dd:ee` after override, and observes restoration to the derived MAC after SIGHUP reload removes `mac { address }`; real-VPP deployment proof observes the derived locally-administered unicast MAC (not `de:ad:00:00:00:00`) on both the VPP loopback (`show hardware-interfaces`) and its Linux LCP TAP | Real-VPP deployment proof runs in the `ze-vpp-deployment:latest` Docker lab (Linux/Docker), while `.ci` runs on Linux with `le test vpp stub` |
| AC-9 | Inspection of `GetMACAddress` and `SetMACAddress` doc comments in `internal/plugins/iface/vpp/query.go` | `GetMACAddress` comment accurately states that Ethernet and loopback interfaces report their L2 MAC address while L3-only interfaces without an L2 address report `"00:00:00:00:00:00"`; `SetMACAddress` comment removes the inaccurate claim that VPP rejects multicast/broadcast MACs and describes the verified VPP v26.06 behavior | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures `interface { backend vpp; dummy lo0 { } }` on two different routers | `applyConfigPass` -> `vppBackendImpl.CreateDummy("lo0")` -> `identity.Resolve(statestore.Store())` -> `deriveLoopbackMAC` -> `CreateLoopback{MacAddress}` -> `EnsureHostSide` (LCP TAP inherits MAC) | `test/vpp/vpp-loopback-mac.ci` and `internal/le/test/deployment` `vpp-iface` |
| 2 | Overrides a VPP dummy's MAC via `dummy lo1 { mac { address 02:aa:bb:cc:dd:ee; } }` and later removes `mac { address }` | `applyConfigPass` Phase 1 `CreateDummy` (derived MAC) -> Phase 2 `recordOriginalMACBeforeOverride` + `SetMACAddress` -> SIGHUP reload -> `restoreRemovedMACAddresses` -> `SetMACAddress` (derived MAC) | `test/vpp/vpp-loopback-mac.ci` |
| 3 | Reconnects or upgrades Ze beside a running VPP holding `"ze:lo0"` | `populateNameMap` adopts `"ze:lo0"` -> `CreateDummy("lo0")` returns `iface.ErrInterfaceExists` -> existing MAC stays untouched | `TestCreateDummyAdoptedKeptLoopbackPreservesMAC` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestDeriveLoopbackMACProperties` (`internal/plugins/iface/vpp`) | Determinism, IEEE 802 locally-administered bit set (`& 0x02 != 0`), unicast bit clear (`& 0x01 == 0`), non-zero, distinct across machine IDs, distinct across names, NUL-separator anti-collision (`("ab","c")` vs `("a","bc")`), distinct from `de:ad:00:00:00:00` | PASS (`51a6454277`) |
| `TestCreateDummySendsDerivedMAC` (`internal/plugins/iface/vpp`) | `CreateDummy("lo0")` sends `CreateLoopback` with exact `deriveLoopbackMAC(machineID, "lo0")` bytes | PASS (`51a6454277`) |
| `TestCreateDummyResolvesMachineIDLazilyAndCaches` (`internal/plugins/iface/vpp`) | `newVPPBackend()` does not call `machineIDFn`; first non-empty call caches on `backendState` across repeated calls and `OpenCommitView`; empty return is not cached and still emits valid non-zero LAA unicast MAC | PASS (`51a6454277`) |
| `TestCreateDummyAdoptedKeptLoopbackPreservesMAC` (`internal/plugins/iface/vpp`) | Pre-existing `"ze:lo0"` loopback adopted by `populateNameMap` returns `iface.ErrInterfaceExists` from `CreateDummy` without sending `CreateLoopback` or `SwInterfaceSetMacAddress` | PASS (`51a6454277`) |
| `TestVPPStubSetMACAddress` (`internal/test/cli`) | `sw_interface_set_mac_address` updates `details.L2Address` verbatim as returned by `sw_interface_dump`, logs `sw_if_index` + `mac_address`, rejects unknown `sw_if_index` with `INVALID_SW_IF_INDEX`, and rejects short body | PASS (`6657c04612`) |

### Boundary Tests (numeric inputs)
N-A: This change introduces no new numeric configuration parameters or range-bounded inputs; MAC derivation always operates on a fixed 6-byte SHA-256 prefix with constant IEEE 802 bit mask `(b0 | 0x02) &^ 0x01`, and `sw_interface_set_mac_address` validates the fixed 10-byte request length (`SwIfIndex` 4 bytes + `MacAddress` 6 bytes).

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `vpp-loopback-mac` | `test/vpp/vpp-loopback-mac.ci` | Seeds `meta/instance/machine-id` in DUT store, starts `le test vpp stub` and `ze` with `dummy lo0` (default MAC) and `dummy lo1` (explicit `mac { address 02:aa:bb:cc:dd:ee; }`), asserts `create_loopback` and `show interface \| json` report exact derived MAC on `lo0` and explicit override on `lo1`, reloads via SIGHUP removing `mac { address }` on `lo1`, and asserts `sw_interface_set_mac_address` and `show interface \| json` restore `lo1` to its exact derived MAC | PASS (`22534579f9`, 80/80 stress-repro + 25/25 `test/vpp`) |

### Interop Tests (Scope: protocol)
Scope is `plugin` (not wire protocol), and real-VPP integration proof is covered by extending `vpp-iface` (`internal/le/test/deployment/vppifacescenarios.go`) against `ze-vpp-deployment:latest` (`vpp v26.06-release`), asserting that a Ze-created VPP dummy carries a non-`de:ad:00:00:00:00` locally-administered unicast MAC on both the VPP loopback (`show hardware-interfaces`) and its Linux LCP TAP.

## Subsystems changed
- `internal/plugins/iface/vpp` - Derive deterministic locally-administered unicast MAC from `(machineID, name)` in `vppBackendImpl.CreateDummy`, lazily resolve and cache `machineID` on `backendState`, update stale `GetMACAddress` and `SetMACAddress` doc comments, and add unit tests.
- `internal/test/cli` - Add `sw_interface_set_mac_address` handling to `le test vpp stub` (`vppStubState.handle` and `vppStubInterfaceTable.mutate`) and add stub unit tests.
- `internal/le/test/deployment` - Extend `vpp-iface` deployment proof to verify the derived loopback MAC on real VPP v26.06 and on its paired Linux LCP TAP.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | Uses existing `dummy` and `mac { address }` leaves in `internal/component/iface/yang/ze-iface-conf.yang` |
| YANG validation constraints | No | Existing `zt:mac-address` and `mac-address` validator already govern explicit overrides |
| YANG custom validators | No | No new config leaves |
| CLI commands/flags | No | Existing `show interface` already prints loopback `mac` |
| CLI grammar (keyword before value) | No | No new CLI commands or flags |
| Editor autocomplete | No | No new config leaves |
| Functional test for new RPC/API | Yes | `test/vpp/vpp-loopback-mac.ci` exercises daemon config apply, `show interface \| json`, SIGHUP reload, and `le test vpp stub` end to end |
| Pipe completeness | No | No new commands; existing `show interface` already supports pipes |
| Env var registration | No | No new environment variables |
| Doctor check for runtime dependencies | No | No new file path, socket, service, kernel module, or binary; `identity.Resolve` already uses `meta/instance/machine-id` and `/etc/machine-id` (already checked by `system-readiness`) |
| Doctor code per problem class | No | `deriveLoopbackMAC` is pure and infallible; `CreateLoopback` and `SetMACAddress` keep existing VPP error handling |
| Prometheus counters/metrics | No | No new counters or gauges |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not a BGP address family change |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | VPP is post-release (`features/interfaces.md` and `docs/features/interfaces.md` remain unchanged in maturity level); no new feature ID |
| 2 | Config syntax changed? | No | No config syntax change |
| 3 | CLI command added/changed? | No | No CLI command change |
| 4 | API/RPC added/changed? | No | No API/RPC change |
| 5 | Plugin added/changed? | No | Existing `iface-vpp` backend only |
| 6 | Has a user guide page? | No | `docs/guide/vpp.md` has no claim about default loopback MACs (verified via `rg`) |
| 7 | Wire format changed? | No | VPP binary-API `create_loopback` field already exists; only its value changes from zero to derived MAC |
| 8 | Plugin SDK/protocol changed? | No | No `pkg/` or plugin RPC changes |
| 9 | RFC behavior implemented, changed, or newly proven? | No | IEEE 802 locally-administered unicast bit mask only, no IETF RFC |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md` updated in `22534579f9` (VPP suite section) to document `sw_interface_set_mac_address` in the VPP stub inventory and `test/vpp/vpp-loopback-mac.ci` with source and test anchors |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Verified `docs/comparison.md` and `website/compare/nos/interfaces.md` do not mention VPP loopback default MACs |
| 12 | Internal architecture changed? | Yes | `docs/research/vpp-deployment-reference.md` updated in Commit A (`## Facts` VPP v26.06 `create_loopback` row) with live-measured real VPP v26.06 evidence from `ZE_VPP_IFACE_SCENARIO=lcp-pair ./le test deployment vpp-iface` (`22534579f9`) and `internal/le/test/deployment/vppifacelcp.go`, `proveLCPPair` source citation |
| 13 | Route metadata keys added/changed? | No | No route metadata keys |
| 14 | Prometheus counters added/changed? | No | No metrics |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No registry additions |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Checked via `rg "source: internal/plugins/iface/vpp\|source: internal/test/cli/cmd_vpp_stub\|source: internal/le/test/deployment/vppiface" docs/ features/ website/ ai/` (and verify with `./le spec citation anchors`): `docs/research/vpp-deployment-reference.md` (`query.go` `detailsByName`, `host_side.go` `EnsureHostSide`), `docs/guide/ospf.md` (`query.go` `LinkSpeedDuplex`), `docs/architecture/testing/interop.md` (`vppiface*.go`) — none make stale claims about `CreateDummy` or `GetMACAddress`; `docs/features/interfaces.md` (`CreateDummy` -> `real (CreateLoopback)`) remains accurate |
| 17 | Existing docs show config/CLI/API examples for this area? | No | Existing `dummy` examples in `docs/guide/configuration.md` and `docs/guide/vpp.md` remain valid |

### Public Pages (BLOCKING when an operator sees the change)
Operators on post-release VPP see a deterministic, host-unique locally-administered MAC instead of VPP's `de:ad:00:00:00:<n>` default on newly created `dummy` interfaces (and their LCP TAPs).

| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `none: rg -n "loopback\|dummy\|CreateDummy\|CreateLoopback\|MAC" features/` | `features/interfaces.md` owns `internal/plugins/iface` (checked against `docs/features/interfaces.md` and `docs/guide/pppoe.md`); no feature page claims VPP loopbacks use `de:ad:00:00:00:<n>` or zero MAC | - |
| User documentation (`docs/guide/`, `docs/features/`, `docs/research/`) | `docs/research/vpp-deployment-reference.md` (published at `architecture/vpp-deployment`), `docs/functional-tests.md` | Updated `docs/research/vpp-deployment-reference.md` `## Facts` with live VPP v26.06 measurement (Commit A) and `docs/functional-tests.md` VPP stub & `vpp-loopback-mac.ci` description (`22534579f9`); checked `docs/features/interfaces.md`, `docs/guide/pppoe.md`, and `docs/guide/vpp.md` and confirmed accurate | Phase 2, Phase 3, Commit A |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: rg -n "loopback\|dummy\|CreateDummy\|CreateLoopback\|MAC" website/ --glob '!website/blog/**' --glob '!website/changes/**' --glob '!website/data/**'` | No website-only page discusses VPP loopback default MACs | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos/interfaces.md`) | `none: rg -n "loopback.*mac\|dummy.*mac\|CreateLoopback\|de:ad" docs/comparison.md website/compare/` | `website/compare/nos/interfaces.md` (read in full) describes Ze's interface backend abstraction without claiming VPP loopback default MAC behavior | - |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `mock-servers.md`, `testing.md` (follow `docs/functional-tests.md`, from `./le doc pages list spec vpp-loopback-mac`) | Carry into closure report for next wiki sync | wiki sync |

## Design presentation

### What changes

When Ze creates a `dummy` interface on the `vpp` backend, `vppBackendImpl.CreateDummy` now derives a deterministic, host-unique, locally-administered unicast MAC address from Ze's persistent machine identity (`identity.Resolve(statestore.Store())`) and the configured interface name (`SHA-256("ze:vpp:loopback-mac:v1\x00" + machineID + "\x00" + name)[:6]` with IEEE 802 first-octet mask `(b0 | 0x02) &^ 0x01`), and passes it in `CreateLoopback.MacAddress`. Two routers creating `dummy lo0` therefore receive distinct MACs immediately on creation (preventing L2FIB MAC-move violations when bridged as a BVI and giving each Linux LCP TAP a host-unique MAC), while a single router gets the same MAC for `lo0` across recreates and reboots. Explicit `dummy <name> { mac { address ... } }` overrides continue to work in Phase 2 and restore back to the derived MAC via `meta/iface/original-mac` when removed; pre-existing `"ze:<name>"` loopbacks adopted at reconnect or upgrade keep their existing MAC with zero L2 churn.

### Before and after

1. **Creating `dummy lo0` on two VPP routers without an explicit `mac { address }` leaf**
   - Operator configuration on both router A (`machine-id = node-a`) and router B (`machine-id = node-b`):
     `interface { backend vpp; dummy lo0 { unit 0 { ipv4 { address [ 10.99.0.1/32 ]; } } } }`
   - Before: Ze sends `CreateLoopback{MacAddress: 00:00:00:00:00:00}` on both routers. VPP assigns `de:ad:00:00:00:00` to `loop0` (and copies `de:ad:00:00:00:00` to the Linux LCP TAP `lo0`) on both router A and router B, causing MAC collision when bridged as a BVI.
   - After: Ze sends `CreateLoopback{MacAddress: <derived(node-a, lo0)>}` on router A and `CreateLoopback{MacAddress: <derived(node-b, lo0)>}` on router B. Each router gets a distinct, deterministic, locally-administered unicast MAC on both the VPP loopback and its Linux LCP TAP.

2. **Explicit MAC override and removal on a VPP dummy**
   - Operator sets `dummy lo1 { mac { address 02:aa:bb:cc:dd:ee; } }`, commits, and later deletes `mac { address }` and commits.
   - Before: Initial `lo1` gets `de:ad:00:00:00:01`; Phase 2 snapshots `de:ad:00:00:00:01` in `meta/iface/original-mac`, sets `02:aa:bb:cc:dd:ee`, and restores `de:ad:00:00:00:01` on removal. In addition, `le test vpp stub` ignored `sw_interface_set_mac_address`, so no `.ci` test verified VPP MAC overrides end to end.
   - After: Initial `lo1` gets `<derived(machineID, lo1)>`; Phase 2 snapshots that derived MAC in `meta/iface/original-mac`, applies `02:aa:bb:cc:dd:ee`, and restores `<derived(machineID, lo1)>` on removal. `le test vpp stub` updates `details.L2Address` on `sw_interface_set_mac_address`, and `test/vpp/vpp-loopback-mac.ci` proves the full lifecycle end to end.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Extend `iface.Backend.CreateDummy(name, mac string)` / `DeviceCreator` to pass configured MAC at create time | Widens `Backend` and `DeviceCreator` across both kernel and VPP backends and all mocks/fakes when VPP `CreateDummy` alone needs a default MAC, and would bypass Phase 2's uniform `meta/iface/original-mac` snapshot-and-restore path so removing `mac { address }` would fail to restore the derived MAC |
| Let VPP create `de:ad:00:00:00:<n>` and immediately call `SetMACAddress` afterwards | Adds an extra binary-API round-trip per loopback and leaves a window where VPP allocates `de:ad:00:00:00:<n>` before the update (and requires rollback if `SetMACAddress` fails) when `CreateLoopback` already accepts `MacAddress` atomically |
| Generate a random MAC (`crypto/rand`) per `CreateDummy` call | Changes the loopback MAC on every VPP restart or interface recreate, breaking ARP caches and deterministic troubleshooting; SHA-256 over `(machineID, name)` is host-unique AND deterministic across restarts |
| Import `derivedHardwareAddress` from `internal/plugins/container/network` | Violates `docs/architecture/module-tiers.md` plugin import ownership (one edge plugin may not import another plugin's implementation) and would couple `iface/vpp` to `ze_container` |
| Extract a shared `internal/core/macderive` helper package | Over-engineering (`ai/rules/simplicity.md`): container network derivation omits `machineID` and domain prefix, while VPP loopback derivation hashes `(domain, machineID, name)`; 8 lines in `internal/plugins/iface/vpp` is simpler and self-contained |

### Documents departed from

none

### Choices for Thomas

none

## Implementation Steps

1. **Phase 1: Wiring & Core VPP Derivation (`internal/plugins/iface/vpp`)**
   - Add `machineIDFn func() string` and `machineID string` to `backendState` (`internal/plugins/iface/vpp/ifacevpp.go`), defaulting lazily to `identity.Resolve(statestore.Store())` inside `resolveMachineIDLocked` (never in `init()`), caching only the first non-empty result.
   - Add pure `deriveLoopbackMAC(machineID, name string) ethernet_types.MacAddress` using `SHA-256("ze:vpp:loopback-mac:v1\x00" + machineID + "\x00" + name)[:6]` and `(b0 | 0x02) &^ 0x01`, and pass it in `&interfaces.CreateLoopback{MacAddress: mac}` inside `vppBackendImpl.CreateDummy`.
   - Update the stale `GetMACAddress` and `SetMACAddress` doc comments in `internal/plugins/iface/vpp/query.go`.
   - Tests: `TestDeriveLoopbackMACProperties`, `TestCreateDummySendsDerivedMAC`, `TestCreateDummyResolvesMachineIDLazilyAndCaches`, `TestCreateDummyAdoptedKeptLoopbackPreservesMAC` (write red first -> implement -> pass).
2. **Phase 2: VPP Stub Extension & `.ci` Functional Proof (`internal/test/cli`, `test/vpp`)**
   - Add `"sw_interface_set_mac_address"` dispatch in `internal/test/cli/cmd_vpp_stub.go` (`vppStubState.handle`) and mutation handling in `internal/test/cli/cmd_vpp_stub_interfaces.go` (`vppStubInterfaceTable.mutate`) with body-length check, unknown-index refusal (`INVALID_SW_IF_INDEX`), verbatim `details.L2Address` update, and JSONL logging.
   - Add stub unit test `TestVPPStubSetMACAddress` (`internal/test/cli`).
   - Add functional test `test/vpp/vpp-loopback-mac.ci` proving default derived MAC, explicit `mac { address }` override, and SIGHUP removal restore to derived MAC end to end.
3. **Phase 3: Real-VPP v26.06 Deployment Proof (`internal/le/test/deployment`)**
   - Extend `internal/le/test/deployment` (`vpp-iface`) to assert on real VPP v26.06 (`ze-vpp-deployment:latest`) that a Ze-created dummy loopback receives its derived locally-administered unicast MAC (not `de:ad:00:00:00:00`) and that its paired Linux LCP TAP inherits the same MAC.
   - Update the VPP v26.06 loopback MAC row in `docs/research/vpp-deployment-reference.md` `## Facts` with the live-measured evidence once observed.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-9 has an implementation at file and symbol |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | Derived MAC always has bit 1 (`0x02`) set and bit 0 (`0x01`) clear, is never all-zero, uses NUL separators, and `machineID` is resolved lazily after `statestore.SetStore` (never in `init()`) |
| Naming | Domain prefix `"ze:vpp:loopback-mac:v1"`, stub log fields `sw_if_index` and `mac_address` match existing `create_loopback` stub log keys |
| Data flow | Derivation lives strictly in `internal/plugins/iface/vpp`; `internal/component/iface` stays backend-agnostic and preserves Phase 1 LCP TAP ordering and Phase 2 `meta/iface/original-mac` restore |
| Operator errors and doctor codes | No new operator errors or doctor codes introduced; existing `CreateLoopback` / `SetMACAddress` errors remain intact |
| Rule: `ai/rules/stale-comments.md` | Stale `GetMACAddress` and `SetMACAddress` doc comments in `internal/plugins/iface/vpp/query.go` updated |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Derived loopback MAC in `vppBackendImpl.CreateDummy` | `./le test unit pkg path ./internal/plugins/iface/vpp/ run 'Test(DeriveLoopbackMAC|CreateDummy)'` |
| `sw_interface_set_mac_address` in `le test vpp stub` | `./le test unit pkg path ./internal/test/cli/ run TestVPPStubSetMACAddress` |
| End-to-end functional test `vpp-loopback-mac` | `./le test functional vpp vpp-loopback-mac` |
| Real-VPP v26.06 proof in `vpp-iface` | `./le test deployment vpp-iface` (on Linux/Docker host with `ze-vpp-deployment:latest`) |
| Updated `GetMACAddress` and `SetMACAddress` doc comments | Read `internal/plugins/iface/vpp/query.go` `GetMACAddress` and `SetMACAddress` |

### Security Review Checklist
| Check | What to look for |
|-------|------------------|
| Input validation | `name` is validated by `iface.ValidateIfaceName` before reaching `CreateDummy`; NUL separators prevent domain/ID/name boundary injection; Ze's derived loopback MACs guarantee locally-administered unicast non-zero bits via `(b0 \| 0x02) &^ 0x01`; explicit `mac { address }` values are checked for six colon-separated hex octets by YANG `mac-address` (`MACAddressValidator` / `macPattern` in `internal/component/config/validators.go`, which does not reject multicast, broadcast, or all-zero MACs — changing YANG MAC validation across all interface kinds is out of scope here, and VPP v26.06 copies loopback MACs verbatim); `le test vpp stub` validates `len(body) >= request.Size()` before `Unmarshal` and rejects unknown `sw_if_index` |
| Identity confidentiality | `machineID` is hashed with SHA-256 before truncation to 6 bytes, so the loopback MAC does not leak the raw `meta/instance/machine-id` or `/etc/machine-id` |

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
- VPP's `vnet_create_loopback_interface` does not check unicast or locally-administered bits on a caller-supplied non-zero `mac_address`, so enforcing `(b0 | 0x02) &^ 0x01` in Ze is load-bearing and simultaneously guarantees the derived MAC is never all-zero.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Derive MAC inside `vppBackendImpl.CreateDummy` and keep `iface.Backend.CreateDummy(name string) error` unchanged | Widen `Backend`/`DeviceCreator` to pass configured MAC, or follow `CreateLoopback` with `SetMACAddress` | Covers every dummy create caller automatically, gives `EnsureHostSide`'s LCP TAP the host-unique MAC on creation, avoids an extra RPC round-trip, and preserves Phase 2 explicit override + `meta/iface/original-mac` restore with zero changes to `internal/component/iface` |
| Resolve `machineID` lazily on first `CreateDummy` via `machineIDFn` on `backendState` | Call `identity.Resolve` in `init()` or `newVPPBackend()` | `statestore.SetStore` runs at startup after `init()`, and caching on `backendState` shares the resolved ID across the backend and all `OpenCommitView` handles without caching empty results |
| Retain existing MAC on adopted `"ze:<name>"` loopbacks | Overwrite adopted loopbacks with derived MAC via `SetMACAddress` on reconnect | Avoids live L2/ARP/BVI churn when Ze upgrades or reconnects beside an already-running VPP |

## Known Limitations
- Ze does not yet configure VPP bridge BVIs (`BridgeAddPort` does not set `L2_API_PORT_TYPE_BVI`); this spec prepares loopback MAC uniqueness ahead of BVI support and immediately fixes duplicate `de:ad:00:00:00:00` MACs on VPP loopback LCP TAPs.
- Pre-existing loopbacks created before this change keep their existing MAC across reconnect/upgrade until recreated.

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
- [ ] AC-1..AC-9 all demonstrated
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
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-vpp-loopback-mac.md` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
- **Phase 1 (`51a6454277`, `internal/plugins/iface/vpp`):**
  - Added `loopbackMACDomain` (`"ze:vpp:loopback-mac:v1"`), `machineIDFn` / `machineID` on `backendState` (shared across `vppBackendImpl` and `OpenCommitView`, guarded by `opMu`), `defaultMachineID`, `resolveMachineIDLocked` (lazy resolution on first `CreateDummy`, nil-safe default, caches first non-empty ID only), and pure `deriveLoopbackMAC` (`SHA-256` over NUL-separated inputs truncated to 6 bytes with IEEE 802 `(b0 | 0x02) &^ 0x01`) in `internal/plugins/iface/vpp/ifacevpp.go`.
  - Wired `vppBackendImpl.CreateDummy` to pass `&interfaces.CreateLoopback{MacAddress: mac}` after the existing `b.names.lookupIndex(name)` -> `iface.ErrInterfaceExists` guard, leaving `iface.Backend` and `iface.DeviceCreator` signatures unchanged.
  - Updated stale `GetMACAddress` and `SetMACAddress` doc comments in `internal/plugins/iface/vpp/query.go`.
  - Added unit tests `TestDeriveLoopbackMACProperties`, `TestCreateDummySendsDerivedMAC`, `TestCreateDummyResolvesMachineIDLazilyAndCaches`, and `TestCreateDummyAdoptedKeptLoopbackPreservesMAC` in `internal/plugins/iface/vpp/loopback_mac_test.go`.
- **Phase 2 (`6657c04612`, `22534579f9`, `internal/test/cli`, `internal/test/fixture`, `test/vpp`):**
  - Added `"sw_interface_set_mac_address"` dispatch in `internal/test/cli/cmd_vpp_stub.go` (`vppStubState.handle`) and mutation handling in `internal/test/cli/cmd_vpp_stub_interfaces.go` (`vppStubInterfaceTable.mutate`) with body-length validation, `INVALID_SW_IF_INDEX` refusal on unknown indices, verbatim `details.L2Address` update, and `sw_if_index` / `mac_address` JSONL logging, plus `TestVPPStubSetMACAddress` in `internal/test/cli/cmd_vpp_stub_test.go`.
  - Added compiled fixture `vpp/vpp-loopback-mac` (`internal/test/fixture/register_vpp_loopback_mac.go`, `internal/test/fixture/vpp_loopback_mac_fixture.go`) and promoted `test/vpp/vpp-loopback-mac.ci` after 80/80 stress-repro passes under load.
- **Phase 3 (`6657c04612`, `internal/le/test/deployment`, `internal/test/fixture`):**
  - Added `(*vppIface).proveLCPPair` (`internal/le/test/deployment/vppifacelcp.go`) wired into `vppScenarios`'s `lcp-pair` entry (`internal/le/test/deployment/vppifacescenarios.go`, `internal/le/test/deployment/vppiface.go`), unit tests in `internal/le/test/deployment/vppifacelcp_test.go`, and Docker stub support in `internal/test/fixture/ui_fixture_le_evidence_vpp_answers.go`.
  - Verified live on real VPP v26.06 (`ze-vpp-deployment:latest`) via `ZE_VPP_IFACE_SCENARIO=lcp-pair ./le test deployment vpp-iface` at `22534579f9`.

### Bugs Found/Fixed
- None discovered during implementation or closure review.

### Documentation Updates
- `docs/functional-tests.md` (`22534579f9`): updated VPP stub inventory (`sw_interface_set_mac_address`) and documented `test/vpp/vpp-loopback-mac.ci` with source anchor `internal/test/fixture/vpp_loopback_mac_fixture.go` (`vppLoopbackMACDriver`) and test anchor `internal/test/cli/cmd_vpp_stub_test.go` (`TestVPPStubSetMACAddress`).
- `docs/research/vpp-deployment-reference.md` (Commit A): updated the VPP v26.06 `create_loopback` `## Facts` row with live-measured evidence from `ZE_VPP_IFACE_SCENARIO=lcp-pair ./le test deployment vpp-iface` (`22534579f9`) and cited `internal/le/test/deployment/vppifacelcp.go`, `proveLCPPair`.
- `website/changes/fragments/vpp-loopback-mac.md` (Commit A): added operator news fragment naming `feature: interfaces`, `pages: docs/research/vpp-deployment-reference.md`, `compare: none: ...`, and `checked: docs/features/interfaces.md, docs/guide/pppoe.md, docs/guide/vpp.md`.
- `./le doc check all`: zero errors on any file, source anchor, or link touched by `vpp-loopback-mac` (remaining failures are unrelated pre-existing tree/sandbox items: sibling `../wiki` and `../gh-pages` sandbox permissions, pre-existing `KernelSuite.argv` claim in `docs/functional-tests.md`, 2 unrelated journal `CAPTURE UNRESOLVED` lines, and 3 `ai/PACKAGE-MAP.md` digest anchors). `./le spec design check spec plan/post-release/features/spec-vpp-loopback-mac.md` returned `ready to present`.
- Public pages checked: `docs/features/interfaces.md`, `docs/guide/pppoe.md`, `docs/guide/vpp.md`, and `website/compare/nos/interfaces.md` read against the change and confirmed accurate (`checked` in fragment; `docs/research/vpp-deployment-reference.md` updated in Commit A).
- Wiki pages left behind: `mock-servers.md`, `testing.md` (following `docs/functional-tests.md`, per `./le doc pages list spec vpp-loopback-mac`); deferred to the next wiki sync.

### Deviations from Plan
- `test/vpp/vpp-loopback-mac.ci` delegates to a compiled Go fixture `le test fixture vpp/vpp-loopback-mac $PORT` (`internal/test/fixture/register_vpp_loopback_mac.go`, `internal/test/fixture/vpp_loopback_mac_fixture.go`), matching all 24 existing `test/vpp/*.ci` files, so it can seed `meta/instance/machine-id` into the DUT disk store via `createDaemonStorePopulated` and validate JSONL stub logs and `show interface | json` across SIGHUP without `time.Sleep`.
- `internal/test/fixture/ui_fixture_le_evidence_vpp_answers.go` was updated in `6657c04612` so `test/ui/le-evidence-vpp-answers.ci` (which drives all `VPPSharedInterfaceFeatures()` including `lcp-pair`) answers `cat /etc/machine-id`, `show hardware-interfaces loop0`, and `ip -j link show dev loop0`.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Derive deterministic host-unique LAA unicast MAC from `identity.Resolve(statestore.Store())` and interface name in `vppBackendImpl.CreateDummy` | Done | `internal/plugins/iface/vpp/ifacevpp.go`, `defaultMachineID`, `resolveMachineIDLocked`, `deriveLoopbackMAC`, `CreateDummy` | Lazy resolution cached on `backendState` under `opMu` |
| Pass derived MAC in `interfaces.CreateLoopback{MacAddress: mac}` before LCP TAP creation | Done | `internal/plugins/iface/vpp/ifacevpp.go`, `vppBackendImpl.CreateDummy` | Keeps `CreateDummy(name string) error` signature unchanged |
| Preserve explicit `mac { address }` override and `meta/iface/original-mac` restore | Done | `internal/component/iface/config_apply.go`, `applyConfigPass`; `internal/component/iface/mac_restore.go`, `recordOriginalMACBeforeOverride`, `restoreRemovedMACAddresses`; proven in `test/vpp/vpp-loopback-mac.ci` | Zero changes needed in `internal/component/iface` |
| Preserve existing MAC on kept `"ze:<name>"` loopbacks adopted at reconnect/upgrade | Done | `internal/plugins/iface/vpp/ifacevpp.go`, `vppBackendImpl.CreateDummy`; `internal/plugins/iface/vpp/loopback_mac_test.go`, `TestCreateDummyAdoptedKeptLoopbackPreservesMAC` | `b.names.lookupIndex(name)` returns `iface.ErrInterfaceExists` before derivation |
| Fix stale `GetMACAddress` and `SetMACAddress` doc comments | Done | `internal/plugins/iface/vpp/query.go`, `GetMACAddress`, `SetMACAddress` | Matches verified VPP v26.06 behavior |
| Extend `le test vpp stub` with `sw_interface_set_mac_address` handling | Done | `internal/test/cli/cmd_vpp_stub.go`, `vppStubState.handle`; `internal/test/cli/cmd_vpp_stub_interfaces.go`, `vppStubInterfaceTable.mutate` | Body-length check, `INVALID_SW_IF_INDEX`, verbatim `L2Address`, JSONL log |
| Prove derived MAC on real VPP v26.06 in `internal/le/test/deployment` | Done | `internal/le/test/deployment/vppifacelcp.go`, `proveLCPPair`; `internal/le/test/deployment/vppifacescenarios.go`, `vppScenarios` | Verified live on `ze-vpp-deployment:latest` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `internal/plugins/iface/vpp/ifacevpp.go`, `deriveLoopbackMAC`, `CreateDummy`; `TestDeriveLoopbackMACProperties`, `TestCreateDummySendsDerivedMAC` | Exact SHA-256 formula + `(b0 \| 0x02) &^ 0x01`, non-zero, distinct from `de:ad:00:00:00:00` |
| AC-2 | Done | `internal/plugins/iface/vpp/loopback_mac_test.go`, `TestDeriveLoopbackMACProperties`, `TestCreateDummySendsDerivedMAC` | Distinct across machine IDs, names, NUL boundaries `("ab","c")` vs `("a","bc")`; identical after delete+recreate |
| AC-3 | Done | `internal/plugins/iface/vpp/ifacevpp.go`, `resolveMachineIDLocked`; `TestCreateDummyResolvesMachineIDLazilyAndCaches` | Zero calls in `newVPPBackend()`; empty return uncached & valid; first non-empty cached on `backendState` and shared with `OpenCommitView` both ways |
| AC-4 | Done | `internal/component/iface/backend.go`, `internal/plugins/iface/vpp/ifacevpp.go`, `CreateDummy`; `internal/le/test/deployment/vppifacelcp.go`, `proveLCPPair` | Signatures unchanged; real VPP `lcp-pair` confirms VPP loopback and Linux TAP both receive derived MAC |
| AC-5 | Done | `internal/test/fixture/vpp_loopback_mac_fixture.go`, `vppLoopbackMACDriver`; `test/vpp/vpp-loopback-mac.ci` | Override `02:aa:bb:cc:dd:ee` applied, SIGHUP removal restores derived MAC via `meta/iface/original-mac` |
| AC-6 | Done | `internal/plugins/iface/vpp/ifacevpp.go`, `CreateDummy`; `internal/plugins/iface/vpp/loopback_mac_test.go`, `TestCreateDummyAdoptedKeptLoopbackPreservesMAC` | Adopted `"ze:lo0"` returns `ErrInterfaceExists` with zero VPP mutations and retains `de:ad:00:00:00:00` |
| AC-7 | Done | `internal/test/cli/cmd_vpp_stub_interfaces.go`, `vppStubInterfaceTable.mutate`; `internal/test/cli/cmd_vpp_stub_test.go`, `TestVPPStubSetMACAddress` | Updates `L2Address` verbatim, logs `sw_if_index`+`mac_address`, rejects unknown index with `INVALID_SW_IF_INDEX`, rejects short body |
| AC-8 | Done | `test/vpp/vpp-loopback-mac.ci`; `internal/le/test/deployment/vppifacelcp.go`, `proveLCPPair` | `.ci` 80/80 stress-repro + 25/25 `test/vpp`; live `lcp-pair` PASS on `ze-vpp-deployment:latest` |
| AC-9 | Done | `internal/plugins/iface/vpp/query.go`, `GetMACAddress`, `SetMACAddress` | Accurate VPP v26.06 comments |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestDeriveLoopbackMACProperties` | Done | `internal/plugins/iface/vpp/loopback_mac_test.go`, `TestDeriveLoopbackMACProperties` | PASS (`./le test unit pkg path ./internal/plugins/iface/vpp/`) |
| `TestCreateDummySendsDerivedMAC` | Done | `internal/plugins/iface/vpp/loopback_mac_test.go`, `TestCreateDummySendsDerivedMAC` | PASS (`./le test unit pkg path ./internal/plugins/iface/vpp/`) |
| `TestCreateDummyResolvesMachineIDLazilyAndCaches` | Done | `internal/plugins/iface/vpp/loopback_mac_test.go`, `TestCreateDummyResolvesMachineIDLazilyAndCaches` | PASS (`./le test unit pkg path ./internal/plugins/iface/vpp/`) |
| `TestCreateDummyAdoptedKeptLoopbackPreservesMAC` | Done | `internal/plugins/iface/vpp/loopback_mac_test.go`, `TestCreateDummyAdoptedKeptLoopbackPreservesMAC` | PASS (`./le test unit pkg path ./internal/plugins/iface/vpp/`) |
| `TestVPPStubSetMACAddress` | Done | `internal/test/cli/cmd_vpp_stub_test.go`, `TestVPPStubSetMACAddress` | PASS (`./le test unit pkg path ./internal/test/cli/ run TestVPPStub`) |
| `vpp-loopback-mac` | Done | `test/vpp/vpp-loopback-mac.ci` | PASS (draft 5.1s, 80/80 stress-repro, promoted 25/25 `./le test vpp -a`) |
| `lcp-pair` real-VPP proof + 5 deployment unit tests | Done | `internal/le/test/deployment/vppifacelcp.go`, `proveLCPPair`; `internal/le/test/deployment/vppifacelcp_test.go` | PASS (`./le test unit pkg path ./internal/le/test/deployment/` + live `ZE_VPP_IFACE_SCENARIO=lcp-pair ./le test deployment vpp-iface`) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/plugins/iface/vpp/ifacevpp.go`, `query.go`, `loopback_mac_test.go` | Done | Landed in `51a6454277` (under declared `internal/plugins/iface/vpp`) |
| `internal/test/cli/cmd_vpp_stub.go`, `cmd_vpp_stub_interfaces.go`, `cmd_vpp_stub_test.go` | Done | Landed in `6657c04612` (under declared `internal/test/cli`) |
| `internal/test/fixture/register_vpp_loopback_mac.go`, `vpp_loopback_mac_fixture.go`, `ui_fixture_le_evidence_vpp_answers.go` | Done | Landed in `6657c04612` (functional fixture for `vpp-loopback-mac.ci` and UI stub sync for `lcp-pair`) |
| `internal/le/test/deployment/vppiface.go`, `vppifacescenarios.go`, `vppifacelcp.go`, `vppifacelcp_test.go` | Done | Landed in `6657c04612` (under declared `internal/le/test/deployment`) |
| `test/vpp/vpp-loopback-mac.ci`, `docs/functional-tests.md` | Done | Landed in `22534579f9` |
| `docs/research/vpp-deployment-reference.md`, `website/changes/fragments/vpp-loopback-mac.md` | Done | Carried in Commit A (alongside citer updates) |

### Audit Summary
- **Total items:** 29 (7 Task requirements + 9 ACs + 7 TDD test entries + 6 File groups)
- **Done:** 29
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (recorded in Deviations: compiled fixture in `internal/test/fixture` matching existing `test/vpp/*.ci` suite, plus `ui_fixture_le_evidence_vpp_answers.go` stub sync)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Derive deterministic host-unique LAA unicast MAC from `(machineID, name)` in `vppBackendImpl.CreateDummy` and send in `CreateLoopback` | Unit tests + functional `.ci` | `./le test unit pkg path ./internal/plugins/iface/vpp/` PASS (`1.676s`): `TestDeriveLoopbackMACProperties`, `TestCreateDummySendsDerivedMAC`, `TestCreateDummyResolvesMachineIDLazilyAndCaches`; `test/vpp/vpp-loopback-mac.ci` PASS (80/80 stress-repro under 64 burners + 25/25 `./le test vpp -a` at `22534579f9`) |
| Preserve explicit `mac { address }` override and `meta/iface/original-mac` restore on SIGHUP removal | Functional `.ci` + stub unit test | `test/vpp/vpp-loopback-mac.ci` PASS (`5.3s` in `./le test vpp -a`, 80/80 stress-repro) verified `lo1=02:aa:bb:cc:dd:ee` before reload and restoration to derived MAC after SIGHUP; `./le test unit pkg path ./internal/test/cli/ run TestVPPStub` PASS (`1.485s`) |
| Preserve existing MAC on pre-existing kept `"ze:<name>"` loopbacks adopted at reconnect/upgrade | Unit test | `TestCreateDummyAdoptedKeptLoopbackPreservesMAC` (`internal/plugins/iface/vpp/loopback_mac_test.go`) PASS (`1.676s`) |
| Prove derived MAC on real VPP v26.06 loopback and its paired Linux LCP TAP | Real-VPP deployment proof + unit tests | `ZE_VPP_IFACE_SCENARIO=lcp-pair ./le test deployment vpp-iface` on `ze-vpp-deployment:latest` (`vpp v26.06-release`) at `22534579f9`: `OK: real VPP created an LCP pair shadowing loop0 with its derived locally-administered unicast MAC on both the VPP loopback and Linux TAP`; `./le test unit pkg path ./internal/le/test/deployment/` PASS (`20.731s`) |
| Fix stale `GetMACAddress` and `SetMACAddress` doc comments | Source inspection | `internal/plugins/iface/vpp/query.go`, `GetMACAddress` and `SetMACAddress` accurately describe loopback L2 MAC reporting and VPP v26.06 `sw_interface_set_mac_address` behavior |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None — all in-scope items (AC-1..AC-9, stub extension, promoted `.ci`, live VPP v26.06 proof, and doc updates) are complete | N/A | N/A |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/vpp-loopback-mac-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md` |
| `./le spec review check` | `review_gate: OK (14 code files, clean, hashes match tmp/review/vpp-loopback-mac-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md)` |
| Rounds | 1 (0 BLOCKER, 0 ISSUE, 1 NOTE) |
| Reviewer lenses used | logic+wiring, security+edge-cases, design-documents+style+spec-completeness (`/ze-review` + `/ze-review-spec` inline across commits `51a6454277`, `6657c04612`, `22534579f9` and Commit A docs) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none | - | 0 BLOCKER, 0 ISSUE (1 non-blocking NOTE: `internal/le/test/deployment/vppifacelcp.go`, `linuxLinkAddress` uses `json:"link_type"` to decode external `iproute2` `ip -j link show` JSON in test-only deployment code) | - | - |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/plugins/iface/vpp/loopback_mac_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 13065 26 Dec 22:05 internal/plugins/iface/vpp/loopback_mac_test.go` |
| `internal/test/fixture/register_vpp_loopback_mac.go` | Yes | `-rw-r--r--@ 1 thomas staff 358 26 Dec 22:06 internal/test/fixture/register_vpp_loopback_mac.go` |
| `internal/test/fixture/vpp_loopback_mac_fixture.go` | Yes | `-rw-r--r--@ 1 thomas staff 14859 26 Dec 22:11 internal/test/fixture/vpp_loopback_mac_fixture.go` |
| `internal/le/test/deployment/vppifacelcp.go` | Yes | `-rw-r--r--@ 1 thomas staff 10294 26 Dec 22:11 internal/le/test/deployment/vppifacelcp.go` |
| `internal/le/test/deployment/vppifacelcp_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 8035 26 Dec 22:05 internal/le/test/deployment/vppifacelcp_test.go` |
| `test/vpp/vpp-loopback-mac.ci` | Yes | `-rw-r--r--@ 1 thomas staff 2174 26 Dec 22:06 test/vpp/vpp-loopback-mac.ci` |
| `website/changes/fragments/vpp-loopback-mac.md` | Yes | Created in Commit A (verified via `ls -la`) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | `CreateDummy` sends `SHA-256("ze:vpp:loopback-mac:v1\x00" + machineID + "\x00" + name)[:6]` with `(b0 \| 0x02) &^ 0x01` in `CreateLoopback.MacAddress` | Read `internal/plugins/iface/vpp/ifacevpp.go`, `deriveLoopbackMAC` and `CreateDummy`; `./le test unit pkg path ./internal/plugins/iface/vpp/` PASS (`1.676s`) |
| AC-2 | Distinct `(machineID, name)` and NUL boundaries yield distinct MACs; delete+recreate yields identical MAC | Read `internal/plugins/iface/vpp/loopback_mac_test.go`, `TestDeriveLoopbackMACProperties` and `TestCreateDummySendsDerivedMAC`; `./le test unit pkg path ./internal/plugins/iface/vpp/` PASS (`1.676s`) |
| AC-3 | Lazy resolution (zero calls in `newVPPBackend`), empty not cached, first non-empty cached on `backendState` shared with `OpenCommitView` | Read `internal/plugins/iface/vpp/ifacevpp.go`, `backendState`, `newVPPBackend`, `resolveMachineIDLocked`, `apply_view.go`, `OpenCommitView`, and `TestCreateDummyResolvesMachineIDLazilyAndCaches`; `./le test unit pkg path ./internal/plugins/iface/vpp/` PASS (`1.676s`) |
| AC-4 | `Backend`/`DeviceCreator` signatures unchanged; derived MAC set before `EnsureHostSide` creates LCP TAP | Verified `CreateDummy(name string) error` unchanged in `internal/plugins/iface/vpp/ifacevpp.go`, `CreateDummy`; live `ZE_VPP_IFACE_SCENARIO=lcp-pair ./le test deployment vpp-iface` PASS at `22534579f9` |
| AC-5 | Explicit `mac { address 02:aa:bb:cc:dd:ee; }` overrides derived MAC and SIGHUP removal restores derived MAC | Read `internal/test/fixture/vpp_loopback_mac_fixture.go`, `vppLoopbackMACDriver`, and `test/vpp/vpp-loopback-mac.ci`; `./le test vpp -a` PASS 25/25 (`18 vpp-loopback-mac` `5.3s`) + 80/80 stress-repro |
| AC-6 | Adopted `"ze:lo0"` returns `iface.ErrInterfaceExists` without VPP mutations and retains `de:ad:00:00:00:00` | Read `internal/plugins/iface/vpp/ifacevpp.go`, `CreateDummy`, and `TestCreateDummyAdoptedKeptLoopbackPreservesMAC`; `./le test unit pkg path ./internal/plugins/iface/vpp/` PASS (`1.676s`) |
| AC-7 | `le test vpp stub` handles `sw_interface_set_mac_address` (verbatim copy, log, `INVALID_SW_IF_INDEX`, short-body error) | Read `internal/test/cli/cmd_vpp_stub.go`, `vppStubState.handle`, `cmd_vpp_stub_interfaces.go`, `vppStubInterfaceTable.mutate`, and `TestVPPStubSetMACAddress`; `./le test unit pkg path ./internal/test/cli/ run TestVPPStub` PASS (`1.485s`) |
| AC-8 | End-to-end `test/vpp/vpp-loopback-mac.ci` and real-VPP v26.06 `lcp-pair` proof pass | Draft PASS (`5.1s`), 80/80 stress-repro PASS, `./le test vpp -a` PASS 25/25 (`5.3s`), `ZE_VPP_IFACE_SCENARIO=lcp-pair ./le test deployment vpp-iface` PASS (`22534579f9`), `./le test unit pkg path ./internal/le/test/deployment/` PASS (`20.731s`) |
| AC-9 | `GetMACAddress` and `SetMACAddress` doc comments in `internal/plugins/iface/vpp/query.go` accurate | Read `internal/plugins/iface/vpp/query.go`, `GetMACAddress` and `SetMACAddress` directly; both comments match verified VPP v26.06 behavior |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `interface { backend vpp; dummy lo0 { } }` daemon startup via `applyConfigPass` | `test/vpp/vpp-loopback-mac.ci` | Yes — read `test/vpp/vpp-loopback-mac.ci` and `internal/test/fixture/vpp_loopback_mac_fixture.go`, `vppLoopbackMACDriver`: seeds `meta/instance/machine-id`, boots `ze start` against `le test vpp stub`, checks `create_loopback` and `show interface \| json` |
| `dummy lo1 { mac { address 02:aa:bb:cc:dd:ee; } }` override + SIGHUP removal restore | `test/vpp/vpp-loopback-mac.ci` | Yes — read `internal/test/fixture/vpp_loopback_mac_fixture.go`, `vppLoopbackMACDriver`: verifies initial override, atomic config rewrite removing `mac { address }`, SIGHUP completion, `sw_interface_set_mac_address` restore, and `show interface \| json` readback |
| `ze` against real VPP v26.06 with `dummy loop0` + LCP enabled | `internal/le/test/deployment/vppifacelcp.go`, `proveLCPPair` (`lcp-pair`) | Yes — read `internal/le/test/deployment/vppifacelcp.go`, `proveLCPPair` and `vppifacescenarios.go`, `vppScenarios`; verified live on `ze-vpp-deployment:latest` at `22534579f9` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `ZE_VPP_IFACE_SCENARIO=lcp-pair ./le test deployment vpp-iface` on real VPP v26.06 (`ze-vpp-deployment:latest`, `22534579f9`) confirmed `vppctl show hardware-interfaces loop0` reported the exact SHA-256 derived MAC rather than `de:ad:00:00:00:00` |
| A-2 | confirmed | Same live `lcp-pair` run confirmed `ip -j link show dev loop0` on the Linux LCP TAP matched VPP `loop0`'s derived MAC verbatim |
| A-3 | confirmed | `test/vpp/vpp-loopback-mac.ci` (80/80 stress-repro + 25/25 `./le test vpp -a`) seeded `meta/instance/machine-id` into zefs disk store and observed the exact derived MAC from that seeded ID |
| A-4 | confirmed | `./le test unit pkg path ./internal/plugins/iface/vpp/` (`1.676s`), `./le test unit pkg path ./internal/test/cli/ run TestVPPStub` (`1.485s`), `./le test unit pkg path ./internal/test/fixture/ run TestNoFixtureAppendsAConfigRootOntoTheInheritedEnvironment` (`4.587s`), and `./le test vpp -a` (25/25) all passed |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/functional-tests.md` (VPP stub `sw_interface_set_mac_address` and `vpp-loopback-mac.ci`) | `git show 22534579f9 -- docs/functional-tests.md`; source anchor `internal/test/fixture/vpp_loopback_mac_fixture.go` (`vppLoopbackMACDriver`) and test anchor `TestVPPStubSetMACAddress` pass `./le doc check all` | Yes |
| `docs/research/vpp-deployment-reference.md` (`## Facts` VPP v26.06 `create_loopback` row) | `git diff docs/research/vpp-deployment-reference.md`; `./le spec design check spec plan/post-release/features/spec-vpp-loopback-mac.md` -> `ready to present`; cites `internal/le/test/deployment/vppifacelcp.go`, `proveLCPPair` | Yes |
| `docs/features/interfaces.md`, `docs/guide/pppoe.md`, `docs/guide/vpp.md`, `website/compare/nos/interfaces.md` | Read all four pages directly plus `rg -n "loopback.*mac\|dummy.*mac\|CreateLoopback\|de:ad\|00:00:00:00:00:00" docs/ features/ website/`; none make stale claims about VPP loopback default MACs (`checked` in `website/changes/fragments/vpp-loopback-mac.md`) | Yes |
| Spec citers (`spec-vpp-mac-change-capability.md`, `spec-vpp-failure-lifecycle.md`) | Both updated to bare stem `spec-vpp-loopback-mac` and included in Commit A | Yes |
