# Spec: ipsec-dataplane-selector

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | config |
| Priority | P3 |
| Subsystem | ipsec |
| Release reason | Post-release feature making VPP IPsec operator-selectable through the unified `kernel`/`vpp` data-plane selector pattern (`docs/architecture/core-design.md`, 2026-11-23 rulings). First release ships the Linux kernel dataplane only; VPP remains post-release (`ai/META-DECISIONS.md`). All three VPP IPsec prerequisites (`spec-ipsec-vpp-policy-interface` `e24a067fea`, `spec-ipsec-vpp-dual-form-proof` `19c98bc703`, and `spec-ipsec-vpp-dataplane-readback` `e5f4203c4b`) are closed with live VPP v26.06 evidence. |
| RFC gaps | - |
| Depends | spec-ipsec-vpp-policy-interface (closed e24a067fea); spec-ipsec-vpp-dual-form-proof (closed 19c98bc703); spec-ipsec-vpp-dataplane-readback (closed e5f4203c4b) |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**An operator cannot choose which IPsec dataplane backend Ze programs. Add the
`vpn ipsec backend` YANG leaf following Ze's unified `kernel`/`vpp` data-plane
selector contract, rename the `"xfrm"` backend registration to `"kernel"`, wire
`ike` onto `DataPlaneSelector` and `ConfigNeeds`, and enforce backend-specific
validation at `ze config validate`, commit, reload, and startup.**

Today two production IPsec dataplane backends are compiled into a default
`ze_vpp` build (`"xfrm"` in `internal/component/ike/dataplane/register.go` and
`"vpp"` in `register_vpp.go`), alongside test-only backends (`"noop"` and
`zetest`-only `"recording*"`). Nothing an operator writes reaches
`dataplane.Load`: `ze-ipsec-conf.yang` has no `backend` leaf, `ikeDataplaneName`
hardcodes `"xfrm"` unless the private test override `ze.test.ike.dataplane` is
set, `ike` registers a kernel-only fixed-plane `DataPlaneFeatures` entry so
`interface backend vpp` always refuses `vpn ipsec`, and `kernelcap.IPsecInUse`
probes Linux XFRM kernel symbols unconditionally for any configured IPsec peer.

All three VPP IPsec prerequisites are now closed with live patched VPP v26.06
evidence:
- `spec-ipsec-vpp-policy-interface` (closed `e24a067fea`): WAN policy-interface
  SPD binding, rekey cleanup, inbound cleartext enforcement, and L4 port
  matching on VPP (patches 0106 and 0109).
- `spec-ipsec-vpp-dual-form-proof` (closed `19c98bc703`): live VPP v26.06 ESP
  decryption proof demonstrating bare ESP and UDP-4500 ESP decrypting on one
  inbound SA with cross-form anti-replay enforcement.
- `spec-ipsec-vpp-dataplane-readback` (closed `e5f4203c4b`): live VPP v26.06
  `ListSAs` (with `/net/ipsec/sa` counters) and `ListPolicies` readback.

This spec wires operator selection of `vpn ipsec backend` (`kernel` default,
`vpp` under `ze_vpp`) into Ze's existing data-plane selector, optional-provider
config-need, startup exclusion, reload backend-switching, offline/online
verification, doctor, and kernel-capability machinery.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform registration, compile-tag (`ze_vpp`), and exact-or-reject boundaries
  → Constraint: always-on code MUST NOT import `ze_vpp`-gated packages; `vpp` registers from its own `init()` under `//go:build ze_vpp`, and `config` discovers `ike`'s selector and config need through `registry` with zero hardcoded component names.
- [ ] `docs/architecture/core-design.md` (`## Design decisions`, 2026-11-23, 2026-11-26, 2026-11-29, 2026-12-24) - plane naming (`kernel`/`vpp`), unified data-plane compatibility verdict, and start-time exclusion
  → Decision: every data-plane selector names the plane (`kernel` or `vpp`), never an implementation name (`xfrm`, `netlink`, `nft`, `tc`), with default `kernel` and no alias or fallback for retired names.
  → Constraint: commit, reload, and `ze config validate` refuse cross-plane mismatches by one verdict; daemon start leaves non-essential mismatched `vpn` off in memory and reports `doctor-dataplane-mismatch` with its fix, while unknown/retired backend names and unmet `ConfigNeeds` remain hard refusals.
