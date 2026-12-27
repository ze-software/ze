# Spec: ipsec vpp umbrella integration

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | VPP IPsec activation is an additional integration; the recorded XFRM-only release boundary does not defer native IKE/XFRM correctness. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Integrate and prove umbrella acceptance criterion **AC-12** end to end through two real `ze` daemons running against a live VPP v26.06 container, now that all four upstream VPP IPsec capabilities have landed and closed on `main`:

1. `spec-ipsec-vpp-policy-interface` (closed `e24a067fea`): `vpn ipsec interface <wan>`, WAN SPD bind via `iface.ResolveVPPIndex`, and pre-PROTECT IKE UDP 500/4500 bypass.
2. `spec-ipsec-vpp-dual-form-proof` (closed `19c98bc703`): live VPP v26.06 Docker proof of bare ESP and RFC 3948 UDP-4500 ESP decryption through VPP SPD.
3. `spec-ipsec-vpp-dataplane-readback` (closed `e5f4203c4b`): live VPP v26.06 `ListSAs`, `ListPolicies`, `/net/ipsec/sa` stats counters, and `show vpn ipsec dataplane sa/policy/drift`.
4. `spec-ipsec-dataplane-selector` (closed `201c2bb4e4`): `vpn ipsec backend <kernel|vpp>`, `DataPlaneSelector`, `ConfigNeeds`, live reload backend switching, `kernelcap.IPsecInUse`, and `doctor_pmtu_disc`.

Those specs retain implementation ownership of the product code; this child owns cross-feature umbrella acceptance only. The historical wording "XFRM SAs via VPP" means the VPP SA/SP interface, not Linux XFRM state inside VPP.

**Problem:** The existing `ipsec` scenario (`runIPsec` in `internal/le/test/deployment/vppevidencerun.go`) only drives `newVPPBackend()` directly from Go integration probes (`TestVPPRealDataplaneInstalls`, `TestVPPRealCleartextProbe`, `TestVPPRealReadbackProbe`). Nothing proves umbrella **AC-12** end to end through the real `ze` daemon speaking IKEv2 over a VPP WAN interface, installing Child SAs and PROTECT policies via GoVPP instead of Linux netlink XFRM, encrypting and decrypting real ICMP traffic across VPP `esp4-encrypt` and `esp4-decrypt` against a real kernel-XFRM peer, reporting live counters and SPD rows through the operator CLI (`show vpn ipsec`, `show vpn ipsec dataplane sa`, `show vpn ipsec dataplane policy`, `show vpn ipsec dataplane drift`), and tearing down every SA and SPD entry cleanly on daemon stop.

**Goal:** Add the opt-in live-VPP v26.06 deployment evidence scenario **`ipsec-vpp-tunnel`** (`VPPScenarioIPsecVPPTunnel = "ipsec-vpp-tunnel"`) in `VPP.optInScenarioRuns()` inside `internal/le/test/deployment/`, selectable via `./le test deployment vpp scenario ipsec-vpp-tunnel`. Keeping it in `optInScenarioRuns()` preserves the 16 default `VPP.scenarioRuns()` as pure-VPP userspace proofs (skipping host kernel capability checks on stock Linux), while adding scenario-scoped `evidenceKernelCapabilities(steps)` in `vppevidence.go` enforces `interoplab.KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*")` at pre-flight whenever `ipsec-vpp-tunnel` is selected. The scenario reuses the single existing VPP v26.06 container (`evidenceContainerSpec(withNetns=true)` — `CAP_NET_ADMIN` + `CAP_SYS_ADMIN`, never `--privileged`, zero new images or extra containers) and runs two real `ze` daemons concurrently with zero `ze.test.ike.dataplane` or `ze.test.ike.port` overrides.

This ownership split preserves the original obligations and evidence. Migration alone neither admits implementation nor closes any criterion; original owner pauses and dependency ordering still apply.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform registration, `ze`/`le` directional boundary, and compile-tag rules
  → Decision: Shipped `ze` never links `internal/le`; `le` drives a built `ze` binary as an external process and reads its answers via CLI or VPP queries.
  → Constraint: Do not import `internal/component/ike/...` into `internal/le/test/deployment/`; render real `ze.conf` files and inspect live `ze cli`, `vppctl`, and `ip xfrm` outputs.
- [ ] `internal/le/README.md` and `docs/architecture/le-tooling.md` - `le` tool registration, action tables, and `ze`/`le` separation
  → Decision: `le` and `ze` are separate programs; `test deployment vpp` is driven from `internal/le/test/deployment/actions.go` and runs real built `ze` binaries inside the VPP container.
  → Constraint: Keep package path matching command path (`internal/le/test/deployment`); default scenario count in `actions.go` and `vppevidence.go` stays 16 because `ipsec-vpp-tunnel` is registered in `optInScenarioRuns()`.
- [ ] `docs/architecture/core-design.md` - Unified data-plane selector (`kernel` vs `vpp`) and cross-plane alignment
  → Decision: `vpn ipsec backend` names `kernel` or `vpp` matching `interface backend`, with zero mixed-plane shortcuts.
  → Constraint: Ze #1 configures both `interface { backend vpp; }` and `vpn { ipsec { backend vpp; ... } }`; Ze #2 configures both `interface { backend kernel; }` and `vpn { ipsec { backend kernel; ... } }`.
- [ ] `internal/component/ike/README.md`, `docs/architecture/ike/ipsec-3-data-model.md`, `docs/architecture/ike/ipsec-7-ikev2-engine.md`, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `docs/architecture/ike/ipsec-dataplane-inspection.md` - IKEv2 config grammar, dataplane selection, VPP WAN SPD bind, and dataplane readback JSON shapes
  → Decision: VPP backend requires `vpn ipsec interface <wan>`, `unmatched bypass`, `application-override allow` (no cgroup2 setsockopt guard on VPP), and per-peer `icmp-error-check false`; peer selectors use `traffic-selector <number> { local { prefix ...; } remote { prefix ...; } }`.
  → Constraint: Operator readback commands are `show vpn ipsec | json`, `show vpn ipsec dataplane sa | json`, `show vpn ipsec dataplane policy | json`, and `show vpn ipsec dataplane drift | json`. On VPP, SA rows carry `bytes-hard: null`, `packets-hard: null`, and live `/net/ipsec/sa` `packets`/`bytes`; policy rows carry `spd: "tap52"`, `if-id: 0`, `if-index` equal to `tap52`'s `sw_if_index`, and `role: "child-sa"` / `"ike-bypass"`.
- [ ] `internal/component/vpp/README.md` and `docs/architecture/vpp-host-tuning.md` - External VPP sockets and LCP integration
  → Decision: When the harness creates TAPs and LCP pairs directly via `vppctl`, Ze #1 sets `vpp { enabled true; external true; api-socket /run/vpp/api.sock; stats { socket-path /run/vpp/stats.sock; } lcp { enabled false; } }` so Ze does not overwrite the manual `lcp create tap52 host-if ipsec-rtr0` mirror.
  → Constraint: Restart VPP with `vppIfaceStartupConfig` (`linux_cp_plugin.so` and `linux_nl_plugin.so` enabled with `lcp-sync` and `lcp-auto-subint`) at the start of `runIPsecVPPTunnel` so it works both standalone and when combined with other scenarios (including `telemetry-stat-groups`, which stops VPP on exit).
- [ ] `docs/architecture/testing/interop.md` - Live VPP deployment harness, container capability scoping, and scoped kernel capabilities (`plan/records/ruling-interop-scoped-kernel-capabilities.md`)
  → Decision: Each suite and scenario checks only the kernel capabilities it actually requires: pure-VPP scenarios skip the host kernel-capabilities probe (`KernelCapabilitiesNone()`), while any run selecting `ipsec-vpp-tunnel` probes `interoplab.KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*")` at pre-flight via `evidenceKernelCapabilities(steps)`.
  → Constraint: Register `ipsec-vpp-tunnel` in `VPP.optInScenarioRuns()` and `needsNetns`; pass `evidenceKernelCapabilities(steps)` to `buildCheckedDaemon`; never weaken `TestVPPUserspaceProofsSkipKernelCapabilitiesProbe` or `TestVPPEvidenceContainerSpecScopesSysAdmin`.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc7296.md` - IKEv2 four-message initial exchange (`IKE_SA_INIT` + `IKE_AUTH`), Child SA SPIs, and traffic selector negotiation
  → Constraint: Real IKEv2 over UDP 500/4500 establishes one IKE SA and one paired Child SA with non-zero inbound and outbound SPIs chosen by each peer (Sections 1.2, 2.8, 2.9).
- [ ] `standards/rfc/short/rfc4301.md` - SPD/SAD separation, PROTECT/BYPASS dispositions, and explicit IKE bypass (Sections 4.4.1, 5.2)
  → Constraint: Pre-PROTECT IKE UDP 500/4500 BYPASS entries must precede Child SA PROTECT entries on `tap52`'s VPP SPD so Ze #1's IKE exchange traverses VPP unencrypted while LAN-to-peer traffic hits PROTECT.
- [ ] `standards/rfc/short/rfc4303.md` - ESP encapsulation (IP protocol 50), non-zero SPIs, and per-SA packet counters (Sections 2, 2.1, 3.1.2)
  → Constraint: Tunnel-mode ESP encapsulates `10.151.1.0/24 <-> 10.151.2.0/24` inside `192.0.2.1 <-> 192.0.2.2`, advancing both VPP SA counters and peer kernel XFRM state counters for every echoed packet.
- [ ] `standards/rfc/short/rfc3948.md` - UDP encapsulation compatibility on port 4500 and inner selector uniqueness
  → Constraint: IKE UDP 4500 bypass coexists with bare ESP tunnel mode without interfering with `esp4-encrypt`/`esp4-decrypt`.

**Key insights:**
- Placing `ipsec-vpp-tunnel` in `VPP.optInScenarioRuns()` and computing `evidenceKernelCapabilities(steps)` satisfies both halves of `ruling-interop-scoped-kernel-capabilities.md`: default `./le test deployment vpp` stays 16 pure-VPP scenarios with `KernelCapabilitiesNone()` (zero host kernel probe on stock Linux), while `./le test deployment vpp scenario ipsec-vpp-tunnel` fails fast at pre-flight via `interoplab.KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*")` if the host kernel lacks Linux IPsec capabilities (and Ze #2 enforces `XFRMA_ZE_CAPS` at Child SA install).
- `show vpn ipsec dataplane` has three concrete subcommands (`sa`, `policy`, `drift`), not a bare `show vpn ipsec dataplane` RPC. VPP identity is proven by `spd: "tap52"`, `if-id: 0`, `if-index == tap52_sw_if_index`, `bytes-hard: null`, `packets-hard: null`, live `/net/ipsec/sa` `packets`/`bytes`, and zero Linux XFRM state/policy in Ze #1's default namespace.
- `vppevidencecleartext.go` already provides both `findVPPSAIndexBySPI` and `parseVPPSACounters`; reuse both directly without adding a second VPP SA parser.
- Both Ze #1 (`backend vpp`) and Ze #2 (`backend kernel` inside container without `CAP_BPF`) require `unmatched bypass`, `application-override allow`, and per-peer `icmp-error-check false` in `ze.conf`.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/test/deployment/vppevidence.go` - Runs 16 ordered default pure-VPP scenarios (`scenarioRuns`) plus opt-in scenarios (`optInScenarioRuns`, currently `firewall-links-wait-pppoe`) in one shared VPP v26.06 Docker container; `selectedScenarioRuns` validates explicit `scenario <name>` requests against both tables; `VPP.Run` unconditionally passes `interoplab.KernelCapabilitiesNone()` to `buildCheckedDaemon`; `needsNetns(steps)` controls `CAP_SYS_ADMIN` in `evidenceContainerSpec`.
- [ ] `internal/le/test/deployment/vppevidencescenarios.go` - Declares scenario name constants `VPPScenarioIPsec` through `VPPScenarioFirewallLimitRate` (with `VPPScenarioTelemetryStatGroups` in `vppevidencetelemetry.go`) and scenario config generators.
- [ ] `internal/le/test/deployment/vppevidencerun.go` - Implements `runIPsec`, which runs Go integration test binaries (`TestVPPRealDataplaneInstalls`, `TestVPPRealCleartextProbe`, `TestVPPRealReadbackProbe`) directly against `newVPPBackend()` without starting a `ze` daemon or negotiating IKEv2.
- [ ] `internal/le/test/deployment/vppevidencenat44.go` - Demonstrates the two-TAP + LCP host mirror + Linux netns topology pattern (`tap41`/`tap42`, `nat-in`/`nat-out`, `rtr-out0`, `restartVPPWithConfig(vppIfaceStartupConfig)`, `promote_secondaries=1`).
- [ ] `internal/le/test/deployment/vppevidencempls.go` and `internal/le/test/deployment/vppevidencetelemetry.go` - Provide reusable ephemeral SSH CLI helpers (`vppShowLogin`, `awaitContainerAddress`, `vppSSHEphemeralEnv`, `ze cli -c "<cmd>"`) and show that scenario #16 stops VPP in its `defer`.
- [ ] `internal/le/test/deployment/vppevidencecleartext.go` - Provides `vppShowIPsecSACmd` (`"show ipsec sa"`), `findVPPSAIndexBySPI` (fail-closed SPI-to-runtime-index lookup on `show ipsec sa`), and `parseVPPSACounters` (fail-closed parser for `show ipsec sa <index>` counters).
- [ ] `internal/le/test/deployment/vppifacebgp.go` and `internal/le/interoplab/ipsec/ipsec.go` - Demonstrate scenario-scoped kernel capabilities (`KernelCapabilitiesNone()` by default, `KernelCapabilitiesRequired(...)` when a kernel-dependent scenario is selected; `interop-ipsec` requires `KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*")`).
- [ ] `internal/le/test/deployment/actions.go` - Registers `test deployment vpp` with repeatable `scenario <name>` parameter and help text describing the 16 default scenarios.
- [ ] `internal/le/test/deployment/vppevidence_test.go` and `internal/le/test/deployment/daemonkernel_test.go` - Pin the 16 ordered default `scenarioRuns()`, `selectedScenarioRuns`, `needsNetns`, `evidenceContainerSpec` (`SYS_ADMIN` scoped, never `--privileged`), and `TestVPPUserspaceProofsSkipKernelCapabilitiesProbe`.
- [ ] `internal/component/ike/cmd/show_ipsec.go`, `internal/component/ike/cmd/show_dataplane.go`, `internal/component/ike/dataplane/vpp.go`, `internal/component/ike/dataplane/vpp_policy.go`, `internal/component/ike/dataplane/vpp_readback.go`, `internal/component/ike/dataplane/xfrm_state_scope_linux.go`, `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang` - Verified exact YANG syntax, VPP capability gates, XFRM state-scope kernel check, and exact JSON keys of `show vpn ipsec | json` and `show vpn ipsec dataplane sa/policy/drift | json`.

**Behavior to preserve:**
- All 16 default VPP evidence scenarios (`ipsec` through `telemetry-stat-groups`) and the opt-in `firewall-links-wait-pppoe` scenario remain intact with unchanged names, order, inputs, and assertions.
- Default `./le test deployment vpp` (no `scenario` argument) runs only the 16 pure-VPP scenarios with `interoplab.KernelCapabilitiesNone()`, keeping `TestVPPUserspaceProofsSkipKernelCapabilitiesProbe` passing untouched on stock Linux kernels.
- `evidenceContainerSpec(name, work, false)` grants `CAP_NET_ADMIN` alone and never `--privileged`; `evidenceContainerSpec(name, work, true)` adds `CAP_SYS_ADMIN` only and never `--privileged`.
- Every Ze daemon started by a scenario stops cleanly via `stopVPPProcess` and is verified by `checkDaemonsStopped()`.
- Unknown scenario names passed to `./le test deployment vpp scenario <bad>` continue to fail with exit code 2 (`composeUsageExit`) before invoking Docker.

