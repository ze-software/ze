# Spec: ssh-ai-1-relay-and-agent

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P3 |
| Subsystem | config-cli |
| Release reason | Post-release opt-in capability (`ze_ai` compile-out gate) adding an SSH-forwarded AI assistant without changing any first-release default path. |
| RFC gaps | - |
| Depends | - |
| Phase | 5/5 |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-20 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Enable an engineer connecting from their laptop with `ze cli` to an air-gapped
Ze router (no internet access, no external DNS, no private CA roots, no LLM API
keys, and zero `ai {}` configuration on the router) to invoke an on-box
`charm.land/fantasy` AI agent using the laptop's configured LLM backend over a
per-session reverse SSH channel.

This MVP spec delivers:

1. Isolated dependency addition of `charm.land/fantasy` (`providers/openaicompat`)
   inside an opt-in `internal/component/ai/runner` sub-package behind `ze_ai`
   **outside** `feature-gates.txt` (linked solely by hand-written
   `cmd/ze/hub/register_ai.go` with `//go:build ze_ssh && ze_ai`, matching
   `ze_fleet_ui` in `docs/architecture/plugin/feature-gates.md`; off by default
   in shipped `ze` and appliance builds; see Choice `C-4`). `runner` declares
   no `yang/`, `RegisterRPCs`, plugin, or command registrar so `pluginimports.go`
   never discovers it into `all.go`.
2. Laptop-side AI profile configuration at `$XDG_CONFIG_HOME/ze/ai.conf`
   (default `~/.config/ze/ai.conf`, owner-only `0600`) with `forward-by-default`
   and `ze cli` GNU option overrides (`--ai-profile`, `--no-ai`, `--ai-endpoint`,
   `--ai-model`) used alongside the existing `--remote <host:port>` flag.
3. Per-session non-secret SSH `Setenv` handshake (`ZE_AI_FORWARD`,
   `ZE_AI_PROVIDER`, `ZE_AI_MODEL`) parsed separately from
   `parseSessionRequest`'s login-abort keys so malformed `ZE_AI_*` disables AI
   forwarding with a warning without blocking ordinary SSH login, and reverse
   SSH channel (`ze-ai-forward@ze-software.com`) carrying HTTP/1.1 and SSE
   streaming requests from the router's Fantasy agent back to the laptop's relay
   handler, where real credentials are injected and the upstream LLM is dialed
   using the laptop's DNS and TLS roots.
4. Router-side Fantasy `openaicompat` agent loop wired to a compact fixed tool
   set (`ze_reference`, `show_skill`, RBAC-checked `ze_execute`, and session
   candidate-editor staging tools `candidate_set`, `candidate_delete`,
   `candidate_diff`, `candidate_validate`) under a strict staging-only
   invariant: no automatic commit ever runs.
5. Verb-first `request ai <prompt>` command declared in an **always-on**
   command-only (`config false`) YANG module
   `internal/component/ai/yang/ze-ai-cmd.yang` with a `ze:rest-of-line` leaf
   for `<prompt>` (zero `ai {}` router configuration root), backed by an
   always-on thin seam (`internal/component/ai` `RegisterRunner` /
   `RegisteredRunner()` and `pluginserver.RegisterRPCs` stub handler answering
   with a clear `opererr` naming `-tags "... ze_ai"` when `RegisteredRunner()`
   is nil, and explaining that an interactive `ze cli` SSH session with AI
   forwarding is required on non-interactive/non-forwarded surfaces). Interactive
   streaming is registered in `internal/component/cli/register_view_ai.go` via
   `RegisterView`, and `cmd/ze/hub/session_factory.go` injects the session
   factory into `Model.viewFactories` so `cli` never imports `internal/component/ai`
   or `charm.land/fantasy`, with `Ctrl+C` cancellation and clean teardown on
   SSH disconnect.
6. Operator guide (`docs/guide/ssh-ai-assistant.md`) carrying the architecture
   diagram from `docs/architecture/ai-assistant.md` and end-to-end deterministic
   tests using an in-process fake OpenAI-compatible HTTP server.

Multi-turn interactive chat (`request ai chat`), native `anthropic` and `openai`
providers, and full RBAC kill-switch/audit polish live in the follow-up spec
`plan/post-release/features/spec-ssh-ai-2-interactive-tui-and-providers.md`.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform boundaries, single command registry, compile tags
  → Constraint: Always-on code MUST NOT import `ze_ai`-gated packages; reach the agent only through a nil-able seam or registry filled by `init()`.
- [ ] `docs/architecture/ai-assistant.md` - Planned architecture, diagram, SSH handshake, laptop config, compact tool set, and facts
  → Decision: Zero `ai {}` configuration is required on the router; credentials and outbound LLM access stay exclusively on the engineer's laptop.
  → Constraint: The router opens no TCP listening port for AI forwarding; traffic rides the per-session `ze-ai-forward@ze-software.com` reverse SSH channel.
- [ ] `docs/architecture/mcp/overview.md` - Existing inbound MCP server and command-registry tool reuse
  → Constraint: This feature complements inbound MCP rather than replacing or altering the MCP HTTP listener.
- [ ] `docs/architecture/plugin/feature-gates.md` - Compile-out feature gates, "What stays ungated on purpose" (`bfd/api`), and "Dependent gates and dependent files" (`ze_fleet_ui`)
  → Constraint: Keep `internal/component/ai` (nil-able seam + command-only `yang/ze-ai-cmd.yang` + always-on absent-build stub handler) always-on with zero Fantasy imports, and keep `internal/component/ai/runner` (Fantasy machinery, no schema/RPC/plugin registration) opt-in outside `feature-gates.txt` via `cmd/ze/hub/register_ai.go` (`//go:build ze_ssh && ze_ai`), add `ze_ai` to `internal/le/go/lint/matrix.go`, and prove symbol absence with `go tool nm`.
- [ ] `docs/architecture/cli/command-verbs.md` - Canonical verb selection
  → Constraint: An AI prompt invokes tools and may stage edits, so it uses canonical verb `request` (`request ai <prompt>`), never a bare `ai` root or a read verb.
- [ ] `docs/architecture/cli/command-namespacing.md` - Offline `--flag` register vs daemon grammar
  → Constraint: `--ai-profile`, `--no-ai`, `--ai-endpoint`, and `--ai-model` belong solely to the offline `ze cli` client and MUST NOT be sent to the daemon as CLI flags.
- [ ] `docs/architecture/config/yang-config-design.md` - Terminal key conventions
  → Constraint: `Ctrl+C` cancels the active AI turn without quitting the editor; `Ctrl+D` on an empty line exits back to the previous mode.
- [ ] `docs/guide/config-editor.md` - Per-session candidate editor lifecycle, history drain, and secret masking
  → Constraint: Session shutdown MUST cancel and join any active AI worker before releasing the editor or store; candidate edits MUST keep secret leaves masked.

