# Spec: config-yang-compiled-at-build-time

| Field | Value |
|-------|-------|
| Status | in-progress |
| Priority | P3 |
| Subsystem | config-cli |
| Release reason | Release-independent config yang compiled at build time work; historical findings do not establish a current product defect. |
| Scope | config |
| Depends | `spec-config-yang-definition-order` (landed) and `plan/release/fixes/spec-config-yang-one-definer-per-node.md` land first (working order of 2026-11-18, "Order against the two release fixes") |
| Phase | 3/3 |
| Handoff | - |
| Updated | 2026-12-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Cache design approval

The owner recorded approval for the independently reviewed design
`c3d8647cacf1` on 2026-12-01. A fresh checkout generates the built-in YANG
cache on its first build and Git ignores the generated outputs.
<!-- source: internal/le/spec/design/approval.go -- DesignDigest -->

## Resume audit (2026-12-01)

| Scope | State on `main` at `0c3a3bc6e1` |
|-------|-----------------------------------|
| P0–P3 | Landed together in `047f10cdf9`. `BenchmarkSchemaBuildStages` exposes the build stages. `Loader.checkStructure` walks each module once. `Resolved.reloaded` marks built-in modules as judged, and duplicate augments are refused. `loadLCPDefaults` reads the shared resolved set. `resolveJoined` still resolves the full set. |
| Definition order | Landed in `047f10cdf9` and closed in `4520dc8b26`. `definitionOrder` and `augmentKeyOf` are the reference for emission and linking. |
| One definer | The prerequisite remains in design, with the owner's ownership choices recorded on 2026-11-24. `Schema.Define` still calls `mergeContainer`. The five shared roots are `environment`, `interface`, `l2tp`, `service`, and `system`. The `observe` and `detect` nodes in the earlier audit are under separate `anomaly` and `ddos` roots. The prerequisite's design check flags two citations to the command design page whose wording changed. |
| C1–C3 | Pending. The glue still emits `embed.go` and `register.go`, readers still take goyang entries, and `resolveDefault` parses built-in module text. |

Scoped Linux unit runs passed in `config`, `config/yang`, and `l2tp/pppconfig`
with selectors for schema build stages, structural checks, joins, participant
schema, definition order, cross-module leafrefs, and LCP defaults.

### Independent review of the November design

The reviewer identified the findings below. The `Design documents`, `Design
presentation`, and revised design address them. The revised design needs its
own independent judgment from a harness supported by `resolveJudgeCaller`.

| Finding | Revision |
|---------|----------------------------------------|
| Package cycle | `config/yang` imports `command`, which imports `plugin/registry`. Put the compiled module model in a leaf package that the registry, linker, and compiler can all import. |
| Set-dependent schema and grouping consumers | `loadBusParticipants` generates and parses a module for the participant targets in the current set. Preserve the registered targets and dynamic targets through compiled grafts, including those declared by external plugins. Preserve the reusable grouping data read by `loadLCPDefaults` and needed for the bus grafts. |
| Current external plugin behavior | Preserve offline declare-mode in `publishDeclaredSchemas`, the startup join, and its existing refusals. Preserve YANG semantics the loader and validator already implement, including tested deviations and identityrefs. A deviation can remove a built-in leafref target even when the module holding the reference is outside the deviation module's import closure. The join must check affected references against the linked set. Resolve identityref derivations across that set as well. |
| Definition order and node kinds | Carry the owning module, source module or submodule, and full statement position used by `augmentKeyOf`. Include the node kinds handled by current readers, including action, anydata, and anyxml. |
| Invalid YANG build refusal | Apply the source hash decision recorded in `docs/architecture/config/yang-config-design.md`, "Design decisions". The build check must work with stale generated Go present, and the generator must diagnose invalid source without updating those files or their hashes. |

The revised design received an independent approval on 2026-12-01. Thomas
approved it for implementation with digest `fcb8a36a7b26`. The prerequisite
was separately approved with digest `ef40c5326206`. The single-owner refusal
landed in `1f6e5b3ca0`, after the five shared-root conversions.

### C1 verification

The fixture generator emits stable Go and a SHA-256 inventory from one
source snapshot. The full set, default feature set, core set, BGP with
graceful restart, an owner without augments, and an external leafref graft
matched the whole-set resolver in `TestLinkedEqualsWholeSetResolve`.
All 13 malformed schema cases and the shared lowering refusal passed.
Definition-order, deviation, identity, and source-inventory fixtures passed.
The standalone generator dependency test found no generated YANG package.
The independent implementation review found that implicit RPC input and
output were following graft arrival and that simultaneous generators could
interleave their output. The implicit-section test now runs with the opposite
arrival order, and one checkout lock covers the generator's snapshot and
publication.

### Measurement pending implementation

Take the comparison baseline after the one-definer conversion and before C2
changes the readers. Use the same full daemon feature tags, toolchain,
configuration, and host for both binaries. Report the staged schema load,
resolve, link, and lowering results as applicable, startup wall time through
`writeReadyFile`, and binary bytes. AC-6, AC-18, and AC-19 use the owner's Mac.
The owner reported that YANG loading and resolving accounted for 44% of sampled
Ze2 startup CPU on the cut-down browser lab image. Use that profile as a second
check, separate from full-daemon readiness time.

Provisional Mac run on Apple M4 Max, native Darwin/arm64, with all distro
features at `0c3a3bc6e1`. `BenchmarkSchemaBuildStages` passed with 231
resolved modules from 228 registered texts. Three repetitions used
`-benchmem -benchtime=250ms -count=3`.

| Stage | Median and range (ms) | Approximate bytes and allocations per operation |
|-------|-----------------------|------------------------------------------------|
| Source load | 43.54 (43.35–43.66) | 22.20 MB and 277,697 |
| Full resolve | 23.10 (23.08–23.35) | 15.43 MB and 236,276 |
| Lower | 3.94 (3.93–4.38) | 4.01 MB and 41,872 |

The pre-run load was 87 over 16 cores after a cold `le` build. No profile
identified the limiter, so these times are indicative. AC-26 still owes the
paired run on revisions that isolate the change.

The baseline after the single-owner conversion used `1f6e5b3ca0` on the
same Apple M4 Max with Go 1.27.4, `ze_core,ze_distro` and every manifest
feature, and `CGO_ENABLED=0`. The executable used `-trimpath -buildvcs=false`.
The daemon started from the same explicit BGP and environment config that
the after-run will use. Twenty readiness runs followed three warm-ups.

| Metric | Median | Range |
|--------|--------|-------|
| Load 229 texts | 42.55 ms | 42.55–43.06 ms |
| Resolve 232 modules | 22.46 ms | 22.23–22.67 ms |
| Lower the config schema | 3.87 ms | 3.84–4.42 ms |
| Process start to the ready file | 170.29 ms | 166.37–176.23 ms |
| Executable size | 135,040,306 bytes | |

The load average was 38.04 before the schema benchmark and 51.93 before
the daemon build over 16 cores. Repeat the same comparison with the C3
executable, interleaving the readiness runs.

## Task

Owner decisions and statements, in his words:

| Date | Subject | Words |
|------|---------|-------|
| 2026-10-16 | The goal | "compile [the YANG] at build time, use go:generate script and import" |
| 2026-10-16 | Why the compiler stays in `ze` | "I want people to be able to write their own plugins in Go or any other language and load them at startup" |
| 2026-11-17 | Start the work | "Complete in that case, write a spec for that optimization and complete the work we have done there. We can start that optimization in a different tree closed phase nine." |
| 2026-11-18 | Q11 / OD-1: per-module generated Go against "way 3" (one prepared file per build) | "Per module." |
| 2026-11-18 | OD-5: may the generator refuse a leafref whose target lies outside its module's import closure | "No leaf ref must work cross module." |
| 2026-11-18 | OD-4: child order, after a before and after example | "Yes, I keep the order of the definition." (his decision D-1 of 2026-10-28 stands) |
| 2026-11-18 | OD-2: may the `--plugin` text hand-over and the test of its case be deleted | "Okay, do what you need." |
| 2026-12-01 | Freshness of compiled YANG | "we should use/store the hash of the yang we pre-compiled and check against it to prevent to use changed yang cache" (recorded in `docs/architecture/config/yang-config-design.md`, "Design decisions") |
| 2026-12-01 | Storage of compiled YANG | "any new download would have to generate it ONCE and it is acceptable vs adding generated code to the repo" |

OD-3 is not a new owner answer. The main session told him on 2026-11-18 that
it would treat both release fixes as landing first unless he objected, and he
did not object. That sequencing stands under his "ok" of 2026-11-17 on the
one-definer fix.

History, one line: on 2026-11-17 the owner answered "3" to three ways of
pre-parsing the YANG, before the recorded design was put to him; on
2026-11-18 he chose per-module compilation, and way 3 is no longer an
alternative.

Today every process that needs the schema parses the YANG text of every linked
module and resolves it with goyang at run time. A `go:generate` step MUST
instead produce Go that the packages import, so no compiled-in module is parsed
or resolved at run time. Every check `Loader.Resolve` runs today (extensions,
patterns, `checkStructure`, enum assignment, imports, leafref paths, duplicate
augmented nodes) and every check the config schema build records
(`recordSchemaBuildError`) MUST run at generation, so a bad module fails the
build and never reaches a daemon. A leafref that crosses a module boundary
MUST work, compiled-in or external, and no valid YANG is refused to keep the
design simple.

This spec also owns the cost of the second schema build that a declared
external plugin adds to a start, handed over by
`spec-plugin-external-yang-at-startup` (R-19,
Q10). AC-18 closes it.

Scope widened 2026-11-18 (a small defect found in step P2 and fixed in the work
in hand, `91aa35862c`): an `augment` that adds a node its target already holds
was dropped in silence. Every resolve now refuses it (AC-20).

| Symptom | Evidence |
|---------|----------|
| Forty non-test call sites in 31 files ask for or build a loader (re-measured 2026-11-18) | Listed under Current Behavior. Nine build a loader of their own with `NewLoader`; 31 call `DefaultLoader` and share its one cached set |
| A broken module is found at daemon start, not at build | `DefaultLoader` returns the joined error at run time; `exaBGPSchema` (`internal/exabgp/migration/schema.go`) answers nil on any load error |
| The schema build is the largest single cost of every start | Indicative profile of 2026-11-17 below: about 290 of 430 ms |
| A start that declares one external plugin builds the module set twice | `yang.resolveDefault`, then `resolveJoined` over the same compiled-in texts plus the plugin's module |
| No longer a symptom (checked 2026-11-18): the editor validator rebuilt the schema on every call, and the CLI editor tests timed out under `-race` | `config.ValidateCustomSections` calls `YANGValidator()`, built once per module set by `yangValidatorCache` |

### Indicative evidence of 2026-11-17

Gathered on the server, a VM on a host of unknown speed. No figure here is a
recorded figure (`ai/META-DECISIONS.md`, "Test systems and labs"); the figures
that close an acceptance criterion come from the owner's Mac.

| Config, median of 12 to 15 starts | Before the external-plugin work | After it |
|-----------------------------------|---------------------------------|----------|
| No external plugin | 429 ms | 431 ms |
| Go fixture plugin declared | 524 ms | 839 ms |
| Python example declared | 500 ms | 799 ms |

CPU profile, 13 starts merged: `yang.resolveDefault` about 290 ms per start;
a declared plugin adds `joinDeclaredPlugins` → `PublishExternalModules` →
`Join` → `resolveJoined`, about 275 ms more. One build splits roughly into
110 ms of text load and 170 ms of `Resolve`.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/config/yang-config-design.md` - the loader, `Resolved`, every check, the join, the publish, the decided build-time design (section 3)
  → Constraint: `Resolved` is the only type a reader of a checked module set takes; the linked compiled schema MUST keep that property.
  → Constraint: the structural refusals (`ErrLengthOrder`, `ErrEnumValue`, `ErrEnumRestriction`, `ErrExtensionSubstatement`), `ErrUndeclaredExtension` and `ErrLeafrefPath` each name module, file location and fault; the generator MUST print the same wrapped errors with the same location.
  → Constraint: an enum's value is Ze's (`parseEnumAssignment`), never goyang's.
  → Decision: "A binary links every module a linked module imports, because the generated `register.go` of each `yang/` package blank-imports the packages registering its modules' imports". This makes a module's import closure fixed and always linked with it.
- [ ] `docs/architecture/config/syntax.md` - D-1, the order every printer follows (after the definition-order fix)
  → Constraint: a block prints its own children in source order, a `uses` at its statement's position, then augmented children by module name, then augment order. The linked value MUST give that order whatever Go init order is.
- [ ] `docs/architecture/command-ownership.md` - "YANG as Data, Not Code"
  → Constraint: the only hand-written file in a `yang/` package is the `.yang`; every Go file there is generated by one tool (`./le yang glue`).
- [ ] `docs/architecture/module-tiers.md` and `feature-gates.txt` - compile-out
  → Constraint: a gated feature's `yang/` package is reached only through a tagged blank import in `plugin/all`; the `yang/` package files carry no build tag, so a generated file there compiles exactly when its module is linked.
  → Decision: no generated output may depend on the tag set chosen at `go build`.
- [ ] `docs/contributing/ze-go-style.md` - "One type per lifecycle state", "A limit on everything"
  → Constraint: the linked schema is a state type of its own; a zero or nil value ends in a `BUG` panic as `Resolved` does today.
- [ ] `plan/post-release/engineering/spec-validated-construction-and-state-types.md` T1 and T4 - why `Resolved` exists
  → Constraint: nothing is best-effort; the generator inherits the strict policy.

### RFC Summaries (Scope: protocol)
- `rfc/short/rfc7950.md`: no wire change. The leafref rows (Sections 6.4, 6.4.1, 9.9, 9.9.2) and their tests keep their meaning and move with the code (Documentation row 9).

**Key insights:**
- Module census of 2026-11-18 (every `.yang` under `internal`, `cmd`, `pkg`, `testdata` excluded): 235 module files, 105 `augment`, 0 `deviation`, 0 `if-feature`, 0 `feature`, 7 `identity` (none used by an `identityref`), 0 `identityref`.
- Leafref census of 2026-11-18: 18 `type leafref` in 9 modules. 17 are relative paths inside their own module: `ze-geodns-conf` 1, `ze-isis-conf` 4, `ze-ospf-conf` 2, `ze-traffic-control-conf` 1, `ze-ipsec-conf` 4, `ze-authz-conf` 1, `ze-bfd-conf` 2, `ze-firewall-conf` 2 (inside `grouping then-block`, used only in its own module). One crosses a module boundary: `ze-tacacs-conf`, absolute and prefixed, `/authz:system/authz:authorization/authz:profile/authz:name`, into `ze-authz-conf`, which it imports. None is in a typedef, in an `augment`, or in a grouping another module uses. After the one-definer fix the tacacs path becomes `/sys:system/authz:authorization/...` (that spec, "Search evidence"): still a module it must import.
- A leafref verdict depends only on the leaf's import closure (section "Cross-module leafrefs"). The set-level refusals of the join (name and namespace clash, idle module, top-level redefinition, command path conflict, unheld registration, first-pass addition, duplicate augmented node) judge a set and stay at the link.
- An augmenter's `yang/` package blank-imports its target's package, so Go init order registers the target first.
- goyang cannot be fed from Go literals: `Statement` keeps its substatements in an unexported field with no constructor, `EnumType` has unexported fields, `Entry.Dir` is a map.
- Measured on 2026-10-16 (90 modules, not re-measured at 224): 2,081 entries, 1,146 leaves, 2,506 extension statements, 308 enum values, 134 patterns, depth at most 8.
- The generator MUST NOT import a package holding output of the YANG generator, or a stale generated file stops the generator from building (bootstrap). Read 2026-11-18 with `go list -deps`: `config/yang` imports goyang, `internal/component/command` and core packages; the deps of `config/yang` and of `internal/le/yang/glue` hold no `yang/` package and no YANG-glue output. They do hold `plugin/registry/gated_plugins_gen.go`, the output of `./le plugin gated-table update`, which is not this generator's.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/config/yang/register.go` - `RegisterModule(name, content)`; `RegisterModuleForTest`; `Modules()`
- [ ] `internal/component/config/yang/loader.go` - `Loader`, `Resolved`, `DefaultLoader` (`moduleSetLocked`, `resolveProcessSet`, `resolveDefault`), `sourcedModules` (`markJudged`, `sourceModules`, `augmentErrors`)
- [ ] `internal/component/config/yang/join.go` (`Join`, `ExternalModule`, `ExternalModuleFromText`, `declaredModules`, `resolveJoined`, `Resolved.reloaded`, `failingModule`, the set refusals), `join_command.go` (`refuseCommandConflicts`), `publish.go` (`PublishExternalModules`, `swapModuleSet`, `ModuleSetFixed`, `KeepsModuleSet`, `PublishedModule`, `rebuildCommandArgDefs`), `registration_held.go` (`unheldName`, `RefuseUnheldCompiledRegistrations`)
- [ ] `internal/component/config/yang/loader_reference.go` (`checkReferences`, `checkLeafrefSchema`, `checkLeafrefLoop`) and `reference_path.go` (`leafrefTarget`, `topLevelParents`, `prefixedModuleRoot`, `checkPathPrefix`, `checkStepNamespace`, `pathStatement`, `newPathContext`, `rootPathFix`); `reference_source.go` (`RegisterReferenceSource`, the `ze:reference` sources)
- [ ] `internal/component/config/yang/loader_structure.go`, `loader_abnf.go`, `loader_grammar.go`, `loader_source.go`, `loader_stages.go`, `enum_assignment.go`, `pattern.go` - the Resolve-time checks and the staged benchmark entry points
- [ ] `internal/component/config/yang_schema.go` - `PluginOnlySchema`, `YANGSchema`, `YANGValidator` (`resolvedCache`), `loadYANGModules`, `JoinExternalModules`, `PublishExternalModules`, `RefuseUnheldRegistrations`, `YANGValidatorWithPlugins`, `YANGSchemaWithPlugins`, `schemaFromResolved`, `validatorFromResolved`, `sortedKeys`, `yangChildOrder`, `validateTypedefDefault`, `validateDefaultNotIfFeature`, `recordSchemaBuildError`; `schema.go` `Schema.Define`, `mergeContainer`
- [ ] `internal/component/config/declared_schemas.go`, `cmd/ze/hub/declared_plugins.go` (`joinDeclaredPlugins`), `cmd/ze/hub/build_registrations.go` (`refuseWronglyBuilt`), `internal/component/plugin/server/stage1_schema.go` (`refuseChangedSchema`)
- [ ] `internal/component/plugin/inprocess.go` (`CollectPluginYANG`, `GetInternalPluginYANG`), `internal/component/config/loader.go` (`loadConfig`, `MergeCliPlugins`), `internal/component/bgp/config/loader.go` (`loadReactorFile`), `cmd/ze/ze_core_dispatch.go` (`zeParseGlobalFlags`)
- [ ] `internal/component/plugin/registry/registry.go` - `Registration.YANG string`; 73 non-test sites set it, each from a generated `<Var>YANG` variable
- [ ] `internal/component/config/schema/cli/main.go`, `internal/exabgp/migration/schema.go`, `internal/le/yang/glue/*.go`
- [ ] goyang with `internal/le/vendorpatch/patches/goyang-*.patch`: `vendor/github.com/openconfig/goyang/pkg/yang/entry.go`, `types.go`

