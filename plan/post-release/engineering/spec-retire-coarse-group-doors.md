# Spec: Retire Coarse Group Doors in Favor of Local Code Indexes and Platform Door

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | tooling |
| Priority | P2 |
| Subsystem | evidence |
| Release reason | Post-release engineering follow-up to `spec-docs-read-before-authoring` (closed in `8aa893623d`): replaces the 14 overlapping coarse `ai/doors/*.md` group summaries with local code `README.md` indexes across the remaining non-subsystem code trees while keeping `ai/doors/system.md` as the single platform door |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-13 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Part 1 (`spec-docs-read-before-authoring`, closed in `8aa893623d`) installed the two-layer documentation architecture: 154 subsystem `README.md` indexes beside Go code under `internal/component/`, `internal/plugins/`, `internal/component/bgp/plugins/`, and `internal/core/`, each pointing to one dedicated primary design document under `docs/architecture/`, enforced by `./le doc coverage check` (now at 0 baseline entries) and blocking read gates on both Claude Code and Antigravity.

Fourteen coarse group doors still sit beside `ai/doors/system.md` (`access-security.md`, `api-surfaces.md`, `appliance.md`, `bgp-engine.md`, `bgp-plugins.md`, `commands-cli.md`, `config-yang.md`, `core.md`, `forwarding.md`, `hub-engine.md`, `le-tooling.md`, `plugin-infra.md`, `routing-protocols.md`, `system-plugins.md`; 2,008 lines / 144,734 bytes total). They now cause three problems:

1. **Duplicate context tax on every edit.** For all 154 subsystem directories, the edit gate (`writeDesignDoorsRead`) and spec gate (`writeSpecDoorsRead`) force agents to read a 100-to-200-line coarse group door whole in addition to `ai/doors/system.md`, the local `<subsystem>/README.md`, the dedicated primary `docs/architecture/` design doc, and `// Design:` pages.
2. **Uncovered non-subsystem code trees.** Twenty-four code and operational trees outside the original 154 subsystem directories (`cmd/*`, `pkg/*`, remaining top-level `internal/*` trees such as `internal/le`, `internal/test`, `internal/appliance`, `internal/exabgp`, `internal/chaos`, `internal/install`, `internal/analyze`, `internal/perf`, `internal/mrt`, `internal/graph`, `internal/iter`, `internal/thirdparty`, plus `deploy`, `test`, and `examples/plugin` — roughly 7,000 Go files) currently lack local `README.md` indexes and rely solely on coarse group doors for pre-edit orientation.
3. **Architecture reports coupled to coarse doors.** `./le arch doctor-coverage report` and `./le arch error-inventory report` group uncovered sites via `hookruntime.DoorsCovering(root)`. Deleting the 14 coarse doors without migrating those two reports would collapse all 14 groups into a single `ai/doors/system.md` bucket.

