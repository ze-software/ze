# Spec: Daemon runtime one-off defects (4) - Hub MCP dormant settings, managed auth CR framing, SIGHUP queueing, ServesClient readiness, and the CLI idle-close message

| Field | Value |
|-------|-------|
| Status | design |
| Scope | hub |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Fixes seven open hub, managed-client and CLI runtime defects: `ze.mcp.enabled` overwriting a dormant `mcp` block's listener, `managed` `readLine` stripping CR off the auth wire, SIGHUP dropping behind staged SSH/web candidates and racing on transaction completion, hub start publishing the data RPC target before `ServesClient` is bound, the CLI answering the SSH idle close with a library error that names no cause and no reconnect command, and the revert of a confirmed commit being refused by the strict reload, which leaves the unaccepted config in force |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-18 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent umbrella: `plan/release/fixes/spec-daemon-runtime-one-off-defects.md`. This child owns the five open `cmd/ze/hub/` and `internal/component/managed/` journal rows routed from the umbrella, and the SSH idle-close row of 2026-12-16 (`error-names-no-fix-command`) and the confirmed-commit row of 2026-12-18 (`conflicting-feature-contracts`) added to it directly.

## Task

Fix seven hub-engine, fleet-client and CLI runtime defects. Items 1 to 5 were verified open at HEAD on 2026-11-26, on 2026-12-07 and again at `08e7a1c0ac` on 2026-12-17; item 6 was verified open at `08e7a1c0ac` on 2026-12-17; item 7 was read in the code on 2026-12-18 and has not been reproduced:

1. **Honor dormant `mcp` block listener under `ze.mcp.enabled` without violating the exposure guard or "Ze always starts" (`enabled-gate-discards-settings`, 2026-08-10).** In `cmd/ze/hub/main.go`, `env.IsEnabled("ze.mcp.enabled")` eagerly synthesizes `mcpAddrs = []string{"127.0.0.1:8080"}` before reading the config tree, so a dormant `mcp { enabled false; server ... }` block's configured address/port is silently replaced with `127.0.0.1:8080`. Track `mcpEnabledByEnv := env.IsEnabled("ze.mcp.enabled")` separately (mirroring the web listener's enabled split), read the block's servers from `ExtractMCPSettings(loadResult.Tree)` (`internal/component/config/loader_extract.go`) when `mcpEnabledByEnv && len(mcpAddrs) == 0`, fall back to `127.0.0.1:8080` only when neither CLI/env nor the config block named a server, and pass every resulting MCP endpoint through the existing per-listener boot exposure guard (`RegisterServiceBlock` / per-endpoint exclusion with its `ze doctor` code, never exiting `ze start`, honoring the 2026-11-26 "Ze always starts" ruling in `docs/architecture/core-design.md`). Because `ExtractMCPSettings` already folds the block's `auth-mode`, `secret`, identities, OAuth and TLS settings, an unauthenticated non-loopback endpoint from a dormant block is excluded and reported while loopback or authenticated endpoints serve normally.
2. **Stop stripping trailing `\r` in fleet hub auth line reader (`guard-added-to-one-half-of-a-pair`, 2026-08-22).** `readLine` (`internal/component/managed/client.go`) still strips a trailing `\r` before `\n`, contradicting the 2026-08-22 owner wire ruling enforced across `rpc.FrameReader`, `ipc.ReadLineRaw`, SSH stream readers, and the ExaBGP bridge: every wire line ends with `\n` alone and no reader strips `\r`. Remove the `\r` strip in `readLine` (or reuse `ipc.ReadLineRaw` semantics) so a `\r\n` auth response is left intact and rejected as malformed framing, and update `TestReadLine` in `internal/component/managed/client_test.go` (recording an independent `ze-test-judge` approval because an existing test case named `CRLF stripped` is replaced).
3. **Queue SIGHUP behind staged SSH/web commit candidates (`silent-fall-through`, 2026-10-19).** In `cmd/ze/hub/main_reload.go` (`handleSIGHUPReload`), the retry loop queues only when `errors.Is(err, pluginserver.ErrReloadInProgress)`. When an SSH or web commit has staged a candidate, `stageSIGHUPCandidate` (through `signalReload`) fails with `storage.ErrCandidateExists` ("candidate config already staged"), which breaks out of the loop and drops the SIGHUP, contradicting `docs/architecture/config/transaction-protocol.md`. Queue on `errors.Is(err, storage.ErrCandidateExists)` as well as `pluginserver.ErrReloadInProgress`, waiting for the active commit/candidate slot to clear before replaying the queued SIGHUP once.
4. **Fix `-race` wakeup latency/miss in `TestSIGHUPQueuedBehindTransactionRunsWhenItEnds` (`queued-request-waits-for-an-unrelated-trigger`, 2026-09-26).** Audit `handleSIGHUPReload` -> `awaitConfigTransaction` -> `s.ConfigTransactionDone()` (`cmd/ze/hub/main_reload.go`) and `TestSIGHUPQueuedBehindTransactionRunsWhenItEnds` (`cmd/ze/hub/main_reload_test.go`) for the race where `ConfigTransactionDone()` is sampled after a transaction ends or before a second waiter observes the notification, ensuring a queued SIGHUP wakes immediately on transaction completion without waiting for an unrelated trigger or timing out under `-race`.
5. **Gate hub data RPC `ServesClient` until managed server binds (`session-up-before-its-subscriber`, 2026-11-19).** In `cmd/ze/hub/main.go`, `storagecli.InstallDataRPC(dataTarget)` runs with `ServesClient == nil`, while the managed server binds `serving.ServesClient = managedServer.Serves` only later in boot. During that boot window, any config import, restore, or SSH session targeting a declared managed client fails falsely with "this daemon serves no managed client". When the boot config declares managed clients (`len(hubConfig.Clients) > 0`), bind a startup-gated `ServesClient` (or defer client-scoped data RPC target publication / answer a clear "managed server still starting; retry" readiness error until the managed server publishes the live `Serves` function), and clear the gate atomically once `managedServer` is up (or closed on failure).
6. **Tell a CLI user that the router closed an idle SSH session, why, and how to reconnect (`error-names-no-fix-command`, 2026-12-16).** When the daemon's SSH idle timeout (`environment ssh idle-timeout`, 600 s by default) ends an interactive `ze cli` session, the user reads only `error: interactive session: wait: remote command exited without exit status or exit signal`, the text of the SSH library's missing-exit-status error. Seen in the router lab when the CLI sat idle past 600 s. The message a CLI user sees for that close is an operator error (`ai/rules/user-facing-errors.md`) that says the router closed the session, that it did so because the session was idle for longer than the router's idle timeout, and ends with the exact command that reconnects. A session that ends for another reason is never reported as an idle close, so the client learns the cause from the router rather than guessing it from a dropped connection.
7. **Make the revert of a confirmed commit work when the config it restores is one only a start accepts (`conflicting-feature-contracts`, 2026-12-18).** Ze starts on a config whose block validation refuses, and drops or keeps that block. The operator corrects it with `commit confirmed`, then does not accept in time or types `commit abort`. Both end in the revert (`Window.restore`, `internal/component/config/confirm/confirm.go`). `confirmRevert` (`cmd/ze/hub/confirm_window.go`) is `confirm.StagedReloadRevert` (`internal/component/config/confirm/store.go`): it stages the earlier config as a candidate and calls the reload a commit uses. That reload refuses what the start let pass, so the candidate is cleared and the correction nobody accepted stays in force. After a missed deadline the window retries the same revert a set number of times, and each try meets the same refusal. The boot revert (`restoreConfirmOnStart`) publishes the earlier config without a reload and does not have the defect. How the running daemon's revert passes the reload is to be designed, and the open point under "Choices for Thomas" says what stands in the way. It must not let an ordinary commit of a refused config through.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, startup boundaries
  → Constraint: a config change is one transaction; a SIGHUP waits on that lifecycle rather than racing it.
