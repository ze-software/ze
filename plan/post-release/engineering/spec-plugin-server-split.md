# Spec: plugin-server-split -- decompose the plugin/server god package

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | plugin |
| Priority | P3 |
| Subsystem | daemon |
| Release reason | Post-release engineering refactor decomposing the 614-file `internal/component/plugin/server` package into four separated subsystems plus encapsulated host locks; preserves all runtime behavior and does not block first-release correctness. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-26 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

`internal/component/plugin/server` has grown to 614 Go files (187 production
files / 75,215 LOC and 427 test files / 114,101 LOC — 189,316 LOC in one
package), with 454 of those files added during November–December 2026. It is
the largest non-BGP-reactor package in Ze, imports 55 Ze packages (exceeding
the component boundary table in `docs/architecture/core-design.md` Section 19),
is imported by 127 production packages across 407 files, and places 119 fields
with 27 synchronization primitives and 21 atomic fields flat on one `Server`
struct.

Four genuinely independent subsystems currently live inside `plugin/server`:

1. The hub-side fleet/managed server (`managed*.go`, `fleet_*.go`, `audit.go`:
   20 prod files / 16,391 LOC, 24 test files / 13,483 LOC), whose edge client
   lives in `internal/component/managed` and currently imports `plugin/server`
   for 65 fleet symbols.
2. The bus filter compiler, tag interner, delivery graph, and dissemination
   resolver (`bus_*.go`, `delivery_*.go`, `dissemination*.go`: 14 prod files /
   9,198 LOC, 22 test files / 8,861 LOC), imported by BGP packages for graph
   compilation and lookup.
3. The offline Stage-1 declaration validator and schema registry
   (`stage1_*.go`, `early_stage1.go`, `schema.go`, `external_roots.go`,
   `external_schema_report.go`: 10 prod files / ~2,650 LOC), imported offline
   by `plugin/conformance`, `aihelp`, `config/schema/cli`, and `doctor`.
4. The command dispatcher, RPC registration table, interactive/streaming
   registries, argument completion, enrichers, and provider forwarding
   (`command*.go`, `interactive*.go`, `handler.go`, `arg_*.go`, `provider_*.go`,
   `rpc_register.go`: ~25 prod files / ~9,530 LOC, ~102 test files / ~24,800
   LOC), which ~85 of the 127 importing packages pull in without ever touching
   `*server.Server`.

The goal of this spec is to decompose `internal/component/plugin/server`
behavior-neutrally across five dependency-ordered phases:

- **Phase 1:** Extract the hub-side fleet/managed server into
  `internal/component/managed/hub`.
- **Phase 2:** Extract the pure bus filter compiler, delivery graph, and
  dissemination model into `internal/component/plugin/busgraph`, keeping thin
  `*Server` lifecycle wrappers in `plugin/server`.
- **Phase 3:** Extract offline Stage-1 declaration validation and schema
  registry into `internal/component/plugin/stage1`.
- **Phase 4:** Extract the command dispatcher and RPC registration surface into
  `internal/component/plugin/dispatch`, decoupling `CommandContext` from a
  concrete `*server.Server` behind narrow runtime interfaces.
- **Phase 5:** Encapsulate the remaining tightly coupled `Server` core
  (startup/lifecycle, config-tx reload, event/engine-op dispatch, doctor
  workers) by grouping its flat fields and locks into dedicated lock-owning
  sub-structs inside `plugin/server`, and update architecture boundaries,
  `README.md` indexes, and tier manifests.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, public `pkg/` API, process boundary, registration rules
  → Constraint: zero changes to `pkg/plugin/sdk`, `pkg/plugin/rpc`, `pkg/ze`, `pkg/fleet`, or `pkg/zefs` wire/API contracts; every plugin must continue to work both internal and forked.
- [ ] `docs/architecture/plugin/plugin-system.md` - plugin host infrastructure, Stage-1 checks, DirectBridge, delivery graph, and registration seams
  → Constraint: `stage1Checks` order and `JudgeDeclaration` verdicts must remain identical across live startup and offline conformance checks; `engineOps` stays one table per RPC.
- [ ] `docs/architecture/plugin/component-boundaries.md` - separation of `Engine`, `ConfigProvider`, `PluginManager`, `Subsystem`, and `EventBus`
  → Constraint: `internal/component/plugin/*` must never import `internal/component/bgp/*` or any subsystem engine.
- [ ] `docs/architecture/core-design.md` (Section 19) - component import hierarchy and core-leaf inversion rules
  → Decision: update Section 19 rows as each extracted package lands so documented and actual component boundaries match.
- [ ] `docs/architecture/module-tiers.md` - module tier placement and non-engine category manifest
  → Constraint: every new non-engine package under `internal/component/` must satisfy `./le arch tier check` and have a `framework` entry in `internal/le/arch/tier/testdata/tier_non_engine_categories.txt` if required by the gate.
- [ ] `docs/architecture/fleet-config.md` - hub-side managed server, device registry, hash chain, audit store, and doctor health contract
  → Constraint: managed listener TLS reload, device history persistence, held-config tracking, and all `doctor-managed-*` diagnostic codes keep identical behavior and names after moving to `internal/component/managed/hub`.
- [ ] `docs/architecture/api/commands.md` - command dispatch, pipe pipeline, protocol providers, and RPC registration contracts
  → Constraint: command matching, pipe rewriting, authorization, argument validation, and provider forwarding preserve exact operator-visible behavior and error text.

