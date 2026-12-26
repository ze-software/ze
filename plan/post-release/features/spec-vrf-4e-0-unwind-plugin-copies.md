# Spec: Unwind Option A Per-VRF Plugin-Copy Plumbing (4e-0)

| Field | Value |
|-------|-------|
| Status | in-progress |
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
| Updated | 2026-12-26 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

On 2026-12-25 Thomas Mangin reversed the 2026-12-21 per-VRF plugin-copy choice (Option A, `spec-vrf-4e-1-plugin-by-instance.md`) in favor of Option B2 (`plan/records/ruling-vrf-single-process-protocols.md`): every Ze built-in routing plugin runs as one VRF-aware process across all configured network instances, and unmodified external programs or ExaBGP scripts run in a named VRF through a uniquely named `bus { endpoint <name> { network-instance <vrf>; ... } }` block.

Before Option B2 was chosen, six commits from `spec-vrf-4e-1-plugin-by-instance.md` landed on `main` introducing `internal/core/instancekey` and composite `(instance, name)` process keys across `ProcessManager`, `Server`, `StartupCoordinator`, `plugin_graph`, `loadedPlugins`, `advertisedClaims`, TLS connect-back tokens, early declared-YANG plugin starts, and `config/transaction` participants (`owner-instance`). Keeping both composite process-copy keys and single-process VRF-aware plugins would violate `ai/rules/no-layering.md` and preserve dead multi-copy plumbing across hundreds of files.

Additionally, code inspection revealed that five Phase 4b listener/endpoint surfaces (`internal/core/vrfnet/endpoint.go`, `internal/core/network/instance_endpoints.go`, `internal/component/config/listener_instance.go`, `internal/component/ssh/listener_open.go`, plus `internal/core/vrffollow/listener_test.go` and `cmd/ze/hub/listener_endpoints_test.go`) import `internal/core/instancekey` solely for `instancekey.Scope` (default vs named network instance), never for composite plugin `Key`. Because `internal/core/networkinstance` imports none of `vrfnet`, `vrffollow`, `network`, `config`, `ssh`, or `slogutil` (zero import cycle), `4e-0` moves `Scope` (and its constructors/methods using `networkinstance.DefaultName` directly) into `internal/core/networkinstance`, migrates all Phase 4b callers, and deletes `internal/core/instancekey/` completely.

This spec unwinds those six Option A commits cleanly, returning plugin-host process management and config-transaction participant identity to single-name keys while explicitly preserving the default-instance wire byte baseline tests (`cf6f27bf43`), the two genuine bug fixes embedded in `4c1bcda647` (`Sender` `issuerKind` separation and structured `cursorID` keys in `internal/component/bgp/plugins/cmd/update/cursor.go`), `bgp-role` state de-globalization (`roleRun`), all `4a`/`4b`/`4d` VRF infrastructure, and the Option B2 `network-instance` fields already on `ConfigSection`, `ExecuteCommandInput`, and `ConfigOperation`.

### Prerequisite Before Implementation

Before implementation of `4e-0` begins:

1. Stop or clear live session `c5203e3f-4412-4379-9a32-a98003c9a3ad` and resolve its abandoned Option A working-tree edits (honoring `ai/rules/never-destroy-work.md` and `ai/rules/git-safety.md`): 25 modified tracked files (the 23 files listed in `tmp/delete-vrf-option-a.sh` plus `docs/architecture/config/apply-ordering.md` and `docs/architecture/config/transaction-protocol.md`) and 2 untracked files (`internal/component/config/transaction/commit_participant_test.go` and `spec-vrf-4e-2-bgp-in-an-instance`). Backups are already saved at `backups/work-option-a-20261225.patch` and `backups/option-a-untracked-20261225/`.
2. Release the claim on `spec-vrf-4e-1-plugin-by-instance` and remove that superseded Option A spec via `./le commit create ... remove` once its claim is cleared (executed as its own 1-file commit immediately after `4e-0` closes, because `./le commit create` admits one spec closure per commit).

### Six Option A Commits to Unwind

| Commit | Subject | Summary of Option A Plumbing to Remove |
|--------|---------|----------------------------------------|
| `e9e4bb77d0` | `core: the pair that finds a running plugin` | Move `Scope` into `internal/core/networkinstance` for Phase 4b callers, then delete `internal/core/instancekey/` (`Key`, `Compare`, tests) and its row in `internal/core/README.md`. |
| `4c1bcda647` | `plugin: find a running plugin by its instance and its name` | Return `ProcessManager`, `Server`, `Sender`, `StartupCoordinator`, stop records, respawn counters, late cleanup, restart controllers, `pluginMetrics.series`, and callers (~270 test files and 8 RFC-tagged test functions across 7 files) from `instancekey.Key` to single-name `string` keys. Remove `internal/core/instancekey/keytest`, `internal/component/plugin/instance_key.go`, `internal/component/plugin/default_scope_callers_test.go`, and the `instancekey/keytest` entry in `internal/le/arch/testonly` and `docs/architecture/module-tiers.md`. **Preserve** the two real bug fixes from this commit: structured `cursorID` keys (`process string`, `peer string`) in `internal/component/bgp/plugins/cmd/update/cursor.go` (`name` vs `name:x`) and `Sender` `issuerKind` in `internal/component/plugin/sender.go` distinguishing `EngineSender` from a plugin named `engine`. |
| `88645ebb16` | `plugin: order plugins by their instance and name` | Return `plugin_graph`, `optionalLeftOut`, `apiShares`, `bootRouting`, and startup/reload/stop ordering tiers to single-name keys without per-instance node duplication. |
| `5e64287272` | `plugin: load, claim and connect a plugin by instance and name` | Return `loadedPlugins`, auto-load reason maps, `advertisedClaims` (`claimIn`), and TLS connect-back token authentication (`internal/component/plugin/ipc/tls.go`) to single-name keys (plus revert the 1 RFC-tagged test fixture map type in `rfc7084_wan_routing_test.go`). Per-VRF exclusive claims for single-process plugins are designed cleanly in `spec-vrf-4e-1-bgp-vrf-foundation.md`. |
| `aadafdb6c1` | `plugin: hold an early plugin start by instance and name` | Return early declared-YANG plugin starts in `internal/component/plugin/manager/manager.go`, `cmd/ze/hub/declared_plugins.go`, `cmd/ze/hub/main.go`, and `internal/component/plugin/server/early_stage1.go` to single-name keys. |
| `58cd6310d4` | `plugin: a commit participant states its network instance` | Remove `owner-instance` from `pkg/plugin/rpc/types.go` (`ConfigOperation.OwnerInstance`) and `internal/component/config/transaction/` (`owner.go`, `types.go`, `orchestrator.go`, `Participant.Scope`, `Participant.PerInstance`). Return `registry.PluginGraph` (or single-name dependency graph) to single-name nodes without `PerInstance` or `instancekey.Scope`. |

### RFC-Tagged and Weakening-Gated Tests Touched by the Unwind (`ze-test-judge` Scope)

Reverting mechanical `instancekey` / `keytest` call sites back to single-name `string` arguments touches 9 RFC-tagged test functions across 8 files (spanning 8 discrimination files under `standards/rfc/discrimination/`) and 4 tests that previously carried `Weakening-approved:` trailers. Each requires independent `ze-test-judge` approval (`RFC-approved:` / `Weakening-approved:` commit trailers) and fresh discrimination checks via `./le rfc record` / `./le rfc check`:

| Source Commit | Test File and Function | Discrimination / Gate Artifact | Mechanical Unwind Change |
|---------------|------------------------|--------------------------------|--------------------------|
| `4c1bcda647` | `internal/component/bgp/reactor/rfc2918_rib_from_disable_test.go::TestRFC2918ReactorReAdvertisesAdjRIBOutOnRefreshForRIBFromDisablePeer` | `standards/rfc/discrimination/rfc2918/RFC2918-4-3.json` | Revert sender argument from `keytest.Default(...)` to single-name `string`; inputs and assertions unchanged |
| `4c1bcda647` | `internal/component/bgp/reactor/rfc4271_atomic_aggregate_mp_replay_proof_test.go::TestRFC4271AtomicAggregateStoredReplayRefusesDeaggregationAndWithdraws` | `standards/rfc/discrimination/rfc4271/RFC4271-5.1.6-1.json` | Revert sender argument from `keytest.Default(...)` to single-name `string`; inputs and assertions unchanged |
| `4c1bcda647` | `internal/component/bgp/reactor/rfc4271_denied_replacement_test.go::TestRFC4271PolicyDeniedReplacementWithdrawsTheOlderPath` | `standards/rfc/discrimination/rfc4271/RFC4271-9-2.json` | Revert process/sender argument from `keytest.Default(...)` to single-name `string`; inputs and assertions unchanged |
| `4c1bcda647` | `internal/component/bgp/reactor/rfc4271_received_duplicate_test.go::TestPolicyReloadRelaySendsOnlyChangedRoutes` | `standards/rfc/discrimination/rfc4271/RFC4271-9.2-1.json` (2 entries) | Revert process/sender argument from `keytest.Default(...)` to single-name `string`; inputs and assertions unchanged |
| `4c1bcda647` | `internal/component/bgp/reactor/rfc4271_selected_exclusion_boundary_proof_test.go::TestRFC4271FramedForkedSelectRoutesExclusionWithdrawsPriorRoute` | `standards/rfc/discrimination/rfc4271/RFC4271-9.2-3.json` | Revert process/sender argument from `keytest.Default(...)` to single-name `string`; inputs and assertions unchanged |
| `4c1bcda647` | `internal/component/bgp/reactor/rfc7311_source_cost_test.go::TestRFC7311SourceLinkCostReachesRecipient` | `standards/rfc/discrimination/rfc7311/RFC7311-3.4.3-6.json` (2 entries) | Revert sender argument from `keytest.Default(...)` to single-name `string`; inputs and assertions unchanged |
| `4c1bcda647` | `internal/component/bgp/reactor/rfc7311_source_cost_test.go::TestRFC7311UnknownCostWithdrawsUntilMetricRecovers` | `standards/rfc/discrimination/rfc7311/RFC7311-3.4.3-6.json` (2 entries) | Revert sender argument from `keytest.Default(...)` to single-name `string`; inputs and assertions unchanged |
| `4c1bcda647` | `internal/component/bgp/server/rfc9234_validate_test.go::TestOpenRefusedWhileValidatorDown` | `standards/rfc/discrimination/rfc9234/RFC9234-4.2-2.json` | Revert validator lookup/stop/add calls from `keytest.Default(...)` to single-name `string`; inputs and assertions unchanged |
| `5e64287272` | `internal/component/plugin/server/rfc7084_wan_routing_test.go::TestRFC7084InterfaceOnlyConfigStartsNoRoutingProtocol` | `standards/rfc/discrimination/rfc7084/RFC7084-4.2-24.json` | Revert `loadedPlugins` map type from `map[instancekey.Key]bool` to `map[string]bool`; inputs and assertions unchanged |
| `4c1bcda647` | `internal/component/plugin/sender_test.go::TestSenderOfRefusesAKeyItCannotTrust` | `Weakening-approved:` gate | Rename/adjust back to single-name `SenderOf(name string)` keeping empty-name and forged-operator refusals intact |
| `4c1bcda647` | `internal/component/plugin/server/instance_autoload_test.go::TestInstanceBlockKeepsItsOwner` | `Weakening-approved:` gate | Keep `ErrReloadInProgress` retry loop intact while returning lookup keys to single-name `string` |
| `5e64287272` | `internal/component/plugin/server/startup_config_refusal_test.go::TestConfigRefusalIsNotFatalWithoutTheFlag` | `Weakening-approved:` gate | Revert `loadedPlugins` map literal from `keytest.Default(name)` to `name`; keep all assertions intact |
| `aadafdb6c1` | `internal/component/plugin/manager/declared_test.go::TestFailDeclaredRaisesAStopThatOutlivedItsBound` | `Weakening-approved:` gate | Revert held-record map literal from `keytest.Default(name)` to `name`; keep all assertions intact |

### Explicitly Kept Work (MUST NOT Be Reverted)

| Item | Location / Commit | Why Kept |
|------|-------------------|----------|
| Default-instance wire byte baseline tests and protocol doc fixes | `cf6f27bf43` (`internal/component/plugin/server/default_instance_bytes_test.go`, `internal/component/bgp/server/default_instance_bytes_test.go`, `stage1_decode_test.go`, `declaration_decode_test.go`, `cmd/ze/ze_le_personality_test.go`, `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`) | Directly guards Option B2's byte-identical default-instance wire requirement in `spec-vrf-4e-1-bgp-vrf-foundation.md`, and guards shipped flavors against linking `internal/test/plugins`. `internal/test/plugins/fakecopy/` disposition is resolved in Choice C-1 below. |
| Two bug fixes from `4c1bcda647` | `internal/component/plugin/sender.go` (`issuerKind`, `EngineSender` vs `SenderOf`), `internal/component/bgp/plugins/cmd/update/cursor.go` (`cursorID` struct) | Genuine defects fixed independently of VRF copies: a plugin named `engine` must not match `EngineSender`, and stopping `name` must not clear update cursors of `name:x`. |
| `bgp-role` state de-globalization | `internal/component/bgp/plugins/role/run.go` (`roleRun`) | Clean per-run state encapsulation with no package-level mutable state; remains good hygiene under Option B2. |
| Phases 4a, 4b, and 4d VRF infrastructure | `internal/core/networkinstance/`, `internal/core/vrfnet/`, `internal/core/vrffollow/`, `internal/core/network/instance_endpoints.go`, `internal/component/config/listener_instance.go`, `internal/component/ssh/listener_open.go`, `internal/plugins/networkinstance/`, `internal/component/iface/`, `internal/component/sysrib/`, `internal/plugins/fib/`, `internal/plugins/static/`, `internal/plugins/policyroute/`, `internal/component/bfd/` | Core Linux VRF dataplane, `vrffollow`, kernel routing tables, VRF listener endpoints (using `networkinstance.Scope`), and already-completed single-process VRF-aware subsystems. |
| Single-process VRF config and command fields | `rpc.ConfigSection.NetworkInstance`, `rpc.ExecuteCommandInput.Instance`, `transaction.ConfigOperation.NetworkInstance`, `config.DeclaredRootEntries`, `network/instance/*/<block>` wildcard root delivery | Core Option B2 contract carrying the target network instance of a config block, operator command, or decomposed operation to a single VRF-aware plugin. |

## Required Reading

### Architecture Docs
- [ ] `plan/records/ruling-vrf-single-process-protocols.md` - Owner ruling establishing Option B2 and abandoning Option A
  → Decision: Every Ze built-in routing plugin runs as one VRF-aware process; external plugins pin to a VRF by unique endpoint name; no `(instance, name)` composite process keys exist.
  → Constraint: Do not leave a hybrid layer or fallback carrying both composite keys and single-name keys (`ai/rules/no-layering.md`).
- [ ] `ai/doors/system.md` - Platform-wide boundaries, `pkg/` public API, and process boundary rules
  → Constraint: `pkg/plugin/rpc` changes (`ConfigOperation.OwnerInstance` removal) are published contract changes and must update companion docs in the same diff.
- [ ] `docs/architecture/module-tiers.md` - Core tier placement and `internal/le/arch/testonly` reserved test-only package list
  → Constraint: Removing `internal/core/instancekey/keytest` requires removing its entry from `internal/le/arch/testonly/testonly.go` and `docs/architecture/module-tiers.md`; `internal/core/networkinstance` sits in core with no upward imports and no `slogutil` dependency, so `vrfnet` may import it for `Scope` without cycle.
- [ ] `docs/architecture/plugin/plugin-system.md` - Plugin registration, `ConfigRoots` wildcard `network/instance/*/<block>` delivery, Option B2 ruling row, and plugin lifecycle
  → Constraint: Preserve `DeclaredRootEntries` and `network/instance/*/<block>` section delivery while removing Option A copy references and composite-key lookups.