**Runtime functions that build or ask for a loader today (non-test; 40 sites in 31 files, 2026-11-18):**

| File | Functions |
|------|-----------|
| `internal/component/config/yang/join.go`, `loader.go`, `enum.go`, `command_argdefs.go` | `Resolved.reloaded` (the join), `resolveDefault` (the shared set), a direct `DefaultLoader` call, the `modelArgDefs` fill |
| `internal/component/config/yang_schema.go`, `infra/authz.go`, `schema/cli/main.go`, `cli/cmd_edit.go`, `yang/cli/tree.go` | `loadYANGModules`, `JoinExternalModules`, `SchemaOf`; `validateMatchEntries`; `loadAPIRPCs`; `buildEditorCommandTree`; `addConfigNodes`, `addCommandNodes`, `AllRPCDocs`, `loadRPCParams` |
| `internal/component/l2tp/pppconfig/lcp.go` | `loadLCPDefaults` (reads `DefaultLoader` since P3) |
| `cmd/ze/hub/build_registrations.go`, `session_factory.go`, `command_meta.go`, `service_web.go` | `refuseWronglyBuilt`, `buildCommandTree`, `commandMetaSource`, `startWebServer` |
| `internal/component/plugin/server/server.go`, `stage1_commands.go` | `NewServer`, the Stage 1 command check |
| `internal/component/aihelp/aihelp.go`, `iface/validate.go`, `cli/completer.go`, `cli/validator.go`, `internal/component/cli/client/main.go`, `cli/testing/headless.go` | `CLISubcommands`, `loadSchema`, `Build`; `loadReservedIfaceNames`; `NewCompleter`; `NewConfigValidator`; `buildYANGState`; the headless setup |
| `internal/exabgp/migration/schema.go` | `exaBGPSchema` |
| `internal/le/...` | `arch/enumeration/corpus.go`, `doc/yangcontract/contract.go`, `usage.go`, `helpshape.go`, `config/claims/configclaims.go`, `cli/dispatch/resolver.go`, `cli/list/commandlist.go`, `cli/grammar/cligrammar.go`, `repo/inventory/inventory.go` |

**goyang reach** (2026-11-18): 47 non-test files import `github.com/openconfig/goyang/pkg/yang` (39 runtime, 8 under `internal/le`); 315 `*yang.Entry` type references in non-test code; 43 test files import goyang; 156 test files call `DefaultLoader` or `NewLoader`; 112 load fixture text; 200 distinct test files do one or the other; 50 call `RegisterModuleForTest`; 175 `embed.go` in `yang/` packages.

**Allocations per build, 224 modules** (P0, `BenchmarkSchemaBuildStages`, Linux VM; allocation figures are valid on any host):

| Stage | Allocations | Bytes |
|-------|-------------|-------|
| load (module texts) | 243,062 | 19.5 MB |
| process (goyang) | 191,737 | 11.3 MB |
| check-extensions | 598 | |
| check-patterns | 11,132 | |
| check-structure | 3,879 (5,510 before P1) | 526,248 (1,114,544 before P1) |
| check-references | 114 | |
| whole resolve | 207,462 | |
| lower to `config.Schema` | 35,206 | 3.3 MB |

Text load and goyang's processing are about 96% of a build's allocations; Ze's
own checks under 4%. The lowering adds about 7% more.

**External plugins today** (read at `8fb9a9295e`):

| Fact | Evidence |
|------|----------|
| An external plugin's modules (`-conf`, `-cmd`, `-api`) are joined at `ze start`, between the first pass and the full parse | `runYANGConfig` → `joinDeclaredPlugins` → `config.PublishExternalModules` → `yang.PublishExternalModules` → `yang.Join` |
| The join works from the TEXT of every compiled-in module: it parses each again and runs goyang's processing over the whole set; Ze's extension, pattern and structure checks skip the compiled-in modules (`markJudged`, P2); the leafref check judges the whole set | `resolveJoined`, `Resolved.reloaded` |
| The join judges the joined set with refusals no single module answers | `declaredModules`, `refuseIdleModules`, `refuseRedefinedRoots`, `refuseUnheldRegistrations`, `refuseFirstPassAddition`, `refuseCommandConflicts`; the table "The join refuses each case below" of the design page |
| The set is published once per process, before any keeper reads it, and never changes while the daemon runs (owner ruling 2026-11-15, "the plugin can only be changed on restarting ze") | `swapModuleSet`, `ModuleSetFixed`, `KeepsModuleSet`; `RefuseChangedDeclarations`; `refuseChangedSchema` |
| The schema caches follow the publish | `resolvedCache` keys on the `*yang.Resolved`; `rebuildCommandArgDefs` |
| Current offline config commands query external plugin declarations in `declare` mode and publish the joined schema. This supersedes the November 16 rule recorded in the old design. | `config.publishDeclaredSchemas`, `queryExternalDeclarations`, `docs/architecture/plugin/plugin-system.md`, "Design decisions" |
| A compiled-in module naming an unheld `ze:validate` or `ze:reference` name refuses `ze start`; an external one refuses the join; one judge | `refuseWronglyBuilt`, `RefuseUnheldCompiledRegistrations`, `unheldName` |
| An external and a compiled-in plugin differ only in transport (owner ruling 2026-11-17) | `docs/architecture/plugin/plugin-system.md`, "One plugin, two ways to reach the bus" |

**What `--plugin` does, and the text hand-over it carries** (read 2026-11-18):

| Question | Answer |
|----------|--------|
| Which command carries it | `ze` itself: `--plugin <name>` is a global flag of the `ze` binary, read by `zeParseGlobalFlags` (`cmd/ze/ze_core_dispatch.go`) into the plugin list `ze start`, `ze <config>` and the hub receive (`hub.Run`, `cmdStart`) |
| What it does for an operator | It adds a plugin to the start as though the config's `plugin` block declared it: `ze.<name>` for a plugin compiled into `ze`, a program for an external one (`MergeCliPlugins`, `config/loader.go`). That behaviour is not touched by this spec |
| The text hand-over it also carries | For each `--plugin` name that is a compiled-in plugin, `CollectPluginYANG` (`plugin/inprocess.go`) takes that registration's `Registration.YANG` text, and `loadConfig` and `loadReactorFile` hand it to `YANGSchemaWithPlugins` / `YANGValidatorWithPlugins`, which join it (`loadYANGModules`) unless the set already holds the identical text (`Resolved.HoldsModuleText`). An external program name yields no text |
| For whom it does work | Only for a compiled-in registration whose module no `init()` registered. Every non-test `Registration.YANG` names a generated variable of its own `yang/` package, and naming that variable imports the package whose `init()` registers the module, so the set always holds the text and the hand-over adds nothing. Only a test that registers a plugin with a literal text reaches it (`TestReloadVerifierRetainsSelectedPluginSchema`, `reloadOptionalYANG`) |
| Under per-module compilation | The case cannot exist: a compiled `Registration.YANG` is the module value, which its own package registers |

**Behavior to preserve:**
- The published external module set and the publish-once rule (`PublishExternalModules`, `ModuleSetFixed`, `KeepsModuleSet`, `PublishedModule`), and every refusal of the join with its text.
- The `--plugin` flag: a plugin named on the command line still starts, and config under its root still parses.
- The config corpus sweep that publishes fixture modules before it parses; the build-tag gate tests (`TestBuildTag_Gate*` in `cmd/ze/hub`): a generated input compiles under every tag set.
- Every refusal text and error sentinel the loader produces, now produced by the generator, or by the join for an external module, with the same file location.
- `ze schema show <module>` prints the module's YANG source (`test/parse/cli-schema-show.ci`).
- Child order D-1 as the definition-order fix builds it (owner, 2026-10-28, reaffirmed 2026-11-18).
- One definer per config node as the one-definer fix builds it: a shared root is defined by one module and augmented by the others.
- The `Resolved` accessor surface and the `BUG` panic on a zero value.
- The held-registration judge at start for compiled-in modules and at the join for external ones (`unheldName`): registrations are made by `init()`, so generation cannot judge them.
- The first-pass schema cut from the full one (`PluginOnlySchema`) and the refusal of an external node under a first-pass root.
- Every binary links the import closure of every linked module (generated blank imports).

