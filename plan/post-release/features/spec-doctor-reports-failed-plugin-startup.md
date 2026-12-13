# Spec: doctor-reports-failed-plugin-startup

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P3 |
| Subsystem | daemon |
| Release reason | A router must not come up in service without a plugin it cannot run safely without, and must come up when a plugin the operator declared optional fails. Today which of the two happens depends on the boot phase the plugin starts in, on two registration flags and on how the plugin was loaded, and the operator can change none of it. |
| RFC gaps | - |
| Depends | - |
| Phase | Umbrella of the set, split on 2026-11-30 by ruling requirement into five children (`## Children`), each at design status with its own `## Subsystems changed` and `## Design documents`. This file changes no code, so it names no subsystem and its derivation owes only `ai/doors/system.md`. Its acceptance criteria, tests, findings and choices are those of the design of commit 7114ff7df0, routed by id to the children; its `## Design documents` rows for the former wide subsystems stay as history until that routing is rewritten into this file |
| Handoff | - |
| Updated | 2026-12-13 |

## Task

Implement the owner ruling `plan/records/ruling-essential-services-hold-boot.md`
(2026-11-29, requirements 7 to 12): one value per plugin, written by the
operator in a new config section `plugin { mandatory { <plugin-name> yes|no; } }`,
decides whether that plugin's failure at start holds the boot.

1. Every plugin registers its own name in that section with the default it
   declares in its own registration. Every plugin Ze has today declares `yes`.
   No central list names plugins.
2. The registered entries are implied: `show config` hides them, and
   `show config | implied` shows them marked as implied, with what implies them.
3. A plugin whose value is `yes` that fails at start stops ze from starting in
   service. The same failure on a reload refuses the reload.
4. Only the operator makes a plugin optional, by writing `no`. A plugin whose
   value is `no` that fails at start is left out: ze starts, and the log and
   `ze doctor` report it with its cause and its fix.
5. The operator may write `no` for any plugin, the firewall included, and the
   commit is accepted. While a plugin of an essential service (interfaces,
   firewall, FIB, RIB, the IGPs, BGP, static routes, every BGP filter plugin)
   is set to `no`, `ze doctor` warns. Each such plugin declares in its own
   registration that it is warned about.

This spec was opened for two defects, and the ruling answers the choice both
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

### Boot and recovery

