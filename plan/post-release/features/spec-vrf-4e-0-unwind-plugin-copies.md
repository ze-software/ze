# Spec: Unwind Option A Per-VRF Plugin-Copy Plumbing (4e-0)

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | daemon |
| Release reason | Post-release VRF support (Option B2): unwind the six early Option A per-VRF plugin-copy commits from the plugin host and config transaction layer before building the single-process VRF foundation |
| RFC gaps | - |
| Depends | - |
| Phase | 4e-0 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-25 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

On 2026-12-25 Thomas Mangin reversed the 2026-12-21 per-VRF plugin-copy choice (Option A, `spec-vrf-4e-1-plugin-by-instance.md`) in favor of Option B2 (`plan/records/ruling-vrf-single-process-protocols.md`): every Ze built-in routing plugin runs as one VRF-aware process across all configured network instances, and unmodified external programs or ExaBGP scripts run in a named VRF through a uniquely named `bus { endpoint <name> { network-instance <vrf>; ... } }` block.

Before Option B2 was chosen, six commits from `spec-vrf-4e-1-plugin-by-instance.md` landed on `main` introducing `internal/core/instancekey` and composite `(instance, name)` process keys across `ProcessManager`, `Server`, `StartupCoordinator`, `plugin_graph`, `loadedPlugins`, `advertisedClaims`, TLS connect-back tokens, early declared-YANG plugin starts, and `config/transaction` participants (`owner-instance`). Keeping both composite process-copy keys and single-process VRF-aware plugins would violate `ai/rules/no-layering.md` and preserve dead multi-copy plumbing across hundreds of files.

This spec unwinds those six Option A commits cleanly, returning plugin-host process management and config-transaction participant identity to single-name keys while explicitly preserving the default-instance wire byte baseline tests (`cf6f27bf43`), the genuine bug fixes embedded in `4c1bcda647`, `bgp-role` state de-globalization, all `4a`/`4b`/`4d` VRF infrastructure, and the Option B2 `network-instance` fields already on `ConfigSection`, `ExecuteCommandInput`, and `ConfigOperation`.

### Prerequisite Before Implementation

Before implementation of `4e-0` begins:

1. Stop or clear live session `c5203e3f-4412-4379-9a32-a98003c9a3ad` and resolve its 22 uncommitted files in `internal/component/config/transaction/` and `internal/component/plugin/server/` (honoring `ai/rules/never-destroy-work.md` and `ai/rules/git-safety.md`: save any needed diff backup first and let the owner or approved cleanup remove abandoned Option A edits without destructive git commands).
2. Release the claim on `plan/post-release/features/spec-vrf-4e-1-plugin-by-instance.md` and remove that superseded Option A spec via `./le commit create ... remove` once its claim is cleared.

### Six Option A Commits to Unwind

| Commit | Subject | Summary of Option A Plumbing to Remove |
|--------|---------|----------------------------------------|
| `e9e4bb77d0` | `core: the pair that finds a running plugin` | Remove `internal/core/instancekey/` (`Scope`, `Key`, `FromWire`, `Wire`, `Default`, `Named`, tests) and its row in `internal/core/README.md`. |
| `4c1bcda647` | `plugin: find a running plugin by its instance and its name` | Return `ProcessManager`, `Server`, `Sender`, `StartupCoordinator`, stop records, respawn counters, late cleanup, restart controllers, `pluginMetrics.series`, and callers (including ~270 test files and 11 RFC-tagged test call sites) from `instancekey.Key` to single-name `string` keys. Remove `internal/core/instancekey/keytest`, `internal/component/plugin/instance_key.go`, `internal/component/plugin/default_scope_callers_test.go`, and the `instancekey/keytest` entry in `internal/le/arch/testonly` and `docs/architecture/module-tiers.md`. **Preserve** the two real bug fixes from this commit: structured update-cursor keys (`name` vs `name:x`) and `Sender` `issuerKind` distinguishing `EngineSender` from a plugin named `engine`. |
| `88645ebb16` | `plugin: order plugins by their instance and name` | Return `plugin_graph`, `optionalLeftOut`, `apiShares`, `bootRouting`, and startup/reload/stop ordering tiers to single-name keys without per-instance node duplication. |
| `5e64287272` | `plugin: load, claim and connect a plugin by instance and name` | Return `loadedPlugins`, auto-load reason maps, `advertisedClaims` (`claimIn`), and TLS connect-back token authentication (`internal/component/plugin/ipc/tls.go`) to single-name keys. (Per-VRF exclusive claims for single-process plugins are designed cleanly in `spec-vrf-4e-1-bgp-vrf-foundation.md`.) |
| `aadafdb6c1` | `plugin: hold an early plugin start by instance and name` | Return early declared-YANG plugin starts in `internal/component/plugin/manager/manager.go`, `cmd/ze/hub/declared_plugins.go`, `cmd/ze/hub/main.go`, and `internal/component/plugin/server/early_stage1.go` to single-name keys. |
| `58cd6310d4` | `plugin: a commit participant states its network instance` | Remove `owner-instance` from `pkg/plugin/rpc/types.go` (`ConfigOperation.OwnerInstance`) and `internal/component/config/transaction/` (`owner.go`, `types.go`, `orchestrator.go`, `Participant.Scope`, `Participant.PerInstance`). Return `registry.PluginGraph` (or single-name dependency graph) to single-name nodes without `PerInstance` or `instancekey.Scope`. |

