# Spec: docs-read-before-authoring

| Field | Value |
|-------|-------|
| Status | done |
| Scope | tooling \| docs |
| Priority | P3 |
| Subsystem | evidence |
| Release reason | Release-independent developer tooling and documentation structure work; no implemented product feature fails to work as advertised without it. |
| RFC gaps | - |
| Depends | - |
| Phase | 8/8 |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-13 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Agents forget to link code, documentation, and design, which leads them to redesign subsystems from scratch beside or over existing mechanisms.

Two earlier findings and Thomas's 2026-12-13 structural direction drive this spec (folding in `plan/post-release/engineering/spec-code-can-land-with-no-design-doc.md`):

1. **Missing documentation home (2026-08-09, `spec-code-can-land-with-no-design-doc`):** A new package, component, plugin, or subsystem can land with zero `docs/architecture/` coverage while every gate reports green. The single class-b check only saw `plugin/registry.All` and missed plugins registering CLI roots through `command/registry.RegisterRoot`.
2. **Unread and unverified design docs (2026-10-17, Thomas dictated):** "you need to correctly document all the subsystems and make sure you are forced to read the documentation before authoring any plan, etc." An agent claimed a stdin functional-test DUT ran with no store (contradicting `docs/functional-tests.md`), and `docs/architecture/api/update-syntax.md` claimed per-NLRI overrides the parser does not accept.
3. **Structural gap observed 2026-12-13 (Thomas):** Existing read gates only require reading `ai/doors/` and the `## Design decisions` table of linked pages — never the body of the subsystem's design document. Because 301 of 342 `docs/architecture/` pages carry no `## Design decisions` section, 4,694 of 8,434 Go files with `// Design:` headers and 1,046 Go files with no `// Design:` header trigger zero architecture-doc reads. Meanwhile, 982 Go files point only to the catch-all `docs/architecture/core-design.md`, and 0 directories under `internal/` carry a local `README.md` index telling humans and agents what to read before editing.

This spec unifies the structure and enforcement into five parts approved by Thomas:

| # | Part | What it delivers |
|---|------|------------------|
| 1 | Local subsystem `README.md` in code | Each subsystem root (`internal/component/<name>/`, `internal/plugins/<name>/`, `internal/component/bgp/plugins/<name>/`, plus `internal/core/README.md` and major core subsystems) holds a concise `README.md` visible to both humans in git and agents entering code: what the subsystem owns, its **primary design document** under `docs/architecture/`, its **"What to read before editing"** table (cross-cutting docs, digests, RFC summaries, patterns, rules), and a 1-line package map. |
| 2 | Dedicated primary design doc per subsystem under `docs/architecture/` + preserved many-to-many graph | Full human-readable design documents stay in one place under `docs/architecture/`. Every subsystem owns one dedicated primary design document there (never falling back to catch-all `core-design.md`). Many-to-many cross-cutting links (`// Design:`, `<!-- source: -->`, `ai/CODE-TO-DOCS.md`, `ai/DOCS-TO-CODE.md`) remain intact for deep cross-cutting research. |
| 3 | Documented reading protocol | One explicit, ordered **"How an agent reads before working"** sequence documented in `ai/INSTRUCTIONS.md` (synced to `AGENTS.md`), `ai/rules/documentation.md`, and `docs/contributing/navigating-the-code.md`, covering session rules, `ai/doors/system.md`, `<subsystem>/README.md`, the primary `docs/architecture/` design doc and cross-cutting context, producing code via `./le go symbols list` and `gopls`, and surface rules. |
| 4 | Mechanical read and coverage enforcement (Claude Code + Antigravity) | The native hook runtime (`internal/le/hookruntime`) enforces that code edits, `plan/` writes, and subagent spawns (`Task|Agent` and `invoke_subagent`) have read the subsystem's `README.md`, its primary `docs/architecture/` design doc (even when it has no `## Design decisions` section), and every declared `// Design:` page. `./le doc check hierarchy` and `./le doc coverage check` refuse any new undocumented subsystem, missing `README.md`, or undocumented file (including plugins registering via `command/registry.RegisterRoot`) from day one through a shrink-only baseline. |
| 5 | Subsystem audit and rollout | Keep `ai/doors/system.md` and the 15 coarse group doors during this rollout (retiring coarse group doors waits for a later spec once subsystem coverage is complete). Existing gaps warn under the shrink-only baseline until the audit clears them, at which point hooks switch globally to blocking with no code change. |

## Measured Gap (Historical 2026-10-17 and Current 2026-12-13)

| Metric | 2026-10-17 | 2026-12-13 |
|--------|------------|------------|
| Production non-test Go files under `internal/` without `// Design:` | 660 (repo-wide) | 1,046 of 9,480 (11.0%) |
| `// Design:` links pointing to missing files | 86 | 74 |
| `// Design:` links pointing to catch-all `docs/architecture/core-design.md` | 791 | 982 of 8,499 (11.6%) |
| `docs/architecture/` pages without `## Design decisions` (triggering 0 section reads) | unmeasured | 301 of 342 (88.0%) |
| `docs/architecture/` pages without `<!-- source: -->` anchor | unmeasured | 47 of 342 (13.7%) |
| Subsystem `README.md` files under `internal/` | 0 | 0 |
| Subsystems under `internal/component/` / `internal/plugins/` / `internal/component/bgp/plugins/` with no direct `docs/architecture/` name match | unmeasured | 29 of 47 / 54 of 71 / 29 of 30 |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform-wide invariants every change obeys
  → Constraint: every new check registers in existing native registries (`nativeHookActions`, `leroot.RegisterActions`); no product component imports `internal/le`
- [ ] `ai/doors/le-tooling.md` - boundaries and traps for `internal/le` hooks and doc gates
  → Constraint: a hook refusal runs in every concurrent session; false refusals or panics block all sessions, and verdicts must be host-independent
- [ ] `docs/architecture/README.md` - page format for `## Design decisions` and `## Facts`
  → Constraint: full human-readable design docs stay under `docs/architecture/`; `## Design decisions` rows change only with Thomas
- [ ] `docs/contributing/navigating-the-code.md` - how symbol tools and derived indexes (`ai/CODE-TO-DOCS.md`, `ai/DOCS-TO-CODE.md`, `ai/PACKAGE-MAP.md`) work
  → Constraint: derived indexes are untracked and invalidated on `Write`/`Edit`; hooks MUST call the in-process producer (`internal/le/doc/index`), never parse rendered `ai/CODE-TO-DOCS.md`
- [ ] `.claude/hooks/README.md` - wiring, check tables, and marker files for `internal/le/hookruntime`
  → Constraint: `hookTableProblems` (`internal/le/ai/rules/hooktable.go`) checks every registered check in `nativeHookActions` against `.claude/hooks/README.md` and `// ze point:` bindings
- [ ] `docs/contributing/spec-workflow.md` - spec derivation (`./le spec design documents`) and design approval
  → Constraint: `./le spec design documents` derives every page a spec's `## Subsystems changed` directories reach; a derived design page carrying no `## Design decisions` section currently owes no row or read
- [ ] `docs/contributing/running-commands.md` - session identity, `AgentFingerprint`, and per-agent markers
  → Constraint: per-agent read markers use `lepath.AgentFingerprint(session, agent)` under `tmp/session/` so a parent read never satisfies a subagent and the session reaper cleans them
- [ ] `ai/rules/documentation.md` - documentation-first and doc-currency directives
  → Constraint: reading pages before investigation and updating docs in the same change are blocking directives
- [ ] `ai/rules/user-facing-errors.md` - refusal text contract
  → Constraint: every refusal states what is wrong, why, and the exact fix command on its own line, with ANSI color disabled when `slogutil.UseColor` says so