**Key insights:**
- Import-DAG analysis confirms the four extracted packages are strictly acyclic in Phase 1 → 2 → 3 → 4 order: `managed/hub` needs no `*Server`, `plugin/busgraph` needs no `dispatch` or `server`, `plugin/stage1` needs no `server`, and `plugin/dispatch` imports `plugin/busgraph` directly while reaching live `Server` introspection through narrow runtime interfaces.
- Field-sharing analysis across `Server`'s 119 fields proves `reload` (18/23 fields shared), `dispatch` (11/18 shared), and `lifecycle` (62 fields) form one coupled plugin-host state machine; splitting those three into separate packages would create artificial callback loops, so Phase 5 encapsulates their locks internally inside `plugin/server` instead.
- Only 15 production files outside `plugin/server` call methods on `ctx.Server`; the remaining ~112 importing packages only consume RPC/command registration, fleet types, bus-graph types, or offline Stage-1/schema helpers.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/plugin/server/server.go` - `Server` struct (119 fields, 27 sync primitives, 21 atomics), `wrapHandler`, `NewServer`
- [ ] `internal/component/plugin/server/managed.go` - `ManagedConfigService.HandleConfigFetch`, diff/full/held-record negotiation (zero `*Server` refs)
- [ ] `internal/component/plugin/server/audit.go` - `ManagedAuditStore`, fleet audit log writer and query (1,695 LOC, zero `*Server` refs)
- [ ] `internal/component/plugin/server/bus_filter.go` - compiled bus filters, `BusEdgeOrigin`, zero-alloc delivery index (2,597 LOC, zero `*Server` methods)
- [ ] `internal/component/plugin/server/command.go` - `Dispatcher`, `CommandContext`, command routing, selector resolution (3,101 LOC, zero `*Server` methods; reads `DeliveryGraph`)
- [ ] `internal/component/plugin/server/doctor_codes.go` - doctor diagnostic codes for both plugin infrastructure and managed fleet hub (`CodeDoctorManaged*` mixed with `CodeDoctorPlugin*`)
- [ ] `internal/component/plugin/server/register_engine_op.go` - `EngineOperation` and `RegisterEngineOp` (takes `*Server` in handler signatures)
- [ ] `internal/le/plugin/imports/pluginimports.go` - `discoverRPCs` hardcodes `internal/component/plugin/server` to discover `RegisterRPCs` callers
- [ ] `internal/le/arch/operatorerror/operatorerror.go` - `serverPath` hardcodes `internal/component/plugin/server` for handler error-contract auditing

**Behavior to preserve:**
- All runtime, CLI, SSH, Web, REST, gRPC, gNMI, MCP, BGP, plugin IPC, managed fleet, reload, doctor, and Prometheus metric behaviors remain identical.
- All diagnostic code strings (`doctor-managed-*`, `doctor-plugin-*`, `doctor-command-*`), Prometheus metric names, YANG schemas, and RPC wire methods remain unchanged.
- All `./le` architectural gates (`./le arch tier check`, `./le plugin imports check`, `./le plugin boundary check`, `./le arch operator-error check`, `./le doc check all`) stay green.

**Behavior to change:**
- Package and internal struct boundaries only: relocate four decoupled subsystems out of `internal/component/plugin/server` into dedicated subpackages, replace concrete `ctx.Server` access in command dispatch with narrow interfaces, update importing packages and `./le` path constants, and encapsulate remaining `Server` lock groups into sub-structs.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Plugin infrastructure subpackage layout | `internal/component/plugin/README.md` (`registry`, `process`, `ipc`, `manager`, `conformance`, `doctor`, `cli`, `yang`) | Separates focused plugin infrastructure concerns into dedicated sibling packages under `internal/component/plugin/` | Extends: adds `busgraph`, `stage1`, and `dispatch` sibling packages following the exact same layout and dependency direction |
| Managed client component | `internal/component/managed/README.md` | Owns the edge-side managed configuration client, YANG schema, and fleet CLI commands; currently imports hub-side types from `plugin/server` | Extends: adds `internal/component/managed/hub` beside the edge client to own the hub-side serving listener, device registry, alarms, history, and audit store |
| `plugin.SetDeclarationJudge` seam | `internal/component/plugin/declaration_judge.go` (`DeclarationJudge`, `SetDeclarationJudge`, `JudgeDeclaration`) | Decouples `internal/component/plugin` from `server.JudgeDeclaration` via an `init()` registration seam | Extends: `internal/component/plugin/stage1` registers the judge into the same seam without import cycle |
| Core-leaf registration seams | `internal/core/supportreg`, `internal/core/drift`, `internal/core/diagnostic`, `internal/core/report` | Keeps `plugin/server` decoupled from `support`, `doctor`, and dataplane components via stdlib-only leaf registries | Extends: `managed/hub` registers its own `doctor-managed-*` diagnostic codes directly into `internal/core/diagnostic` and report receivers into `internal/core/report` instead of routing through `plugin/server` |
| Composition-root RPC discovery | `internal/le/plugin/imports/pluginimports.go` (`discoverRPCs`) | Scans `internal/` for `RegisterRPCs` callers to generate `internal/component/plugin/all/all.go` | Extends: updates the tracked import path from `internal/component/plugin/server` to `internal/component/plugin/dispatch` so generated composition roots stay exact |
| Non-engine tier manifest | `internal/le/arch/tier/testdata/tier_non_engine_categories.txt` (`docs/architecture/module-tiers.md`) | Classifies non-engine packages under `internal/component/` for `./le arch tier check` | Extends: records any newly extracted framework packages required by `./le arch tier check` |
| God-package refactoring precedent | `plan/post-release/engineering/spec-reactor-split.md` | Tracks incremental, dependency-ordered decomposition of `internal/component/bgp/reactor` with per-extraction doc anchor sweeps | Extends: follows the same incremental, behavior-neutral, anchor-swept decomposition discipline for `internal/component/plugin/server` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/plugin/server` | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | Phase 3 keeps offline query-mode declaration judging in `plugin/stage1` using the same `stage1Checks` table and `JudgeDeclaration` semantics with no daemon required |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/plugin/server` | "Every Ze routing plugin (`bgp`, `bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`, `bgp-role`, `bgp-rs`, `bgp-rr`, BGP filters and capability plugins, `ospf`, `isis`) runs as one VRF-aware process serving all network instances (Option B2)" | agrees | Package decomposition preserves single-name `ProcessManager`, VRF-pinned external endpoints, and per-VRF delivery semantics unchanged |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/managed` | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener at that reload" | agrees | Moving `ManagedServer` and listener reload into `internal/component/managed/hub` preserves live certificate swapping on the existing socket with zero session drops |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/managed` | "Allow first provisioning and later edits from the device’s web Config tab" | agrees | Relocating the hub-side device registry and config service preserves offline device provisioning and named-device config editing unchanged |
| `docs/architecture/core-design.md` | 19. Component Boundaries | `internal/component/plugin/server` | "Each component under `internal/component/` is independently removable. Cross-component coupling follows a strict hierarchy" | agrees | Extracting `managed/hub`, `plugin/busgraph`, `plugin/stage1`, and `plugin/dispatch` reduces cross-component fan-in from 127 packages and brings code boundaries back into alignment with Section 19 |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "The dissemination role graph is compiled once per input generation (the published node set, the central bus configuration and the endpoint declarations) and shared by every per-peer resolution" | agrees | Moving pure graph compilation and dissemination resolution into `plugin/busgraph` preserves once-per-generation compilation and shared read-only graph pointers unchanged |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/server` | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | Moving bus filter profile compilation to `plugin/busgraph` and keeping `engineOps` wired to it preserves per-operation bus-message declarations and compiled-profile authorization |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/server` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Event delivery pipelines stay in `plugin/process` and `plugin/server` with lossless delivery semantics untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/server` | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | Boot startup, optional-dependency fallback, and fail-closed reload behavior stay intact in `plugin/server` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | Relocating `Dispatcher` and command routing to `plugin/dispatch` preserves the entire pipe-first grammar, default selectors, view rewrites, and provider forwarding unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | derived from declared subsystems | "Start interfaces first," | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/hub-architecture.md` | Design decisions | derived from declared subsystems | "Start eligible routing" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/hub-architecture.md` | Design decisions | derived from declared subsystems | "Start configured SSH" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/hub-architecture.md` | Design decisions | derived from declared subsystems | "Stagger eligible routing" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/hub-architecture.md` | Design decisions | derived from declared subsystems | "The three ordering" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/hub-architecture.md` | Design decisions | derived from declared subsystems | "Order BGP in the" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/le-tooling.md` | Design decisions | derived from declared subsystems | "Publish development documentation" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/le-tooling.md` | Design decisions | derived from declared subsystems | "Use the feature catalogue" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/le-tooling.md` | Design decisions | derived from declared subsystems | "Validate rendered examples" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/le-tooling.md` | Design decisions | derived from declared subsystems | "For Codex CLI, use" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/cli/command-completion.md` | Design decisions | derived from declared subsystems | "key that declares a value" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/web-interface.md` | Design decisions | derived from declared subsystems | "No default: refuse" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/web-interface.md` | Design decisions | derived from declared subsystems | "Login form + session" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/web-interface.md` | Design decisions | derived from declared subsystems | "Gate the JSON API" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/web-interface.md` | Design decisions | derived from declared subsystems | "Enforce each authenticated" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/web-interface.md` | Design decisions | derived from declared subsystems | "A browser that presents" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/web-interface.md` | Design decisions | derived from declared subsystems | "The shared-secret authentication" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/web-interface.md` | Design decisions | derived from declared subsystems | "The looking glass" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/web-interface.md` | Design decisions | derived from declared subsystems | "The RFC 8522 API" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/route-selection.md` | Design decisions | derived from declared subsystems | "The BGP RIB resolves" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/aaa-tacacs.md` | Design decisions | derived from declared subsystems | "A RADIUS or TACACS+" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/syntax.md` | Design decisions | derived from declared subsystems | "The short form at" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/syntax.md` | Design decisions | derived from declared subsystems | "A list the printer" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/syntax.md` | Design decisions | derived from declared subsystems | "A validation hint" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/syntax.md` | Design decisions | derived from declared subsystems | "A deactivated list" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/syntax.md` | Design decisions | derived from declared subsystems | "`ze config edit -f`" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/syntax.md` | Design decisions | derived from declared subsystems | "`connection md5` of" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/syntax.md` | Design decisions | derived from declared subsystems | "A BGP configuration" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/syntax.md` | Design decisions | derived from declared subsystems | "A duplicate watchdog" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/meta/role.md` | Design decisions | derived from declared subsystems | "Follow the RFC, BIRD" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | derived from declared subsystems | "The RIB owes no order" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | derived from declared subsystems | "Thomas said (voice-transcribed):" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/address-group-owner.md` | Design decisions | derived from declared subsystems | "Replace `firewall domain-group`" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/address-group-owner.md` | Design decisions | derived from declared subsystems | "Move the bounded" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived from declared subsystems | "A peer with `rib from disable`" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived from declared subsystems | "Use the 5.0 format" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived from declared subsystems | "An ExaBGP script" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived from declared subsystems | "The routes of a migrated" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived from declared subsystems | "ExaBGP wrapper endpoints" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/features/interfaces.md` | Design decisions | derived from declared subsystems | "`ze init` claims" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/features/interfaces.md` | Design decisions | derived from declared subsystems | "`ze init --confirm` takes" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/features/interfaces.md` | Design decisions | derived from declared subsystems | "Interface admin state" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "we should use/store" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "A fresh download" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "The interactive CLI" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "The settings a client" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "BGP BFD leaves (`strict`," | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "BFD client grammar" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "A session editor" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "The adoption offer" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "Adopting requires the" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "Only the sessions" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "The config editor's" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "The allow and deny" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "WireGuard, whose socket" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "`policy { address-group <name> }`" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "Refuse the commit:" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "One keyword, `none`," | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "A deny, drop or reject" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "The row above that" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "Every named definition" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "An address group names" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "A list may name a" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "Keep `address-group` with" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "A nonempty group" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "The longest matching" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "Equal-length matches on" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "A management access" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "Protect the entire" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "Investigate chained set" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "An address group has" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "An address group `url`" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "Use the group-level" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "`invert yes` applies" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "The 2026-12-12 row" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "{ address-pair-group <name> { pair" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "Add `external` as" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "The two 2026-12-18" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "When the same YANG" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "Use `tcp-mss` for" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "Every service that" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "The source address" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "Ze has no built-in" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "An IPsec peer that" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "Completion lists the" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "On a service that" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "The 2026-12-12 `policy`" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived from declared subsystems | "The token-position rule" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived from declared subsystems | "The BGP Egress Peer" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/mcp/overview.md` | Design decisions | derived from declared subsystems | "MCP gives no access" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived from declared subsystems | "For a declared device" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived from declared subsystems | "The looking glass may" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived from declared subsystems | "The web and looking" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived from declared subsystems | "A certificate that" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived from declared subsystems | "In `open` mode the" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | derived from declared subsystems | "A peer filtered by" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | derived from declared subsystems | "Lists refresh at" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/resolve.md` | Design decisions | derived from declared subsystems | "Ze itself never reads" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/resolve.md` | Design decisions | derived from declared subsystems | "Ze CLI commands obtain" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/resolve.md` | Design decisions | derived from declared subsystems | "Local CLI DNS configuration" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | derived from declared subsystems | "Record the exact" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived from declared subsystems | "Static policy groups" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived from declared subsystems | "All firewall tables" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived from declared subsystems | "Refresh the shared" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived from declared subsystems | "The 2026-12-13 cross-table" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived from declared subsystems | "Preserve learned `dynamic`" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derived from declared subsystems | "The IPsec engine" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | derived from declared subsystems | "`ze_exabgp` is a" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | derived from declared subsystems | "Every shipped optional" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived from declared subsystems | "An install of Ze" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived from declared subsystems | "The launcher runs" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived from declared subsystems | "The systemd unit" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived from declared subsystems | "Old versions are" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived from declared subsystems | "The version commands" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived from declared subsystems | "There is no install.sh." | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived from declared subsystems | "Ze does not require" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived from declared subsystems | "A first-release version" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived from declared subsystems | "On vendor Linux kernels," | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/update-building.md` | Design decisions | derived from declared subsystems | "Gate draft-simpson 0x0800" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/update-building.md` | Design decisions | derived from declared subsystems | "A condition-flip rebuild" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/guide/graceful-restart.md` | Design decisions | derived from declared subsystems | "Graceful Restart and" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/guide/graceful-restart.md` | Design decisions | derived from declared subsystems | "Preserve LLGR_STALE on" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/guide/graceful-restart.md` | Design decisions | derived from declared subsystems | "Toward an IBGP neighbour" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/storage-backends.md` | Design decisions | derived from declared subsystems | "Configuration restore uses" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/storage-backends.md` | Design decisions | derived from declared subsystems | "During a live configuration" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/storage-backends.md` | Design decisions | derived from declared subsystems | "Keep the BGP graceful-restart" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived from declared subsystems | "Ze excludes BGP route-flap" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived from declared subsystems | "Interface and neighbor" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived from declared subsystems | "The unit of an interface" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived from declared subsystems | "A peer's link scope" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived from declared subsystems | "A commit that removes" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived from declared subsystems | "The loss of its local" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/environment.md` | Design decisions | derived from declared subsystems | "Whenever a setting" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/environment.md` | Design decisions | derived from declared subsystems | "Configuration settings remain" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/environment.md` | Design decisions | derived from declared subsystems | "The precedence order" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/environment.md` | Design decisions | derived from declared subsystems | "An environment-only bootstrap" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/environment.md` | Design decisions | derived from declared subsystems | "Syslog accepts hostnames" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/environment.md` | Design decisions | derived from declared subsystems | "Logging configuration lives" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/environment.md` | Design decisions | derived from declared subsystems | "`system { log { syslog { ... } } }`" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/testing/interop.md` | Design decisions | derived from declared subsystems | "Each Docker interop" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/testing/interop.md` | Design decisions | derived from declared subsystems | "End the historical" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/testing/interop.md` | Design decisions | derived from declared subsystems | "Repair the scoped" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/system-update.md` | Design decisions | derived from declared subsystems | "A Ze release is named" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/config/system-update.md` | Design decisions | derived from declared subsystems | "R in YY.WW.DR is" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/fleet-interface.md` | Design decisions | derived from declared subsystems | "The proposed alarm" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/fleet-interface.md` | Design decisions | derived from declared subsystems | "Thomas chose the" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/fleet-interface.md` | Design decisions | derived from declared subsystems | "When a critical alarm" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/fleet-interface.md` | Design decisions | derived from declared subsystems | "For Force complete" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/fleet-interface.md` | Design decisions | derived from declared subsystems | "Thomas chose “Add" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/fleet-interface.md` | Design decisions | derived from declared subsystems | "Do not build the" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/provisioning/image-server.md` | Design decisions | derived from declared subsystems | "An enabled image" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "A pipe operation works on the answer of the command before it." | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "When BGP graceful" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "output, a record holding scalar" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "`show bgp peer` and `show bgp family`" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "Interface admin state" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "The shell commands" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "Each operational subject" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "summary` are standard pipe commands across subjects. Server-side indexed narrowing uses `" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "fits the terminal horizontally. Ze" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "Identity-keyed maps no" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "`peer` vs `address`" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "Uniform route payload" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "Every command that" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "When the one word" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "A word left over" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "Every command declares," | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "On `show bgp` and" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "Before the first" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "A command may not" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "A configured object" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "The one word typed" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "is pre-processing: it narrows the" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "The BGP peers are" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "`show bgp peer` answers" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "summary` answers the BGP summary as the summary command of the other NOSes does (`show" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "table`, the state cell of each peer of `show" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "A transition row" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "Every operational JSON" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "On `show bgp peer`, the" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "Thomas said (voice-transcribed) “we" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "limit asn 65001` selects peers in remote AS 65001. `" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "On `show bgp peer`, `name`" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "A named commit holds" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from declared subsystems | "Narrow exception to" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "implied` modifies an existing config line (such as inserting automatic members into a `filters" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "Everything on the" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "A `send > to` list" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "A `receive > from`" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "A send and a receive" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "What is written on" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "The bus does not" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "One display shows" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "Keep allowing plaintext" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "REST, gRPC and gNMI" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "Route distribution that" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "An origin NLRI that" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "An API config session" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "A commit fails when" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "A configuration that" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "The VPP firewall" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Every data-plane selector" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "BGP egress next-hop" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Egress export chains" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Built-in `next-hop:auto`, `next-hop:self`," | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Within an export" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Explicit next-hop addresses" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Auto-appended trailing `next-hop:auto`" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Every automatic filter-chain" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Ze always starts." | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "The rule of 2026-11-23" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "The two rows of 2026-11-26" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Each plugin registers" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "When a plugin whose" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Keep existing plugin" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "The reactor's subscriber" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "The two reactor commands" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "An incomplete BGP" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "An accepted configuration" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "A firewall term's" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Table-0 MPLS ingress" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Ze provides the built-in" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "A BGP prefix-list" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Ze accepts by default" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Ze never starts with" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "The two 2026-11-26" | agrees | Behavior-neutral package decomposition preserves this decision unchanged across all moved packages |
| `standards/rfc/short/rfc8907.md` | Compliance Checklist | `internal/component/plugin/server/rfc8907_accounting_test.go` | "[RFC8907-8.3-4] [MUST] To support this mode of operation, TACACS+ client devices MUST be configured to send an accounting start packet for every command entered, irrespective of how the commands were authorized. (§8.3, Accounting Arguments)" | agrees | Relocating `Dispatcher.Dispatch` to `internal/component/plugin/dispatch` preserves the TACACS+ command accounting START/STOP hooks verbatim for both authorized and denied commands |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- No new runtime entry points are introduced. Existing operator commands (SSH, CLI, Web, REST, gRPC, gNMI, MCP), plugin RPC/event streams, config reloads, and managed-client TLS connections enter through the same `cmd/ze/hub` wiring and dispatch into the relocated packages.

