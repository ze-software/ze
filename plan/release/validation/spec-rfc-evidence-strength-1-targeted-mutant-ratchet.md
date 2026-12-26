# Spec: RFC evidence strength 1 -- a ratchet from revert proofs to targeted mutant proofs

| Field | Value |
|-------|-------|
| Status | in-progress |
| Priority | P2 |
| Subsystem | evidence |
| Release reason | Required evidence for shipped behavior or truthful release support claims; historical work and proof debts remain distinct. |
| Scope | tooling |
| Depends | `plan/release/validation/spec-rfc-evidence-strength-0-umbrella.md` (decisions D-2, D-3, D-4); the committed `killedByTheBreak` package-init fix in `internal/le/rfc/discriminate_observe.go` (concurrent session, 2026-09-24) |
| Phase | 1/6 |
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
| A-1 | A gomu run can be scoped to one package, so an upgrade does not need a whole-repo mutation run | `docs/contributing/testing.md` lists whole-repo and incremental runs only | each pilot document costs a whole-repo run; the pilot measures that cost | run gomu on `internal/component/bgp/message` in the pilot and record the command in `docs/contributing/rfc-conformance-gates.md` | unvalidated |
| A-2 | Most of the 1559 unit-carrier revert records have a producer gomu mutates | 245 of the 251 producer files carry no build constraint, none sits in a `.gomuignore` path | child 2's backlog is smaller and the remainder needs its own route | AC-7 publishes the exact split | unvalidated |
| A-3 | `functionAtLine` never answers a function other than the one that holds the mutated line | `mutantBreak` in `discriminate_action.go` | a mutant record could name the wrong producer | a unit test with two adjacent functions, `TestMutantProducerIsTheEnclosingFunction` | unvalidated |
| A-4 | The claim-symbol tie (D-2 b) is not satisfied by most existing claims without rewording | the proposer ranks by it and ranks zero when nothing matches | a large rewording cost in child 2 | the pilot counts rank-0 best candidates for rfc7606 and rfc4271 | unvalidated |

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

- The escape refusal already encodes "a break can be generated for this producer". The route rule is the same fact applied to the weaker proof route, so it must reuse that predicate and not restate it.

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

## Review Gate

### Run 1

| # | Severity | Lens | File:Line | Finding | Status |
|---|----------|------|-----------|---------|--------|
