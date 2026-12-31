# Spec: cli-local-render-2 -- Local `cli.Model` rendering for `ze cli` and `ze config edit`

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P2 |
| Subsystem | config-cli |
| Release reason | Switches interactive `ze cli` and live stored `ze config edit` to render Bubble Tea locally over the `ze-cli` SSH subsystem so typing, scrolling, resizing, diff gutters, static Tab completion, and live views no longer ship terminal ANSI over SSH. |
| RFC gaps | - |
| Depends | `spec-cli-local-render-1-ssh-and-protocol` (closed in f9c45975b8) |
| Phase | 4/4 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-30 |

## Task

Move interactive `ze cli` and live stored `ze config edit` (`runStoredEditor`)
onto local `cli.Model` execution backed by Child 1's `ze-cli` SSH subsystem
(`internal/component/cli/protocol` and `sshclient.OpenCLISubsystem`). Every keystroke,
terminal resize, viewport scroll, dropdown movement, diff-gutter render, static
YANG/command Tab completion, and live dashboard/ping/traceroute/monitor/confirm
countdown frame renders locally in the client process; only semantic requests
(`cmd.exec`, `config.enter`, `config.exec`, `cmd.complete` for dynamic runtime
items) and compact state deltas (`!<sid> data`) cross the SSH wire.

If the target router does not support `ze-cli`, interactive `ze cli` and live
stored `ze config edit` fail closed with a 3-part `opererr` telling the operator
to run `ze ssh ...` instead — never silently falling back to a server PTY.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, single command registry, process boundaries
  → Constraint: Extend `cli.Model` (`SetInteractiveRunner`) and extract an `EditorBackend` seam from `(*Editor).ExecuteConfigCommand`; never fork a second terminal UI or hardcoded verb list.
- [ ] `internal/component/cli/README.md` - `cli.Model`, `Editor`, `ViewRegistry`, and keybindings
  → Constraint: Introduce an `EditorBackend` interface (defaulting to `*Editor`) plus `remoteEditorBackend`, `remoteCompleter`, and delta view factories wired into `cli.Model` so attached/offline/remote modes share one UI model.
- [ ] `internal/component/config/README.md` - stored config vs loose file rules (`ze config edit`)
  → Constraint: Switch only live stored `runStoredEditor` onto `ze-cli` (`mode: edit`) (D-4); leave `-f` and `--backup` offline `cli.Model` unchanged.
- [ ] `docs/architecture/config/yang-config-design.md` - schema hash cache, session adoption, commit prompts, and shell key conventions
  → Decision: Key local schema bundles by `hello.schema-hash` under `$XDG_CACHE_HOME/ze/schemas/<hash>` (D-2); fail closed to read-only memory cache if unwritable.
- [ ] `docs/architecture/cli/command-completion.md` - static + dynamic Tab completion rules
  → Constraint: Serve static command/pipe/modifier/YANG/shadow-config completions locally with zero round trips; query `cmd.complete` only for dynamic runtime items.
- [ ] `docs/guide/cli.md` - operator CLI UX, status bar, confirm countdown, and pipe behavior
  → Constraint: Preserve Ctrl+C/Ctrl+D, confirm countdown bar, and `tea.Exec` clean terminal suspension over secondary SSH `exec` PTY channel.
- [ ] `spec-cli-local-render-1-ssh-and-protocol` (closed in f9c45975b8) - `ze-cli` wire methods, bounds, and delta payloads
  → Constraint: Fail closed with 3-part `opererr` naming `ze ssh` whenever `OpenCLISubsystem` returns `ErrCLISubsystemUnsupported` (D-3).

**Key insights:**
- Reusing `cli.Model` with a newly extracted `EditorBackend` seam keeps typing, scrolling, resizing, diff gutter, static Tab completion, and tick animations zero-RTT locally.
- Using `model_interactive.go` (`SetInteractiveRunner`) with a new `ExecInteractiveCommandOnClient` over `ChannelTypeAIForward`-capable `*gossh.Client` (`RegisterAIRelay`) avoids second SSH authentication prompts.

## Current Behavior

**Source files read:**
- [ ] `internal/component/cli/client/main.go` - `runInteractiveSession` calls `sshclient.RunInteractiveWithAI`; `runInteractiveOneShot` handles `-c`
- [ ] `internal/component/config/cli/cmd_edit.go` - `runStoredEditor` builds credentials and calls `sshclient.RunInteractive` with `filepath.Base(configPath)`
- [ ] `internal/component/cli/editor_transport.go` - defines `(*Editor).ExecuteConfigCommand(contract.ConfigCommandRequest) (contract.ConfigCommandResult, error)` directly on concrete `*Editor` (`Model` holds `editor *Editor`)
- [ ] `internal/component/cli/model.go` - `Model` consumes `*Editor`, completer, command executor, view factories, and confirm-status callback
- [ ] `internal/component/cli/model_interactive.go` - defines `SetInteractiveRunner(match func(string) bool, run InteractiveRunnerFunc)` (`tea.Exec` suspension/resume hook used by `cmd/ze/hub` `wrapSessionModelWithInteractive`)
- [ ] `internal/component/cli/sshclient/terminal.go` - `RunInteractive` / `RunInteractiveWithAI` attaches SSH shell PTY
- [ ] `internal/component/cli/sshclient/client.go` - `ExecInteractiveCommand` dials its own `*gossh.Client` per interactive command (`dialDaemonContext`); no shared-client interactive exec variant exists yet
- [ ] `internal/component/cli/sshclient/ai_relay.go` - `RegisterAIRelay` registers `ChannelTypeAIForward` (`"ze-ai-forward@ze-software.com"`) reverse SSH forward listener on `*gossh.Client`
- [ ] `internal/component/cli/client/remote_terminal_linux_test.go` - `TestRemoteInteractiveAuthenticatesOnce` tests single-auth interactive `ze cli` against SSH PTY
- [ ] `internal/test/fixture/ui_fixture_pipe_alias_completion.go` - `sessionTerminalStart` uses OpenSSH `-o SetEnv=ZE_CLI_MODE=...` directly against daemon `teaHandler`

**Behavior to preserve:**
- Plain OpenSSH `ssh user@router` and `ze ssh --remote ...` continue to use server-rendered SSH PTY.
- `ze cli -c "<cmd>"` and `ze <verb> ...` continue using one-shot SSH `exec`.
- `ze start --cli` continues using `RunAttached` in-process.
- `ze config edit -f` and `ze config edit --backup` continue using local offline `cli.Model`.
- `internal/test/fixture/ui_fixture_pipe_alias_completion.go` and `test/ui/ssh-login-mode.ci` continue testing OpenSSH PTY sessions.

