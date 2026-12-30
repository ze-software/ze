# Spec: cli-local-render-1 -- `ze ssh`, `ze-cli` SSH subsystem, and delta protocol

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P2 |
| Subsystem | config-cli |
| Release reason | Introduces `ze ssh` as the preserved server-hosted PTY client and adds the `ze-cli` SSH subsystem, bounded `#<id>`/`!<sid>` wire protocol, and transport-agnostic daemon delta engine needed before switching `ze cli` to local rendering. |
| RFC gaps | - |
| Depends | - |
| Phase | 4/4 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-30 |

## Task

Separate the existing SSH PTY interactive path into `ze ssh` (matching `ze cli`
connection and AI flags), add a long-lived session subsystem hook to the SSH
server (`RegisterSessionSubsystem`), implement the bounded `#<id>` / `!<sid>`
`ze-cli` wire protocol and transport-agnostic daemon session/delta engine under
`internal/component/cli/protocol`, and wire the `ze-cli` subsystem into the
hub SSH server (`cmd/ze/hub`) alongside the client subsystem opener
(`sshclient.OpenCLISubsystem`). Interactive `ze cli` and `ze config edit` are
NOT switched yet in this child (that happens in Child 2); shipping this child
first ensures `ze ssh` works and upgraded routers speak `ze-cli`.

### Core design choices

1. **`ze ssh` preserves server-hosted PTY interaction.** `ze ssh` is a new root
   command (`ze ssh --remote ...`) registered via
   `registry.MustRegisterRootHandler("ssh", ...)` and
   `registry.RegisterCommandFlags("ssh", ...)` in `internal/component/cli/client/register.go`,
   exposing the same connection and AI flags as `ze cli` (`--remote`/`--host`,
   `--user`/`-u`, `--ai-profile`, `--no-ai`, `--ai-endpoint`, `--ai-model`) and
   invoking `sshclient.RunInteractiveWithAI(creds, "", true, aiCfg)` over a
   standard SSH shell PTY.
2. **Long-lived session subsystems are distinct from 45-second RPC subsystems.**
   `internal/component/ssh/subsystem.go` adds `RegisterSessionSubsystem(name,
   SessionSubsystemHandler)` which does NOT impose the 45-second
   `subsystemTimeout` used by `ze-config-upload`, passes full session
   identity and network metadata (`SessionSubsystemContext`: username,
   authorizer, remote address, local bound address, login origin, confirm
   support, server pointer, SSH session `context.Context`, and raw
   `io.ReadWriteCloser`), and tracks active sessions in `Server.modelSessions`
   so `Server.Stop` drains them before storage closes.
3. **Correlated `#<id>` / `!<sid>` protocol in `internal/component/cli/protocol`.**
   Messages reuse the `#<id>` request/response grammar of
   `docs/architecture/api/ipc_protocol.md` (`pkg/plugin/rpc/message.go`) and
   add a session-scoped server push prefix `!<sid>`:
   - Client requests: `#<id> <method> [<json>]`
   - Server responses: `#<id> ok [<json>]` or `#<id> error [<json>]`
   - Server pushes (new extension for streamed deltas): `!<sid> <event> [<json>]`
   - Optional gzip-compressed snapshot envelope (`{"encoding":"gzip+base64","data":"..."}`)
     for bulk schema bundles and initial candidate config snapshots when
     payloads reach or exceed 1024 bytes, capped at 4 MiB wire length and 4 MiB
     decompressed length (`io.LimitReader`) so gzip bombs fail closed before
     large allocations occur.
4. **Transport-agnostic daemon session and delta engine.** All protocol message
   schemas, codec framing, schema-hash computation, candidate-tree delta
   diffing, command execution adaptation, and coalescing push-stream producers
   live in `internal/component/cli/protocol` behind Go interfaces (`Backend`,
   `EditorController`, `StreamOpener`) rather than importing `internal/component/ssh`
   or `internal/component/web`, so future transports can reuse the delta streams
   unchanged.

### Protocol specification (`ze-cli` v1)

| Rule / Frame | Value / Behavior |
|--------------|------------------|
| Line encoding | UTF-8 JSON object suffix on `#<id> <method>`, `#<id> ok`, `#<id> error`, or `!<sid> <event>`, terminated by `\n` |
| Max control request line | 64 KiB (`MaxControlBytes = 65536`) |
| Max response / push frame | 4 MiB (`MaxFrameBytes = 4194304`) |
| Max decompressed payload | 4 MiB (`MaxDecompressedBytes = 4194304`, enforced via `io.LimitReader` + 1) |
| Compression threshold | Payloads >= 1024 bytes when negotiated `gzip: true` use `"encoding":"gzip+base64"` wrapper |
| Max active streams per session | 8 (`MaxActiveStreams = 8`) |
| Push queue bounds | State streams (`dashboard`, `confirm`, `ai`): depth 1 coalesce-latest; event streams (`ping`, `traceroute`, `monitor`): ring buffer of 64 events, dropping oldest and reporting `dropped` counter in the next `!<sid> data` delta |

| Method / Push | Direction | Summary |
|---------------|-----------|---------|
| `hello` | Client -> Server | Negotiates `protocol-version` (1), `mode`, `config`, `schema-hash`, `gzip`, `term-cols`, `term-rows`, `ai-enabled`; returns `user`, `role`, `schema-hash`, `schema-match`, `login-mode`, `login-warnings`, `can-config`, `can-config-edit`, `recoverable-secrets`, `confirm-pending`, `ai-available`, `session-id` |
| `schema.get` | Client -> Server | Returns compact schema bundle (`schema-hash`, command tree descriptors, YANG tree metadata, initial static/reference completions), optionally gzipped |
| `cmd.exec` | Client -> Server | Runs command through daemon dispatcher with authz and history secret masking; returns structured answer data, rendered fallback text, 3-part `opererr` fields, `changed-mode`, and `interactive-command` metadata when interactive PTY is needed |
| `cmd.complete` | Client -> Server | Returns dynamic runtime completion candidates (`live` BGP peers, runtime state) for paths absent from static schema |
| `cmd.history` | Client -> Server | Returns masked persisted `cli.History` entries |
| `config.enter` | Client -> Server | Enters configure mode on daemon `*cli.Editor`; returns `session-id`, `generation`, baseline hash, masked/recoverable candidate lines, validation hints, diff gutter summary, adoptable peer sessions, and pending confirm deadline |
| `config.exec` | Client -> Server | Runs one editor verb (`set`, `delete`, `edit`, `top`, `up`, `insert`, `rename`, `copy`, `deactivate`, `activate`, `commit`, `commit-check`, `validate`, `save`, `discard`, `rollback`, `resume`, `show`, etc.) and returns updated `generation`, output/confirm prompt, and incremental `tree-delta` patches (or `full-resync`) |
| `config.tree` | Client -> Server | Full candidate snapshot resync when generation mismatches or explicit refresh requested |
| `config.exit` | Client -> Server | Leaves configure mode cleanly on daemon session |
| `stream.open` / `stream.close` | Client -> Server | Opens/closes `dashboard`, `ping`, `traceroute`, `monitor`, `confirm`, or `ai` stream after `admitSSHStream` / `admitSSHAILiveView` RBAC and `MaxActiveStreams` enforcement |
| `!<sid> data` / `!<sid> end` | Server -> Client | Pushes compact stream deltas (changed peer rows, probe replies, confirm deadline updates, AI chunks) and explicit end reasons |
| `ping` | Client -> Server | Keepalive round-trip returning server timestamp |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, single command registry, process boundaries
  → Constraint: Register `ze ssh` via `registry.MustRegisterRootHandler` and `registry.RegisterCommandFlags` in `internal/component/cli/client/register.go`, and register `"ze-cli"` via `RegisterSessionSubsystem`; keep core `cmd/ze` free of feature-specific imports.
- [ ] `internal/component/ssh/README.md` - SSH component ownership and server session lifecycle
  → Constraint: Keep `RegisterSubsystem`'s 45s timeout strictly for short RPCs (`ze-config-upload`) and track long-lived `ze-cli` sessions in `Server.modelSessions` for `Server.Stop` drain.
- [ ] `internal/component/cli/README.md` - CLI component ownership and editor abstractions
  → Constraint: Keep `internal/component/cli/protocol` free of Bubble Tea, `ssh`, and `web` imports so daemon delta producers stay transport-agnostic (D-6).
- [ ] `cmd/ze/README.md` - hub daemon wiring boundaries
  → Constraint: Wire `registerCLISubsystem` inside `sshBuildImpl` alongside `registerSSHConfigUpload` so every SSH listener shares the same RBAC, lockout, and audit enforcement.
- [ ] `docs/architecture/api/ipc_protocol.md` - `#<id>` framing family and bounds
  → Decision: Reuse the `#<id> <verb>`, `#<id> ok`, `#<id> error` newline-JSON request/response grammar from `ipc_protocol.md` (adding `!<sid> <event>` server pushes for streaming deltas) with explicit request (64 KiB) and frame/decompression (4 MiB) bounds (D-1).
- [ ] `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` - local-only secret handling and masking
  → Constraint: Secret masking (`recoverableForView`, `History`, `MaskUnreadText`) and credential checks execute exclusively on the daemon.
- [ ] `docs/guide/config-editor.md` - editor session lifecycle, secret masking, and shutdown drain
  → Constraint: Daemon `*cli.Editor` retains candidate ownership, session adoption, ambiguity confirmations, and audit records.
- [ ] `docs/architecture/hub-architecture.md` - hub SSH server lifecycle
  → Constraint: `CommitOrigin` (`SupportsConfirm: true`, `RemoteAddr`, `LocalAddr`) must be stamped from the SSH session inside `RegisterSessionSubsystem`.