**Key insights:**
- Reuses `vendor/charm.land/ssh/agent.go`'s `ContextKeyConn` + `OpenChannel` reverse-channel pattern instead of enabling `tcpip-forward` TCP ports.
- Reuses `internal/component/cli/sshclient/terminal.go`'s pre-shell `Setenv` handshake pattern for non-secret metadata only.
- Reuses `internal/component/aihelp`, `internal/plugins/skills`, `internal/component/command`, and the session candidate editor in-process rather than going over an HTTP MCP listener.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/cli/sshclient/terminal.go` - `RunInteractive` dials the daemon, requests a PTY, sends `ZE_CONFIG_NAME` and `ZE_CLI_MODE` via `session.Setenv` before `session.Shell()`, and manages `SIGWINCH`.
- [ ] `internal/component/cli/sshclient/client.go` - Defines SSH client `Credentials`, `ze.ssh.*` env vars, dialing, and raw command helpers.
- [ ] `internal/component/cli/client/main.go` - Entrypoint for `ze cli` (`runBGP`), defining `--remote <host:port>`, `--user`, `-c`, and `--format`, and launching interactive or `-c` sessions.
- [ ] `internal/component/ssh/ssh.go` - Embedded `charm.land/ssh` server creating per-session Bubble Tea models in `teaHandler` with strict teardown ownership (aborts SSH login on `parseSessionRequest` errors).
- [ ] `internal/component/ssh/session.go` - `parseSessionRequest` and `parseSessionEnvFlag` parsing RFC 4254 `env` requests into `SessionRequest`.
- [ ] `internal/component/cli/register_view_dashboard.go` - Existing `RegisterView(viewSpec{...})` seam for registering interactive TUI views without hardcoding dispatch inside `Model`.
- [ ] `internal/component/cli/view_registry.go` - Defines unexported `viewSpec` (so `RegisterView` callers must live inside `package cli`) and `ViewInfo` for hub injection via `Model.viewFactories`.
- [ ] `cmd/ze/hub/session_factory.go` - Builds SSH session Bubble Tea models in `buildSessionModelFactory` and injects view factories without coupling `cli` to other components.
- [ ] `internal/core/ipc/yang/ze-system-cmd.yang` - Example command-only (`config false`) YANG module declaring free-text arguments via `ze:rest-of-line`.
- [ ] `vendor/charm.land/ssh/agent.go` - Shows how `charm.land/ssh` accesses `gossh.Conn` via `s.Context().Value(ContextKeyConn)` and opens server-to-client channels via `sshConn.OpenChannel`.
- [ ] `internal/component/mcp/tools.go` - Existing MCP tool dispatch wrapping `CommandInfo`, `aihelp`, and the command dispatcher.
- [ ] `internal/component/aihelp/aihelp.go` - `Build` assembles the live machine-readable `Reference` snapshot from registries and YANG schemas.
- [ ] `internal/plugins/skills/main.go` - Embeds five Markdown guides (`ze`, `ze-diagnostics`, `ze-config`, `ze-commands`, `ze-agent`) served by `show skill | limit name <name>`.
- [ ] `internal/component/config/environment.go` - `ResolveConfigPath` resolves user configuration under `$XDG_CONFIG_HOME/ze/<name>` (default `~/.config/ze/`).
- [ ] `internal/le/go/lint/matrix.go` - Lint flavor matrix covering opt-in build tags outside `feature-gates.txt` (such as `ze_fleet_ui`).
- [ ] `feature-gates.txt` - Declares default-on compile-out `ze_<feature>` tags for shipped builds (`ze_ai` stays outside this manifest).
- [ ] `go.mod` - Go 1.27.5 with Charmbracelet TUI/SSH modules; does not yet include `charm.land/fantasy`.

**Behavior to preserve:**
- `ze cli` connects normally when no `~/.config/ze/ai.conf` exists or when `--no-ai` is passed, sending no `ZE_AI_*` environment keys and opening no reverse channel handler.
- Existing `ze cli` connecting to a router built without `ze_ai` continues to function identically for all operational and editing commands.
- Existing `ZE_CONFIG_NAME`, `ZE_CLI_MODE`, `ZE_CLI_RENDER`, `ZE_ANSWER_FRAME`, and `ZE_CLI_WIDTH` session env contracts remain unchanged.
- Existing MCP server (`ze_mcp`) remains unchanged.
- `ze` built without `ze_ai` links zero `charm.land/fantasy` or `internal/component/ai/runner` symbols (the always-on `internal/component/ai` seam, `ze-ai-cmd.yang`, and refusal RPC handler stay linked with zero Fantasy imports).

**Behavior to change:**
- `ze cli` loads `~/.config/ze/ai.conf` (when present), accepts `--ai-profile`, `--no-ai`, `--ai-endpoint`, and `--ai-model`, sends non-secret `ZE_AI_*` metadata when forwarding is active, and handles incoming `ze-ai-forward@ze-software.com` SSH channels.
- The router's SSH server passes session `ZE_AI_*` metadata and a bounded reverse-channel dialer callback into the session factory when the client declared `ZE_AI_FORWARD=1`.
- The session CLI/editor exposes `request ai <prompt>` via the always-on `internal/component/ai` seam/schema and a new `RegisterView` registration file inside `package cli` (factory injected by `cmd/ze/hub/session_factory.go`); when `runner` is linked (`ze_ai`) and forwarding is active, it runs the compact tool loop via `charm.land/fantasy`, streams output and tool steps, stages candidate edits, displays `show config diff`, and never commits automatically.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| SSH PTY + `Setenv` handshake | `internal/component/cli/sshclient/terminal.go` `RunInteractive` | Sends `ZE_CONFIG_NAME` and `ZE_CLI_MODE` via RFC 4254 Section 6.4 `Setenv` before `session.Shell()` | Extends: sends non-secret `ZE_AI_FORWARD`, `ZE_AI_PROVIDER`, and `ZE_AI_MODEL` on the same pre-shell path |
| SSH session env parser | `internal/component/ssh/session.go` `parseSessionRequest`, `parseSessionEnvFlag` | Parses `ZE_CONFIG_NAME`, `ZE_CLI_MODE`, and exec-only keys; any error returned to `teaHandler` aborts SSH login | Extends alongside: adds separate `parseSessionAIForward(environ)` so malformed `ZE_AI_*` disables AI forwarding with a warning banner and never blocks ordinary SSH login |
| Interactive CLI view registration | `internal/component/cli/register_view_dashboard.go` `RegisterView`, `view_registry.go` `viewSpec`, `cmd/ze/hub/session_factory.go` | Registers interactive TUI views inside `package cli` (`viewSpec` is unexported) and injects concrete factories via `Model.viewFactories` from the hub orchestrator | Extends: adds always-on `internal/component/cli/register_view_ai.go` (`ViewKeyAI`) and injects the session AI factory in `cmd/ze/hub/session_factory.go` so `cli` never imports `internal/component/ai` or `charm.land/fantasy` |
| Command-only YANG `ze:rest-of-line` | `internal/core/ipc/yang/ze-system-cmd.yang` | Declares `config false` RPC commands that accept free-text arguments with `ze:rest-of-line` | Extends: adds always-on `internal/component/ai/yang/ze-ai-cmd.yang` for `request ai <prompt>` with zero `ai {}` config root |
| `charm.land/ssh` reverse channel | `vendor/charm.land/ssh/agent.go` `ForwardAgentConnections` | Opens server-to-client channels on `ContextKeyConn` via `sshConn.OpenChannel` | Extends: uses the same `ContextKeyConn` + `OpenChannel` pattern for `ze-ai-forward@ze-software.com` with no router TCP listener |
| XDG client config directory | `internal/component/config/environment.go` `ResolveConfigPath` | Resolves user files under `$XDG_CONFIG_HOME/ze/<name>` (default `~/.config/ze/`) | Extends: reads laptop AI profiles from `$XDG_CONFIG_HOME/ze/ai.conf` |
| Shared command dispatcher + `aihelp` + skills | `internal/component/command`, `internal/component/aihelp/aihelp.go` `Build`, `internal/plugins/skills/main.go` `skillFS` | Provides structured command execution, live reference snapshot, and five embedded workflow guides | Extends: calls them in-process from the compact agent tool bridge without opening an MCP HTTP port |
| Interactive candidate config editor | `internal/component/cli` (`docs/guide/config-editor.md`) | Provides per-session candidate tree, `show config diff`, YANG validation, secret masking, and `commit confirmed` | Extends: `candidate_set`, `candidate_delete`, `candidate_diff`, and `candidate_validate` mutate only the session's candidate tree and never auto-commit |
| Operator RBAC & audit | `internal/component/authz/README.md` | Enforces per-profile `run` and `edit` permissions on commands and config edits | Extends: tool invocations execute under the authenticated SSH operator's identity and profile |
| Compile-out feature gates | `docs/architecture/plugin/feature-gates.md` ("What stays ungated on purpose" & "Dependent gates and dependent files"), `internal/le/go/lint/matrix.go` | Keeps nil-able contract/seam packages always-on (`bfd/api`) and opt-in non-discovered machinery outside `feature-gates.txt` (`ze_fleet_ui`), linked by hand-written `//go:build` files in `cmd/ze/hub` and covered by the lint matrix | Extends: keeps `internal/component/ai` (seam + `yang/ze-ai-cmd.yang` + absent-build refusal RPC) always-on, and keeps `internal/component/ai/runner` (Fantasy machinery, no schema/RPC/plugin registrar) opt-in outside `feature-gates.txt` via `cmd/ze/hub/register_ai.go` (`//go:build ze_ssh && ze_ai`) |
| Inbound MCP server | `internal/component/mcp/tools.go`, `docs/architecture/mcp/overview.md` | Exposes Streamable HTTP MCP listener for external clients dialing the router | Does not apply: inbound HTTP MCP requires an external client connecting into the router, which this air-gapped outbound design avoids |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | system door | "A compile tag is a boundary, and code MUST NOT reach across it." | agrees | `internal/component/ai` stays always-on as a zero-Fantasy nil-able seam; `internal/component/ai/runner` holds `charm.land/fantasy` behind opt-in `ze_ai` outside `feature-gates.txt` |
| `ai/doors/system.md` | One schema, one command registry, every interface | system door | "Adding a command to one interface by hand is the defect." | agrees | `request ai` is declared once in always-on `internal/component/ai/yang/ze-ai-cmd.yang` (`config false`, `ze:rest-of-line`), registered via `pluginserver.RegisterRPCs`, and wired to TUI streaming via `internal/component/cli/register_view_ai.go` + `cmd/ze/hub/session_factory.go` (`Model.viewFactories`) with zero manual completion tables |
| `docs/architecture/cli/command-verbs.md` | The axis: does the command change the system | architecture doc | "`request` is the general word for a change that none of them names." | agrees | AI turns invoke tools and may stage edits, so the command uses canonical verb `request` (`request ai <prompt>`) |
| `docs/architecture/plugin/feature-gates.md` | What stays ungated on purpose | architecture doc | "that contract package stays off the manifest and always-on, and only the machinery gates." | agrees | `internal/component/ai` (nil-able `Runner` seam + command-only `yang/ze-ai-cmd.yang` + absent-build refusal handler) stays always-on with zero Fantasy imports, while only `internal/component/ai/runner` gates |
| `docs/architecture/plugin/feature-gates.md` | Dependent gates and dependent files | architecture doc | "Every tag in `feature-gates.txt` is set by every shipped `ze` build" | agrees | `internal/component/ai/runner` registers no plugin, schema, RPC, or command (matching `ze_fleet_ui`), so `pluginimports.go` never discovers it into `all.go`; `cmd/ze/hub/register_ai.go` (`//go:build ze_ssh && ze_ai`) links it, and `internal/le/go/lint/matrix.go` lints both flavors (see Choice `C-4`) |
| `docs/architecture/le-tooling.md` | Design decisions | derived subsystem page (2026-12-14) | "For Codex CLI, use the in-process adapter" | agrees | Unrelated Codex CLI hook decision; this spec only adds a `ze_ai` flavor row to `internal/le/go/lint/matrix.go` |
| `docs/contributing/running-commands.md` | Design decisions | derived subsystem page (2026-12-07) | "Every Go command le starts" | agrees | Unrelated `GOTMPDIR` cache-drive decision; this spec only adds a `ze_ai` flavor row to `internal/le/go/lint/matrix.go` |
| `docs/contributing/running-commands.md` | Design decisions | derived subsystem page (2026-12-07) | "The age floor below which" | agrees | Unrelated build-cache age floor decision; this spec only adds a `ze_ai` flavor row to `internal/le/go/lint/matrix.go` |
| `docs/architecture/ai-assistant.md` | Facts | architecture doc | "`internal/component/cli/sshclient/terminal.go` sends `ZE_CONFIG_NAME` and `ZE_CLI_MODE` via `session.Setenv` before calling `session.Shell()` in `RunInteractive`" | agrees | `ZE_AI_*` metadata rides the same pre-shell `Setenv` path |
| `docs/architecture/ai-assistant.md` | Facts | architecture doc | "`vendor/charm.land/ssh/agent.go` obtains the underlying `gossh.Conn` from `s.Context().Value(ContextKeyConn).(gossh.Conn)` and opens server-to-client channels with `sshConn.OpenChannel(agentChannelType, nil)`" | agrees | Router opens `ze-ai-forward@ze-software.com` channels on the session `gossh.Conn` with no TCP port |
| `docs/architecture/ai-assistant.md` | Facts | architecture doc | "`charm.land/fantasy` (`github.com/charmbracelet/fantasy`) is Apache-2.0 licensed, splits LLM backends into `providers/openaicompat`, `providers/openai`, `providers/anthropic`, `providers/google`, `providers/bedrock`, `providers/azure`, and `providers/openrouter`, and supports `WithBaseURL` and `WithHTTPClient` options on providers" | agrees | Phase 0 pins `charm.land/fantasy` and settles the exact `openaicompat.WithHTTPClient` signature and `vendor/` size (see `C-3` in Choices for Thomas) |
| `docs/architecture/hub-architecture.md` | Design decisions | derived subsystem page (2026-12-13) | "Start interfaces first, then configured" | agrees | Zero router ai {} config; SSH startup and interface/routing apply ordering stay unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | derived subsystem page (2026-12-13) | "Start eligible routing protocols in" | agrees | Zero router ai {} config; SSH startup and interface/routing apply ordering stay unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | derived subsystem page (2026-12-13) | "Start configured SSH without waiting" | agrees | Zero router ai {} config; SSH startup and interface/routing apply ordering stay unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | derived subsystem page (2026-12-13) | "Stagger eligible routing protocol starts" | agrees | Zero router ai {} config; SSH startup and interface/routing apply ordering stay unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | derived subsystem page (2026-12-14) | "The three ordering decisions of" | agrees | Zero router ai {} config; SSH startup and interface/routing apply ordering stay unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | derived subsystem page (2026-12-14) | "Order BGP in the routing configuration" | agrees | Zero router ai {} config; SSH startup and interface/routing apply ordering stay unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-08-21) | "The pipe wins: a command path" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-11-30) | "A pipe operation works on the answer of the command before it. It" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-01) | "When BGP graceful restart is" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-06) | "output, a record holding scalar" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-08) | "declared pipes away from sibling" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-06) | "Interface admin state (`up`/`down`), MTU" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-08) | "stay: they change the machine's" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-07) | "Each operational subject owns one" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-07) | "are standard pipe commands" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-07) | "fits the terminal horizontally" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-08) | "Identity-keyed maps no longer exist" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-11-24) | "`peer` vs `address` field names" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-17) | "Uniform route payload shape and" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-09) | "keys declares one default" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-09) | "When the one word typed after" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-09) | "A word left over after a command's" | agrees | `request ai` declares its free-text prompt leaf with `ze:rest-of-line` in `internal/component/ai/yang/ze-ai-cmd.yang` so no prompt word is left over or ignored |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-10) | "Every command declares, for each" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-10) | "On `show bgp` and `show bgp rib`" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-13) | "Before the first release Ze owes" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-10) | "A command may not register a" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-11) | "A configured object whose name" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-12) | "is an IP form and only an" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-12) | "is pre-processing: it narrows" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-14) | "The BGP peers are their own subject" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-14) | "`show bgp peer` answers the peer" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-14) | "answers the BGP summary as" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-14) | "the state cell of each peer" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-15) | "names the configured peer" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-17) | "Every operational JSON key and" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-19) | "On `show bgp peer`, the default" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-19) | "Thomas said (voice-transcribed) “we also" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-19) | "selects peers in remote AS" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-19) | "On `show bgp peer`, `name` selects" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | derived subsystem page (2026-11-23) | "modifies an existing config" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/api/architecture.md` | Design decisions | derived subsystem page (2026-11-23) | "Everything on the bus is a participant" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/api/architecture.md` | Design decisions | derived subsystem page (2026-11-23) | "A `send > to` list written on" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/api/architecture.md` | Design decisions | derived subsystem page (2026-11-23) | "A `receive > from` list limits" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/api/architecture.md` | Design decisions | derived subsystem page (2026-11-23) | "A send and a receive allow-list" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/api/architecture.md` | Design decisions | derived subsystem page (2026-11-23) | "What is written on the participant" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/api/architecture.md` | Design decisions | derived subsystem page (2026-11-23) | "The bus does not arbitrate between" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/api/architecture.md` | Design decisions | derived subsystem page (2026-11-23) | "One display shows every registered" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/api/architecture.md` | Design decisions | derived subsystem page (2026-11-24) | "Keep allowing plaintext gNMI on" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/api/architecture.md` | Design decisions | derived subsystem page (2026-12-04) | "Route distribution that is not" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/api/architecture.md` | Design decisions | derived subsystem page (2026-12-08) | "An origin NLRI that carries an" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/api/architecture.md` | Design decisions | derived subsystem page (2026-12-08) | "The dissemination role graph is" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/api/architecture.md` | Design decisions | derived subsystem page (2026-12-14) | "An API config session (REST, gRPC" | agrees | AI candidate edits stage changes in the operator session without full-snapshot overwrite or auto-commit |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-01) | "we should use/store the hash" | agrees | This spec adds no router YANG module; existing YANG precompilation and cache checks stay unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-01) | "A fresh download generates the" | agrees | This spec adds no router YANG module; existing YANG precompilation and cache checks stay unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-02) | "The interactive CLI and config" | agrees | AI turn cancellation uses Ctrl+C without quitting the editor; empty Ctrl+D exits cleanly |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-10-12) | "The settings a client gives feature" | agrees | This spec adds no router YANG module or client config leaf |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-11-24) | "BGP BFD leaves (`strict`, `hold-down`" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-11-24) | "BFD client grammar across BGP" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-08) | "A session editor (SSH, attached" | agrees | AI edits stay in the operator session candidate tree; existing session verbs and adoption rules are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-08) | "The adoption offer is by identity" | agrees | AI edits stay in the operator session candidate tree; existing session verbs and adoption rules are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-08) | "Adopting requires the `config set`" | agrees | AI edits stay in the operator session candidate tree; existing session verbs and adoption rules are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-08) | "Only the sessions of the same" | agrees | AI edits stay in the operator session candidate tree; existing session verbs and adoption rules are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-09) | "The config editor's session verbs" | agrees | AI edits stay in the operator session candidate tree; existing session verbs and adoption rules are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-11) | "The allow and deny source lists" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-11) | "WireGuard, whose socket the kernel" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-11) | "`policy { address-group <name> }`" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-11) | "Refuse the commit: a deny, drop" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-11) | "One keyword, `none`, may stand" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-11) | "A deny, drop or reject rule whose" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-11) | "is superseded where it refuses a blocking rule naming a gro" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-12) | "Every named definition a config" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-12) | "An address group names each source" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-12) | "A list may name a defined empty" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-12) | "Keep `address-group` with `cidr`, `port-group`" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-12) | "A nonempty group with no address" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-12) | "The longest matching prefix wins" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-12) | "Equal-length matches on both service" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-12) | "A management access change that" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-12) | "Protect the entire `policy` root" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-12) | "Investigate chained set lookups and" | agrees | Unrelated IPsec/XFRM set-lookup decision; unchanged by this spec |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-12) | "An address group has at most" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-12) | "An address group `url` accepts" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-12) | "Use the group-level `invert yes`" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-12) | "`invert yes` applies to `cidr`" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-14) | "The 2026-12-12 row above is narrowed" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-18) | "{ address-pair-group <name> {" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-18) | "Add `external` as a 6th mutually" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-20) | "The two 2026-12-18 rows above" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-11-23) | "A commit fails when it configures" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-11-23) | "A configuration that holds such" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-11-23) | "The VPP firewall verifier, not" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-11-23) | "Every data-plane selector names the" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-11-23) | "BGP egress next-hop rewriting belongs" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-12-04) | "Egress export chains configure next-hop" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-11-23) | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged`" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-11-23) | "Within an export chain, explicit" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-12-04) | "Explicit next-hop addresses in" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-11-23) | "Auto-appended trailing `next-hop:auto` applies only" | agrees | Unrelated BGP next-hop decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-11-23) | "Every automatic filter-chain member Ze" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-11-26) | "Ze always starts. The configuration" | agrees | Zero router ai {} config and compile-out ze_ai seam keep boot and plugin failure handling unchanged |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-11-26) | "The rule of 2026-11-23 above" | agrees | Zero router ai {} config and compile-out ze_ai seam keep boot and plugin failure handling unchanged |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-11-29) | "The two rows of 2026-11-26 above" | agrees | Zero router ai {} config and compile-out ze_ai seam keep boot and plugin failure handling unchanged |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-11-30) | "Each plugin registers its own" | agrees | Zero router ai {} config and compile-out ze_ai seam keep boot and plugin failure handling unchanged |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-11-30) | "When a plugin whose `mandatory`" | agrees | Zero router ai {} config and compile-out ze_ai seam keep boot and plugin failure handling unchanged |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-12-14) | "Keep existing plugin failure handling" | agrees | Zero router ai {} config and compile-out ze_ai seam keep boot and plugin failure handling unchanged |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-11-30) | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-12-18) | "The two reactor commands that" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-12-01) | "An incomplete BGP peer definition" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-12-01) | "An accepted configuration commit retries" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-12-04) | "A firewall term's `source-address` and" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-11-28) | "Table-0 MPLS ingress pushes flow" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-12-09) | "Ze provides the built-in `admin`" | agrees | Built-in admin and read-only profiles govern AI tool execution; no separate profile store is added |
| `docs/architecture/core-design.md` | Design decisions | derived subsystem page (2026-12-11) | "A BGP prefix-list entry may name" | agrees | Unrelated subsystem decision; this spec adds zero router config or dataplane changes and leaves this path untouched |
| `docs/architecture/cli/command-completion.md` | Design decisions | derived subsystem page (2026-12-10) | "key that declares a value" | agrees | Preserved; limit-key completion behavior is unchanged by this spec |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived subsystem page (2026-11-23) | "Every engine operation names the" | agrees | Unrelated plugin-process protocol decision; ze_ai does not change the bus or ExaBGP process protocol |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived subsystem page (2026-11-25) | "Engine-to-plugin event delivery never drops" | agrees | Unrelated plugin-process protocol decision; ze_ai does not change the bus or ExaBGP process protocol |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived subsystem page (2026-11-28) | "At boot, a plugin that only an" | agrees | Unrelated plugin-process protocol decision; ze_ai does not change the bus or ExaBGP process protocol |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived subsystem page (2026-12-06) | "Narrow exception to the 2026-11-23" | agrees | Unrelated plugin-process protocol decision; ze_ai does not change the bus or ExaBGP process protocol |
| `docs/architecture/web-interface.md` | Design decisions | derived subsystem page (2026-11-24) | "No default: refuse to start Looking" | agrees | Unrelated web, looking-glass, or TLS listener decision; unchanged by this spec |
| `docs/architecture/web-interface.md` | Design decisions | derived subsystem page (2026-11-24) | "Login form + session cookie (matching" | agrees | Unrelated web, looking-glass, or TLS listener decision; unchanged by this spec |
| `docs/architecture/web-interface.md` | Design decisions | derived subsystem page (2026-11-24) | "Gate the JSON API under the same" | agrees | Unrelated web, looking-glass, or TLS listener decision; unchanged by this spec |
| `docs/architecture/web-interface.md` | Design decisions | derived subsystem page (2026-11-24) | "Enforce each authenticated user's RBAC" | agrees | Unrelated web, looking-glass, or TLS listener decision; unchanged by this spec |
| `docs/architecture/web-interface.md` | Design decisions | derived subsystem page (2026-11-30) | "A browser that presents no credential" | agrees | Unrelated web, looking-glass, or TLS listener decision; unchanged by this spec |
| `docs/architecture/web-interface.md` | Design decisions | derived subsystem page (2026-11-30) | "The shared-secret authentication mode, and" | agrees | Unrelated web, looking-glass, or TLS listener decision; unchanged by this spec |
| `docs/architecture/web-interface.md` | Design decisions | derived subsystem page (2026-11-30) | "The looking glass is a public" | agrees | Unrelated web, looking-glass, or TLS listener decision; unchanged by this spec |
| `docs/architecture/web-interface.md` | Design decisions | derived subsystem page (2026-11-30) | "The RFC 8522 API follows the" | agrees | Unrelated web, looking-glass, or TLS listener decision; unchanged by this spec |
| `docs/architecture/config/syntax.md` | Design decisions | derived subsystem page (2026-12-04) | "The short form at the edge of" | agrees | Preserved; existing display collapsing, inactive-key, and config-edit rules stay unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | derived subsystem page (2026-12-04) | "A list the printer groups into" | agrees | Preserved; existing display collapsing, inactive-key, and config-edit rules stay unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | derived subsystem page (2026-12-05) | "A validation hint whose line" | agrees | Preserved; existing display collapsing, inactive-key, and config-edit rules stay unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | derived subsystem page (2026-12-05) | "A deactivated list entry never" | agrees | Preserved; existing display collapsing, inactive-key, and config-edit rules stay unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | derived subsystem page (2026-12-08) | "`ze config edit -f` refuses a" | agrees | Preserved; existing display collapsing, inactive-key, and config-edit rules stay unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | derived subsystem page (2026-12-18) | "`connection md5` of a BGP peer" | agrees | Preserved; existing display collapsing, inactive-key, and config-edit rules stay unchanged |
| `docs/architecture/storage-backends.md` | Design decisions | derived subsystem page (2026-12-01) | "Configuration restore uses the active" | agrees | Unrelated storage/restore decision; AI keeps no persistent state and writes no restart marker |
| `docs/architecture/storage-backends.md` | Design decisions | derived subsystem page (2026-12-01) | "During a live configuration restore" | agrees | Unrelated storage/restore decision; AI keeps no persistent state and writes no restart marker |
| `docs/architecture/storage-backends.md` | Design decisions | derived subsystem page (2026-12-01) | "Keep the BGP graceful-restart marker" | agrees | Unrelated storage/restore decision; AI keeps no persistent state and writes no restart marker |
| `docs/architecture/fleet-config.md` | Design decisions | derived subsystem page (2026-11-23) | "A reload that changes the certificate" | agrees | Unrelated fleet decision; this spec leaves fleet code, config, and build tags unchanged |
| `docs/architecture/fleet-config.md` | Design decisions | derived subsystem page (2026-11-25) | "Thomas chose “Allow first provisioning" | agrees | Unrelated fleet decision; this spec leaves fleet code, config, and build tags unchanged |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived subsystem page (2026-12-01) | "With no daemon running, a command" | agrees | Unrelated external-plugin query decision; ze_ai is an in-process component behind a compile-out seam |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | derived subsystem page (2026-12-19) | "`ze_exabgp` is a dependent gate" | agrees | Unrelated ExaBGP gate decision; ze_ai is an independent compile-out gate |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived subsystem page (2026-11-23) | "The looking glass may serve plain" | agrees | Unrelated web, looking-glass, or TLS listener decision; unchanged by this spec |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived subsystem page (2026-11-23) | "The web and looking glass use" | agrees | Unrelated web, looking-glass, or TLS listener decision; unchanged by this spec |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived subsystem page (2026-11-26) | "A certificate that cannot be" | agrees | Unrelated web, looking-glass, or TLS listener decision; unchanged by this spec |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived subsystem page (2026-11-30) | "In `open` mode the RFC 8522 API" | agrees | Unrelated web, looking-glass, or TLS listener decision; unchanged by this spec |
| `docs/architecture/resolve.md` | Design decisions | derived subsystem page (2026-12-14) | "Ze itself never reads or uses" | agrees | Unrelated DNS resolv.conf decision; router performs no DNS resolution for the forwarded AI assistant |
| `docs/architecture/address-group-owner.md` | Design decisions | derived subsystem page (2026-12-11) | "Replace `firewall domain-group` with an" | agrees | Unrelated address-group decision; unchanged by this spec |
| `docs/architecture/address-group-owner.md` | Design decisions | derived subsystem page (2026-12-14) | "Move the bounded change log for" | agrees | Unrelated address-group decision; unchanged by this spec |
| `docs/architecture/fleet-interface.md` | Design decisions | derived subsystem page (2026-11-25) | "The proposed alarm defaults apply" | agrees | Unrelated fleet decision; this spec leaves fleet code, config, and build tags unchanged |
| `docs/architecture/fleet-interface.md` | Design decisions | derived subsystem page (2026-11-25) | "Thomas chose the following rule" | agrees | Unrelated fleet decision; this spec leaves fleet code, config, and build tags unchanged |
| `docs/architecture/fleet-interface.md` | Design decisions | derived subsystem page (2026-11-25) | "When a critical alarm becomes" | agrees | Unrelated fleet decision; this spec leaves fleet code, config, and build tags unchanged |
| `docs/architecture/fleet-interface.md` | Design decisions | derived subsystem page (2026-11-25) | "For Force complete on a staged" | agrees | Unrelated fleet decision; this spec leaves fleet code, config, and build tags unchanged |
| `docs/architecture/fleet-interface.md` | Design decisions | derived subsystem page (2026-11-25) | "Thomas chose “Add the device" | agrees | Unrelated fleet decision; this spec leaves fleet code, config, and build tags unchanged |
| `docs/architecture/fleet-interface.md` | Design decisions | derived subsystem page (2026-12-07) | "Do not build the fleet interface" | agrees | Unrelated fleet decision; this spec leaves fleet code, config, and build tags unchanged |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Laptop: `$XDG_CONFIG_HOME/ze/ai.conf` plus `ze cli` flags (`--ai-profile`, `--no-ai`, `--ai-endpoint`, `--ai-model`).
- SSH transport: RFC 4254 `env` requests (`ZE_AI_FORWARD`, `ZE_AI_PROVIDER`, `ZE_AI_MODEL`) before `shell`, plus server-initiated SSH channel `ze-ai-forward@ze-software.com` carrying HTTP/1.1 with SSE streaming.
- Router CLI: operator types `request ai <prompt>` inside an authenticated interactive session.

### Transformation Path
1. `ze cli` reads `ai.conf`, resolves active profile (flags override file), validates `base-url` scheme (`http` or `https`) and `model`, registers `HandleChannelOpen("ze-ai-forward@ze-software.com")` on the SSH client connection, and sends non-secret `ZE_AI_*` `Setenv` fields.
2. Router SSH server runs `parseSessionAIForward(environ)` separately from `parseSessionRequest` (`internal/component/ssh/session.go`) to validate `ZE_AI_FORWARD=1`, `ZE_AI_PROVIDER`, and `ZE_AI_MODEL` (disabling AI forwarding with a warning banner on malformed or oversized values without blocking ordinary SSH login), builds a session-scoped reverse-channel `DialContext`, and attaches it to the session model.
3. Operator runs `request ai <prompt>`; Ze routes the always-on YANG-declared `request ai` command (with `ze:rest-of-line` prompt leaf) to its registered handler in `internal/component/ai`. When `RegisteredRunner()` is nil (`!ze_ai` build), it returns a clear `opererr` naming `-tags "... ze_ai"`. On non-interactive or non-AI-forwarded surfaces (REST, gRPC, MCP, `ze cli -c`, SSH without `ZE_AI_FORWARD=1`), it returns a clear `opererr` explaining that an interactive `ze cli` SSH session with AI forwarding is required. In an active interactive forwarded session, `internal/component/cli/register_view_ai.go` runs the factory injected by `cmd/ze/hub/session_factory.go` (`Model.viewFactories[ViewKeyAI]`), which invokes `ai.RegisteredRunner()` (`internal/component/ai/runner`) creating a Fantasy `openaicompat` provider with placeholder base URL `http://ze-ai-relay.invalid/v1` and a custom `http.Client` using the reverse-channel `DialContext`.
4. Laptop relay handler reads the HTTP/1.1 request from the SSH channel, rewrites scheme/host/path onto the active profile's `base-url`, strips any incoming `Authorization` or `x-api-key` header, injects the credential from `api-key-env` (if configured), dials the LLM using the laptop's DNS and TLS trust store, and streams the HTTP/SSE response back over the channel.
5. Fantasy executes compact tool calls in-process on the router (`ze_reference`, `show_skill`, `ze_execute`, `candidate_set`, `candidate_delete`, `candidate_diff`, `candidate_validate`), capping step count and tool-output bytes.
6. Final answer and `show config diff` print in the session; edits remain staged in the candidate tree until the operator runs `commit` or `commit confirmed`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Laptop `ze cli` ↔ Router SSH server | RFC 4254 `Setenv` (non-secret metadata) and `ze-ai-forward@ze-software.com` reverse SSH channel carrying HTTP/1.1 + SSE | Yes (`TestZeCLIAISessionHandshakeAndRelay`, `TestReverseAIChannelDialerRoundTripAndCancel`) |
| Laptop relay ↔ Upstream LLM | Standard Go `http.Client` using laptop DNS, TLS roots, and `api-key-env` credential | Yes (`TestRelayStripsAuthAndPreventsSSRF`, `TestRelayStreamsSSEChunks`) |
| Router SSH session ↔ `ze_ai` runner | Nil-able seam in always-on `internal/component/ai` filled by `internal/component/ai/runner` `init()` via `cmd/ze/hub/register_ai.go` (`//go:build ze_ssh && ze_ai`) | Yes (`TestBuildTag_AI_PresentLinksAgent`, `TestBuildTag_AI_AbsentBinaryDropsFantasySymbols`) |
| `ze_ai` tool bridge ↔ Command dispatcher / candidate editor | In-process calls under the authenticated SSH operator's identity and RBAC profile, with read-only `ze_execute` plus interactive `[y/N]` confirmation for operational action commands | Yes (`TestSSHAIEndToEndStagesCandidateWithoutCommit`, `TestHubAIToolBridgeExecuteReadOnlyAllowlist`, `TestHubAIToolBridgeExecuteActionConfirmation`, `TestSSHAIActionCommandRequiresInteractiveConfirm`) |