### Explicitly Kept Work (MUST NOT Be Reverted)

| Item | Location / Commit | Why Kept |
|------|-------------------|----------|
| Default-instance wire byte baseline tests and protocol doc fixes | `cf6f27bf43` (`internal/component/plugin/server/default_instance_bytes_test.go`, `internal/component/bgp/server/default_instance_bytes_test.go`, `stage1_decode_test.go`, `declaration_decode_test.go`, `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`) | Directly guards Option B2's byte-identical default-instance wire requirement in `spec-vrf-4e-1-bgp-vrf-foundation.md`. Note: evaluate during design whether `internal/test/plugins/fakecopy/` is removed or repurposed into a VRF-pinned external-endpoint test fixture. |
| Two bug fixes from `4c1bcda647` | `internal/component/plugin/sender.go` (`issuerKind`, `EngineSender` vs `SenderOf`), update-cursor keying in `internal/component/bgp/reactor/` | Genuine defects fixed independently of VRF copies: a plugin named `engine` must not match `EngineSender`, and stopping `name` must not clear update cursors of `name:x`. |
| `bgp-role` state de-globalization | `internal/component/bgp/plugins/role/run.go` (`roleRun`) | Clean per-run state encapsulation with no package-level mutable state; remains good hygiene under Option B2. |
| Phases 4a, 4b, and 4d VRF infrastructure | `internal/core/networkinstance/`, `internal/core/vrfnet/`, `internal/core/vrffollow/`, `internal/plugins/networkinstance/`, `internal/component/iface/`, `internal/component/sysrib/`, `internal/plugins/fib/`, `internal/plugins/static/`, `internal/plugins/policyroute/`, `internal/component/bfd/` | Core Linux VRF dataplane, `vrffollow`, kernel routing tables, and already-completed single-process VRF-aware subsystems. |
| Single-process VRF config and command fields | `rpc.ConfigSection.NetworkInstance`, `rpc.ExecuteCommandInput.Instance`, `transaction.ConfigOperation.NetworkInstance`, `config.DeclaredRootEntries`, `network/instance/*/<block>` wildcard root delivery | Core Option B2 contract carrying the target network instance of a config block, operator command, or decomposed operation to a single VRF-aware plugin. |

## Required Reading

### Architecture Docs
- [ ] `plan/records/ruling-vrf-single-process-protocols.md` - Owner ruling establishing Option B2 and abandoning Option A
  → Decision: Every Ze built-in routing plugin runs as one VRF-aware process; external plugins pin to a VRF by unique endpoint name; no `(instance, name)` composite process keys exist.
  → Constraint: Do not leave a hybrid layer or fallback carrying both composite keys and single-name keys (`ai/rules/no-layering.md`).
- [ ] `ai/doors/system.md` - Platform-wide boundaries, `pkg/` public API, and process boundary rules
  → Constraint: `pkg/plugin/rpc` changes are published contract changes and must update companion docs in the same diff.
- [ ] `docs/architecture/module-tiers.md` - Core tier placement and `internal/le/arch/testonly` reserved test-only package list
  → Constraint: Removing `internal/core/instancekey/keytest` requires removing its entry from `internal/le/arch/testonly` and `docs/architecture/module-tiers.md`.
- [ ] `docs/architecture/plugin/plugin-system.md` - Plugin registration, `ConfigRoots` wildcard `network/instance/*/<block>` delivery, and plugin lifecycle
  → Constraint: Preserve `DeclaredRootEntries` and `network/instance/*/<block>` section delivery while removing Option A copy references.
- [ ] `docs/architecture/api/process-protocol.md` - 5-stage startup protocol, TLS auth, exclusive claims, and routing activation
  → Constraint: Update any sections modified by `4c1bcda647`..`58cd6310d4` back to single-name process identity while keeping `cf6f27bf43` corrections.
- [ ] `docs/architecture/config/transaction-protocol.md` and `docs/architecture/config/apply-ordering.md` - Config transaction participants, rollback dependency tiers, and apply ordering
  → Constraint: Remove `owner-instance` and per-copy participant prose while keeping `ConfigOperation.NetworkInstance` and per-instance operation planning.

