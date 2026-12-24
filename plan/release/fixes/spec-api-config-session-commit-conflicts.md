# Spec: api-config-session-commit-conflicts

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | config |
| Priority | P1 |
| Subsystem | api-web |
| Release reason | REST, gRPC, and gNMI config sessions are shipped configuration surfaces. Today an API config session stages and commits its full candidate snapshot without checking whether another CLI or API session committed after it opened, allowing a stale session to silently overwrite concurrent operator changes. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-14 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Ze's interactive CLI and Web config editors record each session's changes against its opening configuration and check for stale overlaps at commit (`Editor.CommitSession` and `Editor.CommitSessionCandidate` in `internal/component/cli/editor_commit.go` and `internal/component/cli/editor_commands.go`). By contrast, `ConfigSessionManager.Commit` (`internal/component/api/config_session.go`) backs REST (`/api/v1/config/sessions`), gRPC (`ZeConfigService`), and gNMI `Set` (`internal/component/gnmi/set.go`) by calling `editor.StageCandidate` on an editor that has no multi-user session and writes its whole `WorkingContent()` snapshot over the running configuration.

When two editors work concurrently — for example, an operator editing over SSH or Web while an automation tool commits over REST, gRPC, or gNMI, or two API clients committing concurrently — the second API session silently overwrites every change the first session committed, even on completely unrelated sections of the configuration.

Thomas resolved the design rule on 2026-12-14 (recorded in `docs/architecture/api/architecture.md`, `## Design decisions`):

- Never commit a whole configuration snapshot; commit only the session's recorded delta (each leaf's original value at session start and replacement or deletion, plus any structural operations such as create, delete, rename, copy, or activate/deactivate).
- If no edited key or section overlaps with changes committed since the session started, merge the session's delta onto the latest committed configuration, validate the merged result, and apply it.
- If an edited key or section overlaps with changes committed since the session started (a stale conflict), interactive UIs (SSH and Web) continue showing the difference and asking the operator for confirmation, while automation surfaces (REST, gRPC, and gNMI) refuse the commit, naming the conflicting paths and explaining that the configuration changed since the start of the edit.

This spec brings REST, gRPC, and gNMI config sessions onto delta-based merge-and-commit semantics with stale-conflict detection inside `cli.Editor`, wires validation and candidate cleanup inside the commit serialization boundary, and maps conflict refusals cleanly across REST (HTTP 409 Conflict with structured masked conflict list), gRPC (`codes.Aborted`), and gNMI (`codes.Aborted`).

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - single schema, config transaction protocol, and operator error rules
  → Constraint: `ConfigProvider` is the single authority for config transactions across CLI, REST, gRPC, gNMI, and Web; every operator refusal carries a 3-part error (what went wrong, why, and the concrete fix).
- [ ] `docs/architecture/api/architecture.md` - shared `APIEngine`, `ConfigSessionManager`, and the 2026-12-14 delta-commit design decision
  → Decision: API config sessions commit their delta against their opening configuration, auto-merging disjoint changes and refusing overlapping stale changes on automation surfaces without forcing.
- [ ] `docs/architecture/config/yang-config-design.md` - YANG tree editing, validation, session adoption, and candidate commit pipeline
  → Constraint: session edits preserve YANG schema semantics, password hashing, masked-secret refusal, and structural-operation replay.
- [ ] `docs/architecture/config/change-file-structural-ops.md` - structural operations (`create-entry`, `rename`, `copy-entry`, `delete`, `activate`/`deactivate`) and pending change replay
  → Constraint: structural operations replay around leaf entries with ancestor/source/destination conflict checks rather than decomposing into flat leaf edits.
- [ ] `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` - secret masking by path (`config.DisplayValueAtPath`) and commit-time placeholder refusal (`RejectMaskedSecretLeaves`)
  → Constraint: conflict responses mask secret leaves fail-closed via `config.DisplayValueAtPath` and reject resubmitted masked placeholders at commit.
- [ ] `docs/architecture/cli/error-surface.md` - operator error structure (`internal/core/opererr`)
  → Constraint: conflict refusals on REST, gRPC, and gNMI carry what went wrong, why (what changed since session start), and the surface-appropriate recovery fix.
- [ ] `docs/architecture/core-design.md` - Section 19 component import boundaries
  → Constraint: `internal/component/api` may import leaf package `internal/component/cli/contract` (zero component imports); update Section 19 when adding that edge.
- [ ] `internal/component/api/README.md` - API engine, REST/gRPC transport boundaries, and session manager ownership
- [ ] `internal/component/cli/README.md` - `Editor`, `contract`, and multi-user session commit contract
- [ ] `internal/component/gnmi/README.md` - gNMI `Set` delegation to `api.ConfigSessionManager`