### Changed-Wire Census

**Search evidence:** Ran `grep -rn "ZE_AI_\|ze-ai-forward" internal/ cmd/ docs/ plan/` on 2026-12-20; zero existing matches. Positive control: `ZE_CLI_MODE` is produced in `internal/component/cli/sshclient/terminal.go` and consumed in `internal/component/ssh/ssh.go`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| SSH `Setenv` keys `ZE_AI_FORWARD`, `ZE_AI_PROVIDER`, `ZE_AI_MODEL` | writer | `internal/component/cli/sshclient/` (`RunInteractive` handshake helper) | New keys; grep returned zero existing matches | New additive fields; omitted when AI forwarding is disabled |
| SSH `Setenv` keys `ZE_AI_FORWARD`, `ZE_AI_PROVIDER`, `ZE_AI_MODEL` | reader | `internal/component/ssh/` (session env reader feeding `teaHandler`) | New keys; grep returned zero existing matches | Ignored by older routers built without `ze_ai`; strictly validated when present |
| SSH reverse channel `ze-ai-forward@ze-software.com` (HTTP/1.1 + SSE) | writer (channel opener / HTTP client) | `internal/component/ssh/` + `internal/component/ai/runner/` (custom `http.Transport.DialContext`) | New channel type; grep returned zero existing matches; mirrors `auth-agent@openssh.com` in `vendor/charm.land/ssh/agent.go` | Opened only when `ZE_AI_FORWARD=1` and user runs `request ai` |
| SSH reverse channel `ze-ai-forward@ze-software.com` (HTTP/1.1 + SSE) | reader (channel handler / HTTP relay) | `internal/component/cli/sshclient/` (`HandleChannelOpen` relay) | New channel type; grep returned zero existing matches | Rewrites destination to laptop `base-url`, strips router auth headers, injects laptop credential |