**Key insights:**
- `RegisterSessionSubsystem` shares `teaHandler`'s identity/origin/audit/`modelSessions` lifecycle without imposing `ze-config-upload`'s 45s `subsystemTimeout`.
- Keeping delta producers in `internal/component/cli/protocol` behind small Go interfaces allows HTTPS (`internal/component/web`) to stay unchanged now while enabling selective reuse later.

## Current Behavior

**Source files read:**
- [ ] `internal/component/ssh/subsystem.go` - `RegisterSubsystem` wraps subsystem channels in a 45-second `subsystemTimeout` and passes only `plugin.CallerIdentity`
- [ ] `internal/component/ssh/ssh.go` - `Server` tracks interactive Bubble Tea sessions in `modelSessions`, stamps `CommitOrigin`, and drains in `Stop`
- [ ] `internal/component/ssh/session.go` - `parseSessionRequest` reads `ZE_CLI_MODE` and `ZE_CONFIG_NAME` on SSH shell sessions
- [ ] `internal/component/cli/client/register.go` - declares `registry.MustRegisterRootHandler("cli", ...)` and `registry.RegisterCommandFlags("cli", ...)` (`-c`, `--format`, `--user`/`-u`, `--remote`/`--host`, `--ai-profile`, `--no-ai`, `--ai-endpoint`, `--ai-model`); no `ze ssh` command is registered
- [ ] `internal/component/cli/client/main.go` - `runBGP` parses declared CLI flags and `runInteractiveSession` calls `sshclient.RunInteractiveWithAI(creds, "", true, aiCfg)` (`configName` empty, `commandMode` true)
- [ ] `internal/component/cli/sshclient/client.go` - dials authenticated `*ssh.Client` and opens `sess.RequestSubsystem(name)` (currently no `OpenCLISubsystem` helper or `ErrCLISubsystemUnsupported`)
- [ ] `cmd/ze/hub/service_ssh.go` - `sshBuildImpl` registers `ze-config-upload` via `registerSSHConfigUpload` and wires SSH commands via `wireSSHServer`
- [ ] `cmd/ze/hub/config_upload_ssh.go` - registers `configupload.Subsystem` via `RegisterSubsystem`
- [ ] `cmd/ze/hub/session_factory.go` - `buildSessionModelFactoryWithHooks` constructs `*cli.Editor`, completers, history, and view factories for daemon PTY sessions

**Behavior to preserve:**
- Plain OpenSSH `ssh user@router` continues to open the server-rendered Bubble Tea TUI.
- Interactive `ze cli` continues calling `sshclient.RunInteractiveWithAI` during Child 1 (until Child 2 switches it).
- `ze cli -c "<cmd>"` and `ze <verb> ...` continue using one-shot SSH `exec`.
- `ze-config-upload` subsystem continues using `RegisterSubsystem` with its 45-second timeout.

**Behavior to change:**
- Add `ze ssh` root command sharing the CLI SSH/AI flag set and calling `sshclient.RunInteractiveWithAI`.
- Add `RegisterSessionSubsystem` in `internal/component/ssh` for long-lived session subsystems tracked in `modelSessions`.
- Add `internal/component/cli/protocol` bounded wire protocol and transport-agnostic delta engine, `sshclient.OpenCLISubsystem`, and `cmd/ze/hub` `"ze-cli"` subsystem handler.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Correlated line IPC framing | `docs/architecture/api/ipc_protocol.md`, `pkg/plugin/rpc/message.go`, `internal/core/ipc/` | Uses `#<id> <verb>`, `#<id> ok`, and `#<id> error [<json>]` newline JSON frames (plus `#<id> <verb>` callbacks) with bounded line sizes | Reuses `#<id> <method>`, `#<id> ok`, `#<id> error [<json>]` verbatim in `internal/component/cli/protocol`, and extends the line protocol with `!<sid> <event> [<json>]` push frames for multiplexed UI deltas |
| SSH subsystem registration & session drain | `internal/component/ssh/subsystem.go` (`RegisterSubsystem`), `internal/component/ssh/ssh.go` (`Server.modelSessions`, `teaHandler`) | `RegisterSubsystem` enforces 45s timeout for short RPCs (`ze-config-upload`); `teaHandler` stamps `CommitOrigin` and tracks long-lived sessions in `modelSessions` | Extends `internal/component/ssh` with `RegisterSessionSubsystem` sharing `teaHandler`'s identity/origin/audit/`modelSessions` lifecycle while leaving `RegisterSubsystem` unchanged for `ze-config-upload` |
| Hub SSH session factory | `cmd/ze/hub/session_factory.go` (`buildSessionModelFactoryWithHooks`), `cmd/ze/hub/service_ssh.go` (`sshBuildImpl`, `wireSSHServer`, `admitSSHStream`) | Builds per-session `*cli.Editor`, RBAC authorizer, history masking, confirm status, and live stream admission for SSH PTY sessions | Extends `sshBuildImpl` and `session_factory.go` helpers so `ze-cli` subsystem calls the exact same editor, dispatcher, RBAC, masking, and audit logic as `teaHandler` |
| Interactive SSH PTY runner & flags | `internal/component/cli/client/register.go` (`MustRegisterRootHandler`, `RegisterCommandFlags`), `main.go` (`runBGP`, `runInteractiveSession`), `internal/component/cli/sshclient/terminal.go` (`RunInteractiveWithAI`) | `cli` declares `-c`, `--format`, `--user`/`-u`, `--remote`/`--host`, `--ai-*`, and `runInteractiveSession` calls `RunInteractiveWithAI(creds, "", true, aiCfg)` | Extends `client/register.go` and `client/main.go` by extracting shared connection/AI flag parsing and registering `MustRegisterRootHandler("ssh", ...)` + `RegisterCommandFlags("ssh", ...)` (connection/AI flags matching `ze cli`, without `-c`) invoking `RunInteractiveWithAI(creds, "", true, aiCfg)` |
| Config upload SSH subsystem pattern | `cmd/ze/hub/config_upload_ssh.go` (`registerSSHConfigUpload`), `internal/core/configupload/configupload.go` (`Subsystem`) | Registers binary upload subsystem on `*zessh.Server` with audit logging | Does not replace `ze-config-upload`; adds parallel `registerCLISubsystem` in `cmd/ze/hub/cli_subsystem.go` using `RegisterSessionSubsystem` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/hub-architecture.md` | Design decisions | derived design page | "Start interfaces first, then configured SSH" | agrees | Hub boot/reload ordering and SSH service startup remain unchanged; `registerCLISubsystem` hooks inside `sshBuildImpl`. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived design page | "Start eligible routing protocols in ascending" | agrees | Hub boot/reload ordering and SSH service startup remain unchanged; `registerCLISubsystem` hooks inside `sshBuildImpl`. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived design page | "Start configured SSH without waiting for" | agrees | Hub boot/reload ordering and SSH service startup remain unchanged; `registerCLISubsystem` hooks inside `sshBuildImpl`. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived design page | "Stagger eligible routing protocol starts by" | agrees | Hub boot/reload ordering and SSH service startup remain unchanged; `registerCLISubsystem` hooks inside `sshBuildImpl`. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived design page | "The three ordering decisions of 2026-12-13" | agrees | Hub boot/reload ordering and SSH service startup remain unchanged; `registerCLISubsystem` hooks inside `sshBuildImpl`. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived design page | "Order BGP in the routing configuration" | agrees | Hub boot/reload ordering and SSH service startup remain unchanged; `registerCLISubsystem` hooks inside `sshBuildImpl`. |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "A list may name a defined" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` transport split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "Keep `address-group` with `cidr`, `port-group` with" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "A nonempty group with no address" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "The longest matching prefix wins across" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` / `ze ssh` split. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived design page | "Equal-length matches on both service lists" | agrees | Unaffected YANG/policy/firewall/service domain rule; preserved unchanged across the `ze-cli` and `ze ssh` transport split. |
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
| `docs/architecture/config/environment.md` | Design decisions | derived design page | "Whenever a setting has an environment" | agrees | `ze ssh` shares CLI/env/config flag precedence with `ze cli`; no new `environment` leaf or `ze.*` override is added. |
| `docs/architecture/config/environment.md` | Design decisions | derived design page | "Configuration settings remain in their own" | agrees | `ze ssh` shares CLI/env/config flag precedence with `ze cli`; no new `environment` leaf or `ze.*` override is added. |
| `docs/architecture/config/environment.md` | Design decisions | derived design page | "The precedence order in the first" | agrees | `ze ssh` shares CLI/env/config flag precedence with `ze cli`; no new `environment` leaf or `ze.*` override is added. |
| `docs/architecture/config/environment.md` | Design decisions | derived design page | "An environment-only bootstrap variable (with its" | agrees | `ze ssh` shares CLI/env/config flag precedence with `ze cli`; no new `environment` leaf or `ze.*` override is added. |
| `docs/architecture/config/environment.md` | Design decisions | derived design page | "Syslog accepts hostnames as well as" | agrees | `ze ssh` shares CLI/env/config flag precedence with `ze cli`; no new `environment` leaf or `ze.*` override is added. |
| `docs/architecture/config/environment.md` | Design decisions | derived design page | "Logging configuration lives under `system { log { ... } }` (outside `environment { ... }`), organized by" | agrees | `ze ssh` shares CLI/env/config flag precedence with `ze cli`; no new `environment` leaf or `ze.*` override is added. |
| `docs/architecture/config/environment.md` | Design decisions | derived design page | "`system { log { syslog { ... } } }` supports multiple syslog hosts" | agrees | `ze ssh` shares CLI/env/config flag precedence with `ze cli`; no new `environment` leaf or `ze.*` override is added. |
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
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Design decisions | derived design page | "A configuration that no parser reads" | agrees | Secret masking (`recoverableForView`, `MaskUnreadText`, `History` masking) remains enforced exclusively on daemon. |
| `docs/architecture/aaa-tacacs.md` | Design decisions | derived design page | "A RADIUS or TACACS+ server that" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/fleet-config.md` | Design decisions | derived design page | "A reload that changes the certificate" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/fleet-config.md` | Design decisions | derived design page | "Thomas chose “Allow first provisioning and" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/mcp/overview.md` | Design decisions | derived design page | "MCP gives no access to a" | agrees | HTTPS web, Looking Glass, and MCP authentication and transports remain completely untouched (D-6). |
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
| `docs/architecture/plugin/feature-gates.md` | Design decisions | derived design page | "`ze_exabgp` is a dependent gate of" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | derived design page | "Every shipped optional feature is default-on" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived design page | "The looking glass may serve plain" | agrees | HTTPS web, Looking Glass, and MCP authentication and transports remain completely untouched (D-6). |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived design page | "The web and looking glass use" | agrees | HTTPS web, Looking Glass, and MCP authentication and transports remain completely untouched (D-6). |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived design page | "A certificate that cannot be presented" | agrees | HTTPS web, Looking Glass, and MCP authentication and transports remain completely untouched (D-6). |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived design page | "In `open` mode the RFC 8522" | agrees | HTTPS web, Looking Glass, and MCP authentication and transports remain completely untouched (D-6). |
| `docs/architecture/storage-backends.md` | Design decisions | derived design page | "Configuration restore uses the active saved" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/storage-backends.md` | Design decisions | derived design page | "During a live configuration restore, stage" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/storage-backends.md` | Design decisions | derived design page | "Keep the BGP graceful-restart marker beside" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived design page | "The token-position rule for operational commands" | agrees | Operational token-position grammar is unchanged; `ze ssh` registers alongside `ze cli` as a root handler. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived design page | "The BGP Egress Peer Engineering and" | agrees | Operational token-position grammar is unchanged; `ze ssh` registers alongside `ze cli` as a root handler. |
| `docs/architecture/fleet-interface.md` | Design decisions | derived design page | "The proposed alarm defaults apply together" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/fleet-interface.md` | Design decisions | derived design page | "Thomas chose the following rule for" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/fleet-interface.md` | Design decisions | derived design page | "When a critical alarm becomes visible" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/fleet-interface.md` | Design decisions | derived design page | "For Force complete on a staged" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/fleet-interface.md` | Design decisions | derived design page | "Thomas chose “Add the device Alarms" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/fleet-interface.md` | Design decisions | derived design page | "Do not build the fleet interface" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/resolve.md` | Design decisions | derived design page | "Ze itself never reads or uses" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/resolve.md` | Design decisions | derived design page | "Ze CLI commands obtain their DNS" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/resolve.md` | Design decisions | derived design page | "Local CLI DNS configuration lives in" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/address-group-owner.md` | Design decisions | derived design page | "Replace `firewall domain-group` with an address" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/address-group-owner.md` | Design decisions | derived design page | "Move the bounded change log for" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/config/system-update.md` | Design decisions | derived design page | "A Ze release is named YY.WW.DR" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/config/system-update.md` | Design decisions | derived design page | "R in YY.WW.DR is the build's" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | derived design page | "Every `policy route` rule must declare" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | derived design page | "then remove order from policy route" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |
| `docs/architecture/provisioning/image-server.md` | Design decisions | derived design page | "An enabled image server names the" | agrees | Unaffected domain rule (routing/BGP/policy/firewall/plugin/appliance/storage/testing); unchanged across the `ze-cli` and `ze ssh` transport split. |