- [ ] `docs/architecture/api/process-protocol.md` - 5-stage startup protocol, TLS auth, exclusive claims, and routing activation
  → Constraint: Restore sections modified by `4c1bcda647`..`58cd6310d4` back to single-name process identity while keeping `cf6f27bf43` protocol doc corrections.
- [ ] `docs/architecture/config/transaction-protocol.md` and `docs/architecture/config/apply-ordering.md` - Config transaction participants, rollback dependency tiers, and apply ordering
  → Constraint: Remove `owner-instance` and per-copy participant prose while keeping `ConfigOperation.NetworkInstance` and per-instance operation planning.
- [ ] `docs/architecture/iface/management.md` and `docs/architecture/bfd.md` - VRF endpoint and `vrffollow.Listener` contracts
  → Constraint: `vrfnet.Endpoint` and `vrffollow.Listener` preserve exact zero-value refusal (`ErrUnstatedScope`), `DefaultScope` vs `NamedScope`, and `ScopeFromWire`/`Wire` semantics after `Scope` moves into `internal/core/networkinstance`.
- [ ] `docs/architecture/testing/runner-architecture.md` - Test-only plugin fixtures (`fakecopy`)
  → Constraint: Update or remove the `fakecopy` section in sync with Choice C-1.

**Key insights:**
- Five Phase 4b surfaces (`vrfnet/endpoint.go`, `network/instance_endpoints.go`, `config/listener_instance.go`, `ssh/listener_open.go`, `vrffollow/listener_test.go`, plus `cmd/ze/hub/listener_endpoints_test.go`) import `internal/core/instancekey` solely for `Scope`, never for plugin `Key`. Moving `Scope` into `internal/core/networkinstance` introduces zero import cycles (`networkinstance` imports only leaf packages and never `slogutil` or `vrfnet`), allowing complete deletion of `internal/core/instancekey/`.
- `4c1bcda647` and `5e64287272` mechanically updated 9 RFC-tagged test functions across 8 files (plus 4 weakening-gated tests across `4c1bcda647`, `5e64287272`, and `aadafdb6c1`); reverting those call forms back to single-name requires independent `ze-test-judge` approval and fresh RFC discrimination checks (`ai/META-DECISIONS.md`, "Test changes", and `ai/rules/rfc-compliance.md`).
- The second preserved bug fix from `4c1bcda647` lives in `internal/component/bgp/plugins/cmd/update/cursor.go` (`cursorID` struct separating process name and peer selector), not `internal/component/bgp/reactor/`.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/core/instancekey/instancekey.go` - Defines `Scope` and `Key` value types, `Default`, `Named`, `FromWire`, `Wire`, `New`, `Validate`, and `Compare` for composite `(instance, name)` plugin identity.
- [ ] `internal/core/networkinstance/config.go` - Defines `ConfigRoot`, `InstanceListKey`, and `ParseConfig`/`ParseMap` using only leaf core packages (`configvalue`, `opererr`, `textbuf`; zero `slogutil` or `vrfnet` dependency).
- [ ] `internal/core/vrfnet/endpoint.go` - Holds `Endpoint{scope instancekey.Scope, address string}` with `NewEndpoint`, `Validate`, `Scope`, `Address`, `Device`, and `String`.
- [ ] `internal/core/vrffollow/listener.go` - Follows VRF device lifecycle for TCP listeners using `vrfnet.Endpoint` (tests in `internal/core/vrffollow/listener_test.go` construct scopes with `instancekey.Named`, `instancekey.Default`, and assert `instancekey.ErrUnstated`).
- [ ] `internal/core/network/instance_endpoints.go` - `DefaultInstanceEndpoints` and `DefaultInstanceAddresses` wrap `vrfnet.NewEndpoint(instancekey.Default(), address)`.
- [ ] `internal/component/config/listener_instance.go` - `ServerEndpoint.Endpoint()` calls `instancekey.FromWire(named)` and `vrfnet.NewEndpoint(scope, e.Listen())`.
- [ ] `internal/component/ssh/listener_open.go` - `placedListener` stores `instancekey.Scope` and `defaultInstanceEndpoints` calls `vrfnet.NewEndpoint(instancekey.Default(), address)`.
- [ ] `internal/component/plugin/instance_key.go` - Defines `DefaultKey`, `KeyIn`, and `ConfigKey` wrapping plugin names in `instancekey.Key`.
- [ ] `internal/component/plugin/sender.go` - Defines `Sender` holding `issuerKind` (`issuerUnset`, `issuerOperator`, `issuerEngine`, `issuerProcess`) and `key instancekey.Key`; separates `EngineSender` from process senders named `engine`.
- [ ] `internal/component/bgp/plugins/cmd/update/cursor.go` - Defines `cursorID{process instancekey.Key, peer string}` and `clearCursorsOf` so stopping process `name` never clears cursors of `name:x`.
- [ ] `internal/component/plugin/process/manager.go` - Keys `ProcessManager` slots, `pluginMetrics.series`, stop records, respawn counts, late cleanup, and `GetRunning` / `Serving` lookups by `instancekey.Key`.
- [ ] `internal/component/plugin/server/server.go` - Keys `loadedPlugins`, `advertisedClaims` (`claimIn`), `bootRouting`, and restart/startup tracking by `instancekey.Key`.
- [ ] `internal/component/plugin/server/startup_claims.go` - Defines `claimIn{scope, token}` and scopes `advertiseClaims` and `UnheldRoles` by `instancekey.Scope`.
- [ ] `internal/component/plugin/server/source_policy.go` - `CaptureSourcePolicyOwnersOf` takes `[]instancekey.Key` and orders owners using `selectedPluginGraph`.
- [ ] `internal/component/plugin/ipc/tls.go` - Imports `instancekey` and binds TLS connect-back authentication tokens to `instancekey.Key`.
- [ ] `internal/component/plugin/registry/plugin_graph.go` - Defines `GraphNode{Key instancekey.Key, Implementation, Edges, PerInstance}` and `PluginGraph` resolving per-instance dependency edges.
- [ ] `internal/component/config/transaction/owner.go` - Reads `ConfigOperation.OwnerInstance` (`owner-instance`), builds `Participant.Key() (instancekey.Key, error)`, and formats copy labels.
- [ ] `internal/component/plugin/default_scope_callers_test.go` - Enforces an allowlist of 51 non-test files permitted to call `instancekey.Default()` for plugin lookups.
- [ ] `internal/le/arch/testonly/testonly.go` - Lists `internal/core/instancekey/keytest` in `Packages`.
- [ ] `pkg/plugin/rpc/types.go` - Declares `OwnerInstance *string` (`owner-instance,omitempty`) beside `NetworkInstance string` (`network-instance,omitempty`) on `ConfigOperation`.
- [ ] `internal/component/plugin/server/default_instance_bytes_test.go` and `internal/component/bgp/server/default_instance_bytes_test.go` - Record exact default-instance wire bytes for Stage 1, commit, `update-route`, process end, and peer state events (`cf6f27bf43`).
- [ ] `internal/test/plugins/all/all.go` and `internal/test/plugins/fakecopy/fakecopy.go`, `internal/test/plugins/fakecopy/program.go`, `internal/test/plugins/fakecopy/compiledin/register.go`, `internal/test/plugins/fakecopy/cmd/ze-fakecopy/main.go` - Test-only plugin added in `cf6f27bf43` to test Option A multi-copy plugin dispatch (`fakecopy-provider` / `fakecopy-shared`); rejects non-default `NetworkInstance` sections and has zero callers outside its own tree and `internal/test/plugins/all/all.go`.
- [ ] `internal/component/bgp/plugins/role/run.go` - Encapsulates per-run state in `roleRun` with no package-level mutable state.

**Behavior to preserve:**
- Default-instance wire bytes recorded by `TestDefaultInstanceKeepsItsBytes` in `internal/component/plugin/server/` and `internal/component/bgp/server/`.
- `Sender` distinguishes `OperatorSender`, `EngineSender`, and process senders (a plugin named `engine` never acquires `EngineSender` identity, and a zero `Sender` is refused fail-closed).
- Structured `cursorID` keys in `internal/component/bgp/plugins/cmd/update/cursor.go` prevent stopping process `name` from clearing cursors owned by `name:x`.
- `vrfnet.Endpoint`, `vrffollow.Listener`, `core/network`, `config.ServerEndpoint.Endpoint`, and `ssh.Server` keep exact default/named scope validation (`Validate` refuses zero `Scope` with `ErrUnstatedScope`, `ScopeFromWire(nil)` returns `DefaultScope()`, empty wire string is refused, `NamedScope("default")` is refused).
- `ConfigSection.NetworkInstance`, `ExecuteCommandInput.Instance`, `ConfigOperation.NetworkInstance`, `config.DeclaredRootEntries`, `network/instance/*/<block>` wildcard delivery, `bgp-role` `roleRun`, `TestNormalZeLinksNoInternalLe` `internal/test/plugins` guard, and all `4a`/`4b`/`4d` VRF behaviors remain intact.

**Behavior to change:**
- Move `Scope` (`DefaultScope`, `NamedScope`, `ScopeFromWire`, `Wire`, `Validate`, `IsDefault`, `Name`, `ErrUnstatedScope`, using `networkinstance.DefaultName` directly) into `internal/core/networkinstance` (new scope file) and migrate Phase 4b callers (`vrfnet`, `vrffollow`, `core/network`, `config`, `ssh`, `cmd/ze/hub/listener_endpoints_test.go`).
- Delete `internal/core/instancekey` (including `keytest`) and remove all composite `(instance, name)` plugin-process keys from `ProcessManager`, `Server`, `StartupCoordinator`, `plugin_graph`, `loadedPlugins`, `advertisedClaims`, TLS connect-back tokens, early plugin starts, `bgp/reactor`, `bgp/server`, `bgp/plugins/cmd`, `ddos`, `interoplab/bgp`, `flowspecdisconnect`, and `config/transaction` participants (`owner-instance`).
- Remove `internal/component/plugin/default_scope_callers_test.go`, `internal/component/plugin/instance_key.go`, and the `instancekey/keytest` entry in `internal/le/arch/testonly/testonly.go`.
- Execute Thomas's C-1 disposition for `internal/test/plugins/fakecopy/` (recommended: remove Option A `fakecopy` package tree and blank imports in `internal/test/plugins/all/all.go`).
- Restore documentation pages and source anchors edited by `e9e4bb77d0`..`58cd6310d4` to reflect single-name process identity.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Network-instance identity package | `internal/core/networkinstance/` (`DefaultName`, `Registry`, `Ref`) | Owns network-instance names, validation, table IDs, and `DefaultName` with zero upward or logging imports | Extends: hosts `Scope` migrated out of deleted `internal/core/instancekey` for `vrfnet.Endpoint` and listener callers |
| Composite plugin-copy key | `internal/core/instancekey/instancekey.go` (`Scope`, `Key`) | Pairs network instance with plugin name across process manager, server, TLS tokens, and transactions | Replaces (deletes): Option B2 runs one process per Ze built-in plugin and unique endpoint names for VRF-pinned external plugins; `Scope` moves to `internal/core/networkinstance` |
| Default-scope caller gate | `internal/component/plugin/default_scope_callers_test.go` (`TestDefaultScopeCallersAreNamed`) | Audits 51 non-test files calling `instancekey.Default()` across plugin code | Replaces (deletes): existed solely to track Option A composite-key migration phases |
| Single-name process manager and server | `internal/component/plugin/process/manager.go`, `internal/component/plugin/server/server.go` | Tracks running plugins, restarts, stops, loaded set, claims, tokens, and early starts (currently keyed by `instancekey.Key`) | Extends (restores): returns every map, lookup, and token table to single-name `string` keys |
| Typed command issuer | `internal/component/plugin/sender.go` (`Sender`, `EngineSender`, `OperatorSender`, `SenderOf`) | Separates operator, engine, and process issuers with `issuerKind` | Extends: keeps `issuerKind` and `EngineSender` separation while changing process identity from `instancekey.Key` to `string` |
| Structured update-cursor key | `internal/component/bgp/plugins/cmd/update/cursor.go` (`cursorID`) | Stores process and peer selector as separate struct fields so `name` never clears `name:x` | Extends: keeps two-field `cursorID` struct (`process string`, `peer string`) while replacing `instancekey.Key` with `string` |
| Wildcard network-instance config roots | `internal/component/config/declared_root.go` (`DeclaredRootEntries`) | Expands `network/instance/*/<block>` into per-instance `ConfigSection` and `ConfigOperation` entries | Does not apply (preserved unchanged): required by Option B2 single-process multi-VRF plugins |
| Default-instance byte baseline tests | `internal/component/plugin/server/default_instance_bytes_test.go`, `internal/component/bgp/server/default_instance_bytes_test.go` | Pins exact wire bytes of default-instance plugin exchanges | Does not apply (preserved unchanged): remains the regression guard for `spec-vrf-4e-1-bgp-vrf-foundation.md` |

## Design documents

Derived via `./le spec design documents spec plan/post-release/features/spec-vrf-4e-0-unwind-plugin-copies.md`: 231 design pages, 237 derived decision rows across 42 pages, 5 governing standards whose tagged test files are touched by the `Sender` / `ProcessManager` signature unwind, plus the Option B2 owner ruling record. Every row agrees (zero departures).

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `plan/records/ruling-vrf-single-process-protocols.md` | What Option B2 states | Owner ruling | "keeping plugin-host process management single-name with no `(instance, name)` composite process keys and no `declares-only` default copies." | agrees | Removes `internal/core/instancekey` (moving `Scope` into `internal/core/networkinstance`) and restores single-name process, token, startup, and transaction participant keys |
| `standards/rfc/short/rfc7084.md` | Compliance Checklist | Subsystems changed | "[RFC7084-4.2-24] [MUST NOT] WPD-7: By default, an IPv6 CE router MUST NOT initiate any dynamic routing protocol on its WAN interface. (§4.2)" | agrees | Restoring `Server.StartLoadedPlugin(name string)` keeps `TestRFC7084InterfaceOnlyConfigStartsNoRoutingProtocol` asserting the exact same condition with single-name plugin startup |
| `standards/rfc/short/rfc2918.md` | Compliance Checklist | Subsystems changed | "[RFC2918-4-3] [MUST] Otherwise, the BGP speaker shall re- advertise to that peer the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its outbound route filtering policy. (S4)" | agrees | Only the test-fixture `Sender` constructor argument type changes from `instancekey.Key` to `string`; route refresh behavior and replay assertions are unchanged |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | Subsystems changed | "[RFC4271-5.1.6-1] [MUST NOT] A BGP speaker that receives a route with the ATOMIC_AGGREGATE attribute MUST NOT make any NLRI of that route more specific (as defined in 9.1.4) when advertising this route to other BGP speakers. (§5.1.6)" | agrees | Only the test-fixture `Sender` constructor argument type changes from `instancekey.Key` to `string`; ATOMIC_AGGREGATE propagation behavior and assertions are unchanged |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | Subsystems changed | "[RFC4271-9-2] [SHALL] If the UPDATE message contains a feasible route, the Adj-RIB-In will be updated with this route as follows: if the NLRI of the new route is identical to the one the route currently has stored in the Adj- RIB-In, then the new route SHALL replace the older route in the Adj- RIB-In, thus implicitly withdrawing the older route from service. (§9)" | agrees | Only the test-fixture `Sender` constructor argument type changes from `instancekey.Key` to `string`; Adj-RIB-In implicit-withdrawal behavior and assertions are unchanged |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | Subsystems changed | "[RFC4271-9.2-1] [SHOULD NOT] A BGP speaker SHOULD NOT advertise a given feasible BGP route from its Adj-RIB-Out if it would produce an UPDATE message containing the same BGP route as was previously advertised. (§9.2)" | agrees | Only the test-fixture `Sender` constructor argument type changes from `instancekey.Key` to `string`; duplicate-UPDATE suppression behavior and assertions are unchanged |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | Subsystems changed | "[RFC4271-9.2-3] [MUST] If a route in Loc-RIB is excluded from a particular Adj-RIB-Out, the previously advertised route in that Adj-RIB-Out MUST be withdrawn from service by means of an UPDATE message (§9.1.3)" | agrees | Only the test-fixture `Sender` constructor argument type changes from `instancekey.Key` to `string`; Loc-RIB exclusion withdrawal behavior and assertions are unchanged |
| `standards/rfc/short/rfc7311.md` | Compliance Checklist | Subsystems changed | "[RFC7311-3.4.3-6] [MUST] Then, when R1 changes the next hop of a route from R2 to R1, the AIGP TLV value MUST be increased by a non-zero amount. (§3.4.3)" | agrees | Only the test-fixture `Sender` constructor argument type changes from `instancekey.Key` to `string`; AIGP TLV increment behavior and proof assertions are unchanged |
| `standards/rfc/short/rfc9234.md` | Compliance Checklist | Subsystems changed | "[RFC9234-4.2-2] [MUST] If the Roles do not correspond, the BGP speaker MUST reject the connection using the Role Mismatch Notification (code 2, subcode 11). (S4.2)" | agrees | Only the test-fixture `Sender` constructor argument type changes from `instancekey.Key` to `string`; BGP Role mismatch rejection behavior and assertions are unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | Subsystems changed | "Start interfaces first, then configured" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | Subsystems changed | "Start eligible routing protocols in" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | Subsystems changed | "Start configured SSH without waiting" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | Subsystems changed | "Stagger eligible routing protocol starts" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | Subsystems changed | "The three ordering decisions of" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | Subsystems changed | "Order BGP in the routing" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "we should use/store the hash" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "A fresh download generates the" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "The interactive CLI and config" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "The settings a client gives" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "Move them together with BGP" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "BFD client grammar across BGP," | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "A session editor (SSH, attached" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "The adoption offer is by" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "permission, the one typing the" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "Only the sessions of the" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "The config editor's session verbs" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "The allow and deny source" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "WireGuard, whose socket the kernel" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "is Ze's one named list" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "Refuse the commit: a deny," | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "may stand alone in any" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "A deny, drop or reject" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "The row above that begins" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "Every named definition a config" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "An address group names each" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "A list may name a" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "Keep `address-group` with `cidr`, `port-group`" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "A nonempty group with no" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "The longest matching prefix wins" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "Equal-length matches on both service" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "A management access change that" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "root against data-plane pruning at" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "Investigate chained set lookups and" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "An address group has at" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "accepts HTTP and HTTPS without" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "modifier for the complement of" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "Refuse inversion on an empty" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "The 2026-12-12 row above is" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "{ address-pair-group <name> { pair" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "as a 6th mutually exclusive" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "The two 2026-12-18 rows above" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "When the same YANG structure" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "for the fixed MSS in" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "Every service that contacts a" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "The source address of the" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "Ze has no built-in server." | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "An IPsec peer that Ze" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "Completion lists the well-known public" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "On a service that binds" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Subsystems changed | "root protection row above stands" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | Subsystems changed | "With no daemon running, a" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | Subsystems changed | "BGP filters and capability plugins," | agrees | Directly implements the Option B2 single-name plugin-host unwind by removing composite `(instance, name)` keys |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "The pipe wins: a command" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "of the command before it." | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "When BGP graceful restart is" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "output, a record holding scalar" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "declared pipes away from sibling" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "MTU, MAC address, and interface/IP" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "stay: they change the machine's" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "Each operational subject owns one" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "are standard pipe commands across" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "fits the terminal horizontally. Ze" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "Identity-keyed maps no longer exist" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "field names across all five" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "Uniform route payload shape and" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "keys declares one default selector:" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "When the one word typed" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "A word left over after" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "Every command declares, for each" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "key has the BGP address" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "Before the first release Ze" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "A command may not register" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "A configured object whose name" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "The one word typed after" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "is pre-processing: it narrows the" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "The BGP peers are their" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "answers the peer rows themselves," | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "answers the BGP summary as" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "the state cell of each" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "names the configured peer in" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "Every operational JSON key and" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "The key still accepts peer" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "Thomas said (voice-transcribed) “we also" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "selects peers in remote AS" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "selects a configured name only." | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/commands.md` | Design decisions | Subsystems changed | "A named commit holds announcements" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/le-tooling.md` | Design decisions | Subsystems changed | "for each release. Project pages" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/le-tooling.md` | Design decisions | Subsystems changed | "Use the feature catalogue for" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/le-tooling.md` | Design decisions | Subsystems changed | "Validate rendered examples using the" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/le-tooling.md` | Design decisions | Subsystems changed | "For Codex CLI, use the" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/aaa-tacacs.md` | Design decisions | Subsystems changed | "A RADIUS or TACACS+ server" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | Subsystems changed | "modifies an existing config line" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | Subsystems changed | "Everything on the bus is" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | Subsystems changed | "list written on a participant" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | Subsystems changed | "list limits who may address" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | Subsystems changed | "A send and a receive" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | Subsystems changed | "What is written on the" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | Subsystems changed | "The bus does not arbitrate" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | Subsystems changed | "One display shows every registered" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | Subsystems changed | "Keep allowing plaintext gNMI on" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | Subsystems changed | "REST, gRPC and gNMI give" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | Subsystems changed | "Route distribution that is not" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | Subsystems changed | "An origin NLRI that carries" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | Subsystems changed | "The dissemination role graph is" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | Subsystems changed | "An API config session (REST," | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "A commit fails when it" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "A configuration that holds such" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "The VPP firewall verifier, not" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "Every data-plane selector names the" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "BGP egress next-hop rewriting belongs" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "Egress export chains configure next-hop" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "are BGP engine steps compiled" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "Within an export chain, explicit" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "{ rule <name> { set" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "applies only to forwarded routes" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "Every automatic filter-chain member Ze" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "Ze always starts. The configuration" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "The rule of 2026-11-23 above," | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "The two rows of 2026-11-26" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "Each plugin registers its own" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "fails at boot, ze keeps" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "Keep existing plugin failure handling." | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "reaches the peers without the" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "The two reactor commands that" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "An incomplete BGP peer definition," | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "An accepted configuration commit retries" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "are leaf-lists, so the config" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "Table-0 MPLS ingress pushes flow" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "promises: every authorization store the" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "A BGP prefix-list entry may" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "Ze accepts by default a" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "Ze never starts with a" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/core-design.md` | Design decisions | Subsystems changed | "The two 2026-11-26 and 2026-11-29" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/fleet-config.md` | Design decisions | Subsystems changed | "A reload that changes the" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/fleet-config.md` | Design decisions | Subsystems changed | "Thomas chose “Allow first provisioning" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/mcp/overview.md` | Design decisions | Subsystems changed | "MCP gives no access to" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/web-interface.md` | Design decisions | Subsystems changed | "No default: refuse to start" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/web-interface.md` | Design decisions | Subsystems changed | "Login form + session cookie" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/web-interface.md` | Design decisions | Subsystems changed | "Gate the JSON API under" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/web-interface.md` | Design decisions | Subsystems changed | "Enforce each authenticated user's RBAC" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/web-interface.md` | Design decisions | Subsystems changed | "A browser that presents no" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/web-interface.md` | Design decisions | Subsystems changed | "The shared-secret authentication mode, and" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/web-interface.md` | Design decisions | Subsystems changed | "The looking glass is a" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/web-interface.md` | Design decisions | Subsystems changed | "The RFC 8522 API follows" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | Subsystems changed | "is a dependent gate of" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | Subsystems changed | "Every shipped optional feature is" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | Subsystems changed | "The short form at the" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | Subsystems changed | "A list the printer groups" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | Subsystems changed | "A validation hint whose line" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | Subsystems changed | "A deactivated list entry never" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | Subsystems changed | "refuses a config name the" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | Subsystems changed | "of a BGP peer, a" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | Subsystems changed | "A BGP configuration where the" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | Subsystems changed | "A duplicate watchdog route, or" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/storage-backends.md` | Design decisions | Subsystems changed | "Configuration restore uses the active" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/storage-backends.md` | Design decisions | Subsystems changed | "During a live configuration restore," | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/storage-backends.md` | Design decisions | Subsystems changed | "Keep the BGP graceful-restart marker" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | Subsystems changed | "The token-position rule for operational" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | Subsystems changed | "The BGP Egress Peer Engineering" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/process-protocol.md` | Design decisions | Subsystems changed | "Every engine operation names the" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/process-protocol.md` | Design decisions | Subsystems changed | "Engine-to-plugin event delivery never drops" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/process-protocol.md` | Design decisions | Subsystems changed | "At boot, a plugin that" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/api/process-protocol.md` | Design decisions | Subsystems changed | "Narrow exception to the 2026-11-23" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Subsystems changed | "The looking glass may serve" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Subsystems changed | "The web and looking glass" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Subsystems changed | "A certificate that cannot be" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Subsystems changed | "mode the RFC 8522 API" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/environment.md` | Design decisions | Subsystems changed | "Whenever a setting has an" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/environment.md` | Design decisions | Subsystems changed | "Configuration settings remain in their" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/environment.md` | Design decisions | Subsystems changed | "The precedence order in the" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/environment.md` | Design decisions | Subsystems changed | "An environment-only bootstrap variable (with" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/environment.md` | Design decisions | Subsystems changed | "Syslog accepts hostnames as well" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/environment.md` | Design decisions | Subsystems changed | "{ log { ... }" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/environment.md` | Design decisions | Subsystems changed | "supports multiple syslog hosts (each" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/resolve.md` | Design decisions | Subsystems changed | "Ze itself never reads or" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/resolve.md` | Design decisions | Subsystems changed | "Ze CLI commands obtain their" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/resolve.md` | Design decisions | Subsystems changed | "Local CLI DNS configuration lives" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/cli/command-completion.md` | Design decisions | Subsystems changed | "key that declares a value" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/address-group-owner.md` | Design decisions | Subsystems changed | "with an address group: a" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/address-group-owner.md` | Design decisions | Subsystems changed | "Move the bounded change log" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/system-update.md` | Design decisions | Subsystems changed | "A Ze release is named" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/config/system-update.md` | Design decisions | Subsystems changed | "R in YY.WW.DR is the" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/fleet-interface.md` | Design decisions | Subsystems changed | "The proposed alarm defaults apply" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/fleet-interface.md` | Design decisions | Subsystems changed | "Thomas chose the following rule" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/fleet-interface.md` | Design decisions | Subsystems changed | "When a critical alarm becomes" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/fleet-interface.md` | Design decisions | Subsystems changed | "For Force complete on a" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/fleet-interface.md` | Design decisions | Subsystems changed | "Thomas chose “Add the device" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/fleet-interface.md` | Design decisions | Subsystems changed | "Do not build the fleet" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/provisioning/image-server.md` | Design decisions | Subsystems changed | "An enabled image server names" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | Subsystems changed | "Ze excludes BGP route-flap dampening" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | Subsystems changed | "Interface and neighbor change re-advertisement" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | Subsystems changed | "The unit of an interface" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | Subsystems changed | "A peer's link scope is" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | Subsystems changed | "A commit that removes an" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | Subsystems changed | "The loss of its local" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | Subsystems changed | "RIB code the reactor code" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/features/interfaces.md` | Design decisions | Subsystems changed | "claims every discovered device by" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/features/interfaces.md` | Design decisions | Subsystems changed | "takes only an explicit answer:" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/features/interfaces.md` | Design decisions | Subsystems changed | "MTU, MAC address, and interface/IP" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/route-selection.md` | Design decisions | Subsystems changed | "The BGP RIB resolves next" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/update-building.md` | Design decisions | Subsystems changed | "Gate draft-simpson 0x0800 FlowSpec MP_REACH" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/update-building.md` | Design decisions | Subsystems changed | "A condition-flip rebuild of a" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | Subsystems changed | "plugin) runs inside the daemon" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/testing/interop.md` | Design decisions | Subsystems changed | "Each Docker interop suite and" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/testing/interop.md` | Design decisions | Subsystems changed | "End the historical 4.2 api-flow" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/testing/interop.md` | Design decisions | Subsystems changed | "Repair the scoped VPN helper" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/appliance/self-update.md` | Design decisions | Subsystems changed | "The automatic update is for" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/fleet-alarms.md` | Design decisions | Subsystems changed | "For a declared device that" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/features/dns-resolver.md` | Design decisions | Subsystems changed | "Ze itself never reads or" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | Subsystems changed | "An install of Ze that" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | Subsystems changed | "The launcher runs the latest" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | Subsystems changed | "The systemd unit that ze" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | Subsystems changed | "Old versions are kept: installing" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | Subsystems changed | "The version commands take the" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | Subsystems changed | "There is no install.sh. The" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | Subsystems changed | "Ze does not require root" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | Subsystems changed | "A first-release version directory holds" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | Subsystems changed | "On vendor Linux kernels, the" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/exabgp-bridge.md` | Design decisions | Subsystems changed | "answers a route refresh the" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/exabgp-bridge.md` | Design decisions | Subsystems changed | "Use the 5.0 format for" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/exabgp-bridge.md` | Design decisions | Subsystems changed | "An ExaBGP script is an" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/exabgp-bridge.md` | Design decisions | Subsystems changed | "The routes of a migrated" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/exabgp-bridge.md` | Design decisions | Subsystems changed | "UPDATE delivery at Stage 5" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | Subsystems changed | "The RIB owes no order" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Subsystems changed | "Static policy groups hold values" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Subsystems changed | "All firewall tables referencing a" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Subsystems changed | "Refresh the shared expiry of" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Subsystems changed | "The 2026-12-13 cross-table row above" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Subsystems changed | "group entries and remaining timeouts" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | Subsystems changed | "Record the exact count, latest" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/meta/role.md` | Design decisions | Subsystems changed | "Follow the RFC, BIRD and" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | Subsystems changed | "A peer filtered by IRR" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | Subsystems changed | "Lists refresh at the configured" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/guide/graceful-restart.md` | Design decisions | Subsystems changed | "Graceful Restart and Long-Lived Graceful" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/guide/graceful-restart.md` | Design decisions | Subsystems changed | "Preserve LLGR_STALE on every further" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |
| `docs/guide/graceful-restart.md` | Design decisions | Subsystems changed | "Toward an IBGP neighbour without" | agrees | Internal single-name plugin-key unwind leaves this decision unchanged |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Plugin startup, TLS connect-back authentication, event/command dispatch, and config transaction orchestration inside `cmd/ze/hub`, `internal/component/plugin/`, and `internal/component/config/transaction/`.
- Listener endpoint construction and VRF device following inside `internal/core/networkinstance`, `internal/core/vrfnet`, `internal/core/vrffollow`, `internal/core/network`, `internal/component/config`, and `internal/component/ssh`.

