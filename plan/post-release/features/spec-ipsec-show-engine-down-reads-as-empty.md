# Spec: ipsec-show-engine-down-reads-as-empty

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P3 |
| Subsystem | ipsec |
| Release reason | IPsec ships Experimental in the first release under the owner's scope rule, so this is post-release work. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**What the operator is promised.** `show vpn ipsec` lists the IKE and Child Security Associations Ze holds (with `| limit peer <name>` narrowing to one peer, and `| status` / `| summary` reporting engine running state and counts), while `clear vpn ipsec sa all` and `clear vpn ipsec sa peer <name>` tear them down. An empty `sas` list from `show vpn ipsec` means "the IKE engine is running and holds no SA". `terminated: 0` from `clear vpn ipsec sa all` means "the IKE engine is running and had no peer session to clear". "peer not found" from `clear vpn ipsec sa peer <name>` means "the IKE engine is running and has no active peer with that name".

**What Ze does instead.** When no IKE engine is running, `show vpn ipsec` returns `StatusDone` with an empty `sas` list, `clear vpn ipsec sa all` returns `StatusDone` with `terminated: 0`, and `clear vpn ipsec sa peer <name>` returns "peer not found". In all three cases "the engine is down" reads the same as "the engine is up and holds nothing". The sibling `show vpn ipsec | limit peer <name>` (`showVPNIPsecPeerDetail`) already refuses with `"ipsec engine not running"`, though its explanation uses internal wording ("the IKE engine has not published an active SA table") and is not shared with the other three handlers. The `show vpn ipsec dataplane` commands already enforce the same contract via `dataplaneReadError`, whose rule is that a missing producer may never collapse into an empty list. A second half of the same defect remains in `runEngine` teardown: while `runEngine`'s deferred cleanup now clears `activeTablePtr` via `CompareAndSwap(table, nil)`, it never clears `activePeersMap`. After `runEngine` stops (for example on a live config commit that removes `vpn`), `ActivePeers()`, `peerInfoMap()`, `TerminateAllSAs()`, and `TerminatePeerSA()` still see the stopped engine's non-nil map instead of `nil`.

**Prior art.** VyOS T9542 (commit `2c510ff27`) fixed the same class in VyOS: its `show vpn ipsec sa` previously reported no SAs when the IKE daemon was not running, and was changed to report that the daemon is not running.

**What closing it means.** Every IPsec operator command that reads or tears down live IKE SAs (`show vpn ipsec`, `show vpn ipsec | limit peer <name>`, `clear vpn ipsec sa all`, and `clear vpn ipsec sa peer <name>`) shares one `opererr` refusal naming the stopped IKE engine, why it matters, and the diagnostic command `show vpn ipsec | status`, whenever no IKE engine is running, across every command surface (CLI, SSH, web, REST, gRPC, MCP). `show vpn ipsec | status` and `show vpn ipsec | summary` remain `StatusDone` diagnostic views that report `engine-running: false` whenever no engine is running, including after `runEngine` exits. `runEngine` clears both `activeTablePtr` and `activePeersMap` with ownership checks on every exit after Stage 2 initialization, and `TerminateAllSAs` / `TerminatePeerSA` return an explicit `ErrEngineNotRunning` error when no engine runs rather than `0` or `false`.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform-wide command registry, process-boundary, and error contracts
  → Constraint: every command is declared once and reaches CLI, SSH, web, REST, gRPC, and MCP through the shared command dispatcher; every user-facing refusal names problem, why, and fix.
- [ ] `internal/component/ike/README.md` - IKE/IPsec component boundaries and package responsibilities
  → Constraint: `ike/cmd` sits inside the gated `ze_ike` component and reads `ike/engine` directly; external readers outside `ike` use `internal/core/ipsecinventory` and `internal/core/ikeprobe`.
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` - IKEv2 engine registration, in-process-only rule, and `runEngine` lifecycle
  → Decision: the `ike` plugin runs in-process only (`RunsInProcessOnly`) and auto-loads strictly from `ConfigRoots: ["vpn"]`; a config without `vpn` starts no engine, and removing `vpn` on reload stops the `ike` plugin process.
- [ ] `docs/architecture/ike/ipsec-10-cli-diag.md` - IPsec CLI commands, `show vpn ipsec` views/pipes, `clear vpn ipsec sa`, and `monitor vpn ipsec`
  → Decision: `show vpn ipsec` owns bare SA listing, `| limit peer <name>`, `| status`, and `| summary`; `monitor vpn ipsec` is an event-bus subscriber that catches `sa-up` across engine start/reload and does not refuse when no engine runs.
- [ ] `docs/architecture/ike/ipsec-dataplane-inspection.md` - `dataplaneReadError` no-empty-list contract
  → Constraint: a missing producer or failed read is an error, never an empty table.
- [ ] `docs/guide/ipsec.md` - operator documentation for `show vpn ipsec`, `clear vpn ipsec sa`, and `monitor vpn ipsec`
  → Decision: update the CLI section in the same change to document that `show vpn ipsec`, `show vpn ipsec | limit peer <name>`, `clear vpn ipsec sa all`, and `clear vpn ipsec sa peer <name>` refuse when no IKE engine is running while `show vpn ipsec | status` and `show vpn ipsec | summary` report `engine-running: false`.
- [ ] `internal/le/README.md` and `docs/architecture/le-tooling.md` - `le` boundaries for `internal/le/site/terminaldemo`
  → Constraint: `internal/le/site/terminaldemo` drives `ze` as a separate binary via CLI commands; update its pre-commit IPsec absence check to read `show vpn ipsec | status` without linking Ze internals.
- [ ] `ai/rules/user-facing-errors.md` and `ai/META-DECISIONS-SITUATIONAL.md` ("CLI, config, and daemon surfaces")
  → Constraint: build refusals via `opererr.New` + `plugin.OperatorErrorResponse` (problem, plain-language why, concrete fix command with no placeholder on the last line) and register the failure mode via `command.RegisterFailures` from the same constants.

**Key insights:**
- Since the 2026-11-08 skeleton, `show vpn ipsec sa`, `show vpn ipsec status`, and `show vpn ipsec peer name <n>` were consolidated onto `show vpn ipsec`, `show vpn ipsec | status`, `show vpn ipsec | summary`, and `show vpn ipsec | limit peer <name>` (with JSON array key `sas`, not `peers`).
- `runEngine` already added `activeTablePtr.CompareAndSwap(table, nil)` in its defer, but still leaves `activePeersMap` pointing at the stopped engine's map; clearing `activePeersMap` with an ownership guard matching `activeTablePtr` completes AC-5 without violating Stage 1 abort inertness (`TestRunIKEEngineInertOnStage1Abort`).
- `internal/le/site/terminaldemo/validate_topic_ipsec.go` (`requireTopicIPsecAbsent`) currently executes `show vpn ipsec | json | no-more` before `vpn` is configured and expects `[]`; it must move to `show vpn ipsec | status | json | no-more` (`engine-running: false`) in the same change.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/ike/cmd/show_ipsec.go` - `handleShowVPNIPsec` dispatches bare `show vpn ipsec` (`showVPNIPsecAllSAs`), `| limit peer <name>` (`showVPNIPsecPeerDetail`), `| status` (`showVPNIPsecStatus`), and `| summary` (`showVPNIPsecSummary`). `showVPNIPsecAllSAs` returns `StatusDone` with `sas: []` when `engine.ActiveTable()` is nil. `showVPNIPsecPeerDetail` returns `plugin.OperatorErrorResponse(opererr.New("ipsec engine not running", "the IKE engine has not published an active SA table", "show vpn ipsec | status"))`. `showVPNIPsecStatus` and `showVPNIPsecSummary` return `StatusDone` with `engine-running: table != nil`, and still read `engine.ActivePeers()` unconditionally even if `table == nil`.
- [ ] `internal/component/ike/cmd/ipsec.go` - `handleClearIPsecSAAll` calls `engine.TerminateAllSAs()` and returns `StatusDone` with `action: "clear-all", terminated: 0` when `activePeersMap` is nil. `handleClearIPsecSAPeer` validates arguments, calls `engine.TerminatePeerSA(name)`, and returns `"clear vpn ipsec sa peer: peer not found: <name>"` whenever `TerminatePeerSA` returns false, including when `activePeersMap` is nil.
- [ ] `internal/component/ike/cmd/show_dataplane.go` - `activeDataplane` and `dataplaneReadError` refuse a missing dataplane backend (`dataplane.ErrNotRegistered`) as `StatusError` explaining it is not the same answer as an empty dataplane.
- [ ] `internal/component/ike/cmd/monitor_ipsec.go` - `streamIPsecMonitor` subscribes to `engine.SAUp`, `SADown`, `ChildUp`, `ChildDown`, `ChildRekey` on `ze.EventBus` and encodes NDJSON `ipsecMonitorEvent` rows; it refuses via `opererr.New` only when the runtime does not expose `ze.EventBus`.
- [ ] `internal/component/ike/cmd/complete_peer.go` - `completeConfiguredPeers` returns sorted keys of `engine.ActivePeers()`; when `ActivePeers()` is nil it returns an empty completion list.
- [ ] `internal/component/ike/engine/register.go` - `ike` registers `ConfigRoots: ["vpn"]` and `ConfigReads: ["pki", "policy"]`. `ensureInitialized` stores `activeTablePtr.Store(table)` and `setActivePeers(state.peers)`. `runEngine`'s deferred teardown runs `state.shutdown(log)` and `activeTablePtr.CompareAndSwap(table, nil)`, but never clears `activePeersMap`. `TerminateAllSAs() int` returns `0` and `TerminatePeerSA(name) bool` returns `false` when `activePeersMap == nil`.
- [ ] `internal/component/ike/engine/apply.go` - `ikeEngineState.shutdown` clears `reEstablishFn`, stops `worker`, stops all peers (`stopAllPeers`), closes all listeners, and releases the SPD; it relies on `runEngine`'s defer to clear published globals.
- [ ] `internal/component/ike/engine/inertness_test.go` - `TestRunIKEEngineInertOnStage1Abort` verifies Stage 1 abort preserves pre-existing `activeTablePtr` and `activePeersMap` sentinels, and verifies clean shutdown clears `activeTablePtr`, `reEstablishFn`, and `ikeIssueQueue`, but does not check `ActivePeers() == nil`.
- [ ] `internal/component/ike/cmd/show_ipsec_test.go`, `ipsec_test.go`, `ipsec_dispatch_test.go`, `complete_peer_test.go` - `TestShowIPsecSA_NoEngine` asserts `StatusDone` + empty `sas` for nil table; `TestClearIPsecSA_AllNoEngine` asserts `StatusDone` + `terminated: 0` for nil peer map; `TestClearIPsecSA_PeerNotFound`, `TestClearIPsecSABareIsRefused`, and `TestClearIPsecSAPeerBothSpellings` run with no engine installed and rely on the old no-engine behavior.
- [ ] `internal/component/plugin/server/startup_autoload.go` and `reload_dataplane_writer.go` - `getConfigPathAutoLoaded` auto-loads `ike` only when `vpn` is present in config; `collectReloadStopProcesses` + `rootRemovalStopsOwner` + `stopCollectedProcesses` stop the `ike` internal plugin process when a live reload removes `vpn`.
- [ ] `internal/le/site/terminaldemo/validate_topic_ipsec.go` - `requireTopicIPsecAbsent` asserts `tree.GetContainer("vpn") == nil` and then invokes `show vpn ipsec | json | no-more`, expecting an empty JSON array `[]`.

**Behavior to preserve:**
- The `sas` JSON envelope key and row shape of `show vpn ipsec` (and `[]` when the engine IS running with zero SAs), the `peer-name` / `ike-sas` shape of `show vpn ipsec | limit peer <name>`, and the `StatusDone` `engine-running` payloads of `show vpn ipsec | status` and `show vpn ipsec | summary`.
- `clear vpn ipsec sa all` returning `StatusDone` with `action: "clear-all"` and `terminated: N` (including `0` when the engine runs with zero active peers) and `clear vpn ipsec sa peer <name>` returning `StatusDone` or `"peer not found: <name>"` while the engine is running.
- Bare `clear vpn ipsec sa` prefix refusal (`IncompleteCommandError`) and argument validation on `clear vpn ipsec sa all` / `clear vpn ipsec sa peer` (missing name, trailing tokens, length bounds).
- `monitor vpn ipsec` subscribing to the daemon event bus before `vpn` is configured so operators can watch engine startup and first `sa-up`.
- Stage 1 abort inertness in `TestRunIKEEngineInertOnStage1Abort` (pre-existing sentinels untouched when `runEngine` aborts before Stage 2).
- `completeConfiguredPeers` offering no completions when no engine runs (`TestCompleteConfiguredPeersNoEngine`).
- Existing functional suites `test/ipsec/ipsec-sa-show.ci`, `test/ipsec/ipsec-status-show.ci`, `test/ipsec/ipsec-clear-sa.ci`, `test/ipsec/ipsec-peer-show.ci`, `test/ipsec/ipsec-dataplane-show.ci`, and `test/reload/ipsec-added-live.ci`.

