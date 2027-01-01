# Spec: RFC evidence strength 2 -- upgrade the grandfathered revert proofs, one document at a time

| Field | Value |
|-------|-------|
| Status | in-progress |
| Priority | P2 |
| Subsystem | evidence |
| Release reason | Required evidence for shipped behavior or truthful release support claims; historical work and proof debts remain distinct. |
| Scope | tooling |
| Depends | `spec-rfc-evidence-strength-1-targeted-mutant-ratchet` (closed in `ffb6dcb4c6` — upgrade mode, backlog count, and `rfc7606` pilot measurements landed; see `docs/contributing/rfc-conformance-gates.md`) |
| Phase | 4/4 (every tranche landed; closure waits for the second review round) |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Own the required release-evidence slice of this programme. The release population is requirement-level: behavior of a shipped capability, accepted configuration, a public support claim, and evidence used to justify any of them. A partially implemented RFC does not exempt its shipped subset. Missing optional capabilities and systematic expansion beyond that population belong only to the companion. Preserve every permanent requirement id, existing tag, disposition, evidence record and historical count; reconcile the dated populations before execution. No defect in a shipped producer, known unsound proof, or missing required proof may be assigned to the optional slice merely because it was found during a corpus walk. This planning split changes no RFC verdict or permission to weaken a claim. Child 1’s pilot measurements are a scheduling prerequisite for either tranche. D-4 remains binding: a demonstrated weak test is strengthened under the recorded approval process, never silently grandfathered by this move.

## Required Reading

### Architecture Docs
- [ ] `docs/contributing/rfc-conformance-gates.md` - proof routes (`route: mutant` and `route: revert`), `HAND_WRITTEN` reports, and `./le rfc check` gates
  -> Decision: Re-observe every upgraded record through `./le rfc record ... route mutant`; never copy fingerprints or silence D-4 findings
  -> Constraint: `Upgrade` backlog counts enrolled mutatable-unit `revert` records cleanly toward zero once D-4 tests are strengthened with independent `ze-test-judge` approval
- [ ] `standards/rfc/discrimination/README.md` - per-requirement discrimination record schema, `sealDiscrimination` fingerprints, and `{partial}` bindings
  -> Constraint: All edits to discrimination artifacts go exclusively through `./le rfc record`

**Key insights:**
- Ordering remaining enrolled documents largest-backlog-first and pairing D-4 test strengthening with independent 3-stage blinded `ze-test-judge` approval burns down the release backlog cleanly without lowering proof strength.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `docs/contributing/rfc-conformance-gates.md` - describes `./le rfc check`, `upgrade` backlog counting, and the two proof routes
- [ ] `standards/rfc/discrimination/README.md` - defines the closed `DiscriminationRecord` JSON schema and fingerprint checks
- [ ] `internal/le/rfc/discriminate.go` - implements `verifyDiscrimination` (`ProofVerified`, `ProofUnitGone`, `ProofTagGone`, `ProofClaimChanged`, `ProofUnitChanged`) and `sealDiscrimination`

**Behavior to preserve:**
- Every verified `.ci`, interop, unmutatable-unit, and valid escape record stays intact until/unless a valid proof replaces it.
- Product runtime behavior, CLI schemas, and APIs remain unchanged (except fixing defects discovered during audit/D-4 work under proper rules).

**Behavior to change:**
- Replace mutatable-unit `route: revert` discrimination records across enrolled RFCs with verified `route: mutant` records, strengthen demonstrated D-4 weak tests under independent `ze-test-judge` approval (`RFC-approved:`), reseal shifted/stale audit files, and complete the spec sections.

## Acceptance Criteria

The original criterion ids are retained below for this file’s slice only. Cross-cutting criteria are partitioned by the ownership table; the companion owns the other portion, not a duplicate implementation.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | each enrolled document finished by this spec | `./le rfc discriminate stem <stem>` lists `0` `upgrade owed` units (every mutatable Go unit `revert` record replaced by a verified `route: mutant` record observed across 2 consecutive broken runs) | `.ci` and interop `revert` records with valid citations (D-3), unmutatable Go unit producers (build constraints, platform suffixes, `.gomuignore`), and any unit ruled on by Thomas under D-4 |
| AC-2 | programme end (release slice) | every enrolled RFC shows `0` `Revert upgradable` in `ai/RFC-REQUIREMENTS.md` (`./le rfc update`) and `./le rfc discriminate stem <stem>`, and `./le rfc check` reports an `upgrade backlog` equal solely to the post-release companion's unenrolled survivor count (`143` across `rfc9190`, `draft-ietf-sidrops-8210bis`, `rfc9384`, `rfc1035`, `rfc8362`) plus any D-4 owner-ruled findings | Unenrolled RFCs (143 mutatable-unit records owned by `plan/post-release/engineering/spec-rfc-evidence-strength-2-revert-upgrade-burndown-corpus-expansion.md`), unmutatable Go unit producers (~323 post-AC-4, down from 364 once `rfc7950`'s 41 moved producers are upgraded), `.ci` (83), interop (9), and any D-4 owner-ruled findings |
| AC-3 | each unit killing no targeted mutant (D-4) | either a strengthened test with independent `ze-test-judge` approval (`./le rfc approve` -> `RFC-approved:` trailer) plus a verified `mutant` record, or an explicit owner-ruled finding row; never a silently retained `revert` record | None: weak tests are never silently grandfathered |
| AC-4 | the 43 existing records whose recorded producer file path no longer exists (`41` in `rfc7950`, `2` in `rfc4301`) | each record is reconciled to its live producer path and upgraded to a verified `route: mutant` record (or confirmed unmutatable if its live producer carries a Linux build constraint such as `_linux.go`) | Records whose live producer sits in a build-constrained `_linux.go` file remain admitted on `revert` per Spec 1 AC-4 |
| AC-5 | the 5 journal-owned panic breaks in `plan/journal/reference-checked-claim-unchecked.md` (2026-11-06: `RFC1661-2-1`, `RFC1661-3.6-3`, `RFC1661-5.7-1`, `RFC1661-3.5-3`, `RFC2918-4-3`) | every remaining `revert` record on those five RIDs is upgraded to a verified `route: mutant` record and the journal row Fix cell is marked `fixed:` | Non-unit `.ci` records (e.g., `test/plugin/refresh-config-static.ci` on `RFC2918-4-3`) remain `revert` with citation per D-3 |

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Upgrade-mode candidate proposer | `internal/le/rfc/discriminate.go` (`discriminationStatusFor`), `internal/le/rfc/discriminate_propose.go` (`proposeBreaks`) | Lists `upgrade owed` mutatable-unit `revert` records and proposes KILLED covered mutants from a gomu report | Consumes directly (no code change): runs `./le rfc discriminate stem <stem>` and `upgrade` mode per document |
| Reproducible mutant recorder | `internal/le/rfc/discriminate_action.go` (`recordDiscrimination`, `mergeDiscrimination`), `internal/le/rfc/discriminate_observe.go` (`confirmMutantRed`) | Applies single-line mutation via Go `-overlay`, resolves enclosing producer via `functionAtLine`, requires 2 consecutive attributed broken reds + 1 green run, and replaces prior `revert` record in place | Consumes directly (no code change): every upgraded record is observed through `./le rfc record ... route mutant` |
| Hand-written single-break report contract | `docs/contributing/rfc-conformance-gates.md`, "Producing a record: the two proof routes" | Allows clause-targeted single-line mutations labeled `status: "HAND_WRITTEN"` with descriptive `id`/`note` when exhaustive `gomu` is prohibitively slow or misses cross-package tests | Consumes directly: used for large/cross-package producers while keeping every red observed twice by `./le rfc record` |
| Independent RFC test-change approval | `internal/le/rfc/approve.go` (`Approve`), `ai/skills/ze-test-judge.md` | Records `ze-test-judge` approval for edits to RFC-tagged Go tests and emits `RFC-approved:` commit trailers | Consumes directly whenever D-4 requires strengthening a test that kills no targeted mutant |

## Subsystems changed

- `standards/rfc/discrimination` - per-requirement JSON proof artifacts upgraded from `route: revert` to verified `route: mutant` (one document per commit)
- `plan/journal` - mark the 2026-11-06 panic-break row in `plan/journal/reference-checked-claim-unchecked.md` fixed once its five RIDs are upgraded

### Public Pages

| Page | Class | Phase | Why |
|------|-------|-------|-----|
| none | - | - | Proof-artifact burn-down changes no Ze binary behavior, config, CLI, API, or user guide; `./le rfc update` regenerates the untracked ledger `ai/RFC-REQUIREMENTS.md` and `docs/features/rfc-status.md`. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | platform door (every change) | "A change under `pkg/` is a change to a published contract." | agrees | Proof-artifact upgrades touch no `pkg/` API, plugin wire protocol, or daemon runtime behavior |
| `docs/architecture/route-selection.md` | Design decisions | anchored to `standards/rfc/discrimination/rfc4271/RFC4271-9.1.2.1-2.json` | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block. It loads the connected routes source itself, as a dependency its own registration declares, and the load is shown as implied. A written `connected { }` block keeps working and never starts a second instance." | agrees | Upgrades only the discrimination proof records in `standards/rfc/discrimination/`; does not alter BGP RIB next-hop resolution or implied `connected` loading |
| `docs/contributing/rfc-conformance-gates.md` | Producing a record: the two proof routes | governing workflow for `route: mutant` and `HAND_WRITTEN` reports | "The `mutant` route reads the report and does not check how it was made." | agrees | Every upgraded record is re-observed twice under `./le rfc record ... route mutant` (never fingerprint-copied); any hand-written clause-targeted report uses `status: "HAND_WRITTEN"`, descriptive `id`/`note`, and states hand-written origin in the commit body |
| `docs/contributing/rfc-conformance-gates.md` | Design decisions | governing RFC gate rulings | "A requirement the kernel or a library meets for Ze counts as proven once a positive test shows that behavior" | agrees | Preserves `{lower-layer}` exclusion; upgrades only standing Ze-code unit-carrier `revert` records |
| `docs/contributing/rfc-conformance-gates.md` | Design decisions | governing RFC gate rulings | "A commit whose shipped Go code starts to follow an RFC that no profile lists waits until Thomas brings that RFC into a profile" | agrees | Does not touch scope records or introduce new RFCs; upgrades existing discrimination proofs only |
| `standards/rfc/discrimination/README.md` | Fields | persisted JSON artifact contract | "All three fingerprints are minted by `sealDiscrimination`" | agrees | Keeps the exact closed `DiscriminationRecord` JSON schema and writes every upgraded record strictly through `./le rfc record` |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `./le rfc discriminate stem <stem>` lists `upgrade owed` mutatable-unit `revert` records and feeds `./le rfc record ... route mutant`.
- `HAND_WRITTEN` clause-targeted JSON reports or `gomu` reports supply single-line producer breaks.

### Transformation Path
1. Identify mutatable-unit `route: revert` records in a document via `./le rfc discriminate stem <stem>`.
2. Prepare single-line breaks for each unit and run `./le rfc record ... route mutant` (2 consecutive broken red runs + 1 clean green baseline run).
3. If a unit stays green on every honest single-line break (D-4), strengthen the test with independent 3-stage `ze-test-judge` approval (`./le rfc approve`), then re-record `route: mutant` and re-audit if audited.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `le` CLI <-> Go toolchain overlay | `-overlay` single-line break substitution during `go test` | Yes |
| `le` discrimination <-> audit ledger | `./le rfc check` validates `unit-sha`, `claim-sha`, and `{partial}` bindings | Yes |

### Changed-Wire Census

**Search evidence:** Release evidence burn-down touches discrimination JSON artifacts, RFC summaries, audit JSONs, and targeted D-4 test files; searched `internal/le/rfc/` and `standards/rfc/discrimination/README.md` and confirmed zero wire-format or RPC schema changes.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Discrimination JSON (`standards/rfc/discrimination/<stem>/<rid>.json`) | writer / reader | `internal/le/rfc/discriminate.go` (`sealDiscrimination`, `verifyDiscrimination`) | Closed `DiscriminationRecord` schema unchanged | Preserved; written exclusively via `./le rfc record` |

### Integration Points
- `internal/le/rfc/discriminate.go` (`discriminationStatusFor`) and `internal/le/rfc/check_ratchets.go` drive the `upgrade backlog` count reported by `./le rfc check`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | All upgraded records written exclusively by `./le rfc record` |
| No unintended coupling (components stay isolated) | Yes | Proof artifacts per RFC requirement id; test edits follow D-4 approval |
| No duplicated functionality (extends existing, does not recreate) | Yes | Uses Spec 1's discrimination and `ze-test-judge` tooling |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Tooling / proof artifacts only |
| Registration over hardcoding, outbound | N-A | No runtime code added |
| Registration over hardcoding, inbound | N-A | No runtime code added |

## Design presentation

### What changes

Burns down the grandfathered mutatable-unit `revert` proof backlog across all enrolled RFCs (6,091 of 6,234 post-pilot records; the 143 unenrolled records stay with the post-release companion), reconciles the 43 deleted-producer records (`41` in `rfc7950`, `2` in `rfc4301`), and closes the 5 journal-owned panic breaks (`RFC1661-*`, `RFC2918-4-3`). Work lands one document per commit so every tranche is independently verifiable and reversible.