### Transformation Path
1. Hub and plugin server select configured and auto-loaded endpoints by unique endpoint `string` name (no `instancekey.Key` wrapper).
2. `ProcessManager`, `StartupCoordinator`, `plugin_graph`, `loadedPlugins`, `advertisedClaims`, early declared-YANG starts, and TLS token auth index every running plugin process by single `string` name.
3. Config transaction `Participant` and `ConfigOperation` identify their owning plugin by single `Owner` name (`owner-instance` removed), while `ConfigSection.NetworkInstance` and `ConfigOperation.NetworkInstance` continue to carry the target VRF of a config block or operation.
4. `Sender` carries `issuerKind` plus single-name `string` process name across `plugin/server` and `bgp/reactor`, and `update/cursor.go` keys stateful replay cursors by two-field `cursorID` (`process string`, `peer string`).
5. Listener endpoint builders (`config.ServerEndpoint.Endpoint`, `network.DefaultInstanceEndpoints`, `ssh.defaultInstanceEndpoints`) construct `networkinstance.Scope` (`DefaultScope`, `NamedScope`, `ScopeFromWire`) and pass it into `vrfnet.NewEndpoint` and `vrffollow.Listen`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Hub ↔ Plugin Process Manager / Server | Single-name `string` endpoint identity for boot, early declared starts, reload, and restart | Yes |
| Engine ↔ External Plugin (TLS Auth) | Per-plugin random token mapped to single `string` plugin name | Yes |
| Plugin Server ↔ Config Transaction Coordinator | `Participant.Name` and `ConfigOperation.Owner` as single `string`; `ConfigOperation.NetworkInstance` retained for target VRF | Yes |
| Plugin Server ↔ BGP Reactor / Update Cursor | `plugin.Sender` with `issuerKind` and single-name `string` process identity; structured `cursorID` preserved | Yes |
| Config / SSH / Network ↔ `vrfnet` / `vrffollow` | `networkinstance.Scope` (migrated from `instancekey.Scope`) carried inside `vrfnet.Endpoint` | Yes |

