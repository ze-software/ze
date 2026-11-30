# Spec: doctor-reports-failed-plugin-startup-2-mandatory-implied-display

| Field | Value |
|-------|-------|
| Status | design |
| Scope | config |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | The owner ruling of 2026-11-29 makes every plugin mandatory by a default the plugin registers, and an operator who cannot see that default cannot know which line to write to change it. Nothing Ze does on an operator's behalf may be hidden, so the registered entries must be shown by the one display option that shows every implied item. |
| RFC gaps | - |
| Depends | `plan/release/fixes/spec-doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot.md` |
| Phase | Child 2 of the set `plan/release/fixes/spec-doctor-reports-failed-plugin-startup.md`, written on 2026-11-30 from the ruling of 2026-11-29 and the design of commit 7114ff7df0. The same day its criteria were renumbered AC-1, AC-17 and AC-25 to AC-30, so that no id collides with another child's. `## Design documents` holds a row for every derived page and decision row; the design waits for `ze-design-judge`, then for Thomas |
| Handoff | - |
| Updated | 2026-11-30 |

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
3. An entry the operator wrote is shown as written and is no longer listed as
   implied.
4. An external program the configuration writes as an endpoint gets the same
   entry, under its endpoint name, with the default its Stage 1 declaration
   states.

Choice C-4 of the design of commit 7114ff7df0 asked which entries
`| implied` shows: the plugins this config starts, or every plugin compiled
into ze. Thomas's words in the ruling (voice-transcribed) answer it as every
registered plugin: "we should have a configuration section with all the
plugin which would be implied (not shown unless using | implied)" and "by
default all plugin register their name and the value is yes".

The registration default, the value that holds the boot and the validation
of written entries are child 1,
`plan/release/fixes/spec-doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot.md`.
The essential-service declarations and their `ze doctor` warning are child 3,
`plan/release/fixes/spec-doctor-reports-failed-plugin-startup-3-essential-service-warning.md`.
This child waits on child 1, which adds the section, the two declarations and
the Stage 1 field this display reads.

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
  → Constraint: the display prints valid configuration that parses again.
- [ ] `ai/doors/system.md`, `ai/doors/config-yang.md`, `ai/doors/plugin-infra.md`, `ai/doors/commands-cli.md`, `ai/doors/hub-engine.md`, `ai/doors/appliance.md`
  → Constraint: the engine never enumerates plugins; the names come from the registry and from the endpoints the config writes.
  → Constraint: a compiled-in and an external plugin differ only in how they reach the bus, so an external program's entry shows the default its declaration states, with and without a daemon.
  → Constraint: config code holds no knowledge of one plugin or one section; a feature reaches it through a registration.
- [ ] `plan/release/fixes/spec-doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot.md` - child 1
  → Decision: the key of an entry is the plugin's registered name, or the endpoint name of an external program; one entry covers every endpoint that runs the same compiled plugin.
  → Decision: the value of a plugin is the written entry, else the default its registration or its Stage 1 declaration states, else `yes`.
  → Constraint: the section is a free-form `name value;` container, so a printed entry is the same line an operator writes, and the validator child 1 registers accepts every registered name and every written endpoint.