**Behavior to change:**
- No run-time parse or resolve of a compiled-in module. The compiler stays in `ze` for external modules; a start with no external plugin calls it zero times (AC-7).
- Supported builds generate the cache when it is missing or stale. Schema defects fail generation before the daemon build.
- A start that declares an external plugin compiles that plugin's modules against their import closure and links them to the compiled-in value; it does not parse or resolve the whole compiled-in set (AC-18).
- The `--plugin` text hand-over (`CollectPluginYANG`, the module-text arguments of `YANGSchemaWithPlugins` and `YANGValidatorWithPlugins`, `loadYANGModules`, `Resolved.HoldsModuleText`) is deleted in C3, with the design page section "Joining a module that no `init()` registered" corrected and `TestReloadVerifierRetainsSelectedPluginSchema` removed in the same commit (owner go-ahead 2026-11-18). The flag stays.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The loader and its checks | `config/yang/loader.go` `Loader`, `Resolve`; `loader_structure.go`, `loader_abnf.go`, `loader_grammar.go`, `enum_assignment.go`, `pattern.go` | Parses every registered text and resolves the set in each process | Replaces at run time for compiled-in modules: the same code becomes the compiler, run at generation and for external modules; it moves to `config/yang/compiler` in C3 (package layout) |
| The checked set type | `loader.go` `Resolved` | The only type a reader of a checked module set takes | Extends: it becomes the linked compiled schema, same guarantee and accessors |
| The generated YANG glue | `internal/le/yang/glue`, `./le yang glue update` and `check` | Generates `embed.go` and `register.go` of every `yang/` package, committed, with a freshness check | Generates ignored `compiled.go` and `register.go` on the first build. The handwritten YANG and generator stay in Git. |
| Freshness of generated Go inputs | `TestYANGGlueCurrent`, `TestGeneratedPluginImportsCurrent`, `generationActions` and `generationChecks` (`internal/le/repo/generate.go`) | Every generated Go build input is committed and checked | Build entry points check the local YANG cache against its hashes and regenerate it when necessary. The byte-for-byte check remains available. |
| Daemon build runners | `internal/le/build/compile/daemon.go` `BuildDaemon`, `internal/le/build/compile/build.go` `execute`, `ze` build branch | `BuildDaemon` selects the daemon plan and hands it to `execute`, which invokes the runner. The `ze` launcher builds on first use. `DaemonInputs` in `inputs.go` inventories build inputs. | Prepare the YANG cache in the tree that will be built. Record source and compiler inputs for build provenance. |
| Development tool bootstrap | `le` `build_le`; `internal/le/repo/export/build.go` `BuildLe` | Builds a host executable from the selected checkout or Git export. | Generate the missing YANG cache with the selected tree's generator before the host build. Historical exports use their original bootstrap. |
| Module registration from `init()` | `config/yang/register.go` `RegisterModule`; each `yang/` package's `register.go` | Registers module text; blank imports order a module after its imports | Extends: registers the compiled module and links its grafts |
| The schema caches | `config/yang_schema.go` `resolvedCache`, `yangSchemaCache`, `yangValidatorCache` | Build the schema and validator once per module set, keyed on the `Resolved`, so they follow the publish | Extends (OD-8): kept, keyed on the linked value. The lowering is not compiled |
| Checked schema lowering | `config/yang_schema.go` `schemaFromResolved`, `recordSchemaBuildError` and `flushSchemaBuildErrors`; `yang_schema_order.go` `definitionOrder` | Builds `config.Schema`, collecting build errors as it lowers nodes and orders their children. | Keep one checked lowering function over a supplied linked value for generation and external joins. Keep the checks and keep their per-build state local. |
| `DefaultLoader`'s one-entry cache and the registry generation | `loader.go` `DefaultLoader`, `moduleSetLocked`, `resolveDefault`; `register.go` `modulesGeneration`, `RegisterModuleForTest` | Resolves the registered set once per generation; after a publish holds the joined set | Replaces its producer (C3): the linked value init builds. The generation key goes with `RegisterModuleForTest` (AC-14); the swap of the publish stays |
| Participant schema synthesis | `config/yang/bus_participants.go` `loadBusParticipants`, `BusParticipantTargets`; `config/register_bus.go` `collectBusParticipantTargets`; `config/yang/loader.go` `moduleSetLocked` | Collects registered and declared participant paths, emits the synthetic module for matching paths, and resolves it. The schema cache tracks the target set. | Preserve target collection and snapshot semantics. Apply the compiled participant template to the same targets without parsing synthetic text. |
| The join of an external module | `config/yang/join.go` `Join`, `declaredModules`, `resolveJoined`, `reloaded`, `failingModule`, the set refusals; `join_command.go` | Parses every compiled-in text again, resolves the whole set with the external modules, then judges it | Extends: the seam the external-plugin spec built for this spec. The compile of the external modules against their import closure moves before it (`compiler.CompileExternal`); `Join` links compiled modules and keeps every set refusal and its text. Its input type changes from texts to compiled modules; its callers stay |
| The `--plugin` text hand-over | `config/yang_schema.go` `loadYANGModules`, `YANGSchemaWithPlugins`, `YANGValidatorWithPlugins`; `Resolved.HoldsModuleText`; `plugin/inprocess.go` `CollectPluginYANG`; `config/loader.go` `loadConfig`; `bgp/config/loader.go` `loadReactorFile` | Joins the `Registration.YANG` text of a compiled-in plugin named with `--plugin` when no `init()` registered it | Replaced by nothing in C3 (owner go-ahead 2026-11-18): under per-module compilation a registration's module is always registered by its own package |
| The published external layer | `config/yang/publish.go` | Publishes the joined set once per process, before any keeper, and fixes it | Extends: it publishes what `Join` answers, now a linked value |
| The offline schema step and the first-pass schema | `config/declared_schemas.go` `publishDeclaredSchemas`; `config/yang_schema.go` `PluginOnlySchema`, `yang.FirstPassRoots` | Uses built-ins for discovery, queries declared external programs in `declare` mode, records participant targets, and publishes the joined set for the full parse. | Keep first pass and publication order while replacing the schema producer. |
| Held-registration judge | `config/yang/registration_held.go`; `cmd/ze/hub/build_registrations.go` | Refuses a module naming an unheld `ze:validate` or `ze:reference` name | Extends: stays a start-time check over the linked value, ported to the compiled node in C2 |
| The leafref checks | `config/yang/loader_reference.go` `checkReferences`; `reference_path.go` | Refuse a path naming no leaf, a prefix the module where the path is written does not declare, an unprefixed name outside the referring node's namespace, a config leaf requiring an instance of state, a loop | Qualify names in the compile unit and preserve the checks on compiled nodes. Recheck the linked set when a deviation can affect references outside the compile closure. |
| Deviation application and identityref validation | goyang `Modules.Process`, `Entry.ApplyDeviate`; `config/yang/validator_reference.go` `validateIdentityref` | Applies deviations after augments and choice normalization. The validator checks identities derived from the resolved base. | Emit pre-deviation declarations and typed operations. Apply each operation to the linked candidate once. Resolve the identity graph over the linked set before value validation. |
| The duplicate-augment refusal and the judged mark | `loader.go` `augmentErrors`, `markJudged`, `sourceModules`; `loader_stages.go` `ErrRecheckJoinedSet` | Refuse a node an augment adds twice; skip compiled-in modules in the statement checks of a join | Extends: both move to the compiler; `Link` carries the duplicate check for compiled grafts (table "Choices of the redesign") |
| The rule every module obeys | `join.go` `moduleUseOf`, `IdleModuleNames`, `EmptyModuleNames`; `TestNoShippedModuleAddsNothing`; `TestCompiledModulesNameOnlyHeldRegistrations` | One judge for both sets | Extends: the generator runs the same judges over the whole tree |
| The Stage 1 schema comparison | `plugin/server/stage1_schema.go` `refuseChangedSchema` | Compares a restarted plugin's declaration with the published set | Does not apply a change: it compares declarations |
| Values kept for the process | `plugin/server/server.go` `NewServer`, `gnmi/server.go` `NewServer`, the backend gate schemas, `iface.ValidateIfaceName`, `cli/client` `loadYANGState`, `cli/testing/headless.go`, `Completer.valueSchema` | Built once from the module set; each keeper records itself or keys on the `Resolved` | Extends: each reads the linked value; C3 measures the other caches and deletes those with no measured need |
| Resolve error census | `config/yang/schema_census_test.go` | Refuses a caller that drops the schema's error | Extends: narrows to the external compile in C3 |
| The D-1 order function | `internal/component/config/yang_schema_order.go` `definitionOrder`, `augmentKeyOf` | Orders block children and augment contributions by defining module, actual source, and statement position vector. | Reuse its complete key in generation and check linked order against it. |
| One definer per config node | `plan/release/fixes/spec-config-yang-one-definer-per-node.md` (`Schema.Define` refuses a second definition) | Converts the shared roots to `augment`, once that fix lands | Does not apply a change: the compiled form compiles the converted roots as grafts and carries no merge |
| goyang with vendor patches | `vendor/github.com/openconfig/goyang`, `internal/le/vendorpatch/patches/goyang-*.patch` | Upstream goyang with Ze's fixes applied at build time | Does not apply at run time for compiled-in modules after C3; the compiler keeps it |
| Design history entry | `plan/learned/DESIGN-HISTORY.md`, Configuration, Abandoned approaches, "Generating a Go schema from YANG at build time" (166) | Records the reversal of 2026-10-16 | Does not apply a further change |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/yang-config-design.md` | Design decisions | Module loader, compiler and registry | "we should use/store the hash of the yang we pre-compiled and check" | agrees | Record the input hashes and verify them before a daemon build uses the generated schema. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Build-time cache and download | "A fresh download generates the built-in YANG cache on its first build." | agrees | Generate the ignored local cache from the checked-in YANG and generator. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | Plugin registry | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | Schema registration supplies configuration and commands without changing refusal accounting. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | Generated command declarations and their readers | "An operational command token position after a shared prefix accepts fixed keywords or operator-supplied values." | agrees | The linked schema supplies the same fixed and variable command tokens. |
| `docs/architecture/api/commands.md` | Design decisions | Daemon CLI command schema | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | Preserve command declarations and graceful restart handling. |
| `docs/architecture/core-design.md` | Design decisions | Daemon startup, configuration and plugin registry | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | Preserve the configuration and engine startup inputs used to report peer failures. |
| `docs/architecture/core-design.md` | Design decisions | Daemon configuration and reload | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Preserve the parsed peer definitions used by the commit path. |
| `docs/architecture/api/commands.md` | Design decisions | Command tree and argument metadata readers | "The pipe wins: a command path names the subject and stops; scope," | agrees | Keep command paths and their declared pipe operations through the same command-tree reader. |
| `docs/architecture/api/commands.md` | Design decisions | Command tree and argument metadata readers | "A pipe operation works on the answer of the command before it." | agrees | Preserve generic pipe behavior and command-specific operation data while changing their metadata representation. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | External module join and configuration publication | "With no daemon running, a command that parses a config starts each" | agrees | Keep the offline declaration query, join, and publication sequence. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Stage 1 schema declaration and plugin registry | "Every engine operation names the message it carries or `none` with a" | agrees | Preserve the engine operation registrations and filter inputs used by authorization. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Stage 1 schema declaration and plugin registry | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every" | agrees | Keep the existing dispatch and queue behavior. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Stage 1 schema declaration and plugin registry | "At boot, a plugin that only an optional dependency edge loads (one" | agrees | Keep startup supervision and its dependency classification. Schema failure keeps its existing path. |
| `docs/architecture/api/architecture.md` | Design decisions | Configuration schema, participant grafts and RPC publication | "modifies an existing config line (such as inserting automatic members" | agrees | Keep the same configuration nodes and implied-line formatter inputs. |
| `docs/architecture/api/architecture.md` | Design decisions | Configuration schema, participant grafts and RPC publication | "Everything on the bus is a participant named by its configuration path." | agrees | Resolve registered participant paths against the selected schema and attach the compiled participant block. |
| `docs/architecture/api/architecture.md` | Design decisions | Configuration schema, participant grafts and RPC publication | "A `send > to` list written on a participant replaces the destinations" | agrees | Preserve the participant's destination configuration and pass it to the existing delivery rules. |
| `docs/architecture/api/architecture.md` | Design decisions | Configuration schema, participant grafts and RPC publication | "A `receive > from` list limits who may address a participant. Absent" | agrees | Preserve the `receive > from` schema and its absent and present-empty states. |
| `docs/architecture/api/architecture.md` | Design decisions | Configuration schema, participant grafts and RPC publication | "A send and a receive allow-list of message names (`send > allow`," | agrees | Preserve the allow-list field and its absent and present-empty states. |
| `docs/architecture/api/architecture.md` | Design decisions | Configuration schema, participant grafts and RPC publication | "What is written on the participant and what is written in the" | agrees | Pass the same participant and bus section configuration through the existing conflict checks. |
| `docs/architecture/api/architecture.md` | Design decisions | Configuration schema, participant grafts and RPC publication | "The bus does not arbitrate between participants: no exclusive-role rule, no commit" | agrees | Read participant registrations and keep arbitration policy with the current callers. |
| `docs/architecture/api/architecture.md` | Design decisions | Configuration schema, participant grafts and RPC publication | "One display shows every registered default beside what the operator wrote, the" | agrees | Preserve declaration and source provenance needed to show the effective configuration. |
| `docs/architecture/api/architecture.md` | Design decisions | Configuration schema, participant grafts and RPC publication | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only, while continuing" | agrees | Preserve the gNMI listener schema and the existing transport checks. |
| `docs/architecture/core-design.md` | Design decisions | Configuration schema and daemon readers | "A commit fails when it configures a feature that programs only the" | agrees | Carry the backend annotations and field values used by the existing commit checker. |
| `docs/architecture/core-design.md` | Design decisions | Configuration schema and daemon readers | "A configuration that holds such a mismatch is refused at daemon start" | agrees | Keep the current set of validation callers and honor the later startup decision on backend mismatches. |
| `docs/architecture/core-design.md` | Design decisions | Configuration schema and daemon readers | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and" | agrees | Carry the current firewall leaf metadata. The existing VPP verifier decides backend support. |
| `docs/architecture/core-design.md` | Design decisions | Configuration schema and daemon readers | "Every data-plane selector names the plane it programs, `kernel` or `vpp`:" | agrees | Preserve the named dataplane choices, defaults and backend annotations. |
| `docs/architecture/core-design.md` | Design decisions | Configuration schema and daemon readers | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not" | agrees | Preserve the export policy data sent to the engine. |
| `docs/architecture/core-design.md` | Design decisions | Configuration schema and daemon readers | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | Preserve the existing YANG paths, options and built-in chain reference names. |
| `docs/architecture/core-design.md` | Design decisions | Configuration schema and daemon readers | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | Keep the existing compiled policy steps and their validation consumers. |
| `docs/architecture/core-design.md` | Design decisions | Configuration schema and daemon readers | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an" | agrees | Keep the same next-hop input values and existing policy evaluator. |
| `docs/architecture/core-design.md` | Design decisions | Configuration schema and daemon readers | "Explicit next-hop addresses in" | agrees | Preserve the family, scope and import/export constraints of explicit addresses. |
| `docs/architecture/core-design.md` | Design decisions | Configuration schema and daemon readers | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen" | agrees | Keep the existing fields used for automatic and explicit rewriting. |
| `docs/architecture/core-design.md` | Design decisions | Configuration schema and daemon readers | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps" | agrees | Preserve the emitted policy fields and provenance used by the implied-filter display. |
| `docs/architecture/core-design.md` | Design decisions | Configuration schema and daemon readers | "Ze always starts. The configuration of one service never makes `ze start`" | agrees | Keep current service supervision, with a validated built-in schema at startup. |
| `docs/architecture/core-design.md` | Design decisions | Configuration schema and daemon readers | "The rule of 2026-11-23 above, that a configuration which holds a feature" | agrees | Carry the same backend information into start, reload, commit and validation. |
| `docs/architecture/core-design.md` | Design decisions | Configuration schema and daemon readers | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | Keep essential-service classification and startup policy with their current callers. |
| `docs/architecture/core-design.md` | Design decisions | Configuration schema and daemon readers | "When a plugin whose `mandatory` value is `yes` fails at boot, ze" | agrees | Keep mandatory plugin boot handling and management-plane recovery in the current daemon paths. |
| `docs/architecture/core-design.md` | Design decisions | Configuration schema and daemon readers | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor" | agrees | Keep the reactor subscriber and its locking independent of schema compilation. |
| `docs/architecture/web-interface.md` | Design decisions | Daemon web schema adapter | "No default: refuse to start Looking Glass unless auth-mode (open, token, or" | agrees | Retain the Looking Glass authentication mode schema and current validation. |
| `docs/architecture/web-interface.md` | Design decisions | Daemon web schema adapter | "Login form + session cookie (matching the web UI), plus header auth" | agrees | Keep existing HTTP request and session handling. |
| `docs/architecture/web-interface.md` | Design decisions | Daemon web schema adapter | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | Keep the Looking Glass JSON API authorization path. |
| `docs/architecture/web-interface.md` | Design decisions | Daemon web schema adapter | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking" | agrees | Retain command authorization metadata and the existing Looking Glass RBAC checks. |
| `docs/architecture/web-interface.md` | Design decisions | Daemon web schema adapter | "A browser that presents no credential to the web UI, or to" | agrees | Keep the existing web authentication redirects. |
| `docs/architecture/web-interface.md` | Design decisions | Daemon web schema adapter | "The shared-secret authentication mode, and the leaf that holds its value, are" | agrees | Keep the fields and accepted values declared for secret authentication. |
| `docs/architecture/web-interface.md` | Design decisions | Daemon web schema adapter | "The looking glass is a public service that needs neither TLS nor" | agrees | Keep the Looking Glass listener and authentication options, and the current checks. |
| `docs/architecture/web-interface.md` | Design decisions | Daemon web schema adapter | "The RFC 8522 API follows the same rule as the rest of" | agrees | Keep the configured listener selection and authentication policy of the RFC 8522 surface. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Daemon web schema adapter and config | "The looking glass may serve plain HTTP, because what it publishes is" | agrees | Keep listener flags and validation available to the existing server. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Daemon web schema adapter and config | "The web and looking glass use the shared `listenerTLSMaterial` precedence. The approved" | agrees | Keep certificate and listener names available to the existing precedence logic. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Daemon web schema adapter and config | "A certificate that cannot be presented never stops ze from starting. A" | agrees | Keep certificate errors and per-listener availability in the existing daemon code. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Daemon web schema adapter and config | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every" | agrees | Keep the configured protocol and authentication mode available to the existing Looking Glass checks. |
| `docs/architecture/route-selection.md` | Design decisions | Config loader and plugin registry | "The BGP RIB resolves next hops against directly connected networks without the" | agrees | Preserve the configuration roots and the registration used by next-hop dependency loading. |
| `docs/features/interfaces.md` | Design decisions | Interface schema reader | "`ze init` claims every discovered device by default, including the ones another" | agrees | Preserve interface claims schema and its command reader. |
| `docs/features/interfaces.md` | Design decisions | Interface schema reader | "`ze init --confirm` takes only an explicit answer: `yes`, `y`, `no` or" | agrees | Preserve the interface confirmation input accepted by the existing command. |
| `docs/architecture/fleet-config.md` | Design decisions | Hub session factory schema reader | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | Preserve the listener certificate schema accepted during reload. |
| `docs/architecture/fleet-config.md` | Design decisions | Hub session factory schema reader | "Thomas chose “Allow first provisioning and later edits from the device’s web" | agrees | Keep the established provisioning gateway and config validation path. |
| `docs/architecture/fleet-interface.md` | Design decisions | Daemon web schema adapter | "The proposed alarm defaults apply together. A missing relay grant stays visible" | agrees | Preserve the alarm defaults and configuration supplied to the existing implementation. |
| `docs/architecture/fleet-interface.md` | Design decisions | Daemon web schema adapter | "Thomas chose the following rule for Resource high at reconnect. “End the" | agrees | Keep the schema data consumed by the existing alarm lifecycle. |
| `docs/architecture/fleet-interface.md` | Design decisions | Daemon web schema adapter | "When a critical alarm becomes visible again after its cause clears, show" | agrees | Keep the alarm evidence and the existing fleet display contract. |
| `docs/architecture/fleet-interface.md` | Design decisions | Daemon web schema adapter | "For Force complete on a staged rollout, Thomas chose “Leave unstarted devices" | agrees | Keep the force-complete behavior and its existing entry point. |
| `docs/architecture/fleet-interface.md` | Design decisions | Daemon web schema adapter | "Thomas chose “Add the device Alarms tab”. The post-release device page offers" | agrees | Keep the fleet assignment paths and current toolbar behavior. |
| `ai/doors/system.md` | The core knows nothing, and everything registers | Component composition | "Always-on code MUST NOT import a gated package." | agrees | Keep per-package registration and use generated imports only for the module dependencies of the package that needs them. |
| `ai/doors/config-yang.md` | Where it sits | Configuration module registration | "Each component embeds its `.yang` files and registers them from `init()`" | departs | Supported builds generate compiled declarations. Package initialization registers the generated declarations. |
| `ai/doors/config-yang.md` | Boundaries | Config generator contract | "Supported builds generate each `yang/` package's" | agrees | Check source hashes before using the local output. |
| `docs/architecture/config/yang-config-design.md` | 3. Module Loading | Built-in schema producer | "A built-in module's Go package registers its immutable `model.Module`" | agrees | Register each compiled module from generated Go and link the selected set. |
| `docs/architecture/config/yang-config-design.md` | Joining a module that no `init()` registered | Command-line plugin schema and external join | "The compiler loads the external sources and the" | agrees | A selected built-in uses its compiled registration. External joins compile the declarations and their dependencies. |
| `docs/architecture/config/yang-config-design.md` | Who publishes: boot, and a command with no daemon | Offline publication contract | "Offline config commands read Stage 1 declarations in query mode." | agrees | Live boot and offline queries use the same checked join. |
| `docs/architecture/config/yang-config-design.md` | Publishing the joined set to the whole process | External publication | "publication puts the accepted `Resolved` into the shared cache" | agrees | Publish the validated candidate as a single immutable linked value, preserving fixed-set boundaries. |
| `docs/architecture/config/syntax.md` | Child order | Schema ordering | "The children of a block print in YANG definition order, never in name order" | agrees | Save the established definition positions during emission and use them to attach grafts. |
| `docs/architecture/command-ownership.md` | YANG as Data, Not Code | Generated imports | "Both files are local build output." | agrees | Generate compiled data and registration from discoverable source. Check their input hashes before build. |
| `docs/plugin-development/schema.md` | What works today | External plugin guide | "with no daemon running, offline config commands start each declared external program in query mode" | agrees | Preserve offline and live declaration paths and the original schema query contract. |
| `ai/doors/le-tooling.md` | Boundaries | Generator bootstrap | "Never import `internal/le` from product code" | agrees | The standalone generator depends on compiler and model, and the daemon has no development tool import. |
| `rfc/short/rfc7950.md` | Compliance Checklist | Compile and link constraints | "[RFC7950-6.4-2] [MUST] The XPath expressions MUST be syntactically correct, and all prefixes used MUST be present in the XPath context (see Section 6.4.1). (§6.4) {gap: walkTree evaluates no when, unique or choice; plan/release/fixes/spec-config-yang-when-unique-choice.md}" | agrees | External name resolution retains the written module and its imports, and the compiled path checker keeps the same namespace verdict. |
| `rfc/short/rfc7950.md` | Compliance Checklist | Compile and link constraints | "[RFC7950-7.17-1] [MUST] The target node MUST be either a container, list, choice, case, input, output, or notification node. It is augmented with the nodes defined in the substatements that follow the "augment" statement. The argument string is a schema node identifier (see Section 6.5). If the "augment" statement is on the top level in a module or submodule, the absolute form (defined by the rule "absolute-schema-nodeid" in Section 14) of a schema node identifier MUST be used. If the "augment" statement is a substatement to the "uses" statement, the descendant form (defined by the rule "descendant-schema-nodeid" in Section 14) MUST be used. If the target node is a container, list, case, input, output, or notification node, the "container", "leaf", "list", "leaf-list", "uses", and "choice" statements can be used within the "augment" statement. If the target node is a container or list node, the "action" and "notification" statements can be used within the "augment" statement. If the target node is a choice node, the "case" statement or a shorthand "case" statement (see Section 7.9.2) can be used within the "augment" statement. The "augment" statement MUST NOT add multiple nodes with the same name from the same module to the target node. If the augmentation adds mandatory nodes (see Section 3) that represent configuration to a target node in another module, the augmentation MUST be made conditional with a "when" statement. (§7.17) {gap: goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md}" | agrees | The shared linker applies the module-qualified augment target, validates the target kind, and refuses duplicate additions. |
| `rfc/short/rfc7950.md` | Compliance Checklist | Compile and link constraints | "[RFC7950-9.9-1] [MUST] If the "require-instance" property (Section 9.9.3) is "true", there MUST exist a node in the data tree, or a node with a default value in use (see Sections 7.6.1 and 7.7.2), of the referred schema tree leaf or leaf-list node with the same value as the leafref value in a valid data tree. If the referring node represents configuration data and the "require-instance" property (Section 9.9.3) is "true", the referred node MUST also represent configuration. There MUST NOT be any circular chains of leafrefs. If the leaf that the leafref refers to is conditional based on one or more features (see Section 7.20.2), then the leaf with the leafref type MUST also be conditional based on at least the same set of features. (§9.9)" | agrees | The linked schema preserves target and cycle checks, and the value validator preserves its data-instance check. |
| `rfc/short/rfc7950.md` | Compliance Checklist | Compile and link constraints | "[RFC7950-9.9.2-1] [MUST] The "path" statement, which is a substatement to the "type" statement, MUST be present if the type is "leafref". It takes as an argument a string that MUST refer to a leaf or leaf-list node. The syntax for a path argument is a subset of the XPath abbreviated syntax. Predicates are used only for constraining the values for the key nodes for list entries. Each predicate consists of exactly one equality test per key, and multiple adjacent predicates MAY be present if a list has multiple keys. The syntax is formally defined by the rule "path-arg" in Section 14. The predicates are only used when more than one key reference is needed to uniquely identify a leaf instance. This occurs if a list has multiple keys or a reference to a leaf other than the key in a list is needed. In these cases, multiple leafrefs are typically specified, and predicates are used to tie them together. The "path" expression evaluates to a node set consisting of zero, one, or more nodes. If the "require-instance" property is "true", this node set MUST be non-empty. (§9.9.2)" | agrees | Compile simple and predicated leafref paths with their qualifier and context. Use the final linked tree to recheck any affected targets. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Build time: a `.yang` file in a `yang/` package (and `exabgp.yang`, moved into `internal/exabgp/migration/yang/`). Format: YANG 1.1 text.
- Run time: Go package init of each linked `yang/` package; at `ze start`, the Stage 1 module list of each declared external plugin.

### Transformation Path
1. Discover the built-in YANG inputs and take one byte snapshot. Compile each module with its imports and includes. Emit its data and contributions with source locations, declaration order, reference context, reusable groupings, identity declarations, and deviations. Validate the complete linked tree and the schema-build constraints before writing generated files or hashes.
2. The build tools ensure the target tree's local cache. Matching source, compiler and artifact SHA-256 hashes allow reuse. Otherwise the standalone tool generates from the current source before Go builds the target. CI also compares regenerated bytes.
3. Generated package init registers modules for the selected feature tags. The registry batches the link on first schema use. Link applies augmentations in D-1 order, attaches registered participant contributions from the compiled template, applies deviations, and builds the identity graph. A built-in link error is a build defect, reported as a `BUG` naming the module.
4. At start, `runYANGConfig` reads the first-pass roots and receives external declarations from Stage 1. Offline commands also collect declarations, in query mode. Both compile the declared modules and their import and include closure, link their contributions with the built-in set, and publish the validated candidate before the full parse. A refusal preserves the prior set. Publication fixes the set until restart.
5. Config, command metadata, completion, validators, RPC extraction, and tools read the linked schema. Reader changes stop at their schema adapters. The homepage, VM image, and terminal UI are outside scope.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Build time to run time | Generated Go literal of the Ze-owned compiled module type, static data, no decode | No |
| `yang/` package to the schema registry | `init()` in the generated `register.go` | No |
| Plugin protocol Stage 1 schema list (`DeclareRegistrationInput.Schema`) | Each module's text is compiled at `ze start` and linked before the full parse; the wire is unchanged | Yes, for today's join (`test/plugin/external-yang-command-argument.ci` and the external-plugin spec's other `.ci` tests) |

### Integration Points
- `Resolved` (`config/yang/loader.go`) becomes the linked compiled schema; its consumers keep taking it.
- `./le yang glue` (`internal/le/yang/glue`): the one generator of `yang/` package Go files.
- `Link`: one function, at init over compiled-in modules and in `yang.Join` over external ones.
- `yang.Join`, `yang.PublishExternalModules`: the seam the external-plugin spec built; the body changes, every refusal stays.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes (design) | Every reader goes through the linked value; no reader keeps a loader |
| No unintended coupling | Yes (design) | Components register through `init()`; the schema registry imports no component |
| No duplicated functionality | Yes (design) | The compiler is today's loader and checks, moved; the generator is `./le yang glue`, extended; the order is the D-1 function of the release fix |
| Zero-copy where applicable | Yes (design) | Compiled nodes are static data referenced by pointer; a link copies only the paths to graft targets |
| Registration over hardcoding, outbound | Yes (design) | Each module's package registers its compiled module |
| Registration over hardcoding, inbound | Yes (design) | The generator discovers `.yang` files and the registry holds what init registered. `PluginOnlySchema` uses `FirstPassRoots` to select roots from the linked schema. |

## Design: the compiled form

### Alternatives

| # | Form | Verdict |
|---|------|---------|
| A1 | Per-module goyang ASTs as Go literals, goyang resolve at init | Rejected, not buildable: `Statement` substatements are unexported with no constructor |
| A2 | One resolved schema per tag set | Rejected: `go generate` cannot know the tags a later `go build -tags` uses; 143 gates |
| A3 | Generated goyang `Entry` literals | Rejected: `EnumType` and `Statement` carry unexported fields |
| A4 | Gob or JSON blob per module, decoded at init | Rejected: a run-time decode where a Go literal costs nothing |
| A5 | **Chosen (owner, 2026-11-18, "Per module.").** Per-module compiled Ze-owned tree as a static Go literal, augments as graft records linked at registration | Chosen |

### Compiled module type (Ze-owned, in `config/yang/model`)

| Field | Type | Description |
|-------|------|-------------|
| Name, Namespace, Prefix | text | from the module header (replaces `ParseYANGMetadata`) |
| Imports | module names | direct imports, for `ze schema` display and the idle-module judge |
| Sources | named source texts | exact bytes of the module and each included submodule, for `ze schema show` and external compilation when the module is in the declared plugin's import closure |
| Nodes | ordered node list | the module's own top-level data nodes, D-1 source order |
| RPCs, Notifications | ordered node lists | input and output as child nodes |
| Groupings | named reusable schema templates | preserve groupings used directly by readers and by synthesized participants, including `lcp` and `participant-bus`. Store declaration and instantiation provenance so paths and node namespaces can be qualified at each use |
| Identities | list of qualified names and base edges | identityref validation builds the derived set from every linked identity, including identities declared by external plugins |
| Grafts | list of graft records | target path (module-qualified segments), D-1 key (augmenting module, source module or submodule, statement-position vector), and nodes in statement order |
| Deviations | ordered operations | target path, module and source location, `add`, `replace`, `delete`, or `not-supported`, with the typed operands and statement presence required for the current validation rules |

| Node field | Type | Description |
|------------|------|-------------|
| Name, Kind | text, typed enum (container, list, leaf, leaf-list, choice, case, rpc, action, input, output, notification, anydata, anyxml) | zero kind is `Unspecified` |
| Module | module name | the instantiating module; an augmented node keeps its augmenter's (RFC 7950 Section 4.2.8: "If a module augments another module, the XML elements that are added to the encoding are in the namespace of the augmenting module.") |
| Location | file, line, column | where the statement is written, for every refusal text |
| Order | D-1 key | declared: the statement's source position (a `uses` at its position, a choice's cases in source order); grafted: the graft record's key, then statement order |
| Config, Mandatory | typed tri-state | resolved, inheritance applied |
| Presence | bool | replaces `Entry.Extra["presence"]` |
| Description, Units | text | |
| Default | text list | |
| Key, Unique | text, text lists | |
| MinElements, MaxElements, OrderedByUser | numbers, bool | |
| When, Must | text lists | carried as text, as today |
| Children | ordered node list | D-1 order: declared first, then grafted by key |
| Extensions | list of (module, keyword, argument, substatements) | prefix resolved to the declaring module |
| Type | compiled type | leaf and leaf-list only |

| Compiled type field | Description |
|---------------------|-------------|
| Name, Kind | type name and base kind |
| TypedefChain | typedef names from the leaf's type to the built-in |
| Ranges, Lengths | resolved bound lists, typed numbers |
| Patterns | indexes into the module's pattern table, compiled once at registration |
| FractionDigits, Enums (name, value, description, value order, Ze's assignment), Bits, Union members, Default | as today |
| Leafref | the path as steps, each step's name qualified with the module its prefix (or its absence) names, resolved at generation in the module where the path is written; the `../` count; the key predicates, qualified the same way; require-instance |
| Identityref | qualified base identity and source provenance. Its admissible values come from the identity graph of the linked set. |

### Cross-module leafrefs (OD-5, under "No leaf ref must work cross module.")

RFC 7950 text, read in `rfc/full/rfc7950.txt`:

| Section | Sentence |
|---------|----------|
| 6.4 | "The XPath expressions MUST be syntactically correct, and all prefixes used MUST be present in the XPath context (see Section 6.4.1)." |
| 6.4.1 | "The set of namespace declarations is the set of all "import" statements' prefix and namespace pairs in the module where the XPath expression is specified, and the "prefix" statement's prefix for the "namespace" statement's URI." |
| 6.4.1 | "Names without a namespace prefix belong to the same namespace as the identifier of the current node.  Inside a grouping, that namespace is affected by where the grouping is used (see Section 7.13).  Inside a typedef, that namespace is affected by where the typedef is referenced." |
| 9.9.2 | "If the "path" statement is defined within a typedef, the context node is the leaf or leaf-list node in the data tree that references the typedef." |
| 5.1 | "There MUST NOT be any circular chains of imports." |

So a prefixed name names a module the module where the path is written imports
(or that module itself), and an unprefixed name names the referring node's own
module, which for a leaf an augment adds is the augmenting module. Ze applies
exactly that: `checkPathPrefix` refuses a prefix the written module does not
declare and a node outside the module it names; `checkStepNamespace` refuses an
unprefixed name whose node belongs to another module; key predicates take the
same two checks (`checkPathKeys`, `keyExprTarget`). Every named step therefore
lies in the transitive import closure of the module that instantiates the leaf,
which every binary links with it. `ze:reference` is not a path: it names a
source registered from `init()`, judged at start by `unheldName`.

| Case | Where its names resolve | In the instantiating module's closure? |
|------|------------------------|-----------------------------------------|
| Relative path in the leaf's own module (17 today) | that module | Yes |
| Absolute prefixed path into an imported module (`ze-tacacs-conf` → `ze-authz-conf`) | the imported module | Yes |
| A node a third module N augments into the target | named with N's prefix, so the written module imports N | Yes |
| A leaf a module M augments into T, relative path | `../` climbs into T, which M imports to name the target; unprefixed names are M's; T's nodes need T's prefix | Yes |
| A leafref in a grouping of module G used by module U | unprefixed names are U's; prefixes are G's imports, and U imports G | Yes, transitively |
| A leafref in a typedef of module D referenced by a leaf of L | unprefixed names are L's; prefixes are D's imports, and L imports D | Yes, transitively |
| `require-instance` (default true) on a config leaf | the target's effective config property, which a linked deviation can change | Names are in the closure. The verdict uses the linked target. |
| The loop check (`checkLeafrefLoop`) | each target's own leafrefs resolve in the target's closure, a subset of the leaf's | Yes |
| A path naming a module the written module does not import | invalid YANG (Section 6.4); refused today with the import to add | Not valid, refused |

Names are closure-bound. Membership and effective properties can change when
another linked module applies a deviation. The design distinguishes the two
checks:

| Where | What is checked |
|-------|-----------------|
| Generation, per compile unit | Every leafref of the leaves module M instantiates, with every check of today, once. A cross-module leafref works because M's unit holds the modules its path names |
| Complete link with deviations | Recheck references and effective schema constraints on the linked compiled tree, including reference sources outside the deviating module's closure and cycles through affected targets. This runs without source parsing. Ordinary built-in links use the checked references from generation. |
| External join | The compiler checks declarations and resolves names in their closure. After applying all contributions, `Join` checks new leafrefs and, when deviations are present, rechecks the linked tree. Keep the existing validator for checking actual configured values and `require-instance`. |
| Diagnostics | `rootPathFix` and `writtenPrefix` can search the linked set to name the import a plugin must add. Keep import scope and instantiation scope distinct in the saved path. |

### Set-dependent contributions

| Contribution | Compile | Link and check |
|--------------|---------|----------------|
| Deviations | Keep the full checked resolve as the oracle and source of typed operations. For a unit with deviations, emit owner declarations and graft bodies from the pre-deviation resolved view described below. | Apply each operation once, after augments and choice normalization. Preserve the existing ordering, multiplicity, and refusals. Recompute effective inherited config over the affected subtree. Check the resulting tree before publication. |
| Identityrefs | Emit identity declarations and qualified bases for each module. | Derive the allowed identities from the complete candidate set. An external identity can extend an existing base used by a built-in identityref even if the referencing module is outside that external module's closure. |
| Participant augmentations | Compile the `participant-bus` grouping and the synthetic `bus` container definition once. Preserve its presence, description, help, and synthetic module identity. | Derive graft targets from the current static and dynamic participant registrations, including offline declaration and live Stage 1. Use the selected configuration graph for target resolution. Match existing target normalization, deduplication, skips for missing and already-present `bus` nodes, order, and published metadata. Preserve the synthetic module's source display by rendering its YANG on demand. |
| External declarations | Compile declared texts plus their transitive import and include closure. | Boot and offline query mode share the same compiler and validated publish boundary. After a publish the same fixed set serves each keeper until restart. |

goyang `Modules.Process` applies deviations after augment processing and
`FixChoice`. Its final entries can contain altered declarations or omit
removed nodes. For a unit that contains deviations, compile a second private
loader from the same source snapshot. Suppress only the parsed `Module.Deviation`
lists on modules and submodules in that loader before processing. Emit the
module's own declarations and graft bodies from this pre-deviation view.
Emit typed operations, target paths, and source locations from the original
checked resolve. Units without deviations use the original view. Retain each
affected property's explicit declaration and presence separately from its
effective value. A deviation of an ancestor's `config` can change the
effective config of descendants that inherit it. Apply operations to the
candidate set once and confirm the resulting nodes and checks against the
full resolve oracle.

### Package layout (OD-9)

| Package | Owns | Depends on |
|---------|------|------------|
| `internal/component/config/yang/model` | Compiled modules, nodes, types, groupings, identity declarations, deviations, provenance, order keys, and qualified paths. | Go primitives and the standard library. |
| `internal/component/config/yang` | Link, registration, linked `Resolved`, reference and identity graph readers, publish, join, and candidate-set checks. | Model, command, and core packages. No goyang after C3. |
| `internal/component/config` schema lowering | Shared checked lowering from explicit `Resolved` to `config.Schema`, including every existing `recordSchemaBuildError` constraint. | Compiled readers only. The standalone glue calls the pure lowering entry after compilation. The external compiler returns its data to `config` before the caller checks lowering and publishes the candidate. |
| `internal/component/config/yang/compiler` | goyang parsing, compile units, statement checks, `Emit`, `Compile`, and `CompileExternal`. | The model, linker and goyang. Imports no generated module package. |
| `internal/component/config/yang/coreyang` and generated module packages | One static compiled value per module and init registration. | The model, linker and the generated packages of declared imports. |
| `internal/component/plugin/registry` | `Registration.YANG` holds a compiled module pointer. | The model directly. The schema registry reaches plugin registration through `command`. |
| `internal/component/config` | `JoinExternalModules` and `PublishExternalModules` compile declarations and pass the resulting modules to the linker. | Compiler and compiled schema registry. |
| `internal/le/yang/glue/gen` | Standalone launcher for generation and source-hash checking. | Glue and compiler. Links no generated YANG package. |

C1 puts the model, linker and emitter beside the current loader as a testable
build-tool path. C2 gives readers only compiled nodes while the source
registry still provides compiler input. C3 moves the compiler and makes
generated registration the built-in producer. Reuse the same validators on
both sides. Move a check below both callers if it would otherwise introduce an
import cycle.

Use the same lowering entry for generation, built-in readers, and external
candidates. It takes the supplied linked set and keeps build errors and other
lowering state local to the call. Generation runs it before writing files,
over the full linked set and supported tagged subsets where a check depends on
which modules are present. Keep diagnostics for bad defaults, leaf-list
bounds, `ze:related` and duplicate related IDs, `ze:required` misuse, extension
lowering, and unplaced nodes. The external publish validates before swapping
the candidate and retains its lowered schema for readers. Tests exercise the
same refusal through schema construction and the generator before C3.

### Choices of the redesign (OD-6 to OD-8, and the checks built in P2)

| Item | Choice | Alternative set aside | Reason |
|------|--------|-----------------------|--------|
| OD-6: a `Link` that fails | `Link` answers an error value for each conflict (a graft target absent, a name the target already holds, a pattern that does not compile) and never panics. The registration of a compiled-in module turns it into a `BUG` panic naming the module; `Join` turns it into today's operator refusal naming the plugin and the module (AC-20's text) | The join checks the external module before `Link`, so `Link` keeps a `BUG` | A node added twice is visible only against the whole linked set, so a pre-check would duplicate `Link`'s conflict detection: two judges of one fact |
| OD-7: a non-mutating `Link` | `Link` copies branches changed by contributions, batches the built-in link, and builds a separate candidate for external publication. | Mutate built-in data | A refusal preserves the built-in value and previously returned schemas. |
| D-1 order in `Link` | Grafts follow declared children and sort by augmenting module, source module or submodule, full statement-position vector, then the child statement order. | Append in registration order and sort at lowering | Order belongs to the linked schema itself. |
| OD-8: which caches survive | `resolvedCache` (`yangSchemaCache`, `yangValidatorCache`) stays, keyed on the linked value, because it carries the publish contract and the lowering to `config.Schema` stays a run-time build (35,206 allocations, 3.3 MB per build). `rebuildCommandArgDefs` and the keepers stay. `DefaultLoader`'s generation key and `RegisterModuleForTest` go | Compile `config.Schema`, the command tree and the validator too | Widens C1 to C3 beyond the agreed scope; the lowering is about 7% of a build's allocations today. AC-6 reports its time on the Mac |
| Duplicate-augment refusal (`augmentErrors`, `91aa35862c`) | Moves to the compiler and runs on every compile unit and on the whole tree at generation; `Link` carries the same check for compiled grafts. A compiled-in conflict is impossible at init (both modules are in the whole tree, which generation linked); an external one is refused at the join with today's text | Rely on `Link` alone | A conflict inside one compile unit is found where goyang records it, with its location, before any emit |
| The judged mark (`markJudged`, `sourceModules`, `ErrRecheckJoinedSet`) | Stays in the compiler: the closure modules of an external compile unit come from compiled-in `Source` text, are marked judged, and skip the extension, pattern and structure checks; goyang's processing and the leafref check see the unit. `BenchmarkSchemaBuildStages` measures the compiler over every module and adds a link stage | Re-check the closure modules | They passed at generation; the P2 argument (each check reads one module and the modules its names reach) still holds |

### Generator wiring

| Item | Decision |
|------|----------|
| Generator | `./le yang glue update` (extended); the standalone `main` imports the glue and the compiler only |
| `go:generate` directive | One directive in `internal/component/config/yang/generate.go`, `go run github.com/ze-software/ze/internal/le/yang/glue/gen`; the `main` finds the root from `go.mod`, as `lepath.Root` does. It does not run `./le`, which links the generated output (Q3) |
| Core modules | `ze-extensions.yang` and `ze-types.yang` leave the `go:embed modules` of `loader.go` for `config/yang/coreyang` in C3, with generated files; every generated `register.go` blank-imports `coreyang` through the normal import derivation |
| `Registration.YANG` | Changes from text to a pointer to the compiled module in C3. Each `compiled.go` exports one variable per module named after it (`ZeDdosFlowspecConf` where the text variable was `ZeDdosFlowspecConfYANG`); the 73 sites name it. `YANGSchemas` and the schema CLI read name, namespace, imports and source from it; `ParseYANGMetadata` is deleted. `CollectPluginYANG` is deleted (OD-2); `GetInternalPluginYANG` and `GetAllInternalPluginYANG` stay as display lookups answering the compiled module |
| Output per module package | Generate `compiled.go` and `register.go` beside their source. Ignore both generated Go files and the hash manifest in Git. Remove the old tracked `embed.go` and generated `register.go` files through the C3 commit. |
| Freshness before use | Store SHA-256 digests of exact source bytes, including imports and included submodules, and the generated Go files. The build reuses the local cache when all inputs match. It regenerates a missing or out-of-date cache before starting Go. An invalid edit stops the build with the source diagnostic. |
| Generation and CI | Hash and compile the same snapshot. Publish the Go files and hashes only after compilation and schema checks pass. Supported builds call the standalone generator's `ensure` action. `./le yang glue check` still compares the generated bytes. For a raw Go build, first run `go generate ./internal/component/config/yang` or the standalone `ensure` action. |
| Compiler at run time | Linked into `ze`; after C3 only `compiler.CompileExternal` is called, from the join. A call counter on the compiler's entry proves zero calls without an external plugin (AC-7) |

## Order against the two release fixes (OD-3, OD-4)

| Prerequisite | Current state | Boundary |
|--------------|---------------|----------|
| Definition order | Landed in `047f10cdf9` and closed in `4520dc8b26`. `definitionOrder` and `augmentKeyOf` produce the current keys. | C1 uses those keys and checks complete child order against the existing producer. |
| One definer per node | `plan/release/fixes/spec-config-yang-one-definer-per-node.md` still owns converting the five shared roots. Its owner choices are recorded. | Land the fix before C1 merges. Capture the paired baseline after the conversion and before C2. The compile model and linker fixtures can be developed before the converted tree is available. |

The compile model represents module-qualified names. It does not merge
independent top-level configuration definitions with the same local name.
After conversion, the owner of each shared root provides its definition and
every other contributor uses `augment`.

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis | If wrong | Validated by | Status |
|----|-----------|-------|----------|--------------|--------|
| A-1 | Emit static declarations and their contributions against their import and include closure. The final meaning can depend on linked deviations, identities, and participant grafts. | `augmentKeyOf`, `validateIdentityref`, `checkLeafrefLoop`, `loadBusParticipants` | The schema differs across feature or external sets | AC-5, AC-22, AC-25 | confirmed. The six-set equivalence, seven leafref cases, deviation, joined identity and participant tests passed. |
| A-2 | An augmenter's `yang/` package always imports the target's package | `yang-config-design.md` section 3; glue `imports.go` | A graft finds no target at init | AC-5; `TestGraftMissingTargetIsBUG` | confirmed. The generated registration carrier imports the dependency packages. The subset oracle and missing-target guard check the selected graph. |
| A-3 | The compiled data captures all schema facts read by callers. | Validators, grouping readers, command tree, configuration lowering and external join | A reader needs a field or provenance not captured | Re-census C2 call sites, compile and run their existing tests | confirmed. The equivalence oracle compares model facts. The scoped readers and the final config corpus (3,948 Ze and 247 migrated configs) passed. |
| A-4 | The D-1 order function of the definition-order fix can be applied at generation to one module's declared children, and its augment clause reduces to a key per graft | That spec's Task table: augmented children after the block's own, by module name, then augment order, then statement order | `Link` cannot reproduce D-1 for some child | `TestLinkOrderIsIndependentOfRegistrationOrder`; AC-5 compares child order with the D-1 function | confirmed. The shuffled link and independent definition-order oracle reproduce the D-1 order, including augment insertion. |
| A-5 | A static Go literal of about 2,100 nodes and 2,500 extensions builds fast and stays small | Go compiles large static tables routinely | Build time or binary size regress | Measure paired production builds | broken for binary size. The corrected matched build grew 11,369,312 bytes (8.42%), above R-8's reporting threshold |
| A-6 | Compiling at most 134 patterns at init costs a few milliseconds | Typical Go regexp compile is tens of microseconds | Every `ze` CLI start pays more | AC-6 | confirmed. Package registration and linking including pattern compilation took 1.172 ms together, below the 5 ms budget. |
| A-7 | Exact source texts and metadata cover source display and later external compile units. | `ze schema show`, current source provenance and external join | A surface loses original source or include resolution | AC-8 and external fixtures with submodules | confirmed. Exact source rendering and the selected import/include fixture passed. ModuleSource exposes original text. |
| A-8 | An external module's import closure is small next to the whole set | A `-conf` module imports a handful of modules | The join still costs most of a build | AC-18 profile | confirmed for the measured fixture. The Mac startup profile located external compilation below joinDeclaredPlugins. The closure test passes with an unreadable unrelated module. |

### Risks
| ID | Risk | Early signal | Mitigation |
|----|------|--------------|------------|
| R-1 | Bootstrap: a stale generated file breaks the build of the generator | `go generate` fails to compile its `main` | `TestGeneratorImportsNoGeneratedPackage` walks `go list -deps` of the generator `main` and fails on a `yang/` package, on `coreyang`, and on any file carrying the YANG-glue header. It does not refuse other generators' output, such as `plugin/registry/gated_plugins_gen.go`, which `config/yang` reaches through `command` today |
| R-2 | The linked tree differs from goyang's whole-set resolve on a subtle field | AC-5 red | Fix the emission; never relax the comparison |
| R-3 | Validator semantics drift when range, length and union checks move to Ze types | Validator and `rfc7950_validator_*_test.go` red | Port the tests first, unchanged |
| R-4 | A check added to today's loader is missing from compilation | An invalid input reaches generated Go | Preserve the entire current check set and run the generator refusal fixtures. |
| R-5 | Main changes under the C2 and C3 migration | A schema call site moves or accepts a new field | Compare call sites and tests against main at each work package boundary. |
| R-6 | Test migration is larger than the reader migration: 200 test files | Test compile errors in C2 and C3 | C2 ports the 43 goyang test files; C3 moves the 200 to the linked value or to `compiler.Compile` |
| R-7 | A reader holds a linked value while `Link` builds the next one (init, and the one publish) | `-race` reports a write to a literal | `Link` never writes its input: `TestLinkNeverWritesItsInput`, `TestLinkedSchemaConcurrentReaders` |
| R-8 | The generated literals grow the binary | Paired size measured with the same production flags | Report growth above 2 MB before continuing. |
| R-9 | One-definer lands after C1's work packages start | The emitter or equivalence fixtures rely on duplicate roots | Land C1 after one-definer and compare against the converted source. |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Every schema reader: config parsing, editor validation, completion, the command tree, API metadata. A wrong node refuses valid config or accepts invalid config |
| How is it reverted? | Per-commit revert; no config or on-disk format changes |
| Who else touches this path? | The two release fixes (they land first), `spec-config-yang-loader-structural-checks` (design), `plan/post-release/features/spec-plugin-external-yang-judges-decorate-and-backend.md` (the join), the `spec-config-yang-*` skeletons, any session adding a `.yang` module |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `go generate ./internal/component/config/yang/` | → | glue generator writes `compiled.go` per module | `TestGenerateWritesCompiledModuleBesideEachYANG` (`internal/le/yang/glue/yangglue_test.go`) |
| Supported Ze daemon build with an empty, current or stale cache | → | ensure the generated schema before the build runner | daemon build tests |
| Package init of `plugin/all` | → | registration and link into the linked value | `TestLinkedSchemaHoldsEveryLinkedModule` (`internal/component/plugin/all/schema_test.go`) |
| `ze config validate` on a config using an augmented leaf | → | `config.Schema` built from the linked value | `test/parse/yang-compiled-augmented-leaf.ci` |
| Editor `set` of an out-of-range value | → | `YANGValidator()` over the linked value | `test/editor/validation/range-length-pattern-set.et` |
| `ze start` with an external plugin whose module carries a leafref into a compiled-in module | → | `compiler.CompileExternal`, `yang.Join` | `test/plugin/external-yang-leafref-cross-module.ci` |
| Broken module in a fixture tree | → | generator refuses | `TestGenerateRefusesBrokenModule` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | A fresh download followed by a supported build or `go generate ./internal/component/config/yang/` | Writes ignored `compiled.go` and `register.go` beside every `yang/` module and in `internal/exabgp/migration/yang/`, plus the local hash manifest. A second supported build reuses them without recompiling YANG. Explicit generation produces identical bytes. Git tracks none of this output. |
| AC-2 | A fixture module with an undeclared `ze:comand` extension | Generation exits non-zero and prints the `ErrUndeclaredExtension` text naming module, file and line; writes no file |
| AC-3 | Fixture modules carry one of: uncompilable pattern, descending `length`, duplicate enum value, restricted enum the base lacks, bad extension substatement, unresolved import, invalid typedef default, default naming an `if-feature` enum, absent augment target, duplicate augmented node, leafref prefix outside the declaration's imports, or a deviation the loader refuses today. | Generation refuses each with the existing diagnostic and source location. Valid deviations, identities, and any syntax already handled by the loader still compile. |
| AC-4 | Invoke the supported daemon build with an empty cache, a valid or invalid source change, an addition or removal, or edited generated Go. Cover imports and included submodules. | The build runner starts only after the cache matches the current inputs. Valid edits regenerate it. Invalid YANG reports the source error before the runner starts and leaves the last valid generation intact. An explicit check detects a hand edit to generated Go. |
| AC-5 | In memory: `Emit` over every module, then `Link` per subset, each compared with a goyang whole-set resolve of the same subset's text, child order compared with the D-1 order function. Subsets: (1) every module; (2) the default daemon tags (`featuretags` plus the `go list -deps` of `plugin/all` that `internal/le/plugin/imports` derives); (3) the `ze_core` tags; (4) the closure of `ze-bgp-conf` plus `ze-graceful-restart`; (5) the closure of `ze-iface-conf` with no augmenter; (6) the default set plus a fixture external module that augments a compiled-in container and carries a leafref into it, linked by `Join` | Equal node by node: name, kind, module, config, mandatory, presence, default, key, unique, list bounds, when, must, extensions, type facts including the qualified leafref path, child order |
| AC-6 | Benchmarks on the owner's Mac, no `-race` | Registration and link of every module at most 5 ms; `YANGValidator()` at most 1 ms per call; `config.YANGSchema()` build time reported |
| AC-7 | `ze` starts with a config naming no external plugin | The compiler's call counter reads zero after start (`TestStartWithoutExternalPluginsCompilesNothing`) |
| AC-8 | `ze schema show ze-bgp-conf` | Prints the module source unchanged (`test/parse/cli-schema-show.ci`) |
| AC-9 | Config setting graceful-restart under `bgp peer session capability` | Parses and validates through the grafted node (`test/parse/yang-compiled-augmented-leaf.ci`) |
| AC-10 | Editor test package under `-race` | Completes in the default timeout; an out-of-range value is refused with today's message |
| AC-11 | `ze exabgp migrate` | Output unchanged (`test/exabgp`); schema compiled; no nil-on-error path |
| AC-12 | grep of the run-time tree after C3 | No `DefaultLoader`'s text producer (`resolveDefault`, `LoadRegistered`, text `RegisterModule`, `RegisterModuleForTest`), no `ParseYANGMetadata`, no `CollectPluginYANG`, no module-text argument of `YANGSchemaWithPlugins` or `YANGValidatorWithPlugins`, no `loadYANGModules`, no `Resolved.HoldsModuleText`, no `embed.go` in a `yang/` package. `AddModuleFromText` exists only in `compiler` |
| AC-13 | Every completion, `ze schema`, inline-list and command-tree test | Green with the D-1 expectations the definition-order fix set |
| AC-14 | The 200 test files that call `DefaultLoader`/`NewLoader` or load fixture text | Read the init-linked value for real modules, or compile fixture text with `compiler.Compile`; no test mutates the global registry; grep finds no `RegisterModuleForTest` |
| AC-15 | `checkStructure` over every module | One walk per module; substatement fields computed once per type; every refusal unchanged. Built `fa47934b25` |
| AC-16 | A join of external modules | Ze's statement checks run over the external modules only; a refused join names the failing module without a whole-set resolve per module where an error belongs to a declared module. Built `91aa35862c`, with the scope its correction row states; absorbed by AC-18 |
| AC-17 | `loadLCPDefaults` after C3 | Reads the compiled `lcp` grouping from the shared linked set and reports missing or invalid defaults through the existing contract. |
| AC-18 | `ze start` with one external plugin declared, against the same binary with none | The added cost is the plugin's own launch and the compile of its modules against their import closure: the profile shows no parse or resolve of a compiled-in module outside that closure under `joinDeclaredPlugins`. Shown on the owner's Mac, both configs interleaved; the figure is written into `docs/plugin-development/schema.md`. Closes R-19 and Q10 of the external-plugin spec |
| AC-19 | `BenchmarkSchemaBuildStages` | Time and allocations per stage; allocation figures valid on any host, time only from the Mac. Built `d0d2fd1d88` (time owed from the Mac) |
| AC-20 | A module whose `augment` adds a node its target already holds: between two external modules, and into a compiled-in container | Refused, compiled-in or external, naming the augmenting module. Built `91aa35862c` (`TestJoinNamesTheModuleThatAugmentsADuplicateNode`); after C3 the same test passes through `Link`'s conflict |
| AC-21 | The same compiled modules linked in two registration orders | Identical linked values, children in D-1 order (`TestLinkOrderIsIndependentOfRegistrationOrder`) |
| AC-22 | Cross-module leafrefs: `ze-tacacs-conf`'s absolute path at generation; a fixture leaf augmented into another module's container with a relative path to a sibling of the target; a fixture leafref in a typedef of an imported module; a fixture leafref in a grouping used by another module; an external module whose leafref names a compiled-in leaf and one that names a node a third module augments in | Each is accepted and its value validates against the target; a fixture path whose prefix names a module the written module does not import is refused with today's text and fix |
| AC-23 | `go list -deps ./internal/component/config/yang` after C3 | No goyang package (`TestRuntimeSchemaPackageImportsNoGoyang`) |
| AC-24 | `ze start --plugin ze.<name>` naming a compiled-in plugin, after C3 | The plugin starts and config under its root parses through compiled registration. The deleted `TestReloadVerifierRetainsSelectedPluginSchema` covers a module with no generated registration, a case ruled out by the new registration contract. |
| AC-25 | Link compiled fixtures with valid `add`, `delete`, `replace`, and `not-supported` deviations, an external deviation that invalidates a built-in leafref outside the external closure, an external derived identity used by a built-in identityref, and registered targets present and absent in the selected schema. | Each valid operation changes the pre-deviation declaration exactly once. The resulting tree matches full resolve, including inherited config after an ancestor changes and a removed node targeted after augmentation. The invalidated leafref produces the existing refusal. The derived identity validates and eligible participants receive the same ordered `bus` block. Cover live start and offline declare mode. |
| AC-26 | Compare the same full-featured daemon and configuration after the one-definer conversion and before C2, then after C3. | Report schema parse/resolve or link time, `YANGSchema()` lowering, wall time through readiness and binary bytes. Use consistent tags, toolchain and host with interleaved repetitions and spread. Compare the cut-down lab's sampled YANG CPU separately. |
| AC-27 | Pass a module that parses and resolves but fails a checked schema lowering rule to the standalone generator and the external candidate join. | Both report the shared lowering refusal and its source context. Generation writes no compiled Go or hashes. The join keeps its previous published schema. |

Correction kept from 2026-11-17: AC-16 built scope. "Without one more whole-set
resolve per declared module" holds when an error belongs to a declared module
(a goyang error located in its file, a leafref error on a leaf it wrote, a Ze
check error found over that module); a goyang error with no location or one in
a compiled-in file still resolves each declared module alone.

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestGenerateWritesCompiledModuleBesideEachYANG`, `TestGenerateIsByteStable` | `internal/le/yang/glue/compiled_test.go` | AC-1 | |
| `TestGenerateRefusesBrokenModule` (one row per AC-3 fault) | same | AC-2, AC-3 | |
| `TestGlueCheckNamesStaleCompiledFile` | same | AC-4 | |
| `TestDaemonBuildRefusesStaleCompiledYANG` | Daemon build entry tests | AC-4 | |
| `TestGeneratorImportsNoGeneratedPackage` | `internal/le/yang/glue/gen_imports_test.go` | R-1 | |
| `TestLinkedEqualsWholeSetResolve` (six subsets) | `internal/le/yang/glue/equivalence_test.go` | AC-5 | |
| `TestLinkOrderIsIndependentOfRegistrationOrder` | `internal/component/config/yang/link_test.go` | AC-21 | |
| `TestLinkReportsConflictsAsValues`, `TestLinkNeverWritesItsInput` | same | OD-6, R-7 | |
| `TestGraftMissingTargetIsBUG`, `TestLinkedSchemaConcurrentReaders` (`-race`) | `internal/component/config/yang/registry_test.go` | A-2, R-7 | |
| `TestCrossModuleLeafrefs` (one row per AC-22 case) | `internal/component/config/yang/compiler/leafref_test.go` | AC-22 | |
| `TestEmitAndLinkDeviations`, `TestCompileExternalDeviationChecksReferencesOutsideClosure`, `TestJoinedIdentityExtendsBuiltinIdentityref`, `TestCompiledParticipantGraftsPreserveTargetsAndDefinitionOrder` | `internal/component/config/yang/compiler/` and `internal/component/config/yang/compiled_participants_test.go` | AC-25 | |
| `TestGenerateRefusesInvalidLoweredSchema`, `TestJoinedSchemaRefusesInvalidLowering` | Generator and config schema tests | AC-27 | |
| `TestRuntimeSchemaPackageImportsNoGoyang` | `internal/component/config/yang/compiler/runtime_boundary_test.go` | AC-23 | |
| `TestLinkedSchemaHoldsEveryLinkedModule`, `TestStartWithoutExternalPluginsCompilesNothing` | `internal/component/plugin/all/schema_test.go`, `cmd/ze/schema_startup_test.go` | wiring, AC-7 | |
| `BenchmarkSchemaBuildStages/registered-link`, `BenchmarkSchemaBuildStages/validator` | `internal/component/plugin/all/schema_build_bench_test.go` | AC-6 | |
| `TestCommandLinePluginRootParses` | `internal/component/bgp/config/yang_cli_plugin_root_test.go` | AC-24 | |
| Ported: `rfc7950_validator_*_test.go`, `rfc7950_reference*_test.go`, `validator_test.go`, `enum_test.go`, `command_test.go`, `loader_*_test.go`, `join*_test.go` | their packages | R-3 | |
| `BenchmarkSchemaBuildStages` and `loader_stages_test.go` | `internal/component/plugin/all`, `config/yang` | AC-19 | built `d0d2fd1d88` |
| `loader_structure_walk_test.go` | `internal/component/config/yang/compiler/` | AC-15 | built `fa47934b25` |
| `TestJoinDoesNotCheckCompiledInModulesAgain`, `TestJoinNamesTheModuleThatAugmentsADuplicateNode` | `config/yang/join_checks_test.go` | AC-16, AC-20 | built `91aa35862c` |
| `TestLCPDefaultsReadTheProcessModuleSet`, `TestLCPDefaultsAreTheSharedGroupingDefaults` | `internal/component/l2tp/pppconfig/lcp_shared_set_test.go` | AC-17 | built `c1b1ad36c6` |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| enum value (RFC 7950 Section 9.6.4.2) | -2147483648..2147483647 | 2147483647 | -2147483649 | 2147483648 |
| range bound, `uint64` leaf | 0..18446744073709551615 | 18446744073709551615 | -1 | 18446744073709551616 |
| graft path depth | 1..8 today | 8 | 0 (empty path refused) | N/A (bounded by the tree) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `yang-compiled-augmented-leaf` | `test/parse/yang-compiled-augmented-leaf.ci` | Operator configures a leaf another module augments | |
| `range-length-pattern-set` | `test/editor/validation/range-length-pattern-set.et` | Operator types an out-of-range value in the editor | |
| `external-yang-leafref-cross-module` | `test/plugin/external-yang-leafref-cross-module.ci` | An external plugin's leaf refers to a compiled-in list; a valid value loads, an absent one is refused | |
| `cli-schema-show` (existing) | `test/parse/cli-schema-show.ci` | Operator prints a module's YANG | |
| existing `test/exabgp` suite | `test/exabgp/` | ExaBGP migration unchanged | |