### Changed-Wire Census

No externally visible default-instance wire bytes change: `owner-instance` (`58cd6310d4`) was added with `omitempty` and never populated for any live plugin because all plugins ran in `default`. Removing `owner-instance` from `pkg/plugin/rpc.ConfigOperation` and `internal/component/config/transaction` payloads deletes an unused Option A wire field before any release ships, while preserving `network-instance` on `ConfigSection`, `ConfigOperation`, and `ExecuteCommandInput`.

**Search evidence:** Ran `rg -n "owner-instance|OwnerInstance" --glob '!plan/**' --glob '!backups/**' --glob '!vendor/**' .` across all languages (Go, YANG, shell, Python, tests, docs). Positive control confirmed active hits in `pkg/plugin/rpc/types.go` (`ConfigOperation.OwnerInstance`), `internal/component/config/transaction/types.go` (14 payload structs), `internal/component/config/transaction/owner.go` (`ownerScope`, `ownerKey`, `OwnerOf`, event `Scope()`, ack `Key()`), `internal/component/config/transaction/operation.go`, `orchestrator.go`, `executor.go`, `owner_test.go`, `commit_participant_test.go`, `docs/architecture/api/process-protocol.md`, and `docs/architecture/config/transaction-protocol.md`. Zero hits in any shell script, Python script, YANG module, `pkg/plugin/sdk/`, `internal/plugins/`, or `test/` `.ci` fixture. Also verified `network-instance` positive controls remain intact on `rpc.ConfigSection.NetworkInstance`, `rpc.ConfigOperation.NetworkInstance`, and `rpc.ExecuteCommandInput.Instance`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `config-operation` JSON (`owner-instance`) | writer | `pkg/plugin/rpc/types.go` (`ConfigOperation.OwnerInstance`), `internal/component/config/transaction/operation.go` (`SectionApplyNode`) | `rg "owner-instance\|OwnerInstance"` matched `pkg/plugin/rpc/types.go` (`ConfigOperation.OwnerInstance`) and `internal/component/config/transaction/operation.go` (`SectionApplyNode`) | Remove `OwnerInstance` (`owner-instance`); preserve `NetworkInstance` (`network-instance`); verified by `TestDefaultInstanceKeepsItsBytes` |
| `config-operation` JSON (`owner-instance`) | reader | `internal/component/config/transaction/owner.go` (`OwnerOf`, `operationOwner`), `internal/component/config/transaction/operation.go` (`ValidateOperations`) | `rg "owner-instance\|OwnerInstance"` matched `internal/component/config/transaction/owner.go` (`OwnerOf`) and `internal/component/config/transaction/operation.go` (`ValidateOperations`) | Delete `owner.go` and `ownerScope` checks; read `op.Owner` directly as single-name string |
| `config-operation` JSON (`owner-instance`) | reader (outside repository / SDK plugins) | `pkg/plugin/sdk/` and third-party external plugins speaking `ze-plugin-callback:config-operation-*` | `rg "owner-instance\|OwnerInstance"` returned zero hits in `pkg/plugin/sdk/` and `internal/plugins/`; `58cd6310d4` never emitted `owner-instance` on the default instance | No external plugin ever received or parsed `owner-instance`; default-instance JSON bytes remain identical (`TestDefaultInstanceKeepsItsBytes`) |
| Transaction stream events & acks JSON (`owner-instance`) | writer | `internal/component/config/transaction/types.go` (`VerifyEvent`, `ApplyEvent`, `ConfigOperationDecomposeEvent`, `ConfigOperationCommitEvent`, `ConfigOperationRollbackEvent`, `*Ack`), `orchestrator.go`, `executor.go` | `rg "owner-instance\|OwnerInstance"` matched all 14 payload structs in `types.go` plus `orchestrator.go` (`emitVerify`, `emitApply`) and `executor.go` (`sendCommit`, `rollbackOperation`) | Remove `OwnerInstance` field from all 14 transaction payload structs; `Plugin` and `Owner` identify the participant by single name |
| Transaction stream events & acks JSON (`owner-instance`) | reader | `internal/component/config/transaction/owner.go` (`Scope`, `Key`, `ackOwner`, `answersFor`), `internal/component/config/transaction/executor_ack.go` | `rg "owner-instance\|OwnerInstance"` matched `owner.go` (`Scope`, `Key`, `ackOwner`) and `executor_ack.go` | Remove `owner.go` methods; match acks by `Plugin` single-name string directly |

### Integration Points
- `internal/core/networkinstance` (`Scope`, `DefaultScope`, `NamedScope`, `ScopeFromWire`, `ErrUnstatedScope`) — new scope file hosting the instance-scope value type for `vrfnet.Endpoint`, `vrffollow.Listener`, `core/network`, `config`, and `ssh`, reusing `networkinstance.DefaultName` directly with zero import cycle.
- `internal/le/arch/testonly/testonly.go` (`Packages`) — remove `"internal/core/instancekey/keytest"` entry when deleting `internal/core/instancekey`.
- `internal/component/plugin/registry/plugin_graph.go` — simplify `PluginGraph` and `GraphNode` to single-name `string` keys without `instancekey.Scope` or `PerInstance`, shared by `plugin/server` and `config/transaction`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Hub -> `plugin/manager` -> `plugin/server` -> `plugin/process` -> `plugin/ipc` -> `config/transaction` all resolve single-name `string` keys; `config` / `core/network` / `ssh` -> `networkinstance.Scope` -> `vrfnet.Endpoint` -> `vrffollow.Listen` with zero import cycle (`./le arch tier check` green) |
| No unintended coupling (components stay isolated) | Yes | `internal/core/networkinstance` imports only core leaf packages (zero `slogutil`, `vrfnet`, `network`, or component imports); `internal/core/instancekey` deleted completely |
| No duplicated functionality (extends existing, does not recreate) | Yes | `networkinstance.Scope` reuses `networkinstance.DefaultName` directly, eliminating the duplicate `"default"` constant that `instancekey` held |
| Zero-copy preserved where applicable (refs, not copies) | Yes | `Scope.Validate()` proven 0 allocs/op (`TestEndpointScopeInNetworkInstance`); default-instance wire bytes unchanged (`TestDefaultInstanceKeepsItsBytes`) |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | No new commands, views, families, or central switches added; `fakecopy` test-only registrations removed cleanly in `23951afd12` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Removed `"internal/core/instancekey/keytest"` from `internal/le/arch/testonly/testonly.go::Packages` and removed Option A allowlist `default_scope_callers_test.go`; zero new hardcoded lists introduced |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | No uncommitted or committed `4a`/`4b`/`4d` code outside the 6 Option A commits depends on `internal/core/instancekey` | `git log --stat` of `e9e4bb77d0`..`58cd6310d4` and `default_scope_callers_test.go` | Must migrate any non-Option-A caller to `internal/core/networkinstance` before deleting `instancekey` | Repo-wide `rg "internal/core/instancekey"` during DESIGN found 5 Phase 4b surfaces (`vrfnet/endpoint.go`, `network/instance_endpoints.go`, `config/listener_instance.go`, `ssh/listener_open.go`, `vrffollow/listener_test.go`, plus `cmd/ze/hub/listener_endpoints_test.go`) importing `instancekey.Scope` only (never `Key`). Verified zero import cycle for `vrfnet` -> `networkinstance`. Resolved in design by moving `Scope` into `internal/core/networkinstance` and migrating all Phase 4b callers | broken |
| A-2 | Live session `c5203e3f-4412-4379-9a32-a98003c9a3ad` is stopped and its abandoned Option A working-tree files are cleared before `4e-0` implementation starts | Main session status report, `git status`, and `tmp/delete-vrf-option-a.sh` | Concurrent edits would conflict or re-introduce Option A plumbing | Verified `tmp/delete-vrf-option-a.sh` and backups at `backups/work-option-a-20261225.patch` / `backups/option-a-untracked-20261225/`, plus 2 additional dirty doc files (`docs/architecture/config/apply-ordering.md`, `docs/architecture/config/transaction-protocol.md` — 25 modified + 2 untracked total) to clear before claiming `4e-0` | confirmed |
| A-3 | `fakecopy` (`cf6f27bf43`) can be removed or trimmed without weakening `TestDefaultInstanceKeepsItsBytes` | Read `internal/test/plugins/fakecopy/fakecopy.go` and `default_instance_bytes_test.go` | Keep or adjust test wiring if any test outside Option A references `fakecopy` | Repo-wide `rg "fakecopy"` during DESIGN confirmed zero callers outside `internal/test/plugins/fakecopy/`, `internal/test/plugins/all/all.go`, `internal/test/README.md`, and `docs/architecture/testing/runner-architecture.md`; `TestDefaultInstanceKeepsItsBytes` does not import `fakecopy` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Accidentally reverting the two real bug fixes from `4c1bcda647` (`EngineSender` vs plugin named `engine` in `internal/component/plugin/sender.go`; `name` vs `name:x` update-cursor prefix collision in `internal/component/bgp/plugins/cmd/update/cursor.go`) | `sender_issuer_test.go` or `update/cursor_test.go` fails or loses coverage | Keep explicit unit tests for both bug fixes (`TestSenderDistinguishesEngineFromPluginNamedEngine`, `TestUpdateCursorKeyIsolatesColonSuffix`) and preserve `issuerKind` and two-field `cursorID` struct when removing `instancekey.Key` |
| R-2 | Reverting mechanical `instancekey` call forms in the 9 RFC-tagged test functions (8 files) and 4 weakening-gated tests triggers the RFC-tag guard / weakening gate | Pre-commit gate or `./le rfc check` refuses unapproved RFC test edits | Obtain independent `ze-test-judge` approval (`RFC-approved:` and `Weakening-approved:` trailers) and re-run `./le rfc record` / `./le rfc check` for all 8 affected discrimination JSON files |
| R-3 | Migrating `Scope` from `internal/core/instancekey` to `internal/core/networkinstance` could introduce an import cycle through `vrfnet` -> `slogutil` or alter zero-value refusal semantics | Build cycle error or failing `vrfnet`/`vrffollow`/`ssh` tests | Verified `internal/core/networkinstance` imports only leaf packages (`configvalue`, `configtext`, `iface/ifacekind`, `iprule`, `naming`, `opererr`, `policygroup`, `textbuf`) and zero `slogutil`/`vrfnet`/`network`/`ssh` imports; port `instancekey_test.go` scope tests verbatim to `internal/core/networkinstance` and verify `ErrUnstatedScope`, `DefaultScope`, `NamedScope`, `ScopeFromWire`, and `Wire` |
| R-4 | Reverting symbol renames from `4c1bcda647` (`RegisterPluginCleanup`, `RecordStop`, `RestartReenabled`, `creditAPIReadyContext`, `CaptureSourcePolicyOwnersOf`, `OriginIntakeOwnerOf`) breaks `<!-- source: -->` anchors in `docs/guide/*.md`, `docs/features/plugins.md`, `docs/plugin-development/protocol.md`, or `ai/patterns/registration.md` | `./le doc check all` reports dead source anchors | Keep the full list of docs touched by `e9e4bb77d0`..`58cd6310d4` in the Documentation Update Checklist and run `./le doc check all` in the final phase |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Plugin startup, TLS auth, reload/rollback transactions, BGP reactor command authorization (`Sender`), VRF listener endpoints (`vrfnet`/`vrffollow`/`ssh`), or `./le arch tier check` fail to compile or fail tests |
| How is it reverted? | Standard git history preserves all six Option A commits; Option B2 is an owner ruling so forward-fix rather than re-layering |
| Who else touches this path? | Live Option A session `c5203e3f-4412-4379-9a32-a98003c9a3ad` (must be stopped and its 25 modified + 2 untracked files cleared first); `spec-vrf-4e-1-bgp-vrf-foundation.md` depends on `4e-0` landing cleanly |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Daemon plugin startup, Stage 1-5 handshake, and default-instance config transaction | → | Single-name `ProcessManager`, `Server`, `ipc`, and `TxCoordinator` | `TestDefaultInstanceKeepsItsBytes` (`internal/component/plugin/server` & `internal/component/bgp/server`) |
| BGP command dispatch & replay cursor cleanup | → | Single-name `plugin.Sender` (`issuerKind`) & structured `update.cursorID` | `TestSenderDistinguishesEngineFromPluginNamedEngine` (`internal/component/plugin`) & `TestUpdateCursorKeyIsolatesColonSuffix` (`internal/component/bgp/plugins/cmd/update`) |
| VRF listener endpoint config extraction & SSH/vrffollow bind | → | `networkinstance.Scope` -> `vrfnet.NewEndpoint` -> `vrffollow.Listen` & `ssh.Server` | `TestEndpointScopeInNetworkInstance` (`internal/core/networkinstance`) & `TestListenerSurvivesDevice` (`internal/core/vrffollow`) |
| Multi-VRF wildcard config delivery & per-instance operation planning | → | `config.DeclaredRootEntries` -> `plugin/server` -> `config/transaction` (`ConfigOperation.NetworkInstance`) | `TestInstanceBlockKeepsItsOwner` & `TestInstanceOperationsArePlannedApart` (`internal/component/plugin/server`) |
| Operator plugin restart/removal lifecycle end-to-end | → | Hub -> `PluginManager` -> `Server` -> `ProcessManager` (single-name) | `test/plugin/plugin-restart-removed-down.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Single-name plugin host and transaction lookup across `ProcessManager`, `Server`, `StartupCoordinator`, `ipc`, `manager`, `registry.PluginGraph`, and `config/transaction`, verified by compiling all packages and running `./le arch tier check` | Every running plugin process, TLS connect-back token, early declared-YANG start, loaded set entry, advertised claim, restart controller, stop record, metrics series, and config-transaction participant is keyed and resolved by its single `string` plugin name; `internal/core/instancekey` (including `keytest`), `internal/component/plugin/instance_key.go`, `internal/component/plugin/default_scope_callers_test.go`, and `owner-instance` on RPC/transaction payloads are deleted; `./le arch tier check` exits 0 | Historical records (`plan/records/`, `plan/learned/`, `backups/`, git history) may still mention `instancekey` or `owner-instance` as historical facts; zero live Go imports, YANG fields, or active architecture prose survive |
| AC-2 | Phase 4b VRF listener endpoint resolution (`config.ServerEndpoint.Endpoint`, `network.DefaultInstanceEndpoints`, `network.DefaultInstanceAddresses`, `vrfnet.NewEndpoint`, `vrffollow.Listen`, `ssh.Server`) | `internal/core/networkinstance` provides `Scope` (`DefaultScope`, `NamedScope`, `ScopeFromWire`, `Wire`, `Validate`, `IsDefault`, `Name`, `ErrUnstatedScope`) using `networkinstance.DefaultName` directly; zero `Scope` is refused with `ErrUnstatedScope`, `NamedScope("default")` and empty wire strings are refused, `ScopeFromWire(nil)` yields `DefaultScope()`, and all `vrfnet`, `vrffollow`, `core/network`, `config`, and `ssh` listener tests pass with zero import cycle | None; every Phase 4b `Scope` caller must migrate cleanly to `internal/core/networkinstance` |
| AC-3 | Default-instance plugin startup, Stage 1-5 handshake, config transaction, `update-route`, peer UP event, and process exit | `TestDefaultInstanceKeepsItsBytes` in both `internal/component/plugin/server` and `internal/component/bgp/server` pass unchanged with byte-for-byte identical default-instance wire exchanges | None; every recorded default-instance byte sequence must match verbatim |
| AC-4 | A configured plugin named `engine` issues a BGP send command, and a process named `name` exits while `name:x` holds active update cursors | `SenderOf("engine")` returns a process sender whose `SameIssuer(EngineSender())` is false and `IsOperator()` is false, zero `Sender` remains refused fail-closed, and `clearCursorsOf("name")` removes cursors of `"name"` while preserving cursors of `"name:x"` | None; both bug fixes from `4c1bcda647` must remain enforced by dedicated unit tests |
| AC-5 | Wildcard `network/instance/*/<block>` config delivery, `ConfigSection.NetworkInstance`, `ExecuteCommandInput.Instance`, `ConfigOperation.NetworkInstance`, `bgp-role` `roleRun`, and completed `4a`/`4b`/`4d` VRF subsystems | Single-process VRF config delivery, per-instance operation planning and coverage checks, `bgp-role` per-run isolation (`TestTwoRunsOfRoleShareNoState`), and all existing `networkinstance`, `vrfnet`, `vrffollow`, `iface`, `static`, `policyroute`, and `bfd` tests pass unchanged | None; none of these Option B2 / completed VRF primitives may regress |
| AC-6 | Scoped unit tests, architecture tier checks, functional plugin restart test, documentation checks, and RFC discrimination checks across the changed reach | All scoped unit tests across every directory in `## Subsystems changed` (plus test-caller packages), `test/plugin/plugin-restart-removed-down.ci`, `./le arch tier check`, `./le doc check all`, and `./le rfc check` pass, with independent `ze-test-judge` approvals recorded for all 9 touched RFC-tagged test functions and any weakening-gated test signature updates | None inside the changed reach |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Starts `ze` with internal and external plugins, reloads configuration, and restarts a stopped plugin | `cmd/ze/hub` → `plugin/manager` → `plugin/server` → `plugin/process` → `plugin/ipc` → `config/transaction` using single-name keys | `TestDefaultInstanceKeepsItsBytes` and `test/plugin/plugin-restart-removed-down.ci` |
| 2 | Commits a configuration with named network instances and `network/instance/*/static` or BFD VRF blocks | `config` (`DeclaredRootEntries`) → `plugin/server` → `config/transaction` (`ConfigOperation.NetworkInstance`) → single VRF-aware plugin | `TestInstanceBlockKeepsItsOwner`, `TestInstanceOperationsArePlannedApart`, `TestCoverageIsCheckedForEachInstance` |
| 3 | Configures an SSH listener in a named network instance and recreates the VRF device | `config` (`ServerEndpoint.Endpoint`) → `networkinstance.Scope` → `vrfnet.Endpoint` → `vrffollow.Listen` → `ssh.Server` | `TestListenerSurvivesDevice` (`internal/core/vrffollow`) and `internal/component/ssh` listener instance tests |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestEndpointScopeInNetworkInstance` (`internal/core/networkinstance`) | `Scope` constructors/methods (`DefaultScope`, `NamedScope`, `ScopeFromWire`, `Wire`, `Validate`, `ErrUnstatedScope`, `DefaultName` refusal) migrated from `instancekey` | |
| `TestDefaultInstanceKeepsItsBytes` (`internal/component/plugin/server` & `internal/component/bgp/server`) | Preserved baseline from `cf6f27bf43`: default-instance wire bytes unchanged after removing `owner-instance` and composite keys | |
| `TestSenderDistinguishesEngineFromPluginNamedEngine` (`internal/component/plugin`) | Preserved bug fix from `4c1bcda647`: plugin named `engine` never aliases `EngineSender`, and zero `Sender` stays refused | |
| `TestUpdateCursorKeyIsolatesColonSuffix` (`internal/component/bgp/plugins/cmd/update`) | Preserved bug fix from `4c1bcda647`: stopping process `name` does not clear cursors owned by `name:x` | |
| `TestPluginGraphSingleNameOrdering` (`internal/component/plugin/registry`) | Single-name `PluginGraph` orders startup and rollback tiers deterministically without `PerInstance` or `instancekey.Scope` | |
| `TestTwoRunsOfRoleShareNoState` (`internal/component/bgp/plugins/role`) | Preserved `bgp-role` de-globalization (`roleRun`) | |
| `TestListenerSurvivesDevice` (`internal/core/vrffollow`) & `internal/core/vrfnet`, `internal/core/network`, `internal/component/config`, `internal/component/ssh` tests | Phase 4b listener/endpoint tests pass cleanly after migrating `Scope` to `internal/core/networkinstance` | |
| Scoped tests in `cmd/ze/hub`, `internal/component/plugin/...`, `internal/component/config/transaction`, `internal/component/bgp/...`, `internal/plugins/ddos/...`, `internal/plugins/fib/kernel`, `internal/plugins/policyroute`, `internal/component/iface`, `internal/test/fixture`, `pkg/plugin/sdk`, `internal/le/arch/tier` | Full reach of the single-name restoration and test-caller updates passes cleanly | |

