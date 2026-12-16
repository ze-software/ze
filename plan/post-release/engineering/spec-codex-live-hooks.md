# Spec: codex-live-hooks

| Field | Value |
|-------|-------|
| Status | design |
| Scope | tooling |
| Priority | P2 |
| Subsystem | evidence |
| Release reason | Thomas scheduled this development tooling for after release. It does not change shipped behavior. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-14 |

## Task

Give Codex CLI live checks for reads, edits, shell commands, agent creation and session events.
The owner requires "One check chain, zero duplicated policy" and "never fake or silently skip a missing gate".
Account for every target of a patch and the identity of each agent. Include configuration, drift checks, tests, documentation and the source seal.

## Required Reading

- [ ] ai/doors/system.md and internal/le/README.md
  → Constraint: Keep the change in development tooling. No shipped binary imports le.
- [ ] docs/architecture/le-tooling.md and docs/architecture/core-design.md, Command engine and composition roots
  → Decision: Keep action registration under le and keep hook output separate from before-dispatch callbacks.
- [ ] .claude/hooks/README.md, .claude/settings.json and .agents/hooks.json
  → Constraint: Check the actual matchers and actions. The README lists session-end-deferrals but the Claude Stop array omits it. Preserve actual wiring and correct the table when updating it.
- [ ] internal/le/hookruntime/runtime.go, antigravity.go and antigravity_test.go
  → Constraint: The existing envelope detector excludes Claude fields that Codex also sends. Preserve Claude decoding and test both adapters through Run.
- [ ] internal/le/hookruntime/docsread.go, writeedit.go, specdoors.go and lifecycle.go
  → Constraint: A page ledger entry alone cannot satisfy a whole door, current section or source range. Use proposed spec text and keep the documentation baseline switch.
- [ ] internal/le/ai/hooks/fixtures.go and internal/le/ai/sync/harnesses.go
  → Decision: Check actual project bindings as well as the hook source digest. Neither proves local hook trust.
- [ ] internal/le/spec/design/codex.go and docs/contributing/spec-workflow.md
  → Constraint: Preserve the independent reviewer and its exclusion of inherited reads. Its visible-output decoder accepts input_text blocks. The direct CLI probe instead returned a framed string.
- [ ] plan/learned/DESIGN-HISTORY.md and plan/journal/
  → Constraint: No existing Codex adapter item found. Coordinate with spec-governing-rfc-design-gate on standards evidence and spec-le-session-clean-preserves-active-harnesses on identity. Neither owns live dispatch.

## Current Behavior

Codex has skill stubs and transcript-based design review. This checkout has no Codex command hooks. A Claude-shaped payload with an unknown tool can pass the native tool filter without checks. The existing Antigravity adapter maps read_file offsets and byte limits, skips failed calls and handles its own continuation protocol. Those are not Codex field names or limits.

- [ ] `internal/le/hookruntime/runtime.go` — Run selects the registered checks and aggregates refusals.
- [ ] `internal/le/hookruntime/antigravity.go` — Translation normalizes one tool per call.
- [ ] `internal/le/hookruntime/antigravity_test.go` — Fixtures cover identity, read limits, edits and continuation.
- [ ] `internal/le/hookruntime/docsread.go` — The ledger supplies both edit and spawn checks.
- [ ] `internal/le/hookruntime/writeedit.go` — Style, design, content and weakening checks use the proposed edit.
- [ ] `internal/le/hookruntime/specdoors.go` — The proposed spec determines its own required reading.
- [ ] `internal/le/hookruntime/lifecycle.go` — Read evidence, start, stop and validation share the lifecycle dispatcher.
- [ ] `internal/le/hookruntime/bash.go` — Plain door reads can write a marker before execution.
- [ ] `internal/le/hookruntime/session.go` — Agent presence selects the child identity guard.
- [ ] `internal/le/hookruntime/sectionread.go` — Current section evidence is separate from the ledger.
- [ ] `internal/le/ai/hooks/fixtures.go` — The seal hashes the native producer set.
- [ ] `internal/le/spec/design/codex.go` — Reviewer checks exact current ranges and visible response blocks.
- [ ] `internal/le/ai/sync/harnesses.go` — The Codex row currently reports no hook support.
- [ ] `internal/le/ai/hooks/actions.go` — Registered handlers read a bounded first byte and invoke Run.

### Installed CLI evidence

On 2026-12-14, codex --version printed codex-cli 0.177.4 and codex features list showed hooks stable true. The local user hooks.json contained an empty SessionStart list. The probe used a fresh CODEX_HOME, a trusted empty project with a .git directory and .codex/hooks.json, and codex exec with a scripted loopback Responses provider. Only the isolated fixture granted hook trust for that invocation. Command handlers recorded JSON stdin and selected CODEX environment keys. Compare the next request, tool effects and rollout by call ID. No user configuration or Ze file was a probe target.

| Call | Input | Observation |
|------|-------|-------------|
| call_1 | exec_command reading x with cat | Bash pre and post. Raw original text including final newline in post. The later CommandExecution and function_call_output carry status and framed text respectively. |
| call_2 | apply_patch updates x and adds y | Single pre and post. Both paths changed. Post names A y and M x. |
| call_3 | Shell sentinel | Exit 2 with stderr exit2-denied reached the model as blocked. No post. |
| call_4 and call_5 | Patch and spawn sentinels | JSON denial with json-denied reached the model for both. No file, child or post for these calls. |
| call_6 and call_8 | Successful spawn and child shell | The decoded spawn result ID matched SubagentStart, the child tool agent_id and the child rollout ID. Parent session_id stayed constant. |

## Key Insights

