# Spec: fleet-5 -- Staged Rollout

| Field | Value |
|-------|-------|
| Status | ready |
| Priority | P3 |
| Subsystem | fleet |
| Release reason | Adds a capability absent from the supported release; existing supported behavior and its obligations remain required. |
| Depends | plan/post-release/features/spec-fleet-2-config-templates.md (its packages 4 to 9, as numbered on 2026-12-27: model, catalogue and resolver, versions, reload, divergence and doctor, commands. Also its packages 14 and 15: the answer for a device that the hub has no configuration for, which keeps the session of that device open, and a first start that waits. Packages 2 and 6 here need none of it), spec-fleet-4-inventory-health (closed 2026-11-26; documented in `docs/architecture/fleet-config.md`, "Inventory and health reporting"). Package 13 alone also needs spec-fleet-ui-2-estate-tree-and-device-tables (closed 2026-12-29; documented in `docs/architecture/fleet-interface.md` and `docs/guide/fleet-interface.md`), which creates the registration slot of the web part |
| Phase | 5/10 of plan/post-release/features/spec-fleet-0-umbrella.md |
| Updated | 2026-12-27 |

## Post-Compaction Recovery

**Re-read these after context compaction:**
1. This spec file (you're reading it now)
2. `ai/rules/planning.md` -- workflow rules
3. `docs/architecture/fleet-config.md` -- fetch, notice, ACK, hold, hash chain, device registry, "Inventory and health reporting"
4. `plan/post-release/features/spec-fleet-2-config-templates.md` -- the resolver, the catalogue, "One device that cannot be rendered" and "Reload and concurrent changes"
5. `internal/component/managed/hub/managed.go` and `internal/component/managed/hub/managed_serve.go` -- `ManagedConfigService`, `ManagedServer`
6. `plan/post-release/features/spec-fleet-0-umbrella.md` -- umbrella design decisions

## Task

Add staged rollout capability: push config changes to a percentage of devices in a group,
monitor ACK results, and automatically pause if the failure rate exceeds a threshold. The
operator can then inspect, resume, or abort the rollout.

Without it, a changed template is notified to all connected devices of a group at once. For a
group of 100 devices, a bad config breaks all 100 at once. Staged rollout limits blast
radius by releasing the change to devices in batches.

This spec depends on config templates (fleet-2, for group targeting) and health reporting
(fleet-4, for rollout health gates). The rollout also supplies the dispatcher-backed `RolloutPart` defined in fleet-ui-2. Fleet-ui-6 renders its results and controls. Fetch, change and ACK retain their public methods. Health-gated rollouts use the optional post-ACK correlation described below. The hub controls
which devices get notified and when.

The unit that a stage sends is what fleet-2's resolver answers for the device. A device whose configuration cannot be rendered counts as failed, never as done.

### Key Design Decisions (from umbrella)

| Decision | Detail |
|----------|--------|
| Hub-side orchestration | Hub controls notification order and timing. The optional post-ACK health proof adds fields to existing replies and reports. |
| State machine | Persist pending, rolling, paused, complete, failed and aborted in ZeFS. Aborted identifies an operator stopping a rollout, as the fleet page's `RolloutStateAborted` does. Failed means the hub itself cannot go on. |
| Failure threshold | Configurable (default 10%). When more than N% of a batch fails, the rollout pauses |
| Batch size | Percentage-based (e.g., 10% of group). Minimum 1 device per batch |
| Health gate | Optional: require a fresh healthy observation for each admitted target after its successful ACK of the exact named target version. A held, failed, stale or mismatched ACK cannot satisfy the gate. |
| Manual control | Operator can pause, resume, abort, or force-complete a rollout |
| Connected-only targeting | A rollout targets connected members because each batch needs observed results. The hub may still author configuration for declared clients while they are offline. They fetch their desired configuration on reconnect, subject to the local-edit hold. See the 2026-11-19 ruling in `plan/post-release/features/spec-fleet-0-umbrella.md`. |

### Decisions of this design

| Decision | Detail |
|----------|--------|
| Which groups are staged | A group with a `rollout` block. A template change to such a group is delivered by a rollout only. A group without the block behaves exactly as fleet-2 states |
| What holds a device back | An admission record per member: the bytes and version the hub serves it. The fetch, the notice, the chain, the registry, divergence and doctor all read through it |
| What a rollout sends | A version set, prepared once: for each member the exact bytes the resolver answered, or the reason it gave none. The set never changes afterwards |
| What a member with no admission record gets | The group's released text, rendered for it. Released text is the template text the group last completed a rollout of, or had when it came under staging. With none, the member waits for a rollout. The template's present text never reaches it any other way |
| What proves that a device runs a version | The device's own last word: an ACK that is ok, or a fetch answered `current`. The version the hub serves proves nothing about the device |
| What an operator stopped stays stopped | An aborted, failed or forced rollout turns automatic start off for its group. This is stored. It ends when a rollout of the group starts, or when the template's text or the group's choice of template changes. Where a group waits, the listing, doctor and the web page say so |
| What a revert or a start of the hub puts under staging does not start by itself | The hub then writes a new group record and cannot know whether an operator had stopped the change that waits. So that record holds automatic start off, as a stop does, until an operator starts a rollout of the group or the template changes. An ordinary commit that stages the group is the operator's own word and holds nothing off |
| What a reload in progress does to rollouts | From the start of its preparation until it is published or refused, the hub releases no member and starts no rollout. So what the preparation decided is still true when it is published |
| How a device waits with nothing to serve it | By fleet-2's answer for a device that the hub has no configuration for. fleet-2 owns that answer and what the device does with it. This design adds one reason to it: waiting for a rollout |
| What the web page shows | Each waiting group, with its reason and the command that starts it. It is never visible on the command line only |
| What a start that refuses a template or a group reference does | It ends no staging: it removes no stored record because of the refusal, and fails no rollout |
| Direct configuration | Outside rollout control. A write of `client-<name>.conf` is delivered at once, as today |
| What a confirm window of the hub does to rollouts | None starts while the window is open. One that runs goes on. The revert at the end of the window is never refused by a rollout rule |
| Rollback | The operator commits the earlier template and runs a rollout of it, with a batch of 100 percent when speed matters. There is no separate mechanism, as the umbrella says |

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/fleet-config.md` -- config-changed notification flow, ACK kinds, hold, health reports
  -> Constraint: the notice carries a version and the device then fetches, so the version served at fetch must be the admitted one
- [ ] `docs/architecture/api/commands.md` and `docs/architecture/cli/root-namespace-grammar.md` -- the pipe rulings and rule R10
  -> Constraint: a `show` command takes no selector in its path; a `request` action may take one after the action
- [ ] `docs/architecture/zefs-format.md` -- the key registry and private keys
- [ ] `plan/post-release/features/spec-fleet-2-config-templates.md` -- resolver, catalogue, reload steps, per-device problem
  -> Constraint: the function installed as `ReadConfig` is the one place that decides served bytes

### Source Files
- [ ] `internal/component/managed/hub/managed_serve.go` -- `NotifyConfigChanged`, `takePending`, `pushConfigChanged`, `handleConfigAck`, `observeClientConfigWrite`
  -> Decision: release each batch to the existing notice workers
- [ ] `internal/component/managed/hub/fleet_report.go` -- `managedHealthMinInterval`, `handleHealthReportPayload`
  -> Constraint: a health report within one minute of the last one is refused before it is decoded

**Key insights:**
- The notification worker reads the client's current configuration when it builds the notice. Batch admission therefore governs which version a device can fetch as well as when it gets notified.
- Each acknowledgement names the offered version when the device can identify it. A held local edit returns `ok=false` and `holding=true`.
- A fetch that is answered `current` is followed by no ACK, so it is itself the proof that the device runs that version
- The version the hub serves and the version the device runs are two facts. A device admitted while it is away, or one that refused, is served one version and runs another
- `takePending` ranges over a map that every push of the hub shares, so the notices of one batch have no order
- Rollout state must survive hub restart (persist in ZeFS)

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/managed/hub/managed.go` -- `HandleConfigFetch`, `BuildConfigChanged` and `ExpectedChainHash` each call the one `readConfig` function; no batching or sequencing
  -> Constraint: rollout wraps the reader and the existing notice, and replaces neither
- [ ] `pkg/fleet/envelope.go` -- `ConfigAck` has `OK`, `Error`, `Holding`, `RejectKind`; `ManagedReply` has `ChainHash` alone and `DecodeManagedReply` ignores a field it does not know
  -> Decision: rollout tracks per-device ack results for pass/fail counting; the health challenge is an optional field of `ManagedReply`
- [ ] `pkg/fleet/report.go` -- `DecodeHealthReport` refuses an unknown field
  -> Constraint: a client may send the two gate fields only to a hub that sent it a challenge
- [ ] `internal/component/managed/client.go` -- `runPingLoop` reads a ping reply every 30 seconds; `handleConfigChangedRequestWithDrift` always fetches; `runConnection` waits 1 to 60 seconds between two attempts, and starts again at 1 second after each successful authentication
  -> Constraint: after a hub restart a device can take 60 seconds and more to come back. On 2026-12-27 a device whose fetch the hub refuses ends its connection and comes back about every second. fleet-2 replaces that with an answer that keeps the session, and this design relies on it
- [ ] `internal/component/managed/report.go` -- `FleetHealthInterval` is a constant of 5 minutes, and `collectFleetHealth` runs the health checks at that moment
- [ ] `internal/component/managed/hub/managed_registry.go` -- the current authenticated connection of each device; `recordHealthReport`; `ManagedDeviceRecord`, whose `DeviceVersion` is what the device named in its last fetch, before the answer to it
  -> Decision: use fleet-1 for live connection state and fleet-2 for group membership.
  -> Constraint: no field says today which version a device last confirmed, and the times of its last fetch and last ACK must not be compared to guess it
- [ ] `internal/component/managed/hub/managed_registry_versions.go` -- `MarkManagedConfigChanged` and the version cache keyed on the client generation
- [ ] `internal/component/managed/hub/managed_apply.go` -- `ManagedListenerPlan`, `ApplyManagedListeners`
- [ ] `cmd/ze/hub/managed_server.go` -- `startManagedServerWithSourceAccess` installs `ReadConfig`; `prepareManagedReload` builds the plan
- [ ] `internal/component/managed/cmd_divergence.go`, `internal/component/managed/cmd_divergence_show.go`, `internal/component/managed/doctor.go` -- the readers of a served version outside the managed service
- [ ] `internal/component/config/confirm/confirm.go` and `cmd/ze/hub/confirm_window.go` -- `Window.Trial` is set before a commit on trial applies; `announcingRecorder` sends `trial-ended`; `recoverConfirmWindow` puts the earlier configuration back at a start
- [ ] `cmd/ze/hub/main_reload.go` -- `runReloadContext` carries the cause of a reload in its context and calls `prepareManagedReload` without it
  -> Constraint: today the managed hub cannot tell a revert from a commit, so the cause has to be handed to its plan
- [ ] `internal/component/config/storage/cli/data_rpc.go` -- `handleDataKeyDelete` and `handleDataKeyUpdate` refuse the audit keys through `zefs.IsFleetAuditProtectedKey`
- [ ] `internal/component/web/fleetui/source_config.go`, `internal/component/web/fleetui/state.go` -- `RolloutsMax` 128, `RolloutBatchesMax` 100; `RolloutResult` knows waiting, applied and rejected only
- [ ] `internal/component/web/fleetui/handler_rollouts.go`, `internal/component/web/fleetui/summary.go`, `internal/component/web/fleetui/handler_dashboard_cards.go` -- `rolloutsTable` links each row by the rollout's name; `dashboardAttentionCard` counts paused rollouts for the estate only
  -> Constraint: a group that waits has no rollout and so no name to link; it needs its own read and its own rows

The resolver of fleet-2 is not in the tree on 2026-12-27. fleet-2's Files to Create names the file that will hold it.

**Behavior to preserve:**
- Direct config-changed (non-rollout) still works for immediate pushes
- Ordinary ACKs still update the managed registry and doctor. Gated targets require the additional health confirmation described below.
- Older devices continue to use the same fetch, change and ACK methods.
- A group without a `rollout` block, a device in no group and a direct configuration behave as fleet-2 states

**Behavior to change:**
- A template change reaches a member of a staged group only through a rollout
- Operator initiates rollout via CLI: `request fleet rollout start group <g> target <version-set> batch-percent <n> failure-threshold <n>`
- Rollout state machine tracks progress, pauses on failure
- `show fleet rollout` shows active/recent rollouts with per-device status

## Existing Mechanisms

| Mechanism | Source | Use in this design |
|-----------|--------|--------------------|
| Config fetch and notification | `internal/component/managed/hub/managed.go`, `HandleConfigFetch`, `BuildConfigChanged`, `ExpectedChainHash` | All ask the one installed reader. The admission reader is put in front of it, so all serve the admitted version, including after reconnect. |
| Resolver and catalogue | fleet-2's `managed_template.go` | Answers what the template gives a member now. A rollout set is a copy of those answers. Group membership and the `rollout` settings come from the same catalogue. |
| Per-device notice | `internal/component/managed/hub/managed_serve.go`, `NotifyConfigChanged`, `takePending`, `pushConfigChanged` | A batch release schedules one existing notice per member. Four workers and the 10-second limit of a push stay. |
| Direct file writes | `internal/component/managed/hub/managed_serve.go`, `observeClientConfigWrite` | Keeps its immediate delivery. It also drops that device's admission record. |
| Result of an offer | `pkg/fleet/envelope.go`, `ConfigAck`; `internal/component/managed/hub/managed_serve.go`, `handleConfigAck`, `checkActiveSession`; `internal/component/managed/client.go`, `holdFetched` | Count the result of the active authenticated session for the offered version, and keep a refusal apart from a local edit. |
| Declared clients and connections | `internal/component/managed/hub/managed_registry.go`, `ManagedRegistrySnapshot` | Freeze the connected members at start. Device health, hold, doctor and ACK bookkeeping go on independently of a rollout. `ManagedDeviceRecord` gains one durable field, the confirmed version. |
| Version cache | `internal/component/managed/hub/managed_registry_versions.go`, `MarkManagedConfigChanged` | A release raises the generation of each released member. |
| Reload plan | `internal/component/managed/hub/managed_apply.go`, `ManagedListenerPlan`, `ApplyManagedListeners`; `cmd/ze/hub/managed_server.go`, `prepareManagedReload` | The plan compares served versions, and refuses a candidate that does not stage a group whose rollout is unfinished. |
| Divergence, revert, doctor | `internal/component/managed/cmd_divergence.go`, `revertHeldLocked`; `internal/component/managed/cmd_divergence_show.go`, `readServedConfig`; `internal/component/managed/doctor.go`, `hubVersionOf` | Read through the admission reader, on a running and on a stopped hub. |
| Durable state | `pkg/zefs/keys.go`; the store handle of `ManagedServerConfig.Store` | Five private key families with a size bound each. Admission is durable before a fetch or a notice can use it. |
| Protection of a running hub's keys | `internal/component/config/storage/cli/data_rpc.go`, `pkg/zefs/keys.go` (`IsFleetAuditProtectedKey`) | The same refusal covers the rollout keys. |
| Post-ACK health | `internal/component/managed/client.go`, `internal/component/managed/report.go`, `pkg/fleet` | The client reads an optional challenge from a ping reply and collects again. No release number, clock comparison or cached latest health stands in for that. |
| Device visibility and permission | `internal/component/managed/hub/fleet_visibility.go`, `ResolveFleetDeviceScope`; `internal/component/cli/config_permission.go`, `ConfigPermission` | Reads are filtered by the device scope. Actions also need the right to change each member's configuration. |
| Command declaration | `internal/component/managed/register.go`, `internal/component/managed/limit_keys.go`, `internal/component/managed/yang/ze-managed-cmd.yang` | One declaration per command for CLI, SSH, web command line, MCP, REST and gRPC. |
| Audit and doctor | `internal/component/managed/hub/audit.go`, `ManagedAuditStore`, `auditEntryAuthorized`; `internal/core/audit`; `internal/component/managed/hub/doctor_codes.go` | New entry types, action names and codes in the existing tables. |
| Public rollout states | `internal/component/web/fleetui/source_config.go`, `RolloutState`, `RolloutDetail` | The command answers map to these types. The page keeps its bounds of 128 rollouts and 100 batches, and gains the waiting groups. |
| Confirm window of the hub | `internal/component/config/confirm/confirm.go`, `Window`; `cmd/ze/hub/confirm_window.go`, `announcingRecorder`; `internal/component/iface/window_end.go` | Read whether a window is open, and learn its end from the event that exists, by the comparison of numbers that the interface component uses. |
| Cause of a reload | `internal/component/config/transaction/reload_origin.go`, `ReloadOriginFrom`; `cmd/ze/hub/listener_follow.go` | Tell a revert from a commit. |
| Answer for a device with no configuration | fleet-2, which owns the answer, its reason codes, the open session and the reconnect delay | The admission reader gives one more reason: waiting for a rollout. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "A command is declared once and reaches every interface." | agrees | The managed component declares the seven rollout commands once. The web part dispatches them. |
| `docs/architecture/fleet-config.md` | Config Storage (Hub Side) | the // Design: page of internal/component/managed/hub/managed.go | "The hub may write the configuration of a declared client at any time, and a client that is away fetches it when it connects." | agrees | A direct configuration keeps this rule whole. In a staged group the hub's template can change at any time too, and a client that is away fetches the version admitted for it when it connects. |
| `docs/architecture/api/commands.md` | Transport Request Metadata | anchored to internal/component/managed/register.go | "Caller identity is injected only by trusted transport wiring." | agrees | The actor and the device scope come from the command context. Group and rollout names prove nothing about the caller. |
| `docs/architecture/cli/error-surface.md` | The operator error | anchored to internal/component/plugin/types.go | "A refusal an operator reads is an `opererr.Error`" | agrees | Each refusal names the problem, the reason and the fix, and never quotes configuration text. |
| `docs/architecture/config/transaction-protocol.md` | 1. Design Principles | anchored to internal/component/plugin/types.go | "The hub promotes a candidate after runtime reload succeeds." | agrees | The rollout settings travel in the catalogue and are published with it, after acceptance. |
| `ai/rules/repo-maintenance.md` | Directives | the // Design: page of internal/component/managed/register.go | "Update canonical discovery sources in the same change" | agrees | Each package updates the pages it makes wrong. Package 14 updates the feature entry. |
| `docs/architecture/doctor-and-health-checks.md` | The runtime phase: checks only the daemon runs | anchored to internal/component/managed/doctor.go | "through the same `diagnostic.RegisterDoctorCheck` every other check uses" | agrees | Two checks, both registered that way, report three codes. One reads the stored rollout and group records, so it works on a stopped hub. The other is in the runtime phase, because a change that could not be saved is known to the running worker alone. |
| `docs/architecture/zefs-format.md` | Key Registry | the // Design: page of pkg/zefs/keys.go | "All known key patterns are registered in `pkg/zefs/keys.go` via `MustRegister()`" | agrees | The five families are registered there, private and with a size bound each. |
| `docs/architecture/storage-backends.md` | Durable publication | anchored to pkg/zefs/keys.go | "Sync failures are returned to the caller." | agrees | A write that fails admits no device to a new version and advances no batch. The rollout pauses and names the storage error. |
| `docs/architecture/fleet-interface.md` | A source answers facts, the package derives | the // Design: page of internal/component/web/fleetui/source_config.go | "A source answers facts only" | agrees | The operational part maps command answers to `Rollout`, `RolloutDetail` and `WaitingGroup` and derives nothing. The hub decides whether a group waits, why, and which command comes next. |
| `docs/architecture/fleet-interface.md` | Design decisions | Decision of 2026-11-25 | "The proposed alarm defaults apply together." | agrees | Alarm rules are not touched. |
| `docs/architecture/fleet-interface.md` | Design decisions | Decision of 2026-11-25 | "End the old occurrence." | agrees | Alarm rules are not touched. |
| `docs/architecture/fleet-interface.md` | Design decisions | Decision of 2026-11-25 | "When a critical alarm becomes visible again after its cause clears" | agrees | Alarm toasts are not touched. |
| `docs/architecture/fleet-interface.md` | Design decisions | Decision of 2026-11-25 | "Leave unstarted devices on their prior version" | agrees | Force complete writes no admission record for a member that was not started, and does not change the group's released text. So each later fetch of that member gets its prior version, after a hub restart too, and automatic start stays off until the change or an operator ends that. |
| `docs/architecture/fleet-interface.md` | Design decisions | Decision of 2026-11-25 | "Add the device Alarms tab" | agrees | Device pages are not touched. |
| `docs/architecture/fleet-interface.md` | Design decisions | Decision of 2026-12-07 | "Do not build the fleet interface in ze by default" | agrees | The web part is linked only under the existing fleet web tags. Commands and worker are in every hub and need no page. |
| `docs/architecture/fleet-config.md` | Design decisions | Decision of 2026-11-23 | "Keep the certificate in the configuration." | agrees | The certificate path is not touched. The rollout settings join the same reload plan. |
| `docs/architecture/fleet-config.md` | Design decisions | Decision of 2026-11-25 | "Allow first provisioning and later edits from the device’s web Config tab" | agrees | A commit from the Config tab writes a direct configuration, which a rollout never holds back. |
| `docs/architecture/fleet-alarms.md` | Design decisions | Decision of 2026-11-25 | "After the configured offline grace period from declaration" | agrees | Declaration time and offline timers are not touched. |
| `docs/architecture/container/image-store.md` | Design decisions | Decision of 2026-12-24 | "warns when a container's writable layer or volume reaches 90% of its storage cap" | agrees | Container storage is not touched. |
| `docs/architecture/container/image-store.md` | Design decisions | Decision of 2026-12-24 | "proposes a larger cap first" | agrees | Container storage is not touched. |
| `docs/architecture/address-group-owner.md` | Design decisions | Decision of 2026-12-11 | "Replace `firewall domain-group` with an address group" | agrees | Address groups are not touched. A fleet group names devices. |
| `docs/architecture/address-group-owner.md` | Design decisions | Decision of 2026-12-14 | "Move the bounded change log for sourced address groups" | agrees | Address-group history is not touched. |
| `docs/architecture/storage-backends.md` | Design decisions | Decision of 2026-12-01 | "Configuration restore uses the active saved filter records in an existing backup." | agrees | Restore is not touched. |
| `docs/architecture/storage-backends.md` | Design decisions | Decision of 2026-12-01 | "refuse a managed restore that requires saved filter inputs before staging" | agrees | A rollout delivers configuration text only, so that refusal stays. |
| `docs/architecture/storage-backends.md` | Design decisions | Decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker is not touched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Decision of 2026-11-23 | "Every engine operation names the message it carries or `none` with a reason" | agrees | No plugin engine operation is added. The managed channel keeps its messages. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No plugin event queue is touched. The rollout keeps results per member in place of a queue, so none can overflow. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Decision of 2026-11-28 | "a plugin that only an optional dependency edge loads" | agrees | No plugin dependency or start policy changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Decision of 2026-12-06 | "mints one internal, non-wire boolean grant" | agrees | No process grant is added or read. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | One rollout is chosen with `\| limit id <id>`. The spelling `show fleet rollout id <id>` of the first draft put a selector in the path, and AC-8 now carries a dated note. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-11-30 | "it never changes what the command does" | agrees | Pipes narrow and present the listing. Every change of a rollout is a `request` action. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | The graceful-restart marker is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-06 | "a list holding a single object renders vertically as key-value rows" | agrees | One rollout prints as its fields, then its batches and its devices, by the generic renderer. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-08 | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | No BGP command changes. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-06 | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | No interface command is added. The configuration itself still changes by commit only; a rollout decides when a device gets it. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-08 | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | The shell interface commands are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree." | agrees | A rollout is one subject with one command. Batches and devices are lists nested in its row, and no second command shows them. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-07 | "Server-side indexed narrowing uses `\| limit <key> <value>`" | agrees | `\| limit id` narrows in the daemon. Other filtering uses the generic pipes. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-07 | "fits the terminal horizontally" | agrees | The generic renderer lays out the rows. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-08 | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze" | agrees | Rollouts, batches and devices are lists of rows with `id`, `number` and `name`. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-11-24 | "field names across all five `show bgp` peer-row commands" | agrees | No BGP peer row changes. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-17 | "Uniform route payload shape and pipe lookup" | agrees | No route row is produced. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-09 | "declares one default selector: one of its `\| limit` keys" | agrees | `id` is the default selector, so `show fleet rollout west-v2` works. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-09 | "names a view that command registers" | agrees | The command registers no view. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-09 | "A word left over after a command's declared grammar" | agrees | A second word after the selector gets the dispatcher's ordinary refusal. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-10 | "declares, for each of its `\| limit` keys, the type of the key's value" | agrees | `id` declares the existing name kind. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-10 | "the address-family registry lookup with no shorthand expansion" | agrees | No address-family key is declared. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-13 | "Ze owes no backward compatibility to its own earlier command spellings" | agrees | The first draft's `show fleet rollout id <id>` was never built and gets the ordinary refusal. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-10 | "A command may not register a view" | agrees | No view and no child command is registered under `show fleet rollout`. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-11 | "A configured object whose name is the word of a child command" | agrees | `show fleet rollout` has no child command, so no rollout name is hidden by one. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-12 | "The one word typed after `show bgp rib` is an IP form" | agrees | `show bgp rib` is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-12 | "`\| limit` is pre-processing" | agrees | The daemon narrows to one rollout before it reads batches and devices. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-14 | "singular as every command is" | agrees | The subject is `fleet rollout`. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-14 | "answers the peer rows themselves, a list, not the overview record" | agrees | The answer is the rollout rows themselves. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-14 | "answers the BGP summary as the summary command of the other NOSes does" | agrees | The BGP summary is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-14 | "damped always 0 because Ze does no route flap damping" | agrees | The BGP state cell is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-15 | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | BGP history is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-17 | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | The fields are listed under "Commands", in lowercase words joined by hyphens. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-19 | "When you have a list of peers you index them by peer name" | agrees | The BGP peer keys are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-19 | "we also want to be able to filter per the destination ip (ip)" | agrees | The BGP peer keys are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-19 | "selects peers in remote AS 65001" | agrees | The BGP peer keys are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-19 | "`name` selects a configured name only" | agrees | The BGP peer keys are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-21 | "A named commit holds announcements through its own action" | agrees | BGP named commits are not touched. |
| `docs/architecture/hub-architecture.md` | Design decisions | Decision of 2026-12-13 | "Start interfaces first, then configured SSH independently of BGP" | agrees | Admission records are reconciled inside the managed server's own start, whose place in the order stays. |
| `docs/architecture/hub-architecture.md` | Design decisions | Decision of 2026-12-13 | "Start eligible routing protocols in ascending order" | agrees | Protocol order is not touched. |
| `docs/architecture/hub-architecture.md` | Design decisions | Decision of 2026-12-13 | "Start configured SSH without waiting for VPP firewall programming." | agrees | SSH start is not touched. |
| `docs/architecture/hub-architecture.md` | Design decisions | Decision of 2026-12-13 | "Stagger eligible routing protocol starts by one second" | agrees | Protocol starts are not touched. A batch of devices is a different thing from a protocol start. |
| `docs/architecture/hub-architecture.md` | Design decisions | Decision of 2026-12-14 | "govern configuration apply order on boot, recovery and live commits" | agrees | The order inside a device is not touched. The hub publishes the settings where `ApplyManagedListeners` runs today. |
| `docs/architecture/hub-architecture.md` | Design decisions | Decision of 2026-12-14 | "Order BGP in the routing configuration apply sequence" | agrees | BGP order is not touched. |
| `docs/architecture/config/syntax.md` | Design decisions | Decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only." | agrees | A set holds the resolver's bytes, which are the file form. |
| `docs/architecture/config/syntax.md` | Design decisions | Decision of 2026-12-04 | "A list the printer groups into one multi-entry block" | agrees | Printing is not touched. |
| `docs/architecture/config/syntax.md` | Design decisions | Decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | Editor hints are not touched. |
| `docs/architecture/config/syntax.md` | Design decisions | Decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list." | agrees | List keys are not touched. |
| `docs/architecture/config/syntax.md` | Design decisions | Decision of 2026-12-08 | "`ze config edit -f` refuses a config name the folder's store holds" | agrees | The editor's file rules are not touched. |
| `docs/architecture/config/syntax.md` | Design decisions | Decision of 2026-12-18 | "holds `password` alone" | agrees | The BGP password model is not touched. |
| `docs/architecture/config/syntax.md` | Design decisions | Decision of 2026-12-23 | "We should never allow a single peer within a peer group" | agrees | BGP validation is not touched. The device applies it, and its refusal is a rollout result. |
| `docs/architecture/config/syntax.md` | Design decisions | Decision of 2026-12-25 | "leaves down only the peers that route reaches" | agrees | Watchdog routes are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-11-23 | "it keeps the line intact and places an inline" | agrees | Implied annotations are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path." | agrees | No bus participant is added. The `bus hub` block holds the hub's own settings. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-11-23 | "replaces the destinations its messages have by registration" | agrees | Bus routing is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-11-23 | "list limits who may address a participant" | agrees | Bus routing is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | Bus allow-lists are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-11-23 | "compile into one filter per participant" | agrees | Bus filters are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | No bus role is added. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | The bus display is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | Listener rules are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-12-22 | "give no access to a caller that did not log in" | agrees | The rollout commands are ordinary commands behind the same login on every API. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | Route distribution is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-12-08 | "An origin NLRI that carries an explicit `path-information`" | agrees | Route distribution is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-12-08 | "The dissemination role graph is compiled once per input generation" | agrees | The role graph is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-12-14 | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | The `rollout` block is ordinary configuration, committed by any session. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-01 | "store the hash of the yang we pre-compiled" | agrees | The edited modules go through the existing generator, which owns the hash. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build." | agrees | Only the YANG source is edited by hand. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-02 | "follow shell key conventions" | agrees | Editor keys are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-10-12 | "The client module MUST NOT define X's settings itself." | agrees | The rollout settings belong to the always-built hub, and sit in its module `ze-plugin-conf.yang` inside fleet-2's group. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-11-24 | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | BFD settings are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-11-24 | "Standardize all BFD clients on the BGP form" | agrees | BFD settings are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-08 | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | Session adoption is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-08 | "The adoption offer is by identity (account and origin)." | agrees | Session adoption is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-08 | "Adopting requires the `config set` permission" | agrees | Session adoption is not touched. A rollout action uses the same `config set` permission for each member's file. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-08 | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | Session adoption is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-09 | "The config editor's session verbs are verb first" | agrees | Editor session verbs are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-11 | "The allow and deny source lists of a service are checked by the service itself" | agrees | The managed listener keeps its source checks. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-11 | "WireGuard, whose socket the kernel holds" | agrees | WireGuard is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-11 | "is Ze's one named list of addresses and prefixes" | agrees | A fleet group names devices and holds no address. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-11 | "rule that names an empty address group is refused at commit" | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-11 | "we shoud have an special keyword for the list meaning" | agrees | Address lists are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-11 | "whose own address list is the literal `[ none ]`" | agrees | Address lists are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-11 | "it must be accepted" | agrees | Address lists are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "Every named definition a config references by `@name` lives under `policy`" | agrees | The block adds no name that a config references. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "can you use cidr for address and dns for hostname" | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "A list may name a defined empty group alongside other members." | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "`mac-group` with `mac` under `policy`" | agrees | No policy group type is added. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "A nonempty group with no address of the table’s family is refused" | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "The longest matching prefix wins across service" | agrees | Service access lists are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "Equal-length matches on both service lists deny access." | agrees | Service access lists are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "lock out the committing session requires a confirmed commit" | agrees | The block changes no access rule of the hub. The revert of a confirmed commit is never refused by a rollout rule, and no rollout starts while such a commit is on trial, so this design adds nothing that keeps an operator locked out. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "Refuse startup if that pruning would change policy." | agrees | Start pruning is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "Investigate chained set lookups and XFRM marks" | agrees | IPsec policy is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "An address group has at most one membership source" | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "accepts HTTP and HTTPS without a scheme warning" | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "Use the group-level `invert yes` modifier" | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "Empty or unavailable source data must never yield a universal match." | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-14 | "matches every packet on an empty set" | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-18 | "2-tuples stay separate from unary `address-group`" | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-18 | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-20 | "PIPAPO concatenated pair lowering/readback" | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-21 | "make sure we use import if we have to define the same yang in two places" | agrees | The settings are written once, in the group. The two percentages, which `start` can override, are typedefs in `ze-types.yang` that both modules use. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-21 | "Use `tcp-mss` for the fixed MSS" | agrees | These leaves are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-22 | "Every service that contacts a configured server states the source address" | agrees | The hub contacts no new server. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-22 | "yes when they INITITATE the connection" | agrees | The hub opens no new connection. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-22 | "Ze has no built-in server." | agrees | A rollout reads no external source. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-22 | "An IPsec peer that Ze connects to follows the source address rule" | agrees | IPsec is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-22 | "Completion lists the well-known public DNS servers" | agrees | Service completion is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-24 | "also accepts `listener` to send from the listener's binding address" | agrees | Source addresses are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-24 | "startup never cuts or prunes `policy`" | agrees | Start pruning is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Decision of 2026-11-23 | "We should allow the looking glass to be HTTP." | agrees | The looking glass is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Decision of 2026-11-23 | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | The managed certificate keeps `managedCertificate`. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting." | agrees | Certificate handling is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Decision of 2026-11-30 | "the people calling it choose which to use" | agrees | The looking glass API is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The device applies this check to what it is sent. Its refusal is a rollout result, and the hub never overrides it. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-23 | "by one verdict that is the same at each" | agrees | The bounds of the `rollout` block are the ranges of its schema leaves. The one parser judges them for validate, reload and start. `ExtractHubConfig` reads the accepted block and refuses nothing about it. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation" | agrees | Firewall checks are not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | Data-plane selectors are not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | BGP policy is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-04 | "next-hop intent exposed in two authoring forms" | agrees | BGP policy is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-23 | "are BGP engine steps compiled into `policychain.Chain`" | agrees | BGP policy is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-23 | "use standard last-write-wins folding" | agrees | BGP policy is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-04 | "are refused on import chains at config load" | agrees | BGP policy is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | BGP policy is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-23 | "is published through one queryable implied-filter seam" | agrees | BGP policy is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-26 | "Ze always starts." | agrees | An unreadable rollout, group or admission record is a finding about that rollout, group or device, and so is a record that cannot be written at start. None stops the hub or its listeners. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-26 | "is superseded for the start: ze starts, that feature stays off" | agrees | Data-plane mismatches are not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-29 | "interface and firewall must always run." | agrees | No essential service depends on a rollout. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-30 | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | No plugin is added. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | Boot failure handling is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-14 | "Keep existing plugin failure handling." | agrees | Plugin failure handling is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-30 | "reaches the peers without the reactor lock `r.mu`" | agrees | The BGP reactor is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-18 | "yes we should allow the best parallelism" | agrees | The BGP reactor is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family" | agrees | BGP start is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour" | agrees | BGP reload is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-04 | "I agree list of value is the right way" | agrees | Firewall terms are not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-28 | "rather than bypassing system-RIB arbitration" | agrees | MPLS is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-09 | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | `read-only` sees the listing and is refused the six actions. `admin` has both. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-11 | "A prefix-list stays the route-filter concept" | agrees | Prefix-lists are not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-22 | "raises the warning `doctor-bgp-router-id-shared`" | agrees | BGP sessions are not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-23 | "not starting is not right. but changing the traffic is not right neither." | agrees | Policy routes are not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-24 | "runs the last configuration that ran on this router whole" | agrees | When the hub starts on its last configuration, the groups and their `rollout` blocks are that configuration's. Admission and group records are read against it as at any start, so its template text reaches no member of a staged group without a rollout, except one that itself confirmed that text (see "Released text"). |
| `docs/architecture/web-interface.md` | Design decisions | Decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | The looking glass is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | Decision of 2026-11-24 | "Login form + session cookie" | agrees | The looking glass is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | Decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | The looking glass is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | Decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile" | agrees | The looking glass is not touched. The rollout part dispatches as the logged-in user too. |
| `docs/architecture/web-interface.md` | Design decisions | Decision of 2026-11-30 | "The UI to control the router MUST be protected." | agrees | The part adds no route and no way around login. |
| `docs/architecture/web-interface.md` | Design decisions | Decision of 2026-11-30 | "bearer and token are both bad words" | agrees | No authentication mode is added. The health value is called a challenge and grants no access. |
| `docs/architecture/web-interface.md` | Design decisions | Decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | The looking glass is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | Decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | The looking glass is not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | Decision of 2026-12-04 | "answers a route refresh the way ExaBGP does" | agrees | The bridge is not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | Decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection." | agrees | The bridge is not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | Decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | The bridge is not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | Decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB" | agrees | The bridge is not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | Decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64`" | agrees | The bridge is not touched. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | Decision of 2026-12-01 | "starts each declared external program in query mode" | agrees | A command on a stopped hub loads the hub configuration through the existing load, as fleet-2 states. This design adds no other load. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | Decision of 2026-12-25 | "runs as one VRF-aware process serving all network instances" | agrees | Routing plugins are not touched. |
| `docs/architecture/resolve.md` | Design decisions | Decision of 2026-12-14 | "Ze itself never reads or uses `resolv.conf` at runtime on any platform" | agrees | Name resolution is not touched. A device's stored first-start DNS server keeps its use. |
| `docs/architecture/resolve.md` | Design decisions | Decision of 2026-12-24 | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | Name resolution is not touched. |
| `docs/architecture/resolve.md` | Design decisions | Decision of 2026-12-24 | "Local CLI DNS configuration lives in the standard `ze.conf`" | agrees | Name resolution is not touched. |
| `docs/architecture/cli/command-completion.md` | Design decisions | Decision of 2026-12-10 | "A key that declares no value check, or whose type no registry enumerates (an IP prefix, an AS number), offers nothing there." | agrees | No registry lists rollout ids, so Tab offers none after `\| limit id`. |
| `docs/architecture/aaa-tacacs.md` | Design decisions | Decision of 2026-12-22 | "handled as Nokia SR OS handles it, with nothing to configure" | agrees | Login servers are not touched. |

## Data Flow (MANDATORY)

### Entry Point
- Operator configures `bus { hub { group region-west { template edge-default; rollout { } } } }`
- Operator commits a new `edge-default`. Nothing is sent; the change waits
- Operator runs `request fleet rollout prepare group region-west target west-v2`, reads the answer, and runs `request fleet rollout start group region-west target west-v2 batch-percent 20 failure-threshold 10`
- With `rollout { start automatic; }`, the commit itself makes the hub prepare and start

### Transformation Path
1. `prepare` asks the resolver for each template member of the group and stores the answers as an immutable version set.
2. `start` checks the set against the resolver, freezes the connected members, partitions them into batches and stores the rollout as pending.
3. The worker releases batch 1: it writes the admission record of each member, then raises its generation and schedules its notice.
4. The device fetches. The admission reader answers the admitted bytes, and the existing diff, chain and hold code runs on them.
5. The ACK of the active session, or a fetch answered `current`, gives the member's result, and is stored as the device's confirmed version.
6. With the health gate, the hub waits a settling time after that, then a ping reply carries a challenge, and the next health report that echoes it gives the health verdict.
7. When every member of the batch is settled and the batch passes, the next one is released. When it does not pass, the rollout pauses.
8. After the last batch the rollout is complete, and the text of its set becomes the group's released text.

### Model

A group is staged when it holds a `rollout` container. The container itself is the switch: written empty, it takes every default.

| Leaf of `bus hub group <name> rollout` | Values | Default | Meaning |
|----------------------------------------|--------|---------|---------|
| `start` | `manual`, `automatic` | `manual` | Whether a change waits for an operator or starts a rollout itself |
| `batch-percent` | 1 to 100 | 10 | Share of the connected members in one batch |
| `failure-threshold` | 0 to 100 | 10 | The batch pauses the rollout when more than this share of it failed |
| `ack-timeout` | 30 to 3600 seconds | 120 | How long a released device has to answer |
| `health-gate` | boolean | false | Whether a batch also needs fresh healthy reports |
| `health-timeout` | 360 to 86400 seconds | 600 | How long a device has to send that report after its ACK. The least value is the 5-minute reporting interval, which is a constant and not a setting, plus the minute the hub enforces between two reports. It holds the settling time too (see "Health gate") |

`start` can override `batch-percent`, `failure-threshold` and `health-gate` for one rollout. All five values after `start` are copied into the rollout record, so a later commit changes no running rollout.

A value outside its range is refused by the parser, as for every leaf with a range. At a start the hub then runs its earlier configuration, under `doctor-config-rescue`. It never runs the group with the block left out, because that would send the template's present text to every member. The block sits in fleet-2's group list, which no environment variable and no command-line option can replace.

### Admission

The function installed as `ReadConfig` in `cmd/ze/hub/managed_server.go` is wrapped by the admission reader. The wrapped function stays as it is: fleet-2's resolver, with the NetBox provider in front of it once that is built. A command on a stopped hub wraps fleet-2's store-only resolver in the same reader. `revertHeldLocked` passes the read of the storage guard it holds, as fleet-2 states for the direct file.

| Device | Served |
|--------|--------|
| Has a direct file, is in no group, or its group is not staged | What the wrapped function answers |
| Member of a staged group with an admission record | The record's bytes and version |
| Member of a staged group with no record | The group's released text, rendered for this member by the resolver's own render. An external provider in front of the resolver is not asked |
| The same, and the group has no released text, or that text does not render for this member | No version, and a `problem` that says the device waits for a rollout of its group and names the command that starts one. The fetch gets the answer under "A device that waits with no version" |
| Member of a staged group whose record cannot be decoded, or is over its bound | No version, and a `problem` on that device alone, as for a device that cannot be rendered |
| Member with no record, and the group record cannot be decoded or is over its bound | As the row above. A member that has its own record is still served it |
| A start refused the device's group reference, or the group it names, or that group is missing | What the wrapped function answers: fleet-2 gives it no version and a `problem`. It is no member until a publication corrects the reference, and its record is kept |
| The store cannot be read at all | The read is refused, as fleet-2 states for a storage failure |

The first row is judged first, so a direct file always wins over a record. In no row does a member of a staged group get the template's present text because something is missing or broken.

The reader writes nothing. These are the writers:

| Event | Record |
|-------|--------|
| A reload is prepared | Nothing. The preparation decides in memory: the released text of each group the candidate newly stages, and the version that each member of such a group is served now, which holds it. A member of a group staged before is held the same way while its record is still owed. The decision keeps the bytes of a member in two cases only (see "Memory of a decision"), and no member is released while it is pending (see "While a reload is in progress") |
| That reload is refused | Nothing. The decision is dropped, and every record is as it was |
| A catalogue is published | The decision is in force in memory at once. After that the worker removes the earlier group records and the member records that no longer count. It gives each member that has no record one with the bytes it is held at, or with the released text when that renders. It writes the new group records last. "What a reload writes" has the order and its reasons |
| The released text is about to change | First, each member with no record that is served the old released text gets those bytes as its record. So a device that joined during the rollout, or that the set could not render, keeps its version |
| A batch is released, and no reload is in progress | The member's bytes from the set. A member that has a direct file by then is not written: it becomes `skipped`, reason direct configuration |
| A direct file is written (editor, import, restore, adopt) | Removed. The write is delivered at once. A member with a direct file never has a record, and no other writer creates one for it |
| The hub starts | Before the listeners serve, the hub decides in memory what each member is served: its record when that counts, else the released text, else the rule for a missing group record. After that the worker writes and removes what the decision needs, in the same order as after a publication. What the start refused is an exception: see "A start that refuses a template" |

A record counts when it names the device's group and carries the staging mark of that group's record. The mark is a random value, made anew each time the group comes under staging, and when a group record that cannot be read is replaced (see "A group record that cannot be read"). So a record left from an earlier staging or from another group is never used, even before it is removed. A device that moves into a group that is staged already is served that group's released text, as any device that joins.

Two kinds of record follow, and only one of them can change what a device runs:

| Record | Order |
|--------|-------|
| It releases a set version to a member | Durable before a fetch or a notice can use it |
| It holds a member at the bytes it is served already | In force in memory at once, and written by the worker afterwards. When the hub stops before that, the next start serves the released text, or decides again by the rule for a missing group record. After a revert it can also serve the earlier records that still count. None of them gives a member the present text because a record is missing |

A write or a removal that fails after a publication or at a start does not stop the hub, and changes no served version. The failure is logged and shown by doctor. The worker tries it again on its timer, every 30 seconds, and also after each publication. While a write of a group has failed, `prepare` and `start` are refused for that group, and the refusal names the storage error.

"Cost of the writes" says how many writes each event makes and how they are divided.

### The source of served bytes

fleet-2 makes the push and the fetch entry of a device served from a template name that template and the hash of its text ("Who changed what a device was sent"). It asks the same of a reader in front of its resolver. So the admission reader answers the source of the bytes together with the version and the bytes, from one read:

| Field | Value |
|-------|-------|
| `template`, `text-hash` | The name of the template that the bytes were rendered from, and `fleet.VersionHash` of its text. The resolver answered both with the bytes |
| `rollout` | The id of the rollout that released the bytes to this member. Empty when none did |

| Where the bytes come from | Their source |
|---------------------------|--------------|
| A version set | The name and hash of each member, copied by `prepare` with its bytes. A release, or a completion for an offline member, writes them into the record with the id of the rollout |
| The member's own record | What the record holds |
| The group's released text | The template name and the hash of that text, and no rollout id |
| A record that holds a member at what it is served already | The source of those bytes, unchanged, with the rollout id when they have one |
| A decision in memory, or the earlier version kept while a record is written | The source of those bytes, kept beside their version |
| A direct file | None of the three fields |
| An external provider that names no template | No template and no hash. A rollout that releases these bytes still gives its id |

Nothing looks the source up in the present catalogue. So a commit that waits changes neither the name nor the hash of a member that it does not reach.

### Released text

Each staged group has one durable group record. It holds the group's released text: the name and the text of the template that the group last completed a rollout of, or had when it came under staging. A device that joins later, or is declared again after it was removed, is served that text, and never the text of an unfinished or stopped rollout. A group can have a record that says there is no released text. Then such a device waits for a rollout.

| Event | Released text |
|-------|---------------|
| A running hub accepts a reload that stages the group | The name and text of the template the group used before that reload. None when the group did not exist or had no template. So one commit that adds the `rollout` block and changes the template delivers nothing: the members keep what they had, and the change waits |
| A rollout completes, not forced, and at least one device applied the set | The name and text of the set. Durable before the state `complete` |
| A rollout is aborted, forced or failed | Unchanged |
| The group is no longer staged | The group record is removed, before the records of its members. Its members get what fleet-2 answers |
| The hub starts and finds a staged group with no group record | The `rollout` block was added while the hub was stopped, or the hub stopped before the new group record was written. So the hub does not know the earlier text. The rule below decides |

At such a start the hub judges each member by itself. It compares the version the member confirmed with the version the present text gives that member.

| Member | At this start |
|--------|---------------|
| It confirmed that very version | It gets an admission record with those bytes, and goes on as before |
| Every other member: it confirmed another version, or none | It is served no version. It keeps the configuration it runs and waits, with a `problem` that names the command |

What one member confirmed never decides for another. So an offline edit that adds the block, changes the template and moves in one device that runs the new text already releases that text to this device alone. An edit back to an older text, which one device that was away for a long time still confirms, releases nothing to the devices that run the newer text.

| The group's released text after this start | When |
|--------------------------------------------|------|
| The present text | Every member without a direct file confirmed it, and there is at least one such member. The whole group runs it, so a device that joins later gets it too |
| None | In every other case. A device that joins later waits, until a rollout completes. Doctor and the log report the group |

The start writes the group record in both cases, after the member records. In both cases the record holds automatic start off (see "Automatic start"): the hub cannot know whether an earlier record, now gone, had a stop. So a second start does not apply this rule again, and a start that was cut short decides again from the confirmed versions. A member whose confirmation was cleared in between then waits, and no member gets a text it did not confirm.

The first rollout of such a group sends the present text, or a newer one, as any other. An operator starts it, also with `start automatic`, unless the template changes first. A member that confirmed the target at this start is `unchanged`, in no batch. A member that waits is in a batch, also when it runs the target without a confirmation, for example because its ACK was lost: its fetch is answered `current`, which is `ack-ok`, and it applies nothing. When the rollout completes, its text is the released text.

A group record is written only after the publication of the reload that needs it, so a refused reload never leaves one. If the hub stops between the publication and that write, the rule above decides, which holds devices back rather than releasing them, and holds automatic start off.

When the group record cannot be written at start, the decision holds in memory, is reported, and is tried again every 30 seconds. The next start decides again by the same rule.

Four limits follow, and the documentation states them:

- A new staged group whose devices have no configuration yet gets its first one by a rollout. Until then its devices are served no version and wait, as the next part says.
- A device added to a group whose released text does not render for it waits for a rollout, even if the present text would render.
- When a direct file is removed with the hub stopped, the member gets the group's released text at the next start. That is the template's text, as fleet-2's AC-18 says, unless a change waits.
- With `start automatic`, a group staged by an edit made while the hub was stopped waits for a first `start` by hand, or for the next change of its template. That includes a hub whose very first configuration has the block, and a group that no operator ever stopped, because the hub cannot tell the two apart. The same holds for a group that a revert puts back under staging.

Records hold configuration text with reversible secrets, as `client-<name>.conf` does, in the same store. They add at most one configuration per staged device.

### A group record that cannot be read

The staging mark is lost with such a record, and so are the released text and a stop. While the group is in this state, a member record counts by its group name alone. That is safe: an earlier group record is removed before the member records of its staging, and a new one is written after them. So beside a group record there is no member record of an earlier staging.

An operator's `start`, or the normal completion of a rollout that was running, replaces the record. A `start` makes its ordinary checks first, and one that they refuse writes nothing. The worker then writes, each durable before the next:

| Step | Write |
|------|-------|
| 1 | With a new mark, the record of each member that is served a version, with the bytes it is served now. The record of a device whose group reference was refused gets the new mark too, and keeps its bytes. A member with no version gets no record. One whose own record cannot be read keeps it as it is |
| 2 | A new group record: the new mark, no released text, no last target, and a hold |
| 3 | The ordinary writes of that start or completion, in their order under "Worker and restart" |

| The hub stops, or a write fails | What the next start finds |
|---------------------------------|---------------------------|
| Before step 2 is written | The group record is unreadable as before, with the same finding. Each member is served the bytes it had, whichever mark its record has |
| After step 2, before the rollout is stored | A readable group that waits, with automatic start off by its hold. Each member is served its record. The operator types `start` again |
| Later | As after any start or completion |

- No step changes what a member is served, so none gets a text that was not released to it, and none loses its own. A member with no version waits for its batch.
- A write that fails refuses the `start` with the storage error, or pauses the rollout that completes. It is not an owed write: the operator types the command again.
- `start` is refused when every member is `unchanged`, or the group has none. Here steps 1 and 2 are done before that refusal, which says that the record was written anew. When every member is `unchanged`, the whole group runs the text of the set, so step 2 writes it as the released text.
- An abort, a forced completion or a failure writes only the state of the rollout. The hub starts nothing in that group while its record cannot be read, and a replaced record has a hold.
- A reload that begins during step 1 stops it, as it stops a completion, and step 1 begins again after it. So it writes what each member is served then.

### A device that waits with no version

fleet-2 owns the answer to a fetch that the hub has no configuration for ("The answer when there is no configuration"): a reason code and a fixed text. The device then keeps its session and the configuration it runs, starts its reports, uploads a local edit it holds, and waits for the next notice. A device at its first start, with nothing to run, waits in its session too, but sends no report until it has started. fleet-2 also owns the delay between two connections. Nothing of that is designed here.

| This design adds | Detail |
|------------------|--------|
| One reason, "waiting for a rollout", with the code `awaiting-rollout` | The admission reader gives it for the fourth row of the table under "Admission". Its fixed text names no group, no template and no command |
| The two unreadable rows of that table | They use fleet-2's code `template-not-rendered`, for a device with a `problem`. An unreadable record is a fault, not a wait |
| A member with nothing to serve, whose template gives it nothing now either | fleet-2's reason and `problem` stay, because no rollout helps before the template or the device is corrected. After the correction it waits for a rollout |
| How the wait ends | The release of the device's batch writes its record and sends the notice. The device fetches on the session it has |
| In a rollout | The device is connected, and its version is not confirmed, so it is a member of a batch as any other. That holds for a device with no configuration at all too |

| Where the operator looks | What it shows for that device |
|--------------------------|-------------------------------|
| `show fleet devices`, `show fleet device` | Connected, an empty hub version, and the `problem` with the command |
| `show fleet assignment` | An empty `version`, the `waiting-version`, the same `problem` |
| `show fleet rollout`, doctor, the web page | The group, its reason and its command, as under "When a group waits" |
| The device itself | What fleet-2 defines for its answer, with this reason |

### A start that refuses a template

fleet-2 lets a hub start with a template or a reference that it refuses. Such a start is temporary: the operator corrects the text and reloads. So it changes nothing that a rollout has settled.

| Refused at start | In a staged group |
|------------------|-------------------|
| The template's text, or a group that names a missing template | The group stays staged. Each member is served its record, or the released text rendered for it, so it loses nothing. Its `problem` says why the template gives none. It has no waiting version, so the group does not wait, and automatic start has nothing to start |
| The same, and the group has no group record | No member can match the present text, because it gives none. So there is no released text, and the members with no record wait |
| A client's group reference, for any reason fleet-2 gives | The device is served no version, as fleet-2 says. Its record is kept, and not used |
| The group itself: its name breaks the name rule, or it is past the bound of the list | Its members are treated as in the row above, and its group record is kept |
| A group that is missing, while a refused reference names it | The same |

An unfinished rollout goes on when the template is refused, because its set holds copies. A member whose reference was refused is served no version. It keeps its place in the rollout, and times out when its batch is released. In the last two rows the rollout becomes `paused`, with that as its reason; `resume` is refused until a reload brings the group back, and `abort` works.

The next publication judges every device and group again, and the ordinary rules apply from then on. A hub upgrade that refuses a template is the same case.

### Reload

This is fleet-2's sequence with these changes.

| fleet-2 step | Change |
|--------------|--------|
| Preparation finds the affected clients by comparing rendered versions | It compares served versions. A member of a group staged before and after is not affected by a template change. A device that leaves staging is affected when its admitted version differs from the candidate's answer, even if none of its template inputs changed |
| Preparation can refuse the candidate | It refuses one in which a group with an unfinished rollout is missing, or has no `rollout` block. The rollout record decides that, not the active catalogue, so a group that the last start did not find counts too. The fix is `request fleet rollout abort id <id>`. A rollout that a publication ended counts as ended here, also while its state is not saved. The preparation also refuses a candidate that depends on a record write which is still owed (see "What a reload writes"). A reload that reverts is never refused for either |
| Publication, then notices outside the lock | Unchanged. The rollout worker is woken after it. When a publication still finds an unfinished rollout whose group is not staged any more, that rollout ends (see "The hub's own confirmed commit") |
| Time between preparation and publication | The rollout worker changes no served version in it (see "While a reload is in progress") |

A device that leaves the group, or is no longer declared, during a rollout gets the result `skipped`. A device that joins the group is not in the set; the next rollout includes it.

A change that waits must not look delivered. `show fleet assignment` gains the column `waiting-version`: the version the template gives now, empty when it is the served one. When the template cannot be rendered for a held device, `version` stays the served one and `problem` says why the template gives none. `show fleet devices` goes on comparing the device with the version the hub serves it. The reload also logs how many devices wait, and the command that starts a rollout. A member with no version because it waits has an empty `version`, its `waiting-version`, and the `problem` that names the command. The waiting version is cached on the catalogue, so a repeated read renders nothing again. The device part of the web shows the served version only, as for any device.

#### While a reload is in progress

A preparation reads which version each member is served and decides from it. The plugins then apply the candidate, which can take the whole time of the reload. A batch released in that time would make the decision false: a device that the reload moves to another group could be served the set version for a moment, and then lose it. So the worker pauses.

The pause begins under the server's lock, before the preparation reads the first served version. It ends when that reload is published or refused.

| In the pause | What happens |
|--------------|--------------|
| A batch falls due, or a release has members left | Nobody is released. The worker goes on when the pause ends |
| Automatic start | It waits, and looks again when the pause ends |
| `start` | Refused at once, with the text below. It does not take the place of the waiting action |
| `resume` | Accepted. It offers its members when the pause ends |
| `prepare`, `pause`, `abort`, `force-complete` | Work as always. None of them changes a served version |
| A completion | It waits, and then begins again at its first step, because the reload can bring in a member that is served the old released text. The steps it repeats give the same records |
| Results, ACKs, health reports, timeouts | Go on. A member released before the pause keeps its deadline |
| Writes that an earlier publication or a start still owes | Go on. They change no served version |

| Part of the refusal of `start` | Text |
|--------------------------------|------|
| Problem | no rollout can start while a change of the hub's configuration is being applied |
| Why | a commit is being applied, or a restore of the configuration has not finished. A commit ends within its time limit. A restore can take longer, until the store says which configuration it kept |
| Fix | `show doctor`. It reports `doctor-filter-restore-pending` while a restore has not finished, with what to do. Without that finding, start the rollout again when `show system reload \| status` shows the result of the commit |

**A write that is running when the pause begins.** The preparation does not wait for it, so a slow store delays neither a reload nor a revert. When it is durable it is not put in force before the pause ends.

The store then no longer has what the member was served before. So before the worker replaces the record of a member, it keeps the earlier version and bytes in memory, with their source. It writes one record at a time, so this is one member, and at most the 1 MiB of a configuration. The hub serves these bytes, to a fetch and to every other reader, until the new record is in force. If the write fails, the worker reads the record again, and keeps the bytes until it knows what the store holds. A member that had no record is served the released text meanwhile, as before. When it had none because its record is still owed, it is served the bytes it is held at.

| After the pause | The member's release |
|-----------------|----------------------|
| The reload was refused, or it was published and the member is still in the group, which was staged before and after | It comes in force, and its notice is scheduled. For the notice clock this is the moment of its release. That is so too when the rollout was aborted, forced or failed during the pause: the member's record holds the set version, so the member counts as released (see "States and actions"), and its later result is still recorded |
| The publication moved the member out of the group, or ended the staging | It is dropped. The member is `skipped` and is served what the publication gives it. When its new group is one that the same reload stages, that is the version it was served before, and the kept bytes pass to the decision until its own write (see "Memory of a decision"). The worker replaces or removes the record as an owed write |

Once the write is in force, or was dropped and no decision needs the kept bytes, the worker forgets them.

The group record of a completion is treated in the same way: its text is the released text only after the pause, and only if the group is still staged. When that record was being written as the pause began, its text comes in force only after the completion has done its first step again. So each member that is served the old released text, also one that the reload brought in, has its record first. A `start` that marked its group before the pause can store its rollout as `pending`. Its first batch waits. When the hub stops while such a record is in the store and not in force, the next start judges it as any record: it counts only for a member that is still in that group and that staging, and there the unfinished rollout repeats the release anyway. In a group whose staging has ended it is not read. If a start reads a configuration that brings that staging back, or puts the member back into the group, before the worker has removed the record, the member is served the set version, which its released batch had given it.

**Two reloads can overlap.** Each preparation has its own pause, and the worker goes on when none is left. The later reload is often refused, but not always. A SIGHUP can prepare after an earlier reload has promoted its candidate and before that reload calls `ApplyManagedListeners`. It is then accepted, although the publication of the earlier one changed what its decision was built on. On 2026-12-27 the code has nothing against this for the managed plan, which is applied in the order of arrival. Only the login chain has an order number (`nextAAAConfigReadOrder` in `cmd/ze/hub/aaa_lifecycle.go`). So `runReloadContext` gets one step for a managed plan, just before the candidate is promoted, or before a restore publishes its selection. A reload that has no candidate to promote (`candidateSet` is false) publishes its plan too, so the step runs at the same place for it:

1. It waits until each plan that passed this step earlier is published or dropped. The wait counts in the time limit of the reload, and a reload that runs out of it is refused like any other.
2. When a plan was published since this one was prepared, the decision and the affected clients are built again, from what the members are served now. The refusals under "Reload" and "What a reload writes" are judged again too. A revert is built again, and no rollout rule refuses it here either.
3. A refusal here rolls the reload back, as a promotion that fails does. Nothing of it was published.

From this step to its publication no other plan is published. So what was decided is still true then, and an older plan never replaces a newer one.

A record write that was running when the first of two overlapping pauses began is judged at each publication, by the table above, for the group that the member is in then. A publication that moves the member out drops the write for good. When the later publication puts the member back, the member stays `skipped` and is served what that publication gives it. A write that no publication dropped comes in force when no pause is left.

**The pause ends in every outcome.**

| Outcome of the reload | What ends the pause |
|-----------------------|---------------------|
| The preparation refuses the candidate, or panics | The preparation itself, in a deferred call |
| The plan is published | `ApplyManagedListeners`, in the same step that puts the catalogue in force, and also when it returns early |
| Any later refusal, a timeout or a panic in `runReloadContext` | A deferred call that drops the plan. It is set as soon as the plan exists. It does nothing once the plan was handed to one of the next two rows |
| A configuration restore with saved filters was published, and `liveFilterRestore.complete` in `cmd/ze/hub/filter_restore.go` runs its accept | The accept owns the plan and the end of the pause from the moment `complete` is called. `complete` can return 1 second after the time limit of the apply while the accept still runs, so the return of `runReloadContext` ends nothing. The accept publishes the plan, and has a deferred drop |
| Such a restore goes on in the background after `runReloadContext` has returned, because the store has not said which configuration it kept | The background recovery (`recoverSelection`) owns the plan then. Its accept publishes the plan, its reject drops it, and each has a deferred drop. Until one of them runs, no batch is released |
| The daemon stops | The worker ends with it |

To drop a plan twice, or after its publication, does nothing. The end of a pause wakes the worker. So a batch that fell due in it is released then, and automatic start looks again, also after a reload that was refused.

The cost is a delay: a batch that falls due during a reload waits for its end. An ordinary reload is over within its own time limit. A restore that recovers in the background can take longer: until the store says which configuration it kept.

### The hub's own confirmed commit

An operator can commit the hub's configuration with a confirm window. When nobody accepts it, or its owner aborts it, the hub reverts it by an ordinary reload with the cause `transaction.ReloadReverts`. That revert is what gives an operator back a hub they locked themselves out of, so no rule of this design may stop it.

**How the managed hub knows the window**

| Fact | Source |
|------|--------|
| A window is open | `Window.Trial` in `internal/component/config/confirm/confirm.go`. The number is set before the commit applies and stays until the window is over. `cmd/ze/hub/main.go` hands the hub a function that reads the window made at start, not the public pointer: the public one is withdrawn when the daemon stops, while the window is still recorded as open |
| Who may end it, and when it reverts | `Window.Status`, for the text of a refusal |
| A window ended: accepted, aborted, reverted, or its commit failed | The event `trial-ended`, which `announcingRecorder.Clear` in `cmd/ze/hub/confirm_window.go` sends with the number of the window. It is sent just before `Trial` goes back to 0. So the hub keeps the highest number that ended, and counts a window as open only when its number is higher, as `internal/component/iface/window_end.go` does |
| The event was lost | While a group waits for the window, or a group record has the hold of a commit on trial, the worker's timer looks again every 30 seconds |
| The hub restarts inside the window | `recoverConfirmWindow` puts the earlier configuration back before the hub reads any, and a recovery that fails ends the start. So a start never sees a configuration on trial, and no window is open after it |

`internal/component/managed/hub` gets the function and one call for the end of a window. It imports neither the confirm package nor the event bus.

**No rollout starts in the window.** `start` is refused, from the command line, an API or the web page alike, because all of them run the same command. The refusal says that the hub's configuration is on trial, whose commit it is and when it reverts, and names `commit accept` and `commit abort` in the configuration editor as the fix. When the revert itself failed, the window stays open and the refusal says that too.

`Window.Status` answers nothing until the first commit of the window has applied, although `Window.Trial` has its number already, and nothing again once the window's worker has stopped. The refusal then never shows an empty name or a zero time. It has this text:

| Part | Text when `Window.Status` answers nothing |
|------|-------------------------------------------|
| Problem | no rollout can start while the hub's configuration is on trial |
| Why | a commit with a confirm window is being applied or is just ending, so who made it and when it reverts are not known yet |
| Fix | wait until the commit has applied. Its owner then runs `commit accept` to keep it or `commit abort` to revert it in the configuration editor. Then start the rollout again |

`prepare` works, because it changes nothing that a device can fetch. Automatic start waits, and looks again when the window ends, as "Automatic start" says.

A group record that a commit on trial writes new holds automatic start off until the window ends. That costs nothing in the window, where no rollout starts. It closes one gap: two commits on trial can remove the block and add it again, and with the block goes the stored stop. The revert then finds the group staged before and after, and writes no new record that could hold it. When the window ends by an accept, the worker takes the hold out of the record, and automatic start waits for that write. When it ends by a revert, or the hub restarts inside it, the hold stays, as one that a revert or a start made.

The check and the mark that a rollout of the group is starting are one step under the server's lock, before the first write. The number of a window is set before its commit is prepared. So either the start sees the window and is refused, or the preparation sees the start and protects the group.

**A rollout that runs already goes on.** `resume`, `pause`, `abort` and `force-complete` work in the window. A commit with a confirm window is refused, like every commit, when it removes the group or its block. The window goes back to the configuration before its first commit, which staged that group, because no rollout started since. So the revert does not remove the group either.

| The commit on trial | Until the window ends | After a revert |
|---------------------|-----------------------|----------------|
| Changes the template's text, with a rollout running | The set does not change, and the rollout goes on with its target. The new text waits | The earlier text is the present one again. The rollout still goes on with its target, and what it released stays released |
| Changes the text, with no rollout running | The new text waits | Nothing waits that did not wait before. No device got the new text |
| Moves a member out of the group, or removes its declaration | Its result is `skipped`. It gets what its new place gives it | It is back as a device that joins: it gets the released text of the group, and stays `skipped` in that rollout. When its version is not the present one it waits for the next rollout |
| Moves a member in | It gets the released text, and is not in the set | It leaves, and gets what its earlier place gives it |
| Adds the `rollout` block | The members are held at what they are served | Staging ends. The earlier text gives them the same bytes, so nothing is sent |
| Removes the block or the group, with no unfinished rollout | Staging ends, and the members get what fleet-2 answers, at once | The group comes under staging as by any reload. The members are held at what they are served now, and when the earlier text gives other bytes, that text waits for a rollout. An operator starts it, also with `start automatic`, because the record of the group is new. When the worker had not removed the earlier group record yet, the same holds: the revert writes a new one. Here the revert does not bring the devices back by itself |

The last row is the one exception to the last sentence of AC-46, "No member of a group that was staged before the commit, or that the commit staged, was given the text on trial". That sentence holds for a group that stays staged on trial. A commit that removes the `rollout` block or the group ends the staging, so its members get at once what fleet-2 answers. That includes the text on trial when the commit changes the template too. An operator who wants the text held keeps the block.

**A revert is never refused by a rollout rule.** `prepareManagedReload` in `cmd/ze/hub/managed_server.go` gets the context of the reload, reads its cause with `transaction.ReloadOriginFrom`, and tells the plan that it is a revert. `cmd/ze/hub/listener_follow.go` reads the cause in the same way today.

| Refusal in the path of the reload | For a revert |
|-----------------------------------|--------------|
| A group with an unfinished rollout is missing or not staged | Not refused. The publication ends the rollout, as below |
| A record write that an earlier publication still owes, or that has failed | Not refused. The revert writes nothing in its preparation, as every reload. Its decision holds in memory, and the worker writes it after the publication (see "What a reload writes" below) |
| fleet-2's checks of templates and groups, in the strict load | They run before the preparation, so this design cannot lift them, and they are no rollout rule. They refuse a revert in one case: the hub started with a template or a group it refused, a confirmed commit then corrected it, and the revert brings the refused text back. That is an existing limit of every block that a start leaves out. Item 7 (AC-7) of `plan/release/fixes/spec-daemon-runtime-one-off-defects-4-hub-runtime.md` owns it, and it waits for a decision of Thomas. Until then the window stays open, and no rollout starts. The way out is the one fleet-2 states: the owner of the window accepts the commit, or the hub is restarted and goes back to the earlier text ("A start that refuses a template") |
| fleet-2: a device cannot be rendered | Refuses no reload |
| The bounds of history, alarms and audit, and the certificate of the managed listener | They exist today and know nothing of a rollout. This design does not change them |
| Every other refusal of a reload: a plugin that refuses or fails its apply, a certificate that no longer resolves, a listener address in conflict, a kernel capability that is missing, the reload timeout, a store that cannot publish the configuration | They exist today for every reload, and can make a revert fail too. This design adds none, removes none, and does not make one more likely, with one exception, the reload timeout: a revert can now wait for an earlier plan that is still being published or rolled back, and that wait counts in its time limit (see "While a reload is in progress"). The window then stays open, tries the revert again as it does today, and says so |

**What a reload writes.** The preparation of a reload writes no record, whatever the cause of the reload. A record of a device or a group is read by the configuration that runs, and that configuration stays when the reload is refused. So the preparation only decides, in memory. The rendering in memory is its whole cost, and no slow store takes time from the 30 seconds of the reload. After the publication the worker writes the decision, in this order:

| Step | Write |
|------|-------|
| a | The state of a rollout that a publication ended |
| b | The removal of every earlier group record: one of a group that is not staged any more, or of an earlier staging of a group that is staged again. A record that a refusing start keeps is not one ("A start that refuses a template") |
| c | The removal and the writing of member records |
| d | The new group record. "Automatic start" says when it holds automatic start off |

- A step that fails holds back the later steps of that group. The worker tries it again every 30 seconds, and after each publication.
- `prepare` and `start` are refused for a group that the publication stages newly until its step d is written, and for every group while any write of it has failed. The refusal says that the hub is still saving the records of the group, or names the storage error.
- In a group that was staged before the publication there is no step d. `prepare` and `start` do not wait there for a member record that is still owed and has not failed. The set uses the version that the member is served in memory, and the release or the completion writes the record of that member in place of the owed one.
- Step b always comes before step c, at a start too. To write over a record is to remove it. So when a device leaves a group whose staging ends, step b of that group comes before the write over the record of the device. While an earlier group record is in the store, the member records that count with it are therefore whole.
- One removal does not wait: a direct file removes the record of its own member at once, because that member is served its file.
- The worker writes for the last publication. What an earlier one left of steps c and d is dropped when the later one decides otherwise. Steps a and b stay owed. The release of a batch replaces what is still owed for its members.

**When a write is still owed.** A later reload can change what an owed write protects. The preparation then writes nothing either. It looks at what the worker still owes, from a publication or from a start, and refuses the candidate:

| The candidate | Is refused while this is owed | Because a stop of the hub would otherwise |
|---------------|-------------------------------|-------------------------------------------|
| Stages a group | Step a or b of that group | Go on with a rollout that has ended, or serve the records of an earlier staging |
| Puts a device into a group that is staged already | The removal or the replacement of the earlier record of that device | Serve a record from the last time the device was in that group |
| Changes what the released text gives a device, for example by a label, in a group staged before and after | The record of that device | Serve the released text with the new label, which no rollout has released |

The refusal names the group or the device. It says that the hub is still saving its records, and to commit again when that is done, or it names the storage error, with `ze show data check` as the first step of the fix. A log line says when all records of a group are written. A revert is never refused for this. It only goes back to a configuration that was accepted before, so what the three rows describe is the state of before the trial. The first row, step a, cannot happen to a revert: no commit on trial removes or stages a group whose rollout is unfinished or not yet saved as ended.

**A stop of the hub before each write.** The next start serves this. "Decides by itself" is the rule for a missing group record under "Released text": a member that confirmed the present text gets it, because it runs it, and every other member gets no version and keeps what it runs. A member with a direct file gets its file in every row.

| Publication | Before a or b | Before or during c | Before d | Why each text is allowed |
|-------------|---------------|--------------------|----------|--------------------------|
| An ordinary reload that stages a group, also with a change of its template or labels | Nothing is owed here, or the reload was refused | Each member decides by itself. A record already written does not count without its group record | The same | The member runs the text, or gets none |
| An ordinary reload that changes a template, a label or the members of a group staged before | Nothing is owed here | A member that was there is served its record, as before the reload. A device that joins gets the released text, with its record or without | There is no step d | The record is what the member was served. The other text is released to the group |
| An ordinary reload that ends the staging | Before a: nothing is owed, because an unfinished rollout refuses the reload. Before b: what fleet-2 answers, because the group is not staged and no record is read | The same | There is no step d | The group is outside rollouts, and got this text at the publication |
| A reload that is refused | It writes nothing | It writes nothing | It writes nothing | Each member is served its record, as before the reload. That includes a device which the candidate moved from one staged group to another |
| A revert that brings the block back | Before a: nothing is owed. Before b: the earlier group record and its member records, which are whole, so each member gets the version it had before the trial | Each member decides by itself | The same | The version was released to the member, or held for it, before the trial. After step b the member runs the text, or gets none |
| A revert that removes the block | The rollout, if there was an unfinished one, becomes `failed`. Each member gets what fleet-2 answers | The same | There is no step d | The group is outside rollouts, and got this text at the publication |
| A device moves from one staged group to another that was staged before | Nothing is owed here | The released text of its new group. Its old record names the other group and does not count | There is no step d | The text is released to the group it is in |
| A device moves from one staged group to another that the same reload stages | Nothing is owed here | It decides by itself, with the text of its new group | The same | It runs the text, or gets none |
| A device moves from a staged group to none | Nothing is owed here | What fleet-2 answers. Its old record is not read | There is no step d | The device is outside rollouts, and got this text at the publication |
| A revert that moves a device back into a group staged before the trial | Nothing is owed here | Its record from before the trial, if the worker had not reached it, else the released text of the group | There is no step d | The record is what it was served before the trial. The other text is released to the group |

- After the last write, the start serves what the running hub served.
- A write that fails changes nothing on the running hub, which serves from the decision in memory. When the hub then stops, the outcome is the one of a stop before that write.
- A stop inside a confirm window makes the start read the configuration before the trial. A group that only the trial staged is then not staged, and fleet-2 answers with the earlier text. For a group that the trial took out of staging, and for a device that the trial moved, the outcome is the one of the revert at that stop. Every other member is served its record.
- A second reload before the worker has finished: the outcome is the row of the reload that last changed the staging of the group or the place of the device. The refusals above exclude the cases in which an owed write of the first reload would change it.
- Only an edit made while the hub is stopped can stage a group again before step a of its ended rollout is saved. The start then finds the rollout unfinished, as if the group had never left, and goes on with it.
- The same edit can come after step a and before step b. The start then finds the earlier group record and the earlier member records, whole, and uses them. Each member is served the version it had before the staging ended, so a device can go back from what fleet-2 sent it since. A stop in that group record counts again, and holds automatic start off.

**Automatic start after such a stop of the hub** follows the group record that the start reads:

| The start finds | Automatic start |
|-----------------|-----------------|
| The earlier group record, because the hub stopped before step b | As that record says. A stop made before the trial is still in it |
| No group record: the hub stopped after step b, or before step d of a group that was not staged before | Off, because the start writes the new record. After an ordinary commit too, so that group waits for one `start` by hand |
| The new group record, because step d was written | As that record says: on after an ordinary commit, off after a revert, and off after a commit that was on trial when the hub stopped |

So in every row above in which each member decides by itself, the hub starts no rollout of that group by itself.

In no row does a member of a staged group get a text that is neither released to it nor already running on it.

A reload with the cause `ReloadRejected` runs inside the plugin server (`internal/component/plugin/server/reload_compensation.go`) and does not reach this preparation.

**When a rollout loses its group all the same.** A publication, whatever its cause, that finds an unfinished rollout whose group is missing or not staged ends that rollout. Its state becomes `failed`, with the reason in its record, in the log and in the audit entry `rollout.fail`, and nothing more is released. It ends at the publication and not at the preparation, because a revert that fails later is tried again with the group still there. The reload passes even when that state cannot be saved: it then holds in memory, doctor shows it, and the next start gives the same state, because the group is not staged. No later reload that stages the group is accepted before the state is saved. When item 7 above lets a revert bring back a group in a form that the hub refuses, that group is not lost: its rollout is `paused`, as under "A start that refuses a template".

### Diff base, hash chain and hub upgrade

| Subject | Under admission |
|---------|-----------------|
| Hash chain | Unchanged. It folds the bytes the device applied, which are the admitted bytes |
| Diff base | fleet-2's three places in its order: the stored versions of the direct file, the active catalogue's render, the previous catalogue's render. Bytes are used only when their hash is the version the device named. A device that was held through several commits finds none, and gets the existing full replay |
| Hub upgrade that changes a render | A staged device keeps its admitted bytes, so the upgrade alone sends it nothing. The new render shows as its waiting version. A group with `start automatic` starts a rollout for it, unless automatic start is off (see "Automatic start"): an upgrade changes neither the template's text nor its choice |
| Hub upgrade that cannot render a device, or that refuses the whole template | It keeps its admitted bytes, and `problem` says why the template gives none |

### Version set

| Rule | Detail |
|------|--------|
| Content | The name and text of the group's template. For each member of the group with no direct file: the served version, and the resolver's bytes, version, template name and text hash, or its `problem` |
| Name | Given by the operator as `target`. It is also the id of the rollout, and follows `fleet.ValidDeviceKeyName`. A name that an existing rollout or another group's set holds is refused. So an id names one rollout, even when an earlier one sent the same content |
| Digest | A SHA-256 over the group and every member's name with its version or problem. `prepare` answers it, and `start` can require it with the `digest` leaf |
| Immutable | Never rewritten. A second `prepare` in a group replaces that group's unstarted set as a whole |
| Checked at start | `start` asks the resolver again. If any member's answer, or the membership, differs from the set, it refuses the whole start and names the devices. The fix is to prepare again |
| Later commits | A template commit during a rollout does not change the set. The difference shows as a waiting version afterwards |

`prepare` changes nothing that a device can fetch. It is refused for a group that is not staged, and the fix is the `rollout` block. Its answer has the digest, the counts, the members that are offline, the members that cannot be rendered with their problems, the batches, and the `start` command to run next, and no configuration text. The batches are those that `start` would make now, for the optional `batch-percent` or else the group's own: the same function cuts both. They are a preview and are not stored. A device that connects or leaves before `start` changes them, and not the digest. `unchanged` counts the members that confirmed the set version, and `not-confirmed` those that are served it and have not confirmed it, or are served no version. It renders on the caller's goroutine, and one runs at a time: a second caller is told to try again.

### The version a device confirmed

`ManagedDeviceRecord` gains the optional field `confirmed-version`, durable as the rest of that record. The hub keeps it for every device, staged or not. No rule compares times.

| Event on the active authenticated session | Confirmed version |
|-------------------------------------------|-------------------|
| An ACK that is ok and names a version | That version |
| A fetch answered `current` | That version |
| A fetch answered with a configuration, whole or as a difference, a full replay of the same version included | Empty, before the answer is sent, until the device's next word |
| A fetch answered that the hub has no configuration for it, or a fetch that fails | Unchanged. The device was given nothing new and keeps what it runs |
| An ACK that refuses, holds or names no version; no answer at all | Unchanged, which is empty after a fetch that gave a configuration |
| A record written by an earlier hub, or one that cannot be read | Empty |

An empty one means "not confirmed". It is never read as applied. A device that applied a version and lost the connection before its ACK confirms it by the fetch of its reconnect.

The hub learns of a commit made on the device itself at that device's next fetch, not before. Until then the device still counts as having confirmed the earlier version, so a rollout of that version shows it as `unchanged`. The next notice or reconnect brings the fetch, and the device then holds, as today. The documentation says so.

### Which members, and in which batch

| Member at start | Place |
|-----------------|-------|
| It is served the set version, and its confirmed version is the set version | Result `unchanged`, in no batch |
| It is served the set version and has not confirmed it: it refused, held, timed out or was away | As every other member, by the rows below. Its earlier result stays on the earlier rollout. Its release sends a new notice, and it fetches, applies or refuses again |
| Got a direct file since the set was prepared | The start is refused, because the membership of the set changed |
| Cannot be rendered | In a batch, whether connected or not, with result `not-rendered`. It is failed from the start |
| Not connected | Result `skipped`, reason offline, in no batch |
| Every other | In a batch |

A member that has a direct file is shown as `skipped`, reason direct configuration, and is not in the set. One written during the rollout gives the same result for a member that was not yet settled.

Members in batches are ordered by name. A batch holds the configured share of them rounded up, at least 1, so there are at most 100 batches. When no batch member is connected, the rollout is stored as paused with the reason "no connected devices", and `resume` looks again. When every member is `unchanged`, or the group has none, `start` is refused, because there is nothing to roll out. One member that has not confirmed is enough to have something to roll out.

A device that the hub serves no version keeps its session (see "A device that waits with no version"). It is connected and not confirmed, so it is in a batch as every other member.

### Results

| Result | Meaning | Counts as |
|--------|---------|-----------|
| `pending` | Not released, or released and not answered | Not settled |
| `ack-ok` | Applied: an ACK that is ok, or a fetch answered `current` at the set version | Applied, once its health passed when the gate is on |
| `ack-reject` | Refused by the device, with its reason and kind (`verify`, `commit`, `resync`) | Failed |
| `holding` | The device keeps a local edit | Failed. The edit stays |
| `timeout` | No answer in time | Failed |
| `not-rendered` | The template gives this device no configuration | Failed |
| `skipped` | Offline, direct configuration, not started, or no longer in the group | Neither, and never shown as applied |
| `unchanged` | The device confirmed this version before the rollout started | Neither, and never shown as applied |

`health` is a separate field: empty without the gate, else `waiting`, `healthy`, `degraded`, `down` or `no-confirmation`. The last three count as failed.

| Rule | Detail |
|------|--------|
| Who may answer | The active authenticated session of that device. A replaced session is ignored |
| Which version | The one in the ACK. A refusal that names none is matched to the version last offered on that connection, and counts as failed. An ok that names none is ignored, so it never counts as applied. Any other version is ignored |
| Once | The first matching result counts, and a duplicate changes nothing |
| Late | An ACK that comes after `timeout` replaces it, because it says what the device runs. A rollout that is paused stays paused |
| Clock | See "The notice clock" |
| Disconnected after start | Still released with its batch. It fetches on reconnect, or times out |
| Answer text | The hub's own fixed text for the kind of refusal, from `safeRejectSummary`, or its own words for a hold or a timeout. The device's free text can quote its configuration, so it is never stored in a rollout record nor shown in a rollout answer. It stays where it is today, in `ack-error` of `show fleet device`, and that command's rules do not change |

### The notice clock

The notice workers pick names from one map that every push of the hub shares, so no member of a batch has a place in a line. Each member has its own clock, started by what happened to its own notice.

| Case | The `ack-timeout` of the member starts |
|------|-----------------------------------------|
| Connected at release | When a push to it that began after the release has ended: answered, failed or timed out. A push that was already running at release may carry the earlier version, so it does not count |
| Not connected at release, or it disconnects before that push ended | At release, or at the disconnect. Its reconnect fetch is its notice |
| Its notice never gets a turn | At the notice limit |

"Release" and "scheduled" are those of the step that holds the member (see "Cost of the writes"). The notice limit is counted from the moment that step is scheduled, and is (P ÷ 4, rounded up, plus 1) × 10 seconds. P is the number of names pending or being pushed on the whole hub at that moment, the step included. 4 is `managedNotifyWorkers`, and 10 seconds is `ManagedPushTimeout`. The added turn is for the pushes already running. The code computes it from those two names, never from copied figures.

Examples, each released in one step: a batch of 4 on a quiet hub has a limit of 20 seconds; a batch of 100 with 60 other names pending, 410 seconds. The limit only says when a clock starts at the latest. Later changes of other devices can still take turns ahead of a notice. The timeout of such a member says that the hub could not notify it, and a late ACK still replaces that result.

So one slow device costs another member no part of its `ack-timeout`, and a lost notice cannot hold a batch for ever. The workers and the order they pick in do not change.

### Passing and pausing

1. A batch that is not settled pauses as soon as its failed members are more than the threshold allows: failed × 100 is above threshold × members of the batch. The remaining members keep their admitted version and still report.
2. A `degraded` or `down` report that answers the challenge pauses at once, whatever the threshold. The challenge is sent only after the settling time, so a device whose sessions are coming back does not pause the rollout.
3. A batch passes when every member is settled, the threshold is kept, and at least one member applied the set. With no such member it pauses.
4. The next batch is released only after the state "this batch passed" is stored.

### States and actions

| State | Meaning | Leaves by |
|-------|---------|-----------|
| pending | Stored, first batch not yet released | rolling, by the worker |
| rolling | A batch is released | paused, complete, aborted, failed |
| paused | Nothing more is released, with a reason | rolling by `resume`; complete by force; aborted; failed |
| complete | Every batch passed or was skipped by the operator, or the operator forced it (`forced` is true) | none |
| aborted | An operator stopped it | none |
| failed | The hub cannot go on: the rollout record or its set cannot be read or decoded, or the hub started with, or published, a configuration in which the group is no longer staged, and no refused reference names it | none. The operator prepares a new set |

| Action | Effect |
|--------|--------|
| `pause` | No further release. Released devices still report |
| `resume` with `batch retry`, the default | The failed members of the current batch are offered the set version again with a new time limit. One that applied it and failed on health gets a new challenge instead. A `not-rendered` member stays failed, because the set does not change. When no batch was released yet, the connected members are looked at again |
| `resume` with `batch skip` | The failed members keep their results, and the next batch is released |
| `abort` | No further release. Automatic start is off for the group (see "Automatic start") |
| `force-complete` | The same, and the state is complete with `forced` |

An action is refused in a state it does not apply to, naming the state. A result that arrives after a retry counts for the retry. Actions run on the worker, one at a time, and between two steps of a release, never inside one. `abort` and `force-complete` end the release there. `pause` holds back the next batch, and the released batch is still admitted to its end, as after a restart. The answer of `pause` says so while a release runs, and names `abort`. While a reload is in progress `start` is refused at once, and the others are taken (see "While a reload is in progress"). There is one place for a waiting action. A second caller is told to try again, and a caller waits at most 30 seconds. An action not yet begun is then withdrawn, and one already begun is reported as such, with `show fleet rollout` as the way to see its result.

A member is released when its admission record holds the set version. The stored word that batch N is released only says that its members may be. So when `pause`, `abort`, `force-complete` or a failure comes between that word and the last admission write, for example after a storage error, each member is judged by its own record.

An action that cannot be stored is refused with the storage error, and the rollout stays as it was. It never answers that a rollout is aborted when a restart would find it paused.

What each member fetches when the rollout has ended:

| Member | complete, not forced | complete by force, aborted, failed |
|--------|----------------------|------------------------------------|
| Released | Set version | Set version. Its later result is still recorded while the hub keeps the rollout |
| In a batch not released, or in the released batch with no admission record of the set version | None are left | Its prior version, after a hub restart too. Result `skipped`, reason not started. The end is final: no later start writes its record |
| Offline at start | Admitted to its set version when at least one device applied the set. It takes it on reconnect, and stays `skipped`, never applied | Its prior version |
| `not-rendered` | Its prior version | Its prior version |

"Its prior version" is its admission record, else the released text rendered for it, else none, as "Admission" says.

The offline row follows the umbrella: a rollout observes connected devices, and the hub may still author for the others. A rollout that failed because its group is no longer staged is the exception to the last column: such a group holds nothing back, so each device gets what fleet-2 answers.

### Worker and restart

One goroutine owns all rollouts. `ManagedServer.Start` starts it and `Stop` joins it. It waits on one wake token and one timer set to the earliest deadline, so it holds no queue. A failed record write sets a deadline 30 seconds ahead. Sessions put a result into the member's own place in memory and set the token. That memory has its own mutex, which is never held with the server's lock or during storage or rendering.

Order of a release:

1. The rollout record says batch N is released. Durable.
2. Each member's admission record. Durable.
3. `MarkManagedConfigChanged`, `NotifyConfigChanged` and the configuration alarm refresh for each member.

Step 2 checks each member again for a direct file, under the storage guard of the write. In a large batch 2 and 3 are done together for a part of the members at a time, as the next part says.

#### Cost of the writes

The store makes each key durable by itself, with two sync barriers, and a storage guard does not put several keys into one. So 4,096 admission records are 4,096 writes. The design therefore makes few of them where something waits, and divides the others.

| Event, with 4,096 members | Writes before anything goes on | Writes by the worker, in steps |
|---------------------------|--------------------------------|--------------------------------|
| A reload, or a revert, stages the group, also when it changes a label of every member | None | The removal of an earlier group record, which only a revert can meet, one record for each member, then the group record |
| A reload, or a revert, ends the staging of the group | None | The state of a rollout it ended, the removal of the group record, then the removal of each member record |
| The hub starts, records in place | None | None |
| The hub starts with no group record | None. The listeners serve from the decision in memory | One for each member that confirmed the present text, then the group record |
| A confirm window ends, or the hub restarts inside it, and a commit on trial had staged the group | None | The group record, without its hold after an accept, with the new hash otherwise |
| One batch of all members is released | One rollout record | One for each member, each before its notice |
| A rollout completes | None | One for each offline member and for each member without a record, then the group record and the state |

A step writes one record after the other for at most one second. It then schedules the notices of the members it wrote. Before the next step the worker takes the results that came in and the waiting action. So an action waits for one step, not for the release, and stays inside its 30 seconds, unless one single write takes that long. In that case the existing rule answers: the action is withdrawn, and the caller is told so.

- During the steps of a completion a waiting action is refused at once, because the rollout is completing. The same holds while a `start` replaces a group record that cannot be read. That writes one record for each member first, so with many members its caller gets the answer of an action already begun.
- `prepare` and `start` are refused at once while a new group record is still to be written, or while a write of the group has failed ("What a reload writes", under "The hub's own confirmed commit"). The answer says to try again, or names the storage error.
- No record write uses the 30 seconds of a reload (`runReloadContext` in `cmd/ze/hub/main_reload.go`).
- While a reload is in progress the steps of a release and of a completion stop, and the results and actions go on.

**Memory of a decision.** With the bytes of each member in it, a decision for 4,096 members of a 64 KiB template would hold about 256 MiB until the last write. So it holds the bytes of no member, but for two rows of this table. For each member it keeps the version, which is the hash of the bytes, the source that the audit entries name (see "The source of served bytes"), and where the bytes come from:

| The bytes come from | Kept until the write |
|---------------------|----------------------|
| The catalogue they were rendered from, which never changes: the template's text once, and the member's labels | That catalogue, also when a newer one is in force |
| The member's own earlier record | That record, in the store. The write of the decision replaces it. A write that was running when the pause began can replace it earlier, and then the next row holds. A direct file removes it, and with it the decision about this member |
| The earlier version and bytes of a member whose record the worker was replacing when the pause began (see "While a reload is in progress") | The bytes themselves, which the worker had kept in memory. At most one member for each publication, and at most 1 MiB. When reloads overlap, a decision can also take over the one member that the earlier decision kept in this way, until the write for that member is made |
| The group's released text, for a member that is served it and has no record of its own, or whose record is still owed | That text and its template name, once for each group, and the member's labels. The decision keeps them itself, because a completion can replace the group record and step b can remove it before the write |
| An answer of an external provider in front of the resolver | The bytes themselves, at most 1 MiB for a member. They cannot be made again |

A source is kept until the write that needs it has been made. When a later publication holds the same member again before that write, its decision takes over the source of the earlier one.

The hub makes or reads the bytes again for each fetch and for the write, one member at a time, and uses them only when their hash is the version it keeps. Inside one run of the hub the same text, labels and schema give the same bytes. If the hash differs all the same, the member has no version and a `problem`, as for a record that cannot be decoded, and nothing is written for it. For the group above the decision needs less than 1 MiB, the text of the template, the released text of the group that a member came from, and the bytes of at most one member, or of one more that it took over from an overlapping reload. Only members that an external provider answers cost more.

No figure is known yet. Package 3 measures the start, package 5 the time from the publication of a reload that stages the group to its group record, and package 7 the release, each with 4,096 members of one 64 KiB template on a disk whose sync time is noted. Each records its figure in `docs/architecture/fleet-config.md`. The bounds above hold whatever the figures are.

Order of a normal completion: the records of members still served the old released text, the admissions of the offline members, the group's released text, then the state `complete`. Each is durable before the next. A restart between them repeats the steps, which gives the same records.

When the group record cannot be read, the start and the completion above and below begin with its replacement, and a stop writes only the state of the rollout (see "A group record that cannot be read").

Order of a stop (abort, force, failure): the group record says that the group is stopped, by which rollout and how; then the state of the rollout. A start that finds the first without the second gives that rollout that state. So no restart leaves a stopped group free to start by itself. When the second write fails while the hub runs, the action is refused and the first write is undone; when that also fails, the rollout stays paused and doctor shows both. A rollout that ends because its group is not staged is the exception: its group record is about to be removed, so only the state of the rollout is written, as step a of "What a reload writes".

Order of a start: the state `pending`, with the digest and the text hash of its set, then the group record with the last target, and with neither a stop nor a hold. A start of the hub that finds the first without the second completes the second. Results are saved at most once a second and before every change of state. A write that fails pauses the rollout in memory with the storage error as its reason, and nothing more is released until the state is saved.

| After a hub restart | What happens |
|---------------------|--------------|
| An unfinished rollout says batch N is released | Step 2 is repeated for its members. The records are the same, so this is harmless. It is repeated in the state paused too, because the batch was already released |
| An ended rollout | No admission is written for it |
| A member had `ack-ok` | It is not offered again |
| A member has no stored result | It gets a full new `ack-timeout`, which starts at its reconnect, or at the end of the reconnect wait (120 seconds, see "Automatic start") when it did not come back. Its reconnect fetch at the set version is `ack-ok`; one at an older version gets the set version |
| A result was lost in the last second | Found again the same way, or by a second refusal of the same version |
| Gate on, health not confirmed | A new settling time and a new challenge on the new connection, with a new `health-timeout` that starts as the row for no stored result says |
| Paused, aborted, complete | As stored |
| The start refused the template or a group reference | As "A start that refuses a template" says. No rollout fails for it |
| A group record cannot be read | No automatic start in that group. Members with a record are served it; the others are served no version. Doctor names the group and the fix: an operator's `prepare` and `start`, which writes a new group record. Its unfinished rollout goes on as stored, and its normal completion writes a new one too. "A group record that cannot be read" has the writes and their order |
| The hub stopped inside its own confirm window | The start reads the earlier configuration, so this is a start with an offline edit back to it. Records that count are served. A group whose block the commit on trial had removed has no group record any more, and the rule for a missing one decides, which also holds automatic start off. When the hub stopped before the worker had removed that record, the member records are whole too, and both count, with the stop that the record may hold |
| A backup of the whole store, taken during a rollout, is restored | The start finds the records of the backup and goes on from them, as after a restart. A rollout that was `rolling` goes on by itself, one that was `paused` waits for `resume`, and a stopped group stays stopped. What was decided after the backup is lost, an abort included |

Nothing in the store says that it was restored, so the hub holds no restored rollout back by itself. The guide tells the operator to pause a rollout before a backup, or to use `abort` after the restore. A restore of the configuration alone is an ordinary reload: it is refused when it removes a group with an unfinished rollout, and it leaves the rollout records as they are.

No stored time decides a deadline, so a clock change moves none.

### Health gate

1. When a gated member's result becomes `ack-ok`, a settling time of 120 seconds starts. A configuration can restart BGP and other sessions, and a report taken before they are back says `down` for a device that is fine. Then the hub makes a random challenge of 32 hexadecimal digits, held in memory for that rollout, device, attempt and connection.
2. While it is unanswered, each ping reply carries it as an optional field. No other message does. This covers a member that reached `ack-ok` by a fetch, a new connection, and a hub restart; the last two start a new settling time.
3. The client reads the challenge, then starts a new collection. It sends the report 65 seconds after its last health report or at once when that is past, because the hub refuses two within a minute. The report has two more fields: the challenge, and the version the device runs, taken before and after the collection and left out when they differ.
4. The hub accepts the pair only on that connection, with that challenge and the set version. It removes both fields before it stores or shows the report.
5. `healthy` passes the member. `degraded` or `down` pauses. A report without the challenge, which includes every report of the settling time, is stored as today and decides nothing.
6. With no matching report before `health-timeout`, the result is `no-confirmation`. Its text says that the device software may not support the health gate, and names the setting. A disconnect does not end the wait.

The settling time runs inside `health-timeout`, which starts at `ack-ok`. In the worst case a report needs 245 seconds: 120 of settling, 30 to the next ping, 65 since the last report, and 30 to collect. The least `health-timeout` is 360 seconds, so a device that stays connected has time to answer. The settling time is a constant of the hub and not a setting; tests shorten it as they shorten the push timeout. A device whose sessions need longer than that is reported as unhealthy and pauses the rollout, and `resume` asks it again.

An old client ignores the unknown reply field and never confirms. An old hub never sends a challenge, so a new client never sends it a field it refuses. A challenge that is not 32 hexadecimal digits is treated as absent. A challenge opens nothing: it only marks a report as new.

### Automatic start

With `start automatic` the worker prepares and starts a rollout when all of these hold:

1. A member of the group has a waiting version.
2. No rollout of the group is unfinished.
3. The digest of the present answers differs from the digest of the group's last target, which is the set of the rollout started last, however it ended. No older rollout is compared.
4. Automatic start is not off for the group.
5. At least one member that has to be released is connected.
6. The group record can be read, it is written, and no write of the group has failed.
7. No confirm window of the hub's own configuration is open (see "The hub's own confirmed commit").
8. No reload is in progress (see "While a reload is in progress").

It looks at these facts after each publication, after a reload that was refused, when the last owed record of the group is written, after a rollout ends, when a member connects, when a confirm window ends, and at hub start after the reconnect wait. After a revert it finds the earlier configuration and judges that one, so a text that was on trial is never sent. That wait ends 120 seconds after the listeners serve, or as soon as every member of the group is connected. A client waits at most 60 seconds between two attempts, so 120 seconds leave room for one attempt that fails. The wait does not depend on `ack-timeout`. The worker depends on no event, so a restart loses nothing.

Automatic start goes off when a rollout of the group is aborted, fails, or is forced to complete. The group record then holds the stop: the id of the rollout, how it ended, and two hashes, each of a template name and its text: the one the rollout carried, and the one the group used at the moment of the stop.

It is off too when the hub itself writes a group record where the running configuration had none. Such a record holds a *hold* in the place of the stop: why the hub made it, and one hash, that of the template name and text the group had at that publication or that start, not at the later write. When the group names a missing template, the hold says that there was no text. The reason for the rule is that the stop of a group lives in its record alone. When a commit on trial takes the group out of staging and is then reverted, or an edit is made with the hub stopped, an earlier record may be gone, and its stop with it.

| Who writes a group record | Stop or hold in it |
|---------------------------|--------------------|
| An ordinary commit that stages the group | None. The commit is the operator's own word |
| The same, on trial in a confirm window | A hold, taken out by the worker when the window ends by an accept |
| A revert that stages a group which the configuration on trial did not stage | A hold |
| A revert that leaves the group staged | The record is not written new. A stop in it stays. A hold of a commit on trial stays too, and has from then on the hash of the text that the revert brings back |
| A start of the hub that finds no group record, whether it then has a released text or none | A hold |
| A start that finds the hold of a commit on trial | The hold stays, and has from then on the hash of the text that this start reads |
| A start or a completion that replaces a group record which cannot be read (see "A group record that cannot be read") | A hold. The next group record of that same start or completion has none |
| A start of a rollout | None. It deletes what was there |
| A normal completion | None. The start of that rollout deleted it |
| An abort, a failure or a forced completion | The stop, in place of what was there |
| A refused automatic start, which writes its reason | What was there |

In the table below, "the stop" is a stop or a hold.

| Event after the stop | Automatic start |
|----------------------|-----------------|
| A hub restart or a hub upgrade | Stays off |
| A member is added, removed or moved, a label changes, a direct file is written or removed | Stays off, although the digest changes |
| The template's text or the group's choice of template changes to something that has none of the stored hashes, by a commit or by an edit with the hub stopped | On |
| The text goes back to one that has a stored hash before a rollout started | Stays off, or goes off again |
| Any rollout of the group starts, by an operator or by the hub | On, and the stop is deleted |
| A commit takes the block or the group away, and it is no commit on trial | The record goes, and the stop with it. When a later commit stages the group again, automatic start is on: both commits are the operator's own |
| A commit on trial takes the block or the group away, and the window ends by a revert, or the hub restarts inside it | While the earlier record is in the store and a start reads it, as before the trial, so a stop stays. When the record is written new, off by its hold |
| The same commit, followed on trial by one that adds the block again; then a revert or a restart | Off, by the hold of the commit on trial |
| That window ends by an accept instead | On, once the worker has written the record without the hold |

What this costs:

- With `start automatic`, a group staged by an edit made with the hub stopped, a group that a revert puts back under staging, and a group whose hub stopped before step d of the commit that staged it, each wait for one `start` by hand, or for the next change of their template. That is so even when no operator had stopped anything, because the hub cannot tell. A group that has `start manual` and gets `start automatic` later still has its hold.
- When the hub stops between an accept and the write that takes the hold out, the hold stays, and one `start` by hand ends it.
- A hold knows the present text alone. When a hold has replaced a stop, and a later commit goes back to another text that had been stopped earlier, the hub starts that text, as it does today for any text that is not the last one stopped.

So with v1 delivered and v2 aborted, a commit of v1 starts a rollout of v1. The devices that took v2 are in its batches, and the others have confirmed v1 and are `unchanged`. When v3 was committed while the rollout of v2 ran and the operator then aborted it, v3 waits for the operator too: the stop may be meant for what follows.

The id is the group name, cut to 48 bytes with any character a key does not allow replaced by `-`, then `-`, the first 8 digits of the digest, `-` and a number. The number comes from the group record, goes up by one at each automatic start, and skips an id that is in use. So a second rollout of the same content has its own id. The actor is `hub`. The authority is the commit that wrote `start automatic`. When the reload that brought the change carries an account, the `rollout.start` audit entry names it in its metadata. An operator's unstarted set in the same group is replaced, as by any other `prepare`.

A refused automatic start, for example by a bound, is logged, and its reason is kept in the group record for doctor. It is tried again at the next of those moments, and the reason is cleared when a start succeeds. A failed record write of the group counts as such a refusal, with the storage error as its reason. That reason is held in memory, and the doctor of the running hub shows it.

### When a group waits

A group waits when a member has a waiting version and no rollout of the group is unfinished. The operator must see it, see why, and see what to type, in the command line, in doctor and on the web page.

| Why | `wait-reason` | Doctor |
|-----|---------------|--------|
| `start manual` | The change waits for an operator | info |
| `start automatic`, and automatic start is off after a stop | The rollout, how it ended, and that the hub will not start by itself | warning |
| `start automatic`, and automatic start is off by a hold. Also on a stopped hub, for a staged group that has no group record yet | After a revert, at a start of the hub, or because the earlier one could not be read, the record of this group was made anew. So the hub does not know whether an operator had stopped this change, and does not start it by itself. The command starts it | warning |
| `start automatic`, and the present answers are those of the last target | The hub started this content already | warning |
| An automatic start was refused | The reason of the refusal | warning |
| The group record cannot be read, or the group has no released text and some members have no version. With `start automatic` and a readable record this row applies only when the hub will not start the rollout itself | That, and that members without a version keep what they run | warning |
| `start automatic`, and no member to release is connected, or the reconnect wait runs | The hub starts it when one connects | no finding |
| `start automatic`, and only the hub's open confirm window holds it back | The hub starts it when the commit is accepted, if the change still waits then | no finding |

While a confirm window of the hub is open, every row also says that no rollout can start until that commit is accepted or aborted, and its command is `prepare`, which works in the window.

There is one row for a group. When several reasons hold, it shows the first in this order: a group record that cannot be read, a stop or a hold, a missing released text, the last target, a refusal, `start manual`, no connected member, the confirm window. Whenever some members have no version, the reason says also that they keep what they run. The hold of a commit on trial is no reason of its own while the window is open: the window is. Every group with a waiting version that nothing will start has a doctor finding. The last two rows of the table are the cases where the hub goes on without an operator; their rows in the listing have `hub-starts` true.

| Web page, estate only | What it shows |
|-----------------------|---------------|
| The Rollouts tab | A section "Waiting" above the table of rollouts: one row for each waiting group with its name, how many devices wait, the reason, and the command as text to copy. It is not drawn when no group waits. The filter of the rollouts table does not apply to it, so no filter can hide a waiting group |
| The Needs attention card | One line with the number of waiting groups that the hub will not start by itself, linked to the Rollouts tab |

The page takes the reason and the command from the hub's answer and writes neither itself. Without the rollout part, or when its answer fails, both places show what the page already shows for a missing or a failing part, never "nothing waits". The page has no start button for a waiting group: the controls of a rollout belong to fleet-ui-6.

### Records and bounds

| Key family | Holds | Bound |
|------------|-------|-------|
| `meta/fleet/admitted/{name}` | Version and bytes, in base64, served to one staged device, the source of those bytes (see "The source of served bytes"), the group it was written for, and the staging mark of that group | Configuration of 1 MiB; value 2 MiB |
| `meta/fleet/rollout/target/{id}` | Manifest of a set: group, template name and text, digest, members, versions, the template name and text hash of each member's bytes, problems | 4,096 members; value 4 MiB |
| `meta/fleet/rollout/text/{id}/{name}` | The bytes of one member of a set | As the first row |
| `meta/fleet/rollout/state/{id}` | Group, digest and text hash of its set, settings, state, batches, results, actor, times | 128 records; value 4 MiB |
| `meta/fleet/rollout/group/{id}` | One staged group: its name, its staging mark, the released template name and text or that there is none, the digest of the last target, the stop or the hold, the number of the last automatic id, the reason of a refused automatic start | 1,024 groups; a reason of 256 bytes; value 128 KiB, which holds a template of 64 KiB in base64 |

`{id}` of the last family is the first 32 hexadecimal digits of the SHA-256 of the group name, because a group name can hold characters that a key refuses. The value holds the name, and a value whose name does not give its key is unreadable. There is one record for each group and not one for all, so an unreadable one concerns one group.

| Limit | Rule |
|-------|------|
| Stored texts of all sets | 128 MiB together. `prepare` counts before it writes, and refuses beyond that. The fix is a smaller group or ending a rollout |
| Unstarted sets | One for each group |
| Unfinished rollouts | One for each group |
| Rollout records | 128. The oldest ended one is removed for a new one, and an unreadable one counts as ended. When all are unfinished, `start` is refused |
| Texts of a set | Deleted when its rollout ends, or its set is replaced. Leftovers are removed at start |
| Reasons and problems | Cut to 256 bytes each in a stored record, counted as encoded, control characters removed. The full problem stays in `show fleet assignment` |
| A manifest or a rollout record over 4 MiB | `prepare` encodes the manifest, and `start` computes the largest size the record can ever reach: every member settled, with a reason of 256 bytes and every time set. Beyond 4 MiB each is refused before anything is written, with the size, the bound and the fix, which is a smaller group. So no result makes a running rollout too large, and no record is ever cut short |
| A group record over its bound | Cannot happen with the template bound of fleet-2. If it does, the preparation of the reload that needs it computes the size and refuses with the bound, unless it is a revert, and a completion pauses with it |

All five are private, which only keeps them out of `ze data registered`. Their bytes can be read with `ze data cat` and `show data cat`, as those of `client-<name>.conf` and of a held copy can. That command is registered as an edit command, so `read-only` is refused it, and this design changes nothing there. A running hub refuses `delete data key` and `update data key` on them, as it does for the audit keys. A record over its bound, or that does not decode, is unreadable: it is never read as empty.

### Commands

| Command | Leaves | Answer |
|---------|--------|--------|
| `request fleet rollout prepare group <group> target <name>` | Optional `batch-percent`, 1 to 100 | `id`, `group`, `digest`, `members`, `connected`, `offline` (how many), `offline-devices` (their names), `unchanged`, `not-confirmed`, `problems` (rows of `name`, `problem`), `batches` (rows of `number`, `members`, the second a count), `next-command`, which repeats a `batch-percent` that was given |
| `request fleet rollout start group <group> target <version-set>` | Optional `batch-percent`, `failure-threshold`, `health-gate`, `digest` | The rollout row |
| `request fleet rollout pause id <id>`, `abort id <id>`, `force-complete id <id>` | | The rollout row |
| `request fleet rollout resume id <id>` | Optional `batch retry` or `batch skip` | The rollout row |
| `show fleet rollout` | Pipe key `id`, the default selector | First one row for each group that waits, by group name, then one row for each rollout, newest first |

A row of a group that waits has `group`, the state `waiting`, `waiting` (how many of the visible members have a waiting version), `wait-reason`, `next-command`, `hub-starts` (true when the hub starts the rollout itself once a member connects or the hub's commit is accepted), and an empty `id`. It comes from the present facts and is stored nowhere. `next-command` can be typed as it stands: the `prepare` command with the group and a free name filled in, or the `start` command when the group has a prepared set. On the row of a paused rollout, `next-command` is the `resume` command, or the `abort` command while a start's refusal of the group makes `resume` impossible. `| limit id` never selects a waiting row.

A rollout row has `id`, `group`, `state`, `forced`, `batch` (as `2/5`), `batches-done`, `batches-total`, `members`, `applied`, `failed`, `skipped`, `pause-reason`, `next-command`, `actor`, `started`, `ended` and `digest`. With `| limit id <id>` it also has `pause-devices` (the names of the visible devices that caused the pause), `batches` (`number`, `state`, `members`, `applied`, `failed`) and `devices` (`name`, `batch`, `result`, `health`, `prior-version`, `target-version`, `device-version`, `answer`, `problem`, `sent`, `answered-at`). `device-version` is the version the device confirmed, as it is now, or `not-confirmed` when it confirmed none since its last delivery. A device that waits with no version and never had one is `not-confirmed`. `applied` counts the devices whose result is `ack-ok`, and which pass the gate when it is on. Nothing else is counted there: not `unchanged`, and not a device that is only served the set version.

The web part copies these fields into the types of `internal/component/web/fleetui/source_config.go`:

| Web field | From |
|-----------|------|
| `Rollout`: `Name`, `Target`, `State`, `Actor`, `Started`, `PauseReason` | `id`, `group`, `state`, `actor`, `started`, `pause-reason` |
| `Rollout`: `BatchesTotal`, `BatchesDone`, `DevicesTotal`, `DevicesDone` | `batches-total`, `batches-done`, `members`, `applied` |
| `RolloutDetail.PauseDevices`; `RolloutBatch` | `pause-devices`; `number` and `state` of `batches` |
| `RolloutDevice`: `Device`, `Batch`, `Answer` | `name`, `batch`, `answer`, or `problem` when there is no answer |
| `RolloutDevice`: `Answered`, `At` | `sent`, `answered-at`. Its comment says that `Answered` means the configuration was sent |
| `RolloutDevice.Result` | Waiting: `pending`, or `health` is `waiting`. Applied: `ack-ok` alone, with its health passed when the gate is on. Rejected: `ack-reject`, `holding`. Three new words: Failed for `timeout`, `not-rendered` and a failed `health`; Skipped for `skipped`; Unchanged for `unchanged` |
| `WaitingGroup` (new): `Group`, `Devices`, `Reason`, `Command`, `HubStarts` | `group`, `waiting`, `wait-reason`, `next-command`, `hub-starts` of a waiting row |

A waiting row has no id, and `Rollout` is named and linked by its id. So `RolloutPart` gains a third read, `WaitingGroups(ctx)`, which answers `[]WaitingGroup` by group name, at most `WaitingGroupsMax` (1,024, the bound of fleet-2's group list). The two reads fleet-ui-2 defined keep their answers: `Rollouts` answers rollouts only. All three dispatch `show fleet rollout` as the logged-in user, so the page shows a caller no group, count, reason or command that the command line would not.

`request` puts the id after the action, which is the first of the two action forms in `docs/architecture/cli/root-namespace-grammar.md`. The commands need a running hub.

Authorization:

1. `show fleet rollout` uses `ResolveFleetDeviceScope`. Rows, counts and nested lists cover the visible devices only. A rollout with no visible device is not listed, and asking for it gives the refusal of an unknown id. A caller who cannot see every member gets a pause reason with no figure and no name, and no `digest`. A rollout whose record cannot be read has no known member, so only a caller who may see every device sees its row, with its id and the state `failed`. A waiting group with no visible waiting member is not listed. A caller who cannot see every member of it gets the reason with no figure and no name of a rollout, and `next-command` only when the caller may run it.
2. Each `request` command is registered as an edit command. The handler also requires that the caller sees every member of the set, or of the group for `prepare`, and has the `config set` permission for `client-<name>.conf` of each, because a rollout changes what each device runs. A refusal names the visible devices the caller may not change, and only says that others exist.
3. The actor is the account of the command context, never a parameter.
4. Tab offers no group or rollout name, as for the fleet names of fleet-2.

### Audit and doctor

| Entry type | When |
|------------|------|
| `rollout.prepare`, `rollout.start`, `rollout.pause`, `rollout.resume`, `rollout.abort`, `rollout.complete`, `rollout.fail` | At each such change, by an operator or by the hub. Metadata has the id, the group, the batch and the counts, and `forced` for a forced completion |

An entry names no device, so the existing rule shows it only to a caller who may see every device. The six actions also have names in `internal/core/audit`, as adopt and revert have.

The existing entries of a device take their metadata from the source that the admission reader answers with the bytes ("The source of served bytes"):

| Entry of a member | Metadata |
|-------------------|----------|
| `config.push`, and `config.fetch` that serves a configuration | `template` and `text-hash`, as fleet-2 defines them. Also `rollout`, the rollout id, when a rollout released the bytes, and at a later push or fetch of the same record too |
| The same entries of a device with a direct file | None of the three |

A member that is held back is entered with the name and hash of the text it still gets, never those of the text that waits. No entry holds template text. The `rollout.start` entry with the same id names who started the rollout.

This spec registers no task kind and writes no task record. fleet-ui-6 (its package 4c) registers the task of a batch and writes it from the worker of package 8.

| Doctor code | Finding |
|-------------|---------|
| `doctor-managed-rollout-stopped` | A rollout the hub paused or failed, with the reason and the command to go on. A pause by an operator is no finding |
| `doctor-managed-rollout-waiting` | A group with a waiting version that nothing will start, with the reason, how many devices wait, and the command. The severity is the one under "When a group waits" |
| `doctor-managed-rollout-unreadable` | An admission, set, group or rollout record that cannot be read, or that could not be written at start or publication, with the device, group or rollout and the fix. For a group record that cannot be read the fix is the `prepare` command and then `start`, or, while a rollout of the group is unfinished, `show fleet rollout`: its completion replaces the record, and after an abort a `start` does |

One row is one device, group or rollout, and no row stops the others. `ze doctor` reads the stored records and the hub configuration, with the hub running or stopped, and finds a waiting version with fleet-2's store-only resolver. The daemon's own doctor reads the worker through `ManagedRuntimeHealth`, and is the one that shows a pause, an admission or a group record that could not be saved.

### Changed-wire census

Config-fetch, config-changed and config-ack retain their current method names and applied/holding/refused semantics.

| Message | Change |
|---------|--------|
| Reply to a ping (`ManagedReply`) | One optional field, the health challenge. The type is shared with other replies, and the hub fills the field in a ping reply only |
| Health report | Two optional fields, the challenge and the applied version, sent only in answer to a challenge |
| `show fleet assignment` | One new column, `waiting-version` |
| The seven commands above | New |
| fleet-2's answer to a fetch the hub has no configuration for | One more value of its reason: waiting for a rollout. The answer itself, and how a device with older software takes it, belong to fleet-2 |

A direct configuration, a group without a `rollout` block and an ungated rollout add nothing to the frames that fleet-2 leaves.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| CLI to Rollout | `request fleet rollout start` command | [ ] |
| Rollout to managed server | Write the admission record, then enqueue the existing change notice for that device | [ ] |
| config-ack to Rollout | Ack results tracked per device | [ ] |
| Rollout to ZeFS | State persisted for crash recovery | [ ] |
| Resolver to version set | Bytes or problem of each member, copied at `prepare` | [ ] |
| Reload to admission | Decided in memory before promotion, in force and written after it, affected clients by served version | [ ] |
| Device registry to rollout | The confirmed version of each member | [ ] |
| Confirm window to rollout | A function that says whether a window is open, and one call when it ends | [ ] |
| Reload cause to the managed plan | The fact that the reload is a revert, or a commit on trial | [ ] |
| Reload to rollout worker | The pause that each preparation begins and that its publication or its refusal ends | [ ] |
| Rollout to web part | The three reads of `RolloutPart` dispatch `show fleet rollout` | [ ] |
| Admission reader to device | A device with nothing to serve gets fleet-2's answer with the reason "waiting for a rollout" | [ ] |

### Integration Points
- `ManagedServer.NotifyConfigChanged` schedules a device's push. Its worker constructs the message using `ManagedConfigService.BuildConfigChanged`.
- The fleet-1 registry supplies connectivity. Fleet-2 supplies group membership and bytes.
- Health reports from fleet-4 -- optional health gate between batches
- `ManagedListenerPlan` and `ApplyManagedListeners`
- Web -- `RolloutPart` of fleet-ui-2, drawn by fleet-ui-6. The waiting groups are drawn here
- fleet-2's answer for a device with no configuration, which keeps the session open

### Architectural Verification
- [ ] No bypassed layers (rollout uses existing config-changed path)
- [ ] No unintended coupling (non-rollout config-changed unaffected; `internal/component/managed/hub` imports no plugin server, as `no_server_import_test.go` requires)
- [ ] No duplicated functionality (orchestrates existing primitives)
- [ ] Zero-copy preserved where applicable

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis | If wrong | Validated by | Status |
|----|-----------|-------|----------|--------------|--------|
| A-1 | Every reader of a served version goes through the function installed as `ReadConfig`, once fleet-2 is built | fleet-2, "Resolver and catalogue" | A later-batch device learns the new version early | `TestAdmissionEveryReader` | unvalidated |
| A-2 | A fetch answered `current` means the device runs that version | `handleConfigFetchWithReason` compares the version the client reports as active | A lost ACK is counted as applied when it is not | `TestRolloutCurrentFetchCounts` | unvalidated |
| A-3 | An ACK is the device's final word on a version: `resync` is sent only after the full replay failed too | `internal/component/managed/client.go` | A first refusal is counted while the device still tries | `TestRolloutRejectKinds` | unvalidated |
| A-4 | The resolver can render a given template text for a member, not only the text of the catalogue | fleet-2, "Resolver and catalogue": its previous-catalogue render does this | The released text cannot be served, and each member needs a stored record first | `TestAdmissionReleasedText` | unvalidated |
| A-5 | A device that gets fleet-2's answer stays connected, also at its first start, when it has no configuration at all | fleet-2: a first start that gets that answer waits in the session instead of exiting | The first rollout of a new group finds its new devices offline: it pauses with "no connected devices" | `test/managed/fleet-staged-rollout.ci`, with a device that has no configuration | unvalidated |
| A-6 | Of the checks of templates and groups, the one that refuses a revert is fleet-2's strict load, and only for a text that a start alone accepts. Item 7 (AC-7) of `plan/release/fixes/spec-daemon-runtime-one-off-defects-4-hub-runtime.md` owns that limit, and no package here waits for it. The refusals that any reload can meet, such as a plugin's apply or a certificate, can fail a revert as well. They are no part of this assumption, and this design adds none | fleet-2, "A confirmed commit that corrects it" | A rule of the fleet templates refuses another revert, and an operator stays locked out | `TestManagedCommitWindow` for the reverts of this design. The test of item 7 must cover a refused template | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | After a reload stages a group of 4,096 members, `prepare`, `start` and a change of a label of a member wait until the worker has written the records | The measurement package 5 records | Each is refused with that reason, and a log line says when all records of the group are written. The reload itself never waits, and it can change the labels in the same commit |
| R-8 | The hub stops, or is replaced by a newer one, before the worker has written the group record of a newly staged group | The same log line | Each member decides by itself: one that confirmed what the hub now renders is served it, and the others wait and keep what they run |
| R-2 | An operator does not notice that a commit waits | `waiting-version` is set for days | The column, the log line, the waiting row of `show fleet rollout` with its command, the same row and the Needs attention line of the web page, the doctor finding, and `start automatic` |
| R-9 | A group with `start automatic` waits after a revert or an offline edit, and its operator expects the hub to start it | The waiting row with the reason of the hold | The same row, the web page and a doctor warning name the reason and the command. One `start` ends it |
| R-10 | An outcome of a reload does not end its pause, and no batch is released any more | A batch is due and nothing is released, with no reload in progress | A deferred drop in each place that can hold the plan. `TestManagedReloadPauseEnds` goes through every outcome |
| R-3 | Many offline devices take the set version at once when they return | Several refusals after completion | The connected batches came first. The operator sees the others as skipped, not applied |
| R-5 | After a hub restart, an automatic rollout starts when few devices are back, completes on those few, and admits the others unobserved | Many `skipped` rows in a rollout with actor `hub` | The reconnect wait of 120 seconds, twice the longest wait of a client. A device that is away longer is offline and is treated as such. A group where this matters uses `start manual` |
| R-4 | A device refuses because it is inside its own confirmed-commit window | `ack-reject`, with that reason in `ack-error` of `show fleet device` | It counts as failed, and `resume` offers the version again |
| R-6 | A device that waits with no version looks healthy, because it is connected | An empty version and a `problem` in `show fleet devices` for days | It is never counted as applied or as confirmed. The waiting row, doctor and the web page name its group and the command |
| R-7 | A device that is unhealthy only while it settles is not seen as such, and one that breaks after its report is not either | Alarms and `show fleet health` | The gate is one observation, not monitoring. Alarms go on as today |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| `request fleet rollout start group region-west target west-v2` | -> | Rollout state machine creates, sends batch 1 | `test/managed/fleet-staged-rollout.ci` |
| All devices in batch ACK ok | -> | Rollout proceeds to next batch | `test/managed/fleet-staged-rollout.ci` |
| Device in batch rejects config (> threshold) | -> | Rollout pauses automatically | `test/managed/fleet-staged-rollout.ci` |
| `request fleet rollout resume id <id>` | -> | Rollout continues from paused state | `test/managed/fleet-staged-rollout.ci` |
| Template commit on a staged group | -> | Admission reader and `waiting-version` | `test/managed/fleet-staged-rollout.ci` |
| Hub restart with a paused rollout | -> | Stored state and admission records | `test/managed/fleet-staged-rollout-restart.ci` |
| ACK with the gate on | -> | Settling, challenge on a ping reply, collection, echo, verdict | `test/managed/fleet-staged-rollout-health.ci` |
| Commit with `start automatic` | -> | Automatic prepare and start | `test/managed/fleet-staged-rollout-automatic.ci` |
| Abort in a group with `start automatic` | -> | Stored stop, waiting row, doctor finding | `test/managed/fleet-staged-rollout-automatic.ci` |
| Rollouts page of a fleet web build | -> | `RolloutPart` over the dispatcher | `internal/component/web/fleetui/rollout/source_test.go` |
| Rollouts tab and dashboard of a hub with a waiting group | -> | `WaitingGroups`, the Waiting section, the Needs attention line | `internal/component/web/fleetui/waiting_groups_test.go` |
| Fetch of a member with nothing to serve | -> | The admission reader's reason in fleet-2's answer | `test/managed/fleet-staged-rollout.ci` |
| Hub start with a refused template in a staged group | -> | Records kept, members served as before | `test/managed/fleet-staged-rollout-restart.ci` |
| `commit confirmed` on the hub, then its deadline | -> | `start` refused in the window, the revert accepted | `test/managed/fleet-staged-rollout-confirm.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | `request fleet rollout start group region-west target west-v2 batch-percent 20` | Rollout created in pending state, first batch notified |
| AC-2 | All devices in batch 1 send config-ack ok | Rollout proceeds to batch 2 |
| AC-3 | 2 of 5 devices in batch reject config (failure-threshold 10%) | Rollout transitions to paused; no more batches sent |
| AC-4 | `request fleet rollout resume id <id>` on paused rollout | Rollout retries current batch (or proceeds to next if operator chose to skip). (2026-12-27: the operator chooses to skip with `batch skip`; the default is `batch retry`) |
| AC-5 | `request fleet rollout abort id <id>` on an active rollout | The rollout records Aborted and releases no further devices. Its status still reports results of already admitted devices and identifies the operator stop after a hub restart. |
| AC-6 | All batches complete successfully | Rollout transitions to complete |
| AC-7 | `show fleet rollout` | Lists active and recent rollouts: group, progress (batch N/M), state, failure count |
| AC-8 | `show fleet rollout \| limit id <id>`, or `show fleet rollout <id>` (spelled `show fleet rollout id <id>` before 2026-12-27; the pipe follows the 2026-08-21 command ruling and grammar rule R10) | Detail: per-device status (pending/ack-ok/ack-reject/timeout), batch boundaries |
| AC-9 | Hub restarts during active rollout | Rollout state loaded from ZeFS; resumes from last persisted batch |
| AC-10 | Device in batch does not respond within timeout (default 120s) | Counted as failure; timeout configurable |
| AC-11 | Health gate enabled: the device acknowledged the exact admitted version | Only a health observation collected after that ACK can release the next batch. Retained pre-ACK health and a disconnected target leave it pending. A fresh degraded or down observation pauses the rollout. The health wait accommodates the configured Fleet-4 reporting cadence and distinguishes timeout from an unhealthy report |
| AC-12 | Group has 3 devices, batch-percent 50 | Batch 1: 2 devices, Batch 2: 1 device (minimum 1 per batch) |
| AC-13 | Direct config-changed (no rollout) | Still works immediately for non-rollout pushes |
| AC-14 | Rollout for group with no connected devices | Rollout transitions to paused with "no connected devices" reason |
| AC-15 | A later-batch device fetches while an earlier batch is paused, including after reconnect | The fetch still offers its previously admitted version. It first sees the rollout version when its batch is released. |
| AC-16 | A previous version's acknowledgement arrives or an admitted device acknowledges twice | Only the first matching result counts for that batch member. A device holding local edits reports the hold and keeps its configuration. |
| AC-17 | One member's template cannot be rendered | It is `not-rendered` with its problem, counts as failed in its batch, keeps its prior version, and is never counted as applied. The other members are released and reported as usual, and the batch passes or pauses by the rules under "Passing and pausing" |
| AC-18 | A template, group or label commit changes what members of a staged group would receive | No member is notified and none can fetch the new bytes. `show fleet assignment` shows the served `version` and the `waiting-version`. The same holds when that one commit also adds the `rollout` block, and when it corrects a template that no member could render: a member that had no version stays without one, with a `problem` that names the command. One exception: a member that has no version because the released text did not render for it gets that released text at once when a commit of a label makes it render, because that text is released to its group. A group without a `rollout` block is delivered at once |
| AC-19 | The hub stops between two admission writes of one batch, or after an ACK and before it is saved | After the start of an unfinished rollout, every member of the batch is admitted, no applied device is offered the version as new, and each result is found again or times out |
| AC-20 | A group has `start automatic` | One commit starts one rollout with actor `hub`. A hub restart before it started still starts it, unless that commit itself put the group under staging and the hub stopped before the new group record was written. When a revert or a start of the hub writes the record of a group new, with none before it, the hub starts no rollout of that group by itself: the group waits, with its reason and its command shown, until an operator starts a rollout or the template changes. After an abort, a failure or a forced completion the hub starts none, after a restart too, and not when a member is added, a label changes or a direct file is written. It starts one again when an operator has started a rollout, or when the template's text or the group's choice of template changes |
| AC-21 | A caller who may see or change only some members reads or acts, on every command surface and the web part | Reads show only visible devices and counts. A rollout with none is unknown to the caller. Each action is refused without edit authorization, full visibility and `config set` on every member. The actor is the caller |
| AC-22 | Force complete with one device finished, one admitted and one in an unstarted batch | The first two keep the new version and their results. The third is `skipped`, not started, and is served its prior version on reconnect and after a hub restart |
| AC-23 | A write of rollout state or of an admission record fails | The rollout pauses with the storage error, and no later batch is released before the state is saved. A reload writes no record before it is accepted. It is refused, unless it reverts a confirmed commit (AC-48), when it needs a write that an earlier publication or a start still owes. There are three cases: it stages a group while the end of the group's rollout or the removal of its earlier group record is owed; it puts a device into a group that is staged already while the removal or the replacement of that device's earlier record is owed; it changes what the released text gives a device whose record is owed. The same reload is accepted once the write is done |
| AC-24 | A reload removes a group, or its `rollout` block, during an unfinished rollout; another moves one member out of it | The first is refused with the abort command as its fix. The second is accepted, the member is `skipped`, and it is notified when its new group gives it other bytes |
| AC-25 | A bound is reached: texts, 128 unfinished rollouts, a second rollout in one group, a manifest or a rollout record that is or could become larger than 4 MiB, a member's text over 1 MiB | The command is refused with the bound and the fix, and nothing is stored in part or cut short. The text over 1 MiB is that member's problem |
| AC-26 | An offline member returns after a normal completion, and after an abort | After completion it takes the set version and is still not counted as applied by that rollout. After an abort it is served its prior version |
| AC-27 | Rollout answers, refusals, logs, audit entries, doctor rows and pages for a template with a `$9$` secret, also when the device's own refusal quotes a line of its configuration; and `delete data key` or `update data key` on a rollout key of a running hub | None shows configuration text. The two commands are refused |
| AC-28 | A client that does not know the challenge is in a gated rollout | It applies the configuration as today, times out as `no-confirmation` with the reason, and counts as failed. An ungated rollout of the same client completes |
| AC-29 | The template, a label or the membership changes between `prepare` and `start`, or the given digest differs | The whole start is refused, naming the devices. Nothing is released |
| AC-30 | An admission record cannot be decoded; a rollout record or its set cannot be decoded | The device has a `problem` and is not served the template's text in its place; other devices are answered. The rollout is `failed`. Doctor names each. When a group record cannot be decoded, a member with its own record is still served it, a member with none is served no version, and the hub starts no rollout there by itself. An operator's `start` there replaces the group record and changes nothing that a member outside a released batch is served, also when the hub stops between two of its writes |
| AC-31 | A reload that adds a `rollout` block to a group is refused, the template then changes and is delivered, and a later reload adds the block | The members are held at the version they were served last, never at the one of the refused reload |
| AC-32 | `start automatic`: v1 is delivered, the rollout of v2 is aborted after one batch, then v1 is committed again | The hub starts a rollout of v1 with an id of its own. The devices that took v2 are in its batches and return to v1. The devices that confirmed v1 are `unchanged` |
| AC-33 | A rollout starts of a version that members are already served: one confirmed it, one refused it, one held, one timed out | Only the first is `unchanged`. The others are in a batch, their rows say `not-confirmed` until they confirm, and none is counted or drawn as applied before its own ACK or `current` fetch. When every member confirmed the version, `start` is refused, because there is nothing to roll out |
| AC-34 | One device of a batch does not answer its notice, whatever order the workers pick the names in | Every other member has its full `ack-timeout` after its own notice ended. A member whose notice never got a turn times out, counted from the stated notice limit, and the text says that the hub could not notify it |
| AC-35 | Health gate on: after its ACK a device reports `down` while its sessions come back, and `healthy` later | The first report is stored and decides nothing. The report that answers the challenge, sent after the settling time, passes the member. All of it fits in the least `health-timeout` |
| AC-36 | A device is declared in a staged group, or declared again after it was removed, while a rollout runs or after one was aborted | It is served the group's released text, never the text of the unfinished or aborted rollout |
| AC-37 | The `rollout` block is added while the hub is stopped, with and without a change of the template in the same edit | Without a change the members are served what they confirmed. With one, a member that itself confirmed the new text is served it, and no other member is: each of those keeps the configuration it runs and waits, and doctor names the group and the command. The same holds when the edit goes back to an older text that one offline member still confirms. With `start automatic` the hub starts no rollout of the group by itself, in any of these cases |
| AC-38 | A group waits and nothing will start its rollout: `start manual`, a stopped rollout, a refused automatic start | `show fleet rollout` has a row for it with the reason and a command that can be typed as it stands, and doctor has a finding, on a stopped hub too |
| AC-39 | The hub restarts with an automatic rollout due, and its devices come back within 60 seconds | It starts none before every member is connected or 120 seconds have passed, and none while no member to release is connected |
| AC-40 | An admission write fails in the middle of a release, and the operator aborts | The members that were admitted keep the set version. The others are `skipped`, not started, and are served their prior version, after a hub restart too. An abort that cannot be saved is refused, and the rollout stays paused |
| AC-41 | A member has a direct file, or gets one during a rollout | It has no admission record, is delivered its file at once, and is `skipped` with the reason direct configuration |
| AC-42 | The admission or group records cannot be written when the hub starts | The listeners serve. Each member is served its last admitted version or the released text, never the template's present text, and doctor reports the failure |
| AC-43 | A connected member of a staged group has nothing to be served, one with a running configuration and one with none | Each fetch gets fleet-2's answer with the reason "waiting for a rollout". The device keeps its session and what it runs. It shows as connected, with an empty version, its waiting version and a `problem` that names the command. In a rollout it is in a batch and not confirmed, and the release reaches it on the session it has |
| AC-44 | A group waits, and a user opens the estate dashboard and the Rollouts tab of the web page | The tab shows the group, how many devices wait, the reason and the command that starts it, with the same words as `show fleet rollout`. The Needs attention card counts it unless the hub starts it by itself. A filter does not hide it, and a user sees only what the command line shows that user. A missing or failing rollout part is shown as such, never as nothing waiting |
| AC-45 | The hub starts and refuses the template of a staged group, or a member's group reference, with and without an unfinished rollout; the text is then corrected and reloaded | No admission or group record is removed and no rollout becomes `failed`. With the template refused, each member is served its admitted version or the released text. A member whose reference is refused is served no version, and its admitted version again after the reload. None is ever served the template's present text without a rollout |
| AC-46 | A confirm window of the hub's configuration is open, and a rollout is asked for by command, by the web page's command and by `start automatic`; the window then ends by accept, by abort and by its deadline; or the hub restarts inside it | `start` is refused, says why, and names `commit accept` and `commit abort`. `prepare` works. Automatic start begins none in the window and looks again when it ends, also when the event of that end was lost: after an accept it starts the rollout, after a revert it judges the earlier text. A group that the commit on trial took out of staging, also one that a second commit on trial staged again, is not started by itself after the revert or after the restart. After the restart the earlier text counts. No member of a group that was staged before the commit, or that the commit staged, was given the text on trial |
| AC-47 | A rollout runs, and a confirmed commit changes the template's text and moves a member; then the commit is reverted | The rollout goes on with its set through both. The new text reaches no device. The member that moved out and back is `skipped` and served the group's released text. A confirmed commit that removes the group or its block is refused, so its revert never meets that rollout without its group |
| AC-48 | A reload reverts a confirmed commit: with an unfinished rollout whose group or block the earlier text does not have, with a record that cannot be written, and with a group that comes back under staging | No rollout rule refuses the reload in any of them. In the first case the rollout becomes `failed`, with the reason in its record, the log and the audit trail, after a restart too, and releases nothing more. In the others the members keep the version they are served, and doctor names what is not saved. In the last case, with `start automatic`, the hub starts no rollout of the group by itself, whether a rollout was stopped before the trial or not, and the listing says why |
| AC-49 | A batch of 4,096 members is released, and a hub with 4,096 staged members starts without their records | An action asked for during the release is begun, or withdrawn with that answer, within 30 seconds. `abort` leaves the members not yet reached on their prior version. The listeners of the starting hub serve before the records are written, and what they serve does not change while they are |
| AC-50 | A backup of the whole store, taken while a rollout ran, while one was paused and after one was aborted, is restored | The first goes on after the reconnect wait, the second waits for `resume`, and the third starts nothing by itself. No device outside a released batch is served the set version |
| AC-51 | `prepare` for a group with offline members, one that cannot be rendered and one that runs the version already, with and without `batch-percent` | The answer has the number and the names of the offline members, and the batches with their sizes. A `start` right after it, with the same share, makes the same batches |
| AC-52 | A reload is in its apply while a batch falls due, and the reload moves a member of that batch to another staged group. The reload is then published, refused, runs into its timeout, or panics | No member is released and no rollout starts before the reload has ended, and `start` is refused with that reason. A member released before keeps its deadline. After the publication the moved member is `skipped` and is served what its new group gives it, and at no moment the set version. When the same reload stages the new group, that is the version the member was served before, also when the write of its record for the batch was running as the reload began. A fetch during the reload gets that version too. The others are released. After every other outcome the whole batch is released |

A force-completion test must distinguish all three groups: a device already finished, a device already admitted and a device in an unstarted batch. Check the last device’s served version on reconnect and after hub restart as well as the final rollout report.

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestExtractHubGroupRollout` | `internal/component/config/loader_extract_rollout_test.go` | The block, its defaults and its bounds | |
| `TestRolloutKeysPrivateAndProtected` | `internal/component/config/storage/cli/data_rpc_test.go` | AC-27: the two data commands refuse each family | |
| `TestRolloutPersist` | `internal/component/managed/hub/rollout_store_test.go` | State survives reload from ZeFS | |
| `TestRolloutStoreBounds` | `internal/component/managed/hub/rollout_store_test.go` | AC-25: texts, records, eviction of the oldest ended one, leftovers removed, an oversized record unreadable | |
| `TestAdmissionReader` | `internal/component/managed/hub/managed_admission_test.go` | Every row of the "Served" table; AC-30 for one device | |
| `TestAdmissionEveryReader` | `internal/component/managed/hub/managed_admission_test.go` | AC-15, AC-18: fetch, notice, chain, registry, base reader and alarm agree on the admitted version | |
| `TestAdmissionStartReconcile` | `internal/component/managed/hub/managed_admission_test.go` | What each member is served is decided before the listeners serve. The writes and removals follow and change none of it | |
| `TestAdmissionDirectWrite` | `internal/component/managed/hub/managed_admission_test.go` | AC-13 for a staged member; AC-41: the record is removed and none is created | |
| `TestAdmissionReleasedText` | `internal/component/managed/hub/managed_admission_test.go` | AC-36: a new and a re-declared device; a text that does not render; no released text; a label change does not alter the bytes of a member that had no record. The exception of AC-18: a label that makes the released text render for a member with no version | |
| `TestAdmissionStagedWhileStopped` | `internal/component/managed/hub/managed_admission_test.go` | AC-37: no change; a change that no member confirmed; a mixed group, in which one member confirmed the new text and is alone in being served it; an edit back to an older text that only one long offline member confirms; the released text in each case, and for a device that joins; the first rollout, with the confirmed member `unchanged` and one whose ACK was lost in a batch; a second start and a start cut short before the group record; member records whose group record was never written | |
| `TestAdmissionStartSteps` | `internal/component/managed/hub/managed_admission_test.go` | AC-49: the start with a slow store; a record with another staging mark does not count | |
| `TestAdmissionStartUnreadableGroup`, `TestAdmissionStartWriteFails` | `internal/component/managed/hub/managed_admission_test.go` | AC-30 for a group record; AC-42 | |
| `TestAdmissionWaitingAnswer` | `internal/component/managed/hub/managed_admission_test.go` | AC-43: the reason for each "no version" row, the session kept, the confirmed version unchanged, and the release on that session | |
| `TestAdmissionStartRefusedTemplate` | `internal/component/managed/hub/managed_admission_test.go` | AC-45: every row of the table of refusals, and the reload that corrects it | |
| `TestDeviceConfirmedVersion` | `internal/component/managed/hub/managed_registry_confirmed_test.go` | AC-33: every row of the confirmed-version table, and a record of an earlier hub | |
| `TestDivergenceAdmittedVersion` | `internal/component/managed/cmd_divergence_rollout_test.go` | Show, revert and the stopped hub use the admitted version | |
| `TestReloadServedVersions` | `internal/component/managed/hub/managed_admission_test.go` | AC-18 with its two added cases, AC-24, AC-31: affected clients, refusal, a refused candidate that leaves the store unchanged. A decision keeps versions and the bytes of no member, but for an answer of an external provider and the bytes kept from before a running write; the bytes made again for a fetch and for the write are those of the version; bytes with another hash are neither served nor written | |
| `TestAssignmentWaitingVersion` | `internal/component/managed/cmd_templates_test.go` | AC-18: the column, and a held device whose template no longer renders | |
| `TestRolloutStateMachine` | `internal/component/managed/hub/rollout_test.go` | State transitions: pending -> rolling -> complete, and every refused one | |
| `TestRolloutPauseOnFailure` | `internal/component/managed/hub/rollout_test.go` | Pause when failure exceeds threshold; equal to it does not pause; a batch with no applied member does | |
| `TestRolloutResume` | `internal/component/managed/hub/rollout_test.go` | Resume from paused state, retry and skip | |
| `TestRolloutAbort` | `internal/component/managed/hub/rollout_test.go` | An operator abort persists the Aborted state and releases no further batch | |
| `TestRolloutBatchPartition` | `internal/component/managed/hub/rollout_test.go` | Correct batch sizing with minimum 1, never more than 100 batches | |
| `TestRolloutNotRendered` | `internal/component/managed/hub/rollout_test.go` | AC-17 | |
| `TestRolloutTimeout` | `internal/component/managed/hub/rollout_worker_test.go` | Device timeout counted as failure; a late ACK replaces it | |
| `TestRolloutNoticeClock` | `internal/component/managed/hub/rollout_worker_test.go` | AC-34: a stalled device picked first, in the middle and last; a push already running at release; a disconnect; a notice with no turn; the limit computed from the worker count and the push limit | |
| `TestRolloutUnchangedConfirmed` | `internal/component/managed/hub/rollout_worker_test.go` | AC-33 | |
| `TestRolloutAnswerFixedText` | `internal/component/managed/hub/rollout_worker_test.go` | AC-27: a refusal that quotes a secret leaves none of it in the record or the answer | |
| `TestRolloutStateLimit` | `internal/component/managed/hub/rollout_store_test.go` | AC-25: the largest reachable size is refused at start, one below it is stored whole after every member settled | |
| `TestRolloutAuditSource` | `internal/component/managed/hub/rollout_worker_test.go` | A new template text is committed and batch 1 is released. Each fetch here names no version, because a fetch answered `current` adds no entry. A held member that fetches is audited with the old hash and no id of this rollout. A released member has the new hash and the rollout id in its push and in its fetch. A fetch while the record of a member is being written has the old hash. A device with a direct file has none of the three fields. No entry holds template text | |
| `TestRolloutDirectFileNoRecord` | `internal/component/managed/hub/rollout_worker_test.go` | AC-41: a direct file written between the start and the release | |
| `TestRolloutReleasedText` | `internal/component/managed/hub/rollout_worker_test.go` | A normal completion moves the released text; abort, force and failure do not; a member still served the old text gets its record first | |
| `TestRolloutAbortMidRelease` | `internal/component/managed/hub/rollout_worker_test.go` | AC-40, with a restart at each step of a stop | |
| `TestRolloutRejectKinds`, `TestRolloutCurrentFetchCounts`, `TestRolloutDuplicateAck` | `internal/component/managed/hub/rollout_worker_test.go` | AC-16 and the "Results" rules, over real sessions | |
| `TestRolloutStaleSet` | `internal/component/managed/hub/rollout_worker_test.go` | AC-29 | |
| `TestRolloutNoConnectedDevices` | `internal/component/managed/hub/rollout_worker_test.go` | AC-14: paused with that reason; `resume` goes on once one is connected | |
| `TestRolloutActionWait` | `internal/component/managed/hub/rollout_worker_test.go` | A second waiting action is refused, and a wait ends after its limit | |
| `TestRolloutPausedByReload` | `internal/component/managed/hub/rollout_worker_test.go` | AC-52: a reload is held in its apply while a batch falls due, and moves a member of it. Published and refused; two overlapping reloads; a record write that runs when the pause begins, with the member moved, still there, and with a stop of the hub before the pause ends. The same running write with the member moved to a group that the same reload stages: a fetch during the pause and one after the publication get the earlier version, its new record holds it, and when a reload is refused after that write the set version comes in force. An abort during the pause, with the reload published and the member staying: it is released. A member held at the released text of a group whose record is replaced or removed before the write; the deadline of a member released before; `start` refused and `resume` taken; automatic start after a refused reload; a completion that begins again at its first step; a completion whose group record is being written as the pause begins, with a reload that brings in a member served the old released text: that member has its record before the new text comes in force. A record write that runs across two overlapping pauses, where the first publication moves the member out and the second puts it back: the write stays dropped, the member is `skipped`, and it is never served the set version | |
| `TestManagedReloadPauseEnds` | `cmd/ze/hub/managed_reload_pause_test.go` | AC-52 through `runReloadContext`: a preparation that refuses or panics, a later refusal, the timeout, a panic in the apply, a publication that returns early, and a restore that recovers in the background, by its accept and by its reject. `complete` returns after its time limit while its accept is held: the pause goes on until the accept has published the plan. A SIGHUP that prepares between the promotion and the publication of an earlier reload: its decision is built again, and it is accepted, or refused with nothing published. After each one the worker releases | |
| `TestAdmissionHubUpgrade` | `internal/component/managed/hub/managed_admission_test.go` | A changed render sends nothing and shows as waiting; full replay with no base | |
| `TestRolloutForceComplete`, `TestRolloutOfflineMembers` | `internal/component/managed/hub/rollout_worker_test.go` | AC-22, AC-26 | |
| `TestRolloutRestartMidRelease`, `TestRolloutStorageFailure` | `internal/component/managed/hub/rollout_worker_test.go` | AC-19, AC-23; AC-30 for a rollout. The second also: a `start`, and a normal completion, in a group whose record cannot be read, with a stop of the hub and a failed write before each write, a member with no version, a member whose reference was refused, a reload during the writes, a `start` with nothing to roll out, and an abort. Each time it checks what every member is served after the next start, and whether the group record can be read then | |
| `TestRolloutStartRefusedReference` | `internal/component/managed/hub/rollout_worker_test.go` | AC-45: an unfinished rollout with a refused template, a refused member and a missing group | |
| `TestRolloutWorkerStops` | `internal/component/managed/hub/rollout_worker_test.go` | `Stop` joins the worker with a rollout in progress | |
| `TestRolloutReleaseSteps` | `internal/component/managed/hub/rollout_worker_test.go` | AC-49: a release over a slow store takes results and an action between two steps; `abort` in the middle; `pause` finishes the batch; an action during a completion | |
| `TestRolloutRestoredBackup` | `internal/component/managed/hub/rollout_worker_test.go` | AC-50, all three cases | |
| `TestRolloutStartInCommitWindow` | `internal/component/managed/hub/rollout_window_test.go` | AC-46: `start` refused with its fix, `prepare` allowed, and a start and a commit at the same moment in both orders. A window with a number and no status, as while its first commit applies: refused with the text for that case, with no empty name and no zero time | |
| `TestRolloutAutomaticCommitWindow` | `internal/component/managed/hub/rollout_window_test.go` | AC-46: accept, abort, deadline, a lost event, and an end reported before the number goes back to 0 | |
| `TestRolloutConfirmedCommitRunning` | `internal/component/managed/hub/rollout_window_test.go` | AC-47, every row of the table of commits on trial. The last sentence of AC-46: a group that stays staged gives no member the text on trial. Its exception: a commit that changes the template and removes the block, or the group, sends at once what fleet-2 answers | |
| `TestReloadRevertNeverRefused` | `internal/component/managed/hub/rollout_window_test.go` | AC-48: every row of the table of refusals that this design adds, the same candidates refused when the reload is no revert, and the end of the rollout when its state cannot be saved. With a slow store and with one that refuses every write, a revert is accepted and its preparation writes nothing | |
| `TestReloadRecordOrder` | `internal/component/managed/hub/managed_admission_writes_test.go` | AC-48, AC-23: every row of the table of stops under "What a reload writes", with a stop of the hub before each write and after the last, and with each write failing. For each member it checks the text served after the next start, and that this text is released to it or runs on it. Also: a member on the version of an aborted set whose group a revert brings back; a refused reload that moves such a member to a new staged group, after which the store is byte for byte as before; a stop inside a confirm window; a second reload before the worker has finished; a step that fails and holds back the later ones; an edit made with the hub stopped after step a and before step b, which brings the earlier records back. For each row and each stop it also checks the hold: a new group record of a revert or a start has one, that of an ordinary commit has none, and an earlier record that is served keeps its stop | |
| `TestReloadOwedWriteRefused` | `internal/component/managed/hub/managed_admission_writes_test.go` | AC-23: each row of the table of refusals for an owed write, with a write that waits and with one that failed. The refusal names the group or device and the storage error, the same reload is accepted once the write is done, and a revert is accepted in each case. A revert ended a running rollout and `failed` is not saved: a reload that stages the group is refused, and no batch is released after a restart | |
| `TestAdmissionWriteRetry` | `internal/component/managed/hub/managed_admission_writes_test.go` | A failed write is tried again after 30 seconds with no publication and no start, on a shortened timer. Until it succeeds `prepare` and `start` are refused with the storage error, and after it they are accepted. They are refused too between a publication that stages the group and its group record. In a group staged before, they do not wait for a member record that is owed and has not failed, and the release replaces it | |
| `TestManagedCommitWindow` | `cmd/ze/hub/managed_rollout_window_test.go` | AC-46, AC-48 with the real window: the cause reaches the plan, the deadline reverts, a restart inside the window, a daemon stop with the window open | |
| `TestRolloutPrepareBatches` | `internal/component/managed/cmd_rollout_test.go` | AC-51; `batch-percent` 0 and 101 are refused, 1 and 100 accepted | |
| `TestRolloutHealthGate` | `internal/component/managed/hub/rollout_health_test.go` | Pre-ACK or delayed old health, wrong target version, disconnect and an old session stay pending. Matching fresh healthy passes and fresh down or degraded pauses. | |
| `TestRolloutHealthSettling` | `internal/component/managed/hub/rollout_health_test.go` | AC-35: a `down` report inside the settling time decides nothing; no challenge before its end nor on an ACK reply; the worst case fits the least `health-timeout` | |
| `TestHealthChallengeEcho` | `internal/component/managed/report_test.go` | The client collects after it read the challenge, keeps the interval, and sends no field without one | |
| `TestGateFieldsCompatibility` | `pkg/fleet/report_test.go` | AC-28 on the wire: old and new peers in both directions; a malformed challenge | |
| `TestRolloutCommandAuthorization`, `TestRolloutRows` | `internal/component/managed/cmd_rollout_test.go` | AC-7, AC-8, AC-21, AC-27 | |
| `TestRolloutAutomaticStart` | `internal/component/managed/hub/rollout_automatic_test.go` | AC-20: one commit, one rollout, and the last digest after its record was evicted | |
| `TestRolloutAutomaticHold` | `internal/component/managed/hub/rollout_automatic_test.go` | AC-20, AC-37, AC-46, AC-48: every row of the table of events after a stop, with a restart between, for an abort, a failure and a forced completion. Every row of the table of writers. An aborted rollout, then a commit on trial that removes the block, and one that removes the group, then the revert, with a restart of the hub after each step and each write: the hub starts nothing. The same with a second commit on trial that adds the block again. An accept, after which it starts, and a stop before the hold is taken out. A block added with the hub stopped. An ordinary commit that stages the group is not held. A changed template and an operator's `start` each end the hold | |
| `TestRolloutReturnToEarlierTemplate` | `internal/component/managed/hub/rollout_automatic_test.go` | AC-32: v1, v2 aborted, v1, with the record of the first v1 still stored; unique ids | |
| `TestRolloutAutomaticReconnectWait` | `internal/component/managed/hub/rollout_automatic_test.go` | AC-39 | |
| `TestRolloutWaitingRows` | `internal/component/managed/cmd_rollout_waiting_test.go` | AC-38: each reason, that of a hold included, their order, a command that parses, and the device scope | |
| `TestDoctorRollout`, `TestDoctorRolloutWaiting` | `internal/component/managed/doctor_rollout_test.go` | The three codes, on a stopped hub too; AC-38 with its severities, and no finding for a group that waits only for a connection | |
| `TestManagedRuntimeRollout` | `internal/component/plugin/doctor/check_managed_runtime_rollout_test.go` | A pause, an admission and a group record that could not be saved are shown by the running hub | |
| `TestRolloutPartAnswers` | `internal/component/web/fleetui/rollout/source_test.go` | Mapping, with `unchanged` and an unconfirmed device never Applied; `Rollouts` answers no waiting row and `WaitingGroups` answers each one with its reason and command (AC-44); bounds, unknown id, caller's rights, no part in a sample build | |
| `TestWaitingGroupsPage`, `TestWaitingGroupsAttention` | `internal/component/web/fleetui/waiting_groups_test.go` | AC-44: the section, a filter that does not hide it, no section when nothing waits, the count without the groups the hub starts, a missing and a failing part | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `fleet-staged-rollout` | `test/managed/fleet-staged-rollout.ci` | A commit waits; prepare and start; devices ACK, rollout completes; also: a device rejects and the rollout pauses, is resumed, and another is aborted; a new staged group whose device has no configuration stays connected and gets its first one from the rollout | |
| `fleet-staged-rollout-restart` | `test/managed/fleet-staged-rollout-restart.ci` | The hub restarts while a rollout is paused; a later-batch device still gets its prior version; force complete, restart, and it still does; a restart with the template refused leaves every device on its version | |
| `fleet-staged-rollout-health` | `test/managed/fleet-staged-rollout-health.ci` | A pre-ACK healthy report cannot release a health-gated batch until a matching fresh reading arrives | |
| `fleet-staged-rollout-automatic` | `test/managed/fleet-staged-rollout-automatic.ci` | One commit starts one rollout; an aborted one stays aborted after a restart | |
| `fleet-staged-rollout-confirm` | `test/managed/fleet-staged-rollout-confirm.ci` | An operator makes a confirmed commit on the hub that adds the block and changes the template; a rollout is refused; nobody accepts, the hub reverts, and no device got the new text | |

## Files to Modify
- `internal/component/plugin/yang/ze-plugin-conf.yang` -- the `rollout` block of a group (package 1)
- `internal/component/config/loader_extract.go` and `internal/component/plugin/types.go` -- read the block into the hub configuration; the schema alone judges its values (package 1)
- `pkg/zefs/keys.go` -- the five rollout key families, their bounds, and the protected-key test (package 2)
- `internal/component/config/storage/cli/data_rpc.go` and `internal/component/config/storage/cli/data_rpc_test.go` -- a running hub refuses to delete or overwrite a rollout key, as it does for the audit keys (package 2)
- `cmd/ze/hub/managed_server.go` -- put the admission reader in front of the installed `ReadConfig` function (package 3); take the cause of the reload and the confirm window, and pass both on (package 15)
- `cmd/ze/hub/main.go` and `cmd/ze/hub/main_reload.go` -- hand the managed server the window made at start and the end of a window; hand `prepareManagedReload` the context of the reload (package 15). `runReloadContext` is its only caller outside tests. In `main_reload.go` also the deferred drop of the plan, which does nothing once the plan was handed over, its drop in the accept and the reject that a restore runs, and the step before the promotion that waits for an earlier plan and builds the decision again (package 5)
- `cmd/ze/hub/filter_restore.go` -- `complete` and `recoverSelection`: the accept or the reject they run owns the plan and the end of the pause, also after they have returned (package 5)
- `cmd/ze/hub/managed_server_test.go` -- its five calls of `prepareManagedReload(root, srv)` and `prepareManagedReload(editor.Tree(), srv)` do not compile with the new signature. Each gets the context of an ordinary reload, and no expectation changes (package 15). On 2026-12-27 `gopls references` finds these five calls and the one in `cmd/ze/hub/main_reload.go`, and no other
- `internal/component/managed/hub/managed.go` -- the reason "waiting for a rollout" in the fetch answer that fleet-2 adds (package 3)
- `internal/component/managed/hub/managed_serve.go` -- start reconciliation, dropping the record on a direct write, and starting and stopping the worker (package 3); hand fetches, finished notices and ACKs to the worker, and name the rollout id in the push and fetch entries (package 7); the challenge on ping replies (package 9)
- `internal/component/managed/hub/managed_registry.go` -- the durable field `confirmed-version` and its changes in `recordFetch` and `recordAck` (package 2); hand a matching health report to the gate (package 9)
- `internal/component/managed/cmd_divergence.go`, `internal/component/managed/cmd_divergence_show.go` and `internal/component/managed/doctor.go` -- read the served version through the admission reader (package 4); the rollout findings in `doctor.go` (package 12)
- `internal/component/managed/hub/managed_apply.go` -- the decision about records and served versions in the reload plan, handing it to the worker at publication, the pause of the worker with its end at publication or drop, the order of two overlapping plans, and the refusals for an unfinished rollout and for an owed write (package 5); a revert, which no rollout rule refuses, and the end of a rollout that lost its group (package 15)
- `internal/component/managed/hub/fleet_report.go` -- store a health report without the two gate fields (package 9)
- `pkg/fleet/envelope.go`, `pkg/fleet/report.go` and `pkg/fleet/report_test.go` -- the optional challenge on a reply, and its echo with the applied version on a health report (package 9)
- `internal/component/managed/client.go`, `internal/component/managed/report.go` and `internal/component/managed/report_test.go` -- read the challenge, collect again, echo it (package 9)
- `internal/component/managed/yang/ze-managed-cmd.yang`, `internal/component/managed/register.go` and `internal/component/managed/limit_keys.go` -- the seven commands (package 10)
- `internal/component/managed/hub/audit.go` and `internal/component/managed/hub/doctor_codes.go` -- the audit types and the three doctor codes (package 12)
- `internal/component/managed/hub/managed_doctor.go` and `internal/component/plugin/doctor/check_managed_runtime.go` -- publish the worker's findings and report them in the runtime phase (package 12)
- `internal/component/config/yang/coreyang/ze-types.yang` -- the two percentage types (package 1)
- `internal/component/web/fleetui/source_config.go`, `internal/component/web/fleetui/state.go` and `internal/component/web/fleetui/component_view.go` -- `WaitingGroup`, `WaitingGroupsMax` and the read of the part; result words and tones for a failure that is not a refusal, for a skipped device and for an unchanged one (package 13)
- `internal/component/web/fleetui/handler_rollouts.go`, `internal/component/web/fleetui/page_rollouts.templ` and its generated `internal/component/web/fleetui/page_rollouts_templ.go` -- the Waiting section of the Rollouts tab (package 13)
- `internal/component/web/fleetui/summary.go` and `internal/component/web/fleetui/handler_dashboard_cards.go` -- the Needs attention line, its link and the text of an empty card (package 13)
- `internal/component/web/fleetui/sample/source.go` and `internal/component/web/fleetui/sample/rollout.go` -- a waiting group in the sample estate (package 13)
- `internal/component/web/fleetui/fixture_source_test.go`, `internal/component/web/fleetui/dashboard_test.go`, `internal/component/web/fleetui/manage_test.go`, `internal/component/web/fleetui/register_test.go`, `internal/component/web/fleetui/summary_test.go`, `internal/component/web/fleetui/links_test.go`, `internal/component/web/fleetui/sample/source_test.go` and `internal/component/web/fleetui/sample/estate_test.go` -- the third read of `RolloutPart` (package 13; see "Tests that the third read breaks")
- `internal/component/web/fleetui/golden_dashboard_test.go` and `internal/component/web/fleetui/golden_manage_test.go`, with the estate dashboard, the attention card and the Rollouts tab under `internal/component/web/fleetui/testdata/golden/` -- the new line and section, where the sample estate draws them (package 13)
- `docs/architecture/fleet-config.md` -- the YANG table (package 1), the confirmed version and the local commit that the hub learns of at the next fetch (package 2), admission, released text, the device that waits and the figure of a start (package 3), reload with its figure and the pause of the worker (package 5), batches, results, the notice clock, the rollout id in a push and a fetch entry, and the figure of a release (package 7), restart and a restored backup (package 8), the hub's own confirm window (package 15), the health gate (package 9), automatic start and the waiting group (package 11), audit (package 12)
- `docs/architecture/zefs-format.md` -- the key table (package 2)
- `docs/architecture/config/syntax.md` -- the `rollout` block, beside fleet-2's group (package 1)
- `docs/architecture/api/commands.md` -- the count and table of "Managed Config RPCs" (package 10)
- `docs/architecture/doctor-and-health-checks.md` -- the managed checks table (package 12)
- `docs/architecture/fleet-interface.md` -- the result words of a rollout device and the waiting groups (package 13)
- `docs/guide/fleet-config.md` -- the `rollout` block, what waits and the four limits (package 5; the fourth, on automatic start, package 11); how to run, pause and end a rollout, a commit made on the device, and a backup taken during a rollout (package 10); no start during a confirmed commit (package 15); automatic start and a group that waits (package 11); the troubleshooting table (package 12)
- `docs/guide/command-reference.md` -- the `waiting-version` column (package 5); the seven commands (package 10)
- `docs/guide/command-catalogue.md` -- regenerated, never edited by hand (package 10)
- `docs/guide/audit.md` -- the rollout id in a push and a fetch entry (package 7); the rollout audit types (package 12)
- `docs/features/fleet-management.md` -- the count of audit types (package 12); a bullet for staged rollout (package 14)
- `features/fleet-management.md` -- the feature entry and its real-path tests (package 14)

Three files that fleet-2 creates are changed as well once they exist: its `managed_template.go` (package 3: it renders a given template text for a member; package 4: the store-only resolver behind the reader; package 5: the waiting version), its `cmd_templates.go` and its `cmd_templates_test.go` (package 5, the `waiting-version` column). The reason code goes where fleet-2 declares the codes of its answer (package 3).

#### Tests that the third read breaks

| Test source in `internal/component/web/fleetui` | What breaks |
|-------------------------------------------------|-------------|
| `testSource` in `fixture_source_test.go` | It embeds a source that is nil, so it still compiles, and a page that asks for the waiting groups panics. It needs the read |
| `dashboardTestSource` in `dashboard_test.go`, and `namedSource` in `register_test.go`, which embeds it | The same, on the estate dashboard |
| `manageSource` in `manage_test.go`, used by the Rollouts tab | The same, on that tab |
| `summary_test.go` | It calls `NeedsAttention` with two arguments. The waiting groups are a third |
| `links_test.go`, `sample/source_test.go`, `sample/estate_test.go`, `golden_dashboard_test.go`, `golden_manage_test.go` | They draw or count the sample estate, which gains a waiting group |

These names are those of 2026-12-27. fleet-ui-2 moves `Rollouts` into `RolloutPart` first, so package 13 looks them up again. No expectation is loosened: each gains the new section or line.

## Files to Create
- `internal/component/config/loader_extract_rollout_test.go` -- unit tests of the block
- `internal/component/managed/hub/managed_admission.go` and `internal/component/managed/hub/managed_admission_test.go` -- admission records, the released text and the reader
- `internal/component/managed/hub/managed_admission_writes.go` and `internal/component/managed/hub/managed_admission_writes_test.go` -- the worker and the record writes it owes: their order, their steps and the timer of a failed one (package 3 for a start, package 5 for a reload, package 15 for the state of an ended rollout and for a revert)
- `cmd/ze/hub/managed_reload_pause_test.go` -- the end of the pause in every outcome of a reload (package 5)
- `internal/component/managed/hub/managed_registry_confirmed_test.go` -- the confirmed version of a device
- `internal/component/managed/cmd_divergence_rollout_test.go` -- divergence against an admitted version
- `internal/component/managed/hub/rollout_store.go` and `internal/component/managed/hub/rollout_store_test.go` -- version sets, rollout records, group records, bounds and eviction
- `internal/component/managed/hub/rollout.go` and `internal/component/managed/hub/rollout_test.go` -- the state machine: partition, counting, transitions. No storage and no clock of its own
- `internal/component/managed/hub/rollout_worker.go` and `internal/component/managed/hub/rollout_worker_test.go` -- prepare, start, release, result intake, notice clock, endings, restart
- `internal/component/managed/hub/rollout_automatic.go` and `internal/component/managed/hub/rollout_automatic_test.go` -- automatic start, the stop, the hold, and why a group waits
- `internal/component/managed/hub/rollout_health.go` and `internal/component/managed/hub/rollout_health_test.go` -- challenges and the health verdict
- `internal/component/managed/hub/rollout_window.go`, `internal/component/managed/hub/rollout_window_test.go` and `cmd/ze/hub/managed_rollout_window_test.go` -- the hub's own confirm window and its revert
- `cmd/ze/hub/register_rollout_settling_zetest.go` -- in a test build only, shortens the settling time through a private test setting, as `cmd/ze/hub/register_boot_record_hold_zetest.go` sets its hold
- `internal/component/managed/cmd_rollout.go` and `internal/component/managed/cmd_rollout_test.go` -- the seven commands
- `internal/component/managed/cmd_rollout_waiting_test.go` -- the rows of the groups that wait
- `internal/component/managed/doctor_rollout_test.go` and `internal/component/plugin/doctor/check_managed_runtime_rollout_test.go` -- the doctor findings
- `internal/core/audit/action_fleet_rollout.go` -- the audit actions of the six `request` commands
- `internal/component/web/fleetui/rollout/register.go`, `internal/component/web/fleetui/rollout/source.go` and `internal/component/web/fleetui/rollout/source_test.go` -- the operational `RolloutPart` over the dispatcher
- `internal/component/web/fleetui/waiting_groups_test.go` -- the Waiting section and the Needs attention line
- `cmd/ze/hub/register_fleet_ui_rollout.go` -- link the operational part in a real fleet web build, and not in a sample build
- `test/managed/fleet-staged-rollout.ci`, `test/managed/fleet-staged-rollout-restart.ci`, `test/managed/fleet-staged-rollout-health.ci`, `test/managed/fleet-staged-rollout-automatic.ci` and `test/managed/fleet-staged-rollout-confirm.ci` -- functional tests

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema | Yes | `internal/component/plugin/yang/ze-plugin-conf.yang`, `internal/component/managed/yang/ze-managed-cmd.yang` |
| YANG validation constraints | Yes | The ranges under "Model" and the bounds of the action leaves |
| Custom validation | Yes | The reload refusal for a group with an unfinished rollout |
| CLI commands | Yes | The seven under "Commands" |
| CLI grammar | Yes | `show` takes the id after `limit`; actions take it after the action word |
| Editor autocomplete | Yes | From the schema |
| Functional test | Yes | The five `test/managed/fleet-staged-rollout*.ci` files |
| Pipe completeness | Yes | The listing registers as the existing fleet commands do |
| Env var registration | Yes, test builds only | `cmd/ze/hub/register_rollout_settling_zetest.go` registers one private test key. No leaf is under `environment/` |
| Doctor check for runtime dependencies | N-A | No new file path, socket, service or binary |
| Doctor code per problem class | Yes | Three codes, under "Audit and doctor" |
| Web page | Yes | The waiting groups and the result words, in package 13 |
| Prometheus metrics | No | Rollouts are few, and their state is in the listing, doctor and audit |
| BGP family surface | N-A | No BGP family is touched |

### Documentation Update Checklist
| Question | Applies? | File to update |
|----------|----------|----------------|
| Feature scope changed | Yes | `features/fleet-management.md`, `docs/features/fleet-management.md` |
| Config syntax changed | Yes | `docs/architecture/config/syntax.md`, `docs/guide/fleet-config.md` |
| CLI command added | Yes | `docs/guide/command-reference.md`, `docs/guide/command-catalogue.md` |
| API or RPC added | Yes | `docs/architecture/api/commands.md` |
| User guide page | Yes | `docs/guide/fleet-config.md`, `docs/guide/audit.md` |
| Internal architecture changed | Yes | `docs/architecture/fleet-config.md`, `docs/architecture/zefs-format.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/fleet-interface.md` |
| Plugin, plugin SDK, RFC, route metadata | No | None of them changes. The managed wire is documented in `docs/architecture/fleet-config.md` |
| Prometheus counters changed | No | No counter is added |
| Test infrastructure changed | No | The new tests use the existing managed suite |
| Source anchors on changed files | Yes | Run `./le spec citation anchors spec plan/post-release/features/spec-fleet-5-staged-rollout.md` in package 14 |

## Design presentation

### What changes

An operator adds a `rollout` block to a group of devices. From then on, a change to the group's template is not sent to the devices when it is committed. It waits. The operator prepares it, sees which devices it touches and which cannot be given a configuration, and starts it. The hub sends it to a share of the connected devices, waits for their answers, and goes on only when enough of them applied it. When too many fail, it stops and says why. The operator can then try again, skip the batch, stop for good, or close the rollout.

A group can also start its rollouts by itself at each commit. When an operator stops such a rollout, or it fails, the hub starts none by itself again until the template changes or an operator starts one. The same holds for a group that the hub itself puts under staging, by the revert of a confirmed commit or at a start after an edit made while it was stopped. The hub cannot know then whether an operator had stopped the change. So such a group waits for one start by hand, also when nobody had stopped anything.

A group that waits is shown with the reason and the command that starts it, on the command line, in doctor and on the web page.

A device that has not had its turn cannot get the new version, even if it reconnects or the hub restarts. A device that joins the group gets the version the group last completed, never the one that waits. When there is none, the device stays connected, keeps what it runs, and waits for the first rollout. A device that has its own configuration on the hub is outside all this: a change to it is delivered at once, as today.

When the hub's own configuration was committed with a confirm window, no rollout starts until that commit is accepted. If the commit is reverted instead, no rollout rule refuses the revert, and no device of a group that stayed staged has received the text that was on trial. A commit that takes the block away still sends the text at once, and its revert does not bring those devices back by itself.

While the hub applies a commit of its own configuration, it sends no further batch and starts no rollout. It goes on when the commit is applied or refused.

The health gate is optional. With it, a device also has to send a healthy report made after it applied the change. A device with older software cannot do that, so it counts as failed in a gated rollout.

### Before and after

Before, committing a template used by twenty connected devices makes the new version available to all twenty at once.

After, with `group region-west { template edge-default; rollout { batch-percent 20; } }`, the commit changes nothing on the devices. `show fleet assignment` shows the new version as waiting. The operator then runs `request fleet rollout prepare group region-west target west-v2` and `request fleet rollout start group region-west target west-v2`. Four devices get the new version. One refuses it, which is 25 percent, more than the 10 percent allowed:

| id | group | state | batch | members | applied | failed | skipped | pause-reason |
|----|-------|-------|-------|---------|---------|--------|---------|--------------|
| west-v2 | region-west | paused | 1/5 | 22 | 3 | 1 | 2 | 1 of 4 devices failed in batch 1 |

The other sixteen keep the version they had. The two skipped devices were offline. `show fleet rollout west-v2` lists each device with its answer.

### Alternatives set aside

| Alternative | Why not |
|-------------|---------|
| Delay only the notice | A later device would fetch the new version when it reconnects during a pause |
| Put the state machine on the devices | No device can see the answers of the others |
| Keep the previous catalogue in place of the admitted bytes | Two commits during one rollout would lose the version a device was served, and so would a restart |
| Render again at each batch | A commit in the middle would give later batches something the first ones never tested |
| Judge health by the arrival time of a report | A report measured before the change can arrive after it |
| Serve a member with no record the present text | A device that joins, or a lost record, would get a version no rollout has released |
| Compare a new change with every stored rollout before an automatic start | A return to an earlier template would look as if it was delivered already |
| Compare times to know what a device runs | The hub writes both times itself, and a refusal has a time too. The device's own word is the proof |
| Count a place in the line of notices | The workers pick from a map with no order, so there is no place to count |
| Show a waiting group as a rollout in the state pending | It has no id, no batches and no set. A page would link to a rollout that does not exist |

### Documents departed from

None.

### Choices for Thomas

No question is open. On 2026-11-25 Thomas selected “Leave unstarted devices on their prior version”, and this design follows it. The calls below were made without asking him, and each can be changed before package 1 starts:

| Call | Effect |
|------|--------|
| A `rollout` block makes every template change of the group wait | The alternative, choosing at each commit, lets one forgotten word reach all devices |
| `manual` is the default start | An operator who wants no second step writes `start automatic` |
| A device that holds a local edit counts as failed | It did not take the change. Its edit is kept |
| Offline devices take the version after a normal completion | After an abort, a forced completion or a failure they keep their prior version |
| Six actions need the right to change every member | A caller limited to some devices cannot run a rollout of the whole group |
| A device with older software fails a gated rollout | The alternative counts a device as healthy that never said so |
| A new staged group gets its first configuration by a rollout | Its devices wait, connected, until an operator or `start automatic` starts it |
| A stop also holds a template committed before the stop | With v2 stopped and v3 already committed, v3 waits for the operator |
| Adding the block with the hub stopped holds each device, except one that itself confirmed the text the hub starts with | One offline edit can add the block and change the template, and the hub cannot tell which text the group had. A device that runs the new text already releases it to itself alone. The others wait for a rollout |
| A group that a revert or a start of the hub puts under staging does not start by itself, also with `start automatic` | An earlier stop may be gone with the earlier record, and the hub would send a change that an operator stopped. The cost is one `start` by hand, also when nobody had stopped anything. The listing, doctor and the web page show the reason and the command |
| No batch is released and no rollout starts while the hub applies a commit of its own configuration | A batch that falls due then waits for the end of that commit |
| No rollout starts while a confirmed commit of the hub waits to be accepted. One that runs already goes on | The revert would leave a rollout of a text that the hub no longer has |
| No rollout rule refuses the revert of a confirmed commit, even when the revert ends a rollout | A rollout never keeps an operator who locked themselves out from getting the hub back. The rollout is recorded as failed, with the reason. A revert can still fail for a reason outside rollouts, as any reload can: a plugin refuses its apply, or a certificate no longer resolves. The hub then tries it again, as today. One such reason comes from the fleet templates: a revert to a template or a group that the hub refused when it started. Item 7 of `plan/release/fixes/spec-daemon-runtime-one-off-defects-4-hub-runtime.md` owns that. There the way out is to accept the commit, or to restart the hub |
| A restored backup lets a rollout that was running go on by itself | Nothing in the store says that it was restored. An operator who wants it held pauses before the backup, or aborts after the restore |
| A forced completion also turns automatic start off | The operator ended the rollout early, and the hub does not go on by itself |
| The settling time of the health gate is fixed at 120 seconds | A site whose sessions need longer uses `resume`, or no gate |
| The device's own words of a refusal show only in `show fleet device` | They can quote its configuration. A rollout shows the hub's fixed text |
| The web page shows each group that waits, with its reason and its command | It has no button to start it: the controls belong to fleet-ui-6 |
| A template refused at a start fails no rollout and removes no record | The devices stay on their version until the text is corrected |

## Implementation Steps

### Work packages

Each package is one agent run of at most about 60 tool calls.

| # | Package | Owns | Tests | Needs |
|---|---------|------|-------|-------|
| 1 | Model: the `rollout` block, its types, extraction and bounds | the settings behind AC-1, AC-10, AC-11 | `loader_extract_rollout_test.go` | fleet-2 package 4 |
| 2 | Records: the five key families, protected keys, sets with the template name and text hash of each member, rollout and group records, bounds, the largest record, eviction, and the confirmed version of a device | AC-25 (store), AC-27 (keys), AC-33 (registry) | `rollout_store_test.go`, `data_rpc_test.go`, `managed_registry_confirmed_test.go` | nothing |
| 3 | Admission reader: serving, the source of the served bytes in the record and in the answer, released text, the device that waits, start reconciliation with a refused template, the hold in a group record that a start writes, direct writes, the worker with the writes a start owes and the timer of a failed one | AC-13, AC-15 (reader), AC-30 (device, group), AC-36, AC-37, AC-41 (reader), AC-42, AC-43 (answer), AC-45 (serving), AC-49 (start) | `managed_admission_test.go`, but for the reload and the upgrade; `TestAdmissionWriteRetry`, whose refusals of `prepare` and `start` package 7 adds | 1, 2, fleet-2 packages 5 and 6, and the answer it owns |
| 4 | Readers outside the managed service: divergence, revert, the hub version in doctor, the stopped hub | AC-15 (every reader) | `cmd_divergence_rollout_test.go` | 3, fleet-2 package 8 |
| 5 | Reload: the decision in memory with the sources of its bytes and the template name and hash that go with them, the pause and its end in every outcome, two overlapping reloads, the record writes after the publication in their order, served versions, the refusals, `waiting-version` | AC-18, AC-23 (reload), AC-24, AC-31, AC-45 (reload), AC-52 (the end of the pause) | `TestReloadServedVersions`, `TestManagedReloadPauseEnds` on the pause itself, `TestReloadRecordOrder` and `TestReloadOwedWriteRefused` but for the cases package 15 adds, `TestAdmissionHubUpgrade`, `TestAssignmentWaitingVersion` | 4, fleet-2 packages 7 and 9 |
| 6 | State machine: partition, counting, transitions, in memory only | AC-3, AC-4, AC-6, AC-12, AC-14 (rule), AC-17 (rules) | `rollout_test.go` | nothing |
| 7 | Worker: prepare, start, release, with the earlier bytes of a member and their source kept during its write, the rollout id in the record and in the push and fetch entries, the notice clock, results | AC-1, AC-2, AC-10, AC-14, AC-15, AC-16, AC-17, AC-27 (answer text), AC-29, AC-33, AC-34, AC-41 (release), AC-43 (release), AC-49 (release: the steps and their figure), AC-52 (release and `start`) | the tests of `rollout_worker_test.go` that package 8 does not name; `TestRolloutPausedByReload` but for `resume`, `abort`, the completion and automatic start; in `TestManagedReloadPauseEnds` the release after each outcome | 2, 5, 6 |
| 8 | Endings and recovery: pause, resume, abort, force, offline members, restart, storage failure, the replacement of a group record that cannot be read by a `start` or a completion | AC-5, AC-9, AC-19, AC-22, AC-23, AC-26, AC-30 (rollout), AC-40, AC-45 (rollout), AC-49 (actions), AC-50, AC-52 (`resume`, `abort` and completion) | those cases of `TestRolloutPausedByReload`, `TestRolloutReleasedText`, `TestRolloutAbortMidRelease`, `TestRolloutReleaseSteps`, `TestRolloutRestoredBackup`, `TestRolloutForceComplete`, `TestRolloutOfflineMembers`, `TestRolloutRestartMidRelease`, `TestRolloutStorageFailure`, `TestRolloutStartRefusedReference`, `TestRolloutActionWait`, `TestRolloutWorkerStops` | 7 |
| 9 | Health gate: wire fields, client, settling, verdict | AC-11, AC-28, AC-35 | `rollout_health_test.go`, `report_test.go` in both packages | 8 |
| 10 | Commands: the seven, authorization, rows | AC-7, AC-8, AC-21 (commands), AC-25 (refusals), AC-27 (answers), AC-51 | `cmd_rollout_test.go`, `fleet-staged-rollout.ci` | 8; independent of 9 |
| 11 | Automatic start with the stop and the hold, and the group that waits | AC-20, AC-32, AC-37 (automatic start), AC-38 (listing), AC-39, AC-52 (automatic start) | `rollout_automatic_test.go`, but for the cases of `TestRolloutAutomaticHold` with a confirm window; `cmd_rollout_waiting_test.go`; the automatic start in `TestRolloutPausedByReload` | 10 |
| 12 | Audit and doctor | AC-27 (audit, doctor), AC-30 (doctor), AC-38 (doctor), AC-42 (doctor), AC-48 (audit) | `doctor_rollout_test.go`, `check_managed_runtime_rollout_test.go`, `fleet-staged-rollout-automatic.ci` | 11, 15 |
| 13 | Web part: `RolloutPart` over the commands, the result words, the waiting groups on the page | AC-21 and AC-27 (web part), AC-44 | `source_test.go`, `waiting_groups_test.go`, and the tests under "Tests that the third read breaks" | 11, 15, and the part slot of fleet-ui-2 |
| 14 | Whole feature: the restart and health functional tests, the feature entry, and a check that the pages of packages 1 to 13 and 15 agree with each other and the code | AC-9, AC-11, AC-22, AC-45 (end to end) | `fleet-staged-rollout-restart.ci`, `fleet-staged-rollout-health.ci` | 9, 12 and 13 |
| 15 | The hub's own confirm window: no start in it, the automatic wait, the cause of a reload, the revert that no rollout rule refuses, the hold in a group record that a revert or a commit on trial writes, and its removal after an accept, the end of a rollout that lost its group and the write of its state. It runs before 12, 13 and 14 | AC-46, AC-47, AC-48 | `rollout_window_test.go`, `managed_rollout_window_test.go`, the cases of `TestRolloutAutomaticHold` with a confirm window, in `TestReloadRecordOrder` and `TestReloadOwedWriteRefused` the rows of a revert, of a stop inside a window and of an ended rollout, the five changed calls in `managed_server_test.go`, `fleet-staged-rollout-confirm.ci` | 11 |

The audit entry `rollout.fail` of AC-48 is written by package 12, as every audit entry, and `TestReloadRevertNeverRefused` gains that assertion there.

Package 7 is the largest. When it does not fit one run, its results and its notice clock go to a second run, before package 8 starts.

Order inside a package: write its tests, see them fail, implement, see them pass. Package 7 begins with one test through the managed server: pause a named rollout's first batch, reconnect a later-batch device and assert its fetch still serves the prior version, then release that batch and assert a matching ACK advances once. Packages 3, 5 and 7 each take the measurement that "Cost of the writes" names. Package 5 also checks that the preparation of that reload writes nothing.

The package that makes a page wrong corrects it in the same change (`ai/rules/documentation.md`). "Files to Modify" names the package beside each page.

The spec closes only when every package is done, the web part included.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | All AC-N have implementation |
| Correctness | Failure counting uses percentage, not absolute count; batch minimum is 1 |
| Naming | Read commands use `show fleet rollout` and actions use `request fleet rollout`; states use lowercase |
| Data flow | Command -> orchestrator -> admitted version and per-device notification -> matching ACK -> state transition |
| Rule: no-partial-completion | Rollout with persistence means crash recovery works |
| Never done by accident | `applied` counts only `ack-ok`, with health passed when the gate is on. A missing, unreadable, skipped or `unchanged` result is never counted there, nor a device that is served the version and has not confirmed it |
| Stopped stays stopped | After an abort, a failure or a forced completion no restart, upgrade, label change or membership change starts a rollout, and neither does a commit on trial that takes the group out of staging and is reverted. Every place that writes a group record follows the table of writers under "Automatic start" |
| No batch is released during a reload | From the start of a preparation to its publication or refusal no served version changes, and the pause ends in every outcome |
| A start releases nothing | A start with a refused template, a refused reference or an unreadable record sends no member the template's present text |
| One member decides for itself | At a start with no group record, what one member confirmed gives no other member a text |
| No rollout rule stops a revert | No rollout rule and no failed rollout write refuses a reload that reverts a confirmed commit, and no rollout starts while one is on trial |
| Waiting is visible | A group that waits shows its reason and its command in the listing and on the web page, and in doctor when nothing will start it |
| One reader | No code learns a served version except through the admission reader |
| Order | No notice and no fetch can use a version that a rollout releases before the member's admission record is durable. A record that only holds a member at what it is served may follow later. An earlier group record is removed before any member record that counts with it, and a new one is written after the member records. The preparation of a reload writes no record |
| One failure, one device | A render failure or an unreadable record of one member leaves the others going |
| Locking | No storage and no rendering under the server's lock or the worker's memory lock |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Auth scope | Every `request fleet rollout` command requires edit authorization, sight of every member and `config set` on each; `read-only` is refused all six |
| Identity | The actor comes from the command context. A device's result comes from its authenticated session |
| Concurrent rollouts | Only one unfinished rollout per group at a time |
| Resource exhaustion | Every bound under "Records and bounds" is checked before a write or an allocation; at most 128 rollouts retained; one goroutine, one timer, no queue |
| Input from a device | The device's free text is never stored in a rollout record nor shown by one; a challenge or version that does not match decides nothing |
| Secrets | No configuration text in an answer, a refusal, a log, an audit entry or a doctor row. The five key families are private and protected |

## Review Gate

<!-- BLOCKING (ai/rules/planning.md Review Gate). Filled by /ze-implement's /ze-review gate: -->
<!-- the final review before closure, run AFTER the inline critical/security/doc reviews, over the complete diff. -->
<!-- Every BLOCKER and ISSUE (severity > NOTE) must be fixed, then re-run /ze-review. -->
<!-- Loop until the review returns 0 BLOCKER/0 ISSUE (only NOTEs, or nothing). Paste the final clean run. -->
<!-- NOTE-only findings do not block: record them and proceed. -->

### Run 1 (initial)
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|
|   | BLOCKER / ISSUE / NOTE | [what /ze-review reported] | file:line | fixed in <commit/line> / deferred (id) / acknowledged |

### Fixes applied
- [short bullet per BLOCKER/ISSUE, naming the file and change]

### Run 2+ (re-runs until clean)
<!-- Add a new block per re-run. Final run MUST show zero BLOCKER/ISSUE. -->
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|

### Final status
- [ ] `/ze-review` re-run shows 0 BLOCKER, 0 ISSUE
- [ ] All NOTEs recorded above (or explicitly "none")

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-52 all demonstrated
- [ ] Wiring Test table complete
- [ ] Scoped managed, command and web tests pass in the main checkout: `./le test functional managed`, and `./le test unit` for the config, storage, zefs, fleet, managed, managed hub and fleet web packages
- [ ] Feature code integrated (`internal/*`, `cmd/*`)

### Design
- [ ] No premature abstraction
- [ ] No speculative features
- [ ] Single responsibility per component

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