**Behavior to change:**
- `showVPNIPsecAllSAs`, `showVPNIPsecPeerDetail`, `handleClearIPsecSAAll`, and `handleClearIPsecSAPeer` share one `opererr` no-engine refusal (problem, operator-language why, fix `show vpn ipsec | status`), and register that failure mode with `command.RegisterFailures`.
- `showVPNIPsecStatus` and `showVPNIPsecSummary` read `configured-peers` only while `running` (`table != nil`) so `engine-running: false` always reports zero counts consistently.
- `runEngine` clears `activePeersMap` with an ownership check (`clearActivePeers(table)`) paired with `activeTablePtr.CompareAndSwap(table, nil)` on every exit after Stage 2 initialization.
- `engine.TerminateAllSAs() (int, error)` and `engine.TerminatePeerSA(name string) (bool, error)` return `engine.ErrEngineNotRunning` when `activePeersMap == nil` under `peersMu`.
- `internal/le/site/terminaldemo/validate_topic_ipsec.go` (`requireTopicIPsecAbsent`) checks `show vpn ipsec | status | json | no-more` (`engine-running == false`, `active-ike-sas == 0`) instead of expecting `[]` from `show vpn ipsec`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| No-backend dataplane refusal | `internal/component/ike/cmd/show_dataplane.go` (`dataplaneReadError`, `activeDataplane`) | Refuses a missing dataplane backend as `StatusError`, never an empty list | Extends: applies the exact same "missing producer is never an empty list" contract to the IKE engine read/clear handlers via one shared helper |
| Operator refusal builder and existing peer-detail refusal | `internal/core/opererr` (`opererr.New`), `internal/component/plugin` (`OperatorErrorResponse`), `internal/component/ike/cmd/show_ipsec.go` (`showVPNIPsecPeerDetail`) | `showVPNIPsecPeerDetail` already builds an `opererr.New` refusal for nil `ActiveTable()` with `fixShowVPNIPsecStatus`, while the other three handlers do not | Extends: lifts this into one shared `ipsecEngineNotRunningResponse()` helper with plain operator wording used by all four no-engine refusal paths |
| Command failure declaration registry | `internal/component/command/failure.go` (`RegisterFailures`, `CommandFailure`) | Records operational failure modes (`Message`, `Why`, `Fix`) per exact command path for help and generated documentation | Extends: registers the shared no-engine `CommandFailure` on `show vpn ipsec`, `clear vpn ipsec sa all`, and `clear vpn ipsec sa peer` from the same constants as the runtime refusal |
| Published engine globals and Stage-2-guarded teardown | `internal/component/ike/engine/register.go` (`activeTablePtr`, `activePeersMap`, `setActivePeers`, `runEngine` defer) | Publishes `table` and `state.peers` in `ensureInitialized`; clears `activeTablePtr` via `CompareAndSwap(table, nil)` on exit, but never clears `activePeersMap` | Extends: adds an ownership-tracked `clearActivePeers(table)` paired with `activeTablePtr.CompareAndSwap(table, nil)` under `peersMu`, and changes `TerminateAllSAs` / `TerminatePeerSA` to return `ErrEngineNotRunning` when `activePeersMap == nil` |
| Status and summary diagnostic views | `internal/component/ike/cmd/show_ipsec.go` (`showVPNIPsecStatus`, `showVPNIPsecSummary`) | Return `StatusDone` with `engine-running: table != nil` and peer/SA totals | Extends: keeps both as the `StatusDone` diagnostic views pointed to by `fix: show vpn ipsec | status`, and gates `configured-peers` on `running` so stopped-engine status is always consistent |
| Event-bus streaming monitor | `internal/component/ike/cmd/monitor_ipsec.go` (`streamIPsecMonitor`) | Subscribes to `ze.EventBus` SA/Child events and streams NDJSON rows; refuses only when `ze.EventBus` is absent | Does not apply: like `monitor bgp` (`streamBGPMonitor`), subscribing before the engine starts is intentional so operators capture initial `sa-up` events, and non-event banner lines would corrupt NDJSON pipe output |
| Core-leaf cross-component inventory and probe | `internal/core/ipsecinventory` (`Tunnels`), `internal/core/ikeprobe` (`Probe`) | Return `ErrNotRegistered` rather than an empty list when no provider registered | Does not apply: `ike/cmd` sits inside `internal/component/ike` and reads `ike/engine` directly; cited as the existing precedent for returning an explicit not-running error |
| Web UI IPsec table page | `internal/component/web/page_vpn_ipsec.go` (`buildIPsecSATableData`) | Already checks `engine.ActiveTable() == nil` and renders `"IKE engine is not running."` | Does not apply: already distinguishes engine-down from zero SAs and automatically becomes accurate after `runEngine` exits once globals are cleared |
| Config-path plugin auto-load and removal on reload | `internal/component/plugin/server/startup_autoload.go` (`getConfigPathAutoLoaded`, `rootRemovalStopsOwner`, `stopCollectedProcesses`) | Starts `ike` only when `vpn` is configured and stops `ike` when a live reload removes `vpn` | Extends (uses as test path): functional tests use a no-`vpn` config for AC-1..AC-4 and a live SSH `delete vpn` + `commit now` reload to drive AC-5 |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "A command is declared once and reaches every interface." | agrees | All four refusals live in the shared daemon RPC handlers (`show_ipsec.go`, `ipsec.go`), so CLI, SSH, web, REST, gRPC, and MCP receive the exact same `opererr` refusal without per-interface edits. |
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "Every message a user sees names the problem, why, and the exact fix" | agrees | The shared refusal is built with `opererr.New` naming `"ipsec engine not running"`, why SAs cannot be read or cleared and how to start/diagnose the engine, and `fix: show vpn ipsec \| status`. |
| `docs/architecture/ike/ipsec-10-cli-diag.md` | Decisions | the `// Design:` page of `internal/component/ike/cmd/show_ipsec.go` and `ipsec.go` | "The SA table is an atomic pointer; the active peer map is behind a mutex and readers get snapshot copies." | agrees | Ownership-checked clearing of `activePeersMap` runs under `peersMu.Lock()` alongside `dataplaneChanged()`, preserving the mutex and snapshot-copy invariant. |
| `docs/architecture/ike/ipsec-dataplane-inspection.md` | Decision: a failed read is an error, never an empty table | anchored to `internal/component/ike/cmd/show_ipsec.go` | "The causes are distinct and an operator acts differently on each, so each one gets its own message and none of them collapses into an empty result." | agrees | Extends this exact rule from the dataplane backend to the IKE engine itself so engine-down never collapses into `sas: []`, `terminated: 0`, or `"peer not found"`. |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `// Design:` of `internal/component/ike/engine/register.go` and `apply.go` | "The IPsec engine (the `ike` plugin) runs inside the daemon only, for now" | agrees | Keeps `ike` in-process only (`RunsInProcessOnly`) and cleans up its in-process `activePeersMap` beside `activeTablePtr` when `runEngine` exits. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/site/terminaldemo` | "Publish development documentation under `release/master/`" | agrees | Changes no documentation release path; only updates the demo validator's CLI check. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/site/terminaldemo` | "Use the feature catalogue for discovery, a primary operator guide for instructions" | agrees | Operator refusal behavior is documented in the primary guide `docs/guide/ipsec.md`, not duplicated in a parallel setup guide. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/site/terminaldemo` | "Validate rendered examples using the checkout's daemon and the CLI parser" | agrees | `validate_topic_ipsec.go` continues validating against the live showcase daemon through `showcaseCLI`. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/site/terminaldemo` | "For Codex CLI, use the in-process adapter and verified reads." | agrees | Touches no hook adapter or Codex CLI integration. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/site/terminaldemo` | "`le` and `ze` are separate programs, and `le` contains no tool that loads Ze." | agrees | `validate_topic_ipsec.go` calls `showcaseCLI("show vpn ipsec \| status \| json \| no-more")` against the running `ze` binary and imports no Ze engine or plugin root. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/site/terminaldemo` | "`le` hands the building of an appliance image to `ze-host`." | agrees | Touches no appliance image builder or `le` linking boundary. |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Every engine operation names the message it carries or `none` with a reason" | agrees | Adds no engine RPC operation and alters no bus-filter authorization profile. |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Leaves event-bus delivery and `monitor vpn ipsec` subscription semantics untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "At boot, a plugin that only an optional dependency edge loads" | agrees | Does not change plugin boot failure policy; `ike` still auto-loads from `vpn` and stays down when `vpn` is absent. |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Touches no ExaBGP `AS_SET` grant or process spawning rule. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "we should use/store the hash of the yang we pre-compiled" | agrees | Changes no YANG schema or precompiled YANG cache logic. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "A fresh download generates the built-in YANG cache on its first build." | agrees | Checks no generated YANG files into Git. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "The interactive CLI and config editor follow shell key conventions" | agrees | Touches no CLI keybindings or editor quit behavior. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "The settings a client gives feature X" | agrees | Adds no YANG config nodes; IPsec CLI commands stay owned by `ze_ike`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | Touches no BGP or BFD YANG modules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | Touches no BFD client configuration grammar. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | Touches no editor session adoption behavior. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "The adoption offer is by identity (account and origin)." | agrees | Touches no editor session adoption identity rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Adopting requires the `config set` permission" | agrees | Touches no editor adoption permissions. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Only the sessions of the same user and the same origin are offered" | agrees | Touches no editor session scoping. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "The config editor's session verbs are verb first" | agrees | Touches no config editor session verbs. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "The allow and deny source lists of a service are checked by the service itself" | agrees | Touches no service source-list ACL enforcement. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | Touches no WireGuard or firewall configuration. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes." | agrees | Touches no address-group definition or reference syntax. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | Touches no empty address-group commit validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | Touches no `none` address-list handling. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "A deny, drop or reject rule whose own address list is the literal `[ none ]`" | agrees | Touches no literal `[ none ]` rule handling. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody" | agrees | Touches no blocking rule naming a group holding `none`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Every named definition a config references by `@name` lives under `policy`" | agrees | Touches no `policy` named-definition registries. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "An address group names each source of its members by the form of its entries" | agrees | Touches no address-group `cidr`/`dns` leaf names. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "A list may name a defined empty group alongside other members." | agrees | Touches no mixed empty-group list validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | Touches no `policy` group list names. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "A nonempty group with no address of the table’s family is refused" | agrees | Touches no address-family compatibility checks in policy groups. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | Touches no service `allow-from`/`deny-from` matching. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Equal-length matches on both service lists deny access." | agrees | Touches no service ACL tie-breaking. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "A management access change that would lock out the committing session" | agrees | Touches no confirmed-commit lockout protection. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | Touches no startup `policy` root pruning logic. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Investigate chained set lookups and XFRM marks before setting any expansion limit" | agrees | Touches no IPsec SPD expansion limits or XFRM marks. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | Touches no address-group membership source rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | Touches no URL address-group fetching. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | Touches no address-group inversion syntax. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | Touches no `invert yes` validation rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit" | agrees | Touches no `dynamic` group inversion refusal. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Correlated `(source, destination)` 2-tuples stay separate from unary `address-group`" | agrees | Touches no policy pair-group definitions. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Add `external` as a 6th mutually exclusive firewall-augmented membership source" | agrees | Touches no `external` policy group membership source. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "The two 2026-12-18 rows above are superseded where they add `policy address-pair-group`" | agrees | Touches no `address-pair-group` or `external` group lowering. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "When the same YANG structure or type is needed in two places" | agrees | Adds or duplicates no YANG definitions. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Use `tcp-mss` for the fixed MSS in firewall and policy routing rules" | agrees | Touches no `tcp-mss` or `key-chain` leaves. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Every service that contacts a configured server states the source address of its packets" | agrees | Touches no outbound server `source-address` config rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "The source address of the row above is set on each server, not once for the service" | agrees | Touches no per-server `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Ze has no built-in server. It contacts no outside service" | agrees | Contacts no outside service and adds no built-in server default. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | Preserves mandatory explicit `local-address` on IPsec peers; all new `.ci` fixtures specify explicit `local-address`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Completion lists the well-known public DNS servers" | agrees | Touches no DNS or whois server completions. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "On a service that binds its own listeners (`service dns-resolver`" | agrees | Touches no `source-address listener` or `source-listener` config. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "The 2026-12-12 `policy` root protection row above stands with the earlier-configuration start path" | agrees | Touches no startup `policy` rescue behavior. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Preserves kernel/VPP data-plane mismatch validation unchanged. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "A configuration that holds such a mismatch is refused at daemon start" | agrees | Preserves data-plane mismatch handling unchanged (as superseded by the 2026-11-26 row). |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | Touches no VPP firewall verifier or `ze:backend` annotation. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | Preserves `kernel` and `vpp` selector spellings unchanged. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Touches no BGP export filter or next-hop rewriting. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets`" | agrees | Touches no BGP `policychain.Sets` configuration. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | Touches no built-in BGP next-hop engine steps. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address)" | agrees | Touches no BGP export chain next-hop provenance folding. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "Egress-only next-hop modes (`self`, `unchanged`, `auto`)" | agrees | Touches no policy statement next-hop validation. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | Touches no BGP next-hop forwarding distinction. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "Every automatic filter-chain member Ze inserts" | agrees | Touches no BGP implied-filter publication. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | When a bad IPsec service or data-plane mismatch leaves `ike` unstarted at boot, our refusal accurately reports `"ipsec engine not running"` and points to `show doctor` / `show vpn ipsec \| status` instead of pretending the engine holds zero SAs. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "The rule of 2026-11-23 above, that a configuration which holds a feature" | agrees | When startup leaves `vpn` off in memory due to `doctor-dataplane-mismatch`, `show vpn ipsec` and `clear vpn ipsec sa` now refuse with `"ipsec engine not running"` (and direct to `show doctor` / `show vpn ipsec \| status`) rather than silently reporting empty SAs. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | `ike` remains a non-`HoldsBoot` service block; its boot behavior is unchanged. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Superseded by the 2026-12-14 row; this spec adds no mandatory plugin declaration. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "When a plugin whose `mandatory` value is `yes` fails at boot" | agrees | Superseded by the 2026-12-14 row; this spec adds no management-only recovery mode. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "Keep existing plugin failure handling. This supersedes both plugin proposals" | agrees | Keeps existing plugin lifecycle and failure handling untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | Touches no BGP reactor lock or published peer list. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | Touches no BGP reactor command locking. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Touches no BGP peer failure reporting. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "An accepted configuration commit retries every BGP neighbour" | agrees | Touches no BGP neighbour commit retry behavior. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Touches no firewall term schema. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | Touches no MPLS or `sysrib` routing paths. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Touches no authorization profile definitions. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "A BGP prefix-list entry may name an address group" | agrees | Touches no BGP prefix-list address-group expansion. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | Touches no BGP shared router-ID handling. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "Ze never starts with a policy route (`policy route`) left out" | agrees | Touches no policy-route startup rescue handling. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | Touches no earlier-configuration rescue path. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/` | "By default a long-lived stale route is to be withheld from every BGP neighbor" | agrees | Touches no BGP LLGR stale-route advertisement. |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `internal/component/ike/engine/` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Touches no Docker interop capability gating. |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `internal/component/ike/engine/` | "End the historical 4.2 api-flow comparison when the first route has been added back" | agrees | Touches no ExaBGP 4.2 compatibility fixture. |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `internal/component/ike/engine/` | "Repair the scoped VPN helper startup race in spec #4." | agrees | Touches no ExaBGP 4.2 VPN helper fixture. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to `internal/component/ike/engine/` | "Static policy groups hold values without per-entry expiry." | agrees | Touches no firewall table sets or static policy groups. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to `internal/component/ike/engine/` | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | Touches no dynamic policy groups in firewall tables. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to `internal/component/ike/engine/` | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | Touches no dynamic set sliding expiry. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to `internal/component/ike/engine/` | "The 2026-12-13 cross-table row above is narrowed under the Linux `nf_tables` limit" | agrees | Touches no single-table dynamic group restriction. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to `internal/component/ike/engine/` | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | Touches no firewall reload preservation. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An operator or API client invokes `show vpn ipsec` (bare, `| limit peer <name>`, `| status`, or `| summary`), `clear vpn ipsec sa all`, or `clear vpn ipsec sa peer <name>` over any command surface (CLI, SSH, web, REST, gRPC, or MCP).
- The shared command dispatcher parses pipe operations and YANG arguments, validates default selectors and value kinds, and invokes the registered builtin RPC handler (`ze-ike:show-vpn-ipsec`, `ze-ike:clear-vpn-ipsec-sa`, or `ze-ike:clear-vpn-ipsec-sa-peer`).

