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
| Phase | Child 3 of `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md`. This design implements requirement 12. Child 4 supplies the declaration fields and child 1 supplies the resolver. C-6 remains open. The earlier reviews of `e29dd0e92b5c` and `0b995a271a5b` led to the checks for external declarations, failed probes and table withdrawal below. The updated design needs independent review. |
| Handoff | - |
| Updated | 2026-12-14 |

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
   including `filter_irr`, and the `policy` plugin, which
   runs Loc-RIB `statement` and `family-filter` evaluators. See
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
- [ ] `ai/doors/system.md`, `internal/component/plugin/README.md`, `internal/component/doctor/README.md`, `docs/architecture/plugin/plugin-system.md` (The process boundary and Proximity), `docs/architecture/api/process-protocol.md` (Query Mode)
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
- The hub guide and `SchemaWithDeclaredPlugins` describe offline declaration queries. The comment before `PublishDeclaredSchemasForInspection` in `runChecks` still says no program starts. AC-19 corrects that comment and documents the retained inspection results.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/plugin/registry/doctor.go` - `DoctorCheckDef` is the check a plugin declares in its registration; `validateDoctorCheckDef` refuses a `runtime` phase there. The plugin infrastructure's own checks do not use it: they register with `diagnostic.RegisterDoctorCheck`.
- [ ] `internal/component/plugin/doctor/register_reload_dataplane.go` - the `init` registers `plugin-dataplane-writer` at `diagnostic.DoctorPhasePostConfig` with the dependency on the parsed config tree, beside two runtime checks.
- [ ] `internal/component/plugin/doctor/check_dataplane_writer.go` - `checkDataPlaneWriter` takes the `*config.Tree` from the check context, answers a warning row when no tree was parsed, and judges through a registry function that reads a registration field (`NeedsDataPlane`, `ProgramsFIB`); `dataPlaneWriterRows` builds the row with its code, severity, message and fix.
- [ ] `internal/component/plugin/declarations.go` - `QueryDeclaration` starts one plugin's run string in query mode under a budget, in its own process group, and answers the declaration read from its output, whether one was read, the decoder's refusal and how the run ended (`QueryExitNotStarted` covers a missing program and the shell's 126, not executable).
- [ ] `internal/component/doctor/doctor.go` - `runChecks` runs `pre-config`, loads the config, then, before any parse and before every `parsed-config` and `post-config` check, calls `config.PublishDeclaredSchemasForInspection` once for the config.
- [ ] `internal/component/config/declared_schemas.go` - `publishDeclaredSchemas` queries only when the process's module set is not fixed (`yang.ModuleSetFixed`), so with no daemon and never inside one. `queryExternalDeclarations` calls `QueryDeclaration` once per external endpoint the config writes; with `bestEffort` (the inspection form) a program that wrote no declaration, a refused declaration or a refused Stage 1 judgment is skipped with its cause dropped, and the step keeps modules, bus declarations, endpoint names, requested sections and families from successful answers. The declaration itself, its declared default and its service, are not kept. `RecordStartedPlugins` records, in the daemon, the external plugins it started at boot.

The AC-11 inventory was checked on 2026-12-14. The search for
`registry.Registration` and `sdk.Registration` in each listed package
identifies its registration and live declaration. The former standalone
modify filter now belongs to `policy` statements. Prefix lists are match
data in a statement (`docs/guide/route-policy.md`, The shared `policy` root).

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
| A plugin's own config-phase check | `registry.DoctorCheckDef` (`docs/architecture/doctor-and-health-checks.md`, "Where each owner registers its check") | A plugin declares a check over the tree | Does not apply: twenty plugins would each carry a copy of one check and one message. The plugin declares the fact, and the owner of the `plugin` section checks it once |
| Code metadata of the package | `doctorDiagnosticCodes` (`register_doctor_codes.go`) | Title, description and examples of each code the package owns, shown by `ze show diagnostic <code>` | Extends: one entry for the new code |
| Lookup of a registration | `registry.Lookup`, `zeplugin.RegistryNames` | Answers the registration a name or an endpoint resolves to | Extends: the check reads the declared service through them |
| Query mode | `plugin.QueryDeclaration` (`internal/component/plugin/declarations.go`), `docs/architecture/api/process-protocol.md`, "Query Mode: Stage 1 and No Stage 2" | Starts a declared external program in declare mode and reads its Stage 1 line | Does not apply directly: the check never calls it. Its one caller here stays the step of the next row, so each program is started once per `ze doctor` |
| The declaration step before any check | `config.PublishDeclaredSchemasForInspection` and `queryExternalDeclarations` (`internal/component/config/declared_schemas.go`), called once by `runChecks` (`internal/component/doctor/doctor.go`, before the parse) | With no daemon, starts every external endpoint the config writes in query mode, publishes the modules and bus declarations of those that answer, records their names, and skips a program that fails with its cause dropped. In the daemon it queries nothing | Extends: the step keeps, for each endpoint it asked, the declared default and essential service of the answer, or the cause of the failed probe (`queryFailureCause`, the refusal text), and one accessor answers that record. The check reads it on the local route instead of querying a second time |
| The daemon's record of its external plugins | The Stage 1 declaration each started external plugin gave (`registrationFromRPC`, child 1 AC-9), and the left-out record of an endpoint that failed at start (child 1 AC-4) | Holds what each external plugin declared, and why one written `no` was left out | Extends: on the daemon route the check reads the declared default and service there, and the left-out cause for an endpoint that never declared; nothing is queried |
| Runtime stop record | `doctor-plugin-stopped` (child 1, AC-4) | Reports a `no` plugin that was left out | Does not apply: that row exists only after the failure. This warning exists before it, from the config alone |
| Commit-time refusal | The validator of `plugin > mandatory` (child 1, AC-2) | Refuses an unknown name or value | Does not apply: requirement 11 accepts `no` for an essential plugin; the answer is a warning |

## Design documents

The warning reads shared configuration and plugin declarations. The following
rows identify the decisions that apply to those packages and the sections
that define how doctor obtains the evidence for each warning.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | Each plugin states its essential service in its own registration; the check reads the declarations and names no plugin |
| `docs/architecture/doctor-and-health-checks.md` | The phase decides what a check may read | `internal/component/plugin/doctor`; this spec changes the page | "A probe whose answer depends on the asking process's privileges (a capability, an rlimit, an execute permission, an eBPF load) does not: on the daemon route it measures the daemon, the process that needs them, and on the local fallback the operator's process; either way it takes a config phase, and its message says which process it measured." | agrees | The check is `post-config`. The essential-service rows (AC-10) read the tree and the declared fields, which read the same from both routes. The could-not-ask row (AC-18) depends on whether the asking process could run the program, its execute permission among the causes (`QueryExitNotStarted` with the shell's 126): on the local route the operator's `ze doctor` process asked, in the step before the checks; on the daemon route the daemon tried at start. The row says which, and the user that process runs as, so Task item 3 claims the same answer for item 2's rows only. "Plugin lifecycle checks" gains the check's description |
| `docs/architecture/hub-architecture.md` | 2. Plugins Define Their Own Schema | `internal/component/config` | "The running daemon uses the declarations it already holds." | agrees | The daemon reads its startup record. Offline doctor keeps the successful declaration fields or the failed query cause during inspection. Ordinary validation still rejects a failed query or join. |
| `docs/guide/plugins.md` | When a Plugin Fails | derived page; this spec changes the page | "Run `ze show warnings` to read the original cause and exit outcome." | agrees | The section tells the operator how to read what is wrong with a plugin; it gains the essential-service warning beside the `no` example child 1 writes there |
| `ai/rules/plugins.md` | Directives | `internal/plugins/static` | "A text a plugin declares that reaches an operator MUST be bounded, and MUST be refused when it carries a control character its shape does not allow." | agrees | The warning prints the essential-service word a plugin declares, so that word is a declared text an operator sees. Child 4's AC-22 bounds it and refuses any other at Stage 1 (`rpc.DecodeDeclaration`, before the declaration is stored) and at `registry.Register`: lower-case letters, digits and hyphens, starting with a letter, at most 32 characters, so no control character can reach the message. This child prints the word only inside a fixed sentence (A-2) and adds no second declared text. The directive's other points (YANG for every RPC, a pure declaration, a runtime check answered by the plugin) are kept: no RPC is added, the declaration stays a value, and the check is a config-phase check of the infrastructure |
| `docs/architecture/firewall/firewall-domain-group.md` | A group that never resolved is refused at commit | `internal/component/firewall/plugins/domain`; cited by C-6 | "The registry's policy for a rule naming a set no owner supplies is to hold the whole table back and warn (`dropTablesMissingAProvidedSet`" | agrees | C-6's `firewall-domain` row states this consequence: a left-out `firewall-domain` registers no domain set, so each table whose rule names one is held back whole. The rest of the page (resolver, stores, writes) is unread here and untouched: only the registration's declared value changes under this directory if C-6 adds it |
| `docs/architecture/firewall/firewall-irr.md` | One table waits for a set nobody has registered yet | `internal/component/firewall`; cited by C-6 | "A table left out is not programmed, so the traffic it filters is not filtered." | agrees | C-6's `firewall-irr` row and its example state this consequence, which `dropTablesMissingAProvidedSet` (`internal/component/firewall/registry.go`) produces: a left-out `firewall-irr` registers no IRR set, so every merged table whose term names one is not programmed, and its traffic passes unfiltered while the other tables are programmed. The other sections of the page are unread here and untouched: only the registration's declared value changes if C-6 adds it |
| `docs/architecture/isis/isis-4-component-config.md` | Decision: registration, never a switch | `internal/plugins/isis/circuit`; this spec changes the page | "The component is a `registry.Registration` created in `init()`, modeled on LDP" | agrees | The section lists what the `isis` registration holds (its name, the embedded YANG, `ConfigRoots`, its dependencies, `NeedsDataPlane` and its hooks), and this child adds a field to it: the essential service `igp`, in the registration and in the Stage 1 declaration. The list gains that field in the phase that sets it (AC-19). The decision itself, a registration discovered through the registry and never a switch, is what the declaration keeps |
| `docs/architecture/plugin/plugin-relationships.md` | 1. System Plugins | `internal/component/iface`; this spec changes the page | "These are top-level plugins that own config roots and manage OS or routing resources." | agrees | The section lists each system plugin's registration fields in a Field and Value table, and this child adds a field to four of them: `bgp`, `interface`, `rib` and `fib-kernel` each gain an `Essential service` row with the declared word (`bgp`, `interfaces`, `rib`, `fib`), planned under AC-19. Its other tables (`fib-p4`, `fib-dummy`, `iface-dhcp`, `iface-netlink`) gain nothing: those plugins declare no service unless C-6 adds them, and then their row is added in the same phase. Section 2's tables of BGP sub-plugins carry no registration field table, so they gain nothing |
| `docs/architecture/config/environment.md` | Env Var Registry | `internal/component/config` (anchored to `apply_env.go`, `environment.go`, `artifact/directory.go`) | "The live plugin start and the declaration query both build the child environment through it" | agrees | Read Overview, Top-Level Variables, Forward Pool / Buffers, Plugin Start, Values ze could not use and Env Var Registry. The quoted sentence is why Task item 3 names the asking process for the could-not-ask row: the query's child environment is built from the environment of the process that asks (`queryChildEnv` through `env.ShellSafe`), the daemon or the operator's `ze doctor`. This child does not change that build, adds no env key, and the `env-values` check the page describes is untouched |
| `ai/patterns/registration.md` | Doctor Check Registry | `internal/component/config` (the `// Design:` page of `loginservice/registry.go`) | "The component, backend, command, or plugin that owns the runtime dependency owns the check registration, check function, and unit test." | agrees | Read Plugin Registry (central), Login-Service Name Registry (the deriving file), Doctor Check Registry, Adding Something New and Invariants. The new check is registered with the doctor check registry by `internal/component/plugin/doctor`, the package of the `plugin` section whose value it judges, with its code metadata beside it (`doctorDiagnosticCodes`), as the section asks. The Plugin Registry field table is a selection (it lists neither `NeedsDataPlane` nor `ProgramsFIB`), and the declaration field is child 4's, so this child adds no row to it. The login-service registry is untouched |
| `docs/architecture/testing/runner-architecture.md` | Options | `internal/component/config` (the `// Design:` page of the `cli/validate_corpus_*_test.go` files; anchored to `cli/validate_corpus_test.go`, `cli/validate_corpus_browser_test.go`, `cli/validate_corpus_browser_graphical_replay_test.go`, `cli/validate_corpus_browser_supplied_replay_test.go`) | "The corpus starts no plugin, and a root absent from the joined schema still refuses validation." | agrees | Read the Options subsection of the web test format, which holds every anchor: the repository config corpus joins external fixture modules from registered metadata (`sweepExternalModules`, `publishSweepModules`) and replays browser loads. The corpus publishes its modules itself and starts no plugin, so the declaration step's new record (each answer's declared default and service, each failed probe's cause) adds nothing the corpus must supply, and no corpus test changes |
| `docs/architecture/doctor-and-health-checks.md` | Where each owner registers its check | `internal/component/plugin/doctor` | "at a config phase only" | agrees | The plugin infrastructure owns one check of the configuration. A service provider supplies its declaration and needs no runtime callback for this warning. |
| `docs/architecture/api/process-protocol.md` | Query Mode: Stage 1 and No Stage 2 | `internal/component/config` | "It writes the Stage 1 `declare-registration` message to STDOUT" | agrees | Inspection uses this Stage 1 format without running Stage 2. For offline queries the 2026-12-01 decision in `plugin-system.md` supersedes this section’s older claim that ordinary offline validation starts no query. AC-19 calls for correcting the paragraph. |
| `docs/guide/route-policy.md` | The shared `policy` root | `internal/component/policy` | "Two filter types can run at a Loc-RIB" | agrees | The policy plugin declares `route-filter` for its statement and family evaluation. A prefix list supplies match data. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/plugin/doctor` | "starts each declared external program in query mode" | agrees | Offline inspection retains the result of the existing query. The check starts no program and ordinary validation still refuses a failed query. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "we should use/store the hash of" | agrees | The inspection record holds Stage 1 answers for this process. It changes neither the compiled YANG cache nor its build. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A fresh download generates the built-in" | agrees | The inspection record holds Stage 1 answers for this process. It changes neither the compiled YANG cache nor its build. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The interactive CLI and config editor" | agrees | The finding uses the doctor renderer and adds no editor binding. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The settings a client gives feature" | agrees | The service label belongs to the plugin registration. It adds no BFD setting or schema dependency. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | The service label belongs to the plugin registration. It adds no BFD setting or schema dependency. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "BFD client grammar across BGP, OSPFv2/OSPFv3" | agrees | The service label belongs to the plugin registration. It adds no BFD setting or schema dependency. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A session editor (SSH, attached console)" | agrees | The check reads the parsed configuration without opening, adopting or editing a session. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The adoption offer is by identity" | agrees | The check reads the parsed configuration without opening, adopting or editing a session. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Adopting requires the `config set` permission" | agrees | The check reads the parsed configuration without opening, adopting or editing a session. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Only the sessions of the same" | agrees | The check reads the parsed configuration without opening, adopting or editing a session. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The config editor's session verbs are" | agrees | The check reads the parsed configuration without opening, adopting or editing a session. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The allow and deny source lists" | agrees | The warning reads the mandatory value without checking client addresses or installing access rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "WireGuard, whose socket the kernel holds" | agrees | The warning reads the mandatory value without checking client addresses or installing access rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "`policy { address-group <name> }` is" | agrees | The check reads plugin names and service declarations. It defines no group and changes no address match or validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Refuse the commit: a deny, drop" | agrees | The check reads plugin names and service declarations. It defines no group and changes no address match or validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "One keyword, `none`, may stand alone" | agrees | The check reads plugin names and service declarations. It defines no group and changes no address match or validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A deny, drop or reject rule" | agrees | The check reads plugin names and service declarations. It defines no group and changes no address match or validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The row above that begins "One" | agrees | The check reads plugin names and service declarations. It defines no group and changes no address match or validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Every named definition a config references" | agrees | The check reads plugin names and service declarations. It defines no group and changes no address match or validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group names each source" | agrees | The check reads plugin names and service declarations. It defines no group and changes no address match or validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A list may name a defined" | agrees | The check reads plugin names and service declarations. It defines no group and changes no address match or validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Keep `address-group` with `cidr`, `port-group` with" | agrees | The check reads plugin names and service declarations. It defines no group and changes no address match or validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A nonempty group with no address" | agrees | The check reads plugin names and service declarations. It defines no group and changes no address match or validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The longest matching prefix wins across" | agrees | The warning does not decide access or resolve matching prefixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Equal-length matches on both service lists" | agrees | The warning does not decide access or resolve matching prefixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A management access change that would" | agrees | The warning recommends a configuration change through the existing editor. Commit safeguards still apply. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Protect the entire `policy` root against" | agrees | Doctor reads the configuration without pruning policy. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Investigate chained set lookups and XFRM" | agrees | The service declaration sets no IPsec expansion limit. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group has at most" | agrees | The check reads no group members and changes neither source selection nor inversion. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group `url` accepts HTTP" | agrees | The check reads no group members and changes neither source selection nor inversion. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Use the group-level `invert yes` modifier" | agrees | The check reads no group members and changes neither source selection nor inversion. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "`invert yes` applies to `cidr`, `dns`" | agrees | The check reads no group members and changes neither source selection nor inversion. |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | "The RIB owes no order between" | agrees | The RIB declares its service without changing selected output. |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/plugin/doctor` | "A reload that changes the certificate" | agrees | The local warning changes neither fleet provisioning nor certificates or device alarms. |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/plugin/doctor` | "Thomas chose “Allow first provisioning and" | agrees | The local warning changes neither fleet provisioning nor certificates or device alarms. |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/component/plugin/doctor` | "For a declared device that has" | agrees | The local warning changes neither fleet provisioning nor certificates or device alarms. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/doctor` | "Every engine operation names the message" | agrees | The check reads the existing declaration and adds no engine operation. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/doctor` | "Engine-to-plugin event delivery never drops events" | agrees | The warning uses the doctor registry and requires no event delivery changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/doctor` | "At boot, a plugin that only" | agrees | Child 1 owns the change to boot behavior. This check warns about the configured value before any failure. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/doctor` | "Narrow exception to the 2026-11-23 bus-filter" | agrees | Reading the service word grants no origin permissions. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "The short form at the edge" | agrees | The fix uses the existing set syntax. The check changes no configuration rendering, validation hint, key or file lookup. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A list the printer groups into" | agrees | The fix uses the existing set syntax. The check changes no configuration rendering, validation hint, key or file lookup. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A validation hint whose line is" | agrees | The fix uses the existing set syntax. The check changes no configuration rendering, validation hint, key or file lookup. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A deactivated list entry never shares" | agrees | The fix uses the existing set syntax. The check changes no configuration rendering, validation hint, key or file lookup. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "`ze config edit -f` refuses a" | agrees | The fix uses the existing set syntax. The check changes no configuration rendering, validation hint, key or file lookup. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Start interfaces first, then configured SSH" | agrees | The interface declaration adds a warning without changing when SSH starts. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Start eligible routing protocols in ascending" | agrees | The service word carries no routing priority. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Start configured SSH without waiting for" | agrees | The warning neither delays SSH for VPP nor bypasses service admission. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Stagger eligible routing protocol starts by" | agrees | The doctor check adds no delay or synchronization to protocol startup. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "The pipe wins: a command path" | agrees | The warning is a row in the existing doctor answer. The command and pipe grammar stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "It may narrow that answer" | agrees | The warning is a row in the existing doctor answer. The command and pipe grammar stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "When BGP graceful restart is enabled" | agrees | The check reads no restart marker and authorizes no restart. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "In `\| text` and `\| table`" | agrees | Doctor returns a diagnostic through its existing renderer. No rendering or BGP view changes. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "`show bgp peer` and `show bgp family`" | agrees | Doctor returns a diagnostic through its existing renderer. No rendering or BGP view changes. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Interface admin state (`up`/`down`), MTU, MAC" | agrees | The suggested set command changes only a plugin default override. It performs no interface operation. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "The shell commands `ze interface up`" | agrees | The suggested set command changes only a plugin default override. It performs no interface operation. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Each operational subject owns one rich" | agrees | Each warning is a diagnostic row in the existing answer. Doctor keeps its current rendering and pipes. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "`\| status` and `\| summary` are" | agrees | Each warning is a diagnostic row in the existing answer. Doctor keeps its current rendering and pipes. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Human rendering (`\| text` and `\| table`)" | agrees | Each warning is a diagnostic row in the existing answer. Doctor keeps its current rendering and pipes. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Identity-keyed maps no longer exist in" | agrees | Each warning is a diagnostic row in the existing answer. Doctor keeps its current rendering and pipes. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "`peer` vs `address` field names across" | agrees | The warning changes no BGP peer or route fields. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Uniform route payload shape and pipe" | agrees | The warning changes no BGP peer or route fields. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Every command that has `\| limit`" | agrees | The check adds no command, view, selector or alias. Existing parsing and filtering apply to the answer. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "When the one word typed after" | agrees | The check adds no command, view, selector or alias. Existing parsing and filtering apply to the answer. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "A word left over after a" | agrees | The check adds no command, view, selector or alias. Existing parsing and filtering apply to the answer. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Every command declares, for each of" | agrees | The check adds no command, view, selector or alias. Existing parsing and filtering apply to the answer. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "On `show bgp` and `show bgp rib`" | agrees | The check adds no command, view, selector or alias. Existing parsing and filtering apply to the answer. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Before the first release Ze owes" | agrees | The check adds no command, view, selector or alias. Existing parsing and filtering apply to the answer. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "A command may not register a" | agrees | The check adds no command, view, selector or alias. Existing parsing and filtering apply to the answer. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "A configured object whose name is" | agrees | The check adds no command, view, selector or alias. Existing parsing and filtering apply to the answer. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "The one word typed after `show bgp rib`" | agrees | The check adds no command, view, selector or alias. Existing parsing and filtering apply to the answer. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "`\| limit` is pre-processing: it narrows" | agrees | The check adds no command, view, selector or alias. Existing parsing and filtering apply to the answer. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "No default: refuse to start Looking" | agrees | The warning changes no web or looking glass listener, credentials, authorization or transport. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Login form + session cookie (matching" | agrees | The warning changes no web or looking glass listener, credentials, authorization or transport. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Gate the JSON API under the" | agrees | The warning changes no web or looking glass listener, credentials, authorization or transport. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Enforce each authenticated user's RBAC profile" | agrees | The warning changes no web or looking glass listener, credentials, authorization or transport. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "A browser that presents no credential" | agrees | The warning changes no web or looking glass listener, credentials, authorization or transport. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The shared-secret authentication mode, and the" | agrees | The warning changes no web or looking glass listener, credentials, authorization or transport. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The looking glass is a public" | agrees | The warning changes no web or looking glass listener, credentials, authorization or transport. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The RFC 8522 API follows the" | agrees | The warning changes no web or looking glass listener, credentials, authorization or transport. |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Configuration restore uses the active saved" | agrees | Inspection reads declaration metadata without writing storage or changing restore and restart handling. |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "During a live configuration restore, stage" | agrees | Inspection reads declaration metadata without writing storage or changing restore and restart handling. |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Keep the BGP graceful-restart marker beside" | agrees | Inspection reads declaration metadata without writing storage or changing restore and restart handling. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "A commit fails when it configures" | agrees | The check warns about an optional plugin. It does not select a dataplane or alter backend validation. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "A configuration that holds such a" | agrees | The check warns about an optional plugin. It does not select a dataplane or alter backend validation. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "The VPP firewall verifier, not a" | agrees | The check warns about an optional plugin. It does not select a dataplane or alter backend validation. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Every data-plane selector names the plane" | agrees | The check warns about an optional plugin. It does not select a dataplane or alter backend validation. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "BGP egress next-hop rewriting belongs exclusively" | agrees | The policy plugin declares a service. Export chain evaluation and next-hop edits stay unchanged. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Egress export chains configure next-hop rewriting" | agrees | The policy plugin declares a service. Export chain evaluation and next-hop edits stay unchanged. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are" | agrees | The policy plugin declares a service. Export chain evaluation and next-hop edits stay unchanged. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Within an export chain, explicit next-hop" | agrees | The policy plugin declares a service. Export chain evaluation and next-hop edits stay unchanged. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | The policy plugin declares a service. Export chain evaluation and next-hop edits stay unchanged. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Auto-appended trailing `next-hop:auto` applies only to" | agrees | The policy plugin declares a service. Export chain evaluation and next-hop edits stay unchanged. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Every automatic filter-chain member Ze inserts" | agrees | Doctor reads declarations without inserting or hiding any chain member. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Ze always starts. The configuration of" | agrees | This advisory finding never rejects a configuration or stops a service. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "The rule of 2026-11-23 above, that" | agrees | This advisory finding never rejects a configuration or stops a service. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "The two rows of 2026-11-26 above" | agrees | AC-11 takes the essential services from this decision. Child 1 resolves the effective mandatory value. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Each plugin registers its own implied" | agrees | AC-10 warns when the effective value is no, including for the firewall. AC-11 keeps the classification in each registration. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "When a plugin whose `mandatory` value" | agrees | The check reads the configuration during a management hold and makes no startup or recovery decision. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`)" | agrees | The warning reads plugin values without starting peers, reloading filters or changing retry behavior. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "An incomplete BGP peer definition, an" | agrees | The warning reads plugin values without starting peers, reloading filters or changing retry behavior. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "An accepted configuration commit retries every" | agrees | The warning reads plugin values without starting peers, reloading filters or changing retry behavior. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "A firewall term's `source-address` and `destination-address`" | agrees | Declaring the firewall service leaves address matching unchanged. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Table-0 MPLS ingress pushes flow through" | agrees | FIB declarations do not alter MPLS programming. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Ze provides the built-in `admin` and" | agrees | The check grants no permission to run the suggested fix. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "A BGP prefix-list entry may name" | agrees | The prefix plugin declares its service without changing group references. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "When `\| implied` modifies an existing" | agrees | Child 2 owns the implied display. Doctor leaves configuration text intact. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Everything on the bus is a" | agrees | Recording the service and default preserves the endpoint declarations, bus filters and implied display. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "A `send > to` list written" | agrees | Recording the service and default preserves the endpoint declarations, bus filters and implied display. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "A `receive > from` list limits" | agrees | Recording the service and default preserves the endpoint declarations, bus filters and implied display. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "A send and a receive allow-list" | agrees | Recording the service and default preserves the endpoint declarations, bus filters and implied display. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "What is written on the participant" | agrees | Recording the service and default preserves the endpoint declarations, bus filters and implied display. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "The bus does not arbitrate between" | agrees | Recording the service and default preserves the endpoint declarations, bus filters and implied display. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "One display shows every registered default" | agrees | Recording the service and default preserves the endpoint declarations, bus filters and implied display. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Keep allowing plaintext gNMI on loopback" | agrees | The warning changes no gNMI listener. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Route distribution that is not normal" | agrees | The check reads registrations without selecting a route or compiling a delivery graph. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "An origin NLRI that carries an" | agrees | The check reads registrations without selecting a route or compiling a delivery graph. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "The dissemination role graph is compiled" | agrees | The check reads registrations without selecting a route or compiling a delivery graph. |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/component/config` | "A keyed `\| limit` key that" | agrees | The fix uses existing commands and adds no completion keys. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config` | "Each Docker interop suite and scenario" | agrees | The planned doctor tests exercise plugin declarations and leave the interop suites unchanged. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config` | "End the historical 4.2 api-flow comparison" | agrees | The planned doctor tests exercise plugin declarations and leave the interop suites unchanged. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config` | "Repair the scoped VPN helper startup" | agrees | The planned doctor tests exercise plugin declarations and leave the interop suites unchanged. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "The looking glass may serve plain" | agrees | The warning does not read or configure a listener or certificate. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "The web and looking glass use" | agrees | The warning does not read or configure a listener or certificate. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "A certificate that cannot be presented" | agrees | The warning does not read or configure a listener or certificate. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "In `open` mode the RFC 8522" | agrees | The warning does not read or configure a listener or certificate. |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/config` | "The BGP RIB resolves next hops" | agrees | The check neither loads connected routes nor changes the dependency that supplies them. |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` | "A Ze release is named YY.WW.DR" | agrees | The check changes no release naming or update behavior. |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/component/config` | "The automatic update is for Linux" | agrees | The check changes no release naming or update behavior. |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "`ze init` claims every discovered device" | agrees | The interface plugin declares a service. Doctor neither claims nor modifies devices. |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "`ze init --confirm` takes only an" | agrees | The interface plugin declares a service. Doctor neither claims nor modifies devices. |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "Interface admin state (`up`/`down`), MTU, MAC" | agrees | The interface plugin declares a service. Doctor neither claims nor modifies devices. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze refuses to run VPP unmanaged" | agrees | Only the service label of the VPP FIB writer changes. The check takes no action on VPP, protocol timers or routes. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "or by starting the binary directly" | agrees | Only the service label of the VPP FIB writer changes. The check takes no action on VPP, protocol timers or routes. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "forwarding continued, and Ze reconnects" | agrees | Only the service label of the VPP FIB writer changes. The check takes no action on VPP, protocol timers or routes. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze reflects it in its own model" | agrees | Only the service label of the VPP FIB writer changes. The check takes no action on VPP, protocol timers or routes. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "One timer: the alive test and" | agrees | Only the service label of the VPP FIB writer changes. The check takes no action on VPP, protocol timers or routes. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze is the only restarter" | agrees | Only the service label of the VPP FIB writer changes. The check takes no action on VPP, protocol timers or routes. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Recovered" has exactly two forms. (1)" | agrees | Only the service label of the VPP FIB writer changes. The check takes no action on VPP, protocol timers or routes. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Routes are withdrawn (VPP-backed interfaces down in Ze's model" | agrees | Only the service label of the VPP FIB writer changes. The check takes no action on VPP, protocol timers or routes. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "systemd configuration: Ze cannot be sure" | agrees | Only the service label of the VPP FIB writer changes. The check takes no action on VPP, protocol timers or routes. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Two limits. The alive test and" | agrees | Only the service label of the VPP FIB writer changes. The check takes no action on VPP, protocol timers or routes. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Form (1) adopts on the presence" | agrees | Only the service label of the VPP FIB writer changes. The check takes no action on VPP, protocol timers or routes. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A recovery deadline and a crash-loop" | agrees | Only the service label of the VPP FIB writer changes. The check takes no action on VPP, protocol timers or routes. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "After a withdrawal Ze keeps retrying" | agrees | Only the service label of the VPP FIB writer changes. The check takes no action on VPP, protocol timers or routes. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "The VPP loss itself triggers no" | agrees | Only the service label of the VPP FIB writer changes. The check takes no action on VPP, protocol timers or routes. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A process on VPP's API socket" | agrees | Only the service label of the VPP FIB writer changes. The check takes no action on VPP, protocol timers or routes. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "On the appliance the image build places" | agrees | The VPP writer declares its service when built. This changes no packaging or first-release support. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze starts only its own VPP" | agrees | The VPP writer declares its service when built. This changes no packaging or first-release support. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Every Ze patch is ported to" | agrees | The VPP writer declares its service when built. This changes no packaging or first-release support. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Every appliance image carries Ze's VPP" | agrees | The VPP writer declares its service when built. This changes no packaging or first-release support. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "The DEB "built the usual Debian" | agrees | The VPP writer declares its service when built. This changes no packaging or first-release support. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "VPP is post-release. The first release" | agrees | The VPP writer declares its service when built. This changes no packaging or first-release support. |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/iface` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop" | agrees | The check neither builds UPDATEs nor changes route receipts. |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/iface` | "A condition-flip rebuild of a direct" | agrees | The check neither builds UPDATEs nor changes route receipts. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/firewall` | "Static policy groups hold values without" | agrees | The firewall declares its service. The check reads no set and changes no membership or expiry. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/firewall` | "All firewall tables referencing a dynamic" | agrees | The firewall declares its service. The check reads no set and changes no membership or expiry. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/firewall` | "Refresh the shared expiry of a" | agrees | The firewall declares its service. The check reads no set and changes no membership or expiry. |
| `docs/architecture/firewall/firewall-domain-group.md` | Design decisions | `internal/component/firewall` | "Replace `firewall domain-group` with an address" | agrees | C-6 describes the current DNS supplier. Its removal with the address group migration removes its declaration too. The warning keeps no list of suppliers. |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `internal/plugins/fib/kernel` | "When a primary link fails, fib-kernel" | agrees | OSPF and the kernel writer declare their services without changing backup selection, takeover or metrics. |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `internal/plugins/fib/kernel` | "Fast-reroute metrics are split by layer" | agrees | OSPF and the kernel writer declare their services without changing backup selection, takeover or metrics. |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins/rib` | "Graceful Restart and Long-Lived Graceful Restart" | agrees | The declarations change neither graceful restart configuration nor route attributes. |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins/rib` | "Preserve LLGR_STALE on every further advertisement" | agrees | The declarations change neither graceful restart configuration nor route attributes. |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins/rib` | "Toward an IBGP neighbour without LLGR" | agrees | The declarations change neither graceful restart configuration nor route attributes. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/bgp/plugins/rib` | "Record the exact count, latest reason" | agrees | This configuration check adds no route accounting work. |
| `docs/architecture/meta/role.md` | Design decisions | `internal/component/bgp/plugins/filter_community` | "Follow the RFC, BIRD and FRR" | agrees | The service declaration does not alter OTC handling. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ze doctor` with no daemon, and `ze show doctor` or `ze doctor` answered by the daemon.
- The config's `plugin { mandatory { <name> yes|no; } }` entries and its written endpoints.
- Each plugin's declaration of its essential service.

### Transformation Path
1. The doctor runner reaches the `post-config` phase with the parsed tree and calls the check.
2. The check collects every plugin whose value can be `no`: every compiled-in registration (a registration may declare the default `no` with nothing written, child 4 AC-20), and every external endpoint the config writes (its Stage 1 declaration may state `no` with nothing written, child 1 AC-9). Every name the section writes is one of these, because child 1's validator refuses any other name (its AC-2). The check holds no second list: the registry and the config's endpoints are the population.
3. For each, it asks child 1's one resolver for the value, the same function the boot and the reload ask: the written entry, else the default the registration or the Stage 1 declaration states, else `yes`. The check reads the section's text nowhere else. A value of `yes` ends the judgment of that plugin.
4. For a value of `no`, it reads the declared essential service: from the compiled registration the name resolves to, or, for an external program, from the declaration already read before any check ran. On the local route that is the record of the step `runChecks` calls before the parse (`config.PublishDeclaredSchemasForInspection`), which this child extends to keep each answer's declared default and service and each failed probe's cause; on the daemon route it is the Stage 1 declaration the daemon holds for the plugin it started (child 1 AC-9), or the left-out cause for an endpoint that never declared (child 1 AC-4). The check starts no program, so each external program is started at most once per `ze doctor`, by that step.
5. A plugin that declares a service yields one warning row. A plugin that declares none yields nothing. An external endpoint written `no` whose program could not be asked yields one warning row that says it could not be asked, with the cause the record holds and the process that asked: the operator's `ze doctor` process on the local route, the daemon on the daemon route, each with the user it runs as (AC-18). An external endpoint with nothing written whose program cannot be asked resolves to `yes` (child 1 AC-8, a plugin that failed before it declared anything), so this check yields nothing for it and never calls it set to `no`; its unreachable program is the finding of the existing `plugin-binaries` check (`doctor-plugin-missing`, `internal/component/plugin/doctor/register.go`) when the program is missing; a program that is present and does not answer fails at start, where its value `yes` prevents entry into service and leaves management available (child 1 AC-8 and AC-3), which no `no` line hides.
6. The runner prints the rows with the others; a warning keeps the box ready.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Plugin ↔ plugin infrastructure | The essential-service field of the registration | No |
| External plugin ↔ doctor | The same field of the Stage 1 declaration, read once: by the step before the checks on the local route, by the daemon's start on the daemon route | No |
| Config step ↔ plugin doctor check | One accessor of the step's record in `internal/component/config`, which the plugin doctor package already imports (`check_dataplane_writer.go`) | No |
| Config ↔ doctor | The parsed tree in the check context | No |

### Changed-Wire Census

**Search evidence:** Child 4’s Changed-Wire Census covers Stage 1 writers and readers. Child 1 covers the configuration and its resolver. The AC-11 search on 2026-12-14 found the live `sdk.Registration` writers, including `internal/plugins/static/register.go`. The offline reader is `queryExternalDeclarations` in `internal/component/config/declared_schemas.go`. `runChecks` in `internal/component/doctor/doctor.go` calls `PublishDeclaredSchemasForInspection` before the full parse.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Stage 1 declaration (JSON) | writer | The `sdk.Registration` of each plugin of the AC-11 table, run external | one `sdk.Registration{` in each directory | Change: each states in `essential-service` the same service as its `registry.Registration` |
| Stage 1 declaration (JSON) | writer | Every other plugin of the tree, the Python plugin of `test/plugin/filter-wire-python-plugin.ci`, third-party plugins | child 4's census | Preserve: the field is optional and absent reads as not essential |
| Stage 1 declaration (JSON) | reader | The daemon's Stage 1 readers, `registrationFromRPC` and `readEarlyDeclaration` | child 4's census | Child 4 carries the fields and child 1 resolves the value |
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
| A-4 | Every plugin of the AC-11 table has its Stage 1 declaration in the directory of its registration | The search of 2026-12-14 | One more Subsystems row | The search, repeated at implementation | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A new `filter_*` plugin is added and declares nothing, so `no` for it warns nobody | A filter plugin in the tree with no essential service | Add the declaration requirement to `ai/patterns/plugin.md` and `internal/component/bgp/README.md`; the per-package test of AC-11 is the model the new plugin copies. No central test lists the filters, by the ruling |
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
| AC-18 | An external endpoint written `no` whose program cannot be asked for its declaration (missing, not executable, no declaration within the query budget, a declaration the decoder refuses) | One warning under the same code names the process that tried to ask and the user it runs as (on the local route the operator's `ze doctor` process, which asked in the declaration step before the checks; on the daemon route the ze daemon, which tried at start), says that it could not ask the program of that plugin whether it provides an essential service, with the reason the record holds (`QueryDeclaration`'s exit and cause, or the decoder's or Stage 1's refusal, on the local route; the left-out cause on the daemon route), that whether a program can be run depends on the process that runs it, that it is set to `no` so if it does provide one the router may run without it when it fails at start, and as the fix, alone on its line, `ze show plugin conformance run "<run string>"` with the endpoint's run string, which names what the program does wrong in declare mode | An endpoint written `yes` gets no row of this check whatever the step's record holds for it (the step asks every written endpoint for its schema, and its inspection form skips a program that fails without a finding of its own): its value is known and no warning depends on its declaration. An endpoint with nothing written whose program cannot be asked resolves to `yes` (child 1 AC-8), so this check gives it no row and never says it is set to `no`: a missing program is already `doctor-plugin-missing`, and a program present that does not answer keeps Ze in management-only mode under child 1 AC-8 when its required schema is unavailable |
| AC-19 | The pages that describe the checks and the declaration | Align the Query Mode paragraph of `docs/architecture/api/process-protocol.md` with `SchemaWithDeclaredPlugins` and the 2026-12-01 decision. Ordinary offline validation queries external declarations. Detached restore never executes a program supplied by a backup. `docs/architecture/doctor-and-health-checks.md` ("Plugin lifecycle checks") describes the check and its code; `docs/guide/plugins.md` shows the warning beside the `no` example; `ai/patterns/plugin.md` says a plugin of an essential service declares it; `docs/architecture/plugin/plugin-relationships.md`, "1. System Plugins", gains an `Essential service` row in the field tables of `bgp`, `interface`, `rib` and `fib-kernel`, and of any plugin C-6 adds that has a table there; `docs/architecture/isis/isis-4-component-config.md`, "Decision: registration, never a switch", names the essential service `igp` among the fields of the `isis` registration; `docs/architecture/hub-architecture.md`, "2. Plugins Define Their Own Schema", says that with no daemon the step starts each declared external program in query mode and keeps each answer's declared default and service and each failed probe's cause, and the comment in `runChecks` explains offline inspection and reuse of daemon declarations | The Stage 1 field's own description in `docs/plugin-development/protocol.md` is child 4's (its AC-24) |

**The plugins of AC-11** (the registration names and directories found on 2026-12-14):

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
- `internal/component/bgp/plugins/filter_path_asn` - declares `bgp-filter`.
- `internal/component/bgp/plugins/filter_prefix` - declares `bgp-filter`.
- `internal/component/bgp/plugins/filter_remove_private_as` - declares `bgp-filter`.
- `internal/component/policy` - `policy` declares `route-filter`.

The registration type itself (the registry package and the public `rpc`
package) is child 4's and is not changed here. Under choice C-6, option (c)
adds the directories of `firewall-domain` and `firewall-irr`,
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
| 1 | New user-facing feature, or a feature's scope changed? | Yes | `features/plugins.md` covers the essential-service warning alongside child 1’s startup behavior |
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
| 17 | Existing docs show examples for this area? | Yes | `internal/component/bgp/README.md`: a new filter plugin declares the service (R-1) |

## Design presentation

### What changes

Each plugin of an essential service says so in its own registration: the
interface plugin, the firewall, the two FIB writers, the system RIB and BGP's
RIB, OSPF, IS-IS, BGP, static routes, the nine BGP filter plugins and the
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
| C-6 | Which borderline plugins declare an essential service, and so are warned about when set to `no`. The table below names each one and what the router loses when it is left out. Example: an operator's firewall table `edge` drops traffic from the prefixes an IRR AS-SET lists, a set `firewall-irr` fills, and the same table holds his other rules for that port. He writes `firewall-irr no;` so a broken IRR cache never stops the boot. Months later the plugin fails at start: ze starts and the firewall plugin runs, but no owner registers the IRR set, so the firewall holds the whole `edge` table back (`dropTablesMissingAProvidedSet`, `docs/architecture/firewall/firewall-irr.md`, "One table waits for a set nobody has registered yet"): none of `edge` is programmed, every rule of it included, and the traffic it filters passes unfiltered, while his other tables are programmed and one WARN line says `table held back`. Under (a) `ze doctor` never warned him about that line; under (b) and (c) it warned from the day he wrote it | (a) none of them: the warning stays on the plugins the ruling names; (b) all of the table; (c) recommend adding `firewall-domain` and `firewall-irr`. Their absence can leave a table unapplied. | Proposed (c) for design approval. The warning does not change management startup or whether an override is accepted. |

**The borderline plugins of C-6:**

| Plugin | What it does | What the router loses when it is left out | (c) |
|--------|--------------|-------------------------------------------|-----|
| `firewall-domain` | Fills firewall address groups from DNS names | No domain set is registered, so each firewall table whose rule names a domain group is held back whole: none of that table is programmed and the traffic it filters is not filtered; the other tables are programmed (`dropTablesMissingAProvidedSet`; `firewall-domain-group.md`, "A group that never resolved is refused at commit") | essential (`firewall`) |
| `firewall-irr` | Fills firewall prefix lists from IRR data | No IRR set is registered, so each firewall table whose term names an ASN or AS-SET is held back whole: none of that table is programmed and the traffic it filters is not filtered; the other tables are programmed (`dropTablesMissingAProvidedSet`; `firewall-irr.md`, "One table waits for a set nobody has registered yet") | essential (`firewall`) |
| `iface-dhcp` | `internal/plugins/iface/dhcp/register.go` installs the client factory during package initialization. `internal/component/iface/register.go` calls `reconcileDHCP`. | Losing the separate plugin process does not itself stop DHCP clients in `interface`. The management declaration in child 4 AC-35 still applies. | not essential for this warning |
| `iface-ra` | `internal/plugins/iface/ra/register.go` installs the sender factory. `internal/component/iface/reconcile_ra.go` starts the senders. | Losing the separate plugin process does not itself stop advertisements in `interface`. | not essential for this warning |
| `flowspec-firewall` | Turns BGP FlowSpec routes into firewall rules | Mitigation rules learned from BGP are not installed; the configured firewall holds | not essential |
| `bgp-adj-rib-in` | Stores received routes for replay | Replay of received routes; BGP and best path run | not essential |
| `connected` | Provides connected routes for next-hop resolution and redistribution | BGP loses the connected route source for next-hop resolution and redistribution | not essential |
| `redistribute-orchestrator` | Passes route events between protocols | No redistribution between protocols; each protocol runs | not essential |
| `fib-dummy` | Holds routes in memory and programs no data plane, by the operator's choice | Nothing is forwarded with or without it | not essential |
| `fib-p4` | FIB writer for a P4 switch, with no data plane yet | Nothing a first-release router forwards with | not essential |
| `irr` | The IRR data owner behind `filter_irr` and `firewall-irr`: fetches, schedules and stores the IRR prefix lists they enforce (`internal/plugins/irr`). It is not itself a filter, so requirement 5 does not name it | Both consumers name it in `Dependencies` (`bgp-filter-irr` and `firewall-irr` registrations), so a failed `irr` takes a dependent whose value is `yes` down with it and holds normal service while management remains available (child 1 AC-5); the router comes up without IRR filtering only when the consumer is `no` too, which the consumer's own row already warns about | not essential |
| `kernel` | Redistributes externally installed kernel routes (DHCP, PPP, manual) into BGP | Those routes are not redistributed; forwarding is unchanged | not essential |
| `routing-table` | Named routing table registry: maps names to kernel table IDs | A config that names a routing table cannot resolve it; the main table is unaffected | not essential |
| `policy-routes` | Policy-based routing: nftables packet marking and `ip rule` table selection | Traffic the policy would steer follows the main table instead; the firewall itself holds | not essential |

The loss estimates follow registration, factory ownership and dependencies. No plugin omission test has run yet. The implementation
confirms a row before a plugin of option (c) declares its service.

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the check is registered with its code and metadata and answers for one plugin whose registration a test sets essential.
   - Tests: `TestEssentialNoWarnsPerPlugin`, `TestNonEssentialNoDoesNotWarn`, `TestEssentialYesDoesNotWarn`, `TestEssentialCheckWithoutTreeSaysSo`
   - Verify: AC-10 for compiled-in plugins.
2. **Phase: External programs** -- the declaration step keeps each answer's declared default and service and each failed probe's cause, with one accessor; the check reads that record on the local route and the daemon's registration on the daemon route, and gives the row for a program that could not be asked, naming the process that asked. Document the retained inspection results in `hub-architecture.md` and correct the comment in `runChecks`.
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
| The policy plugin declares an essential service, the word `route-filter` | Leave `policy` out (the former Known Limitations line, written without asking) | `docs/guide/route-policy.md`, "The shared `policy` root": the policy plugin evaluates `statement` and `family-filter` chains. A `prefix-list` supplies match data and a statement's `set` applies edits. Thomas ruled every BGP filter essential, "BGP filtering: yes", and confirmed "yes include all plugins" (`plan/records/ruling-essential-services-hold-boot.md`, requirement 5, voice-transcribed), so the plugin that runs those filters on the Loc-RIB import chains provides that service. Its word is `route-filter`, not `bgp-filter`, because a Loc-RIB chain filters OSPF, IS-IS, static and connected routes too and runs with no `bgp { }` block; any well-formed word is accepted (child 4 AC-22), and the word its survivor clause lists as child 3's gains this one |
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
