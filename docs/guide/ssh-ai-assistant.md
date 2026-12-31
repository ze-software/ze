# SSH-Forwarded AI Assistant

Ask a question with `request ai prompt` or start a conversation with
`request ai chat` inside an interactive `ze cli` session. Your laptop connects
to the model, so you can use the assistant even when the router has no
internet access. The router opens a channel back through your SSH session.
Your laptop supplies any API key and handles DNS and TLS for the model
connection. The router needs no extra listener or AI configuration.
<!-- source: internal/component/cli/sshclient/ai_relay.go -- ChannelTypeAIForward, RegisterAIRelay -->
<!-- source: internal/component/ssh/ai_forward.go -- newReverseAIChannelDialer -->

Standard Ze and appliance builds include the assistant. For details of
custom builds that omit the runner, see
[SSH-Forwarded AI Assistant Architecture](../architecture/ai-assistant.md).
<!-- source: cmd/ze/hub/register_ai.go -- build tag ze_ssh && ze_ai -->
<!-- source: feature-gates.txt -- ze_ai -->

## Ask your first question

Use a lab router you can already reach over SSH. Your account needs permission
to run `request ai`. Prompts and tool results can include router data, so
choose a model endpoint approved to receive it.
<!-- source: cmd/ze/hub/ssh_monitor_session.go -- admitSSHAILiveView -->
<!-- source: internal/component/cli/sshclient/ai_relay.go -- handleAIChannel -->