**Key insights:**
- The implied report already has the shape this needs: providers registered from `init()`, a sorted report, a text renderer and a set renderer whose output parses again, and four entry points that all call `config.BuildImpliedReport`.
- The report holds three typed lists, each for one feature (endpoints, bus rules, filters). A fourth list typed for this section would make config code name a plugin section; a list of implied values keyed by their config path does not.
- The plain-display notice counts what a configuration implies. A registered default is the same on every configuration of one build, so counting it would put the notice on every display and remove what the notice tells.
- An external program's default is known only from its declaration. The offline routes already ask each written external program for its declaration before they build the report, and refuse the whole report when one cannot be asked.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/config/implied.go` - `ImpliedReport` holds `Endpoints`, `Participants` and `Filters`. `BuildImpliedReport` asks, when offline, every unrecorded external endpoint for its declaration (`queryUnrecordedExternalEndpoints`) and refuses the whole report on a failure; it then calls the one bus provider and every named filter provider, and sorts. `RegisterImpliedBusProvider` holds one function; `RegisterImpliedFilterProvider` holds a map of functions by name, called in sorted name order. `Count` counts endpoints, filters and the rules whose origin is not `written`; `IsEmpty` is `Count` of zero. `ImpliedOriginRegistered` is the origin of a registered default.
- [ ] `internal/component/config/implied_render.go` - `RenderImpliedText` prints the written text, then each implied endpoint as a whole `bus { }` block under one `# implied by: <reason>` comment, then the participant blocks, then the filter comments; it answers the written text unchanged when `hasImpliedRenderContent` is false. `RenderImpliedSet` prints the same items as `set` lines under `# implied by:` comment lines. `ImpliedNoticeLine` and `ImpliedPlainNotice` print the count of `Count` and answer nothing for zero.
- [ ] `internal/component/config/register_bus.go` - `ExternalBusDecl` keeps, per external endpoint, the participant nodes, sends and receives it declared. `RecordExternalBusDecl` has three callers: `publishDeclaredSchemas` and `queryUnrecordedExternalEndpoints` (offline, through `queryExternalDeclarations`) and `joinDeclaredPlugins` (the daemon).
- [ ] `internal/component/config/declared_schemas.go` - `queryExternalDeclarations` starts each external program in query mode, judges its declaration through the Stage 1 check table and builds one `ExternalBusDecl` from it.
- [ ] `internal/component/config/cli/implied.go` - `renderImpliedEnvelopeText` decodes the `{config, implied}` envelope into `config.ImpliedReport` and renders it with `config.RenderImpliedText`.
- [ ] `internal/component/config/cli/running_rpc.go` - `handleShowConfigRunning`, the daemon handler of `show config running | implied`, builds the report from the running tree with the server's auto-loaded endpoints and compiled bus, and answers the envelope.
- [ ] `internal/component/config/cli/cmd_show.go` - `showConfigTo` (`ze config show`) prints the written config on standard output and `ImpliedPlainNotice` on standard error.
- [ ] `internal/component/plugin/server/register_implied.go` - the plugin server registers the bus provider and the graph edge provider from `init()`.
- [ ] `internal/component/plugin/server/autoload_reasons.go` - `provideImpliedBus` answers from the live compiled bus in the daemon and from an offline evaluation otherwise. `EvaluateImpliedEndpoints` answers the plugins a config loads without a written endpoint. `collectExplicitEndpointSets` reads the written endpoints of a tree through `config.ExtractPluginsFromTree`.
- [ ] `internal/component/cli/model_commands_show.go` - `cmdShowImplied` is the editor's `show | implied`, in hierarchical and in set format. `scopeImpliedReport` answers the report unchanged at the root and, under a context path, builds a new report from the endpoints, participants and filters that lie under the path: a list it does not copy is dropped. `attachImpliedPlainNotice` sets the status line from `ImpliedPlainNotice`.
- [ ] `cmd/ze/hub/declared_plugins.go` - `joinDeclaredPlugins` records, for each external plugin that declared before the full parse, one `ExternalBusDecl` built from its early declaration.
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
- `| implied` also shows the registered `plugin > mandatory` entries, on all four entry points and in every format.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Implied report | `config.ImpliedReport`, `config.BuildImpliedReport`, `sortImpliedReport` (`implied.go`) | Collects implied endpoints, bus rules and filters from registered providers, sorted | Extends: a fourth list, implied values, each a config path, a name, a value, the origin `registered` and what implies it |
| Named providers | `config.RegisterImpliedFilterProvider`, `snapshotImpliedProviders` | A package registers a named function from `init()`; the report calls every one in sorted name order | Extends: the same registration form for implied values, so config code names neither the section nor a plugin |
| The plugin server's providers | `register_implied.go`, `provideImpliedBus` (`autoload_reasons.go`) | The plugin server registers what it knows of the bus | Extends: it registers the value provider of `plugin > mandatory` beside them |
| Text and set renderers | `config.RenderImpliedText`, `config.RenderImpliedSet`, `hasImpliedRenderContent` (`implied_render.go`) | Print each implied item as configuration under `# implied by:` | Extends: they print the implied values grouped by config path, each under its own `# implied by:` line |
| Registered origin | `config.ImpliedOriginRegistered` | Marks a bus rule that runs by registration | Extends: the origin of every entry of this spec |
| Plain-display notice | `ImpliedReport.Count`, `IsEmpty`, `ImpliedPlainNotice`, `ImpliedNoticeLine` | Tell a plain display how many implied items this configuration has | Does not apply: an implied value is not counted. It is the same on every configuration of one build, so counting it would print the notice on every display, an empty configuration included (Key Design Decisions) |
| Why a plugin is loaded | `EvaluateImpliedEndpoints`, `AutoLoadReason`, `Server.AutoLoadedEndpoints` | Answers the plugins a config starts without a written endpoint | Does not apply: choice C-4 is answered as every registered plugin, so the entries do not depend on what the config starts |
| The plugin registry | `registry.All`, `registry.Registration` | Holds every plugin of the build, each with what it declared | Extends: the source of the entries' names; child 1 adds the declared default this spec reads |
| The mandatory value | child 1: the value resolution of the plugin server, the written entries read from the tree, the validator of `plugin > mandatory` | Decides what a start failure does, and refuses an unknown name or value | Extends: the display reads the same written entries and the same defaults, so it shows the value the daemon acts on |
| External declaration store | `config.ExternalBusDecl`, `RecordExternalBusDecl`, `lookupExternalBusDecl` (`register_bus.go`); filled by `queryExternalDeclarations` and by `joinDeclaredPlugins` (`cmd/ze/hub`) | Keeps what each external endpoint declared for the bus, offline and in the daemon | Extends: it also keeps the `mandatory` word the program declared, as the string it declared, from the same fill points. Config stores it and never reads it; the provider reads it |
| Offline declaration query | `queryUnrecordedExternalEndpoints` (`implied.go`) | Asks every written external program before the report is built and refuses on a failure | Extends by use, unchanged: the offline entry of an external program is always read from a declaration, or the report is refused |
| Editor scope | `scopeImpliedReport` (`internal/component/cli/model_commands_show.go`) | Keeps the items under the editor's context path | Extends: an implied value is kept when its config path lies under the context path, or the context path lies under it |
| `\| implied` pipe operation | `pipeOpImplied`, declared on `show config running`, `show config source` and `show config dump` | One declared operation, handled the same for every caller | Does not apply: no operation is added or changed |
| Envelope renderer | `renderImpliedEnvelopeText`, `impliedEnvelopeWire` (`config/cli/implied.go`) | Decodes the envelope into `config.ImpliedReport` | Extends through the type: the new list arrives with it |
| Workbench implied rows | `appendImpliedWorkbenchRows` (`workbench_enrich.go`) | Always shows implied endpoints and participants as read-only rows | Does not apply: the ruling shows the entries only on request ("not shown unless using \| implied"), and the workbench has no such request. A web user asks through the command surface |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | The entries come from the registry through a provider the plugin server registers; no list of plugins is written |
| `ai/doors/config-yang.md` | Boundaries | `internal/component/config` | "Config text changes through a parsed tree or `set` lines only." | agrees | The display prints entries as configuration lines and as `set` lines; it edits no text |
| `ai/doors/plugin-infra.md` | Boundaries | `internal/component/plugin/server` | "The engine never enumerates plugins." | agrees | The provider reads `registry.All` and the written endpoints |
| `ai/doors/commands-cli.md` | Boundaries | `internal/component/cli` | "A handler answers data, never text." | agrees | The daemon and offline handlers answer the report as data; text is rendered by the registered renderer |
| `ai/doors/hub-engine.md` | Boundaries | `cmd/ze/hub` | "The hub and the Engine carry no BGP knowledge." | agrees | The hub copies one more field of the declaration it already records; it names no plugin |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "One display shows every registered default beside what the operator wrote" | agrees | The registered mandatory defaults are shown by that display, each with what implies it |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "places an inline `# implied: ...` comment on the same line after the statement naming what was added and why" | agrees | No written line is modified: a written entry is printed as written, and an implied entry is a whole line under `# implied by:` |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "is published through one queryable implied-filter seam carrying direction, position, reference and `implied-by` reason" | agrees | The filter seam is not changed; the value providers follow its registration form |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/config` | "starts each declared external program in query mode, never its run loop" | agrees | The offline entry of an external program is read from that query; no program is started otherwise |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "It may narrow the answer, extend it, transform it, or deliver it somewhere" | agrees | `\| implied` stays the one pipe operation; its answer gains a list |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "The pipe wins: a command path names the subject" | agrees | Kept: the implied display stays a pipe operation after the command path, and no command line is rewritten |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "A command may override any generic pipe operation that" | agrees | Kept: the implied display stays a pipe operation after the command path, and no command line is rewritten |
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
| `docs/architecture/config/syntax.md` | Bus Block | `internal/component/config` | "Registered defaults run with nothing written." | agrees | The page gains the mandatory entries among the registered defaults the display shows (AC-29) |
| `docs/guide/configuration.md` | Message Bus Delivery | `internal/component/config` | "displays those defaults" | agrees | The page gains the mandatory entries (AC-29) |
| `docs/guide/plugins.md` | Reading the delivery graph | `cmd/ze/hub` | "prints the registered defaults beside what you" | agrees | The page gains the mandatory entries (AC-29) |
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
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` | "A Ze release is named by calendar version with" | agrees | Not touched: no release name is read or written |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/component/config` | "The automatic update is for Linux only. The appliance" | agrees | Not touched: nothing is installed or updated |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "`ze init` claims every discovered device by default, including" | agrees | Not touched: `ze init` is not changed |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "`ze init --confirm` takes only an explicit answer: `yes`" | agrees | Not touched: `ze init` is not changed |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "An ExaBGP script is an ordinary bus endpoint that" | agrees | Kept: an ExaBGP script stays an ordinary endpoint, and gets its entry like any external program |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at" | agrees | Not touched: no UPDATE delivery changes |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "The proposed alarm defaults apply together. A missing relay" | agrees | Not touched: no fleet page or alarm changes |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Thomas chose the following rule for Resource high at" | agrees | Not touched: no fleet page or alarm changes |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "When a critical alarm becomes visible again after its" | agrees | Not touched: no fleet page or alarm changes |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "For Force complete on a staged rollout, Thomas chose" | agrees | Not touched: no fleet page or alarm changes |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "The post-release device page offers the same authorized alarm rows" | agrees | Not touched: no fleet page or alarm changes |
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
| `ai/doors/appliance.md` | Where it sits | `internal/component/config` | - | silent | No word on the implied display; the system update backend it covers is not changed |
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
| `docs/architecture/appliance/builder.md` | Kernel command line | `cmd/ze/hub` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/plugin-development/testing.md` | Checking That a Program Is a Valid Plugin | `cmd/ze/hub` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/pki/pki-store.md` | Decisions | `cmd/ze/hub` | - | silent | No word on the implied display; nothing it describes changes |
| `ai/rules/evidence.md` | Directives | `cmd/ze/hub` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/guide/l2tp.md` | Configuration | `cmd/ze/hub` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/architecture/host/observability.md` | Decisions | `cmd/ze/hub` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/guide/appliance.md` | Prepare the build-host command | `cmd/ze/hub` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/guide/operator-access-rbac.md` | 1. Start from the Ubuntu install page | `cmd/ze/hub` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/guide/config-reload.md` | Triggering a Reload | `cmd/ze/hub` | - | silent | No word on the implied display; nothing it describes changes |
| `docs/guide/web-interface.md` | Starting the Web Server | `cmd/ze/hub` | - | silent | No word on the implied display; nothing it describes changes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- One of the four entry points of Current Behavior, with `| implied`.
- Each plugin's declared default: `registry.Registration` for a compiled-in plugin, the Stage 1 declaration for an external program (both added by child 1).
- The written entries of `plugin { mandatory { } }` in the tree the display was asked for.