### Boundary Tests (numeric inputs)
N/A — this spec unwinds internal key types and migrates a string-backed `Scope` value type; it introduces no new numeric inputs.

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `plugin-restart-removed-down` | `test/plugin/plugin-restart-removed-down.ci` | Plugin restart/removal lifecycle touched in `4c1bcda647` continues passing end-to-end | |

### Interop Tests (Scope: protocol)
N/A — `Scope: plugin`; no BGP wire protocol behavior changes.

## Subsystems changed
- `cmd/ze/hub` - return early declared-YANG plugin starts, filter-restore process lookups, and test callers to single-name keys; migrate `listener_endpoints_test.go` to `networkinstance.Scope`
- `internal/core/instancekey` - delete Option A composite `(instance, name)` plugin key package and `keytest` subpackage (plus update `internal/core/README.md`)
- `internal/core/networkinstance` - add `scope.go` (`Scope`, `DefaultScope`, `NamedScope`, `ScopeFromWire`, `Wire`, `Validate`, `IsDefault`, `Name`, `ErrUnstatedScope`) using `networkinstance.DefaultName` directly, with unit tests
- `internal/core/vrfnet` - migrate `Endpoint` from `instancekey.Scope` to `networkinstance.Scope`
- `internal/core/vrffollow` - migrate `listener_test.go` from `instancekey.Scope` and `instancekey.ErrUnstated` to `networkinstance.Scope` and `networkinstance.ErrUnstatedScope`
- `internal/core/network` - migrate `instance_endpoints.go` (and tests) from `instancekey.Default()` to `networkinstance.DefaultScope()`
- `internal/component/config` - migrate `listener_instance.go` (`ServerEndpoint.Endpoint`) from `instancekey.FromWire` to `networkinstance.ScopeFromWire`
- `internal/component/config/transaction` - remove `owner-instance`, `Participant.Scope`, `Participant.PerInstance`, and `owner.go` multi-copy key plumbing while keeping `ConfigOperation.NetworkInstance`
- `internal/component/ssh` - migrate `listener_open.go` (and tests) from `instancekey.Scope` and `instancekey.Default()` to `networkinstance.Scope` and `networkinstance.DefaultScope()`
- `internal/component/plugin` - restore single-name `Sender` process identity (preserving `issuerKind`, `EngineSender`, `OperatorSender`, `SenderOf`), remove `instance_key.go` and `default_scope_callers_test.go`
- `internal/component/plugin/doctor` - restore single-name process lookups
- `internal/component/plugin/ipc` - restore single-name TLS connect-back token map
- `internal/component/plugin/manager` - restore single-name early declared-YANG plugin start tracking
- `internal/component/plugin/process` - restore single-name `ProcessManager` slots, stop records, respawn counts, cleanup, and metrics keys
- `internal/component/plugin/registry` - restore single-name `PluginGraph` without `instancekey.Scope` or `PerInstance`
- `internal/component/plugin/server` - restore single-name `loadedPlugins`, `advertisedClaims`, `bootRouting`, `apiShares`, `optionalLeftOut`, `early_stage1`, restart controllers, and `source_policy` keys
- `internal/component/bgp/plugins/cmd` - restore single-name sender/process calls in `announce`, `peer`, `raw`, and `update` while preserving structured `cursorID` keys (`process string`, `peer string`) in `update/cursor.go`
- `internal/component/bgp/reactor` - restore single-name process/sender calls across reactor and its tests
- `internal/component/bgp/server` - restore single-name process/sender calls while preserving `default_instance_bytes_test.go`
- `internal/plugins/ddos/flowspec` - restore single-name sender/process calls
- `internal/plugins/ddos/local` - restore single-name sender/process calls
- `internal/le/arch/testonly` - remove `internal/core/instancekey/keytest` from reserved test-only package list
- `internal/le/interoplab/bgp` - restore single-name calls touched in `4c1bcda647`
- `internal/test/plugins/flowspecdisconnect` - restore single-name calls touched in `4c1bcda647`
- `internal/test/plugins/fakecopy` - execute C-1 disposition (recommended: remove Option A `fakecopy` package tree)
- `internal/test/plugins/all` - remove `fakecopy` blank imports per C-1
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
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Internal unwind restoring prior single-name host architecture; verified zero hits in `features/` via `rg "instancekey\|owner-instance\|per-VRF copy\|plugin copy"` |
| 2 | Config syntax changed? | No | No operator config syntax changes |
| 3 | CLI command added/changed? | No | No CLI changes |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/process-protocol.md`, `docs/architecture/api/architecture.md`, `docs/architecture/api/commands.md`, `docs/architecture/api/ipc_protocol.md` (restore Option A multi-copy prose and symbol anchors from `4c1bcda647`..`58cd6310d4` while keeping `cf6f27bf43` corrections) |
| 5 | Plugin added/changed? | No | No shipped plugin added or removed |
| 6 | Has a user guide page? | Yes | Restore `<!-- source: -->` symbol anchors touched by `4c1bcda647` in `docs/features/plugins.md`, `docs/guide/command-reference.md`, `docs/guide/ddos-mitigation.md`, `docs/guide/health-checks.md`, `docs/guide/operational-reports.md`, `docs/guide/plugins.md`, and `docs/guide/route-reflection.md` if renamed symbols revert; zero Option A operator prose exists in any guide |
| 7 | Wire format changed? | No | Unused `owner-instance` removed; default-instance wire bytes unchanged (`TestDefaultInstanceKeepsItsBytes`) |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/plugin/plugin-system.md`, `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, `ai/patterns/registration.md` |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | Refresh `standards/rfc/discrimination/` records for the 9 touched RFC test functions across 8 files (`RFC2918-4-3`, `RFC4271-5.1.6-1`, `RFC4271-9-2`, `RFC4271-9.2-1`, `RFC4271-9.2-3`, `RFC7311-3.4.3-6`, `RFC9234-4.2-2`, `RFC7084-4.2-24`) |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/runner-architecture.md` and `internal/test/README.md` (update/remove `fakecopy` per C-1); `docs/architecture/module-tiers.md` (remove `internal/core/instancekey/keytest` entry) |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Internal unwind only; verified zero hits in `docs/comparison.md` and `website/compare/` |
| 12 | Internal architecture changed? | Yes | `internal/core/README.md` (remove `instancekey`, note `Scope` on `networkinstance`), `docs/architecture/module-tiers.md`, `docs/architecture/config/transaction-protocol.md`, `docs/architecture/config/apply-ordering.md`, `docs/architecture/plugin/plugin-system.md`, `docs/architecture/plugin/show-enrichers.md`, `docs/architecture/api/process-protocol.md`, `docs/architecture/bgp/replay-cursor.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, `docs/architecture/fleet-config.md`, `docs/architecture/diagnostics/production-diagnostics.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | Only test-only `zetest` plugin `fakecopy` is affected per C-1; shipped plugin inventory is unchanged |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Verified via `./le spec citation anchors spec plan/post-release/features/spec-vrf-4e-0-unwind-plugin-copies.md` and `git show --name-only` over the 6 commits; every affected doc and anchor is listed in rows 4, 6, 8, 10, and 12 above |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Verify `docs/architecture/api/process-protocol.md`, `docs/architecture/config/transaction-protocol.md`, and `docs/plugin-development/protocol.md` have zero `owner-instance` examples while keeping `cf6f27bf43` protocol fixes |

### Public Pages (BLOCKING when an operator sees the change)
Operators see no behavioral change from unwinding unused Option A internal scaffolding (`4e-0` deletes dead composite-key plumbing and never changes CLI syntax, config syntax, or default-instance wire bytes). Verified via `rg -n "instancekey|owner-instance|per-VRF copy|plugin copy|copies of one plugin|copies of a plugin" docs/ website/ features/ --glob '!website/blog/**' --glob '!website/changes/**'`: zero hits in `features/`, `docs/guide/`, `docs/features/`, `docs/comparison.md`, or `website/` (all hits sit exclusively in internal `docs/architecture/` pages listed in the Documentation Update Checklist above; `docs/guide/*.md` and `docs/features/plugins.md` carry only internal HTML `<!-- source: -->` comments touched by `4c1bcda647`). Main session owes confirming `../wiki` outside the sandbox if needed.

## Design presentation

### What changes

This spec cleanly unwinds the six Option A per-VRF plugin-copy commits (`e9e4bb77d0`, `4c1bcda647`, `88645ebb16`, `5e64287272`, `aadafdb6c1`, and `58cd6310d4`) before building Option B2 (`spec-vrf-4e-1-bgp-vrf-foundation.md`), with zero visible behavior change for operators. Every Ze plugin process, TLS connect-back token, early declared-YANG start, dependency graph node, loaded set entry, advertised claim, restart controller, and config-transaction participant returns to a single `string` plugin name. The unused `owner-instance` field is removed from `pkg/plugin/rpc.ConfigOperation` and transaction stream payloads while keeping `network-instance` intact on `ConfigSection`, `ConfigOperation`, and `ExecuteCommandInput`. Because five Phase 4b listener/endpoint surfaces (`vrfnet`, `vrffollow`, `core/network`, `config`, `ssh`) use `instancekey.Scope` (default vs named VRF) without composite plugin keys, `Scope` moves cleanly into `internal/core/networkinstance` (zero import cycle) and `internal/core/instancekey` (including `keytest`) is deleted completely. All default-instance wire byte baselines (`cf6f27bf43`), both genuine bug fixes from `4c1bcda647` (`Sender` `issuerKind` separation and structured `cursorID` keys in `bgp/plugins/cmd/update`), `bgp-role` `roleRun`, and all `4a`/`4b`/`4d` VRF infrastructure are preserved intact.

```
High-level integration after 4e-0 (single-name plugin host + networkinstance.Scope):

  +-----------------+      single-name string      +--------------------------+
  |   cmd/ze/hub    | ---------------------------> | plugin/manager & server  |
  | (boot, reload,  |   (early starts, restarts,   |  - ProcessManager[name]  |
  |  filter restore)|    loaded set, claims, TLS)  |  - PluginGraph[name]     |
  +-----------------+                              +------------+-------------+
          |                                                     |
          | DeclaredRootEntries                                 | Participant.Name
          | (network/instance/*/<block>)                        | ConfigOperation.Owner
          v                                                     | (+ NetworkInstance VRF)
  +-----------------+   Scope (default | named)    +------------+-------------+
  |     config      | ---------------------------> |   config/transaction     |
  | (listener_      |   internal/core/             |   (no owner-instance)    |
  |  instance)      |   networkinstance.Scope      +--------------------------+
  +--------+--------+            |
           |                     v
           |            +-----------------+        +--------------------------+
           +----------> | vrfnet.Endpoint | -----> | vrffollow.Listener & ssh |
                        +-----------------+        +--------------------------+

  +-----------------+   Sender{issuerKind, name}   +--------------------------+
  |  plugin/server  | ---------------------------> | bgp/reactor & update     |
  |                 |   (EngineSender != "engine") |  - cursorID{proc, peer}  |
  +-----------------+                              +--------------------------+
```