### Before and after

- **Before (post-Spec-1 baseline, 2026-12-26):** `2,269` `mutant` records, `6,234` mutatable-unit `revert` records (`6,091` enrolled, `143` unenrolled: `rfc9190` 124, `draft-ietf-sidrops-8210bis` 10, `rfc9384` 4, `rfc1035` 4, `rfc8362` 1), `364` unmutatable-unit `revert` (which currently includes the `43` deleted-producer records bucketed as `producerUnreadable`: `41` in `rfc7950` across `internal/component/config/yang/{loader,loader_structure,loader_source,loader_grammar,enum_assignment,reference_path}.go` and `2` in `rfc4301` at `internal/component/ike/transport/bypass_linux.go`), `83` `.ci`, `9` interop, `19` escaped; 1 open journal row for 5 panic-break RIDs.
- **After:** Every enrolled RFC's mutatable-unit `revert` records are replaced by verified `route: mutant` proofs (reproducible across 2 broken runs under `./le rfc record`), all 43 deleted-producer records are reconciled to live producers (moving `rfc7950`'s 41 to `mutant` and lowering `RevertUnitNotMutatable` from `364` to `~323`), `./le rfc check` reports `upgrade backlog` equal solely to the `143` companion-owned unenrolled records (+ any D-4 findings), and the 2026-11-06 journal row is marked `fixed:`.

### Alternatives set aside

- **Exhaustive `gomu` on every producer package before upgrading:** Spec 1's pilot measured `0.40–0.88s/mutant` compile cost (`478s` for one 400-line file `attr_discard.go`) and proved `gomu` misses cross-package tests (`bgp/reactor` testing `bgp/wireu::recordAggregatorDiscard` had 0 KILLED mutants in `wireu`'s report). Running exhaustive `gomu` across 70+ packages would add tens of hours without catching cross-package kills. Instead, use `gomu` on small self-contained packages and clause-targeted `HAND_WRITTEN` single-line mutant reports (per `docs/contributing/rfc-conformance-gates.md`) on large or cross-package producers, always observed through `./le rfc record ... route mutant` (2-run red confirmation).
- **Single bulk commit across all documents:** Violates per-document rollback and creates merge friction with concurrent sessions. One document per commit keeps diffs small and verifiable.

### Documents departed from

None. Every cited section in `## Design documents` carries an `agrees` verdict.

### Choices for Thomas

- **Tranche pacing (informational, no blocker on starting Tranche 0 & Tranche 1):** At Spec 1's measured `~8–11s/record` serial observation rate, upgrading all `6,091` enrolled records takes ~14–19 hours of cumulative `./le rfc record` wall-clock across ~180 documents. Tranche 0 (43 deleted-producer reconciliations + 5 journal-owned panic breaks) and Tranche 1 (`rfc4271`, 263 records — already approved as the first Spec 2 tranche on 2026-12-26) can start immediately; subsequent tranches (`rfc5880` 227, `rfc7296` 225, `rfc2661` 200, `rfc2328` 186, ...) land one document per commit across follow-up sessions until the enrolled backlog reaches 0.

## Implementation Steps

Calibrated from Spec 1's `rfc7606` pilot (`93/93` upgraded, `0%` D-4 rate, `~8–11s/record` under `./le rfc record` with 2-run reproducibility):

1. **Tranche 0 (Hygiene & Journal rows — ~60 records, ~10 min):**
   - Reconcile the 43 deleted-producer records (`41` in `rfc7950` under `internal/component/config/yang/`, `2` in `rfc4301` under `internal/component/ike/transport/bypass_linux.go`) to their current live producers and upgrade every mutatable unit record to `route: mutant`.
   - Upgrade all remaining `revert` unit records on the 5 journal-owned RIDs (`RFC1661-2-1`, `RFC1661-3.6-3`, `RFC1661-5.7-1`, `RFC1661-3.5-3`, `RFC2918-4-3`) to `route: mutant` and mark `plan/journal/reference-checked-claim-unchecked.md` (2026-11-06) `fixed:`.
2. **Tranche 1 (`rfc4271` — 263 mutatable unit reverts, ~45 min):**
   - Upgrade all 263 mutatable-unit `revert` records in `standards/rfc/discrimination/rfc4271/` to verified `route: mutant` (one commit for `rfc4271`), prioritizing high-fan-out producers in `bgp/reactor`, `bgp/message`, `bgp/fsm`, and `bgp/plugins/rib`.
3. **Tranche 2 (Top fan-out & release-critical enrolled documents — 1,853 records across 13 documents, one commit per document):**
   - `rfc5880` (227), `rfc7296` (225), `rfc2661` (200), `rfc2328` (186), `rfc9830` (152), `rfc3748` (130), `rfc5798` (130), `rfc9552` (114), `rfc8907` (106), `rfc2865` (98), `rfc9494` (96), `rfc4301` (95), `rfc7950` (94).
4. **Tranche 3..N (Remaining enrolled RFCs — ~3,964 records, one commit per document):**
   - Burn down all remaining enrolled RFCs ordered by `Revert upgradable` descending from `ai/RFC-REQUIREMENTS.md` until enrolled upgrade backlog reaches `0` (or D-4 owner-ruled findings only).
   - For any unit killing no targeted mutant in any tranche, strengthen the test under D-4 with independent `ze-test-judge` approval (`./le rfc approve`) before recording `route: mutant`.

### Current Progress & Resume State (2026-12-29)

Resumed on 2026-12-29 with Tranche 2. `rfc5880` and `RFC2918-4-3` wait while other sessions edit BFD and the BGP RIB.

