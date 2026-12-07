# Spec: Daemon runtime one-off defects (3) - Plugin dispatch error preservation, completion RPC, and IPC auth cleanup

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Fixes four open plugin-infra/SDK defects: `dispatchCommandPeerResponse` discarding response data on error, plugin `Completable` commands missing from `ze cli` completion rows, plugin completion overloading `ExecuteCommand` (a Tab press runs the command), and dead test-only `ipc.Authenticate` functions accepting empty tokens. The fifth item, SDK recovery for plugin goroutines that panic, moved post-release on 2026-12-07 (`## Work Not Done`) |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent umbrella: `plan/release/fixes/spec-daemon-runtime-one-off-defects.md`. This child owns four of the five open `internal/component/plugin/` and `pkg/plugin/` journal rows routed from the umbrella; the fifth (`unguarded-goroutine-kills-the-process`, 2026-09-02) moved with item 2 to the post-release spec `## Work Not Done` names.

## Task

Fix four plugin-infrastructure and SDK defects, verified open at HEAD on 2026-11-26 and again on 2026-12-07. Item 2 is kept as a pointer so the item and AC numbers stay stable:

1. **Preserve `*plugin.Response` beside `dispatchErr` (`error-path-discards-data-already-received`, 2026-09-08).** In `(*Server).dispatchCommandPeerResponse` (`internal/component/plugin/server/dispatch.go`), when `s.dispatcher.Dispatch(cmdCtx, command)` returns both a non-nil `resp` and a non-nil `dispatchErr`, the function returns `nil, dispatchErr`, throwing away `resp.Data`, `resp.Error`, `resp.Warnings`, and `resp.RecordAnswerMetadata()`. Return `resp, dispatchErr` when `resp != nil` (preserving the existing logging and `refusePluginRequest` behavior) and ensure every caller (`dispatchCommandResponse` and its callers in `dispatch.go` and `dispatch_registry.go`, and the peer and destination callers in `dispatch_peer.go` and `dispatch_destination.go`) forwards the response's records, status, error sentence, and warnings rather than dropping them.
2. **Moved post-release on 2026-12-07: SDK recovery for plugin goroutines that panic (`unguarded-goroutine-kills-the-process`, 2026-09-02).** `ai/META-DECISIONS.md` ("Goal and scope") makes how ze behaves when a plugin fails, recovery included, post-release work: in the first release a plugin that fails may stop ze with no recovery. The item, its acceptance criterion (former AC-2), its test and its journal row now belong to child 4 of `plan/post-release/features/spec-fault-investigation-0-umbrella.md` (its AC-24), which owns the recovered-panic boundary (`internal/core/taskguard`) and the recovery sites that do not use it yet.
3. **Expose plugin `Completable` commands on `ze cli` (`unwired-feature`, 2026-11-11).** SSH `WireArgCompletion` / `WithArgCompletion` (`internal/component/plugin/server/arg_completion.go` `argumentPaths`) already walks `d.Registry().All()` for `Completable`. The remaining gap is `commandRows` (`internal/component/plugin/server/system.go`): its builtin rows set `Completable: cmd.Complete != nil`, while its plugin registry rows omit `Completable`, so `ze cli`'s `wireDaemonArgCompletion` never hangs value hints on plugin `Completable` commands. Set `Completable: cmd.Completable` on the registry rows and add tests through both SSH and `ze cli`.
4. **Dedicated plugin completion RPC instead of overloading `ExecuteCommand` (`field-carries-two-meanings`, 2026-11-15).** `handleArgComplete` (`internal/component/plugin/server/system.go`) sends `rpc.ExecuteCommandInput{Serial: serial, Command: cmd.Name, Args: completedArgs, Peer: partial}` via `conn.SendExecuteCommand`, making a Tab press indistinguishable from executing the command (so a mutating command like `update irr` would run on Tab). Because Ze is pre-release (`ai/META-DECISIONS.md`), add a dedicated `ze-plugin-callback:complete-command` RPC in `internal/core/ipc/yang/ze-plugin-callback.yang`, `pkg/plugin/rpc` (`MethodCompleteCommand`, `CompleteCommandInput`, `CompleteCommandOutput`, `MuxConn.SendCompleteCommand`, `DirectBridge` slot), and `pkg/plugin/sdk` (`(*Plugin).OnCompleteCommand`), and route `handleArgComplete` through it on both socket and `DirectBridge` transports with zero backward-compat fallback onto `ExecuteCommand`.
5. **Delete test-only `ipc.Authenticate` and `authenticateWithName` (`production-function-only-tests-call`, 2026-11-11).** Both functions in `internal/component/plugin/ipc/tls.go` have zero production callers (only `tls_test.go`) and still authenticate an empty token against an empty expected token. Delete both functions and migrate `internal/component/plugin/ipc/tls_test.go` onto `AuthenticateWithLookup` (which already refuses an empty expected token).

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, public `pkg/` API, process boundary
  → Constraint: a change under `pkg/` changes a published contract on purpose, with its page; `complete-command` and `OnCompleteCommand` land with `process-protocol.md` and `handlers.md` in the same change.