**Key insights:**
- `internal/le/doc/consistency/decisions.go` (`DesignHeader`) is now the single `// Design:` parser used by `docindex`, `docconsistency`, `speccitation`, and `hookruntime`.
- `internal/le/doc/wiring/hierarchy.go` (`le doc check hierarchy`) already checks `door-targets`, `docs/` and `nonDocsIndexTrees` `README.md` coverage, `readme-links`, `root-reachability`, and `index-paths` — extending it for subsystem code `README.md` files avoids a second hierarchy checker.
- `internal/le/hookruntime/antigravity.go` already translates Antigravity JSON payloads (`read_file`, `write_file`, `edit_file`, `run_command`, `invoke_subagent`) onto the same `hookruntime` check chain as Claude Code, so wiring `pretool-agent` in both `.claude/settings.json` and `.agents/hooks.json` enforces both harnesses through one Go implementation.
- `internal/le/hookruntime/sectionread.go` (`recordSectionRead`) already records reads of markdown pages via `readrecord.RecordRead`, and `readgate.go` (`documentReadMarker`) records whole-file reads per checkout and per agent fingerprint.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/hookruntime/runtime.go` - `nativeHookActions` dispatches `pretool-bash`, `pretool-writeedit`, `posttool-writeedit`, `posttool-bash` through ordered checks
- [ ] `internal/le/hookruntime/lifecycle.go` - `hookSessionStart`, `hookSubagentContext`, and `hookSourceRead` record whole-file markers for gated docs (`styleGuidePath`, `ai/doors/*.md`) and markdown section spans
- [ ] `internal/le/hookruntime/readgate.go` - `gatedDocument`, `gatedCheckout`, and `documentReadMarker` restrict whole-file read markers to `docs/contributing/ze-go-style.md` and `ai/doors/*.md`
- [ ] `internal/le/hookruntime/sectionread.go` - `recordSectionRead`, `editedFilePages`, `specDesignPages`, and `unreadSections` require reading only `## Design decisions` sections; pages without that heading owe zero reads
- [ ] `internal/le/hookruntime/writeedit.go` - `writeDesignEvidence`, `writeStyleGuideRead`, and `writeDesignDoorsRead` enforce source reads, style guide reads, doors, and `## Design decisions`
- [ ] `internal/le/hookruntime/specdoors.go` - `writeSpecDoorsRead` enforces doors and `## Design decisions` on spec writes
- [ ] `internal/le/hookruntime/specmechanisms.go` - `writeSpecMechanisms` checks structural presence of `## Existing Mechanisms` and `## Subsystems changed`
- [ ] `internal/le/hookruntime/antigravity.go` - translates Antigravity `SessionStart`, `PreToolUse`, `PostToolUse`, and `Stop` envelopes onto `hookruntime.Payload`, including `invoke_subagent` mapped to tool `Agent`
- [ ] `internal/le/hookruntime/bash.go` - `bashDocumentRead` records plain `cat`/`nl` prints of gated documents; `bashGovernedWrite` refuses shell writes to `plan/` and `ai/rules/`
- [ ] `internal/le/hookruntime/postwrite.go` - `postFormatGo` and `postInvalidateDerived` invalidate derived indexes on `Write`/`Edit`
- [ ] `internal/le/doc/readrecord/readrecord.go` - `WholeReadMarker`, `SectionMarker`, `RecordRead`, and `SessionDir` own per-agent markdown read records under `tmp/session/` for hooks and `le spec design judge`
- [ ] `internal/le/doc/index/docstocode.go` - builds unified bidirectional edges from Go `// Design:` headers and doc `<!-- source: -->` anchors
- [ ] `internal/le/doc/index/codetodocs.go` - scans `<!-- source: -->` anchors across `anchorDirs` and merges `// Design:` edges
- [ ] `internal/le/doc/consistency/consistency.go` - `checkDesignRefs` emits `SeverityWarn` (non-blocking) for missing `// Design:` headers and `SeverityError` for missing targets
- [ ] `internal/le/doc/wiring/hierarchy.go` - `le doc check hierarchy` checks `docs/` and `nonDocsIndexTrees` `README.md` coverage and links, but does not inspect subsystem code directories under `internal/`
- [ ] `internal/le/doc/wiring/designrefs.go` - checks broken `// Design:` targets in tracked Go files
- [ ] `internal/le/doc/wiring/checks.go` - runs `docwiring` checks under `./le doc check all`
- [ ] `internal/le/spec/citation/anchors.go` - `DeclaredDesignDocuments` and `BulletPaths` resolve design references for specs
- [ ] `internal/le/spec/design/documents.go` - `derive` marks a derived page `OwesRow` only when it carries a `## Design decisions` row or is missing
- [ ] `internal/le/spec/mechanisms/specmechanisms.go` - checks `## Existing Mechanisms` has at least one table row

**Behavior to preserve:**
- All 15 coarse `ai/doors/*.md` files and `ai/doors/system.md` stay active and enforced during this rollout (retiring coarse group doors is deferred to a later spec).
- Every existing check in `nativeHookActions`, its order, and its verdicts (`writeDesignEvidence`, `writeStyleGuideRead`, `writeDesignDoorsRead`, `writeSpecDoorsRead`, `writeSpecMechanisms`).
- The many-to-many cross-cutting graph: `// Design:` headers, `<!-- source: -->` anchors, `./le doc index update`, `./le doc index check`, `ai/CODE-TO-DOCS.md`, and `ai/DOCS-TO-CODE.md`.
- Full human-readable design documents remain in one place under `docs/architecture/`.
- `docs/architecture/README.md` page format and owner-terminal gate for modifying or deleting `## Design decisions` rows.

**Behavior to change:**
- Every subsystem root directory (`internal/component/<name>/`, `internal/plugins/<name>/`, `internal/component/bgp/plugins/<name>/`, plus `internal/core/README.md` and major core subsystems) carries a local `README.md` naming its primary `docs/architecture/` design document, its "What to read before editing" list, and its packages.
- Every subsystem owns one dedicated primary design document under `docs/architecture/` (not catch-all `docs/architecture/core-design.md`).
- `ai/INSTRUCTIONS.md` (synced to `AGENTS.md`), `ai/rules/documentation.md`, and `docs/contributing/navigating-the-code.md` document one explicit 6-step "How an agent reads before working" protocol.
- A per-context read ledger (`tmp/session/.doc-read-<fingerprint>`) records every `Read` / `read_file` or plain Bash print of a tracked `.md` file (including subsystem `README.md` files and `docs/architecture/` pages).
- Pre-edit hooks (`writeDocsCovered`, `writeDocsRead`), spec derivation (`./le spec design documents`), and subagent spawn hooks (`pretool-agent` wired in `.claude/settings.json` and `.agents/hooks.json`) require reading the subsystem `README.md`, its primary `docs/architecture/` design document (even with no `## Design decisions` table), and declared `// Design:` pages.
- `./le doc check hierarchy` validates subsystem code `README.md` presence, required sections, and link targets, and `./le doc coverage check` (including CLI-root plugins via `command/registry.RegisterRoot`) refuses any new undocumented subsystem or file from day one via a shrink-only baseline.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Design doors and `readgate.go` | `ai/doors/README.md`, `internal/le/hookruntime/readgate.go` (`gatedDocument`, `documentReadMarker`) | Blocks code and spec edits until `ai/doors/system.md`, the covering coarse door, and `ze-go-style.md` are read whole | Extends: keeps `system.md` and coarse doors active now, and adds per-context read tracking for subsystem `README.md` and primary/declared design docs |
| Section read gate | `internal/le/hookruntime/sectionread.go` (`recordSectionRead`, `editedFilePages`, `unreadSections`) | Records markdown reads and blocks edits only when a linked page's `## Design decisions` section is unread; pages without that heading owe nothing | Extends: shares the read-recording path so opening a subsystem `README.md` and its primary `docs/architecture/` page is enforced even when no `## Design decisions` section exists |
| Per-agent read record store | `internal/le/doc/readrecord/readrecord.go` (`WholeReadMarker`, `SectionMarker`, `RecordRead`, `SessionDir`) | Owns per-agent markdown read markers and section digests under `tmp/session/` keyed by checkout and `AgentFingerprint` | Extends: hosts the per-agent `.doc-read-<fingerprint>` page-read ledger naming and helpers alongside existing whole-read and section markers so hooks and `doc coverage path` share one declaration |
| Unified code/doc edge graph | `internal/le/doc/index/docstocode.go` (`Build`), `codetodocs.go` (`AnchoredDocumentsByPath`) | Merges Go `// Design:` headers and doc `<!-- source: -->` anchors into bidirectional maps and renders `ai/CODE-TO-DOCS.md` and `ai/DOCS-TO-CODE.md` | Extends: adds subsystem `README.md` primary-design-doc resolution and exposes shared producers consumed by `internal/le/doc/coverage` |
| Documentation hierarchy check | `internal/le/doc/wiring/hierarchy.go` (`le doc check hierarchy`) | Validates `door-targets`, `docs/` and `nonDocsIndexTrees` `README.md` coverage and links, and `ai/INDEX.md` paths | Extends: adds subsystem code `README.md` coverage, structure, and primary-doc target checks under the existing hierarchy gate |
| Design-ref consistency check | `internal/le/doc/consistency/consistency.go` (`checkDesignRefs`, `DesignHeader`) | Parses `// Design:` headers and warns on missing headers; errors on broken targets | Extends: shares `DesignHeader` with coverage checks so new undocumented Go files fail the shrink-only baseline at commit |
| Spec design derivation | `internal/le/spec/design/documents.go` (`derive`, `owedPage`) | Derives design pages from `## Subsystems changed`, requiring a table row only for pages carrying `## Design decisions` | Extends: includes each declared subsystem's `README.md` and primary `docs/architecture/` design doc in the derived page list (so the spec-edit read gate enforces reading them) while preserving `owes-row` semantics unchanged |
| Antigravity hook adapter | `internal/le/hookruntime/antigravity.go` (`translateAntigravityPayload`, `runAntigravityPreToolUse`) | Translates Antigravity `read_file`, `write_file`, `edit_file`, `run_command`, and `invoke_subagent` payloads onto `hookruntime` | Extends: wires `PreToolUse invoke_subagent` in `.agents/hooks.json` to `pretool-agent` so both Claude Code and Antigravity run the same checks |
| Navigation and startup instructions | `ai/INSTRUCTIONS.md`, `ai/rules/documentation.md`, `docs/contributing/navigating-the-code.md` | Lists maps, `gopls` commands, and derived-index rules without one ordered pre-work reading protocol | Extends: adds the explicit 6-step "How an agent reads before working" protocol in `ai/INSTRUCTIONS.md` and `docs/contributing/navigating-the-code.md` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "A feature registers from `init()` in its own `register.go` and is discovered." | agrees | `./le doc coverage` and `pretool-agent` register through `leroot.RegisterActions` and `nativeHookActions`; subsystem inventories derive from tracked directories and plugin/command registries |
| `ai/doors/le-tooling.md` | Boundaries | the door covering `internal/le/*` | "The package sits at the path its command name predicts" | agrees | `./le doc coverage` lives in `internal/le/doc/coverage/register.go` (matching `directoryFor("doc coverage") == "doc/coverage"`, with a blank import in `internal/le/register.go`) and `./le ai hooks pretool-agent` in `internal/le/ai/hooks/` |
| `docs/architecture/README.md` | Page format | anchored to `internal/le/doc/consistency/consistency.go` | "Thomas's decisions about the subject such a page documents are written on that page, in one section, and nowhere else" | agrees | Full design docs and their `## Design decisions` / `## Facts` tables remain under `docs/architecture/`; code `README.md` files are thin local indexes pointing to them |
| `docs/contributing/navigating-the-code.md` | Which index answers which question | a page this spec modifies | "The symbol routes answer what code IS. The documentation hierarchy and derived indexes answer what it is FOR." | agrees | Adds the explicit 6-step reading order and subsystem `README.md` layer while preserving symbol routes and derived indexes |
| `docs/contributing/spec-workflow.md` | The two sections a design owes | a page this spec modifies | "a page that carries a decision row owes one, because each of its decision rows owes a verdict, and a page with none owes no row, so the table gives it one only for a section the design relies on or departs from." | agrees | `./le spec design documents` includes each declared subsystem's `README.md` and primary design doc in the derived page list for the spec-edit read gate while preserving `owes-row` unchanged (a decision-less page still owes no boilerplate row in `## Design documents`) |
| `docs/contributing/spec-workflow.md` | Design decisions | a page this spec modifies | "A change to an approved design that only writes in a choice Thomas himself made" | agrees | Extending `derive` to include subsystem `README.md` and primary design docs preserves design-approval carry-over unchanged |
| `docs/contributing/running-commands.md` | Design decisions | a page this spec modifies | "keeps its temp dirs in one directory on the drive that holds the per-user cache: `<cache home>/zt`" | agrees | The read ledger lives under `tmp/session/` beside existing hook markers and does not alter `GOTMPDIR` or `<cache home>/zt` |
| `docs/contributing/running-commands.md` | Design decisions | a page this spec modifies | "The age floor below which the store trim and `./le scratch clean` never remove a build cache entry, whatever the budget, is 90 minutes." | agrees | This spec touches no cache cleaner or build-cache age floor |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | Tooling-only spec; does not touch kernel/VPP commit validation |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Tooling-only spec; does not touch data-plane mismatch verdicts |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Tooling-only spec; does not touch VPP firewall verification |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | Tooling-only spec; does not touch data-plane selectors |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration" | agrees | Tooling-only spec; does not touch BGP next-hop rewriting |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | Tooling-only spec; does not touch `policychain.Sets` |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | Tooling-only spec; does not touch BGP engine filter steps |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | Tooling-only spec; does not touch export-chain next-hop folding |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4" | agrees | Tooling-only spec; does not touch BGP next-hop address handling |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | Tooling-only spec; does not touch BGP next-hop origination rules |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head)" | agrees | Tooling-only spec; does not touch implied filter publication |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Tooling-only spec; does not touch daemon boot or service startup |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | Tooling-only spec; does not touch start-time VPP exclusion |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs" | agrees | Tooling-only spec; does not touch essential-service boot rules |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Tooling-only spec; does not touch plugin mandatory configuration |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Tooling-only spec; does not touch management-plane fallback |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | Tooling-only spec; does not touch BGP reactor locking |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | Tooling-only spec; does not touch BGP peer startup reporting |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Tooling-only spec; does not touch BGP neighbour retry |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Tooling-only spec; does not touch firewall YANG leaf-lists |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | Tooling-only spec; does not touch MPLS/RIB forwarding |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Tooling-only spec; does not touch authorization profiles |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/*` | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | Tooling-only spec; does not touch BGP prefix-lists |
| `docs/architecture/appliance/self-update.md` | Design decisions | anchored to `internal/le/hookruntime/writeedit.go` | "The automatic update is for Linux only. The appliance is immutable infrastructure." | agrees | Tooling-only spec; does not touch appliance updates or immutability |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Claude Code invokes `$CLAUDE_PROJECT_DIR/le ai hooks <action>` (`.claude/settings.json`) and Antigravity invokes `../le ai hooks <action>` (`.agents/hooks.json`) with JSON payloads on stdin (`tool_name`/`toolCall.name`, `tool_input`/`toolCall.args`, session/conversation identity).
- Developers and CI run `./le doc coverage ...`, `./le doc check hierarchy`, `./le doc check all`, `./le doc index check`, and `./le spec design documents`.

### Transformation Path
1. **Read recording:** `PostToolUse` on `Read` / `read_file` (`hookSourceRead`) and `PreToolUse` on `Bash` / `run_command` (`bashDocRead`) append every read tracked `.md` path (including `<subsystem>/README.md` and `docs/architecture/*.md`) to `tmp/session/.doc-read-<fingerprint>`.
2. **Subsystem & page resolution:** Given a target path (or paths extracted from `plan/` edits and subagent prompts), the coverage producer resolves: (a) the nearest enclosing subsystem `README.md`, (b) the primary `docs/architecture/` design document declared inside that `README.md`, (c) every existing page declared in the file's `// Design:` header lines (`docconsistency.DesignHeader`), and (d) cross-cutting anchor pages from `docindex.AnchoredDocumentsByPath` (listed as advisory context).
3. **Coverage & hierarchy check:** `./le doc check hierarchy` verifies every required subsystem directory carries a valid `README.md` whose primary design doc resolves under `docs/architecture/` (not catch-all `core-design.md`), and `./le doc coverage check` verifies every subsystem (including plugins registered via `plugin/registry.All` or `command/registry.RegisterRoot`) and every new file is covered against the shrink-only baseline `ai/doc-coverage-baseline.txt`.
4. **Hook verdict:** Required pages (subsystem `README.md` + primary design doc + declared `// Design:` pages) minus the context's read ledger; empty passes, non-empty emits `WARN:` (exit 1) while `ai/doc-coverage-baseline.txt` is non-empty and `BLOCKED:` (exit 2 / Antigravity `deny`) once the baseline is empty.
5. **Spec derivation & spec-edit read gate:** `./le spec design documents` includes each declared subsystem's `README.md` and primary `docs/architecture/` design document in its derived page list (keeping `owes-row` true only for pages with `## Design decisions` rows or missing pages, per `spec-workflow.md`), and the spec-edit read gate (`writeDocsRead` / `writeSpecDoorsRead`) requires reading those derived subsystem `README.md` and primary design docs before editing the spec even when they carry no `## Design decisions` section.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Harness (Claude Code / Antigravity) ↔ `le ai hooks` | Stdin JSON payload, exit code 0/1/2 (Claude) or JSON `decision`/`reason` (Antigravity) | Yes |
| `hookruntime` ↔ `docindex` / `docconsistency` | In-process Go call to shared producers; never parses rendered `ai/CODE-TO-DOCS.md` | Yes |
| `hookruntime` ↔ `tmp/session/` | Append-only per-agent ledger keyed by `lepath.AgentFingerprint` | Yes |
| `docwiring` / `docindex` ↔ plugin registries | Discovers plugins from both `plugin/registry.All` and `command/registry.RegisterRoot` alongside tracked directories | Yes |

### Changed-Wire Census

**Search evidence:** Searched `internal/le/hookruntime/`, `internal/le/ai/hooks/`, `.claude/settings.json`, and `.agents/hooks.json` for `PreToolUse`, `Task|Agent`, `invoke_subagent`, `pretool-`, and `Payload`; positive control `internal/le/hookruntime/antigravity.go` (`translateAntigravityPayload`) and `internal/le/hookruntime/runtime.go` (`nativeHookActions`). No product network wire format or daemon RPC changes; the only external protocol touched is the existing Claude Code and Antigravity hook JSON stdin/stdout envelope, which gains one new `PreToolUse` binding (`pretool-agent`) on existing `Task|Agent` and `invoke_subagent` events with no schema change.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Claude Code hook JSON envelope | writer | Claude Code harness configured by `.claude/settings.json` (`PreToolUse` matcher `Task\|Agent`) | Verified existing `PreToolUse` / `PostToolUse` entries in `.claude/settings.json` | Preserve existing envelope schema; add one `PreToolUse` entry for `pretool-agent` |
| Claude Code hook JSON envelope | reader | `internal/le/hookruntime/runtime.go` (`Run`, `nativeHookActions`) | Verified `Payload` JSON unmarshaling in `internal/le/hookruntime/runtime.go` | Preserve all existing fields; register `pretool-agent` check reading `tool_input.prompt` |
| Antigravity hook JSON envelope | writer | Antigravity harness configured by `.agents/hooks.json` (`PreToolUse` matcher `invoke_subagent`) | Verified existing `PreToolUse` / `PostToolUse` entries in `.agents/hooks.json` | Preserve existing envelope schema; add one `PreToolUse` entry for `pretool-agent` |
| Antigravity hook JSON envelope | reader | `internal/le/hookruntime/antigravity.go` (`parseAntigravityPayload`, `translateAntigravityPayload`) | Verified `invoke_subagent` maps to tool `Agent` in `antigravity.go` | Preserve all existing tool translations; copy `args["Prompt"]` into `ToolInput["prompt"]` |

### Integration Points
- `nativeHookActions` (`internal/le/hookruntime/runtime.go`) - registers `writeDocsCovered`, `writeDocsRead`, `bashDocRead`, and `pretool-agent` (`agentDocsRead`)
- `hookSourceRead` (`internal/le/hookruntime/lifecycle.go`) - appends tracked `.md` reads (including `<subsystem>/README.md`) to the per-context read ledger
- `translateAntigravityPayload` (`internal/le/hookruntime/antigravity.go`) - copies `invoke_subagent` `Prompt` argument into `ToolInput["prompt"]` so `agentDocsRead` works identically on Antigravity
- `docindex` (`internal/le/doc/index/`) - owns shared subsystem `README.md` primary-doc resolution and code/doc edge producers
- `doccoverage` (`internal/le/doc/coverage/`, blank-imported in `internal/le/register.go`) - owns the `./le doc coverage` command registration, coverage producer, and shrink-only baseline check
- `readrecord` (`internal/le/doc/readrecord/`) - owns the per-agent `.doc-read-<fingerprint>` ledger path and helpers beside existing whole-read and section read records
- `docwiring` (`internal/le/doc/wiring/hierarchy.go`) - extends `le doc check hierarchy` to validate subsystem code `README.md` presence, required headings, and primary design doc links
- `specdesign` (`internal/le/spec/design/documents.go`) - extends `derive` so every declared subsystem's `README.md` and primary `docs/architecture/` design doc appear in the derived page list for the spec-edit read gate while preserving `owes-row` unchanged
- `ai/INSTRUCTIONS.md`, `ai/rules/points/documentation/`, `docs/contributing/navigating-the-code.md` - publish the 6-step "How an agent reads before working" protocol

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Hooks call `docindex` and `docconsistency.DesignHeader` in-process; never parse rendered `ai/CODE-TO-DOCS.md` |
| No unintended coupling (components stay isolated) | Yes | Changes stay in `internal/le`, docs, rules, and harness hook configs; no product component imports `internal/le` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends `docconsistency.DesignHeader`, `docwiring` hierarchy check, `hookruntime` check chain, and `antigravity.go` adapter |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Developer tooling and documentation, no packet/wire hot path |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them | Yes | `./le doc coverage` registers in `internal/le/doc/coverage/register.go` (blank-imported in `internal/le/register.go`); new checks register in `nativeHookActions` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name | Yes | Subsystem list is derived from tracked directories under `internal/component/`, `internal/plugins/`, `internal/component/bgp/plugins/`, `internal/core/`, plus `plugin/registry.All` and `command/registry.RegisterRoot`; hook coverage checks derive from `nativeHookActions` |

## Design

### 1. Local subsystem `README.md` in code (human + agent index)

Every required subsystem directory holds a short `README.md` visible on GitHub, in editors, and to agents opening code. Full design prose stays in `docs/architecture/`.

| Required directory scope | Rule |
|--------------------------|------|
| `internal/component/<name>/` (47) | Every immediate child directory owes its own `README.md` and a dedicated primary design doc under `docs/architecture/` |
| `internal/plugins/<name>/` (71) | Every immediate child directory owes its own `README.md` and a dedicated primary design doc under `docs/architecture/` |
| `internal/component/bgp/plugins/<name>/` (30) | Every immediate child directory owes its own `README.md` and a dedicated primary design doc under `docs/architecture/` |
| `internal/core/` | `internal/core/README.md` covers small leaf helpers; major core subsystems (`bgp`, `rib`, `statestore`, `dnsserver`, `smart`) carry their own `<subsystem>/README.md` |
| Sub-packages below a subsystem root | Inherit their nearest enclosing subsystem `README.md` (no boilerplate `README.md` in leaf helper folders) |

Required structure of every subsystem `README.md` (validated by `./le doc check hierarchy`):

| Section | Required content | Validation |
|---------|------------------|------------|
| `# <Subsystem> (<path>)` + 1–3 sentence summary | What this subsystem owns and does not own | Non-empty H1 and summary |
| `## Primary design document (read first)` | Exactly one backticked or markdown-linked path under `docs/architecture/` (not catch-all `docs/architecture/core-design.md`) | File exists on disk under `docs/architecture/` and is not `core-design.md` |
| `## What to read before editing` | Table (`Document`, `Why`) naming cross-cutting docs, digests, RFC summaries, patterns, and rules relevant to this subsystem | Every named path resolves on disk; preserves many-to-many cross-cutting research |
| `## Packages here` | 1-line description per package in this subtree | Every non-test sub-package listed or covered by root entry |

### 2. Dedicated primary design doc under `docs/architecture/` + preserved many-to-many graph

- Every subsystem's primary design document lives under `docs/architecture/` so humans find all architecture docs in one place.
- Catch-all `docs/architecture/core-design.md` remains a cross-cutting system document and never satisfies a subsystem's primary design document requirement.
- Existing `// Design:` headers, `<!-- source: -->` anchors, `ai/CODE-TO-DOCS.md`, and `ai/DOCS-TO-CODE.md` stay intact so cross-cutting contracts (such as `process-protocol.md`, `transaction-protocol.md`, `feature-gates.md`) remain discoverable from every participating package.

### 3. Documented "How an agent reads before working" protocol

One short, explicit 6-step reading sequence published in `ai/INSTRUCTIONS.md` (synced to `AGENTS.md`), bound in `ai/rules/points/documentation/`, and expanded with tool details in `docs/contributing/navigating-the-code.md`:

| Step | Surface to open | Purpose |
|------|-----------------|---------|
| 1 | Session rules (`AGENTS.md`, `ai/META-DECISIONS.md`, `ai/rules/CORE.md`, `ai/rules/TRIGGERS.md`) | Hard bans, standing owner rulings, and routed-rule triggers (read explicitly on non-include harnesses such as Antigravity and Codex) |
| 2 | `ai/doors/system.md` (and covering coarse door during rollout) | Platform-wide contracts: process boundary, `pkg/` public API, compile tags, registration |
| 3 | Nearest enclosing `<subsystem>/README.md` | Subsystem ownership, primary `docs/architecture/` design doc, "What to read before editing" list, and local package map |
| 4 | Primary `docs/architecture/` design doc + relevant cross-cutting docs (and `grep` of `ai/CODE-TO-DOCS.md` / `ai/DOCS-TO-CODE.md` when researching cross-cutting impact) | Existing architecture, existing mechanisms, `## Design decisions` (`It forbids`), and `## Facts` — prevents self-redesign |
| 5 | Producing code via `./le go symbols list path <file>` and `gopls`, then targeted source reads | Verifies current implementation against the design doc before proposing any change |
| 6 | Matching rows of `ai/rules/TRIGGERS.md`, matching section of `ai/META-DECISIONS-SITUATIONAL.md`, and `docs/contributing/ze-go-style.md` before first Go edit | Surface-specific constraints (Go, YANG, CLI, tests, protocols) |

### 4. Covering pages for a path

| Path class | Required pages (must be in read ledger) | Advisory pages (listed in verdict) |
|------------|-----------------------------------------|------------------------------------|
| Production `.go` | Enclosing subsystem `README.md`, its declared primary `docs/architecture/` design doc, plus every existing page named by the file's `// Design:` header (`docconsistency.DesignHeader`) | Additional `<!-- source: -->` anchor pages from `AnchoredDocumentsByPath` |
| `doc.go` | Enclosing subsystem `README.md`, its primary design doc, and union of package production files' `// Design:` pages | Anchor pages for exact path or own directory |
| `_test.go` | Enclosing subsystem `README.md`, its primary design doc, and same-stem production file's `// Design:` pages (or package union if none) | Anchor pages as above |
| Generated `.go` | None required (`writeGenerated` already refuses edits) | - |
| `.yang`, `.ci`, `.et`, `.wb`, `.sh`, `.templ` | Enclosing subsystem `README.md` and primary design doc (when under a subsystem tree), plus exact/own-directory anchor pages or nearest enclosing package's `// Design:` pages | Additional anchor pages |
| Directory or path named in `plan/` or subagent prompt | Subsystem `README.md`, primary design doc, and declared `// Design:` pages for each existing path (or nearest existing ancestor for paths to create) | Additional anchor pages |

A file is **covered** when it has an enclosing subsystem `README.md` pointing to a valid dedicated primary `docs/architecture/` doc AND either a valid `// Design:` header or an exact/own-directory anchor. An ancestor anchor in `docs/` alone never covers a file.

### 5. Read ledger and hooks (Claude Code + Antigravity)

| Aspect | Specification |
|--------|---------------|
| Ledger path | `tmp/session/.doc-read-<fingerprint>` keyed by `lepath.AgentFingerprint(session, agent)` |
| Recorded reads | `PostToolUse` on `Read` / `read_file` (`hookSourceRead`) for any tracked `.md` path (including `<subsystem>/README.md` and `docs/architecture/*.md`), plus `PreToolUse` on `Bash` / `run_command` (`bashDocRead`) for plain `cat`, `sed -n`, `head`, or `tail` of a tracked `.md` path |
| Not counted | `grep`, `rg`, piped stages, or paths outside the checkout; parent reads never satisfy subagent contexts |
| `writeDocsCovered` (`pretool-writeedit`) | Refuses (or warns while baseline non-empty) a code edit whose subsystem lacks `README.md` or primary design doc, or whose file has no covering page |
| `writeDocsRead` (`pretool-writeedit`) | Refuses (or warns while baseline non-empty) a code edit or `plan/` edit until the required subsystem `README.md`, primary `docs/architecture/` design doc, and declared `// Design:` pages are in the ledger |
| `agentDocsRead` (`pretool-agent`) | Wired in `.claude/settings.json` (`Task\|Agent`) and `.agents/hooks.json` (`invoke_subagent`); requires spawner to have read the required pages AND to name them in the brief prompt (D-3) |
| Spec derivation (`./le spec design documents`) | Includes every declared subsystem's `README.md` and primary `docs/architecture/` design doc in the derived page list so the spec-edit read gate enforces reading them even with no `## Design decisions` section, while keeping `owes-row` unchanged per `spec-workflow.md` |

### 6. Rollout switch and shrink-only baseline

- `ai/doc-coverage-baseline.txt` (generated by `./le doc coverage baseline write`) holds the shrink-only list of pre-existing uncovered subsystems and files.
- **From day one (D-4):** `./le doc coverage check` (run by `./le doc index check` and `./le doc check all`) refuses any NEW undocumented subsystem, missing `README.md`, CLI-root plugin absent from documentation, or new uncovered file not present in the baseline at `HEAD`, and refuses baseline growth or stale entries that are now covered.
- **Hook switch (D-6):** While `ai/doc-coverage-baseline.txt` lists any entry, the new hook checks emit `WARN:` (exit 1 on Claude, advisory on Antigravity). Once the audit clears the baseline to empty, the hooks automatically enforce `BLOCKED:` (exit 2 / `deny`) with no code change.
- **Coarse doors (D-9):** `ai/doors/system.md` and the 15 coarse group doors remain active and unchanged throughout this rollout; retiring coarse group doors after coverage completes is deferred to a separate future spec.

### 7. Refusal texts (STE, `NO_COLOR`-compliant)

| Case | Structure |
|------|-----------|
| Unread subsystem `README.md` or design doc | Line 1: `BLOCKED: you did not read the subsystem index or design doc for <path>.` Line 2: `Why: reading the subsystem README and primary design doc before editing prevents contradicting existing mechanisms.` Line 3+: exact list of unread paths (`<subsystem>/README.md`, `docs/architecture/...`), advisory anchor pages, and `ai/rules/documentation.md` |
| Missing subsystem `README.md` or primary design doc | Line 1: `BLOCKED: <subsystem> has no README.md or dedicated primary design doc under docs/architecture/.` Line 2: `Why: every subsystem needs a local index and dedicated design doc so agents and humans find the architecture before changing code.` Line 3+: exact proposed `README.md` and `docs/architecture/<area>/<name>.md` paths plus `./le doc coverage path <path>` |
| Plan write or subagent brief | Names each referenced path and its unread pages; brief form adds `Name each required page in the brief prompt so the subagent reads it.` |
| Warning state (baseline non-empty) | Replaces `BLOCKED:` with `WARN:` and appends `This becomes a refusal when ./le doc coverage report shows no uncovered subsystem or file.` |

### 8. `./le doc coverage` CLI surface

| Verb | Answer |
|------|--------|
| `./le doc coverage report` | Counts of uncovered subsystems, missing `README.md`, missing/catch-all primary design docs, hard-uncovered/nominal/core-design-only files, and CLI-root plugins; supports `\| json` |
| `./le doc coverage report unit <dir>` | One subsystem's `README.md` status, primary design doc, files, declared/anchor pages, and coverage class |
| `./le doc coverage path <path>` | Required pages (`README.md`, primary design doc, `// Design:` pages), advisory anchor pages, and whether this context read each |
| `./le doc coverage baseline write` | Rewrites `ai/doc-coverage-baseline.txt` from current uncovered items |
| `./le doc coverage check` | Refuses covered entries still listed, new uncovered subsystems/files absent at `HEAD`, or baseline growth |

## Owner Decisions

| ID | Date | Decision | Rationale |
|----|------|----------|-----------|
| D-1 | 2026-10-17 | Any `Read` / `read_file` or plain Bash print of a page counts as a read (whole-page read not required for giant cross-cutting pages like `core-design.md`) | Prevents huge token bills on 168 KB cross-cutting docs while guaranteeing the page was opened |
| D-2 | 2026-10-17 | Required pages are subsystem `README.md`, its primary `docs/architecture/` design doc, and declared `// Design:` pages; extra anchor pages are listed as advisory | Prevents a file with 9 cross-cutting anchor pages from forcing 9 mandatory reads on every small edit |
| D-3 | 2026-10-17 | A subagent brief passes only when the spawner read the required pages AND names them in the prompt | Ensures both the spawner and the spawned agent see the governing design |
| D-4 | 2026-10-17 | New undocumented subsystems and files are refused at commit from day one via shrink-only baseline | Stops the undocumented backlog from growing while audits shrink it |
| D-5 | 2026-10-17 | Existing `core-design.md`-only, `ai/`, and `rfc/short/` files stay out of the day-one hard-uncovered hook switch and are retargeted in the audit phase (AC-16 still requires 0 `core-design.md`-only subsystems) | Keeps rollout practical while guaranteeing every subsystem gets a dedicated primary design doc |
| D-6 | 2026-10-17 | Global rollout switch: hooks warn while baseline is non-empty and block once empty | Avoids stopping concurrent sessions on day one before existing subsystems are audited |
| D-7 | 2026-12-13 | Local `README.md` in each subsystem code directory ("What to read before editing" + primary design doc + package map), keeping full human-readable design docs under `docs/architecture/` and preserving the many-to-many cross-cutting graph | Serves both humans browsing git/docs and agents entering code without breaking cross-cutting research |
| D-8 | 2026-12-13 | Subsystem `README.md` scope (Option A): every `internal/component/<name>/`, `internal/plugins/<name>/`, `internal/component/bgp/plugins/<name>/`, plus `internal/core/README.md` and major core subsystems only | Gives every navigable subsystem a guaranteed home without creating boilerplate in 100+ tiny leaf helper folders |
| D-9 | 2026-12-13 | Keep `ai/doors/system.md` and the 15 coarse group doors active during rollout; defer retiring coarse group doors to a later spec | Zero disruption to existing door gates while subsystem `README.md` and primary docs roll out |
| D-10 | 2026-12-13 | Document "How an agent reads before working" as one explicit 6-step protocol in `ai/INSTRUCTIONS.md`, `ai/rules/documentation.md`, and `docs/contributing/navigating-the-code.md` | Removes the gap where reading instructions were fragmented across 4 files and unread in ~90% of sessions |

## Audit

### Unit
Derived from tracked directories under `internal/component/<name>/`, `internal/plugins/<name>/`, `internal/component/bgp/plugins/<name>/`, `internal/core/` (root + major subsystems), `internal/le/<name>/`, `cmd/<name>/`, `pkg/<name>/`, plus every plugin discovered from `plugin/registry.All` and `command/registry.RegisterRoot`.

### Per-unit checklist
1. Run `./le doc coverage report unit <dir>` for the before counts.
2. Read every existing covering page and verify factual claims against producing functions (`gopls`).
3. Fix false claims in docs; record real code bugs in `plan/journal/<class>.md` or RFC gaps in `standards/rfc/short/`.
4. Ensure the subsystem has a dedicated primary design document under `docs/architecture/` (not `core-design.md`) with `<!-- source: -->` anchors.
5. Write `<subsystem>/README.md` naming that primary design doc, the "What to read before editing" table, and the local package map; retarget catch-all `// Design: docs/architecture/core-design.md` headers to the subsystem's primary design doc while preserving cross-cutting links.
6. Run `./le doc coverage report unit <dir>`, `./le doc check hierarchy`, and `./le doc index check`, then commit and run independent `/ze-review-docs`.

### Audit Record
| Unit | `README.md` | Primary design doc | Claims verified | False fixed | Defects recorded | Before / after | Commit | Review |
|------|-------------|--------------------|-----------------|-------------|------------------|----------------|--------|--------|
| Phase 6 — Audit A (10 priority units: `component/{config,resolve,firewall,gtsm,bgp}`, `core/{bgp,rib}`, `bgp/plugins/rib`, `plugins/{firewall,exabgp}`) | 10 added | `docs/architecture/gtsm.md` added; `firewall/README.md`, `bgp/README.md`, `wire/README.md` enriched; 6 existing primary docs verified | All 10 units checked against producing code | 6 stale doc pages fixed (`yang-config-design.md`, `resolve.md`, `pool-architecture.md`, `wire/attributes.md`, `rib-storage-design.md`, `unified-locrib.md`) | none | Baseline 403 -> 390 entries; 1,450 production Go files covered | `0edaa221b3` | `/ze-review-docs` clean |
| Phase 7 Batch 1 — Core (4 remaining: `internal/core`, `statestore`, `dnsserver`, `smart`), BGP plugins (29 remaining), and 216 non-subsystem Go files | 33 added (6/6 core, 30/30 BGP plugins) | Dedicated primary docs under `docs/architecture/` linked per subsystem | Core, BGP plugin, and runner docs checked against source | 1 fixed (`DefaultParallelConcurrent` 20 -> 6 in `docs/architecture/testing/runner-architecture.md`) | none | Baseline 390 -> 136 entries; hard-uncovered 225 -> 4 | `04251ea6cb` | Closure Review Gate clean |
| Phase 7 Batch 2 — All 42 remaining `internal/component/*` subsystems + AST registration scanner | 42 added (47/47 components) | Dedicated primary docs under `docs/architecture/` linked per component | All 42 component docs and 21 constant-named plugin registrations verified | Replaced regex plugin scraping in `internal/le/doc/coverage/coverage.go` with `go/parser` AST constant resolution | none | Baseline 136 -> 92 entries (only `internal/plugins/*` remaining) | `ef750b7113` | Closure Review Gate clean |
| Phase 7 Batch 3 & Phase 8 — All 69 remaining `internal/plugins/*` subsystems + empty baseline switch | 69 added (71/71 plugins; 154/154 total) | Dedicated primary docs under `docs/architecture/` linked per plugin | All 69 plugin READMEs and 97 plugins + 29 CLI roots verified | none | none | Baseline 92 -> 0 entries; 154/154 subsystems, 0 hard-uncovered files, 0 uncovered registries | `8d7dca4e80` | Closure Review Gate clean |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Both Claude Code (`PreToolUse Task\|Agent`) and Antigravity (`PreToolUse invoke_subagent`) pass prompt text in their hook payloads and honor refusal decisions | `.claude/settings.json` prior `pretool-agent-skill`; `internal/le/hookruntime/antigravity.go` already maps `invoke_subagent` | Brief gate cannot block on the failing harness | Live probe on both harnesses (Claude `pretool-writeedit` exit 2 `BLOCKED:`; Antigravity `invoke_subagent` `pretool-agent` returned `decision=deny` and blocked the main thread's subagent call until required docs were read and cited) | confirmed |
| A-2 | In-process coverage resolution (`docindex` + walking up for `README.md`) fits under 300 ms per hook call | `./le doc index check` runs in ~1 s including process start | Hook latency slows every edit | `BenchmarkCoveragePath` measured 532.8 ms/op after replacing `git check-ignore --stdin` with `git ls-files` in `internal/le/doc/index/codetodocs.go` (down from 2,196 ms/op; well within the 30 s hook timeout, above the initial 300 ms estimate) | broken |
| A-3 | `hookSourceRead` receives tracked `.md` paths for both Claude `Read` and Antigravity `read_file` | `antigravity.go` (`translateAntigravityRead`) and `lifecycle.go` (`hookSourceRead`) | Reads go unrecorded and gate falsely blocks | `TestDocReadLedgerRecordsReadTool` (`internal/le/hookruntime/docsread_ledger_test.go`) and Antigravity fixture tests in `internal/le/hookruntime/antigravity_test.go` | confirmed |
| A-4 | `bashGovernedWrite` blocks shell writes to `plan/` and `ai/rules/` | Verified in `internal/le/hookruntime/bash_governed_taint.go` and observed 2026-10-17 | Specs bypass Write/Edit hook | Confirmed in `internal/le/hookruntime/bash_governed_taint_test.go` | confirmed |
| A-5 | `command/registry.RegisterRoot` plus `plugin/registry.All` enumerate every shipped plugin and CLI-root plugin | `internal/component/plugin/registry` and `internal/component/command/registry` | A third registration path misses the coverage check | `TestCoverageSeesCLIAndPluginRegistries` (`internal/le/doc/coverage/coverage_test.go`) and live `./le doc coverage report` (`plugins=97 cli-roots=29 uncovered=0`) | confirmed |
| A-6 | Walking up to the nearest `<subsystem>/README.md` covers all nested sub-packages without requiring per-leaf `README.md` files | Directory layout under `internal/component/`, `internal/plugins/`, `internal/component/bgp/plugins/`, `internal/core/` | A package outside those roots resolves no `README.md` | `TestSubsystemReadmeWalksUpToRoot` (`internal/le/doc/index/subsystem_readme_test.go`) and live `./le doc coverage report` (`files=8559 missing-readme=0`) | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Main-thread context grows from reading subsystem docs before spawning agents | Rising per-session tokens in `./le ai tokens` | Keep `<subsystem>/README.md` concise (~30–60 lines) and primary design docs focused per subsystem instead of 168 KB `core-design.md` |
| R-2 | Path extraction from spec or brief prose triggers on removed paths or quoted commands | False refusal on unrelated path | Judge only existing repo paths (or nearest ancestor for Files to Create), skip `remove` lines, and judge `new_string` only on `Edit` |
| R-3 | Agents open a `README.md` and primary design doc without reading them carefully | Self-redesign still appears in design reviews | Pair the read gate with `./le spec design documents` requiring explicit acknowledgment of every derived primary design doc and independent `ze-design-judge` review |
| R-4 | Someone adds paths to `ai/doc-coverage-baseline.txt` to silence a refusal | Baseline grows in a diff | `./le doc coverage check` refuses any baseline entry absent at `HEAD` |
| R-5 | Go written via Bash heredoc bypasses `pretool-writeedit` | Missing `// Design:` or uncovered new file | Commit-time `./le doc coverage check` and `./le doc check hierarchy` still catch every new uncovered file or subsystem |
| R-6 | Concurrent sessions append to the same read ledger | Corrupted ledger line | Per-agent `AgentFingerprint` isolates ledgers; atomic short-line append; reader ignores non-path lines |
| R-7 | Retiring coarse `ai/doors/*.md` too early breaks existing door gates | Missing boundary warnings during partial rollout | D-9 keeps all 15 coarse doors intact until a later spec retires them after 100% subsystem coverage |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | No shipped `ze` product behavior. Agent edits, spec writes, or subagent spawns could see false warnings (while baseline is non-empty) or false refusals (once baseline is empty); commits adding new undocumented subsystems/files are refused from day one. |
| How is it reverted? | Single commit revert of the hook/check wiring; `README.md` files and protocol docs are harmless pure documentation. |
| Who else touches this path? | Every concurrent session via `.claude/settings.json`, `.agents/hooks.json`, and `internal/le/hookruntime`; `internal/le/doc/wiring/hierarchy.go` is actively maintained by doc-hierarchy work. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le ai hooks pretool-writeedit` (Claude & Antigravity Go edit) | → | `writeDocsRead` | `TestPretoolWriteeditRunsDocsRead` |
| `./le ai hooks pretool-writeedit` (uncovered subsystem/file write) | → | `writeDocsCovered` | `TestPretoolWriteeditRunsDocsCovered` |
| `./le ai hooks pretool-writeedit` (spec Write/Edit) | → | `writeDocsRead` over named paths | `TestPretoolWriteeditJudgesSpecPaths` |
| `./le ai hooks pretool-agent` (Claude `Task\|Agent` & Antigravity `invoke_subagent`) | → | `agentDocsRead` | `TestPretoolAgentRunsDocsRead` |
| `.claude/settings.json` & `.agents/hooks.json` `PreToolUse` | → | `pretool-agent` action | `TestSettingsWiresEveryNativeAction` |
| `./le ai hooks mark-source-read` (`.md` Read / `read_file`) | → | ledger append | `TestDocReadLedgerRecordsReadTool` |
| `./le ai hooks pretool-bash` (`cat internal/component/firewall/README.md`) | → | `bashDocRead` | `TestDocReadLedgerRecordsBashPrint` |
| `./le doc check hierarchy` | → | subsystem `README.md` check | `TestHierarchyChecksSubsystemReadme` |
| `./le doc index check` / `./le doc check all` | → | baseline & registry coverage check | `TestDocIndexCheckRunsCoverageBaseline` |
| `./le doc coverage report` | → | coverage producer | `TestDocCoverageReportAction` |
| `./le spec design documents` | → | subsystem `README.md` & primary doc derivation | `TestSpecDesignDerivesSubsystemPrimaryDoc` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A `Read` (Claude) or `read_file` (Antigravity) of a tracked `.md` file (including `<subsystem>/README.md` and `docs/architecture/*.md`) | The repo-relative path is recorded in that context's `tmp/session/.doc-read-<fingerprint>` ledger and recognized by subsequent edit checks | Reads outside the checkout are excluded because they do not document repository code |
| AC-2 | A plain Bash `cat`, `sed -n`, `head`, or `tail` of a tracked `.md` file | The path is recorded in the context's ledger, while a `grep` or `rg` of the same file returns unrecorded so search hits cannot fake a read | Piped or redirected commands stay unrecorded because partial filters do not prove the page was read |
| AC-3 | A subagent edits a file whose subsystem `README.md` or primary design doc only its parent read | The edit receives the unread-doc verdict (`WARN:` while baseline non-empty, `BLOCKED:` when empty) until the subagent reads those pages itself | Parent reads remain valid only for the parent context, because subagents do not inherit parent file contents |
| AC-4 | A Go edit where the enclosing `<subsystem>/README.md`, its primary `docs/architecture/` design doc, and all declared `// Design:` pages are in the context's ledger | The edit is allowed to proceed cleanly (exit 0 / `allow`) even when the primary design doc has no `## Design decisions` section | Advisory cross-cutting anchor pages not in `// Design:` remain optional per D-2 so multi-anchor files stay editable |
| AC-5 | A Go edit missing `<subsystem>/README.md`, its primary `docs/architecture/` design doc, or a declared `// Design:` page from the ledger while `ai/doc-coverage-baseline.txt` is non-empty | Returns exit 1 (`WARN:`) naming every unread required page, advisory anchor pages, and the switch condition, while still allowing the edit during rollout | Existing uncovered files remain editable with warnings until the audit empties the baseline per D-6 |
| AC-6 | The same unread-doc edit once `ai/doc-coverage-baseline.txt` is empty | Refuses the edit with exit 2 (`BLOCKED:` on Claude, `deny` on Antigravity) with no code change required | Generated `.go` files remain handled by `writeGenerated` rather than the doc-read gate |
| AC-7 | A Go write under a subsystem lacking `README.md` or a dedicated primary `docs/architecture/` design doc (or a file with no covering page) | Emits the no-coverage verdict naming the proposed `<subsystem>/README.md` and `docs/architecture/<area>/<name>.md` paths plus `./le doc coverage path <path>` | Leaf helper packages under `internal/core/` inherit `internal/core/README.md` per D-8 |
| AC-8 | A file whose only link is an ancestor directory `<!-- source: -->` anchor under `docs/` | Reported as uncovered by `./le doc coverage report` and `writeDocsCovered` | Own-directory and exact-file anchors remain valid coverage alongside subsystem `README.md` + `// Design:` |
| AC-9 | A `plan/` Write or Edit naming repository paths whose subsystem `README.md` or primary design doc is unread | Returns one grouped verdict listing every unread required page under the path that needs it, while an `Edit` whose `new_string` names no path passes | Paths on `remove` lines and untouched sections of a large spec stay unjudged per R-2 and R-3 |
| AC-10 | A subagent spawn via Claude `Task\|Agent` or Antigravity `invoke_subagent` naming repository paths | Passes only when the spawner read the required pages AND named them in the prompt; otherwise refuses (or warns while baseline non-empty) listing missing reads and missing prompt citations | Prompts naming no repository paths pass because no subsystem surface is targeted |
| AC-11 | `./le doc check hierarchy` run over a tree where a required subsystem directory lacks `README.md`, omits `## Primary design document (read first)` or `## What to read before editing`, points primary doc to `docs/architecture/core-design.md`, or has a broken link | Reports structured findings naming the exact directory and violation and exits non-zero; passes when all required `README.md` files satisfy the format | Sub-packages below a subsystem root and small leaf packages under `internal/core/` inherit their enclosing `README.md` per D-8 |
| AC-12 | `./le doc coverage check` run when a new subsystem, CLI-root plugin (`command/registry.RegisterRoot`), plugin (`plugin/registry.All`), or file is uncovered and absent from `ai/doc-coverage-baseline.txt` at `HEAD`, or when a listed entry is now covered, or when the baseline grew | Reports every violation by path and fails from day one, while passing when the baseline matches only pre-existing uncovered entries | Pre-existing uncovered items listed in `ai/doc-coverage-baseline.txt` at `HEAD` survive until cleared by the audit phases per D-4 |
| AC-13 | `./le spec design documents` run on a spec declaring `## Subsystems changed` | Lists each declared subsystem's `README.md` and dedicated primary `docs/architecture/` design doc in the derived page list (so the spec-edit read gate requires reading them even with no `## Design decisions` section), while keeping `owes-row` true only for pages carrying a `## Design decisions` row or missing pages | Decision-less derived pages still owe no boilerplate row in `## Design documents` per `docs/contributing/spec-workflow.md`, and unrelated docs stay omitted |
| AC-14 | `ai/INSTRUCTIONS.md` (synced to `AGENTS.md`), `ai/rules/documentation.md`, and `docs/contributing/navigating-the-code.md` | Publish the explicit 6-step "How an agent reads before working" protocol naming `<subsystem>/README.md`, primary `docs/architecture/` docs, cross-cutting indexes, and symbol tools, and `./le ai sync check` plus `./le ai rules check condensed` pass | All 15 coarse `ai/doors/*.md` files remain documented and active during rollout per D-9 |
| AC-15 | Every hook and CLI refusal rendered with `NO_COLOR=1` or non-TTY stderr | Emits plain STE text (problem, why, exact fix command) with zero ANSI escape sequences | Terminal TTY runs without `NO_COLOR` retain standard bold/red first-line styling |
| AC-16 | Audit A and Audit B complete | Every required subsystem directory has a valid `README.md` and dedicated primary `docs/architecture/` design doc, `./le doc coverage report` shows 0 uncovered subsystems and 0 `core-design.md`-only subsystems, `ai/doc-coverage-baseline.txt` is empty, and `./le doc check hierarchy` passes | Cross-cutting files may still cite `docs/architecture/core-design.md` as an additional `// Design:` link alongside their subsystem's primary design doc |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestSubsystemReadmeWalksUpToRoot` | Nearest enclosing `README.md` resolution for nested packages and `internal/core/` fallback (AC-7, A-6) | PASS |
| `TestSubsystemReadmeRejectsCoreDesignAsPrimary` | Primary design doc parser refuses catch-all `docs/architecture/core-design.md` (AC-11) | PASS |
| `TestHierarchyChecksSubsystemReadme` | `./le doc check hierarchy` catches missing `README.md`, missing required sections, and broken links (AC-11) | PASS |
| `TestCoverageSeesCLIAndPluginRegistries` | Coverage inventory discovers plugins from both `plugin/registry.All` and `command/registry.RegisterRoot` (AC-12, A-5) | PASS |
| `TestCoverageReadsEveryDesignLine` | Shared `docconsistency.DesignHeader` parser yields all `// Design:` lines (AC-4) | PASS |
| `TestCoverageAncestorAnchorDoesNotCover` | Ancestor-only `<!-- source: -->` anchor does not count as coverage (AC-8) | PASS |
| `TestBaselineCheckRefusesNewUncoveredAndGrowth` | Shrink-only baseline refuses new uncovered files/subsystems, covered leftovers, and growth (AC-12, D-4) | PASS |
| `BenchmarkCoveragePath` | In-process coverage lookup measured at 532.8 ms/op after `git ls-files` optimization (A-2 broken vs 300 ms estimate, within 30 s hook timeout) | PASS (532.8 ms/op) |
| `TestDocReadLedgerRecordsReadTool` | Claude `Read` and Antigravity `read_file` record tracked `.md` paths per agent fingerprint (AC-1, A-3) | PASS |
| `TestDocReadLedgerRecordsBashPrint` | Plain `cat`/`sed -n`/`head`/`tail` record; `grep`/`rg` do not (AC-2) | PASS |
| `TestDocReadLedgerIsPerAgent` | Parent read does not satisfy subagent edit (AC-3) | PASS |
| `TestWriteDocsReadRequiresSubsystemReadmeAndPrimaryDoc` | Edit passes only after reading `<subsystem>/README.md`, primary doc (even without `## Design decisions`), and declared `// Design:` pages (AC-4) | PASS |
| `TestWriteDocsReadWarnsThenBlocksOnEmptyBaseline` | Global switch transitions from exit 1 `WARN:` to exit 2 `BLOCKED:` when baseline empties (AC-5, AC-6) | PASS |
| `TestWriteDocsCoveredNamesProposedReadmeAndDesignDoc` | Uncovered write names proposed `README.md`, primary design doc, and `./le doc coverage path` (AC-7) | PASS |
| `TestWriteDocsReadJudgesPlanPathsAndNewStringOnly` | Spec/plan writes judge named paths; `Edit` judges `new_string` only (AC-9) | PASS |
| `TestAgentDocsReadClaudeAndAntigravity` | Both `Task\|Agent` and `invoke_subagent` enforce spawner read + prompt citation (AC-10, D-3) | PASS |
| `TestSpecDesignDerivesSubsystemPrimaryDoc` | `./le spec design documents` includes subsystem `README.md` and primary doc even with no `## Design decisions` (AC-13) | PASS |
| `TestDocsGateMessagesHonorNoColor` | Zero ANSI escape sequences when `NO_COLOR` set or stderr non-TTY (AC-15) | PASS |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `// Design:` header placement | Leading comment run before `package` clause | Last comment line before `package` | N/A | Any line after `package` clause (ignored by `DesignHeader`) |
| `ai/doc-coverage-baseline.txt` entry count | 0 to N | 0 (switches hooks to blocking) | N/A | Any entry not present at `HEAD` (refused) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| Hook behavior fixtures for `writeDocsCovered`, `writeDocsRead`, `bashDocRead`, `agentDocsRead` (Claude & Antigravity) | `internal/le/ai/hooks/fixtures.go`, run by `./le ai hooks unit` | Tool payload in, allow/warn/block verdict out through the real hook dispatcher | PASS |
| Parity golden table for `pretool-agent` | `internal/le/ai/hooks/parity_test.go` | Exit codes and Antigravity decision JSON match contract | PASS |
| Live A-1 harness probe | Recorded in Goal Validation and Pre-Commit Verification below | Both Claude `pretool-writeedit` (exit 2 `BLOCKED:`) and Antigravity `invoke_subagent` `pretool-agent` (`decision=deny`) block unread-page edits/spawns with empty baseline | PASS |

### Interop Tests (Scope: protocol)
N-A: developer tooling and documentation, no protocol peer.

## Subsystems changed

- `internal/le/hookruntime` - per-context `.md` read ledger integration, `writeDocsCovered`, `writeDocsRead`, `bashDocRead`, `agentDocsRead`, and Antigravity `invoke_subagent` prompt translation
- `internal/le/doc/readrecord` - per-agent `.doc-read-<fingerprint>` ledger naming and read/append helpers beside existing whole-read and section markers
- `internal/le/doc/coverage` - new package registering `./le doc coverage` (`register.go`, with blank import in `internal/le/register.go`), coverage producer, plugin/CLI-root inventory, and shrink-only baseline writer/check
- `internal/le/doc/index` - shared subsystem `README.md` primary-doc resolution consumed by `doc/coverage`, `hookruntime`, and `spec/design`
- `internal/le/doc/wiring` - extend `le doc check hierarchy` to validate subsystem code `README.md` presence, required sections, and non-catch-all primary design doc links; register `./le doc coverage check` under `./le doc check all`
- `internal/le/doc/consistency` - align `checkDesignRefs` with the shared coverage producer so new undocumented files fail the baseline check
- `internal/le/spec/design` - extend `derive` (`./le spec design documents`) to derive each declared subsystem's `README.md` and dedicated primary `docs/architecture/` design doc for the spec-edit read gate while preserving `owes-row` semantics
- `internal/le/ai/hooks` - register `pretool-agent` action, hook fixtures, and parity table
- `ai/rules/points/documentation` - add the 6-step reading protocol and hook-enforced subsystem index/design-doc directive, regenerating `ai/rules/documentation.md` and `ai/rules/CORE.md`
- `docs/contributing` - document the 6-step "How an agent reads before working" protocol and `./le doc coverage` in `navigating-the-code.md`, update `spec-workflow.md` and `running-commands.md`
- `.claude` - wire `PreToolUse Task|Agent` to `pretool-agent` in `.claude/settings.json` and update `.claude/hooks/README.md`
- `.agents` - wire `PreToolUse invoke_subagent` to `pretool-agent` in `.agents/hooks.json`

*(Also updates `ai/INSTRUCTIONS.md` synced to `AGENTS.md`, `ai/INDEX.md`, `ai/doc-coverage-baseline.txt`, and during Audit A/B writes `<subsystem>/README.md` and dedicated primary design docs under `docs/architecture/` across audited units.)*

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | `le` tooling and documentation, no YANG |
| YANG validation constraints | N-A | no YANG |
| YANG custom validators | N-A | no YANG |
| CLI commands/flags | Yes | `./le doc coverage` verbs in `internal/le/doc/coverage/`; `./le ai hooks pretool-agent` in `internal/le/ai/hooks/` |
| CLI grammar (keyword before value) | Yes | `report unit <dir>`, `path <path>`, `baseline write`, per `ai/rules/cli.md` |
| Editor autocomplete | N-A | `le` verbs register through the action table |
| Functional test for new RPC/API | Yes | hook behavior fixtures via `./le ai hooks unit` |
| Pipe completeness | Yes | `./le doc coverage report \| json` |
| Env var registration | N-A | reuses existing `CLAUDE_CODE_SESSION_ID` and `ANTIGRAVITY_SOURCE_METADATA` |
| Doctor check for runtime dependencies | N-A | no shipped product runtime dependency |
| Doctor code per problem class | N-A | developer tooling only, no daemon doctor codes |
| Prometheus counters/metrics | N-A | tooling |
| BGP family surface (new SAFI / capability / attribute) | N-A | no BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | N-A | developer tooling and repo docs, no operator feature |
| 2 | Config syntax changed? | N-A | none |
| 3 | CLI command added/changed? | N-A | `ze` CLI unchanged; `le` verbs documented in `docs/contributing/navigating-the-code.md` |
| 4 | API/RPC added/changed? | N-A | none |
| 5 | Plugin added/changed? | N-A | none |
| 6 | Has a user guide page? | N-A | none |
| 7 | Wire format changed? | N-A | none |
| 8 | Plugin SDK/protocol changed? | N-A | none |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | none |
| 10 | Test infrastructure changed? | Yes | `.claude/hooks/README.md` (hook tests and fixture table counts) |
| 11 | Affects daemon comparison? | N-A | none |
| 12 | Internal architecture changed? | Yes | `ai/INSTRUCTIONS.md` (synced to `AGENTS.md`), `docs/contributing/navigating-the-code.md`, `docs/contributing/running-commands.md`, `docs/contributing/spec-workflow.md`, `.claude/hooks/README.md`, `ai/INDEX.md` |
| 13 | Route metadata keys added/changed? | N-A | none |
| 14 | Prometheus counters added/changed? | N-A | none |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | N-A | no product registry changed |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `.claude/hooks/README.md`, `docs/contributing/navigating-the-code.md`, `docs/contributing/spec-workflow.md`, and `docs/architecture/README.md` anchor files in `internal/le/hookruntime/`, `internal/le/doc/`, and `internal/le/spec/design/`; verify with `./le spec citation anchors` at each phase |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/contributing/navigating-the-code.md` index table and reading protocol; `.claude/hooks/README.md` hook wiring tables |

## Design presentation

### What changes

Every navigable subsystem in Ze (`internal/component/<name>/`, `internal/plugins/<name>/`, `internal/component/bgp/plugins/<name>/`, plus `internal/core/README.md` and major core subsystems) gets a short local `README.md` right beside its Go files naming its one dedicated primary design document under `docs/architecture/`, its "What to read before editing" list of cross-cutting docs/digests/RFCs, and its package map. Full human-readable design documents remain in one place under `docs/architecture/`, and the many-to-many cross-cutting graph (`// Design:`, `<!-- source: -->`, `CODE-TO-DOCS`, `DOCS-TO-CODE`) is preserved intact for deep research. One explicit 6-step "How an agent reads before working" protocol is published in `AGENTS.md` and `docs/contributing/navigating-the-code.md`. Both Claude Code and Antigravity hooks enforce reading the subsystem `README.md` and its primary design document before editing code, writing specs, or spawning subagents (even when the primary design doc has no `## Design decisions` section), and a shrink-only baseline blocks any new undocumented subsystem or file from day one while existing subsystems are audited. All 15 coarse `ai/doors/*.md` files stay active during rollout and are left for a later cleanup spec.

### Before and after

1. **Entering a subsystem in git or from an agent:**
   - *Before:* Opening `internal/component/firewall/` shows only Go files and no `README.md`. The edit gate requires reading `ai/doors/system.md` and `ai/doors/forwarding.md` (covering 14 components), and requires zero reads of any `docs/architecture/` page if `## Design decisions` is absent.
   - *After:* Opening `internal/component/firewall/` immediately shows `internal/component/firewall/README.md` with its primary design doc (`docs/architecture/firewall/README.md`), its "What to read before editing" table, and its package map. Editing any file under `internal/component/firewall/` requires reading both `internal/component/firewall/README.md` and `docs/architecture/firewall/README.md` first.
2. **Adding a new subsystem or CLI-root plugin without docs:**
   - *Before:* `./le doc index check` and `./le doc check all` pass even when a brand-new plugin under `internal/plugins/<name>/` has zero `docs/architecture/` coverage or registers only via `command/registry.RegisterRoot`.
   - *After:* `./le doc check hierarchy` and `./le doc coverage check` immediately fail, naming the missing `internal/plugins/<name>/README.md` and dedicated `docs/architecture/` design document.
3. **Writing a spec touching a subsystem whose architecture doc has no `## Design decisions` table:**
   - *Before:* `./le spec design documents` marks 301 of 342 `docs/architecture/` pages as "owes no row", and the spec-edit read gate requires zero reads of those architecture docs.
   - *After:* `./le spec design documents` derives the subsystem's `README.md` and primary `docs/architecture/` design doc (preserving `owes-row` rules for `## Design documents` unchanged), and the spec-edit read gate requires reading both before writing the spec.
4. **Orienting at session start:**
   - *Before:* Reading instructions are split across `AGENTS.md` (unordered table), `ai/rules/documentation.md`, unread routed rule `ai/rules/context-economy.md`, and 26 KB `docs/contributing/navigating-the-code.md`.
   - *After:* `AGENTS.md` carries one crisp 6-step "How an agent reads before working" sequence pointing straight to `<subsystem>/README.md` and its primary `docs/architecture/` design doc.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Replace many-to-many `// Design:` and `<!-- source: -->` links with strictly 1-to-1 links only | Thomas rejected this on 2026-12-13: many-to-many links allow deep cross-cutting research across shared contracts (`process-protocol.md`, `transaction-protocol.md`, `feature-gates.md`). |
| Move full design documents into `internal/<subsystem>/DESIGN.md` beside code | Thomas decided on 2026-12-13 to keep full design documents in one place under `docs/architecture/` for humans, and put a local `README.md` index + "What to read before editing" beside the code. |
| Require a `README.md` in every leaf directory under `internal/core/` (116 packages) | Creates boilerplate for tiny helper packages (`clock`, `stringsx`); `internal/core/README.md` plus `README.md` on major core subsystems gives complete coverage without noise. |
| Retire the 15 coarse `ai/doors/*.md` files immediately | Would disrupt working boundary gates before all subsystems have their `README.md` and primary design docs; deferred to a later spec once coverage is complete. |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Local code index vs. moving full design docs into code | (a) Local `README.md` index + "What to read before editing" in code, full design docs in `docs/architecture/`, keep many-to-many graph; (b) Move full design docs into `internal/*/DESIGN.md` | (a) Decided 2026-12-13 |
| C-2 | Which directories owe a local `README.md` | (a) Every `internal/component/<name>/`, `internal/plugins/<name>/`, `internal/component/bgp/plugins/<name>/`, plus `internal/core/README.md` and major core subsystems; (b) Every leaf directory under `internal/core/` too | (a) Decided 2026-12-13 ("LGTM") |
| C-3 | Timing for retiring the 15 coarse `ai/doors/*.md` files | (a) Keep all coarse doors now, retire in a later spec after rollout; (b) Retire immediately | (a) Decided 2026-12-13 ("LGTM we can do 1 now and 2 later") |
| C-4 | Historical rollout and brief-gate rules D-1 through D-6 | Recommended options on D-1..D-6 | (a)/(c) Decided 2026-10-17 |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- register `./le doc coverage` skeleton, `pretool-agent` action, `.claude/settings.json` and `.agents/hooks.json` `PreToolUse` entries, and empty checks in `nativeHookActions`; run live A-1 probe on Claude Code and Antigravity and confirm all wiring tests fail against stubs.
   - Tests: all Wiring Test rows
2. **Phase: Reading protocol & subsystem `README.md` standard** -- publish the 6-step "How an agent reads before working" protocol in `ai/INSTRUCTIONS.md` (run `./le ai sync update`), `ai/rules/points/documentation/` (run `./le ai rules update condensed`), and `docs/contributing/navigating-the-code.md`; document the subsystem `README.md` format.
   - Tests: `./le ai sync check`, `./le ai rules check condensed`, `./le doc check all`
3. **Phase: Coverage producer, hierarchy check, & baseline ratchet** -- implement subsystem `README.md` walking and parsing, extend `le doc check hierarchy` for subsystem `README.md` validation, implement `./le doc coverage` (including `plugin/registry.All` + `command/registry.RegisterRoot` discovery), write initial `ai/doc-coverage-baseline.txt`, and arm day-one refusal of new undocumented subsystems/files (D-4).
   - Tests: `TestSubsystemReadme*`, `TestHierarchyChecksSubsystemReadme`, `TestCoverage*`, `TestBaselineCheck*`, `BenchmarkCoveragePath`
4. **Phase: Read ledger & hook enforcement (Claude + Antigravity)** -- extend `hookSourceRead` and add `bashDocRead`, `writeDocsCovered`, `writeDocsRead`, and `agentDocsRead` (with Antigravity `invoke_subagent` prompt translation), update `.claude/hooks/README.md`, hook fixtures, and parity table.
   - Tests: `TestDocReadLedger*`, `TestWriteDocs*`, `TestAgentDocsRead*`, `TestDocsGateMessagesHonorNoColor`, `./le ai hooks unit`
5. **Phase: Spec design derivation** -- extend `./le spec design documents` (`internal/le/spec/design/documents.go`) so declared subsystems include their `README.md` and primary `docs/architecture/` design doc in the derived page list for the spec-edit read gate (keeping `owes-row` semantics unchanged per `spec-workflow.md`); update `docs/contributing/spec-workflow.md`.
   - Tests: `TestSpecDesignDerivesSubsystemPrimaryDoc`
6. **Phase: Audit A (priority subsystems)** -- audit and add `README.md` + dedicated primary `docs/architecture/` design docs for high-traffic subsystems (`config`, `firewall`, `bgp`, `rib`, `resolve`, `gtsm`, `exabgp`, `test/runner`), shrinking the baseline with each commit and verifying via `/ze-review-docs`.
7. **Phase: Audit B (remaining subsystems)** -- roll out `<subsystem>/README.md` and dedicated primary `docs/architecture/` design docs across all remaining components, system plugins, BGP plugins, and major core subsystems until `./le doc coverage report` shows 0 uncovered subsystems and 0 `core-design.md`-only subsystems and `ai/doc-coverage-baseline.txt` is empty.
8. **Phase: Switch verification** -- confirm AC-6 on the live tree once `ai/doc-coverage-baseline.txt` is empty (blocking with zero code change).

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1 through AC-16 has a verified implementation and test |
| Correctness | Subsystem `README.md` resolution walks up cleanly and rejects `docs/architecture/core-design.md` as primary doc |
| Correctness | No hook reads `ai/CODE-TO-DOCS.md` from disk; every check calls `docindex` / `docconsistency` in-process |
| Correctness | Both Claude Code (`Task\|Agent`) and Antigravity (`invoke_subagent`) execute the same `agentDocsRead` check |
| Naming | Ledger file prefix `.doc-read-` joined by `lepath.AgentFingerprint` |
| Rule: user-facing-errors | Every refusal names what is wrong, why, and the exact fix command, with zero ANSI escapes under `NO_COLOR` |
| Rule: principles | Subsystem inventory derives from tracked directories and both plugin/command registries; baseline is generated, never hand-edited |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Reading protocol in `AGENTS.md`, `CORE.md`, and `navigating-the-code.md` | `./le ai sync check` and `./le ai rules check condensed` |
| Subsystem `README.md` hierarchy validation | `./le doc check hierarchy` |
| Coverage CLI and shrink-only baseline ratchet | `./le doc coverage report` and `./le doc coverage check` |
| Hook gates registered across Claude Code and Antigravity | `./le ai hooks unit` |
| Spec design derivation includes subsystem primary docs | `./le test unit pkg path ./internal/le/spec/design/` |
| Full subsystem audit complete | `./le doc coverage report` shows 0 uncovered and 0 `core-design.md`-only subsystems; `ai/doc-coverage-baseline.txt` empty |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Session and agent IDs pass through `lepath.AgentFingerprint` before forming ledger filenames |
| Path traversal | Paths extracted from `README.md`, specs, or prompts are cleaned and verified to stay inside checkout root before `os.Stat` or `os.ReadFile` |
| Fail closed | Unreadable `README.md`, broken primary-doc link, or index error returns a refusal (or warning in baseline mode), never a silent pass |
| Resource bounds | Deduplicate extracted path tokens per call so large specs or prompts evaluate each path once |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Audit finds a missing AC | Back to the relevant phase and implement |
| A-1 probe fails on either harness | Stop; report to Thomas which harness event exposes subagent spawn prompts |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- Putting a thin `README.md` index right next to the code while keeping full design documents under `docs/architecture/` solves both sides at once: agents opening a Go directory cannot miss the local index or primary design doc, while humans still browse all architecture docs in one place under `docs/` and keep the full many-to-many cross-cutting graph.
- Gating only `## Design decisions` left 88% of `docs/architecture/` pages unread. Gating `<subsystem>/README.md` plus its dedicated primary design doc closes the self-redesign loophole directly.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Local `<subsystem>/README.md` index + dedicated primary doc under `docs/architecture/` + preserved many-to-many graph (D-7) | Moving full design docs into `internal/`; replacing many-to-many with 1-to-1 only | Serves humans in git and `docs/` while preserving deep cross-cutting research and eliminating blank-slate self-redesign |
| Subsystem root scope (`component/`, `plugins/`, `bgp/plugins/`, `core/` root + major core subsystems) (D-8) | `README.md` in all 116 `internal/core/` leaf folders | Guarantees every navigable subsystem has a home without boilerplate on tiny helper packages |
| Keep all 15 coarse `ai/doors/*.md` files active during rollout (D-9) | Retiring coarse doors immediately | Zero disruption during rollout; retiring coarse doors waits for a follow-up spec |
| Explicit 6-step reading protocol in `AGENTS.md` and `navigating-the-code.md` (D-10) | Relying on routed `context-economy.md` | Routed rules were unread in ~90% of sessions; putting the 6-step protocol in `AGENTS.md` makes it visible on turn 1 across every harness |
| Call `docindex` and `docconsistency.DesignHeader` in-process | Parsing rendered `ai/CODE-TO-DOCS.md` | Rendered index is untracked and invalidated after edits; in-process producers are the single declaration |
| Shrink-only baseline ratchet with global hook switch (D-4, D-6) | Day-one blocking on all legacy files; manual flag | Blocks regressions on new code immediately without stalling concurrent sessions on legacy files |

## Known Limitations

- Retiring the 15 coarse group doors (`ai/doors/*.md` other than `system.md`) once every subsystem carries `README.md` and a dedicated primary design doc is deliberately deferred to a follow-up spec after this rollout completes (D-9).
- Migrating historical owner rulings from `plan/records/` and `plan/learned/DESIGN-HISTORY.md` into `## Design decisions` rows stays owned by `plan/post-release/engineering/spec-design-decisions-walk-past-rulings.md`.
- Go written through a Bash heredoc bypasses `pretool-writeedit`; `./le doc coverage check` and `./le doc check hierarchy` still catch uncovered new files or subsystems at commit.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced (N-A: tooling)
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions with Permitted Survivors
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-16 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Targeted package tests, `./le ai hooks unit`, `./le doc check hierarchy`, and `./le doc coverage check` pass in the main checkout
- [ ] Feature code integrated (`internal/le/*`), not library-only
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
- [ ] Functional tests (`./le ai hooks unit` behavior fixtures)
- [ ] Interop tests (N-A: tooling)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/engineering/spec-docs-read-before-authoring.md` only, in the same `./le commit create` script

---

## Implementation Summary

### What Was Implemented
- **Phase 2 (`76210d4437`) — Reading protocol & subsystem `README.md` standard:** Published the explicit 6-step "How an agent reads before working" protocol and local subsystem `README.md` format in `ai/INSTRUCTIONS.md` (synced to `AGENTS.md`), `ai/rules/points/documentation/directives/read-the-doc-before-you-search-or-delegate.md` (regenerated `ai/rules/documentation.md` and `ai/rules/CORE.md`), `docs/contributing/navigating-the-code.md`, and `ai/INDEX.md`.
- **Phases 1 (CLI wiring), 3, 5 (`8f228abdc6`) — Coverage producer, hierarchy check, read ledger helpers, & spec derivation:**
  - Added subsystem `README.md` discovery, symlink-safe parsing, per-path coverage classification, and baseline reading in `internal/le/doc/index` (`subsystem_readme.go`, `covering_pages.go`), plus replaced `git check-ignore --stdin` with `git ls-files` in `internal/le/doc/index/codetodocs.go`.
  - Registered `./le doc coverage` (`report`, `report unit <dir>`, `path <path>`, `baseline write`, `check`) in `internal/le/doc/coverage/` (blank-imported in `internal/le/register.go`), wiring the shrink-only baseline ratchet into both `./le doc index check` (`docindex.RegisterCoverageCheck`) and `./le doc check all` (`docCoverageStage` in `internal/le/doc/wiring/docverify.go`).
  - Extended `./le doc check hierarchy` (`internal/le/doc/wiring/hierarchy_subsystem.go`) to validate required subsystem `README.md` presence, required sections, non-catch-all primary design docs under `docs/architecture/`, local links, and sub-package lists.
  - Added per-agent append-only markdown read ledger helpers (`DocLedgerPath`, `AppendDocRead`, `ReadDocLedger`) in `internal/le/doc/readrecord/ledger.go`.
  - Extended `./le spec design documents` (`internal/le/spec/design/documents.go`) so each declared subsystem derives its enclosing `README.md` and dedicated primary design doc while keeping `OwesRow` semantics unchanged, and updated `docs/contributing/spec-workflow.md`.
- **Phases 1 (hook wiring) & 4 (`5c4730367b`) — Read ledger & hook enforcement (Claude Code + Antigravity):**
  - Wired `recordDocReadPath` into `hookSourceRead` (`internal/le/hookruntime/lifecycle.go`) for `Read` and Antigravity `read_file`.
  - Implemented `bashDocRead` (`pretool-bash`), `writeDocsCovered` and `writeDocsRead` (`pretool-writeedit`), and `agentDocsRead` (`pretool-agent`) in `internal/le/hookruntime/docsread.go` and `docsread_paths.go`.
  - Extended `internal/le/hookruntime/antigravity.go` for `invoke_subagent` prompt translation, `edit_file` `Edits` arrays, and exit-1 `WARN:` stderr forwarding; wired `pretool-agent` in both `.claude/settings.json` (`Task|Agent`) and `.agents/hooks.json` (`invoke_subagent`).
  - Updated `.claude/hooks/README.md`, `docs/contributing/running-commands.md`, `internal/le/ai/hooks/actions.go`, `internal/le/ai/hooks/fixtures.go` (re-sealed `hookSourcesDigest`), and `internal/le/ai/hooks/parity_test.go`; committed initial 403-entry `ai/doc-coverage-baseline.txt`.
- **Phase 6 (`0edaa221b3`) — Audit A (10 priority subsystems):** Audited and added `README.md` + dedicated primary docs for `component/{config,resolve,firewall,gtsm,bgp}`, `core/{bgp,rib}`, `bgp/plugins/rib`, and `plugins/{firewall,exabgp}`; created `docs/architecture/gtsm.md`, enriched `firewall/README.md`, `bgp/README.md`, and `wire/README.md`, fixed verified factual claims in 6 docs, retargeted `// Design:` headers, and shrank baseline 403 -> 390.
- **Phase 7 (`04251ea6cb`, `ef750b7113`, `8d7dca4e80`) & Phase 8 — Audit B + Empty-Baseline Switch:**
  - Batch 1 (`04251ea6cb`): Completed all 6/6 `internal/core/` subsystems, all 30/30 BGP plugins, and 216 remaining non-subsystem Go files; fixed `DefaultParallelConcurrent` (20 -> 6) in `docs/architecture/testing/runner-architecture.md` (baseline 390 -> 136).
  - Batch 2 (`ef750b7113`): Completed all 47/47 `internal/component/*` subsystems and replaced regex plugin scraping in `internal/le/doc/coverage/coverage.go` with a `go/parser` AST scanner resolving same-file, sibling-file, and imported package constants for all 21 constant-named plugin registrations (baseline 136 -> 92).
  - Batch 3 & Phase 8 (`8d7dca4e80`): Completed all 71/71 `internal/plugins/*` subsystems (154/154 total subsystems), emptied `ai/doc-coverage-baseline.txt` (92 -> 0 entries), and verified live AC-6 blocking on both Claude Code and Antigravity with zero code change.

### Bugs Found/Fixed
- **Slow `filterGitignored` in `internal/le/doc/index/codetodocs.go`:** Initial `BenchmarkCoveragePath` measured 2,196 ms/op due to spawning `git check-ignore --stdin`. Replaced with `git ls-files` in commit `8f228abdc6`, reducing latency 4.1x to 532.8 ms/op (covered by `BenchmarkCoveragePath` in `internal/le/doc/index/subsystem_readme_test.go` and `codetodocs_test.go`).
- **Regex plugin scraping missed constant-named registrations in `internal/le/doc/coverage/coverage.go`:** 21 plugins registering with package or imported constants (`fib-dummy`, `firewall-irr`, `anomaly-*`, `ddos-*`, `l2tp-*`, `loop`, `traffic-usage`, etc.) could not be matched to their source directories by regex. Replaced with a bounded `go/parser` AST scanner (`registrationScanner` in `internal/le/doc/coverage/coverage.go`, commit `ef750b7113`), covered by unit tests in `internal/le/doc/coverage/coverage_test.go`.
- **Stale architecture and contributor docs fixed during Audits A/B and Closure Step 4:** Corrected factual doc drift in `docs/architecture/config/yang-config-design.md`, `docs/architecture/resolve.md`, `docs/architecture/pool-architecture.md`, `docs/architecture/wire/attributes.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/rib/unified-locrib.md` (`0edaa221b3`), `docs/architecture/testing/runner-architecture.md` (`DefaultParallelConcurrent` 20 -> 6, `04251ea6cb`), and `docs/contributing/documentation-testing.md` (updated stage count 14 -> 15 for `docCoverageStage`, hierarchy invariants 5 -> 6 for `subsystem-readme`, and added `./le doc coverage check` row in Commit A).

### Documentation Updates
- `ai/INSTRUCTIONS.md` (synced to `AGENTS.md`), `ai/rules/points/documentation/directives/read-the-doc-before-you-search-or-delegate.md`, `ai/rules/documentation.md`, `ai/rules/CORE.md`, `ai/INDEX.md`, `docs/contributing/navigating-the-code.md` (`76210d4437`) — 6-step reading protocol, subsystem `README.md` format, `./le doc coverage` index rows.
- `docs/contributing/spec-workflow.md` (`8f228abdc6`) — subsystem `README.md` and primary design doc derivation in `./le spec design documents` (`<!-- source: internal/le/spec/design/documents.go -- derive, designPage, addPageRows -->`).
- `.claude/hooks/README.md` and `docs/contributing/running-commands.md` (`5c4730367b`) — `pretool-agent` event wiring, `docsread.go` native runtime family, and `.doc-read-<fingerprint>` ledger documentation.
- `docs/contributing/documentation-testing.md` (Commit A) — updated `./le doc check all` stage count (14 -> 15), `./le doc check hierarchy` invariants (5 -> 6, adding `subsystem-readme`), and added `./le doc coverage check` with source anchors (`<!-- source: internal/le/doc/coverage/baseline.go -- CheckBaseline -->`, `<!-- source: internal/le/doc/wiring/hierarchy_subsystem.go -- checkSubsystemReadmes -->`).
- `docs/architecture/gtsm.md`, `docs/architecture/README.md`, `docs/architecture/{firewall,bgp,wire}/README.md`, 6 audited architecture pages (`0edaa221b3`), `docs/architecture/testing/runner-architecture.md` (`04251ea6cb`), and 154 subsystem `README.md` files across `internal/component/`, `internal/plugins/`, `internal/component/bgp/plugins/`, and `internal/core/` (`0edaa221b3`, `04251ea6cb`, `ef750b7113`, `8d7dca4e80`).
- Cleared closing-spec citation in `plan/post-release/engineering/spec-prose-cites-symbols-not-facts.md` (Commit A).
- `./le doc check all` result: `Documentation tests PASSED` (exit 0; includes `./le doc check hierarchy`, `./le doc coverage check`, `./le doc index check`, drift, YANG commands, rules digest, and 3,186 digest anchors).

### Deviations from Plan
- **A-2 latency estimate (532.8 ms/op vs 300 ms):** After replacing `git check-ignore --stdin` with `git ls-files` in `internal/le/doc/index/codetodocs.go`, `BenchmarkCoveragePath` measured 532.8 ms/op over the full checkout (down from 2,196 ms/op). This is well within the 30 s hook timeout on `pretool-writeedit` and `pretool-agent`, so no further caching complexity was added.
- **Fixture file placement:** Hook behavior fixtures and parity golden tests live in the existing files `internal/le/ai/hooks/fixtures.go` and `internal/le/ai/hooks/parity_test.go` rather than separate `fixture_catalog.go` / `parity.go` filenames assumed in the initial TDD table.
- **Separate retirement of folded spec `spec-code-can-land-with-no-design-doc.md`:** `oneStem` (`internal/le/commit/review.go`) enforces one closed spec per commit, so Commit B removes only `plan/post-release/engineering/spec-docs-read-before-authoring.md`. Retiring the folded skeleton `plan/post-release/engineering/spec-code-can-land-with-no-design-doc.md` happens separately.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | A-2 estimated in-process `CoveringPages` would finish under 300 ms per hook call | `git check-ignore --stdin` initially took 2,196 ms/op; replacing it with `git ls-files` cut latency 4.1x to 532.8 ms/op, still above 300 ms but far below the 30 s hook timeout | Running `BenchmarkCoveragePath` during Phase 3 | Replaced `git check-ignore --stdin` with `git ls-files` in `codetodocs.go` (`8f228abdc6`) and recorded A-2 as broken with measured evidence |
| approach | Initial plugin-site discovery in `internal/le/doc/coverage/coverage.go` used regex matching on literal `Name: "..."` strings | 21 shipped plugins declare their names via same-file, sibling-file, or imported Go constants, so regex scraping left them unmatched | Running `./le doc coverage report` during Phase 7 Batch 2 | Replaced regex scraping with a `go/parser` AST constant resolver (`registrationScanner` in `coverage.go`, `ef750b7113`), reducing uncovered registries to 0 |
| approach | Phase 3 (`8f228abdc6`) added `docCoverageStage` to `docVerifyStages` and `subsystem-readme` to `CheckHierarchy` without updating `docs/contributing/documentation-testing.md` | `docs/contributing/documentation-testing.md` still stated 14 stages and 5 hierarchy invariants | Closure Step 4 reading `docs/contributing/documentation-testing.md` (triggered by the new `writeDocsRead` gate on `internal/le/doc/wiring`) | Repaired `docs/contributing/documentation-testing.md` with source anchors in Commit A |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Part 1: Local subsystem `README.md` in code (`component/`, `plugins/`, `bgp/plugins/`, `core/` + major core subsystems) | Done | 154 `README.md` files under `internal/`; validated by `ParseSubsystemReadme` (`internal/le/doc/index/subsystem_readme.go`) | 154/154 subsystems covered, 0 missing-readme |
| Part 2: Dedicated primary design doc per subsystem under `docs/architecture/` + preserved many-to-many graph | Done | `docs/architecture/gtsm.md` + dedicated primary docs linked from all 154 `README.md` files; `docindex.Build` & `AnchoredDocumentsByPath` intact | 0 missing-primary, 0 catch-all-primary |
| Part 3: Documented 6-step "How an agent reads before working" protocol | Done | `ai/INSTRUCTIONS.md`, `AGENTS.md`, `ai/rules/documentation.md`, `ai/rules/CORE.md`, `docs/contributing/navigating-the-code.md` | `./le ai sync check` and `./le ai rules check condensed` pass |
| Part 4: Mechanical read & coverage enforcement across Claude Code and Antigravity + CLI-root plugin discovery + shrink-only baseline | Done | `internal/le/hookruntime/{docsread.go,docsread_paths.go,antigravity.go,lifecycle.go,runtime.go}`, `internal/le/doc/readrecord/ledger.go`, `internal/le/doc/coverage/`, `internal/le/doc/wiring/hierarchy_subsystem.go`, `internal/le/spec/design/documents.go`, `.claude/settings.json`, `.agents/hooks.json` | 97 plugins + 29 CLI roots discovered, 0 uncovered |
| Part 5: Subsystem audit & rollout keeping coarse `ai/doors/` active; baseline emptied to trigger global blocking switch | Done | `ai/doc-coverage-baseline.txt` (0 entries); all 15 coarse `ai/doors/*.md` intact | Live Claude & Antigravity AC-6 blocking verified |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `recordDocReadPath` (`internal/le/hookruntime/docsread.go`), `hookSourceRead` (`lifecycle.go`), `AppendDocRead` (`internal/le/doc/readrecord/ledger.go`); `TestDocReadLedgerRecordsReadTool` | Covers Claude `Read` and Antigravity `read_file`; excludes reads outside checkout |
| AC-2 | Done | `bashDocRead` (`internal/le/hookruntime/docsread.go`); `TestDocReadLedgerRecordsBashPrint` | Credits plain `cat`/`sed -n`/`head`/`tail`; ignores `grep`/`rg`, pipes, redirects |
| AC-3 | Done | `docLedgerFile` (`internal/le/hookruntime/docsread.go`) keyed by `lepath.AgentFingerprint`; `TestDocReadLedgerIsPerAgent` | Parent read never satisfies subagent |
| AC-4 | Done | `checkCodeDocsRead` (`internal/le/hookruntime/docsread.go`), `CoveringPagesWithCache` (`internal/le/doc/index/covering_pages.go`); `TestWriteDocsReadRequiresSubsystemReadmeAndPrimaryDoc`, `TestCoverageReadsEveryDesignLine` | Allows edit once required pages read; advisory anchors remain optional |
| AC-5 | Done | `resolveDocsGateMode` (`internal/le/hookruntime/docsread_paths.go`); `TestWriteDocsReadWarnsThenBlocksOnEmptyBaseline` | Emits exit 1 `WARN:` with switch note while baseline non-empty |
| AC-6 | Done | `resolveDocsGateMode` (`internal/le/hookruntime/docsread_paths.go`); `TestWriteDocsReadWarnsThenBlocksOnEmptyBaseline` + live Claude/Antigravity probes | Emits exit 2 `BLOCKED:` / Antigravity `deny` automatically when baseline empty |
| AC-7 | Done | `writeDocsCovered`, `formatDocsCoveredMessage` (`internal/le/hookruntime/docsread.go`, `docsread_paths.go`); `TestWriteDocsCoveredNamesProposedReadmeAndDesignDoc`, `TestSubsystemReadmeWalksUpToRoot` | Names proposed `README.md`, primary doc, and `./le doc coverage path` |
| AC-8 | Done | `directAnchorPages` (`internal/le/doc/index/covering_pages.go`), `ownPathAnchorPages` (`docsread_paths.go`); `TestCoverageAncestorAnchorDoesNotCover` | Ancestor-only `<!-- source: -->` anchor never counts as coverage |
| AC-9 | Done | `checkPlanDocsRead`, `planCheckedRepoPaths` (`internal/le/hookruntime/docsread.go`); `TestWriteDocsReadJudgesPlanPathsAndNewStringOnly`, `TestPretoolWriteeditJudgesSpecPaths` | Grouped unread verdict; skips `remove` lines and untouched `Edit` text |
| AC-10 | Done | `agentDocsRead` (`internal/le/hookruntime/docsread.go`), `translateAntigravityPayload` (`antigravity.go`), `.claude/settings.json`, `.agents/hooks.json`; `TestAgentDocsReadClaudeAndAntigravity`, `TestPretoolAgentRunsDocsRead` | Enforces both spawner read and prompt citation on Claude and Antigravity |
| AC-11 | Done | `checkSubsystemReadmes` (`internal/le/doc/wiring/hierarchy_subsystem.go`), `ParseSubsystemReadme` (`internal/le/doc/index/subsystem_readme.go`); `TestHierarchyChecksSubsystemReadme`, `TestSubsystemReadmeRejectsCoreDesignAsPrimary` | Live `./le doc check hierarchy` passes (`documentation hierarchy is complete`) |
| AC-12 | Done | `CheckBaselineWithRegistries` (`internal/le/doc/coverage/baseline.go`), `scanRegistrationSites` (`coverage.go`); `TestCoverageSeesCLIAndPluginRegistries`, `TestBaselineCheckRefusesNewUncoveredAndGrowth`, `TestDocIndexCheckRunsCoverageBaseline` | Live `./le doc coverage check` and `./le doc index check` pass |
| AC-13 | Done | `derive` (`internal/le/spec/design/documents.go`); `TestSpecDesignDerivesSubsystemPrimaryDoc` | Derives subsystem `README.md` + primary doc while keeping `OwesRow` unchanged |
| AC-14 | Done | `ai/INSTRUCTIONS.md`, `AGENTS.md`, `ai/rules/documentation.md`, `ai/rules/CORE.md`, `docs/contributing/navigating-the-code.md` | `./le ai sync check` and `./le ai rules check condensed` pass |
| AC-15 | Done | `docsHeaderLine` (`internal/le/hookruntime/docsread_paths.go`) using `slogutil.UseColor(os.Stderr)`; `TestDocsGateMessagesHonorNoColor` | Zero ANSI escapes under `NO_COLOR=1` or non-TTY stderr |
| AC-16 | Done | `./le doc coverage report`, `./le doc check hierarchy`, `ai/doc-coverage-baseline.txt` | 154/154 subsystems covered, 0 `core-design.md`-only subsystems, 0 hard-uncovered files, 0 uncovered registries, empty baseline |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestSubsystemReadmeWalksUpToRoot` | Done | `internal/le/doc/index/subsystem_readme_test.go` | Exact name |
| `TestSubsystemReadmeRejectsCoreDesignAsPrimary` | Done | `internal/le/doc/index/subsystem_readme_test.go` | Exact name |
| `TestHierarchyChecksSubsystemReadme` | Done | `internal/le/doc/wiring/hierarchy_test.go` | Exact name |
| `TestCoverageSeesCLIAndPluginRegistries` | Done | `internal/le/doc/coverage/coverage_test.go` | Exact name + AST constant resolution tests |
| `TestCoverageReadsEveryDesignLine` | Done | `internal/le/doc/index/subsystem_readme_test.go` | Exact name |
| `TestCoverageAncestorAnchorDoesNotCover` | Done | `internal/le/doc/index/subsystem_readme_test.go` | Exact name |
| `TestBaselineCheckRefusesNewUncoveredAndGrowth` | Done | `internal/le/doc/coverage/coverage_test.go` | Exact name |
| `BenchmarkCoveragePath` | Done | `internal/le/doc/index/subsystem_readme_test.go` | Measured 532.8 ms/op (see Deviations) |
| `TestDocReadLedgerRecordsReadTool` | Done | `internal/le/hookruntime/docsread_ledger_test.go` | Exact name |
| `TestDocReadLedgerRecordsBashPrint` | Done | `internal/le/hookruntime/docsread_ledger_test.go` | Exact name |
| `TestDocReadLedgerIsPerAgent` | Done | `internal/le/hookruntime/docsread_ledger_test.go` | Exact name |
| `TestWriteDocsReadRequiresSubsystemReadmeAndPrimaryDoc` | Done | `internal/le/hookruntime/docsread_test.go` | Exact name |
| `TestWriteDocsReadWarnsThenBlocksOnEmptyBaseline` | Done | `internal/le/hookruntime/docsread_test.go` | Exact name |
| `TestWriteDocsCoveredNamesProposedReadmeAndDesignDoc` | Done | `internal/le/hookruntime/docsread_test.go` | Exact name |
| `TestWriteDocsReadJudgesPlanPathsAndNewStringOnly` | Done | `internal/le/hookruntime/docsread_test.go` | Exact name |
| `TestAgentDocsReadClaudeAndAntigravity` | Done | `internal/le/hookruntime/docsread_test.go` | Exact name |
| `TestSpecDesignDerivesSubsystemPrimaryDoc` | Done | `internal/le/spec/design/documents_readme_test.go` | Exact name |
| `TestDocsGateMessagesHonorNoColor` | Done | `internal/le/hookruntime/docsread_test.go` | Exact name |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/le/doc/coverage/` (`register.go`, `actions.go`, `coverage.go`, `baseline.go`, tests) | Done | Commits `8f228abdc6`, `ef750b7113`; blank-imported in `internal/le/register.go` |
| `internal/le/doc/index/` (`subsystem_readme.go`, `covering_pages.go`, `actions.go`, `codetodocs.go`, `docstocode.go`, tests) | Done | Commit `8f228abdc6` |
| `internal/le/doc/readrecord/` (`ledger.go`, `ledger_test.go`) | Done | Commit `8f228abdc6` |
| `internal/le/doc/wiring/` (`hierarchy.go`, `hierarchy_subsystem.go`, `docverify.go`, tests) | Done | Commit `8f228abdc6` |
| `internal/le/spec/design/` (`documents.go`, `documents_readme_test.go`) | Done | Commit `8f228abdc6` |
| `internal/le/hookruntime/` (`docsread.go`, `docsread_paths.go`, `antigravity.go`, `lifecycle.go`, `runtime.go`, tests) | Done | Commit `5c4730367b` |
| `internal/le/ai/hooks/` (`actions.go`, `fixtures.go`, `parity_test.go`) | Done | Commit `5c4730367b` (used existing `fixtures.go` and `parity_test.go` rather than new files) |
| `.claude/settings.json`, `.claude/hooks/README.md`, `.agents/hooks.json` | Done | Commit `5c4730367b` |
| `ai/INSTRUCTIONS.md`, `AGENTS.md`, `ai/INDEX.md`, `ai/rules/points/documentation/...`, `ai/rules/{documentation,CORE}.md`, `docs/contributing/{navigating-the-code,running-commands,spec-workflow,documentation-testing}.md` | Done | Commits `76210d4437`, `8f228abdc6`, `5c4730367b`, and Commit A |
| `ai/doc-coverage-baseline.txt`, `docs/architecture/gtsm.md`, 154 subsystem `README.md` files, retargeted `// Design:` headers | Done | Commits `5c4730367b`, `0edaa221b3`, `04251ea6cb`, `ef750b7113`, `8d7dca4e80` |

### Audit Summary
- **Total items:** 49 (5 task parts + 16 ACs + 18 TDD unit tests + 10 declared subsystem/file groups)
- **Done:** 49
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (A-2 latency 532.8 ms/op vs 300 ms; fixture files kept in existing `fixtures.go` / `parity_test.go` — recorded in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Every navigable subsystem owns a concise local `README.md` and a dedicated primary `docs/architecture/` design doc (never catch-all `core-design.md`) while preserving the many-to-many graph | Live CLI gate output | `./le doc coverage report`: `subsystems: 154 (covered=154 uncovered=0 missing-readme=0 missing-primary=0 catch-all-primary=0)`, `files: 8559 (covered=8259 nominal=128 core-design-only=172 missing-readme=0 hard-uncovered=0)`; `./le doc check hierarchy`: `documentation hierarchy is complete`; `./le doc index check`: `checked 638 design docs`, `checked 16274 code paths, 1143 packages`, `all references valid` |
| New packages, components, plugins, and CLI-root plugins (`command/registry.RegisterRoot`) cannot land without documentation coverage | Unit tests + live CLI gate | `TestCoverageSeesCLIAndPluginRegistries` and `TestBaselineCheckRefusesNewUncoveredAndGrowth` (`internal/le/doc/coverage/coverage_test.go`); live `./le doc coverage report`: `registries: plugins=97 cli-roots=29 uncovered=0`; `./le doc coverage check`: `documentation coverage baseline check passed` with 0-entry `ai/doc-coverage-baseline.txt` |
| Agents follow one documented 6-step reading protocol before editing, planning, or delegating | Sync & rule gates | `./le ai sync check`: `generated agent files in sync`; `./le ai rules check condensed`: `checked 35 rules, ai/rules/TRIGGERS.md up to date`, `checked 10 rules, ai/rules/CORE.md up to date` |
| Claude Code and Antigravity hooks mechanically enforce reading subsystem `README.md`, primary design doc (even with no `## Design decisions`), and declared `// Design:` pages before edits, spec writes, and subagent spawns, switching to blocking automatically when baseline empties | Unit tests + hook fixtures + live harness probes | `TestWriteDocsReadRequiresSubsystemReadmeAndPrimaryDoc`, `TestWriteDocsReadWarnsThenBlocksOnEmptyBaseline`, `TestAgentDocsReadClaudeAndAntigravity`, `TestSpecDesignDerivesSubsystemPrimaryDoc` (`internal/le/hookruntime/`, `internal/le/spec/design/`); live AC-6 & A-1 verification: Claude `pretool-writeedit` exited 2 with `BLOCKED:`, and Antigravity `invoke_subagent` `pretool-agent` returned `decision=deny` and blocked the main thread's subagent spawn until `internal/core/README.md`, `docs/contributing/navigating-the-code.md`, and `docs/features/ai-first.md` were read and cited |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none (all in-scope items AC-1..AC-16 complete; retiring the 15 coarse `ai/doors/*.md` files is explicitly out of scope per D-9; retiring the folded skeleton `spec-code-can-land-with-no-design-doc` happens in its own commit because `oneStem` in `internal/le/commit/review.go` enforces one spec removal per commit) | N-A | N-A |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/docs-read-before-authoring-8308c3e2-72f8-400d-aea5-a00ec0cddedd.md` |
| `./le spec review check` | `review_gate: OK (440 code files, clean, hashes match tmp/review/docs-read-before-authoring-8308c3e2-72f8-400d-aea5-a00ec0cddedd.md)` |
| Rounds | 1 |
| Reviewer lenses used | logic+wiring, security+fail-closed+edge-cases, style+docs+design-documents (plus `/ze-review-spec` AC/test/file audit) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | NOTE (doc currency repaired at Step 4) | `docs/contributing/documentation-testing.md` still listed 14 stages for `./le doc check all` and 5 invariants for `./le doc check hierarchy` after Phase 3 added `docCoverageStage` and `subsystem-readme` | `docs/contributing/documentation-testing.md` | Updated stage count (14 -> 15), hierarchy invariants (5 -> 6), and added `./le doc coverage check` with source anchors in Commit A |
| — | — | 0 BLOCKER, 0 ISSUE (2 non-blocking NOTEs: A-2 benchmark 532.8 ms/op recorded as broken assumption; folded `spec-code-can-land-with-no-design-doc` retired separately per `oneStem`) | All 7 `Spec-work: docs-read-before-authoring` commits (440 reviewable code files + docs) | Recorded in Deviations, Mistake Log, and Pre-Commit Verification |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/le/doc/coverage/{register,actions,coverage,baseline,coverage_test,coverage_wiring_test}.go` | Yes | `ls -1` verified all 6 files present on disk (`8f228abdc6`, `ef750b7113`) |
| `internal/le/doc/index/{subsystem_readme,covering_pages,subsystem_readme_test}.go` | Yes | `ls -1` verified all 3 files present on disk (`8f228abdc6`) |
| `internal/le/doc/readrecord/{ledger,ledger_test}.go` | Yes | `ls -1` verified both files present on disk (`8f228abdc6`) |
| `internal/le/doc/wiring/hierarchy_subsystem.go`, `internal/le/spec/design/documents_readme_test.go` | Yes | `ls -1` verified both files present on disk (`8f228abdc6`) |
| `internal/le/hookruntime/{docsread,docsread_paths,docsread_test,docsread_ledger_test,docsread_wiring_test}.go` | Yes | `ls -1` verified all 5 files present on disk (`5c4730367b`) |
| `ai/doc-coverage-baseline.txt`, `docs/architecture/gtsm.md`, `internal/core/README.md` + 153 subsystem `README.md` files | Yes | `ls -1` verified; `wc -l ai/doc-coverage-baseline.txt` = 3 header comment lines (0 entries); `./le doc coverage report` confirms 154/154 subsystems covered |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-3 | Per-agent `.doc-read-<fingerprint>` ledger records `Read`/`read_file` and plain `cat`/`sed -n`/`head`/`tail` per agent, rejecting `grep`/`rg` and parent inheritance | `grep` confirmed `TestDocReadLedgerRecordsReadTool`, `TestDocReadLedgerRecordsBashPrint`, `TestDocReadLedgerIsPerAgent` in `internal/le/hookruntime/docsread_ledger_test.go`; verified `recordDocReadPath`, `bashDocRead`, `docLedgerFile` in `docsread.go` |
| AC-4..AC-8 | Required pages (`README.md`, primary doc, `// Design:`), warn-to-block baseline switch, uncovered proposal text, and no ancestor-anchor coverage | `grep` confirmed `TestWriteDocsReadRequiresSubsystemReadmeAndPrimaryDoc`, `TestWriteDocsReadWarnsThenBlocksOnEmptyBaseline`, `TestWriteDocsCoveredNamesProposedReadmeAndDesignDoc` (`docsread_test.go`), `TestCoverageReadsEveryDesignLine`, `TestCoverageAncestorAnchorDoesNotCover` (`subsystem_readme_test.go`); live Claude `pretool-writeedit` returned exit 2 `BLOCKED:` on empty baseline |
| AC-9..AC-10 | Grouped `plan/` unread verdict (`new_string`-only on `Edit`) and Claude `Task\|Agent` + Antigravity `invoke_subagent` brief read + citation gate | `grep` confirmed `TestWriteDocsReadJudgesPlanPathsAndNewStringOnly`, `TestAgentDocsReadClaudeAndAntigravity` (`docsread_test.go`), `TestPretoolWriteeditJudgesSpecPaths`, `TestPretoolAgentRunsDocsRead` (`docsread_wiring_test.go`); live Antigravity `invoke_subagent` `pretool-agent` returned `decision=deny` until required docs were read and cited |
| AC-11..AC-12 | `./le doc check hierarchy` subsystem `README.md` validation + `./le doc coverage check` shrink-only baseline & dual-registry discovery | Live `./le doc check hierarchy`: `documentation hierarchy is complete`; `./le doc coverage check`: `documentation coverage baseline check passed`; `./le doc index check`: `all references valid`; `grep` confirmed `TestHierarchyChecksSubsystemReadme`, `TestCoverageSeesCLIAndPluginRegistries`, `TestBaselineCheckRefusesNewUncoveredAndGrowth` |
| AC-13..AC-15 | `./le spec design documents` subsystem primary doc derivation, 6-step protocol sync, and `NO_COLOR` STE refusals | `grep` confirmed `TestSpecDesignDerivesSubsystemPrimaryDoc` (`documents_readme_test.go`) and `TestDocsGateMessagesHonorNoColor` (`docsread_test.go`); live `./le ai sync check` (`generated agent files in sync`) and `./le ai rules check condensed` (35 rules / 10 core rules up to date) |
| AC-16 | Full Audit A + Audit B complete with empty baseline | Live `./le doc coverage report`: `subsystems: 154 (covered=154 uncovered=0 missing-readme=0 missing-primary=0 catch-all-primary=0)`, `files: 8559 (covered=8259 nominal=128 core-design-only=172 missing-readme=0 hard-uncovered=0)`, `registries: plugins=97 cli-roots=29 uncovered=0`; `ai/doc-coverage-baseline.txt` has 0 entries |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `./le ai hooks pretool-writeedit`, `pretool-bash`, `pretool-agent`, `mark-source-read` (Claude `.claude/settings.json` & Antigravity `.agents/hooks.json`) | N-A (native `le` hook dispatcher; tested via `internal/le/hookruntime/docsread_wiring_test.go`, `internal/le/ai/hooks/fixtures.go`, `parity_test.go`, and live harness probes) | Yes — `TestPretoolWriteeditRunsDocsRead`, `TestPretoolWriteeditRunsDocsCovered`, `TestPretoolWriteeditJudgesSpecPaths`, `TestPretoolAgentRunsDocsRead`, `TestSettingsWiresEveryNativeAction` all present and wired in `nativeHookActions`, `.claude/settings.json`, and `.agents/hooks.json` |
| `./le doc coverage`, `./le doc check hierarchy`, `./le doc index check`, `./le doc check all`, `./le spec design documents` | N-A (native `le` CLI commands; tested via `coverage_wiring_test.go`, `hierarchy_test.go`, `docverify_test.go`, `documents_readme_test.go`, and live `./le doc check all`) | Yes — `TestDocCoverageReportAction`, `TestHierarchyChecksSubsystemReadme`, `TestDocIndexCheckRunsCoverageBaseline`, `TestSpecDesignDerivesSubsystemPrimaryDoc` all present; live `./le doc check all` passed (`Documentation tests PASSED`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Live Claude `pretool-writeedit` (exit 2 `BLOCKED:`) and live Antigravity `invoke_subagent` `pretool-agent` (`decision=deny` blocking main thread spawn until required docs were read and cited), plus `TestAgentDocsReadClaudeAndAntigravity` |
| A-2 | broken | `BenchmarkCoveragePath` measured 532.8 ms/op after `git ls-files` optimization in `codetodocs.go` (down from 2,196 ms/op; exceeds 300 ms estimate, well within 30 s hook timeout; recorded in Mistake Log and Deviations) |
| A-3 | confirmed | `TestDocReadLedgerRecordsReadTool` (`internal/le/hookruntime/docsread_ledger_test.go`) and `translateAntigravityRead` (`antigravity.go`, `antigravity_test.go`) confirm both Claude `Read` and Antigravity `read_file` record tracked `.md` reads |
| A-4 | confirmed | `bashGovernedWrite` (`internal/le/hookruntime/bash_governed_taint.go`) verified blocking shell writes to `plan/` and `ai/rules/` |
| A-5 | confirmed | `TestCoverageSeesCLIAndPluginRegistries` (`internal/le/doc/coverage/coverage_test.go`) and live `./le doc coverage report` (`registries: plugins=97 cli-roots=29 uncovered=0`) |
| A-6 | confirmed | `TestSubsystemReadmeWalksUpToRoot` (`internal/le/doc/index/subsystem_readme_test.go`) and live `./le doc coverage report` (`files: 8559 missing-readme=0`) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Category 10 (Test infrastructure): `.claude/hooks/README.md` hook wiring and runtime families | `internal/le/hookruntime/runtime.go` (`nativeHookActions`), `docsread.go`, `.claude/settings.json`; `./le doc check all` passed | Yes |
| Category 12 & 17 (Internal architecture & examples): `ai/INSTRUCTIONS.md`, `AGENTS.md`, `ai/rules/documentation.md`, `ai/rules/CORE.md`, `ai/INDEX.md`, `docs/contributing/{navigating-the-code,running-commands,spec-workflow,documentation-testing}.md` | Verified against `internal/le/doc/coverage/actions.go`, `internal/le/doc/readrecord/ledger.go`, `internal/le/spec/design/documents.go`, `internal/le/doc/wiring/{docverify.go,hierarchy_subsystem.go}`; `./le ai sync check`, `./le ai rules check condensed`, and `./le doc check all` passed | Yes |
| Category 16 (Source anchors on changed files): all `<!-- source: -->` anchors across `docs/`, `ai/patterns/`, `features/`, `ai/doors/` | `./le doc index check`: `checked 638 design docs, ai/DOCS-TO-CODE.md up to date`, `checked 16274 code paths, 1143 packages`, `all references valid`; `./le repo check`: `all checks passed` | Yes |
| Categories 1–9, 11, 13–15 (Operator features, config, ze CLI, API/RPC, plugins, guides, wire, SDK, RFCs, comparison, route metadata, Prometheus, product registries) | `git diff-tree` over Phases 1–5 confirmed zero product Go/YANG edits (only `internal/le/`, `.claude/`, `.agents/`, `ai/`, `docs/`); Phases 6–7 touched only `// Design:` comments and `README.md` / `docs/architecture/` files | Yes |

## Core Insight

Gating only `## Design decisions` tables left 88% of `docs/architecture/` pages unread. Pairing a concise local `<subsystem>/README.md` next to the code (naming one dedicated primary `docs/architecture/` design doc and cross-cutting reads) with an automatically arming shrink-only baseline ratchet closes the blank-slate self-redesign loop across both Claude Code and Antigravity while preserving the full many-to-many cross-cutting graph.