### Integration Points
- `internal/component/cli/sshclient/terminal.go` `RunInteractive` - registers channel handler and sends `ZE_AI_*` before `session.Shell()`.
- `internal/component/cli/client/main.go` - loads `ai.conf` and parses offline GNU flags.
- `internal/component/ssh/session.go` `parseSessionAIForward` - parses `ZE_AI_*` separately from `parseSessionRequest` so malformed hints disable AI with a warning and never block SSH login.
- `internal/component/ssh/ssh.go` `teaHandler` - passes validated `ZE_AI_*` metadata, any warning banner, and reverse-channel dialer hook to the session model factory.
- `internal/component/cli/register_view_ai.go` - always-on `RegisterView` registration (`ViewKeyAI`, unexported `viewSpec` inside `package cli`); `Model` owns async worker lifetime and `Ctrl+C` cancel, exposing candidate-staging callbacks to the hub-injected factory.
- `cmd/ze/hub/session_factory.go` - injects the concrete AI view factory into `Model.viewFactories[cli.ViewKeyAI]` using `ai.RegisteredRunner()` and session forwarding callbacks (keeping `cli` free of `internal/component/ai` and `charm.land/fantasy` per Section 19).
- `internal/component/ai` and `internal/component/ai/yang/ze-ai-cmd.yang` (new, always-on, zero Fantasy imports) - owns the nil-able `Runner` seam, command-only `config false` `request ai` YANG schema (`ze:rest-of-line`), and `pluginserver.RegisterRPCs` stub handler (answering `ze_ai` absent when `RegisteredRunner() == nil`).
- `internal/component/ai/runner` (new, opt-in `ze_ai`, no `yang/` or RPC/plugin registrar) - Fantasy `openaicompat` runner, reverse-channel HTTP transport, and compact tool bridge, calling `ai.RegisterRunner` from `init()`.
- `cmd/ze/hub/register_ai.go` - hand-written `//go:build ze_ssh && ze_ai` blank import of `internal/component/ai/runner` (outside `feature-gates.txt`, matching `ze_fleet_ui`).
- `internal/le/go/lint/matrix.go` - adds `ze_ai` to the `capability` flavor and a dedicated `ai` flavor.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | `TestZeCLIAISessionHandshakeAndRelay`, `TestSSHAIEndToEndStagesCandidateWithoutCommit` |
| No unintended coupling (components stay isolated) | Yes | `./le arch tier check` clean; `internal/component/cli` imports zero `ai`/`fantasy`; `all.go` omits `ai/runner`; `TestBuildTag_AI_AbsentBinaryDropsFantasySymbols` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `aihelp.Build`, `show skill`/`skills`, `command.Verbs`/`PipeOperatorCatalog`, candidate `Editor`, and `ssh.ContextKeyConn` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Streaming HTTP/SSE relay (`ai_relay.go`) uses bounded chunk buffer without buffering whole responses |
| Registration over hardcoding, outbound | Yes | `ai/runner` registers into `ai` seam from `init()`; `ai` registers `ze-ai:request` from `init()`; `cli/register_view_ai.go` calls `RegisterView` |
| Registration over hardcoding, inbound | Yes | Zero existing AI channel/env enumerations; `ai/runner` follows opt-in `ze_fleet_ui` pattern outside `feature-gates.txt` |