- [ ] `ai/doors/plugin-infra.md` - wire protocol, DirectBridge parity, Stage 1 declarations
  → Constraint: one engine-op entry per RPC and every feature over both transports; a forked plugin always takes the RPC path, so `complete-command` gets a `DirectBridge` slot and a socket method from one declaration.
- [ ] `docs/architecture/api/process-protocol.md` - callback RPCs, `report-issue`, wire format, `## Design decisions`
  → Decision: a callback RPC is declared in `ze-plugin-callback.yang` and named by its `ze:method`; `report-issue` is the only way a plugin reaches the report bus.
- [ ] `docs/architecture/api/ipc_protocol.md` - RPC types and framing
  → Constraint: answers are correlated by serial on one bidirectional connection; the new RPC reuses that framing.
- [ ] `docs/architecture/api/commands.md` - command answers and `## Design decisions`
  → Constraint: a pipe never changes what the command does; completion must not run the command either.
- [ ] `docs/architecture/cli/command-completion.md` - argument completion across SSH and `ze cli`
  → Constraint: every producer asks one predicate what its surface owes a command, so `commandRows` and `argumentPaths` must agree on `Completable`.
- [ ] `docs/architecture/plugin/plugin-system.md` - process boundary, SDK stays generic, `## Design decisions`
  → Constraint: the SDK carries no plugin-specific code; `OnCompleteCommand` is generic.

## Current Behavior (MANDATORY)