- [ ] `docs/architecture/ike/ipsec-3-data-model.md` - typed `IPsecConfig` model, parser, and equality checks
  → Constraint: `IPsecConfig` parses from `config.Tree` via tree walking; `EmptyConfig()` initializes safe neutral values; reload compares full configuration state rather than an incomplete field list.
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` - `ike` plugin registration (`RunsInProcessOnly`), `OnConfigure` / `OnConfigVerify` / `OnConfigApply` / `OnConfigRollback`, Stage 1 abort inertness
  → Constraint: `runEngine` must not load a dataplane before Stage 2 (`OnConfigure` / `OnConfigApply`), and a refused reload must roll back without stranding live tunnels or SPD entries.
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - `Dataplane` registry (`Register`, `Load`, `GetOrLoad`), VPP policy interface, catch-all, SA options, and volume-lifetime verification
  → Constraint: VPP requires `vpn ipsec interface`, refuses `unmatched discard`, refuses `icmp-error-check true` and `df-bit set`, and refuses non-zero `life-bytes` / `life-packets`.
- [ ] `docs/architecture/ike/ipsec-dataplane-inspection.md` - `show vpn ipsec dataplane` readback and `net.ipv4.ip_no_pmtu_disc` kernel-only doctor check
  → Constraint: `ipsec-no-pmtu-disc` applies only when the Linux kernel XFRM dataplane is selected, never on VPP or `noop`.
- [ ] `docs/architecture/config/yang-config-design.md` - YANG leaf schema rules, `ze:help` + distinct `description`, and `ze:backend` / selector discovery
  → Constraint: follow the exact `type string; default "kernel";` leaf shape used by `interface backend`, `firewall backend`, and `traffic control backend`.
- [ ] `docs/architecture/doctor-and-health-checks.md` - kernel capability tier (`kernelcap`) and `doctor-dataplane-mismatch`
  → Constraint: Linux XFRM kernel capability probes (`CONFIG_XFRM_USER`, `CONFIG_XFRM_MIGRATE`, `CONFIG_INET_ESP`, `CONFIG_INET6_ESP`, transforms) must not fire when `vpn ipsec backend` selects a non-kernel backend.
- [ ] `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md` - OSPFv3 RFC 4552 shared dataplane caller (`defaultDataplaneSource`)
  → Constraint: OSPFv3 manual IPsec is Linux-only and loads the kernel XFRM backend via `dataplane.GetOrLoad("kernel")` while preserving its `link.Type == "xfrm"` kernel device check.
- [ ] `ai/rules/config.md`, `ai/patterns/config-option.md`, `ai/rules/user-facing-errors.md` - YANG leaf conventions and `opererr` error formatting
  → Constraint: every refusal names the offending setting, why it matters, and the exact fix command on its own last line.

**Key insights:**
- All three sibling data-plane selectors (`interface backend`, `firewall backend`, `traffic control backend`) use `type string; default "kernel";` in YANG plus `OptionalDependencies: ["vpp"]`, `ConfigNeeds`, and `DataPlaneSelector` in their plugin `init()` registration.
- `dataplane.RegisteredBackends()` MUST list only production backends (`["kernel"]` in `!ze_vpp`, `["kernel", "vpp"]` in `ze_vpp`), never `"noop"` or `zetest` `"recording*"` test fixtures; otherwise `zetest` builds would accept `vpn ipsec backend noop` and pollute error messages and generated docs.
- `ike`'s `DataPlaneSelector.Roots` MUST equal `ConfigRoots` (`[]string{configRootVPN}`), matching `iface`, `firewall`, and `traffic`, so `excludeDataPlaneMismatches` cleanly removes the `vpn` container at startup and prevents `ike` from auto-loading on a cross-plane mismatch.
- `test/parse/ipsec-dscp-map.ci` explicitly validates `dscp-map 63` offline under default `kernel` (testing the backend-specific `dscp-map 46` refusal online in `test/ipsec/ipsec-dscp-map-linux-refused.ci`), so kernel offline verification keeps its existing DSCP behavior while VPP registers its static offline/cross-switch capability checks (`RequiresPolicyInterface`, `CatchAllUnavailable`, `SACountersUnavailable`, `SAOptionsCheck`).

## Current Behavior

**Source files read:** (2026-12-27)
- [ ] `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang` - `container vpn { container ipsec { ... } }` has no `backend` leaf.
- [ ] `internal/component/ike/ipsec/types.go` and `config.go` - `IPsecConfig` has no `Backend` field; `EmptyConfig()` sets neutral defaults.
- [ ] `internal/component/ike/dataplane/dataplane.go`, `register.go`, `register_vpp.go`, `noop.go`, `recording_zetest.go`, `register_recording_zetest.go`, `recording_espform_retained_zetest.go` - registers `"xfrm"` and `"noop"` in `register.go`, `"vpp"` + `MarkPolicyInterfaceRequired("vpp")` in `register_vpp.go`, and four `"recording*"` backends in `zetest` builds; has no `RegisteredBackends()` or production-backend separation.
- [ ] `internal/component/ike/engine/register.go` - `ike` registers kernel-only `DataPlaneFeatures` (`ConfigPath: "vpn ipsec"`, `Planes: ["kernel"]`) with no `OptionalDependencies`, `ConfigNeeds`, or `DataPlaneSelector`. In `runEngine`, `ensureInitialized()` calls `dataplane.Load(ikeDataplaneName())` BEFORE `OnConfigure` parses `sections`.
- [ ] `internal/component/ike/engine/testport.go` - `ikeDataplaneName()` returns `ze.test.ike.dataplane` when set, otherwise hardcoded `"xfrm"`.
- [ ] `internal/component/ike/engine/config.go` and `config_verify_commit.go` - offline `validateIPsecSections` checks `dataplane.BackendRequiresPolicyInterface(ikeDataplaneName())` when `dataplane.Get() == nil`; online `verifyIPsecCommit` checks `verifyPolicyInterface`, `verifyUnmatchedEnforceable`, `verifyPeerSAOptions`, `verifyVolumeLifetimes`, and `verifyForwardBypass` against the already-loaded `dataplane.GetNamed()`.
- [ ] `internal/component/ike/engine/apply.go` - `ikeEngineState.applyConfig` assumes one loaded dataplane for the lifetime of `runEngine`; `shutdown` tears down peers, listeners, and SPD cleanly via `stopAllPeers`, `closeAllListeners`, and `releaseSPD`.
- [ ] `internal/component/ike/engine/doctor_pmtu_disc.go` - skips when `ikeDataplaneName() != "xfrm"`.
- [ ] `internal/component/ike/engine/kernelcap_linux.go`, `internal/component/ike/dataplane/kernelcap_linux.go`, `internal/component/kernelcap/predicate.go` - `kernelcap.IPsecInUse` returns `true` for any `vpn ipsec` peer or `remote-access` block without checking `vpn ipsec backend`.
- [ ] `internal/component/config/dataplane_verdict.go`, `dataplane_start_exclude.go`, `optional_provider.go`, `backend_gate.go` - dynamically discover every registered `DataPlaneSelector` and `ConfigNeed` from `registry.AllWithoutYANG()`, enforcing unknown-backend refusals, unmet `ConfigNeed` build-tag refusals, cross-plane mismatch refusals, and startup exclusion.
- [ ] `internal/component/firewall/register.go`, `backend.go`, `engine.go`; `internal/component/traffic/register.go`, `backend.go`; `internal/component/iface/register.go`, `backend.go` - reference implementations of `DataPlaneSelector`, `ConfigNeeds`, `RegisteredBackends()`, and live reload backend switching.
- [ ] `internal/plugins/ospf/ipsec_install.go` - `defaultDataplaneSource` calls `dataplane.GetOrLoad("xfrm")`; `ipsecXFRMDevice` checks `link.Type == "xfrm"`.
- [ ] `test/parse/dataplane-vpp-refuses-ipsec.ci` and `test/plugin/dataplane-vpp-ipsec-refuses-start.ci` - assert the old fixed-plane kernel-only refusal wording (`XFRM`, `set interface backend kernel`) for `vpn ipsec` under `interface backend vpp`.
- [ ] 17 Linux integration test files (`15` in `internal/component/ike/engine/`, `2` in `internal/plugins/ospf/`) plus `dataplane_test.go`, `testport_test.go`, and `rfc4301_volume_lifetime_test.go` - pass `"xfrm"` to `dataplane.Load` / `GetOrLoad` / `verifyVolumeLifetimes`.

**Behavior to preserve:**
- Default IPsec backend when `vpn ipsec backend` is omitted remains Linux kernel XFRM (now named `"kernel"`), preserving zero-config backwards compatibility for every existing IPsec configuration that omits `backend`.
- `ze.test.ike.dataplane` stays `Private: true` and outranks `cfg.Backend` whenever set, keeping every unprivileged `noop` and `recording*` functional test working unchanged.
- Stage 1 abort inertness in `runEngine` (`TestRunIKEEngineInertOnStage1Abort`) stays intact: zero `dataplane.Load` calls before Stage 2 (`OnConfigure` / `OnConfigApply`).
- `test/parse/ipsec-dscp-map.ci` stays green: offline `ze config validate` continues accepting `dscp-map copy`, `0`, and `63` on tunnel-mode peers under default `kernel` while online commit refuses unsupported Linux DSCP values via `verifyPeerSAOptions`.
- OSPFv3 RFC 4552 manual IPsec stays Linux kernel XFRM (`dataplane.GetOrLoad("kernel")`), and its XFRM-interface refusal keeps checking netlink `link.Type == "xfrm"`.
- `interface xfrm` (Linux XFRM interface kind) and its `ze:backend "kernel"` annotation are completely untouched.

**Behavior to change:**
- Add `leaf backend` (`type string; default "kernel";`) under `vpn ipsec` in `ze-ipsec-conf.yang` and parse it into `IPsecConfig.Backend`.
- Rename `"xfrm"` backend registration to `"kernel"` in `dataplane`, separate production backends (`RegisteredBackends()` -> `["kernel"]` or `["kernel", "vpp"]`) from test-only backends (`"noop"`, `"recording*"`), and register pure static backend capability metadata for offline/cross-switch verification.
- Replace `ike`'s fixed-plane `DataPlaneFeatures` with `OptionalDependencies: ["vpp"]`, `ConfigNeeds`, and `DataPlaneSelector` (`LeafPath: "/vpn/ipsec/backend"`, `Roots: ["vpn"]`, `RegisteredBackends: dataplane.RegisteredBackends`).
- Load the resolved backend (`ikeDataplaneNameFor(cfg)`) after parsing `cfg` in `OnConfigure`, and support clean live backend switching (with rollback on failure) in `OnConfigApply` / `OnConfigRollback`.
- Make `validateIPsecSections`, `verifyIPsecCommit`, `doctor_pmtu_disc.go`, and `kernelcap.IPsecInUse` respect `cfg.Backend` (with `ze.test.ike.dataplane` override where applicable).
- Update `test/parse/dataplane-vpp-refuses-ipsec.ci`, `test/plugin/dataplane-vpp-ipsec-refuses-start.ci`, and `"xfrm"` backend-name test calls (using blinded `ze-test-judge` approval for RFC-tagged and contract-updated tests).

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Unified data-plane selector & verdict | `internal/component/config/dataplane_verdict.go` (`evaluateDataPlaneVerdict`, `evaluateSecondarySelectors`, `unknownBackendFinding`); `internal/component/plugin/registry/dataplane_decl.go` (`DataPlaneSelector`) | Discovers primary (`interface backend`) and secondary (`firewall backend`, `traffic control backend`) selectors from `registry`, validates values against `RegisteredBackends()`, refuses unknown/retired values with schema-derived fix, and enforces cross-plane consistency against `interface backend`. | Extends by registering `ike`'s `DataPlaneSelector` (`LeafPath: "/vpn/ipsec/backend"`, `Roots: ["vpn"]`, `RegisteredBackends: dataplane.RegisteredBackends`) and deleting `ike`'s fixed-plane `DataPlaneFeatures`. Zero changes needed inside `internal/component/config/`. |
| Optional-provider config needs | `internal/component/config/optional_provider.go` (`refuseAbsentOptionalProviders`, `ConfigNeedHolds`); `internal/component/plugin/registry` (`ConfigNeed`, `OptionalDependencies`) | Refuses configs selecting a provider absent from the running build (naming the `ze_vpp` build tag and exact fix) and orders provider startup ahead of consumers when present. | Extends by declaring `OptionalDependencies: ["vpp"]` and `ConfigNeeds: [{Path: ["vpn", "ipsec", "backend"], Value: "vpp", Providers: ["vpp"]}]` on `ike`, matching `iface`, `firewall`, and `traffic`. |
| Start-time data-plane mismatch exclusion | `internal/component/config/dataplane_start_exclude.go` (`excludeDataPlaneMismatches`) | Leaves non-`HoldsBoot` mismatched secondary selectors off in memory at `ze start` (pruning `Roots` and stripping the plugin) and reports `doctor-dataplane-mismatch`, while keeping unknown/retired backend names and unmet `ConfigNeeds` as hard refusals. | Extends automatically once `ike` declares `DataPlaneSelector` with `Roots: ["vpn"]` and `HoldsBoot: false`. |
| IPsec dataplane registry & policy-interface metadata | `internal/component/ike/dataplane/dataplane.go` (`Register`, `Load`, `GetOrLoad`, `MarkPolicyInterfaceRequired`, `BackendRequiresPolicyInterface`) | Registers IPsec dataplane factories (`"xfrm"`, `"vpp"`, `"noop"`, `"recording*"`) and records which backends require `vpn ipsec interface` for offline validation. | Extends: renames `"xfrm"` to `"kernel"`, adds `RegisterProduction` + `RegisteredBackends()` (production backends only, sorted), and extends per-backend static metadata (`BackendCapabilities`) so offline validate and cross-backend reload verify VPP limits without a central switch. |
| Private test dataplane override | `internal/component/ike/engine/testport.go` (`envKeyIKEDataplane`, `ikeDataplaneName`) | Reads private env var `ze.test.ike.dataplane` (e.g. `noop`, `recording*`) and falls back to `"xfrm"`. | Extends into `ikeDataplaneNameFor(cfg *ipsec.IPsecConfig)`: returns `ze.test.ike.dataplane` when set, else `cfg.Backend` when non-empty, else `"kernel"`. |
| Live backend reload switching | `internal/component/firewall/engine.go` (`LoadBackend` reload + rollback), `internal/component/traffic/register.go` (`replaceBackend` reload + rollback) | Tears down or swaps the active backend when a reload changes `backend`, restoring the previous backend on failure or transaction rollback. | Extends the same pattern to `ike` (`runEngine` / `ikeConfigStaging` / `applyConfig`): stops peers, releases old SPD, closes old backend, loads new backend, and restores previous backend on failure/rollback. |
| Kernel capability enrolment & `InUse` predicates | `internal/component/kernelcap/predicate.go` (`IPsecInUse`, `MPLSInUse`, `SRv6InUse`); `internal/component/ike/engine/kernelcap_linux.go`; `internal/component/ike/dataplane/kernelcap_linux.go` | Gates Linux kernel capability checks (`CONFIG_XFRM_USER`, `CONFIG_XFRM_MIGRATE`, ESP, transforms) on `IPsecInUse(tree)`. `MPLSInUse` and `SRv6InUse` already skip when VPP FIB is active. | Extends `IPsecInUse(tree)` to return `false` when `vpn ipsec backend` selects a non-`"kernel"` backend, matching `MPLSInUse`/`SRv6InUse`. |
| Generated data-plane feature matrix | `docs/guide/dataplane-features.md` via `./le doc yang-contract update` | Generates the Data-Plane Selectors and Fixed-Plane Features tables directly from live plugin registrations. | Extends automatically: running `./le doc yang-contract update` moves `ike` from Fixed-Plane Features into Data-Plane Selectors (`vpn ipsec backend`). |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| docs/architecture/core-design.md | Design decisions | `internal/component/ike`, `internal/component/kernelcap` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | `vpn ipsec backend` takes `kernel` (default) or `vpp`, renames the `"xfrm"` registration to `"kernel"`, and provides no alias or fallback for `"xfrm"`. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike`, `internal/component/kernelcap` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | `ike` registers `DataPlaneSelector`, so `vpn ipsec` at `kernel` under `interface backend vpp` (or `vpp` under `kernel`) fails commit, validate, and reload; no host-side exception is added. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike`, `internal/component/kernelcap` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | `ike` uses the shared `evaluateDataPlaneVerdict` evaluator via `DataPlaneSelector`, so validate, commit, reload, and doctor share one verdict (with start-time behavior governed by the 2026-11-26 row below). |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Unchanged; this spec touches no firewall YANG annotation or VPP firewall verifier, and follows the same principle by enforcing VPP IPsec limits in registered backend verifiers rather than ad-hoc YANG annotations. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration" | agrees | Outside this spec's surface; BGP export filter chains are untouched. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | Outside this spec's surface; BGP policy statements and next-hop chain refs are untouched. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | Outside this spec's surface; BGP engine built-in chain steps are untouched. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | Outside this spec's surface; BGP export next-hop folding is untouched. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4" | agrees | Outside this spec's surface; BGP next-hop address handling is untouched. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | Outside this spec's surface; BGP locally originated next-hop handling is untouched. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head)" | agrees | Outside this spec's surface; BGP implied-filter publication is untouched. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | `ike` remains a non-`HoldsBoot` additional service whose start-time data-plane mismatch leaves `vpn` off and lets Ze start while reload stays refused. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | Under `DataPlaneSelector` with `Roots: ["vpn"]` and `HoldsBoot: false`, a cross-plane IPsec mismatch at `ze start` leaves `vpn` off and reports `doctor-dataplane-mismatch`, while commit, reload, and `ze config validate` still refuse it. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot" | agrees | `ike` does not set `HoldsBoot`, and this spec does not alter any essential service's `HoldsBoot` declaration. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`. The operator's explicit value wins." | agrees | Superseded by the 2026-12-14 row below; this spec adds no mandatory plugin list or central default. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Superseded by the 2026-12-14 row below; this spec adds no management-only recovery mode. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above." | agrees | `ike` keeps existing plugin failure handling and adds no new failure-policy declarations. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | Outside this spec's surface; BGP reactor locking is untouched. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "The two reactor commands that write to a peer's session under the reactor lock `r.mu` (`sendRouteRefreshContext`, `SoftClearPeer`)" | agrees | Outside this spec's surface; BGP reactor peer write paths are untouched. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | Outside this spec's surface; BGP peer startup handling is untouched. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Outside this spec's surface; BGP commit retry logic is untouched. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Outside this spec's surface; firewall address leaf-lists are untouched. |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/ospf` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model rather than bypassing system-RIB arbitration" | agrees | Outside this spec's surface; OSPF MPLS/SR Loc-RIB installation is untouched. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "Ze provides the built-in `admin` and `read-only` authorization profiles that `docs/guide/authorization.md` promises" | agrees | Outside this spec's surface; authorization profiles are untouched. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | Outside this spec's surface; BGP prefix-list address groups are untouched. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "Ze accepts by default a second BGP session whose neighbor presents a router-id that another neighbor of the same AS already uses" | agrees | Outside this spec's surface; BGP shared router-id handling is untouched. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused, and refusing to start is not the answer either: Ze gets a rescue feature" | agrees | Outside this spec's surface; `policy route` and rescue activation are untouched. |
| docs/architecture/core-design.md | Design decisions | `internal/component/ike` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path: a service that fails a post-parse check" | agrees | Unknown/retired `vpn ipsec backend` values remain hard config-text refusals feeding the earlier-configuration start path, while cross-plane mismatches on `vpn` still leave `vpn` off at start with `doctor-dataplane-mismatch`. |
| docs/architecture/ike/ipsec-7-ikev2-engine.md | Design decisions | `internal/component/ike/engine` | "The IPsec engine (the `ike` plugin) runs inside the daemon only, for now, and a process of its own" | agrees | `ike` keeps `RunsInProcessOnly: true` and no `CLIHandler`; selecting `vpn ipsec backend` changes only which dataplane the in-process engine loads. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "we should use/store the hash of the yang we pre-compiled and check against it to prevent to use changed yang cache" | agrees | Editing `ze-ipsec-conf.yang` respects the YANG hash cache; regeneration happens through the standard build/tool pipeline without bypassing hash verification. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "A fresh download generates the built-in YANG cache on its first build. Git tracks the source and generator." | agrees | Only `ze-ipsec-conf.yang` source is committed; no generated YANG cache artifacts are checked into Git. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "The interactive CLI and config editor follow shell key conventions: Ctrl+C cancels active overlays" | agrees | Outside this spec's surface; interactive editor key bindings are untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration." | agrees | `vpn ipsec backend` is IPsec's own plane selector leaf defined in `ze-ipsec-conf.yang`, matching `interface backend`, `firewall backend`, and `traffic control backend`; no VPP-specific knob is placed in `ze-ipsec-conf.yang`. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Outside this spec's surface; BGP BFD augments are untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes: Standardize all BFD clients on the BGP form" | agrees | Outside this spec's surface; BFD client grammar is untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "A session editor (SSH, attached console) offers adoption when it opens: it lists the other sessions" | agrees | Outside this spec's surface; editor session adoption is untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "The adoption offer is by identity (account and origin)." | agrees | Outside this spec's surface; editor session adoption is untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "Adopting requires the `config set` permission, the one typing the same changes needs" | agrees | Outside this spec's surface; editor session permissions are untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "Only the sessions of the same user and the same origin are offered for adoption or can be adopted." | agrees | Outside this spec's surface; editor session adoption scope is untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "The config editor's session verbs are verb first: `show sessions` lists the editing sessions" | agrees | Outside this spec's surface; config editor session verbs are untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "The allow and deny source lists of a service are checked by the service itself, on the connection or datagram it receives." | agrees | Outside this spec's surface; service source lists are untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists, and the firewall enforces them" | agrees | Outside this spec's surface; WireGuard source lists are untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes." | agrees | Existing IPsec address-group resolution (`policyLookupFromSections`) is untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | Existing IPsec SPD policy address-group validation is untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | Existing `none` handling in IPsec selectors and policies is untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | Existing literal `none` handling is untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody" | agrees | Existing address-group `none` handling is untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "Every named definition a config references by `@name` lives under `policy`, and the firewall keeps none of its own" | agrees | No named definition list is added under `vpn ipsec`. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "An address group names each source of its members by the form of its entries: `cidr [ ... ]` holds prefixes" | agrees | Outside this spec's surface; `policy address-group` schema is untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "A list may name a defined empty group alongside other members." | agrees | Outside this spec's surface; empty group placeholder handling is untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`" | agrees | Outside this spec's surface; policy group naming is untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups." | agrees | Outside this spec's surface; firewall/policy family checks are untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | Outside this spec's surface; service ACL evaluation is untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "Equal-length matches on both service lists deny access." | agrees | Outside this spec's surface; service ACL tie-breaking is untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback." | agrees | Outside this spec's surface; management lockout confirmed-commit rules are untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | `ike` declares `DataPlaneSelector.Roots: ["vpn"]` only (never `policy`), so start-time IPsec exclusion never prunes `policy`. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "Investigate chained set lookups and XFRM marks before setting any expansion limit on local IPsec bypass or discard policies." | agrees | Existing flat XFRM pair projection and expansion limits are untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | Outside this spec's surface; address-group source exclusivity is untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | Outside this spec's surface; URL address groups are untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | Outside this spec's surface; address-group inversion is untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | Outside this spec's surface; address-group inversion is untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit: refuse `invert yes` on `dynamic` address groups at commit" | agrees | Outside this spec's surface; dynamic address-group inversion is untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "Correlated `(source, destination)` 2-tuples stay separate from unary `address-group`" | agrees | Superseded by the 2026-12-20 row below; outside this spec's surface. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "Add `external` as a 6th mutually exclusive firewall-augmented membership source" | agrees | Outside this spec's surface; external policy groups are untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "The two 2026-12-18 rows above are superseded where they add `policy address-pair-group`" | agrees | Outside this spec's surface; unary policy groups are untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "When the same YANG structure or type is needed in two places, factor it into a reusable grouping or typedef" | agrees | `leaf backend` is one simple scalar leaf (`type string; default "kernel";`) under `vpn ipsec`, matching `ze-iface-conf.yang`, `ze-firewall-conf.yang`, and `ze-traffic-control-conf.yang`, with no duplicated container or typedef. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "Use `tcp-mss` for the fixed MSS in firewall and policy routing rules, and `key-chain` for IS-IS and OSPF key references." | agrees | Outside this spec's surface; MSS and key-chain leaves are untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "Every service that contacts a configured server states the source address of its packets: an IP address, or `auto`" | agrees | Existing IPsec peer `local-address` validation is untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "The source address of the row above is set on each server, not once for the service, and it is required where Ze initiates the connection." | agrees | Existing per-peer `local-address` requirement on initiating peers is untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "Ze has no built-in server. It contacts no outside service, a DNS or whois server for example, that the configuration does not name." | agrees | This spec adds no built-in server or external contact. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "An IPsec peer that Ze connects to follows the source address rule of a server: its `local-address` is an IP address or `auto`" | agrees | Existing IPsec peer `local-address` parsing and validation remain unchanged for both `kernel` and `vpp` backends. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "Completion lists the well-known public DNS servers (Google, Cloudflare and others) and the known whois servers" | agrees | Outside this spec's surface; DNS and whois completions are untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "On a service that binds its own listeners (`service dns-resolver`, `environment mcp`, `l2tp auth radius`), outbound `source-address` also accepts `listener`" | agrees | Outside this spec's surface; service `source-address listener` handling is untouched. |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/ike/ipsec/yang` | "The 2026-12-12 `policy` root protection row above stands with the earlier-configuration start path: startup never cuts or prunes `policy`." | agrees | `ike` declares `DataPlaneSelector.Roots: ["vpn"]` only, never pruning `policy` at startup. |
| docs/architecture/cli/command-namespacing.md | Design decisions | `internal/plugins/ospf` | "The token-position rule for operational commands stays unchanged. BGP family selection folds from `show bgp family <afi> <safi>`" | agrees | Outside this spec's surface; no operational CLI command syntax changes. |
| docs/architecture/cli/command-namespacing.md | Design decisions | `internal/plugins/ospf` | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`." | agrees | Outside this spec's surface; BGP EPE and LS-export paths are untouched. |
| docs/architecture/testing/interop.md | Design decisions | `internal/component/ike`, `internal/plugins/ospf` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Consistent with this ruling: `kernelcap.IPsecInUse` now checks only when `vpn ipsec backend` is `"kernel"`, so VPP IPsec configs require no kernel XFRM capability. |
| docs/architecture/testing/interop.md | Design decisions | `internal/component/ike`, `internal/plugins/ospf` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | Outside this spec's surface; ExaBGP api-flow interop is untouched. |
| docs/architecture/testing/interop.md | Design decisions | `internal/component/ike`, `internal/plugins/ospf` | "Repair the scoped VPN helper startup race in spec #4." | agrees | Outside this spec's surface; historical ExaBGP fixture helper is untouched. |
| docs/architecture/api/process-protocol.md | Design decisions | `internal/component/ike/engine`, `internal/plugins/ospf` | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile" | agrees | No engine operation or bus filter authorization rule changes. |
| docs/architecture/api/process-protocol.md | Design decisions | `internal/component/ike/engine`, `internal/plugins/ospf` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Event bus delivery behavior is untouched. |
| docs/architecture/api/process-protocol.md | Design decisions | `internal/component/ike/engine`, `internal/plugins/ospf` | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | `ike` declares `OptionalDependencies: ["vpp"]` plus `ConfigNeeds` (`vpn ipsec backend vpp -> vpp`); `vpp` is pulled only when `vpn ipsec backend vpp` is configured, and unmet needs fail closed at config load. |
| docs/architecture/api/process-protocol.md | Design decisions | `internal/component/ike/engine`, `internal/plugins/ospf` | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal, non-wire boolean grant" | agrees | Outside this spec's surface; ExaBGP `AS_SET` grant is untouched. |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | `internal/component/ike/engine` | "Static policy groups hold values without per-entry expiry." | agrees | Outside this spec's surface; firewall policy-group tables are untouched. |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | `internal/component/ike/engine` | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | Outside this spec's surface; firewall dynamic sets are untouched. |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | `internal/component/ike/engine` | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | Outside this spec's surface; firewall dynamic set refresh is untouched. |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | `internal/component/ike/engine` | "The 2026-12-13 cross-table row above is narrowed under the Linux `nf_tables` limit: restrict each `dynamic` address group to at most one firewall table" | agrees | Outside this spec's surface; firewall table scope is untouched. |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | `internal/component/ike/engine` | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | Outside this spec's surface; firewall reload preservation is untouched. |
| docs/architecture/ospf/ospf-ext-6-ti-lfa.md | Design decisions | `internal/plugins/ospf` | "When a primary link fails, fib-kernel itself rewrites each protected kernel route to its precomputed LFA or TI-LFA backup" | agrees | Outside this spec's surface; OSPF TI-LFA backup takeover is untouched; only `ospf/ipsec_install.go` updates `GetOrLoad("xfrm")` to `GetOrLoad("kernel")`. |
| docs/architecture/ospf/ospf-ext-6-ti-lfa.md | Design decisions | `internal/plugins/ospf` | "Fast-reroute metrics are split by layer: OSPF reports the backups SPF computed as `ze_ospf_fast_reroute_backups_computed{kind}`" | agrees | Outside this spec's surface; OSPF FRR metrics are untouched. |
| docs/architecture/rib/unified-locrib.md | Design decisions | `internal/plugins/ospf` | "The RIB code the reactor code are based on the same commit compile and therefore the families implemented are the same in both side" | agrees | Outside this spec's surface; RIB address-family compilation is untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it" | agrees | No operational command path or pipe changes. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it, or deliver it somewhere" | agrees | No pipe operation changes. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | Outside this spec's surface; BGP GR marker handling is untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "In `\| text` and `\| table` output, a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | Outside this spec's surface; CLI table rendering is untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | Outside this spec's surface; BGP show commands are untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`" | agrees | Consistent: IPsec backend selection is declarative through `vpn ipsec backend` and `commit`, with no imperative mutation command. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay: they change the machine's state directly" | agrees | Outside this spec's surface; shell `ze interface` verbs are untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "Each operational subject owns one rich, logically nested data tree. Its bare default prints what an operator needs with no pipe." | agrees | Outside this spec's surface; operational command tree is untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "`\| status` and `\| summary` are standard pipe commands across subjects. Server-side indexed narrowing uses `\| limit <key> <value>`." | agrees | Outside this spec's surface; pipe operators are untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally." | agrees | Outside this spec's surface; CLI rendering is untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | Outside this spec's surface; no show output format changes. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | Outside this spec's surface; BGP show fields are untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "Uniform route payload shape and pipe lookup: every BGP route row, `\| best` included, is one row" | agrees | Outside this spec's surface; BGP route rows are untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "Every command that has `\| limit` keys declares one default selector: one of its `\| limit` keys, or a default `\| first` count" | agrees | Outside this spec's surface; command default selectors are untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "When the one word typed after a command names a view that command registers (one of its pipe operations or pipe aliases), Ze runs that view" | agrees | Outside this spec's surface; view shorthand dispatch is untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "A word left over after a command's declared grammar, and after the view-word or default-selector rewrite, is refused by the dispatcher" | agrees | Outside this spec's surface; dispatcher leftover-word refusal is untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "Every command declares, for each of its `\| limit` keys, the type of the key's value, and has its default key" | agrees | Outside this spec's surface; command limit key types are untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family as its type" | agrees | Outside this spec's surface; BGP family limit validation is untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | Consistent with pre-release no-alias policy: `"xfrm"` is retired cleanly with no compatibility shim. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | Outside this spec's surface; no command views added. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "A configured object whose name is the word of a child command, below a command that selects that object by its default `\| limit` key" | agrees | Outside this spec's surface; configured-object name warnings are untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "The one word typed after `show bgp rib` is an IP form and only an IP form, as on other routers" | agrees | Outside this spec's surface; `show bgp rib` selector is untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "`\| limit` is pre-processing: it narrows the command's own data, in the daemon or the plugin, before the command answers." | agrees | Outside this spec's surface; pipe ordering is untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | Outside this spec's surface; `show bgp peer` is untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | Outside this spec's surface; `show bgp peer` output is untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "`show bgp \| summary` answers the BGP summary as the summary command of the other NOSes does" | agrees | Outside this spec's surface; `show bgp \| summary` is untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "In `\| text` and `\| table`, the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | Outside this spec's surface; BGP summary state cell is untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "A transition row of `show bgp peer \| history` names the configured peer in `name`, not `peer`" | agrees | Outside this spec's surface; BGP peer history is untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected" | agrees | Outside this spec's surface; no operational JSON keys or table headings change. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "On `show bgp peer`, the default key is `name`. `show bgp peer Check` means `show bgp peer \| limit name Check`." | agrees | Outside this spec's surface; `show bgp peer` default key is untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "we also want to be able to filter per the destination ip (ip)" | agrees | Outside this spec's surface; `show bgp peer \| limit ip` is untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "On `show bgp peer`, `\| limit asn 65001` selects peers in remote AS 65001." | agrees | Outside this spec's surface; `show bgp peer \| limit asn` is untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "On `show bgp peer`, `name` selects a configured name only. A remote address, list or address pattern belongs to `ip`." | agrees | Outside this spec's surface; `show bgp peer` name vs ip matching is untouched. |
| docs/architecture/api/commands.md | Design decisions | `internal/plugins/ospf` | "A named commit holds announcements through its own action, `request commit announce <name> peer <selector> text <update text>`." | agrees | Outside this spec's surface; BGP commit announcements are untouched. |
| docs/architecture/config/syntax.md | Design decisions | `internal/plugins/ospf` | "The short form at the edge of the tree is a screen display only." | agrees | `vpn ipsec backend` is a standard leaf serialized and parsed by the unchanged config printer/parser. |
| docs/architecture/config/syntax.md | Design decisions | `internal/plugins/ospf` | "A list the printer groups into one multi-entry block prints its entry on the list's own line, on a screen an operator reads" | agrees | Outside this spec's surface; grouped list printing is untouched. |
| docs/architecture/config/syntax.md | Design decisions | `internal/plugins/ospf` | "A validation hint whose line is the line that opens a context (`peer edge {`" | agrees | Outside this spec's surface; editor validation hint placement is untouched. |
| docs/architecture/config/syntax.md | Design decisions | `internal/plugins/ospf` | "A deactivated list entry never shares its key with another entry of the same list." | agrees | Outside this spec's surface; inactive list-key enforcement is untouched. |
| docs/architecture/config/syntax.md | Design decisions | `internal/plugins/ospf` | "`ze config edit -f` refuses a config name the folder's store holds as a stored config" | agrees | Outside this spec's surface; `ze config edit -f` is untouched. |
| docs/architecture/config/syntax.md | Design decisions | `internal/plugins/ospf` | "`connection md5` of a BGP peer, a group and a dynamic group holds `password` alone." | agrees | Outside this spec's surface; BGP TCP-MD5 schema is untouched. |
| docs/architecture/config/syntax.md | Design decisions | `internal/plugins/ospf` | "A BGP configuration where the address of a single peer is inside the `range` of a dynamic group is refused" | agrees | Outside this spec's surface; BGP dynamic-group overlap checks are untouched. |
| docs/architecture/config/syntax.md | Design decisions | `internal/plugins/ospf` | "A duplicate watchdog route, or a watchdog route of an address family Ze does not know, in the configuration `ze start` reads leaves down only the peers" | agrees | Outside this spec's surface; BGP watchdog startup handling is untouched. |
| docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md | Facts | `internal/component/ike/dataplane` | "In VPP v26.06, `ipsec_set_interface_spd` stores one `spd_index` per `sw_if_index` in `im->spd_index_by_sw_if_index` (so one SPD may bind to multiple interfaces), refuses an add on an interface that already holds an SPD with `VNET_API_ERROR_SYSCALL_ERROR_2`, and enables `ipsec4/6-output-feature` on `ip4/6-output` (egress interface) and `ipsec4/6-input-feature` on `ip4/6-unicast` (receiving interface)." | agrees | Explains why `vpn ipsec backend vpp` requires `vpn ipsec interface` at both offline `ze config validate` and online `OnConfigVerify`. |
| docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md | Facts | `internal/component/ike/dataplane` | "In VPP v26.06 policy-mode SPD (`ipsec4_input_node` / `ipsec6_input_node` with Ze patch `0109`), both bare ESP (`proto 50`, `esp0 = ip0 + l3_len`) and UDP-4500 ESP (`proto 17`, `dst_port == 4500`, non-zero SPI, `esp0 = udp0 + 8`) enter `ipsec_esp_packet_process`, match `IPSEC_SPD_POLICY_IP4_INBOUND_PROTECT` (or IPv6) by `(spi, da, sa)` without checking `IPSEC_SA_FLAG_UDP_ENCAP` or `is_udp`, and call `vlib_buffer_advance(b[0], (u8 *) esp0 - (u8 *) ip0)` before `esp4-decrypt`/`esp6-decrypt`; in `esp_decrypt_post_crypto`, tunnel mode (`!irt->is_transport`) never reads `irt->udp_sz` (whereas transport mode reads fixed `irt->udp_sz`); `ipsec_sa_add_and_lock` registers UDP port 4500 in `udp-local` (after `ip4-lookup`) when `IPSEC_SA_FLAG_UDP_ENCAP` is set on an inbound SA; and `format_ipsec_sa` prints `tx/rx:[packets:%Ld bytes:%Ld]`, `inbound seq %lu`, and `SA replayed packet:[packets:%Ld]` (`foreach_ipsec_sa_err`) for `show ipsec sa <index>`." | agrees | Satisfies prerequisite AC-4 dual-form ESP decryption proof on live VPP v26.06 (`19c98bc703`), clearing operator selection of `vpn ipsec backend vpp`. |
| docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md | Facts | `internal/component/ike/dataplane` | "In VPP v26.06, `ipsec_sa_v5_dump` (`send_ipsec_sa_v5_details`) walks every SA and emits `entry` (`ipsec_sad_entry_v4`, including `anti_replay_window_size` from `irt->anti_replay_window_size`, whereas `replay_window` on v3/v4/v5 is the 64-bit sliding bitmap `ipsec_sa_anti_replay_get_64b_window(irt)`), encodes `entry.tunnel` only when `IS_TUNNEL` is set, and emits `stat_index` indexing the combined counter vector `/net/ipsec/sa` (`vlib_combined_counter_main_t ipsec_sa_counters`, zeroed per SA on creation); `ipsec_spds_dump` walks every SPD's `spd_id`, and `ipsec_spd_dump` emits every entry of a given `spd_id` across all `ipsec_spd_policy_type_t` buckets when `sa_id == ~0` (`0xffffffff`)." | agrees | Satisfies prerequisite live VPP v26.06 SAD/SPD readback proof (`e5f4203c4b`), enabling operator inspection via `show vpn ipsec dataplane` once `vpn ipsec backend vpp` is selected. |
| standards/rfc/short/rfc4301.md | Compliance Checklist | `internal/component/ike/dataplane`, `internal/component/ike/engine` | "[RFC4301-4.4.1-1] [MUST] An IPsec implementation MUST have at least one SPD, and it MAY support multiple SPDs, if appropriate for the context in which the IPsec implementation operates. (§4.4.1)" | agrees | Both `kernel` (Linux XFRM node-wide + per-if_id SPD) and `vpp` (WAN-interface-bound VPP SPD via `vpn ipsec interface`) maintain an SPD and enforce backend capability checks before commit; `standards/rfc/short/rfc4301.md` prose is updated in Phase 4 to replace `"xfrm"` and the stale "No configuration selects the `vpp` backend" note. |

