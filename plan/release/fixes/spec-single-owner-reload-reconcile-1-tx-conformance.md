# Spec: single-owner-reload-reconcile-1-tx-conformance

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | config |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | A reload that adds a new config root bypasses its owner's in-process verifier before starting the plugin, and no conformance test forces every config-apply participant to round-trip apply, change, rollback and restart against one owner record. |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-28 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent umbrella: `plan/release/fixes/spec-single-owner-reload-reconcile.md` (Family S3, part 2 of 3).

## Task

**Root cause.** Two reload-wide invariants remain unguarded at HEAD:

1. `Server.reloadConfig` (`internal/component/plugin/server/reload.go`) starts plugins before any in-process verifier has judged the candidate: it restarts held-down plugins (`restartDownPluginsForReload`) and then calls `autoLoadForReload`, both before `runTxCoordinator`. When a reload adds a config root whose plugin was not running at boot (such as `traffic`), the newly auto-loaded plugin starts with Stage 2 `OnConfigure` before any `InProcessConfigVerifier` or transaction `OnConfigVerify` runs, so an unsupported configuration can mutate the dataplane or pass without running the verifier that `ze config validate` and editor commit run (`config.VerifyPluginConfigMapTransition`).
2. No registered conformance suite iterates every reload participant declared in `registry.All()` to prove that apply A, apply B, rollback to A and restart produce the same observed state as a fresh apply of each tree. A new config-owning plugin can register without proving round-trip parity.

**Goal.**

1. Run `config.VerifyPluginConfigMapTransition(running, newTree)` in `Server.reloadConfig` before it starts any plugin (before `restartDownPluginsForReload` and `autoLoadForReload`), refusing invalid newly added roots on reload without changing `LoadConfigForStart` (preserving the 2026-11-26 "Ze always starts" rule).
2. Add a conformance fixture registration on `registry.Registration` (or a sibling registration seam in `internal/component/plugin/registry`) and a conformance test in `internal/component/plugin/all/reload_conformance_test.go` (`TestEveryParticipantRoundTripsApplyRollbackRestart`) that iterates every registered plugin declaring `ConfigRoots`. Any participant declaring no fixture fails the test by name; every participant declaring a fixture is driven through apply A, apply B, rollback to A, and restart, asserting observed state equals a fresh apply of the expected tree at every step. The one exemption is a participant the `ze_vpp` gate carries (`registry.GatedPluginTags` names `ze_vpp` for it, today `vpp` and `fib-vpp`): VPP is post-release, and VPP work must not hold the first release (`docs/research/vpp-deployment-reference.md`, decision of 2026-11-28), so their fixtures are post-release work (Work Not Done) and the runner names each exempted participant rather than passing it in silence.

**Why it matters for shipping.** Operators adding a subsystem for the first time via reload must get the exact refusal `ze config validate` gives before any plugin starts or touches the dataplane, and every config-owning plugin must prove rollback and restart parity automatically without a hand-kept test list.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, process boundary, registration over enumeration
  → Constraint: a config change is a transaction each plugin answers for its own roots, and a backend that cannot apply exactly refuses at verify; the reload gate is that refusal moved ahead of plugin start, never a second validator.
- [ ] `ai/doors/config-yang.md` - YANG config, `VerifyPluginConfigMapTransition`, transactions
  → Constraint: the trap "A root that a reload adds has no running participant" is the defect this spec closes; `ze config validate` runs each registration's `InProcessConfigVerifier`, so reload calls the same function rather than a reload-only walk.
- [ ] `ai/doors/plugin-infra.md` - `registry.Registration`, `plugin/all`, `Server.reloadConfig`, `RefuseChangedDeclarations`
  → Constraint: the engine never enumerates plugins, so the conformance population comes from `registry.All()`; a test that mutates the registry takes `registry.Snapshot()` and restores it in `t.Cleanup`.
- [ ] `ai/doors/le-tooling.md` - test conventions
  → Constraint: a `.ci` that needs a Linux kernel feature carries `option=needs-linux`; the kernel traffic backend registers its verifier on Linux only.
- [ ] `docs/architecture/config/transaction-protocol.md` - verify, apply, rollback, reload sections
  → Decision: plugin load and unload during reload happen outside the transaction, so the verifier gate sits before them, not inside `TxCoordinator`.
- [ ] `docs/architecture/config/yang-config-design.md` - validation layers, `InProcessConfigVerifier`
  → Constraint: an in-process verifier is side-effect-free and needs no running plugin.
- [ ] `docs/architecture/plugin/plugin-system.md` - `Registration` fields, startup phases
  → Constraint: registration happens only in `init()` before `registry.Seal`; a fixture is registered there too.
- [ ] `docs/architecture/core-design.md` - Section 18 and `## Design decisions` (2026-11-26 "Ze always starts": reload refuses invalid config as a whole while `ze start` stays unaffected)
  → Constraint: the gate runs on reload only; `LoadConfigForStart` keeps excluding an invalid service block.

## Current Behavior (MANDATORY)

Verified at the producers on 2026-11-26, re-verified on 2026-12-07, and re-checked against HEAD on 2026-12-28.

**Source files read:**
- [ ] `internal/component/plugin/server/reload.go` - `reloadConfig` runs `prepareConfig`, diffs `running` against the candidate, runs `config.RunCandidateVerifiers(previous, newTree)` at line 585, then `ExtractBusConfigFromMap`, `RefuseChangedEndpointRIBTo` and `reactor.VerifyConfig`; it then restarts held-down plugins (`restartDownPluginsForReload`) and auto-loads plugins for added roots (`autoLoadForReload`) before `runTxCoordinator`. Nothing on that path calls `config.VerifyPluginConfigMapTransition(running, newTree)`.
- [ ] `cmd/ze/hub/main_reload.go` - the SIGHUP and `request reload` path reads the candidate (`diskConfigLoaders`, `parseReloadConfigText`) and calls the server reload; it runs no in-process plugin verifier itself (only `cmd/ze/hub/api.go` `configValidationHookWithStore` calls `VerifyPluginConfigContentTransition`, for API config sessions).
- [ ] `internal/component/config/plugin_verify.go` - `VerifyPluginConfigMapTransition` runs every plugin's `InProcessConfigVerifier` for roots present in the candidate or deleted from the previous tree, whether or not the plugin is currently running.
- [ ] `internal/component/config/loader.go` - `LoadConfigForStart` excludes invalid service blocks so `ze start` always starts; `LoadConfig` runs custom validators, the absent-provider check, data-plane verdict and redistribute rules but does not run the in-process verifiers.
- [ ] `internal/component/plugin/registry/registry.go` - `Registration` declares `ConfigRoots`, `ConfigReads` and `InProcessConfigVerifier`, with no reload conformance fixture field.
- [ ] `internal/component/plugin/all/registrations_held_test.go` - house pattern for iterating the full compiled-in registry under `internal/component/plugin/all` without import cycles.
- [ ] `internal/component/traffic/register.go` and `internal/plugins/traffic/netlink/verify_linux.go` - `verifyTrafficConfig` runs the backend verifier registered for the selected backend; the kernel backend's `verifyDesired` refuses a `tbf` qdisc that declares classes ("tbf is classless; set the root qdisc rate and remove classes and default-class").

**Behavior to preserve:**
- `LoadConfigForStart` ("Ze always starts", 2026-11-26) is untouched: no new refusal is added to `ze start`.
- `RefuseChangedDeclarations` stays the sole policy for external plugin declarations on reload (owner decision 2026-11-24; AC-10 dropped).
- Existing `TxCoordinator` verify, apply, rollback and operation-graph ordering stay unchanged.
- Compiler-enforced single-writer state follows `spec-single-owner-lifecycle` (closed) decision D1 (unexported fields in a dedicated type/package, no annotation gate).

**Behavior to change:**
- `Server.reloadConfig` runs `config.VerifyPluginConfigMapTransition(running, newTree)` right after `reactor.VerifyConfig` and before `restartDownPluginsForReload` and `autoLoadForReload`, refusing any invalid candidate root (including newly added roots whose plugin is not running yet) before starting any plugin.
- Every registered plugin with `ConfigRoots` declares a reload conformance fixture (or explicit harness factory) exercised by `TestEveryParticipantRoundTripsApplyRollbackRestart` in `internal/component/plugin/all/reload_conformance_test.go`, except a participant the `ze_vpp` gate carries, which the runner exempts by name (AC-5).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| In-process plugin config verifier | `internal/component/config/plugin_verify.go` `VerifyPluginConfigMapTransition`, `JoinPluginConfigVerifyErrors` | Runs every registered plugin's `InProcessConfigVerifier` over candidate and deleted roots without needing a live plugin process; called by `ze config validate`, `ValidateSemantics`, and `cmd/ze/hub/api.go` | Extends: `Server.reloadConfig` calls `VerifyPluginConfigMapTransition(running, newTree)` before it starts any plugin, closing the reload gap for newly added roots |
| Reload coordinator, held-down restart and auto-load | `internal/component/plugin/server/reload.go` `Server.reloadConfig`, `restartDownPluginsForReload`, `autoLoadForReload` | Diffs running vs candidate, verifies reactor and bus config, restarts held-down plugins, auto-loads plugins for newly added roots, then runs `TxCoordinator` | Extends: adds the in-process verifier gate right after `reactor.VerifyConfig`, ahead of the first plugin start |
| Plugin registration | `internal/component/plugin/registry/registry.go` `Registration` (`ConfigRoots`, `ConfigReads`, `InProcessConfigVerifier`) | Declares every compiled-in config-owning plugin; iterated by tests in `internal/component/plugin/all/` | Extends: adds a `ReloadConformance` fixture registration seam so every config-owning participant is discovered by registration without a hand-kept list |
| Config transaction coordinator and SDK tx gate | `internal/component/config/transaction/orchestrator.go` `TxCoordinator`; `pkg/plugin/sdk/config_tx_gate.go` `configTxGate` | Drives verify, apply, commit and rollback events over live participants | Does not replace: the conformance harness drives each participant through its existing config lifecycle (configure, verify, apply, rollback, restart) |
| Generated gated-plugin table | `internal/component/plugin/registry/gated_plugins.go` `GatedPluginTags`, over the table `./le repo update` generates from `feature-gates.txt` | Answers, in every build, the build tags a plugin name needs | Extends: the runner asks it which participants the `ze_vpp` gate carries and exempts exactly those, by name, so the exemption is derived from the one declaration of the gates and no plugin is named in the test |
| External declaration refusal on reload | `cmd/ze/hub/main_reload.go` `parseReloadConfigText`; `internal/component/plugin/server/reload_declarations.go` `RefuseChangedDeclarations` | Refuses reloads that change external plugin declarations (owner decision 2026-11-24) | Does not apply: AC-10 of the umbrella was dropped and superseded by this mechanism |
| Compiler-enforced single writer | `spec-single-owner-lifecycle` (closed) D1; `docs/contributing/ze-go-style.md` "One type per lifecycle state" | Unexported fields in a package/type of its own enforce a single writer at compile time | Extends: conformance fixtures assert round-trip parity without adding an annotation gate |

