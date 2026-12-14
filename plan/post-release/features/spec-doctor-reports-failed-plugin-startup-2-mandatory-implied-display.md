# Spec: doctor-reports-failed-plugin-startup-2-mandatory-implied-display

| Field | Value |
|-------|-------|
| Status | design |
| Scope | config |
| Priority | P3 |
| Subsystem | daemon |
| Release reason | The owner ruling of 2026-11-29 makes every plugin mandatory by a default the plugin registers, and an operator who cannot see that default cannot know which line to write to change it. Nothing Ze does on an operator's behalf may be hidden, so the registered entries must be shown by the one display option that shows every implied item. |
| RFC gaps | - |
| Depends | `plan/post-release/features/spec-doctor-reports-failed-plugin-startup-4-mandatory-declaration.md`, `plan/post-release/features/spec-doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot.md` |
| Phase | Child 2 of the set `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md`, written on 2026-11-30 from the ruling of 2026-11-29 and the design of commit 7114ff7df0. The same day its criteria were renumbered AC-1, AC-17 and AC-25 to AC-30, so that no id collides with another child's. Revised the same day for the four refusals of `ze-design-judge` (digest 53f685ee54f4): a written entry shows the default it replaced; choices C-8 and C-9 put to Thomas; the declarations repointed to child 4; the daemon reads child 1's resolved value, so `cmd/ze/hub` left the subsystems. The design waits for `ze-design-judge` again, then for Thomas |
| Handoff | - |
| Updated | 2026-12-14 |

## Task

Implement the last sentence of requirement 7 of the owner ruling
`plan/records/ruling-essential-services-hold-boot.md` (2026-11-29), which the
boot bullet of `ai/META-DECISIONS.md`, "Goal and scope", states as a rule:
each plugin registers its name in `plugin { mandatory { } }` with the default
it declares, "shown only under `| implied`".

1. `| implied` shows one `plugin { mandatory { } }` entry for every plugin
   registered in the running build, with the default that plugin declares,
   marked as implied with what implies it: `registration of <plugin>`.
2. Plain `show config` prints none of them. It prints only the entries the
   operator wrote.
3. An entry the operator wrote is shown as written. `| implied` shows it again
   beside the registered default it replaced, with the inline `# implied:`
   form a written bus rule takes today, and does not list that plugin's
   default as implied a second time.
4. An external program the configuration writes as an endpoint gets the same
   entry, under its endpoint name, with the default its Stage 1 declaration
   states.
5. Every value shown is the one child 1's resolution gives: in the daemon, the
   value child 1 resolved for the running process; with no daemon, the same
   resolution applied to the declaration the offline query read.

Choice C-4 of the design of commit 7114ff7df0 asked which entries
`| implied` shows: the plugins this config starts, or every plugin compiled
into ze. Thomas's words in the ruling (voice-transcribed) answer it as every
registered plugin: "we should have a configuration section with all the
plugin which would be implied (not shown unless using | implied)" and "by
default all plugin register their name and the value is yes".

The registration default, the value that holds the boot and the validation
of written entries are child 1,
`plan/post-release/features/spec-doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot.md`.
The essential-service declarations and their `ze doctor` warning are child 3,
`plan/post-release/features/spec-doctor-reports-failed-plugin-startup-3-essential-service-warning.md`.
The declared default itself is child 4,
`plan/post-release/features/spec-doctor-reports-failed-plugin-startup-4-mandatory-declaration.md`:
the default field of `registry.Registration` and its accessor (its AC-15 and
AC-20) and the optional `mandatory` field of the Stage 1 declaration (its
AC-21). This child waits on child 4 for those declarations, and on child 1 for
the section, its validator and the resolution of each plugin's value.

The goal: an operator who asks what Ze assumed for him reads, in one
display, the mandatory value of every plugin beside what he wrote, and can
paste any printed line into the configuration to change it.

## Required Reading

### Architecture Docs
- [ ] `plan/records/ruling-essential-services-hold-boot.md` - the ruling this spec implements
  → Decision: requirement 7: "The registered entries are implied: `show config` hides them and `| implied` shows them, marked as implied."
  → Decision: the entries are those of every plugin that registers, not those of the plugins a config starts (his words, quoted in the Task).
- [ ] `ai/META-DECISIONS.md`, "Goal and scope", the boot bullet
  → Constraint: the default is declared by each plugin in its own registration; no central list names plugins.
- [ ] `ai/META-DECISIONS-SITUATIONAL.md`, "CLI, config, and daemon surfaces"
  → Constraint: one display option on the configuration shows every implied item beside what the operator wrote, marked as implied, with what implies it. A design that implies something it cannot show that way is wrong.
  → Constraint: every operator command gives the same output on every command surface, with and without a daemon.
- [ ] `docs/architecture/api/architecture.md`, "Owner ruling: registered defaults, overrides, and `| implied`" and "Design decisions"
  → Constraint: `show config running | implied` renders every registered default under `# implied by:` comments; an inline `# implied:` comment is for a written line the display modifies.
  → Constraint: beside each written list the display shows the defaults it replaced (ruling point 3, and the Design decisions row "One display shows every registered default"). Today a written bus rule whose `ReplacedDefaults` is not empty is printed again in the implied block with `# implied: replaced registered default(s) [ ... ]` on its line (`ruleNeedsImpliedDisplay`, `formatRuleAnnotation`), so a written mandatory entry is shown the same way.
  → Constraint: the display prints valid configuration that parses again.
- [ ] `ai/doors/system.md`, `internal/component/config/README.md`, `internal/component/plugin/README.md` and `internal/component/cli/README.md`
  → Constraint: the engine never enumerates plugins; the names come from the registry and from the endpoints the config writes.
  → Constraint: a compiled-in and an external plugin differ only in how they reach the bus, so an external program's entry shows the default its declaration states, with and without a daemon.
  → Constraint: config code holds no knowledge of one plugin or one section; a feature reaches it through a registration.
- [ ] `docs/architecture/plugin/plugin-system.md`, "Startup phases and callbacks"
  → Constraint: use the declaration child 1 reads before the full parse. A failed schema join does not erase a valid declared default (child 1, AC-8).
- [ ] `plan/post-release/features/spec-doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot.md` - child 1
  → Decision: the key of an entry is the plugin's registered name, or the endpoint name of an external program; one entry covers every endpoint that runs the same compiled plugin.
  → Decision: the value of a plugin is the written entry, else the default its registration or its Stage 1 declaration states, else `yes`.
  → Constraint: the section is a free-form `name value;` container, so a printed entry is the same line an operator writes, and the validator child 1 registers accepts every registered name, recorded hard setup failure and configured endpoint (AC-2).
  → Constraint: child 1's plugin server resolves one effective value per process (its Data Flow step 3), and the Stage 1 fields of an external plugin are carried into the registration of its process (its AC-9, which names this child as a reader). The display reads that resolved value in the daemon and applies the same resolution offline; it keeps no second copy of the daemon's declaration.
- [ ] `plan/post-release/features/spec-doctor-reports-failed-plugin-startup-4-mandatory-declaration.md` - child 4
  → Decision: the declared default is a field of `registry.Registration` with an accessor that answers `yes` for a registration that states nothing, and says so apart from any value for a name that is not registered (its AC-15 and AC-20).
  → Decision: the Stage 1 declaration carries an optional `mandatory` field, `yes` or `no`; another word is refused when the declaration is decoded (`rpc.DecodeDeclaration`), so the query-mode reader never meets one (its AC-21).
- [ ] `internal/component/plugin/server/doctor_snapshot.go` - the running server published to readers in its own package
  → Constraint: `doctorSnapshotSource` holds the server `publishDoctorSnapshot` stores, and `PluginDoctorSnapshot` answers `ErrDoctorSnapshotNotPublished` when no server runs in the process and `ErrDoctorSnapshotNotStarted` before its plugins start. The value provider tells the daemon from an offline process the same way, never from a zero value.

