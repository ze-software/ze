# Spec: ssh-ai-2-interactive-tui-and-providers

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P3 |
| Subsystem | config-cli |
| Release reason | Post-release opt-in capability (`ze_ai` compile-out gate) extending Spec 1 with multi-turn chat, native cloud providers, and RBAC/audit polish. |
| RFC gaps | - |
| Depends | - |
| Phase | 5/5 |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Extend the SSH-forwarded AI assistant delivered by
`spec-ssh-ai-1-relay-and-agent` with three
capabilities that make it ready for daily operator use across local, corporate,
and cloud LLM backends:

1. **Multi-turn interactive chat overlay (`request ai chat`)** declared as a
   child `container chat` in the always-on command-only (`config false`)
   YANG module `ze-ai-cmd.yang` (introduced by Spec 1; zero `ai {}` router
   configuration root; Fantasy machinery stays in opt-in
   `internal/component/ai/runner` outside `feature-gates.txt`) and registered
   inside `internal/component/cli` via `RegisterView` (factory injected by
   `cmd/ze/hub/session_factory.go` via `Model.viewFactories`): per-session
   conversation history, scrollable transcript, live streaming tokens and
   tool-call status, `Ctrl+C` canceling an active turn without quitting the
   overlay or editor, and `Esc` / `Ctrl+D` on an empty prompt returning to the
   editor displaying the pending candidate diff.
2. **Native `anthropic` and `openai` providers** in the opt-in `ze_ai`
   sub-package `internal/component/ai/runner` using
   `charm.land/fantasy/providers/anthropic` and
   `charm.land/fantasy/providers/openai`, with laptop-side relay header
   injection (`x-api-key` for Anthropic, `Authorization: Bearer` for OpenAI) so
   credentials never leave the engineer's laptop.
3. **Router-side RBAC kill switch and structured audit attribution**:
   `request ai` and `request ai chat` carry `VerbRequest` (`RoleAction`,
   `IsReadOnlyVerb("request") == false`) and are evaluated under `authz`
   **`edit`** rules (`internal/component/authz/authz.go` `Profile.Authorize`),
   so built-in `read-only` denies them by default and denying `request ai` in
   any `authz` profile cleanly blocks AI turns without adding an `ai {}`
   router config section (naming the denying profile via a new
   `Store.AuthorizeWithProfilesDetail` helper). Structured audit records in
   `internal/core/audit` (`action_ai.go` defining `ActionAITurn` and
   `ActionAIToolCall`, recording `via=ai` in `Detail` with secret leaves
   masked) attribute every AI-initiated turn and tool call to the
   authenticated SSH operator alongside the shared `Dispatcher` accounting
   hook (`docs/architecture/aaa-tacacs.md`).
4. **Documentation updates** keeping `docs/guide/ssh-ai-assistant.md` (with its
   architecture diagram) and `docs/architecture/ai-assistant.md` accurate for
   multi-turn chat, native providers, and RBAC/audit behavior.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform boundaries and compile-tag isolation
  → Constraint: All new provider imports (`anthropic`, `openai`) remain inside opt-in `ze_ai` `internal/component/ai/runner` (never imported by always-on packages).
- [ ] `docs/architecture/ai-assistant.md` - Planned architecture, diagram, SSH handshake, laptop config, compact tool set, and facts
  → Decision: Zero `ai {}` configuration on the router; RBAC provides the organization-level kill switch.
- [ ] `docs/architecture/aaa-tacacs.md` - Shared AAA/RBAC and audit event recording
  → Constraint: Audit records attribute AI-invoked commands to the authenticated SSH operator identity with a distinguishing source/tag field.
- [ ] `docs/architecture/config/yang-config-design.md` - Terminal key conventions (`Ctrl+C` vs `Ctrl+D`)
  → Constraint: `Ctrl+C` cancels the active AI turn (never quits the editor); `Ctrl+D` on an empty input exits the chat overlay back to the editor.
- [ ] `docs/architecture/cli/command-verbs.md` - Verb-first CLI grammar
  → Constraint: Interactive chat is launched via `request ai chat`, sibling to `request ai <prompt>`.
- [ ] `docs/guide/config-editor.md` - Session editor model ownership and teardown
  → Constraint: Conversation history is strictly per-session in memory and released on `Model.Close()`.