### Transformation Path
1. Offline, `BuildImpliedReport` asks every written external program that has no recorded declaration, as today, and refuses the whole report when one cannot be asked. The record now also keeps the `mandatory` word of the declaration.
2. `BuildImpliedReport` calls every registered value provider in sorted name order, beside the bus and filter providers.
3. The plugin server's provider answers one implied value for each plugin of `registry.All` and for each endpoint of the tree that runs an external program, except those the tree writes an entry for. The path is `plugin > mandatory`, the name is the entry's key, the value is the declared default, the origin is `registered`, and the reason is `registration of <name>`.
4. An external endpoint with no recorded declaration gets the value `yes`, as child 1 resolves it, with a reason that says no declaration was read.
5. The report sorts the values by path, then by name.
6. The text renderer prints, after the items it prints today, one block per config path holding every value of that path, each entry line under its own `# implied by:` comment line. The set renderer prints one `set` line per value under the same comment line.
7. The JSON and YAML forms carry the list under a new key of `implied`.
8. `Count` and `IsEmpty` do not read the list, so no plain display changes.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Plugin server ↔ config | A value provider registered by name from `init()`; config calls it and holds no plugin name | No |
| External program ↔ display | The `mandatory` word of its Stage 1 declaration, kept in the external declaration store by the offline query and by the daemon's early declaration read | No |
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
| Implied envelope | reader | API clients outside the repository (REST, gRPC, MCP) | `ai/doors/commands-cli.md`, "Who depends on it from outside" | Preserve: an added optional key; documented in `docs/architecture/api/architecture.md` |
| External declaration store | writer | `queryExternalDeclarations` (`declared_schemas.go`), `joinDeclaredPlugins` (`cmd/ze/hub/declared_plugins.go`) | the two places that build an `ExternalBusDecl` | Change: both keep the declared `mandatory` word |
| External declaration store | reader | The bus compilation and validation (`lookupExternalBusDecl`, `ExternalBusDeclarations`) | read the bus fields | Preserve: they do not read the new field |
| Implied text and set lines | writer | `RenderImpliedText`, `RenderImpliedSet` (`implied_render.go`) | their doc comments state that the output parses again | Change: they also print the `plugin { mandatory { } }` block and the `set plugin mandatory` lines |
| Implied text and set lines | reader | The config parser, when an operator pastes the output, and the `round-trip-extract` mode of the fixture `plugin/bus-assert-implied` | the fixture extracts the collector's `bus` block by name | Preserve the fixture: it reads a named block. The parser accepts the new block, and child 1's validator accepts every entry |