**Key insights:**
- The implied report already has the shape this needs: providers registered from `init()`, a sorted report, a text renderer and a set renderer whose output parses again, and four entry points that all call `config.BuildImpliedReport`.
- The report holds three typed lists, each for one feature (endpoints, bus rules, filters). A fourth list typed for this section would make config code name a plugin section; a list of implied values keyed by their config path does not.
- The plain-display notice counts what a configuration implies. A registered default is the same on every configuration of one build, so counting it would put the notice on every display; whether it is counted is choice C-8.
- A written bus rule that replaced registered defaults is not counted (its origin is `written`), yet the implied display prints it again with the defaults it replaced. A written mandatory entry takes the same form.
- In the daemon the value of an external plugin is child 1's, resolved from the registration its Stage 1 declaration gave its process. Reading a second record of that declaration, filled by the hub, would be two copies of one fact.
- An external program's default is known only from its declaration. The offline routes already ask each written external program for its declaration before they build the report, and refuse the whole report when one cannot be asked.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/config/implied.go` - `ImpliedReport` holds `Endpoints`, `Participants` and `Filters`. `BuildImpliedReport` asks, when offline, every unrecorded external endpoint for its declaration (`queryUnrecordedExternalEndpoints`) and refuses the whole report on a failure; it then calls the one bus provider and every named filter provider, and sorts. `RegisterImpliedBusProvider` holds one function; `RegisterImpliedFilterProvider` holds a map of functions by name, called in sorted name order. `Count` counts endpoints, filters and the rules whose origin is not `written`; `IsEmpty` is `Count` of zero. `ImpliedOriginRegistered` is the origin of a registered default.
- [ ] `internal/component/config/implied_render.go` - `RenderImpliedText` prints the written text, then each implied endpoint as a whole `bus { }` block under one `# implied by: <reason>` comment, then the participant blocks, then the filter comments; it answers the written text unchanged when `hasImpliedRenderContent` is false. `RenderImpliedSet` prints the same items as `set` lines under `# implied by:` comment lines. `ImpliedNoticeLine` and `ImpliedPlainNotice` print the count of `Count` and answer nothing for zero. `hasImpliedRenderContent` and `participantHasImpliedDisplay` select a participant through `ruleNeedsImpliedDisplay`, which is true for a rule whose origin is not `written`, for a written rule whose `ReplacedDefaults` is not empty, and for a dormant rule; `writeImpliedDirectionText` then prints the rule's line with `formatRuleAnnotation` on it after `# implied: `, which for a written rule reads `replaced registered default(s) [ ... ]`, and the set renderer prints the same annotation as a `# implied:` line above the `set` line.
- [ ] `internal/component/config/register_bus.go` - `ExternalBusDecl` keeps, per external endpoint, the participant nodes, sends and receives it declared. `RecordExternalBusDecl` has three callers: `publishDeclaredSchemas` and `queryUnrecordedExternalEndpoints` (offline, through `queryExternalDeclarations`) and `joinDeclaredPlugins` (the daemon).
- [ ] `internal/component/config/declared_schemas.go` - `queryExternalDeclarations` starts each external program in query mode, judges its declaration through the Stage 1 check table and builds one `ExternalBusDecl` from it.
- [ ] `internal/component/config/cli/implied.go` - `renderImpliedEnvelopeText` decodes the `{config, implied}` envelope into `config.ImpliedReport` and renders it with `config.RenderImpliedText`.
- [ ] `internal/component/config/cli/running_rpc.go` - `handleShowConfigRunning`, the daemon handler of `show config running | implied`, builds the report from the running tree with the server's auto-loaded endpoints and compiled bus, and answers the envelope.
- [ ] `internal/component/config/cli/cmd_show.go` - `showConfigTo` (`ze config show`) prints the written config on standard output and `ImpliedPlainNotice` on standard error.
- [ ] `internal/component/plugin/server/register_implied.go` - the plugin server registers the bus provider and the graph edge provider from `init()`.
- [ ] `internal/component/plugin/server/autoload_reasons.go` - `provideImpliedBus` answers from the live compiled bus in the daemon and from an offline evaluation otherwise. `EvaluateImpliedEndpoints` answers the plugins a config loads without a written endpoint. `collectExplicitEndpointSets` reads the written endpoints of a tree through `config.ExtractPluginsFromTree`.
- [ ] `internal/component/cli/model_commands_show.go` - `cmdShowImplied` is the editor's `show | implied`, in hierarchical and in set format. `scopeImpliedReport` answers the report unchanged at the root and, under a context path, builds a new report from the endpoints, participants and filters that lie under the path: a list it does not copy is dropped. `attachImpliedPlainNotice` sets the status line from `ImpliedPlainNotice`.
- [ ] `cmd/ze/hub/declared_plugins.go` - `joinDeclaredPlugins` records, for each external plugin that declared before the full parse, one `ExternalBusDecl` built from its early declaration (`pluginserver.HoldDeclaredPlugins`), with the bus fields only. This child leaves it unchanged.
- [ ] `internal/component/plugin/server/doctor_snapshot.go` - `doctorSnapshotSource`, `publishDoctorSnapshot`, `withdrawDoctorSnapshot` and `PluginDoctorSnapshot`: the running server is published to readers of its package, with distinct errors for no server in the process and for a server whose plugins have not started.
- [ ] `internal/component/web/workbench_enrich.go` - `appendImpliedWorkbenchRows` adds read-only rows for implied endpoints and participants to the two `bus` list tables, with no option to ask for them.

**The four entry points of the display, all through `config.BuildImpliedReport`:**

| Entry point | Route | Format |
|-------------|-------|--------|
| `show config running \| implied` | the daemon, on every command surface | text, JSON, YAML |
| `show config source file <f> \| implied` | local, and the daemon for a remote caller | text, JSON, YAML |
| `show config dump <f> \| implied` | local, and the daemon for a remote caller | text, JSON, YAML |
| `show \| implied` in the editor | the editor's candidate or a named source | hierarchical text, set lines |

**Behavior to preserve:**
- Plain `show config`, `ze config show` and the editor's `show` print only what the operator wrote.
- The plain-display notice and the `# note:` footer count implied endpoints, implied bus rules and implied filters, and print nothing when there is none.
- The printed `| implied` text and set lines parse again as configuration.
- An offline `| implied` refuses whole when a written external program cannot be asked for its declaration, naming the endpoint, its `run` line, the cause and `ze show plugin conformance run`.
- The JSON and YAML envelope keeps `config` byte-pure and its existing `implied` keys (`endpoints`, `participants`, `filters`).
- The workbench shows implied endpoints and participants as it does today.