The live pre-tool gate can stop both a whole patch and a spawn. A successful post hook cannot retract an edit. A command, a post response and the text delivered to the model are three different observations.

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| Native hook actions | docs/architecture/le-tooling.md, Where it sits | le runs the shared hook runtime | Extend its inputs to keep the same policy. |
| Protocol conversion | internal/le/hookruntime/antigravity.go, translateAntigravityPayload | Maps one external tool into one Payload | Extend the adapter pattern. Codex sends one patch for many paths. |
| Order and verdict | internal/le/hookruntime/runtime.go, nativeHookActions and shownVerdicts | Records refusal before the final budget check and selects feedback | Extend dispatch. Keep every ordered check and its severity. |
| Read evidence | internal/le/hookruntime/lifecycle.go, hookSourceRead and sectionread.go, recordSectionRead | Records ledger entries, whole doors, current sections and source ranges | Reuse for confirmed output, including partial sections. |
| Command reads | internal/le/hookruntime/bash.go, bashDocumentRead and docsread.go, bashDocRead | Writes whole markers and ledger entries before execution | Adapt timing for Codex because a successful preflight proves no output. |
| Edit and spawn | internal/le/hookruntime/writeedit.go, writeDesignDoorsRead, specdoors.go, writeSpecDoorsRead and docsread.go, agentDocsRead | Checks the proposed file or brief against checkout-specific obligations | Extend input coverage. No new list of required pages. |
| Identity | internal/le/hookruntime/session.go, fromSubagent and bashAgentIdentity | A child has an agent ID and must keep its identity | Extend native identity handling without requiring a Claude shell prefix. |
| Independent evidence | internal/le/spec/design/codex.go, loadCodexReads and codexReads.covered | Checks spawned reviewer, visible bytes, current file and ranges | Preserve independent judgment. Share verified read decoding where applicable. |
| Harness inventory | internal/le/ai/sync/harnesses.go, InspectHarnesses | Checks Claude and Antigravity wiring and lists Codex as unsupported | Extend the existing inventory and detect configuration drift. |
| Integrity | internal/le/ai/hooks/fixtures.go, hookSourceContentDigest | Hashes the scoped producer population | Extend coverage and reseal after review. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | Hook runtime | "A feature registers from `init()` in its own `register.go` and is discovered." | agrees | The existing hooks area registers the action. |
| `internal/le/README.md` | Packages here | Hook runtime | "One tool area each" | agrees | Keep the existing tool area. |
| `docs/architecture/le-tooling.md` | Where it sits | Hook runtime | "The hooks are `le`." | agrees | The same launcher runs the adapter. |
| `docs/architecture/core-design.md` | Command engine and composition roots | Hook runtime | "Development tools register below one `le`" | agrees | Keep the shared engine. |
| `docs/contributing/claude-code-cheatsheet.md` | Where a Skill Lives | Hook runtime | "PreToolUse/PostToolUse hook enforcement" | agrees | Extend the harness report with the project file. |
| `docs/architecture/le-tooling.md` | Design decisions | Hook runtime | "For Codex CLI, use the in-process adapter and" | agrees | The in-process adapter validates delivered output before recording reads. |
| `docs/contributing/spec-workflow.md` | Design decisions | Hook runtime | "A change to an approved design that only" | agrees | No change to the approval or carry rules. |
| `docs/contributing/running-commands.md` | Design decisions | Hook runtime | "Every Go command le starts, a test run" | agrees | No Go temporary directory or cache retention change. |
| `docs/contributing/running-commands.md` | Design decisions | Hook runtime | "The age floor below which the store trim" | agrees | No Go temporary directory or cache retention change. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "A commit fails when it configures a feature" | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "A configuration that holds such a mismatch is" | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "The VPP firewall verifier, not a YANG annotation," | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "Every data-plane selector names the plane it programs," | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "BGP egress next-hop rewriting belongs exclusively in the" | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "Egress export chains configure next-hop rewriting through one" | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "Built-in `next-hop:auto`, `next-hop:self`" | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "Within an export chain, explicit next-hop sets (`self`," | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "Explicit next-hop addresses in" | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "Every automatic filter-chain member Ze inserts — both" | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "Ze always starts. The configuration of one service" | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "The rule of 2026-11-23 above, that a configuration" | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "The two rows of 2026-11-26 above hold for" | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "Each plugin registers its own implied entry in" | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "When a plugin whose `mandatory` value is `yes`" | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "Keep existing plugin failure handling. This supersedes both" | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the" | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "An incomplete BGP peer definition, an undecodable peer" | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "An accepted configuration commit retries every BGP neighbour" | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "A firewall term's `source-address` and `destination-address` are leaf-lists," | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "Table-0 MPLS ingress pushes flow through `locrib` and" | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "Ze provides the built-in `admin` and `read-only` authorization" | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/core-design.md` | Design decisions | Hook runtime | "A BGP prefix-list entry may name an address" | agrees | The adapter is confined to development tooling. It changes no product configuration, service, packet or routing behavior. |
| `docs/architecture/appliance/self-update.md` | Design decisions | Hook runtime | "The automatic update is for Linux only. The" | agrees | The appliance and its updater are outside le. |
| `docs/architecture/le-tooling.md` | Facts | Hook runtime | "Codex CLI 0.177.4 reports hooks stable and enabled here. The user hooks.json under CODEX_HOME had only an empty SessionStart list." | agrees | Use this observation as a CLI fixture control and recheck it before activation. |
| `docs/architecture/le-tooling.md` | Facts | Hook runtime | "The CLI loaded project .codex/hooks.json with trusted hooks. Project trust alone left the handlers inactive." | agrees | Use this observation as a CLI fixture control and recheck it before activation. |
| `docs/architecture/le-tooling.md` | Facts | Hook runtime | "Command hooks read a JSON object with hook_event_name, session_id, transcript_path, cwd and model. Tool events also had permission_mode, turn_id, tool_name, tool_input and tool_use_id." | agrees | Use this observation as a CLI fixture control and recheck it before activation. |
| `docs/architecture/le-tooling.md` | Facts | Hook runtime | "Child tool calls kept the parent session_id and added agent_id and agent_type. The child transcript_path identified the child thread." | agrees | Use this observation as a CLI fixture control and recheck it before activation. |
| `docs/architecture/le-tooling.md` | Facts | Hook runtime | "CODEX_THREAD_ID in the hook environment was absent or inherited unchanged across parent and child. The main tool shell instead received its thread ID." | agrees | Use this observation as a CLI fixture control and recheck it before activation. |
| `docs/architecture/le-tooling.md` | Facts | Hook runtime | "exec_command appeared as Bash with tool_input.command. The requested workdir became stdin cwd while the hook process stayed in the project directory." | agrees | Use this observation as a CLI fixture control and recheck it before activation. |
| `docs/architecture/le-tooling.md` | Facts | Hook runtime | "The advertised local tools had no separate text Read, Write or Edit. A cat read produced Bash events and raw text in PostToolUse tool_response without exit status." | agrees | Use this observation as a CLI fixture control and recheck it before activation. |
| `docs/architecture/le-tooling.md` | Facts | Hook runtime | "The shell output budget was absent from tool_input. A token limit cut the returned text and inserted a truncation warning." | agrees | Use this observation as a CLI fixture control and recheck it before activation. |
| `docs/architecture/le-tooling.md` | Facts | Hook runtime | "The direct CLI rollout stored CommandExecution status and a later function_call_output string with process metadata and the output body." | agrees | Use this observation as a CLI fixture control and recheck it before activation. |
| `docs/architecture/le-tooling.md` | Facts | Hook runtime | "Polling with write_stdin delivered the original Bash post event without another preflight." | agrees | Use this observation as a CLI fixture control and recheck it before activation. |
| `docs/architecture/le-tooling.md` | Facts | Hook runtime | "A two-file apply_patch sent one PreToolUse and one PostToolUse with the full patch in tool_input.command and tool_target_is_remote false. Its text response included exit code and affected paths." | agrees | Use this observation as a CLI fixture control and recheck it before activation. |
| `docs/architecture/le-tooling.md` | Facts | Hook runtime | "A shell patch heredoc produced a Bash preflight followed by apply_patch events with a distinct tool_use_id, parent_tool_use_id and workspace_cwd." | agrees | Use this observation as a CLI fixture control and recheck it before activation. |
| `docs/architecture/le-tooling.md` | Facts | Hook runtime | "spawn_agent carried tool_input.message. Its post response was a JSON string containing agent_id and nickname." | agrees | Use this observation as a CLI fixture control and recheck it before activation. |
| `docs/architecture/le-tooling.md` | Facts | Hook runtime | "PreToolUse exit 2 with stderr blocked Bash. Exit 0 with hookSpecificOutput.hookEventName PreToolUse, permissionDecision deny and permissionDecisionReason blocked patch and spawn." | agrees | Use this observation as a CLI fixture control and recheck it before activation. |
| `docs/architecture/le-tooling.md` | Facts | Hook runtime | "PreToolUse exit 1 reported a hook failure and allowed execution." | agrees | Use this observation as a CLI fixture control and recheck it before activation. |
| `docs/architecture/le-tooling.md` | Facts | Hook runtime | "PostToolUse exit 0 with hookSpecificOutput.additionalContext added developer context. systemMessage alone was not the text delivered to the model." | agrees | Use this observation as a CLI fixture control and recheck it before activation. |
| `docs/architecture/le-tooling.md` | Facts | Hook runtime | "PostToolUse exit 2 with stderr or exit 0 with decision block and reason replaced the result. The patch remained applied." | agrees | Use this observation as a CLI fixture control and recheck it before activation. |
| `docs/architecture/le-tooling.md` | Facts | Hook runtime | "SessionStart carried source startup and UserPromptSubmit carried prompt. SessionEnd reported reason other." | agrees | Use this observation as a CLI fixture control and recheck it before activation. |
| `docs/architecture/le-tooling.md` | Facts | Hook runtime | "Stop carried last_assistant_message and stop_hook_active. Exit 0 with decision block and reason continued the turn and the next Stop set the flag true." | agrees | Use this observation as a CLI fixture control and recheck it before activation. |
| `docs/architecture/le-tooling.md` | Facts | Hook runtime | "SubagentStart carried agent_id and agent_type. SubagentStop also supplied agent_transcript_path, stop_hook_active and last_assistant_message." | agrees | Use this observation as a CLI fixture control and recheck it before activation. |
| `docs/architecture/le-tooling.md` | Facts | Hook runtime | "The local code-mode rollout used custom_tool_call_output with input_text blocks. The enclosing call ID differed from the nested CommandExecution ID." | agrees | Use this observation as a CLI fixture control and recheck it before activation. |