### Integration Points
- `config.BuildImpliedReport` - the one function every entry point calls.
- `registry.All` and child 1's declared default - the names and the values.
- The external declaration store - the default of an external program.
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
| A-3 | Child 1 makes the declared default readable from `registry.Registration` and from the Stage 1 declaration type | Child 1, Task item 1 and the Changed-Wire Census | The provider has no value to print; this child cannot start before child 1 | The `Depends` row; the claim of this spec waits on child 1 | unvalidated |
| A-4 | No existing test or fixture compares the whole text of `\| implied` | Searches of `internal/test/fixture/bus_implied_fixtures.go` and of `test/` for the notice text and for length comparisons found assertions on named items and on `Count` only | A test that compares the whole text is converted, through `ze-test-judge`, and its package joins Subsystems changed | The scoped runs of the Goal Gates | unvalidated |
| A-5 | Every external program of a running daemon is in the external declaration store, or failed before it declared | `ai/doors/plugin-infra.md`: the daemon runs each declared external plugin before the full parse and reads its declaration; a reload that declares other external plugins is refused | An external plugin's entry shows `yes` while its declaration says `no` | `TestImpliedMandatoryEntryOfExternalEndpointUsesDeclaredDefault`, through the daemon in `mandatory-implied.ci` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The display grows by two lines per registered plugin, more than two hundred lines on any configuration | An operator looking for an implied filter has to scroll | Ruled (choice C-4, answered): every registered plugin. The block is printed last, after every item the configuration implies, and `\| implied \| match <word>` narrows it |
| R-2 | The plain-display notice starts to appear on every configuration | `ze config show` of an empty file prints a notice on standard error | `Count` does not read the list; `TestImpliedNoticeDoesNotCountRegisteredValues` |
| R-3 | A caller reads `IsEmpty` to decide whether to render, and a report holding only values prints nothing | `\| implied` on a configuration with no bus and no filter prints no `plugin` block | The renderers ask `hasImpliedRenderContent`, which reads the list; AC-1 is proved on such a configuration |
| R-4 | The editor under a context path drops the list, because the scoped report is built from the three lists it knows | `show \| implied` under `edit plugin` prints no entry | AC-27 and `TestScopeImpliedReportKeepsValuesUnderTheirPath` |
| R-5 | The value shown differs from the value the daemon acts on | An entry shows `yes` for a plugin the daemon leaves out | The provider reads the same declared default and the same written entries as child 1's resolution; a written entry is never listed as implied |
| R-6 | The declaration store is filled at one fill point and not at another | The entry of an external program shows its declared `no` offline and `yes` in the daemon | AC-26 is proved on both routes with the same external program |
| R-7 | A build flavor registers other plugins, so a test that names the full list fails under a feature tag | A red only under one tag | The tests compare the list with `registry.All` and name single plugins that every flavor holds |
| R-8 | A plugin is registered twice under two names of one compiled plugin (an alias) | Two entries for one plugin | The key is child 1's key: the registered name. The provider lists what `registry.All` answers and nothing else |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | The display of `\| implied`: a missing or a wrong entry. Nothing that runs reads the display |
| How is it reverted? | A revert of the implementation commits; no stored state and no config format changes |
| Who else touches this path? | Every caller of `config.BuildImpliedReport`, and the fill points of the external declaration store |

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
| AC-17 | The operator wrote `bgp-bmp no;` under `plugin { mandatory { } }` | `show config running` prints that entry and no other. `\| implied` prints it once, in the written configuration, with no implied mark, and lists every other registered plugin as implied | An entry written with the plugin's own default (`bgp yes;`) is shown as written too: the operator wrote it, so Ze implies nothing for it |
| AC-25 | Any configuration, on a plain display: `show config running`, `ze config show`, the editor's `show` | The output is what it is today. The notice and the `# note:` footer count the endpoints, bus rules and filters this configuration implies, and a configuration that implies none prints no notice | The registered mandatory entries are not counted: they are the same on every configuration of one build, and the ruling shows them only on request |
| AC-26 | A configuration writes an endpoint that runs an external program, and the program's Stage 1 declaration states `mandatory no` | `\| implied` lists an entry under the endpoint's name with the value `no`, under `# implied by: registration of <endpoint>`, on the daemon and offline. A program that declares nothing of it is listed with `yes` | In a daemon, an external program that failed before it declared is listed with `yes` and the reason says that no declaration was read: that is the value child 1 acts on. Offline, a program that cannot be asked refuses the whole display, as today |
| AC-27 | Each entry point: `show config running \| implied`, `show config source file <f> \| implied`, `show config dump <f> \| implied`, and the editor's `show \| implied` in hierarchical and in set format | Each lists the same entries for the same configuration. The set format prints `set plugin mandatory <name> <value>` under the comment line, and the printed lines load. In the editor, under the context path `plugin` or `plugin mandatory` the entries are shown, and under another path, such as `bgp`, none is | None: a display that omits them hides what Ze does on the operator's behalf |
| AC-28 | A plugin is added to the build with its registration and nothing else | Its entry appears in `\| implied` with the default it declares, with no edit outside its own package. Config code holds neither the section's name nor a plugin's name: a second value provider registered under another name and another config path is rendered the same way | None |
| AC-29 | The pages that describe what `\| implied` shows | Each states the mandatory entries: `docs/architecture/api/architecture.md` ("Owner ruling: registered defaults, overrides, and `\| implied`", and a row of its Design decisions section for requirement 7 of the ruling), `docs/architecture/config/syntax.md`, `docs/guide/plugins.md` and `docs/guide/configuration.md` | The ruling record under `plan/records/` is history and is not rewritten |
| AC-30 | The existing tests of `\| implied` (`bus-implied-view`, `bus-implied-round-trip`, `bus-implied-offline`, `bus-implied-editor`, and the unit tests of the three packages) | Each passes with its assertions unchanged | A test found to compare the whole text of the display is converted to hold the new block, through `ze-test-judge`; none is weakened |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 3 | Asks what Ze assumed for him | `show config running \| implied` → provider → renderer | `mandatory-implied.ci` |
| 3b | Makes one plugin optional from what he read | copies the printed `bgp-bmp yes;`, changes it to `no`, commits → the entry is shown as written and no longer as implied | `mandatory-implied.ci` |
| 3c | Checks a file before he loads it, with no daemon | `show config source file <f> \| implied` → offline query → provider | `mandatory-implied-offline.ci` |