**Key insights:**
- Reuses Spec 1's reverse SSH channel (`ze-ai-forward@ze-software.com`) unchanged for Anthropic and OpenAI — only the laptop relay's injected header name differs by profile type.
- Keeps zero `ai {}` router config by using existing `internal/component/authz` profile rules to allow or deny `request ai`.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/cli/client/main.go` - `ze cli` client entrypoint (`--remote <host:port>`).
- [ ] `internal/component/cli/sshclient/terminal.go` - Pre-shell `Setenv` handshake in `RunInteractive`.
- [ ] `internal/component/authz/authz.go` - `Profile.Authorize`, `builtinReadOnlyProfile` (`Edit: Section{Default: Deny}`), and `Store.AuthorizeWithProfiles` (returns only `Action`, not the denying profile name).
- [ ] `internal/core/audit/audit.go` - `audit.Entry`, `audit.Recorder`, `audit.Log`, `audit.SSH`, and `Action*` constants (no AI action constant exists yet).
- [ ] `internal/component/command/verbs.go` - Declares `VerbRequest` as `RoleAction` (`IsReadOnlyVerb("request") == false`).
- [ ] `docs/architecture/ai-assistant.md` - Design baseline and Facts table established with Spec 1.

**Behavior to preserve:**
- Spec 1's one-shot `request ai <prompt>` continues to work unchanged for `openai-compatible` profiles.
- Candidate-config staging stays strictly non-committing; human always executes `commit` or `commit confirmed`.
- `ze` built without `ze_ai` (opt-in outside `feature-gates.txt`) links zero Fantasy provider symbols (`openaicompat`, `anthropic`, `openai`).
- Built-in `read-only` profile denies `request ai` and `request ai chat` by default (since `request` is evaluated under `edit`) and cannot run mutating commands or stage candidate edits via AI.

**Behavior to change:**
- `internal/component/ai/runner` adds `anthropic` and `openai` provider factories alongside `openaicompat` (keeping `internal/component/ai` always-on with zero Fantasy imports), and `internal/component/ai`'s command-only `ze-ai-cmd.yang` schema (added by Spec 1) adds child `container chat` (`config false`).
- `internal/component/cli/sshclient` injects `x-api-key` for `anthropic` profiles and `Authorization: Bearer` for `openai` / `openai-compatible` profiles (stripping any router-supplied copy first).
- `internal/component/cli` adds the `request ai chat` multi-turn overlay via `RegisterView` (factory injected by `cmd/ze/hub/session_factory.go` via `Model.viewFactories`) with scrollable transcript, bounded history, live tool status, and clean `Ctrl+C` / `Ctrl+D` / `Esc` semantics.
- `internal/component/authz` adds `Store.AuthorizeWithProfilesDetail` so refusals of `request ai` / `request ai chat` (evaluated under **`edit`** rules) name the denying authorization profile matching Ze's `opererr` refusal shape.
- `internal/core/audit` adds `action_ai.go` (`ActionAITurn`, `ActionAIToolCall`) recording `Surface: audit.SSH`, `Actor`, `RemoteAddr`, `Outcome`, and redacted `Detail` (`via=ai ...`), while `ze_execute` tool calls continue through the shared `Dispatcher` accounting hook.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Spec 1 SSH reverse channel & `openaicompat` runner | `spec-ssh-ai-1-relay-and-agent` | One-shot `request ai <prompt>` over `ze-ai-forward@ze-software.com` | Extends: adds native `anthropic`/`openai` providers and multi-turn chat loop on the same channel |
| Bubble Tea session editor | `internal/component/cli` (`docs/guide/config-editor.md`) | Renders interactive editor views, handles `Ctrl+C` and `Ctrl+D`, joins workers on `Model.Close()` | Extends: adds an overlay view for `request ai chat` reusing the same key and lifetime contracts |
| Interactive CLI view registration | `internal/component/cli/view_registry.go` `viewSpec`, `internal/component/cli/register_view_dashboard.go` `RegisterView`, `cmd/ze/hub/session_factory.go` | Registers interactive TUI views inside `package cli` (`viewSpec` is unexported) and injects concrete factories via `Model.viewFactories` from the hub orchestrator | Extends: registers the `request ai chat` overlay inside `internal/component/cli` and injects its session factory from `cmd/ze/hub/session_factory.go` so `cli` never imports `internal/component/ai` or `charm.land/fantasy` |
| RBAC `Store` and built-in profiles | `internal/component/authz/authz.go` `Profile.Authorize`, `Store.AuthorizeWithProfiles`, `builtinReadOnlyProfile` | Evaluates `run` rules for read verbs and `edit` rules for action/mutation verbs (`request` is `RoleAction`, evaluated under `edit`; `builtinReadOnlyProfile` sets `Edit: Section{Default: Deny}`); `AuthorizeWithProfiles` returns only `Action` | Extends: adds `Store.AuthorizeWithProfilesDetail` returning `(Action, string)` so refusals name the denying profile (or report no applicable profile); denies `request ai` under `read-only` by default |
| Local structured audit log | `internal/core/audit/audit.go` `audit.Entry`, `audit.Recorder`, `audit.Log`, `audit.SSH`, `Action*` | Append-only structured audit records with `Timestamp`, `OpID`, `Actor`, `RemoteAddr`, `Surface`, `Action`, `Detail`, `Outcome`; no AI action constants exist yet | Extends: adds `internal/core/audit/action_ai.go` (`ActionAITurn`, `ActionAIToolCall`) recording `via=ai` and redacted command/path in `Detail` while leaving `audit.Entry` JSON schema backward-compatible |
| Shared command dispatcher accounting | `internal/component/plugin/server/command.go` `Dispatcher` (`docs/architecture/aaa-tacacs.md`) | Accounts every dispatched command before lookup and authorization | Preserved: every `ze_execute` tool call flows through the single shared `Dispatcher` accounting hook |
| Laptop `ai.conf` | `docs/architecture/ai-assistant.md` | Holds `openai-compatible` profiles under `$XDG_CONFIG_HOME/ze/ai.conf` | Extends: permits `type anthropic` and `type openai` with default cloud base URLs when `base-url` is omitted |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | system door | "A compile tag is a boundary, and code MUST NOT reach across it." | agrees | Native `anthropic` and `openai` provider imports stay inside opt-in `ze_ai` `internal/component/ai/runner` |
| `docs/architecture/ai-assistant.md` | Facts | architecture doc | "`charm.land/fantasy` (`github.com/charmbracelet/fantasy`) is Apache-2.0 licensed, splits LLM backends into `providers/openaicompat`, `providers/openai`, `providers/anthropic`, `providers/google`, `providers/bedrock`, `providers/azure`, and `providers/openrouter`, and supports `WithBaseURL`, `WithAPIKey`, and `WithHTTPClient` (`option.HTTPClient`, accepting `*http.Client`) options on `providers/openaicompat` at `v0.48.6` (~13M net new vendor, `x/net v0.65.0`, `x/text v0.45.0`)" | agrees | `providers/openai` (already vendored) and `providers/anthropic` (present in the Go module cache at `v0.48.6`, importing `anthropic-sdk-go`, AWS SDK v2, and `golang.org/x/oauth2/google`) both expose `WithBaseURL`, `WithAPIKey`, and `WithHTTPClient`; Thomas approved Option (a) on 2026-12-21 to vendor `providers/anthropic` for `ze_ai` builds only (see `C-2`) |
| `docs/architecture/cli/command-verbs.md` | The axis: does the command change the system | architecture doc | "`request` is the general word for a change that none of them names." | agrees | `request ai` and `request ai chat` carry `VerbRequest` (`RoleAction`), evaluated under `authz` `edit` rules rather than `run`, so built-in `read-only` denies them by default |
| `docs/architecture/aaa-tacacs.md` | Accounting hangs off one dispatch point | architecture doc | "Every dispatched command, from SSH exec, the interactive TUI, the local CLI and the API, is accounted before lookup and authorization." | agrees | Every `ze_execute` tool call flows through the single shared `Dispatcher` accounting hook, alongside `internal/core/audit` records for AI turns and tool calls |
| `docs/guide/config-editor.md` | Usage | guide doc | "The model owner MUST close the model before releasing its editor or borrowed store" | agrees | The `request ai chat` overlay holds ephemeral per-session history, cancels active turns cleanly, and leaves staged candidate edits intact on close/exit |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-01) | "we should use/store the hash" | agrees | Extends Spec 1's command-only `ze-ai-cmd.yang` with `config false` `container chat`; adds no config YANG module; existing precompilation and cache checks stay unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-01) | "A fresh download generates the" | agrees | Extends Spec 1's command-only `ze-ai-cmd.yang` with `config false` `container chat`; adds no config YANG module; existing precompilation and cache checks stay unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-12-02) | "The interactive CLI and config" | agrees | AI turn cancellation uses Ctrl+C without quitting the editor; empty Ctrl+D exits cleanly |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived subsystem page (2026-10-12) | "The settings a client gives feature" | agrees | Extends Spec 1's command-only `ze-ai-cmd.yang`; adds no config YANG module or client config leaf |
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
| `docs/architecture/api/commands.md` | Design decisions | derived subsystem page (2026-12-09) | "A word left over after a command's" | agrees | Preserved; this spec uses canonical verb-first request ai commands and leaves show/pipe/peer grammar unchanged |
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
| `docs/architecture/cli/command-completion.md` | Design decisions | derived subsystem page (2026-12-10) | "key that declares a value" | agrees | Preserved; limit-key completion behavior is unchanged by this spec |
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
| `docs/architecture/hub-architecture.md` | Design decisions | derived subsystem page (2026-12-13) | "Start interfaces first, then configured" | agrees | Zero router ai {} config; SSH startup and interface/routing apply ordering stay unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | derived subsystem page (2026-12-13) | "Start eligible routing protocols in" | agrees | Zero router ai {} config; SSH startup and interface/routing apply ordering stay unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | derived subsystem page (2026-12-13) | "Start configured SSH without waiting" | agrees | Zero router ai {} config; SSH startup and interface/routing apply ordering stay unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | derived subsystem page (2026-12-13) | "Stagger eligible routing protocol starts" | agrees | Zero router ai {} config; SSH startup and interface/routing apply ordering stay unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | derived subsystem page (2026-12-14) | "The three ordering decisions of" | agrees | Zero router ai {} config; SSH startup and interface/routing apply ordering stay unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | derived subsystem page (2026-12-14) | "Order BGP in the routing configuration" | agrees | Zero router ai {} config; SSH startup and interface/routing apply ordering stay unchanged |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived subsystem page (2026-12-01) | "With no daemon running, a command" | agrees | Unrelated external-plugin query decision; ze_ai is an in-process component behind a compile-out seam |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Laptop: `ai.conf` profiles with `type anthropic` or `type openai` (optional `base-url` override for corporate proxies/gateways).
- Router CLI: operator types `request ai chat` inside an authenticated SSH session.

### Transformation Path
1. `ze cli` reads the profile, sends `ZE_AI_PROVIDER` (`anthropic` or `openai`) and `ZE_AI_MODEL` in `Setenv`, and registers the reverse channel handler configured with the provider's header injection rule (`x-api-key` for Anthropic, `Authorization: Bearer` for OpenAI).
2. Router checks RBAC **`edit`** permission for `request ai` / `request ai chat` via `Store.AuthorizeWithProfilesDetail` (`request` is `RoleAction`, `IsReadOnlyVerb("request") == false`); if denied, refuses immediately with an `opererr` naming the denying authorization profile (or reporting no applicable profile) and opens no reverse channel.
3. On allow, the session editor opens the `request ai chat` overlay (registered via `RegisterView` from `ze-ai-cmd.yang`, added by Spec 1) holding a bounded in-memory message history for this session.
4. Each submitted user turn invokes the `ze_ai` Fantasy runner using the matching provider (`anthropic`, `openai`, or `openaicompat`), streams tokens and tool-call status lines into the transcript, records `internal/core/audit` entries (`ActionAITurn`, `ActionAIToolCall`) with `Surface: audit.SSH`, `Actor`, `RemoteAddr`, `Outcome`, and redacted `Detail` (`via=ai ...`), and routes every `ze_execute` call through the shared `Dispatcher` accounting hook.
5. `Ctrl+C` cancels the active turn without losing history or exiting; `Esc` or `Ctrl+D` on an empty prompt closes the overlay and prints any pending `show config diff`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Laptop relay ↔ Anthropic / OpenAI API | HTTPS with laptop-injected `x-api-key` or `Authorization: Bearer`, laptop DNS and TLS roots | Yes |
| Router `authz` ↔ `request ai chat` | Existing profile **`edit`** evaluation via `Store.AuthorizeWithProfilesDetail` under authenticated SSH identity | Yes |
| Router `ze_ai` tool bridge ↔ Audit log | `internal/core/audit` (`ActionAITurn`, `ActionAIToolCall`) with `via=ai` redacted `Detail` plus shared `Dispatcher` accounting hook | Yes |

### Changed-Wire Census

**Search evidence:** Builds directly on Spec 1's `ZE_AI_PROVIDER` values and `ze-ai-forward@ze-software.com` channel. `grep -rn "ZE_AI_\|ze-ai-forward" internal/ cmd/ docs/ plan/` returned zero existing matches on 2026-12-20.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `ZE_AI_PROVIDER` values `anthropic`, `openai` | writer | `internal/component/cli/sshclient/` handshake | Extends Spec 1 enum (`openai-compatible`) | Additive values; existing `openai-compatible` unchanged |
| `ZE_AI_PROVIDER` values `anthropic`, `openai` | reader | `internal/component/ssh/` + `internal/component/ai/` seam + `internal/component/ai/runner` provider registry | Extends Spec 1 reader | Unknown value refused without blocking ordinary SSH login |
| Laptop relay auth header injection (`x-api-key`, `Authorization: Bearer`) | writer | `internal/component/cli/sshclient/` relay handler | Extends Spec 1 relay | Router-supplied auth headers stripped unconditionally before injection |
| Laptop relay auth header injection (`x-api-key`, `Authorization: Bearer`) | reader | External Anthropic / OpenAI (or corporate gateway) HTTPS endpoints | Outside repository | Standard vendor auth headers consumed by upstream LLM APIs |

### Integration Points
- `internal/component/ai` - adds child `container chat` in always-on `yang/ze-ai-cmd.yang` (zero Fantasy imports) and provider-type hook on the seam; `internal/component/ai/runner` - adds `providers/anthropic` and `providers/openai` registrations (opt-in `ze_ai` outside `feature-gates.txt`).
- `internal/component/cli` - adds `request ai chat` overlay Bubble Tea sub-model via `RegisterView` and bounded transcript history.
- `internal/component/cli/sshclient` - adds provider-specific header injection and default HTTPS base URLs for `anthropic` and `openai`.
- `internal/component/authz` - adds `Store.AuthorizeWithProfilesDetail` returning `(Action, string)` and tests `request ai` under `edit` policy rules (built-in `read-only` denies by default).
- `internal/core/audit` - adds `action_ai.go` (`ActionAITurn`, `ActionAIToolCall`) for structured AI audit records.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | `request ai chat` and `request ai` run `Store.AuthorizeWithProfilesDetail` before dialing any reverse channel; `candidate_set`/`candidate_delete` check `authz`; `ze_execute` routes through shared `Dispatcher` |
| No unintended coupling | Yes | `internal/component/authz`, `internal/core/audit`, and `internal/component/cli` do not import `internal/component/ai` or `charm.land/fantasy`; verified by `TestBuildTag_AI_` and `./le arch tier check` |
| No duplicated functionality | Yes | Reuses Spec 1 reverse channel (`ze-ai-forward@ze-software.com`), tool bridge, and `[y/N]` action confirmation |
| Zero-copy preserved where applicable | Yes | Streaming HTTP/SSE relay forwards via `io.Copy`; no redundant buffering added |
| Registration over hardcoding, outbound | Yes | `internal/component/ai/runner/providers.go` dispatches `openaicompat`, `openai`, and `anthropic` via `providerRegistry` map (`TestProviderRegistryDispatch`) |
| Registration over hardcoding, inbound | Yes | `internal/component/ssh/ai_forward.go` validates via `sshclient.IsSupportedAIProvider` and `cmd/ze/hub/view_factory.go` registers `cli.ViewKeyAIChat` through `Model.SetViewFactory` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Spec 1's reverse channel carries Anthropic and OpenAI streaming SSE APIs without protocol changes | Both APIs use HTTP/1.1 + SSE over TLS (terminated at the laptop relay) | Adjust relay streaming headers (`anthropic-version`, etc.) | `TestRelayAnthropicAndOpenAIHeaderInjection` | confirmed |
| A-2 | Existing `authz` `edit` rule matching covers `request ai` and `request ai chat` without schema changes | `internal/component/command/verbs.go` gives `VerbRequest` role `RoleAction` (`IsReadOnlyVerb("request") == false`); `internal/component/authz/authz.go` evaluates `isReadOnly == false` against `edit` | Add explicit `authz` `edit` rule match test | `TestAuthzProfileDeniesRequestAI` | confirmed |
| A-3 | Adding `providers/anthropic` and `providers/openai` does not add unacceptable `vendor/` bloat to `ze_ai` builds | Modular Fantasy provider sub-packages | Keep `anthropic` and `openai` behind separate build sub-tags or defer | Vendored in `11481de3ea` (`+19M` net, `123M -> 142M`); excluded from `!ze_ai` builds; approved by Thomas (`C-2`, Option (a)) | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Long multi-turn chat history exceeds local model context window | HTTP 400 context-length error from backend | Bound in-memory transcript history (default 40 messages / 64 KiB) with oldest-turn eviction and clear notice |
| R-2 | Anthropic API requires `anthropic-version` header passed through intact from Fantasy | HTTP 400 missing header from fake/real Anthropic endpoint | Relay strips only auth/hop-by-hop/host headers and preserves vendor protocol headers |
| R-3 | AI-initiated tool execution looks indistinguishable from human typing in audit logs | Audit review cannot tell human vs AI | Attach explicit `via=ai` / `ai-turn` metadata to every tool invocation audit entry |
| R-4 | Overlay steals terminal resize or `Ctrl+D` quit guard | Pending edits lost or mangled layout | Reuse existing `Model` resize propagation and pending-changes exit guard |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Interactive `request ai chat` overlay or Anthropic/OpenAI relay calls; one-shot `request ai <prompt>` and non-`ze_ai` builds stay unaffected. |
| How is it reverted? | Revert Spec 2 commits; Spec 1 and router configuration remain untouched. |
| Who else touches this path? | `internal/component/cli` and `internal/component/authz`; coordinate with concurrent editor/authz changes. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `request ai chat` inside SSH session | → | Chat overlay → multi-turn `ze_ai` runner → reverse channel → fake LLM | `TestRequestAIChatMultiTurnOverlay` |
| `ze cli` with `type anthropic` / `type openai` profile | → | Laptop relay injects `x-api-key` or `Authorization: Bearer` | `TestRelayAnthropicAndOpenAIHeaderInjection` |
| SSH user whose `authz` profile denies `request ai` | → | Refusal before any channel opens | `TestAuthzProfileDeniesRequestAI` |
| AI tool call executed during a turn | → | Audit sink receives operator identity + AI attribution | `TestAIAuditAttributionRecordsOperatorAndSource` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Operator runs `request ai chat`, sends two follow-up prompts, then presses `Esc` or `Ctrl+D` on empty prompt | Chat overlay retains turn 1 context for turn 2, streams tokens and tool status live, exits cleanly back to the editor, and displays pending `show config diff` | Oldest turns past the configured history bound are evicted with a visible notice |
| AC-2 | Operator presses `Ctrl+C` while turn 2 is streaming | Turn 2 cancels cleanly, prior transcript remains visible, overlay stays open for the next prompt, and editor does not exit | None: `Ctrl+C` must never quit the editor |
| AC-3 | Laptop `ai.conf` uses `type anthropic` or `type openai` (with optional corporate gateway `base-url`) | Laptop relay sends `x-api-key` (Anthropic) or `Authorization: Bearer` (OpenAI), preserves required vendor headers (such as `anthropic-version`), strips router-supplied auth headers, and streams SSE | None: API keys never leave the laptop |
| AC-4 | Operator's `authz` profile denies `request ai` in `edit` (including built-in `read-only`) or has no applicable profile | `request ai <prompt>` and `request ai chat` are refused with a plain `opererr` naming the denying authorization profile returned by `Store.AuthorizeWithProfilesDetail` (or stating no applicable profile resolved) and open zero reverse SSH channels | Operators whose profiles allow `request ai` in `edit` remain allowed |
| AC-5 | Built-in `read-only` operator runs `request ai chat`, OR a custom profile allows `request ai` in `edit` and `show` in `run` while denying config mutations (`config set`, `config delete`, etc.) in `edit` | Built-in `read-only` is denied `request ai chat` by default (matching `command-verbs.md` `RoleAction`). A custom read-only-AI profile opens `request ai chat` and succeeds on read tools (`ze_reference`, `show_skill`, read-only `ze_execute`), while every mutating `ze_execute` call and every `candidate_set`/`candidate_delete` tool call is denied by the same `authz` profile and returned as a refusal tool result to the model without mutating candidate state | None: AI never escalates past the operator's `authz` profile |
| AC-6 | AI runs a turn and invokes `ze_execute` or `candidate_set` | `internal/core/audit` records `ActionAITurn` / `ActionAIToolCall` with `Surface: audit.SSH`, authenticated `Actor`, `RemoteAddr`, `Outcome`, and redacted `Detail` (`via=ai ...`), and every `ze_execute` call also flows through the shared `Dispatcher` accounting hook | Secret leaf values stay masked in both audit records and accounting tokens |
| AC-7 | Operator reads `docs/guide/ssh-ai-assistant.md` | Documents `request ai chat`, Anthropic/OpenAI profiles, RBAC kill switch, audit attribution, and matches the diagram in `docs/architecture/ai-assistant.md` | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Has a multi-turn troubleshooting chat in `request ai chat`, then stages and reviews a fix | `request ai chat` → overlay transcript → multi-turn Fantasy loop → `candidate_set` → `Esc` → `show config diff` | `TestRequestAIChatMultiTurnOverlay` |
| 2 | Connects with `type anthropic` profile using laptop `ANTHROPIC_API_KEY` | `ai.conf` → `ZE_AI_PROVIDER=anthropic` → reverse channel → relay injects `x-api-key` → Anthropic endpoint | `TestRelayAnthropicAndOpenAIHeaderInjection` |
| 3 | Organization denies `request ai` in an operator RBAC profile | `request ai chat` → `authz` refusal before channel open | `TestAuthzProfileDeniesRequestAI` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestChatHistoryBoundAndEviction` | Enforces max message count and byte cap with oldest-turn eviction | PASS |
| `TestChatOverlayKeyBindings` | `Ctrl+C` aborts active turn; `Esc` / empty `Ctrl+D` exits overlay; non-empty `Ctrl+D` deletes forward | PASS |
| `TestProviderRegistryDispatch` | Selects `openaicompat`, `anthropic`, or `openai` by `ZE_AI_PROVIDER` without central switch outside registry | PASS |
| `TestRelayAnthropicAndOpenAIHeaderInjection` | Injects `x-api-key` or `Authorization: Bearer`, strips router auth headers, preserves `anthropic-version` | PASS |
| `TestAuthzProfileDeniesRequestAI` | Profile denying `request ai` in `edit` (including built-in `read-only`) blocks execution, names the denying profile via `AuthorizeWithProfilesDetail`, and opens no SSH channel | PASS |
| `TestReadOnlyProfileBlocksAICandidateEdits` | Built-in `read-only` denies `request ai chat`; custom profile allowing `edit` for `request ai` while denying config mutations can query via AI but cannot run `candidate_set` or mutating commands | PASS |
| `TestAIAuditAttributionRecordsOperatorAndSource` | `internal/core/audit` records `ActionAITurn`/`ActionAIToolCall` with `Surface: audit.SSH`, username, `via=ai` redacted `Detail`, and `ze_execute` hits shared `Dispatcher` accounting | PASS |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Chat history max messages | `2..200` (default `40`) | `200` | `1` | `201` |
| Chat history max bytes | `4096..524288` (default `65536`) | `524288` | `4095` | `524289` |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `TestRequestAIChatMultiTurnOverlay` | `internal/component/cli/` | Multi-turn conversation with fake LLM stages candidate edit and returns to diff | PASS |
| `ssh-ai-rbac-deny` | `test/plugin/ssh-ai-rbac-deny.ci` (actual live-daemon path; `test/cli/` does not exist) | Verifies RBAC-denied user cannot run `request ai` or `request ai chat` | PASS (80/80 stress-repro) |