### Laptop Configuration Schema (`$XDG_CONFIG_HOME/ze/ai.conf`)

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `forward-by-default` | boolean | `false` | When `true`, `ze cli` automatically enables AI forwarding using `default-profile` unless `--no-ai` is passed |
| `default-profile` | string | empty | Profile name selected when `--ai-profile` is omitted |
| `profile <name> type` | enum (`openai-compatible`) | required | Backend protocol family (`anthropic` and `openai` added in Spec 2) |
| `profile <name> base-url` | URL string (`http://` or `https://`) | required | Upstream LLM endpoint dialed from the laptop only; never sent to the router |
| `profile <name> model` | string (1..128 bytes, no control chars) | required | Model identifier passed to Fantasy via `ZE_AI_MODEL` |
| `profile <name> api-key-env` | env var name | empty | Name of a laptop environment variable holding the bearer token; read only on the laptop and never sent to the router |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `charm.land/fantasy` (`providers/openaicompat`) supports custom `WithBaseURL` and `WithHTTPClient` (or equivalent transport injection) at a pinnable release compatible with Go 1.27.5 | Public package docs via web search (`docs/architecture/ai-assistant.md` Facts) | Need a thin `http.RoundTripper` wrapper or revisit stdlib OpenAI-compatible client | Phase 0 `go.mod` pin and `go doc` check | confirmed |
| A-2 | `vendor/` and binary size delta of `charm.land/fantasy` importing only `providers/openaicompat` is acceptable for `ze_ai` builds | Modular `providers/` package layout in Fantasy | Fall back to minimal stdlib OpenAI-compatible client (~400 LOC) | Phase 0 `go mod vendor` size measurement before Phase 1 | confirmed |
| A-3 | `ze cli` and the router both control their SSH library (`golang.org/x/crypto/ssh` client and `charm.land/ssh` server), allowing custom `ze-ai-forward@ze-software.com` channel registration without modifying `vendor/charm.land/ssh` | `vendor/charm.land/ssh/agent.go` reads `ContextKeyConn` directly as `gossh.Conn` | Would require a minimal seam on `charm.land/ssh` | `TestReverseAIChannelRoundTrip` (`TestZeCLIAISessionHandshakeAndRelay`) | confirmed |
| A-4 | Small local models (8B–32B) succeed reliably with the 7-tool compact set and YANG validation feedback returned directly from `candidate_set` | Design analysis in conversation | May need tighter system prompt or fewer tools | Manual smoke test + deterministic fake-LLM multi-step test (`TestCandidateToolsNeverAutoCommit`) | confirmed |
| A-5 | `ai.conf` is stored strictly on the laptop with no `ai {}` YANG module needed on the router | Thomas's design request in conversation | N/A (owner direction) | Verified by absence of router `ai` YANG changes (`test/plugin/ssh-ai-absent-build.ci` + `TestSSHAIEndToEndStagesCandidateWithoutCommit`) | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Candidate-editor state race or stuck goroutine when an AI turn runs concurrently with user input or SSH disconnect | `go test -race` failure or hanging `Server.Stop` | Run AI turn on a single session-owned worker with cancellable context; marshal candidate mutations onto the editor loop; join worker on `Model.Close()` |
| R-2 | Router-supplied headers or crafted paths attempt SSRF or credential leakage through the laptop relay | Test sending `Authorization` header or `..` / absolute URL in channel request | Relay strictly strips `Authorization`/`x-api-key`/`Host`, rejects non-relative paths or path escapes outside `base-url`, and refuses redirects to a different origin |
| R-3 | Runaway tool-call loop or huge command output exhausts context window or memory | Turn stalls or consumes excess RAM | Hard cap on tool steps per turn (default 12, range 1..50), per-tool output byte cap (default 32 KiB), and overall turn deadline (default 120s) |
| R-4 | SSE streaming stalls due to buffering across SSH channel or `http.Transport` | Tokens appear all at once at turn end | Flush on every SSE event chunk on the relay side and disable response buffering |
| R-5 | World-readable `ai.conf` or API key accidentally echoed into logs or `ZE_AI_*` | `ze cli` startup check or transcript test | Warn/refuse if `ai.conf` has group/other permissions; never read or forward API keys in `Setenv`; mask secrets in tool outputs and logs |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Only `ze_ai`-enabled interactive `request ai` calls; ordinary SSH logins, editor commits, and non-`ze_ai` builds are unaffected (unless `ssh.go` env handling fails open or leaks goroutines, caught by race/disconnect tests). |
| How is it reverted? | Revert the feature commits (and Phase 0 `go.mod`/`vendor/` commit); zero persistent config or store format changes exist on the router. |
| Who else touches this path? | `internal/component/ssh`, `internal/component/cli`, and `internal/component/cli/sshclient` are shared with SSH login and config-editor work; check `git status` and avoid modifying unrelated concurrent edits. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze cli` with `ai.conf` (`forward-by-default true`) | → | `sshclient` sends `ZE_AI_*` and handles `ze-ai-forward@ze-software.com` | `TestZeCLIAISessionHandshakeAndRelay` |
| Router SSH session receiving `ZE_AI_FORWARD=1` + `request ai <prompt>` | → | `ze_ai` seam → Fantasy `openaicompat` agent → reverse channel → fake LLM | `TestSSHAIEndToEndStagesCandidateWithoutCommit` |
| Build without `ze_ai` tag | → | Always-on stub reports `ze_ai` absent; zero Fantasy symbols linked | `TestBuildTag_AI_AbsentBinaryDropsFantasySymbols` |
| `Ctrl+C` or SSH disconnect during active turn | → | Cancels turn context, closes reverse channel, joins worker | `TestSSHAIInterruptAndDisconnectCleansUp` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Laptop has `$XDG_CONFIG_HOME/ze/ai.conf` with `forward-by-default true` and valid `openai-compatible` profile; operator runs `ze cli --remote <host:port>` | `ze cli` selects `default-profile`, registers the `ze-ai-forward@ze-software.com` channel handler, and sends `ZE_AI_FORWARD=1`, `ZE_AI_PROVIDER`, and `ZE_AI_MODEL` (never `base-url` or API key) | `--no-ai` suppresses forwarding completely; missing `ai.conf` proceeds silently with no AI forwarding because it is optional |
| AC-2 | Operator passes `--ai-profile <name>`, `--ai-endpoint <url>`, or `--ai-model <id>`, or router receives malformed `ZE_AI_*` metadata | Valid client overrides apply to that session only; malformed explicit client flags fail before dialing with plain cause and fix. On the router, malformed/unknown `ZE_AI_*` disables AI forwarding for that session and displays a warning banner without blocking ordinary SSH login | None: malformed explicit client options must fail before connecting, and bad AI hints must never lock out SSH management access |
| AC-3 | Operator runs `request ai <prompt>` on a `ze_ai`-enabled router with forwarding active (or invokes it on a non-interactive / non-forwarded surface) | In an interactive forwarded SSH session, router opens a `ze-ai-forward@ze-software.com` channel on the operator's `gossh.Conn` (zero TCP listening ports opened on the router); laptop relay rewrites destination to `base-url`, strips incoming auth headers, injects laptop `api-key-env` token, and streams HTTP/SSE back. Non-interactive or non-forwarded surfaces (REST, gRPC, MCP, `ze cli -c`, SSH without `ZE_AI_FORWARD=1`) return a clear `opererr` explaining that an interactive `ze cli` SSH session with AI forwarding is required | None: no fallback direct outbound dial from the router is permitted |
| AC-4 | Fake LLM requests `ze_reference`, `show_skill`, or read-only `ze_execute` tool calls | Router runs each tool in-process under the authenticated SSH operator's identity and RBAC profile, truncates output past the byte cap, and feeds results back to the LLM | RBAC-denied commands return a permission error to the model rather than executing |
| AC-5 | Fake LLM requests `candidate_set` / `candidate_delete` / `candidate_diff` / `candidate_validate` | Changes land strictly in the session's candidate config tree with secret leaves masked; router displays `show config diff` after the turn completes and does NOT commit | Validation errors are returned to the model so it may revise the staged edit before the turn ends |
| AC-6 | Operator presses `Ctrl+C` or drops SSH during an in-flight streaming LLM call | Active turn context is cancelled, the reverse SSH channel closes, the laptop cancels its upstream HTTP request, the editor stays usable on `Ctrl+C`, and `Model.Close()` joins the worker cleanly | None: no orphaned goroutines or open channels may survive turn end or disconnect |
| AC-7 | `ze` is compiled without `ze_ai` | Build succeeds, `ze cli` connects normally, `request ai <prompt>` reaches the always-on `internal/component/ai` stub handler and answers that this build omits `ze_ai` with rebuild guidance naming `-tags "... ze_ai"`, and `go tool nm` shows zero `charm.land/fantasy` or `internal/component/ai/runner` symbols | None: any leaked Fantasy or `runner` symbol defeats compile-out |
| AC-8 | Laptop relay receives malformed path, absolute URL, or redirect to a different origin | Relay returns HTTP 400 or 403 with a plain-text refusal naming the rejected path, URL, or cross-origin redirect, leaving credentials unforwarded and opening no foreign dial | Same-origin HTTP redirects within `base-url` remain allowed when the credential stays on the same origin |
| AC-9 | Operator reads `docs/guide/ssh-ai-assistant.md` | Guide exists, includes the architecture diagram matching `docs/architecture/ai-assistant.md`, documents `~/.config/ze/ai.conf`, all `ze cli` AI flags, `request ai <prompt>`, security properties, and `ze_ai` build tag | None: documentation and diagram are explicit deliverables requested by Thomas |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs `ze cli --remote router:2222` with `ai.conf` configured for local Ollama | `ai.conf` loader → `sshclient.RunInteractive` (`Setenv` + reverse handler) → router `teaHandler` | `TestZeCLIAISessionHandshakeAndRelay` |
| 2 | Asks `request ai add BGP peer 192.0.2.2 AS 65002` inside the editor | `request ai` → `ze_ai` Fantasy agent → reverse channel → fake LLM → `candidate_set` + `candidate_validate` + `candidate_diff` → diff printed, uncommitted | `TestSSHAIEndToEndStagesCandidateWithoutCommit` |
| 3 | Presses `Ctrl+C` mid-stream to abort a slow response | `Ctrl+C` → cancels turn context → closes SSH channel → cancels laptop HTTP request → editor prompt returns intact | `TestSSHAIInterruptAndDisconnectCleansUp` |
| 4 | Connects to a minimal `ze` binary built without `ze_ai` | `ze cli` connects normally → `request ai` returns clear `ze_ai` absent message → `nm` confirms zero Fantasy symbols | `TestBuildTag_AI_AbsentBinaryDropsFantasySymbols` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestAIConfigLoadAndValidate` | Parses `ai.conf`, enforces `http`/`https` URL, rejects unknown profile/control chars/dash-leading flags, handles absent file | PASS (`internal/component/cli/client`) |
| `TestRelayStripsAuthAndPreventsSSRF` | Strips incoming `Authorization`/`x-api-key`, injects laptop `api-key-env`, rejects foreign host/absolute URL/cross-origin redirect | PASS (`internal/component/cli/sshclient`) |
| `TestRelayStreamsSSEChunks` | Verifies incremental SSE chunk forwarding without full-body buffering | PASS (`internal/component/cli/sshclient`) |
| `TestCompactToolBridgeOutputCapAndMasking` | Verifies `ze_reference`, `show_skill`, `ze_execute`, output truncation, and secret masking | PASS (`internal/component/ai/runner`) |
| `TestCandidateToolsNeverAutoCommit` | Verifies `candidate_set`/`delete`/`diff`/`validate` modify candidate only and leave running config untouched | PASS (`internal/component/ai/runner`) |
| `TestAgentStepAndDeadlineCaps` | Verifies loop terminates cleanly at max steps and turn deadline | PASS (`internal/component/ai/runner`) |
| `TestSetenvValidationRefusesBadMetadata` | Verifies `parseSessionAIForward` disables AI forwarding and emits a warning on unknown provider, invalid `ZE_AI_FORWARD`, or oversized `ZE_AI_MODEL` while ordinary SSH login still succeeds | PASS (`internal/component/ssh`) |
| `TestRequestAINonInteractiveSurfaceRefusal` | Verifies `request ai` answers cleanly with an `opererr` on REST, gRPC, MCP, `ze cli -c`, and non-forwarded SSH sessions | PASS (`internal/component/ai`) |
| `TestBuildTag_AI_PresentLinksAgent` | `//go:build ze_ssh && ze_ai` verifies `ai.RegisteredRunner()` is non-nil | |
| `TestBuildTag_AI_AbsentBinaryDropsFantasySymbols` | `//go:build !ze_ai` verifies via `go tool nm` that zero `charm.land/fantasy` or `internal/component/ai/runner` symbols link, while `request ai` answers cleanly with the `ze_ai`-absent `opererr` | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Max tool steps per turn | `1..50` (default `12`) | `50` | `0` | `51` |
| Tool output byte cap | `1024..262144` (default `32768`) | `262144` | `1023` | `262145` |
| Turn deadline (seconds) | `5..600` (default `120`) | `600` | `4` | `601` |
| `ZE_AI_MODEL` length (bytes) | `1..128` | `128` | `0` | `129` |
| Concurrent reverse channels per session | `1..4` | `4` | N/A | `5` (rejected cleanly) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `TestZeCLIAISessionHandshakeAndRelay` | `internal/component/cli/sshclient/` | Full SSH client-to-server handshake, reverse channel HTTP/SSE round-trip to in-process fake LLM | PASS |
| `TestSSHAIEndToEndStagesCandidateWithoutCommit` | `cmd/ze/hub/` (`ze_ssh && ze_ai`) | Full `request ai <prompt>` tool loop stages BGP peer edit, prints `show config diff`, leaves running config unchanged | PASS |
| `TestSSHAIInterruptAndDisconnectCleansUp` | `internal/component/ssh/` | `Ctrl+C` and abrupt SSH drop cancel upstream HTTP request and leave zero leaked goroutines | PASS |
| `TestHubAIToolBridgeExecuteReadOnlyAllowlist` | `cmd/ze/hub/` (`ze_ssh \|\| ze_web`) | Verifies `ze_execute` runs finite read-only verbs (`show`, `resolve`) directly and unconditionally refuses `commit`, `request commit`, `request data config commit`, recursive `request ai`, `set`/`delete`, `monitor`, `\| save` (`LocalOnly`), and `\| log` | PASS |
| `TestHubAIToolBridgeExecuteActionConfirmation` | `cmd/ze/hub/` (`ze_ssh \|\| ze_web`) | Verifies eligible `RoleAction` verbs fail closed with nil confirmer, skip execution when denied, and execute once when approved | PASS |
| `TestSSHAIActionCommandRequiresInteractiveConfirm` | `cmd/ze/hub/` (`ze_ssh && ze_ai`) | End-to-end SSH/Fantasy test verifying `[y/N]` prompt denies `clear` on `'n'` and executes `flush` once on `'y'` | PASS |
| `TestAIViewConfirmActionApproveDenyAndCancel` | `internal/component/cli/` | Verifies secret redaction in `[y/N]` prompt, deny on `'n'`/`Esc`/`Enter`, approve on `'y'`, `Ctrl+C` turn cancel, and `Model.Close()` worker join | PASS |
| `ssh-ai-absent-build` | `test/plugin/ssh-ai-absent-build.ci` | Verifies normal CLI behavior and clear absent-feature refusal when built without `ze_ai` (80/80 under `stress-repro`) | PASS |