### Before and after

1. **Plugin host process identity and lookups (internal architecture; operator-transparent):**
   - **Before (Option A):** `ProcessManager`, `Server`, `StartupCoordinator`, `plugin_graph`, `loadedPlugins`, `advertisedClaims`, early declared-YANG starts, and TLS connect-back tokens wrap every plugin name in composite `instancekey.Key{Scope, Name}`. Fifty-one non-test files carry `DefaultKey(...)` / `instancekey.Default()` allowlisted in `default_scope_callers_test.go`, and ~270 test files wrap names via `keytest.Default(...)`.
   - **After (`4e-0`):** `internal/core/instancekey` (including `keytest`), `instance_key.go`, and `default_scope_callers_test.go` are deleted. Every plugin-host map, lookup, startup tier, and TLS token table uses plain single-name `string` keys. `Sender` retains `issuerKind` (so a plugin named `"engine"` never matches `EngineSender()`), and `update/cursor.go` retains two-field `cursorID{process, peer}` (so stopping `"name"` never clears cursors of `"name:x"`).

2. **Config transaction operation payload on the wire (unused Option A field removed; default-instance bytes unchanged):**
   - **Before (Option A `58cd6310d4`):** `ConfigOperation` and 14 transaction event/ack structs carry an extra `owner-instance` JSON field beside `network-instance`, and `Participant` carries `Scope` and `PerInstance`:
     - Example operation JSON (named-VRF section handled by one plugin):
       - Fields present in schema/struct: `id`, `root`, `owner`, `owner-instance` (unused Option A copy scope), `network-instance` (target VRF `"red"`), `type`, `verb`, `target`.
   - **After (`4e-0`):** `owner-instance`, `Participant.Scope`, `Participant.PerInstance`, and `owner.go` are removed. Only `owner` (single plugin name) and `network-instance` (target VRF of the config section/operation) remain:
     - Example operation JSON (named-VRF section handled by one VRF-aware plugin):
       - `{"id":"static-add-red-1","root":"network/instance/*/static","owner":"static","network-instance":"red","type":"add-route","verb":"create","target":{...}}`
     - Default-instance wire bytes (verified by `TestDefaultInstanceKeepsItsBytes` in `plugin/server` and `bgp/server`) remain byte-for-byte identical.

3. **VRF listener endpoint scope (`vrfnet`, `vrffollow`, `core/network`, `config`, `ssh`):**
   - **Before:** Five Phase 4b listener/endpoint packages import `internal/core/instancekey` solely for `instancekey.Scope` (`Default()`, `Named("red")`, `FromWire(...)`, `ErrUnstated`), coupling Phase 4b listener sockets to an Option A plugin-copy package.
   - **After (`4e-0`):** `Scope` lives in `internal/core/networkinstance` (`DefaultScope()`, `NamedScope("red")`, `ScopeFromWire(...)`, `ErrUnstatedScope`, using `networkinstance.DefaultName` directly). All five Phase 4b packages import `internal/core/networkinstance` with zero import cycle and identical runtime behavior.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep `internal/core/instancekey` unused beside Option B2 | Violates `ai/rules/no-layering.md` and leaves ~600 files of dead composite-key plumbing across the plugin host and config transactions |
| Keep `internal/core/instancekey` solely for `Scope` (deleting only `Key`) | Leaves a misleading Option A package name (`instancekey`) carrying a duplicate `"default"` constant beside `internal/core/networkinstance.DefaultName`, whereas `networkinstance` already owns network-instance identity and imports nothing that causes a cycle with `vrfnet`, `vrffollow`, `network`, `config`, or `ssh` |
| Blind `git revert` of all 7 commits (including `cf6f27bf43`) | Would discard the default-instance wire byte baseline tests (`TestDefaultInstanceKeepsItsBytes`), `cmd/ze/ze_le_personality_test.go`'s `internal/test/plugins` guard, protocol doc fixes, and the two real bug fixes from `4c1bcda647` (`EngineSender` isolation and structured `cursorID` keys) |

### Documents departed from

none — every derived `## Design decisions` row across all 42 derived pages (237 rows) agrees with this design, and the 2026-12-25 Option B2 decision row on `docs/architecture/plugin/plugin-system.md` directly authorizes removing `(network-instance, plugin-name)` composite keys.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Disposition of `internal/test/plugins/fakecopy/` from `cf6f27bf43` (currently has zero callers outside its own tree and `internal/test/plugins/all/all.go`; `TestDefaultInstanceKeepsItsBytes` does not import it; `fakecopy.go` explicitly rejects non-default `NetworkInstance` sections; `fakecopy-provider`/`fakecopy-shared` exist solely for Option A per-copy dependency ordering) | (a) [recommended] Remove `internal/test/plugins/fakecopy/` completely (including its blank imports in `internal/test/plugins/all/all.go`, its section in `docs/architecture/testing/runner-architecture.md`, and its bullets in `internal/test/README.md`), since Option B2 runs no plugin copies and `4e-1` tests VRF-pinned external endpoints with real BGP/protocol messages or existing external fixtures (`fakefilter` / `le mock plugin-external`); (b) Remove only `compiledin/`, `dependency/`, `yang/`, and `internal/test/plugins/all/all.go` blank imports, keeping `fakecopy` + `cmd/ze-fakecopy` as a standalone external-program fixture for `4e-1` | Decided: (a) remove `internal/test/plugins/fakecopy/` completely (owner reply `all (a)`, 2026-12-26) |

## Implementation Steps

1. **Phase: Prerequisite & Wiring (MANDATORY FIRST)** -- confirm session `c5203e3f-4412-4379-9a32-a98003c9a3ad` is stopped and all 25 modified + 2 untracked abandoned Option A working-tree files are cleared (`tmp/delete-vrf-option-a.sh` plus the 2 dirty config architecture docs); confirm `spec-vrf-4e-1-plugin-by-instance.md` claim is released and spec removed. Verify baseline green on `TestDefaultInstanceKeepsItsBytes` (in `internal/component/plugin/server` and `internal/component/bgp/server`), `TestTwoRunsOfRoleShareNoState`, `TestInstanceBlockKeepsItsOwner`, `TestInstanceOperationsArePlannedApart`, and `TestCoverageIsCheckedForEachInstance`.
   - Tests: `TestDefaultInstanceKeepsItsBytes`, `TestSenderDistinguishesEngineFromPluginNamedEngine`, `TestUpdateCursorKeyIsolatesColonSuffix`
   - Verify: baseline tests run and pass before any unwind edit starts.
2. **Phase: Migrate `Scope` to `internal/core/networkinstance` & Phase 4b Callers** -- add `Scope` (`DefaultScope`, `NamedScope`, `ScopeFromWire`, `Wire`, `Validate`, `IsDefault`, `Name`, `ErrUnstatedScope`, using `networkinstance.DefaultName` directly) and `TestEndpointScopeInNetworkInstance` in `internal/core/networkinstance`; migrate `internal/core/vrfnet/endpoint.go`, `internal/core/vrffollow/listener_test.go`, `internal/core/network/instance_endpoints.go`, `internal/component/config/listener_instance.go`, `internal/component/ssh/listener_open.go`, and `cmd/ze/hub/listener_endpoints_test.go` off `internal/core/instancekey`.
   - Tests: `TestEndpointScopeInNetworkInstance`, `TestListenerSurvivesDevice`, plus scoped tests in `internal/core/networkinstance`, `internal/core/vrfnet`, `internal/core/vrffollow`, `internal/core/network`, `internal/component/config`, `internal/component/ssh`
   - Verify: zero non-Option-A files import `internal/core/instancekey`; all Phase 4b tests pass with zero import cycles.
3. **Phase: Unwind Transaction Participant Keys (`58cd6310d4`)** -- remove `OwnerInstance` (`owner-instance`) from `pkg/plugin/rpc/types.go` and all 14 structs in `internal/component/config/transaction/types.go`; delete `internal/component/config/transaction/owner.go` and `owner_test.go`; remove `Participant.Scope` and `Participant.PerInstance`; simplify `internal/component/plugin/registry/plugin_graph.go` (`GraphNode`, `PluginGraph`) to single-name `string` keys while preserving `ConfigOperation.NetworkInstance`.
   - Tests: `TestPluginGraphSingleNameOrdering`, `TestCoverageIsCheckedForEachInstance`, `TestInstanceOperationsArePlannedApart`, and scoped `internal/component/config/transaction` + `internal/component/plugin/registry` tests
   - Verify: zero `owner-instance` / `OwnerInstance` hits in `pkg/` and `internal/`; transaction and registry tests pass.
4. **Phase: Unwind Early Starts, Tokens, Loaded Set, Claims & Ordering (`aadafdb6c1`, `5e64287272`, `88645ebb16`)** -- return `internal/component/plugin/manager/manager.go`, `cmd/ze/hub/declared_plugins.go`, `cmd/ze/hub/main.go`, `internal/component/plugin/server/early_stage1.go`, `internal/component/plugin/ipc/tls.go`, `loadedPlugins`, `autoload_reasons.go`, `advertisedClaims` (`startup_claims.go`), `bootRouting`, `apiShares`, `optionalLeftOut`, `source_policy.go`, and `plugin_graph.go` to single-name `string` keys.
   - Tests: scoped tests in `internal/component/plugin/ipc`, `internal/component/plugin/manager`, `internal/component/plugin/server`, and `cmd/ze/hub`
   - Verify: early declared starts, TLS connect-back tokens, claims, and startup ordering pass under single-name keys.
5. **Phase: Unwind ProcessManager, Server, Sender, Update Cursor & Callers (`4c1bcda647`, `e9e4bb77d0`)** -- return `ProcessManager`, `Server`, `Sender` (preserving `issuerKind`, `EngineSender`, `OperatorSender`, `SenderOf(name string)`), `update/cursor.go` (preserving two-field `cursorID{process string, peer string}`), `bgp/plugins/cmd/...`, `bgp/reactor`, `bgp/server`, `ddos/flowspec`, `ddos/local`, `plugin/doctor`, `interoplab/bgp`, `flowspecdisconnect`, and all ~270 test callers (including test-only callers in `bgp/plugin`, `bgp/plugins/rib`, `iface`, `plugin/all`, `fib/kernel`, `policyroute`, `test/fixture`, `pkg/plugin/sdk`) to single-name keys. Delete `internal/core/instancekey/` (including `keytest`), `internal/component/plugin/instance_key.go`, and `internal/component/plugin/default_scope_callers_test.go`; remove `"internal/core/instancekey/keytest"` from `internal/le/arch/testonly/testonly.go`; execute Thomas's C-1 disposition on `internal/test/plugins/fakecopy/` and `internal/test/plugins/all/all.go`.
   - Tests: `TestDefaultInstanceKeepsItsBytes` (both), `TestSenderDistinguishesEngineFromPluginNamedEngine`, `TestUpdateCursorKeyIsolatesColonSuffix`, `TestTwoRunsOfRoleShareNoState`, `test/plugin/plugin-restart-removed-down.ci`, and scoped tests across all changed packages
   - Verify: `rg "instancekey" internal/ pkg/ cmd/` returns zero hits; `./le arch tier check` passes.
6. **Phase: Documentation Restoration & RFC Re-Verification** -- update all architecture docs, READMEs, and `<!-- source: -->` anchors listed in the Documentation Update Checklist; obtain independent `ze-test-judge` approval (`RFC-approved:` and `Weakening-approved:` trailers) and run `./le rfc record` / `./le rfc check` for the 9 touched RFC-tagged test functions across 8 discrimination files and 4 weakening-gated tests; run `./le doc check all` and final scoped test suite.
   - Tests: `./le rfc check`, `./le doc check all`, `./le arch tier check`, and final scoped unit + functional test runs
   - Verify: every AC-1..AC-6 passes with zero leftover Option A plumbing or stale docs.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-6 satisfied and verified |
| Zero `instancekey` leftovers | Repo-wide grep for `instancekey` and `owner-instance` returns zero hits in Go, YANG, and live architecture docs |
| `networkinstance.Scope` clean | Phase 4b callers (`vrfnet`, `vrffollow`, `core/network`, `config`, `ssh`) use `networkinstance.Scope` with zero import cycle and unchanged zero-value refusal semantics |
| Preserved work intact | `cf6f27bf43` byte baseline tests, `EngineSender` separation, structured `cursorID` keys in `update/cursor.go`, `bgp-role` `roleRun`, `4a`/`4b`/`4d`, `vrffollow`, and `ConfigSection`/`ExecuteCommandInput`/`ConfigOperation` `network-instance` fields all intact |
| RFC test integrity | All 9 touched RFC-tagged test functions (8 discrimination JSON files) and 4 weakening-gated tests have independent `ze-test-judge` approval and passing `./le rfc check` |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| `internal/core/instancekey` removed | `rg "instancekey" internal/ pkg/ cmd/` returns no hits |
| `owner-instance` removed | `rg "owner-instance\|OwnerInstance" internal/ pkg/ cmd/` returns no hits |
| `networkinstance.Scope` & Phase 4b callers green | Scoped tests in `internal/core/networkinstance`, `internal/core/vrfnet`, `internal/core/vrffollow`, `internal/core/network`, `internal/component/config`, `internal/component/ssh` |
| Default-instance wire byte baselines pass | Scoped tests on `internal/component/plugin/server` and `internal/component/bgp/server` |
| Tier, doc, and RFC gates pass | `./le arch tier check`, `./le doc check all`, `./le rfc check` |

### Security Review Checklist

| Check | What to look for |
|-------|------------------|
| Command issuer isolation | `SenderOf("engine")` must never equal `EngineSender()`, and zero `Sender` must stay refused fail-closed |
| TLS connect-back token auth | Per-plugin random tokens in `internal/component/plugin/ipc/tls.go` remain constant-time compared and bound to the exact expected plugin name |
| VRF scope fail-closed validation | Zero `networkinstance.Scope` and empty wire `network-instance` strings must stay refused fail-closed (`ErrUnstatedScope` / empty-field refusal) so no socket silently falls back to the default VRF |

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
| Move `Scope` into `internal/core/networkinstance` and delete `internal/core/instancekey` completely | Keep `internal/core/instancekey` solely for `Scope` | Five Phase 4b listener surfaces need `Scope` (not `Key`); `networkinstance` already owns `DefaultName` and has zero import cycles with `vrfnet`, `vrffollow`, `network`, `config`, `ssh`, or `slogutil` |
| Preserve `cf6f27bf43` wire byte baselines and `4c1bcda647` bug fixes | Blind `git revert` of all 7 commits | Byte baselines guard Option B2 default-instance compatibility; `EngineSender` (`plugin/sender.go`) and `cursorID` (`bgp/plugins/cmd/update/cursor.go`) fixes resolve real defects |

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

---

## Implementation Summary