## Data Flow

### Entry Point
- Operator configuration: `vpn { ipsec { backend <kernel|vpp>; ... } }` (CLI `set vpn ipsec backend <value>`, config file, gNMI, API, or YANG schema default `"kernel"`).
- Private test override (unchanged): environment variable `ze.test.ike.dataplane` (`Private: true`), overriding `cfg.Backend` for unprivileged tests (`noop`, `recording*`).

### Transformation Path
1. **Schema & Config Doors (`LoadConfig`, `LoadConfigForStart`, `verifyTree`, `ze config validate`, `ze doctor`):**
   - YANG schema (`ze-ipsec-conf.yang`) parses `vpn ipsec backend` (`type string; default "kernel";`).
   - `refuseAbsentOptionalProviders` checks `ike`'s `ConfigNeeds` (`["vpn", "ipsec", "backend"] == "vpp" -> ["vpp"]`): in a `!ze_vpp` build, refuses `vpn ipsec backend vpp` naming build tag `ze_vpp` and exact fix.
   - `evaluateDataPlaneVerdict` checks `ike`'s `DataPlaneSelector` (`/vpn/ipsec/backend`, `Roots: ["vpn"]`, `RegisteredBackends: dataplane.RegisteredBackends`):
     - Refuses unknown/retired values (such as `"xfrm"`) naming the registered backends and schema-derived fix `set vpn ipsec backend kernel`.
     - Refuses cross-plane mismatches against `interface backend` at validate/commit/reload; at daemon start (`LoadConfigForStart`), `excludeDataPlaneMismatches` excludes `vpn` and strips `ike` with `doctor-dataplane-mismatch`.
   - `kernelcap.Refuse` / doctor kernel capability checks call `kernelcap.IPsecInUse(tree)`, which returns `false` when `vpn ipsec backend` is non-`"kernel"`, preventing false Linux XFRM refusals on VPP.
2. **Plugin Startup Ordering & Offline Verify:**
   - When `vpn ipsec backend vpp` is configured in a `ze_vpp` build, `ConfigNeedHolds` resolves `ike`'s `OptionalDependencies` (`"vpp"`) so `vpp` starts before `ike`.
   - `validateIPsecSections` (`InProcessConfigVerifier`) parses `IPsecConfig` (including `cfg.Backend`), computes `wantName := ikeDataplaneNameFor(cfg)`, and checks static backend capabilities for `wantName` when no live backend is loaded (refusing missing `vpn ipsec interface`, `unmatched discard`, non-zero volume lifetimes, `icmp-error-check true`, and `df-bit set` on `vpp`).
3. **Engine Startup (`OnConfigure`):**
   - `runEngine` parses `sections` into `cfg` first, computes `wantName := ikeDataplaneNameFor(cfg)`, calls `ensureInitialized(wantName)` which invokes `dataplane.Load(wantName)`, and then calls `state.applyConfig(cfg, applyStartup)`.
4. **Live Reload (`OnConfigVerify` -> `OnConfigApply` -> `OnConfigRollback`):**
   - `verifyIPsecCommit` parses `cfg` and computes `wantName := ikeDataplaneNameFor(cfg)`. When `wantName == loadedName`, it runs all live `dp` checks (`verifyPolicyInterface`, `verifyUnmatchedEnforceable`, `verifyPeerSAOptions`, `verifyVolumeLifetimes`, `verifyForwardBypass`); when `wantName != loadedName`, it runs static backend capability checks for `wantName` so an incompatible target-backend config is refused before `OnConfigApply`.
   - `staging.commit()` / `applyConfig`: when `wantName != loadedName`, stops all running peers, releases the old backend's SPD, closes the old backend, loads `wantName`, resets SPD tracking (`spdApplied = false`, `installedSPD`, `xfrmEntries`), and applies `cfg`. If loading `wantName` or applying `cfg` fails, reloads the previous backend and returns the error so rollback restores the previous running state.
5. **Doctor & OSPF Shared Caller:**
   - `checkIPsecNoPMTUDisc` parses `cfg` and skips when `ikeDataplaneNameFor(cfg) != "kernel"`.
   - `internal/plugins/ospf/ipsec_install.go` calls `dataplane.GetOrLoad("kernel")` for RFC 4552 OSPFv3 manual IPsec.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config component ↔ IKE registration | `registry.Registration` (`OptionalDependencies`, `ConfigNeeds`, `DataPlaneSelector`) discovered dynamically via `registry.AllWithoutYANG()` | No |
| Config / CLI ↔ IKE plugin (verify/apply/rollback) | SDK `ConfigSection` JSON carrying `"vpn": {"ipsec": {"backend": "<name>", ...}}` via `Tree.ToPluginMap` / `TreeFromPluginMap` | No |
| IKE engine ↔ Dataplane registry | `dataplane.Load(name)`, `dataplane.CloseBackend()`, `dataplane.RegisteredBackends()`, `dataplane.BackendCapabilitiesFor(name)` | No |
| OSPF plugin ↔ Dataplane registry | `dataplane.GetOrLoad("kernel")` | No |
| Config ↔ Kernelcap | `kernelcap.IPsecInUse(*config.Tree)` reading `vpn/ipsec/backend` | No |

### Changed-Wire Census

No network wire protocol (IKEv2, ESP, AH, NAT-T, VPP binary API, netlink XFRM)
or external `pkg/` API wire format changes. The only serialized boundary that
gains a new optional field is the internal config JSON (`vpn.ipsec.backend`)
flowing from the config tree (`Tree.ToPluginMap`) to `ike`'s `InProcessConfigVerifier`
and SDK `OnConfigure`/`OnConfigVerify` callbacks, plus the in-process backend
registration string changing from `"xfrm"` to `"kernel"`.

**Search evidence:** Searched `internal/component/ike/`, `internal/plugins/ospf/`, `internal/component/config/`, and `test/` with `rg` for `ikeDataplaneName`, `dataplane.Load`, `dataplane.GetOrLoad`, `"xfrm"`, `DataPlaneSelector`, `ConfigNeeds`, and `ze.test.ike.dataplane`. Positive controls: `internal/component/ike/dataplane/register.go` (`init`, calling `Register("xfrm", newXFRMBackend)`), `internal/component/ike/engine/testport.go` (`ikeDataplaneName`), `internal/plugins/ospf/ipsec_install.go` (`defaultDataplaneSource`, calling `dataplane.GetOrLoad("xfrm")`), and `internal/component/config/dataplane_verdict.go` (`evaluateSecondarySelectors`).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Internal plugin config JSON (`vpn.ipsec.backend`) | writer | `internal/component/config/plugin_map.go` (`Tree.ToPluginMap`) & `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang` (`leaf backend`) | Generic YANG-driven config serializer emits every written leaf under `vpn/ipsec`; absent leaf omits the key and parser supplies default `"kernel"`. | Additive optional string leaf; zero changes to serializer, backward-compatible with all configs omitting `backend`. |
| Internal plugin config JSON (`vpn.ipsec.backend`) | reader | `internal/component/ike/ipsec/config.go` (`ParseIPsecConfigWithGroups`) & `internal/component/config/optional_provider.go` (`heldSettings`) & `internal/component/config/dataplane_verdict.go` (`resolveSelectorLeaf`) | `ParseIPsecConfigWithGroups` reads `ipsecRoot.Get("backend")`, defaulting to `"kernel"`; `optional_provider.go` and `dataplane_verdict.go` read `vpn/ipsec/backend` generically via `ConfigNeeds` and `DataPlaneSelector`. | Change `ParseIPsecConfigWithGroups` to read `backend` into `IPsecConfig.Backend`; `config` readers require zero code changes. |
| In-process dataplane backend name (`"xfrm"` -> `"kernel"`) | writer | `internal/component/ike/dataplane/register.go` (`init` -> `RegisterProduction("kernel", newXFRMBackend)`), `register_vpp.go` (`RegisterProduction("vpp", newVPPBackend)`) | `register.go` (`init`) currently registers `"xfrm"`. | Replace `"xfrm"` with `"kernel"` per 2026-11-23 `core-design.md` ruling (no alias or fallback per `ai/rules/no-layering.md`). |
| In-process dataplane backend name (`"xfrm"` -> `"kernel"`) | reader | `internal/component/ike/engine/testport.go` (`ikeDataplaneNameFor`), `register.go` (`runEngine`), `doctor_pmtu_disc.go` (`checkIPsecNoPMTUDisc`), `internal/plugins/ospf/ipsec_install.go` (`defaultDataplaneSource`), plus 17 Linux integration tests and 3 unit tests | All 24 call sites found via repo-wide `rg` for `"xfrm"` and `dataplane.Load` / `GetOrLoad`. | Update every production and test call site from `"xfrm"` to `"kernel"` (with blinded `ze-test-judge` approval for RFC-tagged test files). Preserve `link.Type == "xfrm"` in `ospf/ipsec_install.go` (`ipsecXFRMDevice`) because it checks Linux kernel netlink link type, not a backend name. |