## Data Flow

### Entry Point

The trusted project command receives one Codex envelope per matched event. No repository hook runs if the user has not trusted it.

### Transformation Path

A native action reaches Run, which currently reads stdin as Payload, tries Antigravity detection, constructs context, filters by tool, runs the ordered checks or calls runLifecycleHook, then emits the result. The Codex envelope overlaps Claude fields. Bash preflight precedes execution, postflight and final delivery. The updated rollout can lag the post event.

### Boundaries Crossed

| Boundary | How | Evidence |
|----------|-----|----------|
| CLI to le | Synchronous JSON and exit status | Installed CLI evidence |
| Context to checkout | Agent ledger, whole markers, sections and source digests | hookSourceRead |
| CLI to reviewer | Rollout and current checkout text | loadCodexReads |

### Event contract

Register one non-frozen offline action, `./le ai hooks codex`, in the existing hooks area. It selects the protocol before reading stdin. Claude and Codex share enough fields that guessing from JSON would let malformed events fall into Run's existing fail-open path. Keep the frozen Claude action set. The Codex entry in runtime.go passes the envelope to codex.go. Factor the native loop out of Run and the Antigravity pre/post paths. All three callers use it, including the tool filter, refusal state, budget ordering and shownVerdicts. Lifecycle work stays in runLifecycleHook.