### Interop Tests (Scope: protocol)
N-A: no wire-visible change.

## Files to Modify
- `internal/component/config/yang/register.go`, `loader.go`, `join.go`, `join_command.go`, `publish.go`, `registration_held.go`, `loader_reference.go`, `reference_path.go`, `reference_source.go`, `validator.go`, `validator_mandatory.go`, `validator_registry.go`, `command.go`, `command_argdefs.go`, `enum.go`, `rpc.go`, `rpc_publish.go`, `metadata.go` - compiled form, `Link`, registry; the loader and checks move to `compiler` in C3
- `internal/component/config/yang_schema.go`, `schema.go`, `validate_sections.go`, `flatten.go`, `loader.go`, `declared_schemas.go`, `claims/schema.go` - read the linked value; `loadYANGModules` and the module-text arguments deleted; the schema-build checks move to the compiler
- `internal/component/config/yang/cli/tree.go`, `config/cli/cmd_edit.go`, `config/schema/cli/main.go`, `config/infra/authz.go`
- `internal/component/cli/completer.go`, `completer_validate.go`, `validator.go`, `internal/component/cli/client/main.go`, `cli/testing/headless.go`
- `internal/component/aihelp/aihelp.go`, `internal/component/iface/validate.go`, `internal/component/plugin/server/server.go`, `internal/component/plugin/inprocess.go` (`CollectPluginYANG` deleted), `internal/component/plugin/cli/test_cmd.go`, `internal/component/bgp/config/loader.go`, `internal/component/bgp/config/register.go`
- `cmd/ze/hub/session_factory.go`, `command_meta.go`, `service_web.go`, `declared_plugins.go` (only if the call changes)
- `internal/exabgp/migration/schema.go`
- `internal/component/plugin/registry/registry.go` and the 73 `Registration.YANG` sites
- `internal/le/repo/inventory/inventory.go`, `internal/le/arch/enumeration/corpus.go`, `internal/le/doc/yangcontract/*.go`, `internal/le/config/claims/configclaims.go`, `internal/le/cli/dispatch/resolver.go`, `internal/le/cli/list/commandlist.go`, `internal/le/cli/grammar/cligrammar.go` - linked value or compiler, per reader
- `internal/le/yang/glue/*.go`, `internal/le/build/compile/build.go`, `internal/le/build/compile/daemon.go`, `internal/le/build/compile/inputs.go`, `ze`, `.github/workflows/` - emit `compiled.go`, retire `embed.go`, enforce source-hash checks before supported daemon builds invoke the compiler
- every `yang/` package: `embed.go` deleted, `register.go` regenerated
- `docs/architecture/config/yang-config-design.md` (section 3, the join and the decided design), `docs/architecture/command-ownership.md`, `docs/plugin-development/schema.md` (AC-18 figure), `ai/INDEX.md` `./le yang glue` row, `ai/patterns/registration.md`