- [ ] `ai/doors/hub-engine.md` - boot sequence, one reload path, managed client and server
  → Constraint: SIGHUP and a managed push both reach `doReload`; the queueing stays inside `handleSIGHUPReload` with no second reload path.
- [ ] `docs/architecture/core-design.md` - Section 18 and `## Design decisions` (2026-11-26 "Ze always starts")
  → Decision: a service endpoint that cannot be served stays down with its doctor code while ze starts; the MCP endpoint from a dormant block follows that rule.
- [ ] `docs/architecture/hub-architecture.md` - daemon startup and reload flow
  → Constraint: the data RPC target and the managed server are published at different boot steps; readiness must cover the gap.
- [ ] `docs/architecture/fleet-config.md` - managed client/hub auth wire and `## Design decisions`
  → Constraint: the auth line is LF-framed on the writer side (`ipc.AuthenticateWithLookup`), so the reader must not accept a CR the writer never sends.
- [ ] `docs/architecture/config/transaction-protocol.md` - SIGHUP queueing behind active transactions and commits
  → Decision: a SIGHUP during a transaction or a staged commit queues and runs once; it is never dropped.

## Current Behavior (MANDATORY)

Re-verified at HEAD `ab1b1789a4` on 2026-12-07 (all five defects still present; line numbers updated):