**Behavior to change:**
- Add the opt-in live-VPP evidence scenario `VPPScenarioIPsecVPPTunnel = "ipsec-vpp-tunnel"` in `VPP.optInScenarioRuns()` and include it in `needsNetns()`.
- Add `evidenceKernelCapabilities(steps []vppEvidenceRunStep) interoplab.KernelCapabilities` in `vppevidence.go` and pass it to `buildCheckedDaemon`: returns `interoplab.KernelCapabilitiesNone()` for pure-VPP runs and `interoplab.KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*")` whenever `VPPScenarioIPsecVPPTunnel` is selected.
- Implement `runIPsecVPPTunnel` plus its config renderers, netns daemon launcher, output parsers (reusing `findVPPSAIndexBySPI` and `parseVPPSACounters`), and unit tests inside `internal/le/test/deployment/`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Real VPP evidence runner and opt-in scenario dispatcher | `internal/le/test/deployment/vppevidence.go` (`VPP`, `scenarioRuns`, `optInScenarioRuns`, `selectedScenarioRuns`, `needsNetns`, `evidenceContainerSpec`) | Runs 16 default pure-VPP scenarios plus opt-in scenarios selectable via `scenario <name>` in one shared VPP v26.06 container with scoped `CAP_SYS_ADMIN` | Extends: registers `VPPScenarioIPsecVPPTunnel` in `optInScenarioRuns` and `needsNetns` so default pure-VPP runs stay kernel-free while `scenario ipsec-vpp-tunnel` selects it with scoped `CAP_SYS_ADMIN` |
| Scenario-scoped Docker kernel capability gate | `internal/le/test/deployment/daemonkernel.go` (`buildCheckedDaemon`), `internal/le/test/deployment/vppifacebgp.go` (`proveBGPScenario`), `internal/le/interoplab/ipsec/ipsec.go` (`KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*")`) | Skips host kernel probe under `KernelCapabilitiesNone()` and fails fast before container start when required kernel capabilities are missing | Extends: replaces the hardcoded `KernelCapabilitiesNone()` call in `VPP.Run` with `evidenceKernelCapabilities(steps)` returning `KernelCapabilitiesNone()` for pure-VPP steps and `KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*")` when `ipsec-vpp-tunnel` is selected |
| Two-TAP + LCP host mirror + Linux netns topology pattern | `internal/le/test/deployment/vppevidencenat44.go` (`restartVPPWithConfig`, `vppIfaceStartupConfig`, `bringUpNAT44Links`) | Restarts VPP with `linux-cp` enabled, creates two VPP TAPs moved into dedicated netnses, pairs WAN TAP with a root-netns LCP mirror, sets `promote_secondaries=1` | Extends: reuses `restartVPPWithConfig` and `vppIfaceStartupConfig` with disjoint TAP IDs (`tap51`/`tap52`), host names (`ipsec-lan0`/`ipsec-wan0`/`ipsec-rtr0`), and netnses (`ipsec-lan`/`ipsec-peer`) |
| Ephemeral SSH CLI query pattern | `internal/le/test/deployment/vppevidencempls.go` (`vppShowLogin`, `awaitContainerAddress`, `vppSSHEphemeralEnv`) | Hashes test credential via `ze passwd`, boots Ze with `ZE_SSH_EPHEMERAL`, waits for `ssh.addr`, and runs `ze cli -c "<cmd>"` | Extends: reuses `vppShowLogin` and `awaitContainerAddress` on Ze #1 to query `show vpn ipsec \| json` and `show vpn ipsec dataplane sa/policy/drift \| json` |
| VPP evidence daemon supervision | `internal/le/test/deployment/vppevidence.go` (`startEvidenceDaemonWithEnv`, `stopVPPProcess`, `checkDaemonsStopped`) | Stages config under `/run/ze/<file>`, watches readiness line `Ze running.`, signals exact process command line, and verifies clean exit | Extends: uses `startEvidenceDaemonWithEnv` directly for Ze #1 and adds a sibling `startNetnsEvidenceDaemon` using the same `startWatchedExec` + exact `pkill` + `stopVPPProcess` contract for Ze #2 inside `ipsec-peer` |
| VPP IPsec SA SPI lookup and counter reader | `internal/le/test/deployment/vppevidencecleartext.go` (`vppShowIPsecSACmd`, `findVPPSAIndexBySPI`, `parseVPPSACounters`) | Resolves a VPP SA's runtime `[index]` from `show ipsec sa` by exact `uint32` SPI (failing closed on zero, absent, or duplicate matches) and parses `tx/rx:[packets:N bytes:M]` from `show ipsec sa <index>` | Extends (reuses directly): calls `findVPPSAIndexBySPI` and `parseVPPSACounters` directly for both negotiated outbound and inbound SPIs instead of writing a new SPI-to-index parser |
| Direct GoVPP integration probes (`ipsec` scenario) | `internal/le/test/deployment/vppevidencerun.go` (`runIPsec`) | Tests low-level GoVPP SAD/SPD API, cleartext/AC-10 packet injection, dual-form ESP, and readback directly against `newVPPBackend()` | Does not replace: kept intact for low-level packet-generator and API coverage; `ipsec-vpp-tunnel` adds the missing real-daemon IKEv2 + live-traffic umbrella proof beside it |
| Native IKEv2 engine, VPP backend, dataplane selector, and CLI readback | `internal/component/ike/engine/`, `internal/component/ike/dataplane/vpp*.go`, `internal/component/ike/cmd/show_*.go` | Implements `vpn ipsec backend vpp`, `vpn ipsec interface`, VPP SAD/SPD install, `/net/ipsec/sa` counters, and `show vpn ipsec [dataplane sa\|policy\|drift]` | Does not modify: product code is already landed by the four upstream specs; this scenario exercises it through its real `ze` CLI/config entry points |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | system door | "Shipped `ze` never links `internal/le` or `internal/test/fixture/...`." | agrees | All changes stay in `internal/le/test/deployment`; `ze` never imports `internal/le`, and the scenario invokes the built `ze` binary over `docker exec`. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` | "Publish development documentation under `release/master/`" | agrees | No website release version path or documentation publishing layout is altered. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` | "Use the feature catalogue for discovery, a primary operator guide for instructions" | agrees | No parallel operator instructions are added; test-harness documentation updates stay in `docs/architecture/testing/interop.md` and `docs/functional-tests.md`. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` | "Validate rendered examples using the checkout's daemon" | agrees | No website example validation path is bypassed or changed. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` | "For Codex CLI, use the in-process adapter and verified reads." | agrees | Unrelated to Codex CLI hooks; hook runtime is untouched. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` | "`le` and `ze` are separate programs, and `le` contains no tool that loads Ze." | agrees | The new VPP tunnel scenario builds and starts two real `ze` binaries inside Docker and reads answers via `ze cli`, `vppctl`, and `ip xfrm`, linking no `internal/component/ike` code into `le`. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` | "`le` hands the building of an appliance image to `ze-host`." | agrees | No appliance image builder code is touched or linked into `le`. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Ze #1 pairs `interface backend vpp` with `vpn ipsec backend vpp`; Ze #2 pairs `interface backend kernel` with `vpn ipsec backend kernel`. Neither mixes planes. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "A configuration that holds such a mismatch is refused at daemon start" | agrees | Both daemon configs are plane-consistent and exercise no mismatch bypass. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | Firewall verifier is untouched; scenario configures no firewall block. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | Scenario configs spell `vpn ipsec backend vpp` on Ze #1 and `vpn ipsec backend kernel` on Ze #2 (never `xfrm` or `ze.test.ike.dataplane`). |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Unrelated to BGP next-hop rewriting; BGP is not configured in this scenario. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Unrelated to BGP export chains; policy code is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | Unrelated to BGP engine steps; BGP code is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "Within an export chain, explicit next-hop sets" | agrees | Unrelated to BGP export chain folding; BGP code is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "Explicit next-hop addresses in" | agrees | Unrelated to BGP next-hop addresses; policy code is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | Unrelated to BGP originated routes; BGP code is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "Every automatic filter-chain member Ze inserts" | agrees | Unrelated to implied filter display; filter code is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | Daemon startup behavior is unchanged; both daemons start with valid configs and reach `Ze running.`. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "The rule of 2026-11-23 above, that a configuration which holds a feature" | agrees | Daemon startup exclusion semantics are unchanged; scenario uses plane-matched configs. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | Essential service boot behavior is unchanged. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "Each plugin registers its own implied entry in" | agrees | Plugin mandatory registrations are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "When a plugin whose `mandatory` value is `yes` fails at boot" | agrees | Boot failure handling is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "Keep existing plugin failure handling. This supersedes both plugin proposals" | agrees | Plugin failure handling and config apply ordering are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "The reactor's subscriber of" | agrees | BGP reactor subscriber locking is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | BGP reactor write commands are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "An incomplete BGP peer definition, an undecodable peer family" | agrees | BGP peer failure handling is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "An accepted configuration commit retries every BGP neighbour" | agrees | BGP reload retry behavior is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Firewall YANG schema is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | MPLS and RIB subsystems are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Ze #1 uses `vppShowLogin` (`profile [ admin ]`) to authorize `ze cli` over ephemeral SSH without altering built-in profile resolution. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "A BGP prefix-list entry may name an address group" | agrees | BGP prefix-list handling is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | BGP router-id sharing is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "Ze never starts with a policy route (`policy route`) left out" | agrees | Policy route startup handling is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment/actions.go` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | Config rescue startup path is untouched. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/test/deployment/vppevidence.go` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Placing `ipsec-vpp-tunnel` in `VPP.optInScenarioRuns()` and computing `evidenceKernelCapabilities(steps)` keeps the 16 default pure-VPP scenarios on `KernelCapabilitiesNone()` (running on stock Linux with zero kernel probe and keeping `TestVPPUserspaceProofsSkipKernelCapabilitiesProbe` green) while checking `interoplab.KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*")` at pre-flight whenever `ipsec-vpp-tunnel` is selected so a host lacking Linux IPsec capabilities fails fast before starting VPP. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/test/deployment/vppevidence.go` | "End the historical 4.2 api-flow comparison when the first route has been added back" | agrees | Unrelated to ExaBGP 4.2 api-flow comparison. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/test/deployment/vppevidence.go` | "Repair the scoped VPN helper startup race in spec #4." | agrees | Unrelated to ExaBGP VPN helper race. |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `internal/component/ike/README.md` | "The IPsec engine (the `ike` plugin) runs inside the daemon only, for now, and a process of its own (`external { run \"ze plugin ike\"; }`) is refused." | agrees | Both `ze` daemons in `ipsec-vpp-tunnel` run the `ike` plugin in-process with no `external` block or separate-process CLI handler; `internal/component/ike/engine` registration is untouched. |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/le/test/deployment/vppevidencecleartext.go` | "In VPP v26.06, `ipsec_set_interface_spd` stores one `spd_index` per `sw_if_index` in `im->spd_index_by_sw_if_index` (so one SPD may bind to multiple interfaces), refuses an add on an interface that already holds an SPD with `VNET_API_ERROR_SYSCALL_ERROR_2`, and enables `ipsec4/6-output-feature` on `ip4/6-output` (egress interface) and `ipsec4/6-input-feature` on `ip4/6-unicast` (receiving interface)." | agrees | Ze #1 sets `vpn ipsec interface tap52`, binding Ze's single VPP SPD to `tap52` so egress traffic toward `10.151.2.0/24` hits `ipsec4-output-feature` (`esp4-encrypt`) and inbound ESP arriving from `192.0.2.2` hits `ipsec4-input-feature` (`esp4-decrypt`). |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/le/test/deployment/vppevidencecleartext.go` | "In VPP v26.06, `ipsec_sa_v5_dump` (`send_ipsec_sa_v5_details`) walks every SA and emits `entry` (`ipsec_sad_entry_v4`, including `anti_replay_window_size` from `irt->anti_replay_window_size`, whereas `replay_window` on v3/v4/v5 is the 64-bit sliding bitmap `ipsec_sa_anti_replay_get_64b_window(irt)`), encodes `entry.tunnel` only when `IS_TUNNEL` is set, and emits `stat_index` indexing the combined counter vector `/net/ipsec/sa` (`vlib_combined_counter_main_t ipsec_sa_counters`, zeroed per SA on creation); `ipsec_spds_dump` walks every SPD's `spd_id`, and `ipsec_spd_dump` emits every entry of a given `spd_id` across all `ipsec_spd_policy_type_t` buckets when `sa_id == ~0` (`0xffffffff`)." | agrees | AC-12c asserts `show vpn ipsec dataplane sa \| json` reports live `/net/ipsec/sa` `packets >= 5` and `bytes > 0` for both negotiated SPIs and `show vpn ipsec dataplane policy \| json` reports the `tap52` SPD's PROTECT and IKE BYPASS entries. |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/le/test/deployment/vppevidencecleartext.go` | "In VPP v26.06, `ipsec_input_policy_match` matches inbound tunnel-mode PROTECT entries by `(spi, da, sa)` in `ip4_inbound_tun_protect_policies` (each referencing one `sa_id`), `ipsec_spd_entry_add_del_v2` matches an SPD entry by its entire struct content rather than upserting by selector, and `ipsec_sad_entry_del` can return `retval == 0` while an SPD entry still references the SA." | agrees | AC-12d stops Ze #1 cleanly and verifies `vppctl show ipsec sa` and `vppctl show ipsec all` hold zero residual SAs and zero SPD entries bound to `tap52`, proving full SPD-then-SAD cleanup on real daemon shutdown. |
| `docs/architecture/ike/ipsec-dataplane-inspection.md` | Decision: the counters come from the kernel | `internal/component/ike/cmd/show_dataplane.go` | "VPP `ipsec_sa_t` holds no byte or packet lifetime ceilings, so VPP sets `SAInfo.LimitsUnknown` to true. `show vpn ipsec dataplane sa` then emits `null` for `bytes-hard` and `packets-hard` instead of `0`" | agrees | AC-12c verifies `bytes-hard` and `packets-hard` are `null` on Ze #1's `show vpn ipsec dataplane sa \| json` rows, distinguishing VPP readback from kernel XFRM alongside `spd: "tap52"` and empty default-netns Linux XFRM. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Operator or CI invokes `./le test deployment vpp scenario ipsec-vpp-tunnel` (or combines it with other scenarios via repeated `scenario <name>`).
- `internal/le/test/deployment/actions.go` dispatches `runVPPHere` -> `VPP.Run` -> `VPP.selectedScenarioRuns` -> `evidenceKernelCapabilities(steps)` -> `buildCheckedDaemon` -> `VPP.runIPsecVPPTunnel(container, work)`.

### Transformation Path
1. **Pre-flight kernel capability gate & container bootstrap:** `evidenceKernelCapabilities(steps)` returns `interoplab.KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*")` when `VPPScenarioIPsecVPPTunnel` is in `steps` (and `interoplab.KernelCapabilitiesNone()` otherwise), so `buildCheckedDaemon` fails fast before image inspection or container start if the host kernel lacks Linux IPsec support. `needsNetns(steps)` returns true when `ipsec-vpp-tunnel` is selected, so `evidenceContainerSpec(withNetns=true)` adds `CAP_SYS_ADMIN` alongside `CAP_NET_ADMIN` (never `--privileged`). `runIPsecVPPTunnel` restarts VPP with `vppIfaceStartupConfig` (enabling `linux_cp_plugin.so` and `linux_nl_plugin.so` with `lcp-sync` and `lcp-auto-subint`).
2. **Topology construction (single container, two TAPs + one LCP mirror + two netnses):**
   - Create Linux namespaces `ipsec-lan` and `ipsec-peer` (removing stale ones first if present).
   - Create VPP `tap51` (`host-if-name ipsec-lan0`, up, VPP IP `10.151.1.1/24`), move `ipsec-lan0` into `ipsec-lan`, assign `10.151.1.2/24`, set `lo` and `ipsec-lan0` up, and add default route via `10.151.1.1`.
   - Create VPP `tap52` (`host-if-name ipsec-wan0`, up, VPP IP `192.0.2.1/24`), add VPP static route `ip route add 10.151.2.0/24 via 192.0.2.2 tap52`, and create LCP mirror `lcp create tap52 host-if ipsec-rtr0`.
   - In default netns: assign `192.0.2.1/24` to `ipsec-rtr0`, bring `ipsec-rtr0` up, and set `promote_secondaries=1` on `ipsec-rtr0`.
   - In `ipsec-peer` netns: move `ipsec-wan0` into `ipsec-peer`, assign `192.0.2.2/24`, bring `lo` and `ipsec-wan0` up, create dummy interface `ipsec-dst0` with `10.151.2.2/24` up, and add route `10.151.1.0/24 via 192.0.2.1 dev ipsec-wan0`.
