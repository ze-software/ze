# Spec: vpp-mac-change-capability

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | VPP MAC capability/preflight enhancement follows existing fail-closed apply behavior, not silent success. |
| RFC gaps | - |
| Depends | - |
| Phase | 3/3 |
| Handoff | - |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-27 |
| Checked at | `32099d4b6c` |
| Verdict | REWORK |
| Compile-tag boundary | `ai/doors/system.md` places `internal/component/vpp` and `internal/plugins/iface/vpp` under the `ze_vpp` build tag; always-on `internal/component/iface/register.go` cannot import `internal/component/vpp` |
| Process boundary | `internal/component/vpp` does not declare `RunsInProcessOnly`, so reading `DPDKBinder.savedDrivers` process memory from another plugin breaks process isolation |
| Wrong key in `dpdk.go` | `DPDKBinder.bindPCI` was renamed to `bindPCIWithOps`, and `savedDrivers` is keyed by PCI address rather than VPP interface name, skips already-`vfio-pci` and external-VPP NICs, and covers no non-DPDK VPP interfaces |
| Offline vs live verify | `parseAndVerifyIfaceSections` runs during offline `ze config validate` with no VPP daemon running, so a `test/parse/*.ci` test cannot inspect live VPP interface capabilities without breaking `test/parse/iface-vpp-accepts-ethernet.ci` |
| Template drift | The 2026-08-18 skeleton lacked `## Existing Mechanisms`, `## Subsystems changed`, `## Design documents`, `## Design presentation`, `### Changed-Wire Census`, `### Public Pages`, `Permitted Survivors and Why`, and named the retired `./le verify worktree` gate |

The goal still holds on today's `main`: `vppBackendImpl.SetMACAddress` (`internal/plugins/iface/vpp/query.go`) still discards the `SwInterfaceDetails` it already fetched from `resolveVerifiedLocked` and still reports non-zero replies as bare `retval=%d` numbers, and live commit verification (`ifaceConfig.readHeldFrom` in `internal/component/iface/adopted.go`) still performs no VPP MAC-change capability check before apply. The original skeleton's proposed mechanism—reading `DPDKBinder.savedDrivers` from `parseAndVerifyIfaceSections`—violates the `ze_vpp` compile-tag boundary and process boundary and keys on the wrong object. This rework keeps the goal intact by (1) translating VPP `SwInterfaceSetMacAddress` refusals in `vppBackendImpl.SetMACAddress` into structured `*opererr.Error` refusals naming interface, VPP device class, MAC address, named VPP API error, cause, and fix command, and (2) adding a narrow optional `MACChangeVerifier` capability interface on `iface.Backend` checked during live commit verify in `readHeldFrom` (automatically routed through `commitView` on VPP) that inspects live `SwInterfaceDetails` to refuse structurally non-MAC-changeable VPP interfaces before apply touches any interface, without introducing any dependency from `internal/component/iface` to `internal/component/vpp` or fabricating an unverified PCI-driver table.

## Task

A MAC address that VPP cannot apply is discovered late during apply, and when VPP refuses `SwInterfaceSetMacAddress`, the operator receives a bare numeric `retval` instead of an actionable error naming the interface, VPP device class, requested MAC address, cause, and fix.

The configuration reaches the dataplane cleanly on supported interfaces, and that stays unchanged: the `mac` container in `internal/component/iface/yang/ze-iface-conf.yang` carries no backend restriction, `test/parse/iface-vpp-accepts-ethernet.ci` pins offline acceptance under `backend vpp`, and `applyConfigPass` (`internal/component/iface/config_apply.go`) calls `b.SetMACAddress(device, e.MACAddress)` only when the live MAC differs from the configured MAC.

Two concrete gaps remain on the VPP backend:

1. **Apply-time refusals are opaque numbers.** `vppBackendImpl.SetMACAddress` (`internal/plugins/iface/vpp/query.go`) already resolves `(idx, details, err)` via `resolveVerifiedLocked(ifaceName)` and discards `details`. When VPP refuses `SwInterfaceSetMacAddress` (for example `VNET_API_ERROR_UNIMPLEMENTED = -9` when an interface lacks `hw_address` or its driver refuses the change, or `VNET_API_ERROR_INVALID_SW_IF_INDEX = -2`), `SetMACAddress` does not unwrap `api.VPPApiError` from `ReceiveReply` and turns non-zero `reply.Retval` into bare `ifacevpp: SwInterfaceSetMacAddress retval=%d`. Neither the interface name, the VPP device class, the requested MAC address, the named error cause, nor a fix command reaches the operator.
2. **Live commit verify never checks VPP MAC-change capability.** `ifaceConfig.readHeldFrom` (`internal/component/iface/adopted.go`), called from `OnConfigVerifyWithContext` (`internal/component/iface/register.go`) on every live commit before any apply step runs, already queries `b.ListInterfaces()` inside a `commitView` and resolves logical names to live devices. It never asks the active backend whether a configured MAC change is supported by the live interface. VPP interfaces that carry no hardware L2 address (`hw_address` absent in VPP, reported as an all-zero `L2Address` in `SwInterfaceDetails`, such as `local0`, IPIP tunnels, WireGuard tunnels, and L3 GRE tunnels) therefore pass verify and only fail mid-apply with `VNET_API_ERROR_UNIMPLEMENTED`, forcing journal rollback across every earlier interface step in the same commit.

Goal: (1) refuse MAC address changes at live commit verify time when VPP's live `SwInterfaceDetails` shows the target interface has no L2 hardware address (`L2Address` all-zero), naming the interface, VPP device class, requested MAC address, cause, and exact `delete ... mac address` fix command before apply touches any interface; and (2) format every apply-time `SetMACAddress` refusal from VPP (including driver `UNIMPLEMENTED` refusals that can only be observed on apply) as a structured `*opererr.Error` naming the interface, VPP device class, requested MAC address, named VPP API error cause, and runnable fix command, never a bare `retval` integer.

## Required Reading

<!-- NEVER tick [ ] to [x] -- these checkboxes are template markers, not progress.
     Capture what you learned as -> Decision: / -> Constraint: annotations, which
     survive compaction; track reading progress in the session state file. -->

### Architecture Docs
- [ ] `ai/doors/system.md` - platform-wide build-tag, process, and plugin boundaries
  → Constraint: `internal/component/vpp` and `internal/plugins/iface/vpp` are `ze_vpp`-gated; always-on `internal/component/iface` MUST NOT import `internal/component/vpp` or `internal/plugins/iface/vpp`
  → Constraint: cross-subsystem interaction uses an optional capability interface in `internal/component/iface` implemented by the VPP backend, never shared process memory across plugins
- [ ] `internal/component/iface/README.md` - interface component ownership, backend abstraction, and commit verification flow
  → Constraint: backend-specific capabilities extend `iface.Backend` via optional interfaces (like `CommitViewBackend`, `InstanceBackend`, `LCPPairReader`) rather than adding VPP-specific methods to every backend
- [ ] `internal/plugins/iface/vpp/README.md` - VPP interface plugin ownership and `commitView` wrapping
  → Constraint: `commitView` embeds `*vppBackendImpl`, so any optional interface method implemented on `*vppBackendImpl` is automatically exposed on `commitView` and routes its VPP API reads through `commitChannel`
- [ ] `docs/features/interfaces.md` - declarative MAC configuration, backend contract, and VPP backend behavior
  → Decision: interface MAC changes remain strictly declarative through configuration editing and `commit`; no `request interface` mutation command is added
- [ ] `docs/architecture/iface/management.md` - split between offline parse verify, live commit verify (`readHeld`), and apply/rollback
  → Constraint: offline `ze config validate` runs `parseAndVerifyIfaceSections` with no live backend; live dataplane capability checks belong in `readHeldFrom` so offline validation and `test/parse/iface-vpp-accepts-ethernet.ci` stay unaffected
- [ ] `docs/research/vpp-deployment-reference.md` - VPP v26.06 `sw_interface_set_mac_address` semantics and `Facts` table
  → Constraint: in VPP v26.06, `vl_api_sw_interface_set_mac_address_t_handler` returns `VNET_API_ERROR_INVALID_SW_IF_INDEX` for unknown indices and maps any `vnet_hw_interface_change_mac_address` failure (such as an interface without `hw_address` or a driver refusing the change) to `VNET_API_ERROR_UNIMPLEMENTED` (`-9`)
- [ ] `ai/rules/user-facing-errors.md` - operator error structure (`internal/core/opererr`)
  → Constraint: every operator refusal uses `opererr.New` / `opererr.Wrap` with problem, why it matters, and exact runnable fix command on the last line; bare numeric retvals are forbidden as the sole error message

### RFC Summaries (Scope: protocol)
- [ ] Not applicable (Scope: plugin). No protocol wire format changes.