## Files to Create
- `internal/component/config/yang/model/` (C1) - dependency-light compiled schema model
- `internal/component/config/yang/compiler/` (C3) - the moved loader, checks and `Emit`, `CompileExternal`
- `internal/component/config/yang/coreyang/` (C3) - the two core modules and their generated files
- `internal/component/config/yang/generate.go`, `internal/le/yang/glue/gen/main.go`
- `internal/exabgp/migration/yang/` - `exabgp.yang` moved here
- `test/parse/yang-compiled-augmented-leaf.ci`, `test/editor/validation/range-length-pattern-set.et`, `test/plugin/external-yang-leafref-cross-module.ci`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No module content changes |
| YANG validation constraints | No | Constraints unchanged; their checks move to generation |
| YANG custom validators | No | `ze:validate` registration unchanged; the held judge reads compiled data |
| CLI commands/flags | No | `--plugin` keeps its behaviour; `ze schema show` output preserved |
| CLI grammar (keyword before value) | N-A | No command added |
| Editor autocomplete | Yes | `internal/component/cli/completer.go` reads compiled nodes |
| Functional test for new RPC/API | N-A | No new RPC |
| Pipe completeness | N-A | No new output |
| Env var registration | No | None added |
| Doctor check for runtime dependencies | N-A | Removes a run-time dependency; adds none |
| Prometheus counters/metrics | No | None |
| BGP family surface | N-A | Not a family change |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Start cost improves |
| 2 | Config syntax changed? | No | - |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | Yes | `docs/plugin-development/schema.md`: the start cost of an external plugin (AC-18), and that its leafref may name an imported module's node |
| 6 | Has a user guide page? | No | - |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | No | The Stage 1 schema list is unchanged |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | RFC 7950 tagged tests move to the compiler: `rfc/short/rfc7950.md` anchors updated in the commit that moves them |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md` if fixture YANG changes shape; the `docs/contributing/` page naming generated files |
| 11 | Affects daemon comparison? | No | - |
| 12 | Internal architecture changed? | Yes | `docs/architecture/config/yang-config-design.md` section 3 (the decided design is recorded there, 2026-11-18; each commit corrects what it makes wrong), `docs/architecture/command-ownership.md` |
| 13 | Route metadata keys added/changed? | No | - |
| 14 | Prometheus counters added/changed? | No | - |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | - |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation: `./le spec citation anchors spec plan/post-release/engineering/spec-config-yang-compiled-at-build-time.md`. Declared by `// Design:` headers: `syntax.md`, `core-design.md`, `hub-architecture.md`, `api/architecture.md`, `features/ai-first.md`, each checked in the commit that changes its source |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `yang-config-design.md` "Registration Pattern" shows `embed.go`; updated in C3 |