### Transformation Path
1. **Fleet/Managed hub traffic:** Managed TLS listener in `internal/component/managed/hub` authenticates clients via `plugin/ipc.AuthenticateWithLookup`, serves `config-fetch` / `config-changed` / `config-ack` / `config-held` / alarms / metric history / audit logs, and invokes metric-sample collection and command authorization through a narrow injected interface rather than `*server.Server`.
2. **Bus filter & delivery graph:** Configuration and endpoint declarations compile in `internal/component/plugin/busgraph` into immutable `*busgraph.CompiledBus` and `*busgraph.DeliveryGraph` values consumed directly by `bgp/config`, `bgp/reactor`, `plugin/dispatch`, and `plugin/server`.
3. **Stage-1 declaration validation:** External plugin Stage-1 declarations and compiled schema sets are judged by `internal/component/plugin/stage1` (`JudgeDeclaration`, `SchemaRegistry`, `ExternalConfigRoots`) both offline (`plugin/conformance`, `aihelp`, `config/schema/cli`, `doctor`) and live during `plugin/server` startup handshakes.
4. **Command dispatch:** All ~85 command-providing packages register into `internal/component/plugin/dispatch` (`RegisterRPCs`, `RPCRegistration`, `Handler`, streaming/interactive/completion/enricher/provider hooks). `Dispatcher.Dispatch` validates grammar via `internal/component/command`, enforces bus-sender permissions via `plugin/busgraph`, forwards plugin commands via `plugin/process`, and reaches daemon introspection through narrow `CommandContext` runtime interfaces implemented by `*server.Server`.
5. **Plugin host core:** `internal/component/plugin/server` retains process startup/restart/drain, config-transaction reload orchestration, and EventBus/DirectBridge/engine-op dispatch, with internal state partitioned into lock-owning sub-structs (`reloadCoordinator`, `removalTracker`, `routeInstallTable`, `doctorWorkerPool`, `drainTracker`, `driftRegistry`).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `cmd/ze/hub` ↔ `managed/hub` | Direct Go wiring (`NewManagedServer`, `Start`, `Stop`); sample collection and authz passed via narrow interfaces | No |
| `internal/component/managed` ↔ `managed/hub` | Direct Go import of hub-side fleet types, queries, and doctor codes (replacing the old import of `plugin/server`) | No |
| `bgp/*` ↔ `plugin/busgraph` | Direct Go import of `CompiledBus`, `DeliveryGraph`, `DeliveryPeer`, `BusParticipantInput` | No |
| `*/cmd` & plugins ↔ `plugin/dispatch` | `init()` registration via `dispatch.RegisterRPCs`; runtime `CommandContext` exposes narrow interfaces for the 15 daemon-introspection callers | No |
| `plugin/conformance`, `aihelp`, `config/schema/cli` ↔ `plugin/stage1` | Direct Go import of `JudgeDeclaration`, `SchemaRegistry`, `ExternalConfigRoots` | No |
| Engine ↔ External Plugin (TLS/RPC) | Unchanged (`pkg/plugin/rpc`, `pkg/plugin/sdk`) | No |