### Integration Points
- `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang` - declares `leaf backend` under `container vpn { container ipsec { ... } }`
- `internal/component/ike/ipsec` (`IPsecConfig.Backend`, `ParseIPsecConfigWithGroups`, `EmptyConfig`) - parses and stores the configured backend name
- `internal/component/ike/dataplane` (`RegisterProduction`, `RegisteredBackends`, `BackendCapabilities`, `BackendCapabilitiesFor`) - separates production backends from test fixtures and exposes static verification capabilities
- `internal/component/ike/engine/register.go` (`init`, `runEngine`) - declares `OptionalDependencies`, `ConfigNeeds`, `DataPlaneSelector`; parses `cfg` before loading dataplane; switches backend on reload/rollback
- `internal/component/ike/engine/testport.go` (`ikeDataplaneNameFor`) - resolves private test override > `cfg.Backend` > `"kernel"`
- `internal/component/ike/engine/config.go` & `config_verify_commit.go` - backend-aware offline and online verification
- `internal/component/ike/engine/doctor_pmtu_disc.go` - kernel-only PMTU-disc check using `ikeDataplaneNameFor(cfg)`
- `internal/component/kernelcap/predicate.go` (`IPsecInUse`) - skips kernel XFRM probes when `vpn ipsec backend` is not `"kernel"`
- `internal/plugins/ospf/ipsec_install.go` (`defaultDataplaneSource`) - calls `dataplane.GetOrLoad("kernel")`

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Config enters through YANG -> `config` verdict & `ConfigNeeds` -> `InProcessConfigVerifier` / SDK `OnConfigure` & `OnConfigVerify` -> `dataplane.Load` -> `Dataplane` interface. |
| No unintended coupling (components stay isolated) | Yes | `config` never imports `ike`; `ike` never imports `vpp` directly (optional dependency via `registry` string name `"vpp"`); `dataplane/vpp.go` stays behind `//go:build ze_vpp`. |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `DataPlaneSelector`, `ConfigNeeds`, `evaluateDataPlaneVerdict`, `excludeDataPlaneMismatches`, `refuseAbsentOptionalProviders`, and `dataplane` capability predicates instead of writing custom backend validation in `config` or duplicating verdict logic in `ike`. |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Control-plane config path only; hot ESP/IKE packet path untouched. |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | `ike` registers `DataPlaneSelector` and `ConfigNeeds` in `engine/register.go`; `kernel` and `vpp` register factories and static capabilities in `dataplane/register.go` and `register_vpp.go`; zero edits to `internal/component/config/` production code. |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched `internal/component/config/` (`dataplane_verdict.go`, `optional_provider.go`, `backend_gate.go`, `dataplane_start_exclude.go`, `validators*.go`), `internal/le/doc/yangcontract/`, and `internal/component/ike/engine/`. Every selector table, verdict, `ze:backend` walker, `ConfigNeed` check, and `docs/guide/dataplane-features.md` table derives dynamically from `registry.AllWithoutYANG()` and `dataplane.RegisteredBackends()`. |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | All three VPP IPsec prerequisites (policy interface, dual-form ESP receive, and SAD/SPD readback) are complete and proven against real VPP v26.06. | Closed commits `e24a067fea` (`spec-ipsec-vpp-policy-interface`), `19c98bc703` (`spec-ipsec-vpp-dual-form-proof`), and `e5f4203c4b` (`spec-ipsec-vpp-dataplane-readback`), plus verified `## Facts` rows in `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`. | Selector would expose an unproven VPP IPsec dataplane to operators. | Verified against git log (`e24a067fea`, `19c98bc703`, `e5f4203c4b`) and `ipsec-8-ikev2-child-xfrm.md` `## Facts`. | validated |
| A-2 | `DataPlaneSelector.Roots: []string{configRootVPN}` cleanly prunes `vpn` at `LoadConfigForStart` so `ike` does not auto-load on a cross-plane mismatch, while leaving other roots intact. | `internal/component/config/dataplane_start_exclude.go` (`applyDataPlaneExclusion`) and `dataplane_start_exclude_test.go`, plus sibling `iface`, `firewall`, and `traffic` registrations where `DataPlaneSelector.Roots == ConfigRoots`. | Empty `vpn` container left behind could auto-load `ike` or fail re-evaluation in `excludeDataPlaneMismatches`. | Unit test + `test/plugin/dataplane-vpp-ipsec-refuses-start.ci`. | unvalidated |
| A-3 | Registering `vpp` static capabilities (`PolicyInterfaceRequired`, `CatchAllUnavailable`, `SACountersUnavailable`, `SAOptionsCheck`) while leaving `kernel` offline `SAOptionsCheck` nil preserves `test/parse/ipsec-dscp-map.ci` while catching VPP-unsupported options at `ze config validate`. | `test/parse/ipsec-dscp-map.ci` validates `dscp-map 63` offline under default `kernel`; `test/ipsec/ipsec-dscp-map-linux-refused.ci` tests online kernel DSCP refusal. | Either `ipsec-dscp-map.ci` fails or VPP-unsupported options slip past `ze config validate`. | Running `test/parse/ipsec-dscp-map.ci` and new `test/ipsec/ipsec-dataplane-selector.ci`. | unvalidated |
| A-4 | Switching `ike`'s dataplane backend live across reload (`kernel` <-> `vpp`) can stop peers, release the old SPD, close the old backend, load the new backend, and reapply cleanly, rolling back to the previous backend if load or apply fails. | `ikeEngineState.shutdown` (`apply.go`) already implements ordered teardown (`stopAllPeers`, `releaseSPD`) and `ikeConfigStaging.rollback` (`register.go`) already restores `previous`. | A live backend switch could strand SPD entries or peers on the old backend, or leave no backend loaded on rollback. | Unit tests `TestIKEEngineReloadSwitchesBackend` and `TestIKEEngineReloadBackendSwitchRollback`. | unvalidated |
| A-5 | Every `"xfrm"` backend-name caller across the repository was located, and no shipped config or `.ci` test writes `vpn ipsec backend xfrm` expecting acceptance. | Repo-wide `rg` across `internal/` and `test/` found 2 production callers (`engine/testport.go`, `ospf/ipsec_install.go`), 1 doctor check (`doctor_pmtu_disc.go`), 1 registration (`dataplane/register.go`), and 20 test files. | A missed `dataplane.Load("xfrm")` or `GetOrLoad("xfrm")` call fails at runtime with `"not registered"`. | Scoped Go tests across `internal/component/ike/...`, `internal/plugins/ospf/...`, `internal/component/kernelcap/...`, and `test/ipsec` / `test/parse` / `test/plugin` functional suites. | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Test-only backends (`noop`, `recording*` in `zetest` builds) leaking into `dataplane.RegisteredBackends()` would let `vpn ipsec backend noop` validate and pollute `docs/guide/dataplane-features.md` and refusal messages. | `TestRegisteredBackendsExcludesTestBackends` fails, or `./le doc check all` diffs `dataplane-features.md`. | Separate `RegisterProduction` (used only by `"kernel"` and `"vpp"`) from `Register` (used by `"noop"`, `"recording*"`, and unit test fakes); `RegisteredBackends()` reads only the production set. |
| R-2 | Changing `ike` from `DataPlaneFeatures` to `DataPlaneSelector` changes the mismatch refusal wording and fix line for `interface backend vpp` + `vpn ipsec` (default `kernel`) from `set interface backend kernel` to `set vpn ipsec backend vpp`, breaking `test/parse/dataplane-vpp-refuses-ipsec.ci` and `test/plugin/dataplane-vpp-ipsec-refuses-start.ci`. | Both existing `.ci` tests fail immediately after registration swap. | Update both `.ci` tests in the same phase with blinded `ze-test-judge` approval, asserting the new `DataPlaneSelector` refusal wording and `fix: set vpn ipsec backend vpp`. |
| R-3 | Editing `dataplane.Load("xfrm")` -> `dataplane.Load("kernel")` in 13 RFC-tagged Linux integration test files triggers the RFC test modification commit gate. | Commit gate refuses without `RFC-approved:` trailer. | Obtain independent blinded `ze-test-judge` approval for the mechanical backend-name update (zero assertion or coverage change) before editing RFC-tagged test files. |
| R-4 | A daemon started with `vpn ipsec backend vpp` on a host without Linux `CONFIG_XFRM_USER` could still be refused at startup if `kernelcap.IPsecInUse` does not check `vpn ipsec backend`. | `TestIPsecInUseFalseForVPPBackend` fails, or `ze start` on a VPP-only host reports `doctor-ipsec-xfrm-unavailable`. | Gate `kernelcap.IPsecInUse` on `vpn ipsec backend` being absent or `"kernel"`, matching `MPLSInUse` and `SRv6InUse`. |
| R-5 | Live reload switching from `vpp` to `kernel` (or vice versa) when the new backend fails to load (for example VPP connector unavailable) could leave `active` dataplane nil if the previous backend was already closed and not reloaded. | `TestIKEEngineReloadBackendSwitchRollback` sees nil `dataplane.Get()` or un-restored peers after failed switch. | On failed `dataplane.Load(wantName)` during a reload switch, immediately reload `previousBackend` and reapply `previous` config (matching `firewall/engine.go` and `traffic/register.go`). |
| R-6 | `Stage 1` abort inertness (`TestRunIKEEngineInertOnStage1Abort`) could regress if backend resolution runs before `OnConfigure`. | `TestRunIKEEngineInertOnStage1Abort` fails with `dataplane.Load called 1 time(s) on Stage 1 abort`. | Keep `ensureInitialized(wantName)` strictly inside `OnConfigure` and `staging.apply` (after parsing `cfg`), never before `p.Run`. |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Existing Linux kernel IPsec tunnels fail to load their dataplane (`"xfrm"` vs `"kernel"` mismatch), OSPFv3 RFC 4552 fails to install kernel SAs, or VPP IPsec configs fail validation / incorrectly trigger Linux XFRM kernelcap errors / fail to load VPP. |
| How is it reverted? | Single commit revert restores `"xfrm"` registration, removes `vpn ipsec backend` leaf, and restores `ike`'s `DataPlaneFeatures`. No on-disk state or wire format migration is involved. |
| Who else touches this path? | `internal/plugins/ospf/ipsec_install.go` (shared `dataplane.GetOrLoad`), `internal/component/config/dataplane_verdict.go` (consumes `DataPlaneSelector` via registry), `internal/component/kernelcap/predicate.go` (`IPsecInUse`), and `docs/guide/dataplane-features.md` (generated from registrations). |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `vpn ipsec backend kernel` / `vpp` / `xfrm` / `bogus` in `ze config validate` | → | `ze-ipsec-conf.yang` → `config` (`refuseAbsentOptionalProviders`, `evaluateDataPlaneVerdict`) → `engine.validateIPsecSections` (`ikeDataplaneNameFor`, `dataplane.BackendCapabilitiesFor`) | `test/ipsec/ipsec-dataplane-selector.ci` |
| `interface backend vpp` + `vpn ipsec` (default `kernel`) in `ze config validate` & `ze start` | → | `ike` `DataPlaneSelector` → `evaluateSecondarySelectors` & `excludeDataPlaneMismatches` (`doctor-dataplane-mismatch`) | `test/parse/dataplane-vpp-refuses-ipsec.ci`, `test/plugin/dataplane-vpp-ipsec-refuses-start.ci` |
| `vpn ipsec backend <name>` in daemon `OnConfigure` & `OnConfigApply` | → | `parseIPsecSections` → `ikeDataplaneNameFor(cfg)` → `dataplane.Load(wantName)` (and `ze.test.ike.dataplane` override precedence) | `TestIKEEngineLoadsConfiguredBackend`, `TestIKEEngineReloadSwitchesBackend`, `TestIKEDataplaneNameForPrecedence` |
| `vpn ipsec backend vpp` with `ze.test.ike.dataplane` unset on Linux without XFRM | → | `kernelcap.IPsecInUse` → skips `CONFIG_XFRM_USER` / ESP / transform probes | `TestIPsecInUseFalseForVPPBackend` |
| OSPFv3 RFC 4552 manual IPsec | → | `ospf.defaultDataplaneSource` → `dataplane.GetOrLoad("kernel")` | `TestOSPFv3DefaultDataplaneLoadsKernel` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Operator writes `vpn { ipsec { backend <value>; ... } }` (or omits `backend`) in config, CLI `set`, or `ze config validate`. | `ze-ipsec-conf.yang` defines `leaf backend` (`type string; default "kernel";`) under `vpn ipsec` with `ze:help` and distinct `description`. `ParseIPsecConfig` parses it into `IPsecConfig.Backend` (defaulting to `"kernel"` when `vpn ipsec` is present, empty on `EmptyConfig()`). `dataplane.RegisterProduction` registers `"kernel"` (Linux XFRM) in `register.go` and `"vpp"` in `register_vpp.go` (`//go:build ze_vpp`); `dataplane.RegisteredBackends()` returns sorted production backends (`["kernel"]` in `!ze_vpp`, `["kernel", "vpp"]` in `ze_vpp`), excluding `"noop"` and `zetest` `"recording*"` fixtures. | None: `"xfrm"` is never accepted as a selector value or registered backend name (2026-11-23 `core-design.md` ruling and `ai/rules/no-layering.md`). `link.Type == "xfrm"` in `ospf/ipsec_install.go` and `interface xfrm` survive because they name Linux's XFRM netlink device type, not an IPsec dataplane selector value. |
| AC-2 | `runEngine` starts or reloads with `cfg.Backend` set (`"kernel"` or `"vpp"`), with `ze.test.ike.dataplane` either unset or set (e.g. `"noop"`, `"recording"`). | `ikeDataplaneNameFor(cfg)` returns `ze.test.ike.dataplane` whenever non-empty (keeping it `Private: true` as test infrastructure), else `cfg.Backend`, else `"kernel"`. `OnConfigure` parses `cfg` before calling `ensureInitialized(wantName)` so `dataplane.Load(wantName)` loads the selected backend while preserving Stage 1 abort inertness. A live reload changing `wantName` tears down peers and SPD on the old backend, closes it, loads the new backend, and applies `cfg` (restoring the previous backend and rolling back cleanly on load or apply failure). | None: when `ze.test.ike.dataplane` is set, the test override intentionally outranks `cfg.Backend` so unprivileged functional tests stay isolated from host dataplanes. |
| AC-3 | Config selects an absent, unknown, retired, or cross-plane backend at `ze config validate`, commit, reload, or daemon start (`ze start` / `ze doctor`). | `ike` registers `OptionalDependencies: ["vpp"]`, `ConfigNeeds: [{Path: ["vpn", "ipsec", "backend"], Value: "vpp", Providers: ["vpp"]}]`, and `DataPlaneSelector: {LeafPath: "/vpn/ipsec/backend", Roots: ["vpn"], RegisteredBackends: dataplane.RegisteredBackends}` (replacing its fixed-plane `DataPlaneFeatures`). (a) In a `!ze_vpp` build, `vpn ipsec backend vpp` is refused by `refuseAbsentOptionalProviders` naming build tag `ze_vpp` and exact fix. (b) An unknown or retired name (`vpn ipsec backend xfrm`, `bogus`, `noop`) is refused by `evaluateDataPlaneVerdict` naming the registered production backends and `fix: set vpn ipsec backend kernel`. (c) A cross-plane mismatch (`interface backend vpp` with `vpn ipsec` at default `kernel`, or `interface backend kernel` with `vpn ipsec backend vpp`) is refused at validate, commit, and reload; at daemon start `LoadConfigForStart` leaves `vpn` off in memory, strips `ike`, and reports `doctor-dataplane-mismatch` with its fix. | None: unknown/retired values and unmet `ConfigNeeds` remain hard refusals at daemon start too (consistent with `interface`, `firewall`, and `traffic` selectors). |
| AC-4 | All VPP IPsec prerequisites verified before landing this selector, and backend-aware verification + doctor + kernelcap enforced for `vpn ipsec backend vpp`. | (a) Prerequisites `spec-ipsec-vpp-policy-interface` (`e24a067fea`), `spec-ipsec-vpp-dual-form-proof` (`19c98bc703`), and `spec-ipsec-vpp-dataplane-readback` (`e5f4203c4b`) are closed with verified real-VPP v26.06 evidence. (b) Both offline `validateIPsecSections` and online `verifyIPsecCommit` enforce `vpn ipsec interface` required, `unmatched discard` refused, non-zero `life-bytes`/`life-packets` refused, and `icmp-error-check true` / `df-bit set` refused when `wantName` is `"vpp"`, while accepting a valid VPP IPsec config (`interface backend vpp`, `vpn ipsec backend vpp`, `interface <wan>`, `unmatched bypass`, `icmp-error-check false`, time-only lifetime, `df-bit copy`/`clear`). (c) `checkIPsecNoPMTUDisc` skips when `ikeDataplaneNameFor(cfg) != "kernel"`, and `kernelcap.IPsecInUse(tree)` returns `false` when `vpn ipsec backend` is non-`"kernel"`. (d) `ospf.defaultDataplaneSource` calls `dataplane.GetOrLoad("kernel")`. | Kernel offline `ze config validate` continues to leave fixed non-zero `dscp-map` judgment to online `verifyPeerSAOptions` (`test/parse/ipsec-dscp-map.ci`), because that test explicitly pins dataplane-independent YANG/parser validation for `dscp-map 63`. |
| AC-5 | Functional `.ci` suites exercise every acceptance and rejection path through the real `ze` binary. | `test/ipsec/ipsec-dataplane-selector.ci` proves via `ze config validate`: (1) `vpn ipsec backend kernel` accepted under `interface backend kernel`, (2) `vpn ipsec backend xfrm` and `vpn ipsec backend bogus` refused naming registered backends and `set vpn ipsec backend kernel`, (3) `vpn ipsec backend noop` refused even in a `zetest` build, (4) `vpn ipsec backend vpp` under `interface backend kernel` refused as cross-plane mismatch, (5) `vpn ipsec backend vpp` under `interface backend vpp` accepted when valid (`interface wan0`, `unmatched bypass`, `icmp-error-check false`) and refused when missing `interface`, using `unmatched discard`, using `life-bytes`, or keeping `icmp-error-check true` (gated `needs-build-tag:value=ze_vpp:state=present`), and (6) `test/ipsec/ipsec-dataplane-selector-novpp.ci` (gated `needs-build-tag:value=ze_vpp:state=absent`) proves `vpn ipsec backend vpp` refuses naming `ze_vpp`. `test/parse/dataplane-vpp-refuses-ipsec.ci` and `test/plugin/dataplane-vpp-ipsec-refuses-start.ci` pass with updated `DataPlaneSelector` mismatch wording (`vpn ipsec backend "kernel"`, `set vpn ipsec backend vpp`). | `test/ipsec/ipsec-dataplane-selector-novpp.ci` skips automatically in `ze_vpp` builds and runs in `!ze_vpp` builds via `option=needs-build-tag:value=ze_vpp:state=absent` (unit test `TestIKEConfigNeedRefusesVPPWithoutProvider` also proves the exact `!ze_vpp` refusal path on every build). |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures `interface backend vpp` and `vpn ipsec backend vpp` with `interface wan0`, `unmatched bypass`, and `icmp-error-check false`, then runs `ze config validate`. | YANG parse -> `config` `ConfigNeeds` & `DataPlaneSelector` match -> `validateIPsecSections` checks VPP static capabilities -> accepted with exit 0; `kernelcap.IPsecInUse` skips Linux XFRM probes. | `test/ipsec/ipsec-dataplane-selector.ci`, `TestIPsecInUseFalseForVPPBackend` |
| 2 | Writes `vpn ipsec backend xfrm` (or `bogus` or `noop`) and runs `ze config validate`. | YANG parse -> `evaluateDataPlaneVerdict` checks `dataplane.RegisteredBackends()` -> refused naming registered production backends and `fix: set vpn ipsec backend kernel`. | `test/ipsec/ipsec-dataplane-selector.ci`, `TestIKESelectorRefusesUnknownAndRetiredNames` |
| 3 | Writes `vpn ipsec backend vpp` on a binary built without `ze_vpp` and runs `ze config validate`. | YANG parse -> `evaluateDataPlaneVerdict` defers via `coveredByUnmetConfigNeed` -> `refuseAbsentOptionalProviders` refuses naming `plugin vpp` and build tag `ze_vpp`. | `test/ipsec/ipsec-dataplane-selector-novpp.ci`, `TestIKEConfigNeedRefusesVPPWithoutProvider` |
| 4 | Configures `interface backend vpp` with `vpn ipsec` omitting `backend` (default `kernel`), runs `ze config validate` and `ze start`. | `evaluateSecondarySelectors` refuses at validate with `set vpn ipsec backend vpp`; at `ze start`, `excludeDataPlaneMismatches` leaves `vpn` off, starts Ze, and logs `doctor-dataplane-mismatch`. | `test/parse/dataplane-vpp-refuses-ipsec.ci`, `test/plugin/dataplane-vpp-ipsec-refuses-start.ci` |
| 5 | Configures `vpn ipsec backend vpp` omitting `vpn ipsec interface`, or keeping `unmatched discard`, `life-bytes`, or `icmp-error-check true`, and runs `ze config validate`. | `validateIPsecSections` resolves `wantName = "vpp"` -> `dataplane.BackendCapabilitiesFor("vpp")` -> refuses with exact `opererr` fix before commit. | `test/ipsec/ipsec-dataplane-selector.ci`, `TestValidateIPsecSectionsEnforcesVPPBackendCapabilities` |
| 6 | Runs a live Ze daemon and commits a config reload changing `vpn ipsec backend` (e.g. `kernel` <-> `vpp`) or fails the switch cleanly. | `OnConfigVerify` verifies candidate against target backend -> `OnConfigApply` stops peers, releases old SPD, closes old backend, loads target backend, applies config (restoring previous backend on failure/rollback). | `TestIKEEngineReloadSwitchesBackend`, `TestIKEEngineReloadBackendSwitchRollback` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestParseIPsecConfigBackend` (`internal/component/ike/ipsec/config_test.go`) | Default `"kernel"` when `vpn ipsec` omits `backend`, explicit `"vpp"`/`"kernel"`, empty `Backend` on `EmptyConfig()`. | not written |
| `TestRegisteredBackendsExcludesTestBackends` (`internal/component/ike/dataplane/dataplane_test.go`) | `RegisteredBackends()` returns sorted production names (`["kernel"]` in `!ze_vpp`, `["kernel", "vpp"]` in `ze_vpp`), excluding `"noop"`, `"recording*"`, and arbitrary `Register()` test fakes; `Load("xfrm")` fails with `"not registered"`. | not written |
| `TestVPPBackendCapabilitiesStatic` (`internal/component/ike/dataplane/register_vpp_test.go`) | `BackendCapabilitiesFor("vpp")` reports `PolicyInterfaceRequired`, `CatchAllUnavailable`, `SACountersUnavailable`, and `SAOptionsCheck` matching `vppBackend` methods. | not written |
| `TestIKEDataplaneNameForPrecedence` (`internal/component/ike/engine/testport_test.go`) | `ze.test.ike.dataplane` > `cfg.Backend` > `"kernel"` default. | not written |
| `TestIKESelectorRegistrationAndVerdict` (`internal/component/ike/engine/dataplane_selector_test.go`) | `ike` registration declares `OptionalDependencies: ["vpp"]`, `ConfigNeeds` for `vpn ipsec backend vpp`, `DataPlaneSelector` on `/vpn/ipsec/backend` with `Roots: ["vpn"]`, and zero fixed-plane `DataPlaneFeatures`. | not written |
| `TestIKEConfigNeedRefusesVPPWithoutProvider` (`internal/component/ike/engine/dataplane_selector_test.go`) | Without `vpp` registered, `vpn ipsec backend vpp` is refused naming `ze_vpp` build tag, while `"xfrm"` and `"bogus"` are refused naming registered backends and `set vpn ipsec backend kernel`. | not written |
| `TestValidateIPsecSectionsEnforcesVPPBackendCapabilities` (`internal/component/ike/engine/dataplane_selector_test.go`) | Offline `validateIPsecSections` with `backend vpp` refuses missing `interface`, `unmatched discard`, `life-bytes`/`life-packets`, `icmp-error-check true`, `df-bit set`, and accepts valid VPP config. | not written |
| `TestIKEEngineLoadsConfiguredBackend` (`internal/component/ike/engine/dataplane_selector_test.go`) | `runEngine` `OnConfigure` parses `cfg.Backend` before calling `dataplane.Load`, loading the configured backend (and honoring `ze.test.ike.dataplane` override when set) while preserving Stage 1 abort inertness. | not written |
| `TestIKEEngineReloadSwitchesBackend` (`internal/component/ike/engine/dataplane_selector_test.go`) | Live reload changing `cfg.Backend` stops peers, releases old SPD, closes old backend, loads target backend, and applies new config. | not written |
| `TestIKEEngineReloadBackendSwitchRollback` (`internal/component/ike/engine/dataplane_selector_test.go`) | Failed backend load or apply during a live reload switch restores the previous backend and running configuration cleanly. | not written |
| `TestNoPMTUDiscDoctorSkipsNonKernelBackend` (`internal/component/ike/engine/doctor_pmtu_disc_test.go`) | `checkIPsecNoPMTUDisc` checks sysctl for `backend kernel` (and omitted default) and stays silent for `backend vpp` and `ze.test.ike.dataplane=noop`. | not written |
| `TestIPsecInUseFalseForVPPBackend` (`internal/component/kernelcap/predicate_test.go`) | `IPsecInUse(tree)` returns `true` for omitted or `"kernel"` backend with peers/`remote-access`, and `false` for `vpn ipsec backend vpp`. | not written |
| `TestOSPFv3DefaultDataplaneLoadsKernel` (`internal/plugins/ospf/ipsec_install_test.go`) | `defaultDataplaneSource` resolves via `dataplane.GetOrLoad("kernel")`. | not written |

### Boundary Tests (numeric inputs)
N-A: `vpn ipsec backend` is a string plane selector (`kernel` or `vpp`), not a numeric input; no numeric bounds or ranges are introduced or changed.

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ipsec-dataplane-selector` | `test/ipsec/ipsec-dataplane-selector.ci` | `ze config validate` accepts `kernel` under `interface backend kernel`, refuses `xfrm`/`bogus`/`noop` naming registered backends and `set vpn ipsec backend kernel`, refuses cross-plane `vpp` under `interface backend kernel`, accepts valid `vpp` config under `interface backend vpp`, and refuses VPP configs omitting `interface` or setting `unmatched discard`, `life-bytes`, or `icmp-error-check true`. | not written |
| `ipsec-dataplane-selector-novpp` | `test/ipsec/ipsec-dataplane-selector-novpp.ci` | On a `!ze_vpp` build (`option=needs-build-tag:value=ze_vpp:state=absent`), `ze config validate` refuses `vpn ipsec backend vpp` naming plugin `vpp` and build tag `ze_vpp`. | not written |
| `dataplane-vpp-refuses-ipsec` | `test/parse/dataplane-vpp-refuses-ipsec.ci` | Updated contract: `interface backend vpp` with `vpn ipsec` omitting `backend` refuses with `vpn ipsec backend "kernel"` and `set vpn ipsec backend vpp` (requires blinded `ze-test-judge` approval). | existing (update) |
| `dataplane-vpp-ipsec-refuses-start` | `test/plugin/dataplane-vpp-ipsec-refuses-start.ci` | Updated contract: `ze start` leaves mismatched `vpn ipsec` off and reports `doctor-dataplane-mismatch` with `vpn ipsec backend "kernel"` and `set vpn ipsec backend vpp` (requires blinded `ze-test-judge` approval). | existing (update) |