## Design presentation

### What changes

Ze generates and checks one Go schema per built-in YANG module. A daemon
build verifies the hashes of the module, imports, and included submodules.
The daemon links the generated modules, lowering the same schema for config,
command, and RPC readers. A plugin's text declaration still compiles when
it arrives.

### Before and after

A full-featured daemon currently parses and resolves its entire built-in
schema on startup. With compiled schema, a plugin-free start links its Go
data and never invokes the YANG parser. An external plugin adding a leafref
to a built-in list still passes through the declaration join before the
full config parse. An edit to an imported built-in YANG file invalidates
the dependent compiled schema. The next supported build regenerates it
from the current sources.

### Alternatives set aside

A decoded blob adds a startup pass. A schema per tag set couples generation
to tag combinations. goyang literals depend on its internal types. A
fallback to built-in source parsing would keep the stale output usable.
Use one static Ze model and one runtime linker instead.

### Documents departed from

| Document | Before | After |
|----------|--------|-------|
| `ai/doors/config-yang.md`, Where it sits | Components embed source at build time and register it at initialization. | Supported builds generate compiled declarations in the local cache. Package initialization registers those declarations. |

### Choices for Thomas

Thomas selected per-module data, definition order, cross-module leafrefs,
and removal of built-in text hand-over in November. On December 1 he chose
to store and check the hashes and generate the local cache on the first
build of a download. The native approval
records the current design digest before implementation. The most delicate
part to review is a deviation supplied by an external plugin that changes
a target referred to outside its import closure. AC-25 holds that case to
the current parser's verdict.

## Implementation Steps

`ai/rules/no-layering.md`: "When replacing X with Y, X MUST be deleted first and
Y MUST be implemented after. A hybrid, a gradual migration, a fallback to the
old path and any other shape that keeps both MUST NOT be written."

### Steps P0 to P3 (built on branch `worktree-yang-compiled`, 2026-11-18)

| Step | Commit | Criterion | Still owed |
|------|--------|-----------|------------|
| P0 staged benchmark | `d0d2fd1d88` | AC-19 | The time per stage, from the owner's Mac |
| P1 one walk per module in `checkStructure` | `fa47934b25` | AC-15 | Nothing |
| P2 the join checks the external modules only; duplicate augmented nodes refused | `91aa35862c` | AC-16, AC-20 | Nothing short of AC-18 |
| P3 `loadLCPDefaults` reads the shared set | `c1b1ad36c6` | AC-17 | Nothing |

