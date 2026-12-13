# Spec: governing-rfc-design-gate

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | tooling \| docs |
| Priority | P3 |
| Subsystem | evidence |
| Release reason | Post-release developer tooling and design-gate enforcement; no implemented product feature fails to work as advertised without it. |
| RFC gaps | - |
| Depends | spec-docs-read-before-authoring.md |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-13 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Agents periodically ask Thomas design questions that are already settled by a governing RFC (or an updating RFC such as RFC 7606 for RFC 4271, or an external publisher contract under `standards/<publisher>/`), even though `ai/META-DECISIONS.md`, `ai/rules/rfc-compliance.md`, and `ai/rules/CORE.md` forbid it. Prose rules alone do not bind a protocol subsystem to its governing standards at design, judge, or edit time.

Immediate rule and skill updates (`ai/META-DECISIONS.md`, `ai/skills/ze-design.md`, `ai/skills/ze-spec.md`, `ai/skills/ze-design-judge.md`) landed in commit `18872d463e`. This follow-up spec adds mechanical derivation and enforcement on top of `spec-docs-read-before-authoring.md` once its read-ledger and subsystem `README.md` infrastructure lands:

1. **Derive governing standards per subsystem without duplicating declarations.** Resolve each subsystem's governing standards from existing authoritative sources: `RFC requirement:` test tags under the subsystem directory (the same edges materialized under `standards/rfc/requirements/`), plus any `standards/<publisher>/short/` or `standards/rfc/short/` paths declared in the subsystem's local `README.md` (`## What to read before editing`), expanded automatically through `updates` and `obsoletes` edges in `standards/rfc/graph.tsv`.
2. **Extend the per-agent read ledger to standards texts.** Allow `internal/le/doc/readrecord` and `internal/le/hookruntime` to record reads of `standards/rfc/full/*.txt`, `standards/rfc/drafts/*.txt`, and `standards/<publisher>/full/*` alongside Markdown files. Keep code-edit gates focused on compact summaries (`standards/rfc/short/` and `standards/<publisher>/short/`) rather than forcing whole-file reads of multi-thousand-line full RFC texts on every small edit.
3. **Derive and gate governing standards in spec design checks and `ze-design-judge`.** Extend `./le spec design documents` (`internal/le/spec/design/documents.go`) to list every governing standard derived from `## Subsystems changed` (including updating/obsoleting RFCs from `standards/rfc/graph.tsv`), require protocol and external-contract specs to account for those governing standards in `## Design documents`, and require `ze-design-judge` (`internal/le/spec/design/judge.go`) to verify reads of the derived standard summaries and cited `full/` sections before approving—and to refuse any design that contradicts a governing standard or leaves a standard-settled question in `### Choices for Thomas`.
4. **Evaluate optional `AskUserQuestion` / `ask_question` pre-tool guard at design time.** Decide whether to add a narrow `PreToolUse` check on `AskUserQuestion` (Claude Code) and `ask_question` (Antigravity) that refuses only when a claimed spec touches a subsystem with unread governing standards (never blocking unrelated questions such as strongest-tier model authorization, and never inspecting prose wording).

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform-wide invariants and registration boundaries
  → Constraint: every new check or action registers through `nativeHookActions` or `leroot.RegisterActions`; no product component imports `internal/le`
- [ ] `ai/doors/le-tooling.md` - boundaries and traps for `internal/le` hooks, doc gates, and spec tooling
  → Constraint: hooks run in every concurrent session; verdicts must be host-independent and fail closed on unreadable data without false refusals
- [ ] `docs/contributing/spec-workflow.md` - `./le spec design documents`, `./le spec design check`, and `./le spec design judge`
  → Constraint: `internal/le/spec/design` cannot import `internal/le/rfc` because `spec/roadmap` tests close an import cycle through `internal/le/spec` (documented on `requirementPrefix` in `internal/le/spec/design/check.go`)
- [ ] `docs/contributing/navigating-the-code.md` - six-step reading protocol, subsystem `README.md` format, and per-agent read ledger
  → Constraint: hooks call in-process producers, never parse rendered `ai/CODE-TO-DOCS.md`
