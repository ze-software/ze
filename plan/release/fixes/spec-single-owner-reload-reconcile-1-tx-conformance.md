# Spec: single-owner-reload-reconcile-1-tx-conformance

| Field | Value |
|-------|-------|
| Status | design |
| Scope | config |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | A reload that adds a new config root bypasses its owner's in-process verifier before starting the plugin, and no conformance test forces every config-apply participant to round-trip apply, change, rollback and restart against one owner record. |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent umbrella: `plan/release/fixes/spec-single-owner-reload-reconcile.md` (Family S3, part 2 of 3).

## Task

**Root cause.** Two reload-wide invariants remain unguarded at HEAD:

1. `Server.reloadConfig` (`internal/component/plugin/server/reload.go`) starts plugins before any in-process verifier has judged the candidate: it restarts held-down plugins (`restartDownPluginsForReload`) and then calls `autoLoadForReload`, both before `runTxCoordinator`. When a reload adds a config root whose plugin was not running at boot (such as `traffic`), the newly auto-loaded plugin starts with Stage 2 `OnConfigure` before any `InProcessConfigVerifier` or transaction `OnConfigVerify` runs, so an unsupported configuration can mutate the dataplane or pass without running the verifier that `ze config validate` and editor commit run (`config.VerifyPluginConfigMapTransition`).
2. No registered conformance suite iterates every reload participant declared in `registry.All()` to prove that apply A, apply B, rollback to A and restart produce the same observed state as a fresh apply of each tree. A new config-owning plugin can register without proving round-trip parity.

**Goal.**

1. Run `config.VerifyPluginConfigMapTransition(running, newTree)` in `Server.reloadConfig` before it starts any plugin (before `restartDownPluginsForReload` and `autoLoadForReload`), refusing invalid newly added roots on reload without changing `LoadConfigForStart` (preserving the 2026-11-26 "Ze always starts" rule).
2. Add a conformance fixture registration on `registry.Registration` (or a sibling registration seam in `internal/component/plugin/registry`) and a conformance test in `internal/component/plugin/all/reload_conformance_test.go` (`TestEveryParticipantRoundTripsApplyRollbackRestart`) that iterates every registered plugin declaring `ConfigRoots`. Any participant declaring no fixture fails the test by name; every participant declaring a fixture is driven through apply A, apply B, rollback to A, and restart, asserting observed state equals a fresh apply of the expected tree at every step.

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

Verified at the producers on 2026-11-26, and again at HEAD on 2026-12-07.

**Source files read:**
- [ ] `internal/component/plugin/server/reload.go` - `reloadConfig` runs `prepareConfig`, diffs `running` against the candidate, then `ExtractBusConfigFromMap`, `RefuseChangedEndpointRIBTo` and `reactor.VerifyConfig`; it then restarts held-down plugins (`restartDownPluginsForReload`) and auto-loads plugins for added roots (`autoLoadForReload`) before `runTxCoordinator`. Nothing on that path calls `config.VerifyPluginConfigMapTransition(running, newTree)`.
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
- Every registered plugin with `ConfigRoots` declares a reload conformance fixture (or explicit harness factory) exercised by `TestEveryParticipantRoundTripsApplyRollbackRestart` in `internal/component/plugin/all/reload_conformance_test.go`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| In-process plugin config verifier | `internal/component/config/plugin_verify.go` `VerifyPluginConfigMapTransition`, `JoinPluginConfigVerifyErrors` | Runs every registered plugin's `InProcessConfigVerifier` over candidate and deleted roots without needing a live plugin process; called by `ze config validate`, `ValidateSemantics`, and `cmd/ze/hub/api.go` | Extends: `Server.reloadConfig` calls `VerifyPluginConfigMapTransition(running, newTree)` before it starts any plugin, closing the reload gap for newly added roots |
| Reload coordinator, held-down restart and auto-load | `internal/component/plugin/server/reload.go` `Server.reloadConfig`, `restartDownPluginsForReload`, `autoLoadForReload` | Diffs running vs candidate, verifies reactor and bus config, restarts held-down plugins, auto-loads plugins for newly added roots, then runs `TxCoordinator` | Extends: adds the in-process verifier gate right after `reactor.VerifyConfig`, ahead of the first plugin start |
| Plugin registration | `internal/component/plugin/registry/registry.go` `Registration` (`ConfigRoots`, `ConfigReads`, `InProcessConfigVerifier`) | Declares every compiled-in config-owning plugin; iterated by tests in `internal/component/plugin/all/` | Extends: adds a `ReloadConformance` fixture registration seam so every config-owning participant is discovered by registration without a hand-kept list |
| Config transaction coordinator and SDK tx gate | `internal/component/config/transaction/orchestrator.go` `TxCoordinator`; `pkg/plugin/sdk/config_tx_gate.go` `configTxGate` | Drives verify, apply, commit and rollback events over live participants | Does not replace: the conformance harness drives each participant through its existing config lifecycle (configure, verify, apply, rollback, restart) |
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
4. In `TestEveryParticipantRoundTripsApplyRollbackRestart`, the test walks `registry.All()` for every registration with non-empty `ConfigRoots`.
5. If a participant has no registered conformance fixture, the test fails naming that plugin.
6. For each participant with a fixture, the harness runs: fresh apply of tree A (recording baseline state A), fresh apply of tree B (recording baseline state B), then on one instance: apply A -> assert state equals baseline A -> apply B -> assert state equals baseline B -> rollback to A -> assert state equals baseline A -> restart fresh instance with tree A -> assert state equals baseline A. The runner refuses a fixture whose baselines A and B are equal or empty, so no fixture passes by observing nothing.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `plugin/server` -> `config` | Calls `config.VerifyPluginConfigMapTransition(running, newTree)` (import already exists in `reload.go`) | Yes, existing import |
| `plugin/all` test -> `plugin/registry` | Reads `registry.All()` and each participant's registered conformance fixture | Yes, same pattern as `all_test.go` |