Scoped evidence the main thread ran: `./le test unit pkg` green on `config/yang`,
`config`, `l2tp/pppconfig`, `l2tp/pppoe`, `l2tp/ppp/yang`; changed-code lint
clean except a finding at `command_test.go` that predates the series. Reds seen
and not caused by it: `plugin/all` `TestGeneratedPluginImportsCurrent` and
`TestFeatureGatedModulesEnumerated` (base `8fb9a9295e`: `all_ze_exabgp.go`
lacks `internal/plugins/exabgp/yang`); 16 `cmd/ze/hub` tests (three groups are
the external-plugin spec's); `l2tp` `TestKernelPPPAdmission*`, unattributed.

### Commits C1 to C3

| Replaced | X | Y | Commit |
|----------|---|---|--------|
| The form readers consume | goyang `Entry` and `Statement` | the Ze compiled node type | C2 |
| The producer of the schema | runtime parse and resolve of registered text | generated literals registered at init and linked on first schema use | C3 |

In each commit every reader reads one form and one producer is live. No commit
registers a module twice, ships `embed.go` beside `compiled.go`, or keeps a
fallback. Each commit is built from several work packages on the branch.

1. **C1: compiled model, `Emit`, `Link`, and the generator chain.** The dependency-light model lives in `config/yang/model`. The emitter starts beside the loader and the generator uses the existing glue path. C1 exercises generation in fixtures with the daemon still on the text producer.
   - Add the compiled type with `Location`, `Order` and the qualified leafref path; `Emit` (a resolved unit to compiled modules, declared children in D-1 order through the release fix's order function); `Link` (non-mutating, conflicts as values, grafts by D-1 key).
   - The emitter writes only into its tests' temporary fixture trees; C1 puts no generated file in the tree and adds no registry.
   - Tests: `TestGenerateWritesCompiledModuleBesideEachYANG`, `TestGenerateIsByteStable`, `TestGenerateRefusesBrokenModule`, `TestGlueCheckNamesStaleCompiledFile`, `TestGeneratorImportsNoGeneratedPackage`, `TestLinkedEqualsWholeSetResolve` (subset 6 against today's `yang.Join`), `TestLinkOrderIsIndependentOfRegistrationOrder`, `TestLinkReportsConflictsAsValues`, `TestLinkNeverWritesItsInput`. The equivalence test is red before emission is complete and green after.
   - Capture the Mac baseline from an identified revision after the one-definer conversion, before C2. Measure generated schema build cost and binary size with the same production build flags in C3.
   - Depends on: neither OD-2 (C3's) nor the one-definer fix for buildability (two namespaced roots are representable), but the emitted tree and the equivalence expectations follow whatever the tree holds, so C1 lands after both fixes are on the branch (working order). Its D-1 order and the child-order assertion of AC-5 need the definition-order fix's order function. What can start now: the compiled type, `Link`'s graft, copy and conflict mechanics, the generator chain and refusal tests, the bootstrap test.
2. **C2: every reader moves to the compiled type (one commit).**
   - `Resolved` holds only the compiled linked set. The current source path still parses and resolves registered text inside `config/yang`, then emits and links it for the ported readers.
   - Port every run-time reader and the `internal/le` readers: validator (ranges, lengths, unions), command tree, argument definitions, enums, RPC extraction, metadata, config schema build and its order, completer, CLI client, aihelp, authz, iface, plugin server, schema CLI, hub, exabgp, the join's set refusals, the publish, the held judge, the leafref path resolver and check (`checkReferences`, now over the linked unit). Port the 43 test files importing goyang.
   - Afterwards goyang is referenced only by the loader, its checks and `Emit`.
   - Tests: the ported validator, enum, command, reference and join tests; AC-9, AC-11, AC-13 suites.
3. **C3: the producer switch (one commit).**
   - Generate `compiled.go` and `register.go` for every module. Move core modules to `coreyang`. Register module data at init and link the registered built-in set on first schema use.
   - Move the loader, the checks and `Emit` to `config/yang/compiler`; add `CompileExternal`; `Join` takes compiled modules; `config.JoinExternalModules` and `config.PublishExternalModules` compile then join.
   - Delete in the same commit: the run-time compile of compiled-in modules; text `RegisterModule`, `Module.Content`, `RegisterModuleForTest`, `Modules()`; every `embed.go`; `ParseYANGMetadata`; the generation key; the `--plugin` text hand-over (`CollectPluginYANG`, `loadYANGModules`, `HoldsModuleText`, the module-text arguments), with the design page section "Joining a module that no `init()` registered" corrected and `TestReloadVerifierRetainsSelectedPluginSchema` removed (owner go-ahead 2026-11-18; the commit body cites it).
   - Switch the `Registration.YANG` sites to the compiled model. Have build tooling and CI prepare the ignored cache from the target tree's sources. Keep the query and live declaration paths feeding the same compiler and link.
   - Migrate the 200 test files (AC-14).
   - Measure the other schema caches (`gnmi` `schemaOnce`, `traffic` and `firewall` `backendGateSchemaOnce`, `command.go` `validateOnce`) and delete each one with no measured need.
   - Tests: `TestLinkedSchemaHoldsEveryLinkedModule`, `TestGraftMissingTargetIsBUG`, `TestLinkedSchemaConcurrentReaders`, `TestCrossModuleLeafrefs`, `TestRuntimeSchemaPackageImportsNoGoyang`, `TestCommandLinePluginRootParses`, benchmarks, AC-7, AC-10, AC-12, AC-14, AC-18, AC-22, AC-24, `external-yang-leafref-cross-module.ci`.
4. **Docs:** each commit edits the pages its code makes wrong; the last work package of C3 runs the anchor sweep.

### Implementation evidence

| Check | Result |
|-------|--------|
| C1–C3 | `c232618b64` added the compiler and linker, `71c8ff62b3` moved the schema readers, and `beba549f0f` enabled the build cache and removed the old built-in text loader. All 243 cache source digests matched the C3 commit. |
| Built-in startup | `TestStartWithoutExternalPluginsCompilesNothing` booted the daemon and passed on the Mac, with both compiler counters at zero. |
| Compiled-in BGP plugin | `bgpls-export-lifecycle` passed on the full `zetest` build of `dd14219d61`. The daemon started `--plugin ze.bgp-ls-export`, accepted that plugin's configuration, and completed the UPDATE lifecycle in 6.0 seconds. The 360 Go cache files were regenerated from the same revision. |
| External joins | The production join preserves late bus participants, rejects duplicate effective config children, and passes the seven cross-module leafref cases. The live external leafref fixture received its config on the Mac. |
| External identity and invalid lowering | `TestJoinedIdentityExtendsBuiltinIdentityref` passes. The built-in leaf accepts the external identity after joining, and the previous schema keeps its original choices. `TestJoinedSchemaRefusesInvalidLowering` and `TestGenerateRefusesInvalidLoweredSchema` both pass with a mandatory leaf that declares a default. The failed join reports the external source and leaves the linked schema and its lowered cache intact. |
| Editor | The full race suite passed in 133.849 seconds with `b9c8664fc4` and the demo session's existing field-allowlist correction supplied in the test overlay. `TestCompletionShowsOwnerAndAugmentSummaries` uses one root definer and one augment. `TestMergeKeepsEveryDeclarationsHelp` covers distinct, repeated and absent summaries. The full-featured editor harness also passed `range-length-pattern-set`, including refusal text and clean candidate state. |
| Cache admission and publication | The scoped full-featured Linux run passed `TestDaemonBuildRefusesStaleCompiledYANG`, `TestEnsureCompiledSharesColdGeneration`, `TestGenerateRefusesInvalidLoweredSchema`, and the interface-name keeper check through the current publication API. |
| RFC evidence | `98020c17e5` rejudged 22 YANG and OSPF audit rows, resealed 13 byte-identical test bodies, and replaced eight loader replays with producer mutations that fail the intended assertions. The RFC 7950 section 6.5 verdict records the difference between the typedef tests and the schema-node path requirement. |

The repository-wide RFC check still reports 208 findings. The rerun reported
no findings against RFC 7950, RFC 2328 or RFC 5340, and the interface test
package passed its scoped check.

The first matched Mac comparison used `b30a22b88e` before C2 and
`9f6759f99b` after C3. Both builds used Go 1.27.4 on an Apple M4 Max, with
`CGO_ENABLED=0`, `-trimpath`, `-buildvcs=false` and the same full feature
tags and BGP config. Readiness is the median of 20 interleaved starts. The
schema rows are medians of three benchmark runs.

| Measurement | Before C2 | First C3 build |
|-------------|-----------|----------------|
| Built-in schema load | 44.85 ms | 0.447 ms for package registration |
| Schema resolve or link | 24.42 ms | 6.24 ms for linking |
| Config lowering | 4.09 ms | 8.02 ms |
| Total time to ready | 166.23 ms, range 161.30–170.76 ms | 411.65 ms, range 395.94–466.86 ms |
| Binary size | 135,078,162 bytes | 146,154,226 bytes |

The first C3 build missed both AC-6 budgets. Reading bus targets cloned every
plugin registration, including its compiled YANG graph, on every schema
lookup. `2fd79f1314` reads the participant paths and message declarations
directly. The corrected build's warm lookup and validator each use 928 bytes
and 33 allocations per call in the Linux allocation check, down from about
3.91 MB and 33,580 allocations in the first Mac run. The cut-down browser
lab's 44% share of sampled startup CPU comes from a separate workload.
<!-- source: internal/component/config/register_bus.go -- collectBusParticipantTargets -->
<!-- source: internal/component/plugin/registry/bus_decl.go -- ParticipantSchemaPaths, DeclaredSends -->

A second Linux profile found that `LoadConfigForStart` and `runValidation`
still copied compiled YANG through plugin lookups that use only registration
metadata. `576551c809` gives those callers metadata-only snapshots. With the
same config and build flags, bytes allocated per startup-config call fell
from 18,267,526 to 1,528,424. Bytes per validation call fell from 23,187,073
to 2,536,011. The registry race suite and scoped config tests passed. The
matched Mac timings are below.
<!-- source: internal/component/plugin/registry/registry.go -- AllWithoutYANG, LookupWithoutYANG -->
<!-- source: internal/component/config/bus_validate.go -- collectParticipantNodeTemplates, discoverParticipants -->

#### Corrected matched Mac comparison (2026-12-01)

The retake compares `b30a22b88e` with `576551c809` on the same M4 Max and
Go 1.27.4. Both builds used all production feature tags with `ze_core` and
`ze_distro`, `CGO_ENABLED=0`, `-trimpath`, `-buildvcs=false`, and the same BGP
config. Readiness is the median of 20 interleaved starts per build after
three warmups. The schema rows are medians of three benchmark runs. Package
registration is the sum of the YANG package clocks from Go's `inittrace`.

| Measurement | Before C2 | Corrected C3 |
|-------------|-----------|--------------|
| Built-in schema load or registration | 44.796 ms | 0.414 ms for package registration |
| Built-in schema resolve or link | 24.085 ms | 0.758 ms for registered-module linking |
| Config schema lowering | 4.066 ms | 2.429 ms |
| Cached validator lookup | — | 2.018 µs |
| Total time to ready | 169.253 ms, range 163.016–176.267 ms | 139.562 ms, range 130.921–147.389 ms |
| Binary size | 135,078,162 bytes | 146,447,474 bytes |

The corrected build reaches ready 29.691 ms sooner at the median (17.5%).
Registration and link take 1.172 ms together, below the 5 ms AC-6 budget.
The validator lookup is below the 1 ms budget. Linking uses about 1.42 MB
and 12,074 allocations per call. Config lowering uses about 3.58 MB and
33,778 allocations per call, down from about 3.83 MB and 39,847. The binary
grew by 11,369,312 bytes (8.42%), above the R-8 reporting threshold.
<!-- source: internal/component/plugin/all/schema_build_bench_test.go -- BenchmarkSchemaBuildStages -->
<!-- source: cmd/ze/hub/main.go -- writeReadyFile -->

The same corrected binary reached ready in 140.184 ms without an external
plugin and 207.396 ms with the external leafref fixture. The median paired
increase across 20 interleaved starts per config was 67.671 ms. Each fixture
start delivered the config to the plugin. The built-in startup probe again
observed zero loader creations and zero external compiler calls. The external
CPU profile locates compilation under `joinDeclaredPlugins`. The import and
include closure test succeeds with an unreadable unrelated module in the
linked built-in set, establishing which inputs the compiler reads.
<!-- source: cmd/ze/schema_startup_test.go -- TestStartWithoutExternalPluginsCompilesNothing, TestProfileExternalSchemaStartup -->
<!-- source: internal/component/config/yang/compiler/external_test.go -- TestCompileExternalUsesImportAndIncludeClosure -->

#### gNMI schema cache (2026-12-01)

Keep `Server.schemaOnce`. On the M4 Max with Go 1.27.4 and the full
232-module build at `18be636145`, five runs measured median warm lookups of
2.463 ns and zero allocations through the server cache, and 1.854 µs,
928 bytes and 33 allocations directly through `config.YANGSchema()`. The
benchmark checked that both paths returned the same schema. Get and Set read
it for each request, and Subscribe reads it when creating the subscription.
The per-server cache avoids the shared lookup cost on those paths.
<!-- source: internal/component/gnmi/server.go -- Server.configSchema -->
<!-- source: internal/component/gnmi/get.go -- Server.Get -->
<!-- source: internal/component/gnmi/set.go -- Server.Set -->
<!-- source: internal/component/gnmi/subscribe.go -- Server.Subscribe -->
<!-- source: internal/component/config/yang_schema.go -- YANGSchema -->

### Effort

Re-estimated 2026-11-18 from the re-measured reach.

| Commit | Reach | Estimate |
|--------|-------|----------|
| C1 | compiled type, `Emit`, `Link` with D-1 keys and conflicts, glue emitter, generator `main`, the equivalence test over six subsets | 5 to 6 days |
| C2 | 39 run-time and 8 `le` files importing goyang, 315 `*yang.Entry` references, 43 goyang test files; validator range, length and union port; the leafref resolver; the join's set refusals and the publish | 15 to 18 days |
| C3 | 175 generated packages, 73 registration sites, 200 test files, the compiler move and `CompileExternal`, the text hand-over deletion, the caches | 11 to 14 days |
| Total | | 31 to 38 agent-days (18 to 23 on 2026-10-16) |

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file and symbol |
| Correctness | The equivalence test covers six subsets; no run-time reader reads goyang (AC-23) |
| Naming | One generated variable per module, named after the module; no `<Module>YANG` text variable remains |
| Data flow | Only generated `register.go` and the publish write the current value; readers never mutate |
| Rule: no-layering | No reader consults both the text loader and the compiled schema |
| Rule: principles (silent zero) | No reader answers empty when a module is absent; absence is an error or a `BUG` |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| No compile of a compiled-in module at start | `TestStartWithoutExternalPluginsCompilesNothing` output |
| Generated files fresh | `./le yang glue check` |
| Validator cost | `BenchmarkSchemaBuildStages/validator` output |
| Broken module fails the build | `TestGenerateRefusesBrokenModule` output |
| Cross-module leafrefs work | `TestCrossModuleLeafrefs`, `external-yang-leafref-cross-module.ci` output |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | An external plugin's module text is operator input: `CompileExternal` and `Join` refuse it naming the plugin and the module, never panic |
| Fail closed | A link conflict at init panics with `BUG`, never skips the node |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the commit that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Open Owner Questions

| # | Question | State on 2026-11-18 | Recommendation |
|---|----------|---------------------|----------------|
| Q1, OD-2 | Delete the `--plugin` text hand-over? | **Answered:** "Okay, do what you need." (owner, 2026-11-18): deleted in C3 with the design page and the test (Behavior to change) | - |
| Q3 | Generator bootstrap | Use a standalone generator that links no generated module package. `le` can call the same implementation but links generated modules. | - |
| Q4 | Original YANG bytes | Retain them for `ze schema show` and to compile external imports and includes. Record their source hashes at build time. | - |
| Q5 | Compiled type | Use a Ze-owned leaf model to avoid a registry-to-command import cycle. | - |
| Q6 | Structural checks | Landed in `b7e3dc565b`. The compiler preserves those checks. | - |
| Q7 | Carrier for C2 and C3 | **Answered:** the worktree branch `worktree-yang-compiled` (owner, 2026-11-17, "We can start that optimization in a different tree") | - |
| Q8 | Load order of the plugin block, external plugins, their YANG and the full config | **Answered** by built code and the owner's "It is in the design" (2026-11-15): first pass, run the plugins, join and publish, full parse | - |
| Q9 | Relink on reload | **Answered:** never; modules change only when `ze` restarts (owner, 2026-11-15) | - |
| Q10 | Start-time budget of an external module | **Answered by measurement:** about 300 ms on the server today, indicative; AC-18 owns the Mac figure | - |
| Q11, OD-1 | Per-module compiled literals or way 3 | **Answered:** "Per module." (owner, 2026-11-18) | - |
| Q2 | Bucket | Answered by placement: `plan/post-release/engineering/` (`4831b585d9`) | - |

### Design decisions (2026-11-18)

| # | Subject | State |
|---|---------|-------|
| OD-1 | Per-module compilation (A5) | Owner: "Per module." |
| OD-2 | The `--plugin` text hand-over | Owner go-ahead to delete it in C3 |
| OD-3 | Order against the one-definer fix | Working order: the fix lands first (main session's sequencing under the owner's "ok" of 2026-11-17; he did not object). The compiled form carries no `Schema.Define` merge |
| OD-4 | Child order | Owner: "Yes, I keep the order of the definition." D-1 stands; the definition-order fix lands first; `Link` orders grafts by D-1 key |
| OD-5 | Cross-module leafrefs | Owner: "No leaf ref must work cross module." Qualify names in the compile unit. The linked checker decides references affected by deviations. |
| OD-6 | `Link` failing | Decided: conflicts as values, `BUG` at init, operator refusal at the join |
| OD-7 | Non-mutating `Link` | Decided: kept, for the reasons in "Choices of the redesign" |
| OD-8 | Caches | Decided: `resolvedCache` and the publish contract stay; the lowering is not compiled |
| OD-9 | Package layout | Decided: "Package layout" |
| OD-10 | The transport-only rule (owner, 2026-11-17) | No conflict: one compiler and the same judges for both; only the time differs, by transport. Rechecked 2026-11-18 |

## Design Insights

- From the P0 baseline: text load and goyang's processing are about 96% of a build's allocations, so only a form that skips both at start changes a start much.
- External compilation parses the declared modules and their import and include closure. Deviations can change targets used by built-in modules outside that closure. Check those references in linked compiled data, without parsing the rest of the set (AC-18, AC-25).
- Built-in YANG Go is a local build cache. The handwritten sources and generator carry its reproducible inputs in Git.

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Per-module compiled tree plus contributions (owner, 2026-11-18) | A1 to A4; way 3 | Use static Go data and apply set-dependent contributions through the shared linker. |
| Qualified leafref paths and linked validation | Refuse cross-module leafrefs or reparse the full set | Validate against the complete linked tree when deviations can affect the verdict. |
| Non-mutating `Link` with D-1 keys | Graft in place at init; registration-order grafts | A refused join leaves the compiled-in value intact; order independent of init order |
| The loader moves to `compiler` in C3 | Move in C1 and leave reader imports split | Keep one producer and one reader model in each phase. |
| The compiler stays linked into `ze` | A generator-only compiler | External plugin YANG arrives at start (owner goal 2026-10-16); AC-7 proves no compile without one |
| Generator independent of YANG-glue output | Run `./le` from the directive | Bootstrap |

## Known Limitations

- Without a daemon, config commands query declared plugins in `declare` mode. The running daemon uses the set published at boot.
- The plugins and their modules change only when `ze` restarts (owner ruling, 2026-11-15).
- Owner ruling (2026-10-16): "if a user use an external plugin the security is on him". No trust sandbox for external YANG; the join refuses invalid YANG and every case of its refusal table.
- The join does not judge `ze:decorate` and `ze:backend` names: `plan/post-release/features/spec-plugin-external-yang-judges-decorate-and-backend.md`, which changes the same function.

## Work Not Done (homed elsewhere)

| Item | Home |
|------|------|
| External plugin declaration lifecycle and restart rule | Existing behavior documented by `docs/architecture/plugin/plugin-system.md` and `docs/plugin-development/schema.md` |
| One definer per config node, and the CoS-over-interface defect | `plan/release/fixes/spec-config-yang-one-definer-per-node.md` (lands first) |
| Printing children in D-1 order | `spec-config-yang-definition-order` (landed) |
| The structural checks owed by the loader | `spec-config-yang-loader-structural-checks` (closed in b7e3dc565b) (Q6) |
| Judging `ze:decorate` and `ze:backend` names at the join | `plan/post-release/features/spec-plugin-external-yang-judges-decorate-and-backend.md` |
| Additional RFC coverage beyond the current parser and validator | The existing feature specs, including `plan/post-release/features/spec-config-yang-deviation.md`, `spec-config-yang-if-feature.md`, and `spec-config-yang-type-identityref.md`. Preserve behavior already implemented. |
| Additional leafref behavior beyond current value validation | `plan/post-release/features/spec-config-yang-type-leafref.md`. Preserve current path and configured value validation. |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Files to Modify names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-27 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The scoped test runs of every package and functional suite the change reaches pass, run by the main thread from the owed commands (`ai/rules/commands.md`); the whole-tree check is GitHub CI's `verify` workflow
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` and `.et` tests for end-to-end behavior
- [ ] Interop tests: N-A, no wire change

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/engineering/spec-config-yang-compiled-at-build-time.md` only, in the same `./le commit create` script

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-11-18 |
| Checked at | `8fb9a9295e` (`main`'s tip, the base of branch `worktree-yang-compiled`) |
| Verdict | REWORK |
| Reworked | 2026-11-18: the owner answered OD-1, OD-2, OD-4 and OD-5; OD-3 takes the working order; OD-6 to OD-9 are decided in "Choices of the redesign" and "Package layout"; every count re-measured |

## Implementation Summary

### What Was Implemented

- C1 added typed immutable declarations, exact source provenance and order-aware linking in `c232618b64`. C2 routed runtime schema readers through that representation in `71c8ff62b3`. C3 enabled cold generation and warm build admission, and retired built-in text registration in `beba549f0f`.
- The supported build generates each built-in YANG package once per input set. The cache checks SHA-256 digests of YANG, compiler inputs and generated Go. Its source inventory includes imports and submodules. Test fixtures and ExaBGP migration follow their respective selected module sets.
- External startup and offline declarations still compile their import and include closures, link into the immutable graph and pass checked lowering before publication.

### Bugs Found/Fixed

- Startup initially exceeded both measured budgets. The corrected path avoids copying compiled registry/schema data during config validation. It restores the budgets at the matched Mac comparison in `715b503fec`.
- The editor help test used two definitions of one root. It now uses one owner and an augment. An independent field-allowlist change from the demo session was supplied through the test overlay for the full race run.
- `6c6eb61f45` demonstrated that lowering refusal preserves both published pointers and that a derived external identity becomes valid in the new linked built-in leaf only.
- The closure review identified stale generator provenance and an unchecked built-in participant graft. `da726f503b` runs explicit glue actions through the checkout generator, rejects the old manifest format and shares participant declarations between build and runtime. Its native generator fixture supplies the compiled ABI and still checks exact source paths, bytes and plugin initialization.
- `145712807c` prepares the generated cache before lint planning and includes its bytes in planning and job attachment. The exact lint scope passed on the host and the Linux integration tag. Fixture tests demonstrated cache edits, deletion and symlink refusal, and kept the refusal for unrelated ignored Go.

### Documentation Updates

- The config/YANG door now describes registration from generated declarations. The YANG architecture page preserves the owner's cache decisions and cites the commits that recorded them. The historical handover uses a bare stem and the learned record points to Module Loading.
- `docs/plugin-development/schema.md` records the external plugin comparison from `715b503fec`. The C3 docs show the generated registration and build prerequisites in the YANG architecture, command ownership, running commands and Ubuntu build pages.
- The command index and registration, config-option and plugin patterns now use the compiled registration path. The plugin testing page describes the same compiled built-in schema for both plugin test and daemon selection. The functional-test guide names exact source retention through the generated declarations.
- The lint guide describes the generated cache in both planning and job attachment. `golint.NewRunner` prepares the cache before `go list`, and `LintYANGInputs.CheckSnapshot` compares the first plan's measured file bytes with the verified manifest. The label's input fingerprint reads the same generated file inventory.
- The repository documentation check reported shared BGP help and anchor drift, the rule-map diagnostic, and a stale discovery index. Its source checks did not report a C3 closure anchor. The scoped citation search and exact source comparisons are below.

### Deviations from Plan

- The approved revision keeps generated Go and its manifest in an ignored checkout cache. Builds create it on first use and refresh it when source or generated hashes differ.
- Binary growth exceeded the expected size. The measured 11,369,312-byte change was reported under R-8. Both stage budgets and the median time-to-ready improvement held in the corrected matched run.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | A-5 expected a smaller executable after compiling the declarations | The production executable grew by 11,369,312 bytes | Same-config M4 Max before/after build | Record the change against R-8 and publish it alongside readiness |
| approach | The interim link and validation path cloned compiled schema snapshots | Startup allocation and wall time were dominated by unnecessary copies | Stage bench, inittrace and CPU/heap samples | Keep one immutable snapshot and use the validator's current schema and registry for read-only lookups |
| approach | The door still named embed-based registration after the cache implementation | Generated init registers typed declarations | Read the independently approved departure and current RegisterCompiledModule | Correct Where it sits in the closing commit and persist the actual Module Loading contract |

## Implementation Audit

### Requirements from Task

| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Compile the built-ins during a supported daemon build | Done | `internal/le/yang/glue/compiled.go` deriveCompiled and `internal/le/build/compile/build.go` execute | Validate before publishing cached output and before daemon compilation |
| Link immutable data in the full daemon without starting the text compiler | Done | `internal/component/config/yang/default.go` DefaultLoader and moduleSetLocked | Source retained for schema display and external imports |
| Preserve external plugins, order and references | Done | `internal/component/config/yang/compiler/external.go` CompileExternal and `internal/component/config/yang/join.go` Join | Same checked publish path for live and offline queries |
| Measure the same full daemon and config | Done | `internal/component/plugin/all/schema_build_bench_test.go` BenchmarkSchemaBuildStages and `cmd/ze/hub/main.go` writeReadyFile | Corrected Mac comparison recorded in `715b503fec` |
| Keep compiled output out of Git and verify freshness | Done | `internal/le/yang/glue/cache.go` EnsureCompiled and `internal/le/yang/glue/compiled_manifest.go` CheckDaemonYANGInputs | Native design approval `e850df41b4`. Explicit actions run the checkout generator and admission refuses caches from the old writer |

### Acceptance Criteria

| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | glue.EnsureCompiled and compile.execute | TestGenerateWritesCompiledModuleBesideEachYANG, TestGenerateIsByteStable and TestEnsureCompiledSharesColdGeneration |
| AC-2 | Done | compiler.Loader.resolveRaw and glue.deriveCompiled | TestGenerateRefusesBrokenModule/undeclared_extension |
| AC-3 | Done | compiler.Loader.resolveRaw, emitter and glue.deriveCompiled | TestGenerateRefusesBrokenModule, every listed refusal under the real generator |
| AC-4 | Done | glue.CheckDaemonYANGInputs, glue.runCheckoutGenerator and compile.execute | TestDaemonBuildRefusesStaleCompiledYANG covers cold/warm, import/include and file changes. TestGlueActionsUseCheckoutGenerator and TestEnsureBuildCacheRefusesLegacyProducer cover the explicit writer and old manifest |
| AC-5 | Done | compiler.Emit, yang.Link, yang.Join | TestLinkedEqualsWholeSetResolve passed on all six subsets including the default plus external graft |
| AC-6 | Done | BenchmarkSchemaBuildStages and Go inittrace | 1.172 ms registration plus link, 2.018 µs validator lookup, 2.429 ms config schema lowering |
| AC-7 | Done | cmd/ze dispatchMain and hub.joinDeclaredPlugins | TestStartWithoutExternalPluginsCompilesNothing passed with zero loader creations and compile calls |
| AC-8 | Done | schema CLI cmdShow and Resolved.ModuleSource | cli-schema-show and TestSchemaShowZeBGPContent |
| AC-9 | Done | config.schemaFromResolved and yang.Link | yang-compiled-augmented-leaf passed through ze config validate |
| AC-10 | Done | config.YANGValidator and editor set handler | 133.849 s editor race suite and passing full-tag range-length-pattern-set fixture |
| AC-11 | Done | migration.ParseExaBGPConfig and migration/yang generated getters | Existing migration tests and 247 migrated configs in the full corpus |
| AC-12 | Done | yang.DefaultLoader and compiler.Loader.AddModuleFromText | Source census found the live text loader only in compiler and no tracked embed.go in YANG packages |
| AC-13 | Done | yang.Cursor.DefinitionChildren and config.schemaFromResolved | Schema equivalence, config/editor completion tests and TestLinkImplicitOperationSectionsFollowDefinitionOrder |
| AC-14 | Done | yang.RegisterCompiledModule and fixture helpers | Registration mutation removed. Fixture source uses compiler.Compile, real modules use DefaultLoader |
| AC-15 | Done | compiler.Loader.checkStructure | All four compiler structure-walk tests passed after the comment citation correction |
| AC-16 | Done | compiler.CompileExternal and Loader.checkKnownDependencies | TestJoinDoesNotCheckCompiledInModulesAgain and TestCompileExternalUsesImportAndIncludeClosure |
| AC-17 | Done | pppconfig.loadLCPDefaults | TestLCPDefaultsReadTheProcessModuleSet and TestLCPDefaultsAreTheSharedGroupingDefaults |
| AC-18 | Done | hub.joinDeclaredPlugins and compiler.loadExternalClosure | 20 matched Mac starts per configuration. Median paired increase 67.671 ms. Live config reached the external plugin throughout |
| AC-19 | Done | BenchmarkSchemaBuildStages | Mac comparison records startup stage times and allocations. Raw logs also record compiler sub-stages |
| AC-20 | Done | yang.linkExternalCandidate, compiler.Loader.resolveRaw, glue.compileDaemonModules | External and source-written duplicate augments refuse. TestGenerateRefusesBuiltinParticipantBusCollision proves the build rejects a conflict in BGP and route-server participant grafts |
| AC-21 | Done | yang.Link and ordered graft application | TestLinkOrderIsIndependentOfRegistrationOrder |
| AC-22 | Done | compiler.Emit and linked reference resolution | Seven passing TestCrossModuleLeafrefs controls and live external-yang-leafref-cross-module |
| AC-23 | Done | runtime model and compiler package boundary | TestRuntimeSchemaPackageImportsNoGoyang exercises go list -deps |
| AC-24 | Done | BGP config loader and daemon startup selection | TestCommandLinePluginRootParses and full bgpls-export-lifecycle pass with --plugin ze.bgp-ls-export |
| AC-25 | Done | yang.Link, Join and compiler.CompileExternal | Deviation oracle, outside-closure invalidation, joined identity and participant tests passed. external-yang-participant-bus covers offline declare and live Stage 2 |
| AC-26 | Done | BenchmarkSchemaBuildStages and hub.writeReadyFile | 20 interleaved full daemon starts per build. Schema load/resolve 68.881 ms to 1.172 ms register/link. Lowering 4.066 to 2.429 ms. Ready 169.253 to 139.562 ms. Executable 135,078,162 to 146,447,474 bytes |
| AC-27 | Done | config.CheckYANGSchema, prepareExternalModules and yang.swapModuleSet | TestGenerateRefusesInvalidLoweredSchema and TestJoinedSchemaRefusesInvalidLowering both passed |

### Tests from TDD Plan

| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Generator, cache, and dependency isolation | Done | `internal/le/yang/glue/`, `internal/le/build/compile/daemon_yang_test.go` | Cold and warm build controls, byte stability, broken input and cache changes |
| Equivalence, link order, publication, references and contributions | Done | `internal/le/yang/glue/equivalence_test.go`, `internal/component/config/yang/`, `internal/component/config/yang/compiler/` | Covers six subsets, exact oracles, source and linked-side refusals and late participants |
| Daemon, editor, plug-ins and migration | Done | `cmd/ze/schema_startup_test.go`, `test/editor/`, `test/plugin/`, `test/parse/`, `test/exabgp/` | Real entry points and existing RFC proof bodies |
| Benchmarks | Done | `internal/component/plugin/all/schema_build_bench_test.go` | Registration and validator checks use registered-link and validator subbenchmarks |

### Files from Plan

| File | Status | Notes |
|------|--------|-------|
| Runtime model, schema consumers, and external compiler boundary | Done | The model and compiler are separate. The migrated readers rely on Resolved and the text loader lives under compiler |
| Generated modules, generator, cache admission, and supported build entry points | Changed | Local generated Go and manifest are ignored by owner-approved design. The old tracked per-package Go is removed |
| Durable architecture, tests and operator evidence | Done | Actual test names, locations, benchmark results and departure are recorded above |

### Audit Summary

- **Acceptance criteria:** 27 demonstrated.
- **Partial or skipped requirements:** none.
- **Approved change:** local first-build generated cache instead of tracked generated output.

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Build compiled-in declarations before daemon startup | Build and daemon | TestDaemonBuildRefusesStaleCompiledYANG checks compiler admission and preserved output. TestStartWithoutExternalPluginsCompilesNothing asserts both counters after readiness |
| Preserve external startup, exact constraint enforcement, leafrefs and D-1 order | Functional and unit | External live leafref and participant fixtures, compiler closure and deviation tests, shared lowering refusal, six-subset oracle against whole-set resolution and definition order |
| Verify full-daemon benefit and size | Benchmark | Matched M4 Max full-feature BGP comparison in 715b503fec. Median ready 169.253 to 139.562 ms, binary growth 11,369,312 bytes. The 44% cut-down browser sample was separate |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| No remaining in-scope work | Further RFC behaviors and plugin decorator/backend decisions remain in the explicitly named existing specs under Work Not Done (homed elsewhere) | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/config-yang-compiled-at-build-time-fa2c3a81-8a07-4c39-9832-7480e28ed4a1.md` |
| `./le spec review check` | CLEAN. Native check matched 819 code files in the working checkout. Exact blob and deletion checks covered the remaining prospective tree |
| Rounds | 3 |
| Reviewer lenses used | Product wiring and definition order, external input and immutable publication, cache freshness and build admission, legacy proof coverage, native design departure |

### Findings fixed

| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | BLOCKER | The explicit native action could label an older compiler's output with current compiler hashes | `internal/le/yang/glue/actions.go` runWrite, `compiled.go` deriveCompiled, `cache.go` EnsureBuildCache | Run the checkout generator, require its manifest format and guard old launcher fallbacks on cache commands |
| 2 | BLOCKER | The generator omitted registered participant grafts, so a source collision could pass generation and fail built-in linking | `internal/le/yang/glue/compiled.go` compileDaemonModules and `internal/component/config/yang/default.go` moduleSetLocked | Build and runtime share BGP and route-server declarations and link their targets before lowering |
| 3 | ISSUE | The native generator fixture sent compound action names as one argument and its authored module provided the retired text registration API | `internal/test/fixture/one_off_proof_test.go` TestToolFixturesReachTheirProducer and toolGeneratorSources | Send the actual argv and consume generated module data. Preserve exact source paths and bytes, plugin initialization and the nested declaration scenario |
| 4 | BLOCKER | The lint input guard rejected every Git-ignored input and attachment omitted compiled YANG bytes | `internal/le/job/treehash.go` CheckLintInputs and InputHash, `internal/le/job/inputsnapshot.go` SnapshotInputs | Prepare and validate the cache before planning, then fingerprint its files through admission and planning. Preserve refusal for other ignored files and symlinks |
| 5 | NOTE | Planned test names, archived citations and durable build docs were stale | Closure audit and permanent Module Loading contract | Identify actual carriers and correct documentation on generation and schema selection |

### Run 1

The source review identified two product blockers and one test fixture issue.
The generator's participant case, the launcher fallback cases, and the
fixture's argv and registrar failures were exercised before the final rerun.

### Run 2

The 18 named full-featured checks passed across eight packages, including the
launcher, generator, native fixture, runtime target census, source equivalence,
cache admission and zero-compiler daemon start. Reduced-feature target parity
and the structured generator diagnostic controls passed. The native lint
admission check revealed that ignored generated Go was outside its input
fingerprint.

### Run 3

`TestLintMeasuresIgnoredCompiledYANG` failed on the original attachment and
snapshot code. The corrected tests check exact byte changes, deletion and
symlink refusal, and preserve normal ignored Go refusal and unrelated job
labels. Scoped planner and generator regressions passed. The actual native
lint passed with zero issues in the host and Linux integration passes over
the final build-tooling scope. The earlier wider runtime/config invocation
reported baseline diagnostics outside that narrowed scope.

Final independent review at `145712807c` found 0 BLOCKER and 0 ISSUE in the
closure scope. The record covers 1,011 paths across 22 attributed commits and
the prospective test-only edits. An independent comparison matched 619 Git
blobs, 390 deletions and both candidate files against the native pins.

## Pre-Commit Verification

### Files Exist (ls)

| File | Exists | Evidence |
|------|--------|----------|
| Built-in compiled model, compiler, publisher and generator | Yes | Verified tracked directories `internal/component/config/yang/model/`, `compiler/`, `coreyang/` and `internal/le/yang/glue/gen/` |
| Wired parse, editor and plugin fixtures | Yes | `test/parse/yang-compiled-augmented-leaf.ci`, `test/editor/validation/range-length-pattern-set.et`, `test/plugin/external-yang-leafref-cross-module.ci`, `test/plugin/external-yang-participant-bus.ci` |
| Exact native code-bearing Spec-work population | Yes | Native review artifact records 1,011 paths including 390 deletions, both launchers and the two prospective test-only edits |

### AC Verified (grep/test)

| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | First build and warm reuse | TestGenerateWritesCompiledModuleBesideEachYANG, TestGenerateIsByteStable and TestEnsureCompiledSharesColdGeneration. Producing path: glue.EnsureCompiled and compile.execute. |
| AC-2 | Undeclared extension refused | TestGenerateRefusesBrokenModule/undeclared_extension. Producing path: compiler.Loader.resolveRaw and glue.deriveCompiled. |
| AC-3 | Bad built-in statements refused | TestGenerateRefusesBrokenModule, every listed refusal under the real generator. Producing path: compiler.Loader.resolveRaw, emitter and glue.deriveCompiled. |
| AC-4 | Freshness across checkout changes | TestDaemonBuildRefusesStaleCompiledYANG, TestGlueActionsUseCheckoutGenerator, TestEnsureBuildCacheRefusesLegacyProducer, and both launch fallback regressions passed with current and legacy controls. |
| AC-5 | Linked schema equals source resolution | TestLinkedEqualsWholeSetResolve passed on all six subsets including the default plus external graft. Producing path: compiler.Emit, yang.Link, yang.Join. |
| AC-6 | Mac schema budgets | 1.172 ms registration plus link, 2.018 µs validator lookup, 2.429 ms config schema lowering. Producing path: BenchmarkSchemaBuildStages and Go inittrace. |
| AC-7 | Zero built-in startup compilation | TestStartWithoutExternalPluginsCompilesNothing passed with zero loader creations and compile calls. Producing path: cmd/ze dispatchMain and hub.joinDeclaredPlugins. |
| AC-8 | Exact source display | cli-schema-show and TestSchemaShowZeBGPContent. Producing path: schema CLI cmdShow and Resolved.ModuleSource. |
| AC-9 | Accept an augmented config leaf | yang-compiled-augmented-leaf passed through ze config validate. Producing path: config.schemaFromResolved and yang.Link. |
| AC-10 | Editor validation and race | 133.849 s editor race suite and passing full-tag range-length-pattern-set fixture. Producing path: config.YANGValidator and editor set handler. |
| AC-11 | ExaBGP migration | Existing migration tests and 247 migrated configs in the full corpus. Producing path: migration.ParseExaBGPConfig and migration/yang generated getters. |
| AC-12 | Remove the built-in text consumer | Source census found the live text loader only in compiler and no tracked embed.go in YANG packages. Producing path: yang.DefaultLoader and compiler.Loader.AddModuleFromText. |
| AC-13 | Definition order across readers | Schema equivalence, config/editor completion tests and TestLinkImplicitOperationSectionsFollowDefinitionOrder. Producing path: yang.Cursor.DefinitionChildren and config.schemaFromResolved. |
| AC-14 | No mutation of the compiled-in test registry | Registration mutation removed. Fixture source uses compiler.Compile, real modules use DefaultLoader. Producing path: yang.RegisterCompiledModule and fixture helpers. |
| AC-15 | One structure pass | All four compiler structure-walk tests passed after the comment citation correction. Producing path: compiler.Loader.checkStructure. |
| AC-16 | Limit checks to external declarations | TestJoinDoesNotCheckCompiledInModulesAgain and TestCompileExternalUsesImportAndIncludeClosure. Producing path: compiler.CompileExternal and Loader.checkKnownDependencies. |
| AC-17 | Use shared LCP defaults | TestLCPDefaultsReadTheProcessModuleSet and TestLCPDefaultsAreTheSharedGroupingDefaults. Producing path: pppconfig.loadLCPDefaults. |
| AC-18 | Measure external startup and source closure | 20 matched Mac starts per configuration. Median paired increase 67.671 ms. Live config reached the external plugin throughout. Producing path: hub.joinDeclaredPlugins and compiler.loadExternalClosure. |
| AC-19 | Measure each schema build stage | Mac comparison records startup stage times and allocations. Raw logs also record compiler sub-stages. Producing path: BenchmarkSchemaBuildStages. |
| AC-20 | Duplicate augment refusal | TestJoinNamesTheModuleThatAugmentsADuplicateNode and the generator's source-written duplicate case pass. TestGenerateRefusesBuiltinParticipantBusCollision refused BGP and route-server targets and preserved the previous cache. |
| AC-21 | Registration-independent order | TestLinkOrderIsIndependentOfRegistrationOrder. Producing path: yang.Link and ordered graft application. |
| AC-22 | Cross-module leafrefs and prefix errors | Seven passing TestCrossModuleLeafrefs controls and live external-yang-leafref-cross-module. Producing path: compiler.Emit and linked reference resolution. |
| AC-23 | Runtime package excludes goyang | TestRuntimeSchemaPackageImportsNoGoyang exercises go list -deps. Producing path: runtime model and compiler package boundary. |
| AC-24 | Selected BGP plugin keeps its schema | TestCommandLinePluginRootParses and full bgpls-export-lifecycle pass with --plugin ze.bgp-ls-export. Producing path: BGP config loader and daemon startup selection. |
| AC-25 | Link set-dependent effects | Deviation oracle, outside-closure invalidation, joined identity and participant tests passed. external-yang-participant-bus covers offline declare and live Stage 2. Producing path: yang.Link, Join and compiler.CompileExternal. |
| AC-26 | Matched full-daemon result | 20 interleaved full daemon starts per build. Schema load/resolve 68.881 ms to 1.172 ms register/link. Lowering 4.066 to 2.429 ms. Ready 169.253 to 139.562 ms. Executable 135,078,162 to 146,447,474 bytes. Producing path: BenchmarkSchemaBuildStages and hub.writeReadyFile. |
| AC-27 | Shared checked lowering and atomic publication | TestGenerateRefusesInvalidLoweredSchema and TestJoinedSchemaRefusesInvalidLowering both passed. Producing path: config.CheckYANGSchema, prepareExternalModules and yang.swapModuleSet. |

### Wiring Verified (end-to-end)

| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Built-in package initialization and start | `cmd/ze/schema_startup_test.go` | Child calls dispatchMain with start and waits for readiness before checking the compiler counters |
| ze config validate | `test/parse/yang-compiled-augmented-leaf.ci` | Supplies configured graceful-restart under the owner root and checks the process succeeds |
| Editor set and validate | `test/editor/validation/range-length-pattern-set.et` | Checks the exact range error and valid controls through the full-featured harness |
| External plugin live and declare mode | `test/plugin/external-yang-leafref-cross-module.ci`, `test/plugin/external-yang-participant-bus.ci` | Live plugin receives accepted config and invalid leafref is refused. Participant fixture checks both query-mode and Stage 2 config |
| Supported build runner | `internal/le/build/compile/daemon_yang_test.go` | Calls execute with an injected runner and requires the cache to match before the callback can run |

### Assumptions Resolved

| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | The six-set equivalence, seven leafref cases, deviation, joined identity and participant tests passed. |
| A-2 | confirmed | The generated registration carrier imports the dependency packages. The subset oracle and missing-target guard check the selected graph. |
| A-3 | confirmed | The equivalence oracle compares model facts. The scoped readers and the final config corpus (3,948 Ze and 247 migrated configs) passed. |
| A-4 | confirmed | The shuffled link and independent definition-order oracle reproduce the D-1 order, including augment insertion. |
| A-5 | broken for binary size | The matched binary grew by 11,369,312 bytes (8.42%). R-8 calls for reporting growth above 2 MB. |
| A-6 | confirmed | Package registration and linking including pattern compilation took 1.172 ms together, below the 5 ms budget. |
| A-7 | confirmed | Exact source rendering and the selected import/include fixture passed. ModuleSource exposes original text. |
| A-8 | confirmed for the measured fixture | The Mac startup profile located external compilation below joinDeclaredPlugins. The closure test passes with an unreadable unrelated module. |

### Documentation Verified

| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| External plugin start cost and reference closure | `compiler.CompileExternal`, `hub.joinDeclaredPlugins`, native Mac record | Updated in 715b503fec |
| Source-backed architecture and build instructions | `RegisterCompiledModule`, `EnsureCompiled`, `CheckDaemonYANGInputs`, `schemaFromResolved` | Updated in beba549f0f and this close. The two owner-decision source cells cite c232618b64 and e850df41b4 |
| RFC 7950 and OSPF evidence | `98020c17e5`, corrected scope audit, current native RFC check | No outstanding findings in RFC 7950, RFC 2328 or RFC 5340. Repository-wide check reports existing findings outside those scopes |
| Test fixture and setup instructions | `docs/contributing/running-commands.md`, `docs/guide/ubuntu-build-install.md` | The build commands perform first-build generation and test tools select their compiled fixture schemas |
| Lint prepares and fingerprints its generated compiler inputs | `internal/le/go/lint/verifylint.go` NewRunner and plan, `internal/le/job/lint_yang.go` PrepareLintYANGInputs, LintYANGInputs.CheckSnapshot and inputPathsForLabel | The run guide describes warm and cold checkout behavior, actual artifact bytes, and refusal of other ignored Go |
| No changed CLI, protocol, SDK, config syntax, metrics or runtime dependency surface | C3 readers move to immutable declarations. Existing config, command and Stage 1/2 fixtures verify the same interfaces | Existing guide and inventory contracts remain applicable |

## Core Insight

The component registrations, startup schema and external join can share immutable
declarations. Exact source bytes remain available for display and the subset an
external plugin imports. This keeps the generator independently bootstrappable
and the common startup path free of parsing.