## Data Flow (MANDATORY)

### Entry Point
- SIGHUP / CLI / API / managed reload entering `Server.reloadConfig` (`internal/component/plugin/server/reload.go`).
- `go test` running `TestEveryParticipantRoundTripsApplyRollbackRestart` in `internal/component/plugin/all/reload_conformance_test.go`.

### Transformation Path
1. `Server.reloadConfig` computes the diff of `running` against `newTree` (`config.DiffConfigViews`).
2. After `plugin.ExtractBusConfigFromMap(newTree)`, `RefuseChangedEndpointRIBTo` and `s.reactor.VerifyConfig(newTree)`, and BEFORE `restartDownPluginsForReload` and `autoLoadForReload`, `reloadConfig` calls `config.VerifyPluginConfigMapTransition(running, newTree)`.
3. If any verifier returns an error, `reloadConfig` returns the joined error immediately (via `config.JoinPluginConfigVerifyErrors`), raises reload refused under `CodeDoctorConfigReloadRefused`, starts no plugin, and leaves running state untouched.
4. In `TestEveryParticipantRoundTripsApplyRollbackRestart`, the test walks `registry.All()` for every registration with non-empty `ConfigRoots`. A registration for which `registry.GatedPluginTags` holds `ze_vpp` is exempt: the runner logs its name and the reason (VPP is post-release) and drives nothing for it.
5. If any other participant has no registered conformance fixture, the test fails naming that plugin.
6. For each participant with a fixture, the harness runs: fresh apply of tree A (recording baseline state A), fresh apply of tree B (recording baseline state B), then on one instance: apply A -> assert state equals baseline A -> apply B -> assert state equals baseline B -> rollback to A -> assert state equals baseline A -> restart fresh instance with tree A -> assert state equals baseline A. The runner refuses a fixture whose baselines A and B are equal or empty, so no fixture passes by observing nothing.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `plugin/server` -> `config` | Calls `config.VerifyPluginConfigMapTransition(running, newTree)` (`plugin/server` already imports `config`) | Yes, existing import |
| `plugin/all` test -> `plugin/registry` | Reads `registry.All()` and each participant's registered conformance fixture | Yes, same pattern as `all_test.go` |

### Changed-Wire Census

No wire format, RPC message, EventBus event, YANG leaf, or persisted state format changes in this spec.

**Search evidence:** the gate in `plugin/server` calls the existing in-process `config.VerifyPluginConfigMapTransition`, whose input is the same `running` and candidate maps `reloadConfig` already holds; the fixture seam in `plugin/registry` is a Go-only registration that never crosses `pkg/plugin/rpc` or the Stage 1 declaration (no field of `rpc.DeclareRegistrationInput` changes); `reload_conformance_test.go` is test-only.

### Integration Points
- `Server.reloadConfig` in `plugin/server`: the pre-start verification gate.
- `plugin/registry`: the `ReloadConformance` fixture type and its registration helper (keeps `pkg/plugin/rpc` untouched and generic).
- `plugin/all`: the registered-population conformance test (avoids the `plugin/all -> config/transaction` import cycle).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | Reload calls the exact `config.VerifyPluginConfigMapTransition` used by `ze config validate` and API commit |
| No unintended coupling | Yes | `plugin/server` already imports `config`; conformance test lives in `plugin/all` where the composition root already lives |
| No duplicated functionality | Yes | Reuses `VerifyPluginConfigMapTransition` instead of adding a second reload verifier walk |
| Zero-copy preserved where applicable | Yes | Reload verification is control-plane only, off the packet/UPDATE path |
| Registration over hardcoding, outbound | Yes | Each participant registers its own fixture in its package; no central switch |
| Registration over hardcoding, inbound | Yes | `TestEveryParticipantRoundTripsApplyRollbackRestart` derives its population from `registry.All()` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis | If wrong | Validated by | Status |
|----|-----------|-------|----------|--------------|--------|
| A-1 | No reload door runs the in-process verifiers before `Server.reloadConfig` today | `cmd/ze/hub/main_reload.go` calls none; only `cmd/ze/hub/api.go` calls `VerifyPluginConfigContentTransition`, for API config sessions | An API commit runs the verifiers twice; harmless, since they are side-effect-free, and the reload gate stays needed for SIGHUP and `request reload` | `TestReloadConfigVerifiesNewlyAddedRootBeforeAutoLoad` red before the change | confirmed |
| A-2 | Every `InProcessConfigVerifier` is side-effect-free and needs no running plugin | `docs/architecture/config/yang-config-design.md`; `ze config validate` already runs them offline | A verifier with a side effect would now run on every reload | Review of each registration's verifier at implementation; all 77 non-VPP participants pass in-process conformance | confirmed |
| A-3 | YANG does not already refuse a class under a `tbf` qdisc, so the kernel traffic verifier is what refuses the AC-3 candidate | `verify_linux.go` `verifyDesired` and `translate_linux.go` carry the refusal; `test/parse/dataplane-kernel-defaults-accepted.ci` writes `tbf` with `rate` only | AC-3 would prove the YANG walk, not the verifier gate | Verified by `TestReloadConfigVerifiesNewlyAddedRootBeforeAutoLoad` and `test/reload/traffic-tbf-class-refused-when-added-on-reload.ci` (Linux PASS) | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation |
|----|------|--------------|------------|
| R-1 | A fixture asserts nothing, so a participant passes the round trip vacuously | Baseline A equals baseline B, or either is empty | The runner refuses equal or empty baselines and names the plugin |
| R-2 | The participant population is large, and a plugin whose state lives in the kernel needs a harness that observes it | Phase 3 stalls on kernel-backed plugins | The fixture observes the state the plugin's backend interface records (its fake or in-memory backend), the same seam its own unit tests use; a plugin with no such seam gains one in its own package |
| R-3 | Placing the gate after the held-down restart would still start a plugin before verification | A held-down plugin restarts on a refused reload | The gate sits immediately after `reactor.VerifyConfig`, before both start paths; `TestReloadConfigVerifiesNewlyAddedRootBeforeAutoLoad` asserts no plugin start. The no-diff path, which restarts held-down plugins and returns before the diff is judged, changes no config root, so it owes no verification |
| R-4 | The VPP exemption widens into a general skip, so a non-VPP participant escapes the round trip | The exempt set holds a name `GatedPluginTags` does not tie to `ze_vpp`, or the runner gains a second exemption | The exemption is one predicate over `GatedPluginTags`, never a list of names; `TestConformanceExemptsOnlyVPPGatedParticipants` asserts the exempt set equals the participants whose tags hold `ze_vpp`, and the post-release work that writes the VPP fixtures deletes the predicate (no-layering) |

## Wiring Test (MANDATORY -- NOT deferrable)
| Entry Point | -> | Feature Code | Test |
|-------------|----|--------------|------|
| `Server.ReloadConfig` adding a root whose plugin is not running yet | -> | `config.VerifyPluginConfigMapTransition(running, newTree)` before any plugin start | `TestReloadConfigVerifiesNewlyAddedRootBeforeAutoLoad` (`internal/component/plugin/server/reload_test.go`) |
| `registry.All()` walk over all `ConfigRoots` participants | -> | registered conformance fixture round-trip runner | `TestEveryParticipantRoundTripsApplyRollbackRestart` (`internal/component/plugin/all/reload_conformance_test.go`) |

