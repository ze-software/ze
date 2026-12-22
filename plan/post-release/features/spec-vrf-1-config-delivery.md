# Spec: vrf-1-config-delivery -- Network instance schema, validation, phased refusals, and CLI grammar

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | config |
| Priority | P3 |
| Subsystem | config-cli |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`); Phase 1 delivers schema, validation, CLI grammar, and phased refusals so no config is silently accepted. |
| RFC gaps | - |
| Depends | - |
| Phase | 5/5 |
| Handoff | - |
| Updated | 2026-12-22 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Phase 1 child of `plan/post-release/features/spec-vrf-0-umbrella.md`. Delivers the core configuration schema, registry leaf package, `show network instance` CLI grammar, and phased silent-gap refusal for `network { instance <name> { ... } }`. Nested list config delivery to components and list-nested `DataPlaneFeature` / selector verdict walking (including `dataplane_start_exclude.go` wildcard removal paths) move to Phase 4 (`spec-vrf-4-protocols-and-services.md`), where routing protocols first consume nested subtrees:

- **Core YANG schema only (owner scope decision, 2026-12-21):** Define only `container network` containing `list instance` (`key name`; `leaf name`, `leaf table`, `leaf-list interface`). Do not add stub `bgp`, `ospf`, `isis`, `static`, `import`, `route-distinguisher`, or `route-target` nodes in Phase 1; Phases 4, 6, and 8b augment `network/instance` from their own plugins when they land so unsupported sub-blocks are refused automatically at parse time and compile-out build tags (`ze_bgp`, `ze_ospf`, `ze_isis`) are respected. Export reusable `typedef network-instance-name` (carrying `length "1..15"` and `ze:reference "network-instance"`) from `ze-network-instance-conf.yang` so downstream modules `import` it instead of redefining instance-name types; Phases 4, 6, and 8b MUST factor shared protocol subtrees into reusable YANG `grouping`s and `import`/`uses` them when augmenting `network/instance` (matching `internal/plugins/static/yang/ze-static-conf.yang`'s `grouping static-routes` pattern) rather than duplicating YANG in two places.
- **Instance validation:** Instance names must be 1..15 bytes (Linux `IFNAMSIZ-1`), must not be the reserved names `default`, `all`, or `lo` (Linux always has a `lo` netdevice so creating a VRF device named `lo` fails in Phase 3), and must not collide with any configured interface name. Each non-default instance requires a unique manual `table` ID in `iprule.VRFTables` (`1000..1999`). Every `interface` entry is validated via `ze:reference "configured-interface"`, and no interface unit may appear in more than one instance.
- **Phased silent-gap refusal (mandatory):** Refuse any named `network { instance <name> }` block at config validation across all doors (`LoadConfig`, `LoadConfigForStart`, `ze config validate`, SSH editor, API commit, and `ze doctor`) until Phase 3 (`spec-vrf.md`) creates VRF devices and tables. No committed configuration may appear accepted while doing nothing.
- **CLI grammar (owner scope decision, 2026-12-21):** Register `show network instance` (displaying the implicit `default` instance with table ID `254` and state `"active"` — omitting `interfaces` in Phase 1 until Phase 3 tracks live membership — honoring `| limit name` and `| limit table`, with `DefaultSelector: "name"` and typed `KeyValues`). Defer `show network instance <name> <command>`, `clear network instance <name> ...`, and `request network instance <name> ...` dispatch to Phase 4 when per-instance protocols exist.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform-wide contracts, process boundary, compile-out tags, and registration rules
  → Constraint: Every plugin must survive running as a forked subprocess; plain Go calls into another component's memory mutate only the subprocess copy.
  → Constraint: Always-on code must not import a compile-out-gated package; core schema stays free of BGP/OSPF/IS-IS stubs so `ze_bgp`, `ze_ospf`, and `ze_isis` stay intact.
- [ ] `plan/post-release/features/spec-vrf-0-umbrella.md` - shared architecture and Phase 1..9 order
  → Decision: One shared network-instance-aware copy of shared components; Phase 1 owns core schema, validation, `show network instance`, and named-instance refusal; Phase 3 lifts the named-instance refusal; Phase 4 adds nested component delivery, list-nested `DataPlaneFeature`/selector walking (`dataplane_start_exclude.go` wildcard removal paths included), and `show`/`clear`/`request` per-instance dispatch.
- [ ] `docs/architecture/config/yang-config-design.md` - YANG compilation, loading, extension rules, and validation doors
  → Constraint: Every top-level config node has one owning module; later phases extend `network/instance` through `augment` rather than redefining the root.
  → Constraint: Every `ze:validate` and `ze:reference` name declared in compiled YANG must be registered at `init()`, or `ze start` refuses startup under `doctor-build-registration-unheld`.
  → Decision: Owner gate ruling (2026-12-21) -- use YANG `import` + `grouping`/`uses` or `typedef` whenever the same YANG definition is needed in two places; never duplicate YANG blocks.
- [ ] `docs/architecture/config/syntax.md` - YANG list grammar, unknown keys, and value refusals
  → Constraint: Unknown keys and unsupported sub-blocks must fail at parse time with the closest valid key hint rather than being ignored or stubbed.
- [ ] `docs/architecture/cli/command-namespacing.md` - `show network instance` naming and pipe filters
  → Decision: Network instances adopt the instance-first prefix `show network instance` while keeping bare object commands for `default`.
  → Constraint: Filters are declared pipe grammar (`| limit <key> <val>`), never `--flags` in YANG descriptions or commands.
- [ ] `docs/architecture/api/commands.md` - operational command shapes, `DefaultSelector`, typed `KeyValues`, and kebab-case keys
  → Constraint: Every command with `| limit` keys declares one `DefaultSelector` and a value kind for each key; JSON keys and table headers are lowercase kebab-case without display overrides.
- [ ] `docs/architecture/module-tiers.md` - three-tier dependency direction (`core`, `component`, `plugin`) and ownership
  → Constraint: A pure registry/parser leaf with no config lifecycle belongs in `internal/core/`, while the config-driven edge plugin registering YANG and RPCs belongs in `internal/plugins/`.
- [ ] `docs/architecture/core-design.md` - composition roots and component boundaries
  → Constraint: `internal/component/plugin/all` is generated by `./le repo update`; no hand-edited imports in `cmd/ze/`.
- [ ] `docs/architecture/iface/management.md` - `## Facts`, the three Linux facts of the instance rules
  → Constraint: An interface name holds at most 15 bytes, every network namespace has `lo`, and the main route table is 254.

### Patterns and Rules
- [ ] `ai/patterns/config-option.md` - YANG module layout, `ze:reference`, and plural naming convention
  → Constraint: Naming table prescribes plural `leaf-list` / `list` names (flags `leaf-list interface` vs `interfaces` for owner confirmation at the RESEARCH gate).
- [ ] `ai/patterns/cli-command.md` - online display command grammar and RPC naming
  → Constraint: `show network instance` is a display command with no mandatory item selector in YANG, uses `ze-networkinstance:` WireMethod prefix, and narrows via `| limit`.
- [ ] `ai/patterns/plugin.md` - edge plugin layout, `atomic.Pointer[slog.Logger]`, and `testdata/smoke.ci`
  → Constraint: Any new plugin directory requires `register.go`, `testdata/smoke.ci`, `./le repo update`, and a `features/*.md` entry naming it in `Components`.
- [ ] `ai/patterns/registration.md` - `registry.Register`, `yang.RegisterCompiledModule`, `pluginserver.RegisterRPCs`, and doctor check proximity
  → Constraint: Failed `init()` registrations must `panic("BUG: ...")`, never `os.Exit()`.
- [ ] `ai/rules/config.md` - coercion rules and `ze:help` / `description` contract
  → Constraint: Every delivered config value arrives as JSON string and lists/leaf-lists must use `configvalue.ListEntries` / `configvalue.LeafList`; every YANG node requires `ze:help` (<= 96 chars, <= 25 words) plus a differing `description`.
- [ ] `ai/rules/repo-maintenance.md` - canonical discovery sources and generated files
  → Constraint: Update `// Design:` headers, `<!-- source: -->` anchors, READMEs, and `features/*.md`; never edit derived index files by hand.

### RFC Summaries
- [ ] N/A - configuration schema, validation, and CLI infrastructure; no wire protocol behavior changes.