- **Landed commits on `main`:**
  - `ec30ca0a14`: Tranche 0 Part A — reconciled and upgraded all `41/41` moved-producer `rfc7950` records to `route: mutant` (`internal/component/config/yang/compiler/*.go` and `loader_reference.go`; `0` stale).
  - `e45ed72f77`: Tranche 0 Part B (`rfc1661`) — upgraded all 4 journal-owned `RFC1661-*` panic-break RIDs (`RFC1661-2-1`, `3.5-3`, `3.6-3`, `5.7-1`) to `route: mutant`; strengthened `internal/component/l2tp/ppp/rfc1661_clauses_test.go::TestRFC1661ProtocolWithOddHighOctetTreatedUnrecognized` under D-4 with independent `ze-test-judge` approval (`RFC-approved:`).
  - `2ff61f079e`: Tranche 1 (`rfc4271`) — upgraded all `263/263` mutatable-unit `revert` records to verified `route: mutant` (`455 mutant, 0 revert unit mutatable, 2 revert unit not mutatable, 6 revert functional, 1 revert interop, 0 escaped; upgrade backlog: 0; 464 verified, 0 stale`; `0/263` D-4 weak tests).
  - `954e3409af`: Tranche 0 Part B (`rfc2918`, partial) — upgraded `6/8` unit records on `RFC2918-4-3` (`test/plugin/refresh-config-static.ci` stays `revert` with citation per D-3).
  - Tranche 2 (`rfc3748`): all `130/130` upgradable records are `route: mutant`, each under one hand-written break of the rule its claim states (`143 mutant`, upgrade backlog `0`, `0` stale). Two initially weak tests (`internal/core/eap/rfc3748_test.go::TestRFC3748PeerHasNoRetransmitTimer` for `RFC3748-4.1-1` positive and `internal/core/eap/rfc3748_walk_test.go::TestRFC3748KeyDerivingMethodAuthenticatesBothEnds` for `RFC3748-7.10-4` negative) were strengthened under D-4 with independent `ze-test-judge` approval, re-recorded on targeted single-line breaks (`peer.go` `PeerSession.Process` and `peer_chain.go` `serverChainCheck.verifyPeerCertificate`), and re-audited `enforced`. `17` tagged tests of the document have no record at all; they are outside this backlog.
  - Tranche 2 (`rfc5798`): all `153/153` upgradable records left `route: revert`: `148 mutant` and `7 escaped` (`kernel-producer`, `0` upgrade backlog, `0` stale). No test or product code changed; `113` were observed on macOS and `40` on Linux. The 7 control-phase negative tags that observe kernel behavior were moved from synthetic setup/helper breaks to `kernel-producer` escapes; an eighth, `8.1.2-1` negative on `TestVRRPOwnerAnswersWithVirtualMACOnly`, is `mutant` again because Ze's `clearOwnerFilter` decides its second half (that withdrawing the filter restores the answer), while the 3 `RemoveAddress` Backup-contrast negatives remain `route: mutant`, and `RFC5798-5.2.2-1` negative uses a clean break in `validate.go` (`Decode`) with no test symbol or fixture literal.
  - Tranche 2 (`rfc8907`): all `103/103` upgradable records are `route: mutant`, each under one hand-written break of the rule its claim states (`117 mutant`, upgrade backlog `0`, `0` stale). The first failure message behind every record was read; eleven claims got a better break because of it. `internal/component/tacacs/rfc8907_body_test.go::TestRFC8907ArgumentNamesCarryNoSeparator` (`RFC8907-6.1-2` positive) was strengthened under D-4 with independent `ze-test-judge` approval (fixing the `argName` separator tautology), re-recorded on `authorizer.go` (`splitTacacsTokens`), and re-audited `enforced`. `RFC8907-10.5.1-1` positive is now recorded as `route: mutant` on `internal/component/config/mask.go` (`maskClone`). `35` tagged tests of the document have no record at all; they are outside this backlog.
  - Tranche 2 (`rfc9552`): `103/114` upgradable records are `route: mutant`, each under one hand-written break of the rule its claim states (`115 mutant`, `0` stale). No test changed. The first failure message behind every record was read; three breaks were replaced after the first screen. `11` records wait, all in `internal/plugins/isis`: that test package does not compile while another session edits `circuits_test.go`. Their breaks are drafted but not yet observed. `41` tagged tests of the document have no record at all; they are outside this backlog.
  - Tranche 2 (`rfc9830`): all `152/152` upgradable records are `route: mutant`, each under one hand-written break of the rule its claim states (`189 mutant`, upgrade backlog `0`, `0` stale). No test changed. The first failure message behind every record was read; five claims got a better break because of it. Three had stayed green and two had failed on a neighbouring claim, because Ze judges an SR Policy NLRI length twice and one break reached only one of the two checks. `40` tagged tests of the document have no record at all; they are outside this backlog.
  - Tranche 2 (`rfc7296`): `222/228` upgradable records are `route: mutant`, each under one hand-written break of the rule its claim states (`581 mutant`, `0` stale). No test changed. `4` were observed on Linux, the rest on macOS. The first failure message behind every break was read. `2` records wait: `RFC7296-3.1-3` negative, in both zero initiator SPI tests, because another session is editing `internal/component/ike/engine/register.go`. `4` records have no honest break, because their test cannot see the claim fail, and need a stronger test under D-4: `RFC7296-1.2-1` positive (`TestInitialExchangeEncryptionBoundary`), `RFC7296-2.10-2` positive (`TestRFC7296EmittedNoncesAreAtLeast128Bits`), `RFC7296-2.1-8` negative (`TestRtxRetransmissionIsBitwiseIdenticalAndReusesMessageID`) and `RFC7296-3.6-2` negative (`TestChuBothHashAndURLFormatsAreConfigurable`). Two recorded tests prove less than their claim: `TestNattUnauthenticatedPacketDoesNotMoveTheEndpoint` (`2.23-13`) forges a packet with an already answered Message ID, so it never reaches the integrity check, and `TestRFC7296ReplyDoesNotGoToTheConfiguredEndpoint` (`2.11-2`) sees a reply sent to the wrong port but not one sent to the wrong address. `174` tagged tests of the document have no record at all; they are outside this backlog.
  - Tranche 2 (`rfc2328`): `182/186` upgradable records are `route: mutant`, each under one hand-written break of the rule its claim states (`195 mutant`, `0` stale). No test changed. The `3` records of `RFC2328-8.2-2` (`internal/plugins/ospf/receive_source.go`) were observed on Linux, the rest on macOS, and the first failure message behind every break was read. `4` records wait because another session is editing their producers: `RFC2328-13-3` negative and `RFC2328-13.7-1` negative (`internal/plugins/ospf/instance.go`), and `RFC2328-4.4-3` positive and negative (`internal/plugins/ospf/transport/transport.go`). `6` more `revert` records sit in Linux socket tests outside the backlog count; their breaks are drafted too, and wait for the same transport edits. Reading the producers found one defect: an ABR ignores every summary inside an area range (`4dd3ff0b42`, AC-34 of `spec-ospf-isis-bfd-vrrp-one-off-defects`). `18` tagged tests of the document have no record at all; they are outside this backlog.
  - Tranche 2 (`rfc5880`): `216/229` upgradable records are `route: mutant`, each under one hand-written break of the rule its claim states (`260 mutant`, `0` stale). All Tranche 2 audit findings (`RFC5880-6.7.3-1`, `6.7.3-16`, `6.7.3-17`, `6.7.3-18`, `6.7.4-1`, `6.7.4-10`, `6.7.4-11`, `6.7.4-14`, `6.7.4-15`, `6.7.4-16`, `6.8.1-14`) are resolved cleanly: the four negative auth tests in `internal/component/bfd/auth/rfc5880_test.go` (`TestRFC5880KeyedMD5RejectsForeignSectionShape`, `TestRFC5880KeyedSHA1RejectsForeignSectionShape`, `TestRFC5880AuthTypeMismatchDiscarded`, `TestRFC5880AuthLenMismatchDiscarded`) now assert `!Initialized()` replay-floor non-advancement under D-4 (`RFC-approved:`) and re-audit `enforced`, all 10 `sha1.go::Verify` breaks use non-mutating check disables, `RFC5880-6.7.4-11` (`TestRFC5880AuthSequenceFieldFollowsAdvance`) breaks `XmitAuthSeq` to `uint32(0)`, and `RFC5880-6.8.1-14` (`TestInstanceLoopKeepsItsClients`) breaks `internal/component/bfd/reopen.go::openOnDevice`. `13` records still wait because another session is editing their producers: `RFC5880-6.5-2` twice, `6.8.1-4` negative, `6.8.3-2` positive, `6.8.6-8` twice, `6.8.16-4` twice and `6.8.16-5` positive (`internal/component/bfd/session/fsm.go`, or its test file), and `6.8.7-2` twice and `6.8.7-3` twice (`internal/component/bfd/engine/engine.go`). `33` tagged tests of the document have no record at all; they are outside this backlog.
  - Tranche 2 (`rfc4301`): `137/144` unit records that were `route: revert` are `route: mutant` and `2` additional negative records (`RFC4301-4.1-6` on `net/xfrm/xfrm_state.c::xfrm_state_lookup` and `RFC4301-5.2-10` on `net/ipv4/esp4.c::esp_input`) carry honest `kernel-producer` escapes (`standards/rfc/short/rfc4301.md` updated). Tranche 2 audit findings (`RFC4301-4.1-6`, `4.1-12`, `4.4.1-6`, `4.4.1-10`, `5.2-6`, `5.2-7`, `5.2-10`, `7.4-2`) are resolved: `internal/component/ike/ipsec/rfc4301_spd_s_test.go` (`TestRFC4301SPDSEntryCarriesSelectorsSAControlsAndProtection` and `TestRFC4301SPDSEntryRefusesAMissingOrUnusablePart`) was strengthened under D-4 (`RFC-approved:`) to supply the complete peer config (`ike-group`, `authentication`, `policy-address-group` source registration) and enforce `referenceRefusals == ""`, re-recorded (`config.go::parseSiteToSitePeerWithGroups` positive, `validator_instance.go::checkLeafrefInstance` negative), and re-audited `enforced`; seven Linux and QEMU guest mutant breaks (`4.1-6` pos, `4.1-12` pos, `5.2-6` pos, `5.2-7` pos, `4.4.1-10` pos/neg, `7.4-2` pos) were re-recorded cleanly without literal substitution or off-claim failures. `2` records wait because another session is editing their producers: `RFC4301-4.1-1` positive (`internal/plugins/ospf/ipsec_install.go`) and `RFC4301-7.4-1` positive (`internal/component/ike/dataplane/vpp_policy.go`). `3` records have no honest break and need a stronger test under D-4: `RFC4301-4.4.1.2-1` positive (`TestRFC4301SPDEntryCannotCarryASecondSelectorSet`) inspects a type, and `RFC4301-5.2-6` and `RFC4301-5.2-7` negative (`TestRFC4301InboundESPWithNoSADMatchIsDiscarded`) send an unknown SPI, which the kernel refuses without any Ze rule. `TestRFC4301LocalGeneratedICMPUsesReturnSA` (`6.2-3`) fails on the mapping flag the kernel stored, before it looks at the traffic; no one-line break gets past that check, because the kernel's choice of return SA rests on that flag alone. `9` tagged tests of the document have no record at all; they are outside this backlog.
  - Tranche 2 (`rfc2661`): all `200/200` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`208 mutant`, `0` stale, upgrade backlog `0`). All Tranche 2 audit findings (`RFC2661-10-2`, `4.1-2`, `5.8-1`, `6.4-1`, `6.12-2`, `4.4.1-1`, `4.4.3-8`, `9-1`) are resolved cleanly: `tunnel_fsm.go::parseStopCCN` and `session_fsm.go::parseCDN` now enforce their mandatory AVP sets (`AVPAssignedTunnelID`/`AVPResultCode` and `AVPResultCode`/`AVPAssignedSessionID` per Sections 6.4 and 6.12), all seven flagged L2TP test units were strengthened under D-4 with independent `ze-test-judge` approvals (`RFC-approved:`), stale audit verdicts (`4.1-2`, `5.8-1`, `9-1`, `10-2`) re-audited `enforced`, and all affected discrimination records were re-recorded cleanly without literal substitution, assertion shadowing, or setup-level breaks. Reading the producers previously found two defects (`023ff774a1`, AC-5 and AC-6 of `spec-l2tp-remaining-proof-backlog`). `2` tagged tests of the document have no record at all; they are outside this backlog.
  - Tranche 2 (`rfc9494`): `81/90` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`133 mutant`, `0` stale). No test changed; all were observed on macOS. The first failure message behind every break was read, and one break was replaced: it made the route disappear, where the claim is that the route gets marked. `9` records wait because another session is editing the `gr` and `rib` plugin files their breaks sit in: `RFC9494-3.1-1` positive, `4.1-1` twice, `4.2-3` negative (`TestRFC9494DelayedDownPreservesLLSTDeadlines`), `4.3-1` three times (the `ReceivedLLGRStale` and `ReceivedOtherCommunity` tests) and `4.5-1` twice. Their breaks were screened against the committed files and are red for their claim. Two recorded tests prove less than their claim. `TestRFC9494ConsecutiveRestartExpiryDeletesEveryConnectionsRoutes` (`4.2-3`) does not show which plugin deletes the older connection's routes, because the RIB runs its own expiry timer beside the one in graceful restart. `TestRFC9494_PerFamilyLLGRConfigNegative` (`5-2`) was seen red for a family that enters the long-lived period without configuration, not for its second half, that the family is left out of the sent capability. Tagged tests with no record are outside this backlog.
  - Tranche 2 (`rfc2918`): `6` more unit records are `route: mutant`, each under one hand-written break of the rule its claim states (`14 mutant`, `0` stale). No test changed; all were observed on macOS and the first failure message behind every break was read. `5` records wait because another session is editing their producers: `RFC2918-4-2` positive and negative (breaks screened, both red for their claim), `RFC2918-3-4` positive (`TestRFC2918ReservedOctetIgnoredOnReceive`), and the two `RFC2918-4-3` negative records of the numbered list below. Tagged tests with no record are outside this backlog.
  - Tranche 2 (`rfc9190`): `97/124` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`99 mutant`, `0` stale). All were observed on macOS and the first failure message behind every break was read. One test changed under D-4, with independent approval: `TestRFC9190MitigationDropsBytesPipelinedBehindTheStart` (`5.10-1` negative) appended its octets to the Identity Request that opens the exchange, so a peer that fed them to TLS stayed green. It now appends them to the EAP-TLS Start, and goes red under that break. `27` records stay on `route: revert`. They have no honest one-line break, because Go's `crypto/tls` decides the outcome and no Ze line does: `2.1-2` to `2.1-7` positive, `2.1.2-1` negative, `2.1.2-2` positive, `2.1.2-3` positive twice, `2.1.2-4` positive, `2.1.3-2` positive twice and negative, `2.4-1` negative, `2.4-2` twice, `5.7-5` negative (`TestEAPTLS13RefusesATicketPastTheSection57Lifetime`), `5.7-6` positive (`TestEAPTLS13RefusesAResumptionWhoseCachedCertificateExpired`), and eight `5.10-1` mitigation tests. No escape reason fits them: `foreign-producer` is for interop carriers only. One recorded test proves less than its claim: `TestEAPTLS13CompletedExchangeCarriesNoAlert` (`2.1.4-3`) sees only alerts sent in plaintext. `6` tagged tests of the document have no record at all; they are outside this backlog.
  - Tranche 2 (`rfc5216`): `84/92` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`92 mutant`, `0` stale). No test changed; all were observed on macOS. The first failure message behind every break was read. `8` records stay on `route: revert`. In `4` of them Go's `crypto/tls` decides the outcome and no Ze line does: `2.1.1-4` negative, `2.1.1-6` positive (`TestRFC5216ServerFlightCarriesItsCertificateAndEndsWithServerHelloDone`) and `2.4-3` twice. The other `4` are tags on `TestEAPTLSMutualAuthHandshakeSucceeds` that it cannot see fail, and need a stronger test under D-4: `2.3-1` positive (the run negotiates TLS 1.3, which uses the RFC 9190 key label, so `rfc5216_msk_label_test.go` is what covers the label), `2.4-1` and `2.4-2` positive (`crypto/tls` has nothing below TLS 1.0, so the assertion always holds; `TestRFC5216BothRolesInstallAVersionFloor` covers the floor) and `2.4-4` positive (it reads the length of a fixed-size array). The break behind `2.1.1-9` positive (`TestRFC5216PeerFlightAnswersTheCertificateRequest`) and `2.1.1-10` positive (`TestRFC5216ResumedFlightsCarryOnlyChangeCipherSpecAndFinished`) is contrived: it adds one record after the peer's Finished, because leaving a message out fails the handshake first. So is the one behind `3-6` positive, which adds a Response with the wrong Identifier after EAP-Success. `16` tagged tests of the document have no record at all; they are outside this backlog.
  - Tranche 2 (`rfc9568`): done. `101` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states, and `8` are `route: no-break` with reason `kernel-producer` (`123 mutant`, `8` escaped, `0` stale). No test changed. `67` were observed on macOS and `34` natively on Linux, and the first failure message behind every break was read. The `8` are the control halves that only the Linux kernel decides: `6.4.3-3`, `7.4-1`, `8.1.2-1` (`TestVRRPNonOwnerMasterAnswersARPWithVirtualMACOnly`), `8.1.2-6`, `8.2.1-2`, `8.2.2-1` twice and `8.2.2-8` negative. The RFC summary now names each kernel function. The break behind `8.2.1-1` negative is contrived: it makes the product recipe remove the control's own link-local, so the control loses the contrast it exists to show.
  - Tranche 2 (`rfc3768`): done. `80` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states, and `2` are `route: no-break` with reason `kernel-producer` (`84 mutant`, `2` escaped, `0` stale). No test changed. `61` were observed on macOS and `19` natively on Linux, and the first failure message behind every break was read. The `2` are the control halves of `8.2-1` (`TestVRRPNonOwnerMasterAnswersARPWithVirtualMACOnly`) and `8.2-4` (`TestVRRPOwnerAnswersWithVirtualMACOnly`), which only the Linux kernel decides. Two breaks prove less than their claim: the one behind `6.4.2-4` negative shows that no promotion happens, not that the timer is cancelled, and the one behind `7.2-4` positive changes the IP protocol number only.
  - Tranche 2 (`rfc2516`): done. All `67` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`80 mutant`, `0` stale). No test changed. `62` were observed on macOS and `5` natively on Linux, and the first failure message behind every break was read. Two breaks were replaced because they made the test panic: a failure halfway through the client's LCP negotiation leaves its goroutine running in a `synctest` bubble. Some breaks prove one clause of a wider claim: `x-9` on the client (`TestRFC2516ClientNegotiatesMRUAtThePPPoECeiling`, `TestRFC2516ClientRefusesAnMRUAboveThePPPoECeiling`) shows the size LCP opens with, not the Configure-Nak; `x-9` negative on the access concentrator shows that the Nak suggests 1492, not that 1500 is never acknowledged; `5.5-3` negative shows the foreign PADS, not the group-address PADO; `5.5-4` negative on the client shows the wrong session only.
  - Tranche 2 (`rfc9915`): done. All `90` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`103 mutant`, `0` stale). No test changed; all were observed natively on Linux and the first failure message behind every break was read. Some recorded tests prove less than their claim. `18.2.4-6` checks the value of the Elapsed Time option and would miss its absence. `18.2.1-2`, `18.2.2-3`, `18.2.7-3` and `21.9-1` check what the message builders return, while `runExchange` adds the option again before sending. `18-1` does not show that the Solicit follows the removal. The break behind `18.2.8-6` positive on `TestRFC9915DuplicateAddressDeclinedOnTheLink` shows only that the address left the device. One test misses an order the RFC requires and is a D-4 candidate: `TestDHCPv6ReleaseOnStop` (`18.2.7-6`, `18.2.7-7`) counts the address removal but does not check that it comes before the Release.
  - Tranche 2 (`rfc1661`): done. All `74` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`185 mutant`, `7` of them for new tags). The first failure message behind every break was read. Two tests were strengthened under D-4 with independent approval: `TestRFC1877ConfigureAckEchoesAcceptable` (`5.2-1` negative) and `TestClientLCPMagicNakRedrawsAndUsesNegotiatedValue` (`6.4-7`). Two breaks prove one clause of a wider claim: `5.4-5` positive shows the rejected MRU option only, and `5.4-4` negative shows a Configure-Reject with modified options, not one with reordered options.
  - Tranche 2 (`rfc8522`): done. All `41` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`41 mutant`, `0` stale). No test changed; all were observed on macOS and the first failure message behind every break was read. Two tests check less than their claim. `TestRFC8522RandomParameterIgnored` (`2.2-1` positive) puts a raw semicolon in its third URL, Go drops that parameter, and the upper-case `RANDOM` is never exercised. `3.3-1` negative names `/v1/routers/9`, which its test never requests.
  - Tranche 2 (`rfc7011`): `37/38` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`38 mutant`, `0` stale). No test changed; all were observed on macOS and the first failure message behind every break was read. `1` record stays on `route: revert` because its test needs a D-4 fix: `TestRFC7011TemplateRefreshRangeRejected` (`8-2` negative) leaves `MaxDatagramSize` at zero, which `Validate` refuses anyway, so the test stays green with the `template-refresh` range check removed. The comment on `8-3` negative is stale: it says the replacing exporter starts before the old one stops, and the code stops the old one first.
  - Tranche 2 (`sflow-v5`): done. All `60` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`68 mutant`, `0` stale). No test changed; all were observed on macOS and the first failure message behind every break was read.
  - Tranche 2 (`rfc3954`): done. All `18` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`20 mutant`). No test changed; all were recorded natively on Linux and the first failure message behind every break was read. Two tests check less than their claim. `TestWriteExportPacketWithTemplate` (`x-1` positive) checks the record count, not the order. `TestNetflow9Template` and `TestNetflow9FlowTemplate` (`x-9` positive) build the template once, so another test proves that a template is never reassigned.
  - Tranche 2 (`rfc1071`): done. All `10` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`11 mutant`). No test changed; all were recorded natively on Linux and the first failure message behind every break was read.
  - Tranche 2 (`rfc905`): done. All `21` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`23 mutant`). No test changed; all were recorded natively on Linux and the first failure message behind every break was read. The breaks behind `B.3.1-1` negative and `x-4` negative are broad on purpose: they make the verifier accept any sums. `B.3.2-1` negative goes red in one of its cases only, the one that seeds the second sum.
  - Tranche 2 (`rfc1332`): done. All `17` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`21 mutant`). No test changed; all were recorded natively on Linux and the first failure message behind every break was read.
  - Tranche 2 (`rfc5072`): done. All `17` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`23 mutant`). No test changed; all were recorded natively on Linux and the first failure message behind every break was read. The break behind `2-1` positive on the service start removes two conditions in one line (IPV6CP Opened, and the negotiated peer identifier); the test then reports the forbidden start. `3-1` positive proves that IPV6CP opens in the network phase, not that it opens only there; `TestNCPHeldUntilNetworkPhase` proves that half.
  - Tranche 2 (`rfc2347`): done. All `14` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`14 mutant`). No test changed; all were recorded natively on Linux and the first failure message behind every break was read.
  - Tranche 2 (`rfc2349`): done. All `10` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`10 mutant`). No test changed; all were recorded natively on Linux and the first failure message behind every break was read.
  - Tranche 2 (`rfc2181`): done. All `13` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`43 mutant`). No test changed; all were recorded natively on Linux and the first failure message behind every break was read. The two `4.1-1` positive tests need a second loopback address, so they are red for the right reason on Linux only.
  - Tranche 2 (`rfc4035`): done. All `10` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`20 mutant`). No test changed; all were recorded natively on Linux and the first failure message behind every break was read.
  - Tranche 2 (`rfc1350`): done. All `32` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`33 mutant`). No test changed; `21` were recorded on macOS and `11` natively on Linux, and the first failure message behind every break was read. The `3` records of `TestTFTPReadLargeFile` were taken again after its D-4 fix (see `rfc2348`), and its `2-2` positive now proves that no block comes before the ACK.
  - Tranche 2 (`rfc7440`): done. All `26` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`26 mutant`). No test changed; `17` were recorded on macOS and `9` natively on Linux, and the first failure message behind every break was read.
  - Tranche 2 (`rfc2348`): done. All `20` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`20 mutant`). `15` were recorded on macOS and `5` natively on Linux, and the first failure message behind every break was read. `TestTFTPReadLargeFile` (`x-4` positive and `x-5` negative) was strengthened under D-4 with independent approval: it now checks the length of each block, silence before each ACK, and silence after the last one.
  - Tranche 2 (`rfc2759`): done. All `21` unit records that were `route: revert` are `route: mutant`, each under one hand-written break of the rule its claim states (`26 mutant`). No test changed; all were recorded natively on Linux and the first failure message behind every break was read. Read, not run, outside these claims: Ze's EAP peer acknowledges the Success Request with four octets, and the comment in `eap_mschapv2.go` says one is due. No server that refuses the four is known.
  - Tranche 2, server batch of 2026-12-29: each commit body holds the document's own notes. In every document below, each upgraded record is one hand-written break of the rule its claim states, recorded natively on Linux, and the first failure message behind it was read.
    - Done, `0` left on `route: revert`: `rfc1994` (`22` upgraded), `rfc1334` (`21`), `openconfig-gnmi-authentication` (`28`), `rfc9728` (`29`), `rfc8414` (`21`), `rfc5286` (`9`), `rfc4578` (`4`), `rfc7012` (`2`), `rfc8484` (`4`), `rfc7534` (`6`), `rfc7617` (`7`), `rfc7235` (`8`), `rfc792` (`4`, and `8` more to `no-break`, `kernel-producer`), `rfc6397` (`8`, after a D-4 fix of its test).
    - `rfc6891`: `21/22`. `6.1.2-1` positive (`TestRFC6891_ReplyCarriesOneRootOPTOrNone`) followed a D-4 fix with independent approval: the test now reads the owner of the reply's OPT back whole. In `7-4` positive (`TestRFC6891_MalformedOPTDrawsFormErr`) the DNS library decides.
    - `rfc7858`: `6/8`. Both `3.4-5` positive tests watch the DNS library close an idle connection; no Ze line decides it.
  - Tranche 2, server batches 3 and 4 of 2026-12-29, recorded and read the same way (upgraded, then left on `route: revert`):
    - Done, `0` left: `rfc2131` (`26`), `rfc4213` (`2`), `rfc1035` (`4`), `rfc5905` (`1`), `rfc2132` (`1`).
    - Partly done: `rfc8050` (`27`, `16` left), `rfc6396` (`17`, `6`), `rfc8247` (`22`, `15`), `rfc8221` (`12`, `18`), `rfc5282` (`9`, `32`), `rfc4106` (`3`, `5`), `rfc4861` (`23`, `25`), `rfc5308` (`17`, `11`), `rfc1195` (`17`, `39`), `rfc5250` (`23`, `9`), `rfc5280` (`33`, `11`), `rfc7084` (`15`, `1`), `rfc2385` (`12`, `4`), `rfc5082` (`10`, `2`), `rfc5881` (`16`, `28`), `rfc8665` (`13`, `47`), `rfc7474` (`12`, `13`), `rfc7684` (`6`, `11`, two of them after a D-4 fix of both fuzz targets), `rfc5709` (`5`, `9`), `rfc3623` (`8`, `24`), `rfc5305` (`11`, `8`), `rfc5303` (`10`, `19`), `rfc3787` (`6`, `11`), `rfc5310` (`5`, `16`), `rfc2966` (`3`, `11`), `rfc3948` (`7`, `31`), `rfc5882` (`2`, `28`), `rfc8893` (`2`, `9`), `rfc3032` (`1`, `8`), `rfc8956` (`1`, `10`), `rfc6138` (`3`, `2`), `rfc5340` (`1`, `15`), `rfc6585` (`1`, `1`). The records left waited for a later batch, except the ones below: the server records from the commit, so only a test or producer file with uncommitted edits holds a record back.
    - Left because no Ze line decides the claim: `RFC4861-4.2-1` positive, `RFC2385-2.0-3` positive, `RFC2385-4.3-2` positive, one `RFC5082-3-2` negative and one `RFC5082-3-4` positive (Linux decides), and `RFC5280-4.1.2.2-3` positive (Go refuses a negative serial number).
  - Tranche 2, server batches 5 and 6 of 2026-12-29, recorded and read the same way (upgraded, then left on `route: revert`):
    - Done, `0` left: `rfc8666` (`24`), `rfc7684` (`11`), `rfc5340` (`15`), `rfc5838` (`14`), `rfc6138` (`2`), `rfc8362` (`1`), `rfc4577` (`1`), `rfc7474` (`13`), `rfc7770` (`10`), `rfc5709` (`9`), `rfc5392` (`10`).
    - Partly done: `rfc8665` (`45`, `2` left), `rfc3623` (`22`, `1`), `rfc5443` (`14`, `2`), `rfc5187` (`4`, `4`), `rfc5250` (`8`, `1`), `rfc4303` (`2`, `23`), `rfc5882` (`3`, `25`), `rfc4302` (`2`, `13`), `rfc4106` (`2`, `3`), `rfc8221` (`2`, `16`).
    - `rfc2473`: `2` records moved to `no-break`, `kernel-producer`: Linux decides the encapsulation limit.
  - Tranche 2, server batches 7 to 10 of 2026-12-29, recorded and read the same way (upgraded, then left on `route: revert`):
    - Batch 7, `0` left: `rfc2966` (`11`), `rfc3786` (`3`), `rfc3787` (`10`), `rfc5303` (`19`), `rfc5310` (`16`), `rfc3948` (`31`), `rfc4106` (`3`), `rfc4555` (`12`), `rfc4754` (`2`), `rfc5282` (`32`), `rfc5998` (`1`), `rfc7427` (`11`), `rfc7634` (`2`), `rfc8221` (`16`), `rfc8247` (`15`).
    - Batch 7, partly done: `rfc1195` (`38`, `1` left), `rfc5305` (`5`, `3`), `rfc5308` (`7`, `4`), `rfc9552` (`2`, `9`), `rfc4303` (`13`, `10`), `rfc5280` (`10`, `1`), `rfc5881` (`25`, `3`), `rfc5882` (`11`, `14`), `rfc5883` (`5`, `1`). `rfc1661` gained `11` records on newly tagged tests.
    - Batches 8 to 10, `0` left: `rfc2869` (`13`), `rfc3162` (`3`), `rfc3031` (`1`), `rfc2205` (`1`), `rfc4271` (`2`), `rfc5443` (`2`), `rfc5561` (`2`), `rfc2866` (`27`, and `2` new). `rfc1661` gained `15` more records.
    - Batches 8 to 10, partly done: `rfc7950` (`90`, `5` left), `rfc9190` (`8`, `19`), `rfc4724` (`7`, `58`), `rfc7311` (`4`, `65`), `rfc4861` (`24`, `1`), `rfc9252` (`4`, `56`), `rfc3032` (`6`, `2`), `rfc8277` (`2`, `46`), `rfc4303` (`2`, `8`), `rfc5216` (`5`, `1`), `rfc7296` (`4` upgraded), `rfc4301` (`1`, and `2` moved to `no-break`, `kernel-producer`), `rfc5881` (`2` observed again).
    - Nine tests were strengthened under D-4, each approved by an independent staged judge.
    - `RFC5216-2.4-3` positive has no record form: Go's TLS library decides it.
  - Tranche 2, server batch 11 of 2026-12-30, recorded and read the same way: `rfc6585` (`1` upgraded), `rfc7084` (`1`) and `rfc7011` (`1`, after a D-4 fix of its test), each with `0` left. New records: `RFC4301-4.4.1.2-1` negative, `RFC7296-1.4.1-1` (`1` positive and `2` negative, after a D-4 fix of two tests), and `RFC1661-4.6-1` to `4.6-4` positive on a new test that runs the real start of the L2TP server. An independent staged judge approved every changed test.
  - Tranche 2, server batch 12 of 2026-12-30, recorded and read the same way: `RFC4301-4.4.1-7` gained a positive record on a new test that deletes one of two SPD entries by a reload and reads the recorded dataplane. The older test of that requirement claimed a removal it never performed; its claim is corrected, its assertions are stronger, and its record was observed again. An independent staged judge approved both tests, and an independent audit then judged the requirement `enforced`. The deletion is seen on a backend that records policies, not on the kernel.
  - Tranche 2, server batch 13 of 2026-12-30, recorded and read the same way (upgraded, then left on `route: revert`): `174` records in `22` documents. No test changed.
    - Done, `0` left: `draft-abraitis-bgp-version-capability` (`20`), `draft-ietf-sidrops-8210bis` (`10`), `rfc5701` (`8`), `rfc6811` (`2`), `rfc8203` (`9`), `rfc8956` (`10`), `rfc9003` (`8`), `rfc9136` (`7`).
    - Partly done: `rfc4360` (`2`, `4` left), `rfc4632` (`1`, `5`), `rfc4684` (`4`, `2`), `rfc4760` (`13`, `7`), `rfc5549` (`9`, `9`), `rfc7311` (`11`, `54`), `rfc7999` (`10`, `2`), `rfc8092` (`3`, `8`), `rfc8097` (`2`, `8`), `rfc8277` (`15`, `31`), `rfc8893` (`1`, `8`), `rfc9072` (`15`, `5`), `rfc9252` (`12`, `44`), `rfc9774` (`2`, `9`). The records left wait for code that other sessions are changing.
    - Tests that prove less than their claim, each a candidate for a stronger test under D-4: `RFC9072-3-1` negative (`TestRFC9072ExtendedDetectionByNonExtOPType`: octets `02 00 01 02` would make a wrong extended reading succeed), `DRAFT-ABRAITIS-BGP-VERSION-CAPABILITY-3-5` positive (`TestSoftverZeroValueCapabilityIsIgnored`: one half never reaches the decoder), `RFC4760-3-3` and `3-4` (`TestRFC4760MPReachUpdateCarriesOriginASPathAndIBGPLocalPref`: both routes are one input, and only attribute codes are read), `RFC8893-1-1` positive (the seam answers, but nothing shows egress policy asking it), `RFC9136-3.1-1` negative on receipt (all-zero fixtures are refused without the Length check) and `RFC8277-2.4-1` (`TestLabeledWithdrawalEventNeverReachesTheLabelDecoder`: "carries no label" is not reached).
    - Breaks that cover one path of a wider claim: `RFC8097-2-1`, `RFC9774-3-2` positive (AS_CONFED_SET only), `RFC4760-7-1` positive (next-hop length only), `RFC8277-2-2` (labeled unicast builder only), `RFC8203-2-3` negative (invalid input only), `RFC7999-3.1-2` negative (iBGP exemption only).
  - Tranche 2, server batch 14 of 2026-12-30, recorded and read the same way (upgraded, then left on `route: revert`): `275` records in `29` documents. One test fixture changed, by one import: the test binary did not declare the arguments of the RIB commands, so `13` RFC 7947 tests were red with no break.
    - Done, `0` left: `draft-ietf-idr-bgp-bfd-strict-mode` (`15`), `draft-walton-bgp-hostname-capability` (`2`), `rfc4486` (`7`), `rfc4659` (`18`), `rfc4684` (`2`), `rfc5492` (`19`), `rfc6286` (`5`), `rfc6996` (`3`), `rfc7947` (`9`), `rfc7999` (`2`), `rfc8092` (`8`), `rfc8097` (`8`), `rfc8893` (`8`), `rfc9072` (`5`), `rfc9384` (`4`), `rfc9687` (`8`).
    - Partly done: `rfc4456` (`11`, `2` left), `rfc4760` (`6`, `1`), `rfc5549` (`1`, `8`), `rfc5882` (`11`, `3`), `rfc6396` (`2`, `4`), `rfc7311` (`46`, `8`), `rfc7611` (`6`, `4`), `rfc7705` (`18`, `2`), `rfc7950` (`1`, `4`), `rfc8050` (`8`, `8`), `rfc8277` (`9`, `22`), `rfc9252` (`30`, `14`), `rfc9774` (`3`, `6`).
    - `72` more proofs of this batch wait for the graceful restart changes to `internal/component/bgp/plugins/rib`: `71` have a break already seen red for their claim, and `RFC4760-7-1` positive (`TestRFC4760PeerDownDeletesOnlyThatNeighborsRoutes`) still needs one.
    - Tests that prove less than their claim, each a candidate for a stronger test under D-4: `RFC7311-3.2-4` negative (AIGP is disabled on its session), `RFC7311-3.4.1-2` positive (the leaf is false, not absent), `RFC7311-3.3-4` positive (ignores the returned action), `RFC7947-x-1` negative (body length only), `RFC4456-x-2` positive (400 ms of silence), `RFC4659-3.4-1` (two session tests call the family check directly) and three RFC 4659 relay tests (next-hop helpers, not the forwarding rails), `DRAFT-WALTON-BGP-HOSTNAME-CAPABILITY-4-1` (shows the name displayed, not unused elsewhere), `RFC5882-4.2.2.2-1` and `4.4-1` positive (one session, one request), `RFC7611-2.1-1` and `2.3-2` (no VRF, Route Distinguisher or Route Target), `DRAFT-IETF-IDR-BGP-BFD-STRICT-MODE-10-1` and `10-2` positive (`TestSessionBFDStrictWithholdsKeepalive` does not check the connection or the OPEN) and `RFC9687-4.3-10` positive (reads the deadline only).
    - Breaks that cover one path of a wider claim: `RFC9252-3.3-1` positive (whole Service TLVs, not one Reserved octet), `RFC4456-x-1` positive (MED only), `RFC8097-2-2` negative (state octet only), `RFC8893-1-2` (as-override only), `RFC8893-3-1` positive (redistribution only), `RFC9774-3-2` positive (AS_PATH of a four-octet session only) and `RFC7705-3.3-2` (adds the forbidden behaviour, because no line of Ze touches the Local AS on receive).
    - Stale text owed a correction: `standards/rfc/short/rfc9252.md` (`EncodePrefixSIDSRv6`), `standards/rfc/short/rfc8893.md` (`Enrolment reason`), and `standards/rfc/short/rfc6396.md` (`Enrolment reason`) are now corrected; comments in `session_prefix_test.go` and `session_as_migration.go` of the reactor remain owed while GR holds `internal/component/bgp`.
  - `RFC5216-2.4-3` is closed as a finding Thomas approved on 2026-12-30: Go's TLS library alone decides that no compression is used, so the row is `{lower-layer}`, judged `enforced` again by an independent auditor. Its positive proof stays on `route: revert` and is not owed an upgrade.
  - Tranche 2 (`rfc9012`): done. All `76/76` upgradable unit records are `route: mutant`, each under one hand-written break of the rule its claim states (`76 mutant`, `0` revert, `0` stale, `14` unproven, upgrade backlog `0`). `74` were observed on macOS without test changes (`RFC9012-3.2.1-2` masks VXLAN/NVGRE R-bits in `tunnelTLVLayout`, `ParseTunnelEncap`, and `WriteTo`, while negative carry drops `AttrTunnelEncap` in `forward_build.go::run`; `RFC9012-11-7` negative leaks sibling export policy in `runEgressPolicyChainASN4ForPeer` to hit per-session isolation; `RFC9012-13-18` positive skips meaningless sub-TLVs in `SubTLVs`), and the final `2` records (`RFC9012-13-19` positive and negative on `internal/core/bgp/attribute/rfc9012_test.go::TestRFC9012MeaninglessSubTLVIgnoredNotRemoved`) were upgraded after strengthening the test under D-4 with independent `ze-test-judge` approval (independent wire framing for `raw`, slicing `reencoded` to `WriteTo`'s returned byte count, and asserting `reencoded != bareRaw`) and independent `enforced` re-audit: `tunnel_encap.go::ParseTunnelEncap` zeroes the meaningless VXLAN sub-TLV value bytes inside Tunnel Type 15 for positive, and `tunnel_encap.go::WriteTo` strips the meaningless VXLAN sub-TLV from Tunnel Type 15 for negative, with every failure message confirmed against its claim.
  - Tranche 2 (`rfc8955`): `80/80` upgradable unit records are `route: mutant`, each under one hand-written break of the rule its claim states (`91 mutant`, `0` stale, `2` revert functional, `19` unproven). No test changed; `74` were observed on macOS and `6` on Linux (including the `RFC8955-5.1-2` positive and negative kernel packet semantics proofs targeting `internal/plugins/flowspec-firewall/state.go::tableOf` precedence sorting), with Review Gate 1 blockers fixed across `types_numeric.go` (`operandWidth`, first-operator And bit, TCP flags reserved bits, and fragment single-octet length) and `rfc8955_width_test.go`/`rfc8955_width_wire_test.go` and every failure message confirmed against its claim.
  - Tranche 2 (`rfc2545`): done. All `113` records across unit, `.ci` functional, and FRR interop proofs are `route: mutant`, each under one hand-written break of the rule its claim states (`113 mutant`, `0` revert, `0` stale, `0` unproven, upgrade backlog `0`). Review Gate Audit 11 findings are resolved on a clean `HEAD` worktree: the `9` stale records across `update_build.go`, `egress_inject_filter.go`, and `link_scope.go` are re-recorded, the `2` hardcoded test literals in `srpolicy/config.go` and `update_build.go::buildMPReach` are replaced, all `16` remaining `route: revert` records (`3` `reactor_readvertise` Go unit, `11` `.ci` functional, and `2` third-party FRR interop checks) are upgraded to `route: mutant`, and all `7` broad skips plus the `ValidateMPNextHop` precision tightening in `session_write.go::writePostPolicyUpdateBody` are resolved cleanly with every failure message confirmed against its claim.
  - Tranche 2 (`rfc6793`): `49/49` upgradable unit records are `route: mutant`, each under one hand-written break of the rule its claim states (`65 mutant`, `0` stale, `4` revert functional, `21` unproven). No test changed; all `49` were observed on macOS in `internal/core/bgp/attribute/as4.go`, including the Review Gate 3 fixes on `ParseAS4Aggregator`, `isConfedSegment`, `selectAggregator`, and `canonicalizeASPath` plus the refreshed `AS4PathFor` record, with every failure message confirmed against its claim.
  - Tranche 2 (`draft-ietf-bess-mup-safi`): `60/60` upgradable unit records are `route: mutant`, each under one hand-written break of the rule its claim states (`62 mutant`, `0` stale, `4` unproven). No test changed; `49` were observed on `nlri/mup` units in `internal/component/bgp/plugins/nlri/mup/` (`48`) and `internal/core/bgp/nlri/nlritype/nlritype.go` (`1`), and `11` on `bgp/reactor` units (`types.go::ValidateNLRI`, `types.go::parseBodyT1ST`, and `rfc7606.go`), including all Review Gate 3 fixes (`3.1.3.1-6` polarity swap, `3.3.6-1` `MatchKnown`, `3.3.3-4` `MatchUnknown`, `3.1.5-1` `parseBodyT1ST`/`validateTLVs`, and `3.1.3.1-9` `validateTLVs`/`(*MUP).Len`), with every failure message confirmed against its claim.
  - Tranche 2 (`rfc9514`): `38/38` upgradable unit records are `route: mutant`, each under one hand-written break of the rule its claim states (`42 mutant`, `0` stale, `0` unproven). No test changed; `23` were observed in `internal/component/bgp/plugins/ls_export/` (`13`, with `RFC9514-3.1-2` and `RFC9514-5.1-1` positives targeting `clearOriginatedReserved` and `RFC9514-7.1-1` positive stripping TLV 1250 only) and `internal/component/bgp/plugins/nlri/ls/` (`10`), and `15` in `internal/plugins/isis/bgpls_export.go`, all with every failure message confirmed against its claim.
  - Tranche 2 (`rfc8669`): `43/43` upgradable unit records are `route: mutant`, each under one hand-written break of the rule its claim states (`57 mutant`, `0` stale, `9` revert functional, `17` unproven). No test changed; `22` were observed on macOS in `internal/core/bgp/attribute/` (`prefixsid.go`, `prefixsid_classify.go`, and `prefixsid_wire.go`) and `21` on `bgp/reactor`, with every failure message confirmed against its claim. The `9` `.ci` records stay on `route: revert`, and Review Gate 4 test strengthening for `RFC8669-6-1` negative (`internal/component/bgp/message/rfc8669_tlv_length_test.go`) waits under an active sibling lock on `internal/component/bgp`.
  - Tranche 2 (`rfc2865`, `rfc3579`, `rfc5176`, `rfc3101`): all `240` upgradable unit records are `route: mutant`, each under one hand-written break of the rule its claim states, and every first failure message was read against its claim. All were observed on Linux except three `RFC2865-5-6` ones, observed on macOS. Each has upgrade backlog `0` and `0` stale:
    - `rfc2865`: `98/98` (`111 mutant`, `21` unproven). `RFC2865-2.5-1` lost its `{single-polarity}` excuse and gained a negative on the accounting retransmission test of `rfc2866_sent_request_test.go`, whose two `rfc2866` records became `mutant` too. The re-judging that followed found `RFC2866-3-3` and `RFC2866-4.1-4` `weak`; both are enforced since 2026-12-30, after new tests. `RFC2865-5-8` negative takes a pair of breaks, because two guards hold one rule. `TestDecodeTooLong` and `TestNoAuthIsAdmittedWithARADIUSClientConfigured` were strengthened under D-4, and a new test sends a Length field of 19 in a 20-octet datagram, which no `RFC2865-3-1` test did.
    - `rfc3579`: `45/45` (`45 mutant`, `1` revert functional, `2` escaped, `0` unproven). `TestRadiusAdminEapDiscardsUnauthenticatedChallenge` was strengthened under D-4.
    - `rfc5176`: `33/33` (`97 mutant`, `6` unproven). `TestRFC5176MessageAuthenticatorZeroesBothFields` was strengthened under D-4.
    - `rfc3101`: `64/64` (`76 mutant`, `30` unproven). `TestOSPFNSSAType3SummaryImport` was strengthened under D-4, and `RFC3101-2.7-1` positive was recorded again.
  - Tranche 2 (`rfc9085`, `rfc8654`, `rfc7911`, `rfc7432`, `rfc7313`): all `207` upgradable unit records are `route: mutant`, each under a hand-written break of the rule its claim states. No test changed. All were observed on Linux on committed code, and every first failure message was read against its claim. Each has upgrade backlog `0` and `0` stale: `rfc9085` `56/56` (`1` unproven), `rfc8654` `46/46` (`3` revert interop, `16` unproven), `rfc7911` `35/35` (`3` revert functional, `19` unproven), `rfc7432` `38/38` (`3` unproven), `rfc7313` `32/32` (`1` revert functional, `24` unproven). A pair of breaks is accepted only when each half alone leaves the test green. Several audit verdicts of `rfc8654`, `rfc7911` and `rfc7313` are stale from earlier changes and owe a new judgement.
  - Tranche 0 (`rfc2918`) and Tranche 2 (`rfc4360`, `rfc4456`, `rfc7611`, `draft-simpson-idr-flowspec-redirect-02`, `rfc3032`, `rfc4632`): all `26` remaining mutatable-unit `route: revert` records across these `7` stems are `route: mutant` (`0` revert unit mutatable, `0` stale, upgrade backlog `0`), observed on Linux on clean detached `HEAD` worktrees with zero test changes and every failure message checked against its claim: `rfc2918` `5/5` (`20 mutant`, `2 revert functional`, `11 unproven`; `2026-11-06` journal row marked `fixed:` in `b9fa5c3e1c`), `rfc4360` `4/4` (`6 mutant`, `6 unproven`; `df54d52bd2`), `rfc4456` `2/2` (`13 mutant`, `9 unproven`; `3bc2e1233a`), `rfc7611` `4/4` (`10 mutant`, `2 unproven`; `93b95ffbbf`), `draft-simpson-idr-flowspec-redirect-02` `4/4` (`4 mutant`, `2 revert functional`; `681f32a590`), `rfc3032` `2/2` (`16 mutant`; `59e7b6cf96`), and `rfc4632` `5/5` (`7 mutant`, `0 unproven`).
  - Tranche 2 (`rfc9012` Audit 14 refresh + Batch B across `rfc8050`, `rfc7311`, `rfc5549`, `rfc9774`, `rfc6396`, `rfc4760`, `rfc7705`; `rfc9494` excluded under sibling ownership): refreshed the `2` `RFC9012-11-7` records in `filter_ordered.go` (`runEgressPolicyChainASN4ForPeer`, `79dc2af57c`; `76 mutant`, `0 stale`, upgrade backlog `0`) and upgraded `36/37` remaining mutatable-unit `route: revert` records on Linux on clean detached `HEAD` worktrees with zero `.go` edits and every failure message checked against its claim: `rfc8050` `8/8` (`4d65d498d5`: `44 mutant`, `0 stale`, `4 unproven`, upgrade backlog `0`), `rfc7311` `8/8` (`36ec477690`: `73 mutant`, `0 stale`, `10 unproven`, upgrade backlog `0`), `rfc5549` `8/8` (`cb17860351`: `18 mutant`, `0 stale`, `12 unproven`, upgrade backlog `0`), `rfc9774` `6/6` (`882639409c`: `18 mutant`, `0 stale`, `1 unproven`, upgrade backlog `0`), `rfc6396` `4/4` (`a1e2feea8d`: `23 mutant`, `0 stale`, `4 unproven`, upgrade backlog `0`), `rfc4760` `1/1` (`9caaa64c75`: `23 mutant`, `0 stale`, `15 unproven`, upgrade backlog `0`), and `rfc7705` `1/2` (`RFC7705-4.2-4` positive upgraded in `reactor_api_forward.go::forwardUpdateSection`; `19 mutant`, `1 revert unit mutatable`, `0 stale`, upgrade backlog `1`). The remaining `RFC7705-4.2-4` negative record is blocked under D-4: `internal/component/bgp/reactor/rfc7705_live_behavior_test.go::TestRFC7705MigrationWireSemantics` calls `forwardUpdateCore` with `forwardSourceInfo{resolved: true, isIBGP: true, globalLocalAS: 65000}` (`peer` omitted as `nil`) on an update whose `f.receive` set `receivedPeer` to `f.source`, so `forwardOriginalCurrent` (`internal/component/bgp/reactor/relay_bound.go`) returns `errForwardNoSource` before iBGP split-horizon filtering in `forwardUpdateSection` runs; awaiting a claim on `rfc7705_live_behavior_test.go` and `ze-test-judge` D-4 approval.
  - Tranche 2 (`rfc4724`, `rfc9494`, `rfc2385`, `rfc7296` tail closure): all `58` remaining mutatable-unit `route: revert` records across these `4` stems are now `route: mutant` (`0` revert unit mutatable, `0` stale, upgrade backlog `0`), observed on Linux on clean detached `HEAD` worktrees with zero test changes and every failure message checked against its claim: `rfc4724` `45/45` (`100 mutant`, `2 revert functional`), `rfc9494` `9/9` (`147 mutant`, `7 revert functional`, `2 unproven`), `rfc2385` `2/2` (`14 mutant`, `2 revert unit not mutatable`), and `rfc7296` `2/2` (`590 mutant`, `1 revert functional`, `172 unproven`; previously flagged D-4 test strengthening rows remain outside this tail batch).
  - Tranche 2 (`rfc7950` reload positive + non-GR audit reseal/rejudge + summary text fixes): upgraded `RFC7950-8.1-2` positive on `cmd/ze/hub/rfc7950_reload_validation_test.go::TestRFC7950ReloadInstallsAValidConfig` (`cmd/ze/hub/main_reload.go::diskConfigLoaders`) to `route: mutant` (`151 mutant`, `0 stale`, `1` remaining D-4 defense-in-depth negative on `internal/component/web/editor_commit_window.go::validateTransition`); resealed `10` clean non-GR shifted audit verdicts (`rfc1350` `6`, `rfc2348` `2`, `rfc7313` `1`, `rfc7440` `1`); re-judged `18` clean non-GR stale audit verdicts (`rfc4760` `5`, `rfc7311` `5`, `rfc9012` `3` updated from `checkRouteBestChange` to `checkRouteBestChangeLocked` in `rib_bestchange.go`, `rfc9774` `1`, and `rfc5549` `4` with `RFC5549-4-2` downgraded from `enforced` to `weak` because none of its three tagged tests varies peer capability); and corrected the three stale `standards/rfc/short/` text entries (`rfc9252.md`, `rfc8893.md`, `rfc6396.md`).
  - Owner `{lower-layer}` and D-4 rulings (2026-12-30): recorded `{lower-layer}` exclusions across `rfc6891` (`RFC6891-7-4`: `vendor/github.com/miekg/dns`, 1 record), `rfc7858` (`RFC7858-3.4-5`: `vendor/github.com/miekg/dns`, 2 records; re-audited `enforced`), `rfc5280` (`RFC5280-4.1.2.2-3`: `go:crypto/x509`, 1 record), `rfc9190` (`2.1-2`, `2.1-3`, `2.1-4`, `2.1-6`, `2.1.2-2`, `2.1.2-3`, `2.1.2-4`, `2.1.3-2`, `2.4-2`, `5.10-1`: `go:crypto/tls`, 19 records across 10 rows; `2.1.2-1` and `2.1.3-2` neg remain on `crypto/tls` record-layer framing while `5.10-1` mitigations on TLS 1.3 handshake state also stay library-governed), `rfc4302` (`RFC4302-3.4.2-1`: `linux:CONFIG_XFRM_USER`, 1 record; re-audited `enforced`), and `rfc4303` (`RFC4303-2.1-2`: `linux:CONFIG_XFRM_USER`, 1 record; re-audited `enforced`), alongside `rfc5216` (`RFC5216-2.4-3`, landed earlier in `e1a7003646`), reducing all 6 stems plus `rfc5216` on `{lower-layer}` to `upgrade owed: none` and `0` stale. Also recorded the D-4 finding on `RFC7950-8.1-2` negative (`TestRFC7950WebCommitRefusesAConstraintViolation`; this entry first named a test that does not exist): `editor_commit_window.go::validateTransition` and `editor_commit.go::validateStagedTree` both refuse the value, so the test stays green when one of them is skipped. Thomas's answer covers this record and the `{lower-layer}` ones: `plan/records/ruling-library-and-kernel-decided-rfc-rows.md`.
  - A red counts only when the test's own failure message is about the claim. A test with several halves can go red in setup, or for a neighbouring claim, and the record looks the same. The first message behind every `rfc5798` record was read, and seven Linux breaks were replaced because of it. The same reading of the `rfc3748` records replaced two `RFC3748-7.10-6` positive ones: they had failed at a precondition, not at the erasure they claim.
  - **2026-12-31 non-BGP D-4 and audit closure updates:** Completed the remaining non-BGP D-4 unit upgrades (`1dba88fd0b` strengthening `TestDHCPv6ReleaseOnStop` for `RFC9915-18.2.7-6/7` and `7136bcb039` strengthening `TestRFC8522RandomParameterIgnored` for `RFC8522-2.2-1` with `enforced` re-audit and `22` resealed `rfc8522` verdicts), mechanically resealed the four shifted non-BGP audit verdicts (`44e46e1724` `rfc1195`, `cb324d9763` `rfc3787`, `c17e8cb795` `rfc8907`), independently re-judged stale `RFC5036-3.5.3-1` (`cbfa5057da`, `weak`: tagged tests check receipt in `processMessages` without covering Ze's sending LSR non-zero KeepAlive Time clamp), and independently re-judged stale `RFC1661-5.8-2` (`5b040fb60b`, `enforced` across all 5 tagged units after `f8fe5a7695` changed only `FrameQueue` inbound delivery in `session_run.go::run`). Zero non-BGP audit violations remain in `./le rfc check`; only the `18` BGP GR-held audit violations (`rfc2545` 4 shifted, `rfc2918` 1 stale, `rfc4724` 6 stale, `rfc7313` 3 stale + 2 shifted, `rfc7911` 2 stale) and `RFC7705-4.2-4` negative remain before closure.
- **Live corpus tally (2026-12-31):** `9,197` total records (`9,031` `mutant`, `116` `revert` [`76` `.ci`, `7` interop, `33` unit: `26` owner-ruled `{lower-layer}`, `5` `_linux.go` unmutatable, `1` `RFC7950-8.1-2` D-4 defense-in-depth, `1` `RFC7705-4.2-4` BGP D-4 blocker], `50` `escaped` [`kernel-producer` 47, `declaration-only` 2, `foreign-producer` 1]).
- **Immediate resume steps (finish Tranche 0, then start Tranche 2):**
  1. **Done (`2026-12-30`, `b9fa5c3e1c`) -- Close `RFC2918-4-3` + `2026-11-06` journal row:** all remaining `rfc2918` mutatable-unit `revert` records (`RFC2918-3-4` pos, `4-2` pos/neg, `4-3` neg on `TestHandleRefresh_PeerNotUp` via paired `rib_selected_refresh.go` breaks and on `TestRFC2918RefreshDoesNotSendToDownPeer` via `queueSelectedRefresh` refusal bypass) are now verified `route: mutant` (`upgrade backlog: 0`), and line 55 of `plan/journal/reference-checked-claim-unchecked.md` is marked `fixed:`.
  2. **Re-stamp `rfc1661` audit verdicts shifted/staled by `e45ed72f77`:**
     - Done (2026-12-29): `7` verdicts re-stamped, and the `13` the reseal refused were judged again by an independent agent: `9` enforced, `4` weak. Only `RFC1661-2-1` had a changed test; the other `12` cite client code that moved.
     - Judged again (2026-12-29) after the test work: `6.4-7` enforced; `4.6-1` to `4.6-4`, `5.2-1` and `5.2-2` weak. The PPPoE server and client configuration tests are tagged and recorded.
     - Judged again (2026-12-30): `4.6-1`, `4.6-3` and `4.6-4` are enforced, now that a tagged test runs the real start of the L2TP server. `4.6-2` stays weak for the PPPoE client alone (owed product work, below).
     - Judged again (2026-12-30): `5.2-1` and `5.2-2` are enforced, now that tagged tests run the PPPoE client's own Configure-Ack code.
     - Owed product work, read in the code and not run:
       - `buildNakOrReject` (`internal/component/l2tp/ppp/ncp.go`) puts Ze's DNS servers in the IPCP Configure-Nak, so a request with a bad address and correct DNS options gets the DNS options back too. RFC 1661 Section 5.3: "All acceptable Configuration Options are filtered out of the Configure-Nak". The values sent are correct.
       - The PPPoE client sends one LCP Terminate-Request and has no Max-Terminate setting. RFC 1661 Section 4.6: "Max-Terminate MUST be configurable".
       - The PPPoE client's IPCP Restart timer is a constant (`ipcpRestartInterval`, 3 s).
       - The PPPoE client ends the session when the access concentrator rejects or ends IPCP during the initial negotiation, or after an LCP restart, even with IPv6CP open. `RFC7084-4.2-10` is weak for it: WLL-3 says the NCPs "MUST be treated as independent of each other and start and terminate independently". `docs/architecture/l2tp/cpe-1-pppoe-client.md` states the present behaviour. A router on an access network without IPv4 meets it. Owner since 2026-12-30: `plan/post-release/features/spec-l2tp-remaining-proof-backlog.md`, AC-8.
  3. **Reconcile the 2 Linux-only deleted-producer records in `rfc4301` (`RFC4301-5.2-4`):**
     - `rfc4301_ike_bypass_forward_integration_linux_test.go` moved from `internal/component/ike/transport/bypass_linux.go::bypassIKESocket` to `internal/component/ike/dataplane/ike_socket_bypass_linux.go`; requires a Linux/QEMU guest run (confirm unmutatable per Spec 1 AC-4 or re-record on guest).
  4. **Start Tranche 2 (one document per commit):**
     - Begin with `rfc5880` (227), `rfc7296` (225), `rfc2661` (200), `rfc2328` (186), `rfc9830` (152), `rfc5798` (130), `rfc9552` (114), `rfc8907` (103), `rfc2865` (98), `rfc4301` (96), `rfc9494` (96), `rfc7950` (95).
- **Operational notes for resuming:**
  - Always pass `file standards/rfc/discrimination/<stem>/<rid>.json` to `./le rfc record` on single-break mutants to isolate from concurrent sessions.
  - Tests that bind/dial `127.0.0.1` loopback TCP sockets (such as BGP reactor peer tests) require unsandboxed loopback socket access.
  - Prune spent `tmp/session/<id>/scratch/discrimination/run-*` directories between batches (~20 MiB per run can grow to >10 GiB across a 260-record tranche).

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/rfc-evidence-strength-2-revert-upgrade-burndown-e07b6073-29ed-420a-bd0a-b88bcab681ef.md` |
| `./le spec review check` | Runs after this file is hashed, so its result is in the closing report. `./le commit create` runs it again on the closing commit |
| Rounds | 3 |
| Reviewer lenses used | Run 1: spec criteria, records, product diff, claims. Run 2: an independent reader over the edits of Run 1. Run 3: two independent readers over the changed test files |
| `./le spec citation` | Passes |
| `./le doc check all`, `./le repo check`, `./le test weakened check` | Each exits 1 on the shared checkout. No finding names a file of this closure |

### Run 1

2027-01-01, by the closing agent, who wrote none of the work. Read: every
discrimination record of the committed tree by script, the two product files the
programme changed, and the bodies of most of the tests that the progress log
calls weak. The other records were not read one by one. Verdict: not clean, so
no `./le spec review record` was made.

| # | Severity | Lens | File:Line | Finding | Status |
|---|----------|------|-----------|---------|--------|
| spec-1 | BLOCKER | AC-1, AC-2, AC-3 | `standards/rfc/discrimination/rfc7950/RFC7950-8.1-2.json` | The negative on `TestRFC7950WebCommitRefusesAConstraintViolation` is a `revert` record on the mutatable producer `validateTransition`. No ruling was on record for it, and the finding in the progress log named a test that does not exist | resolved: Thomas's answer of 2026-12-30 covers it (`plan/records/ruling-library-and-kernel-decided-rfc-rows.md`), and the log names the right test. A paired recording of both checks was tried at `d32e9bb0e9` and refused, because the unbroken test never executes `validateStagedTree` |
| spec-2 | ISSUE | D-4, silent grandfathering | the 26 rows listed in `plan/release/validation/spec-rfc-weak-verdict-proof-gaps.md` | Tests the log calls candidates for a stronger test had no owner | fixed: AC-7 of that spec |
| spec-3 | ISSUE | tag claims, stale comments | the 4 rows listed in the same spec | Claims and comments that state what the code or the test does not do | fixed: AC-8 of that spec |
| spec-4 | ISSUE | audit verdicts | `RFC5036-3.5.3-1`, `RFC5549-4-2`, `RFC1661-4.6-2` | Three `weak` verdicts had no owning spec | fixed: AC-9 of that spec, and AC-11 of `plan/post-release/features/spec-l2tp-remaining-proof-backlog.md` |
| spec-5 | NOTE | Subsystems changed | `internal/component/l2tp/tunnel_fsm.go`, `session_fsm.go` (`ec1dd25bda`) | The programme changed product code outside the directories this spec names: `parseStopCCN` and `parseCDN` now refuse a message that lacks a required AVP. Both callers still close the tunnel or the session | recorded under Deviations |
| spec-6 | NOTE | breaks that cover one path of a wider claim | the lists in the progress log | The record shows the test red for one part of the claim. No AC asks for more | none |
| spec-7 | ISSUE | owner rulings | the 16 `{lower-layer}` rows that hold the other 26 mutatable `revert` records | Seven summaries and their commits say that Thomas approved these rows on 2026-12-30. No file under `plan/records/` held that approval. His ruling of 2026-12-21 (`plan/records/ruling-positive-test-proves-lower-layer-requirement.md`) asks for no recorded break on such a row, but forbids its use on a requirement that Ze's own code performs. `RFC9190-5.10-1` and `RFC9190-2.1.3-2` say in their own annotation that Ze's code enforces a part. The Enrolment reason of `standards/rfc/short/rfc9190.md` also says that his ruling of 2026-08-01 closed the annotation route for that document | resolved: he was shown all 26 records and chose to apply the rulings (`plan/records/ruling-library-and-kernel-decided-rfc-rows.md`). That the later answer replaces the 2026-08-01 statement is a reading, and the record says so |

### Run 2+

2027-01-01, by an independent `ze-read` agent, over the edits of Run 1. Verdict:
CLEAN, 0 BLOCKER, 0 ISSUE, 9 NOTE. It resolved spec-1 to spec-5 and spec-7.
spec-6 stands as a NOTE. The closing agent checked each NOTE below against its
source and applied it in one pass, and no further round follows.

| # | Severity | Finding | Resolution |
|---|----------|---------|------------|
| spec-8 | NOTE | The transcript alone does not prove who gave the answer of 2026-12-30 | The ruling record says what was checked |
| spec-9 | NOTE | The stricter CDN parser changes an Acct-Terminate-Cause | Deviations, and the `no-news` reason |
| spec-10 | NOTE | 26 records sit on 16 rows, and the record called them 26 rows | Corrected in the ruling record |
| spec-11 | NOTE | `RFC9190-2.5-2` is `{lower-layer}` too and is not one of the ten | `standards/rfc/short/rfc9190.md`, Enrolment reason |
| spec-12 | NOTE | The four violations named in Goal Validation were already fixed by `f7ab5ae206` | Replaced by the run at `798eb7c8ac` |
| spec-13 | NOTE | `RFC1661-4.6-2` and `RFC7084-4.2-10` owe an annotation | AC-11 and AC-8 of `plan/post-release/features/spec-l2tp-remaining-proof-backlog.md` |
| spec-14 | NOTE | D-7 is decided for the BGP group only | Work Not Done |
| spec-15 | NOTE | The record of `RFC4301-6.2-3` positive is red on a flag, before any traffic | The 27th row of AC-7 in `plan/release/validation/spec-rfc-weak-verdict-proof-gaps.md` |
| spec-16 | NOTE | Two RFC 2661 quotes in the L2TP parsers are not exact | The fifth row of AC-8 in the same spec |

### Run 3

2027-01-01, by two independent `ze-read` agents, over the 58 test files that the
commits of this spec changed. `./le commit create` had refused the closure,
because Run 2 did not cover them. 0 BLOCKER, 1 ISSUE, 10 NOTE. No assertion was
lost or loosened. The ten files that are gone were renamed, and every test
function in them is present under its new name.

| # | Severity | Finding | Resolution |
|---|----------|---------|------------|
| code-1 | ISSUE | `RFC1661-2-1` positive claims every Protocol value Ze transmits, and the test sees one sent frame | Owned, as spec-2 was: AC-7 of `plan/release/validation/spec-rfc-weak-verdict-proof-gaps.md`. The reviewer who found it accepted this, and that the test need not change before this closure |
| code-2 | NOTE | An added parity check in the same test cannot fail | None: harmless |
| code-3, code-4 | NOTE | Two RADIUS subscriber tests of `RFC2865-4.1-3` see less than they claim | AC-7 of the same spec |
| code-101 | NOTE | Three RADIUS commits change or tag a test with no `RFC-approved:` trailer for it | `82f0abc693` changes a shared helper, `buildSignedReply`, and its body records the independent judgement. `4543fa2a8d` and `92057e5bab` only add tags there, and their changed tests carry the trailer |
| code-102 | NOTE | The RFC 7684 fuzz targets have no seed shorter than a TLV header | AC-7 of the same spec |
| code-103 to code-107 | NOTE | A dead parameter, a test name that contradicts its comment, and three remarks that need no change | None |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Stronger tests, or a record of the missing part, for the 31 rows that prove less than their claim | Each already has a targeted `mutant` record, so the upgrade did not need them, and each needs a test change with its own approval | `plan/release/validation/spec-rfc-weak-verdict-proof-gaps.md`, AC-7 |
| Five wrong claims and comments (`RFC8522-3.3-1`, `RFC7011-8-3`, `session_prefix_test.go`, `session_as_migration.go`, the two L2TP parsers) | Found while reading, and not corrected. A claim edit owes an approval and a new record | `plan/release/validation/spec-rfc-weak-verdict-proof-gaps.md`, AC-8 |
| The `weak` verdicts of `RFC5036-3.5.3-1` and `RFC5549-4-2` | Found by the re-audits of this programme, which change no test | `plan/release/validation/spec-rfc-weak-verdict-proof-gaps.md`, AC-9 |
| PPPoE client Max-Terminate (`RFC1661-4.6-2`), acceptable options in the IPCP Configure-Nak, the fixed IPCP Restart timer | Product work found while reading producers | `plan/post-release/features/spec-l2tp-remaining-proof-backlog.md`, AC-11 to AC-13 |
| A PPPoE session on IPv6 alone (`RFC7084-4.2-10`) | Product work found while reading producers | `plan/post-release/features/spec-l2tp-remaining-proof-backlog.md`, AC-8 |
| Tagged tests that have no record at all | Outside the upgrade backlog from the start. D-7 of the umbrella owns them: decided for the BGP group, and still an open question to Thomas for the rest | `plan/release/validation/spec-rfc-evidence-strength-0-umbrella.md` |
| Any corpus work outside the release population | The split of this programme into a release and a post-release spec | `plan/post-release/engineering/spec-rfc-evidence-strength-2-revert-upgrade-burndown-corpus-expansion.md` |

## Implementation Summary

### What Was Implemented
- `./le rfc check` on a clean checkout of `535f3d2a48` prints 9,155 proven:
  9,040 `mutant` and 115 `revert` (27 unit mutatable, 5 unit not mutatable, 76
  functional, 7 interop). 50 are escaped and 0 are owed. The upgrade backlog is
  27. The start was 2,269 `mutant` and 6,234 mutatable-unit `revert`.
- Of the 27, 26 are on `{lower-layer}` rows and 1 is `RFC7950-8.1-2` negative.
  Thomas ruled on all of them on 2026-12-30
  (`plan/records/ruling-library-and-kernel-decided-rfc-rows.md`).

### Bugs Found/Fixed
- L2TP accepted a StopCCN without Assigned Tunnel ID or Result Code, and a CDN
  without Result Code or Assigned Session ID (`ec1dd25bda`). Covered by
  `TestRFC2661MandatoryAVPSetsParsed`.
- Ten defects read in producers and not caused here have a journal row each,
  dated 2026-12-29, and an owning spec.

### Documentation Updates
- None. A search of `docs/guide/l2tp.md` and `docs/architecture/l2tp/` for
  StopCCN and CDN found no sentence that the stricter parsers make wrong:
  `bng-1-radius-attributes.md` already gives "a CDN ze could not parse" the cause
  NAS Error.
- `./le doc pages list` names 33 owed pages. The product code that the programme
  changed is the two L2TP parsers alone, and no setting or command declaration
  changed. The 33 pages were not read one by one.

### Deviations from Plan
- AC-2 expects a backlog of 143, the unenrolled records left to the companion.
  Most of those were upgraded here. The figure is 27: `rfc9190` 19 (unenrolled),
  `rfc7858` 2, and 1 each for `rfc4302`, `rfc4303`, `rfc5216`, `rfc5280`,
  `rfc6891` and `rfc7950`. Every other document shows 0.
- The progress log reads `upgrade owed: none` for the `{lower-layer}` stems. That
  is the answer of `./le rfc discriminate`, which leaves such rows out. The count
  of `./le rfc check` and `Revert upgradable` in `ai/RFC-REQUIREMENTS.md` keep
  them, so a claim of a zero backlog is wrong.
- Product code changed, where the spec planned records, journal and tests only
  (`ec1dd25bda`). One thing an operator can see follows from it. A CDN with
  Result Code 1 or 3 and no Assigned Session ID is now malformed, so RADIUS
  accounting reports Acct-Terminate-Cause 9 (NAS Error), where it reported 2
  (Lost Carrier) or 6 (Admin Reset). Only a peer that breaks RFC 2661 Section
  6.12 causes it.
- Interop and `.ci` records of `rfc2545` were upgraded to `mutant`, which D-3 did
  not ask for.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | The closing agent asked for a paired `mutant` record of `RFC7950-8.1-2` negative | The recorder takes no break in code the unbroken test does not execute, and the first check ends the test before the second | The recording was refused | The record stays on `revert` under the ruling |
| assumption | The approval of 2026-12-30 was cited in seven summaries and written down nowhere, and one entry named a test that does not exist | The answer is in the transcript of the session that asked | The closing agent searched `plan/records/` and the tree for the test | `plan/records/ruling-library-and-kernel-decided-rfc-rows.md` |
| escalation | Weak tests were listed in a progress log that the closure deletes | A candidate without an owner is lost at closure | The closing agent searched `plan/` for each one | Homed in `plan/release/validation/spec-rfc-weak-verdict-proof-gaps.md` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Replace the mutatable-unit `revert` proofs of the release population | Done | `standards/rfc/discrimination/` | 27 stay on `revert` under Thomas's ruling |
| No weak test silently grandfathered (D-4) | Done | `plan/release/validation/spec-rfc-weak-verdict-proof-gaps.md`, AC-7 | Owned, not yet strengthened |
| Preserve requirement ids, tags and `.ci` and interop records | Changed | the same directory | See Deviations for `rfc2545` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `Revert upgradable` per document at `535f3d2a48`: 0 outside the 27 records Thomas ruled on | `rfc7950` still lists one upgrade owed, which is a ruled unit, and the criterion permits it |
| AC-2 | Changed | Upgrade backlog 27 at `535f3d2a48`: 26 on `{lower-layer}` rows and 1 D-4 row, all ruled | The literal criterion is false: seven enrolled documents show 8 records between them, and `rfc9190`, not enrolled, shows 19. See Deviations |
| AC-3 | Done | `plan/records/ruling-library-and-kernel-decided-rfc-rows.md` lists each of the 27 survivors | |
| AC-4 | Done | No record names a producer that is gone. `RFC4301-5.2-4` is `mutant` in both polarities | |
| AC-5 | Done | The five RIDs hold no unit `revert` record. The 2026-11-06 row of `plan/journal/reference-checked-claim-unchecked.md` starts `fixed:` | Two `.ci` records of `RFC2918-4-3` stay on `revert` under D-3 |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Each upgraded record | Done | `standards/rfc/discrimination/` | |
| `TestRFC8522RandomParameterIgnored`, `TestDHCPv6ReleaseOnStop` | Done | `7136bcb039`, `1dba88fd0b` | |
| `TestRFC7705MigrationWireSemantics` | Done | `1c2f006283` | Both polarities of `RFC7705-4.2-4` are `mutant` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `standards/rfc/discrimination/` | Done | |
| `plan/journal/reference-checked-claim-unchecked.md` | Done | |

### Audit Summary
- **Total items:** 13
- **Done:** 11
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (recorded in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| A proof in the release population shows that its test sees the claim fail, not only that it reaches the code | Recorded break per unit, two red runs each | 9,040 `mutant` records at `535f3d2a48`. Not reached for the 27 records Thomas ruled on, which show only that the test reaches the code |
| The records still match the committed tests | `./le rfc check` on a clean checkout of committed main | 0 owed and 0 unresolved at `535f3d2a48`. The run of 2027-01-01 at `798eb7c8ac` found 5 audit violations, all from `f153abcc31` and none from this spec: `RFC4301-5.2-1`, `RFC4301-5-1` and `RFC4301-5.2-9` stale, `RFC7296-2.24-1` and `RFC7296-2.24-2` shifted |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| Every `unit` and `producer` file of the 3,504 record files | Yes | Compared with `git ls-tree -r HEAD` on 2027-01-01: none missing |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | No document owes an upgrade outside the ruled records | The script bins the 32 Go unit `revert` records: 26 on `{lower-layer}` rows, 5 with a `_linux.go` producer, 1 `RFC7950-8.1-2` negative |
| AC-2 | The printed backlog | 27 at `535f3d2a48`, printed by `./le rfc check` on a clean checkout |
| AC-3 | Every survivor has a ruling | The 27 records of the script match the table of the ruling one by one, and the table matches the one in the session transcript |
| AC-4 | No record names a missing producer | A script over every committed record prints an empty list |
| AC-5 | Five RIDs on `mutant` | The same script prints the route of each of their records |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `./le rfc check` | none: `TestCheckPrintsDiscriminationRouteMix` is a Go test | It is in `internal/le/rfc/check_test.go` and compares the printed line |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | 9,040 records hold an observed targeted red |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| RFC status pages | Derived by `./le rfc update` from committed records | Yes, run by the main thread at `535f3d2a48` |
| Every other category: No | The programme changed records, tests and two L2TP parsers; no config, command or API declaration | Yes |

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `two-owners-share-one-name.md` | 2026-10-30 | le rfc record `producerLineSpan` |
| `reference-checked-claim-unchecked.md` | 2026-11-06 | panic breaks recorded for RFC1661-2-1, 3.6-3, 5.7-1, 3.5-3 and RFC2918-4-3 |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Existing `route: revert` mutatable units mostly detect targeted single-line mutations | Spec 1 `rfc7606` pilot (`93/93`, 0% D-4) and completed Tranche 1/2 batches | Units failing to go red enter D-4 strengthening under independent `ze-test-judge` | `./le rfc record` batches and `./le rfc check` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Strengthened tests or shifted line numbers stale audit verdicts | `STALE` or `SHIFTED` reported by `./le rfc check` | Reseal shifted verdicts with `./le rfc reseal stem <stem>`; independently re-audit stale units with `/ze-rfc-audit` |
| R-2 | Multi-session concurrent edits create index/compile contention | Dirty packages on local host | Run affected stems off clean `HEAD` in isolated worktrees on Rex Claude |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le rfc check` | → | `internal/le/rfc` (`discriminationStatusFor`, route mix & backlog count) | `TestCheckPrintsDiscriminationRouteMix` (Spec 1; verified corpus-wide via `./le rfc check`) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| Each upgraded discrimination record (`./le rfc record ... route mutant`) | `standards/rfc/discrimination/<stem>/<rid>.json` | Every upgraded test goes red twice under its single-line break and passes cleanly unmutated | passed |
| `TestRFC8522RandomParameterIgnored` / `TestDHCPv6ReleaseOnStop` (D-4 strengthened tests) | `internal/component/lg/rfc8522_handler_test.go`, `internal/plugins/iface/dhcp/rfc9915_dhcp_v6_lease_linux_test.go` | Non-vacuous RFC §2.2 / §18.2.7 assertions approved by `ze-test-judge` | passed (`1dba88fd0b`, `7136bcb039`) |

## Checklist

- [ ] Tests written (D-4 strengthened unit tests where needed)
- [ ] Tests FAIL (observed under targeted producer break before strengthening / re-recording)
- [ ] Tests PASS (`./le test unit pkg path ./internal/le/rfc` and `./le rfc check`)
- [ ] All enrolled stems upgraded (`0` mutatable-unit backlog outside D-4)
- [ ] Clean `./le rfc check` across modified summaries, audit files, and discrimination records

## Historical source record

The original design, Task, criteria, implementation plan, decisions and dated evidence follow intact apart from heading depth. They are history and design detail, not a second current implementation owner. The current Task, Acceptance Criteria and ownership table above select which slice this file owns. Recorded completion stays recorded completion; outstanding work is not discharged by relocation.

### Task

Replace every verified `revert` record on a mutatable unit carrier with a `mutant`
record, one RFC at a time, until the upgrade backlog that child 1 publishes is 0 or
holds only the units the owner ruled on under D-4
(`plan/release/validation/spec-rfc-evidence-strength-0-umbrella.md`).

Measured 2026-09-24: 1559 revert records sit on Go unit carriers, over 597 producer
functions in 72 packages. The largest documents are rfc2661 (128), rfc9190 (86),
rfc5798 (82), rfc4301 (73), rfc3748 (60), rfc7296 (59), rfc8907 (56), rfc9552 (55).
The largest producer packages are `internal/core/eap` (179), `internal/component/l2tp`
(128), `internal/component/ike/engine` (107) and `internal/component/bgp/reactor` (92).
The pilot in child 1 upgrades rfc7606 and rfc4271 first.

This spec stays a skeleton until child 1's pilot has measured the cost per record and
the rate of units with no targeted mutant. Those two figures set the schedule and the
size of each work package.

### Required Reading

#### Architecture Docs
- [ ] `docs/contributing/rfc-conformance-gates.md` - the proof routes and the route ratchet child 1 adds
  → Constraint: an upgrade re-observes the red; it never copies a revert record's fingerprints into a mutant record

**Key insights:**
- One gomu report per producer PACKAGE serves every record in that package, so the natural work package is a package, and the natural progress unit is a document

### Current Behavior (MANDATORY)

**Source files read:**
- [ ] `rfc/discrimination/*.json` - 1576 revert records, 1559 on unit carriers

**Behavior to preserve:** every verified proof stays verified until its replacement is recorded.

**Behavior to change:** the route of each upgraded record.

### Data Flow (MANDATORY - see `ai/rules/architecture.md`)

#### Entry Point
- `./le rfc discriminate stem <stem> report <gomu.json> upgrade`, then `./le rfc record ... route mutant`

#### Transformation Path
1. one gomu run per producer package
2. candidates per revert-proven unit
3. one recorded mutant record replaces each revert record

#### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| le tool and gomu | report file | No |

#### Integration Points
- child 1's backlog count is the progress measure

#### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | records are written only by `discriminate-record` |
| No unintended coupling (components stay isolated) | Yes | artifacts only; test edits follow D-4 |
| No duplicated functionality (extends existing, does not recreate) | Yes | uses child 1's tooling |
| Zero-copy preserved where applicable (refs, not copies) | N-A | tooling |
| Registration over hardcoding, outbound | N-A | no code |
| Registration over hardcoding, inbound | N-A | no code |

### Risks & Assumptions

#### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Most revert-proven units kill at least one targeted mutant | the 73 existing mutant records show units that do | many units need a strengthened test and an owner approval each (D-4) | child 1 pilot rate | unvalidated |

#### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Upgrading exposes weak tests in bulk | pilot rate above 10% | batch the D-4 approvals per document and present them to the owner as one table per document |
| R-2 | A record staled by a producer edit during the burn-down | `discrimination:` stale line for a stem in progress | re-observe; the ratchet already refuses a stale committed record |

### Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Proof records only; no product behavior |
| How is it reverted? | a commit revert per document |
| Who else touches this path? | any session that records proofs for the same stem |

### Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le rfc check` | → | child 1 route-mix line | `TestCheckPrintsDiscriminationRouteMix` (child 1); this child adds no code |

### Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | each document finished by this spec | `./le rfc discriminate stem <stem>` lists no "upgrade owed" unit outside the D-4 finding list |
| AC-2 | programme end | `./le rfc check` prints an upgrade backlog of 0, or the D-4 list count |
| AC-3 | each unit with no targeted mutant | either a strengthened test with an `RFC-approved:` trailer and a mutant record, or a finding row the owner ruled on; never a silently retained revert record |

### 🧪 TDD Test Plan

#### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| N-A | - | no code; each record is its own observed red | |

#### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| N-A | no numeric input | - | - | - |

#### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| N-A | - | the gate re-verifies each record | |

### Files to Modify
- `rfc/discrimination/<stem>.json` - one document per commit
- tagged `*_test.go` files - only under D-4 with the owner's approval

### Files to Create
- none

#### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | no code |
| YANG validation constraints | N-A | no code |
| YANG custom validators | N-A | no code |
| CLI commands/flags | N-A | no code |
| CLI grammar (keyword before value) | N-A | no code |
| Editor autocomplete | N-A | no code |
| Functional test for new RPC/API | N-A | no code |
| Pipe completeness | N-A | no code |
| Env var registration | N-A | no code |
| Doctor check for runtime dependencies | N-A | no code |
| Prometheus counters/metrics | N-A | no code |
| BGP family surface (new SAFI / capability / attribute) | N-A | no code |

#### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature? | No | - |
| 2 | Config syntax changed? | No | - |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | No | - |
| 6 | Has a user guide page? | No | - |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | No | - |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `ai/RFC-REQUIREMENTS.md` regenerated per document |
| 10 | Test infrastructure changed? | No | - |
| 11 | Affects daemon comparison? | No | - |
| 12 | Internal architecture changed? | No | - |
| 13 | Route metadata keys added/changed? | No | - |
| 14 | Prometheus counters added/changed? | No | - |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | - |
| 16 | Any changed source file referenced by existing doc source anchors? | N-A | only test files change, under D-4 |
| 17 | Existing docs show config/CLI/API examples for this area? | No | - |

### Implementation Steps

1. **Phase: Schedule** -- from child 1's pilot figures, order the documents and size the packages
2. **Phase: Burn-down** -- one document per commit, largest backlog first

#### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Correctness | every upgraded record was observed, not copied |

#### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Backlog at 0 or at the D-4 count | `./le rfc check` upgrade-backlog figure |

#### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Weakened claim | a claim reworded narrower to fit a mutant is a scope change; it needs the owner's ruling |

#### Failure Routing

| Failure | Route To |
|---------|----------|
| Unit kills no targeted mutant | D-4 |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

### Design Insights

### Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| One document per commit | one package per commit | the ledger measures documents; a package spans many |

### Known Limitations

- `.ci` and interop revert records (17) are outside this spec (D-3).

### Checklist

#### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] No code snippets
- [ ] AC-N rows carry testable assertions

#### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] `./le verify worktree` passes. It runs every stage against a COMMIT in a throwaway worktree, which is the pre-commit gate (`ai/rules/git-safety.md`)
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

#### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)

#### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/session/review.go`
- [ ] **Commit A:** records + edited spec
- [ ] **Commit B:** `remove plan/release/validation/spec-rfc-evidence-strength-2-revert-upgrade-burndown.md` only