3. **Concurrent real `ze` daemons (zero `ze.test.ike.*` overrides):**
   - Start **Ze #2** (kernel XFRM responder) inside `ipsec-peer` netns with `/run/ze/ipsec-vpp-tunnel-peer.conf/ze.conf`: `interface { backend kernel; }`, `vpn { ipsec { backend kernel; unmatched bypass; application-override allow; ike-group IKE-PEER ...; esp-group ESP-PEER ...; site-to-site { peer vpp-gw { connection-type respond; local-address 192.0.2.2; remote-address 192.0.2.1; icmp-error-check false; authentication { mode pre-shared-secret; ... } traffic-selector 1 { local { prefix 10.151.2.0/24; } remote { prefix 10.151.1.0/24; } } } } } }`. Wait for `Ze running.`.
   - Start **Ze #1** (VPP gateway initiator) in container default netns with `/run/ze/ipsec-vpp-tunnel-gw.conf/ze.conf` and `ZE_SSH_EPHEMERAL=/run/ze/ipsec-vpp-tunnel-gw.conf/ssh.addr`: `vpp { enabled true; external true; api-socket /run/vpp/api.sock; stats { socket-path /run/vpp/stats.sock; } lcp { enabled false; } }`, `interface { backend vpp; }`, `vpn { ipsec { backend vpp; interface tap52; unmatched bypass; application-override allow; ike-group IKE-VPP ...; esp-group ESP-VPP ...; site-to-site { peer branch-1 { connection-type initiate; local-address 192.0.2.1; remote-address 192.0.2.2; icmp-error-check false; authentication { mode pre-shared-secret; ... } traffic-selector 1 { local { prefix 10.151.1.0/24; } remote { prefix 10.151.2.0/24; } } } } } }`, plus `vppShowLogin` system auth block. Wait for `Ze running.` and `ssh.addr`.
4. **Control-plane negotiation & VPP-only SA install (AC-12a):**
   - Ze #1 binds its VPP SPD to `tap52` via `iface.ResolveVPPIndex("tap52")` and installs pre-PROTECT IKE UDP 500/4500 BYPASS entries for `192.0.2.1`.
   - Ze #1 initiates real IKEv2 (`IKE_SA_INIT` + `IKE_AUTH`, AES-GCM-256 / SHA-256 / DH-14, PSK) from `ipsec-rtr0` (`192.0.2.1:500`) across `tap52` IKE BYPASS to Ze #2 (`192.0.2.2:500`).
   - Harness polls Ze #1 `ze cli -c "show vpn ipsec | json"` until peer `branch-1` reaches `state: "established"` with non-zero `child-sa.inbound-spi` and `child-sa.outbound-spi`.
   - Harness verifies `vppctl show ipsec sa` holds both negotiated SPIs via `findVPPSAIndexBySPI`, verifies `vppctl show ipsec all` holds outbound/inbound PROTECT policies on `tap52`'s SPD, and verifies `ip xfrm state` and `ip xfrm policy` in Ze #1's default netns are 100% empty.
5. **Encrypted data-plane traffic verification (AC-12b):**
   - Run `ip netns exec ipsec-lan ping -c 5 -W 2 10.151.2.2` and assert 5/5 replies (0% packet loss).
   - Echo requests traverse `ipsec-lan0` -> `tap51` -> VPP `ip4-lookup` -> `tap52` `ipsec4-output-feature` -> `esp4-encrypt` (VPP outbound SA) -> `ipsec-wan0` -> Linux kernel `ipsec-peer` inbound XFRM decrypt -> `ipsec-dst0`.
   - Echo replies traverse `ipsec-dst0` -> Linux kernel `ipsec-peer` outbound XFRM encrypt -> `ipsec-wan0` -> VPP `tap52` `ipsec4-input-feature` -> `esp4-decrypt` (VPP inbound SA) -> `ip4-unicast` -> `tap51` -> `ipsec-lan0`.
   - Harness resolves both runtime SA indices via `findVPPSAIndexBySPI` and reads `vppctl show ipsec sa <index>` via `parseVPPSACounters` to verify both VPP outbound SA and VPP inbound SA report `packets >= 5` and `bytes > 0`, and verifies `ip netns exec ipsec-peer ip -s xfrm state` reports `packets >= 5` on both inbound and outbound kernel XFRM states.
6. **Operator readback via Ze #1 CLI (AC-12c):**
   - Run `show vpn ipsec dataplane sa | json`, `show vpn ipsec dataplane policy | json`, `show vpn ipsec dataplane drift | json`, and `show vpn ipsec | json` against live Ze #1.
   - Assert both negotiated SPIs appear in `show vpn ipsec dataplane sa | json` with `if-id: 0`, `bytes-hard: null`, `packets-hard: null`, `packets >= 5`, and `bytes > 0`; assert `show vpn ipsec dataplane policy | json` reports `spd: "tap52"`, `if-index == tap52_sw_if_index`, PROTECT policies for `10.151.1.0/24 <-> 10.151.2.0/24` (`role: "child-sa"`), and IKE BYPASS policies for UDP 500/4500 (`role: "ike-bypass"`); assert `show vpn ipsec dataplane drift | json` reports `drift: []`; assert `show vpn ipsec | json` reports `counters-known: true` with `packets-in >= 5`, `packets-out >= 5`, `bytes-in > 0`, `bytes-out > 0`.
7. **Clean shutdown teardown (AC-12d):**
   - Stop Ze #1 via `stopVPPProcess` and confirm zero SAs in `vppctl show ipsec sa` and zero SPD bindings/entries on `tap52` in `vppctl show ipsec all`.
   - Stop Ze #2 via `stopVPPProcess` and tear down `tap51`, `tap52`, `ipsec-rtr0`, `ipsec-lan`, and `ipsec-peer` cleanly in deferred cleanup.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Host `le` harness ↔ Docker VPP container | `interoplab.Docker` `ExecAttached` (`vppctl`, `ip`, `ze start`, `ze cli`, `ping`) | No |
| Host `le` harness ↔ Docker host kernel pre-flight | `buildCheckedDaemon` with `evidenceKernelCapabilities(steps)` (`ze doctor kernel-capabilities subsystem ...`) | No |
| Ze #1 (default netns) ↔ VPP v26.06 | GoVPP binary API (`/run/vpp/api.sock`) and stats segment (`/run/vpp/stats.sock`) | No |
| Ze #1 (default netns) ↔ Ze #2 (`ipsec-peer` netns) | Real IKEv2 UDP 500/4500 via `ipsec-rtr0` <-> VPP `tap52` LCP <-> `ipsec-wan0` | No |
| `ipsec-lan` host ↔ VPP `tap51`/`tap52` ↔ `ipsec-peer` kernel XFRM | Real ICMPv4 encapsulated in tunnel-mode ESP (IP proto 50, AES-GCM-256) | No |
| Harness ↔ Ze #1 CLI | Ephemeral SSH listener (`ZE_SSH_EPHEMERAL`) via `ze cli -c "... \| json"` | No |

### Changed-Wire Census

No network wire format, YANG schema, GoVPP binary API struct, RPC envelope, or persisted file format is changed by this spec. This spec adds an opt-in test-harness evidence scenario under `internal/le/test/deployment/` that drives existing unmodified `ze` binaries, VPP v26.06 CLI, Linux `ip xfrm`, and `ze cli` JSON output surfaces.

**Search evidence:** Inspected `internal/component/ike/cmd/show_ipsec.go` (`saToMap`, `addChildCounters`), `internal/component/ike/cmd/show_dataplane.go` (`handleShowVPNIPsecDataplaneSA`, `handleShowVPNIPsecDataplanePolicy`, `handleShowVPNIPsecDataplaneDrift`, `saInfoToMap`, `policyInfoToMap`), `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang`, `internal/component/ike/dataplane/vpp.go`, `internal/component/ike/dataplane/vpp_policy.go`, and `internal/component/ike/dataplane/vpp_readback.go`; zero product wire/schema/RPC files sit under `## Subsystems changed` (`internal/le/test/deployment`). Positive control: `internal/le/test/deployment/vppevidencecleartext.go` (`findVPPSAIndexBySPI`, `parseVPPSACounters`) and `internal/le/test/deployment/vppevidencempls.go` (`queryMPLSForwarding`) consume existing `vppctl` and `ze cli | json` outputs without modifying any wire format.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Existing `show vpn ipsec \| json` and `show vpn ipsec dataplane sa/policy/drift \| json` JSON envelopes (unchanged) | writer | `internal/component/ike/cmd/show_ipsec.go` (`showVPNIPsecAllSAs`, `saToMap`) and `internal/component/ike/cmd/show_dataplane.go` (`handleShowVPNIPsecDataplaneSA`, `handleShowVPNIPsecDataplanePolicy`, `handleShowVPNIPsecDataplaneDrift`) | Read full producer implementations; no JSON key or schema is added or modified | Preserve unchanged: new scenario parser reads existing keys (`peer-name`, `state`, `child-sa`, `sas`, `policies`, `drift`) strictly and rejects missing fields |
| Existing `show vpn ipsec \| json` and `show vpn ipsec dataplane sa/policy/drift \| json` JSON envelopes (unchanged) | reader | New scenario parser in `internal/le/test/deployment/` (`parseIPsecTunnelShowJSON`, `parseIPsecTunnelDataplaneSAJSON`, `parseIPsecTunnelDataplanePolicyJSON`, `parseIPsecTunnelDataplaneDriftJSON`) | New consumer added in test harness only, matching existing producer keys | New reader validated by unit tests against real producer payloads and negative/malformed cases |