Use synchronous commands in `.codex/hooks.json` with exact canonical tool matchers and one handler per event and tool. Resolve the trusted checkout from the hook process working directory with the repository root lookup, quote the absolute launcher path and fail with stderr and exit 2 on preflight launch failure. Never execute a launcher picked from the tool's requested cwd. Keep user settings and trust outside sync. Check the installed build serves the action before activating bindings.

| Codex input | Native actions and ordering | Output |
|-------------|-----------------------------|--------|
| SessionStart | session-start once, with startup diagnostics and the flat AGENTS.md reading instructions | SessionStart additionalContext |
| PreToolUse Bash | pretool-bash on the original command and physical cwd, then bash-timestamp on admission | One preflight verdict |
| PostToolUse Bash | posttool-bash once per completed command and mark-source-read for verified reads as described below | Feedback and no speculative credit |
| PreToolUse apply_patch | pretool-writeedit for every affected path before any mutation | One verdict over the whole patch |
| PostToolUse apply_patch | validate-spec then posttool-writeedit per confirmed changed path, including derived invalidation on removals | Combine diagnostics even when one file fails |
| PreToolUse spawn_agent | pretool-agent with message mapped to prompt. Preserve ordered textual items when the CLI supplies a structured brief. Refuse an unrepresentable brief. | agentDocsRead can veto the spawn |
| PostToolUse spawn_agent | mark-agent-spawned once for a successful response with a valid child ID | No marker on error or malformed response |
| SubagentStart | subagent-context with the parent's session and the actual child ID and type | Inject rules and native identity instructions. This event is too late to veto a spawn. |
| Stop | block-premature-stop, then session-end-summary as on the shared Stop path | Continue once on a blocking verdict. Respect stop_hook_active and show any unresolved problem. |

Use exit 0 and a single JSON object. A clean call returns an empty object. A refusal returns hookSpecificOutput with hookEventName PreToolUse, permissionDecision deny and a plain permissionDecisionReason. A warning preserves the tool result and supplies event-specific additionalContext. Post failures and Stop continuations return decision block and reason. Strip terminal escapes, retain path, reason and fix. Never rewrite input. For unreadable stdin, identity failure, unknown matched shapes, panic or root failure, return a blocking error before effects, with exit 2 and stderr as the fallback. Failures after execution report the problem without inventing success or rollback.

### Identity and reads

Validate session_id and every supplied agent_id with lepath, rejecting null, empty, unsafe, inconsistent or parent-equal child values. Require a child ID where agent fields or child lifecycle indicate a child. Match the tool transcript to the active thread and checkout. Use the session and child pair for the existing marker keys, the parent for ownership approvals and the child thread for child rollout lookup. Never treat an inherited CODEX_THREAD_ID as hook authentication. Keep native shell thread identity, extend the existing identity override checks to CODEX_THREAD_ID and retain bashSubagentHeavy and rule injection. No synthetic Claude exports. Verify the child shell resolves its own thread in the live test.

Keep bashDocumentRead and bashDocRead in the ordered preflight. For Codex their recording operations wait for proof. A denied command, an exit-9 command and a clipped response must leave every kind of evidence unchanged. At postflight identify candidate literal cat and sed line-range reads. Reconcile them against the active rollout before the next evidence-dependent preflight, including agent spawn. Reuse the rollout itself as the pending record, with no second durable log. If the output is still pending, leave the read owed and report how to retry.

Share exact path, range, visibility and current-byte comparison in readrecord with the design reviewer. Keep its independent child, no-self-edit and inherited-history exclusions and its existing admitted command shapes. Match direct results by call ID and parse only the complete framed output body. In code mode bind the nested command to its enclosing call and final input_text block, including yielded calls. Discard ambiguous interleavings. Never match an arbitrary later occurrence of output. Require completed status, exit zero, matching checkout and exact current bytes. Treat line, byte and token cuts as missing evidence without importing another harness's caps. Accept adjacent verified ranges for complete coverage, never fill holes or combine stale versions. Resolve relative paths against the recorded command directory.

Feed confirmed spans through mark-source-read with actual path, text, tool ID, line start, count and total. Preserve ledger, whole-file, section and source distinctions. Only complete coverage earns a whole marker. A partial page may establish its ledger entry, but its Design decisions section needs all its current lines through the closing boundary. Avoid replaying old reads into newer evidence. Stream the relevant thread, retain only needed ranges and limit work to the hook deadline. A missing, malformed, oversized or late record cannot confer credit.

### Patch semantics

Parse the entire local patch without running it. Resolve paths within the physical checkout. Account for Add File, Update File, Delete File, Move to, repeated targets, multiple hunks, context anchors, end-of-file markers and final newlines. Build the proposed bytes in operation order against a stable snapshot. Compare the interpretation with real Codex fixture results. Refuse unknown syntax, remote targets, unresolved aliases, escaping paths, ambiguous hunks and inconsistent snapshots with the affected path and a recovery step.

Use Write for creations and verified Edit or MultiEdit replacements for updates. Require exact reconstruction through proposedSpec. Keep changed text for pattern checks and the complete result for content checks. Evaluate both ends of a move. Apply the shared removal policy to the source, including test deletion and tracked-file removal through the commit route. A prohibited removal vetoes the patch. Never represent deletion as a harmless empty edit. Aggregate refusals across files. Run the final call budget once for the whole admissible call, with a handoff exception only if the entire call qualifies.

