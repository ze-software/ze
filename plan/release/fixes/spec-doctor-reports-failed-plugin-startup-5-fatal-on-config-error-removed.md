# Spec: doctor-reports-failed-plugin-startup-5-fatal-on-config-error-removed

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | A registration field that decides nothing must not stay in the tree: a plugin author who sets `FatalOnConfigError` after child 1 would believe a refused configuration stops ze by that flag, when the operator's `mandatory` value is the only decider. |
| RFC gaps | - |
| Depends | spec-doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot |
| Phase | Child 5 of the set `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md`, split from child 1 on 2026-11-30. Design written. `## Design documents` complete on 2026-11-30 (46 pages, 30 decision rows, each section read); The judge refused the text of digest cd59a34f4e3a the same day; this revision answers it: the BGP boot refusal and `bgp-refuses-config-boot-refused.ci` moved to child 1 (its AC-12), so AC-16 is the deletion alone and no AC of this child checks a start outcome; each sentence child 1 makes false, and the `optionalboot` unit test, is given to exactly one child; the `hub-architecture.md` row's explanation is corrected; Current Behavior counts the `gr` comments. Owed next: the judge (`ze-design-judge`) |
| Handoff | - |
| Updated | 2026-11-30 |

## Task

Remove the registration flag `FatalOnConfigError` once nothing reads it.

Child 1 of this set
(`plan/post-release/features/spec-doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot.md`)
makes the operator's `plugin { mandatory { } }` value the only decider of a
plugin's failure at start and deletes the flag's one reader,
`configRefusalIsFatal`. From then on the field
`registry.Registration.FatalOnConfigError`, its lookup
`registry.IsFatalOnConfigError` and the six registrations that set it are
dead. This child deletes them, with the comments and the pages that still
describe the flag, so the tree states one rule. The ruling it follows is
`plan/records/ruling-essential-services-hold-boot.md` (requirement 10: the
value decides, not what the plugin is).

The goal: no declaration, comment or page in the tree says a registration
flag makes a plugin's configuration refusal stop ze. That each of the six
plugins still refuses the boot when it refuses its configuration, because
its `mandatory` default is `yes`, is child 1's outcome and is proved there
(its AC-12, `bgp-refuses-config-boot-refused.ci`); this child changes no
outcome.

## Required Reading

### Architecture Docs
- [ ] `plan/records/ruling-essential-services-hold-boot.md` - the ruling
  → Decision: requirement 10 replaces requirement 3: what a plugin is no longer decides, so a per-plugin flag has no meaning left.
- [ ] `ai/rules/no-layering.md`
  → Constraint: the replaced decider is deleted, never kept beside the value. Child 1 deletes the reader; this child deletes what the reader read.
- [ ] `ai/doors/system.md`, `ai/doors/plugin-infra.md`, `ai/doors/bgp-engine.md`, `ai/doors/bgp-plugins.md`, `ai/doors/le-tooling.md`
  → Constraint: a registration field is read by every plugin's `register.go`; removing one is a compile-time change in each package that sets it, and no central list is edited.
  → Constraint: an untagged package test does not link BGP, so the tests of the six plugins run under `ze_bgp`.

**Key insights:**
- Six registrations set the flag, and one function read it. A search finds no other reader.
- The behaviour the flag bought (a BGP configuration refusal never yields a running ze without BGP) is kept by the default `yes` of child 4 and the decision of child 1, for every plugin and not only these six.

## Current Behavior

**Source files read:**
- [ ] `internal/component/plugin/registry/registry.go` - the field `Registration.FatalOnConfigError` and its doc comment ("Set by BGP because an invalid BGP config should not silently produce a running ze with no BGP"), and the lookup `IsFatalOnConfigError`.
- [ ] `internal/component/plugin/server/startup.go` - `configRefusalIsFatal`, the one caller of `IsFatalOnConfigError`; child 1 deletes it.