### Interop Tests (Scope: protocol)
N-A: This spec defines a Ze-internal SSH channel (`ze-ai-forward@ze-software.com`) between Ze's own `ze cli` and Ze's SSH server, not an IETF routing protocol exchanged with FRR or BIRD. Plain OpenSSH `ssh -R` interop is tracked under `C-2` in Choices for Thomas.

## Subsystems changed
- `internal/component/ai` - Always-on zero-Fantasy seam package (nil-able `Runner` seam, command-only `yang/ze-ai-cmd.yang` with `config false` and `ze:rest-of-line`, and `pluginserver.RegisterRPCs` stub answering `ze_ai` absent when no runner is registered), plus new opt-in `ze_ai` `runner/` sub-package (no `yang/`, RPC, or plugin registrar) holding Fantasy `openaicompat`, reverse-channel HTTP transport, compact Ze tool bridge, and system prompt
- `internal/component/ssh` - Reverse SSH channel opener and separate `parseSessionAIForward` metadata forwarding (non-fatal warning on malformed hints) to the session factory
- `internal/component/cli` - Always-on `register_view_ai.go` (`RegisterView` inside `package cli`), `Model.viewFactories[ViewKeyAI]` wiring, candidate-editor staging callbacks, streaming output, and `Ctrl+C`/close cancellation
- `internal/component/cli/sshclient` - Reverse `ze-ai-forward@ze-software.com` channel HTTP/SSE relay, header stripping, laptop API-key injection, and `Setenv` handshake
- `internal/component/cli/client` - Laptop `$XDG_CONFIG_HOME/ze/ai.conf` loader and GNU `--ai-profile`, `--no-ai`, `--ai-endpoint`, `--ai-model` flags alongside `--remote <host:port>`
- `cmd/ze/hub` - Hand-written `//go:build ze_ssh && ze_ai` blank import of `internal/component/ai/runner` (`register_ai.go`), `session_factory.go` factory injection, and present/absent build-tag tests
- `internal/le/go/lint` - Add `ze_ai` to `capability` flavor and dedicated `ai` flavor in `matrix.go` (matching `ze_fleet_ui`)

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | Always-on command-only (`config false`) `internal/component/ai/yang/ze-ai-cmd.yang` declaring `request ai` with a `ze:rest-of-line` prompt leaf; zero `ai {}` router configuration root |
| YANG validation constraints | Yes | `ze:rest-of-line` leaf length/control-char bounds on prompt input; no router config constraints |
| YANG custom validators | No | Command-only schema; no config validators |
| CLI commands/flags | Yes | Offline GNU flags on `ze cli` (`internal/component/cli/client`); `request ai <prompt>` registered from always-on `internal/component/ai/yang/ze-ai-cmd.yang` and wired interactively via `internal/component/cli/register_view_ai.go` + `cmd/ze/hub/session_factory.go` |
| CLI grammar (keyword before value) | Yes | Uses canonical verb `request ai <prompt>` with `ze:rest-of-line` (`docs/architecture/cli/command-verbs.md`, `docs/architecture/api/commands.md`); offline flags follow GNU syntax (`ai/rules/cli.md`) |
| Editor autocomplete | Yes | Derived automatically from `internal/component/ai/yang/ze-ai-cmd.yang` with zero manual completion tables |
| Functional test for new RPC/API | Yes | `TestZeCLIAISessionHandshakeAndRelay`, `TestSSHAIEndToEndStagesCandidateWithoutCommit`, `test/cli/ssh-ai-absent-build.ci` |
| Pipe completeness | N-A | Interactive streaming turn inside the editor; no structured table/pipe payload in this MVP |
| Env var registration | Yes | `ZE_AI_FORWARD`, `ZE_AI_PROVIDER`, `ZE_AI_MODEL` are SSH channel session fields (matching `ZE_CLI_MODE` in `terminal.go`, not daemon process env vars) |
| Doctor check for runtime dependencies | No | Zero router-side files, sockets, ports, certs, or kernel modules introduced; laptop `ai.conf` errors report directly at `ze cli` startup with exact fix |
| Doctor code per problem class | No | Client startup and relay refusals use `opererr` plain-word problem/why/fix messages; no daemon boot dependency |
| Prometheus counters/metrics | No | Optional follow-up after Spec 2 if operators want per-router AI turn counters |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not a BGP family change |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/ai-first.md` (renders `docs/features.md`) once implemented |
| 2 | Config syntax changed? | No | Router config syntax unchanged; laptop `ai.conf` documented in `docs/guide/ssh-ai-assistant.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` (`ze cli` flags and `request ai`) |
| 4 | API/RPC added/changed? | No | No new REST/gRPC/MCP endpoint |
| 5 | Plugin added/changed? | No | Implemented as a `ze_ai`-gated component, not a bus plugin |
| 6 | Has a user guide page? | Yes | `docs/guide/ssh-ai-assistant.md` (new, carrying the ASCII architecture diagram) and cross-link from `docs/guide/ai-agent.md` |
| 7 | Wire format changed? | Yes | `docs/architecture/ai-assistant.md` documents `ZE_AI_*` and `ze-ai-forward@ze-software.com` |
| 8 | Plugin SDK/protocol changed? | No | `pkg/` untouched |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | No RFC requirement changed |
| 10 | Test infrastructure changed? | No | Uses standard Go tests and `.ci` harness |
| 11 | Affects daemon comparison? | No | Not tracked in `docs/comparison.md` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ai-assistant.md` and `docs/architecture/README.md` |
| 13 | Route metadata keys added/changed? | N-A | No route metadata change |
| 14 | Prometheus counters added/changed? | No | None added |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | Update `docs/guide/ssh-ai-assistant.md` and `docs/architecture/plugin/feature-gates.md` if `ze_ai` requires narrative mention |
| 16 | Any changed source file referenced by existing doc source anchors? | No | Run `./le spec citation anchors spec plan/post-release/features/spec-ssh-ai-1-relay-and-agent.md` after writing and verify `docs/guide/config-editor.md` / `docs/architecture/mcp/overview.md` stay accurate |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Cross-link `docs/guide/ai-agent.md` to `docs/guide/ssh-ai-assistant.md` so inbound MCP vs outbound SSH forwarding is clear |