**Key insights:**
- Both REST/gRPC (`cmd/ze/hub/api.go`, `buildAPIShared`) and gNMI (`cmd/ze/hub/service_gnmi.go`, `buildGNMISessionManager`) already construct `api.NewConfigSessionManager` backed by `cli.NewEditorWithStorage`. Implementing in-memory delta tracking and delta-merge commit methods directly on `*cli.Editor` updates REST, gRPC, and gNMI uniformly with no wiring changes in `cmd/ze/hub`.
- Reusing on-disk `.change.<user>` files directly for API sessions does not fit because shared-secret API callers use `aaa.ReservedSharedAPIUsername` (which fails `cli.ValidateUser`), `cli.NewEditSessionAt` uses 1-second RFC3339 IDs that collide under concurrent same-user sessions, and LIVE-draft conflict checks would deadlock concurrent API sessions or stall automation on abandoned SSH drafts. In-memory delta tracking on `*cli.Editor` reuses the exact same `config.MetaTree`, `entryStaleConflicts`, `applyCommitEntries`, `applyStructuralOpsAroundEntries`, `RejectMaskedSecretLeaves`, `applyPasswordHashing`, and `WriteCandidateVersionWithGuard` primitives without touching per-user change files.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/api/config_session.go` - `ConfigSessionManager` manages per-user `ConfigSession` instances (`Enter`, `Set`, `Delete`, `Diff`, `Commit`, `Discard`, `CleanExpired`). `Commit` currently validates `OriginalContent()` vs. `WorkingContent()` outside `confirm.WriteOutside`, then calls `commitSession`, which calls `editor.StageCandidate` (or `editor.Save` when `onCommit == nil`) and `onCommit()` (`ConfigCommitHook`, `func() error`) with no check that the running configuration still matches the session's opening snapshot, and does not clear a staged candidate if `onCommit()` fails before reload clears it. `ConfigEditor.RestoreOriginalContent` is declared on the interface and never called. When `confirm.Window` is nil, `confirm.WriteOutside` executes directly with no mutex serialization.
- [ ] `internal/component/api/rest/server.go` - `handleConfigCommit` delegates to `ConfigSessionManager.Commit`, and `writeSessionError` maps only `api.ErrSessionForbidden` to HTTP `403 Forbidden` and all other errors to HTTP `400 Bad Request`, with no HTTP `409 Conflict` mapping or structured conflict payload.
- [ ] `internal/component/api/grpc/server.go` - `CommitSession` delegates to `ConfigSessionManager.Commit`, and `sessionStatusError` maps `api.ErrSessionForbidden` to `codes.PermissionDenied` and all other errors to `codes.InvalidArgument`, with no conflict mapping.
- [ ] `internal/component/gnmi/set.go` - `Server.Set` opens an API config session via `s.sessions.Enter`, applies deletes/replaces/updates, calls `s.sessions.Commit`, and discards on failure; when `commitErr != nil`, it returns `status.Errorf(codes.Aborted, "commit: %v", commitErr)` uniformly for every commit error.
- [ ] `internal/component/cli/editor_commands.go` - `Editor.StageCandidate` refuses when `e.session != nil` and writes `e.stampedWorkingContent()` directly; `Editor.CommitSessionCandidate` runs multi-user session conflict detection and merging via `commitSessionCandidate` and `WriteCandidateVersionWithGuard`.
- [ ] `internal/component/cli/editor_commit.go` - `commitSession`, `commitSessionCandidate`, `structuralOpConflicts`, `memberOpConflicts`, `entryStaleConflicts`, `applyStructuralOpsAroundEntries`, `applyCommitEntries`, `RejectMaskedSecretLeaves`, and `applyPasswordHashing` implement leaf-level and structural-operation stale conflict checks and merging onto the latest committed tree read via `storage.ReadActiveConfigWithGuard`.
- [ ] `internal/component/cli/editor_draft.go` - `Set`, `Delete`, `Rename`, `Copy`, `Activate`, `Deactivate` write through to `e.meta` and `e.structuralOps` only when `e.session != nil`; without a session, they mutate `e.tree` directly and record no delta.
- [ ] `internal/component/cli/contract/contract.go` - defines editor-neutral `ConflictType` (`ConflictLive`, `ConflictStale`), `Conflict` (`Path`, `Type`, `MyValue`, `OtherUser`, `OtherValue`, `PreviousValue`, `Fix`), `CommitResult`, and `PendingChange`.
- [ ] `internal/component/config/confirm/confirm.go` - `WriteOutside` serializes commits through the confirm worker when a `Window` exists, and calls `fn()` directly when `Window == nil`.
- [ ] `cmd/ze/hub/api.go` and `cmd/ze/hub/service_gnmi.go` - both wire `api.NewConfigSessionManager` with `cli.NewEditorWithStorage`, `configValidationHookWithStore`, `reloadAfterCommit`, and `daemonConfirmWindow.Load`.
- [ ] `internal/test/fixture/plugin_fixture_05.go` and `test/plugin/concurrent-config-commit.ci` - `p05DriveRESTCommits` currently opens two concurrent REST sessions that both edit the same leaf (`bgp.router-id`) and expects both to succeed in arrival order (last-writer-wins).

**Behavior to preserve:**
- Per-user session isolation (`ErrSessionForbidden` when another user accesses a session), idle session reaping (`CleanExpired`), and open-session persistence after a refused REST/gRPC commit (matching validation and confirm-window refusals).
- Confirmed-commit window gating (`confirm.WriteOutside`), validation hook refusal (HTTP `400 Bad Request` on REST, `codes.InvalidArgument` on gRPC), password hashing (`plaintext-password` to bcrypt), masked-secret placeholder rejection (`RejectMaskedSecretLeaves`), and rollback/candidate cleanup on failed runtime reload.
- Interactive SSH and Web UI multi-user session commit flows: when an interactive SSH or Web session hits a stale conflict (including against an API commit that landed while the UI session was open), the UI still shows the diff and asks the operator for confirmation.
- Queueing ("wait its turn") serialization of concurrent commits while no confirmed-commit window is open: two concurrent commits that edit disjoint sections still wait their turn and both apply cleanly.
- gNMI `Set` atomicity: a single gNMI `Set` RPC opens a session, applies its mutations, commits, and automatically discards the session on any error (including a conflict refusal).

**Behavior to change:**
- `*cli.Editor` gains an in-memory delta-tracking mode (`EnableDeltaTracking`) used by API config sessions. Every mutation (`Set`, `Delete`, and structural editor operations) records the leaf's original value from the session's opening `baseTree` and the new value (or deletion/structural op) in memory without writing `.change.<user>` files.
- `*cli.Editor` gains `StageDeltaCandidate(stamp, validate)` (for stored configs) and `CommitDelta(validate)` (for storeless/in-memory configs), plus an exported `ClearCandidate()` helper. Inside commit serialization, the editor reloads the latest committed tree via `storage.ReadActiveConfigWithGuard`, runs stale-conflict checks against the session's recorded delta (overlapping leaves, ancestors, descendants, and structural ops), refuses with a new typed `*contract.ConflictError` (carrying `[]contract.Conflict` with `Type: contract.ConflictStale` and masked display values) if any stale overlap exists, and otherwise replays the delta onto the latest committed tree, runs `RejectMaskedSecretLeaves`, `applyPasswordHashing`, and the caller's `validate(committed, merged)` hook against the actual merged candidate, and stages/writes that merged candidate.
- `ConfigSessionManager` switches `Commit` to run validation and delta staging inside the serialized commit boundary (`confirm.WriteOutside`, guarded by an internal `commitMu` fallback when `confirm.Window == nil`), clears any staged candidate when `onCommit()` fails, wraps `*contract.ConflictError` into a new `*api.ConfigConflictError` on stale overlap, and drops unused `RestoreOriginalContent` from `ConfigEditor`.
- REST (`writeSessionError`) maps `*api.ConfigConflictError` to HTTP `409 Conflict` with a JSON body containing `status`, a 3-part `error` message, and a `conflicts` array with kebab-case fields (`path`, `type`, `previous-value`, `committed-value`, `your-value`) with secrets masked, while keeping `403` for `ErrSessionForbidden` and `400` for other session/validation errors.
- gRPC (`sessionStatusError`) maps `*api.ConfigConflictError` to `codes.Aborted` with a 3-part operator error naming the conflicting paths and recovery actions (`DiscardSession`, `GetRunningConfig`, `EnterSession`).
- gNMI (`Server.Set`'s `commitErr != nil` branch) detects `*api.ConfigConflictError` and returns `codes.Aborted` with a 3-part operator error naming the conflicting paths and gNMI recovery actions (`Get`, then retry `Set`), while preserving automatic session discard.
- `p05DriveRESTCommits` (`test/plugin/concurrent-config-commit.ci`) is updated (with independent `ze-test-judge` approval) so the two concurrent "wait its turn" REST sessions edit disjoint paths (`bgp.router-id` and `bgp.peer.peer1.description`), keeping the full queueing, overlap, and 3-history-revision proof, while a new functional test proves disjoint auto-merge and overlapping HTTP 409 conflict refusal.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| API config session manager | `internal/component/api/config_session.go` (`ConfigSessionManager`, `ConfigEditor`, `ConfigCommitHook`, `Commit`, `commitSession`, `CleanExpired`) | Opens per-user `ConfigSession` editors, runs validation outside `confirm.WriteOutside`, and commits the full `WorkingContent()` snapshot via `StageCandidate` or `Save` followed by `onCommit()` | extends: switches `ConfigEditor` to delta-tracking + `StageDeltaCandidate` / `CommitDelta` / `ClearCandidate`, moves validation inside the serialized commit boundary, adds `commitMu` fallback when `confirm.Window == nil`, adds new `*api.ConfigConflictError`, and removes dead `RestoreOriginalContent` |
| CLI editor delta & merge engine | `internal/component/cli/editor_commit.go` (`commitSession`, `commitSessionCandidate`, `structuralOpConflicts`, `memberOpConflicts`, `entryStaleConflicts`, `applyStructuralOpsAroundEntries`, `applyCommitEntries`, `applyPasswordHashing`) and `editor_draft.go` | Tracks per-session leaf `MetaTree` entries (`Previous` + new value/delete) and `structuralOps` for on-disk `.change.<user>` sessions, reads committed config via `storage.ReadActiveConfigWithGuard`, checks stale/live conflicts, replays delta onto latest committed tree, hashes passwords, rejects masked placeholders, and stages candidates via `WriteCandidateVersionWithGuard` | extends: adds in-memory delta tracking (`EnableDeltaTracking`) and delta-only commit methods (`StageDeltaCandidate`, `CommitDelta`, `ClearCandidate`) on `*cli.Editor` reusing the exact same stale-conflict and replay helpers without touching `.change.<user>` files |
| Shared editor conflict contract | `internal/component/cli/contract/contract.go` (`ConflictType`, `ConflictLive`, `ConflictStale`, `Conflict`, `CommitResult`) | Defines editor-neutral conflict records (`Path`, `Type`, `MyValue`, `OtherUser`, `OtherValue`, `PreviousValue`, `Fix`) shared across `cli`, `web`, and `config/confirm` | extends: adds new `*contract.ConflictError` wrapping `[]Conflict`, and is imported by `internal/component/api` (updating `docs/architecture/core-design.md` Section 19) so `*api.ConfigConflictError` reuses `[]contract.Conflict` without duplicating conflict structs |
| Secret value path masking | `internal/component/config/mask.go` (`DisplayValueAtPath`, `RejectMaskedSecretLeaves`) | Masks secret leaf values by schema token path (failing closed) and rejects masked placeholders at commit | preserves: reused when building `contract.Conflict` display values and validating merged API delta candidates |
| Confirmed-commit serialization guard | `internal/component/config/confirm/confirm.go` (`WriteOutside`) | Serializes config commits against confirmed-commit rollback windows on the confirm worker | preserves: delta reload, conflict check, merge, validation, staging, and `onCommit()` all execute inside `WriteOutside` (with a `ConfigSessionManager.commitMu` fallback when `Window == nil`) |
| REST and gRPC session error mappers | `internal/component/api/rest/server.go` (`handleConfigCommit`, `writeSessionError`), `internal/component/api/grpc/server.go` (`CommitSession`, `sessionStatusError`) | Map `ErrSessionForbidden` to `403` / `PermissionDenied` and all other `ConfigSessionManager` errors to `400` / `InvalidArgument` | extends: adds `*api.ConfigConflictError` mapping to HTTP `409 Conflict` (with structured masked `conflicts`) and gRPC `codes.Aborted` |
| gNMI Set transaction handler | `internal/component/gnmi/set.go` (`Server.Set`) | Runs delete/replace/update inside an API config session, maps every `s.sessions.Commit` error directly to `codes.Aborted`, and discards the session on error | extends: detects `*api.ConfigConflictError` in `Server.Set`'s `commitErr != nil` branch to format the gNMI-specific 3-part `opererr` recovery text while keeping `codes.Aborted` and session auto-discard |
| Interactive SSH and Web multi-user session commit | `internal/component/cli/editor_commands.go` (`CommitSession`, `CommitSessionCandidate`), `internal/component/web/editor.go` | Checks stale + live conflicts for interactive sessions, renders diff, and asks the operator for confirmation before force-applying | preserves: untouched; when an API delta commit changes a leaf that an open SSH or Web session also edited, the interactive UI detects the stale conflict at `commit now` and prompts the operator with the diff |
| Hub API and gNMI session factories | `cmd/ze/hub/api.go` (`buildAPIShared`), `cmd/ze/hub/service_gnmi.go` (`buildGNMISessionManager`) | Construct `api.NewConfigSessionManager` with `cli.NewEditorWithStorage`, `configValidationHookWithStore`, `reloadAfterCommit`, and `daemonConfirmWindow.Load` | preserves: no changes needed because `*cli.Editor` implements the updated `api.ConfigEditor` contract directly |

## Design documents

Filled at design from `./le spec design documents spec plan/release/fixes/spec-api-config-session-commit-conflicts.md`.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | system door | "Config is YANG-modeled, and `ConfigProvider` is its single authority" | agrees | Delta recording, stale conflict checks, replay, validation, and candidate staging all run inside `cli.Editor` against the single YANG schema and config store shared by CLI, Web, REST, gRPC, and gNMI. |
| `ai/doors/system.md` | One schema, one command registry, every interface | system door | "Every message a user sees names the problem, why, and the exact fix" | agrees | REST, gRPC, and gNMI conflict refusals all construct 3-part `opererr` messages naming what changed since session start and the exact surface-specific recovery steps. |
| `docs/architecture/core-design.md` | 19. Component Boundaries | derived from Subsystems changed | "aaa, audit, command, config, config/confirm, config/loginservice, config/yang, plugin" | departs | Adds stdlib-only leaf `cli/contract` (already imported by `config/confirm`) to `api`'s allowed imports in Section 19 so `api` reuses `contract.Conflict` and `*contract.ConflictError` directly without duplicating conflict structs or importing `cli`. |
| `standards/rfc/short/rfc7235.md` | Compliance Checklist | derived governing standard (`internal/component/api/rest`) | "[RFC7235-3.1-1] [MUST] The server generating a 401 response MUST send a WWW-Authenticate header field" | agrees | REST authentication and 401 `WWW-Authenticate` challenge handling remain unchanged; conflict refusal adds HTTP `409 Conflict` only on authenticated commit endpoints. |
| `standards/rfc/short/rfc9110.md` | Compliance Checklist | obsoletes `rfc7235` (`internal/component/api/rest`) | "[RFC9110-11.6.1-1] [MUST] A server generating a 401 (Unauthorized) response MUST send a WWW- Authenticate header field containing at least one challenge. (§11.6.1)" | agrees | Reference summary (out-of-scope, Go `net/http` implements HTTP framing); REST 401 challenge handling stays unchanged, and authenticated delta-conflict refusals return HTTP `409 Conflict`. |
| `standards/rfc/short/openconfig-gnmi-authentication.md` | Compliance Checklist | derived governing standard (`internal/component/gnmi`) | "[OPENCONFIG-GNMI-AUTHENTICATION-x-18] [MUST] Configuration changes require a user with Read-Write permission." | agrees | gNMI `Set` keeps `AuthorizeConfigWrite` read-write authorization unchanged before opening its API config session and maps stale commit conflicts to `codes.Aborted`. |
| `docs/architecture/api/architecture.md` | Design decisions | primary design doc of `internal/component/api` | "When `\| implied` modifies an existing config line (such as inserting automatic members into a `filters [ ... ];` list), it keeps the line intact and places an inline `# implied: ...` comment on the same line" | agrees | Touches no `\| implied` rendering path. |
| `docs/architecture/api/architecture.md` | Design decisions | primary design doc of `internal/component/api` | "Everything on the bus is a participant named by its configuration path. A participant registers the messages it sends and receives" | agrees | Touches no bus participant registration or message routing. |
| `docs/architecture/api/architecture.md` | Design decisions | primary design doc of `internal/component/api` | "A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds to them." | agrees | Touches no bus send-filter compilation. |
| `docs/architecture/api/architecture.md` | Design decisions | primary design doc of `internal/component/api` | "A `receive > from` list limits who may address a participant. Absent means everybody; present and empty means nobody" | agrees | Touches no bus receive-filter compilation. |
| `docs/architecture/api/architecture.md` | Design decisions | primary design doc of `internal/component/api` | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant" | agrees | Touches no bus allow-list enforcement. |
| `docs/architecture/api/architecture.md` | Design decisions | primary design doc of `internal/component/api` | "What is written on the participant and what is written in the `bus` section compile into one filter per participant." | agrees | Moving validation onto the merged candidate inside the commit boundary preserves all commit-time bus validation checks against the actual merged configuration. |
| `docs/architecture/api/architecture.md` | Design decisions | primary design doc of `internal/component/api` | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner." | agrees | Touches no bus role arbitration. |
| `docs/architecture/api/architecture.md` | Design decisions | primary design doc of `internal/component/api` | "One display shows every registered default beside what the operator wrote, the defaults a written list replaced, and the line that produced each effective entry" | agrees | Touches no implied-display provenance code. |
| `docs/architecture/api/architecture.md` | Design decisions | primary design doc of `internal/component/api` | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only, while continuing to require TLS on all non-loopback listeners." | agrees | Touches no gNMI listener or TLS policy. |
| `docs/architecture/api/architecture.md` | Design decisions | primary design doc of `internal/component/api` | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer." | agrees | Touches no BGP/RIB route distribution settings. |
| `docs/architecture/api/architecture.md` | Design decisions | primary design doc of `internal/component/api` | "An origin NLRI that carries an explicit `path-information` (Path Identifier 0 included) goes to a destination peer on the direct rail" | agrees | Touches no BGP NLRI forwarding or ADD-PATH rail selection. |
| `docs/architecture/api/architecture.md` | Design decisions | primary design doc of `internal/component/api` | "The dissemination role graph is compiled once per input generation (the published node set, the central bus configuration and the endpoint declarations)" | agrees | Touches no dissemination role graph compilation. |
| `docs/architecture/api/architecture.md` | Design decisions | primary design doc of `internal/component/api` | "An API config session (REST, gRPC, gNMI) commits its recorded changes (delta against its starting configuration), never its whole candidate snapshot." | agrees | Implements this decision directly: in-memory delta tracking on `*cli.Editor`, automatic merge of disjoint changes onto latest committed config, HTTP 409 / gRPC `Aborted` / gNMI `Aborted` refusal on stale overlap, no force flag for automation, and unchanged UI confirmation prompts in SSH and Web. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it" | agrees | Touches no operational command paths or pipe operators. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it, or deliver it somewhere" | agrees | Touches no pipe operation execution. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | Touches no graceful-restart marker or full-store restore. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "In `\| text` and `\| table` output, a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | Touches no operational table rendering. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "`show bgp peer` and `show bgp family` are retired into `show bgp` (`\| limit peer <sel>`, `\| limit family <afi/safi>`, `\| peers`)" | agrees | Touches no `show bgp` command registration or pipe boundaries. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`" | agrees | Strengthens declarative API config commits without adding imperative interface mutations. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay: they change the machine's state directly, in place of the Unix commands." | agrees | Touches no `ze interface` or CLI operational commands. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "Each operational subject owns one rich, logically nested data tree. Its bare default prints what an operator needs with no pipe." | agrees | Touches no operational subject data trees. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "`\| status` and `\| summary` are standard pipe commands across subjects. Server-side indexed narrowing uses `\| limit <key> <value>`." | agrees | Touches no pipe operator grammar. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally. Ze uses horizontal columns when they fit" | agrees | Touches no terminal-width layout logic. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | REST conflict list uses an array of conflict objects (`conflicts: [...]`), never an identity-keyed map. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "`peer` vs `address` field names across all five `show bgp` peer-row commands:" | agrees | Touches no BGP peer row commands. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "Uniform route payload shape and pipe lookup: every BGP route row, `\| best` included, is one row (the `show rib` row)" | agrees | Touches no `show rib` / BGP route output. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "Every command that has `\| limit` keys declares one default selector: one of its `\| limit` keys, or a default `\| first` count, never both" | agrees | Touches no `\| limit` selector registration. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "When the one word typed after a command names a view that command registers (one of its pipe operations or pipe aliases), Ze runs that view" | agrees | Touches no command dispatcher rewrite rules. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "A word left over after a command's declared grammar, and after the view-word or default-selector rewrite, is refused by the dispatcher" | agrees | Touches no operational command argument parsing. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "Every command declares, for each of its `\| limit` keys, the type of the key's value, and has its default key" | agrees | Touches no `\| limit` key types. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family as its type" | agrees | Touches no BGP family limit validation. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | Adds no legacy alias or fallback for the old whole-snapshot last-writer-wins API commit behavior. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | Touches no view or child command registration. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "A configured object whose name is the word of a child command, below a command that selects that object by its default `\| limit` key" | agrees | Touches no config name-shadowing warnings. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | Touches no `show bgp rib` command handling. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "`\| limit` is pre-processing: it narrows the command's own data, in the daemon or the plugin, before the command answers." | agrees | Touches no pipe pipeline ordering checks. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | Touches no `show bgp peer` command paths. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | Touches no `show bgp peer` or `show bgp` operational command answers. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "`show bgp \| summary` answers the BGP summary as the summary command of the other NOSes does" | agrees | Touches no `show bgp \| summary` operational command answers. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "In `\| text` and `\| table`, the state cell of each peer of `show bgp \| summary` takes the Junos `State\|#Active/Received/Accepted/Damped` form" | agrees | Touches no `show bgp \| summary` peer state cell formatting. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "A transition row of `show bgp peer \| history` names the configured peer in `name`, not `peer`" | agrees | Touches no `show bgp peer \| history` transition rows. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected (`kebab-case`)" | agrees | REST conflict payload uses lowercase kebab-case JSON keys (`previous-value`, `committed-value`, `your-value`) and touches no CLI table headers. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "On `show bgp peer`, the default key is `name`. `show bgp peer Check` means `show bgp peer \| limit name Check`." | agrees | Touches no `show bgp peer` selector keys. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "The main session reads this as `show bgp peer \| limit ip 127.0.0.2`, matching one remote IPv4 or IPv6 address." | agrees | Touches no `show bgp peer \| limit ip` filtering. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "On `show bgp peer`, `\| limit asn 65001` selects peers in remote AS 65001." | agrees | Touches no `show bgp peer \| limit asn` filtering. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/api` and `internal/component/cli` | "On `show bgp peer`, `name` selects a configured name only. A remote address, list or address pattern belongs to `ip`." | agrees | Touches no `show bgp peer` name vs ip matching. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from `internal/component/cli` | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | Touches no plugin engine-op declarations or filter profiles. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from `internal/component/cli` | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed network event losslessly" | agrees | Touches no plugin event delivery queues. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from `internal/component/cli` | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | Touches no plugin boot failure handling. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from `internal/component/cli` | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | Touches no ExaBGP `AS_SET` origination grant. |
| `docs/architecture/cli/command-completion.md` | Design decisions | derived from `internal/component/cli` | "A keyed `\| limit` key that declares a value check completes its value from that declaration" | agrees | Touches no CLI tab completion logic. |
| `docs/architecture/config/syntax.md` | Design decisions | derived from `internal/component/cli` | "The short form at the edge of the tree is a screen display only." | agrees | Delta serialization and candidate staging continue using canonical YANG storage formats. |
| `docs/architecture/config/syntax.md` | Design decisions | derived from `internal/component/cli` | "A list the printer groups into one multi-entry block prints its entry on the list's own line, on a screen an operator reads" | agrees | Touches no screen-only grouped-list printer collapsing. |
| `docs/architecture/config/syntax.md` | Design decisions | derived from `internal/component/cli` | "A validation hint whose line is the line that opens a context (`peer edge {`, for a missing mandatory field or a duplicate remote address)" | agrees | Touches no interactive context-view validation hint rendering. |
| `docs/architecture/config/syntax.md` | Design decisions | derived from `internal/component/cli` | "A deactivated list entry never shares its key with another entry of the same list." | agrees | Delta replay runs through `cli.Editor` and `config.Tree`, preserving unique list-key invariants. |
| `docs/architecture/config/syntax.md` | Design decisions | derived from `internal/component/cli` | "`ze config edit -f` refuses a config name the folder's store holds as a stored config, before the editor opens" | agrees | Touches no local file-mode CLI invocation. |
| `docs/architecture/config/syntax.md` | Design decisions | derived from `internal/component/cli` | "`connection md5` of a BGP peer, a group and a dynamic group holds `password` alone." | agrees | Touches no BGP peer MD5 schema or config leaves. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "we should use/store the hash of the yang we pre-compiled and check against it to prevent to use changed yang cache" | agrees | Touches no YANG schema files or precompiled cache hashing. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "A fresh download generates the built-in YANG cache on its first build. Git tracks the source and generator." | agrees | Touches no YANG cache generation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "The interactive CLI and config editor follow shell key conventions: Ctrl+C cancels active overlays or confirmation prompts" | agrees | Touches no interactive TUI keybindings. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration." | agrees | Touches no YANG module augments. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Touches no BGP/BFD YANG modules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes: Standardize all BFD clients on the BGP form `bfd { profile <name>; }`" | agrees | Touches no BFD client grammar. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "A session editor (SSH, attached console) offers adoption when it opens: it lists the other sessions of the same user@origin that hold pending changes" | agrees | API sessions keep deltas in memory and write no `.change.<user>` files, leaving interactive session adoption untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "The adoption offer is by identity (account and origin). It does not check whether the earlier session's connection is still open" | agrees | Touches no interactive adoption eligibility checks. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "Adopting requires the `config set` permission, the one typing the same changes needs; a user whose profile refuses it is offered nothing." | agrees | Touches no adoption permission gating. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "Only the sessions of the same user and the same origin are offered for adoption or can be adopted." | agrees | Touches no adoption user@origin scoping. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "The config editor's session verbs are verb first: `show sessions` lists the editing sessions that hold pending changes" | agrees | Touches no interactive session verbs (`show sessions`, `resume session`, `discard session`). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "The allow and deny source lists of a service are checked by the service itself, on the connection or datagram it receives." | agrees | Touches no service source-list socket checks. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists, and the firewall enforces them" | agrees | Touches no WireGuard source lists. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes." | agrees | Touches no `policy address-group` schema or resolution. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit, and the refusal carries the fix." | agrees | Validation runs on the actual merged candidate inside commit serialization, preserving this commit-time refusal. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | Touches no `none` address-list validation; preserved by merged-candidate validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | Touches no literal `[ none ]` rule validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "The row above that begins "One keyword, `none`" is superseded where it refuses a blocking rule naming a group that holds `none`" | agrees | Touches no address-group `none` rule validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "Every named definition a config references by `@name` lives under `policy`, and the firewall keeps none of its own" | agrees | Touches no `policy` named-definition registry. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "An address group names each source of its members by the form of its entries: `cidr [ ... ]` holds prefixes" | agrees | Touches no address-group member source leaves. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "A list may name a defined empty group alongside other members. With `policy { address-group standby { } }`" | agrees | Touches no empty-group-with-members validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`, `mark-group` with `mark` and `mac-group` with `mac` under `policy`." | agrees | Touches no `policy` group list names. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups." | agrees | Touches no firewall family-mismatch validation; preserved on merged candidates. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | Touches no service access-list prefix matching. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "Equal-length matches on both service lists deny access. This applies to literals and expanded groups alike." | agrees | Touches no service access-list tie breaking. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback." | agrees | Preserves `confirm.WriteOutside` and commit validation hooks on the merged candidate. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | Touches no startup data-plane pruning. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "Investigate chained set lookups and XFRM marks before setting any expansion limit on local IPsec bypass or discard policies." | agrees | Touches no IPsec policy expansion or nftables backends. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | Touches no address-group source exclusivity rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "An address group `url` accepts HTTP and HTTPS without a scheme warning. HTTPS verifies the certificate and hostname." | agrees | Touches no address-group `url` handling. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "Use the group-level `invert yes` modifier for the complement of membership. The default is ordinary membership." | agrees | Touches no `invert yes` syntax or behavior. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`. Refuse inversion on an empty placeholder or explicit `none`." | agrees | Touches no `invert yes` validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit: refuse `invert yes` on `dynamic` address groups at commit" | agrees | Touches no `dynamic` address-group commit validation; preserved on merged candidates. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "Add `policy { address-pair-group <name> { pair <id> { source <cidr\|host>; destination <cidr\|host>; } } }` beside `address-group`" | agrees | Touches no `policy address-pair-group` schema or validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from `internal/component/cli` | "Add `external` as a 6th mutually exclusive firewall-augmented membership source" | agrees | Touches no `external` policy address-group membership source. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | Merged-candidate validation preserves data-plane mismatch refusals at commit. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`" | agrees | Validation hook runs on the merged candidate inside commit serialization. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Touches no VPP firewall verification. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | Touches no data-plane selector keywords. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration (`session { next-hop }`)." | agrees | Touches no BGP next-hop rewriting. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | Touches no export filter chain authoring forms. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | Touches no built-in BGP policy steps. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | Touches no export chain next-hop provenance folding. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4" | agrees | Touches no BGP next-hop address handling. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Touches no BGP route origination next-hop handling. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head)" | agrees | Touches no implied-filter publication seam. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Touches no daemon startup resilience; failed live reloads stay refused and clear staged candidates. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP "is refused at daemon start", is superseded for the start" | agrees | Touches no startup data-plane exclusion; commit/reload validation stays enforced on merged candidates. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the interfaces, the firewall" | agrees | Touches no essential-service boot gating. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Touches no plugin mandatory defaults. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Touches no management-plane boot fallback. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above." | agrees | Touches no plugin failure handling or startup order. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | Touches no BGP reactor peer locking. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "The two reactor commands that write to a peer's session under the reactor lock `r.mu` (`sendRouteRefreshContext`, `SoftClearPeer`) choose their peers under the lock, release it, and then write." | agrees | Touches no BGP reactor command peer locking. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | Touches no BGP peer construction error reporting. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Accepted merged API commits still flow through `onCommit` (`reloadAfterCommit`), preserving BGP neighbor retry behavior. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "A firewall term's `source-address` and `destination-address` are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | Delta tracking preserves leaf-list member operations through `cli.Editor`'s existing leaf-list machinery. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | Touches no MPLS or system-RIB routing paths. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "Ze provides the built-in `admin` and `read-only` authorization profiles that `docs/guide/authorization.md` promises" | agrees | Touches no authorization profile resolution. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/cli` | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | Touches no BGP prefix-list resolution. |
| `docs/architecture/fleet-config.md` | Design decisions | derived from `internal/component/cli` | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener at that reload" | agrees | Touches no managed listener TLS certificate reload. |
| `docs/architecture/fleet-config.md` | Design decisions | derived from `internal/component/cli` | "Thomas chose “Allow first provisioning and later edits from the device’s web Config tab”." | agrees | Touches no fleet web device editor. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived from `internal/component/cli` | "Start interfaces first, then configured SSH independently of BGP, then routing protocols in routing priority order." | agrees | Touches no daemon startup sequencing. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived from `internal/component/cli` | "Start eligible routing protocols in ascending order of configured `rib distance`." | agrees | Touches no routing protocol startup priority. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived from `internal/component/cli` | "Start configured SSH without waiting for VPP firewall programming. Enforce service access rules from the first connection." | agrees | Touches no SSH startup or VPP firewall sequencing. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived from `internal/component/cli` | "Stagger eligible routing protocol starts by one second, starting the first immediately." | agrees | Touches no routing protocol start staggering. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived from `internal/component/cli` | "The three ordering decisions of 2026-12-13 govern configuration apply order on boot, recovery and live commits." | agrees | Accepted merged API commits flow through `onCommit` (`reloadAfterCommit`), preserving live commit apply ordering. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived from `internal/component/cli` | "Order BGP in the routing configuration apply sequence by `rib distance ebgp` (default 20) when any eBGP peer is configured" | agrees | Touches no BGP distance apply ordering. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived from `internal/component/cli` | "With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop" | agrees | Touches no offline external plugin validation or detached restore. |
| `docs/architecture/storage-backends.md` | Design decisions | derived from `internal/component/cli` | "Configuration restore uses the active saved filter records in an existing backup." | agrees | Touches no configuration backup restore path. |
| `docs/architecture/storage-backends.md` | Design decisions | derived from `internal/component/cli` | "During a live configuration restore, stage the selected configuration with its filter inputs." | agrees | Touches no live restore staging. |
| `docs/architecture/storage-backends.md` | Design decisions | derived from `internal/component/cli` | "Keep the BGP graceful-restart marker beside the database: a private host-local record the storage owner keeps next to `database.lock`" | agrees | Touches no BGP graceful-restart marker storage. |
| `docs/architecture/testing/interop.md` | Design decisions | derived from `internal/component/cli` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Touches no Docker interop suites. |
| `docs/architecture/testing/interop.md` | Design decisions | derived from `internal/component/cli` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | Touches no ExaBGP 4.2 api-flow interop fixtures. |
| `docs/architecture/testing/interop.md` | Design decisions | derived from `internal/component/cli` | "Repair the scoped VPN helper startup race in spec #4. Thomas chose “Fix it within #4”." | agrees | Touches no VPN helper interop fixtures. |
| `docs/architecture/web-interface.md` | Design decisions | derived from `internal/component/gnmi` | "No default: refuse to start Looking Glass unless auth-mode (open, token, or user) is explicitly configured." | agrees | Touches no looking-glass startup or auth-mode defaults. |
| `docs/architecture/web-interface.md` | Design decisions | derived from `internal/component/gnmi` | "Login form + session cookie (matching the web UI), plus header auth for scripts/programs." | agrees | Touches no looking-glass or web login flows. |
| `docs/architecture/web-interface.md` | Design decisions | derived from `internal/component/gnmi` | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | Touches no looking-glass JSON API authentication. |
| `docs/architecture/web-interface.md` | Design decisions | derived from `internal/component/gnmi` | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | Touches no looking-glass RBAC enforcement. |
| `docs/architecture/web-interface.md` | Design decisions | derived from `internal/component/gnmi` | "A browser that presents no credential to the web UI, or to a looking glass in `user` mode, is sent to the login page" | agrees | Touches no browser login redirects. |
| `docs/architecture/web-interface.md` | Design decisions | derived from `internal/component/gnmi` | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret` on every surface with an `auth-mode` leaf" | agrees | Touches no authentication mode names; preserves `aaa.ReservedSharedAPIUsername` support for shared-secret gNMI, REST, and gRPC callers. |
| `docs/architecture/web-interface.md` | Design decisions | derived from `internal/component/gnmi` | "The looking glass is a public service that needs neither TLS nor authentication. In `open` mode it serves over plain HTTP or HTTPS" | agrees | Touches no looking-glass TLS rules. |
| `docs/architecture/web-interface.md` | Design decisions | derived from `internal/component/gnmi` | "The RFC 8522 API follows the same rule as the rest of the looking glass: in `open` mode it answers on every listener the operator configures" | agrees | Touches no RFC 8522 looking-glass API listeners. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- REST: `POST /api/v1/config/sessions`, `PUT /api/v1/config/sessions/{id}`, `DELETE /api/v1/config/sessions/{id}/path`, `GET /api/v1/config/sessions/{id}/diff`, `POST /api/v1/config/sessions/{id}/commit`, `DELETE /api/v1/config/sessions/{id}` in `internal/component/api/rest/server.go`.
- gRPC: `EnterSession`, `SetConfig`, `DeleteConfig`, `DiffSession`, `CommitSession`, `DiscardSession` on `ZeConfigService` in `internal/component/api/grpc/server.go`.
- gNMI: `Server.Set` in `internal/component/gnmi/set.go` (opens an ephemeral session via `api.ConfigSessionManager.Enter`, applies deletes/replaces/updates, calls `Commit`, and discards on failure).

### Transformation Path
1. **Session open (`ConfigSessionManager.Enter`)**: calls `editorFactory()` (which in daemon wiring returns `*cli.Editor` via `cli.NewEditorWithStorage`) and calls `editor.EnableDeltaTracking()`. `EnableDeltaTracking` captures a snapshot of the editor's opening `tree` as `baseTree` and initializes an empty in-memory `config.MetaTree` plus an empty in-memory `structuralOps` slice (no `.change.<user>` file on disk).
2. **Session edits (`SetValue`, `DeleteByPath`, and mutating commands on `*cli.Editor`)**: when `e.deltaTracking` is true, each mutation updates `e.tree` for the session's live `Diff` and `WorkingContent` views AND records the exact change in memory against `e.baseTree`:
   - Leaf sets record `(previous value from baseTree, new value)` in `e.meta` (preserving the original `Previous` across multiple edits to the same leaf within the same session, and removing the entry if the session reverts a leaf back to its original `baseTree` value or tracking it faithfully through delete/set pairs).
   - Leaf and subtree deletes record leaf deletions (with `Previous` from `baseTree`) and/or structural delete ops in `e.structuralOps`, matching the interactive session write-through semantics (`recordDeltaSet`, `recordDeltaDelete`, structural ops for container/list-entry creation and deletion, leaf-list member ops).
   - No-op sessions (zero recorded leaf entries and zero structural ops) are detectable cleanly and commit as a no-op without writing a redundant committed revision.
3. **Commit (`ConfigSessionManager.Commit`)**:
   - Looks up the session, checks per-user ownership (`ErrSessionForbidden`), touches `LastActivity`, and acquires commit serialization: if `confirmWindow()` is non-nil, runs inside `confirm.WriteOutside(win, ...)`; otherwise locks `m.commitMu` so concurrent storeless/test commits cannot race.
   - Inside the serialized critical section, invokes `editor.StageDeltaCandidate(stamp, validate)` (when `onCommit != nil`) or `editor.CommitDelta(validate)` (when `onCommit == nil`, storeless/in-memory mode).
   - Inside `*cli.Editor`:
     a. Reads the latest committed configuration via `storage.ReadActiveConfigWithGuard` (or current committed backing file/content in storeless mode) and parses it into `latestCommittedTree`.
     b. Runs stale-conflict detection comparing the session's in-memory `meta` entries and `structuralOps` against `latestCommittedTree` (reusing `structuralOpConflicts`, `memberOpConflicts`, and `entryStaleConflicts`: modified leaf whose committed value no longer equals `Previous`, deleted/missing ancestor, renamed/copied/created entry colliding with a committed entry, leaf-list member conflict). LIVE conflicts from interactive `.change.<user>` files are NOT checked.
     c. If one or more stale conflicts exist, formats display values through `config.DisplayValueAtPath` (masking secrets fail-closed), builds `[]contract.Conflict` (`Type: contract.ConflictStale`, `Path`, `PreviousValue`, `OtherValue` holding the committed value, `MyValue` holding the session's requested value), and returns the new `*contract.ConflictError` (wrapped by `ConfigSessionManager` into the new `*api.ConfigConflictError`). Nothing is staged or written; the REST/gRPC session remains open.
     d. If no stale conflicts exist, clones `latestCommittedTree`, replays the session's `structuralOps` and `meta` leaf entries onto that clone (reusing `applyStructuralOpsAroundEntries` and `applyCommitEntries`), runs `RejectMaskedSecretLeaves` and `applyPasswordHashing`, and serializes the merged candidate.
     e. Invokes the caller's `validate(latestCommittedContent, mergedCandidateContent)` hook on the actual merged candidate against the actual latest committed config. If validation fails, returns the validation error without staging anything.
     f. Stages the merged candidate via `WriteCandidateVersionWithGuard` (stored mode) or persists the merged candidate (storeless mode) and returns the merged content to `ConfigSessionManager`.
   - Still inside the serialized critical section, `ConfigSessionManager` calls `onCommit()` (`ConfigCommitHook`, `func() error`) to reload the daemon runtime from the staged candidate.
     - If `onCommit()` fails, `ConfigSessionManager` calls `editor.ClearCandidate()` so no stale staged candidate pointer remains in storage, keeps the session open, and returns the reload error.
     - If `onCommit()` succeeds, `ConfigSessionManager` calls `editor.MarkCommittedContent(content)`, marks `session.closed = true`, removes the session from its active map, and returns success.
4. **Transport error mapping**:
   - REST (`writeSessionError` in `internal/component/api/rest/server.go`): detects `*api.ConfigConflictError` via `errors.As`, responds with HTTP `409 Conflict` and JSON `{"status":"error","error":"<3-part opererr>","conflicts":[{"path":...,"type":"stale","previous-value":...,"committed-value":...,"your-value":...}]}` (keeping `403` for `ErrSessionForbidden` and `400` for other errors).
   - gRPC (`sessionStatusError` in `internal/component/api/grpc/server.go`): detects `*api.ConfigConflictError` via `errors.As`, returns `status.Error(codes.Aborted, err.Error())` with a 3-part `opererr` naming the conflicting paths and `DiscardSession`/`GetRunningConfig`/`EnterSession` fix.
   - gNMI (`Server.Set` in `internal/component/gnmi/set.go`): detects `*api.ConfigConflictError` in the `commitErr != nil` branch via `errors.As`, returns `status.Error(codes.Aborted, ...)` with a 3-part `opererr` naming the conflicting paths and gNMI `Get` + retry `Set` fix (while `Server.Set`'s deferred cleanup discards the ephemeral session).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| REST HTTP ↔ `api.ConfigSessionManager` | Typed Go call (`Commit`) returning `*api.ConfigConflictError`, mapped in `writeSessionError` to HTTP `409 Conflict` | Yes (read `internal/component/api/rest/server.go`) |
| gRPC `ZeConfigService` ↔ `api.ConfigSessionManager` | Typed Go call (`Commit`) returning `*api.ConfigConflictError`, mapped in `sessionStatusError` to `codes.Aborted` | Yes (read `internal/component/api/grpc/server.go`) |
| gNMI `Server.Set` ↔ `api.ConfigSessionManager` | Typed Go call (`Enter`/`Set`/`Delete`/`Commit`/`Discard`) mapped in `Server.Set` to `codes.Aborted` | Yes (read `internal/component/gnmi/set.go`) |
| `api.ConfigSessionManager` ↔ `cli.Editor` | `api.ConfigEditor` interface (`EnableDeltaTracking`, `StageDeltaCandidate`, `CommitDelta`, `ClearCandidate`) + leaf `internal/component/cli/contract` types | Yes (read `internal/component/api/config_session.go`, `internal/component/cli/editor_commands.go`, `internal/component/cli/contract/contract.go`) |
| `api.ConfigSessionManager` ↔ `confirm.Window` | `confirm.WriteOutside` serialization boundary (with `m.commitMu` fallback when `confirm.Window == nil`) | Yes (read `internal/component/config/confirm/confirm.go`) |
| `cli.Editor` ↔ `config/storage` | `storage.ReadActiveConfigWithGuard` / `WriteCandidateVersionWithGuard` / `ClearCandidate` | Yes (read `internal/component/cli/editor_commit.go`, `internal/component/cli/editor_commands.go`) |

### Changed-Wire Census

**Search evidence:** Searched with `git grep` across the entire repo for `StageCandidate(`, `NewConfigSessionManager(`, `writeSessionError`, `sessionStatusError`, `handleConfigCommit`, `/sessions/`, `CommitSession`, `p05DriveRESTCommits`, and `RestoreOriginalContent`. Confirmed every REST, gRPC, and gNMI config writer commits through `api.ConfigSessionManager.Commit`, and no external client or internal caller uses `RestoreOriginalContent`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| REST POST /api/v1/config/sessions/{id}/commit | writer | `internal/component/api/rest/server.go` (`handleConfigCommit`, `writeSessionError`) | Read full handler and error mapper; today returns `200`, `403`, or `400` with no `409` | Extended: returns HTTP `409 Conflict` with JSON `status`, 3-part `error`, and masked `conflicts` array when stale overlap occurs; returns `200 OK` on disjoint auto-merge; keeps `403` / `400` for existing errors |
| REST POST /api/v1/config/sessions/{id}/commit | reader | `internal/test/fixture/plugin_fixture_05.go` (`p05DriveRESTCommits`, `test/plugin/concurrent-config-commit.ci`), `docs/guide/api.md` ("Concurrent commits") | `git grep` found `p05DriveRESTCommits` as the sole in-repo test driving concurrent REST commits, plus `docs/guide/api.md` documenting commit behavior | Updated: `p05DriveRESTCommits` edits disjoint paths (`bgp.router-id` and `bgp.peer.peer1.description`) to keep proving wait-its-turn queueing; new `.ci` test proves disjoint auto-merge and 409 conflict refusal; `docs/guide/api.md` updated to document delta merge and HTTP 409 conflict response |
| gRPC ZeConfigService/CommitSession | writer | `internal/component/api/grpc/server.go` (`CommitSession`, `sessionStatusError`) | Read full handler and error mapper; today returns `PermissionDenied` or `InvalidArgument` | Extended: maps `*api.ConfigConflictError` to `codes.Aborted` with 3-part `opererr` naming conflicting paths and `DiscardSession`/`GetRunningConfig`/`EnterSession` fix |
| gRPC ZeConfigService/CommitSession | reader | `internal/component/api/grpc/server_test.go` (`TestCommitSession*`) and `docs/guide/api.md` | `git grep` found unit tests in `internal/component/api/grpc/server_test.go` and API guide docs | Preserved + extended: existing non-conflicting commit tests pass unchanged; new unit test asserts `codes.Aborted` and 3-part fix on stale overlap |
| gNMI Set | writer | `internal/component/gnmi/set.go` (`Server.Set`) | Read full `Server.Set`; today maps every `s.sessions.Commit` error to `codes.Aborted` and discards session on error | Extended: detects `*api.ConfigConflictError` in the `commitErr != nil` branch to format the gNMI-specific 3-part `opererr` fix (`Get` and retry `Set`), keeping `codes.Aborted` and session auto-discard |
| gNMI Set | reader | `internal/component/gnmi/set_test.go` and `docs/guide/gnmi.md` | `git grep` found `set_test.go` tests and `docs/guide/gnmi.md` | Preserved + extended: existing gNMI `Set` tests pass unchanged; new unit test asserts `codes.Aborted` on stale conflict and auto-merge on disjoint concurrent edit; `docs/guide/gnmi.md` updated with conflict semantics |

### Integration Points
- `internal/component/cli` (`Editor`) - in-memory delta tracking, stale-conflict detection, delta replay onto latest committed tree, validation-on-merged-candidate, candidate staging, and `ClearCandidate`
- `internal/component/cli/contract` (`ConflictError`) - new error type wrapping existing `[]contract.Conflict`
- `internal/component/api` (`ConfigSessionManager`, `ConfigEditor`, `ConfigConflictError`) - delta-tracking session initialization, serialized validation + delta commit, reload-failure candidate cleanup, and typed conflict error
- `internal/component/api/rest` (`writeSessionError`) - HTTP `409 Conflict` response with structured masked conflict list
- `internal/component/api/grpc` (`sessionStatusError`) - gRPC `codes.Aborted` status with 3-part `opererr`
- `internal/component/gnmi` (`Server.Set`) - gNMI `codes.Aborted` status with 3-part `opererr`

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | REST, gRPC, and gNMI all flow through `api.ConfigSessionManager.Commit` → `confirm.WriteOutside` → `cli.Editor.StageDeltaCandidate` / `CommitDelta` → `config/storage` → `onCommit()` reload, with zero direct storage writes in API or gNMI |
| No unintended coupling (components stay isolated) | Yes | `internal/component/api` imports only the stdlib-only leaf `internal/component/cli/contract` (already imported by `internal/component/config/confirm`); `api` still does not import `cli`, and `cmd/ze/hub` remains the sole composition root wiring `*cli.Editor` into `api.NewConfigSessionManager` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `cli.Editor`'s existing `config.MetaTree`, `structuralOpConflicts`, `memberOpConflicts`, `entryStaleConflicts`, `applyCommitEntries`, `applyStructuralOpsAroundEntries`, `RejectMaskedSecretLeaves`, `applyPasswordHashing`, `config.DisplayValueAtPath`, `storage.ReadActiveConfigWithGuard`, and `WriteCandidateVersionWithGuard` rather than reimplementing diff/merge in `internal/component/api` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Control-plane config commit path only; touches no BGP wire/packet data path |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | No new commands, views, families, or handlers are registered; extends existing `api.ConfigEditor` contract and `cli.Editor` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched `writeSessionError`, `sessionStatusError`, `Server.Set`, and `ConfigEditor` implementations via `git grep`; only existing transport error mappers gain a typed `errors.As(*ConfigConflictError)` branch, and no command/help/completion/validator table changes |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | All API config writers (REST, gRPC, gNMI) commit exclusively through `api.ConfigSessionManager.Commit` | `git grep` across the repo for `StageCandidate(`, `NewConfigSessionManager(`, and `Save(` (`cmd/ze/hub/api.go`, `cmd/ze/hub/service_gnmi.go`, `internal/component/gnmi/set.go`) | A transport bypassing `ConfigSessionManager` would still overwrite concurrent commits | Confirmed by whole-repo `git grep`: REST (`handleConfigCommit`), gRPC (`CommitSession`), and gNMI (`Server.Set`) are the only API config writers and all use `ConfigSessionManager` | confirmed |
| A-2 | Both REST/gRPC and gNMI daemon wiring construct `ConfigEditor` via `cli.NewEditorWithStorage` | `cmd/ze/hub/api.go` (`buildAPIShared`) and `cmd/ze/hub/service_gnmi.go` (`buildGNMISessionManager`) | Hub wiring would need adapter changes if another `ConfigEditor` implementation existed in production | Confirmed by reading both hub constructors and grepping all `ConfigEditor` implementers (only `*cli.Editor` in production plus test fakes) | confirmed |
| A-3 | `internal/component/cli/contract` is a leaf package with zero component imports and passes `./le arch tier check` when imported by `internal/component/api` | `internal/component/cli/contract/contract.go` imports and existing import from `internal/component/config/confirm` | Would need a narrower error/conflict DTO in `internal/component/api` instead of importing `cli/contract` | Verified `contract.go` imports and ran `./le arch tier check` (exits 0); re-verify after adding the import during Phase 1 | confirmed |
| A-4 | Shared-secret API callers use `aaa.ReservedSharedAPIUsername` (which contains a NUL prefix and fails `cli.ValidateUser`), so API sessions must not create `.change.<user>` files on disk | `internal/component/aaa/reserved.go` (`ReservedSharedAPIUsername`) and `internal/component/cli/editor_session.go` (`ValidateUser`) | On-disk session creation would fail for every shared-secret REST, gRPC, and gNMI caller | Confirmed by reading `reserved.go` and `ValidateUser`; in-memory delta tracking on `*cli.Editor` needs no filesystem username | confirmed |
| A-5 | Updating `p05DriveRESTCommits` in `test/plugin/concurrent-config-commit.ci` to use disjoint paths preserves every property that test was written to prove (wait-its-turn queueing, commit overlap, and 3 history revisions) | `internal/test/fixture/plugin_fixture_05.go` (`p05DriveRESTCommits`) and `test/plugin/concurrent-config-commit.ci` | Changing the test could accidentally weaken queueing coverage if the two commits no longer overlap in flight | Requires independent `ze-test-judge` approval before editing the existing test fixture during implementation | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Subtle edge cases in in-memory delta recording (e.g., setting a leaf twice in one session, setting then deleting a leaf that existed at session open, deleting a container and recreating a child, editing leaf-list members, or editing a newly created list entry) could produce false conflicts or silently drop an edit during replay | Unit tests covering repeated edits, set-then-delete, container delete+recreate, list-entry creation, and leaf-list member add/remove fail | Reuse `cli.Editor`'s exact `meta` and `structuralOps` recording and replay paths (`applyStructuralOpsAroundEntries`, `applyCommitEntries`, `entryStaleConflicts`) rather than inventing a parallel delta representation; cover every mutation sequence in unit tests |
| R-2 | Stale conflict check misses an overlap when one session deletes a container/list entry while another edits a child leaf inside it (or vice versa) | Ancestor/descendant conflict test fails to refuse the overlapping commit | Run both leaf-level stale checks (verifying ancestor existence against `baseTree`) and structural-op stale checks (verifying target/source/parent still match committed state and checking ancestor/descendant overlap) |
| R-3 | Conflict payload leaks a secret leaf's plaintext or bcrypt hash (`ze:sensitive` or `ze:bcrypt`) in `previous-value`, `committed-value`, or `your-value` | Security unit test on a `plaintext-password` / `password` / `secret` leaf sees raw secret text in REST JSON or error string | Pass every conflict value through `config.DisplayValueAtPath` (fail-closed) before populating `contract.Conflict` and formatting `opererr` text |
| R-4 | Validation hook receives the pre-merge `OriginalContent()` instead of the latest committed config, causing diff-based validators to misdiagnose or accept an invalid merged config | Unit test where session A and session B make individually valid disjoint edits whose combination violates a cross-field validation rule | Invoke `validate(latestCommittedContent, mergedCandidateContent)` inside `StageDeltaCandidate` / `CommitDelta` after replaying the delta onto the latest committed tree |
| R-5 | A failed runtime reload (`onCommit` error) leaves a staged candidate pointer behind in storage, polluting the next commit or doctor check | Unit test injecting an `onCommit` error checks storage candidate pointer after `Commit` returns error | Call `editor.ClearCandidate()` inside `ConfigSessionManager.commitSession` whenever `onCommit` returns an error (matching `cli.Editor` and `web.EditorManager`) |
| R-6 | Two API sessions running in a storeless/test environment (`confirm.Window == nil`) race because `confirm.WriteOutside` runs directly without serialization | `go test -race` on concurrent `ConfigSessionManager.Commit` tests flags a data race or lost update | Guard `commitSession` with `m.commitMu` whenever `confirmWindow()` returns nil |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Concurrent CLI/Web/REST/gRPC/gNMI config commits could either silently overwrite each other, falsely reject disjoint edits, leak secret leaf values in conflict responses, or leave dangling staged candidates on reload failure |
| How is it reverted? | Single-commit revert across `internal/component/cli`, `internal/component/api`, and `internal/component/gnmi` (plus docs and tests) |
| Who else touches this path? | Interactive SSH CLI editor, Web config editor, REST config session API, gRPC `ZeConfigService`, gNMI `Set`, confirmed-commit window (`confirm.WriteOutside`), and daemon reload hook |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| REST `POST /api/v1/config/sessions/{id}/commit` (`internal/component/api/rest/server.go`) | → | `api.ConfigSessionManager.Commit` → `cli.Editor.StageDeltaCandidate` / `CommitDelta` → HTTP 409 or 200 merged commit | `TestRESTConfigSessionCommitConflictAndMerge` (`internal/component/api/rest/server_test.go`) and `test/plugin/api-config-session-conflict.ci` |
| gRPC `ZeConfigService/CommitSession` (`internal/component/api/grpc/server.go`) | → | `api.ConfigSessionManager.Commit` → `cli.Editor.StageDeltaCandidate` / `CommitDelta` → `codes.Aborted` or merged commit | `TestGRPCConfigSessionCommitConflictAndMerge` (`internal/component/api/grpc/server_test.go`) |
| gNMI `Server.Set` (`internal/component/gnmi/set.go`) | → | `api.ConfigSessionManager.Commit` → `cli.Editor.StageDeltaCandidate` / `CommitDelta` → `codes.Aborted` + auto-discard or merged commit | `TestGNMISetCommitConflictAndMerge` (`internal/component/gnmi/set_test.go`) |
| Interactive SSH/Web editor (`cli.Editor.CommitSessionCandidate`) vs API commit | → | API delta commit updates committed store → open interactive CLI session detects stale conflict and prompts with diff | `TestCLISessionDetectsStaleConflictAfterAPIDeltaCommit` (`internal/component/cli/editor_delta_test.go`) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Session A and Session B both open from committed revision R1; A edits path P1 and commits (R2); B edits disjoint path P2 and commits via REST, gRPC, or gNMI | B's commit succeeds; resulting committed revision R3 contains BOTH A's change at P1 and B's change at P2, preserving A's commit intact | None |
| AC-2 | Session A and Session B both open from committed revision R1; A edits leaf P1 (from X to Y) and commits (R2); B edits the same leaf P1 (from X to Z) and commits via REST | B's commit is refused with HTTP `409 Conflict`, JSON `status: "error"`, a 3-part `opererr` naming P1 and recovery steps, and `conflicts` array containing one `type: "stale"` item with `path`, `previous-value` (X), `committed-value` (Y), and `your-value` (Z); committed config stays R2; B's REST session stays open | None |
| AC-3 | Same overlapping scenario as AC-2, with B committing over gRPC (`CommitSession`) | B's commit is refused with gRPC `codes.Aborted` and a 3-part `opererr` naming P1 and `DiscardSession`/`GetRunningConfig`/`EnterSession` recovery; committed config stays R2; B's gRPC session stays open | None |
| AC-4 | Same overlapping scenario as AC-2, with B committing via gNMI `Set` (overlapping change committed after `Set` opens its session) | `Set` fails with gRPC `codes.Aborted` and a 3-part `opererr` naming P1 and `Get` + retry `Set` recovery; committed config stays R2; the ephemeral gNMI session is automatically discarded | None |
| AC-5 | Structural overlap: Session A deletes a container or list entry (e.g., `bgp peer peer1`) and commits while Session B edits a leaf inside `peer1` (or Session A edits a leaf inside `peer1` and commits while Session B deletes `peer1`, or both sessions create the same new list entry with differing values) | Second API commit is refused as a stale conflict naming the overlapping path; committed config preserves A's commit | None |
| AC-6 | Mixed interactive + API concurrency: an interactive SSH/Web session edits P1 (uncommitted) while an API session edits P1 and commits; conversely, an abandoned SSH draft holds an uncommitted edit on P1 while an API session commits a change to P1 | (1) When an interactive SSH/Web session has uncommitted edits on P1 and has NOT committed, an API session editing P1 commits cleanly (STALE-only; abandoned drafts never block automation). (2) When the interactive SSH/Web session later runs `commit now`, it detects the stale conflict against the API commit, shows the difference, and asks the operator for confirmation | None |
| AC-7 | Secret leaf overlap: Session A and Session B both change a `ze:sensitive` or `ze:bcrypt` leaf (such as a peer MD5 secret or user password), A commits, then B commits over REST/gRPC/gNMI | B's commit is refused with HTTP 409 / `codes.Aborted`, and every secret value in the `conflicts` payload and error text is masked via `config.DisplayValueAtPath` (never leaking plaintext or bcrypt hashes) | None |
| AC-8 | Validation against merged candidate: Session A commits a valid change to P1; Session B's edit to disjoint P2 was valid against R1 but invalid when combined with A's change at P1 | Validation hook runs inside the commit boundary against `(R2, merged R3)` and refuses B's commit with the existing validation error mapping (HTTP `400 Bad Request` on REST, `codes.InvalidArgument` on gRPC, `codes.Aborted` on gNMI); no candidate is staged and R2 stays intact | None |
| AC-9 | Reload failure cleanup: `onCommit` fails after `StageDeltaCandidate` writes a candidate revision | `ConfigSessionManager` calls `editor.ClearCandidate()`, leaving no dangling staged candidate pointer in storage, keeps the session open, and returns the reload error | None |
| AC-10 | Repeated edits and multi-step mutations within one API session: set leaf twice, set then delete existing leaf, set then delete newly added leaf, add/delete leaf-list members, and no-op session commit | Delta records the true opening `Previous` from `baseTree`, replays cleanly onto an updated committed config with disjoint changes, and commits a no-op session without false conflicts | None |
| AC-11 | Concurrent storeless commits (`confirm.Window == nil`) and shared-secret API user (`aaa.ReservedSharedAPIUsername`) | Concurrent disjoint commits serialize cleanly under `commitMu` with `-race` clean and zero lost updates; shared-secret callers commit without touching `.change.<user>` files | None |
| AC-12 | End-to-end daemon functional tests: concurrent disjoint REST commits both succeed in arrival order with both changes preserved (`concurrent-config-commit.ci`), and overlapping REST commits return HTTP 409 Conflict while disjoint commits auto-merge (`api-config-session-conflict.ci`) | Both functional `.ci` tests pass reliably under `./le test` and repeated load runs | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Two automation scripts open REST config sessions against a running Ze daemon; one updates `bgp.router-id` and commits, then the other updates `bgp.peer.peer1.description` and commits | Both sessions track in-memory deltas in `cli.Editor`, serialize through `confirm.WriteOutside`, auto-merge onto the latest committed config, reload runtime, and persist both changes | `test/plugin/api-config-session-conflict.ci` and `test/plugin/concurrent-config-commit.ci` |
| 2 | An operator commits a change to `bgp.peer.peer1.description` while an automation tool holds an open REST (or gRPC or gNMI) session editing the same leaf | The automation commit detects the stale overlap against latest committed config, refuses with HTTP `409 Conflict` (or gRPC/gNMI `Aborted`) showing the masked previous/committed/your values and recovery instructions, and preserves the operator's commit | `test/plugin/api-config-session-conflict.ci`, `TestRESTConfigSessionCommitConflictAndMerge`, `TestGRPCConfigSessionCommitConflictAndMerge`, `TestGNMISetCommitConflictAndMerge` |
| 3 | An operator opens an SSH config session and edits `bgp.router-id`; before the operator commits, an API automation tool updates `bgp.router-id` and commits; the operator then runs `commit now` | API commit succeeds without being blocked by the uncommitted SSH draft; when the operator runs `commit now`, the SSH editor detects the stale conflict against the API commit, shows the diff, and asks for confirmation | `TestCLISessionDetectsStaleConflictAfterAPIDeltaCommit` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestEditorDeltaDisjointAutoMerge` (`internal/component/cli/editor_delta_test.go`) | AC-1: two editors open from R1, edit disjoint leaves/sections, commit sequentially; R3 contains both changes | |
| `TestEditorDeltaStaleLeafConflict` (`internal/component/cli/editor_delta_test.go`) | AC-2: overlapping leaf edit returns `*contract.ConflictError` with `Type: contract.ConflictStale`, exact `PreviousValue`/`OtherValue`/`MyValue` values, and leaves committed store untouched | |
| `TestEditorDeltaStructuralConflicts` (`internal/component/cli/editor_delta_test.go`) | AC-5: container/list-entry delete vs child leaf edit, child leaf edit vs parent delete, and conflicting new entry creation all report stale conflicts | |
| `TestEditorDeltaSecretMasking` (`internal/component/cli/editor_delta_test.go`) | AC-7: conflicting `ze:sensitive` and `ze:bcrypt` leaves mask `PreviousValue`, `OtherValue`, and `MyValue` via `config.DisplayValueAtPath`; resubmitting a masked placeholder is rejected | |
| `TestEditorDeltaRepeatedMutationsAndLeafLists` (`internal/component/cli/editor_delta_test.go`) | AC-10: multiple sets on same leaf preserve opening `Previous`; set-then-delete on existing vs new leaf; leaf-list member additions/deletions; empty/no-op delta commits cleanly | |
| `TestCLISessionDetectsStaleConflictAfterAPIDeltaCommit` (`internal/component/cli/editor_delta_test.go`) | AC-6: API delta commit succeeds even when an SSH `.change.<user>` draft holds uncommitted edits on the same leaf; SSH `CommitSessionCandidate` then detects the stale conflict | |
| `TestConfigSessionManagerDeltaMergeAndConflict` (`internal/component/api/config_session_test.go`) | AC-1, AC-2, AC-8, AC-9, AC-11: disjoint merge, overlapping `*ConfigConflictError` keeping session open, validation called with `(latestCommitted, mergedCandidate)`, `ClearCandidate` called on `onCommit` error, shared-secret `ReservedSharedAPIUsername`, and `-race` concurrent storeless commits | |
| `TestRESTConfigSessionCommitConflictAndMerge` (`internal/component/api/rest/server_test.go`) | AC-1, AC-2, AC-7: HTTP 200 on disjoint auto-merge; HTTP `409 Conflict` with JSON `status`, 3-part `error`, kebab-case `conflicts` array, masked secrets, and open session after refusal | |
| `TestGRPCConfigSessionCommitConflictAndMerge` (`internal/component/api/grpc/server_test.go`) | AC-1, AC-3: gRPC `CommitSession` succeeds on disjoint auto-merge and returns `codes.Aborted` with 3-part `opererr` on stale conflict while keeping session open | |
| `TestGNMISetCommitConflictAndMerge` (`internal/component/gnmi/set_test.go`) | AC-1, AC-4: gNMI `Set` succeeds on disjoint concurrent change and returns `codes.Aborted` with gNMI recovery fix while discarding the ephemeral session on stale conflict | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| N/A | This spec adds no numeric configuration or RPC input fields | N/A | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `concurrent-config-commit` (updated via `ze-test-judge`) | `test/plugin/concurrent-config-commit.ci` | AC-12: two concurrent REST config sessions editing disjoint paths (`bgp.router-id` and `bgp.peer.peer1.description`) queue in arrival order, both succeed, both changes appear in final running config, and config history records 3 revisions | |
| `api-config-session-conflict` (new) | `test/plugin/api-config-session-conflict.ci` | AC-12: against a live daemon, (1) two open REST sessions editing disjoint paths both commit and preserve both changes; (2) two open REST sessions editing the same leaf cause the first to commit (HTTP 200) and the second to fail with HTTP `409 Conflict` and structured `conflicts` JSON while preserving the first commit and keeping the second session open for discard/refresh | |

## Subsystems changed
- `internal/component/cli` - in-memory delta tracking, stale-conflict detection, merged-candidate replay/validation, and `ClearCandidate` on `Editor`
- `internal/component/api` - delta-based `ConfigEditor` contract, serialized validation and commit with reload-failure cleanup, `ConfigConflictError`, and REST/gRPC conflict error mapping
- `internal/component/gnmi` - gNMI `Set` conflict error mapping to `codes.Aborted` with gNMI recovery guidance

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No new YANG config leaves, containers, or RPCs |
| YANG validation constraints | No | Existing YANG validators run unchanged on the merged candidate |
| YANG custom validators | No | Existing custom validators run unchanged via `validate(latestCommitted, merged)` |
| CLI commands/flags | No | No CLI command names, flags, or grammar change |
| CLI grammar (keyword before value) | No | No CLI grammar change |
| Editor autocomplete | No | No completion paths change |
| Functional test for new RPC/API | Yes | New `test/plugin/api-config-session-conflict.ci` proves disjoint auto-merge and HTTP `409 Conflict` refusal end to end |
| Pipe completeness | No | No operational commands or pipes added |
| Env var registration | No | No new environment variables |
| Doctor check for runtime dependencies | No | No new runtime dependency |
| Doctor code per problem class | No | Conflict refusal is a synchronous caller transaction error, not a persistent daemon health finding |
| Prometheus counters/metrics | No | No new metrics required |
| BGP family surface (new SAFI / capability / attribute) | N-A | Config session commit handling touches no BGP family |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|----------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `docs/guide/api.md` ("Concurrent commits"), `docs/guide/gnmi.md` (Set concurrency/conflict behavior) |
| 2 | Config syntax changed? | No | No config syntax change |
| 3 | CLI command added/changed? | No | No CLI command change |
| 4 | API/RPC added/changed? | Yes | `docs/guide/api.md` (document delta auto-merge and HTTP `409 Conflict` JSON body + gRPC `Aborted`), `docs/architecture/api/architecture.md` (source anchors and `ConfigSessionManager` delta-commit flow) |
| 5 | Plugin added/changed? | No | No plugin added or changed |
| 6 | Has a user guide page? | Yes | `docs/guide/api.md`, `docs/guide/gnmi.md` |
| 7 | Wire format changed? | Yes | REST commit error response adds HTTP `409 Conflict` + `conflicts` array; documented in `docs/guide/api.md` |
| 8 | Plugin SDK/protocol changed? | No | No plugin SDK or IPC wire change |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No RFC requirement changed |
| 10 | Test infrastructure changed? | Yes | `internal/test/fixture/plugin_fixture_05.go` (`p05DriveRESTCommits`) updated for disjoint concurrent paths + new conflict fixture/test |
| 11 | Affects daemon comparison? | No | No daemon comparison table change |
| 12 | Internal architecture changed? | Yes | `docs/architecture/core-design.md` (Section 19: allow `api` → `cli/contract`), `docs/architecture/api/architecture.md` (delta-commit design & source anchors), `internal/component/cli/README.md` and `internal/component/api/README.md` if symbol notes reference `StageCandidate` |
| 13 | Route metadata keys added/changed? | No | No route metadata change |
| 14 | Prometheus counters added/changed? | No | No Prometheus metric change |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No registry entries changed |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Verified via `./le spec citation anchors`: update source anchors in `docs/architecture/api/architecture.md`, `docs/guide/api.md`, `docs/guide/gnmi.md`, and `docs/architecture/config/yang-config-design.md` if any anchored symbol name changes |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/api.md` ("Concurrent commits") currently describes same-leaf last-writer-wins; update to delta auto-merge + HTTP 409 conflict example |

## Design presentation

### What changes

API config sessions (REST, gRPC, and gNMI) stop writing their whole candidate snapshot over the running configuration. Instead, each API session records only the changes it makes relative to the configuration that was committed when the session opened (each edited leaf's opening value and replacement or deletion, plus any structural operations such as creating or deleting a container or list entry).

When an API session commits:
- Ze reloads the latest committed configuration inside the commit lock.
- If nothing committed since the session opened overlaps with any key or section the session edited, Ze replays the session's changes onto the latest committed configuration, validates the merged result, and applies it. Both sessions' work survives.
- If another commit changed or removed a key or section the session also edited, Ze refuses the automation commit without overwriting anything, reporting each conflicting path along with the value at session start, the current committed value, and the session's requested value (with secrets masked).
- Interactive UIs (SSH and Web) keep their existing behavior: when an API commit changes a key an interactive operator also edited, the interactive UI shows the diff at `commit now` and asks the operator for confirmation. Uncommitted interactive drafts never block automation commits.

This change also fixes three latent defects on the same commit path:
1. Validation now runs inside the commit lock against the actual merged candidate and latest committed configuration (previously it validated outside the lock against the session's stale opening copy).
2. If runtime reload fails after staging a candidate revision, the staged candidate pointer is now cleared cleanly.
3. Storeless/in-memory API sessions now serialize commits even when no confirmed-commit window is installed.

### Before and after

**Scenario 1 — Two concurrent edits to different sections (disjoint):**
- **Before:** Session A (SSH or REST) changes `bgp.router-id` from `10.0.0.1` to `10.0.0.2` and commits. Session B (REST, opened before A committed) changes `bgp.peer.peer1.description` to `"transit"` and commits. Session B writes its full snapshot and silently resets `bgp.router-id` back to `10.0.0.1`.
- **After:** Session B's delta (`bgp.peer.peer1.description = "transit"`) does not overlap `bgp.router-id`. Ze merges Session B's delta onto A's committed config, validates the combined config, and returns HTTP `200 OK`. Both `bgp.router-id = 10.0.0.2` and `bgp.peer.peer1.description = "transit"` are present in the running configuration.

**Scenario 2 — Two concurrent edits to the same key (overlapping):**
- **Before:** Session A changes `bgp.peer.peer1.description` from `"old"` to `"from-a"` and commits. Session B (opened before A committed) changes `bgp.peer.peer1.description` to `"from-b"` and commits over REST. Session B silently overwrites `"from-a"` with `"from-b"` and returns HTTP `200 OK`.
- **After:**
  - **REST:** returns HTTP `409 Conflict` with a JSON body containing `"status": "error"`, a 3-part operator error explaining that the configuration changed since the session started and how to discard/refresh, and a `"conflicts"` array with `{"path": "bgp peer peer1 description", "type": "stale", "previous-value": "old", "committed-value": "from-a", "your-value": "from-b"}` (secret leaves masked). Session B stays open so the caller can inspect or discard it; `"from-a"` stays committed.
  - **gRPC:** returns `codes.Aborted` with the 3-part operator error naming the conflicting path and `DiscardSession`/`GetRunningConfig`/`EnterSession` recovery.
  - **gNMI:** returns `codes.Aborted` with a 3-part operator error naming the conflicting path and `Get` + retry `Set` recovery, and automatically discards its ephemeral session.
  - **SSH / Web UI:** when an operator had edited the same key before an API commit landed, `commit now` continues to display the difference and ask the operator for confirmation before applying.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Whole-snapshot commit with an `If-Match` / `ETag` version check | Refuses every concurrent edit even on completely unrelated sections, forcing automation retries unnecessarily; Thomas ruled that Ze must commit the delta and merge non-overlapping changes automatically |
| Reusing on-disk `.change.<user>` files directly for API sessions | Shared-secret API callers use the reserved internal username that is invalid in change-file paths; 1-second RFC3339 session IDs collide under same-second API calls; LIVE-draft checks would deadlock concurrent API sessions or stall automation on abandoned SSH drafts; crash/timeout could orphan change files |
| Adding an automation `force` flag on REST/gRPC/gNMI commits | Thomas ruled that interactive UIs show the diff and ask for confirmation while automation tools refuse the change and refresh from the current configuration |
| Building a separate diff/merge engine inside `internal/component/api` | Duplicates `cli.Editor`'s YANG-aware structural-op replay, leaf-list merge, secret masking, and password hashing, risking divergence between CLI/Web and API |

### Documents departed from

| Document | Section | Before | After | Why |
|----------|---------|--------|-------|-----|
| `docs/architecture/core-design.md` | 19. Component Boundaries | `api` allowed imports: `aaa, audit, command, config, config/confirm, config/loginservice, config/yang, plugin` (omitting `cli/contract`) | `api` allowed imports: `aaa, audit, cli/contract, command, config, config/confirm, config/loginservice, config/yang, plugin` | `cli/contract` is a stdlib-only leaf package with zero component imports (already imported by `config/confirm`). Allowing `api` to import `cli/contract` lets API conflict responses reuse the shared `contract.Conflict` type directly without duplicating conflict structs or coupling `api` to `cli`. |

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Whole-snapshot CAS vs delta-based merge with overlap refusal | (a) Commit delta, auto-merge disjoint sections, refuse overlapping automation commits (UI prompts with diff); (b) Whole-snapshot ETag CAS | Approved by Thomas on 2026-12-14: option (a) ("The solution is never to commit the configuration but commit the change to the configuraiton. if no section overlap (no same key/section edit) then the change can be applied, if there is overlap, then the ui should ask for confirmation after showing the difference. for automation tool, the tool should refuse the change explaining that the configuration change since the start of the edit.") |
| C-2 | Automation overlap scope (STALE committed overlaps only vs LIVE uncommitted drafts too) | (a) STALE committed overlaps only, no automation force flag; (b) Block automation on uncommitted SSH/Web drafts too | Approved by Thomas on 2026-12-14: option (a) (confirmed checking each recorded leaf/section's opening value against the latest committed configuration, with no automation force flag) |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- Update `docs/architecture/core-design.md` Section 19 (`api` allowed import of `cli/contract`); add `EnableDeltaTracking()`, `StageDeltaCandidate(stamp, validate)`, `CommitDelta(validate)`, and `ClearCandidate()` to `cli.Editor` (initially stubbed/wired); update `api.ConfigEditor` interface, add `api.ConfigConflictError`, remove unused `RestoreOriginalContent`, wire `ConfigSessionManager.Enter`/`Commit` through the new methods and `commitMu` fallback, and add typed `*api.ConfigConflictError` branches in REST (`409 Conflict`), gRPC (`codes.Aborted`), and gNMI (`codes.Aborted`). Verify compilation across `internal/component/cli`, `internal/component/api/...`, `internal/component/gnmi`, and `cmd/ze/hub`, and verify `./le arch tier check`.
2. **Phase: CLI Editor In-Memory Delta Tracking & Merge** -- Implement in-memory delta tracking in `internal/component/cli` (`editor_delta.go` plus hooks in `editor_draft.go` / `editor_commands.go`) reusing `config.MetaTree`, `structuralOps`, `entryStaleConflicts`, `applyStructuralOpsAroundEntries`, `applyCommitEntries`, `RejectMaskedSecretLeaves`, `applyPasswordHashing`, `config.DisplayValueAtPath`, and `WriteCandidateVersionWithGuard`. Write and pass unit tests in `internal/component/cli/editor_delta_test.go` covering AC-1, AC-2, AC-5, AC-6, AC-7, AC-10.
3. **Phase: API Session Manager, REST, gRPC, and gNMI Integration** -- Complete `ConfigSessionManager` commit serialization, validation-on-merged-candidate, reload-failure `ClearCandidate()`, and 3-part `opererr` + masked JSON/status formatting across `internal/component/api`, `internal/component/api/rest`, `internal/component/api/grpc`, and `internal/component/gnmi`. Write and pass unit tests covering AC-1 through AC-11 (including `-race`).
4. **Phase: Functional Tests & Documentation** -- Get independent `ze-test-judge` approval before updating `p05DriveRESTCommits` (`internal/test/fixture/plugin_fixture_05.go` / `test/plugin/concurrent-config-commit.ci`) to edit disjoint paths; draft, prove under load, and promote `test/plugin/api-config-session-conflict.ci` following `/ze-test`; update `docs/guide/api.md`, `docs/guide/gnmi.md`, `docs/architecture/api/architecture.md`, and any affected doc source anchors; run scoped unit and functional tests directly in the main checkout.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | All 12 ACs proven by unit and functional tests across CLI, API, REST, gRPC, and gNMI |
| Secret redaction | `ze:sensitive` and `ze:bcrypt` values masked fail-closed in every conflict JSON field and `opererr` text; resubmitted masked placeholders rejected |
| Merge fidelity | Leaf sets, repeated sets, set-then-delete, container/list-entry creation/deletion, ancestor/descendant conflicts, and leaf-list member edits all behave identically to interactive delta replay |
| Commit serialization & cleanup | Validation runs inside `confirm.WriteOutside` (or `commitMu`) on the merged candidate; `onCommit` failure clears staged candidate; REST/gRPC session stays open on refusal while gNMI discards its ephemeral session |
| No leftover dead code | `RestoreOriginalContent` removed from `ConfigEditor` and fakes; no unused snapshot-commit fallback left on API sessions |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `cli.Editor` in-memory delta tracking & merge (`StageDeltaCandidate`, `CommitDelta`, `ClearCandidate`) | `go test -race ./internal/component/cli/...` |
| `api.ConfigSessionManager` + REST 409 + gRPC `Aborted` | `go test -race ./internal/component/api/...` |
| gNMI `Set` `Aborted` conflict handling | `go test -race ./internal/component/gnmi/...` |
| Component boundary check | `./le arch tier check` |
| End-to-end functional tests | `./le test bgp plugin concurrent-config-commit` and `./le test bgp plugin api-config-session-conflict` |
| Documentation & anchor consistency | `./le doc consistency` and `./le spec citation anchors` |

### Security Review Checklist
| Check | What to look for |
|-------|------------------|
| Cross-user isolation | Conflict responses expose only the committed value at the conflicting path (which any authorized config editor can already read via running config) and the caller's own uncommitted value; never expose another user's private uncommitted draft |
| Secret masking | Every `previous-value`, `committed-value`, and `your-value` in `contract.Conflict`, REST JSON, and `opererr` text passes through `config.DisplayValueAtPath` (fail-closed) |
| Masked placeholder rejection | Merged candidate passes through `RejectMaskedSecretLeaves` before validation and staging so a caller cannot commit `SECRET-DATA` or `<redacted>` onto a secret leaf |
| Shared-secret identity safety | Shared-secret REST, gRPC, and gNMI callers (`aaa.ReservedSharedAPIUsername`) never write filenames derived from the username |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- Keeping API deltas in memory on `*cli.Editor` while reusing `cli.Editor`'s exact stale-conflict and replay engine gives one merge semantics across SSH, Web, REST, gRPC, and gNMI without inheriting filesystem session-ID or reserved-username limitations.
- Checking STALE overlaps against committed configuration (and never LIVE uncommitted interactive drafts) prevents both API-vs-API deadlocks and automation outages caused by an operator walking away from an open SSH terminal, while still protecting the operator via SSH/Web's existing stale-conflict confirmation prompt.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Commit per-session delta against opening configuration instead of whole candidate snapshot | Whole-snapshot `If-Match`/`ETag` CAS; last-writer-wins | Disjoint concurrent edits auto-merge safely while overlapping edits are caught and refused without silent data loss (Thomas, 2026-12-14) |
| In-memory delta tracking on `*cli.Editor` reusing `MetaTree` and `structuralOps` | On-disk `.change.<user>` files; separate diff/merge engine in `internal/component/api` | Avoids `ReservedSharedAPIUsername` and 1-second session-ID collisions, leaves zero orphan files on crash/timeout, and avoids duplicating YANG-aware merge/masking/hashing logic |
| STALE committed overlaps only for automation; no automation `force` flag | Checking LIVE uncommitted drafts; adding `?force=true` on REST | Prevents abandoned SSH drafts from blocking automation and keeps explicit diff confirmation exclusively in interactive UIs (Thomas, 2026-12-14) |
| REST HTTP `409 Conflict` with masked `conflicts` JSON; gRPC and gNMI `codes.Aborted`; REST/gRPC session stays open while gNMI auto-discards | HTTP 412 Precondition Failed; auto-closing REST/gRPC session on conflict | Matches RFC 9110 conflict semantics, preserves existing REST/gRPC retry/inspect session model, and matches gNMI's existing `Aborted` + single-RPC transaction model |
| Validate merged candidate inside commit serialization boundary (`confirm.WriteOutside` or `commitMu`) and call `ClearCandidate()` on `onCommit` failure | Validating pre-merge outside the lock; leaving staged candidate for next reload | Eliminates TOCTOU validation gaps between merge and commit, prevents storeless commit races, and matches CLI/Web candidate cleanup |

## Known Limitations
- Multi-step interactive conflict resolution (showing a diff and force-applying over a stale committed change) stays exclusive to interactive UIs (SSH and Web); automation clients resolve a 409 / `Aborted` conflict by discarding their session, reading the latest running configuration, and re-applying their intended change.
- In-memory API session deltas are scoped to the live daemon process and do not survive a daemon restart (consistent with existing `ConfigSessionManager` session lifetime).

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Targeted tests pass, run in the main checkout by the main thread
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N/A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/fixes/spec-api-config-session-commit-conflicts.md` only