### Interop Tests (Scope: config)
N-A: Scope is `config`; no IKEv2, ESP, AH, or peer wire behavior changes. Real-VPP ESP decryption, SPD policy-interface binding, L4 matching, and SAD/SPD readback were already proven on live VPP v26.06 in closed prerequisite specs `e24a067fea`, `19c98bc703`, and `e5f4203c4b`.

## Subsystems changed
- `internal/component/ike/ipsec/yang` - add `leaf backend` (`type string; default "kernel";`) under `vpn ipsec` in `ze-ipsec-conf.yang`
- `internal/component/ike/ipsec` - add `Backend` field on `IPsecConfig` and parse `vpn ipsec backend` (defaulting to `"kernel"`)
- `internal/component/ike/dataplane` - rename `"xfrm"` registration to `"kernel"`, separate production backends (`RegisterProduction` + `RegisteredBackends()`), and register pure static backend capability metadata for offline and cross-switch verification
- `internal/component/ike/engine` - replace fixed-plane `DataPlaneFeatures` with `OptionalDependencies`, `ConfigNeeds`, and `DataPlaneSelector`; wire `ikeDataplaneNameFor(cfg)`, startup backend loading, live reload backend switching with rollback, backend-aware offline/online verify, `doctor_pmtu_disc`, and test updates
- `internal/component/kernelcap` - update `IPsecInUse` to return `false` when `vpn ipsec backend` selects a non-`"kernel"` backend
- `internal/plugins/ospf` - update `defaultDataplaneSource` from `dataplane.GetOrLoad("xfrm")` to `dataplane.GetOrLoad("kernel")` and update Linux integration test loads

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang`: add `leaf backend` (`type string; default "kernel";`) under `container vpn { container ipsec { ... } }`, matching sibling selectors in `ze-iface-conf.yang`, `ze-firewall-conf.yang`, and `ze-traffic-control-conf.yang`. |
| YANG validation constraints | Yes | `type string; default "kernel";` with `ze:help` and distinct `description`. Dynamic validation against registered backends comes from `DataPlaneSelector.RegisteredBackends` and `ConfigNeeds` (never a hardcoded YANG `enumeration`). |
| YANG custom validators | No | Sibling selectors (`interface backend`, `firewall backend`, `traffic control backend`) use `DataPlaneSelector` + `ConfigNeeds` rather than `ze:validate` so `evaluateDataPlaneVerdict` and `refuseAbsentOptionalProviders` produce one unified verdict across validate, commit, reload, start, and doctor. |
| CLI commands/flags | No | No CLI verbs or flags added; operators use standard config mode `set vpn ipsec backend <kernel\|vpp>`. |
| CLI grammar (keyword before value) | N-A | No new CLI command added. |
| Editor autocomplete | Yes | Automatic YANG leaf completion for `vpn ipsec backend` via compiled YANG schema (same as sibling `interface backend`, `firewall backend`, `traffic control backend`). |
| Functional test for new RPC/API | Yes | `test/ipsec/ipsec-dataplane-selector.ci` and `test/ipsec/ipsec-dataplane-selector-novpp.ci`, plus updated `test/parse/dataplane-vpp-refuses-ipsec.ci` and `test/plugin/dataplane-vpp-ipsec-refuses-start.ci`. |
| Pipe completeness | N-A | No new show/operational command output added. |
| Env var registration | No | `ze.test.ike.dataplane` is already registered `Private: true` in `internal/component/ike/engine/testport.go`; no new env var is added (operator setting belongs in YANG per `ai/rules/config.md`). |
| Doctor check for runtime dependencies | Yes | Existing `dataplane-compatibility` (`doctor-dataplane-mismatch`) automatically evaluates `ike`'s `DataPlaneSelector`; `ipsec-no-pmtu-disc` (`doctor_pmtu_disc.go`) and `kernel-capability-ipsec` (`kernelcap.IPsecInUse`) are updated to respect `vpn ipsec backend`. No new doctor code is needed. |
| Doctor code per problem class | Yes | Cross-plane mismatch and unknown/retired backend names report under existing `doctor-dataplane-mismatch`; unmet `ConfigNeeds` fail at config load before doctor; PMTU-disc stays `doctor-ipsec-no-pmtu-disc`; kernel XFRM stays `doctor-ipsec-xfrm-unavailable` / `doctor-ipsec-xfrm-unknown` (skipped for VPP). |
| Prometheus counters/metrics | No | Existing `ze_ipsec_dataplane_sa_count` and `ze_ipsec_dataplane_drift` read whichever dataplane is active (`dataplane.Get()`), already supporting both `kernel` and `vpp`. |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not a BGP family change. |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/ikev2-engine.md` (document `vpn ipsec backend` selector supporting `kernel` default and `vpp` post-release under `ze_vpp`). |
| 2 | Config syntax changed? | Yes | `docs/guide/dataplane-features.md` (regenerated by `./le doc yang-contract update`), `docs/guide/ipsec.md`, `docs/guide/vpp.md`. `docs/guide/configuration.md` and `docs/architecture/config/syntax.md` checked via grep: unaffected (no grammar change, and `configuration.md` only summarizes policy-group IPsec leaves). |
| 3 | CLI command added/changed? | No | Checked: no CLI operational commands changed. |
| 4 | API/RPC added/changed? | No | Checked: no RPCs added or changed. |
| 5 | Plugin added/changed? | No | `ike` plugin already exists; its registration changes from fixed-plane to selector (reflected in `docs/guide/dataplane-features.md`). |
| 6 | Has a user guide page? | Yes | `docs/guide/ipsec.md` (remove "IPsec programs Linux kernel XFRM states and policies only" and "No configuration selects the VPP dataplane backend yet"; document `vpn ipsec backend kernel\|vpp`, VPP prerequisites and limits, and note VPP is post-release/unsupported in first release) and `docs/guide/vpp.md` (document `vpn ipsec backend vpp` beside `interface`, `firewall`, and `traffic control` selectors). |
| 7 | Wire format changed? | No | No wire format changes. |
| 8 | Plugin SDK/protocol changed? | No | Uses existing `registry.DataPlaneSelector`, `registry.ConfigNeed`, and SDK config callbacks unchanged. |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | No normative RFC behavior changes, but `standards/rfc/short/rfc4301.md` Architecture Overview prose names the `"xfrm"` backend and states "No configuration selects the `vpp` backend"; update that prose in Phase 4 alongside the code so it stays truthful. |
| 10 | Test infrastructure changed? | No | Existing `.ci` runner and `ze.test.ike.dataplane` override unchanged. |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Checked `docs/comparison.md`, `website/compare/nos.md`, `website/compare/nos/*.md`: none claim IPsec lacks a VPP backend selector; `website/compare/nos.md` already notes VPP is excluded from first release. |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ike/ipsec-3-data-model.md` (document `IPsecConfig.Backend`), `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (update `Load("xfrm")` / `GetOrLoad("xfrm")` and `vpn ipsec` fixed-plane text to `"kernel"` and `vpn ipsec backend`), `docs/architecture/ike/ipsec-dataplane-inspection.md` (verify no stale `"xfrm"` registration references), `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md` (verify OSPF shared dataplane text matches `GetOrLoad("kernel")`). |
| 13 | Route metadata keys added/changed? | No | No route metadata changes. |
| 14 | Prometheus counters added/changed? | No | No metric changes. |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | Checked: plugin name (`ike`), events, sends, commands, and capability codes unchanged (only `DataPlaneFeatures` -> `DataPlaneSelector` + `ConfigNeeds`, reflected in `docs/guide/dataplane-features.md`). |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Checked via `./le spec citation anchors spec plan/post-release/features/spec-ipsec-dataplane-selector.md`: update `docs/architecture/ike/ipsec-3-data-model.md`, `docs/architecture/ike/ipsec-7-ikev2-engine.md` (note backend loading in `runEngine`), `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `docs/guide/ipsec.md`, `docs/guide/vpp.md`, `docs/guide/dataplane-features.md`, `features/ikev2-engine.md`, and `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md`; other anchored docs (`docs/architecture/doctor-and-health-checks.md`, `docs/guide/operations.md`, `docs/architecture/ike/ipsec-10-cli-diag.md`, `docs/architecture/ike/ipsec-dataplane-inspection.md`) remain accurate as verified. |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/ipsec.md` and `docs/guide/vpp.md` updated to show `vpn ipsec backend vpp` alongside `interface backend vpp`, `interface <wan>`, `unmatched bypass`, and `icmp-error-check false`. |

### Public Pages
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/ikev2-engine.md` | Currently describes only Linux XFRM netlink programming; needs `vpn ipsec backend` (`kernel` default, `vpp` post-release under `ze_vpp`). | Phase 4 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/dataplane-features.md`, `docs/guide/ipsec.md`, `docs/guide/vpp.md` | `dataplane-features.md` lists `ike` under Fixed-Plane Features (`kernel` only) instead of Data-Plane Selectors (`vpn ipsec backend`); `ipsec.md` states "IPsec programs Linux kernel XFRM states and policies only" and "No configuration selects the VPP dataplane backend yet"; `vpp.md` omits `vpn ipsec backend vpp` from VPP backend setup. | Phase 4 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: rg -n 'vpn ipsec\|ipsec.*backend' website/use-cases/ website/faq/ website/labs/ website/guides/` (only `website/use-cases/site-to-site-vpn/index.md` notes `interface xfrm` requires `backend kernel`, which remains true). News fragment `website/changes/fragments/ipsec-dataplane-selector.md` added at closure. | No website guide or use-case page becomes wrong; add change fragment at closure. | Phase 4 / closure |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: rg -n 'ipsec\|xfrm\|vpp' docs/comparison.md website/compare/` | No comparison table makes a false claim about IPsec backend selection (`website/compare/nos.md` already notes VPP is post-release). | N-A |
| Wiki (`grep -il "ipsec" ../wiki/*.md`) | Wiki pages synced from `docs/guide/ipsec.md`, `docs/guide/vpp.md`, and `docs/guide/dataplane-features.md` (`../wiki` checkout is outside this workspace sandbox; `/ze-doc-update` syncs from `docs/` at the next update report) | Follows `docs/guide/` changes at wiki sync. | wiki sync |

## Design presentation

### What changes

Operators can now select the IPsec dataplane backend directly in configuration
through `vpn ipsec backend` (`kernel` by default, or `vpp` on `ze_vpp` builds),
using the exact same `kernel`/`vpp` data-plane selector pattern as
`interface backend`, `firewall backend`, and `traffic control backend`.

The Linux XFRM dataplane registration is renamed from `"xfrm"` to `"kernel"`
with no alias, test-only backends (`noop`, `recording*`) are excluded from
operator-selectable production backends while `ze.test.ike.dataplane` remains
the highest-precedence private test override, and `ike` replaces its kernel-only
fixed-plane registration with `OptionalDependencies`, `ConfigNeeds`, and
`DataPlaneSelector`. Both offline `ze config validate` and online commits
enforce VPP's dataplane requirements (`vpn ipsec interface` required,
`unmatched bypass`, `icmp-error-check false`, no `df-bit set`, no volume
lifetimes), `kernelcap.IPsecInUse` and `doctor_pmtu_disc` stop flagging Linux
XFRM checks when `backend vpp` is selected, and live config reloads can switch
IPsec backends cleanly with rollback.

High-level integration diagram:

```text
  vpn ipsec backend <kernel|vpp>  (ze-ipsec-conf.yang, default "kernel")
          │
          ├──► config/optional_provider.go (ConfigNeeds: vpp → plugin "vpp" / tag ze_vpp)
          ├──► config/dataplane_verdict.go (DataPlaneSelector: match interface backend,
          │                                 refuse unknown/retired "xfrm",
          │                                 start-time exclusion → doctor-dataplane-mismatch)
          ├──► kernelcap.IPsecInUse(tree)  (skip Linux XFRM probes when backend != "kernel")
          │
          ▼
  ike/engine (OnConfigure / OnConfigVerify / OnConfigApply / OnConfigRollback)
          │   ikeDataplaneNameFor(cfg): ze.test.ike.dataplane > cfg.Backend > "kernel"
          │
          ├──► dataplane.BackendCapabilitiesFor(name)  (offline & cross-switch verify)
          └──► dataplane.Load(name) ──► "kernel" (Linux XFRM, register.go)
                                    └──► "vpp"   (GoVPP, register_vpp.go, //go:build ze_vpp)
                                    └──► "noop" / "recording*" (private test override only)

  ospf/ipsec_install.go ──► dataplane.GetOrLoad("kernel")  (RFC 4552 Linux XFRM)
```

### Before and after

1. **Selecting VPP IPsec in configuration**
   - Before: no `vpn ipsec backend` leaf exists. Any `vpn ipsec` block under
     `interface backend vpp` is unconditionally refused at validate/commit with
     `vpn ipsec cannot run with interface backend "vpp"` / `fix: set interface backend kernel`.
   - After: operator writes:
     ```text
     interface {
         backend vpp;
         ethernet wan0 { unit 0 { ipv4 { address 192.0.2.1/24; } } }
     }
     vpn {
         ipsec {
             backend vpp;
             interface wan0;
             unmatched bypass;
             ike-group IKE-VPP { proposal 1 { encryption aes256gcm; hash sha256; dh-group 14; } }
             esp-group ESP-VPP { proposal 1 { encryption aes256gcm; } }
             site-to-site {
                 peer branch-1 {
                     ike-group IKE-VPP;
                     esp-group ESP-VPP;
                     local-address auto;
                     remote-address 203.0.113.2;
                     icmp-error-check false;
                     authentication { mode pre-shared-secret; pre-shared-secret example-key; }
                 }
             }
         }
     }
     ```
     `ze config validate` accepts the configuration, starts `vpp` before `ike`,
     loads the `"vpp"` dataplane backend, and skips Linux XFRM kernel capability
     and `net.ipv4.ip_no_pmtu_disc` checks.