## Data Flow

### Entry Point
- Client CLI: `ze ssh --remote <target>` (server PTY) and `sshclient.OpenCLISubsystem` (SSH `"ze-cli"` subsystem).
- Daemon SSH server: `ssh.Server` subsystem dispatch in `internal/component/ssh/subsystem.go` -> `cmd/ze/hub` `"ze-cli"` handler.

### Transformation Path
1. `ze ssh` parses SSH/AI flags via shared flag helper -> invokes `sshclient.RunInteractiveWithAI(creds, "", true, aiCfg)` -> opens SSH PTY shell -> daemon `teaHandler` runs remote Bubble Tea.
2. Client opens `"ze-cli"` subsystem via `sshclient.OpenCLISubsystem` -> daemon `RegisterSessionSubsystem` builds `SessionSubsystemContext` (with `CommitOrigin`, `Authorizer`, audit hooks, and `modelSessions` tracking) -> constructs `protocol.ServerSession` backed by `cmd/ze/hub` adapters (`Dispatcher`, `*cli.Editor`, `admitSSHStream`, `confirm.Window`, `ViewAI`).
3. `protocol.Codec` decodes `#<id> <method>` (capped at 64 KiB) -> executes authoritative backend method -> encodes `#<id> ok|error` and coalesced `!<sid> data` deltas (capped at 4 MiB, optional gzip >= 1024 B).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Operator CLI <-> Daemon SSH (`ze ssh`) | Standard SSH shell PTY with `ZE_CLI_MODE` / `ZE_CONFIG_NAME` env vars | Unit & integration tests |
| Client <-> Daemon (`ze-cli` subsystem) | Newline-delimited JSON `#<id>` / `!<sid>` frames with optional gzip over long-lived SSH subsystem channel | Unit & SSH loopback tests |
| `internal/component/cli/protocol` <-> `cmd/ze/hub` | Go interfaces (`Backend`, `EditorController`, `StreamOpener`) keeping delta builders transport-agnostic | Package import graph & unit tests |

### Changed-Wire Census

**Search evidence:** `rg -n 'EnvCLIMode|ZE_CLI_MODE|RunInteractiveWithAI|RunInteractive\(' internal/ cmd/ test/` across `internal/`, `cmd/`, and `test/` returned every interactive PTY caller: writers `internal/component/cli/client/main.go` (`runInteractiveSession`), `internal/component/config/cli/cmd_edit.go` (`runStoredEditor`), `internal/test/fixture/ui_fixture_pipe_alias_completion.go` (`sessionTerminalStart`), and readers `internal/component/ssh/session.go` (`parseSessionRequest`), `internal/component/ssh/ssh.go` (`teaHandler`), and test `internal/component/cli/client/remote_terminal_linux_test.go` (`TestRemoteInteractiveAuthenticatesOnce`); subsystem search `rg -n 'RegisterSubsystem|configupload\.Subsystem' cmd/ze/hub/ internal/component/ssh/` found positive controls `cmd/ze/hub/config_upload_ssh.go` (`registerSSHConfigUpload`) and `internal/component/ssh/subsystem.go` (`RegisterSubsystem`).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `SSH PTY (ZE_CLI_MODE / ZE_CONFIG_NAME)` | writer | `internal/component/cli/client/main.go` (`runSSHCommand` -> `sshclient.RunInteractiveWithAI` / `terminal.go` `setSessionEnv`) | `client/main.go` (`runInteractiveSession`) and `sshclient/terminal.go` (`RunInteractiveWithAI`) write `ZE_CLI_MODE` / `ZE_CONFIG_NAME` on SSH shell PTY | Preserve unchanged semantics under `ze ssh` (Child 1 adds `ze ssh`; `ze cli` and `ze config edit` migrate in Child 2) |
| `SSH PTY (ZE_CLI_MODE / ZE_CONFIG_NAME)` | writer | `internal/test/fixture/ui_fixture_pipe_alias_completion.go` (`sessionTerminalStart`) & `test/ui/ssh-login-mode.ci` (plain OpenSSH) | Both issue OpenSSH PTY sessions with or without `SetEnv=ZE_CLI_MODE=...` | Preserve unchanged for OpenSSH PTY regression testing |
| `SSH PTY (ZE_CLI_MODE / ZE_CONFIG_NAME)` | reader | `internal/component/ssh/session.go` (`parseSessionRequest`) & `internal/component/ssh/ssh.go` (`teaHandler`) | `parseSessionRequest` reads `ZE_CLI_MODE` and `ZE_CONFIG_NAME` for SSH shell sessions | Preserve unchanged so `ze ssh`, plain `ssh`, and `ui_fixture_*` continue functioning identically |
| `ze-cli SSH subsystem (#<id> / !<sid>)` | writer | `internal/component/cli/protocol` (`Codec`, `ClientSession`, `ServerSession`) + `internal/component/cli/sshclient` (`OpenCLISubsystem`) | New leaf codec and client subsystem opener dialing SSH `"ze-cli"` | New bounded protocol framing (`#<id>` requests, `#<id> ok\|error` replies, `!<sid>` deltas, optional gzip wrapper) |
| `ze-cli SSH subsystem (#<id> / !<sid>)` | reader | `internal/component/cli/protocol` (`Codec`, `ClientSession`, `ServerSession`) | New bounded frame decoder reading incoming `#<id>` / `!<sid>` lines | Enforces 64 KiB request, 4 MiB frame, and 4 MiB+1 decompression bounds |
| `ze-cli SSH subsystem (#<id> / !<sid>)` | reader | `internal/component/ssh/subsystem.go` (`RegisterSessionSubsystem`) + `cmd/ze/hub` (`cli_subsystem.go` `registerCLISubsystem` wired in `sshBuildImpl`) | Extends subsystem dispatch beside `cmd/ze/hub/config_upload_ssh.go` (`registerSSHConfigUpload`) without 45s timeout | Tracks active sessions in `modelSessions` and dispatches authenticated requests to `protocol.ServerSession` |
| `ze-cli SSH subsystem (#<id> / !<sid>)` | writer | `cmd/ze/hub/cli_subsystem.go` (`registerCLISubsystem` Backend adapters -> `protocol.ServerSession`) | New handler wired in `sshBuildImpl` (`cmd/ze/hub/service_ssh.go`) using shared `session_factory.go` & dispatcher helpers | Emits `hello`, gzipped `schema.get`, structured `cmd.exec`, `config.*` `tree-delta` patches, and `!<sid>` stream deltas |