## Design presentation

### What changes

An engineer connecting to an air-gapped Ze router via `ze cli` automatically
forwards their laptop's LLM profile (`~/.config/ze/ai.conf`) over a per-session
reverse SSH channel (`ze-ai-forward@ze-software.com`). Inside the router's
interactive CLI or config editor, `request ai <prompt>` runs a `ze_ai`-gated
`charm.land/fantasy` (`providers/openaicompat`) agent that inspects state using
Ze's existing `aihelp`, bundled skills, and RBAC-checked command dispatcher,
stages configuration edits in the operator's candidate tree, prints
`show config diff`, and leaves `commit` / `commit confirmed` to the human. No
`ai {}` router configuration, no API keys on the router, no internet access on
the router, and no extra listening TCP ports are required.

### Before and after

1. **Connecting to an air-gapped router:** Before, engineers had to expose an
   inbound MCP HTTP listener on the router and connect an external AI client to
   it. After, `ze cli --remote router.mgmt:2222` reads `~/.config/ze/ai.conf`
   on the laptop, sends non-secret `ZE_AI_*` hints, and opens zero TCP ports on
   the router.
2. **Changing a router setting with AI help:** Before, no on-box AI command
   existed in the editor. After, typing `request ai add BGP peer 192.0.2.2 AS 65002`
   streams tool calls and reasoning, stages the peer in the operator's candidate
   config, prints `show config diff`, and waits for the operator to type
   `commit` or `commit confirmed`.
3. **Minimal appliance builds:** Before, no `ze_ai` gate existed. After, a
   binary built without `ze_ai` omits `charm.land/fantasy` completely and
   answers `request ai` with a plain message naming the `ze_ai` build tag.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Router-side `ai {}` YANG config dialing an OOB server directly | Requires storing config/CA/endpoints on every router and does not let engineers bring their own laptop model or personal credentials; can be added later as a separate opt-in spec if serial-console AI is ever needed |