A successful post must agree with the intended paths and on-disk results. Resolve the nested parent_tool_use_id independently of a shell post. Do not depend on one arriving. For partial application or ambiguous feedback, report the discrepancy, invalidate affected derived inputs and inspect confirmed changes only. Never format a failed, absent or unrelated target. Do not assert atomicity across the external write.

### Changed-Wire Census

**Search evidence:** Scope: tracked Go, Markdown, JSON, shell, and hidden configuration files across the repository. Terms: `apply_patch`, `spawn_agent`, `hook_event_name`, `tool_use_id`, `hooks.json`, `settings.json`, `hook-enforcement`. Positive controls: `internal/le/spec/design/codex.go` (Codex rollout reviewer) and `internal/le/ai/hooks/actions.go`, `internal/le/hookruntime/runtime.go`, `internal/le/ai/sync/harnesses.go` (Claude and Antigravity hook registration and harness inspection). Findings: matches are confined to `internal/le/ai/hooks/`, `internal/le/ai/sync/`, `internal/le/hookruntime/`, `internal/le/spec/design/codex.go`, `.claude/`, and `docs/`; no daemon wire or marker schema files match. The new contract is an additional consumer of Codex JSON with no daemon or marker schema changes.

| Wire | Role | Carrier | Source evidence | Disposition |
|------|------|---------|-----------------|-------------|
| Project handlers | Writer and readers | .codex/hooks.json, CLI loader and internal/le/ai/sync/harnesses.go InspectHarnesses | Project trust control | Add canonical bindings and verify the full event, tool, command and synchronous mode set. |
| Hook JSON | Writer and reader | Local Codex and internal/le/ai/hooks/actions.go payloadReader to hookruntime/codex.go | Installed CLI evidence | Select the dedicated action before decode. |
| Decisions | Writer and reader | Codex adapter to CLI command handler | Denial and warning controls | Encode one event-specific result. |
| Existing handlers | Writers and readers | .claude/settings.json and .agents/hooks.json to Run, parseAntigravityPayload and runLifecycleHook | Both configs and antigravity_test.go | Preserve envelopes, action names, fallback and return codes. |
| Rollout | Writer and readers | Codex session JSONL to loadCodexReads and live read reconciliation | codexVisible and codexReads.covered | Share parsing, retain independent review. |
| Read records | Writers and readers | hookSourceRead, recordDocReadPath, recordSectionRead and recordSourceRead to unreadDoors, writeDocsRead, agentDocsRead and writeDesignEvidence | Existing marker readers | Keep formats and checkout keys. |
| Sync capability | Writer and readers | checkWithPayloads and InspectHarnesses to text and JSON reports | harnesses.go and agentpayload.go | Preserve yes/no fields. Report wiring only and diagnose missing bindings. |

### Integration Points

The existing sync area checks the hand-authored project file. Compare actual bindings with one declarative event map shared by validation and dispatch in the existing sync package, already imported by hookruntime. Do not import hookruntime from sync. Mirror.Check must surface missing, malformed, disabled, duplicate, asynchronous or misrouted entries and name the repair. Sync update leaves the project file and user trust alone. Keep the existing skill generation intact.

### Architectural Verification

The launcher registers the action once and derives help and completion from it. No product registration, daemon dependency or packet-path allocation changes. The adapter owns protocol translation only. The hook registry remains the sole authority for checks. The existing source seal must include each new native dependency.

## Risks & Assumptions

### Assumptions

| ID | Assumption | Basis | If wrong | Validated by | Status |
|----|------------|-------|----------|--------------|--------|
| A-1 | Local CLI emits patch and spawn preflights | Installed CLI evidence | No live veto | Denial probes | verified on 0.177.4 |
| A-2 | A later gate can verify completed, visible output in the active rollout | CommandExecution and output records | Valid edits can remain blocked | Probe immediately after direct and nested reads, then retry after flush | unvalidated |
| A-3 | Local hooks have been reviewed and enabled | Trust control | No hooks execute | Compare accepted and untrusted runs | per installation |
| A-4 | Hook environment identifies the active thread | Shell environment | Child borrows parent credit | Sentinel probe | disproved, use payload |
| A-5 | Post text proves a successful command | Raw Bash response | False read credit | Exit 9 control | disproved, require completion evidence |
| A-6 | Patch reconstruction matches the installed parser | Two-file probe | A different file or text is judged | Compare preview and disk for each operation, including ambiguous context | unvalidated |
| A-7 | Native child shell identity agrees with child rollout | Child hook and main shell probes | A child uses another namespace | Print the child shell thread ID and compare with returned agent_id | unvalidated |

### Risks

| ID | Risk | Early signal | Mitigation |
|----|------|--------------|------------|
| R-1 | Overlapping JSON falls through as Claude | Malformed patch passes | Select protocol before decode and deny malformed preflight. |
| R-2 | Output is clipped, delayed or discarded | Marker appears before confirmed output or valid read remains owed | Compare exact delivered bytes on the next gate. Explain the retry and smaller literal reads. |
| R-3 | Concurrent agents share a marker or consume inherited output | Sibling edit passes | Bind checkout, session, agent and active thread before recording. |
| R-4 | A later target is skipped or a budget is charged per file | Second target escapes, or one call costs two | Parse the full patch first. Test both orders and one final budget charge. |
| R-5 | Checkout changes between preview and write | File, symlink or post result differs | Recheck before admission and report mismatches after execution. No automatic undo. |
| R-6 | CLI update, untrusted hook, failed launcher or timeout leaves no verdict | No sentinel refusal | Exercise a real denial after installation. Report the missing capability and withhold parity claims. |
| R-7 | Large transcripts, full disk or concurrent writes lose evidence | Deadline reached or marker unreadable | Bound decoding and fail closed on missing proof. Use existing atomic writers. |
| R-8 | A shared refactor changes another harness or the judge | Existing fixtures or negative reviewer cases change | Preserve outcomes. Compare all three protocols and reject unsupported evidence. |
| R-9 | Partial patch, repeated stop or duplicate post causes side effects | Unrelated formatting or continuation loop | Verify affected paths, deduplicate by call and path, honor stop_hook_active. |

