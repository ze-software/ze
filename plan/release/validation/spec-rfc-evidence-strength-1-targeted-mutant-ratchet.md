# Spec: RFC evidence strength 1 -- a ratchet from revert proofs to targeted mutant proofs

| Field | Value |
|-------|-------|
| Status | in-progress |
| Priority | P2 |
| Subsystem | evidence |
| Release reason | Required evidence for shipped behavior or truthful release support claims; historical work and proof debts remain distinct. |
| Scope | tooling |
| Depends | `plan/release/validation/spec-rfc-evidence-strength-0-umbrella.md` (decisions D-2, D-3, D-4); the committed `killedByTheBreak` package-init fix in `internal/le/rfc/discriminate_observe.go` (concurrent session, 2026-09-24) |
| Phase | 6/6 |
| Handoff | - |
| Updated | 2026-12-26 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Make a discrimination proof say that the tagged test checks the obligation, not only
that it reaches the producer. Today 1576 of 1651 records (95%) use the `revert` route:
`revertBreak` replaces the producer's whole body with a panic, and any test that
calls the function goes red, whatever it asserts. 73 records use `mutant`: one gomu
mutation of one line inside the producer, which the tagged test must kill.

`recordDiscrimination` (`internal/le/rfc/discriminate_action.go`) records whatever
route the author names. The only route refusal today is for the `no-break` escape:
`escapeCheck.gomuCanBreak` refuses the escape for a unit-carrier tag whose producer
gomu can mutate. `proofRouteFor` (`check_ratchets.go`) even tells the author of an
owed unit tag that `revert` is acceptable.

This child delivers five things:

1. A route ratchet: a record the tip commit adds or changes on a unit carrier whose
   producer gomu can mutate MUST take the `mutant` route. A HEAD `mutant` record
   MUST NOT become a `revert` record.
2. A targeting check on a new `mutant` record (owner decision D-2).
3. The route mix and the upgrade backlog on `./le rfc check`, on
   `./le rfc discriminate stem <stem>`, and per RFC on `ai/RFC-REQUIREMENTS.md`.
4. An upgrade mode for the proposer, which offers mutant candidates for a unit that
   already holds a `revert` record.
5. A pilot upgrade of two documents, rfc7606 (8 revert records) and rfc4271 (29),
   which measures the cost per record and the rate of tests that kill no targeted
   mutant. Child 2 needs both figures for its schedule.

The burn-down of the other revert records is child 2
(`plan/release/validation/spec-rfc-evidence-strength-2-revert-upgrade-burndown.md`).

### 2026-12-26 Reconciliation (Population, Already-Landed Pieces & Owner Rulings)