### Integration Points
- `registry.MustRegisterRootHandler("ssh", ...)` and `registry.RegisterCommandFlags("ssh", ...)` in `internal/component/cli/client/register.go` - registers `ze ssh` alongside `ze cli`
- `(*ssh.Server).RegisterSessionSubsystem` in `internal/component/ssh/subsystem.go` - registers `"ze-cli"` with no 45-second timeout and `modelSessions` drain
- `sshBuildImpl` in `cmd/ze/hub/service_ssh.go` - calls `registerCLISubsystem` beside `registerSSHConfigUpload`
- `(*sshclient.Client).OpenCLISubsystem` in `internal/component/cli/sshclient` - opens `"ze-cli"` channel or returns `ErrCLISubsystemUnsupported`

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | `ze-cli` backend calls the same `Dispatcher`, `*cli.Editor`, `admitSSHStream`, `confirm.Window`, and `audit.Recorder` paths as `teaHandler` |
| No unintended coupling | Yes | `internal/component/cli/protocol` imports no `ssh`, `web`, or Bubble Tea packages |
| No duplicated functionality | Yes | Extracts shared SSH/AI flag helper for `ze cli`/`ze ssh`; reuses `teaHandler`'s `CommitOrigin`, audit, masking, and session hooks |
| Registration over hardcoding, outbound | Yes | `ze ssh` registers via `cli.MustRegisterRootHandler`; `"ze-cli"` registers via `RegisterSessionSubsystem` |
| Registration over hardcoding, inbound | Yes | No verb switches added to core `cmd/ze` dispatch (`MustRegisterRootHandler` discovers root handlers dynamically) |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Existing `cli.Editor` operations and diff helpers expose enough structured line/hint/diff state to compute `tree-delta` patches cleanly | `internal/component/cli/editor.go` and `editor_delta.go` | May need a small read-only accessor on `*cli.Editor` for structured lines/hints | Unit tests in `cmd/ze/hub` + `protocol/delta_test.go` | confirmed |
| A-2 | Removing `subsystemTimeout` only for `RegisterSessionSubsystem` leaves `ze-config-upload` protected while preventing idle CLI disconnects | `internal/component/ssh/subsystem.go` | SSH idle timeout (`idle_timeout.go`) still closes dead connections safely | `TestSessionSubsystemSurvivesPastSubsystemTimeout` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Gzip decompression bomb on `schema.get` or snapshot frame | High allocation or panic in fuzz/unit test | Read uncompressed gzip stream through `io.LimitReader(gz, MaxDecompressedBytes+1)` and fail closed if byte `MaxDecompressedBytes+1` is read |
| R-2 | Stalled slow client fills server push buffer and blocks BGP/ping producers | Producer goroutine blocks under simulated stalled reader | State streams coalesce to depth 1; event streams use fixed 64-slot ring dropping oldest + incrementing `dropped` |
| R-3 | Server shutdown hangs on active `ze-cli` stream | `Server.Stop` test timeout | `RegisterSessionSubsystem` cancels session `ctx` on `Stop` and closes stream goroutines before `wg.Done()` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Only the new `ze ssh` root verb and the not-yet-used-by-default `"ze-cli"` SSH subsystem; plain `ssh`, `ze cli`, and `ze-config-upload` continue working unchanged |
| How is it reverted? | Single commit revert of the new subsystem, `protocol` package, and `ze ssh` registration; no config format or persistent storage format changes |
| Who else touches this path? | Child 2 (`spec-cli-local-render-2-local-client.md`) builds directly on `protocol` and `OpenCLISubsystem` |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze ssh --remote ...` | → | `runSSHCommand` -> `sshclient.RunInteractiveWithAI` | `TestZESSHRunsInteractivePTY` |
| `OpenCLISubsystem` -> `"ze-cli"` on `ssh.Server` | → | `RegisterSessionSubsystem` -> `cmd/ze/hub` `registerCLISubsystem` -> `protocol.ServerSession` | `TestCLISubsystemEndToEndOverSSH` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Operator runs `ze ssh --remote <host>` (with `--user`, `--ai-profile`, `--no-ai`, `--ai-endpoint`, `--ai-model`) | Connects via `sshclient.RunInteractiveWithAI(creds, "", true, aiCfg)` over SSH PTY identically to prior `ze cli`, and refuses `-c` with a 3-part `opererr` naming `ze cli -c` | Interactive `ze cli` stays on `RunInteractiveWithAI` until Child 2 switches it |
| AC-2 | SSH client opens `"ze-cli"` subsystem via `OpenCLISubsystem` | Accepted by `RegisterSessionSubsystem` (remaining open past the 45s `subsystemTimeout` mark), tracked in `Server.modelSessions`, and drained until clean handler exit when `Server.Stop` runs | `ze-config-upload` continues using `RegisterSubsystem` with 45s timeout |
| AC-3 | Client sends `hello` with matching or mismatched `schema-hash` | Matching hash returns `schema-match: true`; mismatched hash returns `schema-match: false`, and `schema.get` returns a complete gzipped schema/command bundle matching `schema-hash` | None |
| AC-4 | Client calls `config.enter` and `config.exec` (`set`, `delete`, `deactivate`, `commit`, `discard`, `rollback`) | Executes through `*cli.Editor` with `CommitOrigin`, RBAC, `recoverableForView` secret masking, and audit logging; replies contain valid `generation` and `tree-delta` patches (or `full-resync`) reconstructing the exact authoritative candidate text | None |
| AC-5 | Client opens `dashboard`, `ping`, `traceroute`, `monitor`, or `confirm` stream | Enforces `MaxActiveStreams` (8) and `admitSSHStream` RBAC; delivers `#<id> ok` initial snapshot plus bounded `!<sid> data` deltas with `dropped` counts under overflow and clean `!<sid> end` on `stream.close` | Server PTY views remain untouched for `ze ssh` and plain `ssh` |
| AC-6 | Client sends malformed frame, unknown `protocol-version`, >64 KiB request line, or gzip payload expanding past 4 MiB | Codec returns a `#<id> error` 3-part `opererr` frame (or closes session cleanly on framing error) while bounding decompressed read to at most `MaxDecompressedBytes + 1` bytes and keeping other SSH sessions healthy | None (oversized or invalid frames must never pass) |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs `ze ssh --remote router --user admin` | `ze ssh` shared flag parser -> `sshclient.RunInteractiveWithAI` -> `ssh.Server` `teaHandler` | `TestZESSHRunsInteractivePTY` |
| 2 | Connects via `OpenCLISubsystem` and edits config + watches live dashboard delta stream | `OpenCLISubsystem` -> `RegisterSessionSubsystem` -> `cmd/ze/hub` `registerCLISubsystem` -> `protocol.ServerSession` -> `*cli.Editor` / `Dispatcher` / `admitSSHStream` | `TestCLISubsystemEndToEndOverSSH` |
| 3 | Calls `OpenCLISubsystem` against a legacy router lacking `"ze-cli"` | `OpenCLISubsystem` receives subsystem rejection -> returns `ErrCLISubsystemUnsupported` 3-part `opererr` naming `ze ssh` | `TestOpenCLISubsystemUnsupportedReturnsFix` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestCodecFramingAndLimits` (`internal/component/cli/protocol`) | `#<id>` / `!<sid>` round-trip, 64 KiB request cap, 4 MiB frame cap, gzip bomb fail-closed at `4 MiB + 1` | |
| `TestConfigTreeDeltaPatchesAndResync` (`internal/component/cli/protocol`) | Incremental patch generation & exact candidate reconstruction vs `full-resync` threshold | |
| `TestDashboardDeltaAndCoalescingStreams` (`internal/component/cli/protocol`) | Changed-peer-only emission, coalescing state stream depth-1, 64-event ring overflow `dropped` counter, `MaxActiveStreams` (8) | |
| `TestZESSHCommandFlagsAndExecRefusal` (`internal/component/cli/client`) | `ze ssh` shared flags parity with `ze cli` and `-c` 3-part `opererr` refusal | |
| `TestRegisterSessionSubsystemLifecycle` (`internal/component/ssh`) | Duplicate refusal, no 45s timeout expiration, and `Server.Stop` wait/drain | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `MaxControlBytes` | 1..65536 bytes | 65536 | 0 (empty line ignored/err) | 65537 |
| `MaxDecompressedBytes` | 0..4194304 bytes | 4194304 | N/A | 4194305 |
| `MaxActiveStreams` | 1..8 streams | 8 | 0 (`stream.close` missing `sid`) | 9 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `TestZESSHRunsInteractivePTY` | `internal/component/cli/client/ssh_command_test.go` | User launches `ze ssh` against in-process SSH server and gets server PTY shell prompt | |
| `TestCLISubsystemEndToEndOverSSH` | `cmd/ze/hub/cli_subsystem_test.go` | Authenticated SSH client negotiates `hello`, fetches gzipped `schema.get`, executes `cmd.exec` & `config.*` delta edits with RBAC/masking/audit, receives `!<sid>` deltas, and drains cleanly | |
| `TestOpenCLISubsystemUnsupportedReturnsFix` | `internal/component/cli/sshclient/subsystem_test.go` | Legacy SSH server without `"ze-cli"` fails closed with `ErrCLISubsystemUnsupported` naming `ze ssh` | |