### What Was Implemented
- **Phase 2 (`15afd01e59`):** Moved `Scope` (`DefaultScope`, `NamedScope`, `ScopeFromWire`, `Wire`, `Validate`, `IsDefault`, `Name`, `ErrUnstatedScope`) into `internal/core/networkinstance/scope.go` reusing `networkinstance.DefaultName` directly, added `internal/core/networkinstance/scope_test.go::TestEndpointScopeInNetworkInstance`, and migrated all Phase 4b listener/endpoint callers (`internal/core/vrfnet/endpoint.go`, `internal/core/vrffollow/listener_test.go`, `internal/core/network/instance_endpoints.go`, `internal/component/config/listener_instance.go`, `internal/component/ssh/listener_open.go`, `cmd/ze/hub/listener_endpoints_test.go`) off `internal/core/instancekey`.
- **Phase 3 (`aafe101573`, `1921ab5f09`):** Deleted unused Option A transaction helpers (`internal/component/config/transaction/owner.go`, `owner_test.go`, `internal/component/plugin/server/participant_scope_test.go`) and removed `OwnerInstance` (`owner-instance`) from `pkg/plugin/rpc/types.go::ConfigOperation` and all transaction event/ack structs in `internal/component/config/transaction/types.go`, plus `Participant.Scope`, `Participant.Implementation`, and `Participant.PerInstance` from `orchestrator.go` and `reload_tx.go`, while preserving `ConfigOperation.NetworkInstance` and `DiffSection.NetworkInstance`.
- **Phase 4 (`0cde0012e7`, `48cabbd767`):** Removed Option A per-copy test files (`declared_instance_test.go`, `ipc/instance_key_test.go`, `plugin_graph_instance_test.go`, `lookup_instance_test.go`), simplified `internal/component/plugin/registry/plugin_graph.go::PluginGraph` to single-name `GraphNode` with `TestPluginGraphSingleNameOrdering`, unwound early declared-YANG starts (`cmd/ze/hub/declared_plugins.go`, `main.go`, `plugin/manager/manager.go`, `plugin/server/early_stage1.go`), TLS connect-back tokens (`plugin/ipc/tls.go`), `loadedPlugins`, `advertisedClaims`/`UnheldRoles`, and startup/reload/shutdown graph ordering back to single-name `string` keys, refreshed `standards/rfc/discrimination/rfc7084/RFC7084-4.2-24.json`, and updated `docs/architecture/api/process-protocol.md`, `docs/architecture/plugin/plugin-system.md`, and `docs/architecture/fleet-config.md`.
- **Phase 5 (`23951afd12`, `02c0788bfd`, `ffa1e7aa58`):** Removed `internal/test/plugins/fakecopy/` and its blank imports in `internal/test/plugins/all/all.go` (plus `runner-architecture.md` and `internal/test/README.md` entries) per owner choice C-1=(a); removed dead Option A per-copy tests (`sender_instance_test.go`, `send_permission_instance_test.go`, `default_scope_callers_test.go`, `grant_key_test.go`, `instance_key_test.go`); unwound `ProcessManager`, `Server`, `Sender` (preserving `issuerKind` and `EngineSender` isolation), `bgp/plugins/cmd/update/cursor.go` (preserving structured `cursorID{process, peer}`), `bgp/reactor`, `bgp/server`, `cmd/ze/hub`, `plugin/doctor`, `flowspecdisconnect`, and all ~270 test callers back to single-name `string` keys; deleted `internal/core/instancekey/` (including `keytest`), `internal/component/plugin/instance_key.go`, `internal/component/plugin/process/instance_key.go`, `internal/component/plugin/server/grant_key.go`, `internal/component/plugin/server/instance_record.go`, and `internal/component/bgp/reactor/process_key.go`; removed `"internal/core/instancekey/keytest"` from `internal/le/arch/testonly/testonly.go`; restored 8 architecture/README docs; and refreshed all 11 RFC discrimination records and 5 re-audited RFC audit verdicts.
- **Closure Step 4 (Commit A):** Repaired two remaining stale Option A prose passages found during independent documentation review (`docs/architecture/api/process-protocol.md` `CaptureSourcePolicyOwnersOf(names)` and `docs/architecture/api/commands.md` `ReloadPluginStep` fields).

### Bugs Found/Fixed
- Preserved both real bug fixes originally introduced in `4c1bcda647` without Option A composite keys:
  - `internal/component/plugin/sender.go` (`issuerKind`, `EngineSender`, `OperatorSender`, `SenderOf`, `SameIssuer`): covered by `internal/component/plugin/sender_issuer_test.go::TestEngineIsNotAPluginNamedEngine`, `TestSenderDestinationPreservesIssuer`, and `sender_test.go::TestSenderOfRefusesAKeyItCannotTrust`.
  - `internal/component/bgp/plugins/cmd/update/cursor.go` (`cursorID{process string, peer string}`, `clearCursorsOf`): covered by `internal/component/bgp/plugins/cmd/update/cursor_instance_test.go::TestCursorCleanupStopsAtItsOwnProcess`.
- Caught and repaired two stale Option A documentation sentences in `/ze-close` Step 4 (`docs/architecture/api/process-protocol.md` and `docs/architecture/api/commands.md`).

