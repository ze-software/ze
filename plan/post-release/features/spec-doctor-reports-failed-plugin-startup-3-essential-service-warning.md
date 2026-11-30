# Spec: doctor-reports-failed-plugin-startup-3-essential-service-warning

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P3 |
| Subsystem | daemon |
| Release reason | The operator may let ze start without any plugin, the firewall included. A router that can come up without its firewall, its routing or its route filters because of one config line must say so every time the operator asks what is wrong, or the line is forgotten until the day the plugin fails. |
| RFC gaps | - |
| Depends | spec-doctor-reports-failed-plugin-startup-4-mandatory-declaration, spec-doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot |
| Phase | On 2026-11-30 the four items the judge refused (digest 0b995a271a5b) were fixed: C-6's `firewall-irr` row and example, and the `firewall-domain` row by the same mechanism, now say a left-out supplier holds the whole firewall table back so its traffic is not filtered (`dropTablesMissingAProvidedSet`); the could-not-ask row (AC-18, Before and after 5) names the process that asked and its user, and Task item 3 claims the same answer on both routes for item 2's rows only; the check no longer queries: the declaration step `runChecks` already runs (`config.PublishDeclaredSchemasForInspection`) keeps each answer's declared default and service and each failed probe's cause, and the daemon route reads the daemon's registration (Existing Mechanisms, Data Flow step 4, A-3, R-5, R-8), which adds `internal/component/config` to Subsystems; `isis-4-component-config.md` is `agrees` with its page edit under AC-19, beside `hub-architecture.md`, whose paragraph on the step is stale against the code. On 2026-11-30 a second pass read the anchored sections of 28 of the 33 pages `internal/component/config` derives and wrote their rows (25 `silent`; `environment.md`, `ai/patterns/registration.md` and `runner-architecture.md` `agrees`). On 2026-11-30 a third pass read the anchored sections of `docs/architecture/web-interface.md` and `docs/architecture/zefs-format.md` and wrote their rows (both `silent`), and finished the two partial reads: the Go panic sections of `crash-capture.md` and the Examples of `config-archive.md`, whose rows stay `silent` with the sections named. The same pass read `docs/guide/authentication.md`'s anchored sections and `docs/architecture/storage-backends.md` and `docs/guide/config-editor.md` whole and wrote their rows (all `silent`; the config-editor row records that the warning is never a commit validation issue, so a plain `commit now` accepts a `no`). Every derived page now carries a row. REMAINS: a new `ze-design-judge` pass. Earlier history: child 3 of the set `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md`, split on 2026-11-30 from the design of commit 7114ff7df0. Design written from requirement 12 of the ruling of 2026-11-29. On 2026-11-30 the seven items the judge refused (digest e29dd0e92b5c) were fixed: `ai/rules/plugins.md` and `plugin-relationships.md` rows read and given verdicts; the check's population is every registration and every written endpoint, through child 1's resolver; AC-18 covers an endpoint written `no` only; the fix is `set plugin mandatory <name> yes`; `policy` declares `route-filter` (Subsystems gains `internal/component/policy`, whose one derived page, `docs/guide/bgp-policy.md`, was read whole); `irr`, `kernel`, `routing-table` and `policy-routes` join C-6; A-2 decided. `./le spec design check` then leaves one line, that no judge has judged this text. Owed next: a new `ze-design-judge` pass, which still reads the `silent` rows of the earlier text that were written without a read of their pages; then the presentation to Thomas with choice C-6, whose options (b) and (c) add Subsystems rows and their derived pages. Child 4's AC-22 lists the words child 3 writes; `route-filter` joins them (any well-formed word is accepted there). Implementation waits on child 4 (the two declaration fields and their comparison) and child 1 (the resolver); on 2026-11-30 the text that gave child 1 the fields was repointed to child 4 |
| Handoff | - |
| Updated | 2026-11-30 |

## Task

Implement requirement 12 of the owner ruling
`plan/records/ruling-essential-services-hold-boot.md` (2026-11-29), which the
boot bullet of `ai/META-DECISIONS.md`, "Goal and scope", states as a rule:
the operator may write `no` under `plugin { mandatory { } }` for any plugin,
and while a plugin of an essential service is set to `no`, `ze doctor` warns.

1. Each plugin of an essential service declares, in its own registration and
   in its Stage 1 declaration when it runs external, the essential service it
   provides. No central list names these plugins. The essential services are
   those of requirements 1, 4 and 5: the interfaces, the firewall, the FIB,
   the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter
   (every `filter_*` plugin under `internal/component/bgp/plugins/`,
   `filter_modify` and `filter_irr` included, and the `policy` plugin, which
   runs the Loc-RIB evaluators of the prefix, modify and family filters:
   Key Design Decisions, "The policy plugin declares an essential service").
2. A config-phase `ze doctor` check reports one warning, under the new code
   `doctor-plugin-essential-not-mandatory`, for each plugin that declares an
   essential service and whose value under `plugin > mandatory`, as child 1's
   one resolver answers it, is `no`: a written `no`, or a declared default of
   `no` with nothing written, for a compiled-in plugin and for an external
   endpoint alike. The warning says in plain words which plugin, which
   service, that the router may come up without it, and the exact command
   that restores it, `set plugin mandatory <name> yes`
   (`ai/rules/user-facing-errors.md`).