| Loopback `ssh -R` (`tcpip-forward`) TCP port forwarding | Opens a shared loopback TCP socket on the router where concurrent engineers can collide and other local processes can reach the forwarded port |
| Exposing all generated MCP tool schemas to the LLM | Too large for local 8B–32B model context windows; a 7-tool compact set wrapping `aihelp`, `skills`, `ze_execute`, and candidate staging works reliably |
| Running Fantasy purely inside `ze cli` on the laptop | Keeps zero Fantasy code on the router, but lacks direct in-process access to the session's candidate editor, secret masking, and future OOB/serial-console reuse |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Commit safety in the AI agent | (a) Strictly staging-only: AI edits candidate config and prints `show config diff`; human always types `commit` / `commit confirmed` (recommended); (b) Allow AI to request a one-key interactive commit confirmation prompt | (a) approved by Thomas (2026-12-20): "yes, I agree with your suggestions" |
| C-2 | Plain OpenSSH `ssh -R` reverse forwarding | (a) Defer plain OpenSSH `ssh -R` and support only `ze cli`'s per-session `ze-ai-forward@ze-software.com` channel in Spec 1 (recommended); (b) Also enable loopback-only `tcpip-forward` in `internal/component/ssh` | (a) approved by Thomas (2026-12-20): "yes, I agree with your suggestions" |
| C-3 | Unverified `charm.land/fantasy` dependency fact (`docs/architecture/ai-assistant.md` Facts): "`charm.land/fantasy` (`github.com/charmbracelet/fantasy`) is Apache-2.0 licensed, splits LLM backends into `providers/openaicompat`, `providers/openai`, `providers/anthropic`, `providers/google`, `providers/bedrock`, `providers/azure`, and `providers/openrouter`, and supports `WithBaseURL` and `WithHTTPClient` options on providers" — settled in Phase 0 when pinning the module in `go.mod` and measuring `vendor/` size | (a) Confirm exact pinned version, `openaicompat.WithHTTPClient` signature, and `vendor/` size in Phase 0 before writing Phase 1; if `vendor/` impact is too heavy, substitute a small stdlib OpenAI-compatible client (recommended); (b) Mandate stdlib OpenAI-compatible client up front and skip Fantasy | (a) approved by Thomas (2026-12-20): "yes, I agree with your suggestions" |
| C-4 | Build-tag placement for `ze_ai` (`docs/architecture/plugin/feature-gates.md`): `feature-gates.txt` rows are default-on in every shipped `ze` and appliance build, whereas non-discovered machinery tags outside it (like `ze_fleet_ui`) are opt-in | (a) Keep always-on `internal/component/ai` seam + `yang/ze-ai-cmd.yang` + absent-build refusal RPC, and keep `internal/component/ai/runner` (Fantasy machinery, no schema/RPC/plugin registrar) **opt-in outside `feature-gates.txt`** via `cmd/ze/hub/register_ai.go` (`//go:build ze_ssh && ze_ai`) so default shipped `ze` and appliance binaries stay free of `charm.land/fantasy` (recommended); (b) Put `internal/component/ai` and `internal/component/ai/runner` into `feature-gates.txt` so `ze_ai` ships default-on in every `ze` and appliance build | (a) approved by Thomas (2026-12-20): "yes, I agree with your suggestions" |

## Implementation Steps

1. **Phase 0: Dependency pin and footprint check** -- Add `charm.land/fantasy` (`providers/openaicompat`) in its own isolated commit (`go.mod`, `go.sum`, `vendor/` only, per `ai/META-DECISIONS-SITUATIONAL.md`) and record exact `vendor/` and binary size delta against `A-1` / `A-2` / `C-3`.
   - Verify: `go mod vendor` succeeds and `openaicompat` options match `docs/architecture/ai-assistant.md`.
2. **Phase 1: Wiring & two-package opt-in `ze_ai` split (MANDATORY FIRST)** -- Keep always-on `internal/component/ai` (nil-able `Runner` seam, command-only `yang/ze-ai-cmd.yang` with `config false` and `ze:rest-of-line`, and `pluginserver.RegisterRPCs` stub answering `ze_ai` absent when nil) with zero Fantasy imports. Create `internal/component/ai/runner` (no `yang/`, RPC, or plugin registrar) outside `feature-gates.txt`, blank-import it in hand-written `cmd/ze/hub/register_ai.go` (`//go:build ze_ssh && ze_ai`), add `ze_ai` to `capability` and an `ai` flavor in `internal/le/go/lint/matrix.go`, run `./le repo update`, and write failing wiring tests.
   - Tests: `TestBuildTag_AI_PresentLinksAgent`, `TestBuildTag_AI_AbsentBinaryDropsFantasySymbols`.
   - Verify: `./le repo update` puts `internal/component/ai` and its `yang/` in `all.go` and does NOT put `internal/component/ai/runner` there; absent build links zero Fantasy or `runner` symbols while `request ai` answers cleanly naming `ze_ai`.
3. **Phase 2: Laptop `ai.conf`, `ze cli` flags, and reverse SSH channel relay** -- Implement `$XDG_CONFIG_HOME/ze/ai.conf` parsing/validation, `--ai-profile` / `--no-ai` / `--ai-endpoint` / `--ai-model` flags alongside `--remote <host:port>`, `Setenv` handshake, and `HandleChannelOpen("ze-ai-forward@ze-software.com")` HTTP/SSE relay with header stripping and SSRF checks.
   - Tests: `TestAIConfigLoadAndValidate`, `TestRelayStripsAuthAndPreventsSSRF`, `TestRelayStreamsSSEChunks`, `TestZeCLIAISessionHandshakeAndRelay`.
4. **Phase 3: Router SSH opener, Fantasy `openaicompat` runner, and compact tool bridge** -- Add `parseSessionAIForward` separately from `parseSessionRequest` in `internal/component/ssh/session.go` (non-fatal warning on malformed `ZE_AI_*`), build reverse-channel `http.Transport.DialContext`, wrap Fantasy `openaicompat` with step/byte/deadline caps, and implement `ze_reference`, `show_skill`, `ze_execute`, and candidate staging tool interfaces.
   - Tests: `TestSetenvValidationRefusesBadMetadata`, `TestRequestAINonInteractiveSurfaceRefusal`, `TestCompactToolBridgeOutputCapAndMasking`, `TestAgentStepAndDeadlineCaps`, `TestCandidateToolsNeverAutoCommit`.
5. **Phase 4: Session CLI/editor integration & teardown** -- Add always-on `internal/component/cli/register_view_ai.go` (`RegisterView` inside `package cli`) and inject the session AI factory in `cmd/ze/hub/session_factory.go` (`Model.viewFactories[cli.ViewKeyAI]`), keeping `cli` free of `internal/component/ai` and `charm.land/fantasy`, with streaming output, candidate-editor marshaling, secret masking, `Ctrl+C` cancellation, and worker join in `Model.Close()`.
   - Tests: `TestSSHAIEndToEndStagesCandidateWithoutCommit`, `TestSSHAIInterruptAndDisconnectCleansUp`, `test/cli/ssh-ai-absent-build.ci`.
6. **Phase 5: Operator documentation and diagram** -- Write `docs/guide/ssh-ai-assistant.md` carrying the architecture diagram from `docs/architecture/ai-assistant.md`, cross-link `docs/guide/ai-agent.md`, update `docs/guide/command-reference.md`, and add source anchors to `docs/architecture/ai-assistant.md`.
   - Verify: `./le doc consistency` reports no errors on the new/edited pages.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-9 demonstrated with concrete test or doc artifact |
| Feature completeness | All 4 user stories pass end-to-end |
| Correctness | Laptop relay rewrites destination strictly to `base-url` and preserves SSE chunk streaming |
| Naming | GNU `--ai-*` flags only on offline `ze cli`; canonical `request ai` verb inside session; lowercase kebab-case `ai.conf` keys |
| Data flow | Zero API keys or `base-url` ever sent in SSH `Setenv` or router logs |
| Operator errors and doctor codes | Every `ze cli` flag, `ai.conf`, relay, and absent-`ze_ai` refusal states problem, why, and exact fix |
| Rule: `ai/rules/plugins.md` | `ze_ai` absent build leaves zero Fantasy symbols and breaks zero other features |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Isolated `charm.land/fantasy` dependency commit | `git show --stat` shows only `go.mod`, `go.sum`, `vendor/` |
| `ze_ai` gate and absent-build proof | `go test -tags ... ./cmd/ze/hub -run TestBuildTag_AI_` |
| Reverse-channel relay and E2E fake-LLM tests | Scoped `go test` on `internal/component/ai`, `internal/component/ssh`, `internal/component/cli`, `internal/component/cli/sshclient`, `internal/component/cli/client` |
| Operator guide with architecture diagram | Read `docs/guide/ssh-ai-assistant.md` and run `./le doc consistency` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Credential isolation | API keys never cross SSH `Setenv`, never appear in router logs, and router-supplied `Authorization`/`x-api-key` headers are stripped |
| SSRF / redirect guard | Relay rejects non-relative paths, absolute URLs, and cross-origin redirects |
| File permissions | `ze cli` warns/refuses group- or world-readable `ai.conf` |
| Resource caps | Max steps, tool-output bytes, turn deadline, and max concurrent channels per session enforced |
| Candidate safety | No tool calls `commit`; secret leaves remain masked in tool results and diffs |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read Current Behavior source. If misunderstood → RESEARCH |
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
| Per-session `ze-ai-forward@ze-software.com` reverse SSH channel | Loopback `ssh -R` (`tcpip-forward`) | Zero router TCP ports, automatic per-session isolation, no port collisions, reuses `vendor/charm.land/ssh/agent.go` pattern |
| Zero `ai {}` configuration on the router | Router YANG `ai {}` block | Credentials, URLs, DNS, and TLS trust live on the laptop; router already enforces SSH auth, RBAC, and candidate config |
| Compact 7-tool set | Full auto-generated MCP tool catalog | Keeps context usage small and reliable for local 8B–32B models |
| Strictly staging-only candidate edits | Auto-commit or unattended apply | Preserves operator review via `show config diff` and `commit confirmed` rollback |
| Opt-in `ze_ai` compile-out gate (outside `feature-gates.txt`) | Default-on row in `feature-gates.txt` | Keeps default shipped `ze` and appliance binaries completely free of `charm.land/fantasy` while post-release/experimental (matching `ze_fleet_ui`; see `C-4`) |

## Known Limitations
- Multi-turn interactive chat overlay (`request ai chat`), native `anthropic` and `openai` providers, and full RBAC kill-switch/audit polish are deferred to `plan/post-release/features/spec-ssh-ai-2-interactive-tui-and-providers.md`.
- Plain OpenSSH `ssh -R` reverse port forwarding is not included in this MVP (tracked under `C-2`).
- Serial-console / web-UI access to a shared datacenter out-of-band LLM without `ze cli` is out of scope for this spec.

## RFC Documentation (Scope: protocol)
N-A: Scope is `cli` (no IETF routing protocol modified).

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
- [ ] AC-1..AC-9 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests N-A with reason

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-ssh-ai-1-relay-and-agent.md` only

## Review Gate

### Round 1

| Lens | Scope | Finding | Severity | Status |
|------|-------|---------|----------|--------|
| | | | | |

### Round 2

| Lens | Scope | Finding | Severity | Status |
|------|-------|---------|----------|--------|
| | | | | |