### Integration Points
- `internal/le/test/deployment/vppevidence.go` (`optInScenarioRuns`, `needsNetns`, `evidenceKernelCapabilities`, `Run`) - Registers `VPPScenarioIPsecVPPTunnel` as an opt-in scenario, enables `CAP_SYS_ADMIN` when selected, and scopes host kernel capability checks via `evidenceKernelCapabilities(steps)`.
- `internal/le/test/deployment/vppevidencescenarios.go` - Declares `VPPScenarioIPsecVPPTunnel = "ipsec-vpp-tunnel"`.
- `internal/le/test/deployment/vppevidencempls.go` (`vppShowLogin`, `awaitContainerAddress`), `vppevidencenat44.go` (`restartVPPWithConfig`), and `vppevidencecleartext.go` (`vppShowIPsecSACmd`, `findVPPSAIndexBySPI`, `parseVPPSACounters`) - Reused directly with zero duplicated helpers.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Both daemons run unmodified `ze start` with zero `ze.test.ike.dataplane` or `ze.test.ike.port` overrides; IKEv2 crosses VPP `tap52` via LCP `ipsec-rtr0`, SAs install via GoVPP, ICMP traffic crosses VPP `esp4-encrypt`/`esp4-decrypt` and peer kernel XFRM, and readback flows through live `ze cli`. |
| No unintended coupling (components stay isolated) | Yes | All edits stay inside `internal/le/test/deployment`; zero imports of `internal/component/ike/...` or `internal/component/vpp/...` are added to `le`, preserving the `ze`/`le` boundary. |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses the existing VPP evidence container, `optInScenarioRuns`, `restartVPPWithConfig`, `vppIfaceStartupConfig`, `vppShowLogin`, `awaitContainerAddress`, `stopVPPProcess`, `findVPPSAIndexBySPI`, and `parseVPPSACounters`. |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Test harness only; no packet-path or wire-encoding product code is touched. |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | No new CLI verb, plugin, or core switch is added; the scenario plugs into `VPP.optInScenarioRuns()`, the existing opt-in scenario table of `internal/le/test/deployment`. |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched `internal/le/test/deployment/*.go` for `VPPScenario` and `optInScenarioRuns`: `selectedScenarioRuns()` derives its valid-name set and error list dynamically from `scenarioRuns()` + `optInScenarioRuns()`, `actions.go` accepts any `scenario <name>` string without enumerating scenario names, and only `optInScenarioRuns()` (declaration table), `needsNetns()` (capability predicate), and `evidenceKernelCapabilities()` (kernel capability predicate) reference `VPPScenarioIPsecVPPTunnel`. |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Running Ze #2 with `vpn ipsec backend kernel` inside `ipsec-peer` netns requires both Linux IPsec kernel capabilities (`ipsec`, `ipsec-esp-*`, `ipsec-transform-*`, checked at pre-flight by `evidenceKernelCapabilities`) and Ze's runtime kernel `XFRMA_ZE_CAPS` receipt (`7.3.0-ze`+ with all 7 feature bits, checked by `xfrmBackend.InstallSA`). | `internal/le/interoplab/ipsec/ipsec.go`, `internal/component/ike/dataplane/xfrm_state_scope_linux.go` (`checkXFRMStateScopeCapabilities`), and `internal/component/ike/engine/child.go` (`installChildDataplane`). | On a host lacking Linux IPsec kernel capabilities, `buildCheckedDaemon` refuses pre-flight; on a stock kernel having base XFRM but lacking `XFRMA_ZE_CAPS`, Ze #2 refuses Child SA installation with `ErrSAOptionRefused` and AC-12a fails with Ze #2's `opererr` log tail. | `TestVPPIPsecTunnelScenarioWiringAndCapabilities` + live `./le test deployment vpp scenario ipsec-vpp-tunnel` on `Rex Claude` (`82e662d8e2`, EXIT=0). | confirmed |
| A-2 | Setting `vpp { enabled true; external true; api-socket /run/vpp/api.sock; stats { socket-path /run/vpp/stats.sock; } lcp { enabled false; } }` on Ze #1 preserves the harness-created `lcp create tap52 host-if ipsec-rtr0` mirror while allowing `iface.ResolveVPPIndex("tap52")` and `iface.Addresses("tap52")` to read `tap52`'s VPP `sw_if_index` and `192.0.2.1` address. | `internal/le/test/deployment/vppevidencenat44.go` (`vppNAT44Config`), `internal/component/iface/resolve.go` (`ResolveVPPIndex`, `Addresses`), and `internal/component/ike/dataplane/vpp_policy.go` (`vppResolveInterfaceAddrs`). | Ze #1 fails to resolve `tap52` or fails to install pre-PROTECT IKE bypass for `192.0.2.1`, blocking IKEv2 establishment. | Live `cli-dataplane-readback` (`82e662d8e2`): `show vpn ipsec dataplane policy \| json` reported 7 entries on `spd: "tap52"` (`if-index 2`) including 4 `ike-bypass`, 2 `child-sa`, and 1 `tunnel-encap-bypass`. | confirmed |
| A-3 | Both Ze #1 (`backend vpp`) and Ze #2 (`backend kernel` inside container without `CAP_BPF`) accept `unmatched bypass`, `application-override allow`, and per-peer `icmp-error-check false` under `ze-ipsec-conf.yang` and `verifyIPsecCommit`. | `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang`, `internal/component/ike/engine/config_verify_commit.go`, and `internal/component/ike/engine/rfc4301_application_override_test.go`. | Either daemon rejects its startup config or fails to apply the IKEv2 peer. | `TestVPPIPsecTunnelConfigs` + live startup of Ze #1 and Ze #2 to `Ze running.` establishing `branch-1` (`82e662d8e2`, `ikev2-vpp-sa-install` PASS). | confirmed |
| A-4 | Patched VPP v26.06 (`ze-vpp-deployment:latest` with patches `0106`, `0109`, and `0110`) re-injects `esp4-decrypt` tunnel-mode inner packets onto `ip4-unicast` with the decrypted flag so `ipsec4-input-feature` passes decrypted echo replies (`10.151.2.2 -> 10.151.1.2`) to `ip4-lookup` -> `tap51` without falsely dropping them as cleartext. | `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (`Facts`) and `internal/le/test/deployment/vppevidencecleartext.go` (`vppIPsecInputDecrypted`). | Echo replies would decrypt in `esp4-decrypt` then drop at `ipsec4-input-feature`, causing `ping` to fail with 100% loss while VPP inbound SA counter still increments. | Live `vpp-esp-traffic` (`82e662d8e2`): 5/5 encrypted ICMP echoes passed (VPP out 5pkts/520B, VPP in 5pkts/600B, `ipsec-peer` XFRM 5pkts/420B each way) after fixing outbound ESP encap bypass (`e841bde7c9`) and patch `0110` (`82e662d8e2`). | confirmed |
| A-5 | Stopping Ze #1 with `SIGTERM` (`stopVPPProcess`) invokes `vppBackend.Close()`, which deletes every SPD entry (PROTECT, IKE BYPASS, and outbound tunnel encap bypass), unbinds `tap52`, deletes Ze's SPD, and deletes both SAD entries so VPP holds zero residual SAs and zero SPD bindings on `tap52`. | `internal/component/ike/dataplane/vpp.go` (`removeInstalled`, `Close`) and `internal/component/ike/engine/register.go` (`runEngine` shutdown). | Residual SAs or SPD bindings remain in VPP after Ze #1 exits, failing AC-12d. | Live `teardown-clean` (`82e662d8e2`): stopping Ze #1 removed every VPP SA and every SPD binding and entry on `tap52`. | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Running `ipsec-vpp-tunnel` on a host kernel lacking Linux IPsec capabilities or `XFRMA_ZE_CAPS` fails pre-flight or Ze #2 Child SA install. | Pre-flight refuses via `evidenceKernelCapabilities` before Docker start when `ipsec`/`ipsec-esp-*`/`ipsec-transform-*` is absent; on a kernel with base XFRM but no `XFRMA_ZE_CAPS`, Ze #2 log tail names `Ze cannot verify kernel support for the IPsec SA's complete traffic selector scope`. | Keep `ipsec-vpp-tunnel` in `optInScenarioRuns()` so default `./le test deployment vpp` stays pure-VPP on stock Linux, scope `evidenceKernelCapabilities(steps)` to fail fast when selected, surface Ze #2's log tail in AC-12a failure evidence, and run live proof on Ze's runtime kernel (`claude` or `./le test qemu docker-lab`). |
| R-2 | Stale VPP TAPs, LCP mirrors, or netnses from an earlier scenario or interrupted run collide with `tap51`/`tap52`/`ipsec-rtr0`/`ipsec-lan`/`ipsec-peer`. | `ip netns add` or `create tap id 51/52` fails at topology setup. | Use disjoint TAP IDs (`51`/`52` vs `nat44`'s `41`/`42`), restart VPP cleanly via `restartVPPWithConfig(vppIfaceStartupConfig)`, delete stale netnses/links before creation, and clean up every netns, link, LCP pair, and TAP in deferred teardown. |
| R-3 | Two concurrent `ze` daemons collide on `/run/ze` config store locks or `pkill` signal patterns. | Second daemon fails to acquire `database.lock` or stopping Ze #1 terminates Ze #2 prematurely. | Give Ze #1 and Ze #2 distinct config directories (`/run/ze/ipsec-vpp-tunnel-gw.conf` and `/run/ze/ipsec-vpp-tunnel-peer.conf`), separate `ZE_CONFIG_DIR` values, and anchored full-command `pkill` patterns (`^...$`) distinguishing `ip netns exec ipsec-peer ...` from the root-netns daemon. |
| R-4 | A vacuous test passes via cleartext forwarding without ESP encryption/decryption (for example if VPP forwarded `10.151.1.2 -> 10.151.2.2` in the clear). | `ping` succeeds while VPP SA counters or `ipsec-peer` kernel XFRM state counters remain `0`. | Require ALL FOUR counters to be `>= 5` (`bytes > 0`): VPP outbound SA, VPP inbound SA, `ipsec-peer` inbound XFRM state, and `ipsec-peer` outbound XFRM state, matched by the exact negotiated SPIs, PLUS empty `ip xfrm state`/`policy` in Ze #1's default netns. |
| R-5 | `ip -s xfrm state` or teardown `show ipsec all` output format varies across minor whitespace or counter lines, causing brittle parsing. | Unit tests or live run fail to extract SPI or packet/byte counters from valid output. | Reuse `findVPPSAIndexBySPI` and `parseVPPSACounters` (`vppevidencecleartext.go`) directly for `vppctl show ipsec sa` and `show ipsec sa <index>`, write strict fail-closed parsers only for `ip -s xfrm state` (`spi 0x...` + `current: N(bytes) M(packets)`), empty default-netns `ip xfrm`, and teardown `show ipsec sa`/`all`, and pin them with positive and negative unit tests. |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Only `./le test deployment vpp scenario ipsec-vpp-tunnel` (opt-in dev/CI test harness); default 16 pure-VPP scenarios and zero shipped `ze` product code, YANG schemas, or user-facing runtime paths are affected. |
| How is it reverted? | Single commit revert of the files under `internal/le/test/deployment/` and the test documentation updates. |
| Who else touches this path? | Other VPP deployment evidence scenarios under `internal/le/test/deployment/vppevidence*.go`. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le test deployment vpp scenario ipsec-vpp-tunnel` (`VPP.optInScenarioRuns` + `selectedScenarioRuns`) | → | Selects `VPPScenarioIPsecVPPTunnel` without altering the 16 default `scenarioRuns()` | `TestVPPIPsecTunnelScenarioWiringAndCapabilities` and `TestVPPScenarioTableNamesEveryProducerScenario` (`internal/le/test/deployment/vppevidence_test.go`) |
| `evidenceKernelCapabilities(steps)` + `needsNetns(steps)` in `VPP.Run` | → | Default `scenarioRuns()` returns `KernelCapabilitiesNone()` (zero host kernel probe); selecting `ipsec-vpp-tunnel` returns `KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*")` and `needsNetns == true` (`CAP_SYS_ADMIN`, never `--privileged`) | `TestVPPIPsecTunnelScenarioWiringAndCapabilities` and `TestVPPUserspaceProofsSkipKernelCapabilitiesProbe` (`internal/le/test/deployment/daemonkernel_test.go`) |
| Live VPP deployment runner (`./le test deployment vpp scenario ipsec-vpp-tunnel`) | → | Two real `ze` daemons (`backend vpp` vs `backend kernel`) negotiating IKEv2, installing VPP SAs/SPD, encrypting/decrypting ICMP, reading back via `ze cli`, and tearing down cleanly | Live execution of `./le test deployment vpp scenario ipsec-vpp-tunnel` on Ze's runtime kernel |

## Acceptance Criteria

Preserves umbrella criterion **AC-12** ("VPP backend active: XFRM SAs installed via VPP API instead of the netlink socket; traffic encrypted/decrypted by VPP") and decomposes it into five verifiable sub-criteria:

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-12a | Ze #1 (`vpn ipsec backend vpp`, `interface tap52`, `unmatched bypass`, `application-override allow`, `icmp-error-check false`, no `ze.test.ike.*` override) and Ze #2 (`vpn ipsec backend kernel` in netns `ipsec-peer`) start concurrently in the single VPP v26.06 container with `tap51`/`tap52`/`ipsec-rtr0` configured. | Ze #1 CLI `show vpn ipsec \| json` reports peer `branch-1` in state `established` with non-zero `child-sa.inbound-spi` and `child-sa.outbound-spi`; `vppctl show ipsec sa` resolves both negotiated SPIs via `findVPPSAIndexBySPI` and `vppctl show ipsec all` holds outbound/inbound PROTECT policies bound to `tap52`'s SPD; `ip xfrm state` and `ip xfrm policy` in Ze #1's default namespace are completely empty (zero SAs, zero policies). | Only Ze #1's negotiated outbound/inbound VPP SAs and `tap52` SPD entries (PROTECT + pre-PROTECT IKE UDP 500/4500 BYPASS) exist in VPP; zero Linux XFRM states or policies are permitted in Ze #1's default namespace because AC-12 specifically proves GoVPP API installation instead of Linux netlink XFRM. |
| AC-12b | With the tunnel established under AC-12a, run `ip netns exec ipsec-lan ping -c 5 -W 2 10.151.2.2`. | `ping` reports 5 transmitted, 5 received (0% packet loss); VPP's outbound SA (resolved via `findVPPSAIndexBySPI` on Ze #1's `outbound-spi`) AND VPP's inbound SA (resolved via `findVPPSAIndexBySPI` on Ze #1's `inbound-spi`) both report `packets >= 5` and `bytes > 0` via `parseVPPSACounters` on `vppctl show ipsec sa <index>`; `ip netns exec ipsec-peer ip -s xfrm state` reports `packets >= 5` on both inbound (decrypted from VPP) and outbound (encrypted to VPP) kernel XFRM states for those same SPIs. | Counter values above 5 are permitted if duplicate/retransmit packets occur, provided every asserted SA carries `packets >= 5` and `bytes > 0`; zero packets on any of the four SAs is never permitted because that would prove cleartext forwarding instead of ESP encryption/decryption. |
| AC-12c | After AC-12b traffic completes, query live Ze #1 over its ephemeral SSH CLI (`show vpn ipsec \| json`, `show vpn ipsec dataplane sa \| json`, `show vpn ipsec dataplane policy \| json`, `show vpn ipsec dataplane drift \| json`). | `show vpn ipsec dataplane sa \| json` lists both negotiated SPIs with `if-id: 0`, `proto: "esp"`, `mode: "tunnel"`, `bytes-hard: null`, `packets-hard: null`, `packets >= 5`, and `bytes > 0`; `show vpn ipsec dataplane policy \| json` lists `spd: "tap52"` with `if-index` matching `tap52`'s `sw_if_index`, both PROTECT policies (`role: "child-sa"`, `action: "protect"`) for `10.151.1.0/24 <-> 10.151.2.0/24`, and IKE UDP 500/4500 BYPASS policies (`role: "ike-bypass"`, `action: "bypass"`); `show vpn ipsec dataplane drift \| json` returns empty `drift: []`; `show vpn ipsec \| json` reports `counters-known: true`, `packets-in >= 5`, `packets-out >= 5`, `bytes-in > 0`, and `bytes-out > 0`. | Extra VPP-internal or unrelated rows are not permitted on a freshly restarted VPP instance; only Ze #1's two negotiated SAs and its `tap52` SPD entries (PROTECT + IKE BYPASS) may appear, because clean isolation proves readback accuracy with no leftover probe state. |
| AC-12d | Stop Ze #1 cleanly via `stopVPPProcess` (`SIGTERM` -> clean exit), then inspect VPP and run deferred topology teardown (stopping Ze #2 and removing `tap51`, `tap52`, `ipsec-rtr0`, `ipsec-lan`, `ipsec-peer`). | After Ze #1 stops, `vppctl show ipsec sa` holds zero SAs and `vppctl show ipsec all` holds zero SPD entries or interface bindings on `tap52`; after deferred cleanup, `ipsec-lan` and `ipsec-peer` namespaces and `ipsec-rtr0`/`tap51`/`tap52` are removed with no leaked daemon processes (`checkDaemonsStopped() == nil`). | None: zero residual VPP SAs, zero residual `tap52` SPD entries, zero residual namespaces, and zero surviving daemon processes are permitted so shared-container isolation holds. |
| AC-12e | Run unit tests in `internal/le/test/deployment`. | `scenarioRuns()` keeps the 16 pure-VPP default scenarios and `optInScenarioRuns()` registers `VPPScenarioIPsecVPPTunnel`; `evidenceKernelCapabilities` returns `KernelCapabilitiesNone()` for `scenarioRuns()` and `KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*")` when `ipsec-vpp-tunnel` is selected (and pre-flight refuses a host stub missing IPsec capabilities before `image inspect`); `needsNetns` returns true for `ipsec-vpp-tunnel` and false for non-netns scenarios while `evidenceContainerSpec` never passes `--privileged`; rendered Ze #1 and Ze #2 configs include required VPP/kernel leaves and zero `ze.test.ike.*` overrides; parsers for `show vpn ipsec \| json`, `show vpn ipsec dataplane sa/policy/drift \| json`, `vppctl show ipsec sa`/`all` (reusing `findVPPSAIndexBySPI` and `parseVPPSACounters`), `ip xfrm state/policy`, and `ip -s xfrm state` accept valid payloads and reject missing SPIs, zero counters, wrong `spd`, non-null VPP hard limits, or non-empty default-netns XFRM state. | None: every negative test case must return a non-empty fault or error so no parser or capability gate can fail open on missing or zero evidence. |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures Ze with `vpn ipsec backend vpp`, `vpn ipsec interface tap52`, and a site-to-site peer, then starts Ze against VPP | `ze.conf` -> `ze start` -> `vpp` plugin connects GoVPP -> `ike` plugin loads `vpp` dataplane (`DataPlaneSelector` + `ConfigNeeds`) -> `SetPolicyInterface("tap52")` binds VPP SPD + installs IKE UDP 500/4500 bypass -> real IKEv2 negotiates against remote peer -> `vppBackend.InstallSA`/`InstallPolicy` programs VPP SAD/SPD | `./le test deployment vpp scenario ipsec-vpp-tunnel` (AC-12a) |
| 2 | Sends IPv4 traffic between the LAN behind Ze/VPP and the remote site subnet | `ipsec-lan` -> `tap51` -> VPP `ip4-lookup` -> `tap52` `ipsec4-output-feature` -> `esp4-encrypt` -> WAN ESP -> peer kernel XFRM decrypt/encrypt -> `tap52` `ipsec4-input-feature` -> `esp4-decrypt` -> `tap51` -> `ipsec-lan` | `./le test deployment vpp scenario ipsec-vpp-tunnel` (AC-12b) |
| 3 | Inspects live VPP IPsec SAs, SPD policies, drift, and `/net/ipsec/sa` counters via Ze CLI | `ze cli` over SSH -> `show vpn ipsec` & `show vpn ipsec dataplane sa/policy/drift` -> `vppBackend.ListSAs`/`ListPolicies` + `vpp.IPsecSACountersForGeneration` -> JSON output | `./le test deployment vpp scenario ipsec-vpp-tunnel` (AC-12c) |
| 4 | Stops Ze cleanly and confirms VPP IPsec state is torn down without orphans | `SIGTERM` -> `ike` engine shutdown -> `vppBackend.Close` removes SPD entries, unbinds `tap52`, deletes SPD and SAD entries | `./le test deployment vpp scenario ipsec-vpp-tunnel` (AC-12d) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestVPPScenarioTableNamesEveryProducerScenario` (`vppevidence_test.go`) | Default `scenarioRuns()` remains the 16 pure-VPP scenarios in declaration order | |
| `TestVPPSelectedScenariosFilterAndOrder` (`vppevidence_test.go`) | Default selection returns 16 scenarios; selecting `ipsec-vpp-tunnel` alone resolves from `optInScenarioRuns()` and drops unrelated probes (`needsIPsecProbe`, `needsNAT44Probe`, `needsFirewallWaitProbe` all false) | |
| `TestVPPIPsecTunnelScenarioWiringAndCapabilities` | `optInScenarioRuns()` includes `VPPScenarioIPsecVPPTunnel`; `evidenceKernelCapabilities` returns `KernelCapabilitiesNone()` for default `scenarioRuns()` and `KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*")` when `ipsec-vpp-tunnel` is selected; a stubbed Docker host missing IPsec capabilities fails fast before `image inspect` when `Scenarios: []string{VPPScenarioIPsecVPPTunnel}`; `needsNetns` returns true for `ipsec-vpp-tunnel` and false for pure-VPP subsets (`ipv4-fib`, `ipsec`); `evidenceContainerSpec(withNetns=true)` grants `CAP_NET_ADMIN` + `CAP_SYS_ADMIN` and never `--privileged`; `TestVPPUserspaceProofsSkipKernelCapabilitiesProbe` stays green | |
| `TestVPPIPsecTunnelConfigs` | Ze #1 config renders `vpp { enabled true; external true; ... lcp { enabled false; } }`, `interface { backend vpp; }`, `vpn ipsec backend vpp`, `interface tap52`, `unmatched bypass`, `application-override allow`, `icmp-error-check false`, `traffic-selector 1`, and zero `ze.test.ike.*` strings; Ze #2 config renders `interface { backend kernel; }`, `vpn ipsec backend kernel`, `unmatched bypass`, `application-override allow`, `icmp-error-check false`, `connection-type respond`, and mirrored `traffic-selector 1` | |
| `TestParseIPsecTunnelShowJSON` | Parses valid `show vpn ipsec \| json` payload extracting `state`, `inbound-spi`, `outbound-spi`, `counters-known`, `packets-in/out`, `bytes-in/out`; rejects non-established state, missing `child-sa`, zero SPI, `counters-known: false`, or zero counters | |
| `TestParseIPsecTunnelDataplaneJSON` | Parses valid `show vpn ipsec dataplane sa \| json`, `policy \| json`, and `drift \| json`; rejects missing SPI, non-zero `if-id`, non-null `bytes-hard`/`packets-hard`, `packets < 5` or `bytes == 0`, missing `spd: "tap52"`, wrong `if-index`, missing PROTECT or IKE BYPASS policies, or non-empty drift | |
| `TestParseIPsecTunnelVPPAndXFRMOutputs` | Verifies `vppIPsecCleanFault` rejects residual SAs in `vppctl show ipsec sa` or residual `tap52` SPD bindings/entries in `vppctl show ipsec all` (while live SPI lookup reuses `findVPPSAIndexBySPI` + `parseVPPSACounters`), `ip xfrm state`/`policy` accepts empty output and rejects any non-empty line in Ze #1's default netns, and `ip -s xfrm state` verifies both inbound and outbound SPIs carry `packets >= 5` in `ipsec-peer` while rejecting missing SPI or `packets < 5` | |
| `TestParsePingReceivedCount` | Parses standard Linux `ping -c 5` summary (`5 packets transmitted, 5 received, 0% packet loss`) and rejects partial loss or malformed output | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Child SA SPI (inbound & outbound) | `1..4294967295` (RFC 4303 Section 2.1) | `1` and `4294967295` | `0` (refused as unnegotiated/reserved) | N/A (`uint32`) |
| ICMP ping received count | `5` (for `ping -c 5`) | `5` | `4` (any packet loss fails AC-12b) | N/A |
| VPP and peer XFRM SA `packets` counter | `>= 5` | `5` | `4` (fails AC-12b / AC-12c) | N/A (`uint64`) |
| VPP SA `bytes` counter | `>= 1` | `1` | `0` (fails AC-12b / AC-12c) | N/A (`uint64`) |
| VPP `tap52` `sw_if_index` | `>= 1` | `1` | `0` (`local0` refused) | N/A (`uint32`) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ipsec-vpp-tunnel` (real VPP deployment evidence scenario) | `internal/le/test/deployment/` via `./le test deployment vpp scenario ipsec-vpp-tunnel` | End-to-end real `ze` (`backend vpp`) <-> real `ze` (`backend kernel`) tunnel over VPP v26.06 with encrypted ping, CLI readback (`tunnel-encap-bypass` included), and clean teardown | PASS (`82e662d8e2`) |
| `dataplane-policy-spd-role.ci` (existing Linux XFRM daemon-path `.ci`) | `test/ipsec/dataplane-policy-spd-role.ci` | Exercises `show vpn ipsec dataplane policy` SPD and `PolicyRole` rendering through the live `ze` daemon on Linux XFRM (verifying `PolicyRoleTunnelEncapBypass` addition leaves kernel SPD roles intact) | existing |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `ipsec-vpp-tunnel` | `internal/le/test/deployment/` (`./le test deployment vpp scenario ipsec-vpp-tunnel`) | Real VPP v26.06 (FD.io VPP ESP dataplane) + real Linux kernel XFRM (via second `ze` daemon in `ipsec-peer` netns) | Proves AC-12 end to end: real IKEv2 over VPP WAN SPD IKE bypass, GoVPP SA/SPD install with zero default-netns XFRM, live bidirectional ESP encrypt/decrypt between FD.io VPP and Linux kernel XFRM, live `show vpn ipsec` / `show vpn ipsec dataplane` readback, and clean shutdown teardown; vacuity discriminated by verifying both VPP SA and kernel XFRM state counters increment `>= 5` on the exact negotiated SPIs | |

## Subsystems changed

- `internal/le/test/deployment` - Add the opt-in live-VPP v26.06 deployment evidence scenario `ipsec-vpp-tunnel` (`VPPScenarioIPsecVPPTunnel`), wire it into `VPP.optInScenarioRuns`, `needsNetns`, and scenario-scoped `evidenceKernelCapabilities` in `vppevidence.go`, extend `vppevidencecleartext.go` (`vppLineMatchesSPI`, `parseVPPOutboundSACounters`) and `vppevidencerun.go` (`outboundSPDFault` for outbound ESP encap bypass), and add unit tests for scenario registration, scoped kernel capabilities, container capability scoping, config rendering, and JSON/CLI output parsers.
- `internal/component/ike/dataplane` - Add `PolicyRoleTunnelEncapBypass` (`"tunnel-encap-bypass"`) and outbound-only, endpoint-pinned ESP/AH encap bypass lifecycle (`ensureTunnelEncapBypass`, `releaseProtectEncapBypass`, `removeInstalled`, `normalizedEncapBypassLocked`) in `policy_role.go`, `vpp.go`, `vpp_policy.go`, and `vpp_readback.go` (uncovered by live AC-12b proof; never installed inbound so AC-10 stays intact) with unit tests.
- `third_party` - Add VPP v26.06 patch `third_party/vpp-patches-v26.06/0110-tunnel-fix-encap-copy-df-ip4-checksum.patch` and document it in `third_party/vpp-patches-v26.06/README.md` to fix upstream `tunnel_encap_fixup_4o4_w_chksum` passing `outer->tos` instead of `outer->flags_and_fragment_offset` to `ip_csum_update` when copying the DF bit (uncovered by live AC-12b proof).

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | Test harness only; uses existing `ze-ipsec-conf.yang` and `ze-ike-op.yang` unchanged |
| YANG validation constraints | N-A | No YANG leaves added or changed |
| YANG custom validators | N-A | No custom validators added or changed |
| CLI commands/flags | No | Reuses existing `./le test deployment vpp [scenario <name>]` command unchanged; default scenario count remains 16 because `ipsec-vpp-tunnel` is opt-in |
| CLI grammar (keyword before value) | N-A | No new CLI verb, keyword, or value kind added |
| Editor autocomplete | N-A | No config editor surface changed |
| Functional test for new RPC/API | N-A | No new RPC or API added; exercises existing `show vpn ipsec` and `show vpn ipsec dataplane` RPCs live |
| Pipe completeness | N-A | No new command handler added |
| Env var registration | N-A | No new environment variable introduced; uses zero `ze.test.ike.*` overrides and reuses existing `ZE_SSH_EPHEMERAL`, `ZE_CONFIG_DIR`, `ZE_LOG_*` |
| Doctor check for runtime dependencies | N-A | No new daemon runtime dependency added |
| Doctor code per problem class | N-A | No new daemon problem class added |
| Prometheus counters/metrics | N-A | No new Prometheus metrics added |
| BGP family surface (new SAFI / capability / attribute) | N-A | IPsec/VPP deployment test harness; no BGP family changes |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/ikev2-engine.md` (`Doc review` renewed for 2026-12-27 after updating `docs/guide/ipsec.md`; VPP IPsec remains post-release per `ai/META-DECISIONS.md`) |
| 2 | Config syntax changed? | No | Zero YANG or config parser changes (`git diff 01641426b2..HEAD -- '*.yang'` empty) |
| 3 | CLI command added/changed? | No | Existing `./le test deployment vpp scenario <name>` and `show vpn ipsec dataplane policy` commands keep unchanged grammar; `PolicyRoleTunnelEncapBypass` adds a rendered `role` value documented in `docs/guide/ipsec.md` and `docs/architecture/ike/ipsec-dataplane-inspection.md` |
| 4 | API/RPC added/changed? | No | Zero API or RPC changes |
| 5 | Plugin added/changed? | No | Zero plugin registrations changed |
| 6 | Has a user guide page? | Yes | `docs/guide/ipsec.md` (updated `show vpn ipsec dataplane policy` table row in Commit A to add `tunnel-encap-bypass` role and VPP WAN interface `spd` naming, with source anchors to `policy_role.go` and `vpp_readback.go`) |
| 7 | Wire format changed? | No | Zero Ze wire format changes (VPP patch `0110` fixes upstream VPP outer IPv4 checksum calculation) |
| 8 | Plugin SDK/protocol changed? | No | Zero SDK/protocol changes |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No new RFC requirement row or tag is added in `standards/rfc/short/`; this spec integrates umbrella AC-12 live proof and repairs two VPP outbound forwarding defects |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md` (`dd3044b01f`: added `ipsec-vpp-tunnel` to `./le test deployment vpp` netns-backed scenario list and source/test anchors) |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | `grep -rln "ipsec-vpp-tunnel\|tunnel-encap-bypass" docs/comparison.md website/compare/` returns 0 hits; VPP IPsec stays post-release |
| 12 | Internal architecture changed? | Yes | `docs/architecture/testing/interop.md` (`dd3044b01f`: documented opt-in `ipsec-vpp-tunnel` scenario), `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (`dd3044b01f`: added Facts for outbound tunnel ESP/AH encap bypass and VPP v26.06 DF checksum bug), `docs/architecture/ike/ipsec-dataplane-inspection.md` (`dd3044b01f`: added `tunnel-encap-bypass` to `role` table), `third_party/vpp-patches-v26.06/README.md` (`82e662d8e2`: documented patch `0110`) |
| 13 | Route metadata keys added/changed? | No | No route metadata changes |
| 14 | Prometheus counters added/changed? | No | No metric changes |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No product registrations changed |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Updated `docs/architecture/testing/interop.md`, `docs/functional-tests.md`, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `docs/architecture/ike/ipsec-dataplane-inspection.md` (`dd3044b01f`), `third_party/vpp-patches-v26.06/README.md` (`82e662d8e2`), `docs/guide/ipsec.md`, and `features/ikev2-engine.md` (Commit A); `website/labs/vpp-dataplane/index.html` anchors `vppevidence.go -- VPP.Run` for the default FIB/traffic/firewall lab (read in full and recorded under `checked:` in news fragment). |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Verified `./le test deployment vpp` descriptions in `docs/architecture/testing/interop.md` and `docs/functional-tests.md`, and `show vpn ipsec dataplane policy` in `docs/guide/ipsec.md` and `docs/architecture/ike/ipsec-dataplane-inspection.md`. |

