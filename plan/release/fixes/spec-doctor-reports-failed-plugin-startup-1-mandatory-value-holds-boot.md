# Spec: doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | A router must not come up in service without a plugin it cannot run safely without, and must come up when a plugin the operator declared optional fails. Today which of the two happens depends on the boot phase the plugin starts in, on two registration flags and on how the plugin was loaded, and the operator can change none of it. |
| RFC gaps | - |
| Depends | spec-doctor-reports-failed-plugin-startup-4-mandatory-declaration |
| Phase | Child 1 of the set `plan/release/fixes/spec-doctor-reports-failed-plugin-startup.md`, split on 2026-11-30 from the design of commit 7114ff7df0, and narrowed the same day to the plugin server and the four packages its reports and its section live in: the declarations went to child 4 and the removal of the dead `FatalOnConfigError` field to child 5. Design written from the ruling of 2026-11-29. `## Design documents` holds a row for each of the 73 derived pages and each decision row (the server package alone derives 67 pages, so no narrower split exists). The same day the refusal of an unknown `mandatory` word moved to child 4 (its AC-21, at `rpc.DecodeDeclaration`), and this child's check-table entry and its test went with it. The judge refused the text of digest 4e38de25ced9 the same day; this revision answers its five findings (the reload and boot sentences of "Broken Plugin Recovery" quoted, with the failed recovery left to C-10 and AC-31; a `departs` row and AC-14 entries for "5-Stage Startup Protocol"; the Why text of DESIGN-HISTORY row 996 quoted with before, after and the alternative; the rejected alternative of "Ze always starts"; the two sentences of "Recent events" in AC-14), takes from child 5 the BGP boot refusal and `bgp-refuses-config-boot-refused.ci` (AC-12), takes the three pages that restate the flag's rule and the `optionalboot` package comment (so `internal/test/plugins/optionalboot` joins Subsystems changed), and adds C-11, the reading of "does not start in service" AC-3 is written for. The judge refused the text of digest 2f17119ad6f5 the same day; this revision answers its four findings and child 5's judge: the Filter Insertion and Shutdown sentences of "5-Stage Startup Protocol" join its row, AC-14 and Documents departed from; a handshake the reload's own context ended stays the reload's refusal whatever the value, with no stop recorded (the AC-7 survivor, the "Broken Plugin Recovery" and doctor rows); a compensation leaves a failing `no` plugin out (AC-33, a `departs` row for "Tier-Ordered Startup"); C-11 (b) names the management-plane plugins; the choices C-8 and C-9, whose ids child 2 holds, are renumbered C-10 and C-11; the flag has six settings; `docs/guide/graceful-restart.md` and `docs/architecture/wire/capabilities.md` section 9c join AC-14 with their rows. Owed next: the judge (`ze-design-judge`), then Thomas for the `departs` rows and for C-3, C-5, C-10 and C-11 |
| Handoff | - |
| Updated | 2026-11-30 |

## Task

Implement, in the plugin server, requirements 7 (reading the registration
default), 8, 9, 10 and 11 of the
owner ruling `plan/records/ruling-essential-services-hold-boot.md`
(2026-11-29), which the boot bullet of `ai/META-DECISIONS.md`, "Goal and
scope", states as a rule: one value per plugin, written by the operator in a
new config section `plugin { mandatory { <plugin-name> yes|no; } }`, decides
whether that plugin's failure at start holds the boot.

1. Every plugin registers its own name in that section with the default it
   declares in its own registration. Every plugin Ze has today declares `yes`.
   No central list names plugins. An external program states its default, and
   the essential service it provides, in two optional fields of its Stage 1
   declaration.
2. A plugin whose value is `yes` that fails at start stops ze from starting in
   service. The same failure on a reload refuses the reload.
3. Only the operator makes a plugin optional, by writing `no`. A plugin whose
   value is `no` that fails at start is left out: ze starts, and the log and
   `ze doctor` report it with its cause and its fix.
4. The operator may write `no` for any plugin, the firewall included, and the
   commit is accepted. A name that is no plugin, or a value that is neither
   `yes` nor `no`, is refused.

This child holds points 2, 3 and 4, and of point 1 the reading: the plugin
server resolves the value from the written entry, else from the declaration.
The declarations themselves (the registration field, the two Stage 1 fields,
every plugin declaring `yes`, and the check that a plugin's two declarations
agree) are
`plan/release/fixes/spec-doctor-reports-failed-plugin-startup-4-mandatory-declaration.md`,
which this child waits on. Once this child lands nothing reads the
registration flag `FatalOnConfigError`; the field, its lookup and its six
settings are removed by
`plan/release/fixes/spec-doctor-reports-failed-plugin-startup-5-fatal-on-config-error-removed.md`,
which waits on this child.

The other two parts of the ruling are the sibling children: the `| implied`
display of the section (requirement 7, its last sentence) is
`plan/release/fixes/spec-doctor-reports-failed-plugin-startup-2-mandatory-implied-display.md`,
and the essential-service declarations with their `ze doctor` warning
(requirement 12) are
`plan/release/fixes/spec-doctor-reports-failed-plugin-startup-3-essential-service-warning.md`.
Both wait on this child.

The set was opened for two defects, and the ruling answers the choice both
left open ("stop ze, or report"):

- **Doctor silent about a failed plugin.** When the skeleton was written, a
  plugin that failed Stage 2 was removed from the process manager and
  `ze doctor` showed nothing. Since then the phase records a stop
  (`pm.RecordStopped`, `StopHandshakeFailed`, in `runPluginPhaseWithin`), which
  raises `doctor-plugin-stopped`. The report exists; what decides whether ze
  runs on to show it does not follow one rule (Current Behavior).
- **A failed explicit phase left ze half-started.** `runPluginStartup` now
  records a startup failure for the config-path and the explicit phase, so ze
  exits. A failed family auto-load phase still records none: ze runs on with
  that phase's plugins missing.

The goal: after this work the outcome of a plugin failing at start is a
function of its `mandatory` value alone, in every boot phase and on reload,
and every outcome is reported with its cause and its fix.

## Required Reading

### Architecture Docs
- [ ] `plan/records/ruling-essential-services-hold-boot.md` - the ruling this spec implements
  → Decision: requirements 7 to 11 decide this child; requirement 3 (what the plugin is decides) is replaced by 10 (the value decides).
- [ ] `ai/META-DECISIONS.md`, "Goal and scope", the boot bullet (rewritten in commit fb64135ae9)
  → Decision: every plugin is mandatory unless the operator says otherwise; a mandatory plugin that fails at start stops ze, and the same failure on a reload refuses the reload; a plugin set to `no` is left out and reported.
- [ ] `plan/records/ruling-optional-plugin-boot-failure.md` - the 2026-11-28 boot exception
  → Constraint: its requirement 1 (a plugin only an optional dependency loads is dropped at boot) and requirement 3 (a `fatal` policy stops ze) are both replaced by the value; see Design documents.
- [ ] `plan/records/ruling-ze-always-starts.md` - the 2026-11-26 ruling
  → Constraint: its cases are a service left down while its plugin starts (a web certificate, one looking-glass entry, a kernel-only feature on VPP). None is a plugin failing its start, so they are untouched; choice C-5 confirms it.
- [ ] `ai/doors/system.md`, `ai/doors/plugin-infra.md`, `ai/doors/core.md`, `ai/doors/bgp-engine.md`, `ai/doors/bgp-plugins.md`, `ai/doors/le-tooling.md`, `ai/doors/config-yang.md`
  → Constraint: a compiled-in and an external plugin differ only in how they reach the bus, so the default and the essential-service declaration travel in the Stage 1 declaration as well as in `registry.Registration`.
  → Constraint: the engine never enumerates plugins; the section's names come from the registry and from the written endpoints, never from a list.
  → Constraint: `ze config validate` never calls a live `OnConfigVerify`, and a `ze:validate` runs only on walked sections, so the section's validation must be one the offline walk reaches.
- [ ] `ai/META-DECISIONS-SITUATIONAL.md`, "CLI, config, and daemon surfaces"
  → Constraint: `ze doctor` reports every problem with its cause and the command that fixes it, on the local and the daemon route.
- [ ] `docs/guide/plugins.md`, "When a Plugin Fails"
  → Constraint: the page says "The plugin decides, not the configuration" and that `fatal` stops ze. For a failure at start that is reversed; for a crash while running it stands (choice C-3).