Note: Operator `.ci` coverage for the full switch (`ze cli`, `ze config edit`, and `ze ssh`) runs in Child 2 (`test/ui/ze-cli-local-render.ci`) once both server and client sides are active together.

## Subsystems changed
- `internal/component/cli/protocol` - bounded `#<id>`/`!<sid>` codec, message definitions, delta engines, `ServerSession`, and `ClientSession`
- `internal/component/cli/client` - `ze ssh` root handler (`registry.MustRegisterRootHandler("ssh", ...)` + `RegisterCommandFlags("ssh", ...)` in `register.go`) and shared SSH/AI flag helper
- `internal/component/cli/sshclient` - `OpenCLISubsystem` and `ErrCLISubsystemUnsupported`
- `internal/component/ssh` - `RegisterSessionSubsystem`, `SessionSubsystemContext`, timeout bypass, and `modelSessions` drain
- `cmd/ze/hub` - `registerCLISubsystem` backend adapters and wiring in `sshBuildImpl`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No new configuration leaves or YANG RPCs; adds wire subsystem & `ze ssh` CLI verb |
| YANG validation constraints | N-A | No YANG nodes added |
| YANG custom validators | N-A | No YANG nodes added |
| CLI commands/flags | Yes | `internal/component/cli/client/` registers `ze ssh` reusing global `--remote`/`--user`/AI flag table |
| CLI grammar (keyword before value) | No | Uses existing root flag parser matching `ze cli` (`docs/architecture/cli/command-namespacing.md`) |
| Editor autocomplete | No | Static client schema/YANG autocomplete stays unchanged in Child 1; `cmd.complete` adapts existing daemon completers |
| Functional test for new RPC/API | Yes | `cmd/ze/hub/cli_subsystem_test.go` covers `"ze-cli"` end-to-end; `.ci` test lands with Child 2 cutover |
| Pipe completeness | No | Operational command pipes still execute cleanly inside daemon `cmd.exec` dispatcher |
| Env var registration | No | No new `environment` YANG leaves or `ze.*` env vars introduced |
| Doctor check for runtime dependencies | No | No new host socket/file/kernel/port dependencies (reuses existing SSH server listener) |
| Doctor code per problem class | No | Wire/subsystem errors return immediate `opererr` to connecting caller rather than daemon boot health state |
| Prometheus counters/metrics | No | Future observability counters out of scope; active stream count bounded internally |
| BGP family surface | N-A | Not a BGP family change |

### Documentation Update Checklist
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/cli-commands.md`, `features/ssh-ai-assistant.md` (updated at Child 2 / closure once `ze cli` & `ze ssh` ship together) |
| 2 | Config syntax changed? | No | Verified unchanged (`cmd/ze/hub` config schema untouched) |
| 3 | CLI command added/changed? | Yes | `docs/guide/cli.md`, `docs/features/cli-commands.md` (adds `ze ssh`) |
| 4 | API/RPC added/changed? | No | SSH subsystem protocol is documented under IPC/SSH architecture, not config/operational REST/gRPC API |
| 5 | Plugin added/changed? | No | No plugins added |
| 6 | Has a user guide page? | Yes | `docs/guide/cli.md` |
| 7 | Wire format changed? | Yes | `docs/architecture/api/ipc_protocol.md` (add `ze-cli` `#<id>`/`!<sid>` section or companion note) |
| 8 | Plugin SDK/protocol changed? | No | Plugin bus RPC untouched |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | CLI/SSH transport only |
| 10 | Test infrastructure changed? | No | Uses existing SSH test harness patterns |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Local CLI rendering matches operator experience; no vendor feature row changed |
| 12 | Internal architecture changed? | Yes | `docs/architecture/cli/README.md`, `docs/architecture/ssh/README.md`, `docs/architecture/hub-architecture.md` |
| 13 | Route metadata keys added/changed? | No | Routing untouched |
| 14 | Prometheus counters added/changed? | No | No counters added |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | Root CLI handler `ssh` (`ze ssh`), noted in `docs/features/cli-commands.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | Advisory | `./le spec citation anchors` found 130 doc mentions and 51 declared pages under the changed subsystem directories (non-blocking because `Subsystems changed` lists directories). Update `docs/architecture/api/ipc_protocol.md`, `docs/architecture/cli/README.md`, `docs/architecture/ssh/README.md`, `docs/architecture/hub-architecture.md`, `docs/guide/cli.md`, `docs/features/cli-commands.md`; other declared pages unaffected. |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/cli.md` |

### Public Pages
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/cli-commands.md`, `features/ssh-ai-assistant.md` | Needs `ze ssh` command entry once shipped (or coordinated with Child 2) | Child 2 / closure doc update |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/cli.md`, `docs/features/cli-commands.md`, `docs/guide/config-editor.md` | Needs `ze ssh` explanation for server-hosted PTY fallback | Child 2 / closure doc update |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: rg -l 'ze cli\|ze ssh\|ze config edit' website/ returned 0 hits` | Nothing in `website/` names `ze cli` or `ze ssh` | none |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: rg -n 'ze cli\|ze ssh' docs/comparison.md website/compare/ returned 0 hits` | Comparison tables unaffected | none |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `wiki sync follows docs/guide/cli.md and docs/features/cli-commands.md` | Synced from `docs/` changes | wiki sync |

## Design presentation

### What changes
Operators gain `ze ssh`, which runs the existing server-rendered SSH PTY
interactive terminal using the exact same connection and AI flags as `ze cli`.
On the daemon side, `ze` gains the long-lived `"ze-cli"` SSH subsystem backed by a
bounded `#<id>`/`!<sid>` delta protocol (`internal/component/cli/protocol`) and
shared hub session handlers (`cmd/ze/hub`). Child 1 leaves `ze cli` and
`ze config edit` unchanged until Child 2 lands, so the router protocol and
`ze ssh` can be tested and deployed cleanly first.

### Before and after
1. `ze ssh` command availability:
   - Before: Running `ze ssh --remote router` fails as an unknown command (`ze` has only `ze cli`).
   - After: `ze ssh --remote router --user admin` opens the server-rendered SSH PTY TUI identically to previous `ze cli`.
2. Long-lived SSH subsystem support:
   - Before: `ssh.Server` only exposes `RegisterSubsystem` (with a hard 45s timeout for `ze-config-upload`) and no `"ze-cli"` subsystem exists.
   - After: `ssh.Server` exposes `RegisterSessionSubsystem`, wiring `"ze-cli"` without the 45s timeout, tracking active sessions in `modelSessions`, and refusing unknown subsystem requests on legacy routers with `ErrCLISubsystemUnsupported` naming `ze ssh`.

### Alternatives set aside
| Alternative | Why set aside |
|-------------|---------------|
| Binary length-prefixed framing (`msgpack` / protobuf) | Textual `#<id>`/`!<sid>` JSON matches `docs/architecture/api/ipc_protocol.md`, is inspectable in tests, and avoids adding wire codegen/schema dependencies; gzip handles bulk config/schema frames |
| Putting `"ze-cli"` on `RegisterSubsystem` with a longer global timeout | Raising `subsystemTimeout` globally would weaken upload protection on `ze-config-upload`; `RegisterSessionSubsystem` cleanly separates long-lived interactive sessions |
| Changing HTTPS web UI in the same protocol layer right now | Agreed in D-6: keep HTTPS HTMX + `.templ` unchanged while keeping `internal/component/cli/protocol` transport-agnostic for future reuse |

### Documents departed from
none

### Choices for Thomas
| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Protocol framing on `"ze-cli"` SSH subsystem | (a) Correlated newline-delimited `#<id>`/`!<sid>` JSON with optional gzip (Recommended); (b) Binary RPC framing | Approved (`"lgtm"` on D-1) |
| C-2 | Behavior of `ze ssh` CLI flags | (a) Same connection/AI flags as `ze cli` (`--remote`, `--user`, `--ai-*`) (Recommended); (b) Positional OpenSSH-only flags | Approved (D-5) |
| C-3 | HTTPS web protocol (`internal/component/web`) | (a) Keep HTTPS HTMX unchanged; keep daemon delta producers transport-agnostic (Recommended); (b) Migrate HTTPS too | Approved (D-6) |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- create `internal/component/cli/protocol` interfaces/framing stubs, add `RegisterSessionSubsystem` in `internal/component/ssh/subsystem.go`, register `registry.MustRegisterRootHandler("ssh", ...)` + `RegisterCommandFlags("ssh", ...)` in `internal/component/cli/client/register.go`, add `OpenCLISubsystem` in `internal/component/cli/sshclient`, and wire `"ze-cli"` in `cmd/ze/hub/cli_subsystem.go` + `sshBuildImpl`.
   - Tests: `TestZESSHRunsInteractivePTY`, `TestOpenCLISubsystemUnsupportedReturnsFix`
   - Verify: Both entry points compile and wire cleanly; protocol integration test reaches `"ze-cli"` stub.
2. **Phase: Bounded Codec & Delta Engine (`internal/component/cli/protocol`)** -- implement `#<id>`/`!<sid>` line framing, 64 KiB/4 MiB limits, gzip+base64 with `io.LimitReader(4 MiB + 1)` bomb protection, `tree-delta` patch differ, dashboard diff engine, coalescing queues, and `MaxActiveStreams` (8).
   - Tests: `TestCodecFramingAndLimits`, `TestConfigTreeDeltaPatchesAndResync`, `TestDashboardDeltaAndCoalescingStreams`
   - Verify: Tests fail -> implement -> pass.
3. **Phase: SSH Long-Lived Subsystem & `ze ssh` (`internal/component/ssh`, `internal/component/cli/client`)** -- implement `SessionSubsystemContext`, audit hooks, `modelSessions` tracking/drain on `Stop`, shared CLI/SSH/AI flag helper, and `ze ssh` `-c` refusal.
   - Tests: `TestRegisterSessionSubsystemLifecycle`, `TestZESSHCommandFlagsAndExecRefusal`, `TestZESSHRunsInteractivePTY`
   - Verify: All SSH and client tests pass.