### Interop Tests (Scope: protocol)
N-A: Uses the same internal `ze-ai-forward@ze-software.com` SSH channel established in Spec 1; no external routing protocol changes.

## Subsystems changed
- `internal/component/ai` - add child `container chat` in always-on `yang/ze-ai-cmd.yang` (zero Fantasy imports) and provider-type hook on the seam; `internal/component/ai/runner` - add `anthropic` and `openai` Fantasy provider registrations and bounded multi-turn session history
- `internal/component/cli` - add `request ai chat` interactive overlay via `RegisterView` (`Model.viewFactories` injected by `cmd/ze/hub/session_factory.go`), streaming tool status, and key bindings
- `internal/component/cli/sshclient` - Add provider-specific relay header injection (`x-api-key`, `Authorization: Bearer`) and default HTTPS endpoints
- `internal/component/authz` - Add `Store.AuthorizeWithProfilesDetail` and enforce `request ai` under `edit` policy rules
- `internal/core/audit` - Add `action_ai.go` (`ActionAITurn`, `ActionAIToolCall`) for structured AI audit records

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | Adds child `container chat` (`config false`) in `ze-ai-cmd.yang` (added by Spec 1); zero `ai {}` router config root |
| YANG validation constraints | N-A | No config constraints; `chat` takes no required leaf arguments |
| YANG custom validators | N-A | Command-only schema; no config validators |
| CLI commands/flags | Yes | Adds `request ai chat` declared in `ze-ai-cmd.yang` and wired via `RegisterView` (`internal/component/cli`) |
| CLI grammar (keyword before value) | Yes | Canonical verb `request ai chat` |
| Editor autocomplete | Yes | Derived automatically from `ze-ai-cmd.yang` |
| Functional test for new RPC/API | Yes | `TestRequestAIChatMultiTurnOverlay`, `test/cli/ssh-ai-rbac-deny.ci` |
| Pipe completeness | N-A | Interactive overlay TUI, not a pipe-rendered data command |
| Env var registration | No | Reuses Spec 1's `ZE_AI_*` session fields |
| Doctor check for runtime dependencies | No | No new router runtime dependency |
| Doctor code per problem class | No | Refusals return plain-word `opererr` messages with fix |
| Prometheus counters/metrics | No | Optional future work if operators request AI metrics |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not a BGP family change |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/ai-first.md` |
| 2 | Config syntax changed? | No | Router config unchanged; laptop `ai.conf` provider types updated in `docs/guide/ssh-ai-assistant.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` (`request ai chat`) |
| 4 | API/RPC added/changed? | No | No REST/gRPC/MCP endpoint change |
| 5 | Plugin added/changed? | No | `ze_ai` component only |
| 6 | Has a user guide page? | Yes | `docs/guide/ssh-ai-assistant.md` |
| 7 | Wire format changed? | Yes | `docs/architecture/ai-assistant.md` (`ZE_AI_PROVIDER` values) |
| 8 | Plugin SDK/protocol changed? | No | `pkg/` untouched |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | No RFC changed |
| 10 | Test infrastructure changed? | No | Standard Go and `.ci` tests |
| 11 | Affects daemon comparison? | No | Not tracked |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ai-assistant.md` |
| 13 | Route metadata keys added/changed? | N-A | No route metadata change |
| 14 | Prometheus counters added/changed? | No | None added |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/guide/ssh-ai-assistant.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | No | Verify via `./le spec citation anchors` during implementation |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Update examples in `docs/guide/ssh-ai-assistant.md` |