**Behavior to change:**
- `| implied` also shows the registered `plugin > mandatory` entries, on all four entry points and in every format, and each written entry with the default it replaced.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Implied report | `config.ImpliedReport`, `config.BuildImpliedReport`, `sortImpliedReport` (`implied.go`) | Collects implied endpoints, bus rules and filters from registered providers, sorted | Extends: a fourth list, implied values, each a config path, a name, a value, the origin `registered` and what implies it |
| Named providers | `config.RegisterImpliedFilterProvider`, `snapshotImpliedProviders` | A package registers a named function from `init()`; the report calls every one in sorted name order | Extends: the same registration form for implied values, so config code names neither the section nor a plugin |
| The plugin server's providers | `register_implied.go`, `provideImpliedBus` (`autoload_reasons.go`) | The plugin server registers what it knows of the bus | Extends: it registers the value provider of `plugin > mandatory` beside them |
| Text and set renderers | `config.RenderImpliedText`, `config.RenderImpliedSet`, `hasImpliedRenderContent` (`implied_render.go`) | Print each implied item as configuration under `# implied by:` | Extends: they print the implied values grouped by config path, each implied entry under its own `# implied by:` line, and each written entry with the default it replaced in the inline `# implied:` form |
| Replaced defaults of a written rule | `ImpliedDirectionRule.ReplacedDefaults` (`implied.go`), `ruleNeedsImpliedDisplay`, `formatRuleAnnotation`, `writeImpliedDirectionText` (`implied_render.go`) | A written bus rule that replaced registered defaults is printed again in the implied block, its line carrying `# implied: replaced registered default(s) [ ... ]`; in set form the same annotation is a `# implied:` line above the `set` line. Its origin `written` keeps it out of `Count` | Extends: a written mandatory entry carries the default it replaced and is printed the same way, so the display shows beside what the operator wrote the default his entry replaced |
| Registered origin | `config.ImpliedOriginRegistered`, `config.ImpliedOriginWritten` | Mark a bus rule that runs by registration, and one the operator wrote | Extends: an entry nothing is written for has the origin `registered`; a written entry has the origin `written` and its replaced default |
| Plain-display notice | `ImpliedReport.Count`, `IsEmpty`, `ImpliedPlainNotice`, `ImpliedNoticeLine` | Tell a plain display how many implied items this configuration has | Does not apply under the recommended answer of choice C-8: an implied value is not counted, because it is the same on every configuration of one build. Thomas decides it (Choices for Thomas) |
| Why a plugin is loaded | `EvaluateImpliedEndpoints`, `AutoLoadReason`, `Server.AutoLoadedEndpoints` | Answers the plugins a config starts without a written endpoint | Does not apply: choice C-4 is answered as every registered plugin, so the entries do not depend on what the config starts |
| The plugin registry | `registry.All`, `registry.Registration` | Holds every plugin of the build, each with what it declared | Extends: the source of the entries' names; child 4 adds the declared default and its accessor this spec reads (child 4, AC-15 and AC-20) |
| The mandatory value | child 1: the value resolution of the plugin server (one effective value per process), the written entries read from the tree, the validator of `plugin > mandatory` | Decides what a start failure does, and refuses an unknown name or value | Extends: in the daemon the provider reads the value child 1 resolved for each running process; for a key with no process, and offline, it applies the same resolution. The value shown is the value the daemon acts on, from one source |
| Published running server | `doctorSnapshotSource`, `publishDoctorSnapshot`, `PluginDoctorSnapshot` (`plugin/server/doctor_snapshot.go`) | Lets readers in the plugin server's package reach the running server, and says when none runs in the process or its plugins have not started | Extends by use: the value provider reads the server from the same publication, so no caller passes it and config names nothing; with no server published it takes the offline route |
| External declaration store | `config.ExternalBusDecl`, `RecordExternalBusDecl`, `lookupExternalBusDecl` (`register_bus.go`); filled by `queryExternalDeclarations` and by `joinDeclaredPlugins` (`cmd/ze/hub`) | Keeps what each external endpoint declared for the bus, offline and in the daemon | Extends at one fill point: the offline query also records the `mandatory` word of the declaration it read. `joinDeclaredPlugins` is unchanged, and the provider reads the word only when no server is published, so the daemon never reads a second copy of what child 1 resolved. Config stores the word and never reads it |
| Offline declaration query | `queryUnrecordedExternalEndpoints` (`implied.go`) | Asks every written external program before the report is built and refuses on a failure | Extends by use, unchanged: the offline entry of an external program is always read from a declaration, or the report is refused |
| Editor scope | `scopeImpliedReport` (`internal/component/cli/model_commands_show.go`) | Keeps the items under the editor's context path | Extends: an implied value is kept when its config path lies under the context path, or the context path lies under it |
| `\| implied` pipe operation | `pipeOpImplied`, declared on `show config running`, `show config source` and `show config dump` | One declared operation, handled the same for every caller | Does not apply: no operation is added or changed |
| Envelope renderer | `renderImpliedEnvelopeText`, `impliedEnvelopeWire` (`config/cli/implied.go`) | Decodes the envelope into `config.ImpliedReport` | Extends through the type: the new list arrives with it |
| Workbench implied rows | `appendImpliedWorkbenchRows` (`workbench_enrich.go`) | Always shows implied endpoints and participants as read-only rows, under `bus > endpoint` and `bus > participant` only | Does not apply under the recommended answer of choice C-9: the workbench shows none of the entries. Thomas decides it (Choices for Thomas) |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | The entries come from the registry through a provider the plugin server registers; no list of plugins is written |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "One display shows every registered default beside what the operator wrote" | agrees | The registered mandatory defaults are shown by that display, each with what implies it (`# implied by: registration of <plugin>`), and a written entry is shown beside the default it replaced: the implied block prints it again with `# implied: replaced registered default yes (registration of <plugin>)` on its line, as a written bus rule with replaced defaults is printed today (AC-17) |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "places an inline `# implied: ...` comment on the same line after the statement naming what was added and why" | agrees | The written configuration is printed unchanged. The one line the display adds about a written entry, its copy in the implied block, carries on the same line, after the statement, the inline `# implied:` comment naming the default it replaced and the registration that declares it; an implied entry is a whole line under `# implied by:` |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "is published through one queryable implied-filter seam carrying direction, position, reference and `implied-by` reason" | agrees | The filter seam is not changed; the value providers follow its registration form |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/config` | "starts each declared external program in query mode, never its run loop" | agrees | The offline entry of an external program is read from that query; no program is started otherwise |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "It may narrow that answer, extend it, transform it" | agrees | The existing implied operation adds values to its report. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "The pipe wins: a command path names the subject" | agrees | Kept: the implied display stays a pipe operation after the command path, and no command line is rewritten |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "A command may not register a view (a pipe operation" | agrees | The report gains a list without registering a new view or child command. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Everything on the bus is a participant named by" | agrees | Not touched: the bus rules, their lists and their display are unchanged; the new list is beside them |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "A `send > to` list written on a participant" | agrees | Not touched: the bus rules, their lists and their display are unchanged; the new list is beside them |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "A `receive > from` list limits who may address" | agrees | Not touched: the bus rules, their lists and their display are unchanged; the new list is beside them |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "A send and a receive allow-list of message names" | agrees | Not touched: the bus rules, their lists and their display are unchanged; the new list is beside them |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "What is written on the participant and what is" | agrees | Not touched: the bus rules, their lists and their display are unchanged; the new list is beside them |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "The bus does not arbitrate between participants: no exclusive-role" | agrees | Not touched: the bus rules, their lists and their display are unchanged; the new list is beside them |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "A commit fails when it configures a feature that" | agrees | Not touched: the display changes no commit verdict, no next-hop rule and no start outcome; the start outcome is child 1's |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "A configuration that holds such a mismatch is refused" | agrees | Not touched: the display changes no commit verdict, no next-hop rule and no start outcome; the start outcome is child 1's |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | Not touched: the display changes no commit verdict, no next-hop rule and no start outcome; the start outcome is child 1's |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Every data-plane selector names the plane it programs, `kernel`" | agrees | Not touched: the display changes no commit verdict, no next-hop rule and no start outcome; the start outcome is child 1's |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "BGP egress next-hop rewriting belongs exclusively in the export" | agrees | Not touched: the display changes no commit verdict, no next-hop rule and no start outcome; the start outcome is child 1's |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Not touched: the display changes no commit verdict, no next-hop rule and no start outcome; the start outcome is child 1's |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | Not touched: the display changes no commit verdict, no next-hop rule and no start outcome; the start outcome is child 1's |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`" | agrees | Not touched: the display changes no commit verdict, no next-hop rule and no start outcome; the start outcome is child 1's |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Not touched: the display changes no commit verdict, no next-hop rule and no start outcome; the start outcome is child 1's |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and" | agrees | Not touched: the display changes no commit verdict, no next-hop rule and no start outcome; the start outcome is child 1's |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Ze always starts. The configuration of one service never" | agrees | Not touched: the display changes no commit verdict, no next-hop rule and no start outcome; the start outcome is child 1's |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "The rule of 2026-11-23 above, that a configuration which" | agrees | Not touched: the display changes no commit verdict, no next-hop rule and no start outcome; the start outcome is child 1's |
| `docs/architecture/config/syntax.md` | Bus Block | `internal/component/config` | "Registered defaults run with nothing written." | agrees | The section states that `\| implied` displays every registered default under `# implied by:` comments "plus what any written override replaced". The mandatory entries follow both halves: each registered default under `# implied by:`, and each written entry with the default it replaced (AC-17). The page gains the mandatory entries (AC-29) |
| `docs/guide/configuration.md` | Message Bus Delivery | `internal/component/config` | "displays those defaults" | agrees | The page gains the mandatory entries (AC-29) |
| `docs/guide/plugins.md` | Reading the delivery graph | a page AC-29 edits (no longer derived: `cmd/ze/hub` left the subsystems) | "prints the registered defaults beside what you" | agrees | The page gains the mandatory entries, a written entry with the default it replaced (AC-29) |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/config` | "A reload that changes the certificate a serving hub's" | agrees | Not touched: the display changes no managed listener and no fleet editing |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/config` | "An authorized operator can commit the first or a later version" | agrees | Not touched: the display changes no managed listener and no fleet editing |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config` | "Each Docker interop suite and scenario checks only the" | agrees | Not touched: no interop suite or kernel capability check changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config` | "Every engine operation names the message it carries or" | agrees | Not touched: the display adds no engine operation |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Not touched: the display delivers no event |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config` | "At boot, a plugin that only an optional dependency" | agrees | This child changes no start outcome. The start outcome is child 1's, which carries the departure from this row |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "The looking glass may serve plain HTTP, because what" | agrees | Not touched: the display serves no listener and reads no certificate |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "The web and looking glass use the shared `listenerTLSMaterial`" | agrees | Not touched: the display serves no listener and reads no certificate |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "A certificate that cannot be presented never stops ze" | agrees | Not touched: the display serves no listener and reads no certificate |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/config` | "The BGP RIB resolves next hops against directly connected" | agrees | Not touched: the connected load stays shown as an implied endpoint, as today |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/component/config` | "For a declared device that has never connected, Thomas" | agrees | Not touched: no alarm is added or changed |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` | "A Ze release is named YY.WW.DR: the two-digit ISO 8601" | agrees | The display reads no release identifier. |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/component/config` | "The automatic update is for Linux only. The appliance" | agrees | Not touched: nothing is installed or updated |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "`ze init` claims every discovered device by default, including" | agrees | Not touched: `ze init` is not changed |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "`ze init --confirm` takes only an explicit answer: `yes`" | agrees | Not touched: `ze init` is not changed |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "we should use/store the hash of the yang we pre-compiled" | agrees | The display reads registrations without compiling YANG. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A fresh download generates the built-in YANG cache on its" | agrees | The report adds no generated schema files. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The interactive CLI and config editor follow shell key conventions:" | agrees | The editor filters rows by context without changing key bindings. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The settings a client gives feature X (the BFD timers" | agrees | The plugin owner declares the setting. The generic renderer only reads paths. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together with" | agrees | The display adds no BFD leaves. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes: Standardize" | agrees | The provider reads plugin values independently of BFD profiles. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A session editor (SSH, attached console) offers adoption when it" | agrees | Showing implied values leaves session adoption unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The adoption offer is by identity (account and origin). It" | agrees | Report scope uses configuration paths and leaves adoption identity unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Adopting requires the `config set` permission, the one typing the" | agrees | No session permissions change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Only the sessions of the same user and the same" | agrees | The renderer never transfers pending edits. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The config editor's session verbs are verb first: `show sessions`" | agrees | The editor keeps its existing commands. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The allow and deny source lists of a service are" | agrees | Plugin defaults do not enforce service access lists. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "WireGuard, whose socket the kernel holds, offers the same allow" | agrees | The display adds no WireGuard setting. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "`policy { address-group <name> }` is Ze's one named list" | agrees | The provider reads plugin names without resolving address groups. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Refuse the commit: a deny, drop or reject rule that" | agrees | The report never validates deny rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "One keyword, `none`, may stand alone in any address list" | agrees | Mandatory entries use `yes` or `no` and leave address lists untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A deny, drop or reject rule whose own address list" | agrees | The report does not filter literal address members. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The row above that begins "One keyword, `none`" is superseded" | agrees | The report does not resolve group membership. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Every named definition a config references by `@name` lives under" | agrees | The provider creates no named policy definitions. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group names each source of its members by" | agrees | No address source names change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A list may name a defined empty group alongside other" | agrees | Displaying a default leaves group validation unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`," | agrees | The display preserves policy group spelling. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A nonempty group with no address of the table’s family" | agrees | The provider never selects an address family. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | Service access decisions stay with each service. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Equal-length matches on both service lists deny access. This applies" | agrees | The report makes no service access decisions. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A management access change that would lock out the committing" | agrees | Reading the report never commits a change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | The display neither prunes configuration nor selects a data plane. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Investigate chained set lookups and XFRM marks before setting any" | agrees | The report performs no IPsec expansion. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group has at most one membership source among" | agrees | The display adds no address source or match operator. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group `url` accepts HTTP and HTTPS without a" | agrees | The provider fetches no group data. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Use the group-level `invert yes` modifier for the complement of" | agrees | No group membership changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | The display does not evaluate inverted groups. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "The short form at the edge of the tree is" | agrees | Only the requested display gains annotations. Saved configuration and comparisons stay unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A list the printer groups into one multi-entry block prints" | agrees | The mandatory block uses the implied renderer. Ordinary list formatting stays unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A validation hint whose line is the line that opens" | agrees | Registration comments are separate from validation hints. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A deactivated list entry never shares its key with another" | agrees | Rendering adds no keyed entry to the tree. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "`ze config edit -f` refuses a config name the folder's" | agrees | The display leaves file selection unchanged. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/plugin/server` | "Start interfaces first, then configured SSH independently of BGP, then" | agrees | Reporting existing values starts no services. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/plugin/server` | "Start eligible routing protocols in ascending order of configured `rib distance`." | agrees | The report sorts names for display only. Routing order still uses configured distance. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/plugin/server` | "Start configured SSH without waiting for VPP firewall programming. Enforce" | agrees | The provider adds no dependency on VPP or change to SSH access checks. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/plugin/server` | "Stagger eligible routing protocol starts by one second, starting the" | agrees | Sorting the report does not schedule handshakes. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "When BGP graceful restart is enabled, reserve storage for its" | agrees | Reading a report neither reserves storage nor requests a restart. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "In `\| text` and `\| table` output, a record holding" | agrees | The implied renderer handles its own entries. Generic nested list layouts stay unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "`show bgp peer` and `show bgp family` are retired into" | agrees | No BGP command is added. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration" | agrees | An implied line has no effect until the operator commits it. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "The shell commands `ze interface up`, `down`, `mtu` and `mac`" | agrees | The display provides no interface command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "Each operational subject owns one rich, logically nested data tree." | agrees | One report supplies the text, set and structured forms. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "`\| status` and `\| summary` are standard pipe commands across" | agrees | The provider adds no selector or new pipe. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "Human rendering (`\| text` and `\| table`) fits the terminal" | agrees | The standard table and text layout rules remain in force. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere" | agrees | Each value is a list row carrying its own path and name. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "`peer` vs `address` field names across all five `show bgp`" | agrees | Peer records keep their existing fields. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "Uniform route payload shape and pipe lookup: Nest `show bgp rib`" | agrees | The report adds no route fields. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "Every command that has `\| limit` keys declares one default" | agrees | The display adds no limit key. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "When the one word typed after a command names a" | agrees | The existing implied view keeps its command grammar. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "A word left over after a command's declared grammar, and" | agrees | Dispatch still rejects surplus words. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "Every command declares, for each of its `\| limit` keys," | agrees | The report adds no argument or typed selector. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "On `show bgp` and `show bgp rib`, whose `\| limit family`" | agrees | No BGP family selector changes. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "Before the first release Ze owes no backward compatibility to" | agrees | The display adds no command alias. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "A configured object whose name is the word of a" | agrees | Plugin names appear as data and never enter command dispatch. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "The one word typed after `show bgp rib` is an" | agrees | The report changes no RIB lookup. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/cli` | "`\| limit` is pre-processing: it narrows the command's own data," | agrees | The renderer adds no limit key or row filter. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "No default: refuse to start Looking Glass unless auth-mode (open," | agrees | No looking glass listener changes. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Login form + session cookie (matching the web UI), plus" | agrees | The command retains its existing authentication. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Gate the JSON API under the same per-user authentication as" | agrees | The report exposes no new HTTP route. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Enforce each authenticated user's RBAC profile against the underlying show" | agrees | The existing command authorization applies to the entire answer. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "A browser that presents no credential to the web UI," | agrees | The display leaves browser authentication unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The shared-secret authentication mode, and the leaf that holds its" | agrees | The report includes no credentials. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The looking glass is a public service that needs neither" | agrees | This view configures no public service. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The RFC 8522 API follows the same rule as the" | agrees | The provider changes no looking glass transport. |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Configuration restore uses the active saved filter records in an" | agrees | The display stages no backup. |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "During a live configuration restore, stage the selected configuration with" | agrees | The report does not participate in live restore. |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Keep the BGP graceful-restart marker beside the database: a private" | agrees | The display never writes restart markers. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "The two rows of 2026-11-26 above hold for the additional" | agrees | Child 1 decides boot failures. The report shows the effective mandatory value. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | AC-1 and AC-17 show registered defaults and written overrides in the same implied view. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "When a plugin whose `mandatory` value is `yes` fails at" | agrees | Child 1 retains management access. The display reads its resolution without starting a plugin. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without" | agrees | The provider neither subscribes to filter changes nor reads peer locks. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "An incomplete BGP peer definition, an undecodable peer family or" | agrees | The display excludes no peer or template. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "An accepted configuration commit retries every BGP neighbour whose effective" | agrees | Rendering a report never retries a session. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "A firewall term's `source-address` and `destination-address` are leaf-lists, so the" | agrees | The display leaves firewall list members untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in" | agrees | The report installs no routes. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "Ze provides the built-in `admin` and `read-only` authorization profiles that" | agrees | The current command profile still controls access. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "A BGP prefix-list entry may name an address group (`policy address-group`)" | agrees | The provider does not expand prefix lists. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only," | agrees | No gNMI transport changes. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "Route distribution that is not normal BGP distribution is controlled" | agrees | The display leaves route distribution on the bus. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "An origin NLRI that carries an explicit `path-information` (Path Identifier" | agrees | No NLRI forwarding changes. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "The dissemination role graph is compiled once per input generation" | agrees | The value provider reads registrations without compiling a dissemination graph. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/server` | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints" | agrees | The report grants no process permissions. |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/component/cli` | "A keyed `\| limit` key that declares a value check" | agrees | No completion or selector declaration changes. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/plugin/server` | "End the historical 4.2 api-flow comparison when the first route" | agrees | No API comparison fixture changes. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/plugin/server` | "Repair the scoped VPN helper startup race in spec #4." | agrees | No VPN helper changes. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/plugin/server` | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers" | agrees | The report configures no TLS listener. |
| `docs/architecture/meta/role.md` | Design decisions | `internal/component/plugin/server` | "Follow the RFC, BIRD and FRR for a private-ASN OTC" | agrees | The provider never judges routes. |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/plugin/server` | "The RIB owes no order between different prefixes it sends" | agrees | Display sorting applies to plugin names alone. |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration" | agrees | No interface state changes when the report is read. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "A peer with `rib from disable` answers a route refresh" | agrees | The display sends no refresh. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "Use the 5.0 format for API 4 neighbor inspection." | agrees | The report leaves neighbor inspection unchanged. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "The routes of a migrated ExaBGP script skip the RIB," | agrees | The provider reads endpoint names without editing migration output. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/cli` | "The token-position rule for operational commands stays unchanged. BGP family" | agrees | The existing pipe position stays unchanged. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/cli` | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | No BGP configuration path changes. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/plugin/server` | "Record the exact count, latest reason and time for each" | agrees | The report records no route refusal. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin/server` | "Static policy groups hold values without per-entry expiry. This applies" | agrees | Static group membership stays unchanged. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin/server` | "All firewall tables referencing a dynamic policy group share its" | agrees | Reading mandatory defaults changes no learned address. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin/server` | "Refresh the shared expiry of a learned address on each" | agrees | The provider cannot refresh learned deadlines. |
| `docs/architecture/plugin/plugin-system.md` | Startup phases and callbacks | `internal/component/plugin/server` | "reads its Stage 1 `schemas`" | agrees | The display reads the server’s resolution from the early declaration. It never starts a second process in the daemon. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "An ExaBGP script is an ordinary bus endpoint that" | agrees | Kept: an ExaBGP script stays an ordinary endpoint, and gets its entry like any external program |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at" | agrees | Not touched: no UPDATE delivery changes |
| `docs/architecture/plugin/plugin-relationships.md` | 1. System Plugins | `internal/component/plugin/server` | - | silent | Describes the endpoints a dependency loads, which the display shows as today; says nothing of the mandatory entries |
| `docs/architecture/config/environment-block.md` | TL;DR | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/config/environment.md` | Overview | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/diagnostics/path-mtu.md` | The module is removable | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/hub-architecture.md` | Vision | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/guide/config-archive.md` | Configuration | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/doctor-and-health-checks.md` | BGP policy absences in the supplied configuration | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/web-interface.md` | Source Files | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/storage-backends.md` | Opening and ownership | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/vrrp/vrrp-first-hop-redundancy.md` | Why the codec was written from the RFC tables alone | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/traffic/cp-survival-2-copp-port179.md` | Decisions | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/config/yang-config-design.md` | 1. Key Principle | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/guide/config-editor.md` | Usage | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/testing/ci-format.md` | Syntax Overview | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/features/ai-first.md` | Shared Registrations | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/config/deprecated-options.md` | Compatibility rules | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/guide/command-reference.md` | Conventions | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/guide/bgp-policy.md` | Policy model | `internal/component/config` | - | silent | No word on the mandatory entries; the implied filters it describes are shown as today |
| `docs/guide/authentication.md` | Two sources of users | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/cli/command-completion.md` | The producers | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/testing/runner-architecture.md` | Layers | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/contributing/testing.md` | First-time setup | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/plugin/feature-gates.md` | The inventory is `feature-gates.txt` | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/appliance/remote-operations.md` | Decisions | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/cli/error-surface.md` | The rule | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/config/transaction-protocol.md` | 1. Design Principles | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `ai/rules/plugins.md` | Directives | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/dns/as112.md` | The response code says where the query name sits | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/guide/logging.md` | Log Levels | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `ai/patterns/registration.md` | The Model | `internal/component/config` | - | silent | No word on the implied display; the value providers follow the registration form it describes |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Decisions | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/config/tokenizer.md` | Overview | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Decisions | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/plugin/component-boundaries.md` | The four components | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/guide/redistribution.md` | Route Filters | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/isis/isis-4-component-config.md` | Decision: registration, never a switch | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/aaa-tacacs.md` | A registry, not a hardcoded chain | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/zefs-format.md` | Netcapstring | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/guide/operations.md` | SSH Server | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/appliance/device-config.md` | Legacy boot inbox | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/cli/command-verbs.md` | The axis: does the command change the system | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/diagnostics/crash-capture.md` | The decisions | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/features/dns-resolver.md` | Configuration | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/dns/secure-transports.md` | One answer policy across four transports | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/resolve.md` | Structure | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/config/apply-ordering.md` | The requirement | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/diagnostics/production-diagnostics.md` | CLI first, MCP for free | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/wire/nlri-bgpls.md` | MP_REACH next hop | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/ospf/ospf-4-component-config.md` | Decisions | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/bgp/on-demand-origination.md` | The decisions | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/web-components.md` | Design Principles | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/api/wire-format.md` | Transport | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/hub-api-commands.md` | Where each subject lives | `internal/component/config` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/api/json-format.md` | Overview | `internal/component/plugin/server` | - | silent | No word on the implied display; the new key follows its kebab-case rule |
| `docs/architecture/command-ownership.md` | The Folder Test | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/api/ipc_protocol.md` | Overview | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/debugging/plugin-testing.md` | `ze plugin test` | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/l2tp/cpe-1-pppoe-client.md` | RFC obligations carried by this code | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/api/capability-contract.md` | Implementation Status | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/meta/role.md` | Keys Set | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/diagnostics/event-history-rings.md` | The decisions | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/plugin/rib-storage-design.md` | Overview | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/decisions/001-pull-model-metrics.md` | The Question | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/plugin-development/metrics.md` | Implementation Pattern | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/rib/unified-locrib.md` | Owner requirement: internal and external system RIB | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Redistribution source identity | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/forked-route-install.md` | The wire carries a name, the engine resolves it | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/irr-owner.md` | What is in place, and what is not | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/rib-transition.md` | Executive Summary | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/iface/management.md` | Two layers, not one flat list | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/plugin/show-enrichers.md` | The decisions | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/firewall/firewall-irr.md` | Decisions | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/cli/command-namespacing.md` | The question | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/traffic/traffic-usage-monitor.md` | Placement | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/mcp/overview.md` | Protocol Profile | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/behavior/signals.md` | Supported Signals | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/l2tp/subscriber-session-model.md` | Decisions | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/static-routes.md` | A main-table route reaches the FIB through the Loc-RIB | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/behavior/peer-lifecycle.md` | TL;DR | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `ai/rules/cli.md` | Directives | `internal/component/plugin/server` | - | silent | No word on the implied display; no command, flag or output format is added |
| `docs/architecture/bgp/structural-forwarding.md` | Four costs, and what replaced them | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/overview.md` | 1. What is Ze? | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/update-cache.md` | Purpose | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/plugin-manager-wiring.md` | Problem | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Rule 1: the backend loads on demand | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/ospf/bfd-client.md` | Decisions | `internal/component/plugin/server` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/features/cli-commands.md` | CLI Commands | `internal/component/cli` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/cli/tui-launcher.md` | Decisions | `internal/component/cli` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/guide/monitoring.md` | Live Peer Dashboard | `internal/component/cli` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/system-architecture.md` | System RIB process boundary | `internal/component/cli` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/functional-tests.md` | Overview | `internal/component/cli` | - | silent | No word on the implied display; nothing it describes changes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- One of the four entry points of Current Behavior, with `| implied`.
- Each plugin's declared default: `registry.Registration` for a compiled-in plugin, the Stage 1 declaration for an external program (both added by child 4, its AC-15, AC-20 and AC-21).
- In the daemon, the value child 1 resolved for each process of the running server, reached through the server the plugin server publishes in its own package (`doctorSnapshotSource`).
- The written entries of `plugin { mandatory { } }` in the tree the display was asked for.