Story 3 keeps the number of the design of commit 7114ff7df0; stories 1, 2
and 5 are child 1's and story 4 is child 3's.

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestImpliedReportListsMandatoryEntryOfEveryRegisteredPlugin` | AC-1: one value per registration of `registry.All`, with its declared default, origin and reason | |
| `TestImpliedReportOmitsWrittenMandatoryEntries` | AC-17: a written entry, with either value, is not listed as implied | |
| `TestImpliedMandatoryEntryOfExternalEndpointUsesDeclaredDefault` | AC-26: the recorded `mandatory` word of an external endpoint is the value shown | |
| `TestImpliedMandatoryEntryOfUndeclaredEndpointIsYes` | AC-26: no recorded declaration reads as `yes`, with the reason that says so | |
| `TestImpliedNoticeDoesNotCountRegisteredValues` | AC-25: `Count`, `IsEmpty` and both notices ignore the list | |
| `TestRenderImpliedTextValuesParseAgain` | AC-1, A-1: the printed block parses and holds each entry under its comment line | |
| `TestRenderImpliedSetValuesParseAgain` | AC-27: the printed `set` lines load | |
| `TestRenderImpliedTextOfValuesOnly` | R-3: a report that holds only values is rendered | |
| `TestScopeImpliedReportKeepsValuesUnderTheirPath` | AC-27: kept under `plugin` and `plugin mandatory`, dropped under `bgp` | |
| `TestImpliedValueProvidersAreCalledByName` | AC-28: a second provider's values are reported and rendered, in sorted name order | |
| `TestExternalDeclarationStoreKeepsMandatoryWord` | AC-26, R-6: the offline query and the daemon's early read both record the word | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| none | N-A: the feature takes no numeric input | N-A | N-A | N-A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `mandatory-implied` | `test/plugin/` | A daemon with a BGP configuration and an external endpoint that declares `mandatory no`. Plain `show config running` holds no `plugin` section. `\| implied` holds `bgp yes;` under `# implied by: registration of bgp` and the endpoint's entry with `no`; `\| implied \| json` holds the same entries with origin `registered`. The printed block is pasted into the configuration with one entry changed to `no` and committed; afterwards plain `show config running` prints the block, and `\| implied` prints no `# implied by: registration of` line | |
| `mandatory-implied-offline` | `test/parse/` | With no daemon, `show config source file <f> \| implied` and `show config dump <f> \| implied` list the entries, the external endpoint's with its declared `no`; `ze config show <f>` prints the written file on standard output and no notice for a file that implies nothing else | |
| `mandatory-implied-editor` | `test/editor/` | In the editor, `show \| implied` lists the entries at the root and under `edit plugin`, in both formats, and lists none under `edit bgp` | |