### Transformation Path
1. On `show vpn ipsec` (bare or `| limit peer <name>`), `handleShowVPNIPsec` loads `engine.ActiveTable()`. If nil, both `showVPNIPsecAllSAs` and `showVPNIPsecPeerDetail` return `ipsecEngineNotRunningResponse()` (`StatusError` built with `plugin.OperatorErrorResponse(opererr.New(...))`). If non-nil, they return the sorted SA rows (`sas: [...]`, empty array when running with zero SAs) or the peer's `ike-sas` detail (or `"peer not found"` naming peers holding an active SA).
2. On `show vpn ipsec | status` and `show vpn ipsec | summary`, `handleShowVPNIPsec` checks `running := table != nil`. When `running` is false, both return `StatusDone` with `engine-running: false` and zero counts without reading stale peers. When `running` is true, both read `engine.ActivePeers()` and `table.All()` as today.
3. On `clear vpn ipsec sa all`, `handleClearIPsecSAAll` rejects trailing tokens, then calls `count, err := engine.TerminateAllSAs()`. Inside `engine.TerminateAllSAs`, `peersMu.Lock()` checks `activePeersMap == nil` atomically and returns `(0, ErrEngineNotRunning)` without racing shutdown; the handler translates `errors.Is(err, engine.ErrEngineNotRunning)` into `ipsecEngineNotRunningResponse()`. When the engine is running, it tears down every peer session, triggers `reEstablishFn`, and returns `StatusDone` with `action: "clear-all"` and `terminated: count`.
4. On `clear vpn ipsec sa peer <name>`, `handleClearIPsecSAPeer` validates the `name` leaf and token count, then calls `found, err := engine.TerminatePeerSA(name)`. Inside `engine.TerminatePeerSA`, `peersMu.Lock()` checks `activePeersMap == nil` and returns `(false, ErrEngineNotRunning)`; the handler translates that into `ipsecEngineNotRunningResponse()`. When the engine is running and `found` is false, it returns `"clear vpn ipsec sa peer: peer not found: <name>"`; when `found` is true, it tears down that peer, triggers `reEstablishFn`, and returns `StatusDone` with `action: "clear-peer"` and `peer: name`.
5. When `runEngine` initializes at Stage 2 (`ensureInitialized`), it stores `activeTablePtr.Store(table)` and `setActivePeersFor(table, state.peers)` (recording `table` as the owner of `activePeersMap` under `peersMu`). On every exit of `runEngine` after initialization, the deferred teardown runs `state.shutdown(log)`, calls `clearActivePeers(table)` (under `peersMu`, clearing `activePeersMap` to `nil` and advancing `dataplaneChanged()` only when `activePeersOwner == table`), and calls `activeTablePtr.CompareAndSwap(table, nil)`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Command surface (CLI/SSH/web/REST/gRPC/MCP) ↔ Daemon dispatcher | Shared command registry and builtin RPC dispatch (`ze-ike:show-vpn-ipsec`, `ze-ike:clear-vpn-ipsec-sa`, `ze-ike:clear-vpn-ipsec-sa-peer`) | Yes |
| `ike/cmd` ↔ `ike/engine` | Direct in-process Go calls (`ActiveTable`, `ActivePeers`, `TerminateAllSAs`, `TerminatePeerSA`) inside the `ze_ike` component (`RunsInProcessOnly`) | Yes |
| `le` terminal demo validator ↔ `ze` daemon | External CLI invocation `showcaseCLI("show vpn ipsec \| status \| json \| no-more")` | Yes |

### Changed-Wire Census

**Search evidence:** Searched `internal/`, `cmd/`, `pkg/`, `test/`, `demos/`, `docs/`, `website/`, and `features/` with `rg -n 'show vpn ipsec|clear vpn ipsec|monitor vpn ipsec|ze-ike:'` and `rg -n 'ActiveTable|ActivePeers|TerminateAllSAs|TerminatePeerSA|peerInfoMap'`. Positive controls confirmed: `internal/component/ike/cmd/show_ipsec.go` (`wireShowVPNIPsec`), `internal/component/ike/cmd/ipsec.go` (`ze-ike:clear-vpn-ipsec-sa`, `ze-ike:clear-vpn-ipsec-sa-peer`), `internal/le/site/terminaldemo/validate_topic_ipsec.go` (`requireTopicIPsecAbsent`), `internal/test/fixture/tunnel_fixture_ipsec_childless.go`, `internal/test/fixture/plugin_fixture_show_mtu.go`, `demos/terminal/topics/ipsec/show.tape`, `test/ipsec/ipsec-sa-show.ci`, `test/ipsec/ipsec-clear-sa.ci`, `test/reload/ipsec-added-live.ci`, and external CLI/API/MCP callers via `ze-ipsec-cmd.yang`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `ze-ike:show-vpn-ipsec` | writer | `internal/component/ike/cmd/show_ipsec.go` (`handleShowVPNIPsec`, `showVPNIPsecAllSAs`, `showVPNIPsecPeerDetail`, `showVPNIPsecStatus`, `showVPNIPsecSummary`) | Bare handler returns `StatusDone` + `sas: []` on nil `ActiveTable()`; peer-detail returns `StatusError` with internal why text; `\| status` and `\| summary` return `StatusDone` with `engine-running` | Change: bare and `\| limit peer` both return shared `ipsecEngineNotRunningResponse()` on nil `ActiveTable()`; preserve `StatusDone` `sas`/`ike-sas` payloads while engine runs and `\| status`/`\| summary` `engine-running: false` |
| `ze-ike:show-vpn-ipsec` | reader | `internal/le/site/terminaldemo/validate_topic_ipsec.go` (`requireTopicIPsecAbsent`) | Runs `showcaseCLI("show vpn ipsec \| json \| no-more")` BEFORE `vpn` is configured and asserts `[]` | Change: query `show vpn ipsec \| status \| json \| no-more` and assert `engine-running == false` and `active-ike-sas == 0` |
| `ze-ike:show-vpn-ipsec` | reader | `internal/le/site/terminaldemo/validate_topic_ipsec.go` (`readTopicIPsecPeer`), `demos/terminal/topics/ipsec/show.tape`, `internal/test/fixture/tunnel_fixture_ipsec_childless.go`, `internal/test/fixture/plugin_fixture_show_mtu.go`, `test/ipsec/*.ci`, `test/reload/ipsec-added-live.ci`, `test/reload/ipsec-local-address-type-change.ci` | Every one invokes `show vpn ipsec` only while `vpn { ipsec { ... } }` is active and the engine is running | Preserve: engine is running at every invocation; add `test/ipsec/ipsec-engine-down-refused.ci` and `test/ipsec/ipsec-engine-stopped-refused.ci` to cover engine-down |
| `ze-ike:show-vpn-ipsec` | reader | `internal/component/ike/cmd/show_ipsec_test.go` (`TestShowIPsecSA_NoEngine`, `TestShowIPsecPeer_NoEngine`, `TestShowIPsecStatus_NoEngine`), `complete_peer_test.go` (`TestCompletePeersWithSANoEngine`) | `TestShowIPsecSA_NoEngine` asserts `StatusDone` + empty `sas` on nil table | Change under `ze-test-judge`: replace `TestShowIPsecSA_NoEngine` with no-engine refusal check; strengthen `TestShowIPsecPeer_NoEngine` |
| `ze-ike:show-vpn-ipsec` | reader | Outside-repo operators, CLI scripts, SSH sessions, REST/gRPC/MCP clients | Receive command envelope (`{"status":"error","error":"..."}` / stderr + non-zero exit) via shared command dispatcher | Change (intentional fix): receive `StatusError` naming `"ipsec engine not running"` and `fix: show vpn ipsec \| status` when engine is down; documented in `docs/guide/ipsec.md` and `command.RegisterFailures` |
| `ze-ike:clear-vpn-ipsec-sa` | writer | `internal/component/ike/cmd/ipsec.go` (`handleClearIPsecSAAll`) + `internal/component/ike/engine/register.go` (`TerminateAllSAs`) | Returns `StatusDone` + `terminated: 0` when `activePeersMap == nil` | Change: `TerminateAllSAs` returns `(0, ErrEngineNotRunning)` on nil `activePeersMap`; handler returns shared `ipsecEngineNotRunningResponse()` |
| `ze-ike:clear-vpn-ipsec-sa` | reader | `internal/component/ike/cmd/ipsec_test.go` (`TestClearIPsecSA_AllNoEngine`), `ipsec_dispatch_test.go` (`TestClearIPsecSABareIsRefused`), `test/ipsec/ipsec-clear-sa.ci`, `test/ipsec/ipsec-clear-reestablish.ci`, `test/ipsec/ipsec-teardown-leaves-nothing.ci`, `test/ipsec/ipsec-show-dataplane-kernel.ci` | `TestClearIPsecSA_AllNoEngine` asserts `StatusDone` + `terminated: 0`; `TestClearIPsecSABareIsRefused` dispatches with no engine; all `.ci` tests run with `vpn` active | Change unit tests under `ze-test-judge` (`TestClearIPsecSA_AllNoEngine` asserts refusal; `TestClearIPsecSABareIsRefused` installs active engine); preserve all `.ci` tests |
| `ze-ike:clear-vpn-ipsec-sa` | reader | Outside-repo operators, CLI scripts, SSH sessions, REST/gRPC/MCP clients | Receive command envelope via shared command dispatcher | Change (intentional fix): receive `StatusError` naming `"ipsec engine not running"` and `fix: show vpn ipsec \| status` instead of `terminated: 0` when engine is down; documented in `docs/guide/ipsec.md` and `command.RegisterFailures` |
| `ze-ike:clear-vpn-ipsec-sa-peer` | writer | `internal/component/ike/cmd/ipsec.go` (`handleClearIPsecSAPeer`) + `internal/component/ike/engine/register.go` (`TerminatePeerSA`) | Returns `"peer not found: <name>"` when `activePeersMap == nil` | Change: `TerminatePeerSA` returns `(false, ErrEngineNotRunning)` on nil `activePeersMap`; handler returns shared `ipsecEngineNotRunningResponse()` |
| `ze-ike:clear-vpn-ipsec-sa-peer` | reader | `internal/component/ike/cmd/ipsec_test.go` (`TestClearIPsecSA_PeerNotFound`), `ipsec_dispatch_test.go` (`TestClearIPsecSAPeerBothSpellings`), `internal/le/site/terminaldemo/validate_topic_ipsec.go`, `demos/terminal/topics/ipsec/show.tape`, `test/ipsec/ipsec-clear-reestablish-peer.ci` | Both unit tests run with no engine installed; demo and `.ci` run with `vpn` active | Change unit tests under `ze-test-judge` (install active empty peer map for peer-not-found / leaf-binding tests, add `TestClearIPsecSA_PeerNoEngine`); preserve demo and `.ci` tests |
| `ze-ike:clear-vpn-ipsec-sa-peer` | reader | Outside-repo operators, CLI scripts, SSH sessions, REST/gRPC/MCP clients | Receive command envelope via shared command dispatcher | Change (intentional fix): receive `StatusError` naming `"ipsec engine not running"` and `fix: show vpn ipsec \| status` instead of `"peer not found"` when engine is down; documented in `docs/guide/ipsec.md` and `command.RegisterFailures` |

