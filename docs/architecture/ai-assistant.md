# SSH-Forwarded AI Assistant Architecture

> **Status: Implemented (default-on `ze_ai` feature gate).**
> Both `spec-ssh-ai-1-relay-and-agent` and
> `spec-ssh-ai-2-interactive-tui-and-providers` are implemented behind the
> compile-out-able `ze_ai` build tag (`//go:build ze_ssh && ze_ai`, listed in
> `feature-gates.txt`). Together they deliver
> the reverse SSH channel (`ze-ai-forward@ze-software.com`), laptop `ai.conf`
> (`openai-compatible`, native `anthropic`, and native `openai`) and `ze cli`
> forwarding flags, the always-on `internal/component/ai` seam and command-only
> `ze-ai-cmd.yang` (`ze-ai:request` and `ze-ai:chat`), the compile-out-able
> `internal/component/ai/runner` agent runner (`providers.go`), the compact
> 7-tool bridge with read-only `ze_execute` plus interactive `[y/N]` action
> confirmation, `request ai prompt <text>` (`aiView`), multi-turn `request ai chat`
> (`aiChatView`), pre-channel RBAC kill-switch enforcement naming the denying
> profile (`Store.AuthorizeWithProfilesDetail`), and structured `ai-turn` /
> `ai-tool-call` audit records.

Ze supports two distinct AI connectivity directions:

| Direction | Surface | Who initiates the network connection | Where credentials and internet access live |
|-----------|---------|--------------------------------------|--------------------------------------------|
| **Inbound** | MCP server ([overview.md](mcp/overview.md)) | External AI client dials the router's HTTP listener | On the external client and router listener config |
| **Outbound (`ze_ai`, default-on)** | SSH-forwarded AI assistant (this page, [guide](../guide/ssh-ai-assistant.md)) | The router opens a reverse SSH channel back to the engineer's `ze cli` process | On the engineer's laptop only (`~/.config/ze/ai.conf`) |

The SSH-forwarded assistant keeps an air-gapped router free of `ai {}`
configuration, LLM API keys, outbound internet routes, external DNS, private CA
trust stores, and extra listening TCP ports.

## Architecture Diagram

```text
  ENGINEER'S LAPTOP                         AIR-GAPPED ZE ROUTER
  (has keys, DNS, TLS roots, LLM access)    (no internet, no ai{} config, no keys)
  ---------------------------------------   -------------------------------------------

  ~/.config/ze/ai.conf
  (profiles: local / corporate / cloud)
         |
         v
  +-------------------------------------+   +-----------------------------------------+
  | ze cli / ze ssh --remote router     |   | Ze Daemon                               |
  |                                     |   |                                         |
  |  +---------------+                  |   |  +-----------------------------------+  |
  |  | Local cli.Model|<== ze-cli subsys=== |->| SSH Server (charm.land/ssh)       |  |
  |  | (or SSH PTY   |   (or SSH PTY)   |   |  |  - SSH auth + operator RBAC       |  |
  |  |  for ze ssh)  |   (port 22/2222) |   |  +-----------------+-----------------+  |
  |  +---------------+                  |   |                    |                    |
  |                                     |   |                    v                    |
  |                                     |   |  +-----------------------------------+  |
  |                                     |   |  | Session CLI & Config Editor       |  |
  |                                     |   |  |  - per-session candidate config   |  |
  |                                     |   |  |  - diff, validate, commit confirm |  |
  |                                     |   |  +--------+-----------------+--------+  |
  |                                     |   |           |                 |           |
  |                                     |   |           v                 v           |
  |  +---------------+                  |   |  +---------------+  +---------------+   |
  |  | AI Relay      |<== SSH reverse ======|==| Fantasy Agent |  | Ze Command    |   |
  |  | Handler       |    channel       |   |  | (ze_ai tag)   |->| Dispatcher &  |   |
  |  | - sets real   |  (ze-ai-forward) |   |  | - tool loop   |  | Candidate API |   |
  |  |   auth header |  (no TCP port    |   |  | - custom HTTP |  | - RBAC check  |   |
  |  | - dials LLM   |   on router)     |   |  |   DialContext |  | - Audit log   |   |
  |  +-------+-------+                  |   |  +---------------+  +---------------+   |
  +----------|--------------------------+   |                                         |
             |                              +-----------------------------------------+
             | HTTP / HTTPS (from laptop)
             v
  +-------------------------------------+
  | LLM Backend (chosen by laptop)      |
  | - Local Ollama / llama.cpp          |
  | - Internal OOB corporate LLM        |
  | - Cloud API (Anthropic / OpenAI)    |
  +-------------------------------------+
```