### Changed-Wire Census

No wire format, RPC message, EventBus event, YANG leaf, or persisted state format changes in this spec.

**Search evidence:** `internal/component/plugin/server/reload.go` calls the existing in-process `config.VerifyPluginConfigMapTransition`; `internal/component/plugin/registry/registry.go` adds a Go-only test fixture registration hook that never crosses `pkg/plugin/rpc` or Stage 1 declarations; `internal/component/plugin/all/reload_conformance_test.go` is test-only.

### Integration Points
- `internal/component/plugin/server/reload.go`: pre-start verification gate.
- `internal/component/plugin/registry/registry.go`: `ReloadConformance` fixture type and registration helper (keeps `pkg/plugin/rpc` untouched and generic).
- `internal/component/plugin/all/reload_conformance_test.go`: registered population conformance test (avoids the `plugin/all -> config/transaction` import cycle).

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
| A-1 | No reload door runs the in-process verifiers before `Server.reloadConfig` today | `cmd/ze/hub/main_reload.go` calls none; only `cmd/ze/hub/api.go` calls `VerifyPluginConfigContentTransition`, for API config sessions | An API commit runs the verifiers twice; harmless, since they are side-effect-free, and the reload gate stays needed for SIGHUP and `request reload` | `TestReloadConfigVerifiesNewlyAddedRootBeforeAutoLoad` red before the change | unvalidated |
| A-2 | Every `InProcessConfigVerifier` is side-effect-free and needs no running plugin | `docs/architecture/config/yang-config-design.md`; `ze config validate` already runs them offline | A verifier with a side effect would now run on every reload | Review of each registration's verifier at implementation | unvalidated |
| A-3 | YANG does not already refuse a class under a `tbf` qdisc, so the kernel traffic verifier is what refuses the AC-3 candidate | `verify_linux.go` `verifyDesired` and `translate_linux.go` carry the refusal; `test/parse/dataplane-kernel-defaults-accepted.ci` writes `tbf` with `rate` only | AC-3 would prove the YANG walk, not the verifier gate | Run `ze config validate` on the AC-3 candidate before writing the `.ci`; if YANG refuses it, use another verifier-only refusal of the kernel backend (a `tbf` rate above the one-second queue limit) | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation |
|----|------|--------------|------------|
| R-1 | A fixture asserts nothing, so a participant passes the round trip vacuously | Baseline A equals baseline B, or either is empty | The runner refuses equal or empty baselines and names the plugin |
| R-2 | The participant population is large, and a plugin whose state lives in the kernel needs a harness that observes it | Phase 3 stalls on kernel-backed plugins | The fixture observes the state the plugin's backend interface records (its fake or in-memory backend), the same seam its own unit tests use; a plugin with no such seam gains one in its own package |
| R-3 | Placing the gate after the held-down restart would still start a plugin before verification | A held-down plugin restarts on a refused reload | The gate sits immediately after `reactor.VerifyConfig`, before both start paths; `TestReloadConfigVerifiesNewlyAddedRootBeforeAutoLoad` asserts no plugin start |

