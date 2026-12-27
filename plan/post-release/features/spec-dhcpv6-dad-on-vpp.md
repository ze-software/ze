# Spec: the DHCPv6 client performs duplicate address detection on the VPP backend

<!-- DESIGN-TIME template: everything that must exist BEFORE code is written.
     The closure half (Implementation Summary, Audit, Goal Validation, Review
     Gate, Pre-Commit Verification, Mistake Log) lives in
     plan/templates/TEMPLATE-CLOSURE.md and is APPENDED by /ze-close at step 1.
     Do not copy it in advance: sections copied 300 lines ahead of their use
     reach closure untouched, the ones created when needed get filled. -->

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Post-release by owner ruling of 2026-11-28 (voice-transcribed: "VPP is for post-release"; "we do not have the time to complete VPP before the release"; `ai/META-DECISIONS.md`, Goal and scope): the first release ships the kernel dataplane and does not present VPP as supported, so this VPP work no longer holds it. It stays owed before VPP is announced as supported. Earlier release reason: Shipped behavior is incorrect: the DHCPv6 client is a capability Ze ships on the VPP backend, and RFC 9915 Section 18.2.10.1 obliges it to perform duplicate address detection. On VPP no layer performs it, so every leased address is refused as unconfirmed |
| Depends | - |
| Phase | 4/4 |
| Handoff | - |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-27 |
| Checked at | `12b1481ced` |
| Verdict | REWORK |
| Evidence: targets exist | All named producers exist at HEAD: `v6Worker.checkDAD` (`internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go`), `reconcileOnRegistryChange`/`applyIsOwed`/`learnedAddrSet`/`reconcileOnReadyWithJournal` (`internal/component/iface/config_apply.go`), `RegisterLeasedAddresses` (`internal/component/iface/address_owner.go`), `AddressState`/`ReadAddressState` (`internal/component/iface/resolve.go`), `fillAddresses`/`addrInfoOf` (`internal/plugins/iface/vpp/query.go`), `ReplaceAddressWithLifetime` (`internal/plugins/iface/vpp/ifacevpp.go`), `startMonitor`/`run` (`internal/plugins/iface/vpp/monitor.go`). |
| Evidence: defect open | `fillAddresses` still leaves `InterfaceInfo.DADReported` false; `vendor/go.fd.io/govpp/binapi/ip6_dad` is absent; `reconcileOnRegistryChange` still lacks an `applyIsOwed()` guard; `internal/component/iface/reconcile_learned_test.go` has no VPP zero-lifetime registered-lease test. |
| Evidence: ground shifted | `container dhcpv6` in `internal/component/iface/yang/ze-iface-conf.yang` carries `ze:backend "kernel"` (`1f82b2727d`), and `v6Worker.openOnce` dials `iface.Resolve` instead of `iface.ResolveLinuxControl`. Third-party Go vendor diffs live as committed patches under `internal/le/vendorpatch/patches/` (`Ze-Reviewed-Against: go.fd.io/govpp v0.13.0`), not build-time overlays. AC-1 ("report `AddrInfo.ValidLifetime`") directly conflicted with AC-3 (`ip_address_details` carries no lifetime, so `ValidLifetime == 0`) because DHCPv4 and DHCPv6 already register all leases through `RegisterLeasedAddresses` (`6b5c69ec11`) and VPP runs no SLAAC (`proveSLAACTap`). |
| Evidence: existing mechanisms | The skeleton lacked `## Existing Mechanisms`, `## Subsystems changed`, `## Design documents`, and `### Changed-Wire Census`. |

The goal stands in full, and every underlying defect remains open at `12b1481ced`, so the spec is reworked in place rather than closed. Rework reconciles AC-1 with AC-3 around `RegisterLeasedAddresses` (including VPP Ze-created `OsName -> Name` key mapping instead of layering synthetic address lifetimes onto VPP), updates `ip6_dad` delivery to Ze's committed Apache-2.0 vendor-patch mechanism (`internal/le/vendorpatch/patches/`), wires `dhcpv6` on VPP by removing `ze:backend "kernel"` from `container dhcpv6` (so it inherits its enclosing interface kind's `ze:backend` gate) and using `iface.ResolveLinuxControl`, and supplies the required design-gate sections.

## Task

RFC 9915 Section 18.2.10.1: "The client MUST perform duplicate address detection as per Section 5.4 of [RFC4862]". On the kernel backend the Linux kernel performs DAD and Ze reads the outcome (`IFA_F_TENTATIVE`, `IFA_F_DADFAILED`). On VPP, `fillAddresses` (`internal/plugins/iface/vpp/query.go`) leaves `InterfaceInfo.DADReported` false, so `v6Worker.checkDAD` (`internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go`) refuses each leased address through `dadUnreported(errDADNotReported)` rather than reading flagless addresses as unique. In addition, `container dhcpv6` in `internal/component/iface/yang/ze-iface-conf.yang` is still marked `ze:backend "kernel"` and `v6Worker.openOnce` binds `iface.Resolve` instead of `iface.ResolveLinuxControl`.

Goal: enable and track VPP v26.06 core IPv6 DAD (`src/vnet/ip6-nd/ip6_dad.api` v1.0.0) in the VPP interface backend via a committed Apache-2.0 vendor patch over `go.fd.io/govpp v0.13.0`, remove duplicate addresses from VPP on conflict (RFC 4862 Section 5.4.5), report live `DADReported`, `Tentative`, and `DADFailed` through `GetInterface`/`ListInterfaces`, allow DHCPv6 on VPP via `ResolveLinuxControl` and idempotent `ReplaceAddressWithLifetime`, and close the two moved-in VPP address-reconcile defects (the `applyIsOwed()` guard on `reconcileOnRegistryChange` and VPP zero-lifetime lease preservation).

- **VPP `ip6_dad` binary API and lifecycle:** VPP v26.06 ships core IPv6 DAD (`ip6_dad.api` v1.0.0, `ip6_dad.c`, `ip6_dad_api.c`), disabled by default (`dad_enabled = false`, RFC 4862 defaults: 1 transmit, 1.0 s delay). Enabling it with `ip6_dad_enable_disable` runs DAD on every added non-loopback, non-multicast IPv6 interface address and link-local change via the `ip6_dad_delegate_vft` link delegate; `want_ip6_dad_events` subscribes to `ip6_dad_event` (`IP6_DAD_STATE_TENTATIVE`, `IP6_DAD_STATE_PREFERRED`, `IP6_DAD_STATE_DUPLICATE`). On conflict, VPP leaves the duplicate address configured on the interface, so Ze removes it via `SwInterfaceAddDelAddress{IsAdd: false}` on a dedicated long-lived monitor worker.
- **Generated GoVPP `ip6_dad` bindings (`internal/plugins/iface/vpp/binapi/ip6_dad/`):** Per `ai/META-DECISIONS-SITUATIONAL.md` ("Third-party dependencies and licensing"), `go.mod` remains on `go.fd.io/govpp v0.13.0`. Because `go.fd.io/govpp@v0.13.0` does not contain `binapi/ip6_dad`, Go's `-mod=vendor` refuses imports of a package absent from `vendor/modules.txt` and `TestPatchedVendorModulesMatchUpstream` forbids vendor patches from modifying `vendor/modules.txt`. Therefore, the Apache-2.0 GoVPP `binapi-generator v0.13.0`-generated bindings for VPP v26.06 core `ip6_dad.api` v1.0.0 (`// source: core/ip6_dad.api.json`) live at `internal/plugins/iface/vpp/binapi/ip6_dad/` (mirroring `internal/component/l2tp/pppoe/dataplane/vpp/binapi/feature/`), importing `go.fd.io/govpp/api`, `go.fd.io/govpp/binapi/memclnt`, `interface_types`, and `ip_types` directly so GoVPP's shared message registry and `TestBackendPluginAPIsAreDeclared` work seamlessly.
- **Moved in (AC-1 and AC-3 — VPP learned/leased address preservation):** VPP's `ip_address_details` carries no address lifetime (`ValidLifetime == 0`) and VPP runs no SLAAC (`proveSLAACTap` in `docs/research/vpp-deployment-reference.md`; Ze disables `accept_ra`/`autoconf` on LCP TAPs). Both DHCPv4 and DHCPv6 (`v6Worker.registerLeased`, `6b5c69ec11`) already register every live lease with `iface.RegisterLeasedAddresses`, which `reconcileOnReadyWithJournal` spares regardless of `ValidLifetime`, while `learnedAddrSet` spares unconfigured `fe80::` link-locals. On VPP Ze-created interfaces (`bond0`, `dum0`), `ListInterfaces` keys `info.Name` by Ze name (`bond0`) while `GetLink`/`Resolve` populates `binding.OsName` with VPP's native name (`BondEthernet0`), so `reconcileOnReadyWithJournal` also maps `leasedAddressSet()` entries keyed by `info.OsName` onto `info.Name` when the two differ. Rather than layering a synthetic lifetime map onto VPP, this spec proves VPP-shaped zero-lifetime registered leases (on both native ethernet and Ze-created VPP interfaces) and `fe80::` link-locals survive reconciliation while dropped static addresses are removed (AC-1 and AC-3 unified), makes `vppBackendImpl.ReplaceAddressWithLifetime` idempotent on `VNET_API_ERROR_DUPLICATE_IF_ADDRESS` when renewing an address already on that interface, and updates the stale `learnedAddrSet` doc comment.
- **Moved in (AC-2 — owed-apply guard):** `reconcileOnRegistryChange` (`internal/component/iface/config_apply.go`) returns immediately while `applyIsOwed()` is true, issuing zero backend calls and leaving `owedApply` intact so `applyOwedConfig` reconciles the live `ownedAddresses()` snapshot once VPP connects.

## Existing Mechanisms