### Integration Points
- `engine.ActiveTable`, `engine.ActivePeers`, `engine.ErrEngineNotRunning`, `engine.TerminateAllSAs`, `engine.TerminatePeerSA` - shared engine state accessors and teardown entry points.
- `command.RegisterFailures` (`internal/component/command/failure.go`) - declares the no-engine failure mode for `show vpn ipsec`, `clear vpn ipsec sa all`, and `clear vpn ipsec sa peer`.
- `plugin.OperatorErrorResponse` + `opererr.New` - standard three-line operator refusal envelope across every command surface.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | All refusals flow through the registered RPC handlers (`handleShowVPNIPsec`, `handleClearIPsecSAAll`, `handleClearIPsecSAPeer`), `plugin.OperatorErrorResponse`, and the shared command dispatcher; no CLI/SSH/MCP/REST special cases. |
| No unintended coupling (components stay isolated) | Yes | Changes stay inside `internal/component/ike/cmd`, `internal/component/ike/engine`, and the CLI-driving demo validator `internal/le/site/terminaldemo`; no cross-component imports added and `ze_ike` compile-out boundary is preserved. |
| No duplicated functionality (extends existing, does not recreate) | Yes | One shared `ipsecEngineNotRunningResponse()` / `opererr.New` constant triple serves all four handler branches and `command.RegisterFailures`; teardown extends `runEngine`'s existing defer beside `activeTablePtr.CompareAndSwap`. |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No hot-path wire or packet-processing allocations; refusal returns a static constant `opererr.Error` and `clearActivePeers` only clears two pointer fields under `peersMu`. |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | No core/shared package is edited; command failure declarations register from `internal/component/ike/cmd` `init()` via `command.RegisterFailures`. |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Introduces no new command, flag, view, or plugin name. Searched `internal/component/command/`, `internal/component/plugin/dispatch/`, and `internal/plugins/help/` for failure-table lists; all help/catalog surfaces derive failures dynamically from `command.DeclaredForCommand` / `command.FailuresForCommand`. |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | A daemon built with `ze_ike` starts with `ActiveTable() == nil` and `ActivePeers() == nil` when the config has no `vpn` block, making AC-1..AC-4 reachable through the live daemon | `internal/component/ike/engine/register.go` (`ConfigRoots: ["vpn"]`, `ConfigReads: ["pki", "policy"]`), `internal/component/plugin/server/startup_autoload.go` (`getConfigPathAutoLoaded`), and `test/reload/ipsec-added-live.ci` | AC-1..AC-4 would only be reachable after an engine stop | Confirmed live by `test/ipsec/ipsec-engine-down-refused.ci` (20/20 `stress-repro` PASS on Linux) | confirmed |
| A-2 | Removing `vpn` via a live SSH commit (`delete vpn`, `commit now`) stops the auto-loaded `ike` plugin process and causes `runEngine` to run its deferred teardown while the daemon stays up | `internal/component/plugin/server/startup_autoload.go` (`rootRemovalStopsOwner`, `stopCollectedProcesses`) and `reload_dataplane_writer.go` (`collectReloadStopProcesses`) | Removing `vpn` would leave `runEngine` running with an empty config, requiring a different trigger for AC-5 | Confirmed live by `test/ipsec/ipsec-engine-stopped-refused.ci` (20/20 `stress-repro` PASS on Linux) | confirmed |
| A-3 | `internal/le/site/terminaldemo/validate_topic_ipsec.go` (`requireTopicIPsecAbsent`) is the only non-unit-test in-repo caller invoking `show vpn ipsec` or `clear vpn ipsec sa` without `vpn` configured | Full-repo search of `test/`, `internal/`, `cmd/`, and `demos/` for `show vpn ipsec` and `clear vpn ipsec` | Another test or demo script would break when `show vpn ipsec` refuses with no engine | Confirmed by repo search (`git grep` across `docs/`, `features/`, `website/`, `internal/`, `test/`) and passing `terminaldemo` + `ipsec` `.ci` tests | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Clearing `activeTablePtr` and `activePeersMap` in `runEngine` defer races concurrent `show`/`clear`/`status` RPC handlers | Go `-race` failure in `ike/engine` or `ike/cmd` tests | `SATable` is mutex-protected so a handler holding a loaded `*SATable` finishes safely; `clearActivePeers(table)` holds `peersMu.Lock()` and checks `activePeersOwner == table`; `TerminateAllSAs`/`TerminatePeerSA` check `activePeersMap == nil` under the same `peersMu.Lock()`; `showVPNIPsecStatus`/`Summary` gate `configured-peers` on `running`. |
| R-2 | Changing `TerminateAllSAs() (int, error)` and `TerminatePeerSA(name) (bool, error)` misses a caller | Compilation failure in `ike/engine` or `ike/cmd` | Full-repo grep showed only `internal/component/ike/cmd/ipsec.go` and `internal/component/ike/engine/reconcile_test.go`; update all callers in the same phase. |
| R-3 | `clearActivePeers` accidentally clears a pre-existing sentinel peer map on Stage 1 abort | `TestRunIKEEngineInertOnStage1Abort` fails | Guard `clearActivePeers(table)` inside `if !initialized.Load() { return }` AND compare `activePeersOwner == table` under `peersMu.Lock()`. |
| R-4 | Modifying existing defect-encoding unit tests (`TestShowIPsecSA_NoEngine`, `TestClearIPsecSA_AllNoEngine`, `TestClearIPsecSA_PeerNotFound`, `TestClearIPsecSABareIsRefused`, `TestClearIPsecSAPeerBothSpellings`) triggers the test-weakening gate | Commit gate rejects unapproved test edits | Route every modified existing test through an independent `ze-test-judge` agent during implementation and record the `Weakening-approved:` approval before committing. |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Operators or scripts running `show vpn ipsec` or `clear vpn ipsec sa` when the engine IS running could be falsely refused (if engine state is cleared too early or ownership check is inverted), or scripts expecting `show vpn ipsec` to return `[]` before `vpn` is configured (`requireTopicIPsecAbsent`) fail until updated. Live IKE/ESP data traffic is unaffected. |
| How is it reverted? | Single commit revert touching `internal/component/ike/cmd`, `internal/component/ike/engine`, `internal/le/site/terminaldemo`, `test/ipsec/`, and `docs/guide/ipsec.md`; no persistent storage, config schema, or wire protocol migration involved. |
| Who else touches this path? | `internal/component/ike/cmd` (display/clear handlers), `internal/component/ike/engine` (`runEngine` lifecycle, `health.go`, `metrics.go`, `inertness_test.go`), `internal/component/web/page_vpn_ipsec.go` (reads `ActiveTable()`), and `internal/le/site/terminaldemo/validate_topic_ipsec.go`. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `show vpn ipsec`, `show vpn ipsec \| limit peer <name>`, `clear vpn ipsec sa all`, `clear vpn ipsec sa peer <name>` on daemon with no `vpn` config | → | `handleShowVPNIPsec` / `handleClearIPsecSAAll` / `handleClearIPsecSAPeer` → `ipsecEngineNotRunningResponse` | `test/ipsec/ipsec-engine-down-refused.ci` |
| Live SSH commit `delete vpn` stops `ike` plugin while daemon stays up, then `show vpn ipsec \| status`, `show vpn ipsec`, `show vpn ipsec \| limit peer`, `clear vpn ipsec sa all`, `clear vpn ipsec sa peer` | → | `runEngine` defer (`clearActivePeers` + `activeTablePtr.CompareAndSwap`) → `showVPNIPsecStatus` + `ipsecEngineNotRunningResponse` | `test/ipsec/ipsec-engine-stopped-refused.ci` |
| `show vpn ipsec` on daemon with running IKE engine and zero SAs | → | `showVPNIPsecAllSAs` returning `StatusDone` with `sas: []` | `test/ipsec/ipsec-engine-stopped-refused.ci` (pre-removal empty-engine check) and `test/ipsec/ipsec-sa-show.ci` |

## Acceptance Criteria

Each command runs through the daemon's shared command dispatcher, the single path shared by CLI, SSH, web, REST, gRPC, and MCP.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Daemon running with `ze_ike` linked and no IKE engine running; operator runs `show vpn ipsec` | Returns `StatusError` built via `opererr.New` with problem `"ipsec engine not running"`, plain-language why stating that IPsec SAs cannot be read or cleared and this is not an empty SA table (plus how to start `vpn ipsec` or check `show doctor`), and last line `fix: show vpn ipsec \| status`, with nil `Data` | None: no `StatusDone` or empty `sas` array may be returned while no IKE engine is running. |
| AC-2 | Same condition; operator runs `clear vpn ipsec sa all` | `engine.TerminateAllSAs()` returns `(0, engine.ErrEngineNotRunning)` and the handler returns `StatusError` carrying the exact three-line refusal of AC-1 (problem `"ipsec engine not running"`, shared why, `fix: show vpn ipsec \| status`) with nil `Data` | Argument validation errors (trailing tokens after `all`) still refuse before querying the engine because malformed syntax is independent of engine state. |
| AC-3 | Same condition; operator runs `clear vpn ipsec sa peer <name>` (both positional and `name <name>` spellings) | `engine.TerminatePeerSA(name)` returns `(false, engine.ErrEngineNotRunning)` and the handler returns `StatusError` carrying the exact three-line refusal of AC-1 (problem `"ipsec engine not running"`, shared why, `fix: show vpn ipsec \| status`) with nil `Data` | Argument validation errors (missing peer name, trailing tokens, length outside 1..255) still refuse before querying the engine. |
| AC-4 | Same condition; operator runs `show vpn ipsec \| limit peer <name>` (and its shorthand `show vpn ipsec <name>`) | Returns `StatusError` built via `opererr.New` carrying problem `"ipsec engine not running"`, the shared plain-language operator why of AC-1, and last line `fix: show vpn ipsec \| status`, matching AC-1 verbatim | Dispatcher-level grammar/selector refusals (two trailing words, empty or >255-byte peer name) still run before the handler. |
| AC-5 | IKE engine ran (`vpn { ipsec { ... } }` active), then stopped via `runEngine` exit (live SSH `delete vpn` + `commit now`, or clean `runEngine` shutdown in unit tests) while the daemon stays up | Both `engine.ActiveTable()` and `engine.ActivePeers()` become `nil` (while Stage 1 abort preserves pre-existing sentinels); `show vpn ipsec \| status` and `show vpn ipsec \| summary` return `StatusDone` with `engine-running: false` and `configured-peers: 0`; and AC-1 through AC-4 all return the shared three-line refusal | Pre-existing sentinel globals during a Stage 1 abort (`!initialized.Load()` or non-matching owner token) remain untouched per `TestRunIKEEngineInertOnStage1Abort`. |
| AC-6 | IKE engine running with zero active SAs (e.g., `vpn { ipsec { unmatched bypass; } }` with no peers, or peer with no established SA yet) | `show vpn ipsec` returns `StatusDone` with `sas: []`; `clear vpn ipsec sa all` returns `StatusDone` with `action: "clear-all"` and `terminated: 0`; `clear vpn ipsec sa peer nonexistent` returns `StatusError` naming `"peer not found: nonexistent"` | None for the running-engine case: genuine emptiness and genuine unknown-peer answers stay intact once an engine is running. |
| AC-7 | Offline or live command failure metadata lookup (`command.FailuresForCommand` / `command.DeclaredForCommand`) for `show vpn ipsec`, `clear vpn ipsec sa all`, and `clear vpn ipsec sa peer` | Each of the three exact command paths returns a `CommandFailure` entry whose `Message`, `Why`, and `Fix` match the runtime `opererr` refusal constants verbatim | `show vpn ipsec dataplane *` and `monitor vpn ipsec` do not inherit this failure declaration (`RegisterFailures` is exact-path with no inheritance). |
| AC-8 | Terminal demo IPsec validator (`internal/le/site/terminaldemo`, `requireTopicIPsecAbsent`) runs against a showcase daemon with no `vpn` block | Queries `show vpn ipsec \| status \| json \| no-more`, decodes the JSON object, and validates `engine-running == false` and `active-ike-sas == 0` | None: no caller in the repository continues to depend on `show vpn ipsec` returning `[]` when no engine is running. |