The external program that declares `mandatory no` is the fixture child 1
adds for its `mandatory-external-declares-no` test; this child adds none.

## Subsystems changed
- `internal/component/config` - the implied report holds a list of implied values filled by providers registered by name; the text and set renderers print it; the notice count does not read it; the external declaration store keeps the declared `mandatory` word.
- `internal/component/plugin/server` - the value provider of `plugin > mandatory`, registered from `init()`: one entry per registered plugin and per written external endpoint, except the written entries.
- `internal/component/cli` - the editor's scope keeps the implied values that lie under its context path.
- `cmd/ze/hub` - the daemon's record of an external plugin's early declaration keeps the declared `mandatory` word.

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
| 8 | Plugin SDK/protocol changed? | No | The Stage 1 field is child 1's |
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
wrote and nothing else, and its notice counts only what the configuration
itself implies. An entry the operator wrote is shown as written and is no
longer listed as implied.

Config code learns no plugin and no section. It gains a list of implied
values keyed by config path, filled by providers registered by name, and the
plugin server registers the one for `plugin > mandatory`.

### Before and after

The examples keep the numbers of the design of commit 7114ff7df0, where 1
and 2 are this child's.

1. **`show config running`**, nothing written under `plugin`. Before and after: no `plugin` section, and no notice for a configuration that implies nothing else.

