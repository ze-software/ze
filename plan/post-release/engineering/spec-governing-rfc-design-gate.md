# Spec: governing-rfc-design-gate

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | tooling \| docs |
| Priority | P3 |
| Subsystem | evidence |
| Release reason | Post-release developer tooling and design-gate enforcement; no implemented product feature fails to work as advertised without it. |
| RFC gaps | - |
| Depends | spec-docs-read-before-authoring.md |
| Phase | 4/4 |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-14 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Agents periodically ask Thomas design questions that are already settled by a governing RFC, by an updating or obsoleting RFC (such as RFC 7606 or RFC 8654 updating RFC 4271), or by an external publisher contract under `standards/<publisher>/`, even though `ai/META-DECISIONS.md`, `ai/rules/rfc-compliance.md`, and `ai/rules/CORE.md` forbid it. Prose rules alone do not mechanically bind a protocol subsystem to its governing standards at design derivation, check, or judge time.

Immediate rule and skill updates (`ai/META-DECISIONS.md`, `ai/skills/ze-design.md`, `ai/skills/ze-spec.md`, `ai/skills/ze-design-judge.md`) landed in commit `18872d463e`. This follow-up spec adds mechanical derivation and enforcement on top of `spec-docs-read-before-authoring.md` once its read-ledger and subsystem `README.md` infrastructure lands:

1. **Derive governing standards per subsystem from existing declarations.** Resolve each declared subsystem's direct standards from `RFC requirement:` test tags inside eligible test carriers under that directory plus normative `standards/` paths listed in its enclosing `<subsystem>/README.md` (`## What to read before editing`), then expand every standard transitively through `updates` and `obsoletes` edges from `internal/le/rfc/graph` without duplicating updating-RFC lists by hand.
2. **Extend the per-agent read ledger and plain-text section records to `standards/` full texts.** Allow `internal/le/doc/readrecord` and `internal/le/hookruntime` to record reads of `standards/rfc/full/*.txt`, `standards/rfc/drafts/*.txt`, and `standards/<publisher>/full/*.txt` alongside Markdown files (handling worktree `<64-hex>/` prefixes cleanly), and support plain-text RFC/draft section and whole-file verification so `ze-design-judge` can verify reads of full standard texts across Claude Code, Antigravity, and Codex.
3. **Derive, check, and judge governing standards on protocol and external-contract specs.** Extend `./le spec design documents` (`internal/le/spec/design/documents.go`) with an additive `standards` list, widen `./le spec design check` (`internal/le/spec/design/check.go`) to cover `standards/<publisher>/short/*.md` and `standards/*/full/*.txt` while enforcing a Floor + Cited-Standard Lineage Closure rule, and extend `./le spec design judge` (`judge.go`, `antigravity.go`, `codex.go`) to verify judge reads of cited standard sections and updating/obsoleting standards before `approve` (while still permitting immediate `refuse`).
4. **Keep code-edit hooks fast and avoid prose-free question-hook deadlocks.** Preserve existing per-file `// Design: standards/*/short/*.md` read enforcement on code edits without dumping 50+ transitively derived RFCs into every small code edit or subagent brief, and defer any `PreToolUse` hook on `AskUserQuestion` / `ask_question` (presented as Choice C-1 for Thomas).

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform-wide invariants and registration boundaries
  → Constraint: every new check or action registers through `nativeHookActions` or `leroot.RegisterActions`; no product component imports `internal/le`
- [ ] `ai/doors/le-tooling.md` - boundaries and traps for `internal/le` hooks, doc gates, and spec tooling
  → Constraint: hooks run in every concurrent session; verdicts must be host-independent, fail closed on unreadable data, and avoid false refusals
- [ ] `docs/contributing/spec-workflow.md` - `./le spec design documents`, `./le spec design check`, `./le spec design judge`, and `./le spec design carry`
  → Constraint: `internal/le/spec/design` cannot import `internal/le/rfc` because `internal/le/spec/roadmap` tests blank-import `internal/le/spec` and `internal/le/repo` (which imports `internal/le/rfc`), closing an import cycle; `DesignDigest` must stay unchanged for legacy specs and checklists
- [ ] `docs/contributing/navigating-the-code.md` - six-step reading protocol, subsystem `README.md` format, derived indexes, and hook source seal
  → Constraint: hooks and checkers call in-process producers, never parse rendered derived artifacts; adding a new package called directly by `hookruntime` requires updating `hookSourcePackages` (`internal/le/ai/hooks/fixtures.go`), `hookAuthorityPackages`, and resealing `hookSourcesDigest`
- [ ] `docs/contributing/rfc-conformance-gates.md` - `internal/le/rfc/graph`, `standards/rfc/graph.tsv`, `standards/rfc/requirements/`, and carrier exclusions
  → Constraint: `standards/rfc/graph.tsv` and `standards/rfc/requirements/` are gitignored and deleted by `derived.Invalidate` on Go and spec edits; in-process `graph.Load` (or a header-only `graph.LoadLineage`) is the live authority, and 30 updater/obsoleter stems in the corpus have full `.txt` texts with no `short/*.md` summary
- [ ] `standards/README.md` and `standards/rfc/README.md` - layout of `standards/rfc/` and publisher folders under `standards/<publisher>/`
  → Constraint: non-IETF contracts live under `standards/<publisher>/short/` and (when license permits) `standards/<publisher>/full/`; `standards/rfc/declined/` and `standards/reference/` are excluded from normative standards
- [ ] `plan/learned/DESIGN-HISTORY.md` - recorded incidents where reading only a base RFC broke an updating RFC
  → Decision: RFC 4271 section 4.1's 4096-byte message cap was superseded by RFC 8654 extended messages (65535 bytes); checking a base RFC without its `graph.Graph` updaters directly causes wrong designs