### Documentation Updates
- Updated in `23951afd12`: `docs/architecture/testing/runner-architecture.md` (removed `fakecopy` section) and `internal/test/README.md` (removed `plugins/fakecopy*` entries).
- Updated in `48cabbd767`: `docs/architecture/api/process-protocol.md` (`<!-- source: internal/component/plugin/registry/plugin_graph.go -- PluginGraph -->`, `<!-- source: internal/component/plugin/ipc/tls.go -- combinedLookup, AuthenticateWithLookup, ExpectPlugin -->`, removed `owner-instance` prose), `docs/architecture/plugin/plugin-system.md` (removed early-start composite key prose), and `docs/architecture/fleet-config.md` (`ExpectPlugin(name)`).
- Updated in `ffa1e7aa58`: `internal/core/README.md` (removed `instancekey`, documented `Scope` on `networkinstance`), `docs/architecture/module-tiers.md` (removed `internal/core/instancekey/keytest`), `docs/architecture/api/architecture.md`, `docs/architecture/api/process-protocol.md`, `docs/architecture/bgp/replay-cursor.md`, `docs/architecture/diagnostics/production-diagnostics.md`, `docs/architecture/doctor-and-health-checks.md`, and `docs/architecture/plugin/show-enrichers.md`.
- Updated in closure Commit A: `docs/architecture/api/process-protocol.md` (`CaptureSourcePolicyOwnersOf(names)` by name, anchored by `<!-- source: internal/component/plugin/server/source_policy.go -- CaptureSourcePolicyOwnersOf, orderSourcePolicyOwners, SourcePolicyOwner.Call -->`) and `docs/architecture/api/commands.md` (`show system reload | history` `ReloadPluginStep` fields without `network-instance`, anchored by `<!-- source: internal/component/plugin/server/reload_history.go -- ReloadRecord, ReloadPluginStep, ReloadTrace -->`).
- `./le doc check all`: 0 broken source anchors (`Source anchors` passed), 0 hierarchy/coverage/digest errors in `4e-0`'s reach (pre-existing unrelated `show dns lookup` wiki catalog drift and 2 unrelated `plan/journal/` `CAPTURE UNRESOLVED` rows exist on main outside `4e-0`).
- Public pages: `4e-0` is an internal unwind with zero operator-visible CLI, config, YANG, or default-instance wire changes; `rg -n "instancekey|owner-instance|per-VRF copy|plugin copy|copies of one plugin|copies of a plugin" docs/ website/ features/` confirmed zero hits in `features/`, `docs/guide/`, `docs/features/`, `docs/comparison.md`, or `website/` (and `../wiki` confirmation via `./le doc pages list spec vrf-4e-0-unwind-plugin-copies` is in the main thread's `Owed commands` list because `../wiki/.git` sits outside the subagent sandbox).
- Wiki pages left behind: none expected (internal unwind only; main thread verifies via `./le doc pages list spec vrf-4e-0-unwind-plugin-copies` before Commit B).

### Deviations from Plan
- **Test naming:** The TDD Test Plan and Wiring Test table named `TestSenderDistinguishesEngineFromPluginNamedEngine` and `TestUpdateCursorKeyIsolatesColonSuffix`, whereas the pre-existing `4c1bcda647` tests verifying those exact AC-4 invariants are named `internal/component/plugin/sender_issuer_test.go::TestEngineIsNotAPluginNamedEngine` and `internal/component/bgp/plugins/cmd/update/cursor_instance_test.go::TestCursorCleanupStopsAtItsOwnProcess`. Both were retained and updated to single-name keys rather than duplicating them under second names.
- **Superseded `spec-vrf-4e-1-plugin-by-instance` removal timing:** Because `./le commit create` enforces one spec closure per commit, `plan/post-release/features/spec-vrf-4e-1-plugin-by-instance.md` stays on disk during `4e-0`'s closure and is removed by the main thread in a separate 1-file commit immediately after `4e-0` closes.
- **Symbol names kept from `4c1bcda647`:** Several cleaner symbol names introduced in `4c1bcda647` (`RecordStop`, `RestartReenabled`, `creditAPIReadyContext`, `CaptureSourcePolicyOwnersOf`, `OriginIntakeOwnerOf`, `RegisterPluginCleanup`, `StopByTier`, `stopTiers`, `HeldDownOf`, `restartPluginReplacementMode`) were retained under single-name `string` signatures, so `docs/guide/*.md`, `docs/features/plugins.md`, `docs/plugin-development/protocol.md`, `ai/patterns/registration.md`, `docs/architecture/api/ipc_protocol.md`, `docs/architecture/config/transaction-protocol.md`, and `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` anchors remained valid with zero drift.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | A-1 assumed no Phase 4a/4b/4d code outside the 6 Option A commits imported `internal/core/instancekey` | Five Phase 4b listener/endpoint surfaces (`vrfnet`, `vrffollow`, `core/network`, `config`, `ssh`, plus `cmd/ze/hub/listener_endpoints_test.go`) imported `instancekey.Scope` only (never `Key`) | Repo-wide `rg "internal/core/instancekey"` during DESIGN | Moved `Scope` into `internal/core/networkinstance` (zero import cycle) in Phase 2 (`15afd01e59`) and deleted `internal/core/instancekey` completely in Phase 5.3 (`ffa1e7aa58`) |
| approach | Phase 4b and Phase 5.3 doc restoration missed two prose sentences naming Option A copies (`docs/architecture/api/process-protocol.md` `CaptureSourcePolicyOwnersOf(keys)` and `docs/architecture/api/commands.md` `ReloadPluginStep` `network-instance`) | `CaptureSourcePolicyOwnersOf(names []string)` looks up by name and `ReloadPluginStep` has no `network-instance` field | Independent `/ze-close` Step 4 grep for `network instance and its name` / `copy of a plugin` against producing Go structs | Repaired both architecture doc passages in closure Commit A; next unwind spec should grep `docs/` for prose phrases (`copy of a plugin`, `network instance and its name`, `default instance today`), not just symbol names |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Move `Scope` into `internal/core/networkinstance` and migrate all Phase 4b callers with zero import cycles | Done | `internal/core/networkinstance/scope.go` (`Scope`, `DefaultScope`, `NamedScope`, `ScopeFromWire`, `Wire`), `internal/core/vrfnet/endpoint.go`, `internal/core/network/instance_endpoints.go`, `internal/component/config/listener_instance.go`, `internal/component/ssh/listener_open.go` | Landed in `15afd01e59` |
| Unwind `58cd6310d4` (`owner-instance`, `Participant.Scope`, `Participant.PerInstance`, `owner.go`) while keeping `ConfigOperation.NetworkInstance` | Done | `pkg/plugin/rpc/types.go` (`ConfigOperation`), `internal/component/config/transaction/types.go`, `orchestrator.go` (`Participant`), `internal/component/plugin/server/reload_tx.go` | Landed in `aafe101573`, `1921ab5f09` |
| Unwind `aadafdb6c1`, `5e64287272`, `88645ebb16` (early declared starts, TLS tokens, `loadedPlugins`, `advertisedClaims`, `PluginGraph`, startup/reload/stop ordering) | Done | `cmd/ze/hub/declared_plugins.go`, `internal/component/plugin/manager/manager.go`, `ipc/tls.go` (`PluginAcceptor`), `registry/plugin_graph.go` (`PluginGraph`), `server/{early_stage1,startup_claims,source_policy,startup,server}.go` | Landed in `0cde0012e7`, `48cabbd767` |
| Unwind `4c1bcda647` and `e9e4bb77d0` (`ProcessManager`, `Server`, `Sender`, `update/cursor.go`, callers, delete `internal/core/instancekey` and `keytest`) | Done | `internal/component/plugin/sender.go` (`Sender`), `process/manager.go` (`ProcessManager`), `server/server.go` (`Server`), `bgp/plugins/cmd/update/cursor.go` (`cursorID`), `bgp/reactor/`, `bgp/server/`, `internal/le/arch/testonly/testonly.go` | Landed in `02c0788bfd`, `ffa1e7aa58` |
| Execute owner choice C-1=(a) removing `internal/test/plugins/fakecopy/` | Done | `internal/test/plugins/all/all.go`, `docs/architecture/testing/runner-architecture.md`, `internal/test/README.md` | Landed in `23951afd12` |
| Preserve `cf6f27bf43` byte baselines, `EngineSender` isolation, structured `cursorID`, `bgp-role` `roleRun`, `4a`/`4b`/`4d` VRF infra, and `network-instance` fields | Done | `plugin/server/default_instance_bytes_test.go`, `bgp/server/default_instance_bytes_test.go`, `plugin/sender.go`, `bgp/plugins/cmd/update/cursor.go`, `bgp/plugins/role/run.go`, `pkg/plugin/rpc/types.go` | Verified in source across all 8 commits |
| Restore docs and refresh all 9 touched RFC-tagged test discrimination records and audit verdicts | Done | `docs/architecture/...`, `internal/core/README.md`, `standards/rfc/{discrimination,audit}/` | Landed in `48cabbd767`, `ffa1e7aa58`, plus 2 prose fixes in closure Commit A |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `rg "instancekey" internal/ pkg/ cmd/ docs/architecture/` (0 hits), `rg "owner-instance\|OwnerInstance" internal/ pkg/ cmd/ docs/architecture/ docs/plugin-development/` (0 hits), `./le arch tier check` exit 0, `internal/le/arch/testonly/testonly.go` | All composite keys, `instancekey`, `keytest`, `default_scope_callers_test.go`, and `owner-instance` removed |
| AC-2 | Done | `internal/core/networkinstance/scope.go`, `internal/core/networkinstance/scope_test.go::TestEndpointScopeInNetworkInstance`, Phase 4b tests in `vrfnet`, `vrffollow`, `core/network`, `config`, `ssh`, `cmd/ze/hub` | Zero import cycles; fail-closed `ErrUnstatedScope` and wire semantics preserved |
| AC-3 | Done | `internal/component/plugin/server/default_instance_bytes_test.go::TestDefaultInstanceKeepsItsBytes` and `internal/component/bgp/server/default_instance_bytes_test.go::TestDefaultInstanceKeepsItsBytes` | Default-instance wire bytes unchanged |
| AC-4 | Done | `internal/component/plugin/sender.go` (`TestEngineIsNotAPluginNamedEngine`, `TestSenderDestinationPreservesIssuer`, `TestSenderOfRefusesAKeyItCannotTrust`) and `internal/component/bgp/plugins/cmd/update/cursor.go` (`TestCursorCleanupStopsAtItsOwnProcess`) | Both `4c1bcda647` bug fixes preserved under single-name keys |
| AC-5 | Done | `internal/component/plugin/server/instance_autoload_test.go::TestInstanceBlockKeepsItsOwner`, `instance_operations_test.go::TestInstanceOperationsArePlannedApart`, `config/transaction/instance_section_test.go::TestCoverageIsCheckedForEachInstance`, `bgp/plugins/role/run_twice_test.go::TestTwoRunsOfRoleShareNoState`, `iface`, `policyroute`, `vrfnet`, `vrffollow` tests | All Option B2 / Phase 4a/4b/4d primitives preserved |
| AC-6 | Done | Scoped unit suites across all changed packages, `test/plugin/plugin-restart-removed-down.ci` (1/1 PASS), `./le arch tier check`, `./le doc check all` (0 broken anchors in reach), 11 `./le rfc record` + 5 audit JSON refreshes + `./le rfc check` (owed command for main thread) | All 9 RFC-tagged tests and deleted Option A tests carry `RFC-approved:` / `Weakening-approved:` trailers |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestEndpointScopeInNetworkInstance` | Done | `internal/core/networkinstance/scope_test.go` (`TestEndpointScopeInNetworkInstance`) | Exact match; verifies default, named, refusals, wire round-trip, and 0 allocs/op `Validate` |
| `TestDefaultInstanceKeepsItsBytes` | Done | `internal/component/plugin/server/default_instance_bytes_test.go` (`TestDefaultInstanceKeepsItsBytes`), `internal/component/bgp/server/default_instance_bytes_test.go` (`TestDefaultInstanceKeepsItsBytes`) | Exact match; both pass unchanged |
| `TestSenderDistinguishesEngineFromPluginNamedEngine` | Changed | `internal/component/plugin/sender_issuer_test.go` (`TestEngineIsNotAPluginNamedEngine`) | Pre-existing test name from `4c1bcda647` retained (see Deviations from Plan); proves exact AC-4 behavior |
| `TestUpdateCursorKeyIsolatesColonSuffix` | Changed | `internal/component/bgp/plugins/cmd/update/cursor_instance_test.go` (`TestCursorCleanupStopsAtItsOwnProcess`) | Pre-existing test name from `4c1bcda647` retained (see Deviations from Plan); proves exact AC-4 behavior |
| `TestPluginGraphSingleNameOrdering` | Done | `internal/component/plugin/registry/plugin_graph_test.go` (`TestPluginGraphSingleNameOrdering`) | Exact match; verifies aliased edges, dedup, deterministic tiers, and cycle detection |
| `TestTwoRunsOfRoleShareNoState` | Done | `internal/component/bgp/plugins/role/run_twice_test.go` (`TestTwoRunsOfRoleShareNoState`) | Exact match; preserved |
| `TestListenerSurvivesDevice` + Phase 4b listener/endpoint tests | Done | `internal/core/vrffollow/listener_test.go` (`TestListenerSurvivesDevice`), `vrfnet`, `core/network`, `config`, `ssh` | All migrated to `networkinstance.Scope` and passing |
| `test/plugin/plugin-restart-removed-down.ci` | Done | `test/plugin/plugin-restart-removed-down.ci` | Passed `1/1 100.0% 3.1s` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/core/networkinstance/scope.go`, `scope_test.go` | Done | Added in `15afd01e59` |
| `internal/component/plugin/registry/plugin_graph_test.go` | Done | Added in `48cabbd767` |
| `internal/core/instancekey/` (incl. `keytest`), `internal/component/plugin/instance_key.go`, `default_scope_callers_test.go`, `config/transaction/owner.go`, `internal/test/plugins/fakecopy/` | Done | Deleted across `aafe101573`, `0cde0012e7`, `23951afd12`, `02c0788bfd`, `ffa1e7aa58` |
| All `## Subsystems changed` production, test, doc, and RFC files (451 code files + 12 docs + 13 RFC JSONs across 8 commits) | Done | Every file sits inside declared subsystems, test callers of unwound signatures, docs, or RFC proof records |

### Audit Summary
- **Total items:** 21 (7 task requirements, 6 ACs, 8 TDD/wiring test groups)
- **Done:** 19
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (pre-existing test names `TestEngineIsNotAPluginNamedEngine` and `TestCursorCleanupStopsAtItsOwnProcess` retained rather than renamed; recorded in Deviations from Plan)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Remove `internal/core/instancekey` and all composite `(instance, name)` plugin-host keys across `ProcessManager`, `Server`, `StartupCoordinator`, `plugin_graph`, `loadedPlugins`, `advertisedClaims`, TLS tokens, and early declared starts | Grep + architecture gate + unit + functional test | `rg "instancekey" internal/ pkg/ cmd/ docs/architecture/` returned 0 hits; `./le arch tier check` passed; `TestPluginGraphSingleNameOrdering` (`internal/component/plugin/registry/plugin_graph_test.go`) and `test/plugin/plugin-restart-removed-down.ci` (`1/1 100.0% 3.1s`) passed |
| Remove Option A `owner-instance` and `Participant.Scope`/`PerInstance` from RPC and config transactions while keeping `ConfigOperation.NetworkInstance` | Grep + unit tests | `rg "owner-instance\|OwnerInstance" internal/ pkg/ cmd/ docs/architecture/ docs/plugin-development/` returned 0 hits; `TestInstanceOperationsArePlannedApart` (`internal/component/plugin/server/instance_operations_test.go`) and `TestCoverageIsCheckedForEachInstance` (`internal/component/config/transaction/instance_section_test.go`) passed |
| Move `Scope` into `internal/core/networkinstance` for all 5 Phase 4b listener/endpoint surfaces with zero import cycles | Unit tests + architecture gate | `TestEndpointScopeInNetworkInstance` (`internal/core/networkinstance/scope_test.go`, including 0 allocs/op `Validate`), `TestListenerSurvivesDevice` (`internal/core/vrffollow/listener_test.go`), and scoped tests in `vrfnet`, `core/network`, `config`, `ssh`, `cmd/ze/hub` passed; `./le arch tier check` exit 0 |
| Preserve default-instance wire byte baselines (`cf6f27bf43`), `EngineSender` isolation, structured `cursorID`, `bgp-role` `roleRun`, and all `4a`/`4b`/`4d` VRF primitives | Byte-exact wire tests + unit tests | `TestDefaultInstanceKeepsItsBytes` (both `plugin/server` and `bgp/server`), `TestEngineIsNotAPluginNamedEngine`, `TestSenderOfRefusesAKeyItCannotTrust`, `TestCursorCleanupStopsAtItsOwnProcess`, `TestTwoRunsOfRoleShareNoState`, `TestInstanceBlockKeepsItsOwner` all passed |
| Remove Option A `fakecopy` fixture per owner decision C-1=(a) and keep RFC discrimination records fresh | Grep + RFC discrimination/audit checks | `rg "fakecopy" internal/ pkg/ cmd/ docs/ test/` returned 0 hits; all 11 `./le rfc record` refreshes + 5 independent audit verdicts (`RFC4271-5.1.6-1`, `RFC4271-9-2`, `RFC4271-9.2-3`, `RFC7311-3.4.3-6`, `RFC9234-4.2-2`) + `RFC7084-4.2-24` landed (`./le rfc check` queued in main thread `Owed commands`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None (every in-scope item of `4e-0` is complete; superseded Option A spec `spec-vrf-4e-1-plugin-by-instance` is deleted by the main thread in a separate 1-file commit immediately after `4e-0` closes because `./le commit create` admits one spec removal per commit) | N/A | N/A |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/vrf-4e-0-unwind-plugin-copies-f17d96d4-2294-4771-89a6-1ab7dfb881e9.md` |
| `./le spec review check` | clean (`./le spec review check spec vrf-4e-0-unwind-plugin-copies` exit 0; `./le commit check spec vrf-4e-0-unwind-plugin-copies artifact tmp/review/vrf-4e-0-unwind-plugin-copies-f17d96d4-2294-4771-89a6-1ab7dfb881e9.md tree <HEAD-tree> file ...` exit 0, `clean true`, 451/451 code files verified) |
| Rounds | 1 |
| Reviewer lenses used | logic+wiring+removed-behavior, security+edge-cases+ze-go-style, spec-completeness+rfc-conformance+docs (independent `ze-close` agent over all 8 landed `Spec-work:` commits; 0 code BLOCKERs, 0 code ISSUEs, 2 stale Option A doc sentences repaired in Step 4, 3 non-blocking NOTEs) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | ISSUE (Step 4 doc drift) | Stale Option A prose stated `CaptureSourcePolicyOwnersOf(keys)` finds each selected process "by its network instance and its name" | `docs/architecture/api/process-protocol.md` (`CaptureSourcePolicyOwnersOf`) | Updated to `CaptureSourcePolicyOwnersOf(names)` finding each selected process by its name, matching `internal/component/plugin/server/source_policy.go` (Commit A) |
| doc-2 | ISSUE (Step 4 doc drift) | Stale Option A prose listed `network-instance` on `show system reload \| history` `ReloadPluginStep` for "a copy of a plugin that serves a named network instance" | `docs/architecture/api/commands.md` (`show system reload \| history`) | Removed `network-instance` and Option A copy sentence so table matches `internal/component/plugin/server/reload_history.go::ReloadPluginStep` (Commit A) |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/core/networkinstance/scope.go` | Yes | `-rw-r--r--@ 1 thomas staff 3838 26 Dec 01:03 internal/core/networkinstance/scope.go` |
| `internal/core/networkinstance/scope_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 6882 26 Dec 01:03 internal/core/networkinstance/scope_test.go` |
| `internal/component/plugin/registry/plugin_graph_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 2856 26 Dec 01:46 internal/component/plugin/registry/plugin_graph_test.go` |
| `test/plugin/plugin-restart-removed-down.ci` | Yes | `-rw-r--r--@ 1 thomas staff 6397 24 Dec 23:31 test/plugin/plugin-restart-removed-down.ci` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Single-name plugin host and transaction keys; `instancekey`, `keytest`, `owner-instance`, `default_scope_callers_test.go`, and `fakecopy` deleted | `rg -n "instancekey" internal/ pkg/ cmd/ docs/architecture/` exit 1 (0 hits); `rg -n "owner-instance\|OwnerInstance" internal/ pkg/ cmd/ docs/architecture/ docs/plugin-development/` exit 1 (0 hits); `rg -n "fakecopy" internal/ pkg/ cmd/ docs/ test/` exit 1 (0 hits); `internal/le/arch/testonly/testonly.go` read directly (0 `instancekey` entries); `internal/component/plugin/registry/plugin_graph.go` (`PluginGraph` single-name `string` keys) |
| AC-2 | `internal/core/networkinstance` owns `Scope` and all 5 Phase 4b callers migrated with zero cycle | Read `internal/core/networkinstance/scope.go` (`DefaultScope`, `NamedScope`, `ScopeFromWire`, `Wire`, `Validate`, `IsDefault`, `Name`, `ErrUnstatedScope`), `internal/core/vrfnet/endpoint.go`, `internal/core/network/instance_endpoints.go`, `internal/component/config/listener_instance.go`, `internal/component/ssh/listener_open.go`; verified `TestEndpointScopeInNetworkInstance` in `internal/core/networkinstance/scope_test.go` |
| AC-3 | Default-instance wire bytes unchanged | Verified `TestDefaultInstanceKeepsItsBytes` present in `internal/component/plugin/server/default_instance_bytes_test.go` and `internal/component/bgp/server/default_instance_bytes_test.go` (main thread scoped runs green) |
| AC-4 | `EngineSender` vs plugin named `"engine"` and `cursorID` colon-suffix isolation preserved | Read `internal/component/plugin/sender.go` (`issuerKind`, `EngineSender`, `SenderOf`, `SameIssuer`), `sender_issuer_test.go` (`TestEngineIsNotAPluginNamedEngine`), `sender_test.go` (`TestSenderOfRefusesAKeyItCannotTrust`), `internal/component/bgp/plugins/cmd/update/cursor.go` (`cursorID{process, peer}`, `clearCursorsOf`), `cursor_instance_test.go` (`TestCursorCleanupStopsAtItsOwnProcess`) |
| AC-5 | Wildcard `network/instance/*/<block>` delivery, `ConfigSection`/`ExecuteCommandInput`/`ConfigOperation` `NetworkInstance`, `bgp-role` `roleRun`, and 4a/4b/4d VRF primitives preserved | Read `pkg/plugin/rpc/types.go` (`ConfigSection.NetworkInstance`, `ExecuteCommandInput.Instance`, `ConfigOperation.NetworkInstance`), `internal/component/config/transaction/types.go` (`DiffSection.NetworkInstance`, `ConfigOperationDecomposeEvent.NetworkInstance`), `internal/component/bgp/plugins/role/run.go` (`roleRun`), verified `TestInstanceBlockKeepsItsOwner`, `TestInstanceOperationsArePlannedApart`, `TestCoverageIsCheckedForEachInstance`, `TestTwoRunsOfRoleShareNoState` |
| AC-6 | Scoped unit tests, functional restart test, arch tier check, doc checks, weakening audit, and RFC checks green | `./le repo check` 0 issues in `4e-0` files; `./le test weakened check base origin/main` 0 unexplained findings in `4e-0` commits (all 9 RFC-tagged tests + deleted Option A tests carry `RFC-approved:`/`Weakening-approved:` trailers); `./le doc check all` 0 broken source anchors in `4e-0`; `./le rfc check` and `./le doc pages list spec vrf-4e-0-unwind-plugin-copies` listed in main thread `Owed commands` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Operator plugin restart/removal lifecycle end-to-end (`ze start` -> `request reload` -> `request plugin restart` -> `show doctor`/`show warnings`/`show health` -> reload removal) | `test/plugin/plugin-restart-removed-down.ci` | Yes — read all 180 lines of `test/plugin/plugin-restart-removed-down.ci` confirming full daemon start, `fib-fake` restart refusal, `doctor-plugin-stopped` / `show warnings` / `show health`, reload removal, and `request plugin restart` refusal (`1/1 100.0% 3.1s`) |
| Daemon plugin startup, Stage 1-5 handshake, default-instance config transaction, BGP command dispatch, VRF listener endpoint, and wildcard VRF operations | Unit wiring suites (`default_instance_bytes_test.go`, `sender_issuer_test.go`, `cursor_instance_test.go`, `scope_test.go`, `vrffollow/listener_test.go`, `instance_autoload_test.go`, `instance_operations_test.go`) | Yes — read producing files and tests confirming every entry point wires through single-name keys and `networkinstance.Scope` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | broken | Repo-wide `rg "internal/core/instancekey"` found 5 Phase 4b listener/endpoint surfaces (`vrfnet`, `vrffollow`, `core/network`, `config`, `ssh`, plus `cmd/ze/hub/listener_endpoints_test.go`) importing `instancekey.Scope`. Resolved by moving `Scope` into `internal/core/networkinstance/scope.go` (`15afd01e59`) and deleting `internal/core/instancekey/` (`ffa1e7aa58`); recorded in Mistake Log |
| A-2 | confirmed | Abandoned Option A session `c5203e3f-4412-4379-9a32-a98003c9a3ad` working-tree files cleared before implementation; all 8 `4e-0` commits landed cleanly on `main` |
| A-3 | confirmed | `rg "fakecopy" internal/ pkg/ cmd/ docs/ test/` returns 0 hits after `23951afd12`; `TestDefaultInstanceKeepsItsBytes` (both `plugin/server` and `bgp/server`) passed without `fakecopy` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Feature list / public guides / comparisons / website (Checklist #1-3, #5, #7, #11, #13-15) | `rg -n "instancekey\|owner-instance\|per-VRF copy\|plugin copy\|copies of one plugin\|copies of a plugin" docs/ website/ features/` returned 0 hits in `features/`, `docs/guide/`, `docs/features/`, `docs/comparison.md`, and `website/` | Yes |
| API/RPC & process protocol docs (Checklist #4, #8, #17) | Verified `docs/architecture/api/{process-protocol,architecture,commands,ipc_protocol}.md`, `docs/architecture/plugin/plugin-system.md`, `docs/plugin-development/protocol.md`, `ai/patterns/registration.md`; repaired 2 stale Option A sentences in `process-protocol.md` (`CaptureSourcePolicyOwnersOf`) and `commands.md` (`show system reload \| history`) against `source_policy.go` and `reload_history.go` | Yes |
| Architecture, tier & test infrastructure docs (Checklist #6, #10, #12, #16) | Verified `internal/core/README.md`, `internal/test/README.md`, `docs/architecture/module-tiers.md`, `docs/architecture/testing/runner-architecture.md`, `docs/architecture/bgp/replay-cursor.md`, `docs/architecture/diagnostics/production-diagnostics.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/plugin/show-enrichers.md`, `docs/architecture/fleet-config.md`; `./le doc check all` reported 0 broken source anchors | Yes |
| RFC discrimination and audit records (Checklist #9) | Verified all 8 discrimination JSONs (`RFC2918-4-3`, `RFC4271-5.1.6-1`, `RFC4271-9-2`, `RFC4271-9.2-1`, `RFC4271-9.2-3`, `RFC7311-3.4.3-6`, `RFC9234-4.2-2`, `RFC7084-4.2-24`) and 5 re-audited audit JSONs landed in `48cabbd767` and `ffa1e7aa58` (`./le rfc check` in main thread `Owed commands`) | Yes |