**Key insights:**
- Three mechanisms decide a start failure today: the boot phase (config-path and explicit refuse the boot, family runs on), `FatalOnConfigError` with `rpc.FailureFatal`, and the optional-only split of 2026-11-28. The value replaces all three.
- The machinery that leaves a plugin out and reports it already exists (`dropOptionalStartup`, the stop record, `doctor-plugin-stopped`, `holdDownOnReject`). The design changes who is eligible for it, from "only an optional edge loads it" to "its value is `no`".
- The machinery that refuses a boot and reports it after the exit already exists (`recordStartupFailure`, the last-stop record `LastStopBootRefused`, the local doctor check). The design makes every phase use it and names the plugin and the config line in it.
- The plugin server already reads the config tree itself (`config.ExtractPluginsFromTree` called from `autoload_reasons.go`) and config already offers a registered tree validator (`config.RegisterScopedTreeValidator`), so the section is read and validated from the plugin packages and `internal/component/config` is not changed by this child.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/plugin/server/startup.go` - `runPluginStartup` records a startup failure when the config-path phase or the explicit phase fails, and none when the family phase fails (its comment: "A failed family phase records no startup failure: ze runs on"). `runPluginPhaseWithin` rolls a failed process back, records `StopHandshakeFailed`, then calls `stopDaemonOnStartupFailure` and `refuseStartupOnLoadedChain`; it runs the optional-only plugins of a tier after the required ones. `configRefusalIsFatal` answers true only for a refusal by a compiled-in plugin whose registration set the flag.
- [ ] `internal/component/plugin/server/failure_policy.go` - `stopDaemonOnStartupFailure` stops ze for a respawn disagreement and for a `fatal` plugin that did not reach running, except under a reload when the handshake ended outside the plugin (`reloadOwnsStartup`, `startupEndedOutsidePlugin`).
- [ ] `internal/component/plugin/server/startup_optional.go` - `optionalOnlyStartups` answers, at boot only, the plugins only an optional dependency edge loads (`requiredRoots`, `requiredClosure`); it answers nil under a reload and in a recovery. `leftOutRegistrations` answers what boot left out.
- [ ] `internal/component/plugin/server/startup_removal.go` - `rollbackStartupProcess` and `stopProcessRemoval` take a failed process out of the manager.
- [ ] `internal/component/plugin/server/last_stop.go` - `settleLastStop` writes a `LastStopBootRefused` entry holding the startup error text, with a plugin name only for a missing dependency.
- [ ] `internal/component/plugin/server/stage1_checks.go` - `stage1Checks`, the table the daemon runs on a Stage 1 declaration; an `isolated` entry is also run for a program judged alone, through the judge `plugin.JudgeDeclaration` dispatches to.
- [ ] `internal/component/plugin/server/autoload_reasons.go` - `collectExplicitEndpointSets`: the plugin server reads the endpoints from the config tree itself through `config.ExtractPluginsFromTree`.
- [ ] `internal/component/plugin/process/stopped.go` - `StopHandshakeFailed` ("its startup handshake failed"), the cause the stop record carries for `doctor-plugin-stopped`.
- [ ] `internal/component/plugin/doctor/check_lifecycle_local.go` - `checkPluginFatalStop` reads the last-stop record, so `ze doctor` names a stop when no daemon runs; `fatalStopRow` gives a log search as the fix, with no plugin name for a boot refusal that is not a missing dependency.
- [ ] `internal/component/plugin/registry/registry.go` - `Registration.FatalOnConfigError`. Six registrations set it: `bgp`, `bgp-gr`, `bgp-llnh`, `bgp-rpki`, `bgp-rs` and `bgp-filter-modify` (a search of `internal/`, `pkg/` and `cmd/` for the field on 2026-11-30). The test plugin `internal/test/plugins/optionalboot` does not set it: its package comment (`register.go`) names it, and its unit test calls `registry.IsFatalOnConfigError` to assert the provider does not set it (`optionalboot_test.go`).
- [ ] `pkg/plugin/rpc/enums.go`, `pkg/plugin/rpc/types.go` - `FailurePolicy` (`restart`, `ignore`, `fatal`; unspecified reads as `ignore`) and its wire field `failure-policy` in `DeclareRegistrationInput`.
- [ ] `internal/component/config/tree_validators.go` - `RegisterScopedTreeValidator`: a package registers a validator over the parsed tree, owned by one block path. Load, read, validate, commit and reload refuse on its failure; `LoadConfigForStart` drops the block from the in-memory tree instead.
- [ ] `internal/component/plugin/yang/ze-plugin-conf.yang` - its revision of 2026-11-24 replaced `container plugin` with `container bus`. No `plugin` section exists.
- [ ] `internal/component/config/yang/modules/ze-extensions.yang` - `ze:allow-unknown-fields`: a container that accepts arbitrary `key value;` pairs stored as strings, used by `environment > log`.
- [ ] `internal/core/diagnostic/codes_plugin_infra.go` - `doctor-plugin-stopped` ("its startup handshake failed" is one of its causes) and `doctor-plugin-startup-phase-failed`, which is registered with metadata and has no producer (a search of `internal/` and `cmd/` finds only its definition and one `RelatedCodes` mention).

`test/plugin/bmp-locrib-external-refuses.ci` is cited from the design of
commit 7114ff7df0: a written external `bgp-bmp` endpoint refuses its config at
Stage 2, and the test expects `Ze running.`, a working SSH command and no
`bgp-bmp` in the subsystem list.

**What decides a start failure today:**

| Plugin and path | Today |
|-----------------|-------|
| Required plugin, config-path or explicit phase, boot | ze exits 1 (startup failure recorded) |
| Any plugin, family auto-load phase, boot | ze runs on without that phase's failed plugins |
| Plugin only an optional dependency loads, boot | left out, ze starts, `doctor-plugin-stopped` |
| `FatalOnConfigError` plugin refusing its config | startup failure recorded, whatever the phase |
| `fatal` plugin not reaching running, boot | ze stops through `stopDaemonForPlugin` |
| `fatal` plugin not reaching running, reload | ze stops, unless the handshake ended outside the plugin |
| Any other plugin a reload starts that fails | reload refused, ze keeps running |

**Behavior to preserve:**
- A plugin that crashes while running follows its declared failure policy (`restart`, `ignore`, `fatal`), and the `respawn` leaf rules of `refuseRespawnDisagreement`.
- A loaded filter chain a plugin refuses at Stage 1 refuses the boot whatever any value says (`refuseStartupOnLoadedChain`): the config cannot be applied as written.
- A boot auto-load whose hard dependencies do not resolve refuses the boot (`refuseBootAutoLoad`).
- A service left down while its plugin starts (ruling of 2026-11-26) stays as it is.
- `ze request plugin restart <name>` revives a left-out plugin and clears its doctor row.
- A reload refused for any other reason holds a left-out plugin down again as the running state held it (`holdDownOnReject`, `restoreHeldDown`).

**Behavior to change:**
- The outcome of a start failure follows the plugin's `mandatory` value alone, on every boot phase and on reload.
- `FatalOnConfigError`, the startup arm of `rpc.FailureFatal` and the optional-only split are deleted (Existing Mechanisms).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Config-refusal flag | `registry.Registration.FatalOnConfigError`, `registry.IsFatalOnConfigError`, `configRefusalIsFatal` (`startup.go`) | Makes a compiled-in plugin's Stage 2 refusal stop ze | Replaces: the value decides every start failure, refusal or not. Its one reader, `configRefusalIsFatal`, is deleted first (no-layering), so the flag decides nothing from then on; the field, the lookup and the six settings, dead once it is gone, are removed by child 5 |
| Fatal failure policy, startup arm | `stopDaemonOnStartupFailure` (`failure_policy.go`), its `rpc.FailureFatal` branch | Stops ze when a `fatal` plugin does not reach running, at boot and on reload | Replaces: that branch is deleted. At boot a `yes` plugin refuses the boot through the startup error; on reload it refuses the reload and ze keeps running. The respawn-disagreement branch stays: it is a contradiction in the config, not a plugin failing |
| Fatal failure policy, runtime arm | `applyFailurePolicy`, `stopDaemonOnRemovalFailure` | Stops ze when a `fatal` plugin's running generation ends | Does not apply: the ruling covers a failure at start. `rpc.FailureFatal` stays a plugin's answer about its own crash (choice C-3) |
| Boot phases and the startup error | `runPluginStartup`, `recordStartupFailure`, `WaitForStartupComplete` | Config-path and explicit phase failures refuse the boot; a family phase failure does not | Extends: a `yes` plugin's failure records the startup failure in all three phases, and a `no` plugin's failure fails none of them |
| Optional-only boot split | `optionalOnlyStartups`, `requiredRoots`, `requiredClosure`, `splitOptionalStartups` (`startup_optional.go`) | Decides which boot plugins may be left out: those only an optional dependency edge loads | Replaces: the plugins that may be left out are those whose value is `no`, at boot and on reload. These four are deleted first |
| Leaving a plugin out | `dropOptionalStartup`, `leftOutRegistrations`, `droppedHardDependency`, `dropOrphanedOptionalStartups`, `reportOptionalStartupsLeftOut`, `rootLoader` | Rolls the failed plugin back, records it stopped, keeps later phases and hard dependents from starting it, logs "ze started without" after a successful boot | Extends: same machinery, now entered for a `no` plugin; the log line names the config value instead of the optional edge |
| Held-down plugins across a reload | `holdDownOnReject`, `restoreHeldDown`, `configuredDownEndpoint`, `ProcessManager.HeldDown` | A reload starts a left-out plugin again as required; a refused reload holds it down again | Extends: a reload starts it again under its value, so a `no` plugin that fails again is left out again and the reload goes on |
| Stop record and its doctor row | `ProcessManager.RecordStopped` (`StopHandshakeFailed`), `doctor-plugin-stopped`, `health.Register("plugins", ...)` (`process/register.go`) | Reports a configured plugin that is not running, with its cause and the restart command | Extends: it is the report of a `no` plugin left out; its detail gains the stage and the value |
| Boot-refusal record | `settleLastStop`, `LastStopBootRefused`, `doctor-plugin-fatal-stop`, `checkPluginFatalStop` and `fatalStopRow` (`check_lifecycle_local.go`) | After ze refused to start, the next `ze doctor` names the startup error | Extends: the entry carries the plugin's name and the fix names the config line |
| Unproduced doctor code | `diagnostic.CodeDoctorPluginStartupPhaseFailed` | Registered, described, reported by nothing | Replaces: deleted with its metadata. Both faults already have one row each (`doctor-plugin-stopped`, `doctor-plugin-fatal-stop`), and a second code for the same fault breaks "one fault, one row" |
| Reload refusal | `reloadOwnsStartup`, `startupEndedOutsidePlugin`, `unconfigureFailedReloadStart`, `reload_refused_untouched_test.go` | A reload whose started plugin fails is refused and the running state restored | Extends: for a `yes` plugin unchanged in outcome, with the message naming the value; for a `no` plugin the reload is not failed by it |
| Plugins' own doctor checks | `Server.DoctorCheckPlugins` | Lists the declared checks of running plugins | Does not apply: a left-out plugin runs no check; the process manager's stop record reports it |
| The entry's name | `startupRegistrationNameFor`, `plugin.PluginConfig.CompiledIdentity` | Answers the compiled registration a process runs, or its endpoint name for an external program | Extends: that answer is the key an entry applies to |
| Free-form `key value;` container | `ze:allow-unknown-fields` (`ze-extensions.yang`), used by `environment > log` | Accepts names no schema leaf lists | Extends: `plugin > mandatory` uses it, so no schema node is written per plugin |
| Registered tree validator | `config.RegisterScopedTreeValidator` (`tree_validators.go`) | A package registers a validator over the parsed tree for one block; load, validate, commit and reload refuse on its failure, and the start drops the block | Extends: the plugin server registers the validator of `plugin > mandatory`, so config code names neither the section nor a plugin |
| The server's own read of the tree | `config.ExtractPluginsFromTree`, called from `collectExplicitEndpointSets` (`autoload_reasons.go`) | The plugin server reads the endpoints of a candidate tree at boot and for each reload | Extends: the written entries are read from the same tree at the same two moments |
| Stage 1 declaration | `rpc.DeclareRegistrationInput` (`failure-policy`), `registrationFromRPC`, the early declaration read (`early_stage1.go`), query mode (`plugin/declarations.go`) | Carries what an external plugin declares, read before the config is parsed | Extends: the readers carry the two optional fields child 4 adds (the default and the essential service) into the process's registration |
| Stage 1 check table | `stage1Checks` (`stage1_checks.go`), run by the daemon and by `ze show plugin conformance run` | Refuses a declaration the daemon cannot honour, one named entry per rule | Does not apply: no entry is added. A `mandatory` word other than `yes` or `no` is refused by `rpc.DecodeDeclaration`, which every Stage 1 reader calls (`startup_driver.go`, `early_stage1.go`, `plugin/declarations.go`, the conformance checker), as an unknown `failure-policy` word already is (`FailurePolicy.UnmarshalText`): that refusal is child 4's, its AC-21 |
| Declaration comparison | `./le plugin declarations check` (`internal/le/plugin/declarations`) | Compares the `Commands` and `Pipes` a plugin declares in `registry.Registration` and in its `sdk.Registration` | Does not apply here: child 4 extends it to the default and the essential service of the two declarations |
| The old `plugin` section | `ze-plugin-conf.yang`, revision 2026-11-24, commit 34f8c2b490 | Removed in favour of `bus` | Does not apply: nothing of it remains; `plugin { mandatory }` is a new container in the same module |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | Each plugin declares its default in its own registration; the section's names come from the registry |
| `ai/doors/plugin-infra.md` | Traps | `internal/component/plugin/server`; this spec changes the door | "One plugin failure stops the startup tier, by owner ruling." | departs | The trap is rewritten: a `yes` plugin's failure stops the start, a `no` plugin's does not; "Do not widen it to a plugin the config names" goes |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/server` | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails, and ze starts without it under `doctor-plugin-stopped`; a written block, a hard dependency, a `fatal` policy and every reload stay fail-closed" | departs | The ruling of 2026-11-29 replaces it: the value decides, for every plugin and on reload |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started, ze runs with its other services, and the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code. Examples are a web certificate name that does not resolve, a looking-glass `server` entry with no certificate to present, and a looking-glass address list that does not parse. Where a service has several endpoints, only the endpoint that cannot be served stays down and the others serve. A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve. In Thomas's words (voice-transcribed): "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; asked about a reload, "reload stay refused"; asked "Should only that endpoint stay down while the others serve", "yes". The reason is that a daemon that does not start brings up no networking, so the operator cannot reach the box to correct it." | departs | Narrowed: a `yes` plugin that fails at start stops ze, and a reload goes on without a `no` plugin that fails. The row's own cases (a service left down while its plugin starts) stand. The alternative that keeps the row whole, leaving every plugin that fails at start out so that ze always starts, is the one the ruling of 2026-11-29 rejected: requirement 8, in Thomas's words (voice-transcribed) "What would happen to a router where the firewall plugin do not start - hacked!" and "interface and firewall must always run" (Alternatives set aside). What "does not start in service" means for the box is C-11 |
| `plan/learned/DESIGN-HISTORY.md` | Plugin system: architecture | beyond the derivation: the plugin-infra door cites it (row 996) | "Fail-closed is the only safe reading, so DO NOT propose making a config-rejection failure survivable" | departs | The row is "ANY plugin failure aborts the whole startup tier, and that is CORRECT", and its Why also says "A written block, a hard dependency, a `fatal` failure policy and every reload stay fail-closed". It holds for a `yes` plugin only. A `no` plugin's config refusal at start is survivable by the operator's choice: it handshakes apart, so it aborts no tier, and ze starts without it. A written block, a hard dependency and a `fatal` policy stay fail-closed only while the value is `yes`, and a reload goes on without a `no` plugin that fails. A dated note is appended to the row, as the 2026-11-28 exception was; before, after and the alternative are under Documents departed from |
| `docs/architecture/plugin/plugin-relationships.md` | Startup Tiers | `internal/component/plugin/server` | "A written block keeps its owner's failure fatal to the start." | departs | The paragraph states the 2026-11-28 rule (a plugin no block names is left out at boot). After this work the value decides, written block or not; the paragraph is rewritten |
| `docs/architecture/hub-architecture.md` | Stage 1: Declaration Messages | `internal/component/plugin/process`, `internal/component/plugin/server` | "It is what makes a plugin phase able to STOP the" | departs | The `fatal` policy no longer stops ze for a failure at start: the `mandatory` value does, by refusing the boot. The policy still answers for a crash while running, and the respawn disagreement still stops ze |
| `docs/architecture/config/transaction-protocol.md` | Broken Plugin Recovery | `internal/component/plugin/server` | "A `fatal` plugin that crashed or refused during the same reload still stops the daemon" | departs | The section also says "Merely receiving a candidate does not grant recovery's fatal-startup exemption" and, for boot, "there a `fatal` plugin that did not reach running stops ze, including one a sibling aborted at the barrier". The fatal startup arm is deleted, so the policy no longer stops ze at start: at boot a `yes` plugin that did not reach running refuses the boot through the startup error (AC-3), a sibling's abort included, and on reload a `yes` plugin that crashed or refused refuses the reload while ze keeps running, `fatal` included (AC-6). A recovery has no exemption left to hold. The section's "A handshake that context ended, through the reload's budget, a shutdown or a request client going away, is the reload's refusal rather than the plugin's failure" stands, and for every value: requirement 9 leaves out a plugin that fails at start, and a handshake the reload's own context ended is not the plugin's failure, so a `no` plugin ended that way refuses the reload as a `yes` one does, and leaves the configured set with the refused candidate without a stop record (`unconfigureFailedReloadStart`), the survivor AC-7 names. A sibling's failure cannot end a `no` plugin's handshake, because each `no` plugin handshakes alone (R-2). The compensation the section names ("compensation receives the existing undo owner's `before` map") leaves a failing `no` plugin out (AC-33). What a failed recovery of a `yes` plugin on a running daemon does is not decided by the ruling, which speaks of a start at boot and on reload, while AC-13 says the value is not read once a plugin has started: it is choice C-10, and AC-31 states the outcome under each option |
| `docs/architecture/doctor-and-health-checks.md` | Recent events: the report bus in show doctor | `internal/component/plugin/doctor`, `internal/component/plugin/process`, `internal/component/plugin/server`, `internal/core/diagnostic` | "so one fault gives one row" | agrees | A `no` plugin left out is the one `doctor-plugin-stopped` row and a refused boot the one `doctor-plugin-fatal-stop` row; the unproduced third code is deleted, and the page's plugin lifecycle rows are rewritten for the value. Two sentences of the section become wrong and are rewritten (AC-14): the `doctor-config-reload-refused` row's "the plugins a new configuration needs that could not be resolved or did not start" (a `no` plugin that did not start refuses no reload, AC-7), and "A fatal plugin whose startup the reload's tier or caller ended is left not running: the startup phase records it through `RecordStopped`, so its line carries `doctor-plugin-stopped`" (the fatal startup arm is gone, and with it that warning line: a plugin whose startup the reload's tier or its own context ended, through the reload's budget, a shutdown or a request client going away, refuses the reload whatever its value, and leaves the configured set with the refused candidate, so no stop is recorded and no `doctor-plugin-stopped` row follows, `unconfigureFailedReloadStart`; the refusal names the plugin and what ended it. Only a `no` plugin that failed by itself is left out under `doctor-plugin-stopped`, with the reload accepted, AC-7) |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin/server`, `internal/component/plugin/process`, `internal/test/plugins/optionalboot`; this spec changes the page | "Configuring a plugin is accepting its terms." | departs | That sentence ends the owner directive of 2026-09-06 ("`fatal` is open to any plugin, whether ze ships it or an operator wrote it"). The section also says the engine "stops ze itself when the plugin's registration carries `FatalOnConfigError`"; of a failure to deliver the configuration, "none of them stops ze, whatever the registration asks for"; of the policy, "The engine applies it when the plugin's process ends, and when the plugin fails a startup stage after it has declared"; on reload, "A `fatal` plugin whose connection had already ended ... has failed, and stops the daemon"; and at boot, "A `fatal` plugin that does not reach running stops ze in every startup phase"; in its "Filter Insertion" subsection, "A declaration refused on its own (an unknown field, `raw` as a set) holds no loaded chain, and the plugin's failure policy decides what ze does"; and in its "Shutdown" subsection, of the replacement startup a removal recovery runs, "Its failure remains a retryable recovery error; ordinary startup and runtime failures keep their declared failure policy". After: a declaration refused on its own is a failure at Stage 1, so the plugin's value decides it (a `yes` plugin refuses the boot or the reload, a `no` one is left out), while a reference in a loaded chain that the declaration refuses still fails the boot and the reload whatever the value (`refuseStartupOnLoadedChain`, Behavior to preserve); ordinary startup failures follow the value and runtime failures keep the declared policy, and the replacement startup's failure stays a retryable recovery error, as today, because it restores what a refused reload removed and the next reload retries it. The reload paragraph's "refuses that reload and leaves the daemon running, whatever the plugin declared" stands for every value (AC-7 survivor). A Stage 2 refusal still stops the plugin and still parses into an `*rpc.RPCCallError`; whether ze stops is the plugin's value, and so it is for a failure to deliver the configuration: at boot a `yes` plugin that fails either way refuses the boot (AC-3), a `no` one is left out (AC-4). The failure policy is applied when the process ends, no longer at a startup stage; only the respawn disagreement still stops ze at start. The directive of 2026-09-06 keeps `fatal` open to every plugin for a crash while running (C-3), and for a failure at start it is superseded by the ruling of 2026-11-29, requirements 9 and 10 (his words, voice-transcribed: "If a user set the value as no in that section for a plugin it is allowed to failed at start, otherwise it is not", and "only the operator can decide to make them no"): AC-12 lets the operator's `no` override a plugin's `fatal` at start. The section's anchor naming `configRefusalIsFatal` goes with the function. This child rewrites the section; child 5 edits nothing in it |
| `docs/architecture/api/architecture.md` | Plugin Auto-Loading | beyond the derivation: the page states the flag's rule | "One field decides what a rejected configuration does to startup: `FatalOnConfigError` makes a plugin's REFUSAL of its own config stop ze, rather than stopping that plugin and letting the daemon run without it." | departs | After this child the `mandatory` value decides, refusal or not, and the field decides nothing. This child rewrites the sentence and removes `FatalOnConfigError` from the section's source anchor on `registry.go`; child 5 edits nothing on the page |
| `docs/plugin-development/protocol.md` | Stage 2: Config (Engine to Plugin) | beyond the derivation: the author's guide states the flag's rule | "ze itself stops when your registration carries `FatalOnConfigError`" | departs | After this child a refusal stops the plugin, and ze does not start, or refuses the reload, when the plugin's value is `yes`, the default every plugin of the tree declares; an operator who writes `no` lets ze run without it. This child rewrites the sentence; the Stage 1 fields on the same page are child 4's |
| `docs/functional-tests.md` | Test-Only Internal Plugins (`internal/test/plugins/`) | `internal/test/plugins/optionalboot`; this spec changes the page | "Neither plugin declares a failure policy or `FatalOnConfigError`, so only the boot rule tells the two outcomes apart." | departs | The paragraph also says "A config that writes only the owner's section loads the provider through the optional edge alone: ze starts". The optional-only boot rule the pair proves is deleted. After: a config that writes only the owner's section exits 1, because the provider's default is `yes`; with `fake-optional-provider no;` written ze starts, logs `fake-optional-owner running` and reports the provider under `doctor-plugin-stopped`. The flag's name leaves the paragraph here; child 5 edits nothing on the page |
| `docs/architecture/api/process-protocol.md` | Tier-Ordered Startup | `internal/component/plugin/server`; this spec changes the page | "A reload and a compensation keep every plugin required, so a reload that cannot be served stays refused" | departs | Requirement 9 leaves out a `no` plugin that fails at start, and a reload and a compensation each start plugins. After: a reload keeps every `yes` plugin required and is refused when one fails (AC-6), and goes on without a `no` plugin that fails by itself (AC-7); a compensation keeps every `yes` plugin required, so a `yes` plugin that fails there fails the compensation as today (the server keeps the inverse transaction and blocks new reloads until a retry succeeds), and a `no` plugin that fails there is left out and reported under `doctor-plugin-stopped`, while the compensation restores the rest (AC-33). The paragraph's optional-edge exemption and its "a `fatal` failure policy or a respawn disagreement stops ze as for any plugin" go with the 2026-11-28 decision row: the respawn disagreement stays |
| `docs/guide/graceful-restart.md` | What Ze Advertises | beyond the derivation: the guide states the GR refusal's outcome at start | "The refusal runs at offline `ze config validate`, at `config commit`, and at startup rather than leaving the daemon running without Graceful Restart." | departs | True today because `bgp-gr` sets `FatalOnConfigError`. After this child it holds while `bgp-gr`'s value is `yes`, its default: with nothing written the refusal at startup still ends the boot (AC-3, AC-12). With `bgp-gr no;` written, ze starts without the plugin, so the daemon runs without Graceful Restart and reports `bgp-gr` under `doctor-plugin-stopped` (AC-4). The sentence is rewritten to say both; the page's one decision row (the `short-lived` and `long-lived` containers, 2026-11-22) is about syntax and is untouched |
| `docs/architecture/wire/capabilities.md` | 9c. Link-Local Next Hop (Code 77) | beyond the derivation: the page states the llnh refusal's outcome at start | "both at commit (config-verify) and at startup, where the refusal stops ze" | departs | True today because `bgp-llnh` sets `FatalOnConfigError`. After this child the refusal at startup stops ze while `bgp-llnh`'s value is `yes`, its default (AC-3, AC-12); with `bgp-llnh no;` written ze starts without the plugin, so no session advertises the capability, and reports `bgp-llnh` under `doctor-plugin-stopped` (AC-4). The sentence is rewritten to say both. The page has no Design decisions section |
| `ai/doors/le-tooling.md` | Boundaries | `internal/test/plugins/optionalboot` | "A bare `go test` omits the feature tags" | agrees | The owed runs of the `optionalboot` package go through `./le test unit pkg path`, which takes the feature tags; only its package comment changes |
| `docs/architecture/zefs-format.md` | Key Namespaces | `internal/component/plugin/server` | "Why ze last stopped itself because of a plugin" | agrees | The `meta/plugin/last-stop` record keeps its key and shape; a boot-refused entry now fills the plugin field it already has |
| `docs/architecture/config/syntax.md` | bus | `internal/component/plugin/server`, `internal/component/plugin/yang` | "Whether to restart when the process exits" | agrees | `respawn` and the failure policy keep deciding a crash while running; the `plugin { mandatory }` section is added to this page beside `bus` |
| `ai/doors/core.md` | Boundaries | `internal/core/diagnostic` | "A registry holds value types and is the only list." | agrees | The doctor code table loses `doctor-plugin-startup-phase-failed` and gains none; nothing copies the table |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server` | "Every engine operation names the message it carries or" | agrees | No engine operation is added: the value is read from the config tree and the Stage 1 declaration, and no plugin identity is authorized differently |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Event delivery is untouched; a left-out plugin has no queue |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server` | "The pipe wins: a command path names the subject" | agrees | No command and no pipe operation is added or changed; `ze request plugin restart` is used as it is |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server` | "A command may override any generic pipe operation that" | agrees | No command and no pipe operation is added or changed |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server` | "A pipe operation works on the answer of the" | agrees | No command and no pipe operation is added or changed |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/plugin/doctor`, `internal/component/plugin/server`, `internal/component/plugin/yang` | "A reload that changes the certificate a serving hub's" | agrees | The managed listener is untouched; a reload is refused here only for a `yes` plugin that fails its start |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/plugin/doctor`, `internal/component/plugin/server`, `internal/component/plugin/yang` | "An authorized operator can commit the first or a later version" | agrees | The fleet web editor is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server` | "it keeps the line intact and places an inline" | agrees | No existing config line is modified under the implied display by this child |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server` | "Everything on the bus is a participant named by" | agrees | The `plugin > mandatory` section is not a bus rule: no participant, list or filter of the bus changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server` | "A `send > to` list written on a participant" | agrees | The `plugin > mandatory` section is not a bus rule: no participant, list or filter of the bus changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server` | "A `receive > from` list limits who may address" | agrees | The `plugin > mandatory` section is not a bus rule: no participant, list or filter of the bus changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server` | "A send and a receive allow-list of message names" | agrees | The `plugin > mandatory` section is not a bus rule: no participant, list or filter of the bus changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server` | "What is written on the participant and what is" | agrees | The `plugin > mandatory` section is not a bus rule: no participant, list or filter of the bus changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server` | "The bus does not arbitrate between participants: no exclusive-role" | agrees | The `plugin > mandatory` section is not a bus rule: no participant, list or filter of the bus changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server` | "One display shows every registered default beside what the" | agrees | The registered default decides with nothing written, and child 2 of this set shows it under `\| implied`; this child adds no other implied relationship |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/plugin/server` | "The BGP RIB resolves next hops against directly connected" | agrees | The BGP RIB still loads `connected` with no block written, by its own registration, and nothing names either plugin in engine code. What changes is the outcome when `connected` fails at start: its value decides (Key Design Decisions, the former C-1) |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server` | "With no daemon running, a command that parses a" | agrees | The section is validated with no daemon, against the registry and the endpoints the config writes; nothing refuses it because no daemon runs |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server`, `internal/core/diagnostic` | "A commit fails when it configures a feature that" | agrees | Untouched: the data-plane mismatch is not changed by this child |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server`, `internal/core/diagnostic` | "A configuration that holds such a mismatch is refused" | agrees | Untouched: the data-plane mismatch is not changed by this child |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server`, `internal/core/diagnostic` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | Untouched: no firewall verifier or annotation changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server`, `internal/core/diagnostic` | "Every data-plane selector names the plane it programs" | agrees | Untouched: no selector changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server`, `internal/core/diagnostic` | "BGP egress next-hop rewriting belongs exclusively in the export" | agrees | Untouched: the next-hop chain is not changed by this child |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server`, `internal/core/diagnostic` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Untouched: the next-hop chain is not changed by this child |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server`, `internal/core/diagnostic` | "are BGP engine steps compiled into" | agrees | Untouched: the next-hop chain is not changed by this child |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server`, `internal/core/diagnostic` | "Within an export chain, explicit next-hop sets" | agrees | Untouched: the next-hop chain is not changed by this child |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server`, `internal/core/diagnostic` | "Explicit next-hop addresses in" | agrees | Untouched: the next-hop chain is not changed by this child |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server`, `internal/core/diagnostic` | "applies only to forwarded routes and preserves the originator-chosen" | agrees | Untouched: the next-hop chain is not changed by this child |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server`, `internal/core/diagnostic` | "Every automatic filter-chain member Ze inserts" | agrees | Untouched: no filter-chain member is inserted or hidden by this child |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server`, `internal/core/diagnostic` | "The rule of 2026-11-23 above, that a configuration which" | agrees | A kernel-only feature on VPP still stays off while ze starts: its plugin did start, so the value is not asked (choice C-5, recommended a) |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "claims every discovered device by default, including" | agrees | `ze init` is untouched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "takes only an explicit answer:" | agrees | `ze init` is untouched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server` | "An ExaBGP script is an ordinary bus endpoint that" | agrees | A migrated script stays an ordinary endpoint; its entry is keyed by its endpoint name and defaults to `yes` |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/process`, `internal/component/plugin/server` | "ExaBGP wrapper endpoints request" | agrees | The wrapper's UPDATE delivery is untouched |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/component/plugin/doctor`, `internal/component/plugin/server`, `internal/component/plugin/yang` | "For a declared device that has never connected, Thomas" | agrees | Fleet alarms are untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/plugin/server` | "The looking glass may serve plain HTTP, because what" | agrees | Listener protocols are untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/plugin/server` | "The web and looking glass use the shared" | agrees | Certificate precedence is untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/plugin/server` | "A certificate that cannot be presented never stops ze" | agrees | A certificate that cannot be presented still never stops ze: the web or looking-glass plugin did start, so the value is not asked (choice C-5, recommended a) |
| `docs/architecture/cli/command-completion.md` | The producers | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/web-interface.md` | Source Files | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/cli/command-verbs.md` | The axis: does the command change the system | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/aaa-tacacs.md` | A registry, not a hardcoded chain | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/api/json-format.md` | Overview | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/command-ownership.md` | The Folder Test | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/diagnostics/production-diagnostics.md` | CLI first, MCP for free | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Decisions | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/api/ipc_protocol.md` | Overview | `internal/component/plugin/process`, `internal/component/plugin/server` | - | silent | Names the failure policy as a Stage 1 field only; says nothing of a failure at start, and the two new Stage 1 fields are child 4's |
| `docs/architecture/debugging/plugin-testing.md` | `ze plugin test` | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/l2tp/cpe-1-pppoe-client.md` | RFC obligations carried by this code | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/api/capability-contract.md` | Implementation Status | `internal/component/plugin/process`, `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/meta/role.md` | Keys Set | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/diagnostics/event-history-rings.md` | The decisions | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/plugin/rib-storage-design.md` | Overview | `internal/component/plugin/process`, `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/testing/ci-format.md` | Syntax Overview | `internal/component/plugin/process`, `internal/component/plugin/server` | - | silent | The `.ci` format is used as it is by the new tests; the page says nothing of what a start failure does |
| `docs/architecture/decisions/001-pull-model-metrics.md` | The Question | `internal/component/plugin/process`, `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/plugin-development/metrics.md` | Implementation Pattern | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/rib/unified-locrib.md` | Owner requirement: internal and external system RIB | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Redistribution source identity | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/forked-route-install.md` | The wire carries a name, the engine resolves it | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/irr-owner.md` | What is in place, and what is not | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/rib-transition.md` | Executive Summary | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/iface/management.md` | Two layers, not one flat list | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/plugin/component-boundaries.md` | The four components | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/plugin/show-enrichers.md` | The decisions | `internal/component/plugin/process`, `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/config/yang-config-design.md` | 1. Key Principle | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start; the registered tree validator it documents is used as it is |
| `docs/architecture/firewall/firewall-irr.md` | Decisions | `internal/component/plugin/server` | - | silent | Describes the `restart` policy of a process that ends while running, which this child leaves as it is |
| `docs/architecture/cli/command-namespacing.md` | The question | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/traffic/traffic-usage-monitor.md` | Placement | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/mcp/overview.md` | Protocol Profile | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/behavior/signals.md` | Supported Signals | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/config/apply-ordering.md` | The requirement | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/l2tp/subscriber-session-model.md` | Decisions | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/static-routes.md` | A main-table route reaches the FIB through the Loc-RIB | `internal/component/plugin/doctor`, `internal/component/plugin/server` | - | silent | Names a startup tier for ordering only; says nothing of a failure at start |
| `docs/architecture/behavior/peer-lifecycle.md` | TL;DR | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/resolve.md` | Structure | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `ai/rules/cli.md` | Directives | `internal/component/plugin/server` | - | silent | No command, flag or output format is added or changed |
| `docs/architecture/api/wire-format.md` | Transport | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/bgp/structural-forwarding.md` | Four costs, and what replaced them | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/overview.md` | 1. What is Ze? | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/testing/runner-architecture.md` | Layers | `internal/component/plugin/server`, `internal/core/diagnostic` | - | silent | The functional runner is not touched; the new `.ci` tests use it as it is |
| `docs/architecture/update-cache.md` | Purpose | `internal/component/plugin/process`, `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/plugin-manager-wiring.md` | Problem | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Rule 1: the backend loads on demand | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Decisions | `internal/component/plugin/process`, `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/ospf/bfd-client.md` | Decisions | `internal/component/plugin/server` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/plugin/feature-gates.md` | The inventory is `feature-gates.txt` | `internal/component/plugin/server` | - | silent | No feature gate is added; R-4 names the build tag of a plugin compiled out, as the dependency refusal does |
| `docs/architecture/bgp/replay-cursor.md` | The decisions | `internal/component/plugin/process` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/config/environment.md` | Overview | `internal/component/plugin/process` | - | silent | The section is not under `environment` and no env var is added |
| `docs/architecture/diagnostics/procfs-diagnostics.md` | The decisions | `internal/component/plugin/process` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/architecture/memory/lifetime-contracts.md` | TL;DR | `internal/component/plugin/process` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |
| `docs/features/ai-first.md` | Shared Registrations | `internal/component/plugin/doctor`, `internal/core/diagnostic` | - | silent | Says nothing of a plugin failing at start, and no file is edited for what it describes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The config file: `plugin { mandatory { <name> yes|no; } }`, entries stored as strings.
- Each plugin's declaration: `registry.Registration` for a compiled-in plugin, the Stage 1 declaration for an external program.
- A plugin failing any step of its start, at boot or under a reload.