2. **`show config running | implied`**, a BGP configuration. Before: the written configuration, then the implied endpoints, bus rules and filters. After: the same, then one block `plugin { mandatory { ... } }` that holds, for every registered plugin in name order, the comment line `# implied by: registration of bgp` followed by the entry line `bgp yes;`, then `# implied by: registration of bgp-bmp` and `bgp-bmp yes;`, and so on for each plugin of the build.

2a. **The same, after the operator wrote `bgp-bmp no;`.** The written configuration holds `plugin { mandatory { bgp-bmp no; } }` with no mark. The implied block lists every other plugin and no `bgp-bmp` line.

2b. **The same, with an external endpoint `looking-glass` whose program declares `mandatory no`.** The implied block also holds `# implied by: registration of looking-glass` and `looking-glass no;`. With no daemon, `show config source file router.conf | implied` prints the same line, read from the program started in query mode.

2c. **`show config running | implied | json`.** Before: `implied` holds `endpoints`, `participants` and `filters`. After: it also holds a list of values, each with the path `plugin/mandatory`, the name `bgp`, the value `yes`, the origin `registered` and the reason `registration of bgp`.

2d. **The editor, `show | implied` in set format.** After: for each plugin, the comment line `# implied by: registration of bgp` and the line `set plugin mandatory bgp yes`.

