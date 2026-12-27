# Spec: vrrp-7 -- VRRP on the VPP Dataplane

<!-- DESIGN-TIME template: everything that must exist BEFORE code is written.
     The closure half (Implementation Summary, Audit, Goal Validation, Review
     Gate, Pre-Commit Verification, Mistake Log) lives in
     plan/templates/TEMPLATE-CLOSURE.md and is APPENDED by /ze-close at step 1. -->

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P3 |
| Subsystem | bfd-vrrp |
| Release reason | Post-release by owner ruling of 2026-11-28 (`ai/META-DECISIONS.md`, Goal and scope): VPP is post-release and does not hold the first release; native VPP VRRP is owed before VPP is announced as supported. |
| Depends | - |
| Phase | 4/4 |
| Handoff | - |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-27 |
| Checked at | `016e126354` |
| Verdict | REWORK |
| Evidence: targets exist | Core producers exist at HEAD: `internal/plugins/vrrp/{groups.go,engine.go,register.go,cmd_show.go,telemetry.go,doctor.go,backend_guard_test.go,register_interface_use.go,yang/ze-vrrp-conf.yang}`, `internal/component/vpp/{startupconf.go,startup_feature.go,verify_refs.go,incarnation/}`, `internal/plugins/traffic/vpp/{register.go,interface_roles.go,restored_linux.go,apply_test.go}`, `internal/le/build/vpp/declared_test.go`, `docs/guide/vrrp.md`, `features/vrrp.md`. Stale skeleton refs removed: `test/vrrp/vrrp-vpp-reject.ci` (replaced by `test/vrrp/vrrp-config-invalid.ci` `seq=11`), `rfc/short/rfc{9568,3768}.md` (now `standards/rfc/short/`), closed `plan/spec-vrrp-{0-umbrella,5-plugin}.md`, retired `./le verify` commands. |
| Evidence: defect open | Both `container vrrp` nodes in `internal/plugins/vrrp/yang/ze-vrrp-conf.yang` still carry `ze:backend "kernel"`, `livePlatform.parentIfindex` enforces `iface.ResolveForBackend("kernel", parent)` (`TestParentIfindexRequiresKernelBackend`), and `features/vrrp.md` lists this spec under `Scope gaps`. |
| Evidence: ground shifted | Four shifts since 2026-07-14: (1) `internal/component/config/backend_gate.go` (`walkBackendNode`, narrowest-wins) gates `ze:backend`; removing `ze:backend "kernel"` from `container vrrp` inherits parent list gates (`ethernet`/`bond`/`dummy` allow VPP while `veth`/`bridge` keep `ze:backend "kernel"`). (2) `feature-gates.txt` separates `ze_vrrp` and `ze_vpp`; placing VPP VRRP inside `internal/plugins/iface/vpp/` would violate compile-tag and VRRP-agnostic `iface` boundaries (`docs/architecture/vrrp/vrrp-first-hop-redundancy.md`), whereas `internal/plugins/vrrp/vpp` under `ze_vpp` in `feature-gates.txt` emits `//go:build ze_vrrp && ze_vpp` automatically. (3) Pinned `go.fd.io/govpp v0.13.0` already ships `go.fd.io/govpp/binapi/vrrp` (`APIVersion = "1.1.1"`, `VersionCrc = 0x674aea12`, `// source: plugins/vrrp.api.json`) needing only `go mod vendor`, while `vpp.RegisterStartupFeature` and `vpp.RegisterInterfaceRoleProvider` handle `vrrp_plugin.so` startup loading, CRC checks, doctor checks, and role conflict checks. (4) VPP's `vrrp_plugin.so` (`vrrp_adv_csum` in `vrrp_packet.c`) computes RFC 5798 IPv4 pseudo-header checksums and implements VRRPv3 only with no `preempt-delay-seconds` hold timer, settling the exact-or-reject verify matrix. |
| Evidence: existing mechanisms | Skeleton lacked `## Existing Mechanisms`, `## Subsystems changed`, `## Design documents`, and `### Changed-Wire Census`, and carried pre-filled closure sections. |

The goal stands in full and every target remains open, so this skeleton is reworked into a full design fitting today's `main`.

## Task

Bring native VRRPv3 (IPv4 and IPv6) to VPP-backed interfaces (`interface backend vpp`) using VPP v26.06's built-in `vrrp_plugin.so` binary API (`go.fd.io/govpp/binapi/vrrp`, already present in pinned `go.fd.io/govpp v0.13.0`).

The kernel VRRP implementation (`internal/plugins/vrrp`) uses private macvlan devices, raw IP proto-112 sockets, and nftables accept/backup/owner filters — none of which apply to VPP interfaces. Instead of porting macvlans onto VPP or putting VRRP knowledge into `internal/plugins/iface/vpp`, this spec adds a backend-dispatch seam to `internal/plugins/vrrp` and implements the VPP backend in a compound-gated subpackage `internal/plugins/vrrp/vpp` (`//go:build ze_vrrp && ze_vpp`, listed under `ze_vpp` in `feature-gates.txt`).

Key requirements:
- **YANG backend inheritance (`internal/plugins/vrrp/yang/ze-vrrp-conf.yang`):** Remove `ze:backend "kernel"` from both `container vrrp` nodes (`grouping vrrp-group-ipv4` and `grouping vrrp-group-ipv6`) so `container vrrp` inherits its enclosing parent interface list's `ze:backend` gate (`walkBackendNode` narrowest-wins). `ethernet`, `bond`, and `dummy` (untagged and VLAN units) accept `vrrp` on `backend vpp`; kernel-only `veth` and `bridge` remain refused on `backend vpp`. Regenerate `docs/guide/dataplane-features.md`.
- **Exact-or-reject verification on VPP:** When `interface backend vpp` is selected and VRRP groups are configured, `internal/plugins/vrrp`'s backend verifier dispatches to the registered `"vpp"` verifier (or fails closed naming `ze_vpp` in builds without `ze_vpp`):
  - Refuse `version 2` (VPP `vrrp_plugin.so` implements VRRPv3 only).
  - Refuse IPv4 `checksum rfc9568` (default when omitted) because VPP's `vrrp_adv_csum` (`src/plugins/vrrp/vrrp_packet.c`) always computes the RFC 5798 IPv4 pseudo-header checksum; the error names `interface backend vpp`, the group, the cause, and the fix `set ... checksum rfc5798-compatible` (or `interface backend kernel`). IPv6 uses the RFC 8200 pseudo-header in both RFC 5798 and RFC 9568, so IPv6 needs no `checksum` leaf.
  - Refuse `preempt-delay-seconds > 0` (VPP `vrrp.api` has no preemption hold-down timer; fix names `delete ... preempt-delay-seconds` or `0`).
  - Accept all VPP-exact leaves: `vrid` (1..255), `virtual-address` (1..16 IPv4, or IPv6 with link-local first), `priority` (1..254, owner forced to 255), `preempt` (`VRRP_API_VR_PREEMPT`), `accept-mode` (`VRRP_API_VR_ACCEPT`, owner forced true), `advertise-interval-milliseconds` (10..40950 in 10 ms centisecond steps), and `track interface <name> { priority-decrement <1..254>; }` (`VrrpVrTrackIfAddDel`).
- **VPP startup, role, and lifecycle integration (`internal/plugins/vrrp/vpp`):**
  - Vendor `go.fd.io/govpp/binapi/vrrp` from pinned `go.fd.io/govpp v0.13.0` (no `go.mod` bump, no vendor patches).
  - Register `vrrp_plugin.so` and every used `binapi/vrrp` message through `vpp.RegisterStartupFeature` (emitting `plugin vrrp_plugin.so { enable }` in `startup.conf`, runtime CRC checks, and doctor code `doctor-vpp-vrrp-plugin`, satisfying `TestBackendPluginAPIsAreDeclared`).
  - Register `vpp.RegisterInterfaceRoleProvider("vrrp-vpp", ...)` reporting `vpp.RoleFeature` for every active VRRP group's hosting interface (including `<iface>.<vlan-id>` for VLAN units).
  - Reconcile VPP virtual routers through a scripted `vrrpOps` seam (`VrrpVrAddDel`, `VrrpVrStartStop`, `VrrpVrTrackIfAddDel`, `VrrpVrDump`, `VrrpVrTrackIfDump`, `WantVrrpVrEvents`), using `iface.ResolveVPPIndex` for parent and tracked interfaces, `incarnation.Tracker` + `iface.FollowDataplaneRestored` for VPP restart replay, and one dedicated long-lived event worker reading `VrrpVrEvent` to drive `ze_vrrp_state`, `ze_vrrp_transitions_total`, and `vrrp:state-change` events.
  - Serve `show vrrp` (default, `| limit name`, `| status`, `| summary`, `| statistics`) and `clear vrrp statistics all` through the existing `internal/plugins/vrrp` command handlers with live `VrrpVrDump` readback (`state`, `effective-priority`, `active-interval-milliseconds`, `skew-time-microseconds`, `master-down-interval-microseconds`).

## Existing Mechanisms