## Acceptance Criteria
| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A plugin registers with non-empty `ConfigRoots` and declares no reload conformance fixture | `TestEveryParticipantRoundTripsApplyRollbackRestart` fails and reports the missing plugin's registered name | Registered plugins with empty `ConfigRoots` (read-only `ConfigReads` or config-free plugins) remain permitted without a reload conformance fixture because they own no config root; a participant the `ze_vpp` gate carries is permitted without one under AC-5 |
| AC-2 | Every registered plugin declaring `ConfigRoots` runs through: apply A, apply B, rollback to A, restart with A | Observed state after each step equals the state produced by a fresh apply of the expected tree, and baselines A and B differ | Only the participants AC-5 exempts, because VPP is post-release; every other compiled-in plugin declaring non-empty `ConfigRoots` must pass apply, change, rollback, and restart parity with zero skipped participants |
| AC-5 | The runner meets a participant for which `registry.GatedPluginTags` holds `ze_vpp` (today `vpp` and `fib-vpp`) | It drives no round trip for it, does not fail for its missing fixture, and logs its registered name with the reason; the exempt set equals exactly the participants whose gate tags hold `ze_vpp` | The VPP participants, whose fixtures are post-release work (`docs/research/vpp-deployment-reference.md`, decision of 2026-11-28); no participant outside the `ze_vpp` gate is exempt, whatever its other tags |
| AC-3 | A daemon running without a `traffic` block receives a SIGHUP/reload whose candidate adds `traffic control` on the default kernel backend with a `tbf` qdisc that also declares a class | `Server.ReloadConfig` returns the same refusal `ze config validate` prints for that candidate (the kernel traffic verifier's "tbf is classless; set the root qdisc rate and remove classes and default-class"), raises `CodeDoctorConfigReloadRefused`, keeps the active running configuration intact, and starts no plugin | Valid newly added config roots that pass `VerifyPluginConfigMapTransition` remain permitted to auto-load and apply on reload; external-plugin declaration changes remain refused by `RefuseChangedDeclarations` |
| AC-4 | `ze start` boots with an invalid service block (`LoadConfigForStart`) | `ze start` boots the daemon with the remaining healthy services, excludes the invalid service block under its doctor code per the 2026-11-26 "Ze always starts" ruling, and runs the new pre-start verifier gate only on reload (never on `LoadConfigForStart`) | Healthy service blocks in the startup config remain started and served while the invalid service block stays excluded and reported by `ze doctor`, because `ze start` must bring up networking |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestEveryParticipantRoundTripsApplyRollbackRestart` | `internal/component/plugin/all/reload_conformance_test.go` | AC-1, AC-2 | PASS (Linux `plugin/all` 4.155s; 77 participants) |
| `TestConformanceTestFailsNamingUnregisteredParticipant` | `internal/component/plugin/all/reload_conformance_test.go` | AC-1 | PASS (Linux `plugin/all`) |
| `TestConformanceExemptsOnlyVPPGatedParticipants` | `internal/component/plugin/all/reload_conformance_test.go` | AC-5 | PASS (Linux `plugin/all`) |
| `TestReloadConfigVerifiesNewlyAddedRootBeforeAutoLoad` | `internal/component/plugin/server/reload_test.go` | AC-3, AC-4 | PASS (Linux `plugin/server` 4.307s) |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| none | N/A | N/A | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `traffic-tbf-class-refused-when-added-on-reload` | `test/reload/traffic-tbf-class-refused-when-added-on-reload.ci` (`option=needs-linux`: the kernel traffic verifier registers on Linux only) | Daemon boots with no `traffic` block, SIGHUP adds `traffic control` with a `tbf` qdisc that declares a class, the reload is refused with the text `ze config validate` prints for the same file, and the running config is unchanged (AC-3) | PASS (Linux `./le test bgp reload --pattern traffic-tbf-class-refused-when-added-on-reload` 1.3s; 80/80 stress-repro) |

### Interop Tests (Scope: config)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N/A | - | - | Config reload verification and in-process participant conformance only; no protocol wire change | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add the `ReloadConformance` fixture registration seam in `internal/component/plugin/registry/` and `TestEveryParticipantRoundTripsApplyRollbackRestart` in `internal/component/plugin/all/reload_conformance_test.go` (red for every participant lacking a fixture), plus `TestReloadConfigVerifiesNewlyAddedRootBeforeAutoLoad` (red before the pre-start check).
2. **Phase: Pre-start reload verification** -- call `config.VerifyPluginConfigMapTransition(running, newTree)` in `Server.reloadConfig` right after `reactor.VerifyConfig`, joining and returning any refusal; add `test/reload/traffic-tbf-class-refused-when-added-on-reload.ci`.
3. **Phase: Participant fixtures** -- register a conformance fixture for every compiled-in plugin declaring `ConfigRoots`, each in its own package (the participant bullets of `## Subsystems changed`), so `TestEveryParticipantRoundTripsApplyRollbackRestart` turns green across the full registry under all feature tags, with only AC-5's `ze_vpp` participants exempt by name.

## Subsystems changed

The gate, the seam and the runner:

- `internal/component/plugin/server` - `Server.reloadConfig` calls `config.VerifyPluginConfigMapTransition(running, newTree)` right after `reactor.VerifyConfig` and before the held-down restart and the auto-load
- `internal/component/plugin/registry` - the reload conformance fixture a registration declares (trees A and B and the observer of the participant's applied state), registered from `init()` before `registry.Seal`
- `internal/component/plugin/all` - the runner over `registry.All()` (the planned `reload_conformance_test.go`)

The participants: every package whose registration declares non-empty `ConfigRoots` at HEAD, found by its `ConfigRoots` literal outside tests, with `internal/le/` and the test-only plugins under `internal/test/plugins/` left out because the production composition root does not link them, and the two participants the `ze_vpp` gate carries (`vpp` in `internal/component/vpp`, `fib-vpp` in `internal/plugins/fib/vpp`) left out because VPP is post-release (AC-5, and `docs/research/vpp-deployment-reference.md`, decision of 2026-11-28). Each registers its own conformance fixture from its own `init()`, observing the state its backend interface records (its fake or in-memory backend), and gains that seam in its own package where it has none (R-2). The implementation re-derives this population from `registry.All()`; a participant registered after this list was written is owed a fixture all the same, because the runner fails it by name (AC-1).

- `internal/component/bfd` - conformance fixture
- `internal/component/bgp/plugin` - conformance fixture
- `internal/component/bgp/plugins/adj_rib_in` - conformance fixture
- `internal/component/bgp/plugins/bmp` - conformance fixture
- `internal/component/bgp/plugins/epe` - conformance fixture
- `internal/component/bgp/plugins/filter_aspath` - conformance fixture
- `internal/component/bgp/plugins/filter_aspath_length` - conformance fixture
- `internal/component/bgp/plugins/filter_community` - conformance fixture
- `internal/component/bgp/plugins/filter_community_match` - conformance fixture
- `internal/component/bgp/plugins/filter_family` - conformance fixture
- `internal/component/bgp/plugins/filter_irr` - conformance fixture
- `internal/component/bgp/plugins/filter_path_asn` - conformance fixture
- `internal/component/bgp/plugins/filter_prefix` - conformance fixture
- `internal/component/bgp/plugins/filter_remove_private_as` - conformance fixture
- `internal/component/bgp/plugins/gr` - conformance fixture
- `internal/component/bgp/plugins/healthcheck` - conformance fixture
- `internal/component/bgp/plugins/hostname` - conformance fixture
- `internal/component/bgp/plugins/llnh` - conformance fixture
- `internal/component/bgp/plugins/ls_export` - conformance fixture
- `internal/component/bgp/plugins/rib` - conformance fixture
- `internal/component/bgp/plugins/role` - conformance fixture
- `internal/component/bgp/plugins/route_refresh` - conformance fixture
- `internal/component/bgp/plugins/rpki` - conformance fixture
- `internal/component/bgp/plugins/rs` - conformance fixture
- `internal/component/bgp/plugins/softver` - conformance fixture
- `internal/component/bgp/plugins/watchdog` - conformance fixture
- `internal/component/firewall` - conformance fixture of the firewall component's own registration
- `internal/component/firewall/plugins/irr` - conformance fixture
- `internal/component/firewall/plugins/wireguard` - conformance fixture
- `internal/component/iface` - conformance fixture
- `internal/component/ike/engine` - conformance fixture
- `internal/component/l2tp/plugins/authlocal` - conformance fixture
- `internal/component/l2tp/plugins/authradius` - conformance fixture
- `internal/component/l2tp/plugins/pool` - conformance fixture
- `internal/component/l2tp/plugins/shaper` - conformance fixture
- `internal/component/policy` - conformance fixture
- `internal/component/sysctl` - conformance fixture
- `internal/component/sysrib` - conformance fixture
- `internal/component/traffic` - conformance fixture
- `internal/plugins/addressgroup` - conformance fixture
- `internal/plugins/anomaly/detect` - conformance fixture
- `internal/plugins/anomaly/observe` - conformance fixture
- `internal/plugins/anomaly/shape` - conformance fixture
- `internal/plugins/as112` - conformance fixture
- `internal/plugins/connected` - conformance fixture
- `internal/plugins/container` - conformance fixture
- `internal/plugins/copp` - conformance fixture
- `internal/plugins/cos` - conformance fixture
- `internal/plugins/ddos/detect` - conformance fixture
- `internal/plugins/ddos/flowspec` - conformance fixture
- `internal/plugins/ddos/flowtriq` - conformance fixture
- `internal/plugins/ddos/local` - conformance fixture
- `internal/plugins/ddos/observe` - conformance fixture
- `internal/plugins/dhcpserver` - conformance fixture
- `internal/plugins/dnsresolver` - conformance fixture
- `internal/plugins/fib/dummy` - conformance fixture
- `internal/plugins/fib/kernel` - conformance fixture
- `internal/plugins/fib/p4` - conformance fixture
- `internal/plugins/flowexport` - conformance fixture
- `internal/plugins/geodns` - conformance fixture
- `internal/plugins/imageserver` - conformance fixture
- `internal/plugins/irr` - conformance fixture
- `internal/plugins/isis` - conformance fixture
- `internal/plugins/kernel` - conformance fixture
- `internal/plugins/ldp` - conformance fixture
- `internal/plugins/mrt` - conformance fixture
- `internal/plugins/networkinstance` - conformance fixture
- `internal/plugins/ntp` - conformance fixture
- `internal/plugins/ospf` - conformance fixture
- `internal/plugins/policyroute` - conformance fixture
- `internal/plugins/redistribute` - conformance fixture
- `internal/plugins/routingtable` - conformance fixture
- `internal/plugins/rsvpte` - conformance fixture
- `internal/plugins/static` - conformance fixture
- `internal/plugins/tftpserver` - conformance fixture
- `internal/plugins/trafficusage` - conformance fixture
- `internal/plugins/vrrp` - conformance fixture

The planned functional test `test/reload/traffic-tbf-class-refused-when-added-on-reload.ci` is named in the TDD Test Plan.

### Documentation Update Checklist (BLOCKING)

| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | `features/configuration-reload.md` already covers config reload verification and rollback (no level/scope change) |
| 2 | Config syntax changed? | No | `git show` over `a9c6c3fbd3..683e7fd2bd` touches no YANG leaf or grammar |
| 3 | CLI command added/changed? | No | No CLI command added or modified |
| 4 | API/RPC added/changed? | No | No REST/gRPC/gNMI/MCP/plugin RPC added or modified |
| 5 | Plugin added/changed? | No | No compiled-in plugin added/removed; conformance fixtures stay test/lifecycle metadata |
| 6 | Has a user guide page? | Yes | Updated `docs/guide/config-reload.md` (`## Error Handling`, anchored to `Server.reloadConfig` and `VerifyPluginConfigMapTransition`), `docs/guide/health-checks.md` (`doctor-config-reload-refused`), and `docs/architecture/doctor-and-health-checks.md` (`doctor-config-reload-refused`) |
| 7 | Wire format changed? | No | Confirmed by Changed-Wire Census (`pkg/plugin/rpc` untouched) |
| 8 | Plugin SDK/protocol changed? | Yes | Updated `docs/architecture/api/process-protocol.md` (pre-start candidate verification on reload) |
| 9 | RFC behavior implemented, changed, or newly proven? | No | Internal reload gate and conformance harness only; no RFC requirement changed |
| 10 | Test infrastructure changed? | No | Test runner (`internal/test/`) unchanged; conformance test lives in `internal/component/plugin/all/reload_conformance_test.go` |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Checked `website/compare/nos/architecture.md`, `website/compare/nos/products.md`, `website/faq/faq.md` — pre-start reload verification and conformance testing do not change router feature comparisons |
| 12 | Internal architecture changed? | Yes | Updated `docs/architecture/config/transaction-protocol.md` (Section 5 pre-start verification) and `docs/architecture/plugin/plugin-system.md` (`ReloadConformance` in Optional metadata) |
| 13 | Route metadata keys added/changed? | No | No route metadata keys changed |
| 14 | Prometheus counters added/changed? | No | No Prometheus metric added or changed |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | Plugin inventory unchanged; event `doctor-config-reload-refused` was already registered |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Reviewed anchors on `plugin/server/reload.go`, `plugin/registry/registry.go`, `fib/kernel/register.go`, `kernel/kernel.go`; updated `docs/architecture/config/transaction-protocol.md`, `docs/architecture/plugin/plugin-system.md`, `docs/architecture/api/process-protocol.md`, `docs/guide/config-reload.md`, `docs/guide/health-checks.md`, `docs/architecture/doctor-and-health-checks.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Verified `docs/guide/config-reload.md` and `docs/guide/traffic-control.md` (`tbf` classless example matches YANG and `verify_linux.go`) |

### Public Pages (BLOCKING when an operator sees the change)

| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/configuration-reload.md` | Confirmed accurate: already states validation/rollback semantics (`rg -n "reload" features/`) | - |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/config-reload.md`, `docs/guide/health-checks.md` | Added pre-start `VerifyPluginConfigMapTransition` refusal of newly added invalid roots (`doctor-config-reload-refused`) | Commit A |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: checked website/faq/faq.md` (`rg -n "reload" website/faq/`) | No FAQ change needed | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: checked website/compare/nos/architecture.md, website/compare/nos/products.md` | Pre-start reload verification and conformance testing do not change NOS comparison tables | - |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | Deferred to wiki sync (covers `docs/guide/config-reload.md`, `docs/guide/health-checks.md`) | Sandbox blocked direct `../wiki` stat; handled by wiki sync from `docs/guide/` | wiki sync |

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| gate-excludes-part-of-its-population | 2026-08-25 | `Server.ReloadConfig` verifies no plugin for a root the reload adds |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Reload conformance fixtures for `ze_vpp`-gated participants (`vpp` and `fib-vpp`) and deletion of the temporary AC-5 `ze_vpp` exemption | VPP is post-release (`docs/research/vpp-deployment-reference.md`, decision of 2026-11-28); VPP conformance uses the `vppstub` emulator and must not hold the first release | `plan/post-release/features/spec-vpp-reload-conformance.md` |
| Sibling child #2: iface owed-apply guard, VPP learned-address proof, carrier resync epoch, DHCPv6 `IFLA_CARRIER_CHANGES` | Separate child spec under `plan/release/fixes/spec-single-owner-reload-reconcile.md` | `plan/release/fixes/spec-single-owner-reload-reconcile-2-iface-reconcile.md` |
| Sibling child #3: nftables `NFTA_TABLE_USERDATA` ownership marker and restart reclaim | Separate post-release child spec under `plan/release/fixes/spec-single-owner-reload-reconcile.md` | `plan/post-release/features/spec-single-owner-reload-reconcile-3-firewall-nft-ownership.md` |
| Sibling child #4: atomic web form save in `EditorManager.ApplyFormEdits` and `cli.Editor` | Separate child spec under `plan/release/fixes/spec-single-owner-reload-reconcile.md` | `plan/release/fixes/spec-single-owner-reload-reconcile-4-web-form-atomic-save.md` |
| Sibling child #5: IS-IS old-SystemID LSP purge on `SystemID` change | Separate post-release child spec under `plan/release/fixes/spec-single-owner-reload-reconcile.md` | `plan/post-release/features/spec-single-owner-reload-reconcile-5-isis-identity-purge.md` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "A config change is a transaction of stream events (verify, apply, rollback) that each plugin answers for its own roots (`docs/architecture/config/transaction-protocol.md`)." | agrees | `Server.reloadConfig` runs `config.VerifyPluginConfigMapTransition` before it starts any plugin, so newly added roots are verified first, and `reload_conformance_test.go` verifies apply/rollback/restart for every registered `ConfigRoots` participant. |
| `docs/architecture/api/process-protocol.md` | Config Reload Protocol | the `// Design:` page of `internal/component/plugin/server/reload.go`; anchored to `reload.go`, `registry.go` | "If any plugin rejects, the reload is aborted." | agrees | Pre-start verification aborts the reload before starting any newly added plugin or mutating running state; wire RPC framing is unchanged. |
| `docs/architecture/config/apply-ordering.md` | Registry fixtures | anchored to `internal/component/plugin/server/reload.go` | "Tests that register operation decomposers, constraint rules or settlement rules save `SnapshotOperationRegistry` before registering fixtures and restore it in `t.Cleanup`." | agrees | The conformance suite runs against the sealed `registry.All()` set and isolates any registry-mutating tests with `registry.Snapshot()` / `Restore()`. |
| `docs/architecture/config/transaction-protocol.md` | 5. Plugin Load/Unload During Reload | anchored to `internal/component/plugin/server/reload.go`, `internal/component/plugin/registry/registry.go` | "When a config change adds or removes config roots, plugins must be loaded or stopped. This happens outside the transaction, not inside it." | agrees | Verification of newly added config roots runs before the load, preventing an invalid newly added root from starting a plugin outside the transaction. |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | anchored to `internal/component/plugin/server/reload.go`, `internal/component/plugin/registry/registry.go` | "Registration happens only during package initialization. Go runs every `init()` before `main`, and `main` in `cmd/ze` calls `registry.Seal` before it dispatches any command, so a later `registry.Register` changes nothing and returns an error wrapping `registry.ErrRegistrySealed` that names the plugin." | agrees | Conformance fixtures are registered in `init()` (or on `registry.Registration`) before `registry.Seal`, obeying the seal guard and `TestEveryRegistryWriterIsGuardedOrASeam`. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26, a section this design relies on | "A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve" | agrees | The gate refuses the whole reload and leaves running state untouched, and it never runs on `LoadConfigForStart`, so `ze start` keeps excluding an invalid service block (AC-4). |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message" | agrees | No engine operation or plugin profile is added; the verifier runs in the daemon before any plugin starts. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events" | agrees | Event delivery is untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only" | agrees | The new verifier runs on reload only, which this row keeps fail-closed: an invalid newly added root refuses the whole reload before any plugin starts. The boot path of an optional-only plugin is untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter" | agrees | Process grants are untouched. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command" | agrees | Offline query-mode validation is untouched; a reload keeps refusing changed external declarations through `RefuseChangedDeclarations`. |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next hops" | agrees | The conformance suite derives its population from registrations, so the connected-routes source the RIB loads as a declared dependency is covered by its own fixture like any `ConfigRoots` participant; how it is loaded is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "it keeps the line intact and places an inline" | agrees | The implied-filter display is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a" | agrees | No bus participant or message registration is added. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `send > to` list written" | agrees | Bus destinations are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `receive > from` list limits" | agrees | Bus `receive > from` semantics are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list" | agrees | Bus allow-lists are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the participant" | agrees | Bus filter compilation is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between" | agrees | The bus still arbitrates nothing; the gate refuses a config, never a participant. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default" | agrees | The bus defaults display is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | gNMI listeners are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal" | agrees | The bus `rib` block is untouched; `RefuseChangedEndpointRIBTo` keeps running before the new gate. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | No command or pipe is added. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "It may narrow that answer, extend it, transform it" | agrees | No pipe operation is added or overridden. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is enabled" | agrees | Restart-marker handling is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a list holding a single object renders vertically as key-value rows" | agrees | Answer rendering is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "BGP peer `capabilities` and `statistics` views" | agrees | No BGP view is added. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "Interface admin state (`up`/`down`), MTU, MAC" | agrees | No interface command is added. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason" | agrees | BGP route-refusal records are untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge" | agrees | The printer is untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into" | agrees | The printer is untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is" | agrees | Editor validation hints are untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares" | agrees | The parser's refusal of a deactivated entry sharing a key runs before reload, unchanged. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28, a section this design relies on | "VPP is post-release. The first release ships the Linux kernel data plane and carries no VPP" | agrees | AC-5 keeps VPP work out of the first release: the `vpp` and `fib-vpp` fixtures are post-release work in `spec-vpp-reload-conformance.md`, and the runner exempts exactly the `ze_vpp` participants by name, so no VPP fixture or test can hold the release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze refuses to run VPP unmanaged" | agrees | VPP supervision is untouched; the VPP participants are exempt from the runner (AC-5). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "through a systemd unit, or by starting the binary directly" | agrees | VPP restart methods are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a failure, when the VPP process is alive, forwarding continued" | agrees | VPP recovery is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model" | agrees | VPP failure reporting is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "One timer: the alive test and the loss declaration use the same time" | agrees | VPP loss timing is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | The VPP kill and restart sequence is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Any mismatch means form (1) failed" | agrees | VPP recovery forms are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Routes are withdrawn (VPP-backed interfaces down" | agrees | Route withdrawal on VPP loss is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "so it detects the settings and adapts" | agrees | VPP systemd unit handling is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "A second, separate limit then bounds the reconnect-and-verify attempt" | agrees | VPP reconnect limits are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Form (1) adopts on the presence of data" | agrees | VPP adoption is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery" | agrees | VPP recovery bounds are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a withdrawal Ze keeps retrying recovery with a growing backoff" | agrees | VPP retry after withdrawal is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "The VPP loss itself triggers no withdrawal" | agrees | Protocol timers during VPP recovery are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "whose pidfd does not resolve to the configured systemd unit is reported, never refused or killed" | agrees | The foreign-process report is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "On the appliance the image build places the built VPP bundle as files" | agrees | VPP packaging is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Ze starts only its own VPP, the one installed with Ze" | agrees | Which VPP binary is started is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every Ze patch is ported to VPP version 26" | agrees | The VPP version is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "test images included, by one path and with no setting that leaves it out" | agrees | Appliance image content is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "nFPM stays the tool that assembles the package" | agrees | Packaging is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The data-plane verdict runs in the loader before reload reaches the new gate, unchanged; the gate adds the in-process verifiers, never a second data-plane judgement. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "by one verdict that is the same at each" | agrees | The gate makes reload run the same in-process verifiers `ze config validate` runs, so the two answer one verdict for a newly added root (AC-3). |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation" | agrees | Which verifier refuses a VPP firewall match is untouched; the gate only runs the registered verifiers earlier on reload. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | AC-3 selects the backend by its plane word, `kernel`, the default of `traffic control backend`; no selector is added. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Next-hop rewriting is untouched; a BGP fixture writes no `session { next-hop }`. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "through one underlying `policychain.Sets` next-hop intent" | agrees | Export chain authoring forms are untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into `policychain.Chain`" | agrees | The built-in next-hop steps are untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "use standard last-write-wins folding" | agrees | Next-hop folding is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Explicit next-hop addresses are untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Trailing `next-hop:auto` scope is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "is published through one queryable implied-filter seam" | agrees | The implied-filter seam is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start: ze starts, that feature stays off" | agrees | The start keeps leaving a mismatched feature off; the gate runs on reload only, where the row keeps the refusal. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | Which plugin holds the boot is untouched; the gate never runs at boot. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | A corrected config the verifiers accept still reaches the transaction, so a commit that corrects a boot failure keeps bringing ze into service; the management-plane declarations are untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "reaches the peers without the reactor lock" | agrees | The gate calls the in-process verifiers only and takes no reactor lock. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition" | agrees | BGP peer failure reporting is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour" | agrees | An accepted reload still reaches the transaction and its neighbour retries; the gate refuses only a candidate a verifier refuses. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | The firewall fixture writes its addresses as leaf-list members; the schema is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | MPLS install paths are untouched; the fixtures observe each participant's own recorded state. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | Looking-glass authentication is untouched. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI)" | agrees | Looking-glass login is untouched. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication" | agrees | Looking-glass API authentication is untouched. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile" | agrees | Looking-glass RBAC is untouched. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "A browser that presents no credential to the web UI" | agrees | Web login redirects are untouched. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "are both named `secret` on every surface with an `auth-mode` leaf" | agrees | Authentication mode names are untouched. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | Looking-glass transport rules are untouched. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | The RFC 8522 API transport is untouched. |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "installs it on the running listener at that reload" | agrees | A reload that changes the managed certificate passes the gate unless a verifier refuses it, and its listener update is untouched. |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "An authorized operator can commit the first or a later version" | agrees | Fleet web editing is untouched. |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes it sends together" | agrees | The RIB fixture compares observed state, never a wire order between prefixes. |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init` claims every discovered device by default" | agrees | `ze init` is untouched. |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init --confirm` takes only an explicit answer" | agrees | `ze init --confirm` is untouched. |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-12-06 | "or `MigrateInterface` RPC exists" | agrees | No interface command or RPC is added; the iface fixture changes interfaces through config trees only. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "store the hash of the yang we pre-compiled" | agrees | The YANG cache check is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build" | agrees | The YANG cache generation is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "follow shell key conventions" | agrees | CLI key handling is untouched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | Route-refresh answers are untouched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection" | agrees | ExaBGP neighbor output is untouched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No config root or runner is added for ExaBGP; an external endpoint is no registration with `ConfigRoots` and owes no fixture. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB" | agrees | The bus `rib` switch and migration are untouched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64`" | agrees | UPDATE delivery format is untouched. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`." | agrees | The `epe` and `ls_export` fixtures write their trees under `bgp epe` and `bgp ls-export`; no top-level block is added. |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "After the configured offline grace period from declaration" | agrees | Fleet alarm timing is untouched; an unrelated reload, refused or accepted, restarts no grace period. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | Looking-glass listener protocols are untouched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "use the shared `listenerTLSMaterial` precedence" | agrees | Certificate selection is untouched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting" | agrees | Start is untouched, and the row's "A reload whose config cannot be served stays refused" is what the gate does for a root a verifier refuses. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "In `open` mode the RFC 8522 API under" | agrees | The RFC 8522 API transport is untouched. |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | FlowSpec next-hop emission is untouched. |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row" | agrees | RIB rebuild and replay receipts are untouched; the RIB fixture compares state after each step, never receipts. |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "use symmetric `short-lived` and `long-lived` containers inside `graceful-restart`" | agrees | The `gr` fixture writes its trees in that form; the schema is untouched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "An install of Ze that is not a package lives under /usr/local" | agrees | Install layout is untouched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The launcher runs the latest installed version" | agrees | Version selection is untouched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The systemd unit that ze install systemd writes runs the launcher" | agrees | The systemd unit is untouched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Old versions are kept: installing a version removes no other" | agrees | Version removal is untouched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The version commands take the spelling the CLI grammar requires" | agrees | No version command is added. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "There is no install.sh" | agrees | Release artifacts are untouched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Ze does not require root to run" | agrees | Privileges are untouched; the fixtures observe fake or in-memory backends and need no root. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "A first-release version directory holds ze alone" | agrees | Release directories are untouched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-06 | "emits the root-privileged kernel-module loading pre-step" | agrees | The systemd pre-step is untouched. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "checks only the kernel capabilities it actually requires" | agrees | No interop suite is added or changed. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison" | agrees | The 4.2 api-flow comparison is untouched. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4" | agrees | The VPN helper is untouched. |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | decision of 2026-12-04 | "fib-kernel itself rewrites each protected kernel route" | agrees | Backup takeover is untouched; the `fib-kernel` fixture observes its in-memory route state after each config step. |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | decision of 2026-12-04 | "Fast-reroute metrics are split by layer" | agrees | Fast-reroute metrics are untouched. |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-22 | "A RADIUS or TACACS+" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "with an address group:" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "Move the bounded change" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "REST, gRPC and gNMI" | agrees | API login, direct-rail forwarding, dissemination cache, and delta-merge commit rules stay untouched; merged reload snapshots enter the pre-start gate cleanly. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that" | agrees | API login, direct-rail forwarding, dissemination cache, and delta-merge commit rules stay untouched; merged reload snapshots enter the pre-start gate cleanly. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph" | agrees | API login, direct-rail forwarding, dissemination cache, and delta-merge commit rules stay untouched; merged reload snapshots enter the pre-start gate cleanly. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "An API config session" | agrees | API login, direct-rail forwarding, dissemination cache, and delta-merge commit rules stay untouched; merged reload snapshots enter the pre-start gate cleanly. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "stay: they change the" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "are standard pipe commands" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "fits the terminal horizontally." | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Identity-keyed maps no longer" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "field names across all" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "Every command that has" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "When the one word" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "Every command declares, for" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "key has the BGP" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Before the first release" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "A command may not" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "The one word typed" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is pre-processing: it narrows" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the peer rows" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the BGP summary" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "the state cell of" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "A transition row of" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Every operational JSON key" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "the default key is" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "Thomas said (voice-transcribed) “we" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects peers in remote" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects a configured name" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds" | agrees | Operational CLI commands, pipe operators, and JSON keys are untouched by pre-start reload verification and conformance fixtures. |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "A peer filtered by" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "Lists refresh at the" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap" | agrees | BGP interface-reaction, dampening exclusion, and dormant-peer handling stay untouched; conformance fixtures test per-plugin apply/rollback/restart. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "Interface and neighbor change" | agrees | BGP interface-reaction, dampening exclusion, and dormant-peer handling stay untouched; conformance fixtures test per-plugin apply/rollback/restart. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "The unit of an" | agrees | BGP interface-reaction, dampening exclusion, and dormant-peer handling stay untouched; conformance fixtures test per-plugin apply/rollback/restart. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope" | agrees | BGP interface-reaction, dampening exclusion, and dormant-peer handling stay untouched; conformance fixtures test per-plugin apply/rollback/restart. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "A commit that removes" | agrees | BGP interface-reaction, dampening exclusion, and dormant-peer handling stay untouched; conformance fixtures test per-plugin apply/rollback/restart. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "The loss of its" | agrees | BGP interface-reaction, dampening exclusion, and dormant-peer handling stay untouched; conformance fixtures test per-plugin apply/rollback/restart. |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "key that declares a" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "The token-position rule for" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Whenever a setting has" | agrees | CLI > env > config precedence, `system log` structure, and syslog buffering stay untouched by reload verification and conformance fixtures. |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Configuration settings remain in" | agrees | CLI > env > config precedence, `system log` structure, and syslog buffering stay untouched by reload verification and conformance fixtures. |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "The precedence order in" | agrees | CLI > env > config precedence, `system log` structure, and syslog buffering stay untouched by reload verification and conformance fixtures. |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "An environment-only bootstrap variable" | agrees | CLI > env > config precedence, `system log` structure, and syslog buffering stay untouched by reload verification and conformance fixtures. |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Syslog accepts hostnames as" | agrees | CLI > env > config precedence, `system log` structure, and syslog buffering stay untouched by reload verification and conformance fixtures. |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Logging configuration lives under" | agrees | CLI > env > config precedence, `system log` structure, and syslog buffering stay untouched by reload verification and conformance fixtures. |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "{ log { syslog" | agrees | CLI > env > config precedence, `system log` structure, and syslog buffering stay untouched by reload verification and conformance fixtures. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "refuses a config name" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "of a BGP peer," | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "A BGP configuration where" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-25 | "A duplicate watchdog route," | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Move them together with" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "BFD client grammar across" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "A session editor (SSH," | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "permission, the one typing" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The allow and deny" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is Ze's one named" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "Refuse the commit: a" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "may stand alone in" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "A deny, drop or" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The row above that" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Keep `address-group` with `cidr`," | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A nonempty group with" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "root against data-plane pruning" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group has" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "accepts HTTP and HTTPS" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "modifier for the complement" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Refuse inversion on an" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-12 row above" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "{ address-pair-group <name> {" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "as a 6th mutually" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "The two 2026-12-18 rows" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "When the same YANG" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "for the fixed MSS" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "The source address of" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Ze has no built-in" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Completion lists the well-known" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "On a service that" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "root protection row above" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "The shared draft of" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Pending changes carry no" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When Ze cannot tell" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "An entry renamed, saved," | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When you delete an" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "clears a shared draft" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "confirms a discard that" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Resuming a session that" | agrees | YANG schema rules, session adoption, and `policy` group definitions stay untouched; pre-start reload runs `VerifyPluginConfigMapTransition` without modifying YANG validation. |
| `docs/architecture/container/image-store.md` | Design decisions | decision of 2026-12-24 | "warns when a container's" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/container/image-store.md` | Design decisions | decision of 2026-12-24 | "For a container's writable" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its" | agrees | Daemon boot/rescue keeps starting when config fails at boot; pre-start verification applies only to reload (`Server.reloadConfig`). |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure" | agrees | Daemon boot/rescue keeps starting when config fails at boot; pre-start verification applies only to reload (`Server.reloadConfig`). |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "The two reactor commands" | agrees | Daemon boot/rescue keeps starting when config fails at boot; pre-start verification applies only to reload (`Server.reloadConfig`). |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in" | agrees | Daemon boot/rescue keeps starting when config fails at boot; pre-start verification applies only to reload (`Server.reloadConfig`). |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry" | agrees | Daemon boot/rescue keeps starting when config fails at boot; pre-start verification applies only to reload (`Server.reloadConfig`). |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default" | agrees | Daemon boot/rescue keeps starting when config fails at boot; pre-start verification applies only to reload (`Server.reloadConfig`). |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with" | agrees | Daemon boot/rescue keeps starting when config fails at boot; pre-start verification applies only to reload (`Server.reloadConfig`). |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "The two 2026-11-26 and" | agrees | Daemon boot/rescue keeps starting when config fails at boot; pre-start verification applies only to reload (`Server.reloadConfig`). |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-27 | "By default a long-lived" | agrees | Daemon boot/rescue keeps starting when config fails at boot; pre-start verification applies only to reload (`Server.reloadConfig`). |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-12 | "Static policy groups hold" | agrees | Dynamic/static policy-group nf_tables semantics stay untouched; firewall conformance fixtures use in-memory/fake backends. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "All firewall tables referencing" | agrees | Dynamic/static policy-group nf_tables semantics stay untouched; firewall conformance fixtures use in-memory/fake backends. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "Refresh the shared expiry" | agrees | Dynamic/static policy-group nf_tables semantics stay untouched; firewall conformance fixtures use in-memory/fake backends. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-13 cross-table row" | agrees | Dynamic/static policy-group nf_tables semantics stay untouched; firewall conformance fixtures use in-memory/fake backends. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "group entries and remaining" | agrees | Dynamic/static policy-group nf_tables semantics stay untouched; firewall conformance fixtures use in-memory/fake backends. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then" | agrees | Startup and config-apply ordering (interfaces, SSH, routing by RIB distance) stay untouched by pre-start reload verification and conformance harnesses. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols" | agrees | Startup and config-apply ordering (interfaces, SSH, routing by RIB distance) stay untouched by pre-start reload verification and conformance harnesses. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without" | agrees | Startup and config-apply ordering (interfaces, SSH, routing by RIB distance) stay untouched by pre-start reload verification and conformance harnesses. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol" | agrees | Startup and config-apply ordering (interfaces, SSH, routing by RIB distance) stay untouched by pre-start reload verification and conformance harnesses. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "The three ordering decisions" | agrees | Startup and config-apply ordering (interfaces, SSH, routing by RIB distance) stay untouched by pre-start reload verification and conformance harnesses. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the" | agrees | Startup and config-apply ordering (interfaces, SSH, routing by RIB distance) stay untouched by pre-start reload verification and conformance harnesses. |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2026-12-18 | "The IPsec engine (the" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/meta/role.md` | Design decisions | decision of 2026-12-07 | "Follow the RFC, BIRD" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-19 | "is a dependent gate" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-21 | "Every shipped optional feature" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "Every Ze routing plugin" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "rule must declare an" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/provisioning/image-server.md` | Design decisions | decision of 2026-12-22 | "An enabled image server" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Ze CLI commands obtain" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Local CLI DNS configuration" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | decision of 2026-12-16 | "RIB code the reactor" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "Preserve LLGR_STALE on every" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "Toward an IBGP neighbour" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/research/l2tpv2-ze-integration.md` | Design decisions | decision of 2026-12-24 | "The rate of a" | agrees | Subsystem rule stays unchanged; covered by pre-start reload verification (`VerifyPluginConfigMapTransition`) and per-plugin conformance round-trip fixtures. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze starts VPP only" | agrees | VPP startup/control stays untouched; `vpp` and `fib-vpp` reload conformance is exempt under AC-5 and deferred to `spec-vpp-reload-conformance`. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Who starts VPP and" | agrees | VPP startup/control stays untouched; `vpp` and `fib-vpp` reload conformance is exempt under AC-5 and deferred to `spec-vpp-reload-conformance`. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "On a Linux server" | agrees | VPP startup/control stays untouched; `vpp` and `fib-vpp` reload conformance is exempt under AC-5 and deferred to `spec-vpp-reload-conformance`. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Without Ze's own VPP," | agrees | VPP startup/control stays untouched; `vpp` and `fib-vpp` reload conformance is exempt under AC-5 and deferred to `spec-vpp-reload-conformance`. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "A DEB, an RPM" | agrees | VPP startup/control stays untouched; `vpp` and `fib-vpp` reload conformance is exempt under AC-5 and deferred to `spec-vpp-reload-conformance`. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze does not work" | agrees | VPP startup/control stays untouched; `vpp` and `fib-vpp` reload conformance is exempt under AC-5 and deferred to `spec-vpp-reload-conformance`. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "The time between two" | agrees | VPP startup/control stays untouched; `vpp` and `fib-vpp` reload conformance is exempt under AC-5 and deferred to `spec-vpp-reload-conformance`. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "After a withdrawal for" | agrees | VPP startup/control stays untouched; `vpp` and `fib-vpp` reload conformance is exempt under AC-5 and deferred to `spec-vpp-reload-conformance`. |
| `standards/rfc/short/rfc3032.md` | Compliance Checklist | derived governing standard (`rfc3032` via `fib/kernel`, `ldp`, `rsvpte`) | "[RFC3032-2.4.3-1] [MUST] When an IP packet is first labeled, the TTL field of the label stack entry MUST BE set to the value of the IP TTL field. (S2.4.3)" | agrees | Label TTL imposition and MPLS dataplane encodings stay untouched; reload conformance drives only control-plane apply/rollback/restart. |

## Design presentation

### What changes
- `Server.reloadConfig` runs `config.VerifyPluginConfigMapTransition(running, newTree)` right after `reactor.VerifyConfig`, before it restarts held-down plugins or auto-loads new ones, closing the gap where a newly added config root bypassed its `InProcessConfigVerifier` on reload.
- `registry.Registration` gains a reload conformance fixture registration seam, and `internal/component/plugin/all/reload_conformance_test.go` runs apply A, apply B, rollback to A, and restart against every registered plugin with `ConfigRoots`, failing by name if any participant omits a fixture. The two participants the `ze_vpp` gate carries (`vpp`, `fib-vpp`) are exempt by one predicate over `registry.GatedPluginTags` and named in the runner's log, because VPP is post-release; their fixtures are post-release work.

### Before and after
- **Before:** Booting without `traffic` and sending SIGHUP with a candidate that adds `traffic control` with a `tbf` qdisc declaring a class bypassed `verifyTrafficConfig`: `autoLoadForReload` started `traffic` with Stage 2 `OnConfigure` first. New config-owning plugins had no automated apply/rollback/restart conformance test.
- **After:** The same SIGHUP is refused before any plugin starts with the text `ze config validate` prints for that file ("tbf is classless; set the root qdisc rate and remove classes and default-class"), the running config is unchanged, and `TestEveryParticipantRoundTripsApplyRollbackRestart` fails by name if any `ConfigRoots` plugin lacks a fixture and verifies apply, change, rollback and restart parity for every participant.

### Alternatives set aside
- **Calling `VerifyPluginConfigMapTransition` inside `config.LoadConfig` for both start and reload:** Rejected because `LoadConfigForStart` must keep the 2026-11-26 "Ze always starts" service-block exclusion behavior; running the gate in `Server.reloadConfig` keeps reload strict without adding any refusal to `ze start`.
- **Putting the conformance test inside `internal/component/config/transaction/`:** Rejected because `plugin/all` imports `plugin/server` which imports `config/transaction`, so importing `plugin/all` from `config/transaction` creates a Go import cycle. Placing the test in `internal/component/plugin/all/` matches the repository's existing all-plugins tests (`all_test.go`, `registrations_held_test.go`).
- **Writing the `vpp` and `fib-vpp` fixtures in this spec, with no exemption:** Rejected because a VPP fixture is VPP work and its red would hold the first release, which the decision of 2026-11-28 in `docs/research/vpp-deployment-reference.md` forbids. Exempting the two by a predicate over the generated gated-plugin table keeps every other participant owed, and the post-release spec that writes their fixtures deletes the predicate.
- **Maintaining a hand-kept list of participants in the conformance test:** Rejected under `ai/doors/system.md` ("Registration over enumeration"): iterating `registry.All()` guarantees every new `ConfigRoots` participant is caught automatically.

### Documents departed from
None.

### Choices for Thomas
none

## Checklist

### Pre-Spec Verification (before the design is presented)
- [x] Producer evidence re-read for every row
- [x] No code snippets

### Goal Gates (MUST pass)
- [x] AC-1 to AC-5 each proven by a named test
- [x] Wiring Test table complete
- [x] Targeted tests pass in the main checkout: `./le test unit pkg path ./internal/component/plugin/server/`, `./le test unit pkg path ./internal/component/plugin/all/`, and `./le test functional reload`

### TDD
- [x] Tests written
- [x] Tests FAIL (verified red before implementation)
- [x] Tests PASS (verified green on Linux detached worktree across all target packages and promoted `.ci`)
- [x] Functional `.ci` test for end-to-end reload refusal (`test/reload/traffic-tbf-class-refused-when-added-on-reload.ci`)

### Closure
- [x] Owned journal row marked `fixed:` with commit and test evidence (`plan/journal/gate-excludes-part-of-its-population.md` 2026-08-25)

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | ab1b1789a4 |
| Verdict | CURRENT |
| Evidence | `internal/component/plugin/server/reload.go` `reloadConfig` still calls no in-process verifier before `restartDownPluginsForReload` and `autoLoadForReload` |
| Evidence | `cmd/ze/hub/main_reload.go` calls no plugin verifier; only `cmd/ze/hub/api.go` does, for API config sessions |
| Evidence | `internal/component/plugin/registry/registry.go` `Registration` carries no reload conformance fixture, and `internal/component/plugin/all/` holds no round-trip test |

The goal holds and the design fits `main`. Two corrections were made at this check: the gate now sits before the held-down plugin restart as well as before auto-load, since `restartDownPluginsForReload` also starts plugins ahead of the transaction, and AC-3's example moved from the VPP traffic backend to the kernel one, because VPP is post-release and no first-release proof may rest on it.

---

## Implementation Summary

### What Was Implemented
- Pre-start reload verification gate in `Server.reloadConfig` (`internal/component/plugin/server/reload.go`): calls `config.VerifyPluginConfigMapTransition(previous, newTree)` after `s.reactor.VerifyConfig` and before `restartDownPluginsForReload` and `autoLoadForReload`, calling `raiseReloadRefused` under `CodeDoctorConfigReloadRefused` and returning the refusal without starting plugins or mutating running state; `LoadConfigForStart` (`internal/component/config/loader.go`) stays untouched (`a9c6c3fbd3`, `b7de2f9763`).
- Reload conformance registration seam in `internal/component/plugin/registry/reload_conformance.go` (`ReloadConformanceFixture`, `RegisterReloadConformance`, `ReloadConformanceFor`, `Snapshot`/`Restore` cloning, `seal_test.go`) and all-participant round-trip runner in `internal/component/plugin/all/reload_conformance_test.go` (`isVPPGatedParticipant`, `collectConformanceParticipants`, `TestEveryParticipantRoundTripsApplyRollbackRestart`, `TestConformanceTestFailsNamingUnregisteredParticipant`, `TestConformanceExemptsOnlyVPPGatedParticipants`) (`a9c6c3fbd3`).
- Registered `ReloadConformance` fixtures across all 77 compiled-in non-VPP `ConfigRoots` participants (`register_reload_conformance.go`), plus package state-observation helpers and promoted functional test `test/reload/traffic-tbf-class-refused-when-added-on-reload.ci` (`a9c6c3fbd3`, `7ce43ae8ae`, `78169ae3bd`, `683e7fd2bd`).

### Bugs Found/Fixed
- `internal/plugins/fib/kernel/register.go` (`runFIBKernelPluginObserved`, `fibkernel.go`): live reload of `fib kernel` (`flush-on-stop`, `sweep-delay`) now applies and rolls back via journaled live handlers (`TestEveryParticipantRoundTripsApplyRollbackRestart`).
- `internal/plugins/kernel/kernel.go` (`routeObserver.applyConfiguredTables`): waits for removed table followers and cleans residual entries when configured tables are removed (`TestEveryParticipantRoundTripsApplyRollbackRestart`).
- `internal/component/bgp/plugins/gr` (`7ce43ae8ae`): declared committed graceful-restart capabilities in conformance observer.
- `internal/component/iface` (`78169ae3bd`): served state and engine RPCs on conformance `DirectBridge`.
- `internal/component/plugin/server/reload.go` (`b7de2f9763`): raised `doctor-config-reload-refused` event via `raiseReloadRefused` on pre-start verify refusal.

### Documentation Updates
- `docs/architecture/config/transaction-protocol.md` (Section 5 pre-start verification before plugin load/unload)
- `docs/architecture/plugin/plugin-system.md` (`ReloadConformance` row in Optional metadata table)
- `docs/architecture/api/process-protocol.md` (Pre-start candidate verification on reload)
- `docs/guide/config-reload.md` (`## Error Handling` pre-start `VerifyPluginConfigMapTransition` refusal and `doctor-config-reload-refused`, anchored to `internal/component/plugin/server/reload.go -- Server.reloadConfig` and `internal/component/config/plugin_verify.go -- VerifyPluginConfigMapTransition`)
- `docs/guide/health-checks.md` and `docs/architecture/doctor-and-health-checks.md` (`doctor-config-reload-refused` updated to include pre-start in-process plugin verification)
- `plan/journal/gate-excludes-part-of-its-population.md` (2026-08-25 `Server.ReloadConfig` row marked `fixed:`)
- `website/changes/fragments/single-owner-reload-reconcile-1-tx-conformance.md` (news fragment created with `checked: website/compare/nos/architecture.md, website/compare/nos/products.md, website/faq/faq.md`)
- Wiki sync: `docs/guide/config-reload.md` and `docs/guide/health-checks.md` queue for the next wiki sync (sandbox blocked direct `../wiki` stat; owed `./le doc pages list spec single-owner-reload-reconcile-1-tx-conformance` outside sandbox).
- `./le doc check all`: ran prior to `docs/guide/` edits (`3247` digest anchors OK); owed post-edit outside sandbox to confirm updated `docs/guide/config-reload.md` anchors cleanly.

### Deviations from Plan
- Original spec predated `Deliverables Checklist` and `Security Review Checklist` in `TEMPLATE.md`; Deliverables review verified directly against `Task`, `Acceptance Criteria`, `Wiring Test`, `TDD Test Plan`, and `Subsystems changed`, and Security review checked input validation, error/secret leakage, lock/concurrency safety, resource cleanup, and build/test gate isolation.
- AC-1's registered-fixture seam used sibling helper `registry.RegisterReloadConformance` (`internal/component/plugin/registry/reload_conformance.go`) alongside `Registration.ReloadConformance` so packages keep conformance fixtures in separate `register_reload_conformance.go` files without enlarging `Registration` init blocks.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | - | - | - | - |

## Implementation Audit

Note: this spec predated `Deliverables Checklist` and `Security Review Checklist` in `plan/templates/TEMPLATE.md`, so deliverables and security parity were verified against `Task`, `Acceptance Criteria`, `Wiring Test`, `TDD Test Plan`, `Subsystems changed`, and the security checklist below.

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Pre-start `config.VerifyPluginConfigMapTransition(previous, newTree)` in `Server.reloadConfig` before `restartDownPluginsForReload` and `autoLoadForReload` | Done | `internal/component/plugin/server/reload.go` (`Server.reloadConfig`, `raiseReloadRefused`) | Calls `raiseReloadRefused` and returns joined error |
| Keep `LoadConfigForStart` untouched ("Ze always starts") | Done | `internal/component/config/loader.go` (`LoadConfigForStart`) | Verified unmodified (`TestReloadConfigVerifiesNewlyAddedRootBeforeAutoLoad`) |
| Conformance fixture seam in `internal/component/plugin/registry/` | Done | `internal/component/plugin/registry/reload_conformance.go` (`ReloadConformanceFixture`, `RegisterReloadConformance`, `ReloadConformanceFor`) | Includes `Snapshot`/`Restore` cloning |
| Registered-population conformance runner iterating `registry.All()` | Done | `internal/component/plugin/all/reload_conformance_test.go` (`TestEveryParticipantRoundTripsApplyRollbackRestart`) | Drives Apply A -> Apply B -> Rollback A -> Restart A for all 77 non-VPP `ConfigRoots` plugins |
| Predicate-derived `ze_vpp` exemption over `registry.GatedPluginTags` | Done | `internal/component/plugin/all/reload_conformance_test.go` (`isVPPGatedParticipant`, `TestConformanceExemptsOnlyVPPGatedParticipants`) | Exempts `vpp` and `fib-vpp` only |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestEveryParticipantRoundTripsApplyRollbackRestart`, `TestConformanceTestFailsNamingUnregisteredParticipant` | `internal/component/plugin/all/reload_conformance_test.go` (PASS Linux 4.155s) |
| AC-2 | Done | `TestEveryParticipantRoundTripsApplyRollbackRestart` | 77 compiled-in non-VPP `ConfigRoots` participants pass (PASS Linux 4.155s) |
| AC-3 | Done | `TestReloadConfigVerifiesNewlyAddedRootBeforeAutoLoad`, `test/reload/traffic-tbf-class-refused-when-added-on-reload.ci` | `Server.reloadConfig` raises `doctor-config-reload-refused` and returns exact `ze config validate` error |
| AC-4 | Done | `TestReloadConfigVerifiesNewlyAddedRootBeforeAutoLoad` (`internal/component/plugin/server/reload_test.go`) | `LoadConfigForStart` untouched; Linux PASS 4.307s |
| AC-5 | Done | `TestConformanceExemptsOnlyVPPGatedParticipants` (`internal/component/plugin/all/reload_conformance_test.go`) | Verified exempt set equals `{vpp, fib-vpp}` from `registry.GatedPluginTags` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestEveryParticipantRoundTripsApplyRollbackRestart` | Done | `internal/component/plugin/all/reload_conformance_test.go` | Linux PASS (4.155s) |
| `TestConformanceTestFailsNamingUnregisteredParticipant` | Done | `internal/component/plugin/all/reload_conformance_test.go` | Linux PASS |
| `TestConformanceExemptsOnlyVPPGatedParticipants` | Done | `internal/component/plugin/all/reload_conformance_test.go` | Linux PASS |
| `TestReloadConfigVerifiesNewlyAddedRootBeforeAutoLoad` + `TestRefusedReloadRaisesEvent` | Done | `internal/component/plugin/server/reload_test.go` | Linux PASS (4.307s); full pkg `plugin/server` PASS (355.241s) |
| `test/reload/traffic-tbf-class-refused-when-added-on-reload.ci` | Done | `test/reload/traffic-tbf-class-refused-when-added-on-reload.ci` | Linux PASS (1.3s); stress-repro 80/80 clean |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/plugin/server/` (`reload.go`, `reload_test.go`) | Done | `a9c6c3fbd3`, `b7de2f9763` |
| `internal/component/plugin/registry/` (`reload_conformance.go`, `registry.go`, `seal_test.go`) | Done | `a9c6c3fbd3` |
| `internal/component/plugin/all/reload_conformance_test.go` | Done | `a9c6c3fbd3` |
| All 77 non-VPP participant packages under `internal/component/` and `internal/plugins/` | Done | `a9c6c3fbd3`, `7ce43ae8ae`, `78169ae3bd` |
| `test/reload/traffic-tbf-class-refused-when-added-on-reload.ci` | Done | `683e7fd2bd` |

### Audit Summary
- **Total items:** 19
- **Done:** 19
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (conformance seam uses sibling `registry.RegisterReloadConformance` helper beside `Registration.ReloadConformance`; functionally equivalent)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Pre-start verification of newly added roots on reload (`AC-3`, `AC-4`) | Unit + Functional `.ci` + Stress | `TestReloadConfigVerifiesNewlyAddedRootBeforeAutoLoad` & `TestRefusedReloadRaisesEvent` PASS (4.307s); `./le test bgp reload --pattern traffic-tbf-class-refused-when-added-on-reload` PASS 1/1 (1.3s); `./le test stress-repro` 80/80 clean |
| All compiled-in non-VPP `ConfigRoots` plugins round-trip apply/change/rollback/restart (`AC-1`, `AC-2`, `AC-5`) | Conformance Unit Suite | `./le test unit pkg path ./internal/component/plugin/all/ run "TestEveryParticipantRoundTripsApplyRollbackRestart\|TestConformance\|TestCompiledModules"` PASS (4.155s, 77 participants + 2 `ze_vpp` exemptions); `./le test unit pkg path ./internal/plugins/fib/kernel/` PASS (59.921s); `./le test unit pkg path ./internal/plugins/kernel/` PASS (17.486s) |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/single-owner-reload-reconcile-1-tx-conformance-866cf3d0-3c39-4a08-998f-9ce07908a2ab.md` |
| `./le spec review check` | `review_gate: OK (96 code files, clean, hashes match tmp/review/single-owner-reload-reconcile-1-tx-conformance-866cf3d0-3c39-4a08-998f-9ce07908a2ab.md)` |
| Rounds | 1 (inline `/ze-close` pass covering code, security, style, and design-documents; subagents prohibited per caller brief) |
| Reviewer lenses used | `ze-review`, `ze-review-spec`, `security` (input/refusal, concurrency/lock order, leak check), `ze-go-style`, `design-documents` |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none (1 NOTE: `registry.Register` does not validate inline `Registration.ReloadConformance` for nil `Trees`/`NewHarness`, whereas `RegisterReloadConformance` validates them and all 77 callers use `RegisterReloadConformance`) | - | - | `internal/component/plugin/registry/registry.go` (`Register`) | Note only (no product defect) |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| Core conformance & gate files | Yes | `ls -1` returned `internal/component/plugin/all/reload_conformance_test.go`, `internal/component/plugin/registry/reload_conformance.go`, `internal/component/plugin/server/reload.go`, `test/reload/traffic-tbf-class-refused-when-added-on-reload.ci`, `website/changes/fragments/single-owner-reload-reconcile-1-tx-conformance.md` |
| Conformance fixture registrations | Yes | `ls -1 .../register_reload_conformance.go` returned count `77` matching all compiled-in non-VPP `ConfigRoots` plugins |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Runner walks `registry.All()` and fails on unregistered `ConfigRoots` plugin | `rg -n` confirmed `TestEveryParticipantRoundTripsApplyRollbackRestart` and `TestConformanceTestFailsNamingUnregisteredParticipant` in `internal/component/plugin/all/reload_conformance_test.go`; Linux run PASS (4.155s) |
| AC-2 | 77 participants pass Apply A -> B -> Rollback A -> Restart A parity | `TestEveryParticipantRoundTripsApplyRollbackRestart` PASS on Linux (4.155s); `fib/kernel` PASS (59.921s); `kernel` PASS (17.486s) |
| AC-3 | `Server.reloadConfig` runs `VerifyPluginConfigMapTransition` before plugin restart/autoload and raises `doctor-config-reload-refused` | `rg -n` confirmed `VerifyPluginConfigMapTransition` and `raiseReloadRefused` execute ahead of `restartDownPluginsForReload` and `autoLoadForReload` in `Server.reloadConfig` (`internal/component/plugin/server/reload.go`); promoted `.ci` PASS (1.3s, 80/80 stress-repro) |
| AC-4 | `LoadConfigForStart` unchanged; `ze start` keeps exclusion behavior | `TestReloadConfigVerifiesNewlyAddedRootBeforeAutoLoad` PASS on Linux (4.307s); `internal/component/config/loader.go` (`LoadConfigForStart`) untouched |
| AC-5 | Exempt set derives strictly from `registry.GatedPluginTags` carrying `ze_vpp` | `rg -n` confirmed `isVPPGatedParticipant` and `TestConformanceExemptsOnlyVPPGatedParticipants` in `internal/component/plugin/all/reload_conformance_test.go`; Linux run PASS |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| SIGHUP / `ze signal reload` adding invalid `traffic` root (`tbf` with class) | `test/reload/traffic-tbf-class-refused-when-added-on-reload.ci` | Yes: promotes reload refusal check with `option=needs-linux`; Linux run PASS 1/1 (1.3s), stress-repro 80/80 clean |
| `registry.All()` participant conformance suite | N/A (Go all-plugins suite `internal/component/plugin/all/reload_conformance_test.go`) | Yes: compiled-in registry walk verified on Linux (4.155s, 77 participants) and `./le plugin registration-sites check` (1091 packages read, 150 sites accepted) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Only `Server.reloadConfig` lacked `VerifyPluginConfigMapTransition` for CLI/SIGHUP reloads (`TestReloadConfigVerifiesNewlyAddedRootBeforeAutoLoad` red before `a9c6c3fbd3`, green after) |
| A-2 | confirmed | All 77 non-VPP participants' in-process verifiers ran offline in `TestEveryParticipantRoundTripsApplyRollbackRestart` with zero side-effect errors |
| A-3 | confirmed | `traffic-tbf-class-refused-when-added-on-reload.ci` and `internal/plugins/traffic/netlink/verify_linux.go` (`verifyDesired`) confirmed the kernel traffic verifier triggers the exact refusal |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/guide/config-reload.md` pre-start `VerifyPluginConfigMapTransition` & `doctor-config-reload-refused` | Anchored to `internal/component/plugin/server/reload.go -- Server.reloadConfig` (`rg -n` confirmed) and `internal/component/config/plugin_verify.go -- VerifyPluginConfigMapTransition` | Yes (anchors verified against source symbols; `./le doc check all` owed outside sandbox) |
| `docs/guide/health-checks.md` & `docs/architecture/doctor-and-health-checks.md` `doctor-config-reload-refused` | Matches `Server.reloadConfig` (`raiseReloadRefused`) calling `VerifyPluginConfigMapTransition` | Yes |
| `docs/architecture/config/transaction-protocol.md`, `plugin-system.md`, `process-protocol.md` | Match `Server.reloadConfig` (`reload.go`) and `ReloadConformanceFixture` (`registry/reload_conformance.go`) | Yes |
| `plan/journal/gate-excludes-part-of-its-population.md` (2026-08-25) | `fixed:` row cites `a9c6c3fbd3`, `b7de2f9763`, `683e7fd2bd` and exact symbols | Yes |