- [ ] `docs/contributing/rfc-conformance-gates.md` - `standards/rfc/graph.tsv`, `standards/rfc/requirements/`, and `{updated-by: <ID>; why}` markers
  → Constraint: `standards/rfc/graph.tsv` is the single derived authority for `updates` and `obsoletes` edges between RFCs and drafts
- [ ] `standards/README.md` and `standards/rfc/README.md` - layout of `standards/rfc/` and publisher folders under `standards/<publisher>/`
  → Constraint: non-IETF external contracts live under `standards/<publisher>/short/` and `standards/<publisher>/full/`, not only `standards/rfc/`

**Key insights:**
- `internal/le/spec/design/check.go` already supports validating `standards/rfc/short/` rows (`contractSummaries`) in `## Design documents`, but only when the author voluntarily adds them; `documents.go` does not yet derive governing standards from `## Subsystems changed`.
- `standards/rfc/graph.tsv` already carries `updates` and `obsoletes` edges, and `standards/rfc/requirements/` plus `RFC requirement:` test tags already map code packages to RFC stems; duplicating updating-RFC lists by hand in `<subsystem>/README.md` would violate single-declaration principles.
- Forcing whole-file reads of full RFC `.txt` files on every small Go edit would exhaust context or incentivize `head -n 1` theater; compact summaries fit code-edit gates, while section-scoped full-text reads belong on spec design and judge gates.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/doc/readrecord/ledger.go` - `validDocLedgerKey`, `AppendDocRead`, and `ReadDocLedger` accept only `.md` paths
- [ ] `internal/le/hookruntime/docsread.go` - `recordDocReadPath`, `writeDocsRead`, `bashDocRead`, and `agentDocsRead` record and enforce `.md` subsystem `README.md`, primary design doc, and `// Design:` pages only
- [ ] `internal/le/doc/index/subsystem_readme.go` - `ParseSubsystemReadme` extracts `PrimaryDesignDoc` and `ReadBeforeEditing` paths from `<subsystem>/README.md`
- [ ] `internal/le/spec/design/documents.go` - `derive` resolves doors, subsystem `README.md`, primary design docs, `// Design:` pages, and `<!-- source: -->` anchors, but derives no governing RFCs or external standards
- [ ] `internal/le/spec/design/check.go` - `checkSpec` validates voluntarily added `standards/rfc/short/` rows (`contractSummaries`) and checks `## Design presentation` subsections, but requires no governing-standard rows on protocol specs
- [ ] `internal/le/spec/design/judge.go` - `judge` verifies judge reads for doors and cited sections, but requires no reads of derived governing standards
- [ ] `internal/le/hookruntime/antigravity.go` - `translateAntigravityPayload` maps `run_command`, `write_file`, `edit_file`, `read_file`, and `invoke_subagent` onto `hookruntime.Payload`

**Behavior to preserve:**
- Existing door, `## Design decisions`, `## Facts`, subsystem `README.md`, and primary design-doc read gates and check semantics.
- Existing `owes-row` semantics for decision-less `docs/architecture/` pages and `carry` rules for owner-choice-only spec updates.
- Non-protocol specs (tooling, docs, UI with no governing standard) owe zero standard rows and zero standard reads.
- Hook checks inspect only command, path, and file facts—never prose wording (`ai/META-DECISIONS.md`).