**Test-change governance:** `TestShowIPsecSA_NoEngine` (`show_ipsec_test.go`), `TestClearIPsecSA_AllNoEngine` and `TestClearIPsecSA_PeerNotFound` (`ipsec_test.go`), and `TestClearIPsecSABareIsRefused` and `TestClearIPsecSAPeerBothSpellings` (`ipsec_dispatch_test.go`) currently encode or rely on the old no-engine empty/zero/not-found behavior. Updating them MUST be judged by an independent `ze-test-judge` agent (`ai/META-DECISIONS.md`, "Test changes") against `dataplaneReadError`'s stated contract and `ai/rules/principles.md`.

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs `show vpn ipsec`, `show vpn ipsec \| limit peer site-b`, `clear vpn ipsec sa all`, or `clear vpn ipsec sa peer site-b` on a router with no `vpn` configured | Command surface → daemon dispatcher → `handleShowVPNIPsec` / `handleClearIPsecSAAll` / `handleClearIPsecSAPeer` → `ActiveTable()` nil / `ErrEngineNotRunning` → `ipsecEngineNotRunningResponse()` | `test/ipsec/ipsec-engine-down-refused.ci` |
| 2 | Follows the refusal's `fix: show vpn ipsec \| status` on the same router | Command surface → daemon dispatcher → `showVPNIPsecStatus` → `StatusDone` with `engine-running: false`, `configured-peers: 0` | `test/ipsec/ipsec-engine-down-refused.ci` |
| 3 | Removes `vpn` from a running router over SSH (`delete vpn`, `commit now`) and inspects or clears IPsec SAs afterwards | SSH commit → `stopCollectedProcesses` stops `ike` → `runEngine` defer clears `activePeersMap` and `activeTablePtr` → `show vpn ipsec \| status` shows `engine-running: false`, and `show vpn ipsec` / `clear vpn ipsec sa` refuse with `ipsec engine not running` | `test/ipsec/ipsec-engine-stopped-refused.ci` |
| 4 | Runs `show vpn ipsec` and `clear vpn ipsec sa all` while the IKE engine is running with zero SAs or active SAs | Command surface → daemon dispatcher → `showVPNIPsecAllSAs` (`sas: []` or SA rows) / `handleClearIPsecSAAll` (`terminated: N`) | `test/ipsec/ipsec-engine-stopped-refused.ci`, `test/ipsec/ipsec-sa-show.ci`, `test/ipsec/ipsec-clear-sa.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestShowIPsecSA_NoEngine` (`internal/component/ike/cmd/show_ipsec_test.go`, judged replacement) | AC-1: `show vpn ipsec` returns `StatusError` with `"ipsec engine not running"`, plain why text, and `fix: show vpn ipsec \| status`, with nil `Data` | |
| `TestShowIPsecPeer_NoEngine` (`internal/component/ike/cmd/show_ipsec_test.go`, strengthened) | AC-4: `show vpn ipsec \| limit peer <name>` returns the exact same three-line `opererr` text as AC-1 | |
| `TestShowIPsecStatusAndSummary_NoEngine` (`internal/component/ike/cmd/show_ipsec_test.go`) | AC-5: `show vpn ipsec \| status` and `\| summary` report `engine-running: false` and `configured-peers: 0` even if `activePeersMap` were stale | |
| `TestClearIPsecSA_AllNoEngine` (`internal/component/ike/cmd/ipsec_test.go`, judged replacement) | AC-2: `clear vpn ipsec sa all` returns the exact same `StatusError` refusal as AC-1 when no engine runs, with nil `Data` | |
| `TestClearIPsecSA_PeerNoEngine` (`internal/component/ike/cmd/ipsec_test.go`, new) | AC-3: `clear vpn ipsec sa peer <name>` (both positional and `name <name>`) returns the exact same `StatusError` refusal as AC-1 when no engine runs, not `"peer not found"` | |
| `TestClearIPsecSA_AllEmptyRunningEngine` & `TestClearIPsecSA_PeerNotFound` (`internal/component/ike/cmd/ipsec_test.go`, judged update) | AC-6: with an active engine holding zero peers, `clear vpn ipsec sa all` returns `StatusDone` (`terminated: 0`) and `clear vpn ipsec sa peer nonexistent` returns `"peer not found: nonexistent"` | |
| `TestClearIPsecSABareIsRefused` & `TestClearIPsecSAPeerBothSpellings` (`internal/component/ike/cmd/ipsec_dispatch_test.go`, judged update) | Preserves prefix-refusal and leaf-binding coverage with an active engine installed | |
| `TestIPsecNoEngineFailuresDeclared` (`internal/component/ike/cmd/show_ipsec_test.go`, new) | AC-7: `command.FailuresForCommand` returns the matching no-engine `CommandFailure` for `show vpn ipsec`, `clear vpn ipsec sa all`, and `clear vpn ipsec sa peer`, and does not leak to `show vpn ipsec dataplane sa` or `monitor vpn ipsec` | |
| `TestRunIKEEngineInertOnStage1Abort` (`internal/component/ike/engine/inertness_test.go`, extended) & `TestTerminateNoEngineReturnsError` (`internal/component/ike/engine/reconcile_test.go`, new) | AC-5: after `runEngine` exits, `ActiveTable() == nil`, `ActivePeers() == nil`, `TerminateAllSAs()` returns `(0, ErrEngineNotRunning)`, and `TerminatePeerSA("x")` returns `(false, ErrEngineNotRunning)`; Stage 1 abort still preserves sentinel `activePeersMap` | |
| `TestRequireTopicIPsecAbsentChecksStatus` (`internal/le/site/terminaldemo/validator_evidence_test.go`, new) | AC-8: validates the status JSON decoding helper rejects `engine-running: true` or non-zero `active-ike-sas` and accepts `engine-running: false` | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| N-A (no new numeric inputs introduced; existing `clear vpn ipsec sa peer` name length 1..255 and `\| limit spi` 1..4294967295 are unchanged) | N-A | N-A | N-A | N-A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ipsec-engine-down-refused` | `test/ipsec/ipsec-engine-down-refused.ci` | AC-1..AC-4: daemon starts without `vpn`; `engine-steps` runs `show vpn ipsec`, `show vpn ipsec \| limit peer site-b`, `clear vpn ipsec sa all`, and `clear vpn ipsec sa peer site-b`, asserting each fails with `"ipsec engine not running"` and `fix: show vpn ipsec \| status`, then runs `show vpn ipsec \| status` and `show vpn ipsec \| summary` asserting `"engine-running":false` | |
| `ipsec-engine-stopped-refused` | `test/ipsec/ipsec-engine-stopped-refused.ci` | AC-5 & AC-6: daemon starts with `vpn { ipsec { unmatched bypass; } }` (zero peers, `ze_test_ike_dataplane=recording`, SSH enabled); verifies `show vpn ipsec \| status` reports `engine-running: true` and `show vpn ipsec \| json` returns `[]` (AC-6); SSH session commits `delete vpn` + `commit now` stopping `ike`; verifies `show vpn ipsec \| status` reports `engine-running: false` and `show vpn ipsec`, `show vpn ipsec \| limit peer site-b`, `clear vpn ipsec sa all`, and `clear vpn ipsec sa peer site-b` all fail with `"ipsec engine not running"` (AC-5) | |
| `ipsec-sa-show`, `ipsec-status-show`, `ipsec-clear-sa`, `ipsec-peer-show` | `test/ipsec/ipsec-sa-show.ci`, `test/ipsec/ipsec-status-show.ci`, `test/ipsec/ipsec-clear-sa.ci`, `test/ipsec/ipsec-peer-show.ci` | Regression proof: all existing running-engine IPsec CLI functional tests remain green | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N-A (Scope is `cli`; no IKEv2 or ESP wire-protocol encoding, FSM transition, or kernel XFRM install behavior changes) | N-A | N-A | N-A | |

## Subsystems changed

- `internal/component/ike/cmd` - shared no-engine refusal for `show vpn ipsec` (bare and `| limit peer <name>`), `clear vpn ipsec sa all`, and `clear vpn ipsec sa peer <name>`; command failure registration; updated unit and dispatch tests
- `internal/component/ike/engine` - ownership-checked clear of `activePeersMap` paired with `activeTablePtr` on every exit of `runEngine`, and explicit `ErrEngineNotRunning` return from `TerminateAllSAs` and `TerminatePeerSA`
- `internal/le/site/terminaldemo` - update the pre-commit IPsec absence check in the IPsec terminal demo validator to query `show vpn ipsec | status` for `engine-running: false` instead of expecting an empty SA list from `show vpn ipsec`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | Existing RPCs (`ze-ike:show-vpn-ipsec`, `ze-ike:clear-vpn-ipsec-sa`, `ze-ike:clear-vpn-ipsec-sa-peer`) keep their exact paths, arguments, and YANG descriptions |
| YANG validation constraints | No | No new config or command leaves added |
| YANG custom validators | No | No new validators needed |
| CLI commands/flags | No | Existing commands only; no new verbs, flags, or pipe operations |
| CLI grammar (keyword before value) | No | Grammar and pipe registrations are unchanged; verified by existing `TestIPsecStage4GatesAndChildBoundary` |
| Editor autocomplete | No | `completeConfiguredPeers` already returns empty completions when `ActivePeers()` is nil (`TestCompleteConfiguredPeersNoEngine`) |
| Functional test for new RPC/API | Yes | New `.ci` tests `test/ipsec/ipsec-engine-down-refused.ci` and `test/ipsec/ipsec-engine-stopped-refused.ci` prove the refusal and post-stop cleanup through the live daemon dispatcher |
| Pipe completeness | No | `StatusDone` payloads remain `plugin.Map` routed through `ApplyPipes`; `StatusError` responses use `plugin.OperatorErrorResponse` |
| Env var registration | No | No new environment variables |
| Doctor check for runtime dependencies | No | No new runtime dependency, socket, file, or binary; refusal directs operators to `show vpn ipsec \| status` (and `show doctor` when `vpn ipsec` is already configured) |
| Doctor code per problem class | No | No new `Warn`/`Error` log line or report-bus raise is introduced; operator refusals use `opererr.New` + `command.RegisterFailures` |
| Prometheus counters/metrics | No | `IPsecMetrics.Update()` already checks `ActiveTable() == nil` and clears dataplane gauges when the engine stops |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not a BGP family change |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/ipsec-cli-and-diagnostics.md` — add the two new real-path `.ci` tests to `Real-path tests` and note in `Description` that `show vpn ipsec` and `clear vpn ipsec sa` refuse when no IKE engine is running |
| 2 | Config syntax changed? | No | Verified against `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang`: no config leaf added or changed |
| 3 | CLI command added/changed? | Yes | `docs/guide/ipsec.md` (CLI section: document no-engine refusal vs empty running engine and `\| status` / `\| summary`) and `docs/guide/command-reference.md` (`### clear vpn ipsec sa`: document no-engine refusal before running-engine peer lookup); `docs/guide/command-catalogue.md` is generated from the live registry |
| 4 | API/RPC added/changed? | No | Wire methods and success envelopes are unchanged; failure response uses the standard `{"status":"error","error":"..."}` envelope (`docs/architecture/api/commands.md` unchanged) |
| 5 | Plugin added/changed? | No | `ike` registration name, roots, and process mode are unchanged (`docs/guide/plugins.md` unchanged) |
| 6 | Has a user guide page? | Yes | `docs/guide/ipsec.md` — CLI table and JSON-shape note (`show vpn ipsec` returns `[]` only while the engine runs; when stopped, `show vpn ipsec`, `show vpn ipsec \| limit peer`, and `clear vpn ipsec sa` return an error naming the stopped engine and `show vpn ipsec \| status`) |
| 7 | Wire format changed? | No | No IKEv2 or ESP wire bytes change |
| 8 | Plugin SDK/protocol changed? | No | `pkg/plugin/sdk` and `pkg/plugin/rpc` are untouched |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No RFC requirement changes (`standards/rfc/short/rfc7296.md` unchanged) |
| 10 | Test infrastructure changed? | No | Uses existing `.ci` `engine-steps` and `plugin/session-editor` fixtures (`docs/functional-tests.md` unchanged) |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Verified via `rg -l -i 'ipsec' website/compare/`: comparison pages describe IPsec capability presence, not engine-down CLI error wording |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ike/ipsec-10-cli-diag.md` (document the shared no-engine refusal, `RegisterFailures`, and why `monitor vpn ipsec` stays attachable before engine start) and `docs/architecture/ike/ipsec-7-ikev2-engine.md` (note `runEngine` clears both `activeTablePtr` and `activePeersMap` with ownership check on exit) |
| 13 | Route metadata keys added/changed? | No | Not a route-metadata change |
| 14 | Prometheus counters added/changed? | No | No metric names or labels change |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No plugin, event, command, or capability is added or renamed |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Checked via `./le spec citation anchors` and `git grep` over `docs/`, `features/`, `website/`. Affected and updated in this work: `docs/architecture/ike/ipsec-10-cli-diag.md`, `docs/architecture/ike/ipsec-7-ikev2-engine.md`, `docs/guide/ipsec.md`, `docs/guide/command-reference.md` (`### clear vpn ipsec sa` repaired at closure), and `features/ipsec-cli-and-diagnostics.md`. Unaffected declared/mentioned pages (each checked against the change): `docs/architecture/ike/ipsec-dataplane-inspection.md` (already states the no-empty-list rule for dataplane reads), `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (`handleClearIPsecSAPeer` cited for clearing an existing Child SA SPI collision), `docs/architecture/ike/ipsec-14-responder.md` (`TerminateAllSAs` and `TerminatePeerSA` cited for locking and generation invariant, still accurate), `docs/guide/production-diagnostics.md` (`handleShowVPNIPsec` and `showVPNIPsecStatus` cited for established-state debugging), `docs/architecture/testing/interop.md`, `docs/guide/anomaly.md`, `bgp-policy.md`, `configuration.md`, `ddos-mitigation.md`, `firewall.md`, `looking-glass.md`, `mrt-analysis.md`, `policy-routing.md`, `route-policy.md`, `rsvp-te.md`, `docs/plugin-development/schema.md`, and `features/ikev2-engine.md`. |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Updated `docs/guide/ipsec.md` (`## CLI`) and `docs/guide/command-reference.md` (`### clear vpn ipsec sa`); verified `website/use-cases/site-to-site-vpn/index.md` (runs `show vpn ipsec` after configuring `vpn ipsec`, still accurate) |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/ipsec-cli-and-diagnostics.md` | Missing the two new real-path `.ci` tests and silent on the no-engine refusal for `show vpn ipsec` / `clear vpn ipsec sa` | Phase 3 (refusal + docs) |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/ipsec.md`, `docs/guide/command-reference.md` | `docs/guide/ipsec.md` CLI/JSON tables needed engine-down refusal documentation; `docs/guide/command-reference.md` (`### clear vpn ipsec sa`) stated `An unknown peer name returns "peer not found"` without documenting the no-engine refusal (`ipsec engine not running`) | Phase 3 + Closure step 4 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: rg -l -i 'show vpn ipsec\|clear vpn ipsec' website/ --glob '!website/blog/**' --glob '!website/changes/**'` found `website/use-cases/site-to-site-vpn/index.md` (which runs commands only after configuring IPsec) and `website/data/command-equivalents.json` (command mapping only) | Nothing wrong on website-only pages | N-A |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: rg -l -i 'ipsec' docs/comparison.md website/compare/` found only `website/compare/nos/*.md` and `website/compare/igp*.md` capability matrices | No comparison page claims engine-down CLI output shape | N-A |
| Wiki (`grep -il "ipsec" ../wiki/*.md`) | `ipsec.md` (follows `docs/guide/ipsec.md`) | Wiki page `ipsec.md` trails `docs/guide/ipsec.md` until the next `/ze-doc-update` sync | wiki sync |

## Design presentation

### What changes

Every IPsec command that reads or clears live IKE Security Associations (`show vpn ipsec`, `show vpn ipsec | limit peer <name>`, `clear vpn ipsec sa all`, and `clear vpn ipsec sa peer <name>`) refuses with one shared operator error whenever no IKE engine is running, instead of returning an empty SA list, `terminated: 0`, or `"peer not found"`. The refusal names the stopped engine, explains in plain words that IPsec SAs cannot be read or cleared and that this is not an empty SA table, and gives `show vpn ipsec | status` as the fix/diagnostic command on the last line (while also naming `vpn ipsec` configuration and `show doctor` in the explanation). `show vpn ipsec | status` and `show vpn ipsec | summary` remain `StatusDone` diagnostic views reporting `engine-running: false`. In the engine, `runEngine`'s deferred cleanup clears `activePeersMap` with an ownership check beside `activeTablePtr.CompareAndSwap`, and `TerminateAllSAs` / `TerminatePeerSA` return `ErrEngineNotRunning` when no engine runs, so stopping `ike` on a live reload (`delete vpn`) immediately leaves every command reporting the stopped engine cleanly. The same refusal is registered via `command.RegisterFailures`, and `internal/le/site/terminaldemo`'s pre-commit absence check switches from `show vpn ipsec | json` to `show vpn ipsec | status | json`.

### Before and after

1. **`show vpn ipsec` when no IKE engine is running**
   - Before: exits 0 (`StatusDone`) with `[]` (empty `sas` list) — identical to a running engine that holds zero SAs.
   - After: exits non-zero (`StatusError`) with three lines:
     - Problem: `ipsec engine not running`
     - Why: `the IKEv2 engine is not running, so IPsec security associations cannot be read or cleared; this is not an empty SA table. Configure vpn ipsec and commit to start it, or run show doctor if vpn ipsec is already configured`
     - Fix: `fix: show vpn ipsec | status`

2. **`clear vpn ipsec sa all` when no IKE engine is running**
   - Before: exits 0 (`StatusDone`) with `action: "clear-all"` and `terminated: 0`.
   - After: exits non-zero (`StatusError`) with the exact same three-line refusal as example 1.

3. **`clear vpn ipsec sa peer site-b` when no IKE engine is running**
   - Before: exits non-zero (`StatusError`) with `clear vpn ipsec sa peer: peer not found: site-b` and `fix: show vpn ipsec`, misleading the operator into searching for a typo while the engine is down.
   - After: exits non-zero (`StatusError`) with the exact same three-line refusal as example 1.

4. **`show vpn ipsec | limit peer site-b` when no IKE engine is running**
   - Before: exits non-zero (`StatusError`) with `ipsec engine not running`, internal why `the IKE engine has not published an active SA table`, and `fix: show vpn ipsec | status`.
   - After: exits non-zero (`StatusError`) with the exact same plain-language three-line refusal as example 1.