### Public Pages (BLOCKING when an operator sees the change)

Live AC-12b verification surfaced two real product defects on the post-release VPP IPsec dataplane (`PolicyRoleTunnelEncapBypass` / outbound ESP encap bypass in `internal/component/ike/dataplane` and VPP patch `0110`), so `./le doc pages list spec ipsec-vpp-umbrella-integration` surfaced two owed public pages (`docs/guide/ipsec.md` and `website/labs/vpp-dataplane/index.html`) and two wiki followers (`mock-servers.md`, `testing.md`).

| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/ikev2-engine.md` | Renewed `Doc review` for 2026-12-27 after updating `docs/guide/ipsec.md` | Closure (Commit A) |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/ipsec.md`, `docs/architecture/testing/interop.md`, `docs/functional-tests.md` | `docs/guide/ipsec.md` omitted `tunnel-encap-bypass` and VPP WAN `spd` naming under `show vpn ipsec dataplane policy` (fixed in Commit A); `docs/architecture/testing/interop.md` and `docs/functional-tests.md` updated in `dd3044b01f` | `dd3044b01f` + Closure (Commit A) |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/labs/vpp-dataplane/index.html` (`./le doc pages list spec ipsec-vpp-umbrella-integration`, source link to `vppevidence.go -- VPP.Run`) | Read in full against all changes: describes the default `./le test deployment vpp` FIB/traffic/firewall lab and enumerates neither individual scenarios nor opt-in IPsec scenarios; recorded under `checked:` in `website/changes/fragments/ipsec-vpp-umbrella-integration.md` | Checked at closure |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: grep -rln "ipsec-vpp-tunnel\|tunnel-encap-bypass" docs/comparison.md website/compare/` | None (VPP IPsec stays post-release) | N-A |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `mock-servers.md`, `testing.md` (`./le doc pages list spec ipsec-vpp-umbrella-integration`, both follow `docs/functional-tests.md`) | Left behind until the next wiki sync | wiki sync |

## Design presentation

### What changes

This spec adds the opt-in real-VPP v26.06 deployment evidence scenario, **`ipsec-vpp-tunnel`** (`./le test deployment vpp scenario ipsec-vpp-tunnel`), registered in `VPP.optInScenarioRuns()` inside the existing single VPP Docker container (`CAP_NET_ADMIN` + `CAP_SYS_ADMIN`, never `--privileged`). Keeping it opt-in with scenario-scoped `evidenceKernelCapabilities(steps)` preserves the 16 default `VPP.scenarioRuns()` as pure-VPP userspace proofs (`KernelCapabilitiesNone()`, zero host kernel probe on stock Linux) while ensuring `./le test deployment vpp scenario ipsec-vpp-tunnel` probes `interoplab.KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*")` at pre-flight before starting VPP.

It closes umbrella criterion **AC-12** by running two unmodified `ze` daemons side by side — Ze #1 with `vpn ipsec backend vpp` and `vpn ipsec interface tap52` in the root namespace, and Ze #2 with `vpn ipsec backend kernel` in Linux namespace `ipsec-peer` — negotiating a real IKEv2 tunnel across VPP's pre-PROTECT IKE bypass, forwarding 5 real ICMP pings across VPP `esp4-encrypt` and `esp4-decrypt` against Linux kernel XFRM, verifying zero Linux XFRM state in Ze #1's namespace, asserting live operator readback via `show vpn ipsec` and `show vpn ipsec dataplane sa/policy/drift`, and proving zero residual VPP SAs or SPD bindings after Ze #1 stops.

High-level integration diagram (single VPP v26.06 container):

- Namespace `ipsec-lan` (`ipsec-lan0`, `10.151.1.2/24`, default route via `10.151.1.1`) connects to VPP `tap51` (`10.151.1.1/24`).
- VPP forwards `10.151.2.0/24` via `192.0.2.2` out `tap52` (`192.0.2.1/24`), which carries Ze #1's bound VPP SPD (`ipsec4-output-feature` / `ipsec4-input-feature`).
- VPP `tap52` pairs via LCP with `ipsec-rtr0` (`192.0.2.1/24`) in the container root namespace, where Ze #1 (`vpn ipsec backend vpp`, `interface tap52`, GoVPP `/run/vpp/api.sock` + `/run/vpp/stats.sock`, ephemeral SSH CLI) binds UDP 500/4500 for real IKEv2.
- VPP `tap52`'s host end `ipsec-wan0` (`192.0.2.2/24`) lives in namespace `ipsec-peer` alongside dummy `ipsec-dst0` (`10.151.2.2/24`), where Ze #2 (`vpn ipsec backend kernel`, responder) terminates IKEv2 and installs Linux XFRM SAs/policies.

Concrete operator configurations exercised (zero `ze.test.ike.*` overrides):

| Daemon | Plane & Interface | IPsec Policy & Auth | Site-to-Site Peer & Traffic Selector |
|--------|-------------------|---------------------|--------------------------------------|
| Ze #1 (root netns, VPP gateway) | `vpp { enabled true; external true; api-socket /run/vpp/api.sock; stats { socket-path /run/vpp/stats.sock; } lcp { enabled false; } }`, `interface { backend vpp; }` | `vpn ipsec backend vpp`, `interface tap52`, `unmatched bypass`, `application-override allow`, `ike-group IKE-VPP` (`aes256gcm`/`sha256`/`dh-group 14`), `esp-group ESP-VPP` (`aes256gcm`) | `peer branch-1`: `connection-type initiate`, `local-address 192.0.2.1`, `remote-address 192.0.2.2`, `icmp-error-check false`, PSK, `traffic-selector 1` `local 10.151.1.0/24` / `remote 10.151.2.0/24` |
| Ze #2 (`ipsec-peer` netns, kernel XFRM peer) | `interface { backend kernel; }` | `vpn ipsec backend kernel`, `unmatched bypass`, `application-override allow`, `ike-group IKE-PEER` (`aes256gcm`/`sha256`/`dh-group 14`), `esp-group ESP-PEER` (`aes256gcm`) | `peer vpp-gw`: `connection-type respond`, `local-address 192.0.2.2`, `remote-address 192.0.2.1`, `icmp-error-check false`, PSK, `traffic-selector 1` `local 10.151.2.0/24` / `remote 10.151.1.0/24` |