| Mechanism | Where it lives | What it does today | Disposition |
|-----------|---------------|-------------------|-------------|
| VRRP config extraction, cross-leaf verifier, and command surface | `internal/plugins/vrrp/{groups.go,register.go,cmd_show.go,telemetry.go,doctor.go}` | Extracts `[]GroupSpec`, validates RFC 9568/3768 cross-leaf rules, runs kernel engine, serves `show vrrp` / `clear vrrp statistics all`, exports `ze_vrrp_state` & `ze_vrrp_transitions_total`, and emits `vrrp:state-change` events. | **Extends** — adds a backend registration seam (`RegisterBackend`, verifier + driver factory) in `internal/plugins/vrrp/backend.go` so `interface backend vpp` dispatches verify, apply, stop, show, and stats to `internal/plugins/vrrp/vpp` while keeping `"kernel"` unchanged. |
| Config `ze:backend` narrowest-wins walk | `internal/component/config/backend_gate.go` (`walkBackendNode`), `internal/plugins/vrrp/yang/ze-vrrp-conf.yang` | Refuses `ze:backend "kernel"` containers under `interface backend vpp` and generates `docs/guide/dataplane-features.md`. | **Extends** — removes `ze:backend "kernel"` from both `container vrrp` nodes so `vrrp` inherits parent list gates (`ethernet`/`bond`/`dummy` allow VPP; `veth`/`bridge` stay `kernel`-only). |
| VPP startup feature registry & API declaration gate | `internal/component/vpp/startup_feature.go` (`RegisterStartupFeature`), `internal/le/build/vpp/declared_test.go` (`TestBackendPluginAPIsAreDeclared`) | Emits `plugin <file> { enable }` in `startup.conf`, verifies live VPP message CRCs, registers startup doctor check, and refuses undeclared plugin API usage. | **Extends** — `internal/plugins/vrrp/vpp/register_startup.go` registers `"vrrp"` (`vrrp_plugin.so`, exact used `binapi/vrrp` messages, `doctor-vpp-vrrp-plugin`). |
| VPP interface role registry | `internal/component/vpp/verify_refs.go` (`RegisterInterfaceRoleProvider`) | Rejects conflicting exclusive roles (`RoleMember`, `RoleMirrorDestination`) and unsafe deletes on VPP interfaces used by features (`RoleFeature`). | **Extends** — `internal/plugins/vrrp/vpp/interface_roles.go` registers `"vrrp-vpp"` declaring `RoleFeature` for each VRRP unit's interface (and `<iface>.<vlan-id>`). |
| VPP restart replay & process incarnation tracking | `internal/component/iface/restored.go` (`FollowDataplaneRestored`), `internal/component/vpp/incarnation/incarnation.go` (`Tracker`) | Replays VPP feature state after VPP restarts once interfaces are restored and drops stale indices across process incarnations. | **Extends** — `internal/plugins/vrrp/vpp/driver.go` uses `incarnation.Tracker` and `iface.FollowDataplaneRestored` to replay VRRP virtual routers after VPP restarts. |
| Typed VPP interface index resolution | `internal/component/iface/resolve.go` (`ResolveVPPIndex`) | Resolves logical or VLAN interface names to validated non-zero VPP `sw_if_index` under `ResolveForBackend("vpp", name)`. | **Extends** — `internal/plugins/vrrp/vpp` resolves parent and tracked interfaces via `iface.ResolveVPPIndex`. |
| Compound feature-gate manifest | `feature-gates.txt`, `internal/le/plugin/imports/` | Generates `internal/component/plugin/all/all_*.go` with compound build tags for nested gated packages (`ze_ldp && ze_ospf`, `ze_bgp && ze_bmp`). | **Extends** — adds `ze_vpp internal/plugins/vrrp/vpp` to `feature-gates.txt` and runs `./le repo update` so `internal/plugins/vrrp/vpp` compiles under `//go:build ze_vrrp && ze_vpp`. |
| VRRP network-instance interface-use & address-source registration | `internal/plugins/vrrp/register_interface_use.go` | Keeps VRRP confined to the default network instance and exposes VIPs as interface address sources. | **Extends (unchanged)** — already walks all 5 interface kinds generically and continues enforcing default-instance VRRP on VPP too. |
| Pinned GoVPP `binapi/vrrp` package | `go.fd.io/govpp v0.13.0` (`binapi/vrrp/{vrrp.ba.go,vrrp_rpc.ba.go}`) | Already exists in pinned `go.fd.io/govpp v0.13.0` (`// source: plugins/vrrp.api.json`, `VersionCrc = 0x674aea12`), just not yet vendored because nothing imports it. | **Extends** — importing `go.fd.io/govpp/binapi/vrrp` and running `go mod vendor` / `./le setup install` vendors it cleanly without bumping `go.mod` or patching `vendor/`. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | compile tags | "A compile tag is a boundary, and code MUST NOT reach across it." | agrees | `internal/plugins/vrrp/vpp` is gated under `ze_vpp` (nested under `ze_vrrp`, compound `//go:build ze_vrrp && ze_vpp`) and registers into `internal/plugins/vrrp`'s backend seam via `init()`; neither `internal/plugins/vrrp` nor always-on code imports `vpp` or `govpp`. |
| `ai/doors/system.md` | Shared machinery you use rather than rebuild | goroutine lifecycle | "A long-lived worker on a channel, never one per event" | agrees | `VrrpVrEvent` notifications run on one dedicated Go channel drained by one long-lived goroutine owned by the VPP driver and joined on `Stop()`. |
| `docs/architecture/vrrp/vrrp-first-hop-redundancy.md` | Layers | VRRP/iface boundary | Nothing in core and nothing in iface holds the string "vrrp". | agrees | VPP VRRP lives in `internal/plugins/vrrp/vpp`, keeping `internal/component/iface` and `internal/plugins/iface/vpp` completely VRRP-free. |
| `docs/architecture/vrrp/vrrp-first-hop-redundancy.md` | Decisions | IPv4 checksum mode | "A VRRPv3 IPv4 group computes the RFC 9568 message-only checksum by default. The `checksum rfc5798-compatible` leaf switches the group to the RFC 5798 pseudo-header form." | agrees | VPP's `vrrp_adv_csum` computes RFC 5798 pseudo-header checksums, so the VPP verifier refuses IPv4 `checksum rfc9568` (naming `checksum rfc5798-compatible` as the fix) and accepts `checksum rfc5798-compatible`. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of plan/records/ruling-exabgp-gate-depends-on-bgp.md | "`ze_exabgp` is a dependent gate of `ze_bgp`" | agrees | `internal/plugins/vrrp/vpp` nests under `internal/plugins/vrrp` (`ze_vrrp`) and is listed under `ze_vpp` in `feature-gates.txt`, yielding the compound `ze_vrrp && ze_vpp` gate automatically. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of plan/records/ruling-feature-gates-default-on-compile-out.md | "Every shipped optional feature is default-on and compile-out-able" | agrees | Keeps both `ze_vrrp` and `ze_vpp` compile-out-able in `feature-gates.txt` without making either unconditionally linked. |
| `docs/research/vpp-deployment-reference.md` | Facts | VPP v26.06 `vrrp_plugin.so` binary API | "VPP v26.06 ships `vrrp_plugin.so` implementing VRRPv3 (`src/plugins/vrrp/vrrp.api` v1.1.1, `VersionCrc = 0x674aea12`, already generated in pinned `go.fd.io/govpp v0.13.0` as `go.fd.io/govpp/binapi/vrrp`, `// source: plugins/vrrp.api.json`). It exposes `vrrp_vr_add_del`, `vrrp_vr_start_stop`, `vrrp_vr_update`, `vrrp_vr_del`, `vrrp_vr_track_if_add_del`, `vrrp_vr_dump` (`vrrp_vr_details` carrying `config`, `runtime.{state,master_adv_int,skew,master_down_int,mac,tracking}`, and `addrs`), `vrrp_vr_track_if_dump`, and `want_vrrp_vr_events` (`vrrp_vr_event`), with `vrrp_vr_flags` (`PREEMPT`, `ACCEPT`, `UNICAST`, `IPV6`), `interval` in centiseconds, and `vrrp_vr_state` (`INIT=0`, `BACKUP=1`, `MASTER=2`, `INTF_DOWN=3`). It has no VRRPv2 mode, no preemption hold-down timer (`preempt-delay-seconds`), and no per-VR advertisement counter RPC." | agrees | Drives importing `go.fd.io/govpp/binapi/vrrp`, registering `vrrp_plugin.so` via `vpp.RegisterStartupFeature`, refusing `version 2` and `preempt-delay-seconds > 0` at verify time, and reading live state/timers via `VrrpVrDump` and `WantVrrpVrEvents`. |
| `docs/research/vpp-deployment-reference.md` | Facts | VPP `vrrp_adv_csum` checksum | "In VPP's `vrrp_plugin.so` (`src/plugins/vrrp/vrrp_packet.c`, `vrrp_adv_csum`), VRRPv3 checksum computation includes the IPv4 or IPv6 pseudo-header (RFC 5798 Section 5.2.8) for both families rather than RFC 9568 Section 5.2.8's IPv4 message-only checksum; IPv4 VRRPv3 on VPP therefore matches `checksum rfc5798-compatible` only." | agrees | Drives refusing IPv4 `checksum rfc9568` under `interface backend vpp` and requiring `checksum rfc5798-compatible` for IPv4 VRRP on VPP. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of plan/post-release/features/spec-vpp-embedded-runtime.md (2026-11-28) | "VPP is post-release. The first release ships the Linux kernel data plane" | agrees | All VPP VRRP code stays behind `ze_vpp` (post-release); kernel VRRP and first-release artifacts are unaffected. |
| `docs/architecture/core-design.md` | Design decisions | decision of 1f82b2727d (2026-11-23) | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Kernel-only VRRP parents (`veth`, `bridge`) and kernel-only VRRP leaves (`version 2`, IPv4 `checksum rfc9568`, `preempt-delay-seconds > 0`) are refused identically at validate, commit, reload, and start-time doctor check. |
| `docs/architecture/core-design.md` | Design decisions | decision of 1f82b2727d (2026-11-23) | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | Dispatches VRRP backends strictly by the `"kernel"` / `"vpp"` backend name declared by `interface backend`. |
| `standards/rfc/short/rfc9568.md` | Compliance Checklist | RFC 9568 §5.2.4 owner priority | "[RFC9568-5.2.4-1] [MUST] The priority value for the VRRP Router that owns the IPvX address associated with the Virtual Router MUST be 255 (decimal). (§5.2.4)" | agrees | `TranslateGroup` forces `Priority = 255` and `VRRP_API_VR_ACCEPT` when `spec.IsOwner` is true, matching RFC 9568 §5.2.4 and §6.1. |
| `standards/rfc/short/rfc9568.md` | Compliance Checklist | RFC 9568 §5.2.8 IPv4 checksum | "[RFC9568-5.2.8-2] [MUST] For the IPv4 address family, the checksum calculation only includes the VRRP message starting with the Version field and ending after the last IPv4 address (refer to Section 5.2). (§5.2.8)" | agrees | Because VPP `vrrp_plugin.so` computes RFC 5798 pseudo-header checksums on IPv4, the VPP verifier refuses IPv4 `checksum rfc9568` instead of silently transmitting a different wire checksum, requiring explicit `checksum rfc5798-compatible`. |
| `standards/rfc/short/rfc9568.md` | Compliance Checklist | RFC 9568 §5.2.9 IPv6 link-local first | "[RFC9568-5.2.9-1] [MUST] For IPv6, the first address MUST be the IPv6 link-local address associated with the Virtual Router. (§5.2.9, §6.1, erratum 8300)" | agrees | Shared `validateGroups` continues enforcing link-local-first on IPv6 VIPs and `TranslateGroup` preserves the configured `VirtualAddresses` order into `VrrpVrAddDel.Addrs`. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-12 | "Static policy groups hold values without per-entry expiry. This applies when policy groups replace firewall table sets." | agrees | Does not touch firewall policy groups or nf_tables sets; kernel VRRP firewall tables remain untouched. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | Does not modify firewall dynamic policy groups or learned address sharing. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | Does not touch dynamic policy group expiry or firewall insertion rules. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "restrict each `dynamic` address group to at most one firewall table, keeping Ze's 1:1 kernel table model" | agrees | Does not touch firewall tables or dynamic address groups. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads via in-place chain and rule updates" | agrees | Does not touch firewall reload or dynamic set preservation. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "The token-position rule for operational commands stays unchanged." | agrees | Keeps `show vrrp` and `clear vrrp statistics all` command grammar unchanged across kernel and VPP. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`." | agrees | Does not touch BGP configuration paths. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Does not touch Docker interop suites or kernel capability declarations; VPP VRRP deployment test runs as a dedicated `ze_vpp && ze_vrrp` integration test. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | Does not touch ExaBGP historical interop tests. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4." | agrees | Does not touch BGP VPN interop helpers. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | Does not add or alter engine RPC operations or plugin bus profiles. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed network event losslessly" | agrees | Does not alter engine-to-plugin event delivery; VPP `VrrpVrEvent` bridge publishes `vrrp:state-change` through the same EventBus API as kernel VRRP. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails, and ze starts without it under `doctor-plugin-stopped`" | agrees | `vrrp` plugin remains fail-closed when VRRP groups are configured and inert when none are configured; VPP `vrrp_plugin.so` startup check follows the same fail-closed startup contract. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | Does not touch external plugin process spawning or `AllowsASSetOrigination`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | Adds no subcommands to `show vrrp` or `clear vrrp`; VPP VRRP answers through the existing `show vrrp` and `show vrrp | statistics` pipe views. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it." | agrees | Does not alter pipe operator semantics or protocol provider dispatch. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | Does not touch BGP graceful restart or storage reservations. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "In `\| text` and `\| table` output, a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | Keeps `show vrrp` structured record/list shapes identical across kernel and VPP without altering renderers. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | Does not touch BGP commands or `RegisterChildBoundary`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`" | agrees | VPP VRRP configuration is purely declarative under `interface <kind> <name> ... vrrp` and `commit`; no imperative mutation CLI command is added. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Does not modify `ze interface` shell commands or add CLI interface mutation commands. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree." | agrees | Reuses `show vrrp`'s existing nested `instanceView` and `statisticsView` data trees for VPP virtual routers. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "`\| status` and `\| summary` are standard pipe commands across subjects." | agrees | Preserves `show vrrp`'s existing pipe views and generic `| where` / `| select` / `| status` / `| summary` behavior. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally." | agrees | Does not alter CLI table rendering or structured format payloads. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | `show vrrp` continues returning row lists (`[]instanceView`, `[]statisticsView`) with explicit identity fields (`device`, `group`, `vrid`, `family`). |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | Does not touch BGP peer commands. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe lookup: every BGP route row, `\| best` included, is one row" | agrees | Does not touch BGP or RIB route rows. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "Every command that has `\| limit` keys declares one default selector" | agrees | Preserves `show vrrp`'s existing declared `| limit` keys and default selector unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "When the one word typed after a command names a view that command registers" | agrees | Does not alter `show vrrp` view registration or one-word view dispatch. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a command's declared grammar, and after the view-word or default-selector rewrite, is refused by the dispatcher" | agrees | Does not add free-text or custom positional parsing to VRRP commands. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "Every command declares, for each of its `\| limit` keys, the type of the key's value, and has its default key" | agrees | Keeps `show vrrp`'s existing typed `| limit` keys unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family as its type" | agrees | Does not touch BGP family limit keys. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | Adds no legacy command aliases or retired spellings. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | Registers no new views or child commands on `show vrrp`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is the word of a child command, below a command that selects that object by its default `\| limit` key, is reached only through the pipe, and Ze warns about it" | agrees | Does not alter child-command name warnings or `ValidateIfaceName`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | Does not touch `show bgp rib` or `show rib`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "`\| limit` is pre-processing: it narrows the command's own data, in the daemon or the plugin, before the command answers." | agrees | `show vrrp | limit ... | statistics` continues working identically on VPP via `vrrp.Driver.Snapshots` and `vrrp.Driver.Statistics`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | Does not touch `show bgp` or `show bgp peer`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | Does not touch `show bgp peer`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "`show bgp \| summary` answers the BGP summary as the summary command of the other NOSes does" | agrees | Does not touch `show bgp | summary`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "In `\| text` and `\| table`, the state cell of each peer of `show bgp \| summary` takes the Junos `State\|#Active/Received/Accepted/Damped` form" | agrees | Does not touch `show bgp | summary` rendering. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "A transition row of `show bgp peer \| history` names the configured peer in `name`, not `peer`" | agrees | Does not touch `show bgp peer | history`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected (`kebab-case`)" | agrees | Reuses `show vrrp`'s existing lowercase `kebab-case` JSON keys (`device`, `group`, `vrid`, `family`, `state`, `priority`, `effective-priority`, `virtual-mac`, `virtual-addresses`, `master-advert-interval-ms`, `skew-time-us`, `master-down-interval-us`) with no display-only label overrides. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, the default key is `name`. `show bgp peer Check` means `show bgp peer \| limit name Check`." | agrees | Does not touch `show bgp peer`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "we also want to be able to filter per the destination ip (ip)" | agrees | Does not touch `show bgp peer | limit ip`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, `\| limit asn 65001` selects peers in remote AS 65001." | agrees | Does not touch `show bgp peer | limit asn`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, `name` selects a configured name only. A remote address, list or address pattern belongs to `ip`." | agrees | Does not touch `show bgp peer` selectors. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements through its own action, `request commit announce <name> peer <selector> text <update text>`." | agrees | Does not touch BGP `request commit announce`. |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` — compile-tag boundaries, goroutine lifecycle, process boundaries
  → Constraint: `internal/plugins/vrrp/vpp` compiles only under `ze_vrrp && ze_vpp` and registers into `internal/plugins/vrrp` via `init()`; `VrrpVrEvent` runs on one long-lived goroutine with a dedicated channel.
- [ ] `docs/architecture/vrrp/vrrp-first-hop-redundancy.md` — VRRP layers, `GroupSpec`, IPv4 checksum modes, metric labels `{device,group,vrid,family}`, `show vrrp` shapes
  → Constraint: `internal/component/iface` and `internal/plugins/iface/vpp` MUST NOT hold any VRRP code; `show vrrp` and Prometheus metrics preserve identical JSON keys and label names across kernel and VPP.
- [ ] `docs/architecture/plugin/feature-gates.md` — compound feature gates in `feature-gates.txt` and `./le repo update`
  → Constraint: listing `ze_vpp internal/plugins/vrrp/vpp` in `feature-gates.txt` generates the compound `ze_vrrp && ze_vpp` import file automatically; `./le arch tier check` verifies no ungated import reaches across `ze_vpp`.