### Changed-Wire Census

No wire format, IPC framing, RPC method name, YANG schema, JSON payload, CLI
grammar, or persistent ZeFS key format changes in this spec. Only internal Go
package import paths and internal struct encapsulation change.

**Search evidence:** Inspected `pkg/plugin/rpc/`, `pkg/fleet/`, `pkg/zefs/keys.go`,
and the four extracted clusters (`internal/component/plugin/server/managed.go`,
`managed_serve.go`, `audit.go`, `command.go`, `stage1_checks.go`, `bus_filter.go`).
Confirmed every wire type lives in `pkg/` (untouched), and every moved handler
retains identical RPC verbs, JSON tags, error codes, and ZeFS keys.

### Integration Points
- `cmd/ze/hub` (`managed_server.go`, `main.go`, `main_reload.go`, `api.go`, `ssh_infra.go`, `command_meta.go`) - rewires imports to `managed/hub`, `plugin/busgraph`, `plugin/stage1`, and `plugin/dispatch`.
- `internal/component/managed` (17 prod files) and `internal/component/plugin/doctor` - rewire fleet imports from `plugin/server` to `managed/hub`.
- `internal/component/bgp/config`, `internal/component/bgp/reactor`, `internal/component/bgp/plugins/cmd/peer`, `internal/component/bgp/server` - rewire bus-graph imports to `plugin/busgraph`.
- ~85 command-registering packages (`internal/component/*/cmd`, `internal/plugins/*`, `internal/component/cli`, `internal/component/ssh`) - rewire `RegisterRPCs`/`CommandContext`/`Dispatcher` imports to `plugin/dispatch`.
- `internal/le/plugin/imports/pluginimports.go`, `internal/le/arch/operatorerror/operatorerror.go`, `internal/le/cli/dispatch`, `internal/le/cli/list`, `internal/le/doc/yangcontract` - update hardcoded `internal/component/plugin/server` package-path constants where symbols moved to `plugin/dispatch`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | Verified at implementation: all commands still flow through `Dispatcher.Dispatch`, all managed traffic through `ManagedServer`, all bus checks through `DeliveryGraph` |
| No unintended coupling (components stay isolated) | No | Verified at implementation: `managed/hub`, `plugin/busgraph`, `plugin/stage1`, and `plugin/dispatch` have zero import dependency on `plugin/server`; external prod packages importing `plugin/server` drop from 127 to <= 35 |
| No duplicated functionality (extends existing, does not recreate) | No | Verified at implementation: files move without leaving duplicate wrappers or compatibility shims (`ai/rules/no-layering.md`) |
| Zero-copy preserved where applicable (refs, not copies) | No | Verified at implementation: `bus_filter.go` / `bus_tag_intern.go` / `delivery_graph.go` hot-path algorithms and `DirectBridge` dispatch move verbatim with existing benchmarks passing |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | Verified at implementation: `managed/hub` registers its own doctor codes and report receivers via `init()`, and all RPC/command handlers register into `plugin/dispatch` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | Verified at implementation: searched `internal/le/arch/` and `internal/le/plugin/` for `plugin/server`; only `pluginimports.go` (`discoverRPCs`), `operatorerror.go` (`serverPath`), and `tier_non_engine_categories.txt` name the package path and are updated in the same phase |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The 4 extracted packages (`managed/hub`, `plugin/busgraph`, `plugin/stage1`, `plugin/dispatch`) form a strictly acyclic import DAG in Phase 1 → 2 → 3 → 4 order | Component import audit across all 187 prod files of `plugin/server` (2026-12-26) | Hidden helper edge causes a Go import cycle during extraction | `go build ./...` / scoped `./le test unit` after each phase | unvalidated |
| A-2 | The 15 external production files accessing `ctx.Server.<Method>` can be satisfied by small, cohesive runtime interfaces on `CommandContext` without leaking `*server.Server` into `plugin/dispatch` | Repo-wide scan of `ctx.Server.` calls across all prod files (2026-12-26) | One caller needs deep mutable `Server` internals and would need a dedicated callback registration seam | Inspect all 15 callers during Phase 4 before moving `command.go` | unvalidated |
| A-3 | Separating `managed/hub`'s `fleet_sample_sources.go` and `fleet_visibility.go` behind narrow dispatch/authz interfaces preserves fleet metric sampling and per-device authorization parity | Bidirectional symbol-edge scan of `managed*.go`, `fleet_*.go`, and `audit.go` (2026-12-26) | A subtle authz or command-context field (e.g., peer/username propagation) is missed | Existing `managed_*` / `fleet_*` unit tests and managed functional tests | unvalidated |
| A-4 | No concurrent session's edits in `internal/component/plugin/server` are overwritten or stranded when moving files | Shared `main` checkout (`ai/rules/git-safety.md`) | File moves conflict with concurrent edits in `plugin/server` | Inspect `git status` before each phase and commit each phase as a standalone compiling increment | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Textual sweep of package alias `server.` corrupts unrelated local variables named `server` (historical incident in `plan/journal/bulk-rename-corruption.md`) | Compile or typecheck errors in unrelated files after import rewrite | Scope all rewrites strictly to Go AST import paths and qualified selector expressions on the imported alias; never run blind bare-word `sed` across the tree |
| R-2 | 1,379 doc/rule references (`1,308` in `docs/`, `71` in `ai/`) go stale and fail `./le doc check all` | `./le doc check all` reports broken `<!-- source: -->` or `// Design:` anchors | Update doc anchors and `// Design:` headers per phase in the same commit that moves each package; leave `plan/` historical records untouched per `ai/rules/writing.md` |
| R-3 | `./le plugin imports check` or `./le arch operator-error check` silently misses RPC registrations after `RegisterRPCs` moves to `plugin/dispatch` | `internal/component/plugin/all/all.go` loses blank imports or `operatorerror` reports zero sites | Update `pluginimports.go` and `operatorerror.go` in Phase 4 alongside the move and prove both gates detect a real registration in `plugin/dispatch` |
| R-4 | Moving `doctor_codes.go` managed entries into `managed/hub` drops registration if no `init()` imports `managed/hub` in minimal binaries | `show diagnostic doctor-managed-*` missing or `doctorcoverage` test red | Ensure `managed/hub` is blank-imported wherever `managed` or `cmd/ze/hub` links managed support, and run `internal/component/plugin/doctor` and `internal/le/arch/doctorcoverage` tests |
| R-5 | Phase 5 internal lock-struct extraction accidentally changes lock acquisition order between `lifecycleMu`, `txLock`, `removalMu`, and `deliveryGraphMu` | `-race` deadlock or timeout in reload/restart/drain tests | Keep lock acquisition order identical, document lock hierarchy on each sub-struct, and run `plugin/server` reload/restart/drain unit tests with `-race` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Compile failures across importing packages, broken composition root generation (`all.go`), or missing `init()` registrations (doctor codes, report receivers, RPC handlers) |
| How is it reverted? | Each phase lands as its own self-contained, compiling commit(s), so any phase can be reverted cleanly without affecting earlier landed phases |
| Who else touches this path? | Active feature and fix specs targeting `internal/component/plugin/server` (BGP, VRF, fleet, doctor, command grammar); check `git status` before starting each phase |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Managed hub TLS listener (`cmd/ze/hub/managed_server.go`) | → | `internal/component/managed/hub` (`ManagedServer`, `ManagedConfigService`, `ManagedAuditStore`, `ManagedAlarms`, `ManagedHistory`) | `TestManagedServerServesConfigFetchAndAck` (`internal/component/managed/hub`) and `cmd/ze/hub` `TestManagedServer*` |
| Bus configuration & peer compilation (`internal/component/bgp/config`, `cmd/ze/hub`) | → | `internal/component/plugin/busgraph` (`CompileBus`, `BuildDeliveryGraph`, `ResolveDissemination`) | `TestBuildDeliveryGraph` (`internal/component/plugin/busgraph`) and `test/plugin/bus-send-refusal-doctor.ci` |
| Offline external-plugin declaration conformance (`show plugin conformance run` / `show plugin declarations`) | → | `internal/component/plugin/stage1` (`JudgeDeclaration`, `SchemaRegistry`) via `plugin.JudgeDeclaration` | `TestJudgeDeclaration` (`internal/component/plugin/stage1`) and `test/plugin/external-yang-command-argument.ci` |
| CLI/SSH/API command execution (`cmd/ze/hub` -> `Dispatcher.Dispatch`) | → | `internal/component/plugin/dispatch` (`RegisterRPCs`, `Dispatcher.Dispatch`, interactive/streaming/provider forwarding) | `TestDispatcherRoutesBuiltinAndPluginCommands` (`internal/component/plugin/dispatch`) and `test/plugin/mcp-pipe-chain-applied.ci` |
| Daemon plugin startup, config reload, and stop drain (`cmd/ze/hub`) | → | `internal/component/plugin/server` encapsulated `Server` sub-controllers | `TestReloadAndRestartUnderEncapsulatedServerLocks` (`internal/component/plugin/server`) and `test/reload/commit-transactional.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Phase 1 complete (`internal/component/managed/hub` exists) | All 20 hub-side managed/fleet production files (`managed*.go`, `fleet_*.go`, `audit.go`, `register_alarms.go`, `register_hub_source_access.go`), their 24 test files, `CodeDoctorManaged*` registrations, `managedPanics`, and `registerManagedReportReceivers` live in `internal/component/managed/hub`; `internal/component/managed/hub` has zero import of `internal/component/plugin/server`; `internal/component/managed` imports `managed/hub` rather than `plugin/server` for fleet hub symbols; all hub managed tests, `internal/component/managed` tests, `internal/component/plugin/doctor` tests, and `cmd/ze/hub` managed tests pass | None in `plugin/server`: no hub-side managed/fleet logic, doctor codes, or audit/alarm/history code remains in `plugin/server`. `internal/component/managed` may still import `plugin/dispatch` (after Phase 4) for registering its own `show fleet` / `request fleet` RPCs |
| AC-2 | Phase 2 complete (`internal/component/plugin/busgraph` exists) | Pure bus filter compiler, tag interner, runtime tags, `CompiledBus`, `DeliveryGraph`, `DeliveryPeer`, and dissemination validation/resolution live in `internal/component/plugin/busgraph` with zero import of `plugin/server`; `bgp/config`, `bgp/reactor`, and `bgp/plugins/cmd/peer` import `plugin/busgraph` for bus compilation and delivery lookup; all `busgraph`, `bgp/config`, `bgp/reactor`, and `plugin/server` bus tests pass | Thin `*Server` lifecycle wrappers (`SetBusConfig`, `UpdateDeliveryGraph`, `enqueueParticipantFilterPush`, `reconcileDelivery`) remain in `plugin/server` because they own live `ProcessManager` notification workers and atomic graph publication on `Server` |
| AC-3 | Phase 3 complete (`internal/component/plugin/stage1` exists) | `stage1Checks`, `JudgeDeclaration`, `stage1_*` isolated validators, `SchemaRegistry`, `ExternalConfigRoots`, and `early_stage1` declaration readers live in `internal/component/plugin/stage1` with zero import of `plugin/server`; `plugin/conformance`, `aihelp`, `config/schema/cli`, and `doctor` import `plugin/stage1` (not `plugin/server`) for offline declaration and schema queries; all `stage1` and consumer tests pass | Live daemon-state Stage-1 hooks that mutate `Server` (e.g., `onRegistration` live conflict writes and `refuseStage1DependencyCycle` wiring against `ProcessManager`) remain thin adapters in `plugin/server` calling `plugin/stage1` |
| AC-4 | Phase 4 complete (`internal/component/plugin/dispatch` exists) | `Dispatcher`, `CommandContext`, `RPCRegistration`, `RegisterRPCs`, `Handler`, streaming/interactive/completion/enricher/provider-forwarding registries live in `internal/component/plugin/dispatch` with zero import of `plugin/server`; all ~85 command-only packages import `plugin/dispatch`; total production packages importing `internal/component/plugin/server` drop from 127 to at most 35; `./le plugin imports check` and `./le arch operator-error check` recognize `plugin/dispatch` and pass | At most 35 production packages still import `plugin/server` — specifically `cmd/ze/hub`, daemon runtime introspection commands that legitimately inspect `Server` lifecycle, `plugin/doctor` (for plugin-infra snapshots), `EngineOperation` owners (`firewall`, `sysrib`, `iface/cmd`), and `plugin/all` |
| AC-5 | Phase 5 complete (`Server` internal lock encapsulation) | `Server` in `internal/component/plugin/server/server.go` delegates its cohesive lock-bearing state groups (`reloadCoordinator`, `removalTracker`, `routeInstallTable`, `doctorWorkerPool`, `drainTracker`, `driftRegistry`, `capabilityPublication`) to dedicated structs with unexported mutexes and explicit methods rather than exposing 27 flat sync primitives on `Server`; `plugin/server` unit tests pass under `-race` | `Server` retains `lifecycleMu` and its top-level coordination fields (`ctx`, `cancel`, `wg`, `procManager`, `dispatcher`, `deliveryGraph`) because those govern whole-server start/stop lifetime |
| AC-6 | Repo-wide architectural and documentation health after all phases | `./le arch tier check`, `./le plugin imports check`, `./le plugin boundary check`, `./le arch operator-error check`, and `./le doc check all` all pass with zero new baseline exemptions; `docs/architecture/core-design.md` Section 19, `internal/component/plugin/README.md`, `internal/component/managed/README.md`, and every moved file's `<!-- source: -->` / `// Design:` anchors point to the new package paths | Historical records under `plan/` keep their original paths as written (`ai/rules/writing.md`, "A path inside a `plan/` record MUST NOT be repointed") |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs a central hub serving managed edge devices (`show fleet devices`, `show fleet alarms`, config push/ack/hold) | `cmd/ze/hub` -> `internal/component/managed/hub` + `internal/component/managed` -> `plugin/dispatch` | `internal/component/managed/hub` unit tests and `cmd/ze/hub` managed tests |
| 2 | Executes operational and configuration commands across CLI, SSH, Web, REST, gRPC, and MCP | Transport -> `internal/component/plugin/dispatch` (`Dispatcher.Dispatch`) -> builtin or plugin handler | `test/plugin/mcp-pipe-chain-applied.ci` and `test/plugin/interactive-command-external-plugin.ci` |
| 3 | Validates an external plugin's declarations offline (`ze show plugin conformance run ...`, `ze show plugin declarations`) | CLI -> `internal/component/plugin/conformance` -> `internal/component/plugin/stage1.JudgeDeclaration` | `test/plugin/external-yang-command-argument.ci` and `internal/component/plugin/conformance` tests |
| 4 | Reloads daemon configuration affecting BGP peers, bus filters, and plugins (`commit` / `SIGHUP`) | `cmd/ze/hub` -> `plugin/server` reload coordinator -> `plugin/busgraph` + `plugin/process` | `test/reload/commit-transactional.ci` and `test/reload/tx-protocol-rollback.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| Existing 24 `managed_*` / `fleet_*` / `audit*_test.go` tests moved to `internal/component/managed/hub` | Hub config fetch, diff, hash chain, held copy, alarms, history, audit store, and doctor health preserve exact behavior with zero `plugin/server` import | |
| `TestManagedHubDoesNotImportPluginServer` (`internal/component/managed/hub`) | Guards against `managed/hub` re-acquiring a dependency on `plugin/server` | |
| Existing 22 `bus_*` / `delivery_*` / `dissemination*_test.go` tests moved to `internal/component/plugin/busgraph` | Bus filter compilation, tag interning, delivery graph resolution, and dissemination validation preserve exact behavior and zero-alloc hot paths | |
| Existing `stage1_*` / `schema*_test.go` tests moved to `internal/component/plugin/stage1` | `JudgeDeclaration`, `stage1Checks` ordering, `SchemaRegistry`, and `ExternalConfigRoots` preserve exact verdicts | |
| Existing ~102 `command*` / `interactive*` / `arg_*` / `provider_*` / `rpc_register*_test.go` tests moved to `internal/component/plugin/dispatch` | Command dispatch, pipes, default selectors, view rewrites, completion, authz, provider forwarding, and interactive sessions preserve exact behavior | |
| `TestPluginServerExternalImporterBudget` (`internal/component/plugin/server`) | Verifies production packages outside `plugin/server` importing it stay within the post-split boundary (no regression back to command-only callers) | |
| `internal/component/plugin/server` reload, restart, drain, and route-install tests under `-race` | Phase 5 internal lock-owning sub-structs preserve race-free concurrent lifecycle behavior | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| N/A — behavior-neutral package decomposition introduces no new numeric inputs | N/A | N/A | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `fleet-inventory-report` | `test/managed/fleet-inventory-report.ci` | End-to-end hub-side managed inventory/health reporting after Phase 1 extraction | |
| `fleet-divergence-hub-restart` | `test/managed/fleet-divergence-hub-restart.ci` | Managed hub restart, held-config tracking, and divergence persistence after Phase 1 extraction | |
| `bus-send-refusal-doctor` | `test/plugin/bus-send-refusal-doctor.ci` | Bus filter compilation, delivery refusal, and doctor reporting after Phase 2 extraction | |
| `external-yang-command-argument` | `test/plugin/external-yang-command-argument.ci` | External Stage-1 schema/command declaration and argument dispatch after Phases 3–4 | |
| `interactive-command-external-plugin` | `test/plugin/interactive-command-external-plugin.ci` | Interactive plugin proxy and streaming dispatch after Phase 4 | |
| `mcp-pipe-chain-applied` | `test/plugin/mcp-pipe-chain-applied.ci` | End-to-end command dispatch and pipe chain across API surfaces after Phase 4 | |
| `commit-transactional` | `test/reload/commit-transactional.ci` | Live transactional config reload across plugins after Phase 5 lock encapsulation | |
| `tx-protocol-rollback` | `test/reload/tx-protocol-rollback.ci` | Failed reload rollback and compensation after Phase 5 lock encapsulation | |

### Interop Tests (Scope: protocol)
N/A — `Scope: plugin`; no wire protocol behavior changes.

## Subsystems changed
- `internal/component/plugin/server` - extract four decoupled subsystems out of `plugin/server`, remove moved files and tests, wire against the new packages, and encapsulate remaining `Server` lock groups into dedicated sub-structs
- `internal/component/managed` - add `internal/component/managed/hub` for the hub-side fleet server and update edge-side `internal/component/managed` imports from `plugin/server` to `managed/hub`
- `internal/component/plugin/busgraph` - new package owning the pure bus filter compiler, tag interner, delivery graph, and dissemination resolver
- `internal/component/plugin/stage1` - new package owning offline Stage-1 declaration validation (`stage1Checks`, `JudgeDeclaration`) and `SchemaRegistry` / `ExternalConfigRoots`
- `internal/component/plugin/dispatch` - new package owning `Dispatcher`, `CommandContext`, `RegisterRPCs`, interactive/streaming/completion/enricher/provider-forwarding registries
- `internal/component/plugin/conformance` - rewire offline `JudgeDeclaration` import from `plugin/server` to `plugin/stage1`
- `internal/component/plugin/doctor` - rewire managed doctor imports from `plugin/server` to `managed/hub`
- `internal/component/bgp/config` - rewire bus-graph imports from `plugin/server` to `plugin/busgraph`
- `internal/component/bgp/reactor` - rewire bus-graph and command-dispatch imports from `plugin/server` to `plugin/busgraph` and `plugin/dispatch`
- `internal/component/bgp/server` - rewire `DeliveryGraph` import from `plugin/server` to `plugin/busgraph`
- `internal/component/bgp/plugins/cmd/peer` - rewire bus-graph and command-dispatch imports from `plugin/server` to `plugin/busgraph` and `plugin/dispatch`
- `cmd/ze/hub` - rewire daemon startup, reload, managed server, SSH/API surfaces, and command metadata to `managed/hub`, `plugin/busgraph`, `plugin/stage1`, and `plugin/dispatch`
- `internal/le/plugin/imports` - update `discoverRPCs` to track `internal/component/plugin/dispatch`
- `internal/le/arch/operatorerror` - update `serverPath` to track `internal/component/plugin/dispatch`
- `internal/le/arch/tier` - update `testdata/tier_non_engine_categories.txt` for any newly added framework subpackages

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | Pure Go package decomposition; zero YANG schema changes |
| YANG validation constraints | No | No new or changed YANG leaves |
| YANG custom validators | No | Existing validators stay unchanged |
| CLI commands/flags | No | All CLI commands, flags, and grammars stay identical; only `RegisterRPCs` import path changes |
| CLI grammar (keyword before value) | No | No command grammar changes |
| Editor autocomplete | No | Completion registration moves to `plugin/dispatch` with identical runtime output |
| Functional test for new RPC/API | No | No new RPC/API; existing `.ci` suites prove behavior preservation |
| Pipe completeness | No | Pipe execution moves verbatim to `plugin/dispatch` |
| Env var registration | No | All existing `env.MustRegister` calls move with their owning files without changing keys or defaults |
| Doctor check for runtime dependencies | Yes | Existing `CodeDoctorManaged*` codes and doctor health helpers move from `plugin/server/doctor_codes.go` to `internal/component/managed/hub/doctor_codes.go` and register directly into `internal/core/diagnostic` |
| Doctor code per problem class | No | No new problem classes; all existing diagnostic codes retain identical string IDs and phases |
| Prometheus counters/metrics | No | Existing managed and plugin metrics move with their owning files preserving identical metric names and labels |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not a BGP family change |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Internal code structure only; no user-facing feature or maturity level changes |
| 2 | Config syntax changed? | No | Configuration syntax is untouched |
| 3 | CLI command added/changed? | No | CLI commands and output shapes are untouched |
| 4 | API/RPC added/changed? | No | API/RPC wire contracts are untouched; source anchors in `docs/architecture/api/commands.md` and `docs/architecture/api/architecture.md` updated in row 16 |
| 5 | Plugin added/changed? | No | No plugin added or removed; internal plugin host infrastructure reorganized |
| 6 | Has a user guide page? | No | No operator-facing behavior changes |
| 7 | Wire format changed? | No | Zero wire changes |
| 8 | Plugin SDK/protocol changed? | No | `pkg/plugin/sdk` and `pkg/plugin/rpc` are untouched |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No protocol behavior changes |
| 10 | Test infrastructure changed? | Yes | `internal/test/fixture` and `internal/test/localdatacoverage` import paths updated for moved `managed/hub` and `plugin/dispatch` symbols |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Internal refactor only |
| 12 | Internal architecture changed? | Yes | `docs/architecture/core-design.md` (Section 19), `docs/architecture/plugin/plugin-system.md`, `docs/architecture/fleet-config.md`, `internal/component/plugin/README.md`, `internal/component/managed/README.md`, `ai/doors/system.md`, and `ai/INDEX.md` |
| 13 | Route metadata keys added/changed? | No | Unchanged |
| 14 | Prometheus counters added/changed? | No | Metric names and labels preserved verbatim |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | All registered inventories remain identical; verified by `TestBuiltZeRegistersTheDeclaredPlugins` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | ~1,308 references across `docs/` and 71 in `ai/` point at `internal/component/plugin/server/`; each phase updates the `<!-- source: -->` and `// Design:` anchors for the exact files it moves and verifies with `./le doc check all` |
| 17 | Existing docs show config/CLI/API examples for this area? | No | No config/CLI/API syntax changes |