**Behavior to change:**
- Governing standards for a subsystem are derived automatically from existing `RFC requirement:` test tags, `<subsystem>/README.md` `## What to read before editing` standard links, and `standards/rfc/graph.tsv` `updates`/`obsoletes` closure.
- The per-agent read ledger records reads of `standards/rfc/full/*.txt`, `standards/rfc/drafts/*.txt`, and `standards/<publisher>/full/*` in addition to `.md` files.
- `./le spec design documents`, `./le spec design check`, and `./le spec design judge` derive, display, validate, and verify reads of governing standards for protocol and external-contract specs.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| RFC dependency graph | `standards/rfc/graph.tsv` (generated by `./le rfc update`) | Records every `updates`, `obsoletes`, and `builds-on` edge between RFCs and Internet-Drafts | Extends (consumer): design derivation expands each subsystem's direct RFCs through `updates` and `obsoletes` edges without duplicating updating-RFC lists |
| RFC requirement test tags and index | `RFC requirement:` tags in `*_test.go`, `standards/rfc/requirements/<stem>.md` | Maps implemented RFC requirements to exact package test paths | Extends (consumer): derives each subsystem's implemented RFC stems directly from the package tree instead of a hand-maintained table |
| Subsystem `README.md` index | `internal/le/doc/index/subsystem_readme.go` (`ParseSubsystemReadme`, `ReadBeforeEditing`) | Lists cross-cutting docs and standards under `## What to read before editing` and verifies every path resolves on disk | Extends (consumer): picks up declared `standards/` links as supplementary governing standards for subsystems without RFC test tags yet (including `standards/<publisher>/`) |
| Per-agent read ledger | `internal/le/doc/readrecord/ledger.go` (`AppendDocRead`, `ReadDocLedger`, `validDocLedgerKey`) | Records per-agent reads of tracked `.md` files under `tmp/session/.doc-read-<fingerprint>` | Extends: accepts `standards/rfc/full/*.txt`, `standards/rfc/drafts/*.txt`, and `standards/<publisher>/full/*` paths alongside `.md` files |
| Spec design derivation, check, and judge | `internal/le/spec/design/documents.go` (`derive`), `check.go` (`checkSpec`, `contractSummaries`), `judge.go` (`judge`) | Derives design pages, validates `## Design documents` (including voluntarily cited `standards/rfc/short/` rows), and verifies judge reads across Claude Code, Antigravity, and Codex | Extends: derives governing standards for `## Subsystems changed`, enforces their presence on protocol/contract specs, and requires judge reads before approval |
| Hook runtime and Antigravity adapter | `internal/le/hookruntime/docsread.go`, `antigravity.go` (`translateAntigravityPayload`) | Runs `PreToolUse` and `PostToolUse` read-recording and edit/agent gates across Claude Code and Antigravity | Extends: records standard-text reads on `Read`/`read_file`/plain Bash prints, requires compact standard summaries where appropriate, and evaluates an optional `AskUserQuestion`/`ask_question` guard at design time |

## Design documents

To be derived with `./le spec design documents spec plan/post-release/engineering/spec-governing-rfc-design-gate.md` once `spec-docs-read-before-authoring.md` lands and this spec enters `design`.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "A feature registers from `init()` in its own `register.go` and is discovered." | agrees | Derivation reads existing test tags, `standards/rfc/graph.tsv`, and subsystem `README.md` files rather than adding a hardcoded protocol-to-RFC switch |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `./le spec design documents`, `./le spec design check`, and `./le spec design judge` invoked by spec authors, `ze-design-judge`, and commit/claim gates.
- `PostToolUse` (`Read`/`read_file`) and `PreToolUse` (`Write`/`Edit`/`Bash`/`Task`/`Agent`/`invoke_subagent`) hook invocations through `./le ai hooks`.

### Transformation Path
1. **Governing-standard derivation:** Given one or more subsystem directories, a shared cycle-free helper resolves direct RFC stems from `RFC requirement:` test tags under those directories plus `standards/` paths listed in each enclosing `<subsystem>/README.md`, then expands transitive `updates` and `obsoletes` edges from `standards/rfc/graph.tsv`.
2. **Read recording:** `hookSourceRead` and `bashDocRead` record reads of tracked `.md` files and tracked standard texts under `standards/rfc/full/`, `standards/rfc/drafts/`, and `standards/<publisher>/full/` into the per-agent read ledger (and section/range reads for Antigravity and Codex transcripts).
3. **Spec derivation and check:** `./le spec design documents` lists derived governing standards (summary path, authoritative text path, and `updates`/`obsoletes` reason) alongside derived design pages; `./le spec design check` refuses a spec whose subsystems have derived governing standards when `## Design documents` omits them (exact obligation shape to be decided in `design`).
4. **Judge verification:** `./le spec design judge` refuses an `approve` verdict until the independent judge has read the required governing standard summaries and cited full-text sections across all three harnesses (Claude Code, Antigravity, Codex).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `internal/le/spec/design` ↔ `standards/` | Reads `standards/rfc/graph.tsv`, `standards/rfc/short/`, `standards/<publisher>/short/`, and package `RFC requirement:` tags without importing `internal/le/rfc` | No |
| `internal/le/hookruntime` ↔ `internal/le/doc/readrecord` | Appends and queries per-agent read records under `tmp/session/` | No |
| Harness (Claude Code / Antigravity / Codex) ↔ `./le spec design judge` and `./le ai hooks` | Stdin JSON hook envelopes and per-harness transcript/read-record checks | No |