4. **Phase: Hub `"ze-cli"` Backend (`cmd/ze/hub/cli_subsystem.go`)** -- connect `hello`, `schema.get`, `cmd.exec`, `cmd.complete`, `cmd.history`, `config.*`, and `stream.*` to real `Dispatcher`, `*cli.Editor`, `CommitOrigin`, RBAC, `recoverableForView` masking, `History` masking, `confirm.Window`, and `audit.Recorder`.
   - Tests: `TestCLISubsystemEndToEndOverSSH`
   - Verify: Full end-to-end suite passes across all 5 packages.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-6 verified in file:line and test runs |
| Security & RBAC | `CommitOrigin.SupportsConfirm` true, `recoverableForView` respected, history masked before storage, `admitSSHStream` and `admitSSHAILiveView` enforced on `stream.open` |
| Bounds safety | Every reader/decompressor caps input at 64 KiB / 4 MiB + 1; producer push queues coalesce or drop oldest without blocking daemon goroutines |
| Shutdown drain | `Server.Stop` waits for all active `ze-cli` sessions via `modelSessions` before closing database/storage |
| Transport agnosticism | `internal/component/cli/protocol` compiles cleanly with zero imports of `ssh`, `web`, or Bubble Tea |

### Deliverables Checklist
- `go test ./internal/component/cli/protocol/... ./internal/component/cli/client/... ./internal/component/cli/sshclient/... ./internal/component/ssh/... ./cmd/ze/hub/...`

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Frame & decompression bounds | Every line read caps requests at 64 KiB, frames at 4 MiB, and gzip streams via `io.LimitReader(gz, MaxDecompressedBytes+1)` so decompression bombs fail closed before large allocation |
| Authorization & stream caps | `cmd.exec` and `config.*` run under authenticated SSH `Authorizer`; `stream.open` enforces `admitSSHStream` / `admitSSHAILiveView` and `MaxActiveStreams` (8) |
| Secret masking & origin stamping | `recoverableForView` and `History` secret masking stay daemon-side; `CommitOrigin` stamps `SupportsConfirm: true`, `RemoteAddr`, `LocalAddr` identically to `teaHandler` |

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| - | - | No open journal rows claimed by this spec |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Correlated `#<id>` / `!<sid>` JSON frames with optional gzip on `"ze-cli"` | Binary protobuf/msgpack framing | Reuses `docs/architecture/api/ipc_protocol.md` grammar, stays inspectable in tests, and avoids wire codegen (D-1) |
| Separate `RegisterSessionSubsystem` from 45s `RegisterSubsystem` | Raise global `subsystemTimeout` | Preserves 45s upload bound on `ze-config-upload` while keeping interactive `ze-cli` sessions tracked in `modelSessions` |
| Transport-agnostic delta engine in `internal/component/cli/protocol` | Coupling directly to `ssh` or `web` | Enables future reuse without altering HTTPS HTMX today (D-6) |

## Known Limitations
- Bare `ze cli` and live stored `ze config edit` continue using server PTY until Child 2 (`spec-cli-local-render-2-local-client.md`) switches them onto `"ze-cli"`.
- HTTPS web UI (`internal/component/web`) keeps HTMX + `.templ` unchanged per D-6.

## Checklist

### Pre-Spec Verification
- [ ] Metadata table present with valid Status, Priority, Subsystem, Release reason, Depends, Updated
- [ ] `ai/INDEX.md` and design doors read before edits
- [ ] Template format followed: no code snippets, tables used, checkboxes kept `[ ]`
- [ ] Subsystems changed names directories only, never files
- [ ] Current Behavior, Existing Mechanisms, Changed-Wire Census, Data Flow, Wiring Test, ACs, and TDD Plan completed

### Goal Gates
- [ ] AC-1..AC-6 verified in main checkout tests
- [ ] All user stories and wiring tests passing
- [ ] Integration and Documentation checklists answered with evidence

### TDD & Closure
- [x] Unit and integration tests written and passing in main checkout
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and pass `/ze-review` at closure time

---

## Implementation Summary

### What Was Implemented
- Registered `ze ssh` (`internal/component/cli/client/register.go`, `main.go`) sharing connection (`--remote`/`--host`, `--user`/`-u`) and AI forwarding (`--ai-profile`, `--no-ai`, `--ai-endpoint`, `--ai-model`) flags with `ze cli`, preserving server-hosted PTY interaction via `sshclient.RunInteractiveWithAI`, and refusing `-c` and unexpected positional arguments with 3-part `opererr` errors.
- Added `RegisterSessionSubsystem`, `SessionSubsystemContext`, `SessionSubsystemHandler`, and `subsystemChannelOwner.runSession` in `internal/component/ssh/subsystem.go`, `model_lifetime.go`, and `ssh.go`, tracking long-lived session subsystems in `Server.models` (`modelSessions`) for `Server.Stop` drain without inheriting the 45-second `RegisterSubsystem` timeout.
- Implemented the bounded `#<id>`/`!<sid>` wire protocol and transport-agnostic delta/stream engine in `internal/component/cli/protocol` (`messages.go`, `session.go`, `codec.go`, `delta.go`, `stream.go`, `server.go`, `client.go`) enforcing 64 KiB control limits, 4 MiB frame limits, `gzip+base64` compression at `>= 1024` bytes, `io.LimitReader(gz, MaxDecompressedBytes+1)` bomb protection, `tree-delta` candidate patches, dashboard peer diffs, `MaxActiveStreams` (8), depth-1 coalescing state queues, and 64-entry event rings with `dropped` counts.
- Added `sshclient.OpenCLISubsystem` and `OpenCLISubsystemOnClient` in `internal/component/cli/sshclient/subsystem.go`, failing closed with `ErrCLISubsystemUnsupported` naming `version.Release()`, `show version`, and `ze ssh` when the server lacks `"ze-cli"`.
- Wired `"ze-cli"` into `cmd/ze/hub/service_ssh.go` (`sshBuildImpl` -> `registerCLISubsystem` in `cli_subsystem.go`, `cli_subsystem_editor.go`, `cli_subsystem_streams.go`) sharing `ExecutorForUser`, `cli.Editor`, `sessionConfigAuthorizer`, `DisplayContentAtPath` / `RecoverableTree` secret masking, `CommitOrigin{SupportsConfirm: true}`, `cli.History` masking, `admitSSHStream`, `admitSSHAILiveView`, and `audit.Recorder`.

### Bugs Found/Fixed
- `code-1` (`internal/component/cli/protocol/server.go`, `client.go`, `stream_test.go`): `ServerSession.gzipEnabled` and `ClientSession.gzipEnabled` were plain `bool`s, racing when `stream.open` preceded `hello` (`gzip: true`) concurrently with stream pushes; converted both to `atomic.Bool` and added `stream_open_before_hello_gzip_toggle_is_race_free`.
- `code-2` (`internal/component/cli/protocol/client.go`, `stream_test.go`): `ClientSession.call` skipped waiting on `<-pc.ch` when `ctx.Done()` raced after `deliverOK` removed `id` from `c.pending`, leaking `ClientStream` in `c.streams`; awaited `<-pc.ch` when `!existed` and added `stream_open_cancel_race_with_deliver_ok_no_leak`.
- `code-3` (`internal/component/cli/client/main.go`, `register.go`, `ssh_command_test.go`): `RunSSH` had no cross-package non-test caller (`./le repo check`); unexported to `runSSH` and updated doc source anchors.
- `code-4` (`internal/component/cli/protocol/server.go`): `ServerSession.Run` returned `io.ErrClosedPipe` when a peer disconnected mid-reply in `dispatchFrame` during `stream_open_cancel_race_with_deliver_ok_no_leak`; added `isPeerDisconnectErr` (`io.EOF`, `io.ErrClosedPipe`, `net.ErrClosed`) in `ReadFrame()` and `dispatchFrame()` so peer disconnects return `nil` and drain streams cleanly.
- Pre-closure Phase 4 fixes: guarded `req.Content != nil` in `cliSubsystemEditor.Exec` to refuse non-`load` verbs with 3-part `opererr` (`content_refused_for_non_load_commands`); bounded `applyModelResultLocked` at `maxModelCmdSteps = 32` unpacking `tea.BatchMsg` (`TestApplyModelResultLockedUnpacksBatchAndBoundsSteps`).