Re-verified at HEAD `ab1b1789a4` on 2026-12-07 (all five defects still present; line numbers updated; item 2's defect moved post-release the same day):

- [ ] `internal/component/plugin/server/dispatch.go` - `dispatchCommandPeerResponse` (L1011-1057) returns `nil, dispatchErr` (L1053) when `s.dispatcher.Dispatch` returns a non-nil `dispatchErr`, discarding any non-nil `resp`; `ErrSilent` answers `&plugin.Response{Status: plugin.StatusDone}, nil` (L1041-1043). Its callers are `dispatchCommandResponse` (L1007-1009, itself called at L973, L992 and from `dispatch_registry.go` L597), `dispatch_peer.go` L63 and `dispatch_destination.go` L25.
- [ ] `internal/component/plugin/server/arg_completion.go` - `argumentPaths` (L107-120) already includes `registered.Completable` commands for SSH `WireArgCompletion`/`WithArgCompletion`.
- [ ] `internal/component/plugin/server/system.go` - `commandRows` (L457-488) sets `Completable: cmd.Complete != nil` on builtin rows (L469) and omits `Completable` on plugin registry rows (L478); `handleArgComplete` (L725 onward) builds `rpc.ExecuteCommandInput` with `Peer: partial` and calls `conn.SendExecuteCommand` (L807-808).
- [ ] `internal/component/plugin/ipc/tls.go` - `Authenticate` (L86) and `authenticateWithName` (L290) remain present despite having callers only in `tls_test.go`, and compare SHA-256 digests with no empty-token guard; `AuthenticateWithLookup` (L160) is the production authenticator.

**Behavior to preserve:**
- `ErrSilent` in `dispatchCommandPeerResponse` still answers `&plugin.Response{Status: plugin.StatusDone}, nil`.
- Builtin argument completion (`RPCRegistration.Complete`) continues to win collisions over plugin commands and enforce `isAuthorizedCommandArgs`.
- `AuthenticateWithLookup` keeps constant-time SHA-256 comparison and empty-expected-token refusal.
- The SDK stays generic (`plugin-system.md`) and carries no plugin-specific code.

**Behavior to change:**
- `dispatchCommandPeerResponse` returns `resp, dispatchErr` when `resp != nil` so callers preserve records, status, error text, and warnings.
- `commandRows` sets `Completable: cmd.Completable` on plugin registry rows.
- `handleArgComplete` invokes the new `ze-plugin-callback:complete-command` RPC (`SendCompleteCommand` / `DirectBridge` / `sdk.OnCompleteCommand`) instead of `SendExecuteCommand`.
- `ipc.Authenticate` and `authenticateWithName` are deleted and their tests run against `AuthenticateWithLookup`.

## Existing Mechanisms (MANDATORY)

Verified at HEAD on 2026-12-07.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Plugin command dispatch | `internal/component/plugin/server/dispatch.go` `dispatchCommandPeerResponse`, `responseToDispatchOutput`; `pkg/plugin/sdk/sdk_engine.go` `answerValue` | `answerValue` and `responseToDispatchOutput` already preserve completed record answers beside failure (`cdb4156509`), but `dispatchCommandPeerResponse` still drops `resp` on `dispatchErr != nil` | Extends: returns `resp, dispatchErr` so records, status, error, and warnings survive the top server layer |
| Argument completion wiring and RPC | `internal/component/plugin/server/arg_completion.go` `WireArgCompletion`, `argumentPaths`; `internal/component/plugin/server/system.go` `commandRows`, `handleArgComplete`; `internal/core/ipc/yang/ze-plugin-callback.yang` | `argumentPaths` already walks plugin `Completable` commands for SSH, but `commandRows` omits `Completable` on plugin rows for `ze cli` and `handleArgComplete` overloads `execute-command` | Extends: sets `Completable: cmd.Completable` in `commandRows` and adds `ze-plugin-callback:complete-command` on both socket and `DirectBridge` |
| Plugin TLS auth | `internal/component/plugin/ipc/tls.go` `AuthenticateWithLookup`, `Authenticate`, `authenticateWithName` | Production uses `AuthenticateWithLookup` (which refuses empty expected tokens); `Authenticate` and `authenticateWithName` are test-only and accept empty tokens | Replaces: deletes `Authenticate` and `authenticateWithName` and migrates `tls_test.go` onto `AuthenticateWithLookup` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "DirectBridge is an in-process optimization of the same protocol, not a second protocol: an external plugin gets the same behavior over RPC." | agrees | `ze-plugin-callback:complete-command` works identically over TLS RPC and `DirectBridge`. |
| `ai/doors/plugin-infra.md` | Where it sits | the door covering `internal/component/plugin/`, `pkg/plugin/rpc/`, `pkg/plugin/sdk/` | "It is infrastructure and cannot be compiled out." | agrees | Keeps all RPC, DirectBridge, SDK, and server dispatch changes inside plugin infrastructure with zero BGP imports and no backward-compat shims. |
| `ai/doors/core.md` | Where it sits | the door covering `internal/core/ipc/yang` | "A core package is a library with no config-driven lifecycle and no registry side effect" | agrees | Adds the `complete-command` callback RPC to the `ze-plugin-callback` YANG module inside the core leaf package, with no registry side effect. |
| `docs/architecture/api/process-protocol.md` | Overview | `// Design:` page of the plugin server, ipc, `rpc` and `sdk` packages; modified by this spec | "Ze plugins communicate with the engine via newline-framed YANG RPCs over a" | agrees | Adds `ze-plugin-callback:complete-command` in YANG, `rpc`, and `sdk` on both socket and `DirectBridge` transports, preserves response data on error, and updates this page in the same change. |
| `docs/architecture/cli/command-completion.md` | The producers | `// Design:` page of `arg_completion.go`; modified by this spec | "Every producer asks one predicate what its surface owes a command:" | agrees | Sets `Completable: cmd.Completable` in `commandRows` and routes `handleArgComplete` through `ze-plugin-callback:complete-command` so SSH and `ze cli` complete plugin commands without executing them, updating this page in the same change. |
| `docs/plugin-development/handlers.md` | Registration | modified by this spec | "Register handlers before calling `Run()`:" | agrees | Documents `OnCompleteCommand` registration and usage for external plugin authors in the same change. |
| `docs/architecture/api/commands.md` | Overview | `// Design:` page of `pkg/plugin/rpc/types.go` and `pkg/plugin/sdk/sdk_callbacks.go` | "Ze uses verb-first command paths with JSON or text encoding." | agrees | Preserves command dispatch paths and record answer envelopes while keeping response data alongside errors in `dispatchCommandPeerResponse`. |
| `docs/architecture/api/ipc_protocol.md` | Overview | `// Design:` page of `pkg/plugin/rpc/types.go` | "Ze uses correlated, bidirectional RPC between the engine and plugins." | agrees | Adds `CompleteCommandInput` / `CompleteCommandOutput` correlated by `serial` on the bidirectional RPC channel. |
| `docs/architecture/plugin/plugin-system.md` | Where each layer lives | anchored to `pkg/plugin/sdk/` and `internal/component/plugin/` | "Callback abstraction for external plugins" | agrees | Keeps `pkg/plugin/sdk` generic (`OnCompleteCommand` carries no plugin-specific logic) and preserves process-boundary parity: the same callback answers over the socket and `DirectBridge`. |
| `docs/architecture/api/wire-format.md` | Transport | anchored to `pkg/plugin/rpc` and `internal/core/ipc/yang` | "Messages are UTF-8 lines terminated by exactly one newline byte (0x0A)." | agrees | `ze-plugin-callback:complete-command` uses the standard single-line newline-framed JSON RPC format. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | `complete-command` is an engine-to-plugin callback, not an engine operation; `checkEngineOpBusSend` in `dispatchCommandPeerResponse` is unchanged. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Event delivery queues are untouched; `complete-command` is a request with one answer, and no event is queued or dropped for it. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "a plugin that only an optional dependency edge loads" | agrees | Boot failure policy is untouched; a failed completion answers the Tab press with no candidates and never stops or drops the plugin. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | No grant is added; `complete-command` carries no privilege. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | No command path or pipe changes; completion moves to its own RPC. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it." | agrees | Completion stops reaching the command's execute handler, so Tab never changes what the command does. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | No restart marker or restore path changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | No text or table rendering changes; preserved records reach the same renderer. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "are declared command-owned pipe operations" | agrees | No BGP pipe operation changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "no `request interface` command" | agrees | No interface command is added. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | Query mode is untouched; `OnCompleteCommand` only acts in a running plugin, never in declare mode. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "it keeps the line intact and places an inline" | agrees | `\| implied` rendering is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path." | agrees | No participant registration changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list written on a participant replaces the destinations its messages have by registration" | agrees | No send destination changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list limits who may address a participant." | agrees | No receive source changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | No allow-list changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "compile into one filter per participant." | agrees | No filter compilation changes; the preserved response still passes `checkEngineOpBusSend`. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | No arbitration is added. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | No bus display changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI listener changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No RIB bus setting changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane validation changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No mismatch verdict changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall verifier changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No selector changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No next-hop handling changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | No policy authoring form changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into `policychain.Chain`" | agrees | `pkg/plugin/rpc` gains a callback, not a `FilterInsertion` extension. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets" | agrees | No chain folding changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No next-hop validation changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No forwarded or originated route handling changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | No implied-filter seam changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | Adds no startup exit or refusal; the four fixes act on running commands, completion and authentication only. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start: ze starts, that feature stays off" | agrees | Data-plane mismatch handling at start is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The essential services, which are the interfaces, the firewall, the FIB, the RIB" | agrees | Boot holding is untouched; no fix here changes what a plugin failure at boot does. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | The `mandatory` boot rule is untouched; no plugin is named in a central list. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | No reactor locking changes; the SDK emit path is unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family" | agrees | No BGP peer reporting changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour" | agrees | No neighbour retry changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | No firewall schema changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | No MPLS or RIB changes. |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | Deleting the test-only `ipc.Authenticate` leaves `AuthenticateWithLookup` and the managed listener untouched. |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "An authorized operator can commit the first or a later version of a declared device" | agrees | No fleet web editing changes. |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes it sends together" | agrees | No RIB output ordering changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No looking glass changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI), plus header auth for scripts/programs." | agrees | No login changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | No API authentication changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile against the underlying show commands" | agrees | Completion keeps `isAuthorizedCommandArgs`; no RBAC path changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "A browser that presents no credential to the web UI, or to a looking glass in `user` mode, is sent to the login page" | agrees | No redirect changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | No auth-mode name changes; the deleted `ipc.Authenticate` is not an operator surface. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | No listener TLS rule changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No RFC 8522 API changes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "An install of Ze that is not a package lives under /usr/local" | agrees | No install layout changes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The launcher runs the latest installed version" | agrees | No launcher changes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The systemd unit that ze install systemd writes runs the launcher." | agrees | No unit changes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Old versions are kept: installing a version removes no other." | agrees | No version management changes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The version commands take the spelling the CLI grammar requires" | agrees | No command is added. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "There is no install.sh." | agrees | No installer is added. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Ze does not require root to run." | agrees | No privilege changes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "A first-release version directory holds ze alone" | agrees | No release artifact changes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-06 | "the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | No unit or module loading changes. |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "It loads the connected routes source itself, as a dependency its own registration declares" | agrees | Autoload and dependency loading in the plugin server are untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only." | agrees | No config printing changes; completion candidates are command arguments, not config lines. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No grouped-list display changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | No validation hint or editor view changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list." | agrees | No parser or editor key handling changes. |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init` claims every discovered device by default" | agrees | `ze init` is untouched. |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init --confirm` takes only an explicit answer" | agrees | `ze init --confirm` is untouched. |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-12-06 | "no `request interface` mutation command (`migrate`, `up`, `down`, `mtu`, `mac`) or `MigrateInterface` RPC exists" | agrees | The only RPC added is the `complete-command` callback; no interface command or RPC is added. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of the yang we pre-compiled" | agrees | The new `rpc complete-command` reaches the precompiled schema only through `./le yang glue update`, which regenerates the cache and its hash, so a cache built before the change is refused. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build." | agrees | Only the YANG source changes in git; the regenerated built-in cache stays untracked. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "Ctrl+C cancels active overlays or confirmation prompts" | agrees | Tab completion changes which RPC answers it, not the CLI's key handling. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | No route refresh changes. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection." | agrees | No ExaBGP neighbor inspection changes. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | The wrapper endpoint stays an ordinary endpoint; it gets `complete-command` like any plugin and declares no completable command today. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB" | agrees | No RIB or bus routing changes. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery" | agrees | UPDATE delivery format is untouched. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "An operational command token position after a shared prefix accepts fixed keywords or operator-supplied values." | agrees | No command path is added; `complete-command` is a callback RPC, and the values it returns fill a position the command already declares. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`." | agrees | No configuration path changes. |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "After the configured offline grace period from declaration" | agrees | Fleet alarm timing is untouched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No looking-glass listener changes; the deleted `ipc.Authenticate` is the plugin connect-back's test-only helper. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | Certificate selection is untouched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting." | agrees | No certificate or start handling changes. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener" | agrees | No RFC 8522 API transport changes. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | No route refusal accounting changes; AC-1 preserves a command answer's records, not route refusals. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Plugin-to-daemon `dispatch-command` RPC returning both response data and an error.
- Tab completion on SSH (`WireArgCompletion`) and `ze cli` (`system:command-list` -> `wireDaemonArgCompletion` -> `handleArgComplete`).
- External plugin TLS handshake authentication (`AuthenticateWithLookup`).

### Transformation Path
1. `s.dispatcher.Dispatch` returns `(resp, dispatchErr)` -> `dispatchCommandPeerResponse` logs/reports error and returns `(resp, dispatchErr)` when `resp != nil` -> every caller preserves `resp`'s records, status, error, and warnings.
2. (Moved post-release with item 2.)
3. `commandRows` emits `Completable: cmd.Completable` -> `ze cli` wires `ArgumentHints` -> Tab calls `handleArgComplete` -> calls `conn.SendCompleteCommand` (`ze-plugin-callback:complete-command`) -> plugin `OnCompleteCommand` returns `[]Completion` without ever triggering `OnExecuteCommand`.
4. The `internal/component/plugin/ipc` tests exercise `AuthenticateWithLookup` directly; dead `Authenticate` and `authenticateWithName` no longer exist.

### Boundaries Crossed
- Public `pkg/plugin/rpc` and `pkg/plugin/sdk` contract (`CompleteCommandInput`/`Output`, `OnCompleteCommand`) updated together with the `ze-plugin-callback` YANG module and `docs/architecture/api/process-protocol.md` + `docs/plugin-development/handlers.md` (`ai/doors/system.md`: deliberate contract change, pre-release with zero backward-compat shim).

### Integration Points
- The `ze-plugin-callback` YANG module in `internal/core/ipc/yang` (`rpc complete-command`).
- `pkg/plugin/rpc` (`MethodCompleteCommand`, `MuxConn.SendCompleteCommand`, `DirectBridge` complete-command slot).
- `internal/component/plugin/ipc` (`PluginConn.SendCompleteCommand`).
- `pkg/plugin/sdk` (`OnCompleteCommand` and its callback dispatch).
- `internal/component/plugin/server` (`dispatchCommandPeerResponse` and its callers, `commandRows`, `handleArgComplete`).

### Changed-Wire Census

**Search evidence:** Searched `internal/component/plugin/`, `pkg/plugin/`, `internal/core/ipc/`, and `internal/component/cli/` (excluding `*_test.go`) for `handleArgComplete|SendExecuteCommand|MethodExecuteCommand|execute-command|commandRows|wireDaemonArgCompletion|decodeCommandList|system command list`. Positive controls re-confirmed at HEAD on 2026-12-07: `internal/component/plugin/server/system.go` `handleArgComplete` calling `conn.SendExecuteCommand` (L808), `internal/component/plugin/ipc/rpc.go` `methodExecuteCommand` (L404) and `PluginConn.SendExecuteCommand`, `pkg/plugin/rpc/bridge.go` `SetExecuteCommand` (L670) and `DirectBridge.ExecuteCommand` (L680, now also carrying the declared pipe list), `pkg/plugin/sdk/sdk_dispatch.go` `callbackExecuteCommand` and `answerExecuteCommand`, `internal/core/ipc/yang/ze-plugin-callback.yang` `rpc execute-command` (L1126), `internal/component/plugin/server/system.go` `commandRows` (L457), and `internal/component/cli/client/inject.go` `decodeCommandList` (L53) and `wireDaemonArgCompletion` (L90).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `ze-plugin-callback:complete-command` | writer | `internal/component/plugin/server` `handleArgComplete`; `internal/component/plugin/ipc` `PluginConn.SendCompleteCommand`; `pkg/plugin/rpc` `DirectBridge` complete-command slot | `handleArgComplete` currently overloads `conn.SendExecuteCommand` (`methodExecuteCommand` in `ipc/rpc.go`, `DirectBridge.ExecuteCommand` in `bridge.go`) | Change: switch `handleArgComplete` to `SendCompleteCommand` sending `rpc.CompleteCommandInput` (`serial`, `command`, `args`, `partial`) over socket RPC and `DirectBridge` with zero fallback onto `execute-command` |
| `ze-plugin-callback:complete-command` | reader | `pkg/plugin/sdk` `OnCompleteCommand` and its callback dispatcher; the `ze-plugin-callback` module in `internal/core/ipc/yang`, `rpc complete-command` | `sdk_dispatch.go` and `ze-plugin-callback.yang` currently declare only `execute-command` for plugin command callbacks | Change: add `rpc complete-command` in YANG (regenerated via `./le yang glue update`) and dispatch to `sdk.OnCompleteCommand`, returning `rpc.CompleteCommandOutput` (`completions` list of `{value, short-help}`) |
| `ze-plugin-callback:complete-command` | reader | External third-party plugins (outside repository) speaking the process protocol over TLS RPC | `ai/doors/system.md` and `ai/doors/plugin-infra.md` list external plugins speaking `ze-plugin-callback.yang` RPCs | Change (pre-release contract update): document `ze-plugin-callback:complete-command` and `OnCompleteCommand` in `docs/architecture/api/process-protocol.md` and `docs/plugin-development/handlers.md` in the same change |
| `ze-plugin-engine:system-command-list` | writer | `internal/component/plugin/server` `commandRows` | `commandRows` emits builtin and plugin registry rows for `system command list`; the plugin rows omit `Completable` | Change: populate the existing `completable` boolean field on plugin registry rows from `cmd.Completable` |
| `ze-plugin-engine:system-command-list` | reader | `internal/component/cli/client/main.go` + `internal/component/cli/client/inject.go` `decodeCommandList`, `wireDaemonArgCompletion` | `main.go` queries `system command list`, `decodeCommandList` decodes `completable`, and `wireDaemonArgCompletion` wires hints | Preserve: reader already decodes `completable` and hangs live daemon argument hints on every command marked `completable: true` |

### Architectural Verification
- [ ] `ze-plugin-callback:complete-command` works identically over TLS socket (`MuxConn`) and in-process (`DirectBridge`)
- [ ] Tab on a plugin `Completable` command never invokes `OnExecuteCommand`
- [ ] `./le plugin boundary check`, `./le plugin declarations check`, and `./le doc yang-contract command-contract` pass

## Risks & Assumptions

### Assumptions
- Ze is pre-release (`ai/META-DECISIONS.md`), so adding `ze-plugin-callback:complete-command` directly without an `ExecuteCommand` fallback is the required pattern.
- `ze-plugin-callback.yang` regeneration runs via `./le yang glue update` (never hand-edited).

### Risks
- Changing `dispatchCommandPeerResponse` to return `(resp, dispatchErr)` requires auditing every caller (`dispatchCommandResponse` at its three call sites, the peer and destination dispatch callers) so none treats `resp != nil && err != nil` as a nil-deref or double-send.

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Plugin command handler returning both records and error | → | `(*Server).dispatchCommandPeerResponse` | `TestDispatchCommandResponsePreservesDataOnError` (`internal/component/plugin/server/dispatch_test.go`) + `test/plugin/dispatch-error-preserves-records.ci` |
| Tab completion via SSH and `ze cli` on a plugin `Completable` command | → | `commandRows` + `handleArgComplete` -> `SendCompleteCommand` -> `OnCompleteCommand` | `TestPluginCompletableUsesCompleteCommandRPC` (`internal/component/plugin/server/arg_completion_test.go`) proving `OnExecuteCommand` call count is 0 |
| Empty expected token in `internal/component/plugin/ipc` | → | `AuthenticateWithLookup` (after deleting `Authenticate`/`authenticateWithName`) | `internal/component/plugin/ipc/tls_test.go` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A dispatched plugin command returns both a non-nil `*plugin.Response` (holding records, status, error text, or warnings) and a non-nil `dispatchErr` (`error-path-discards-data-already-received`, 2026-09-08) | `dispatchCommandPeerResponse` returns `(resp, dispatchErr)` and its callers deliver the response's records, status, error sentence, and warnings to the operator, verified by `TestDispatchCommandResponsePreservesDataOnError` and `test/plugin/dispatch-error-preserves-records.ci` | `ErrSilent` continues answering `&plugin.Response{Status: plugin.StatusDone}, nil`, and a nil `*plugin.Response` with a non-nil `dispatchErr` continues returning `(nil, dispatchErr)` |
| AC-3 | Daemon builds `system command list` rows (`commandRows`) and serves Tab completion over SSH and `ze cli` for a plugin command declaring `Completable: true` (`unwired-feature`, 2026-11-11) | `commandRows` sets `Completable: cmd.Completable` on plugin registry rows, and both SSH (`WireArgCompletion`) and `ze cli` (`wireDaemonArgCompletion`) present Tab argument hints returned by the plugin | Builtin commands (`RPCRegistration.Complete`) continue winning name collisions over plugin commands and unauthorized callers remain filtered by `isAuthorizedCommandArgs` |
| AC-4 | Operator presses Tab on a plugin `Completable` command over SSH or `ze cli` on either socket RPC or `DirectBridge` (`field-carries-two-meanings`, 2026-11-15) | `handleArgComplete` dispatches `ze-plugin-callback:complete-command` (`SendCompleteCommand` / `DirectBridge` slot) to `sdk.OnCompleteCommand`, returning `[]Completion` while keeping `OnExecuteCommand` call count at 0 | None; Ze is pre-release so completion never falls back onto `ze-plugin-callback:execute-command` |
| AC-5 | Auditing the `internal/component/plugin/ipc` package and running its TLS auth tests (`tls_test.go`) with valid, invalid, and empty expected tokens (`production-function-only-tests-call`, 2026-11-11) | `AuthenticateWithLookup` is the package's sole IPC authenticator, accepts valid constant-time SHA-256 tokens, rejects empty expected tokens with an auth error, and passes all migrated tests in `tls_test.go` after deleting `ipc.Authenticate` and `authenticateWithName` | None; neither `ipc.Authenticate` nor `authenticateWithName` has production callers, so zero legacy auth entry points remain |

AC-2 (SDK recovery for plugin goroutines that panic) moved on 2026-12-07 to `plan/post-release/features/spec-fault-investigation-0-umbrella.md` (its AC-24, child 4). The other ids are kept so their citations stay stable.

## 🧪 TDD Test Plan

### Unit Tests

| Test | File | AC |
|------|------|----|
| `TestDispatchCommandResponsePreservesDataOnError` | `internal/component/plugin/server/dispatch_test.go` | AC-1 |
| `TestCommandRowsMarksPluginCompletable` | `internal/component/plugin/server/system_test.go` | AC-3 |
| `TestPluginCompletableUsesCompleteCommandRPC` | `internal/component/plugin/server/arg_completion_test.go` | AC-3, AC-4 |
| `TestCompleteCommandDirectBridgeAndSocket` | `pkg/plugin/sdk/sdk_complete_test.go` | AC-4 |
| Updated auth tests on `AuthenticateWithLookup` | `internal/component/plugin/ipc/tls_test.go` | AC-5 |

### Functional Tests

| Test | AC |
|------|----|
| `test/plugin/dispatch-error-preserves-records.ci` asserting a plugin command returning both records and an error delivers both to the CLI | AC-1 |
| `test/plugin/forked-completable-uses-complete-command.ci` verifying Tab completion on a forked `Completable` plugin calls `complete-command` without executing the command | AC-3, AC-4 |

## Subsystems changed

- `internal/component/plugin/server` - `dispatchCommandPeerResponse` returns a non-nil response beside its error and every caller forwards it (AC-1); `commandRows` marks plugin rows `Completable` (AC-3); `handleArgComplete` sends `complete-command` instead of `execute-command` (AC-4).
- `internal/component/plugin/ipc` - `PluginConn.SendCompleteCommand` for the socket transport (AC-4); `Authenticate` and `authenticateWithName` deleted, the package's auth tests moved onto `AuthenticateWithLookup` (AC-5).
- `internal/core/ipc/yang` - `rpc complete-command` in the `ze-plugin-callback` module, and the glue `./le yang glue update` regenerates from it (AC-4).
- `pkg/plugin/rpc` - `MethodCompleteCommand`, `CompleteCommandInput`, `CompleteCommandOutput`, `MuxConn.SendCompleteCommand` and the `DirectBridge` complete-command slot (AC-4).
- `pkg/plugin/sdk` - `(*Plugin).OnCompleteCommand` and its callback dispatch, on both transports (AC-4).

The planned tests are named in the TDD plan; `test/plugin` holds only the two new `.ci` tests and needs no row.

### Integration Checklist
- [ ] Error-path preservation verified through `dispatchCommandPeerResponse` -> every caller -> CLI
- [ ] `ze-plugin-callback:complete-command` verified on both socket RPC and `DirectBridge`
- [ ] YANG glue regenerated via `./le yang glue update`

### Documentation Update Checklist (BLOCKING)
- [ ] `docs/architecture/api/process-protocol.md` - document `ze-plugin-callback:complete-command`
- [ ] `docs/architecture/cli/command-completion.md` - document plugin `Completable` path on SSH and `ze cli`
- [ ] `docs/plugin-development/handlers.md` - document `OnCompleteCommand`

## Design presentation

### What changes
- `dispatchCommandPeerResponse` preserves non-nil `*plugin.Response` beside `dispatchErr` so callers retain records, status, error text, and warnings.
- `commandRows` populates `Completable: cmd.Completable` on registry rows, and `handleArgComplete` moves from overloaded `ExecuteCommand` to a dedicated `ze-plugin-callback:complete-command` RPC on both socket and `DirectBridge`.
- Test-only `ipc.Authenticate` and `authenticateWithName` are deleted and `tls_test.go` moves to `AuthenticateWithLookup`.

### Before and after
- **Before:** A handler returning both records and a Go error lost its entire response in `dispatchCommandPeerResponse`; `ze cli` skipped plugin `Completable` commands; Tab on a plugin command sent `ExecuteCommand`; `ipc.Authenticate` and `authenticateWithName` lingered with empty-token bypasses.
- **After:** Records and errors both reach the operator; SSH and `ze cli` both Tab-complete plugin `Completable` commands through a dedicated `complete-command` RPC that never executes the command; `AuthenticateWithLookup` is the single IPC authenticator.

### Alternatives set aside
- **Adding a `complete: true` boolean flag to `ExecuteCommandInput`:** Rejected because `field-carries-two-meanings` explicitly warns against overloading execution with completion; a dedicated `complete-command` RPC keeps execution and completion separate in YANG, `rpc`, and `sdk`.
- **Keeping `ipc.Authenticate` with an added empty-token check:** Rejected because it has zero production callers; deleting dead production helpers eliminates the maintenance surface entirely.

### Documents departed from
None.

### Choices for Thomas
none

## Implementation Steps
1. Write red unit tests for AC-1, AC-3, AC-4 and AC-5 and confirm each fails at HEAD.
2. Fix `dispatchCommandPeerResponse` and audit every caller to preserve non-nil `*plugin.Response` beside `dispatchErr`.
3. Add `rpc complete-command` to the `ze-plugin-callback` YANG module, run `./le yang glue update`, wire `pkg/plugin/rpc` + `DirectBridge` + the `internal/component/plugin/ipc` socket sender + `pkg/plugin/sdk` `OnCompleteCommand`, set `Completable: cmd.Completable` in `commandRows`, and switch `handleArgComplete` to `SendCompleteCommand`.
4. Delete `ipc.Authenticate` and `authenticateWithName` and migrate the package's auth tests to `AuthenticateWithLookup`.
5. Update docs, verify scoped tests and plugin/YANG gates, and mark the four owned journal rows `fixed:` in `plan/journal/`.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `error-path-discards-data-already-received` | 2026-09-08 | `(*Server).dispatchCommandResponse` |
| `unwired-feature` | 2026-11-11 | plugin `Completable` commands get no Tab completion: `WireArgCompletion` and `commandRows` cover builtins only |
| `field-carries-two-meanings` | 2026-11-15 | plugin `Completable` completion request is an `ExecuteCommand`, indistinguishable from running the command |
| `production-function-only-tests-call` | 2026-11-11 | `ipc.Authenticate`, `authenticateWithName` test-only, still accept an empty expected token |

## Work Not Done

| Item | Why it is not done here | Destination |
|------|-------------------------|-------------|
| Item 2 and its former AC-2: SDK recovery for goroutines a plugin starts itself (a recovered starter on `pkg/plugin/sdk`, the panic logged and reported to the daemon, the raw plugin workers guarded), its test `TestPluginGoRecoversPanicAndRaisesIssue`, and the journal row `unguarded-goroutine-kills-the-process` (2026-09-02) | `ai/META-DECISIONS.md` ("Goal and scope"): how ze behaves when a plugin fails, recovery included, is post-release work, and in the first release a plugin that fails may stop ze with no recovery. Moved 2026-12-07 | `plan/post-release/features/spec-fault-investigation-0-umbrella.md`, AC-24, owned by its child 4 (recovered panic) |
| Sibling runtime defects routed from `plan/release/fixes/spec-daemon-runtime-one-off-defects.md` | Owned by the other children of that umbrella | Children 1, 2, and 4 through 6 of `plan/release/fixes/spec-daemon-runtime-one-off-defects.md` |

## Review Gate

- [ ] Code review clean (`/ze-review`)
- [ ] Spec compliance verified (`/ze-review-spec`)
- [ ] All four owned journal rows marked `fixed:` in `plan/journal/`

## Checklist

### TDD
- [ ] Tests written
- [ ] Tests FAIL (red recorded per AC)
- [ ] Tests PASS
- [ ] Scoped runs: `./le job run label plugin-infra-fixes command go test -race ./internal/component/plugin/... ./pkg/plugin/...`, `./le plugin boundary check`, `./le plugin declarations check`, `./le yang glue check`, `./le test functional plugin`

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | `ab1b1789a4` |
| Verdict | CURRENT |
| Evidence | `internal/component/plugin/server/dispatch.go` `dispatchCommandPeerResponse` still returns `nil, dispatchErr` (L1053) |
| Evidence | `pkg/plugin/sdk` has no `(*Plugin).Go` or `GoRecovered`; the raw workers the former item 2 named are still present (item 2 moved post-release the same day, `## Work Not Done`) |
| Evidence | `internal/component/plugin/server/system.go` `commandRows` still omits `Completable` on plugin rows (L478); `handleArgComplete` still calls `conn.SendExecuteCommand` (L808); no `complete-command` exists in `ze-plugin-callback.yang` or `pkg/plugin/rpc` |
| Evidence | `internal/component/plugin/ipc/tls.go` still defines `Authenticate` (L86) and `authenticateWithName` (L290) |
| Evidence | The only commit since the baseline in these files (`bb18cacad0`, pipe `limit` conversions) fixes none of the five |

All five defects are still present at their producers. The line numbers, the caller list of `dispatchCommandPeerResponse` and the census controls are updated to HEAD; `DirectBridge.ExecuteCommand` now also carries the declared pipe list, which the new completion slot does not need. The design documents table was rebuilt against the current decision rows of each derived page, replacing rows that quoted superseded wording (the 2026-11-20 and 2026-11-23 pipe rows of `commands.md`, the `policy { modify }` next-hop rows of `core-design.md`) and dropping the `silent` rows of pages that hold no decision. The second functional test, which the plan described without a name, is now named.