3. The warning of item 2 is the same with and without a running daemon, and
   it is gone once the value is `yes` again. The one row that can differ
   between the two routes is the row for an external endpoint written `no`
   whose program could not be asked (AC-18): whether a program runs depends on
   the execute permission and the environment of the process that asked, so
   that row names the process that measured, the daemon on the daemon route
   and the operator's `ze doctor` process on the local route, with the user it
   runs as (`docs/architecture/doctor-and-health-checks.md`, "The phase decides
   what a check may read").

The registration field and the Stage 1 field that carry the declaration, and
the comparison of a plugin's two declarations, are child 4's:
`plan/post-release/features/spec-doctor-reports-failed-plugin-startup-4-mandatory-declaration.md`.
The `plugin { mandatory }` section, its validation and the one function that
resolves a plugin's value are child 1's:
`plan/post-release/features/spec-doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot.md`.
This child writes the values into the plugins and adds the check. The
`| implied` display is child 2's:
`plan/post-release/features/spec-doctor-reports-failed-plugin-startup-2-mandatory-implied-display.md`.

## Required Reading

### Architecture Docs
- [ ] `plan/records/ruling-essential-services-hold-boot.md` - the ruling this spec implements
  → Decision: requirement 12 is the whole of this child: a `ze doctor` warning while a plugin of a service requirements 1, 4 and 5 name is set to `no`, declared by each plugin, with no central list. Requirement 11 fixes the outcome of the commit: accepted, never refused.
  → Constraint: requirement 6 makes RPKI (`rpki`, `rpki_decorator`) additional, so neither declares an essential service and `no` for them raises no warning.
- [ ] `ai/doors/system.md`, `ai/doors/plugin-infra.md`, `ai/doors/bgp-plugins.md`, `ai/doors/bgp-engine.md`, `ai/doors/forwarding.md`, `ai/doors/routing-protocols.md`, `ai/doors/system-plugins.md`
  → Constraint: a compiled-in and an external plugin differ only in how they reach the bus, so a plugin run external states the same essential service at Stage 1 as its `registry.Registration` does, and `./le plugin declarations check` compares the two (child 4 adds that comparison).
  → Constraint: a doctor check takes one route. A check over the config tree is a config-phase check and runs in whichever process answers, so this check reads the tree and the declarations, never a running plugin's state.
  → Constraint: no list of FIB plugin names, of filter plugin names or of any other plugin names is written anywhere; the check learns the plugins from their declarations.
- [ ] `docs/architecture/doctor-and-health-checks.md` - "The phase decides what a check may read", "Three severities", "Every finding names the command that fixes it"
  → Constraint: a config phase runs in the operator's process on the local route and in the daemon on the daemon route, so one `post-config` check gives the same answer with and without a daemon for what it reads from the tree and the declarations.
  → Constraint: an answer that depends on the asking process's execute permission does not read the same from both routes: "its message says which process it measured". Whether an external program could be asked for its declaration is such an answer, so the could-not-ask row (AC-18) names the process that asked and the user it runs as.
  → Decision: the finding is a `warning`: the box stays ready and `ze doctor` exits 0, which matches requirement 11 (the commit is accepted).
- [ ] `ai/rules/user-facing-errors.md`
  → Constraint: the message says the problem, then why it matters, then the fix alone on its line; the fix is a config statement the operator can paste.

**Key insights:**
- The check has a model in the same package: the data-plane writer check reads the parsed tree at `post-config`, keys on a registration field and names no plugin.
- The declaration exists once child 4 lands, and the resolver of a plugin's value once child 1 does. This child adds no second reader of the section.
- An external program's declaration is already read once before any check runs: with no daemon, `runChecks` (`internal/component/doctor/doctor.go`) calls `config.PublishDeclaredSchemasForInspection`, which starts every external endpoint the config writes in query mode (declare mode, never its run loop) and skips a program that fails; in the daemon the module set is fixed, that step queries nothing, and the daemon holds the Stage 1 declaration of each external plugin it started. The check reads that one answer and starts no program of its own.
- `docs/architecture/hub-architecture.md`, "2. Plugins Define Their Own Schema", and the doc comments of `SchemaWithDeclaredPlugins` and of the step's call in `runChecks` say the step starts no program with no daemon; `queryExternalDeclarations` does start each one in query mode, as `plugin-system.md`'s decision row of 2026-11-23 requires. The page and the two comments are corrected in the phase that extends the step (AC-19).

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/plugin/registry/doctor.go` - `DoctorCheckDef` is the check a plugin declares in its registration; `validateDoctorCheckDef` refuses a `runtime` phase there. The plugin infrastructure's own checks do not use it: they register with `diagnostic.RegisterDoctorCheck`.
- [ ] `internal/component/plugin/doctor/register_reload_dataplane.go` - the `init` registers `plugin-dataplane-writer` at `diagnostic.DoctorPhasePostConfig` with the dependency on the parsed config tree, beside two runtime checks.
- [ ] `internal/component/plugin/doctor/check_dataplane_writer.go` - `checkDataPlaneWriter` takes the `*config.Tree` from the check context, answers a warning row when no tree was parsed, and judges through a registry function that reads a registration field (`NeedsDataPlane`, `ProgramsFIB`); `dataPlaneWriterRows` builds the row with its code, severity, message and fix.
- [ ] `internal/component/plugin/declarations.go` - `QueryDeclaration` starts one plugin's run string in query mode under a budget, in its own process group, and answers the declaration read from its output, whether one was read, the decoder's refusal and how the run ended (`QueryExitNotStarted` covers a missing program and the shell's 126, not executable).
- [ ] `internal/component/doctor/doctor.go` - `runChecks` runs `pre-config`, loads the config, then, before any parse and before every `parsed-config` and `post-config` check, calls `config.PublishDeclaredSchemasForInspection` once for the config.
- [ ] `internal/component/config/declared_schemas.go` - `publishDeclaredSchemas` queries only when the process's module set is not fixed (`yang.ModuleSetFixed`), so with no daemon and never inside one. `queryExternalDeclarations` calls `QueryDeclaration` once per external endpoint the config writes; with `bestEffort` (the inspection form) a program that wrote no declaration, a refused declaration or a refused Stage 1 judgement is skipped with its cause dropped, and an answer keeps only its YANG modules, its bus declaration and its name in `declaredStep.queried`. The declaration itself, its declared default and its service, are not kept. `RecordStartedPlugins` records, in the daemon, the external plugins it started at boot.

Searches made on 2026-11-30, as evidence of the plugins and their names:
`registry.Registration{` under the directories of `## Subsystems changed`
finds one registration in each, with the names of the table under AC-11, and
`sdk.Registration{` finds one Stage 1 declaration in each of the same
directories.

**What exists today:** no `plugin { mandatory }` section, no essential-service
declaration and no code `doctor-plugin-essential-not-mandatory`. Nothing tells
an operator that a config line lets the router start without a service.

**Behavior to preserve:**
- Every other check of `internal/component/plugin/doctor` and its order.
- A commit that writes `no` for an essential plugin is accepted (requirement 11).
- A `no` for a plugin that declares no essential service raises nothing.

**Behavior to change:**
- Each plugin of an essential service declares that service.
- `ze doctor` gains one config-phase check and one code.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The essential-service declaration | `registry.Registration` and `rpc.DeclareRegistrationInput`, the two fields child 4 adds (`plan/post-release/features/spec-doctor-reports-failed-plugin-startup-4-mandatory-declaration.md`) | After child 4: carried, compared by `./le plugin declarations check`, set by no plugin | Extends: each plugin of an essential service sets it, in both declarations |
| The value of a plugin | The one resolver child 1 adds to the plugin server (its Data Flow step 3): the written entry, else the declared default, else `yes` | After child 1: decides a start failure | Extends: the check asks the same function, so the warning and the boot never disagree about a value |
| Config-phase checks of the plugin infrastructure | `diagnostic.RegisterDoctorCheck` in `internal/component/plugin/doctor` (`register_reload_dataplane.go`), `checkDataPlaneWriter` | A `post-config` check reads the parsed tree and a registration field, on both routes | Extends: the new check is one more of these, registered the same way, beside its own code |
| A plugin's own config-phase check | `registry.DoctorCheckDef` (door `bgp-plugins.md`, "A doctor check takes one route") | A plugin declares a check over the tree | Does not apply: twenty plugins would each carry a copy of one check and one message. The plugin declares the fact, and the owner of the `plugin` section checks it once |
| Code metadata of the package | `doctorDiagnosticCodes` (`register_doctor_codes.go`) | Title, description and examples of each code the package owns, shown by `ze show diagnostic <code>` | Extends: one entry for the new code |
| Lookup of a registration | `registry.Lookup`, `zeplugin.RegistryNames` | Answers the registration a name or an endpoint resolves to | Extends: the check reads the declared service through them |
| Query mode | `plugin.QueryDeclaration` (`internal/component/plugin/declarations.go`), `ai/doors/plugin-infra.md` "Query Mode" | Starts a declared external program in declare mode and reads its Stage 1 line | Does not apply directly: the check never calls it. Its one caller here stays the step of the next row, so each program is started once per `ze doctor` |
| The declaration step before any check | `config.PublishDeclaredSchemasForInspection` and `queryExternalDeclarations` (`internal/component/config/declared_schemas.go`), called once by `runChecks` (`internal/component/doctor/doctor.go`, before the parse) | With no daemon, starts every external endpoint the config writes in query mode, publishes the modules and bus declarations of those that answer, records their names, and skips a program that fails with its cause dropped. In the daemon it queries nothing | Extends: the step keeps, for each endpoint it asked, the declared default and essential service of the answer, or the cause of the failed probe (`queryFailureCause`, the refusal text), and one accessor answers that record. The check reads it on the local route instead of querying a second time |
| The daemon's record of its external plugins | The Stage 1 declaration each started external plugin gave (`registrationFromRPC`, child 1 AC-9), and the left-out record of an endpoint that failed at start (child 1 AC-4) | Holds what each external plugin declared, and why one written `no` was left out | Extends: on the daemon route the check reads the declared default and service there, and the left-out cause for an endpoint that never declared; nothing is queried |
| Runtime stop record | `doctor-plugin-stopped` (child 1, AC-4) | Reports a `no` plugin that was left out | Does not apply: that row exists only after the failure. This warning exists before it, from the config alone |
| Commit-time refusal | The validator of `plugin > mandatory` (child 1, AC-2) | Refuses an unknown name or value | Does not apply: requirement 11 accepts `no` for an essential plugin; the answer is a warning |

## Design documents

The rows marked "untouched" stand against a decision this design neither
reads nor changes: the page is derived because a directory of
`## Subsystems changed` holds a file that names it. A `silent` row stands for
a derived page with no decision row; its Section is the page's first section
and its reason was written from what the design changes under the deriving
directory, without a read of the page, so the judge reads each one.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | Each plugin states its essential service in its own registration; the check reads the declarations and names no plugin |
| `ai/doors/plugin-infra.md` | Boundaries | `internal/component/plugin/doctor` | "A compiled-in and an external plugin differ only in how they reach the" | agrees | An external program declares the service at Stage 1; the check reads the declaration the declaration step read on the local route and the one the daemon holds on the daemon route, and the warning is the same for both. The could-not-ask row exists for an external endpoint alone, for a transport reason: only a program in another binary has a declaration that must be asked for, and a compiled-in plugin's is in the binary |
| `ai/doors/bgp-plugins.md` | Boundaries | the `filter_*` directories and `internal/component/bgp/plugins/rib` | "A doctor check takes one route, never both." | agrees | One config-phase check, owned by the plugin infrastructure; no plugin declares a runtime twin |
| `ai/doors/bgp-engine.md` | Boundaries | `internal/component/bgp/plugin` | "Never name a plugin package from the reactor." | agrees | BGP's registration gains one declaration; the reactor is untouched |
| `ai/doors/forwarding.md` | Boundaries | `internal/component/iface`, `internal/component/firewall`, `internal/component/sysrib`, `internal/plugins/fib/kernel`, `internal/plugins/fib/vpp` | "Never add a list of FIB plugin names anywhere." | agrees | Each FIB writer declares the service itself; nothing lists them |
| `ai/doors/routing-protocols.md` | Where it sits | `internal/plugins/ospf`, `internal/plugins/isis` | "Each protocol is an edge plugin that owns its whole engine" | agrees | Each IGP's own registration carries its declaration |
| `ai/doors/system-plugins.md` | Boundaries | `internal/plugins/static` | "A plugin owns its whole surface." | agrees | The static plugin's declaration lives in its folder |
| `docs/architecture/doctor-and-health-checks.md` | The phase decides what a check may read | `internal/component/plugin/doctor`; this spec changes the page | "A probe whose answer depends on the asking process's privileges (a capability, an rlimit, an execute permission, an eBPF load) does not: on the daemon route it measures the daemon, the process that needs them, and on the local fallback the operator's process; either way it takes a config phase, and its message says which process it measured." | agrees | The check is `post-config`. The essential-service rows (AC-10) read the tree and the declared fields, which read the same from both routes. The could-not-ask row (AC-18) depends on whether the asking process could run the program, its execute permission among the causes (`QueryExitNotStarted` with the shell's 126): on the local route the operator's `ze doctor` process asked, in the step before the checks; on the daemon route the daemon tried at start. The row says which, and the user that process runs as, so Task item 3 claims the same answer for item 2's rows only. "Plugin lifecycle checks" gains the check's description |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived page | "starts each declared external program in query mode" | agrees | The step this decision describes is the one the check reads (Existing Mechanisms, "The declaration step before any check"): it stays the one query per program, never a run loop, and now keeps the declared default, the service and a failed probe's cause |
| `ai/doors/config-yang.md` | Who depends on it from outside | `internal/component/config` | "`PublishDeclaredSchemasForInspection` lets offline diagnostic commands inspect configs naming missing binaries" | agrees | The extension keeps that form's contract: a program that cannot be asked still does not abort the inspection, and its cause is now kept beside the names, not dropped. No YANG, no config grammar and no transaction changes |
| `ai/doors/appliance.md` | Where it sits | `internal/component/config` (its `system` subtree) | "System update is one registered backend" | agrees | Untouched: the change is in `declared_schemas.go` at the top of the package; nothing under `internal/component/config/system` changes |
| `docs/architecture/hub-architecture.md` | 2. Plugins Define Their Own Schema | `internal/component/config` (anchored to `declared_schemas.go`); this spec changes the page | "With no daemon running, Ze starts no external plugin" | agrees | The paragraph is stale against the code: with no daemon, `queryExternalDeclarations` starts each declared external program in query mode, as the `plugin-system.md` decision row requires, and the inspection form skips a program that fails. The phase that extends the step corrects the paragraph to say so, and that the step keeps each answer's declared default and service and each failed probe's cause (AC-19); the sentence that a running daemon's step starts no program stays true |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` (anchored to `loader.go`, `loader_extract.go`, `service_blocks.go`) | "The looking glass may serve plain HTTP" | agrees | untouched: no listener and no certificate is read or changed |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | same page | "The web and looking glass use the shared `listenerTLSMaterial` precedence" | agrees | untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | same page | "A certificate that cannot be presented never stops ze from starting" | agrees | untouched |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` (its `system` subtree) | "A Ze release is named by calendar version" | agrees | untouched |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/component/config` (its `system` subtree) | "The automatic update is for Linux only" | agrees | untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived page | "Every engine operation names the message it carries" | agrees | untouched: no engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | same page | "never drops events on queue overflow" | agrees | untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | same page | "is dropped when it fails, and ze starts without it under" | agrees | This child changes nothing at boot: it adds a warning from the config. The departure from this row is child 1's |
| `docs/architecture/core-design.md` | Design decisions | derived page | "Ze always starts. The configuration of one service never makes" | agrees | The check stops and refuses nothing; it is a `ze doctor` finding with its fix, as the row asks of a problem |
| `docs/architecture/core-design.md` | Design decisions | same page | "ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "is published through one queryable implied-filter seam" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "is refused at daemon start as well as at commit, reload and `ze config validate`" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "The VPP firewall verifier, not a YANG annotation" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "Every data-plane selector names the plane it programs" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "Egress export chains configure next-hop rewriting through one underlying" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "are BGP engine steps compiled into" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "use standard last-write-wins folding" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "applies only to forwarded routes" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | derived page | "One display shows every registered default beside what the operator wrote" | agrees | untouched: the display of the section is child 2's |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "it keeps the line intact and places an inline" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "Everything on the bus is a participant named by its configuration path" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "replaces the destinations its messages have by registration" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "limits who may address a participant" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "absent means everything declared, empty means nothing" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "compile into one filter per participant" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "The bus does not arbitrate between participants" | agrees | untouched |
| `docs/architecture/api/commands.md` | Design decisions | derived page | "The pipe wins" | agrees | untouched: no command or pipe is added |
| `docs/architecture/api/commands.md` | Design decisions | same page | "A command may override any generic pipe operation" | agrees | untouched |
| `docs/architecture/api/commands.md` | Design decisions | same page | "A pipe operation works on the answer of the command before it" | agrees | untouched |
| `docs/architecture/route-selection.md` | Design decisions | derived page | "It loads the connected routes source itself, as a dependency its own registration declares" | agrees | untouched: whether `connected` declares an essential service is choice C-6 |
| `docs/architecture/fleet-config.md` | Design decisions | derived page | "installs it on the running listener at that reload" | agrees | untouched |
| `docs/architecture/fleet-config.md` | Design decisions | same page | "An authorized operator can commit the first or a later version" | agrees | untouched |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived page | "For a declared device that has never connected" | agrees | untouched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "claims every discovered device by default" | agrees | untouched |
| `docs/features/interfaces.md` | Design decisions | same page | "takes only an explicit answer" | agrees | untouched |
| `docs/architecture/testing/interop.md` | Design decisions | derived page | "checks only the kernel capabilities it actually requires" | agrees | untouched |
| `docs/architecture/update-building.md` | Design decisions | derived page | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | untouched |
| `docs/guide/graceful-restart.md` | Design decisions | derived page | "use symmetric `short-lived` and `long-lived` containers" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "VPP is post-release" | agrees | `fib-vpp` declares what it is, a FIB writer; no first-release page presents VPP as supported because of it |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Ze refuses to run VPP unmanaged" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Ze knows how to manage and restart an external VPP" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "After a failure, when the VPP process is alive" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "When VPP could have crashed or stopped forwarding" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "One timer: the alive test and the loss declaration use the same time" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "As soon as a loss is declared" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "has exactly two forms" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Blackholing during the restart is accepted" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "systemd configuration: Ze cannot be sure" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Two limits." | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Form (1) adopts on the presence of data" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "A recovery deadline and a crash-loop limit" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "After a withdrawal Ze keeps retrying recovery" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "The VPP loss itself triggers no withdrawal" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "is reported, never refused or killed" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Ze's own VPP build is always installed with Ze" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Ze starts only its own VPP" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Every Ze patch is ported to VPP version 26" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Every appliance image carries Ze's VPP" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "nFPM stays the tool that assembles the package" | agrees | untouched |
| `docs/guide/plugins.md` | When a Plugin Fails | derived page; this spec changes the page | "Run `ze show warnings` to read the original cause and exit outcome." | agrees | The section tells the operator how to read what is wrong with a plugin; it gains the essential-service warning beside the `no` example child 1 writes there |
| `docs/plugin-development/protocol.md` | Wire Format | `internal/component/sysrib` | - | silent | Untouched here: the description of the Stage 1 field is child 4's |
| `docs/guide/configuration.md` | Syntax Rules | `internal/component/iface` | - | silent | Untouched here: the syntax of the `plugin` section is child 1's |
| `docs/features/ai-first.md` | Shared Registrations | `internal/component/plugin/doctor` | - | silent | Untouched: the package gains one more `post-config` check, registered as its siblings are |
| `docs/architecture/static-routes.md` | A main-table route reaches the FIB through the Loc-RIB | `internal/component/plugin/doctor` | - | silent | Untouched: the package gains one more `post-config` check; the static plugin gains one declared value |
| `ai/rules/plugins.md` | Directives | `internal/plugins/static` | "A text a plugin declares that reaches an operator MUST be bounded, and MUST be refused when it carries a control character its shape does not allow." | agrees | The warning prints the essential-service word a plugin declares, so that word is a declared text an operator sees. Child 4's AC-22 bounds it and refuses any other at Stage 1 (`rpc.DecodeDeclaration`, before the declaration is stored) and at `registry.Register`: lower-case letters, digits and hyphens, starting with a letter, at most 32 characters, so no control character can reach the message. This child prints the word only inside a fixed sentence (A-2) and adds no second declared text. The directive's other points (YANG for every RPC, a pure declaration, a runtime check answered by the plugin) are kept: no RPC is added, the declaration stays a value, and the check is a config-phase check of the infrastructure |
| `docs/architecture/api/birdwatcher-compat.md` | Status of this document | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/api/ipc_protocol.md` | Overview | `internal/component/sysrib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/api/json-format.md` | Overview | `internal/component/bgp/plugins/filter_community` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/api/text-format.md` | Current Format | `internal/component/sysrib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/api/wire-format.md` | Transport | `internal/component/bgp/plugins/rib/yang` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/appliance/kernel-profiles.md` | Go owns the guarantee | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/behavior/fsm-established.md` | TL;DR | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/behavior/peer-lifecycle.md` | TL;DR | `internal/component/bgp/plugin` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/bgp/egress-attribute-rules.md` | The two rules | `internal/component/bgp/plugins/filter_modify` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `internal/component/bgp/plugins/filter_irr` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/bgp/filter-path-asn.md` | The config | `internal/component/bgp/plugins/filter_path_asn` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/bgp/replay-cursor.md` | The decisions | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/bgp/structural-forwarding.md` | Four costs, and what replaced them | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/buffer-architecture.md` | Implementation Progress | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/cli/command-verbs.md` | The axis: does the command change the system | `internal/component/iface/cmd` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/cli/root-namespace-grammar.md` | The command shape, and what each feeder checks | `internal/plugins/ospf/cli` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/command-ownership.md` | The Folder Test | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/config/apply-ordering.md` | The requirement | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/config/syntax.md` | TL;DR (Read This First) | `internal/component/sysrib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/config/transaction-protocol.md` | 1. Design Principles | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/config/yang-config-design.md` | 1. Key Principle | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ddos/cp-survival-5-detect-5-characterization.md` | Why stage 2 exists | `internal/component/firewall` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ddos/ddos-detect-enhancements.md` | The bandwidth trigger is a second baseline instance | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/decisions/001-pull-model-metrics.md` | The Question | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/diagnostics/active-probes.md` | No shelling out | `internal/component/iface/cmd` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/diagnostics/production-diagnostics.md` | CLI first, MCP for free | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/edge-cases/extended-message.md` | TL;DR | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Where the SID comes from | `internal/plugins/fib/kernel` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | The mark: a VPP FIB source of fib-vpp's own | `internal/plugins/fib/vpp` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/firewall/firewall-domain-group.md` | A group that never resolved is refused at commit | `internal/component/firewall/plugins/domain`; cited by C-6 | "The registry's policy for a rule naming a set no owner supplies is to hold the whole table back and warn (`dropTablesMissingAProvidedSet`" | agrees | C-6's `firewall-domain` row states this consequence: a left-out `firewall-domain` registers no domain set, so each table whose rule names one is held back whole. The rest of the page (resolver, stores, writes) is unread here and untouched: only the registration's declared value changes under this directory if C-6 adds it |
| `docs/architecture/firewall/firewall-irr.md` | One table waits for a set nobody has registered yet | `internal/component/firewall`; cited by C-6 | "A table left out is not programmed, so the traffic it filters is not filtered." | agrees | C-6's `firewall-irr` row and its example state this consequence, which `dropTablesMissingAProvidedSet` (`internal/component/firewall/registry.go`) produces: a left-out `firewall-irr` registers no IRR set, so every merged table whose term names one is not programmed, and its traffic passes unfiltered while the other tables are programmed. The other sections of the page are unread here and untouched: only the registration's declared value changes if C-6 adds it |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | What VPP programs, everything else rejected at commit | `internal/component/firewall` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Rule 1: the backend loads on demand | `internal/component/firewall` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/flowexport/flow-export-0-umbrella.md` | Single collection, many consumers | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/forked-route-install.md` | The wire carries a name, the engine resolves it | `internal/component/sysrib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/iface/logical-name-resolution.md` | Where the resolver lives, and what it returns | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/iface/management.md` | Two layers, not one flat list | `internal/component/iface/cli` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/iface/netlink-monitor.md` | Decisions | `internal/component/iface/cmd` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/iface/offload.md` | Absence means "keep the OS default" | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/iface/vlan-qos-map.md` | Decision: two maps, because the kernel has two | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Redistribution source identity | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/irr-owner.md` | What is in place, and what is not | `internal/component/firewall/plugins/irr` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-10-auth.md` | Decision: the crypto backend is runtime-free | `internal/plugins/isis` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-11-redistribution.md` | Decision: one `isis` identity, not per-level identities | `internal/plugins/isis` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-12-ipv6.md` | Decision: one SPF tree, a second leaf and install pass | `internal/plugins/isis/circuit` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-13-cli-diag-interop.md` | Decision: show and clear are dispatcher proxies | `internal/plugins/isis` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-1-types.md` | Decision: fixed arrays for the identifiers | `internal/plugins/isis/packet` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-3-l2-transport.md` | Decision: the transport is a pure byte pipe | `internal/plugins/isis/transport` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-4-component-config.md` | Decision: registration, never a switch | `internal/plugins/isis/circuit`; this spec changes the page | "The component is a `registry.Registration` created in `init()`, modeled on LDP" | agrees | The section lists what the `isis` registration holds (its name, the embedded YANG, `ConfigRoots`, its dependencies, `NeedsDataPlane` and its hooks), and this child adds a field to it: the essential service `igp`, in the registration and in the Stage 1 declaration. The list gains that field in the phase that sets it (AC-19). The decision itself, a registration discovered through the registry and never a switch, is what the declaration keeps |
| `docs/architecture/isis/isis-5-adjacency.md` | Decision: the state machine is pure | `internal/plugins/isis/adjacency` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-6-lsdb.md` | Decision: store raw bytes, parse TLVs lazily | `internal/plugins/isis` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-7-flooding.md` | Decision: the Flooder holds no storage and no imports | `internal/plugins/isis` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-8-dis-broadcast.md` | Decision: election is pure | `internal/plugins/isis/circuit` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-9-spf-rib.md` | Decision: install is Loc-RIB insertion, not a redistribute event | `internal/component/sysrib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/l2tp/cpe-1-pppoe-client.md` | RFC obligations carried by this code | `internal/component/iface/cmd` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/linux-limitations.md` | What belongs here | `internal/plugins/fib/kernel` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/memory/lifetime-contracts.md` | TL;DR | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/meta/filter-community.md` | Keys Set | `internal/component/bgp/plugins/filter_community` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/meta/role.md` | Keys Set | `internal/component/bgp/plugins/filter_community` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/mpls/mpls-kernel.md` | Decision: reuse the IP-route plumbing for the push | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/mrt.md` | Packages | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/bfd-client.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-10-as-external-asbr.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-11-stub-nssa.md` | Decisions | `internal/plugins/ospf/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-12-auth.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-13-cli-diag-interop.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-1-types.md` | Decisions | `internal/plugins/ospf/types` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-2-wire.md` | Decisions | `internal/plugins/ospf/cli` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-3-ip-transport.md` | Decisions | `internal/plugins/ospf/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-4-component-config.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-5-interface-ism.md` | Decisions | `internal/plugins/ospf/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-6-neighbor-nsm.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-7-lsdb-flooding.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-8-spf-rib.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-9-inter-area-abr.md` | Decisions | `internal/plugins/ospf/spf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-af-unify.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-11-ldp-igp-sync.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-12-multi-instance.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-14-debug-introspection.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-15-multi-af.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-1-opaque-framework.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-2-traffic-engineering.md` | Decisions | `internal/plugins/ospf/packet` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-3-router-information.md` | Decisions | `internal/plugins/ospf/lsdb` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-4-extended-link-prefix.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Decisions | `internal/plugins/fib/kernel` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-7-virtual-links.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-9-graceful-restart.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospfv3-1-types.md` | Decisions | `internal/plugins/ospf/v3/types` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospfv3-2-wire.md` | Decisions | `internal/plugins/ospf/v3/packet` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospfv3-3-ipv6-transport.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospfv3-5-nssa-redist.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospfv3-6-interop-coverage.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/README.md` | Base engine | `internal/plugins/ospf/lsdb` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/overview.md` | 1. What is Ze? | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/perf-round-3.md` | 1. Lock-Free EBGP Variant Cache Hits (deleted 2026-08-17) | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/plugin/plugin-relationships.md` | 1. System Plugins | `internal/component/iface`; this spec changes the page | "These are top-level plugins that own config roots and manage OS or routing resources." | agrees | The section lists each system plugin's registration fields in a Field and Value table, and this child adds a field to four of them: `bgp`, `interface`, `rib` and `fib-kernel` each gain an `Essential service` row with the declared word (`bgp`, `interfaces`, `rib`, `fib`), planned under AC-19. Its other tables (`fib-p4`, `fib-dummy`, `iface-dhcp`, `iface-netlink`) gain nothing: those plugins declare no service unless C-6 adds them, and then their row is added in the same phase. Section 2's tables of BGP sub-plugins carry no registration field table, so they gain nothing |
| `docs/architecture/plugin/rib-storage-design.md` | Overview | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/policyroute/policy-routing.md` | Decisions | `internal/component/firewall` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/pool-architecture.md` | TL;DR (Read This First) | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/provisioning/dhcp-server.md` | Decisions | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/rib/forward-handle.md` | The decisions | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/rib-transition.md` | Executive Summary | `internal/component/sysrib/yang` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/rib/unified-locrib.md` | Owner requirement: internal and external system RIB | `internal/component/sysrib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/rsvpte/mpls-rsvp-te-fast-reroute.md` | Decision: bypass paths are configured, not computed | `internal/plugins/fib/kernel` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/rsvpte/mpls-rsvp-te.md` | Decision: every node refreshes, not only the ingress | `internal/plugins/fib/kernel` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/system-architecture.md` | System RIB process boundary | `internal/component/sysrib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/testing/ci-format.md` | Syntax Overview | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/traffic/cos-dynamic.md` | Decisions | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/traffic/cos-plugin.md` | Decisions | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/traffic/cp-survival-2-copp-port179.md` | Decisions | `internal/component/firewall` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/vrrp/vrrp-first-hop-redundancy.md` | Why the codec was written from the RFC tables alone | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/vrrp/vrrp-macvlan-vmac-dataplane.md` | The problem | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/wire/attributes.md` | TL;DR (Read This First) | `internal/component/bgp/plugins/filter_community` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/wire/isis.md` | Layering | `internal/plugins/isis/cli` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/wire/nlri-bgpls.md` | MP_REACH next hop | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/wire/nlri-evpn.md` | Common Header | `internal/component/sysrib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/wire/nlri-flowspec.md` | Wire Format Overview | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/wire/nlri.md` | TL;DR (Read This First) | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/wire/ospf.md` | IPv4 transport | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/wire/ospfv3.md` | IPv6 transport | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/features/dns-resolver.md` | Configuration | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/bfd.md` | When to use it | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/command-catalogue.md` | How to read this | `internal/component/firewall` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/command-reference.md` | Conventions | `internal/component/iface/cmd` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/firewall.md` | Backend | `internal/component/firewall` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/isis.md` | Routing capabilities | `internal/plugins/isis` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/monitoring.md` | Live Peer Dashboard | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/mpls.md` | Enabling MPLS | `internal/plugins/fib/kernel` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/ospf.md` | Interface network types | `internal/plugins/fib/kernel` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/pppoe.md` | Architecture | `internal/component/iface/cmd` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/redistribution.md` | Route Filters | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/route-policy.md` | The shared `policy` root | `internal/component/sysrib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/bgp-policy.md` | Policy model | `internal/component/policy` | - | silent | Every section read (Policy model through Related guides): the page describes the `policy` root and the BGP chains that name its instances, filter outcomes, the shipped filter types, communities, redistribution and how to verify a policy. It says nothing of a plugin's `mandatory` value or of what happens when the `policy` plugin fails at start, and its `ze doctor` findings (`doctor-bgp-atomic-aggregate-policy`, `doctor-bgp-learned-export-no-policy`) are other checks this child leaves unchanged. Only the `policy` registration gains a declared word, which no sentence of the page describes |
| `docs/guide/static-routes.md` | Configuration | `internal/plugins/static` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/plugin-development/metrics.md` | Implementation Pattern | `internal/component/sysrib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/config/environment-block.md` | TL;DR | `internal/component/config` (anchored to `apply_env.go`, `loader.go`, `cli/register_artifact_directory.go`) | - | silent | Every section read (TL;DR, Sections, Retired Keys): the page maps the `environment { }` leaves to env vars through `ApplyEnvConfig`, says only `LoadConfig` writes them and `ReadConfig` (which `ze doctor` uses) writes nothing, and describes the live `backup/directory` leaf. The extended declaration step writes no env var and the check reads no `environment` leaf, so no sentence changes |
| `docs/architecture/config/environment.md` | Env Var Registry | `internal/component/config` (anchored to `apply_env.go`, `environment.go`, `artifact/directory.go`) | "The live plugin start and the declaration query both build the child environment through it" | agrees | Read Overview, Top-Level Variables, Forward Pool / Buffers, Plugin Start, Values ze could not use and Env Var Registry. The quoted sentence is why Task item 3 names the asking process for the could-not-ask row: the query's child environment is built from the environment of the process that asks (`queryChildEnv` through `env.ShellSafe`), the daemon or the operator's `ze doctor`. This child does not change that build, adds no env key, and the `env-values` check the page describes is untouched |
| `docs/architecture/diagnostics/path-mtu.md` | The reference address | `internal/component/config` (anchored to `apply_env.go`, `system/nameservers.go`) | - | silent | The anchored section (the `reference-address` leaf plumbed by `envPlumbingTable`, then the first name server through `system.NameServers`) describes `show mtu`'s reference address; the page's `doctor-mtu-local-state` section is another check. Nothing in it reads a plugin's declaration or `mandatory` value, and neither anchored file changes |
| `docs/architecture/config/change-file-structural-ops.md` | Change Files: structural operations | `internal/component/config` (the `// Design:` page of `change_file.go`, `edit_path.go`, `setparser_candidate.go` and their tests; anchored to them and to `tree.go`, `meta.go`, `serialize_set.go`, `setparser.go`, `setparser_meta.go`, `list_key.go`) | - | silent | Every section read (the shape, Why not decompose into leaf edits, Constraints): the page is the per-user change file's structural operations, replay, ownership and the candidate parser. The check reads a parsed tree and the declaration record; it writes no change file and edits no tree, so no sentence changes |
| `docs/architecture/config/deprecated-options.md` | Configuration Syntax Changes | `internal/component/config` (anchored to `cli/cmd_migrate.go`, `migration/migrate.go`, `loader.go`) | - | silent | Every section read (Compatibility rules, Unsupported ExaBGP extensions, Commands): the page is config syntax conversion and the unknown-field refusal. This child adds no config syntax (the `plugin { mandatory }` section is child 1's) and registers no conversion |
| `docs/architecture/appliance/remote-operations.md` | Live configuration upload | `internal/component/config` (anchored to `confirm/confirm.go`) | - | silent | Every section read: the bastion's image and config push, the SSH upload subsystem, the mutation owner and the confirm window (`Window.Stop`). A pushed config that writes `no` for a plugin is judged by the same `ze doctor` check as any other; nothing on the upload path changes |
| `docs/architecture/dns/as112.md` | YANG listener anchors must materialize in the Tree | `internal/component/config` (anchored to `listener.go`) | - | silent | Every section read: the AS112 zones, zone matching, listener anchors through `RegisterListenerDefault` and `CollectListenersWithDefaults`, the on-box carve-out and the review traps. No listener and no as112 registration changes here |
| `docs/architecture/plugin/component-boundaries.md` | The four components | `internal/component/config` (the `// Design:` page of `provider.go`) | - | silent | Every section read: the four `pkg/ze` interfaces, the deleted Bus, what the split buys and what it cost. `ConfigProvider` and the `pkg/ze` interfaces gain nothing; the new record lives in the config package's declaration step |
| `docs/architecture/appliance/device-config.md` | Device-side configuration: canonical source and legacy boot inbox | `internal/component/config` (anchored to `storage/pointer.go`, `storage/source.go`) | - | silent | Every section read: stored startup through `ReadConfigSource` and `ReadActiveConfig`, the legacy boot inbox and the health revert monitor. Nothing under `storage` changes |
| `docs/architecture/hub-api-commands.md` | Cross-subsystem references | `internal/component/config` (anchored to `yang/validator_instance.go`) | - | silent | Every section read: the retired text-line protocol, where each subject now lives (the five stages point at `process-protocol.md`), and the design-only leafref example over `ValidateReferences`. No reference validation changes |
| `docs/architecture/config/tokenizer.md` | Ze Implementation Notes | `internal/component/config` (anchored to `tokenizer.go`, `parser_comments.go`, `tree_comments.go`) | - | silent | The anchored section (Go Tokenizer, Comments) describes the single-pass scanner and comment attachment. This child adds no token, no grammar and no comment handling |
| `docs/architecture/aaa-tacacs.md` | The schema merge defect this work uncovered | `internal/component/config` (anchored to `schema.go`) | - | silent | The anchored section is the recursive `Define` merge of a nested container. This child adds no YANG module and no schema merge; the page's AAA doctor checks are other checks |
| `docs/architecture/dns/secure-transports.md` | DNSSEC is the RFC 4035 stub model | `internal/component/config` (anchored to `system/system.go`) | - | silent | The anchored section is the `dnssec-validation` leaf and its three modes. Nothing under `system` changes |
| `docs/architecture/plugin/feature-gates.md` | Naming a plugin the build left out | `internal/component/config` (the `// Design:` page of `compiled_out_root.go`; anchored to it and to `optional_provider.go`) | - | silent | Read the section whole with its two subsections (Refusing a root whose plugin is compiled out, Refusing a setting whose provider is compiled out). They describe the generated gated-plugin table, `KeywordHint` and `refuseAbsentOptionalProviders`; this child adds no gate, no `ConfigNeed` and no root. The page's statement that a plugin's registration is compiled out with it is what the check relies on: a plugin this build left out declares no essential service here, so the check reports nothing for it, and whether a `mandatory` entry may name such a plugin is child 1's validation |
| `docs/architecture/cli/error-surface.md` | A fix is framed for where the operator types it | `internal/component/config` (the `// Design:` page of `confirm/operator_error_test.go`; anchored to `edit_path.go`, `yang/refusal.go`) | - | silent | The anchored section frames an editor refusal's `cli.FixCommand` for the operator's position and quotes literal tokens through the shared config quoter. The warning is a `ze doctor` finding, not an editor refusal: its fix line is the statement from the root, `set plugin mandatory <name> yes` with the plugin's name filled in, and it adds no `FixCommand`, no correction placeholder and no refusal |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Decisions | `internal/component/config` (the `// Design:` page of `mask.go` and `mask_history_test.go`; anchored to them, `schema.go`, `storage/daemonroute/daemonroute.go`) | - | silent | Read the opening and the Decisions paragraphs that carry the anchors (masking on a display clone, `DisplayCommand*`, private-key scrubbing, the `content` keyword, refusals asking `redact.IsCredentialKeyword`, `daemonroute.CommandFix`). The warning prints a plugin name and a declared service word, neither a secret leaf nor a credential, and it reads no masked value |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Decisions | `internal/component/config` (anchored to `plugin_map.go`) | - | silent | The anchored paragraph says the IKE engine parses its delivered JSON through `config.TreeFromPluginMap`. Whether `ike` declares an essential service is not in this child's list (IPsec is not a service requirements 1, 4 and 5 name), and `plugin_map.go` does not change |
| `docs/architecture/resolve.md` | Where the files are read from | `internal/component/config` (anchored to `system/update.go`, `system/yang/ze-system-conf.yang`, `validators.go`) | - | silent | Read the anchored subsection (the `system rir delegation-source` URLs, `ValidateFetchURL`, `ValidateUpdateCheckURL`) and DNS Config. No validator, no `system` leaf and no fetch changes |
| `docs/architecture/bgp/on-demand-origination.md` | Constraints the code does not state | `internal/component/config` (anchored to `yang/command.go`) | - | silent | The anchored section is the announce command grammar and how `mergeYANGEntry` and `declaredContainerOrder` build a command node. This child adds no command and no YANG command module |
| `docs/architecture/web-components.md` | Decorators | `internal/component/config` (anchored to `yang/modules/ze-extensions.yang`) | - | silent | The anchored section is the `ze:decorate` extension and its registry. This child adds no YANG extension and no web field |
| `docs/guide/config-archive.md` | Configuration | `internal/component/config` (the `// Design:` page of `archive/archive.go`, `archive/doctor.go`, `archive/doctor_test.go`, `archive/register.go`, `archive/scheduler.go`, `validators_archive.go`) | - | silent | Every section read (Configuration with Fields, Location Schemes, Validation, Triggers and Filename Tokens; System Identity; CLI Usage; Editor Integration; Fan-Out Behavior; Pruning Old Archives; Change Detection; Examples, whose four examples are `system archive` blocks for a local copy on commit, a daily offsite upload with change detection, two destinations, and the headers an HTTP receiver gets, none of which writes a `plugin` section). The page is the `system archive` destinations, their validation and their two doctor codes (`doctor-archive-redirected`, `doctor-archive-scheduled-failed`). Nothing under `archive` changes, and the new check is registered in `internal/component/plugin/doctor`, not beside the archive checks |
| `docs/guide/logging.md` | Syslog facility and severity | `internal/component/config` (the `// Design:` page of `log_syslog_test.go`) | - | silent | Read the section the deriving test covers and Plugin Stderr Relay after it. The warning is a `ze doctor` finding, never a log line, and no log key, facility or relay changes |
| `ai/patterns/registration.md` | Doctor Check Registry | `internal/component/config` (the `// Design:` page of `loginservice/registry.go`) | "The component, backend, command, or plugin that owns the runtime dependency owns the check registration, check function, and unit test." | agrees | Read Plugin Registry (central), Login-Service Name Registry (the deriving file), Doctor Check Registry, Adding Something New and Invariants. The new check is registered with the doctor check registry by `internal/component/plugin/doctor`, the package of the `plugin` section whose value it judges, with its code metadata beside it (`doctorDiagnosticCodes`), as the section asks. The Plugin Registry field table is a selection (it lists neither `NeedsDataPlane` nor `ProgramsFIB`), and the declaration field is child 4's, so this child adds no row to it. The login-service registry is untouched |
| `docs/architecture/diagnostics/crash-capture.md` | The kernel half | `internal/component/config` (the `// Design:` page of `system/crashdump.go`, `system/crashdump_test.go`, `validators_crashdump_test.go`) | - | silent | Every section read. The kernel half, with its decisions and constraints, is what the `system crash-dump` files serve. The Go panic sections before it (The decisions, Constraints, Recovered panics) describe the runtime's crash output file armed at start and harvested by the next start, the `os.Stderr` relay to the real stderr and syslog, `crashlog.Exec` and `exitForced` draining it, the crash directory probe, session seeding, and the `taskguard` boundary whose recovered panic writes a log line, a counter, a crash record and a `doctor-internal-defect` report-bus event that `show doctor` lists under `recent-events`. The new warning is a `post-config` finding computed from the config and the declarations, never a report-bus event, and no sentence of these sections speaks of a plugin's `mandatory` value or of a plugin left out at start; nothing under `internal/core/crashlog` or `internal/core/taskguard` changes. The `crashes` plugin is not a plugin of an essential service in this child's list, its three doctor checks are other checks, and nothing under `system` changes |
| `docs/guide/operations.md` | Offline data access | `internal/component/config` (the `// Design:` page of `storage/cli/cmd_restore_full_owner_test.go`; anchored to `storage/pointer.go`, `storage/open.go`, `storage/tree.go`, `storage/cli/*`, `cli/cmd_validate.go`) | - | silent | Read the anchored sections: Store folder and ownership, Offline data access, Stopping, Upgrade and recover a standalone installation, Daemon Won't Start and Plugin Not Working. Stopping and Plugin Not Working describe a plugin failure at start and a `fatal` plugin, which child 1 changes; the warning this child adds exists before any failure, and `docs/guide/plugins.md`, "When a Plugin Fails", carries it (row above). No storage command changes |
| `docs/architecture/testing/runner-architecture.md` | Options | `internal/component/config` (the `// Design:` page of the `cli/validate_corpus_*_test.go` files; anchored to `cli/validate_corpus_test.go`, `cli/validate_corpus_browser_test.go`, `cli/validate_corpus_browser_graphical_replay_test.go`, `cli/validate_corpus_browser_supplied_replay_test.go`) | "The corpus starts no plugin, and a root absent from the joined schema still refuses validation." | agrees | Read the Options subsection of the web test format, which holds every anchor: the repository config corpus joins external fixture modules from registered metadata (`sweepExternalModules`, `publishSweepModules`) and replays browser loads. The corpus publishes its modules itself and starts no plugin, so the declaration step's new record (each answer's declared default and service, each failed probe's cause) adds nothing the corpus must supply, and no corpus test changes |
| `docs/contributing/testing.md` | The escalation ladder | `internal/component/config` (the `// Design:` page of `cli/validate_corpus_staged_topics_test.go`) | - | silent | The deriving test's header names "repository configuration coverage includes staged demo inputs", and no section of the page holds that subject: a search of the page for corpus, demo, repository config, declar, doctor, query, mandatory and publish finds no section on the config corpus, the declaration step or a doctor check. Read First-time setup, The escalation ladder, Component groups and Unit tests: the page is how to run tests. This child's tests run under that ladder and it changes no test infrastructure |
| `docs/architecture/cli/command-completion.md` | The producers | `internal/component/config` (the `// Design:` page of `cli/register_backup_flags.go`, `cli/register_inspection_flags.go`, `yang/cli/register_flags.go`; anchored to `yang/command.go`) | - | silent | The anchored section is how each surface's completion tree is produced and how `BuildCommandTree` carries `ze:hidden`. This child adds no command, no flag and no completion; `ze doctor` keeps its surface |
| `docs/architecture/web-interface.md` | Offline backup workspace | `internal/component/config` (the `// Design:` page of files under `artifact/` and of `cli/artifact_*.go`, `cli/register_artifact_*.go`, `lg_next_hop_ranges.go`; anchored to them, to `change_file.go`, `schema.go`, `leaf_value.go`, `cli/config_detached.go`, `cli/config_supplied.go`, `cli/register.go`, `cli/register_supplied_utilities.go` and files under `storage/` and `storage/cli/`) | - | silent | Every anchored section read: Offline backup workspace (the `artifact.Owner`, its backup directory, the system snapshot, the artifact config, import, restore, upload, edit, raw-key, check, repair and session commands, its quotas and the `doctor-backup-workspace-storage` event), Per-User Editor (per-user isolated editors, pending intent, discard and recovery, review, commit, the terminal, completion, supplied-file inspection, the streams and views), YANG Schema Integration (the schema node kinds the UI renders, union values), Starting the Web Server (web-only mode, its stop and recovery owner) and LG Named Next-Hop Ranges. None of them reads a plugin's `mandatory` value, an external plugin's declaration or the declaration step, and none describes `ze doctor` config-phase checks: the doctor codes the page names are report-bus events of the web server and the backup owner. The new check adds no page, form or command, and the extended step changes nothing the editor, the artifact owner or the looking glass calls |
| `docs/architecture/zefs-format.md` | Key Namespaces | `internal/component/config` (the `// Design:` page of `storage/pointer.go`, `storage/pointer_test.go`, `storage/statestore_test.go`, `storage/cli/cmd_integrity.go`, `storage/cli/main.go`, `storage/daemonroute/daemonroute.go`; anchored to them and to `storage/cli/data_rpc.go`, `storage/history_check.go`, `storage/import_config.go`, `storage/open.go`, `storage/salvage.go`, `storage/store.go`, `storage/tree.go`) | - | silent | Every anchored section read: Key Namespaces (the key table, the `ze data` daemon route through `storage/daemonroute`, the runtime-key commands and their refusals), Key Registry (`MustRegister`, `ValueMax`, the fleet and managed key families, the protected audit keys, command recall), Integrity checking and Integrity design decisions (`zefs.Check`, `Repair`, the tree walk, `ze data check` and `repair` on both routes, CRC32c, pwrite), and Runtime state through statestore after them. The one plugin row is `meta/plugin/last-stop`, the record the plugin server writes when ze stops itself because of a plugin and the next `ze doctor` reads; it belongs to the stop path, and this child's warning is computed from the config and the declarations, writes no key and reads none. No key, namespace or store operation changes |
| `docs/guide/authentication.md` | Weak passwords are named, never refused | `internal/component/config` (the `// Design:` page of `password_strength.go`, `mcp_exposure_test.go`, `cli/cmd_validate_mcp_test.go`; the page also anchors `password_hash.go`, `loader.go`, `loader_extract.go`, `validate_semantic.go`, `mask.go`, `stamp.go`, `loginservice/registry.go`, `infra/authz.go` and `storage/cli/main.go`) | - | silent | Every anchored section read: Diagnosing bootstrap credentials, Step 2 (declaring a user and `plaintext-password`), Migrated accounts keep their SHA-crypt hash, Weak passwords are named, never refused, Passwords in a config file, Step 3: reload, Login-service authorization, The stored hash is a credential only over a local connection, Remote management listener guard with its upgrade notes, Why two leaves instead of auto-detecting the format, and Notes on plaintext lifetime. The page is the users, their password hashes, the weak-password advisory, the login-service doors and the management listener guard, whose `ze doctor --json` and `ze config validate` report the same exposure offline and which leaves an exposed listener down at start under `doctor-service-not-started` while ze keeps running. None of it reads a plugin's `mandatory` value or a plugin's declaration, and this child changes no user, hash, door or listener; its warning is a `ze doctor` row of its own code beside these |
| `docs/architecture/storage-backends.md` | Opening and ownership | `internal/component/config` (the `// Design:` page of most files under `storage/` and `storage/cli/`, and of `cli/artifact_import.go`; anchored to them, to `artifact/` files and to `cli/cmd_diff.go`, `cli/cmd_edit.go`, `cli/cmd_show.go`, `cli/config_data.go`, `cli/artifact_restore.go`) | - | silent | The whole page read: the memory encoding, Opening and ownership, Keys and reads (the two lock spaces), Durable publication, Import and artifacts (seed import, daemon recovery, the import intent and replay, blobs, registered inspection inputs, restoring a config from an artifact, editing an uploaded backup), Renaming and Rolling back a stored configuration, and Version pointers and recovery (the boot record, content-addressed history). The page is the configuration store and its writers. Its one plugin sentence is the boot record's timing, moved after plugin startup so bgp's Stage 2 read of its marker does not wait on a slow disk, which this child leaves as it is. The check reads the config `runChecks` already loaded and the declarations, opens no store and writes no key, and the extended declaration step lives outside `storage/` |
| `docs/guide/config-editor.md` | Editor Commands | `internal/component/config` (the `// Design:` page of `cli/backup_flag.go`, `cli/cmd_import.go`, `cli/editor_stdin.go` and six `cli/*_test.go` files, and of `confirm/confirm.go`, `confirm/panic_guard.go`, `confirm/store.go`; the page also anchors `mask.go`, `change_file.go`, `meta.go`, `tree_restore.go`, `list_key.go`, `prune.go`, `serialize.go`, `tree.go`, `parser.go`, `yang/reference_instances.go` and files under `cli/` and `storage/`) | - | silent | The whole page read: Usage (the daemon-owned editor, command history, who may change the configuration), Editor Commands (with Structural operations appear in the diff, Secrets are masked on every display path, Commands run one at a time), Other Config Subcommands, Editing Modes, YANG Completion, Commit Confirmed, Rollback, Exit Codes and Example Workflow. Its "missing mandatory leaf" is a YANG leaf, not the `plugin { mandatory }` section. The one sentence this design must keep is in Editor Commands: a commit that validation refuses on warnings alone needs `commit now force`. The warning of this child is a `ze doctor` finding, never a commit validation issue, so a commit that writes `no` for an essential plugin is accepted by a plain `commit now`, as requirement 11 and Behavior to preserve require; `show \| errors` and `commit verify` do not list it. No editor command, mode, confirm window or rollback changes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ze doctor` with no daemon, and `ze show doctor` or `ze doctor` answered by the daemon.
- The config's `plugin { mandatory { <name> yes|no; } }` entries and its written endpoints.
- Each plugin's declaration of its essential service.

### Transformation Path
1. The doctor runner reaches the `post-config` phase with the parsed tree and calls the check.
2. The check collects every plugin whose value can be `no`: every compiled-in registration (a registration may declare the default `no` with nothing written, child 4 AC-20), and every external endpoint the config writes (its Stage 1 declaration may state `no` with nothing written, child 1 AC-9). Every name the section writes is one of these, because child 1's validator refuses any other name (its AC-2). The check holds no second list: the registry and the config's endpoints are the population.
3. For each, it asks child 1's one resolver for the value, the same function the boot and the reload ask: the written entry, else the default the registration or the Stage 1 declaration states, else `yes`. The check reads the section's text nowhere else. A value of `yes` ends the judgement of that plugin.
4. For a value of `no`, it reads the declared essential service: from the compiled registration the name resolves to, or, for an external program, from the declaration already read before any check ran. On the local route that is the record of the step `runChecks` calls before the parse (`config.PublishDeclaredSchemasForInspection`), which this child extends to keep each answer's declared default and service and each failed probe's cause; on the daemon route it is the Stage 1 declaration the daemon holds for the plugin it started (child 1 AC-9), or the left-out cause for an endpoint that never declared (child 1 AC-4). The check starts no program, so each external program is started at most once per `ze doctor`, by that step.
5. A plugin that declares a service yields one warning row. A plugin that declares none yields nothing. An external endpoint written `no` whose program could not be asked yields one warning row that says it could not be asked, with the cause the record holds and the process that asked: the operator's `ze doctor` process on the local route, the daemon on the daemon route, each with the user it runs as (AC-18). An external endpoint with nothing written whose program cannot be asked resolves to `yes` (child 1 AC-8, a plugin that failed before it declared anything), so this check yields nothing for it and never calls it set to `no`; its unreachable program is the finding of the existing `plugin-binaries` check (`doctor-plugin-missing`, `internal/component/plugin/doctor/register.go`) when the program is missing; a program that is present and does not answer fails at start, where its value `yes` stops ze (child 1 AC-8 and AC-3), which no `no` line hides.
6. The runner prints the rows with the others; a warning keeps the box ready.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Plugin ↔ plugin infrastructure | The essential-service field of the registration | No |
| External plugin ↔ doctor | The same field of the Stage 1 declaration, read once: by the step before the checks on the local route, by the daemon's start on the daemon route | No |
| Config step ↔ plugin doctor check | One accessor of the step's record in `internal/component/config`, which the plugin doctor package already imports (`check_dataplane_writer.go`) | No |
| Config ↔ doctor | The parsed tree in the check context | No |

### Changed-Wire Census

**Search evidence:** child 1's census (its "Changed-Wire Census") lists every writer and reader of the Stage 1 declaration and of the config section, from searches of `internal/`, `cmd/`, `pkg/`, `test/` and `docs/` for `declare-registration`, `failure-policy` and `DeclareRegistrationInput`; on 2026-11-30 a search for `sdk.Registration{` under the directories of `## Subsystems changed` found the writers this child changes, and a search of `internal/` for `QueryDeclaration` the query-mode reader and its callers (`queryExternalDeclarations` in `internal/component/config/declared_schemas.go`, reached from `PublishDeclaredSchemasForInspection` in `internal/component/doctor/doctor.go` and `internal/component/config/register_plugin_declarations.go`, and from `implied.go`; `queriedDeclarationRow` in `declarations.go`; the conformance checker). Positive control: the search finds the known writer in `internal/plugins/static`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Stage 1 declaration (JSON) | writer | The `sdk.Registration` of each plugin of the AC-11 table, run external | one `sdk.Registration{` in each directory | Change: each states in `essential-service` the same service as its `registry.Registration` |
| Stage 1 declaration (JSON) | writer | Every other plugin of the tree, the Python plugin of `test/plugin/filter-wire-python-plugin.ci`, third-party plugins | child 1's census | Preserve: the field is optional and absent reads as not essential |
| Stage 1 declaration (JSON) | reader | The daemon's Stage 1 readers, `registrationFromRPC` and `readEarlyDeclaration` | child 1's census | Preserve: child 1 carries the field into the registration |
| Stage 1 declaration (JSON) | reader | Query mode, `plugin.QueryDeclaration`, called by the declaration step `queryExternalDeclarations` | `internal/component/plugin/declarations.go`, `internal/component/config/declared_schemas.go` | Preserve the reader and its one call per program; the step keeps the two declared fields and a failed probe's cause, and the new check reads that record, never calling the reader again |
| Config file | writer | The operator, the editor's `set`, the configs in the repository | child 1's census: no config in the repository holds a `plugin` section | Preserve: this child writes and converts nothing |
| Config file | reader | The new check, through child 1's resolver of a plugin's value | child 1's Data Flow step 3 | Preserve: no new reader of the section's text |

### Integration Points
- `diagnostic.RegisterDoctorCheck` - the check's registration.
- Child 1's resolver of a plugin's value - the one place the value is asked.
- `registry.Lookup` - the declared service of a compiled-in plugin.
- The accessor of the declaration step's record (`internal/component/config`) on the local route, and the daemon's registration of a started external plugin on the daemon route - the declared default, the declared service and a failed probe's cause of an external endpoint.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The value comes from the resolver the boot uses |
| No unintended coupling (components stay isolated) | Yes | The doctor package already imports the registry, the plugin package and the server; no plugin is imported |
| No duplicated functionality (extends existing, does not recreate) | Yes | One more `post-config` check in the package that owns the section |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No hot path is touched |
| Registration over hardcoding, outbound | Yes | Each plugin declares its service in its own registration |
| Registration over hardcoding, inbound | Yes | Asked of the check: a plugin arrives and nobody edits the check. It warns when that plugin declares a service and stays silent when it declares none. The service's name in the message is the declared word, so no table of services exists |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Child 4 lands the two fields and the comparison of the two declarations, and child 1 one exported resolver of a plugin's value | Child 4's Subsystems; child 1's Data Flow step 3 | This child cannot start; a missing field is asked of child 4 and the resolver's export of child 1, never copied here | The closures of children 4 and 1 | unvalidated |
| A-2 | The message prints the declared essential-service word inside a fixed sentence, and no second declared text exists | Decided here, by the simplest correct form (Key Design Decisions, "The declared word is printed inside a fixed sentence"): child 4's AC-22 bounds the word (lower-case letters, digits and hyphens, starting with a letter, at most 32 characters) and refuses any other at Stage 1, so it is safe to print; the fixed sentence says the consequence ("the router runs without that service") for every service alike, so a second text would add one more operator-visible declared text to bound and check (`ai/rules/plugins.md`, Directives) and one more Stage 1 field, and say nothing the sentence does not | A service word reads poorly in the sentence: the word is the plugin's own, corrected in its registration, never by a second field | The unit test of AC-10 asserts the sentence with the word of two plugins; the judge reads before and after example 1 | confirmed |
| A-3 | The record the declaration step leaves is current when the `post-config` check reads it, on both routes: offline, `runChecks` calls `PublishDeclaredSchemasForInspection` for the same config before any parse, in the same process, and `declaredStep` is that process's record; in the daemon the step queries nothing and the check reads the daemon's registration of each external plugin it started (child 1 AC-9) | `internal/component/doctor/doctor.go` (the call before `ParseTreeForValidation`); `publishDeclaredSchemas` fills `declaredStep` only when `!yang.ModuleSetFixed()`; child 1 AC-9 | On the local route a process that fixed its module set before `runChecks` (another command in the same process) holds a record of another config: the accessor answers per endpoint by its config block (the `PluginConfig` the step keyed it by), and an endpoint the record does not hold is reported as not asked, never as not essential | `TestEssentialExternalReadsStepRecord`, and `TestEssentialCheckStartsNoProgram`, written first | unvalidated |
| A-4 | Every plugin of the AC-11 table has its Stage 1 declaration in the directory of its registration | The search of 2026-11-30 | One more Subsystems row | The search, repeated at implementation | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A new `filter_*` plugin is added and declares nothing, so `no` for it warns nobody | A filter plugin in the tree with no essential service | `ai/patterns/plugin.md` and `ai/doors/bgp-plugins.md` state the declaration; the per-package test of AC-11 is the model the new plugin copies. No central test lists the filters, by the ruling |
| R-2 | A plugin's two declarations disagree, so the warning differs between a compiled-in and an external run | `./le plugin declarations check` red | Child 4's comparison refuses it; AC-11 asserts both in each package |
| R-3 | An external program cannot be asked (missing binary), and its `no` is read as "not essential" | A silent doctor on a config naming a missing program | AC-18: for an endpoint written `no` the check says it could not ask, under the same code; it never answers "not essential" for a plugin it did not read. An endpoint with nothing written resolves to `yes` (child 1 AC-8), so no warning depends on its declaration and the check never calls it set to `no` |
| R-7 | The check judges only the names the section writes and misses a compiled-in plugin whose registration declares the default `no` with nothing written (child 4 AC-20 allows it) | A registration declaring `no` and a service, and no row | Data Flow step 2: the population is every registration and every written endpoint, and `TestEssentialCompiledInDeclaredNoWarns` sets such a registration in a registry snapshot |
| R-4 | The check and the boot resolve a value differently | A warning for a plugin the boot treats as `yes` | One resolver (A-1) |
| R-5 | The check queries a program the step already queried, so one `ze doctor` starts each external program twice and the two answers can differ (a program that answered once and timed out the second time) | A second `QueryDeclaration` call reachable from the check, or a program started twice in one run | The check starts no program: it reads the step's record on the local route and the daemon's registration on the daemon route (Data Flow step 4). `TestEssentialCheckStartsNoProgram` points the endpoint's run string at a program that counts its starts and asserts one start per `ze doctor` run |
| R-8 | The step's inspection form keeps dropping a failed probe's cause, so the could-not-ask row has no reason to print | A could-not-ask row with an empty reason | The extension records the cause `queryFailureCause` or the refusal already builds for the fail-closed form, beside the endpoint; `TestInspectionStepKeepsFailedProbeCause` (in `internal/component/config`) asserts it for a missing program and a refused declaration |
| R-6 | The warning is raised for a service a build compiled out | A warning naming a plugin the build lacks | Child 1 refuses the entry at commit (its R-4), so the check never sees it; on a hand-edited file the dropped section leaves nothing to warn about |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A missing warning, or a warning for a plugin that is not essential. Neither changes what ze does at boot |
| How is it reverted? | A revert of the implementation commits; nothing is stored |
| Who else touches this path? | The registrations of the plugins of the AC-11 table (one field each), the doctor package of the plugin infrastructure, and the declaration step of `internal/component/config`, whose other callers (`SchemaWithDeclaredPlugins`, `PublishDeclaredSchemas`, `show plugin declarations` through `register_plugin_declarations.go`, the implied report through `implied.go`) keep their answers: the record gains fields and the fail-closed form still refuses |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `plugin { mandatory { firewall no; } }` committed, then `ze doctor` with no daemon | → | the essential-service check on the local route | `test/plugin/mandatory-essential-no-doctor.ci` |
| The same config running, then `ze show doctor` | → | the same check on the daemon route | `test/plugin/mandatory-essential-no-doctor.ci` |

## Acceptance Criteria

The ids AC-10 and AC-11 are those of the design of commit 7114ff7df0, kept so
a citation of one still finds it. AC-18 and AC-19 are new in this child.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-10 | The value of a plugin that declares an essential service is `no`, as child 1's one resolver answers it: a written `no` entry; the declared default `no` of a compiled-in registration with nothing written (child 4 AC-20); or the declared default `no` of an external program with nothing written (child 1 AC-9) | `ze doctor` with no daemon, and `ze doctor` and `ze show doctor` answered by the daemon, each report one warning per such plugin under `doctor-plugin-essential-not-mandatory`: the plugin, the service it declares, that ze starts without it when it fails at start so the router may run without that service, and as the fix, alone on its line, the command that restores it, `set plugin mandatory <name> yes`, with the name filled in (the set form child 2's AC-27 prints, which loads when pasted into the editor and committed). `ze doctor` exits 0. Once the value is `yes` the row is gone | A `no` for a plugin that declares no essential service (RPKI, BMP) raises no warning: the ruling warns for the named services only. A plugin whose value is `yes` raises none whatever it declares |
| AC-11 | Each plugin of the table below | Its `registry.Registration`, and its `sdk.Registration` when run external, declare the essential service of the table. A test in the plugin's own package asserts both | A plugin outside the table declares none. Choice C-6 decides whether the borderline plugins join the table |
| AC-18 | An external endpoint written `no` whose program cannot be asked for its declaration (missing, not executable, no declaration within the query budget, a declaration the decoder refuses) | One warning under the same code names the process that tried to ask and the user it runs as (on the local route the operator's `ze doctor` process, which asked in the declaration step before the checks; on the daemon route the ze daemon, which tried at start), says that it could not ask the program of that plugin whether it provides an essential service, with the reason the record holds (`QueryDeclaration`'s exit and cause, or the decoder's or Stage 1's refusal, on the local route; the left-out cause on the daemon route), that whether a program can be run depends on the process that runs it, that it is set to `no` so if it does provide one the router may run without it when it fails at start, and as the fix, alone on its line, `ze show plugin conformance run "<run string>"` with the endpoint's run string, which names what the program does wrong in declare mode | An endpoint written `yes` gets no row of this check whatever the step's record holds for it (the step asks every written endpoint for its schema, and its inspection form skips a program that fails without a finding of its own): its value is known and no warning depends on its declaration. An endpoint with nothing written whose program cannot be asked resolves to `yes` (child 1 AC-8), so this check gives it no row and never says it is set to `no`: a missing program is already `doctor-plugin-missing`, and a program present that does not answer stops ze at start under its value `yes` |
| AC-19 | The pages that describe the checks and the declaration | `docs/architecture/doctor-and-health-checks.md` ("Plugin lifecycle checks") describes the check and its code; `docs/guide/plugins.md` shows the warning beside the `no` example; `ai/patterns/plugin.md` says a plugin of an essential service declares it; `docs/architecture/plugin/plugin-relationships.md`, "1. System Plugins", gains an `Essential service` row in the field tables of `bgp`, `interface`, `rib` and `fib-kernel`, and of any plugin C-6 adds that has a table there; `docs/architecture/isis/isis-4-component-config.md`, "Decision: registration, never a switch", names the essential service `igp` among the fields of the `isis` registration; `docs/architecture/hub-architecture.md`, "2. Plugins Define Their Own Schema", says that with no daemon the step starts each declared external program in query mode and keeps each answer's declared default and service and each failed probe's cause, and the doc comments of `SchemaWithDeclaredPlugins` and of the step's call in `runChecks` say the same | The Stage 1 field's own description in `docs/plugin-development/protocol.md` is child 4's (its AC-24) |

**The plugins of AC-11** (the registration names and directories found on 2026-11-30):

| Service of the ruling | Declared word | Plugin (registration name) | Directory |
|-----------------------|---------------|----------------------------|-----------|
| The interfaces | `interfaces` | `interface` | `internal/component/iface` |
| The firewall | `firewall` | `firewall` | `internal/component/firewall` |
| The FIB | `fib` | `fib-kernel` | `internal/plugins/fib/kernel` |
| The FIB | `fib` | `fib-vpp` | `internal/plugins/fib/vpp` |
| The RIB | `rib` | `rib` | `internal/component/sysrib` |
| The RIB | `rib` | `bgp-rib` | `internal/component/bgp/plugins/rib` |
| The IGPs | `igp` | `ospf` | `internal/plugins/ospf` |
| The IGPs | `igp` | `isis` | `internal/plugins/isis` |
| BGP | `bgp` | `bgp` | `internal/component/bgp/plugin` |
| Static routes | `static-routes` | `static` | `internal/plugins/static` |
| The BGP filters | `bgp-filter` | `bgp-filter-aspath` | `internal/component/bgp/plugins/filter_aspath` |
| The BGP filters | `bgp-filter` | `bgp-filter-aspath-length` | `internal/component/bgp/plugins/filter_aspath_length` |
| The BGP filters | `bgp-filter` | `bgp-filter-community` | `internal/component/bgp/plugins/filter_community` |
| The BGP filters | `bgp-filter` | `bgp-filter-community-match` | `internal/component/bgp/plugins/filter_community_match` |
| The BGP filters | `bgp-filter` | `bgp-filter-family` | `internal/component/bgp/plugins/filter_family` |
| The BGP filters | `bgp-filter` | `bgp-filter-irr` | `internal/component/bgp/plugins/filter_irr` |
| The BGP filters | `bgp-filter` | `bgp-filter-modify` | `internal/component/bgp/plugins/filter_modify` |
| The BGP filters | `bgp-filter` | `bgp-filter-path-asn` | `internal/component/bgp/plugins/filter_path_asn` |
| The BGP filters | `bgp-filter` | `bgp-filter-prefix` | `internal/component/bgp/plugins/filter_prefix` |
| The BGP filters | `bgp-filter` | `bgp-filter-remove-private-as` | `internal/component/bgp/plugins/filter_remove_private_as` |
| The BGP filters, run on Loc-RIB import chains | `route-filter` | `policy` | `internal/component/policy` |

`fib-vpp` declares the service like the kernel writer: the declaration states
what the plugin is, and it presents VPP as nothing (VPP stays unsupported in
the first release).

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 4 | Sets the firewall optional and asks doctor, before and after starting ze | written entry → resolver → declared service → warning row, on the local and the daemon route | `mandatory-essential-no-doctor.ci` |

Story 4 keeps its number from the parent design.

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestEssentialNoWarnsPerPlugin` | AC-10: two essential plugins written `no` give two rows, each with its plugin, its service inside the fixed sentence, and the fix line `set plugin mandatory <name> yes` | |
| `TestNonEssentialNoDoesNotWarn` | AC-10: a `no` for a plugin that declares no service gives no row | |
| `TestEssentialYesDoesNotWarn` | AC-10: an essential plugin written `yes`, and one with nothing written whose default is `yes`, give no row | |
| `TestEssentialCompiledInDeclaredNoWarns` | AC-10: a compiled-in registration (in a `registry.Snapshot` restored in `t.Cleanup`) that declares the default `no` and a service warns with nothing written | |
| `TestEssentialExternalDeclaredNoWarns` | AC-10: an external program that declares `no` and a service warns with nothing written | |
| `TestEssentialExternalReadsStepRecord` | AC-10, A-3: on the local route the check takes an external endpoint's declared default and service from the declaration step's record, and an endpoint the record does not hold is reported as not asked | |
| `TestEssentialCheckStartsNoProgram` | R-5: a `ze doctor` run over a config with one external endpoint written `no` starts its program once, in the step, and the check starts none | |
| `TestEssentialExternalUnaskedSaysSo` | AC-18: an endpoint written `no` whose program is missing gives the could-not-ask row, naming the process that asked and its user, with the record's reason and the conformance command as its fix; the local-route form names the `ze doctor` process and the daemon-route form names the daemon | |
| `TestInspectionStepKeepsDeclaredFields` (in `internal/component/config`) | The inspection form of the step keeps, per answered endpoint, the declared default and essential service | |
| `TestInspectionStepKeepsFailedProbeCause` (in `internal/component/config`) | R-8: the inspection form keeps the cause of a missing program and of a refused declaration, and still does not abort | |
| `TestEssentialExternalUnaskedUnwrittenNoRow` | AC-18 survivor: an endpoint with nothing written whose program is missing gives no row of this check, and no row says it is set to `no` | |
| `TestEssentialCheckWithoutTreeSaysSo` | The check given no parsed tree answers that it did not check, as its siblings do | |
| One `TestRegistrationDeclaresEssentialService` in each directory of the AC-11 table | AC-11: the registration and the Stage 1 declaration both state the table's word | |
| The package's code-metadata test (`doctor_codes_test.go`), which reads the registered codes | The new code has its metadata | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| none | N-A: the feature takes no numeric input | N-A | N-A | N-A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `mandatory-essential-no-doctor` | `test/plugin/` | `firewall no;` and `bgp-rpki no;` commit; `ze doctor` with no daemon warns for the firewall alone and exits 0; with ze running `ze show doctor` gives the same row; after `firewall yes;` is committed the row is gone | |

## Subsystems changed
- `internal/component/plugin/doctor` - the config-phase check, its registration, the code `doctor-plugin-essential-not-mandatory` and its metadata.
- `internal/component/config` - the step that queries each written external endpoint before any check (`PublishDeclaredSchemasForInspection`, `queryExternalDeclarations`) keeps, per endpoint it asked, the declared default and essential service of an answer and the cause of a failed probe, and one accessor answers that record; today the step keeps only the names it queried and drops a failed probe.
- `internal/component/iface` - the `interface` plugin declares `interfaces`.
- `internal/component/firewall` - the `firewall` plugin declares `firewall`.
- `internal/component/sysrib` - the `rib` plugin declares `rib`.
- `internal/plugins/fib/kernel` - `fib-kernel` declares `fib`.
- `internal/plugins/fib/vpp` - `fib-vpp` declares `fib`.
- `internal/plugins/ospf` - `ospf` declares `igp`.
- `internal/plugins/isis` - `isis` declares `igp`.
- `internal/plugins/static` - `static` declares `static-routes`.
- `internal/component/bgp/plugin` - `bgp` declares `bgp`.
- `internal/component/bgp/plugins/rib` - `bgp-rib` declares `rib`.
- `internal/component/bgp/plugins/filter_aspath` - declares `bgp-filter`.
- `internal/component/bgp/plugins/filter_aspath_length` - declares `bgp-filter`.
- `internal/component/bgp/plugins/filter_community` - declares `bgp-filter`.
- `internal/component/bgp/plugins/filter_community_match` - declares `bgp-filter`.
- `internal/component/bgp/plugins/filter_family` - declares `bgp-filter`.
- `internal/component/bgp/plugins/filter_irr` - declares `bgp-filter`.
- `internal/component/bgp/plugins/filter_modify` - declares `bgp-filter`.
- `internal/component/bgp/plugins/filter_path_asn` - declares `bgp-filter`.
- `internal/component/bgp/plugins/filter_prefix` - declares `bgp-filter`.
- `internal/component/bgp/plugins/filter_remove_private_as` - declares `bgp-filter`.
- `internal/component/policy` - `policy` declares `route-filter`.

The registration type itself (the registry package and the public `rpc`
package) is child 4's and is not changed here. Under choice C-6, option (c)
adds the directories of `firewall-domain`, `firewall-irr` and `iface-dhcp`,
and option (b) those and the directories of every other plugin of its table.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | The section is child 1's |
| YANG validation constraints | No | Child 1's |
| YANG custom validators | No | Child 1's; `no` for an essential plugin is accepted |
| CLI commands/flags | No | No command is added; `ze doctor` and `ze show doctor` gain a row |
| CLI grammar (keyword before value) | N-A | No command is added |
| Editor autocomplete | No | Child 1's |
| Functional test for new RPC/API | Yes | `test/plugin/mandatory-essential-no-doctor.ci` |
| Pipe completeness | N-A | No command output is added |
| Env var registration | No | None is added |
| Doctor check for runtime dependencies | N-A | No file, socket, port or kernel dependency is added |
| Doctor code per problem class | Yes | An essential plugin whose value is `no`, and an external endpoint written `no` whose program cannot be asked: `doctor-plugin-essential-not-mandatory`, `post-config` phase, warning, in the doctor package of the plugin infrastructure |
| Prometheus counters/metrics | No | A config fact, not an event |
| BGP family surface | N-A | No family, capability or attribute |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope changed? | Yes | The plugin-infrastructure feature page under `features/`, with child 1 |
| 2 | Config syntax changed? | No | Child 1's |
| 3 | CLI command added/changed? | No | none |
| 4 | API/RPC added/changed? | No | none |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md`: the warning beside the `no` example |
| 6 | Has a user guide page? | Yes | `docs/guide/plugins.md` |
| 7 | Wire format changed? | No | The Stage 1 field is child 4's |
| 8 | Plugin SDK/protocol changed? | No | Child 4's; `ai/patterns/plugin.md` gains the declaration a plugin of an essential service owes |
| 9 | RFC behavior implemented? | No | none |
| 10 | Test infrastructure changed? | No | none |
| 11 | Affects daemon comparison? | No | none |
| 12 | Internal architecture changed? | Yes | `docs/architecture/doctor-and-health-checks.md`, "Plugin lifecycle checks"; `docs/architecture/plugin/plugin-relationships.md`, "1. System Plugins": an `Essential service` row in the field tables of `bgp`, `interface`, `rib` and `fib-kernel`; `docs/architecture/isis/isis-4-component-config.md`, "Decision: registration, never a switch": the `igp` field of the `isis` registration; `docs/architecture/hub-architecture.md`, "2. Plugins Define Their Own Schema": what the step queries offline and keeps (AC-19) |
| 13 | Route metadata keys? | No | none |
| 14 | Prometheus counters? | No | none |
| 15 | Registered plugin, command, capability or inventory changed? | Yes | The doctor code inventory: one code added |
| 16 | Changed source files referenced by doc source anchors? | Yes | Derived at implementation by `./le spec citation anchors` |
| 17 | Existing docs show examples for this area? | Yes | `ai/doors/bgp-plugins.md`: a new filter plugin declares the service (R-1) |

## Design presentation

### What changes

Each plugin of an essential service says so in its own registration: the
interface plugin, the firewall, the two FIB writers, the system RIB and BGP's
RIB, OSPF, IS-IS, BGP, static routes, the ten BGP filter plugins and the
`policy` plugin that runs their Loc-RIB evaluators. `ze doctor` gains one
check. For every such plugin whose value under `plugin > mandatory` is `no`
(written, or the default a registration or an external program declares), it
prints one warning that names the plugin and the service, says the router may
come up without it, and gives the command that makes the plugin mandatory
again. The commit that writes `no` is
still accepted, `ze doctor` still exits 0, and the warning stays until the
value is `yes`. Nothing lists the essential plugins: the check reads what
each one declares. An external program is asked once: the step that already
queries each external endpoint before `ze doctor` runs its checks now keeps
what the program declared, or why it could not be asked, and the check reads
that. When a program could not be asked, the warning names the process that
tried, because a program one user may run can fail for another.

### Before and after

1. **`firewall no;` is committed, then `ze doctor`** (no daemon, or answered by the daemon). Before: nothing. After, one row:
   `WARN  [doctor-plugin-essential-not-mandatory] plugin firewall is set to no under plugin > mandatory. It provides an essential service (firewall): if it fails at start, ze starts without it and the router runs without that service.`
   `      fix: set plugin mandatory firewall yes`
2. **`bgp-filter-prefix no;` and `bgp-rpki no;` are committed.** After: one row for `bgp-filter-prefix`, with `(bgp-filter)` as the service; none for `bgp-rpki`, which the ruling makes additional.
3. **`firewall yes;` is committed, or the line is removed.** After: the row is gone.
4. **A plugin declares an essential service and the default `no`, and the config writes nothing for it**, whether it is compiled in (child 4 AC-20) or an external program (child 1 AC-9). After: the same row, for that plugin's name, worded "its value under plugin > mandatory is no" in place of "is set to no".
5. **An external endpoint `myfilter` is written `no` and its program is not installed, then `ze doctor` with no daemon.** After: `WARN  [doctor-plugin-essential-not-mandatory] this ze doctor process, running as user alice, could not ask the program of plugin myfilter whether it provides an essential service: <the reason the declaration step recorded, the text QueryDeclaration answers for a run that never started>. Whether the program can be run depends on the process that runs it. It is set to no under plugin > mandatory, so if it provides one, the router runs without that service when it fails at start.`
   `      fix: ze show plugin conformance run "/usr/local/bin/myfilter"`
   With ze running, `ze show doctor` gives the same row opening `the ze daemon, running as user ze, could not ask`, with the cause the daemon recorded when it left the plugin out. The two can differ: a program only `alice` may execute answers her `ze doctor` and fails in the daemon, and each row says which process measured.
   With nothing written for `myfilter`, this check prints nothing: its value is `yes` (child 1 AC-8), and the missing program is the existing `doctor-plugin-missing` row.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Each essential plugin declares its own `registry.DoctorCheckDef` that warns about itself | Twenty copies of one check and one message, and an external program would need a check of its own. It builds beside the declaration child 4 adds instead of reading it |
| The check holds the list of essential plugins | The ruling forbids it ("no central list names them"), and a new filter plugin would need an edit to the check |
| Refuse the commit | Requirement 11: Thomas chose the warning |
| A second declared field with the consequence in words ("the router runs unfiltered") | One more field on the wire and one more declared text to bound for one sentence. The declared word in a fixed sentence says the same; A-2 records the decision |
| Judge only the names the section writes, plus external endpoints | Misses a compiled-in registration that declares the default `no` (child 4 AC-20); the population is every registration and every written endpoint, each asked of child 1's resolver |
| Derive "essential" from what the plugin already declares (`ProgramsFIB`, `FilterTypes`) | Covers the FIB and the filters only, and makes a second meaning of fields that decide other things |
| The check queries each external endpoint itself, in query mode | `runChecks` already queries every written external endpoint once, before any check, through `config.PublishDeclaredSchemasForInspection`. A second query starts each program twice per `ze doctor`, and its answer can differ from the one the schema was published from. The step keeps what the check needs instead |
| Read the external declaration from the daemon on the local route too | The local route answers when no daemon runs; the step's record is the declaration this very process read |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-6 | Which borderline plugins declare an essential service, and so are warned about when set to `no`. The table below names each one and what the router loses when it is left out. Example: an operator's firewall table `edge` drops traffic from the prefixes an IRR AS-SET lists, a set `firewall-irr` fills, and the same table holds his other rules for that port. He writes `firewall-irr no;` so a broken IRR cache never stops the boot. Months later the plugin fails at start: ze starts and the firewall plugin runs, but no owner registers the IRR set, so the firewall holds the whole `edge` table back (`dropTablesMissingAProvidedSet`, `docs/architecture/firewall/firewall-irr.md`, "One table waits for a set nobody has registered yet"): none of `edge` is programmed, every rule of it included, and the traffic it filters passes unfiltered, while his other tables are programmed and one WARN line says `table held back`. Under (a) `ze doctor` never warned him about that line; under (b) and (c) it warned from the day he wrote it | (a) none of them: the warning stays on the plugins the ruling names; (b) all of the table; (c) recommended: the three whose absence changes what the firewall admits or whether the box has an address, `firewall-domain`, `firewall-irr` and `iface-dhcp`. `firewall-irr` and `firewall-domain` are to the firewall what `filter_irr` is to BGP, which requirement 5 already makes essential; a router whose uplink address comes from DHCP is unreachable without `iface-dhcp` | |

**The borderline plugins of C-6:**

| Plugin | What it does | What the router loses when it is left out | (c) |
|--------|--------------|-------------------------------------------|-----|
| `firewall-domain` | Fills firewall address groups from DNS names | No domain set is registered, so each firewall table whose rule names a domain group is held back whole: none of that table is programmed and the traffic it filters is not filtered; the other tables are programmed (`dropTablesMissingAProvidedSet`; `firewall-domain-group.md`, "A group that never resolved is refused at commit") | essential (`firewall`) |
| `firewall-irr` | Fills firewall prefix lists from IRR data | No IRR set is registered, so each firewall table whose term names an ASN or AS-SET is held back whole: none of that table is programmed and the traffic it filters is not filtered; the other tables are programmed (`dropTablesMissingAProvidedSet`; `firewall-irr.md`, "One table waits for a set nobody has registered yet") | essential (`firewall`) |
| `iface-dhcp` | DHCP client of the interfaces | An interface configured by DHCP has no address | essential (`interfaces`) |
| `iface-ra` | Sends IPv6 Router Advertisements on a LAN | Hosts behind the router lose IPv6 autoconfiguration; the router itself is reachable | not essential |
| `flowspec-firewall` | Turns BGP FlowSpec routes into firewall rules | Mitigation rules learned from BGP are not installed; the configured firewall holds | not essential |
| `bgp-adj-rib-in` | Stores received routes for replay | Replay of received routes; BGP and best path run | not essential |
| `connected` | Offers connected prefixes for redistribution | Connected prefixes are not redistributed; forwarding is unchanged | not essential |
| `redistribute-orchestrator` | Passes route events between protocols | No redistribution between protocols; each protocol runs | not essential |
| `fib-dummy` | Holds routes in memory and programs no data plane, by the operator's choice | Nothing is forwarded with or without it | not essential |
| `fib-p4` | FIB writer for a P4 switch, with no data plane yet | Nothing a first-release router forwards with | not essential |
| `irr` | The IRR data owner behind `filter_irr` and `firewall-irr`: fetches, schedules and stores the IRR prefix lists they enforce (`internal/plugins/irr`). It is not itself a filter, so requirement 5 does not name it | Both consumers name it in `Dependencies` (`bgp-filter-irr` and `firewall-irr` registrations), so a failed `irr` takes a dependent whose value is `yes` down with it and refuses the boot (child 1 AC-5); the router comes up without IRR filtering only when the consumer is `no` too, which the consumer's own row already warns about | not essential |
| `kernel` | Redistributes externally installed kernel routes (DHCP, PPP, manual) into BGP | Those routes are not redistributed; forwarding is unchanged | not essential |
| `routing-table` | Named routing table registry: maps names to kernel table IDs | A config that names a routing table cannot resolve it; the main table is unaffected | not essential |
| `policy-routes` | Policy-based routing: nftables packet marking and `ip rule` table selection | Traffic the policy would steer follows the main table instead; the firewall itself holds | not essential |

The "loses" column is read from each plugin's registered description and
dependencies, not from a run with the plugin left out; the implementation
confirms a row before a plugin of option (c) declares its service.

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the check is registered with its code and metadata and answers for one plugin whose registration a test sets essential.
   - Tests: `TestEssentialNoWarnsPerPlugin`, `TestNonEssentialNoDoesNotWarn`, `TestEssentialYesDoesNotWarn`, `TestEssentialCheckWithoutTreeSaysSo`
   - Verify: AC-10 for compiled-in plugins.
2. **Phase: External programs** -- the declaration step keeps each answer's declared default and service and each failed probe's cause, with one accessor; the check reads that record on the local route and the daemon's registration on the daemon route, and gives the row for a program that could not be asked, naming the process that asked. `hub-architecture.md` and the two stale doc comments are corrected in this phase.
   - Tests: `TestInspectionStepKeepsDeclaredFields`, `TestInspectionStepKeepsFailedProbeCause`, `TestEssentialExternalDeclaredNoWarns`, `TestEssentialExternalReadsStepRecord`, `TestEssentialCheckStartsNoProgram`, `TestEssentialExternalUnaskedSaysSo`
   - Verify: AC-10 for external programs, AC-18; A-3 settled.
3. **Phase: Declarations** -- each plugin of the AC-11 table states its service in both declarations, with its test; the plugins C-6 adds follow the same step.
   - Tests: the per-package `TestRegistrationDeclaresEssentialService`; `./le plugin declarations check`
   - Verify: AC-11.
4. **Phase: End to end and pages** -- the functional test, and each page of AC-19 in the phase that makes it wrong; this phase checks none is left.
   - Tests: `mandatory-essential-no-doctor`
   - Verify: AC-10 on both routes, AC-19.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| No central list | No file outside a plugin's own package names that plugin to make it essential, the check and its tests included |
| One resolver | The check asks child 1's function for the value and reads the section's text nowhere else |
| Both transports | A plugin run external declares the same service as compiled in |
| Refuse by default | A plugin the check could not read is reported as not read, never as not essential |
| The message | Problem, why, then the fix alone on its line, and the fix commits when pasted |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The check on both routes | `mandatory-essential-no-doctor`, run by the main thread |
| The declarations | The per-package tests and `./le plugin declarations check` |
| The code's metadata | `ze show diagnostic doctor-plugin-essential-not-mandatory` in the functional test |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Silent exposure | Any path on which an essential plugin set to `no` produces no row: an unread declaration, an alias endpoint, a tree that was not parsed |
| External declaration | An external program's declaration changes only its own row |
| Query mode | The check starts no program; the one declare-mode start per external program stays the declaration step's, never a run loop |
| Process named | The could-not-ask row names the process that asked and its user, and never states the other route's answer |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Child 4's fields or child 1's resolver are not as A-1 assumes | Back to that child; nothing is copied here |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The ruling's essential services no longer decide anything at boot (requirement 10). Their only remaining effect is this warning, so the declaration is information for the operator and never a guard.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| One check in the package that owns the `plugin` section | A check per essential plugin | One message, one code, and an external program is covered with no code of its own |
| The check asks child 1's resolver for the value | Read the written entries only | A declared default of `no` must warn too (child 1 AC-9), and the boot and the warning must agree |
| The declared word is printed in the message | A table of services in the check | No central enumeration; a third-party plugin's service prints like ours |
| The declared word is printed inside a fixed sentence (A-2, decided here, not an owner question) | A second declared text carrying the consequence | The simplest correct form: the word is already bounded by child 4's AC-22, the sentence states the consequence for every service, and a second text would be one more declared operator-visible text and Stage 1 field |
| The policy plugin declares an essential service, the word `route-filter` | Leave `policy` out (the former Known Limitations line, written without asking) | `docs/guide/route-policy.md`, "The shared `policy` root": the Loc-RIB evaluators of the `prefix-list`, `modify` and `family-filter` filters "are linked into the daemon and run inside the policy plugin". Thomas ruled every BGP filter essential, "BGP filtering: yes", and confirmed "yes include all plugins" (`plan/records/ruling-essential-services-hold-boot.md`, requirement 5, voice-transcribed), so the plugin that runs those filters on the Loc-RIB import chains provides that service. Its word is `route-filter`, not `bgp-filter`, because a Loc-RIB chain filters OSPF, IS-IS, static and connected routes too and runs with no `bgp { }` block; any well-formed word is accepted (child 4 AC-22), and the word its survivor clause lists as child 3's gains this one |
| The check's population is every registration and every written endpoint | The names the section writes | A compiled-in registration may declare the default `no` (child 4 AC-20) with nothing written; only child 1's resolver decides the value |
| An endpoint the config writes nothing for, whose program cannot be asked, gets no row | A "could not be asked" row for it too | Its value is `yes` under child 1 AC-8, so no essential-service exposure depends on its declaration; a row would either say "set to no", which is false, or repeat `doctor-plugin-missing` |
| A program that cannot be asked is reported under the same code | Silence, or a second code | The fault the operator must act on is the same line of config; silence would read as "not essential" |
| The declaration step that runs before the checks keeps what the check needs, and the check reads it | The check queries each program again | One query per program per `ze doctor`, and the check judges the answer the config was parsed with (Existing Mechanisms, "The declaration step before any check") |
| The could-not-ask row names the process that asked and its user | One wording for both routes | Whether a program runs depends on the asking process's execute permission and environment, and the page requires such a message to say which process it measured (`doctor-and-health-checks.md`, "The phase decides what a check may read") |

## Known Limitations

- The warning speaks of a failure at start only, like the value it reads. What a crash of a running essential plugin does stays with its failure policy (child 1, C-3).
- No plugin is left out of the warning without a source: `policy` declares a service by the ruling (Key Design Decisions), and `irr`, `kernel`, `routing-table` and `policy-routes` are put to Thomas in C-6 with the borderline plugins found earlier.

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
- [ ] AC-10, AC-11, AC-18 and AC-19 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/plugin/doctor/`, `./le test unit pkg path ./internal/component/config/`, and the same for each directory of the AC-11 table, with `-tags ze_bgp` for the BGP ones, then `./le test functional plugin` for `mandatory-essential-no-doctor`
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