### Documentation Updates
- `docs/guide/cli.md`: added `ze ssh` example, CLI Modes row, and description with `<!-- source: internal/component/cli/client/main.go -- runSSH, sshUsage, runInteractiveCLI -->` and `register.go -- init`.
- `docs/features/cli-commands.md`: added `ze ssh` row to Runtime Interaction table with `<!-- source: ... -->` anchors.
- `docs/architecture/cli/README.md`: documented `internal/component/cli/protocol` (`ze-cli` v1) with `<!-- source: ... -->` anchors to `session.go`, `server.go`, `client.go`.
- `docs/architecture/ssh/README.md`: documented `RegisterSessionSubsystem` (`ze-cli`) vs 45s `RegisterSubsystem` (`ze-config-upload`) and `modelSessions` drain with `<!-- source: ... -->` anchors.
- `docs/architecture/hub-architecture.md` (Child 1 hunk only): added `### ze-cli SSH subsystem` with `<!-- source: cmd/ze/hub/cli_subsystem*.go -->` anchors.
- `docs/architecture/api/ipc_protocol.md` (Child 1 hunk only): added `## Local-Render CLI Subsystem (ze-cli v1)` documenting framing, bounds, compression, methods, deltas, and queues with `<!-- source: internal/component/cli/protocol/*.go -->` anchors.
- `features/cli-commands.md`: renewed `Doc review` for `2026-12-30` covering `ze ssh` (preserving `2026-11-28`), added `internal/component/cli/client/register.go` to `Components` and `docs/guide/cli.md` to `Docs`.
- `website/changes/fragments/cli-local-render-1-ssh-and-protocol.md`: created news fragment (`topic: CLI`, `feature: cli-commands`, `pages: docs/guide/cli.md, docs/features/cli-commands.md`, `checked: website/compare/bgp/projects.md, website/compare/nos/security.md`).
- `./le doc check all`: 0 anchor or hierarchy errors on Child 1 files/docs (pre-existing unrelated drift in `internal/le/cli/catalog/catalog.go`, unrelated `filter_irr`/`ospf`/`gtsm`/`tc` anchors, and unrelated `command-takes-an-untyped-positional-value.md` journal capture warning).
- Public pages: `features/cli-commands.md`, `docs/guide/cli.md`, `docs/features/cli-commands.md` updated in this diff; `website/compare/bgp/projects.md` and `website/compare/nos/security.md` verified unchanged and listed under fragment `checked`; `website/use-cases/`, `faq/`, `docs/comparison.md`, `website/compare/nos.md` unaffected (`rg` 0 hits for `ze ssh`).
- Wiki pages behind until next wiki sync: none (`./le doc pages list` across all 5 changed package directories reported `Wiki, the pages that follow one this change edited: 0`).