- [ ] `docs/research/vpp-deployment-reference.md` — VPP v26.06 `vrrp_plugin.so` binary API facts, `vrrp_adv_csum`, `RegisterStartupFeature`, `RegisterInterfaceRoleProvider`, `incarnation.Tracker`, `FollowDataplaneRestored`
  → Constraint: every used `binapi/vrrp` message MUST be declared in `vpp.RegisterStartupFeature` (enforced by `TestBackendPluginAPIsAreDeclared`); `vrrp_adv_csum` requires `checksum rfc5798-compatible` on IPv4 VPP VRRP.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc9568.md` and `standards/rfc/full/rfc9568.txt` (§5.2.3, §5.2.4, §5.2.7, §5.2.8, §5.2.9, §6.1, §6.4, §7.3, §8.1.3) — VRRPv3 virtual MAC, owner priority 255, accept-mode, centisecond interval, IPv6 link-local-first, checksum divergence from RFC 5798
  → Constraint: VPP `vrrp_plugin.so` follows RFC 5798 §5.2.8 IPv4 pseudo-header checksum, so IPv4 VPP groups require `checksum rfc5798-compatible`; owner groups force `priority 255` and `accept-mode true`; IPv6 groups enforce first VIP link-local.
- [ ] `standards/rfc/short/rfc3768.md` — VRRPv2 (IPv4 only)
  → Constraint: VPP `vrrp_plugin.so` has no VRRPv2 mode, so `version 2` under `interface backend vpp` is refused at verify time.

**Key insights:**
- Pinned `go.fd.io/govpp v0.13.0` already contains `go.fd.io/govpp/binapi/vrrp` (`APIVersion = "1.1.1"`, `VersionCrc = 0x674aea12`, `// source: plugins/vrrp.api.json`), eliminating any need for `go.mod` changes, vendor patches, or local binapi codegen.
- Removing `ze:backend "kernel"` from `container vrrp` in `ze-vrrp-conf.yang` (rather than adding `ze:backend "kernel vpp"`) relies on `walkBackendNode` narrowest-wins inheritance so `veth` and `bridge` stay kernel-only while `ethernet`, `bond`, and `dummy` allow VPP.
- `VrrpVrDetails` does not return `vrrp_index`, so managing virtual routers via `(SwIfIndex, VrID, IsIPv6)` (`VrrpVrAddDel`, `VrrpVrStartStop`, `VrrpVrTrackIfAddDel`, `VrrpVrDump`) is fully idempotent across reconciles and VPP restarts.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/vrrp/yang/ze-vrrp-conf.yang` — both `container vrrp` nodes (`vrrp-group-ipv4`, `vrrp-group-ipv6`) carry `ze:backend "kernel"`, refusing all VRRP configs under `interface backend vpp`.
- [ ] `internal/plugins/vrrp/groups.go` — `extractGroupSpecs` and `validateGroups` validate RFC 9568/3768 cross-leaf rules with no backend-specific dispatch.
- [ ] `internal/plugins/vrrp/register.go` — `runVRRPEngine` constructs only the kernel `engine` (`livePlatform`, `liveDeps`); `livePlatform.parentIfindex` calls `iface.ResolveForBackend("kernel", parent)` (`backend_guard_test.go`).
- [ ] `internal/plugins/vrrp/engine.go`, `cmd_show.go`, `telemetry.go`, `doctor.go` — own the `instanceView`, `statisticsView`, `show vrrp` / `clear vrrp statistics all` handlers, `ze_vrrp_state` / `ze_vrrp_transitions_total`, and `vrrp:state-change` EventBus publication.
- [ ] `internal/plugins/vrrp/yang/self_containment_test.go` — `TestVRRPConfSchemaGatesNetlinkBackend` counts `ze:backend "kernel"` occurrences (`>= 2`) in `ze-vrrp-conf.yang`.
- [ ] `test/vrrp/vrrp-config-invalid.ci` — `seq=11` (`vpp-backend`) validates an IPv4 VRRP group under `backend vpp` without `checksum rfc5798-compatible` and expects exit 1 containing `backend`.
- [ ] `internal/plugins/traffic/vpp/{register.go,interface_roles.go,restored_linux.go}` & `internal/plugins/iface/vpp/register_startup.go` — canonical `RegisterStartupFeature`, `RegisterInterfaceRoleProvider`, `incarnation.Tracker`, and `FollowDataplaneRestored` patterns.

**Behavior to preserve:**
- Kernel VRRP (`interface backend kernel`, default) — macvlan creation, raw proto-112 sockets, GARP/unsolicited NA, accept/backup/owner nftables filters, proxy ARP refusal, `TestParentIfindexRequiresKernelBackend`, and all existing `test/vrrp/*.ci` and keepalived interop tests remain unchanged.
- `internal/component/iface` and `internal/plugins/iface/vpp` remain completely VRRP-free.
- Kernel-only interface kinds (`veth`, `bridge`) carrying `vrrp` under `interface backend vpp` remain refused.
- Builds without `ze_vpp` compile cleanly with zero `vpp`/`govpp` imports and refuse `vrrp` under `interface backend vpp` cleanly at verify time.

**Behavior to change:**
- Remove `ze:backend "kernel"` from both `container vrrp` nodes in `internal/plugins/vrrp/yang/ze-vrrp-conf.yang` (updating `TestVRRPConfSchemaGatesNetlinkBackend` via blinded `ze-test-judge`) and regenerate `docs/guide/dataplane-features.md`.
- Add backend registration seam (`RegisterBackend`, verifier + driver factory) and backend switching in `internal/plugins/vrrp/{backend.go,groups.go,register.go,engine.go,cmd_show.go}`.
- Add `internal/plugins/vrrp/vpp/` (`//go:build ze_vrrp && ze_vpp`, listed in `feature-gates.txt`) implementing VPP VRRP verification, `vrrp_plugin.so` startup feature + doctor code, `RoleFeature` provider, pure `GroupSpec -> VPP VR` translator, scripted `vrrpOps` apply/undo/reconcile/restart driver, `VrrpVrEvent` state & metrics bridge, live `VrrpVrDump` show/statistics readback, unit tests, and live VPP v26.06 deployment test `TestVPPVRRPDeployment`.

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Config verify (`ze config validate`, commit, reload, `ze doctor`): `verifyVRRPConfigSections` / `parseAndVerify` extracts `backend` (`interface.backend`, default `"kernel"`) and `[]GroupSpec`, then invokes the registered backend verifier for non-`"kernel"` backends.
- Config configure/apply (`OnConfigure`, `OnConfigApply`): dispatches desired `[]GroupSpec` to either the kernel `engine` or the registered `"vpp"` `Driver`, tearing down the previous backend cleanly on backend switch.
- VPP restart replay: `iface.FollowDataplaneRestored` wakes the VPP driver after VPP interfaces are restored.
- Live operational reads & events: `show vrrp` / `clear vrrp statistics all` read from the active backend; `VrrpVrEvent` updates cached state, Prometheus metrics, and `vrrp:state-change` EventBus notifications.

### Transformation Path
1. `extractBackend(sections)` + `extractGroupSpecs(sections)` parse `interface.backend` and all VRRP `GroupSpec` entries.
2. Under `backend == "vpp"`: `vrrpvpp.Verify(specs)` enforces exact-or-reject rules (`version == 3`, IPv4 `checksum == rfc5798-compatible`, `preempt-delay-seconds == 0`), while `vrrpPluginRequired` adds `plugin vrrp_plugin.so { enable }` to generated `startup.conf` and `interfaceRoleUsages` registers `vpp.RoleFeature` for every hosting unit interface.
3. On apply (and on `FollowDataplaneRestored` after VPP reconnect): the VPP driver resolves each group's hosting interface (`<iface>` or `<iface>.<vlan-id>`) and each tracked interface via `iface.ResolveVPPIndex`, checks `incarnation.Tracker` (dropping stale state on a new VPP process), reconciles against live `VrrpVrDump` (removing unmanaged orphans left by a prior run, deleting removed groups with `VrrpVrStartStop{IsStart: 0}` then `VrrpVrAddDel{IsAdd: 0}`, updating changed groups, and creating new groups via `VrrpVrAddDel{IsAdd: 1}` -> `VrrpVrTrackIfAddDel{IsAdd: 1}` -> `VrrpVrStartStop{IsStart: 1}` with full unwind on partial failure).
4. One long-lived event goroutine subscribes to `WantVrrpVrEvents{EnableDisable: true}` on a dedicated Go channel, translates each `VrrpVrEvent` (`INIT`/`INTF_DOWN` -> `initialize`, `BACKUP` -> `backup`, `MASTER` -> `master`), updates `ze_vrrp_state` and `ze_vrrp_transitions_total`, and emits `vrrp:state-change`.
5. `show vrrp` (`Snapshots()`) queries live `VrrpVrDump` (or cached state if VPP is temporarily disconnected) and maps `Runtime.State`, `Runtime.Tracking.Priority` (or configured effective priority), `Runtime.MasterAdvInt * 10`, and `Runtime.Mac` into `instanceView`; `show vrrp | statistics` (`Statistics()`) maps `Runtime.Skew * 10000` and `Runtime.MasterDownInt * 10000` into `statisticsView`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `internal/plugins/vrrp` ↔ `internal/plugins/vrrp/vpp` | Package-local `RegisterBackend` seam (`VerifierFn` + `DriverFactory`), bridged by `init()` under `//go:build ze_vrrp && ze_vpp` | Yes (exact pattern of `traffic`/`trafficvpp` and `firewall`/`firewallvpp`) |
| `internal/plugins/vrrp/vpp` ↔ `internal/component/iface` | `iface.ResolveVPPIndex` and `iface.FollowDataplaneRestored` (zero `ifacevpp` imports) | Yes |
| `internal/plugins/vrrp/vpp` ↔ `internal/component/vpp` | `vpp.GetConnector`, `vpp.RegisterStartupFeature`, `vpp.RegisterInterfaceRoleProvider`, `incarnation.Tracker` | Yes |
| `internal/plugins/vrrp/vpp` ↔ VPP v26.06 | `go.fd.io/govpp/binapi/vrrp` (`vrrp_plugin.so` binary API v1.1.1, `VersionCrc = 0x674aea12`) | Yes (live CRC + wire proof in `TestVPPVRRPDeployment`) |

### Integration Points
- `feature-gates.txt` + `./le repo update` (`internal/component/plugin/all/all_ze_vpp_ze_vrrp.go` or compound tag file).
- `internal/plugins/vrrp/yang/ze-vrrp-conf.yang` (remove `ze:backend "kernel"` from both `container vrrp` nodes).
- `internal/plugins/vrrp/{backend.go,groups.go,register.go,engine.go,cmd_show.go,telemetry.go}` (backend registration seam, verify dispatch, active driver dispatch, exported/shared view & metric helpers for `vrrpvpp`).
- `internal/plugins/vrrp/vpp/` (registration, startup feature, role provider, verifier, translator, scripted `vrrpOps`, driver/reconciler, event monitor, show/stats readback, unit tests, deployment test).

### Changed-Wire Census

Search scope: searched `internal/plugins/vrrp/`, `internal/component/vpp/`, `vendor/go.fd.io/govpp/binapi/`, and `test/vrrp/` for `ze:backend`, `vrrp_vr_`, `show vrrp`, `EventStateChange`, and `vpp-backend`.

No existing Ze wire format, JSON command output schema, EventBus payload, or plugin RPC changes:
- VPP binary API `vrrp` v1.1.1 (`go.fd.io/govpp/binapi/vrrp`) is an existing upstream VPP plugin protocol with fixed CRCs (`0x674aea12`), vendored directly from pinned `go.fd.io/govpp v0.13.0`.
- `show vrrp` (`instanceView`, `statisticsView`) and `vrrp:state-change` (`StateChange`) keep identical JSON field names and Prometheus metric labels (`ze_vrrp_state`, `ze_vrrp_transitions_total`).
- Known producer/consumer control: `internal/plugins/vrrp/engine.go` + `cmd_show.go` (kernel producer & command handler) and `test/vrrp/vrrp-show.ci` / `test/vrrp/vrrp-config-invalid.ci` (consumers) — all read and accounted for.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | `vrrpvpp` uses `iface.ResolveVPPIndex`, `iface.FollowDataplaneRestored`, `vpp.GetConnector`, `vpp.RegisterStartupFeature`, and `vpp.RegisterInterfaceRoleProvider`; `iface/vpp` never imports `vrrp`. |
| No unintended coupling | Yes | Always-on and `!ze_vpp` builds never import `internal/plugins/vrrp/vpp` or `govpp`; `vrrp` calls `vrrpvpp` strictly through `RegisterBackend`. |
| No duplicated functionality | Yes | Reuses `GroupSpec`, `extractGroupSpecs`, `validateGroups`, `show vrrp`, `ze_vrrp_*` metrics, `vpp.RegisterStartupFeature`, `vpp.RegisterInterfaceRoleProvider`, `incarnation.Tracker`, and `iface.FollowDataplaneRestored`. |
| Zero-copy preserved where applicable | Yes | Control-plane binary API calls only; data-plane packet handling stays in VPP's C graph nodes (`vrrp_plugin.so`). |
| Registration over hardcoding, outbound | Yes | `internal/plugins/vrrp/vpp` self-registers via `init()` (`vrrp.RegisterBackend`, `vpp.RegisterStartupFeature`, `vpp.RegisterInterfaceRoleProvider`). |
| Registration over hardcoding, inbound | Yes | `feature-gates.txt` + `./le repo update` generates the compound `ze_vrrp && ze_vpp` composition import; zero hand-edited switches in `internal/component/iface` or `internal/component/vpp`. |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `ze-vpp-deployment:latest` (`vpp v26.06-release`) ships `vrrp_plugin.so` whose `vrrp.api` v1.1.1 message CRCs match `go.fd.io/govpp v0.13.0`'s `binapi/vrrp` (`vrrp_vr_add_del_c5cf15aa`, `vrrp_vr_start_stop_0662a3b7`, `vrrp_vr_track_if_add_del_d67df299`, `vrrp_vr_dump_f9e6675e`, `vrrp_vr_details_46edcebd`, `want_vrrp_vr_events_c5e2af94`, `vrrp_vr_event_c1fea6a5`). | Read `go.fd.io/govpp@v0.13.0/binapi/vrrp/vrrp.ba.go` (`APIVersion = "1.1.1"`, `VersionCrc = 0x674aea12`). | `CheckCompatiblity` fails on live VPP v26.06 and we would generate local `binapi/vrrp` bindings from VPP v26.06 `vrrp.api.json`. | `TestVPPVRRPDeployment` on `ze-vpp-deployment:latest` | confirmed |
| A-2 | VPP v26.06 `vrrp_plugin.so` emits IPv4 VRRPv3 advertisements with RFC 5798 pseudo-header checksum (`vrrp_adv_csum`), TTL 255, protocol 112, destination `224.0.0.18`, and source MAC `00:00:5e:00:01:<vrid>`, and drops priority by `priority-decrement` when a tracked VPP interface goes admin down. | Read FDio/vpp `src/plugins/vrrp/vrrp_packet.c` (`vrrp_adv_csum`, `vrrp_adv_l3_build`) and `vrrp.api`. | Wire verification or tracking assertion fails in `TestVPPVRRPDeployment`; adjust verifier/facts accordingly. | `TestVPPVRRPDeployment` on `ze-vpp-deployment:latest` | confirmed |
| A-3 | Deleting a running VPP VR requires `VrrpVrStartStop{IsStart: 0}` before `VrrpVrAddDel{IsAdd: 0}`, and `VrrpVrStartStop{IsStart: 0}` sends VPP's Priority-0 resignation advertisement. | Read FDio/vpp `vrrp_vr_start_stop` / `vrrp_vr_add_del` behavior. | `VrrpVrAddDel{IsAdd: 0}` fails with busy/active error if not stopped first; ordering stop-before-delete handles both cases cleanly. | `TestVPPVRRPDeployment` + `TestVPPVRRPDriverApplyUpdateDeleteUndo` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | GoVPP `Unsubscribe()` closes its event channel; sharing a channel or double-unsubscribing would panic on `Stop()` or VPP disconnect. | Panic in driver stop/reconnect unit tests. | Dedicated `eventCh` per subscription, guarded by `sync.Once` / lifecycle mutex, joined cleanly before returning from `Stop()`. |
| R-2 | Partial failure during create (e.g., `VrrpVrAddDel` succeeds, then `VrrpVrTrackIfAddDel` or `VrrpVrStartStop` fails) leaves an orphaned half-configured VR in VPP. | Orphan VR remaining in `fakeOps` state on injected error. | Unwind in reverse order (`StartStop{0}` if started, `AddDel{IsAdd: 0}`) before returning the error; proven by `TestVPPVRRPDriverApplyUpdateDeleteUndo`. |
| R-3 | VPP restarts cleanly while Ze keeps running, wiping all VPs/VRs in VPP while Ze's driver still holds old `sw_if_index` / VR keys. | Stale state or `INVALID_SW_IF_INDEX` after VPP reconnect. | Check `incarnation.Tracker` on reconnect and subscribe `iface.FollowDataplaneRestored` so VPP VRRP re-resolves `sw_if_index`es and replays all desired groups once interfaces are restored. |
| R-4 | Updating `TestVRRPConfSchemaGatesNetlinkBackend` (`internal/plugins/vrrp/yang/self_containment_test.go`) could weaken kernel-only parent gating. | `veth` or `bridge` with `vrrp` accepted under `interface backend vpp`. | Obtain blinded `ze-test-judge` approval before editing `self_containment_test.go`, assert `vrrp` carries no `ze:backend` override while `veth`/`bridge` retain `ze:backend "kernel"`, and prove refusal in `test/parse/vrrp-vpp-config.ci`. |
| R-5 | Existing `test/vrrp/vrrp-config-invalid.ci` `seq=11` (`vpp-backend`) expects `ze config validate` to fail with `backend` for an IPv4 VRRP group without `checksum rfc5798-compatible`. | `vrrp-config-invalid.ci` failure. | VPP verifier error for default IPv4 `checksum rfc9568` explicitly names `interface backend vpp` and `interface backend kernel`, preserving `seq=11` verbatim while adding dedicated positive/negative VPP parse `.ci` coverage. |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | On VPP (`ze_vpp` post-release only): VRRP configs could be wrongly accepted/refused or VPP VRs could fail to start/reconcile/clean up. Kernel VRRP (`interface backend kernel`) is untouched because `"kernel"` stays on the unchanged kernel engine. |
| How is it reverted? | Revert the spec's implementation commits, remove `ze_vpp internal/plugins/vrrp/vpp` from `feature-gates.txt`, and run `./le repo update` and `./le doc yang-contract update`. |
| Who else touches this path? | `internal/plugins/vrrp` (kernel VRRP), `internal/component/vpp` (startup features & role providers), `feature-gates.txt` (generated `all_*.go`). |

## Subsystems changed

- `internal/plugins/vrrp` — add backend registration seam (`backend.go`), extract `interface.backend` and dispatch non-kernel verify/apply/stop/show/stats calls to the registered backend (`groups.go`, `register.go`, `engine.go`, `cmd_show.go`, `telemetry.go`).
- `internal/plugins/vrrp/yang` — remove `ze:backend "kernel"` from both `container vrrp` nodes in `ze-vrrp-conf.yang` so `vrrp` inherits enclosing parent list gates (`ethernet`/`bond`/`dummy` allow VPP; `veth`/`bridge` stay `kernel`-only); update `self_containment_test.go` via blinded `ze-test-judge`.
- `internal/plugins/vrrp/vpp` — new `//go:build ze_vrrp && ze_vpp` package (listed in `feature-gates.txt`, vendoring `go.fd.io/govpp/binapi/vrrp` from pinned `v0.13.0`) implementing VPP exact-or-reject verifier, `vpp.RegisterStartupFeature` (`vrrp_plugin.so`, `doctor-vpp-vrrp-plugin`), `vpp.RegisterInterfaceRoleProvider` (`RoleFeature`), pure translator, scripted `vrrpOps` apply/update/delete/undo/restart driver, `VrrpVrEvent` metrics/event worker, live `VrrpVrDump` show/statistics readback, unit tests, and live VPP v26.06 deployment test `TestVPPVRRPDeployment`.

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze config validate` with `interface backend vpp` + IPv4 `checksum rfc5798-compatible` / IPv6 VRRPv3 (positive) and `version 2` / IPv4 `checksum rfc9568` / `preempt-delay-seconds 5` / `veth`/`bridge` (negative) | → | `ze-vrrp-conf.yang` parent-gate inheritance + `verifyVRRPConfigSections` -> `vrrpvpp.Verify` | `test/parse/vrrp-vpp-config.ci` |
| `vrrp` plugin `OnConfigure`/`OnConfigApply` + `show vrrp` / `show vrrp \| statistics` / `clear vrrp statistics all` under `interface backend vpp` | → | `vrrp.RegisterBackend("vpp", ...)` -> `vrrpvpp.Driver` -> `vrrpOps` (`VrrpVrAddDel`, `VrrpVrTrackIfAddDel`, `VrrpVrStartStop`, `VrrpVrDump`, `WantVrrpVrEvents`) | `TestVPPVRRPDriverApplyUpdateDeleteUndo` and `TestVPPVRRPEventsAndShowReadback` (`internal/plugins/vrrp/vpp/driver_test.go`) |
| `vpp.GenerateStartupConf` + `TestBackendPluginAPIsAreDeclared` + `vpp.VerifyInterfaceRoles` | → | `vrrpvpp` `register_startup.go` (`vrrp_plugin.so`) + `interface_roles.go` (`RoleFeature`) | `TestVPPVRRPStartupFeatureAndRoles` (`internal/plugins/vrrp/vpp/startup_roles_test.go`) and `TestBackendPluginAPIsAreDeclared` (`internal/le/build/vpp/declared_test.go`) |
| Live VPP v26.06 container (`ze-vpp-deployment:latest`) running `vrrp_plugin.so` | → | Real `goVPPvrrpOps` -> VPP `vrrp_plugin.so` (`IPv4 + IPv6 VR`, `VrrpVrEvent` -> `MASTER`, `VrrpVrTrackIfAddDel`, wire advert frame on veth peer) | `TestVPPVRRPDeployment` (`internal/plugins/vrrp/vpp/vrrp_deployment_integration_linux_test.go`) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `ze config validate` / commit with `interface backend vpp` and VRRPv3 groups on `ethernet`, `bond`, or `dummy` (untagged or VLAN unit): IPv4 with `checksum rfc5798-compatible` (with optional `preempt`, `accept-mode`, `advertise-interval-milliseconds` in `10..40950` step 10, `track interface`) or IPv6 (first VIP link-local) | Config validation accepts all valid VPP VRRPv3 groups; `vpp.GenerateStartupConf` includes `plugin vrrp_plugin.so { enable }`; `vpp` interface role registry records `RoleFeature` for each hosting unit interface (and `<iface>.<vlan-id>`) and refuses conflicting exclusive `RoleMember`/`RoleMirrorDestination` roles on that interface | Kernel-backend VRRP configs (`interface backend kernel`) continue to pass unchanged without emitting `vrrp_plugin.so` |
| AC-2 | `ze config validate` / commit with `interface backend vpp` and any non-exact VRRP configuration: `version 2`, IPv4 `checksum rfc9568` (explicit or defaulted), `preempt-delay-seconds > 0`, `vrrp` under kernel-only `veth` or `bridge`, or any VPP VRRP config in a `!ze_vpp` build | Config validation refuses every case with an actionable error naming the offending group, leaf/kind, cause, and concrete fix command (`set ... checksum rfc5798-compatible`, `set ... version 3`, `delete ... preempt-delay-seconds`, or `interface backend kernel`) | None — silent approximation or degraded startup is strictly forbidden (exact-or-reject) |
| AC-3 | `vrrpvpp.Driver.Apply` runs via scripted `vrrpOps` for create (IPv4 + IPv6, owner and non-owner, tracked interfaces), in-place update (priority/interval/VIPs/tracked interfaces), delete, partial-failure unwind (`TrackIf` or `StartStop` error), and backend switch (`kernel` ↔ `vpp`) | Create executes `VrrpVrAddDel{IsAdd: 1}` -> `VrrpVrTrackIfAddDel{IsAdd: 1}` (when tracked) -> `VrrpVrStartStop{IsStart: 1}` with exact flags/centiseconds/owner priority 255 & accept-mode; partial failure unwinds previously installed VPP state cleanly; delete sends `VrrpVrStartStop{IsStart: 0}` before `VrrpVrAddDel{IsAdd: 0}`; backend switch tears down the previous backend cleanly | Unchanged VRs during an unrelated apply are not unnecessarily stopped/recreated so active mastership is preserved |
| AC-4 | VPP emits `VrrpVrEvent` transitions (`INIT`/`INTF_DOWN`/`BACKUP`/`MASTER`), VPP restarts (`incarnation.Tracker` + `iface.FollowDataplaneRestored`), or an operator runs `show vrrp`, `show vrrp \| limit name <iface>`, `show vrrp \| status`, `show vrrp \| summary`, `show vrrp \| statistics`, or `clear vrrp statistics all` | `VrrpVrEvent` updates `ze_vrrp_state` (`0`/`1`/`2`), increments `ze_vrrp_transitions_total`, and publishes `vrrp:state-change` on the EventBus; `show vrrp` renders live `VrrpVrDump` state, `effective-priority`, `active-interval-milliseconds`, virtual addresses, and timer microseconds (`skew`, `master-down`) in the identical schema as kernel; after a VPP restart, `FollowDataplaneRestored` replays all configured VRs cleanly and drops stale pre-restart indices | Per-VR wire packet counters (`advertisements-sent`/`received`) remain `0` on VPP because VPP `vrrp.api` exposes no per-VR counter RPC; documented in `docs/guide/vrrp.md` |
| AC-5 | Live VPP v26.06 (`ze-vpp-deployment:latest`) runs `TestVPPVRRPDeployment` with `vrrp_plugin.so` loaded | Live VPP accepts all declared `go.fd.io/govpp/binapi/vrrp` message CRCs (`CheckCompatiblity`), creates & starts IPv4 (`checksum rfc5798-compatible`) and IPv6 VRRPv3 VRs, transitions to `VRRP_API_VR_STATE_MASTER` via live `VrrpVrEvent`, emits real wire VRRPv3 IPv4 advertisements (TTL 255, proto 112, dst `224.0.0.18`, src MAC `00:00:5e:00:01:<vrid>`, RFC 5798 checksum) observable on the Linux veth peer, reflects `VrrpVrTrackIfAddDel` priority decrement live when the tracked VPP interface goes admin down, and removes all VRs cleanly on `Stop()` | None — all live VPP v26.06 checks must pass on `Rex Claude` |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures IPv4 (`checksum rfc5798-compatible`) and IPv6 VRRPv3 groups with optional `track interface` under `interface backend vpp` | YANG parent-gate inheritance -> `verifyVRRPConfigSections` -> `vrrpvpp.Verify` -> `vpp.RegisterStartupFeature` (`vrrp_plugin.so`) -> `vrrpvpp.Driver.Apply` -> VPP `vrrp_plugin.so` (`VrrpVrAddDel` + `VrrpVrTrackIfAddDel` + `VrrpVrStartStop`) | `test/parse/vrrp-vpp-config.ci`, `TestVPPVRRPDriverApplyUpdateDeleteUndo`, `TestVPPVRRPDeployment` |
| 2 | Queries `show vrrp` / `show vrrp \| statistics` and observes Prometheus metrics / state-change events on a VPP router | `show vrrp` handler -> `vrrpvpp.Driver.Snapshots()`/`Statistics()` (`VrrpVrDump`) + `WantVrrpVrEvents` -> `ze_vrrp_state` / `ze_vrrp_transitions_total` / `vrrp:state-change` | `TestVPPVRRPEventsAndShowReadback`, `TestVPPVRRPDeployment` |
| 3 | Accidentally configures `version 2`, default IPv4 `checksum rfc9568`, `preempt-delay-seconds 10`, or `vrrp` on `veth`/`bridge` under `interface backend vpp` | Config verify refuses cleanly before apply with the exact leaf/group/cause/fix | `test/parse/vrrp-vpp-config.ci`, `test/vrrp/vrrp-config-invalid.ci`, `TestVPPVRRPVerify` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestVPPVRRPVerify` | `internal/plugins/vrrp/vpp/verify_test.go` | AC-1, AC-2: accepts IPv4 `rfc5798-compatible` & IPv6 VRRPv3, refuses `version 2`, IPv4 `rfc9568`, `preempt-delay-seconds > 0` with actionable group/leaf/fix errors | Passed |
| `TestVPPVRRPTranslate` | `internal/plugins/vrrp/vpp/translate_test.go` | AC-1, AC-3: translates IPv4/IPv6 `GroupSpec` to `VrrpVrAddDel` (flags, centiseconds, owner prio 255 + accept, VIP order, tracked interfaces) | Passed |
| `TestVPPVRRPDriverApplyUpdateDeleteUndo` | `internal/plugins/vrrp/vpp/driver_test.go` | AC-3: scripted `fakeOps` covering create, unchanged no-op, update, delete (stop before del), partial-failure unwind on `TrackIf`/`StartStop` error, orphan cleanup, and VPP restart replay (`incarnation.Tracker`) | Passed |
| `TestVPPVRRPEventsAndShowReadback` | `internal/plugins/vrrp/vpp/driver_test.go` | AC-4: `VrrpVrEvent` state transitions update `ze_vrrp_state`, `ze_vrrp_transitions_total`, `vrrp:state-change`; `Snapshots()`/`Statistics()` map `VrrpVrDump` runtime state, effective priority, intervals, and microsecond timers; `Stop()` unsubscribes and joins cleanly | Passed |
| `TestVPPVRRPStartupFeatureAndRoles` | `internal/plugins/vrrp/vpp/startup_roles_test.go` | AC-1: `vpp.GenerateStartupConf` loads `vrrp_plugin.so` only when active VRRP groups exist under `backend vpp`; `vpp.VerifyInterfaceRoles` reports `RoleFeature` and rejects conflicts with `RoleMember`/`RoleMirrorDestination` | Passed |
| `TestVRRPBackendRegistrationAndAbsentVPP` | `internal/plugins/vrrp/backend_test.go` | AC-2, AC-3: backend dispatch seam routes `"vpp"` to registered backend, fails closed naming `ze_vpp` when absent, and switches cleanly between `"kernel"` and `"vpp"` | Passed |
| `TestBackendPluginAPIsAreDeclared` | `internal/le/build/vpp/declared_test.go` | AC-1: verifies every used `go.fd.io/govpp/binapi/vrrp` message is declared by `vpp.RegisterStartupFeature` | Passed |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `vrid` | 1..255 | 1, 255 | 0 | 256 |
| `priority` | 1..254 (255 forced for owner) | 1, 254 | 0 | 255 (configured) |
| `advertise-interval-milliseconds` | 10..40950 (step 10 -> 1..4095 cs) | 10 (1 cs), 40950 (4095 cs) | 0, 5 | 40960, 1005 (non-multiple of 10) |
| `preempt-delay-seconds` (VPP) | 0 only | 0 | N/A (uint16) | 1 (refused on VPP) |
| `priority-decrement` | 1..254 | 1, 254 | 0 | 255 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `vrrp-vpp-config.ci` | `test/parse/vrrp-vpp-config.ci` | AC-1, AC-2: `ze config validate` accepts IPv4 (`checksum rfc5798-compatible`) and IPv6 VRRPv3 on VPP `ethernet`/`dummy`/VLAN with `track`, and refuses `version 2`, IPv4 `checksum rfc9568`, `preempt-delay-seconds 5`, and `veth`/`bridge` VRRP under `backend vpp` | Passed |
| `vrrp-vpp-bond-config.ci` | `test/parse/vrrp-vpp-bond-config.ci` | AC-1: Linux-only companion proving `ze config validate` accepts VPP `bond` (untagged IPv4 + VLAN IPv6) under `interface backend vpp` | Passed (`Rex Claude`) |
| `vrrp-config-invalid.ci` | `test/vrrp/vrrp-config-invalid.ci` | AC-2: existing `seq=11` (`vpp-backend`) continues to pass unchanged | Passed |

### Real-VPP Deployment Integration Test (Scope: protocol)
| Scenario | Directory | Peer / Image | What It Proves | Status |
|----------|-----------|--------------|----------------|--------|
| `TestVPPVRRPDeployment` | `internal/plugins/vrrp/vpp/vrrp_deployment_integration_linux_test.go` | `ze-vpp-deployment:latest` (`vpp v26.06-release`) + Linux veth peer | AC-5: live CRC compatibility, IPv4 + IPv6 VR creation/start, `VrrpVrEvent` -> `MASTER`, live `VrrpVrDump` readback (`Snapshots`/`Statistics`), live `VrrpVrTrackIfAddDel` priority drop on tracked interface admin-down, live wire VRRPv3 advertisement frame capture on Linux veth peer verifying RFC 5798 checksum/TTL 255/VMAC, and clean `Stop()` teardown | Passed (`Rex Claude`, 7.54s) |

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/plugins/vrrp/yang/ze-vrrp-conf.yang` (remove `ze:backend "kernel"` from both `container vrrp` nodes so parent list gates apply; no new leaves or RPCs) |
| YANG validation constraints | N-A | Existing YANG ranges and enums reused unchanged |
| YANG custom validators | Yes | `internal/plugins/vrrp/vpp/verify.go` registered via `vrrp.RegisterBackend("vpp", ...)` enforces VPP exact-or-reject rules (`version 3`, IPv4 `checksum rfc5798-compatible`, `preempt-delay-seconds 0`) |
| CLI commands/flags | N-A | Reuses `show vrrp` (`\| limit name`, `\| status`, `\| summary`, `\| statistics`) and `clear vrrp statistics all` unchanged |
| CLI grammar (keyword before value) | N-A | No new CLI verb or grammar |
| Editor autocomplete | N-A | Automatic from unchanged `vrrp` YANG containers |
| Functional test for new RPC/API | Yes | `test/parse/vrrp-vpp-config.ci` validates VPP VRRP acceptance and refusals through `ze config validate` |
| Pipe completeness | N-A | Reuses existing `show vrrp` pipes unchanged |
| Env var registration | N-A | No new env var |
| Doctor check for runtime dependencies | Yes | `doctor-vpp-vrrp-plugin` registered in `internal/plugins/vrrp/vpp/register_startup.go` via `diagnostic.Register` and `vpp.RegisterStartupFeature` (probes live VPP socket for `vrrp_plugin.so` binary APIs); existing `vrrp-config-sanity` (`doctor-vrrp-config-invalid`) automatically invokes `parseAndVerify` including VPP parity checks |
| Prometheus counters/metrics | Yes | Reuses `ze_vrrp_state{device,group,vrid,family}` and `ze_vrrp_transitions_total{device,group,vrid,family,to}` driven from `VrrpVrEvent` |
| BGP family surface | N-A | First-hop redundancy protocol, not a BGP family |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/vrrp.md` (remove `spec-vrrp-7-vpp.md` from `Scope gaps`, update `Doc review`, document post-release VPP backend support) |
| 2 | Config syntax changed? | Yes | `docs/guide/dataplane-features.md` (regenerated from live YANG after removing `ze:backend "kernel"` from `container vrrp`) |
| 3 | CLI command added/changed? | N-A | Reuses `show vrrp` / `clear vrrp statistics all` unchanged |
| 4 | API/RPC added/changed? | N-A | No daemon API/RPC added or changed |
| 5 | Plugin added/changed? | Yes | `internal/plugins/vrrp/README.md` (document new `vpp` compound-gated package) |
| 6 | Has a user guide page? | Yes | `docs/guide/vrrp.md` (add VPP data plane section: supported kinds, `checksum rfc5798-compatible`, refused leaves, `show vrrp` readback, `vrrp_plugin.so`) and `docs/guide/vpp.md` (brief cross-link to VPP VRRP) |
| 7 | Wire format changed? | N-A | Standard VRRPv3 RFC 5798/9568 wire format |
| 8 | Plugin SDK/protocol changed? | N-A | No `pkg/` or process-protocol change |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc9568.md` (update `Implementation reason` to note VPP `vrrp_plugin.so` backend for VRRPv3 with RFC 5798 IPv4 checksum requirement) |
| 10 | Test infrastructure changed? | N-A | Uses existing `ze-vpp-deployment:latest` deployment test harness |
| 11 | Affects daemon comparison? | N-A | Verified against `website/compare/nos/` during closure; no comparison table claims VRRP-on-VPP absence |
| 12 | Internal architecture changed? | Yes | `docs/architecture/vrrp/vrrp-first-hop-redundancy.md` (document `RegisterBackend` seam and `internal/plugins/vrrp/vpp` compound gate) and `docs/research/vpp-deployment-reference.md` (upgrade `vrrp_plugin.so` `## Facts` rows with live `TestVPPVRRPDeployment` proof) |
| 13 | Route metadata keys added/changed? | N-A | No route metadata keys touched |
| 14 | Prometheus counters added/changed? | N-A | Reuses existing `ze_vrrp_state` and `ze_vrrp_transitions_total` series |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `feature-gates.txt` + generated `internal/component/plugin/all/` (`./le repo update`) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/guide/vrrp.md`, `docs/architecture/vrrp/vrrp-first-hop-redundancy.md`, `features/vrrp.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/vrrp.md` (add VPP VRRP config example validated against live YANG) |

### Public Pages

| Page | Why touched | Phase |
|------|-------------|-------|
| `docs/guide/vrrp.md` | Currently states VRRP is kernel-only; adds VPP data plane section and parity matrix | Phase 4 |
| `docs/guide/vpp.md` | Cross-links native VPP VRRP support (`vrrp_plugin.so`) | Phase 4 |
| `docs/guide/dataplane-features.md` | Regenerated from live YANG after removing `ze:backend "kernel"` from `container vrrp` | Phase 1 |
| `docs/research/vpp-deployment-reference.md` | `## Facts` rows for `vrrp_plugin.so` upgraded with live `TestVPPVRRPDeployment` proof | Phase 4 |
| `docs/architecture/vrrp/vrrp-first-hop-redundancy.md` | Documents `RegisterBackend` seam and `internal/plugins/vrrp/vpp` (`ze_vrrp && ze_vpp`) | Phase 4 |
| `features/vrrp.md` | Clears `spec-vrrp-7-vpp.md` from `Scope gaps` and renews `Doc review` | Phase 4 |

## Design presentation

### What changes

1. **YANG & backend seam (`internal/plugins/vrrp/yang/ze-vrrp-conf.yang`, `internal/plugins/vrrp/`):**
   - Removes `ze:backend "kernel"` from both `container vrrp` nodes so `vrrp` inherits enclosing parent list gates (`ethernet`, `bond`, `dummy` allow VPP; `veth`, `bridge` remain kernel-only).
   - Adds `RegisterBackend(name, verifier, factory)` in `internal/plugins/vrrp/backend.go` so `verifyVRRPConfigSections`, `OnConfigure`, `OnConfigApply`, `show vrrp`, and `clear vrrp statistics all` dispatch cleanly to `"vpp"` while leaving `"kernel"` untouched.
2. **VPP VRRP backend (`internal/plugins/vrrp/vpp/`, `//go:build ze_vrrp && ze_vpp`):**
   - Listed under `ze_vpp` in `feature-gates.txt` (nested under `ze_vrrp`, so `./le repo update` emits the compound `ze_vrrp && ze_vpp` import) and vendors `go.fd.io/govpp/binapi/vrrp` directly from pinned `go.fd.io/govpp v0.13.0`.
   - Enforces exact-or-reject at verify time: refuses `version 2`, IPv4 `checksum rfc9568` (naming `checksum rfc5798-compatible`), and `preempt-delay-seconds > 0`; accepts IPv4 (`rfc5798-compatible`) and IPv6 VRRPv3 with `priority`, `preempt`, `accept-mode`, `advertise-interval-milliseconds`, and `track interface`.
   - Registers `vrrp_plugin.so` and all used `binapi/vrrp` messages via `vpp.RegisterStartupFeature` (with `doctor-vpp-vrrp-plugin`) and `vpp.RegisterInterfaceRoleProvider` (`RoleFeature`).
   - Reconciles VRs through a scripted `vrrpOps` seam (`VrrpVrAddDel`, `VrrpVrTrackIfAddDel`, `VrrpVrStartStop`, `VrrpVrDump`, `WantVrrpVrEvents`), handles VPP restarts via `incarnation.Tracker` + `iface.FollowDataplaneRestored`, drives `ze_vrrp_state`/`ze_vrrp_transitions_total`/`vrrp:state-change` from `VrrpVrEvent`, and serves `show vrrp` / `| statistics` from live `VrrpVrDump`.

### Before and after

- **Before:** Configuring any `vrrp` group under `interface backend vpp` was rejected unconditionally by `ze:backend "kernel"` on `container vrrp`, and no VPP VRRP backend existed.
- **After:** IPv4 (`checksum rfc5798-compatible`) and IPv6 VRRPv3 groups on VPP `ethernet`, `bond`, and `dummy` interfaces (and their VLAN units) validate cleanly, load `vrrp_plugin.so` automatically, program native VPP VRRPv3 virtual routers with optional interface tracking, report live state/timers through `show vrrp`, metrics, and `vrrp:state-change` events, survive VPP restarts, and still fail closed at verify time for `version 2`, IPv4 `checksum rfc9568`, `preempt-delay-seconds > 0`, and kernel-only `veth`/`bridge` parents.

### Alternatives set aside

1. **Placing VPP VRRP inside `internal/plugins/iface/vpp/`:** Rejected — violates `ai/doors/system.md` (`ze_vpp` vs `ze_vrrp` compile-tag boundary) and `docs/architecture/vrrp/vrrp-first-hop-redundancy.md` ("nothing in iface holds the string vrrp").
2. **Running userspace raw-socket VRRP over VPP LCP TAPs:** Rejected — LCP TAPs cannot carry dynamic per-VR virtual MACs (`00:00:5e:00:01:<vrid>`) in VPP's L2/L3 fast path and would bypass VPP's native `vrrp_plugin.so`.
3. **Adding `ze:backend "kernel vpp"` onto `container vrrp`:** Rejected — `walkBackendNode` narrowest-wins would override enclosing `ze:backend "kernel"` on `veth` and `bridge`; removing `ze:backend "kernel"` from `container vrrp` inherits each parent's gate cleanly.
4. **Silently accepting default IPv4 `checksum rfc9568` on VPP:** Rejected — violates exact-or-reject (`ai/rules/architecture.md`) because VPP's `vrrp_adv_csum` computes RFC 5798 IPv4 pseudo-header checksums and would cause split-brain against RFC 9568 peers.

### Documents departed from

none

### Choices for Thomas

none — every design choice is settled by VPP v26.06 `vrrp_plugin.so` source facts (`vrrp.api`, `vrrp_adv_csum`), RFC 9568 / RFC 5798 / RFC 3768, Ze's exact-or-reject rule, and existing VPP registration patterns (`RegisterStartupFeature`, `RegisterInterfaceRoleProvider`, `feature-gates.txt`).

## Implementation Steps

1. **Phase 1: Backend seam, YANG parent-gate inheritance, and `binapi/vrrp` vendoring (`internal/plugins/vrrp`, `feature-gates.txt`, `vendor/`)**
   - Add `internal/plugins/vrrp/backend.go` (`RegisterBackend`, `Driver`, `VerifierFn`, `BackendDeps`), extract `interface.backend` in `groups.go`, dispatch verify/apply/stop/show/stats in `register.go`/`engine.go`/`cmd_show.go`, and add `backend_test.go`.
   - Remove `ze:backend "kernel"` from both `container vrrp` nodes in `internal/plugins/vrrp/yang/ze-vrrp-conf.yang`, run blinded `ze-test-judge` on `internal/plugins/vrrp/yang/self_containment_test.go` before updating `TestVRRPConfSchemaGatesNetlinkBackend`, and regenerate `docs/guide/dataplane-features.md`.
   - Add `ze_vpp internal/plugins/vrrp/vpp` to `feature-gates.txt`, scaffold `internal/plugins/vrrp/vpp/register.go` importing `go.fd.io/govpp/binapi/vrrp`, run `go mod vendor` (verifying `go.mod` unchanged and vendor patches intact via `./le setup install` / `TestEveryVendorPatchIsApplied`), and run `./le repo update`.
2. **Phase 2: VPP verifier, translator, startup feature, and role provider (`internal/plugins/vrrp/vpp`)**
   - Implement `verify.go`, `translate.go`, `register_startup.go` (`vrrp_plugin.so`, `doctor-vpp-vrrp-plugin`), and `interface_roles.go` (`RoleFeature`).
   - Add `verify_test.go`, `translate_test.go`, `startup_roles_test.go`, and `test/parse/vrrp-vpp-config.ci` (drafted, load-proven 20/20, promoted).
   - Verify: `./le test unit pkg path ./internal/plugins/vrrp/...`, `./le test unit pkg path ./internal/le/build/vpp run TestBackendPluginAPIsAreDeclared`, `./le arch tier check`, `./le plugin boundary check`, and parse `.ci` tests.
3. **Phase 3: Scripted `vrrpOps` driver, event monitor, restart replay, and show/stats readback (`internal/plugins/vrrp/vpp`)**
   - Implement `ops.go` (real GoVPP `goVPPvrrpOps` + `vrrpOps` interface), `driver.go` (reconcile/apply/update/delete/unwind, `incarnation.Tracker`, `iface.FollowDataplaneRestored`, dedicated `VrrpVrEvent` goroutine driving `ze_vrrp_state`/`ze_vrrp_transitions_total`/`vrrp:state-change`, live `VrrpVrDump` `Snapshots()`/`Statistics()`).
   - Add `driver_test.go` (`TestVPPVRRPDriverApplyUpdateDeleteUndo`, `TestVPPVRRPEventsAndShowReadback`).
   - Verify: `./le test unit pkg path ./internal/plugins/vrrp/...` and `./le go lint run`.
4. **Phase 4: Live VPP v26.06 deployment proof, docs, RFC summary, and closure**
   - Add `internal/plugins/vrrp/vpp/vrrp_deployment_integration_linux_test.go` (`TestVPPVRRPDeployment`), commit, and prove live on `Rex Claude` against `ze-vpp-deployment:latest` (`vpp v26.06-release`).
   - Update `docs/guide/vrrp.md`, `docs/guide/vpp.md`, `docs/research/vpp-deployment-reference.md`, `docs/architecture/vrrp/vrrp-first-hop-redundancy.md`, `internal/plugins/vrrp/README.md`, `features/vrrp.md`, `standards/rfc/short/rfc9568.md`, and run `/ze-close`.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-5 has an implementation and passing test |
| Compile-tag boundary | `./le arch tier check` passes; `!ze_vpp` build compiles cleanly with zero `vpp`/`govpp` symbols and refuses VPP VRRP cleanly |
| VPP plugin declaration | `TestBackendPluginAPIsAreDeclared` passes with `vrrp_plugin.so` and every used `binapi/vrrp` message declared |
| Exact-or-reject | `version 2`, IPv4 `checksum rfc9568`, `preempt-delay-seconds > 0`, and `veth`/`bridge` all refused at verify with group/leaf/fix |
| Goroutine & channel lifecycle | Dedicated `VrrpVrEvent` channel, cleanly unsubscribed and joined on `Stop()` without double-close panic |
| Unwind on partial failure | Failed `TrackIf` or `StartStop` unwinds created VR cleanly with zero VPP leaks |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Backend seam, YANG parent-gate inheritance, vendored `binapi/vrrp`, compound `ze_vrrp && ze_vpp` gate | `./le arch tier check`, `./le plugin boundary check`, `./le test unit pkg path ./internal/plugins/vrrp/...`, `./le test unit pkg path ./internal/le/vendorpatch` |
| VPP verifier, translator, startup feature, role provider, and parse `.ci` | `./le test unit pkg path ./internal/plugins/vrrp/vpp`, `./le test unit pkg path ./internal/le/build/vpp run TestBackendPluginAPIsAreDeclared`, `./le test bgp parse --pattern vrrp-vpp-config` |
| Scripted `vrrpOps` driver, event monitor, restart replay, and show/stats readback | `./le test unit pkg path ./internal/plugins/vrrp/vpp` and `./le go lint run` |
| Live VPP v26.06 deployment proof (`TestVPPVRRPDeployment`) | Run on `Rex Claude` against `ze-vpp-deployment:latest` |
| Updated docs, feature declaration, and RFC summary | `./le doc check all` and `./le rfc check` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Input validation & bounds | All `VrrpVrAddDel` / `VrrpVrTrackIfAddDel` parameters come solely from validated `GroupSpec` (`vrid 1..255`, `priority 1..255`, `interval 1..4095 cs`, `addrs 1..16`, `track 0..16`). |
| Unbounded goroutines / channel stalls | `VrrpVrEvent` uses one bounded channel + one long-lived goroutine joined on `Stop()`; reconnect/restart never leaks old subscriptions. |
| Fail-closed on unsupported features | Non-exact leaves (`version 2`, IPv4 `checksum rfc9568`, `preempt-delay-seconds > 0`) and absent `ze_vpp` fail closed at verify time before touching VPP. |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation / tier check error | Fix in the phase that introduced it |
| Live VPP CRC mismatch | Inspect `vrrp.api.json` on `ze-vpp-deployment:latest` and generate local `binapi/vrrp` if v26.06 diverged from v25.10 |
| Lint failure | Fix inline; never suppress |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Compound-gated `internal/plugins/vrrp/vpp` (`ze_vrrp && ze_vpp`) registered into `internal/plugins/vrrp` via `RegisterBackend` | Put VRRP code in `internal/plugins/iface/vpp/` | Preserves `ze_vrrp`/`ze_vpp` compile-tag boundary (`ai/doors/system.md`) and keeps `iface` VRRP-free (`docs/architecture/vrrp/vrrp-first-hop-redundancy.md`). |
| Remove `ze:backend "kernel"` from `container vrrp` so it inherits enclosing parent list gates | Add `ze:backend "kernel vpp"` to `container vrrp` | Obeys `walkBackendNode` narrowest-wins so `veth`/`bridge` remain refused on VPP while `ethernet`/`bond`/`dummy` accept VPP. |
| Vendor `go.fd.io/govpp/binapi/vrrp` from pinned `v0.13.0` | Bump `go.mod` or hand-generate bindings | Already present in pinned `go.fd.io/govpp v0.13.0` (`// source: plugins/vrrp.api.json`), zero `go.mod` churn and zero vendor patches. |
| Refuse IPv4 `checksum rfc9568` under `interface backend vpp`, requiring `checksum rfc5798-compatible` | Silently ignore `checksum` on VPP | VPP's `vrrp_adv_csum` computes RFC 5798 IPv4 pseudo-header checksums; refusing `rfc9568` obeys exact-or-reject and prevents silent split-brain. |
| Key VPP VRs by `(SwIfIndex, VrID, IsIPv6)` via `VrrpVrAddDel` + `VrrpVrStartStop` + `VrrpVrTrackIfAddDel` | Track volatile `vrrp_index` via `VrrpVrUpdate` | `VrrpVrDetails` does not return `vrrp_index`, so keying by `(SwIfIndex, VrID, IsIPv6)` makes reconciliation and orphan cleanup deterministic across VPP restarts. |

## Known Limitations

- VPP `vrrp_plugin.so` implements VRRPv3 only (`version 2` refused on VPP), computes RFC 5798 IPv4 pseudo-header checksums (IPv4 requires `checksum rfc5798-compatible`), has no preemption hold-down timer (`preempt-delay-seconds > 0` refused on VPP), and exposes no per-VR advertisement packet counter RPC (`show vrrp | statistics` reports live timer intervals and zero packet counters).
- VPP VRRP runs in the default network instance only, matching kernel VRRP (`register_interface_use.go`).

## RFC Documentation (Scope: protocol)

- `// RFC 9568 Section 5.2.4` / `Section 6.1`: owner priority 255 and `accept-mode true` forced in `vrrpvpp.TranslateGroup`.
- `// RFC 9568 Section 5.2.7`: centisecond advertisement interval conversion (`AdvertIntervalMs / 10`) in `vrrpvpp.TranslateGroup`.
- `// RFC 5798 Section 5.2.8` / `RFC 9568 Section 5.2.8`: IPv4 `checksum rfc5798-compatible` requirement enforced in `vrrpvpp.Verify`.
- `// RFC 3768`: `version 2` refusal on VPP enforced in `vrrpvpp.Verify`.

## Checklist

### Pre-Spec Verification
- [ ] Metadata table present with valid Status, Scope, Priority, Subsystem, Updated
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Current Behavior, Existing Mechanisms, Data Flow, Changed-Wire Census, and Design documents complete
- [ ] AC-1..AC-5 carry positive behaviors and Permitted Survivors
- [ ] Integration and Documentation checklists answered Yes/N-A with evidence
- [ ] No code snippets; `[ ]` never `[x]`

### Goal Gates (MUST pass)
- [x] AC-1..AC-5 all demonstrated
- [x] Wiring Test table complete
- [x] Targeted unit tests, `TestBackendPluginAPIsAreDeclared`, `./le arch tier check`, `./le plugin boundary check`, parse `.ci`, and live `TestVPPVRRPDeployment` on `Rex Claude` pass

### Closure
- [x] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section via `/ze-close`
- [ ] Two-commit closure (`Commit A` + `Commit B` removing spec)

---

## Implementation Summary

### What Was Implemented
- **YANG parent-gate inheritance & schema doc regeneration (`e8e5dc317c`):** Removed `ze:backend "kernel"` from both `container vrrp` nodes (`vrrp-group-ipv4`, `vrrp-group-ipv6`) in `internal/plugins/vrrp/yang/ze-vrrp-conf.yang` so `walkBackendNode` inherits each enclosing interface parent's gate (`ethernet`, `bond`, `dummy` allow VPP; `veth`, `bridge` remain kernel-only); updated `TestVRRPConfSchemaGatesNetlinkBackend` in `internal/plugins/vrrp/yang/self_containment_test.go` after blinded `ze-test-judge` review; regenerated `docs/guide/dataplane-features.md`.
- **Pluggable VRRP backend seam (`e8e5dc317c`):** Added `internal/plugins/vrrp/backend.go` (`RegisterBackend`, `Driver`, `VerifierFn`, `DriverFactory`, `BackendDeps`, `validateForBackend`, `backendHost`, `BackendVPP`, `BackendKernel`), extended `internal/plugins/vrrp/{groups.go,register.go,engine.go,cmd_show.go,telemetry.go,doctor.go,instance.go,proxyarp.go,register_interface_use.go,vrrp.go}` to dispatch verify/apply/stop/show/stats/clear by `interface.backend` while leaving `"kernel"` untouched, and added unit tests in `internal/plugins/vrrp/backend_test.go`.
- **Compound feature gate & vendored GoVPP bindings (`e8e5dc317c`):** Added `ze_vpp internal/plugins/vrrp/vpp` to `feature-gates.txt`, regenerated `internal/component/plugin/all/all_ze_vpp_ze_vrrp.go`, and vendored `go.fd.io/govpp/binapi/vrrp` (`vrrp.ba.go`, `vrrp_rpc.ba.go`, `vendor/modules.txt`) directly from pinned `go.fd.io/govpp v0.13.0` (`VersionCrc = 0x674aea12`, zero `go.mod` edits or vendor patches).
- **VPP VRRP backend (`874f78d419`, `25bccd450e`, `df48c7e8d1`, `8619b2ef89`):** Implemented `internal/plugins/vrrp/vpp/{register.go,register_startup.go,interface_roles.go,verify.go,translate.go,ops.go,driver.go}` (`//go:build ze_vrrp && ze_vpp`): exact-or-reject verifier (`Verify`), pure `GroupSpec -> VrrpVrAddDel` / `TrackIf` translator (`TranslateGroup`), startup feature declaration (`vrrp_plugin.so`, all used `binapi/vrrp` RPCs, `doctor-vpp-vrrp-plugin`), interface role provider (`RoleFeature`), scripted `vrrpOps` reconciler with partial-failure unwind, `incarnation.Tracker` + `iface.FollowDataplaneRestored` restart replay, long-lived `VrrpVrEvent` worker driving metrics and `vrrp:state-change`, and live `VrrpVrDump` readback (`Snapshots`, `Statistics`), plus unit tests (`verify_test.go`, `translate_test.go`, `startup_roles_test.go`, `driver_test.go`), `TestBackendPluginAPIsAreDeclared` coverage (`internal/le/build/vpp/declared_test.go`), parse tests (`test/parse/vrrp-vpp-config.ci`, `test/parse/vrrp-vpp-bond-config.ci`), and live VPP v26.06 integration test (`TestVPPVRRPDeployment` in `internal/plugins/vrrp/vpp/vrrp_deployment_integration_linux_test.go`).
- **Phase 4 docs, RFC summary, deferral cleanup, and news fragment:** Updated `docs/guide/vrrp.md`, `docs/guide/vpp.md`, `docs/guide/dataplane-features.md`, `docs/research/vpp-deployment-reference.md`, `docs/architecture/vrrp/vrrp-first-hop-redundancy.md`, `internal/plugins/vrrp/README.md`, `features/vrrp.md`, `standards/rfc/short/rfc9568.md`, `website/use-cases/igp-edge/index.md`, `website/changes/fragments/vrrp-7-vpp.md`, and `plan/post-release/features/spec-vrrp-deferred-keepalived-interop-scenarios.md` (normalized `spec-vrrp-7-vpp` citation); repaired `InstanceView` anchor in `docs/guide/production-diagnostics.md`, `ViewState`/`UnitDeviceName` anchors in `docs/architecture/vrrp/vrrp-first-hop-redundancy.md`, and Section 14a description in `docs/architecture/core-design.md`.

### Bugs Found/Fixed
- **Live VPP `vrrp_intf_is_up` check on `TestVPPVRRPDeployment` (`df48c7e8d1`, `8619b2ef89`):** During real VPP v26.06 deployment testing on `Rex Claude`, VPP's `vrrp_vr_start_stop` refused to start a VR when the VPP interface lacked `SwInterfaceSetFlags{Flags: IF_STATUS_API_FLAG_ADMIN_UP}` (VPP's `vrrp_intf_is_up` requires both parent and tracked interfaces to be admin-up in VPP before start and when adding tracked interfaces), and the tracked-interface setup needed a distinct VPP interface (`host-track1`) brought admin-up before testing admin-down tracking decrement. Fixed in `TestVPPVRRPDeployment` (`df48c7e8d1`, `8619b2ef89`) and recorded as a newly observed VPP fact in `docs/research/vpp-deployment-reference.md`; unit test coverage also spans `TestVPPVRRPDriverApplyUpdateDeleteUndo` and `TestVPPVRRPEventsAndShowReadback`.

### Documentation Updates
- Updated source anchors and documentation across `docs/guide/vrrp.md` (anchors checked: `Verify`, `RegisterBackend`, `TranslateGroup`), `docs/guide/vpp.md`, `docs/guide/dataplane-features.md` (regenerated from live YANG), `docs/guide/production-diagnostics.md` (repaired `InstanceView` anchor moved from `instanceView` in `internal/plugins/vrrp/vrrp.go`), `docs/research/vpp-deployment-reference.md` (live VPP v26.06 `TestVPPVRRPDeployment` facts), `docs/architecture/vrrp/vrrp-first-hop-redundancy.md` (repaired `ViewState` / `UnitDeviceName` anchors + `RegisterBackend` seam), `docs/architecture/core-design.md` (Section 14a `Initial coverage` updated to reflect parent-gate inheritance), `internal/plugins/vrrp/README.md` (`vpp` subpackage documented), `features/vrrp.md` (`Scope gaps` cleared, `Doc review` renewed), `standards/rfc/short/rfc9568.md` (`Implementation reason` updated and resealed), and `website/use-cases/igp-edge/index.md` (`VPP` VRRP dataplane row updated).
- `./le doc check all`: owed for main thread after final doc edits (lightweight `./le doc check links` and `./le spec citation check` run after edits).
- Public pages (`### Public Pages` + `website/changes/fragments/vrrp-7-vpp.md`):
  - `docs/guide/vrrp.md`: updated in Phase 4 uncommitted diff (to land in Commit A).
  - `docs/guide/vpp.md`: updated in Phase 4 uncommitted diff (to land in Commit A).
  - `docs/guide/dataplane-features.md`: regenerated in Phase 1 (`e8e5dc317c`) and updated in Phase 4 uncommitted diff.
  - `docs/research/vpp-deployment-reference.md`: updated in Phase 4 uncommitted diff (to land in Commit A).
  - `docs/architecture/vrrp/vrrp-first-hop-redundancy.md`: updated in `874f78d419` and Phase 4 uncommitted diff (to land in Commit A).
  - `features/vrrp.md`: updated in Phase 4 uncommitted diff (to land in Commit A).
  - `website/use-cases/igp-edge/index.md`: listed in `website/changes/fragments/vrrp-7-vpp.md` `pages:` and updated in Phase 4 uncommitted diff (to land in Commit A).
  - `website/compare/nos/routing.md` and `website/compare/nos/architecture.md`: inspected directly (`checked:` in `website/changes/fragments/vrrp-7-vpp.md`); neither claims VRRP-on-VPP absence, so both stay unchanged.
- Wiki pages left behind until the next wiki sync: check `./le commit create` `wiki=` output in the main thread (`.../ze/wiki/.git` is outside sandbox write/stat permissions here; `./le doc pages list` earlier reported `Wiki pages: 0`).

### Deviations from Plan
- **Linux-only `bond` split into `test/parse/vrrp-vpp-bond-config.ci` (`874f78d419`):** Because `list bond` in YANG carries `ze:os "linux"`, VPP `bond` VRRP validation could not stay inside the cross-platform `test/parse/vrrp-vpp-config.ci` test that runs on macOS as well; it was split into Linux-guarded `test/parse/vrrp-vpp-bond-config.ci` and passed on `Rex Claude`.
- **Two pre-existing anchor/prose repairs added to Commit A:** Repaired `InstanceView` anchor in `docs/guide/production-diagnostics.md` (broken when Phase 1 exported `InstanceView` for `vrrpvpp`) and Section 14a `Initial coverage` wording in `docs/architecture/core-design.md` so no VRRP-owned doc or anchor claim drifts.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | Initial `TestVPPVRRPDeployment` created VPP host/tracked interfaces without setting them admin-up in VPP (`IF_STATUS_API_FLAG_ADMIN_UP`), and tested `track` admin-down on an unconfigured/down interface. | VPP's `vrrp_intf_is_up` requires hosting and tracked VPP interfaces to be admin-up before `VrrpVrStartStop` and `VrrpVrTrackIfAddDel` can run a VR and demonstrate priority decrement on admin-down. | First live run of `TestVPPVRRPDeployment` on `Rex Claude` (`df48c7e8d1`). | Updated `TestVPPVRRPDeployment` (`8619b2ef89`) to bring host and tracked VPP interfaces admin-up and toggle tracked interface down/up; documented in `docs/research/vpp-deployment-reference.md`. |
| approach | First Phase 4 draft of `website/changes/fragments/vrrp-7-vpp.md` listed pages edited by this spec under `checked:` in addition to `pages:`. | `newsCheckedPages` (`internal/le/commit/newsowed.go`) enforces that `checked:` names only unedited pages verified against the feature. | Inspected `internal/le/commit/newsowed.go` during Phase 4 review. | Removed edited pages from `checked:` in `website/changes/fragments/vrrp-7-vpp.md`, leaving only unchanged `website/compare/nos/routing.md` and `website/compare/nos/architecture.md`. |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Remove `ze:backend "kernel"` from both `container vrrp` nodes so parent gates apply (`ethernet`/`bond`/`dummy` allow VPP; `veth`/`bridge` stay kernel-only) + regenerate `dataplane-features.md` | Done (`internal/plugins/vrrp/yang/ze-vrrp-conf.yang`, `docs/guide/dataplane-features.md`) | `internal/plugins/vrrp/yang/ze-vrrp-conf.yang` | Proven by `self_containment_test.go`, `test/parse/vrrp-vpp-config.ci`, and `test/parse/vrrp-vpp-bond-config.ci` |
| Backend registration seam & dispatch (`RegisterBackend`, verify/apply/stop/show/stats/clear) keeping `"kernel"` unchanged | Done (`internal/plugins/vrrp/backend.go`) | `internal/plugins/vrrp/{backend.go,groups.go,register.go,engine.go,cmd_show.go,telemetry.go}` | Proven by `TestVRRPBackendRegistrationAndAbsentVPP` |
| Compound-gated `internal/plugins/vrrp/vpp` (`//go:build ze_vrrp && ze_vpp`) + `feature-gates.txt` + vendored `binapi/vrrp` v0.13.0 | Done (`internal/plugins/vrrp/vpp/register.go`) | `feature-gates.txt`, `internal/component/plugin/all/all_ze_vpp_ze_vrrp.go`, `vendor/go.fd.io/govpp/binapi/vrrp/` | Proven by `./le arch tier check`, `./le plugin boundary check`, and `./le test unit pkg path ./internal/le/vendorpatch` |
| Exact-or-reject VPP verifier (`version 2`, IPv4 `rfc9568`, `preempt-delay-seconds > 0` refused; IPv4 `rfc5798-compatible` & IPv6 accepted) | Done (`internal/plugins/vrrp/vpp/verify.go`) | `internal/plugins/vrrp/vpp/verify.go` (`Verify`) | Proven by `TestVPPVRRPVerify` and `test/parse/vrrp-vpp-config.ci` |
| `vpp.RegisterStartupFeature` (`vrrp_plugin.so`, declared APIs, `doctor-vpp-vrrp-plugin`) & `vpp.RegisterInterfaceRoleProvider` (`RoleFeature`) | Done (`internal/plugins/vrrp/vpp/register_startup.go`, `interface_roles.go`) | `internal/plugins/vrrp/vpp/{register_startup.go,interface_roles.go}` | Proven by `TestVPPVRRPStartupFeatureAndRoles` and `TestBackendPluginAPIsAreDeclared` |
| Scripted `vrrpOps` reconciler, unwind, `incarnation.Tracker` + `iface.FollowDataplaneRestored` restart replay, long-lived `VrrpVrEvent` monitor, live `VrrpVrDump` show/stats readback | Done (`internal/plugins/vrrp/vpp/driver.go`, `translate.go`, `ops.go`) | `internal/plugins/vrrp/vpp/{driver.go,translate.go,ops.go}` | Proven by `TestVPPVRRPTranslate`, `TestVPPVRRPDriverApplyUpdateDeleteUndo`, `TestVPPVRRPEventsAndShowReadback`, and `TestVPPVRRPDeployment` |
| Live VPP v26.06 proof (`ze-vpp-deployment:latest`) | Done (`internal/plugins/vrrp/vpp/vrrp_deployment_integration_linux_test.go`) | `internal/plugins/vrrp/vpp/vrrp_deployment_integration_linux_test.go` (`TestVPPVRRPDeployment`) | Passed on `Rex Claude` (`--- PASS: TestVPPVRRPDeployment (7.54s)` at commit `8619b2ef89`) |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestVPPVRRPVerify`, `TestVPPVRRPStartupFeatureAndRoles`, `TestBackendPluginAPIsAreDeclared`, `test/parse/vrrp-vpp-config.ci`, `test/parse/vrrp-vpp-bond-config.ci` | Valid IPv4 `rfc5798-compatible` and IPv6 VRRPv3 on `ethernet`/`bond`/`dummy`/VLAN accepted; `vrrp_plugin.so` and `RoleFeature` emitted |
| AC-2 | Done | `TestVPPVRRPVerify`, `TestVRRPBackendRegistrationAndAbsentVPP`, `test/parse/vrrp-vpp-config.ci`, `test/vrrp/vrrp-config-invalid.ci` | `version 2`, defaulted/explicit IPv4 `rfc9568`, `preempt-delay-seconds > 0`, `veth`/`bridge`, and absent `ze_vpp` fail closed with fix message |
| AC-3 | Done | `TestVPPVRRPTranslate`, `TestVPPVRRPDriverApplyUpdateDeleteUndo`, `TestVRRPBackendRegistrationAndAbsentVPP` | Covers create, no-op, update, stop-before-delete, partial-failure unwind, orphan cleanup, and `kernel` <-> `vpp` switch |
| AC-4 | Done | `TestVPPVRRPEventsAndShowReadback`, `TestVPPVRRPDriverApplyUpdateDeleteUndo`, `TestVPPVRRPDeployment` | `VrrpVrEvent` updates `ze_vrrp_state`/`ze_vrrp_transitions_total`/`vrrp:state-change`; `VrrpVrDump` drives `show vrrp` / `| statistics`; `FollowDataplaneRestored` + `incarnation.Tracker` replay across VPP restarts |
| AC-5 | Done | `TestVPPVRRPDeployment` (`Rex Claude`, `ze-vpp-deployment:latest`, `vpp v26.06-release`) | Live CRCs, IPv4 + IPv6 VRs, `MASTER` transition, `VrrpVrDump` readback, tracked interface priority decrement, wire IPv4 VRRPv3 frame on veth peer (RFC 5798 csum, TTL 255, VMAC), clean `Stop()` teardown |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestVPPVRRPVerify` | Done | `internal/plugins/vrrp/vpp/verify_test.go` | Verified in Phase 2 (`874f78d419`) |
| `TestVPPVRRPTranslate` | Done | `internal/plugins/vrrp/vpp/translate_test.go` | Verified in Phase 2 (`874f78d419`) |
| `TestVPPVRRPDriverApplyUpdateDeleteUndo` | Done | `internal/plugins/vrrp/vpp/driver_test.go` | Verified in Phase 2 (`874f78d419`) |
| `TestVPPVRRPEventsAndShowReadback` | Done | `internal/plugins/vrrp/vpp/driver_test.go` | Verified in Phase 2 (`874f78d419`) |
| `TestVPPVRRPStartupFeatureAndRoles` | Done | `internal/plugins/vrrp/vpp/startup_roles_test.go` | Verified in Phase 1/2 (`e8e5dc317c`/`874f78d419`) |
| `TestVRRPBackendRegistrationAndAbsentVPP` | Done | `internal/plugins/vrrp/backend_test.go` | Verified in Phase 1 (`e8e5dc317c`) |
| `TestBackendPluginAPIsAreDeclared` | Done | `internal/le/build/vpp/declared_test.go` | Verified in Phase 2 (`874f78d419`) |
| `test/parse/vrrp-vpp-config.ci` | Done | `test/parse/vrrp-vpp-config.ci` | Passed (Phase 2) |
| `test/parse/vrrp-vpp-bond-config.ci` | Done | `test/parse/vrrp-vpp-bond-config.ci` | Passed `PASS 616 vrrp-vpp-bond-config (231ms)` on `Rex Claude` (`8619b2ef89`) |
| `test/vrrp/vrrp-config-invalid.ci` (`seq=11`) | Done | `test/vrrp/vrrp-config-invalid.ci` | Preserved and passing |
| `TestVPPVRRPDeployment` | Done | `internal/plugins/vrrp/vpp/vrrp_deployment_integration_linux_test.go` | Passed `--- PASS: TestVPPVRRPDeployment (7.54s)` on `Rex Claude` (`8619b2ef89`) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/plugins/vrrp/yang/ze-vrrp-conf.yang` | Done | Parent-gate inheritance (`e8e5dc317c`) |
| `internal/plugins/vrrp/yang/self_containment_test.go` | Done | Updated via `ze-test-judge` (`e8e5dc317c`) |
| `internal/plugins/vrrp/{backend,backend_test,groups,register,engine,cmd_show,telemetry,doctor,instance,proxyarp,register_interface_use,vrrp,vrrp_stage4_test}.go` | Done | Pluggable backend seam & dispatch (`e8e5dc317c`) |
| `feature-gates.txt`, `internal/component/plugin/all/all_ze_vpp_ze_vrrp.go` | Done | Compound `ze_vrrp && ze_vpp` gate (`e8e5dc317c`) |
| `vendor/go.fd.io/govpp/binapi/vrrp/{vrrp.ba.go,vrrp_rpc.ba.go}`, `vendor/modules.txt` | Done | Vendored from pinned `v0.13.0` (`e8e5dc317c`) |
| `internal/plugins/vrrp/vpp/{register,register_startup,interface_roles,verify,translate,ops,driver,verify_test,translate_test,startup_roles_test,driver_test,vrrp_deployment_integration_linux_test}.go` | Done | Native VPP VRRP backend & tests (`e8e5dc317c`..`8619b2ef89`) |
| `internal/le/build/vpp/declared_test.go` | Done | Added `vrrp_plugin.so` declaration row (`e8e5dc317c`) |
| `test/parse/{vrrp-vpp-config.ci,vrrp-vpp-bond-config.ci}` | Done | Positive & negative VPP VRRP parse `.ci` tests (`874f78d419`) |
| `docs/architecture/vrrp/vrrp-first-hop-redundancy.md`, `docs/architecture/core-design.md`, `docs/guide/{vrrp,vpp,dataplane-features,production-diagnostics}.md`, `docs/research/vpp-deployment-reference.md`, `features/vrrp.md`, `internal/plugins/vrrp/README.md`, `standards/rfc/short/rfc9568.md`, `website/changes/fragments/vrrp-7-vpp.md`, `website/use-cases/igp-edge/index.md`, `plan/post-release/features/spec-vrrp-deferred-keepalived-interop-scenarios.md` | Done | Phase 4 documentation, RFC summary reseal, news fragment, and anchor repairs |

### Audit Summary
- **Total items:** 28 (7 task requirements + 5 ACs + 11 test suites + 5 file groups)
- **Done:** 28
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (Linux `bond` `.ci` split into `test/parse/vrrp-vpp-bond-config.ci`; `docs/guide/production-diagnostics.md` + `docs/architecture/core-design.md` pre-existing anchor/prose repairs included in Commit A)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| YANG parent-gate inheritance & exact-or-reject VPP verify | functional + unit | `TestVPPVRRPVerify` (`verify_test.go`), `test/parse/vrrp-vpp-config.ci`, and `PASS 616 vrrp-vpp-bond-config (231ms)` (`test/parse/vrrp-vpp-bond-config.ci` on `Rex Claude`, `8619b2ef89`) |
| Compile-tag boundary & startup/role/API declaration (`ze_vrrp && ze_vpp` without leaking into `!ze_vpp` or `iface`) | unit + arch check | `TestVRRPBackendRegistrationAndAbsentVPP` (`backend_test.go`), `TestVPPVRRPStartupFeatureAndRoles` (`startup_roles_test.go`), `TestBackendPluginAPIsAreDeclared` (`declared_test.go`), `./le arch tier check`, `./le plugin boundary check` |
| Idempotent VPP VR reconcile, partial-failure unwind, restart replay, events, and live `show vrrp` readback | unit (scripted `vrrpOps`) | `TestVPPVRRPDriverApplyUpdateDeleteUndo` and `TestVPPVRRPEventsAndShowReadback` (`internal/plugins/vrrp/vpp/driver_test.go`) |
| Live VPP v26.06 wire VRRPv3 dataplane & tracked interface priority drop | integration (live VPP container + wire capture) | `--- PASS: TestVPPVRRPDeployment (7.54s)` on `Rex Claude` against `ze-vpp-deployment:latest` (`vpp v26.06-release`, commit `8619b2ef89`), capturing real IPv4 RFC 5798 checksum advertisement frame on Linux veth peer and verifying `VrrpVrTrackIfAddDel` decrement + clean teardown |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | All agreed work in `spec-vrrp-7-vpp` is implemented, live-tested against VPP v26.06, and documented | `none` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/vrrp-7-vpp-866cf3d0-3c39-4a08-998f-9ce07908a2ab.md` |
| `./le spec review check` | `review_gate: OK (35 code files, clean, hashes match tmp/review/vrrp-7-vpp-866cf3d0-3c39-4a08-998f-9ce07908a2ab.md)` |
| Rounds | 1 |
| Reviewer lenses used | `/ze-review` (bugs, edge cases, security, missing tests), `/ze-review-spec` (every requirement/test/Design-document row/subsystem), `ze-go-style.md` 7-question pass, `./le repo check`, `./le test weakened check`, `./le go style check` |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | NOTE (repaired in Phase 4) | `viewState` and `unitDeviceName` source anchors drifted from exported `ViewState` / `UnitDeviceName`, and `instanceView` anchor drifted from Phase 1 export `InstanceView` | `docs/architecture/vrrp/vrrp-first-hop-redundancy.md`, `docs/guide/production-diagnostics.md` | Updated anchors to `ViewState`, `UnitDeviceName`, `InstanceView` in Phase 4 diff |
| doc-2 | NOTE (repaired in Phase 4) | Blank line split the Diagnostics table in `docs/guide/vrrp.md`, `core-design.md` Section 14a still described `vrrp` as carrying `ze:backend "kernel"`, and `vrrp-7-vpp.md` fragment listed edited pages under `checked:` | `docs/guide/vrrp.md`, `docs/architecture/core-design.md`, `website/changes/fragments/vrrp-7-vpp.md` | Removed blank line, updated Section 14a prose, and restricted `checked:` to unchanged `website/compare/nos/{routing,architecture}.md` |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/plugins/vrrp/backend.go` + `backend_test.go` + `internal/plugins/vrrp/vpp/*.go` + `all_ze_vpp_ze_vrrp.go` + `vendor/go.fd.io/govpp/binapi/vrrp/*.go` + `test/parse/vrrp-vpp-*.ci` + `website/changes/fragments/vrrp-7-vpp.md` | Yes | Verified via `ls -lh` on 2026-12-27 (`backend.go` 8.4K, `backend_test.go` 11K, `vpp/*.go` 12 files, `all_ze_vpp_ze_vrrp.go` 390B, `binapi/vrrp/*.go` 49K, `vrrp-vpp-config.ci` 7.2K, `vrrp-vpp-bond-config.ci` 1.7K, `vrrp-7-vpp.md` 1.6K) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | `RegisterStartupFeature` declares `vrrp_plugin.so`, `test/parse/vrrp-vpp-config.ci` & `vrrp-vpp-bond-config.ci` validate VPP VRRPv3, `TestBackendPluginAPIsAreDeclared` enforces API coverage | `rg -n` confirms `vrrp_plugin.so` in `internal/plugins/vrrp/vpp/register_startup.go` and `internal/le/build/vpp/declared_test.go`; `PASS 616 vrrp-vpp-bond-config (231ms)` observed on `Rex Claude` |
| AC-2 | Exact-or-reject refuses `version 2`, IPv4 `checksum rfc9568`, `preempt-delay-seconds > 0`, `veth`/`bridge`, and absent `ze_vpp` | `rg -n` confirms `vrrpvpp.Verify` error strings in `internal/plugins/vrrp/vpp/verify.go`, `RegisterBackend` in `backend.go`, and negative `seq=3..7` assertions read in `test/parse/vrrp-vpp-config.ci` |
| AC-3 | `RegisterBackend("vpp", Verify, newDriver)` wires apply/update/delete/unwind into `vrrp` engine | `rg -n` confirms `vrrp.RegisterBackend(vrrp.BackendVPP, Verify, newDriver)` in `internal/plugins/vrrp/vpp/register.go` and `TestVPPVRRPDriverApplyUpdateDeleteUndo` in `driver_test.go` |
| AC-4 | `WantVrrpVrEvents` and `VrrpVrDump` drive `ze_vrrp_*` metrics, `vrrp:state-change`, and `show vrrp`, with `FollowDataplaneRestored` + `incarnation.Tracker` replay | Direct read of `internal/plugins/vrrp/vpp/driver.go` (`Driver`) and `TestVPPVRRPEventsAndShowReadback` in `driver_test.go` |
| AC-5 | Live VPP v26.06 wire & tracking proof passes | `--- PASS: TestVPPVRRPDeployment (7.54s)` observed on `Rex Claude` (`ze-vpp-deployment:latest`, `vpp v26.06-release`, commit `8619b2ef89`); owed command in main thread for final local unit/lint suite |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze config validate -` (`interface backend vpp` valid ethernet/dummy/VLAN IPv4+IPv6 & refusals `veth`/`bridge`/`version 2`/default `checksum`/`preempt-delay-seconds`) | `test/parse/vrrp-vpp-config.ci` | Read directly (`seq=1`..`seq=7` validate full YANG parent-gate + `vrrpvpp.Verify` path) |
| `ze config validate -` (`interface backend vpp` Linux `bond` untagged IPv4 + VLAN IPv6) | `test/parse/vrrp-vpp-bond-config.ci` | Read directly (`seq=1`) and observed `PASS 616 vrrp-vpp-bond-config (231ms)` on `Rex Claude` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestVPPVRRPDeployment` passed GoVPP `CheckCompatiblity` against `vpp_plugin.so` in `ze-vpp-deployment:latest` (`vpp v26.06-release`) using vendored `go.fd.io/govpp v0.13.0` `binapi/vrrp` (`VersionCrc = 0x674aea12`) |
| A-2 | confirmed | `TestVPPVRRPDeployment` captured real VRRPv3 IPv4 wire frames (TTL 255, proto 112, `224.0.0.18`, VMAC `00:00:5e:00:01:<vrid>`, RFC 5798 pseudo-header checksum) on Linux veth peer and observed priority drop on tracked interface admin-down |
| A-3 | confirmed | `TestVPPVRRPDriverApplyUpdateDeleteUndo` and `TestVPPVRRPDeployment` verified `VrrpVrStartStop{IsStart: 0}` before `VrrpVrAddDel{IsAdd: 0}` tears down VPP VRs with zero errors or orphan VRs |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/guide/vrrp.md`, `docs/guide/vpp.md`, `docs/guide/dataplane-features.md`, `docs/guide/production-diagnostics.md`, `docs/research/vpp-deployment-reference.md`, `docs/architecture/vrrp/vrrp-first-hop-redundancy.md`, `docs/architecture/core-design.md`, `internal/plugins/vrrp/README.md`, `features/vrrp.md`, `standards/rfc/short/rfc9568.md`, `website/use-cases/igp-edge/index.md` | Directly read and aligned against `Verify`, `RegisterBackend`, `TranslateGroup`, `Driver`, `ViewState`, `UnitDeviceName`, `InstanceView`, and live `TestVPPVRRPDeployment` results; `./le doc check all` & `./le rfc check` listed under Owed commands for final run | Yes (light checks `./le doc check links` + `./le spec citation check` run; full `./le doc check all` + `./le rfc check` owed in main thread) |
| `website/compare/nos/routing.md` & `website/compare/nos/architecture.md` | Read directly and confirmed neither claims VRRP-on-VPP absence; listed only under `checked:` in `website/changes/fragments/vrrp-7-vpp.md` | Yes |