**Key insights:**
- `4c1bcda647` updated 11 RFC-tagged tests mechanically; reverting those call sites back to single-name requires independent `ze-test-judge` approval and fresh RFC discrimination checks (`ai/META-DECISIONS.md`, "Test changes", and `ai/rules/rfc-compliance.md`).
- Removing `internal/core/instancekey` restores zero-overhead single-name lookups across `ProcessManager`, `Server`, `ipc`, `manager`, and `config/transaction`.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/core/instancekey/instancekey.go` - Defines `Scope` and `Key` value types, `Default`, `Named`, `FromWire`, `Wire`, `New`, `Validate`, and `Compare` for composite `(instance, name)` plugin identity.
- [ ] `internal/component/plugin/instance_key.go` - Defines `DefaultKey`, `KeyIn`, and `ConfigKey` wrapping plugin names in `instancekey.Key`.
- [ ] `internal/component/plugin/sender.go` - Defines `Sender` holding `issuerKind` (`issuerUnset`, `issuerOperator`, `issuerEngine`, `issuerProcess`) and `key instancekey.Key`; separates `EngineSender` from process senders named `engine`.
- [ ] `internal/component/plugin/process/manager.go` - Keys `ProcessManager` slots, `pluginMetrics.series`, stop records, respawn counts, late cleanup, and `GetRunning` / `Serving` lookups by `instancekey.Key`.
- [ ] `internal/component/plugin/server/server.go` - Keys `loadedPlugins`, `advertisedClaims` (`claimIn`), `bootRouting`, and restart/startup tracking by `instancekey.Key`.
- [ ] `internal/component/plugin/server/startup_claims.go` - Defines `claimIn{scope, token}` and scopes `advertiseClaims` by `instancekey.Scope`.
- [ ] `internal/component/plugin/server/source_policy.go` - `CaptureSourcePolicyOwnersOf` takes `[]instancekey.Key` and orders owners using `selectedPluginGraph`.
- [ ] `internal/component/plugin/ipc/tls.go` - Imports `instancekey` and binds TLS connect-back authentication tokens to `instancekey.Key`.
- [ ] `internal/component/plugin/registry/plugin_graph.go` - Defines `GraphNode{Key instancekey.Key, Implementation, Edges, PerInstance}` and `PluginGraph` resolving per-instance dependency edges.
- [ ] `internal/component/config/transaction/owner.go` - Reads `ConfigOperation.OwnerInstance` (`owner-instance`), builds `Participant.Key() (instancekey.Key, error)`, and formats copy labels.
- [ ] `internal/component/plugin/default_scope_callers_test.go` - Enforces an allowlist of files permitted to call `instancekey.Default()` for plugin lookups.
- [ ] `internal/component/plugin/server/default_instance_bytes_test.go` and `internal/component/bgp/server/default_instance_bytes_test.go` - Record exact default-instance wire bytes for Stage 1, commit, `update-route`, process end, and peer state events (`cf6f27bf43`).
- [ ] `internal/test/plugins/fakecopy/fakecopy.go` - Test-only plugin added in `cf6f27bf43` to test multi-copy plugin dispatch under Option A.
- [ ] `internal/component/bgp/plugins/role/run.go` - Encapsulates per-run state in `roleRun` with no package-level mutable state.

**Behavior to preserve:**
- Default-instance wire bytes recorded by `TestDefaultInstanceKeepsItsBytes` in `internal/component/plugin/server/` and `internal/component/bgp/server/`.
- `Sender` distinguishes `OperatorSender`, `EngineSender`, and process senders (a plugin named `engine` never acquires `EngineSender` identity, and a zero `Sender` is refused).
- Structured update-cursor keys prevent stopping process `name` from clearing cursors owned by `name:x`.
- `ConfigSection.NetworkInstance`, `ExecuteCommandInput.Instance`, `ConfigOperation.NetworkInstance`, `config.DeclaredRootEntries`, `network/instance/*/<block>` wildcard delivery, `bgp-role` `roleRun`, and all `4a`/`4b`/`4d` VRF behaviors remain intact.

**Behavior to change:**
- Delete `internal/core/instancekey` (including `keytest`) and remove all composite `(instance, name)` plugin-process keys from `ProcessManager`, `Server`, `StartupCoordinator`, `plugin_graph`, `loadedPlugins`, `advertisedClaims`, TLS connect-back tokens, early plugin starts, and `config/transaction` participants (`owner-instance`).
- Remove `internal/component/plugin/default_scope_callers_test.go` and `internal/component/plugin/instance_key.go`.
- Decide and execute the disposition of `internal/test/plugins/fakecopy/` (remove as Option A scaffolding or repurpose for VRF-pinned external endpoint testing in `4e-1`).
- Restore documentation pages edited by `e9e4bb77d0`..`58cd6310d4` to reflect single-name process identity.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Composite plugin-copy key | `internal/core/instancekey/instancekey.go` (`Scope`, `Key`) | Pairs network instance with plugin name across process manager, server, TLS tokens, and transactions | Replaces (deletes): Option B2 runs one process per Ze built-in plugin and unique endpoint names for VRF-pinned external plugins |
| Default-scope caller gate | `internal/component/plugin/default_scope_callers_test.go` (`TestDefaultScopeCallersAreNamed`) | Audits every call to `instancekey.Default()` across non-test code | Replaces (deletes): exists only to track migration of Option A composite keys |
| Single-name process manager and server | `internal/component/plugin/process/manager.go`, `internal/component/plugin/server/server.go` | Tracks running plugins, restarts, stops, loaded set, and early starts (currently keyed by `instancekey.Key`) | Extends (restores): returns every map, lookup, and token table to single-name `string` keys |
| Typed command issuer | `internal/component/plugin/sender.go` (`Sender`, `EngineSender`, `OperatorSender`, `SenderOf`) | Separates operator, engine, and process issuers with `issuerKind` | Extends: keeps `issuerKind` and `EngineSender` separation while changing process identity from `instancekey.Key` to `string` |
| Wildcard network-instance config roots | `internal/component/config/declared_root.go` (`DeclaredRootEntries`) | Expands `network/instance/*/<block>` into per-instance `ConfigSection` and `ConfigOperation` entries | Does not apply (preserved unchanged): required by Option B2 single-process multi-VRF plugins |
| Default-instance byte baseline tests | `internal/component/plugin/server/default_instance_bytes_test.go`, `internal/component/bgp/server/default_instance_bytes_test.go` | Pins exact wire bytes of default-instance plugin exchanges | Does not apply (preserved unchanged): remains the regression guard for `spec-vrf-4e-1-bgp-vrf-foundation.md` |

## Design documents

To be derived and checked during DESIGN via `./le spec design documents spec plan/post-release/features/spec-vrf-4e-0-unwind-plugin-copies.md`.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `plan/records/ruling-vrf-single-process-protocols.md` | What Option B2 states | Owner ruling | "keeping plugin-host process management single-name with no `(instance, name)` composite process keys and no `declares-only` default copies." | agrees | Removes `internal/core/instancekey` and restores single-name process, token, startup, and transaction participant keys |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Plugin startup, TLS connect-back authentication, event/command dispatch, and config transaction orchestration inside `cmd/ze/hub`, `internal/component/plugin/`, and `internal/component/config/transaction/`.

### Transformation Path
1. Hub and plugin server select configured and auto-loaded endpoints by unique endpoint `string` name (no `instancekey.Key` wrapper).
2. `ProcessManager`, `StartupCoordinator`, `plugin_graph`, `loadedPlugins`, `advertisedClaims`, early declared-YANG starts, and TLS token auth index every running plugin process by single `string` name.
3. Config transaction `Participant` and `ConfigOperation` identify their owning plugin by single `Owner` name (`owner-instance` removed), while `ConfigSection.NetworkInstance` and `ConfigOperation.NetworkInstance` continue to carry the target VRF of a config block or operation.
4. `Sender` carries `issuerKind` plus single-name `string` process name across `plugin/server` and `bgp/reactor`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Hub ↔ Plugin Process Manager / Server | Single-name `string` endpoint identity for boot, early declared starts, reload, and restart | No |
| Engine ↔ External Plugin (TLS Auth) | Per-plugin random token mapped to single `string` plugin name | No |
| Plugin Server ↔ Config Transaction Coordinator | `Participant.Name` and `ConfigOperation.Owner` as single `string`; `ConfigOperation.NetworkInstance` retained for target VRF | No |
| Plugin Server ↔ BGP Reactor | `plugin.Sender` with `issuerKind` and single-name `string` process identity; structured update-cursor key preserved | No |

### Changed-Wire Census

No externally visible default-instance wire bytes change: `owner-instance` (`58cd6310d4`) was added with `omitempty` and never populated for any live plugin because all plugins ran in `default`. Removing `owner-instance` from `pkg/plugin/rpc.ConfigOperation` and `internal/component/config/transaction` payloads removes an unused Option A wire field before any release ships. Complete search evidence across `pkg/plugin/rpc`, `internal/component/config/transaction`, `internal/component/plugin`, and `docs/` will be populated during DESIGN.

**Search evidence:** Pending DESIGN census over `owner-instance`, `instancekey`, and `OwnerInstance` across `pkg/`, `internal/`, `cmd/`, and `docs/`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `config-operation` / transaction event JSON (`owner-instance`) | writer & reader | `pkg/plugin/rpc/types.go`, `internal/component/config/transaction/types.go`, `internal/component/config/transaction/owner.go` | Verified in `58cd6310d4` and `owner.go` | Remove `owner-instance` field; preserve `network-instance` field on `ConfigSection`, `ConfigOperation`, and `ExecuteCommandInput`; verified by `TestDefaultInstanceKeepsItsBytes` |

### Integration Points
- `internal/le/arch/testonly` (`Packages`) — remove `internal/core/instancekey/keytest` entry when deleting `instancekey`.
- `internal/component/plugin/registry/plugin_graph.go` — keep or simplify single-name `PluginGraph` used by both `plugin/server` and `config/transaction`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | |
| No unintended coupling (components stay isolated) | No | |
| No duplicated functionality (extends existing, does not recreate) | No | |
| Zero-copy preserved where applicable (refs, not copies) | No | |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | No uncommitted or committed `4a`/`4b`/`4d` code outside the 6 Option A commits depends on `internal/core/instancekey` | `git log --stat` of `e9e4bb77d0`..`58cd6310d4` and `default_scope_callers_test.go` (only `ssh/listener_open.go` and `core/network/instance_endpoints.go` were listed; check whether they use `instancekey` or `networkinstance`) | Must migrate any non-Option-A caller to `internal/core/networkinstance` before deleting `instancekey` | Grep for `instancekey` across entire repo during DESIGN | unvalidated |
| A-2 | Live session `c5203e3f-4412-4379-9a32-a98003c9a3ad` is stopped and its 22 uncommitted Option A files are cleared before `4e-0` implementation starts | Main session status report and `git status` showing 22 modified files in `config/transaction` and `plugin/server` | Concurrent edits would conflict or re-introduce Option A plumbing | Confirm clean `config/transaction` and `plugin/server` working tree before claiming `4e-0` | unvalidated |
| A-3 | `fakecopy` (`cf6f27bf43`) can either be removed or repurposed without weakening `TestDefaultInstanceKeepsItsBytes` | Read `internal/test/plugins/fakecopy/fakecopy.go` and `default_instance_bytes_test.go` (the byte baseline tests do not import `fakecopy`) | Keep or adjust test wiring if any test outside Option A references `fakecopy` | Grep for `fakecopy` across entire repo during DESIGN | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Accidentally reverting the two real bug fixes from `4c1bcda647` (`EngineSender` vs plugin named `engine`; `name` vs `name:x` update-cursor prefix collision) | `sender_issuer_test.go` or update-cursor tests fail or lose coverage | Keep explicit unit tests for both bug fixes and preserve `issuerKind` and structured cursor keys when removing `instancekey.Key` |
| R-2 | Reverting mechanical `instancekey` call forms in 11 RFC-tagged tests triggers RFC-tag guard / weakening gate | Pre-commit gate or `./le rfc check` refuses unapproved RFC test edits | Obtain independent `ze-test-judge` approval (`RFC-approved:` trailers) and re-verify discrimination records for the touched RFC tests |
| R-3 | `internal/core/network/instance_endpoints.go` or `internal/component/ssh/listener_open.go` uses `instancekey.Scope` rather than `networkinstance` | Build failure after deleting `internal/core/instancekey` | Inspect both files during DESIGN; switch any legitimate network-instance scope usage to `internal/core/networkinstance` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Plugin startup, TLS auth, reload/rollback transactions, BGP reactor command authorization (`Sender`), or `le arch tier check` fail to compile or fail tests |
| How is it reverted? | Standard git history preserves all six Option A commits; Option B2 is an owner ruling so forward-fix rather than re-layering |
| Who else touches this path? | Live Option A session `c5203e3f-4412-4379-9a32-a98003c9a3ad` (must be stopped first); `spec-vrf-4e-1-bgp-vrf-foundation.md` depends on `4e-0` landing cleanly |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Daemon plugin startup, TLS auth, and config reload | → | Single-name `ProcessManager`, `Server`, `ipc`, and `TxCoordinator` | `TestDefaultInstanceKeepsItsBytes` (in `plugin/server` and `bgp/server`) and `TestSingleNamePluginLifecycle` (finalized in DESIGN) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Codebase search for `internal/core/instancekey` and `owner-instance` after unwind | `internal/core/instancekey` (including `keytest`), `internal/component/plugin/instance_key.go`, `internal/component/plugin/default_scope_callers_test.go`, and `owner-instance` on transaction/RPC payloads are removed, and all affected packages compile cleanly under `./le arch tier check` | Historical records (`plan/records/`, `plan/learned/`, git history) may still mention `instancekey` or `owner-instance` as historical facts; zero live Go or YANG imports/fields survive |
| AC-2 | Default-instance plugin startup, Stage 1-5 handshake, config transaction, `update-route`, peer UP event, and process exit | `TestDefaultInstanceKeepsItsBytes` in both `internal/component/plugin/server` and `internal/component/bgp/server` pass unchanged with identical wire bytes | None; every recorded default-instance byte sequence must match verbatim |
| AC-3 | A configured plugin named `engine` issues a BGP send command, and a process named `name` exits while `name:x` holds update cursors | `SenderOf("engine")` is never equal to `EngineSender()`, and stopping `name` leaves `name:x` update cursors intact | None; both bug fixes from `4c1bcda647` must remain enforced by unit tests |
| AC-4 | Wildcard `network/instance/*/<block>` config delivery, `ConfigSection.NetworkInstance`, `ExecuteCommandInput.Instance`, `ConfigOperation.NetworkInstance`, `bgp-role` `roleRun`, and `4a`/`4b`/`4d` tests | All existing single-process VRF config delivery, `vrffollow`, `networkinstance`, `static`, `iface`, `bfd`, and `bgp-role` tests continue to pass | None; none of these Option B2 / completed VRF primitives may regress |
| AC-5 | Scoped tests across `cmd/ze/hub`, `internal/component/plugin/...`, `internal/component/config/transaction`, `internal/component/bgp/...`, and `internal/le/arch/tier` | All scoped unit tests, architecture tier checks, and touched RFC-tagged tests pass with valid `ze-test-judge` approvals where RFC test call forms changed | None inside the changed reach |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Starts `ze` with internal and external plugins and reloads configuration | `cmd/ze/hub` → `plugin/manager` → `plugin/server` → `plugin/process` → `plugin/ipc` → `config/transaction` using single-name keys | `TestDefaultInstanceKeepsItsBytes` and scoped `plugin/server` + `config/transaction` tests |
| 2 | Commits a configuration with named network instances and `network/instance/*/static` or BFD VRF blocks | `config` (`DeclaredRootEntries`) → `plugin/server` → `config/transaction` (`ConfigOperation.NetworkInstance`) → single VRF-aware plugin | Existing `TestInstanceBlockKeepsItsOwner`, `TestInstanceOperationsArePlannedApart`, `TestCoverageIsCheckedForEachInstance` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestDefaultInstanceKeepsItsBytes` (`internal/component/plugin/server` & `internal/component/bgp/server`) | Preserved baseline from `cf6f27bf43`: default-instance wire bytes unchanged | |
| `TestSenderDistinguishesEngineFromPluginNamedEngine` (`internal/component/plugin`) | Preserved bug fix from `4c1bcda647`: plugin named `engine` never aliases `EngineSender` | |
| `TestUpdateCursorKeyIsolatesColonSuffix` (`internal/component/bgp/reactor`) | Preserved bug fix from `4c1bcda647`: stopping `name` does not clear `name:x` cursors | |
| `TestPluginGraphSingleNameOrdering` (`internal/component/plugin/registry`) | Single-name dependency graph orders startup and rollback tiers deterministically | |
| `TestTwoRunsOfRoleShareNoState` (`internal/component/bgp/plugins/role`) | Preserved `bgp-role` de-globalization (`roleRun`) | |
| Scoped tests in `internal/component/plugin/...`, `internal/component/config/transaction`, `internal/component/bgp/...`, `cmd/ze/hub`, `internal/le/arch/tier` | Full reach of the single-name restoration passes cleanly | |