## Wiring Test (MANDATORY -- NOT deferrable)
| Entry Point | -> | Feature Code | Test |
|-------------|----|--------------|------|
| `Server.ReloadConfig` adding a root whose plugin is not running yet | -> | `config.VerifyPluginConfigMapTransition(running, newTree)` before any plugin start | `TestReloadConfigVerifiesNewlyAddedRootBeforeAutoLoad` (`internal/component/plugin/server/reload_test.go`) |
| `registry.All()` walk over all `ConfigRoots` participants | -> | registered conformance fixture round-trip runner | `TestEveryParticipantRoundTripsApplyRollbackRestart` (`internal/component/plugin/all/reload_conformance_test.go`) |

## Acceptance Criteria
| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A plugin registers with non-empty `ConfigRoots` and declares no reload conformance fixture | `TestEveryParticipantRoundTripsApplyRollbackRestart` fails and reports the missing plugin's registered name | Registered plugins with empty `ConfigRoots` (read-only `ConfigReads` or config-free plugins) remain permitted without a reload conformance fixture because they own no config root |
| AC-2 | Every registered plugin declaring `ConfigRoots` runs through: apply A, apply B, rollback to A, restart with A | Observed state after each step equals the state produced by a fresh apply of the expected tree, and baselines A and B differ | None; every compiled-in plugin declaring non-empty `ConfigRoots` must pass apply, change, rollback, and restart parity with zero skipped participants |
| AC-3 | A daemon running without a `traffic` block receives a SIGHUP/reload whose candidate adds `traffic control` on the default kernel backend with a `tbf` qdisc that also declares a class | `Server.ReloadConfig` returns the same refusal `ze config validate` prints for that candidate (the kernel traffic verifier's "tbf is classless; set the root qdisc rate and remove classes and default-class"), raises `CodeDoctorConfigReloadRefused`, keeps the active running configuration intact, and starts no plugin | Valid newly added config roots that pass `VerifyPluginConfigMapTransition` remain permitted to auto-load and apply on reload; external-plugin declaration changes remain refused by `RefuseChangedDeclarations` |
| AC-4 | `ze start` boots with an invalid service block (`LoadConfigForStart`) | `ze start` boots the daemon with the remaining healthy services, excludes the invalid service block under its doctor code per the 2026-11-26 "Ze always starts" ruling, and runs the new pre-start verifier gate only on reload (never on `LoadConfigForStart`) | Healthy service blocks in the startup config remain started and served while the invalid service block stays excluded and reported by `ze doctor`, because `ze start` must bring up networking |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestEveryParticipantRoundTripsApplyRollbackRestart` | `internal/component/plugin/all/reload_conformance_test.go` | AC-1, AC-2 | |
| `TestConformanceTestFailsNamingUnregisteredParticipant` | `internal/component/plugin/all/reload_conformance_test.go` | AC-1 | |
| `TestReloadConfigVerifiesNewlyAddedRootBeforeAutoLoad` | `internal/component/plugin/server/reload_test.go` | AC-3, AC-4 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| none | N/A | N/A | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `traffic-tbf-class-refused-when-added-on-reload` | `test/reload/traffic-tbf-class-refused-when-added-on-reload.ci` (`option=needs-linux`: the kernel traffic verifier registers on Linux only) | Daemon boots with no `traffic` block, SIGHUP adds `traffic control` with a `tbf` qdisc that declares a class, the reload is refused with the text `ze config validate` prints for the same file, and the running config is unchanged (AC-3) | |

### Interop Tests (Scope: config)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N/A | - | - | Config reload verification and in-process participant conformance only; no protocol wire change | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add the `ReloadConformance` fixture registration seam in `internal/component/plugin/registry/` and `TestEveryParticipantRoundTripsApplyRollbackRestart` in `internal/component/plugin/all/reload_conformance_test.go` (red for every participant lacking a fixture), plus `TestReloadConfigVerifiesNewlyAddedRootBeforeAutoLoad` (red before the pre-start check).
2. **Phase: Pre-start reload verification** -- call `config.VerifyPluginConfigMapTransition(running, newTree)` in `Server.reloadConfig` right after `reactor.VerifyConfig`, joining and returning any refusal; add `test/reload/traffic-tbf-class-refused-when-added-on-reload.ci`.
3. **Phase: Participant fixtures** -- register a conformance fixture for every compiled-in plugin declaring `ConfigRoots` so `TestEveryParticipantRoundTripsApplyRollbackRestart` turns green across the full registry under all feature tags.

## Files to Modify
- `internal/component/plugin/server/reload.go`
- `internal/component/plugin/server/reload_test.go`
- `internal/component/plugin/registry/registry.go`
- Participant `register.go` (or sibling `conformance_fixture.go` files) for compiled-in plugins declaring `ConfigRoots`

## Files to Create
- `internal/component/plugin/all/reload_conformance_test.go`
- `test/reload/traffic-tbf-class-refused-when-added-on-reload.ci`

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| gate-excludes-part-of-its-population | 2026-08-25 | `Server.ReloadConfig` verifies no plugin for a root the reload adds |

## Work Not Done

Sibling children of `plan/release/fixes/spec-single-owner-reload-reconcile.md` carry the remaining reload/reconcile work behind their own subsystem doors:
- `plan/release/fixes/spec-single-owner-reload-reconcile-2-iface-reconcile.md` (iface owed-apply guard, VPP learned-address proof, carrier resync epoch, DHCPv6 `IFLA_CARRIER_CHANGES`)
- `plan/post-release/features/spec-single-owner-reload-reconcile-3-firewall-nft-ownership.md` (nftables `NFTA_TABLE_USERDATA` ownership marker and restart reclaim)
- `plan/release/fixes/spec-single-owner-reload-reconcile-4-web-form-atomic-save.md` (atomic web form save in `EditorManager.ApplyFormEdits` and `cli.Editor`)
- `plan/post-release/features/spec-single-owner-reload-reconcile-5-isis-identity-purge.md` (IS-IS old-SystemID LSP purge on `SystemID` change)

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "A config change is a transaction of stream events (verify, apply, rollback) that each plugin answers for its own roots (`docs/architecture/config/transaction-protocol.md`)." | agrees | `Server.reloadConfig` runs `config.VerifyPluginConfigMapTransition` before it starts any plugin, so newly added roots are verified first, and `reload_conformance_test.go` verifies apply/rollback/restart for every registered `ConfigRoots` participant. |
| `ai/doors/config-yang.md` | Traps | a section this design relies on | "A root that a reload adds has no running participant." | agrees | This is the trap the spec closes: the in-process verifier needs no running participant, so it judges the added root before its plugin starts. |
| `docs/architecture/api/process-protocol.md` | Config Reload Protocol | the `// Design:` page of `internal/component/plugin/server/reload.go`; anchored to `reload.go`, `registry.go` | "If any plugin rejects, the reload is aborted." | agrees | Pre-start verification aborts the reload before starting any newly added plugin or mutating running state; wire RPC framing is unchanged. |
| `docs/architecture/config/apply-ordering.md` | Registry fixtures | anchored to `internal/component/plugin/server/reload.go` | "Tests that register operation decomposers, constraint rules or settlement rules save `SnapshotOperationRegistry` before registering fixtures and restore it in `t.Cleanup`." | agrees | The conformance suite runs against the sealed `registry.All()` set and isolates any registry-mutating tests with `registry.Snapshot()` / `Restore()`. |
| `docs/architecture/config/transaction-protocol.md` | 5. Plugin Load/Unload During Reload | anchored to `internal/component/plugin/server/reload.go`, `internal/component/plugin/registry/registry.go` | "When a config change adds or removes config roots, plugins must be loaded or stopped. This happens outside the transaction, not inside it." | agrees | Verification of newly added config roots runs before the load, preventing an invalid newly added root from starting a plugin outside the transaction. |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | anchored to `internal/component/plugin/server/reload.go`, `internal/component/plugin/registry/registry.go` | "Registration happens only during package initialization. Go runs every `init()` before `main`, and `main` in `cmd/ze` calls `registry.Seal` before it dispatches any command, so a later `registry.Register` changes nothing and returns an error wrapping `registry.ErrRegistrySealed` that names the plugin." | agrees | Conformance fixtures are registered in `init()` (or on `registry.Registration`) before `registry.Seal`, obeying the seal guard and `TestEveryRegistryWriterIsGuardedOrASeam`. |
| `ai/doors/plugin-infra.md` | Boundaries | the door covering `plugin/server`, `plugin/registry`, `plugin/all` | "The engine never enumerates plugins." | agrees | Both `VerifyPluginConfigMapTransition` and `TestEveryParticipantRoundTripsApplyRollbackRestart` iterate registrations dynamically rather than naming plugins. |
| `ai/doors/le-tooling.md` | Boundaries | the door covering `test/reload/traffic-tbf-class-refused-when-added-on-reload.ci` | "A `.ci` that needs a Linux kernel feature carries `option=needs-linux`" | agrees | The new `.ci` carries `option=needs-linux` because the kernel traffic verifier it relies on registers on Linux only. |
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
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path" | agrees | No command or pipe is added. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the" | agrees | No pipe operation is added or overridden. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is enabled" | agrees | Restart-marker handling is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a list holding a single object renders vertically as key-value rows" | agrees | Answer rendering is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "BGP peer `capabilities` and `statistics` views" | agrees | No BGP view is added. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "Interface admin state (`up`/`down`), MTU, MAC" | agrees | No interface command is added. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason" | agrees | BGP route-refusal records are untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge" | agrees | The printer is untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into" | agrees | The printer is untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is" | agrees | Editor validation hints are untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares" | agrees | The parser's refusal of a deactivated entry sharing a key runs before reload, unchanged. |

## Design presentation

### What changes
- `Server.reloadConfig` runs `config.VerifyPluginConfigMapTransition(running, newTree)` right after `reactor.VerifyConfig`, before it restarts held-down plugins or auto-loads new ones, closing the gap where a newly added config root bypassed its `InProcessConfigVerifier` on reload.
- `registry.Registration` gains a reload conformance fixture registration seam, and `internal/component/plugin/all/reload_conformance_test.go` runs apply A, apply B, rollback to A, and restart against every registered plugin with `ConfigRoots`, failing by name if any participant omits a fixture.

### Before and after
- **Before:** Booting without `traffic` and sending SIGHUP with a candidate that adds `traffic control` with a `tbf` qdisc declaring a class bypassed `verifyTrafficConfig`: `autoLoadForReload` started `traffic` with Stage 2 `OnConfigure` first. New config-owning plugins had no automated apply/rollback/restart conformance test.
- **After:** The same SIGHUP is refused before any plugin starts with the text `ze config validate` prints for that file ("tbf is classless; set the root qdisc rate and remove classes and default-class"), the running config is unchanged, and `TestEveryParticipantRoundTripsApplyRollbackRestart` fails by name if any `ConfigRoots` plugin lacks a fixture and verifies apply, change, rollback and restart parity for every participant.

### Alternatives set aside
- **Calling `VerifyPluginConfigMapTransition` inside `config.LoadConfig` for both start and reload:** Rejected because `LoadConfigForStart` must keep the 2026-11-26 "Ze always starts" service-block exclusion behavior; running the gate in `Server.reloadConfig` keeps reload strict without adding any refusal to `ze start`.
- **Putting the conformance test inside `internal/component/config/transaction/`:** Rejected because `plugin/all` imports `plugin/server` which imports `config/transaction`, so importing `plugin/all` from `config/transaction` creates a Go import cycle. Placing the test in `internal/component/plugin/all/` matches the repository's existing all-plugins tests (`all_test.go`, `registrations_held_test.go`).
- **Maintaining a hand-kept list of participants in the conformance test:** Rejected under `ai/doors/system.md` ("Registration over enumeration"): iterating `registry.All()` guarantees every new `ConfigRoots` participant is caught automatically.

### Documents departed from
None.

### Choices for Thomas
none

## Review Gate

- [ ] `/ze-review` passed on diff
- [ ] `/ze-review-spec` confirmed all acceptance criteria and files

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Producer evidence re-read for every row
- [ ] No code snippets

### Goal Gates (MUST pass)
- [ ] AC-1 to AC-4 each proven by a named test
- [ ] Wiring Test table complete
- [ ] Targeted tests pass in the main checkout: `./le test unit pkg path ./internal/component/plugin/server/`, `./le test unit pkg path ./internal/component/plugin/all/`, and `./le test functional reload`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` test for end-to-end reload refusal

### Closure
- [ ] Owned journal row marked `fixed:` with commit and test evidence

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