## Laptop Configuration and `ze cli` Flags

The engineer stores AI profiles once on their laptop under
`$XDG_CONFIG_HOME/ze/ai.conf` (defaulting to `~/.config/ze/ai.conf`, matching
Ze's existing XDG convention in `internal/component/config/environment.go`).
File permissions must be owner-only (`0600`). Supported profile types are
`openai-compatible`, `anthropic` (default `base-url "https://api.anthropic.com"`,
injecting `X-Api-Key`), and `openai` (default
`base-url "https://api.openai.com/v1"`, injecting `Authorization: Bearer`); both
native types accept an optional corporate gateway `base-url` override. For
`openai` and `openai-compatible` profiles whose `base-url` includes a path
(such as `/v1`, `/openai/v1`, or Google Gemini's `/v1beta/openai`), the relay
strips the router's single synthetic `/v1` prefix; for `anthropic`, it
deduplicates only an overlapping `/v1/v1` segment.
<!-- source: internal/component/cli/client/ai_config.go -- loadAIConfigFile, parseProfileBlock, aiDefaultAnthropicBaseURL, aiDefaultOpenAIBaseURL -->
<!-- source: internal/component/cli/sshclient/ai_relay.go -- injectAIAPIKey, rewriteAIRelayURL, shouldStripLeadingV1, IsSupportedAIProvider -->

```text
ai {
    forward-by-default true;
    default-profile local;

    profile local {
        type openai-compatible;
        base-url "http://127.0.0.1:11434/v1";
        model "qwen2.5:32b";
    }

    profile work-claude {
        type anthropic;
        model "claude-sonnet-4-6";
        api-key-env "ANTHROPIC_API_KEY";
    }
}
```

Command-line overrides on `ze cli` (GNU option syntax, matching
`ai/rules/cli.md` for offline client flags):

| Flag | Effect |
|------|--------|
| `--ai-profile <name>` | Select a named profile from `ai.conf` for this session |
| `--no-ai` | Disable AI forwarding for this session even when `forward-by-default true` |
| `--ai-endpoint <url>` | Override the active profile's `base-url` for this session |
| `--ai-model <model>` | Override the active profile's `model` for this session |
<!-- source: internal/component/cli/client/main.go -- usage, runBGP -->
<!-- source: internal/component/cli/client/ai_config.go -- loadAIConfigFile, resolveAIConfig -->

When `forward-by-default` is `true`, ordinary connections automatically attach
AI forwarding:

```bash
ze cli --remote router.mgmt:2222                     # uses default-profile
ze cli --remote router.mgmt:2222 --ai-profile work-claude
ze cli --remote router.mgmt:2222 --no-ai             # disables AI for this session
```

## SSH Session Handshake and Reverse Channel

1. **Session setup (`ze cli` `hello` vs. `ze ssh` `Setenv`):**
   - **Local-render `ze cli`:** `localclient.RunLocalInteractiveSession` dials once via `sshclient.OpenCLISubsystem`, registers `sshclient.RegisterAIRelay` on `*gossh.Client`, and sends `ai-enabled: true` in `protocol.HelloRequest` (`hello`). Local `cli.Model` (`cli.NewRemoteModelSession`) streams AI replies over `ze-cli` `StreamKindAI` (`newTrackedAIFactory`, `newTrackedAIChatFactory`).
   - **Server-hosted SSH PTY (`ze ssh`):** Before requesting the shell channel, `sshclient.RunInteractiveWithAI` registers `RegisterAIRelay` and sends non-secret session hints over RFC 4254 Section 6.4 `env` requests, reusing the pattern `internal/component/cli/sshclient/terminal.go` uses for `ZE_CONFIG_NAME` and `ZE_CLI_MODE`:

   | Variable | Values | Purpose |
   |----------|--------|---------|
   | `ZE_AI_FORWARD` | `"1"` | Declares that the client accepts reverse `ze-ai-forward@ze-software.com` channels |
   | `ZE_AI_PROVIDER` | `openai-compatible`, `anthropic`, `openai` | Selects the Fantasy provider backend on the router (`internal/component/ai/runner/providers.go`) |
   | `ZE_AI_MODEL` | Model ID string | Identifies the model the router passes to Fantasy |

   API keys, tokens, and upstream `base-url` values are **never** sent to the
   router. Unlike `parseSessionRequest`'s login-abort keys in
   `internal/component/ssh/session.go`, `ZE_AI_*` hints are parsed separately
   so malformed or unsupported values disable AI forwarding and display a
   session warning banner without blocking ordinary SSH login.
<!-- source: internal/component/cli/localclient/local_session.go -- RunLocalInteractiveSession -->
<!-- source: internal/component/cli/remote_session.go -- NewRemoteModelSession -->
<!-- source: internal/component/cli/remote_views_streams.go -- newTrackedAIFactory, newTrackedAIChatFactory -->
<!-- source: internal/component/cli/sshclient/terminal.go -- sendAISessionEnv, RunInteractiveWithAI -->
<!-- source: internal/component/ssh/ai_forward.go -- parseSessionAIForward, aiDisabledWarning -->

2. **Per-session reverse SSH channel (`ze-ai-forward@ze-software.com`):**
   `ze cli` registers a handler for server-initiated channels named
   `ze-ai-forward@ze-software.com` on the authenticated SSH connection. When
   the router's Fantasy agent issues an HTTP request, its custom
   `http.Transport.DialContext` calls `sshConn.OpenChannel("ze-ai-forward@ze-software.com", nil)`
   on that session's `gossh.Conn` — the same mechanism `vendor/charm.land/ssh/agent.go`
   uses for `auth-agent@openssh.com` SSH agent forwarding.
<!-- source: internal/component/ssh/ai_forward.go -- newReverseAIChannelDialer -->
<!-- source: internal/component/cli/sshclient/ai_relay.go -- RegisterAIRelay, acceptAIChannels -->

3. **No router TCP listener:** Because traffic rides a multiplexed SSH channel
   inside the existing authenticated session, the router opens no loopback or
   remote TCP port. Concurrent sessions from multiple engineers never collide
   and cannot reach one another's relay.

4. **HTTP/1.1 + SSE streaming and laptop relay:** The router sends a plain
   HTTP/1.1 request (with a placeholder host such as `http://ze-ai-relay.invalid`)
   over the encrypted SSH channel. The laptop's relay handler reads the request,
   rewrites the scheme/host/path prefix onto the profile's `base-url`, strips
   any incoming `Authorization` / `X-Api-Key` / `Proxy-Authorization` / `Host`
   header from the router, injects the real credential read from the laptop's
   `api-key-env`, dials the backend using the laptop's DNS and TLS trust store,
   and streams the HTTP/SSE response back over the channel.
<!-- source: internal/component/cli/sshclient/ai_relay.go -- handleAIChannel, rewriteAIRelayURL, copySanitizedAIHeaders, injectAIAPIKey, streamAIResponse -->

5. **Timeouts and cancellation:** Closing the session context (Ctrl+C during a
   turn or SSH disconnect) closes the active SSH channel, which cancels the
   in-flight upstream HTTP request on the laptop and prevents leaked goroutines
   or sockets on either side.

## Router-Side Agent (`ze_ai`) and Tool Bridge

The router splits AI support into two packages to preserve clean compile-out
without modifying `pluginimports.go` or `yangglue`:

- `internal/component/ai` (always-on, zero `charm.land/fantasy` imports,
  mirroring `bfd/api` in [plugin/feature-gates.md](plugin/feature-gates.md)
  "What stays ungated on purpose") owns the nil-able `Runner` seam
  (`RegisterRunner` / `RegisteredRunner()`), the most history a runner accepts
  in one request (`200` messages, `524288` bytes), the
  command-only (`config false`) YANG module
  `internal/component/ai/yang/ze-ai-cmd.yang` (declaring `request ai prompt` with a
  `ze:rest-of-line` text leaf, and `request ai chat`, with zero `ai {}`
  router configuration root), and the always-on `ze-ai:request` and `ze-ai:chat`
  RPC stubs that report `ze_ai` absent on stripped builds.
<!-- source: internal/component/ai/seam.go -- RegisterRunner, RegisteredRunner, MaxChatMaxMessages, MaxChatMaxBytes, AbsentFeatureError, InteractiveRequiredError -->
<!-- source: internal/component/ai/register.go -- handleAIRequest -->
<!-- source: internal/component/ai/yang/ze-ai-cmd.yang -- container ai, container prompt, leaf text, container chat -->
- `internal/component/ai/runner` (gated by `ze_ai` in `feature-gates.txt`,
  included in default shipped and appliance builds) holds all
  `charm.land/fantasy` imports, the provider registry (`providers.go` wiring
  `openaicompat`, `openai`, and `anthropic`), reverse-channel HTTP transport,
  and the compact tool bridge. It declares **no** `yang/` schema, RPC, plugin,
  or command registration, so no generator discovers it into `all.go`; it is
  linked only by hand-written `cmd/ze/hub/register_ai.go`
  (`//go:build ze_ssh && ze_ai`).
<!-- source: internal/component/ai/runner/register.go -- init -->
<!-- source: internal/component/ai/runner/providers.go -- registerDefaultProviders, lookupProvider -->
<!-- source: internal/component/ai/runner/runner.go -- fantasyRunner.Run -->
<!-- source: cmd/ze/hub/register_ai.go -- build tag ze_ssh && ze_ai -->
- `internal/component/cli/register_view_ai.go` registers both interactive views
  (`ViewKeyAI` and `ViewKeyAIChat`) via `RegisterView`, and
  `cmd/ze/hub/session_factory.go` (via `cmd/ze/hub/view_factory.go` and
  `cmd/ze/hub/view_ai.go`) injects the session factories into
  `Model.viewFactories` so `internal/component/cli` never imports
  `internal/component/ai` or `charm.land/fantasy`. `model_ai_chat.go`
  implements the multi-turn overlay with bounded history, scrolling, turn
  cancellation, and uncommitted diff output on close. RBAC denial uses
  `authz.Store.AuthorizeWithProfilesDetail` via `authz.DetailAuthorizer`
  before opening any reverse SSH channel — both on interactive live-view
  admission (`sshLiveViewAdmission` / `admitSSHAILiveView` in
  `cmd/ze/hub/ssh_monitor_session.go`, using `cli.ResolveViewKey` so
  non-streaming AI views are evaluated under `edit` rules rather than rejected
  as unknown streaming commands) and on turn dispatch (`runAISessionTurn`).
  Structured turn/tool entries are recorded through `audit.ActionAITurn` and
  `audit.ActionAIToolCall` (functional test promoted at
  `test/plugin/ssh-ai-rbac-deny.ci`).
<!-- source: internal/component/cli/register_view_ai.go -- ViewKeyAI, ViewKeyAIChat, init -->
<!-- source: internal/component/cli/view_registry.go -- ResolveViewKey -->
<!-- source: internal/component/cli/model_ai.go -- startAIView, aiView -->
<!-- source: internal/component/cli/model_ai_chat.go -- startAIChatView, aiChatView, aiChatHistory -->
<!-- source: internal/component/authz/authz.go -- Store.AuthorizeWithProfilesDetail -->
<!-- source: internal/component/authz/register.go -- DetailAuthorizer, boundStoreAuthorizer.AuthorizeDetail -->
<!-- source: internal/core/audit/action_ai.go -- ActionAITurn, ActionAIToolCall, RecordAITurn, RecordAIToolCall -->
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- liveLocalProfileAuthorizer.AuthorizeDetail -->
<!-- source: cmd/ze/hub/session_factory.go -- buildSessionModelFactory -->
<!-- source: cmd/ze/hub/ssh_monitor_session.go -- sshLiveViewAdmission, isAILiveViewKey, admitSSHAILiveView -->
<!-- source: cmd/ze/hub/view_factory.go -- injectViewFactories -->
<!-- source: cmd/ze/hub/view_ai.go -- aiFactoryForSession, aiChatFactoryForSession, runAISessionTurn, authorizeAIAction, recordAITurn -->

Default shipped `ze` and appliance builds include `ze_ai`; stripped builds
can omit `ze_ai` from `-tags` to drop `charm.land/fantasy` and
`internal/component/ai/runner` completely, in which case `ze cli` connects
normally and `request ai` answers cleanly through the always-on stub that
`ze_ai` was compiled out.

### Compact Tool Set

Local and out-of-band models often have smaller context windows than frontier
cloud models, so the router exposes a small fixed tool set instead of dumping
every generated MCP command schema into every prompt:

| Tool | Backing Ze mechanism | Effect |
|------|----------------------|--------|
| `ze_reference` | `internal/component/aihelp` (`aihelp.Build`) | Read-only command, RPC, plugin, family, and config reference |
| `show_skill` | `internal/plugins/skills` (`show skill`) | Read-only bundled workflow guides (`ze`, `ze-config`, `ze-diagnostics`, `ze-commands`, `ze-agent`) |
| `ze_execute` | Shared command dispatcher (`internal/component/command`) | Runs finite read-only verbs (`show`, `resolve`) directly; prompts the operator `[y/N]` (redacted via `redact.Command`) for eligible `RoleAction` verbs (`clear`, `request`, `create`, `send`, `update`, `cache`, `debug`); unconditionally refuses `commit`, `request commit`, `request data config commit`, recursive `request ai`, `set`/`delete`, `monitor`, `LocalOnly` pipe operators (`| save`), and continuous `| log` |
| `candidate_set` | Session candidate config editor (`internal/component/cli`) | Stages one `set ...` change in the session's candidate tree (masked secrets, YANG-checked) |
| `candidate_delete` | Session candidate config editor (`internal/component/cli`) | Stages one `delete ...` change in the session's candidate tree |
| `candidate_diff` | Session candidate config editor (`internal/component/cli`) | Returns the masked `show config diff` of staged changes |
| `candidate_validate` | Config YANG validator | Validates the staged candidate tree without committing |
<!-- source: internal/component/ai/runner/tools.go -- buildTools, maskToolSecrets, truncateToolOutput -->
<!-- source: cmd/ze/hub/view_ai.go -- hubAIToolBridge, classifyAIExecuteCommand, isPermanentlyRefusedAIBase, checkAIPipeStages -->

### Strict Staging-Only Invariant

The agent never commits configuration automatically. Every config edit lands in
the logged-in operator's candidate configuration tree. When a turn finishes,
the session displays `show config diff`, and the human operator explicitly runs
`commit` or `commit confirmed`.

### CLI Grammar and Terminal Conventions

The router CLI uses canonical verb-first commands (`docs/architecture/cli/command-verbs.md`):

| Command | Spec | Behavior |
|---------|------|----------|
| `request ai prompt <text>` | Spec 1 | Runs one prompt against the forwarded LLM, streams output and tool progress, stages any config edits, and prints the pending diff |
| `request ai chat` | Spec 2 | Opens a multi-turn interactive chat overlay inside the session editor |

Terminal keys follow the existing editor decision in
`docs/architecture/config/yang-config-design.md`: `Ctrl+C` cancels the active
AI turn without quitting the editor, and `Ctrl+D` on an empty line exits back
to the previous mode (guarded by pending changes).

## Security and Trust Boundaries

| Boundary | Guarantee |
|----------|-----------|
| **Router configuration** | Zero `ai {}` configuration required on the router |
| **Credentials** | API keys stay in the laptop's environment/config and are injected only by the laptop's relay handler; router-supplied `Authorization`, `X-Api-Key`, `Proxy-Authorization`, and `Host` headers are stripped; SSRF/path-traversal attempts return HTTP `400` and cross-origin redirects return HTTP `403` |
| **Network exposure** | Router opens no TCP listener for AI and needs no internet route, external DNS, or external CA roots |
| **Tool execution (`ze_execute`)** | Finite read-only verbs (`show`, `resolve`) execute directly; eligible `RoleAction` verbs (`clear`, `request`, `create`, `send`, `update`, `cache`, `debug`) require interactive `[y/N]` operator confirmation per command (redacted via `redact.Command`, fail-closed on `n`/`Esc`/`Enter` or nil confirmer); `commit`, `request commit`, `request data config commit`, recursive `request ai`, `set`/`delete`, `monitor`, unknown verbs, `LocalOnly` pipe operators (`| save`), continuous `| log`, empty pipe stages, and more than `16` pipe stages are unconditionally refused. Any line refused by `ze_execute` before dispatch (`monitor`, forbidden pipes, missing prompt, missing executor) is reported to the command's refusal observer, whereas an operator's `n` or cancelled confirmation prompt is a withdrawal and is not reported |
| **Authorization** | `request ai prompt` and `request ai chat` carry `command.VerbRequest` (`RoleAction`) and are evaluated under `authz` **`edit`** rules (built-in `read-only` denies them by default, while a custom profile can allow `request ai` in `edit` and still deny config mutations); every tool call runs under the authenticated SSH operator's `authz` profile; denying `request ai` blocks the turn before opening any reverse SSH channel and names the denying profile via `Store.AuthorizeWithProfilesDetail` (implemented) |
| **Audit attribution** | Structured `ai-turn` (`ActionAITurn`) and `ai-tool-call` (`ActionAIToolCall`) records are written through `internal/core/audit` with `Surface: audit.SSH`, authenticated `Actor`, `RemoteAddr`, `Outcome`, and single-line `via=ai ...` `Detail` that `config.DisplayCommand` and `config.DisplayText` mask from the `ze:sensitive` and `ze:bcrypt` markings of the schema; the path of a statement the schema does not resolve is recorded as `<redacted>` (`docs/architecture/ssh/fixit-bcrypt-hash-credential.md` says what the masks cannot see), alongside the shared command dispatcher's AAA accounting hook (`docs/architecture/aaa-tacacs.md`) (implemented) |
| **Change safety** | Candidate-config staging only; secret leaves and credential-like tool output values stay masked; human executes `commit` / `commit confirmed` |
| **Session isolation** | Reverse channel belongs exclusively to one authenticated `gossh.Conn` (max `4` concurrent channels); concurrent engineers never collide or cross-talk |
| **Prompt/tool output** | Tool output and error strings are capped (`32768` bytes default, range `1024..262144`, UTF-8 rune-safe) and passed as data, never auto-committed or executed outside the operator's permissions |
<!-- source: internal/component/cli/sshclient/ai_relay.go -- aiStrippedRequestHeaders, rewriteAIRelayURL, buildAIRelayHTTPClient, MaxAIConcurrentChannels -->
<!-- source: cmd/ze/hub/view_ai.go -- classifyAIExecuteCommand, isPermanentlyRefusedAIBase, checkAIPipeStages, maxAIPipeStages, runAISessionTurn, authorizeAIAction, recordAITurn, hubAIToolBridge.recordTool -->
<!-- source: internal/component/authz/authz.go -- Store.AuthorizeWithProfilesDetail -->
<!-- source: internal/core/audit/action_ai.go -- ActionAITurn, ActionAIToolCall, RecordAITurn, RecordAIToolCall -->
<!-- source: internal/component/cli/model_ai.go -- sendAIConfirmReq, aiView.key -->
<!-- source: internal/component/ai/seam.go -- DefaultToolOutputMaxBytes, MinToolOutputMaxBytes, MaxToolOutputMaxBytes -->
<!-- source: internal/component/ai/runner/tools.go -- maskToolSecrets, truncateToolOutput -->

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| `internal/component/cli/sshclient/terminal.go` sends `ZE_CONFIG_NAME` and `ZE_CLI_MODE` via `session.Setenv` before calling `session.Shell()` in `RunInteractive` | `internal/component/cli/sshclient/terminal.go` `RunInteractive` | verified: read lines 90–173 directly; `session.Setenv` sends RFC 4254 Section 6.4 env requests before `session.Shell()` | 2026-12-20 |
| `vendor/charm.land/ssh/agent.go` obtains the underlying `gossh.Conn` from `s.Context().Value(ContextKeyConn).(gossh.Conn)` and opens server-to-client channels with `sshConn.OpenChannel(agentChannelType, nil)` | `vendor/charm.land/ssh/agent.go` `ForwardAgentConnections` | verified: read lines 53–66 directly | 2026-12-20 |
| `internal/component/config/environment.go` resolves client/user config files under `$XDG_CONFIG_HOME/ze/<name>` (defaulting to `~/.config/ze/`) | `internal/component/config/environment.go` `ResolveConfigPath` | verified: read lines 264–296 directly | 2026-12-20 |
| `internal/component/aihelp/aihelp.go` assembles Ze's machine-readable `Reference` snapshot from live command, RPC, plugin, family, and YANG registries for both `ze help ai` and MCP `ze_reference` | `internal/component/aihelp/aihelp.go` package doc and `Reference` | verified: read lines 1–80 directly | 2026-12-20 |
| `internal/plugins/skills/main.go` embeds five bundled Markdown workflow guides (`ze`, `ze-diagnostics`, `ze-config`, `ze-commands`, `ze-agent`) via `//go:embed data/*.md` and serves them through `show skills` and `show skill \| limit name <name>` | `internal/plugins/skills/main.go` skillFS | verified: read lines 49–65 directly (`skillFS` and `inventory`) | 2026-12-20 |
| `go.mod` pins Go 1.27.5, Charmbracelet TUI/SSH modules (`charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`, `charm.land/ssh`, `charm.land/wish/v2`), and `charm.land/fantasy v0.48.6` (vendored in commit `76daa07e36`) | `go.mod` lines 3–18 | verified: read `go.mod` directly after commit `76daa07e36` | 2026-12-20 |
| `ZE_AI_*` environment keys and the `ze-ai-forward@ze-software.com` SSH channel type do not currently exist anywhere under `internal/`, `cmd/`, `docs/`, or `plan/` | `internal/component/ssh/ssh.go` teaHandler | verified: `grep -rn "ZE_AI_\|ze-ai-forward" internal/ cmd/ docs/ plan/` returned zero matches on 2026-12-20 | 2026-12-20 |
| `charm.land/fantasy` (`github.com/charmbracelet/fantasy`) is Apache-2.0 licensed at `v0.48.6` and splits LLM backends into `providers/openaicompat`, `providers/openai`, `providers/anthropic`, `providers/google`, `providers/bedrock`, `providers/azure`, and `providers/openrouter`. `providers/openaicompat` (~13M net new vendor, `x/net v0.65.0`, `x/text v0.45.0` in commit `76daa07e36`) and `providers/openai` (already vendored at `v0.48.6`, `DefaultURL = "https://api.openai.com/v1"`, appends `chat/completions`) and `providers/anthropic` (vendored at `v0.48.6` in commit `11481de3ea`, `+19M` net vendor `123M -> 142M`, `DefaultURL = "https://api.anthropic.com"`, appends `v1/messages`, pulling `anthropic-sdk-go`, `aws-sdk-go-v2`, and `golang.org/x/oauth2/google`) all expose `WithBaseURL`, `WithAPIKey`, and `WithHTTPClient` (`option.HTTPClient`) | `vendor/charm.land/fantasy/LICENSE`, `vendor/charm.land/fantasy/providers/openaicompat/openaicompat.go` `New`, `vendor/charm.land/fantasy/providers/openai/openai.go` `DefaultURL`, `vendor/github.com/charmbracelet/openai-go/chatcompletion.go`, `vendor/charm.land/fantasy/providers/anthropic/anthropic.go` `DefaultURL`, `vendor/github.com/anthropics/anthropic-sdk-go/message.go` | verified: `openaicompat` vendored in commit `76daa07e36`; `openai` verified at `v0.48.6` (`DefaultURL`, `WithBaseURL`, `WithAPIKey`, `WithHTTPClient`, `chat/completions`); `anthropic` vendored at `v0.48.6` in commit `11481de3ea` (`+19M` net vendor `123M -> 142M`, `DefaultURL`, `WithBaseURL`, `WithAPIKey`, `WithHTTPClient`, `v1/messages`) | 2026-12-21 |