### Public Pages (BLOCKING when an operator sees the change)
Operators see no behavior, CLI, configuration, API, or feature-maturity change from this internal package decomposition. All documentation updates are internal architecture pages, `README.md` indexes, and `<!-- source: -->` anchors covered by Documentation Update Checklist rows 12 and 16.

## Design presentation

### What changes

`internal/component/plugin/server` (currently 614 files / 189k LOC imported by 127 packages) is decomposed behavior-neutrally into four focused sibling/owning packages — `internal/component/managed/hub` (fleet hub server), `internal/component/plugin/busgraph` (bus filter compiler and delivery graph), `internal/component/plugin/stage1` (offline Stage-1 declaration validator and schema registry), and `internal/component/plugin/dispatch` (command dispatcher and RPC registry) — while the tightly coupled plugin-host core (startup, reload, and event/engine-op dispatch) stays in `plugin/server` with its 27 flat locks encapsulated into dedicated sub-structs. Operators see zero runtime, CLI, configuration, or wire-format change; developers and CI gain clean component boundaries, a ~75% drop in packages importing `plugin/server`, and isolated test suites.

### Before and after

1. **Importing a CLI/RPC command provider (developer/build graph):**
   - **Before:** Every `*/cmd` and plugin package (104+ packages) imports `internal/component/plugin/server` (614 files, 75k prod LOC, including fleet alarms, metric history, bus filters, and config reload) just to call `RegisterRPCs` and use `CommandContext`.
   - **After:** Command packages import `internal/component/plugin/dispatch` (~25 prod files, zero fleet or plugin-lifecycle code). External packages importing `plugin/server` drop from 127 to <= 35.