2. **Omitting `vpn ipsec backend` under `interface backend vpp`**
   - Before: `vpn ipsec cannot run with interface backend "vpp"` /
     `fix: set interface backend kernel`.
   - After: `vpn uses vpn ipsec backend "kernel", and interface backend is "vpp"` /
     `fix: set vpn ipsec backend vpp` at validate, commit, and reload; at daemon
     start, `vpn` is left off in memory and reported under
     `doctor-dataplane-mismatch` with the same fix.

3. **Writing retired/implementation name `vpn ipsec backend xfrm` (or `noop` / `bogus`)**
   - Before: leaf did not exist (`unknown leaf: backend`).
   - After: `vpn ipsec backend "xfrm" names no backend this build registers` /
     `the backends are kernel, vpp` / `fix: set vpn ipsec backend kernel`.

4. **Writing `vpn ipsec backend vpp` on a `!ze_vpp` build**
   - Before: leaf did not exist.
   - After: `config: "vpn ipsec backend vpp" needs plugin vpp, and this build does not include it` /
     `fix: rebuild ze with build tag ze_vpp added to its -tags list, or remove "vpn ipsec backend vpp" from the config`.

5. **Writing `vpn ipsec backend vpp` with VPP-unsupported options at `ze config validate`**
   - Before: offline `ze config validate` always checked against `"xfrm"`, so
     missing `vpn ipsec interface`, `unmatched discard`, `life-bytes`, and
     `icmp-error-check true` were not caught for VPP until runtime.
   - After: `ze config validate` checks `vpp`'s registered capabilities and
     refuses each unsupported option upfront with its exact `set`/`delete` fix.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Name the default plane `"xfrm"` or keep `"xfrm"` as a compatibility alias for `"kernel"`. | Directly forbidden by the 2026-11-23 `core-design.md` ruling ("Every data-plane selector names the plane it programs, `kernel` or `vpp`... forbids an implementation name as a selector value, a backend registration name or a plane name, and an alias or a conversion") and `ai/rules/no-layering.md`. |
| Use a YANG `enumeration` (`enum kernel; enum vpp;`) on `vpn ipsec backend`. | Hardcodes the backend list in YANG instead of deriving it from `dataplane.RegisteredBackends()`, breaking `ai/rules/principles.md` ("New features register themselves") and diverging from `interface backend`, `firewall backend`, and `traffic control backend` which all use `type string; default "kernel";` with `DataPlaneSelector` + `ConfigNeeds`. |
| Refuse live `vpn ipsec backend` changes across config reload (requiring daemon restart). | Diverges from `iface`, `firewall`, and `traffic`, all of which switch backends cleanly on reload with rollback; `DataPlaneSelector` requires all active data-plane selectors to move together in one commit. |
| Expose all `dataplane.Register` keys in `RegisteredBackends()` and filter `"noop"` by name in `config`. | Violates modularity (`config` must never name IPsec test fixtures) and would leak `zetest` `"recording*"` and unit-test fake backends into `RegisteredBackends()` and generated docs. `RegisterProduction` cleanly separates production backends from test fixtures inside `dataplane`. |
| Set `DataPlaneSelector.Roots` to `["vpn/ipsec"]` instead of `["vpn"]`. | `ike` owns `ConfigRoots: ["vpn"]`; removing `"vpn/ipsec"` alone at `LoadConfigForStart` would leave an empty `"vpn"` container behind, diverging from `iface`, `firewall`, and `traffic` which all set `DataPlaneSelector.Roots` equal to `ConfigRoots`. |

### Documents departed from

none

### Choices for Thomas

none

## Implementation Steps

1. **Phase 1: Wiring (MANDATORY FIRST)** -- YANG leaf, `IPsecConfig.Backend`, production backend registry (`"kernel"` / `"vpp"`), `ike` `DataPlaneSelector` + `ConfigNeeds`, and failing wiring tests
   - Add `leaf backend` (`type string; default "kernel";`) under `vpn ipsec` in `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang`.
   - Add `Backend string` to `IPsecConfig` (`internal/component/ike/ipsec/types.go`), parse it in `ParseIPsecConfigWithGroups` (`config.go`, default `"kernel"`), leave empty in `EmptyConfig()`, and verify `isEmptyIPsecConfig` treats `Backend` consistently.
   - In `internal/component/ike/dataplane`: rename `"xfrm"` registration to `"kernel"`, introduce `RegisterProduction` + `RegisteredBackends()` (returning sorted production backends only), and add `BackendCapabilities` / `BackendCapabilitiesFor` (replacing/generalizing `MarkPolicyInterfaceRequired` while keeping `BackendRequiresPolicyInterface` delegating to it).
   - In `internal/component/ike/engine/register.go`: replace `DataPlaneFeatures` with `OptionalDependencies: []string{"vpp"}`, `ConfigNeeds`, and `DataPlaneSelector`.
   - Write failing wiring unit tests (`TestParseIPsecConfigBackend`, `TestRegisteredBackendsExcludesTestBackends`, `TestIKESelectorRegistrationAndVerdict`, `TestIKEConfigNeedRefusesVPPWithoutProvider`) and confirm they fail before implementation and pass after.

2. **Phase 2: Engine Backend Resolution, Startup Load, Live Reload Switch, Verify, Doctor, Kernelcap, and OSPF Caller**
   - In `internal/component/ike/engine/testport.go`: add `ikeDataplaneNameFor(cfg *ipsec.IPsecConfig)` returning `ze.test.ike.dataplane` if set, else `cfg.Backend` if non-empty, else `"kernel"`; update `ikeDataplaneName()` to delegate to `ikeDataplaneNameFor(nil)`.
   - In `internal/component/ike/engine/register.go` and `apply.go`: parse `cfg` in `OnConfigure` before calling `ensureInitialized(wantName)` (preserving Stage 1 abort inertness); add clean live reload backend switching (stop peers, release old SPD, close old backend, load new backend, reset SPD state, apply `cfg`, with previous-backend reload on error/rollback).
   - In `internal/component/ike/engine/config.go` and `config_verify_commit.go`: wire `ikeDataplaneNameFor(cfg)` into `validateIPsecSections` and `verifyIPsecCommit`; enforce static `BackendCapabilitiesFor(wantName)` offline and on cross-backend reload switches (while preserving live `dp` checks on same-backend commits and `kernel` offline DSCP behavior for `test/parse/ipsec-dscp-map.ci`).
   - In `internal/component/ike/engine/doctor_pmtu_disc.go`: switch `ikeDataplaneName() != "xfrm"` to `ikeDataplaneNameFor(cfg) != "kernel"`.
   - In `internal/component/kernelcap/predicate.go`: update `IPsecInUse(tree)` to return `false` when `vpn ipsec backend` is set to a non-`"kernel"` value.
   - In `internal/plugins/ospf/ipsec_install.go`: update `defaultDataplaneSource` from `dataplane.GetOrLoad("xfrm")` to `dataplane.GetOrLoad("kernel")` (keeping `link.Type == "xfrm"` untouched).
   - Tests: `TestVPPBackendCapabilitiesStatic`, `TestIKEDataplaneNameForPrecedence`, `TestValidateIPsecSectionsEnforcesVPPBackendCapabilities`, `TestIKEEngineLoadsConfiguredBackend`, `TestIKEEngineReloadSwitchesBackend`, `TestIKEEngineReloadBackendSwitchRollback`, `TestNoPMTUDiscDoctorSkipsNonKernelBackend`, `TestIPsecInUseFalseForVPPBackend`, `TestOSPFv3DefaultDataplaneLoadsKernel`.

3. **Phase 3: Test Maintenance (Blinded `ze-test-judge` Approval) & New Functional `.ci` Suites**
   - Obtain independent blinded `ze-test-judge` approval before modifying the 13 RFC-tagged Linux integration test files (`dataplane.Load("xfrm")` -> `dataplane.Load("kernel")`), `rfc4301_volume_lifetime_test.go`, and the two updated `.ci` files (`test/parse/dataplane-vpp-refuses-ipsec.ci` and `test/plugin/dataplane-vpp-ipsec-refuses-start.ci`).
   - Update all remaining non-RFC `"xfrm"` backend-name test calls (`dataplane_test.go`, `testport_test.go`, `mobike_route_linux_test.go`, `dynamic_wan_integration_linux_test.go`, `child_forward_policy_linux_test.go`, `child_policy_delete_integration_linux_test.go`).
   - Add `test/ipsec/ipsec-dataplane-selector.ci` and `test/ipsec/ipsec-dataplane-selector-novpp.ci` following `ai/patterns/functional-test.md`.