5. **After `delete vpn` + `commit now` stops `ike` while the daemon stays up**
   - Before: `ActivePeers()` still returns the stopped engine's non-nil map; `show vpn ipsec`, `clear vpn ipsec sa all`, and `clear vpn ipsec sa peer` return empty/zero/peer-not-found instead of engine-not-running.
   - After: `runEngine` clears both `activeTablePtr` and `activePeersMap`; `show vpn ipsec | status` and `show vpn ipsec | summary` answer `engine-running: false` with `configured-peers: 0`, and examples 1–4 all hold.

6. **`monitor vpn ipsec` when no IKE engine is running**
   - Unchanged: subscribes to the daemon `ze.EventBus` and waits for `sa-up` / `child-up` events without refusing or writing non-JSON banner text, so operators can attach before committing `vpn ipsec` (matching `monitor bgp`).

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Check `engine.ActiveTable() == nil` inside `ipsec.go` without changing `TerminateAllSAs` / `TerminatePeerSA` signatures | Leaves a TOCTOU window between `ActiveTable()` and `peersMu.Lock()`, and leaves `TerminateAllSAs()` returning `0` and `TerminatePeerSA()` returning `false` on nil `activePeersMap` in violation of `ai/rules/principles.md` (zero/false must not mean engine-down). |
| Refuse `show vpn ipsec \| status` and `show vpn ipsec \| summary` when no engine runs | Both views explicitly carry `"engine-running": false` as a boolean field (`TestShowIPsecStatus_NoEngine` tests it) and `show vpn ipsec \| status` is the exact zero-placeholder diagnostic command operators run to confirm engine state. |
| Refuse `monitor vpn ipsec` or emit a plain-text status line when no engine runs | `monitor vpn ipsec` subscribes to `ze.EventBus` (like `monitor bgp`), so starting it before `vpn ipsec` is committed is a valid workflow to capture initial `sa-up` events, and emitting a non-event line would break NDJSON pipe parsing (`monitor vpn ipsec \| json`). |
| Use `set vpn ipsec ...` as the `fix:` line of the refusal | IPsec has no single `enabled true` leaf (unlike `set l2tp enabled true`); an operator needs either a `vpn ipsec` peer/group block or `show doctor` if `vpn ipsec` is already configured (for example when excluded by `doctor-dataplane-mismatch`). A `fix:` line with placeholders violates `ai/META-DECISIONS.md`; putting `show vpn ipsec \| status` on `fix:` and naming `vpn ipsec` and `show doctor` in `why` gives a paste-ready command with full guidance. |

### Documents departed from

none

### Choices for Thomas

none

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add failing functional tests for the real daemon entry points
   - Tests: `test/ipsec/ipsec-engine-down-refused.ci` (AC-1..AC-4) and `test/ipsec/ipsec-engine-stopped-refused.ci` (AC-5, AC-6)
   - Verify: both `.ci` tests parse cleanly and fail on current `main` because `show vpn ipsec` returns `[]` and `clear vpn ipsec sa all` returns `terminated: 0` when no engine runs, and `activePeersMap` stays non-nil after `delete vpn`.
2. **Phase: Engine teardown and error returns** -- complete `runEngine` cleanup and fail-closed terminate APIs in `internal/component/ike/engine`
   - Changes: add `ErrEngineNotRunning`, track `activePeersOwner` under `peersMu` via `setActivePeersFor(table, state.peers)` and `clearActivePeers(table)` paired with `activeTablePtr.CompareAndSwap(table, nil)` in `runEngine` defer, change `TerminateAllSAs() (int, error)` and `TerminatePeerSA(name) (bool, error)` to return `ErrEngineNotRunning` when `activePeersMap == nil`.
   - Tests: extend `TestRunIKEEngineInertOnStage1Abort` (assert `ActivePeers() == nil` after clean shutdown while Stage 1 abort keeps sentinel untouched), add `TestTerminateNoEngineReturnsError`, update `TestTerminateAllSAsReinitiates`.
   - Verify: `internal/component/ike/engine` unit tests fail before the change and pass with `-race` after.
3. **Phase: Shared no-engine refusal, failure declarations, and docs** -- unify refusals across `internal/component/ike/cmd` and update docs
   - Changes: extract shared `ipsecEngineNotRunningError()` / `ipsecEngineNotRunningResponse()` using `opererr.New` in `internal/component/ike/cmd/show_ipsec.go`, call it from `showVPNIPsecAllSAs`, `showVPNIPsecPeerDetail`, `handleClearIPsecSAAll`, and `handleClearIPsecSAPeer`; guard `configured-peers` behind `running` in `showVPNIPsecStatus` and `showVPNIPsecSummary`; register `command.RegisterFailures` on `show vpn ipsec`, `clear vpn ipsec sa all`, and `clear vpn ipsec sa peer`; update `docs/guide/ipsec.md`, `docs/architecture/ike/ipsec-10-cli-diag.md`, `docs/architecture/ike/ipsec-7-ikev2-engine.md`, and `features/ipsec-cli-and-diagnostics.md`.
   - Tests: update defect-encoding tests under independent `ze-test-judge` approval (`TestShowIPsecSA_NoEngine`, `TestClearIPsecSA_AllNoEngine`, `TestClearIPsecSA_PeerNotFound`, `TestClearIPsecSABareIsRefused`, `TestClearIPsecSAPeerBothSpellings`) and add `TestClearIPsecSA_PeerNoEngine`, `TestShowIPsecStatusAndSummary_NoEngine`, and `TestIPsecNoEngineFailuresDeclared`.
   - Verify: `internal/component/ike/cmd` unit tests pass with `-race`, and both `.ci` wiring tests turn green.
4. **Phase: Terminal demo validator update** -- update `internal/le/site/terminaldemo`
   - Changes: update `requireTopicIPsecAbsent` (`validate_topic_ipsec.go`) to run `show vpn ipsec | status | json | no-more` and assert `engine-running == false` and `active-ike-sas == 0`.
   - Tests: add `TestRequireTopicIPsecAbsentChecksStatus` in `validator_evidence_test.go`.
   - Verify: `internal/le/site/terminaldemo` unit tests pass and all IPsec functional tests pass.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-8 has an implementation at `file:line` and a passing unit or `.ci` test |
| Feature completeness | Every user story 1–4 executes through the real daemon command dispatcher without bypassing `ike/cmd` or `ike/engine` |
| Correctness | `clearActivePeers(table)` never clears a sentinel peer map on Stage 1 abort (`!initialized.Load()` or `activePeersOwner != table`); `TerminateAllSAs`/`TerminatePeerSA` check `activePeersMap == nil` under `peersMu.Lock()` with no TOCTOU window |
| Naming | Existing JSON keys (`sas`, `ike-sas`, `engine-running`, `configured-peers`, `active-ike-sas`, `established-sas`, `child-sas`, `action`, `terminated`, `peer`) stay lowercase kebab-case and unchanged |
| Data flow | `ike/cmd` reads `ike/engine` directly inside `ze_ike`; `internal/le/site/terminaldemo` reaches Ze only over `showcaseCLI` without linking Ze internals |
| Operator errors and doctor codes | All four no-engine refusals build one `opererr.New` error wrapped in `plugin.OperatorErrorResponse` with `fix: show vpn ipsec \| status` on the last line, pass `./le arch operator-error check`, and match `command.RegisterFailures` verbatim |
| Rule: `ai/META-DECISIONS.md` ("Test changes") | Every modified existing test (`TestShowIPsecSA_NoEngine`, `TestClearIPsecSA_AllNoEngine`, `TestClearIPsecSA_PeerNotFound`, `TestClearIPsecSABareIsRefused`, `TestClearIPsecSAPeerBothSpellings`) carries an independent `ze-test-judge` approval before commit |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Shared no-engine refusal in `internal/component/ike/cmd` + `command.RegisterFailures` | `./le test unit pkg path ./internal/component/ike/cmd/` and `./le arch operator-error check` |
| Ownership-checked `clearActivePeers` + `ErrEngineNotRunning` in `internal/component/ike/engine` | `./le test unit pkg path ./internal/component/ike/engine/` (including `TestRunIKEEngineInertOnStage1Abort` and `TestTerminateNoEngineReturnsError`) |
| Updated terminal demo absence check in `internal/le/site/terminaldemo` | `./le test unit pkg path ./internal/le/site/terminaldemo/` |
| Functional daemon proof for AC-1..AC-6 | `./le test functional ipsec` (including `ipsec-engine-down-refused.ci`, `ipsec-engine-stopped-refused.ci`, `ipsec-sa-show.ci`, `ipsec-status-show.ci`, `ipsec-clear-sa.ci`, `ipsec-peer-show.ci`) |
| Updated docs and feature declaration | `./le doc check all` and inspection of `docs/guide/ipsec.md`, `docs/architecture/ike/ipsec-10-cli-diag.md`, `docs/architecture/ike/ipsec-7-ikev2-engine.md`, `features/ipsec-cli-and-diagnostics.md` |
| Lint clean on changed packages | `./le go lint run scope "./internal/component/ike/cmd ./internal/component/ike/engine ./internal/le/site/terminaldemo"` |

### Security Review Checklist

| Check | What to look for |
|-------|------------------|
| Input validation | `clear vpn ipsec sa peer` still validates missing name, trailing tokens, and 1..255 length before querying the engine, and `clear vpn ipsec sa all` still refuses trailing tokens before touching the engine |
| Error leakage | No internal Go pointer, stack trace, or private key material appears in the no-engine refusal text; peer names in `clear vpn ipsec sa peer` are echoed only after engine-running check confirms peer lookup |
| Fail-closed reporting | No silent empty list or `terminated: 0` when the IKE engine is down (including when `vpn` was excluded at boot for a data-plane mismatch or stopped by reload) |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup (via `ze-test-judge` if editing an existing test) |
| Test fails on behavior mismatch | Re-read `internal/component/ike/cmd/show_ipsec.go`, `ipsec.go`, `engine/register.go`, and `plugin/server/startup_autoload.go`. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check whether `delete vpn` stops `ike` or keeps it running on empty config; if wrong assumption → DESIGN, if bug in teardown → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- Comparing the 2026-11-08 skeleton against current `main` caught three material drifts before implementation: (1) `show vpn ipsec sa` / `status` / `peer` were consolidated onto `show vpn ipsec` with `| status`, `| summary`, and `| limit peer <name>` (and envelope key `sas`), (2) `runEngine` already clears `activeTablePtr` via `CompareAndSwap` while still leaking `activePeersMap`, and (3) `internal/le/site/terminaldemo/validate_topic_ipsec.go` (`requireTopicIPsecAbsent`) calls `show vpn ipsec | json | no-more` before `vpn` is configured and would have broken if left out of the census.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `zero-value-as-valid-answer.md` | 2026-11-08 | `show vpn ipsec sa` and `clear vpn ipsec sa` read engine down as no SAs |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Return `ErrEngineNotRunning` directly from `TerminateAllSAs() (int, error)` and `TerminatePeerSA(name) (bool, error)` under `peersMu.Lock()` | Checking `engine.ActiveTable() == nil` in `ipsec.go` before calling the existing `int`/`bool` functions | Eliminates TOCTOU races during shutdown and ensures the engine API itself obeys `ai/rules/principles.md` (never returning `0` or `false` to mean engine-down). |
| Clear `activePeersMap` in `runEngine` defer via an ownership-checked `clearActivePeers(table)` paired with `activeTablePtr.CompareAndSwap(table, nil)` | Unconditionally calling `setActivePeers(nil)` in `runEngine` defer | Preserves Stage 1 abort inertness (`TestRunIKEEngineInertOnStage1Abort`) and prevents an exiting engine from clobbering a newer engine's published map. |
| Share one `opererr.New` refusal (`problem: "ipsec engine not running"`, plain operator `why`, `fix: "show vpn ipsec \| status"`) across all four handlers and register it via `command.RegisterFailures` | Keeping distinct messages per command or leaving `command.RegisterFailures` unset | Guarantees consistent UX across `show vpn ipsec`, `show vpn ipsec \| limit peer`, `clear vpn ipsec sa all`, and `clear vpn ipsec sa peer`, provides a paste-ready zero-placeholder fix command, and derives command failure documentation from one source (`ai/META-DECISIONS-SITUATIONAL.md`). |
| Keep `show vpn ipsec \| status` and `show vpn ipsec \| summary` returning `StatusDone` with `engine-running: false` | Refusing `\| status` and `\| summary` when no engine runs | Both views exist specifically to report `engine-running` as structured state (`TestShowIPsecStatus_NoEngine`), and `show vpn ipsec \| status` is the diagnostic command the refusal's `fix:` line points to. |
| Keep `monitor vpn ipsec` (`streamIPsecMonitor`) attachable when no IKE engine is running with no refusal and no banner line | Refusing `monitor vpn ipsec` when `ActiveTable() == nil`, or writing a warning banner line to `w` | `streamIPsecMonitor` subscribes to `ze.EventBus` (matching `monitor bgp`), so attaching before `vpn ipsec` is committed captures initial `sa-up` events, and a non-event banner line would corrupt NDJSON pipe parsing (`\| json`, `\| table`). |

## Known Limitations