### Transformation Path
1. The config parser accepts the section through the free-form container. The validator the plugin server registers for the block refuses a name that is neither a registered plugin nor an endpoint the config writes, and a value other than `yes` or `no`, at commit, at load and in `ze config validate`.
2. The plugin server reads the written entries from the candidate tree, beside the endpoints, at boot and for each reload.
3. The plugin server resolves one effective value per process: the written entry for its key, else the default its registration or its Stage 1 declaration states, else `yes` (a plugin that failed before it declared anything).
4. `runPluginPhaseWithin` handshakes the `no` processes of a tier apart from the `yes` ones, as it does today for the optional-only set, so a `no` plugin's failure aborts no sibling's barrier.
5. A failed `yes` process fails the phase. At boot every phase records the startup failure, naming the plugin, the stage, the cause and the config line; under C-11 (a) `cmd/ze/hub` exits 1 and the last-stop record holds the plugin's name, and under C-11 (b) the daemon stays up with the management plane only (AC-3). Under a reload the reload is refused and the running state restored.
6. A failed `no` process is rolled back, recorded stopped and remembered as left out; the phase does not fail. Its hard dependents are judged by their own value (AC-5).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config ↔ plugin server | The written entries, read by the server from the candidate tree at boot and for each reload; the block's validator registered by the server | No |
| Engine ↔ external plugin | Two optional fields of the Stage 1 declaration | No |
| Plugin server ↔ doctor | The stop record (running daemon) and the last-stop record (no daemon) | No |