### Before and after

1. **Running `./le test deployment vpp scenario ipsec-vpp-tunnel`:**
   - **Before:** Command exits 2 with `unknown VPP deployment scenario "ipsec-vpp-tunnel"`, listing only the 16 default scenarios plus `firewall-links-wait-pppoe`. Only `ipsec` exists, which drives `newVPPBackend()` from Go test binaries without starting a `ze` daemon or negotiating IKEv2.
   - **After:** Pre-flight checks `interoplab.KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*")` (failing fast if the host kernel lacks Linux IPsec support), starts the single VPP v26.06 container with scoped `CAP_SYS_ADMIN` (never `--privileged`), boots Ze #1 (`backend vpp`) and Ze #2 (`backend kernel`), establishes real IKEv2 over `tap52`, passes 5/5 encrypted ICMP echoes across VPP `esp4-encrypt`/`esp4-decrypt` and peer kernel XFRM, verifies empty default-netns Linux XFRM, verifies live `show vpn ipsec` and `show vpn ipsec dataplane sa/policy/drift`, confirms clean VPP teardown on Ze #1 stop, and reports `PASS`.
2. **Running `./le test deployment vpp` (default run):**
   - **Before:** Executes the 16 default pure-VPP scenarios with `KernelCapabilitiesNone()` (skipping host kernel checks on stock Linux).
   - **After:** Unchanged — still executes the 16 default pure-VPP scenarios with `KernelCapabilitiesNone()`, while `ipsec-vpp-tunnel` is opt-in via `scenario ipsec-vpp-tunnel` with its own scoped kernel capability gate.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Put `ipsec-vpp-tunnel` in default `VPP.scenarioRuns()` while keeping `VPP.Run` unconditionally on `KernelCapabilitiesNone()` | Breaks both halves of `ruling-interop-scoped-kernel-capabilities.md`: default `./le test deployment vpp` would stop being pure-VPP on stock Linux kernels, and `scenario ipsec-vpp-tunnel` would not fail fast at pre-flight on a kernel lacking Linux IPsec capabilities. |
| Extend `runIPsec` (`vppevidencerun.go`) with synthetic `newVPPBackend()` calls instead of running two real `ze` daemons | Does not prove umbrella AC-12 through the real `ze` daemon's `vpn ipsec backend vpp` selector, `ConfigNeeds`, `iface.ResolveVPPIndex`, real IKEv2 engine, or `show vpn ipsec dataplane` CLI handlers. |
| Launch a second Docker container running strongSwan beside the VPP container | Adds a second container, Docker bridge plumbing, and strongSwan image dependency when a second real `ze` daemon in `ipsec-peer` netns inside the existing VPP container already proves real cross-implementation dataplane interop (FD.io VPP ESP <-> Linux kernel XFRM) with zero extra images or containers. |
| Use `--privileged` on the VPP evidence container | Violates Ze's least-privilege container contract (`TestVPPEvidenceContainerSpecScopesSysAdmin`); `CAP_NET_ADMIN` + scoped `CAP_SYS_ADMIN` (`withNetns=true`) is already proven sufficient by `firewall-nat44`, `firewall-links-wait`, and `firewall-limit-rate`. |

### Documents departed from

none

### Choices for Thomas

none

## Implementation Steps

1. **Phase 1: Wiring (MANDATORY FIRST)** -- declare `VPPScenarioIPsecVPPTunnel = "ipsec-vpp-tunnel"` in `internal/le/test/deployment/vppevidencescenarios.go`, add a failing stub `runIPsecVPPTunnel` in a new scenario file under `internal/le/test/deployment/` (`vppevidenceipsec_tunnel.go`), register it in `VPP.optInScenarioRuns()` and `needsNetns()` in `internal/le/test/deployment/vppevidence.go`, add `evidenceKernelCapabilities(steps)` in `vppevidence.go` (returning `KernelCapabilitiesNone()` for pure-VPP runs and `KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*")` when `VPPScenarioIPsecVPPTunnel` is selected) and pass it to `buildCheckedDaemon`, and add failing wiring/capability/config/parser tests in `vppevidence_test.go` and the new scenario test file (`vppevidenceipsec_tunnel_test.go`).
   - Tests: `TestVPPScenarioTableNamesEveryProducerScenario`, `TestVPPSelectedScenariosFilterAndOrder`, `TestVPPIPsecTunnelScenarioWiringAndCapabilities`, `TestVPPUserspaceProofsSkipKernelCapabilitiesProbe`, `TestVPPEvidenceContainerSpecScopesSysAdmin`.
   - Verify: the opt-in scenario entry point is registered and reachable, default `scenarioRuns()` stays 16 pure-VPP scenarios with `KernelCapabilitiesNone()`, selecting `ipsec-vpp-tunnel` engages `KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*")` and `needsNetns` (`CAP_SYS_ADMIN`, never `--privileged`), and config/parser tests fail red against the stub.
2. **Phase 2: Configs, Parsers, and Live Scenario Producer** -- implement `vppIPsecTunnelGWConfig`, `vppIPsecTunnelPeerConfig`, `startNetnsEvidenceDaemon`, topology setup/teardown (`tap51`/`tap52`/`ipsec-rtr0`/`ipsec-lan`/`ipsec-peer`), JSON/CLI parsers (`show vpn ipsec | json`, `show vpn ipsec dataplane sa/policy/drift | json`, `ip xfrm state/policy`, `ip -s xfrm state`, `ping`, and teardown `vppIPsecCleanFault`, directly reusing `findVPPSAIndexBySPI` and `parseVPPSACounters` from `vppevidencecleartext.go` for VPP SA lookup and counter readback), and the four live checks (`AC-12a`..`AC-12d`) in the new scenario file under `internal/le/test/deployment/`.
   - Tests: `TestVPPIPsecTunnelConfigs`, `TestParseIPsecTunnelShowJSON`, `TestParseIPsecTunnelDataplaneJSON`, `TestParseIPsecTunnelVPPAndXFRMOutputs`, `TestParsePingReceivedCount`.
   - Verify: unit tests go green, `./le go style check` and `./le go lint run scope "./internal/le/test/deployment"` pass clean.
3. **Phase 3: Docs and Live Real-VPP Proof** -- update `docs/architecture/testing/interop.md` and `docs/functional-tests.md` with the opt-in `ipsec-vpp-tunnel` scenario and source anchors; run `./le test deployment vpp scenario ipsec-vpp-tunnel` live against patched VPP v26.06 on Ze's runtime kernel (on `claude` or `./le test qemu docker-lab`) and capture real-run pass output for AC-12a..AC-12d.
   - Tests: `./le test unit pkg path ./internal/le/test/deployment/`, `./le doc check all`, and live `./le test deployment vpp scenario ipsec-vpp-tunnel`.
   - Verify: every AC-12 sub-criterion passes on real VPP v26.06 with concrete counter and CLI JSON evidence.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-12a..AC-12e has an implementation at file:line and a passing check |
| Feature completeness | Every user story 1..4 executes through unmodified `ze` binaries with zero `ze.test.ike.*` overrides |
| Scoped kernel capabilities | `evidenceKernelCapabilities(steps)` returns `KernelCapabilitiesNone()` for all 16 default scenarios and `KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*")` when `ipsec-vpp-tunnel` is selected; `TestVPPUserspaceProofsSkipKernelCapabilitiesProbe` passes untouched |
| Correctness | Both VPP SA counters (resolved via reused `findVPPSAIndexBySPI` + `parseVPPSACounters`) AND both `ipsec-peer` kernel XFRM state counters are matched by negotiated SPI and asserted `>= 5`; default-netns `ip xfrm state` and `ip xfrm policy` are asserted empty; `show vpn ipsec dataplane sa` asserts `bytes-hard: null`, `packets-hard: null`, `if-id: 0`, `packets >= 5`, `bytes > 0`; `show vpn ipsec dataplane policy` asserts `spd: "tap52"`, `if-index`, PROTECT and IKE BYPASS rows |
| Naming | Constant `VPPScenarioIPsecVPPTunnel = "ipsec-vpp-tunnel"`, TAP IDs `tap51`/`tap52`, netns `ipsec-lan`/`ipsec-peer`, host ifs `ipsec-lan0`/`ipsec-wan0`/`ipsec-rtr0`/`ipsec-dst0` (zero collision with `nat44` `tap41`/`tap42`) |
| Data flow | Zero imports of `internal/component/ike/...` in `internal/le/test/deployment/`; all checks read live `ze cli`, `vppctl`, and `ip xfrm` outputs |
| Operator errors and doctor codes | Scenario refusal for unknown names keeps `opererr` format in `selectedScenarioRuns`; no product doctor code changes |
| Rule: `ai/rules/testing.md` & `ai/rules/interop-and-goal-validation.md` | No test weakened (`TestVPPUserspaceProofsSkipKernelCapabilitiesProbe`, `TestVPPEvidenceContainerSpecScopesSysAdmin` stay intact); live AC-12b counters discriminate real ESP from cleartext forwarding |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| New `ipsec-vpp-tunnel` scenario file under `internal/le/test/deployment/` implementing `runIPsecVPPTunnel` (AC-12a..AC-12d), reusing `findVPPSAIndexBySPI` and `parseVPPSACounters` | `./le test unit pkg path ./internal/le/test/deployment/` + live `./le test deployment vpp scenario ipsec-vpp-tunnel` |
| New `ipsec-vpp-tunnel` unit test file under `internal/le/test/deployment/` covering opt-in registration, `evidenceKernelCapabilities`, container capabilities, configs, and parsers (AC-12e) | `./le test unit pkg path ./internal/le/test/deployment/ run "TestVPP"` |
| `internal/le/test/deployment/vppevidence.go`, `vppevidencescenarios.go`, `vppevidence_test.go` wired with opt-in `VPPScenarioIPsecVPPTunnel`, `needsNetns`, and `evidenceKernelCapabilities` | `./le test unit pkg path ./internal/le/test/deployment/` + `./le go lint run scope "./internal/le/test/deployment"` |
| `docs/architecture/testing/interop.md` and `docs/functional-tests.md` updated with `ipsec-vpp-tunnel` | `./le doc check all` |

### Security Review Checklist

| Check | What to look for |
|-------|------------------|
| Container privilege boundary | Container grants only `CAP_NET_ADMIN` + `CAP_SYS_ADMIN` when `withNetns=true`, NEVER `--privileged`, and never adds `CAP_SYS_ADMIN` to non-netns scenarios (`TestVPPEvidenceContainerSpecScopesSysAdmin`) |
| Secret scanning & test credentials | Pre-shared secret and SSH login credential in the new scenario file are clearly marked synthetic test fixtures (or reuse `vppShowCredential` / `//nolint:gosec` matching `vppevidencempls.go`), never real secrets |
| Process/signal isolation | `pkill` patterns for Ze #1 and Ze #2 are anchored with `regexp.QuoteMeta` so stopping one daemon cannot kill another process in the container |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional / live VPP scenario fails | Check the AC and live daemon logs: if a product defect in `internal/component/ike/` or `vpp` surfaces, stop and route fix per `ai/rules/completion.md`; if wrong AC → DESIGN |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Implementation Ownership

| Scope | Current owner |
|-------|---------------|
| Native IKE/XFRM umbrella acceptance AC-1..11 and historical child/evidence reconciliation. | `plan/post-release/features/spec-ipsec-0-umbrella.md` |
| Umbrella AC-12 integration only; underlying code remains with spec-ipsec-dataplane-selector, spec-ipsec-vpp-policy-interface and spec-ipsec-vpp-dataplane-readback. | `spec-ipsec-vpp-umbrella-integration` (closing here) |

## Provenance and retained evidence

Split from `plan/post-release/features/spec-ipsec-0-umbrella.md` during the approved release-organization migration. The complete original planning record, requirements, decisions, risks, implementation narrative and evidence are retained under Historical planning record in `plan/post-release/features/spec-ipsec-0-umbrella.md`. This child claims no new test result or completion until live verification lands.

## Design Insights

- Placing `ipsec-vpp-tunnel` in `VPP.optInScenarioRuns()` alongside `evidenceKernelCapabilities(steps)` honors both halves of `ruling-interop-scoped-kernel-capabilities.md`: the 16 default scenarios stay pure-VPP (`KernelCapabilitiesNone()`, zero host kernel probe on stock Linux), while `scenario ipsec-vpp-tunnel` fails fast at pre-flight via `KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*")` if the host kernel lacks Linux IPsec capabilities.
- `vppevidencecleartext.go` already exports package-internal `findVPPSAIndexBySPI` and `parseVPPSACounters`; reusing both eliminates any duplicate `show ipsec sa` parser.
- `show vpn ipsec dataplane` has three concrete subcommands (`sa`, `policy`, `drift`) rather than a bare `show vpn ipsec dataplane` command; `show vpn ipsec dataplane sa | json` proves VPP readback via `if-id: 0`, `bytes-hard: null`, `packets-hard: null`, and live `/net/ipsec/sa` `packets`/`bytes`, while `show vpn ipsec dataplane policy | json` proves `spd: "tap52"`, `if-index == tap52_sw_if_index`, `role: "child-sa"`, and `role: "ike-bypass"`.
- Both Ze #1 (`backend vpp`) and Ze #2 (`backend kernel` inside container without `CAP_BPF`) must set `unmatched bypass`, `application-override allow`, and per-peer `icmp-error-check false`, and spell peer selectors with `traffic-selector <n> { local { prefix ...; } remote { prefix ...; } }`.
- Because `telemetry-stat-groups` stops VPP in its `defer`, `runIPsecVPPTunnel` starts with `restartVPPWithConfig(container, work, vppIfaceStartupConfig)` so it works cleanly both standalone and when combined with other scenarios.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Register `ipsec-vpp-tunnel` in `VPP.optInScenarioRuns()` and pass scenario-scoped `evidenceKernelCapabilities(steps)` to `buildCheckedDaemon` | (a) Add `ipsec-vpp-tunnel` to default `scenarioRuns()` with `KernelCapabilitiesNone()`; (b) Add `ipsec-vpp-tunnel` to default `scenarioRuns()` with unconditional `KernelCapabilitiesRequired("ipsec", ...)` | Satisfies both halves of `ruling-interop-scoped-kernel-capabilities.md`: default `./le test deployment vpp` stays 16 pure-VPP scenarios runnable on stock Linux (`TestVPPUserspaceProofsSkipKernelCapabilitiesProbe` intact), while `./le test deployment vpp scenario ipsec-vpp-tunnel` fails fast at pre-flight if the Docker host kernel lacks required IPsec capabilities. |
| Run two real `ze` daemons (`backend vpp` vs `backend kernel`) inside the single existing VPP v26.06 container (`withNetns=true`) | (a) Synthetic GoVPP probe in `runIPsec`; (b) Separate strongSwan Docker container | Exercises the real `ze` daemon end to end (YANG config, `vpn ipsec backend vpp`, `iface.ResolveVPPIndex`, real IKEv2, GoVPP SAD/SPD, VPP `esp4-encrypt`/`esp4-decrypt` <-> Linux XFRM, live `ze cli` readback, clean shutdown) with zero new images, zero extra containers, and zero `--privileged` grants. |
| Reuse `findVPPSAIndexBySPI` and `parseVPPSACounters` from `vppevidencecleartext.go` directly and assert all four dataplane counters (`>= 5` packets, `> 0` bytes) across VPP and `ipsec-peer` XFRM plus empty default-netns XFRM | (a) Writing a new SPI-to-index parser; (b) Asserting only `ping` success or VPP SA presence | Avoids duplicate parser code, eliminates cleartext-bypass vacuity, and proves traffic was genuinely encrypted outbound and decrypted inbound by VPP against a real kernel XFRM peer. |