### Boundary Tests (numeric inputs)
N/A — this spec unwinds internal key types and introduces no new numeric inputs.

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `plugin-restart-removed-down` | `test/plugin/plugin-restart-removed-down.ci` | Plugin restart/removal lifecycle touched in `4c1bcda647` continues passing end-to-end | |

### Interop Tests (Scope: protocol)
N/A — `Scope: plugin`; no BGP wire protocol behavior changes.

## Subsystems changed
- `cmd/ze/hub` - return early declared-YANG plugin starts and filter-restore process lookups to single-name keys
- `internal/core/instancekey` - delete Option A composite `(instance, name)` plugin key package and `keytest` subpackage (plus update `internal/core/README.md`)
- `internal/core/network` - verify and migrate any `instancekey` reference in `instance_endpoints.go` to `internal/core/networkinstance`
- `internal/component/ssh` - verify and migrate any `instancekey` reference in `listener_open.go` to `internal/core/networkinstance`
- `internal/component/plugin` - restore single-name `Sender` process identity (preserving `issuerKind` / `EngineSender`), remove `instance_key.go` and `default_scope_callers_test.go`
- `internal/component/plugin/process` - restore single-name `ProcessManager` slots, stop records, respawn counts, cleanup, and metrics keys
- `internal/component/plugin/server` - restore single-name `loadedPlugins`, `advertisedClaims`, `bootRouting`, `apiShares`, `optionalLeftOut`, `early_stage1`, restart controllers, and `source_policy` keys
- `internal/component/plugin/ipc` - restore single-name TLS connect-back token map
- `internal/component/plugin/manager` - restore single-name early declared-YANG plugin start tracking
- `internal/component/plugin/registry` - restore single-name `PluginGraph` without `instancekey.Scope` or `PerInstance`
- `internal/component/plugin/doctor` - restore single-name process lookups
- `internal/component/config/transaction` - remove `owner-instance`, `Participant.Scope`, `Participant.PerInstance`, and `owner.go` multi-copy key plumbing while keeping `ConfigOperation.NetworkInstance`
- `internal/component/bgp/plugin` - restore single-name sender/process calls
- `internal/component/bgp/plugins` - restore single-name sender/process calls while preserving `roleRun`
- `internal/component/bgp/reactor` - restore single-name process/sender calls while preserving structured update-cursor keys
- `internal/component/bgp/server` - restore single-name process/sender calls while preserving `default_instance_bytes_test.go`
- `internal/plugins/ddos` - restore single-name sender/process calls in `flowspec` and `local`
- `internal/plugins/fib/kernel` - restore single-name sender/process calls
- `internal/le/arch/testonly` - remove `internal/core/instancekey/keytest` from reserved test-only package list
- `internal/le/interoplab/bgp` - restore single-name calls touched in `4c1bcda647`
- `internal/test/plugins` - restore single-name calls in `flowspecdisconnect` and resolve `fakecopy` disposition
- `pkg/plugin/rpc` - remove `OwnerInstance` (`owner-instance`) from `ConfigOperation` while preserving `NetworkInstance`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No YANG schema additions; only removes Go `owner-instance` field |
| YANG validation constraints | No | No new config leaves |
| YANG custom validators | No | No new validators |
| CLI commands/flags | No | No CLI command changes |
| CLI grammar (keyword before value) | No | No CLI grammar changes |
| Editor autocomplete | No | No schema changes |
| Functional test for new RPC/API | No | No new RPC/API; existing `test/plugin/*.ci` retained |
| Pipe completeness | No | No command output changes |
| Env var registration | No | No new env vars |
| Doctor check for runtime dependencies | No | No new runtime dependencies |
| Doctor code per problem class | No | No new operator error classes |
| Prometheus counters/metrics | No | Metric series labels remain single plugin name |
| BGP family surface (new SAFI / capability / attribute) | No | No BGP family changes |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Internal unwind restoring prior single-name host architecture |
| 2 | Config syntax changed? | No | No operator config syntax changes |
| 3 | CLI command added/changed? | No | No CLI changes |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/process-protocol.md` (remove Option A multi-copy key/token/participant prose) |
| 5 | Plugin added/changed? | No | No shipped plugin added or removed |
| 6 | Has a user guide page? | No | Check pages touched by `4c1bcda647` (`docs/guide/*.md`) to ensure no Option A copy prose remains |
| 7 | Wire format changed? | No | Unused `owner-instance` removed; default-instance wire bytes unchanged |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/plugin/plugin-system.md`, `docs/architecture/api/process-protocol.md` |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/discrimination/` records for the 11 RFC tests whose call signatures revert from `instancekey.Key` to `string` |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/runner-architecture.md` if `fakecopy` is removed or repurposed; `docs/architecture/module-tiers.md` (`keytest` removal) |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Internal refactor only |
| 12 | Internal architecture changed? | Yes | `internal/core/README.md`, `docs/architecture/module-tiers.md`, `docs/architecture/config/transaction-protocol.md`, `docs/architecture/config/apply-ordering.md`, `docs/architecture/plugin/plugin-system.md`, `docs/architecture/api/process-protocol.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Verify via `./le spec citation anchors spec plan/post-release/features/spec-vrf-4e-0-unwind-plugin-copies.md` during DESIGN |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Verify docs touched in `4c1bcda647`..`58cd6310d4` |

### Public Pages (BLOCKING when an operator sees the change)
Operators see no behavioral change from unwinding unused Option A internal scaffolding; public page check during DESIGN will confirm zero public pages mention Option A per-VRF plugin copies.

## Design presentation

To be completed during DESIGN before moving to `ready`.

### What changes

Pending DESIGN.

### Before and after

Pending DESIGN.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep `internal/core/instancekey` unused beside Option B2 | Violates `ai/rules/no-layering.md` and leaves ~600 files of dead composite-key plumbing across the plugin host and config transactions |
| Revert `cf6f27bf43` along with the 6 Option A commits | Would discard the default-instance wire byte baseline tests that Option B2 explicitly needs to guarantee zero regression on default-instance messages |

### Documents departed from

Pending `./le spec design documents` during DESIGN.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Disposition of `internal/test/plugins/fakecopy/` from `cf6f27bf43` | (a) Remove `fakecopy` since Option B2 runs no plugin copies; (b) Repurpose `fakecopy` into a VRF-pinned external-endpoint test fixture for `4e-1` | Pending DESIGN |

## Implementation Steps

1. **Phase: Prerequisite & Wiring** -- verify session `c5203e3f-4412-4379-9a32-a98003c9a3ad` is stopped and its 22 uncommitted files are resolved; verify `spec-vrf-4e-1-plugin-by-instance.md` claim is released and spec removed; lock in regression tests for the preserved bug fixes (`EngineSender` vs plugin named `engine`, update-cursor `name` vs `name:x`) and verify `TestDefaultInstanceKeepsItsBytes` baseline is green.
2. **Phase: Unwind Transaction Participant Keys (`58cd6310d4`)** -- remove `owner-instance` from `pkg/plugin/rpc` and `internal/component/config/transaction`, return `registry.PluginGraph` to single-name nodes, keep `ConfigOperation.NetworkInstance`.
3. **Phase: Unwind Early Starts, Tokens, Loaded Set & Claims (`aadafdb6c1`, `5e64287272`, `88645ebb16`)** -- return `manager`, `cmd/ze/hub/declared_plugins.go`, `ipc/tls.go`, `loadedPlugins`, `advertisedClaims`, `bootRouting`, `apiShares`, `optionalLeftOut`, and startup ordering to single-name keys.
4. **Phase: Unwind ProcessManager, Server & Callers (`4c1bcda647`, `e9e4bb77d0`)** -- return `ProcessManager`, `Server`, `Sender` (keeping `issuerKind`), `bgp/reactor`, `bgp/server`, plugins, and test callers to single-name keys; delete `internal/core/instancekey/`, `default_scope_callers_test.go`, `instance_key.go`, and update `internal/le/arch/testonly`; execute `fakecopy` decision.
5. **Phase: Documentation & RFC Re-Verification** -- update all architecture docs touched by the 6 commits, obtain `ze-test-judge` approval and re-verify discrimination records for the 11 touched RFC tests, and run scoped tests + `./le arch tier check`.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-5 satisfied and verified |
| Zero `instancekey` leftovers | Repo-wide grep for `instancekey` and `owner-instance` returns zero hits in Go, YANG, and live architecture docs |
| Preserved work intact | `cf6f27bf43` byte baseline tests, `EngineSender` separation, structured cursor keys, `bgp-role` `roleRun`, `4a`/`4b`/`4d`, `vrffollow`, and `ConfigSection`/`ExecuteCommandInput`/`ConfigOperation` `network-instance` fields all intact |
| RFC test integrity | All 11 touched RFC-tagged tests have independent `ze-test-judge` approval and passing `./le rfc check` |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| `internal/core/instancekey` removed | `rg "instancekey" internal/ pkg/ cmd/` returns no hits |
| `owner-instance` removed | `rg "owner-instance\|OwnerInstance" internal/ pkg/ cmd/` returns no hits |
| Default-instance wire byte baselines pass | Scoped `go test` on `internal/component/plugin/server` and `internal/component/bgp/server` |
| Tier and ownership checks pass | `./le arch tier check` |

### Security Review Checklist

| Check | What to look for |
|-------|------------------|
| Command issuer isolation | `SenderOf("engine")` must never equal `EngineSender()`, and zero `Sender` must stay refused fail-closed |
| TLS connect-back token auth | Per-plugin random tokens in `internal/component/plugin/ipc/tls.go` remain constant-time compared and bound to the exact expected plugin name |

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
| Unwind all 6 Option A commits cleanly before building Option B2 | Leave `instancekey` in place and layer Option B2 on top | `ai/rules/no-layering.md` forbids hybrids; `plan/records/ruling-vrf-single-process-protocols.md` explicitly adopts single-name plugin-host process management |
| Preserve `cf6f27bf43` wire byte baselines and `4c1bcda647` bug fixes | Blind `git revert` of all 7 commits | Byte baselines guard Option B2 default-instance compatibility; `EngineSender` and cursor-key fixes resolve real defects |

## Known Limitations
- Per-VRF wire fields, VRF-scoped daemon registries (`DeliveryGraph`, `CapabilityInjector`, `ExclusiveClaims`, `report`, etc.), VRF-pinned external endpoints, and BGP YANG groupings are built in the dependent spec `plan/post-release/features/spec-vrf-4e-1-bgp-vrf-foundation.md`.
- Multi-VRF BGP reactor and BGP plugin implementations follow in subsequent `4e-2+` specs.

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
- [ ] Boundary tests for all numeric inputs (N/A)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N/A — Scope: plugin)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-vrf-4e-0-unwind-plugin-copies.md` only, in the same `./le commit create` script (commit A preserves the spec in history)