2. **Fleet hub ownership (`internal/component/managed` vs `plugin/server`):**
   - **Before:** The edge client lives in `internal/component/managed/` while the 16.4k-LOC hub server (`ManagedServer`, `ManagedAlarms`, `ManagedHistory`, `ManagedAuditStore`, `CodeDoctorManaged*`) lives inside `internal/component/plugin/server/`, forcing `internal/component/managed` to import `plugin/server` for 65 fleet symbols.
   - **After:** The hub server lives in `internal/component/managed/hub/` right beside the edge client, with zero dependency on `plugin/server`.

3. **Offline declaration validation & BGP bus-graph compilation:**
   - **Before:** `plugin/conformance`, `aihelp`, `config/schema/cli`, `bgp/config`, and `bgp/reactor` all import the live `plugin/server` package to call `JudgeDeclaration`, `SchemaRegistry`, `CompileBus`, or `BuildDeliveryGraph`.
   - **After:** Offline validation and schema callers import `internal/component/plugin/stage1`; BGP bus-graph callers import `internal/component/plugin/busgraph`.

4. **Internal concurrency inside `plugin/server`:**
   - **Before:** `Server` exposes 119 flat fields and 27 sync primitives (`16 sync.Mutex`, `2 sync.RWMutex`, `4 sync.Once`, `2 sync.Map`, `2 sync.WaitGroup`, `1 txLock`) accessible from all 187 files.
   - **After:** Cohesive subsystems inside `plugin/server` (`reloadCoordinator`, `removalTracker`, `routeInstallTable`, `doctorWorkerPool`, `drainTracker`, `driftRegistry`) own private mutexes and expose narrow methods.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Split `reload`, `startup`, and `dispatch` into separate packages too | Field-sharing analysis shows `reload` shares 18/23 `Server` fields with `lifecycle` and `dispatch`, and `dispatch` shares 11/18. Splitting them across package boundaries would force artificial callback interfaces and risk import cycles for little fan-in gain; internal lock encapsulation solves the real coupling problem cleanly |