- [ ] `cmd/ze/hub/main.go` - L927-928 sets `mcpAddrs = []string{"127.0.0.1:8080"}` on `ze.mcp.enabled` when no CLI flag or `ze.mcp.listen` named an address, before the config tree's MCP servers are read; L1443-1450 builds `dataTarget` without `ServesClient` and calls `storagecli.InstallDataRPC(dataTarget)`; only after the managed server starts does L2022-2025 copy the target, set `serving.ServesClient = managedServer.Serves` and install it again.
- [ ] `internal/component/managed/client.go` - `readLine` (L1566-1590) strips a trailing `\r` before `\n` (L1580-1583); `internal/component/managed/client_test.go` `TestReadLine` (L357) asserts the case `CRLF stripped` (L368).
- [ ] `cmd/ze/hub/main_reload.go` - `handleSIGHUPReload` (L158-190) re-tries only while `errors.Is(err, pluginserver.ErrReloadInProgress)` (L179) and otherwise breaks, so `storage.ErrCandidateExists` from `signalReload` -> `stageSIGHUPCandidate` (L272-277) drops the SIGHUP; `awaitConfigTransaction` (L284-308) samples `s.ConfigTransactionDone()` once and waits on it, the reload channel and the context.
- [ ] Line numbers at `08e7a1c0ac` (2026-12-17), behaviour unchanged: the `ze.mcp.enabled` default moved to `cmd/ze/hub/source_access.go` `planMCPStartup` (L500-502, still before the config tree's MCP servers are read at L508-511); `cmd/ze/hub/main.go` installs `dataTarget` without `ServesClient` at L1350-1357 and the copy with `managedServer.Serves` at L1875-1878; `readLine` is L1573-1596 with the strip at L1585-1588; `handleSIGHUPReload` is L160-192 with the `ErrReloadInProgress` test at L181, `signalReload` L274-279, `awaitConfigTransaction` L286-310.
- [ ] `internal/component/cli/client/main.go` - `runInteractiveSession` (L296-306) prints `error: interactive session: %v` for every error `sshclient.RunInteractive` returns, except a dial error that `endFailedAsk` ends for a `--remote` session. `internal/component/cli/sshclient/terminal.go` `RunInteractive` (L88-173) returns the error of `session.Wait()` (L169) unchanged; when the connection ends with no exit status, `golang.org/x/crypto/ssh` answers `*ssh.ExitMissingError`, whose text is `wait: remote command exited without exit status or exit signal`. `internal/component/ssh/ssh.go` passes `wish.WithIdleTimeout` (L559) the configured `IdleTimeout` (default `defaultIdleTimeout` = 600 s, L88 and L299-300; the YANG leaf `environment ssh idle-timeout`, `internal/component/ssh/yang/ze-ssh-conf.yang` L126-133). The `charmbracelet/ssh` server enforces it as a deadline on the connection (`conn.go`), so an idle session ends by a dropped connection: the server sends no exit status and no message, and the client cannot tell an idle close from any other dropped connection.

**Behavior to preserve:**
- "Ze always starts" (`docs/architecture/core-design.md` 2026-11-26): an unauthenticated non-loopback MCP endpoint never exits `ze start`; only the blocked endpoint stays down under `RegisterServiceBlock` and its `ze doctor` code, while valid endpoints and the rest of Ze start normally.
- `ze.mcp.listen` and `--mcp` continue to outrank both `ze.mcp.enabled` and the config block's `server` list.
- SIGHUP still runs through the one reload path (`signalReload` -> `doReloadContext`) and never loops forever on shutdown (`ctx.Done()` / closed `reloadCh`).
- A hub with NO declared managed clients continues to answer "this daemon serves no managed client" immediately.
- The SSH idle timeout keeps its meaning: traffic in either direction restarts the idle period, an active session stays connected (`TestSSHIdleTimeoutKeepsAnActiveSession`), and an idle one is closed after `environment ssh idle-timeout` seconds.

**Behavior to change:**
- `ze.mcp.enabled` reads a dormant `mcp` block's servers before falling back to `127.0.0.1:8080`, subject to the existing per-listener exposure guard.
- `managed` `readLine` preserves `\r` bytes instead of stripping them, matching `ipc.ReadLineRaw`.
- `handleSIGHUPReload` queues on `storage.ErrCandidateExists` as well as `ErrReloadInProgress` and wakes reliably when the holding transaction or candidate commit finishes.
- A hub configured with managed clients never answers "this daemon serves no managed client" during startup before the managed server binds `ServesClient`.
- A CLI user whose interactive session the router closes for idleness reads what happened, why and the reconnect command, instead of the SSH library's missing-exit-status text.

## Existing Mechanisms (MANDATORY)

Verified at HEAD on 2026-12-07.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Web dormant-settings split and per-listener exposure guard | `cmd/ze/hub/main.go` web listener resolution, `ExtractWebSettings`, `RegisterServiceBlock`; `cmd/ze/hub/mgmt_guard.go` | Keeps the web enabled flag separate from its addresses, reads dormant block servers only when enabled, and excludes blocked endpoints without exiting `ze start` | Extends: applies the same enabled split to `ze.mcp.enabled` + `ExtractMCPSettings` while gating every endpoint through the existing exposure guard |
| Raw newline-only auth line reader | `internal/component/plugin/ipc/tls.go` `ReadLineRaw`; `internal/component/managed/client.go` `readLine` | `ipc.ReadLineRaw` reads until `\n` without stripping `\r`; `managed` `readLine` still strips `\r` | Replaces: aligns `managed` `readLine` with `ipc.ReadLineRaw` (no `\r` stripping) |
| One SIGHUP reload worker | `cmd/ze/hub/main_reload.go` `handleSIGHUPReload`, `sighupReload`, `signalReload`, `awaitConfigTransaction` | Queues SIGHUP on `ErrReloadInProgress` and waits on `s.ConfigTransactionDone()`, but drops SIGHUP on `storage.ErrCandidateExists` | Extends: queues on `storage.ErrCandidateExists` too and fixes candidate-slot / transaction-done wakeup under `-race` |
| Hub data RPC target publication | `cmd/ze/hub/main.go` `storagecli.InstallDataRPC`, managed server start | Publishes `dataTarget` without `ServesClient`, then installs a copy with `managedServer.Serves` once the managed server is up | Extends: gates `ServesClient` readiness while the managed server is booting when managed clients are declared |
| SSH idle timeout | `internal/component/ssh/ssh.go` `wish.WithIdleTimeout`, `defaultIdleTimeout`; `environment ssh idle-timeout` | Closes a connection that carried no traffic for the configured seconds, as a deadline on the connection, with no exit status and no message to the client | Extends: the idle close stays as it is, and the client learns from the router that the session ended because it was idle, so it can say so |
| Operator error | `internal/core/opererr`; `docs/architecture/cli/error-surface.md`, "The operator error" | Carries the problem, why it matters and the fix command, the fix on the last line, rendered unchanged by the CLI | Extends: the idle-close message the CLI prints is an operator error whose fix is the reconnect command |
| CLI interactive session error path | `internal/component/cli/client/main.go` `runInteractiveSession`; `internal/component/cli/sshclient/terminal.go` `RunInteractive` | Ends a failed `--remote` dial through `endFailedAsk`; prints every other session error as `error: interactive session: <library text>` | Extends: an idle close is answered with the operator error above; every other error keeps today's path |
| Revert of a confirmed commit | `cmd/ze/hub/confirm_window.go` `confirmRevert`, `restoreConfirmOnStart`; `internal/component/config/confirm/store.go` `StagedReloadRevert` | A running daemon stages the earlier config and reloads it as a commit does, and clears the candidate when the reload refuses. A start publishes the earlier config with no reload | Extends: the running daemon's revert restores a config the daemon started on. How is to be designed (item 7) |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "A config change is a transaction of stream events (verify, apply, rollback) that each plugin answers for its own roots" | agrees | SIGHUP queueing behind `storage.ErrCandidateExists` waits on the active commit/transaction lifecycle rather than bypassing or racing it. |
| `docs/architecture/hub-architecture.md` | Vision | `// Design:` page of `cmd/ze/hub/main.go` and `main_reload.go` | "A **plugin-based configuration system** where Ze acts as a central Hub orchestrating separate processes." | agrees | Repairs MCP dormant-block settings, SIGHUP queueing, and `ServesClient` startup ordering within the single hub runtime. |
| `docs/architecture/config/transaction-protocol.md` | 2. Transaction Phases | modified by this spec | "A config transaction has three runtime phases." | agrees | Queues SIGHUP on active `storage.ErrCandidateExists` commits as well as `ErrReloadInProgress` so SIGHUP obeys the documented transaction serialization, and updates this page in the same change. |
| `docs/architecture/fleet-config.md` | Vision | `// Design:` page of `internal/component/managed/client.go`; modified by this spec | "A managed client's config contains everything: BGP sessions, plugin settings, AND the hub connection info." | agrees | Enforces LF-only auth line framing in `managed` `readLine` and gates `ServesClient` data RPC readiness during hub startup, updating this page in the same change. |
| `docs/architecture/api/process-protocol.md` | Overview | anchored to `cmd/ze/hub/main.go` | "Ze plugins communicate with the engine via newline-framed YANG RPCs over a" | agrees | Aligning `managed` `readLine` to strict LF-only framing matches the newline-framed protocol without CR stripping. |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | Live managed certificate reload is untouched; the startup `ServesClient` gate completes before ready publication without altering certificate reload. |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "An authorized operator can commit the first or a later version of a declared device" | agrees | Gating `ServesClient` during hub boot prevents false "serves no managed client" refusals of a declared device's configuration. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane validation changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No mismatch verdict changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall verifier changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No selector changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No next-hop handling changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | No policy authoring form changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain step changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets" | agrees | No chain folding changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No next-hop validation changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No forwarded or originated route handling changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | No implied-filter seam changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | Honoring a dormant `mcp` block's endpoints under `ze.mcp.enabled` gates each endpoint through the per-listener exposure guard (`RegisterServiceBlock` + doctor code), so an unauthenticated non-loopback endpoint stays down while other endpoints and `ze start` still run. This verdict covers AC-1 only. AC-7 is open against the part of the row that keeps a reload refused: see "Choices for Thomas". |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start: ze starts, that feature stays off" | agrees | Start-time mismatch handling is untouched, and reload refusals stay. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The essential services, which are the interfaces, the firewall, the FIB, the RIB" | agrees | MCP is an additional service, so its endpoint exclusion follows the 2026-11-26 rows; no essential service changes how it holds the boot. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | The `mandatory` boot rule is untouched; the `ServesClient` gate only delays an answer during boot. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | No reactor locking changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family" | agrees | No BGP peer reporting changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour" | agrees | A queued SIGHUP still runs the one reload path, so the commit retry behavior is unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | No firewall schema changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | No MPLS or RIB changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "it keeps the line intact and places an inline" | agrees | `\| implied` rendering is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path." | agrees | No participant registration changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list written on a participant replaces the destinations its messages have by registration" | agrees | No send destination changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list limits who may address a participant." | agrees | No receive source changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | No allow-list changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "compile into one filter per participant." | agrees | No filter compilation changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | No arbitration is added. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | No bus display changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | MCP endpoint exposure follows the same loopback rule through the existing guard; no gNMI listener changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No RIB bus setting changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | No command path changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it." | agrees | No pipe behavior changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | No restart marker changes; a restore that waits on the `ServesClient` gate keeps its refusals. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | No rendering changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "no `request interface` command" | agrees | No interface command is added. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | No engine operation changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event delivery changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "a plugin that only an optional dependency edge loads" | agrees | No plugin boot failure changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | No grant changes. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No looking glass listener changes. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | `listenerTLSMaterial` and `managedCertificate` are untouched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting." | agrees | An MCP endpoint whose TLS cannot be served stays down with its doctor code and the others serve, the same per-endpoint rule. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener" | agrees | No RFC 8522 API changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only." | agrees | No printer changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No grouped-list printing changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | No editor view changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list." | agrees | No list key changes. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved filter records in an existing backup." | agrees | A restore that arrives during boot waits on the `ServesClient` gate and then meets the same record checks. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "refuse a managed restore that requires saved filter inputs before staging" | agrees | The gate only replaces a false "serves no managed client" answer; a managed restore that needs saved filter inputs is still refused before staging. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside the database" | agrees | No marker changes; a queued SIGHUP stages its candidate in the same store as before. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No looking glass changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI), plus header auth for scripts/programs." | agrees | No login changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | No API authentication changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile against the underlying show commands" | agrees | No RBAC changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "A browser that presents no credential to the web UI, or to a looking glass in `user` mode, is sent to the login page" | agrees | No redirect changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | The dormant MCP block is read through `ExtractMCPSettings`, which already uses the `secret` naming; no old name is accepted. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | No looking glass TLS rule changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No RFC 8522 API changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "use/store the hash of the yang we pre-compiled" | agrees | No YANG cache or schema change; the MCP settings are read through the existing `ExtractMCPSettings` over the loaded tree. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build." | agrees | No generated YANG file or cache manifest changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor follow shell key conventions" | agrees | No CLI or editor key handling changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "The proposed alarm defaults apply together." | agrees | No alarm default changes; the `ServesClient` gate and the auth line reader do not touch alarm state. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "End the old occurrence. Show a new alarm only if fresh samples qualify." | agrees | No resource alarm handling changes; a client that fails the stricter auth framing reconnects as any failed connection does. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "show its toast to an authorized viewer of the affected device" | agrees | No toast or notification changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Leave unstarted devices on their prior version" | agrees | No rollout changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Add the device Alarms tab" | agrees | No Alarms tab changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-12-07 | "Do not build the fleet interface in ze by default" | agrees | No build tag or fleet UI registration changes; `register_fleet_ui.go` in `cmd/ze/hub` is untouched. |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "After the configured offline grace period from declaration" | agrees | No offline grace timer changes; the managed client's auth line reader decides framing only, not when a device counts as offline. |
| `docs/architecture/cli/error-surface.md` | The operator error | relied on by AC-6 | "A refusal an operator reads is an `opererr.Error`" | agrees | The idle-close message is built once as an operator error, the problem, why and the reconnect command on its last `fix:` line, and the CLI prints that text unchanged. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "then configured SSH independently of BGP" | agrees | SSH start order is untouched: the idle-close message acts only inside a session the SSH server already accepted, and the hub keeps owning SSH. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "ascending order of configured `rib distance`" | agrees | No routing start order changes. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting for VPP firewall programming." | agrees | SSH start and its source access checks are untouched; the idle timeout and the message about it apply to admitted sessions only. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts by one second" | agrees | No routing stagger changes. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "govern configuration apply order on boot, recovery and live commits" | agrees | A queued SIGHUP still runs the one reload path, so its apply order is the order this row sets. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration apply sequence by `rib distance ebgp`" | agrees | No BGP apply order changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "goes to a destination peer on the direct rail" | agrees | No route rail changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is compiled once per input generation" | agrees | No role graph changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "commits its recorded changes (delta against its starting configuration), never its whole candidate snapshot" | agrees | API session commits are untouched; the SIGHUP queue waits behind a staged candidate and stages the operator's file itself once the slot clears. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | No plugin boot policy changes; the 2026-12-14 row keeps existing plugin failure handling. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling." | agrees | No plugin failure handling changes; the `ServesClient` gate delays one answer at boot and declares nothing. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | No authorization profile changes; a reconnect after an idle close authenticates and authorizes as any new session does. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address group" | agrees | No prefix-list changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "and `show bgp family` are retired into `show bgp`" | agrees | No BGP command changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No interface command changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree." | agrees | No operational data tree changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "are standard pipe commands across subjects" | agrees | No pipe command changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "fits the terminal horizontally" | agrees | No rendering changes; the idle-close message is an operator error printed as its text. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | No answer shape changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Carry both fields with distinct meanings on all five commands" | agrees | No peer row field changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Nest `show rib bgp` path attributes under `attributes`" | agrees | No route payload changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "declares one default selector" | agrees | No selector changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "names a view that command registers" | agrees | No view-word changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a command's declared grammar" | agrees | No dispatcher grammar changes; the idle-close message carries a problem, a why and a fix as this row asks of a refusal. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "the type of the key's value, and has its default key" | agrees | No key type changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "the value is a registered BGP address-family name only" | agrees | No family key changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Ze owes no backward compatibility to its own earlier command spellings" | agrees | No command spelling changes; the reconnect fix names the current `ze cli` spelling. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "A command may not register a view" | agrees | No view registration changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "is reached only through the pipe, and Ze warns about it" | agrees | No configured-name warning changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is an IP form and only an IP form" | agrees | No `show rib bgp` selector changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "it narrows the command's own data, in the daemon or the plugin, before the command answers" | agrees | No limit or where changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own subject" | agrees | No BGP peer command changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the peer rows themselves, a list, not the overview record" | agrees | No peer answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No summary changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "gains one count, `routes-received`" | agrees | No peer count changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "names the configured peer in `name`, not `peer`" | agrees | No history row changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X" | agrees | No YANG module changes; `environment ssh idle-timeout` stays the SSH module's own leaf. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No BFD leaf changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Standardize all BFD clients on the BGP form" | agrees | No BFD client grammar changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "offers adoption when it opens" | agrees | An idle-closed session's pending changes stay pending, and the session the reconnect command opens offers them for adoption as any new session does. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is by identity (account and origin)." | agrees | No adoption identity changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Adopting requires the `config set` permission" | agrees | No adoption permission changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | No adoption scope changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session verbs are verb first" | agrees | No session verb changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The allow and deny source lists of a service are checked by the service itself" | agrees | No source list changes; SSH and MCP keep checking their own lists, and a dormant MCP endpoint passes the same exposure guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds" | agrees | No WireGuard changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is Ze's one named list of addresses and prefixes" | agrees | No address group changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | No address group commit checks change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "may stand alone in any address list and means nobody" | agrees | No `none` keyword changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "A deny, drop or reject rule whose own address list is the literal" | agrees | No blocking rule changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is superseded where it refuses a blocking rule naming a group that holds `none`" | agrees | No blocking rule changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a config references by `@name` lives under `policy`" | agrees | No named definition changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names each source of its members by the form of its entries" | agrees | No address group source changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name a defined empty group alongside other members." | agrees | No group reference changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | No group naming changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "is refused even beside usable literals or groups" | agrees | No family check changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | No service admission changes; the MCP exposure guard and SSH admission keep this rule. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both service lists deny access." | agrees | No tie rule changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback." | agrees | Item 7 repairs the automatic rollback this row relies on. No rule about which commits need a confirmed commit changes, and the idle close is not a configuration change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | No startup pruning changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups and XFRM marks" | agrees | No IPsec policy changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group has at most one membership source" | agrees | No membership source changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | No URL source changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | No inversion changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Refuse inversion on an empty placeholder or explicit `none`." | agrees | No inversion changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "is narrowed under the Linux `nf_tables` limit" | agrees | No dynamic group changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "refuses a config name the folder's store holds as a stored config" | agrees | No `ze config edit -f` changes. |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | No resolver changes in the hub; boot keeps preparing the shared resolver as before. |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "completes its value from that declaration" | agrees | No completion changes. |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "Replace `firewall domain-group` with an address group" | agrees | No address group owner changes. |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "Move the bounded change log for sourced address groups" | agrees | No address group history changes. |
| `standards/rfc/short/rfc7950.md` | Compliance Checklist | governing standard of `cmd/ze/hub` (reload and web commit validation tags) | "[RFC7950-9.6-1] [MUST] The enumeration built-in type represents values from a set of assigned names. (§9.6)" | agrees | A queued SIGHUP reload, and a dormant MCP block read through `ExtractMCPSettings`, go through the same YANG validation of the loaded tree as today; no type check changes. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ze start` with `ze.mcp.enabled=1` and a dormant `mcp { enabled false; server ... }` block.
- Managed client TLS connect-back reading the hub's `#0 ok` / `#0 err` auth line.
- `SIGHUP` delivered during an active config transaction or staged SSH/web candidate commit.
- Managed-client config import/restore or SSH session arriving during hub boot before the managed server starts.
- `ze cli` (local, or `--remote <host:port>`) holding an interactive session that stays idle past the router's `environment ssh idle-timeout`.