**Key insights:**
- `ifaceConfig.readHeldFrom` (`internal/component/iface/adopted.go`) is the single live commit-verify hook that runs inside `openCommitStep(b)` before apply touches any interface; it already skips cleanly on `running == nil`, backend switches, `b == nil`, and `ErrBackendNotReady`.
- `vppBackendImpl.SetMACAddress` (`internal/plugins/iface/vpp/query.go`) already receives `(idx, details, err)` from `resolveVerifiedLocked(ifaceName)` and currently discards `details`; keeping `details` gives the VPP device class (`InterfaceDevType`) with zero extra VPP RPCs.
- `docs/research/vpp-deployment-reference.md` `## Facts` establishes that VPP v26.06 `sw_interface_set_mac_address` returns `VNET_API_ERROR_INVALID_SW_IF_INDEX` for an unknown index and maps any `vnet_hw_interface_change_mac_address` error (such as an interface without `hw_address` or a driver refusing the change) to `VNET_API_ERROR_UNIMPLEMENTED`, while loopbacks accept MAC changes verbatim.
- Commit verify (`readHeld`) is strictly read-only by architecture (`docs/architecture/iface/management.md`), so verify never issues a mutating `SwInterfaceSetMacAddress` write against a live interface, and hardcoding an unverified PCI-driver refusal table violates `ai/rules/evidence.md`. Verify-time checks therefore inspect read-only `SwInterfaceDetails` for the verified no-`hw_address` condition (all-zero `L2Address`), while apply-time `SetMACAddress` surfaces every driver or runtime `VPPApiError` refusal cleanly via `*opererr.Error`.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/iface/vpp/query.go` - `SetMACAddress` validates MAC syntax, calls `resolveVerifiedLocked(ifaceName)` (discarding `details`), sends `SwInterfaceSetMacAddress`, fails to unwrap `api.VPPApiError` from `ReceiveReply`, and returns bare `fmt.Errorf("ifacevpp: SwInterfaceSetMacAddress retval=%d", reply.Retval)`
- [ ] `internal/plugins/iface/vpp/mtu.go` - `setLinkMTU` demonstrates the established `ifacevpp` pattern: unwraps `errors.AsType[api.VPPApiError](err)` on `ReceiveReply` and converts non-zero `reply.Retval` via `api.VPPApiError(reply.Retval)`
- [ ] `internal/plugins/iface/vpp/apply_view.go` - `commitView` embeds `*vppBackendImpl` with a `commitChannel` so timeouts and disconnects during commit verify or apply are captured by `MissingAnswer`
- [ ] `internal/component/iface/backend.go` - defines `Backend` and optional capability interfaces (`CommitViewBackend`, `bondDrainBackend`, `InstanceBackend`, etc.)
- [ ] `internal/component/iface/adopted.go` - `readHeld` opens `openCommitStep(b)` and calls `readHeldFrom(running, step.backend)` to inspect live interfaces, check names and takeovers, and fail commit verify before any apply operation runs
- [ ] `internal/component/iface/register.go` - `OnConfigVerifyWithContext` runs `parseAndVerifyIfaceSections` followed by `cfg.readHeld(running)`
- [ ] `internal/component/iface/config_apply.go` - `applyConfigPass` iterates active interface entries, skips bond members and devices whose current MAC already matches `e.MACAddress`, records original MAC, and calls `b.SetMACAddress(device, e.MACAddress)` inside `applyBackendStep` with rollback to `oldMAC`
- [ ] `internal/component/vpp/dpdk.go` - `DPDKBinder.bindPCIWithOps` records PCI-keyed pre-bind drivers for `UnbindAll`; unavailable for external VPP, pre-bound `vfio-pci`, and non-DPDK interfaces

**Behavior to preserve:**
- `SetMACAddress` succeeds unchanged on VPP interfaces whose driver/class supports MAC changes (such as VPP loopbacks and any L2 interface with a non-zero `L2Address` accepted by VPP).
- `applyConfigPass` continues to skip `SetMACAddress` when the device already holds the configured MAC, continues to skip bond members, and continues to roll back earlier journal steps when an apply-time `SetMACAddress` call fails.
- Offline `ze config validate` and `test/parse/iface-vpp-accepts-ethernet.ci` continue to accept `interface ethernet <name> mac address <value>` under `backend vpp` without requiring a running VPP daemon.
- The kernel backend (`internal/plugins/iface/netlink`) and non-Linux stub backend are completely unchanged and perform no new verify-time refusal.
- `Backend.SetMACAddress(ifaceName, mac string) error` keeps its exact method signature.

**Behavior to change:**
- `iface.Backend` gains an optional `MACChangeVerifier` interface (`VerifyMACChange(ifaceName, mac, configPath string) error`) invoked by `ifaceConfig.readHeldFrom` during live commit verify across every registered interface kind (`registeredKinds`) for active entries whose target MAC differs from the live device's MAC.
- `*vppBackendImpl` implements `MACChangeVerifier`, inspecting live `SwInterfaceDetails` (read-only, via `resolveVerifiedLocked`) to refuse VPP interfaces that carry no L2 hardware address (`L2Address` all-zero, matching VPP's `hw_address` requirement) with a structured `*opererr.Error` naming interface, VPP device class, MAC address, reason, and exact `delete <configPath> mac address` fix command.
- `vppBackendImpl.SetMACAddress` keeps `details` from `resolveVerifiedLocked`, unwraps `api.VPPApiError` from both `ReceiveReply` and `reply.Retval`, and formats refusals (including `UNIMPLEMENTED` from drivers or unsupported interfaces and `INVALID_SW_IF_INDEX`) as a structured `*opererr.Error` naming interface, VPP device class, MAC address, named VPP error cause, and runnable fix command instead of a bare `retval=%d`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Interface-kind registry (`registeredKinds` / `allIfaceEntries`) | `internal/component/iface/kind_registry.go` `registeredKinds`, `registerKind`; `internal/component/iface/config_apply.go` `allIfaceEntries` | Iterates every registered configurable interface kind (`ethernet`, `dummy`, `veth`, `bridge`, `bond`, `tunnel` including `gretap`/`ip6gretap`, etc.) in deterministic order so consumers never hardcode kind lists | Extends: `cfg.verifyMACChanges(infos, b)` iterates `registeredKinds` (matching `allIfaceEntries`) so every registered kind that carries `MACAddress` (including L2 tunnels `gretap`/`ip6gretap` under `encapsulation`) is verified without hardcoding kind names |
| Live commit verify via `readHeld` / `readHeldFrom` | `internal/component/iface/adopted.go` `ifaceConfig.readHeld`, `ifaceConfig.readHeldFrom`; `internal/component/iface/register.go` `OnConfigVerifyWithContext` | Opens a `commitView` on the active backend at commit verify, lists live interfaces, binds logical names, and refuses unsafe commits before any apply step runs | Extends: adds `cfg.verifyMACChanges(infos, b)` inside `readHeldFrom` so live MAC-change refusals happen inside the existing commit-verify transaction window and reuse its `commitView`, `ErrBackendNotReady` skip, and device binding map |
| Optional backend capability interfaces on `iface.Backend` | `internal/component/iface/backend.go` `CommitViewBackend`, `bondDrainBackend`; `internal/component/iface/instance_backend.go` `InstanceBackend` | Keeps backend-specific capabilities optional via type assertion so kernel, VPP, and stub backends implement only what applies to their data plane | Extends: adds optional `MACChangeVerifier` interface in `internal/component/iface/backend.go`, implemented by `*vppBackendImpl` (and inherited automatically by `commitView`) |
| VPP commit step channel (`commitView`) | `internal/plugins/iface/vpp/apply_view.go` `commitView`, `commitChannel` | Embeds `*vppBackendImpl` and captures unanswered VPP requests (`ErrBackendTimeout`, `ErrBackendNotConnected`) during commit verify and apply | Extends: `*vppBackendImpl.VerifyMACChange` runs through the embedded `commitView` channel so a silent or disconnected VPP during verify fails closed through `step.judgeRead` |
| VPP API error unwrapping | `internal/plugins/iface/vpp/mtu.go` `setLinkMTU`; `vendor/go.fd.io/govpp/api/errors.go` `api.VPPApiError`, `api.RetvalToVPPApiError` | Extracts typed `api.VPPApiError` from both `ReceiveReply` errors and non-zero `reply.Retval` so refusals carry named VPP error strings rather than bare integers | Extends: applies the same `api.VPPApiError` extraction to `vppBackendImpl.SetMACAddress` |
| Structured operator errors (`opererr`) | `internal/core/opererr` `opererr.New`, `opererr.Wrap`; `internal/plugins/iface/vpp/bond.go`, `ifacevpp.go`, `verify_lacp.go` | Formats every operator-facing refusal with problem, why it matters, and runnable fix command on the last line | Extends: both `VerifyMACChange` and `SetMACAddress` refusals return `*opererr.Error` |
| Static offline tree validators | `internal/plugins/iface/vpp/verify_lacp.go`, `verify_wireguard.go`; `internal/component/iface/register.go` `parseAndVerifyIfaceSections` | Validate configuration syntax and static cross-root rules offline without contacting VPP | Does not apply: VPP MAC-change capability depends on live VPP `SwInterfaceDetails`, which do not exist during offline `ze config validate` |
| DPDK pre-bind driver map | `internal/component/vpp/dpdk.go` `DPDKBinder.savedDrivers` | Records pre-bind kernel driver per PCI address so `UnbindAll` can restore drivers on shutdown | Does not apply: keyed by PCI address rather than VPP interface name, absent for external VPP and pre-bound `vfio-pci`, unavailable across plugin process boundaries, and lacks verified PMD MAC-change capability semantics |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | system door covering `internal/component/iface` and `internal/plugins/iface/vpp` | "A plain Go call into another component's package is the classic defect." | agrees | `internal/component/iface` stays free of any `internal/component/vpp` or `internal/plugins/iface/vpp` import and reads no `DPDKBinder` process memory; the live verify seam is an optional Go interface (`MACChangeVerifier`) on `iface.Backend` |
| `docs/features/interfaces.md` | Design decisions | `// Design:` of `internal/component/iface/register.go` | "`ze init` claims every discovered device by default" | agrees | `ze init` device claiming is untouched |
| `docs/features/interfaces.md` | Design decisions | `// Design:` of `internal/component/iface/register.go` | "`ze init --confirm` takes only an explicit answer" | agrees | `ze init --confirm` prompting is untouched |
| `docs/features/interfaces.md` | Design decisions | `// Design:` of `internal/component/iface/register.go` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`" | agrees | MAC address changes remain strictly declarative through config edit and `commit`; no `request interface` mutation command or RPC is added |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Kernel/VPP backend compatibility rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`" | agrees | Static backend mismatch verification is untouched; this spec adds a live VPP interface capability check on top of it |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP" | agrees | Firewall verifier and YANG annotations are untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | Uses the existing `vpp` backend selector; no new backend selector word is added |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | BGP export next-hop policy is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | BGP policy chains are untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | BGP built-in chain steps are untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | BGP export chain folding is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | BGP policy statements are untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | BGP originated route next-hop handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "Every automatic filter-chain member Ze inserts" | agrees | Implied filter-chain reporting is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | `readHeld` runs only on live commit/reload (`running != nil`), never blocking daemon startup |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | Startup vs commit/reload mismatch handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | Essential service boot policy is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | Plugin mandatory registration is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Boot management-plane policy is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above" | agrees | Existing plugin failure handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | BGP reactor locking is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "The two reactor commands that write to a peer's session under the reactor lock `r.mu`" | agrees | BGP reactor session writes are untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group" | agrees | BGP peer error handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | BGP commit reload behavior is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Firewall YANG schema is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | MPLS/RIB data path is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Authorization profiles are untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "A BGP prefix-list entry may name an address group (`policy address-group`)" | agrees | BGP prefix-list expansion is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | BGP router-id handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "Ze never starts with a policy route (`policy route`) left out" | agrees | Policy-route startup behavior is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/iface/register.go` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | Rescue-config startup path is untouched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | anchored to `internal/component/iface/register.go` | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | Offline config validation remains free of live VPP API calls |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | anchored to `internal/component/iface/register.go` | "Every Ze routing plugin (`bgp`, `bgp-rib`, `bgp-rpki`" | agrees | Single-process multi-VRF routing plugin architecture is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "Ze refuses to run VPP unmanaged. When VPP is external, the operator accepts that Ze may terminate and restart it" | agrees | VPP process supervision is untouched; `VerifyMACChange` works identically for managed and external VPP via `SwInterfaceDump` |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "Ze knows how to manage and restart an external VPP: through a systemd unit" | agrees | External VPP lifecycle management is untouched; `VerifyMACChange` uses live `SwInterfaceDump` identically for managed and external VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "After a failure, when the VPP process is alive, forwarding continued" | agrees | Reconnect adoption is untouched; `VerifyMACChange` skips cleanly on `ErrBackendNotReady` |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model" | agrees | VPP crash detection and withdrawal are untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "One timer: the alive test and the loss declaration use the same time" | agrees | VPP liveness timers are untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | VPP loss recovery is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "has exactly two forms. (1) Inside the single timer Ze reconnects" | agrees | VPP recovery forms are untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "Blackholing during the restart is accepted. Routes are withdrawn" | agrees | VPP restart withdrawal policy is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "systemd configuration: Ze cannot be sure that an OS update will not change the unit's settings" | agrees | VPP systemd unit adaptation is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "Two limits. The alive test and the loss declaration use the same time" | agrees | VPP reconnect-and-verify limits are untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "Form (1) adopts on the presence of data" | agrees | VPP Form (1) adoption is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery" | agrees | VPP crash-loop bounds are untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "After a withdrawal Ze keeps retrying recovery with a growing backoff" | agrees | VPP retry backoff is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "The VPP loss itself triggers no withdrawal" | agrees | VPP protocol timer independence is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "A process on VPP's API socket whose pidfd does not resolve to the configured systemd unit is reported" | agrees | VPP pidfd reporting is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "Ze's own VPP build is always installed with Ze: no installation of Ze is without it." | agrees | VPP packaging is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "Ze starts only its own VPP, the one installed with Ze" | agrees | VPP binary selection is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "Every Ze patch is ported to VPP version 26, and that one version is used everywhere" | agrees | Targets VPP v26.06 `SwInterfaceDetails` and `SwInterfaceSetMacAddress` behavior and proves it on `ze-vpp-deployment:latest` |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "Every appliance image carries Ze's VPP, test images included" | agrees | Appliance image contents are untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "nFPM stays the tool that assembles the package, the package follows Debian Policy" | agrees | DEB/RPM nFPM packaging is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "VPP is post-release. The first release ships the Linux kernel data plane and carries no VPP" | agrees | Spec remains in `plan/post-release/features/` and all VPP code stays `ze_vpp`-gated |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "Ze starts VPP only in a way that it controls" | agrees | VPP startup control is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "Who starts VPP and which VPP runs are two questions" | agrees | VPP process ownership is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "On a Linux server the `ze` program carries Ze's VPP and the hashes of its files" | agrees | Embedded VPP bundle extraction is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "Without Ze's own VPP, Ze refuses to run the VPP backend" | agrees | VPP presence check is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "A DEB, an RPM and every other package carry the same single `ze` program" | agrees | Single-binary packaging is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "Ze does not work with a VPP that is not its own" | agrees | VPP identity verification is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "The time between two tries to start VPP doubles" | agrees | VPP restart backoff is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of `internal/plugins/iface/vpp/query.go` | "After a withdrawal for repeated crashes, the VPP-backed interfaces come up in Ze's model only when VPP has stayed up for a wait" | agrees | VPP recovery wait is untouched |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of `internal/plugins/iface/vpp/query.go` | "In VPP v26.06, `sw_interface_set_mac_address` (`vl_api_sw_interface_set_mac_address_t_handler`) validates `sw_if_index` via `VALIDATE_SW_IF_INDEX` (returning `VNET_API_ERROR_INVALID_SW_IF_INDEX` for an unknown index), then calls `vnet_hw_interface_change_mac_address`, mapping any error (such as an interface without `hw_address` or a driver refusing the change) to `VNET_API_ERROR_UNIMPLEMENTED`. For loopbacks (`simulated_ethernet_mac_change` and `ethernet_mac_change`), it updates L2FIB and copies the 6-byte `mac_address` verbatim without checking unicast or locally-administered bits." | agrees | `vppBackendImpl.SetMACAddress` explicitly handles `api.UNIMPLEMENTED` (`-9`) and `api.INVALID_SW_IF_INDEX` (`-2`) as named VPP API errors, and `VerifyMACChange` rejects interfaces without `hw_address` (all-zero `L2Address`) before apply |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived from `## Subsystems changed` | "Ze excludes BGP route-flap" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived from `## Subsystems changed` | "Interface and neighbor change" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived from `## Subsystems changed` | "The unit of an" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived from `## Subsystems changed` | "A peer's link scope" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived from `## Subsystems changed` | "A commit that removes" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived from `## Subsystems changed` | "The loss of its" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "The pipe wins: a" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "A pipe operation works on the answer of the command before it." | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "When BGP graceful restart" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "a record holding scalar keys beside a nested list renders its scalar key-value block" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "are retired into" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "Interface admin state (`up`/`down`)" | agrees | MAC address changes stay declarative through config edit and `commit`; no `request interface` mutation command is added |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "they change the machine's state directly, in place of the Unix commands" | agrees | Preserved: `ze interface mac` continues to invoke `SetMACAddress` and benefits from the improved VPP error formatting |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "Each operational subject owns" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "Server-side indexed narrowing uses" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "Ze uses horizontal columns when they fit" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "Identity-keyed maps no longer" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "`peer` vs `address` field" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "Uniform route payload shape" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "Every command that has" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "When the one word" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "A word left over" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "Every command declares, for" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "On `show bgp` and" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "Before the first release" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "A command may not" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "A configured object whose" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "The one word typed" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "I am fine to" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "The BGP peers are" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "`show bgp peer` answers" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "the speaker header (the router id, the local AS, the table version" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | ". Asked how a" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "A transition row of" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "Every operational JSON key" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "On `show bgp peer`, the" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "Thomas said (voice-transcribed) “we" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "selects peers in remote AS 65001" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "On `show bgp peer`, `name`" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/commands.md` | Design decisions | derived from `## Subsystems changed` | "A named commit holds" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived from `## Subsystems changed` | "The token-position rule for" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived from `## Subsystems changed` | "The BGP Egress Peer" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from `## Subsystems changed` | "Every engine operation names" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from `## Subsystems changed` | "Engine-to-plugin event delivery never" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from `## Subsystems changed` | "At boot, a plugin" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from `## Subsystems changed` | "Narrow exception to the" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "we should use/store the" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "A fresh download generates" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "The interactive CLI and" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "The settings a client" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "BGP BFD leaves (`strict`" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "BFD client grammar across" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "A session editor (SSH" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "The adoption offer is" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "permission, the one typing the same changes needs" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "Only the sessions of" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "The config editor's session" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "The allow and deny" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "WireGuard, whose socket the" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "is Ze's one named list of addresses and prefixes" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "Refuse the commit: a" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "One keyword, `none`, may" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "A deny, drop or" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "The row above that" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "Every named definition a" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "An address group names" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "A list may name" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "Keep `address-group` with `cidr`" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "A nonempty group with" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "The longest matching prefix" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "Equal-length matches on both" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "A management access change" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "Protect the entire `policy`" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "Investigate chained set lookups" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "An address group has" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "An address group `url`" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "modifier for the complement of membership. The default is ordinary membership." | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "`invert yes` applies to" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "The 2026-12-12 row above" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "Correlated `(source, destination)` 2-tuples stay separate from unary" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "Add `external` as a" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "The two 2026-12-18 rows" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "When the same YANG" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "Use `tcp-mss` for the" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "Every service that contacts" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "The source address of" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "Ze has no built-in" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "An IPsec peer that" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "Completion lists the well-known" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "On a service that" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `## Subsystems changed` | "The 2026-12-12 `policy` root" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/fleet-config.md` | Design decisions | derived from `## Subsystems changed` | "A reload that changes" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/fleet-config.md` | Design decisions | derived from `## Subsystems changed` | "Thomas chose “Allow first" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/provisioning/image-server.md` | Design decisions | derived from `## Subsystems changed` | "An enabled image server" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/update-building.md` | Design decisions | derived from `## Subsystems changed` | "Gate draft-simpson 0x0800 FlowSpec" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/update-building.md` | Design decisions | derived from `## Subsystems changed` | "A condition-flip rebuild of" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/syntax.md` | Design decisions | derived from `## Subsystems changed` | "The short form at" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/syntax.md` | Design decisions | derived from `## Subsystems changed` | "A list the printer" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/syntax.md` | Design decisions | derived from `## Subsystems changed` | "A validation hint whose" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/syntax.md` | Design decisions | derived from `## Subsystems changed` | "A deactivated list entry" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/syntax.md` | Design decisions | derived from `## Subsystems changed` | "`ze config edit -f`" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/syntax.md` | Design decisions | derived from `## Subsystems changed` | "`connection md5` of a" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/syntax.md` | Design decisions | derived from `## Subsystems changed` | "A BGP configuration where" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/config/syntax.md` | Design decisions | derived from `## Subsystems changed` | "A duplicate watchdog route" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/testing/interop.md` | Design decisions | derived from `## Subsystems changed` | "Each Docker interop suite" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/testing/interop.md` | Design decisions | derived from `## Subsystems changed` | "End the historical 4.2" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `docs/architecture/testing/interop.md` | Design decisions | derived from `## Subsystems changed` | "Repair the scoped VPN" | agrees | Unrelated subsystem decision; untouched by VPP MAC-change capability check |
| `standards/rfc/short/rfc4862.md` | Compliance Checklist | derived standard for `internal/component/iface` | "[RFC4862-5.4-1] [MUST] Duplicate Address Detection MUST be performed on all unicast addresses prior to assigning them to an interface, regardless of whether they are obtained through stateless autoconfiguration, DHCPv6, or manual configuration (§5.4)" | agrees | This spec changes only L2 MAC-change verification and refusal messages on VPP; IPv6 DAD behavior on Linux is untouched and VPP DAD is tracked separately by `spec-dhcpv6-dad-on-vpp.md` |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Live commit/reload carrying `interface <kind> <name> { mac { address <value>; } }` under `interface { backend vpp; }`, entering `OnConfigVerifyWithContext` (`internal/component/iface/register.go`) and then `applyConfigPass` (`internal/component/iface/config_apply.go`), plus direct rollback/restore callers of `Backend.SetMACAddress` (`internal/component/iface/mac_restore.go`, `internal/component/iface/adopted.go`).