4. **Phase 4: Documentation & Generated Data-Plane Matrix**
   - Regenerate `docs/guide/dataplane-features.md` via `./le doc yang-contract update` (run by main thread).
   - Update `features/ikev2-engine.md`, `docs/guide/ipsec.md`, `docs/guide/vpp.md`, `docs/architecture/ike/ipsec-3-data-model.md`, `docs/architecture/ike/ipsec-7-ikev2-engine.md`, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md`, and `standards/rfc/short/rfc4301.md` (Architecture Overview prose).
   - Prepare `website/changes/fragments/ipsec-dataplane-selector.md` at closure.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-5 has an implementation and test at file and symbol. |
| Feature completeness | Every user story (1..6) works end to end from config input through `ze config validate`, `ze start`, and live reload. |
| Correctness | `"xfrm"` is never accepted or aliased as a selector value; `"noop"` and `"recording*"` never appear in `RegisteredBackends()`; `ze.test.ike.dataplane` still outranks `cfg.Backend`; `link.Type == "xfrm"` in OSPF stays untouched; Stage 1 abort inertness still holds. |
| Naming | YANG leaf is `vpn ipsec backend`, Go field is `IPsecConfig.Backend`, plane values are `"kernel"` and `"vpp"` (matching `interface backend`, `firewall backend`, `traffic control backend`). |
| Data flow | `config` discovers `ike`'s selector and `ConfigNeed` purely through `registry`; no hardcoded `"ike"` or `"vpn"` names added in `internal/component/config/`. |
| Operator errors and doctor codes | Every refusal is an `opererr` or `unmetConfigNeedError` with its exact fix on the last line; `doctor-dataplane-mismatch`, `doctor-ipsec-no-pmtu-disc`, and `doctor-ipsec-xfrm-unavailable` fire only on their true target backends. |
| Rule: `ai/rules/no-layering.md` | `"xfrm"` registration is replaced cleanly by `"kernel"` with zero compatibility alias or fallback. |
| Rule: `ai/rules/testing.md` | Blinded `ze-test-judge` approval recorded before editing any RFC-tagged test file or updating the two existing VPP/IPsec `.ci` expectation files. |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `vpn ipsec backend` leaf in `ze-ipsec-conf.yang` | `rg -n 'leaf backend' internal/component/ike/ipsec/yang/ze-ipsec-conf.yang` and `./le doc yang-contract help-shape` |
| Production backend registration (`"kernel"`, `"vpp"`) with zero `"xfrm"` registration left | `rg -n 'Register\("xfrm"\|Load\("xfrm"\|GetOrLoad\("xfrm"' internal/` returns empty; `./le test unit pkg path ./internal/component/ike/dataplane/` |
| `ike` `DataPlaneSelector` + `ConfigNeeds` + live reload switch + `kernelcap.IPsecInUse` | `./le test unit pkg path ./internal/component/ike/ipsec/ ./internal/component/ike/engine/ ./internal/component/kernelcap/ ./internal/plugins/ospf/` (both default `ze_vpp` and `-tags ""` `!ze_vpp` where applicable) |
| End-to-end functional proofs | `./le test functional ipsec`, `./le test functional parse`, `./le test functional plugin` |
| Generated `docs/guide/dataplane-features.md` and updated public/architecture docs | `./le doc check all` |

### Security Review Checklist
| Check | What to look for |
|-------|------------------|
| Input validation | Unknown, retired (`xfrm`), or test-only (`noop`, `recording*`) values written to `vpn ipsec backend` MUST fail closed at `ze config validate`, commit, reload, and `ze start` — never silently fall back to `kernel` or accept `noop` in production. |
| Fail-closed dataplane selection | A `!ze_vpp` build MUST refuse `vpn ipsec backend vpp` at config load before starting `ike`; a VPP config omitting `vpn ipsec interface` or requesting unenforced `unmatched discard` / `icmp-error-check true` / `life-bytes` MUST refuse rather than running unprotected traffic. |
| Rollback safety on live backend switch | A failed backend switch on reload MUST NOT leave peers stopped or SPD entries dropped without restoring the previous backend and configuration. |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup (via `ze-test-judge` if RFC-tagged or golden) |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- `dataplane.RegisteredBackends()` must track production backends separately from `dataplane.Register`, because `register.go` registers `"noop"`, `zetest` builds register four `"recording*"` fixtures, and unit tests register ephemeral fake backends.
- `kernelcap.IPsecInUse` was previously unconditional on any `vpn ipsec` peer or `remote-access` block; once `vpn ipsec backend vpp` is operator-selectable, `IPsecInUse` must mirror `MPLSInUse` and `SRv6InUse` by returning `false` for non-`"kernel"` backends.
- `test/parse/ipsec-dscp-map.ci` validates `dscp-map 63` offline under default `kernel` and delegates Linux kernel DSCP refusal to online `test/ipsec/ipsec-dscp-map-linux-refused.ci`, so kernel offline capability metadata must not break that existing contract while VPP registers its full static capability checks.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Rename `"xfrm"` backend registration to `"kernel"` with no alias, and expose `vpn ipsec backend` (`type string; default "kernel";`). | Keep `"xfrm"` as selector value or alias; use a YANG `enumeration`. | Directly required by 2026-11-23 `core-design.md` ruling and `ai/rules/no-layering.md`; matches `interface backend`, `firewall backend`, and `traffic control backend` identically. |
| Separate `RegisterProduction` from `Register` so `RegisteredBackends()` returns only `"kernel"` and (under `ze_vpp`) `"vpp"`. | Filter `"noop"` by name or return all keys of `backends`. | Prevents `zetest` `"recording*"` fixtures and test fakes from leaking into operator-accepted values, error messages, or generated `dataplane-features.md`. |
| Use `DataPlaneSelector.Roots: []string{configRootVPN}` (`"vpn"`). | Use `[]string{"vpn/ipsec"}`. | Matches `ike`'s `ConfigRoots` and all three sibling selectors (`iface`, `firewall`, `traffic`), ensuring `LoadConfigForStart` cleanly prunes `vpn` and prevents `ike` from auto-loading on mismatch. |
| Support live reload backend switching in `ike` (stop peers, release SPD, close old backend, load new backend, apply, with previous-backend rollback). | Refuse live backend switches and require daemon restart. | Matches `iface`, `firewall`, and `traffic` so all data-plane selectors can move together in one commit. |
| Register pure static VPP capability metadata in `dataplane` (`register_vpp.go`) for offline `ze config validate` and cross-backend reload verification. | Only check VPP limits after VPP backend is loaded at runtime; or hardcode `if name == "vpp"` in `engine`. | Fails closed upfront at `ze config validate` without violating registration-over-hardcoding or breaking `test/parse/ipsec-dscp-map.ci` on kernel. |

## Known Limitations

- VPP IPsec itself remains a post-release feature (`ai/META-DECISIONS.md`: first release supports only the Linux kernel dataplane).
- VPP backend limitations already documented in `docs/guide/ipsec.md` and `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` remain unchanged by this selector spec: VPP does not implement transport mode, node-wide `unmatched discard`, `icmp-error-check true`, `df-bit set`, `vti bind` (`interface xfrm`), or `esp-group` volume lifetimes (`life-bytes` / `life-packets`); each is refused cleanly.
- OSPFv3 RFC 4552 manual IPsec remains Linux kernel XFRM only (`dataplane.GetOrLoad("kernel")`).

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
- [ ] AC-1..AC-5 all demonstrated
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
- [ ] Boundary tests for all numeric inputs (N-A: no numeric inputs)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: config-only scope)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
- **YANG schema & data model (`84fe239224`):** Added `leaf backend` (`type string; default "kernel";`) under `vpn ipsec` in `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang`, added `IPsecConfig.Backend` in `internal/component/ike/ipsec/types.go`, parsed `backend` (defaulting to `"kernel"` when `vpn ipsec` is present, empty on `EmptyConfig`) in `internal/component/ike/ipsec/config.go` (`ParseIPsecConfigWithGroups`), and updated `IPsecConfig.Changed` to report `"backend"` plus all peers and `remote-access` when `Backend` changes.
- **Production dataplane registry & static capabilities (`84fe239224`):** Renamed `"xfrm"` registration to `"kernel"` via `RegisterProduction` in `internal/component/ike/dataplane/register.go` (no alias or fallback), registered `"vpp"` via `RegisterProduction` and static capabilities (`PolicyInterfaceRequired`, `CatchAllUnavailable`, `SACountersUnavailable`, `SAOptionsCheck: vppValidateSAOptions`) in `internal/component/ike/dataplane/register_vpp.go` (`//go:build ze_vpp`), exposed `RegisteredBackends` returning sorted production backends only (excluding `"noop"`, `zetest` `"recording*"`, and test fakes), and extracted pure `vppValidateSAOptions` in `internal/component/ike/dataplane/vpp.go`.
- **IKE selector registration, startup load, reload switch, verify, doctor, kernelcap, OSPF (`84fe239224`):** Replaced `ike`'s fixed-plane `DataPlaneFeatures` with `OptionalDependencies: ["vpp"]`, `ConfigNeeds` (`["vpn", "ipsec", "backend"] == "vpp"` -> `["vpp"]`), and `DataPlaneSelector` (`LeafPath: "/vpn/ipsec/backend"`, `Roots: ["vpn"]`, `RegisteredBackends: dataplane.RegisteredBackends`) in `internal/component/ike/engine/register.go` (`init`); added `ikeDataplaneNameFor` in `testport.go`; parsed `cfg` before calling `ensureInitialized` in `OnConfigure` (preserving Stage 1 abort inertness); added `applyReloadWithBackendSwitch`, `teardownForBackendSwitchLocked`, and `restoreBackendLocked` in `apply.go`; wired `verifyStaticBackendCapabilities` (`config_verify_commit.go`) and `verifyPeerSAOptionsStatic` (`sa_options.go`) into `validateIPsecSections` (`config.go`) and `verifyIPsecCommit`; updated `checkIPsecNoPMTUDisc` (`doctor_pmtu_disc.go`) to skip non-`"kernel"` backends; updated `kernelcap.IPsecInUse` (`internal/component/kernelcap/predicate.go`) to return `false` for non-`"kernel"` backends; updated `ospf.defaultDataplaneSource` (`internal/plugins/ospf/ipsec_install.go`) to call `dataplane.GetOrLoad("kernel")` while preserving netlink `link.Type == "xfrm"` in `ipsecXFRMDevice`.
- **Test maintenance & functional `.ci` suites (`5c9980333f`, `b12507a4a2`):** Updated all 18 Linux integration test files (`15` in `internal/component/ike/engine/`, `2` in `internal/plugins/ospf/`, `1` in `internal/plugins/policyroute/`) from retired `"xfrm"` to `"kernel"`, updated `test/parse/dataplane-vpp-refuses-ipsec.ci` and `test/plugin/dataplane-vpp-ipsec-refuses-start.ci` with 6 blinded `ze-test-judge` approvals (`Weakening-approved:` trailers), and promoted `test/ipsec/ipsec-dataplane-selector.ci` and `test/ipsec/ipsec-dataplane-selector-novpp.ci`.
- **Documentation & matrix regeneration (`32099d4b6c` + closure Step 4):** Regenerated `docs/guide/dataplane-features.md` (`./le doc yang-contract update`), updated `features/ikev2-engine.md` (including renewed `2026-12-27` `Doc review`), `docs/guide/ipsec.md`, `docs/guide/vpp.md`, `docs/architecture/ike/ipsec-3-data-model.md`, `docs/architecture/ike/ipsec-7-ikev2-engine.md`, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md`, `standards/rfc/short/rfc4301.md`, `ai/digests/ipsec-ike.md`, cleared all dangling path citations in `ipsec-8-ikev2-child-xfrm.md` and `plan/post-release/features/spec-ipsec-spd-final-discard-vpp-ospf.md`, and prepared `website/changes/fragments/ipsec-dataplane-selector.md`.

### Bugs Found/Fixed
- **Review Gate Run 1 `code-1` (BLOCKER, fixed and verified in Run 2):** Deleting `vpn ipsec` (`ipsec.EmptyConfig`, `Backend == ""`) via reload while `state.loadedBackend == "vpp"` caused `ikeDataplaneNameFor` to return `"kernel"`, making `applyReloadWithBackendSwitch` tear down VPP, load Linux XFRM (`"kernel"`), and call `installUnmatched(xfrmBackend, SPActionBypass)`. Fixed by introducing `reloadTargetBackend(cfg, loaded)` (`internal/component/ike/engine/testport.go`) used by both `verifyIPsecCommit` (`config_verify_commit.go`) and `staging.apply` (`register.go`), keeping `loaded` on `isEmptyIPsecConfig(cfg)` so teardown stops peers, removes SPD entries, and calls `SetPolicyInterface("")` without switching to `"kernel"`. Covered by `TestReloadTargetBackend` (`testport_test.go`) and `TestIKEEngineReloadDeleteIPsecKeepsActiveBackend` (`backend_selector_test.go`), plus updated `docs/architecture/ike/ipsec-7-ikev2-engine.md` (`reloadTargetBackend` anchor).
- **Review Gate Run 1 `code-2` (ISSUE, fixed and verified in Run 2):** Updated stale `leaf icmp-error-check` `description` in `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang` to name `vpn ipsec backend vpp` (with `ze.test.ike.dataplane` as private test override).
- **Closure Step 4 `doc-1` / `doc-2` (fixed and verified in Run 2):** Renewed `Doc review` in `features/ikev2-engine.md` to `2026-12-27` (required because `32099d4b6c` edited `Docs: docs/guide/ipsec.md`), cleared all 4 dangling path citations to `spec-ipsec-dataplane-selector` in `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` and `plan/post-release/features/spec-ipsec-spd-final-discard-vpp-ospf.md`, and added `website/compare/nos/security.md` to `checked:` in `website/changes/fragments/ipsec-dataplane-selector.md` after reading it against `./le doc pages list spec ipsec-dataplane-selector`.

### Documentation Updates
- `docs/guide/dataplane-features.md` (`32099d4b6c`): regenerated via `./le doc yang-contract update` (`E_GEN=0`); moved `ike` from Fixed-Plane Features to Data-Plane Selectors (`vpn ipsec backend`).
- `features/ikev2-engine.md` (`32099d4b6c` + closure): documented `vpn ipsec backend` (`kernel` default, `vpp` post-release under `ze_vpp`) with source anchors on `engine/register.go`, `dataplane/register.go`, `dataplane/register_vpp.go`; renewed `Doc review` to `2026-12-27`.
- `docs/guide/ipsec.md` (`32099d4b6c`): replaced fixed-plane kernel-only prose with `vpn ipsec backend` (`kernel`/`vpp`), VPP example and static capability limits, and source anchors (`ze-ipsec-conf.yang`, `engine/register.go`, `dataplane/register_vpp.go`, `engine/config_verify_commit.go`, `config/dataplane_verdict.go`).
- `docs/guide/vpp.md` (`32099d4b6c`): documented `vpn ipsec backend vpp` beside `interface`, `firewall`, and `traffic control` selectors.
- `docs/architecture/ike/ipsec-3-data-model.md`, `ipsec-7-ikev2-engine.md` (including `reloadTargetBackend`), `ipsec-8-ikev2-child-xfrm.md`, `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md`, `standards/rfc/short/rfc4301.md`, `ai/digests/ipsec-ike.md` (`32099d4b6c` + closure): updated for `IPsecConfig.Backend`, `"kernel"` backend registration, `DataPlaneSelector` + `ConfigNeeds`, live reload backend switching and empty-config teardown, and cleared dangling path citations.
- `./le doc check all`, `./le doc ste check` (`0` habit growth across all changed docs), and `./le doc yang-contract help-shape` (`6070/6070` config nodes PASS): verified green.
- Public pages: `features/ikev2-engine.md` (`32099d4b6c` + closure), `docs/guide/dataplane-features.md` / `docs/guide/ipsec.md` / `docs/guide/vpp.md` (`32099d4b6c`), `website/changes/fragments/ipsec-dataplane-selector.md` (`checked: website/use-cases/site-to-site-vpn/index.md, website/compare/nos/security.md` — both read and verified accurate); `compare: none` verified by `./le doc pages list spec ipsec-dataplane-selector` and `rg -n 'vpn ipsec|ipsec.*backend' docs/comparison.md website/compare/`.
- Wiki pages left behind until next wiki sync (`/ze-doc-update`): wiki pages synced from `docs/guide/ipsec.md`, `docs/guide/vpp.md`, and `docs/guide/dataplane-features.md` (reported from `./le doc pages list spec ipsec-dataplane-selector` / `wiki=` line of `./le commit create`).

### Deviations from Plan
- Test file names: `TestVPPBackendCapabilitiesStatic` lives in `internal/component/ike/dataplane/vpp_capabilities_test.go` (plan wrote `register_vpp_test.go`), and the engine selector tests live in `internal/component/ike/engine/backend_selector_test.go` and `backend_selector_vpp_test.go` (plan wrote `dataplane_selector_test.go`). All planned test functions exist under their exact planned names, plus additional tests (`TestIKEVPPSelectorVerdict`, `TestValidateIPsecSectionsEnforcesStaticCapabilities`, `TestReloadTargetBackend`, `TestIKEEngineReloadDeleteIPsecKeepsActiveBackend`).
- `internal/plugins/policyroute/mark_integration_linux_test.go` (`5c9980333f`) also called `dataplane.Load("xfrm")` and was updated to `"kernel"` alongside the 17 IKE/OSPF Linux integration tests.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Phase 4 updated `docs/guide/ipsec.md` and `ipsec-8-ikev2-child-xfrm.md` without renewing `features/ikev2-engine.md`'s `Doc review` row, clearing 3 path citations in `ipsec-8-ikev2-child-xfrm.md`, or updating the stale `ze.test.ike.dataplane` wording in `ze-ipsec-conf.yang` (`leaf icmp-error-check`). | Edited `Docs` pages require a renewed `Doc review` row, closed specs must have zero tracked path citations, and edited YANG files must not retain stale descriptions. | Closure Step 4 & Review Gate Run 1 (`git grep` + manual read of `features/ikev2-engine.md` and `ze-ipsec-conf.yang`). | Fixed `features/ikev2-engine.md`, `ipsec-8-ikev2-child-xfrm.md`, `spec-ipsec-spd-final-discard-vpp-ospf.md`, and `ze-ipsec-conf.yang`; verified in Run 2. |
| approach | `staging.apply` (`engine/register.go`) and `verifyIPsecCommit` (`engine/config_verify_commit.go`) called `ikeDataplaneNameFor` unconditionally during reload, including when `cfg` is `ipsec.EmptyConfig` (`Backend == ""`). | On a running `"vpp"` daemon, deleting `vpn ipsec` produces `EmptyConfig` (`Backend == ""`), which `ikeDataplaneNameFor` mapped to `"kernel"`, triggering a switch to Linux XFRM and `installUnmatched` failure on VPP-only hosts. | Review Gate Run 1 adversarial trace of `applyReloadWithBackendSwitch` and `EmptyConfig`. | Fixed via `reloadTargetBackend(cfg, loaded)` (`engine/testport.go`) + `TestReloadTargetBackend` and `TestIKEEngineReloadDeleteIPsecKeepsActiveBackend`; independently verified CLEAN in Run 2. |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Add `vpn ipsec backend` YANG leaf (`kernel` default, `vpp` under `ze_vpp`) | Done | `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang` (`leaf backend`, `leaf icmp-error-check`), `internal/component/ike/ipsec/config.go` (`ParseIPsecConfigWithGroups`), `internal/component/ike/ipsec/types.go` (`IPsecConfig.Backend`, `IPsecConfig.Changed`) | `ze-ipsec-conf.yang` stale description fixed (`code-2`) and help-shape verified (`6070/6070`). |
| Rename `"xfrm"` backend registration to `"kernel"` with no alias and exclude test-only backends from `RegisteredBackends` | Done | `internal/component/ike/dataplane/dataplane.go` (`RegisterProduction`, `RegisteredBackends`, `RegisterCapabilities`, `BackendCapabilitiesFor`), `register.go` (`init`), `register_vpp.go` (`init`), `internal/plugins/ospf/ipsec_install.go` (`defaultDataplaneSource`) | Zero remaining `"xfrm"` registration or production callers (`git grep` clean). |
| Wire `ike` onto `OptionalDependencies`, `ConfigNeeds`, and `DataPlaneSelector` | Done | `internal/component/ike/engine/register.go` (`init`) | Replaces fixed-plane `DataPlaneFeatures`; zero edits in `internal/component/config/`. |
| Parse-before-load startup, live reload backend switching with rollback, and backend-aware verify/doctor/kernelcap | Done | `internal/component/ike/engine/register.go` (`runEngine`), `testport.go` (`ikeDataplaneNameFor`, `reloadTargetBackend`), `apply.go` (`applyReloadWithBackendSwitch`, `teardownForBackendSwitchLocked`, `restoreBackendLocked`), `config.go` (`validateIPsecSections`), `config_verify_commit.go` (`verifyIPsecCommit`, `verifyStaticBackendCapabilities`), `sa_options.go` (`verifyPeerSAOptionsStatic`), `doctor_pmtu_disc.go` (`checkIPsecNoPMTUDisc`), `internal/component/kernelcap/predicate.go` (`IPsecInUse`) | Empty-config delete on VPP (`code-1`) fixed via `reloadTargetBackend` and verified in Run 2. |
| Update `.ci` mismatch tests, Linux integration tests, new `.ci` suites, and docs | Done | `5c9980333f`, `32099d4b6c`, `b12507a4a2`, plus Commit A doc/citation updates | 6 `Weakening-approved:` trailers recorded in `5c9980333f`. |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestParseIPsecConfigBackend`, `TestRegisteredBackendsExcludesTestBackends`, `test/ipsec/ipsec-dataplane-selector.ci` | `ze-ipsec-conf.yang` (`leaf backend`), `ipsec/config.go` (`ParseIPsecConfigWithGroups`), `dataplane/register.go` (`init`), `dataplane/register_vpp.go` (`init`). |
| AC-2 | Done | `TestIKEDataplaneNameForPrecedence`, `TestReloadTargetBackend`, `TestIKEEngineLoadsConfiguredBackend`, `TestIKEEngineReloadSwitchesBackend`, `TestIKEEngineReloadBackendSwitchRollback`, `TestIKEEngineReloadDeleteIPsecKeepsActiveBackend` | Startup load, Stage 1 inertness, live backend switch, rollback, and empty-config delete on VPP all PASS (`-race`). |
| AC-3 | Done | `TestIKESelectorRegistrationAndVerdict`, `TestIKEConfigNeedRefusesVPPWithoutProvider`, `TestIKEVPPSelectorVerdict`, `test/ipsec/ipsec-dataplane-selector.ci`, `test/ipsec/ipsec-dataplane-selector-novpp.ci`, `test/parse/dataplane-vpp-refuses-ipsec.ci`, `test/plugin/dataplane-vpp-ipsec-refuses-start.ci`, real `!ze_vpp` binary exit 1 | Verified on both `ze_vpp` and `!ze_vpp` builds. |
| AC-4 | Done | `TestVPPBackendCapabilitiesStatic`, `TestValidateIPsecSectionsEnforcesVPPBackendCapabilities`, `TestNoPMTUDiscDoctorSkipsNonKernelBackend`, `TestIPsecInUseFalseForVPPBackend`, `TestOSPFv3DefaultDataplaneLoadsKernel`, `test/ipsec/ipsec-dataplane-selector.ci` | All 3 VPP prerequisites closed (`e24a067fea`, `19c98bc703`, `e5f4203c4b`). |
| AC-5 | Done | `test/ipsec/ipsec-dataplane-selector.ci` (80/80 stress-repro PASS on Linux), `test/ipsec/ipsec-dataplane-selector-novpp.ci`, `test/parse/dataplane-vpp-refuses-ipsec.ci` (PASS), `test/plugin/dataplane-vpp-ipsec-refuses-start.ci` (PASS) | Promoted in `b12507a4a2`. |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestParseIPsecConfigBackend` | Done | `internal/component/ike/ipsec/config_test.go` | PASS (`-race`, `1.726s`). |
| `TestRegisteredBackendsExcludesTestBackends` | Done | `internal/component/ike/dataplane/dataplane_test.go` | PASS (`-race`, `ze_vpp` and `!ze_vpp`). |
| `TestVPPBackendCapabilitiesStatic` | Done | `internal/component/ike/dataplane/vpp_capabilities_test.go` | File renamed from `register_vpp_test.go`; PASS. |
| `TestIKEDataplaneNameForPrecedence` | Done | `internal/component/ike/engine/testport_test.go` | Plus `TestReloadTargetBackend`; PASS (`-race`). |
| `TestIKESelectorRegistrationAndVerdict` | Done | `internal/component/ike/engine/backend_selector_test.go` | File named `backend_selector_test.go`; PASS. |
| `TestIKEConfigNeedRefusesVPPWithoutProvider` | Done | `internal/component/ike/engine/backend_selector_test.go` | PASS (`ze_vpp` and `!ze_vpp`). |
| `TestValidateIPsecSectionsEnforcesVPPBackendCapabilities` | Done | `internal/component/ike/engine/backend_selector_vpp_test.go` | Plus `TestValidateIPsecSectionsEnforcesStaticCapabilities` (`backend_selector_test.go`) and `TestIKEVPPSelectorVerdict` (`backend_selector_vpp_test.go`); PASS. |
| `TestIKEEngineLoadsConfiguredBackend` | Done | `internal/component/ike/engine/backend_selector_test.go` | PASS (`-race`). |
| `TestIKEEngineReloadSwitchesBackend` | Done | `internal/component/ike/engine/backend_selector_test.go` | PASS (`-race`). |
| `TestIKEEngineReloadBackendSwitchRollback` | Done | `internal/component/ike/engine/backend_selector_test.go` | Plus `TestIKEEngineReloadDeleteIPsecKeepsActiveBackend`; PASS (`-race`, `3.075s`). |
| `TestNoPMTUDiscDoctorSkipsNonKernelBackend` | Done | `internal/component/ike/engine/doctor_pmtu_disc_test.go` | PASS (`-race`). |
| `TestIPsecInUseFalseForVPPBackend` | Done | `internal/component/kernelcap/predicate_test.go` | PASS (`-race`). |
| `TestOSPFv3DefaultDataplaneLoadsKernel` | Done | `internal/plugins/ospf/ipsec_install_test.go` | PASS (`-race`). |
| `test/ipsec/ipsec-dataplane-selector.ci` | Done | `test/ipsec/ipsec-dataplane-selector.ci` | PASS (`2.1s`) + 80/80 stress-repro PASS on Linux. |
| `test/ipsec/ipsec-dataplane-selector-novpp.ci` | Done | `test/ipsec/ipsec-dataplane-selector-novpp.ci` | SKIP on `ze_vpp`; real `!ze_vpp` binary verified exit 1. |
| `test/parse/dataplane-vpp-refuses-ipsec.ci` | Done | `test/parse/dataplane-vpp-refuses-ipsec.ci` | PASS (`206ms`); `Weakening-approved:` recorded in `5c9980333f`. |
| `test/plugin/dataplane-vpp-ipsec-refuses-start.ci` | Done | `test/plugin/dataplane-vpp-ipsec-refuses-start.ci` | PASS (`752ms`); `Weakening-approved:` recorded in `5c9980333f`. |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang` | Done | Added `leaf backend` (`84fe239224`) + updated `leaf icmp-error-check` description (Commit A). |
| `internal/component/ike/ipsec/{types,config,config_test}.go` | Done | Landed in `84fe239224`. |
| `internal/component/ike/dataplane/{dataplane,noop,register,register_vpp,vpp,dataplane_test,vpp_capabilities_test}.go` | Done | Landed in `84fe239224`. |
| `internal/component/ike/engine/{register,apply,config,config_verify_commit,sa_options,testport,doctor_pmtu_disc}.go` + tests | Done | Landed in `84fe239224`, 15 Linux integration tests in `5c9980333f`, and `reloadTargetBackend` fix + tests in Commit A. |
| `internal/component/kernelcap/{predicate,predicate_test}.go` | Done | Landed in `84fe239224`. |
| `internal/plugins/ospf/{ipsec_install,ipsec_install_test}.go` + 2 Linux tests | Done | Landed in `84fe239224` & `5c9980333f`. |
| `internal/plugins/policyroute/mark_integration_linux_test.go` | Done | Extra Linux integration test updated from `"xfrm"` to `"kernel"` in `5c9980333f`. |
| `test/ipsec/ipsec-dataplane-selector{,-novpp}.ci`, `test/parse/dataplane-vpp-refuses-ipsec.ci`, `test/plugin/dataplane-vpp-ipsec-refuses-start.ci` | Done | Landed in `5c9980333f` & `b12507a4a2`. |
| `docs/guide/{dataplane-features,ipsec,vpp}.md`, `features/ikev2-engine.md`, `docs/architecture/{ike,ospf}/*.md`, `standards/rfc/short/rfc4301.md`, `ai/digests/ipsec-ike.md`, `website/changes/fragments/ipsec-dataplane-selector.md` | Done | Landed in `32099d4b6c` + Commit A doc/citation updates. |