Goal (per Thomas's 2026-12-13 decisions P2-D1, P2-D2, and P2-D3):

- **P2-D1 (Option A):** Expand `docindex.RequiredSubsystemDirs` and `docindex.FindSubsystemReadme` to cover the remaining non-subsystem code trees (`cmd/*`, `pkg/*`, every other top-level `internal/*` directory, plus `deploy`, `test`, and `examples/plugin`), create valid local `README.md` indexes for each (with a new dedicated `docs/architecture/le-tooling.md` primary design doc for `internal/le` so every required `README.md` keeps the strict `docs/architecture/` invariant), migrate every unique contract and trap from the 14 coarse doors into `ai/doors/system.md` or the owning `docs/architecture/` / `docs/contributing/` page with zero knowledge loss, and retire all 14 coarse group doors while keeping `ai/doors/system.md` as the single platform door.
- **P2-D2:** Migrate `./le arch doctor-coverage` and `./le arch error-inventory` grouping from `hookruntime.DoorsCovering(root)` to subsystem directories (`docindex.SubsystemOf(root, file)`) so both reports retain granular, subsystem-scoped grouping without coarse doors.
- **P2-D3:** Leave the existing `ready` and `in-progress` specs untouched so Thomas's recorded approval digests remain valid (`specdesign.Admit` validates by `DesignDigest` and never re-opens retired door files), sweep retired coarse-door rows from unapproved (`design`, `skeleton`, `blocked`) specs, and teach `./le spec design carry` (`internal/le/spec/design/carry.go`) to allow dropping non-`departs` rows that name retired (missing) coarse `ai/doors/<name>.md` pages if a `ready` spec is later carried.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform-wide door retained as the single door under `ai/doors/`
  → Decision: `ai/doors/system.md` (`<!-- door-base: pkg cmd internal -->`) stays mandatory and whole-read before any code or spec edit; platform-wide cross-cutting contracts (process-local `report` vs SDK `report-issue`, core types in `pkg/plugin/sdk` signatures, `TestNormalZeLinksNoInternalLe`) belong here rather than in retired coarse doors.
  → Constraint: `doorindex.Load` and `writeDesignDoorsRead` require `ai/doors/system.md` to remain present with a valid single-line `<!-- door-base: ... -->` header; `ai/doors/system.md` currently cites `ai/doors/hub-engine.md`, which MUST be updated to `docs/architecture/hub-architecture.md`.
- [ ] `ai/doors/le-tooling.md` - Coarse door currently covering `internal/le`, `internal/test`, `internal/analyze`, `internal/chaos`, `internal/mrt`, `internal/perf`, `cmd/ze/ze_le_register.go`, `test`
  → Decision: Migrate all unique `le` architecture rules and traps (directional `TestNormalZeLinksNoInternalLe`, `leroot.RegisterBeforeDispatch`, `le` binary staging/rollback, `gitVerbRun` prefix trap, runner stdin vacuity trap, session identity trap, full-disk trap) into a dedicated `docs/architecture/le-tooling.md` primary design doc and `internal/le/README.md` before retiring `ai/doors/le-tooling.md`.
  → Constraint: `internal/le/test/unit/pkg_test.go` (`shortActionSurfaces`) pins `ai/doors/le-tooling.md` as a surface showing `./le test unit pkg path `; replacing it with `internal/le/README.md` (and `docs/architecture/le-tooling.md`) keeps the short-action coverage intact without weakening the test.
- [ ] `docs/contributing/navigating-the-code.md` - Canonical owner of the 6-step reading protocol and subsystem `README.md` format
  → Decision: Step 2 of the 6-step reading protocol simplifies from `ai/doors/system.md` plus a covering coarse door to `ai/doors/system.md` alone, while Step 3 (`<subsystem>/README.md`) now covers every code tree under `internal/`, `cmd/`, `pkg/`, plus `deploy/`, `test/`, and `examples/plugin/`.
  → Constraint: Keep the strict `ParseSubsystemReadme` invariant requiring `## Primary design document (read first)` to resolve to an existing file under `docs/architecture/` that is never `docs/architecture/core-design.md`.
- [ ] `docs/contributing/spec-workflow.md` - Governs `## Design documents` derivation, `## Design decisions`, `carry`, and `Admit`
  → Decision: Teaching `carry.go` to permit dropping non-`departs` rows that name retired (missing) coarse `ai/doors/<name>.md` pages is a narrow, explicit departure from the 2026-11-24 `## Design decisions` row (`It forbids` currently prohibits `"a removed row"` in carry-over). That departure MUST be recorded as a `departs` row in `## Design documents`, presented under `### Documents departed from`, and updated in `docs/contributing/spec-workflow.md` once Thomas approves.
  → Constraint: `carry.go` MUST still refuse dropping any `departs` row, any row naming `ai/doors/system.md`, any row naming a page that still exists on disk, or any row naming a non-door page.
- [ ] `docs/architecture/doctor-and-health-checks.md` - Documents `./le arch doctor-coverage report` grouping and JSON/text output
  → Decision: Migrate `doctor-coverage report` from coarse door areas to subsystem directories derived from `docindex.SubsystemOf(root, file)`.
  → Constraint: Preserve `doctor-coverage check` and the `./le commit create` change-set gate semantics untouched (neither uses grouping).
- [ ] `docs/contributing/error-inventory.md` - Documents `./le arch error-inventory report` rows, columns, and JSON output
  → Decision: Migrate `error-inventory report` row grouping from coarse `door` / `doors` to `subsystem` derived from `docindex.SubsystemOf(root, file)`.
  → Constraint: Preserve merge precedence (`operator-error` -> `doctor-coverage` -> `writer`), status classification, pre-rank ordering, checkout floors, and commit-gate refusal behavior untouched.
- [ ] `docs/contributing/documentation-testing.md` - Documents `./le doc check hierarchy` and `./le doc coverage check`
  → Decision: Update the `subsystem-readme` hierarchy description to include the expanded required code trees beyond `internal/`.
  → Constraint: `./le doc check all` (all 15 stages) and `./le doc coverage check` MUST pass with 0 findings and an empty `ai/doc-coverage-baseline.txt`.
- [ ] `docs/contributing/running-commands.md` - Documents `le` launcher, hooks, and `## Design decisions` for `GOTMPDIR` and cache floor
  → Decision: Preserve both 2026-12-07 `## Design decisions` rows untouched (`<cache home>/zt` and 90-minute cache floor).
  → Constraint: Update any coarse-door prose references while keeping launcher and cache rules unchanged.
- [ ] `docs/architecture/core-design.md` - Cross-cutting design doc linked by `doorindex`, `hookruntime`, `doc/wiring`, and `ai/hooks`
  → Decision: Preserve all 23 `## Design decisions` rows (BGP, VPP, firewall, MPLS, authz, policy) untouched.
  → Constraint: Never use `docs/architecture/core-design.md` as any code tree's primary design document.
- [ ] `docs/architecture/api/commands.md` - Cross-cutting command design doc linked by `internal/le/test/unit` and `internal/le/le/root`
  → Decision: Preserve all 23 `## Design decisions` rows (pipes, views, limits, RIB shortcuts) untouched.
  → Constraint: Migrate the `ze cli -c` local-vs-SSH split note from `ai/doors/commands-cli.md` into `docs/architecture/api/commands.md` if absent.

**Key insights:**
- `doorindex.Load`, `writeDesignDoorsRead`, `writeSpecDoorsRead`, `readgate.go`, `docwiring.checkDoorTargets`, and `docindex.IsAnchorSource` already work cleanly when `ai/doors/` contains only `README.md` and `system.md` (with `<!-- door-base: pkg cmd internal -->`).
- Expanding `RequiredSubsystemDirs` structurally to immediate children of `cmd/`, `pkg/`, and every non-parent child of `internal/` (plus `deploy`, `test`, `examples/plugin`) requires zero hardcoded lists of individual non-subsystem Go directories — any new top-level `cmd/<bin>`, `pkg/<lib>`, or `internal/<area>` automatically owes a `README.md`.
- Every one of the 24 newly required trees except `internal/le` already has an existing dedicated design document under `docs/architecture/`; adding `docs/architecture/le-tooling.md` keeps the `docs/architecture/` invariant strict and uniform across all 178 code trees.
- Teaching `carry.go` to permit dropping non-`departs` rows for retired coarse doors is a narrow departure from `docs/contributing/spec-workflow.md` (`## Design decisions`, 2026-11-24) and is explicitly tracked as a `departs` row for Thomas's approval.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/doc/index/subsystem_readme.go` - `RequiredSubsystemDirs` and `isRequiredSubsystemDir` cover only `internal/component/*`, `internal/plugins/*`, `internal/component/bgp/plugins/*`, `internal/core`, and `MajorCoreSubsystems` (154 directories total). `ParseSubsystemReadme` enforces four sections and requires `## Primary design document (read first)` under `docs/architecture/` (never `core-design.md`).
- [ ] `internal/le/doc/index/covering_pages.go` - `CoveringPagesWithCache` resolves `FindSubsystemReadme`, `// Design:` headers, and anchors into `RequiredPages` and classifies coverage. Non-subsystem files currently have `SubsystemDir == ""` and owe only `// Design:` pages.
- [ ] `internal/le/doc/coverage/coverage.go` - `BuildReportWithRegistries` reports subsystem coverage across `docindex.RequiredSubsystemDirs(root)`, walks production Go files under `internal`, `cmd`, `pkg`, and checks live plugin and CLI-root registries.
- [ ] `internal/le/doc/wiring/hierarchy.go` and `internal/le/doc/wiring/hierarchy_subsystem.go` - `checkDoorTargets` loads `doorindex.Load(root)` and validates every `<!-- door-base: ... -->` path; `checkNonDocsIndexTrees` verifies `ai/doors/README.md` links every sibling markdown file; `checkSubsystemReadmes` validates every directory in `docindex.RequiredSubsystemDirs(root)`.
- [ ] `internal/le/doc/doorindex/doorindex.go` - `Load` parses `<!-- door-base: ... -->` on every `.md` under `ai/doors/` except `README.md`; `Covering` returns longest-prefix matches. Works identically with `ai/doors/system.md` as the sole door.
- [ ] `internal/le/hookruntime/doors_covering.go` - `DoorsCovering` wraps `doorindex.Load(root).Covering` for `arch/doctorcoverage` and `arch/errorinventory`.
- [ ] `internal/le/hookruntime/writeedit.go`, `internal/le/hookruntime/specdoors.go`, `internal/le/hookruntime/lifecycle.go`, `internal/le/hookruntime/docsread.go` - `writeDesignDoorsRead` and `writeSpecDoorsRead` gate code and spec edits on `ai/doors/system.md` plus `doors.Covering` / `derivedDoors`, and `unreadSections` gates `## Design decisions`; `writeDocsRead` and `agentDocsRead` gate on local `README.md`, primary design doc, and `// Design:` pages. Several refusal strings and `hookSubagentContext` still instruct agents to read "the door covering the file" in plural.
- [ ] `internal/le/arch/doctorcoverage/actions.go`, `internal/le/arch/doctorcoverage/doctorcoverage.go`, `internal/le/arch/doctorcoverage/report.go` - `scanCheckout` calls `hookruntime.DoorsCovering(tree)` and attaches `Site.Doors []string`; `treeReport` groups uncovered sites by `DoorGroup` (`json:"doors"`, `Door string json:"door"`) and `PackageGroup`.
- [ ] `internal/le/arch/errorinventory/inventory.go`, `internal/le/arch/errorinventory/report.go`, `internal/le/arch/errorinventory/actions_test.go` - `Scan` calls `hookruntime.DoorsCovering(root)` and populates `Row.Doors []string` (`json:"doors"`), rendered in text as `door=<pages>`.
- [ ] `internal/le/spec/design/documents.go`, `internal/le/spec/design/check.go`, `internal/le/spec/design/carry.go`, `internal/le/spec/design/admission.go` - `derive` includes `doorindex.SystemDoor`, local `README.md`, primary design doc, `// Design:` pages, anchored architecture pages, and `doors.Covering`; `judgeRow` fails when a `## Design documents` row names a missing file; `carryChanges` refuses any removed approved row; `Admit` validates already-approved `ready`/`in-progress` specs by `DesignDigest` without re-reading door files.
- [ ] `internal/le/spec/mechanisms/specmechanisms.go` - `refusal` points authors to `ai/doors/, docs/architecture/ and plan/learned/DESIGN-HISTORY.md`.
- [ ] `internal/le/test/unit/pkg_test.go` - `shortActionSurfaces` includes `"ai/doors/le-tooling.md"` and asserts `./le test unit pkg path ` appears without tagless `go test` or `bin/le`.
- [ ] `internal/le/doc/citation/policed_test.go` - `TestCorpusCoversLiveAIDocuments` asserts `InCorpus("ai/doors/le-tooling.md")`.
- [ ] `internal/le/ai/hooks/fixtures.go` - Seals `hookSourcesDigest` over `hookruntime`, `doc/consistency`, `doc/readrecord`, `spec/design`, etc., plus `fixtureSiteDigest` over hook refusal site needles.
- [ ] `internal/le/ai/rules/changeset.go`, `internal/le/le/root/heavy_test.go`, `internal/component/bgp/policyview/view.go`, `internal/component/plugin/server/server_events.go`, `docs/architecture/ike/ipsec-dataplane-inspection.md`, `internal/le/vendorpatch/patches/netlink-route-probe-ipv4.patch` - Live source/doc/patch citations of retired coarse doors (`le-tooling.md`, `core.md`, `bgp-engine.md`, `config-yang.md`, `access-security.md`, `forwarding.md`).

**Behavior to preserve:**
- `ai/doors/system.md` remains required and whole-read before any code edit (`writeDesignDoorsRead`) or spec edit (`writeSpecDoorsRead`).
- `## Design decisions` section-read gating (`unreadSections`), `writeDocsCovered`, `writeDocsRead`, `bashDocRead`, and `agentDocsRead` continue blocking when `ai/doc-coverage-baseline.txt` is empty.
- `./le doc check all` (all 15 stages), `./le doc check hierarchy`, and `./le doc coverage check` continue passing with 0 findings and 0 baseline entries.
- `doorindex.Load` and `doorindex.Index.Covering` keep their general `<!-- door-base: ... -->` engine unchanged (so synthetic fixtures with multiple doors and future platform doors work identically).
- Already-approved `ready` (14) and `in-progress` (3) specs remain untouched on disk so their recorded `Design-approved:` digests stay valid without re-approval.
- `./le arch doctor-coverage check`, `./le arch error-inventory check`, and both commit-time `changecheck` gates keep identical refusal logic, floors, and exit codes.
- `internal/le/vendorpatch/patches/netlink-route-probe-ipv4.patch` continues applying cleanly and matching any vendorpatch checksum/verification test.

**Behavior to change:**
- Expand `docindex.RequiredSubsystemDirs` and `docindex.FindSubsystemReadme` to cover all top-level code trees (`cmd/*`, `pkg/*`, remaining `internal/*`) plus `deploy`, `test`, and `examples/plugin`, and add `docindex.SubsystemOf(root, relPath)` as the single subsystem-grouping lookup.
- Add valid local `README.md` indexes for all 24 newly required code trees and add `docs/architecture/le-tooling.md` as `internal/le`'s primary design doc.
- Migrate every unique contract and trap from the 14 coarse group doors into `ai/doors/system.md` or the owning `docs/architecture/` / `docs/contributing/` page, then remove all 14 coarse group doors and update `ai/doors/README.md`, `ai/doors/system.md`, the 154 existing `internal/**/README.md` files, rules, skills, templates, docs, and policed source citations.
- Migrate `./le arch doctor-coverage report` and `./le arch error-inventory report` grouping from `hookruntime.DoorsCovering(root)` to `docindex.SubsystemOf(root, file)` (replacing `doors`/`door` grouping fields with `subsystems`/`subsystem` in report structs and text/JSON output, and removing the now-unused `hookruntime.DoorsCovering` wrapper).
- Teach `./le spec design carry` (`internal/le/spec/design/carry.go`) to allow dropping approved non-`departs` rows naming retired (missing) coarse `ai/doors/<name>.md` pages, reporting `rows-dropped`, and sweep retired coarse-door rows from unapproved (`design`, `skeleton`, `blocked`) specs.
- Update singular-door wording in `hookruntime` and `spec/mechanisms` and re-seal `internal/le/ai/hooks/fixtures.go`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Subsystem `README.md` discovery & parser | `internal/le/doc/index/subsystem_readme.go` (`RequiredSubsystemDirs`, `FindSubsystemReadme`, `ParseSubsystemReadme`) | Discovers 154 required subsystem directories under `internal/{component,plugins,component/bgp/plugins,core}`, parses four required sections, and enforces a dedicated `docs/architecture/` primary doc | Extends: widens `RequiredSubsystemDirs` and `isRequiredSubsystemDir` structurally to cover `cmd/*`, `pkg/*`, remaining `internal/*`, `deploy`, `test`, `examples/plugin`, and adds `SubsystemOf(root, relPath)` for arch grouping |
| Documentation coverage report & shrink-only baseline | `internal/le/doc/coverage/coverage.go` (`BuildReportWithRegistries`) and `baseline.go` (`CheckBaseline`) | Reports coverage across all `RequiredSubsystemDirs`, production Go files under `internal/`, `cmd/`, `pkg/`, and live registries; blocks new gaps via `ai/doc-coverage-baseline.txt` | Extends: automatically evaluates the expanded required code trees and verifies 0 uncovered units and 0 baseline entries |
| Hierarchy gate (`le doc check hierarchy`) | `internal/le/doc/wiring/hierarchy.go` (`checkDoorTargets`, `checkNonDocsIndexTrees`) and `hierarchy_subsystem.go` (`checkSubsystemReadmes`) | Validates `ai/doors/` `door-base` headers, `ai/doors/README.md` sibling links, and every required `README.md` | Extends: automatically validates all 24 new `README.md` files and validates `ai/doors/system.md` as the sole door |
| Door index & whole-read gate | `internal/le/doc/doorindex/doorindex.go` (`Load`, `Index.Covering`) and `internal/le/hookruntime/{writeedit,specdoors}.go` (`writeDesignDoorsRead`, `writeSpecDoorsRead`) | Requires reading `ai/doors/system.md` and covering doors whole before code/spec edits | Preserves & simplifies: keeps the engine intact for `ai/doors/system.md`, removes the 14 coarse group door files, and updates singular-door refusal/startup wording |
| `hookruntime.DoorsCovering` | `internal/le/hookruntime/doors_covering.go` (`DoorsCovering`) | Exposes `doorindex.Load(root).Covering` solely for `arch/doctorcoverage` and `arch/errorinventory` | Replaces: both callers switch to `docindex.SubsystemOf(root, file)` and the unused `DoorsCovering` wrapper is removed (per `ai/rules/no-layering.md`) |
| `doctor-coverage` & `error-inventory` reports | `internal/le/arch/doctorcoverage/{actions,doctorcoverage,report}.go` and `internal/le/arch/errorinventory/{inventory,report}.go` | Groups uncovered problem sites and message rows by coarse `DoorsCovering` | Extends: switches grouping to subsystem directories (`docindex.SubsystemOf`), replacing `doors`/`door` with `subsystems`/`subsystem` |
| Spec approval carry-over | `internal/le/spec/design/carry.go` (`carryChanges`, `carryAnswer`) | Carries Thomas's earlier approval across added `## Design decisions` rows and renamed quotes while refusing removed rows | Extends (with explicit departure): permits dropping non-`departs` rows that name retired (missing) coarse `ai/doors/<name>.md` pages, reporting `rows-dropped`, while still refusing removed `departs` rows, `ai/doors/system.md`, or existing/non-door pages |
| Hook source seal & fixture catalog | `internal/le/ai/hooks/fixtures.go` (`hookSourcesDigest`, `fixtureSiteDigest`) | Detects unreviewed drift in native hook runtime and fixture needles | Extends: re-seals digests after updating singular-door hook wording and removing `doors_covering.go` |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- **Code/spec edit & subagent delegation:** `PreToolUse` / `PostToolUse` hook calls routed through `./le ai hooks <event>` (`internal/le/hookruntime`).
- **Documentation checks:** `./le doc check hierarchy`, `./le doc coverage report|check`, `./le doc check all`.
- **Architecture audits:** `./le arch doctor-coverage report [| json]`, `./le arch error-inventory report [| json]`.
- **Spec approval carry-over:** `./le spec design carry spec <path>`.

### Transformation Path
1. **Path to subsystem & required docs:** A checkout-relative path enters `docindex.FindSubsystemReadme(root, relPath)` (backed by the widened `isRequiredSubsystemDir`), returning the nearest enclosing code-tree directory (e.g. `internal/le`, `cmd/ze`, `pkg/plugin`, `internal/component/bgp`, `test`), its `README.md`, and its `docs/architecture/` primary design document via `ParseSubsystemReadme`.
2. **Door & doc read gating:** `writeDesignDoorsRead` / `writeSpecDoorsRead` require `ai/doors/system.md` (whole) plus `## Design decisions` sections; `writeDocsRead` / `agentDocsRead` require the enclosing `README.md`, primary design doc, and `// Design:` pages from the per-agent ledger.
3. **Architecture audit grouping:** `archdoctorcoverage.Scan` and `archerrorinventory.Scan` resolve each site's subsystem group via `docindex.SubsystemOf(root, file)` (returning the enclosing required subsystem directory or top-level directory fallback) and emit `Subsystem` / `Subsystems` in text and JSON reports.
4. **Spec carry-over:** `specdesign.carryChanges` compares approved rows against current rows; an unmatched non-`departs` row whose `document` is a missing `ai/doors/<name>.md` (excluding `system.md` and `README.md`) increments `delta.dropped` instead of blocking carry-over.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `internal/le/doc/index` -> `doc/coverage`, `doc/wiring`, `hookruntime`, `spec/design`, `arch/doctorcoverage`, `arch/errorinventory` | In-process Go package import (`RequiredSubsystemDirs`, `FindSubsystemReadme`, `SubsystemOf`) | Yes |
| `./le arch doctor-coverage report` / `error-inventory report` -> CLI / JSON consumers | Text and `\| json` stdout payload (`subsystems`/`subsystem`) | Yes |
| `./le spec design carry` -> CLI / JSON consumers | Text and `\| json` stdout payload (`rows-dropped` omitempty) | Yes |

### Changed-Wire Census

**Search evidence:** Searched the full checkout (`internal/`, `docs/`, `ai/`, `test/`, `.github/`) via `git grep -n` for `DoorsCovering`, `DoorGroup`, `"doors"`, `"door"`, `doctor-coverage`, `error-inventory`, `rows-added`, `quotes-renamed`, and `carryAnswer`. Positive controls confirmed: `internal/le/arch/doctorcoverage/report.go` (`TreeReport.Doors`, `DoorGroup.Door`), `internal/le/arch/doctorcoverage/doctorcoverage.go` (`Site.Doors`), `internal/le/arch/errorinventory/inventory.go` (`Row.Doors`), `internal/le/arch/errorinventory/actions_test.go` (JSON unmarshal of `doors` and text assertion `door=ai/doors/api-surfaces.md`), and `internal/le/spec/design/carry.go` (`carryAnswer`). Zero shell scripts, Python scripts, `.ci` functional tests, or GitHub workflows parse `doctor-coverage report | json`, `error-inventory report | json`, or `spec design carry | json` fields.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `./le arch doctor-coverage report` text & JSON | writer | `internal/le/arch/doctorcoverage/report.go` (`TreeReport`, `DoorGroup`, `treeReport`, `TreeReport.Text`) and `doctorcoverage.go` (`Site`) | Produces `json:"doors"`, `json:"door"`, and `Site.Doors` grouped by `hookruntime.DoorsCovering` | Change to `Subsystems []SubsystemGroup` (`json:"subsystems"`), `Subsystem string` (`json:"subsystem"`), and `Site.Subsystem string` (`json:"subsystem"`) backed by `docindex.SubsystemOf` (per P2-D2); update `docs/architecture/doctor-and-health-checks.md` |
| `./le arch doctor-coverage report` text & JSON | reader | `internal/le/arch/doctorcoverage/report_test.go` and `doctorcoverage_test.go` (unit tests; zero external/CI/script readers found) | `git grep` across `internal/`, `test/`, `.github/` found only unit tests in `internal/le/arch/doctorcoverage` reading report grouping | Update unit tests in `internal/le/arch/doctorcoverage` to assert subsystem grouping and test fixture `README.md` / top-level fallback |
| `./le arch error-inventory report` text & JSON | writer | `internal/le/arch/errorinventory/inventory.go` (`Row`, `Scan`) and `report.go` (`TreeReport.Text`) | Produces `Row.Doors []string` (`json:"doors"`) and text token `door=<pages>` | Change to `Row.Subsystem string` (`json:"subsystem"`) and text token `subsystem=<dir>` backed by `docindex.SubsystemOf` (per P2-D2); update `docs/contributing/error-inventory.md` |
| `./le arch error-inventory report` text & JSON | reader | `internal/le/arch/errorinventory/actions_test.go` (`TestErrorInventoryReportThroughAction`) and `inventory_test.go` (unit tests; zero external/CI/script readers found) | `git grep` across `internal/`, `test/`, `.github/` found only unit tests in `internal/le/arch/errorinventory` asserting `door=` and `json:"doors"` | Update unit tests and `testdata/` fixtures to assert `subsystem=<dir>` and `json:"subsystem"` |
| `./le spec design carry` text & JSON | writer | `internal/le/spec/design/carry.go` (`carryAnswer`, `carryAnswer.Text`) | Produces `rows-added`, `quotes-renamed`, and human summary line | Extend additively with `Dropped int` (`json:"rows-dropped,omitempty"`) and append `, <N> retired door rows dropped` only when `Dropped > 0`, preserving existing text/JSON for carries that drop 0 rows |
| `./le spec design carry` text & JSON | reader | `internal/le/spec/design/carry_test.go` (unit tests; zero external/CI/script readers found) | `git grep` found only `internal/le/spec/design` unit tests reading `carryAnswer` | Preserve existing tests unchanged (zero dropped rows keeps output identical) and add tests proving retired coarse-door rows carry while `departs`, `system.md`, and existing pages stay refused |

### Integration Points
- `internal/le/doc/index/subsystem_readme.go` (`RequiredSubsystemDirs`, `isRequiredSubsystemDir`, `FindSubsystemReadme`, new `SubsystemOf`) — shared authority consumed by `doc/coverage`, `doc/wiring`, `hookruntime`, `spec/design`, `arch/doctorcoverage`, and `arch/errorinventory`.
- `internal/le/doc/wiring/hierarchy.go` (`checkDoorTargets`, `checkNonDocsIndexTrees`, `checkSubsystemReadmes`) — validates `ai/doors/system.md` and all 178 local `README.md` files.
- `internal/le/spec/design/carry.go` (`carryChanges`, `retiredCoarseDoorRow`) — permits dropping non-`departs` retired coarse-door rows during carry-over.
- `internal/le/ai/hooks/fixtures.go` — re-sealed once `hookruntime` wording and `doors_covering.go` removal land.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | `internal/le/arch/doctorcoverage/actions.go` (`scanCheckout`) and `internal/le/arch/errorinventory/inventory.go` (`Scan`) both resolve subsystem grouping through `docindex.SubsystemOf` (`internal/le/doc/index/subsystem_readme.go`) |
| No unintended coupling (components stay isolated) | Yes | `internal/le/hookruntime/doors_covering.go` (`DoorsCovering`) deleted in `bc53a8a1fa`; `git grep -n DoorsCovering` returns zero hits outside this spec, removing the cross-import from `arch/*` into `hookruntime` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Single `docindex.RequiredSubsystemDirs`, `docindex.FindSubsystemReadme`, and `docindex.SubsystemOf` in `internal/le/doc/index/subsystem_readme.go` serve all six consumers (`doc/coverage`, `doc/wiring`, `hookruntime`, `spec/design`, `arch/doctorcoverage`, `arch/errorinventory`) |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Offline `le` developer tooling only; no BGP/forwarding hot path touched |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | No new CLI verbs or plugin registrations added; existing `le` actions remain registered in their own packages (`internal/le/arch/doctorcoverage/register.go`, `internal/le/arch/errorinventory/register.go`, `internal/le/spec/design/`) |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | `docindex.RequiredSubsystemDirs` (`internal/le/doc/index/subsystem_readme.go`) discovers `cmd/*`, `pkg/*`, and non-parent `internal/*` directories dynamically via `os.ReadDir` rather than hardcoding individual directory names |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Deleting all 14 coarse doors while keeping `ai/doors/system.md` leaves `doorindex.Load`, `writeDesignDoorsRead`, `writeSpecDoorsRead`, and `docwiring.checkDoorTargets` working with zero errors | Read `internal/le/doc/doorindex/doorindex.go`, `internal/le/hookruntime/writeedit.go`, `internal/le/doc/wiring/hierarchy.go` | Door gate or hierarchy check refuses the tree | `./le doc check hierarchy` (`documentation hierarchy is complete`), `./le ai hooks unit` (32/32 categories PASS), and `TestWriteEditGatesSingleSystemDoorAndNonSubsystemReadme` PASS after retiring all 14 doors | confirmed |
| A-2 | Leaving the 14 `ready` and 3 `in-progress` specs untouched keeps their `Design-approved:` admissions valid after the 14 coarse doors are deleted | Read `internal/le/spec/design/admission.go` (`Admit` checks `DesignDigest` against recorded approval without re-running `judgeRow`) | `le spec claim` or `le commit create` refuses an already-approved spec | `TestAdmitAcceptsApprovedSpecCitingRetiredCoarseDoor` (`internal/le/spec/design/carry_retired_door_test.go`) PASS; `b914b8375a` touched 0 `ready`/0 `in-progress` specs (87 `design`, 2 `blocked`, 1 `skeleton`) | confirmed |
| A-3 | Every unique contract and trap across the 14 coarse group doors (15 documented migration targets from Part 2 research) maps cleanly to `ai/doors/system.md` or an existing/new `docs/architecture/` or `docs/contributing/` page with zero information loss | Full audit of all 14 coarse door files by Part 2 research | A trap or external contract disappears when doors are deleted | Verified all migrations landed in `34beac35ac` and `324e5fce4a` across `ai/doors/system.md`, `docs/architecture/le-tooling.md`, and 19 owning `docs/architecture/` / `docs/plugin-development/` pages (including `RegisterCompiledModule` & `schemaFromResolved` anchors) | confirmed |
| A-4 | Updating the commit-message preamble line in `internal/le/vendorpatch/patches/netlink-route-probe-ipv4.patch` (before `diff --git`) does not break patch application or any vendorpatch checksum/gate, OR if checksummed, its manifest/check stays green | Read `internal/le/vendorpatch/patches/netlink-route-probe-ipv4.patch` (citation sits in the preamble above `diff --git`) | Vendorpatch verification fails or patch stops applying | `./le test unit pkg path ./internal/le/vendorpatch/ run 'TestNetlinkIPv4RouteProbePatchApplied'` PASS (4.4s) after `324e5fce4a` repointed preamble to `docs/architecture/forked-route-install.md` | confirmed |
| A-5 | Updating `shortActionSurfaces` in `internal/le/test/unit/pkg_test.go` from `ai/doors/le-tooling.md` to `internal/le/README.md` (plus `docs/architecture/le-tooling.md`) and `policed_test.go` from `ai/doors/le-tooling.md` to `ai/doors/system.md` is accepted cleanly (and judged by `ze-test-judge` if flagged by the test-weakening gate) | Read `internal/le/test/unit/pkg_test.go` (`shortActionSurfaces`) and `internal/le/doc/citation/policed_test.go` | Commit gate refuses test edit as unapproved weakening | `./le test unit pkg path ./internal/le/test/unit/ run 'TestDocsShowTheShortPackageAction\|TestSurfaceLinesAreJudgedByEveryRule'` PASS (30.1s), `./le test unit pkg path ./internal/le/doc/citation/` PASS (4.0s), and all 5 structural fixture updates in `24962fb45c` passed `ze-test-judge` (`Weakening-approved:` trailers) | confirmed |
| A-6 | Expanding `RequiredSubsystemDirs` to `cmd/*`, `pkg/*`, remaining `internal/*`, `deploy`, `test`, `examples/plugin` does not break any existing synthetic fixture test in `internal/le/doc/{index,coverage,wiring}` | Read `internal/le/doc/index/subsystem_readme.go` (synthetic tests build isolated `t.TempDir()` trees) | Existing unit tests fail because fixture dirs like `internal/foo` or `cmd/foo` lack a `README.md` | Updated 3 synthetic fixtures (`TestSubsystemReadmeWalksUpToRoot`, `cleanHierarchyFiles`, `TestCoverageSeesCLIAndPluginRegistries`) with `ze-test-judge` approval in `24962fb45c`; all tests in `doc/index` (6.8s), `doc/wiring` (18.9s), and `doc/coverage` (48.6s) PASS | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Sweeping 154 existing `internal/**/README.md` files leaves a broken link or removes the only row in `## What to read before editing` | `./le doc check hierarchy` or `./le doc coverage check` reports missing table rows or unresolved links | Replace any coarse-door row with `ai/doors/system.md` (if not already listed) plus the migrated destination doc where applicable; verify `./le doc check hierarchy` and `./le doc coverage check` pass with 0 findings |
| R-2 | Sweeping unapproved (`design`, `skeleton`, `blocked`) specs accidentally touches a `ready` or `in-progress` spec, invalidating Thomas's approval digest, or touches a concurrent session's uncommitted spec edit | `git status` shows an unexpected modified spec or `./le spec design pending` changes | Filter strictly by `Status` in `{design, skeleton, blocked}`, skip any file with uncommitted modifications in `git status`, and verify zero `ready`/`in-progress` specs are modified |
| R-3 | Editing `hookruntime` strings invalidates `hookSourcesDigest` or `fixtureSiteDigest` in `internal/le/ai/hooks/fixtures.go` | `./le ai hooks unit` fails on seal mismatch | Run `./le ai hooks unit` after `hookruntime` edits, verify all probes pass, and re-seal `fixtures.go` with an explanatory comment matching existing seal entries |
| R-4 | A `// Design:` header or `<!-- source: -->` anchor anywhere in the tree still names a retired coarse door | `./le doc check links`, `./le doc consistency`, or `./le doc index check` fails | Run `git grep 'ai/doors/'` across the whole tree (excluding `plan/records/`, `plan/journal/`, `plan/learned/`, `testdata/`, and untouched `ready`/`in-progress` specs) and run `./le doc check all` before finishing |
| R-5 | Widening `carry.go` accidentally permits dropping a `departs` row or a non-door row without Thomas's approval | Unit test in `internal/le/spec/design/carry_test.go` passes when it should refuse | Enforce all three strict guards in `retiredCoarseDoorRow`: `verdict != verdictDeparts`, `strings.HasPrefix(doc, "ai/doors/")` with `doc != "ai/doors/system.md"` and `doc != "ai/doors/README.md"`, AND `page.missing == true`; pin every negative case with unit tests |
| R-6 | Concurrent sessions edit files in `internal/component/bgp/` or `plan/` while we run sweeps | Merge conflict or accidental staging of another session's files | Never touch concurrent sessions' modified files; commit strictly named file lists through `./le commit create` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Developer/agent tooling only (`./le doc`, `./le arch`, `./le spec`, hooks). Zero impact on shipped `ze` router binary, live BGP/forwarding dataplane, or operator configs |
| How is it reverted? | Clean revert of the spec's commits restores the 14 coarse doors and reverts `le` tooling; no wire protocol, stored config, or persistent state changes |
| Who else touches this path? | Other sessions writing specs or editing Go files invoke the shared `le` hooks; keeping `le` green at every commit boundary prevents blocking concurrent sessions |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le doc check hierarchy` | → | `docwiring.CheckHierarchy` -> `docindex.RequiredSubsystemDirs` + `checkDoorTargets` + `checkSubsystemReadmes` | `TestCheckHierarchyCoversNonSubsystemTreesAndSingleSystemDoor` |
| `./le doc coverage check` | → | `doccoverage.CheckBaseline` -> `BuildReportWithRegistries` -> `docindex.RequiredSubsystemDirs` | `TestCoverageIncludesCmdPkgAndTopLevelInternalTrees` |
| `./le arch doctor-coverage report` | → | `archdoctorcoverage.runReport` -> `docindex.SubsystemOf` -> `treeReport` | `TestDoctorCoverageReportGroupsBySubsystem` |
| `./le arch error-inventory report` | → | `archerrorinventory.Scan` -> `docindex.SubsystemOf` -> `TreeReport.Text` | `TestErrorInventoryReportGroupsBySubsystem` |
| `./le spec design carry spec <path>` | → | `specdesign.carry` -> `carryChanges` -> `retiredCoarseDoorRow` | `TestCarryPermitsDroppingRetiredCoarseDoorRowOnly` |
| `./le ai hooks pretool-write` (`writeDesignDoorsRead` + `writeDocsRead`) | → | `hookruntime.writeDesignDoorsRead` + `writeDocsRead` over `ai/doors/system.md` and `internal/le/README.md` | `TestWriteEditGatesSingleSystemDoorAndNonSubsystemReadme` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `./le doc check hierarchy` and `./le doc coverage check` run on the repository after adding local `README.md` indexes for all 24 newly required code trees (`cmd/*`, `pkg/*`, remaining `internal/*`, `deploy`, `test`, `examples/plugin`) and `docs/architecture/le-tooling.md` | `docindex.RequiredSubsystemDirs` returns all 178 directories (154 existing + 24 new), every directory has a valid `README.md` naming a dedicated `docs/architecture/` primary design doc (never `core-design.md`), `./le doc check hierarchy` exits 0 with 0 findings, and `./le doc coverage check` exits 0 with an empty `ai/doc-coverage-baseline.txt` | None — every code tree under `internal/`, `cmd/`, `pkg/`, plus `deploy`, `test`, and `examples/plugin` is covered with 0 baseline debt |
| AC-2 | `ls ai/doors/` and `./le doc check all` run after migrating unique contracts/traps and retiring the 14 coarse group doors | `ai/doors/` contains only `README.md` and `system.md` (with `<!-- door-base: pkg cmd internal -->`), every unique trap/contract from the 14 retired doors exists in `ai/doors/system.md` or its owning `docs/architecture/` / `docs/contributing/` page, all 154 pre-existing `internal/**/README.md` files pass `ParseSubsystemReadme`, and `./le doc check all` exits 0 across all 15 stages | Historical records under `plan/records/`, `plan/journal/`, `plan/learned/`, synthetic `testdata/` fixtures, and untouched `ready`/`in-progress` specs MAY retain historical coarse-door mentions (exempt by policy per P2-D3 and `ai/rules/planning.md`) |
| AC-3 | `./le arch doctor-coverage report` and `./le arch doctor-coverage report \| json` run on the checkout or a fixture tree | Sites are grouped by enclosing subsystem directory from `docindex.SubsystemOf(root, file)` (`subsystems` / `subsystem` in JSON and text), never collapsing into `ai/doors/system.md`; `./le arch doctor-coverage check` and the commit gate keep identical refusal verdicts | A file outside every required subsystem directory falls back cleanly to its top-level directory (or `(no subsystem)` for a root file) rather than failing |
| AC-4 | `./le arch error-inventory report` and `./le arch error-inventory report \| json` run on the checkout or a fixture tree | Rows report `subsystem=<dir>` in text and `"subsystem": "<dir>"` in JSON from `docindex.SubsystemOf(root, file)`; `hookruntime.DoorsCovering` is deleted with zero remaining callers; `./le arch error-inventory check` and the commit gate keep identical refusal verdicts | Same top-level directory / `(no subsystem)` fallback for files outside required subsystem directories |
| AC-5 | `./le spec design carry spec <path>` runs on a spec whose approved text had an `agrees` or `silent` row on a retired (missing) `ai/doors/<name>.md` page that is removed in the new text, after `ze-design-judge` approves the new text | Carry succeeds (exit 0), writes the carried record, and reports `rows-dropped` (while keeping `rows-dropped` omitted in JSON and text when 0 rows were dropped); carry STILL refuses removing a `departs` row, removing an `ai/doors/system.md` row, removing a row whose page still exists on disk, or removing a row for any non-door path | None — only missing non-`departs` coarse door rows under `ai/doors/` (excluding `system.md` and `README.md`) may drop |
| AC-6 | Existing `ready` and `in-progress` specs are inspected, and unapproved (`design`, `skeleton`, `blocked`) specs are inspected | Zero `ready` or `in-progress` specs are modified (all recorded `Design-approved:` digests remain valid via `specdesign.Admit`), and every unapproved spec (outside concurrent sessions' uncommitted edits) has retired coarse-door rows removed from `## Design documents` | Concurrent sessions' uncommitted specs (if any) are left untouched to obey `ai/rules/never-destroy-work.md` |
| AC-7 | `./le ai hooks unit`, `./le test unit pkg path ./internal/le/test/unit/`, `./le test unit pkg path ./internal/le/doc/citation/`, and `./le test unit pkg path ./internal/le/spec/design/` run | All unit and hook self-tests pass, `hookSourcesDigest` and `fixtureSiteDigest` are cleanly sealed, `shortActionSurfaces` verifies `internal/le/README.md` and `docs/architecture/le-tooling.md` for `./le test unit pkg path `, and `writeDesignDoorsRead` + `writeDocsRead` enforce `ai/doors/system.md` plus the local `README.md` and primary design doc on non-subsystem Go edits | None — all scoped unit and hook tests MUST be green |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRequiredSubsystemDirsIncludesNonSubsystemTrees` (`internal/le/doc/index`) | `RequiredSubsystemDirs` discovers `cmd/*`, `pkg/*`, remaining `internal/*`, `deploy`, `test`, `examples/plugin` dynamically | PASS |
| `TestSubsystemOfResolvesNearestSubsystemAndFallback` (`internal/le/doc/index`) | `SubsystemOf` returns nearest enclosing subsystem dir for files under `internal/component/*`, `internal/le/*`, `cmd/ze/*`, `pkg/plugin/*`, `test/*`, and top-level/fallback for root files | PASS |
| `TestCheckHierarchyCoversNonSubsystemTreesAndSingleSystemDoor` (`internal/le/doc/wiring`) | `CheckHierarchy` passes with only `ai/doors/system.md` and validates non-subsystem `README.md` files | PASS |
| `TestCoverageIncludesCmdPkgAndTopLevelInternalTrees` (`internal/le/doc/coverage`) | `BuildReport` counts non-subsystem code trees as units and classifies missing `README.md` under `cmd/`/`pkg/`/`internal/le` as `missing-readme` | PASS |
| `TestDoctorCoverageReportGroupsBySubsystem` (`internal/le/arch/doctorcoverage`) | `treeReport` and `TreeReport.Text` group uncovered sites by subsystem directory in text and JSON (`subsystems`/`subsystem`) | PASS |
| `TestErrorInventoryReportGroupsBySubsystem` (`internal/le/arch/errorinventory`) | `Scan` and `TreeReport.Text` emit `subsystem=<dir>` in text and `"subsystem"` in JSON | PASS |
| `TestCarryPermitsDroppingRetiredCoarseDoorRowOnly` (`internal/le/spec/design`) | `carryChanges` accepts dropping a missing non-`departs` coarse door row (`delta.dropped == 1`) and refuses dropping a `departs` row, `ai/doors/system.md`, an existing door, or a missing `docs/` page | PASS |
| `TestAdmitAcceptsApprovedSpecCitingRetiredCoarseDoor` (`internal/le/spec/design`) | `Admit` still admits an already-approved spec whose `## Design documents` cites a deleted coarse door without requiring re-approval | PASS |
| `TestWriteEditGatesSingleSystemDoorAndNonSubsystemReadme` (`internal/le/hookruntime`) | `writeDesignDoorsRead` + `writeDocsRead` enforce `ai/doors/system.md` + `internal/le/README.md` + primary design doc when editing `internal/le/` | PASS |
| `TestDocsShowTheShortPackageAction` (`internal/le/test/unit`) | Verifies `internal/le/README.md` and `docs/architecture/le-tooling.md` document `./le test unit pkg path ` without tagless `go test` or `bin/le` | PASS |

### Boundary Tests (numeric inputs)
N-A — this tooling refactor introduces no numeric-range input fields or wire integer parsers (`delta.dropped` is a non-negative internal count).

### Functional Tests
N-A — Scope is `tooling` (`./le` offline checks, arch reports, spec carry, and hook runtime, which have no `ze` daemon runtime RPC or CLI behavior). End-to-end verification is provided by the live `./le doc check all`, `./le doc coverage check`, `./le arch doctor-coverage report`, `./le arch error-inventory report`, and `./le ai hooks unit` runs.

### Interop Tests (Scope: protocol)
N-A — Scope is `tooling` (no protocol or wire behavior changes).

## Subsystems changed

- `internal/le/doc/index` - expand `RequiredSubsystemDirs` / `isRequiredSubsystemDir` to cover `cmd/*`, `pkg/*`, remaining `internal/*`, `deploy`, `test`, `examples/plugin`; add `SubsystemOf(root, relPath)` for subsystem grouping
- `internal/le/doc/wiring` - update `hierarchy_subsystem.go` messages/comments for expanded code-tree `README.md` coverage; add single-door hierarchy tests
- `internal/le/doc/coverage` - verify and test expanded unit coverage across `cmd/*`, `pkg/*`, remaining `internal/*`, `deploy`, `test`, `examples/plugin`
- `internal/le/doc/citation` - update `policed_test.go` to check live `ai/doors/system.md` without retired `ai/doors/le-tooling.md`
- `internal/le/arch/doctorcoverage` - migrate report grouping from `hookruntime.DoorsCovering` to `docindex.SubsystemOf`, replacing `doors`/`door` with `subsystems`/`subsystem`
- `internal/le/arch/errorinventory` - migrate row grouping from `hookruntime.DoorsCovering` to `docindex.SubsystemOf`, replacing `doors`/`door=` with `subsystem`/`subsystem=`
- `internal/le/spec/design` - teach `carry.go` to permit dropping non-`departs` rows naming retired (missing) coarse `ai/doors/<name>.md` pages (`rows-dropped`), with strict unit tests
- `internal/le/spec/mechanisms` - update refusal wording from plural `ai/doors/` to `ai/doors/system.md` and local `<subsystem>/README.md`
- `internal/le/hookruntime` - remove unused `DoorsCovering` (`doors_covering.go`), update singular-door wording in `writeedit.go`, `specdoors.go`, and `lifecycle.go`, and add tests
- `internal/le/ai/hooks` - re-seal `hookSourcesDigest` (and any updated site needle) in `fixtures.go`
- `internal/le/ai/rules` - update comment in `changeset.go` citing retired `ai/doors/le-tooling.md`
- `internal/le/test/unit` - update `shortActionSurfaces` in `pkg_test.go` from `ai/doors/le-tooling.md` to `internal/le/README.md` and `docs/architecture/le-tooling.md`
- `internal/le/le/root` - update comment in `heavy_test.go` citing retired `ai/doors/core.md`
- `ai/doors` - migrate unique platform contracts into `ai/doors/system.md`, update `ai/doors/README.md`, and remove all 14 coarse group doors
- `ai/rules/points` - update the 7 rule points referencing coarse group doors, then regenerate `ai/rules/*.md`, `CORE.md`, and `TRIGGERS.md` via `./le ai rules update`
- `ai/skills` - update coarse-door references in `ze-spec.md` and `ze-disposition.md`
- `docs/contributing` - update `navigating-the-code.md`, `documentation-testing.md`, `spec-workflow.md` (including the 2026-11-24 `## Design decisions` carry-over row), `error-inventory.md`, `running-commands.md`, and `patching-the-standard-library.md`

*(Also creates the 24 non-subsystem local `README.md` indexes under `cmd/{ze,ze-docker-host,ze-installer,ze-serial-shell}`, `pkg/{fleet,plugin,updatesig,ze,zefs}`, `internal/{analyze,appliance,chaos,exabgp,graph,install,iter,le,mrt,perf,test,thirdparty}`, `deploy`, `test`, and `examples/plugin`; creates `docs/architecture/le-tooling.md` and migrates unique traps/contracts from the 14 retired doors into their owning `docs/architecture/` pages; updates `docs/architecture/README.md`, `docs/architecture/doctor-and-health-checks.md`, and `docs/architecture/ike/ipsec-dataplane-inspection.md`; sweeps retired coarse-door rows from the 154 existing `internal/**/README.md` files and from unapproved `design`/`skeleton`/`blocked` specs; updates `ai/INSTRUCTIONS.md` synced to `AGENTS.md`, `ai/META-DECISIONS.md`, `ai/INDEX.md`, `.claude/hooks/README.md`, and `plan/templates/{TEMPLATE,TEMPLATE-FIX}.md`; and updates the 2 Go comment citations in `internal/component/bgp/policyview/view.go` and `internal/component/plugin/server/server_events.go` plus verifies `internal/le/vendorpatch/patches/netlink-route-probe-ipv4.patch`.)*

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | Offline `le` tooling and docs only; no YANG schema or daemon RPCs |
| YANG validation constraints | N-A | No YANG leaves added or changed |
| YANG custom validators | N-A | No YANG validators added or changed |
| CLI commands/flags | N-A | No new `ze` or `le` verbs or keywords; existing `./le arch doctor-coverage`, `./le arch error-inventory`, `./le spec design carry`, and `./le doc` actions keep their exact CLI grammar |
| CLI grammar (keyword before value) | N-A | No CLI grammar changes |
| Editor autocomplete | N-A | No config/CLI editor changes |
| Functional test for new RPC/API | N-A | No RPC/API surface added |
| Pipe completeness | Yes | `internal/le/arch/doctorcoverage/report.go`, `internal/le/arch/errorinventory/report.go`, and `internal/le/spec/design/carry.go` continue returning typed structs rendered through the shared `\| json` / `\| yaml` / `\| table` renderer |
| Env var registration | N-A | No new `ze.*` environment variables |
| Doctor check for runtime dependencies | N-A | Offline `le` tooling only; no runtime daemon dependency added |
| Doctor code per problem class | N-A | Offline `le` tooling only; existing `opererr` refusals in `doc/wiring` and `spec/design` remain structured |
| Prometheus counters/metrics | N-A | No daemon runtime metrics |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP family changes |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | N-A | Developer tooling and internal docs architecture only; no `features/<id>.md` change |
| 2 | Config syntax changed? | N-A | No config syntax changes |
| 3 | CLI command added/changed? | N-A | No `ze` CLI commands changed |
| 4 | API/RPC added/changed? | N-A | No daemon API/RPC changed |
| 5 | Plugin added/changed? | N-A | No plugin added or changed |
| 6 | Has a user guide page? | N-A | Contributor/internal docs only |
| 7 | Wire format changed? | N-A | No wire format changed |
| 8 | Plugin SDK/protocol changed? | N-A | No SDK/protocol changed |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | No RFC behavior changed |
| 10 | Test infrastructure changed? | Yes | `test/README.md`, `internal/test/README.md`, `docs/architecture/testing/runner-architecture.md` (migrated traps from `ai/doors/le-tooling.md`) |
| 11 | Affects daemon comparison? | N-A | No runtime behavior change |
| 12 | Internal architecture changed? | Yes | `docs/architecture/le-tooling.md` (new), `docs/architecture/README.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/contributing/navigating-the-code.md`, `docs/contributing/documentation-testing.md`, `docs/contributing/spec-workflow.md`, `docs/contributing/error-inventory.md`, `docs/contributing/running-commands.md`, `ai/doors/system.md`, `ai/doors/README.md`, plus owning `docs/architecture/` pages receiving migrated door traps |
| 13 | Route metadata keys added/changed? | N-A | No route metadata changes |
| 14 | Prometheus counters added/changed? | N-A | No Prometheus metrics changes |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | N-A | No registered product plugins or commands changed |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Verified via `./le spec citation anchors`: `docs/contributing/navigating-the-code.md`, `docs/contributing/spec-workflow.md`, `docs/contributing/error-inventory.md`, `docs/contributing/documentation-testing.md`, `docs/architecture/doctor-and-health-checks.md` (all updated in-phase with their code edits); `docs/architecture/core-design.md`, `docs/architecture/api/commands.md`, `docs/contributing/committing.md`, `docs/contributing/rule-authoring.md`, `docs/contributing/running-commands.md`, `docs/contributing/ze-go-style.md` remain accurate on their anchored symbols |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Update `ai/INSTRUCTIONS.md` (synced to `AGENTS.md`), `ai/INDEX.md`, `ai/META-DECISIONS.md`, `.claude/hooks/README.md`, `plan/templates/{TEMPLATE,TEMPLATE-FIX}.md`, `ai/rules/points/*`, and `ai/skills/{ze-spec,ze-disposition}.md` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The system door: what every change in Ze must respect | the door every change reads | "Ze is a platform, and other people's code runs against it" | agrees | `ai/doors/system.md` stays the single platform door required whole before every code and spec edit, and receives the 3 platform-wide contracts previously scattered in coarse doors |
| `docs/contributing/spec-workflow.md` | Design decisions | `internal/le/spec/design` | "A change to an approved design that only writes in a choice Thomas himself made (an answer he gave to a question the spec put to him) is not put back to him for approval. The independent design judge still judges the changed text, and the work continues once it approves; Thomas may review it later or not. A change that carries anything he did not decide goes back to him as before. The tooling lets an approval carry over when the judge confirms the changes only record his own rulings or text renames." | departs | `It forbids` currently prohibits `"a removed row"` in carry-over; per Thomas's P2-D3 decision, this spec narrows that prohibition solely to allow dropping approved non-`departs` rows that name a retired (missing) coarse `ai/doors/<name>.md` page (never `departs` rows, `ai/doors/system.md`, existing pages, or non-door pages), still subject to independent `ze-design-judge` approval |
| `docs/contributing/running-commands.md` | Design decisions | `internal/le` | "Every Go command le starts, a test run included, keeps its temp dirs in one directory on the drive that holds the per-user cache" | agrees | Unchanged; this spec does not alter `GOTMPDIR` or temp-dir placement |
| `docs/contributing/running-commands.md` | Design decisions | `internal/le` | "The age floor below which the store trim and `./le scratch clean` never remove a build cache entry, whatever the budget, is 90 minutes" | agrees | Unchanged; this spec does not alter scratch trim or cache-floor policy |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/le/doc/wiring` | "The automatic update is for Linux only. The appliance is immutable infrastructure." | agrees | Unchanged; this spec touches only `le` documentation and architecture tooling |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | Unchanged; this spec touches no VPP or kernel forwarding config validation |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Unchanged; this spec touches no daemon start or config validation verdicts |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Unchanged; this spec touches no VPP firewall verifiers or YANG annotations |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | Unchanged; this spec touches no data-plane selectors |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration" | agrees | Unchanged; this spec touches no BGP export filter or session config |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms" | agrees | Unchanged; this spec touches no BGP policy chains |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | Unchanged; this spec touches no BGP policy chain compilation |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | Unchanged; this spec touches no BGP next-hop folding |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Unchanged; this spec touches no BGP next-hop address handling |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | Unchanged; this spec touches no BGP next-hop origination |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam" | agrees | Unchanged; this spec touches no BGP implied-filter seam |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Unchanged; this spec touches no daemon boot behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | Unchanged; this spec touches no daemon start data-plane exclusion |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot" | agrees | Unchanged; this spec touches no essential-service boot gating |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Unchanged; this spec touches no plugin mandatory defaults |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Unchanged; this spec touches no management-plane boot fallback |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | Unchanged; this spec touches no BGP reactor locking |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | Unchanged; this spec touches no BGP peer config error handling |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Unchanged; this spec touches no BGP peer reload retry |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Unchanged; this spec touches no firewall YANG schema |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | Unchanged; this spec touches no MPLS forwarding |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "Ze provides the built-in `admin` and `read-only` authorization profiles that `docs/guide/authorization.md` promises" | agrees | Unchanged; this spec touches no authz profiles |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/hookruntime` | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | Unchanged; this spec touches no BGP prefix-list config |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | Unchanged; `doctor-coverage`, `error-inventory`, and `spec design carry` keep their pipeable `\| json` / `\| yaml` / `\| table` outputs |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it, or deliver it somewhere" | agrees | Unchanged; this spec adds no pipe operations |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | Unchanged; this spec touches no BGP graceful restart |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "In `\| text` and `\| table` output, a record holding scalar keys beside a nested list renders its scalar key-value block above and each nested list full-width below under its key heading" | agrees | Unchanged; this spec touches no CLI table renderer |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | Unchanged; this spec touches no `show bgp` commands |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`; no `request interface` command" | agrees | Unchanged; this spec touches no interface commands |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay: they change the machine's state directly, in place of the Unix commands." | agrees | Unchanged; this spec touches no shell interface commands |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "Each operational subject owns one rich, logically nested data tree. Its bare default prints what an operator needs with no pipe." | agrees | Unchanged; this spec touches no operational CLI commands |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "`\| status` and `\| summary` are standard pipe commands across subjects. Server-side indexed narrowing uses `\| limit <key> <value>`." | agrees | Unchanged; this spec touches no pipe commands |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally." | agrees | Unchanged; this spec touches no terminal layout rendering |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | Unchanged; `doctor-coverage` and `error-inventory` emit row/group arrays carrying identity fields (`subsystem`, `package`), never identity-keyed maps |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | Unchanged; this spec touches no `show bgp` outputs |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "Uniform route payload shape and pipe lookup: Nest `show bgp rib` path attributes under `attributes`" | agrees | Unchanged; this spec touches no `show bgp rib` payloads |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "Every command that has `\| limit` keys declares one default selector: one of its `\| limit` keys, or a default `\| first` count, never both" | agrees | Unchanged; this spec adds no `\| limit` keys |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "When the one word typed after a command names a view that command registers (one of its pipe operations or pipe aliases), Ze runs that view" | agrees | Unchanged; this spec touches no command view dispatch |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "A word left over after a command's declared grammar, and after the view-word or default-selector rewrite, is refused by the dispatcher with a problem, a why and a fix." | agrees | Unchanged; this spec touches no command dispatcher grammar |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "Every command declares, for each of its `\| limit` keys, the type of the key's value, and has its default key" | agrees | Unchanged; this spec touches no `\| limit` key types |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family as its type" | agrees | Unchanged; this spec touches no BGP family limit keys |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | Unchanged; this spec touches no CLI command backward compatibility or former command spellings |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | Unchanged; this spec registers no command views |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "A configured object whose name is the word of a child command, below a command that selects that object by its default `\| limit` key, is reached only through the pipe, and Ze warns about it" | agrees | Unchanged; this spec touches no configured object naming warnings |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "The one word typed after `show bgp rib` is an IP form and only an IP form, as on other routers" | agrees | Unchanged; this spec touches no `show bgp rib` shortcuts |
| `docs/architecture/api/commands.md` | Design decisions | `internal/le/le/root` | "`\| limit` is pre-processing: it narrows the command's own data, in the daemon or the plugin, before the command answers." | agrees | Unchanged; this spec touches no pipeline ordering |

## Design presentation

### What changes

All 14 coarse group doors under `ai/doors/` are retired, leaving `ai/doors/system.md` as the single platform door required before any code or spec edit. Every remaining non-subsystem code tree (`cmd/*`, `pkg/*`, the 12 top-level `internal/*` trees outside `component`/`plugins`/`core`, plus `deploy`, `test`, and `examples/plugin` — 24 directories total) receives a local `README.md` index pointing to a dedicated primary design document under `docs/architecture/` (including a new `docs/architecture/le-tooling.md` for `internal/le`), validated automatically by `./le doc check hierarchy` and `./le doc coverage check`. Every unique trap and contract from the 14 retired doors is preserved in `ai/doors/system.md` or the owning architecture/contributing document before deletion. `./le arch doctor-coverage report` and `./le arch error-inventory report` group sites by subsystem directory instead of coarse doors, existing `ready`/`in-progress` specs stay untouched with valid approval digests, unapproved specs drop retired coarse-door rows, and `./le spec design carry` learns to allow dropping non-`departs` rows naming retired coarse doors if a `ready` spec is later carried.

### Before and after

1. **Pre-edit reading for a subsystem file (e.g., `internal/component/firewall/engine.go`):**
   - **Before:** Agent must read `ai/doors/system.md` + `ai/doors/forwarding.md` (150+ line coarse group door covering interfaces, FIB, MPLS, VPP, traffic, firewall) + `internal/component/firewall/README.md` + `docs/architecture/firewall/README.md` + `// Design:` pages.
   - **After:** Agent reads `ai/doors/system.md` + `internal/component/firewall/README.md` + `docs/architecture/firewall/README.md` + `// Design:` pages — zero duplicate coarse-door context tax, with every firewall trap preserved in `docs/architecture/firewall/` and `internal/component/firewall/README.md`.

2. **Pre-edit reading for a non-subsystem file (e.g., `internal/le/commit/create.go` or `pkg/plugin/sdk/plugin.go`):**
   - **Before:** No local `README.md` exists; agent relies only on a 140-line coarse group door (`ai/doors/le-tooling.md` or `ai/doors/plugin-infra.md`) plus per-file `// Design:` headers.
   - **After:** `internal/le/README.md` (pointing to `docs/architecture/le-tooling.md`) and `pkg/plugin/README.md` (pointing to `docs/architecture/plugin/plugin-system.md`) are enforced by `./le doc check hierarchy`, `./le doc coverage check`, and `writeDocsRead` — uniform with all 154 product subsystems.

3. **`./le arch doctor-coverage report` and `./le arch error-inventory report`:**
   - **Before:** `doctor-coverage report` groups uncovered sites into 14 coarse `ai/doors/*.md` buckets (`"doors": [{"door": "ai/doors/api-surfaces.md", ...}]`); `error-inventory report` prints `door=ai/doors/api-surfaces.md` and `"doors": ["ai/doors/api-surfaces.md"]`.
   - **After:** `doctor-coverage report` groups by enclosing subsystem directory (`"subsystems": [{"subsystem": "internal/component/web", ...}]`); `error-inventory report` prints `subsystem=internal/component/web` and `"subsystem": "internal/component/web"`.

4. **Carrying a `ready` spec whose approved `## Design documents` still cites a retired coarse door:**
   - **Before:** `./le spec design carry spec <path>` refuses with `"the approved row for ai/doors/forwarding.md was removed"`.
   - **After:** Once `ze-design-judge` approves the updated spec (with only that retired non-`departs` coarse-door row removed, plus any added decision rows or renamed quotes), `./le spec design carry spec <path>` succeeds and prints `... 1 retired door rows dropped`. Dropping a `departs` row, `ai/doors/system.md`, any existing page, or any non-door page stays refused.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep 2-3 coarse doors (such as `le-tooling.md`, `appliance.md`, `plugin-infra.md`) for non-subsystem trees while retiring the other 11 | Leaves two competing orientation mechanisms in the repo (`README.md` for `internal/component`/`plugins`/`core` vs coarse doors for `cmd/`/`pkg/`/`internal/le`); Thomas chose Option A (P2-D1) to cover all code trees uniformly with local `README.md` indexes and retire all 14 coarse doors |
| Loosen `ParseSubsystemReadme` to accept `docs/contributing/` alongside `docs/architecture/` for `internal/le` | Splits the primary design doc location rule across two directories; creating one dedicated `docs/architecture/le-tooling.md` keeps the `docs/architecture/` invariant uniform across all 178 required trees |
| Leave `doctor-coverage` and `error-inventory` on `hookruntime.DoorsCovering(root)` | Deleting the 14 coarse doors would collapse every site in both reports into a single `ai/doors/system.md` bucket; Thomas chose P2-D2 to migrate both reports to subsystem grouping in this same spec |
| Re-approve all 14 `ready` and 3 `in-progress` specs after sweeping their coarse-door rows | Unnecessary approval churn; `Admit` validates by `DesignDigest` without re-reading retired door files, so Thomas chose P2-D3 to leave approved specs untouched and teach `carry` to tolerate dropping retired coarse-door rows if carried later |

### Documents departed from

- `docs/contributing/spec-workflow.md`, section `Design decisions` (2026-11-24 row):
  - **Existing `Decision`:** "A change to an approved design that only writes in a choice Thomas himself made (an answer he gave to a question the spec put to him) is not put back to him for approval. The independent design judge still judges the changed text, and the work continues once it approves; Thomas may review it later or not. A change that carries anything he did not decide goes back to him as before. The tooling lets an approval carry over when the judge confirms the changes only record his own rulings or text renames."
  - **Existing `It forbids`:** "...and an approval carried over a change of scope, criteria, presentation, a removed row, a `departs` row or any text he did not decide"
  - **After this work:** The row adds one narrow exception: carry-over also allows dropping an approved `agrees` or `silent` row whose document is a retired coarse door under `ai/doors/` that no longer exists on disk (never `ai/doors/system.md`, never a `departs` row, never an existing page, and never a non-door path), still requiring independent `ze-design-judge` approval.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Non-subsystem code trees (`cmd/*`, `pkg/*`, remaining `internal/*`, `deploy`, `test`, `examples/plugin`) | (a) Add local `README.md` indexes for all 24 trees and retire all 14 coarse doors, keeping `ai/doors/system.md` alone (Recommended); (b) Keep coarse doors for non-subsystem trees | (a) Selected by Thomas on 2026-12-13 (P2-D1) |
| C-2 | `doctor-coverage` and `error-inventory` report grouping | (a) Migrate both to subsystem directories via `docindex.SubsystemOf` in this spec (Recommended); (b) Defer to a separate spec | (a) Selected by Thomas on 2026-12-13 (P2-D2) |
| C-3 | Existing 107 active specs citing coarse doors | (a) Leave `ready`/`in-progress` untouched, sweep unapproved (`design`/`skeleton`/`blocked`) specs, and teach `carry` to allow dropping retired non-`departs` coarse-door rows (Recommended); (b) Sweep all specs and re-approve `ready` specs | (a) Selected by Thomas on 2026-12-13 (P2-D3) |
| C-4 | Primary design document home for `internal/le/README.md` | (a) Add dedicated `docs/architecture/le-tooling.md` so every `README.md` keeps the strict `docs/architecture/` invariant (Recommended); (b) Loosen `ParseSubsystemReadme` to allow `docs/contributing/` | (a) Confirmed by Thomas on 2026-12-13 ("go") |

## Implementation Steps

1. **Phase 1: Wiring & Core Index Expansion (MANDATORY FIRST)**
   - Extend `internal/le/doc/index/subsystem_readme.go` (`RequiredSubsystemDirs`, `isRequiredSubsystemDir`, `FindSubsystemReadme`) to discover immediate children of `cmd/`, `pkg/`, every non-parent immediate child of `internal/`, plus `deploy`, `test`, and `examples/plugin`; add `SubsystemOf(root, relPath)`.
   - Wire `internal/le/arch/doctorcoverage` and `internal/le/arch/errorinventory` to `docindex.SubsystemOf` (removing `internal/le/hookruntime/doors_covering.go`), and wire `retiredCoarseDoorRow` in `internal/le/spec/design/carry.go`.
   - Write the wiring tests from the Wiring Test table and unit tests from the TDD Test Plan; verify tests fail before implementation and pass after.
   - Update `docs/architecture/doctor-and-health-checks.md`, `docs/contributing/error-inventory.md`, and `docs/contributing/spec-workflow.md` (`## Design decisions` departure row with Thomas's approval words).

2. **Phase 2: Non-Subsystem `README.md`s & Unique Door-Content Migration**
   - Create `docs/architecture/le-tooling.md` (and link it from `docs/architecture/README.md`).
   - Create valid local `README.md` indexes for all 24 newly required code trees (`cmd/{ze,ze-docker-host,ze-installer,ze-serial-shell}`, `pkg/{fleet,plugin,updatesig,ze,zefs}`, `internal/{analyze,appliance,chaos,exabgp,graph,install,iter,le,mrt,perf,test,thirdparty}`, `deploy`, `test`, `examples/plugin`).
   - Migrate every unique contract and trap from the 14 coarse doors before deleting any door file:
     - Into `ai/doors/system.md`: process-local `report` vs SDK `report-issue` RPC (`forwarding.md`); core types in `pkg/plugin/sdk` signatures as public API (`core.md`); `TestNormalZeLinksNoInternalLe` invariant (`hub-engine.md`); fix `ai/doors/hub-engine.md` citation to `docs/architecture/hub-architecture.md`.
     - Into owning `docs/architecture/` and `docs/contributing/` pages: AAA priority/degrade-not-abort (`aaa-tacacs.md`); ungated IKE packages / patched `crypto/tls` / `openProtected` (`docs/architecture/ike/`, `patching-the-standard-library.md`); Netdata metric contract & REST hardcoded command strings (`api/architecture.md`, `metrics.md`); field-image compatibility & `ze_setup`/`ze_appliance` split (`appliance/README.md`, `ota-push.md`); BGP 65535 cap / split paths / filter `modify` pair trap (`bgp/README.md`); BGP plugin in-process-only vs external hooks (`plugin/plugin-system.md`); `ze cli -c` local vs SSH split (`api/commands.md`); `config-yang.md`'s 2 source anchors (`RegisterCompiledModule`, `schemaFromResolved`) + removed-root `{}` + `envPlumbingTable` (`config/yang-config-design.md`, `transaction-protocol.md`); `core.md` `env.MustRegister`/`env.Get`/`DefaultConfigDir` traps (`module-tiers.md`, `config/environment.md`); `fib-dummy` mutual exclusion, `(mpls-fib, writer-stopped)`, IKE tables 3000-3999, VPP `DADReported=false` (`forked-route-install.md`, `mpls-kernel.md`); `Coordinator.postStartup` single-closure overwrite & 5 build flavors (`hub-architecture.md`, `plugin-manager-wiring.md`); `le` directional/before-dispatch/hook/runner traps (`le-tooling.md`, `running-commands.md`, `testing/runner-architecture.md`); `engineOps` single-entry & optional-dep rollback (`api/process-protocol.md`, `plugin/plugin-system.md`); `bfd/api.GetService` in-process nil check & `NeedsDataPlane` (`bfd.md`, `protocol-skeleton.md`); ExaBGP external-only & `nil`-vs-empty removal traps (`exabgp-bridge.md`, `plugin/plugin-system.md`).
   - Verify `./le doc check hierarchy` and `./le doc coverage check` pass with 0 findings across all 178 units before deleting any door.

3. **Phase 3: Retire the 14 Coarse Doors & Sweep Live Citations**
   - Sweep retired coarse-door rows from all 154 pre-existing `internal/**/README.md` files (ensuring `ai/doors/system.md` stays cited).
   - Update `internal/le/test/unit/pkg_test.go` (`shortActionSurfaces` -> `internal/le/README.md` and `docs/architecture/le-tooling.md`), `internal/le/doc/citation/policed_test.go`, `internal/le/ai/rules/changeset.go`, `internal/le/le/root/heavy_test.go`, `internal/component/bgp/policyview/view.go`, `internal/component/plugin/server/server_events.go`, `docs/architecture/ike/ipsec-dataplane-inspection.md`, and verify `internal/le/vendorpatch/patches/netlink-route-probe-ipv4.patch`.
   - Sweep retired coarse-door rows from unapproved (`design`, `skeleton`, `blocked`) specs under `plan/` (skipping `ready`, `in-progress`, and any spec with concurrent uncommitted edits).
   - Remove all 14 coarse group door files under `ai/doors/` and update `ai/doors/README.md`.

4. **Phase 4: Rules, Docs, Skills, Hook Wording & Seal**
   - Update `ai/INSTRUCTIONS.md` (run `./le ai sync update` to regenerate `AGENTS.md`), `ai/META-DECISIONS.md`, `ai/INDEX.md`, `.claude/hooks/README.md`, `plan/templates/{TEMPLATE,TEMPLATE-FIX}.md`, `ai/skills/{ze-spec,ze-disposition}.md`, and the 7 rule points under `ai/rules/points/` (run `./le ai rules update render` and `./le ai rules update condensed`).
   - Update `docs/contributing/{navigating-the-code,documentation-testing,running-commands}.md`.
   - Update singular-door wording in `internal/le/hookruntime/{writeedit,specdoors,lifecycle}.go` and `internal/le/spec/mechanisms/specmechanisms.go`, then re-seal `internal/le/ai/hooks/fixtures.go`.
   - Run all scoped unit tests, `./le ai hooks unit`, `./le doc check all`, `./le doc coverage check`, `./le arch doctor-coverage report`, and `./le arch error-inventory report`.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-7 has an implementation and passing test |
| Zero knowledge loss | Every unique trap/contract from all 14 retired doors (including `config-yang.md`'s two `<!-- source: -->` anchors) exists in its destination doc before deletion |
| Strict `carry.go` guard | `retiredCoarseDoorRow` never permits dropping `departs`, `ai/doors/system.md`, existing pages, or non-door paths |
| Approval digest preservation | Zero `ready` or `in-progress` specs modified; `Admit` stays green |
| Clean live citations | Zero dangling citations to any of the 14 retired doors in policed code, docs, rules, skills, or templates (`./le doc check all` exits 0) |
| Operator errors and doctor codes | Every refusal in `doc/wiring`, `spec/design`, `arch/doctorcoverage`, and `arch/errorinventory` remains `opererr` or structured refusal with problem, why, and fix |
| Rule: `ai/rules/no-layering.md` | `hookruntime.DoorsCovering` is removed once its two callers move to `docindex.SubsystemOf`; no compatibility alias left behind |
| Rule: `ai/rules/rule-format.md` | Rule edits touch only `ai/rules/points/` and regenerate rendered rules via `./le ai rules update` |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| 24 new non-subsystem `README.md` indexes + `docs/architecture/le-tooling.md` | `./le doc check hierarchy` and `./le doc coverage check` exit 0 with 178 covered subsystems and 0 baseline entries |
| Only `README.md` and `system.md` remain in `ai/doors/` | `ls ai/doors/` and `./le doc check all` exit 0 |
| `doctor-coverage` and `error-inventory` grouped by subsystem | `./le test unit pkg path ./internal/le/arch/doctorcoverage/`, `./le test unit pkg path ./internal/le/arch/errorinventory/`, plus live `./le arch doctor-coverage report` and `./le arch error-inventory report` |
| `carry.go` retired-door tolerance + `spec-workflow.md` departure updated | `./le test unit pkg path ./internal/le/spec/design/` |
| Hook runtime & seal green | `./le ai hooks unit` and `./le test unit pkg path ./internal/le/hookruntime/` |
| Updated `shortActionSurfaces` and `policed_test.go` green | `./le test unit pkg path ./internal/le/test/unit/` and `./le test unit pkg path ./internal/le/doc/citation/` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Path traversal in `SubsystemOf` / `RequiredSubsystemDirs` | All path resolution uses `cleanRepoRel` and `resolveWithinRoot` so `..` or symlinks escaping checkout root fail closed |
| Approval bypass in `carry.go` | `retiredCoarseDoorRow` rejects `departs`, `system.md`, `README.md`, existing files, non-`ai/doors/` paths, and path-traversal strings (`path.Clean` check) |
| Fail-closed hook behavior | `writeDesignDoorsRead`, `writeSpecDoorsRead`, and `writeDocsRead` remain fail-closed if `ai/doors/system.md` or required `README.md` is missing or unreadable |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup (with `ze-test-judge` if weakening gate triggers) |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Hook seal mismatch | Inspect changed hookruntime files, verify probes pass, re-seal `fixtures.go` |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Retire all 14 coarse group doors and cover all 24 remaining non-subsystem code trees with local `README.md` indexes (P2-D1, Option A) | Keep 2-3 coarse doors for non-subsystem trees | Eliminates duplicate orientation systems and gives every code tree (`internal/`, `cmd/`, `pkg/`, `deploy/`, `test/`, `examples/plugin/`) one uniform local index + `docs/architecture/` primary doc |
| Create dedicated `docs/architecture/le-tooling.md` for `internal/le` | Loosen `ParseSubsystemReadme` to accept `docs/contributing/` | Preserves the single strict `docs/architecture/` primary-doc invariant across all 178 required trees |
| Migrate `doctor-coverage` and `error-inventory` grouping to `docindex.SubsystemOf` in this spec and delete `hookruntime.DoorsCovering` (P2-D2) | Leave both reports on `DoorsCovering` or keep a shim | Prevents all 14 groups from collapsing into one `ai/doors/system.md` bucket and removes dead `arch/*` -> `hookruntime` coupling |
| Leave `ready`/`in-progress` specs untouched, sweep unapproved specs, and teach `carry.go` to permit dropping retired non-`departs` coarse-door rows (P2-D3) | Re-approve 17 approved specs | Preserves Thomas's existing approval digests while giving any later carry of a `ready` spec a clean, judge-verified path |

## Known Limitations
- Historical records under `plan/records/`, `plan/journal/`, `plan/learned/`, synthetic `testdata/` fixtures, and untouched `ready`/`in-progress` specs retain their historical coarse-door citations by design.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [x] Metadata table present, with a valid Status, Depends, Phase and Updated
- [x] `ai/INDEX.md` keyword table checked
- [x] An `standards/rfc/short/` summary exists for every RFC referenced
- [x] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [x] No code snippets
- [x] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [x] Current Behavior and Data Flow sections completed
- [x] AC-N rows carry testable assertions
- [x] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [x] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [x] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [x] AC-1..AC-7 all demonstrated
- [x] Every user story has a working path and a passing test (N-A: Scope is tooling)
- [x] Wiring Test table complete: every row a concrete test name, none deferred
- [x] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
- [x] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [x] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [x] Architectural Verification table filled, including registration over hardcoding
- [x] Critical Review passes, and `ai/rules/quality.md` is satisfied: lint fixed rather than disabled, the focused check for the changed behavior run once with its OUTPUT PASTED, and any red named with the one-line reason it is scaffolding
- [x] Every A-N confirmed or broken, none `unvalidated`
- [x] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [x] Tests written
- [x] Tests FAIL (verified during implementation phases before wiring)
- [x] Tests PASS (all 10 TDD unit tests + `./le doc check hierarchy`, `./le doc coverage check`, `./le ai rules check`, `./le ai hooks unit`, `./le arch doctor-coverage report`, `./le arch error-inventory report`)
- [x] Boundary tests for all numeric inputs (N-A: no numeric inputs)
- [x] Functional `.ci` tests for end-to-end behavior (N-A: Scope is tooling)
- [x] Interop tests for protocol features (N-A: Scope is tooling)

### Closure
- [x] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [x] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [x] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/engineering/spec-retire-coarse-group-doors.md` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
Landed across 7 coherent `Spec-work: retire-coarse-group-doors` commits on `main`:
- `34beac35ac` — Added 23 non-subsystem local `README.md` indexes (`cmd/{ze,ze-docker-host,ze-installer,ze-serial-shell}`, `pkg/{fleet,plugin,updatesig,ze,zefs}`, `internal/{analyze,appliance,chaos,exabgp,graph,install,iter,mrt,perf,test,thirdparty}`, `deploy`, `test`, `examples/plugin`) and migrated unique contracts and traps from the 14 coarse doors into `ai/doors/system.md` and 19 owning `docs/architecture/` / `docs/plugin-development/` pages.
- `12f126bf2c` — Implemented P2-D3 in `internal/le/spec/design/carry.go` (`retiredCoarseDoorRow`, `carryDelta.dropped`, `carryAnswer.Dropped`, `itoaDroppedDoors`) with regression tests in `internal/le/spec/design/carry_retired_door_test.go`, and updated `docs/contributing/spec-workflow.md` (including the 2026-11-24 `## Design decisions` row per the approved departure).
- `24962fb45c` — Implemented P2-D1 and P2-D2: expanded `docindex.RequiredSubsystemDirs`, `FindSubsystemReadme`, and `isRequiredSubsystemDir`, added `docindex.SubsystemOf` (`internal/le/doc/index/subsystem_readme.go`), added `docs/architecture/le-tooling.md` and `internal/le/README.md`, updated `internal/le/doc/wiring/hierarchy_subsystem.go`, and migrated `internal/le/arch/doctorcoverage` and `internal/le/arch/errorinventory` from `hookruntime.DoorsCovering` to `docindex.SubsystemOf` (`subsystems`/`subsystem`), updating `docs/architecture/doctor-and-health-checks.md` and `docs/contributing/error-inventory.md`.
- `324e5fce4a` — Removed all 14 coarse group doors under `ai/doors/`, updated `ai/doors/README.md`, swept retired coarse-door rows from all 154 pre-existing `internal/**/README.md` files (preserving `ai/doors/system.md`), completed final trap migrations in `docs/architecture/{bgp/README.md,forked-route-install.md,module-tiers.md}`, and updated all 7 live policed test/source/patch citations (`pkg_test.go`, `policed_test.go`, `changeset.go`, `heavy_test.go`, `policyview/view.go`, `server_events.go`, `netlink-route-probe-ipv4.patch`).
- `20f5124510` — Updated `ai/INSTRUCTIONS.md` (regenerated `AGENTS.md`), `ai/META-DECISIONS.md`, `ai/INDEX.md`, `.claude/hooks/README.md`, `plan/templates/{TEMPLATE,TEMPLATE-FIX}.md`, `ai/skills/{ze-spec,ze-disposition}.md`, 7 rule points under `ai/rules/points/` (regenerated `CORE.md`, `TRIGGERS.md`, rendered rules), and `docs/contributing/{navigating-the-code,documentation-testing}.md`.
- `bc53a8a1fa` — Deleted unused `internal/le/hookruntime/doors_covering.go` (`DoorsCovering`), updated singular platform-door wording in `internal/le/hookruntime/{writeedit,specdoors}.go` and `internal/le/spec/mechanisms/specmechanisms.go`, added `internal/le/hookruntime/single_door_test.go`, and re-sealed `hookSourcesDigest` in `internal/le/ai/hooks/fixtures.go`.
- `b914b8375a` — Swept 284 retired coarse-door rows across 90 clean unapproved specs (87 `design`, 2 `blocked`, 1 `skeleton`; 0 `ready`, 0 `in-progress`, 0 `deferred`, 0 dirty specs touched).

### Bugs Found/Fixed
- None during independent closure review; synthetic fixture adjustments for widened `RequiredSubsystemDirs` and `SubsystemOf` were resolved in `24962fb45c` with independent `ze-test-judge` approval (`Weakening-approved:` trailers).

### Documentation Updates
- `docs/architecture/le-tooling.md` (new primary design doc for `internal/le/`, linked from `docs/architecture/README.md`) with source anchors to `cmd/ze/ze_le_personality_test.go`, `internal/le/le/root/{leroot,beforedispatch}.go`, `internal/le/group_test.go`, `internal/le/hookruntime/bash.go`.
- `docs/contributing/spec-workflow.md` (`### An approval carries over to his own decisions` and `## Design decisions` row dated `2026-12-13`, source anchor `internal/le/spec/design/carry.go -- retiredCoarseDoorRow`).
- `docs/architecture/doctor-and-health-checks.md` (`doctor-coverage report` subsystem grouping via `docindex.SubsystemOf`).
- `docs/contributing/error-inventory.md` (`error-inventory report` `subsystem=<dir>` / `"subsystem"` via `docindex.SubsystemOf`).
- `docs/contributing/navigating-the-code.md` and `docs/contributing/documentation-testing.md` (single platform door `ai/doors/system.md` + expanded 178 required code trees).
- `ai/doors/system.md` (migrated 3 platform-wide contracts with source anchors `pkg/plugin/sdk/{sdk_engine,report}.go`, `internal/component/plugin/server/dispatch_report.go`, `cmd/ze/ze_le_personality_test.go`; updated `ai/doors/hub-engine.md` -> `docs/architecture/hub-architecture.md`) and `ai/doors/README.md`.
- 19 owning `docs/architecture/` and `docs/plugin-development/` pages receiving migrated door traps with source anchors (`34beac35ac`, `324e5fce4a`).
- 24 new local `README.md` indexes and 154 swept `internal/**/README.md` files; `ai/INSTRUCTIONS.md` (synced to `AGENTS.md`), `ai/META-DECISIONS.md`, `ai/INDEX.md`, `.claude/hooks/README.md`, `plan/templates/{TEMPLATE,TEMPLATE-FIX}.md`, `ai/skills/{ze-spec,ze-disposition}.md`, and 7 rule points + regenerated `ai/rules/{CORE,TRIGGERS,*.md}`.
- Verification: `./le doc check hierarchy` -> `documentation hierarchy is complete`; `./le doc coverage check` -> `documentation coverage baseline check passed` (178/178 subsystems, 0 uncovered, 0 baseline entries); `./le ai rules check condensed|render|metadata|points-roundtrip` -> all 4 PASS.

### Deviations from Plan
- None — all three owner decisions (P2-D1 Option A, P2-D2, P2-D3) and C-4 (`docs/architecture/le-tooling.md`) were implemented exactly as approved.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| P2-D1: Expand `RequiredSubsystemDirs` / `FindSubsystemReadme` to `cmd/*`, `pkg/*`, non-parent `internal/*`, `deploy`, `test`, `examples/plugin`; add 24 READMEs + `docs/architecture/le-tooling.md`; migrate traps; retire 14 coarse doors keeping `ai/doors/system.md` | Done | `internal/le/doc/index/subsystem_readme.go` (`RequiredSubsystemDirs`, `FindSubsystemReadme`, `isRequiredSubsystemDir`), `docs/architecture/le-tooling.md`, `ai/doors/system.md` | 178/178 subsystems covered, 0 baseline entries, only `README.md` and `system.md` remain in `ai/doors/` |
| P2-D2: Migrate `doctor-coverage` and `error-inventory` reports from `hookruntime.DoorsCovering` to `docindex.SubsystemOf` and remove `DoorsCovering` | Done | `internal/le/doc/index/subsystem_readme.go` (`SubsystemOf`), `internal/le/arch/doctorcoverage/{actions,doctorcoverage,report}.go`, `internal/le/arch/errorinventory/{actions,inventory,register,report}.go`; `internal/le/hookruntime/doors_covering.go` deleted | Live reports group by subsystem directory; zero remaining `DoorsCovering` callers |
| P2-D3: Leave `ready`/`in-progress` specs untouched, sweep unapproved specs, teach `carry.go` to permit dropping non-`departs` retired coarse-door rows, update `spec-workflow.md` departure row | Done | `internal/le/spec/design/carry.go` (`retiredCoarseDoorRow`, `carryChanges`, `carryAnswer`), `docs/contributing/spec-workflow.md` (`## Design decisions`), `b914b8375a` | 90 clean unapproved specs swept (284 rows); 0 `ready`/0 `in-progress` touched; `Admit` and `carry` verified |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestRequiredSubsystemDirsIncludesNonSubsystemTrees`, `TestCheckHierarchyCoversNonSubsystemTreesAndSingleSystemDoor`, `TestCoverageIncludesCmdPkgAndTopLevelInternalTrees`, `./le doc check hierarchy`, `./le doc coverage check` | 178/178 covered subsystems, 0 missing-readme, 0 catch-all-primary, empty `ai/doc-coverage-baseline.txt` |
| AC-2 | Done | `ls -la ai/doors/` (`README.md`, `system.md` only), `34beac35ac` + `324e5fce4a` trap migrations, `git grep` over live tree (0 retired door hits), `./le doc check hierarchy`, `./le doc coverage check`, `./le ai rules check` | All 14 coarse doors retired with zero knowledge loss |
| AC-3 | Done | `TestDoctorCoverageReportGroupsBySubsystem`, `TestDoctorCoverageScansTheCheckout`, `TestNotProblemLinesCarryCodes`, live `./le arch doctor-coverage report` | Groups by `subsystems`/`subsystem` via `docindex.SubsystemOf`; `check` and commit gate unchanged |
| AC-4 | Done | `TestErrorInventoryReportGroupsBySubsystem`, `./le test unit pkg path ./internal/le/arch/errorinventory/`, live `./le arch error-inventory report`, `git grep DoorsCovering` (0 code hits) | Emits `subsystem=<dir>` and `"subsystem"`; `doors_covering.go` deleted |
| AC-5 | Done | `TestCarryPermitsDroppingRetiredCoarseDoorRowOnly` (`internal/le/spec/design/carry_retired_door_test.go`) | Drops missing non-`departs` direct-child `ai/doors/*.md` rows (`rows-dropped`), refuses `departs`, `system.md`, `README.md`, existing doors, nested/traversal paths, non-door pages |
| AC-6 | Done | `TestAdmitAcceptsApprovedSpecCitingRetiredCoarseDoor`, `git show --name-only b914b8375a` (87 `design`, 2 `blocked`, 1 `skeleton`; 0 `ready`/`in-progress`), scan of `## Design documents` across all unapproved specs (0 remaining retired coarse-door rows) | Approved digests preserved; clean unapproved specs swept |
| AC-7 | Done | `./le ai hooks unit` (32/32 behavioral categories + population PASS), `TestWriteEditGatesSingleSystemDoorAndNonSubsystemReadme`, `TestDocsShowTheShortPackageAction`, `TestSurfaceLinesAreJudgedByEveryRule`, `./le test unit pkg path ./internal/le/doc/citation/`, `TestNetlinkIPv4RouteProbePatchApplied` | Hook seal `30c1ea52...` matches `HEAD`; `shortActionSurfaces` checks `internal/le/README.md` + `docs/architecture/le-tooling.md` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestRequiredSubsystemDirsIncludesNonSubsystemTrees` | Done | `internal/le/doc/index/subsystem_readme_test.go`, `TestRequiredSubsystemDirsIncludesNonSubsystemTrees` | PASS (6.8s pkg run) |
| `TestSubsystemOfResolvesNearestSubsystemAndFallback` | Done | `internal/le/doc/index/subsystem_readme_test.go`, `TestSubsystemOfResolvesNearestSubsystemAndFallback` | PASS (6.8s pkg run) |
| `TestCheckHierarchyCoversNonSubsystemTreesAndSingleSystemDoor` | Done | `internal/le/doc/wiring/hierarchy_test.go`, `TestCheckHierarchyCoversNonSubsystemTreesAndSingleSystemDoor` | PASS (18.9s run) |
| `TestCoverageIncludesCmdPkgAndTopLevelInternalTrees` | Done | `internal/le/doc/coverage/coverage_test.go`, `TestCoverageIncludesCmdPkgAndTopLevelInternalTrees` | PASS (48.6s pkg run) |
| `TestDoctorCoverageReportGroupsBySubsystem` | Done | `internal/le/arch/doctorcoverage/report_test.go`, `TestDoctorCoverageReportGroupsBySubsystem` | PASS (`-tags ze_core`) |
| `TestErrorInventoryReportGroupsBySubsystem` | Done | `internal/le/arch/errorinventory/actions_test.go`, `TestErrorInventoryReportGroupsBySubsystem` | PASS (pkg run) |
| `TestCarryPermitsDroppingRetiredCoarseDoorRowOnly` | Done | `internal/le/spec/design/carry_retired_door_test.go`, `TestCarryPermitsDroppingRetiredCoarseDoorRowOnly` | PASS (25.2s run) |
| `TestAdmitAcceptsApprovedSpecCitingRetiredCoarseDoor` | Done | `internal/le/spec/design/carry_retired_door_test.go`, `TestAdmitAcceptsApprovedSpecCitingRetiredCoarseDoor` | PASS (25.2s run) |
| `TestWriteEditGatesSingleSystemDoorAndNonSubsystemReadme` | Done | `internal/le/hookruntime/single_door_test.go`, `TestWriteEditGatesSingleSystemDoorAndNonSubsystemReadme` | PASS (23.4s run) |
| `TestDocsShowTheShortPackageAction` | Done | `internal/le/test/unit/pkg_test.go`, `TestDocsShowTheShortPackageAction` | PASS (30.1s run) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/le/doc/index/subsystem_readme.go` + `subsystem_readme_test.go` | Done | Landed in `24962fb45c` |
| `internal/le/doc/wiring/hierarchy_subsystem.go` + `hierarchy_test.go` | Done | Landed in `24962fb45c` |
| `internal/le/doc/coverage/coverage_test.go` | Done | Landed in `24962fb45c` |
| `internal/le/doc/citation/policed_test.go` | Done | Landed in `324e5fce4a` |
| `internal/le/arch/doctorcoverage/{actions,doctorcoverage,report,*_test}.go` | Done | Landed in `24962fb45c` |
| `internal/le/arch/errorinventory/{actions,inventory,register,report,actions_test}.go` | Done | Landed in `24962fb45c` |
| `internal/le/spec/design/carry.go` + `carry_retired_door_test.go` | Done | Landed in `12f126bf2c` |
| `internal/le/spec/mechanisms/specmechanisms.go` | Done | Landed in `bc53a8a1fa` |
| `internal/le/hookruntime/{doors_covering.go (removed),writeedit.go,specdoors.go,single_door_test.go}` | Done | Landed in `bc53a8a1fa` |
| `internal/le/ai/hooks/fixtures.go` | Done | Re-sealed in `bc53a8a1fa` |
| `internal/le/ai/rules/changeset.go`, `internal/le/test/unit/pkg_test.go`, `internal/le/le/root/heavy_test.go` | Done | Landed in `324e5fce4a` |
| `internal/component/bgp/policyview/view.go`, `internal/component/plugin/server/server_events.go`, `internal/le/vendorpatch/patches/netlink-route-probe-ipv4.patch` | Done | Landed in `324e5fce4a` |
| 24 new `README.md` indexes + `docs/architecture/le-tooling.md` + 19 trap-migrated docs + 154 swept `internal/**/README.md` + 14 removed coarse doors | Done | Landed in `34beac35ac`, `24962fb45c`, `324e5fce4a` |
| Rules, skills, templates, guides, and 90 swept unapproved specs | Done | Landed in `12f126bf2c`, `20f5124510`, `b914b8375a` |

### Audit Summary
- **Total items:** 20 (3 Task requirements + 7 ACs + 10 TDD tests)
- **Done:** 20
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| P2-D1: Cover all 24 non-subsystem code trees with local `README.md` indexes and `docs/architecture/le-tooling.md`, migrate all traps, and retire all 14 coarse doors leaving `ai/doors/system.md` alone | Live doc hierarchy + coverage gates + hook test | `./le doc check hierarchy` -> `documentation hierarchy is complete`; `./le doc coverage report` -> `subsystems: 178 (covered=178 uncovered=0 missing-readme=0 missing-primary=0 catch-all-primary=0)`; `ls -la ai/doors/` shows only `README.md` and `system.md`; `TestWriteEditGatesSingleSystemDoorAndNonSubsystemReadme` PASS |
| P2-D2: Group `doctor-coverage` and `error-inventory` reports by subsystem directory via `docindex.SubsystemOf` and remove `hookruntime.DoorsCovering` | Unit tests + live reports + grep | `TestDoctorCoverageReportGroupsBySubsystem` and `TestErrorInventoryReportGroupsBySubsystem` PASS; live `./le arch doctor-coverage report` and `./le arch error-inventory report` output subsystem groupings; `git grep DoorsCovering` returns 0 code hits |
| P2-D3: Keep `ready`/`in-progress` approval digests valid, sweep unapproved specs, and let `le spec design carry` drop retired non-`departs` coarse-door rows | Unit tests + commit audit | `TestCarryPermitsDroppingRetiredCoarseDoorRowOnly` and `TestAdmitAcceptsApprovedSpecCitingRetiredCoarseDoor` PASS; `b914b8375a` swept 284 rows across 90 clean unapproved specs (0 `ready`, 0 `in-progress`); 0 retired coarse-door rows remain in `## Design documents` of unapproved specs; `docs/contributing/spec-workflow.md` `## Design decisions` updated in `12f126bf2c` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | All in-scope requirements (AC-1..AC-7, P2-D1..P2-D3) landed and verified | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/retire-coarse-group-doors-8308c3e2-72f8-400d-aea5-a00ec0cddedd.md` |
| `./le spec review check` | clean (`review_gate: OK`, 33 files pinned: spec + 31 `HEAD` code files across all 7 `Spec-work: retire-coarse-group-doors` commits + 1 deleted `doors_covering.go`) |
| Rounds | 1 |
| Reviewer lenses used | Independent `/ze-close` + `/ze-review` (wiring, removed-behavior, logic, edge cases, security/path-traversal/approval-bypass, `## Design documents` lens, and 7-question Go style pass against `docs/contributing/ze-go-style.md` across all changed Go files) + `/ze-review-spec` (AC-1..AC-7, A-1..A-6, TDD Plan, Deliverables, Subsystems changed) — **CLEAN (0 BLOCKER, 0 ISSUE, 0 NOTE)** |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none | - | 0 BLOCKER, 0 ISSUE, 0 NOTE across all 7 commits | - | - |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `docs/architecture/le-tooling.md` + 24 new local `README.md` indexes | Yes | `ls -la` confirmed all 25 files present on disk (`cmd/{ze,ze-docker-host,ze-installer,ze-serial-shell}/README.md`, `pkg/{fleet,plugin,updatesig,ze,zefs}/README.md`, `internal/{analyze,appliance,chaos,exabgp,graph,install,iter,le,mrt,perf,test,thirdparty}/README.md`, `deploy/README.md`, `test/README.md`, `examples/plugin/README.md`, `docs/architecture/le-tooling.md`) |
| `internal/le/spec/design/carry_retired_door_test.go`, `internal/le/hookruntime/single_door_test.go` | Yes | Confirmed present via `git grep` (`TestCarryPermitsDroppingRetiredCoarseDoorRowOnly`, `TestAdmitAcceptsApprovedSpecCitingRetiredCoarseDoor`, `TestWriteEditGatesSingleSystemDoorAndNonSubsystemReadme`) and `git show --stat 12f126bf2c bc53a8a1fa` |
| `ai/doors/` (only `README.md` and `system.md`) | Yes | `ls -la ai/doors/` lists exclusively `README.md` (6209 bytes) and `system.md` (13367 bytes) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | 178 required code trees valid, empty baseline | `./le doc check hierarchy` -> `documentation hierarchy is complete`; `./le doc coverage check` -> `documentation coverage baseline check passed`; `./le doc coverage report` -> `subsystems: 178 (covered=178 uncovered=0 missing-readme=0 missing-primary=0 catch-all-primary=0)`; `ai/doc-coverage-baseline.txt` has 3 comment lines only |
| AC-2 | 14 coarse doors retired, traps migrated, 0 live citations | `ls -la ai/doors/` shows only `README.md`, `system.md`; `git grep` for all 14 retired door filenames outside `plan/`, `*_test.go`, `testdata` returned exit 1 (0 hits); `git grep` for `RegisterCompiledModule\|schemaFromResolved\|openProtected\|writer-stopped\|DADReported` verified traps in `docs/architecture/` |
| AC-3 | `doctor-coverage report` grouped by subsystem | `internal/le/arch/doctorcoverage/report.go` (`TreeReport.Subsystems`, `SubsystemGroup`, `treeReport`) and `actions.go` (`scanCheckout` -> `docindex.SubsystemOf`); main thread verified `TestDoctorCoverageScansTheCheckout\|TestNotProblemLinesCarryCodes` + full `-tags ze_core` PASS and live `./le arch doctor-coverage report` PASS |
| AC-4 | `error-inventory report` grouped by subsystem, `DoorsCovering` deleted | `internal/le/arch/errorinventory/{inventory,report}.go` (`Row.Subsystem`, `subsystem=`); `git grep -n DoorsCovering` returned 0 hits outside this spec; main thread verified `./le test unit pkg path ./internal/le/arch/errorinventory/` PASS and live `./le arch error-inventory report` PASS |
| AC-5 | `carry` drops only missing non-`departs` coarse door rows | `internal/le/spec/design/carry.go` (`retiredCoarseDoorRow`, `carryChanges`, `carryAnswer.Dropped`); main thread verified `./le test unit pkg path ./internal/le/spec/design/ run 'TestCarry\|TestAdmit'` PASS (25.2s) |
| AC-6 | 0 `ready`/`in-progress` modified, clean unapproved specs swept | `git show --name-only b914b8375a` status tally: 87 `design`, 2 `blocked`, 1 `skeleton` (0 `ready`, 0 `in-progress`, 0 `deferred`); scan of `## Design documents` across all `design`/`skeleton`/`blocked` specs returned `Total remaining retired coarse-door rows: 0` |
| AC-7 | Hooks, seal, citation, vendorpatch, and short-action tests green | Main thread verified `./le ai hooks unit` (32/32 PASS, seal `30c1ea52...` matches `HEAD`), `./le test unit pkg path ./internal/le/hookruntime/` PASS (23.4s), `./le test unit pkg path ./internal/le/test/unit/` PASS (30.1s), `./le test unit pkg path ./internal/le/doc/citation/` PASS (4.0s), `./le test unit pkg path ./internal/le/vendorpatch/` PASS (4.4s), `./le test unit pkg path ./internal/le/spec/mechanisms/` PASS (6.4s) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `./le doc check hierarchy`, `./le doc coverage check`, `./le arch doctor-coverage report`, `./le arch error-inventory report`, `./le spec design carry`, `./le ai hooks pretool-write` | N-A (Scope is `tooling`; offline `./le` commands with no `ze` daemon runtime `.ci` path) | Yes — all 6 Wiring Test table entries exist and pass (`TestCheckHierarchyCoversNonSubsystemTreesAndSingleSystemDoor`, `TestCoverageIncludesCmdPkgAndTopLevelInternalTrees`, `TestDoctorCoverageReportGroupsBySubsystem`, `TestErrorInventoryReportGroupsBySubsystem`, `TestCarryPermitsDroppingRetiredCoarseDoorRowOnly`, `TestWriteEditGatesSingleSystemDoorAndNonSubsystemReadme`), plus live CLI runs |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `./le doc check hierarchy` exits 0 (`documentation hierarchy is complete`); `./le ai hooks unit` 32/32 PASS; `TestWriteEditGatesSingleSystemDoorAndNonSubsystemReadme` PASS |
| A-2 | confirmed | `TestAdmitAcceptsApprovedSpecCitingRetiredCoarseDoor` PASS; `b914b8375a` touched 0 `ready`/0 `in-progress` specs |
| A-3 | confirmed | All unique contracts/traps from the 14 retired doors verified present in `ai/doors/system.md`, `docs/architecture/le-tooling.md`, and 19 owning docs (`34beac35ac`, `324e5fce4a`) |
| A-4 | confirmed | `TestNetlinkIPv4RouteProbePatchApplied` PASS (4.4s) after `324e5fce4a` updated the preamble above `diff --git` |
| A-5 | confirmed | `TestDocsShowTheShortPackageAction` + `TestSurfaceLinesAreJudgedByEveryRule` PASS (30.1s); `./le test unit pkg path ./internal/le/doc/citation/` PASS (4.0s); 5 structural fixture updates in `24962fb45c` approved via `Weakening-approved:` |
| A-6 | confirmed | 3 synthetic fixtures updated with `ze-test-judge` approval in `24962fb45c`; `doc/index` (6.8s), `doc/wiring` (18.9s), and `doc/coverage` (48.6s) all PASS |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Category 10 (Test infrastructure): `test/README.md`, `internal/test/README.md`, `docs/architecture/testing/runner-architecture.md` | Verified `34beac35ac` added `test/README.md`, `internal/test/README.md`, and runner traps with source anchors `internal/test/runner/{parsing,ports}.go` | Yes |
| Category 12 (Internal architecture): `docs/architecture/le-tooling.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/contributing/{navigating-the-code,documentation-testing,spec-workflow,error-inventory}.md`, `ai/doors/{system,README}.md` | Verified `12f126bf2c` updated `docs/contributing/spec-workflow.md` `## Design decisions` (2026-12-13) for the approved `departs` row; `24962fb45c` added `docs/architecture/le-tooling.md` and updated `doctor-and-health-checks.md` + `error-inventory.md`; `20f5124510` updated `navigating-the-code.md` + `documentation-testing.md`; `./le doc check hierarchy` and `./le doc coverage check` exit 0 | Yes |
| Category 16 & 17 (Source anchors & examples): `ai/INSTRUCTIONS.md`, `AGENTS.md`, `ai/META-DECISIONS.md`, `ai/INDEX.md`, `.claude/hooks/README.md`, `plan/templates/{TEMPLATE,TEMPLATE-FIX}.md`, `ai/skills/{ze-spec,ze-disposition}.md`, `ai/rules/points/*` | Verified `20f5124510`; `diff -u <(sed '1d' AGENTS.md) ai/INSTRUCTIONS.md` clean; `./le ai rules check condensed\|render\|metadata\|points-roundtrip` all 4 PASS | Yes |
| Non-applicable categories (1-9, 11, 13-15): shipped daemon features, config/YANG, CLI, API/RPC, plugins, wire format, RFCs, metrics | Scope is `tooling` only; `git show --stat` across all 7 commits confirms zero YANG, RPC, feature declaration, or protocol wire edits (only 2 Go comment updates in `internal/component/` in `324e5fce4a`) | Yes |
| Citation check before Commit B deletion | `git grep -n spec-retire-coarse-group-doors` shows only bare stem in `internal/le/ai/hooks/fixtures.go` (`hookSourcesDigest` reseal note) and this spec itself (0 path citations); `./le spec citation` shows 0 dangling refs for this spec | Yes |