### Transformation Path
1. Offline, `BuildImpliedReport` asks every written external program that has no recorded declaration, as today, and refuses the whole report when one cannot be asked. `queryExternalDeclarations` now also records the `mandatory` word of the declaration it read. `joinDeclaredPlugins` in the daemon is unchanged and records no such word.
2. `BuildImpliedReport` calls every registered value provider in sorted name order, beside the bus and filter providers.
3. The plugin server's provider produces one value for each plugin of `registry.All` and for each endpoint of the tree that runs an external program. The path is `plugin > mandatory` and the name is the entry's key (child 1's key). Each value is child 1's resolution: the written entry, else the declared default, else `yes`. Where it reads the inputs depends on the process:
   - **A server is published and its plugins have started (the daemon):** for a key the server holds a process for, the value child 1 resolved for that process, and the default that process's registration declares (for an external plugin, the one its Stage 1 declaration gave it). For an external endpoint whose process stopped, use child 1’s resolution from the valid early declaration even after a failed schema join. For another registered key, child 1's resolution over the tree's written entry and the registry's declared default. The declaration store is not read.
   - **A server is published and its plugins have not started:** the provider returns an error saying the daemon has not started its plugins yet, and to run the command again. The report is refused whole, as for any provider error today.
   - **No server is published (no daemon in this process):** child 1's resolution over the tree's written entry, the registry's declared default, and for an external endpoint the `mandatory` word the offline query recorded.
4. A key the tree writes an entry for gives a value with the origin `written`, the written value, and the default the entry replaced, with the reason `registration of <name>`. Any other key gives a value with the origin `registered`, the declared default, and the same reason.
5. When no usable declaration exists, the default is `yes`. State that no declaration was read. A written value still wins. In the daemon that is a program that failed before it declared. Offline with a query this cannot happen, because step 1 refused the report first. A caller that neither queries nor runs in the daemon (the plain-display notice of `ze config show`, the editor's plain `show`) renders no value.
6. The report sorts the values by path, then by name.
7. The text renderer prints, after the items it prints today, one block per config path holding every value of that path. Each `registered` value is an entry line under its own `# implied by:` comment line. Each `written` value is its entry line with the inline comment `# implied: replaced registered default <default> (<reason>)` on the same line. The set renderer prints one `set` line per value: under the `# implied by:` line for a `registered` value, and under a `# implied: replaced registered default <default> (<reason>)` line for a `written` one, the form a written bus rule takes today.
8. The JSON and YAML forms carry the list under a new key of `implied`, each value with `path`, `name`, `value`, `origin`, `implied-by`, and `replaced-default` for a written one.
9. `Count` and `IsEmpty` do not read the list (choice C-8, recommended), so no plain display changes. `hasImpliedRenderContent` reads it, so a report that holds only values is rendered.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Plugin server ↔ config | A value provider registered by name from `init()`; config calls it and holds no plugin name | No |
| External program ↔ display | In the daemon, the value child 1 resolved from the registration the program's Stage 1 declaration gave its process; offline, the `mandatory` word of the declaration the query read, recorded in the external declaration store by `queryExternalDeclarations` alone | No |
| Plugin server ↔ its provider | The running server, read from the publication `publishDoctorSnapshot` makes, inside one package | No |
| Daemon ↔ caller | The `{config, implied}` envelope, on every command surface | No |

### Changed-Wire Census

**Search evidence:** on 2026-11-30, searches of `internal/`, `cmd/`, `pkg/`, `test/` and `docs/` for `ImpliedReport`, `BuildImpliedReport`, `RegisterImplied`, `RecordExternalBusDecl(` and the word `implied` in Go, Python, shell, `.ci`, `.et` and `.wb` files. Positive control: the search finds the known Go writer `BuildImpliedReport` at its callers (`running_rpc.go`, `config_data.go`, `config_supplied_tools.go`, `cmd_show.go`, `model_commands_show.go`, `workbench_enrich.go`), the known Go reader `impliedEnvelopeWire`, and the Python reader embedded in `test/plugin/bus-aliased-forked-state-doctor.ci`. No shell reader of the envelope exists in the repository.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Implied envelope | writer | `handleShowConfigRunning` (`running_rpc.go`), the daemon handler of `show config running` | calls `config.BuildImpliedReport`, answers the report under `implied` | Change: `implied` gains one optional key, the list of implied values; the three existing keys keep their content |
| Implied envelope | writer | The offline handlers of `show config source` (`sourceImpliedEditorAnswer`, `config_supplied_tools.go`) and `show config dump` (`config_data.go`) | both answer `config.ImpliedEnvelope` | Change: the same key, from the same report |
| Implied envelope | reader | `renderImpliedEnvelopeText`, `impliedEnvelopeWire` (`config/cli/implied.go`) | decodes `implied` into `config.ImpliedReport` | Preserve: the key arrives with the type, and the renderer it calls prints it |
| Implied envelope | reader | The test fixture `plugin/bus-assert-implied` (`internal/test/fixture/bus_implied_fixtures.go`) | decodes with `json.Unmarshal` into its own payload, with no refusal of unknown keys | Preserve: it reads the three existing keys, which do not change |
| Implied envelope | reader | Python embedded in `test/plugin/bus-aliased-forked-state-doctor.ci` | reads `implied.participants` | Preserve: that key does not change |
| Implied envelope | reader | API clients outside the repository (REST, gRPC, MCP) | `ai/doors/system.md`, "Ze is a platform, and other people's code runs against it" | Preserve: an added optional key; documented in `docs/architecture/api/architecture.md` |
| External declaration store | writer | `queryExternalDeclarations` (`declared_schemas.go`) | builds one `ExternalBusDecl` from `q.Declaration` per queried program | Change: also records the declared `mandatory` word |
| External declaration store | writer | `joinDeclaredPlugins` (`cmd/ze/hub/declared_plugins.go`) | builds one `ExternalBusDecl` per early declaration, bus fields only | Preserve: records no `mandatory` word. The daemon's value is child 1's, resolved from the process's registration |
| External declaration store | reader | The bus compilation and validation (`lookupExternalBusDecl`, `ExternalBusDeclarations`) | read the bus fields | Preserve: they do not read the new field |
| External declaration store | reader | The value provider, only when no server is published | the offline route of step 3 | Change: reads the recorded word; never in a process where `joinDeclaredPlugins` ran, because that process publishes its server |
| Implied text and set lines | writer | `RenderImpliedText`, `RenderImpliedSet` (`implied_render.go`) | their doc comments state that the output parses again | Change: they also print the `plugin { mandatory { } }` block and the `set plugin mandatory` lines, a written entry again with its inline `# implied: replaced registered default ...` comment |
| Implied text and set lines | reader | The config parser, when an operator pastes the output, and the `round-trip-extract` mode of the fixture `plugin/bus-assert-implied` | the fixture extracts the collector's `bus` block by name | Preserve the fixture: it reads a named block. The parser accepts the new block, a written entry printed twice with the same value included (A-6), and child 1's validator accepts every entry |

### Integration Points
- `config.BuildImpliedReport` - the one function every entry point calls.
- `registry.All` and child 4's declared default - the names and the defaults.
- Child 1's resolution and the value it resolved per process - the values, one source in the daemon.
- The published running server (`doctorSnapshotSource`) - tells the daemon from an offline process.
- The external declaration store - the declared default of an external program, offline only.
- `scopeImpliedReport` - the editor's context path.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Every entry point reads the list from `BuildImpliedReport`; none asks the plugin server apart |
| No unintended coupling (components stay isolated) | Yes | Config holds a list of values keyed by config path and a registry of named providers; the section's name and the plugin names are in the plugin server's provider alone |
| No duplicated functionality (extends existing, does not recreate) | Yes | Existing Mechanisms: the report, the named-provider form, the renderers and the declaration store are extended |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No hot path is touched: the report is built on request |
| Registration over hardcoding, outbound | Yes | The provider is registered from the plugin server's `init()` |
| Registration over hardcoding, inbound | Yes | Searched for lists that would learn a plugin name or this section: the renderers print by path, the editor scope compares paths, the notice does not read the list. The external declaration store names the `mandatory` field of the Stage 1 declaration, as it names the bus fields today |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | A comment line inside a `plugin { mandatory { } }` block parses, so each entry can sit under its own `# implied by:` line in one block | `RenderImpliedText` prints `# implied by:` lines and inline comments that parse again today, outside and inside blocks | One block per entry, each under its comment, as the implied endpoints are printed: three more lines per plugin | `TestRenderImpliedTextValuesParseAgain`, written first | unvalidated |
| A-2 | Child 1 lands the section as a free-form `name value;` container whose validator accepts every registered name and every written endpoint | Child 1, AC-2 and its Existing Mechanisms | The printed block does not commit when pasted; the round trip of AC-1 fails | `mandatory-implied.ci`, which pastes the block and commits | unvalidated |
| A-3 | Child 4 makes the declared default readable from `registry.Registration` and from the Stage 1 declaration type | Child 4, AC-15, AC-20 and AC-21; child 1's Task names child 4 as the owner of the declarations | The provider has no default to print; this child cannot start before child 4 | The `Depends` row; the claim of this spec waits on child 4 | unvalidated |
| A-4 | No existing test or fixture compares the whole text of `\| implied` | Searches of `internal/test/fixture/bus_implied_fixtures.go` and of `test/` for the notice text and for length comparisons found assertions on named items and on `Count` only | A test that compares the whole text is converted, through `ze-test-judge`, and its package joins Subsystems changed | The scoped runs of the Goal Gates | unvalidated |
| A-5 | The server can report a valid external default after the process stops | `docs/architecture/plugin/plugin-system.md`, “Startup phases and callbacks”, describes the early Stage 1 read and the refusal of changed external declarations on reload. Child 1, AC-8 and AC-9, governs the retained value. | The display could report `yes` after a failed schema join even though the program declared `no`. | `TestImpliedMandatoryInDaemonShowsResolvedValue` and the daemon case of `mandatory-implied.ci` | unvalidated |
| A-6 | A `plugin { mandatory { } }` block that holds one entry twice with the same value parses and commits, so the pasted `\| implied` output, which prints a written entry in the written configuration and again in the implied block, loads | A written bus rule with replaced defaults is printed twice the same way today, and the doc comments of `RenderImpliedText` and `RenderImpliedSet` state that their output parses again. Not yet checked for a free-form container holding one key twice | The pasted output is refused. The fallback is the in-place form the filters use (`annotateWrittenFilterLines`): the inline comment goes on the written line itself and the implied block omits the entry | `TestRenderImpliedTextValuesParseAgain` with a written entry, written first | unvalidated |
| A-7 | Child 1 keeps its resolution as one function of the plugin server, and the value it resolved for each process readable from the server | Child 1, Data Flow step 3 ("one effective value per process") and AC-9 | This child adds the accessor in `internal/component/plugin/server`, the package that holds both, and changes no other subsystem | `TestImpliedMandatoryInDaemonShowsResolvedValue` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The display grows by two lines per registered plugin, more than two hundred lines on any configuration | An operator looking for an implied filter has to scroll | Ruled (choice C-4, answered): every registered plugin. The block is printed last, after every item the configuration implies, and `\| implied \| match <word>` narrows it |
| R-2 | The plain-display notice starts to appear on every configuration | `ze config show` of an empty file prints a notice on standard error | Under the recommended answer of choice C-8, `Count` does not read the list; `TestImpliedNoticeDoesNotCountRegisteredValues`. If Thomas chooses to count them, AC-25 and this test change with his answer |
| R-3 | A caller reads `IsEmpty` to decide whether to render, and a report holding only values prints nothing | `\| implied` on a configuration with no bus and no filter prints no `plugin` block | The renderers ask `hasImpliedRenderContent`, which reads the list; AC-1 is proved on such a configuration |
| R-4 | The editor under a context path drops the list, because the scoped report is built from the three lists it knows | `show \| implied` under `edit plugin` prints no entry | AC-27 and `TestScopeImpliedReportKeepsValuesUnderTheirPath` |
| R-5 | The value shown differs from the value the daemon acts on | An entry shows `yes` for a plugin the daemon leaves out | One source: in the daemon the provider reads the value child 1 resolved for each running process, never a second record of its declaration (the hub's `ExternalBusDecl` carries no `mandatory` word). Offline, where no process and no resolved value exist, it applies child 1's own resolution to the declaration the query read. `TestImpliedMandatoryInDaemonShowsResolvedValue` puts a disagreeing `mandatory` word in the store and finds the resolved value shown |
| R-6 | The two routes read different inputs, the process's registration in the daemon and the query record offline, and they disagree for one program | The entry of an external program shows its declared `no` offline and `yes` in the daemon | Both inputs are the same Stage 1 declaration decoded by `rpc.DecodeDeclaration` (child 4), and both go through child 1's one resolution; AC-26 is proved on both routes with the same external program |
| R-9 | `show config running \| implied` is asked after the server is published and before its plugins start | An external entry shows `yes` because no process holds a value yet | The provider refuses with an error naming the cause and "run the command again once ze has started its plugins", from the not-started state the publication already reports (`ErrDoctorSnapshotNotStarted`); `TestImpliedMandatoryBeforePluginsStartIsRefused` |
| R-10 | A test that publishes a server leaves it published, so a later offline test takes the daemon route | An offline test reads a resolved value it never set | Tests that publish withdraw in `t.Cleanup` (`withdrawDoctorSnapshot`), as the doctor snapshot tests do |
| R-7 | A build flavor registers other plugins, so a test that names the full list fails under a feature tag | A red only under one tag | The tests compare the list with `registry.All` and name single plugins that every flavor holds |
| R-8 | A plugin is registered twice under two names of one compiled plugin (an alias) | Two entries for one plugin | The key is child 1's key: the registered name. The provider lists what `registry.All` answers and nothing else |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | The display of `\| implied`: a missing or a wrong entry. Nothing that runs reads the display |
| How is it reverted? | A revert of the implementation commits; no stored state and no config format changes |
| Who else touches this path? | Every caller of `config.BuildImpliedReport`, the offline query that fills the external declaration store, and child 1's resolution of each plugin's value |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `show config running \| implied` on a daemon | → | the value provider, the report and the text renderer | `test/plugin/mandatory-implied.ci` |
| `show config source file <f> \| implied \| json` with no daemon | → | the offline query, the declaration store and the provider | `test/parse/mandatory-implied-offline.ci` |
| `show \| implied` in the editor under `edit plugin` | → | `scopeImpliedReport` and the set renderer | `test/editor/mandatory-implied-editor.et` |

## Acceptance Criteria

The ids continue those of the set. The former AC-1 of the design of commit
7114ff7df0 is AC-1 here, rewritten for choice C-4 answered as every
registered plugin, and the clause of its former AC-2 about `| implied` is
AC-17 here. AC-25 to AC-30 are this child's own. AC-2 to AC-16 and AC-18 to
AC-24 are the other children's.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A configuration with no `plugin` section, on a running daemon | `show config running` prints no `plugin` section. `show config running \| implied` prints one `plugin { mandatory { } }` block holding one entry per plugin registered in the build, sorted by name, each with the default that plugin declares, each under the line `# implied by: registration of <plugin>`. `\| implied \| json` and `\| implied \| yaml` list the same entries, each with the path `plugin/mandatory`, its name, its value, the origin `registered` and the reason. Pasting the printed block into the configuration commits | A plugin compiled out of the build has no entry: it is not registered, so its name would be refused if written |
| AC-17 | The operator wrote `bgp-bmp no;` under `plugin { mandatory { } }` | `show config running` prints that entry and no other. `\| implied` prints the written configuration unchanged, with `bgp-bmp no;` in it, and in the implied block the line `bgp-bmp no; # implied: replaced registered default yes (registration of bgp-bmp)`, with no `# implied by: registration of bgp-bmp` line and no `bgp-bmp yes;` line; every other registered plugin is listed as implied. The set form prints `# implied: replaced registered default yes (registration of bgp-bmp)` above `set plugin mandatory bgp-bmp no`. `\| implied \| json` holds the entry with the origin `written`, the value `no` and `replaced-default` `yes` | An entry written with the plugin's own default (`bgp yes;`) is shown the same way, with `replaced registered default yes`: the operator wrote it, and the display says what his line replaced, even when the value is the same |
| AC-25 | Any configuration, on a plain display: `show config running`, `ze config show`, the editor's `show` | The output is what it is today. The notice and the `# note:` footer count the endpoints, bus rules and filters this configuration implies, and a configuration that implies none prints no notice | The mandatory entries, registered or written, are not counted: that is the recommended answer of choice C-8, because they are the same on every configuration of one build and the ruling shows them only on request. Another answer from Thomas rewrites this criterion |
| AC-26 | A configuration writes an endpoint that runs an external program, and the program's Stage 1 declaration states `mandatory no` | `\| implied` lists an entry under the endpoint's name with the value `no`, under `# implied by: registration of <endpoint>`, on the daemon and offline. A program that declares nothing of it is listed with `yes` | In a daemon, the value shown for a running external program is the value child 1 resolved for its process, whatever the external declaration store holds. A valid declaration of `no` remains visible if the subsequent schema join fails. Without a usable declaration the default is `yes` and the reason says no declaration was read. A written override still wins in both cases. Offline, a program that cannot be asked refuses the whole display, as today |
| AC-27 | Each entry point: `show config running \| implied`, `show config source file <f> \| implied`, `show config dump <f> \| implied`, and the editor's `show \| implied` in hierarchical and in set format | Each lists the same entries for the same configuration. The set format prints `set plugin mandatory <name> <value>` under the comment line, and the printed lines load. In the editor, under the context path `plugin` or `plugin mandatory` the entries are shown, and under another path, such as `bgp`, none is | None: a display that omits them hides what Ze does on the operator's behalf |
| AC-28 | A plugin is added to the build with its registration and nothing else | Its entry appears in `\| implied` with the default it declares, with no edit outside its own package. Config code holds neither the section's name nor a plugin's name: a second value provider registered under another name and another config path is rendered the same way | None |
| AC-29 | The pages that describe what `\| implied` shows | Each states the mandatory entries: `docs/architecture/api/architecture.md` ("Owner ruling: registered defaults, overrides, and `\| implied`", and a row of its Design decisions section for requirement 7 of the ruling), `docs/architecture/config/syntax.md`, `docs/guide/plugins.md` and `docs/guide/configuration.md` | The ruling record under `plan/records/` is history and is not rewritten |
| AC-30 | The existing tests of `\| implied` (`bus-implied-view`, `bus-implied-round-trip`, `bus-implied-offline`, `bus-implied-editor`, and the unit tests of the three packages) | Each passes with its assertions unchanged | A test found to compare the whole text of the display is converted to hold the new block, through `ze-test-judge`; none is weakened |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 3 | Asks what Ze assumed for him | `show config running \| implied` → provider → renderer | `mandatory-implied.ci` |
| 3b | Makes one plugin optional from what he read | copies the printed `bgp-bmp yes;`, changes it to `no`, commits → the entry is shown as written, and `\| implied` shows it beside the default `yes` it replaced and no longer lists that default as implied | `mandatory-implied.ci` |
| 3c | Checks a file before he loads it, with no daemon | `show config source file <f> \| implied` → offline query → provider | `mandatory-implied-offline.ci` |

Story 3 keeps the number of the design of commit 7114ff7df0; stories 1, 2
and 5 are child 1's and story 4 is child 3's.

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestImpliedReportListsMandatoryEntryOfEveryRegisteredPlugin` | AC-1: one value per registration of `registry.All`, with its declared default, origin and reason | |
| `TestImpliedReportGivesWrittenMandatoryEntryItsReplacedDefault` | AC-17: a written entry, with either value, has the origin `written`, the written value and the declared default as its replaced default, and no `registered` value of the same name exists | |
| `TestRenderImpliedTextWrittenValueCarriesReplacedDefault` | AC-17: the implied block prints the written entry's line with `# implied: replaced registered default yes (registration of bgp-bmp)` on it, and no `# implied by:` line for it; the set form prints the same comment above its `set` line | |
| `TestImpliedMandatoryEntryOfExternalEndpointUsesDeclaredDefault` | AC-26: with no server published, the `mandatory` word the offline query recorded for an external endpoint is the default child 1's resolution uses | |
| `TestImpliedMandatoryInDaemonShowsResolvedValue` | AC-26, R-5: with a server published and started, the value shown for an external endpoint is the one child 1 resolved for its process, while the store holds a disagreeing word | |
| `TestImpliedMandatoryBeforePluginsStartIsRefused` | R-9: a server published and not started refuses the report with the error that says to run the command again | |
| `TestImpliedMandatoryEntryOfUndeclaredEndpointIsYes` | AC-26. With no declaration or override, show `yes` and explain why. | |
| `TestImpliedMandatoryAfterSchemaJoinFailure` | AC-26. Retain a valid declared `no` after a failed join. A written `yes` shows the default it replaced. | |
| `TestImpliedNoticeDoesNotCountRegisteredValues` | AC-25: `Count`, `IsEmpty` and both notices ignore the list | |
| `TestRenderImpliedTextValuesParseAgain` | AC-1, A-1, A-6: the printed block parses and holds each entry under its comment line, and the whole output of a configuration with a written entry parses and validates | |
| `TestRenderImpliedSetValuesParseAgain` | AC-27: the printed `set` lines load | |
| `TestRenderImpliedTextOfValuesOnly` | R-3: a report that holds only values is rendered | |
| `TestScopeImpliedReportKeepsValuesUnderTheirPath` | AC-27: kept under `plugin` and `plugin mandatory`, dropped under `bgp` | |
| `TestImpliedValueProvidersAreCalledByName` | AC-28: a second provider's values are reported and rendered, in sorted name order | |
| `TestOfflineQueryRecordsMandatoryWord` | AC-26, R-6: `queryExternalDeclarations` records the declared word beside the bus fields, and an absent field reads as not declared | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| none | N-A: the feature takes no numeric input | N-A | N-A | N-A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `mandatory-implied` | `test/plugin/` | A daemon with a BGP configuration and an external endpoint that declares `mandatory no`. Plain `show config running` holds no `plugin` section. `\| implied` holds `bgp yes;` under `# implied by: registration of bgp` and the endpoint's entry with `no`; `\| implied \| json` holds the same entries with origin `registered`. The printed block is pasted into the configuration with one entry changed to `no` and committed; afterwards plain `show config running` prints the block, and `\| implied` prints no `# implied by: registration of` line and shows each entry with `# implied: replaced registered default` on its line | |
| `mandatory-implied-offline` | `test/parse/` | With no daemon, `show config source file <f> \| implied` and `show config dump <f> \| implied` list the entries, the external endpoint's with its declared `no`; `ze config show <f>` prints the written file on standard output and no notice for a file that implies nothing else | |
| `mandatory-implied-editor` | `test/editor/` | In the editor, `show \| implied` lists the entries at the root and under `edit plugin`, in both formats, and lists none under `edit bgp` | |

The external program that declares `mandatory no` is the fixture child 1
adds for its `mandatory-external-declares-no` test; this child adds none.

## Subsystems changed
- `internal/component/config` - the implied report holds a list of implied values filled by providers registered by name, each with its origin and, for a written entry, the registered default it replaced; the text and set renderers print it, a written entry with its replaced default in the inline `# implied:` form; the notice count does not read it (choice C-8, recommended); the offline query records the `mandatory` word of the declaration it read.
- `internal/component/plugin/server` - the value provider of `plugin > mandatory`, registered from `init()`: one entry per registered plugin and per written external endpoint, each the value child 1's resolution gives. In the daemon it reads the value child 1 resolved for each process of the running server, published as the doctor snapshot's server is; with no server in the process it applies child 1's resolution to the declaration the offline query recorded.
- `internal/component/cli` - the editor's scope keeps the implied values that lie under its context path.

The daemon's early declaration read is not changed: it records the bus fields only, as today, and the daemon's value of an external plugin is the one child 1 resolves from the registration that read gives the process (R-5, and the Changed-Wire Census).

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | The section is child 1's; no node is added |
| YANG validation constraints | No | Child 1's |
| YANG custom validators | No | Child 1's |
| CLI commands/flags | No | No command and no pipe operation is added; `\| implied` exists on every command that shows a configuration |
| CLI grammar (keyword before value) | N-A | No command is added |
| Editor autocomplete | No | Child 1 completes the names and the values |
| Functional test for new RPC/API | Yes | The Functional Tests table |
| Pipe completeness | Yes | The answer of the three `show config` commands gains a list under `implied`; `\| json`, `\| yaml` and `\| text` are proved in `mandatory-implied.ci`, and the text form comes from the registered envelope renderer |
| Env var registration | No | None is added |
| Doctor check for runtime dependencies | N-A | No file, socket, port or kernel dependency is added |
| Doctor code per problem class | N-A | The display produces no problem class: its one refusal, an external program that cannot be asked, exists today with its fix |
| Prometheus counters/metrics | No | A display has none |
| BGP family surface | N-A | No family, capability or attribute |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope changed? | Yes | The configuration feature page under `features/`, in the phase that adds the display |
| 2 | Config syntax changed? | No | The section is child 1's; `docs/architecture/config/syntax.md` gains what `\| implied` shows of it |
| 3 | CLI command added/changed? | Yes | The answer of `show config running`, `source` and `dump` under `\| implied`: `docs/architecture/api/architecture.md` |
| 4 | API/RPC added/changed? | Yes | The `implied` object of the envelope gains a key: `docs/architecture/api/architecture.md` |
| 5 | Plugin added/changed? | No | none |
| 6 | Has a user guide page? | Yes | `docs/guide/plugins.md`, `docs/guide/configuration.md` |
| 7 | Wire format changed? | No | none |
| 8 | Plugin SDK/protocol changed? | No | The Stage 1 field is child 4's (its AC-21), documented by child 4 in `docs/plugin-development/protocol.md` |
| 9 | RFC behavior implemented? | No | none |
| 10 | Test infrastructure changed? | No | none |
| 11 | Affects daemon comparison? | No | none |
| 12 | Internal architecture changed? | Yes | `docs/architecture/api/architecture.md`: the report's fourth list, the named value providers, and the decision row for requirement 7 |
| 13 | Route metadata keys? | No | none |
| 14 | Prometheus counters? | No | none |
| 15 | Registered plugin, command, capability or inventory changed? | No | none |
| 16 | Changed source files referenced by doc source anchors? | Yes | Derived at implementation by `./le spec citation anchors` |
| 17 | Existing docs show examples for this area? | Yes | `docs/guide/plugins.md` and `docs/guide/configuration.md` show `\| implied` output |

## Design presentation

### What changes

`| implied` shows the mandatory value of every plugin. For each plugin
registered in the build, and for each external program the configuration
writes as an endpoint, it prints the line an operator would write under
`plugin { mandatory { } }`, with the default the plugin declares, under a
comment that says what implies it: `# implied by: registration of <plugin>`.
The JSON and YAML forms list the same entries.

Plain `show config` does not change: it prints the entries the operator
wrote and nothing else. Under the recommended answer of choice C-8 its notice
counts only what the configuration itself implies. An entry the operator
wrote is shown as written; `| implied` shows it again beside the registered
default it replaced, on the same line, as it shows a written bus rule that
replaced registered defaults today, and lists no implied default for that
plugin.

The value shown is the one Ze acts on. In the daemon it is the value child 1
resolved for each running plugin; with no daemon it is child 1's resolution
over the written entries and the declarations, an external program's read by
starting it in query mode.

Config code learns no plugin and no section. It gains a list of implied
values keyed by config path, filled by providers registered by name, and the
plugin server registers the one for `plugin > mandatory`.

### Before and after

The examples keep the numbers of the design of commit 7114ff7df0, where 1
and 2 are this child's.

1. **`show config running`**, nothing written under `plugin`. Before and after: no `plugin` section, and no notice for a configuration that implies nothing else.

2. **`show config running | implied`**, a BGP configuration. Before: the written configuration, then the implied endpoints, bus rules and filters. After: the same, then one block `plugin { mandatory { ... } }` that holds, for every registered plugin in name order, the comment line `# implied by: registration of bgp` followed by the entry line `bgp yes;`, then `# implied by: registration of bgp-bmp` and `bgp-bmp yes;`, and so on for each plugin of the build.

2a. **The same, after the operator wrote `bgp-bmp no;`.** The written configuration holds `plugin { mandatory { bgp-bmp no; } }` with no mark. The implied block lists every other plugin under its `# implied by:` line, and holds for `bgp-bmp` the one line `bgp-bmp no; # implied: replaced registered default yes (registration of bgp-bmp)`, with no `bgp-bmp yes;` line. In set format: `# implied: replaced registered default yes (registration of bgp-bmp)` then `set plugin mandatory bgp-bmp no`.

2b. **The same, with an external endpoint `looking-glass` whose program declares `mandatory no`.** The implied block also holds `# implied by: registration of looking-glass` and `looking-glass no;`. With no daemon, `show config source file router.conf | implied` prints the same line, read from the program started in query mode.

2c. **`show config running | implied | json`.** Before: `implied` holds `endpoints`, `participants` and `filters`. After: it also holds a list of values, each with the path `plugin/mandatory`, the name `bgp`, the value `yes`, the origin `registered` and the reason `registration of bgp`.

2d. **The editor, `show | implied` in set format.** After: for each plugin, the comment line `# implied by: registration of bgp` and the line `set plugin mandatory bgp yes`.

2e. **`ze config show router.conf`**, a file that implies no endpoint, bus rule or filter. Before and after, under the recommended answer of choice C-8: the file on standard output, and no notice on standard error.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Show only the plugins this configuration starts (choice C-4, option a) | Not what was ruled: his words name "all the plugin", each of which "register their name". An operator who plans to add a section could not read the value its plugin would start with |
| A fourth list of the report typed for this section, with its own renderer | Config code would name a plugin section and its two values. The list of values keyed by config path costs the same code and names nothing |
| One block per entry, as the implied endpoints are printed | Five lines per plugin instead of two, for the same content |
| Mark each implied entry with an inline `# implied:` comment on its own line | The page keeps the inline form for a written line the display shows with what it replaced or gained; a whole implied line goes under `# implied by:` |
| Show a written entry as written and nothing more, dropping it from the implied list | The display would hide the default the operator's line replaced, against the Design decisions row "One display shows every registered default beside what the operator wrote, the defaults a written list replaced" and the syntax page's "plus what any written override replaced" |
| Put the replaced default on the written line itself, in the written configuration, as the filters' inserted members are (`annotateWrittenFilterLines`) | The set form has no in-place annotation of a written line, and the closer kin, a written bus rule that replaced registered defaults, is printed again in the implied block. Kept as the fallback of A-6 |
| Record the `mandatory` word in the external declaration store at both fill points, and read the store on both routes | In the daemon the store would be a second copy of the declaration child 1 resolves the value from, filled by the hub at another point; two copies of one fact, which can disagree with the value the daemon acts on |
| Pass the running server to the provider through `ImpliedOptions`, as the live compiled bus is passed | Every caller inside the daemon would have to pass it (the workbench and the daemon-served `source` and `dump` pass nothing today), and a caller that forgot would read the offline route in the daemon. The publication the doctor snapshot already makes is found by the provider itself |

### Documents departed from

none

### Choices for Thomas

Choice C-4 of the design of commit 7114ff7df0 is answered by the ruling
(every registered plugin) and recorded under Key Design Decisions. The ruling
does not answer the two choices below: it says the entries are "not shown
unless using | implied", and is silent on the count a plain display prints
and on the web workbench.

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-8 | Whether the plain-display notice counts the mandatory entries. Today `ze config show router.conf` of a file that implies nothing prints the file and nothing on standard error, and `show config running \| text` ends with no `# note:` line; a file that implies two endpoints and one filter prints `3 implied item(s) active — use \| implied to view` on standard error, and the footer `# note: 3 implied item(s) active; run with \| implied to display them` | (a) recommended: not counted. The output above stays as it is, and the notice keeps telling the operator that this configuration implies something (AC-25). (b) counted: every configuration, an empty file included, prints the notice, with a number that is the count of registered plugins of the build plus what the file implies; the same file prints another number on a build with other feature tags, and AC-25, R-2 and `TestImpliedNoticeDoesNotCountRegisteredValues` are rewritten to count them | |
| C-9 | Whether the web workbench shows the mandatory entries. Today, opening `bus > endpoint` in the workbench lists the written endpoints and, as read-only rows marked implied with their reason, the endpoints the configuration implies (`appendImpliedWorkbenchRows`), with nothing asked; no other section shows implied rows | (a) recommended: none. Opening `plugin > mandatory` shows the entries the operator wrote and nothing else, as the ruling's "not shown unless using \| implied" reads for every display that has no `\| implied`; a web user reads them with `show config running \| implied` in the workbench's command line. (b) read-only rows: opening `plugin > mandatory` shows, below the written entries, one read-only row per registered plugin, more than a hundred in a full build, each with its default and `registration of <plugin>`, as `bus > endpoint` shows implied endpoints; `internal/component/web` joins Subsystems changed, with its pages | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the report holds implied values from named providers, and the plugin server's provider answers one entry per registered plugin.
   - Tests: `TestImpliedReportListsMandatoryEntryOfEveryRegisteredPlugin`, `TestImpliedReportGivesWrittenMandatoryEntryItsReplacedDefault`, `TestImpliedValueProvidersAreCalledByName`, `TestImpliedNoticeDoesNotCountRegisteredValues`
   - Verify: `| implied | json` on a daemon lists the entries; the text form does not print them yet.
2. **Phase: Renderers and scope** -- the text and set renderers print the values, and the editor's scope keeps them.
   - Tests: `TestRenderImpliedTextValuesParseAgain`, `TestRenderImpliedTextWrittenValueCarriesReplacedDefault`, `TestRenderImpliedSetValuesParseAgain`, `TestRenderImpliedTextOfValuesOnly`, `TestScopeImpliedReportKeepsValuesUnderTheirPath`, `mandatory-implied-editor`
   - Verify: AC-1, AC-17, AC-25, AC-27.
3. **Phase: The two routes** -- in the daemon the provider reads the value child 1 resolved per process through the published server; with none published, the offline query records the declared word and the provider applies child 1's resolution to it.
   - Tests: `TestImpliedMandatoryInDaemonShowsResolvedValue`, `TestImpliedMandatoryBeforePluginsStartIsRefused`, `TestOfflineQueryRecordsMandatoryWord`, `TestImpliedMandatoryEntryOfExternalEndpointUsesDeclaredDefault`, `TestImpliedMandatoryEntryOfUndeclaredEndpointIsYes`, `TestImpliedMandatoryAfterSchemaJoinFailure`, `mandatory-implied`, `mandatory-implied-offline`
   - Verify: AC-26, AC-30.
4. **Phase: Pages** -- every page of AC-29, each in the phase that makes it wrong; this phase checks none is left.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| No central list | No file names a plugin to give it an entry, and no file under `internal/component/config` holds the words `plugin` and `mandatory` as a section name |
| One value | In the daemon the value shown is the one child 1 resolved for the process; offline it is child 1's resolution over the query's declaration. No code fills or reads a `mandatory` word in `cmd/ze/hub`, and no second default exists |
| Replaced default shown | A written entry appears in `\| implied` with the default it replaced on its line, in text and set form |
| Every entry point | The four entry points and both editor formats show the same entries |
| Plain display unchanged | `Count`, `IsEmpty` and both notices do not read the list |
| Both routes | An external program's entry is the same with and without a daemon |
| Output parses again | The printed block and the printed `set` lines load and commit |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The entries on a daemon | `mandatory-implied.ci`, run by the main thread |
| The entries with no daemon | `mandatory-implied-offline.ci` |
| The entries in the editor | `mandatory-implied-editor.et` |
| The pages of AC-29 | `./le doc check all` on the edited pages |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Declared text in a comment | The name of an external endpoint and its declared word are printed in a comment and in a config line: both pass through the quoting and the comment cleaning the renderers apply today |
| Bounded output | The list is bounded by the registry and by the written endpoints; nothing a peer or a remote caller sends adds an entry |
| Authorization | The display needs the same right as `show config running`; it shows no secret |
| Offline query | The display starts an external program only in query mode, as today, and never its run loop |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| An existing test's new expectation is refused by the test judge | The refusal stands: fix the code |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The parent design showed the entries of the plugins a config starts and left the other reading as a choice. The ruling's own words had already answered it; a choice is checked against the recorded words before it is put to the owner.
- The first revision dropped a written entry from the display and kept the hub's second record of an external declaration. Both were judged against what the code already does: a written bus rule is shown with the defaults it replaced, and the daemon's value is the one child 1 resolves, so the display follows both rather than beside them. Two choices it had settled alone (the notice count, the workbench) went to Thomas.
- Naming the fourth list for its section was the first design. Asking what config code would answer for a second section that registers defaults showed the typed list to be a central enumeration, and the list keyed by config path removed it.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| none | - | This child owns no journal row; the set's two rows are child 1's |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Answered, the former choice C-4: `\| implied` lists every plugin registered in the build | The plugins this config starts | Requirement 7 of the ruling, in his words: "a configuration section with all the plugin which would be implied (not shown unless using \| implied)" and "by default all plugin register their name and the value is yes" |
| The report gains a list of implied values keyed by config path, filled by providers registered by name | A list typed for `plugin > mandatory` | Config code names no feature (`ai/META-DECISIONS.md`, "Code and dependencies") |
| One block per config path, each implied entry under its own `# implied by:` line | One block per entry; an inline comment | The page's form for a whole implied item, at two lines per plugin |
| A written entry is printed again in the implied block with `# implied: replaced registered default <default> (<reason>)` on its line | Show it as written only; annotate the written line in place | The existing form of a written bus rule that replaced registered defaults (`ruleNeedsImpliedDisplay`, `formatRuleAnnotation`), which the architecture page's row "One display shows every registered default" requires |
| In the daemon the value shown is the one child 1 resolved for each running process; offline it is child 1's resolution over the declaration the query read | The external declaration store on both routes, filled by the offline query and by the hub | One source: the daemon keeps no second record of the declaration child 1 resolves from, and offline the query's declaration is the only one there is |
| The provider tells the daemon from an offline process by the server the plugin server publishes (`doctorSnapshotSource`) | A field of `ImpliedOptions` every daemon caller fills | No caller can forget it, and config code learns nothing |
| With no declaration, show the written override or the fallback `yes` and explain the missing declaration | Omit the endpoint or refuse the display | Child 1 uses the same precedence at startup. A failed offline query already refuses the display. |

## Known Limitations

- The display lists a plugin under its registered name. An endpoint written under another name that runs a compiled plugin has no entry of its own: one entry covers every endpoint of that plugin, as child 1 keys it.
- The entries are those of the build that answers. A file checked offline by one build and loaded by another with other feature tags can show other entries.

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
- [ ] AC-1, AC-17 and AC-25 to AC-30 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/config/`, the same for `./internal/component/config/cli/`, `./internal/component/plugin/server/` and `./internal/component/cli/`, then the named tests of `./le test functional plugin`, `./le test functional parse` and `./le test functional editor`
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