| Place the command dispatcher under `internal/component/command/dispatch` instead of `internal/component/plugin/dispatch` | `internal/component/command` is kept pure and owner-agnostic (no `aaa`, `config`, `plugin/process`, or `busgraph` imports). Placing `dispatch` under `internal/component/plugin/` keeps `command/` pure and aligns with sibling host infrastructure (`plugin/registry`, `plugin/process`, `plugin/ipc`) |
| Leave `plugin/server` intact and only merge small `*_test.go` files | Merging test files reduces file count cosmetically but leaves the 127-package fan-in, the upside-down `managed` -> `plugin/server` dependency, the Section 19 boundary violation, and the 27 flat locks on `Server` completely unaddressed |
| Big-bang single-PR split of all 614 files at once | Too high conflict risk on a shared `main` checkout and mixes 1,379 doc-anchor updates across unrelated domains; four independent dependency-ordered extractions + one internal cleanup commit cleanly one slice at a time |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Target package path for the extracted command dispatcher & RPC registry | (a) `internal/component/plugin/dispatch` (recommended: keeps `internal/component/command/` pure and free of `plugin/process`/`aaa`/`busgraph`); (b) `internal/component/command/dispatch` | (a) approved as written (2026-12-26) |
| C-2 | Whether to extract `RegisterEngineOp` (`register_engine_op.go`) into a small `internal/component/plugin/engineop` leaf as part of Phase 4/5 or keep it in `plugin/server` | (a) Keep in `plugin/server` for now (recommended: only 3 packages — `firewall`, `sysrib`, `iface/cmd` — call it, and `EngineOperation.Handler` takes `*Server` directly); (b) Introduce a narrow runtime interface and extract `plugin/engineop` in Phase 5 | (a) approved as written (2026-12-26) |

## Implementation Steps

1. **Phase 1: Wiring & Fleet/Managed Hub Extraction (`internal/component/managed/hub`)**
   - Create `internal/component/managed/hub` with a `README.md` and move the 20 hub-side managed/fleet production files (`managed*.go`, `fleet_*.go`, `audit.go`, `register_alarms.go`, `register_hub_source_access.go`), their 24 test files, `CodeDoctorManaged*` codes, `managedPanics`, and `registerManagedReportReceivers`.
   - Replace the two `*Server`/`Dispatcher` call sites (`fleet_sample_sources.go`, `fleet_visibility.go`) with narrow injected interfaces, remove the accidental `fleetAuditOutcomeError` reuse in `interactive.go`, and rewire `internal/component/managed`, `internal/component/plugin/doctor`, `cmd/ze/hub`, and `internal/test/fixture`.
   - Update `docs/architecture/fleet-config.md`, `docs/architecture/fleet-alarms.md`, `docs/architecture/core-design.md`, and `internal/component/managed/README.md` anchors for moved files.
   - Tests: `internal/component/managed/hub`, `internal/component/managed`, `internal/component/plugin/doctor`, `cmd/ze/hub` managed tests, `./le doc check all`, `./le arch tier check`.
   - Commit Phase 1 as a standalone compiling increment.

2. **Phase 2: Bus Filter Compiler, Delivery Graph & Dissemination Extraction (`internal/component/plugin/busgraph`)**
   - Create `internal/component/plugin/busgraph` and move the pure bus filter compiler, tag interner, runtime tags, `CompiledBus`, `DeliveryGraph`, `DeliveryPeer`, and dissemination model/validator out of `plugin/server`, leaving thin `*Server` lifecycle wrappers (`SetBusConfig`, `UpdateDeliveryGraph`, participant filter workers) in `plugin/server`.
   - Move the 22 bus/delivery/dissemination test files to `plugin/busgraph`, rewire `bgp/config`, `bgp/reactor`, `bgp/plugins/cmd/peer`, `bgp/server`, `cmd/ze/hub`, and `plugin/server`.
   - Update `docs/architecture/api/architecture.md`, `docs/architecture/plugin/plugin-system.md`, and `internal/component/plugin/README.md` anchors for moved files.
   - Tests: `internal/component/plugin/busgraph`, `internal/component/bgp/config`, `internal/component/bgp/reactor`, `internal/component/plugin/server`, `test/plugin/bus-send-refusal-doctor.ci`, `./le doc check all`, `./le arch tier check`.
   - Commit Phase 2 as a standalone compiling increment.