- `show vpn ipsec dataplane sa/policy/drift` keep their existing `dataplaneReadError` / `activeDataplane` refusals (which already refuse a missing dataplane backend as an error, never an empty table); unifying their text with `opererr.New` is outside this spec's scope.
- `monitor vpn ipsec` remains without a dedicated `.ci` stream test (already tracked as a scope gap on `features/ipsec-cli-and-diagnostics.md`).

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
- [ ] AC-1..AC-8 all demonstrated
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
- [ ] Boundary tests for all numeric inputs (N-A: no new numeric inputs)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: CLI and engine-lifecycle scope only)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-ipsec-show-engine-down-reads-as-empty.md` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
- `internal/component/ike/engine/register.go`: added `ErrEngineNotRunning`, tracked `activePeersOwner` (`*SATable`) under `peersMu` via `setActivePeersFor` and `clearActivePeers`, paired `clearActivePeers(table)` with `activeTablePtr.CompareAndSwap(table, nil)` in `runEngine`'s Stage-2-guarded defer, and updated `TerminateAllSAs() (int, error)` and `TerminatePeerSA(name) (bool, error)` to return `ErrEngineNotRunning` when `activePeersMap == nil`.
- `internal/component/ike/cmd/show_ipsec.go` and `ipsec.go`: added shared constants (`msgIPsecEngineNotRunning`, `whyIPsecEngineNotRunning`, `fixShowVPNIPsecStatus`), `ipsecEngineNotRunningFailure`, and `ipsecEngineNotRunningResponse()`, unified all four no-engine refusal paths (`showVPNIPsecAllSAs`, `showVPNIPsecPeerDetail`, `handleClearIPsecSAAll`, `handleClearIPsecSAPeer`), gated `configured-peers` behind `running` in `showVPNIPsecStatus` and `showVPNIPsecSummary`, and registered the shared failure mode with `command.RegisterFailures` on `show vpn ipsec`, `clear vpn ipsec sa all`, and `clear vpn ipsec sa peer`.
- `internal/le/site/terminaldemo/validate_topic_ipsec.go`: updated `requireTopicIPsecAbsent` to run `show vpn ipsec | status | json | no-more` and validate `engine-running: false` and `active-ike-sas: 0` via `checkTopicIPsecAbsentStatus`.
- Unit and functional tests: added `test/ipsec/ipsec-engine-down-refused.ci` and `test/ipsec/ipsec-engine-stopped-refused.ci`; added `TestTerminateNoEngineReturnsError`, `TestClearIPsecSA_PeerNoEngine`, `TestClearIPsecSA_AllEmptyRunningEngine`, `TestShowIPsecStatusAndSummary_NoEngine`, `TestIPsecNoEngineFailuresDeclared`, and `TestRequireTopicIPsecAbsentChecksStatus`; extended `TestRunIKEEngineInertOnStage1Abort`; updated the 5 defect-encoding existing tests in `ike/cmd` with `ze-test-judge` approval (`89c3ccb1`).

### Bugs Found/Fixed
- `runEngine` defer cleared `activeTablePtr` without clearing `activePeersMap`, leaving `ActivePeers()`, `TerminateAllSAs()`, and `TerminatePeerSA()` reading a stopped engine's map after a live `delete vpn` reload; covered by `TestTerminateNoEngineReturnsError`, `TestRunIKEEngineInertOnStage1Abort`, and `test/ipsec/ipsec-engine-stopped-refused.ci`.
- `showVPNIPsecStatus` and `showVPNIPsecSummary` read `engine.ActivePeers()` unconditionally even when `table == nil`; guarded behind `if running` and covered by `TestShowIPsecStatusAndSummary_NoEngine`.

### Documentation Updates
- `docs/guide/ipsec.md`: updated `## CLI` and `| json` tables and added the stopped-engine explanation with source anchors to `internal/component/ike/cmd/show_ipsec.go`, `internal/component/ike/cmd/ipsec.go`, `internal/component/ike/cmd/monitor_ipsec.go`, and `internal/le/site/terminaldemo/validate_topic_ipsec.go` (landed in `551199e056`).
- `docs/guide/command-reference.md`: updated `### clear vpn ipsec sa` to document that both `clear vpn ipsec sa all` and `clear vpn ipsec sa peer <name>` refuse with `ipsec engine not running` and `fix: show vpn ipsec | status` when no engine is running instead of returning `terminated: 0` or `"peer not found"`, and updated source anchors to name `handleClearIPsecSAAll`, `handleClearIPsecSAPeer`, and `ipsecEngineNotRunningResponse` (repaired at closure in Commit A).
- `docs/architecture/ike/ipsec-10-cli-diag.md`: updated mutex/teardown and shared refusal decisions with source anchors to `register.go`, `show_ipsec.go`, `ipsec.go`, and `monitor_ipsec.go` (landed in `551199e056`).
- `docs/architecture/ike/ipsec-7-ikev2-engine.md`: updated dataplane-generation and `runEngine` shutdown paragraphs with source anchors to `register.go` (`setActivePeersFor`, `clearActivePeers`) (landed in `551199e056`).
- `features/ipsec-cli-and-diagnostics.md`: updated `Real-path tests`, `Doc review`, and `Description` with source anchors (`551199e056`), and expanded `cmd/...` paths in `Doc review` to full `internal/component/ike/cmd/...` paths in Commit A so `./le doc check links` resolves cleanly.
- `website/changes/fragments/ipsec-show-engine-down-reads-as-empty.md`: added news fragment covering `feature: ipsec-cli-and-diagnostics`, `pages: docs/guide/ipsec.md, docs/guide/command-reference.md`, and `compare: none: no comparison table describes engine-down IPsec CLI behavior`.
- `./le doc check all`: ran in closure; `doc-drift` (`compareWikiCatalogProducer`, `internal/le/doc/yangcontract/command_surfaces.go`) reported a mismatch on `clear vpn ipsec sa all` (`failures` present in live `ze` from `551199e056`, absent in the older `bin/builds/20261227T154411Z-bb48df0b52` staged `le` binary); digest anchors and documentation hierarchy passed; owed rerun after `le` rebuild.
- Public pages checked: all 14 pages from `./le doc pages list spec ipsec-show-engine-down-reads-as-empty` verified — `docs/guide/ipsec.md` (`551199e056`) and `docs/guide/command-reference.md` (Commit A) updated; the remaining 12 (`docs/architecture/testing/interop.md`, `docs/guide/anomaly.md`, `bgp-policy.md`, `configuration.md`, `ddos-mitigation.md`, `firewall.md`, `looking-glass.md`, `mrt-analysis.md`, `policy-routing.md`, `route-policy.md`, `rsvp-te.md`, `docs/plugin-development/schema.md`) and `docs/guide/production-diagnostics.md` verified accurate with no changes needed.
- Wiki follower left behind until next `/ze-doc-update` sync: `ipsec.md` (follows `docs/guide/ipsec.md`).

### Deviations from Plan
- None in code or tests. At closure step 4, repaired `docs/guide/command-reference.md` (`### clear vpn ipsec sa`) which still claimed `"peer not found"` without mentioning the no-engine refusal.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `docs/guide/command-reference.md` (`### clear vpn ipsec sa`, anchoring `internal/component/ike/cmd/ipsec.go` `handleClearIPsecSAAll`) was marked unaffected during `551199e056` and left stating `An unknown peer name returns "peer not found"` without noting the no-engine refusal | Both `clear vpn ipsec sa all` and `clear vpn ipsec sa peer <name>` refuse with `ipsec engine not running` and `fix: show vpn ipsec \| status` whenever no IKEv2 engine runs | Closure Step 4 review of all 14 Owed pages from `./le doc pages list` against `ipsec.go` | Repaired `docs/guide/command-reference.md` inline in Commit A and updated its source anchors |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Shared `opererr` refusal across all four SA show/clear paths | Done | `internal/component/ike/cmd/show_ipsec.go` (`ipsecEngineNotRunningResponse`, `showVPNIPsecAllSAs`, `showVPNIPsecPeerDetail`), `internal/component/ike/cmd/ipsec.go` (`handleClearIPsecSAAll`, `handleClearIPsecSAPeer`) | Shared constants and `ipsecEngineNotRunningResponse()` |
| Failure mode registration via `command.RegisterFailures` | Done | `internal/component/ike/cmd/show_ipsec.go` (`init`), `internal/component/ike/cmd/ipsec.go` (`init`) | Exact paths only, no child inheritance |
| `\| status` and `\| summary` keep `StatusDone` with `engine-running: false` and zero counts | Done | `internal/component/ike/cmd/show_ipsec.go` (`showVPNIPsecStatus`, `showVPNIPsecSummary`) | `configured-peers` gated on `running` |
| `runEngine` clears `activePeersMap` with ownership check beside `activeTablePtr` | Done | `internal/component/ike/engine/register.go` (`setActivePeersFor`, `clearActivePeers`, `runEngine`) | Paired with `activeTablePtr.CompareAndSwap(table, nil)` |
| `TerminateAllSAs` and `TerminatePeerSA` return `ErrEngineNotRunning` when stopped | Done | `internal/component/ike/engine/register.go` (`ErrEngineNotRunning`, `TerminateAllSAs`, `TerminatePeerSA`) | Checked atomically under `peersMu.Lock()` |
| `terminaldemo` absence check queries `show vpn ipsec \| status` | Done | `internal/le/site/terminaldemo/validate_topic_ipsec.go` (`checkTopicIPsecAbsentStatus`, `requireTopicIPsecAbsent`) | Validates `engine-running: false` and `active-ike-sas: 0` |
| `monitor vpn ipsec` stays attachable before engine start | Done | `internal/component/ike/cmd/monitor_ipsec.go` (`streamIPsecMonitor`) | Unchanged, subscribes to `ze.EventBus` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestShowIPsecSA_NoEngine` (`show_ipsec_test.go`), `test/ipsec/ipsec-engine-down-refused.ci` | Returns shared 3-line `StatusError`, nil `Data` |
| AC-2 | Done | `TestClearIPsecSA_AllNoEngine` (`ipsec_test.go`), `TestTerminateNoEngineReturnsError` (`reconcile_test.go`), `test/ipsec/ipsec-engine-down-refused.ci` | `(0, ErrEngineNotRunning)` -> shared 3-line `StatusError` |
| AC-3 | Done | `TestClearIPsecSA_PeerNoEngine` (`ipsec_test.go`), `TestTerminateNoEngineReturnsError` (`reconcile_test.go`), `test/ipsec/ipsec-engine-down-refused.ci` | `(false, ErrEngineNotRunning)` -> shared 3-line `StatusError` on both spellings |
| AC-4 | Done | `TestShowIPsecPeer_NoEngine` (`show_ipsec_test.go`), `test/ipsec/ipsec-engine-down-refused.ci` | Matches AC-1 verbatim |
| AC-5 | Done | `TestRunIKEEngineInertOnStage1Abort` (`inertness_test.go`), `TestTerminateNoEngineReturnsError` (`reconcile_test.go`), `TestShowIPsecStatusAndSummary_NoEngine` (`show_ipsec_test.go`), `test/ipsec/ipsec-engine-stopped-refused.ci` | Live SSH `delete vpn` stops `ike` and clears both globals |
| AC-6 | Done | `TestClearIPsecSA_AllEmptyRunningEngine` (`ipsec_test.go`), `TestClearIPsecSA_PeerNotFound` (`ipsec_test.go`), `TestTerminateNoEngineReturnsError` (`reconcile_test.go`), `test/ipsec/ipsec-engine-stopped-refused.ci`, `test/ipsec/ipsec-sa-show.ci`, `test/ipsec/ipsec-clear-sa.ci` | Running empty engine still returns `[]`, `terminated: 0`, `"peer not found"` |
| AC-7 | Done | `TestIPsecNoEngineFailuresDeclared` (`show_ipsec_test.go`) | Verbatim `CommandFailure` on the 3 commands; absent on dataplane/monitor |
| AC-8 | Done | `TestRequireTopicIPsecAbsentChecksStatus` (`validator_evidence_test.go`) | Validates `engine-running: false` & `active-ike-sas: 0`, rejects `[]` or missing keys |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestShowIPsecSA_NoEngine` | Done | `internal/component/ike/cmd/show_ipsec_test.go` (`TestShowIPsecSA_NoEngine`) | Approved by `ze-test-judge` (`89c3ccb1`) |
| `TestShowIPsecPeer_NoEngine` | Done | `internal/component/ike/cmd/show_ipsec_test.go` (`TestShowIPsecPeer_NoEngine`) | Strengthened to exact refusal equality |
| `TestShowIPsecStatusAndSummary_NoEngine` | Done | `internal/component/ike/cmd/show_ipsec_test.go` (`TestShowIPsecStatusAndSummary_NoEngine`) | Verifies `configured-peers: 0` even with stale peer map |
| `TestClearIPsecSA_AllNoEngine` | Done | `internal/component/ike/cmd/ipsec_test.go` (`TestClearIPsecSA_AllNoEngine`) | Approved by `ze-test-judge` (`89c3ccb1`) |
| `TestClearIPsecSA_PeerNoEngine` | Done | `internal/component/ike/cmd/ipsec_test.go` (`TestClearIPsecSA_PeerNoEngine`) | Both positional and `name` spellings |
| `TestClearIPsecSA_AllEmptyRunningEngine` & `TestClearIPsecSA_PeerNotFound` | Done | `internal/component/ike/cmd/ipsec_test.go` (`TestClearIPsecSA_AllEmptyRunningEngine`, `TestClearIPsecSA_PeerNotFound`) | `TestClearIPsecSA_PeerNotFound` approved by `ze-test-judge` (`89c3ccb1`) |
| `TestClearIPsecSABareIsRefused` & `TestClearIPsecSAPeerBothSpellings` | Done | `internal/component/ike/cmd/ipsec_dispatch_test.go` (`TestClearIPsecSABareIsRefused`, `TestClearIPsecSAPeerBothSpellings`) | Approved by `ze-test-judge` (`89c3ccb1`) |
| `TestIPsecNoEngineFailuresDeclared` | Done | `internal/component/ike/cmd/show_ipsec_test.go` (`TestIPsecNoEngineFailuresDeclared`) | Exact-path `FailuresForCommand` checks |
| `TestRunIKEEngineInertOnStage1Abort` & `TestTerminateNoEngineReturnsError` | Done | `internal/component/ike/engine/inertness_test.go` (`TestRunIKEEngineInertOnStage1Abort`), `internal/component/ike/engine/reconcile_test.go` (`TestTerminateNoEngineReturnsError`) | Ownership check + Stage 1 inertness + `ErrEngineNotRunning` |
| `TestRequireTopicIPsecAbsentChecksStatus` | Done | `internal/le/site/terminaldemo/validator_evidence_test.go` (`TestRequireTopicIPsecAbsentChecksStatus`) | 6 subcases covering valid, active, missing keys, legacy `[]` |
| `ipsec-engine-down-refused` | Done | `test/ipsec/ipsec-engine-down-refused.ci` | 20/20 `stress-repro` PASS on Linux `Rex Claude` |
| `ipsec-engine-stopped-refused` | Done | `test/ipsec/ipsec-engine-stopped-refused.ci` | 20/20 `stress-repro` PASS on Linux `Rex Claude` |
| `ipsec-sa-show`, `ipsec-status-show`, `ipsec-clear-sa`, `ipsec-peer-show` | Done | `test/ipsec/*.ci` | 4/4 regression PASS on Linux `Rex Claude` (1.2s) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/ike/engine/register.go` | Done | `551199e056` |
| `internal/component/ike/engine/inertness_test.go` | Done | `551199e056` |
| `internal/component/ike/engine/reconcile_test.go` | Done | `551199e056` |
| `internal/component/ike/cmd/show_ipsec.go` | Done | `551199e056` |
| `internal/component/ike/cmd/ipsec.go` | Done | `551199e056` |
| `internal/component/ike/cmd/show_ipsec_test.go` | Done | `551199e056` |
| `internal/component/ike/cmd/ipsec_test.go` | Done | `551199e056` |
| `internal/component/ike/cmd/ipsec_dispatch_test.go` | Done | `551199e056` |
| `internal/le/site/terminaldemo/validate_topic_ipsec.go` | Done | `551199e056` |
| `internal/le/site/terminaldemo/validator_evidence_test.go` | Done | `551199e056` |
| `test/ipsec/ipsec-engine-down-refused.ci` | Done | `551199e056` |
| `test/ipsec/ipsec-engine-stopped-refused.ci` | Done | `551199e056` |
| `docs/guide/ipsec.md` | Done | `551199e056` |
| `docs/architecture/ike/ipsec-10-cli-diag.md` | Done | `551199e056` |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Done | `551199e056` |
| `features/ipsec-cli-and-diagnostics.md` | Done | `551199e056` |
| `docs/guide/command-reference.md` | Done | Repaired `### clear vpn ipsec sa` in Commit A |
| `website/changes/fragments/ipsec-show-engine-down-reads-as-empty.md` | Done | Added in Commit A |