Follow [the current startup ruling](../../records/ruling-essential-services-hold-boot.md#startup-order-2026-12-13)
and [the hub startup order](../../../docs/architecture/hub-architecture.md#management-before-routing).
Child 4 owns the management declarations. [Child 1](spec-doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot.md#management-before-routing)
owns the management hold, recovery and routing launch sequence. Its AC-3
and AC-36 supersede the original blanket exit behavior of `7114ff7df0`.

1. Bring up management networking. Start configured SSH with its own
   admission checks, independently of BGP and pending VPP programming.
2. Launch eligible routing protocols by ascending configured `rib distance`,
   the first immediately and subsequent starts one second apart. Independent
   handshakes may overlap.
3. If a required non-management plugin fails, stop ordinary service, keep
   management available and report the cause. A corrective commit resumes
   startup without rebinding SSH. A missing external schema still requires
   a restart under child 1 AC-8. Exit 1 if required management fails.

## Children

| # | Spec | What it holds | Depends | Status |
|---|------|---------------|---------|--------|
| 1 | `plan/post-release/features/spec-doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot.md` | AC-2 to AC-9, AC-12 to AC-14, AC-31, AC-33, AC-34 and AC-36: the `plugin { mandatory }` section, its validation and the resolver of one value per process; the value decides every start failure at boot and on reload; `configRefusalIsFatal`, the fatal startup arm and the optional-only split are deleted | child 4 | design |
| 2 | `plan/post-release/features/spec-doctor-reports-failed-plugin-startup-2-mandatory-implied-display.md` | AC-1, AC-17, AC-25 to AC-30 (choice C-4 answered as every registered plugin): `\| implied` lists the entry of every registered plugin and of every written external endpoint | child 1 | design |
| 3 | `plan/post-release/features/spec-doctor-reports-failed-plugin-startup-3-essential-service-warning.md` | AC-10, AC-11, AC-18, AC-19: the per-plugin essential-service declarations and the `doctor-plugin-essential-not-mandatory` warning | children 4 and 1 | design |
| 4 | `plan/post-release/features/spec-doctor-reports-failed-plugin-startup-4-mandatory-declaration.md` | AC-15, AC-20 to AC-24, AC-32 and AC-35: the registration fields and the two Stage 1 fields (`mandatory`, `essential-service`), the refusal of an unknown word at `rpc.DecodeDeclaration`, the comparison in `./le plugin declarations check`, `docs/plugin-development/protocol.md` | - | design |
| 5 | `plan/post-release/features/spec-doctor-reports-failed-plugin-startup-5-fatal-on-config-error-removed.md` | AC-16: `FatalOnConfigError`, its lookup and its six settings are deleted | child 1 | design |

The ids continue across the set, so a citation of one finds a single
criterion. Child 4 runs first; children 1, 2, 3 and 5 wait on it through
child 1, and child 3 on both. This umbrella holds no code: its acceptance
criteria, tests, findings and choices below are those of the design of commit
7114ff7df0, each now owned by the child this table names.

## Required Reading

### Architecture Docs
- [ ] `plan/records/ruling-essential-services-hold-boot.md` - the ruling this spec implements
  → Decision: requirements 7 to 12 decide; requirement 3 (what the plugin is decides) is replaced by 10 (the value decides); requirements 1, 4, 5 name the services whose plugins are warned about.
- [ ] `plan/records/ruling-optional-plugin-boot-failure.md` - the 2026-11-28 boot exception
  → Constraint: its requirement 1 (a plugin only an optional dependency loads is dropped at boot) and requirement 3 (a `fatal` policy stops ze) are both replaced by the value; see Design documents.
- [ ] `plan/records/ruling-ze-always-starts.md` - the 2026-11-26 ruling
  → Constraint: its cases are a service left down while its plugin starts (a web certificate, one looking-glass entry, a kernel-only feature on VPP). None is a plugin failing its start, so they are untouched; see C-5.
- [ ] `ai/doors/system.md`, `ai/doors/plugin-infra.md`, `ai/doors/config-yang.md`, `ai/doors/core.md`, `ai/doors/bgp-plugins.md`, `ai/doors/bgp-engine.md`, `ai/doors/forwarding.md`, `ai/doors/routing-protocols.md`, `ai/doors/system-plugins.md`, `ai/doors/appliance.md`
  → Constraint: a compiled-in and an external plugin differ only in how they reach the bus, so the default and the warned-about declaration travel in the Stage 1 declaration as well as in `registry.Registration`.
  → Constraint: the engine never enumerates plugins; the section's names come from the registry and from the written endpoints, never from a list.
  → Constraint: `ze config validate` never calls a live `OnConfigVerify`, and a `ze:validate` runs only on walked sections, so the section's validation must be one the offline walk reaches.
- [ ] `ai/META-DECISIONS-SITUATIONAL.md`, "CLI, config, and daemon surfaces"
  → Constraint: nothing Ze does on an operator's behalf is hidden; one display option shows every implied item marked as implied with what implies it. `ze doctor` reports every problem with its cause and the command that fixes it, on the local and the daemon route.
- [ ] `docs/architecture/config/syntax.md` - "Registered defaults run with nothing written"
  → Decision: implied text is printed under `# implied by: registration of <name>` comments, in syntax that commits when pasted back (`test/plugin/bus-implied-round-trip.ci`). The mandatory entries follow the same form.
- [ ] `docs/guide/plugins.md`, "When a Plugin Fails"
  → Constraint: the page says "The plugin decides, not the configuration" and that `fatal` stops ze. For a failure at start that is reversed; for a crash while running it stands (choice C-3).

**Key insights:**
- Three mechanisms decide a start failure today: the boot phase (config-path and explicit refuse the boot, family runs on), `FatalOnConfigError` with `rpc.FailureFatal`, and the optional-only split of 2026-11-28. The value replaces all three.
- The machinery that leaves a plugin out and reports it already exists (`dropOptionalStartup`, the stop record, `doctor-plugin-stopped`, `holdDownOnReject`). The design changes who is eligible for it, from "only an optional edge loads it" to "its value is `no`".
- The machinery that refuses a boot and reports it after the exit already exists (`recordStartupFailure`, the last-stop record `LastStopBootRefused`, the local doctor check). The design makes every phase use it and names the plugin and the config line in it.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/plugin/server/startup.go` - `runPluginStartup` records a startup failure when the config-path phase or the explicit phase fails, and none when the family phase fails ("ze runs on"). `runPluginPhaseWithin` rolls a failed process back, records `StopHandshakeFailed`, then calls `stopDaemonOnStartupFailure` and `refuseStartupOnLoadedChain`. `deliverConfigRPCWithCoordinator` records a startup failure when `configRefusalIsFatal` holds. `recordStartupFailure` keeps the first refusal; `WaitForStartupComplete` answers it and `cmd/ze/hub` exits on it.
- [ ] `internal/component/plugin/server/failure_policy.go` - `pluginFailurePolicy` reads the plugin's declared `rpc.FailurePolicy` (`restart`, `ignore`, `fatal`; nothing reads as `ignore`). `applyFailurePolicy` acts on a generation that ended while running. `stopDaemonOnStartupFailure` stops ze for a respawn disagreement and for a `fatal` plugin that did not reach running, except under a reload when the handshake ended outside the plugin. `stopDaemonForPlugin` writes the last-stop record and exits 1.
- [ ] `internal/component/plugin/server/startup_optional.go` - `optionalOnlyStartups` answers, at boot only, the plugins only an optional dependency edge loads (`requiredRoots`, `requiredClosure`). They handshake alone after their tier; `dropOptionalStartup` leaves a failed one out, records it stopped and remembers it in `optionalLeftOut`; `reportOptionalStartupsLeftOut` logs "ze started without plugin" once the boot succeeded. `holdDownOnReject` and `restoreHeldDown` hold such a plugin down again when a reload that started it is refused.
- [ ] `internal/component/plugin/server/startup_removal.go` - `rollbackStartupProcess` and `stopRemovedProcess` take a failed process out of the manager.
- [ ] `internal/component/plugin/server/last_stop.go` - `settleLastStop` writes a `LastStopBootRefused` entry holding the startup error text, with a plugin name only for a missing dependency; `LastStopReason.Code` reports it under `doctor-plugin-fatal-stop`.
- [ ] `internal/component/plugin/doctor/check_lifecycle_local.go` - `checkPluginFatalStop` reads the last-stop record, so `ze doctor` names a stop when no daemon runs; `fatalStopRow` gives a log search as the fix.
- [ ] `internal/component/plugin/server/server.go` - `DoctorCheckPlugins` walks the running processes' own declared checks.
- [ ] `internal/component/plugin/registry/registry.go` - `Registration.FatalOnConfigError` and `IsFatalOnConfigError`. Six registrations set it: `bgp`, `bgp-gr`, `bgp-llnh`, `bgp-rpki`, `bgp-rs`, `filter_modify` (a search of `internal/` for the field).
- [ ] `pkg/plugin/rpc/enums.go`, `pkg/plugin/rpc/types.go` - `FailurePolicy` and its wire field `failure-policy` in `DeclareRegistrationInput`. `adj_rib_in` declares `fatal`; `exabgp`, `container`, `irr`, `firewall/plugins/domain`, `firewall/plugins/irr` declare `restart`.
- [ ] `internal/component/config/implied.go` - `ImpliedReport` holds endpoints, participants and filters, filled by registered providers (`RegisterImpliedBusProvider`, `RegisterImpliedFilterProvider`); `BuildImpliedReport` sorts it.
- [ ] `internal/component/plugin/yang/ze-plugin-conf.yang` - holds `container bus`; its revision of 2026-11-24 removed `container plugin`. No `plugin` section exists.
- [ ] `internal/component/config/yang/modules/ze-extensions.yang` - `ze:allow-unknown-fields`: a container that accepts arbitrary `key value;` pairs stored as strings, used by `environment > log`.
- [ ] `internal/core/diagnostic/codes_plugin_infra.go` - `doctor-plugin-stopped` ("its startup handshake failed" is one of its causes) and `doctor-plugin-startup-phase-failed`, which is registered with metadata and has no producer (a search of `internal/` and `cmd/` finds only its definition and one `RelatedCodes` mention).

`test/plugin/bmp-locrib-external-refuses.ci` was read too: a written external
`bgp-bmp` endpoint refuses its config at Stage 2, and the test expects
`Ze running.`, a working SSH command and no `bgp-bmp` in the subsystem list.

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
| Config-refusal flag | `registry.Registration.FatalOnConfigError`, `registry.IsFatalOnConfigError`, `configRefusalIsFatal` (`startup.go`) | Makes a compiled-in plugin's Stage 2 refusal stop ze | Replaces: the value decides every start failure, refusal or not. The field, the lookup, the function and the six settings are deleted first (no-layering) |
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
| Implied report | `config.BuildImpliedReport`, `ImpliedReport`, `RegisterImpliedBusProvider`, `provideImpliedBus` (`plugin/server/register_implied.go`), the renderers of `implied_render.go` | Shows implied endpoints, bus rules and filters under `# implied by:` | Extends: a fourth list, the mandatory entries, filled by a provider the plugin server registers |
| Why a plugin is loaded | `AutoLoadReason`, `recordImpliedEndpointReasons`, `AutoLoadReasonFor` | Records what loads each plugin the config starts | Retain reasons for loaded plugins. Child 2 enumerates the registry for mandatory defaults, including inactive plugins. |
| The entry's name | `startupRegistrationNameFor`, `plugin.PluginConfig.CompiledIdentity` | Answers the compiled registration a process runs, or its endpoint name for an external program | Extends: that answer is the key an entry applies to |
| Free-form `key value;` container | `ze:allow-unknown-fields` (`ze-extensions.yang`), used by `environment > log` | Accepts names no schema leaf lists | Extends: `plugin > mandatory` uses it, so no schema node is written per plugin |
| Stage 1 declaration | `rpc.DeclareRegistrationInput` (`failure-policy`), `registrationFromRPC`, the early declaration read (`early_stage1.go`), query mode (`plugin/declarations.go`) | Carries what an external plugin declares, read before the config is parsed | Extends: two optional fields carry the default and the warned-about service |
| Config-phase doctor check | `registry.DoctorCheckDef` (door `bgp-plugins.md`, "A doctor check takes one route") | A check over the config tree runs in whichever process answers | Extends: the essential-service warning is one such check, owned by the plugin infrastructure |
| The old `plugin` section | `ze-plugin-conf.yang`, revision 2026-11-24, commit 34f8c2b490 | Removed in favour of `bus` | Does not apply: nothing of it remains; `plugin { mandatory }` is a new container in the same module |

## Design documents

The rows marked "untouched" stand against a decision this design neither
reads nor changes: the page is derived because a directory of
`## Subsystems changed` holds a file that names it.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | Each plugin declares its default and its warned-about service in its own registration; the section's names come from the registry |
| `ai/doors/plugin-infra.md` | Traps | `internal/component/plugin`; this spec changes the door | "One plugin failure stops the startup tier, by owner ruling." | departs | The trap is rewritten: a `yes` failure holds service under AC-3, a `no` plugin's does not; "Do not widen it to a plugin the config names" goes |
| `ai/doors/config-yang.md` | Traps | `internal/component/config` | "never calls a live `OnConfigVerify`" | agrees | The section's names and values are validated on the offline walk, and a test runs it through `ze config validate` |
| `ai/doors/core.md` | Boundaries | `internal/core/diagnostic` | "A registry holds value types and is the only list." | agrees | The code table loses one code and gains none; the new code is registered by the package that owns its check |
| `ai/doors/bgp-engine.md` | Boundaries | `internal/component/bgp/plugin` | "Never name a plugin package from the reactor." | agrees | BGP's registration gains a declaration; the reactor is untouched |
| `ai/doors/bgp-plugins.md` | Boundaries | `internal/component/bgp/plugins` | "A doctor check takes one route, never both." | agrees | The essential-service warning is one config-phase check; no plugin declares a runtime twin |
| `ai/doors/forwarding.md` | Boundaries | `internal/component/iface`, `firewall`, `sysrib`, `internal/plugins/fib` | "Never add a list of FIB plugin names anywhere." | agrees | Each FIB writer declares its own essential service; nothing lists them |
| `ai/doors/routing-protocols.md` | Where it sits | `internal/plugins/ospf`, `internal/plugins/isis` | "Each protocol is an edge plugin that owns its whole engine" | agrees | Each IGP's own registration carries its declaration |
| `ai/doors/system-plugins.md` | Boundaries | `internal/plugins/static` | "A plugin owns its whole surface." | agrees | The static plugin's declaration lives in its folder |
| `ai/doors/appliance.md` | Where it sits | `internal/component/config` (its `system` package) | "On the device, the daemon is ordinary `ze`." | agrees | The appliance boots the same daemon and follows the same value; nothing appliance-specific is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin` | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails, and ze starts without it under `doctor-plugin-stopped`; a written block, a hard dependency, a `fatal` policy and every reload stay fail-closed" | departs | The ruling of 2026-11-29 replaces it: the value decides, for every plugin and on reload |
| `docs/architecture/api/process-protocol.md` | Design decisions | same page | "Every engine operation names the message it carries" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | same page | "never drops events on queue overflow" | agrees | Event delivery is untouched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/plugin` | "starts each declared external program in query mode" | agrees | The default of an external plugin is read from the same declaration, in query mode offline |
| `docs/architecture/core-design.md` | Design decisions | child 1 and child 4 | "Each plugin registers its own implied entry" | agrees | Child 4 owns the declaration. Child 2 displays every registered default. |
| `docs/architecture/core-design.md` | Design decisions | child 1 and child 4 | "When a plugin whose `mandatory` value is `yes` fails at boot" | agrees | Child 1 AC-3 keeps management available unless a required management component fails. |
| `docs/architecture/hub-architecture.md` | Design decisions | child 1 and child 4 | "Start interfaces first, then configured SSH independently of BGP" | agrees | Child 1 AC-36 gives SSH one hub owner. |
| `docs/architecture/hub-architecture.md` | Design decisions | child 1 and child 4 | "Start eligible routing protocols in ascending order" | agrees | Child 1 orders eligible starts by configured distance. |
| `docs/architecture/hub-architecture.md` | Design decisions | child 1 and child 4 | "Start configured SSH without waiting for VPP firewall programming" | agrees | Child 1 starts management with service admission checks while VPP programming is pending. |
| `docs/architecture/hub-architecture.md` | Design decisions | child 1 and child 4 | "Stagger eligible routing protocol starts by one second" | agrees | Child 1 preserves dependencies while independent handshakes overlap. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started, ze runs with its other services, and the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code. Examples are a web certificate name that does not resolve, a looking-glass `server` entry with no certificate to present, and a looking-glass address list that does not parse. Where a service has several endpoints, only the endpoint that cannot be served stays down and the others serve. A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve. In Thomas's words (voice-transcribed): "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; asked about a reload, "reload stay refused"; asked "Should only that endpoint stay down while the others serve", "yes". The reason is that a daemon that does not start brings up no networking, so the operator cannot reach the box to correct it." | departs | Narrowed: a `yes` failure at boot leaves only management running unless required management itself fails, and a reload goes on without a `no` plugin that fails. The row's own cases (a service left down while its plugin starts) stand |
| `docs/architecture/core-design.md` | Design decisions | same page | "ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix" | agrees | A data-plane mismatch is not a plugin failing its start; untouched (choice C-5) |
| `docs/architecture/core-design.md` | Design decisions | same page | "is published through one queryable implied-filter seam" | agrees | The filter seam is untouched; the mandatory entries are a list of their own in the same report |
| `docs/architecture/core-design.md` | Design decisions | same page | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "is refused at daemon start as well as at commit, reload and `ze config validate`" | agrees | untouched; the row after it on the page already supersedes its start half |
| `docs/architecture/core-design.md` | Design decisions | same page | "The VPP firewall verifier, not a YANG annotation" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "Every data-plane selector names the plane it programs" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "Egress export chains configure next-hop rewriting through one underlying" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "are BGP engine steps compiled into" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "use standard last-write-wins folding" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "applies only to forwarded routes" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "One display shows every registered default beside what the operator wrote" | agrees | The registered mandatory entries appear in that one display, each with the registration that implies it |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "it keeps the line intact and places an inline" | agrees | An implied mandatory entry is a line of its own under a `# implied by:` comment; no written line is modified |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "Everything on the bus is a participant named by its configuration path" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "replaces the destinations its messages have by registration" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "limits who may address a participant" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "absent means everything declared, empty means nothing" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "compile into one filter per participant" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "The bus does not arbitrate between participants" | agrees | untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "a command path names the subject and stops" | agrees | `\| implied` stays a pipe after `show config`; no command is added |
| `docs/architecture/api/commands.md` | Design decisions | same page | "is pre-processing: it narrows the command" | agrees | untouched |
| `docs/architecture/api/commands.md` | Design decisions | same page | "Every pipe operation has a generic implementation" | agrees | untouched |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/bgp/plugins` | "It loads the connected routes source itself, as a dependency its own registration declares" | agrees | The load and its implied display are untouched; what a failure of that plugin does at boot is choice C-1 |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "A certificate that cannot be presented never stops ze from starting." | agrees | A certificate is not a plugin failing its start; untouched (choice C-5) |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | same page | "The looking glass may serve plain HTTP" | agrees | untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | same page | "The web and looking glass use the shared" | agrees | untouched |
| `docs/architecture/fleet-config.md` | Design decisions | derived page | "installs it on the running listener at that reload" | agrees | untouched |
| `docs/architecture/fleet-config.md` | Design decisions | same page | "An authorized operator can commit the first or a later version" | agrees | untouched |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived page | "For a declared device that has never connected" | agrees | untouched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "claims every discovered device by default" | agrees | untouched |
| `docs/features/interfaces.md` | Design decisions | same page | "takes only an explicit answer" | agrees | untouched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived page | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | A migrated script's endpoint gets an entry like any endpoint; the migration writes none |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same page | "ExaBGP wrapper endpoints request" | agrees | untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived page | "lives under /usr/local" | agrees | untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same page | "The launcher runs the latest installed version" | agrees | untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same page | "The systemd unit that ze install systemd writes runs the launcher" | agrees | untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same page | "Old versions are kept" | agrees | untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same page | "The version commands take the spelling the CLI grammar requires" | agrees | untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same page | "There is no install.sh" | agrees | untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same page | "Ze does not require root to run" | agrees | untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same page | "A first-release version directory holds ze alone" | agrees | untouched |
| `docs/architecture/testing/interop.md` | Design decisions | derived page | "checks only the kernel capabilities it actually requires" | agrees | untouched |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` | "A Ze release is named YY.WW.DR" | agrees | untouched |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/component/config` | "The automatic update is for Linux only" | agrees | untouched |
| `docs/architecture/update-building.md` | Design decisions | derived page | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | untouched |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins` | "use symmetric `short-lived` and `long-lived` containers" | agrees | The GR plugin loses its `FatalOnConfigError` setting; its config shape is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived page | "Ze refuses to run VPP unmanaged" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Ze knows how to manage and restart an external VPP: through a systemd unit, or by starting" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "After a failure, when the VPP process is alive, forwarding continued, and Ze reconnects and can read" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model and makes" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "One timer: the alive test and the loss declaration use the same time" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "As soon as a loss is declared, Ze makes sure the process is terminal (kill through the" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "has exactly two forms. (1) Inside the single timer Ze reconnects to the same pidfd-proven process and" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Blackholing during the restart is accepted. Routes are withdrawn (VPP-backed interfaces down in Ze's model, so IGP" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "systemd configuration: Ze cannot be sure" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Two limits." | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Form (1) adopts on the presence of data" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "A recovery deadline and a crash-loop limit" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "After a withdrawal Ze keeps retrying recovery" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "The VPP loss itself triggers no withdrawal" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "is reported, never refused or killed" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Ze's own VPP build is always installed with Ze: no installation of Ze is without it. On" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Ze starts only its own VPP" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Every Ze patch is ported to VPP version 26" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Every appliance image carries Ze's VPP" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "nFPM stays the tool that assembles the package" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "VPP is post-release" | agrees | untouched |
| `plan/learned/DESIGN-HISTORY.md` | Plugin system: architecture | beyond the derivation: the plugin-infra door cites it | "ANY plugin failure aborts the whole startup tier, and that is CORRECT" | departs | Holds for a `yes` plugin only; a dated note is appended to the row, as the 2026-11-28 exception was |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The config file: `plugin { mandatory { <name> yes|no; } }`, entries stored as strings.
- Each plugin's declaration: `registry.Registration` for a compiled-in plugin, the Stage 1 declaration for an external program.
- A plugin failing any step of its start, at boot or under a reload.

### Transformation Path
1. Config load reads the written entries beside the endpoints (`ExtractPluginsFromTree`, `internal/component/config/loader.go`) and hands them to the plugin server in its config. Validation refuses a name that is neither a registered plugin nor an endpoint the config writes, and a value other than `yes` or `no`.
2. The plugin server resolves one effective value per process: the written entry for its key, else the default its registration or its Stage 1 declaration states, else `yes` (a plugin that failed before it declared anything).
3. Isolate failures so a failed optional plugin cannot abort a healthy sibling. The mandatory value controls the failure outcome. Child 1 AC-36 governs routing launch order independently of that value.
4. Record each mandatory startup failure with the plugin, stage, cause and configuration line. At boot keep management available and withhold readiness. If a required management plugin fails, exit 1 and write the last-stop record. At reload refuse the candidate and restore the running state.
5. A failed `no` process is rolled back, recorded stopped and remembered as left out; the phase does not fail. Its hard dependents are judged by their own value (AC-5).
6. `show config | implied` asks the plugin server's provider for the entries of every plugin registered in the build; the written ones are in the tree and are not repeated.
7. A config-phase doctor check reads the written entries, and reports each one set to `no` whose plugin declares an essential service.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config ↔ plugin server | Written entries in the server config, read at boot and for each reload candidate | No |
| Engine ↔ external plugin | Two optional fields of the Stage 1 declaration | No |
| Plugin server ↔ doctor | The stop record (running daemon) and the last-stop record (no daemon) | No |
| Config ↔ display | The implied report's new list and its text, set-command, JSON and YAML renderings | No |

### Changed-Wire Census

**Search evidence:** searched `internal/`, `cmd/`, `pkg/`, `test/` and `docs/` for `declare-registration`, `failure-policy` and `DeclareRegistrationInput` in Go, Python, shell, Rust, JavaScript, `.ci` and Markdown files. Positive control: the search finds the known Go reader `registrationFromRPC` (`startup.go`) and the Python writer embedded in `test/plugin/filter-wire-python-plugin.ci`. No shell, Rust or JavaScript writer exists in the repository.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Stage 1 declaration (JSON) | writer | `pkg/plugin/sdk`, `sdk.Registration` (alias of `rpc.DeclareRegistrationInput`) | `pkg/plugin/rpc/types.go` holds `failure-policy` beside the new fields | Change: two optional fields, `mandatory` (`yes` or `no`) and `essential-service` (a short name). Absent reads as `yes` and not essential |
| Stage 1 declaration (JSON) | writer | Compiled-in plugins run external (`ze plugin <name>`), their `sdk.Registration` | `internal/plugins/exabgp/main_sdk.go` sets `FailurePolicy` the same way | Change: each sets the same values as its `registry.Registration`; `./le plugin declarations check` gains the comparison |
| Stage 1 declaration (JSON) | writer | Python plugin embedded in `test/plugin/filter-wire-python-plugin.ci` | found by the `declare-registration` search | Preserve: writes neither field, read as `yes` |
| Stage 1 declaration (JSON) | writer | Test fixtures, `internal/test/fixture` (`plugin_fixture_failure_policy.go`, `plugin_fixture_external_yang.go`) | found by the `FailurePolicy` search | Change: a fixture that needs a `no` default declares it; the others are preserved |
| Stage 1 declaration (JSON) | writer | A third-party plugin outside the repository | `ai/doors/plugin-infra.md`, "Who depends on it from outside" | Preserve: both fields optional; documented in `docs/plugin-development/protocol.md` |
| Stage 1 declaration (JSON) | reader | `registrationFromRPC` (`startup.go`), `readEarlyDeclaration` (`early_stage1.go`) | found by the `DeclareRegistrationInput` search | Change: carry both fields into the process's registration |
| Stage 1 declaration (JSON) | reader | Query mode, `declarationFromStdout` (`plugin/declarations.go`), and `JudgeDeclaration` (`declaration_judge.go`) | same search | Change: the offline default of an external endpoint and the conformance table read the fields; an unknown `mandatory` word is refused at Stage 1 |
| Config file | writer | The operator, the editor's `set`, the configs in the repository | no config in the repository holds a `plugin` section since 34f8c2b490 | Change: new optional section; no config needs converting, because absent means the registered defaults |
| Config file | writer | `ze exabgp migrate` | writes `bus` endpoints only (`ai/doors/system-plugins.md`) | Preserve: writes no entry, so a migrated config keeps every default |
| Config file | reader | The config loader and `ze config validate` | `ExtractPluginsFromTree` (`config/loader.go`) reads the sibling `bus` section | Change: reads the new section |

### Integration Points
- `runPluginPhaseWithin` and `runPluginStartup` - the one place the value is asked.
- `config.BuildImpliedReport` - the new list.
- `registry.Registration` and `rpc.DeclareRegistrationInput` - the two declarations.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The value travels config load to server config, as the endpoints do |
| No unintended coupling (components stay isolated) | Yes | Config learns the entries through a registered provider; it imports no plugin |
| No duplicated functionality (extends existing, does not recreate) | Yes | Existing Mechanisms: three deciders deleted, the leave-out and refusal machinery reused |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No hot path is touched |
| Registration over hardcoding, outbound | Yes | Each plugin declares its default and its essential service in its own registration |
| Registration over hardcoding, inbound | Yes | Searched for lists that would learn a plugin name: the YANG module (none: free-form container), the validator and completion (derive from the registry and the written endpoints), the doctor check (reads each registration's declaration) |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The values are spelled `yes` and `no`, not `true` and `false` | The ruling's words, as recorded and shown to Thomas | One enumeration changes | Thomas approving the presentation, which shows the spelling | unvalidated |
| A-2 | A reload goes on without a `no` plugin that fails | Thomas gave the section as his answer to "what does a reload do with a plugin dropped at boot"; requirement 8 refuses a reload for `yes` only | AC-7 flips to "refused" and the core-design departure shrinks | Choice C-2 | unvalidated |
| A-3 | `ze:allow-unknown-fields` values can be validated and completed on the offline walk | The extension's description; `environment > log` uses it | The section needs another YANG shape giving the same grammar | A unit test of `ze config validate` refusing an unknown name, written first | unvalidated |
| A-4 | An external plugin's declaration is always held before the value is needed | `ai/doors/plugin-infra.md`: declared external plugins run before the full parse | A plugin that never declared reads as `yes` (AC-8), which is the safe side | `TestMandatoryDefaultOfUndeclaredPluginIsYes` | unvalidated |
| A-5 | No test other than those in the TDD plan relies on a family-phase failure leaving ze running | The comment "A failed family phase records no startup failure: ze runs on" | More tests need converting, each through the test judge | The scoped functional run of `test/plugin` after the change | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A plugin every BGP config pulls in (connected, interface on Linux) fails at boot and now holds service, where the 2026-11-28 ruling started it | `test/plugin/optional-dependency-boot-failure.ci` goes red | Intended by requirement 8; choice C-1 puts it to Thomas with the alternative of `connected` declaring `no` |
| R-2 | A `yes` and a `no` plugin of one tier: the `no` one's failure reaches the `yes` one's barrier | A `yes` plugin fails with a barrier abort it did not cause | The `no` plugins handshake under a coordinator of their own, as the optional-only ones do today |
| R-3 | A `no` plugin left out is a hard dependency of a `yes` plugin | The boot refusal names only the dependent | AC-5: the message names both and gives both fixes |
| R-4 | A written entry names a plugin the build lacks (a gated feature compiled out) | Commit refused on a config that loaded on another build | The refusal names the build tag, as `ResolveDependencies` does for a missing dependency |
| R-5 | A `ze:validate` on the section is declared and never run (config door trap) | `ze config validate` accepts `plugin { mandatory { nosuch no; } }` | The validation test runs through `ze config validate` and through boot (`config-validate-agrees-with-boot`) |
| R-6 | Two endpoints run one compiled plugin; one entry covers both | An operator expects per-endpoint control | The key is the plugin, stated in the guide; per-endpoint control is not in the ruling |
| R-7 | Tests that set `FatalOnConfigError` or rely on `FailureFatal` at start (15 test files) lose their subject | Compile errors and reds in `internal/component/plugin/server` | Each is converted to the value in the same phase that deletes the mechanism; an expectation change goes to `ze-test-judge` |
| R-8 | A reload that changes an entry from `yes` to `no` for a plugin that is down | The plugin stays unreported | The reload applies the candidate's values before it starts anything, and the stop record is kept |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A router that does not start (a value read as `yes` that should be `no`), or one that starts without its firewall (the reverse). Both are boot-time and visible in the first log lines |
| How is it reverted? | A revert of the implementation commits; no stored state changes format except the last-stop entry gaining a plugin name where it had none |
| Who else touches this path? | Every plugin's registration (one declaration each), the plugin server's startup, the config loader, the implied display |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `plugin { mandatory { bgp-bmp no; } }` and a `bgp-bmp` that refuses Stage 2 | → | the value resolution and the leave-out path of `runPluginPhaseWithin` | `test/plugin/bmp-locrib-external-refuses.ci` |
| The same config without the section | → | management-only startup and the live doctor report | `test/plugin/mandatory-plugin-fails-boot-refused.ci` |
| `show config running \| implied` | → | the mandatory provider and its renderer | `test/plugin/mandatory-implied.ci` |
| `firewall no;` written, `ze doctor` | → | the essential-service config check | `test/plugin/mandatory-essential-no-doctor.ci` |
| A reload starting a `yes` plugin that fails | → | the reload refusal | `test/reload/mandatory-plugin-fails-reload-refused.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A configuration with no `plugin` section, on a running daemon | `show config running` prints no `plugin` section. `show config running \| implied` prints one `plugin { mandatory { } }` block holding one entry per plugin registered in the build, sorted by name, each with the default that plugin declares, each under the line `# implied by: registration of <plugin>`. `\| implied \| json` and `\| implied \| yaml` list the same entries, each with the path `plugin/mandatory`, its name, its value, the origin `registered` and the reason. Pasting the printed block into the configuration commits | A plugin compiled out of the build has no entry: it is not registered, so its name would be refused if written |
| AC-2 | The operator writes `<name> no;` or `<name> yes;` for a registered plugin, the firewall included, or for an endpoint the config writes | The commit is accepted, `show config` prints the entry as written, and `\| implied` no longer lists it as implied | An entry whose name is no registered plugin and no written endpoint, or whose value is not `yes` or `no`, is refused at commit and by `ze config validate` with the name, the reason and the command that lists the valid names: a line that loads to do nothing is never accepted |
| AC-3 | A mandatory plugin fails during any boot phase | Follow [child 1 AC-3](spec-doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot.md#acceptance-criteria). Keep only management running, withhold readiness and report the plugin, stage, cause and both fixes through the log and doctor. A corrective commit resumes startup unless the missing external schema requires a restart under child 1 AC-8. Exit 1 and preserve the last-stop report if required management itself fails. | An optional failure follows AC-4 because the operator permits startup without that plugin. |
| AC-4 | At boot, a plugin whose value is `no` fails any step of its start | ze reaches `Ze running.` with every other plugin running. One warning line under `doctor-plugin-stopped` says ze started without the plugin, with the stage, the cause, that its value is `no`, and the fix `ze request plugin restart <name>`. `ze show doctor` reports the same row. After the cause is corrected and that command run, the plugin runs and the row is gone | None: every `no` plugin that fails is left out and reported |
| AC-5 | A `no` plugin is left out, and another plugin hard-depends on it | A dependent whose value is `no` is left out too, reported with the dependency it lacks. A dependent whose value is `yes` refuses the boot as in AC-3, and the error names both plugins and the fix for each | A plugin that reaches the left-out one only through an optional dependency runs on: its registration says it can |
| AC-6 | A reload starts a plugin whose value is `yes`, and it fails | The reload is refused, the running config and every running plugin are kept, and the answer names the plugin, the stage, the cause and both fixes. ze keeps running, also when the plugin declares the `fatal` failure policy | A reload refused for any other reason is unchanged |
| AC-7 | A reload starts a plugin whose value is `no`, and it fails | The reload is accepted without it, and the plugin is reported as in AC-4 | A reload whose candidate changes the plugin's value to `yes` judges it as `yes` (AC-6): the candidate's values apply to the reload that carries them |
| AC-8 | A plugin that fails at start before it declared anything (a missing external binary, a refused Stage 1) | Its value is the written entry, else `yes`: apply the management hold or required management failure outcome in AC-3 | An operator who wrote `no` for that endpoint gets AC-4 |
| AC-9 | An external plugin whose Stage 1 declaration states `mandatory no` and an essential service | Its implied entry shows `no`, a failure at start leaves it out as in AC-4, and AC-10 applies to it. A declaration that states neither reads as `yes` and not essential | A `mandatory` word other than `yes` or `no` is refused at Stage 1 and by `ze show plugin conformance run`: an unknown answer is never read as a default |
| AC-10 | A written entry sets to `no` a plugin that declares an essential service | `ze doctor`, with and without a daemon, reports one warning per such plugin under `doctor-plugin-essential-not-mandatory`: the plugin, the service it provides, that the router may come up without it, and the fix (remove the line, or write `yes`). The row is gone once the entry is | An entry `no` for a plugin that declares no essential service (RPKI) raises no warning: the ruling warns for the named services only |
| AC-11 | Each plugin of the services the ruling names: interfaces, firewall, FIB, RIB, OSPF, IS-IS, BGP, static routes, every `filter_*` plugin under `internal/component/bgp/plugins/` | Its registration, and its Stage 1 declaration when run external, declare the essential service by name, and every plugin in the tree declares the default `yes`. A test in each such plugin's own package asserts its declaration | A plugin outside those services declares none (choice C-6 settles the borderline plugins) |
| AC-12 | A plugin that declares the `fatal` failure policy, or one that used to set `FatalOnConfigError`, with value `no`, fails at boot | ze starts without it, as in AC-4: the value is the only decider of a start failure. With value `yes` it refuses the boot as in AC-3, with the same message as any other plugin | The respawn disagreement still stops ze: the config asks for what the plugin forbids, which no value changes |
| AC-13 | A running plugin's process ends | ze does what the plugin's declared failure policy says (`restart`, `ignore`, `fatal`), whatever its `mandatory` value | None: the value is not read once a plugin has started |
| AC-14 | The pages that state the old rules | Each states the new one: `docs/guide/plugins.md` "When a Plugin Fails", `docs/guide/configuration.md`, `docs/architecture/config/syntax.md`, `docs/architecture/api/process-protocol.md` ("Tier-Ordered Startup" and the decision row), `docs/architecture/core-design.md` (the 2026-11-26 row), `docs/plugin-development/protocol.md` (Stage 1 fields), `ai/doors/plugin-infra.md` (the trap), and a dated note on `plan/learned/DESIGN-HISTORY.md` row "ANY plugin failure aborts the whole startup tier" | The three ruling records under `plan/records/` are history and are not rewritten |

### Moved from the release specs

The ruling in `ai/META-DECISIONS.md`, "Goal and scope" (commit 6f133f5b5e),
makes how ze behaves when a plugin fails, the doctor's report of it included,
post-release work, with no first-release work spent on it. The criteria below
depended on this spec's startup check, so they moved here on 2026-11-30 from
the release specs named in each heading, whole and under their own ids. Each
release spec keeps a one-line pointer to this section in their place. No child
of this set owns them yet. The citations of
`plan/release/validation/spec-doctor-coverage-12-plugin-infra.md` name a spec
that closed in e5251fb9bf and left `plan/` in 2aad3e85eb; its AC-45, AC-47 and
R-6 are read from that history.

#### From `spec-doctor-coverage-6-bgp-engine`

Its Depends row named `doctor-plugin-startup-phase-failed` among the codes
child 12 phase P0a registers, "declared by the startup check of
`plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md`".
Its class C50 (Data Flow, class to code map), assumption A-2 and AC-52 moved:

| Class | Code | Route | Declared by |
|-------|------|-------|-------------|
| C50 | `doctor-plugin-startup-phase-failed`, `doctor-plugin-stopped` | runtime | the startup check of `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md` (startup phase; code registered by plugin-infra P0a) and plugin-infra (stopped) |

| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-2 | With no reactor published, the BGP engine is either not configured or reported under `doctor-plugin-startup-phase-failed` (the startup check of `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md`) or plugin-infra's `doctor-plugin-stopped` (C50) | the audit's cross-cutting codes, owned by plugin-infra; the slice left the overlap with `checks_plugin_registry.go` untraced | a configured BGP that never started reads healthy | `TestBGPRuntimeCheckNoReactorAnswersNothing` with child 12's (`spec-doctor-coverage-12-plugin-infra.md`) test over a failed `bgp` engine | unvalidated |

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-52 | C50: the bgp plugin's SDK run failed, before or after ready | `sdk.Plugin.Run` (`pkg/plugin/sdk/sdk.go`) returns both kinds through the one site, so the site logs on one of two lines with one static code each, chosen by the SDK's typed before-stage-5 mark (`plan/release/validation/spec-doctor-coverage-12-plugin-infra.md` AC-47): a startup failure carries `doctor-plugin-startup-phase-failed`, a five-stage startup failure (child 12 R-6), reported by the startup check of `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md`; a failure after ready carries `doctor-plugin-stopped` (child 12), as `plan/post-release/features/spec-doctor-coverage-7-bgp-plugins.md` AC-79 and `spec-doctor-coverage-14-system-plugins.md` AC-85 do | none |

#### From `plan/post-release/features/spec-doctor-coverage-7-bgp-plugins.md`

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-79 | A7 registration failures, 27 sites (every `register.go` line, `gr/register.go`, `rpki/register.go`, `nlri/flowspec/register.go`, `nlri/srpolicy/register.go`); every plugin's SDK-run failure line (`rr/rr.go`, `aigp/aigp.go`, `gr/gr.go`, `rpki/rpki.go`, `epe/epe_plugin.go`, `ls_export/export_plugin.go`, `bmp/bmp.go`, `rib/rib.go`, `adj_rib_in/rib.go` and the rest of B1); the `route-action redistribute` line in `bmp/receiver.go` | the 23 plugin registrations carry `doctor-plugin-missing` (declared by the existing plugin-infra check, `internal/component/plugin/doctor/register.go`), the 4 auxiliary ones `doctor-plugin-setup-failed`, each also recording its outcome through `registry.RecordSetup` so `plan/release/validation/spec-doctor-coverage-12-plugin-infra.md` AC-45 reports it. A run-failure line logs the error `p.Run` returned (for example `rr/rr.go` `runRouteReflector`, "rr plugin failed"), and `sdk.Plugin.Run` (`pkg/plugin/sdk/sdk.go`) returns both a startup failure, wrapped `stage N (...)` for stages 1 to 5, and a failure after ready, so one static code cannot be right for both: each site logs on one of two lines, chosen by whether the error is a startup failure, the first carrying `doctor-plugin-startup-phase-failed` (a five-stage startup failure, child 12 R-6, reported by the startup check of `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md`) and the second `doctor-plugin-stopped`. The SDK marks a startup failure today only in its message text, so the sites need the typed mark of `plan/release/validation/spec-doctor-coverage-12-plugin-infra.md` AC-47; the redistribute line is deleted by `spec-bmp-route-action-redistribute-acts-as-monitor` (A-5), so this spec gives it no code | none |

#### From `plan/post-release/features/spec-doctor-coverage-14-system-plugins.md`

Its Depends row named this spec, "whose startup check declares and reports
`doctor-plugin-startup-phase-failed` (the code registered by child 12 AC-1,
its R-6), carried by AC-85's lines that fail before ready". AC-85 moved:

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-85 | The "plugin failed" and `Run` error lines (A13: 14, A14: 8, A15: 6) | each carries `doctor-plugin-stopped`, or `doctor-plugin-startup-phase-failed` when it fails before ready, a five-stage startup failure (child 12 R-6), reported by the startup check of `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md`. `p.Run` returns both kinds, so each site logs on one of two lines with one static code each, chosen by the SDK's startup-failure mark (`plan/release/validation/spec-doctor-coverage-12-plugin-infra.md` AC-47). Every one of these lines sits after `p.Run` in the plugin's run function, never in `init()` (for example `internal/plugins/vrrp/register.go`, "vrrp: plugin failed"), so none is a `doctor-plugin-setup-failed` site; a plugin's `init()` registration failure here panics rather than logs | none |

#### From `plan/release/validation/spec-doctor-coverage-12-plugin-infra.md`

That spec closed (e5251fb9bf) with AC-44 demonstrated, and left `plan/`
(2aad3e85eb). The exception of its AC-44 is this spec's work, so the row is
kept here, its exception stated against the ruling. `notProblemSurvivor` in
`internal/le/arch/doctorcoverage/report_test.go`
(`TestNotProblemLinesCarryCodes`) enforces it.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-44 | `./le arch doctor-coverage report` after P7 | zero uncovered sites in `internal/component/plugin`, `plugin/ipc`, `plugin/process`, `plugin/server`, and the `plugins` health row covered; every not-problem site is covered by a code doctor reports (R-7) | the sites of `internal/component/plugin/server/startup.go`, its five-stage startup-failure lines, stay uncovered through the first release: by the ruling in `ai/META-DECISIONS.md`, "Goal and scope", the doctor's report of a failed plugin is post-release work, and this spec owns those sites |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | A mandatory non-management plugin cannot start | Management stays up → SSH login → doctor report → corrective commit → service | `mandatory-plugin-fails-boot-refused.ci` |
| 2 | Declares that plugin optional and starts again | written entry → leave-out path → stop record → `ze show doctor` → `ze request plugin restart` | `bmp-locrib-external-refuses.ci`, `mandatory-no-plugin-restart-clears.ci` |
| 3 | Asks what Ze assumed for him | `show config running \| implied` → provider → renderer | `mandatory-implied.ci` |
| 4 | Sets the firewall optional and asks doctor | written entry → config-phase check → warning | `mandatory-essential-no-doctor.ci` |
| 5 | Reloads a config that starts a failing plugin | reload → started plugin fails → refused (`yes`) or accepted without it (`no`) | `mandatory-plugin-fails-reload-refused.ci`, `mandatory-no-plugin-fails-reload-accepted.ci` |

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
| `TestImpliedReportListsMandatoryEntriesOfStartedPlugins` | AC-1 | |
| `TestValidateRefusesUnknownMandatoryName`, `TestValidateRefusesMandatoryValue` | AC-2, through `ze config validate` | |
| `TestEssentialNoWarnsPerPlugin`, `TestNonEssentialNoDoesNotWarn` | AC-10 | |
| `TestLastStopBootRefusedNamesPlugin` | AC-3, required management failure. Child 1 also tests live reporting and recovery for an ordinary mandatory failure. | |
| One `TestRegistrationDeclaresEssentialService` in each essential plugin's package | AC-11 | |

### Tests whose expectation the ruling changes

Each change is an expectation change and goes to `ze-test-judge` before it lands; none is weakened to fit. The fixtures under `internal/test/plugins/optionalboot` and `internal/test/fixture` that declare the deleted mechanisms are converted with the tests that use them.

| Test | What it asserts today | What it asserts after |
|------|-----------------------|-----------------------|
| `test/plugin/bmp-locrib-external-refuses.ci` | With no `plugin` section, ze stays up after `bgp-bmp` refuses, citing the absent `FatalOnConfigError` | Keeps every assertion, with `bgp-bmp no;` written in its config: the operator's choice is now what keeps ze up. It gains the "ze started without" line and the `doctor-plugin-stopped` row |
| `test/plugin/optional-dependency-boot-failure.ci` | A plugin only an optional edge loads is left out with nothing written | Per choice C-1: with the entry written `no` it is left out; without it a mandatory non-management failure leaves management running |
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
| `mandatory-plugin-fails-boot-refused` | `test/plugin/` | BMP fails. Verify management-only access, both remedies in doctor, no running signal and successful recovery by commit. | |
| `bmp-locrib-external-refuses` | `test/plugin/` | The same config with `bgp-bmp no;`: ze runs, doctor reports the plugin | |
| `mandatory-no-plugin-restart-clears` | `test/plugin/` | The cause corrected, `ze request plugin restart` brings the plugin up and clears the row | |
| `mandatory-family-phase-fails-boot-refused` | `test/plugin/` | A mandatory family failure leaves management available and withholds readiness. | |
| `mandatory-implied` | `test/plugin/` | `\| implied` lists the entries; the printed block commits when pasted back | |
| `mandatory-unknown-name-refused` | `test/plugin/` | A commit naming no plugin is refused with the fix | |
| `mandatory-essential-no-doctor` | `test/plugin/` | `firewall no;` commits and `ze doctor` warns, with and without a daemon | |
| `mandatory-plugin-fails-reload-refused` | `test/reload/` | A reload starting a failing `yes` plugin is refused and ze keeps serving | |
| `mandatory-no-plugin-fails-reload-accepted` | `test/reload/` | A reload starting a failing `no` plugin is accepted without it | |
| `mandatory-external-declares-no` | `test/plugin/` | An external plugin declaring `no` is left out when it fails, with nothing written | |

## Files to Modify
- None. This umbrella changes no code: each child declares the narrowest directories of its own change under its own `## Subsystems changed` and owes the pages they derive (`## Children`). The Integration and Documentation checklists below are the set's; each child answers them for its own change.

## Files to Create
- None. The five children are written (`## Children`).

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/plugin/yang/`, container `plugin > mandatory` |
| YANG validation constraints | Yes | Values `yes` and `no` only |
| YANG custom validators | Yes | Names: a registered plugin or a written endpoint, with completion from the same two sources |
| CLI commands/flags | No | No command is added; `show config \| implied` gains content |
| CLI grammar (keyword before value) | N-A | No command is added |
| Editor autocomplete | Yes | Plugin names and the two values |
| Functional test for new RPC/API | Yes | The Functional Tests table |
| Pipe completeness | Yes | The implied list renders in text, set-command, JSON and YAML, as the three existing lists do |
| Env var registration | No | The section is not under `environment` |
| Doctor check for runtime dependencies | N-A | No file, socket, port or kernel dependency is added |
| Doctor code per problem class | Yes | A mandatory failure reports `doctor-plugin-fatal-stop` live during a hold or from the last-stop record after a required management failure. A `no` plugin left out: `doctor-plugin-stopped`, runtime, from the stop record. An essential plugin set to `no`: `doctor-plugin-essential-not-mandatory`, config phase, warning |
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
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, `ai/rules/plugins.md` |
| 9 | RFC behavior implemented? | No | none |
| 10 | Test infrastructure changed? | No | none |
| 11 | Affects daemon comparison? | No | none |
| 12 | Internal architecture changed? | Yes | `docs/architecture/core-design.md` (the 2026-11-26 decision row), `docs/architecture/plugin/plugin-system.md`, `docs/architecture/doctor-and-health-checks.md` |
| 13 | Route metadata keys? | No | none |
| 14 | Prometheus counters? | No | none |
| 15 | Registered plugin, command, capability or inventory changed? | Yes | The doctor code inventory: one code added, one deleted |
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
that restarts it. The registered entries are implied: hidden by `show config`,
shown by `| implied`. `no` is accepted for any plugin; for a plugin of an
essential service `ze doctor` warns for as long as it is written.

The value is the only decider of a failure at start. Three mechanisms that
decided it are deleted: the `FatalOnConfigError` registration flag, the
startup half of the `fatal` failure policy, and the 2026-11-28 rule that left
out a plugin only an optional dependency loads. What a plugin does when it
crashes while running stays with its declared failure policy.

### Before and after

1. **`show config running`**, nothing written. Before and after: no `plugin` section.

2. **`show config running | implied`**, a BGP config. Before: implied endpoints, bus rules and filters. After: also, for every registered plugin, even when inactive, a line such as `bgp yes;` inside `plugin { mandatory { } }`, under `# implied by: registration of bgp`.

3. **What the operator writes** to let ze start without BMP: `plugin { mandatory { bgp-bmp no; } }`. `show config` then prints that line, and `| implied` no longer lists `bgp-bmp` as implied.

4. **A mandatory plugin fails at boot.** With the BMP endpoint in `bmp-locrib-external-refuses.ci` and no override, the outcome used to depend on the phase and flags. Under AC-3 the operator reaches management over SSH, reads the cause and both fixes in doctor, and commits a correction. A mandatory firewall startup failure instead exits 1 and leaves the doctor report available offline.

5. **An optional plugin fails at boot** (the same config with `bgp-bmp no;`). After: `Ze running.` is reached, and the log holds: `ze started without plugin bgp-bmp, which failed to start at stage 2 (configure): <cause>. Its value under plugin > mandatory is no, so ze runs without it. Correct the failure, then run: ze request plugin restart bgp-bmp`. `ze show doctor` reports `doctor-plugin-stopped` for `bgp-bmp` with the same cause and command.

6. **A family auto-loaded plugin fails at boot.** Before: ze ran on without it. After: it is judged like any plugin, so its default `yes` leaves only management running.

7. **A reload starts a plugin that fails.** Value `yes`, before and after: the reload is refused and ze keeps its running config; after, the answer adds `<name> is mandatory` and the `no` line as the second fix, and a plugin declaring `fatal` no longer stops the daemon here. Value `no`, after: the reload is accepted without the plugin, reported as in example 5.

8. **`firewall no;` is committed.** After: the commit is accepted, and `ze doctor` warns under `doctor-plugin-essential-not-mandatory`: `plugin firewall is set to no under plugin > mandatory, so ze starts without the firewall when it fails at start and the router then runs unfiltered. Remove the line firewall no; from plugin { mandatory { } } unless that is intended`.

9. **`nosuch no;` is committed.** After: refused: `plugin > mandatory names nosuch, which is no plugin of this ze and no endpoint this configuration writes. Run: ze show plugin list`.

10. **A plugin only an optional dependency loads fails at boot** (connected under a BGP config). Before (2026-11-28): left out with nothing written. After: its default is `yes`, so only management runs. with `connected no;` written it is left out as before.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep `FatalOnConfigError` and the `fatal` startup arm, and let the value override them | Two deciders for one question: a plugin set to `no` that declares `fatal` would still stop ze. The ruling says only the operator makes a plugin optional, and no-layering forbids keeping both |
| Each plugin's YANG module augments one leaf under `plugin > mandatory` | A plugin with no config module would need one, an external plugin would need YANG for a single leaf, and the default would be declared twice (YANG and registration). The free-form container derives the names from the registry, the declaration that already exists |
| Keep the 2026-11-28 optional-only split beside the value | A second rule for which plugins may be left out, read from the dependency graph instead of the config. The ruling replaces it with the explicit value ("much simpler explicit") |
| Report a left-out plugin under `doctor-plugin-startup-phase-failed` | The stop record already reports it under `doctor-plugin-stopped`, with the restart command and the health row; a second code for the same fault is two rows for one fault |
| A list `plugin { optional [ a b ]; }` | Not the form ruled, and it cannot show a default a plugin declares as `no` |

### Documents departed from

- `docs/architecture/api/process-protocol.md`, Design decisions, the row of 2026-11-28. After this work the row reads: at start, a plugin whose value under `plugin > mandatory` is `yes` holds normal service when it fails at boot and refuses a reload. Only a required management failure exits 1; one whose value is `no` is left out and reported under `doctor-plugin-stopped`; the value is the registration's default unless the operator wrote one. Source: the ruling of 2026-11-29. "Tier-Ordered Startup" is rewritten to match.
- `docs/architecture/core-design.md`, Design decisions, the row of 2026-11-26 ("Ze always starts"). After this work it is narrowed, not removed: a service left down while its plugin starts is still never a reason to stop ze, and a reload whose config cannot be served is still refused; a plugin that fails its start follows its `mandatory` value, which can stop the start (`yes`) or let a reload go on without it (`no`).
- `ai/doors/plugin-infra.md`, Traps, "One plugin failure stops the startup tier, by owner ruling". After this work: a `yes` failure holds service under AC-3; a `no` plugin handshakes apart and is left out; the sentence "Do not widen it to a plugin the config names" is removed.
- `plan/learned/DESIGN-HISTORY.md`, the row "ANY plugin failure aborts the whole startup tier, and that is CORRECT". A dated note is appended: since 2026-11-29 the rule holds for a plugin whose value is `yes`, and the 2026-11-28 exception is replaced by the value.

### Choices for Thomas

[Plugin failure decisions](../../../docs/architecture/core-design.md#plugin-failure-decisions)
links the rulings to the code and tests. The decision cells distinguish
existing behavior from design choices that follow from the rulings.

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | The 2026-11-28 exception. A BGP config on Linux loads `connected` (and `interface`) through an optional dependency, with nothing written. Under requirement 8 a failure of `connected` at boot now holds normal service, which that ruling was made to prevent | (a) recommended, the ruling as worded: every plugin is `yes`, ze does not start, and the operator writes `connected no;` to get the earlier behaviour; (b) `connected` declares `no` as its own default, which the ruling allows ("a plugin could say no") and which keeps the 2026-11-28 outcome with nothing written | |
| C-2 | A reload that starts a `no` plugin which fails. Requirement 8 refuses a reload for `yes`; the ruling does not say what `no` does on a reload | (a) recommended: the reload is accepted without the plugin, so a plugin left out at boot never blocks a later unrelated reload; (b) every reload stays refused when a plugin it starts fails | |
| C-3 | A plugin that declares the `fatal` failure policy (`adj_rib_in` today) and is set to `no`, crashing while it runs | (a) recommended: unchanged, its declared policy stops ze: the ruling speaks of a failure at start; (b) `no` also covers the crash: ze keeps running without it | (a) A running plugin still owns its [failure policy](../../../docs/architecture/api/process-protocol.md#5-stage-startup-protocol). A fatal exit stops ze even when startup was optional. See [requirement 3](../../records/ruling-optional-plugin-boot-failure.md). |
| C-4 | Which entries `\| implied` shows | Started plugins or every registered plugin | Every registered plugin in the build, including inactive plugins, as specified in child 2 AC-1. |
| C-5 | The ruling of 2026-11-26: a web server whose certificate does not resolve, one looking-glass entry that cannot be served, a kernel-only feature on VPP | (a) recommended: unchanged, the service or entry stays down and ze starts: its plugin did start, so the value is not asked; (b) they follow the value of their plugin, so with the default `yes` ze does not start | (a) The [service ruling](../../records/ruling-ze-always-starts.md) keeps only the invalid additional service or entry down when its plugin starts. See [service isolation](../../../docs/architecture/core-design.md#plugin-failure-decisions). |
| C-6 | Which borderline plugins declare an essential service, and so are warned about when set to `no` | (a) recommended: `interface`, `firewall`, the FIB writers `fib-kernel` and `fib-vpp`, `sysrib`, `bgp`, `bgp-rib`, `ospf`, `isis`, `static` and every `filter_*` plugin; not `bgp-adj-rib-in`, `connected`, the DHCP client and RA plugins of the interfaces, `firewall-domain`, `firewall-irr`, `flowspec-firewall`, `redistribute`, `fib-dummy`, `fib-p4`; (b) those too | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the section parses, the value reaches the plugin server, and the two declarations exist with every plugin declaring `yes`.
   - Tests: `TestMandatoryValueWrittenBeatsDeclared`, `TestValidateRefusesUnknownMandatoryName`, `TestValidateRefusesMandatoryValue`
   - Verify: the value is resolved and nothing reads it yet.
2. **Phase: Delete the three deciders** -- `FatalOnConfigError`, the fatal startup arm and the optional-only split are removed, with their tests converted through the test judge.
   - Tests: the table "Tests whose expectation the ruling changes"
   - Verify: the package compiles with no decider left; start failures are red until phase 3.
3. **Phase: The value decides** -- boot phases and reload ask the value; the messages, the stop record and the last-stop entry carry the plugin, the stage, the cause and the fixes.
   - Tests: the `TestMandatory...` unit tests, `mandatory-plugin-fails-boot-refused`, `bmp-locrib-external-refuses`, the two reload tests
   - Verify: AC-3 to AC-8, AC-12, AC-13.
4. **Phase: Implied display** -- the provider, the fourth list and its renderings.
   - Tests: `TestImpliedReportListsMandatoryEntriesOfStartedPlugins`, `mandatory-implied`
   - Verify: AC-1, AC-2.
5. **Phase: Essential services** -- each essential plugin's declaration, the config-phase check and its code; `doctor-plugin-startup-phase-failed` deleted.
   - Tests: the per-plugin declaration tests, `TestEssentialNoWarnsPerPlugin`, `mandatory-essential-no-doctor`
   - Verify: AC-10, AC-11.
6. **Phase: Pages** -- every page of AC-14, each in the phase that makes it wrong; this phase checks none is left.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| One decider | No code path reads a failure policy, a registration flag or the dependency graph to decide a start failure |
| No central list | No file outside a plugin's own package names that plugin to give it a default or an essential service |
| Both transports | A plugin run external declares the same default and service as compiled in; `./le plugin declarations check` compares them |
| Refuse by default | An undeclared, unknown or unreadable value reads as `yes` |
| Operator errors and doctor codes | Each of the three problem classes names its code, its cause and its fix on every route, with and without a daemon |
| Siblings | Boot, reload and recovery ask the value through one function |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `FatalOnConfigError` is gone | a search of `internal/`, `pkg/` and `cmd/` for the name finds nothing |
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
- Naming `internal/component/plugin` and `internal/component/config` as subsystems derives some eighty decision rows, most of them untouched. The judge may ask for this spec to be split by ruling requirement (the value, the implied display, the essential-service warning) if the table hides the three departures.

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

## Known Limitations

- For a running plugin, the declared failure policy governs a crash (C-3).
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
- [ ] AC-1..AC-14 all demonstrated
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