## Known Limitations

- Live execution of `ipsec-vpp-tunnel` requires Linux IPsec kernel capabilities (enforced pre-flight by `evidenceKernelCapabilities`) and Ze's runtime kernel `XFRMA_ZE_CAPS` receipt (`7.3.0-ze`+) on the Docker host because Ze #2 runs `vpn ipsec backend kernel`; the 16 default pure-VPP scenarios remain runnable on stock Linux kernels.
- VPP IPsec itself remains post-release (first release ships the Linux kernel dataplane per `ai/META-DECISIONS.md`).

## RFC Documentation (Scope: protocol)

No product protocol code is modified by this spec; the table below maps the existing RFC requirements exercised end to end by `ipsec-vpp-tunnel` on real VPP v26.06 and Linux kernel XFRM.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 7296 Sections 1.2, 2.8, 2.9 | Four-message `IKE_SA_INIT` + `IKE_AUTH` over UDP 500 establishes IKE SA and paired tunnel-mode Child SA with non-zero peer-chosen SPIs and narrowed traffic selectors | Explicit `vpn ipsec backend vpp` + `interface tap52` + `unmatched bypass` + `application-override allow` + `icmp-error-check false` | Existing `internal/component/ike/engine` unit and `interop-ipsec` tests | `./le test deployment vpp scenario ipsec-vpp-tunnel` (AC-12a) |
| RFC 4301 Sections 4.4.1, 5.2 | SPD orders explicit IKE UDP 500/4500 BYPASS entries ahead of Child SA PROTECT entries; unmatched disposition and per-SA options enforced per backend contract | VPP WAN-bound SPD (`vpn ipsec interface tap52`) with `unmatched bypass` and `icmp-error-check false` | Existing `internal/component/ike/dataplane` and `test/ipsec/*.ci` tests | `./le test deployment vpp scenario ipsec-vpp-tunnel` (AC-12a, AC-12c) |
| RFC 4303 Sections 2, 2.1, 3.1.2 | Tunnel-mode ESP (protocol 50) with non-zero SPIs encapsulates and authenticates inner IPv4 packets and increments per-SA packet and byte counters | FD.io VPP `esp4-encrypt` / `esp4-decrypt` interoperating with Linux kernel XFRM over AES-GCM-256 | Existing Linux XFRM ESP tests (`test/interop-ipsec/`, `./le test deployment vpn-kernel`) | `./le test deployment vpp scenario ipsec-vpp-tunnel` (AC-12b, AC-12c) |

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
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test (N-A when Scope is tooling or docs, which delete that section)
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
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

## Implementation Summary

### What Was Implemented
- Added opt-in real-VPP v26.06 deployment evidence scenario `VPPScenarioIPsecVPPTunnel = "ipsec-vpp-tunnel"` (`internal/le/test/deployment/vppevidencescenarios.go`, `vppevidence.go`, `vppevidenceipsec_tunnel.go`, `vppevidenceipsec_tunnel_test.go`), wired into `VPP.optInScenarioRuns()`, `needsNetns(steps)`, and scenario-scoped `evidenceKernelCapabilities(steps)` (keeping the 16 default pure-VPP scenarios on `KernelCapabilitiesNone()` while gating `ipsec-vpp-tunnel` on `KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*")`).
- Implemented the full AC-12a..AC-12d live proof inside one VPP v26.06 container (`tap51`/`tap52`/`ipsec-rtr0`/`ipsec-lan`/`ipsec-peer`) with two unmodified `ze` daemons (`backend vpp` initiator vs `backend kernel` responder, zero `ze.test.ike.*` overrides), verifying IKEv2 establishment, zero default-netns XFRM states/SPD policies, 5/5 encrypted ICMP echoes across VPP `esp4-encrypt`/`esp4-decrypt` and peer kernel XFRM, live `show vpn ipsec` and `show vpn ipsec dataplane sa/policy/drift` JSON readback, and clean VPP SA/SPD teardown on Ze #1 stop.
- Extended `vppevidencecleartext.go` (`vppLineMatchesSPI`, `appendHexUint32Padded`, `readVPPOutboundSACounters`, `parseVPPOutboundSACounters`, `parseVPPSeqLine`) and `vppevidencerun.go` (`outboundSPDFault`) to parse VPP v26.06's zero-padded `0x%08x` SPIs, `outbound seq` detail lines, and the new outbound tunnel ESP encap bypass entry.
- Fixed VPP outbound tunnel ESP/AH encap drops in `internal/component/ike/dataplane` (`policy_role.go`, `vpp.go`, `vpp_policy.go`, `vpp_readback.go`): added `PolicyRoleTunnelEncapBypass` (`"tunnel-encap-bypass"`) and outbound-only, endpoint-pinned `(local/32 -> remote/32, proto=ESP/AH)` bypass lifecycle with rekey sharing, rollback, readback, and `Close` teardown (never installed inbound so AC-10 stays intact).
- Added upstream VPP v26.06 fix patch `third_party/vpp-patches-v26.06/0110-tunnel-fix-encap-copy-df-ip4-checksum.patch` (`README.md` updated) correcting `tunnel_encap_fixup_4o4_w_chksum` passing `outer->tos` instead of `outer->flags_and_fragment_offset` to `ip_csum_update` under `ENCAP_COPY_DF`.

### Bugs Found/Fixed
- **VPP outbound tunnel ESP/AH packets dropped by `ipsec4/6-output-feature` (`e841bde7c9`):** After `esp4-encrypt`/`esp6-encrypt` encapsulates outbound tunnel traffic and forwards via `ort->dpo` onto `tap52`, outer ESP packets re-enter `ipsec4-output-feature` with no skip flag and drop with `IPSec policy (no match)`. Fixed by installing an outbound-only, endpoint-pinned `PolicyRoleTunnelEncapBypass` (`"tunnel-encap-bypass"`) entry beside outbound tunnel PROTECT entries (`vpp_policy.go`, `vpp.go`, `vpp_readback.go`, `policy_role.go`). Covered by `TestVPPOutboundTunnelEncapBypass`, `TestVPPListPoliciesMapsAllSPDsAndForeignRanges`, `TestVPPOperatorPolicyUpsertReplacesOldEntry`, `TestOutboundSPDFault`, and live `scenario ipsec` + `scenario ipsec-vpp-tunnel`.
- **Upstream VPP v26.06 `tunnel_encap_fixup_4o4_w_chksum` DF-copy IPv4 checksum bug (`82e662d8e2`):** Under `ENCAP_COPY_DF` (`df-bit copy`), VPP passed `outer->tos` instead of `outer->flags_and_fragment_offset` to `ip_csum_update`, leaving outer IPv4 checksums invalid on DF=1 inner packets (`Ip: InHdrErrors = 5` on peer Linux stack). Fixed in `third_party/vpp-patches-v26.06/0110-tunnel-fix-encap-copy-df-ip4-checksum.patch`. Covered by clean-built `ze-vpp-deployment` (`sha256:7e4c8fb023cb496d13b6362a505f1ed3991655279f535e73fba467e6efb4f056`) passing live `scenario ipsec` (26/26) and `scenario ipsec-vpp-tunnel` (5/5).
- **Harness CLI/VPP output shape mismatches (`6baaff9f41`, `ff00fbfb97`, `28dc73f042`):** Fixed `| json` single-key array unwrapping in `vppevidenceipsec_tunnel.go`, zero-padded `0x%08x` VPP hex SPIs and `outbound seq` parsing in `vppevidencecleartext.go`, and permitting wildcard per-socket `socket in`/`socket out` entries from `BypassIKESocket` in `defaultNetnsXFRMFault`. Covered by `TestParseIPsecTunnelShowJSON`, `TestParseIPsecTunnelDataplaneJSON`, `TestParseIPsecTunnelVPPAndXFRMOutputs`, `TestFindVPPSAIndexBySPI`, and `TestParseVPPOutboundSACounters`.
- **Stale `role` list in `docs/guide/ipsec.md` (Commit A):** Closure review caught that `docs/guide/ipsec.md` listed `show vpn ipsec dataplane policy` roles without `tunnel-encap-bypass` and VPP WAN interface `spd` naming after `e841bde7c9`. Updated `docs/guide/ipsec.md` and renewed `Doc review` in `features/ikev2-engine.md`.

### Documentation Updates
- `docs/architecture/testing/interop.md` (`dd3044b01f`): added `### End-to-end VPP IPsec tunnel proof (ipsec-vpp-tunnel)` with source anchors to `vppevidenceipsec_tunnel.go`, `vppevidence.go`, `vppevidencescenarios.go`, `vppevidencecleartext.go`.
- `docs/functional-tests.md` (`dd3044b01f`): added `ipsec-vpp-tunnel` to `./le test deployment vpp` netns-backed scenarios with source and test anchors.
- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (`dd3044b01f`): added verified Facts for VPP outbound tunnel ESP/AH re-entry (`e841bde7c9`) and upstream VPP v26.06 `tunnel_encap_fixup_4o4_w_chksum` DF checksum bug (`82e662d8e2`).
- `docs/architecture/ike/ipsec-dataplane-inspection.md` (`dd3044b01f`): added `tunnel-encap-bypass` to `role` table.
- `third_party/vpp-patches-v26.06/README.md` (`82e662d8e2`): documented patch `0110` in the patch table and `## What 0110 changes`.
- `docs/guide/ipsec.md` and `features/ikev2-engine.md` (Commit A): added `tunnel-encap-bypass` and VPP WAN interface `spd` naming under `show vpn ipsec dataplane policy` with source anchors to `policy_role.go` and `vpp_readback.go`; renewed `Doc review` in `features/ikev2-engine.md`.
- `website/changes/fragments/ipsec-vpp-umbrella-integration.md` (Commit A): recorded operator-facing summary, `pages: docs/guide/ipsec.md, docs/architecture/testing/interop.md`, `checked: website/labs/vpp-dataplane/index.html`, and upstream VPP v26.06 fix details.
- `./le doc check all` and `./le doc check links`: zero broken links, zero stale source anchors, and zero drift findings in any file touched by this spec (sandboxed sibling checkouts `../wiki` and `../gh-pages` and unrelated foreign dirty files are outside this spec).
- Public pages: `docs/guide/ipsec.md` (Commit A), `docs/architecture/testing/interop.md` (`dd3044b01f`), `features/ikev2-engine.md` (Commit A), `website/labs/vpp-dataplane/index.html` (read in full, recorded under `checked:`).
- Wiki pages left behind until the next wiki sync: `mock-servers.md`, `testing.md` (both follow `docs/functional-tests.md`, reported by main-thread `./le doc pages list spec ipsec-vpp-umbrella-integration`).

### Deviations from Plan
- Live execution of `ipsec-vpp-tunnel` uncovered two genuine product/dataplane bugs that blocked AC-12b (`e841bde7c9` outbound tunnel ESP/AH encap bypass in `internal/component/ike/dataplane`, and `82e662d8e2` upstream VPP v26.06 DF-copy checksum patch `0110` in `third_party/vpp-patches-v26.06/`). Per `ai/rules/completion.md`, both blockers were fixed in place with unit and live VPP proofs rather than parked, and `## Subsystems changed` was updated to include `internal/component/ike/dataplane` and `third_party`.
- `defaultNetnsXFRMFault` was refined (`28dc73f042`) to permit wildcard per-socket `socket in`/`socket out` bypasses attached to Ze #1's own IKE UDP sockets by `BypassIKESocket` while continuing to fail closed on any XFRM state or any SPD policy (`dir in/out/fwd`, `tmpl`, non-wildcard selector).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `e841bde7c9` updated `docs/architecture/ike/ipsec-dataplane-inspection.md` for `tunnel-encap-bypass` but left `docs/guide/ipsec.md`'s `show vpn ipsec dataplane policy` `role` list without `tunnel-encap-bypass` and VPP WAN `spd` naming. | `docs/guide/ipsec.md` is an owed public page of `features/ikev2-engine.md` (`internal/component/ike/dataplane`) and enumerates `role` values directly. | Closure `/ze-close` step 4 public-pages read against code. | Updated `docs/guide/ipsec.md` and renewed `Doc review` in `features/ikev2-engine.md` in Commit A. |
| approach | Initial `vppevidenceipsec_tunnel.go` assumed `show vpn ipsec \| json` kept wrapper objects (`{"sas": [...]}`), VPP hex SPIs were unpadded, and `ip xfrm policy` in Ze #1's default netns had zero lines. | `command.ApplyPipes` unwraps single-key array envelopes, VPP v26.06 prints `0x%08x` SPIs and `outbound seq`, and `BypassIKESocket` attaches wildcard per-socket bypasses on Ze #1's UDP 500/4500 sockets. | First live runs of `./le test deployment vpp scenario ipsec-vpp-tunnel` on `Rex Claude`. | Fixed in `6baaff9f41`, `ff00fbfb97`, and `28dc73f042` with positive and negative unit tests. |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Opt-in `ipsec-vpp-tunnel` scenario in `VPP.optInScenarioRuns()` keeping 16 default scenarios pure-VPP | Done | `internal/le/test/deployment/vppevidence.go` (`optInScenarioRuns`), `vppevidencescenarios.go` (`VPPScenarioIPsecVPPTunnel`) | Verified by `TestVPPIPsecTunnelScenarioWiringAndCapabilities` |
| Scenario-scoped `evidenceKernelCapabilities(steps)` (`KernelCapabilitiesNone` default; `ipsec`/`ipsec-esp-*`/`ipsec-transform-*` for `ipsec-vpp-tunnel`) | Done | `internal/le/test/deployment/vppevidence.go` (`evidenceKernelCapabilities`, `needsIPsecVPPTunnel`) | Verified by `TestVPPIPsecTunnelScenarioWiringAndCapabilities` and `TestVPPUserspaceProofsSkipKernelCapabilitiesProbe` |
| Single VPP v26.06 container with scoped `CAP_SYS_ADMIN` (never `--privileged`) running two unmodified `ze` daemons | Done | `internal/le/test/deployment/vppevidence.go` (`needsNetns`, `evidenceContainerSpec`), `vppevidenceipsec_tunnel.go` (`runIPsecVPPTunnel`) | Zero `ze.test.ike.*` overrides; `TestVPPIPsecTunnelConfigs` |
| Real IKEv2 negotiation, VPP-only SA/SPD install, 5/5 encrypted ICMP traffic, live CLI readback, clean teardown | Done | `internal/le/test/deployment/vppevidenceipsec_tunnel.go` (`verifyIPsecTunnelInstall`, `verifyIPsecTunnelZeroDefaultXFRM`, `verifyIPsecTunnelTraffic`, `verifyIPsecTunnelReadback`, `verifyIPsecTunnelTeardown`) | Live proof PASS on `Rex Claude` at `82e662d8e2` (5/5 checks) |
| Outbound tunnel ESP/AH encap bypass (`tunnel-encap-bypass`) and VPP v26.06 patch `0110` fixing DF-copy outer IPv4 checksum | Done | `internal/component/ike/dataplane/vpp_policy.go` (`ensureTunnelEncapBypass`, `releaseProtectEncapBypass`), `third_party/vpp-patches-v26.06/0110-tunnel-fix-encap-copy-df-ip4-checksum.patch` | Uncovered and proved by live AC-12b run (`82e662d8e2`) |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-12a | Done | `vppevidenceipsec_tunnel.go` (`verifyIPsecTunnelInstall`, `verifyIPsecTunnelZeroDefaultXFRM`) | Live PASS: `branch-1` established, VPP outbound SA `[1]` spi `1601323348`, inbound SA `[0]` spi `2235444438`, `tap52` SPD PROTECT + IKE BYPASS + encap bypass, zero Linux XFRM states/SPD policies in Ze #1 |
| AC-12b | Done | `vppevidenceipsec_tunnel.go` (`verifyIPsecTunnelTraffic`) | Live PASS: 5/5 encrypted ICMP echoes; VPP out 5pkts/520B, VPP in 5pkts/600B, `ipsec-peer` XFRM 5pkts/420B each way |
| AC-12c | Done | `vppevidenceipsec_tunnel.go` (`verifyIPsecTunnelReadback`) | Live PASS: `show vpn ipsec` `counters-known=true` (`in=5pkts/600B`, `out=5pkts/520B`), `dataplane sa` null hard limits, `dataplane policy` 7 entries on `tap52` (`if-index 2`), `drift` empty |
| AC-12d | Done | `vppevidenceipsec_tunnel.go` (`verifyIPsecTunnelTeardown`) | Live PASS: stopping Ze #1 removed every VPP SA and every SPD binding/entry on `tap52` |
| AC-12e | Done | `vppevidenceipsec_tunnel_test.go`, `vppevidencecleartext_proof_test.go`, `vpp_ike_bypass_test.go` | Unit tests cover opt-in wiring, scoped capabilities, configs, JSON/VPP/XFRM/ping parsers, and outbound encap bypass |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestVPPScenarioTableNamesEveryProducerScenario` | Done | `internal/le/test/deployment/vppevidence_test.go` | Preserves 16 default pure-VPP scenarios |
| `TestVPPSelectedScenariosFilterAndOrder` | Done | `internal/le/test/deployment/vppevidence_test.go` | Preserves default 16 and explicit selection |
| `TestVPPIPsecTunnelScenarioWiringAndCapabilities` | Done | `internal/le/test/deployment/vppevidenceipsec_tunnel_test.go` | Opt-in registration, `evidenceKernelCapabilities`, `needsNetns`, pre-flight refusal |
| `TestVPPIPsecTunnelConfigs` | Done | `internal/le/test/deployment/vppevidenceipsec_tunnel_test.go` | Ze #1 VPP and Ze #2 kernel configs with zero `ze.test.ike.*` overrides |
| `TestParseIPsecTunnelShowJSON` | Done | `internal/le/test/deployment/vppevidenceipsec_tunnel_test.go` | Establishment + counter JSON parsing and negative cases |
| `TestParseIPsecTunnelDataplaneJSON` | Done | `internal/le/test/deployment/vppevidenceipsec_tunnel_test.go` | `dataplane sa`, `policy` (incl. `tunnel-encap-bypass`), `drift` |
| `TestParseIPsecTunnelVPPAndXFRMOutputs` | Done | `internal/le/test/deployment/vppevidenceipsec_tunnel_test.go` | VPP SPD/cleanliness, default-netns XFRM (incl. `BypassIKESocket`), peer XFRM counters |
| `TestParsePingReceivedCount` | Done | `internal/le/test/deployment/vppevidenceipsec_tunnel_test.go` | Ping summary parser and negative cases |
| `TestOutboundSPDFault`, `TestFindVPPSAIndexBySPI`, `TestParseVPPOutboundSACounters`, `TestVPPOutboundTunnelEncapBypass` | Done | `vppevidenceipsec_tunnel_test.go`, `vppevidencecleartext_proof_test.go`, `vpp_ike_bypass_test.go` | Added for outbound ESP encap bypass and VPP v26.06 formatting fixes |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/le/test/deployment/vppevidence.go`, `vppevidencescenarios.go`, `vppevidencerun.go`, `vppevidencecleartext.go`, `vppevidencecleartext_proof_test.go`, `vppevidenceipsec_tunnel.go`, `vppevidenceipsec_tunnel_test.go` | Done | Opt-in `ipsec-vpp-tunnel` scenario, wiring, parsers, and unit tests |
| `internal/component/ike/dataplane/policy_role.go`, `vpp.go`, `vpp_policy.go`, `vpp_readback.go`, `vpp_ike_bypass_test.go`, `vpp_policy_test.go`, `vpp_readback_test.go`, `vpp_rekey_test.go`, `rfc7296_vpp_message_test.go` | Done | Outbound tunnel ESP/AH encap bypass (`tunnel-encap-bypass`) and unit tests |
| `third_party/vpp-patches-v26.06/0110-tunnel-fix-encap-copy-df-ip4-checksum.patch`, `third_party/vpp-patches-v26.06/README.md` | Done | Upstream VPP v26.06 DF-copy IPv4 checksum fix |
| `docs/architecture/testing/interop.md`, `docs/functional-tests.md`, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `docs/architecture/ike/ipsec-dataplane-inspection.md`, `docs/guide/ipsec.md`, `features/ikev2-engine.md`, `website/changes/fragments/ipsec-vpp-umbrella-integration.md`, `plan/post-release/features/spec-ipsec-0-umbrella.md` | Done | Architecture docs, operator guide, feature doc review, news fragment, and umbrella citation cleanup |