A search of `internal/`, `pkg/` and `cmd/` for `FatalOnConfigError` on
2026-11-30 finds, outside tests: the field and the lookup in the registry;
the one call in `startup.go`; a setting in the `register.go` of
`internal/component/bgp/plugin` and of the BGP plugins `filter_modify`, `gr`,
`llnh`, `rpki` and `rs`; comments that cite the flag or its reader in `gr`
(three: `gr.go` around line 202, "a refusal is fatal (FatalOnConfigError,
register.go)"; the comment above the setting in `register.go` around line 124,
naming `configRefusalIsFatal`; `gr_capability.go` around line 286,
"FatalOnConfigError made the refusal stop ze") and in `llnh` (one, `llnh.go`
around line 74); and the package comment of `internal/test/plugins/optionalboot`
(`register.go`), saying the test plugin does not set it. In tests it is named
by the config-refusal tests of `filter_modify`
(`TestNoPrependRefusesInboundASPathPrepend`) and `rs`
(`TestRouteServerRefusesInboundASPathPrepend`), which assert the field is set;
by two comments of `gr_capability_family_test.go` (around lines 73 and 141),
which say the flag stops ze; by `optionalboot_test.go` around line 53, which
calls `registry.IsFatalOnConfigError` to assert the provider does not set it;
and by two plugin server tests that child 1 converts
(`startup_alias_test.go`, `startup_config_refusal_test.go`). The pages that
name it are `docs/architecture/plugin/plugin-system.md` (the registration
field table), `docs/architecture/plugin/plugin-relationships.md` (the BGP
row), `docs/architecture/api/architecture.md` (the sentence "One field
decides what a rejected configuration does to startup" and a source anchor),
`docs/architecture/api/process-protocol.md` (the Stage 2 refusal paragraph),
`docs/plugin-development/protocol.md` ("Stage 2: Config") and
`docs/functional-tests.md` (the `optionalboot` paragraph).

**Who edits which mention.** Child 1 makes false every sentence that says the
flag stops ze, so child 1 rewrites them in its own work (its AC-14): the
paragraphs of `process-protocol.md`, `api/architecture.md` (with the flag's
name in its source anchor), `docs/plugin-development/protocol.md` and
`docs/functional-tests.md`, and the package comment of `optionalboot`. It
corrects the rows of `plugin-system.md` and `plugin-relationships.md` to say
nothing reads the flag. This child edits the rest: it deletes those two rows,
the field, the lookup and the six settings, rewrites the three `gr` comments,
the two `gr` test comments and the `llnh` comment to name the `mandatory`
value, converts the `filter_modify` and `rs` assertions, and removes the
`optionalboot` assertion with the lookup it calls.

**Behavior to preserve:**
- Each of the six plugins refuses a configuration it cannot serve at Stage 2, with the same message.
- A refused configuration of any of them at boot stops ze from starting in service, through its `mandatory` value: child 1's outcome (its AC-3 and AC-12), which this child does not change and does not test again.

**Behavior to change:**
- None a user sees. A plugin author can no longer set the flag.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Config-refusal flag | `registry.Registration.FatalOnConfigError`, `registry.IsFatalOnConfigError` | Before child 1, made a compiled-in plugin's Stage 2 refusal stop ze; after it, read by nothing | Replaces: deleted, with the six settings. The `mandatory` value of children 4 and 1 is what replaced it |
| The registration's default | The `mandatory` default of `registry.Registration` (child 4) | Declares `yes` for every plugin of the tree | Does not apply: the six plugins already declare `yes`; nothing is added to their registrations in place of the flag |
| Config refusal at Stage 2 | Each plugin's `OnConfigure` callback | Refuses a configuration the plugin cannot serve | Does not apply: untouched |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | A field leaves `registry.Registration` and each package that set it drops its own line; no list elsewhere names the six plugins |
| `ai/doors/plugin-infra.md` | Where it sits | `internal/component/plugin/registry` | "The `Registration` each internal plugin hands `registry.Register` from `init()`" | agrees | The field leaves that `Registration`; the registry stays a leaf, and after child 1 nothing in the plugin server reads it. The door names neither the flag nor its lookup |
| `ai/doors/bgp-engine.md` | Traps | `internal/component/bgp/plugin` | "An untagged package test does not link BGP" | agrees | The owed tests of the six BGP packages run under `ze_bgp`; the reactor is untouched, only the registration loses a line |
| `ai/doors/bgp-plugins.md` | Where it sits | `internal/component/bgp/plugins/filter_modify`, `gr`, `llnh`, `rpki`, `rs` | "Nothing names it in a list" | agrees | Each plugin drops the line in its own `register.go`; no list names the five |
| `ai/doors/le-tooling.md` | Boundaries | `internal/test/plugins/optionalboot` | "A bare `go test` omits the feature tags" | agrees | The owed runs go through `./le test unit pkg path`, which takes the feature tags |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | `internal/component/plugin/registry`; this spec changes the page | "Each plugin registers exactly one `registry.Registration` from its `init()`." | agrees | The `FatalOnConfigError` row of the field table, as child 1 leaves it ("nothing reads it"), is deleted in this child's phase; every other field row stands |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | same page | "starts each declared external program in query mode" | agrees | The flag was never part of the Stage 1 declaration (`rpc.DeclareRegistrationInput`), so query mode and offline validation read nothing different |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin/registry`, `internal/test/plugins/optionalboot` | "A Stage 2 error response is a REFUSAL, and a dead transport is not." | agrees | A plugin's Stage 2 refusal still stops that plugin, and a dead transport is still no refusal; whether ze stops is the `mandatory` value (child 1). Child 1 rewrites the paragraph that says the flag stops ze and removes the anchor naming `configRefusalIsFatal` (its AC-14 and its `departs` row on this section); this child edits nothing in the section, and AC-16's search confirms no name of the flag is left in it |
| `docs/architecture/api/process-protocol.md` | Design decisions | same page | "Every engine operation names the message it carries" | agrees | No engine operation is added or changed |
| `docs/architecture/api/process-protocol.md` | Design decisions | same page | "never drops events on queue overflow" | agrees | Event delivery is untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | same page | "At boot, a plugin that only an optional dependency edge loads" | agrees | This child changes no boot outcome and the row names no flag: it neither stops ze for a plugin the operator never wrote nor drops one the config names. Child 1 departs from this row and rewrites it |
| `docs/architecture/api/architecture.md` | Plugin Auto-Loading | `internal/component/plugin/registry` (`registry.go`) | "has zero dependencies on plugin implementations" | agrees | The registry stays a leaf. Child 1 rewrites the sentence "One field decides what a rejected configuration does to startup" for the `mandatory` value and removes `FatalOnConfigError` from the section's source anchor (its AC-14); this child edits nothing on the page |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "it keeps the line intact and places an inline" | agrees | untouched: no `\| implied` line changes |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "Everything on the bus is a participant named by its configuration path" | agrees | untouched: no participant or message declaration changes |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "replaces the destinations its messages have by registration" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "limits who may address a participant" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "absent means everything declared, empty means nothing" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "compile into one filter per participant" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "The bus does not arbitrate between participants" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "One display shows every registered default beside what the operator wrote" | agrees | The flag was never displayed; the `mandatory` default that replaces it is shown under `\| implied` by child 2 |
| `docs/architecture/plugin/plugin-relationships.md` | bgp | `internal/component/bgp/plugin` (`register.go`); this spec changes the page | "BGP routing daemon" | agrees | The `FatalOnConfigError` row of the `bgp` table, which child 1 first corrects to "nothing reads it", is deleted; the table's other rows and the "Cross-Plugin Bus Dependencies" section that also anchors the package stand |
| `docs/functional-tests.md` | Test-Only Internal Plugins (`internal/test/plugins/`) | `internal/test/plugins/optionalboot` | "Neither plugin declares a failure policy or" | agrees | Child 1 rewrites the `optionalboot` paragraph for the value and the flag's name leaves it there (its AC-14). This child removes only the unit test's call of `registry.IsFatalOnConfigError`, which the paragraph's test anchor names by function and not by that call, so it edits nothing on the page |
| `docs/architecture/core-design.md` | 1. System Architecture | `internal/component/bgp/plugin` (`register.go`) | "Phase 1: config-path plugins (BGP, iface, fib via ConfigRoots)." | agrees | BGP keeps its `ConfigRoots`; only its flag line goes. The page names no `FatalOnConfigError` |
| `docs/architecture/core-design.md` | Design decisions | same page | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | untouched: no data-plane check changes |
| `docs/architecture/core-design.md` | Design decisions | same page | "is refused at daemon start as well as at commit, reload and `ze config validate`" | agrees | untouched; the row of 2026-11-26 after it already supersedes its start half |
| `docs/architecture/core-design.md` | Design decisions | same page | "The VPP firewall verifier, not a YANG annotation" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "Every data-plane selector names the plane it programs" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | untouched: no next-hop or filter behaviour of the six plugins changes |
| `docs/architecture/core-design.md` | Design decisions | same page | "Egress export chains configure next-hop rewriting through one underlying" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "are BGP engine steps compiled into" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "use standard last-write-wins folding" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | untouched: `filter_modify`'s next-hop sets are not edited |
| `docs/architecture/core-design.md` | Design decisions | same page | "applies only to forwarded routes" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "is published through one queryable implied-filter seam" | agrees | untouched: `filter_modify`'s filter insertions are not edited |
| `docs/architecture/core-design.md` | Design decisions | same page | "Ze always starts." | agrees | This child changes no start outcome and no AC of it checks one: deleting a field nothing reads leaves every boot as child 1 leaves it. The BGP boot refusal is child 1's AC-12, with its test, and child 1 carries and presents the departure from this row |
| `docs/architecture/core-design.md` | Design decisions | same page | "is superseded for the start: ze starts, that feature stays off" | agrees | untouched: a data-plane mismatch is not a plugin's configuration refusal |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` (`registry.go`) | "The pipe wins" | agrees | untouched: the page's anchors to the registry name `Registration.Commands` and `Registration.EventTypes`, neither of which changes |
| `docs/architecture/api/commands.md` | Design decisions | same page | "A command may override any generic pipe operation" | agrees | untouched |
| `docs/architecture/api/commands.md` | Design decisions | same page | "A pipe operation works on the answer of the command before it" | agrees | untouched |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/plugin/registry` (`registry.go`, `ResolveDependencies`) | "It loads the connected routes source itself, as a dependency its own registration declares" | agrees | untouched: no `Dependencies` declaration changes |
| `docs/guide/graceful-restart.md` | What Ze Advertises | `internal/component/bgp/plugins/gr` | "startup rather than leaving the daemon running without Graceful Restart" | agrees | Still true after this child: `bgp-gr`'s refusal at startup holds the boot through its `mandatory` default `yes` (children 4 and 1), not the flag. The three `gr` comments and the two `gr` test comments that cite the flag or its reader are rewritten to name the value |
| `docs/guide/graceful-restart.md` | Design decisions | same page | "use symmetric `short-lived` and `long-lived` containers" | agrees | untouched: the GR config shape does not change |
| `docs/architecture/wire/capabilities.md` | 9c. Link-Local Next Hop (Code 77) | `internal/component/bgp/plugins/llnh` (`llnh.go`) | "both at commit (config-verify) and at startup, where the" | agrees | Still true: `bgp-llnh`'s refusal at startup holds the boot through its `mandatory` default. Its comment that cites the flag is rewritten to name the value |
| `docs/architecture/hub-architecture.md` | Boot effects | `internal/component/plugin/registry` (`boot.go`) | - | silent | The section anchors `RunBootEffects`, which this child does not edit, and the page names neither the flag nor its lookup. The page does speak of startup failures elsewhere: "Failure policy (Stage 1)", in "Stage 1: Declaration Messages", says "Every other startup failure leaves the daemon running without that plugin", which a refusal by a plugin that sets the flag already contradicts today. That paragraph is child 1's to rewrite (its `departs` row on that section and its AC-14); deleting a field nothing reads makes no sentence of it truer or falser |
| `docs/architecture/diagnostics/crash-capture.md` | The decisions | `internal/component/plugin/registry` (`boot.go`) | - | silent | The section anchors `RunBootEffects` for crash capture; the page names neither the flag nor a configuration refusal |
| `docs/architecture/plugin/feature-gates.md` | Naming a plugin the build left out | `internal/component/plugin/registry` | - | silent | Its anchors name `ConfigNeed.PullsProvider`, `GatedConfigRootRequirements`, `GatedDataPlaneWriter`, `GatedPluginTags` and `Seal`; no gate is added or removed, and the page names no flag |
| `docs/architecture/static-routes.md` | A main-table route reaches the FIB through the Loc-RIB | `internal/component/plugin/registry` (`dataplane_writer.go`) | - | silent | The section anchors `JudgeDataPlaneWriter`; no data-plane writer changes, and the page names no flag |
| `docs/features/ai-first.md` | Structured Diagnostics | `internal/component/plugin/registry` (`doctor.go` header, "plugin doctor check registration") | - | silent | The section describes the diagnostic code table and the readiness checks; `DoctorChecks` registration is untouched, and a search of the page finds no flag and no configuration refusal |
| `docs/architecture/doctor-and-health-checks.md` | The runtime phase: checks only the daemon runs | `internal/component/plugin/registry` (`doctor.go`, `setup.go`) | - | silent | Its anchors name `validateDoctorCheckDef`, `RecordSetup`, `SetupResults` and `HardSetupFailures`; this child adds and removes no doctor code or check, and the page names no flag |
| `docs/architecture/api/update-syntax.md` | Accumulator → Family Support | `internal/component/plugin/registry` (`registry.go`) | - | silent | The anchor names `SectionRouteParserFor`; route parsing is untouched |
| `docs/architecture/bgp/structural-forwarding.md` | Receive validation and cache changes | `internal/component/plugin/registry` (`registry.go`) | - | silent | The anchors name `FencesLiveForwards` and `RelaysOnRSFastPath`; `bgp-rs` keeps both declarations, and only its flag line goes |
| `docs/architecture/config/syntax.md` | The upstream check a role inserts | `internal/component/plugin/registry` (`registry.go`) | - | silent | The anchors name the `FilterTypes` registry; no filter type changes, and the page names no flag |
| `docs/architecture/config/transaction-protocol.md` | Lifecycle | `internal/component/plugin/registry` (`registry.go`); the `// Design:` headers of the `filter_modify` and `rs` config-refusal tests | - | silent | Its anchors name `Registration.ConfigRoots`, and its refusals are transaction refusals (verify, restart), none a Stage 2 refusal stopping ze. The two test headers cite "as-path-prepend refusal", a topic this page does not hold (no section names `prepend`): the implementation that edits those tests repoints each header to the page that describes the refusal |
| `docs/architecture/decisions/001-pull-model-metrics.md` | Current Ze State | `internal/component/plugin/registry` (`registry.go`) | - | silent | The anchors name `Registration.ConfigureMetrics`; metrics are untouched |
| `docs/architecture/dns/geodns.md` | Observability | `internal/component/plugin/registry` (`registry.go`) | - | silent | The anchor names `ConfigureMetrics`; the page's one configuration refusal is geodns's own name check, not a Stage 2 refusal stopping ze |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Decisions | `internal/component/plugin/registry` (`registry.go`) | - | silent | The anchor names `PluginsForConfigPaths`; untouched |
| `docs/architecture/wire/nlri.md` | ADD-PATH Decoding for Plugin Families (RFC 7911) | `internal/component/plugin/registry` (`registry.go`) | - | silent | The anchors name `DecodeNLRIByFamily`, `SectionRouteParserFor` and `NLRISectionCarriesAttributes`; NLRI decoding is untouched |
| `docs/architecture/config/apply-ordering.md` | Phases 2 and 5, for BGP | `internal/component/bgp/plugin` (`operation.go`, `register.go`) | - | silent | The anchors name BGP's operation decomposition and its `StartAfter`; both stay, and the page names no flag |
| `docs/architecture/behavior/peer-lifecycle.md` | In-place import invalidation (RFC 8212 D-2) | `internal/component/bgp/plugin` (`operation.go`) | - | silent | The anchor names the import-layer change functions; untouched |
| `docs/architecture/bgp/egress-attribute-rules.md` | Proof | `internal/component/bgp/plugins/filter_modify` (`filter_modify.go`) | - | silent | The anchor names `medRemoveFor` and the export-chain warning; `filter_modify`'s filter is untouched |
| `docs/guide/route-policy.md` | The shared `policy` root | `internal/component/bgp/plugins/filter_modify` (`rib_evaluator.go` header) | - | silent | The section describes `modify` at a Loc-RIB attachment; no policy behaviour changes, and the page names no flag |
| `docs/architecture/meta/README.md` | Key Registry | `internal/component/bgp/plugins/gr` (a test header, "LLGR route metadata drives egress") | - | silent | The page lists route metadata keys; no key changes, and the page names no flag |
| `docs/architecture/plugin/rib-storage-design.md` | Route-server physical actors | `internal/component/bgp/plugins/rpki`, `rs` | - | silent | The anchors and headers name the ASPA caches, the RS actors, replay and retained membership; none changes, and the page names no flag |
| `docs/architecture/edge-cases/as4.md` | OPEN Message | `internal/component/bgp/plugins/rpki` (`aspa_verify.go`) | - | silent | The anchors name the ASPA neighbor-AS step; untouched |
| `docs/guide/rpki.md` | Fail-Open Safety | `internal/component/bgp/plugins/rpki` | - | silent | The anchors name RTR transport, validation, ASPA and the decorator; a search of the page finds no flag, no `fatal` and no configuration refusal |
| `docs/architecture/rib/unified-locrib.md` | The decisions | `internal/component/bgp/plugins/rpki` (a test header, "bgp-rpki publishes its ROACache to the shared policy seam") | - | silent | The ROA cache seam is untouched, and the page names no flag |
| `docs/architecture/config/yang-config-design.md` | Config Schemas: `ze-bgp-conf.yang` and siblings | `internal/component/bgp/plugins/rpki` (a test header, "the model is the schema") | - | silent | No YANG changes, and the page names no flag |
| `docs/architecture/rib-transition.md` | Current State vs. Target State | `internal/component/bgp/plugins/rs` (`dissemination.go` header, "explicit role ownership") | - | silent | Role ownership is untouched, and the page names no flag |
| `docs/guide/route-reflection.md` | Plugin Bindings | `internal/component/bgp/plugins/rs` | - | silent | The anchors name replay and destination election; the page's refusals are a prepare refusal and `send refused`, neither a Stage 2 refusal |
| `docs/architecture/api/text-parser.md` | RS physical lifecycle fields | `internal/component/bgp/plugins/rs` | - | silent | The anchors name the text parsers; untouched |
| `docs/architecture/buffer-architecture.md` | When a copy is deliberate | `internal/component/bgp/plugins/rs` (`server.go`) | - | silent | The anchor names `routeServer.dispatchStructured`; untouched |
| `docs/architecture/edge-cases/extended-message.md` | Regression boundaries | `internal/component/bgp/plugins/rs` (`server_handlers.go`) | - | silent | The anchor names the state-down withdrawals; untouched |
| `docs/architecture/api/text-coverage.md` | NLRI Family Coverage | `internal/component/bgp/plugins/rs` (`server_text.go`) | - | silent | The anchors name the text NLRI parsers; untouched |
| `docs/architecture/api/text-format.md` | Token Invariants | `internal/component/bgp/plugins/rs` (`server_text.go`) | - | silent | The anchors name the text grammar; untouched |

## Data Flow

No data moves differently. Before this child a registration carries a boolean
nothing reads; after it the boolean does not exist.

### Entry Point
- A compiled-in plugin's `registry.Register` call from `init()`.

### Transformation Path
1. Each of the six plugins hands the registry a registration without the flag.
2. At boot the plugin server resolves the plugin's `mandatory` value (child 1) from the registration's default (child 4); nothing asks the registry for a config-refusal flag.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Plugin package ↔ registry | The registration value handed over at `init()` | No |

### Integration Points
- `registry.Registration` - one field fewer.

### Changed-Wire Census

No wire changes: `FatalOnConfigError` is a field of the in-process
`registry.Registration` and was never part of the Stage 1 declaration
(`rpc.DeclareRegistrationInput` holds no such field, read on 2026-11-30), so
no external plugin, script or fixture writes or reads it.

## Risks & Assumptions

| ID | Kind | Statement | Early signal | Mitigation or validation |
|----|------|-----------|--------------|--------------------------|
| A-1 | Assumption | Child 1 has landed, so `configRefusalIsFatal` is gone and nothing reads the flag | A compile error in `internal/component/plugin/server` naming `IsFatalOnConfigError` | The Depends row; the implementation searches for a reader before it deletes |
| R-1 | Risk | The config-refusal tests of `filter_modify` and `rs` assert the flag is set, and the `optionalboot` test asserts it is not; deleting an assertion lowers what its test proves | The test names `FatalOnConfigError` or `IsFatalOnConfigError` | The two config-refusal assertions are replaced by ones on the outcome (the refusal's message, and the registration's `mandatory` default); the `optionalboot` one is removed because it guards a decider child 1 deleted; each is judged by `ze-test-judge` |
| R-2 | Risk | A comment or a page keeps describing the flag | A search for the name finds a hit outside `plan/` | AC-16 is that search |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Each of the six plugins' `registry.Register` call from `init()` | → | `registry.Registration` with no `FatalOnConfigError` field, and no `IsFatalOnConfigError` lookup | the converted `TestNoPrependRefusesInboundASPathPrepend` (`filter_modify`) and `TestRouteServerRefusesInboundASPathPrepend` (`rs`), and the package builds of every flavor; the boot outcome through the real entry point is child 1's `test/plugin/bgp-refuses-config-boot-refused.ci` (its AC-12) |

## Acceptance Criteria

The id continues those of the set (AC-1 to AC-15 are the other children's).

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-16 | The tree after this child | ze builds in every flavor with no `FatalOnConfigError` field, no `IsFatalOnConfigError` and no setting of it. A search of `internal/`, `pkg/`, `cmd/`, `docs/`, `ai/` and `test/` for `FatalOnConfigError` and for `IsFatalOnConfigError` finds nothing. The two config-refusal tests that asserted the field is set (`filter_modify`'s `TestNoPrependRefusesInboundASPathPrepend`, `rs`'s `TestRouteServerRefusesInboundASPathPrepend`) assert instead the refusal's message and that the registration's `mandatory` default is `yes`, and pass; the `optionalboot` test no longer calls the lookup and passes | Files under `plan/` (specs, records, learned summaries) keep the name: they are history. No start outcome is asserted here: child 1's AC-12 proves the BGP boot refusal |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestNoPrependRefusesInboundASPathPrepend` (`filter_modify`) and `TestRouteServerRefusesInboundASPathPrepend` (`rs`), each with its assertion on the flag replaced by one on the refusal's message and on the registration's `mandatory` default `yes`, judged by `ze-test-judge` | AC-16, R-1 | |
| The `optionalboot` test that called `registry.IsFatalOnConfigError` (`optionalboot_test.go`, around line 53), with that assertion removed, judged by `ze-test-judge`: it guarded a decider child 1 deleted, so it proves nothing once nothing reads the flag | AC-16, R-1 | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| none | - | No outcome changes: `bgp-refuses-config-boot-refused` moved to child 1 (its AC-12) on 2026-11-30 | |

## Subsystems changed
- `internal/component/plugin/registry` - the field `FatalOnConfigError` and the lookup `IsFatalOnConfigError` are deleted.
- `internal/component/bgp/plugin` - its setting removed.
- `internal/component/bgp/plugins/filter_modify` - its setting removed; its config-refusal test asserts the outcome.
- `internal/component/bgp/plugins/gr` - its setting removed; the three comments that cite the flag or its reader (`gr.go`, `register.go`, `gr_capability.go`) and the two comments of `gr_capability_family_test.go` rewritten to name the `mandatory` value. No `gr` test asserts the field.
- `internal/component/bgp/plugins/llnh` - its setting and the comment that cites the flag (`llnh.go`) removed.
- `internal/component/bgp/plugins/rpki` - its setting removed.
- `internal/component/bgp/plugins/rs` - its setting removed; its config-refusal test asserts the outcome.
- `internal/test/plugins/optionalboot` - the unit test's assertion that calls `registry.IsFatalOnConfigError`. Its package comment is child 1's.

Pages edited in the same phase: `docs/architecture/plugin/plugin-system.md`
(the field's row) and `docs/architecture/plugin/plugin-relationships.md` (the
BGP row), each as child 1 left it. The other four pages that name the flag
(`api/architecture.md`, `api/process-protocol.md`,
`docs/plugin-development/protocol.md`, `docs/functional-tests.md`) are
rewritten by child 1, which makes their sentences false; this child edits
none of them.

## Design presentation

### What changes

The registration flag `FatalOnConfigError` is deleted, with its lookup and the
six lines that set it. Nothing an operator sees changes: after child 1 the
flag decides nothing, and this child removes it so no plugin author sets a
flag that does nothing.

### Before and after

A plugin author's registration. Before: BGP's registration holds
`FatalOnConfigError: true`, and the field's comment says a refused
configuration then stops ze. After: the field does not exist; a refused
configuration stops ze because the plugin's `mandatory` default is `yes`, and
an operator who writes `bgp no;` under `plugin { mandatory { } }` starts ze
without BGP.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Delete the field in child 1, with its reader | Child 1 would name seven more directories and derive their pages for a one-line deletion in each; the reader is the decider, and it is deleted there |
| Keep the field as documentation of intent | A field nothing reads is a second, false declaration of who decides (no-layering) |

### Documents departed from

none

### Choices for Thomas

none

## Implementation Steps

1. **Phase: Delete** -- the field, the lookup, the six settings and the comments that cite the flag; the `filter_modify` and `rs` tests assert the outcome and the `optionalboot` assertion goes; the two pages' rows are deleted.
   - Tests: the Unit Tests rows
   - Verify: AC-16.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| none | - | - |

## Checklist

- [ ] Design judged by `ze-design-judge`
- [ ] AC-16 demonstrated
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/plugin/registry/` and the same for each package under Subsystems changed, and `./le repo compiles` for every flavor
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