### Changed-Wire Census

To be completed during `design` once `spec-docs-read-before-authoring.md` lands; expected scope is limited to existing `le spec design documents | json` output fields and (if chosen) hook JSON envelopes for `AskUserQuestion` / `ask_question`.

**Search evidence:** Skeleton placeholder—to be populated during `design`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `./le spec design documents` JSON output | writer / reader | `internal/le/spec/design/documents.go` (`derivation`) | Skeleton placeholder—to be verified in `design` | Preserve existing fields; add governing-standard fields additively |

### Integration Points
- `internal/le/doc/readrecord/ledger.go` - widen `validDocLedgerKey` for `standards/` full texts
- `internal/le/hookruntime/docsread.go` - widen `recordDocReadPath` and `bashDocRead` to credit `standards/` text reads
- `internal/le/spec/design/documents.go` - derive governing standards and their `graph.tsv` `updates`/`obsoletes` closure
- `internal/le/spec/design/check.go` - validate governing-standard coverage in `## Design documents`
- `internal/le/spec/design/judge.go`, `antigravity.go`, `codex.go` - verify judge reads of derived standard summaries and cited full-text sections across all three harnesses

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | To be verified during `design` |
| No unintended coupling (components stay isolated) | No | Must preserve `internal/le/spec/design` independence from `internal/le/rfc` (cycle avoidance) |
| No duplicated functionality (extends existing, does not recreate) | No | Derives from `RFC requirement:` tags, `standards/rfc/graph.tsv`, and subsystem `README.md` |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Developer tooling, no packet/wire hot path |
| Registration over hardcoding, outbound | No | To be verified during `design` |
| Registration over hardcoding, inbound | No | No hardcoded subsystem-to-RFC map |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `spec-docs-read-before-authoring.md` lands `internal/le/doc/readrecord/ledger.go`, `internal/le/doc/index/subsystem_readme.go`, and `internal/le/hookruntime/docsread.go` before this spec starts | Working tree state on 2026-12-13 | Rebase design onto final landed shapes | Read committed files when moving to `design` | unvalidated |
| A-2 | `standards/rfc/graph.tsv` is materialized or derivable when `./le spec design documents` runs | `standards/rfc/README.md`, `ai/rules/repo-maintenance.md` | Derivation must tolerate or invoke graph generation cleanly rather than silently returning zero updaters | Inspect `internal/le/derived` and `internal/le/rfc` in `design` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Requiring full RFC `.txt` reads on every code edit causes context bloat or `head -n 1` bypasses | Agents truncating RFC reads on small bug fixes | Gate code edits on compact summaries (`short/`), reserve section-scoped `full/` enforcement for spec design and judge gates |
| R-2 | Broad subsystem roots (such as `internal/component/bgp/`) pull dozens of unrelated RFCs into every narrow spec | Spec derivation listing 30+ RFCs for a single-plugin change | Derive from the narrowest directory named in `## Subsystems changed`, not an ancestor root |
| R-3 | `PreToolUse` on `AskUserQuestion`/`ask_question` blocks non-protocol questions (model tier authorization, scope confirmation) | False refusals in non-protocol or pre-claim turns | Keep tool-question hook optional/narrow (only when a claimed spec has unread governing standards) and make `ze-design-judge` the primary blocking gate |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | False hook refusals block concurrent agent sessions; overly loose derivation misses governing RFCs |
| How is it reverted? | Single commit revert of `internal/le` tooling and docs |
| Who else touches this path? | `spec-docs-read-before-authoring.md` (`in-progress`, prerequisite) and `spec-standards-folder-rfc-move.md` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le spec design documents` | → | Governing-standard derivation (`internal/le/spec/design`) | `TestDeriveGoverningStandards` (to be finalized in `design`) |
| `./le spec design check` | → | Governing-standard check (`internal/le/spec/design`) | `TestCheckRequiresGoverningStandards` (to be finalized in `design`) |
| `./le ai hooks mark-source-read` | → | Standards read ledger (`internal/le/hookruntime`, `internal/le/doc/readrecord`) | `TestRecordStandardsFullTextRead` (to be finalized in `design`) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A spec declaring a protocol subsystem directory under `## Subsystems changed` | `./le spec design documents` lists every governing RFC/standard derived from that directory's `RFC requirement:` test tags and enclosing `<subsystem>/README.md`, plus every transitive `updates`/`obsoletes` standard from `standards/rfc/graph.tsv` | Standards outside the declared directory and its `updates`/`obsoletes` closure are omitted because narrow scope keeps reading bounded |
| AC-2 | A protocol spec missing governing-standard accounting in `## Design documents` | `./le spec design check` refuses the spec naming each owed governing standard and its fix command, while non-protocol specs with zero derived standards pass unchanged | Non-protocol specs with zero derived governing standards require no standard rows |
| AC-3 | An independent `ze-design-judge` agent submitting `approve` before reading derived governing standards | `./le spec design judge` refuses the verdict across Claude Code, Antigravity, and Codex, naming the unread standard paths and exact ranges | A `refuse` verdict remains permitted without reading every standard when an earlier defect already settles refusal |
| AC-4 | An agent reading a file under `standards/rfc/full/`, `standards/rfc/drafts/`, or `standards/<publisher>/full/` via `Read`, `read_file`, or plain Bash print | The per-agent read ledger records the clean checkout-relative path and clears standard-read gates for that agent without crediting paths outside the checkout | Non-standard `.txt` files outside `standards/` remain ignored by the doc/standard read ledger |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestDeriveGoverningStandards` | Deriving direct standards from test tags + subsystem `README.md` and expanding `graph.tsv` `updates`/`obsoletes` edges | |
| `TestCheckRequiresGoverningStandards` | Refusing protocol specs that omit derived governing standards while allowing non-protocol specs | |
| `TestJudgeRequiresGoverningStandardReads` | Refusing judge approval when governing standards are unread across Claude Code, Antigravity, and Codex | |
| `TestRecordStandardsFullTextRead` | Recording `standards/rfc/full/*.txt`, `standards/rfc/drafts/*.txt`, and `standards/<publisher>/full/*` in the per-agent read ledger | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `graph.tsv` transitive closure depth | cycle-safe traversal | finite DAG / cycle visited-set | N/A | cycle must terminate without infinite loop |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| N-A (tooling CLI/hook unit + fixture tests) | `internal/le/spec/design/*_test.go`, `internal/le/hookruntime/*_test.go` | Native `./le spec design` and `./le ai hooks` checks | |

## Subsystems changed

- `internal/le/doc/readrecord` - allow tracked `standards/` full-text paths in the per-agent read ledger
- `internal/le/hookruntime` - record reads of `standards/` full-text files and enforce compact standard-summary reads (plus optional narrow `AskUserQuestion`/`ask_question` check if selected in `design`)
- `internal/le/spec/design` - derive governing standards and `graph.tsv` `updates`/`obsoletes` edges, require accounting in `## Design documents`, and require judge reads before approval
- `docs/contributing` - document governing-standard derivation and judge requirements in `spec-workflow.md` and `navigating-the-code.md`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | Developer tooling under `internal/le`, no daemon YANG schema |
| YANG validation constraints | N-A | No YANG leaves |
| YANG custom validators | N-A | No YANG leaves |
| CLI commands/flags | No | Extends existing `./le spec design` and `./le ai hooks` actions with no new top-level verb |
| CLI grammar (keyword before value) | N-A | No new CLI grammar keywords |
| Editor autocomplete | N-A | No daemon config/CLI leaves |
| Functional test for new RPC/API | N-A | No daemon RPC/API |
| Pipe completeness | N-A | Existing `./le spec design` renderers already use shared command rendering |
| Env var registration | N-A | No new env vars |
| Doctor check for runtime dependencies | N-A | No daemon runtime dependencies |
| Doctor code per problem class | N-A | Developer tooling refusals only |
| Prometheus counters/metrics | N-A | Developer tooling only |
| BGP family surface | N-A | Not a BGP family |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|----------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | N-A | Developer tooling only |
| 2 | Config syntax changed? | N-A | No config syntax changes |
| 3 | CLI command added/changed? | N-A | No `ze` CLI changes |
| 4 | API/RPC added/changed? | N-A | No daemon API/RPC changes |
| 5 | Plugin added/changed? | N-A | No plugin changes |
| 6 | Has a user guide page? | N-A | Developer tooling only |
| 7 | Wire format changed? | N-A | No wire format changes |
| 8 | Plugin SDK/protocol changed? | N-A | No plugin SDK changes |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | Tooling enforces RFC checks, changes no protocol behavior |
| 10 | Test infrastructure changed? | N-A | No `.ci` functional runner changes |
| 11 | Affects daemon comparison? | N-A | Internal tooling only |
| 12 | Internal architecture changed? | Yes | `docs/contributing/spec-workflow.md`, `docs/contributing/navigating-the-code.md`, `.claude/hooks/README.md` |
| 13 | Route metadata keys added/changed? | N-A | No route metadata |
| 14 | Prometheus counters added/changed? | N-A | No metrics |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | N-A | No product registrations |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | To be derived via `./le spec citation anchors` in `design` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Verify `./le spec design documents` output examples in `docs/contributing/spec-workflow.md` |

## Design presentation

To be completed during `design` before independent judgment and owner approval.

### What changes

Placeholder for `design` phase.

### Before and after

Placeholder for `design` phase.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Hand-maintained updating-RFC lists in every `<subsystem>/README.md` | Duplicates `RFC requirement:` test tags and `standards/rfc/graph.tsv`, violating single declaration |
| Requiring whole-file `standards/rfc/full/*.txt` reads on every Go edit | Bloats agent context on small edits and incentivizes superficial `head -n 1` reads |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Whether to also add a narrow `PreToolUse` guard on `AskUserQuestion` / `ask_question` when a claimed spec has unread governing standards | (a) Defer until after `ze-design-judge` enforcement is measured; (b) Include in this spec alongside `ze-design-judge` enforcement | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add governing-standard derivation helper, widen read-ledger validation, and write failing unit tests
2. **Phase: Spec derivation and check** -- extend `./le spec design documents` and `./le spec design check` to derive and enforce governing standards
3. **Phase: Judge and hook enforcement** -- extend `./le spec design judge` across Claude Code, Antigravity, and Codex and wire read-ledger recording in `internal/le/hookruntime`
4. **Phase: Documentation and hook seal** -- update `docs/contributing/spec-workflow.md`, `docs/contributing/navigating-the-code.md`, `.claude/hooks/README.md`, and reseal hook source digest if hooks changed

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|

## Known Limitations
- Plain-text questions asked at the end of a turn outside a spec design flow are governed by the rules and skills (`ai/META-DECISIONS.md`, `ai/skills/ze-design.md`, `ai/skills/ze-spec.md`) rather than a prose-parsing hook, because Ze hooks never judge message wording.
- Non-IETF publisher standards under `standards/<publisher>/` are not yet in `standards/rfc/graph.tsv` until `plan/post-release/engineering/spec-standards-folder-rfc-move.md` lands; until then, they are picked up from `<subsystem>/README.md` `## What to read before editing`.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist and Documentation Update Checklist completed