**Key insights:**
- `internal/core/routingtable/` + `internal/plugins/routingtable/` is Ze's exact two-tier blueprint for `network { instance }`: a pure core leaf (`internal/core/networkinstance/`) imported by later phases without cycles, paired with an edge plugin (`internal/plugins/networkinstance/`) owning YANG, `ConfigRoots: ["network"]`, `ze:reference "network-instance"`, and `show network instance`.
- `ze-network-instance-conf.yang` exports `typedef network-instance-name` so consumers `import` it rather than redefining instance-name types, and later phases reuse shared protocol `grouping`s via `import` + `uses` (matching `internal/plugins/static/yang/ze-static-conf.yang`'s `grouping static-routes` pattern).
- `ze:reference "configured-interface"` (`internal/component/iface/interface_reference.go`) already validates declared interfaces and `<entry>.<vlan-id>` units (excluding `loopback`) and provides editor Tab completion; cross-root collision checking (instance name vs configured interface name) uses whole-tree validation.
- `config.RegisterTreeValidator` (`internal/component/config/tree_validators.go`) runs once inside `ValidateCustomSections` across `LoadConfig`, `LoadConfigForStart`, `ze config validate`, SSH editor, API commit, and `ze doctor` (`config-tree`), avoiding duplicate diagnostics that adding the same check to `InProcessConfigVerifier` would emit.
- `ForwardToPlugin` (`internal/component/plugin/server/command.go`) returns `forwardRefusal` ("plugin not running") when no running plugin registered the command. Because `network-instance` auto-loads on `ConfigRoots: ["network"]`, it will not run when no `network { }` block is configured (Phase 1 and single-instance routers). The `ze-networkinstance:show-instance` handler checks `d.Registry().Lookup` to forward when running and otherwise returns the implicit `default` row (`table-id: 254`).
- Every new plugin needs a `features/network-instance.md` declaration in the same commit (`./le commit create` enforces it), and every YANG node needs both `ze:help` and a differing `description`.

## Current Behavior

**Source files read:**
- [ ] `internal/core/iprule/iprule.go` - defines `VRFTables` (`1000..1999`), disjoint from `PolicyRouteAutoTables` (`2000..2999`) and `IPsecSourceGuardTables` (`3000..3999`).
- [ ] `internal/core/routingtable/config.go` - pure core leaf defining `ConfigRoot`, `TableListKey`, `RuleListKey`, and `ParseConfig` using `configvalue.Int`.
- [ ] `internal/plugins/routingtable/register.go` - edge plugin registering `ConfigRoots: ["routing"]`, `InProcessConfigVerifier`, `ze:reference`, `DataPlaneFeatures`, `Commands`, `Pipes`, and `RunEngine`.
- [ ] `internal/plugins/routingtable/cmd_show.go` - `show routing rule` pattern declaring `DefaultSelector`, `KeyValues`, unknown-filter refusals via `opererr`, and `ForwardToPlugin`.
- [ ] `internal/component/iface/interface_reference.go` - `ConfiguredInterfaceReference` (`"configured-interface"`) resolving declared interface lists, veth peer ends, and `<entry>.<vlan-id>` units excluding `loopback`.
- [ ] `internal/component/config/validate_sections.go` - `ValidateCustomSections` runs `validateOriginalTree` first, then `validatedSections`, `mandatoryFailures`, `bgpMandatoryFailures`, and `referenceFailures`; `refuseInvalidCustomSections` wraps failures as `ErrCustomValidation`.
- [ ] `internal/component/config/tree_validators.go` - `RegisterTreeValidator` registers pure whole-tree validators run during `validateOriginalTree` and `validateOriginalTreeAll`.
- [ ] `internal/component/config/loader.go` - `loadConfig` runs `excludeInvalidServiceBlocks` (start mode) or `refuseInvalidCustomSections` (strict mode), then `refuseAbsentOptionalProviders`, then `excludeDataPlaneMismatches` or `refuseDataPlaneMismatches`, then `RefuseRedistributeRules`.
- [ ] `internal/component/config/cli/cmd_validate.go` - `runValidationUnansweredWithContext` runs `config.ValidateCustomSections` and then `config.VerifyPluginConfig`.
- [ ] `internal/component/config/plugin_verify.go` - `verifyTree` runs `VerifyPluginConfigMapTransition` (which calls `InProcessConfigVerifier` and `RunCandidateVerifiers`), `refuseUnresolvableDependencies`, and `refuseDataPlaneMismatches`.
- [ ] `internal/component/config/claims/claims.go` - audits that every writable YANG config subtree is claimed by a plugin `ConfigRoots`, hub handler, or `allowlist.json` entry.
- [ ] `internal/component/plugin/server/command.go` - `Dispatcher.ForwardToPlugin` returns `forwardRefusal` if `d.registry.Lookup(command)` is nil; `d.Registry().Lookup` exposes running-plugin command presence.
- [ ] `internal/component/config/doctor.go` and `internal/component/config/validate_semantic.go` - `config-semantics` doctor check runs `ValidateSemantics` (which invokes `VerifyPluginConfig`).
- [ ] `cmd/ze/hub/api.go` - `configValidationHookWithStore` calls `ValidateContentWithContext` followed by `VerifyPluginConfigContentTransition`.
- [ ] `internal/plugins/container/yang/ze-container-cmd.yang` - declares `container network` nested under `show container` only, with no top-level `container network` or `show network`.
- [ ] `internal/component/policy/yang/ze-policy-conf.yang` and `internal/plugins/policyroute/yang/ze-policyroute-conf.yang` - existing precedent using singular `leaf-list interface`.

**Behavior to preserve:**
- Zero top-level `container network` exists in any YANG module today; `internal/plugins/container/yang/ze-container-cmd.yang` holds `show container network`, so `show network instance` does not collide with it.
- Existing `internal/component/policy/yang/ze-policy-conf.yang` and `internal/plugins/policyroute/yang/ze-policyroute-conf.yang` keep their `leaf-list interface` declarations unchanged.
- Routers with no `network { }` block continue running unchanged with zero extra plugins auto-loaded.

**Behavior to change:**
- Add top-level `network { instance <name> { table <id>; interface [ ... ]; } }` schema and validation, refusing any named instance until Phase 3 lifts the refusal.
- Add `show network instance` operational command answering the implicit `default` instance even when no `network { }` block is configured.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Reserved VRF table range | `internal/core/iprule/iprule.go` (`VRFTables`) | Reserves `1000..1999`, disjoint from `PolicyRouteAutoTables` and `IPsecSourceGuardTables` | Extends: reuses `VRFTables.Contains` for `network { instance }` `table` validation |
| Core leaf + edge plugin split | `internal/core/routingtable/` + `internal/plugins/routingtable/` | Separates pure config/registry leaf from YANG, `ConfigRoots`, `ze:reference`, and `show` command plugin | Extends: mirrors this exact two-tier layout for `internal/core/networkinstance/` and `internal/plugins/networkinstance/` |
| Configured interface reference | `internal/component/iface/interface_reference.go` (`ConfiguredInterfaceReference`) | Validates declared interface names, veth peers, and `<entry>.<vlan-id>` units excluding `loopback`, and drives Tab completion | Extends: reuses `ze:reference "configured-interface"` on `leaf-list interface` with zero custom interface-existence code |
| Whole-tree config validation | `internal/component/config/tree_validators.go` (`RegisterTreeValidator`) and `internal/component/config/validate_sections.go` (`ValidateCustomSections`) | Runs pure whole-tree validators once across `LoadConfig`, `LoadConfigForStart`, `ze config validate`, SSH editor, and API commit | Extends: registers instance validation and Phase 1 named-instance refusal once via `RegisterTreeValidator` (no duplicate `InProcessConfigVerifier` copy) |
| Config-tree claim audit | `internal/component/config/claims/claims.go` | Requires every writable YANG root to be claimed by plugin `ConfigRoots`, hub handler, or `allowlist.json` | Does not apply: claiming `ConfigRoots: ["network"]` on the `network-instance` plugin satisfies the audit automatically with no `allowlist.json` entry |
| Candidate verifier hook | `internal/component/config/plugin_verify.go` (`RegisterCandidateVerifier`, `VerifyPluginConfigMapTransition`) | Runs whole-tree `(previous, candidate)` checks in `VerifyPluginConfig` and daemon `reloadConfig` | Does not apply: `RegisterTreeValidator` already runs on `LoadConfig`, `LoadConfigForStart`, `ze config validate`, editor, and API commit; noted in Assumptions `A-2` for direct `VerifyPluginConfig`-only callers |
| Plugin command forwarding | `internal/component/plugin/server/command.go` (`Dispatcher.ForwardToPlugin`, `Dispatcher.Registry`) | Routes builtin RPCs to running plugins and returns `forwardRefusal` when absent | Extends: forwards `ze-networkinstance:show-instance` when `d.Registry().Lookup` finds the plugin running, otherwise returns the implicit `default` row |
| YANG grouping + import + augment | `internal/plugins/static/yang/ze-static-conf.yang` (`grouping static-routes`) | Defines reusable YANG structure once and attaches it in a second location via `import` + `uses` + `augment` | Extends: exports `typedef network-instance-name` for `import`, and requires Phases 4, 6, and 8b to reuse shared `grouping`s via `import` + `uses` rather than duplicating YANG |
| Diagnostic code registry | `internal/core/diagnostic/registry.go` (`Register`, `Lookup`) | Holds each diagnostic code with its explanation, which `ze show diagnostic <code>` prints. The package that owns a code registers it from `init()` | Extends: `internal/plugins/networkinstance/register.go` registers `config-network-instance`, and no central list of codes changes |
| Validation error with a code | `internal/component/config/lg_transport.go` (`config.CodedError`), read by `runValidationUnansweredWithContext` in `internal/component/config/cli/cmd_validate.go` | Carries a diagnostic code from a tree validator to the finding. An error with no code is reported as `config-validator-unavailable`, a check that could not run | Extends: `refusedInstance` puts `config-network-instance` on each refusal of the instance validator, with no change to the type or its reader |
| Unknown-keyword hint of the parser | `internal/component/config/retired.go` (`UnknownKeywordHint`) | Adds to the refusal of an unknown keyword what replaced it, or the closest valid key | Extends: when no key is close, `validKeysHint` lists the keys the block accepts, at most 20, without the hidden ones. AC-3 needs it, and it applies to every block |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | `internal/component/config` (system door) | "Every plugin, ours included, runs either internal" | agrees | `network-instance` uses `sdk.ConfigTx` and `RegisterRPCs` / `ForwardToPlugin`, working identically in-process and forked |
| `ai/doors/system.md` | The core knows nothing, and everything registers | `internal/core/networkinstance`, `internal/plugins/networkinstance` | "A compile tag is a boundary, and code MUST NOT reach across it." | agrees | Core `network/instance` schema carries zero BGP/OSPF/IS-IS stubs; Phases 4/6/8b augment from their own plugins |
| `docs/architecture/cli/command-namespacing.md` | Why the shipped CLI isn't `router`-rooted, and what VRF changes | `spec-vrf-0-umbrella.md` | "does adopt the instance-first form" | agrees | Phase 1 registers `show network instance` and defers `clear`/`request network instance` to Phase 4 |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/core/networkinstance` | "The token-position rule for operational commands stays unchanged." | agrees | `show network instance` names the subject and has no child command, so a word after it is only ever the value of its default key, `name`, and never a subcommand; no BGP command changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/core/networkinstance` | "exporter configuration paths are `bgp epe` and `bgp ls-export`" | agrees | The configuration nests as `network { instance <name> }`, with no hyphenated top-level sibling of `network`; no `bgp` path changes |
| `docs/architecture/module-tiers.md` | The three tiers | `internal/core/networkinstance` | "Invert upward dependencies through core-leaf registries" | agrees | Pure `internal/core/networkinstance` leaf sits below `internal/plugins/networkinstance`, matching `routingtable` |
| `standards/rfc/short/rfc7950.md` | Compliance Checklist | `internal/component/config` | "[RFC7950-7.6.5-3] [MUST] Otherwise, the leaf MUST exist if the ancestor node exists in the data tree. (§7.6.5)" | agrees | `leaf table` under `list instance` is marked `mandatory true`, so every configured instance entry requires a table ID |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "we should use/store the hash" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A fresh download generates the" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The interactive CLI and config" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The settings a client gives" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "BGP BFD leaves (`strict`, `hold-down`," | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "BFD client grammar across BGP," | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A session editor (SSH, attached" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The adoption offer is by" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Adopting requires the `config set`" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Only the sessions of the" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The config editor's session verbs" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The allow and deny source" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "WireGuard, whose socket the kernel" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "`policy { address-group <name> }`" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Refuse the commit: a deny," | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "One keyword, `none`, may stand" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A deny, drop or reject" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The row above that begins" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Every named definition a config" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group names each" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A list may name a" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Keep `address-group` with `cidr`, `port-group`" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A nonempty group with no" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The longest matching prefix wins" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Equal-length matches on both service" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A management access change that" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Protect the entire `policy` root" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Investigate chained set lookups and" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group has at" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group `url` accepts" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Use the group-level `invert yes`" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "`invert yes` applies to `cidr`," | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The 2026-12-12 row above is" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "beside `address-group`, `port-group`, `interface-group`" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Add `external` as a 6th" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The two 2026-12-18 rows above" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "When the same YANG structure" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; exports `typedef network-instance-name` for reuse via `import` and leaves protocol blocks to future `augment`s using `grouping`/`uses`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Use `tcp-mss` for the fixed MSS" | agrees | Phase 1 obeys all YANG schema, compilation, extension, and validation rules; adds no firewall, policy-routing, IS-IS, or OSPF leaf names. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/config` | "With no daemon running, a" | agrees | Phase 1 adds no new external query-mode behavior; `network-instance` registers through standard `registry.Register` and `sdk.ConfigTx`. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "The short form at the" | agrees | Phase 1 uses standard YANG hierarchical/set block parsing and unknown-field refusals; adds no new shorthand, inactive-duplicate rule, or retired-syntax alias. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A list the printer groups" | agrees | Phase 1 uses standard YANG hierarchical/set block parsing and unknown-field refusals; adds no new shorthand, inactive-duplicate rule, or retired-syntax alias. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A validation hint whose line" | agrees | Phase 1 uses standard YANG hierarchical/set block parsing and unknown-field refusals; adds no new shorthand, inactive-duplicate rule, or retired-syntax alias. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A deactivated list entry never" | agrees | Phase 1 uses standard YANG hierarchical/set block parsing and unknown-field refusals; adds no new shorthand, inactive-duplicate rule, or retired-syntax alias. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "`ze config edit -f` refuses" | agrees | Phase 1 uses standard YANG hierarchical/set block parsing and unknown-field refusals; adds no new shorthand, inactive-duplicate rule, or retired-syntax alias. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "`connection md5` of a BGP" | agrees | Phase 1 uses standard YANG hierarchical/set block parsing and unknown-field refusals; adds no new shorthand, inactive-duplicate rule, or retired-syntax alias. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Start interfaces first, then configured" | agrees | Phase 1 leaves boot/apply ordering (interfaces, SSH, routing by distance) unchanged. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Start eligible routing protocols in" | agrees | Phase 1 leaves boot/apply ordering (interfaces, SSH, routing by distance) unchanged. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Start configured SSH without waiting" | agrees | Phase 1 leaves boot/apply ordering (interfaces, SSH, routing by distance) unchanged. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Stagger eligible routing protocol starts" | agrees | Phase 1 leaves boot/apply ordering (interfaces, SSH, routing by distance) unchanged. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "The three ordering decisions of" | agrees | Phase 1 leaves boot/apply ordering (interfaces, SSH, routing by distance) unchanged. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Order BGP in the routing" | agrees | Phase 1 leaves boot/apply ordering (interfaces, SSH, routing by distance) unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "The pipe wins: a command" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "of the command before it." | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "When BGP graceful restart is" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "a record holding scalar keys beside a nested list" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "continues to confine `show bgp`" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Interface admin state (`up`/`down`), MTU," | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "change the machine's state directly, in place of the Unix commands" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Each operational subject owns one" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "are standard pipe commands across subjects" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "fits the terminal horizontally" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Identity-keyed maps no longer exist" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "`peer` vs `address` field names" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Uniform route payload shape and" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "declares one default selector: one of its" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "When the one word typed" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "A word left over after" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Every command declares, for each" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "has the BGP address family as its type" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Before the first release Ze" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "A command may not register" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "A configured object whose name" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "The one word typed after" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "is pre-processing: it narrows the command's own data" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "The BGP peers are their" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "`show bgp peer` answers the" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "answers the BGP summary as the summary command" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "damped always 0 because Ze does no route flap damping" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "names the configured peer in `name`, not `peer`" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Every operational JSON key and" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "On `show bgp peer`, the" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Thomas said (voice-transcribed) “we also" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "selects peers in remote AS 65001" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "On `show bgp peer`, `name`" | agrees | `show network instance` is a display command with lowercase kebab-case JSON keys, list-of-rows output, `DefaultSelector: "name"`, typed `KeyValues`, and `\| limit` pre-filtering; adds no BGP/interface mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "A named commit holds announcements through its own action" | agrees | Phase 1 adds one display command, `show network instance`, and no commit or announce action, so `request commit announce` and `send bgp` stay as that decision leaves them. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "No default: refuse to start" | agrees | Phase 1 does not touch looking-glass auth, web login, or secret mode. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Login form + session cookie" | agrees | Phase 1 does not touch looking-glass auth, web login, or secret mode. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Gate the JSON API under" | agrees | Phase 1 does not touch looking-glass auth, web login, or secret mode. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Enforce each authenticated user's RBAC" | agrees | Phase 1 does not touch looking-glass auth, web login, or secret mode. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "A browser that presents no" | agrees | Phase 1 does not touch looking-glass auth, web login, or secret mode. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The shared-secret authentication mode, and" | agrees | Phase 1 does not touch looking-glass auth, web login, or secret mode. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The looking glass is a" | agrees | Phase 1 does not touch looking-glass auth, web login, or secret mode. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The RFC 8522 API follows" | agrees | Phase 1 does not touch looking-glass auth, web login, or secret mode. |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Configuration restore uses the active" | agrees | Phase 1 persists no runtime state, backup records, or graceful-restart markers. |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "During a live configuration restore," | agrees | Phase 1 persists no runtime state, backup records, or graceful-restart markers. |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Keep the BGP graceful-restart marker" | agrees | Phase 1 persists no runtime state, backup records, or graceful-restart markers. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "A commit fails when it" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "A configuration that holds such" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "The VPP firewall verifier, not" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Every data-plane selector names the" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "BGP egress next-hop rewriting belongs" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Egress export chains configure next-hop" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged`" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Within an export chain, explicit" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Auto-appended trailing `next-hop:auto` applies only" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Every automatic filter-chain member Ze" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Ze always starts. The configuration" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "The rule of 2026-11-23 above," | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "The two rows of 2026-11-26" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Each plugin registers its own" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "When a plugin whose `mandatory`" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Keep existing plugin failure handling." | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "The two reactor commands that" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "An incomplete BGP peer definition," | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "An accepted configuration commit retries" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "A firewall term's `source-address` and" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Table-0 MPLS ingress pushes flow" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Ze provides the built-in `admin`" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "A BGP prefix-list entry may" | agrees | Phase 1 does not modify data-plane verdict or start-time exclusion (deferred to Phase 4 when nested protocol subtrees land); Phase 1 leaves BGP/MPLS/policy/plugin failure rules untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "modifies an existing config line (such as inserting automatic members" | agrees | Phase 1 changes no bus filter, gNMI TLS, direct-rail, or API session delta-commit behavior. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Everything on the bus is" | agrees | Phase 1 changes no bus filter, gNMI TLS, direct-rail, or API session delta-commit behavior. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "A `send > to` list" | agrees | Phase 1 changes no bus filter, gNMI TLS, direct-rail, or API session delta-commit behavior. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "A `receive > from` list" | agrees | Phase 1 changes no bus filter, gNMI TLS, direct-rail, or API session delta-commit behavior. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "A send and a receive" | agrees | Phase 1 changes no bus filter, gNMI TLS, direct-rail, or API session delta-commit behavior. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "What is written on the" | agrees | Phase 1 changes no bus filter, gNMI TLS, direct-rail, or API session delta-commit behavior. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "The bus does not arbitrate" | agrees | Phase 1 changes no bus filter, gNMI TLS, direct-rail, or API session delta-commit behavior. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "One display shows every registered" | agrees | Phase 1 changes no bus filter, gNMI TLS, direct-rail, or API session delta-commit behavior. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Keep allowing plaintext gNMI on" | agrees | Phase 1 changes no bus filter, gNMI TLS, direct-rail, or API session delta-commit behavior. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Route distribution that is not" | agrees | Phase 1 changes no bus filter, gNMI TLS, direct-rail, or API session delta-commit behavior. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "An origin NLRI that carries" | agrees | Phase 1 changes no bus filter, gNMI TLS, direct-rail, or API session delta-commit behavior. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "The dissemination role graph is" | agrees | Phase 1 changes no bus filter, gNMI TLS, direct-rail, or API session delta-commit behavior. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "An API config session (REST," | agrees | Phase 1 changes no bus filter, gNMI TLS, direct-rail, or API session delta-commit behavior. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "REST, gRPC and gNMI give no access" | agrees | Phase 1 adds no listener and no way to log in. REST and gRPC reach `show network instance` through the same command registry and the same login as every other command. |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `internal/component/config` | "The IPsec engine (the `ike`" | agrees | Phase 1 does not touch the `ike` plugin or IPsec execution mode. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config` | "Every engine operation names the" | agrees | Phase 1 uses existing `sdk.ConfigTx` and `RegisterRPCs` without altering engine operation declarations, event delivery, or optional-plugin boot policy. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config` | "Engine-to-plugin event delivery never drops" | agrees | Phase 1 uses existing `sdk.ConfigTx` and `RegisterRPCs` without altering engine operation declarations, event delivery, or optional-plugin boot policy. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config` | "At boot, a plugin that" | agrees | Phase 1 uses existing `sdk.ConfigTx` and `RegisterRPCs` without altering engine operation declarations, event delivery, or optional-plugin boot policy. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config` | "Narrow exception to the 2026-11-23" | agrees | Phase 1 uses existing `sdk.ConfigTx` and `RegisterRPCs` without altering engine operation declarations, event delivery, or optional-plugin boot policy. |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/config` | "A reload that changes the" | agrees | Phase 1 does not touch Fleet managed listeners or device web config. |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/config` | "Thomas chose “Allow first provisioning" | agrees | Phase 1 does not touch Fleet managed listeners or device web config. |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/component/config` | "key that declares a value check completes its value from that declaration" | agrees | `show network instance` declares typed `KeyValues` for `\| limit name` and `\| limit table` so Tab completion derives from the command declaration. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config` | "Each Docker interop suite and" | agrees | Phase 1 is `Scope: config` with no interop scenarios or wire protocol changes. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config` | "End the historical 4.2 api-flow" | agrees | Phase 1 is `Scope: config` with no interop scenarios or wire protocol changes. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config` | "Repair the scoped VPN helper" | agrees | Phase 1 is `Scope: config` with no interop scenarios or wire protocol changes. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/component/config` | "`ze_exabgp` is a dependent gate" | agrees | `network-instance` is core config infrastructure (parallel to `routingtable`, not in `feature-gates.txt`) and adds no stub protocol nodes so `ze_bgp`/`ze_ospf`/`ze_isis` stay intact. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/component/config` | "Every shipped optional feature is" | agrees | `network-instance` is core config infrastructure (parallel to `routingtable`, not in `feature-gates.txt`) and adds no stub protocol nodes so `ze_bgp`/`ze_ospf`/`ze_isis` stay intact. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "The looking glass may serve" | agrees | Phase 1 does not touch TLS listeners or looking-glass certificates. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "The web and looking glass" | agrees | Phase 1 does not touch TLS listeners or looking-glass certificates. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "A certificate that cannot be" | agrees | Phase 1 does not touch TLS listeners or looking-glass certificates. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "In `open` mode the RFC" | agrees | Phase 1 does not touch TLS listeners or looking-glass certificates. |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/config` | "The BGP RIB resolves next" | agrees | Phase 1 does not modify BGP connected next-hop resolution. |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/component/config` | "For a declared device that" | agrees | Phase 1 does not touch Fleet offline timers or alarms. |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/component/config` | "Replace `firewall domain-group` with an" | agrees | Phase 1 does not touch `policy address-group` or address-group history storage. |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/component/config` | "Move the bounded change log" | agrees | Phase 1 does not touch `policy address-group` or address-group history storage. |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/component/config` | "RIB code the reactor code" | agrees | Phase 1 does not modify `locrib` or `sysrib` (deferred to Phase 2 `spec-vrf-2-route-tables.md`). |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` | "A Ze release is named" | agrees | Phase 1 does not change release naming or build numbering. |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` | "R in YY.WW.DR is the" | agrees | Phase 1 does not change release naming or build numbering. |
| `docs/features/dns-resolver.md` | Design decisions | `internal/component/config` | "Ze itself never reads or" | agrees | Phase 1 does not touch DNS resolver or `resolv.conf` handling. |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/config` | "Ze itself never reads or" | agrees | Phase 1 does not touch DNS resolver or `resolv.conf` handling. |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/component/config` | "The automatic update is for" | agrees | Phase 1 does not touch appliance or automatic update behavior. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin/all` | "An install of Ze that" | agrees | Phase 1 does not change install layout, launcher scripts, versioning, or systemd units. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin/all` | "The launcher runs the latest" | agrees | Phase 1 does not change install layout, launcher scripts, versioning, or systemd units. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin/all` | "The systemd unit that ze" | agrees | Phase 1 does not change install layout, launcher scripts, versioning, or systemd units. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin/all` | "Old versions are kept: installing" | agrees | Phase 1 does not change install layout, launcher scripts, versioning, or systemd units. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin/all` | "The version commands take the" | agrees | Phase 1 does not change install layout, launcher scripts, versioning, or systemd units. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin/all` | "There is no install.sh. The" | agrees | Phase 1 does not change install layout, launcher scripts, versioning, or systemd units. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin/all` | "Ze does not require root" | agrees | Phase 1 does not change install layout, launcher scripts, versioning, or systemd units. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin/all` | "A first-release version directory holds" | agrees | Phase 1 does not change install layout, launcher scripts, versioning, or systemd units. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin/all` | "On vendor Linux kernels, the" | agrees | Phase 1 does not change install layout, launcher scripts, versioning, or systemd units. |
| `docs/architecture/aaa-tacacs.md` | Design decisions | `internal/component/config` | "A RADIUS or TACACS+ server that stops" | agrees | Phase 1 does not touch login, RADIUS or TACACS+. |

## Data Flow

### Entry Point
- Configuration enters as hierarchical or `set` text through `LoadConfig`, `LoadConfigForStart`, `ReadConfig`, `ze config validate`, the SSH editor, or the API config validation hook (`cmd/ze/hub/api.go`).
- Operational CLI/API queries enter as `show network instance` (with optional `| limit name <name>` or `| limit table <id>`), routed to builtin RPC `ze-networkinstance:show-instance`.

### Transformation Path
1. **Parse and schema check:** YANG schema (`ze-network-instance-conf.yang`) parses `container network` -> `list instance` (`key name`; `leaf name`, `leaf table`, `leaf-list interface`). Any premature sub-block (`bgp`, `ospf`, `isis`, `static`, `import`, `route-distinguisher`, `route-target`) is refused at parse time as an unknown field.
2. **Whole-tree and reference validation:** `ValidateCustomSections` invokes the registered `network-instance` tree validator (name bounds, reserved names `default`/`all`/`lo`, interface name collision, `table` range `1000..1999`, duplicate `table`, duplicate interface unit across instances, and Phase 1 refusal of any named instance) alongside `ze:reference "configured-interface"` validation and `validatedSections` checks.
3. **Operational query:** `ze-networkinstance:show-instance` inspects `d.Registry().Lookup("show network instance")`. When the plugin is running, it calls `d.ForwardToPlugin`; when absent (single-instance routers with no `network { }` block), it answers the implicit `default` row (`name: "default"`, `table-id: 254`, `state: "active"` — omitting `interfaces` in Phase 1 until Phase 3 tracks live membership) honoring `| limit name` and `| limit table` with the same unknown-filter refusals.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config parser ↔ Validator | Parsed `*config.Tree` passed to `ValidateCustomSections` and registered `TreeValidator` | `TestNetworkInstanceTreeValidatorWiring` loads through `LoadConfig`, `LoadConfigForStart` and `ReadConfig`. Its package passed on 2026-12-22 |
| Config ↔ Interface reference | `ze:reference "configured-interface"` over lowered `ToPluginMap()` | `TestNetworkInstanceReferenceSource` judges a parsed tree. Its package passed on 2026-12-22 |
| Daemon dispatcher ↔ `network-instance` plugin | Builtin RPC `ze-networkinstance:show-instance` via `ForwardToPlugin` when plugin runs; implicit `default` fallback when unloaded | `network-instance-reload` and `ni-show-default` passed on a live daemon on 2026-12-22. Their runs under load are older (Functional Tests) |

### Changed-Wire Census

No existing wire protocol, IPC message, or config file format is modified. One new internal operational RPC (`ze-networkinstance:show-instance`) is introduced for `show network instance`, and one new top-level YANG config root (`container network`) is introduced with no prior readers or writers.

**Search evidence:** Searched `internal/plugins/`, `internal/component/plugin/server/`, and `internal/component/config/` with `grep -rn "show network\|container network"` (positive control: matched `internal/plugins/container/yang/ze-container-cmd.yang` `container network` nested under `show container` and `internal/component/config/backend_gate.go` comments on container networks), `grep -rn '^\s*container network\b' internal/ --include='*.yang'` (returned only the nested `container network` under `show container` in `internal/plugins/container/yang/ze-container-cmd.yang`), and `grep -rn 'leaf-list interface\b' internal/ --include='*.yang'` (positive control: matched `internal/component/policy/yang/ze-policy-conf.yang` and `internal/plugins/policyroute/yang/ze-policyroute-conf.yang`). No existing Go, shell, Python, or external reader consumes `show network instance` or top-level `network`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `ze-networkinstance:show-instance` (new RPC) | writer | `internal/plugins/networkinstance/` (`handleCommand` and fallback RPC handler, to be created) | New RPC; grep found no prior `show network` command | Add new RPC with kebab-case JSON rows and `DefaultSelector: "name"` |
| `ze-networkinstance:show-instance` (new RPC) | reader | CLI, SSH, REST, gRPC, MCP via generic command dispatcher (`internal/component/plugin/server/command.go`) | Derived automatically from YANG `ze:command` and `CommandDecl` | No interface-package edits needed |

### Integration Points
- `internal/core/iprule/iprule.go` (`VRFTables.Contains`) - validates manual `table` IDs (`1000..1999`).
- `internal/component/iface/interface_reference.go` (`ConfiguredInterfaceReference`) - `ze:reference "configured-interface"` on `leaf-list interface`.
- `internal/component/config/tree_validators.go` (`RegisterTreeValidator`) - single whole-tree validation registration executed by `ValidateCustomSections` across `LoadConfig`, `LoadConfigForStart`, `ReadConfig`/`ze doctor`, `ze config validate`, SSH editor, and API commit.
- `internal/component/config/validate_sections.go` (`validatedSections`) - includes `"network"` so YANG constraints run across the section.
- `internal/component/plugin/server/command.go` (`Dispatcher.Registry`, `Dispatcher.ForwardToPlugin`) - forwards `ze-networkinstance:show-instance` when running, otherwise answers the implicit `default` row.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Config enters through `ValidateCustomSections` (`RegisterTreeValidator` + `validatedSections` + `ze:reference`); CLI enters through the generic daemon dispatcher (`ze-networkinstance:show-instance`) |
| No unintended coupling (components stay isolated) | Yes | `internal/core/networkinstance` imports only stdlib and core leaves (`iprule`, `configvalue`, `opererr`); `internal/plugins/networkinstance` is an edge plugin with zero reverse importers; no component imports `networkinstance` plugin code |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `iprule.VRFTables`, `ze:reference "configured-interface"`, `RegisterTreeValidator`, `ForwardToPlugin`, and the `routingtable` two-tier layout; shared `handleShowNetworkInstance` serves both plugin and unloaded fallback |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Cold config validation and operational `show` paths only; zero packet-forwarding or BGP UPDATE hot-path code or allocations |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | Plugin registers via `registry.Register`, YANG via `yang.RegisterCompiledModule`, reference source via `yang.RegisterReferenceSource`, validator via `config.RegisterTreeValidator`, RPC via `pluginserver.RegisterRPCs`, and pipes via `commandDecls`/`pipeDecls`; `./le repo update` generates `internal/component/plugin/all` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched `internal/component/plugin/server/`, `internal/component/config/`, and `internal/plugins/` for `show network`, `container network`, and `network-instance`; `internal/component/config/claims` derives claims from `ConfigRoots: ["network"]` with zero `allowlist.json` entry; only `validatedSections` in `internal/component/config/validate_sections.go` gains `"network"` (its explicit policy list of measured config sections) |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Keeping singular `list instance` and `leaf-list interface` matches `spec-vrf-0-umbrella.md` and existing Ze YANG modules (`internal/component/policy/yang/ze-policy-conf.yang`, `internal/plugins/policyroute/yang/ze-policyroute-conf.yang`) even though `ai/patterns/config-option.md` prescribes plural names for `list` and `leaf-list` | `grep -rn 'leaf-list interface\b' internal/ --include='*.yang'` matched both files; umbrella defines `network { instance <name> { table <id>; interface [ ... ]; } }` | Operator-facing config syntax changes before implementation if owner prefers `leaf-list interfaces` | Thomas confirmed singular `leaf-list interface` at RESEARCH gate (2026-12-21) | confirmed |
| A-2 | Registering validation and Phase 1 named-instance refusal via `config.RegisterTreeValidator` covers `LoadConfig`, `LoadConfigForStart`, `ReadConfig`/`ze doctor`, `ze config validate`, SSH editor, and API commit without double-reporting | `internal/component/config/validate_sections.go` (`ValidateCustomSections`), `internal/component/config/loader.go` (`loadConfig`), `internal/component/config/cli/cmd_validate.go` (`runValidationUnansweredWithContext`), `cmd/ze/hub/api.go` (`configValidationHookWithStore`), `internal/component/doctor/doctor.go` (`config.ReadConfig`) | A direct `VerifyPluginConfig`-only caller would not run `ValidateCustomSections` | Verified `internal/component/doctor/doctor.go` calls `config.ReadConfig`; Thomas confirmed Option 1 at DESIGN gate (2026-12-21) | confirmed |
| A-3 | Returning the implicit `default` row directly from the `ze-networkinstance:show-instance` builtin RPC handler when `d.Registry().Lookup` is nil answers single-instance routers identically to when the plugin is loaded with no named instances | `internal/component/plugin/server/command.go` (`ForwardToPlugin` returns `forwardRefusal` when absent) and auto-load on `ConfigRoots: ["network"]` | Single-instance routers would fail `show network instance` with "plugin not running" or answer differently between unloaded and loaded states | `TestShowNetworkInstanceLimitWithoutPlugin` compares the two answers of one typed line; `test/reload/network-instance-reload.ci` reads the same row with the plugin stopped, running, and stopped again | confirmed |
| A-4 | `ze:reference "configured-interface"` covers all valid non-loopback interfaces, veth peer ends, and `<entry>.<vlan-id>` units without custom interface lookup logic | `internal/component/iface/interface_reference.go` (`configuredInterfaceNames`) | Any interface kind missing from `configuredInterfaceNames` (e.g., future `cross-connect` ports in Phase 3) would be wrongly rejected | `TestNetworkInstanceReferenceSource` accepts an entry, a veth peer and a VLAN unit; `TestInterfaceKindsMatchConfiguredInterfaceSource` covers every list under `interface` in the schema, and a kind another module adds. `configuredInterfaceKinds` reads the kinds from the schema, so `cross-connect` needs no code here | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Phase 1 generic refusal masks specific AC-1 validation errors | Invalid instance config returns "not supported in this version of Ze" instead of naming the bad name/table/unit | Run all AC-1 checks (`ValidateName`, `ValidateTableID`, duplicate table/unit, interface collision) before returning the Phase 1 refusal |
| R-2 | `LoadConfigForStart` silently drops `network` instead of refusing | Daemon starts cleanly ignoring a configured named network instance | Register unscoped `config.RegisterTreeValidator` (never `RegisterScopedTreeValidator`) so start mode refuses identically to strict mode |
| R-3 | `show network instance` fails with "plugin not running" on single-instance routers | `test/plugin/ni-show-default.ci` returns `forwardRefusal` on a bare daemon | Check `d.Registry().Lookup` in the builtin RPC handler and fall back to shared `handleShowNetworkInstance` over a `default`-only registry |
| R-4 | Cross-root interface collision check diverges from `configured-interface` reference names | Instance named identically to a VLAN unit or veth peer passes validation | Extract declared interface names using the same rules as `configuredInterfaceNames` (list entries, veth peer ends, and `<entry>.<vlan-id>` units) and test all three |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Config loading/validation could reject valid configs, fail to refuse invalid or premature Phase 1 `network { instance }` configs, or break `show network instance` on single-instance routers |
| How is it reverted? | Single commit revert; removes `internal/core/networkinstance`, `internal/plugins/networkinstance`, and the `"network"` entry in `validatedSections` with no persisted state or migration needed |
| Who else touches this path? | `internal/component/config/validate_sections.go` and generated `internal/component/plugin/all`; Phases 2–8b build on `internal/core/networkinstance` and `ze-network-instance-conf.yang` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `config.LoadConfig` / `ze config validate` with `network { instance ... }` | → | `validateNetworkInstanceTree` (`RegisterTreeValidator`) + `networkinstance.ParseMap` | `TestNetworkInstanceTreeValidatorWiring` |
| Daemon dispatcher `show network instance` (plugin unloaded and loaded) | → | `forwardShowNetworkInstance` → `handleShowNetworkInstance` | `TestShowNetworkInstanceDispatchWiring` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Invalid instance name (`default`, `all`, `lo`, > 15 bytes, invalid chars, or colliding with a configured interface name), `table` outside `1000..1999`, duplicated `table`, unknown interface reference, or an interface unit assigned to two instances | Config validation (`LoadConfig`, `LoadConfigForStart`, `ReadConfig`/`ze doctor`, `ze config validate`, SSH editor, API commit) returns a structured `opererr` refusal naming the offending instance/value, why it is invalid, and the fix command; under Option 1, `ze:reference "configured-interface"` is verified directly in YANG reference unit tests during Phase 1 because `RegisterTreeValidator` runs before `referenceFailures` in `ValidateCustomSections`, and enforces automatically on commit once Phase 3 lifts the Phase 1 refusal | Empty `network {}` block with zero named instances and configs omitting `network` remain permitted because they declare no non-default instance |
| AC-2 | Any syntactically valid named `network { instance <name> { table <1000..1999>; ... } }` committed during Phase 1 | Config validation across all doors returns an explicit plain operator-facing `opererr` refusal: problem `"network instance <name>: named network instances are not supported in this version of Ze"`, why `"this version of Ze supports only the default network instance"`, and fix `"delete network instance <name>"` | Configs with no named `network { instance }` entries remain permitted because the implicit `default` instance continues operating unchanged |
| AC-3 | Premature nested sub-blocks (`bgp`, `ospf`, `isis`, `static`, `import`, `route-distinguisher`, `route-target`) written inside `network { instance <name> { ... } }` during Phase 1 | Parser returns an unknown-field refusal naming the rejected keyword and valid keys under `instance`, because Phase 1 defines core `network/instance` schema only and later phases augment via `import` + `grouping`/`uses` | Only `table` and `interface` leaves parse as valid schema children under `list instance` in Phase 1 (still subject to AC-1 and AC-2 validation) |
| AC-4 | Operator runs `show network instance` (bare, with `| limit name default`, `| limit table 254`, shorthand `show network instance default`, `| json`, or `| table`) on a router with no `network { }` block configured | Command returns structured table output containing the single implicit `default` row (`name: "default"`, `table-id: 254`, `state: "active"` — omitting `interfaces` in Phase 1 until Phase 3 tracks live membership), honors `commandtest.AssertCommandPayloadContract`, and refuses unknown `| limit name` / `| limit table` values with an `opererr` listing `default` / `254` | Single-instance routers with no `network {}` block remain permitted to answer `default` without starting the `network-instance` plugin; `show network instance <name> <command>`, `clear`, and `request` commands are intentionally absent until Phase 4 |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs `ze config validate` with invalid `network { instance ... }` (reserved name `default`/`all`/`lo`, bad table ID, duplicate table/unit, interface clash) | parser -> `ValidateCustomSections` -> `validateNetworkInstanceTree` -> `networkinstance` checks -> `opererr` refusal | `test/parse/ni-config-refusals.ci` |
| 2 | Attempts to commit a valid named `network { instance red { table 1001; } }` or premature `bgp { }` block in Phase 1 | parser (rejects unknown `bgp` block) or `validateNetworkInstanceTree` (AC-2 Phase 1 refusal) -> `opererr` refusal across all doors | `test/parse/ni-config-refusals.ci` |
| 3 | Runs `show network instance` (bare, shorthand, `\| limit`, `\| json`) on a router with no `network { }` block | daemon dispatcher -> `forwardShowNetworkInstance` -> `d.Registry().Lookup` nil -> `handleShowNetworkInstance` (`default` row) | `test/plugin/ni-show-default.ci` |

## 🧪 TDD Test Plan

### Unit Tests
"Passed" is a run of 2026-12-22 on macOS, in the main checkout, on the closing change. For the tests of `internal/core/networkinstance` and `internal/plugins/networkinstance`, the whole package passed.

| Test | Validates | Status |
|------|-----------|--------|
| `TestValidateName` (`internal/core/networkinstance`) | AC-1: name bounds `1..15`, charset, reserved `default`, `all`, and `lo` | Passed |
| `TestValidateTableID` (`internal/core/networkinstance`) | AC-1: `iprule.VRFTables` (`1000..1999`) acceptance and boundary refusal | Passed |
| `TestParseConfigValidation` (`internal/core/networkinstance`) | AC-1: duplicate `table`, duplicate interface unit across instances, empty/absent `network` | Passed |
| `TestValidateInterfaceCollisions` (`internal/core/networkinstance`) | AC-1, R-4: collision with interface, veth peer, and `<entry>.<vlan-id>` unit | Passed |
| `TestNetworkInstanceTreeValidatorWiring` (`internal/plugins/networkinstance`) | AC-1, R-1: `LoadConfig`, `LoadConfigForStart`, `ReadConfig` invoke validator and report AC-1 before Phase 1 refusal, with the code | Passed |
| `TestNetworkInstancePhasedRefusal` (`internal/plugins/networkinstance`) | AC-2, R-2: valid named instance refused across strict and start modes | Passed |
| `TestNetworkInstancePrematureSubblocksRejected` (`internal/plugins/networkinstance`) | AC-3: `bgp`/`ospf`/`isis`/`static`/`import`/`route-distinguisher`/`route-target` refused at parse time | Passed |
| `TestNetworkInstanceReferenceSource` (`internal/plugins/networkinstance`) | A-4: `network-instance` offers `default` plus configured names; `configured-interface` validates units via `ValidateReferences` | Passed |
| `TestShowNetworkInstanceDispatchWiring` (`internal/plugins/networkinstance`) | AC-4, R-3: unloaded fallback returns `default`; loaded plugin forwards through `ForwardToPlugin` | Passed |
| `TestShowNetworkInstancePayloadContract` (`internal/plugins/networkinstance`) | AC-4: `commandtest.AssertCommandPayloadContract`, kebab-case keys, `DefaultSelector`, unknown filter refusals | Passed |
| `TestValidationNamesTheRefusedNetworkInstance` (`internal/component/config/cli`) | AC-1, AC-2: the finding of the refusal has the code `config-network-instance`, which `show config validation <file> \| json` prints, with problem, reason and fix in their own fields. The text of `ze config validate` prints no code | Written at closure. The run of the whole package lists only failures, and this test is not among them |
| `TestCommitRefusesNetworkInstance` (`internal/component/cli/model_commit_network_instance_test.go`) | AC-1, AC-2: the editor's `commit verify` and `commit now` refuse a reserved name and a correct instance, with the three texts | Passed |
| `TestConfigValidationHookRefusesNetworkInstance` (`cmd/ze/hub/config_validation_network_instance_test.go`) | AC-1, AC-2: the commit check of a REST or gRPC session refuses the same two, with the three texts | Passed |
| `TestUnknownKeyListsValidKeys` (`internal/component/config/unknown_valid_keys_test.go`) | AC-3: an unknown keyword close to no valid one is refused with the keys its block accepts | Passed |
| `TestShowNetworkInstanceLimitWithoutPlugin` (`internal/plugins/networkinstance/cmd_show_test.go`) | AC-4, A-3: a typed line with a filter gets the same answer with the plugin and without it | Passed |
| `TestRepositoryConfigsValidate` (`internal/component/config/cli/validate_corpus_test.go`) | AC-1, AC-2: the only test that compares the `refused=` code of a `.ci` config with the code the validation gives, so the only proof of the ten changed codes | Older than this spec. Red on macOS: it refuses the smoke configs of three plugins that a macOS binary does not hold (`iface-dhcp`, `iface-ra`, `memlock`). It reports no mismatch on a `network` config, so the ten codes agree |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `instance` name length | 1..15 bytes | 15 bytes | 0 bytes (empty) | 16 bytes |
| `table` ID | 1000..1999 | 1999 | 999 | 2000 |
| `show network instance \| limit table` | 254, 1000..1999 | 254 and 1999 | 0, 253, 255, 999 | 2000 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-config-refusals` | `test/parse/ni-config-refusals.ci` | AC-1, AC-2, AC-3 via `ze config validate` | Passed on 2026-12-22, 21 cases, with the nine changed `refused=` codes |
| `ni-show-default` | `test/plugin/ni-show-default.ci` | AC-4 live daemon `show network instance`, shorthand `default`, `\| limit name`, `\| limit table`, `\| json`, `\| table`, unknown filter refusal | Passed once on 2026-12-22. Passed 80 loaded runs on the text of ba2900fe6c. The record is line 605 of the state file of session 101e639b (2026-12-21-213043): "smoke pass, 80 loaded runs, no failure". No commit message records it |
| `network-instance-reload` | `test/reload/network-instance-reload.ci` | AC-2 at a live reload: the refused reload keeps the running config and plugin. AC-4 before, during and after an empty `network` block | Passed once on 2026-12-22, with the changed `refused=` code. Passed 80 of 80 under load before that change (5b1e638b0a) |
| `network-instance-smoke` | `internal/plugins/networkinstance/testdata/smoke.ci` | Plugin smoke fixture waking `network-instance` | Green at e73002e508 |

### Interop Tests (Scope: protocol)
N-A - Scope is `config`; no wire protocol changes in Phase 1.

## Subsystems changed
- `internal/core/networkinstance` - pure core leaf package holding constants, `Instance`/`Registry`, `ValidateName`, `ValidateTableID`, `ParseConfig`/`ParseMap`, and `ValidateInterfaceCollisions`.
- `internal/plugins/networkinstance` - edge plugin owning `ze-network-instance-conf.yang` (exporting `typedef network-instance-name`), `ze-network-instance-cmd.yang`, `ze:reference "network-instance"`, `config.RegisterTreeValidator`, `show network instance` RPC/pipe handler with unloaded `default` fallback, `RunEngine`, `testdata/smoke.ci`, and local `README.md`.
- `internal/component/config` - add `"network"` to `validatedSections` in `validate_sections.go` so YANG constraints run across the new section.
- `internal/component/plugin/all` - regenerated composition root (`./le repo update`) and registration/wire-method snapshots.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/plugins/networkinstance/yang/` (`ze-network-instance-conf.yang`, `ze-network-instance-cmd.yang`; exports `typedef network-instance-name`) |
| YANG validation constraints | Yes | `length "1..15"`, `pattern`, `range "1000..1999"`, `mandatory true`, `ze:reference "configured-interface"`, `ze:help` + differing `description` on every node |
| YANG custom validators | No | Native YANG constraints plus `ze:reference "configured-interface"` and whole-tree `RegisterTreeValidator` cover all checks without adding a `ze:validate` entry |
| CLI commands/flags | Yes | Online display command `show network instance` via `ze-network-instance-cmd.yang` and `pluginserver.RegisterRPCs` (no offline `cmd/ze/` flags) |
| CLI grammar (keyword before value) | Yes | Instance-first display command `show network instance`, narrowing via `\| limit name` and `\| limit table` with `DefaultSelector: "name"` |
| Editor autocomplete | Yes | Automatic from YANG schema, `ze:reference "configured-interface"`, `ze:reference "network-instance"`, and `KeyValues` on `\| limit` |
| Functional test for new RPC/API | Yes | `test/plugin/ni-show-default.ci` and `test/parse/ni-config-refusals.ci` |
| Pipe completeness | Yes | Structured row payload returned through dispatcher pipe pipeline; verified by `commandtest.AssertCommandPayloadContract` |
| Env var registration | N-A | No leaves under `environment/` |
| Doctor check for runtime dependencies | N-A | No new file path, socket, kernel module, listen port, procfs/sysctl, netlink socket, binary, or certificate in Phase 1; existing `ze doctor` `config-tree` runs `ReadConfig` → `RegisterTreeValidator` automatically |
| Doctor code per problem class | Yes | `config-network-instance`, registered in `internal/plugins/networkinstance/register.go` and carried by every refusal of `validateNetworkInstanceTree`. The plan said N-A; see the Mistake Log |
| Prometheus counters/metrics | N-A | No dynamic runtime state or counters in Phase 1 (per-instance metrics arrive in Phase 4) |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP SAFI, capability, or attribute added |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/network-instance.md` (new plugin directory requires declaration in the same commit; `./le commit create` enforces it) |
| 2 | Config syntax changed? | Yes | `docs/architecture/config/syntax.md`, `docs/architecture/config/yang-config-design.md` (shared config root table + `## Design decisions` already updated 2026-12-21) |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` (`show network instance`) |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` (`ze-networkinstance:show-instance`) |
| 5 | Plugin added/changed? | Yes | `internal/plugins/networkinstance/README.md` (and `docs/guide/plugins.md` if it lists compiled-in plugins) |
| 6 | Has a user guide page? | No | Full operator VRF guide lands in Phase 3 (`spec-vrf.md`) when named instances become usable |
| 7 | Wire format changed? | N-A | No external wire protocol format changes in Phase 1 |
| 8 | Plugin SDK/protocol changed? | N-A | Uses existing SDK `ConfigTx` and `RegisterRPCs` unchanged |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | No RFC protocol behavior changed |
| 10 | Test infrastructure changed? | N-A | Uses existing `.ci` parse/plugin/smoke harnesses unchanged |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Named instances remain refused in Phase 1; comparison pages update once Phase 3+ ships working VRFs |
| 12 | Internal architecture changed? | Yes | `internal/core/README.md` (add `networkinstance` leaf entry), `ai/INDEX.md` |
| 13 | Route metadata keys added/changed? | N-A | No route metadata keys added |
| 14 | Prometheus counters added/changed? | N-A | No counters added |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/plugin-overview.md` / `docs/features/plugins.md` (updated if enumerated by `./le doc check`) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `./le spec citation anchors` found 162 mention docs across `internal/component/config/` and `internal/component/plugin/all/`; for the single file Phase 1 modifies in `internal/component/config/` (`validate_sections.go`), update `docs/guide/configuration.md` and `docs/features/configuration.md` as needed; the remaining mention docs (`docs/DESIGN.md`, `docs/architecture/forked-route-install.md`, `docs/architecture/vrrp/vrrp-first-hop-redundancy.md`, `docs/features/interfaces.md`, `docs/guide/firewall.md`, `docs/guide/flow-export.md`, `docs/guide/ipsec.md`, `docs/guide/l2tp.md`, `docs/guide/policy-routing.md`, `docs/guide/static-routes.md`, `docs/guide/traffic-control.md`, `docs/architecture/api/process-protocol.md`) are unaffected because Phase 1 adds no change to their features |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Check `docs/architecture/cli/command-namespacing.md` example wording (`show network instance`) against Phase 1 scope |
| 18 | Does a page written only for the website cover this area? | No | Checked post-release scope; website guides cover released features only |

## Design presentation

### What changes

Phase 1 adds the core `network { instance <name> { table <id>; interface [ ... ]; } }` configuration schema (exporting `typedef network-instance-name` for reuse via YANG `import`), a pure `internal/core/networkinstance` leaf package, the `internal/plugins/networkinstance` edge plugin, `"network"` in `validatedSections`, and the `show network instance` operational command. Single-instance routers run unchanged and answer the implicit `default` row (`name: "default"`, `table-id: 254`, `state: "active"`) from `show network instance` without starting the plugin. Invalid instance definitions, premature protocol sub-blocks, and valid named instances in Phase 1 are all refused explicitly with actionable `opererr` messages so nothing is silently accepted as a no-op.

### Before and after

1. **Invalid instance config:** Before: `network { instance red { table 500; } }` fails with `unknown top-level keyword: network`. After: rejected with a structured `opererr` naming `red`, why table `500` is outside `1000..1999`, and the fix command.
2. **Valid named instance in Phase 1:** Before: unknown keyword `network`. After: parses and passes AC-1 checks, then refused across `LoadConfig`, `LoadConfigForStart`, `ze config validate`, SSH editor, API commit, and `ze doctor` with plain operator-facing `opererr` text: problem `"network instance red: named network instances are not supported in this version of Ze"`, why `"this version of Ze supports only the default network instance"`, fix `"delete network instance red"`.
3. **Premature sub-block (`bgp`, `ospf`, `isis`, `static`, `import`, `route-distinguisher`, `route-target`):** Before: unknown top-level keyword `network`. After: rejected at parse time as an unknown field inside `network instance` listing valid keys (`table`, `interface`), because later phases augment their own subtrees using `import` + `grouping`/`uses`.
4. **Operational query on a single-instance router:** Before: `show network instance` is an unknown command. After: `show network instance` (and `show network instance default`, `| limit name default`, `| limit table 254`, `| json`) returns one 3-column row: `name: "default"`, `table-id: 254`, `state: "active"` (no `interfaces` column until Phase 3 tracks live membership); unknown filter values return an `opererr` listing `default` / `254`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Approach B: embed `ze-network-instance-conf.yang` and validators in `internal/component/config/` and `show network instance` in `cmd/show/` | Requires a `claims/allowlist.json` exception, breaks command-ownership isolation, and prevents `internal/core/` packages (`locrib`, `vrfnet`) from importing network-instance types without a core-import violation |
| Option 2: temporary post-reference Phase 1 hook in `internal/component/config/` | Adds throwaway plumbing to `internal/component/config/` just to reorder nonexistent-interface errors ahead of the Phase 1 refusal; `ze:reference "configured-interface"` is unit-tested directly now and activates automatically when Phase 3 lifts the refusal |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Phase 1 schema and CLI scope | (a) Core `network/instance` only + `show network instance` only; (b) stub protocol blocks and `clear`/`request` grammar now | Confirmed (a) at Step 1 SCOPE gate (2026-12-21) |
| C-2 | Reusing identical YANG definitions across modules | (a) Use YANG `import` + `grouping`/`uses` or `typedef`; (b) duplicate nodes per module | Directed (a) at RESEARCH gate (2026-12-21); recorded in `docs/architecture/config/yang-config-design.md` |
| C-3 | `leaf-list interface` naming | (a) Singular `leaf-list interface` (matching umbrella, `ze-policy-conf.yang`, `ze-policyroute-conf.yang`); (b) plural `leaf-list interfaces` | Confirmed (a) at Step 2 RESEARCH gate (2026-12-21) |
| C-4 | Package layout | (a) Approach A two-tier `internal/core/networkinstance` + `internal/plugins/networkinstance`; (b) Approach B embedded in `config/` | Confirmed (a) at Step 3 DESIGN gate (2026-12-21) |
| C-5 | Validation order for nonexistent interface during Phase 1 | (a) Option 1 keep Phase 1 refusal in `RegisterTreeValidator`; (b) Option 2 temporary post-reference hook in `config/` | Confirmed (a) at Step 3 DESIGN gate (2026-12-21) |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- scaffold `internal/core/networkinstance`, `internal/plugins/networkinstance` (with `register.go`, YANG modules, `testdata/smoke.ci`), regenerate `internal/component/plugin/all` (`./le repo update`), and write failing wiring tests.
   - Tests: `TestNetworkInstanceTreeValidatorWiring`, `TestShowNetworkInstanceDispatchWiring`
   - Verify: entry points exist and are reachable; wiring tests fail against stubs.
2. **Phase: Core leaf (`internal/core/networkinstance`)** -- implement constants (incl. reserved `default`, `all`, and `lo`), `Instance`/`Registry`, `ValidateName`, `ValidateTableID`, `ParseConfig`/`ParseMap`, and `ValidateInterfaceCollisions` with `opererr` refusals.
   - Tests: `TestValidateName`, `TestValidateTableID`, `TestParseConfigValidation`, `TestValidateInterfaceCollisions`
   - Verify: fail → implement → pass.
3. **Phase: Edge plugin (`internal/plugins/networkinstance`)** -- implement `ze-network-instance-conf.yang` (exporting `typedef network-instance-name`, `ze:help` + differing `description`), `ze-network-instance-cmd.yang`, `reference.go`, `RegisterTreeValidator` (AC-1 checks then AC-2 plain operator-facing Phase 1 refusal), `cmd_show.go` (shared `handleShowNetworkInstance` returning 3-column rows without `interfaces`, `DefaultSelector: "name"`, `| limit name`/`table`, unloaded fallback), and `RunEngine` with `sdk.ConfigTx`.
   - Tests: `TestNetworkInstanceTreeValidatorWiring`, `TestNetworkInstancePhasedRefusal`, `TestNetworkInstancePrematureSubblocksRejected`, `TestNetworkInstanceReferenceSource`, `TestShowNetworkInstanceDispatchWiring`, `TestShowNetworkInstancePayloadContract`
   - Verify: fail → implement → pass.
4. **Phase: `validatedSections` (`internal/component/config`)** -- add `"network"` to `validatedSections` in `validate_sections.go` so YANG constraints run across the new section.
   - Tests: existing `internal/component/config` validation and coverage tests
   - Verify: pass.
5. **Phase: Composition, functional tests, and docs** -- run `./le repo update`, update registration/wire-method snapshots, add `test/parse/ni-config-refusals.ci` and `test/plugin/ni-show-default.ci`, create `features/network-instance.md` and `internal/plugins/networkinstance/README.md`, and update `internal/core/README.md`, `ai/INDEX.md`, `docs/guide/command-reference.md`, `docs/architecture/config/syntax.md`, `docs/architecture/config/yang-config-design.md`, and `docs/architecture/api/commands.md`.
   - Tests: `ni-config-refusals`, `ni-show-default`, `network-instance-smoke`
   - Verify: all unit tests, `.ci` tests, `./le doc yang-contract help-shape`, `./le arch tier check`, and `./le repo update` checks pass.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-4 has enforcing code and a passing test |
| Feature completeness | Single-instance `show network instance` and all Phase 1 refusals work end-to-end |
| Correctness | AC-1 errors fire before the AC-2 plain operator-facing Phase 1 refusal; `default`, `all`, and `lo` are reserved; `show network instance` omits `interfaces` in Phase 1 |
| Naming | Lowercase kebab-case JSON keys and headers; `ze-networkinstance:` WireMethod prefix; `typedef network-instance-name` exported |
| Data flow | Core leaf has zero config/plugin imports; validation runs once via `RegisterTreeValidator` |
| Operator errors and doctor codes | Every refusal is an `opererr` naming problem, why, and exact fix; the refusal of an instance carries the code `config-network-instance`, which `ze show diagnostic` explains |
| Rule: YANG `import` reuse | `typedef network-instance-name` exported from `ze-network-instance-conf.yang`; zero duplicated YANG blocks |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `internal/core/networkinstance` tests pass | `go test ./internal/core/networkinstance/...` |
| `internal/plugins/networkinstance` tests + smoke pass | `go test ./internal/plugins/networkinstance/...` and `./le test smoke run plugin network-instance` |
| `internal/component/config` `validatedSections` / coverage tests pass | `go test ./internal/component/config/...` |
| Functional tests pass | `./le test bgp parse --pattern ni-config-refusals` and `./le test bgp plugin --pattern ni-show-default` |
| YANG help-shape & tier checks pass | `./le doc yang-contract help-shape` and `./le arch tier check` |
| `features/network-instance.md` present | `./le feature check` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Reject empty, > 15-byte, non-ASCII, slash/whitespace instance names (`IFNAMSIZ-1`), reserved `default`/`all`/`lo`, table IDs outside `1000..1999`, and duplicate table/interface assignments |
| Fail-closed start | `LoadConfigForStart` refuses named instances via unscoped `RegisterTreeValidator` instead of silently dropping `network` |
| Error hygiene | Refusals use structured `opererr` with bounded choice lists; no panic on malformed config maps |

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
- Separating `internal/core/networkinstance` from `internal/plugins/networkinstance` prevents import cycles when Phase 2 (`locrib`, `sysrib`) and Phase 3 (`vrfnet`, `iface`) adopt network instances.
- The wire method is `ze-networkinstance:show-instance`. The approved spec wrote the prefix `ze-network-instance:`. `OwnerPrefix` derives the prefix from the package directory (`internal/plugins/networkinstance`), and `./le doc yang-contract command-contract` refuses any other. This corrects a name, not the design: the command, its answer and the YANG module names are as approved.
- AC-3 rests on `UnknownKeywordHint` (`internal/component/config/retired.go`): when no key is close, the refusal lists the keys the block accepts, without its `ze:hidden` keys. `test/parse/ni-config-refusals.ci` asserts that list in its seven AC-3 cases.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Two-tier `core/networkinstance` + `plugins/networkinstance` | Embed in `internal/component/config` + `cmd/show` | Mirrors `routingtable`, keeps `core/` cycle-free, needs zero `claims/allowlist.json` entry |
| Core YANG only + `typedef network-instance-name` export | Stub protocol blocks in Phase 1 | Respects compile-out tags (`ze_bgp`, `ze_ospf`, `ze_isis`), rejects premature blocks at parse time, and enforces owner's YANG `import` reuse ruling |
| Unscoped `RegisterTreeValidator` (Option 1) | Temporary post-reference hook or duplicate `InProcessConfigVerifier` | Runs once across all config doors including `LoadConfigForStart` and `ze doctor` (`ReadConfig`) with zero throwaway config plumbing |
| Shared `handleShowNetworkInstance` fallback when plugin unloaded | Return `forwardRefusal` until a `network {}` block exists | Single-instance routers answer `default` (`table-id: 254`) cleanly without loading an unused plugin |

## Known Limitations
- Named `network { instance <name> }` blocks are refused until Phase 3 (`spec-vrf.md`, whose proposed Linux half is `spec-vrf-3-linux-instances.md`) creates devices, tables, rules, and `vrfnet` (operator-facing refusal states this version of Ze supports only the default network instance).
- `show network instance` omits the `interfaces` column in Phase 1; Phase 3 (`spec-vrf.md`, `spec-vrf-3-linux-instances.md`) adds live `interfaces` membership once `iface` owns per-instance interface tracking and binding.
- Nested protocol/redistribution/L3VPN blocks (`bgp`, `ospf`, `isis`, `static`, `import`, `route-distinguisher`, `route-target`) are absent from the schema until Phases 4, 6, and 8b augment `network/instance` via `import` + `grouping`/`uses`.
- Nested list config delivery to components, list-nested `DataPlaneFeature`/selector verdict walking (`dataplane_verdict.go`, `backend_gate.go`), and `dataplane_start_exclude.go` wildcard (`"*"` / any-instance) removal paths are deferred to Phase 4 (`spec-vrf-4-protocols-and-services.md`).
- `show network instance <name> <command>`, `clear network instance <name> ...`, and `request network instance <name> ...` are deferred to Phase 4.

## Implementation Summary

### What Was Implemented
- `internal/core/networkinstance`: the names, kernel tables and interfaces of the instances of one config (`Registry`), and the checks that refuse a bad one.
- `internal/plugins/networkinstance`: the YANG modules `ze-network-instance-conf` and `ze-network-instance-cmd`, the tree validator, the reference source `network-instance`, the command `show network instance`, and the plugin that runs while the config holds a `network` block.
- `internal/component/config`: `network` in `validatedSections`, and the list of valid keys in the refusal of an unknown keyword.
- The diagnostic code `config-network-instance`, added at closure.
- Commits: e73002e508, bafafa70c5, ba2900fe6c, 5b1e638b0a. Three parts of the closure landed in commits of other work: the text of `docs/architecture/config/syntax.md` (a8da014eb9), the test helpers of `internal/component/config/cli` (28ddea252a) and the line of `cmd_show.go` in `internal/le/repo/numberparse-allowlist.txt` (31c3ad97b8). Commit A carries the rest.

### Bugs Found/Fixed
- The typedef `configured-interface` was declared twice in `ze-types.yang`. bafafa70c5 removed one. No test covers it: the committed module now holds one declaration.
- The list of valid keys showed `ze:hidden` keys. ba2900fe6c left them out; `internal/component/config/unknown_valid_keys_test.go` covers it.
- The registry snapshots did not name the plugin, its YANG module and its wire method. ba2900fe6c added them; the three snapshot tests cover it.
- A refused instance was reported as a validator that could not run (`code-2` below). `TestValidationNamesTheRefusedNetworkInstance` and `TestNetworkInstanceTreeValidatorWiring` cover the fix.

### Documentation Updates
- `docs/architecture/config/syntax.md` (anchors on `validateNetworkInstanceTree`, `refusedInstance` and the YANG module), `docs/architecture/config/yang-config-design.md`, `docs/architecture/api/commands.md`, `docs/architecture/cli/command-namespacing.md`, `docs/architecture/plugin/feature-gates.md`, `docs/config-reference.md`, `docs/plugin-overview.md`.
- `docs/guide/command-reference.md` and `docs/guide/configuration.md`, which the website publishes. News: `website/changes/fragments/vrf-1-config-delivery.md`.
- `features/network-instance.md`, `internal/plugins/networkinstance/README.md`, `internal/core/README.md`, `ai/INDEX.md`.
- `docs/architecture/iface/management.md`: three Linux facts, on the length of a device name, `lo`, and table 254.
- `./le doc check all` on 2026-12-22: red only on the published website and wiki, which have no page for `show network instance` until their next publication.

### Deviations from Plan
- The plan named no change to the parser. AC-3 asks a refusal to name the valid keys, and the parser named only a close key, so `UnknownKeywordHint` lists the keys when none is close. This changes the refusal in every block.
- The plan said no new diagnostic code. The refusal has one, because without it the finding had the wrong meaning.
- The wire method is `ze-networkinstance:show-instance`, not `ze-network-instance:` (see Design Insights).
- Six tests are beyond the plan: the live reload, the editor's commit, the API commit, the list of valid keys, the filters with no plugin, and the code of the refusal. `TestRepositoryConfigsValidate` existed before, and compares the ten changed `refused=` codes.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | The spec answered N-A to a diagnostic code, reasoning that the refusal goes through an existing path | On that path, `runValidationUnansweredWithContext` gives an error with no code the code `config-validator-unavailable`, which means that the check could not run | The closure review read the code that prints the finding | The refusal carries `config-network-instance`; a check that really could not run still carries none |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Core YANG schema only, with an exported name typedef | Done | `internal/plugins/networkinstance/yang/ze-network-instance-conf.yang` (`container network`, `typedef network-instance-name`) | No protocol block |
| Instance validation | Done | `internal/core/networkinstance/registry.go` (`NewRegistry`), `validate.go` (`ValidateName`, `ValidateTableID`, `ValidateInterfaceCollisions`) | An interface the config does not declare is refused by the `configured-interface` reference. While Phase 1 refuses every named instance, that refusal is never the first one an operator sees |
| Refusal of every named instance on every door | Done | `internal/plugins/networkinstance/validate.go` (`validateNetworkInstanceTree`) | The validator has no scope, so a start refuses the config instead of dropping the block |
| `show network instance` | Done | `internal/plugins/networkinstance/cmd_show.go` (`forwardShowNetworkInstance`, `handleShowNetworkInstance`) | |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestValidateName`, `TestValidateTableID`, `TestParseConfigValidation`, `TestValidateInterfaceCollisions`, `TestNetworkInstanceTreeValidatorWiring`, `TestNetworkInstanceReferenceSource` (an interface the config does not declare), `ni-config-refusals`; editor `TestCommitRefusesNetworkInstance`; API `TestConfigValidationHookRefusesNetworkInstance` | A value outside its length, characters or range is refused by the YANG check, under its own code |
| AC-2 | Done | `TestNetworkInstancePhasedRefusal`, `TestValidationNamesTheRefusedNetworkInstance`, `ni-config-refusals`, `network-instance-reload`, and the editor and API tests above | |
| AC-3 | Done | `TestNetworkInstancePrematureSubblocksRejected`, `TestUnknownKeyListsValidKeys`, seven cases of `ni-config-refusals` | |
| AC-4 | Done | `TestShowNetworkInstanceDispatchWiring`, `TestShowNetworkInstancePayloadContract`, `TestShowNetworkInstanceLimitWithoutPlugin`, `ni-show-default`, `network-instance-reload` | |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| The ten unit tests of the plan | Done | `internal/core/networkinstance/networkinstance_test.go`, `internal/plugins/networkinstance/*_test.go` | Same names as planned |
| `TestValidationNamesTheRefusedNetworkInstance` | Changed | `internal/component/config/cli/cmd_validate_network_instance_test.go` | Added at closure. Not among the failures of its package's run |
| `TestCommitRefusesNetworkInstance`, `TestConfigValidationHookRefusesNetworkInstance` | Changed | `internal/component/cli/model_commit_network_instance_test.go`, `cmd/ze/hub/config_validation_network_instance_test.go` | Added after the plan was approved. Both passed on 2026-12-22 |
| `TestUnknownKeyListsValidKeys`, `TestShowNetworkInstanceLimitWithoutPlugin` | Changed | `internal/component/config/unknown_valid_keys_test.go`, `internal/plugins/networkinstance/cmd_show_test.go` | Added after the plan was approved |
| `TestRepositoryConfigsValidate` | Done | `internal/component/config/cli/validate_corpus_test.go` | Older than this spec. Red on macOS for three plugins that binary does not hold, with no mismatch on the ten changed `refused=` codes |
| `ni-config-refusals`, `ni-show-default`, `network-instance-smoke` | Done | `test/parse/`, `test/plugin/`, `internal/plugins/networkinstance/testdata/` | |
| `network-instance-reload` | Changed | `test/reload/` | Added after the plan was approved |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/core/networkinstance` | Done | |
| `internal/plugins/networkinstance` | Done | |
| `internal/component/config` | Changed | Also the valid-key list of the parsers |
| `internal/component/plugin/all` | Done | Generated import and three snapshots |

### Audit Summary
- **Total items:** 4 requirements, 4 acceptance criteria, 20 tests, 4 directories
- **Done:** every requirement and criterion, by reading and by the runs of 2026-12-22. `network-instance-smoke` last ran at e73002e508
- **Partial:** none
- **Skipped:** none
- **Changed:** 6 tests and 1 directory, recorded in Deviations

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| No config with a named instance is accepted and then does nothing | functional | `network-instance-reload`: a running daemon refuses the reload and keeps its config. `ni-config-refusals`: `ze config validate` refuses 20 configs and accepts one. Both passed on 2026-12-22. Neither compares the codes: `TestRepositoryConfigsValidate` alone does, and it reports no mismatch on the ten. It is red for three plugins that a macOS binary does not hold |
| The refusal says what is wrong, why, and what to type | functional | `ni-config-refusals` asserts the three texts of each AC-1 and AC-2 case except `name-character`, where it asserts the problem and the fix. It rejects the AC-2 text in each AC-1 case |
| A router with no `network` block answers `show network instance` | functional | `ni-show-default` on a live daemon with the plugin not running: passed on 2026-12-22. Under load: "smoke pass, 80 loaded runs, no failure" on the text of ba2900fe6c, as line 605 of the state file of session 101e639b (2026-12-21-213043) records. `cmd_show.go` has not changed since |
| Later phases import the instance name instead of redefining it | unit | `TestNetworkInstanceReferenceSource` compiles a probe module that imports `network-instance-name`. Its package passed on 2026-12-22 |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Named instances that run, their reload, and the `interfaces` column | They need devices, tables and rules | `plan/post-release/features/spec-vrf-3-linux-instances.md` for Linux. The umbrella leaves the whole phase to `plan/post-release/features/spec-vrf.md` until Thomas answers its proposal |
| The answer `default` alone when the plugin does not run on a router that has named instances | No such router exists while every named instance is refused | `plan/post-release/features/spec-vrf-3-linux-instances.md`, AC-31: with a named instance in the running config and the plugin stopped, the command is refused |
| Per-instance `show`, `clear` and `request`, protocol blocks, delivery of nested lists, wildcard removal at start | No protocol runs inside an instance yet | `plan/post-release/features/spec-vrf-4-protocols-and-services.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `./le spec review record`, taken over this final text, so its path is in the closure report and not here |
| `./le spec review check` | its result is in the closure report too: the check needs the artifact, which needs this final text |
| Rounds | 5 |
| Reviewer lenses used | Run 1: code and wiring. Run 2: logic and wiring, spec against code, security. Run 5: logic and wiring, Go style, claims against source |

### Run 1
An independent review of e73002e508 led to ba2900fe6c, whose message lists what it found. A closing agent then read the committed change and found `code-1` and `code-2`, and fixed both.

### Run 2
A second closing agent read the Phase 1 plugin, core package and tests, the validation path of each door, and the uncommitted fixes. It wrote `TestValidationNamesTheRefusedNetworkInstance` and none of the other code, so its reading is independent for everything but that test. It ran no test.

| Lens | Result |
|------|--------|
| Fix of `code-1` | Resolved. `./le repo check` no longer names `cmd_show.go`; its 34 other findings name files outside this change |
| Fix of `code-2` | Resolved by reading. `runValidationUnansweredWithContext` puts the three texts in their fields. The other two doors keep all three: `ValidateContentWithContext` writes reason and fix after the message, and `sectionErrors` prints the whole refusal |
| Wiring | Each registration in `register.go` is reached from a config load or a typed command. The plugin is in `all.go` and in the three snapshots |
| Security | A name is at most 15 bytes of letters, digits, `_`, `-` and `.`, and is quoted where it may hold something else. `\| limit table` refuses what is not a 32-bit number. A refusal lists at most 16 values. No input reaches a panic: each one guards a registration in `init()`. An error of the schema lookup refuses the config |
| Spec against code | Every criterion has a producer and a test. Found `spec-1`, closed since |

### Run 3
A fresh reviewer read the closing change, and the design judge read the design. The reviewer found `code-3`. The other findings were on this spec and the pages: rows, facts and sentences that were missing or wrong. All are corrected in the text, and none of the tests has run since.

### Run 4
A fresh reviewer read the corrected closing change and found no defect in the code or the tests. Two issues and three notes were on the text: the citation of the 80 runs, the umbrella's row of this phase, the AC-1 audit row, the example in the explanation of the code, and one comment. All are corrected.

### Run 5
A fresh agent that wrote none of the code read the whole closing diff and the results of 2026-12-22. It found 0 BLOCKER and 0 ISSUE in the code, the tests and the pages. It ran no test.

| Lens | Result |
|------|--------|
| Logic and wiring | `validateNetworkInstanceTree` puts the code on each refusal of an instance and leaves a schema it cannot read without one. `runValidationUnansweredWithContext` reads the code and the three texts through `CodedError.Unwrap`. `register.go` registers the code once |
| Tests | The `.ci` changes replace ten `refused=` codes and drop no assertion. `./le test weakened check` names no file of this spec |
| Go style | `./le go style check path` is OK on the four Go files. The new `panic` guards a registration in `init()`, which no input reaches. No new state, loop or option |
| Claims | `syntax.md`, the news fragment and the Phase 1 row of the umbrella agree with the code. The source cell of the YANG reuse decision names 5916dd6dc3, which added that row. The three Linux facts were not read again in the kernel source |
| Earlier findings | `code-1`, `code-2` and `code-3` stay fixed at HEAD or in the diff. `spec-1` is resolved: AC-31 of `spec-vrf-3-linux-instances.md` states the case |
| Text of this spec | It called finished runs owed and landed parts uncommitted. Corrected |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| code-1 | ISSUE | `./le repo check` was red: the file parses a 32-bit number and was not on the allowlist | `internal/plugins/networkinstance/cmd_show.go` (`parseShowFilter`) | A line with its reason in `internal/le/repo/numberparse-allowlist.txt`: the number is a table ID |
| code-2 | ISSUE | A refused instance was reported as `config-validator-unavailable`, with problem, reason and fix joined in one message | `internal/plugins/networkinstance/validate.go` (`validateNetworkInstanceTree`) | `refusedInstance` puts `config-network-instance` on the refusal |
| code-3 | BLOCKER | Five test helpers and cases emptied the registry of diagnostic codes and put back the built-in ones only, so `TestValidationNamesTheRefusedNetworkInstance` did not find its code when the whole package ran | `internal/component/config/cli`: `cmd_validate_host_test.go`, `validate_corpus_test.go`, `validate_corpus_host_test.go`, `validate_corpus_web_test.go` | Each one takes `diagnostic.SnapshotForTest` first and restores it at cleanup |
| spec-1 | ISSUE | `forwardShowNetworkInstance` answers `default` alone when the plugin does not run. Once named instances run, that answer would hide them, and the Phase 3 spec did not say so | `internal/plugins/networkinstance/cmd_show.go` (`forwardShowNetworkInstance`) | AC-31 of `spec-vrf-3-linux-instances.md`: with a named instance in the running config and the plugin stopped, the command is refused. Phase 1 refuses every named instance, so its code needs no change |

### Findings open
None.

### Notes
- The fix of a refused table holds a placeholder, `<unused ID from 1000 to 1999>`. The operator picks the number, so nothing is owed.
- `childMap` and `parseInstance` answer a plain error for a value of the wrong shape. The parser cannot deliver that shape.
- The explanation of `config-network-instance` does not list an instance with no table. The finding itself names it.
- Other tree validators return an error with no code, and still appear as `config-validator-unavailable`. They are outside this work.

## Pre-Commit Verification

### Files Exist (ls)
Listed on 2026-12-22.

| File | Exists | Evidence |
|------|--------|----------|
| `internal/core/networkinstance/`: `config.go`, `doc.go`, `registry.go`, `validate.go`, `networkinstance_test.go` | Yes | `ls`: 5 files |
| `internal/plugins/networkinstance/`: `README.md`, `cmd_show.go`, `logger.go`, `reference.go`, `register.go`, `validate.go`, and `cmd_show_test.go`, `reference_test.go`, `validate_test.go`, `wiring_test.go` | Yes | `ls`: 10 files |
| `internal/plugins/networkinstance/yang/`: `doc.go`, `ze-network-instance-cmd.yang`, `ze-network-instance-conf.yang` | Yes | `ls`; `compiled.go` and `register.go` beside them are generated and ignored by git |
| `features/network-instance.md`, `internal/component/config/unknown_valid_keys_test.go`, `cmd/ze/hub/config_validation_network_instance_test.go`, `internal/component/cli/model_commit_network_instance_test.go` | Yes | `ls` |
| `test/parse/ni-config-refusals.ci`, `test/plugin/ni-show-default.ci`, `test/reload/network-instance-reload.ci`, `internal/plugins/networkinstance/testdata/smoke.ci` | Yes | `ls` |
| `internal/component/config/cli/cmd_validate_network_instance_test.go`, `website/changes/fragments/vrf-1-config-delivery.md` | Yes | `ls`; not committed yet |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | A bad instance is refused for its own mistake first | Read: `validateNetworkInstanceTree` returns from `ParseMap` and `ValidateInterfaceCollisions` before `unsupportedInstanceRefusal`. Passed on 2026-12-22: the packages `internal/core/networkinstance` and `internal/plugins/networkinstance`, and `ni-config-refusals` |
| AC-2 | A correct named instance is refused on every door | Read: `ValidateCustomSections` runs the validator for the load, the editor (`sectionErrors`) and the API (`ValidateContentWithContext`). Passed on 2026-12-22: `TestCommitRefusesNetworkInstance`, `TestConfigValidationHookRefusesNetworkInstance`, `ni-config-refusals` and `network-instance-reload` |
| AC-3 | A protocol block is refused with the keys an instance accepts | Read: `UnknownKeywordHint` and `validKeysHint`; the YANG list holds `name`, `table` and `interface` only. Passed on 2026-12-22: `TestUnknownKeyListsValidKeys` and `ni-config-refusals` |
| AC-4 | The default row is answered with no plugin | Read: `forwardShowNetworkInstance` answers from `handleShowNetworkInstance` when no plugin registered the command. `ni-show-default` passed on 2026-12-22 |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze config validate` with a `network` block | `test/parse/ni-config-refusals.ci` | Passed on 2026-12-22. It runs the command 21 times: 20 configs refused and one accepted |
| A reload of a running daemon | `test/reload/network-instance-reload.ci` | Passed on 2026-12-22. SIGHUP is refused, then the running config and the plugin list are read again |
| `show network instance` | `test/plugin/ni-show-default.ci` | Passed on 2026-12-22. The plugin list answers a count of zero before the command is typed |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Thomas, at the RESEARCH gate (2026-12-21) |
| A-2 | confirmed | `loadConfig`, `sectionErrors` and `runValidationUnansweredWithContext` each run the validator |
| A-3 | confirmed | `TestShowNetworkInstanceLimitWithoutPlugin` compares the two answers |
| A-4 | confirmed | `TestInterfaceKindsMatchConfiguredInterfaceSource` covers every kind in the schema |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `syntax.md`: `show config validation <file> \| json` gives a refused instance the code `config-network-instance`, and the text of `ze config validate` prints no code; a value outside its bounds has a YANG code; an unknown field has `config-parse` | `refusedInstance`; `runValidationUnansweredWithContext` codes a parser refusal before any tree validator runs | By reading |
| `command-reference.md`: the command, its two filters and its one row | `commandDecls`, `pipeDecls`, `handleShowNetworkInstance` | By reading |
| `configuration.md`: an unknown key is refused with the closest key, or with the accepted keys | `UnknownKeywordHint` | By reading |
| Comparison pages: no change | `website/compare/nos.md` says that VRF is not present yet, which stays true | By reading |
| User guide page: none | Named instances are refused, so there is no use to describe. Phase 3 owns the page | By reading |

### Before commit A
1. Thomas approved the design again on 2026-12-22, from his terminal, for digest 10b3b2cf71ae. That text held three `agrees` rows more than the one he approved in 3954c7404a.
2. Two more `agrees` rows were added after that approval, for two decisions of 2026-12-22: "A RADIUS or TACACS+ server that stops" and "REST, gRPC and gNMI give no access". Both are `Design decisions` rows on pages this spec derives, so his approval can carry over (`docs/contributing/spec-workflow.md`). The judge's verdict on them is in the design record, not here.
3. When this text was written, those two decisions were another session's uncommitted edits of `docs/architecture/aaa-tacacs.md` and `docs/architecture/api/architecture.md`. They must reach `main` before this spec, or with it. The decision on named commits is there already (9acfffb85c).
4. An independent reader found all ten changed `refused=` codes right, and `TestRepositoryConfigsValidate` reports no mismatch on them.
5. The tests of the closing change ran on macOS on 2026-12-22, and all but one package passed. `internal/component/config/cli`, run whole because `code-3` shows only there, has two failures. `TestRepositoryConfigsValidate` is red for the three plugins named in Unit Tests. `TestSweepSourceDiscoveryRequiresRepository` is red for a cause not known, in code that this spec does not change.
6. `./le go lint run scope` gives 0 issues for macOS and Linux on both changed packages. `./le repo check` gives 14 findings, none in a file of this spec.
7. The `Depends` rows of `spec-vrf-2-route-tables.md` and `spec-vrf-3-linux-instances.md` no longer name this file. AC-31 of the second closes `spec-1`. Row 1 of the umbrella calls this spec closed.
8. Commit A takes only this spec's changes from two shared files: the last three rows added to `## Facts` of `docs/architecture/iface/management.md`, and the Phase 1 row of `spec-vrf-0-umbrella.md`. The other changes there belong to Phase 3.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced (N-A: no RFC referenced)
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-4 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Scoped tests pass in the main checkout run by the main thread (never `./le verify`)
- [ ] Feature code integrated (`internal/*`), not library-only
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
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests (N-A: no wire protocol change)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-vrf-1-config-delivery.md` only, in the same `./le commit create` script