### Audit Summary
- **Total items:** 7 requirements, 8 ACs, 13 TDD rows, 18 files
- **Done:** All
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 doc repair beyond original list (`docs/guide/command-reference.md`, recorded in Mistake Log)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Every live IPsec SA show/clear command shares one `opererr` refusal (`ipsec engine not running`, plain why, `fix: show vpn ipsec \| status`) when no engine runs | Functional `.ci` + `stress-repro` + unit | `test/ipsec/ipsec-engine-down-refused.ci` (20/20 `stress-repro` PASS on Linux `Rex Claude`), `./le arch operator-error check` (`operator-error: OK`, 8 sites), `TestShowIPsecSA_NoEngine`, `TestShowIPsecPeer_NoEngine`, `TestClearIPsecSA_AllNoEngine`, `TestClearIPsecSA_PeerNoEngine` |
| `\| status` and `\| summary` stay `StatusDone` reporting `engine-running: false` and zero counts even after engine exit | Functional `.ci` + unit | `test/ipsec/ipsec-engine-down-refused.ci`, `test/ipsec/ipsec-engine-stopped-refused.ci`, `TestShowIPsecStatusAndSummary_NoEngine` |
| `runEngine` clears both `activeTablePtr` and `activePeersMap` with ownership check on exit; `TerminateAllSAs` / `TerminatePeerSA` return `ErrEngineNotRunning` when stopped | Functional `.ci` + `stress-repro` + unit | `test/ipsec/ipsec-engine-stopped-refused.ci` (20/20 `stress-repro` PASS on Linux `Rex Claude` after SSH `delete vpn` + `commit now`), `TestRunIKEEngineInertOnStage1Abort`, `TestTerminateNoEngineReturnsError` (`ike/engine` PASS 11.2s macOS / 129.9s Linux) |
| Genuine running-engine empty/unknown-peer answers and `monitor vpn ipsec` pre-start attachability preserved | Functional `.ci` + unit | `test/ipsec/ipsec-engine-stopped-refused.ci` (pre-removal AC-6 steps), `ipsec-sa-show`, `ipsec-status-show`, `ipsec-clear-sa`, `ipsec-peer-show` (4/4 PASS on Linux `Rex Claude`, 1.2s), `TestClearIPsecSA_AllEmptyRunningEngine`, `TestClearIPsecSA_PeerNotFound` |
| Command failure metadata registered and terminal demo validator updated | Unit | `TestIPsecNoEngineFailuresDeclared` (`ike/cmd` PASS 6.1s macOS / 19.3s Linux), `TestRequireTopicIPsecAbsentChecksStatus` (`terminaldemo` PASS 14.6s macOS / 25.0s Linux) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | All in-scope items (AC-1..AC-8) implemented and verified | — |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/ipsec-show-engine-down-reads-as-empty-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md` |
| `./le spec review check` | `OK (12 code files, clean, hashes match tmp/review/ipsec-show-engine-down-reads-as-empty-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md)` |
| Rounds | 1 |
| Reviewer lenses used | Code correctness & security, wiring & functional coverage, spec completeness & design-documents lens (97 rows), Ze Go style pass, documentation & 14 Owed public pages |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | ISSUE (docs only) | `### clear vpn ipsec sa` stated `An unknown peer name returns "peer not found"` and anchored only `handleClearIPsecSAAll` without documenting the shared no-engine refusal | `docs/guide/command-reference.md` (`### clear vpn ipsec sa`) | Updated prose and source anchors in Commit A (`handleClearIPsecSAAll`, `handleClearIPsecSAPeer`, `ipsecEngineNotRunningResponse`) |
| doc-2 | ISSUE (docs only) | `Doc review` row used bare `cmd/show_ipsec.go`, `cmd/ipsec.go`, `cmd/show_dataplane.go`, which `./le doc check links` flagged as dead root-relative `cmd/` paths | `features/ipsec-cli-and-diagnostics.md` (`Doc review`) | Expanded to full `internal/component/ike/cmd/...` and `internal/component/ike/engine/...` paths in Commit A |

## Pre-Commit Verification

### Files Exist (ls)
```
-rw-r--r--@ 1 thomas  staff   20618 27 Dec 15:31 docs/architecture/ike/ipsec-10-cli-diag.md
-rw-r--r--@ 1 thomas  staff   63660 27 Dec 15:32 docs/architecture/ike/ipsec-7-ikev2-engine.md
-rw-r--r--@ 1 thomas  staff  437114 27 Dec 16:01 docs/guide/command-reference.md
-rw-r--r--@ 1 thomas  staff  240499 27 Dec 15:30 docs/guide/ipsec.md
-rw-r--r--@ 1 thomas  staff    4919 27 Dec 15:31 features/ipsec-cli-and-diagnostics.md
-rw-r--r--@ 1 thomas  staff    4076 27 Dec 15:30 internal/component/ike/cmd/ipsec_dispatch_test.go
-rw-rw-r--@ 1 thomas  staff    6324 27 Dec 15:29 internal/component/ike/cmd/ipsec_test.go
-rw-rw-r--@ 1 thomas  staff    4108 27 Dec 15:22 internal/component/ike/cmd/ipsec.go
-rw-rw-r--@ 1 thomas  staff   22359 27 Dec 15:29 internal/component/ike/cmd/show_ipsec_test.go
-rw-rw-r--@ 1 thomas  staff   18969 27 Dec 15:22 internal/component/ike/cmd/show_ipsec.go
-rw-r--r--@ 1 thomas  staff   15110 27 Dec 15:22 internal/component/ike/engine/inertness_test.go
-rw-r--r--@ 1 thomas  staff   34514 27 Dec 15:21 internal/component/ike/engine/reconcile_test.go
-rw-r--r--@ 1 thomas  staff   63822 27 Dec 15:23 internal/component/ike/engine/register.go
-rw-rw-r--@ 1 thomas  staff   16281 27 Dec 15:22 internal/le/site/terminaldemo/validate_topic_ipsec.go
-rw-rw-r--@ 1 thomas  staff   32029 27 Dec 15:22 internal/le/site/terminaldemo/validator_evidence_test.go
-rw-r--r--@ 1 thomas  staff    3044 27 Dec 15:24 test/ipsec/ipsec-engine-down-refused.ci
-rw-r--r--@ 1 thomas  staff    4326 27 Dec 15:24 test/ipsec/ipsec-engine-stopped-refused.ci
-rw-r--r--@ 1 thomas  staff    1793 27 Dec 16:01 website/changes/fragments/ipsec-show-engine-down-reads-as-empty.md
```

| File | Exists | Evidence |
|------|--------|----------|
| `test/ipsec/ipsec-engine-down-refused.ci` | Yes | 3044 bytes (`551199e056`) |
| `test/ipsec/ipsec-engine-stopped-refused.ci` | Yes | 4326 bytes (`551199e056`) |
| `docs/guide/command-reference.md` | Yes | 437114 bytes (repaired in Commit A) |
| `website/changes/fragments/ipsec-show-engine-down-reads-as-empty.md` | Yes | 1793 bytes (added in Commit A) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | `show vpn ipsec` refuses with shared `opererr` when no engine runs | `show_ipsec.go` `showVPNIPsecAllSAs`; `TestShowIPsecSA_NoEngine` (PASS); `test/ipsec/ipsec-engine-down-refused.ci` (20/20 PASS) |
| AC-2 | `clear vpn ipsec sa all` returns `ErrEngineNotRunning` -> shared `opererr` | `register.go` `TerminateAllSAs`, `ipsec.go` `handleClearIPsecSAAll`; `TestTerminateNoEngineReturnsError` & `TestClearIPsecSA_AllNoEngine` (PASS); `ipsec-engine-down-refused.ci` (20/20 PASS) |
| AC-3 | `clear vpn ipsec sa peer <name>` returns `ErrEngineNotRunning` -> shared `opererr` | `register.go` `TerminatePeerSA`, `ipsec.go` `handleClearIPsecSAPeer`; `TestTerminateNoEngineReturnsError` & `TestClearIPsecSA_PeerNoEngine` (PASS); `ipsec-engine-down-refused.ci` (20/20 PASS) |
| AC-4 | `show vpn ipsec \| limit peer <name>` refuses verbatim with AC-1 | `show_ipsec.go` `showVPNIPsecPeerDetail`; `TestShowIPsecPeer_NoEngine` (PASS); `ipsec-engine-down-refused.ci` (20/20 PASS) |
| AC-5 | `runEngine` clears `activeTablePtr` & `activePeersMap` with ownership check; `\| status`/`\| summary` report `engine-running: false` | `register.go` (`setActivePeersFor`, `clearActivePeers`, `runEngine`), `show_ipsec.go` (`showVPNIPsecStatus`, `showVPNIPsecSummary`); `TestRunIKEEngineInertOnStage1Abort`, `TestShowIPsecStatusAndSummary_NoEngine` (PASS); `ipsec-engine-stopped-refused.ci` (20/20 PASS) |
| AC-6 | Running empty engine still returns `[]`, `terminated: 0`, `"peer not found"` | `TestClearIPsecSA_AllEmptyRunningEngine`, `TestClearIPsecSA_PeerNotFound` (PASS); `ipsec-engine-stopped-refused.ci` & 4 regression `.ci` tests (PASS) |
| AC-7 | `command.RegisterFailures` matches runtime refusal verbatim without child inheritance | `show_ipsec.go` (`ipsecEngineNotRunningFailure`, `init`), `ipsec.go` (`init`); `TestIPsecNoEngineFailuresDeclared` (PASS) |
| AC-8 | `requireTopicIPsecAbsent` checks `show vpn ipsec \| status` | `validate_topic_ipsec.go` (`checkTopicIPsecAbsentStatus`, `requireTopicIPsecAbsent`); `TestRequireTopicIPsecAbsentChecksStatus` (PASS) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Daemon with no `vpn` config (`show vpn ipsec`, `\| limit peer`, `clear vpn ipsec sa all`, `clear vpn ipsec sa peer`, `\| status`, `\| summary`) | `test/ipsec/ipsec-engine-down-refused.ci` | Yes (`engine-steps` sequence + 20/20 `stress-repro` PASS on Linux) |
| Running engine (`show`, `clear all`, `clear peer`), then SSH `delete vpn` + `commit now` stopping `ike` | `test/ipsec/ipsec-engine-stopped-refused.ci` | Yes (`session-editor` `delete vpn` + `commit now` sequence + 20/20 `stress-repro` PASS on Linux) |
| Running IPsec SA/status/clear/peer regressions | `test/ipsec/ipsec-sa-show.ci`, `ipsec-status-show.ci`, `ipsec-clear-sa.ci`, `ipsec-peer-show.ci` | Yes (4/4 PASS on Linux) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `test/ipsec/ipsec-engine-down-refused.ci` starts without `vpn` and hits `ipsec engine not running` on all 4 commands while `\| status`/`\| summary` report `engine-running: false` |
| A-2 | confirmed | `test/ipsec/ipsec-engine-stopped-refused.ci` runs SSH `delete vpn` + `commit now` and confirms `ike` stops and clears both `activeTablePtr` and `activePeersMap` |
| A-3 | confirmed | `git grep` over `docs/`, `features/`, `website/`, `internal/`, `test/` plus passing `terminaldemo` and `ipsec` `.ci` tests |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/guide/ipsec.md` CLI & JSON tables (`551199e056`) | `show_ipsec.go` (`ipsecEngineNotRunningResponse`, `showVPNIPsecAllSAs`, `showVPNIPsecPeerDetail`, `showVPNIPsecStatus`, `showVPNIPsecSummary`), `ipsec.go` (`handleClearIPsecSAAll`, `handleClearIPsecSAPeer`), `monitor_ipsec.go` (`streamIPsecMonitor`), `validate_topic_ipsec.go` (`requireTopicIPsecAbsent`) | Yes |
| `docs/guide/command-reference.md` `### clear vpn ipsec sa` (Commit A) | `ipsec.go` (`handleClearIPsecSAAll`, `handleClearIPsecSAPeer`), `show_ipsec.go` (`ipsecEngineNotRunningResponse`) | Yes |
| `docs/architecture/ike/ipsec-10-cli-diag.md` & `ipsec-7-ikev2-engine.md` (`551199e056`) | `register.go` (`ErrEngineNotRunning`, `setActivePeersFor`, `clearActivePeers`, `TerminateAllSAs`, `TerminatePeerSA`, `runEngine`), `show_ipsec.go`, `ipsec.go` | Yes |
| `features/ipsec-cli-and-diagnostics.md` (`551199e056`) | `test/ipsec/ipsec-engine-{down,stopped}-refused.ci`, `show_ipsec.go`, `ipsec.go` | Yes |
| Remaining 12 Owed pages + `docs/guide/production-diagnostics.md` + `ipsec-8`/`ipsec-14` | `git grep` over all 12 Owed pages + direct read of `production-diagnostics.md`, `ipsec-8-ikev2-child-xfrm.md`, `ipsec-14-responder.md` | Yes |
| `./le go style check` (10 edited Go files) & `./le test weakened check base origin/main` | `go style: OK` (10 Go files); `Test-relaxation audit: clean` (173 files examined) | Yes |