### Transformation Path
1. `ze.mcp.enabled` sets `mcpEnabledByEnv = true` -> `ExtractMCPSettings` fills `mcpAddrs` from dormant servers when `mcpEnabledByEnv && len(mcpAddrs) == 0` -> defaults to `127.0.0.1:8080` only if still empty -> per-listener exposure guard admits valid endpoints and excludes unauthenticated non-loopback endpoints via `RegisterServiceBlock` without exiting `ze start`.
2. Hub sends `#0 ok\n` -> `managed` `readLine` reads bytes until `\n` without stripping `\r` -> `#0 ok\r\n` reaches `rpc.ParseLine` with `\r` intact and fails framing validation.
3. SIGHUP hits `ErrReloadInProgress` or `storage.ErrCandidateExists` -> `handleSIGHUPReload` logs queueing and awaits transaction / candidate-slot completion (coalescing additional SIGHUPs and honoring `ctx.Done()`) -> replays reload once when the holder finishes.
4. `runYANGConfig` with declared managed clients publishes a readiness-aware `DataRPCTarget` -> requests arriving before the managed server starts wait on or receive an explicit starting/not-ready answer rather than "serves no managed client"; once the managed server starts, `ServesClient` resolves immediately against `managedServer.Serves`.

### Boundaries Crossed
- Hub-to-managed-client auth wire (the `managed` package's `readLine` reading what `ipc.AuthenticateWithLookup` writes).
- Hub startup sequencing between `storagecli.InstallDataRPC` and the managed server start.

### Integration Points
- `cmd/ze/hub`: the MCP listener resolution and the per-listener exposure guard, `handleSIGHUPReload` / `signalReload` / `awaitConfigTransaction`, the data RPC target publication, and `startManagedServer`.
- `internal/component/managed`: `readLine` and its auth caller.
- `storage.ErrCandidateExists`, read by the SIGHUP loop and unchanged.

### Changed-Wire Census

**Search evidence:** Searched `internal/component/managed/`, `internal/component/plugin/ipc/`, `internal/component/plugin/server/managed_serve.go`, and `pkg/plugin/sdk/` (excluding `*_test.go`) for `func readLine|readLine\(|ReadLineRaw|AuthenticateWithLookup|writeErrorRaw`. Positive controls: `internal/component/plugin/ipc/tls.go` `AuthenticateWithLookup` (L160 at HEAD on 2026-12-07), `ReadLineRaw` and `writeErrorRaw`; `internal/component/plugin/server/managed_serve.go` calling `pluginipc.AuthenticateWithLookup`; `internal/component/managed/client.go` `readLine` (L1568 at HEAD on 2026-12-07) and its auth caller; and `pkg/plugin/sdk/sdk.go` calling `ipc.ReadLineRaw`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `fleet-hub-auth-line` | writer | `internal/component/plugin/ipc/tls.go` `AuthenticateWithLookup`, `writeErrorRaw` (called by `internal/component/plugin/server/managed_serve.go`) | `tls.go` terminates every `#0 ok` / `#0 err` auth response frame with a single `\n` (LF only, no CR) | Preserve: writer already emits strict LF-only frames |
| `fleet-hub-auth-line` | reader | `internal/component/managed/client.go` `readLine` | `client.go` reads auth response bytes until `\n` and currently strips a trailing `\r` | Change: stop stripping `\r` in `readLine` (or reuse `ipc.ReadLineRaw` semantics) so `\r\n` frames reach `rpc.ParseLine` intact and fail framing validation |
| `fleet-hub-auth-line` | reader | `pkg/plugin/sdk/sdk.go` via `ipc.ReadLineRaw` | Sibling TLS connect-back auth reader calls `ipc.ReadLineRaw`, which already enforces LF-only framing without stripping `\r` | Preserve: already complies with strict LF-only auth framing |

### Architectural Verification
- [ ] `ze.mcp.enabled=1` with a dormant unauthenticated non-loopback `mcp` block does NOT exit `ze start` (2026-11-26 "Ze always starts"); it excludes the blocked endpoint via `RegisterServiceBlock` and reports under the doctor code
- [ ] `managed` `readLine` rejects or preserves `\r` verbatim with zero CRLF stripping
- [ ] SIGHUP during an SSH/web commit queues and runs once when the commit finishes
- [ ] Hub startup never returns "serves no managed client" for a declared managed client while the managed server is still starting

## Risks & Assumptions

### Assumptions
- Changing `TestReadLine` in `internal/component/managed/client_test.go` modifies an existing test assertion (`CRLF stripped`), so implementation MUST obtain an independent `ze-test-judge` approval before editing `client_test.go`.
- If a staged candidate is left abandoned by a crashed editor rather than an active commit, the SIGHUP wait must be bounded or signaled by candidate-lock / mutation-owner completion so `handleSIGHUPReload` never livelocks; if the candidate remains staged with no active holder, return the `ErrCandidateExists` error clearly.

### Risks
- Waiting on `storage.ErrCandidateExists` without distinguishing an active mutation holder from a stale on-disk candidate could spin or hang `handleSIGHUPReload`. Hook the wait onto the daemon's `configMutationOwner` / candidate completion channel (falling through immediately to log the error when no in-flight commit holds the candidate).
- The `-race` miss of AC-4 was recorded in the journal and not reproduced on 2026-12-07. Early signal: the test stays green at HEAD under `-race -count=10`. Mitigation: the implementer runs it at HEAD first and records the result; a green run moves the work to proving the wakeup by reading `awaitConfigTransaction` and adding the deterministic test of AC-4, never to dropping the AC.

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze.mcp.enabled=1` with dormant `mcp { enabled false; server ... }` block | → | hub MCP address resolution + per-listener exposure guard (`cmd/ze/hub`) | `TestMCPEnabledHonorsDormantBlockUnderExposureGuard` (`cmd/ze/hub/mgmt_guard_test.go`) |
| Managed client auth response containing `\r\n` | → | `managed` `readLine` (`internal/component/managed`) | `TestReadLinePreservesCR` (`internal/component/managed/client_test.go`) |
| SIGHUP during active SSH/web commit staging a candidate | → | `handleSIGHUPReload` (`cmd/ze/hub`) | `TestSIGHUPQueuedBehindStagedCandidateRunsOnce` (`cmd/ze/hub/main_reload_test.go`) + `TestSIGHUPQueuedBehindTransactionRunsWhenItEnds` under `-race -count=10` + `test/reload/sighup-queued-behind-staged-candidate.ci` |
| Data RPC targeting a declared managed client before the managed server binds | → | readiness-gated `DataRPCTarget.ServesClient` published at hub boot (`cmd/ze/hub`) | `TestHubDataRPCDoesNotRefuseDeclaredClientBeforeManagedServerStarts` (`cmd/ze/hub/managed_hub_freeze_test.go`) |
| `ze cli` interactive session left idle past a short `environment ssh idle-timeout` on a real SSH server | → | the router's idle close (`internal/component/ssh`) and the CLI's session error path (`internal/component/cli/client`, `internal/component/cli/sshclient`) | `TestInteractiveSessionIdleCloseSaysWhyAndHowToReconnect` (`internal/component/cli/client`) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Starting `ze start` with `ze.mcp.enabled=1` and a dormant `mcp { enabled false; server ... }` block (`enabled-gate-discards-settings`, 2026-08-10) | Hub reads the dormant block's configured servers and auth/TLS settings, binds loopback or authenticated endpoints on the block's configured addresses (falling back to `127.0.0.1:8080` only when no server is configured), and excludes any unauthenticated non-loopback endpoint via `RegisterServiceBlock` and its doctor code while `ze start` keeps running | Explicit `ze.mcp.listen` and `--mcp` flags continue outranking both `ze.mcp.enabled` and the config block's `server` list |
| AC-2 | Managed client receives an auth response frame containing `\r\n` vs `\n` (`guard-added-to-one-half-of-a-pair`, 2026-08-22) | `managed` `readLine` returns the raw bytes up to `\n` with any `\r` byte preserved verbatim so `#0 ok\n` succeeds and `#0 ok\r\n` fails framing validation in `rpc.ParseLine`, matching `ipc.ReadLineRaw` and `rpc.FrameReader` (`ze-test-judge` approval recorded for updating `TestReadLine`) | None; strict LF-only wire framing applies to every auth line from the hub |
| AC-3 | `SIGHUP` arrives while an active SSH or web commit holds a staged candidate (`storage.ErrCandidateExists`) vs when an abandoned stale candidate exists (`silent-fall-through`, 2026-10-19) | `handleSIGHUPReload` queues the SIGHUP behind an active commit holder and executes the reload once when that commit completes, and logs the `storage.ErrCandidateExists` error immediately when no active mutation holder owns the candidate | Multiple SIGHUPs arriving while one commit is in progress coalesce into a single queued reload, and daemon shutdown (`ctx.Done()`) cancels waiting reloads cleanly |
| AC-4 | Running `TestSIGHUPQueuedBehindTransactionRunsWhenItEnds` under `go test -race -count=10 ./cmd/ze/hub/...` (`queued-request-waits-for-an-unrelated-trigger`, 2026-09-26) | Every iteration wakes promptly when the holding transaction completes and applies the queued reload cleanly with zero race warnings or timeouts | None; every queued SIGHUP must wake directly from transaction or candidate completion rather than an unrelated trigger |
| AC-5 | A data RPC (`import`, `restore`, or SSH session) targets a declared managed client during `ze start` before the managed server finishes binding `ServesClient` (`session-up-before-its-subscriber`, 2026-11-19) | Hub answers with readiness-gated handling (waiting for startup completion or returning an explicit retryable starting error) during the boot window and resolves `managedServer.Serves` immediately once the managed server binds | Hubs with zero declared managed clients (`len(hubConfig.Clients) == 0`) continue answering "this daemon serves no managed client" immediately |
| AC-6 | A `ze cli` interactive session stays idle until the router's SSH idle timeout (`environment ssh idle-timeout`, 600 s by default) closes it (`error-names-no-fix-command`, 2026-12-16) vs a session that ends for another reason | The message the CLI user sees is an operator error: its problem line says the router closed the CLI session, its why says the session was idle for longer than the router's idle timeout of N seconds (`environment ssh idle-timeout`), and its last line is `fix: ` and the exact command that reconnects (the `ze cli` line the user ran, `--remote` included). The text `wait: remote command exited without exit status or exit signal` is not the message. A session that ends for any other reason is not reported as an idle close | None; the idle timeout itself and an active session's survival past it are unchanged |
| AC-7 | The daemon started on a config whose block validation refuses, a `commit confirmed` corrected that block, and the window ends without an accept, at its deadline or by `commit abort` (`conflicting-feature-contracts`, 2026-12-18) | The daemon runs the config it started on again, with that block treated as it was at the start, and the log and `ze doctor` name the block and its fix. Open: see "Choices for Thomas" | An ordinary commit or SIGHUP of a refused config, which the reload still refuses, because only the revert restores a config the daemon already ran |

## 🧪 TDD Test Plan

### Unit Tests

| Test | File | AC |
|------|------|----|
| `TestMCPEnabledHonorsDormantBlockUnderExposureGuard` | `cmd/ze/hub/mgmt_guard_test.go` | AC-1 |
| `TestReadLine` (updated with `ze-test-judge` approval) | `internal/component/managed/client_test.go` | AC-2 |
| `TestSIGHUPQueuedBehindStagedCandidateRunsOnce` | `cmd/ze/hub/main_reload_test.go` | AC-3 |
| `TestSIGHUPQueuedBehindTransactionRunsWhenItEnds` | `cmd/ze/hub/main_reload_test.go` | AC-4 |
| `TestHubDataRPCDoesNotRefuseDeclaredClientBeforeManagedServerStarts` | `cmd/ze/hub/managed_hub_freeze_test.go` | AC-5 |
| `TestInteractiveSessionIdleCloseSaysWhyAndHowToReconnect` (a real SSH server with a short idle timeout; red at HEAD on the library text) | `internal/component/cli/client` | AC-6 |
| `TestInteractiveSessionOtherCloseIsNotAnIdleClose` (the server ends the session for another reason) | `internal/component/cli/client` | AC-6 |
| `TestSSHIdleTimeoutKeepsAnActiveSession` (existing, unchanged) | `internal/component/ssh/idle_timeout_test.go` | AC-6 |

### Functional Tests

| Test | AC |
|------|----|
| `test/reload/sighup-queued-behind-staged-candidate.ci` sending SIGHUP during an active commit and verifying the queued reload applies once | AC-3, AC-4 |

## Subsystems changed

- `cmd/ze/hub` - the hub's MCP listener resolution keeps the `ze.mcp.enabled` flag apart from the address list, reads a dormant `mcp` block's servers through `ExtractMCPSettings` and passes each endpoint through the existing per-listener exposure guard; `handleSIGHUPReload` and `awaitConfigTransaction` queue a SIGHUP behind a staged candidate as well as behind a reload in progress, and wake on the holder's completion; boot publishes the data RPC target with a startup-gated `ServesClient` when managed clients are declared, and releases the gate once the managed server binds or fails.
- `internal/component/managed` - `readLine` stops stripping a trailing `\r`, so the auth line keeps the bytes the hub sent.
- `internal/component/ssh` - an interactive session the idle timeout ends lets the client know that the router closed it for idleness, so the client never has to guess the cause from a dropped connection.
- `internal/component/cli/sshclient` - `RunInteractive` reports an idle close as such to its caller, apart from every other end of the session.
- `internal/component/cli/client` - `runInteractiveSession` answers an idle close with an operator error that says what happened, why (`environment ssh idle-timeout`) and the reconnect command.

The planned tests are named in the TDD Test Plan.

### Integration Checklist
- [ ] `ze.mcp.enabled=1` with dormant `mcp` block tested against both loopback and unauthenticated non-loopback addresses (daemon stays up)
- [ ] SIGHUP queueing tested behind both `ErrReloadInProgress` and `storage.ErrCandidateExists`
- [ ] `ServesClient` readiness verified before and after the managed server starts
- [ ] The idle-close message checked over a real SSH session, and a session ended another way checked not to read as an idle close

### Documentation Update Checklist (BLOCKING)
- [ ] `docs/architecture/config/transaction-protocol.md` - confirm SIGHUP queueing covers both active transactions and staged SSH/web commits
- [ ] `docs/architecture/fleet-config.md` - document LF-only auth line framing and hub `ServesClient` startup readiness

## Design presentation

### What changes
- Separates `mcpEnabledByEnv` from `mcpAddrs` in the hub's MCP listener resolution so `ze.mcp.enabled` reads a dormant `mcp` block's servers before falling back to `127.0.0.1:8080`, gated per-listener by the boot exposure guard without exiting `ze start`.
- Removes `\r` stripping from the `managed` package's `readLine`.
- Extends `handleSIGHUPReload` to queue behind active `storage.ErrCandidateExists` commits and fixes the `-race` transaction-end wakeup.
- Gates `DataRPCTarget.ServesClient` readiness during hub boot when managed clients are declared.
- Makes the CLI answer the router's SSH idle close with an operator error naming what happened, why and the reconnect command.

### Before and after
- **Before:** `ze.mcp.enabled=1` silently ignored a dormant `mcp` block's configured port; `managed` `readLine` stripped `\r`; SIGHUP during an SSH/web commit failed with "candidate config already staged" and dropped; `TestSIGHUPQueuedBehindTransactionRunsWhenItEnds` could miss wakeup under `-race`; hub boot briefly refused declared managed clients as "serves no managed client"; an idle CLI session closed by the router printed only `error: interactive session: wait: remote command exited without exit status or exit signal`.
- **After:** Dormant `mcp` block settings are honored under per-listener exposure gating ("Ze always starts"); `managed` `readLine` enforces strict LF-only wire framing; SIGHUP queues behind both transactions and active commits and wakes promptly; declared managed clients never see a false "serves no managed client" window during boot; the CLI says the router closed the idle session, why, and the command that reconnects.

### Alternatives set aside
- **Leaving `ze.mcp.enabled` hardcoded to `127.0.0.1:8080`:** Rejected because it silently discards the operator's configured `mcp` server port while the existing per-listener exposure guard (`RegisterServiceBlock`) already prevents unauthenticated remote exposure safely without exiting `ze start`.
- **Polling `storage.ErrCandidateExists` with a fixed sleep loop:** Rejected under `ai/rules/goroutine-lifecycle.md`; waiting on the mutation owner / transaction completion channel wakes immediately and distinguishes active commits from stale candidates.

### Documents departed from
None.

### Choices for Thomas
Items 1 to 6: none.

Open, item 7 (AC-7), added on 2026-12-18. The answer is not chosen.
- **The decision:** `docs/architecture/core-design.md`, Design decisions, the row of 2026-11-26 that begins "Ze always starts", says "A reload whose config cannot be served stays refused as a whole", and forbids "Accepting a reload whose config cannot be served".
- **What AC-7 needs:** the running daemon goes back to a config it started on. Where the reload refuses that config, the revert, which uses the same reload, is refused too.
- **What is to be settled:** whether the revert reaches the earlier config by a way that is not that reload, or the design departs from the row for the revert alone. Until then the "Documents departed from" answer above covers items 1 to 6 only.

The fleet configuration templates meet the same limit: a hub that starts with a refused template leaves it out, and the revert of a confirmed commit that corrected it is refused. `plan/post-release/features/spec-fleet-2-config-templates.md`, "A confirmed commit that corrects it", lists four points the design of item 7 must meet for them. Whichever lands second, item 7 or package 7 of that spec, adds `TestRevertToRefusedTemplate`. Package 5 of that spec publishes the limit and its way out while item 7 is open. If those pages state them when item 7 lands, item 7 removes them.

Item 7 has no design yet. Its test, its wiring row, its implementation step and any further subsystem come with the design. The design judge has not judged it and Thomas has not approved it, so this spec stays in `design`.

## Implementation Steps
1. Write red unit tests for AC-1, AC-3, AC-4, and AC-5 and the functional test, and obtain `ze-test-judge` approval for updating `TestReadLine` (AC-2).
2. Update the hub's `ze.mcp.enabled` MCP address resolution (`cmd/ze/hub`) and verify per-listener `RegisterServiceBlock` exclusion.
3. Remove `\r` stripping in the `managed` package's `readLine` and update `TestReadLine` under the judge's approval.
4. Extend `handleSIGHUPReload` / `awaitConfigTransaction` (`cmd/ze/hub`) for active `storage.ErrCandidateExists` queueing and race-free wakeup.
5. Gate the `ServesClient` readiness of the target `storagecli.InstallDataRPC` publishes at hub boot (`cmd/ze/hub`) until the managed server binds.
6. Make the CLI answer the router's SSH idle close with the AC-6 operator error (`internal/component/ssh`, `internal/component/cli/sshclient`, `internal/component/cli/client`), red first on `TestInteractiveSessionIdleCloseSaysWhyAndHowToReconnect`.
7. Update docs, verify scoped tests pass under `-race`, and mark all seven owned journal rows `fixed:` in `plan/journal/`.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `enabled-gate-discards-settings` | 2026-08-10 | MCP `ze.mcp.enabled` |
| `guard-added-to-one-half-of-a-pair` | 2026-08-22 | fleet hub auth line reader |
| `queued-request-waits-for-an-unrelated-trigger` | 2026-09-26 | `TestSIGHUPQueuedBehindTransactionRunsWhenItEnds` |
| `silent-fall-through` | 2026-10-19 | `handleSIGHUPReload` |
| `session-up-before-its-subscriber` | 2026-11-19 | hub start publishes the data RPC target before `ServesClient`: a declared client's config import, restore or SSH session is refused as "serves no managed client" until the managed server runs |
| `error-names-no-fix-command` | 2026-12-16 | the router's SSH idle close reaches the CLI user as the library's missing-exit-status text, with no cause and no reconnect command |
| `conflicting-feature-contracts` | 2026-12-18 | the revert of a confirmed commit is refused by the strict reload, so the unaccepted config stays in force |
| `refactor-removes-feature` | 2026-12-31 | session transcripts and plugin pipe aliases in an interactive `ze cli` |

## Work Not Done

Sibling runtime defects routed from `plan/release/fixes/spec-daemon-runtime-one-off-defects.md` live in Children 1 through 3 and 5 through 6.

## Review Gate

- [ ] Code review clean (`/ze-review`)
- [ ] Spec compliance verified (`/ze-review-spec`)
- [ ] `ze-test-judge` approval recorded for updating `TestReadLine`
- [ ] All seven owned journal rows marked `fixed:` in `plan/journal/`

## Checklist

### TDD
- [ ] Tests written
- [ ] Tests FAIL (red recorded per AC)
- [ ] Tests PASS
- [ ] Scoped runs: `./le job run label hub-runtime-fixes command go test -race ./cmd/ze/hub/... ./internal/component/managed/... ./internal/component/ssh/... ./internal/component/cli/client/... ./internal/component/cli/sshclient/...`, `./le test functional reload`

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | `ab1b1789a4` |
| Verdict | CURRENT |
| Evidence | `cmd/ze/hub/main.go` L927-928 still forces `127.0.0.1:8080` on `ze.mcp.enabled` before the config's MCP servers are read |
| Evidence | `internal/component/managed/client.go` `readLine` still strips `\r` (L1580-1583); `TestReadLine` still asserts `CRLF stripped` |
| Evidence | `cmd/ze/hub/main_reload.go` `handleSIGHUPReload` still re-tries only on `ErrReloadInProgress` (L179) |
| Evidence | `cmd/ze/hub/main.go` still installs the data RPC target without `ServesClient` (L1449) and binds it only after the managed server starts (L2022-2025) |
| Evidence | The AC-4 race was not re-run here (no test runs in this phase); the implementation records its red or green at HEAD first |
| Evidence | Commits since the baseline in these files (`c7977eab04`, `25f0c60c43`, `c0a974e8e0`) fix none of the five |

All five defects are still present at their producers. The line numbers are updated, the MCP shared-secret field is now named `secret` (the 2026-11-30 naming decision), and the functional test the plan described without a name is now named. The design documents table was rebuilt against the current decision rows of each derived page, replacing rows that quoted superseded wording (the 2026-11-20 and 2026-11-23 pipe rows of `commands.md`, the `policy { modify }` next-hop rows of `core-design.md`) and dropping the `silent` rows of pages that hold no decision.