### Transformation Path
1. `ValidateBackendFeatures` (`internal/component/config/backend_gate.go`) and `parseAndVerifyIfaceSections` (`internal/component/iface/register.go`) run static offline validation (accepting `mac address` syntax under `backend vpp`).
2. On a live commit (`running != nil`, same backend, active `b != nil`), `OnConfigVerifyWithContext` calls `cfg.readHeld(running)` -> `openCommitStep(b)` -> `cfg.readHeldFrom(running, step.backend)`.
3. `readHeldFrom` lists live interfaces (`b.ListInterfaces()`, skipping on `ErrBackendNotReady`), binds logical names (`cfg.bindDevices(infos)`), runs `judgeNames`, reads disturbed routes, runs `refuseTakeOver`, and calls `cfg.verifyMACChanges(infos, b)`.
4. `cfg.verifyMACChanges(infos, b)` checks `verifier, ok := b.(MACChangeVerifier)`. If not implemented (e.g., kernel or stub backend), it returns `nil`. Otherwise, it walks `registeredKinds` (the same registry `allIfaceEntries` uses, covering every kind whose `Entries(cfg)` returns an entry with non-empty `MACAddress`, including L2 tunnel kinds `gretap`/`ip6gretap` whose config path is `interface tunnel <name> encapsulation <tunnelKind>` and all other kinds whose config path is `interface <kind> <name>`). For each enabled entry with a non-empty `MACAddress`, resolved live device, not an active bond member, and live `cfg.held[device].mac` differing from `e.MACAddress`, it calls `verifier.VerifyMACChange(device, e.MACAddress, configPath)`.
5. `vppBackendImpl.VerifyMACChange` (routed through `commitView`) validates MAC syntax, acquires `opMu`, resolves live `SwInterfaceDetails` via `resolveVerifiedLocked(ifaceName)` (returning `nil` if `ErrInterfaceNotFound` or `ErrBackendNotReady`), and checks `vppMACChangeUnsupportedReason(details)`. If `details.L2Address` is all-zero (the interface has no L2 hardware address, matching VPP's `hw_address` check), it returns a structured `*opererr.Error` naming interface, VPP device class, MAC address, reason, and `delete <configPath> mac address` fix command, aborting commit verify before any apply step runs.
6. If verify passes, `applyConfigPass` proceeds to Phase 2 and calls `b.SetMACAddress(device, e.MACAddress)`.
7. `vppBackendImpl.SetMACAddress` keeps `details` from `resolveVerifiedLocked(ifaceName)`, sends `SwInterfaceSetMacAddress`, extracts any `api.VPPApiError` from `ReceiveReply` or non-zero `reply.Retval`, and returns a structured `*opererr.Error` naming `ifaceName`, `trimCString(details.InterfaceDevType)` (when present), `mac`, the human-readable cause and named VPP error, why the commit rolls back, and the runnable fix command. Existing journal rollback restores earlier steps.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `internal/component/iface` ↔ `internal/plugins/iface/vpp` | Existing `iface.Backend` (`SetMACAddress`) plus new optional `iface.MACChangeVerifier` (`VerifyMACChange`), automatically wrapped by `commitView` | Yes (read `backend.go`, `adopted.go`, `apply_view.go`, `query.go`) |
| `internal/plugins/iface/vpp` ↔ VPP dataplane | Existing GoVPP binary API `SwInterfaceDump` (`resolveVerifiedLocked`) and `SwInterfaceSetMacAddress` | Yes (read `query.go`, `mtu.go`, `vendor/go.fd.io/govpp/binapi/interface/interface.ba.go`) |

### Changed-Wire Census

No wire format, RPC payload, JSON event schema, YANG leaf, or binary API message changes.

**Search evidence:** Searched `internal/` for `SetMACAddress`, `SwInterfaceSetMacAddress`, and `InterfaceDevType` (`git grep -n "SetMACAddress\|SwInterfaceSetMacAddress\|InterfaceDevType" internal/`). Positive control: `internal/plugins/iface/vpp/query.go` (`vppBackendImpl.SetMACAddress`) and `internal/test/cli/cmd_vpp_stub_interfaces.go` (`SwInterfaceSetMacAddress` stub handler) are the only production and stub VPP callers/handlers of `SwInterfaceSetMacAddress`, and `internal/component/iface/backend.go` (`Backend.SetMACAddress`) is the single Go interface boundary. No wire bytes, binary API structs, JSON messages, or external scripts change; only the in-process Go optional interface `iface.MACChangeVerifier` and the human-readable `*opererr.Error` strings returned on refusal change.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| none (GoVPP `SwInterfaceSetMacAddress` and `SwInterfaceDump` unchanged) | writer | `internal/plugins/iface/vpp/query.go` `vppBackendImpl.SetMACAddress`, `resolveVerifiedLocked` | Positive control via `git grep`: sends existing `interfaces.SwInterfaceSetMacAddress` and `interfaces.SwInterfaceDump` unchanged | Preserve: exact GoVPP v0.13.0 binapi messages unchanged; verified by unit tests and `TestVPPMACChangeCapabilityDeployment` |
| none (GoVPP `SwInterfaceSetMacAddress` and `SwInterfaceDump` unchanged) | reader | VPP v26.06 `vl_api_sw_interface_set_mac_address_t_handler` and `internal/test/cli/cmd_vpp_stub_interfaces.go` stub handler | Positive control via `git grep` and `docs/research/vpp-deployment-reference.md` Facts row | Preserve: VPP wire contract unchanged; stub handler unaffected |

### Integration Points
- `internal/component/iface/backend.go` - defines optional `MACChangeVerifier` interface beside `CommitViewBackend`.
- `internal/component/iface/adopted.go` - `ifaceConfig.readHeldFrom` calls `cfg.verifyMACChanges(infos, b)` after `refuseTakeOver`.
- `internal/plugins/iface/vpp/query.go` (and `mac_capability.go`) - `*vppBackendImpl` implements `VerifyMACChange` and upgrades `SetMACAddress` error formatting to `*opererr.Error` with `api.VPPApiError` extraction.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Live verify flows through `OnConfigVerifyWithContext` → `readHeld` → `openCommitStep(b)` → `readHeldFrom` → `MACChangeVerifier.VerifyMACChange` → `commitView` → `resolveVerifiedLocked`; apply flows through `applyConfigPass` → `SetMACAddress` |
| No unintended coupling (components stay isolated) | Yes | `internal/component/iface` never imports `internal/component/vpp` or `internal/plugins/iface/vpp`; `internal/component/vpp` is not modified at all |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends `readHeldFrom`, `commitView`, `resolveVerifiedLocked`, `api.VPPApiError` unwrapping (matching `mtu.go`), and `opererr` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Control-plane config verify / apply path only; no packet-path or BGP-wire allocation; uses `textbuf.Buffer` for error formatting where appropriate |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | `iface` discovers `MACChangeVerifier` via optional interface assertion on the registered `iface.Backend` (same pattern as `CommitViewBackend` and `InstanceBackend`); no backend name switch or VPP-specific field is added to `internal/component/iface` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | No new config keyword, CLI verb, backend name, plugin name, or doctor code is introduced (`git grep` confirmed existing `mac { address }` YANG leaf and `vpp` backend registration already exist) |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | In VPP v26.06, `sw_interface_set_mac_address` succeeds on loopbacks and refuses interfaces without `hw_address` (all-zero `L2Address` in `SwInterfaceDetails`, such as `local0` and IPIP tunnels) with `VNET_API_ERROR_UNIMPLEMENTED` (`-9`) | `docs/research/vpp-deployment-reference.md` `## Facts` (read from VPP v26.06 `src/vnet/interface_api.c`, `src/vnet/interface.c`, and `src/vnet/ethernet/interface.c`) | `vppMACChangeUnsupportedReason` would either misclassify a zero-`L2Address` interface or fail to match live VPP behavior | Real-VPP deployment integration test `TestVPPMACChangeCapabilityDeployment` on `ze-vpp-deployment:latest` (`vpp v26.06-release`) at commit `33a3429089` (PASS, 5.78s): loopback `dum0` accepted and persisted `02:aa:bb:cc:dd:ee`; `local0` (`(VPP local)`) and `ipip0` (`(VPP IPIP tunnel device)`) refused at verify and returned `VPPApiError: Unimplemented (-9)` on `SetMACAddress` | confirmed |
| A-2 | `commitView` embeds `*vppBackendImpl`, so implementing `VerifyMACChange` on `*vppBackendImpl` makes `commitView` satisfy `iface.MACChangeVerifier` and routes its VPP dump through `commitChannel` | `internal/plugins/iface/vpp/apply_view.go`, `commitView` | `b.(MACChangeVerifier)` inside `readHeldFrom` would fail type assertion on `commitView` or bypass timeout tracking | Compile-time assertion `_ iface.MACChangeVerifier = (*commitView)(nil)` in `internal/plugins/iface/vpp/mac_capability.go` and `TestVerifyMACChangeThroughCommitView` (PASS, `-race`) proving timeout and disconnect capture in `commitView.MissingAnswer()` | confirmed |
| A-3 | Skipping `VerifyMACChange` when `cfg.held[device].mac` already equals `e.MACAddress`, when `b` returns `ErrBackendNotReady`, or when `device` is not yet present (`ErrInterfaceNotFound`) prevents false refusals on unchanged configs, pre-connection startup, and newly-created interfaces | `internal/component/iface/adopted.go` `readHeldFrom`, `internal/component/iface/config_apply.go` `applyConfigPass` | An unchanged commit or freshly-created loopback/bond with a configured MAC would be falsely rejected | `TestReadHeldRefusesUnsupportedVPPMACChange` (skips unchanged MAC, disabled entry, absent device, newly-created dummy, bond member) and `TestVerifyMACChangeClasses` (returns `nil` on `ErrInterfaceNotFound` and `ErrBackendNotReady`), both PASS with `-race` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Rejecting a VPP interface at verify time that VPP v26.06 actually allows MAC changes on (false positive refusal) | `TestVPPMACChangeCapabilityDeployment` sees `SwInterfaceSetMacAddress` succeed on an interface classified unsupported | Only classify the verified structural condition (`details.L2Address` all-zero, meaning VPP holds no `hw_address`) as unsupported at verify time; allow every interface with a non-zero `L2Address` through verify and handle any driver-specific or runtime `UNIMPLEMENTED` refusal cleanly in `SetMACAddress` |
| R-2 | GoVPP `ReceiveReply` returns `api.VPPApiError` directly as `err` (instead of setting `reply.Retval` with `err == nil`), or sets `reply.Retval != 0` with `err == nil` | Unit test for one path passes while real VPP returns through the other path | Handle both paths identically in `SetMACAddress` (matching `setLinkMTU` in `mtu.go`): `errors.AsType[api.VPPApiError](err)` on `ReceiveReply` AND `api.RetvalToVPPApiError(reply.Retval)` when `reply.Retval != 0` |
| R-3 | `vppBackendImpl.SetMACAddress` refusal loses its `*opererr.Error` structure when wrapped by `applyConfigPass`'s `record(device+" set mac", err)` | `errors.AsType[*opererr.Error]` fails on the error returned by `applyConfig` | Verify in unit test that `applyConfig` preserves `*opererr.Error` (and its interface/MAC/device-class/fix lines) through `record(...)` |
| R-4 | A VPP timeout or disconnect during `VerifyMACChange` inside `readHeld` is silently swallowed instead of failing the commit closed | Unit test with a timing-out VPP channel accepts a commit | `VerifyMACChange` returns non-`ErrInterfaceNotFound`/non-`ErrBackendNotReady` errors unchanged so `commitView.MissingAnswer` and `step.judgeRead` fail the commit closed |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Over-broad verify refusal rejects valid VPP MAC commits; under-broad verify leaves late apply rollback (still failing closed with the improved `*opererr.Error`). Kernel backend is untouched. |
| How is it reverted? | Single commit revert. No config schema, wire format, or persisted state migration. |
| Who else touches this path? | `internal/plugins/iface/vpp/query.go` (loopback MAC, general VPP query) and `internal/component/iface/adopted.go` (commit verify). Disjoint from active release specs. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Live commit verify `ifaceConfig.readHeld` with `mac address` on an unsupported VPP interface | → | `ifaceConfig.verifyMACChanges` → `commitView` → `vppBackendImpl.VerifyMACChange` | `TestReadHeldRefusesUnsupportedVPPMACChange` |
| Apply-time VPP `SwInterfaceSetMacAddress` refusal (`UNIMPLEMENTED` / `INVALID_SW_IF_INDEX`) via `applyConfig` | → | `vppBackendImpl.SetMACAddress` → `macChangeRefusal` (`*opererr.Error`) | `TestSetMACAddressRefusalIsStructuredOperErr` |
| Real VPP v26.06 container (`ze-vpp-deployment:latest`) live MAC verify + apply | → | `vppBackendImpl.VerifyMACChange` and `vppBackendImpl.SetMACAddress` against real VPP binary API | `TestVPPMACChangeCapabilityDeployment` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Live commit sets `mac address` on an active VPP interface of any registered kind (including `ethernet`, `dummy`, `bridge`, `bond`, `veth`, and L2 `tunnel` kinds `gretap`/`ip6gretap`) whose live `SwInterfaceDetails` reports an all-zero `L2Address` (no `hw_address`, such as `local0`, IPIP, WireGuard, or L3 GRE) and whose live MAC differs from the configured MAC | `ifaceConfig.readHeld` refuses the commit before any apply step runs, returning a structured `*opererr.Error` naming the interface, VPP device class, requested MAC address, why VPP cannot apply it, and the exact `delete <configPath> mac address` fix command on the last line | Unchanged MAC (`sameMAC(held.mac, e.MACAddress)`), absent devices (`ErrInterfaceNotFound`), `ErrBackendNotReady`, bond members (whose MAC is inherited from the bond), interfaces with a non-zero `L2Address` (whose per-driver support is settled by VPP on apply), and offline `ze config validate` pass verify because verify is strictly read-only and never guesses unverified per-driver capability |
| AC-2 | Live commit sets `mac address` on a capable VPP interface with a non-zero `L2Address` (such as a VPP `Loopback`, plus any other L2 interface VPP accepts) | `VerifyMACChange` returns `nil`, `applyConfigPass` applies `SwInterfaceSetMacAddress`, and the interface holds the new MAC address (proven in unit tests and on real VPP v26.06 for loopback) | None — every capable L2 VPP interface continues to accept and apply configured MAC overrides |
| AC-3 | VPP refuses `SwInterfaceSetMacAddress` at apply time (for example `api.UNIMPLEMENTED` `-9` from a DPDK PMD or unsupported interface, or `api.INVALID_SW_IF_INDEX` `-2`, arriving either via `ReceiveReply` error or non-zero `reply.Retval`) | `vppBackendImpl.SetMACAddress` returns a structured `*opererr.Error` wrapping the `api.VPPApiError` that names the interface, the VPP device class (when known), the requested MAC address, the human-readable cause and named VPP error (never a bare `retval=%d` integer alone), and a runnable fix command on the last line | Transport/channel failures (`ErrBackendTimeout`, `ErrBackendNotConnected`) preserve their sentinel errors so `commitView` records an unanswered request instead of misclassifying a disconnect as a capability refusal |
| AC-4 | A commit is refused at verify time by AC-1 or rolled back at apply time after AC-3 | On verify refusal, zero `SetMACAddress` or other apply calls are issued and all interfaces remain untouched; on apply refusal, the journal rolls back earlier steps and leaves the interface with its prior MAC, allowing an immediately corrected commit to succeed | None — neither refusal path may leave partial mutations or block a subsequent corrected commit |
| AC-5 | Any interface on the kernel backend (or any backend that does not implement `MACChangeVerifier`) and offline `ze config validate` with `backend vpp` | `readHeldFrom` performs no MAC-change refusal on non-`MACChangeVerifier` backends, and `test/parse/iface-vpp-accepts-ethernet.ci` continues to pass unchanged | Kernel backend retains its existing netlink apply-time behavior; offline validation retains YANG syntax checking |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures `mac address` on a VPP interface that carries no L2 hardware address (e.g. `local0` or an IPIP/WireGuard/L3-GRE tunnel) and commits | `OnConfigVerifyWithContext` → `readHeld` → `verifyMACChanges` → `commitView` → `vppBackendImpl.VerifyMACChange` → `*opererr.Error` before apply | `TestReadHeldRefusesUnsupportedVPPMACChange`, `TestVPPMACChangeCapabilityDeployment` |
| 2 | Configures `mac address` on a VPP L2 interface whose driver refuses `SwInterfaceSetMacAddress` with `UNIMPLEMENTED` and commits | `applyConfigPass` → `vppBackendImpl.SetMACAddress` → `api.VPPApiError` unwrap → `*opererr.Error` + journal rollback | `TestSetMACAddressRefusalIsStructuredOperErr`, `TestApplyConfigMACRefusalRollsBackWithOperErr` |
| 3 | Configures `mac address` on a capable VPP loopback interface and commits | `readHeld` → `VerifyMACChange` (`nil`) → `applyConfigPass` → `SetMACAddress` → VPP holds new MAC | `TestVPPMACChangeCapabilityDeployment` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestSetMACAddressRefusalIsStructuredOperErr` (`internal/plugins/iface/vpp/mac_capability_test.go`) | AC-3: `SetMACAddress` unwraps `api.VPPApiError` from both `ReceiveReply` error and non-zero `reply.Retval` (`UNIMPLEMENTED`, `INVALID_SW_IF_INDEX`, other error), returning `*opererr.Error` naming interface, VPP device class, MAC, named VPP error, and fix (no bare `retval=%d`) | PASS (`-race`, 1.718s) |
| `TestSetMACAddressPreservesTransportErrors` (`internal/plugins/iface/vpp/mac_capability_test.go`) | AC-3 / R-4: `ErrBackendTimeout` and `ErrBackendNotConnected` are preserved through `SetMACAddress` and captured by `commitView.MissingAnswer` | PASS (`-race`, 1.718s) |
| `TestVerifyMACChangeClasses` (`internal/plugins/iface/vpp/mac_capability_test.go`) | AC-1, AC-2: `VerifyMACChange` refuses interfaces with all-zero `L2Address` (`local0`, IPIP, WireGuard, L3 GRE) with `*opererr.Error` carrying `delete <configPath> mac address`, accepts interfaces with non-zero `L2Address` (`Loopback`, `dpdk`, `bond`, etc.), and returns `nil` on `ErrInterfaceNotFound` / `ErrBackendNotReady` | PASS (`-race`, 1.718s) |
| `TestVerifyMACChangeThroughCommitView` (`internal/plugins/iface/vpp/mac_capability_test.go`) | A-2 / R-4: `commitView` satisfies `iface.MACChangeVerifier` and captures unanswered timeouts in `MissingAnswer()` | PASS (`-race`, 1.718s) |
| `TestReadHeldRefusesUnsupportedVPPMACChange` (`internal/component/iface/mac_verify_test.go`) | AC-1, AC-4, AC-5: `readHeld` walks `registeredKinds` (including `ethernet` and L2 `tunnel` `gretap`/`ip6gretap`) to call `MACChangeVerifier.VerifyMACChange` with resolved device and config path, refuses unsupported devices before apply, skips unchanged MACs / absent devices / bond members, and is a no-op on backends without `MACChangeVerifier` | PASS (`-race`, 2.017s) |
| `TestApplyConfigMACRefusalRollsBackWithOperErr` (`internal/component/iface/mac_verify_test.go`) | AC-3, AC-4 / R-3: apply-time `SetMACAddress` `*opererr.Error` rolls back earlier journal steps, preserves `*opererr.Error` fields, and lets a corrected commit succeed immediately | PASS (`-race`, 2.017s) |
| `TestVPPMACChangeCapabilityDeployment` (`internal/plugins/iface/vpp/mac_deployment_integration_linux_test.go`, `//go:build integration && linux && ze_vpp`) | AC-1, AC-2, AC-3 / A-1: real VPP v26.06 (`ze-vpp-deployment:latest`) proves `VerifyMACChange` + `SetMACAddress` succeed on `Loopback`, and proves `VerifyMACChange` refuses + real VPP `SetMACAddress` returns `UNIMPLEMENTED` (`*opererr.Error`) on zero-`L2Address` interfaces (`local0`, IPIP tunnel) | PASS (`-race`, 5.78s on Linux `Rex Claude` at `33a3429089`) |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| MAC address octet length (`net.ParseMAC`) | 6 bytes (EUI-48) | 6 bytes (`02:00:00:00:00:01`) | 5 bytes (`02:00:00:00:01`, parse error) | 8 bytes (EUI-64 `02:00:00:00:00:00:00:01`, refused as non-EUI-48) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `iface-vpp-accepts-ethernet.ci` (existing, preserved) | `test/parse/iface-vpp-accepts-ethernet.ci` | Offline config validation continues to accept `interface ethernet <name> mac address` under `backend vpp` (AC-5) | PASS (`306/624 PASS iface-vpp-accepts-ethernet` in `./le test functional parse`) |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N-A | - | - | Scope is `plugin`; no routing/wire protocol changes. Real dataplane proof is `TestVPPMACChangeCapabilityDeployment` against `ze-vpp-deployment:latest` | N-A (deployment test PASS, 5.78s) |

## Subsystems changed

- `internal/component/iface` - add optional `MACChangeVerifier` capability interface on `Backend` and call it in `ifaceConfig.readHeldFrom` for active configured MAC changes before apply.
- `internal/plugins/iface/vpp` - implement `MACChangeVerifier` on `*vppBackendImpl` using live `SwInterfaceDetails`, and format `vppBackendImpl.SetMACAddress` refusals as structured `*opererr.Error` with `api.VPPApiError` extraction and VPP device-class context.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | Uses existing `interface <kind> <name> mac address` leaf |
| YANG validation constraints | No | `zt:mac-address` pattern is unchanged |
| YANG custom validators | No | Capability depends on live VPP `SwInterfaceDetails`, not static syntax; handled in `readHeldFrom` via `MACChangeVerifier` |
| CLI commands/flags | No | No new CLI command; MAC changes remain declarative |
| CLI grammar (keyword before value) | N-A | No new CLI grammar |
| Editor autocomplete | No | No new config leaf |
| Functional test for new RPC/API | No | No new RPC/API |
| Pipe completeness | N-A | No new `show` command output |
| Env var registration | No | No new environment variable |
| Doctor check for runtime dependencies | No | No new file path, socket, service, kernel module, port, or binary dependency |
| Doctor code per problem class | No | Produces only synchronous commit-verify and apply `*opererr.Error` refusals, no new `Warn`/`Error` log lines or report-bus raises |
| Prometheus counters/metrics | No | No new observable metric |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | `features/interfaces.md` already lists VPP MAC management; no level or scope change |
| 2 | Config syntax changed? | No | `mac address` syntax is unchanged |
| 3 | CLI command added/changed? | No | No CLI command added or changed |
| 4 | API/RPC added/changed? | No | No RPC/API added or changed |
| 5 | Plugin added/changed? | Yes | `docs/guide/vpp.md` (document VPP MAC-change capability verify-time refusal and structured apply-time refusal under `vpp-4`) |
| 6 | Has a user guide page? | Yes | `docs/guide/vpp.md` and `docs/features/interfaces.md` (VPP backend `SetMACAddress` / `VerifyMACChange` behavior and source anchor) |
| 7 | Wire format changed? | No | No wire format changes |
| 8 | Plugin SDK/protocol changed? | No | No external plugin SDK/protocol changes |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No RFC changes |
| 10 | Test infrastructure changed? | No | Uses existing `interoplab.NewDocker` deployment test pattern from `bond_deployment_integration_linux_test.go` |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | `website/compare/` makes no claim about VPP MAC-change verify refusals |
| 12 | Internal architecture changed? | Yes | `docs/research/vpp-deployment-reference.md` (`## Facts` row for `sw_interface_set_mac_address` upgraded with live VPP v26.06 measurement evidence from `TestVPPMACChangeCapabilityDeployment`) |
| 13 | Route metadata keys added/changed? | No | No route metadata changes |
| 14 | Prometheus counters added/changed? | No | No metric changes |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No new registered plugin, event, command, or capability |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived via `./le spec citation anchors`: `docs/features/interfaces.md` (declared by `internal/component/iface/register.go`, updated in Phase 3) and `docs/research/vpp-deployment-reference.md` (declared by `internal/plugins/iface/vpp/query.go`, updated in Phase 3). Other anchored pages (`apply-ordering.md`, `transaction-protocol.md`, `core-design.md`, `logical-name-resolution.md`, `management.md`, `cpe-1-pppoe-client.md`, `plugin-relationships.md`, `plugin-system.md`, `cos-dynamic.md`, `cos-plugin.md`, `config-reference.md`, `dns-resolver.md`, `plugins.md`, `configuration.md`, `health-checks.md`, `migrating-from-vyos.md`, `ospf.md`, `pppoe.md`, `redistribution.md`) are unaffected because neither the commit protocol, apply ordering, logical name resolution, nor unrelated plugins change |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Verify `docs/features/interfaces.md` and `docs/guide/vpp.md` VPP MAC examples match YANG syntax |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/interfaces.md` (`Doc review` renewed; no feature scope or level change) | Renewed `Doc review` for edits to `docs/features/interfaces.md` (`Docs` page of `features/interfaces.md`) | Closure |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/vpp.md`, `docs/features/interfaces.md`, `docs/research/vpp-deployment-reference.md` (`docs/guide/pppoe.md` checked and still accurate) | Missing description of live VPP verify-time MAC-change refusal and structured apply-time MAC refusal error | Phase 3 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: `git grep -in "mac address\|SetMACAddress" -- website/ ':!website/changes/' ':!website/blog/'` found no VPP MAC-change capability page | - | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: `website/compare/nos/interfaces.md` (source-linked to `internal/component/iface/backend.go`) read in full and confirmed accurate; `git grep -in "mac address\|SetMACAddress" -- website/ docs/comparison.md ':!website/changes/' ':!website/blog/'` found no VPP MAC-change refusal comparison row | - | - |
| Wiki (`grep -il "vpp" ../wiki/*.md`) | none: wiki sync follows `docs/guide/vpp.md` and `docs/features/interfaces.md` (main thread confirms `./le doc pages list spec vpp-mac-change-capability` outside sandbox) | - | wiki sync |

## Design presentation

### What changes

On the VPP backend, changing an interface's MAC address now fails early with an operator-readable error when VPP's live `SwInterfaceDetails` shows the interface has no L2 hardware address (`L2Address` all-zero), and any late refusal from VPP during apply (such as a driver refusing `SwInterfaceSetMacAddress` with `UNIMPLEMENTED`) now returns a structured operator error instead of a bare `retval` integer. Offline `ze config validate`, capable VPP L2 interfaces (such as VPP loopbacks), and the kernel backend behave exactly as before.

### Before and after

1. **Commit sets `mac address` on a VPP interface with no L2 hardware address (e.g. `local0` or an IPIP/WireGuard/L3-GRE tunnel):**
   - **Before:** Commit verify accepts the config; apply runs earlier interface steps, then fails mid-apply with `ifacevpp: SwInterfaceSetMacAddress retval=-9` and rolls back the journal.
   - **After:** Live commit verify (`readHeld`) refuses the commit before any interface is touched:
     `interface ipip0 (VPP IPIP tunnel device) cannot set MAC address 02:aa:bb:cc:dd:ee: interface has no L2 hardware address`
     `why: VPP refuses MAC address changes on this interface type, so the commit is rejected before any interface is modified`
     `fix: delete interface ethernet ipip0 mac address`
2. **Apply-time refusal from VPP on a DPDK NIC whose PMD refuses `SwInterfaceSetMacAddress` with `UNIMPLEMENTED` (`-9`):**
   - **Before:** Apply fails with `ifacevpp: SwInterfaceSetMacAddress retval=-9` (no interface name, no device class, no requested MAC, no cause, no fix command).
   - **After:** Apply rolls back cleanly and returns a structured `*opererr.Error`:
     `interface GigabitEthernet0/8/0 (VPP dpdk) cannot set MAC address 02:aa:bb:cc:dd:ee: VPP interface or driver does not support changing MAC address (UNIMPLEMENTED)`
     `why: VPP refused the MAC address change, so the interface keeps its previous address and the commit rolls back`
     `fix: ze show interface | limit name GigabitEthernet0/8/0 | extensive`

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Read `DPDKBinder.savedDrivers` from `parseAndVerifyIfaceSections` with a hardcoded PCI-driver capability table (original 2026-08-18 skeleton) | Violates the `ze_vpp` compile-tag boundary and process boundary in `ai/doors/system.md`; `savedDrivers` is keyed by PCI address rather than VPP interface name, misses external VPP, pre-bound `vfio-pci`, and all non-DPDK interfaces; breaks offline `ze config validate`; and an unverified PCI-driver table violates `ai/rules/evidence.md` and ages badly |
| Call `SwInterfaceSetMacAddress` with the interface's current MAC during commit verify | Commit verify (`readHeld`) is strictly read-only by architecture (`docs/architecture/iface/management.md`); sending a mutating dataplane write RPC during verify violates that contract |
| Add `VerifyMACChange` directly to the core `iface.Backend` interface | Forces kernel and stub backends to carry a no-op method for a VPP-only capability instead of following the established optional capability interface pattern (`CommitViewBackend`, `InstanceBackend`) |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| - | No open design choices remain; every boundary, error surface, and VPP API contract is settled by `ai/doors/system.md`, `ai/rules/user-facing-errors.md`, and `docs/research/vpp-deployment-reference.md` | - | - |

## Implementation Steps

1. **Phase 1: Wiring & Apply-Time Refusal (`internal/plugins/iface/vpp`)**
   - Write failing unit tests (`TestSetMACAddressRefusalIsStructuredOperErr`, `TestSetMACAddressPreservesTransportErrors`) in `internal/plugins/iface/vpp/mac_capability_test.go`.
   - Implement `mac_capability.go` and update `vppBackendImpl.SetMACAddress` in `internal/plugins/iface/vpp/query.go` to keep `details` from `resolveVerifiedLocked`, unwrap `api.VPPApiError` from both `ReceiveReply` and `reply.Retval`, format refusals as `*opererr.Error` (naming interface, VPP device class, MAC, named VPP error, cause, and fix), and preserve transport sentinels (`ErrBackendTimeout`, `ErrBackendNotConnected`).
   - Verify: new tests fail before the change and pass after.
2. **Phase 2: Live Verify-Time Seam (`internal/component/iface` + `internal/plugins/iface/vpp`)**
   - Write failing unit tests (`TestVerifyMACChangeClasses`, `TestVerifyMACChangeThroughCommitView`, `TestReadHeldRefusesUnsupportedVPPMACChange`, `TestApplyConfigMACRefusalRollsBackWithOperErr`).
   - Add optional `MACChangeVerifier` interface to `internal/component/iface/backend.go` and call `cfg.verifyMACChanges(infos, b)` from `ifaceConfig.readHeldFrom` in `internal/component/iface/adopted.go` (skipping non-implementing backends, disabled entries, bond members, absent devices, and unchanged MACs).
   - Implement `(*vppBackendImpl).VerifyMACChange(ifaceName, mac, configPath string) error` in `internal/plugins/iface/vpp/mac_capability.go` (with compile-time assertions for both `*vppBackendImpl` and `*commitView`), inspecting live `SwInterfaceDetails` read-only via `resolveVerifiedLocked`.
   - Verify: scoped `-race` unit tests in `internal/component/iface` and `internal/plugins/iface/vpp` pass, `test/parse/iface-vpp-accepts-ethernet.ci` passes, `./le arch tier check` and `./le plugin boundary check` pass.
3. **Phase 3: Real-VPP Deployment Proof & Docs**
   - Add `internal/plugins/iface/vpp/mac_deployment_integration_linux_test.go` (`//go:build integration && linux && ze_vpp`) proving `TestVPPMACChangeCapabilityDeployment` against `ze-vpp-deployment:latest` (`vpp v26.06-release`) on Linux (`Rex Claude`) for both capable (`Loopback`) and zero-`L2Address` (`local0`, IPIP tunnel) interfaces.
   - Update `docs/guide/vpp.md`, `docs/features/interfaces.md`, and the `sw_interface_set_mac_address` `## Facts` row in `docs/research/vpp-deployment-reference.md` with the verified live VPP v26.06 evidence.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-5 has an implementation at file plus symbol and a passing test |
| Feature completeness | Every user story has a live verify or apply path wired end-to-end with no broken links |
| Correctness | `VerifyMACChange` skips unchanged MACs, bond members, `ErrInterfaceNotFound`, and `ErrBackendNotReady`; `SetMACAddress` unwraps `api.VPPApiError` from both `ReceiveReply` and `reply.Retval` without masking `ErrBackendTimeout`/`ErrBackendNotConnected` |
| Naming | Every refusal names the interface, VPP device class (when known), requested MAC address, cause, and fix command |
| Data flow | `internal/component/iface` never imports `internal/component/vpp` or `internal/plugins/iface/vpp`; `commitView` wraps `VerifyMACChange` |
| Operator errors and doctor codes | Every refusal is an `*opererr.Error` with a runnable fix command on the last line; zero bare `retval=%d` messages remain in `SetMACAddress` |
| Rule: `ai/rules/evidence.md` | Every VPP interface class classified as unsupported in `vppMACChangeUnsupportedReason` is proven to return `UNIMPLEMENTED` on real VPP v26.06 by `TestVPPMACChangeCapabilityDeployment` |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Optional `MACChangeVerifier` seam and `readHeldFrom` integration | `go test -race ./internal/component/iface/... -run 'TestReadHeldRefusesUnsupportedVPPMACChange\|TestApplyConfigMACRefusalRollsBackWithOperErr'` |
| Structured VPP `SetMACAddress` and `VerifyMACChange` implementation | `go test -race -tags ze_vpp ./internal/plugins/iface/vpp/... -run 'TestSetMACAddress\|TestVerifyMACChange'` |
| Offline parse compatibility preserved | `./le test parse/iface-vpp-accepts-ethernet` |
| Real VPP v26.06 deployment proof | `TestVPPMACChangeCapabilityDeployment` PASS on Linux (`Rex Claude`) against `ze-vpp-deployment:latest` |
| Build-tier and plugin boundary hygiene | `./le arch tier check` and `./le plugin boundary check` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Error leakage | Operator errors name interface, device class, MAC address, and VPP error name—never host filesystem paths, socket paths, or internal stack traces |
| Fail closed | A VPP timeout or disconnect during `VerifyMACChange` fails the commit closed through `commitView.MissingAnswer`, never silently succeeds |
| Input validation | Malformed or non-6-byte MAC strings are rejected before any VPP API call in both `VerifyMACChange` and `SetMACAddress` |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read VPP behavior from `TestVPPMACChangeCapabilityDeployment` and `Current Behavior`. If a class differs from A-1 → update `vppMACChangeUnsupportedReason` and A-1 |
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
| Inspect live `SwInterfaceDetails` via an optional `iface.MACChangeVerifier` interface called in `readHeldFrom` | Read `DPDKBinder.savedDrivers` from `parseAndVerifyIfaceSections` with a PCI driver table; or probe `SwInterfaceSetMacAddress` at verify time | Preserves `ze_vpp` compile-tag and process boundaries, works for managed and external VPP and all interface types, keeps offline `ze config validate` working, avoids disturbing live DPDK ports during verify, and avoids an unverified hardcoded PCI table |
| Format both verify-time and apply-time VPP MAC refusals as `*opererr.Error` with `api.VPPApiError` extraction | Keep `fmt.Errorf` strings | Matches `ai/rules/user-facing-errors.md` and the rest of `internal/plugins/iface/vpp` (`bond.go`, `ifacevpp.go`, `verify_lacp.go`) and eliminates bare `retval=%d` errors |

## Known Limitations
- VPP interfaces whose `SwInterfaceDetails` reports a non-zero `L2Address` (for example a DPDK NIC whose driver refuses the change) cannot be distinguished read-only from `SwInterfaceDetails`; they pass verify and fail closed during apply with the structured `*opererr.Error` naming the interface, VPP device class, requested MAC, `UNIMPLEMENTED`, and fix, rolling back the commit cleanly.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced (N-A: plugin scope)
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions with positive outcomes and permitted survivors
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist and Documentation Update Checklist answered Yes/No/N-A

### Goal Gates (MUST pass)
- [ ] AC-1..AC-5 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread (and `TestVPPMACChangeCapabilityDeployment` on Linux/`Rex Claude` against `ze-vpp-deployment:latest`)
- [ ] Feature code integrated (`internal/component/iface`, `internal/plugins/iface/vpp`), not library-only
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
- [ ] Functional `.ci` tests preserved (`test/parse/iface-vpp-accepts-ethernet.ci`)
- [ ] Interop tests (N-A: plugin scope; real VPP v26.06 deployment test proves live dataplane behavior)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-vpp-mac-change-capability.md` only

---

## Implementation Summary

### What Was Implemented
- Added optional `MACChangeVerifier` capability interface (`VerifyMACChange(ifaceName, mac, configPath string) error`) in `internal/component/iface/backend.go` with read-only, skip, and fail-closed transport contracts.
- Added `ifaceConfig.verifyMACChanges` and `ifaceConfig.macConfigPath` in `internal/component/iface/mac_verify.go`, invoked from `ifaceConfig.readHeldFrom` in `internal/component/iface/adopted.go` across `registeredKinds` (including `ethernet` direct/`os-name`/`mac match` bindings and L2 `tunnel` `gretap`/`ip6gretap` under `encapsulation`), skipping non-implementing backends, disabled entries, unbound selectors, absent devices, bond members, and unchanged MACs.
- Implemented `(*vppBackendImpl).VerifyMACChange`, `vppMACChangeUnsupportedReason`, `parseEUI48MAC`, `macChangeRefusal`, `macChangeRefusalCause`, `writeMACSubject`, `macChangeFix`, and `showInterfaceFix` in `internal/plugins/iface/vpp/mac_capability.go`, with compile-time assertions for both `*vppBackendImpl` and `*commitView`.
- Updated `(*vppBackendImpl).SetMACAddress` in `internal/plugins/iface/vpp/query.go` to keep `details` from `resolveVerifiedLocked`, validate 6-octet EUI-48 MAC input via `parseEUI48MAC`, unwrap `api.VPPApiError` from both `ReceiveReply` errors and non-zero `reply.Retval` into structured `*opererr.Error` refusals naming interface, VPP device class, requested MAC, named VPP error cause, and runnable inspection command, while preserving `ErrBackendTimeout` and `ErrBackendNotConnected`.
- Added unit tests in `internal/component/iface/mac_verify_test.go` and `internal/plugins/iface/vpp/mac_capability_test.go`, plus the real VPP v26.06 deployment integration test `TestVPPMACChangeCapabilityDeployment` in `internal/plugins/iface/vpp/mac_deployment_integration_linux_test.go`.

### Bugs Found/Fixed
- In commit `33a3429089`, tightened `TestVPPMACChangeCapabilityDeployment` (`internal/plugins/iface/vpp/mac_deployment_integration_linux_test.go`) to assert exact `api.UNIMPLEMENTED.Error()` (`VPPApiError: Unimplemented (-9)`) and `(VPP local)` device class on `local0` after observing real VPP v26.06 output on `ze-vpp-deployment:latest`.

### Documentation Updates
- `docs/features/interfaces.md` (commit `269f9cfb02`): updated backend capability table (`SetMACAddress`, optional `MACChangeVerifier`) and added live VPP verify/apply MAC capability paragraph with source anchors `internal/component/iface/backend.go -- MACChangeVerifier`, `internal/component/iface/mac_verify.go -- verifyMACChanges`, and `internal/plugins/iface/vpp/mac_capability.go -- VerifyMACChange, macChangeRefusal`.
- `docs/guide/vpp.md` (commit `269f9cfb02`): updated `vpp-4` status row and source anchors (`internal/component/iface/mac_verify.go -- verifyMACChanges`, `internal/plugins/iface/vpp/mac_capability.go -- VerifyMACChange, macChangeRefusal`).
- `docs/research/vpp-deployment-reference.md` (Commit A): upgraded the `sw_interface_set_mac_address` row in `## Facts` with live VPP v26.06 measurement evidence from `TestVPPMACChangeCapabilityDeployment` at commit `33a3429089`.
- `features/interfaces.md` (Commit A): renewed `Doc review` for the `docs/features/interfaces.md` additions and verified `docs/guide/pppoe.md`.
- `website/changes/fragments/vpp-mac-change-capability.md` (Commit A): added operator-facing news fragment naming `feature: interfaces`, `pages: docs/features/interfaces.md, docs/guide/vpp.md, docs/research/vpp-deployment-reference.md`, and `checked: docs/guide/pppoe.md, website/compare/nos/interfaces.md`.
- `./le doc check all`: zero source-anchor, hierarchy, coverage, or digest errors in any file touched by this spec (only unrelated pre-existing/sandbox issues on `../wiki`, `../gh-pages`, `listen_override.go`, and 2 unrelated journal capture lines).
- Wiki pages behind until next wiki sync: any wiki pages synced from `docs/features/interfaces.md` and `docs/guide/vpp.md` (confirmed by main thread via `./le doc pages list spec vpp-mac-change-capability` outside sandbox).

### Deviations from Plan
- None. Every phase, interface, test name, and documentation update followed the approved rework design in `866184406e`.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | First run of `TestVPPMACChangeCapabilityDeployment` asserted uppercase `"UNIMPLEMENTED"` and left `local0` device class unchecked | GoVPP `api.UNIMPLEMENTED.Error()` renders `VPPApiError: Unimplemented (-9)` and VPP v26.06 reports `InterfaceDevType="local"` (`(VPP local)`) on `local0` | Live run against `ze-vpp-deployment:latest` on Linux (`Rex Claude`) | Updated `assertMACApplyUnimplemented` to match `api.UNIMPLEMENTED.Error()` and asserted `(VPP local)` on `local0` in commit `33a3429089`, then re-ran to PASS (5.78s) |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Refuse MAC changes at live commit verify on zero-`L2Address` VPP interfaces with structured `*opererr.Error` and `delete ... mac address` fix | Done | `internal/component/iface/backend.go` (`MACChangeVerifier`), `internal/component/iface/adopted.go` (`readHeldFrom`), `internal/component/iface/mac_verify.go` (`verifyMACChanges`, `macConfigPath`), `internal/plugins/iface/vpp/mac_capability.go` (`VerifyMACChange`, `vppMACChangeUnsupportedReason`) | Walks `registeredKinds`; strictly read-only via `commitView` |
| Format apply-time VPP `SetMACAddress` refusals as structured `*opererr.Error` with named VPP API error, device class, MAC, cause, and fix | Done | `internal/plugins/iface/vpp/query.go` (`SetMACAddress`), `internal/plugins/iface/vpp/mac_capability.go` (`parseEUI48MAC`, `macChangeRefusal`, `macChangeRefusalCause`) | Handles both `ReceiveReply` errors and `reply.Retval != 0`; zero bare `retval=%d` messages remain |
| Preserve capable VPP L2 interfaces, kernel backend, and offline `ze config validate` | Done | `internal/component/iface/mac_verify.go` (`verifyMACChanges`), `internal/plugins/iface/vpp/mac_capability.go` (`vppMACChangeUnsupportedReason`), `test/parse/iface-vpp-accepts-ethernet.ci` | Proven by unit, parse `.ci`, and real VPP v26.06 deployment tests |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestReadHeldRefusesUnsupportedVPPMACChange`, `TestVerifyMACChangeClasses`, `TestVPPMACChangeCapabilityDeployment` | Direct, `os-name`, `mac match`, L2 tunnel `gretap`, `local0`, `ipip0`, `wg0`, `gre0` verified |
| AC-2 | Done | `TestVerifyMACChangeClasses`, `TestSetMACAddressRefusalIsStructuredOperErr/boundary_inputs/valid_6-byte_MAC`, `TestVPPMACChangeCapabilityDeployment` | Loopback `dum0` accepted and persisted `02:aa:bb:cc:dd:ee` on real VPP v26.06 |
| AC-3 | Done | `TestSetMACAddressRefusalIsStructuredOperErr`, `TestSetMACAddressPreservesTransportErrors`, `TestVPPMACChangeCapabilityDeployment` | Covers `ReceiveReply` and `reply.Retval`, `UNIMPLEMENTED`, `INVALID_SW_IF_INDEX`, unknown class, EUI-48 boundaries, and transport sentinel preservation |
| AC-4 | Done | `TestReadHeldRefusesUnsupportedVPPMACChange`, `TestApplyConfigMACRefusalRollsBackWithOperErr` | Zero `SetMACAddress` on verify refusal; full journal rollback and immediate corrected commit on apply refusal |
| AC-5 | Done | `TestReadHeldRefusesUnsupportedVPPMACChange/no-op_on_backend_without_MACChangeVerifier`, `test/parse/iface-vpp-accepts-ethernet.ci` | Non-implementing backends skip verify; offline validation passes |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestSetMACAddressRefusalIsStructuredOperErr` | Done | `internal/plugins/iface/vpp/mac_capability_test.go` | PASS (`-race`) |
| `TestSetMACAddressPreservesTransportErrors` | Done | `internal/plugins/iface/vpp/mac_capability_test.go` | PASS (`-race`) |
| `TestVerifyMACChangeClasses` | Done | `internal/plugins/iface/vpp/mac_capability_test.go` | PASS (`-race`) |
| `TestVerifyMACChangeThroughCommitView` | Done | `internal/plugins/iface/vpp/mac_capability_test.go` | PASS (`-race`) |
| `TestReadHeldRefusesUnsupportedVPPMACChange` | Done | `internal/component/iface/mac_verify_test.go` | PASS (`-race`) |
| `TestApplyConfigMACRefusalRollsBackWithOperErr` | Done | `internal/component/iface/mac_verify_test.go` | PASS (`-race`) |
| `TestVPPMACChangeCapabilityDeployment` | Done | `internal/plugins/iface/vpp/mac_deployment_integration_linux_test.go` | PASS (`-race`, 5.78s on Linux `Rex Claude` against `ze-vpp-deployment:latest`) |
| `iface-vpp-accepts-ethernet.ci` | Done | `test/parse/iface-vpp-accepts-ethernet.ci` | PASS (`306/624 PASS iface-vpp-accepts-ethernet`) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/iface/backend.go` | Done | Added optional `MACChangeVerifier` interface (`269f9cfb02`) |
| `internal/component/iface/adopted.go` | Done | Wired `cfg.verifyMACChanges(infos, b)` in `readHeldFrom` (`269f9cfb02`) |
| `internal/component/iface/mac_verify.go` | Done | Added `verifyMACChanges` and `macConfigPath` (`269f9cfb02`) |
| `internal/component/iface/mac_verify_test.go` | Done | Added live verify and rollback unit tests (`269f9cfb02`) |
| `internal/plugins/iface/vpp/query.go` | Done | Upgraded `SetMACAddress` refusal handling (`269f9cfb02`) |
| `internal/plugins/iface/vpp/mac_capability.go` | Done | Added `VerifyMACChange` and refusal formatters (`269f9cfb02`) |
| `internal/plugins/iface/vpp/mac_capability_test.go` | Done | Added VPP MAC verify/apply/transport unit tests (`269f9cfb02`) |
| `internal/plugins/iface/vpp/mac_deployment_integration_linux_test.go` | Done | Added real VPP v26.06 deployment test (`269f9cfb02`, `33a3429089`) |
| `docs/features/interfaces.md` | Done | Updated backend table and VPP MAC capability docs (`269f9cfb02`) |
| `docs/guide/vpp.md` | Done | Updated `vpp-4` status and source anchors (`269f9cfb02`) |
| `docs/research/vpp-deployment-reference.md` | Done | Upgraded `sw_interface_set_mac_address` Facts row (Commit A) |
| `features/interfaces.md` | Done | Renewed `Doc review` for `docs/features/interfaces.md` (Commit A) |
| `website/changes/fragments/vpp-mac-change-capability.md` | Done | Operator news fragment with `checked` pages (Commit A) |

### Audit Summary
- **Total items:** 29 (3 Task requirements, 5 ACs, 8 tests, 13 files)
- **Done:** 29
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Refuse MAC address changes at live commit verify on zero-`L2Address` VPP interfaces with interface, VPP device class, MAC, cause, and exact `delete ... mac address` fix before apply mutates any interface | Unit + real-VPP deployment integration test | `TestReadHeldRefusesUnsupportedVPPMACChange` (PASS, `-race`, 2.017s) proves zero `SetMACAddress` calls on verify refusal across `registeredKinds` and exact logical `delete <configPath> mac address` fix; `TestVPPMACChangeCapabilityDeployment` (PASS, `-race`, 5.78s on `ze-vpp-deployment:latest` v26.06-release at `33a3429089`) proves `VerifyMACChange` refuses `local0` (`(VPP local)`) and `ipip0` (`(VPP IPIP tunnel device)`) |
| Format every apply-time VPP `SetMACAddress` refusal as structured `*opererr.Error` with interface, VPP device class, MAC, named VPP error cause, and runnable fix (never bare `retval`) while preserving rollback and capable L2 interfaces | Unit + real-VPP deployment integration test + parse `.ci` | `TestSetMACAddressRefusalIsStructuredOperErr`, `TestSetMACAddressPreservesTransportErrors`, `TestVerifyMACChangeClasses`, `TestVerifyMACChangeThroughCommitView` (PASS, `-race`, 1.718s); `TestApplyConfigMACRefusalRollsBackWithOperErr` (PASS, `-race`, 2.017s); `TestVPPMACChangeCapabilityDeployment` (PASS, 5.78s: `dum0` loopback persisted `02:aa:bb:cc:dd:ee`; `local0` and `ipip0` returned `VPPApiError: Unimplemented (-9)` wrapped in `*opererr.Error`); `./le test functional parse` (`306/624 PASS iface-vpp-accepts-ethernet`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None — every in-scope requirement and test of this spec is implemented and verified | - | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/vpp-mac-change-capability-866cf3d0-3c39-4a08-998f-9ce07908a2ab.md` |
| `./le spec review check` | `review_gate: OK (8 code files, clean, hashes match tmp/review/vpp-mac-change-capability-866cf3d0-3c39-4a08-998f-9ce07908a2ab.md)` |
| Rounds | 1 |
| Reviewer lenses used | logic+wiring+edge-cases, security+style+opererr (all 7 `ze-go-style.md` checks + `./le go style check` OK), spec-completeness+design-docs+docs (`./le spec design check` ready to present) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none | - | Run 1 clean: 0 BLOCKER, 0 ISSUE, 0 NOTE across all 8 Go files (`269f9cfb02`, `33a3429089`), docs, feature declaration, news fragment, and spec | - | - |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/iface/mac_verify.go` | Yes | `-rw-r--r--@ 1 thomas staff 2539 27 Dec 09:10 internal/component/iface/mac_verify.go` |
| `internal/component/iface/mac_verify_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 11787 27 Dec 09:12 internal/component/iface/mac_verify_test.go` |
| `internal/plugins/iface/vpp/mac_capability.go` | Yes | `-rw-r--r--@ 1 thomas staff 5919 27 Dec 09:04 internal/plugins/iface/vpp/mac_capability.go` |
| `internal/plugins/iface/vpp/mac_capability_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 22252 27 Dec 09:07 internal/plugins/iface/vpp/mac_capability_test.go` |
| `internal/plugins/iface/vpp/mac_deployment_integration_linux_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 10790 27 Dec 09:35 internal/plugins/iface/vpp/mac_deployment_integration_linux_test.go` |
| `test/parse/iface-vpp-accepts-ethernet.ci` | Yes | `-rw-r--r--@ 1 thomas staff 642 2 Jun 2026 test/parse/iface-vpp-accepts-ethernet.ci` |
| `docs/features/interfaces.md`, `docs/guide/vpp.md`, `docs/research/vpp-deployment-reference.md`, `features/interfaces.md`, `website/changes/fragments/vpp-mac-change-capability.md` | Yes | `ls -l` verified all five pages present (181818, 91422, 132551, 20737, 1656 bytes) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Live verify refuses zero-`L2Address` VPP interfaces across `registeredKinds` with `*opererr.Error` and `delete <configPath> mac address` | `ifaceConfig.verifyMACChanges` (`internal/component/iface/mac_verify.go`), `vppBackendImpl.VerifyMACChange` (`internal/plugins/iface/vpp/mac_capability.go`); `TestReadHeldRefusesUnsupportedVPPMACChange`, `TestVerifyMACChangeClasses`, `TestVPPMACChangeCapabilityDeployment` PASS |
| AC-2 | Capable VPP L2 interfaces pass verify and persist configured MAC | `vppMACChangeUnsupportedReason` (`internal/plugins/iface/vpp/mac_capability.go`) returns `""` on non-zero `L2Address`; `TestVerifyMACChangeClasses` and `TestVPPMACChangeCapabilityDeployment` (`dum0` -> `02:aa:bb:cc:dd:ee`) PASS |
| AC-3 | Apply-time `SetMACAddress` refusals unwrap `api.VPPApiError` into `*opererr.Error` and preserve transport sentinels | `vppBackendImpl.SetMACAddress` (`internal/plugins/iface/vpp/query.go`) + `macChangeRefusal` (`internal/plugins/iface/vpp/mac_capability.go`); `TestSetMACAddressRefusalIsStructuredOperErr`, `TestSetMACAddressPreservesTransportErrors`, `TestVPPMACChangeCapabilityDeployment` PASS |
| AC-4 | Verify refusal issues zero mutations; apply refusal rolls back journal and allows immediate corrected commit | `TestReadHeldRefusesUnsupportedVPPMACChange` (`assert.Empty(t, fb.macSet)`), `TestApplyConfigMACRefusalRollsBackWithOperErr` PASS |
| AC-5 | Non-`MACChangeVerifier` backends and offline `ze config validate` unaffected | `TestReadHeldRefusesUnsupportedVPPMACChange/no-op_on_backend_without_MACChangeVerifier` PASS; `./le test functional parse` (`306/624 PASS iface-vpp-accepts-ethernet`); `./le arch tier check && ./le plugin boundary check` OK |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Offline `ze config validate` with `interface { backend vpp; ethernet eth0 { mac { address 02:00:00:00:00:02; } } }` | `test/parse/iface-vpp-accepts-ethernet.ci` | Read file in full (`cmd=foreground:seq=1:exec=ze config validate -:stdin=config`, `expect=exit:code=0`, `expect=stdout:contains=configuration valid`); verified PASS (`306/624`) |
| Live commit verify (`readHeld` -> `verifyMACChanges` -> `commitView` -> `VerifyMACChange`) and real VPP v26.06 `SetMACAddress` | Go integration test `TestVPPMACChangeCapabilityDeployment` (`internal/plugins/iface/vpp/mac_deployment_integration_linux_test.go`) + `TestReadHeldRefusesUnsupportedVPPMACChange` | Verified PASS (`5.78s` on `ze-vpp-deployment:latest` at `33a3429089`, `2.017s` unit `-race`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestVPPMACChangeCapabilityDeployment` PASS (5.78s) on `ze-vpp-deployment:latest` (`vpp v26.06-release`) at `33a3429089`: `dum0` loopback accepted and read back `02:aa:bb:cc:dd:ee`; `local0` (`(VPP local)`) and `ipip0` (`(VPP IPIP tunnel device)`) returned `VPPApiError: Unimplemented (-9)` |
| A-2 | confirmed | Compile-time assertion `_ iface.MACChangeVerifier = (*commitView)(nil)` in `internal/plugins/iface/vpp/mac_capability.go` and `TestVerifyMACChangeThroughCommitView` PASS (`-race`) |
| A-3 | confirmed | `TestReadHeldRefusesUnsupportedVPPMACChange` and `TestVerifyMACChangeClasses` PASS (`-race`) proving skips for unchanged MAC, disabled entry, bond member, absent device, and `ErrBackendNotReady` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/features/interfaces.md` backend table and VPP MAC capability paragraph | Verified against `internal/component/iface/backend.go` (`MACChangeVerifier`), `internal/component/iface/mac_verify.go` (`verifyMACChanges`), `internal/plugins/iface/vpp/mac_capability.go` (`VerifyMACChange`, `macChangeRefusal`), and `internal/plugins/iface/vpp/query.go` (`SetMACAddress`); zero source-anchor errors in `./le doc check all` | Yes |
| `docs/guide/vpp.md` (`vpp-4` status row) and `docs/research/vpp-deployment-reference.md` (`## Facts` row) | Verified against `mac_capability.go`, `mac_verify.go`, and `TestVPPMACChangeCapabilityDeployment` PASS output at `33a3429089`; `./le spec design check` returned `ready to present` | Yes |
| `features/interfaces.md`, `docs/guide/pppoe.md`, `website/compare/nos/interfaces.md`, `website/changes/fragments/vpp-mac-change-capability.md` | Renewed `Doc review` in `features/interfaces.md`; read `docs/guide/pppoe.md` and `website/compare/nos/interfaces.md` in full (zero contradictions); `git grep -in "mac address\|SetMACAddress" -- website/ docs/comparison.md ':!website/changes/' ':!website/blog/'` confirmed no other website/comparison page affected | Yes |