## Blast Radius

Every agent using this checkout can encounter a false block or an unguarded operation. Keep the change confined to development tooling. If activation fails, withdraw the project bindings and report the loss of enforcement through sync. Preserve personal settings, existing evidence and the other adapters.

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Trusted project hook | → | launcher, registered action and native dispatch | TestCodexProjectDispatch |
| Bash then edit | → | visible read, marker and write gate | TestCodexReadGateWorkflow |
| Patch pre and post | → | per-path contexts and aggregate verdict | TestCodexPatchAllTargets |
| Spawn and child tool | → | brief, marker, context and identity | TestCodexChildIsolation |
| SessionStart and Stop | → | lifecycle and feedback | TestCodexLifecycle |
| ./le ai sync check | → | Mirror.Check and InspectHarnesses | TestCodexHookBindings |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|------------------------------|
| AC-1 | Trusted 0.177.4 project, root and subdirectory | A harmless shell command runs. A sentinel denial reaches the model before any effect. Help and completion expose the action. | Untrusted hooks cannot run. Report that installation prerequisite separately. |
| AC-2 | A valid Go edit with exactly one required read missing in blocking mode | Independently refuse missing system door, subsystem README, primary design page, declared page, Design decisions section and style guide. Name the missing read. Accept the same edit after the last required read. | Existing baseline warnings remain warnings by shared policy. |
| AC-3 | Direct and code-mode output, literal whole reads and ranges | Credit the exact current spans, join complete coverage and admit the matching source-evidence edit. Recheck after a delayed flush. | A partial read earns only its proven coverage. Failed, hidden, stale, oversized, truncated, unrelated or inherited output earns no unsupported credit. |
| AC-4 | One or many patch operations | Check every path and both move ends. One forbidden target vetoes the whole call in any order. A valid two-file patch writes both and costs one call. | Only fully reconstructed permitted operations pass. Unsafe, unparseable or forbidden removals have no exception. |
| AC-5 | A proposed spec or test edit | Match native verdicts for subsystem changes, required mechanisms, status, WIP, readiness, source evidence, weakening and owner records. Admit the corresponding compliant change. | Existing authorized exceptions alone survive because their producers are shared. |
| AC-6 | Bash, delayed completion and nested shell patch | Preserve destructive Git, raw heavy work, governed writes, identity and other registered checks. Run the post action once for the original completion and independently guard the nested patch. | Safe readers and existing permitted commands still execute. Polls carry no separate veto. |
| AC-7 | Spawn, child and sibling calls | Reject an unread or uncited brief and admit its corrected form. Record a successful spawn, deliver rules, block child heavy work and identity overrides. Never accept invalid identity or transfer credit. | Main-thread work remains eligible under existing rules. Only confirmed children receive child state. |
| AC-8 | Confirmed edits, failures and post warnings | Run validate-spec and posttool-writeedit on every successful applicable change. Surface all affected paths and preserve warnings. No marker or formatter for a failed target. | Confirmed effects persist because post feedback cannot undo writes. |
| AC-9 | Startup, ordinary Stop and premature Stop | Show startup context and session summary. Continue a blocked Stop once. Surface repeated problems without looping. | A clean Stop ends normally. Existing nonblocking warnings do not continue the turn. |
| AC-10 | Real and damaged configuration, old harnesses and seal | Sync accepts complete wiring and identifies each missing or wrong binding. Claude and Antigravity fixtures retain their outputs. A changed producer breaks the seal until reviewed and resealed. | Local trust remains personal. Unrelated tools keep their original behavior outside the declared event set. |

## End-to-End User Stories

| User action | Result | Proof |
|-------------|--------|-------|
| Ask Codex to edit two packages after reading only one | The second package's missing page blocks both changes. Reading it permits both. | TestCodexPatchAllTargets |
| Delegate to a child after reading the documentation | A compliant brief starts the child. Its edits wait for its own reads. | TestCodexChildIsolation |

## 🧪 TDD Test Plan

Start with failing cases in internal/le/hookruntime/codex_test.go using real sanitized envelopes and the Antigravity fixture pattern. Exercise the registered entry as well as translation. Compare observables against native controls, including marker contents, filesystem effects, stdout, stderr and status.

### Unit Tests

| Test | Behavior |
|------|----------|
| TestCodexProjectDispatch | CLI invocation distinguishes Codex from overlapping Claude fields. |
| TestCodexReadGateWorkflow | Each omitted read blocks independently until supplied. |
| TestCodexVisibleRanges | Only exact current ranges combine, including UTF-8 and missing final newline. |
| TestCodexFailedRead | Identical stdout with exit 9 earns no evidence. |
| TestCodexPatchAllTargets | A forbidden second file vetoes the complete patch. |
| TestCodexPatchPreview | Predicted bytes equal actual Codex results for each accepted operation. |
| TestCodexPatchBudget | A single allowed multi-file operation consumes one call. |
| TestCodexPolicyParity | Table cases compare each registered native preflight against its translated equivalent. |
| TestCodexShellCompletion | Delayed completion is attributed to the original shell call. |
| TestCodexChildIsolation | Siblings and the parent cannot lend reads or claim identity. |
| TestCodexSpawnBrief | The actual brief reaches agentDocsRead before spawn. |
| TestCodexPostTargets | Only confirmed changed files receive post checks. |
| TestCodexLifecycle | A repeated Stop respects its continuation flag. |
| TestCodexFeedback | Warning context preserves results and blocking feedback reaches the model. |
| TestCodexHookBindings | In sync, remove or corrupt each required binding and assert a named failure. |
| TestCodexJudgeRefusesInvalidEvidence | Preserve independent negative cases when sharing the decoder. |