## Design presentation

### What changes

Engineers gain a multi-turn `request ai chat` overlay inside the SSH session
editor with scrollable history and live tool status, native Anthropic and OpenAI
provider support with laptop-side credential injection, and zero-config
organization control through existing `authz` RBAC profiles and AI-attributed
audit logs.

### Before and after

1. **Multi-turn troubleshooting:** Before (after Spec 1), each `request ai`
   invocation is a single prompt with no conversation memory. After,
   `request ai chat` opens an interactive transcript where follow-up questions
   share session context and `Esc` returns straight to `show config diff`.
2. **Cloud providers:** Before (after Spec 1), only `openai-compatible`
   endpoints work. After, `type anthropic` and `type openai` work directly
   with `ANTHROPIC_API_KEY` / `OPENAI_API_KEY` kept solely on the laptop.
3. **Router-side control:** Before, there is no AI-tagged audit marker or
   explicit RBAC kill-switch test. After, denying `request ai` in an operator
   profile blocks AI turns before opening any reverse channel, and audit logs
   mark every AI-initiated tool execution.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Dedicated `system ai allow-ssh-forward` router config toggle | Adds router configuration for something existing `authz` RBAC profiles already express cleanly |
| Persisting chat transcripts to `zefs` | Creates unnecessary secret/PII retention on the router; ephemeral per-session history is safer and simpler |
| Routing Anthropic/OpenAI through a mandatory local LiteLLM proxy | Adds extra laptop setup when Fantasy already ships native `providers/anthropic` and `providers/openai` |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Router-side AI kill switch | (a) Existing `authz` RBAC profile denying `request ai` with zero new router config (recommended); (b) Add a dedicated `system ai` toggle in YANG | (a) approved by Thomas (2026-12-20): "yes, I agree with your suggestions" |
| C-2 | `charm.land/fantasy` `providers/anthropic` and `providers/openai` signatures and transitive vendor dependencies (`docs/architecture/ai-assistant.md` Facts): `providers/openai` is already vendored at `v0.48.6` with zero new deps; `providers/anthropic` exposes `WithBaseURL`, `WithAPIKey`, and `WithHTTPClient` but unconditionally imports `anthropic-sdk-go` (`/bedrock`, `/vertex`), pulling `github.com/aws/aws-sdk-go-v2` and `golang.org/x/oauth2/google` (permissive licenses, excluded from `!ze_ai` builds) into `vendor/` | (a) Vendor `providers/anthropic` as planned (recommended); (b) Keep `providers/openai` and `providers/openaicompat` only | (a) confirmed by Thomas (2026-12-21): "a" (after initial approval 2026-12-20: "yes, I agree with your suggestions") |