### Changed-Wire Census

**Search evidence:** the searches of the design of commit 7114ff7df0 over `internal/`, `cmd/`, `pkg/`, `test/` and `docs/` for `declare-registration`, `failure-policy` and `DeclareRegistrationInput` in Go, Python, shell, Rust, JavaScript, `.ci` and Markdown files; on 2026-11-30 a search of `internal/` for `ExtractPluginsFromTree`, `JudgeDeclaration`, `declarationFromStdout` and `stage1Checks` confirmed the readers below. Positive control: the search finds the known Go reader `registrationFromRPC` (`startup.go`) and the Python writer embedded in `test/plugin/filter-wire-python-plugin.ci`. No shell, Rust or JavaScript writer exists in the repository.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Stage 1 declaration (JSON) | writer | `pkg/plugin/sdk`, `sdk.Registration` (alias of `rpc.DeclareRegistrationInput`) | `pkg/plugin/rpc/types.go` holds `failure-policy` beside the new fields | Child 4 adds two optional fields, `mandatory` (`yes` or `no`) and `essential-service` (a short name). This child reads them: absent reads as `yes` and not essential |
| Stage 1 declaration (JSON) | writer | Compiled-in plugins run external (`ze plugin <name>`), their `sdk.Registration` | `internal/plugins/exabgp/main_sdk.go` sets `FailurePolicy` the same way | Preserve: every plugin of the tree keeps the default, so none writes `mandatory`; child 4 makes `./le plugin declarations check` compare both fields. The essential-service values are written by child 3 |
| Stage 1 declaration (JSON) | writer | Python plugin embedded in `test/plugin/filter-wire-python-plugin.ci` | found by the `declare-registration` search | Preserve: writes neither field, read as `yes` |
| Stage 1 declaration (JSON) | writer | Test fixtures, `internal/test/fixture` (`plugin_fixture_failure_policy.go`, `plugin_fixture_external_yang.go`) | found by the `FailurePolicy` search | Preserve: no fixture declares either field. The external program that declares `no` is a script embedded in `mandatory-external-declares-no.ci` |
| Stage 1 declaration (JSON) | writer | A third-party plugin outside the repository | `ai/doors/plugin-infra.md`, "Who depends on it from outside" | Preserve: both fields optional; documented in `docs/plugin-development/protocol.md` |
| Stage 1 declaration (JSON) | reader | `registrationFromRPC` (`startup.go`), `readEarlyDeclaration` (`early_stage1.go`) | found by the `DeclareRegistrationInput` search | Change: carry both fields into the process's registration |
| Stage 1 declaration (JSON) | reader | Query mode, `declarationFromStdout` (`plugin/declarations.go`), and the judge `plugin.JudgeDeclaration` dispatches to (`stage1Checks`) | same search | Preserve the query-mode reader: it decodes into `rpc.DeclareRegistrationInput`, so the fields arrive with the type. Preserve the check table: an unknown `mandatory` word is refused by `rpc.DecodeDeclaration` before any entry runs, at Stage 1 and in the conformance command alike (child 4, AC-21) |
| Config file | writer | The operator, the editor's `set`, the configs in the repository | no config in the repository holds a `plugin` section since 34f8c2b490 | Change: new optional section; no config needs converting, because absent means the registered defaults |
| Config file | writer | `ze exabgp migrate` | writes `bus` endpoints only (`ai/doors/system-plugins.md`) | Preserve: writes no entry, so a migrated config keeps every default |
| Config file | reader | The plugin server at boot and reload, and the block's registered validator at commit and in `ze config validate` | `config.ExtractPluginsFromTree` is called from `autoload_reasons.go` for the sibling `bus` section | Change: both read the new section |