### Boundary Tests

| Boundary | Accept | Reject |
|----------|--------|--------|
| Range | First through final line, adjacent spans | Zero, reversed, overflow, one-line hole or missing final byte |
| Agent budget | Existing hundredth eligible call | Next non-handoff call |
| Identity | Valid main and child at existing length limit | Empty, overlong, traversal, wrong type and child equal to parent |
| Patch | Final hunk and two distinct targets | Missing terminator, ambiguous context, escaping alias, unexpected remote target |

### Functional Tests

Repeat the documented loopback probe with the actual reviewed project handlers and the candidate le build. Exercise success, rejection, retry and visible feedback. Compare files and requests, including post failures and local trust disabled. Recheck the installed CLI version at implementation. Record a changed contract in Facts before adapting. Run the scoped package tests for hookruntime, ai/hooks, ai/sync, doc/readrecord, spec/design and the le command inventory. Run the candidate build's ai hooks unit and ai sync check. Inspect individual test results.

## Subsystems changed

- `internal/le/hookruntime` translates events and runs checks.
- `internal/le/ai/hooks` verifies fixtures and the source seal.
- `.codex` holds project configuration.
- `.claude/hooks` documents event coverage.
- `internal/le/ai/sync` checks project wiring.
- `internal/le/doc/readrecord` shares Codex read evidence decoding.
- `internal/le/spec/design` consumes that decoder while retaining independent review.

### Integration Checklist

| Integration Point | Applies? | File or reason |
|---|---|---|
| YANG schema (new RPCs/config) | N-A | No daemon config, RPC, environment setting, telemetry or runtime dependency. |
| YANG validation constraints | N-A | No daemon config, RPC, environment setting, telemetry or runtime dependency. |
| YANG custom validators | N-A | No daemon config, RPC, environment setting, telemetry or runtime dependency. |
| CLI commands/flags | Yes | internal/le/ai/hooks/actions.go registers the offline action with help and completion. |
| CLI grammar (keyword before value) | Yes | internal/le/ai/hooks/actions.go registers the offline action with help and completion. |
| Editor autocomplete | Yes | internal/le/ai/hooks/actions.go registers the offline action with help and completion. |
| Functional test for new RPC/API | N-A | No daemon config, RPC, environment setting, telemetry or runtime dependency. |
| Pipe completeness | N-A | Command hook stdin and stdout use the external protocol. |
| Env var registration | N-A | No daemon config, RPC, environment setting, telemetry or runtime dependency. |
| Doctor check for runtime dependencies | N-A | No daemon config, RPC, environment setting, telemetry or runtime dependency. |
| Doctor code per problem class | N-A | No daemon config, RPC, environment setting, telemetry or runtime dependency. |
| Prometheus counters/metrics | N-A | No daemon config, RPC, environment setting, telemetry or runtime dependency. |
| BGP family surface (new SAFI / capability / attribute) | N-A | No daemon config, RPC, environment setting, telemetry or runtime dependency. |

### Documentation Update Checklist

| # | Question | Applies? | File or reason |
|---|----------|----------|----------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | N-A | Development tooling only. No shipped surface changes. |
| 2 | Config syntax changed? | N-A | Development tooling only. No shipped surface changes. |
| 3 | CLI command added/changed? | Yes | Document the offline action in .claude/hooks/README.md and le help. |
| 4 | API/RPC added/changed? | N-A | Development tooling only. No shipped surface changes. |
| 5 | Plugin added/changed? | N-A | Development tooling only. No shipped surface changes. |
| 6 | Has a user guide page? | N-A | Development tooling only. No shipped surface changes. |
| 7 | Wire format changed? | Yes | External hook JSON in docs/architecture/le-tooling.md. No daemon wire change. |
| 8 | Plugin SDK/protocol changed? | N-A | Development tooling only. No shipped surface changes. |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | Development tooling only. No shipped surface changes. |
| 10 | Test infrastructure changed? | Yes | Update hook fixtures and the probe in .claude/hooks/README.md. |
| 11 | Affects daemon comparison? | N-A | Development tooling only. No shipped surface changes. |
| 12 | Internal architecture changed? | Yes | docs/architecture/le-tooling.md and docs/contributing/spec-workflow.md cover dispatch and verified reads. |
| 13 | Route metadata keys added/changed? | N-A | Development tooling only. No shipped surface changes. |
| 14 | Prometheus counters added/changed? | N-A | Development tooling only. No shipped surface changes. |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | Update the sync inventory in docs/contributing/claude-code-cheatsheet.md. |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | The citation anchors report reaches core-design.md, running-commands.md, navigating-the-code.md, spec-workflow.md and the cheatsheet. Update Codex guidance. Product and test-format anchors describe unchanged checks. |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Verify root and subdirectory invocation examples in .claude/hooks/README.md. |

### Discovery

Index the Codex events beside the design door and style-guide entries in ai/INDEX.md. The documentation and repository-maintenance rules require current hook documentation and wiring. The harness inventory, native registry, sync check, hook unit fixtures and project dispatch test guard against drift.

## Design presentation

### What changes

After release, a trusted Codex project runs the same ordered Ze checks as Claude Code and Antigravity. An in-process adapter verifies the active agent's reads and checks every file in a patch. Sync checks project wiring. Each user still reviews and trusts local hooks.