## Implementation Steps

1. **Phase 1: Verify Fantasy provider signatures, wiring & provider registry (MANDATORY FIRST)** -- Verify `providers/anthropic` and `providers/openai` constructor options (`WithBaseURL`, `WithHTTPClient`) and `vendor/` size delta (per `C-2`), add provider registry seam in `internal/component/ai`, add child `container chat` in `ze-ai-cmd.yang`, and wire `request ai chat` via `RegisterView`.
   - Tests: `TestProviderRegistryDispatch`.
2. **Phase 2: Laptop relay header injection** -- Extend `sshclient` relay for `type anthropic` (`x-api-key`) and `type openai` (`Authorization: Bearer`) with vendor header pass-through.
   - Tests: `TestRelayAnthropicAndOpenAIHeaderInjection`.
3. **Phase 3: Multi-turn chat overlay** -- Implement bounded in-memory history, scrollable Bubble Tea transcript, streaming tool status, and `Ctrl+C` / `Esc` / `Ctrl+D` behavior.
   - Tests: `TestChatHistoryBoundAndEviction`, `TestChatOverlayKeyBindings`, `TestRequestAIChatMultiTurnOverlay`.
4. **Phase 4: RBAC kill switch & audit attribution** -- Add `Store.AuthorizeWithProfilesDetail` in `internal/component/authz/authz.go`, add `internal/core/audit/action_ai.go` (`ActionAITurn`, `ActionAIToolCall`), enforce `request ai` under `edit` rules before opening any reverse channel, verify custom read-only-AI profile enforcement, and confirm `ze_execute` routes through the shared `Dispatcher` accounting hook.
   - Tests: `TestAuthzProfileDeniesRequestAI`, `TestReadOnlyProfileBlocksAICandidateEdits`, `TestAIAuditAttributionRecordsOperatorAndSource`, `test/cli/ssh-ai-rbac-deny.ci`.
5. **Phase 5: Docs update** -- Update `docs/guide/ssh-ai-assistant.md`, `docs/guide/command-reference.md`, and `docs/architecture/ai-assistant.md`.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-7 demonstrated |
| Security | Anthropic/OpenAI credentials never reach router; `authz` deny opens zero reverse channels |
| Concurrency | Race-free history updates, clean `Ctrl+C` cancel, clean `Model.Close()` join |
| Audit | AI tool invocations carry authenticated username and AI-origin tag with secrets masked |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Multi-turn chat overlay & provider tests | Scoped `go test` on `internal/component/ai`, `internal/component/cli`, `internal/component/cli/sshclient`, `internal/component/authz`, `internal/core/audit` |
| RBAC deny functional test | `test/cli/ssh-ai-rbac-deny.ci` |
| Updated guide and architecture doc | `./le doc consistency` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Auth header isolation | Router-supplied `x-api-key` and `Authorization` stripped before laptop injection |
| RBAC enforcement | No tool bypasses the operator's `authz` profile |
| Audit integrity | AI-attributed entries never leak secret leaf values |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails on behavior mismatch | Re-read Spec 1 and `authz` source |
| Lint failure | Fix inline |
| 3 fix attempts failed | STOP and report all 3 approaches |

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| RBAC profile as router kill switch | Dedicated `system ai` YANG block | Preserves zero router AI config while giving organizations explicit control |
| Ephemeral in-memory chat history | Persistent `zefs` transcript | Avoids retaining sensitive router state or prompts on disk |
| Native Fantasy `anthropic` and `openai` providers | Mandatory local proxy | Better laptop ergonomics using the same reverse SSH channel |

## Known Limitations
- Google Gemini, AWS Bedrock, and Azure providers are not included in this spec (operators can reach them via `openai-compatible` gateways or add provider registrations later).
- Persistent cross-session chat history is intentionally excluded.

## RFC Documentation (Scope: protocol)
N-A: Scope is `cli`.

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
- [ ] AC-1..AC-7 all demonstrated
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
- [ ] **Commit B:** `remove plan/post-release/features/spec-ssh-ai-2-interactive-tui-and-providers.md` only

## Review Gate