| Mechanism | Where it lives | What it does today | Disposition |
|-----------|---------------|-------------------|-------------|
| VPP interface monitor & notification loop | `internal/plugins/iface/vpp/monitor.go` (`startMonitor`, `stop`, `run`) | Subscribes to `SwInterfaceEvent` via `WantInterfaceEvents` on `b.ch`, seeds address cache, and runs one long-lived goroutine joined by `StopMonitor`. | **Extends** — subscribes a second distinct notification channel (`dadNotif`) to `ip6_dad.IP6DadEvent` via `WantIP6DadEvents`, enables VPP global DAD via `IP6DadEnableDisable`, tracks per-`(sw_if_index, addr)` DAD state, and runs one long-lived duplicate-removal worker joined by `stop`. |
| VPP address read and write path | `internal/plugins/iface/vpp/query.go` (`fillAddresses`, `addrInfoOf`), `internal/plugins/iface/vpp/ifacevpp.go` (`AddAddress`, `ReplaceAddressWithLifetime`, `RemoveAddress`) | Reads IPv4/IPv6 prefixes via `IPAddressDump` leaving `DADReported` false; adds/removes addresses via `SwInterfaceAddDelAddress`; `ReplaceAddressWithLifetime` delegates to `AddAddress` (which fails on `DUPLICATE_IF_ADDRESS` during lease renewal). | **Extends** — `AddAddress`/`ReplaceAddressWithLifetime` pre-mark newly added unicast IPv6 addresses `Tentative` when DAD is active, `ReplaceAddressWithLifetime` treats an exact already-present prefix on the same interface as a clean refresh, `RemoveAddress` wraps `ADDRESS_NOT_FOUND_FOR_INTERFACE` as `os.ErrNotExist`, and `fillAddresses` merges live DAD state and sets `DADReported: true` while DAD monitoring is active. |
| Leased-address ownership registry | `internal/component/iface/address_owner.go` (`RegisterLeasedAddresses`, `leasedAddressSet`), `internal/component/iface/config_apply.go` (`reconcileOnReadyWithJournal`, `learnedAddrSet`) | Spares every registered DHCPv4/DHCPv6 lease (regardless of `ValidLifetime`) and every unconfigured `fe80::` link-local during reconcile. | **Extends** — reuses `RegisterLeasedAddresses` for VPP lease preservation without layering synthetic VPP lifetimes; projects `info.OsName -> info.Name` when merging `leasedAddressSet()` so VPP Ze-created interfaces (`bond0`/`BondEthernet0`, `dum0`/`loop0`) spare their leases; adds VPP zero-lifetime reconcile unit tests and fixes the stale `learnedAddrSet` comment. |
| Owed-apply deferral state | `internal/component/iface/config_apply.go` (`applyIsOwed`, `applyOwedConfig`, `reconcileOnRegistryChange`) | Defers applies rejected with `ErrBackendNotReady` and replays them on `EventConnected`, but `reconcileOnRegistryChange` ignores `applyIsOwed()`. | **Extends** — adds `if applyIsOwed() { return }` at the entry of `reconcileOnRegistryChange`. |
| Linux control-plane interface resolver | `internal/component/iface/resolve_kernel.go` (`ResolveLinuxControl`), `internal/plugins/iface/vpp/host_side.go` (`LinuxControlDevice`) | Maps a logical interface name to the settled `placeOwn` LCP TAP device in Ze's network namespace on VPP, and to `binding.OsName` on kernel. | **Extends** — `v6Worker.openOnce` (`internal/plugins/iface/dhcp/dhcp_v6_linux.go`) resolves its Linux UDP socket device via `iface.ResolveLinuxControl` while retaining `binding.OsName` as `w.device` for `RegisterLeasedAddresses`. |
| Data-plane compatibility gate | `internal/component/iface/yang/ze-iface-conf.yang` (`container dhcpv6` `ze:backend`) and `internal/le/doc/yangcontract/dataplane_page.go` | Refuses `ze:backend "kernel"` nodes when `interface backend vpp` is selected and generates `docs/guide/dataplane-features.md`. | **Extends** — removes `ze:backend "kernel"` from `container dhcpv6` inside `grouping ipv6-host` so `container dhcpv6` inherits its enclosing interface kind's `ze:backend` gate (`walkBackendNode` narrowest-wins), permitting `dhcpv6` on VPP-capable kinds (`ethernet`, `bond`, `dummy`, `wireguard`, `vxlan`, VLAN units) while keeping kernel-only kinds (`pppoe-client`, `veth`, `cross-connect`, `bridge`, `xfrm`, `sit`/`ip6tnl` tunnels) refused on VPP; regenerates `docs/guide/dataplane-features.md`. |
| Local GoVPP generated binapi packages | `internal/component/l2tp/pppoe/dataplane/vpp/binapi/feature/` and `internal/le/build/vpp/declared_test.go` (`readVPPBinding`) | Holds GoVPP `binapi-generator v0.13.0`-generated bindings for VPP APIs absent from pinned `go.fd.io/govpp v0.13.0`; `readVPPBinding` inspects both `vendor/` and `github.com/ze-software/ze/.../binapi/...` packages and reads `// source: core/...` to recognize core APIs. | **Extends** — places `ip6_dad.ba.go` and `ip6_dad_rpc.ba.go` (`// source: core/ip6_dad.api.json`) at `internal/plugins/iface/vpp/binapi/ip6_dad/` importing `go.fd.io/govpp/api` and `go.fd.io/govpp/binapi/memclnt` directly. |
| Committed Go vendor patches | `internal/le/vendorpatch/patches/` (`govpp-z-stats-v26.patch`, `vendor_patch_test.go`, `upstream_test.go`) | Carries stamped Apache-2.0 diffs modifying existing files in pinned upstream Go modules (`vendor/<module>/...`). | **Does not apply** — `go.fd.io/govpp@v0.13.0` does not contain `binapi/ip6_dad`, so `go mod vendor` never lists `go.fd.io/govpp/binapi/ip6_dad` in `vendor/modules.txt`, `-mod=vendor` refuses the import, and `TestPatchedVendorModulesMatchUpstream` forbids vendor patches from modifying `vendor/modules.txt`. |
| DHCPv6 DAD polling and Decline engine | `internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go` (`v6Worker.checkDAD`, `v6DADOf`, `goneDuplicates`, `decline`) | Polls `iface.ReadAddressState` every 250 ms; declines on `DADFailed` or address gone while link is up; skips with one Warn when `DADReported` is false. | **Extends (unchanged consumer)** — already consumes `AddressState.DADReported`, `Tentative`, `DADFailed`, and `State` directly without modification once VPP reports them. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Shared machinery you use rather than rebuild | goroutine lifecycle | "A long-lived worker on a channel, never one per event" | agrees | Duplicate IPv6 address removal runs on one bounded long-lived worker goroutine owned by `monitor` and joined in `stop`, never spawning a goroutine per `IP6DadEvent`. |
| `ai/doors/system.md` | The core knows nothing, and everything registers | compile tags | "A compile tag is a boundary, and code MUST NOT reach across it." | agrees | All `ip6_dad` GoVPP code stays inside `ze_vpp`-gated `internal/plugins/iface/vpp`; always-on `internal/component/iface` and `internal/plugins/iface/dhcp` use only `iface.Backend`, `iface.ReadAddressState`, and `iface.ResolveLinuxControl`. |
| `docs/architecture/iface/logical-name-resolution.md` | Migrating a consumer couples its tests to a backend | `DADReported` contract | "`AddressState.DADReported` (from `InterfaceInfo.DADReported`) is true only when the backend reports each IPv6 address's DAD state in `Tentative` and `DADFailed`" | agrees | `vppBackendImpl.fillAddresses` sets `DADReported: true` only while `ip6_dad` monitoring is active, keeping it false whenever DAD enable/subscription has not succeeded. This spec updates the page's sentence stating VPP always answers `DADReported` false. |
| `docs/architecture/iface/logical-name-resolution.md` | Where the resolver lives, and what it returns | `ResolveLinuxControl` | "which returns `LinuxControlDevice{Name, Index}` in Ze's network namespace: on" | agrees | `v6Worker.openOnce` resolves its Linux UDP6 socket device through `iface.ResolveLinuxControl`, binding the settled `placeOwn` LCP TAP on VPP and failing closed when LCP is absent. |
| `docs/research/vpp-deployment-reference.md` | Facts | `ip6_dad` core API | "VPP v26.06 includes core IPv6 Duplicate Address Detection (`src/vnet/ip6-nd/ip6_dad.api` v1.0.0, `ip6_dad.c`, `ip6_dad_api.c`), disabled by default (`dad_enabled = false`, RFC 4862 defaults `dad_transmits_default = 1`, `dad_retransmit_delay_default = 1.0`). Enabling DAD via `ip6_dad_enable_disable` runs DAD on every added non-loopback, non-multicast IPv6 interface address and link-local change through the `ip6_dad_delegate_vft` link delegate; `want_ip6_dad_events` subscribes to `ip6_dad_event` notifications carrying `IP6_DAD_STATE_TENTATIVE`, `IP6_DAD_STATE_PREFERRED`, and `IP6_DAD_STATE_DUPLICATE`. On conflict, `handle_dad_conflict` emits `IP6_DAD_STATE_DUPLICATE` and leaves the duplicate IPv6 address configured on the interface, so the control plane must remove it." | agrees | Drives `startMonitor` enabling DAD with RFC 4862 defaults, subscribing to `ip6_dad_event`, tracking per-`(sw_if_index, addr)` state, and removing duplicate addresses from VPP on conflict. |
| `docs/research/vpp-deployment-reference.md` | Facts | `ip6_add_del_interface_address` & `ip_address_details` | "VPP v26.06 `ip_address_details` carries only `sw_if_index` and `prefix` with no address lifetime or DAD flags. `ip6_add_del_interface_address` (`src/vnet/ip/ip6_forward.c`) returns `VNET_API_ERROR_DUPLICATE_IF_ADDRESS` (`-127`) when adding an IPv6 address already present on the interface, `VNET_API_ERROR_ADDRESS_NOT_FOUND_FOR_INTERFACE` (`-60`) when deleting an absent address, and `VNET_API_ERROR_ADDRESS_NOT_DELETABLE` when deleting the interface's link-local address." | agrees | Drives unifying AC-1/AC-3 around `RegisterLeasedAddresses` (zero lifetime from `ip_address_details`), making `ReplaceAddressWithLifetime` tolerate an exact already-present prefix on the same interface, wrapping `ADDRESS_NOT_FOUND_FOR_INTERFACE` as `os.ErrNotExist`, and logging without retrying on link-local `ADDRESS_NOT_DELETABLE`. |
| `docs/research/vpp-deployment-reference.md` | Facts | `ip6_nd.c` conflict triggers | "In VPP v26.06 `icmp6_neighbor_solicitation_or_advertisement` (`src/vnet/ip6-nd/ip6_nd.c`), any received Neighbor Advertisement invokes `ip6_dad_na_received_dp` for its target address to fail an in-progress tentative DAD entry, and a received Neighbor Solicitation with a non-unspecified source address does the same; a Neighbor Solicitation with unspecified source (`::`) does not invoke `ip6_dad_na_received_dp`." | agrees | Guides the live VPP v26.06 deployment test (peer defends the duplicate address with an ICMPv6 Neighbor Advertisement) and bounds the RFC 4862 compliance annotation accurately (`RFC4862-5.4.3-1` simultaneous `::`-sourced NS limitation stays explicitly documented). |
| `docs/research/vpp-deployment-reference.md` | Facts | SLAAC on VPP LCP taps | "VPP v26.06 delivers zero IPv6 Router Advertisements to either a parent port LCP tap (`port0`) or its VLAN 100 sub-interface LCP tap (`port0.100`), and Linux learns zero SLAAC addresses on either device even with `accept_ra=2`, `autoconf=1`, and `disable_ipv6=0` active on both, while a direct kernel veth and VLAN 100 in the same container learn SLAAC addresses on both from the same FRR sender." | agrees | Confirms VPP has no SLAAC learned addresses, so `RegisterLeasedAddresses` plus `fe80::` link-local preservation covers all learned/leased addresses on VPP without a synthetic lifetime map. |
| `docs/architecture/le-tooling.md` | Design decisions | decision of plan/records/ruling-website-documentation-versions.md | "Publish development documentation under" | agrees | Unrelated to VPP IPv6 DAD and DHCPv6 wiring; left unchanged. |
| `docs/architecture/le-tooling.md` | Design decisions | decision of plan/records/ruling-website-feature-guides.md | "Use the feature catalogue for discovery, a primary" | agrees | Updates existing `docs/features/interfaces.md` and `docs/guide/vpp.md` rather than duplicating setup steps. |
| `docs/architecture/le-tooling.md` | Design decisions | decision of plan/records/ruling-website-config-validation.md | "Validate rendered examples using the checkout's daemon" | agrees | Keeps `docs/guide/dataplane-features.md` generated from YANG and validated by the CLI parser. |
| `docs/architecture/le-tooling.md` | Design decisions | decision of plan/records/ruling-codex-live-hooks.md | "For Codex CLI, use the in-process adapter and verified" | agrees | Unrelated to VPP IPv6 DAD and DHCPv6 wiring; left unchanged. |
| `docs/architecture/le-tooling.md` | Design decisions | decision of plan/records/ruling-le-and-ze-are-separate-programs.md | "`le` and `ze` are separate programs, and `le` contains" | agrees | Does not add any `ze` imports to `le` or touch `internal/le/`. |
| `docs/architecture/le-tooling.md` | Design decisions | decision of plan/records/ruling-le-and-ze-are-separate-programs.md | "`le` hands the building of an appliance image to" | agrees | Unrelated to VPP IPv6 DAD and DHCPv6 wiring; left unchanged. |
| `docs/features/interfaces.md` | Design decisions | decision of plan/records/ruling-ze-init-claims-discovered-devices.md | "`ze init` claims every discovered device by default" | agrees | Does not alter `ze init` device discovery or prompting. |
| `docs/features/interfaces.md` | Design decisions | decision of plan/records/ruling-ze-init-claims-discovered-devices.md | "`ze init --confirm` takes only an explicit answer" | agrees | Does not alter `ze init` device discovery or prompting. |
| `docs/features/interfaces.md` | Design decisions | decision of plan/records/ruling-no-request-interface-mutations.md | "Interface admin state (`up`/`down`), MTU, MAC address" | agrees | Adds no imperative `request interface` mutation command or RPC. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of cdabe863df | "Ze excludes BGP route-flap dampening (RFC 2439)" | agrees | Does not touch BGP route re-advertisement, dampening, or peer link-scope publication. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of bf104f2713 | "Interface and neighbor change re-advertisement runs" | agrees | Does not touch BGP route re-advertisement, dampening, or peer link-scope publication. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 1aa3014b9a | "The unit of an interface or neighbor change" | agrees | Does not touch BGP route re-advertisement, dampening, or peer link-scope publication. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 1aa3014b9a | "A peer's link scope is published by the watch fan-out" | agrees | Does not touch BGP route re-advertisement, dampening, or peer link-scope publication. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of plan/records/ruling-vpp-control-and-recovery.md | "A commit that removes an address BGP uses is refused." | agrees | Does not change BGP commit-time address checks or dormant-peer handling; VPP duplicate removal emits `EventAddrRemoved` through the existing monitor event stream. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of plan/records/ruling-vpp-control-and-recovery.md | "The loss of its local address does not stop an" | agrees | Does not change BGP commit-time address checks or dormant-peer handling; VPP duplicate removal emits `EventAddrRemoved` through the existing monitor event stream. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/audit-command-pipe-vs-subcommand.md, plan/records/audit-presentation-pipes.md | "The pipe wins: a command path names the subject and" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 69944ce197, a3e50d5b37, 938a56772d, 2e8d9c853b | "A pipe operation works on the answer of the command before it. It may narrow" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-bgp-graceful-restart-marker.md | "When BGP graceful restart is enabled, reserve storage" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-table-layout-and-single-row.md | "In `\| text` and `\| table` output, a record holding" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-table-layout-and-single-row.md, plan/records/ruling-cli-structured-tree-and-pipes.md | "`show bgp peer` and `show bgp family` are retired into" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-no-request-interface-mutations.md | "Interface admin state (`up`/`down`), MTU, MAC address" | agrees | Adds no CLI `request interface` mutation command and preserves existing shell `ze interface` behavior. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-ze-interface-mutations-follow-config.md | "The shell commands `ze interface up`, `down`, `mtu`" | agrees | Adds no CLI `request interface` mutation command and preserves existing shell `ze interface` behavior. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "Each operational subject owns one rich, logically" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "`\| status` and `\| summary` are standard pipe" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "Human rendering (`\| text` and `\| table`) fits the" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-show-bgp-decoration-inside-keyed-rows.md, plan/records/ruling-cli-structured-tree-and-pipes.md | "Identity-keyed maps no longer exist in `show bgp*` or" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-show-bgp-peer-and-address-keys.md, 8be63d3119 | "`peer` vs `address` field names across all five `show bgp`" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-show-bgp-rib-attributes-nested.md, 8be63d3119 | "Uniform route payload shape and pipe lookup: every BGP" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "Every command that has `\| limit` keys declares one" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "When the one word typed after a command names a view" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of ai/rules/principles.md, ai/META-DECISIONS.md "Goal and scope" | "A word left over after a command's declared grammar" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "Every command declares, for each of its `\| limit`" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "On `show bgp` and `show bgp rib`, whose `\| limit family`" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "Before the first release Ze owes no backward" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "A command may not register a view (a pipe operation or" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "A configured object whose name is the word of a child" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "The one word typed after `show bgp rib` is an IP form" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "`\| limit` is pre-processing: it narrows the command's" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "The BGP peers are their own subject, `show bgp peer`" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "`show bgp peer` answers the peer rows themselves, a" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "`show bgp \| summary` answers the BGP summary as the" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "In `\| text` and `\| table`, the state cell of each" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "A transition row of `show bgp peer \| history` names" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "Every operational JSON key and every displayed CLI" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "On `show bgp peer`, the default key is `name`. `show bgp peer Check`" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "Thomas said (voice-transcribed) “we also want to be" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "On `show bgp peer`, `\| limit asn 65001` selects peers" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of plan/records/ruling-cli-structured-tree-and-pipes.md | "On `show bgp peer`, `name` selects a configured name" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of internal/component/bgp/plugins/cmd/commit/announce.go | "A named commit holds announcements through its own" | agrees | Adds no new operational command, pipe verb, selector, or BGP `show` schema change. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of plan/records/ruling-bgp-family-keyword.md, plan/records/ruling-cli-structured-tree-and-pipes.md | "The token-position rule for operational commands stays" | agrees | Adds no new CLI command verb or BGP configuration path. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of plan/records/ruling-nest-bgp-feature-config.md | "The BGP Egress Peer Engineering and link-state" | agrees | Adds no new CLI command verb or BGP configuration path. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of plan/release/fixes/spec-explicit-plugin-and-attach-config.md | "Every engine operation names the message it carries or" | agrees | Does not add or modify plugin bus operations, boot optionality, or ExaBGP grants. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of plan/release/fixes/spec-bus-observer-delivery-decoupling.md | "Engine-to-plugin event delivery never drops events on" | agrees | VPP duplicate removal runs on a dedicated worker channel inside `monitor` without blocking or dropping engine-to-plugin event delivery. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of plan/records/ruling-optional-plugin-boot-failure.md | "At boot, a plugin that only an optional dependency" | agrees | Does not add or modify plugin bus operations, boot optionality, or ExaBGP grants. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of ad3635b590, ai/META-DECISIONS-SITUATIONAL.md "ExaBGP compatibility" | "Narrow exception to the 2026-11-23 bus-filter profile" | agrees | Does not add or modify plugin bus operations, boot optionality, or ExaBGP grants. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of c232618b64 | "we should use/store the hash of the yang we" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of e850df41b4 | "A fresh download generates the built-in YANG cache on" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of docs/guide/cli.md | "The interactive CLI and config editor follow shell key" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-yang-client-settings-owned-by-feature.md, 2e906bc21b | "The settings a client gives feature X (the BFD timers" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-bgp-bfd-leaves-in-bfd-augment.md, 8be63d3119 | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-bfd-client-grammar-one-form.md, 8be63d3119 | "BFD client grammar across BGP, OSPFv2/OSPFv3, and" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-session-adoption-and-file-mode-stored-name.md, e3bdadf591 | "A session editor (SSH, attached console) offers" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-session-adoption-and-file-mode-stored-name.md, e3bdadf591 | "The adoption offer is by identity (account and" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-session-adoption-and-file-mode-stored-name.md, e3bdadf591 | "Adopting requires the `config set` permission, the one" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-session-adoption-and-file-mode-stored-name.md, e3bdadf591 | "Only the sessions of the same user and the same origin" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-session-adoption-and-file-mode-stored-name.md | "The config editor's session verbs are verb first" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-service-source-lists-checked-on-the-socket.md | "The allow and deny source lists of a service are" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-service-source-lists-checked-on-the-socket.md | "WireGuard, whose socket the kernel holds, offers the" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "`policy { address-group <name> }` is Ze's one named" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "Refuse the commit: a deny, drop or reject rule that" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "One keyword, `none`, may stand alone in any address" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "A deny, drop or reject rule whose own address list is" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "The row above that begins "One keyword, `none`" is" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "Every named definition a config references by `@name`" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "An address group names each source of its members by" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "A list may name a defined empty group alongside other" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "Keep `address-group` with `cidr`, `port-group` with" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "A nonempty group with no address of the table’s family" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "The longest matching prefix wins across service" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "Equal-length matches on both service lists deny" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "A management access change that would lock out the" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "Protect the entire `policy` root against data-plane" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "Investigate chained set lookups and XFRM marks before" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "An address group has at most one membership source" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "An address group `url` accepts HTTP and HTTPS without" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "Use the group-level `invert yes` modifier for the" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "`invert yes` applies to `cidr`, `dns`, `url`" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "The 2026-12-12 row above is narrowed under the Linux" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "Add `policy { address-pair-group <name> { pair <id> { source <cidr\|host>; destination <cidr\|host>; } } }`" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "Add `external` as a 6th mutually exclusive" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "The two 2026-12-18 rows above are superseded where" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 5916dd6dc3 | "When the same YANG structure or type is needed in two" | agrees | Edits only the `ze:backend` extension on existing `container dhcpv6`; duplicates no YANG grouping or typedef. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/records/ruling-yang-reuse.md | "Use `tcp-mss` for the fixed MSS in firewall and policy" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of ai/META-DECISIONS.md "Code and dependencies" | "Every service that contacts a configured server states" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of ai/META-DECISIONS.md "Code and dependencies" | "The source address of the row above is set on each" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of ai/META-DECISIONS.md "Code and dependencies" | "Ze has no built-in server. It contacts no outside" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of ai/META-DECISIONS.md "Code and dependencies" | "An IPsec peer that Ze connects to follows the source" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of ai/META-DECISIONS.md "Code and dependencies" | "Completion lists the well-known public DNS servers" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 1cb2f6f1df | "On a service that binds its own listeners (`service dns-resolver`" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of plan/release/fixes/spec-start-from-an-accepted-configuration.md | "The 2026-12-12 `policy` root protection row above" | agrees | Does not alter YANG editor sessions, policy groups, service ACLs, or outbound `source-address` rules. |
| `docs/architecture/fleet-config.md` | Design decisions | decision of plan/release/features/spec-fleet-1-device-registry.md | "A reload that changes the certificate a serving hub's" | agrees | Does not touch fleet hub certificate reloads or offline fleet provisioning. |
| `docs/architecture/fleet-config.md` | Design decisions | decision of plan/post-release/features/spec-fleet-ui-6-config-rollout-audit-admin.md | "Thomas chose “Allow first provisioning and later edits" | agrees | Does not touch fleet hub certificate reloads or offline fleet provisioning. |
| `docs/architecture/provisioning/image-server.md` | Design decisions | decision of ai/META-DECISIONS.md "Code and dependencies" | "An enabled image server names the interfaces it" | agrees | Does not touch the provisioning image server. |
| `docs/architecture/update-building.md` | Design decisions | decision of ai/META-DECISIONS.md "Protocol and RFC scope", rfc/corrections/rfc8955.md | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop" | agrees | Does not touch BGP UPDATE building or FlowSpec next-hop encoding. |
| `docs/architecture/update-building.md` | Design decisions | decision of 1aa3014b9a, 5ed2251524 | "A condition-flip rebuild of a direct row" | agrees | Does not touch BGP UPDATE building or FlowSpec next-hop encoding. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of docs/architecture/config/syntax.md, c52041836e | "The short form at the edge of the tree is a screen" | agrees | Does not change config syntax formatting, editor hints, deactivation rules, or BGP validation. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of docs/architecture/config/syntax.md, c52041836e | "A list the printer groups into one multi-entry block" | agrees | Does not change config syntax formatting, editor hints, deactivation rules, or BGP validation. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of plan/post-release/features/spec-finish-web-cli-ux.md | "A validation hint whose line is the line that opens a" | agrees | Does not change config syntax formatting, editor hints, deactivation rules, or BGP validation. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of plan/release/fixes/spec-editor-refusal-names-the-active-entry.md | "A deactivated list entry never shares its key with" | agrees | Does not change config syntax formatting, editor hints, deactivation rules, or BGP validation. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of plan/records/ruling-session-adoption-and-file-mode-stored-name.md | "`ze config edit -f` refuses a config name the folder's" | agrees | Does not change config syntax formatting, editor hints, deactivation rules, or BGP validation. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of plan/records/ruling-bgp-md5-password-bound-to-the-peer-address.md | "`connection md5` of a BGP peer, a group and a dynamic" | agrees | Does not change config syntax formatting, editor hints, deactivation rules, or BGP validation. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of docs/architecture/config/syntax.md | "A BGP configuration where the address of a single peer" | agrees | Does not change config syntax formatting, editor hints, deactivation rules, or BGP validation. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of plan/records/ruling-bgp-peer-failures-and-retry.md | "A duplicate watchdog route, or a watchdog route of an" | agrees | Does not change config syntax formatting, editor hints, deactivation rules, or BGP validation. |
| `docs/architecture/core-design.md` | Design decisions | decision of 1f82b2727d | "A commit fails when it configures a feature that" | agrees | Removing `ze:backend "kernel"` from `container dhcpv6` inside shared `grouping ipv6-host` lets `dhcpv6` inherit its enclosing parent's `ze:backend` gate (`walkBackendNode` narrowest-wins): VPP-supported kinds (`ethernet`, `bond`, `dummy`, `wireguard`, `vxlan`, VLAN units) accept `dhcpv6` because this spec wires DHCPv6 through VPP's `iface.Backend` (address install, VPP `ip6_dad`, duplicate removal) and `ResolveLinuxControl` (LCP TAP), while every kernel-only kind (`pppoe-client`, `veth`, `cross-connect`, `bridge`, `xfrm`, `sit`/`ip6tnl` tunnels) and kernel-only leaf (`autoconf`, `accept-ra`, IPv4 `dhcp`) remains refused under `backend vpp`. |
| `docs/architecture/core-design.md` | Design decisions | decision of 1f82b2727d | "A configuration that holds such a mismatch is refused" | agrees | Keeps the single YANG `ze:backend` walk across start, commit, reload, and validate. |
| `docs/architecture/core-design.md` | Design decisions | decision of 1f82b2727d | "The VPP firewall verifier, not a YANG annotation" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of 1f82b2727d | "Every data-plane selector names the plane it programs" | agrees | Keeps `kernel` and `vpp` as the only data-plane names; removes `ze:backend "kernel"` from `container dhcpv6` rather than introducing any new or retired backend name. |
| `docs/architecture/core-design.md` | Design decisions | decision of a7f7eb14d2 | "BGP egress next-hop rewriting belongs exclusively in" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of 390086adb8, ce33b20113 | "Egress export chains configure next-hop rewriting" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of 390086adb8 | "Built-in `next-hop:auto`, `next-hop:self`, and" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of 390086adb8 | "Within an export chain, explicit next-hop sets" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of 390086adb8, ce33b20113 | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of 390086adb8 | "Auto-appended trailing `next-hop:auto` applies only to" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of ee8d115eb6, plan/release/fixes/spec-bus-2-implied-display-and-grant-refusals.md | "Every automatic filter-chain member Ze inserts — both" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of plan/records/ruling-ze-always-starts.md | "Ze always starts. The configuration of one service" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of plan/records/ruling-ze-always-starts.md | "The rule of 2026-11-23 above, that a configuration" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of plan/records/ruling-essential-services-hold-boot.md | "The two rows of 2026-11-26 above hold for the" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of plan/records/ruling-essential-services-hold-boot.md | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of 081d7ffaab | "When a plugin whose `mandatory` value is `yes` fails" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of plan/records/ruling-essential-services-hold-boot.md | "Keep existing plugin failure handling. This supersedes" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of plan/records/ruling-filter-definition-subscriber-peer-list.md | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of plan/records/ruling-reactor-lock-released-before-peer-write.md | "The two reactor commands that write to a peer's" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of plan/records/ruling-bgp-peer-failures-and-retry.md | "An incomplete BGP peer definition, an undecodable peer" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of plan/records/ruling-bgp-peer-failures-and-retry.md | "An accepted configuration commit retries every BGP" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of plan/records/ruling-firewall-address-leaf-list.md | "A firewall term's `source-address` and" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of 3785954002 | "Table-0 MPLS ingress pushes flow through `locrib` and" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of plan/records/ruling-authz-builtin-profiles.md | "Ze provides the built-in `admin` and `read-only`" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of plan/records/ruling-policy-address-group-everywhere.md | "A BGP prefix-list entry may name an address group" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of plan/records/ruling-shared-router-id-default.md | "Ze accepts by default a second BGP session whose" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of plan/release/fixes/spec-start-from-an-accepted-configuration.md | "Ze never starts with a policy route (`policy route`)" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of plan/release/fixes/spec-start-from-an-accepted-configuration.md | "The two 2026-11-26 and 2026-11-29 rows above stand" | agrees | Out of scope for interface VPP DAD and DHCPv6; unchanged. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/post-release/features/spec-vpp-failure-lifecycle.md | "Ze refuses to run VPP unmanaged. When VPP is external" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/post-release/features/spec-vpp-failure-lifecycle.md | "Ze knows how to manage and restart an external VPP: through a systemd unit, or" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/post-release/features/spec-vpp-failure-lifecycle.md | "After a failure, when the VPP process is alive, forwarding continued, and Ze" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/post-release/features/spec-vpp-failure-lifecycle.md | "When VPP could have crashed or stopped forwarding, Ze" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/post-release/features/spec-vpp-failure-lifecycle.md | "One timer: the alive test and the loss declaration use" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/post-release/features/spec-vpp-failure-lifecycle.md | "As soon as a loss is declared, Ze makes sure the" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/post-release/features/spec-vpp-failure-lifecycle.md | ""Recovered" has exactly two forms. (1) Inside the" | agrees | Preserves both recovery forms; on VPP reconnect `LoadBackend("vpp")` and `StartMonitor` re-enable `ip6_dad` and re-subscribe `WantIP6DadEvents`. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/post-release/features/spec-vpp-failure-lifecycle.md | "Blackholing during the restart is accepted. Routes are" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/post-release/features/spec-vpp-failure-lifecycle.md | "systemd configuration: Ze cannot be sure that an OS" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/post-release/features/spec-vpp-failure-lifecycle.md | "Two limits. The alive test and the loss declaration" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/post-release/features/spec-vpp-failure-lifecycle.md | "Form (1) adopts on the presence of data ("We should" | agrees | Preserves both recovery forms; on VPP reconnect `LoadBackend("vpp")` and `StartMonitor` re-enable `ip6_dad` and re-subscribe `WantIP6DadEvents`. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/post-release/features/spec-vpp-failure-lifecycle.md | "A recovery deadline and a crash-loop limit (N restarts" | agrees | Preserves both recovery forms; on VPP reconnect `LoadBackend("vpp")` and `StartMonitor` re-enable `ip6_dad` and re-subscribe `WantIP6DadEvents`. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/post-release/features/spec-vpp-failure-lifecycle.md | "After a withdrawal Ze keeps retrying recovery with a" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/post-release/features/spec-vpp-failure-lifecycle.md | "The VPP loss itself triggers no withdrawal: no" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/post-release/features/spec-vpp-failure-lifecycle.md | "A process on VPP's API socket whose pidfd does not resolve to the configured systemd unit is reported, never" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/release/delivery/spec-vpp-embedded-runtime.md | "Ze's own VPP build is always installed with Ze: no" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/release/delivery/spec-vpp-embedded-runtime.md | "Ze starts only its own VPP, the one installed with Ze." | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/release/delivery/spec-vpp-embedded-runtime.md | "Every Ze patch is ported to VPP version 26, and that" | agrees | Targets VPP v26.06 core `ip6_dad` API directly; requires no VPP C patch. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/release/delivery/spec-vpp-embedded-runtime.md | "Every appliance image carries Ze's VPP, test images" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/release/delivery/spec-release-build.md | "The DEB "built the usual Debian way" of the row "Ze's" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/post-release/features/spec-vpp-embedded-runtime.md | "VPP is post-release. The first release ships the Linux" | agrees | Spec lives under `plan/post-release/features/`, `ze_vpp`-gated, keeping first-release pages clear of VPP support claims. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/records/ruling-vpp-control-and-recovery.md | "Ze starts VPP only in a way that it controls: it" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/records/ruling-vpp-control-and-recovery.md | "Who starts VPP and which VPP runs are two questions." | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/records/ruling-vpp-control-and-recovery.md | "On a Linux server the `ze` program carries Ze's VPP" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/records/ruling-vpp-control-and-recovery.md | "Without Ze's own VPP, Ze refuses to run the VPP" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/records/ruling-vpp-control-and-recovery.md | "A DEB, an RPM and every other package carry the same" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/records/ruling-vpp-control-and-recovery.md | "Ze does not work with a VPP that is not its own: it" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/records/ruling-vpp-control-and-recovery.md | "The time between two tries to start VPP doubles, up to" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/records/ruling-vpp-control-and-recovery.md | "After a withdrawal for repeated crashes, the" | agrees | Does not alter VPP supervision, packaging, liveness timers, or recovery policy. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of plan/records/ruling-interop-scoped-kernel-capabilities.md | "Each Docker interop suite and scenario checks only the" | agrees | Does not change Docker interop kernel-capability gating or ExaBGP/VPN interop tests. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of e5f81a992f, 64fdde8592 | "End the historical 4.2 api-flow comparison when the" | agrees | Does not change Docker interop kernel-capability gating or ExaBGP/VPN interop tests. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of ede0b9630d, 5844138922 | "Repair the scoped VPN helper startup race in spec #4." | agrees | Does not change Docker interop kernel-capability gating or ExaBGP/VPN interop tests. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 52d4c03aec, fb60a51531 | "With no daemon running, a command that parses a config" | agrees | Does not change external plugin query mode or routing-plugin VRF architecture. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of plan/records/ruling-vrf-single-process-protocols.md | "Every Ze routing plugin (`bgp`, `bgp-rib`, `bgp-rpki`" | agrees | Does not change external plugin query mode or routing-plugin VRF architecture. |
| `standards/rfc/short/rfc9915.md` | Compliance Checklist | `RFC9915-18.2.10.1-1` | "[RFC9915-18.2.10.1-1] [MUST] The client MUST perform duplicate address detection as per Section 5.4 of [RFC4862], which does list some exceptions, on each of the received addresses in any IAs on which it has not performed duplicate address detection during processing of any of the previous Reply messages from the server. (§18.2.10.1)" | agrees | Enabling VPP `ip6_dad`, surfacing `DADReported: true` + `Tentative`/`DADFailed`, and removing duplicate addresses lets `v6Worker.checkDAD` perform RFC 9915 §18.2.10.1 DAD and send Decline on VPP as well as kernel. |
| `standards/rfc/short/rfc4862.md` | Compliance Checklist | `RFC4862-5.4-1` | "[RFC4862-5.4-1] [MUST] Duplicate Address Detection MUST be performed on all unicast addresses prior to assigning them to an interface, regardless of whether they are obtained through stateless autoconfiguration, DHCPv6, or manual configuration (§5.4)" | agrees | Enabling VPP global `ip6_dad` performs DAD on every added unicast IPv6 address (DHCPv6, static, and link-local) on VPP. |
| `standards/rfc/short/rfc4862.md` | Compliance Checklist | `RFC4862-5.4.5-1` | "[RFC4862-5.4.5-1] [MUST NOT] A tentative address that is determined to be a duplicate as described above MUST NOT be assigned to an interface (§5.4.5)" | agrees | Because VPP v26.06 `handle_dad_conflict` leaves a duplicate configured, the VPP backend removes the duplicate IPv6 address on `IP6_DAD_STATE_DUPLICATE` and logs an error. |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` — Platform-wide registration, process-boundary, goroutine lifecycle, and compile-tag boundaries
  → Constraint: All GoVPP/VPP `ip6_dad` code stays behind `ze_vpp` in `internal/plugins/iface/vpp`; duplicate removal uses one long-lived worker channel owned by `monitor`, never one goroutine per event.
- [ ] `docs/architecture/iface/logical-name-resolution.md` — Logical name resolver, `ResolveLinuxControl`, and `AddressState.DADReported` contract
  → Decision: `v6Worker.openOnce` binds its Linux UDP6 socket on `iface.ResolveLinuxControl` (settled `placeOwn` LCP TAP on VPP, `OsName` on kernel) while keeping `binding.OsName` as `w.device` for `RegisterLeasedAddresses`.
  → Constraint: `InterfaceInfo.DADReported` MUST remain false whenever VPP `ip6_dad` is not enabled and subscribed, so a flagless address is never read as unique without active DAD.
- [ ] `docs/research/vpp-deployment-reference.md` — VPP v26.06 `ip6_dad` API facts, `ip6_forward.c` address errors, GoVPP channel pool (`channelSet`), and LCP behavior
  → Constraint: GoVPP `Unsubscribe()` closes `notifChan` (`vendor/go.fd.io/govpp/core/channel.go`), so `SwInterfaceEvent` and `IP6DadEvent` MUST subscribe on two distinct Go channels; `handleEvent`/`handleDADEvent` MUST NEVER acquire `opMu` (strict lock order: `opMu -> ensureChannel -> addressMu -> ... -> monMu -> publicationMu -> names.mu`).
- [ ] `internal/component/l2tp/pppoe/dataplane/vpp/binapi/feature/` and `internal/le/build/vpp/declared_test.go` — Local GoVPP generated binapi package pattern and `TestBackendPluginAPIsAreDeclared` core API recognition
  → Constraint: `internal/plugins/iface/vpp/binapi/ip6_dad/` carries Apache-2.0 `binapi-generator v0.13.0` output with `// source: core/ip6_dad.api.json`, keeping `go.mod` pinned at `go.fd.io/govpp v0.13.0` and compiling cleanly under `-mod=vendor`.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc9915.md` and `standards/rfc/full/rfc9915.txt` (§18.2.8, §18.2.10.1) — DHCPv6 client DAD and Decline obligations
  → Constraint: RFC 9915 §18.2.10.1 mandates DAD per RFC 4862 §5.4 on each new IA address before use and Decline (§18.2.8) if duplicate; §18.2.8 forbids using a declined address as source address.
- [ ] `standards/rfc/short/rfc4862.md` and `standards/rfc/full/rfc4862.txt` (§5.4, §5.4.5) — IPv6 DAD procedure and failure handling
  → Constraint: RFC 4862 §5.4 requires DAD on all unicast addresses; §5.4.5 forbids assigning a duplicate tentative address and recommends logging a system management error. VPP v26.06 `ip6_dad.c` keeps the duplicate configured, so Ze MUST delete it on `IP6_DAD_STATE_DUPLICATE`.

**Key insights:**
- VPP v26.06 `ip6_dad` is a **core** VPP API (`source: core/ip6_dad.api.json`), requiring zero extra plugins in `startup.conf` and zero VPP C patches.
- Pre-marking newly added non-loopback/non-multicast IPv6 addresses `Tentative` synchronously in `AddAddress`/`ReplaceAddressWithLifetime` (before `SwInterfaceAddDelAddress`) closes the race where `v6Worker.checkDAD()` polls `GetInterface` before `IP6DadEvent(TENTATIVE)` drains from GoVPP's notification channel.
- VPP's `ip6_add_del_interface_address` returns `VNET_API_ERROR_DUPLICATE_IF_ADDRESS` (`-127`) when re-adding an address already on an interface; `ReplaceAddressWithLifetime` must detect an exact existing prefix on the same interface as an idempotent refresh so DHCPv6 Renew does not fail.
- `reconcileOnRegistryChange` currently ignores `applyIsOwed()`, causing registry events during a deferred VPP apply to target uncreated devices.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/iface/vpp/query.go` — `fillAddresses` / `addrInfoOf` read IPv4/IPv6 prefixes via `IPAddressDump`, set `AddressesRead = true`, leave `DADReported = false` and `ValidLifetime = 0`.
- [ ] `internal/plugins/iface/vpp/ifacevpp.go` — `AddAddress` sends `SwInterfaceAddDelAddress{IsAdd: true}`; `ReplaceAddressWithLifetime` ignores lifetimes and calls `AddAddress` (failing with `DUPLICATE_IF_ADDRESS` on renewal); `RemoveAddress` sends `SwInterfaceAddDelAddress{IsAdd: false}` without wrapping `ADDRESS_NOT_FOUND_FOR_INTERFACE` as `os.ErrNotExist`.
- [ ] `internal/plugins/iface/vpp/monitor.go` — `startMonitor` subscribes only to `SwInterfaceEvent` (`WantInterfaceEvents`); does not enable VPP `ip6_dad` or subscribe to `IP6DadEvent`.
- [ ] `internal/plugins/iface/dhcp/dhcp_v6_linux.go` and `dhcp_v6_attach_linux.go` — `openOnce` dials `iface.Resolve` (`OsName`) instead of `iface.ResolveLinuxControl`; `checkDAD` reads `iface.ReadAddressState` and drops pending addresses undeclined via `dadUnreported(errDADNotReported)` when `DADReported` is false; `registerLeased` already registers all live DHCPv6 addresses with `iface.RegisterLeasedAddresses`.
- [ ] `internal/component/iface/config_apply.go` — `reconcileOnReadyWithJournal` merges `learnedAddrSet` and `leasedAddressSet()` to spare registered leases and unconfigured `fe80::` link-locals; `reconcileOnRegistryChange` loads `activeCfg` and calls `reconcileOnReady` without checking `applyIsOwed()`.
- [ ] `internal/component/iface/yang/ze-iface-conf.yang` — `container dhcpv6` carries `ze:backend "kernel"`.
- [ ] `internal/le/vendorpatch/vendor_patch_test.go` — enforces all patches under `internal/le/vendorpatch/patches/` are applied in `vendor/` in lexical order.

**Behavior to preserve:**
- Kernel backend DAD (`ifacenetlink`), `v6Worker.checkDAD` decline/move/rebind logic, and all existing `iface-dhcp` kernel tests remain unchanged.
- `GetLink` still issues zero `IPAddressDump` calls and leaves `AddressesRead` and `DADReported` false.
- A VPP backend whose monitor has not started or whose VPP refused `ip6_dad` setup keeps `DADReported == false` (refuse-by-default), preserving `TestVPPGetInterfaceReportsAddresses` without weakening.
- `reconcileOnRegistryChange` while `applyIsOwed() == false` still runs `reconcileOnReady` immediately.
- Kernel-only interface leaves (`autoconf`, `accept-ra`, IPv4 `dhcp`, `pppoe-client`) remain `ze:backend "kernel"`.

**Behavior to change:**
- Add `internal/plugins/iface/vpp/binapi/ip6_dad/` (`ip6_dad.ba.go`, `ip6_dad_rpc.ba.go` generated by `binapi-generator v0.13.0` for VPP `26.06-release`, `// source: core/ip6_dad.api.json`).
- Enable VPP global `ip6_dad` and subscribe to `IP6DadEvent` in `vpp/monitor.go`; track per-`(sw_if_index, addr)` DAD state in `vpp/dad.go`; pre-mark added unicast IPv6 addresses `Tentative`; remove duplicate IPv6 addresses on `IP6_DAD_STATE_DUPLICATE` via a dedicated monitor worker; surface `DADReported: true`, `Tentative`, and `DADFailed` in `fillAddresses`.
- Make `vppBackendImpl.ReplaceAddressWithLifetime` treat an exact already-present prefix on the same interface as an idempotent refresh; wrap `ADDRESS_NOT_FOUND_FOR_INTERFACE` as `os.ErrNotExist` in `vppBackendImpl.RemoveAddress`.
- Update `v6Worker.openOnce` to dial `iface.ResolveLinuxControl(w.c.ifaceName)` while keeping `w.device = binding.OsName`; remove `ze:backend "kernel"` from `container dhcpv6` in `ze-iface-conf.yang` (so it inherits its parent's gate without overriding kernel-only interface kinds) and regenerate `docs/guide/dataplane-features.md`.
- Guard `reconcileOnRegistryChange` with `if applyIsOwed() { return }`, map `info.OsName -> info.Name` when merging `leasedAddressSet()` into `learnedAddrs` in `reconcileOnReadyWithJournal`, and add VPP zero-lifetime lease reconcile unit coverage.

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- VPP monitor startup (`vppBackendImpl.StartMonitor`) enables VPP core DAD (`IP6DadEnableDisable`) and subscribes to `IP6DadEvent` (`WantIP6DadEvents`).
- DHCPv6 client (`v6Worker`) opens its Linux UDP6 socket on the interface's LCP TAP (`iface.ResolveLinuxControl`), registers leased addresses (`iface.RegisterLeasedAddresses`), installs leased IPv6 addresses (`iface.ReplaceAddressWithLifetime`), and polls `iface.ReadAddressState` every 250 ms (`checkDAD`).
- Owned-address registry mutations (`RegisterOwnedAddresses` / `UnregisterOwnedAddresses`) trigger `reconcileOnRegistryChange`.

### Transformation Path
1. `startMonitor` subscribes `m.dadNotif` to `&ip6_dad.IP6DadEvent{}`, sends `WantIP6DadEvents{EnableDisable: true}`, sends `IP6DadEnableDisable{Enable: true, DadTransmits: 1, DadRetransmitDelay: 1.0}`, starts the monitor loop and duplicate-removal worker, and sets `b.dad.setActive(true)`.
2. When `AddAddress` or `ReplaceAddressWithLifetime` installs a new non-loopback, non-multicast IPv6 address while `b.dad.active()` is true, it records `(idx, addr) -> dadStateTentative` before sending `SwInterfaceAddDelAddress{IsAdd: true}` (clearing the mark if the RPC fails with a definitive error).
3. VPP's `ip6_dad_delegate_addr_add` runs DAD, transmitting DAD NS and emitting `IP6DadEvent`: `TENTATIVE` (state stays tentative), `PREFERRED` (state transitions to `dadStatePreferred`), or `DUPLICATE` (state transitions to `dadStateDuplicate`, ERROR logged per RFC 4862 §5.4.5, and `(idx, addr)` queued to the duplicate-removal worker).
4. The duplicate-removal worker acquires `opMu -> addressMu`, queries `IPAddressDump(idx, true)` for the address's prefix length, sends `SwInterfaceAddDelAddress{IsAdd: false}` (ignoring `ADDRESS_NOT_FOUND_FOR_INTERFACE`, logging without retry on link-local `ADDRESS_NOT_DELETABLE`), and emits `EventAddrRemoved`.
5. `GetInterface`/`ListInterfaces` -> `fillAddresses` reads `IPAddressDump` and overlays `b.dad.state(idx, addr)` onto `AddrInfo.Tentative` / `AddrInfo.DADFailed`, setting `info.DADReported = b.dad.active()`.
6. `v6Worker.checkDAD` reads `iface.ReadAddressState(w.c.ifaceName)`: `Tentative` keeps polling, `DADFailed` (or address removed while link is up, confirmed by second read) triggers `w.decline(duplicates)` which removes the address from the lease, updates `RegisterLeasedAddresses`, and transmits a DHCPv6 Decline; `v6DADUnique` marks the address accepted.
7. `reconcileOnRegistryChange` checks `if applyIsOwed() { return }` before calling `reconcileOnReady`, deferring owned-address reconciliation until `applyOwedConfig` runs on VPP connect.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `iface-dhcp` ↔ `iface` | Same-process calls (`iface.ResolveLinuxControl`, `iface.Resolve`, `iface.RegisterLeasedAddresses`, `iface.ReplaceAddressWithLifetime`, `iface.ReadAddressState`, `iface.RemoveAddress`) | Yes (existing boundary; `iface-dhcp` already refuses external mode in `register.go`) |
| `iface` ↔ `ifacevpp` | `iface.Backend` interface + `iface.LinuxControlBackend` optional seam (`ze_vpp`-gated registration) | Yes |
| `ifacevpp` ↔ VPP v26.06 | GoVPP binary API over `/run/vpp/api.sock` (`ip6_dad` core API v1.0.0 + `interface` + `ip`) | Yes (CRCs matched against pinned v26.06; live proof via `TestVPPDHCPv6DADDeployment`) |

### Integration Points
- `internal/plugins/iface/vpp/monitor.go` (`startMonitor`, `stop`, `run`) — integrates `ip6_dad` subscription and duplicate-removal worker alongside `SwInterfaceEvent`.
- `internal/plugins/iface/vpp/query.go` (`fillAddresses`) — overlays `dadTracker` state and sets `DADReported`.
- `internal/plugins/iface/vpp/ifacevpp.go` (`AddAddress`, `ReplaceAddressWithLifetime`, `RemoveAddress`, `evictMissingLocked`, `Close`) and `delete.go` — pre-marks tentative, handles idempotent renewal, wraps `ADDRESS_NOT_FOUND_FOR_INTERFACE`, and reclaims per-index DAD state.
- `internal/plugins/iface/dhcp/dhcp_v6_linux.go` (`openOnce`) — uses `iface.ResolveLinuxControl` for socket binding.
- `internal/component/iface/config_apply.go` (`reconcileOnRegistryChange`, `reconcileOnReadyWithJournal`) — adds `applyIsOwed()` guard and projects `info.OsName -> info.Name` for `leasedAddressSet()`.
- `internal/component/iface/yang/ze-iface-conf.yang` (`container dhcpv6`) — removes `ze:backend "kernel"` so it inherits its enclosing interface kind's `ze:backend` gate.

### Changed-Wire Census

Search scope: searched `internal/`, `cmd/`, `pkg/`, `test/`, `docs/`, `vendor/go.fd.io/govpp/binapi/`, and `third_party/` for `ip6_dad`, `DADReported`, `ReplaceAddressWithLifetime`, `WantIP6DadEvents`, `IP6DadEvent`, `reconcileOnRegistryChange`, and `container dhcpv6`.

No existing wire format, JSON event payload, CLI output schema, or plugin RPC changes:
- VPP binary API `ip6_dad` v1.0.0 is an existing upstream VPP v26.06 core protocol (`src/vnet/ip6-nd/ip6_dad.api`) with fixed upstream message CRCs; Ze adds a new GoVPP client binding (`internal/plugins/iface/vpp/binapi/ip6_dad/`) importing `go.fd.io/govpp/api` and `go.fd.io/govpp/binapi/memclnt` directly without altering any existing GoVPP message or wire layout.
- `iface.AddrInfo` (`Tentative`, `DADFailed`) and `iface.InterfaceInfo` (`DADReported`) already exist with unchanged Go and JSON fields; only the VPP backend producer (`fillAddresses`) begins populating them when DAD is active.
- Known producer/consumer control: `internal/plugins/iface/netlink/show_linux.go` (kernel producer setting `DADReported = true`, `Tentative`, `DADFailed`) and `internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go` (`v6Worker.checkDAD` consumer) plus `internal/plugins/iface/vpp/query_addresses_test.go` (VPP query control) — all read and accounted for.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | `dhcp` calls `iface.ReadAddressState` / `iface.ReplaceAddressWithLifetime` / `iface.ResolveLinuxControl`, never importing `ifacevpp` or GoVPP. |
| No unintended coupling (components stay isolated) | Yes | All `ip6_dad` GoVPP types stay inside `ze_vpp`-gated `internal/plugins/iface/vpp`; `internal/component/iface` and `internal/plugins/iface/dhcp` have zero `vpp` imports. |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends `vpp/monitor.go`, `RegisterLeasedAddresses`, `ResolveLinuxControl`, `applyIsOwed`, and GoVPP's shared `api` registry rather than creating parallel monitors, lifetime maps, or private `memclnt` trees. |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No packet-path or BGP wire buffers involved; `dadTracker` stores compact `(InterfaceIndex, netip.Addr) -> uint8` entries reclaimed on removal/delete. |
| Registration over hardcoding, outbound | Yes | VPP backend remains registered via `iface.RegisterBackend("vpp", ...)` and `LinuxControlBackend`; no per-feature field or switch added to `internal/component/iface`. |
| Registration over hardcoding, inbound | Yes | Searched `ze:backend` annotations (`ze-iface-conf.yang`) and `TestBackendPluginAPIsAreDeclared` (`internal/le/build/vpp/declared_test.go` reads `// source: core/ip6_dad.api.json` on `github.com/ze-software/ze/.../binapi/...`); zero central switch or list edited. |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | VPP v26.06 in `ze-vpp-deployment:latest` includes core `ip6_dad.api` v1.0.0 matching GoVPP's generated message CRCs (`0xf43fb69c`, `ip6_dad_enable_disable_557ed29b`, `want_ip6_dad_events_c5e2af94`, `ip6_dad_event_d6037980`). | Read `src/vnet/ip6-nd/ip6_dad.api` from pinned commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` and GoVPP `binapi/ip6_dad/ip6_dad.ba.go` generated against VPP `26.06-release`. | `CheckCompatiblity` or RPC fails on live VPP; patch CRCs would need regeneration from `/usr/share/vpp/api/core/ip6_dad.api.json`. | `TestVPPDHCPv6DADDeployment` on `ze-vpp-deployment:latest` (`458c4b9cd1`, PASS 61.4s; all 7 CRCs accepted by live VPP v26.06) | confirmed |
| A-2 | An owed apply exists only while the VPP backend is not connected, or after its replay failed (AC-2). | `applyConfig` sets `owedApply` only on `ErrBackendNotReady`, returned only by `internal/plugins/iface/vpp`; `applyOwedConfig` keeps it on a failed replay. | A kernel deferral would also skip registry reconciles until the apply runs, which is still correct because the data plane has not received `activeCfg`. | `TestRegistryReconcileWaitsForOwedApply` (`93dc1db48f`, PASS) | confirmed |
| A-3 | Pre-marking newly added non-loopback/non-multicast IPv6 addresses `Tentative` before `SwInterfaceAddDelAddress` does not get stuck if VPP skips DAD (e.g., loopback `::1` or multicast). | Read `ip6_dad_start` (`src/vnet/ip6-nd/ip6_dad.c`): only `ip6_address_is_loopback` and `ip6_address_is_multicast` are skipped; all other IPv6 unicast addresses start DAD and emit `PREFERRED` or `DUPLICATE`. | An address skipped by VPP would remain `Tentative` forever; we skip loopback and multicast in `shouldTrackDAD` and verify live on VPP v26.06. | `TestVPPDHCPv6DADDeployment` (`458c4b9cd1`, PASS) + `TestVPPDADEnableSubscribeAndTransitions` (`b4da1cec22`, PASS) | confirmed |
| A-4 | On VPP v26.06 with `af_packet` and `linux-cp`, a peer defending a duplicate IPv6 address with a Neighbor Advertisement triggers `IP6_DAD_STATE_DUPLICATE` on the tentative address. | Read `src/vnet/ip6-nd/ip6_nd.c` (`icmp6_neighbor_solicitation_or_advertisement` calls `ip6_dad_na_received_dp` on every NA). | Duplicate would not be detected on live VPP. | `TestVPPDHCPv6DADDeployment` on `ze-vpp-deployment:latest` (`458c4b9cd1`, PASS: peer NA triggered `IP6_DAD_STATE_DUPLICATE`, VPP duplicate removed, `EventAddrRemoved` emitted) | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | GoVPP `Unsubscribe()` closes `notifChan`; sharing one channel across `SwInterfaceEvent` and `IP6DadEvent` would double-close and panic on `StopMonitor`. | Panic in `monitor_stop_test.go` or `StopMonitor`. | Allocate a dedicated `dadNotif` channel and `dadSub` subscription, unsubscribed independently in `monitor.stop()`. |
| R-2 | Race where `v6Worker.checkDAD()` polls `GetInterface` right after `ReplaceAddressWithLifetime` returns, before `IP6DadEvent(TENTATIVE)` arrives over the socket, falsely seeing `Tentative == false` as `v6DADUnique`. | Flaky unique acceptance of duplicate address under load. | Synchronously mark `(idx, addr)` as `dadStateTentative` in `AddAddress`/`ReplaceAddressWithLifetime` before `SwInterfaceAddDelAddress` while `b.dad.active()` is true. |
| R-3 | Lock-order inversion if `handleDADEvent` acquires `opMu` while running on `monitor.run` to remove a duplicate address from VPP. | Deadlock under `-race` or concurrent `AddAddress`/`DeleteInterface`. | Dispatch duplicate removals to a bounded channel drained by one long-lived monitor worker goroutine outside `monitor.run`, acquiring `opMu -> addressMu` in canonical lock order. |
| R-4 | Deleting a duplicate link-local address in VPP fails with `VNET_API_ERROR_ADDRESS_NOT_DELETABLE` (`ip6_forward.c`), or deleting an address already removed by `v6Worker.decline` fails with `ADDRESS_NOT_FOUND_FOR_INTERFACE`. | Spurious error logs or retry loops on duplicate removal. | Treat `ADDRESS_NOT_FOUND_FOR_INTERFACE` as already removed (and wrap as `os.ErrNotExist` in `RemoveAddress`); log `ADDRESS_NOT_DELETABLE` at ERROR once without retrying. |
| R-5 | Existing `vpp` monitor unit tests (`monitorChannel`, `closingMonitorChannel`) mock `SubscribeNotification` without distinguishing event message types. | Failures in `monitor_stop_test.go` / `monitor_replay_test.go`. | Update test fakes to route `SubscribeNotification` by event type (judged by `ze-test-judge`) and degrade `enableDAD` cleanly (`DADReported = false` + Warn) if VPP refuses `ip6_dad` RPCs so link monitoring stays intact. |
| R-6 | DHCPv6 Renew calls `ReplaceAddressWithLifetime` for an already-installed address; VPP `ip6_add_del_interface_address` returns `DUPLICATE_IF_ADDRESS` (`-127`). | Renew fails with `DUPLICATE_IF_ADDRESS` warning. | In `ReplaceAddressWithLifetime`, when `sendAddress` answers `api.DUPLICATE_IF_ADDRESS`, check whether the exact prefix is already present on that same `sw_if_index` via `IPAddressDump`; if so, succeed as an idempotent refresh without re-marking `Tentative`, otherwise return the error intact. |
| R-7 | `vpp/monitor.go` DAD state map leaks entries for removed addresses or deleted interfaces. | Growing map size over interface churn. | Reclaim entries on `RemoveAddress`, duplicate removal, `DeleteInterface`, `evictMissingLocked`, `SwInterfaceEvent(Deleted)`, and `StopMonitor`/`Close`. |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | On VPP (`ze_vpp` post-release only): DHCPv6 addresses could be falsely accepted without DAD or falsely declined; `reconcileOnRegistryChange` could miss or stall owned-address reconciliation; `ip6_dad` binapi CRC mismatch would fail live VPP compatibility checks. Kernel backend behavior is unaffected except for the `applyIsOwed()` guard (no-op on kernel where `applyIsOwed()` is always false) and `ResolveLinuxControl` (which returns `binding.OsName` identically on kernel). |
| How is it reverted? | Revert the implementation commits (`b4da1cec22`, `93dc1db48f`, `458c4b9cd1`) and regenerate `docs/guide/dataplane-features.md`. |
| Who else touches this path? | `internal/plugins/iface/vpp` (other post-release VPP specs), `internal/component/iface` (reconcile/apply), `internal/plugins/iface/dhcp` (DHCPv6 worker). |

## Subsystems changed

- `internal/component/iface` — add `applyIsOwed()` guard in `reconcileOnRegistryChange` (AC-2), map `info.OsName -> info.Name` when merging `leasedAddressSet()` in `reconcileOnReadyWithJournal` and add VPP zero-lifetime lease reconcile unit tests (AC-1/AC-3), fix stale `learnedAddrSet` comment, and remove `ze:backend "kernel"` from `container dhcpv6` in `yang/ze-iface-conf.yang` so it inherits its parent's gate.
- `internal/plugins/iface/vpp` — add `binapi/ip6_dad/` (`binapi-generator v0.13.0` bindings for VPP v26.06 core `ip6_dad.api` v1.0.0), implement VPP `ip6_dad` enabling, `IP6DadEvent` subscription, per-`(sw_if_index, addr)` DAD tracker, synchronous tentative pre-mark, long-lived duplicate-removal worker, `DADReported`/`Tentative`/`DADFailed` in `fillAddresses`, idempotent `ReplaceAddressWithLifetime`, `os.ErrNotExist` wrapping on `ADDRESS_NOT_FOUND_FOR_INTERFACE`, unit tests, and real-VPP v26.06 deployment test `TestVPPDHCPv6DADDeployment`.
- `internal/plugins/iface/dhcp` — update `v6Worker.openOnce` to resolve the Linux socket device via `iface.ResolveLinuxControl` (retaining `binding.OsName` as `w.device` for `RegisterLeasedAddresses`) and add unit tests covering VPP DAD unique acceptance and duplicate decline.

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `vppBackendImpl.StartMonitor` + `AddAddress`/`ReplaceAddressWithLifetime` + `IP6DadEvent` → `iface.ReadAddressState` → `v6Worker.checkDAD` | → | `monitor.enableDAD`, `dadTracker`, `monitor.handleDADEvent`, `fillAddresses`, `v6Worker.decline` | `TestVPPDHCPv6WorkerDeclinesDuplicateAndAcceptsUnique` (`internal/plugins/iface/dhcp/dhcp_v6_vpp_dad_linux_test.go`) and `TestVPPDHCPv6DADDeployment` (`internal/plugins/iface/vpp/dad_deployment_integration_linux_test.go`) |
| `RegisterOwnedAddresses` while `applyIsOwed()` is true (AC-2) | → | `reconcileOnRegistryChange` early return, then `applyOwedConfig` on VPP connect | `TestRegistryReconcileWaitsForOwedApply` (`internal/component/iface/config_apply_deferred_test.go`) |
| Commit / reconcile pass with VPP zero-lifetime registered lease and unconfigured `fe80::` (AC-1 / AC-3) | → | `reconcileOnReadyWithJournal` + `learnedAddrSet` + `leasedAddressSet` | `TestLearnedAddrSetVPPZeroLifetimeRegisteredLease` (`internal/component/iface/reconcile_learned_test.go`) |
| `ze config validate` with `interface { backend vpp; ethernet eth0 { unit 0 { ipv6 { dhcpv6 { enabled true; } } } } }` (and negative control on kernel-only `pppoe-client`/`veth` with `dhcpv6`) | → | `container dhcpv6` inheriting enclosing parent `ze:backend` gate | `test/parse/iface-vpp-accepts-dhcpv6.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | VPP interface reconciliation (`reconcileOnReadyWithJournal`) runs while a DHCPv4 or DHCPv6 lease registered through `RegisterLeasedAddresses` (on either a native ethernet interface where `info.Name == info.OsName` or a Ze-created VPP interface such as `bond0` where `info.Name == "bond0"` and `info.OsName == "BondEthernet0"`) and an unconfigured `fe80::` link-local exist on a VPP interface (where VPP's `ip_address_details` reports `ValidLifetime == 0`), alongside a static address removed from config; and `vppBackendImpl.ReplaceAddressWithLifetime` refreshes an already-installed leased address on that same interface | The reconcile keeps the registered lease (matching both `info.Name` and `info.OsName`) and the unconfigured `fe80::` link-local on the VPP interface and removes the dropped static address; `ReplaceAddressWithLifetime` succeeds on an exact already-present prefix on the same interface while still returning `DUPLICATE_IF_ADDRESS` for a prefix conflict on another interface or different prefix length | Registered leases (`RegisterLeasedAddresses`) and unconfigured `fe80::` link-locals survive because Ze owns only configured addresses; a dropped configured address has no survivor rationale and is removed |
| AC-2 | Moved in on 2026-12-07: VPP refuses an apply with `ErrBackendNotReady` (leaving `applyIsOwed() == true`), then an owned-address registry event triggers `reconcileOnRegistryChange` | `reconcileOnRegistryChange` returns immediately, leaving `applyIsOwed() == true` and issuing zero backend calls; once VPP connects and `applyOwedConfig` succeeds, that pass applies the deferred config together with the current `ownedAddresses()` snapshot so the registered address is installed on the device | A registry-triggered reconcile while `applyIsOwed() == false` still runs `reconcileOnReady` immediately because the data plane already holds `activeCfg` |
| AC-3 | Moved in on 2026-12-07: a commit runs while a VPP interface holds a zero-lifetime address registered through `RegisterLeasedAddresses`, an unconfigured `fe80::` link-local, and a configured address the commit drops (every `AddrInfo` carrying `ValidLifetime == 0`, as VPP's address read produces) | The commit keeps the registered lease and the unconfigured `fe80::` link-local on the unit and removes the dropped configured address | Registered leases and unconfigured `fe80::` link-locals survive because Ze owns only configured addresses; a dropped configured address is removed |
| AC-4 | `go.fd.io/govpp` stays pinned at `v0.13.0` in `go.mod`, and `internal/plugins/iface/vpp/binapi/ip6_dad/` carries the `binapi-generator v0.13.0` bindings for VPP v26.06 core `ip6_dad.api` v1.0.0 (`// source: core/ip6_dad.api.json`) | `-mod=vendor` builds `internal/plugins/iface/vpp`, `TestBackendPluginAPIsAreDeclared` recognizes `ip6_dad` as a core VPP API (`plugin = false`), `./le arch tier check` passes, and live VPP v26.06 `CheckCompatiblity` accepts all `ip6_dad` messages | None — a missing `// source: core/ip6_dad.api.json` header or CRC mismatch must fail `TestBackendPluginAPIsAreDeclared` or live VPP compatibility check |
| AC-5 | VPP backend starts its monitor (`StartMonitor`), enables VPP `ip6_dad` (`IP6DadEnableDisable` with 1 transmit and 1.0 s delay) and subscribes to `IP6DadEvent` (`WantIP6DadEvents`), and installs a unique IPv6 address | Immediately after `AddAddress`/`ReplaceAddressWithLifetime`, `GetInterface`/`ReadAddressState` reports `DADReported: true`, `Tentative: true`, and `DADFailed: false` for that address; once VPP emits `IP6_DAD_STATE_PREFERRED`, `GetInterface`/`ReadAddressState` reports `DADReported: true`, `Tentative: false`, and `DADFailed: false`, and `v6Worker.checkDAD` marks the address unique and retains the lease | IPv4 addresses, `::1` loopback, and multicast addresses are never marked `Tentative` because RFC 4862 DAD applies only to non-loopback unicast IPv6 addresses; a backend whose monitor has not started or whose VPP refused `ip6_dad` setup retains `DADReported: false` so unverified addresses are never treated as unique |
| AC-6 | With VPP `ip6_dad` active, an IPv6 address added on a VPP interface collides with another node on the link (peer responds with an ICMPv6 Neighbor Advertisement, causing VPP to emit `IP6_DAD_STATE_DUPLICATE`) | The VPP backend marks the address `DADFailed: true`, logs an ERROR naming interface and address (RFC 4862 Section 5.4.5), and removes the duplicate IPv6 address from VPP via its long-lived duplicate-removal worker so VPP does not keep it assigned; `v6Worker.checkDAD` detects the conflict (`DADFailed` or gone-while-up), removes the address from the lease, updates `RegisterLeasedAddresses`, and transmits a DHCPv6 Decline to the server (RFC 9915 Section 18.2.10.1 & 18.2.8) | Other non-conflicting leased addresses on the interface remain installed and active per RFC 9915 Section 18.2.8; a conflicting link-local that VPP refuses to delete (`ADDRESS_NOT_DELETABLE`) is logged at ERROR once without infinite retry |
| AC-7 | An operator configures `interface { backend vpp; ethernet wan0 { unit 0 { ipv6 { dhcpv6 { enabled true; } } } } }` (positive) or configures `dhcpv6 { enabled true; }` inside a kernel-only interface kind (`pppoe-client`, `veth`, `bridge`, `cross-connect`, `xfrm`, `sit`/`ip6tnl` `tunnel`) under `interface { backend vpp; }` (negative) | `ze config validate` accepts `dhcpv6` on VPP-capable interface kinds and still refuses every kernel-only interface kind (`pppoe-client`, `veth`, `bridge`, `cross-connect`, `xfrm`, `sit`/`ip6tnl` `tunnel`) even when `dhcpv6` is configured inside it; `v6Worker.openOnce` dials the Linux UDP6 socket on the interface's settled `placeOwn` LCP TAP returned by `iface.ResolveLinuxControl`, while registering leases in `RegisterLeasedAddresses` under `binding.OsName` | Kernel backend DHCPv6 configurations continue to resolve `binding.OsName` identically through `ResolveLinuxControl`; kernel-only leaves (`autoconf`, `accept-ra`, IPv4 `dhcp`) and kernel-only interface kinds remain refused under `backend vpp` |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures `ipv6 { dhcpv6 { enabled true; } }` on a VPP interface and receives a unique IPv6 lease | YANG `container dhcpv6` inheriting enclosing parent `ze:backend` gate → `v6Worker.openOnce` (`ResolveLinuxControl`) → `RegisterLeasedAddresses` → `ReplaceAddressWithLifetime` (`AddAddress` marks `Tentative`) → VPP `ip6_dad` sends NS → `IP6_DAD_STATE_PREFERRED` → `fillAddresses` (`DADReported: true`, `Tentative: false`) → `v6Worker.checkDAD` accepts lease | `TestVPPDHCPv6WorkerDeclinesDuplicateAndAcceptsUnique`, `TestVPPDHCPv6DADDeployment`, `test/parse/iface-vpp-accepts-dhcpv6.ci` |
| 2 | Receives a DHCPv6 lease whose IPv6 address is already used by another node on the VPP link | `ReplaceAddressWithLifetime` → VPP `ip6_dad` sends NS → peer NA → VPP emits `IP6_DAD_STATE_DUPLICATE` → VPP backend removes duplicate address + marks `DADFailed` → `v6Worker.checkDAD` detects conflict → `v6Worker.decline` sends DHCPv6 Decline and keeps non-conflicting bindings | `TestVPPDHCPv6WorkerDeclinesDuplicateAndAcceptsUnique`, `TestVPPDHCPv6DADDeployment` |
| 3 | Commits an unrelated interface change on VPP while a registered lease and `fe80::` exist, or triggers an owned-address registry update before VPP connects | `reconcileOnRegistryChange` skips while `applyIsOwed()`, then `applyOwedConfig` reconciles live `ownedAddresses()`; `reconcileOnReadyWithJournal` spares registered zero-lifetime leases and `fe80::` while removing dropped static addresses | `TestRegistryReconcileWaitsForOwedApply`, `TestLearnedAddrSetVPPZeroLifetimeRegisteredLease` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestBackendPluginAPIsAreDeclared` | `internal/le/build/vpp/declared_test.go` | AC-4: `internal/plugins/iface/vpp/binapi/ip6_dad/` carries `// source: core/ip6_dad.api.json`, compiles under `-mod=vendor`, and is recognized as a core VPP API | PASS (`b4da1cec22`) |
| `TestRegistryReconcileWaitsForOwedApply` | `internal/component/iface/config_apply_deferred_test.go` | AC-2: registry event while `applyIsOwed()` issues zero backend calls and keeps `owedApply`; subsequent `applyOwedConfig` installs the registered address; registry event when `!applyIsOwed()` runs immediately | PASS (`93dc1db48f`) |
| `TestLearnedAddrSetVPPZeroLifetimeRegisteredLease` | `internal/component/iface/reconcile_learned_test.go` | AC-1/AC-3: full reconcile with zero-lifetime registered lease (both native `Name == OsName` and Ze-created VPP `Name != OsName`, e.g., `bond0`/`BondEthernet0`), unconfigured `fe80::`, and dropped static address keeps the lease and link-local and removes only the dropped static address | PASS (`93dc1db48f`) |
| `TestVPPDADEnableSubscribeAndTransitions` | `internal/plugins/iface/vpp/dad_test.go` | AC-5: `StartMonitor` subscribes `IP6DadEvent` and enables `ip6_dad`; `AddAddress` pre-marks unicast IPv6 `Tentative`; `PREFERRED` clears `Tentative` with `DADReported: true`; IPv4/`::1` are never tentative; failed DAD setup degrades to `DADReported: false` | PASS (`b4da1cec22`) |
| `TestVPPDADDuplicateRemovesAddressAndReportsFailure` | `internal/plugins/iface/vpp/dad_test.go` | AC-6: `IP6_DAD_STATE_DUPLICATE` marks `DADFailed`, logs ERROR, removes the duplicate address from VPP via the worker, ignores `ADDRESS_NOT_FOUND_FOR_INTERFACE`, and does not retry on `ADDRESS_NOT_DELETABLE` | PASS (`b4da1cec22`) |
| `TestVPPReplaceAddressWithLifetimeIdempotentRefresh` | `internal/plugins/iface/vpp/dad_test.go` | AC-1: `ReplaceAddressWithLifetime` treats `DUPLICATE_IF_ADDRESS` on an exact already-present prefix on the same interface as success without re-marking `Tentative`, while returning `DUPLICATE_IF_ADDRESS` for a different interface or prefix length | PASS (`b4da1cec22`) |
| `TestVPPDADStopMonitorAndDeleteCleanup` | `internal/plugins/iface/vpp/dad_test.go` | AC-5/AC-6: `StopMonitor` unsubscribes `dadSub` cleanly without double-closing `SwInterfaceEvent`'s channel, joins the duplicate-removal worker, resets `DADReported` to false; `RemoveAddress`/`DeleteInterface` clear DAD state | PASS (`b4da1cec22`) |
| `TestVPPDHCPv6WorkerDeclinesDuplicateAndAcceptsUnique` | `internal/plugins/iface/dhcp/dhcp_v6_vpp_dad_linux_test.go` | AC-5/AC-6/AC-7: `v6Worker` resolves socket device via `ResolveLinuxControl`, registers lease under `binding.OsName`, waits while `Tentative`, accepts on `PREFERRED`, and sends DHCPv6 Decline on `DADFailed` (or removed-while-up) | PASS (`93dc1db48f`, Linux) |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `dad_transmits` sent by Ze to VPP `ip6_dad_enable_disable` | 1–10 (RFC 4862 default fixed at 1) | 1 (hardcoded constant `vppDADTransmits = 1`) | N/A (not user-configurable in this spec) | N/A |
| `dad_retransmit_delay` sent by Ze to VPP `ip6_dad_enable_disable` | 0.1–10.0 s (RFC 4862 default fixed at 1.0 s) | 1.0 (hardcoded constant `vppDADRetransmitDelay = 1.0`) | N/A (not user-configurable in this spec) | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `iface-vpp-accepts-dhcpv6` | `test/parse/iface-vpp-accepts-dhcpv6.ci` | AC-7: `ze config validate` accepts `interface { backend vpp; ethernet eth0 { unit 0 { ipv6 { dhcpv6 { enabled true; } } } } }` and still refuses kernel-only `veth` carrying `dhcpv6` under `backend vpp`, while `iface-vpp-rejects-kernel-kind-dhcpv6.ci` proves `pppoe-client` with `dhcpv6` stays refused and `iface-vpp-rejects-dhcp.ci` still refuses IPv4 DHCP | PASS (`93dc1db48f`, 20/20 load) |

### Real-VPP Deployment Integration Test (Scope: protocol)
| Scenario | Directory | Peer / Image | What It Proves | Status |
|----------|-----------|--------------|----------------|--------|
| `TestVPPDHCPv6DADDeployment` | `internal/plugins/iface/vpp/dad_deployment_integration_linux_test.go` | `ze-vpp-deployment:latest` (`vpp v26.06-release`) + Linux veth peer | Proves live VPP v26.06 `ip6_dad` CRC compatibility (`CheckCompatiblity`), unique IPv6 address transitioning `Tentative` → unique (`DADReported: true`), idempotent renewal, and duplicate IPv6 address defended by peer NA triggering `IP6_DAD_STATE_DUPLICATE` → VPP backend removing the duplicate address and emitting `EventAddrRemoved`. | PASS (`458c4b9cd1`, 61.4s on `Rex Claude`) |

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/iface/yang/ze-iface-conf.yang` (remove `ze:backend "kernel"` from `container dhcpv6` so it inherits its parent's gate; no new leaf or RPC) |
| YANG validation constraints | N-A | No new YANG leaf or type added |
| YANG custom validators | N-A | Existing `config` `ze:backend` walk validates `container dhcpv6` automatically |
| CLI commands/flags | N-A | No new CLI command or flag |
| CLI grammar (keyword before value) | N-A | No new CLI verb or syntax |
| Editor autocomplete | N-A | Automatic from unchanged `dhcpv6` YANG container |
| Functional test for new RPC/API | Yes | `test/parse/iface-vpp-accepts-dhcpv6.ci` proves `ze config validate` accepts `dhcpv6` under `backend vpp` |
| Pipe completeness | N-A | No new command output surface |
| Env var registration | N-A | No new env var |
| Doctor check for runtime dependencies | Yes | Existing `codeDoctorVPPMonitorEmit` (`internal/plugins/iface/vpp/register_doctor_codes.go`) and `iface.CodeDoctorIfaceStateUnread` report VPP DAD enable/subscription failure or duplicate-removal failure; `ip6_dad` is a core VPP v26.06 built-in requiring no external plugin or binary |
| Prometheus counters/metrics | N-A | No new Prometheus counter required; existing `iface` monitor and DHCP metrics remain unchanged |
| BGP family surface (new SAFI / capability / attribute) | N-A | Interface/DHCPv6/VPP feature, not a BGP family |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/interfaces.md` (`Doc review` refreshed alongside `docs/features/interfaces.md`) |
| 2 | Config syntax changed? | Yes | `docs/guide/dataplane-features.md` (regenerated from live YANG after removing `ze:backend "kernel"` from `container dhcpv6`) |
| 3 | CLI command added/changed? | N-A | No CLI command added or changed |
| 4 | API/RPC added/changed? | N-A | No daemon API/RPC added or changed |
| 5 | Plugin added/changed? | N-A | No new plugin added |
| 6 | Has a user guide page? | Yes | `docs/guide/vpp.md` (document VPP IPv6 DAD and DHCPv6 over LCP TAP) |
| 7 | Wire format changed? | N-A | No Ze wire format changed |
| 8 | Plugin SDK/protocol changed? | N-A | No `pkg/` or process-protocol change |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc9915.md` (`RFC9915-18.2.10.1-1`), `standards/rfc/short/rfc4862.md` (`RFC4862-5.4-1`, `RFC4862-5.4.5-1`), and `./le rfc update` (`docs/features/rfc-status.md`) |
| 10 | Test infrastructure changed? | N-A | Uses existing `ze-vpp-deployment:latest` deployment test harness |
| 11 | Affects daemon comparison? | N-A | No daemon comparison row changes |
| 12 | Internal architecture changed? | Yes | `docs/architecture/iface/logical-name-resolution.md` and `docs/architecture/iface/management.md` (update `DADReported` prose for VPP), `docs/research/vpp-deployment-reference.md` (`## Facts` updated with live `TestVPPDHCPv6DADDeployment` proof) |
| 13 | Route metadata keys added/changed? | N-A | No route metadata keys touched |
| 14 | Prometheus counters added/changed? | N-A | No Prometheus counters touched |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | N-A | No new registration inventory entry |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/features/interfaces.md` (anchors `query.go::fillAddresses`, `dhcp_v6_attach_linux.go::checkDAD`, `config_apply.go::learnedAddrSet`), `docs/architecture/iface/logical-name-resolution.md`, `docs/architecture/iface/management.md`, `docs/guide/vpp.md`, `docs/research/vpp-deployment-reference.md`. Unaffected anchored pages (process-protocol, apply-ordering, cos-dynamic, command-reference, ospf, vlan-qos-map, mpls, health-checks, vrrp, as112, dns-resolver) do not describe VPP DAD, `reconcileOnRegistryChange`, or DHCPv6 `ze:backend`. |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/features/interfaces.md` (remove stale "VPP reports no DAD state" caveats and update VPP backend query table rows) |

### Public Pages

| Page | Why touched | Phase |
|------|-------------|-------|
| `docs/features/interfaces.md` | Capability table and DHCPv6 DAD prose currently state VPP reports no DAD outcome (`query.go::fillAddresses`) | Phase 4 |
| `docs/guide/vpp.md` | Documents VPP IPv6 DAD (`ip6_dad`) and DHCPv6 over LCP TAP | Phase 4 |
| `docs/guide/dataplane-features.md` | Regenerated from live YANG after removing `ze:backend "kernel"` from `container dhcpv6` | Phase 2 |
| `docs/research/vpp-deployment-reference.md` | `## Facts` rows for VPP v26.06 `ip6_dad` upgraded with live `TestVPPDHCPv6DADDeployment` proof | Phase 4 |
| `docs/architecture/iface/logical-name-resolution.md` | Updates `DADReported` description for VPP | Phase 4 |
| `docs/architecture/iface/management.md` | Updates `DADReported` description for VPP | Phase 4 |
| `features/interfaces.md` | Refreshes `Doc review` for `interfaces` feature declaration | Phase 4 |

## Design presentation

### What changes

1. **GoVPP `ip6_dad` bindings (`internal/plugins/iface/vpp/binapi/ip6_dad/`):** Adds the Apache-2.0 `binapi-generator v0.13.0`-generated GoVPP bindings for VPP v26.06 core `ip6_dad.api` v1.0.0 (`IP6DadEnableDisable`, `IP6DadDump`, `IP6DadDetails`, `WantIP6DadEvents`, `IP6DadEvent`, `IP6DadState`, `// source: core/ip6_dad.api.json`) directly under `internal/plugins/iface/vpp/binapi/ip6_dad/`, importing `go.fd.io/govpp/api` and `go.fd.io/govpp/binapi/memclnt` while keeping `go.mod` pinned at `go.fd.io/govpp v0.13.0`.
2. **VPP `ip6_dad` lifecycle and duplicate removal (`internal/plugins/iface/vpp/`):**
   - `startMonitor` subscribes a dedicated `dadNotif` channel to `&ip6_dad.IP6DadEvent{}`, sends `WantIP6DadEvents{EnableDisable: true}`, enables VPP global DAD via `IP6DadEnableDisable{Enable: true, DadTransmits: 1, DadRetransmitDelay: 1.0}`, starts one long-lived duplicate-removal worker, and sets `b.dad.setActive(true)` (degrading cleanly to `DADReported = false` + Warn if VPP refuses).
   - `AddAddress` and `ReplaceAddressWithLifetime` pre-mark newly added non-loopback, non-multicast IPv6 addresses `Tentative` before `SwInterfaceAddDelAddress` (eliminating the poll-before-event race).
   - `monitor.run` handles `IP6DadEvent`: `TENTATIVE` keeps tentative, `PREFERRED` marks unique, `DUPLICATE` marks `DADFailed`, logs ERROR (RFC 4862 §5.4.5), and enqueues `(idx, addr)` to the duplicate-removal worker which deletes the duplicate from VPP (`SwInterfaceAddDelAddress{IsAdd: false}`).
   - `fillAddresses` sets `info.DADReported = b.dad.active()` and populates `Tentative`/`DADFailed` from `dadTracker`.
   - `ReplaceAddressWithLifetime` treats `api.DUPLICATE_IF_ADDRESS` as an idempotent refresh when the exact prefix is already present on that same interface; `RemoveAddress` wraps `api.ADDRESS_NOT_FOUND_FOR_INTERFACE` as `os.ErrNotExist`.
3. **DHCPv6 on VPP (`internal/component/iface/yang/ze-iface-conf.yang`, `internal/plugins/iface/dhcp/`):**
   - `container dhcpv6` inside `grouping ipv6-host` drops its `ze:backend "kernel"` annotation so it inherits its enclosing parent's `ze:backend` gate (`walkBackendNode` narrowest-wins), permitting `dhcpv6` on VPP-capable interface kinds (`ethernet`, `bond`, `dummy`, `wireguard`, `vxlan`, VLAN units) without overriding `ze:backend "kernel"` on kernel-only kinds (`pppoe-client`, `veth`, `cross-connect`, `bridge`, `xfrm`, `sit`/`ip6tnl` tunnels).
   - `v6Worker.openOnce` dials its Linux UDP6 socket on `iface.ResolveLinuxControl(w.c.ifaceName)` (the settled LCP TAP on VPP, `OsName` on kernel) while keeping `w.device = binding.OsName` for `RegisterLeasedAddresses`.
4. **VPP reconcile fixes (`internal/component/iface/config_apply.go`):**
   - `reconcileOnRegistryChange` returns early while `applyIsOwed()` is true (AC-2).
   - `reconcileOnReadyWithJournal` maps `info.OsName -> info.Name` when merging `leasedAddressSet()` into `learnedAddrs` so DHCPv6 leases on Ze-created VPP interfaces (`bond0`/`BondEthernet0`, `dum0`/`loop0`) survive commits alongside native ethernet leases, proven by `TestLearnedAddrSetVPPZeroLifetimeRegisteredLease` (AC-1/AC-3).

### Before and after

- **Before:** Configuring `ipv6 { dhcpv6 { enabled true; } }` under `interface backend vpp` was refused by `ze:backend "kernel"`; even at the backend layer, `vppBackendImpl.GetInterface` always returned `DADReported: false`, causing `v6Worker.checkDAD` to log one warning and drop every leased IPv6 address from DAD polling undeclined. On VPP, renewing an existing lease via `ReplaceAddressWithLifetime` failed with `DUPLICATE_IF_ADDRESS`, and an owned-address registry event during an owed VPP apply logged one Warn per address targeting uncreated devices.
- **After:** `ze config validate` accepts `dhcpv6` under `interface backend vpp`; `StartMonitor` enables VPP core `ip6_dad` and subscribes to `ip6_dad_event`; `GetInterface`/`ReadAddressState` report `DADReported: true` with live `Tentative`/`DADFailed` flags; unique leased addresses complete DAD and stay configured; duplicate addresses trigger VPP removal (RFC 4862 §5.4.5) and a DHCPv6 Decline (RFC 9915 §18.2.10.1); lease renewals succeed idempotently; registry events wait while an apply is owed; and VPP zero-lifetime registered leases survive commits.

### Alternatives set aside

1. **Bumping `go.mod` to `go.fd.io/govpp v0.14.0-alpha`:** Rejected by owner standing ruling (`ai/META-DECISIONS-SITUATIONAL.md`, "Third-party dependencies and licensing") — `go.mod` stays pinned at `v0.13.0`.
2. **Delivering a new package under `vendor/go.fd.io/govpp/binapi/ip6_dad/` via `internal/le/vendorpatch/patches/`:** Rejected after empirical verification — `go.fd.io/govpp@v0.13.0` does not contain `binapi/ip6_dad`, so `go mod vendor` never lists it in `vendor/modules.txt`, Go `-mod=vendor` refuses the import, and `TestPatchedVendorModulesMatchUpstream` forbids vendor patches from touching `vendor/modules.txt`. Placing the `binapi-generator v0.13.0` output at `internal/plugins/iface/vpp/binapi/ip6_dad/` (importing `go.fd.io/govpp/api` and `go.fd.io/govpp/binapi/memclnt`) compiles cleanly under `-mod=vendor` and preserves `./le setup install`.
3. **Adding a synthetic lifetime map in `vppBackendImpl` for AC-1:** Rejected (`ai/rules/no-layering.md`) — VPP has no address lifetimes and runs no SLAAC (`proveSLAACTap`), while DHCPv4, DHCPv6, and delegated prefix consumers already register all live leases through `RegisterLeasedAddresses`. Layering a second lifetime store beside `RegisterLeasedAddresses` would duplicate ownership and contradict AC-3.
4. **Reconciling against `owedApply.previous` in `reconcileOnRegistryChange` (AC-2):** Rejected — while `applyIsOwed()` is true, VPP may have no connected channel at all and is not converged on `previous` either; skipping until `applyOwedConfig` succeeds applies `ownedAddresses()` in one clean pass.

### Documents departed from

none

### Choices for Thomas

none — every design choice is settled by RFC 9915 §18.2.10.1/§18.2.8, RFC 4862 §5.4/§5.4.5, owner rulings on third-party vendor patches and VPP v26.06, and verified VPP v26.06 source facts.

## Implementation Steps

1. **Phase 1: VPP `ip6_dad` bindings (`internal/plugins/iface/vpp/binapi/ip6_dad/`)**
   - Add `internal/plugins/iface/vpp/binapi/ip6_dad/{ip6_dad.ba.go,ip6_dad_rpc.ba.go}` (`binapi-generator v0.13.0`, `// source: core/ip6_dad.api.json`) and list `vpp/binapi/ip6_dad` in `internal/plugins/iface/README.md`.
   - Verify: `./le test unit pkg path ./internal/le/build/vpp run TestBackendPluginAPIsAreDeclared` and `./le arch tier check`.
2. **Phase 2: `iface` reconcile guards, YANG `dhcpv6` gate, and `dhcp` Linux-control binding (`internal/component/iface`, `internal/plugins/iface/dhcp`)**
   - Add `if applyIsOwed() { return }` to `reconcileOnRegistryChange`, map `info.OsName -> info.Name` when merging `leasedAddressSet()` in `reconcileOnReadyWithJournal`, update stale `learnedAddrSet` comment, add `TestRegistryReconcileWaitsForOwedApply` and `TestLearnedAddrSetVPPZeroLifetimeRegisteredLease`.
   - Remove `ze:backend "kernel"` from `container dhcpv6` in `internal/component/iface/yang/ze-iface-conf.yang` (so it inherits its parent's gate), regenerate `docs/guide/dataplane-features.md`, and add `test/parse/iface-vpp-accepts-dhcpv6.ci` (including negative checks that kernel-only `pppoe-client` and `veth` with `dhcpv6` remain refused under `backend vpp`).
   - Update `v6Worker.openOnce` (`internal/plugins/iface/dhcp/dhcp_v6_linux.go`) to dial `iface.ResolveLinuxControl` while retaining `binding.OsName` as `w.device`, add `LinuxControlDevice` to `loopBackend`, and add `TestVPPDHCPv6WorkerDeclinesDuplicateAndAcceptsUnique`.
   - Verify: `./le test unit pkg path ./internal/component/iface`, `./le test unit pkg path ./internal/le/doc/yangcontract`, and Linux DHCP tests.
3. **Phase 3: VPP `ip6_dad` backend engine (`internal/plugins/iface/vpp`)**
   - Add `dad.go` (`dadTracker`, `enableDAD`, `handleDADEvent`, duplicate-removal worker), extend `monitor.go` (`dadNotif`, `dadSub`, `dupCh`, clean stop/join), `ifacevpp.go` (tentative pre-mark, idempotent `ReplaceAddressWithLifetime`, `ADDRESS_NOT_FOUND_FOR_INTERFACE` → `os.ErrNotExist`, eviction/close cleanup), `delete.go`, and `query.go` (`fillAddresses` merging DAD state and setting `DADReported`).
   - Add unit tests in `dad_test.go` and update `monitorChannel`/`closingMonitorChannel` fakes (judged via `ze-test-judge`).
   - Verify: `./le test unit pkg path ./internal/plugins/iface/vpp`, `./le arch tier check`, `./le plugin boundary check`, `./le go lint run`.
4. **Phase 4: Real-VPP v26.06 deployment proof, RFC summaries, docs, and journal closure**
   - Add `internal/plugins/iface/vpp/dad_deployment_integration_linux_test.go` (`TestVPPDHCPv6DADDeployment`), commit, and prove live on `Rex Claude` against `ze-vpp-deployment:latest` (`vpp v26.06-release`) — verifying CRC compatibility, unique transition, duplicate NA conflict removal + DHCPv6 Decline, and red control when `ip6_dad` enablement is reverted.
   - Update `standards/rfc/short/rfc9915.md`, `standards/rfc/short/rfc4862.md`, run `./le rfc record` / `./le rfc update`, update all Public Pages (`docs/features/interfaces.md`, `docs/guide/vpp.md`, `docs/research/vpp-deployment-reference.md`, `docs/architecture/iface/logical-name-resolution.md`, `docs/architecture/iface/management.md`, `features/interfaces.md`), and close the three owned journal rows.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-7 has an implementation and passing test |
| Feature completeness | Every user story 1..3 has a working path end-to-end |
| Lock ordering | `handleDADEvent` never acquires `opMu`; duplicate-removal worker acquires `opMu -> addressMu` only; `dadTracker.mu` is a leaf lock |
| Channel ownership | `dadNotif` and `notif` are distinct Go channels; `StopMonitor` unsubscribes both and joins both `run` and the duplicate-removal worker cleanly |
| Race freedom | `AddAddress`/`ReplaceAddressWithLifetime` pre-mark unicast IPv6 `Tentative` before `SwInterfaceAddDelAddress`; cleared on definitive RPC error |
| Refuse-by-default | `DADReported` stays false when monitor is stopped or `ip6_dad` setup failed |
| `ip6_dad` bindings hygiene | `internal/plugins/iface/vpp/binapi/ip6_dad/` carries `// source: core/ip6_dad.api.json`, keeps `go.mod` at `v0.13.0`, and passes `TestBackendPluginAPIsAreDeclared` and `./le arch tier check` |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| `internal/plugins/iface/vpp/binapi/ip6_dad/` bindings | `./le test unit pkg path ./internal/le/build/vpp run TestBackendPluginAPIsAreDeclared` and `./le arch tier check` |
| `reconcileOnRegistryChange` `applyIsOwed()` guard + VPP zero-lifetime lease reconcile test | `./le test unit pkg path ./internal/component/iface run 'TestRegistryReconcileWaitsForOwedApply|TestLearnedAddrSetVPPZeroLifetimeRegisteredLease'` |
| `ze-iface-conf.yang` `dhcpv6` parent-gate inheritance + regenerated `dataplane-features.md` + parse `.ci` | `./le test unit pkg path ./internal/le/doc/yangcontract` and `./le test functional parse` |
| VPP `ip6_dad` engine + unit tests | `./le test unit pkg path ./internal/plugins/iface/vpp` |
| Live VPP v26.06 DAD deployment proof (`TestVPPDHCPv6DADDeployment`) | Run on `Rex Claude` against `ze-vpp-deployment:latest` |
| Updated docs, RFC summaries, and 3 closed journal rows | `./le doc check all` and `./le rfc check` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Duplicate address hijack / traffic interception | Duplicate IPv6 address MUST be removed from VPP on `IP6_DAD_STATE_DUPLICATE` (RFC 4862 §5.4.5) and declined by DHCPv6 client without using it as source address (RFC 9915 §18.2.8). |
| Unbounded memory / goroutine growth | `dadTracker` map entries are bounded by live VPP IPv6 addresses and reclaimed on removal/delete/close; duplicate removal uses one bounded channel + one long-lived worker (never one goroutine per event; full channel drops cleanly with WARN rather than stalling `monitor.run`). |
| Unverified DAD acceptance | If VPP refuses `ip6_dad_enable_disable` or `want_ip6_dad_events`, `DADReported` remains false so Ze never treats unverified addresses as unique. |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read VPP v26.06 `ip6_dad.c` / `ip6_forward.c` and Ze producer; adjust design if needed |
| Lint failure | Fix inline; never suppress |
| Live VPP CRC or behavioral mismatch | Inspect live VPP v26.06 response in deployment test output; update `## Facts` and fix |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- VPP v26.06 `ip6_dad.c` intentionally leaves duplicate IPv6 addresses configured after emitting `IP6_DAD_STATE_DUPLICATE`, shifting RFC 4862 §5.4.5 removal responsibility to the control plane.
- VPP v26.06 `ip6_nd.c` fails tentative DAD entries on any received NA and on non-`::`-sourced NS, but does not fail on `::`-sourced NS; `RFC4862-5.4.3-1` / `RFC4862-5.4-1` documentation must state this accurately rather than over-claiming simultaneous-DAD coverage.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `silent-fall-through.md` | 2026-10-23 | the DHCPv6 client on the VPP backend performs and reads no DAD |
| `reconciler-claims-state-another-owner-installed.md` | 2026-10-18 | AC-1: `reconcileOnReadyWithJournal` on VPP, where no address lifetime is reported (moved in from `spec-network-services-1-iface-dataplane-defects`) |
| `reconciler-repairs-against-a-stale-snapshot.md` | 2026-10-17 | AC-2: `reconcileOnRegistryChange` ignores `applyIsOwed` (moved in from `spec-single-owner-reload-reconcile-2-iface-reconcile`) |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Deliver `ip6_dad` binapi at `internal/plugins/iface/vpp/binapi/ip6_dad/` (`binapi-generator v0.13.0`, importing `go.fd.io/govpp/api` + `memclnt`) | Bump `go.mod` to `v0.14.0-alpha`; add new package under `vendor/` via vendor patch | Obeys owner's pinned-dependency rule, compiles under `-mod=vendor` without touching `vendor/modules.txt`, shares GoVPP's message registry, and lets `TestBackendPluginAPIsAreDeclared` recognize `core/ip6_dad.api.json`. |
| Unify AC-1 and AC-3 around `RegisterLeasedAddresses` + idempotent `ReplaceAddressWithLifetime` | Layer a synthetic address lifetime map in `vppBackendImpl` | VPP has no address lifetimes and runs no SLAAC; all Ze lease clients already register through `RegisterLeasedAddresses`, avoiding duplicate state (`ai/rules/no-layering.md`). |
| Enable VPP global `ip6_dad` and subscribe `IP6DadEvent` on a dedicated Go channel in `vpp/monitor.go`, with one long-lived duplicate-removal worker | Subscribe on first DHCPv6 lease; share `SwInterfaceEvent` channel; call `RemoveAddress` inline on `monitor.run` | Covers all VPP unicast IPv6 addresses per RFC 4862 §5.4, avoids GoVPP double-close panic on `Unsubscribe`, and preserves `opMu` lock ordering without blocking the event loop. |
| Guard `reconcileOnRegistryChange` with `if applyIsOwed() { return }` | Reconcile against `owedApply.previous` | While `applyIsOwed()` is true, VPP may have no channel and is not converged on `previous`; deferring until `applyOwedConfig` applies the live `ownedAddresses()` snapshot in one pass. |

## Known Limitations

- Per-interface `DupAddrDetectTransmits` and `RetransTimer` configuration on VPP (`RFC4862-5.1-1`) is not added in this spec; Ze uses RFC 4862 defaults (1 transmit, 1.0 s delay).
- VPP v26.06 `src/vnet/ip6-nd/ip6_nd.c` does not trigger DAD conflict on a simultaneous `::`-sourced Neighbor Solicitation (only on NA and non-`::`-sourced NS); fixing VPP's C ND node is separate upstream/VPP-patch work if later needed.
- IPv4 DHCP (`ipv4 { dhcp }`) on VPP remains kernel-only (`ze:backend "kernel"`) and out of scope for this spec.

## RFC Documentation (Scope: protocol)

Add `// RFC NNNN Section X.Y: "<quoted requirement>"` above enforcing code:
- `// RFC 9915 Section 18.2.10.1: "The client MUST perform duplicate address detection as per Section 5.4 of [RFC4862]"` (already in `dhcp_v6_linux.go`, reinforced in `vpp/dad.go`)
- `// RFC 4862 Section 5.4: "Duplicate Address Detection MUST be performed on all unicast addresses prior to assigning them to an interface"` (in `vpp/dad.go` enablement)
- `// RFC 4862 Section 5.4.5: "A tentative address that is determined to be a duplicate as described above MUST NOT be assigned to an interface, and the node SHOULD log a system management error."` (in `vpp/dad.go` duplicate-removal worker)

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Files to Modify names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-7 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass: scoped package tests, functional parse tests, and live VPP v26.06 deployment test on `Rex Claude`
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
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Real-VPP v26.06 deployment test proves live uniqueness and duplicate detection

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
- **Commit `b4da1cec22` (`ifacevpp: enable VPP v26.06 core ip6_dad and duplicate removal`):**
  - Generated GoVPP `binapi-generator v0.13.0` bindings for VPP v26.06 core `ip6_dad.api` v1.0.0 (`// source: core/ip6_dad.api.json`, Apache-2.0) at `internal/plugins/iface/vpp/binapi/ip6_dad/{ip6_dad.ba.go,ip6_dad_rpc.ba.go}` and documented the package in `internal/plugins/iface/README.md`.
  - Added `internal/plugins/iface/vpp/dad.go` (`dadTracker`, `shouldTrackDAD`, `startDAD`, `safeHandleDADEvent`, `handleDADEvent`, `runDuplicateRemoval`, `removeDuplicateAddress`, `dumpIPv6PrefixForAddrLocked`, `hasExactPrefixLocked`).
  - Extended `internal/plugins/iface/vpp/monitor.go` (`startMonitor`, `stop`, `run`, `drainQueued`, `handleEvent`) with a dedicated `dadNotif`/`dadSub` notification channel and bounded duplicate-removal worker joined in `stop()`.
  - Extended `internal/plugins/iface/vpp/ifacevpp.go` (`AddAddress`, `ReplaceAddressWithLifetime`, `RemoveAddress`, `evictMissingLocked`, `Close`) and `internal/plugins/iface/vpp/delete.go` (`deleteAtIndexLocked`) to pre-mark added unicast IPv6 addresses `Tentative` while DAD is active, treat exact already-present prefixes on the same interface as an idempotent renewal, wrap `ADDRESS_NOT_FOUND_FOR_INTERFACE` as `os.ErrNotExist`, and reclaim `dadTracker` entries on removal/delete/eviction/close.
  - Extended `internal/plugins/iface/vpp/query.go` (`fillAddresses`) to overlay `dadTracker` `Tentative`/`DADFailed` flags onto IPv6 `AddrInfo` rows and set `info.DADReported = b.dad.active()` (refuse-by-default when inactive or degraded).
  - Added `internal/plugins/iface/vpp/dad_test.go` and updated event-routing fakes in `apply_test.go`, `index_reuse_wiring_test.go`, `link_hold_test.go`, and `monitor_stop_test.go`.
- **Commit `93dc1db48f` (`iface, dhcp: wire DHCPv6 on VPP and fix VPP reconcile`):**
  - Guarded `reconcileOnRegistryChange` (`internal/component/iface/config_apply.go`) with `if applyIsOwed() { return }` (AC-2), projected `leasedAddressSet()` entries keyed by `info.OsName` onto `info.Name` in `reconcileOnReadyWithJournal` for Ze-created VPP interfaces (`bond0`/`BondEthernet0`, `dum0`/`loop0`) (AC-1/AC-3), and updated the stale `learnedAddrSet` doc comment.
  - Removed `ze:backend "kernel"` from `container dhcpv6` inside `grouping ipv6-host` (`internal/component/iface/yang/ze-iface-conf.yang`) so `dhcpv6` inherits its enclosing interface kind's `ze:backend` gate under `walkBackendNode` narrowest-wins, updated `internal/component/iface/schema_linux_test.go` (`TestIfaceYANGDHCPBackendAnnotation`, approved by blinded `ze-test-judge` `7aad2ad2-5675-455d-a8d3-2fa40ed0459d`), and added `test/parse/iface-vpp-accepts-dhcpv6.ci` and `test/parse/iface-vpp-rejects-kernel-kind-dhcpv6.ci`.
  - Updated `v6Worker.openOnce` (`internal/plugins/iface/dhcp/dhcp_v6_linux.go`) to resolve the Linux UDP6 socket device via `iface.ResolveLinuxControl(w.c.ifaceName)` while keeping `w.device = binding.OsName` for `RegisterLeasedAddresses`, added `LinuxControlDevice` to `loopBackend` (`dhcp_v4_rig_linux_test.go`), and added `TestVPPDHCPv6WorkerDeclinesDuplicateAndAcceptsUnique` (`dhcp_v6_vpp_dad_linux_test.go`).
  - Added `TestRegistryReconcileWaitsForOwedApply` (`config_apply_deferred_test.go`) and `TestLearnedAddrSetVPPZeroLifetimeRegisteredLease` (`reconcile_learned_test.go`).
- **Commit `458c4b9cd1` (`ifacevpp: add live VPP v26.06 IPv6 DAD deployment test`):**
  - Added `internal/plugins/iface/vpp/dad_deployment_integration_linux_test.go` (`TestVPPDHCPv6DADDeployment`), proving live VPP v26.06 core `ip6_dad` CRC compatibility, unique IPv6 `Tentative -> preferred` transition, idempotent renewal, peer-NA duplicate detection and automatic VPP removal with `EventAddrRemoved`, `os.ErrNotExist` wrapping on `RemoveAddress`, and `StopMonitor` resetting `DADReported` to false against `ze-vpp-deployment:latest`.
- **Commit A (docs, RFC summaries, journal closure, citers, news fragment, spec closure):**
  - Updated `docs/features/interfaces.md`, `docs/guide/vpp.md`, `docs/guide/dataplane-features.md`, `docs/research/vpp-deployment-reference.md`, `docs/architecture/iface/logical-name-resolution.md`, `docs/architecture/iface/management.md`, `features/interfaces.md`, `standards/rfc/short/rfc9915.md`, `standards/rfc/short/rfc4862.md`, closed the 3 owned journal rows (`silent-fall-through.md`, `reconciler-claims-state-another-owner-installed.md`, `reconciler-repairs-against-a-stale-snapshot.md`) + updated `zero-value-as-valid-answer.md`, cleared all 4 full-path citers (`plan/handover/65-p1-fixes-ready-for-implementation.md`, `plan/post-release/features/spec-doctor-coverage-10-forwarding-vpp.md`, `plan/release/fixes/spec-network-services-1-iface-dataplane-defects.md`, `plan/release/fixes/spec-single-owner-reload-reconcile-2-iface-reconcile.md`), and wrote `website/changes/fragments/dhcpv6-dad-on-vpp.md`.

### Bugs Found/Fixed
- `vppBackendImpl.ReplaceAddressWithLifetime` previously delegated to `AddAddress`, which failed with `VNET_API_ERROR_DUPLICATE_IF_ADDRESS` (`-127`) when renewing an already-installed DHCPv6 lease on VPP; fixed in `ifacevpp.go` + `dad.go` (`hasExactPrefixLocked`), covered by `TestVPPReplaceAddressWithLifetimeIdempotentRefresh` and `TestVPPDHCPv6DADDeployment`.
- `reconcileOnReadyWithJournal` previously merged `leasedAddressSet()` only under the lease's `OsName`, which missed Ze-created VPP interfaces (`info.Name == "bond0"`, `info.OsName == "BondEthernet0"`); fixed in `internal/component/iface/config_apply.go`, covered by `TestLearnedAddrSetVPPZeroLifetimeRegisteredLease`.
- `reconcileOnRegistryChange` previously ignored `applyIsOwed()`, causing registry updates while a VPP apply was deferred to target uncreated devices; fixed in `internal/component/iface/config_apply.go`, covered by `TestRegistryReconcileWaitsForOwedApply`.
- `standards/rfc/short/rfc4862.md` still had 3 stale `{gap: ...}` sentences (`RFC4862-5.4-5`, `RFC4862-5.4.2-1`, `RFC4862-5.4.2-4`) claiming `iface-vpp` ran no DAD, and `website/changes/fragments/dhcpv6-dad-on-vpp.md` omitted 3 published website pages tied by source anchors (`website/compare/nos/services.md`, `website/use-cases/fttp-cpe/index.md`, `website/use-cases/site-to-site-vpn/index.md`); fixed during closure review.

### Documentation Updates
- `docs/features/interfaces.md`: updated DHCPv6 DAD prose, source anchors (`dad.go`, `monitor.go`, `query.go`, `ifacevpp.go`, `dhcp_v6_linux.go::openOnce`), VPP backend table (`AddAddress`, `RemoveAddress`, `ReplaceAddressWithLifetime`, `ListInterfaces`, `GetInterface`, `StartMonitor`), and footnote `[2]`.
- `docs/guide/vpp.md`: added `DHCPv6` to `ResolveLinuxControl` list and added `### IPv6 Duplicate Address Detection and DHCPv6` with source anchors (`dad.go`, `monitor.go`, `query.go`, `ifacevpp.go`, `dhcp_v6_linux.go`, `ze-iface-conf.yang`).
- `docs/guide/dataplane-features.md`: regenerated from live YANG removing `/interface/.../ipv6/dhcpv6` kernel-only rows while retaining kernel-only parent kinds and IPv4 DHCP.
- `docs/research/vpp-deployment-reference.md`: upgraded `## Facts` `ip6_dad` row with live `TestVPPDHCPv6DADDeployment` (`458c4b9cd1`, PASS 61.4s) evidence.
- `docs/architecture/iface/logical-name-resolution.md` and `docs/architecture/iface/management.md`: updated `ResolveLinuxControl` caller list and `DADReported` behavior for VPP (`dad.go`, `query.go`).
- `features/interfaces.md`: renewed `Doc review` entry for `docs/features/interfaces.md` and `docs/guide/pppoe.md`.
- `standards/rfc/short/rfc9915.md` (`RFC9915-18.2.10.1-1` partial annotation removed) and `standards/rfc/short/rfc4862.md` (`RFC4862-5.1-1`, `5.4-1`, `5.4-5`, `5.4.2-1`, `5.4.2-4`, `5.4.3-1`, `5.4.5-1`, and `Enrolment`/`Implementation` reasons updated).
- `./le doc check all`: main thread confirmed all touched doc anchors/hierarchy/coverage PASS (sandbox `../wiki` & `../gh-pages` unreadable + unrelated pre-existing BGP claims); re-check included in Owed commands after the closure edits to `rfc4862.md` and the news fragment.
- Public pages (`### Public Pages` + news fragment `checked:`): updated `docs/features/interfaces.md`, `docs/guide/vpp.md`, `docs/guide/dataplane-features.md`, `docs/research/vpp-deployment-reference.md` (Commit A); read and verified accurate without edit (`checked:`): `docs/guide/pppoe.md`, `website/compare/nos/interfaces.md`, `website/compare/nos/services.md`, `website/use-cases/fttp-cpe/index.md`, `website/use-cases/site-to-site-vpn/index.md` (`git grep -n "<!-- source:" website/` confirmed no other published website or comparison page links to changed files).
- Wiki pages left behind until the next wiki sync: `../wiki` is outside the closing agent's sandbox (`stat .../wiki/.git: operation not permitted`); `features/interfaces.md` (`docs/features/interfaces.md`), `docs/guide/vpp.md`, `docs/guide/dataplane-features.md`, and `docs/research/vpp-deployment-reference.md` were edited and any wiki pages following them will be listed on `./le commit create`'s `wiki=` line during the main thread's commit run.

### Deviations from Plan
- **Phase 1 delivery mechanism:** The original rework skeleton proposed a committed vendor patch under `internal/le/vendorpatch/patches/` adding `vendor/go.fd.io/govpp/binapi/ip6_dad/`. Empirical verification showed `go.fd.io/govpp@v0.13.0` does not contain `binapi/ip6_dad`, so `go mod vendor` omits it from `vendor/modules.txt`, Go `-mod=vendor` refuses the import, and `TestPatchedVendorModulesMatchUpstream` forbids modifying `vendor/modules.txt`. The design was amended and re-approved (`ef0037f1dd36`) to place the `binapi-generator v0.13.0` bindings at `internal/plugins/iface/vpp/binapi/ip6_dad/` (mirroring `internal/component/l2tp/pppoe/dataplane/vpp/binapi/feature/`).
- **Phase 2 YANG `ze:backend` form:** Initially considered writing `ze:backend "kernel vpp"` on `container dhcpv6`, which under `walkBackendNode` narrowest-wins would have overridden `ze:backend "kernel"` on kernel-only parent kinds (`veth`, `pppoe-client`). Instead removed `ze:backend "kernel"` from `container dhcpv6` so it inherits its enclosing parent kind's gate, verified by `TestIfaceYANGDHCPBackendAnnotation`, `iface-vpp-accepts-dhcpv6.ci`, and `iface-vpp-rejects-kernel-kind-dhcpv6.ci`.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Phase 1 initially attempted to add a new package `vendor/go.fd.io/govpp/binapi/ip6_dad/` via `internal/le/vendorpatch/patches/` | `go.fd.io/govpp@v0.13.0` lacks `binapi/ip6_dad`, so `go mod vendor` never lists it in `vendor/modules.txt`, `-mod=vendor` refuses the import, and `TestPatchedVendorModulesMatchUpstream` forbids patching `vendor/modules.txt` | Build / vendor-patch test failure during Phase 1 | Re-approved design (`ef0037f1dd36`) placing `binapi-generator v0.13.0` bindings at `internal/plugins/iface/vpp/binapi/ip6_dad/` (matching `pppoe/dataplane/vpp/binapi/feature/`); scripted cleanup of untracked `govpp_ip6_dad_patch_test.go` in `tmp/delete-8002006c.sh` |
| approach | Phase 2 initially considered setting `ze:backend "kernel vpp"` on `container dhcpv6` inside shared `grouping ipv6-host` | `walkBackendNode` applies narrowest-wins, so an explicit `ze:backend "kernel vpp"` on a child node overrides `ze:backend "kernel"` on enclosing kernel-only kinds (`veth`, `pppoe-client`) | `TestIfaceYANGDHCPBackendAnnotation` and `walkBackendNode` inspection during Phase 2 | Removed `ze:backend "kernel"` from `container dhcpv6` so it inherits its parent's gate; added negative parse tests for `veth` (`iface-vpp-accepts-dhcpv6.ci`) and `pppoe-client` (`iface-vpp-rejects-kernel-kind-dhcpv6.ci`) |
| approach | Phase 4 doc pass left 3 stale "VPP runs no DAD" `{gap: ...}` sentences in `standards/rfc/short/rfc4862.md` (`5.4-5`, `5.4.2-1`, `5.4.2-4`) and listed only 2 of 5 owed published pages under `checked:` in `website/changes/fragments/dhcpv6-dad-on-vpp.md` | `newsReach.owed` requires every published website page whose `<!-- source: ... -->` anchor names a changed file (`ze-iface-conf.yang`, `dhcp_v6_linux.go`) to be updated or named in `checked:` | Independent `/ze-close` review (`git grep "<!-- source:" website/` and full read of `rfc4862.md`) | Updated the 3 stale `rfc4862.md` gap descriptions and read + added `website/compare/nos/services.md`, `website/use-cases/fttp-cpe/index.md`, and `website/use-cases/site-to-site-vpn/index.md` to `checked:` in Commit A |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Generate and ship GoVPP `binapi-generator v0.13.0` bindings for VPP v26.06 core `ip6_dad.api` v1.0.0 keeping `go.mod` at `v0.13.0` | Done | `internal/plugins/iface/vpp/binapi/ip6_dad/{ip6_dad.ba.go,ip6_dad_rpc.ba.go}` | `// source: core/ip6_dad.api.json`; `TestBackendPluginAPIsAreDeclared` PASS |
| Enable VPP core `ip6_dad` and subscribe `IP6DadEvent` on dedicated monitor channel, pre-mark tentative, and remove duplicates on conflict per RFC 4862 §5.4.5 | Done | `internal/plugins/iface/vpp/dad.go`, `monitor.go`, `ifacevpp.go`, `delete.go` | Dedicated `dadNotif`/`dadSub` + bounded `runDuplicateRemoval` worker |
| Report live `DADReported`, `Tentative`, and `DADFailed` in `GetInterface`/`ListInterfaces` with refuse-by-default degradation | Done | `internal/plugins/iface/vpp/query.go` (`fillAddresses`) | `info.DADReported = b.dad.active()` |
| Idempotent `ReplaceAddressWithLifetime` on exact existing prefix and `os.ErrNotExist` wrapping on `ADDRESS_NOT_FOUND_FOR_INTERFACE` | Done | `internal/plugins/iface/vpp/ifacevpp.go`, `dad.go` (`hasExactPrefixLocked`) | Preserves `DUPLICATE_IF_ADDRESS` for different interface/prefix length |
| Wire DHCPv6 on VPP via YANG parent-gate inheritance and `iface.ResolveLinuxControl` | Done | `internal/component/iface/yang/ze-iface-conf.yang`, `internal/plugins/iface/dhcp/dhcp_v6_linux.go` (`v6Worker.openOnce`) | Retains `binding.OsName` as `w.device` for `RegisterLeasedAddresses` |
| Guard `reconcileOnRegistryChange` with `applyIsOwed()` and preserve zero-lifetime VPP leases across commits (including `OsName -> Name`) | Done | `internal/component/iface/config_apply.go` (`reconcileOnRegistryChange`, `reconcileOnReadyWithJournal`, `learnedAddrSet`) | Covers native ethernet and Ze-created VPP interfaces (`bond0`/`BondEthernet0`) |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestLearnedAddrSetVPPZeroLifetimeRegisteredLease`, `TestVPPReplaceAddressWithLifetimeIdempotentRefresh`, `TestVPPDHCPv6DADDeployment` | Spares registered leases (both `Name == OsName` and `Name != OsName`) and `fe80::`; idempotent renewal on exact prefix |
| AC-2 | Done | `TestRegistryReconcileWaitsForOwedApply` | Zero backend calls while `applyIsOwed()`; applies `ownedAddresses()` on `applyOwedConfig`; immediate when `!applyIsOwed()` |
| AC-3 | Done | `TestLearnedAddrSetVPPZeroLifetimeRegisteredLease` | Zero-lifetime registered lease and unconfigured `fe80::` spared; dropped static address removed |
| AC-4 | Done | `TestBackendPluginAPIsAreDeclared`, `./le arch tier check`, `TestVPPDHCPv6DADDeployment` (`CheckCompatiblity`) | All 7 `ip6_dad` CRCs accepted by live VPP v26.06; `go.mod` pinned at `v0.13.0` |
| AC-5 | Done | `TestVPPDADEnableSubscribeAndTransitions`, `TestVPPDADStopMonitorAndDeleteCleanup`, `TestVPPDHCPv6WorkerDeclinesDuplicateAndAcceptsUnique`, `TestVPPDHCPv6DADDeployment` | Pre-marked `Tentative` -> `PREFERRED` (`DADReported: true`); IPv4/`::1` skipped; inactive/failed setup keeps `DADReported: false` |
| AC-6 | Done | `TestVPPDADDuplicateRemovesAddressAndReportsFailure`, `TestVPPDHCPv6WorkerDeclinesDuplicateAndAcceptsUnique`, `TestVPPDHCPv6DADDeployment` | Peer NA triggers `IP6_DAD_STATE_DUPLICATE` -> ERROR log + VPP removal + `EventAddrRemoved` + DHCPv6 Decline; unique leases preserved; `ADDRESS_NOT_DELETABLE` logged once without retry |
| AC-7 | Done | `TestIfaceYANGDHCPBackendAnnotation`, `test/parse/iface-vpp-accepts-dhcpv6.ci`, `test/parse/iface-vpp-rejects-kernel-kind-dhcpv6.ci`, `TestVPPDHCPv6WorkerDeclinesDuplicateAndAcceptsUnique` | Accepts `dhcpv6` on VPP-capable kinds; refuses kernel-only `veth`/`pppoe-client` with `dhcpv6` and IPv4 `dhcp`; `openOnce` dials `ResolveLinuxControl` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestBackendPluginAPIsAreDeclared` | Done | `internal/le/build/vpp/declared_test.go` | PASS (Mac, 3.6s) |
| `TestRegistryReconcileWaitsForOwedApply` | Done | `internal/component/iface/config_apply_deferred_test.go` | PASS (Mac, 13.0s pkg run) |
| `TestLearnedAddrSetVPPZeroLifetimeRegisteredLease` | Done | `internal/component/iface/reconcile_learned_test.go` | PASS (Mac, 13.0s pkg run) |
| `TestVPPDADEnableSubscribeAndTransitions` | Done | `internal/plugins/iface/vpp/dad_test.go` | PASS (Mac, 7.5s pkg run) |
| `TestVPPDADDuplicateRemovesAddressAndReportsFailure` | Done | `internal/plugins/iface/vpp/dad_test.go` | PASS (Mac, 7.5s pkg run) |
| `TestVPPReplaceAddressWithLifetimeIdempotentRefresh` | Done | `internal/plugins/iface/vpp/dad_test.go` | PASS (Mac, 7.5s pkg run) |
| `TestVPPDADStopMonitorAndDeleteCleanup` | Done | `internal/plugins/iface/vpp/dad_test.go` | PASS (Mac, 7.5s pkg run) |
| `TestVPPDHCPv6WorkerDeclinesDuplicateAndAcceptsUnique` | Done | `internal/plugins/iface/dhcp/dhcp_v6_vpp_dad_linux_test.go` | PASS (Linux `Rex Claude`, 77.0s full `dhcp` pkg) |
| `iface-vpp-accepts-dhcpv6.ci` (+ `iface-vpp-rejects-kernel-kind-dhcpv6.ci`) | Done | `test/parse/iface-vpp-accepts-dhcpv6.ci`, `test/parse/iface-vpp-rejects-kernel-kind-dhcpv6.ci` | PASS (Mac 20/20 stress-repro + Linux `Rex Claude`) |
| `TestVPPDHCPv6DADDeployment` | Done | `internal/plugins/iface/vpp/dad_deployment_integration_linux_test.go` | PASS (Linux `Rex Claude`, `ze-vpp-deployment:latest` VPP v26.06-release, 61.4s) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/plugins/iface/vpp/binapi/ip6_dad/{ip6_dad.ba.go,ip6_dad_rpc.ba.go}`, `internal/plugins/iface/README.md` | Done | Landed in `b4da1cec22` |
| `internal/plugins/iface/vpp/{dad.go,dad_test.go,monitor.go,ifacevpp.go,delete.go,query.go,apply_test.go,index_reuse_wiring_test.go,link_hold_test.go,monitor_stop_test.go}` | Done | Landed in `b4da1cec22` |
| `internal/component/iface/{config_apply.go,config_apply_deferred_test.go,reconcile_learned_test.go,schema_linux_test.go,yang/ze-iface-conf.yang}` | Done | Landed in `93dc1db48f` |
| `internal/plugins/iface/dhcp/{dhcp_v6_linux.go,dhcp_v4_rig_linux_test.go,dhcp_v6_vpp_dad_linux_test.go}` | Done | Landed in `93dc1db48f` |
| `test/parse/{iface-vpp-accepts-dhcpv6.ci,iface-vpp-rejects-kernel-kind-dhcpv6.ci}` | Done | Landed in `93dc1db48f` |
| `internal/plugins/iface/vpp/dad_deployment_integration_linux_test.go` | Done | Landed in `458c4b9cd1` |
| Public docs, RFC summaries, 4 journal files, 4 citer updates, news fragment, spec closure (19 files) | Done | Commit A |

### Audit Summary
- **Total items:** 29 (6 Task requirements, 7 ACs, 10 TDD/functional/deployment tests, 6 file groups)
- **Done:** 29
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (recorded in Deviations: local `vpp/binapi/ip6_dad` instead of vendor patch; parent-gate inheritance on `container dhcpv6` instead of `ze:backend "kernel vpp"`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Enable and track VPP v26.06 core IPv6 DAD (`ip6_dad` v1.0.0) in the VPP interface backend | Live VPP v26.06 deployment integration test + unit tests | `TestVPPDHCPv6DADDeployment` (`internal/plugins/iface/vpp/dad_deployment_integration_linux_test.go`, PASS 61.4s on `ze-vpp-deployment:latest` at `458c4b9cd1`: all 7 `ip6_dad` CRCs verified by `CheckCompatiblity`, `Tentative -> preferred` transition with `DADReported: true`); `TestVPPDADEnableSubscribeAndTransitions`, `TestVPPDADStopMonitorAndDeleteCleanup` PASS |
| Remove duplicate IPv6 addresses from VPP on conflict (RFC 4862 §5.4.5) and send DHCPv6 Decline (RFC 9915 §18.2.10.1 & §18.2.8) | Live VPP v26.06 deployment integration test + Linux DHCPv6 worker test | `TestVPPDHCPv6DADDeployment` (peer NA triggered `IP6_DAD_STATE_DUPLICATE`, duplicate address absent from `vppctl show interface address host-vpp0`, `EventAddrRemoved` emitted, unique address retained); `TestVPPDHCPv6WorkerDeclinesDuplicateAndAcceptsUnique` (PASS in full `dhcp` Linux suite, 77.0s: dials `ResolveLinuxControl` LCP TAP, sends Decline for duplicate only, renews unique address) |
| Allow DHCPv6 on VPP-capable interface kinds while refusing kernel-only kinds and IPv4 DHCP | Functional `.ci` parse tests + YANG unit test | `test/parse/iface-vpp-accepts-dhcpv6.ci` (PASS, 20/20 load), `test/parse/iface-vpp-rejects-kernel-kind-dhcpv6.ci` (PASS on Linux), `test/parse/iface-vpp-rejects-dhcp.ci` (PASS), `TestIfaceYANGDHCPBackendAnnotation` (PASS on Linux) |
| Close moved-in VPP reconcile defects (`applyIsOwed()` guard on `reconcileOnRegistryChange` + zero-lifetime VPP registered lease preservation + idempotent renewal) | Unit tests + live VPP renewal proof | `TestRegistryReconcileWaitsForOwedApply` (PASS), `TestLearnedAddrSetVPPZeroLifetimeRegisteredLease` (PASS, both `Name == OsName` and `bond0`/`BondEthernet0`), `TestVPPReplaceAddressWithLifetimeIdempotentRefresh` (PASS), `TestVPPDHCPv6DADDeployment` renewal check (PASS) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None — every in-scope item (AC-1..AC-7, live VPP v26.06 deployment proof, docs, RFC summaries, and 3 owned journal rows) is implemented and verified. Out-of-scope known limitations (per-interface VPP `DupAddrDetectTransmits`, upstream VPP `ip6_nd.c` simultaneous `::`-sourced NS handling, IPv4 DHCP on VPP) were explicitly excluded by the approved design. | N/A | N/A |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/dhcpv6-dad-on-vpp-866cf3d0-3c39-4a08-998f-9ce07908a2ab.md` |
| `./le spec review check` | CLEAN (`23 code files, 42 total files, verdict=clean`) |
| Rounds | 1 |
| Reviewer lenses used | logic+wiring+concurrency, security+edge-cases+allocation, design-documents+RFC+docs+public-pages+7-question Go style pass (`/ze-review` + `/ze-review-spec`) |

### Run 1
| Check | Outcome | Findings |
|-------|---------|----------|
| `/ze-review` | CLEAN | 0 BLOCKER, 0 ISSUE in shipped Go (`b4da1cec22`, `93dc1db48f`, `458c4b9cd1`); 7-question Go style pass (`docs/contributing/ze-go-style.md`) and `./le go style check` all OK; 2 doc/fragment issues caught and repaired inline in Commit A (`standards/rfc/short/rfc4862.md` 3 stale gap sentences; `website/changes/fragments/dhcpv6-dad-on-vpp.md` 3 missing `checked:` website pages) |
| `/ze-review-spec` | CLEAN | 0 BLOCKER, 0 ISSUE — AC-1..AC-7, all 4 wiring rows, all 21 design-document reads, all 3 owned journal rows, and all citers verified against producing code |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | ISSUE | Three `{gap: ...}` rows in `standards/rfc/short/rfc4862.md` (`RFC4862-5.4-5`, `RFC4862-5.4.2-1`, `RFC4862-5.4.2-4`) still claimed `iface-vpp` installs addresses with no DAD step | `standards/rfc/short/rfc4862.md` | Updated the 3 gap explanations to reflect live VPP v26.06 `ip6_dad` enablement while keeping their honest `{gap: ...}` status for unverified sub-assertions |
| doc-2 | ISSUE | `website/changes/fragments/dhcpv6-dad-on-vpp.md` `checked:` omitted 3 published website pages whose `<!-- source: ... -->` links name changed files (`ze-iface-conf.yang`, `dhcp_v6_linux.go`) | `website/changes/fragments/dhcpv6-dad-on-vpp.md` | Read `website/compare/nos/services.md`, `website/use-cases/fttp-cpe/index.md`, and `website/use-cases/site-to-site-vpn/index.md` in full, confirmed all accurate, and added them to `checked:` |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/plugins/iface/vpp/binapi/ip6_dad/{ip6_dad.ba.go,ip6_dad_rpc.ba.go}` | Yes | `ls -l`: 11901 bytes (`ip6_dad.ba.go`), 2263 bytes (`ip6_dad_rpc.ba.go`) |
| `internal/plugins/iface/vpp/{dad.go,dad_test.go,dad_deployment_integration_linux_test.go}` | Yes | `ls -l`: 14034 bytes (`dad.go`), 27031 bytes (`dad_test.go`), 12806 bytes (`dad_deployment_integration_linux_test.go`) |
| `internal/plugins/iface/dhcp/dhcp_v6_vpp_dad_linux_test.go` | Yes | `ls -l`: 14772 bytes |
| `test/parse/{iface-vpp-accepts-dhcpv6.ci,iface-vpp-rejects-kernel-kind-dhcpv6.ci}` | Yes | `ls -l`: 1739 bytes, 1392 bytes |
| `website/changes/fragments/dhcpv6-dad-on-vpp.md` | Yes | `ls -l`: 2133 bytes |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | VPP reconcile preserves registered zero-lifetime leases (both `Name == OsName` and `Name != OsName`) and unconfigured `fe80::`; `ReplaceAddressWithLifetime` refreshes exact existing prefixes idempotently | Read `reconcileOnReadyWithJournal` (`internal/component/iface/config_apply.go`) and `ReplaceAddressWithLifetime`/`hasExactPrefixLocked` (`internal/plugins/iface/vpp/ifacevpp.go`, `internal/plugins/iface/vpp/dad.go`); `TestLearnedAddrSetVPPZeroLifetimeRegisteredLease`, `TestVPPReplaceAddressWithLifetimeIdempotentRefresh`, and `TestVPPDHCPv6DADDeployment` PASS |
| AC-2 | `reconcileOnRegistryChange` skips while `applyIsOwed()` is true | Read `reconcileOnRegistryChange` (`internal/component/iface/config_apply.go`); `TestRegistryReconcileWaitsForOwedApply` PASS |
| AC-3 | Commit spares zero-lifetime registered lease and unconfigured `fe80::` while removing dropped static address | Read `learnedAddrSet` and `reconcileOnReadyWithJournal` (`internal/component/iface/config_apply.go`); `TestLearnedAddrSetVPPZeroLifetimeRegisteredLease` PASS |
| AC-4 | `ip6_dad` bindings compile under `-mod=vendor` with `go.mod` at `v0.13.0`, recognized as core VPP API, and accepted by live VPP v26.06 | Read `internal/plugins/iface/vpp/binapi/ip6_dad/ip6_dad.ba.go` (`// source: core/ip6_dad.api.json`, `VersionCrc = 0xf43fb69c`); `TestBackendPluginAPIsAreDeclared` PASS (3.6s), `./le arch tier check` PASS, live `CheckCompatiblity` PASS in `TestVPPDHCPv6DADDeployment` |
| AC-5 | `StartMonitor` enables `ip6_dad` and subscribes `IP6DadEvent`; unicast IPv6 pre-marked `Tentative` until `PREFERRED`; inactive/failed setup keeps `DADReported: false` | Read `startDAD`, `dadTracker`, `fillAddresses` (`internal/plugins/iface/vpp/dad.go`, `internal/plugins/iface/vpp/query.go`); `TestVPPDADEnableSubscribeAndTransitions`, `TestVPPDADStopMonitorAndDeleteCleanup`, `TestVPPDHCPv6WorkerDeclinesDuplicateAndAcceptsUnique`, and `TestVPPDHCPv6DADDeployment` PASS |
| AC-6 | Duplicate IPv6 address triggers `DADFailed`, ERROR log, VPP removal via dedicated worker, `EventAddrRemoved`, and DHCPv6 Decline without disturbing unique leases | Read `handleDADEvent`, `runDuplicateRemoval`, `removeDuplicateAddress` (`internal/plugins/iface/vpp/dad.go`); `TestVPPDADDuplicateRemovesAddressAndReportsFailure`, `TestVPPDHCPv6WorkerDeclinesDuplicateAndAcceptsUnique`, and `TestVPPDHCPv6DADDeployment` PASS |
| AC-7 | `dhcpv6` accepted on VPP-capable kinds, refused on kernel-only kinds (`veth`, `pppoe-client`) and IPv4 `dhcp`; `v6Worker.openOnce` dials `ResolveLinuxControl` | Read `container dhcpv6` (`internal/component/iface/yang/ze-iface-conf.yang`), `v6Worker.openOnce` (`internal/plugins/iface/dhcp/dhcp_v6_linux.go`), and `test/parse/iface-vpp-{accepts,rejects-kernel-kind}-dhcpv6.ci`; `TestIfaceYANGDHCPBackendAnnotation`, both `.ci` parse tests (20/20 load + Linux), `iface-vpp-rejects-dhcp.ci`, and `TestVPPDHCPv6WorkerDeclinesDuplicateAndAcceptsUnique` PASS |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze config validate` with VPP `ethernet` `dhcpv6` (positive) and VPP `veth` `dhcpv6` (negative) | `test/parse/iface-vpp-accepts-dhcpv6.ci` | Read in full: `seq=1` asserts `exit=0` + `configuration valid` for `ethernet eth0` `dhcpv6`; `seq=2` asserts `exit=1` + `/interface/veth/veth0: feature not supported by backend "vpp" (supported: kernel)`; verified PASS (20/20 load) |
| `ze config validate` with VPP `pppoe-client` `dhcpv6` (negative, Linux) | `test/parse/iface-vpp-rejects-kernel-kind-dhcpv6.ci` | Read in full: `seq=1` asserts `exit=1` + `/interface/pppoe-client/pppoe0: feature not supported by backend "vpp" (supported: kernel)`; verified PASS on Linux `Rex Claude` |
| Live VPP v26.06 `StartMonitor` + `ReplaceAddressWithLifetime` + `IP6DadEvent` + duplicate removal + `v6Worker.checkDAD` Decline | `internal/plugins/iface/vpp/dad_deployment_integration_linux_test.go` (`TestVPPDHCPv6DADDeployment`) + `internal/plugins/iface/dhcp/dhcp_v6_vpp_dad_linux_test.go` (`TestVPPDHCPv6WorkerDeclinesDuplicateAndAcceptsUnique`) | Verified PASS on Linux `Rex Claude` (61.4s live VPP v26.06; 77.0s full `dhcp` pkg) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestVPPDHCPv6DADDeployment` on `ze-vpp-deployment:latest` (`458c4b9cd1`, PASS 61.4s): `CheckCompatiblity` accepted all 7 `ip6_dad` CRCs against VPP v26.06-release |
| A-2 | confirmed | `TestRegistryReconcileWaitsForOwedApply` (`93dc1db48f`, PASS): `applyIsOwed()` defers registry reconcile until `applyOwedConfig` runs |
| A-3 | confirmed | `TestVPPDHCPv6DADDeployment` (PASS) + `TestVPPDADEnableSubscribeAndTransitions` (`b4da1cec22`, PASS): `shouldTrackDAD` skips IPv4/`::1`/multicast/unspecified while unicast IPv6 transitions `Tentative -> preferred` |
| A-4 | confirmed | `TestVPPDHCPv6DADDeployment` (PASS): peer0 NA triggered `IP6_DAD_STATE_DUPLICATE`, duplicate removed from VPP (`show interface address host-vpp0` clear), `EventAddrRemoved` emitted |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/features/interfaces.md`, `docs/guide/vpp.md`, `docs/architecture/iface/{logical-name-resolution,management}.md` | Verified every claim and source anchor against `dad.go`, `monitor.go`, `query.go`, `ifacevpp.go`, `dhcp_v6_linux.go`, `config_apply.go`, and `ze-iface-conf.yang` | Yes |
| `docs/guide/dataplane-features.md` and `docs/research/vpp-deployment-reference.md` | Verified regenerated YANG table removes `/interface/.../ipv6/dhcpv6` kernel-only rows while preserving kernel-only kinds and IPv4 DHCP; `## Facts` cites live `TestVPPDHCPv6DADDeployment` PASS at `458c4b9cd1` | Yes |
| `standards/rfc/short/{rfc9915,rfc4862}.md`, `features/interfaces.md`, `website/changes/fragments/dhcpv6-dad-on-vpp.md`, and 4 cleared citers | Verified `git grep "plan/post-release/features/spec-dhcpv6-dad-on-vpp.md"` returns 0 matches; read all 5 `checked:` pages (`docs/guide/pppoe.md`, `website/compare/nos/{interfaces,services}.md`, `website/use-cases/{fttp-cpe,site-to-site-vpn}/index.md`) in full; `./le rfc tree` confirms 0 proof-pending rows on `rfc9915` (89 Ze proven, 3 OS verified) and `rfc4862` (5 OS verified, 11 gaps); `./le spec design check` returns `ready to present` | Yes |