### Audit Summary
- **Total items:** 19 (5 task requirements, 5 ACs, 9 test groups)
- **Done:** 19
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (product bugs fixed in `internal/component/ike/dataplane` and `third_party/vpp-patches-v26.06`, and `defaultNetnsXFRMFault` socket-bypass refinement, recorded in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Opt-in `ipsec-vpp-tunnel` keeps 16 default scenarios pure-VPP (`KernelCapabilitiesNone`) while gating `ipsec-vpp-tunnel` on Linux IPsec capabilities and scoped `CAP_SYS_ADMIN` | Unit test | `TestVPPIPsecTunnelScenarioWiringAndCapabilities`, `TestVPPScenarioTableNamesEveryProducerScenario`, `TestVPPUserspaceProofsSkipKernelCapabilitiesProbe`, `TestVPPEvidenceContainerSpecScopesSysAdmin` (owed main-thread unit run) |
| AC-12a: Real `ze` (`backend vpp`) <-> real `ze` (`backend kernel`) IKEv2 negotiation installs VPP SAs/SPD with zero default-netns Linux XFRM | Live VPP v26.06 interop | `Rex Claude` at `82e662d8e2` (`ze-vpp-deployment` `sha256:7e4c8fb023cb496d13b6362a505f1ed3991655279f535e73fba467e6efb4f056`, `./le test deployment vpp scenario ipsec scenario ipsec-vpp-tunnel`, EXIT=0): `ikev2-vpp-sa-install` PASS (`branch-1`, VPP out SA `[1]` spi `1601323348`, in SA `[0]` spi `2235444438`, `tap52` SPD), `zero-kernel-xfrm` PASS (zero XFRM states/SPD policies in Ze #1) |
| AC-12b: Bidirectional encrypted ICMP traffic crosses VPP `esp4-encrypt`/`esp4-decrypt` and peer Linux XFRM | Live VPP v26.06 interop | `Rex Claude` at `82e662d8e2`: `vpp-esp-traffic` PASS (5/5 encrypted ICMP echoes, VPP out 5pkts/520B, VPP in 5pkts/600B, `ipsec-peer` XFRM 5pkts/420B each way, 0 failures); `scenario ipsec` 26/26 PASS (AC-7, AC-9, AC-10, dual-form ESP, `probe-readback` `sas=5 policies=22`) |
| AC-12c: Live operator CLI readback (`show vpn ipsec` and `show vpn ipsec dataplane sa/policy/drift`) reports VPP SAs, counters, SPD entries, and empty drift | Live VPP v26.06 interop | `Rex Claude` at `82e662d8e2`: `cli-dataplane-readback` PASS (`counters-known=true in=5pkts/600B out=5pkts/520B`, both VPP SAs with null hard limits, 7 policy entries on `tap52` `if-index 2`, empty `drift`) |
| AC-12d: Clean stop of Ze #1 removes every VPP SA and `tap52` SPD binding/entry | Live VPP v26.06 interop | `Rex Claude` at `82e662d8e2`: `teardown-clean` PASS (zero residual SAs and zero SPD bindings/entries on `tap52`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Native IKE/XFRM umbrella acceptance AC-1..11 and historical child/evidence reconciliation | Retained by the parent IPsec umbrella spec during the approved split; this child owns umbrella AC-12 only | `plan/post-release/features/spec-ipsec-0-umbrella.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/ipsec-vpp-umbrella-integration-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md` |
| `./le spec review check` | `OK (16 code files, clean, hashes match tmp/review/ipsec-vpp-umbrella-integration-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md)` |
| Rounds | 1 |
| Reviewer lenses used | logic+wiring, security+edge-cases, design-documents+style+spec-completeness |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | ISSUE | `docs/guide/ipsec.md` `show vpn ipsec dataplane policy` row omitted `tunnel-encap-bypass` role and VPP WAN interface `spd` naming after `e841bde7c9` | `docs/guide/ipsec.md` (`Reading the kernel dataplane`) | Updated `docs/guide/ipsec.md` with `tunnel-encap-bypass`, VPP `spd` naming, and source anchors; renewed `Doc review` in `features/ikev2-engine.md` |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/le/test/deployment/vppevidenceipsec_tunnel.go` | Yes | `-rw-r--r--@ 1 thomas staff 58122 27 Dec 12:10 internal/le/test/deployment/vppevidenceipsec_tunnel.go` |
| `internal/le/test/deployment/vppevidenceipsec_tunnel_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 29287 27 Dec 11:42 internal/le/test/deployment/vppevidenceipsec_tunnel_test.go` |
| `third_party/vpp-patches-v26.06/0110-tunnel-fix-encap-copy-df-ip4-checksum.patch` | Yes | `-rw-r--r--@ 1 thomas staff 1901 27 Dec 12:09 third_party/vpp-patches-v26.06/0110-tunnel-fix-encap-copy-df-ip4-checksum.patch` |
| `website/changes/fragments/ipsec-vpp-umbrella-integration.md` | Yes | `-rw-r--r--@ 1 thomas staff 1735 27 Dec 12:35 website/changes/fragments/ipsec-vpp-umbrella-integration.md` |
| `test/ipsec/dataplane-policy-spd-role.ci` | Yes | `-rw-r--r--@ 1 thomas staff 9117 18 Dec 13:52 test/ipsec/dataplane-policy-spd-role.ci` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-12a | Real IKEv2 establishes `branch-1`, VPP holds both SPIs and `tap52` SPD, Ze #1 holds zero default-netns XFRM states/SPD policies | `vppevidenceipsec_tunnel.go` (`verifyIPsecTunnelInstall`, `verifyIPsecTunnelZeroDefaultXFRM`); live `Rex Claude` (`82e662d8e2`) `ikev2-vpp-sa-install` PASS + `zero-kernel-xfrm` PASS |
| AC-12b | 5/5 encrypted ICMP echoes advance both VPP SAs and both `ipsec-peer` XFRM states | `vppevidenceipsec_tunnel.go` (`verifyIPsecTunnelTraffic`), `vpp_policy.go` (`ensureTunnelEncapBypass`), patch `0110`; live `Rex Claude` (`82e662d8e2`) `vpp-esp-traffic` PASS (VPP out 5pkts/520B, in 5pkts/600B, peer XFRM 5pkts/420B each way) |
| AC-12c | Live Ze #1 CLI reports `counters-known=true`, null VPP hard limits, 7 `tap52` SPD policies (`child-sa`, `ike-bypass`, `tunnel-encap-bypass`), and empty drift | `vppevidenceipsec_tunnel.go` (`verifyIPsecTunnelReadback`), `vpp_readback.go` (`normalizedEncapBypassLocked`, `policyInfoFromVPP`); live `Rex Claude` (`82e662d8e2`) `cli-dataplane-readback` PASS |
| AC-12d | Stopping Ze #1 removes every VPP SA and every `tap52` SPD binding/entry | `vppevidenceipsec_tunnel.go` (`verifyIPsecTunnelTeardown`), `vpp.go` (`removeInstalled`); live `Rex Claude` (`82e662d8e2`) `teardown-clean` PASS |
| AC-12e | Opt-in wiring, scoped kernel capabilities, container capabilities, configs, and fail-closed parsers covered by unit tests | `./le go style check` OK on all 16 changed Go files; `./le test weakened check base 01641426b2` 0 findings in spec files; scoped unit tests owed in main thread |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `./le test deployment vpp scenario ipsec-vpp-tunnel` (`VPP.optInScenarioRuns`, `needsNetns`, `evidenceKernelCapabilities`) | Real VPP deployment harness (`internal/le/test/deployment/vppevidenceipsec_tunnel.go`) | Yes — live `Rex Claude` run at `82e662d8e2` (EXIT=0, 5/5 checks PASS) + `TestVPPIPsecTunnelScenarioWiringAndCapabilities` |
| `show vpn ipsec dataplane policy` (`PolicyRoleTunnelEncapBypass`, `policyInfoFromVPP`) | `test/ipsec/dataplane-policy-spd-role.ci` (Linux XFRM daemon path) + live `ipsec-vpp-tunnel` (`cli-dataplane-readback`, VPP daemon path) | Yes — `test/ipsec/dataplane-policy-spd-role.ci` verified on disk (9117B); live `cli-dataplane-readback` PASS on `Rex Claude` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestVPPIPsecTunnelScenarioWiringAndCapabilities` verifies pre-flight refusal on missing IPsec caps and `KernelCapabilitiesNone` for 16 default scenarios; live run passed on Ze's `XFRMA_ZE_CAPS` kernel (`82e662d8e2`) |
| A-2 | confirmed | Live `cli-dataplane-readback` (`82e662d8e2`): `iface.ResolveVPPIndex("tap52")` returned `if-index 2`, `show vpn ipsec dataplane policy \| json` returned 7 entries on `spd: "tap52"` |
| A-3 | confirmed | `TestVPPIPsecTunnelConfigs` + live Ze #1 and Ze #2 startup to `Ze running.` establishing `branch-1` (`82e662d8e2`) |
| A-4 | confirmed | Live `vpp-esp-traffic` (`82e662d8e2`): 5/5 encrypted ICMP echoes passed with VPP inbound SA `5pkts/600B` after fixing outbound encap bypass (`e841bde7c9`) and VPP patch `0110` (`82e662d8e2`) |
| A-5 | confirmed | Live `teardown-clean` (`82e662d8e2`): stopping Ze #1 via `stopVPPProcess` left zero VPP SAs and zero SPD bindings/entries on `tap52` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/architecture/testing/interop.md` (`ipsec-vpp-tunnel`) | `vppevidenceipsec_tunnel.go` (`runIPsecVPPTunnel`), `vppevidence.go` (`optInScenarioRuns`, `evidenceKernelCapabilities`) | Yes (`dd3044b01f`, `./le doc check all` zero anchor issues) |
| `docs/functional-tests.md` (`ipsec-vpp-tunnel` netns list) | `vppevidence.go` (`needsNetns`), `vppevidenceipsec_tunnel_test.go` | Yes (`dd3044b01f`, `./le doc check all` zero anchor issues) |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (Facts for encap bypass + patch 0110) | `vpp_policy.go` (`ensureTunnelEncapBypass`), `third_party/vpp-patches-v26.06/0110-*.patch` | Yes (`dd3044b01f`) |
| `docs/architecture/ike/ipsec-dataplane-inspection.md` (`tunnel-encap-bypass` role) | `policy_role.go` (`PolicyRoleTunnelEncapBypass`), `vpp_readback.go` (`policyInfoFromVPP`) | Yes (`dd3044b01f`) |
| `docs/guide/ipsec.md` + `features/ikev2-engine.md` (`show vpn ipsec dataplane policy` roles + `Doc review`) | `policy_role.go` (`PolicyRoleTunnelEncapBypass`, `SPDName`), `vpp_readback.go` (`normalizedEncapBypassLocked`) | Yes (updated in Commit A) |
| `third_party/vpp-patches-v26.06/README.md` (patch `0110`) | `third_party/vpp-patches-v26.06/0110-tunnel-fix-encap-copy-df-ip4-checksum.patch` | Yes (`82e662d8e2`) |
| `website/labs/vpp-dataplane/index.html` (`checked:` in news fragment) | Read in full (164 lines): covers default FIB/traffic/firewall lab only | Yes (`checked:` in `website/changes/fragments/ipsec-vpp-umbrella-integration.md`) |
| Comparison pages (`docs/comparison.md`, `website/compare/`) | `grep -rln "ipsec-vpp-tunnel\|tunnel-encap-bypass" docs/comparison.md website/compare/` -> 0 hits; VPP IPsec stays post-release | Yes (no update needed) |