<!-- Independent Round 1 ran inline during /ze-close. Fixes for code-1 and code-2
     are applied on disk and await main-thread scoped reruns plus an independent
     ze-read Round 2 review before ./le spec review record verdict CLEAN. -->

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/ssh-ai-2-interactive-tui-and-providers-84ab83bc-ecc0-4d0e-a7ab-1f1e19ce090e.md` (1298 files, `verdict=clean`) |
| `./le spec review check` | clean |
| Rounds | 2 (Run 1 found/fixed `code-1` and `code-2`; Run 2 independent `ze-read` review CLEAN) |
| Reviewer lenses used | All 3 lenses (wiring/completeness/spec+design-docs, security/guard/concurrency/allocation, 7-question Go style pass) |

### Run 1 (independent `/ze-close` inline review over `spec2-diff.patch` + `11481de3ea`)

| # | Severity | Lens | Finding | Location | Status |
|---|----------|------|---------|----------|--------|
| code-1 | BLOCKER | Security / Guard audit | `hubAIToolBridge.authorizeCandidateMutation` returned `nil` (allow) when `b.aiSess == nil` or `b.aiSess.Authorizer == nil`, contradicting sibling `authorizeAIAction` (`sshSessionPolicy` deny-all). | `cmd/ze/hub/view_ai.go` `hubAIToolBridge.authorizeCandidateMutation` | resolved (Run 2 + rerun + lint) |
| code-2 | ISSUE | Allocation / Style Q2 | `validateHistoryRoles` checked roles only and did not bound `len(req.History)` or total content bytes before `convertHistoryMessages` allocated `make([]fantasy.Message, 0, len(history))`. | `internal/component/ai/runner/runner.go` `validateHistoryRoles`, `convertHistoryMessages` | resolved (Run 2 + rerun + lint) |
| code-3 | NOTE | Wiring / Style Q5 | `internal/component/ai/seam.go` defines `ChatHistory`, `NewChatHistory`, `ValidateChatHistoryLimits` with zero non-test callers because `internal/component/cli/model_ai_chat.go` intentionally mirrors it as `aiChatHistory` across the zero-`ai`/zero-Fantasy boundary (`ai.MaxChatMaxMessages`/`ai.MaxChatMaxBytes` are now consumed by `runner.go`). | `internal/component/ai/seam.go`, `internal/component/cli/model_ai_chat.go` | noted |
| code-4 | NOTE | Security / Audit | `recordAITurn` passes free-text `prompt` through `redact.Command`, which masks PEM keys, password hashes, and Ze credential-keyword values (`password`, `plaintext-*`, `content`), not arbitrary free-text `api-key=...` or `Bearer ...` strings. | `cmd/ze/hub/view_ai.go` `runAISessionTurn`, `internal/core/redact/redact.go` `Command` | noted |
| spec-1 | NOTE | Spec completeness | Integration Checklist, Deliverables Checklist, and Implementation Steps still mention `test/cli/ssh-ai-rbac-deny.ci`; `test/cli/` does not exist and Phase 4 placed the test at `test/plugin/ssh-ai-rbac-deny.ci`. | `plan/post-release/features/spec-ssh-ai-2-interactive-tui-and-providers.md`, `test/plugin/ssh-ai-rbac-deny.ci` | noted |
| spec-2 | NOTE | Automated light checks | Pre-existing unrelated failures: `./le repo check` flagged `internal/component/bgp/plugins/watchdog/` (`pool_request.go` and `server.go`); `./le doc check all` flagged rule-gate-map in `internal/le/feature/register.go`; `./le spec citation check` listed 8 dangling refs (none referencing `spec-ssh-ai-2`). | unrelated packages | noted |

**Style pass (`docs/contributing/ze-go-style.md`, all 7 questions):**
- Q1 (`panic()` trace): Checked every `panic(` in changed files (`internal/component/ai/runner/providers.go` `registerProvider`, init-only registration; `internal/component/ai/runner/runner.go` `convertHistoryMessages`, guarded by `validateHistory`; `internal/component/authz/register.go` `init()`, pre-existing init registration). None peer-reachable (0 BLOCKERs).
- Q2 (bounds): Found and fixed `code-2` (history count/byte cap in `runner.go`). Other loops/queues/channels bounded (`ChatHistory`/`aiChatHistory`, `outputBuffer`, `liveViewDrainBatchMax`, `MaxAIConcurrentChannels=4`, `aiMaxRedirects=10`, `maxAIPipeStages=16`).
- Q3 (names): Clean (`providerSpec`, `denyingProfile`, `aiChatHistory`, `rawBaseURL`).
- Q4 (lifecycle/concurrency obligations): Documented `NOT safe for concurrent use` and `MUST` caller obligations on `ChatHistory`, `aiChatHistory`, `aiChatView`, `runAIChatWorker`, and `audit` AI helpers.
- Q5 (duplication): Intentional boundary mirror noted in `code-3`.
- Q6 (uninitialized/unvalidated state): Found and fixed `code-1` (fail-open nil guard in `authorizeCandidateMutation`).
- Q7 (return types): Minimal (`bool`, `(Action, string)`).

### Run 2+ (independent `ze-read` review `18bbc551` over `spec2-round1-fixes.patch`)

- **`code-1` (BLOCKER): resolved.** `cmd/ze/hub/view_ai.go` `authorizeCandidateMutation` delegates unconditionally to `authorizeAIAction`, which returns `(false, "")` on `aiSess == nil` and wraps `Authorizer` through `sshSessionPolicy` (`cmd/ze/hub/service_ssh.go`, returning deny-all `sshMissingSessionPolicy{}`). `CandidateSet` and `CandidateDelete` run it before mutating callbacks; `recordTool` nil-guards `b.aiSess`/`Recorder`. `TestReadOnlyProfileBlocksAICandidateEdits` (`cmd/ze/hub/view_ai_test.go`) verifies both `nil session` and `nil authorizer` non-vacuously.
- **`code-2` (ISSUE): resolved.** `internal/component/ai/runner/runner.go` `validateHistory` (called from `validateRequest` before `convertHistoryMessages`) bounds `len(history) > ai.MaxChatMaxMessages` (200) and overflow-safe `len(msg.Content) > ai.MaxChatMaxBytes-totalBytes` (524288) using `opererr.New` + `textbuf.Buffer`. `TestProviderRegistryDispatch` (`internal/component/ai/runner/runner_test.go`) isolates both bounds without dialing.
- **New NOTE `code-5`:** `validateHistory` does not bound `req.Prompt` (emptiness only), and `ai.ChatHistory.AppendTurn` / `cli.aiChatHistory.appendTurn` retain one 2-message pair even if it alone exceeds `maxBytes`, so an oversized single turn would fail closed on the next turn (safe, no unbounded allocation).
- **7-question Go style pass:** clean; 0 peer-reachable `panic()`, bounds enforced before allocation, minimal return types.
- **Main-thread verification:** `./le test unit pkg path ./cmd/ze/hub/ run "TestReadOnlyProfileBlocksAICandidateEdits|TestAuthzProfileDeniesRequestAI|TestAIAuditAttributionRecordsOperatorAndSource"` -> `exit 0` (`1.545s`, `job-unit-pkg-89c2e120.log`); `./le test unit pkg path ./internal/component/ai/runner/ run "TestProviderRegistryDispatch"` -> `exit 0` (`1.121s`, `job-unit-pkg-79648afe.log`); `./le go lint run scope "./cmd/ze/hub/... ./internal/component/ai/runner/..."` -> `exit 0`, **`0 issues.`** across all 6 passes (default, integration, capability incl. `ze_ai`, appliance, fleet-ui, compile-out).
- **Verdict:** **CLEAN** (0 BLOCKER, 0 ISSUE).

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| code-1 | BLOCKER | `authorizeCandidateMutation` failed open on nil `aiSess` / `Authorizer` | `cmd/ze/hub/view_ai.go` `hubAIToolBridge.authorizeCandidateMutation` | Removed both permissive early returns so it delegates directly to fail-closed `authorizeAIAction`; regression subtests (`nil session`, `nil authorizer`) added to `TestReadOnlyProfileBlocksAICandidateEdits` in `cmd/ze/hub/view_ai_test.go` |
| code-2 | ISSUE | `validateHistoryRoles` left `req.History` count and byte size unbounded | `internal/component/ai/runner/runner.go` `validateHistory` | Renamed to `validateHistory`, enforced `len(history) <= ai.MaxChatMaxMessages` and overflow-safe `totalBytes <= ai.MaxChatMaxBytes`; regression subtests added to `TestProviderRegistryDispatch` in `internal/component/ai/runner/runner_test.go` |

### Fixes applied (5-part Diagnosis)
- **code-1 (`cmd/ze/hub/view_ai.go` `hubAIToolBridge.authorizeCandidateMutation`):** Symptom: returns `nil` (allow) when `b.aiSess == nil` or `b.aiSess.Authorizer == nil`. Root cause: permissive early returns bypassing `authorizeAIAction`. Owning layer: `cmd/ze/hub/view_ai.go`. `[workaround]`: keep early returns and assume callers always populate `aiSess.Authorizer` (rejected: violates fail-closed guard contract). `[source]`: delete both early returns and delegate directly to `authorizeAIAction(b.aiSess, cmd, false)`.
- **code-2 (`internal/component/ai/runner/runner.go` `validateHistory`):** Symptom: unbounded `req.History` slice allocation in `convertHistoryMessages`. Root cause: `validateHistoryRoles` checked role values without enforcing `ai.MaxChatMaxMessages` and `ai.MaxChatMaxBytes`. Owning layer: `internal/component/ai/runner/runner.go`. `[workaround]`: rely solely on `cli.aiChatHistory` (rejected: leaves direct runner callers unbounded). `[source]`: enforce both bounds in `validateHistory` before allocation.

---

## Implementation Summary

### What Was Implemented
- Provider seam, `container chat` YANG, and Fantasy provider registry (`02d2509dc7`): `internal/component/ai/{seam.go,register.go,yang/ze-ai-cmd.yang}`, `internal/component/ai/runner/{providers.go,register.go,runner.go}`, `cmd/ze/hub/build_tag_ai_absent_test.go`, `internal/core/credits/data/credits.json`, `website/data/dependencies.json`.
- Vendored `charm.land/fantasy/providers/anthropic` (`11481de3ea`, `+19M` net vendor, Thomas `C-2` Option (a)) and allowed exact AWS IAM doc example placeholder in secrets scanner (`10b854db76`).
- Native `anthropic` and `openai` laptop config, SSH handshake validation, and relay header injection with `/v1` deduplication (`600487370e`): `internal/component/cli/client/ai_config.go`, `internal/component/cli/sshclient/ai_relay.go`, `internal/component/ssh/ai_forward.go`.
- Multi-turn `request ai chat` interactive overlay (`13db9eee54`): `internal/component/cli/{register_view_ai.go,model_ai_chat.go}` with bounded ephemeral history, scrolling, streaming, `[y/N]` action confirmation, `Ctrl+C` cancel, and `Esc`/empty `Ctrl+D` exit with uncommitted diff.
- Pre-channel RBAC kill switch, `Store.AuthorizeWithProfilesDetail`, `audit.ActionAITurn`/`ActionAIToolCall`, hub `ViewKeyAIChat` wiring, and `test/plugin/ssh-ai-rbac-deny.ci` (`a5725e4cb1`).
- Documentation updates (`2f4ceac7ad`): `docs/architecture/ai-assistant.md`, `docs/guide/ssh-ai-assistant.md`, `docs/guide/command-reference.md`, `docs/features/ai-first.md`, `features/ai-first-design.md`.
- Closure Round 1 fixes (verified by reruns, 6-pass lint, and independent Round 2 `ze-read` review `18bbc551`): fail-closed `authorizeCandidateMutation` (`cmd/ze/hub/view_ai.go`), bounded `validateHistory` (`internal/component/ai/runner/runner.go`), README sync (`internal/component/ai/README.md`), and news fragment (`website/changes/fragments/ssh-ai-2-interactive-tui-and-providers.md`).

### Bugs Found/Fixed
- AWS IAM doc example false positive in commit secrets scan (`10b854db76`): fixed with exact-token match `knownExampleTokens` in `internal/le/commit/secrets/secrets.go`; covered by `TestScanChangeAllowsOfficialAWSExampleKeyAndStillRefusesRealAKIA`.
- `code-1` fail-open nil guard in `hubAIToolBridge.authorizeCandidateMutation` (`cmd/ze/hub/view_ai.go`): fixed by delegating directly to `authorizeAIAction`; covered by `nil session` and `nil authorizer` subtests in `TestReadOnlyProfileBlocksAICandidateEdits` (PASS, `job-unit-pkg-89c2e120.log`).
- `code-2` unbounded `req.History` in `internal/component/ai/runner/runner.go`: fixed by enforcing `ai.MaxChatMaxMessages` and overflow-safe `ai.MaxChatMaxBytes` in `validateHistory`; covered by two new subtests in `TestProviderRegistryDispatch` (PASS, `job-unit-pkg-79648afe.log`).

### Documentation Updates
- `docs/architecture/ai-assistant.md` (`2f4ceac7ad`): updated status, diagram description, laptop config, `ZE_AI_PROVIDER`, `container chat`, RBAC/audit, and `Facts` table (`providers/openai` and `providers/anthropic`).
- `docs/guide/ssh-ai-assistant.md` (`2f4ceac7ad`): documented `request ai chat`, `anthropic`/`openai` profiles, RBAC kill switch, audit attribution, and resource caps.
- `docs/guide/command-reference.md` (`2f4ceac7ad`): added `request ai chat`, RBAC kill switch, and audit attribution under `### request ai`.
- `docs/features/ai-first.md` (`2f4ceac7ad`) and `features/ai-first-design.md` (`2f4ceac7ad`): updated opt-in SSH-forwarded assistant description and source anchors.
- `internal/component/ai/README.md` (closure pass): synced `ze-ai:chat` and `openai`/`anthropic` provider description.
- `website/changes/fragments/ssh-ai-2-interactive-tui-and-providers.md` (closure pass): added operator-facing news fragment.
- `./le doc check all`: drift, command validation (585 cmds including `ze-ai:request` and `ze-ai:chat`), usage, help shape, source anchors (7424 paths), rules render/round-trip/format/digest, discovery indexes, hierarchy, coverage, and digest anchors all PASSED. Only unrelated pre-existing `rules-points` line failed (`internal/le/feature/register.go`).

### Deviations from Plan
- Live-daemon RBAC denial test placed at `test/plugin/ssh-ai-rbac-deny.ci` instead of `test/cli/ssh-ai-rbac-deny.ci` because `test/cli/` does not exist in this repository.
- Closure Round 1 fixed `code-1` (fail-open guard in `authorizeCandidateMutation`) and `code-2` (history bound in `runner.go`); both passed scoped reruns, 6-pass lint (`0 issues.`), and independent Round 2 `ze-read` review (`CLEAN`), recorded in `tmp/review/ssh-ai-2-interactive-tui-and-providers-84ab83bc-ecc0-4d0e-a7ab-1f1e19ce090e.md`.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | Spec named `test/cli/ssh-ai-rbac-deny.ci` | Repository has no `test/cli/`; live-daemon plugin/RBAC `.ci` tests live under `test/plugin/` | Phase 4 test placement | Promoted test to `test/plugin/ssh-ai-rbac-deny.ci` (80/80 stress-repro) |
| approach | Vendoring `providers/anthropic` tripped commit secrets scan on AWS SDK documentation | Exact official AWS documentation placeholder (`AKIA...EXAMPLE`) matched the `AKIA` token prefix rule | Commit `11481de3ea` preparation | Allowed exact placeholder only in `internal/le/commit/secrets/secrets.go` (`10b854db76`) with regression test for real/mixed keys |
| approach | Initial `providers/anthropic` vendor decision needed explicit confirmation after discovering transitive AWS SDK v2 and Google OAuth deps | `anthropic-sdk-go` unconditionally pulls `/bedrock` and `/vertex` (`+19M` net vendor, excluded from `!ze_ai` builds) | Phase 1 dependency audit | Re-confirmed Option (a) with Thomas (`C-2`, 2026-12-21) |
| escalation | Phase 4 initial draft had compound guards/lint findings and `authorizeCandidateMutation` failed open on nil `aiSess`/`Authorizer` | Sibling `authorizeAIAction` fails closed via `sshSessionPolicy` | Phase 4 lint + `/ze-close` Guard audit (`code-1`) | Removed fail-open early returns in `cmd/ze/hub/view_ai.go` and added regression subtests |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Multi-turn `request ai chat` overlay (`container chat`, `RegisterView`, history, streaming, `Ctrl+C`, `Esc`/`Ctrl+D`) | Done | `internal/component/ai/yang/ze-ai-cmd.yang`, `internal/component/cli/register_view_ai.go`, `internal/component/cli/model_ai_chat.go`, `cmd/ze/hub/view_factory.go` | Zero `ai {}` router config; zero Fantasy imports in `ai` or `cli` |
| Native `anthropic` and `openai` providers + laptop relay header injection | Done | `internal/component/ai/runner/providers.go`, `internal/component/cli/client/ai_config.go`, `internal/component/cli/sshclient/ai_relay.go`, `internal/component/ssh/ai_forward.go` | Vendored in `11481de3ea` (`C-2` Option (a)) |
| Router-side RBAC kill switch (`edit`, `AuthorizeWithProfilesDetail`) and structured audit (`ActionAITurn`, `ActionAIToolCall`) | Done | `internal/component/authz/authz.go`, `internal/component/authz/register.go`, `internal/core/audit/action_ai.go`, `cmd/ze/hub/aaa_lifecycle.go`, `cmd/ze/hub/view_ai.go` | `code-1` fail-open nil guard fixed and verified in Run 2 (`job-unit-pkg-89c2e120.log`) |
| Documentation updates (`ssh-ai-assistant.md`, `ai-assistant.md`, `command-reference.md`, `ai-first.md`) | Done | `docs/guide/ssh-ai-assistant.md`, `docs/architecture/ai-assistant.md`, `docs/guide/command-reference.md`, `docs/features/ai-first.md`, `features/ai-first-design.md`, `internal/component/ai/README.md` | Verified with `./le doc check all` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestRequestAIChatMultiTurnOverlay`, `TestChatHistoryBoundAndEviction` | `exit 0` (`3.478s` CLI suite) |
| AC-2 | Done | `TestChatOverlayKeyBindings` | `Ctrl+C` cancels turn without exiting; `Esc`/empty `Ctrl+D` exits; non-empty `Ctrl+D` deletes forward |
| AC-3 | Done | `TestRelayAnthropicAndOpenAIHeaderInjection`, `TestProviderRegistryDispatch` | Injects `X-Api-Key` / `Authorization: Bearer`, preserves `anthropic-version`/`anthropic-beta`, deduplicates `/v1/v1` |
| AC-4 | Done | `TestAuthzProfileDeniesRequestAI`, `test/plugin/ssh-ai-rbac-deny.ci` | Names denying profile via `AuthorizeWithProfilesDetail`; zero reverse channels opened; `80/80` stress-repro |
| AC-5 | Done | `TestReadOnlyProfileBlocksAICandidateEdits`, `test/plugin/ssh-ai-rbac-deny.ci` | Built-in `read-only` denied; custom `ai-readonly` blocks `candidate_set`/`candidate_delete`; `code-1` nil-guard fix verified (PASS) |
| AC-6 | Done | `TestAIAuditAttributionRecordsOperatorAndSource`, `internal/core/audit/action_ai_test.go` | `ActionAITurn`/`ActionAIToolCall` with `Surface: audit.SSH`, `via=ai` redacted `Detail`, shared `Dispatcher` accounting |
| AC-7 | Done | `docs/guide/ssh-ai-assistant.md`, `docs/architecture/ai-assistant.md` | Verified with `./le doc check all` (AI docs clean) |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestChatHistoryBoundAndEviction` | Done | `internal/component/ai/seam_test.go`, `internal/component/cli/model_ai_chat_test.go` | PASS |
| `TestChatOverlayKeyBindings` | Done | `internal/component/cli/model_ai_chat_test.go` | PASS |
| `TestProviderRegistryDispatch` | Done | `internal/component/ai/runner/runner_test.go` | PASS (`code-2` subtests passed, `job-unit-pkg-79648afe.log`) |
| `TestRelayAnthropicAndOpenAIHeaderInjection` | Done | `internal/component/cli/sshclient/ai_relay_test.go` | PASS |
| `TestAuthzProfileDeniesRequestAI` | Done | `cmd/ze/hub/view_ai_test.go` | PASS (default + `ze_ai` tags) |
| `TestReadOnlyProfileBlocksAICandidateEdits` | Done | `cmd/ze/hub/view_ai_test.go` | PASS (`code-1` subtests passed, `job-unit-pkg-89c2e120.log`) |
| `TestAIAuditAttributionRecordsOperatorAndSource` | Done | `cmd/ze/hub/view_ai_test.go` | PASS |
| `TestRequestAIChatMultiTurnOverlay` | Done | `internal/component/cli/model_ai_chat_test.go` | PASS |
| `ssh-ai-rbac-deny` | Done | `test/plugin/ssh-ai-rbac-deny.ci` | PASS (`80/80` stress-repro, promoted `4.5s`) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| All 42 non-vendor files across 7 `Spec-work` commits + `vendor/` (`11481de3ea`) | Done | Zero deleted files; `internal/component/ai/README.md` and news fragment added at closure |

### Audit Summary
- **Total items:** 21
- **Done:** 21 (2 closure fixes awaiting scoped rerun + Round 2 `ze-read` review)
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (`test/cli/ssh-ai-rbac-deny.ci` -> `test/plugin/ssh-ai-rbac-deny.ci`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Multi-turn `request ai chat` overlay with bounded history, scrolling, `Ctrl+C` cancel, `Esc`/`Ctrl+D` exit with diff | Functional / unit test | `TestRequestAIChatMultiTurnOverlay`, `TestChatOverlayKeyBindings`, `TestChatHistoryBoundAndEviction` (`internal/component/cli/`, `exit 0`, `3.478s`) |
| Native `anthropic` and `openai` providers with laptop-side credential injection | Unit + relay integration test | `TestProviderRegistryDispatch` (`internal/component/ai/runner/`, `exit 0`, `1.088s`), `TestRelayAnthropicAndOpenAIHeaderInjection` (`internal/component/cli/sshclient/`, `exit 0`, `55.047s` Phase 2 batch) |
| Zero-config RBAC kill switch naming denying profile and blocking channel open | Security negative + functional `.ci` test | `TestAuthzProfileDeniesRequestAI` (default + `ze_ai` tags, 3 subtests PASS), `TestReadOnlyProfileBlocksAICandidateEdits`, `test/plugin/ssh-ai-rbac-deny.ci` (`80/80` stress-repro, promoted pass `4.5s`) |
| Structured audit attribution (`ai-turn`, `ai-tool-call`) + shared `Dispatcher` accounting | Unit + hub integration test | `TestAIAuditAttributionRecordsOperatorAndSource` (`cmd/ze/hub/`, default + `ze_ai` PASS), `internal/core/audit/action_ai_test.go` (`exit 0`, `37.688s` authz+audit batch) |
| Opt-in `ze_ai` build isolation (no Fantasy/Anthropic/AWS/Google symbols in default builds) | Binary symbol + `.ci` test | `TestBuildTag_AI_AbsentBinaryDropsFantasySymbols` (`cmd/ze/hub/build_tag_ai_absent_test.go`, `31.176s` Phase 1), `test/plugin/ssh-ai-absent-build.ci` (pass `3.1s`) |
| Operator documentation accurate and consistent | Doc gate | `./le doc check all` (drift, command validation, usage, help shape, anchors, hierarchy, coverage, digest anchors PASS) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | All in-scope Spec 2 requirements are implemented. Excluded future items (Gemini/Bedrock/Azure, persistent transcripts) are recorded under Known Limitations. | none |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| All 41 listed non-vendor files (code, tests, docs, `.ci`, `internal/component/ai/README.md`) | Yes | `ls -la` exited 0 on 2026-12-21 confirming every file (`cmd/ze/hub/view_ai.go` 17727B, `internal/component/ai/runner/runner.go` 9287B, `internal/component/cli/model_ai_chat.go` 19408B, `internal/component/authz/authz.go` 39499B, `internal/core/audit/action_ai.go` 2257B, `test/plugin/ssh-ai-rbac-deny.ci` 2234B, `test/plugin/ssh-ai-absent-build.ci` 2025B, etc.) |
| `website/changes/fragments/ssh-ai-2-interactive-tui-and-providers.md` | Yes | Written during closure pass on 2026-12-21 |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Multi-turn chat overlay retains history, stages edit, exits with diff | `TestRequestAIChatMultiTurnOverlay`, `TestChatHistoryBoundAndEviction` (PASS, `3.478s`) |
| AC-2 | `Ctrl+C` cancels turn without exit; `Esc`/empty `Ctrl+D` exits; non-empty `Ctrl+D` deletes forward | `TestChatOverlayKeyBindings` (PASS, `3.478s`) |
| AC-3 | Native `anthropic`/`openai` header injection, header stripping, `/v1` dedup, SSE | `TestRelayAnthropicAndOpenAIHeaderInjection` (`55.047s`), `TestProviderRegistryDispatch` (`1.121s`, `job-unit-pkg-79648afe.log`) |
| AC-4 | RBAC `edit` denial names profile and opens zero reverse channels | `TestAuthzProfileDeniesRequestAI` (default `30.442s`, `ze_ai` `0.495s`), `test/plugin/ssh-ai-rbac-deny.ci` (`80/80`) |
| AC-5 | `read-only` denied; custom `ai-readonly` blocks candidate mutations | `TestReadOnlyProfileBlocksAICandidateEdits` (PASS incl. `nil session`/`nil authorizer`, `job-unit-pkg-89c2e120.log`) |
| AC-6 | Structured `ai-turn`/`ai-tool-call` audit + shared `Dispatcher` accounting | `TestAIAuditAttributionRecordsOperatorAndSource` (`30.442s` default / `0.495s` `ze_ai`), `internal/core/audit/action_ai_test.go` (`37.688s` batch) |
| AC-7 | Guide matches architecture diagram and covers all Spec 2 features | `docs/guide/ssh-ai-assistant.md` + `docs/architecture/ai-assistant.md` verified via `./le doc check all` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `request ai` / `request ai chat` RBAC denial on live daemon | `test/plugin/ssh-ai-rbac-deny.ci` | Yes (exists, `show version` exit 0, `request ai hello world` and `request ai chat` exit 1 with `restricted`, `80/80` stress-repro) |
| Default `!ze_ai` build rejects `request ai` cleanly without Fantasy symbols | `test/plugin/ssh-ai-absent-build.ci` | Yes (exists, pass `3.1s`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestRelayAnthropicAndOpenAIHeaderInjection` verifies SSE streaming, header stripping, `X-Api-Key`/`Bearer`, and `anthropic-version` preservation |
| A-2 | confirmed | `TestAuthzProfileDeniesRequestAI` and `test/plugin/ssh-ai-rbac-deny.ci` confirm `VerbRequest` (`RoleAction`) evaluates under `authz` `edit` rules |
| A-3 | confirmed | Vendored `providers/anthropic` in `11481de3ea` (`+19M` net, `123M -> 142M`); excluded from `!ze_ai` builds (`TestBuildTag_AI_AbsentBinaryDropsFantasySymbols`); Thomas approved Option (a) (`C-2`, 2026-12-21) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/architecture/ai-assistant.md`, `docs/guide/ssh-ai-assistant.md`, `docs/guide/command-reference.md`, `docs/features/ai-first.md`, `features/ai-first-design.md` | `./le doc check all` source anchors (`7424` paths), command validation (`585` cmds: `ze-ai:request`, `ze-ai:chat`), hierarchy, coverage all passed | Yes |
| `docs/comparison.md`, `website/compare/`, `website/use-cases/`, `website/faq/`, `website/labs/`, `website/guides/` | `grep -rn -i "request ai\|ze_ai\|ssh-forwarded\|ssh ai\|fantasy"` returned `no matches` | Yes |
| `git grep -n "spec-ssh-ai-2"` | Zero external full-path citers (only bare stems in `docs/architecture/ai-assistant.md` and `test/plugin/ssh-ai-rbac-deny.ci`) | Yes |
| `internal/component/ai/README.md` | Updated during closure pass to reflect `ze-ai:chat` and `openai`/`anthropic` providers | Yes |