### Integration Points
- `runPluginPhaseWithin` and `runPluginStartup` - the one place the value is asked.
- `registry.Registration` and `rpc.DeclareRegistrationInput` - the two declarations.
- `config.RegisterScopedTreeValidator` - the validation of the section.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The value is read from the candidate tree by the server, as the endpoints are |
| No unintended coupling (components stay isolated) | Yes | Config learns the section's rules through a registered validator; it imports no plugin and names no section |
| No duplicated functionality (extends existing, does not recreate) | Yes | Existing Mechanisms: three deciders deleted, the leave-out and refusal machinery reused |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No hot path is touched |
| Registration over hardcoding, outbound | Yes | Each plugin declares its default in its own registration |
| Registration over hardcoding, inbound | Yes | Searched for lists that would learn a plugin name: the YANG module (none: free-form container), the validator and completion (derive from the registry and the written endpoints) |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The values are spelled `yes` and `no`, not `true` and `false` | The ruling's words, as recorded and shown to Thomas, and the boot bullet of `ai/META-DECISIONS.md` | One enumeration changes | Thomas approving the presentation, which shows the spelling | unvalidated |
| A-2 | A reload goes on without a `no` plugin that fails | Requirement 9 of the ruling (a `no` plugin that fails at start is left out), applied to the start a reload performs; the reload refusal of requirement 8 covers only `yes` | AC-7 flips to "refused" and the core-design departure shrinks | Answered: the former choice C-2 (Key Design Decisions) | confirmed |
| A-3 | `ze:allow-unknown-fields` values can be validated and completed on the offline walk, from a validator the plugin server registers | The extension's description; `environment > log` uses it; `config.RegisterScopedTreeValidator` | The section needs another YANG shape giving the same grammar, or a seam in `internal/component/config`, which then joins Subsystems changed and the Design documents are derived again | A unit test of `ze config validate` refusing an unknown name, written first | unvalidated |
| A-4 | An external plugin's declaration is always held before the value is needed | `ai/doors/plugin-infra.md`: declared external plugins run before the full parse | A plugin that never declared reads as `yes` (AC-8), which is the safe side | `TestMandatoryDefaultOfUndeclaredPluginIsYes` | unvalidated |
| A-5 | No test other than those in the TDD plan relies on a family-phase failure leaving ze running | The comment "A failed family phase records no startup failure: ze runs on" | More tests need converting, each through the test judge | The scoped functional run of `test/plugin` after the change | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A plugin every BGP config pulls in (connected, interface on Linux) fails at boot and now stops ze, where the 2026-11-28 ruling started it | `test/plugin/optional-dependency-boot-failure.ci` goes red | Intended by requirements 7 and 8 (the former choice C-1, answered): the operator writes `connected no;` to get the earlier outcome, and the boot refusal prints that line |
| R-2 | A `yes` and a `no` plugin of one tier: the `no` one's failure reaches the `yes` one's barrier | A `yes` plugin fails with a barrier abort it did not cause | The `no` plugins handshake under a coordinator of their own, as the optional-only ones do today |
| R-3 | A `no` plugin left out is a hard dependency of a `yes` plugin | The boot refusal names only the dependent | AC-5: the message names both and gives both fixes |
| R-4 | A written entry names a plugin the build lacks (a gated feature compiled out) | Commit refused on a config that loaded on another build | The refusal names the build tag, as `ResolveDependencies` does for a missing dependency |
| R-5 | The section's validator is registered and never run on the offline walk (config door trap) | `ze config validate` accepts `plugin { mandatory { nosuch no; } }` | The validation test runs through `ze config validate` and through boot (`config-validate-agrees-with-boot`) |
| R-6 | Two endpoints run one compiled plugin; one entry covers both | An operator expects per-endpoint control | The key is the plugin, stated in the guide; per-endpoint control is not in the ruling |
| R-7 | Tests that set `FatalOnConfigError` or rely on `FailureFatal` at start (15 test files) lose their subject | Compile errors and reds in `internal/component/plugin/server` | Each is converted to the value in the same phase that deletes the mechanism; an expectation change goes to `ze-test-judge` |
| R-8 | A reload that changes an entry from `yes` to `no` for a plugin that is down | The plugin stays unreported | The reload applies the candidate's values before it starts anything, and the stop record is kept |
| R-9 | At daemon start a block whose scoped validator fails is dropped from the in-memory tree (`LoadConfigForStart`), so a `plugin` section with one bad entry loses every `no` the operator wrote | A boot refused for a plugin the file sets to `no` | The safe side: every plugin then reads as its default `yes`. The boot refusal and `ze doctor` name the dropped section and the bad entry, and AC-2 refuses that entry at commit and in `ze config validate`, so only a hand-edited file reaches the start with it |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A router that does not start (a value read as `yes` that should be `no`), or one that starts without its firewall (the reverse). Both are boot-time and visible in the first log lines |
| How is it reverted? | A revert of the implementation commits; no stored state changes format except the last-stop entry gaining a plugin name where it had none |
| Who else touches this path? | The plugin server's startup and reload, the six registrations whose `FatalOnConfigError` stops deciding anything, the Stage 1 declaration of every external plugin |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `plugin { mandatory { bgp-bmp no; } }` and a `bgp-bmp` that refuses Stage 2 | → | the value resolution and the leave-out path of `runPluginPhaseWithin` | `test/plugin/bmp-locrib-external-refuses.ci` |
| The same config without the section | → | the boot refusal and the last-stop record | `test/plugin/mandatory-plugin-fails-boot-refused.ci` |
| `plugin { mandatory { nosuch no; } }` committed | → | the block's registered validator | `test/plugin/mandatory-unknown-name-refused.ci` |
| A reload starting a `yes` plugin that fails | → | the reload refusal | `test/reload/mandatory-plugin-fails-reload-refused.ci` |
| A BGP configuration the `bgp` plugin refuses at Stage 2, with no `plugin` section written | → | `bgp`'s default `yes` judged by the value resolution, with no reader of `FatalOnConfigError` left | `test/plugin/bgp-refuses-config-boot-refused.ci` |

## Acceptance Criteria