### Before and after

Today Codex can submit a two-file patch without a live Ze veto. After this change, a missing design page for the second file blocks both changes and names the page. Read it and retry to admit both. A child must establish its own reads. A failed or clipped read leaves the obligation open.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| A separate preview process feeding the same checks | Adds another executable, another path resolver and a race between preview and dispatch. |
| Credit the Bash post text immediately | A failed command returned the same bytes. Code mode can also discard the result. |
| Detect Codex from Claude-shaped JSON alone | Shared fields and malformed inputs can route a guarded call to a permissive fallback. |

### Documents departed from

None. Existing CLI, reviewer and hook behavior outside the new adapter remains binding.

### Choices for Thomas

The owner chose in-process translation with verified reads. Full design approval remains pending. The weakest part is the time between command completion and visible rollout evidence. Until the evidence arrives the edit must wait, with an actionable retry message.

## Implementation Steps

1. Reproduce the CLI controls and add failing tests for the observed envelopes and real project bindings. Update the hook tables alongside each change.
2. Factor the shared check loop and read decoder. Preserve reviewer isolation and both existing protocols. Introduce the registered action, identity validation and event-specific output.
3. Connect Bash, verified read reconciliation, spawn and lifecycle paths. Prove the failed-read and sibling controls.
4. Add patch reconstruction, batch admission and post verification. Compare every predicted file with actual CLI behavior. Reject unsupported operations explicitly.
5. Wire the project file and sync inspection together. Publish trust and recovery instructions. Verify launcher compatibility, review the native producer population, then recompute hookSourcesDigest in internal/le/ai/hooks/fixtures.go from hookSourceContentDigest. Prove a controlled change breaks the seal. Run the scoped tests and live controls again.

### Critical Review Checklist

- [ ] Compare the full native registry with the adapter paths, including writeStyleGuideRead, writeDesignDoorsRead, writeDocsCovered, writeDocsRead, writeSpecDoorsRead, writeDesignEvidence, writeWeakening, writeGoPatterns, writeFilePatterns, writeSpecStatus, writeSpecMechanisms, writeSpecReady and writeOwnerRecord.
- [ ] Check bashDocRead, bashDocumentRead, bashGovernedWrite, bashDestructiveGit, bashRawHeavy, identity, budget ordering and every post action.
- [ ] Preserve the CLI action inventory, help, completion and protocol fixtures.

### Deliverables Checklist

- [ ] Project wiring, adapter, verified reads, sync checks, documentation, fixtures and reviewed source seal.

### Security Review Checklist

- [ ] Check transcript ownership, untrusted paths, symlinks, nested calls, stale environment, bounded parsing, concurrent mutations and failure behavior.

### Failure Routing

Correct mismatched behavior at its producer. If the CLI cannot expose a required event or prove delivery, name the unsupported path and keep the corresponding criterion open. Never substitute post feedback for a missing preflight.

## Design Insights

One command can target many paths. One returned text string can describe success or failure. The checks need the complete path set and confirmed output.

## Owned journal rows

None found for this adapter.

## Key Design Decisions

Use the existing launcher, one native chain and a shared exact read decoder. Keep local trust outside repository automation.

## Known Limitations

The CLI has no standalone text Read event in the observed tool inventory. A poll has no separate preflight. Hosted tools and opaque writes inside arbitrary programs have no guaranteed file event. SubagentStart cannot replace the spawn veto. Untrusted, disabled, timed-out or unavailable hooks cannot guarantee enforcement. No claim of universal mediation covers these paths.

## Checklist

- [ ] Recheck the design against the derived pages and obtain independent judgment and owner approval.
- [ ] Implement after release, prove each acceptance criterion and complete independent review before closure.

### TDD

- [ ] Tests written for every acceptance criterion and known limitation.
- [ ] Tests FAIL on the missing behavior with the expected reason recorded.
- [ ] Tests PASS after implementation with the named assertions confirmed.
- [ ] Run `./le test unit pkg path ./internal/le/hookruntime/` and repeat for each affected package listed under Functional Tests.
- [ ] Run the trusted CLI fixture and the untrusted control. Routing protocol interop does not apply.

## Review Gate

<!-- BLOCKING (ai/rules/planning.md). The review is INDEPENDENT: reviewer
     subagents or a fresh session over the actual diff, never your own inline
     reasoning about code you just wrote.

     Record the machine-checked artifact with:
     ./le spec review record spec <spec> verdict CLEAN rounds <N> file <path> ...
     Then check the reviewed population with:
     ./le spec review check spec <spec> file <path> ...
     rounds is the pass count and is required; more than five needs
     rounds-reason naming the PRODUCT defect a later round found, AND
     owner-authorised carrying Thomas's word, because more than five passes
     is his decision (owner ruling 2026-08-17). At the cap you stop and ask him;
     you never set that keyword on your own initiative. A false statement in
     this record is a NOTE, never a reason for another round (ai/rules/planning.md).
     ./le commit create checks the closure commit for a fresh, hash-pinned,
     CLEAN artifact. Closure is the spec removal in commit B; a journal row
     never makes commit A a closure. This table preserves the findings and
     fixes in the committed spec; it does not replace the artifact or require
     a separate learned summary. -->

| Field | Value |
|-------|-------|
| Artifact | [path printed by `./le spec review record`] |
| `./le spec review check` | [clean / not run] |
| Rounds | [N, and for N>5 the product defect that earned each extra round] |
| Reviewer lenses used | [e.g. logic+wiring, security+edge-cases, feature risk area] |

### Findings fixed
<!-- Only BLOCKER and ISSUE. NOTEs do not block: record them and proceed.
     Every fix is new code that needs a fresh pass, so re-run until clean. -->
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