Re-measured across `standards/rfc/discrimination/**/*.json` on 2026-12-26:
- **Corpus population:** 8,987 records across 3,491 files — **6,792 `revert` (75.6%: 6,336 mutatable Go unit, 364 unmutatable/missing-producer Go unit, 83 `.ci`, 9 interop)**, **2,176 `mutant` (24.2%)**, **19 `no-break` (0.2%)** (up from 1,576 / 1,651 in Sept 2026). 43 records name a deleted producer file. Pilot stems grew from 37 to **357 mutatable unit reverts** (`rfc7606`: 94 mutatable unit + 6 `.ci`; `rfc4271`: 263 mutatable unit + 2 unmutatable unit + 6 `.ci` + 1 interop).
- **Already landed (`a38d901006`, `bd675b2ef4`):** `CheckReport` and `./le rfc check` now split `proven-mutant` vs `proven-revert` counts; `revertUnitRequiresTestingUse` refuses assertionless and log/metadata-only (`t.Log`, `t.Parallel`, etc.) unit tests on `route: revert`; `rfc discriminate report` help text is fixed; and `internal/le/site/rfccompliance.go` (`rfcProofCard`) matches actual verification policy.
- **Owner rulings recorded 2026-12-26:**
  - **D-2:** Enclosing producer function (`functionAtLine`) + reproducible broken red (2 passes under the same overlay); no mechanical claim-symbol overlap refusal (avoids false refusals on operator mutants such as `==` -> `!=`; claim-symbol overlap stays the proposer's ranking signal).
  - **D-3:** Keep `route: revert` with `citation` for `.ci` (83) and interop (9) carriers in Spec 1.
  - **D-4:** Already settled by `ai/META-DECISIONS.md` ("Test changes"): any unit killing no targeted mutant is strengthened with independent `ze-test-judge` approval (`./le rfc approve` -> `RFC-approved:` trailer), never silently left as a weak `revert` record.
  - **Pilot scope (AC-14):** Run the Spec 1 pilot on `rfc7606` (94 mutatable unit reverts, including top high-fan-out producers `applyRFC7606` at 64 and `ValidateUpdateRFC7606Peer` at 32) to measure per-package cost and no-candidate rate, then schedule `rfc4271` (263) as the first Spec 2 tranche.
- **Remaining in this spec:** the mutatable-unit `mutant` route ratchet (items 1–2, sharing one mutatable-producer predicate with build-constraint detection), reproducible 2-run mutant observation, extended route-mix + upgrade-backlog reporting (`check`, `discriminate`, `update`), upgrade-mode proposer, and the `rfc7606` pilot measurement.

## Required Reading

### Architecture Docs
- [ ] `docs/contributing/rfc-conformance-gates.md` "The discrimination record", "Producing a record: the two proof routes", "The escape"
  → Constraint: the gate runs no test and no mutant; it reads stored records and re-checks fingerprints against COMMITTED code (owner decision 2026-08-31)
  → Constraint: the obligation is change-scoped: a unit the tip commit added against `HEAD^` owes its proof; a grandfathered unit does not
  → Decision: a `.ci` or interop carrier takes `revert` with a `citation`, because no generated break reaches it; the citation ties the red to one assertion
  → Constraint: the escape refusal for a mutatable producer runs on the GATE's path (`escapeCheck.verdict`), not only where records are written, so a hand-written record is caught; the route refusal needs the same placement
- [ ] `standards/rfc/discrimination/README.md` - the artifact contract
  → Constraint: an unknown JSON key is refused; a new field needs a schema change in `validateDiscrimination` and this README together
- [ ] `docs/contributing/testing.md` "Mutation tests (gomu)"
  → Constraint: gomu has no `--tags`; files with build constraints and `.gomuignore` paths are not mutated, so `gomuCanBreak` must stay the one predicate for "a break can be generated"
- [ ] `docs/architecture/core-design.md` - declared by every `internal/le/rfc` file this child edits (`// Design:` header)
  → Constraint: the rfc area stays one command family under `./le rfc`; no new top-level action

**Key insights:**
- `mutantBreak` derives the record's producer with `functionAtLine`, so a mutant record's producer is always the function that holds the mutated line. That is targeting to the FUNCTION. Targeting to the REQUIREMENT is D-2
- `mergeDiscrimination` drops any record with the same cover before it appends, so a mutant record recorded over a revert record replaces it
- `sections.go` already renders "Proven: N (mutant a, revert b)" on the ledger page; `./le rfc check` prints proven and escaped only (`check.go`)

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/rfc/rfc.go` - `RouteMutant`, `RouteRevert`, `RouteNoBreak`, the closed route set
- [ ] `internal/le/rfc/discriminate.go` - record schema, `verifyOneDiscrimination`, `discriminationRouteCounts` (returns proven and escaped, no route split), `discriminationStatusOf` (the `discriminate stem` report)
- [ ] `internal/le/rfc/discriminate_action.go` - `recordDiscrimination` takes the route from the request; `mutantBreak` needs `report <path>` and `mutant <file:line:column#n>`; `revertBreak`; `mergeDiscrimination`
- [ ] `internal/le/rfc/discriminate_escape.go` - `gomuCanBreak`: unit carrier, producer non-empty, producer file declares a function, file not ignored by `.gomuignore`
- [ ] `internal/le/rfc/discriminate_propose.go` - `proposeBreaks`: KILLED mutants inside the tagged unit's coverage, ranked by `claimSymbols` against `touchedSymbols`; it proposes for UNPROVEN tags only
- [ ] `internal/le/rfc/check_ratchets.go` - `checkDiscriminationRatchet`, `discriminationOwedErrors`, `proofRouteFor`, `discriminationWithdrawnErrors`
- [ ] `internal/le/rfc/check.go` - the `discrimination:` summary lines
- [ ] `internal/le/rfc/sections.go` - the "Claim discrimination" section and `routePhrase`

**Behavior to preserve:**
- every one of the eleven refusals listed in `docs/contributing/rfc-conformance-gates.md`
- `revert` with `citation` for `.ci` and interop carriers (D-3 option a)
- the existing 1570 verified revert records stay verified: the ratchet is change-scoped and grandfathers them
- the exit code of `./le rfc check` for a tree whose tip commit adds no record

**Behavior to change:**
- a new or changed record on a mutatable unit carrier with route `revert` is refused
- a HEAD `mutant` record replaced by a `revert` record is refused
- `proofRouteFor` names only `mutant` for a mutatable unit carrier
- the summary line and the per-stem report print the route mix and the upgrade backlog

## Existing Mechanisms (MANDATORY)

These are the existing RFC-tooling paths this design reuses. The proposed route
ratchet and upgrade population remain this spec's work, not claims of shipped
behavior or new home-CPE scope.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Status/proposer dispatch | `internal/le/rfc/discriminate.go` `discriminationStatusOf` | Returns proof status without `report`; with `report`, passes that existing mutant-report input and the unproven tags to `proposeBreaks`. A new nonexistent report path fails reading, not writing. | Extends the existing `discriminate` action for Task4's upgrade population and correct input help; no second command or output-report writer. |
| Mutant candidate pipeline | `internal/le/rfc/discriminate_propose.go` `loadGomuReport`, `proposeBreaks`, `candidatesFor` | Reads the supplied report, resolves applicable mutant producers, measures each unit tag's coverage and ranks covered candidates by claim-symbol overlap. | Extends the population to units with revert records; reuses report decoding, coverage, producer resolution and ranking rather than building a parallel proposer. |
| Native proof observation and write | `internal/le/rfc/discriminate_action.go` `recordDiscrimination`, `sealAndStore`, `mergeDiscrimination`; `internal/le/rfc/discriminate.go` `sealDiscrimination` | Observes the requested break before sealing unit/claim/producer fingerprints, validates the sealed result and writes the requirement's record, replacing the same cover. | Extends the existing mutant route/target checks and pilot records. Keeps this writer and its observed-red prerequisite; manually authored proof fingerprints or audit stamps are not substitutes. |
| Proof freshness/refusal gate | `internal/le/rfc/discriminate.go` `verifyOneDiscrimination`; `internal/le/rfc/check_ratchets.go` `checkDiscriminationRatchet` | Rechecks stored unit, claim and producer identities/fingerprints; applies the existing change-scoped proof obligation without executing the recorded test at gate time. | Extends route/targeting refusals on that same gate path, preserving the existing refusals and grandfathering rules rather than rewriting records to appear fresh. |
| Mutatable-producer eligibility | `internal/le/rfc/discriminate_escape.go` `escapeCheck.gomuCanBreak` | Uses unit carrier, producer-file and gomu-ignore eligibility to refuse the no-break escape when a generated break is available. | Extends use of this predicate to the route ratchet, keeping one definition of which producer can take a generated break. |
| Native audit fingerprint writer | `internal/le/rfc/audit_stamp.go` `auditStamp`, `stampFingerprints` | Stamps independently supplied audit judgments with requirement, tagged-unit and cited-code fingerprints; audit freshness is separate from an observed discrimination red. | Does not replace or repurpose it for targeted proof creation: this design's proof upgrades use `recordDiscrimination`; any necessary audit judgment still uses the existing native audit path. |

<!-- source: internal/le/rfc/discriminate.go -- discriminationStatusOf, verifyOneDiscrimination, sealDiscrimination -->
<!-- source: internal/le/rfc/discriminate_propose.go -- loadGomuReport, proposeBreaks, candidatesFor -->
<!-- source: internal/le/rfc/discriminate_action.go -- recordDiscrimination, sealAndStore, mergeDiscrimination -->
<!-- source: internal/le/rfc/check_ratchets.go -- checkDiscriminationRatchet -->
<!-- source: internal/le/rfc/discriminate_escape.go -- escapeCheck.gomuCanBreak -->
<!-- source: internal/le/rfc/audit_stamp.go -- auditStamp, stampFingerprints -->

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Tooling-only change in `internal/le/rfc`; does not touch data-plane backend validation or VPP/kernel configuration |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "A configuration that holds such a mismatch is refused at daemon start" | agrees | Tooling-only change in `internal/le/rfc`; leaves daemon start, commit, reload, and validate verdicts untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | Tooling-only change; touches no VPP firewall verifier or YANG annotation |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "Every data-plane selector names the plane it programs" | agrees | Tooling-only change; touches no data-plane selector or backend registration |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Tooling-only change; touches no BGP next-hop or export filter configuration |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Tooling-only change; touches no policychain or BGP egress rewriting |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | Tooling-only change; touches no BGP engine filter step or plugin RPC |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | Tooling-only change; touches no export chain folding or raw UPDATE override |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4" | agrees | Tooling-only change; touches no policy next-hop validation |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | Tooling-only change; touches no BGP route forwarding or origination |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps" | agrees | Tooling-only change; touches no implied-filter seam or CLI display |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Tooling-only change; touches no `ze start` service startup path |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | Tooling-only change; touches no VPP/kernel start-time exclusion |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | Tooling-only change; touches no essential service boot handling |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | Tooling-only change; touches no plugin mandatory configuration |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Tooling-only change; touches no boot failure or management-plane handling |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above" | agrees | Tooling-only change; touches no plugin failure handling or apply order |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | Tooling-only change; touches no BGP reactor locking or peer list |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | Tooling-only change; touches no BGP reactor lock release |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group" | agrees | Tooling-only change; touches no BGP peer config error reporting |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "An accepted configuration commit retries every BGP neighbour" | agrees | Tooling-only change; touches no BGP neighbour reload or retry |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Tooling-only change; touches no firewall YANG schema |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | Tooling-only change; touches no MPLS FIB or RIB arbitration |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Tooling-only change; touches no authorization store or profiles |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "A BGP prefix-list entry may name an address group" | agrees | Tooling-only change; touches no BGP prefix-list or address-group matching |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | Tooling-only change; touches no BGP router-id acceptance or doctor warning |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused" | agrees | Tooling-only change; touches no policy route startup or rescue feature |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` header of `internal/le/rfc` files | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | Tooling-only change; touches no startup recovery or rescue path |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` primary design doc | "Publish development documentation under `release/master/`" | agrees | Tooling change in `internal/le/rfc`; does not alter website release documentation publishing |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` primary design doc | "Use the feature catalogue for discovery, a primary operator guide for instructions" | agrees | Tooling change; does not duplicate setup instructions across feature pages or guides |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` primary design doc | "Validate rendered examples using the checkout's daemon and the CLI parser" | agrees | Tooling change; does not alter website example validation |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` primary design doc | "For Codex CLI, use the in-process adapter and verified reads" | agrees | Tooling change in `internal/le/rfc`; touches no Codex hook adapter |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` primary design doc | "`le` and `ze` are separate programs, and `le` contains no tool that loads Ze" | agrees | Stays inside `internal/le/rfc`; adds no import of product composition roots or Ze runtime packages |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` primary design doc | "`le` hands the building of an appliance image to `ze-host`" | agrees | Tooling change in `internal/le/rfc`; touches no appliance image builder |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `internal/le/rfc` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Tooling change in `internal/le/rfc`; preserves interop carriers on `route: revert` with citation and touches no Docker capability checks |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `internal/le/rfc` | "End the historical 4.2 api-flow comparison when the first route has been added back" | agrees | Tooling change in `internal/le/rfc`; touches no ExaBGP 4.2 comparison fixture |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `internal/le/rfc` | "Repair the scoped VPN helper startup race in spec #4" | agrees | Tooling change in `internal/le/rfc`; touches no VPN helper startup |
| `docs/architecture/route-selection.md` | Design decisions | anchored to `internal/le/rfc` | "The BGP RIB resolves next hops against directly connected networks" | agrees | Tooling change in `internal/le/rfc`; touches no BGP RIB next-hop resolution |
| `docs/contributing/spec-workflow.md` | Design decisions | `docs/contributing` subsystem | "A change to an approved design that only writes in a choice Thomas himself made" | agrees | Uses the standard spec design and judge workflow without altering approval carry-over |
| `docs/contributing/running-commands.md` | Design decisions | `docs/contributing` subsystem | "Every Go command le starts, a test run included, keeps its temp dirs in one directory" | agrees | Reuses existing `gotoolchain` and `testoverlay.Scratch`; introduces no alternate temp directory |
| `docs/contributing/running-commands.md` | Design decisions | `docs/contributing` subsystem | "The age floor below which the store trim and `./le scratch clean` never remove a build cache entry" | agrees | Does not touch cache retention or `./le scratch clean` |
| `docs/contributing/running-commands.md` | Design decisions | `docs/contributing` subsystem | "The Go build cache budget (`ze.le.store.go-cache-budget`) is 40G by default" | agrees | Does not alter Go build cache budgets |
| `docs/contributing/rfc-conformance-gates.md` | Design decisions | modified documentation page | "A requirement the kernel or a library meets for Ze counts as proven once a positive test shows that behavior" | agrees | Preserves `proofGated` exclusion of `{lower-layer}` rows; the new mutant route ratchet governs only Ze-code unit-carrier records |
| `docs/contributing/rfc-conformance-gates.md` | Design decisions | modified documentation page | "A commit whose shipped Go code starts to follow an RFC that no profile lists waits until Thomas brings that RFC into a profile" | agrees | Does not touch `judgeCitations` or scope records; only strengthens discrimination proof routes on existing unit carriers |
| `docs/contributing/rfc-conformance-gates.md` | Producing a record: the two proof routes | modified documentation page | "The `mutant` route reads the report and does not check how it was made." | agrees | Keeps both gomu-generated and `HAND_WRITTEN` JSON reports accepted by `route mutant`, while adding 2-run reproducibility verification |
| `docs/contributing/rfc-conformance-gates.md` | The escape, and the precondition behind each reason | modified documentation page | "One refusal comes before the reason is read: a `unit`-carrier tag whose producer resolves and sits in a file gomu mutates is REFUSED the escape" | agrees | Shares the same mutatable-producer predicate between `escapeCheck.gomuCanBreak` and the new `checkDiscriminationRatchet` route rule |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `./le rfc record rid <ID> polarity <p> route mutant report <gomu.json> mutant <selector>` writes one record
- `./le rfc check` reads `standards/rfc/discrimination/*.json` in the tree and at HEAD and `HEAD^`

### Transformation Path
1. `loadDiscrimination` parses records; `verifyDiscrimination` produces one `DiscriminationVerdict` for each
2. `baselineRecordBlobs` reads the same files at HEAD
3. NEW: `checkDiscriminationRatchet` compares each verified record's cover and route with the HEAD record of the same cover and applies the route rules
4. NEW: a route-mix count over the verdicts feeds `check.go` and `sections.go`

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| tree and git HEAD / HEAD^ | `check_baseline.go` blob readers | No |
| record writer and gomu report | the author passes the report path | No |

### Changed-Wire Census

No network protocol wire format, plugin RPC message, or persisted discrimination record JSON schema changes in this spec. `standards/rfc/discrimination/<stem>/<rid>.json` keeps its exact existing closed schema (`DiscriminationRecord` in `internal/le/rfc/discriminate.go`). Only internal `le rfc` CLI report fields (`CheckReport` and `discriminationStatus` JSON envelopes) gain additive route-mix and upgrade-backlog fields.

**Search evidence:** Searched `internal/le/rfc/` and `internal/le/site/` for `DiscriminationProvenMutant`, `DiscriminationProvenRevert`, `discriminationRouteCounts`, `discriminationStatus`, and `CheckReport` (`rg -n 'DiscriminationProven|discriminationStatus|discriminationRouteBreakdown' internal/le/`); positive control found `internal/le/rfc/check.go` (`CheckReport`), `internal/le/rfc/discriminate.go` (`discriminationRouteBreakdown`, `discriminationStatusOf`), and `internal/le/site/rfccompliance.go` (reads `CheckReport` fields via Go struct). All existing JSON fields (`discrimination-proven`, `discrimination-proven-mutant`, `discrimination-proven-revert`, `discrimination-owed`, `discrimination-escaped`) stay unchanged; new fields are strictly additive.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `CheckReport` JSON envelope | writer | `internal/le/rfc/check.go` (`CheckReport`, `check`) | `CheckReport` serializes `discrimination-proven*` fields | Preserve all existing JSON keys unchanged; add additive route-mix and `discrimination-upgrade-backlog` fields |
| `CheckReport` JSON envelope | reader | `internal/le/site/rfccompliance.go` (`rfcProofCard`), `test/ui/le-rfc-answers.ci` | Reads `CheckReport` Go struct / JSON output | Preserved: existing fields keep their exact names and semantics |
| `discriminationStatus` JSON envelope | writer | `internal/le/rfc/discriminate.go` (`discriminationStatus`, `discriminationStatusOf`) | Serializes `selector`, `records`, `stale`, `unproven`, `candidates` | Preserve all existing JSON keys; add additive `route-mix`, `upgrade-owed`, and `no-targeted-mutant` fields |
| `discriminationStatus` JSON envelope | reader | `internal/le/rfc/weekly_source.go` (`weeklyRangeOf`), CLI `| json` callers | Decodes `records` and `unproven` from `le rfc discriminate stem <stem> \| json` | Preserved: additive fields do not break existing JSON readers |

### Integration Points
- `gomuCanBreak` - the route ratchet calls the same predicate, so "a break can be generated" has one definition
- `proposeBreaks` - gains the upgrade population

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | the refusal sits in `checkDiscriminationRatchet`, on the gate's path |
| No unintended coupling (components stay isolated) | Yes | `internal/le/rfc` only |
| No duplicated functionality (extends existing, does not recreate) | Yes | reuses `gomuCanBreak`, `mergeDiscrimination`, `proposeBreaks`, `routePhrase` |
| Zero-copy preserved where applicable (refs, not copies) | N-A | tooling |
| Registration over hardcoding, outbound | N-A | no new action; new keywords on the existing `discriminate` action |
| Registration over hardcoding, inbound | Yes | the route set stays `discriminationRoutes` in `rfc.go`; carrier kinds stay in `carriers.go` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | A gomu run can be scoped to one package, so an upgrade does not need a whole-repo mutation run | `docs/contributing/testing.md` lists whole-repo and incremental runs only | each pilot document costs a whole-repo run; the pilot measures that cost | run gomu on `internal/component/bgp/message` in the pilot and record the command in `docs/contributing/rfc-conformance-gates.md` | confirmed (scoped to file/pkg works: `flags_spec.go` 87 mutants in 34.8s, `aspath_slot.go` 494 in 426.9s, `attr_discard.go` 542 in 478.0s; ~0.88s/mutant compile cost makes clause-targeted reports + `./le rfc record` ~8s/record far faster for Spec 2) |
| A-2 | Most of the 1559 unit-carrier revert records have a producer gomu mutates | 245 of the 251 producer files carry no build constraint, none sits in a `.gomuignore` path | child 2's backlog is smaller and the remainder needs its own route | AC-7 publishes the exact split | confirmed (`./le rfc check \| json` measured 6,327 mutatable vs 364 unmutatable unit reverts = 94.6% mutatable pre-pilot; 6,234 post-pilot) |
| A-3 | `functionAtLine` never answers a function other than the one that holds the mutated line | `mutantBreak` in `discriminate_action.go` | a mutant record could name the wrong producer | a unit test with two adjacent functions, `TestMutantProducerIsTheEnclosingFunction` | confirmed (`TestMutantProducerIsTheEnclosingFunction` passes; all 93 `rfc7606` upgrades resolved to exact enclosing functions) |
| A-4 | The claim-symbol tie (D-2 b) is not satisfied by most existing claims without rewording | the proposer ranks by it and ranks zero when nothing matches | a large rewording cost in child 2 | the pilot counts rank-0 best candidates for rfc7606 and rfc4271 | confirmed (2026-12-26 D-2 ruling kept claim-symbol overlap as proposer ranking only rather than a refusal; 0/93 = 0% of `rfc7606` units required D-4 strengthening) |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The ratchet reds every session that re-records an unrelated revert record | a `discrimination:` refusal on a commit that did not touch that stem | the ratchet judges only covers whose record CHANGED between `HEAD^` and the tip, the same scope as the owed rule |
| R-2 | A flaky test kills a mutant once and survives on replay, so the record is not reproducible | a second `discriminate-record` of the same selector stays green | `discriminate-record` already demands a red naming the unit; add a second run under the same overlay and refuse a record whose two runs disagree (AC-10) |
| R-3 | A test kills a mutant only by timeout or by a panic in another goroutine | the red output carries no `--- FAIL: <Func>` line | the existing attribution rule (`judgeRed`, `killedByTheBreak`) applies to the mutant route unchanged; the pilot counts how often it is the only evidence |
| R-4 | gomu generation cost per package is too high for 72 producer packages | pilot wall-clock per package above 10 minutes | child 2 schedules per package, not per record, and reuses one report for every record in that package |
| R-5 | The mutant a proposer ranks first is an equivalent or trivial mutant (a log line, an error message string) | the break text changes only a string literal | the targeting check (D-2 b) refuses a break whose touched symbols the claim does not name |
| R-6 | A concurrent session changes `discriminate_observe.go` while this child edits neighbouring files | an unrecognised hunk in the package | start after the init-crash fix is committed (Depends); judge against HEAD |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | `./le verify` for every session (a false refusal), or a weak proof admitted (a false pass). No product behavior |
| How is it reverted? | a single commit revert |
| Who else touches this path? | the concurrent `killedByTheBreak` fix; any session that records a discrimination proof |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le rfc check` over a fixture repo whose tip commit adds a revert record on a mutatable unit carrier | → | `checkDiscriminationRatchet` route rule | `TestCheckRefusesNewRevertOnMutatableUnit` in `internal/le/rfc/check_test.go` |
| `./le rfc check` summary output | → | route-mix count in `check.go` | `TestCheckPrintsDiscriminationRouteMix` |
| `./le rfc discriminate stem <stem> report <path> upgrade` | → | `proposeBreaks` upgrade population | `TestDiscriminateUpgradeProposesForRevertRecords` in `internal/le/rfc/discriminate_test.go` |
| `./le rfc update` | → | per-RFC route table in `sections.go` | `TestRenderLedgerPerRFCRouteTable` in `internal/le/rfc/render_ledger_test.go` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | tip commit adds or changes a record, route `revert`, unit carrier, producer in a file gomu mutates (no build constraint / platform suffix, not under `.gomuignore`, declares a function), or caller runs `./le rfc record ... route revert` on such a unit | `./le rfc check` exits non-zero and `./le rfc record` returns a refusal error naming the record's rid, polarity, unit, `mutant` route, and `./le rfc discriminate id <ID> report <gomu.json>` | Grandfathered untouched `revert` records present at `HEAD^`, unmutatable unit producers (AC-4), and non-unit carriers (AC-3) remain admitted so standing debt does not break unrelated commits |
| AC-2 | tip commit changes an existing verified record on the same cover from `mutant` at `HEAD^` (or `HEAD`) to `revert` | `./le rfc check` exits non-zero with a violation naming the cover, the prior `mutant` route, and the new `revert` route | None: a proof route on a cover never downgrades from `mutant` to `revert` |
| AC-3 | tip commit adds a record, route `revert`, carrier `.ci` or interop, with a valid `citation` (D-3 option a) | `./le rfc record` writes the verified record and `./le rfc check` reports it verified and exits 0 | `.ci` and interop `revert` records with valid citations remain permitted because gomu mutates Go unit tests only and `citation` ties the red to one assertion |
| AC-4 | tip commit adds a record, route `revert`, unit carrier, producer in a file with a Go build constraint (`//go:build`, `// +build`, or GOOS/GOARCH filename suffix such as `_linux.go`) or under `.gomuignore` | `./le rfc record` writes the verified record and `./le rfc check` admits it, counting it under `revert unit not mutatable` rather than `upgrade backlog` | Unmutatable unit producers remain permitted on `revert` because gomu has no `--tags` or cross-OS mutation support |
| AC-5 | a grandfathered `revert` record that the tip commit did not add or change since `HEAD^` | `./le rfc check` counts it as `verified` in the route mix and keeps the checkout exit code unchanged | All untouched grandfathered `revert` records survive until Spec 2 burns them down, per `docs/contributing/rfc-conformance-gates.md` |
| AC-6 | tip commit adds a tag on a unit carrier with no record | `./le rfc check` reports an owed violation whose `proofRouteFor` advice names the `mutant` route and `./le rfc discriminate id <ID> report <gomu.json>` | Functional and interop owed tags still name `revert` with a citation (D-3 option a) |
| AC-7 | `./le rfc check` on any tree | prints proven split by route and carrier (`mutant`, `revert unit mutatable`, `revert unit not mutatable`, `revert functional`, `revert interop`), `escaped`, and `upgrade backlog` (verified `revert` records on mutatable unit carriers), with matching additive JSON fields in `CheckReport` | Zero counts still render so consumers never confuse a zero backlog with an absent stage (`ai/rules/principles.md`) |
| AC-8 | `./le rfc discriminate stem <stem>` or `id <ID>` | prints the selector's route mix and lists each verified `revert` record on a mutatable unit carrier under an `upgrade owed` section (and exposes both in JSON) | Non-mutatable unit, `.ci`, and interop `revert` records are counted in the route mix and excluded from `upgrade owed` |
| AC-9 | `./le rfc update` | `ai/RFC-REQUIREMENTS.md` "Claim discrimination" carries a 5-column per-RFC table (`RFC`, `Mutant`, `Revert upgradable`, `Revert other`, `Escaped`) sorted by `Revert upgradable` descending (then stem ascending) | 5 columns (never 9) so `internal/le/test/health/collect_rfc.go`'s 9-column rollup regex is unaffected; RFCs with zero records are omitted |
| AC-10 | `./le rfc record ... route mutant` runs two broken observations under the same overlay | when both runs fail naming the tagged unit, `./le rfc record` writes the verified `mutant` record; when the first run fails and the second passes, `./le rfc record` returns a non-reproducible error naming the unit and both run outcomes while writing nothing | Deterministically reproducible broken reds (both runs fail naming the tagged unit) succeed and are written |
| AC-11 | a new `mutant` record (D-2 option a, owner ruling 2026-12-26) | `functionAtLine` resolves the mutated line to the recorded producer function and `observeBreaks` confirms two reproducible red runs; `proposeBreaks` keeps claim-symbol overlap as candidate ranking | Operator mutants whose `original`/`mutated` tokens contain no identifier (e.g., `==` -> `!=`) remain permitted without artificial claim rewording |
| AC-12 | `./le rfc discriminate stem <stem> report <path> upgrade` (or `id <ID> report <path> upgrade`) | proposes KILLED covered mutants for each verified `revert`-proven unit on a mutatable producer, ranked by claim-symbol overlap as today, and lists any mutatable `revert`-proven unit with zero candidates under `no targeted mutant` | Unproven tags still use the default mode without `upgrade`; non-unit and unmutatable `revert` records are excluded from upgrade proposals |
| AC-13 | `./le rfc record ... route mutant` over a cover that already holds a verified `revert` record | the requirement's JSON file afterwards holds one record for that cover with `route: "mutant"` and drops the prior `revert` record | Records for other covers in the same requirement file stay intact |
| AC-14 | Pilot (owner ruling 2026-12-26): `rfc7606` (94 mutatable unit reverts, including top high-fan-out producers `applyRFC7606` and `ValidateUpdateRFC7606Peer`) | every mutatable unit-carrier `revert` record in `rfc7606` is upgraded to a verified `mutant` record (any unit killing no targeted mutant is strengthened under D-4 with independent `ze-test-judge` approval via `./le rfc approve` -> `RFC-approved:` trailer); wall-clock cost per package/record and no-candidate rate are recorded in Design Insights and used to size Spec 2 (starting with `rfc4271`'s 263 mutatable unit reverts) | `rfc7606`'s 6 `.ci` `revert` records remain `revert` with valid citations (D-3 option a) |
| AC-15 | removable orphan records reported by `./le rfc check` on this checkout | cleaned up so `./le rfc check` reports `0` removable orphans on `rfc7606` and any cleaned stems | Records whose tags still exist stay verified and untouched |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestCheckRefusesNewRevertOnMutatableUnit` | `internal/le/rfc/check_test.go` | AC-1 (gate refusal) | |
| `TestRecordRefusesRevertOnMutatableUnit` | `internal/le/rfc/discriminate_action_test.go` | AC-1 (recorder refusal) | |
| `TestCheckRefusesMutantDowngradedToRevert` | `internal/le/rfc/check_test.go` | AC-2 | |
| `TestCheckAdmitsRevertOnFunctionalAndInteropCarriers` | `internal/le/rfc/check_test.go` | AC-3 | |
| `TestCheckAdmitsRevertOnUnmutatableProducer` | `internal/le/rfc/check_test.go` | AC-4, build constraint (`//go:build`, `_linux.go`) and `.gomuignore` | |
| `TestCheckGrandfathersUntouchedRevertRecords` | `internal/le/rfc/check_test.go` | AC-5 | |
| `TestOwedMessageNamesOnlyMutantForUnitCarrier` | `internal/le/rfc/check_test.go` | AC-6 | |
| `TestCheckPrintsDiscriminationRouteMix` | `internal/le/rfc/check_test.go` | AC-7, counts against a fixture with every route and carrier | |
| `TestDiscriminateStemListsUpgradeOwed` | `internal/le/rfc/discriminate_test.go` | AC-8 | |
| `TestRenderLedgerPerRFCRouteTable` | `internal/le/rfc/render_ledger_test.go` | AC-9 | |
| `TestDiscriminateRecordRefusesUnreproducibleRed` | `internal/le/rfc/discriminate_action_test.go` | AC-10 | |
| `TestMutantProducerIsTheEnclosingFunction` | `internal/le/rfc/discriminate_action_test.go` | AC-11, A-3 | |
| `TestDiscriminateUpgradeProposesForRevertRecords` | `internal/le/rfc/discriminate_test.go` | AC-12, including `no targeted mutant` | |
| `TestMutantRecordReplacesRevertOnSameCover` | `internal/le/rfc/discriminate_action_test.go` | AC-13 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| mutant selector ordinal `#n` | 1 to the number of mutants at that position | the last mutant gomu reports at the position | 0 | one past the last |
| broken confirmation runs (`mutant` route) | 2 consecutive red runs naming the unit | 2 of 2 red | 1 red then 1 green (refused as non-reproducible) | N-A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `rfc selftest` rows for the route ratchet | `internal/le/rfc/selftest_state.go` fixtures, run by `./le rfc selftest` | an author commits a revert proof on a mutatable unit test and the gate refuses it; a `.ci` revert proof and an unmutatable-producer unit revert pass | |

## Subsystems changed

- `internal/le/rfc` - shared mutatable-producer predicate (with build-constraint & platform-suffix check), change-scoped route ratchet and downgrade refusal, 2-run mutant reproducibility check, route-mix & upgrade-backlog reporting (`check`, `discriminate`, `update`), `upgrade` switch on `discriminate` proposer, and `selftest` fixtures
- `standards/rfc/discrimination` - pilot upgrade of `rfc7606` (94 mutatable unit reverts) to `route: mutant` and orphan cleanup
- `docs/contributing` - document the route ratchet, shared mutatable-producer predicate, 2-run mutant reproducibility, `upgrade` proposer mode, and per-package gomu command (`rfc-conformance-gates.md`, `testing.md`)
- `ai/rules/points/rfc-compliance` - update the discrimination-record directive to require `route: mutant` where gomu can mutate the unit producer (and regenerate `CORE.md`/`TRIGGERS.md` via `./le ai rules update condensed`)

### Public Pages

| Page | Class | Phase | Why |
|------|-------|-------|-----|
| `docs/contributing/rfc-conformance-gates.md` | contributor doc | Phase 5 (Docs and rule) | Documents the discrimination route ratchet, route-mix breakdown, 2-run reproducibility, and `upgrade` proposer mode |
| `docs/contributing/testing.md` | contributor doc | Phase 5 (Docs and rule) | Documents the per-package gomu invocation used by the upgrade proposer |
| `standards/rfc/discrimination/README.md` | artifact contract | Phase 5 (Docs and rule) | Documents the mutatable-unit `mutant` route requirement |

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | le tooling |
| YANG validation constraints | N-A | no YANG |
| YANG custom validators | N-A | no YANG |
| CLI commands/flags | Yes | `upgrade` keyword on `./le rfc discriminate`, `internal/le/rfc/actions.go` |
| CLI grammar (keyword before value) | Yes | `upgrade` is a bare keyword after `report <path>`; `ai/rules/cli.md` |
| Editor autocomplete | N-A | le action |
| Functional test for new RPC/API | N-A | no RPC; `./le rfc selftest` fixtures |
| Pipe completeness | N-A | le action output, not the ze CLI |
| Env var registration | N-A | none |
| Doctor check for runtime dependencies | N-A | gomu is vendored and runs through `go run` |
| Prometheus counters/metrics | N-A | none |
| BGP family surface (new SAFI / capability / attribute) | N-A | none |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature? | No | tooling |
| 2 | Config syntax changed? | No | - |
| 3 | CLI command added/changed? | No | the ze CLI is untouched |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | No | - |
| 6 | Has a user guide page? | No | - |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | No | - |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | the pilot changes proofs for rfc7606 and rfc4271; `ai/RFC-REQUIREMENTS.md` regenerated |
| 10 | Test infrastructure changed? | Yes | `docs/contributing/rfc-conformance-gates.md`, `docs/contributing/testing.md`, `standards/rfc/discrimination/README.md` |
| 11 | Affects daemon comparison? | No | - |
| 12 | Internal architecture changed? | No | `docs/architecture/core-design.md` checked, see Files to Modify |
| 13 | Route metadata keys added/changed? | No | - |
| 14 | Prometheus counters added/changed? | No | - |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | - |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | run `./le spec citation anchors spec plan/release/validation/spec-rfc-evidence-strength-1-targeted-mutant-ratchet.md` at implementation start; `docs/architecture/core-design.md` and `docs/contributing/rfc-conformance-gates.md` are declared |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | the `discriminate-record` command lines in `docs/contributing/rfc-conformance-gates.md` |

## Design presentation

### What changes

This spec closes the route gap on Go unit-carrier RFC discrimination proofs. Today `./le rfc record` accepts `route revert` (whole-function panic halt) even when `gomu` can mutate statements inside the producer, and `./le rfc check` lets new or downgraded `revert` records pass on mutatable unit carriers. With this change:

1. One shared mutatable-producer predicate (`gomuCanBreak` extended to exclude Go build-constrained and platform-suffixed files such as `_linux.go`, alongside `.gomuignore`) drives both the escape refusal and the new route ratchet.
2. `./le rfc check` refuses any tip-commit added or changed `revert` record on a mutatable unit carrier, and refuses downgrading any `HEAD^`/`HEAD` `mutant` record to `revert`; `./le rfc record` refuses `route revert` on a mutatable unit carrier before running. Untouched grandfathered `revert` records, unmutatable unit producers, and `.ci`/interop carriers stay admitted.
3. `./le rfc record` runs a second broken pass under the same overlay for `route mutant` and refuses flaky reds.
4. `./le rfc check`, `./le rfc discriminate`, and `./le rfc update` report the full route mix and `upgrade backlog`, and `./le rfc discriminate stem <stem> report <path> upgrade` proposes KILLED covered mutants for existing `revert`-proven unit tags.
5. A pilot upgrade converts `rfc7606` (94 mutatable unit reverts, led by `applyRFC7606` and `ValidateUpdateRFC7606Peer`) to `route mutant` and records per-package cost and no-candidate rate to schedule Spec 2 (`rfc4271` first).

### Before and after

Before:
- `./le rfc check` prints `discrimination: 8968 proven (2176 mutant, 6792 revert), 0 owed, 19 escaped` with no upgrade backlog and admits new `revert` records on mutatable unit tests.
- `./le rfc discriminate stem rfc7606 report gomu.json` proposes mutants only for unproven tags, leaving existing `revert` records without upgrade candidates.
- `./le rfc record ... route mutant` trusts a single broken run.

After:
- `./le rfc check` prints `discrimination: 8968 proven (2176 mutant, 6336 revert unit mutatable, 364 revert unit not mutatable, 83 revert functional, 9 revert interop), 0 owed, 19 escaped; upgrade backlog: 6336`, and refuses any new/changed `revert` record on a mutatable unit carrier or any `mutant` -> `revert` downgrade.
- `./le rfc discriminate stem rfc7606 report gomu.json upgrade` lists all mutatable `revert`-proven units with ranked KILLED covered mutant candidates (or flags `no targeted mutant`).
- `./le rfc record ... route mutant` requires two consecutive reproducible red runs under the same overlay before writing the record.

### Alternatives set aside

- **Refusing all 6,336 grandfathered `revert` records at once:** Rejected because it reds every concurrent session over standing debt; `docs/contributing/rfc-conformance-gates.md` establishes change-scoped ratchets with published backlogs.
- **Mechanical claim-symbol overlap refusal on new `mutant` records (D-2 option b):** Rejected because legitimate operator mutants (`==` -> `!=`, `<` -> `<=`, `true` -> `false`) contain zero identifiers in `original`/`mutated`, causing false refusals, while matching against the producer function name lets any line in a 64-RID producer match any claim naming the RFC.
- **Extending `mutant` to `.ci` carriers inside Spec 1 (D-3 option b):** Set aside as optional later work; `.ci` and interop carriers already pin a single assertion via `citation`.
- **Piloting both `rfc7606` and `rfc4271` (357 records) before landing the ratchet:** Set aside because the pilot grew 10x since September; piloting `rfc7606` (94 records, including top producer `applyRFC7606`) yields full cost and no-candidate measurements so the ratchet lands promptly and Spec 2 starts immediately with `rfc4271` (263 records).

### Documents departed from

none

### Choices for Thomas

All open choices answered by Thomas on 2026-12-26:
- **D-2 (Targeting check):** Enclosing producer function (`functionAtLine`) + reproducible 2-run red; keep claim-symbol overlap as proposer ranking only.
- **Pilot scope (AC-14):** Pilot `rfc7606` (94 mutatable unit reverts) in Spec 1, then start Spec 2 with `rfc4271` (263).
- **D-3 (`.ci` and interop carriers):** Keep `route revert` with `citation` for `.ci` and interop carriers in Spec 1.
- **D-4 (Unit killing no targeted mutant):** Already settled by `ai/META-DECISIONS.md` ("Test changes"): strengthen the test with independent `ze-test-judge` approval (`./le rfc approve` -> `RFC-approved:` trailer).

## Implementation Steps

1. **Phase: Wiring** -- shared mutatable-producer predicate (including build-constraint & platform-suffix checks), route-mix breakdown, and initial failing tests
   - Tests: `TestCheckPrintsDiscriminationRouteMix`, `TestCheckRefusesNewRevertOnMutatableUnit` (red)
   - Verify: summary line prints the full route mix and upgrade backlog; refusal test fails before the ratchet lands
2. **Phase: Route ratchet** -- AC-1 to AC-6
   - Tests: `TestCheckRefusesNewRevertOnMutatableUnit`, `TestRecordRefusesRevertOnMutatableUnit`, `TestCheckRefusesMutantDowngradedToRevert`, `TestCheckAdmitsRevertOnFunctionalAndInteropCarriers`, `TestCheckAdmitsRevertOnUnmutatableProducer`, `TestCheckGrandfathersUntouchedRevertRecords`, `TestOwedMessageNamesOnlyMutantForUnitCarrier`, plus `selftest_state.go` fixtures
   - Verify: red, then green; `./le rfc check` on this checkout keeps its exit code (AC-5)
3. **Phase: Recorder** -- AC-10, AC-11, AC-13 and A-3
   - Tests: `TestDiscriminateRecordRefusesUnreproducibleRed`, `TestMutantRecordReplacesRevertOnSameCover`, `TestMutantProducerIsTheEnclosingFunction`
4. **Phase: Proposer and reports** -- AC-8, AC-9, AC-12
   - Tests: `TestDiscriminateStemListsUpgradeOwed`, `TestRenderLedgerPerRFCRouteTable`, `TestDiscriminateUpgradeProposesForRevertRecords`
5. **Phase: Docs and rule** -- update `docs/contributing/rfc-conformance-gates.md`, `docs/contributing/testing.md`, `standards/rfc/discrimination/README.md`, and `ai/rules/points/rfc-compliance/`, then run `./le ai rules update condensed`
6. **Phase: Pilot** -- AC-14, AC-15
   - Clean up removable orphan records if any; run gomu per producer package for `rfc7606`, propose with `upgrade`, record all 94 mutatable unit reverts as `mutant` (strengthening any weak test via `ze-test-judge` approval under D-4), and record wall-clock per package/record and no-candidate rate in Design Insights for Spec 2

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | every AC-N has an implementation site |
| Correctness | the route rule reads the same `gomuCanBreak` predicate as the escape refusal, with no second copy of the `.gomuignore` read |
| Correctness | the route rule judges only covers whose record changed between `HEAD^` and the tip; a grandfathered record never refuses |
| Correctness | an unreadable baseline prints that it judged nothing, on its own line, and is never green by silence |
| Naming | the summary line uses the route names from `rfc.go` verbatim |
| Rule: `ai/rules/principles.md` | a zero route count is printed only when the verdicts were read; a failed read is an error |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Route ratchet | `TestCheckRefusesNewRevertOnMutatableUnit` passes; `./le rfc selftest` row present |
| Route mix on the gate | `./le rfc check` output line, compared with a `jq` count |
| Pilot | `jq` over `standards/rfc/discrimination/rfc7606.json` and `rfc4271.json` shows no revert record on a mutatable unit carrier outside the D-4 finding list |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail-open guard | the route rule must not answer "admitted" when the producer file cannot be read; that case is a refusal naming the unreadable file |
| Hand-written record | a record written without `discriminate-record` still meets the route rule, because the rule runs in `./le rfc check` |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Pilot unit kills no targeted mutant | D-4; never keep the revert record silently and never weaken the claim to fit |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The escape refusal already encodes "a break can be generated for this producer". The route rule is the same fact applied to the weaker proof route, so it reuses `judgeProducerMutability` in `internal/le/rfc/discriminate_escape.go` rather than restating `.gomuignore` or build-constraint detection.
- **Pilot measurements (`rfc7606`, 2026-12-26 — 93 mutatable unit reverts + 1 stale removable orphan + 4 other removable orphans):**
  - **Outcome:** `93/93` mutatable unit reverts upgraded to verified `route: mutant` (`rfc7606` moved from `44 mutant, 93 revert unit mutatable, 6 revert functional` to `137 mutant, 0 revert unit mutatable, 6 revert functional; upgrade backlog: 0`). Global upgrade backlog dropped from `6,327` to `6,234`, and `discrimination-removable` dropped from `5` to `0`.
  - **D-4 weak-test / no-candidate rate:** `0/93` (`0.0%`) on `rfc7606` — every tagged unit reproducibly killed a clause-targeted single-line mutation across 2 consecutive broken runs under the same Go `-overlay`.
  - **Whole-file `gomu` cost:** `internal/core/bgp/attribute/flags_spec.go` (`87` mutants, `50` killed) took `34.8s` (`0.40s/mutant`); `internal/component/bgp/wireu/aspath_slot.go` (`494` mutants, `152` killed) took `426.9s` (`0.86s/mutant`); `internal/component/bgp/message/attr_discard.go` (`542` mutants, `267` killed, even with `-- -run '^TestApplyAttrDiscard'`) took `478.0s` (`0.88s/mutant`). Recompiling the package test binary dominates cost.
  - **Cross-package `gomu` blind spot:** `internal/component/bgp/wireu/aspath_slot.go::recordAggregatorDiscard` had `0` KILLED mutants in `gomu`'s `wireu` report because its RFC 7606 unit tests live in `internal/component/bgp/reactor`, which `gomu` does not run when mutating `wireu`. Both `bgp/reactor` tests reproducibly killed targeted mutations of `ASPathEdit.recordAggregatorDiscard` under `./le rfc record`.
  - **Proposer coverage cost:** `./le rfc discriminate stem rfc7606 report <single-file-gomu.json> upgrade` took `244.5s` for `93` units (`~2.6s/unit`) because it collects per-unit coverage for all `upgradeOwed` units in the stem; single-RID `id <ID>` took `26.6s` (2 units) and `83.7s` (6 units). Combining package reports into one JSON per stem avoids repeating coverage walks.
  - **Recorder cost (with 2-run reproducibility check):** `~2–6s/record` in `internal/component/bgp/message`, `~18–25s/record` in `internal/component/bgp/reactor`, averaging **`~8–11s/record`** overall (`85` records in `663.1s` = `7.8s/record`). For Spec 2, clause-targeted mutant reports observed via `./le rfc record` (or combined `gomu` reports on smaller packages) keep throughput ~300–450 records/hour instead of spending 20–40 min per large file in exhaustive `gomu`.

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Change-scoped route rule plus a published backlog | Refuse every revert record at once | 1559 grandfathered records would red the tree; the repository's rule is that a ratchet over standing debt gets removed rather than obeyed |
| Keep `revert` with citation for `.ci` and interop (D-3 a) | Refuse revert everywhere | no generated break reaches those carriers today; the citation already ties the red to one assertion |
| Replace a revert record in place on upgrade | Keep both records | `mergeDiscrimination` already keys on the cover, and two records for one cover are refused as a duplicate |
| A second observation run for every new mutant record | Trust one red | a flaky red is the cheapest false proof, and the second run costs one test execution |

## Known Limitations

- The 1559 grandfathered records outside the pilot are child 2.
- The mutant route for `.ci` carriers (D-3 b) is not in this child. If the owner chooses it, it is its own spec in `plan/pre-release/`.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `reference-checked-claim-unchecked.md` | 2026-10-26 | `./le rfc record` has no statement-level break route; `revert` proves only function dependence |
| `help-text-describes-superseded-behaviour.md` | 2026-11-04 | `rfc discriminate report` help calls its existing mutant-report input an output path |
| `reference-checked-claim-unchecked.md` | 2026-11-06 | panic breaks on RFC1661-2-1, 3.6-3, 5.7-1, 3.5-3 and RFC2918-4-3 prove reachability only |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Files to Modify names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] `./le verify worktree` passes. It runs every stage against a COMMIT in a throwaway worktree, which is the pre-commit gate (`ai/rules/git-safety.md`)
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior (N-A: tooling; `./le rfc selftest` fixtures instead)
- [ ] Interop tests for protocol features (N-A: no protocol behavior changes)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/session/review.go`
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove plan/release/validation/spec-rfc-evidence-strength-1-targeted-mutant-ratchet.md` only

---

## Implementation Summary

### What Was Implemented
- **Shared mutatable-producer predicate (`internal/le/rfc/discriminate_escape.go`):** Added typed `producerMutability` (`producerMutabilityUnspecified`, `producerMutatable`, `producerNotMutatable`, `producerUnreadable`), `judgeProducerMutability`, and `fileHasBuildConstraint` (detecting `//go:build`, `// +build`, and GOOS/GOARCH filename suffixes via `platformsBuilding` and `constraintFreePlatform`, plus `.gomuignore` via `gomuIgnores`). Reused across `escapeCheck.gomuCanBreak`, `discriminationRouteRefusal`, `refuseMutatableUnitRevert`, `discriminationRouteMix`, and `isUpgradeOwedRevert`.
- **Change-scoped route ratchet and monotonicity guard (`internal/le/rfc/check_baseline.go`, `check_ratchets.go`, `discriminate_action.go`, `selftest_core.go`, `selftest_state.go`):** Added `baselineDiscriminationRecords` and `provingCoverSet` to load full `HEAD` and `HEAD^` discrimination records. Extended `checkDiscriminationRatchet` with `discriminationRouteRefusal` and `discriminationRecordChanged` to refuse new or changed `route: revert` records since `HEAD^` on mutatable or unreadable Go unit producers (AC-1), refuse downgrading any `HEAD^` or `HEAD` `mutant` cover to `revert` (AC-2), preserve `.ci`/interop reverts with citations (AC-3), unmutatable unit producers (AC-4), and untouched grandfathered reverts (AC-5), and update `proofRouteFor` to direct unit carriers to `route mutant` (AC-6). Added `refuseMutatableUnitRevert` in `recordDiscrimination` to fail closed before running observations, and wired 4 selftest rows via `discriminationRouteRatchetSelftestRows` into `runDiscriminationSelftest`.
- **Recorder 2-run reproducibility (`internal/le/rfc/discriminate_observe.go`):** Added `executeBroken`, `confirmMutantRed`, `disagreementOutcome`, and test seam `observationRunner.runBroken` so `observationRunner.requireRed` executes a second broken pass under the same Go `-overlay` on `route mutant` and refuses flaky reds without writing an artifact (AC-10). Confirmed `mutantBreak` / `functionAtLine` enclosing-function producer resolution (AC-11, A-3) and `mergeDiscrimination` in-place replacement of prior `revert` covers (AC-13).
- **Route-mix reporting, upgrade backlog, and upgrade-mode proposer (`internal/le/rfc/check.go`, `discriminate.go`, `discriminate_propose.go`, `actions.go`, `sections.go`):** Added `DiscriminationRouteMix` and `discriminationRouteMix`, additive zero-rendered `CheckReport` fields, `discrimination route mix:` and `DiscriminationRouteBaseline` output in `CheckReport.Text` (AC-7); `route-mix`, `upgrade-owed`, `no-targeted-mutant`, and `discriminationStatus.Text()` on `./le rfc discriminate` (AC-8); `keyUpgrade` (`upgrade` switch) in `actions.go`, `discriminateAnswer`, `discriminationStatusFor`, `upgradeTagsFor`, `noTargetedMutantRecords`, `filterRecordsWithoutOSMet`, `proposeBreaks`, `textuallyApplicable`, and `newProposeCoverage` (AC-12); and the 5-column per-RFC table (`discriminationRFCRow`, `discriminationRFCRows`, `discriminationVerdictStem`) under `## Claim discrimination` in `renderDiscrimination` (AC-9).
- **Docs, rules, and Phase 6 pilot (`docs/contributing/rfc-conformance-gates.md`, `docs/contributing/testing.md`, `standards/rfc/discrimination/README.md`, `ai/rules/points/rfc-compliance/directives/prove-a-new-tag-discriminates-its-claim.md`, `ai/rules/rfc-compliance.md`, `ai/rules/CORE.md`, `standards/rfc/discrimination/`):** Updated all contributor docs and the `rfc-compliance` rule (regenerated via `./le ai rules update render` and `./le ai rules update condensed`), upgraded all `93/93` mutatable Go unit `revert` records in `rfc7606` across 42 files to verified `route: mutant` records (`0/93` required D-4 strengthening; 6 `.ci` reverts preserved with valid citations; AC-14), and removed all 5 removable orphan records across `rfc7606` (`RFC7606-4-2.json`), `rfc1334` (`RFC1334-x-1.json`), `rfc1661` (`RFC1661-6.1-1.json`), `rfc5176` (`RFC5176-3.3-1.json`), and `rfc9568` (`RFC9568-7.2-5.json`) (AC-15).
- **Citation cleanup (`plan/release/validation/spec-rfc-evidence-strength-0-umbrella.md`, `plan/release/validation/spec-rfc-evidence-strength-2-revert-upgrade-burndown.md`):** Repointed both sibling spec citations to bare stem `spec-rfc-evidence-strength-1-targeted-mutant-ratchet` and `docs/contributing/rfc-conformance-gates.md`, and recorded the post-pilot baseline (`6,234` remaining mutatable unit reverts, `rfc4271` first) in Spec 2.

### Bugs Found/Fixed
- **Unparsed `unitImports` error silently ignored in `internal/le/rfc/discriminate_escape.go`:** Fixed `escapeCheck.unitImports` to return `(bool, error)` so `escapeCheck.producerOutOfReach` fails closed when a unit test file cannot be parsed instead of silently treating a parse error as unreachable.
- **Non-KILLED mutants processed before filtering in `internal/le/rfc/discriminate_propose.go`:** Added early `!mutant.Killed` skip in `textuallyApplicable` so non-KILLED `gomu` entries skip unnecessary source reads and producer lookups; pinned by `TestDiscriminateUpgradeProposesForRevertRecords`.

### Documentation Updates
- `docs/contributing/rfc-conformance-gates.md` (commit `8417407344`): documented the change-scoped route ratchet, `mutant` -> `revert` downgrade refusal, shared `judgeProducerMutability` / `fileHasBuildConstraint` predicate, `discrimination route mix:` and `upgrade backlog` (13 always-rendered `discrimination-*` JSON keys), `DiscriminationRouteBaseline`, `route-mix` / `upgrade owed` / `upgrade` proposer mode (`no targeted mutant`), 5-column per-RFC route table on `ai/RFC-REQUIREMENTS.md`, 2-run `route mutant` reproducibility (`observeBreaks`), and per-package `gomu` invocation. Source anchors updated for `check.go`, `check_ratchets.go`, `check_baseline.go`, `discriminate.go`, `discriminate_action.go`, `discriminate_observe.go`, `discriminate_propose.go`, `discriminate_escape.go`, and `sections.go`.
- `docs/contributing/testing.md` (commit `8417407344`): added per-package `gomu` command, `./le rfc discriminate stem <stem> report <path> upgrade`, and 2-run reproducibility note under "Mutation tests (gomu)", anchored to `internal/le/rfc/discriminate_propose.go` (`loadGomuReport`, `proposeBreaks`).
- `standards/rfc/discrimination/README.md` (commit `8417407344`): documented the mutatable-unit `mutant` route ratchet, `mutant` -> `revert` downgrade refusal, shared `judgeProducerMutability` / `fileHasBuildConstraint` predicate, 2-run reproducibility, in-place replacement of `revert`, and `upgrade` proposer mode.
- `ai/rules/points/rfc-compliance/directives/prove-a-new-tag-discriminates-its-claim.md` (and regenerated `ai/rules/rfc-compliance.md` and `ai/rules/CORE.md`, commit `8417407344`): updated MUST directive for `route mutant` on mutatable Go unit carriers and monotonicity against `revert` downgrade.
- `./le doc check all`: passed every stage touching Spec 1 (`Source anchors`, `Rules render`, `Rules round trip`, `Rules gate map`, `Rule format`, `Rules digest`, `Discovery indexes`, `Documentation hierarchy`, `Documentation coverage`); unrelated failures in the shared checkout (`internal/component/plugin/dispatch` compile error in `doc-drift`, 2 pre-existing `CAPTURE UNRESOLVED` journal rows, 4 `ai/digests/*.md` links to untracked `ai/PACKAGE-MAP.md`) are outside Spec 1.
- Public pages: all three rows of `### Public Pages` (`docs/contributing/rfc-conformance-gates.md`, `docs/contributing/testing.md`, `standards/rfc/discrimination/README.md`) landed in commit `8417407344`; `git grep 'internal/le/rfc' features/ website/` found zero `features/` declarations and only one blog post (`website/blog/posts/the-proof-is-the-expensive-part.md`) whose general description remains accurate. `./le doc pages list` is queued in Owed commands for the main thread (sandbox blocked `../wiki/.git`).
- Wiki pages left behind: none expected (contributor/tooling docs only; main thread confirms via `./le doc pages list` and Commit B `wiki=` output).

### Deviations from Plan
- **Pilot scope narrowed from `rfc7606` + `rfc4271` (357 records) to `rfc7606` (93 mutatable unit reverts + 1 stale removable orphan):** Approved by owner ruling on 2026-12-26 (`AC-14`) after the corpus grew 10x from September 2026; `rfc4271` (`263` mutatable unit reverts) is scheduled as the first tranche of `plan/release/validation/spec-rfc-evidence-strength-2-revert-upgrade-burndown.md`.
- **Targeting check (D-2):** Owner ruling on 2026-12-26 selected enclosing producer function (`functionAtLine`) plus 2-run reproducibility (`confirmMutantRed`) rather than a mechanical claim-symbol overlap refusal, avoiding false refusals on operator mutants (`==` -> `!=`); claim-symbol overlap remains the proposer ranking signal.
- **Unit-carrier `rfc7606` count refined from 94 to 93:** One of the 94 pre-pilot `rfc7606` records (`RFC7606-4-2` positive on `TestRFC7606SystematicLengthCorruption`) was a removable orphan whose positive tag no longer existed in `internal/component/bgp/message/rfc7606_test.go`; it was removed under AC-15 and all 93 live mutatable unit reverts were upgraded to `route: mutant`.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| 1. Route ratchet refusing new/changed `revert` on mutatable unit carriers and `mutant` -> `revert` downgrades | Done | `internal/le/rfc/discriminate_escape.go` (`judgeProducerMutability`, `fileHasBuildConstraint`), `internal/le/rfc/check_ratchets.go` (`discriminationRouteRefusal`, `discriminationRecordChanged`), `internal/le/rfc/check_baseline.go` (`baselineDiscriminationRecords`), `internal/le/rfc/discriminate_action.go` (`refuseMutatableUnitRevert`) | Shared predicate across gate, escape check, recorder, and route mix |
| 2. Targeting check on new `mutant` records (owner ruling D-2: enclosing producer + 2-run reproducibility) | Done | `internal/le/rfc/discriminate_action.go` (`mutantBreak`), `internal/le/rfc/discriminate_propose.go` (`functionAtLine`), `internal/le/rfc/discriminate_observe.go` (`requireRed`, `confirmMutantRed`, `disagreementOutcome`) | Runs two consecutive broken passes under the same `-overlay` |
| 3. Route mix and upgrade backlog on `./le rfc check`, `./le rfc discriminate`, and `ai/RFC-REQUIREMENTS.md` | Done | `internal/le/rfc/check.go` (`CheckReport`, `CheckReport.Text`), `internal/le/rfc/discriminate.go` (`DiscriminationRouteMix`, `discriminationRouteMix`, `discriminationStatus.Text`), `internal/le/rfc/sections.go` (`renderDiscrimination`, `discriminationRFCRows`) | Zero-rendered JSON and text counts; 5-column per-RFC table preserves `collect_rfc.go` 9-column rollup regex |
| 4. Upgrade mode for proposer offering KILLED covered mutants for mutatable-unit `revert` records | Done | `internal/le/rfc/actions.go` (`discriminateAnswer`, `keyUpgrade`), `internal/le/rfc/discriminate.go` (`discriminationStatusFor`, `upgradeTagsFor`, `noTargetedMutantRecords`), `internal/le/rfc/discriminate_propose.go` (`proposeBreaks`, `textuallyApplicable`) | Refuses `upgrade` without `report <path>`; lists zero-candidate units under `no targeted mutant` |
| 5. Pilot upgrade of `rfc7606` and empirical cost / D-4 measurement for Spec 2 | Done | `standards/rfc/discrimination/rfc7606/*.json` (42 files, 93 records upgraded + 1 orphan removed), 4 orphan files cleaned (`rfc1334`, `rfc1661`, `rfc5176`, `rfc9568`), `Design Insights` in this spec and `plan/release/validation/spec-rfc-evidence-strength-2-revert-upgrade-burndown.md` | `rfc7606`: `137 mutant`, `0 revert unit mutatable`, `6 revert functional`; `0/93` D-4 rate; `~8–11s/record` average |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestCheckRefusesNewRevertOnMutatableUnit` (`internal/le/rfc/check_test.go`), `TestRecordRefusesRevertOnMutatableUnit` (`internal/le/rfc/discriminate_action_test.go`), `discrimination/route-ratchet-refuses-mutatable-unit-revert` (`internal/le/rfc/selftest_state.go`) | Gate and recorder both refuse mutatable and unreadable Go unit producers |
| AC-2 | Done | `TestCheckRefusesMutantDowngradedToRevert` (`internal/le/rfc/check_test.go`), `discrimination/route-ratchet-refuses-mutant-downgrade` (`internal/le/rfc/selftest_state.go`) | Checks both `HEAD^` and `HEAD` records for downgrade |
| AC-3 | Done | `TestCheckAdmitsRevertOnFunctionalAndInteropCarriers` (`internal/le/rfc/check_test.go`), `discrimination/route-ratchet-admits-non-unit-and-unmutatable-revert` (`internal/le/rfc/selftest_state.go`) | Preserves `.ci` and interop `revert` records with valid citations |
| AC-4 | Done | `TestCheckAdmitsRevertOnUnmutatableProducer` (`internal/le/rfc/check_test.go`), `discrimination/route-ratchet-admits-non-unit-and-unmutatable-revert` (`internal/le/rfc/selftest_state.go`) | Admits `//go:build`, `// +build`, `_linux.go`, and `.gomuignore` producers |
| AC-5 | Done | `TestCheckGrandfathersUntouchedRevertRecords` (`internal/le/rfc/check_test.go`), `discrimination/route-ratchet-grandfathers-untouched-revert` (`internal/le/rfc/selftest_state.go`) | Untouched `HEAD^` reverts remain verified and admitted |
| AC-6 | Done | `TestOwedMessageNamesOnlyMutantForUnitCarrier` (`internal/le/rfc/check_test.go`) | `proofRouteFor` directs unit carriers to `mutant` and `.ci`/interop to `revert` with citation |
| AC-7 | Done | `TestCheckPrintsDiscriminationRouteMix` (`internal/le/rfc/check_test.go`) | Zero-rendered `CheckReport` JSON keys and `discrimination route mix:` text line |
| AC-8 | Done | `TestDiscriminateStemListsUpgradeOwed` (`internal/le/rfc/discriminate_test.go`) | Prints `route mix:` and `upgrade owed:` in text and JSON |
| AC-9 | Done | `TestRenderLedgerPerRFCRouteTable` (`internal/le/rfc/render_ledger_test.go`) | 5-column per-RFC table sorted by `Revert upgradable` descending then stem ascending |
| AC-10 | Done | `TestDiscriminateRecordRefusesUnreproducibleRed` (`internal/le/rfc/discriminate_action_test.go`) | Refuses flaky second pass under same overlay without writing a record |
| AC-11 | Done | `TestMutantProducerIsTheEnclosingFunction` (`internal/le/rfc/discriminate_action_test.go`) | Confirms `functionAtLine` encloses mutated line; claim-symbol overlap remains proposer ranking |
| AC-12 | Done | `TestDiscriminateUpgradeProposesForRevertRecords` (`internal/le/rfc/discriminate_test.go`) | Proposes KILLED covered mutants for mutatable-unit reverts and reports `no targeted mutant` |
| AC-13 | Done | `TestMutantRecordReplacesRevertOnSameCover` (`internal/le/rfc/discriminate_action_test.go`) | `mergeDiscrimination` replaces prior `revert` on same cover while preserving sibling covers |
| AC-14 | Done | `standards/rfc/discrimination/rfc7606/*.json` (42 updated files; 137 `mutant`, 0 mutatable unit `revert`, 6 `.ci` `revert`) and `Design Insights` measurements | All `93/93` live mutatable unit reverts upgraded; `0/93` D-4 strengthening required |
| AC-15 | Done | Orphan removals in `RFC7606-4-2.json`, `RFC1334-x-1.json`, `RFC1661-6.1-1.json`, `RFC5176-3.3-1.json`, `RFC9568-7.2-5.json` | All 5 removable orphans verified absent from source tags and deleted (`0` remaining) |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestCheckRefusesNewRevertOnMutatableUnit` | Done | `internal/le/rfc/check_test.go` | AC-1 gate refusal + unreadable producer fail-closed |
| `TestRecordRefusesRevertOnMutatableUnit` | Done | `internal/le/rfc/discriminate_action_test.go` | AC-1 recorder refusal + AC-3/AC-4/unreadable |
| `TestCheckRefusesMutantDowngradedToRevert` | Done | `internal/le/rfc/check_test.go` | AC-2 |
| `TestCheckAdmitsRevertOnFunctionalAndInteropCarriers` | Done | `internal/le/rfc/check_test.go` | AC-3 |
| `TestCheckAdmitsRevertOnUnmutatableProducer` | Done | `internal/le/rfc/check_test.go` | AC-4 (`//go:build`, `_linux.go`, `.gomuignore`) |
| `TestCheckGrandfathersUntouchedRevertRecords` | Done | `internal/le/rfc/check_test.go` | AC-5 |
| `TestOwedMessageNamesOnlyMutantForUnitCarrier` | Done | `internal/le/rfc/check_test.go` | AC-6 |
| `TestCheckPrintsDiscriminationRouteMix` | Done | `internal/le/rfc/check_test.go` | AC-7 |
| `TestDiscriminateStemListsUpgradeOwed` | Done | `internal/le/rfc/discriminate_test.go` | AC-8 |
| `TestRenderLedgerPerRFCRouteTable` | Done | `internal/le/rfc/render_ledger_test.go` | AC-9 |
| `TestDiscriminateRecordRefusesUnreproducibleRed` | Done | `internal/le/rfc/discriminate_action_test.go` | AC-10 |
| `TestMutantProducerIsTheEnclosingFunction` | Done | `internal/le/rfc/discriminate_action_test.go` | AC-11, A-3 |
| `TestDiscriminateUpgradeProposesForRevertRecords` | Done | `internal/le/rfc/discriminate_test.go` | AC-12 |
| `TestMutantRecordReplacesRevertOnSameCover` | Done | `internal/le/rfc/discriminate_action_test.go` | AC-13 |
| `discriminationRouteRatchetSelftestRows` | Done | `internal/le/rfc/selftest_state.go`, `internal/le/rfc/selftest_core.go` | 4 selftest rows under `./le rfc selftest` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/le/rfc/{actions,check,check_baseline,check_ratchets,discriminate,discriminate_action,discriminate_escape,discriminate_observe,discriminate_propose,sections,selftest_core,selftest_state}.go` | Done | Landed in commit `8417407344` |
| `internal/le/rfc/{check_test,discriminate_action_test,discriminate_test,render_ledger_test}.go` | Done | Landed in commit `8417407344` |
| `docs/contributing/rfc-conformance-gates.md`, `docs/contributing/testing.md`, `standards/rfc/discrimination/README.md`, `ai/rules/points/rfc-compliance/directives/prove-a-new-tag-discriminates-its-claim.md`, `ai/rules/rfc-compliance.md`, `ai/rules/CORE.md` | Done | Landed in commit `8417407344` |
| `standards/rfc/discrimination/rfc7606/*.json` (42 files) and 4 orphan-cleaned files (`rfc1334`, `rfc1661`, `rfc5176`, `rfc9568`) | Done | Uncommitted Phase 6 artifacts for Commit A |
| `plan/release/validation/spec-rfc-evidence-strength-0-umbrella.md`, `plan/release/validation/spec-rfc-evidence-strength-2-revert-upgrade-burndown.md` | Done | Citer cleanup and Spec 2 post-pilot handoff for Commit A |

### Audit Summary
- **Total items:** 20 (5 Task items + 15 ACs; 15 tests across 4 unit test files + selftest)
- **Done:** 20
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 3 (recorded in Deviations: D-2 ruling, AC-14 `rfc7606`-only pilot ruling, 93 live + 1 orphan count)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| 1. Route ratchet refusing new/changed `revert` on mutatable unit carriers and `mutant` -> `revert` downgrades | Unit tests + `./le rfc selftest` | `TestCheckRefusesNewRevertOnMutatableUnit`, `TestRecordRefusesRevertOnMutatableUnit`, `TestCheckRefusesMutantDowngradedToRevert`, `TestCheckAdmitsRevertOnFunctionalAndInteropCarriers`, `TestCheckAdmitsRevertOnUnmutatableProducer`, `TestCheckGrandfathersUntouchedRevertRecords`, `TestOwedMessageNamesOnlyMutantForUnitCarrier`, and 4 `discrimination/route-ratchet-*` selftest rows (run in commit `8417407344` and queued in main-thread Owed commands) |
| 2. Targeting check on new `mutant` records (enclosing producer + 2-run reproducibility) | Unit tests + live pilot observations | `TestMutantProducerIsTheEnclosingFunction` and `TestDiscriminateRecordRefusesUnreproducibleRed`, plus 93 live two-pass reproducible `./le rfc record ... route mutant` upgrades across `rfc7606` |
| 3. Route mix and upgrade backlog on `./le rfc check`, `./le rfc discriminate`, and `ai/RFC-REQUIREMENTS.md` | Unit tests + live CLI output | `TestCheckPrintsDiscriminationRouteMix`, `TestDiscriminateStemListsUpgradeOwed`, `TestRenderLedgerPerRFCRouteTable`, plus main-thread `./le rfc check`, `./le rfc discriminate stem rfc7606`, and `./le rfc update` verification |
| 4. Upgrade mode for proposer on existing mutatable-unit `revert` records | Unit test + pilot run | `TestDiscriminateUpgradeProposesForRevertRecords` (exercises `Answer` CLI dispatch, KILLED filtering, `no targeted mutant`, and refusal without `report`), plus live `./le rfc discriminate stem rfc7606 report ... upgrade` run recorded in Design Insights |
| 5. Pilot upgrade of `rfc7606` and empirical cost / D-4 measurements for Spec 2 | Artifact audit + empirical timings | `standards/rfc/discrimination/rfc7606/*.json` holds `137 mutant`, `0` mutatable unit `revert`, `6` `.ci` `revert`, and `0` removable orphans (`5` orphans removed across 5 stems); `0/93` D-4 strengthening rate and `~8–11s/record` throughput documented in Design Insights and copied to Spec 2 |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Burn-down of the remaining `6,234` grandfathered mutatable Go unit `revert` records (starting with `rfc4271`'s `263` mutatable unit reverts, moved out of the Spec 1 pilot by 2026-12-26 owner ruling) and reconciliation of the 43 records naming deleted producer files | Out of scope for the ratchet + `rfc7606` pilot child; scheduled as dedicated burn-down using Spec 1's tooling and empirical measurements | `plan/release/validation/spec-rfc-evidence-strength-2-revert-upgrade-burndown.md` |
| Optional future extension of `route: mutant` to `.ci` functional carriers (D-3 option b) | Owner ruling D-3 (2026-12-26) kept `.ci` and interop carriers on `route: revert` with `citation` in Spec 1 | `plan/release/validation/spec-rfc-evidence-strength-0-umbrella.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/rfc-evidence-strength-1-targeted-mutant-ratchet-7ac6227b-0a8b-4039-926e-a224b10d7773.md` |
| `./le spec review check` | clean (71 files: all 22 non-spec files from commit `8417407344` plus all 49 files of Commit A) |
| Rounds | 1 |
| Reviewer lenses used | 3 lenses (independent closing agent): logic+wiring+security+edge-cases+guards, Ze Go style (all 7 questions + `./le go style check`), spec-completeness+design-documents (all 9 cited sections) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none | - | 0 BLOCKER, 0 ISSUE across Phases 1–6 (commit `8417407344` + 46 Phase 6 discrimination JSON files + 2 citer-updated sibling specs); `./le repo check`, `./le test weakened check`, `./le go style check` (16 Go files), and `./le doc check all` (for all Spec 1 files) all clean | - | - |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/le/rfc/{actions,check,check_baseline,check_ratchets,discriminate,discriminate_action,discriminate_escape,discriminate_observe,discriminate_propose,sections,selftest_core,selftest_state}.go` and 4 `*_test.go` files | Yes | `git show --stat 8417407344` (23 files) and `./le go style check` over all 16 Go files exited 0 (`go style: OK`) |
| `docs/contributing/rfc-conformance-gates.md`, `docs/contributing/testing.md`, `standards/rfc/discrimination/README.md`, `ai/rules/points/rfc-compliance/directives/prove-a-new-tag-discriminates-its-claim.md`, `ai/rules/rfc-compliance.md`, `ai/rules/CORE.md` | Yes | `git show --stat 8417407344` + clean `git status --short` on all 22 landed files |
| `standards/rfc/discrimination/rfc7606/*.json` (42 modified files) and 4 orphan-cleaned files (`rfc1334/RFC1334-x-1.json`, `rfc1661/RFC1661-6.1-1.json`, `rfc5176/RFC5176-3.3-1.json`, `rfc9568/RFC9568-7.2-5.json`) | Yes | `git diff --stat -- standards/rfc/discrimination/` shows 46 files changed, 0 JSON/schema/duplicate errors; `rfc7606` holds 52 files, 143 records (`137 mutant`, `6` `.ci` `revert`, `0` mutatable unit `revert`) |
| `plan/release/validation/spec-rfc-evidence-strength-0-umbrella.md`, `plan/release/validation/spec-rfc-evidence-strength-2-revert-upgrade-burndown.md` | Yes | Updated to clear all tracked path citations of Spec 1; `git grep 'plan/release/validation/spec-rfc-evidence-strength-1-targeted-mutant-ratchet.md'` hits only Spec 1 itself |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | New/changed `revert` on mutatable or unreadable Go unit producer refused at gate and recorder | `discriminationRouteRefusal` (`check_ratchets.go`), `refuseMutatableUnitRevert` (`discriminate_action.go`), `judgeProducerMutability` (`discriminate_escape.go`); tested by `TestCheckRefusesNewRevertOnMutatableUnit` and `TestRecordRefusesRevertOnMutatableUnit` |
| AC-2 | Downgrade from `HEAD^`/`HEAD` `mutant` to `revert` refused | `discriminationRouteRefusal` checks `in.PriorRecords` and `in.HeadRecordDetails` (`check_ratchets.go`); tested by `TestCheckRefusesMutantDowngradedToRevert` |
| AC-3 | `.ci` and interop `revert` with valid `citation` admitted | `discriminationRouteRefusal` returns admitted when `carrier.Kind != kindUnit`; tested by `TestCheckAdmitsRevertOnFunctionalAndInteropCarriers` |
| AC-4 | Build-constrained (`//go:build`, `// +build`, `_linux.go`) and `.gomuignore` unit producers admitted | `fileHasBuildConstraint` and `gomuIgnores` in `judgeProducerMutability` (`discriminate_escape.go`); tested by `TestCheckAdmitsRevertOnUnmutatableProducer` |
| AC-5 | Untouched grandfathered `revert` records stay verified and admitted | `discriminationRecordChanged` in `check_ratchets.go`; tested by `TestCheckGrandfathersUntouchedRevertRecords` and verified via `./le rfc check` (owed command) |
| AC-6 | Owed Go unit tag directs only to `mutant` route and `./le rfc discriminate id <ID> report <gomu.json>` | `proofRouteFor` (`check_ratchets.go`); tested by `TestOwedMessageNamesOnlyMutantForUnitCarrier` |
| AC-7 | `./le rfc check` renders full route mix and `upgrade backlog` even at zero | `CheckReport` fields and `CheckReport.Text` (`check.go`); tested by `TestCheckPrintsDiscriminationRouteMix` |
| AC-8 | `./le rfc discriminate` prints `route mix` and `upgrade owed` in prose and JSON | `discriminationStatus.Text`, `discriminationStatusFor`, `isUpgradeOwedRevert` (`discriminate.go`); tested by `TestDiscriminateStemListsUpgradeOwed` |
| AC-9 | `./le rfc update` writes 5-column per-RFC route table sorted by `Revert upgradable` descending | `renderDiscrimination`, `discriminationRFCRows` (`sections.go`); tested by `TestRenderLedgerPerRFCRouteTable` |
| AC-10 | `./le rfc record ... route mutant` runs 2 broken passes under same overlay and refuses flaky reds | `observationRunner.requireRed`, `confirmMutantRed`, `disagreementOutcome` (`discriminate_observe.go`); tested by `TestDiscriminateRecordRefusesUnreproducibleRed` |
| AC-11 | `functionAtLine` resolves enclosing producer function; claim-symbol overlap stays proposer ranking | `mutantBreak` (`discriminate_action.go`), `functionAtLine` (`discriminate_propose.go`); tested by `TestMutantProducerIsTheEnclosingFunction` |
| AC-12 | `./le rfc discriminate ... report <path> upgrade` proposes KILLED covered mutants for mutatable unit reverts and lists `no targeted mutant` | `discriminateAnswer` (`actions.go`), `discriminationStatusFor`, `upgradeTagsFor`, `noTargetedMutantRecords` (`discriminate.go`), `proposeBreaks` (`discriminate_propose.go`); tested by `TestDiscriminateUpgradeProposesForRevertRecords` |
| AC-13 | Recording `route mutant` over a `revert` cover replaces it in place | `mergeDiscrimination` (`discriminate_action.go`); tested by `TestMutantRecordReplacesRevertOnSameCover` |
| AC-14 | All `rfc7606` mutatable unit reverts upgraded to verified `mutant` and pilot measurements recorded | Audit of `standards/rfc/discrimination/rfc7606/*.json`: `137 mutant`, `0` mutatable unit `revert`, `6` `.ci` `revert`; measurements recorded in `Design Insights` and Spec 2; `./le rfc check` queued in Owed commands |
| AC-15 | Removable orphan records cleaned to 0 | Verified all 5 removed entries (`RFC1334-x-1`, `RFC1661-6.1-1` negative, `RFC5176-3.3-1`, `RFC7606-4-2` positive on `TestRFC7606SystematicLengthCorruption`, `RFC9568-7.2-5`) have no corresponding source tag; `./le rfc check` queued to confirm `0` removable orphans |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `./le rfc check` route ratchet & downgrade refusal | `internal/le/rfc/selftest_state.go` (`discriminationRouteRatchetSelftestRows` wired into `runDiscriminationSelftest` in `selftest_core.go`) + `TestCheckRefusesNewRevertOnMutatableUnit` (`check_test.go`) | Yes (tooling entry point; `./le rfc selftest` and unit test queued in Owed commands) |
| `./le rfc check` summary route mix | `TestCheckPrintsDiscriminationRouteMix` (`internal/le/rfc/check_test.go`) + `./le rfc check` | Yes (`CheckReport.Text` wires `DiscriminationRouteMix` from `check()`) |
| `./le rfc discriminate stem <stem> report <path> upgrade` | `TestDiscriminateUpgradeProposesForRevertRecords` (`internal/le/rfc/discriminate_test.go`) via `Answer` CLI dispatch (`actions.go`) | Yes (`keyUpgrade` registered in `actions`, handled in `discriminateAnswer`, tested through `Answer`) |
| `./le rfc update` per-RFC route table | `TestRenderLedgerPerRFCRouteTable` (`internal/le/rfc/render_ledger_test.go`) via `NewRenderInput` + `RenderIndex` | Yes (`discriminationRFCRows` wired into `renderDiscrimination` in `sections.go`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Scoped per-file/package `gomu` runs succeeded (`flags_spec.go` 87 mutants in `34.8s`, `aspath_slot.go` 494 in `426.9s`, `attr_discard.go` 542 in `478.0s`), and the per-package command is documented in `docs/contributing/rfc-conformance-gates.md` and `docs/contributing/testing.md`. |
| A-2 | confirmed | `./le rfc check \| json` measured `6,327` mutatable vs `364` unmutatable unit reverts (`94.6%` mutatable pre-pilot; `6,234` post-pilot). |
| A-3 | confirmed | `TestMutantProducerIsTheEnclosingFunction` verifies `functionAtLine` across adjacent functions, and all 93 upgraded `rfc7606` records resolved cleanly to their enclosing functions. |
| A-4 | confirmed | 2026-12-26 owner ruling D-2 kept claim-symbol overlap as proposer ranking rather than a refusal; `0/93` (`0.0%`) of `rfc7606` units required D-4 test strengthening. |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Test infrastructure & contributor docs (`docs/contributing/rfc-conformance-gates.md`, `docs/contributing/testing.md`, `standards/rfc/discrimination/README.md`) | Commit `8417407344`; `./le doc check all` `Source anchors` stage passed with 0 errors; refusal table row count verified at 11 refusals + 1 orphan-reporting case | Yes |
| Rule directive (`ai/rules/points/rfc-compliance/directives/prove-a-new-tag-discriminates-its-claim.md`, `ai/rules/rfc-compliance.md`, `ai/rules/CORE.md`) | Commit `8417407344`; `./le doc check all` `Rules render`, `Rules round trip`, `Rules gate map`, `Rule format`, and `Rules digest` stages all passed | Yes |
| Discovery index (`ai/INDEX.md`) | `git grep 'rfc-conformance-gates\|discrimination' ai/INDEX.md` confirms `./le rfc`, `./le rfc discriminate`, `./le rfc record`, `docs/contributing/rfc-conformance-gates.md`, and `standards/rfc/discrimination/README.md` are indexed | Yes |
| Operator-facing features, user guides, config, CLI, API/RPC, plugin SDK, comparisons (`features/`, `docs/guide/`, `docs/comparison.md`) | `git grep 'internal/le/rfc' features/ website/` found zero `features/` declarations and no operator-facing changes (`internal/le/rfc` is dev-only tooling excluded from shipped `ze`) | Yes |

## Core Insight

Combining one shared mutability predicate (`judgeProducerMutability`) across the escape guard, route ratchet, recorder, and route-mix reporting eliminates split definitions of what `gomu` can mutate (`.gomuignore`, `//go:build`, `// +build`, and GOOS/GOARCH suffixes). Empirically, the `rfc7606` pilot revealed two facts that directly shape Spec 2: whole-file `gomu` runs are dominated by per-mutant test-binary recompilation (`0.40–0.88s/mutant`), and `gomu` misses cross-package unit tests (e.g., `bgp/reactor` tests covering `bgp/wireu`), so clause-targeted mutant reports observed under `./le rfc record`'s 2-run reproducibility check (`~8–11s/record`) deliver both higher throughput and full cross-package coverage.