### Deviations from Plan
- Replaced exported `RunSSH` with package-private `runSSH` (`internal/component/cli/client/main.go`, `register.go`, `ssh_command_test.go`) to satisfy `./le repo check` wiring rules while preserving `registry.MustRegisterRootHandler("ssh", ...)` dispatch.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| `ze ssh` command & shared flags | Done | `internal/component/cli/client/register.go` (`init`), `main.go` (`runSSH`, `sshUsage`, `runInteractiveCLI`) | Parity with `ze cli` SSH/AI flags; refuses `-c` and positionals |
| Long-lived `RegisterSessionSubsystem` & drain | Done | `internal/component/ssh/subsystem.go` (`RegisterSessionSubsystem`, `serveSessionSubsystem`, `subsystemChannelOwner.runSession`), `model_lifetime.go` (`newModelSessions`, `closingChan`, `seal`), `ssh.go` (`Server.sessionSubsystems`) | Tracks `modelSessions` without 45s timeout |
| Bounded `#<id>`/`!<sid>` protocol & delta engine | Done | `internal/component/cli/protocol/messages.go`, `session.go`, `codec.go`, `delta.go`, `stream.go`, `server.go`, `client.go` | 64 KiB / 4 MiB / 4 MiB+1 limits, `tree-delta`, `DashboardDelta`, coalescing/ring queues |
| Client subsystem opener | Done | `internal/component/cli/sshclient/subsystem.go` (`OpenCLISubsystem`, `OpenCLISubsystemOnClient`, `ErrCLISubsystemUnsupported`) | Returns 3-part `opererr` naming `version.Release()`, `show version`, and `ze ssh` |
| Hub `"ze-cli"` backend wiring | Done | `cmd/ze/hub/service_ssh.go` (`sshBuildImpl`), `cli_subsystem.go` (`registerCLISubsystem`, `cliSubsystemBackend`), `cli_subsystem_editor.go` (`cliSubsystemEditor`), `cli_subsystem_streams.go` (`cliSubsystemStreams`) | Shares RBAC, masking, `CommitOrigin`, audit, `confirm.Window`, and stream admission |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestZESSHCommandFlagsAndExecRefusal`, `TestZESSHHelpAndPositionalRefusal`, `TestZESSHRunsInteractivePTY` | `internal/component/cli/client/ssh_command_test.go` |
| AC-2 | Done | `TestRegisterSessionSubsystemLifecycle`, `TestSessionSubsystemSurvivesPastSubsystemTimeout`, `TestSessionSubsystemDrainsPromptlyOnServerStop`, `TestCLISubsystemEndToEndOverSSH/server_stop_drains_active_sessions` | `internal/component/ssh/session_subsystem_test.go`, `cmd/ze/hub/cli_subsystem_test.go` |
| AC-3 | Done | `TestSessionDispatchAndDashboardStreamDeltas`, `TestCLISubsystemEndToEndOverSSH/hello_and_schema` | `internal/component/cli/protocol/stream_test.go`, `cmd/ze/hub/cli_subsystem_test.go` |
| AC-4 | Done | `TestConfigTreeDeltaPatchesAndResync`, `TestCLISubsystemEndToEndOverSSH/secret_masking_and_history`, `content_refused_for_non_load_commands`, `editor_lifecycle_and_tree_deltas`, `TestApplyModelResultLockedUnpacksBatchAndBoundsSteps` | `internal/component/cli/protocol/delta_test.go`, `cmd/ze/hub/cli_subsystem_test.go` |
| AC-5 | Done | `TestDashboardDeltaAndCoalescingStreams`, `TestSessionDispatchAndDashboardStreamDeltas`, `TestCLISubsystemEndToEndOverSSH/streams_and_rbac_and_limits` | Includes `stream_open_before_hello_gzip_toggle_is_race_free` and `stream_open_cancel_race_with_deliver_ok_no_leak` |
| AC-6 | Done | `TestCodecFramingAndLimits`, `FuzzDecodeFrame`, `TestOpenCLISubsystemUnsupportedReturnsFix` | `internal/component/cli/protocol/codec_test.go`, `internal/component/cli/sshclient/subsystem_test.go` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestCodecFramingAndLimits` | Done | `internal/component/cli/protocol/codec_test.go` | Plus `FuzzDecodeFrame` |
| `TestConfigTreeDeltaPatchesAndResync` | Done | `internal/component/cli/protocol/delta_test.go` | Incremental patches + `FullResync` |
| `TestDashboardDeltaAndCoalescingStreams` | Done | `internal/component/cli/protocol/stream_test.go` | Plus race/cancel regression subtests |
| `TestZESSHCommandFlagsAndExecRefusal` | Done | `internal/component/cli/client/ssh_command_test.go` | Plus `TestZESSHHelpAndPositionalRefusal` |
| `TestRegisterSessionSubsystemLifecycle` | Done | `internal/component/ssh/session_subsystem_test.go` | Plus timeout survival & prompt drain tests |
| `TestZESSHRunsInteractivePTY` | Done | `internal/component/cli/client/ssh_command_test.go` | Subprocess PTY test |
| `TestCLISubsystemEndToEndOverSSH` | Done | `cmd/ze/hub/cli_subsystem_test.go` | End-to-end SSH + hub + RBAC + editor + streams |
| `TestOpenCLISubsystemUnsupportedReturnsFix` | Done | `internal/component/cli/sshclient/subsystem_test.go` | Unsupported `"ze-cli"` 3-part `opererr` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/cli/protocol/{messages,session,codec,delta,stream,server,client}.go` + `*_test.go` | Done | Created in Phases 1–2; `atomic.Bool` + `call` cancel fix in Run 1 |
| `internal/component/cli/sshclient/subsystem.go` + `subsystem_test.go` | Done | Created in Phase 1; versioned refusal in Phase 4 |
| `internal/component/cli/client/{register,main}.go` + `ssh_command_test.go` | Done | `ze ssh` + shared flags; `RunSSH` -> `runSSH` in Run 1 |
| `internal/component/ssh/{ssh,subsystem,model_lifetime}.go` + `session_subsystem_test.go` | Done | `RegisterSessionSubsystem` + `closing` drain |
| `cmd/ze/hub/{service_ssh,cli_subsystem,cli_subsystem_editor,cli_subsystem_streams,cli_subsystem_test}.go` | Done | `"ze-cli"` hub backend + end-to-end tests |
| Companion docs, `features/cli-commands.md`, news fragment | Done | All updated in Child 1 diff |

### Audit Summary
- **Total items:** 22
- **Done:** 22
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (`RunSSH` unexported to `runSSH`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Preserve server-hosted PTY via `ze ssh` with `ze cli` connection/AI flags | Unit + PTY functional test | `TestZESSHCommandFlagsAndExecRefusal`, `TestZESSHHelpAndPositionalRefusal`, `TestZESSHRunsInteractivePTY` (`internal/component/cli/client/ssh_command_test.go`) |
| Long-lived `RegisterSessionSubsystem` without 45s timeout and clean `Server.Stop` drain | Unit + SSH server lifecycle tests | `TestRegisterSessionSubsystemLifecycle`, `TestSessionSubsystemSurvivesPastSubsystemTimeout`, `TestSessionSubsystemDrainsPromptlyOnServerStop` (`internal/component/ssh/session_subsystem_test.go`) |
| Bounded `#<id>`/`!<sid>` protocol, gzip bomb protection, `tree-delta`, coalescing queues | Unit + fuzz tests | `TestCodecFramingAndLimits`, `FuzzDecodeFrame`, `TestConfigTreeDeltaPatchesAndResync`, `TestDashboardDeltaAndCoalescingStreams`, `TestSessionDispatchAndDashboardStreamDeltas` (`internal/component/cli/protocol/`) |
| Fail-closed client `"ze-cli"` opener naming `ze ssh` on legacy routers | SSH subsystem refusal test | `TestOpenCLISubsystemUnsupportedReturnsFix` (`internal/component/cli/sshclient/subsystem_test.go`) |
| End-to-end hub `"ze-cli"` wiring with RBAC, masking, `SupportsConfirm`, audit, and streams | End-to-end SSH subsystem suite | `TestCLISubsystemEndToEndOverSSH`, `TestApplyModelResultLockedUnpacksBatchAndBoundsSteps` (`cmd/ze/hub/cli_subsystem_test.go`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None (within Child 1 scope; interactive `ze cli` / `ze config edit` client cutover and `.ci` operator journey belong to Child 2) | Separate follow-up child spec | `plan/post-release/features/spec-cli-local-render-2-local-client.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/cli-local-render-1-ssh-and-protocol-75e56d92-f982-4768-9def-e8a4020718d8.md` |
| `./le spec review check` | `clean` (`review_gate: OK (24 code files, clean, hashes match tmp/review/cli-local-render-1-ssh-and-protocol-75e56d92-f982-4768-9def-e8a4020718d8.md)`) |
| Rounds | 3 (Run 1 `488cac85` found `code-1`..`code-3` and `doc-1`; Run 2 `34397a08` CLEAN; Run 3 `eb5da900` CLEAN after `code-4` `isPeerDisconnectErr` fix) |
| Reviewer lenses used | logic+wiring, security+bounds+concurrency, docs+design-decisions+ze-go-style, spec-completeness |

### Run 3 (CLEAN)
- Independent `ze-read` reviewer (`34397a08`) verified Run 1 fixes `code-1`..`code-3`, `doc-1`, `./le test weakened check`, `./le repo check`, `## Design documents`, and AC-1..AC-6 CLEAN; after `code-4` (`isPeerDisconnectErr` in `internal/component/cli/protocol/server.go`), fresh independent `ze-read` reviewer (`eb5da900`) verified `server.go`, `"strings"` import in `stream_test.go`, `ze-go-style.md` 7 questions, and framing error retention: **CLEAN (0 blockers, 0 issues)**. All post-fix tests and lints passed (`./internal/component/cli/protocol/` 6.081s, `./internal/component/cli/client/` 21.935s, `./cmd/ze/hub/` 12.238s, `./le go lint run` 0 issues).

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| `code-1` | ISSUE | `ServerSession.gzipEnabled` and `ClientSession.gzipEnabled` were plain `bool`s, racing if `stream.open` preceded `hello` (`gzip: true`) concurrently with stream pushes | `internal/component/cli/protocol/server.go`, `client.go` | Switched `gzipEnabled` to `atomic.Bool` on both types and added `-race` regression test `stream_open_before_hello_gzip_toggle_is_race_free` in `stream_test.go` |
| `code-2` | ISSUE | `ClientSession.call` used a non-blocking `default:` branch on `<-ctx.Done()` when `!existed`, risking a race on `openedStream` and leaked `ClientStream` in `c.streams` | `internal/component/cli/protocol/client.go` | Awaited `res := <-pc.ch` when `!existed` and added `stream_open_cancel_race_with_deliver_ok_no_leak` in `stream_test.go` |
| `code-3` | ISSUE | `RunSSH` had no cross-package non-test caller in `./le repo check` | `internal/component/cli/client/main.go`, `register.go`, `ssh_command_test.go` | Unexported to `runSSH` and updated source anchors in `docs/guide/cli.md` and `docs/features/cli-commands.md` |
| `code-4` | ISSUE | `ServerSession.Run` propagated `io.ErrClosedPipe` when a peer closed the pipe mid-reply in `dispatchFrame` | `internal/component/cli/protocol/server.go` | Added `isPeerDisconnectErr` (`io.EOF`, `io.ErrClosedPipe`, `net.ErrClosed`) in `ServerSession.Run` for `ReadFrame()` and `dispatchFrame()` while preserving framing error returns (`stream_open_cancel_race_with_deliver_ok_no_leak` passes) |
| `doc-1` | ISSUE | `features/cli-commands.md` `Doc review` and `website/changes/fragments/cli-local-render-1-ssh-and-protocol.md` were missing for `ze ssh` | `features/cli-commands.md`, `website/changes/fragments/cli-local-render-1-ssh-and-protocol.md` | Renewed `Doc review` for `2026-12-30` (preserving `2026-11-28`) and created the news fragment with `checked: website/compare/bgp/projects.md, website/compare/nos/security.md` |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/cli/protocol/{messages,session,codec,delta,stream,server,client}.go` + `*_test.go` | Yes | `ls -la` verified all 10 files under `internal/component/cli/protocol/` |
| `internal/component/cli/sshclient/subsystem.go`, `subsystem_test.go` | Yes | `ls -la` verified both files (4879 B, 2604 B) |
| `internal/component/cli/client/{register,main}.go`, `ssh_command_test.go` | Yes | `ls -la` verified all 3 files (4144 B, 62179 B, 6882 B) |
| `internal/component/ssh/{ssh,subsystem,model_lifetime}.go`, `session_subsystem_test.go` | Yes | `ls -la` verified all 4 files (59660 B, 11248 B, 4094 B, 10460 B) |
| `cmd/ze/hub/{service_ssh,cli_subsystem,cli_subsystem_editor,cli_subsystem_streams,cli_subsystem_test}.go` | Yes | `ls -la` verified all 5 files |
| `docs/architecture/{cli,ssh}/README.md`, `docs/guide/cli.md`, `docs/features/cli-commands.md`, `features/cli-commands.md`, `website/changes/fragments/cli-local-render-1-ssh-and-protocol.md` | Yes | `ls -la` verified all 6 doc/feature/fragment files |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | `ze ssh` shares CLI SSH/AI flags, invokes `RunInteractiveWithAI`, refuses `-c` | `register.go` (`init`, `sharedSSHAIFlags`), `main.go` (`runSSH`); `./le test unit pkg path ./internal/component/cli/client/` PASS (21.935s) & `lint` 0 issues after `runSSH` rename |
| AC-2 | `RegisterSessionSubsystem` avoids 45s timeout and drains on `Server.Stop` | `subsystem.go` (`RegisterSessionSubsystem`, `serveSessionSubsystem`, `runSession`), `model_lifetime.go`; `TestRegisterSessionSubsystemLifecycle`, `TestSessionSubsystemSurvivesPastSubsystemTimeout`, `TestSessionSubsystemDrainsPromptlyOnServerStop` PASS (1.726s) & `TestCLISubsystemEndToEndOverSSH` PASS (12.238s) |
| AC-3 | `hello` schema hash match + gzipped `schema.get` | `server.go` (`handleHello`, `handleSchemaGet`), `cli_subsystem.go` (`Hello`, `SchemaGet`, `buildCLISchemaBundle`); `./internal/component/cli/protocol/` PASS (6.081s) & `./cmd/ze/hub/` PASS (12.238s) |
| AC-4 | `config.*` delta patches, RBAC, masking, `SupportsConfirm`, audit | `delta.go` (`ComputeTreeDelta`, `ApplyTreeDelta`), `cli_subsystem_editor.go` (`cliSubsystemEditor`); `./internal/component/cli/protocol/` PASS (6.081s) & `./cmd/ze/hub/` PASS (12.238s) |
| AC-5 | Multiplexed `!<sid>` streams with `MaxActiveStreams` (8), coalescing/ring queues, RBAC | `stream.go` (`streamQueue`), `cli_subsystem_streams.go`; `./internal/component/cli/protocol/` PASS (6.081s, incl. `stream_open_before_hello_gzip_toggle_is_race_free` and `stream_open_cancel_race_with_deliver_ok_no_leak`) & `./cmd/ze/hub/` PASS (12.238s) |
| AC-6 | 64 KiB / 4 MiB / 4 MiB+1 bounds and bad `protocol-version` 3-part `opererr` | `codec.go` (`DecodeFrame`, `EncodeFrame`, `unwrapPayload`), `server.go` (`handleHello`); `TestCodecFramingAndLimits`, `FuzzDecodeFrame` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze ssh --remote ...` -> `runSSH` -> `sshclient.RunInteractiveWithAI` | `internal/component/cli/client/ssh_command_test.go` (`TestZESSHRunsInteractivePTY`) | Verified subprocess PTY test exercises registered `"ssh"` root handler end-to-end |
| `OpenCLISubsystem` -> `"ze-cli"` on `ssh.Server` -> `cmd/ze/hub` `registerCLISubsystem` | `cmd/ze/hub/cli_subsystem_test.go` (`TestCLISubsystemEndToEndOverSSH`) | Verified real SSH dial + `"ze-cli"` subsystem + `protocol.ClientSession` end-to-end (operator `.ci` deferred to Child 2 cutover) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `cmd/ze/hub/cli_subsystem_editor.go` (`cliSubsystemEditor.CandidateLines`, `validationHintsLocked`, `diffGutterLocked`) + `TestCLISubsystemEndToEndOverSSH/editor_lifecycle_and_tree_deltas` |
| A-2 | confirmed | `internal/component/ssh/session_subsystem_test.go` (`TestSessionSubsystemSurvivesPastSubsystemTimeout` verifies survival past 2x `subsystemTimeout` while `RegisterSubsystem` times out) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| CLI guide & feature docs (`ze ssh`) | `docs/guide/cli.md`, `docs/features/cli-commands.md`, `features/cli-commands.md` (`Doc review` 2026-12-30) | Verified `<!-- source: -->` anchors match `runSSH` and `register.go:init` |
| SSH & CLI architecture READMEs | `docs/architecture/ssh/README.md`, `docs/architecture/cli/README.md` | Verified anchors match `subsystem.go`, `model_lifetime.go`, `protocol/*.go` |
| Hub & IPC protocol architecture | `docs/architecture/hub-architecture.md` (hunk), `docs/architecture/api/ipc_protocol.md` (hunk) | Verified anchors match `cli_subsystem*.go` and `protocol/*.go` |
| Comparison pages tied by source anchor | `website/compare/bgp/projects.md`, `website/compare/nos/security.md` | Verified unchanged against Child 1 diff; listed in news fragment `checked` |