3. **Phase 3: Offline Stage-1 Validation & Schema Registry Extraction (`internal/component/plugin/stage1`)**
   - Create `internal/component/plugin/stage1` and move `stage1_checks.go`, `stage1_commands.go`, `stage1_help.go`, `stage1_providers.go`, `stage1_schema.go`, pure cycle checks from `stage1_cycle.go`, `early_stage1.go`, `schema.go`, `external_roots.go`, and `external_schema_report.go` plus their unit tests.
   - Rewire `plugin.SetDeclarationJudge`, `internal/component/plugin/conformance`, `internal/component/aihelp`, `internal/component/config/schema/cli`, `internal/component/doctor`, and `plugin/server`.
   - Update `docs/architecture/plugin/plugin-system.md`, `docs/architecture/api/process-protocol.md`, and `internal/component/plugin/README.md` anchors for moved files.
   - Tests: `internal/component/plugin/stage1`, `internal/component/plugin/conformance`, `internal/component/aihelp`, `internal/component/config/schema/cli`, `internal/component/plugin/server`, `test/plugin/external-yang-command-argument.ci`, `./le doc check all`.
   - Commit Phase 3 as a standalone compiling increment.

4. **Phase 4: Command Dispatcher & RPC Registration Extraction (`internal/component/plugin/dispatch`)**
   - Inspect all 15 external production files touching `ctx.Server.<Method>` and define minimal runtime interfaces on `CommandContext` (implemented by `*server.Server`) so `plugin/dispatch` has zero import of `plugin/server`.
   - Move `command*.go`, `interactive*.go`, `handler.go`, `arg_*.go`, `provider_*.go`, `enricher.go`, `ensure.go`, `rpc_register.go`, `selector_keyword.go`, `unknown_command.go`, `streaming_only.go`, `plugin_command_*.go`, `incomplete.go`, `require_bgp.go`, `instance_command.go`, `read_preview.go`, `register_value_kind_plugin_name.go`, and their ~102 test files to `internal/component/plugin/dispatch`.
   - Update all ~85 command-registering packages using AST-scoped import/qualifier rewrites (never bare token substitution), and update `internal/le/plugin/imports/pluginimports.go`, `internal/le/arch/operatorerror/operatorerror.go`, `internal/le/cli/dispatch`, `internal/le/cli/list`, and `internal/le/doc/yangcontract`.
   - Regenerate composition roots if needed (`./le plugin imports check`), add `TestPluginServerExternalImporterBudget`, and sweep moved doc anchors.
   - Tests: `internal/component/plugin/dispatch`, `internal/component/plugin/server`, `cmd/ze/hub`, `test/plugin/mcp-pipe-chain-applied.ci`, `test/plugin/interactive-command-external-plugin.ci`, `./le plugin imports check`, `./le arch operator-error check`, `./le arch tier check`, `./le doc check all`.
   - Commit Phase 4 as a standalone compiling increment.

5. **Phase 5: Internal `Server` Lock & State Encapsulation + Boundary Closure**
   - Group remaining flat fields and mutexes on `Server` (`server.go`) into cohesive, lock-owning sub-structs (`reloadCoordinator`, `removalTracker`, `routeInstallTable`, `doctorWorkerPool`, `drainTracker`, `driftRegistry`) with documented lock order and private mutexes.
   - Update `docs/architecture/core-design.md` Section 19, `ai/doors/system.md`, `ai/INDEX.md`, `internal/component/plugin/README.md`, and `internal/le/arch/tier/testdata/tier_non_engine_categories.txt`.
   - Tests: `internal/component/plugin/server` under `-race`, `test/reload/commit-transactional.ci`, `test/reload/tx-protocol-rollback.ci`, `./le arch tier check`, `./le doc check all`.
   - Commit Phase 5 as a standalone compiling increment.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1 through AC-6 is met and verified with its named tests and gates |
| Zero import cycles & fan-in drop | `managed/hub`, `plugin/busgraph`, `plugin/stage1`, and `plugin/dispatch` import zero symbols from `plugin/server`; external prod importers of `plugin/server` <= 35 |
| No compatibility shims or layering | Old symbols are moved, not aliased or re-exported from `plugin/server` (`ai/rules/no-layering.md`) |
| Safe AST-scoped import rewrites | No unrelated local variable named `server` was altered (`plan/journal/bulk-rename-corruption.md`) |
| Tooling gates track moved paths | `./le plugin imports check`, `./le arch operator-error check`, `./le arch tier check`, and `./le doc check all` all pass over the moved packages |
| Lock encapsulation | Phase 5 preserves lock ordering with zero races under `-race` in reload/restart/drain suites |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `internal/component/managed/hub` owns hub-side fleet server | `ls internal/component/managed/hub/` and `rg "internal/component/plugin/server" internal/component/managed/hub/` (0 hits) |
| `internal/component/plugin/busgraph` owns bus filter compiler & delivery graph | `ls internal/component/plugin/busgraph/` and `rg "internal/component/plugin/server" internal/component/plugin/busgraph/` (0 hits) |
| `internal/component/plugin/stage1` owns offline Stage-1 checks & schema registry | `ls internal/component/plugin/stage1/` and `rg "internal/component/plugin/server" internal/component/plugin/stage1/` (0 hits) |
| `internal/component/plugin/dispatch` owns command dispatcher & RPC registry | `ls internal/component/plugin/dispatch/` and `TestPluginServerExternalImporterBudget` passes (<= 35 prod importers of `plugin/server`) |
| `Server` locks encapsulated in sub-structs | Inspect `internal/component/plugin/server/server.go` and run `plugin/server` reload/restart/drain tests with `-race` |
| All gates and doc anchors green | `./le arch tier check`, `./le plugin imports check`, `./le arch operator-error check`, `./le doc check all` |

### Security Review Checklist
| Check | What to look for |
|-------|------------------|
| Authorization parity on command dispatch & fleet visibility | `fleet_visibility.go` and `Dispatcher.Dispatch` preserve fail-closed AAA authorization and explicit-authz audit recording after moving to `managed/hub` and `plugin/dispatch` |
| Per-client secret isolation on managed listener | `ManagedServer` listener authentication (`AuthenticateWithLookup`, per-block client lookup, handshake cap) moves verbatim with zero weakening |
| External plugin Stage-1 bounds & schema freeze | `stage1Checks` preserves exact check ordering, list/string bounds, and schema-change refusal when invoked from `plugin/stage1` |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Import cycle discovered mid-phase | Stop move, identify offending edge, invert via narrow interface or adjust phase ordering |
| Test fails for the wrong reason | Fix test import/setup without weakening assertions |
| Test fails on behavior mismatch | Re-read original producer in git HEAD and fix regression |
| Lint or `./le arch` gate failure | Fix inline; update `tier_non_engine_categories.txt` only with justified framework rationale |
| `./le doc check all` broken anchor | Sweep missed `<!-- source: -->` / `// Design:` anchor in the current phase |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- Putting `busgraph` (Phase 2) before `dispatch` (Phase 4) eliminates any need to invert `DeliveryGraph` lookups inside `command.go`, while `managed/hub` (Phase 1) has zero dependency on either.
- `reload`, `startup`, and `dispatch` inside `plugin/server` share too much `Server` state to split into separate packages cleanly; encapsulating their lock groups inside `plugin/server` achieves concurrency safety without circular interfaces.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Extract 4 subsystems (`managed/hub`, `plugin/busgraph`, `plugin/stage1`, `plugin/dispatch`) and keep `startup`/`reload`/`dispatch` together in `plugin/server` with internal lock encapsulation | Split all 8 clusters into separate packages; or leave package flat and only merge tests | Field-sharing audit proves the 4 extracted subsystems are nearly independent while startup/reload/dispatch share 11–18+ `Server` fields; this gives the maximum fan-in and LOC reduction without artificial callback soup |
| Place command dispatcher at `internal/component/plugin/dispatch` rather than `internal/component/command/dispatch` | `internal/component/command/dispatch` | Keeps `internal/component/command` pure and free of `plugin/process`, `aaa`, `config`, and `busgraph` dependencies |
| Order phases as `managed/hub` -> `busgraph` -> `stage1` -> `dispatch` -> internal lock encapsulation | Move `dispatch` first | Ensures a strictly acyclic DAG at every intermediate commit so `dispatch` can import `busgraph` directly |

## Known Limitations
- `RegisterEngineOp` (`register_engine_op.go`) remains in `plugin/server` unless Choice C-2 selects extracting it, because `EngineOperation.Handler` takes `*Server` directly and only 3 component packages (`firewall`, `sysrib`, `iface/cmd`) register engine operations.
- Decomposing `internal/component/bgp/reactor` (1,444 files) is tracked separately in `plan/post-release/engineering/spec-reactor-split.md`.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-6 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied: lint fixed rather than disabled, the focused check for the changed behavior run once with its OUTPUT PASTED, and any red named with the one-line reason it is scaffolding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/engineering/spec-plugin-server-split.md` only, in the same `./le commit create` script (commit A preserves the spec in history)