**Behavior to change:**
- Switch interactive `ze cli` (`runInteractiveSession`) and live stored `ze config edit` (`runStoredEditor`) onto local `cli.Model` over `sshclient.OpenCLISubsystem`.
- Add local schema hash cache (`$XDG_CACHE_HOME/ze/schemas/<hash>`), offline-first completer, shadow `*cli.Editor` backend applying `tree-delta` patches, delta-consuming live view factories, and `tea.Exec` secondary SSH PTY hook for interactive container commands.
- Fail closed with `ErrCLISubsystemUnsupported` naming `ze ssh` when a router lacks `ze-cli`.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Client Editor transport seam | `internal/component/cli/editor_transport.go` (`(*Editor).ExecuteConfigCommand`), `internal/component/cli/model.go` (`Model.editor *Editor`) | Encapsulates candidate command dispatch (`contract.ConfigCommandRequest` / `ConfigCommandResult`) inside `*Editor` while `Model` holds `*Editor` directly | Extracts a new `EditorBackend` interface (default `*Editor`) so `Model` can swap in `remoteEditorBackend` backed by `protocol.ClientSession` (`config.*` + `tree-delta`) |
| Bubble Tea TUI model & view registry | `internal/component/cli/model.go` (`Model`), `view_registry.go` | Renders prompt, completion dropdown, candidate view, diff gutter, confirm bar, and registered live views locally | Reuses `cli.Model` locally in `ze cli` and `ze config edit` instead of building a second terminal renderer |
| Bubble Tea interactive command hand-off | `internal/component/cli/model_interactive.go` (`SetInteractiveRunner`, `InteractiveRunnerFunc`, `interactiveExecCmd`), `internal/component/cli/sshclient/client.go` (`ExecInteractiveCommand`) | `SetInteractiveRunner` suspends Bubble Tea via `tea.Exec` while an interactive shell runs; `ExecInteractiveCommand` dials a fresh SSH client | Extends `sshclient` with `ExecInteractiveCommandOnClient` reusing the session's already-authenticated `*gossh.Client` and plugs it into `SetInteractiveRunner` |
| Reverse SSH AI forward relay | `internal/component/cli/sshclient/ai_relay.go` (`RegisterAIRelay`, `ChannelTypeAIForward = "ze-ai-forward@ze-software.com"`) | Accepts daemon-initiated `ze-ai-forward@ze-software.com` channels on `*gossh.Client` | Reuses `RegisterAIRelay` directly on the single `*gossh.Client` connection owned by local `ze cli` |
| YANG precompiled schema hash pattern | `docs/architecture/config/yang-config-design.md` (`## Design decisions`, `c232618b64`, 2026-12-01) | Stores compiled schema hash to prevent stale cache mismatches | Extends the same hash-indexed cache discipline to `$XDG_CACHE_HOME/ze/schemas/<hash>.json.gz` for client schema bundles |
| `ze-cli` delta protocol (Child 1) | `internal/component/cli/protocol` (`ClientSession`), `internal/component/cli/sshclient` (`OpenCLISubsystem`) | Provides bounded `#<id>`/`!<sid>` RPCs, delta builders, and SSH subsystem dialer | Consumes Child 1's `ClientSession` and `OpenCLISubsystem` directly in `cli` / `client` / `config/cli` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "we should use/store the hash of" | agrees | Child 1 hashes compiled schema in `hello`; Child 2 keys local cache by that exact hash under `$XDG_CACHE_HOME/ze/schemas/<hash>` (D-2). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "A fresh download generates the built-in" | agrees | Child 1 hashes compiled schema in `hello`; Child 2 keys local cache by that exact hash under `$XDG_CACHE_HOME/ze/schemas/<hash>` (D-2). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "The interactive CLI and config editor" | agrees | Interactive shell keybindings stay identical inside `cli.Model` both locally and over `ze ssh`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "The settings a client gives feature" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "BFD client grammar across BGP, OSPFv2/OSPFv3" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "A session editor (SSH, attached console)" | agrees | Daemon `*cli.Editor` continues owning editing sessions, shared drafts, adoption, confirm prompts, and audit across `config.*`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "The adoption offer is by identity" | agrees | Daemon `*cli.Editor` continues owning editing sessions, shared drafts, adoption, confirm prompts, and audit across `config.*`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "Adopting requires the `config set` permission" | agrees | Daemon `*cli.Editor` continues owning editing sessions, shared drafts, adoption, confirm prompts, and audit across `config.*`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "Only the sessions of the same" | agrees | Daemon `*cli.Editor` continues owning editing sessions, shared drafts, adoption, confirm prompts, and audit across `config.*`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "The config editor's session verbs are" | agrees | Daemon `*cli.Editor` continues owning editing sessions, shared drafts, adoption, confirm prompts, and audit across `config.*`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "The allow and deny source lists" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "WireGuard, whose socket the kernel holds" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "`policy { address-group <name> }` is" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "Refuse the commit: a deny, drop" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "One keyword, `none`, may stand alone" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "A deny, drop or reject rule" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "The row above that begins" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "Every named definition a config references" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "An address group names each source" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "A list may name a defined" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "Keep `address-group` with `cidr`, `port-group` with" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "A nonempty group with no address" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "The longest matching prefix wins across" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "Equal-length matches on both service lists" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "A management access change that would" | agrees | Daemon stamps `CommitOrigin` (`SupportsConfirm: true`, `RemoteAddr`, `LocalAddr`) on `ze-cli` so lockout confirmation keeps protecting remote operators. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "Protect the entire `policy` root against" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "Investigate chained set lookups and XFRM" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "An address group has at most" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "An address group `url` accepts HTTP" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "Use the group-level `invert yes` modifier" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "`invert yes` applies to `cidr`, `dns`" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "The 2026-12-12 row above is narrowed" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "{ address-pair-group <name> { pair <id>" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "Add `external` as a 6th mutually" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "The two 2026-12-18 rows above are" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "When the same YANG structure or" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "Use `tcp-mss` for the fixed MSS" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "Every service that contacts a configured" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "The source address of the row" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "Ze has no built-in server. It" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "An IPsec peer that Ze connects" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "Completion lists the well-known public DNS" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "On a service that binds its" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "The 2026-12-12 `policy` root protection row" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "The shared draft of the session" | agrees | Daemon `*cli.Editor` continues owning editing sessions, shared drafts, adoption, confirm prompts, and audit across `config.*`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "Pending changes carry no numbers: a" | agrees | Daemon `*cli.Editor` continues owning editing sessions, shared drafts, adoption, confirm prompts, and audit across `config.*`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "When Ze cannot tell what the" | agrees | Daemon `*cli.Editor` continues owning editing sessions, shared drafts, adoption, confirm prompts, and audit across `config.*`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "An entry renamed, saved, and renamed" | agrees | Daemon `*cli.Editor` continues owning editing sessions, shared drafts, adoption, confirm prompts, and audit across `config.*`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "When you delete an entry in" | agrees | Daemon `*cli.Editor` continues owning editing sessions, shared drafts, adoption, confirm prompts, and audit across `config.*`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "`discard saved all` clears a shared" | agrees | Daemon `*cli.Editor` continues owning editing sessions, shared drafts, adoption, confirm prompts, and audit across `config.*`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "`discard force <path>` confirms a discard" | agrees | Daemon `*cli.Editor` continues owning editing sessions, shared drafts, adoption, confirm prompts, and audit across `config.*`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "Resuming a session that clashes with" | agrees | Daemon `*cli.Editor` continues owning editing sessions, shared drafts, adoption, confirm prompts, and audit across `config.*`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "The pipe wins: a command path" | agrees | Operational commands and pipes still execute server-side via `cmd.exec`; command paths and pipe semantics do not change. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "A pipe operation works on the answer of the command before it. It may" | agrees | Operational commands and pipes still execute server-side via `cmd.exec`; command paths and pipe semantics do not change. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "When BGP graceful restart is enabled" | agrees | Unaffected routing/interface/commit-announce rule; unchanged by SSH/CLI transport split. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "output, a record holding scalar keys" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "`show bgp peer` and `show bgp family` are" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "Interface admin state (`up`/`down`), MTU, MAC" | agrees | Unaffected routing/interface/commit-announce rule; unchanged by SSH/CLI transport split. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "The shell commands `ze interface up`" | agrees | Unaffected routing/interface/commit-announce rule; unchanged by SSH/CLI transport split. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "Each operational subject owns one rich" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "are standard pipe commands across subjects" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "fits the terminal horizontally. Ze uses" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "Identity-keyed maps no longer exist in" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "`peer` vs `address` field names across" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "Uniform route payload shape and pipe" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "keys declares one default selector: one" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "When the one word typed after" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "A word left over after a" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "Every command declares, for each of" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "On `show bgp` and `show bgp rib`, whose" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "Before the first release Ze owes" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "A command may not register a" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "A configured object whose name is" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "The one word typed after `show bgp rib`" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "is pre-processing: it narrows the command's" | agrees | Operational commands and pipes still execute server-side via `cmd.exec`; command paths and pipe semantics do not change. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "The BGP peers are their own" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "`show bgp peer` answers the peer" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "answers the BGP summary as the" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "the state cell of each peer" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "names the configured peer in `name`" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "Every operational JSON key and every" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "On `show bgp peer`, the default" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "Thomas said (voice-transcribed) “we also want" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "limit asn 65001` selects peers in remote AS 65001. `" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "On `show bgp peer`, `name` selects" | agrees | Operational schema/payloads, pipe keys, selectors, and CLI table formatting stay unchanged and daemon-authoritative over `cmd.exec`. |
| `docs/architecture/api/commands.md` | Design decisions | derived design page | "A named commit holds announcements through" | agrees | Unaffected routing/interface/commit-announce rule; unchanged by SSH/CLI transport split. |
| `docs/architecture/cli/command-completion.md` | Design decisions | derived design page | "key that declares a value check" | agrees | `remoteCompleter` uses schema value-kind checks locally and calls `cmd.complete` only for dynamic runtime items. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "A commit fails when it configures" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "A configuration that holds such a" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "The VPP firewall verifier, not a" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "Every data-plane selector names the plane" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "BGP egress next-hop rewriting belongs exclusively" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "Egress export chains configure next-hop rewriting" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "Within an export chain, explicit next-hop" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH (through `NextHopProfile` and `ValidatePeerGlobalNextHop`) on both export and import chains. Egress-only next-hop modes (`self`, `unchanged`, `auto`), whether written as built-in `next-hop:*` refs or inside `policy { statement }`, are refused on import chains at config load. Selected by Thomas on 2026-11-23 and moved from retired `policy { modify }` into `policy { statement }` on 2026-12-04 (Choice C-3(a))" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "Auto-appended trailing `next-hop:auto` applies only to" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "Every automatic filter-chain member Ze inserts" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "Ze always starts. The configuration of" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "The rule of 2026-11-23 above, that" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "The two rows of 2026-11-26 above" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "Each plugin registers its own implied" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "When a plugin whose `mandatory` value" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "Keep existing plugin failure handling. This" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`)" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "The two reactor commands that write" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "An incomplete BGP peer definition, an" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "An accepted configuration commit retries every" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "A firewall term's `source-address` and `destination-address`" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "Table-0 MPLS ingress pushes flow through" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "Ze provides the built-in `admin` and" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "A BGP prefix-list entry may name" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "Ze accepts by default a second" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "Ze never starts with a policy" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "The two 2026-11-26 and 2026-11-29 rows" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/core-design.md` | Design decisions | derived design page | "By default a long-lived stale route" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived design page | "Every engine operation names the message" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived design page | "Engine-to-plugin event delivery never drops events" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived design page | "At boot, a plugin that only" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived design page | "Narrow exception to the 2026-11-23 bus-filter" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/web-interface.md` | Design decisions | derived design page | "No default: refuse to start Looking" | agrees | HTTPS web, Looking Glass, and MCP authentication and transports remain completely untouched (D-6). |
| `docs/architecture/web-interface.md` | Design decisions | derived design page | "Login form + session cookie (matching" | agrees | HTTPS web, Looking Glass, and MCP authentication and transports remain completely untouched (D-6). |
| `docs/architecture/web-interface.md` | Design decisions | derived design page | "Gate the JSON API under the" | agrees | HTTPS web, Looking Glass, and MCP authentication and transports remain completely untouched (D-6). |
| `docs/architecture/web-interface.md` | Design decisions | derived design page | "Enforce each authenticated user's RBAC profile" | agrees | HTTPS web, Looking Glass, and MCP authentication and transports remain completely untouched (D-6). |
| `docs/architecture/web-interface.md` | Design decisions | derived design page | "A browser that presents no credential" | agrees | HTTPS web, Looking Glass, and MCP authentication and transports remain completely untouched (D-6). |
| `docs/architecture/web-interface.md` | Design decisions | derived design page | "The shared-secret authentication mode, and the" | agrees | HTTPS web, Looking Glass, and MCP authentication and transports remain completely untouched (D-6). |
| `docs/architecture/web-interface.md` | Design decisions | derived design page | "The looking glass is a public" | agrees | HTTPS web, Looking Glass, and MCP authentication and transports remain completely untouched (D-6). |
| `docs/architecture/web-interface.md` | Design decisions | derived design page | "The RFC 8522 API follows the" | agrees | HTTPS web, Looking Glass, and MCP authentication and transports remain completely untouched (D-6). |
| `docs/architecture/web-interface.md` | Design decisions | derived design page | "The daemon's own web editor passes" | agrees | Web editor discard/audit stays unchanged; daemon `*cli.Editor` handles CLI `config.*` discards and audits identically. |
| `docs/architecture/web-interface.md` | Design decisions | derived design page | "`discard session <id>` writes an audit" | agrees | Web editor discard/audit stays unchanged; daemon `*cli.Editor` handles CLI `config.*` discards and audits identically. |
| `docs/architecture/api/architecture.md` | Design decisions | derived design page | "modifies an existing config line (such" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/api/architecture.md` | Design decisions | derived design page | "Everything on the bus is a" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/api/architecture.md` | Design decisions | derived design page | "A `send > to` list written" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/api/architecture.md` | Design decisions | derived design page | "A `receive > from` list limits" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/api/architecture.md` | Design decisions | derived design page | "A send and a receive allow-list" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/api/architecture.md` | Design decisions | derived design page | "What is written on the participant" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/api/architecture.md` | Design decisions | derived design page | "The bus does not arbitrate between" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/api/architecture.md` | Design decisions | derived design page | "One display shows every registered default" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/api/architecture.md` | Design decisions | derived design page | "Keep allowing plaintext gNMI on loopback" | agrees | REST/gRPC/gNMI/MCP auth and API config session conflict semantics remain untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived design page | "REST, gRPC and gNMI give no" | agrees | REST/gRPC/gNMI/MCP auth and API config session conflict semantics remain untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived design page | "Route distribution that is not normal" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/api/architecture.md` | Design decisions | derived design page | "An origin NLRI that carries an" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/api/architecture.md` | Design decisions | derived design page | "The dissemination role graph is compiled" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/api/architecture.md` | Design decisions | derived design page | "An API config session (REST, gRPC" | agrees | REST/gRPC/gNMI/MCP auth and API config session conflict semantics remain untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | derived design page | "The short form at the edge" | agrees | Config screen collapsing, hint suppression, and candidate formatting stay preserved in `cli.Model` across daemon and local renderers. |
| `docs/architecture/config/syntax.md` | Design decisions | derived design page | "A list the printer groups into" | agrees | Config screen collapsing, hint suppression, and candidate formatting stay preserved in `cli.Model` across daemon and local renderers. |
| `docs/architecture/config/syntax.md` | Design decisions | derived design page | "A validation hint whose line is" | agrees | Config screen collapsing, hint suppression, and candidate formatting stay preserved in `cli.Model` across daemon and local renderers. |
| `docs/architecture/config/syntax.md` | Design decisions | derived design page | "A deactivated list entry never shares" | agrees | Config screen collapsing, hint suppression, and candidate formatting stay preserved in `cli.Model` across daemon and local renderers. |
| `docs/architecture/config/syntax.md` | Design decisions | derived design page | "`ze config edit -f` refuses a" | agrees | `ze config edit -f` remains offline; only live stored `ze config edit <name>` uses `ze-cli` in Child 2 (`ze ssh` keeps PTY) (D-4). |
| `docs/architecture/config/syntax.md` | Design decisions | derived design page | "`connection md5` of a BGP peer" | agrees | Unaffected BGP/policy/watchdog configuration rule; unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/config/syntax.md` | Design decisions | derived design page | "A BGP configuration where the address" | agrees | Unaffected BGP/policy/watchdog configuration rule; unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/config/syntax.md` | Design decisions | derived design page | "A duplicate watchdog route, or a" | agrees | Unaffected BGP/policy/watchdog configuration rule; unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/storage-backends.md` | Design decisions | derived design page | "Configuration restore uses the active saved" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/storage-backends.md` | Design decisions | derived design page | "During a live configuration restore, stage" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/storage-backends.md` | Design decisions | derived design page | "Keep the BGP graceful-restart marker beside" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/fleet-config.md` | Design decisions | derived design page | "A reload that changes the certificate" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/fleet-config.md` | Design decisions | derived design page | "Thomas chose “Allow first provisioning and" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/fleet-interface.md` | Design decisions | derived design page | "The proposed alarm defaults apply together" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/fleet-interface.md` | Design decisions | derived design page | "Thomas chose the following rule for" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/fleet-interface.md` | Design decisions | derived design page | "When a critical alarm becomes visible" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/fleet-interface.md` | Design decisions | derived design page | "For Force complete on a staged" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/fleet-interface.md` | Design decisions | derived design page | "Thomas chose “Add the device Alarms" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/fleet-interface.md` | Design decisions | derived design page | "Do not build the fleet interface" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Design decisions | derived design page | "A configuration that no parser reads" | agrees | Secret masking (`recoverableForView`, `MaskUnreadText`, `History` masking) remains enforced exclusively on daemon. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived design page | "The token-position rule for operational commands" | agrees | Operational token-position grammar is unchanged; `ze ssh` registers alongside `ze cli` as a root handler. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived design page | "The BGP Egress Peer Engineering and" | agrees | Operational token-position grammar is unchanged; `ze ssh` registers alongside `ze cli` as a root handler. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived design page | "Start interfaces first, then configured SSH" | agrees | Hub boot/reload ordering and SSH service startup remain unchanged; `registerCLISubsystem` hooks inside `sshBuildImpl`. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived design page | "Start eligible routing protocols in ascending" | agrees | Hub boot/reload ordering and SSH service startup remain unchanged; `registerCLISubsystem` hooks inside `sshBuildImpl`. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived design page | "Start configured SSH without waiting for" | agrees | Hub boot/reload ordering and SSH service startup remain unchanged; `registerCLISubsystem` hooks inside `sshBuildImpl`. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived design page | "Stagger eligible routing protocol starts by" | agrees | Hub boot/reload ordering and SSH service startup remain unchanged; `registerCLISubsystem` hooks inside `sshBuildImpl`. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived design page | "The three ordering decisions of 2026-12-13" | agrees | Hub boot/reload ordering and SSH service startup remain unchanged; `registerCLISubsystem` hooks inside `sshBuildImpl`. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived design page | "Order BGP in the routing configuration" | agrees | Hub boot/reload ordering and SSH service startup remain unchanged; `registerCLISubsystem` hooks inside `sshBuildImpl`. |
| `docs/architecture/config/environment.md` | Design decisions | derived design page | "Whenever a setting has an environment" | agrees | `ze ssh` shares CLI/env/config flag precedence with `ze cli`; no new `environment` leaf or `ze.*` override is added. |
| `docs/architecture/config/environment.md` | Design decisions | derived design page | "Configuration settings remain in their own" | agrees | `ze ssh` shares CLI/env/config flag precedence with `ze cli`; no new `environment` leaf or `ze.*` override is added. |
| `docs/architecture/config/environment.md` | Design decisions | derived design page | "The precedence order in the first" | agrees | `ze ssh` shares CLI/env/config flag precedence with `ze cli`; no new `environment` leaf or `ze.*` override is added. |
| `docs/architecture/config/environment.md` | Design decisions | derived design page | "An environment-only bootstrap variable (with its" | agrees | `ze ssh` shares CLI/env/config flag precedence with `ze cli`; no new `environment` leaf or `ze.*` override is added. |
| `docs/architecture/config/environment.md` | Design decisions | derived design page | "Syslog accepts hostnames as well as" | agrees | `ze ssh` shares CLI/env/config flag precedence with `ze cli`; no new `environment` leaf or `ze.*` override is added. |
| `docs/architecture/config/environment.md` | Design decisions | derived design page | "Logging configuration lives under `system { log { ... } }` (outside `environment { ... }`), organized by" | agrees | `ze ssh` shares CLI/env/config flag precedence with `ze cli`; no new `environment` leaf or `ze.*` override is added. |
| `docs/architecture/config/environment.md` | Design decisions | derived design page | "`system { log { syslog { ... } } }` supports multiple syslog hosts" | agrees | `ze ssh` shares CLI/env/config flag precedence with `ze cli`; no new `environment` leaf or `ze.*` override is added. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived design page | "With no daemon running, a command" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived design page | "Every Ze routing plugin (`bgp`, `bgp-rib`" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/resolve.md` | Design decisions | derived design page | "Ze itself never reads or uses" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/resolve.md` | Design decisions | derived design page | "Ze CLI commands obtain their DNS" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/resolve.md` | Design decisions | derived design page | "Local CLI DNS configuration lives in" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/testing/interop.md` | Design decisions | derived design page | "Each Docker interop suite and scenario" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/testing/interop.md` | Design decisions | derived design page | "End the historical 4.2 api-flow comparison" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/testing/interop.md` | Design decisions | derived design page | "Repair the scoped VPN helper startup" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/appliance/self-update.md` | Design decisions | derived design page | "The automatic update is for Linux" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |

## Data Flow

### Entry Point
- Interactive `ze cli --remote <target>` (`internal/component/cli/client/main.go`) and live stored `ze config edit [<name>]` (`internal/component/config/cli/cmd_edit.go`).

### Transformation Path
1. Authenticate once to create `*gossh.Client` (calling `sshclient.RegisterAIRelay` for `ChannelTypeAIForward` if enabled) -> open `"ze-cli"` subsystem (`sshclient.OpenCLISubsystem`, failing closed with `ErrCLISubsystemUnsupported` naming `ze ssh` on legacy routers).
2. `protocol.ClientSession` sends `hello`; on `schema-match: false`, reads `$XDG_CACHE_HOME/ze/schemas/<hash>.json.gz` or calls `schema.get` once and writes atomically.
3. Build local `cli.Model` wired with `remoteCompleter`, `remoteEditorBackend` (via newly extracted `EditorBackend` seam implementing shadow tree + `tree-delta` applier), remote command executor (`cmd.exec`), delta-driven live view factories (`dashboard`, `ping`, `traceroute`, `monitor`, `confirm`, `ai`), and `SetInteractiveRunner` wrapping new `sshclient.ExecInteractiveCommandOnClient`.
4. Run `tea.NewProgram` locally on `/dev/tty`; close `ClientSession` and `*gossh.Client` on exit.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Operator `/dev/tty` <-> Local `cli.Model` | Local Bubble Tea render loop (zero SSH round trips for typing, resize, scroll, static completion, gutter, ticks) | Unit tests + `test/ui/ze-cli-local-render.ci` |
| Local `cli.Model` <-> Daemon (`ze-cli` subsystem) | `protocol.ClientSession` over `sshclient.OpenCLISubsystem` | `TestRemoteInteractiveAuthenticatesOnce`, `TestStoredConfigEditUsesLocalRender` |
| `cli.Model` `SetInteractiveRunner` <-> Interactive container shell | New `sshclient.ExecInteractiveCommandOnClient` secondary SSH `exec` PTY channel on shared `*gossh.Client` | `TestRemoteInteractiveContainerExecSharesClient` |

### Changed-Wire Census

**Search evidence:** `rg -n 'EnvCLIMode|ZE_CLI_MODE|RunInteractiveWithAI|RunInteractive\(|ExecInteractiveCommand|ChannelTypeAIForward' internal/ cmd/ test/` across `internal/`, `cmd/`, and `test/` returned every interactive SSH PTY caller (`internal/component/cli/client/main.go` `runInteractiveSession`, `internal/component/config/cli/cmd_edit.go` `runStoredEditor`, `internal/test/fixture/ui_fixture_pipe_alias_completion.go` `sessionTerminalStart`, `internal/component/cli/client/remote_terminal_linux_test.go` `TestRemoteInteractiveAuthenticatesOnce`), both readers (`internal/component/ssh/session.go` `parseSessionRequest`, `internal/component/ssh/ssh.go` `teaHandler`), `ExecInteractiveCommand` (`internal/component/cli/sshclient/client.go`) -> `internal/component/ssh/interactive.go` (`runInteractiveExec`), and `ChannelTypeAIForward` (`internal/component/cli/sshclient/ai_relay.go` `RegisterAIRelay` <-> `internal/component/ssh/ai_forward.go`).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `SSH PTY (ZE_CLI_MODE / ZE_CONFIG_NAME)` | writer | `internal/component/cli/client/main.go` (`runInteractiveSession`) & `internal/component/config/cli/cmd_edit.go` (`runStoredEditor`) | Both currently invoke `RunInteractiveWithAI` / `RunInteractive` sending `ZE_CLI_MODE` / `ZE_CONFIG_NAME` over SSH shell PTY | Migrate both to open `"ze-cli"` subsystem via shared local-render runner (`ze ssh` retains `RunInteractiveWithAI`) |
| `SSH PTY (ZE_CLI_MODE / ZE_CONFIG_NAME)` | writer | `internal/component/cli/client` (`ze ssh` from Child 1) & `internal/test/fixture/ui_fixture_pipe_alias_completion.go` (`sessionTerminalStart`) | `ze ssh` and OpenSSH fixture both send `ZE_CLI_MODE` / `ZE_CONFIG_NAME` | Preserve unchanged for `ze ssh`, plain `ssh`, and existing UI fixtures |
| `SSH PTY (ZE_CLI_MODE / ZE_CONFIG_NAME)` | reader | `internal/component/ssh/session.go` (`parseSessionRequest`) & `internal/component/ssh/ssh.go` (`teaHandler`) | Reads `ZE_CLI_MODE` / `ZE_CONFIG_NAME` on SSH shell sessions | Preserve unchanged on daemon |
| `ze-cli SSH subsystem (#<id> / !<sid>)` | writer | `internal/component/cli` (`remoteEditorBackend`, `remoteCompleter`, local `cli.Model`) via `protocol.ClientSession` & `sshclient.OpenCLISubsystem` | Child 1 `ClientSession` + Child 2 local `cli.Model` remote adapters | New interactive client writer sending `hello`, `schema.get`, `cmd.exec`, `cmd.complete`, `cmd.history`, `config.*`, `stream.open`, `stream.close` |
| `ze-cli SSH subsystem (#<id> / !<sid>)` | reader | `internal/component/cli` (`remoteEditorBackend`, local view factories, `schema_cache.go`) via `protocol.ClientSession` | Child 1 `ClientSession` + Child 2 delta appliers | New interactive client reader applying `tree-delta` / `full-resync` patches and `!<sid> data` stream deltas locally |
| `ze-cli SSH subsystem (#<id> / !<sid>)` | writer | `cmd/ze/hub/cli_subsystem.go` (`registerCLISubsystem` + `protocol.ServerSession` from Child 1) | Wired in Child 1 inside `sshBuildImpl` | Unchanged from Child 1 |
| `ze-cli SSH subsystem (#<id> / !<sid>)` | reader | `cmd/ze/hub/cli_subsystem.go` (`registerCLISubsystem` + `protocol.ServerSession` from Child 1) | Wired in Child 1 inside `sshBuildImpl` | Unchanged from Child 1 |
| `SSH exec PTY (interactive command)` | writer | New `sshclient.ExecInteractiveCommandOnClient` (`internal/component/cli/sshclient/client.go`) called from `cli.Model.SetInteractiveRunner` | Extends `ExecInteractiveCommand` (`sshclient/client.go`) to open secondary SSH `exec` PTY channel on shared `*gossh.Client` | Wired into local `cli.Model` interactive-command execution when `cmd.exec` returns `interactive-command: true` |
| `SSH exec PTY (interactive command)` | reader | `internal/component/ssh/interactive.go` (`runInteractiveExec`) | Handles `exec` PTY channels in SSH server | Preserve unchanged on daemon |
| `SSH reverse AI relay (ze-ai-forward@ze-software.com)` | writer | `internal/component/cli/sshclient/ai_relay.go` (`RegisterAIRelay`, `ChannelTypeAIForward`) | Started on the same `*gossh.Client` owned by local `ze cli` runner | Wired alongside `OpenCLISubsystem` when AI forwarding is active |
| `SSH reverse AI relay (ze-ai-forward@ze-software.com)` | reader | `internal/component/ssh/ai_forward.go` (`newReverseAIChannelDialer`, `ChannelTypeAIForward`) & `cmd/ze/hub/view_ai.go` (`runAISessionTurn`) | Connects back over `ze-ai-forward@ze-software.com` reverse SSH forward | Preserve unchanged on daemon |

### Integration Points
- `internal/component/cli` (`Model` options/factories) - new `RemoteModelSession` constructor wiring remote `Executor`, `EditorBackend`, `Completer`, `History`, delta view factories, confirm deadline clock, and `tea.Exec` runner
- `internal/component/cli/client/main.go` (`runInteractiveSession`) - switches from `RunInteractiveWithAI` to shared local-render `"ze-cli"` runner (also exported/shared with `config/cli`)
- `internal/component/config/cli/cmd_edit.go` (`runStoredEditor`) - calls the shared local-render runner with `mode: "edit"`, `config: filepath.Base(configPath)`

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | Every mutation, validation, masking rule, RBAC refusal, and confirm timer still executes on daemon over `ze-cli`; client never touches daemon storage or kernel state |
| No unintended coupling | Yes | `internal/component/cli` uses `protocol` interfaces and callbacks (`InteractiveExecFn`), keeping SSH client management in `sshclient` / `client` |
| No duplicated functionality | Yes | Single `cli.Model` renderer shared across attached console (`ze start --cli`), offline `ze config edit -f`, server PTY (`ze ssh`), and local-render `ze cli` / `ze config edit` |
| Registration over hardcoding, outbound | Yes | Local view factories register into the session `ViewRegistry` identically to server views |
| Registration over hardcoding, inbound | Yes | Static Tab completion reads the same schema/command descriptor tables derived from `schema.get` or compiled tables rather than handwritten command lists |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Existing `cli.Model` owns raw `/dev/tty` cleanly when launched in `ze cli` and pauses cleanly on `tea.Exec` | `github.com/charmbracelet/bubbletea` `tea.Exec` contract & `cli.Model` in `internal/component/cli/model.go` | Interactive container shell would fight `/dev/tty` if raw mode weren't released | `TestRemoteInteractiveContainerExecSharesClient` | confirmed |
| A-2 | Client-side schema/command tables match daemon tables whenever `schema-hash` equals, eliminating `schema.get` overhead on matched versions | `docs/architecture/config/yang-config-design.md` schema hash contract (`c232618b64`) | Dynamic plugins on router always yield a distinct `schema-hash`, triggering one cached `schema.get` automatically | `TestSchemaCacheHitMissAndCorruptFallback` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Shadow tree drifts from daemon `*cli.Editor` after multi-line or bulk operation | Integration test `show` differs from daemon candidate | Include deterministic `generation` counter in every `config.exec` reply; auto-issue `config.tree` full resync on any mismatch or patch apply error |
| R-2 | `$XDG_CACHE_HOME` unwritable on locked-down workstation or CI container | Cache write error aborts `ze cli` startup | Log once at debug level and hold downloaded `schema.get` bundle in memory for the session |
| R-3 | Client connects to older Ze router lacking `ze-cli` | Generic EOF or opaque SSH error | `OpenCLISubsystem` returns `ErrCLISubsystemUnsupported` formatted as 3-part `opererr` naming `ze ssh ...` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Interactive `ze cli` and live stored `ze config edit` UI behavior (operators retain `ze ssh`, plain `ssh`, `ze cli -c`, `ze config edit -f`, and HTTPS web UI unaffected) |
| How is it reverted? | Single commit revert restores `RunInteractiveWithAI` / `RunInteractive` calls in `client/main.go` and `cmd_edit.go` while leaving `ze ssh` and daemon `ze-cli` in place |
| Who else touches this path? | HTTPS web (`internal/component/web`) is completely untouched; Child 1 owns `protocol` and server subsystem |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze cli --remote ...` | → | `runInteractiveSession` -> `OpenCLISubsystem` -> local `cli.Model` | `TestRemoteInteractiveAuthenticatesOnce` |
| `ze config edit` (live stored) | → | `runStoredEditor` -> `OpenCLISubsystem` (`mode: edit`) -> local `cli.Model` | `TestStoredConfigEditUsesLocalRender` |
| End-to-end user session | → | `ze cli`, `ze config edit`, `ze ssh` against live router daemon | `test/ui/ze-cli-local-render.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Operator runs `ze cli --remote <target>` against an upgraded router | Authenticates once, opens `ze-cli`, validates/fetches schema cache on mismatch, renders `cli.Model` locally, and handles resize, viewport scroll, dropdown movement, static Tab completion, and diff gutter cleanly with zero SSH round trips | `ze cli -c "<cmd>"` stays on SSH `exec`; `ze ssh` stays on server PTY; `ze start --cli` stays on local attached console |
| AC-2 | Operator runs live stored `ze config edit [<name>]` | Opens `ze-cli` (`mode: edit`, `config: <name>`), starts local `cli.Model` in configure mode, renders masked/recoverable candidate lines, diff gutter, session adoption notices, overlap/lockout confirm prompts, and commit countdowns | `ze config edit -f` and `--backup` continue using local offline `cli.Model` |
| AC-3 | Operator opens `dashboard`, `monitor ping`, `monitor traceroute`, `monitor <subj>`, or triggers `commit confirmed <n>` | Client opens `!<sid>` delta streams; renders uptime ticks, throughput rates, RTT histograms, dropped-event notices, and 1-second confirm countdowns locally between daemon deltas | HTTPS web views keep existing HTMX SSE handlers |
| AC-4 | Operator runs an interactive shell/container command inside `ze cli` | `cmd.exec` flags `interactive-command: true`; `cli.Model` suspends `/dev/tty` via `SetInteractiveRunner` (`model_interactive.go`) and runs new `sshclient.ExecInteractiveCommandOnClient` over a secondary channel on the shared `*gossh.Client` without re-authenticating, then resumes local TUI | None |
| AC-5 | Operator runs interactive `ze cli` or live stored `ze config edit` against a router without `ze-cli` | Exits cleanly before starting Bubble Tea after printing a 3-part `opererr` naming `ze ssh ...` with matching target flags, leaving zero fallback PTY channels opened | `ze ssh` remains the explicit server-PTY option |
| AC-6 | AI assistant active (`--ai-profile` / router AI enabled) in `ze cli` | Registers `sshclient.RegisterAIRelay` (`ChannelTypeAIForward = "ze-ai-forward@ze-software.com"`) on shared `*gossh.Client`, opens `ai` stream on `ze-cli`, and renders streaming AI responses/tool status locally | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Opens `ze cli --remote rtr1` and edits BGP config with Tab completion & scrolling | `runInteractiveSession` -> `OpenCLISubsystem` -> `hello`/`schema.get` -> local `cli.Model` -> `remoteEditorBackend` `config.exec` | `TestRemoteInteractiveAuthenticatesOnce`, `test/ui/ze-cli-local-render.ci` |
| 2 | Edits live running config via `ze config edit` | `runStoredEditor` -> shared local-render runner (`mode: edit`) -> `config.enter`/`config.exec` -> local `cli.Model` | `TestStoredConfigEditUsesLocalRender` |
| 3 | Watches `dashboard` or `commit confirmed 5` countdown locally | `stream.open` -> daemon `!<sid> data` deltas -> local view model + tick loop | `TestRemoteViewsApplyDeltasAndConfirmTicks` |
| 4 | Enters an interactive container shell from `ze cli` | `cmd.exec` (`interactive-command: true`) -> `tea.Exec` -> `ExecInteractiveCommandOnClient` on shared `*ssh.Client` | `TestRemoteInteractiveContainerExecSharesClient` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestSchemaCacheHitMissAndCorruptFallback` (`internal/component/cli`) | Cache hit skips `schema.get`, atomic write on miss, corrupt/hash-mismatch reload, read-only dir in-memory fallback | |
| `TestRemoteEditorShadowTreeAndResync` (`internal/component/cli`) | `tree-delta` patch reconstruction across `set`, `delete`, `deactivate`, `insert`, `rename`, `commit`, `rollback` (`full-resync`), generation-mismatch auto-resync, secret masking, `needs-confirm` prompts | |
| `TestRemoteCompleterZeroRoundTripStatic` (`internal/component/cli`) | Zero `cmd.complete` RPCs for commands/pipes/YANG/shadow-config paths vs dynamic `cmd.complete` calls for live runtime items | |
| `TestRemoteViewsApplyDeltasAndConfirmTicks` (`internal/component/cli`) | Dashboard delta merge, ping/traceroute/monitor stats + `dropped` badge, local confirm countdown ticking without polling | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `generation` | `>= 0` | any monotonic uint64 | `< 0` | mismatch triggers `config.tree` full resync |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `TestRemoteInteractiveAuthenticatesOnce` | `internal/component/cli/client/remote_terminal_linux_test.go` | Single-auth SSH login opens `"ze-cli"`, launches local `cli.Model`, executes prompt/show, and proves zero second auth; legacy test case proves fail-closed `opererr` naming `ze ssh` | |
| `TestRemoteInteractiveContainerExecSharesClient` | `internal/component/cli/client/remote_terminal_linux_test.go` | Interactive command triggers `tea.Exec` + `ExecInteractiveCommandOnClient` over secondary SSH channel without re-authenticating | |
| `TestStoredConfigEditUsesLocalRender` | `internal/component/config/cli/edit_remote_test.go` | Live stored `ze config edit` uses `ze-cli` (`mode: edit`), preserves `-f` / `--backup` offline mode, and fails closed naming `ze ssh` if unsupported | |
| `ze-cli-local-render` | `test/ui/ze-cli-local-render.ci` | End-to-end live netns daemon verification of `ze cli`, live stored `ze config edit`, `ze ssh`, local Tab completion, diff gutter, commit/confirm, dashboard deltas, and unsupported-subsystem refusal | |

## Subsystems changed
- `internal/component/cli` - extract `EditorBackend` interface from `*Editor` / `Model`; implement local schema cache, `remoteCompleter`, `remoteEditorBackend` shadow tree & delta applier, delta-consuming live view factories, and `RemoteModelSession` builder
- `internal/component/cli/client` - interactive `ze cli` (`runInteractiveSession`) cutover to local `cli.Model` over `ze-cli`, plus `TestRemoteInteractiveAuthenticatesOnce` update
- `internal/component/cli/localclient` - shared authenticated `ze-cli` local-render terminal session runner factored out of `client` and `config/cli` to avoid a package import cycle
- `internal/component/cli/protocol` - route `StreamKindAI` onto event-mode FIFO stream queue so multi-chunk AI responses never drop intermediate events
- `internal/component/cli/sshclient` - add `ExecInteractiveCommandOnClient` and shared `*gossh.Client` lifecycle helper connecting `OpenCLISubsystem`, `RegisterAIRelay`, and secondary interactive commands
- `internal/component/config/cli` - `runStoredEditor` cutover to local `cli.Model` over `ze-cli` (`mode: edit`)
- `internal/le/arch/fspersistence` - allowlist `internal/component/cli/schema_cache.go` as operator-local workstation schema cache outside daemon ZeFS storage

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | Client rendering migration uses Child 1's `ze-cli` wire only; zero config schema changes |
| YANG validation constraints | N-A | No YANG nodes added |
| YANG custom validators | N-A | No YANG nodes added |
| CLI commands/flags | No | `ze cli` and `ze config edit` flags/subcommands stay unchanged; behavior behind interactive path switches |
| CLI grammar (keyword before value) | No | Editor and command grammar unchanged; `remoteCompleter` uses schema/command descriptors verbatim |
| Editor autocomplete | Yes | `internal/component/cli` `remoteCompleter` serves static YANG/config/command tree locally + dynamic runtime completion via `cmd.complete` |
| Functional test for new RPC/API | Yes | `test/ui/ze-cli-local-render.ci` (plus Go SSH loopback tests in `client` and `config/cli`) |
| Pipe completeness | No | Pipes execute identically through `cmd.exec` and local structured formatting (`docs/architecture/cli/output-and-pipes.md`) |
| Env var registration | No | Uses standard `$XDG_CACHE_HOME` / `$HOME/.cache` XDG convention cleanly alongside existing `ze` cache paths |
| Doctor check for runtime dependencies | No | Unwritable cache dir gracefully falls back to in-memory schema storage rather than failing runtime health |
| Doctor code per problem class | No | Legacy daemon without `ze-cli` returns immediate 3-part `opererr` naming `ze ssh` at connect time |
| Prometheus counters/metrics | No | Client-side UI does not export Prometheus metrics |
| BGP family surface | N-A | Not a BGP family change |

### Documentation Update Checklist
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/cli-commands.md`, `features/ssh-ai-assistant.md` |
| 2 | Config syntax changed? | No | Config language and saved syntax untouched |
| 3 | CLI command added/changed? | Yes | `docs/guide/cli.md`, `docs/guide/config-editor.md`, `docs/features/cli-commands.md`, `docs/guide/ssh-ai-assistant.md` |
| 4 | API/RPC added/changed? | No | REST/gRPC/gNMI API surfaces untouched |
| 5 | Plugin added/changed? | No | No plugins added |
| 6 | Has a user guide page? | Yes | `docs/guide/cli.md`, `docs/guide/config-editor.md`, `docs/guide/ssh-ai-assistant.md` |
| 7 | Wire format changed? | No | Covered in Child 1 (`spec-cli-local-render-1-ssh-and-protocol`, closed in f9c45975b8) |
| 8 | Plugin SDK/protocol changed? | No | Plugin SDK untouched |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | UI transport only |
| 10 | Test infrastructure changed? | Yes | Updates `TestRemoteInteractiveAuthenticatesOnce` and adds `test/ui/ze-cli-local-render.ci` |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Comparison feature rows unchanged |
| 12 | Internal architecture changed? | Yes | `docs/architecture/cli/README.md`, `docs/architecture/cli/command-completion.md`, `docs/architecture/ai-assistant.md` |
| 13 | Route metadata keys added/changed? | No | Routing untouched |
| 14 | Prometheus counters added/changed? | No | No counters added |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | Registration entries added in Child 1; Child 2 switches callers |
| 16 | Any changed source file referenced by existing doc source anchors? | Advisory | `./le spec citation anchors` found 93 doc mentions and 42 declared pages under the changed subsystem directories (non-blocking because `Subsystems changed` lists directories). Update `docs/guide/cli.md`, `docs/guide/config-editor.md`, `docs/features/cli-commands.md`, `docs/guide/ssh-ai-assistant.md`, `docs/architecture/cli/README.md`, `docs/architecture/cli/command-completion.md`; other declared pages unaffected. |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Verify `docs/guide/cli.md`, `docs/guide/config-editor.md`, `docs/guide/ssh-ai-assistant.md` |

### Public Pages
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/cli-commands.md`, `features/ssh-ai-assistant.md` | `features/cli-commands.md` should note local-render `ze cli` vs `ze ssh` server PTY | Closure / doc update |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/cli.md`, `docs/guide/config-editor.md`, `docs/features/cli-commands.md`, `docs/guide/ssh-ai-assistant.md` | Describe local rendering of `ze cli` & `ze config edit` vs `ze ssh` and `ssh user@router` | Closure / doc update |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: rg -l 'ze cli\|ze ssh\|ze config edit' website/ returned 0 hits` | Nothing in `website/` affected | none |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: rg -n 'ze cli\|ze ssh' docs/comparison.md website/compare/ returned 0 hits` | Comparison tables unaffected | none |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `wiki sync follows docs/guide/cli.md, docs/guide/config-editor.md, docs/features/cli-commands.md` | Synced automatically from `docs/` edits | wiki sync |

## Design presentation

### What changes
Interactive `ze cli` and live stored `ze config edit` now run Bubble Tea
(`cli.Model`) locally on the operator's terminal over Child 1's `ze-cli` SSH
subsystem. Keystrokes, terminal resize events, scrollback, completion dropdown
navigation, diff gutters, static Tab completion, dashboard/ping/trace view
rendering, and commit-confirmed countdown ticks all happen instantaneously on
the client, while all commits, validations, secret masking, RBAC checks, and
auditing remain enforced on the router daemon. Connecting to a legacy router that
does not support `ze-cli` fails closed with a clear fix naming `ze ssh`.

### Before and after
1. Typing, resizing, scrolling, or pressing Tab in `ze cli`:
   - Before: Every keystroke, cursor move, dropdown scroll, and screen redraw traveled as raw ANSI bytes across SSH PTY (`sshclient.RunInteractiveWithAI` -> daemon `teaHandler`).
   - After: `cli.Model` runs locally using cached YANG/command schema (`$XDG_CACHE_HOME/ze/schemas/<hash>`), shadow candidate state (`tree-delta`), and sparse `!<sid> data` deltas, sending SSH messages only when running commands or opening dynamic runtime completions.
2. Live stored `ze config edit [<name>]` against a legacy router without `ze-cli`:
   - Before: Opened daemon-rendered PTY implicitly.
   - After: Fails closed before starting Bubble Tea with a 3-part `opererr` instructing the operator to use `ze ssh` (and enter `configure` in the session) or `-f` for a loose file (no silent PTY downgrade).

### Alternatives set aside
| Alternative | Why set aside |
|-------------|---------------|
| Silently fall back to `ze ssh` PTY when router lacks `ze-cli` | Rejected by D-3: hides degraded mode and misleads operators expecting local rendering/caching; explicit `opererr` naming `ze ssh` is clear and debuggable |
| Re-implement a simplified read-only client TUI instead of reusing `cli.Model` | Would duplicate rendering, keybindings, diff gutters, and overlays; plugging remote backends into `cli.Model` keeps one UI engine |
| Fetch full schema JSON on every `ze cli` launch without local hash cache | Rejected by D-2: wastes SSH bandwidth on every launch; content-addressed hash cache under `$XDG_CACHE_HOME/ze/schemas/<hash>` makes repeat opens instant |

### Documents departed from
none

### Choices for Thomas
| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Behavior when target router lacks `ze-cli` | (a) Fail closed with 3-part `opererr` naming `ze ssh` (Recommended); (b) Silent PTY fallback | Approved (`"lgtm"` on D-3) |
| C-2 | Schema sync & local cache on version mismatch | (a) Hash check in `hello` + `$XDG_CACHE_HOME/ze/schemas/<hash>` cache (Recommended); (b) Fetch on every connect | Approved (`"lgtm"` on D-2) |
| C-3 | Live stored `ze config edit` | (a) Switch live stored `ze config edit` to `ze-cli` local rendering too (Recommended); (b) Keep on PTY | Approved (`"lgtm"` on D-4) |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- extract `EditorBackend` interface from `*Editor` / `Model`, add `RemoteModelSession` skeleton in `internal/component/cli`, add `ExecInteractiveCommandOnClient` / `RegisterAIRelay` integration helper in `internal/component/cli/sshclient`, cut over `runInteractiveSession` (`internal/component/cli/client/main.go`) and `runStoredEditor` (`internal/component/config/cli/cmd_edit.go`) via shared local-render session runner, and wire fail-closed `ErrCLISubsystemUnsupported` check.
   - Tests: `TestRemoteInteractiveAuthenticatesOnce`, `TestStoredConfigEditUsesLocalRender`
   - Verify: Legacy unsupported-router test passes fail-closed check immediately; upgraded test reaches local `cli.Model` stub.
2. **Phase: Schema Cache & Offline-First Completer (`internal/component/cli`)** -- implement `$XDG_CACHE_HOME/ze/schemas/<hash>.json.gz` atomic cache + `remoteCompleter`.
   - Tests: `TestSchemaCacheHitMissAndCorruptFallback`, `TestRemoteCompleterZeroRoundTripStatic`
   - Verify: Tests fail -> implement -> pass.
3. **Phase: Shadow-Tree `EditorBackend` (`internal/component/cli`)** -- implement `remoteEditorBackend` applying `tree-delta` patches, generation-mismatch `config.tree` resync, secret masking boundaries, and confirmation prompts (`needs-confirm`).
   - Tests: `TestRemoteEditorShadowTreeAndResync`
   - Verify: Tests fail -> implement -> pass.
4. **Phase: Delta View Factories, `tea.Exec`, & `.ci` End-to-End Verification** -- implement `dashboard`/`ping`/`traceroute`/`monitor`/`confirm`/`ai` local delta views, wire `tea.Exec` secondary channel (`TestRemoteInteractiveContainerExecSharesClient`), update `docs/guide/*` + `features/*` if in scope of docs phase, and author + verify `test/ui/ze-cli-local-render.ci` via `/ze-test`.
   - Tests: `TestRemoteViewsApplyDeltasAndConfirmTicks`, `TestRemoteInteractiveContainerExecSharesClient`, `test/ui/ze-cli-local-render.ci`
   - Verify: All unit, integration, and `.ci` suites pass in main checkout.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-6 implemented and covered in test runs |
| Zero round-trip UI operations | Resize, viewport scroll, static Tab completion, diff gutter draw, and local countdown ticks issue zero SSH requests |
| Fail-closed downgrade prevention | Neither `ze cli` nor `ze config edit` ever opens a shell PTY when `OpenCLISubsystem` returns `ErrCLISubsystemUnsupported` |
| Single auth session | Interactive session + interactive `tea.Exec` command + `RegisterAIRelay` (`ChannelTypeAIForward`) share the single authenticated `*gossh.Client` |
| Secret & confirm safety | Client displays masked lines when `recoverable-secrets: false`, preserves `CommitOrigin` lockout confirms, and cleans up `/dev/tty` on normal exit or signal |

### Deliverables Checklist
- `go test ./internal/component/cli/... ./internal/component/config/cli/...`
- `./le test ui/ze-cli-local-render`

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail-closed downgrade prevention | Neither `ze cli` nor `ze config edit` falls back to SSH PTY when `OpenCLISubsystem` returns `ErrCLISubsystemUnsupported`; prints 3-part `opererr` naming `ze ssh` |
| Schema cache integrity | Validate decoded JSON bundle hash matches `<hash>.json.gz` filename before trusting cached data; write via temp file + atomic `Rename` |
| Secret masking & TTY cleanup | Candidate text remains masked when `recoverable-secrets: false`; `/dev/tty` raw mode restores cleanly on exit, error, and `tea.Exec` container attach |

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| - | - | No open journal rows claimed by this spec |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Fail closed to `ErrCLISubsystemUnsupported` naming `ze ssh` | Silent SSH PTY fallback | Explicit error avoids hiding degraded mode while pointing straight to `ze ssh` (D-3) |
| Key schema cache under `$XDG_CACHE_HOME/ze/schemas/<hash>` via `hello.schema-hash` | Fetch schema on every connect | Zero extra round trips for matching or previously seen versions (D-2) |
| Reuse `cli.Model` via extracted `EditorBackend` seam + delta view factories | Separate client-only lightweight TUI | Preserves all keybindings, diff gutter, confirm bar, and view plugins cleanly |

## Known Limitations
- HTTPS web UI (`internal/component/web`) keeps HTMX + `.templ` unchanged per D-6.
- Remote `cli.Model` requires a live SSH session; if the SSH connection drops mid-session, unsaved candidate edits remain safely stored in the daemon's editing session directory and can be resumed via `resume session` on reconnect.

## Checklist

### Pre-Spec Verification
- [ ] Metadata table present with valid Status, Priority, Subsystem, Release reason, Depends, Updated
- [ ] `ai/INDEX.md` and design doors read before edits
- [ ] Template format followed: no code snippets, tables used, checkboxes kept `[ ]`
- [ ] Subsystems changed names directories only, never files
- [ ] Current Behavior, Existing Mechanisms, Changed-Wire Census, Data Flow, Wiring Test, ACs, and TDD Plan completed

### Goal Gates
- [ ] AC-1..AC-6 verified in main checkout tests
- [ ] All user stories and wiring tests passing (`test/ui/ze-cli-local-render.ci` green)
- [ ] Integration and Documentation checklists answered with evidence

### TDD & Closure
- [x] Unit, integration, and `.ci` tests written in main checkout (scoped re-run owed after `code-1` fix)
- [x] Append `plan/templates/TEMPLATE-CLOSURE.md` and pass `/ze-review` at closure time

---

## Implementation Summary

### What Was Implemented
- **`EditorBackend` seam & local remote session (`internal/component/cli`)**: Extracted `EditorBackend` (`*Editor` implements) and `RemoteEditorHooks`/`ConfigCompletionProvider` interfaces in `editor_backend.go`, wired into `Model` (`model.go`, `model_commands*.go`, `model_keys.go`, `model_load.go`, `model_mode.go`, `model_render.go`, `model_search.go`, `history.go`) plus `NewRemoteModelSession` (`remote_session.go`).
- **Hash-indexed schema cache & offline-first completion (`internal/component/cli`)**: Implemented `$XDG_CACHE_HOME/ze/schemas/<hash>.json.gz` atomic gzipped JSON bundle cache (`schema_cache.go` with SHA-256 verification and read-only memory fallback) and `RemoteCompleter` (`remote_completer.go`, `remote_completer_config.go`) answering static operational/pipe/YANG/shadow-config completions locally with zero SSH round trips and querying `cmd.complete` only for dynamic runtime items.
- **Shadow candidate tree & `tree-delta` applier (`internal/component/cli`)**: Implemented `RemoteEditorBackend` (`remote_editor.go`) applying daemon `tree-delta` patches, running `config.tree` full resync on generation mismatch or patch failure, preserving server `recoverable-secrets` masking and `needs-confirm` prompts, and forwarding `CommitConfirmed`/`CommitAccept`/`CommitAbort`/`SessionDiscard`/`Resume`.
- **Delta live view factories & AI stream FIFO (`internal/component/cli`, `internal/component/cli/protocol`)**: Implemented local delta-consuming factories for dashboard, ping, traceroute, monitor (`dropped` badge + stats), commit-confirmed 1s countdown tracker, and AI chat (`remote_views.go`, `remote_views_streams.go`), updating `protocol/stream.go` so `StreamKindAI` pushes use event-mode FIFO queues instead of coalesced single-slot replacement.
- **Single-auth shared SSH subsystem & terminal runner (`internal/component/cli/sshclient`, `localclient`, `client`, `internal/component/config/cli`)**: Added `ExecInteractiveCommandOnClient` (`sshclient/client.go`), non-blocking TTY poll reader (`sshclient/tty_poll_*.go`), `OpenCLISubsystem` fail-closed `ErrCLISubsystemUnsupported` integration (`sshclient/subsystem.go`, `sshclient/terminal.go`), `localclient.RunLocalInteractiveSession` (`localclient/local_session.go`), and cut over interactive `ze cli` (`client/main.go`, `client/local_session.go`) and live stored `ze config edit` (`config/cli/cmd_edit.go`), preserving `ze ssh`, plain `ssh`, `ze cli -c`, and `ze config edit -f` / `--backup`.
- **Persistence allowlist & E2E functional test (`internal/le/arch/fspersistence`, `internal/test/fixture`, `test/ui/ze-cli-local-render.ci`)**: Added `internal/component/cli/schema_cache.go` to `fileAllowlist` (`fspersistence.go`) as an operator-local workstation cache outside ZeFS storage, and added `test/ui/ze-cli-local-render.ci` + `ui_fixture_cli_local_render.go`.

### Bugs Found/Fixed
- `code-1` (`internal/component/cli/remote_completer_config.go:configValueCompletions`): When `hello.SchemaMatch` enabled `rc.localCfg` (`useLocalSchema == true`), `rc.localCfg.Complete(nil, ...)` always returned at least a `<type>` `completionHint`, causing an early `len(completions) > 0` return that bypassed `rc.client != nil && rc.configLeafNeedsRemote(path)` (`cmd.complete`) for `ze:reference` and validator-backed leaves. Fixed via `hasConcreteCompletion(localCompletions)` check and covered by new `TestRemoteCompleterConfigReferenceLeafWithLocalSchema` (`internal/component/cli/remote_completer_test.go`).
- Cleanliness cleanup alongside `code-1`: Unexported intra-package-only helpers `History.hydrate`, `History.setLoadError` (`history.go`, `remote_editor.go`), and `remoteConfirmTracker.secondsLeft` (`remote_views_streams.go`, `remote_session.go`, `model_commands.go`, `remote_views_test.go`).
- Earlier during implementation (`Phase 4`): `StreamKindAI` in `internal/component/cli/protocol/stream.go` used coalescing state mode (`StreamModeCoalesce`), dropping intermediate AI streaming chunks; moved `StreamKindAI` to event FIFO (`StreamModeEvent`) and fixed `TestRemoteViewsApplyDeltasAndConfirmTicks` / AI relay assertions (`internal/component/cli/client/remote_terminal_linux_test.go`).

### Documentation Updates
- Updated with exact `<!-- source: ... -->` anchors:
  - `features/cli-commands.md` (`<!-- source: internal/component/cli/remote_session.go -- RemoteModelSession -->`)
  - `features/ssh-ai-assistant.md` (`<!-- source: internal/component/cli/remote_views_streams.go -- runRemoteAIRelay -->` / doc review table for `ze cli` + `ze ssh`)
  - `docs/features/cli-commands.md` (`<!-- source: internal/component/cli/remote_session.go -- RemoteModelSession, NewRemoteModelSession -->`, `<!-- source: internal/component/cli/remote_editor.go -- RemoteEditorBackend -->`)
  - `docs/guide/cli.md` (`<!-- source: internal/component/cli/remote_session.go -- RemoteModelSession, NewRemoteModelSession -->`, `<!-- source: internal/component/cli/remote_editor.go -- RemoteEditorBackend -->`, `<!-- source: internal/component/cli/sshclient/subsystem.go -- OpenCLISubsystem, ErrCLISubsystemUnsupported -->`, `<!-- source: internal/component/cli/localclient/local_session.go -- RunLocalInteractiveSession -->`)
  - `docs/guide/config-editor.md` (`<!-- source: internal/component/cli/remote_editor.go -- RemoteEditorBackend -->`)
  - `docs/guide/ssh-ai-assistant.md` (`<!-- source: internal/component/cli/remote_session.go -- NewRemoteModelSession -->`)
  - `docs/guide/bgp-policy.md`, `docs/guide/operations.md`, `docs/guide/ze-install.md`, `docs/plugin-development/commands.md` (removed stale `runInteractiveSession -> RunInteractive` claims and aligned `ze cli` / `ze ssh` descriptions)
  - `docs/architecture/api/ipc_protocol.md`, `docs/architecture/cli/README.md`, `docs/architecture/cli/command-completion.md`, `docs/architecture/api/process-protocol.md` (via `hunks-doc-process-protocol.patch`), `docs/architecture/ai-assistant.md` (via `hunks-doc-ai-assistant.patch`) — architecture docs for `EditorBackend`, `localclient`, `RemoteCompleter`, `RemoteEditorBackend`, `SchemaCache`, `StreamKindAI` event mode, `ExecInteractiveCommandOnClient`, and local-render AI relay handshake alongside `ze ssh`
  - `docs/guide/command-reference.md` and `docs/architecture/api/commands.md` (already updated in HEAD / checked against Child 2 and moved to `checked:` in `website/changes/fragments/cli-local-render-2-local-client.md`)
- `./le doc check all`: Re-run by main thread after Run 3 edits — 0 Child 2 source-anchor or consistency errors (remaining issues belong strictly to unrelated foreign `catalog.go`, foreign `internal/component/ai/seam.go` chat anchors at `docs/guide/ssh-ai-assistant.md`, and `l2tp`/`interop` anchors).
- Public pages (`### Public Pages` & `website/changes/fragments/cli-local-render-2-local-client.md`):
  - `features/cli-commands.md` (`Page: docs/features/cli-commands.md`, `Docs: docs/features/cli-commands.md, docs/guide/cli.md`) — all updated in Child 2.
  - `features/ssh-ai-assistant.md`, `docs/guide/ssh-ai-assistant.md`, `docs/guide/config-editor.md`, `docs/guide/bgp-policy.md`, `docs/guide/operations.md`, `docs/guide/ze-install.md`, `docs/plugin-development/commands.md` — all updated in Child 2 and listed in fragment `pages:`.
  - `website/compare/nos/management.md` (cites `internal/component/config/cli/cmd_edit.go` via `website/data/comparisons/nos.json`), `docs/guide/command-reference.md`, and `docs/architecture/api/commands.md` — verified accurate against Child 2 and recorded under `checked:` in `website/changes/fragments/cli-local-render-2-local-client.md`.
  - `./le doc pages list`: Owed in main thread before Commit A to confirm `wiki=` sync list (sandbox blocks `../wiki/.git`).

### Deviations from Plan
- **New package `internal/component/cli/localclient`:** Factored the shared local-render SSH terminal session runner out of `internal/component/cli/client` into `internal/component/cli/localclient` so both `internal/component/cli/client` (`ze cli`) and `internal/component/config/cli` (`ze config edit`) call it without introducing a `client <-> config/cli` import cycle.
- **Event-mode FIFO for `StreamKindAI` (`internal/component/cli/protocol/stream.go`):** Switched `StreamKindAI` from coalescing single-slot delivery to event-mode FIFO delivery so multi-chunk AI responses cannot overwrite earlier chunks.
- **File split `remote_views.go` + `remote_views_streams.go`:** Split remote view factories (`remote_views.go`) from stream trackers/AI/confirm/monitor consumers (`remote_views_streams.go`) to stay well under the 1000-line file rule.
- **Persistence allowlist (`internal/le/arch/fspersistence/fspersistence.go`):** Added `internal/component/cli/schema_cache.go` to `fileAllowlist` because `$XDG_CACHE_HOME/ze/schemas/<hash>.json.gz` is an operator workstation cache, not daemon ZeFS storage.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | First `RemoteCompleter.configValueCompletions` returned early whenever `rc.localCfg.Complete(nil, ...)` returned any slice (`len > 0`) | `Completer.Complete(nil, ...)` always yields a `<type>` `completionHint` for `ze:reference` or `CompleteFn` leaves when `tree == nil`, starving `cmd.complete` whenever `useLocalSchema` is true | Run 1 `/ze-review` diff audit (`code-1`) | Guarded early return with `hasConcreteCompletion(localCompletions)` and added `TestRemoteCompleterConfigReferenceLeafWithLocalSchema` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Extract `EditorBackend` seam from `*Editor` and `Model` | Done | `internal/component/cli/editor_backend.go:EditorBackend`, `internal/component/cli/model.go` | Shared across attached, offline `-f`, and remote `ze-cli` modes |
| Local `cli.Model` rendering for interactive `ze cli` over `ze-cli` | Done | `internal/component/cli/client/main.go:runInteractiveSession`, `internal/component/cli/localclient/local_session.go:RunLocalInteractiveSession` | Zero SSH RTT for typing, resize, scroll, gutter, static completion, ticks |
| Local `cli.Model` rendering for live stored `ze config edit` (`mode: edit`) | Done | `internal/component/config/cli/cmd_edit.go:runStoredEditor`, `internal/component/cli/localclient/local_session.go:RunLocalInteractiveSession` | Preserves `-f` and `--backup` offline rendering |
| Hash-indexed client schema cache (`$XDG_CACHE_HOME/ze/schemas/<hash>.json.gz`) | Done | `internal/component/cli/schema_cache.go:SchemaCache.Load`, `SchemaCache.Save` | Verifies SHA-256 hex digest, caps decompression to `MaxDecompressedBytes`, atomic `Rename`, memory fallback |
| Offline-first static Tab completion + dynamic `cmd.complete` fallback | Done (fixed `code-1`) | `internal/component/cli/remote_completer.go`, `internal/component/cli/remote_completer_config.go:configValueCompletions` | Verified passing post-Run-3 in `cli` unit suite (`3.450s`) |
| Shadow `*Editor` applying `tree-delta` & `config.tree` resync | Done | `internal/component/cli/remote_editor.go:RemoteEditorBackend` | Enforces daemon `recoverable-secrets` masking & `needs-confirm` prompts |
| Delta view factories (`dashboard`, `ping`, `traceroute`, `monitor`, `confirm`, `ai`) | Done | `internal/component/cli/remote_views.go`, `internal/component/cli/remote_views_streams.go` | Unpacked deltas + 1s local confirm countdown + AI FIFO events |
| Interactive container shell via secondary channel without re-auth | Done | `internal/component/cli/sshclient/client.go:ExecInteractiveCommandOnClient`, `internal/component/cli/model_interactive.go:SetInteractiveRunner` | Reuses single authenticated `*gossh.Client` |
| Fail-closed `ErrCLISubsystemUnsupported` naming `ze ssh` (no PTY downgrade) | Done | `internal/component/cli/sshclient/subsystem.go:OpenCLISubsystem`, `internal/component/cli/localclient/local_session.go` | Exits cleanly before starting Bubble Tea |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestRemoteInteractiveAuthenticatesOnce` (`6.506s`), `TestSchemaCacheHitMissAndCorruptFallback`, `TestRemoteCompleterZeroRoundTripStatic`, `TestRemoteCompleterConfigReferenceLeafWithLocalSchema` (`3.450s`), `test/ui/ze-cli-local-render.ci` (`7.9s`) | Verified post-Run-3 |
| AC-2 | Done | `TestStoredConfigEditUsesLocalRender`, `TestRemoteEditorShadowTreeAndResync`, `test/ui/ze-cli-local-render.ci` | Secret masking & lockout confirms verified |
| AC-3 | Done | `TestRemoteViewsApplyDeltasAndConfirmTicks`, `test/ui/ze-cli-local-render.ci` | Verified dashboard, monitor `dropped`, and confirm ticks |
| AC-4 | Done | `TestRemoteInteractiveContainerExecSharesClient`, `TestWaitTTYReadableOrStop` | Verified single SSH auth + secondary PTY channel attach/resume |
| AC-5 | Done | `TestRemoteInteractiveLegacyRouterFailsClosed`, `TestStoredConfigEditUsesLocalRender`, `test/ui/ze-cli-local-render.ci` | Fail-closed 3-part `opererr` naming `ze ssh` |
| AC-6 | Done | `TestRemoteInteractiveAuthenticatesOnce` (AI relay + `StreamKindAI` FIFO), `internal/component/cli/protocol` tests | Verified `ChannelTypeAIForward` + `ai` stream FIFO |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestSchemaCacheHitMissAndCorruptFallback` | Done | `internal/component/cli/schema_cache_test.go` | Verified post-Run-3 (`3.450s`, `job-unit-pkg-bc9150b1.log`) |
| `TestRemoteEditorShadowTreeAndResync` | Done | `internal/component/cli/remote_editor_test.go` | Verified post-Run-3 (`3.450s`, `job-unit-pkg-bc9150b1.log`) |
| `TestRemoteCompleterZeroRoundTripStatic` + `TestRemoteCompleterConfigReferenceLeafWithLocalSchema` | Done | `internal/component/cli/remote_completer_test.go` | `TestRemoteCompleterConfigReferenceLeafWithLocalSchema` covers `code-1`; verified post-Run-3 (`3.450s`, `job-unit-pkg-bc9150b1.log`) |
| `TestRemoteViewsApplyDeltasAndConfirmTicks` | Done | `internal/component/cli/remote_views_test.go` | Verified post-Run-3 (`3.450s`, `job-unit-pkg-bc9150b1.log`) |
| `TestRemoteInteractiveAuthenticatesOnce` & `TestRemoteInteractiveContainerExecSharesClient` | Done | `internal/component/cli/client/remote_terminal_linux_test.go`, `internal/component/cli/client/remote_terminal_test.go` | Verified post-Run-3 (`6.506s`, `job-unit-pkg-09aa66e3.log`) |
| `TestStoredConfigEditUsesLocalRender` | Done | `internal/component/config/cli/edit_remote_test.go` | Verified post-Run-3 (`3.684s`, `job-unit-pkg-2bdac4b6.log`) |
| `ze-cli-local-render` | Done | `test/ui/ze-cli-local-render.ci`, `internal/test/fixture/ui_fixture_cli_local_render.go` | Promoted `.ci` PASS (`7.9s`) + 80/80 stress-repro PASS (`burners=32 parallel=8`) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/cli/{editor_backend,schema_cache,remote_completer,remote_completer_config,remote_editor,remote_session,remote_views,remote_views_streams}.go` + tests | Done | Split `remote_views_streams.go` under 1000-line rule |
| `internal/component/cli/localclient/local_session.go`, `internal/component/cli/client/{main,local_session}.go` | Done | Factored `localclient` to avoid package cycle |
| `internal/component/cli/sshclient/{client,subsystem,terminal,tty_poll_bsd,tty_poll_linux,tty_poll_test}.go` | Done | Cross-platform TTY polling + `ExecInteractiveCommandOnClient` |
| `internal/component/cli/protocol/{client,stream}.go` | Done | `StreamKindAI` event FIFO |
| `internal/component/config/cli/{cmd_edit,edit_remote_test}.go` | Done | Live stored `ze config edit` over `ze-cli` |
| `internal/le/arch/fspersistence/fspersistence.go` | Done | Added `schema_cache.go` allowlist entry |
| `internal/test/fixture/{register_cli_local_render,ui_fixture_cli_local_render}.go`, `test/ui/ze-cli-local-render.ci` | Done | Fixture & end-to-end UI scenario |

### Audit Summary
- **Total items:** 26 (9 requirements, 6 ACs, 7 test groups, 7 file groups — counted uniformly above)
- **Done:** All implemented, linted (`0 issues` in Child 2 files across `cli/...` and `cmd_edit.go`/`edit_remote_test.go`), and verified post-Step-A; independent `ze-read` `Run 5` returned `CLEAN` (`c200e596`)
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 4 architectural/layout adjustments logged under Deviations (`localclient`, `StreamKindAI`, `remote_views_streams.go`, `fspersistence.go`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Local `cli.Model` renders interactive `ze cli` over `ze-cli` with single SSH auth & zero RTT UI | Functional unit + netns `.ci` | `TestRemoteInteractiveAuthenticatesOnce` & `TestLocalRenderInteractiveAuthenticatesOnce` (`6.506s`, `job-unit-pkg-09aa66e3.log`), `TestRemoteModelSessionPhase1Wiring` (`2.220s`, `job-unit-pkg-1b3f641f.log`), `./le --name cli-local-render test ui --pattern ze-cli-local-render` PASS (`7.9s`), stress-repro 80/80 PASS (`burners=32 parallel=8`) |
| Live stored `ze config edit` renders via `ze-cli` (`mode: edit`) while `-f` stays offline | Integration test + `.ci` | `TestStoredConfigEditUsesLocalRender` post-Step-A PASS (`4.454s`, `job-unit-pkg-2bdac4b6.log`), `test/ui/ze-cli-local-render.ci` PASS (`7.9s`) |
| Legacy routers without `ze-cli` fail closed with 3-part `opererr` naming `ze ssh` | Unit/integration + `.ci` | `TestRemoteInteractiveLegacyRouterFailsClosed` (`6.506s`), `TestStoredConfigEditUsesLocalRender` (`4.454s`), `test/ui/ze-cli-local-render.ci` (`7.9s`) |
| Static completion/schema cache & delta views/confirm countdowns work with minimal RPCs | Unit tests (post-Run-3 & post-Step-A) | `TestRemoteCompleterZeroRoundTripStatic` & `TestRemoteCompleterConfigReferenceLeafWithLocalSchema` (`2.220s`, `job-unit-pkg-1b3f641f.log`); `TestSchemaCacheHitMissAndCorruptFallback`, `TestRemoteEditorShadowTreeAndResync`, `TestRemoteViewsApplyDeltasAndConfirmTicks` (`3.450s`, `job-unit-pkg-bc9150b1.log`) |
| Interactive container shell shares `*gossh.Client` cleanly via `tea.Exec` | SSH loopback integration test | `TestRemoteInteractiveContainerExecSharesClient` PASS (`6.506s`, `job-unit-pkg-09aa66e3.log`), `TestWaitTTYReadableOrStop` (`sshclient` pkg `3.809s`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | All agreed Child 2 scope implemented; subsequent `ze ssh` / server PTY retirement belongs to later child specs | `spec-cli-local-render-0-umbrella` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/cli-local-render-2-local-client-75e56d92-f982-4768-9def-e8a4020718d8.md` (`65 files, verdict=clean`) |
| `./le spec review check` | PASS (`65 files, verdict=clean`) |
| Rounds | 5 (Run 1 fixed `code-1`; Run 2 `3d3ae379` fixed `code-2`/`code-3`; Run 3 `9af19277` fixed `code-4`/`code-5`; Run 4 `55bd62fe` CLEAN; Run 5 `c200e596` CLEAN: `0 BLOCKER, 0 ISSUE` after Commit A doctor-coverage & error-inventory fixes) |
| Reviewer lenses used | logic+wiring, security+edge-cases, design-documents, ze-go-style, spec-completeness |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| `code-1` | ISSUE | `RemoteCompleter.configValueCompletions` short-circuited on `len(rc.localCfg.Complete(...)) > 0`, which returns a `<type>` `completionHint` for `ze:reference`/`CompleteFn` leaves when `tree == nil`, preventing fallback to `cmd.complete` whenever `rc.localCfg != nil` | `internal/component/cli/remote_completer_config.go:configValueCompletions` | Guarded early return with `hasConcreteCompletion(localCompletions)` and added `TestRemoteCompleterConfigReferenceLeafWithLocalSchema` in `internal/component/cli/remote_completer_test.go` |
| `code-2` | BLOCKER | Dead unwired exported wrappers (`NewRemoteDashboardFactory`, `NewRemotePingFactory`, `NewRemoteTracerouteFactory`, `NewRemoteMonitorFactory`, `NewRemoteAIFactory`, `NewRemoteAIChatFactory`) and 4 uncalled `RemoteEditorHooks` / `RemoteEditorBackend` methods (`SyncTree`, `Generation`, `DiffGutter`, `AdoptableSessions`) | `internal/component/cli/remote_views.go`, `remote_views_streams.go`, `editor_backend.go`, `remote_editor.go`, `docs/architecture/cli/README.md` | Deleted the 6 `NewRemote*Factory` wrappers, removed the 4 uncalled interface/struct methods (retaining `syncTreeLocked`), and updated `docs/architecture/cli/README.md` source anchors to `newTracked*Factory` |
| `code-3` | ISSUE | Intra-package-only exported symbols `RemoteEditorBackend.SetConfirmTracker`, `Model.HydrateRemoteHistory`, and `sshclient.OpenCLISubsystemOnClient` | `internal/component/cli/remote_editor.go`, `remote_session.go`, `internal/component/cli/sshclient/subsystem.go` | Unexported to `setConfirmTracker`, `hydrateRemoteHistory`, and `openCLISubsystemOnClient` and updated callers |
| `code-4` | BLOCKER | Unwired dead methods `RemoteEditorHooks`/`RemoteEditorBackend.AwaitingConfirm`, `ConfigCompletionProvider`/`RemoteCompleter.GhostTextConfig`, and `SchemaCache.Dir` | `internal/component/cli/editor_backend.go`, `remote_editor.go`, `remote_editor_test.go`, `remote_completer_config.go`, `schema_cache.go` | Removed all 3 uncalled methods (`AwaitingConfirm`, `GhostTextConfig`, `Dir`) and updated `remote_editor_test.go` assertions to verify `hooks.ConfirmPrompt()` |
| `code-5` | ISSUE | `docs/architecture/ai-assistant.md` still depicted `ze cli` connecting via remote SSH PTY and `Setenv` `ZE_AI_*` instead of local `cli.Model` over `ze-cli` alongside `ze ssh` PTY | `docs/architecture/ai-assistant.md` | Updated diagram and handshake step 1 with `localclient.RunLocalInteractiveSession`, `HelloRequest.AIEnabled`, `StreamKindAI`, `ze ssh` `Setenv` separation, and exact `<!-- source: ... -->` anchors (isolated as `hunks-doc-ai-assistant.patch`) |

### Run 1
- **Verdict:** 0 BLOCKER, 1 ISSUE (`code-1`), 1 NOTE (`./le repo check` flagged 3 intra-package-only exports `History.Hydrate`, `History.SetLoadError`, `remoteConfirmTracker.SecondsLeft`; foreign-session edits in shared tree ignored).
- **Lenses & style pass:** Checked logic+wiring, security+edge-cases (fail-closed `ErrCLISubsystemUnsupported`, SHA-256 hex digest + `MaxDecompressedBytes` bounded gzip read + atomic `0600` temp-file rename in `schema_cache.go`, server-authoritative masking and `needs-confirm`), all 20 `## Design documents` cited sections, `/ze-review-spec` AC/file/test completeness, and all 7 `docs/contributing/ze-go-style.md` questions (0 `panic` reachable from network/SSH/delta inputs, wrapped `opererr` / `%w` errors, `textbuf.Buffer` formatting, lock safety).
- **Automated light checks:** `./le test weakened check` found 0 weakened tests in Child 2 files (13 unrelated foreign findings ignored). `./le repo check` found 0 Child 2 doc/CLI-handler errors; remaining `cli` exported symbols (`EditorBackend`, `RemoteCompleter`, `RemoteEditorBackend`, `SchemaCache`, `NewRemoteModelSession`, `NewRemote*Factory`, etc.) are referenced by cross-package callers (`localclient`, tests) or doc anchors.

### Fixes applied (Run 1)
- Fixed `code-1` in `internal/component/cli/remote_completer_config.go` (`configValueCompletions`, `hasConcreteCompletion`) and added regression test `TestRemoteCompleterConfigReferenceLeafWithLocalSchema` in `internal/component/cli/remote_completer_test.go`.
- Unexported intra-package helpers `History.hydrate`/`History.setLoadError` (`internal/component/cli/history.go`, `remote_editor.go`) and `remoteConfirmTracker.secondsLeft` (`internal/component/cli/remote_views_streams.go`, `remote_session.go`, `model_commands.go`, `remote_views_test.go`).
- `./le go style check path` passed on all 8 edited `.go` files.

### Run 2
- **Reviewer:** Independent `ze-read` session `3d3ae379`.
- **Resolutions:** `code-1` verified resolved (`0` open from Run 1).
- **New findings:** `code-2` BLOCKER (unwired dead exported `NewRemote*Factory` wrappers + uncalled `SyncTree`/`Generation`/`DiffGutter`/`AdoptableSessions` on `RemoteEditorHooks`/`RemoteEditorBackend`), `code-3` ISSUE (intra-package-only exports `SetConfirmTracker`, `HydrateRemoteHistory`, `OpenCLISubsystemOnClient`) -> **Verdict: NEEDS FIX**.

### Fixes applied (Run 2)
- Fixed `code-2`: deleted `NewRemoteDashboardFactory`, `NewRemotePingFactory`, `NewRemoteTracerouteFactory`, `NewRemoteMonitorFactory` (`internal/component/cli/remote_views.go`) and `NewRemoteAIFactory`, `NewRemoteAIChatFactory` (`internal/component/cli/remote_views_streams.go`); removed `SyncTree`, `Generation`, `DiffGutter`, `AdoptableSessions` from `RemoteEditorHooks` (`internal/component/cli/editor_backend.go`) and `RemoteEditorBackend` (`internal/component/cli/remote_editor.go`) while retaining `syncTreeLocked`; updated `docs/architecture/cli/README.md` source anchors to `newTrackedDashboardFactory, newTrackedPingFactory, newTrackedTracerouteFactory, newTrackedMonitorFactory` and `newTrackedAIFactory, newTrackedAIChatFactory, newRemoteConfirmTracker`.
- Fixed `code-3`: unexported `setConfirmTracker` (`remote_editor.go`, `remote_session.go`), `hydrateRemoteHistory` (`remote_editor.go`, `remote_session.go`), and `openCLISubsystemOnClient` (`internal/component/cli/sshclient/subsystem.go`).
- Verified `./le go style check path` (`go style: OK`) on all 6 edited `.go` files and re-ran `./le repo check` over `cli`/`sshclient`/`docs/architecture/cli`.

### Run 3
- **Reviewer:** Independent `ze-read` session `9af19277`.
- **Resolutions:** `code-1`, `code-2`, and `code-3` verified resolved (`0` open from Runs 1–2).
- **New findings:** `code-4` BLOCKER (unwired dead methods `RemoteEditorHooks`/`RemoteEditorBackend.AwaitingConfirm`, `ConfigCompletionProvider`/`RemoteCompleter.GhostTextConfig`, and `SchemaCache.Dir`), `code-5` ISSUE (`docs/architecture/ai-assistant.md` still described `ze cli` as remote SSH PTY + `Setenv` `ZE_AI_*` instead of local `cli.Model` over `ze-cli` alongside `ze ssh` PTY) -> **Verdict: NEEDS FIX**.

### Fixes applied (Run 3)
- Fixed `code-4`: removed `AwaitingConfirm` from `RemoteEditorHooks` (`internal/component/cli/editor_backend.go`) and `RemoteEditorBackend` (`internal/component/cli/remote_editor.go`), updating `internal/component/cli/remote_editor_test.go` to assert `assert.Empty(t, hooks.ConfirmPrompt())`; removed `GhostTextConfig` from `ConfigCompletionProvider` (`editor_backend.go`) and `RemoteCompleter` (`remote_completer_config.go`); removed `Dir()` from `SchemaCache` (`schema_cache.go`). Verified zero field changes on `Model` (`TestModelHasNoPerFeatureViewField` / `knownModelFields` unchanged).
- Fixed `code-5`: updated `docs/architecture/ai-assistant.md` diagram and handshake step 1 with `localclient.RunLocalInteractiveSession`, `HelloRequest.AIEnabled`, `StreamKindAI`, `ze ssh` `Setenv` separation, and exact `<!-- source: ... -->` anchors; isolated Child 2 hunks cleanly into `tmp/session/2026-12-30-104317/scratch/hunks-doc-ai-assistant.patch` (excluding unrelated foreign hunk in `docs/architecture/ai-assistant.md`). `docs/architecture/ai-assistant.md` is not published in `docsmanifest.go`, so `website/changes/fragments/cli-local-render-2-local-client.md` `pages:` keeps only the 10 published pages.
- Verified `./le go style check path` (`go style: OK`) on all 5 edited `.go` files and re-ran `./le repo check`.

### Run 4
- **Reviewer:** Independent `ze-read` session `55bd62fe`.
- **Resolutions:** `code-4` and `code-5` independently verified resolved (`0` open from Runs 1–3; `code-1`–`code-5` all resolved).
- **Verdict:** **CLEAN** (`0 BLOCKER, 0 ISSUE`).
- **NOTE (non-blocking):** `RemoteEditorBackend.awaitingConfirm`, `RemoteEditorBackend.canEdit`, and `RemoteModelSession.ctx` are written and never read (`./le go lint run scope "./internal/component/cli/..."` subsequently passed with `0 issues` on both default and `GOOS=linux, integration` passes, so no Run 5 code change is required).

### Run 5
- **Reviewer:** Independent `ze-read` session `c200e596`.
- **Verdict:** **CLEAN** (`0 BLOCKER, 0 ISSUE`).
- **Verified post-Run-4 Commit A gate fixes:** Verified `remote_completer.go` (`NewRemoteCompleter` returning `(*RemoteCompleter, error)` via `opererr.Wrap(..., "ze ssh")`), `remote_session.go` (`cleanupRemoteSessionInit`), `remote_completer_test.go` caller update, `cmd_edit.go` (`runStoredEditor` wrapping non-`opererr` errors via `opererr.Wrap(..., "ze doctor")` + `textbuf.Buffer.StdErr()`), and regenerated `hunks-cmd_edit.patch`; confirmed `docs/guide/command-reference.md` + `docs/architecture/api/commands.md` (`74d081b883`) and `docs/architecture/api/process-protocol.md` (`d55662dc60`/`a608e6ceb3`) already in `HEAD`, and confirmed `code-1`–`code-5` remain resolved.

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| All 24 new untracked Child 2 Go/fixture/`.ci`/fragment files + spec file | Yes | `ls -la` confirmed all 23 new Go/fixture/`.ci`/spec files plus `website/changes/fragments/cli-local-render-2-local-client.md` (`1324`+ bytes) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Local `ze cli` over `ze-cli` single auth, schema cache, zero-RTT UI/completion | Post-Step-A `cli` unit run PASS (`2.220s`, `job-unit-pkg-1b3f641f.log`: `TestRemoteCompleterConfigReferenceLeafWithLocalSchema`, `TestRemoteCompleterZeroRoundTripStatic`, `TestRemoteModelSessionPhase1Wiring`); prior post-Run-3 `cli` run PASS (`3.450s`, `job-unit-pkg-bc9150b1.log`: `TestSchemaCacheHitMissAndCorruptFallback`, `TestModelHasNoPerFeatureViewField`); `cli/client` PASS (`6.506s`, `job-unit-pkg-09aa66e3.log`); `ze-cli-local-render.ci` PASS (`7.9s`, stress 80/80 PASS) |
| AC-2 | Live stored `ze config edit` over `ze-cli` (`mode: edit`) preserving `-f` & secret masking | Post-Step-A `TestStoredConfigEditUsesLocalRender` PASS (`4.454s`, `job-unit-pkg-2bdac4b6.log`); `TestRemoteEditorShadowTreeAndResync` PASS (`3.450s`, `job-unit-pkg-bc9150b1.log`); `./le go lint run scope "./internal/component/config/cli/..."` 0 issues in `cmd_edit.go` and `edit_remote_test.go` (3 unrelated foreign issues untouched); `ze-cli-local-render.ci` PASS (`7.9s`) |
| AC-3 | Delta live view factories + confirm countdown ticks + `dropped` badges | `TestRemoteViewsApplyDeltasAndConfirmTicks` PASS (`3.450s`, `job-unit-pkg-bc9150b1.log`); `ze-cli-local-render.ci` PASS (`7.9s`) |
| AC-4 | Interactive shell over secondary SSH channel without re-auth | `TestRemoteInteractiveContainerExecSharesClient` PASS (`6.506s`, `job-unit-pkg-09aa66e3.log`); `sshclient` pkg PASS (`3.809s`) |
| AC-5 | Fail-closed `ErrCLISubsystemUnsupported` naming `ze ssh` before Bubble Tea | `TestRemoteInteractiveLegacyRouterFailsClosed` (`6.506s`), post-Step-A `TestStoredConfigEditUsesLocalRender` (`4.454s`), `ze-cli-local-render.ci` (`7.9s`) |
| AC-6 | `RegisterAIRelay` + `StreamKindAI` FIFO local rendering | `internal/component/cli/protocol` pkg PASS (`2.0s`); `cli/client` PASS (`6.506s`); `fspersistence` pkg PASS (`127.718s`); post-Step-A `./le go lint run scope "./internal/component/cli/..."` `0 issues` (default + `GOOS=linux, integration`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze cli --remote ...` -> `runInteractiveSession` -> `localclient.RunLocalInteractiveSession` -> `OpenCLISubsystem` -> local `cli.Model` | `test/ui/ze-cli-local-render.ci` (`internal/test/fixture/ui_fixture_cli_local_render.go`) | Yes: PASS (`7.9s`), 80/80 stress-repro PASS (`burners=32 parallel=8`) |
| `ze config edit` (live stored) -> `runStoredEditor` -> `localclient.RunLocalInteractiveSession` (`mode: edit`) | `test/ui/ze-cli-local-render.ci`, `edit_remote_test.go` | Yes: `TestStoredConfigEditUsesLocalRender` PASS (`3.684s`) + `.ci` PASS (`7.9s`) |
| `ze ssh` server PTY continuity (`RunInteractiveWithAI`) | `test/ui/ze-cli-local-render.ci`, `test/ui/ssh-login-mode.ci` | Yes: `ze-cli-local-render` PASS (`7.9s`), `ssh-login-mode` PASS (`9.5s`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestRemoteInteractiveContainerExecSharesClient` (`6.506s`) & `sshclient` pkg (`3.809s`) prove clean TTY release/resume across `tea.Exec` |
| A-2 | confirmed | `TestSchemaCacheHitMissAndCorruptFallback` (`3.450s`, `job-unit-pkg-bc9150b1.log`) & `schema_cache.go` prove `hello.schema-hash` hit/miss verification |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Features & user guides (`features/cli-commands.md`, `features/ssh-ai-assistant.md`, `docs/features/cli-commands.md`, `docs/guide/{cli,config-editor,ssh-ai-assistant,bgp-policy,operations,ze-install}.md`, `docs/plugin-development/commands.md`) | `rg` across updated docs + `./le doc check all` (0 Child 2 anchor/consistency errors; remaining errors strictly unrelated foreign `catalog.go`, `seam.go`, `l2tp`/`interop` anchors) | Yes |
| Architecture, command-reference & comparison (`docs/architecture/{api/ipc_protocol,api/process-protocol,cli/README,cli/command-completion,ai-assistant}.md`, `docs/guide/command-reference.md`, `docs/architecture/api/commands.md`, `website/compare/nos/management.md`) | Verified `website/data/comparisons/nos.json` (`SSH CLI access`), `docs/guide/command-reference.md`, and `docs/architecture/api/commands.md` against Child 2 and listed in fragment `checked:`; `docs/architecture/ai-assistant.md` updated for `ze-cli` vs `ze ssh` AI handshake | Yes |