1. Start with an OpenAI-compatible model running on your laptop that accepts
   requests without a key. This example assumes you have no `ai.conf`. Replace
   the SSH address, endpoint and model name with your own. If you already
   have a [profile](#laptop-configuration), use `--ai-profile` instead.

   ```bash
   ze cli --remote router.mgmt:2222 --ai-endpoint http://127.0.0.1:11434/v1 --ai-model qwen2.5:32b
   ```

2. At the router prompt, ask for a read-only explanation.

   ```text
   request ai prompt Explain what the states in show bgp peer mean. Do not make changes.
   ```

3. Look for `AI thinking` and then the reply. Press `Ctrl+C` to cancel.
   If Ze asks to run an action, press `n` to decline. For follow-up
   questions, start `request ai chat`.
<!-- source: internal/component/cli/client/ai_config.go -- resolveAIWithoutFile -->
<!-- source: internal/component/cli/model_ai.go -- aiStatusThinking, aiStatusConfirm -->
<!-- source: internal/component/ai/yang/ze-ai-cmd.yang -- prompt, chat -->

## Troubleshoot the connection

| Symptom | What to check |
|---|---|
| Ze asks for an interactive session | Reconnect with `ze cli` and forwarding enabled. A one-shot `-c` command cannot open the assistant. |
| The client asks for a model or endpoint | With no active profile, pass both `--ai-model` and `--ai-endpoint`. |
| Ze names a profile that denies the request | Check the profile's `edit` rules for `request ai`. Ze checks them before it contacts the model. |
| SSH works but the model cannot be reached | Check the endpoint from your laptop. In this example `127.0.0.1` refers to the laptop. |
<!-- source: internal/component/ai/seam.go -- InteractiveRequiredError -->
<!-- source: internal/component/cli/client/ai_config.go -- resolveAIWithoutFile -->
<!-- source: cmd/ze/hub/ssh_monitor_session.go -- admitSSHAILiveView -->
<!-- source: internal/component/cli/sshclient/ai_relay.go -- rewriteAIRelayURL -->

## Architecture

<figure class="doc-diagram">
  <div class="blog-theme-image has-dark">
    <a class="blog-theme-image-light" href="https://ze-software.net/assets/ssh-ai-architecture.svg">
      <img
        src="/assets/ssh-ai-architecture.svg"
        alt="SSH-forwarded AI assistant architecture. On the left, the engineer's laptop holds ~/.config/ze/ai.conf and runs ze cli, which opens an SSH PTY to the router and hosts an AI Relay Handler that strips router headers, injects local API keys, and dials the chosen LLM backend over HTTP or HTTPS. On the right, the air-gapped Ze router holds zero AI configuration, keys, or internet access; its built-in AI agent opens a reverse ze-ai-forward@ze-software.com SSH channel back to the laptop relay and executes tools through the operator's RBAC-checked command dispatcher and staging-only candidate editor."
        width="900"
        height="640"
        loading="lazy"
        decoding="async"
      />
    </a>
    <a class="blog-theme-image-dark" href="https://ze-software.net/assets/ssh-ai-architecture-dark.svg">
      <img
        src="/assets/ssh-ai-architecture-dark.svg"
        alt="SSH-forwarded AI assistant architecture. On the left, the engineer's laptop holds ~/.config/ze/ai.conf and runs ze cli, which opens an SSH PTY to the router and hosts an AI Relay Handler that strips router headers, injects local API keys, and dials the chosen LLM backend over HTTP or HTTPS. On the right, the air-gapped Ze router holds zero AI configuration, keys, or internet access; its built-in AI agent opens a reverse ze-ai-forward@ze-software.com SSH channel back to the laptop relay and executes tools through the operator's RBAC-checked command dispatcher and staging-only candidate editor."
        width="900"
        height="640"
        loading="lazy"
        decoding="async"
      />
    </a>
  </div>
  <figcaption>SSH-forwarded AI architecture across the air-gap boundary. The router holds no AI configuration, credentials, or listening TCP port; prompts and SSE streams travel over a reverse <code>ze-ai-forward@ze-software.com</code> SSH channel back to the laptop relay. Open the diagram for a full-size view.</figcaption>
</figure>

## How Reverse SSH Forwarding Works

Unlike classic SSH remote TCP port forwarding (`ssh -R 127.0.0.1:<port>:...`,
RFC 4254 `tcpip-forward`), Ze never binds a TCP listener on the router — not on
`127.0.0.1` and not on any external interface. Instead, `ze cli` and the Ze
SSH server multiplex a custom SSH channel (`ze-ai-forward@ze-software.com`)
inside the authenticated operator's single SSH connection and wire it directly
into `charm.land/fantasy` via a custom Go `http.Transport.DialContext`. Other
local users, processes, or containers on the router cannot connect to it.
<!-- source: internal/component/cli/sshclient/ai_relay.go -- ChannelTypeAIForward, RegisterAIRelay -->
<!-- source: internal/component/ssh/ai_forward.go -- newReverseAIChannelDialer -->
<!-- source: internal/component/ai/runner/runner.go -- fantasyRunner.Run -->

Every turn follows five steps:

1. **Client setup and minimal handshake:** `ze cli` loads
   `~/.config/ze/ai.conf`, registers the `ze-ai-forward@ze-software.com`
   (`ChannelTypeAIForward`) channel handler on the authenticated `*gossh.Client`
   inside `localclient.RunLocalInteractiveSession`, opens the `ze-cli`
   subsystem, and runs `cli.Model` locally while opening `ai` streams over
   `ze-cli` (`ai-enabled: true` in `hello`). For server-hosted PTY sessions,
   `ze ssh` remains available: `RunInteractiveWithAI` registers `RegisterAIRelay`
   on the same `*gossh.Client` and sends only `ZE_AI_FORWARD=1`,
   `ZE_AI_PROVIDER`, and `ZE_AI_MODEL` via RFC 4254 `Setenv` before the shell
   starts. Base URLs and API keys stay strictly on the laptop in both modes.
<!-- source: internal/component/cli/localclient/local_session.go -- RunLocalInteractiveSession -->
<!-- source: internal/component/cli/remote_session.go -- NewRemoteModelSession -->
2. **Pre-channel RBAC and accounting:** When the operator types `request ai prompt` or
   `request ai chat`, `sshLiveViewAdmission` routes the view to
   `admitSSHAILiveView`, which opens an RFC 8907 accounting interval and
   evaluates the operator's `authz` profile under `edit` rules
   (`isReadOnly false`) before any reverse channel is opened.
3. **In-process HTTP over SSH channel:** For each model request, the router's
   AI runner opens a `ze-ai-forward@ze-software.com` channel on that
   session's `gossh.Conn` and writes an HTTP/1.1 request targeting the
   unroutable placeholder host `ze-ai-relay.invalid` (with a dummy API key).
4. **Laptop relay rewrite and credential injection:** `handleAIChannel`
   validates the raw request path, unconditionally rewrites scheme, host, and
   port to the laptop profile's configured `base-url`, strips router-supplied
   auth and hop-by-hop headers, injects the laptop's local environment variable
   (`Authorization: Bearer` or `X-Api-Key`), and dials the LLM using the
   laptop's own DNS, routing table, and TLS trust store.
5. **Streaming and teardown:** Server-Sent Events (SSE) stream back across the
   SSH channel into the session view. When the turn finishes or is canceled
   (`Ctrl+C`), the channel closes; ending the SSH session closes the entire
   relay immediately.
<!-- source: internal/component/cli/sshclient/terminal.go -- sendAISessionEnv -->
<!-- source: internal/component/cli/view_registry.go -- ResolveViewKey -->
<!-- source: cmd/ze/hub/ssh_monitor_session.go -- sshLiveViewAdmission, isAILiveViewKey, admitSSHAILiveView -->
<!-- source: internal/component/cli/sshclient/ai_relay.go -- RegisterAIRelay, handleAIChannel, rewriteAIRelayURL, injectAIAPIKey -->
<!-- source: internal/component/ssh/ai_forward.go -- newReverseAIChannelDialer -->

## Laptop Configuration

`ze cli` reads AI profiles from `$XDG_CONFIG_HOME/ze/ai.conf` (default
`~/.config/ze/ai.conf`). Create the file with owner-only permissions; `ze cli`
refuses group- or world-readable files (`perm & 0o077 != 0`), non-regular files,
and files larger than 1 MiB or 8192 tokens.
<!-- source: internal/component/cli/client/ai_config.go -- loadAIConfigFile, aiConfigMaxBytes, aiTokenMaxCount -->
<!-- source: internal/component/config/environment.go -- ResolveConfigPath -->

```bash
chmod 0600 ~/.config/ze/ai.conf
```

Example `~/.config/ze/ai.conf`:

```ze-ai-client
ai {
    forward-by-default true;
    default-profile local;

    profile local {
        type openai-compatible;
        base-url "http://127.0.0.1:11434/v1";
        model "qwen2.5:32b";
    }

    profile corporate {
        type openai-compatible;
        base-url "https://llm.oob.example/v1";
        model "gpt-4o-mini";
        api-key-env "OOB_LLM_API_KEY";
    }

    profile work-claude {
        type anthropic;
        model "claude-sonnet-4-6";
        api-key-env "ANTHROPIC_API_KEY";
    }

    profile work-openai {
        type openai;
        model "gpt-4o";
        api-key-env "OPENAI_API_KEY";
    }

    profile google-gemini {
        type openai-compatible;
        base-url "https://generativelanguage.googleapis.com/v1beta/openai";
        model "gemini-2.5-flash";
        api-key-env "GEMINI_API_KEY";
    }
}
```

Supported profile types are `openai-compatible` (local Ollama, llama.cpp, vLLM,
Google Gemini's OpenAI-compatible endpoint, and OpenAI-compatible corporate
gateways), `anthropic`, and `openai`. Native `anthropic` defaults `base-url` to
`https://api.anthropic.com` (injecting `X-Api-Key`), and native `openai`
defaults `base-url` to `https://api.openai.com/v1` (injecting
`Authorization: Bearer`); either accepts an optional `base-url` override for a
corporate gateway. For `openai` and `openai-compatible` profiles whose
`base-url` includes a path (such as `/v1`, `/openai/v1`, or Google Gemini's
`/v1beta/openai`), the relay strips the router's single synthetic `/v1` prefix
so `/chat/completions` appends directly to the configured path; for `anthropic`,
it deduplicates only an overlapping `/v1/v1` segment. Comments use `#` or `//`,
semicolons are optional, and values may be unquoted or single-/double-quoted.
<!-- source: internal/component/cli/client/ai_config.go -- parseProfileBlock, tokenizeAIConfig, aiDefaultAnthropicBaseURL, aiDefaultOpenAIBaseURL -->
<!-- source: internal/component/cli/sshclient/ai_relay.go -- injectAIAPIKey, rewriteAIRelayURL, shouldStripLeadingV1, IsSupportedAIProvider -->
<!-- source: internal/component/ai/runner/providers.go -- registerDefaultProviders -->

| Key | Required | Rules and behavior |
|-----|----------|--------------------|
| `forward-by-default` | No | Strict boolean (`true` / `false`). When `true`, `default-profile` must also be set. |
| `default-profile` | When `forward-by-default true` | Name of a defined `profile` block activated when no `--ai-profile` flag is passed. |
| `profile <name> type` | Yes | One of `openai-compatible`, `anthropic`, or `openai`. |
| `profile <name> base-url` | For `openai-compatible` | `http` or `https` URL with a hostname or IP address; URL fragments and control characters are rejected. Optional for `anthropic` (default `https://api.anthropic.com`) and `openai` (default `https://api.openai.com/v1`). |
| `profile <name> model` | Yes | Model identifier of `1..128` bytes with no ASCII control characters (`< 0x20` or `0x7f`). |
| `profile <name> api-key-env` | No | Valid POSIX environment variable name (`[A-Za-z_][A-Za-z0-9_]*`). Read only on the laptop and sent as `X-Api-Key: <value>` for `anthropic` or `Authorization: Bearer <value>` for `openai` and `openai-compatible`. |
<!-- source: internal/component/cli/client/ai_config.go -- parseAIBlock, parseProfileBlock, validateAIConfigCrossRefs, validateAPIKeyEnv, validateAIModel, parseAndValidateAIBaseURL, aiDefaultAnthropicBaseURL, aiDefaultOpenAIBaseURL -->
<!-- source: internal/component/cli/sshclient/ai_relay.go -- injectAIAPIKey, IsSupportedAIProvider -->

## Getting an API Key

Cloud profiles store only the **name** of a laptop environment variable in
`api-key-env`, never the key itself. Create the key in the vendor's developer
console, export it in your shell on the laptop, and keep `~/.config/ze/ai.conf`
at mode `0600`.

### OpenAI

1. Sign in to the OpenAI developer platform and open
   [API Keys](https://platform.openai.com/settings/organization/api-keys).
2. Add API credit or check your spend limit under
   [Billing](https://platform.openai.com/settings/organization/billing/overview).
   API billing is separate from a ChatGPT Plus/Pro subscription; you can disable
   auto-recharge and cap monthly spend.
3. Click **Create new secret key**, copy it once, and export it on your laptop:

```bash
export OPENAI_API_KEY="sk-proj-..."
```

4. Use `type openai` in `~/.config/ze/ai.conf` (default `base-url` is
   `https://api.openai.com/v1`, so `base-url` can be omitted).

### Google Gemini (Google AI Studio)

1. Sign in to [Google AI Studio](https://aistudio.google.com/apikey) (separate
   from consumer Google AI Pro / Gemini subscriptions).
2. Click **Create API key**, choose or create a Google Cloud project, and copy
   the key.
3. Gemini offers a rate-limited free tier and pay-as-you-go Cloud Billing.
   Export the key on your laptop:

```bash
export GEMINI_API_KEY="..."
```

4. Configure `type openai-compatible` with
   `base-url "https://generativelanguage.googleapis.com/v1beta/openai"` and a
   Gemini model such as `gemini-2.5-flash` (see the `google-gemini` profile
   above).

### Anthropic (Claude)

1. Sign in to the
   [Anthropic Console](https://console.anthropic.com/settings/keys) (separate from
   your consumer `claude.ai` subscription).
2. Add API credit under Billing and click **Create Key**.
3. Export the key on your laptop:

```bash
export ANTHROPIC_API_KEY="sk-ant-..."
```

4. Use `type anthropic` in `~/.config/ze/ai.conf` (default `base-url` is
   `https://api.anthropic.com`, so `base-url` can be omitted).

### Local or On-Prem LLM (No API Key)

Tools such as Ollama, llama.cpp, or an unauthenticated internal vLLM instance
need no cloud account or API key. Set `type openai-compatible`, point
`base-url` at `http://127.0.0.1:11434/v1` (or your internal server), and omit
`api-key-env`.

Connecting `ze cli` over an out-of-band (OOB) management network (dedicated
management VRF support is coming) to a local LLM on your laptop (`127.0.0.1`)
or an internal OOB LLM server keeps all AI traffic off production interfaces and
off the public internet.

## Subscription Plans vs API Keys (Choosing the Right Mode)

Ze supports two distinct ways to pair an AI model with a router. Choose the
mode that matches both your billing model and your network topology:

| Mode | Auth & billing | How it connects | Best for |
|------|----------------|-----------------|----------|
| **Local AI agent with a subscription plan** (`ze create agent skill` + Claude Code, Codex CLI, Gemini CLI, OpenCode, or Pi) | Consumer OAuth login (Claude Pro/Max, ChatGPT Plus/Pro, Google AI Pro) — no separate API key needed | External agent runs on your workstation and calls local `ze` or connects inbound over MCP / SSH exec | Lab and dev work using an existing monthly plan, where your workstation can reach Ze directly |
| **SSH-forwarded assistant with a cloud API key** (`ze cli` + `request ai`) | Static pay-per-token API key (`OPENAI_API_KEY`, `GEMINI_API_KEY`, `ANTHROPIC_API_KEY`) exported on the laptop | Reverse SSH channel (`ze-ai-forward@ze-software.com`) inside one authenticated `ze cli` session | Air-gapped routers where you want zero router config, keys, internet, or extra ports, plus staging-only edits, `[y/N]` confirmation, RBAC, and audit logs |
| **SSH-forwarded assistant with a local / on-prem LLM** (`ze cli` + `request ai` + Ollama / llama.cpp / vLLM) | No account, no API key, no per-token cloud cost | Same reverse SSH channel back to `127.0.0.1` or an internal management-network server | Strict air-gapped or data-sovereignty environments where router output must never leave your laptop or management network |

### Why consumer subscription plans cannot back SSH forwarding directly

OpenAI, Anthropic, and Google do **not** issue static API keys from consumer
web subscriptions (ChatGPT Plus/Pro, Claude Pro/Max, or Google AI Pro). Those
plans authenticate through short-lived OAuth tokens restricted to each vendor's
own apps and official coding CLIs. Because Ze's SSH relay uses the vendors'
standard server-to-server HTTP APIs with static `api-key-env` credentials
(`Authorization: Bearer` or `X-Api-Key`), use either:

- `ze create agent skill` (see [Use Ze with an AI agent](ai-agent.md)) to use an
  existing consumer subscription plan from outside the router, or
- a pay-as-you-go API key from OpenAI, Google AI Studio, or Anthropic — or a
  local model via Ollama — with SSH forwarding.

## `ze cli` Flags

Use these GNU-style client flags on interactive `ze cli` and `ze ssh`
sessions (typically with `--remote <host:port>`). They are parsed only by the
local client process when `-c` is not set and are never sent to the daemon as
CLI flags.
<!-- source: internal/component/cli/client/main.go -- runBGP, runSSH -->

| Flag | Effect |
|------|--------|
| `--ai-profile <name>` | Select a named profile from `ai.conf` for this session. |
| `--no-ai` | Disable AI forwarding for this session, even when `forward-by-default true`. |
| `--ai-endpoint <url>` | Override the active profile's `base-url` for this session. |
| `--ai-model <model>` | Override the active profile's `model` for this session. |
<!-- source: internal/component/cli/client/main.go -- usage, runBGP -->
<!-- source: internal/component/cli/client/ai_config.go -- resolveAIConfig -->

Examples:

```bash
ze cli --remote router.mgmt:2222
ze cli --remote router.mgmt:2222 --ai-profile corporate
ze cli --remote router.mgmt:2222 --no-ai
ze cli --remote router.mgmt:2222 --ai-endpoint http://127.0.0.1:11434/v1 --ai-model qwen2.5:32b
```

When no `ai.conf` exists, passing both `--ai-endpoint` and `--ai-model` starts
forwarding with `openai-compatible` and no API key. Passing only one of the
two flags fails with the missing flag named in the fix.
<!-- source: internal/component/cli/client/ai_config.go -- resolveAIWithoutFile -->

If the router receives malformed or unsupported `ZE_AI_*` session metadata, it
disables AI forwarding and displays a login warning banner instead of blocking
ordinary SSH login.
<!-- source: internal/component/ssh/ai_forward.go -- parseSessionAIForward, aiDisabledWarning -->
<!-- source: internal/component/ssh/ssh.go -- teaHandler -->

## Using `request ai prompt <text>`

Inside an interactive `ze cli` SSH session with AI forwarding active:

```text
request ai prompt explain why BGP peer 198.51.100.1 is not established
request ai prompt stage an interface description "uplink to core" on eth0
```

`request ai prompt` accepts a free-text prompt of `1..16384` bytes via
`ze:rest-of-line`, so words in the prompt are never parsed as command keywords.
Non-interactive surfaces (REST, gRPC, MCP, `ze cli -c`, or plain SSH without
`ZE_AI_FORWARD=1`) refuse the command with `request ai requires an interactive
ze cli SSH session with AI forwarding` and print the exact connect command.
<!-- source: internal/component/ai/yang/ze-ai-cmd.yang -- container ai, leaf prompt -->
<!-- source: internal/component/ai/seam.go -- InteractiveRequiredError -->
<!-- source: internal/component/ai/register.go -- handleAIRequest -->

During a turn:

- Assistant text streams incrementally into the session view while the status
  line shows `AI thinking (Ctrl+C to cancel)`.
- Each tool invocation prints a `[tool: <name>]` marker before the tool runs.
- Pressing `Ctrl+C` cancels the active AI turn without quitting the editor,
  prints `[canceled]`, and sets status `AI turn canceled`.
- All configuration changes stay strictly in your session's candidate tree.
  The agent never commits automatically. When a turn ends with pending edits,
  the view appends `--- show config diff (uncommitted) ---` followed by the
  masked diff and the reminder:
  `Review the diff above and run 'commit' or 'commit confirmed' to apply.`
<!-- source: internal/component/cli/model_ai.go -- startAIView, aiView.update, aiView.applyEvent, aiView.key -->

See [Config Editor](config-editor.md) for reviewing, validating, and
committing candidate changes.

## Multi-Turn Chat (`request ai chat`)

Run `request ai chat` inside an interactive `ze cli` SSH session with AI
forwarding active to open a full-screen multi-turn overlay inside the editor.
`request ai chat` uses the same `ze-ai-forward@ze-software.com` relay, compact
tool set, and staging-only invariant as `request ai prompt <text>`, and passes a
bounded snapshot of prior turns on each prompt.
<!-- source: internal/component/ai/yang/ze-ai-cmd.yang -- container chat -->
<!-- source: internal/component/cli/model_ai_chat.go -- startAIChatView, aiChatView -->
<!-- source: cmd/ze/hub/view_ai.go -- aiChatFactoryForSession, runAISessionTurn -->

- **Bounded ephemeral history:** Each overlay keeps alternating user and
  assistant pairs strictly in memory: default `40` messages (range `2..200`)
  and `65536` bytes (range `4096..524288`). When a new turn exceeds either
  limit, the oldest user+assistant pair is evicted until the bounds hold (or
  only the new pair remains) and the transcript prints
  `[notice: oldest chat turn(s) evicted to stay within history limit]`.
  History is never persisted to disk; closing the overlay or ending the session
  (`Model.Close()`) discards it.
- **Live transcript and scrolling:** Assistant tokens stream incrementally,
  tool calls print `[tool: <name>]`, and eligible `RoleAction` commands prompt
  `[confirm] Allow AI to run: <cmd> [y/N]?` (redacted via `redact.Command`).
  Scroll the transcript with `PgUp`, `PgDn`, `Up`, and `Down`.
- **Key semantics:**
  - `Enter` sends the prompt when idle (ignored while a turn is running).
  - `Ctrl+C` cancels an active turn without quitting the overlay or editor and
    prints `[canceled]`; when idle, it clears the input buffer.
  - `Esc` or `Ctrl+D` on an empty input buffer closes the overlay back to the
    editor and appends any pending `show config diff (uncommitted)` block.
  - `Ctrl+D` on a non-empty input buffer forward-deletes the character at the
    cursor.
<!-- source: internal/component/cli/model_ai_chat.go -- aiChatHistory, appendTurn, aiChatEvictionNotice, aiChatView.key, handleConfirmKey, closeAIChatView -->
<!-- source: internal/component/cli/register_view_ai.go -- ViewKeyAIChat, DefaultAIChatMaxMessages, MinAIChatMaxMessages, MaxAIChatMaxMessages, DefaultAIChatMaxBytes, MinAIChatMaxBytes, MaxAIChatMaxBytes -->
<!-- source: internal/component/cli/model.go -- Model.Close -->

## RBAC Kill Switch and Audit Attribution

`request ai prompt` and `request ai chat` carry `command.VerbRequest`
(`command.RoleAction`), so `authz` evaluates them under the profile's
**`edit`** section. The built-in `read-only` profile denies them by default.
<!-- source: internal/component/command/verbs.go -- VerbRequest, RoleAction -->
<!-- source: internal/component/authz/authz.go -- builtinReadOnlyProfile -->
<!-- source: cmd/ze/hub/view_ai.go -- runAISessionTurn, authorizeAIAction -->

- **Pre-channel kill switch:** When an operator's profile denies `request ai`
  or `request ai chat`, the hub refuses the turn **before opening any reverse
  SSH channel** (`DialAI` is not called). Using
  `Store.AuthorizeWithProfilesDetail` via `authz.DetailAuthorizer`, the refusal
  names the denying profile (or reports that no applicable authorization
  profile resolved for the session).
- **Custom read-only-AI profile:** An administrator can allow `request ai` in
  `edit` and `show` in `run` while denying config mutations in `edit`. Read
  tools (`ze_reference`, `show_skill`, read-only `ze_execute`, `candidate_diff`,
  `candidate_validate`) succeed, while `candidate_set`, `candidate_delete`, and
  mutating `ze_execute` calls are denied under the operator's profile.
<!-- source: internal/component/authz/authz.go -- Store.AuthorizeWithProfilesDetail -->
<!-- source: internal/component/authz/register.go -- DetailAuthorizer, boundStoreAuthorizer.AuthorizeDetail -->
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- liveLocalProfileAuthorizer.AuthorizeDetail -->
<!-- source: cmd/ze/hub/session_factory.go -- buildSessionModelFactory -->
<!-- source: cmd/ze/hub/view_ai.go -- runAISessionTurn, authorizeAIAction, hubAIToolBridge.authorizeCandidateMutation, aiAuthorizationDeniedError -->

Audit entries record every AI turn and tool call through
`internal/core/audit`:

- `ActionAITurn` (`ai-turn`) records each `request ai prompt` (`mode=prompt`) or
  `request ai chat` (`mode=chat`) turn with `Surface: audit.SSH`, authenticated
  `Actor`, `RemoteAddr`, `Outcome`, and a single-line redacted `Detail`
  (`via=ai mode=... provider=... model=... ...`).
- `ActionAIToolCall` (`ai-tool-call`) records each tool invocation with
  `Surface: audit.SSH`, `Actor`, `RemoteAddr`, `Outcome`, and a single-line
  redacted `Detail` (`via=ai tool=... ...`). Prompt text and tool details pass
  through the config mask before recording. It hides the rest of the text once
  the names in it lead to a secret leaf, whether they are written as a command,
  a `{ }` block, JSON, or with `/`, `.` or `=`. It also hides a `config set` or
  `config delete` whose path does not resolve. It cannot recognize a secret
  described in prose, a leaf named without its path or under a misspelled one, or
  an unnamed value in a one-line list entry when an earlier value is spelled like
  one of the list's leaves, so do not paste a secret into a prompt.
  <!-- source: internal/component/config/mask.go -- DisplayCommand, DisplayText -->
- `ze_execute` dispatches through the session's shared command executor, so it
  also passes through Ze's existing command accounting hook.
<!-- source: internal/core/audit/action_ai.go -- ActionAITurn, ActionAIToolCall, FormatAITurnDetail, FormatAIToolDetail, RecordAITurn, RecordAIToolCall -->
<!-- source: internal/core/audit/audit.go -- SSH -->
<!-- source: cmd/ze/hub/view_ai.go -- recordAITurn, hubAIToolBridge.recordTool -->

## Compact Tool Set

The router exposes a fixed seven-tool set to the forwarded model instead of
sending the entire command catalog on every prompt:

| Tool | Backing Ze mechanism | Effect |
|------|----------------------|--------|
| `ze_reference` | `internal/component/aihelp` (`aihelp.Build`) | Read-only command, RPC, plugin, family, and config reference (optional keyword filter). |
| `show_skill` | `internal/plugins/skills` (`show skills` / `show skill \| limit name <name>`) | Read-only bundled guides (`ze`, `ze-config`, `ze-diagnostics`, `ze-commands`, `ze-agent`). |
| `ze_execute` | Shared command dispatcher (`internal/component/command`) | Runs finite read-only queries directly and prompts `[y/N]` for operational action commands under the authenticated operator's RBAC profile. |
| `candidate_set` | Session candidate config editor (`internal/component/cli`) | Stages one `set` statement in the session candidate tree (masked echo, no commit). |
| `candidate_delete` | Session candidate config editor (`internal/component/cli`) | Stages one `delete` statement in the session candidate tree (masked echo, no commit). |
| `candidate_diff` | Session candidate config editor (`internal/component/cli`) | Returns the masked candidate configuration diff. |
| `candidate_validate` | Session config validator (`internal/component/cli`) | Validates the staged candidate tree against YANG without committing. |
<!-- source: internal/component/ai/runner/tools.go -- buildTools -->
<!-- source: cmd/ze/hub/view_ai.go -- hubAIToolBridge -->

### `ze_execute` Classification and Interactive Confirmation

Before dispatching any `ze_execute` command, the hub classifies its base verb
and checks every pipe stage against Ze's canonical registries:

- **Read-only queries (automatic):** finite read-only verbs from
  `command.Verbs` (`command.IsReadOnlyVerb` excluding `command.VerbMonitor`) —
  `show` and `resolve` — execute immediately under the operator's RBAC profile.
- **Operational action commands (`[y/N]` confirmation):** eligible
  `command.RoleAction` verbs (`clear`, `request`, `create`, `send`, `update`,
  `cache`, `debug`) pause and display a redacted prompt
  `[confirm] Allow AI to run: <cmd> [y/N]?` (via `redact.Command`). Press `y`
  to execute that single command; `n`, `Esc`, and `Enter` deny it (fail-closed);
  `Ctrl+C` cancels the active AI turn without quitting the editor; unrelated
  keys are absorbed while the prompt is pending. When no interactive confirmer
  is attached, action commands fail closed.
- **Unconditionally refused (never prompted or executed):** `commit`,
  `request commit`, `request data config commit`, recursive `request ai`,
  config mutations (`set`, `delete` — use `candidate_set`/`candidate_delete`),
  continuous `monitor`, unknown verbs, `LocalOnly` pipe operators from
  `command.PipeOperatorCatalog()` (such as `| save`), continuous streaming
  `| log`, empty pipe stages, and commands with more than `16` pipe stages.
<!-- source: cmd/ze/hub/view_ai.go -- classifyAIExecuteCommand, isPermanentlyRefusedAIBase, checkAIPipeStages, localOnlyPipeOperators, maxAIPipeStages -->
<!-- source: internal/component/cli/model_ai.go -- sendAIConfirmReq, aiView.key -->
<!-- source: internal/component/command/verbs.go -- Verbs, IsReadOnlyVerb, RoleAction, RoleMutation, VerbMonitor, VerbCommit -->

`candidate_set` and `candidate_delete` independently refuse empty statements,
control characters, pipe operators, and disallowed verbs (`commit`, `rollback`,
`discard`, `save`, `load`, `exit`, `quit`, `help`, `?`, `top`, `up`, `edit`,
`show`, `option`, `resume`, `rename`, `copy`, `insert`, `activate`,
`deactivate`, `run`, `request`, or the opposite mutation verb).
<!-- source: internal/component/cli/model_ai.go -- applyAICandidateMutation, isDisallowedCandidateVerb -->

## Resource Caps

| Limit | Default | Allowed range / note |
|-------|---------|----------------------|
| Agent steps per turn | `12` | `1..50` |
| Tool output size | `32768` bytes | `1024..262144` bytes (UTF-8 rune-safe truncation with notice) |
| Turn wall-clock deadline | `120s` | `5s..600s` |
| Chat history messages | `40` | `2..200` (oldest user+assistant pair evicted) |
| Chat history bytes | `65536` bytes | `4096..524288` bytes (oldest pair evicted) |
| Model identifier length | - | `1..128` bytes (printable ASCII / UTF-8, no control chars) |
| Concurrent reverse SSH channels per session | `4` | Excess channels rejected with SSH `ResourceShortage` |
| Pipe stages in `ze_execute` | - | At most `16` pipe stages |
| Laptop `ai.conf` size | - | At most `1 MiB` (`1048576` bytes) and `8192` tokens |
| Upstream relay response header timeout | `60s` | Streaming SSE bodies bounded by turn context |
| Upstream relay redirects | - | At most `10` same-origin redirects |
<!-- source: internal/component/ai/seam.go -- DefaultMaxSteps, MinMaxSteps, MaxMaxSteps, DefaultToolOutputMaxBytes, MinToolOutputMaxBytes, MaxToolOutputMaxBytes, DefaultTurnDeadline, MinTurnDeadline, MaxTurnDeadline, DefaultChatMaxMessages, MinChatMaxMessages, MaxChatMaxMessages, DefaultChatMaxBytes, MinChatMaxBytes, MaxChatMaxBytes, MaxModelBytes -->
<!-- source: internal/component/cli/register_view_ai.go -- DefaultAIChatMaxMessages, MinAIChatMaxMessages, MaxAIChatMaxMessages, DefaultAIChatMaxBytes, MinAIChatMaxBytes, MaxAIChatMaxBytes -->
<!-- source: internal/component/cli/sshclient/ai_relay.go -- MaxAIConcurrentChannels, aiMaxRedirects, aiResponseHeaderTimeout -->
<!-- source: internal/component/cli/client/ai_config.go -- aiConfigMaxBytes, aiTokenMaxCount -->
<!-- source: internal/component/ai/runner/tools.go -- truncateToolOutput -->
<!-- source: cmd/ze/hub/view_ai.go -- maxAIPipeStages -->

## Security Implications and Threat Model

Because the laptop relay bridges an air-gapped router session to an LLM
endpoint reachable from the engineer's laptop, operators and security teams
should understand exactly what crosses each boundary.

### Data Egress and Confidentiality

Every prompt you type and every piece of router output the assistant reads
through its tools (`show` output, candidate diffs, YANG references, command
errors) travels over the reverse SSH channel to your laptop and is sent to
whichever LLM backend your laptop profile selects. **The router never sees or
constrains the laptop's `base-url`.**

| Backend type | Where router data goes | Typical use |
|--------------|------------------------|-------------|
| Local laptop LLM (`type openai-compatible` on `127.0.0.1`) | Stays inside the laptop's loopback interface | Air-gapped troubleshooting with Ollama / llama.cpp |
| Internal OOB corporate LLM (`type openai-compatible`, or `openai`/`anthropic` with gateway `base-url`) | Stays on the internal management network | Shared on-prem vLLM / LiteLLM / enterprise proxy |
| Cloud LLM (`type anthropic`, `type openai`, or Google Gemini via `type openai-compatible`) | Leaves the air-gapped enclave via the laptop to a third-party cloud API | Only where policy permits sending router state to that vendor |

To keep the AI connection isolated, connect `ze cli` over a dedicated
out-of-band (OOB) management network (dedicated management VRF support is
coming) and point the laptop profile at a local laptop LLM (`127.0.0.1`) or an
internal OOB LLM server. Prompts and router state then stay strictly inside the
OOB management plane and never cross production/transit interfaces or the
public internet.

Organizations enforcing strict data-egress rules should control allowed
endpoints via laptop/proxy egress policy or disable `request ai` on routers
through `authz` RBAC profiles.

### Threat Model

| Threat | Mitigation in Ze | Residual risk and operator control |
|--------|------------------|------------------------------------|
| Compromised router during an active AI-forwarded SSH session | Unconditional URL rewrite to the single configured `base-url` blocks arbitrary SSRF; path traversal returns `400` and cross-origin redirects return `403`; API keys never leave the laptop; at most `4` concurrent channels per session | A compromised router could send requests (consuming quota) to the single configured `base-url` while the SSH session is open; pass `--no-ai` when connecting to untrusted devices |
| Prompt-injected or malicious LLM response | Zero auto-commit (`commit`/`set`/`delete`/`monitor`/local pipes permanently refused); operational `RoleAction` commands pause for `[y/N]` interactive confirmation (fail-closed on `n`/`Esc`/`Enter`); every tool call runs under the operator's `authz` profile (fail-closed on nil authorizer) | The model can read any `show` output the operator is authorized to view and stage plausible-looking edits; always read `[confirm]` prompts and `show config diff` before running `commit` or `commit confirmed` |
| Other local users, processes, or containers on the router | No TCP listener is bound on the router (unlike `ssh -R`); the `ze-ai-forward@ze-software.com` channel exists strictly inside one authenticated `gossh.Conn` | None for unauthenticated or sibling router sessions |
| Laptop credential theft or accidental exposure | `ai.conf` refuses group/world-readable modes (`perm & 0o077 != 0`), non-regular files, and files over `1 MiB`, and stores environment variable names only — never literal API keys | Standard host-security protections apply to the operator's laptop environment variables and process memory |
| Secret leakage to LLM or audit logs | `maskToolSecrets` scrubs bearer tokens and credential-like assignments in tool output/errors; `config.DisplayCommand` and `config.DisplayText` mask audit entries: they hide what follows a config path that ends on a leaf the schema marks secret, and credential keywords and hashes; `redact.Command` masks `[confirm]` prompts; candidate diffs keep secret leaves masked | A prompt reaches the configured LLM as typed. The audit masks cannot recognize a secret described in prose, a leaf named without its path or under a misspelled one, or an unnamed value in a one-line list entry when an earlier value is spelled like one of the list's leaves; do not paste raw keys or passwords into prompts |
| Unauthorized or unwanted organization-wide use | `authz` `edit` denial (`read-only` or custom profile) blocks `request ai` and `request ai chat` before any reverse channel opens; custom builds can also omit `ze_ai` from `-tags` to compile the runner out completely | No router `ai {}` toggle exists by design; manage policy centrally via `authz` profiles |

### Technical Enforcement Details

- **Minimal SSH handshake:** Only `ZE_AI_FORWARD` (`1`), `ZE_AI_PROVIDER`
  (`openai-compatible`, `anthropic`, or `openai`), and `ZE_AI_MODEL` cross
  RFC 4254 Section 6.4 `Setenv` before shell startup. Base URLs and API keys
  are never sent to the router.
- **Header stripping and local credential injection:** The laptop relay strips
  router-supplied `Authorization`, `X-Api-Key`, `Proxy-Authorization`, `Host`,
  and hop-by-hop headers (`Connection`, `Keep-Alive`, `Proxy-Authenticate`,
  `Te`, `Trailers`, `Transfer-Encoding`, `Upgrade`, plus any header listed in
  `Connection`), preserves `anthropic-version` and `anthropic-beta`, and
  injects `X-Api-Key: <token>` for `anthropic` or `Authorization: Bearer <token>`
  for `openai` and `openai-compatible` from the local `api-key-env` variable.
  Same-origin redirects preserve both `Authorization` and `X-Api-Key`.
- **SSRF and redirect protection:** Absolute URLs, scheme-relative URLs,
  backslashes, NUL bytes, `..` traversal, encoded slashes or backslashes
  (`%2f`, `%5c`), and encoded traversal (`%2e%2e`, `.%2e`, `%2e.`) are refused
  with HTTP `400`. Overlapping `/v1/v1` path segments are deduplicated.
  Redirects targeting a different scheme, hostname, or effective port than
  `base-url` are refused with HTTP `403`. Upstream request failures return
  HTTP `502`.
- **Secret masking:** Tool outputs and errors redact `Bearer` tokens and
  credential-like assignments (`password`, `secret`, `auth-key`/`auth_key`,
  `api-key`/`api_key`, `token`, `md5`/`md5-password`, `key`) before returning
  to the model or transcript. Candidate staging responses echo masked commands,
  and candidate diffs keep secret leaves masked.
- **Session isolation:** Each reverse channel belongs strictly to one
  authenticated `gossh.Conn`; no TCP port is opened on the router.
<!-- source: internal/component/cli/sshclient/terminal.go -- sendAISessionEnv -->
<!-- source: internal/component/cli/sshclient/ai_relay.go -- IsSupportedAIProvider, aiStrippedRequestHeaders, aiHopByHopHeaders, copySanitizedAIHeaders, rewriteAIRelayURL, validateAIRawPath, injectAIAPIKey, buildAIRelayHTTPClient, handleAIChannel -->
<!-- source: internal/component/ai/runner/tools.go -- maskToolSecrets -->
<!-- source: internal/component/cli/model_ai.go -- applyAICandidateMutation, handleAICandidateReq -->
<!-- source: internal/component/ssh/ai_forward.go -- newReverseAIChannelDialer -->

## Related Documentation

- [SSH-Forwarded AI Assistant Architecture](../architecture/ai-assistant.md)
- [Use Ze with an AI agent](ai-agent.md)
- [Command reference for `request ai prompt`](command-reference.md#request-ai-prompt)
- [Config Editor](config-editor.md)
- [AI-First Design](../features/ai-first.md)