2e. **`ze config show router.conf`**, a file that implies no endpoint, bus rule or filter. Before and after: the file on standard output, and no notice on standard error.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Show only the plugins this configuration starts (choice C-4, option a) | Not what was ruled: his words name "all the plugin", each of which "register their name". An operator who plans to add a section could not read the value its plugin would start with |
| A fourth list of the report typed for this section, with its own renderer | Config code would name a plugin section and its two values. The list of values keyed by config path costs the same code and names nothing |
| Count the entries in the plain-display notice | The notice would appear on every configuration, an empty one included, with a number that depends on the build; it would stop telling the operator that this configuration implies something, and every test that reads the count would change |
| One block per entry, as the implied endpoints are printed | Five lines per plugin instead of two, for the same content |
| Mark each entry with an inline `# implied:` comment on its own line | The page keeps the inline form for a written line the display modifies; a whole implied line goes under `# implied by:` |
| Show the entries as read-only rows of the web workbench | The workbench has no request for implied items: it would show more than a hundred rows always, against "not shown unless using \| implied" |
| The plugin server answers the daemon's entries from its running processes, and the offline routes from the declaration store | Two sources for one value, which can disagree. The store is filled on both routes from the same declaration |

### Documents departed from

none

### Choices for Thomas

Choice C-4 of the design of commit 7114ff7df0 is answered by the ruling
(every registered plugin) and recorded under Key Design Decisions. This
child leaves no choice open.

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| - | none | - | - |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the report holds implied values from named providers, and the plugin server's provider answers one entry per registered plugin.
   - Tests: `TestImpliedReportListsMandatoryEntryOfEveryRegisteredPlugin`, `TestImpliedReportOmitsWrittenMandatoryEntries`, `TestImpliedValueProvidersAreCalledByName`, `TestImpliedNoticeDoesNotCountRegisteredValues`
   - Verify: `| implied | json` on a daemon lists the entries; the text form does not print them yet.
2. **Phase: Renderers and scope** -- the text and set renderers print the values, and the editor's scope keeps them.
   - Tests: `TestRenderImpliedTextValuesParseAgain`, `TestRenderImpliedSetValuesParseAgain`, `TestRenderImpliedTextOfValuesOnly`, `TestScopeImpliedReportKeepsValuesUnderTheirPath`, `mandatory-implied-editor`
   - Verify: AC-1, AC-17, AC-25, AC-27.
3. **Phase: External programs** -- the declaration store keeps the declared word at its fill points, and the provider reads it.
   - Tests: `TestExternalDeclarationStoreKeepsMandatoryWord`, `TestImpliedMandatoryEntryOfExternalEndpointUsesDeclaredDefault`, `TestImpliedMandatoryEntryOfUndeclaredEndpointIsYes`, `mandatory-implied`, `mandatory-implied-offline`
   - Verify: AC-26, AC-30.
4. **Phase: Pages** -- every page of AC-29, each in the phase that makes it wrong; this phase checks none is left.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| No central list | No file names a plugin to give it an entry, and no file under `internal/component/config` holds the words `plugin` and `mandatory` as a section name |
| One value | The value shown is read from the declaration and the written entries child 1 reads; no second default exists |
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
| The plain-display notice does not count an implied value | Count them | The notice says that this configuration implies something. A registered default is constant for a build, and the ruling shows it only on request |
| One block per config path, each entry under its own `# implied by:` line | One block per entry; an inline comment | The page's form for a whole implied item, at two lines per plugin |
| An external program's default is read from the external declaration store on both routes | The running process in the daemon, the store offline | One source, filled from the same declaration by the offline query and by the daemon's early read |
| An external endpoint with no recorded declaration is listed with `yes` and a reason that says so | Omit it; refuse the display | It is the value child 1 acts on for a plugin that failed before it declared; offline, the display is already refused before this point |
| The web workbench shows none of the entries | Read-only rows in the `plugin > mandatory` table | The ruling shows them only on request, and the workbench has no request |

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
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/config/`, the same for `./internal/component/config/cli/`, `./internal/component/plugin/server/`, `./internal/component/cli/` and `./cmd/ze/hub/`, then the named tests of `./le test functional plugin`, `./le test functional parse` and `./le test functional editor`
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