### Audit Summary
- **Total items:** 29 (5 task requirements, 5 ACs, 17 tests, 2 doc/citation groups)
- **Done:** 29
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (test file names `vpp_capabilities_test.go` and `backend_selector*_test.go`, plus `policyroute/mark_integration_linux_test.go` caller update; recorded in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Operator can select `vpn ipsec backend` (`kernel` default, `vpp` under `ze_vpp`) and retired `"xfrm"` / test-only `"noop"` / unknown names fail closed | Functional `.ci` + unit test | `test/ipsec/ipsec-dataplane-selector.ci` PASS (`2.1s`, 80/80 stress-repro PASS under 64 burners on Linux x86_64); `TestRegisteredBackendsExcludesTestBackends` & `TestParseIPsecConfigBackend` PASS (`-race`). |
| `!ze_vpp` builds refuse `vpn ipsec backend vpp` naming `plugin vpp` and build tag `ze_vpp` | Real `!ze_vpp` binary + `.ci` + unit test | Linux `bin/ze-novpp config validate -` exited 1 naming `"vpn ipsec backend vpp"`, `plugin vpp`, and `ze_vpp`; `TestIKEConfigNeedRefusesVPPWithoutProvider` PASS under both `ze_vpp` and `!ze_vpp`; `test/ipsec/ipsec-dataplane-selector-novpp.ci` promoted in `b12507a4a2`. |
| Cross-plane mismatch between `interface backend` and `vpn ipsec backend` refused at validate/commit/reload and excluded at `ze start` under `doctor-dataplane-mismatch` | Functional `.ci` + unit test | `test/parse/dataplane-vpp-refuses-ipsec.ci` PASS (`206ms`), `test/plugin/dataplane-vpp-ipsec-refuses-start.ci` PASS (`752ms`), `TestIKESelectorRegistrationAndVerdict` & `TestIKEVPPSelectorVerdict` PASS (`-race`). |
| VPP static capability limits (`interface`, `unmatched bypass`, `icmp-error-check false`, no `df-bit set`, no volume lifetimes) enforced offline and on cross-backend switch; kernel-only probes skip non-kernel backends | Functional `.ci` + unit test | `test/ipsec/ipsec-dataplane-selector.ci` seqs 6-9 PASS; `TestVPPBackendCapabilitiesStatic`, `TestValidateIPsecSectionsEnforcesVPPBackendCapabilities`, `TestNoPMTUDiscDoctorSkipsNonKernelBackend`, `TestIPsecInUseFalseForVPPBackend`, `TestOSPFv3DefaultDataplaneLoadsKernel` PASS (`-race`). |
| Live reload switches IPsec backend cleanly with rollback on failure and deletes `vpn ipsec` in place while preserving Stage 1 inertness and `ze.test.ike.dataplane` override | Unit test (full SDK harness) | `TestIKEEngineLoadsConfiguredBackend`, `TestIKEEngineReloadSwitchesBackend`, `TestIKEEngineReloadBackendSwitchRollback`, `TestReloadTargetBackend`, and `TestIKEEngineReloadDeleteIPsecKeepsActiveBackend` PASS (`-race`, `3.075s`). |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | All in-scope items and Review Gate Run 1 findings (`code-1`, `code-2`, `doc-1`, `doc-2`) are implemented, tested, and verified CLEAN in Run 2. | N-A |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/ipsec-dataplane-selector-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md` |
| `./le spec review check` | clean |
| Rounds | 2 (Run 1 found `code-1` BLOCKER and `code-2` ISSUE + `doc-1`/`doc-2`; independent Run 2 `ze-read` reviewer `f50b15cd` verified all resolved and returned CLEAN) |
| Reviewer lenses used | logic+wiring, security+edge-cases, design-documents+style+spec-completeness (`/ze-review` + `/ze-review-spec`) |

### Run 1 Findings (2026-12-27)
| # | Severity | Finding | Location | Status |
|---|----------|---------|----------|--------|
| `code-1` | BLOCKER | Deleting `vpn ipsec` via reload while `state.loadedBackend == "vpp"` produces `ipsec.EmptyConfig` (`Backend == ""`); `ikeDataplaneNameFor` maps that to `"kernel"`, so `applyReloadWithBackendSwitch` closes VPP, loads Linux XFRM (`"kernel"`), and calls `installUnmatched(xfrmBackend, SPActionBypass)` — failing/rolling back on VPP-only hosts without XFRM (making `vpn ipsec` undeletable) and writing unwanted kernel XFRM bypass policies on Linux hosts with XFRM. | `internal/component/ike/engine/register.go` (`runEngine`, `staging.apply`), `internal/component/ike/engine/config_verify_commit.go` (`verifyIPsecCommit`), `internal/component/ike/engine/apply.go` (`applyReloadWithBackendSwitch`) | resolved in Run 2 |
| `code-2` | ISSUE | Stale YANG description on `leaf icmp-error-check` still states `"The VPP dataplane, reached only through the test override ze.test.ike.dataplane, performs neither..."`, contradicting the new `vpn ipsec backend vpp` leaf in the same edited file (`ai/rules/stale-comments.md`). | `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang` (`leaf icmp-error-check`) | resolved in Run 2 |
| `doc-1` | ISSUE | `features/ikev2-engine.md` `Doc review` row was dated `2026-12-17` after `32099d4b6c` edited `Docs: docs/guide/ipsec.md`. | `features/ikev2-engine.md` (`Doc review`) | resolved in Run 2 |
| `doc-2` | ISSUE | Four tracked path citations to `spec-ipsec-dataplane-selector` (plus stale "stays reachable only through `ze.test.ike.dataplane`" prose) would go dangling on Commit B. | `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `plan/post-release/features/spec-ipsec-spd-final-discard-vpp-ospf.md` | resolved in Run 2 |
| `note-1` | NOTE | `MarkPolicyInterfaceRequired` and `BackendRequiresPolicyInterface` in `internal/component/ike/dataplane/dataplane.go` have no remaining non-test callers after `RegisterCapabilities`/`BackendCapabilitiesFor`, as explicitly specified in Implementation Step 1. | `internal/component/ike/dataplane/dataplane.go` (`MarkPolicyInterfaceRequired`, `BackendRequiresPolicyInterface`) | noted (no fix required) |

### Run 2 (2026-12-27, independent `ze-read` reviewer `f50b15cd`) — CLEAN
- **Verdict:** CLEAN — 0 BLOCKER, 0 ISSUE, 0 new findings.
- **`code-1`:** resolved — verified `reloadTargetBackend(cfg, loaded)` (`internal/component/ike/engine/testport.go`) wired into both `verifyIPsecCommit` (`config_verify_commit.go`) and `staging.apply` (`register.go`), keeping `loaded` on `isEmptyIPsecConfig(cfg)`, with `TestReloadTargetBackend` (`testport_test.go`), `TestIKEEngineReloadDeleteIPsecKeepsActiveBackend` (`backend_selector_test.go`), and `docs/architecture/ike/ipsec-7-ikev2-engine.md` updated and passing (`-race`).
- **`code-2`:** resolved — verified `leaf icmp-error-check` description in `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang` names `vpn ipsec backend vpp` (with `ze.test.ike.dataplane` as private test override) and `./le doc yang-contract help-shape` passed (`6070/6070`).
- **`doc-1` / `doc-2`:** resolved — verified `features/ikev2-engine.md` renewed `Doc review` (`2026-12-27`), zero dangling path citations outside the spec, `website/compare/nos/security.md` checked and listed in `website/changes/fragments/ipsec-dataplane-selector.md`, and `docs/contributing/ze-go-style.md` style pass clean (`./le go style check`: `OK`).

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| `code-1` | BLOCKER | Reload deleting `vpn ipsec` while on VPP switched to `"kernel"` | `internal/component/ike/engine/testport.go` (`reloadTargetBackend`), `config_verify_commit.go` (`verifyIPsecCommit`), `register.go` (`runEngine`) | Added `reloadTargetBackend(cfg, loaded)` preserving `loaded` on `isEmptyIPsecConfig(cfg)` + `TestReloadTargetBackend` & `TestIKEEngineReloadDeleteIPsecKeepsActiveBackend` + `ipsec-7-ikev2-engine.md` update |
| `code-2` | ISSUE | Stale `ze.test.ike.dataplane`-only description on `leaf icmp-error-check` | `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang` (`leaf icmp-error-check`) | Updated YANG description to name `vpn ipsec backend vpp` (with `ze.test.ike.dataplane` as private test override) |
| `doc-1` | ISSUE | Stale `Doc review` date after `docs/guide/ipsec.md` edit | `features/ikev2-engine.md` (`Doc review`) | Renewed `Doc review` to `2026-12-27` after verifying `docs/guide/ipsec.md` against producing code |
| `doc-2` | ISSUE | Dangling spec path citations and pre-selector prose | `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `plan/post-release/features/spec-ipsec-spd-final-discard-vpp-ospf.md` | Replaced with bare stem `spec-ipsec-dataplane-selector` and updated prose |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/ike/dataplane/vpp_capabilities_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 3344 27 Dec 05:37 internal/component/ike/dataplane/vpp_capabilities_test.go` |
| `internal/component/ike/engine/backend_selector_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 35295 27 Dec 06:03 internal/component/ike/engine/backend_selector_test.go` (grown with `TestIKEEngineReloadDeleteIPsecKeepsActiveBackend` in Run 2 fix) |
| `internal/component/ike/engine/backend_selector_vpp_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 7974 27 Dec 05:58 internal/component/ike/engine/backend_selector_vpp_test.go` |
| `test/ipsec/ipsec-dataplane-selector.ci` | Yes | `-rw-r--r--@ 1 thomas staff 8032 27 Dec 06:27 test/ipsec/ipsec-dataplane-selector.ci` |
| `test/ipsec/ipsec-dataplane-selector-novpp.ci` | Yes | `-rw-r--r--@ 1 thomas staff 1177 27 Dec 06:27 test/ipsec/ipsec-dataplane-selector-novpp.ci` |
| `test/parse/dataplane-vpp-refuses-ipsec.ci` | Yes | `-rw-r--r--@ 1 thomas staff 1596 27 Dec 06:25 test/parse/dataplane-vpp-refuses-ipsec.ci` |
| `test/plugin/dataplane-vpp-ipsec-refuses-start.ci` | Yes | `-rw-r--r--@ 1 thomas staff 2984 27 Dec 06:25 test/plugin/dataplane-vpp-ipsec-refuses-start.ci` |
| `website/changes/fragments/ipsec-dataplane-selector.md` | Yes | `-rw-r--r--@ 1 thomas staff 1728 27 Dec 08:25 website/changes/fragments/ipsec-dataplane-selector.md` (updated with `website/compare/nos/security.md` under `checked:`) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | `leaf backend` in YANG, `IPsecConfig.Backend`, `"kernel"`/`"vpp"` `RegisterProduction`, zero `"xfrm"` registrations | Read `ze-ipsec-conf.yang` (`leaf backend`), `ipsec/config.go` (`ParseIPsecConfigWithGroups`), `dataplane/register.go` (`init`), `dataplane/register_vpp.go` (`init`); `git grep -n -E '(Register|Load|GetOrLoad)\("xfrm"' internal/` returns only negative test `TestRegisteredBackendsExcludesTestBackends` in `dataplane_test.go`; `./le test unit pkg path ./internal/component/ike/ipsec/` PASS (`1.726s`, `-race`). |
| AC-2 | `ikeDataplaneNameFor` & `reloadTargetBackend` precedence, Stage 1 inertness, live reload switch, rollback, and in-place delete on VPP | Read `engine/testport.go` (`ikeDataplaneNameFor`, `reloadTargetBackend`), `engine/register.go` (`runEngine`), `engine/config_verify_commit.go` (`verifyIPsecCommit`), `engine/apply.go` (`applyReloadWithBackendSwitch`); `./le test unit pkg path ./internal/component/ike/engine/ run 'TestIKEDataplaneNameForPrecedence|TestReloadTargetBackend|TestIKESelector|TestIKEConfigNeed|TestValidateIPsecSectionsEnforcesStaticCapabilities|TestIKEEngineLoadsConfiguredBackend|TestIKEEngineReload'` PASS (`3.075s`, `-race`). |
| AC-3 | `OptionalDependencies`, `ConfigNeeds`, `DataPlaneSelector`, `!ze_vpp` refusal, start-time `doctor-dataplane-mismatch` | Read `engine/register.go` (`init`); `TestIKESelectorRegistrationAndVerdict` & `TestIKEConfigNeedRefusesVPPWithoutProvider` PASS (`ze_vpp` & `!ze_vpp`); Linux `bin/ze-novpp config validate -` exit 1; `dataplane-vpp-refuses-ipsec.ci` & `dataplane-vpp-ipsec-refuses-start.ci` PASS. |
| AC-4 | VPP prerequisites closed; VPP static capabilities enforced; kernel-only doctor & kernelcap skip non-kernel; OSPF loads `"kernel"` | Read `dataplane/register_vpp.go` (`RegisterCapabilities`), `engine/config_verify_commit.go` (`verifyStaticBackendCapabilities`), `engine/doctor_pmtu_disc.go` (`checkIPsecNoPMTUDisc`), `kernelcap/predicate.go` (`IPsecInUse`), `ospf/ipsec_install.go` (`defaultDataplaneSource`); all 5 unit tests PASS (`-race`); `ipsec-dataplane-selector.ci` seqs 6-9 PASS. |
| AC-5 | `.ci` suites exercise valid/refused selector paths and `!ze_vpp` refusal | Read `test/ipsec/ipsec-dataplane-selector.ci` (10 validate sequences) & `ipsec-dataplane-selector-novpp.ci`; Linux `./le test ipsec --draft -a` PASS (`2.1s`), 80/80 stress-repro PASS, parse (`206ms`) & plugin (`752ms`) PASS. |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `vpn ipsec backend kernel`/`vpp`/`xfrm`/`noop`/`bogus` + VPP static limits in `ze config validate` | `test/ipsec/ipsec-dataplane-selector.ci` | Read file (10 validate sequences); Linux PASS (`2.1s`) + 80/80 stress-repro PASS. |
| `vpn ipsec backend vpp` on `!ze_vpp` binary | `test/ipsec/ipsec-dataplane-selector-novpp.ci` | Read file (gated `needs-build-tag:value=ze_vpp:state=absent`); verified against real `!ze_vpp` binary (`bin/ze-novpp config validate -` exit 1 naming `plugin vpp` and `ze_vpp`). |
| `interface backend vpp` + `vpn ipsec` default `kernel` at `ze config validate` | `test/parse/dataplane-vpp-refuses-ipsec.ci` | Read file (`vpn ipsec backend "kernel"`, `set vpn ipsec backend vpp`); Linux PASS (`206ms`). |
| `interface backend vpp` + `vpn ipsec` default `kernel` at `ze start` | `test/plugin/dataplane-vpp-ipsec-refuses-start.ci` | Read file (`doctor-dataplane-mismatch`, `vpn ipsec backend "kernel"`, `set vpn ipsec backend vpp`, disk immutability); Linux PASS (`752ms`). |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Prerequisite commits `e24a067fea`, `19c98bc703`, and `e5f4203c4b` are landed on `main` and recorded in `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` `## Facts`. |
| A-2 | confirmed | `engine/register.go` (`init`) sets `DataPlaneSelector.Roots` to `[]string{configRootVPN}`; `TestIKESelectorRegistrationAndVerdict` and `test/plugin/dataplane-vpp-ipsec-refuses-start.ci` (PASS `752ms`) confirm `vpn` is cleanly pruned at `ze start` under `doctor-dataplane-mismatch`. |
| A-3 | confirmed | `register_vpp.go` (`init`) registers `BackendCapabilities` for `"vpp"` only; `TestValidateIPsecSectionsEnforcesVPPBackendCapabilities` and `test/ipsec/ipsec-dataplane-selector.ci` seqs 6-9 PASS while kernel offline DSCP behavior stays intact. |
| A-4 | confirmed | `reloadTargetBackend` (`testport.go`), `applyReloadWithBackendSwitch`, and `restoreBackendLocked` (`apply.go`) pass `TestReloadTargetBackend`, `TestIKEEngineReloadSwitchesBackend`, `TestIKEEngineReloadBackendSwitchRollback`, and `TestIKEEngineReloadDeleteIPsecKeepsActiveBackend` (`-race`, `3.075s`). |
| A-5 | confirmed | `git grep -n -E '(Register|Load|GetOrLoad)\("xfrm"' internal/` returns only negative test `TestRegisteredBackendsExcludesTestBackends` in `dataplane_test.go`; all 18 Linux integration tests compile on Linux x86_64 and unit/functional suites pass. |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Feature declaration (`features/ikev2-engine.md`) | Read `features/ikev2-engine.md`; source anchors match `engine/register.go`, `dataplane/register.go`, `dataplane/register_vpp.go`; `Doc review` renewed `2026-12-27`. | Yes |
| User guides & generated matrix (`docs/guide/dataplane-features.md`, `docs/guide/ipsec.md`, `docs/guide/vpp.md`) | Regenerated via `./le doc yang-contract update` (`E_GEN=0`); `./le doc yang-contract help-shape` PASS (`6070/6070`); `./le doc ste check` 0 habit growth. | Yes |
| Architecture & RFC overview docs (`ipsec-3`, `ipsec-7`, `ipsec-8`, `ospf-ext-16`, `rfc4301.md`, `ai/digests/ipsec-ike.md`) | Read edited sections against `84fe239224` & Run 2 fix (`reloadTargetBackend`); cleared all 4 dangling path citations (`git grep` returns 0 external hits). | Yes |
| Website & comparison pages (`website/changes/fragments/ipsec-dataplane-selector.md`, `website/use-cases/site-to-site-vpn/index.md`, `website/compare/nos/security.md`, `docs/comparison.md`, `website/compare/`) | Verified via `./le doc pages list spec ipsec-dataplane-selector`; both `checked:` pages read and confirmed accurate; `rg` confirmed no other affected page. | Yes |
| Non-applicable categories (CLI commands, API/RPC, wire format, SDK, metrics) | Confirmed via `git show --stat 84fe239224` and Run 2 diff: zero edits to CLI command handlers, RPC definitions, wire codecs, `pkg/`, or Prometheus metric registrations. | Yes |