The ids are those of the design of commit 7114ff7df0, kept so a citation of
one still finds it. AC-1 is child 2's; AC-10 and AC-11 are child 3's. AC-15
(the clause of the former AC-11 that states the registration default) is
child 4's, and AC-16 (the flag is gone) is child 5's. AC-31 (a failed recovery) and AC-33 (a compensation) were added here on 2026-11-30, each the next id the set had not used.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-2 | The operator writes `<name> no;` or `<name> yes;` for a registered plugin, the firewall included, or for an endpoint the config writes | The commit is accepted, and the value written is the one the next boot and the reload that carries it act on (AC-4, AC-7 for `no`; AC-3, AC-6 for `yes`). How `show config` and `\| implied` print the entry is child 2's AC-17 | An entry whose name is no registered plugin and no written endpoint, or whose value is not `yes` or `no`, is refused at commit and by `ze config validate` with the name, the reason and the command that lists the valid names: a line that loads to do nothing is never accepted |
| AC-3 | At boot, a plugin whose value is `yes` fails any step of its start (declaration, config refusal, config delivery, ready work), in the config-path, explicit or family phase | Written for the reading Thomas picks under C-11. (a), the current text: ze exits 1 before `Ze running.`. Standard error names the plugin, the stage, the plugin's cause, that the plugin is mandatory, and both fixes: correct the cause, or write `<name> no;` under `plugin { mandatory { } }`. The next `ze doctor`, with no daemon, reports `doctor-plugin-fatal-stop` naming the same plugin and fixes. (b), management only: ze does not exit and does not reach `Ze running.`; it logs, at error level under `doctor-plugin-fatal-stop`, that it is not in service, with the same plugin, stage, cause and both fixes; the CLI and SSH answer, the management-plane plugins C-11 (b) names (`sysctl`, `interface`, `iface-dhcp` when the config takes an address by DHCP, `firewall`) run, no other plugin is started, and `ze show doctor` reports the same row. When the failed plugin is itself one of those, ze exits 1 as under (a). After the cause is corrected and the config committed, ze starts in service without a restart of the process | A plugin whose value is `no` (AC-4): the operator declared ze may start without it |
| AC-4 | At boot, a plugin whose value is `no` fails any step of its start | ze reaches `Ze running.` with every other plugin running. One warning line under `doctor-plugin-stopped` says ze started without the plugin, with the stage, the cause, that its value is `no`, and the fix `ze request plugin restart <name>`. `ze show doctor` reports the same row. After the cause is corrected and that command run, the plugin runs and the row is gone | None: every `no` plugin that fails is left out and reported |
| AC-5 | A `no` plugin is left out, and another plugin hard-depends on it | A dependent whose value is `no` is left out too, reported with the dependency it lacks. A dependent whose value is `yes` refuses the boot as in AC-3, and the error names both plugins and the fix for each | A plugin that reaches the left-out one only through an optional dependency runs on: its registration says it can |
| AC-6 | A reload starts a plugin whose value is `yes`, and it fails | The reload is refused, the running config and every running plugin are kept, and the answer names the plugin, the stage, the cause and both fixes. ze keeps running, also when the plugin declares the `fatal` failure policy | A reload refused for any other reason is unchanged |
| AC-7 | A reload starts a plugin whose value is `no`, and it fails | The reload is accepted without it, and the plugin is reported as in AC-4 | A reload whose candidate changes the plugin's value to `yes` judges it as `yes` (AC-6): the candidate's values apply to the reload that carries them. A `no` plugin whose handshake the reload's own context ended (the reload's budget, a shutdown, a request client going away) refuses the reload whatever its value: requirement 9 covers a plugin that fails at start, and a handshake ended by the reload's context is not the plugin's failure ("Broken Plugin Recovery", process-protocol "refuses that reload and leaves the daemon running, whatever the plugin declared"). The running config and every running plugin are kept, the answer names the plugin and what ended its handshake, and no stop is recorded: the plugin leaves the configured set with the refused candidate (`unconfigureFailedReloadStart`), so no `doctor-plugin-stopped` row follows |
| AC-8 | A plugin that fails at start before it declared anything (a missing external binary, a refused Stage 1) | Its value is the written entry, else `yes`: ze does not start, as in AC-3 | An operator who wrote `no` for that endpoint gets AC-4 |
| AC-9 | An external plugin whose Stage 1 declaration states `mandatory no` and an essential service | With nothing written its value is `no`, so a failure at start leaves it out as in AC-4, and its registration in the daemon holds the essential service it declared, which child 2 (its AC-26) and child 3 (its AC-10) read. A declaration that states neither reads as `yes` and not essential | A `mandatory` word other than `yes` or `no` is refused when the declaration is decoded, which is child 4's AC-21: an unknown answer is never read as a default, and the plugin is one that failed before it declared, so AC-8 decides its value |
| AC-12 | A plugin that declares the `fatal` failure policy, or one that used to set `FatalOnConfigError`, with value `no`, fails at boot | ze starts without it, as in AC-4: the value is the only decider of a start failure. With value `yes` it refuses the boot as in AC-3, with the same message as any other plugin. In particular, a BGP configuration the `bgp` plugin refuses at Stage 2, with no `plugin` section written, ends the boot as AC-3 says, naming `bgp`, its cause, that `bgp` is mandatory, and both fixes (`bgp-refuses-config-boot-refused.ci`): the outcome `FatalOnConfigError` bought for BGP is kept by its default `yes`, not by the flag | The respawn disagreement still stops ze: the config asks for what the plugin forbids, which no value changes |
| AC-13 | A running plugin's process ends | ze does what the plugin's declared failure policy says (`restart`, `ignore`, `fatal`), whatever its `mandatory` value | None: the value is not read once a plugin has started. A restart of a running plugin that fails at start is AC-31, decided by C-10 |
| AC-31 | A running plugin reports `broken`, ze restarts it once ("Broken Plugin Recovery"), and the restart fails at a startup stage. Example: the firewall plugin of a running router, value `yes` with nothing written, reports `broken` after its nft ruleset was refused, and its restart refuses the same ruleset at Stage 2 | Written for the option Thomas picks under C-10. (a): ze keeps running; the plugin stays stopped and is reported under `doctor-plugin-stopped` with the cause and `ze request plugin restart <name>`, whatever its value and its failure policy, as today. (b): the value is asked as at boot: a `yes` plugin stops ze, with the message and the last-stop record of AC-3, and a `no` plugin stays stopped as in (a). (c): the failure is the running plugin's, so its declared failure policy decides as in AC-13: `fatal` stops ze, `restart` and `ignore` leave it stopped as in (a) | Under every option a plugin whose value is `no` stays stopped and reported, and the recovery is never retried in a loop |
| AC-33 | A compensation ("Tier-Ordered Startup": "A reload and a compensation keep every plugin required"; "Broken Plugin Recovery": it "receives the existing undo owner's `before` map") starts a plugin to restore the running state, and that plugin fails at start. Today `compensateReload` restarts the owners the refused reload removed (`restoreOriginalJournals`) and returns the error of a failed start, so the compensation fails. Example: a reload that removed an owner plugin, written `<name> no;` in the running config, is refused by a later verification, and the compensation's restart of that owner refuses its config at Stage 2 | Value `no`: the plugin is left out as in AC-4: it keeps its configured name, which the restored config names, and a stop record under `doctor-plugin-stopped` with the cause and `ze request plugin restart <name>`, and the compensation restores every other participant and succeeds. Value `yes`: the compensation fails as today: the server keeps the inverse transaction and blocks new reloads until an explicit retry succeeds, and the answer names the plugin, the stage, the cause and both fixes | The replacement startup a removal recovery runs ("Shutdown") is not a compensation: its failure stays a retryable recovery error whatever the value, because it restores what a refused reload removed and the next reload retries it |
| AC-14 | The pages that state the old rules | Each states the new one: `docs/guide/plugins.md` "When a Plugin Fails", `docs/guide/configuration.md`, `docs/architecture/config/syntax.md`, `docs/architecture/api/process-protocol.md` ("Tier-Ordered Startup", its "A reload and a compensation keep every plugin required" included, stated as AC-6, AC-7 and AC-33 say; the decision row; and in "5-Stage Startup Protocol": in "Filter Insertion", "A declaration refused on its own (an unknown field, `raw` as a set) holds no loaded chain, and the plugin's failure policy decides what ze does", which becomes the plugin's value; in "Shutdown", "ordinary startup and runtime failures keep their declared failure policy", which becomes: ordinary startup failures follow the value, runtime failures keep the policy, and the replacement startup's failure stays a retryable recovery error; the Stage 2 refusal paragraph and the delivery-failure paragraph after it, with the anchor naming `configRefusalIsFatal`; "applies it when the plugin's process ends, and when the plugin fails a startup stage after it has declared"; the reload paragraph after the directive of 2026-09-06, whose `fatal` plugin "stops the daemon"; "A `fatal` plugin that does not reach running stops ze in every startup phase"; and the directive "Configuring a plugin is accepting its terms", which gains the note that for a failure at start the ruling of 2026-11-29, requirements 9 and 10, supersedes it), `docs/architecture/api/architecture.md` ("Plugin Auto-Loading": the sentence "One field decides what a rejected configuration does to startup", and `FatalOnConfigError` in its source anchor), `docs/plugin-development/protocol.md` ("Stage 2: Config": "ze itself stops when your registration carries `FatalOnConfigError`"), `docs/functional-tests.md` (the `optionalboot` paragraph of "Test-Only Internal Plugins"), `docs/architecture/core-design.md` (the 2026-11-26 row), `docs/architecture/plugin/plugin-relationships.md` ("Startup Tiers"), `docs/architecture/hub-architecture.md` ("Failure policy (Stage 1)"), `docs/architecture/config/transaction-protocol.md` ("Broken Plugin Recovery": the recovery exemption, the reload's "A `fatal` plugin that crashed or refused during the same reload still stops the daemon", and boot's "there a `fatal` plugin that did not reach running stops ze", with the recovery stated as C-10 decides; its "A handshake that context ended, through the reload's budget, a shutdown or a request client going away, is the reload's refusal rather than the plugin's failure" is kept and said to hold for every value, as the AC-7 survivor states), `docs/architecture/doctor-and-health-checks.md` (the plugin lifecycle rows, the deleted code, and in "Recent events": the `doctor-config-reload-refused` row's "the plugins a new configuration needs that could not be resolved or did not start", and "A fatal plugin whose startup the reload's tier or caller ended is left not running", rewritten as the AC-7 survivor states: such a plugin refuses the reload whatever its value and records no stop), `docs/guide/graceful-restart.md` ("What Ze Advertises": "at startup rather than leaving the daemon running without Graceful Restart", which holds while `bgp-gr`'s value is `yes`), `docs/architecture/wire/capabilities.md` (section 9c: "at startup, where the refusal stops ze", which holds while `bgp-llnh`'s value is `yes`), `ai/doors/plugin-infra.md` (the trap), the package comment of `internal/test/plugins/optionalboot`, and a dated note on `plan/learned/DESIGN-HISTORY.md` row "ANY plugin failure aborts the whole startup tier" | The three ruling records under `plan/records/` are history and are not rewritten. The Stage 1 fields of `docs/plugin-development/protocol.md` are child 4's page edit. The `FatalOnConfigError` rows of `plugin-system.md` and `plugin-relationships.md` are corrected here to say nothing reads the flag, and deleted by child 5. After this child no page sentence says the flag stops ze; the remaining names of the flag (those two rows, the registration lines, their comments, and the `optionalboot` unit test's call of `registry.IsFatalOnConfigError`) are child 5's |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Starts ze with a mandatory plugin that cannot start | config load → value resolution → phase failure → startup error → exit 1 → last-stop record → `ze doctor` | `mandatory-plugin-fails-boot-refused.ci` |
| 2 | Declares that plugin optional and starts again | written entry → leave-out path → stop record → `ze show doctor` → `ze request plugin restart` | `bmp-locrib-external-refuses.ci`, `mandatory-no-plugin-restart-clears.ci` |
| 5 | Reloads a config that starts a failing plugin | reload → started plugin fails → refused (`yes`) or accepted without it (`no`) | `mandatory-plugin-fails-reload-refused.ci`, `mandatory-no-plugin-fails-reload-accepted.ci` |

Stories 3 and 4 of the parent design are child 2's and child 3's.

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestMandatoryValueWrittenBeatsDeclared` | AC-2, AC-9: written entry, then declaration, then `yes` | |
| `TestMandatoryDefaultOfUndeclaredPluginIsYes` | AC-8 | |
| `TestMandatoryYesFailsEveryBootPhase` | AC-3: config-path, explicit and family phase each record the startup failure | |
| `TestMandatoryNoIsLeftOutInEveryBootPhase` | AC-4 | |
| `TestMandatoryNoSiblingFailureDoesNotAbortYesBarrier` | R-2 | |
| `TestMandatoryHardDependentFollowsItsOwnValue` | AC-5 | |
| `TestMandatoryYesReloadRefusedDaemonKeepsRunning` | AC-6, the `fatal` policy included | |
| `TestMandatoryNoReloadAcceptedWithoutPlugin` | AC-7 | |
| `TestMandatoryIgnoresFailurePolicyAtStart` | AC-12 | |
| `TestRuntimeExitFollowsFailurePolicyWhateverTheValue` | AC-13 | |
| `TestFailedRecoveryOutcome` | AC-31, for the option C-10 picks: a `yes` plugin and a `no` plugin whose recovery restart fails at Stage 2 | |
| `TestMandatoryNoReloadContextEndedRefusesReload` | AC-7 survivor: a `no` plugin whose handshake the reload's context ended (budget, cancel) refuses the reload, and no stop record is left | |
| `TestMandatoryNoCompensationLeavesPluginOut` | AC-33: a compensation's start of a failing `no` plugin leaves it out with a stop record and the compensation succeeds; a failing `yes` plugin fails the compensation | |
| `TestValidateRefusesUnknownMandatoryName`, `TestValidateRefusesMandatoryValue` | AC-2, through `ze config validate` | |
| `TestLastStopBootRefusedNamesPlugin` | AC-3 | |

### Tests whose expectation the ruling changes

Each change is an expectation change and goes to `ze-test-judge` at implementation, before it lands; none is weakened to fit. A test that sets `FatalOnConfigError` to get a refused boot is converted to the value here; the six registrations keep their now-unread setting until child 5 removes the field. The rows of `docs/architecture/plugin/plugin-system.md` and `docs/architecture/plugin/plugin-relationships.md` that say the flag stops ze are corrected in this child's pages phase to say nothing reads it, and deleted by child 5.

| Test | What it asserts today | What it asserts after |
|------|-----------------------|-----------------------|
| `test/plugin/bmp-locrib-external-refuses.ci` | With no `plugin` section, ze stays up after `bgp-bmp` refuses, citing the absent `FatalOnConfigError` | Keeps every assertion, with `bgp-bmp no;` written in its config: the operator's choice is now what keeps ze up. It gains the "ze started without" line and the `doctor-plugin-stopped` row |
| `test/plugin/optional-dependency-boot-failure.ci` | A plugin only an optional edge loads is left out with nothing written | With the entry written `no` it is left out, as today; without it ze does not start (requirements 7 and 8, the former choice C-1) |
| `test/plugin/optional-dependency-boot-failure-written-block.ci` | A written block stays required | Unchanged in outcome; its citation moves to the ruling of 2026-11-29 |
| `TestConfigRefusalIsNotFatalWithoutTheFlag` and the tests of `startup_config_refusal_test.go` | The flag decides | The value decides (`TestMandatoryIgnoresFailurePolicyAtStart` replaces them) |
| `reload_refused_untouched_test.go`, `startup_removal_fatal_test.go`, `startup_tier_failed_test.go`, `startup_optional_test.go` | `FailureFatal` and the optional-only split at start | The value at start; the runtime cases stay |
| `test/plugin/failure-policy-fatal.ci`, `test/plugin/doctor-plugin-fatal-stop.ci` | A `fatal` plugin stops ze | Read at implementation: a start-time case moves to the value, a runtime case stays |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| none | N-A: the feature takes no numeric input | N-A | N-A | N-A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `mandatory-plugin-fails-boot-refused` | `test/plugin/` | The BMP config without the section: ze exits 1 with the cause and both fixes, and `ze doctor` names the plugin afterwards. New; judged by `ze-test-judge` at implementation beside the change to `bmp-locrib-external-refuses` | |
| `bmp-locrib-external-refuses` | `test/plugin/` | The same config with `bgp-bmp no;`: ze runs, doctor reports the plugin | |
| `mandatory-no-plugin-restart-clears` | `test/plugin/` | The cause corrected, `ze request plugin restart` brings the plugin up and clears the row | |
| `mandatory-family-phase-fails-boot-refused` | `test/plugin/` | A family auto-loaded plugin that fails stops the boot | |
| `mandatory-unknown-name-refused` | `test/plugin/` | A commit naming no plugin is refused with the fix | |
| `mandatory-plugin-fails-reload-refused` | `test/reload/` | A reload starting a failing `yes` plugin is refused and ze keeps serving | |
| `mandatory-no-plugin-fails-reload-accepted` | `test/reload/` | A reload starting a failing `no` plugin is accepted without it | |
| `mandatory-external-declares-no` | `test/plugin/` | An external plugin declaring `no` is left out when it fails, with nothing written | |
| `bgp-refuses-config-boot-refused` | `test/plugin/` | A BGP configuration `bgp` refuses, nothing written under `plugin { mandatory }`: the boot ends as AC-3 says (C-11), naming `bgp`, the cause, that `bgp` is mandatory, and both fixes. Moved here from child 5 on 2026-11-30, because the outcome is this child's decision | |

## Subsystems changed
- `internal/component/plugin/server` - one value per process decides a start failure at boot and on reload; the reader of `FatalOnConfigError` (`configRefusalIsFatal`), the fatal startup arm and the optional-only split are deleted; the written entries are read from the candidate tree; the block's validator; the Stage 1 readers; the last-stop entry names the plugin.
- `internal/component/plugin/process` - the stop record's detail carries the stage and the value.
- `internal/component/plugin/doctor` - the local fatal-stop row names the plugin and the config line.
- `internal/component/plugin/yang` - the `plugin { mandatory }` container.
- `internal/core/diagnostic` - `doctor-plugin-startup-phase-failed` is deleted.
- `internal/test/plugins/optionalboot` - its package comment, which says a config that writes only the owner's section starts ze without the provider and that neither plugin declares a failure policy or `FatalOnConfigError` because either would stop ze, is rewritten for the value: with nothing written the provider's default `yes` stops the boot, and the pair proves the `no` path. The unit test's assertion that calls `registry.IsFatalOnConfigError` (`optionalboot_test.go`) is child 5's, which deletes the lookup it calls.

The two declarations this child reads (the registration's default and the two
Stage 1 fields) are child 4's, and so is the refusal of a `mandatory` word
other than `yes` or `no`, at `rpc.DecodeDeclaration` (its AC-21), so this
child adds no Stage 1 check-table entry. The registration field `FatalOnConfigError`,
which nothing reads once this child lands, is removed with its six settings
by child 5. No Go fixture changes: the external program of
`mandatory-external-declares-no.ci` is a script embedded in the test, as in
`test/plugin/filter-wire-python-plugin.ci`.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/plugin/yang/`, container `plugin > mandatory` |
| YANG validation constraints | Yes | Values `yes` and `no` only |
| YANG custom validators | Yes | Names: a registered plugin or a written endpoint, with completion from the same two sources, registered by the plugin server |
| CLI commands/flags | No | No command is added |
| CLI grammar (keyword before value) | N-A | No command is added |
| Editor autocomplete | Yes | Plugin names and the two values |
| Functional test for new RPC/API | Yes | The Functional Tests table |
| Pipe completeness | N-A | No command answer changes shape in this child; the implied list is child 2's |
| Env var registration | No | The section is not under `environment` |
| Doctor check for runtime dependencies | N-A | No file, socket, port or kernel dependency is added |
| Doctor code per problem class | Yes | A `yes` plugin refusing the boot: `doctor-plugin-fatal-stop`, local phase, from the last-stop record. A `no` plugin left out: `doctor-plugin-stopped`, runtime, from the stop record. The essential-service warning is child 3's |
| Prometheus counters/metrics | No | The existing stopped-plugin gauge covers a left-out plugin |
| BGP family surface | N-A | No family, capability or attribute |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope changed? | Yes | The plugin-infrastructure feature page under `features/` |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md` |
| 3 | CLI command added/changed? | No | none |
| 4 | API/RPC added/changed? | No | none |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md`, "When a Plugin Fails" |
| 6 | Has a user guide page? | Yes | `docs/guide/plugins.md` |
| 7 | Wire format changed? | No | The Stage 1 fields are row 8 |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md` ("Tier-Ordered Startup" and the decision row), `docs/architecture/hub-architecture.md`; the Stage 1 fields are documented by child 4 |
| 9 | RFC behavior implemented? | No | none |
| 10 | Test infrastructure changed? | No | none |
| 11 | Affects daemon comparison? | No | none |
| 12 | Internal architecture changed? | Yes | `docs/architecture/core-design.md` (the 2026-11-26 decision row), `docs/architecture/plugin/plugin-relationships.md`, `docs/architecture/config/transaction-protocol.md`, `docs/architecture/doctor-and-health-checks.md` |
| 13 | Route metadata keys? | No | none |
| 14 | Prometheus counters? | No | none |
| 15 | Registered plugin, command, capability or inventory changed? | Yes | The doctor code inventory: one code deleted |
| 16 | Changed source files referenced by doc source anchors? | Yes | Derived at implementation by `./le spec citation anchors` |
| 17 | Existing docs show examples for this area? | Yes | `docs/guide/plugins.md` failure tables; `ai/doors/plugin-infra.md` trap |

## Design presentation

### What changes

One line of configuration per plugin decides whether its failure at start
holds the boot: `plugin { mandatory { <plugin-name> yes|no; } }`. Every plugin
registers its own entry with the default it declares, and every plugin Ze has
declares `yes`, so with nothing written a plugin that fails at start stops ze
from starting in service and, on a reload, refuses the reload. The operator
writes `no` to let ze start without a plugin; that plugin is then left out when
it fails, and the log and `ze doctor` report it with its cause and the command
that restarts it. `no` is accepted for any plugin.

The value is the only decider of a failure at start. Three mechanisms that
decided it are deleted: the `FatalOnConfigError` registration flag, the
startup half of the `fatal` failure policy, and the 2026-11-28 rule that left
out a plugin only an optional dependency loads. What a plugin does when it
crashes while running stays with its declared failure policy.

### Before and after

The examples keep the numbers of the design of commit 7114ff7df0; 1 and 2 are
child 2's and 8 is child 3's.

3. **What the operator writes** to let ze start without BMP: `plugin { mandatory { bgp-bmp no; } }`. The commit is accepted and the next boot acts on it; how `show config` prints it is child 2's (its AC-17).

4. **A mandatory plugin fails at boot** (the `bgp-bmp` endpoint of `bmp-locrib-external-refuses.ci`, nothing written). Before: the outcome depended on the phase and the flags. After: ze exits 1 and prints: `error: ze did not start: plugin bgp-bmp failed to start at stage 2 (configure): bgp-bmp Loc-RIB monitoring cannot run: event bus is unavailable. bgp-bmp is mandatory, so ze does not start without it. Correct the failure, or let ze start without bgp-bmp by writing: plugin { mandatory { bgp-bmp no; } }`. `ze doctor` run afterwards reports `doctor-plugin-fatal-stop` with the same plugin, cause and fixes.

5. **An optional plugin fails at boot** (the same config with `bgp-bmp no;`). After: `Ze running.` is reached, and the log holds: `ze started without plugin bgp-bmp, which failed to start at stage 2 (configure): <cause>. Its value under plugin > mandatory is no, so ze runs without it. Correct the failure, then run: ze request plugin restart bgp-bmp`. `ze show doctor` reports `doctor-plugin-stopped` for `bgp-bmp` with the same cause and command.

6. **A family auto-loaded plugin fails at boot.** Before: ze ran on without it. After: it is judged like any plugin, so with its default `yes` ze does not start.

7. **A reload starts a plugin that fails.** Value `yes`, before and after: the reload is refused and ze keeps its running config; after, the answer adds `<name> is mandatory` and the `no` line as the second fix, and a plugin declaring `fatal` no longer stops the daemon here. Value `no`, after: the reload is accepted without the plugin, reported as in example 5.

9. **`nosuch no;` is committed.** After: refused: `plugin > mandatory names nosuch, which is no plugin of this ze and no endpoint this configuration writes. Run: ze show plugin list`.

10. **A plugin only an optional dependency loads fails at boot** (connected under a BGP config). Before (2026-11-28): left out with nothing written. After: its default is `yes`, so ze does not start; with `connected no;` written it is left out as before.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep `FatalOnConfigError` and the `fatal` startup arm, and let the value override them | Two deciders for one question: a plugin set to `no` that declares `fatal` would still stop ze. The ruling says only the operator makes a plugin optional, and no-layering forbids keeping both |
| Each plugin's YANG module augments one leaf under `plugin > mandatory` | A plugin with no config module would need one, an external plugin would need YANG for a single leaf, and the default would be declared twice (YANG and registration). The free-form container derives the names from the registry, the declaration that already exists |
| Keep the 2026-11-28 optional-only split beside the value | A second rule for which plugins may be left out, read from the dependency graph instead of the config. The ruling replaces it with the explicit value ("much simpler explicit") |
| Report a left-out plugin under `doctor-plugin-startup-phase-failed` | The stop record already reports it under `doctor-plugin-stopped`, with the restart command and the health row; a second code for the same fault is two rows for one fault |
| A list `plugin { optional [ a b ]; }` | Not the form ruled, and it cannot show a default a plugin declares as `no` |
| The config loader reads and validates the section | Config code would name a plugin section and learn the plugin set. The plugin server already reads the tree for the endpoints and config already offers a registered tree validator |
| Leave every plugin that fails at start out, so ze always starts (the 2026-11-26 row of `core-design.md` kept whole, and the main session's recommendation before the ruling) | Rejected by the ruling of 2026-11-29: requirement 8 stops ze for a `yes` plugin that fails at start. In Thomas's words (voice-transcribed): "What would happen to a router where the firewall plugin do not start - hacked!" and "interface and firewall must always run. The routing also." A router that comes up forwarding without its firewall or its BGP filters is exposed while it looks healthy |

### Documents departed from

- `docs/architecture/api/process-protocol.md`, Design decisions, the row of 2026-11-28. After this work the row reads: at start, a plugin whose value under `plugin > mandatory` is `yes` stops ze when it fails and refuses a reload; one whose value is `no` is left out and reported under `doctor-plugin-stopped`; the value is the registration's default unless the operator wrote one. Source: the ruling of 2026-11-29. "Tier-Ordered Startup" is rewritten to match.
- `docs/architecture/core-design.md`, Design decisions, the row of 2026-11-26 ("Ze always starts"). After this work it is narrowed, not removed: a service left down while its plugin starts is still never a reason to stop ze, and a reload whose config cannot be served is still refused; a plugin that fails its start follows its `mandatory` value, which can stop the start (`yes`) or let a reload go on without it (`no`). The alternative is to keep the row whole and leave out every plugin that fails at start, so ze always starts; the ruling of 2026-11-29 rejected it (requirement 8; "What would happen to a router where the firewall plugin do not start - hacked!"). Whether a stopped start still leaves the CLI and SSH up is C-11.
- `docs/architecture/api/process-protocol.md`, "5-Stage Startup Protocol". Before: a Stage 2 refusal stops ze when the registration carries `FatalOnConfigError`, and a failure to deliver the configuration never stops ze; the failure policy applies "when the plugin fails a startup stage after it has declared"; a `fatal` plugin that does not reach running stops ze in every startup phase, and on reload one whose connection had ended "stops the daemon"; "`fatal` is open to any plugin ... Configuring a plugin is accepting its terms" (owner directive, 2026-09-06). After: a refusal and a delivery failure both stop the plugin, and its value decides what ze does (AC-3, AC-4, AC-6, AC-7); the policy applies when the process ends; the directive stands for a crash while running and gains the note that, for a failure at start, the ruling of 2026-11-29 (requirements 9 and 10) supersedes it: the operator's `no` lets ze start without a plugin that declares `fatal` (AC-12). Example: `bgp-adj-rib-in`, which declares `fatal`, written `bgp-adj-rib-in no;`, refuses its config at boot; before, ze stops; after, ze starts without it under `doctor-plugin-stopped`. Two sentences of its subsections go the same way. "Filter Insertion", before: "A declaration refused on its own (an unknown field, `raw` as a set) holds no loaded chain, and the plugin's failure policy decides what ze does"; after: the plugin's value decides, so with nothing written a plugin whose Stage 1 declaration is refused for an unknown field refuses the boot, and with `<name> no;` written ze starts without it under `doctor-plugin-stopped`; a reference in a loaded chain the declaration refuses still fails the boot whatever the value. "Shutdown", before: "ordinary startup and runtime failures keep their declared failure policy"; after: ordinary startup failures follow the value, runtime failures keep the declared policy, and the replacement startup of a removal recovery still fails as a retryable recovery error.
- `docs/architecture/api/process-protocol.md`, "Tier-Ordered Startup", "A reload and a compensation keep every plugin required". Before: a reload or a compensation that starts a plugin which fails is refused or fails, whatever the plugin. After: only a `yes` plugin is kept required. A reload goes on without a `no` plugin that fails by itself (AC-7), and a compensation leaves such a plugin out and reports it under `doctor-plugin-stopped` while it restores the rest (AC-33); a `yes` plugin that fails there still refuses the reload, or fails the compensation, which keeps its inverse transaction and blocks new reloads until a retry succeeds. Example: a refused reload's compensation starts again an owner plugin the reload removed, written `<name> no;`, and it refuses its config; before, the compensation fails and new reloads are blocked (`compensateReload` returns the start's error); after, the compensation succeeds and `ze show doctor` reports the plugin with `ze request plugin restart <name>`.
- `docs/guide/graceful-restart.md`, "What Ze Advertises", and `docs/architecture/wire/capabilities.md`, section 9c: two pages that state an outcome `FatalOnConfigError` gave. Before: a GR family refusal runs "at startup rather than leaving the daemon running without Graceful Restart"; the llnh refusal runs "at startup, where the refusal stops ze". After: both hold while the plugin's value is `yes`, its default; with `bgp-gr no;` (or `bgp-llnh no;`) written, the same refusal at startup leaves ze running without the plugin, so without Graceful Restart (or without the Link-Local Next Hop capability), and `ze doctor` reports it under `doctor-plugin-stopped`.
- `docs/architecture/api/architecture.md`, "Plugin Auto-Loading", `docs/plugin-development/protocol.md`, "Stage 2: Config", and `docs/functional-tests.md`, the `optionalboot` paragraph: the same old rules restated. Before: "One field decides what a rejected configuration does to startup: `FatalOnConfigError` ..."; "ze itself stops when your registration carries `FatalOnConfigError`"; a config writing only `fake-optional-owner { }` starts ze without the provider. After: the `mandatory` value decides; a plugin author is told that a refusal stops the plugin, and that ze does not start, or refuses the reload, while its value is `yes`; the `optionalboot` config writing only the owner's section exits 1, and with `fake-optional-provider no;` written ze starts and reports the provider.
- `ai/doors/plugin-infra.md`, Traps, "One plugin failure stops the startup tier, by owner ruling". After this work: a `yes` plugin's failure stops the start; a `no` plugin handshakes apart and is left out; the sentence "Do not widen it to a plugin the config names" is removed.
- `plan/learned/DESIGN-HISTORY.md`, row 996, "ANY plugin failure aborts the whole startup tier, and that is CORRECT". Its Why says "Fail-closed is the only safe reading, so DO NOT propose making a config-rejection failure survivable" and "A written block, a hard dependency, a `fatal` failure policy and every reload stay fail-closed". This design makes a config rejection survivable for a plugin the operator set to `no`, and a reload goes on without such a plugin. Before, the case that raised the row: one unsupported GRE tunnel in an `interface` stanza fails the `interface` plugin's configure, aborts the tier and takes every `bgp-*` plugin down; ze does not start. After, with nothing written: the same, because `interface` defaults to `yes`. After, with `interface no;` written: `interface` handshakes apart, so the `bgp-*` plugins are not aborted; ze starts without it and reports it under `doctor-plugin-stopped`, and `ze doctor` warns that an essential plugin is set to `no` (child 3). The alternative, keeping the row whole with no `no` value, is the 2026-08-11 ruling the ruling of 2026-11-29 replaced: requirement 9, "If a user set the value as no in that section for a plugin it is allowed to failed at start, otherwise it is not". A dated note is appended to the row: since 2026-11-29 the rule holds for a plugin whose value is `yes`, and the 2026-11-28 exception is replaced by the value.
- `docs/architecture/plugin/plugin-relationships.md`, "Startup Tiers". Before: when the config writes neither a `connected { }` nor an `interface { }` block and either plugin fails to start at boot, ze starts without it, and "A written block keeps its owner's failure fatal to the start." After: either plugin's `mandatory` value decides, written block or not; with the default `yes` ze does not start, and with `connected no;` written ze starts without it under `doctor-plugin-stopped`.
- `docs/architecture/hub-architecture.md`, "Stage 1: Declaration Messages", the paragraph "Failure policy (Stage 1)". Before: the declared policy "is what makes a plugin phase able to STOP the daemon", and every other startup failure leaves the daemon running without the plugin. After: the policy says what a crash of the running plugin does; a failure at start follows the `mandatory` value, and only the respawn disagreement still stops ze at start through the policy.
- `docs/architecture/config/transaction-protocol.md`, "Broken Plugin Recovery". Before: "Merely receiving a candidate does not grant recovery's fatal-startup exemption." Before, also: on reload "A `fatal` plugin that crashed or refused during the same reload still stops the daemon, including one that died while it waited at the barrier", and at boot "there a `fatal` plugin that did not reach running stops ze, including one a sibling aborted at the barrier". After: the exemption sentence goes with the fatal startup arm it exempts from. On reload a `yes` plugin that crashed or refused refuses the reload and ze keeps running, `fatal` or not (AC-6), and a `no` one is left out (AC-7). At boot a `yes` plugin that did not reach running, a sibling's abort included, refuses the boot (AC-3), and a `no` one is left out. A failed recovery on a running daemon is stated as C-10 decides (AC-31): under (a) the plugin stays stopped and ze keeps running, as the exemption gives today; under (b) a `yes` plugin stops ze as at boot; under (c) its declared failure policy decides, as for a crash. The section's "A handshake that context ended, through the reload's budget, a shutdown or a request client going away, is the reload's refusal rather than the plugin's failure" is kept and gains that it holds whatever the value: before, a `fatal` plugin ended that way did not stop the daemon; after, a `no` plugin ended that way refuses the reload as a `yes` one does, with no stop recorded (AC-7). Example: a reload over its budget while `bgp-bmp`, written `bgp-bmp no;`, is still in its Stage 2; before and after, the reload is refused and ze keeps its running config, and after no `doctor-plugin-stopped` row names `bgp-bmp`.

### Choices for Thomas

C-1 and C-2 of the design of commit 7114ff7df0 are answered by the ruling and
recorded under Key Design Decisions. C-4 is answered in child 2, and C-6 is
child 3's.

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-3 | A plugin that declares the `fatal` failure policy and is set to `no` crashes while it runs. Example: the operator of a route server writes `bgp-adj-rib-in no;` (the one plugin of the tree that declares `fatal`); it starts, and an hour later its process ends | (a) recommended: unchanged, its declared policy stops ze, because the ruling speaks of a failure at start and the plugin still answers for its own crash; (b) `no` also covers the crash, so ze keeps running without `bgp-adj-rib-in` and reports it under `doctor-plugin-stopped` | |
| C-5 | The cases of the ruling of 2026-11-26, where the plugin starts and what it serves cannot be served. Example: `web` names a certificate that does not exist; one looking-glass `server` entry has no certificate to present; a feature that programs only the Linux kernel is configured on a VPP data plane | (a) recommended: unchanged, the service, the entry or the feature stays down, ze starts and `ze doctor` reports it with its fix, whatever the plugin's `mandatory` value: its plugin did start, so the value is not asked, and the operator needs the box up to correct a certificate; (b) they follow the value of their plugin, so with the default `yes` a web certificate that does not resolve stops ze from starting. Under (b) two rows of 2026-11-26 turn from `agrees` to `departs` and are presented as departures: `docs/architecture/pki/tls-listeners.md`, "A certificate that cannot be presented never stops ze from starting", and `docs/architecture/core-design.md`, the VPP row "is superseded for the start: ze starts, that feature stays off" | |
| C-10 | A running plugin whose value is `yes` reports `broken`; ze restarts it once ("Broken Plugin Recovery"), and the restart fails at start. Today the recovery is exempt from the fatal startup arm (`stopDaemonOnStartupFailure`, `scope.recovering`), so ze keeps running whatever the policy; with that arm deleted the ruling does not say what follows, and AC-13 says the value is not read once a plugin has started. Example: the firewall of a running router, nothing written for it, reports `broken` after its nft ruleset was refused, and its restart refuses the same ruleset at Stage 2 | (a) recommended: the value is not asked, ze keeps running, and the plugin stays stopped under `doctor-plugin-stopped` with `ze request plugin restart firewall`, as today: the router is already in service and carrying traffic, the ruling speaks of a start at boot and on reload, and stopping a forwarding router over a restart that failed turns one failed plugin into an outage the engineer must reach the box to end; (b) the value is asked as at boot: the firewall's `yes` stops ze with the message and last-stop record of AC-3, because a router running without its firewall is the exposure the ruling names ("hacked!"); (c) the failure is the running plugin's, so its declared failure policy decides as for a crash (AC-13, C-3): `fatal` stops ze, `restart` and `ignore` leave it stopped | |
| C-11 | What "does not start in service" (ruling requirement 1, the boot bullet of `ai/META-DECISIONS.md`) means when a `yes` plugin fails at boot. Example: on an appliance managed over SSH, the firewall plugin fails at boot because the config names an nft feature the kernel lacks | (a) recommended, the current AC-3: `ze start` exits 1, and the engineer reads the cause from the console, from `ze doctor` with no daemon (`doctor-plugin-fatal-stop`), or from the log, because a ze that is up brings its CLI and SSH listeners up on interfaces the failed firewall would have filtered, which is the exposure his "hacked!" names, and when the failed plugin is `interface` no management address comes up anyway; (b) ze runs with the management plane only, so the engineer can reach the box to fix it. The CLI and the SSH server are not plugins: the hub starts them itself (`cmd/ze/hub/service_ssh.go`, `zessh.NewServer`). What they need from plugins is an address to listen on and the filter in front of it, which four registrations provide today (read on 2026-11-30): `interface` (`internal/component/iface/register.go`, "OS network interface monitoring and management", which brings up the addresses the SSH listener binds), its hard dependency `sysctl` (same registration's `Dependencies`), `iface-dhcp` (`internal/plugins/iface/dhcp/register.go`, the DHCP client, hard-depending on `interface`) when the config takes an address by DHCP, and `firewall` (`internal/component/firewall/register.go`), so the listeners are filtered as the config writes. Under (b) ze starts those four as at boot, starts no other plugin, logs and reports under `ze show doctor` the failed plugin and both fixes, and brings ze into service when the corrected config is committed; each of the four declares in its own registration that it is a management-plane plugin, one more registration field beside child 4's, so no central list names them. When the failed `yes` plugin is one of the four, the management plane cannot be served as written, and ze exits 1 as under (a). Example under (b): on the same appliance `bgp` refuses its config at boot, nothing written; `interface`, `sysctl` and `firewall` run, the engineer logs in over SSH on the management address the firewall filters, reads `ze show doctor`, corrects the `bgp` block and commits, and ze starts every other plugin and is in service. The firewall example above exits 1 under both options. (b) changes AC-3 to its (b) text | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the section parses and the value reaches the plugin server, resolved from the written entry and from the declarations child 4 landed.
   - Tests: `TestMandatoryValueWrittenBeatsDeclared`, `TestValidateRefusesUnknownMandatoryName`, `TestValidateRefusesMandatoryValue`
   - Verify: the value is resolved and nothing reads it yet.
2. **Phase: Delete the three deciders** -- the reader of `FatalOnConfigError` (`configRefusalIsFatal`), the fatal startup arm and the optional-only split are removed, with their tests converted through the test judge.
   - Tests: the table "Tests whose expectation the ruling changes"
   - Verify: the package compiles with no decider left; start failures are red until phase 3.
3. **Phase: The value decides** -- boot phases and reload ask the value; the messages, the stop record and the last-stop entry carry the plugin, the stage, the cause and the fixes; `doctor-plugin-startup-phase-failed` is deleted.
   - Tests: the `TestMandatory...` unit tests, `mandatory-plugin-fails-boot-refused`, `bmp-locrib-external-refuses`, the two reload tests
   - Verify: AC-3 to AC-8, AC-12, AC-13.
4. **Phase: Pages** -- every page of AC-14, each in the phase that makes it wrong; this phase checks none is left.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| One decider | No code path reads a failure policy, a registration flag or the dependency graph to decide a start failure |
| No central list | No file outside a plugin's own package names that plugin to give it a default |
| Both transports | The value of a plugin run external is resolved from its Stage 1 declaration exactly as a compiled-in plugin's is from its registration |
| Refuse by default | An undeclared, unknown or unreadable value reads as `yes` |
| Operator errors and doctor codes | Each of the two problem classes names its code, its cause and its fix on every route, with and without a daemon |
| Siblings | Boot, reload and compensation ask the value through one function (AC-33 for the compensation); a recovery does what C-10 picks (AC-31), and under (b) asks it through the same function; a handshake the reload's own context ended is the reload's refusal on every path, whatever the value (AC-7) |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Nothing reads `FatalOnConfigError` | a search of `internal/`, `pkg/` and `cmd/` for `configRefusalIsFatal` and for a call of `IsFatalOnConfigError` finds nothing (the field itself goes in child 5) |
| The optional-only split is gone | a search for `optionalOnlyStartups` and `requiredClosure` finds nothing |
| `doctor-plugin-startup-phase-failed` is gone | a search of the tree for the code finds only history under `plan/` |
| The functional tests | the Functional Tests table, run by the main thread |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail-open default | Any path on which an unreadable or absent value lets ze start without a plugin |
| External declaration | An external program declaring `no` for itself lowers only its own entry, never another plugin's |
| Authorization | Writing the section needs the same config-write right as any other section; no command changes a value outside a commit |
| Error text | The plugin's cause is printed as evidence and never interpreted |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| A converted test's new expectation is refused by the test judge | The refusal stands: fix the code |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The skeleton's two defects were closed in passing by the 2026-11-28 work, and what stayed open was the absence of one rule. A spec left as a skeleton is re-traced at the producer before it is designed.
- Naming `internal/component/plugin` and `internal/component/config` as subsystems derived 220 pages, most of them untouched. The design was split by ruling requirement on 2026-11-30, and this child names the packages it changes; it leaves `internal/component/config` alone by reading and validating the section from the plugin server.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `failed-start-reads-as-absent` | 2026-11-10 | A non-fatal plugin that fails startup is removed, so `show doctor` is clean |
| `one-failure-skips-independent-startup-work` | 2026-11-10 | A failed explicit-plugin phase skips phases 3 to 5 and ze runs half-started |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The value replaces `FatalOnConfigError`, the fatal startup arm and the optional-only split | Layer the value over them | One question, one decider; the ruling gives the operator the only override |
| `rpc.FailureFatal` stays for a crash while running | Delete the policy value | The ruling covers the start; a crash is another question the plugin still answers (C-3) |
| The key is the plugin (its registration), or the endpoint name of an external program | Key by endpoint name always | The ruling says each plugin registers its own name; an external program has no other name |
| A free-form container validated against the registry | One YANG leaf per plugin | No second declaration of the plugin set |
| Existing codes `doctor-plugin-stopped` and `doctor-plugin-fatal-stop` report the two outcomes | The unproduced `doctor-plugin-startup-phase-failed` | One fault, one row; both producers exist |
| Answered, the former choice C-1: `connected` (and `interface`), loaded under a BGP config by an optional dependency, stops ze when it fails at boot, and the operator writes `connected no;` to start without it | `connected` declares `no` as its own default | Requirement 7 of the ruling: "Every plugin Ze has today declares `yes`" (his words: "all our current plugin are yes, but a plugin could say no"), and requirement 8 stops ze for a `yes` plugin. The 2026-11-28 outcome is reached by the line the boot refusal prints |
| Answered, the former choice C-2: a reload that starts a `no` plugin which fails is accepted without it | Every reload stays refused when a plugin it starts fails | Requirement 9 of the ruling (a `no` plugin that fails at start is left out), applied to the start a reload performs; the reload refusal of requirement 8 covers only `yes` |

## Known Limitations

- The value does not decide what a crash of a running plugin does; choice C-3 can widen it.
- One entry covers every endpoint that runs the same compiled plugin.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] Template format followed: tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row

### Goal Gates (MUST pass)
- [ ] Design judged by `ze-design-judge`, then approved by Thomas
- [ ] AC-2 to AC-9, AC-12 to AC-14, AC-31 and AC-33 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/plugin/server/` and the same for each package changed under the Subsystems, then `./le test functional plugin` and `./le test functional reload` for the tests of the TDD plan
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove` of this spec's path