**Key insights:**
- `internal/le/rfc/graph` is already a pure leaf package importing only stdlib and `internal/core/textbuf`, so `internal/le/spec/design`, `internal/le/standards`, and `internal/le/hookruntime` can import it directly with zero import cycles.
- A new pure-leaf package `internal/le/standards` (importing only stdlib, `internal/core/textbuf`, and `internal/le/rfc/graph`) gives `internal/le/rfc`, `internal/le/spec/design`, `internal/le/doc/readrecord`, and `internal/le/hookruntime` one shared declaration for requirement prefixes, path allowlisting, tag-stem scanning, and lineage derivation—eliminating the duplicated `requirementPrefix` copy in `internal/le/spec/design/check.go`.
- Core protocol directories carry high RFC cardinality (`internal/component/bgp/reactor` has 51+ direct RFCs; `internal/component/bgp/fsm` has 1 direct RFC with 12 updaters in `graph.tsv`). Requiring a row for every derived RFC would force 50+ boilerplate rows on a narrow bug fix, contradicting `ai/META-DECISIONS.md` ("a row only for documentation that says something about the change"). A Floor + Cited-Standard Lineage Closure rule closes both failure modes cleanly without boilerplate.
- `readrecord.RecordRead` skips span records when `wholePage` is true (`start == 1 && reachesEnd`), which writes zero bytes for plain-text `.txt` files that have no Markdown `#` headings; fixing this in `readrecord` enables digest-pinned verification of whole and partial `.txt` standard reads on Claude Code, matching Antigravity and Codex.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/rfc/graph/graph.go` - `Load` parses `standards/rfc/full/*.txt` and `standards/rfc/drafts/*.txt` into `Graph` with `KindBuildsOn`, `KindUpdates`, and `KindObsoletes` edges; exports `Updaters(stem)` via `sources(KindUpdates, stem)` but has no exported `Obsoleters` or transitive lineage closure helper
- [ ] `internal/le/rfc/carriers.go` - `CarrierFor` restricts `RFC requirement:` scanning to eligible test carriers and excludes `test/draft/` and `internal/le/` outside `internal/le/interoplab/` (avoiding false positives from fixture comments such as `internal/le/ai/hooks/fixtures.go`)
- [ ] `internal/le/doc/readrecord/ledger.go` - `validDocLedgerKey`, `AppendDocRead`, and `ReadDocLedger` accept only `.md` paths; worktree keys carry a leading `<64-hex-sha256>/` prefix from `CheckoutKey`
- [ ] `internal/le/doc/readrecord/readrecord.go` - `Sections` parses Markdown ATX `#` headings only; `RecordRead` omits `writeSpanRecords` when `wholePage` is true (writing zero bytes for a plain `.txt` file with no `#` headings); `SectionRead` matches `<digest>\t<Heading>` or `lines\t` span coverage
- [ ] `internal/le/hookruntime/docsread.go` - `recordDocReadPath` ignores paths without `.md` suffix; `bashDocRead` fast-paths out when the command lacks `".md"`; `writeDocsRead` and `agentDocsRead` enforce `docindex.CoveringPagesWithCache` required pages
- [ ] `internal/le/hookruntime/lifecycle.go` - `hookSourceRead` calls `recordDocReadPath` on `toolRead`, calls `recordSectionRead` only for `readDocument` and `.md` paths, and sends `.txt` files to `recordSourceRead` (which ignores `.txt`, recording no span markers)
- [ ] `internal/le/hookruntime/antigravity.go` - `translateAntigravityPayload` maps `run_command`, `write_file`, `edit_file`, `read_file`, and `invoke_subagent`; `translateAntigravityRead` works for any UTF-8 text file regardless of extension
- [ ] `internal/le/doc/index/subsystem_readme.go` - `FindSubsystemReadme` and `ParseSubsystemReadme` extract `PrimaryDesignDoc` and `ReadBeforeEditing` (already accepting `standards/` paths and checking disk existence)
- [ ] `internal/le/doc/index/covering_pages.go` - `CoveringPagesWithCache` already puts per-file `// Design: standards/*/short/*.md` headers into `RequiredPages` and keeps `ReadBeforeEditing` out of `RequiredPages`
- [ ] `internal/le/spec/design/documents.go` - `derive` resolves doors, subsystem `README.md`, primary design docs, `// Design:` pages, and `<!-- source: -->` anchors, but derives no governing standards
- [ ] `internal/le/spec/design/check.go` - `contractStem` matches only `standards/rfc/short/*.md` (missing `standards/<publisher>/short/*.md` and `full/*.txt`), `contractProblems` always requires `[<PREFIX>-` even on summaries lacking a `## Compliance Checklist`, and `checkSpec` requires no governing-standard rows when protocol subsystems are declared
- [ ] `internal/le/spec/design/judge.go` - `judgedSections` collects cited `agrees`/`departs` rows and derived `Design decisions` sections via Markdown `readrecord.Find`, and `judgeSpec` blocks both `approve` and `refuse` on unread sections
- [ ] `internal/le/spec/design/antigravity.go` - `loadAntigravityReads` records `wholeDigests` for any file read whole, but discards `lineRuns` after `recordStitchedLineRuns` so partial `.txt` line-range reads cannot be verified
- [ ] `internal/le/spec/design/codex.go` - `codexReads.covered` already verifies arbitrary line ranges against disk for both `cat` and stitched `sed -n` commands, while `doorRead` passes `(0, 0)` (requiring `cat` only)
- [ ] `internal/le/spec/design/carry.go` - `addedRowProblem` permits only added `Design decisions` rows on `derived.Pages`; `renameProblem` resolves sections via Markdown `readrecord.Find` only
- [ ] `internal/le/ai/hooks/fixtures.go` - `hookSourcePackages` declares the bounded source-seal package list checked by `TestHookSourcesCoverNativeProducers`

**Behavior to preserve:**
- Existing door, `## Design decisions`, `## Facts`, subsystem `README.md`, and primary design-doc read gates and check semantics.
- Existing `derivation.Pages`, `derivation.Decisions`, `derivation.Facts`, `DerivedPages`, and `owes-row` semantics for decision-less `docs/architecture/` pages.
- Existing `DesignDigest` hashing (`approval.go`) and `carry` refusal of added non-`Design decisions` rows and all `departs` rows (`carry.go`).
- Zero added overhead on non-protocol specs (tooling, docs, UI with zero derived standards keep byte-identical `documents` text output and zero standard obligations).
- Existing per-file `// Design: standards/*/short/*.md` enforcement in `writeDocsRead` and `agentDocsRead` without expanding `RequiredPages` to transitive RFC closures.
- Hook checks inspect only command, path, and file facts—never prose wording (`ai/META-DECISIONS.md`).

**Behavior to change:**
- `internal/le/rfc/graph` exports `Obsoleters`, cycle-safe transitive `Lineage` (`updates` and `obsoletes` targeting a stem), and fast header-only `LoadLineage`.
- New pure-leaf package `internal/le/standards` derives governing standards from eligible test carriers' `RFC requirement:` tags, normative `standards/` paths in `<subsystem>/README.md`, and `graph.LoadLineage`, and owns the single declaration for requirement prefixes and `standards/` read-ledger path eligibility.
- `internal/le/doc/readrecord` widens `validDocLedgerKey` (preserving `<64-hex>/` worktree prefixes) for `standards/rfc/full/*.txt`, `standards/rfc/drafts/*.txt`, and `standards/<publisher>/full/*.txt`; adds `TextSections` for plain-text RFC/draft headings plus explicit line-range sections; and writes span records in `RecordRead` when a plain-text file is read whole.
- `internal/le/hookruntime` widens `recordDocReadPath`, `bashDocRead`, and `hookSourceRead` to record tracked `standards/` full-text reads in both the per-agent read ledger and section/span markers.
- `internal/le/spec/design` adds `derivation.Standards` (`json:"standards,omitempty"`), widens `contractStem` to `standards/<publisher>/short/*.md`, admits cited `standards/*/full/*.txt` rows, enforces the Floor + Cited-Standard Lineage Closure check in `checkSpec`, verifies derived standard reads before `approve` (while allowing immediate `refuse`) across Claude Code, Antigravity, and Codex, and lists all owed standard reads in `documentsReads`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| RFC dependency graph | `internal/le/rfc/graph/graph.go` (`Load`, `Build`, `Graph.Updaters`, `sources`) | Parses `standards/rfc/full/*.txt` and `standards/rfc/drafts/*.txt` into an in-memory graph of `builds-on`, `updates`, and `obsoletes` edges with zero `internal/le` dependencies | Extends: adds `Obsoleters`, transitive `Lineage`, and header-only `LoadLineage` so design derivation reads live lineage edges in-process even when gitignored `standards/rfc/graph.tsv` is absent |
| RFC requirement test tags and carrier exclusions | `internal/le/rfc/carriers.go` (`CarrierFor`, `skipDirs`), `internal/le/rfc/tags.go` (`goTagRE`, `ciTagRE`) | Scans eligible `*_test.go`, `.ci`, `.et`, and `internal/le/interoplab/` files for `RFC requirement:` tags while excluding non-interoplab `internal/le/`, `test/draft/`, `testdata/`, and `vendor/` | Extends (reuses exact eligibility rules via `internal/le/standards`): derives direct governing RFC stems from tracked files under `## Subsystems changed` without creating an import cycle |
| Subsystem `README.md` index | `internal/le/doc/index/subsystem_readme.go` (`FindSubsystemReadme`, `ParseSubsystemReadme`, `ReadBeforeEditing`) | Extracts and validates `## What to read before editing` paths (including `standards/` paths) for required subsystem roots | Extends (consumer): feeds normative `standards/` paths declared in a subsystem's `README.md` into `standards.DeriveForFiles` for covered subsystems without RFC test tags yet (such as `internal/plugins/provision`, `internal/component/storage`, or a new protocol plugin before its first RFC-tagged test lands) |
| Per-agent read ledger | `internal/le/doc/readrecord/ledger.go` (`AppendDocRead`, `ReadDocLedger`, `validDocLedgerKey`) | Records per-agent reads of tracked `.md` files (with optional `<64-hex>/` worktree prefix) under `tmp/session/.doc-read-<fingerprint>` | Extends: widens `validDocLedgerKey` via `internal/le/standards` to admit `standards/rfc/full/*.txt`, `standards/rfc/drafts/*.txt`, and `standards/<publisher>/full/*.txt` while preserving worktree prefixes and rejecting non-standard `.txt` files and license sidecars |
| Section and whole-file read records | `internal/le/doc/readrecord/readrecord.go` (`Sections`, `RecordRead`, `SectionRead`, `spanCoverage`) | Verifies Markdown section digests and 1-based line-digest spans on Claude Code; skips span writes on `wholePage == true` | Extends: adds `TextSections` for plain-text RFC/draft headings and writes span records on `wholePage == true` when no Markdown headings exist so plain `.txt` reads verify identically |
| Spec design derivation, check, judge, and carry | `internal/le/spec/design/documents.go` (`derive`), `check.go` (`checkSpec`, `contractStem`, `contractProblems`), `judge.go` (`judgedSections`, `judgeSpec`), `antigravity.go` (`loadAntigravityReads`), `codex.go` (`codexReads.covered`), `carry.go` (`renameProblem`) | Derives design pages, validates `standards/rfc/short/*.md` rows when voluntarily cited, and verifies judge reads across Claude Code, Antigravity, and Codex | Extends: adds `derivation.Standards`, widens `contractStem` to all publishers and `full/*.txt`, enforces Floor + Cited-Standard Lineage Closure in `checkSpec`, verifies standard reads before `approve` across all 3 harnesses, and keeps `DesignDigest` and `carry` safety intact |
| Hook runtime and source seal | `internal/le/hookruntime/docsread.go` (`recordDocReadPath`, `bashDocRead`), `lifecycle.go` (`hookSourceRead`), `internal/le/ai/hooks/fixtures.go` (`hookSourcePackages`) | Records `.md` reads on `Read`/`read_file`/plain Bash prints, writes section spans for `.md`, and seals hook source packages | Extends: records `standards/` full-text reads in both ledger and section/span markers, and adds `internal/le/standards` to `hookSourcePackages` and `hookAuthorityPackages` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "A feature registers from `init()` in its own `register.go` and is discovered." | agrees | Governing standards are discovered from existing `RFC requirement:` test tags, `<subsystem>/README.md` entries, and `internal/le/rfc/graph` lineage edges; no hardcoded protocol-to-RFC map or switch is introduced |
| `ai/doors/le-tooling.md` | Boundaries | the door covering `internal/le/*` | "The package sits at the path its command name predicts" | agrees | No new CLI verb is added; `internal/le/standards` is a non-command helper leaf package (like `internal/le/rfc/graph` and `internal/le/doc/readrecord`) with no `register.go`, while changes to `./le spec design` and `./le ai hooks` stay in their existing command packages |
| `docs/contributing/spec-workflow.md` | The two sections a design owes | a page this spec modifies | "A requirement of a contract summary under `standards/rfc/short/` is cited the same way, quoting its checklist line from the id on." | agrees | Preserves requirement-ID citation on `Compliance Checklist` rows across `standards/rfc/short/` and widens the same contract-summary recognition to `standards/<publisher>/short/` plus explicit numbered-section or line-range citations on `standards/*/full/*.txt` |
| `docs/contributing/spec-workflow.md` | The judge | a page this spec modifies | "Under each harness, the action refuses while the door or section of any `agrees` or `departs` row, or the `## Design decisions` section of a derived page with a decision row, is unread" | agrees | Extends judge read verification uniformly across Claude Code, Antigravity, and Codex to cover cited `full/*.txt` sections and derived `updates`/`obsoletes` standards before `approve`, while keeping immediate `refuse` unblocked |
| `docs/contributing/spec-workflow.md` | Design decisions | a page this spec modifies | "A change to an approved design that only writes in a choice Thomas himself made" | agrees | Preserves `DesignDigest` and `carry.go` rules unchanged: added governing-standard rows and any `departs` rows are never carried over without Thomas's approval, while `renameProblem` uses the shared plain-text section resolver for cited `.txt` standards |
| `docs/contributing/navigating-the-code.md` | Which index answers which question | a page this spec modifies | "The three indexes are DERIVED, and git tracks none of them." | agrees | Derivation reads live sources in-process (`internal/le/rfc/graph.LoadLineage`, tracked subsystem test files, and `ParseSubsystemReadme`) rather than depending on gitignored `standards/rfc/graph.tsv` or `standards/rfc/requirements/` existing on disk |
| `docs/contributing/rfc-conformance-gates.md` | The dependency graph | `// Design:` of `internal/le/rfc/graph/graph.go` | "`./le rfc check` parses the texts itself on every run (`graph.Load`), so no check reads a stale copy." | agrees | Design derivation follows the exact same invariant by calling `graph.LoadLineage` in-process from `standards/rfc/full/` and `standards/rfc/drafts/` |
| `docs/contributing/running-commands.md` | Design decisions | `// Design:` of `internal/le/hookruntime/*` | "keeps its temp dirs in one directory on the drive that holds the per-user cache: `<cache home>/zt`" | agrees | Read ledger and section markers remain under `tmp/session/` beside existing hook markers; `GOTMPDIR` and `<cache home>/zt` are untouched |
| `docs/contributing/running-commands.md` | Design decisions | `// Design:` of `internal/le/hookruntime/*` | "The age floor below which the store trim and `./le scratch clean` never remove a build cache entry, whatever the budget, is 90 minutes." | agrees | Tooling-only spec; touches no cache cleaner or build-cache age floor |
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
- `./le spec design documents`, `./le spec design check`, `./le spec design judge`, and `./le spec design carry` invoked by spec authors, `ze-design-judge`, `./le spec claim`, and `./le commit create`.
- `PostToolUse` (`Read`/`read_file` -> `mark-source-read`) and `PreToolUse` (`Bash`/`run_command` -> `pretool-bash`) hook invocations through `./le ai hooks`.

### Transformation Path
1. **Lineage load:** `internal/le/rfc/graph.LoadLineage(root)` reads only the front-matter header lines of `standards/rfc/full/*.txt` and `standards/rfc/drafts/*.txt` into a `*graph.Graph` holding every in-corpus `updates` and `obsoletes` edge (no lock, no disk writes, works when gitignored `standards/rfc/graph.tsv` is absent).
2. **Governing-standard derivation:** `internal/le/standards.DeriveForFiles` scans eligible test/carrier files under each declared subsystem directory (enforcing `CarrierFor` exclusions so non-interoplab `internal/le/`, `test/draft/`, `testdata/`, and `vendor/` never produce false hits), merges normative `standards/` paths from each enclosing `<subsystem>/README.md` (`ReadBeforeEditing`, excluding `standards/rfc/declined/` and `standards/reference/`), resolves each stem to its optional `Summary` (`standards/*/short/<stem>.md`) and `FullText` (`standards/rfc/full/<stem>.txt`, `standards/rfc/drafts/<stem>.txt`, or `standards/<publisher>/full/<stem>.txt`), and traverses reverse `updates` and `obsoletes` edges transitively with a cycle-safe visited set.
3. **Read recording:** On Claude Code and Antigravity, `hookSourceRead` records reads of tracked `.md` files and tracked `standards/` full-text files via `recordDocReadPath` (per-agent `.doc-read-<fingerprint>` ledger) and `recordSectionRead` (digest-pinned section and line-span markers under `tmp/session/`). `bashDocRead` widens its pre-filter to include `"standards/"` and CWDs under `/standards` while delegating strict path allowlisting to `standards.ValidLedgerPath`.
4. **Spec check (Floor + Cited-Standard Lineage Closure):** `checkSpec` widens `contractStem` to `standards/<publisher>/short/<stem>.md`, admits cited `standards/*/full/*.txt` and `standards/rfc/drafts/*.txt` rows via `readrecord.TextSections` / line-range lookup (preserving `contractProblems`'s refusal of `silent` on every contract row), enforces the Floor (at least one governing-standard `agrees`/`departs` row when `len(derived.Standards) > 0` and the spec's `Scope` includes `protocol`, `config`, or `plugin`, or is empty; `cli`/`tooling`/`docs`-only specs owe no standard or `silent` row while `documents` still surfaces `derived.Standards` for review), and enforces Cited-Standard Lineage Closure (every `obsoletes` successor of a cited standard must carry an `agrees`/`departs` row in `## Design documents`).
5. **Independent judge verification (3 harnesses):** `documentsReads` and `judgeSpec` require the judge (before `approve`) to read every cited standard section and every `updates`/`obsoletes` standard of a cited standard (`Compliance Checklist` when a summary exists, or the front-matter/relevant full-text range when no summary exists), verified via `readrecord.SectionRead` (Claude Code), retained transcript line maps + `wholeDigests` (Antigravity), and `codexReads.covered` (Codex). A `refuse` verdict remains unblocked by unread derived-but-uncited standards so a judge can refuse immediately upon spotting a contradiction or an RFC-settled item in `### Choices for Thomas`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `internal/le/spec/design` ↔ `internal/le/standards` ↔ `internal/le/rfc/graph` | In-process Go calls; pure leaf packages with zero cycle back into `internal/le/spec` or `internal/le/rfc` | No |
| `internal/le/hookruntime` ↔ `internal/le/doc/readrecord` | Append-only per-agent ledger and digest-pinned section/span markers under `tmp/session/` | No |
| Claude Code / Antigravity / Codex ↔ `./le spec design judge` | Per-harness read-proof stores (hook markers on Claude Code, `transcript_full.jsonl` on Antigravity, `rollout-*.jsonl` on Codex) | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/le/spec/design/`, `internal/le/doc/readrecord/`, `internal/le/hookruntime/`, `internal/le/ai/hooks/`, and `docs/contributing/spec-workflow.md` for `json:"`, `spanPrefix`, `SectionMarker`, `DocLedgerPath`, `documentsAnswer`, and `derivation`; positive controls `internal/le/spec/design/documents.go` (`derivation`, `owedPage`), `internal/le/spec/design/judge.go` (`documentsAnswer`, `judgedRead`), and `internal/le/doc/readrecord/readrecord.go` (`RecordRead`, `SectionRead`). No product network wire format or daemon RPC changes. The two internal tooling formats touched are the `./le spec design documents | json` answer (additive `standards` field) and the untracked per-agent `tmp/session/` doc-read ledger / section-marker files.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `./le spec design documents` JSON output | writer | `internal/le/spec/design/documents.go` (`derivation`, `owedStandard`) and `judge.go` (`documentsAnswer`) | Verified JSON struct tags in `documents.go` and `judge.go` | Preserve all existing fields (`spec`, `pages`, `decisions`, `facts`, `table`, `reads`); add optional `standards` (`omitempty`) so non-protocol outputs are byte-identical |
| `./le spec design documents` JSON output | reader | `internal/le/spec/design/*_test.go` (`documents_subsystems_test.go`, `documents_reads_test.go`, `documents_test.go`) and human/agent CLI consumers | Verified test unmarshaling of `pages`, `decisions`, and `reads` | Preserve existing consumers unchanged; add new tests asserting `standards` and owed standard `reads` |
| Per-agent section read marker (`tmp/session/.section-read-*`) | writer | `internal/le/doc/readrecord/readrecord.go` (`RecordRead`), called by `internal/le/hookruntime/sectionread.go` (`recordSectionRead`) | Verified line formats (`<sha256>\t<Heading>` and `lines\t<start>\t<digests>`) in `readrecord.go` | Preserve existing `lines\t` format; emit `writeSpanRecords` when `wholePage == true` and no Markdown headings exist |
| Per-agent section read marker (`tmp/session/.section-read-*`) | reader | `internal/le/doc/readrecord/readrecord.go` (`SectionRead`), called by `internal/le/spec/design/judge.go` (`sectionRead`) and `internal/le/hookruntime/sectionread.go` (`unreadSections`) | Verified scanner loop and `spanCoverage` in `readrecord.go` (`SectionRead`) | Preserve reader unchanged; existing `spanCoverage` verifies the emitted plain-text line spans directly |
| Per-agent doc-read ledger (`tmp/session/.doc-read-*`) | writer / reader | `internal/le/doc/readrecord/ledger.go` (`AppendDocRead`, `ReadDocLedger`, `validDocLedgerKey`) | Verified line-per-path format and `<64-hex>/` worktree prefix from `CheckoutKey` | Preserve existing `.md` entries; widen `validDocLedgerKey` to admit tracked `standards/` full-text paths with optional `<64-hex>/` worktree prefix |

### Integration Points
- `internal/le/rfc/graph/graph.go` - add `Obsoleters(stem)`, transitive `Lineage(stem)`, and fast header-only `LoadLineage(tree)`
- `internal/le/standards/` - new cycle-free leaf package owning `RequirementPrefix`, `ValidLedgerPath`, `ContractStem`, `FullTextStem`, `ResolvePaths`, and `DeriveForFiles`
- `internal/le/doc/readrecord/ledger.go` - call `standards.ValidLedgerPath` after stripping an optional `<64-hex>/` worktree prefix
- `internal/le/doc/readrecord/readrecord.go` - add `TextSections`, `LineRangeSection`, and whole-file plain-text `writeSpanRecords` in `RecordRead`
- `internal/le/hookruntime/docsread.go` and `lifecycle.go` - widen `recordDocReadPath`, `bashDocRead`, and `hookSourceRead` for tracked `standards/` full-text files
- `internal/le/spec/design/documents.go`, `check.go`, `judge.go`, `antigravity.go`, `codex.go`, `carry.go` - derive standards, widen `contractStem`, enforce Floor + Cited-Standard Lineage Closure, verify judge reads across all 3 harnesses, and reuse `.txt` section parsing in `carry.renameProblem`
- `internal/le/ai/hooks/fixtures.go`, `hook_source_authority_regression_test.go`, `parity_test.go` - include `internal/le/standards` in `hookSourcePackages` / `hookAuthorityPackages` and reseal `hookSourcesDigest`

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Spec derivation and hooks call `internal/le/standards` and `internal/le/rfc/graph.LoadLineage` in-process, never parsing rendered `standards/rfc/graph.tsv` or `ai/CODE-TO-DOCS.md` |
| No unintended coupling (components stay isolated) | Yes | `internal/le/standards` imports only stdlib, `internal/core/textbuf`, and `internal/le/rfc/graph`; `internal/le/spec/design` still never imports `internal/le/rfc`, avoiding the `spec/roadmap` test cycle; no product package imports `internal/le` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `internal/le/rfc/graph`, `ParseSubsystemReadme.ReadBeforeEditing`, `readrecord.Section`/`spanCoverage`, and `spec/design` check/judge/advice machinery; eliminates the duplicated `requirementPrefix` copy in `check.go` |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Developer tooling and spec gates, no packet/wire hot path |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them | Yes | No new command verbs or per-feature fields; existing `./le spec design` and `./le ai hooks` registrations carry the widened checks |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name | Yes | Searched `internal/le/spec/design/`, `internal/le/doc/readrecord/`, `internal/le/hookruntime/`, and `internal/le/ai/hooks/`; governing standards derive from test tags, subsystem READMEs, and RFC headers, with zero hardcoded protocol-to-RFC maps; the only list updated is the hook source-seal package list (`hookSourcePackages` / `hookAuthorityPackages`), which is checked by `TestHookSourcesCoverNativeProducers` |

## Design

### 1. Cycle-Free Governing-Standard Derivation (`internal/le/rfc/graph` + `internal/le/standards`)

- **`internal/le/rfc/graph` additions:**
  - `(*Graph).Obsoleters(stem string) []string`: returns `g.sources(KindObsoletes, stem)` (sorted corpus stems whose header obsoletes `stem`).
  - `(*Graph).Lineage(stem string) []Edge`: performs a cycle-safe breadth-first traversal of reverse `KindUpdates` and `KindObsoletes` edges targeting `stem` (bounded by a visited set over corpus nodes), returning every transitive updater and obsoleter edge in deterministic sorted order.
  - `LoadLineage(tree string) (*Graph, error)`: reads only the first `frontMatterLinesMax` lines of each `*.txt` under `standards/rfc/full/` and `standards/rfc/drafts/` (parsing only `Updates:` and `Obsoletes:` headers and front-matter lineage sentences, skipping `referenceSection`, `citations`, and Tarjan `collapse`), producing a `*Graph` with identical `KindUpdates` and `KindObsoletes` edges at a fraction of `Load`'s I/O and CPU cost.
- **`internal/le/standards` leaf package (imports only stdlib, `internal/core/textbuf`, `internal/le/rfc/graph`):**
  - `RequirementPrefix(stem string) string`: single declaration (`strings.ToUpper(stem)`), imported by both `internal/le/rfc` (`Prefix`) and `internal/le/spec/design` (`check.go`), removing the duplicated copy.
  - `ValidLedgerPath(rel string) bool`: returns true for clean checkout-relative `.md` paths OR tracked normative full-text paths: `standards/rfc/full/*.txt`, `standards/rfc/drafts/*.txt`, and `standards/<publisher>/full/*.txt` (where `<publisher>` is a single path segment other than `rfc` and `reference`, rejecting `.xml` drafts, license sidecars such as `*.COPYING` / `*.GPL-*`, `standards/rfc/declined/`, `standards/reference/`, and `.txt` files outside `standards/`).
  - `ContractStem(document string) (publisher, stem string, ok bool)`: matches `standards/<publisher>/short/<stem>.md` for any `<publisher>` except `reference` (excluding `standards/rfc/declined/`), replacing the `standards/rfc/short/`-only `contractStem` in `check.go`.
  - `FullTextStem(document string) (publisher, stem string, ok bool)`: matches `standards/rfc/full/<stem>.txt`, `standards/rfc/drafts/<stem>.txt`, and `standards/<publisher>/full/<stem>.txt` (same exclusions).
  - `ResolvePaths(root, publisher, stem string) (summaryPath, fullTextPath string)`: checks existing files on disk (`standards/rfc/short/<stem>.md` or `standards/<publisher>/short/<stem>.md`, and `standards/rfc/full/<stem>.txt` -> `standards/rfc/drafts/<stem>.txt` or `standards/<publisher>/full/<stem>.txt`). Missing summaries (30 corpus updaters) return `summaryPath == ""` with non-empty `fullTextPath`; missing full texts (8 of 13 non-IETF publishers) return `fullTextPath == ""` with non-empty `summaryPath`. Neither case fails or silently drops the standard.
  - `DeriveForFiles(root string, files []string, readmePaths []string, g *graph.Graph) ([]GoverningStandard, error)`:
    1. Scans only eligible carrier files in `files`: `*_test.go`, `.ci`, `.et`, and `internal/le/interoplab/*.go`, explicitly skipping non-interoplab `internal/le/`, `test/draft/`, `testdata/`, and `vendor/` (matching `internal/le/rfc/carriers.go:CarrierFor`). Extracts `// RFC requirement: <RID>` and `# RFC requirement: <RID>` (skipping `.ci` `terminator=` blocks) and maps each RID to its known stem.
    2. Adds every normative `standards/` path from `readmePaths` (collected from enclosing `<subsystem>/README.md` `ReadBeforeEditing`), ignoring `standards/rfc/declined/` and `standards/reference/`.
    3. For every collected RFC/draft stem, expands `g.Lineage(stem)` to include every transitive `updates` and `obsoletes` corpus document with its `Relation` (`"direct"`, `"updates"`, or `"obsoletes"`) and provenance (`DerivedFrom`).

### 2. Per-Agent Read Ledger and Plain-Text Standard Sections (`internal/le/doc/readrecord` + `internal/le/hookruntime`)

- **Worktree-safe ledger keys (`internal/le/doc/readrecord/ledger.go`):**
  - `validDocLedgerKey` strips an optional leading `<64-lowercase-hex>/` worktree prefix (produced by `CheckoutKey`) before delegating the relative path to `standards.ValidLedgerPath`. Both root-checkout keys (`standards/rfc/full/rfc7606.txt`) and worktree keys (`<sha256>/standards/rfc/full/rfc7606.txt`) pass identically; non-standard `.txt` files and traversal paths remain rejected.
- **Plain-text standard sections and whole-file records (`internal/le/doc/readrecord/readrecord.go`):**
  - `TextSections(text string) []Section`: parses numbered column-0 RFC/draft section headings (numeric `N.`, `N.M.`, `Appendix A.`, skipping indented TOC dot-leader lines and page headers/footers) into standard `readrecord.Section` values carrying 1-based `Start`, `End`, `Through`, `Heading`, and `Text`.
  - `LineRangeSection(text string, start, through int) (Section, bool)` and `WholeSection(text string) Section`: handles unnumbered publisher full texts (such as `standards/onie/full/onie-nos-interface.txt`) and explicit `lines S-E` citations.
  - `RecordRead`: when `wholePage` is true (`start == 1 && reachesEnd`) and `len(complete) == 0`, calls `writeSpanRecords` directly so every line digest of the plain-text file is recorded in the existing `lines\t` format. Existing `SectionRead(marker, section)` then verifies any section read on that file with zero signature or format change.
- **Hook runtime (`internal/le/hookruntime/docsread.go`, `lifecycle.go`):**
  - `recordDocReadPath`: replace `strings.HasSuffix(rel, ".md")` with `standards.ValidLedgerPath(rel)`.
  - `bashDocRead`: widen the fast-path guard to admit commands containing `".md"` or `"standards/"` or whose `ctx.payload.Cwd` lies under `/standards`; `recordDocReadPath` remains the sole path allowlist, so non-standard `.txt` files are never credited.
  - `hookSourceRead` (`lifecycle.go`): invoke `recordSectionRead(ctx)` whenever `standards.ValidLedgerPath(rel)` is true (not only `strings.HasSuffix(..., ".md")`), so Claude Code writes digest-pinned span records when reading `standards/*/full/*.txt` and `standards/rfc/drafts/*.txt`.
  - Code-edit / subagent hooks (`writeDocsRead`, `agentDocsRead`): keep `cov.RequiredPages` unchanged (per-file `// Design: standards/*/short/*.md` remains enforced on 68+ files; transitive 50-RFC closures are never forced into every small code edit or subagent brief).

### 3. Spec Derivation, Check, and 3-Harness Judge (`internal/le/spec/design/`)

- **Derivation (`documents.go`):**
  - `derivation` gains `Standards []owedStandard` (`json:"standards,omitempty"`), where `owedStandard` carries `Stem`, `Summary` (`omitempty`), `FullText` (`omitempty`), `Relation` (`"direct"`, `"updates"`, `"obsoletes"`), and `DerivedFrom`.
  - `derive` passes the spec's resolved subsystem source files and enclosing subsystem `README.md` `ReadBeforeEditing` paths plus `graph.LoadLineage(root)` into `standards.DeriveForFiles`.
  - `derivation.Text()` prints a governing-standards summary block only when `len(d.Standards) > 0`; non-protocol specs produce byte-identical output.
- **Check (`check.go`):**
  - Replace `contractStem` with `standards.ContractStem` (covers all publishers under `standards/<publisher>/short/*.md` except `reference` and `declined`).
  - Guard the `[<PREFIX>-` opening check in `contractProblems`: require `[<PREFIX>-` when `row.section == "Compliance Checklist"` or when the summary carries a `## Compliance Checklist` heading (avoiding false refusals on the 7 publisher summaries that carry prose sections without checklist rows yet).
  - Support `## Design documents` rows citing `standards/*/full/*.txt` and `standards/rfc/drafts/*.txt`: resolve sections through `readrecord.TextSections` (or `lines S-E` / `Whole` for unnumbered texts), require verbatim quote matching, and refuse `silent`.
  - **Floor + Cited-Standard Lineage Closure (`missingStandards` in `checkSpec`):**
    1. **Floor:** When `len(derived.Standards) > 0` and the spec's `Scope` includes `protocol`, `config`, or `plugin` (or is omitted), `## Design documents` must contain at least one `agrees` or `departs` row citing a derived governing standard (either its `Summary` or `FullText`). Strictly `cli`/`tooling`/`docs`-only specs in a protocol directory (for example, renaming a CLI show-column or metric inside `bgp/reactor`) owe no standard row and no `silent` row (preserving `"A silent row is accepted and never needed"` and `contractProblems`'s refusal of `silent` on all contract rows), while `./le spec design documents` still prints `derived.Standards` so `ze-design-judge` catches any mis-labeled protocol change.
    2. **Cited-Standard Lineage Closure:** For every standard `X` cited (`agrees` or `departs`) in `## Design documents`, every `obsoletes` successor of `X` in `graph` MUST also have an `agrees` or `departs` row in `## Design documents` (refusing any spec that cites an obsoleted RFC while ignoring its replacement). Every `updates` standard of `X` in `graph` is added automatically to the judge's owed-reads list before `approve` (so `ze-design-judge` always reads RFC 7606 / RFC 8654 whenever a spec cites RFC 4271).
- **Judge across all 3 harnesses (`judge.go`, `antigravity.go`, `codex.go`):**
  - `judgedSections` adds: (a) every cited standard row (`short/*.md` section via Markdown `Sections`, or `full/*.txt` section via `TextSections` / line range) and (b) every `updates` and `obsoletes` standard of a cited standard (its `Compliance Checklist` when its summary exists, or its front-matter/abstract + section list when only `.txt` exists). Consistent with `docs/contributing/spec-workflow.md`, `silent` rows still owe no read.
  - **`approve` vs `refuse` gating:** Unread derived-but-uncited updater standards block `verdict == judgeApprove` only; `verdict == judgeRefuse` remains permitted immediately so a judge that finds a contradiction or an RFC-settled row in `### Choices for Thomas` can refuse without reading every remaining updater.
  - **Claude Code:** uses `readrecord.SectionRead` (backed by the fixed `writeSpanRecords` on whole-file plain-text reads and partial `Read` spans).
  - **Antigravity (`antigravity.go`):** retains verified line content per checkout-relative file (`lines map[string]map[int]string`, populated from `lineRuns` and complete lines of `parsePartialRead`) and checks exact line-range matches against disk for `.txt` sections alongside existing `wholeDigests` and Markdown `sections`.
  - **Codex (`codex.go`):** reuses existing Markdown-agnostic `codexReads.covered(page, section.Start, section.Through)` for `.txt` sections, and checks whole-file reads via `covered(path, 1, totalLines)` so both `cat` and stitched `sed -n` ranges count on large summaries.
  - `documentsReads` prints every owed standard read with exact per-harness read arguments (`offset`/`limit`, `StartLine`/`EndLine`, or `sed -n`) before the judge runs.
- **Carry (`carry.go`):**
  - `DesignDigest` stays unchanged. `addedRowProblem` keeps refusing added governing-standard rows (so standard-row additions always go through owner review and never silently carry over). `renameProblem` resolves `.txt` sections via `readrecord.TextSections` / `LineRangeSection` alongside Markdown `readrecord.Find`.

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `spec-docs-read-before-authoring.md` lands `internal/le/doc/readrecord/ledger.go`, `internal/le/doc/index/subsystem_readme.go`, and `internal/le/hookruntime/docsread.go` before implementation begins | Working tree on 2026-12-13 (`Depends: spec-docs-read-before-authoring.md`) | Implementation would collide with in-flight files | Closed in commit `8aa893623d` | confirmed |
| A-2 | `graph.LoadLineage` reading only the first `frontMatterLinesMax` (200) lines of 343 corpus texts completes fast enough (<50 ms) for interactive `./le spec design documents` and `check` runs | `internal/le/rfc/graph/parse.go` `frontMatterLinesMax` and `graph.Load` | Cache or lazily load only when a spec declares at least one direct standard | `TestGraphObsoletersAndTransitiveLineage` passed full `Load` + `LoadLineage` parity over the live corpus in 0.931s total (both loads + full graph build) | confirmed |
| A-3 | `standards/rfc/full/` and `standards/rfc/drafts/` headings follow the column-0 numbered/Appendix conventions already parsed by `internal/le/rfc/inventory.go` | `internal/le/rfc/inventory.go` (`sectionHeadingRE`, `tocLeaderRE`) | Fallback `lines S-E` and `Whole` syntax still lets specs cite any unusual RFC or unnumbered publisher text | `TestReadrecordTextSectionsAndWholePlainTextRead` passed on live `rfc4271.txt` (`4.1`, `Appendix A`), `rfc7606.txt` (`3`), `draft-ietf-idr-bgp-bfd-strict-mode.txt` (`8.1`), and `onie-nos-interface.txt` (`Whole`) | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Forcing whole-file reads of full RFC `.txt` files on every small Go edit blows agent context or encourages `head -n 1` theater | Agents truncating RFC reads on small code fixes | Keep transitive RFC closures out of `writeDocsRead` and `agentDocsRead`; keep `// Design: standards/*/short/*.md` for per-file edits and enforce full standard checks at spec design and judge time |
| R-2 | Core directories (`bgp/reactor` with 51+ tags) trigger massive boilerplate rows in `## Design documents` | Specs adding 50 unrelated rows to pass `check` | Enforce Floor (at least one derived standard) + Cited-Standard Lineage Closure (`obsoletes` row required, `updates` judge-read required) rather than one row per derived tag |
| R-3 | `internal/le/spec/design` accidentally imports `internal/le/rfc`, breaking `internal/le/spec/roadmap` tests with an import cycle | Go build error on `./le test unit pkg path ./internal/le/spec/roadmap/` | Place shared helpers in pure-leaf `internal/le/standards` (importing only stdlib, `internal/core/textbuf`, and `internal/le/rfc/graph`) and verify with `spec/roadmap` unit tests |
| R-4 | Adding `internal/le/standards` as a direct dependency of `hookruntime` fails the hook source-seal population test | `TestHookSourcesCoverNativeProducers` red | Update `hookSourcePackages` (`fixtures.go`), `hookAuthorityPackages` (`hook_source_authority_regression_test.go`), and reseal `hookSourcesDigest` in the same change |
| R-5 | A `PreToolUse` hook on `AskUserQuestion` / `ask_question` blocks strongest-tier model authorization, Rung-1 safety asks, or main-thread questions after subagents read the RFCs | False refusals when main thread asks operational questions on a claimed spec | Defer the question-tool hook (Choice C-1(a)) and enforce via the 3-harness `spec design check` + `ze-design-judge` pipeline |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | False refusals in `hookruntime` block concurrent agent sessions; overly strict `spec design check` blocks non-protocol specs or narrow bug fixes in protocol packages |
| How is it reverted? | Single commit revert of `internal/le` tooling and `docs/contributing/` prose (no daemon, config, or wire changes) |
| Who else touches this path? | `spec-docs-read-before-authoring.md` (prerequisite, currently `in-progress`) and `spec-standards-folder-rfc-move.md` (future publisher-folder integration) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le spec design documents` | → | `specdesign.derive` -> `standards.DeriveForFiles` -> `graph.LoadLineage` | `TestDesignDocumentsDerivesGoverningStandardsAndLineage` |
| `./le spec design check` | → | `specdesign.checkSpec` -> `missingStandards` + `contractProblems` | `TestDesignCheckEnforcesFloorAndObsoleterClosure` |
| `./le spec design judge` (Claude / Antigravity / Codex) | → | `specdesign.judgeSpec` -> `judgedSections` -> `readrecord.SectionRead` / `antigravityReads.rangeRead` / `codexReads.covered` | `TestDesignJudgeVerifiesStandardReadsAcrossHarnesses` |
| `./le ai hooks mark-source-read` and `pretool-bash` | → | `hookruntime.hookSourceRead` / `bashDocRead` -> `readrecord.AppendDocRead` + `readrecord.RecordRead` | `TestHookRecordsStandardsFullTextLedgerAndSpans` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A spec declaring a protocol or external-contract subsystem under `## Subsystems changed` (with `RFC requirement:` test tags and/or `standards/` links in `<subsystem>/README.md`), including when gitignored `standards/rfc/graph.tsv` is absent | `./le spec design documents` outputs every derived governing standard (with `stem`, optional `summary`, optional `full-text`, `relation`, and `derived-from`) including transitive `updates` and `obsoletes` corpus documents from `graph.LoadLineage`, while excluding `standards/rfc/declined/`, `standards/reference/`, and non-interoplab `internal/le/` fixture tags | Standards outside the declared directories and their `updates`/`obsoletes` lineage are omitted so reading stays bounded to the change; non-protocol specs emit no `standards` block |
| AC-2 | A spec whose declared subsystems derive one or more governing standards, evaluated by `./le spec design check` | `checkSpec` refuses when `Scope` includes `protocol`, `config`, or `plugin` (or is omitted) and `## Design documents` contains no `agrees`/`departs` governing-standard row; refuses when any cited standard's `obsoletes` successor lacks an `agrees`/`departs` row; refuses `silent` on every contract row (`short/*.md` and `full/*.txt`); and accepts valid `standards/<publisher>/short/*.md` and `standards/*/full/*.txt` / `drafts/*.txt` citations | Uncited sibling RFCs in a multi-RFC package (such as the 50 other RFCs in `bgp/reactor`) and strictly `cli`/`tooling`/`docs`-only specs with no protocol change remain permitted without boilerplate or `silent` rows once the Floor and cited-standard lineage closure hold |
| AC-3 | An independent `ze-design-judge` agent submitting `approve` or `refuse` via `./le spec design judge` on Claude Code, Antigravity, or Codex | `approve` is refused (naming exact per-harness read ranges) until the judge has read every cited standard section (`.md` or `.txt`) and every `updates`/`obsoletes` standard of a cited standard; `approve` succeeds once read; `refuse` succeeds without reading derived-but-uncited updater standards | Immediate `refuse` without reading remaining derived-but-uncited updaters remains permitted so a judge can reject an obvious contradiction or RFC-settled Choice for Thomas immediately |
| AC-4 | An agent reading a tracked file under `standards/rfc/full/*.txt`, `standards/rfc/drafts/*.txt`, or `standards/<publisher>/full/*.txt` via `Read`, `read_file`, or plain Bash print (`cat`, `head`, `tail`, `sed -n`), in either the root checkout or a linked worktree | `recordDocReadPath` / `bashDocRead` records the clean checkout-relative (or `<64-hex>/`-prefixed worktree) path in `.doc-read-<fingerprint>`, and `hookSourceRead` records digest-pinned span markers via `readrecord.RecordRead` (including whole-file plain-text reads) so `SectionRead` verifies any section read | Non-standard `.txt` files outside `standards/`, `.xml` drafts, license sidecars (`*.COPYING`, `*.GPL-*`), and files under `standards/rfc/declined/` or `standards/reference/` remain unrecorded |
| AC-5 | Existing `writeDocsRead`, `agentDocsRead`, `DesignDigest`, `carry`, and non-protocol spec workflows | Non-protocol specs produce identical `documents` text and pass `check`/`judge` with zero standard obligations; `writeDocsRead`/`agentDocsRead` do not expand `RequiredPages` to transitive RFC closures; `carry` still refuses added standard rows and `departs` rows while supporting `.txt` quote renames | Existing per-file `// Design: standards/*/short/*.md` requirements remain enforced on code edits and subagent briefs |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestGraphObsoletersAndTransitiveLineage` (`internal/le/rfc/graph`) | `Obsoleters`, cycle-safe multi-hop `Lineage`, and parity between `LoadLineage` and `Load` for `updates`/`obsoletes` edges | PASS (0.931s) |
| `TestStandardsDeriveForFilesAndExclusions` (`internal/le/standards`) | Direct tag extraction, `README.md` standard merging, `updates`/`obsoletes` closure, missing-summary updaters, missing-fulltext publishers, and exclusion of `declined/`, `reference/`, and `internal/le/` fixtures | PASS (1.066s) |
| `TestStandardsValidLedgerPathAndWorktreeKey` (`internal/le/doc/readrecord`) | Accepting `.md` and tracked `standards/` `.txt` paths with and without `<64-hex>/` worktree prefix; rejecting arbitrary `.txt`, `.xml`, and license sidecars | PASS (1.248s) |
| `TestReadrecordTextSectionsAndWholePlainTextRead` (`internal/le/doc/readrecord`) | Parsing numbered RFC/draft sections (skipping TOC dot-leaders), `LineRangeSection`, and verifying `SectionRead` after `RecordRead`/`RecordTextRead` on both whole and partial `.txt` reads | PASS (1.248s, incl. `RecordTextRead` `#`-line regression) |
| `TestHookRecordsStandardsFullTextLedgerAndSpans` (`internal/le/hookruntime`) | `hookSourceRead` (`Read` + Antigravity `read_file`) and `bashDocRead` (root and CWD inside `standards/`) writing ledger and span markers without crediting non-standard `.txt` files | PASS (1.609s, incl. `RecordTextRead` `#`-line regression) |
| `TestDesignDocumentsDerivesGoverningStandardsAndLineage` (`internal/le/spec/design`) | `derive` and `documentsReads` outputting `Standards` and per-harness read advice even when `standards/rfc/graph.tsv` is absent; byte-identical output on non-protocol fixtures | PASS |
| `TestDesignCheckEnforcesFloorAndObsoleterClosure` (`internal/le/spec/design`) | Floor refusal for `protocol`/`config`/`plugin`/omitted scopes, `cli`/`tooling`/`docs`-only scope exemption, refusal of `silent` on all contract rows, `obsoletes` successor refusal, publisher `short/*.md` support (with and without `Compliance Checklist`), and `full/*.txt` row validation | PASS (3.236s) |
| `TestDesignJudgeVerifiesStandardReadsAcrossHarnesses` (`internal/le/spec/design`) | Claude Code, Antigravity (partial `.txt` line ranges + whole files), and Codex (`cat` + stitched `sed -n`) refusing `approve` until cited sections and updaters are read while allowing immediate `refuse` | PASS |
| `TestDesignCarryRejectsAddedStandardAndAllowsTxtRename` (`internal/le/spec/design`) | `carry` refusing added standard rows and `departs` rows while recognizing renamed quotes in cited `.txt` sections | PASS |
| `TestHookSourcesCoverNativeProducers` (`internal/le/ai/hooks`) | Hook source seal covers `internal/le/standards` cleanly with zero drift | PASS (`hookSourcesDigest` resealed in `internal/le/ai/hooks/fixtures.go`; `TestEveryStoredDigestMatchesTheTreeItRatchets` PASS 1.875s; scoped Go lint 0 issues) |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `graph.Lineage` cycle traversal | `0..len(nodes)` hops | full acyclic chain + 2-node mutual cycle terminates | N/A | infinite loop prevented by visited set |
| `LineRangeSection` 1-based line bounds | `1..totalLines` | `1..totalLines` | `0` or negative rejected | `> totalLines` or `start > through` rejected |
| Worktree key prefix length (`validDocLedgerKey`) | 64 lowercase hex chars + `/` | 64 hex chars + `/standards/rfc/full/rfc7606.txt` | 63 hex chars rejected | 65 hex chars or uppercase hex rejected |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| N-A (tooling CLI and hook unit/fixture tests) | `internal/le/spec/design/*_test.go`, `internal/le/hookruntime/*_test.go`, `internal/le/ai/hooks/*_test.go` | Exercises `./le spec design` and `./le ai hooks` natively in-process | PASS (all scoped tests and lint green) |

## Subsystems changed

- `internal/le/rfc/graph` - add `Obsoleters`, cycle-safe transitive `Lineage`, and fast header-only `LoadLineage`
- `internal/le/standards` - new cycle-free leaf package owning `RequirementPrefix`, `ValidLedgerPath`, `ContractStem`, `FullTextStem`, `ResolvePaths`, and `DeriveForFiles`
- `internal/le/doc/readrecord` - widen `validDocLedgerKey` for worktree-prefixed `standards/` full texts, add `TextSections` and `LineRangeSection`, and write span records on whole-file plain-text `RecordRead`
- `internal/le/hookruntime` - widen `recordDocReadPath`, `bashDocRead`, and `hookSourceRead` to record tracked `standards/` full-text reads in both the read ledger and section/span markers
- `internal/le/spec/design` - add `derivation.Standards`, widen `contractStem`, support `full/*.txt` rows, enforce Floor + Cited-Standard Lineage Closure in `checkSpec`, extend 3-harness judge verification, and update `carry.renameProblem`
- `internal/le/ai/hooks` - add `internal/le/standards` to `hookSourcePackages` and `hookAuthorityPackages` and reseal `hookSourcesDigest`
- `docs/contributing` - document governing-standard derivation, check rules, and judge read verification in `spec-workflow.md`, `navigating-the-code.md`, and `rfc-conformance-gates.md`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | Developer tooling under `internal/le`, no daemon YANG schema |
| YANG validation constraints | N-A | No YANG leaves |
| YANG custom validators | N-A | No YANG leaves |
| CLI commands/flags | No | Extends existing `./le spec design` and `./le ai hooks` actions with no new CLI verb or keyword |
| CLI grammar (keyword before value) | N-A | No new CLI grammar keywords |
| Editor autocomplete | N-A | No daemon config/CLI leaves |
| Functional test for new RPC/API | N-A | No daemon RPC/API |
| Pipe completeness | N-A | Existing `./le spec design` renderers already route through shared command rendering |
| Env var registration | N-A | No new env vars |
| Doctor check for runtime dependencies | N-A | No daemon runtime dependencies |
| Doctor code per problem class | N-A | Developer tooling refusals only |
| Prometheus counters/metrics | N-A | Developer tooling only |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not a BGP family |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|----------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | N-A | Developer tooling only |
| 2 | Config syntax changed? | N-A | No config syntax changes |
| 3 | CLI command added/changed? | N-A | No `ze` CLI changes |
| 4 | API/RPC added/changed? | N-A | No daemon API/RPC changes |
| 5 | Plugin added/changed? | N-A | No plugin changes |
| 6 | Has a user guide page? | N-A | Developer tooling only |
| 7 | Wire format changed? | N-A | No network wire format changes |
| 8 | Plugin SDK/protocol changed? | N-A | No plugin SDK changes |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | Enforces reading RFCs at design time; changes no protocol code |
| 10 | Test infrastructure changed? | N-A | No `.ci` functional runner changes |
| 11 | Affects daemon comparison? | N-A | Internal tooling only |
| 12 | Internal architecture changed? | Yes | `docs/contributing/spec-workflow.md`, `docs/contributing/navigating-the-code.md`, `docs/contributing/rfc-conformance-gates.md` |
| 13 | Route metadata keys added/changed? | N-A | No route metadata |
| 14 | Prometheus counters added/changed? | N-A | No metrics |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | N-A | No product registrations |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/contributing/spec-workflow.md` (`documents.go`, `check.go`, `judge.go`, `antigravity.go`, `codex.go`, `carry.go`, `readrecord.go`), `docs/contributing/navigating-the-code.md` (`fixtures.go`, `hook_source_authority_regression_test.go`), `docs/contributing/rfc-conformance-gates.md` (`graph.go`); `docs/architecture/core-design.md`, `docs/contributing/committing.md`, `docs/contributing/running-commands.md`, and `docs/contributing/ze-go-style.md` are unaffected |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Update `./le spec design documents` and judge read examples in `docs/contributing/spec-workflow.md` |

## Design presentation

### What changes

When an agent designs a spec for any protocol or external-contract subsystem, `./le spec design documents` automatically discovers the subsystem's governing standards from existing `RFC requirement:` test tags and its local `<subsystem>/README.md`, then expands every updating and obsoleting RFC from the corpus headers (`internal/le/rfc/graph.LoadLineage`). `./le spec design check` refuses a protocol spec that ignores its governing standards or cites an obsoleted RFC without its replacement, and `./le spec design judge` refuses to record an `approve` verdict across Claude Code, Antigravity, and Codex until the independent judge has read the cited standard sections and every updating RFC of the standards the spec cites. Both the per-agent read ledger and digest-pinned section markers also record reads of full standard `.txt` files under `standards/rfc/full/`, `standards/rfc/drafts/`, and `standards/<publisher>/full/`.

### Before and after

1. **Deriving governing standards for a BGP FSM spec (`internal/component/bgp/fsm`):**
   - **Before:** `./le spec design documents spec plan/release/fixes/spec-bgp-example.md` lists only doors and `docs/architecture/` pages; neither RFC 4271 nor its 12 updating RFCs (including RFC 7606 and RFC 8654) appear anywhere, so `./le spec design check` passes with zero RFC rows.
   - **After:** `./le spec design documents` prints a governing-standards section listing `rfc4271` (`direct`, from `RFC requirement:` tag in `fsm_test.go`) plus its `updates` closure (`rfc7606`, `rfc8654`, `draft-ietf-idr-bgp-bfd-strict-mode`, and the other updaters). `./le spec design check` refuses the spec until `## Design documents` accounts for at least one derived governing standard, refuses if any cited RFC has an unaccounted `obsoletes` successor, and `./le spec design judge` refuses `approve` until the judge reads the cited standard section and each updater of the cited standard.

2. **Citing a non-IETF publisher contract or a full RFC `.txt` section:**
   - **Before:** Citing `standards/onie/short/onie-nos-interface.md` skips contract validation (only `standards/rfc/short/` is recognized), and citing `standards/rfc/full/rfc7606.txt` section `3` fails because `readrecord.Sections` parses only Markdown `#` headings and `hookSourceRead` records zero markers for `.txt` reads.
   - **After:** `checkSpec` validates both `standards/<publisher>/short/*.md` and `standards/*/full/*.txt` citations, `hookSourceRead` and `bashDocRead` record `.txt` standard reads in the read ledger and section spans, and `./le spec design judge` verifies exact section/range reads on Claude Code, Antigravity, and Codex.

3. **Editing a single Go file in a protocol subsystem (`internal/component/bgp/reactor/`):**
   - **Before:** `writeDocsRead` requires reading the subsystem `README.md`, its primary design doc, and any `// Design:` pages on the edited file (including `// Design: standards/rfc/short/*.md` where present).
   - **After:** Unchanged—small Go edits are not blocked by 50+ full `.txt` RFC reads; per-file `// Design: standards/*/short/*.md` stays enforced, and full standard lineage checking runs at spec design and judge time.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Hand-maintained governing-RFC and updating-RFC tables in every `<subsystem>/README.md` | Duplicates `RFC requirement:` test tags and `internal/le/rfc/graph` `updates`/`obsoletes` edges, violating single declaration and drifting as RFCs are updated |
| Requiring whole-file reads of `standards/rfc/full/*.txt` before every Go code edit | Core packages touch 20–50 RFCs (RFC 4271 alone is ~5,800 lines); forcing whole `.txt` reads on small edits blows context or incentivizes `head -n 1` theater |
| Requiring one `## Design documents` row per derived RFC on every spec | `internal/component/bgp/reactor` derives 51+ direct RFCs; forcing 50+ rows on a narrow bug fix produces boilerplate contradicting `ai/META-DECISIONS.md` ("a row only for documentation that says something about the change") |
| Reading gitignored `standards/rfc/graph.tsv` from disk or triggering `derived.Artifact.Ensure` | `graph.tsv` is deleted on almost every Go or spec edit by `derived.Invalidate`, and `Ensure` rebuilds all 194+ RFC shards under the global lock (~2s); `graph.LoadLineage` reads headers in-process with zero lock or disk writes |
| Importing `internal/le/rfc` from `internal/le/spec/design` | Closes a Go import cycle through `internal/le/spec/roadmap` tests (`roadmap_test` -> `spec` -> `spec/design` -> `rfc` -> `spec/roadmap`); pure-leaf `internal/le/standards` + `internal/le/rfc/graph` avoids the cycle cleanly |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Whether to also add a `PreToolUse` hook on `AskUserQuestion` (Claude Code) and `ask_question` (Antigravity) refusing questions when a claimed spec has unread governing standards | (a) **(Recommended)** Defer/omit the question-tool hook and rely on the 3-harness `spec design check` + `ze-design-judge` pipeline plus the `ze-design`/`ze-spec` RFC gates: avoids blocking strongest-tier model authorization asks, Rung-1 safety asks, and main-thread questions after subagents read the RFCs, avoids relying on unverified Antigravity `ask_question` hookability, and avoids plain-text bypass asymmetry; (b) Include a narrow `Status: skeleton\|design`-only `pretool-question` hook across `.claude/settings.json` and `.agents/hooks.json` after live-probing both harnesses | (a) Defer/omit the question-tool hook; keep the non-protocol `Scope` exemption ("approved, go with C-1(a) and keep the non-protocol Scope exemption", 2026-12-13) |

## Implementation Steps

1. **Phase 1: Wiring and pure-leaf derivation (MANDATORY FIRST)** -- add `Obsoleters`, `Lineage`, and `LoadLineage` in `internal/le/rfc/graph`; create pure-leaf `internal/le/standards` (`RequirementPrefix`, `ValidLedgerPath`, `ContractStem`, `FullTextStem`, `ResolvePaths`, `DeriveForFiles`); replace `requirementPrefix` in `internal/le/spec/design/check.go` and `Prefix` in `internal/le/rfc/rfc.go` with `standards.RequirementPrefix`; write failing wiring and unit tests
   - Tests: `TestGraphObsoletersAndTransitiveLineage`, `TestStandardsDeriveForFilesAndExclusions`, `TestDesignDocumentsDerivesGoverningStandardsAndLineage`
   - Verify: `internal/le/spec/roadmap` tests compile and pass with zero import cycle; unit tests fail then pass
2. **Phase 2: Read ledger, plain-text sections, and hooks** -- widen `internal/le/doc/readrecord/ledger.go` (`validDocLedgerKey` with `<64-hex>/` worktree prefix), add `TextSections`, `LineRangeSection`, and whole-file plain-text span writing in `internal/le/doc/readrecord/readrecord.go`, widen `recordDocReadPath`, `bashDocRead`, and `hookSourceRead` in `internal/le/hookruntime/`, update `hookSourcePackages`/`hookAuthorityPackages` and reseal `hookSourcesDigest` in `internal/le/ai/hooks/`
   - Tests: `TestStandardsValidLedgerPathAndWorktreeKey`, `TestReadrecordTextSectionsAndWholePlainTextRead`, `TestHookRecordsStandardsFullTextLedgerAndSpans`, `TestHookSourcesCoverNativeProducers`
   - Verify: hook unit and parity tests pass cleanly
3. **Phase 3: Spec derivation, check, 3-harness judge, and carry** -- add `derivation.Standards` and `Text()` rendering in `documents.go`, widen `contractStem` / `contractProblems` / `checkSpec` (Floor + Cited-Standard Lineage Closure + `full/*.txt` citation) in `check.go`, extend `judge.go`, `antigravity.go` (retained line-range verification), `codex.go` (whole-file stitched range support), and `carry.go` (`renameProblem` on `.txt`), preserving `approve`-only gating on uncited updaters
   - Tests: `TestDesignDocumentsDerivesGoverningStandardsAndLineage`, `TestDesignCheckEnforcesFloorAndObsoleterClosure`, `TestDesignJudgeVerifiesStandardReadsAcrossHarnesses`, `TestDesignCarryRejectsAddedStandardAndAllowsTxtRename`
   - Verify: all `internal/le/spec/design` unit tests pass
4. **Phase 4: Documentation** -- update `docs/contributing/spec-workflow.md`, `docs/contributing/navigating-the-code.md`, and `docs/contributing/rfc-conformance-gates.md` with accurate source anchors and examples
   - Tests: `./le doc check all`
   - Verify: zero broken links, zero stale source anchors

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-5 has producer code and unit test coverage |
| Import-cycle safety | `internal/le/spec/design` never imports `internal/le/rfc`; `internal/le/spec/roadmap` tests build and pass |
| Worktree key safety | `validDocLedgerKey` accepts `<64-hex>/standards/rfc/full/rfc7606.txt` and rejects malformed prefixes and traversal |
| Non-protocol invariance | Non-protocol specs produce identical `documents` text and zero standard obligations |
| Harness parity | Claude Code, Antigravity, and Codex all verify `.md` summaries and partial/whole `.txt` standard reads and allow immediate `refuse` |
| Operator errors | Every refusal states what is missing, why, and the exact command/read range that fixes it (`ai/rules/user-facing-errors.md`) |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Cycle-free derivation in `internal/le/rfc/graph` and `internal/le/standards` | `./le test unit pkg path ./internal/le/rfc/graph/ ./internal/le/standards/ ./internal/le/spec/roadmap/` |
| Widened read ledger, plain-text sections, and hooks | `./le test unit pkg path ./internal/le/doc/readrecord/ ./internal/le/hookruntime/ ./internal/le/ai/hooks/` |
| Spec derivation, Floor + Lineage check, 3-harness judge, and carry | `./le test unit pkg path ./internal/le/spec/design/` |
| Updated contributor docs with source anchors | `./le doc check all` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Path traversal & symlink confinement | `ValidLedgerPath`, `ResolvePaths`, and `regularFileInsideRoot` reject `..`, leading `/`, NUL/control bytes, backslashes, and symlinks escaping checkout root |
| Arbitrary file read crediting | `bashDocRead` and `recordDocReadPath` never credit `.txt` files outside `standards/`, `.xml` drafts, or license sidecars |
| Cycle / DoS termination | `graph.Lineage` bounds traversal with a visited set; `TextSections` scans line-by-line with no catastrophic backtracking regexes |
| Judge independence & fail-closed | Unreadable transcripts, markers, or corpus files return errors (never empty/allow); `carry` never carries over added standard rows or `departs` rows |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Import cycle error | Check imports of `internal/le/standards` and `internal/le/spec/design` |
| Hook seal test fails | Update `hookSourcePackages`, `hookAuthorityPackages`, and reseal `hookSourcesDigest` after independent review |
| Test fails on behavior mismatch | Re-read producing code in Current Behavior |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Floor + Cited-Standard Lineage Closure in `checkSpec` | One row per derived RFC on every spec | Prevents both omitting standards and citing obsoleted/un-updated RFCs without forcing 50+ boilerplate rows on core directories like `bgp/reactor` |
| Pure-leaf `internal/le/standards` + `internal/le/rfc/graph.LoadLineage` | Importing `internal/le/rfc` or parsing gitignored `standards/rfc/graph.tsv` | Avoids `spec/roadmap` import cycle, works when `graph.tsv` is invalidated, and eliminates duplicated `requirementPrefix` |
| Write span records on whole-file plain-text `RecordRead` | Adding a separate `.txt` marker file or changing `SectionRead` signature | Reuses existing `spanCoverage` and `SectionRead` verbatim across `.md` and `.txt` files |

## Known Limitations
- Plain-text questions asked at the end of a turn outside a spec design flow are governed by rules and skills (`ai/META-DECISIONS.md`, `ai/skills/ze-design.md`, `ai/skills/ze-spec.md`) rather than a prose-parsing hook, because Ze hooks never judge message wording.
- Non-IETF publisher standards under `standards/<publisher>/` do not participate in `standards/rfc/graph.tsv` lineage until `plan/post-release/engineering/spec-standards-folder-rfc-move.md` lands; until then, they are discovered from `<subsystem>/README.md` `## What to read before editing`.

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

---

## Implementation Summary

### What Was Implemented
- **`internal/le/rfc/graph` (`graph.go`, `parse.go`, `graph_test.go`):** Added `(*Graph).Obsoleters`, cycle-safe transitive `(*Graph).Lineage`, and fast front-matter-only `LoadLineage` (`parseLineageLines`, `readFrontMatterLines`, `buildLineage`) with parity test against `Load` over the live corpus.
- **`internal/le/standards` (`standards.go`, `derive.go`, `standards_test.go`):** Created pure-leaf package owning single-declaration `RequirementPrefix`, `ValidLedgerPath`, `IsStandardsFullText`, `ContractStem`, `FullTextStem`, `ResolvePaths`, and `DeriveForFiles` (scanning eligible `*_test.go`, `.ci`, `.et`, and `internal/le/interoplab/*.go` carriers, merging normative `<subsystem>/README.md` `ReadBeforeEditing` paths, and expanding `updates`/`obsoletes` edges through `graph.Lineage`). Wired `internal/le/rfc/rfc.go` (`Prefix`) and `internal/le/spec/design/check.go` (`contractProblems`) to `standards.RequirementPrefix`.
- **`internal/le/doc/readrecord` (`ledger.go`, `readrecord.go`, `textsections.go`, `ledger_test.go`, `readrecord_test.go`):** Widened `validDocLedgerKey` with `stripWorktreePrefix` (`<64-lowercase-hex>/`) delegating to `standards.ValidLedgerPath`; added `TextSections`, `FindTextSection`, `LineRangeSection`, and `WholeSection`; added `RecordTextRead` (writing line-digest spans unconditionally for plain-text standards regardless of column-0 `#` lines) and whole-page heading-less fallback in `RecordRead`.
- **`internal/le/hookruntime` & `internal/le/ai/hooks` (`docsread.go`, `lifecycle.go`, `sectionread.go`, `docsread_ledger_test.go`, `fixtures.go`, `hook_source_authority_regression_test.go`):** Widened `recordDocReadPath`, `bashDocRead` (`mayReadLedgerDoc`, `cwdUnderStandards`), `hookSourceRead`, and `recordSectionRead` (dispatching `standards.IsStandardsFullText(page)` to `readrecord.RecordTextRead`); added `internal/le/standards` to `hookSourcePackages` and `hookAuthorityPackages` and resealed `hookSourcesDigest`.
- **`internal/le/spec/design` (`documents.go`, `specfile.go`, `check.go`, `judge.go`, `antigravity.go`, `codex.go`, `carry.go`, `standards_test.go`):** Added `derivation.Standards` (`owedStandard`, omitted when empty for byte-identical non-protocol output); added `specFile.scopeValues` / `parseScopeTokens`; widened `checkSpec` with `missingStandards` (Floor + transitive `obsoletes` closure), `contractProblems` (all publishers + `full/*.txt`, refusing `silent`, guarding `[<PREFIX>-` via `requiresRequirementID`), and `resolvePageSection`; extended `judge.go` (`judgedSections`, `addUpdaterStandard`, `approveOnly` gating), `antigravity.go` (`recordVerifiedLines`, `antigravityReads.sectionRead`), `codex.go` (`codexReads.covered` whole-file stitched `sed -n`), and `carry.go` (`renameProblem` via `resolvePageSection`).
- **Contributor docs (`docs/contributing/spec-workflow.md`, `docs/contributing/navigating-the-code.md`, `docs/contributing/rfc-conformance-gates.md`, `docs/contributing/running-commands.md`):** Documented governing-standard derivation, Floor + obsoletes closure, 3-harness standard-read judging, widened read ledger/spans, `LoadLineage`, and updated source anchors.

### Bugs Found/Fixed
- **JSON escaping in `standards_test.go` (`runProtoCheckWithJudge`):** Fixed test helper rendering check answers directly via `Text()` when available so unescaped text matches assertions (`TestDesignCheckEnforcesFloorAndObsoleterClosure`).
- **Run 1 Review Gate BLOCKER — `#` lines in `.txt` standards suppressing span writes (`readrecord.RecordRead` / `hookruntime.recordSectionRead`):** Whole-file reads of live corpus files `standards/rfc/full/openconfig-gnmi-authentication.txt` and `standards/rfc/full/rfc8032.txt` (which contain column-0 `# `/`## ` lines) yielded `len(complete) > 0` in `RecordRead`, skipping `writeSpanRecords` and permanently failing `SectionRead` on `Whole`, `lines S-E`, and numbered `TextSections`. Fixed by adding `readrecord.RecordTextRead` and dispatching `standards.IsStandardsFullText(page)` to it in `hookruntime.recordSectionRead`, with regression tests in `readrecord_test.go` and `docsread_ledger_test.go`.

### Documentation Updates
- `docs/contributing/rfc-conformance-gates.md`: documented `graph.LoadLineage`, `(*Graph).Obsoleters`, and `(*Graph).Lineage` with updated anchors (`parseLineageLines`, `LoadLineage`, `Obsoleters`, `Lineage`).
- `docs/contributing/spec-workflow.md`: documented `standards/<publisher>/short/*.md` and `full/*.txt` citations, `derivation.Standards`, Floor + `obsoletes` closure, 3-harness standard-read verification (`approve` vs `refuse`), `RecordTextRead`, and `carry` `.txt` quote rename support with updated anchors.
- `docs/contributing/navigating-the-code.md`: Phase 2 edits landed in commit `20f5124510`; updated in closure for `readrecord.RecordTextRead` and `hookruntime/sectionread.go -- recordSectionRead`.
- `docs/contributing/running-commands.md`: updated the per-agent artifacts table row above the `ledger.go` source anchor (`DocLedgerPath`) from `Markdown read ledger` to `Document and standards read ledger`.
- `./le doc check all`: 0 issues across all touched docs and source anchors (pre-existing unrelated drift in `internal/le/cli/catalog/catalog.go` and unrelated link/index issues elsewhere).

### Deviations from Plan
- `internal/le/rfc/rfc.go` was edited (per `## Design` section 1 and `## Implementation Steps` Phase 1) to point `Prefix` at `standards.RequirementPrefix`, although `## Subsystems changed` listed `internal/le/rfc/graph` rather than parent `internal/le/rfc`. Left `## Subsystems changed` untouched to preserve Thomas's approved `DesignDigest` (`6c9b3f368d35`).
- Added `readrecord.RecordTextRead` (called from `hookruntime/sectionread.go`) during Run 1 Review Gate to fix whole-file reads of `.txt` standards containing `#` lines (`openconfig-gnmi-authentication.txt`, `rfc8032.txt`).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `RecordRead` inferred plain text from `len(complete) == 0` when `wholePage` was true | Two live corpus `.txt` standards (`openconfig-gnmi-authentication.txt`, `rfc8032.txt`) carry column-0 `# `/`## ` lines, so `completeSections` returned non-empty and `RecordRead` wrote zero span lines | Independent Run 1 `/ze-review` grep against `standards/rfc/full/` | Added `readrecord.RecordTextRead`, dispatched `standards.IsStandardsFullText(page)` in `hookruntime.recordSectionRead`, added regression tests |
| approach | The per-agent artifacts table in `docs/contributing/running-commands.md` remained labeled `Markdown read ledger` above its `ledger.go` source anchor (`DocLedgerPath`) | `ledger.go` was widened to record both Markdown and tracked normative `standards/` full-text files | Closure step 4 source-anchor grep across `docs/` | Updated that row in `docs/contributing/running-commands.md` to `Document and standards read ledger` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| 1. Derive governing standards per subsystem from tags, READMEs, and `graph` lineage | Done | `internal/le/rfc/graph/graph.go` (`Obsoleters`, `Lineage`, `LoadLineage`), `internal/le/standards/derive.go` (`DeriveForFiles`) | Pure leaf, zero import cycle |
| 2. Extend per-agent read ledger and plain-text section records to `standards/` full texts | Done | `internal/le/doc/readrecord/ledger.go`, `readrecord.go` (`RecordTextRead`), `textsections.go`, `internal/le/hookruntime/{docsread,lifecycle,sectionread}.go` | Worktree-prefixed keys and `#`-containing `.txt` files covered |
| 3. Derive, check (Floor + `obsoletes` closure), and judge standards across 3 harnesses | Done | `internal/le/spec/design/{documents,specfile,check,judge,antigravity,codex,carry}.go` | `approve` requires cited + updater reads; `refuse` stays immediate |
| 4. Keep code-edit hooks fast and defer question-tool hook (Choice C-1(a)) | Done | `internal/le/hookruntime/docsread.go` (`writeDocsRead`/`agentDocsRead` unchanged) | Per-file `// Design: standards/*/short/*.md` preserved |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestGraphObsoletersAndTransitiveLineage`, `TestStandardsDeriveForFilesAndExclusions`, `TestDesignDocumentsDerivesGoverningStandardsAndLineage` | Works with `standards/rfc/graph.tsv` absent |
| AC-2 | Done | `TestDesignCheckEnforcesFloorAndObsoleterClosure` | Covers Floor, Scope exemption, `silent` refusal, `obsoletes` closure, publishers, `full/*.txt` |
| AC-3 | Done | `TestDesignJudgeVerifiesStandardReadsAcrossHarnesses` | Covers Claude Code, Antigravity, Codex; `approve` vs `refuse` |
| AC-4 | Done | `TestStandardsValidLedgerPathAndWorktreeKey`, `TestReadrecordTextSectionsAndWholePlainTextRead`, `TestHookRecordsStandardsFullTextLedgerAndSpans` | Covers root + worktree, `Read`, `read_file`, Bash, `#`-line `.txt` |
| AC-5 | Done | `TestDesignDocumentsDerivesGoverningStandardsAndLineage` (non-protocol subtest), `TestDesignCarryRejectsAddedStandardAndAllowsTxtRename` | Byte-identical non-protocol output; `carry` refuses added standard/`departs` rows |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestGraphObsoletersAndTransitiveLineage` | Done | `internal/le/rfc/graph/graph_test.go` | Verified PASS (0.931s) |
| `TestStandardsDeriveForFilesAndExclusions` | Done | `internal/le/standards/standards_test.go` | Verified PASS (1.066s) |
| `TestStandardsValidLedgerPathAndWorktreeKey` | Done | `internal/le/doc/readrecord/ledger_test.go` | Verified PASS (1.248s) |
| `TestReadrecordTextSectionsAndWholePlainTextRead` | Done | `internal/le/doc/readrecord/readrecord_test.go` | Verified PASS (1.248s, incl. `#`-line regression) |
| `TestHookRecordsStandardsFullTextLedgerAndSpans` | Done | `internal/le/hookruntime/docsread_ledger_test.go` | Verified PASS (1.609s, incl. `#`-line regression) |
| `TestDesignDocumentsDerivesGoverningStandardsAndLineage` | Done | `internal/le/spec/design/standards_test.go` | Verified PASS |
| `TestDesignCheckEnforcesFloorAndObsoleterClosure` | Done | `internal/le/spec/design/standards_test.go` | Verified PASS (3.236s) |
| `TestDesignJudgeVerifiesStandardReadsAcrossHarnesses` | Done | `internal/le/spec/design/standards_test.go` | Verified PASS |
| `TestDesignCarryRejectsAddedStandardAndAllowsTxtRename` | Done | `internal/le/spec/design/standards_test.go` | Verified PASS |
| `TestHookSourcesCoverNativeProducers` | Done | `internal/le/ai/hooks/hook_population_test.go` | Verified PASS (`hookSourcesDigest` resealed in `internal/le/ai/hooks/fixtures.go`; `TestEveryStoredDigestMatchesTheTreeItRatchets` PASS 1.875s; scoped Go lint 0 issues) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/le/rfc/graph/{graph,parse,graph_test}.go` | Done | In `internal/le/rfc/graph` |
| `internal/le/standards/{standards,derive,standards_test}.go` | Done | New leaf package |
| `internal/le/rfc/rfc.go` | Changed | Planned in Design/Phase 1 for `standards.RequirementPrefix` |
| `internal/le/doc/readrecord/{ledger,ledger_test,readrecord,textsections,readrecord_test}.go` | Done | In `internal/le/doc/readrecord` |
| `internal/le/hookruntime/{docsread,lifecycle,sectionread,docsread_ledger_test}.go` | Done | `sectionread.go` added for Run 1 BLOCKER fix |
| `internal/le/ai/hooks/{fixtures,hook_source_authority_regression_test}.go` | Done | In `internal/le/ai/hooks` |
| `internal/le/spec/design/{documents,specfile,check,judge,antigravity,codex,carry,standards_test}.go` | Done | In `internal/le/spec/design` |
| `docs/contributing/{rfc-conformance-gates,spec-workflow,navigating-the-code,running-commands}.md` | Done | In `docs/contributing` |

### Audit Summary
- **Total items:** 27 (4 task requirements + 5 ACs + 10 TDD tests + 8 subsystem file groups)
- **Done:** 26
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (`internal/le/rfc/rfc.go` planned in Design/Phase 1, noted in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| 1. Derive governing standards per subsystem from existing declarations + `graph` lineage without `graph.tsv` | Unit + live-corpus parity tests | `TestGraphObsoletersAndTransitiveLineage` (PASS 0.931s, exact `LoadLineage` == `Load` parity on live corpus), `TestStandardsDeriveForFilesAndExclusions` (PASS 1.066s), `TestDesignDocumentsDerivesGoverningStandardsAndLineage` (PASS with `standards/rfc/graph.tsv` absent) |
| 2. Record `standards/` full-text reads in per-agent ledger and digest-pinned spans (root + worktree) | Unit + hook runtime tests | `TestStandardsValidLedgerPathAndWorktreeKey` (PASS 1.248s), `TestReadrecordTextSectionsAndWholePlainTextRead` (PASS 1.248s on live `rfc4271.txt`, `rfc7606.txt`, `draft-ietf-idr-bgp-bfd-strict-mode.txt`, `onie-nos-interface.txt`, and `#`-line `RecordTextRead` regression), `TestHookRecordsStandardsFullTextLedgerAndSpans` (PASS 1.609s across Claude `Read`, Antigravity `read_file`, Bash, worktree, and `#`-line `.txt` regression) |
| 3. Enforce Floor + `obsoletes` closure in `check` and 3-harness standard-read verification in `judge` | CLI action unit tests | `TestDesignCheckEnforcesFloorAndObsoleterClosure` (PASS 3.236s), `TestDesignJudgeVerifiesStandardReadsAcrossHarnesses` (PASS across Claude Code, Antigravity, Codex) |
| 4. Keep code-edit hooks fast and non-protocol workflows invariant | Unit + import-cycle tests | `TestDesignDocumentsDerivesGoverningStandardsAndLineage` (non-protocol byte-identical subtest PASS), `TestDesignCarryRejectsAddedStandardAndAllowsTxtRename` (PASS), `./le test unit pkg path ./internal/le/spec/roadmap/` (PASS 4.064s, zero import cycle) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Non-IETF publisher lineage in `standards/rfc/graph.tsv` | Explicitly out of scope per Known Limitations (Choice C-1(a) and publisher folder migration) | `plan/post-release/engineering/spec-standards-folder-rfc-move.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/governing-rfc-design-gate-7f74132d-c619-4bfc-9cbc-b3f970f80868.md` |
| `./le spec review check` | clean |
| Rounds | 2 (Run 1 found 1 BLOCKER and fixed it; independent `ze-read` Run 2 reviewer `787e34e1` returned CLEAN: 0 BLOCKER, 0 ISSUE, 2 NOTE) |
| Verdict | CLEAN |
| Reviewer lenses used | Run 1: logic+wiring, security+edge-cases, style pass (`ze-go-style.md`), design-documents lens, `/ze-review-spec`; Run 2 (`ze-read` `787e34e1`): independent review over all 9 Run 1 fix/doc/spec files |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | BLOCKER | Whole-file Claude Code `Read` of tracked `.txt` standards containing column-0 `# `/`## ` lines (`standards/rfc/full/openconfig-gnmi-authentication.txt`, `standards/rfc/full/rfc8032.txt`) yielded `len(complete) > 0` in `readrecord.RecordRead`, skipping `writeSpanRecords` and leaving `SectionRead` permanently `false` on `Whole`, `lines S-E`, and numbered `TextSections` | `internal/le/doc/readrecord/readrecord.go` (`RecordRead`), `internal/le/hookruntime/sectionread.go` (`recordSectionRead`) | Added `readrecord.RecordTextRead` (writes line spans without Markdown heading parsing), dispatched `standards.IsStandardsFullText(page)` to it in `hookruntime.recordSectionRead`, added regression tests in `readrecord_test.go` and `docsread_ledger_test.go`, resealed `hookSourcesDigest` in `internal/le/ai/hooks/fixtures.go` (`TestEveryStoredDigestMatchesTheTreeItRatchets` PASS 1.875s), and verified scoped Go lint (0 issues) |

### Run 2
- **Reviewer:** independent `ze-read` (`787e34e1`) over all 9 Run 1 fix/doc/spec files (`readrecord.go`, `readrecord_test.go`, `sectionread.go`, `docsread_ledger_test.go`, `fixtures.go`, `navigating-the-code.md`, `running-commands.md`, `spec-workflow.md`, `spec-governing-rfc-design-gate.md`).
- **Verdict:** **CLEAN** — 0 BLOCKER, 0 ISSUE, 2 NOTE (non-blocking comment wording in `sectionread.go` header/comment; spec closure rows updated here from `reseal + rerun owed` to verified PASS).

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/le/standards/standards.go` | Yes | `-rw-r--r-- 1 thomas thomas 8025 Dec 13 19:40 internal/le/standards/standards.go` |
| `internal/le/standards/derive.go` | Yes | `-rw-r--r-- 1 thomas thomas 13831 Dec 13 19:40 internal/le/standards/derive.go` |
| `internal/le/standards/standards_test.go` | Yes | `-rw-r--r-- 1 thomas thomas 13768 Dec 13 19:38 internal/le/standards/standards_test.go` |
| `internal/le/doc/readrecord/textsections.go` | Yes | `-rw-r--r-- 1 thomas thomas 10568 Dec 13 19:59 internal/le/doc/readrecord/textsections.go` |
| `internal/le/spec/design/standards_test.go` | Yes | `-rw-r--r-- 1 thomas thomas 35425 Dec 14 04:38 internal/le/spec/design/standards_test.go` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Governing-standard derivation from tags + README + `graph.LoadLineage` without `graph.tsv` | `TestGraphObsoletersAndTransitiveLineage` PASS (0.931s), `TestStandardsDeriveForFilesAndExclusions` PASS (1.066s), `TestDesignDocumentsDerivesGoverningStandardsAndLineage` PASS |
| AC-2 | Floor + `obsoletes` closure + `silent` refusal + publisher/`full/*.txt` check | `TestDesignCheckEnforcesFloorAndObsoleterClosure` PASS (3.236s) |
| AC-3 | 3-harness judge verification (`approve` vs `refuse`) | `TestDesignJudgeVerifiesStandardReadsAcrossHarnesses` PASS; `./le test unit pkg path ./internal/le/doc/readrecord/` PASS (1.248s) and `TestHookRecordsStandardsFullTextLedgerAndSpans` PASS (1.609s) after `RecordTextRead` fix |
| AC-4 | Read ledger + span markers for `standards/` `.txt` in root + worktree | `TestStandardsValidLedgerPathAndWorktreeKey` PASS (1.248s), `TestReadrecordTextSectionsAndWholePlainTextRead` PASS (1.248s), `TestHookRecordsStandardsFullTextLedgerAndSpans` PASS (1.609s), `TestEveryStoredDigestMatchesTheTreeItRatchets` PASS (1.875s), scoped Go lint PASS (0 issues) |
| AC-5 | Non-protocol invariance, `carry` refusals + `.txt` rename, zero import cycle | `TestDesignCarryRejectsAddedStandardAndAllowsTxtRename` PASS, `./le test unit pkg path ./internal/le/spec/roadmap/` PASS (4.064s), `./le go style check` OK on all 26 Go files, scoped Go lint PASS (0 issues) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `./le spec design documents` -> `specdesign.derive` -> `standards.DeriveForFiles` -> `graph.LoadLineage` | N-A (native tooling test `internal/le/spec/design/standards_test.go`) | Yes (`TestDesignDocumentsDerivesGoverningStandardsAndLineage`, `./le repo check` 0 unwired new exports) |
| `./le spec design check` -> `specdesign.checkSpec` -> `missingStandards` + `contractProblems` | N-A (native tooling test `internal/le/spec/design/standards_test.go`) | Yes (`TestDesignCheckEnforcesFloorAndObsoleterClosure`) |
| `./le spec design judge` -> `specdesign.judgeSpec` -> `judgedSections` -> 3-harness coverage | N-A (native tooling test `internal/le/spec/design/standards_test.go`) | Yes (`TestDesignJudgeVerifiesStandardReadsAcrossHarnesses`) |
| `./le ai hooks mark-source-read` / `pretool-bash` -> `hookSourceRead` / `bashDocRead` -> `AppendDocRead` + `RecordTextRead` | N-A (native hook test `internal/le/hookruntime/docsread_ledger_test.go`) | Yes (`TestHookRecordsStandardsFullTextLedgerAndSpans` PASS 1.609s) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `spec-docs-read-before-authoring.md` closed in commit `8aa893623d` |
| A-2 | confirmed | `TestGraphObsoletersAndTransitiveLineage` passed full `Load` + `LoadLineage` live-corpus parity in 0.931s |
| A-3 | confirmed | `TestReadrecordTextSectionsAndWholePlainTextRead` passed on live `rfc4271.txt`, `rfc7606.txt`, `draft-ietf-idr-bgp-bfd-strict-mode.txt`, and `onie-nos-interface.txt` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Internal architecture & source anchors (`docs/contributing/spec-workflow.md`, `rfc-conformance-gates.md`, `navigating-the-code.md`, `running-commands.md`) | `git grep "source:.*internal/le/..." docs/` audited; `./le doc check all` reported 0 issues in touched docs | Yes |
| Product categories (config, CLI, API, plugins, wire format, RFC protocol behavior, comparison, metrics) | `git diff --stat` touches only `internal/le/` tooling and `docs/contributing/`; zero product files changed | Yes |
